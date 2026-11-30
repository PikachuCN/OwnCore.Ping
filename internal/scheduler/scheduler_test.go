package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/store"
)

type fakeProber struct {
	probeCalls atomic.Int32
	traceCalls atomic.Int32
}

func (f *fakeProber) ProbeTarget(
	ctx context.Context,
	target model.ServerTarget,
	probeNodeID, originCountry string,
	opts ProbeOptions,
) (model.ProbeSample, *model.TracerouteSnapshot) {
	f.probeCalls.Add(1)
	now := time.Now().UTC().Unix()
	sample := model.ProbeSample{
		ServerID:          target.ID,
		ProbeNodeID:       probeNodeID,
		TsUnix:            now,
		ResolvedIP:        "1.1.1.1",
		TCPAvgMs:          24.5,
		EffectiveMs:       24.5,
		EffectiveJitterMs: 1.8,
		EffectiveLossPct:  0,
		Reachable:         true,
	}
	var trace *model.TracerouteSnapshot
	if opts.RunTrace {
		f.traceCalls.Add(1)
		trace = &model.TracerouteSnapshot{
			ServerID:    target.ID,
			ProbeNodeID: probeNodeID,
			TsUnix:      now,
			ResolvedIP:  "1.1.1.1",
			Hops: []model.RouteHop{
				{TTL: 1, IP: "1.1.1.1", RTTMs: 24.5},
			},
		}
	}
	return sample, trace
}

func (f *fakeProber) RunTrace(
	ctx context.Context,
	target model.ServerTarget,
	probeNodeID, originCountry string,
	maxHops int,
	timeout time.Duration,
) *model.TracerouteSnapshot {
	f.traceCalls.Add(1)
	return &model.TracerouteSnapshot{
		ServerID:    target.ID,
		ProbeNodeID: probeNodeID,
		TsUnix:      time.Now().UTC().Unix(),
		ResolvedIP:  "1.1.1.1",
		Hops:        []model.RouteHop{{TTL: 1, IP: "1.1.1.1", RTTMs: 20.0}},
	}
}

func TestSchedulerLocalProbeToggleDownsampleAndStaleNodes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	geoRes, err := geo.NewResolver(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new geo resolver: %v", err)
	}
	defer geoRes.Close()

	var offlineAlerts atomic.Int32
	eng := alert.NewEngine(st, func(ev model.AlertEvent) {
		if ev.EventType == model.AlertRuleNodeOffline {
			offlineAlerts.Add(1)
		}
	})
	eng.SetSyncDispatch(true)

	h := hub.New(st, geoRes, eng)
	fp := &fakeProber{}
	sched := New(st, h, fp, Options{
		DownsampleInterval: time.Minute,
		StaleCheckInterval: time.Minute,
		StaleNodeTimeout:   30 * time.Second,
	})

	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "Edge-CF",
		Host:        "1.1.1.1",
		TCPPort:     443,
		EnableTCP:   true,
		EnableTrace: true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}

	// Set routeCheckEvery = 3.
	settings, _ := st.GetSettings(ctx)
	settings.MonitoringEnabled = true
	settings.CenterProbeEnabled = true
	settings.RouteCheckEvery = 3
	_, err = st.SaveSettings(ctx, settings)
	if err != nil {
		t.Fatalf("save settings: %v", err)
	}

	// Round 0 -> runs probe + trace.
	if err := sched.RunProbeRoundOnce(ctx); err != nil {
		t.Fatalf("round 0 failed: %v", err)
	}
	// Round 1 -> probe only.
	if err := sched.RunProbeRoundOnce(ctx); err != nil {
		t.Fatalf("round 1 failed: %v", err)
	}
	// Round 2 -> probe only.
	if err := sched.RunProbeRoundOnce(ctx); err != nil {
		t.Fatalf("round 2 failed: %v", err)
	}
	// Round 3 -> probe + trace.
	if err := sched.RunProbeRoundOnce(ctx); err != nil {
		t.Fatalf("round 3 failed: %v", err)
	}
	if fp.probeCalls.Load() != 4 || fp.traceCalls.Load() != 2 {
		t.Fatalf("expected 4 probe calls & 2 trace calls, got probes=%d traces=%d", fp.probeCalls.Load(), fp.traceCalls.Load())
	}

	// Pause monitoring -> round does nothing.
	settings.MonitoringEnabled = false
	_, _ = st.SaveSettings(ctx, settings)
	if err := sched.RunProbeRoundOnce(ctx); err != nil {
		t.Fatalf("paused round failed: %v", err)
	}
	if fp.probeCalls.Load() != 4 {
		t.Fatalf("expected paused round to skip probing, got %d", fp.probeCalls.Load())
	}

	// Downsample produces rollup rows.
	if err := sched.RunDownsampleOnce(ctx); err != nil {
		t.Fatalf("downsample once failed: %v", err)
	}
	dbStats, err := st.GetDBStats(ctx)
	if err != nil {
		t.Fatalf("db stats: %v", err)
	}
	if dbStats.RawSampleCount != 4 || dbStats.Rollup5mCount < 1 || dbStats.Rollup1hCount < 1 {
		t.Fatalf("expected rolled up samples, got %+v", dbStats)
	}

	// Stale node detection + offline alert.
	_, err = st.CreateAlertRule(ctx, model.AlertRule{
		Name:        "Node Offline",
		RuleType:    model.AlertRuleNodeOffline,
		Consecutive: 1,
		CooldownSec: 60,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}
	node, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "Stale-Probe",
		Role: model.RoleProbe,
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	staleUnix := time.Now().UTC().Add(-2 * time.Minute).Unix()
	if err := st.UpdateNodeHeartbeat(ctx, node.ID, model.NodeStatusOnline, "1.0.0", "1.2.3.4", nil, nil, staleUnix); err != nil {
		t.Fatalf("update heartbeat: %v", err)
	}
	marked, err := sched.CheckStaleNodesOnce(ctx)
	if err != nil {
		t.Fatalf("check stale nodes: %v", err)
	}
	if len(marked) != 1 || marked[0].ID != node.ID {
		t.Fatalf("expected 1 stale node %s, got %+v", node.ID, marked)
	}
	if offlineAlerts.Load() != 1 {
		t.Fatalf("expected 1 offline alert emitted, got %d", offlineAlerts.Load())
	}

	// On-demand local trace trigger.
	if ok := sched.TriggerLocalTrace(ctx, srv); !ok {
		t.Fatalf("expected TriggerLocalTrace to return true")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && fp.traceCalls.Load() < 3 {
		time.Sleep(15 * time.Millisecond)
	}
	if fp.traceCalls.Load() < 3 {
		t.Fatalf("expected async local trace call, got %d", fp.traceCalls.Load())
	}
}
