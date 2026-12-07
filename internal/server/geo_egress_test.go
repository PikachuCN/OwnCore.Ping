package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
	"owncore.ping/internal/protocol"
	"owncore.ping/internal/scheduler"
)

func ipv4ToUint32(a, b, c, d byte) uint32 {
	return uint32(a)<<24 | uint32(b)<<16 | uint32(c)<<8 | uint32(d)
}

func buildSyntheticQQWryDat() []byte {
	type rec struct {
		startIP uint32
		endIP   uint32
		country []byte
		area    []byte
	}
	records := []rec{
		{
			startIP: ipv4ToUint32(114, 114, 114, 0),
			endIP:   ipv4ToUint32(114, 114, 114, 255),
			// GBK: 江苏省南京市 / 电信
			country: []byte{189, 173, 203, 213, 202, 161, 196, 207, 190, 169, 202, 208},
			area:    []byte{181, 231, 208, 197},
		},
		{
			startIP: ipv4ToUint32(119, 29, 29, 0),
			endIP:   ipv4ToUint32(119, 29, 29, 255),
			// GBK: 广东省深圳市 / 腾讯云
			country: []byte{185, 227, 182, 171, 202, 161, 201, 238, 219, 218, 202, 208},
			area:    []byte{204, 218, 209, 182, 212, 198},
		},
		{
			startIP: ipv4ToUint32(255, 255, 255, 0),
			endIP:   ipv4ToUint32(255, 255, 255, 255),
			// GBK: 纯真网络 / 2026年12月01日IP数据
			country: []byte{180, 191, 213, 230, 205, 248, 194, 231},
			area:    []byte{50, 48, 50, 54, 196, 234, 49, 50, 212, 194, 48, 49, 200, 213, 73, 80, 202, 253, 190, 221},
		},
	}

	var buf bytes.Buffer
	// Reserve 8-byte header.
	buf.Write(make([]byte, 8))

	offsets := make([]uint32, len(records))
	for i, r := range records {
		offsets[i] = uint32(buf.Len())
		var endBuf [4]byte
		binary.LittleEndian.PutUint32(endBuf[:], r.endIP)
		buf.Write(endBuf[:])
		buf.Write(r.country)
		buf.WriteByte(0)
		buf.Write(r.area)
		buf.WriteByte(0)
	}

	firstIndex := uint32(buf.Len())
	for i, r := range records {
		var entry [7]byte
		binary.LittleEndian.PutUint32(entry[0:4], r.startIP)
		off := offsets[i]
		entry[4] = byte(off)
		entry[5] = byte(off >> 8)
		entry[6] = byte(off >> 16)
		buf.Write(entry[:])
	}
	lastIndex := firstIndex + uint32((len(records)-1)*7)

	out := buf.Bytes()
	binary.LittleEndian.PutUint32(out[0:4], firstIndex)
	binary.LittleEndian.PutUint32(out[4:8], lastIndex)
	return out
}

func doMultipartUpload(t *testing.T, handler http.Handler, kind, filename string, data []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("kind", kind); err != nil {
		t.Fatalf("write kind field: %v", err)
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatalf("write file bytes: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/admin/geo/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestStoreNodePublicIPPreferenceAndEntryCityPersistence(t *testing.T) {
	ctx := context.Background()
	_, st, _, _ := newTestServer(t)

	node, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "Home-Broadband-Node",
		Role:       model.RoleBoth,
		RegionCode: "CN",
		RegionName: "中国",
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	now := time.Now().UTC().Unix()
	// 1. Initial private IP accepted when stored IP is empty.
	if err := st.UpdateNodeHeartbeat(ctx, node.ID, model.NodeStatusOnline, "1.0.0", "192.168.1.5", nil, nil, now); err != nil {
		t.Fatalf("heartbeat private: %v", err)
	}
	got, _ := st.GetNode(ctx, node.ID)
	if got.PublicIP != "192.168.1.5" {
		t.Fatalf("expected initial private IP 192.168.1.5, got %q", got.PublicIP)
	}

	// 2. Public IP upgrades stored private IP.
	if err := st.UpdateNodeHeartbeat(ctx, node.ID, model.NodeStatusOnline, "1.0.0", "114.114.114.114", nil, nil, now+1); err != nil {
		t.Fatalf("heartbeat public: %v", err)
	}
	got, _ = st.GetNode(ctx, node.ID)
	if got.PublicIP != "114.114.114.114" {
		t.Fatalf("expected upgraded public IP 114.114.114.114, got %q", got.PublicIP)
	}

	// 3. Subsequent private/loopback/CGNAT IPs MUST NOT overwrite stored public IP.
	for _, priv := range []string{"127.0.0.1", "10.0.0.8", "100.64.12.34", "::1"} {
		if err := st.UpdateNodeHeartbeat(ctx, node.ID, model.NodeStatusOnline, "", priv, nil, nil, now+2); err != nil {
			t.Fatalf("heartbeat %s: %v", priv, err)
		}
		got, _ = st.GetNode(ctx, node.ID)
		if got.PublicIP != "114.114.114.114" {
			t.Fatalf("private IP %s overwrote public IP; got %q", priv, got.PublicIP)
		}
	}

	// 4. New public IP (dynamic broadband rotation) updates stored public IP.
	if err := st.UpdateNodeHeartbeat(ctx, node.ID, model.NodeStatusOnline, "", "223.5.5.5", nil, nil, now+3); err != nil {
		t.Fatalf("heartbeat new public IP: %v", err)
	}
	got, _ = st.GetNode(ctx, node.ID)
	if got.PublicIP != "223.5.5.5" {
		t.Fatalf("expected rotated public IP 223.5.5.5, got %q", got.PublicIP)
	}

	// 5. Traceroute entry_city migration v3 persistence and propagation to Overview & Report.
	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "SZ-Cloud",
		Host:        "119.29.29.29",
		TCPPort:     443,
		EnableTCP:   true,
		EnableTrace: true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    srv.ID,
		ProbeNodeID: node.ID,
		TsUnix:      now,
		ResolvedIP:  "119.29.29.29",
		EffectiveMs: 18.5,
		Reachable:   true,
	})
	if err := st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:         srv.ID,
		ProbeNodeID:      node.ID,
		TsUnix:           now,
		ResolvedIP:       "119.29.29.29",
		EntryCountry:     "CN",
		EntryCountryName: "中国",
		EntryCity:        "广东省深圳市",
		EntryASN:         45090,
		EntryOrg:         "腾讯云",
		PrimaryCarrier:   "电信 163",
	}); err != nil {
		t.Fatalf("insert trace with entry_city: %v", err)
	}

	snap, err := st.GetLatestTraceroute(ctx, srv.ID, node.ID)
	if err != nil || snap.EntryCity != "广东省深圳市" {
		t.Fatalf("GetLatestTraceroute entryCity = %q (err=%v), want 广东省深圳市", snap.EntryCity, err)
	}

	views, err := st.ListAggregatedServers(ctx, "all")
	if err != nil || len(views) != 1 || views[0].EntryCity != "广东省深圳市" {
		t.Fatalf("ListAggregatedServers entryCity mismatch: %+v err=%v", views, err)
	}

	report, err := st.BuildStabilityReport(ctx, "all", "24h")
	if err != nil || len(report.Servers) != 1 || report.Servers[0].EntryCity != "广东省深圳市" {
		t.Fatalf("BuildStabilityReport entryCity mismatch: %+v err=%v", report, err)
	}
}

func TestSchedulerCenterPublicIPPersistedEvenWhenProbeDisabled(t *testing.T) {
	ctx := context.Background()
	srv, st, _, _ := newTestServer(t)

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	settings.CenterProbeEnabled = false
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatalf("save settings: %v", err)
	}

	sched := scheduler.New(st, srv.hub, nil, scheduler.Options{
		PublicIPRefreshInterval: time.Hour,
		PublicIPDetector: func(ctx context.Context) (string, error) {
			return "114.114.114.114", nil
		},
	})

	schedCtx, cancel := context.WithCancel(ctx)
	sched.Start(schedCtx)
	defer func() {
		cancel()
		sched.Stop()
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		node, gErr := st.GetNode(ctx, model.DefaultCenterNodeID)
		if gErr == nil && node != nil && node.PublicIP == "114.114.114.114" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	centerNode, err := st.GetNode(ctx, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("get center node: %v", err)
	}
	if centerNode.PublicIP != "114.114.114.114" {
		t.Fatalf("expected center node PublicIP=114.114.114.114 even with CenterProbeEnabled=false, got %q", centerNode.PublicIP)
	}
	if sched.CenterPublicIP() != "114.114.114.114" {
		t.Fatalf("expected cached CenterPublicIP=114.114.114.114, got %q", sched.CenterPublicIP())
	}
}

type inMemPipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newInMemPipeListener() *inMemPipeListener {
	return &inMemPipeListener{
		ch:     make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
}

func (l *inMemPipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *inMemPipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *inMemPipeListener) Addr() net.Addr { return inMemPipeAddr("127.0.0.1:0") }

func (l *inMemPipeListener) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.ch <- c2:
		return c1, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, errors.New("closed")
	case <-ctx.Done():
		_ = c1.Close()
		_ = c2.Close()
		return nil, ctx.Err()
	}
}

type inMemPipeAddr string

func (a inMemPipeAddr) Network() string { return "tcp" }
func (a inMemPipeAddr) String() string  { return string(a) }

func TestHubPublicIPPreferenceAcrossConnectHelloAndHeartbeat(t *testing.T) {
	ctx := context.Background()
	srv, st, _, _ := newTestServer(t)

	node, plainToken, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "Edge-Probe",
		Role: model.RoleBoth,
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	// Pre-populate a real public IP on the node.
	_ = st.UpdateNodeHeartbeat(ctx, node.ID, model.NodeStatusOffline, "1.0.0", "114.114.114.114", nil, nil, time.Now().UTC().Unix()-60)

	ln := newInMemPipeListener()
	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() { _ = httpSrv.Serve(ln) }()
	defer func() {
		srv.hub.CloseAll()
		_ = httpSrv.Close()
		_ = ln.Close()
	}()

	httpClient := &http.Client{Transport: &http.Transport{DialContext: ln.DialContext}}
	wsConn, _, err := websocket.Dial(ctx, "ws://inmem/ws/node", &websocket.DialOptions{
		HTTPClient: httpClient,
		HTTPHeader: http.Header{
			"Authorization":   []string{"Bearer " + plainToken},
			"X-Forwarded-For": []string{"127.0.0.1"},
		},
	})
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer wsConn.Close(websocket.StatusNormalClosure, "done")

	writeWS := func(msgType, reqID string, payload any) {
		t.Helper()
		env, mErr := protocol.NewEnvelope(msgType, reqID, payload)
		if mErr != nil {
			t.Fatalf("envelope %s: %v", msgType, mErr)
		}
		raw, _ := json.Marshal(env)
		if wErr := wsConn.Write(ctx, websocket.MessageText, raw); wErr != nil {
			t.Fatalf("write %s: %v", msgType, wErr)
		}
	}

	readUntilType := func(want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			rctx, cancel := context.WithDeadline(ctx, deadline)
			_, raw, rErr := wsConn.Read(rctx)
			cancel()
			if rErr != nil {
				t.Fatalf("read waiting for %s: %v", want, rErr)
			}
			var env protocol.Envelope
			if json.Unmarshal(raw, &env) == nil && env.Type == want {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", want)
	}

	// Consume initial ConfigSync.
	readUntilType(protocol.MsgConfigSync)

	// Hello with a private IP must NOT overwrite stored public IP 114.114.114.114.
	writeWS(protocol.MsgHello, "h-1", protocol.Hello{
		Version:  "1.1.0",
		Role:     model.RoleBoth,
		PublicIP: "192.168.50.10",
	})
	readUntilType(protocol.MsgWelcome)
	readUntilType(protocol.MsgConfigSync)

	got, _ := st.GetNode(ctx, node.ID)
	if got.PublicIP != "114.114.114.114" {
		t.Fatalf("private Hello/remoteIP overwrote public IP: got %q", got.PublicIP)
	}

	// Heartbeat with a new public IP updates node PublicIP in DB.
	writeWS(protocol.MsgHeartbeat, "hb-1", protocol.Heartbeat{
		NodeID:    node.ID,
		Timestamp: time.Now().UTC().Unix(),
		PublicIP:  "119.29.29.29",
	})
	readUntilType(protocol.MsgPong)

	got, _ = st.GetNode(ctx, node.ID)
	if got.PublicIP != "119.29.29.29" {
		t.Fatalf("expected heartbeat to update public IP to 119.29.29.29, got %q", got.PublicIP)
	}

	// Heartbeat with a private IP must NOT overwrite 119.29.29.29.
	writeWS(protocol.MsgHeartbeat, "hb-2", protocol.Heartbeat{
		NodeID:    node.ID,
		Timestamp: time.Now().UTC().Unix(),
		PublicIP:  "10.10.0.5",
	})
	readUntilType(protocol.MsgPong)

	got, _ = st.GetNode(ctx, node.ID)
	if got.PublicIP != "119.29.29.29" {
		t.Fatalf("private Heartbeat overwrote public IP: got %q", got.PublicIP)
	}
	_ = hub.ErrNodeNotConnected
}

func TestQQWryUploadLiveEnrichmentBoundAgentFallbackAndPrivacy(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	// 1. Seed a probe/agent node with domestic public IP 114.114.114.114,
	//    a public domestic server (119.29.29.29) with empty EntryCity & unenriched hop 114.114.114.114,
	//    and an internal/LAN server (192.168.10.20) bound to that agent!
	agentNode, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "NJ-Node",
		Role:       model.RoleBoth,
		RegionCode: "CN",
		RegionName: "中国",
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	now := time.Now().UTC().Unix()
	_ = st.UpdateNodeHeartbeat(ctx, agentNode.ID, model.NodeStatusOnline, "1.2.0", "114.114.114.114", nil, &model.HostMeta{
		Hostname: "nj-box.internal",
		OS:       "linux",
	}, now)

	publicSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "SZ-Public",
		Host:        "119.29.29.29",
		TCPPort:     443,
		EnableTCP:   true,
		EnableTrace: true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create public server: %v", err)
	}
	lanSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "LAN-App-01",
		Host:         "192.168.10.20",
		TCPPort:      8080,
		EnableTCP:    true,
		EnableTrace:  true,
		BoundAgentID: agentNode.ID,
		Enabled:      true,
	})
	if err != nil {
		t.Fatalf("create lan server: %v", err)
	}

	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    publicSrv.ID,
		ProbeNodeID: agentNode.ID,
		TsUnix:      now,
		ResolvedIP:  "119.29.29.29",
		EffectiveMs: 22.0,
		Reachable:   true,
	})
	_ = st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:         publicSrv.ID,
		ProbeNodeID:      agentNode.ID,
		TsUnix:           now,
		ResolvedIP:       "119.29.29.29",
		EntryCountry:     "CN",
		EntryCountryName: "中国",
		EntryCity:        "", // deliberately empty before QQWry upload
		Hops: []model.RouteHop{
			{TTL: 1, IP: "114.114.114.114", RTTMs: 8.5},
			{TTL: 2, IP: "119.29.29.29", RTTMs: 22.0},
		},
	})

	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    lanSrv.ID,
		ProbeNodeID: agentNode.ID,
		TsUnix:      now,
		ResolvedIP:  "192.168.10.20",
		EffectiveMs: 1.5,
		Reachable:   true,
	})
	_ = st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:         lanSrv.ID,
		ProbeNodeID:      agentNode.ID,
		TsUnix:           now,
		ResolvedIP:       "192.168.10.20",
		EntryCountryName: "内网/保留",
	})

	// 2. Validate download/upload error handling for invalid targets/kinds.
	badDl := doReq(t, h, http.MethodPost, "/api/admin/geo/download", map[string]string{"target": "invalid"}, cookie)
	if badDl.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid geo download target, got %d body=%s", badDl.Code, badDl.Body.String())
	}
	badUp := doMultipartUpload(t, h, "invalid", "qqwry.dat", []byte("abc"), cookie)
	if badUp.Code != http.StatusBadRequest || !strings.Contains(badUp.Body.String(), "qqwry") {
		t.Fatalf("expected 400 mentioning qqwry, got %d body=%s", badUp.Code, badUp.Body.String())
	}

	// 3. Upload synthetic qqwry.dat and confirm hot-reload succeeds immediately.
	dat := buildSyntheticQQWryDat()
	upRec := doMultipartUpload(t, h, "qqwry", "qqwry.dat", dat, cookie)
	if upRec.Code != http.StatusOK {
		t.Fatalf("qqwry upload failed: status=%d body=%s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		OK     bool              `json:"ok"`
		Status model.GeoDBStatus `json:"status"`
	}
	if err := json.Unmarshal(upRec.Body.Bytes(), &upResp); err != nil {
		t.Fatalf("decode upload resp: %v", err)
	}
	if !upResp.OK || !upResp.Status.QQWryLoaded || upResp.Status.QQWryRecordCount < 3 || upResp.Status.QQWryVersion == "" {
		t.Fatalf("unexpected qqwry status after upload: %+v", upResp.Status)
	}

	// 4. Verify live enrichment on existing records WITHOUT re-running traceroute (authed admin view).
	ovRec := doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil, cookie)
	if ovRec.Code != http.StatusOK {
		t.Fatalf("overview failed: %d %s", ovRec.Code, ovRec.Body.String())
	}
	var ovResp struct {
		Probes  []model.MonitorNode          `json:"probes"`
		Servers []model.AggregatedServerView `json:"servers"`
	}
	if err := json.Unmarshal(ovRec.Body.Bytes(), &ovResp); err != nil {
		t.Fatalf("decode overview: %v", err)
	}

	var foundPublic, foundLAN bool
	for _, sv := range ovResp.Servers {
		switch sv.Server.ID {
		case publicSrv.ID:
			foundPublic = true
			if sv.EntryCountry != "CN" || sv.EntryCountryName != "中国" || sv.EntryCity != "广东省深圳市" {
				t.Errorf("public server live QQWry enrichment mismatch: country=%q name=%q city=%q", sv.EntryCountry, sv.EntryCountryName, sv.EntryCity)
			}
		case lanSrv.ID:
			foundLAN = true
			if sv.EntryCountry != "CN" || sv.EntryCountryName != "中国" || sv.EntryCity != "江苏省南京市" {
				t.Errorf("LAN server bound-agent fallback mismatch: country=%q name=%q city=%q", sv.EntryCountry, sv.EntryCountryName, sv.EntryCity)
			}
			if sv.BoundAgent == nil || sv.BoundAgent.PublicIPGeo == nil || sv.BoundAgent.PublicIPGeo.City != "江苏省南京市" {
				t.Errorf("LAN server BoundAgent.PublicIPGeo mismatch: %+v", sv.BoundAgent)
			}
		}
	}
	if !foundPublic || !foundLAN {
		t.Fatalf("expected both servers in overview, foundPublic=%v foundLAN=%v", foundPublic, foundLAN)
	}

	// 5. Server detail live hop enrichment.
	detRec := doReq(t, h, http.MethodGet, "/api/dashboard/server/"+publicSrv.ID+"/detail?range=24h", nil, cookie)
	if detRec.Code != http.StatusOK {
		t.Fatalf("server detail failed: %d %s", detRec.Code, detRec.Body.String())
	}
	var detResp model.ServerDetailView
	if err := json.Unmarshal(detRec.Body.Bytes(), &detResp); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detResp.Summary.EntryCity != "广东省深圳市" {
		t.Errorf("detail summary EntryCity = %q, want 广东省深圳市", detResp.Summary.EntryCity)
	}
	var hopCityFound bool
	for _, pp := range detResp.PerProbe {
		if pp.LatestTrace != nil && len(pp.LatestTrace.Hops) > 0 && pp.LatestTrace.Hops[0].City == "江苏省南京市" {
			hopCityFound = true
		}
	}
	if !hopCityFound {
		t.Errorf("expected live QQWry hop city 江苏省南京市 in server detail, got %+v", detResp.PerProbe)
	}

	// 6. Stability report & Markdown export live enrichment.
	repRec := doReq(t, h, http.MethodGet, "/api/dashboard/report?range=24h", nil, cookie)
	if repRec.Code != http.StatusOK {
		t.Fatalf("report failed: %d", repRec.Code)
	}
	if !strings.Contains(repRec.Body.String(), "广东省深圳市") || !strings.Contains(repRec.Body.String(), "江苏省南京市") {
		t.Errorf("expected live domestic cities in stability report, got: %s", repRec.Body.String())
	}
	mdRec := doReq(t, h, http.MethodGet, "/api/dashboard/report/export?range=24h&format=md", nil, cookie)
	if mdRec.Code != http.StatusOK || !strings.Contains(mdRec.Body.String(), "广东省深圳市") {
		t.Errorf("expected EntryCity in Markdown export, got: %s", mdRec.Body.String())
	}

	// 7. Admin nodes list includes PublicIPGeo.
	nodesRec := doReq(t, h, http.MethodGet, "/api/admin/nodes", nil, cookie)
	if nodesRec.Code != http.StatusOK {
		t.Fatalf("admin nodes failed: %d", nodesRec.Code)
	}
	var nodesResp struct {
		Nodes []model.MonitorNode `json:"nodes"`
	}
	_ = json.Unmarshal(nodesRec.Body.Bytes(), &nodesResp)
	var adminNodeGeoOK bool
	for _, n := range nodesResp.Nodes {
		if n.ID == agentNode.ID && n.PublicIPGeo != nil && n.PublicIPGeo.City == "江苏省南京市" && n.PublicIPGeo.IP == "114.114.114.114" {
			adminNodeGeoOK = true
		}
	}
	if !adminNodeGeoOK {
		t.Errorf("expected admin nodes to include unmasked PublicIPGeo with 江苏省南京市, got: %s", nodesRec.Body.String())
	}

	// 8. Unauthenticated guest privacy enforcement (guestPrivacyMode=true by default):
	//    - /api/bootstrap hides qqwryPath AND masks probes[*].publicIp + probes[*].publicIpGeo.ip!
	//    - /api/dashboard/* masks all raw public & private IPs including PublicIPGeo.IP!
	guestBoot := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if guestBoot.Code != http.StatusOK {
		t.Fatalf("guest bootstrap failed: %d", guestBoot.Code)
	}
	bootBody := guestBoot.Body.String()
	if strings.Contains(bootBody, "qqwryPath") || strings.Contains(bootBody, "qqwry.dat") {
		t.Errorf("guest bootstrap leaked qqwryPath: %s", bootBody)
	}
	if strings.Contains(bootBody, "114.114.114.114") {
		t.Errorf("guest bootstrap leaked unmasked node public IP (or publicIpGeo.ip): %s", bootBody)
	}
	if !strings.Contains(bootBody, "114.114.*.*") || !strings.Contains(bootBody, "江苏省南京市") {
		t.Errorf("guest bootstrap should retain masked IP 114.114.*.* and city 江苏省南京市: %s", bootBody)
	}

	for _, ep := range []string{
		"/api/dashboard/overview?probeId=all",
		"/api/dashboard/agents",
		"/api/dashboard/agents/" + agentNode.ID + "/history?range=6h",
		"/api/dashboard/server/" + publicSrv.ID + "/detail?range=24h",
		"/api/dashboard/server/" + lanSrv.ID + "/detail?range=24h",
		"/api/dashboard/report?range=24h",
	} {
		gRec := doReq(t, h, http.MethodGet, ep, nil)
		if gRec.Code != http.StatusOK {
			t.Fatalf("guest %s failed: %d", ep, gRec.Code)
		}
		gBody := gRec.Body.String()
		for _, leaked := range []string{"114.114.114.114", "119.29.29.29", "192.168.10.20"} {
			if strings.Contains(gBody, leaked) {
				t.Errorf("guest %s leaked raw IP %q: %s", ep, leaked, gBody)
			}
		}
	}
}

func TestLiveTracerouteEnrichmentPreservesSquattedAndImplausibleSanitization(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "SZ-Aliyun", Role: model.RoleProbe, RegionCode: "CN", RegionName: "广东 深圳",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	target, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "SG-Target", Host: "18.143.237.221", TCPPort: 443, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer failed: %v", err)
	}

	now := time.Now().UTC().Unix()
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: target.ID, ProbeNodeID: probe.ID, TsUnix: now,
		ResolvedIP: "18.143.237.221", EffectiveMs: 51.8, Reachable: true,
	})
	_ = st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:         target.ID,
		ProbeNodeID:      probe.ID,
		TsUnix:           now,
		ResolvedIP:       "18.143.237.221",
		EntryCountry:     "SG",
		EntryCountryName: "新加坡",
		HopCount:         4,
		CountryPath:      []string{"CN", "SG"},
		Hops: []model.RouteHop{
			// Simulate an un-cleaned 11.73.x.x squatted hop plus a low-RTT US Anycast hop (1.1.1.1 at 20ms).
			{TTL: 1, IP: "11.73.1.132", RTTMs: 1.8, CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
			{TTL: 2, IP: "114.114.114.114", RTTMs: 6.0, CountryCode: "CN", CountryName: "中国"},
			{TTL: 3, IP: "1.1.1.1", RTTMs: 20.0, CountryCode: "", CountryName: network.HopCountryNameUnlocated},
			{TTL: 4, IP: "18.143.237.221", RTTMs: 51.8, CountryCode: "SG", CountryName: "新加坡"},
		},
	})

	rec := doReq(t, h, http.MethodGet, "/api/dashboard/server/"+target.ID+"/detail?range=24h&probeId="+probe.ID, nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail request failed: %d body=%s", rec.Code, rec.Body.String())
	}
	var detail model.ServerDetailView
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail failed: %v", err)
	}
	var probeTrace *model.TracerouteSnapshot
	for _, pp := range detail.PerProbe {
		if pp.ProbeNodeID == probe.ID {
			probeTrace = pp.LatestTrace
			break
		}
	}
	if probeTrace == nil || len(probeTrace.Hops) != 4 {
		t.Fatalf("unexpected perProbe trace for %s: %+v", probe.ID, detail.PerProbe)
	}
	hops := probeTrace.Hops
	if !hops[0].IsPrivate || hops[0].CountryCode != "" || hops[0].ASN != 0 {
		t.Fatalf("expected live enrichment to sanitize 11.73.1.132 as private underlay, got %+v", hops[0])
	}
	if hops[2].IsPrivate || hops[2].CountryCode != "" || hops[2].CountryName != network.HopCountryNameUnlocated || hops[2].ASN != 13335 {
		t.Fatalf("expected live enrichment to keep low-RTT Anycast hop unlocated while retaining ASN 13335, got %+v", hops[2])
	}
}
