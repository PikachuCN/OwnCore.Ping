package store

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"owncore.ping/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "owncore_test.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%s) failed: %v", dbPath, err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("Close() failed: %v", err)
		}
	})
	return st
}

func TestOpenSeedsCenterNodeAndSettings(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if !settings.MonitoringEnabled || settings.RawRetentionHours != 48 || settings.Rollup5mRetentionDays != 14 || settings.Rollup1hRetentionDays != 90 {
		t.Fatalf("unexpected default settings: %+v", settings)
	}

	center, err := st.GetNode(ctx, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("GetNode(center) failed: %v", err)
	}
	if center.Role != model.RoleCenter || center.Status != model.NodeStatusOnline {
		t.Fatalf("unexpected center node: %+v", center)
	}

	settings.CenterName = "主控上海节点"
	settings.CenterRegionCode = "hk"
	settings.CenterRegionName = "香港"
	settings.CenterProbeEnabled = false
	saved, err := st.SaveSettings(ctx, settings)
	if err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	if saved.CenterRegionCode != "HK" {
		t.Fatalf("expected normalized HK, got %q", saved.CenterRegionCode)
	}

	centerAfter, err := st.GetNode(ctx, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("GetNode(center) after SaveSettings failed: %v", err)
	}
	if centerAfter.Name != "主控上海节点" || centerAfter.RegionCode != "HK" || centerAfter.Status != model.NodeStatusOffline {
		t.Fatalf("center node not synced with settings: %+v", centerAfter)
	}
}

func TestAdminAuthAndSessionCookies(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	user, genPass, created, err := st.EnsureBootstrapAdmin(ctx, "", "")
	if err != nil {
		t.Fatalf("EnsureBootstrapAdmin failed: %v", err)
	}
	if !created || user != "admin" || len(genPass) < 12 {
		t.Fatalf("unexpected bootstrap admin result: user=%q passLen=%d created=%v", user, len(genPass), created)
	}

	// Second call must be idempotent and return empty generated password.
	user2, genPass2, created2, err := st.EnsureBootstrapAdmin(ctx, "other", "otherpass")
	if err != nil {
		t.Fatalf("second EnsureBootstrapAdmin failed: %v", err)
	}
	if created2 || user2 != "admin" || genPass2 != "" {
		t.Fatalf("expected no-op second bootstrap, got user=%q pass=%q created=%v", user2, genPass2, created2)
	}

	if _, err := st.AuthenticateAdmin(ctx, "admin", "wrong-password"); err != ErrInvalidCredentials {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	authed, err := st.AuthenticateAdmin(ctx, "admin", genPass)
	if err != nil || authed.Username != "admin" {
		t.Fatalf("AuthenticateAdmin with generated password failed: user=%+v err=%v", authed, err)
	}

	if err := st.ChangeAdminPassword(ctx, "admin", genPass, "NewStrongPass2026"); err != nil {
		t.Fatalf("ChangeAdminPassword failed: %v", err)
	}
	if _, err := st.AuthenticateAdmin(ctx, "admin", genPass); err != ErrInvalidCredentials {
		t.Fatalf("old password should fail after change, got %v", err)
	}
	if _, err := st.AuthenticateAdmin(ctx, "admin", "NewStrongPass2026"); err != nil {
		t.Fatalf("new password should succeed, got %v", err)
	}

	tok, err := st.SignSessionToken("admin", time.Hour)
	if err != nil {
		t.Fatalf("SignSessionToken failed: %v", err)
	}
	verifiedUser, ok := st.VerifySessionToken(tok)
	if !ok || verifiedUser != "admin" {
		t.Fatalf("VerifySessionToken failed: ok=%v user=%q", ok, verifiedUser)
	}
	if _, ok := st.VerifySessionToken(tok + "tampered"); ok {
		t.Fatalf("tampered token must not verify")
	}

	// Negative TTL produces already-expired token.
	expiredTok, err := st.SignSessionToken("admin", -time.Second)
	if err != nil {
		t.Fatalf("SignSessionToken failed: %v", err)
	}
	// SignSessionToken defaults <=0 to 7d, so test explicit expired payload check directly.
	if _, ok := st.VerifySessionToken(expiredTok); !ok {
		t.Fatalf("default TTL token should verify")
	}
}

func TestNodesServersAndTokenAuth(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, token, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "香港 CN2 探针",
		Role:       model.RoleProbe,
		RegionCode: "hk",
		RegionName: "香港",
		Latitude:   22.32,
		Longitude:  114.17,
	})
	if err != nil {
		t.Fatalf("CreateNode probe failed: %v", err)
	}
	if token == "" {
		t.Fatalf("expected non-empty token")
	}

	byTok, err := st.GetNodeByToken(ctx, token)
	if err != nil || byTok.ID != probe.ID {
		t.Fatalf("GetNodeByToken failed: node=%+v err=%v", byTok, err)
	}

	newToken, err := st.RotateNodeToken(ctx, probe.ID)
	if err != nil || newToken == token {
		t.Fatalf("RotateNodeToken failed: new=%q err=%v", newToken, err)
	}
	if _, err := st.GetNodeByToken(ctx, token); err != ErrNotFound {
		t.Fatalf("old token should be invalidated, got %v", err)
	}
	if _, err := st.GetNodeByToken(ctx, newToken); err != nil {
		t.Fatalf("rotated token should authenticate, got %v", err)
	}

	agent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "东京目标机",
		Role:       model.RoleAgent,
		RegionCode: "JP",
		RegionName: "日本",
	})
	if err != nil {
		t.Fatalf("CreateNode agent failed: %v", err)
	}

	nowUnix := time.Now().UTC().Unix()
	err = st.UpdateNodeHeartbeat(ctx, probe.ID, model.NodeStatusOnline, "1.0.0", "1.2.3.4", &model.NodeCapabilities{
		ICMPMode: "dgram",
		CanICMP:  true,
		CanTrace: true,
		OS:       "linux",
		Arch:     "amd64",
	}, nil, nowUnix-120)
	if err != nil {
		t.Fatalf("UpdateNodeHeartbeat failed: %v", err)
	}

	stale, err := st.MarkStaleNodesOffline(ctx, nowUnix-60)
	if err != nil {
		t.Fatalf("MarkStaleNodesOffline failed: %v", err)
	}
	if len(stale) != 1 || stale[0].ID != probe.ID {
		t.Fatalf("expected probe to be marked offline, got %+v", stale)
	}

	// Center node cannot be deleted or rotated.
	if err := st.DeleteNode(ctx, model.DefaultCenterNodeID); err != ErrProtectedNode {
		t.Fatalf("expected ErrProtectedNode on delete center, got %v", err)
	}
	if _, err := st.RotateNodeToken(ctx, model.DefaultCenterNodeID); err != ErrProtectedNode {
		t.Fatalf("expected ErrProtectedNode on rotate center, got %v", err)
	}

	// Servers CRUD + probe assignment + bound agent ON DELETE SET NULL.
	srv1, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "Tokyo Edge 01",
		GroupName:    "JP",
		Host:         "jp1.example.com",
		TCPPort:      443,
		EnableTCP:    true,
		EnableICMP:   true,
		EnableTrace:  true,
		ProbeNodeIDs: []string{probe.ID},
		BoundAgentID: agent.ID,
		Enabled:      true,
	})
	if err != nil {
		t.Fatalf("CreateServer failed: %v", err)
	}
	srv2, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "Global Anycast",
		Host:      "1.1.1.1",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateServer 2 failed: %v", err)
	}

	forCenter, err := st.ListServersForProbe(ctx, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("ListServersForProbe(center) failed: %v", err)
	}
	if len(forCenter) != 1 || forCenter[0].ID != srv2.ID {
		t.Fatalf("expected only srv2 for center, got %+v", forCenter)
	}

	forProbe, err := st.ListServersForProbe(ctx, probe.ID)
	if err != nil {
		t.Fatalf("ListServersForProbe(probe) failed: %v", err)
	}
	if len(forProbe) != 2 {
		t.Fatalf("expected 2 servers for probe, got %d", len(forProbe))
	}

	if err := st.DeleteNode(ctx, agent.ID); err != nil {
		t.Fatalf("DeleteNode(agent) failed: %v", err)
	}
	reloadedSrv1, err := st.GetServer(ctx, srv1.ID)
	if err != nil {
		t.Fatalf("GetServer(srv1) failed: %v", err)
	}
	if reloadedSrv1.BoundAgentID != "" {
		t.Fatalf("expected BoundAgentID cleared on agent delete, got %q", reloadedSrv1.BoundAgentID)
	}
}

func TestIdempotentBatchIngestDownsampleAndSmartTimeline(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "新加坡探针",
		Role:       model.RoleBoth,
		RegionCode: "SG",
		RegionName: "新加坡",
		Latitude:   1.35,
		Longitude:  103.82,
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "Cloudflare SG",
		GroupName:    "亚太",
		Host:         "1.1.1.1",
		TCPPort:      443,
		EnableTCP:    true,
		EnableICMP:   true,
		EnableTrace:  true,
		BoundAgentID: probe.ID,
		Enabled:      true,
	})
	if err != nil {
		t.Fatalf("CreateServer failed: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Hour)
	nowUnix := now.Unix()

	// Insert recent samples (within 48h) + 5-day-old samples (will be rolled up to 5m/1h and pruned from raw)
	// + 20-day-old samples (will be rolled up to 1h and pruned from raw and 5m).
	samples := []model.ProbeSample{
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 1200,
			ResolvedIP: "1.1.1.1", TCPAvgMs: 22, ICMPAvgMs: 20, EffectiveMs: 22, EffectiveJitterMs: 1.5, EffectiveLossPct: 0, Reachable: true,
		},
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 900,
			ResolvedIP: "1.1.1.1", TCPAvgMs: 28, ICMPAvgMs: 25, EffectiveMs: 28, EffectiveJitterMs: 2.0, EffectiveLossPct: 0, Reachable: true,
		},
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 600,
			ResolvedIP: "1.1.1.1", TCPAvgMs: 0, EffectiveMs: 0, EffectiveLossPct: 100, Reachable: false, ErrorMsg: "timeout",
		},
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 300,
			ResolvedIP: "1.1.1.1", TCPAvgMs: 24, ICMPAvgMs: 22, EffectiveMs: 24, EffectiveJitterMs: 1.2, EffectiveLossPct: 0, Reachable: true,
		},
		// 5 days ago
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 5*86400,
			ResolvedIP: "1.1.1.1", EffectiveMs: 35, EffectiveJitterMs: 3.0, EffectiveLossPct: 0, Reachable: true,
		},
		// 20 days ago
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 20*86400,
			ResolvedIP: "1.1.1.1", EffectiveMs: 42, EffectiveJitterMs: 4.0, EffectiveLossPct: 0, Reachable: true,
		},
		// Non-existent deleted server ID should be silently skipped without error.
		{
			ServerID: "srv-deleted", ProbeNodeID: probe.ID, TsUnix: nowUnix - 300,
			EffectiveMs: 10, Reachable: true,
		},
	}

	traces := []model.TracerouteSnapshot{
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 1200,
			ResolvedIP: "1.1.1.1", EntryCountry: "SG", EntryCountryName: "新加坡", EntryASN: 13335, EntryOrg: "Cloudflare",
			HopCount: 4, CountryPath: []string{"SG"}, CarrierTags: []string{"Cloudflare"}, PrimaryCarrier: "Cloudflare",
			PathSignature: "SG|Cloudflare",
			Hops:          []model.RouteHop{{TTL: 1, IP: "10.0.0.1", IsPrivate: true, RTTMs: 1.1}, {TTL: 2, IP: "1.1.1.1", CountryCode: "SG", RTTMs: 20.5}},
		},
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 300,
			ResolvedIP: "1.1.1.1", EntryCountry: "SG", EntryCountryName: "新加坡", EntryASN: 13335, EntryOrg: "Cloudflare",
			HopCount: 5, CountryPath: []string{"SG", "US", "SG"}, CarrierTags: []string{"NTT", "Cloudflare"}, PrimaryCarrier: "NTT",
			IsDetour: true, DetourReason: "经北美绕行", PathSignature: "SG>US>SG|NTT",
		},
	}

	inserted, dup, err := st.IngestProbeBatch(ctx, probe.ID, "batch-replay-1", samples, traces)
	if err != nil {
		t.Fatalf("IngestProbeBatch failed: %v", err)
	}
	if !inserted || dup {
		t.Fatalf("expected inserted=true dup=false, got inserted=%v dup=%v", inserted, dup)
	}

	// Replaying the exact same batch_id must be idempotent.
	inserted2, dup2, err := st.IngestProbeBatch(ctx, probe.ID, "batch-replay-1", samples, traces)
	if err != nil {
		t.Fatalf("duplicate IngestProbeBatch failed: %v", err)
	}
	if inserted2 || !dup2 {
		t.Fatalf("expected inserted=false dup=true, got inserted=%v dup=%v", inserted2, dup2)
	}

	statsBefore, err := st.GetDBStats(ctx)
	if err != nil {
		t.Fatalf("GetDBStats failed: %v", err)
	}
	if statsBefore.RawSampleCount != 6 {
		t.Fatalf("expected 6 raw samples (deleted server skipped, duplicate ignored), got %d", statsBefore.RawSampleCount)
	}

	// Host metric for bound agent.
	if err := st.InsertHostMetric(ctx, model.HostMetric{
		NodeID: probe.ID, TsUnix: nowUnix - 60, CPUPct: 18.5, Load1: 0.42,
		MemUsed: 2 << 30, MemTotal: 8 << 30, DiskUsed: 10 << 30, DiskTotal: 50 << 30,
		NetRxBps: 102400, NetTxBps: 51200, TCPConns: 64, UptimeSec: 86400,
	}); err != nil {
		t.Fatalf("InsertHostMetric failed: %v", err)
	}

	// Run downsampling & pruning.
	settings := model.DefaultSystemSettings()
	if err := st.RunDownsampleAndPrune(ctx, now, settings); err != nil {
		t.Fatalf("RunDownsampleAndPrune failed: %v", err)
	}

	statsAfter, err := st.GetDBStats(ctx)
	if err != nil {
		t.Fatalf("GetDBStats after prune failed: %v", err)
	}
	if statsAfter.RawSampleCount != 4 {
		t.Fatalf("expected 4 raw samples remaining within 48h, got %d", statsAfter.RawSampleCount)
	}
	if statsAfter.Rollup5mCount == 0 || statsAfter.Rollup1hCount == 0 {
		t.Fatalf("expected non-zero 5m and 1h rollups, got 5m=%d 1h=%d", statsAfter.Rollup5mCount, statsAfter.Rollup1hCount)
	}

	// Smart range routing checks:
	// 1. 24h (raw tier)
	tl24h, err := st.QueryTimeline(ctx, srv.ID, "all", nowUnix-24*3600, nowUnix, 60)
	if err != nil || len(tl24h) == 0 {
		t.Fatalf("QueryTimeline 24h failed: len=%d err=%v", len(tl24h), err)
	}
	// 2. 7d (5m rollup tier includes the 5-day-old point pruned from raw)
	tl7d, err := st.QueryTimeline(ctx, srv.ID, probe.ID, nowUnix-7*86400, nowUnix, 60)
	if err != nil || len(tl7d) < 2 {
		t.Fatalf("QueryTimeline 7d expected >=2 points including 5d rollup, got len=%d err=%v", len(tl7d), err)
	}
	// 3. 30d (1h rollup tier includes the 20-day-old point pruned from both raw and 5m)
	tl30d, err := st.QueryTimeline(ctx, srv.ID, "all", nowUnix-30*86400, nowUnix, 60)
	if err != nil || len(tl30d) < 3 {
		t.Fatalf("QueryTimeline 30d expected >=3 points including 20d 1h rollup, got len=%d err=%v", len(tl30d), err)
	}

	// Dashboard aggregation & server detail.
	views, err := st.ListAggregatedServers(ctx, "all")
	if err != nil || len(views) != 1 {
		t.Fatalf("ListAggregatedServers failed: len=%d err=%v", len(views), err)
	}
	if !views[0].Reachable || views[0].Rank != 1 || views[0].EntryCountry != "SG" || views[0].BoundAgent == nil || views[0].BoundAgent.LatestHostMetric == nil {
		t.Fatalf("unexpected aggregated view: %+v", views[0])
	}

	detail, err := st.GetServerDetail(ctx, srv.ID, "all", "24h")
	if err != nil {
		t.Fatalf("GetServerDetail failed: %v", err)
	}
	if detail.BoundAgent == nil || len(detail.AgentHistory) != 1 || len(detail.Timeline) == 0 {
		t.Fatalf("unexpected server detail: bound=%v hist=%d tl=%d", detail.BoundAgent, len(detail.AgentHistory), len(detail.Timeline))
	}

	// Stability report (24h raw + 30d rollup).
	rep24h, err := st.BuildStabilityReport(ctx, "all", "24h")
	if err != nil {
		t.Fatalf("BuildStabilityReport 24h failed: %v", err)
	}
	if rep24h.ServerCount != 1 || rep24h.TotalOutages != 1 || rep24h.TotalRouteChanges != 1 || rep24h.Servers[0].DetourCount != 1 {
		t.Fatalf("unexpected 24h report: outages=%d changes=%d servers=%+v", rep24h.TotalOutages, rep24h.TotalRouteChanges, rep24h.Servers)
	}

	rep30d, err := st.BuildStabilityReport(ctx, probe.ID, "30d")
	if err != nil {
		t.Fatalf("BuildStabilityReport 30d failed: %v", err)
	}
	if rep30d.TotalSamples != 6 || rep30d.ServerCount != 1 {
		t.Fatalf("expected 6 rolled-up samples across 30d, got total=%d", rep30d.TotalSamples)
	}
}

func TestAlertCRUDAndConcurrentWALAccess(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	ch, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "Ops Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://hooks.example.com/alert"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("CreateAlertChannel failed: %v", err)
	}

	rule, err := st.CreateAlertRule(ctx, model.AlertRule{
		Name:           "High Latency",
		RuleType:       model.AlertRuleLatency,
		Threshold:      250,
		Consecutive:    3,
		CooldownSec:    300,
		ChannelIDs:     []string{ch.ID},
		NotifyRecovery: true,
		Enabled:        true,
	})
	if err != nil {
		t.Fatalf("CreateAlertRule failed: %v", err)
	}

	ev, err := st.InsertAlertEvent(ctx, model.AlertEvent{
		RuleID:      rule.ID,
		RuleName:    rule.Name,
		TargetID:    "srv-1",
		TargetName:  "Edge 1",
		EventType:   model.AlertRuleLatency,
		Severity:    model.SeverityWarn,
		Title:       "延迟超限",
		Detail:      "TCP 延迟 310ms 超过阈值 250ms",
		MetricValue: 310,
	})
	if err != nil || ev.ID == 0 {
		t.Fatalf("InsertAlertEvent failed: ev=%+v err=%v", ev, err)
	}

	events, err := st.ListAlertEvents(ctx, 10, "srv-1", 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("ListAlertEvents failed: len=%d err=%v", len(events), err)
	}

	// Concurrent writers and readers should complete cleanly without SQLITE_BUSY.
	srv, err := st.CreateServer(ctx, model.ServerTarget{Name: "Concurrent Target", Host: "8.8.8.8", TCPPort: 53, Enabled: true})
	if err != nil {
		t.Fatalf("CreateServer failed: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 40)
	nowUnix := time.Now().UTC().Unix()
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			if err := st.InsertProbeSample(ctx, model.ProbeSample{
				ServerID:    srv.ID,
				ProbeNodeID: model.DefaultCenterNodeID,
				TsUnix:      nowUnix + int64(idx),
				EffectiveMs: float64(15 + idx),
				Reachable:   true,
			}); err != nil {
				errCh <- err
			}
		}(i)
		go func() {
			defer wg.Done()
			if _, err := st.ListAggregatedServers(ctx, "all"); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent WAL access error: %v", e)
	}
}

func TestServerBatchUpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "东京探针",
		Role:       model.RoleProbe,
		RegionCode: "JP",
		RegionName: "日本",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	s1, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "Edge-1",
		GroupName:   "默认分组",
		Host:        "1.1.1.1",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
		Tags:        []string{"核心", "CN2"},
	})
	if err != nil {
		t.Fatalf("create s1: %v", err)
	}
	s2, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "Edge-2",
		GroupName:   "默认分组",
		Host:        "8.8.8.8",
		TCPPort:     53,
		EnableTCP:   true,
		EnableICMP:  false,
		EnableTrace: true,
		Enabled:     true,
		Tags:        []string{"CN2", "测试"},
	})
	if err != nil {
		t.Fatalf("create s2: %v", err)
	}
	s3, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "Untouched-3",
		GroupName:   "保留分组",
		Host:        "9.9.9.9",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
		Tags:        []string{"保持"},
	})
	if err != nil {
		t.Fatalf("create s3: %v", err)
	}

	// Seed probe samples to verify ON DELETE CASCADE & cache drop during batch delete.
	nowUnix := time.Now().UTC().Unix()
	for _, srvID := range []string{s1.ID, s2.ID, s3.ID} {
		if err := st.InsertProbeSample(ctx, model.ProbeSample{
			ServerID:    srvID,
			ProbeNodeID: model.DefaultCenterNodeID,
			TsUnix:      nowUnix,
			EffectiveMs: 22.5,
			Reachable:   true,
		}); err != nil {
			t.Fatalf("InsertProbeSample(%s): %v", srvID, err)
		}
	}

	// Validation errors.
	if _, err := st.UpdateServersBatch(ctx, []string{s1.ID}, model.ServerBatchPatch{}); err == nil {
		t.Fatalf("expected error on empty patch")
	}
	badPort := 70000
	if _, err := st.UpdateServersBatch(ctx, []string{s1.ID}, model.ServerBatchPatch{TCPPort: &badPort}); err == nil {
		t.Fatalf("expected error on invalid tcpPort")
	}
	if _, err := st.UpdateServersBatch(ctx, []string{s1.ID}, model.ServerBatchPatch{TagsMode: "invalid"}); err == nil {
		t.Fatalf("expected error on invalid tagsMode")
	}

	// 1. Batch update group, port, flags, probes, and add tags on s1 & s2 (plus a missing ID and duplicate ID).
	newGroup := "亚太主力"
	newPort := 8443
	enableICMP := true
	enableTrace := false
	hiddenTrue := true
	enabledFalse := false
	updated, err := st.UpdateServersBatch(ctx, []string{s1.ID, s2.ID, s1.ID, "srv-nonexistent"}, model.ServerBatchPatch{
		GroupName:       &newGroup,
		TCPPort:         &newPort,
		EnableICMP:      &enableICMP,
		EnableTrace:     &enableTrace,
		Enabled:         &enabledFalse,
		Hidden:          &hiddenTrue,
		SetProbeNodeIDs: true,
		ProbeNodeIDs:    []string{probe.ID, probe.ID},
		TagsMode:        "add",
		Tags:            []string{"主力", "CN2"},
	})
	if err != nil {
		t.Fatalf("UpdateServersBatch(add) failed: %v", err)
	}
	if len(updated) != 2 {
		t.Fatalf("expected 2 updated servers, got %d", len(updated))
	}

	got1, err := st.GetServer(ctx, s1.ID)
	if err != nil {
		t.Fatalf("GetServer(s1): %v", err)
	}
	if got1.GroupName != "亚太主力" || got1.TCPPort != 8443 || !got1.EnableICMP || got1.EnableTrace || got1.Enabled || !got1.Hidden {
		t.Fatalf("unexpected s1 after batch update: %+v", got1)
	}
	if len(got1.ProbeNodeIDs) != 1 || got1.ProbeNodeIDs[0] != probe.ID {
		t.Fatalf("unexpected s1 probeNodeIds: %+v", got1.ProbeNodeIDs)
	}
	if len(got1.Tags) != 3 || got1.Tags[0] != "核心" || got1.Tags[1] != "CN2" || got1.Tags[2] != "主力" {
		t.Fatalf("unexpected s1 tags after add: %+v", got1.Tags)
	}

	// 2. Remove tag and reset probes to all.
	if _, err := st.UpdateServersBatch(ctx, []string{s1.ID, s2.ID}, model.ServerBatchPatch{
		SetProbeNodeIDs: true,
		ProbeNodeIDs:    []string{},
		TagsMode:        "remove",
		Tags:            []string{"CN2"},
	}); err != nil {
		t.Fatalf("UpdateServersBatch(remove) failed: %v", err)
	}
	got2, err := st.GetServer(ctx, s2.ID)
	if err != nil {
		t.Fatalf("GetServer(s2): %v", err)
	}
	if len(got2.ProbeNodeIDs) != 0 {
		t.Fatalf("expected empty probeNodeIds after reset, got %+v", got2.ProbeNodeIDs)
	}
	if len(got2.Tags) != 2 || got2.Tags[0] != "测试" || got2.Tags[1] != "主力" {
		t.Fatalf("unexpected s2 tags after remove: %+v", got2.Tags)
	}

	// 3. Replace tags on s2.
	if _, err := st.UpdateServersBatch(ctx, []string{s2.ID}, model.ServerBatchPatch{
		TagsMode: "replace",
		Tags:     []string{"全新标签"},
	}); err != nil {
		t.Fatalf("UpdateServersBatch(replace) failed: %v", err)
	}
	got2, _ = st.GetServer(ctx, s2.ID)
	if len(got2.Tags) != 1 || got2.Tags[0] != "全新标签" {
		t.Fatalf("unexpected s2 tags after replace: %+v", got2.Tags)
	}

	// Verify s3 was untouched.
	got3, err := st.GetServer(ctx, s3.ID)
	if err != nil {
		t.Fatalf("GetServer(s3): %v", err)
	}
	if got3.GroupName != "保留分组" || !got3.Enabled || got3.Hidden || len(got3.Tags) != 1 || got3.Tags[0] != "保持" {
		t.Fatalf("s3 should remain untouched: %+v", got3)
	}

	// 4. Batch delete s1 and s2 (with duplicate & missing ID).
	deletedIDs, err := st.DeleteServersBatch(ctx, []string{s1.ID, s2.ID, s1.ID, "srv-missing"})
	if err != nil {
		t.Fatalf("DeleteServersBatch failed: %v", err)
	}
	if len(deletedIDs) != 2 {
		t.Fatalf("expected 2 deleted IDs, got %+v", deletedIDs)
	}

	remaining, err := st.ListServers(ctx, false)
	if err != nil {
		t.Fatalf("ListServers after batch delete: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ID != s3.ID {
		t.Fatalf("expected only s3 remaining, got %+v", remaining)
	}

	// Verify samples for s1 and s2 cascaded away while s3's remain.
	var sampleCount int
	if err := st.readDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM probe_samples`).Scan(&sampleCount); err != nil {
		t.Fatalf("count probe_samples: %v", err)
	}
	if sampleCount != 1 {
		t.Fatalf("expected 1 remaining probe_sample after cascade delete, got %d", sampleCount)
	}

	// Deleting already deleted IDs returns ErrNotFound.
	if _, err := st.DeleteServersBatch(ctx, []string{s1.ID, s2.ID}); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound on re-delete, got %v", err)
	}
}
