package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/store"
)

func TestMaskTextScrubsBareDomainsPreservesProductAndNumbers(t *testing.T) {
	cases := []struct {
		in      string
		forbid  []string
		require []string
	}{
		{
			in:      "dial tcp: lookup hk4.y3.gs:443: connect 118.193.40.252:8443 timeout",
			forbid:  []string{"hk4.y3.gs", "118.193.40.252", ":8443", ":443"},
			require: []string{"hk4.***.gs:***", "118.193.*.*:***"},
		},
		{
			in:      "OwnCore.Ping 节点延迟 12.5 ms，可用率 99.98%，版本 v1.0.7，库文件 qqwry.dat",
			require: []string{"OwnCore.Ping", "12.5 ms", "99.98%", "v1.0.7", "qqwry.dat"},
		},
		{
			in:      "香港节点 api.corp.example.com 发生跨洲绕路，IPv6 [2606:4700:4700::1111]:8443",
			forbid:  []string{"api.corp.example.com", "2606:4700:4700::1111", ":8443"},
			require: []string{"api.***.com", "[2606:4700::*]:***"},
		},
	}

	for _, tc := range cases {
		got := MaskText(tc.in)
		for _, bad := range tc.forbid {
			if strings.Contains(got, bad) {
				t.Errorf("MaskText(%q) leaked %q -> %q", tc.in, bad, got)
			}
		}
		for _, want := range tc.require {
			if !strings.Contains(got, want) {
				t.Errorf("MaskText(%q) missing %q -> %q", tc.in, want, got)
			}
		}
	}
}

func TestTransportPrivacyMaskingForAdminWithPrivacyToggleAndSSE(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	if _, _, _, err := st.EnsureBootstrapAdmin(ctx, "admin", "SecretPass123!"); err != nil {
		t.Fatal(err)
	}

	// Disable guest_privacy_mode so ONLY the explicit client privacy signal triggers masking!
	settings, _ := st.GetSettings(ctx)
	settings.GuestPrivacyMode = false
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}

	geoRes, err := geo.NewResolver(t.TempDir(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer geoRes.Close()

	eng := alert.NewEngine(st, nil)
	h := hub.New(st, geoRes, eng)
	srv := New(Options{
		Store:       st,
		Hub:         h,
		AlertEngine: eng,
		Geo:         geoRes,
		Version:     "1.0.7",
	})

	agent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "香港探针 hk-agent.secret.io",
		Role:       model.RoleBoth,
		RegionCode: "HK",
		RegionName: "香港",
		PublicIP:   "45.134.88.12",
		Status:     model.NodeStatusOnline,
		HostMeta: &model.HostMeta{
			Hostname: "prod-hk-01.internal.corp.net",
			OS:       "linux",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	target, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "香港核心 hk4.y3.gs",
		GroupName:    "核心组",
		Host:         "hk4.y3.gs",
		TCPPort:      8443,
		HTTPURL:      "https://hk4.y3.gs:8443/internal/health",
		EnableTCP:    true,
		EnableICMP:   true,
		EnableTrace:  true,
		EnableHTTP:   true,
		BoundAgentID: agent.ID,
		Tags:         []string{"edge", "origin-118.193.40.252"},
		Enabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Unix()
	if _, _, err := st.IngestProbeBatch(ctx, "batch-priv-1", agent.ID,
		[]model.ProbeSample{
			{
				ServerID:    target.ID,
				ProbeNodeID: agent.ID,
				TsUnix:      now - 30,
				ResolvedIP:  "118.193.40.252",
				TCPAvgMs:    18.4,
				EffectiveMs: 18.4,
				Reachable:   true,
				ErrorMsg:    "retry hk4.y3.gs:8443 via 118.193.40.252",
			},
		},
		[]model.TracerouteSnapshot{
			{
				ServerID:         target.ID,
				ProbeNodeID:      agent.ID,
				TsUnix:           now - 30,
				ResolvedIP:       "118.193.40.252",
				EntryCountry:     "HK",
				EntryCountryName: "香港",
				HopCount:         2,
				Hops: []model.RouteHop{
					{TTL: 1, IP: "202.97.55.10", RTTMs: 4.2, CountryCode: "CN"},
					{TTL: 2, IP: "118.193.40.252", RTTMs: 18.4, CountryCode: "HK"},
				},
				CountryPath:    []string{"CN", "HK"},
				PrimaryCarrier: "电信 163",
				IsDetour:       true,
				DetourReason:   "绕路检查 hk4.y3.gs (118.193.40.252)",
			},
		},
	); err != nil {
		t.Fatal(err)
	}

	if _, err := st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID:      target.ID,
		TargetName:    target.Name,
		ProbeNodeID:   agent.ID,
		ProbeNodeName: agent.Name,
		EventType:     model.AlertRuleLatency,
		Severity:      model.SeverityWarn,
		Title:         "延迟超限 hk4.y3.gs",
		Detail:        "目标 hk4.y3.gs:8443 (118.193.40.252) 响应超时",
		TsUnix:        now - 10,
	}); err != nil {
		t.Fatal(err)
	}

	adminTok, err := st.SignSessionToken("admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	secrets := []string{
		"hk4.y3.gs",
		"118.193.40.252",
		"45.134.88.12",
		"202.97.55.10",
		"prod-hk-01.internal.corp.net",
		"hk-agent.secret.io",
		"/internal/health",
		":8443",
	}

	checkNoSecrets := func(label, body string) {
		t.Helper()
		for _, sec := range secrets {
			if strings.Contains(body, sec) {
				t.Errorf("%s leaked raw secret %q in wire payload:\n%s", label, sec, body)
			}
		}
	}

	// 1. Authenticated Admin WITH privacy header / cookie / query MUST receive masked transport payloads.
	endpoints := []struct {
		name string
		url  string
		mode string // header | cookie | query
	}{
		{"bootstrap-header", "/api/bootstrap", "header"},
		{"overview-header", "/api/dashboard/overview", "header"},
		{"overview-cookie", "/api/dashboard/overview", "cookie"},
		{"detail-header", "/api/dashboard/server/" + target.ID + "/detail", "header"},
		{"monitor-header", "/api/dashboard/monitor", "header"},
		{"agents-header", "/api/dashboard/agents", "header"},
		{"agent-history-cookie", "/api/dashboard/agents/" + agent.ID + "/history", "cookie"},
		{"report-header", "/api/dashboard/report?range=24h", "header"},
		{"report-export-md-query", "/api/dashboard/report/export?range=24h&format=md&privacy=1", "query"},
		{"window-analysis-header", "/api/dashboard/reports/windows/analysis?range=7d", "header"},
	}

	for _, ep := range endpoints {
		req := httptest.NewRequest(http.MethodGet, ep.url, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: adminTok})
		switch ep.mode {
		case "header":
			req.Header.Set(privacyHeaderName, "1")
		case "cookie":
			req.AddCookie(&http.Cookie{Name: privacyCookieName, Value: "1"})
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", ep.name, rec.Code, rec.Body.String())
		}
		checkNoSecrets(ep.name, rec.Body.String())
	}

	// 2. Authenticated Admin WITHOUT privacy signal still receives full unmasked data.
	unmaskedReq := httptest.NewRequest(http.MethodGet, "/api/dashboard/overview", nil)
	unmaskedReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: adminTok})
	unmaskedRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unmaskedRec, unmaskedReq)
	if unmaskedRec.Code != http.StatusOK || !strings.Contains(unmaskedRec.Body.String(), "118.193.40.252") || !strings.Contains(unmaskedRec.Body.String(), "hk4.y3.gs") {
		t.Fatalf("expected unmasked admin overview without privacy toggle, got: %s", unmaskedRec.Body.String())
	}

	// 3. SSE /api/stream?privacy=1 MUST mask live alert_event & node_status over the wire even for Admin.
	streamCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sseReq := httptest.NewRequest(http.MethodGet, "/api/stream?privacy=1", nil).WithContext(streamCtx)
	sseReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: adminTok})
	sseRec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.Handler().ServeHTTP(sseRec, sseReq)
	}()

	time.Sleep(80 * time.Millisecond)
	// Broadcast settings_update with guestPrivacyMode=false first to confirm client privacy stays ON!
	h.BroadcastSettings(settings)
	h.BroadcastAlertEvent(model.AlertEvent{
		TargetID:      target.ID,
		TargetName:    "香港核心 hk4.y3.gs",
		ProbeNodeName: "香港探针 hk-agent.secret.io",
		EventType:     model.AlertRuleLatency,
		Severity:      model.SeverityCritical,
		Title:         "实时告警 hk4.y3.gs",
		Detail:        "无法连接 118.193.40.252:8443",
		TsUnix:        time.Now().UTC().Unix(),
	})
	time.Sleep(120 * time.Millisecond)
	cancel()
	<-done

	sseBody := sseRec.Body.String()
	if !strings.Contains(sseBody, "实时告警") {
		t.Fatalf("did not receive SSE alert_event in stream output:\n%s", sseBody)
	}
	checkNoSecrets("sse-stream-privacy=1", sseBody)
}
