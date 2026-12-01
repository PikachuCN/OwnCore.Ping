package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/scheduler"
	"owncore.ping/internal/store"
)

type mockLocalProber struct {
	mu           sync.Mutex
	probeCalls   atomic.Int32
	traceCalls   atomic.Int32
	tracedIDs    map[string]bool
	probedTarget map[string]bool
}

func newMockLocalProber() *mockLocalProber {
	return &mockLocalProber{
		tracedIDs:    make(map[string]bool),
		probedTarget: make(map[string]bool),
	}
}

func (m *mockLocalProber) ProbeTarget(
	ctx context.Context,
	target model.ServerTarget,
	probeNodeID, originCountry string,
	opts scheduler.ProbeOptions,
) (model.ProbeSample, *model.TracerouteSnapshot) {
	m.probeCalls.Add(1)
	m.mu.Lock()
	m.probedTarget[target.ID] = true
	if opts.RunTrace {
		m.tracedIDs[target.ID] = true
	}
	m.mu.Unlock()

	now := time.Now().UTC().Unix()
	sample := model.ProbeSample{
		ServerID:    target.ID,
		ProbeNodeID: probeNodeID,
		TsUnix:      now,
		ResolvedIP:  "223.5.5.5",
		TCPAvgMs:    18.5,
		EffectiveMs: 18.5,
		Reachable:   true,
	}
	var trace *model.TracerouteSnapshot
	if opts.RunTrace {
		m.traceCalls.Add(1)
		trace = &model.TracerouteSnapshot{
			ServerID:    target.ID,
			ProbeNodeID: probeNodeID,
			TsUnix:      now,
			ResolvedIP:  "223.5.5.5",
			Hops:        []model.RouteHop{{TTL: 1, IP: "223.5.5.5", RTTMs: 18.5}},
		}
	}
	return sample, trace
}

func (m *mockLocalProber) RunTrace(
	ctx context.Context,
	target model.ServerTarget,
	probeNodeID, originCountry string,
	maxHops int,
	timeout time.Duration,
) *model.TracerouteSnapshot {
	m.traceCalls.Add(1)
	return &model.TracerouteSnapshot{
		ServerID:    target.ID,
		ProbeNodeID: probeNodeID,
		TsUnix:      time.Now().UTC().Unix(),
		ResolvedIP:  "223.5.5.5",
		Hops:        []model.RouteHop{{TTL: 1, IP: "223.5.5.5", RTTMs: 18.5}},
	}
}

func newMaintenanceTestServer(t *testing.T, withGeo bool, publicIP string) (*Server, *store.Store, *alert.Engine, *hub.Hub, *mockLocalProber, string) {
	t.Helper()
	ctx := context.Background()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, _, _, err := st.EnsureBootstrapAdmin(ctx, "admin", "secretpass123"); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	var geoRes *geo.Resolver
	if withGeo {
		geoRes, err = geo.NewResolver(t.TempDir(), "", "")
		if err != nil {
			t.Fatalf("geo resolver: %v", err)
		}
		t.Cleanup(func() { _ = geoRes.Close() })
	}

	h := hub.New(st, geoRes, nil)
	eng := alert.NewEngine(st, h.BroadcastAlertEvent)
	eng.SetSyncDispatch(true)
	h.SetAlertEngine(eng)

	prober := newMockLocalProber()
	sched := scheduler.New(st, h, prober, scheduler.Options{
		PublicIPDetector: func(ctx context.Context) (string, error) {
			return publicIP, nil
		},
	})

	srv := New(Options{
		Store:       st,
		Hub:         h,
		AlertEngine: eng,
		Geo:         geoRes,
		Scheduler:   sched,
		Version:     "1.0.0-test",
	})
	return srv, st, eng, h, prober, "secretpass123"
}

func TestMaintenanceEndpointsRequireAdminAuth(t *testing.T) {
	srv, _, _, _, _, _ := newMaintenanceTestServer(t, true, "223.5.5.5")
	h := srv.Handler()

	paths := []string{
		"/api/admin/maintenance/clear-history",
		"/api/admin/maintenance/refresh-topology",
		"/api/admin/maintenance/refresh-geo",
	}
	for _, p := range paths {
		rec := doReq(t, h, http.MethodPost, p, map[string]any{})
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("POST %s without auth: got %d, want 401 (body=%s)", p, rec.Code, rec.Body.String())
		}
	}
}

func TestAdminClearHistoryAndAlertStateReset(t *testing.T) {
	ctx := context.Background()
	srv, st, eng, hubRef, _, adminPass := newMaintenanceTestServer(t, true, "223.5.5.5")
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	target, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Edge-CN", Host: "223.5.5.5", TCPPort: 443, EnableTCP: true, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	rule, err := st.CreateAlertRule(ctx, model.AlertRule{
		Name: "Outage Debounce", RuleType: model.AlertRuleOutage, Consecutive: 2, CooldownSec: 300, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create alert rule: %v", err)
	}
	centerNode, err := st.GetNode(ctx, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("get center node: %v", err)
	}

	nowUnix := time.Now().UTC().Unix()
	_ = st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: target.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 60, EffectiveMs: 15, Reachable: true,
	})
	_ = st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID: target.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 60, ResolvedIP: "223.5.5.5", EntryCountry: "CN",
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		RuleID: rule.ID, RuleName: rule.Name, TargetID: target.ID, TargetName: target.Name,
		EventType: model.AlertRuleOutage, Severity: model.SeverityCritical, Title: "历史中断", TsUnix: nowUnix - 60,
	})

	// Accumulate 1 failure hit (rule requires Consecutive=2 to fire).
	eng.EvaluateSample(ctx, target, *centerNode, model.ProbeSample{
		ServerID: target.ID, ProbeNodeID: centerNode.ID, TsUnix: nowUnix - 30, Reachable: false, ErrorMsg: "timeout",
	}, false)

	// Invalid scope must return 400.
	badRec := doReq(t, h, http.MethodPost, "/api/admin/maintenance/clear-history", map[string]string{"scope": "unknown"}, cookie)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid scope, got %d body=%s", badRec.Code, badRec.Body.String())
	}

	// Partial clear: traces only.
	sub := hubRef.SubscribeSSE()
	defer hubRef.UnsubscribeSSE(sub)

	traceRec := doReq(t, h, http.MethodPost, "/api/admin/maintenance/clear-history", map[string]string{"scope": "traces"}, cookie)
	if traceRec.Code != http.StatusOK {
		t.Fatalf("clear traces failed: %d %s", traceRec.Code, traceRec.Body.String())
	}
	var traceResp struct {
		OK      bool             `json:"ok"`
		Scope   string           `json:"scope"`
		Deleted map[string]int64 `json:"deleted"`
		DBStats model.DBStats    `json:"dbStats"`
	}
	if err := json.Unmarshal(traceRec.Body.Bytes(), &traceResp); err != nil {
		t.Fatalf("decode clear traces resp: %v", err)
	}
	if !traceResp.OK || traceResp.Scope != "traces" || traceResp.Deleted["traceroute_snapshots"] != 1 ||
		traceResp.DBStats.TraceSnapshotCount != 0 || traceResp.DBStats.RawSampleCount != 1 {
		t.Fatalf("unexpected clear traces resp: %+v", traceResp)
	}

	// Drain SSE event for traces clear.
	select {
	case msg := <-sub.Ch:
		if msg.Event != "probe_update" {
			t.Fatalf("expected probe_update SSE event, got %s", msg.Event)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for SSE probe_update on clear-history")
	}

	// Clear all with empty body (defaults to "all") -> also resets alertEngine debounce state!
	allRec := doReq(t, h, http.MethodPost, "/api/admin/maintenance/clear-history", nil, cookie)
	if allRec.Code != http.StatusOK {
		t.Fatalf("clear all failed: %d %s", allRec.Code, allRec.Body.String())
	}
	var allResp struct {
		OK      bool             `json:"ok"`
		Scope   string           `json:"scope"`
		Deleted map[string]int64 `json:"deleted"`
		DBStats model.DBStats    `json:"dbStats"`
	}
	_ = json.Unmarshal(allRec.Body.Bytes(), &allResp)
	if !allResp.OK || allResp.Scope != "all" || allResp.DBStats.RawSampleCount != 0 || allResp.DBStats.AlertEventCount != 0 {
		t.Fatalf("unexpected clear all resp: %+v", allResp)
	}

	// Verify SSE payload contains reason=history_cleared and scope=all.
	select {
	case msg := <-sub.Ch:
		m, ok := msg.Data.(map[string]any)
		if msg.Event != "probe_update" || !ok || m["reason"] != "history_cleared" || m["scope"] != "all" {
			t.Fatalf("unexpected SSE event after clear all: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for SSE probe_update on clear all")
	}

	// Alert debounce state must have been reset: 1st failure hit must NOT fire, 2nd hit MUST fire.
	eng.EvaluateSample(ctx, target, *centerNode, model.ProbeSample{
		ServerID: target.ID, ProbeNodeID: centerNode.ID, TsUnix: nowUnix, Reachable: false,
	}, false)
	evAfter1, _ := st.ListAlertEvents(ctx, 10, target.ID, 0)
	if len(evAfter1) != 0 {
		t.Fatalf("expected 0 alert events after 1st post-reset failure (debounce reset), got %d", len(evAfter1))
	}
	eng.EvaluateSample(ctx, target, *centerNode, model.ProbeSample{
		ServerID: target.ID, ProbeNodeID: centerNode.ID, TsUnix: nowUnix + 10, Reachable: false,
	}, false)
	evAfter2, _ := st.ListAlertEvents(ctx, 10, target.ID, 0)
	if len(evAfter2) != 1 {
		t.Fatalf("expected 1 alert event after 2nd post-reset failure, got %d", len(evAfter2))
	}

	// Servers and alert rules remain intact.
	srvs, _ := st.ListServers(ctx, false)
	rules, _ := st.ListAlertRules(ctx, false)
	if len(srvs) != 1 || len(rules) != 1 {
		t.Fatalf("expected servers and rules preserved, got servers=%d rules=%d", len(srvs), len(rules))
	}
}

func TestAdminRefreshTopology(t *testing.T) {
	ctx := context.Background()
	srv, st, _, _, prober, adminPass := newMaintenanceTestServer(t, true, "223.5.5.5")
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	s1, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Trace-On", Host: "223.5.5.5", TCPPort: 443, EnableTCP: true, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create s1: %v", err)
	}
	s2, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Trace-Off", Host: "119.29.29.29", TCPPort: 443, EnableTCP: true, EnableTrace: false, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create s2: %v", err)
	}
	_, err = st.CreateServer(ctx, model.ServerTarget{
		Name: "Disabled-Target", Host: "8.8.8.8", TCPPort: 443, EnableTCP: true, EnableTrace: true, Enabled: false,
	})
	if err != nil {
		t.Fatalf("create disabled server: %v", err)
	}

	rec := doReq(t, h, http.MethodPost, "/api/admin/maintenance/refresh-topology", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh-topology failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK               bool     `json:"ok"`
		ServerCount      int      `json:"serverCount"`
		LocalTriggered   bool     `json:"localTriggered"`
		RemoteDispatched int      `json:"remoteDispatched"`
		ProbeNodeIDs     []string `json:"probeNodeIds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal refresh-topology: %v", err)
	}
	if !resp.OK || resp.ServerCount != 2 || !resp.LocalTriggered || resp.RemoteDispatched != 0 {
		t.Fatalf("unexpected refresh-topology resp: %+v", resp)
	}
	if len(resp.ProbeNodeIDs) != 1 || resp.ProbeNodeIDs[0] != model.DefaultCenterNodeID {
		t.Fatalf("expected center in probeNodeIds, got %+v", resp.ProbeNodeIDs)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && prober.probeCalls.Load() < 2 {
		time.Sleep(15 * time.Millisecond)
	}
	if prober.probeCalls.Load() != 2 || prober.traceCalls.Load() != 1 {
		t.Fatalf("expected 2 probes & 1 trace (s1 only), got probes=%d traces=%d", prober.probeCalls.Load(), prober.traceCalls.Load())
	}
	prober.mu.Lock()
	s1Traced := prober.tracedIDs[s1.ID]
	s2Traced := prober.tracedIDs[s2.ID]
	prober.mu.Unlock()
	if !s1Traced || s2Traced {
		t.Fatalf("expected s1 traced=true s2 traced=false, got s1=%v s2=%v", s1Traced, s2Traced)
	}

	// Disable CenterProbeEnabled -> localTriggered should be false.
	settings, _ := st.GetSettings(ctx)
	settings.CenterProbeEnabled = false
	_, _ = st.SaveSettings(ctx, settings)

	rec2 := doReq(t, h, http.MethodPost, "/api/admin/maintenance/refresh-topology", nil, cookie)
	if rec2.Code != http.StatusOK {
		t.Fatalf("refresh-topology with center disabled failed: %d %s", rec2.Code, rec2.Body.String())
	}
	var resp2 struct {
		OK             bool     `json:"ok"`
		LocalTriggered bool     `json:"localTriggered"`
		ProbeNodeIDs   []string `json:"probeNodeIds"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp2)
	if !resp2.OK || resp2.LocalTriggered || len(resp2.ProbeNodeIDs) != 0 {
		t.Fatalf("expected localTriggered=false when center probe disabled, got %+v", resp2)
	}
}

func TestAdminRefreshGeo(t *testing.T) {
	ctx := context.Background()
	srv, st, _, hubRef, _, adminPass := newMaintenanceTestServer(t, true, "223.5.5.5")
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	target, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Aliyun-DNS", Host: "223.5.5.5", TCPPort: 443, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	// Insert stale traceroute snapshot with missing geo metadata.
	if err := st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:    target.ID,
		ProbeNodeID: model.DefaultCenterNodeID,
		TsUnix:      time.Now().UTC().Unix() - 120,
		ResolvedIP:  "223.5.5.5",
		Hops:        []model.RouteHop{{TTL: 1, IP: "223.5.5.5", RTTMs: 12.0}},
	}); err != nil {
		t.Fatalf("insert trace: %v", err)
	}

	sub := hubRef.SubscribeSSE()
	defer hubRef.UnsubscribeSSE(sub)

	rec := doReq(t, h, http.MethodPost, "/api/admin/maintenance/refresh-geo", map[string]bool{"redownload": false}, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh-geo failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK             bool              `json:"ok"`
		Redownloaded   bool              `json:"redownloaded"`
		UpdatedTraces  int               `json:"updatedTraces"`
		UpdatedNodes   int               `json:"updatedNodes"`
		CenterPublicIP string            `json:"centerPublicIp"`
		GeoStatus      model.GeoDBStatus `json:"geoStatus"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal refresh-geo: %v", err)
	}
	if !resp.OK || resp.Redownloaded || resp.UpdatedTraces != 1 || resp.UpdatedNodes != 1 || resp.CenterPublicIP != "223.5.5.5" {
		t.Fatalf("unexpected refresh-geo resp: %+v", resp)
	}
	if resp.GeoStatus.Message == "" {
		t.Fatalf("expected non-empty geoStatus message, got %+v", resp.GeoStatus)
	}

	// Verify SSE notification fired.
	select {
	case msg := <-sub.Ch:
		m, ok := msg.Data.(map[string]any)
		if msg.Event != "probe_update" || !ok || m["reason"] != "geo_refreshed" {
			t.Fatalf("unexpected SSE event on refresh-geo: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for SSE probe_update on refresh-geo")
	}

	// Verify DB snapshot was re-enriched and center node public IP was persisted.
	snap, err := st.GetLatestTraceroute(ctx, target.ID, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("GetLatestTraceroute: %v", err)
	}
	if snap.EntryCountry != "CN" || snap.EntryASN != 37963 {
		t.Fatalf("expected re-enriched CN/AS37963 snapshot, got %+v", snap)
	}
	center, err := st.GetNode(ctx, model.DefaultCenterNodeID)
	if err != nil || center.PublicIP != "223.5.5.5" {
		t.Fatalf("expected center publicIp=223.5.5.5, got %+v err=%v", center, err)
	}

	// Verify 503 when GeoIP engine is nil.
	srvNoGeo, _, _, _, _, pass2 := newMaintenanceTestServer(t, false, "")
	cookie2 := loginAdmin(t, srvNoGeo.Handler(), pass2)
	rec503 := doReq(t, srvNoGeo.Handler(), http.MethodPost, "/api/admin/maintenance/refresh-geo", nil, cookie2)
	if rec503.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when geo is nil, got %d body=%s", rec503.Code, rec503.Body.String())
	}
}

func TestDashboardMonitorCountryFilterAndPrivacy(t *testing.T) {
	ctx := context.Background()
	srv, st, _, _, _, _ := newMaintenanceTestServer(t, true, "223.5.5.5")
	h := srv.Handler()

	srvCN1, _ := st.CreateServer(ctx, model.ServerTarget{Name: "CN-HZ", Host: "223.5.5.5", TCPPort: 443, EnableTCP: true, Enabled: true})
	srvCN2, _ := st.CreateServer(ctx, model.ServerTarget{Name: "CN-SZ", Host: "119.29.29.29", TCPPort: 443, EnableTCP: true, Enabled: true})
	srvUS, _ := st.CreateServer(ctx, model.ServerTarget{Name: "US-CF", Host: "1.1.1.1", TCPPort: 443, EnableTCP: true, Enabled: true})
	srvLAN, _ := st.CreateServer(ctx, model.ServerTarget{Name: "LAN-NAS", Host: "192.168.10.5", TCPPort: 443, EnableTCP: true, Enabled: true})
	srvUnk, _ := st.CreateServer(ctx, model.ServerTarget{Name: "Unknown-Box", Host: "45.33.32.156", TCPPort: 443, EnableTCP: true, Enabled: true})

	nowUnix := time.Now().UTC().Unix()
	_ = st.InsertProbeSample(ctx, model.ProbeSample{ServerID: srvCN1.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 120, ResolvedIP: "223.5.5.5", EffectiveMs: 20, Reachable: true})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{ServerID: srvCN2.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 120, ResolvedIP: "119.29.29.29", EffectiveMs: 40, Reachable: true})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{ServerID: srvUS.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 120, ResolvedIP: "1.1.1.1", EffectiveMs: 200, Reachable: true})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{ServerID: srvLAN.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 120, ResolvedIP: "192.168.10.5", EffectiveMs: 2, Reachable: true})
	_ = st.InsertProbeSample(ctx, model.ProbeSample{ServerID: srvUnk.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 120, ResolvedIP: "45.33.32.156", EffectiveLossPct: 100, Reachable: false})

	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID: srvCN1.ID, TargetName: "CN-HZ", EventType: model.AlertRuleLatency,
		Severity: model.SeverityWarn, Title: "CN延迟升高", Detail: "目标 223.5.5.5 延迟升高", TsUnix: nowUnix - 60,
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID: srvUS.ID, TargetName: "US-CF", EventType: model.AlertRuleLatency,
		Severity: model.SeverityCritical, Title: "US延迟升高", Detail: "目标 1.1.1.1 延迟升高", TsUnix: nowUnix - 60,
	})

	type monitorResp struct {
		Country         string                       `json:"country"`
		PrivacyEnforced bool                         `json:"privacyEnforced"`
		KPIs            struct {
			TotalServers  int     `json:"totalServers"`
			OnlineServers int     `json:"onlineServers"`
			AvgLatencyMs  float64 `json:"avgLatencyMs"`
			ActiveAlerts  int     `json:"activeAlerts"`
		} `json:"kpis"`
		Timeline     []model.TimelinePoint        `json:"timeline"`
		Servers      []model.AggregatedServerView `json:"servers"`
		RecentAlerts []model.AlertEvent           `json:"recentAlerts"`
	}

	// 1. country=cn (case-insensitive) under default guest privacy mode
	recCN := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?range=24h&country=cn", nil)
	if recCN.Code != http.StatusOK {
		t.Fatalf("monitor country=cn failed: %d %s", recCN.Code, recCN.Body.String())
	}
	rawCN := recCN.Body.String()
	for _, secret := range []string{"223.5.5.5", "119.29.29.29", "1.1.1.1", "192.168.10.5", "45.33.32.156"} {
		if strings.Contains(rawCN, secret) {
			t.Fatalf("monitor country=cn leaked unmasked IP %q under guest privacy: %s", secret, rawCN)
		}
	}
	var respCN monitorResp
	if err := json.Unmarshal(recCN.Body.Bytes(), &respCN); err != nil {
		t.Fatalf("decode monitor CN: %v", err)
	}
	if respCN.Country != "CN" || !respCN.PrivacyEnforced {
		t.Fatalf("expected country=CN privacyEnforced=true, got %+v", respCN)
	}
	if len(respCN.Servers) != 5 {
		t.Fatalf("expected full 5 servers returned for region switching, got %d", len(respCN.Servers))
	}
	if respCN.KPIs.TotalServers != 2 || respCN.KPIs.OnlineServers != 2 || respCN.KPIs.AvgLatencyMs != 30 || respCN.KPIs.ActiveAlerts != 1 {
		t.Fatalf("unexpected CN KPIs: %+v", respCN.KPIs)
	}
	if len(respCN.Timeline) != 1 || respCN.Timeline[0].AvgMs != 30 || respCN.Timeline[0].TotalCount != 2 {
		t.Fatalf("unexpected CN timeline: %+v", respCN.Timeline)
	}
	if len(respCN.RecentAlerts) != 1 || respCN.RecentAlerts[0].TargetID != srvCN1.ID {
		t.Fatalf("expected only CN alert, got %+v", respCN.RecentAlerts)
	}

	// 2. country=PRIVATE (must match LAN server even under guest_privacy_mode)
	recPriv := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?range=24h&country=private", nil)
	if recPriv.Code != http.StatusOK {
		t.Fatalf("monitor country=private failed: %d %s", recPriv.Code, recPriv.Body.String())
	}
	var respPriv monitorResp
	_ = json.Unmarshal(recPriv.Body.Bytes(), &respPriv)
	if respPriv.Country != "PRIVATE" || respPriv.KPIs.TotalServers != 1 || respPriv.KPIs.AvgLatencyMs != 2 || len(respPriv.Servers) != 5 {
		t.Fatalf("unexpected PRIVATE monitor response: country=%q kpis=%+v servers=%d", respPriv.Country, respPriv.KPIs, len(respPriv.Servers))
	}

	// 3. country=UNKNOWN
	recUnk := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?range=24h&country=UNKNOWN", nil)
	if recUnk.Code != http.StatusOK {
		t.Fatalf("monitor country=UNKNOWN failed: %d %s", recUnk.Code, recUnk.Body.String())
	}
	var respUnk monitorResp
	_ = json.Unmarshal(recUnk.Body.Bytes(), &respUnk)
	if respUnk.Country != "UNKNOWN" || respUnk.KPIs.TotalServers != 1 || respUnk.KPIs.OnlineServers != 0 || len(respUnk.Servers) != 5 {
		t.Fatalf("unexpected UNKNOWN monitor response: country=%q kpis=%+v servers=%d", respUnk.Country, respUnk.KPIs, len(respUnk.Servers))
	}

	// 4. country=JP (unmatched country -> empty timeline & 0 KPIs, full servers list preserved)
	recEmpty := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?range=24h&country=JP", nil)
	if recEmpty.Code != http.StatusOK {
		t.Fatalf("monitor country=JP failed: %d %s", recEmpty.Code, recEmpty.Body.String())
	}
	if !strings.Contains(recEmpty.Body.String(), `"timeline":[]`) {
		t.Fatalf("expected empty JSON array timeline for unmatched country, got %s", recEmpty.Body.String())
	}
	var respEmpty monitorResp
	_ = json.Unmarshal(recEmpty.Body.Bytes(), &respEmpty)
	if respEmpty.Country != "JP" || respEmpty.KPIs.TotalServers != 0 || len(respEmpty.Servers) != 5 {
		t.Fatalf("unexpected JP monitor response: %+v", respEmpty)
	}

	// 5. country=ALL resets country to "" and aggregates all 5 servers
	recAll := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?range=24h&country=ALL", nil)
	if recAll.Code != http.StatusOK {
		t.Fatalf("monitor country=ALL failed: %d %s", recAll.Code, recAll.Body.String())
	}
	var respAll monitorResp
	_ = json.Unmarshal(recAll.Body.Bytes(), &respAll)
	if respAll.Country != "" || respAll.KPIs.TotalServers != 5 || len(respAll.Servers) != 5 {
		t.Fatalf("unexpected ALL monitor response: country=%q kpis=%+v", respAll.Country, respAll.KPIs)
	}
}
