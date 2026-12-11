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

func TestMaskIPHostAndText(t *testing.T) {
	ipCases := []struct {
		in   string
		want string
	}{
		{"107.148.216.70", "107.148.*.*"},
		{"1.1.1.1/24", "1.1.*.*/24"},
		{"1.1.1.1:443", "1.1.*.*"},
		{"2001:db8:85a3::8a2e:370:7334", "2001:db8::*"},
		{"[2606:4700:4700::1111]:443", "2606:4700::*"},
		{"2400:3200::1/64", "2400:3200::*/64"},
		{"fe80::1234%eth0", "fe80::*"},
		{"::1", "::*"},
		{"::ffff:192.0.2.128", "::ffff:192.0.*.*"},
		{"107.148.*.*", "107.148.*.*"},
		{"2001:db8::*", "2001:db8::*"},
	}
	for _, tc := range ipCases {
		if got := MaskIP(tc.in); got != tc.want {
			t.Errorf("MaskIP(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := MaskHost("1.1.1.1:443"); got != "1.1.*.*" {
		t.Errorf("MaskHost(1.1.1.1:443) = %q, want 1.1.*.*", got)
	}
	if got := MaskHost("[2606:4700:4700::1111]:443"); got != "2606:4700::*" {
		t.Errorf("MaskHost([2606:4700:4700::1111]:443) = %q, want 2606:4700::*", got)
	}

	text := "2026-11-30T15:15:38Z dial tcp [2606:4700:4700::1111]:8443 & 2001:db8:85a3::8a2e:370:7334 & ::ffff:198.51.100.77 & 192.0.2.55:9443 via https://[2400:3200::1]:8443/healthz (foo::bar)"
	masked := MaskText(text)
	for _, forbidden := range []string{
		"2606:4700:4700::1111",
		"2001:db8:85a3::8a2e:370:7334",
		"198.51.100.77",
		"192.0.2.55",
		"2400:3200::1",
		"8443",
		"9443",
		"/healthz",
	} {
		if strings.Contains(masked, forbidden) {
			t.Errorf("MaskText leaked %q in %q", forbidden, masked)
		}
	}
	// Timestamp and non-IP identifiers must be preserved.
	if !strings.Contains(masked, "2026-11-30T15:15:38Z") {
		t.Errorf("MaskText corrupted ISO timestamp: %q", masked)
	}
	if !strings.Contains(masked, "foo::bar") {
		t.Errorf("MaskText corrupted non-IP identifier foo::bar: %q", masked)
	}
	// Idempotency check.
	if again := MaskText(masked); again != masked {
		t.Errorf("MaskText is not idempotent: first=%q second=%q", masked, again)
	}
}

func TestGuestPrivacyAndRequireLoginEnforcement(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()

	// Seed a domain server, an IPv4 server with empty Name, an IPv6 server with empty Name,
	// a dual-role probe/agent node with public IP & host metrics, samples, traceroutes, and alert events.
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
		t.Fatalf("create domain server: %v", err)
	}
	ipv4Target, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "", // empty name falls back to raw IPv4 host
		GroupName:   "Direct",
		Host:        "1.1.1.1",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create ipv4 server: %v", err)
	}
	ipv6Target, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "", // empty name falls back to raw IPv6 host
		GroupName:   "IPv6",
		Host:        "2606:4700:4700::1111",
		TCPPort:     8443,
		HTTPURL:     "https://[2606:4700:4700::1111]:8443/status",
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		EnableHTTP:  true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create ipv6 server: %v", err)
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
	nowUnix := time.Now().UTC().Unix()
	_ = st.UpdateNodeHeartbeat(ctx, probe.ID, model.NodeStatusOnline, "1.0.0", "107.148.216.70", nil, &model.HostMeta{
		Hostname: "sh-box.secretcorp.com",
		OS:       "linux",
	}, nowUnix)
	_ = st.InsertHostMetric(ctx, model.HostMetric{
		NodeID:    probe.ID,
		TsUnix:    nowUnix - 30,
		CPUPct:    21.5,
		MemUsed:   2048,
		MemTotal:  8192,
		DiskUsed:  10000,
		DiskTotal: 50000,
	})

	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    target.ID,
		ProbeNodeID: probe.ID,
		TsUnix:      nowUnix,
		ResolvedIP:  "203.218.45.67",
		TCPAvgMs:    28.4,
		EffectiveMs: 28.4,
		Reachable:   true,
	})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    ipv4Target.ID,
		ProbeNodeID: probe.ID,
		TsUnix:      nowUnix,
		ResolvedIP:  "1.1.1.1",
		TCPAvgMs:    18.2,
		EffectiveMs: 18.2,
		Reachable:   true,
	})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:         ipv6Target.ID,
		ProbeNodeID:      probe.ID,
		TsUnix:           nowUnix,
		ResolvedIP:       "2606:4700:4700::1111",
		EffectiveLossPct: 100,
		Reachable:        false,
		ErrorMsg:         "dial tcp [2606:4700:4700::1111]:8443: i/o timeout",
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
	_ = st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:         ipv6Target.ID,
		ProbeNodeID:      probe.ID,
		TsUnix:           nowUnix,
		ResolvedIP:       "2606:4700:4700::1111",
		EntryCountry:     "US",
		EntryCountryName: "美国",
		PrimaryCarrier:   "Cloudflare",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "2001:db8:85a3::8a2e:370:7334", RTTMs: 14.5, CountryCode: "CN"},
			{TTL: 2, IP: "::ffff:198.51.100.77", RTTMs: 32.0, CountryCode: "US"},
			{TTL: 3, IP: "2606:4700:4700::1111", RTTMs: 41.2, CountryCode: "US"},
		},
	})

	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID:   target.ID,
		TargetName: target.Name,
		EventType:  model.AlertRuleLatency,
		Severity:   model.SeverityWarn,
		Title:      "延迟升高",
		Detail:     "目标 203.218.45.67 延迟达到 180ms",
		TsUnix:     nowUnix,
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID:   ipv4Target.ID,
		TargetName: ipv4Target.Name, // "1.1.1.1"
		EventType:  model.AlertRuleLatency,
		Severity:   model.SeverityWarn,
		Title:      "1.1.1.1 抖动升高",
		Detail:     "目标 1.1.1.1 抖动超过阈值",
		TsUnix:     nowUnix,
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID:   ipv6Target.ID,
		TargetName: ipv6Target.Name, // "2606:4700:4700::1111"
		EventType:  model.AlertRuleOutage,
		Severity:   model.SeverityCritical,
		Title:      "2606:4700:4700::1111 不可达",
		Detail:     "经 2001:db8:85a3::8a2e:370:7334 连接 2606:4700:4700::1111 失败",
		TsUnix:     nowUnix,
	})

	// 1. DEFAULT SETTINGS (do NOT manually toggle GuestPrivacyMode!) must enforce guest privacy.
	allSecrets := []string{
		"hk4.secretcorp.com",
		"203.218.45.67",
		"107.148.216.70",
		"59.43.11.22",
		"8443",
		"sh-box.secretcorp.com",
		"1.1.1.1",
		"2606:4700:4700::1111",
		"2001:db8:85a3::8a2e:370:7334",
		"198.51.100.77",
	}

	assertNoLeaks := func(name, body string, checkPrivacyFlag bool) {
		t.Helper()
		if checkPrivacyFlag {
			var flag struct {
				PrivacyEnforced bool `json:"privacyEnforced"`
			}
			if err := json.Unmarshal([]byte(body), &flag); err != nil || !flag.PrivacyEnforced {
				t.Errorf("%s expected privacyEnforced:true under default settings (err=%v), body=%s", name, err, body)
			}
		}
		for _, secret := range allSecrets {
			if strings.Contains(body, secret) {
				t.Errorf("%s leaked %q under default guest privacy mode: %s", name, secret, body)
			}
		}
	}

	// /api/bootstrap
	bootDefault := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if bootDefault.Code != http.StatusOK {
		t.Fatalf("bootstrap status=%d body=%s", bootDefault.Code, bootDefault.Body.String())
	}
	if !strings.Contains(bootDefault.Body.String(), `"guestPrivacyMode":true`) {
		t.Fatalf("bootstrap expected guestPrivacyMode:true by default, body=%s", bootDefault.Body.String())
	}
	assertNoLeaks("/api/bootstrap", bootDefault.Body.String(), true)

	// /api/dashboard/overview
	rec := doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	assertNoLeaks("/api/dashboard/overview", rec.Body.String(), true)
	if !strings.Contains(rec.Body.String(), `"1.1.*.*"`) || !strings.Contains(rec.Body.String(), `"2606:4700::*"`) {
		t.Errorf("overview expected masked IPv4/IPv6 names & hosts, got: %s", rec.Body.String())
	}

	// /api/dashboard/server/{id}/detail (domain, IPv4, IPv6)
	for _, id := range []string{target.ID, ipv4Target.ID, ipv6Target.ID} {
		detailRec := doReq(t, h, http.MethodGet, "/api/dashboard/server/"+id+"/detail?range=24h", nil)
		if detailRec.Code != http.StatusOK {
			t.Fatalf("detail %s status=%d body=%s", id, detailRec.Code, detailRec.Body.String())
		}
		assertNoLeaks("/api/dashboard/server/"+id+"/detail", detailRec.Body.String(), true)
	}

	// /api/dashboard/monitor
	monRec := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?probeId=all&range=24h", nil)
	if monRec.Code != http.StatusOK {
		t.Fatalf("monitor status=%d body=%s", monRec.Code, monRec.Body.String())
	}
	assertNoLeaks("/api/dashboard/monitor", monRec.Body.String(), true)

	// /api/dashboard/agents
	agRec := doReq(t, h, http.MethodGet, "/api/dashboard/agents", nil)
	if agRec.Code != http.StatusOK {
		t.Fatalf("agents status=%d body=%s", agRec.Code, agRec.Body.String())
	}
	assertNoLeaks("/api/dashboard/agents", agRec.Body.String(), true)

	// /api/dashboard/agents/{id}/history
	histRec := doReq(t, h, http.MethodGet, "/api/dashboard/agents/"+probe.ID+"/history?range=6h", nil)
	if histRec.Code != http.StatusOK {
		t.Fatalf("agent history status=%d body=%s", histRec.Code, histRec.Body.String())
	}
	assertNoLeaks("/api/dashboard/agents/{id}/history", histRec.Body.String(), true)

	// /api/dashboard/report
	repRec := doReq(t, h, http.MethodGet, "/api/dashboard/report?range=24h", nil)
	if repRec.Code != http.StatusOK {
		t.Fatalf("report status=%d body=%s", repRec.Code, repRec.Body.String())
	}
	assertNoLeaks("/api/dashboard/report", repRec.Body.String(), true)

	// /api/dashboard/report/export (md + json)
	mdRec := doReq(t, h, http.MethodGet, "/api/dashboard/report/export?range=24h&format=md", nil)
	if mdRec.Code != http.StatusOK || !strings.Contains(mdRec.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("markdown export failed: status=%d ct=%s", mdRec.Code, mdRec.Header().Get("Content-Type"))
	}
	assertNoLeaks("/api/dashboard/report/export?format=md", mdRec.Body.String(), false)

	jsonExpRec := doReq(t, h, http.MethodGet, "/api/dashboard/report/export?range=24h&format=json", nil)
	if jsonExpRec.Code != http.StatusOK || !strings.Contains(jsonExpRec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("json export failed: status=%d ct=%s", jsonExpRec.Code, jsonExpRec.Header().Get("Content-Type"))
	}
	assertNoLeaks("/api/dashboard/report/export?format=json", jsonExpRec.Body.String(), true)

	// 2. Authenticated admin sees full unmasked values even while guestPrivacyMode=true!
	cookie := loginAdmin(t, h, adminPass)
	authedRec := doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil, cookie)
	if authedRec.Code != http.StatusOK {
		t.Fatalf("authed overview status=%d", authedRec.Code)
	}
	authedBody := authedRec.Body.String()
	if !strings.Contains(authedBody, `"privacyEnforced":false`) {
		t.Errorf("authenticated admin should have privacyEnforced:false, got: %s", authedBody)
	}
	for _, expected := range []string{"hk4.secretcorp.com", "203.218.45.67", "107.148.216.70", "1.1.1.1", "2606:4700:4700::1111"} {
		if !strings.Contains(authedBody, expected) {
			t.Errorf("authenticated admin should see unmasked %q", expected)
		}
	}

	// 3. Admin can explicitly disable guestPrivacyMode in settings if desired.
	settings, _ := st.GetSettings(ctx)
	settings.GuestPrivacyMode = false
	putRec := doReq(t, h, http.MethodPut, "/api/admin/settings", settings, cookie)
	if putRec.Code != http.StatusOK {
		t.Fatalf("disable guestPrivacyMode failed: status=%d body=%s", putRec.Code, putRec.Body.String())
	}
	publicUnmasked := doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil)
	if publicUnmasked.Code != http.StatusOK {
		t.Fatalf("unmasked overview status=%d", publicUnmasked.Code)
	}
	if !strings.Contains(publicUnmasked.Body.String(), `"privacyEnforced":false`) ||
		!strings.Contains(publicUnmasked.Body.String(), "1.1.1.1") ||
		!strings.Contains(publicUnmasked.Body.String(), "2606:4700:4700::1111") {
		t.Errorf("expected unmasked IPs when admin explicitly disables guestPrivacyMode")
	}

	// 4. Enable require_login=true -> unauthenticated dashboard endpoints return 401; bootstrap returns 200 with empty probes.
	settings.GuestPrivacyMode = true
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

	// Default settings enforce guest privacy without manual toggle.
	monRec := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?probeId=all&range=24h", nil)
	if monRec.Code != http.StatusOK || !strings.Contains(monRec.Body.String(), `"policy"`) || !strings.Contains(monRec.Body.String(), `"privacyEnforced":true`) {
		t.Fatalf("monitor endpoint failed: status=%d body=%s", monRec.Code, monRec.Body.String())
	}

	histRec := doReq(t, h, http.MethodGet, "/api/dashboard/agents/"+agent.ID+"/history?range=6h", nil)
	if histRec.Code != http.StatusOK || !strings.Contains(histRec.Body.String(), `"cpuPct":32.5`) || !strings.Contains(histRec.Body.String(), `"privacyEnforced":true`) {
		t.Fatalf("agent history endpoint failed: status=%d body=%s", histRec.Code, histRec.Body.String())
	}

	// SSE stream test with cancellation: verify connected event, default masked IPv4 & IPv6 alert_event,
	// and dynamic privacy update when settings_update toggles guestPrivacyMode while stream is open.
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
		TargetName: "198.51.100.42",
		EventType:  model.AlertRuleOutage,
		Severity:   model.SeverityCritical,
		Title:      "不可达",
		Detail:     "连接 198.51.100.42 和 2606:4700:4700::1111 失败",
		TsUnix:     nowUnix,
	})
	time.Sleep(30 * time.Millisecond)

	// Toggle guestPrivacyMode off dynamically via settings_update SSE.
	settings, _ := st.GetSettings(ctx)
	settings.GuestPrivacyMode = false
	srv.hub.BroadcastSettings(settings)
	time.Sleep(20 * time.Millisecond)
	srv.hub.BroadcastAlertEvent(model.AlertEvent{
		TargetName: "203.0.113.9",
		EventType:  model.AlertRuleLatency,
		Severity:   model.SeverityWarn,
		Title:      "延迟升高",
		Detail:     "连接 203.0.113.9 延迟升高",
		TsUnix:     nowUnix,
	})
	time.Sleep(20 * time.Millisecond)

	// Re-enable guestPrivacyMode dynamically via settings_update SSE.
	settings.GuestPrivacyMode = true
	srv.hub.BroadcastSettings(settings)
	time.Sleep(20 * time.Millisecond)
	srv.hub.BroadcastAlertEvent(model.AlertEvent{
		TargetName: "192.0.2.88",
		EventType:  model.AlertRuleOutage,
		Severity:   model.SeverityCritical,
		Title:      "再次中断",
		Detail:     "连接 192.0.2.88 失败",
		TsUnix:     nowUnix,
	})
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-done

	sseBody := rec.Body.String()
	if !strings.Contains(sseBody, "event: connected") || !strings.Contains(sseBody, "event: alert_event") {
		t.Fatalf("expected connected and alert_event in SSE stream, got: %s", sseBody)
	}
	if strings.Contains(sseBody, "198.51.100.42") || !strings.Contains(sseBody, "198.51.*.*") {
		t.Fatalf("expected masked IPv4 in default guest SSE alert_event, got: %s", sseBody)
	}
	if strings.Contains(sseBody, "2606:4700:4700::1111") || !strings.Contains(sseBody, "2606:4700::*") {
		t.Fatalf("expected masked IPv6 in default guest SSE alert_event, got: %s", sseBody)
	}
	if !strings.Contains(sseBody, "203.0.113.9") {
		t.Fatalf("expected unmasked IP after settings_update disabled guestPrivacyMode, got: %s", sseBody)
	}
	if strings.Contains(sseBody, "192.0.2.88") || !strings.Contains(sseBody, "192.0.*.*") {
		t.Fatalf("expected masked IP after settings_update re-enabled guestPrivacyMode, got: %s", sseBody)
	}
}

func TestICPFilingConfigurationBootstrapAndSSE(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	// 1. Default bootstrap has icpEnabled=false and empty filing fields.
	defBoot := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if defBoot.Code != http.StatusOK {
		t.Fatalf("default bootstrap failed: %d %s", defBoot.Code, defBoot.Body.String())
	}
	var bootPayload struct {
		ICPEnabled           bool   `json:"icpEnabled"`
		ICPNumber            string `json:"icpNumber"`
		ICPURL               string `json:"icpUrl"`
		PublicSecurityNumber string `json:"publicSecurityNumber"`
		RequireLogin         bool   `json:"requireLogin"`
		PrivacyEnforced      bool   `json:"privacyEnforced"`
	}
	if err := json.Unmarshal(defBoot.Body.Bytes(), &bootPayload); err != nil {
		t.Fatalf("unmarshal default bootstrap: %v", err)
	}
	if bootPayload.ICPEnabled || bootPayload.ICPNumber != "" || bootPayload.PublicSecurityNumber != "" {
		t.Fatalf("expected ICP disabled & empty by default, got %+v", bootPayload)
	}

	// 2. Subscribe to SSE stream to verify live settings_update propagation.
	streamCtx, cancel := context.WithCancel(context.Background())
	streamReq := httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(streamCtx)
	streamRec := httptest.NewRecorder()
	streamDone := make(chan struct{})
	go func() {
		defer close(streamDone)
		h.ServeHTTP(streamRec, streamReq)
	}()
	time.Sleep(40 * time.Millisecond)

	// 3. Configure ICP + Public Security filing via Admin API with an unsafe URL that must sanitize back to official MIIT URL.
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	settings.ICPEnabled = true
	settings.ICPNumber = "  京ICP备2026001234号-1  "
	settings.ICPURL = "javascript:alert(1)"
	settings.PublicSecurityNumber = "  京公网安备 11010502051234号  "
	settings.GuestPrivacyMode = true

	putRec := doReq(t, h, http.MethodPut, "/api/admin/settings", settings, cookie)
	if putRec.Code != http.StatusOK {
		t.Fatalf("update settings failed: %d %s", putRec.Code, putRec.Body.String())
	}
	time.Sleep(40 * time.Millisecond)
	cancel()
	<-streamDone

	// Verify SSE broadcasted sanitized ICP fields.
	sseBody := streamRec.Body.String()
	if !strings.Contains(sseBody, "event: settings_update") ||
		!strings.Contains(sseBody, `"icpEnabled":true`) ||
		!strings.Contains(sseBody, `"icpNumber":"京ICP备2026001234号-1"`) ||
		!strings.Contains(sseBody, `"icpUrl":"https://beian.miit.gov.cn/"`) ||
		!strings.Contains(sseBody, `"publicSecurityNumber":"京公网安备 11010502051234号"`) {
		t.Fatalf("expected sanitized ICP fields in SSE settings_update, got: %s", sseBody)
	}

	// 4. Guest bootstrap under guestPrivacyMode=true must still expose unmasked ICP info.
	pubBoot := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if pubBoot.Code != http.StatusOK {
		t.Fatalf("public bootstrap failed: %d %s", pubBoot.Code, pubBoot.Body.String())
	}
	bootPayload = struct {
		ICPEnabled           bool   `json:"icpEnabled"`
		ICPNumber            string `json:"icpNumber"`
		ICPURL               string `json:"icpUrl"`
		PublicSecurityNumber string `json:"publicSecurityNumber"`
		RequireLogin         bool   `json:"requireLogin"`
		PrivacyEnforced      bool   `json:"privacyEnforced"`
	}{}
	if err := json.Unmarshal(pubBoot.Body.Bytes(), &bootPayload); err != nil {
		t.Fatalf("unmarshal public bootstrap: %v", err)
	}
	if !bootPayload.ICPEnabled ||
		!bootPayload.PrivacyEnforced ||
		bootPayload.ICPNumber != "京ICP备2026001234号-1" ||
		bootPayload.ICPURL != model.DefaultICPURL ||
		bootPayload.PublicSecurityNumber != "京公网安备 11010502051234号" {
		t.Fatalf("unexpected guest bootstrap ICP payload: %+v", bootPayload)
	}

	// 5. Even when requireLogin=true, unauthenticated /api/bootstrap must still expose ICP info for login footer compliance.
	settings.RequireLogin = true
	if putLocked := doReq(t, h, http.MethodPut, "/api/admin/settings", settings, cookie); putLocked.Code != http.StatusOK {
		t.Fatalf("enable requireLogin failed: %d %s", putLocked.Code, putLocked.Body.String())
	}
	lockedBoot := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if lockedBoot.Code != http.StatusOK {
		t.Fatalf("locked bootstrap failed: %d %s", lockedBoot.Code, lockedBoot.Body.String())
	}
	bootPayload = struct {
		ICPEnabled           bool   `json:"icpEnabled"`
		ICPNumber            string `json:"icpNumber"`
		ICPURL               string `json:"icpUrl"`
		PublicSecurityNumber string `json:"publicSecurityNumber"`
		RequireLogin         bool   `json:"requireLogin"`
		PrivacyEnforced      bool   `json:"privacyEnforced"`
	}{}
	if err := json.Unmarshal(lockedBoot.Body.Bytes(), &bootPayload); err != nil {
		t.Fatalf("unmarshal locked bootstrap: %v", err)
	}
	if !bootPayload.RequireLogin ||
		!bootPayload.ICPEnabled ||
		bootPayload.ICPNumber != "京ICP备2026001234号-1" ||
		bootPayload.ICPURL != model.DefaultICPURL ||
		bootPayload.PublicSecurityNumber != "京公网安备 11010502051234号" {
		t.Fatalf("expected ICP info on requireLogin bootstrap, got: %+v", bootPayload)
	}

	// 6. Disabling icpEnabled hides values from public bootstrap while retaining them in admin settings.
	settings.ICPEnabled = false
	settings.RequireLogin = false
	if putOff := doReq(t, h, http.MethodPut, "/api/admin/settings", settings, cookie); putOff.Code != http.StatusOK {
		t.Fatalf("disable ICP failed: %d %s", putOff.Code, putOff.Body.String())
	}
	offBoot := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if strings.Contains(offBoot.Body.String(), "京ICP备2026001234号-1") || strings.Contains(offBoot.Body.String(), "11010502051234") {
		t.Fatalf("expected disabled ICP numbers hidden from public bootstrap, got: %s", offBoot.Body.String())
	}
	adminGet := doReq(t, h, http.MethodGet, "/api/admin/settings", nil, cookie)
	if adminGet.Code != http.StatusOK || !strings.Contains(adminGet.Body.String(), "京ICP备2026001234号-1") {
		t.Fatalf("expected admin settings to retain stored ICP number when toggled off, got: %d %s", adminGet.Code, adminGet.Body.String())
	}
}

func TestAdminServersBatchManageAndDelete(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()

	// Seed three servers.
	s1, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "HK-01",
		GroupName:   "默认分组",
		Host:        "1.1.1.1",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
		Tags:        []string{"香港"},
	})
	if err != nil {
		t.Fatalf("create s1: %v", err)
	}
	s2, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "JP-01",
		GroupName:   "默认分组",
		Host:        "8.8.8.8",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  false,
		EnableTrace: true,
		Enabled:     true,
		Tags:        []string{"日本"},
	})
	if err != nil {
		t.Fatalf("create s2: %v", err)
	}
	s3, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "US-01",
		GroupName:   "美洲分组",
		Host:        "9.9.9.9",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
		Tags:        []string{"美国"},
	})
	if err != nil {
		t.Fatalf("create s3: %v", err)
	}

	// 1. All batch endpoints must enforce admin authentication.
	for _, ep := range []string{
		"/api/admin/servers/batch/update",
		"/api/admin/servers/batch/delete",
		"/api/admin/servers/batch/trace",
	} {
		rec := doReq(t, h, http.MethodPost, ep, map[string]any{"ids": []string{s1.ID}})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated POST %s expected 401, got %d body=%s", ep, rec.Code, rec.Body.String())
		}
	}

	cookie := loginAdmin(t, h, adminPass)

	// 2. Validation checks.
	emptyPatchRec := doReq(t, h, http.MethodPost, "/api/admin/servers/batch/update", map[string]any{
		"ids":   []string{s1.ID},
		"patch": map[string]any{},
	}, cookie)
	if emptyPatchRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty batch patch, got %d body=%s", emptyPatchRec.Code, emptyPatchRec.Body.String())
	}

	emptyIDsRec := doReq(t, h, http.MethodPost, "/api/admin/servers/batch/delete", map[string]any{
		"ids": []string{},
	}, cookie)
	if emptyIDsRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty delete ids, got %d body=%s", emptyIDsRec.Code, emptyIDsRec.Body.String())
	}

	// 3. Batch update s1 & s2.
	updRec := doReq(t, h, http.MethodPost, "/api/admin/servers/batch/update", map[string]any{
		"ids": []string{s1.ID, s2.ID},
		"patch": map[string]any{
			"groupName":  "亚太节点",
			"tcpPort":    8443,
			"enableIcmp": true,
			"enabled":    false,
			"hidden":     true,
			"tagsMode":   "add",
			"tags":       []string{"批量标记"},
		},
	}, cookie)
	if updRec.Code != http.StatusOK {
		t.Fatalf("batch update failed: %d body=%s", updRec.Code, updRec.Body.String())
	}
	var updPayload struct {
		Count   int                  `json:"count"`
		Updated []model.ServerTarget `json:"updated"`
	}
	if err := json.Unmarshal(updRec.Body.Bytes(), &updPayload); err != nil {
		t.Fatalf("unmarshal batch update: %v", err)
	}
	if updPayload.Count != 2 || len(updPayload.Updated) != 2 {
		t.Fatalf("expected 2 updated servers, got %+v", updPayload)
	}
	for _, u := range updPayload.Updated {
		if u.GroupName != "亚太节点" || u.TCPPort != 8443 || !u.EnableICMP || u.Enabled || !u.Hidden {
			t.Fatalf("unexpected updated server: %+v", u)
		}
	}

	// 4. Batch trigger trace on s1 & s3.
	traceRec := doReq(t, h, http.MethodPost, "/api/admin/servers/batch/trace", map[string]any{
		"ids": []string{s1.ID, s3.ID},
	}, cookie)
	if traceRec.Code != http.StatusOK {
		t.Fatalf("batch trace failed: %d body=%s", traceRec.Code, traceRec.Body.String())
	}
	var tracePayload struct {
		ServerCount  int      `json:"serverCount"`
		Dispatched   int      `json:"dispatched"`
		ProbeNodeIDs []string `json:"probeNodeIds"`
	}
	if err := json.Unmarshal(traceRec.Body.Bytes(), &tracePayload); err != nil {
		t.Fatalf("unmarshal batch trace: %v", err)
	}
	if tracePayload.ServerCount != 2 {
		t.Fatalf("expected serverCount=2, got %+v", tracePayload)
	}

	// 5. Batch delete s1 & s2; verify s3 remains.
	delRec := doReq(t, h, http.MethodPost, "/api/admin/servers/batch/delete", map[string]any{
		"ids": []string{s1.ID, s2.ID},
	}, cookie)
	if delRec.Code != http.StatusOK {
		t.Fatalf("batch delete failed: %d body=%s", delRec.Code, delRec.Body.String())
	}
	var delPayload struct {
		Deleted    bool     `json:"deleted"`
		DeletedIDs []string `json:"deletedIds"`
		Count      int      `json:"count"`
	}
	if err := json.Unmarshal(delRec.Body.Bytes(), &delPayload); err != nil {
		t.Fatalf("unmarshal batch delete: %v", err)
	}
	if !delPayload.Deleted || delPayload.Count != 2 || len(delPayload.DeletedIDs) != 2 {
		t.Fatalf("unexpected batch delete response: %+v", delPayload)
	}

	listRec := doReq(t, h, http.MethodGet, "/api/admin/servers", nil, cookie)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list servers after batch delete failed: %d", listRec.Code)
	}
	var listPayload struct {
		Servers []model.ServerTarget `json:"servers"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listPayload); err != nil {
		t.Fatalf("unmarshal server list: %v", err)
	}
	if len(listPayload.Servers) != 1 || listPayload.Servers[0].ID != s3.ID {
		t.Fatalf("expected only s3 remaining, got %+v", listPayload.Servers)
	}

	// 6. Re-deleting already deleted servers returns 404.
	reDelRec := doReq(t, h, http.MethodPost, "/api/admin/servers/batch/delete", map[string]any{
		"ids": []string{s1.ID, s2.ID},
	}, cookie)
	if reDelRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 re-deleting removed servers, got %d body=%s", reDelRec.Code, reDelRec.Body.String())
	}
}
