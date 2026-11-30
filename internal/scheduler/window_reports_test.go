package scheduler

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

	"owncore.ping/internal/alert"
	"owncore.ping/internal/model"
	"owncore.ping/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func openWindowReportTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func seedTestServerAndSample(t *testing.T, st *store.Store, name, host string) model.ServerTarget {
	t.Helper()
	srv, err := st.CreateServer(context.Background(), model.ServerTarget{
		Name:      name,
		GroupName: "Prod",
		Host:      host,
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create server %s: %v", name, err)
	}
	return srv
}

func insertSampleAt(t *testing.T, st *store.Store, serverID, probeID string, at time.Time, avgMs, lossPct float64) {
	t.Helper()
	err := st.InsertProbeSample(context.Background(), model.ProbeSample{
		ServerID:          serverID,
		ProbeNodeID:       probeID,
		TsUnix:            at.UTC().Unix(),
		ResolvedIP:        "203.0.113.10",
		TCPAvgMs:          avgMs,
		EffectiveMs:       avgMs,
		EffectiveJitterMs: 2.5,
		EffectiveLossPct:  lossPct,
		Reachable:         lossPct < 100,
	})
	if err != nil {
		t.Fatalf("insert probe sample: %v", err)
	}
}

func TestWindowReportsAutoArchiveGracePeriodAndIdempotency(t *testing.T) {
	ctx := context.Background()
	st := openWindowReportTestStore(t)
	srv := seedTestServerAndSample(t, st, "Tokyo-01", "jp1.example.com")

	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	// Seed samples inside 2026-12-01 off_peak (00:00 - 07:00 CST).
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 12, 1, 2, 0, 0, 0, loc), 24.0, 0)
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 12, 1, 5, 30, 0, 0, loc), 26.0, 0)

	now := time.Date(2026, 12, 1, 7, 1, 0, 0, loc) // 1 min after end, inside 2 min grace period
	sched := New(st, nil, nil, Options{
		WindowReportGracePeriod: 2 * time.Minute,
		NowFunc:                 func() time.Time { return now },
	})

	// Before grace period elapses: nothing generated.
	n, err := sched.RunWindowReportsOnce(ctx, false)
	if err != nil {
		t.Fatalf("run before grace failed: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 reports inside grace period, got %d", n)
	}

	// Advance past grace period (07:02:30 CST) -> generates win-off-peak for 2026-12-01.
	now = time.Date(2026, 12, 1, 7, 2, 30, 0, loc)
	n, err = sched.RunWindowReportsOnce(ctx, false)
	if err != nil {
		t.Fatalf("run after grace failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 report generated after grace period, got %d", n)
	}

	reports, total, err := st.ListWindowReports(ctx, store.WindowReportListFilter{WindowID: "win-off-peak"})
	if err != nil {
		t.Fatalf("list window reports: %v", err)
	}
	if total != 1 || len(reports) != 1 {
		t.Fatalf("expected 1 archived report, got total=%d len=%d", total, len(reports))
	}
	if reports[0].ReportDate != "2026-12-01" || reports[0].TriggerSource != model.WindowTriggerAuto || reports[0].TotalSamples != 2 {
		t.Fatalf("unexpected report metadata: %+v", reports[0])
	}

	// Repeated ticks must be strictly idempotent.
	now = time.Date(2026, 12, 1, 7, 5, 0, 0, loc)
	n, err = sched.RunWindowReportsOnce(ctx, false)
	if err != nil {
		t.Fatalf("second tick failed: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 reports on repeated tick (idempotent), got %d", n)
	}

	// Disabling WindowReportEnabled skips generation completely.
	settings, _ := st.GetSettings(ctx)
	settings.WindowReportEnabled = false
	_, _ = st.SaveSettings(ctx, settings)
	now = time.Date(2026, 12, 1, 11, 3, 0, 0, loc) // morning_peak ended 11:00
	n, err = sched.RunWindowReportsOnce(ctx, false)
	if err != nil || n != 0 {
		t.Fatalf("expected 0 reports when WindowReportEnabled=false, got n=%d err=%v", n, err)
	}
}

func TestWindowReportsCrossMidnightBoundary(t *testing.T) {
	ctx := context.Background()
	st := openWindowReportTestStore(t)
	srv := seedTestServerAndSample(t, st, "HK-Edge", "hk.example.com")

	// Create cross-midnight window 23:00 -> 02:00.
	crossWin, err := st.CreateReportTimeWindow(ctx, model.ReportTimeWindow{
		Name:        "深夜跨日",
		Slug:        "late_night",
		StartTime:   "23:00",
		EndTime:     "02:00",
		Enabled:     true,
		AutoArchive: true,
		ProbeScope:  model.ProbeScopeAllAggregate,
		SortOrder:   10,
	})
	if err != nil {
		t.Fatalf("create cross-midnight window: %v", err)
	}

	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	// Samples on both sides of midnight belonging to 2026-11-30's cross-midnight window.
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 11, 30, 23, 30, 0, 0, loc), 31.0, 0)
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 12, 1, 1, 15, 0, 0, loc), 29.0, 0)
	// Also seed evening_peak (19:00-24:00) sample on 2026-11-30.
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 11, 30, 21, 0, 0, 0, loc), 88.0, 1.0)

	now := time.Date(2026, 12, 1, 0, 3, 0, 0, loc)
	sched := New(st, nil, nil, Options{
		WindowReportGracePeriod: 2 * time.Minute,
		NowFunc:                 func() time.Time { return now },
	})

	// At 00:03 CST, evening_peak (19:00-24:00) for 2026-11-30 should archive, while 23:00-02:00 is still active.
	n, err := sched.RunWindowReportsOnce(ctx, false)
	if err != nil {
		t.Fatalf("midnight tick failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 report (evening_peak) at 00:03, got %d", n)
	}
	epReports, _, _ := st.ListWindowReports(ctx, store.WindowReportListFilter{WindowID: "win-evening-peak"})
	if len(epReports) != 1 || epReports[0].ReportDate != "2026-11-30" {
		t.Fatalf("expected evening_peak reportDate=2026-11-30, got %+v", epReports)
	}

	// At 01:59 CST, cross-midnight window still not ended.
	now = time.Date(2026, 12, 1, 1, 59, 0, 0, loc)
	n, err = sched.RunWindowReportsOnce(ctx, false)
	if err != nil || n != 0 {
		t.Fatalf("expected 0 reports before cross-midnight end, got n=%d err=%v", n, err)
	}

	// At 02:03 CST, cross-midnight window ended at 02:00 and resolves to start date 2026-11-30.
	now = time.Date(2026, 12, 1, 2, 3, 0, 0, loc)
	n, err = sched.RunWindowReportsOnce(ctx, false)
	if err != nil {
		t.Fatalf("cross-midnight tick failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 cross-midnight report at 02:03, got %d", n)
	}
	crossReports, _, err := st.ListWindowReports(ctx, store.WindowReportListFilter{WindowID: crossWin.ID})
	if err != nil || len(crossReports) != 1 {
		t.Fatalf("expected 1 cross-midnight report, got len=%d err=%v", len(crossReports), err)
	}
	if crossReports[0].ReportDate != "2026-11-30" || crossReports[0].TotalSamples != 2 {
		t.Fatalf("unexpected cross-midnight report: %+v", crossReports[0])
	}
}

func TestWindowReportsBackfill24hSilentNoNotify(t *testing.T) {
	ctx := context.Background()
	st := openWindowReportTestStore(t)
	srv := seedTestServerAndSample(t, st, "SG-01", "sg1.example.com")

	ch, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "Ops Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://hooks.example.test/backfill"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create alert channel: %v", err)
	}

	// Enable AutoNotify on all default windows so we prove backfill suppresses push storms.
	wins, err := st.ListReportTimeWindows(ctx, false)
	if err != nil {
		t.Fatalf("list windows: %v", err)
	}
	for _, w := range wins {
		w.AutoNotify = true
		w.ChannelIDs = []string{ch.ID}
		if _, err := st.UpdateReportTimeWindow(ctx, w); err != nil {
			t.Fatalf("update window %s: %v", w.ID, err)
		}
	}

	var mu sync.Mutex
	var notifyCount int
	eng := alert.NewEngine(st, nil)
	eng.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			notifyCount++
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})

	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 11, 30, 15, 0, 0, 0, loc), 35.0, 0)
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 11, 30, 21, 0, 0, 0, loc), 95.0, 1.0)
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 12, 1, 3, 0, 0, 0, loc), 28.0, 0)
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 12, 1, 9, 0, 0, 0, loc), 45.0, 0)

	// Clock at 2026-12-01 12:00 CST -> 4 windows completed within [2026-11-30 12:00, 2026-12-01 11:58]:
	// 11-30 daytime (19:00), 11-30 evening_peak (00:00), 12-01 off_peak (07:00), 12-01 morning_peak (11:00).
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, loc)
	sched := New(st, nil, nil, Options{
		WindowReportGracePeriod: 2 * time.Minute,
		ReportNotifier:          eng,
		NowFunc:                 func() time.Time { return now },
	})

	n, err := sched.RunWindowReportsOnce(ctx, true)
	if err != nil {
		t.Fatalf("backfill24h failed: %v", err)
	}
	if n != 4 {
		t.Fatalf("expected 4 backfilled reports, got %d", n)
	}

	mu.Lock()
	gotNotifies := notifyCount
	mu.Unlock()
	if gotNotifies != 0 {
		t.Fatalf("backfill MUST be silent and send 0 notifications, sent %d", gotNotifies)
	}

	reports, total, err := st.ListWindowReports(ctx, store.WindowReportListFilter{Limit: 20})
	if err != nil || total != 4 {
		t.Fatalf("expected 4 stored backfill reports, got total=%d err=%v", total, err)
	}
	for _, r := range reports {
		if r.TriggerSource != model.WindowTriggerBackfill {
			t.Errorf("expected triggerSource=backfill, got %s", r.TriggerSource)
		}
		if r.NotifyStatus != model.NotifyStatusSkipped {
			t.Errorf("expected notifyStatus=skipped, got %s", r.NotifyStatus)
		}
	}

	// Second backfill pass is idempotent (0 new reports).
	n2, err := sched.RunWindowReportsOnce(ctx, true)
	if err != nil || n2 != 0 {
		t.Fatalf("expected 0 reports on repeated backfill, got n=%d err=%v", n2, err)
	}
}

func TestWindowReportsAutoNotifyManualAndMultiChannelSend(t *testing.T) {
	ctx := context.Background()
	st := openWindowReportTestStore(t)
	srv := seedTestServerAndSample(t, st, "LAX-CN2", "lax.example.com")

	chOK, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "Primary Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://hooks.example.test/ok"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create ok channel: %v", err)
	}
	chFail, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "Broken Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://hooks.example.test/fail"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create fail channel: %v", err)
	}

	// Bind chOK to win-evening-peak with AutoNotify=true.
	epWin, err := st.GetReportTimeWindow(ctx, "win-evening-peak")
	if err != nil {
		t.Fatalf("get evening peak window: %v", err)
	}
	epWin.AutoNotify = true
	epWin.ChannelIDs = []string{chOK.ID}
	if _, err := st.UpdateReportTimeWindow(ctx, *epWin); err != nil {
		t.Fatalf("update evening peak window: %v", err)
	}

	var mu sync.Mutex
	var payloads []map[string]any
	eng := alert.NewEngine(st, nil)
	eng.SetHTTPClient(&http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.String(), "/fail") {
				return &http.Response{
					StatusCode: http.StatusInternalServerError,
					Body:       io.NopCloser(strings.NewReader("upstream down")),
					Header:     make(http.Header),
				}, nil
			}
			b, _ := io.ReadAll(req.Body)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			mu.Lock()
			payloads = append(payloads, m)
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
				Header:     make(http.Header),
			}, nil
		}),
	})

	// Direct test of Engine.SendCustomNotification partial failure aggregation.
	sentCount, sendErr := eng.SendCustomNotification(ctx, []string{chOK.ID, chFail.ID, chOK.ID}, model.AlertEvent{
		EventType: "window_report",
		Severity:  model.SeverityInfo,
		Title:     "多渠道测试",
		Detail:    "测试部分失败聚合",
	})
	if sentCount != 1 || sendErr == nil {
		t.Fatalf("expected sentCount=1 and non-nil joined error, got sentCount=%d err=%v", sentCount, sendErr)
	}

	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	// Seed low-latency baseline in off_peak (25 ms) and degraded evening_peak (180 ms, 4% loss).
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 11, 30, 3, 0, 0, 0, loc), 25.0, 0)
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, time.Date(2026, 11, 30, 21, 0, 0, 0, loc), 180.0, 4.0)

	now := time.Date(2026, 12, 1, 0, 3, 0, 0, loc)
	sched := New(st, nil, nil, Options{
		WindowReportGracePeriod: 2 * time.Minute,
		ReportNotifier:          eng,
		NowFunc:                 func() time.Time { return now },
	})

	n, err := sched.RunWindowReportsOnce(ctx, false)
	if err != nil {
		t.Fatalf("auto run failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 auto report, got %d", n)
	}

	reports, _, err := st.ListWindowReports(ctx, store.WindowReportListFilter{WindowID: "win-evening-peak"})
	if err != nil || len(reports) != 1 {
		t.Fatalf("expected 1 evening peak report, got len=%d err=%v", len(reports), err)
	}
	if reports[0].NotifyStatus != model.NotifyStatusSent || reports[0].NotifyError != "" {
		t.Fatalf("expected notifyStatus=sent with empty error, got status=%s err=%q", reports[0].NotifyStatus, reports[0].NotifyError)
	}

	mu.Lock()
	lastPayload := payloads[len(payloads)-1]
	mu.Unlock()
	if lastPayload["eventType"] != "window_report" {
		t.Errorf("expected eventType=window_report, got %v", lastPayload["eventType"])
	}
	if lastPayload["severity"] != model.SeverityWarn {
		t.Errorf("expected severity=warn for degraded window report, got %v", lastPayload["severity"])
	}
	detailStr, _ := lastPayload["detail"].(string)
	if !strings.Contains(detailStr, "180.0 ms") || !strings.Contains(detailStr, "LAX-CN2") {
		t.Errorf("expected detail to include overall latency and degraded server, got %q", detailStr)
	}

	// Test NotifyWindowReport failure persistence using broken channel override.
	failedRep, notifyErr := sched.NotifyWindowReport(ctx, reports[0].ID, []string{chFail.ID})
	if notifyErr == nil {
		t.Fatalf("expected notify error on broken webhook")
	}
	if failedRep == nil || failedRep.NotifyStatus != model.NotifyStatusFailed || failedRep.NotifyError == "" {
		t.Fatalf("expected failed status persisted on report, got %+v", failedRep)
	}

	// Test GenerateWindowReportsManual with sendNotify=true.
	manualReports, err := sched.GenerateWindowReportsManual(ctx, "win-evening-peak", "2026-11-30", "all", true)
	if err != nil || len(manualReports) != 1 {
		t.Fatalf("manual generate failed: len=%d err=%v", len(manualReports), err)
	}
	if manualReports[0].TriggerSource != model.WindowTriggerManual || manualReports[0].NotifyStatus != model.NotifyStatusSent {
		t.Fatalf("expected manual trigger with sent status, got %+v", manualReports[0])
	}
}

func TestWindowReportsProbeScopeExpansion(t *testing.T) {
	ctx := context.Background()
	st := openWindowReportTestStore(t)
	srv := seedTestServerAndSample(t, st, "SGP-Edge", "sgp.example.com")

	probeHK, _, err := st.CreateNode(ctx, model.MonitorNode{Name: "HK-Probe", Role: model.RoleProbe, RegionCode: "HK"})
	if err != nil {
		t.Fatalf("create probeHK: %v", err)
	}
	probeJP, _, err := st.CreateNode(ctx, model.MonitorNode{Name: "JP-Both", Role: model.RoleBoth, RegionCode: "JP"})
	if err != nil {
		t.Fatalf("create probeJP: %v", err)
	}
	agentOnly, _, err := st.CreateNode(ctx, model.MonitorNode{Name: "US-Agent", Role: model.RoleAgent, RegionCode: "US"})
	if err != nil {
		t.Fatalf("create agentOnly: %v", err)
	}

	// Disable default windows so only our 3 scope-test windows run at 11:03 CST.
	defaults, _ := st.ListReportTimeWindows(ctx, false)
	for _, w := range defaults {
		w.Enabled = false
		_, _ = st.UpdateReportTimeWindow(ctx, w)
	}

	winAgg, err := st.CreateReportTimeWindow(ctx, model.ReportTimeWindow{
		Name: "测试-仅汇聚", Slug: "scope_agg", StartTime: "09:00", EndTime: "11:00",
		Enabled: true, AutoArchive: true, ProbeScope: model.ProbeScopeAllAggregate, SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("create winAgg: %v", err)
	}
	winEach, err := st.CreateReportTimeWindow(ctx, model.ReportTimeWindow{
		Name: "测试-全探针", Slug: "scope_each", StartTime: "09:00", EndTime: "11:00",
		Enabled: true, AutoArchive: true, ProbeScope: model.ProbeScopeAllAndEach, SortOrder: 2,
	})
	if err != nil {
		t.Fatalf("create winEach: %v", err)
	}
	winCustom, err := st.CreateReportTimeWindow(ctx, model.ReportTimeWindow{
		Name: "测试-指定探针", Slug: "scope_custom", StartTime: "09:00", EndTime: "11:00",
		Enabled: true, AutoArchive: true, ProbeScope: model.ProbeScopeCustom,
		ProbeNodeIDs: []string{probeHK.ID, probeHK.ID}, SortOrder: 3,
	})
	if err != nil {
		t.Fatalf("create winCustom: %v", err)
	}

	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	sampleAt := time.Date(2026, 12, 1, 10, 0, 0, 0, loc)
	insertSampleAt(t, st, srv.ID, model.DefaultCenterNodeID, sampleAt, 20.0, 0)
	insertSampleAt(t, st, srv.ID, probeHK.ID, sampleAt, 15.0, 0)
	insertSampleAt(t, st, srv.ID, probeJP.ID, sampleAt, 35.0, 0)

	now := time.Date(2026, 12, 1, 11, 3, 0, 0, loc)
	sched := New(st, nil, nil, Options{
		WindowReportGracePeriod: 2 * time.Minute,
		NowFunc:                 func() time.Time { return now },
	})

	// Expected generated reports:
	// winAgg:    ["all"] -> 1
	// winEach:   ["all", "center", probeHK, probeJP] -> 4 (excludes agentOnly)
	// winCustom: ["all", probeHK] -> 2 (deduped)
	// Total = 7
	n, err := sched.RunWindowReportsOnce(ctx, false)
	if err != nil {
		t.Fatalf("scope expansion run failed: %v", err)
	}
	if n != 7 {
		t.Fatalf("expected 7 generated reports across scopes, got %d", n)
	}

	checkProbes := func(winID string, want []string) {
		t.Helper()
		list, _, err := st.ListWindowReports(ctx, store.WindowReportListFilter{WindowID: winID, Limit: 20})
		if err != nil {
			t.Fatalf("list %s: %v", winID, err)
		}
		gotSet := make(map[string]bool, len(list))
		for _, r := range list {
			gotSet[r.ProbeNodeID] = true
			if r.ProbeNodeID == agentOnly.ID {
				t.Errorf("agent-only node %s must never receive a window report", agentOnly.ID)
			}
		}
		if len(gotSet) != len(want) {
			t.Fatalf("window %s expected probes %v, got %v", winID, want, gotSet)
		}
		for _, pid := range want {
			if !gotSet[pid] {
				t.Errorf("window %s missing expected probe %q in %v", winID, pid, gotSet)
			}
		}
	}

	checkProbes(winAgg.ID, []string{"all"})
	checkProbes(winEach.ID, []string{"all", model.DefaultCenterNodeID, probeHK.ID, probeJP.ID})
	checkProbes(winCustom.ID, []string{"all", probeHK.ID})
}
