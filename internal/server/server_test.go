package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func newTestServer(t *testing.T) (*Server, *store.Store, *alert.Engine, string) {
	t.Helper()
	ctx := context.Background()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, _, _, err = st.EnsureBootstrapAdmin(ctx, "admin", "secretpass123")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	geoRes, err := geo.NewResolver(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("geo resolver: %v", err)
	}
	t.Cleanup(func() { _ = geoRes.Close() })

	h := hub.New(st, geoRes, nil)
	eng := alert.NewEngine(st, h.BroadcastAlertEvent)
	eng.SetSyncDispatch(true)
	h.SetAlertEngine(eng)

	webFS := fstest.MapFS{
		"index.html":          &fstest.MapFile{Data: []byte(`<!doctype html><html><body>OwnCore.Ping SPA</body></html>`)},
		"assets/app.js":       &fstest.MapFile{Data: []byte(`console.log("ok");`)},
	}

	srv := New(Options{
		Store:       st,
		Hub:         h,
		AlertEngine: eng,
		Geo:         geoRes,
		WebFS:       webFS,
		Version:     "1.0.0-test",
	})
	return srv, st, eng, "secretpass123"
}

func doReq(t *testing.T, handler http.Handler, method, target string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func loginAdmin(t *testing.T, handler http.Handler, password string) *http.Cookie {
	t.Helper()
	rec := doReq(t, handler, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "admin",
		"password": password,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin login failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	t.Fatalf("missing session cookie on login")
	return nil
}

func TestGuestPrivacyAndRequireLoginEnforcement(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()

	// Seed a server, remote node with public IP, sample, traceroute, and alert event.
	target, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "HK-Core-01",
		GroupName:   "Edge",
		Host:        "hk4.secretcorp.com",
		TCPPort:     8443,
		HTTPURL:     "https://hk4.secretcorp.com:8443/healthz",
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		EnableHTTP:  true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "SH-Probe",
		Role:       model.RoleBoth,
		RegionCode: "CN",
		RegionName: "中国",
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	_ = st.UpdateNodeHeartbeat(ctx, probe.ID, model.NodeStatusOnline, "1.0.0", "107.148.216.70", nil, &model.HostMeta{
		Hostname: "sh-box.secretcorp.com",
		OS:       "linux",
	}, time.Now().UTC().Unix())

	nowUnix := time.Now().UTC().Unix()
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    target.ID,
		ProbeNodeID: probe.ID,
		TsUnix:      nowUnix,
		ResolvedIP:  "203.218.45.67",
		TCPAvgMs:    28.4,
		EffectiveMs: 28.4,
		Reachable:   true,
	})
	_ = st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:         target.ID,
		ProbeNodeID:      probe.ID,
		TsUnix:           nowUnix,
		ResolvedIP:       "203.218.45.67",
		EntryCountry:     "HK",
		EntryCountryName: "香港",
		PrimaryCarrier:   "CN2 GIA/GT",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "59.43.11.22", RTTMs: 12.1, CountryCode: "CN"},
			{TTL: 2, IP: "203.218.45.67", RTTMs: 28.4, CountryCode: "HK"},
		},
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID:  target.ID,
		EventType: model.AlertRuleLatency,
		Severity:  model.SeverityWarn,
		Title:     "延迟升高",
		Detail:    "目标 203.218.45.67 延迟达到 180ms",
		TsUnix:    nowUnix,
	})

	// 1. Enable guest_privacy_mode (requireLogin=false).
	settings, _ := st.GetSettings(ctx)
	settings.GuestPrivacyMode = true
	settings.RequireLogin = false
	_, _ = st.SaveSettings(ctx, settings)

	// Unauthenticated overview MUST NOT leak real hostname, IP, port, URL, or node public IP.
	rec := doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, secret := range []string{"hk4.secretcorp.com", "203.218.45.67", "107.148.216.70", "59.43.11.22", "8443", "sh-box.secretcorp.com"} {
		if strings.Contains(body, secret) {
			t.Errorf("guest privacy mode leaked %q in overview response: %s", secret, body)
		}
	}

	// Unauthenticated detail & report export MUST also mask everything.
	detailRec := doReq(t, h, http.MethodGet, "/api/dashboard/server/"+target.ID+"/detail?range=24h", nil)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", detailRec.Code, detailRec.Body.String())
	}
	for _, secret := range []string{"hk4.secretcorp.com", "203.218.45.67", "59.43.11.22", "8443"} {
		if strings.Contains(detailRec.Body.String(), secret) {
			t.Errorf("guest privacy mode leaked %q in detail response", secret)
		}
	}

	mdRec := doReq(t, h, http.MethodGet, "/api/dashboard/report/export?range=24h&format=md", nil)
	if mdRec.Code != http.StatusOK || !strings.Contains(mdRec.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("markdown export failed: status=%d ct=%s", mdRec.Code, mdRec.Header().Get("Content-Type"))
	}
	if strings.Contains(mdRec.Body.String(), "hk4.secretcorp.com") || strings.Contains(mdRec.Body.String(), "203.218.45.67") {
		t.Errorf("guest privacy mode leaked sensitive address in markdown export")
	}

	// 2. Authenticated admin sees unmasked values!
	cookie := loginAdmin(t, h, adminPass)
	authedRec := doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil, cookie)
	if authedRec.Code != http.StatusOK {
		t.Fatalf("authed overview status=%d", authedRec.Code)
	}
	if !strings.Contains(authedRec.Body.String(), "hk4.secretcorp.com") || !strings.Contains(authedRec.Body.String(), "203.218.45.67") {
		t.Errorf("authenticated admin should see unmasked host & IP")
	}

	// 3. Enable require_login=true -> unauthenticated dashboard endpoints return 401; bootstrap returns 200 with empty probes.
	settings.RequireLogin = true
	_, _ = st.SaveSettings(ctx, settings)

	unauthOverview := doReq(t, h, http.MethodGet, "/api/dashboard/overview", nil)
	if unauthOverview.Code != http.StatusUnauthorized || !strings.Contains(unauthOverview.Body.String(), `"requireLogin":true`) {
		t.Fatalf("expected 401 with requireLogin:true, got status=%d body=%s", unauthOverview.Code, unauthOverview.Body.String())
	}
	unauthAgents := doReq(t, h, http.MethodGet, "/api/dashboard/agents", nil)
	if unauthAgents.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /api/dashboard/agents, got %d", unauthAgents.Code)
	}
	bootRec := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if bootRec.Code != http.StatusOK || strings.Contains(bootRec.Body.String(), "SH-Probe") {
		t.Fatalf("expected safe 200 bootstrap without node names when locked, got status=%d body=%s", bootRec.Code, bootRec.Body.String())
	}
	// Admin cookie still allowed!
	authedAgents := doReq(t, h, http.MethodGet, "/api/dashboard/agents", nil, cookie)
	if authedAgents.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated admin on /api/dashboard/agents, got %d", authedAgents.Code)
	}
}

func TestAdminCRUDInstallScriptsAndSPAFallback(t *testing.T) {
	srv, _, eng, adminPass := newTestServer(t)
	h := srv.Handler()

	// Unauthenticated admin endpoint rejected with 401.
	if rec := doReq(t, h, http.MethodGet, "/api/admin/settings", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauth /api/admin/settings, got %d", rec.Code)
	}

	cookie := loginAdmin(t, h, adminPass)

	// Toggle monitoring off and back on.
	toggleRec := doReq(t, h, http.MethodPost, "/api/admin/monitoring/toggle", map[string]bool{"enabled": false}, cookie)
	if toggleRec.Code != http.StatusOK || !strings.Contains(toggleRec.Body.String(), `"monitoringEnabled":false`) {
		t.Fatalf("toggle failed: status=%d body=%s", toggleRec.Code, toggleRec.Body.String())
	}

	// Batch import servers.
	batchRec := doReq(t, h, http.MethodPost, "/api/admin/servers/batch", map[string]string{
		"lines": "Tokyo-01,jp1.example.com,443,Asia\n1.1.1.1:443\n# comment line\n8.8.8.8",
	}, cookie)
	if batchRec.Code != http.StatusCreated {
		t.Fatalf("batch servers failed: status=%d body=%s", batchRec.Code, batchRec.Body.String())
	}
	var batchResp struct {
		Count   int                  `json:"count"`
		Created []model.ServerTarget `json:"created"`
	}
	_ = json.Unmarshal(batchRec.Body.Bytes(), &batchResp)
	if batchResp.Count != 3 {
		t.Fatalf("expected 3 created servers, got %d", batchResp.Count)
	}

	// Create node -> returns one-time plaintext token; rotate token -> returns new token.
	nodeRec := doReq(t, h, http.MethodPost, "/api/admin/nodes", map[string]any{
		"name":       "SG-Probe-01",
		"role":       "probe",
		"regionCode": "SG",
		"regionName": "新加坡",
		"latitude":   1.35,
		"longitude":  103.82,
	}, cookie)
	if nodeRec.Code != http.StatusCreated {
		t.Fatalf("create node failed: status=%d body=%s", nodeRec.Code, nodeRec.Body.String())
	}
	var nodeResp struct {
		Node  model.MonitorNode `json:"node"`
		Token string            `json:"token"`
	}
	_ = json.Unmarshal(nodeRec.Body.Bytes(), &nodeResp)
	if !strings.HasPrefix(nodeResp.Token, "ocp_") {
		t.Fatalf("expected ocp_ token, got %q", nodeResp.Token)
	}
	// Verify public bootstrap NEVER exposes token or tokenHash.
	bootRec := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if strings.Contains(bootRec.Body.String(), nodeResp.Token) || strings.Contains(bootRec.Body.String(), "tokenHash") {
		t.Fatalf("bootstrap leaked node token or hash!")
	}

	rotRec := doReq(t, h, http.MethodPost, "/api/admin/nodes/"+nodeResp.Node.ID+"/rotate-token", nil, cookie)
	if rotRec.Code != http.StatusOK || strings.Contains(rotRec.Body.String(), nodeResp.Token) {
		t.Fatalf("rotate token failed: status=%d body=%s", rotRec.Code, rotRec.Body.String())
	}

	// Protected center node cannot be deleted.
	delCenter := doReq(t, h, http.MethodDelete, "/api/admin/nodes/center", nil, cookie)
	if delCenter.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting center node, got %d", delCenter.Code)
	}

	// Alert channel CRUD + Test Send.
	eng.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})
	chRec := doReq(t, h, http.MethodPost, "/api/admin/alerts/channels", model.AlertChannel{
		Name:        "Ops Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://hooks.example.test/ping"},
		Enabled:     true,
	}, cookie)
	if chRec.Code != http.StatusCreated {
		t.Fatalf("create alert channel failed: %d %s", chRec.Code, chRec.Body.String())
	}
	var chResp struct {
		Channel model.AlertChannel `json:"channel"`
	}
	_ = json.Unmarshal(chRec.Body.Bytes(), &chResp)

	testChRec := doReq(t, h, http.MethodPost, "/api/admin/alerts/channels/"+chResp.Channel.ID+"/test", nil, cookie)
	if testChRec.Code != http.StatusOK || !strings.Contains(testChRec.Body.String(), `"ok":true`) {
		t.Fatalf("test alert channel failed: %d %s", testChRec.Code, testChRec.Body.String())
	}

	// Change admin password & verify login with new password.
	pwRec := doReq(t, h, http.MethodPost, "/api/admin/password", map[string]string{
		"oldPassword": adminPass,
		"newPassword": "newStrongPass456",
	}, cookie)
	if pwRec.Code != http.StatusOK {
		t.Fatalf("change password failed: %d %s", pwRec.Code, pwRec.Body.String())
	}
	_ = loginAdmin(t, h, "newStrongPass456")

	// Install scripts rendering.
	shRec := doReq(t, h, http.MethodGet, "/api/install/agent.sh?server=https://ping.example.com&token=ocp_test123&mode=both", nil)
	if shRec.Code != http.StatusOK || !strings.Contains(shRec.Body.String(), "wss://ping.example.com/ws/node") || !strings.Contains(shRec.Body.String(), "ocp_test123") {
		t.Fatalf("unexpected agent.sh output: status=%d body=%s", shRec.Code, shRec.Body.String())
	}
	psRec := doReq(t, h, http.MethodGet, "/api/install/agent.ps1?server=http://10.0.0.5:8080&token=ocp_win&mode=agent", nil)
	if psRec.Code != http.StatusOK || !strings.Contains(psRec.Body.String(), "ws://10.0.0.5:8080/ws/node") || !strings.Contains(psRec.Body.String(), "ocp_win") {
		t.Fatalf("unexpected agent.ps1 output: status=%d body=%s", psRec.Code, psRec.Body.String())
	}

	// SPA routing & API 404 separation.
	spaRec := doReq(t, h, http.MethodGet, "/admin/nodes", nil)
	if spaRec.Code != http.StatusOK || !strings.Contains(spaRec.Body.String(), "OwnCore.Ping SPA") {
		t.Fatalf("expected SPA index.html fallback for /admin/nodes, got %d %s", spaRec.Code, spaRec.Body.String())
	}
	assetRec := doReq(t, h, http.MethodGet, "/assets/app.js", nil)
	if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Body.String(), `console.log("ok")`) {
		t.Fatalf("expected static asset serving, got %d %s", assetRec.Code, assetRec.Body.String())
	}
	api404 := doReq(t, h, http.MethodGet, "/api/does-not-exist", nil)
	if api404.Code != http.StatusNotFound || !strings.Contains(api404.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON 404 for unknown /api route, got %d %s", api404.Code, api404.Body.String())
	}
}

func TestDashboardMonitorAgentHistoryAndSSEPrivacy(t *testing.T) {
	ctx := context.Background()
	srv, st, _, _ := newTestServer(t)
	h := srv.Handler()

	agent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "JP-Agent-01",
		Role:       model.RoleAgent,
		RegionCode: "JP",
		RegionName: "日本",
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	nowUnix := time.Now().UTC().Unix()
	_ = st.InsertHostMetric(ctx, model.HostMetric{
		NodeID:    agent.ID,
		TsUnix:    nowUnix - 60,
		CPUPct:    32.5,
		MemUsed:   1024,
		MemTotal:  4096,
		DiskUsed:  10000,
		DiskTotal: 50000,
		NetRxBps:  50000,
		NetTxBps:  25000,
	})

	// Enable guest privacy mode and query monitor & agent history endpoints.
	settings, _ := st.GetSettings(ctx)
	settings.GuestPrivacyMode = true
	_, _ = st.SaveSettings(ctx, settings)

	monRec := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?probeId=all&range=24h", nil)
	if monRec.Code != http.StatusOK || !strings.Contains(monRec.Body.String(), `"policy"`) {
		t.Fatalf("monitor endpoint failed: status=%d body=%s", monRec.Code, monRec.Body.String())
	}

	histRec := doReq(t, h, http.MethodGet, "/api/dashboard/agents/"+agent.ID+"/history?range=6h", nil)
	if histRec.Code != http.StatusOK || !strings.Contains(histRec.Body.String(), `"cpuPct":32.5`) {
		t.Fatalf("agent history endpoint failed: status=%d body=%s", histRec.Code, histRec.Body.String())
	}

	// SSE stream test with cancellation: verify connected event and masked alert_event.
	streamCtx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(streamCtx)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(rec, req)
	}()

	time.Sleep(40 * time.Millisecond)
	srv.hub.BroadcastAlertEvent(model.AlertEvent{
		EventType: model.AlertRuleOutage,
		Severity:  model.SeverityCritical,
		Title:     "不可达",
		Detail:    "连接 198.51.100.42 失败",
		TsUnix:    nowUnix,
	})
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done

	sseBody := rec.Body.String()
	if !strings.Contains(sseBody, "event: connected") || !strings.Contains(sseBody, "event: alert_event") {
		t.Fatalf("expected connected and alert_event in SSE stream, got: %s", sseBody)
	}
	if strings.Contains(sseBody, "198.51.100.42") || !strings.Contains(sseBody, "198.51.*.*") {
		t.Fatalf("expected masked IP in guest SSE alert_event, got: %s", sseBody)
	}
}
