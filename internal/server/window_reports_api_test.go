package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"

	"owncore.ping/internal/model"
	"owncore.ping/internal/scheduler"
	"owncore.ping/internal/store"
)

func newTestServerWithScheduler(t *testing.T) (*Server, *store.Store, string, *int) {
	t.Helper()
	srv, st, eng, pass := newTestServer(t)

	var mu sync.Mutex
	sentCalls := 0
	eng.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			sentCalls++
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})

	sched := scheduler.New(st, srv.hub, nil, scheduler.Options{
		ReportNotifier: eng,
	})
	srv.scheduler = sched
	return srv, st, pass, &sentCalls
}

func TestAdminWindowReportsCRUDConfigGenerateAndNotify(t *testing.T) {
	ctx := context.Background()
	srv, st, adminPass, sentCalls := newTestServerWithScheduler(t)
	h := srv.Handler()

	// 1. All admin endpoints MUST reject unauthenticated requests with 401.
	adminRoutes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/admin/reports/windows"},
		{http.MethodPost, "/api/admin/reports/windows"},
		{http.MethodPut, "/api/admin/reports/windows/win-off-peak"},
		{http.MethodDelete, "/api/admin/reports/windows/win-off-peak"},
		{http.MethodPut, "/api/admin/reports/windows/config"},
		{http.MethodGet, "/api/admin/reports/windows/archives"},
		{http.MethodPost, "/api/admin/reports/windows/generate"},
		{http.MethodPost, "/api/admin/reports/windows/archives/rep-1/notify"},
		{http.MethodDelete, "/api/admin/reports/windows/archives/rep-1"},
	}
	for _, rt := range adminRoutes {
		rec := doReq(t, h, rt.method, rt.path, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on unauth %s %s, got %d body=%s", rt.method, rt.path, rec.Code, rec.Body.String())
		}
	}

	cookie := loginAdmin(t, h, adminPass)

	// 2. Seed an alert channel and a server with probe samples.
	ch, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "Ops Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://hooks.example.test/window-report"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create alert channel: %v", err)
	}
	target, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "Tokyo-Prod",
		GroupName: "Asia",
		Host:      "jp1.internal.test",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	reportDate := time.Now().In(loc).Format("2006-01-02")
	dayStart, _ := time.ParseInLocation("2006-01-02", reportDate, loc)
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    target.ID,
		ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix:      dayStart.Add(3 * time.Hour).UTC().Unix(),
		ResolvedIP:  "203.0.113.10",
		TCPAvgMs:    22.0,
		EffectiveMs: 22.0,
		Reachable:   true,
	})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID:    target.ID,
		ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix:      dayStart.Add(21 * time.Hour).UTC().Unix(),
		ResolvedIP:  "203.0.113.10",
		TCPAvgMs:    112.0,
		EffectiveMs: 112.0,
		Reachable:   true,
	})

	// 3. GET /api/admin/reports/windows returns 4 seeded defaults.
	listRec := doReq(t, h, http.MethodGet, "/api/admin/reports/windows", nil, cookie)
	if listRec.Code != http.StatusOK {
		t.Fatalf("admin list windows failed: %d %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Windows             []model.ReportTimeWindow `json:"windows"`
		Timezone            string                   `json:"timezone"`
		WindowReportEnabled bool                     `json:"windowReportEnabled"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list windows: %v", err)
	}
	if len(listResp.Windows) != 4 || listResp.Timezone != "Asia/Shanghai" || !listResp.WindowReportEnabled {
		t.Fatalf("unexpected default windows response: %+v", listResp)
	}

	// 4. POST /api/admin/reports/windows creates a custom cross-midnight window with channel bound.
	createRec := doReq(t, h, http.MethodPost, "/api/admin/reports/windows", map[string]any{
		"name":        "深夜窗口",
		"slug":        "late_night",
		"startTime":   "23:00",
		"endTime":     "02:00",
		"isBaseline":  false,
		"enabled":     true,
		"autoArchive": true,
		"autoNotify":  true,
		"channelIds":  []string{ch.ID},
		"probeScope":  model.ProbeScopeAllAggregate,
		"sortOrder":   5,
	}, cookie)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create window failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		Window model.ReportTimeWindow `json:"window"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)
	if createResp.Window.ID == "" || createResp.Window.StartMinute != 1380 || createResp.Window.EndMinute != 120 {
		t.Fatalf("unexpected created window: %+v", createResp.Window)
	}

	// 5. PUT /api/admin/reports/windows/{id} updates the window.
	updatedPayload := createResp.Window
	updatedPayload.Name = "深夜跨日窗口"
	updRec := doReq(t, h, http.MethodPut, "/api/admin/reports/windows/"+createResp.Window.ID, updatedPayload, cookie)
	if updRec.Code != http.StatusOK || !strings.Contains(updRec.Body.String(), "深夜跨日窗口") {
		t.Fatalf("update window failed: %d %s", updRec.Code, updRec.Body.String())
	}

	// 6. PUT /api/admin/reports/windows/config updates timezone & toggle, and rejects invalid tz.
	badCfgRec := doReq(t, h, http.MethodPut, "/api/admin/reports/windows/config", map[string]any{
		"reportTimezone": "Invalid/Not_A_Zone",
	}, cookie)
	if badCfgRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid timezone, got %d %s", badCfgRec.Code, badCfgRec.Body.String())
	}
	cfgRec := doReq(t, h, http.MethodPut, "/api/admin/reports/windows/config", map[string]any{
		"windowReportEnabled": false,
		"reportTimezone":      "Asia/Tokyo",
	}, cookie)
	if cfgRec.Code != http.StatusOK || !strings.Contains(cfgRec.Body.String(), `"reportTimezone":"Asia/Tokyo"`) || !strings.Contains(cfgRec.Body.String(), `"windowReportEnabled":false`) {
		t.Fatalf("update config failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}
	// Restore Shanghai timezone and enabled=true for remaining assertions.
	_ = doReq(t, h, http.MethodPut, "/api/admin/reports/windows/config", map[string]any{
		"windowReportEnabled": true,
		"reportTimezone":      "Asia/Shanghai",
	}, cookie)

	// Bind channel to win-evening-peak so manual generate + notify pushes cleanly.
	epWin, _ := st.GetReportTimeWindow(ctx, "win-evening-peak")
	epWin.ChannelIDs = []string{ch.ID}
	_, _ = st.UpdateReportTimeWindow(ctx, *epWin)

	// 7. POST /api/admin/reports/windows/generate generates manual archive and triggers notify.
	genRec := doReq(t, h, http.MethodPost, "/api/admin/reports/windows/generate", map[string]any{
		"windowId":    "win-evening-peak",
		"reportDate":  reportDate,
		"probeNodeId": "all",
		"notify":      true,
	}, cookie)
	if genRec.Code != http.StatusOK {
		t.Fatalf("manual generate failed: %d %s", genRec.Code, genRec.Body.String())
	}
	var genResp struct {
		Count   int                  `json:"count"`
		Reports []model.WindowReport `json:"reports"`
	}
	_ = json.Unmarshal(genRec.Body.Bytes(), &genResp)
	if genResp.Count != 1 || len(genResp.Reports) != 1 {
		t.Fatalf("expected 1 generated report, got %+v", genResp)
	}
	repID := genResp.Reports[0].ID
	if genResp.Reports[0].NotifyStatus != model.NotifyStatusSent || *sentCalls != 1 {
		t.Fatalf("expected notifyStatus=sent and 1 webhook call, got status=%s calls=%d", genResp.Reports[0].NotifyStatus, *sentCalls)
	}

	// 8. GET /api/admin/reports/windows/archives lists the archive.
	archRec := doReq(t, h, http.MethodGet, "/api/admin/reports/windows/archives?windowId=win-evening-peak", nil, cookie)
	if archRec.Code != http.StatusOK || !strings.Contains(archRec.Body.String(), repID) {
		t.Fatalf("admin list archives failed: %d %s", archRec.Code, archRec.Body.String())
	}

	// 9. POST /api/admin/reports/windows/archives/{id}/notify re-sends notification.
	notifyRec := doReq(t, h, http.MethodPost, "/api/admin/reports/windows/archives/"+repID+"/notify", nil, cookie)
	if notifyRec.Code != http.StatusOK || !strings.Contains(notifyRec.Body.String(), `"ok":true`) || *sentCalls != 2 {
		t.Fatalf("admin notify archive failed: %d calls=%d body=%s", notifyRec.Code, *sentCalls, notifyRec.Body.String())
	}

	// 10. DELETE archive and DELETE custom window.
	delArch := doReq(t, h, http.MethodDelete, "/api/admin/reports/windows/archives/"+repID, nil, cookie)
	if delArch.Code != http.StatusOK {
		t.Fatalf("delete archive failed: %d %s", delArch.Code, delArch.Body.String())
	}
	getDeleted := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+repID, nil, cookie)
	if getDeleted.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for deleted archive, got %d", getDeleted.Code)
	}

	delWin := doReq(t, h, http.MethodDelete, "/api/admin/reports/windows/"+createResp.Window.ID, nil, cookie)
	if delWin.Code != http.StatusOK {
		t.Fatalf("delete window failed: %d %s", delWin.Code, delWin.Body.String())
	}
}

func TestPublicWindowReportsAnalysisExportsAndGuestPrivacy(t *testing.T) {
	ctx := context.Background()
	srv, st, adminPass, _ := newTestServerWithScheduler(t)
	h := srv.Handler()

	// Seed secret channel bound to evening peak window (MUST NOT leak on public /windows endpoint!).
	secretCh, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "Secret Ops Channel",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://secret-hook.internal.corp/token999"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create secret channel: %v", err)
	}
	epWin, err := st.GetReportTimeWindow(ctx, "win-evening-peak")
	if err != nil {
		t.Fatalf("get evening peak window: %v", err)
	}
	epWin.AutoNotify = true
	epWin.ChannelIDs = []string{secretCh.ID}
	if _, err := st.UpdateReportTimeWindow(ctx, *epWin); err != nil {
		t.Fatalf("update evening peak window: %v", err)
	}

	// Seed domain server (Name == Host), IPv4 server (empty Name), and IPv6 server (empty Name).
	domSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "hk4.secretcorp.com",
		GroupName: "Edge",
		Host:      "hk4.secretcorp.com",
		TCPPort:   8443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create domain server: %v", err)
	}
	v4Srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "", // falls back to raw IPv4
		GroupName: "Direct",
		Host:      "1.1.1.1",
		TCPPort:   8443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create ipv4 server: %v", err)
	}
	v6Srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "", // falls back to raw IPv6
		GroupName: "IPv6",
		Host:      "2606:4700:4700::1111",
		TCPPort:   8443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create ipv6 server: %v", err)
	}

	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	nowLoc := time.Now().In(loc)
	// Use yesterday's date so all 4 windows are strictly in the past inside the 7d range!
	reportDate := nowLoc.AddDate(0, 0, -1).Format("2006-01-02")
	dayStart, _ := time.ParseInLocation("2006-01-02", reportDate, loc)

	// Off-peak baseline samples (03:00 CST)
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: domSrv.ID, ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix: dayStart.Add(3 * time.Hour).UTC().Unix(), ResolvedIP: "203.218.45.67",
		TCPAvgMs: 25.0, EffectiveMs: 25.0, Reachable: true,
	})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: v4Srv.ID, ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix: dayStart.Add(3 * time.Hour).UTC().Unix(), ResolvedIP: "1.1.1.1",
		TCPAvgMs: 20.0, EffectiveMs: 20.0, Reachable: true,
	})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: v6Srv.ID, ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix: dayStart.Add(3 * time.Hour).UTC().Unix(), ResolvedIP: "2606:4700:4700::1111",
		TCPAvgMs: 30.0, EffectiveMs: 30.0, Reachable: true,
	})

	// Evening-peak degraded samples (21:00 CST) so hk4.secretcorp.com is clearly worst degraded!
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: domSrv.ID, ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix: dayStart.Add(21 * time.Hour).UTC().Unix(), ResolvedIP: "203.218.45.67",
		TCPAvgMs: 185.0, EffectiveMs: 185.0, EffectiveLossPct: 4.5, Reachable: true,
	})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: v4Srv.ID, ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix: dayStart.Add(21 * time.Hour).UTC().Unix(), ResolvedIP: "1.1.1.1",
		TCPAvgMs: 65.0, EffectiveMs: 65.0, EffectiveLossPct: 1.0, Reachable: true,
	})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: v6Srv.ID, ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix: dayStart.Add(21 * time.Hour).UTC().Unix(), ResolvedIP: "2606:4700:4700::1111",
		TCPAvgMs: 75.0, EffectiveMs: 75.0, EffectiveLossPct: 0.5, Reachable: true,
	})

	// Generate archived evening peak report and simulate a notify error containing a secret URL/IP.
	rep, _, err := st.GenerateAndSaveWindowReport(ctx, "win-evening-peak", reportDate, "all", model.WindowTriggerAuto)
	if err != nil || rep == nil {
		t.Fatalf("generate archive report: %v", err)
	}
	_ = st.UpdateWindowReportNotifyStatus(ctx, rep.ID, model.NotifyStatusFailed, `Post "https://secret-hook.internal.corp/token999": dial tcp 198.51.100.77:443: i/o timeout`)

	secrets := []string{
		secretCh.ID,
		"hk4.secretcorp.com",
		"203.218.45.67",
		"1.1.1.1",
		"2606:4700:4700::1111",
		"8443",
		"secret-hook.internal.corp",
		"token999",
		"198.51.100.77",
	}

	assertNoLeaks := func(label, body string, checkPrivacyFlag bool) {
		t.Helper()
		if checkPrivacyFlag {
			var flag struct {
				PrivacyEnforced bool `json:"privacyEnforced"`
			}
			if err := json.Unmarshal([]byte(body), &flag); err != nil || !flag.PrivacyEnforced {
				t.Errorf("%s expected privacyEnforced:true under default guest mode (err=%v), body=%s", label, err, body)
			}
		}
		for _, secret := range secrets {
			if strings.Contains(body, secret) {
				t.Errorf("%s leaked %q under guest privacy mode: %s", label, secret, body)
			}
		}
	}

	// 1. Public /api/dashboard/reports/windows MUST strip channelIds.
	winRec := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows", nil)
	if winRec.Code != http.StatusOK {
		t.Fatalf("public windows status=%d body=%s", winRec.Code, winRec.Body.String())
	}
	if strings.Contains(winRec.Body.String(), secretCh.ID) {
		t.Fatalf("public /api/dashboard/reports/windows leaked channelId %q: %s", secretCh.ID, winRec.Body.String())
	}
	var pubWins struct {
		Windows []model.ReportTimeWindow `json:"windows"`
	}
	_ = json.Unmarshal(winRec.Body.Bytes(), &pubWins)
	for _, w := range pubWins.Windows {
		if len(w.ChannelIDs) > 0 {
			t.Errorf("public window %s still has non-empty ChannelIDs: %v", w.ID, w.ChannelIDs)
		}
	}

	// 2. Public /api/dashboard/reports/windows/analysis (JSON + MD export + JSON export)
	anRec := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/analysis?probeId=all&range=7d&dayType=all", nil)
	if anRec.Code != http.StatusOK {
		t.Fatalf("public analysis status=%d body=%s", anRec.Code, anRec.Body.String())
	}
	assertNoLeaks("/api/dashboard/reports/windows/analysis", anRec.Body.String(), true)

	anMD := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/analysis/export?range=7d&format=md", nil)
	if anMD.Code != http.StatusOK || !strings.Contains(anMD.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("analysis md export failed: status=%d ct=%s", anMD.Code, anMD.Header().Get("Content-Type"))
	}
	assertNoLeaks("/api/dashboard/reports/windows/analysis/export?format=md", anMD.Body.String(), false)
	if !strings.Contains(anMD.Body.String(), "# OwnCore.Ping 分时段网络质量对比分析") {
		t.Errorf("unexpected analysis markdown heading: %s", anMD.Body.String())
	}

	anJSON := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/analysis/export?range=7d&format=json", nil)
	if anJSON.Code != http.StatusOK || !strings.Contains(anJSON.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("analysis json export failed: status=%d ct=%s", anJSON.Code, anJSON.Header().Get("Content-Type"))
	}
	assertNoLeaks("/api/dashboard/reports/windows/analysis/export?format=json", anJSON.Body.String(), true)

	// 3. Public /api/dashboard/reports/windows/archives (list + detail + exports)
	archList := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives?probeId=all", nil)
	if archList.Code != http.StatusOK {
		t.Fatalf("public archive list status=%d body=%s", archList.Code, archList.Body.String())
	}
	assertNoLeaks("/api/dashboard/reports/windows/archives", archList.Body.String(), true)

	archDetail := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+rep.ID, nil)
	if archDetail.Code != http.StatusOK {
		t.Fatalf("public archive detail status=%d body=%s", archDetail.Code, archDetail.Body.String())
	}
	assertNoLeaks("/api/dashboard/reports/windows/archives/{id}", archDetail.Body.String(), true)

	archMD := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+rep.ID+"/export?format=md", nil)
	if archMD.Code != http.StatusOK || !strings.Contains(archMD.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("archive md export failed: status=%d ct=%s", archMD.Code, archMD.Header().Get("Content-Type"))
	}
	assertNoLeaks("/api/dashboard/reports/windows/archives/{id}/export?format=md", archMD.Body.String(), false)
	if !strings.Contains(archMD.Body.String(), "# OwnCore.Ping 时段网络监测归档报告") {
		t.Errorf("unexpected archive markdown heading: %s", archMD.Body.String())
	}

	archJSON := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+rep.ID+"/export?format=json", nil)
	if archJSON.Code != http.StatusOK || !strings.Contains(archJSON.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("archive json export failed: status=%d ct=%s", archJSON.Code, archJSON.Header().Get("Content-Type"))
	}
	assertNoLeaks("/api/dashboard/reports/windows/archives/{id}/export?format=json", archJSON.Body.String(), true)

	// 4. Authenticated admin sees unmasked hosts & IPs with privacyEnforced:false.
	cookie := loginAdmin(t, h, adminPass)
	adminDetail := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+rep.ID, nil, cookie)
	if adminDetail.Code != http.StatusOK {
		t.Fatalf("authed archive detail failed: %d", adminDetail.Code)
	}
	body := adminDetail.Body.String()
	if !strings.Contains(body, `"privacyEnforced":false`) {
		t.Errorf("expected privacyEnforced:false for admin, got %s", body)
	}
	for _, raw := range []string{"hk4.secretcorp.com", "1.1.1.1", "2606:4700:4700::1111"} {
		if !strings.Contains(body, raw) {
			t.Errorf("expected admin archive detail to contain unmasked %q", raw)
		}
	}

	// 5. With requireLogin=true, unauthenticated calls to public window endpoints return 401.
	settings, _ := st.GetSettings(ctx)
	settings.RequireLogin = true
	_, _ = st.SaveSettings(ctx, settings)
	for _, p := range []string{
		"/api/dashboard/reports/windows",
		"/api/dashboard/reports/windows/analysis",
		"/api/dashboard/reports/windows/archives",
		"/api/dashboard/reports/windows/archives/" + rep.ID,
	} {
		rec := doReq(t, h, http.MethodGet, p, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 when requireLogin=true on %s, got %d", p, rec.Code)
		}
	}
}
