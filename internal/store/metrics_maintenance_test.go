package store

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"owncore.ping/internal/model"
)

type stubGeoResolver struct {
	records map[string]model.GeoInfo
}

func (g *stubGeoResolver) LookupIP(ip string) model.GeoInfo {
	if g != nil {
		if info, ok := g.records[ip]; ok {
			return info
		}
	}
	return model.GeoInfo{IP: ip}
}

func (g *stubGeoResolver) IdentifyCarrier(ip string, asn uint, org string) string {
	if g != nil {
		if info, ok := g.records[ip]; ok && info.CarrierTag != "" {
			return info.CarrierTag
		}
	}
	return ""
}

func TestQueryTimelineForServersAllTiers(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "上海探针",
		Role:       model.RoleProbe,
		RegionCode: "CN",
		RegionName: "中国",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	srvCN1, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "CN-HZ", Host: "223.5.5.5", TCPPort: 443, EnableTCP: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer CN1 failed: %v", err)
	}
	srvCN2, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "CN-SZ", Host: "119.29.29.29", TCPPort: 443, EnableTCP: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer CN2 failed: %v", err)
	}
	srvUS, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "US-CF", Host: "1.1.1.1", TCPPort: 443, EnableTCP: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer US failed: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Hour)
	nowUnix := now.Unix()

	// Empty server list must return non-nil empty slice without error.
	emptyPts, err := st.QueryTimelineForServers(ctx, nil, "all", nowUnix-3600, nowUnix, 60)
	if err != nil {
		t.Fatalf("QueryTimelineForServers(nil) failed: %v", err)
	}
	if emptyPts == nil || len(emptyPts) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", emptyPts)
	}
	blankPts, err := st.QueryTimelineForServers(ctx, []string{"", "  "}, "all", nowUnix-3600, nowUnix, 60)
	if err != nil || blankPts == nil || len(blankPts) != 0 {
		t.Fatalf("expected non-nil empty slice for blank ids, got len=%d err=%v", len(blankPts), err)
	}

	samples := []model.ProbeSample{
		// Recent (within 48h, raw tier)
		{ServerID: srvCN1.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 600, EffectiveMs: 20, EffectiveJitterMs: 1, Reachable: true},
		{ServerID: srvCN2.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 600, EffectiveMs: 40, EffectiveJitterMs: 3, Reachable: true},
		{ServerID: srvUS.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 600, EffectiveMs: 260, EffectiveJitterMs: 12, Reachable: true},
		// 5 days ago (5m rollup tier after prune)
		{ServerID: srvCN1.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 5*86400, EffectiveMs: 25, EffectiveJitterMs: 2, Reachable: true},
		{ServerID: srvCN2.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 5*86400, EffectiveMs: 35, EffectiveJitterMs: 2, Reachable: true},
		{ServerID: srvUS.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 5*86400, EffectiveMs: 300, EffectiveJitterMs: 15, Reachable: true},
		// 20 days ago (1h rollup tier after prune)
		{ServerID: srvCN1.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 20*86400, EffectiveMs: 30, EffectiveJitterMs: 2, Reachable: true},
		{ServerID: srvCN2.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 20*86400, EffectiveMs: 50, EffectiveJitterMs: 4, Reachable: true},
		{ServerID: srvUS.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 20*86400, EffectiveMs: 320, EffectiveJitterMs: 20, Reachable: true},
	}

	if _, _, err := st.IngestProbeBatch(ctx, probe.ID, "batch-multi-srv", samples, nil); err != nil {
		t.Fatalf("IngestProbeBatch failed: %v", err)
	}
	if err := st.RunDownsampleAndPrune(ctx, now, model.DefaultSystemSettings()); err != nil {
		t.Fatalf("RunDownsampleAndPrune failed: %v", err)
	}

	// Single-server delegation
	singlePts, err := st.QueryTimelineForServers(ctx, []string{srvCN1.ID}, "all", nowUnix-3600, nowUnix, 60)
	if err != nil || len(singlePts) != 1 {
		t.Fatalf("single server timeline failed: len=%d err=%v", len(singlePts), err)
	}
	if math.Abs(singlePts[0].AvgMs-20) > 0.01 || singlePts[0].TotalCount != 1 {
		t.Fatalf("unexpected single server point: %+v", singlePts[0])
	}

	// Multi-server raw tier (with duplicate ID in input)
	rawPts, err := st.QueryTimelineForServers(ctx, []string{srvCN1.ID, srvCN1.ID, srvCN2.ID}, "all", nowUnix-3600, nowUnix, 60)
	if err != nil || len(rawPts) != 1 {
		t.Fatalf("multi-server raw timeline failed: len=%d err=%v", len(rawPts), err)
	}
	if math.Abs(rawPts[0].AvgMs-30) > 0.01 || rawPts[0].TotalCount != 2 {
		t.Fatalf("expected CN-only avgMs=30 totalCount=2, got %+v", rawPts[0])
	}

	// Multi-server 7d (5m rollup tier)
	rollup5mPts, err := st.QueryTimelineForServers(ctx, []string{srvCN1.ID, srvCN2.ID}, probe.ID, nowUnix-7*86400, nowUnix, 60)
	if err != nil || len(rollup5mPts) < 2 {
		t.Fatalf("multi-server 7d timeline expected >=2 points, got len=%d err=%v", len(rollup5mPts), err)
	}
	for _, pt := range rollup5mPts {
		if pt.AvgMs > 100 || pt.TotalCount != 2 {
			t.Fatalf("US server leaked into CN 7d rollup timeline: %+v", pt)
		}
	}

	// Multi-server 30d (1h rollup tier)
	rollup1hPts, err := st.QueryTimelineForServers(ctx, []string{srvCN1.ID, srvCN2.ID}, "all", nowUnix-30*86400, nowUnix, 60)
	if err != nil || len(rollup1hPts) < 3 {
		t.Fatalf("multi-server 30d timeline expected >=3 points, got len=%d err=%v", len(rollup1hPts), err)
	}
	for _, pt := range rollup1hPts {
		if pt.AvgMs > 100 || pt.TotalCount != 2 {
			t.Fatalf("US server leaked into CN 30d rollup timeline: %+v", pt)
		}
	}
}

func TestClearHistoricalDataScopesAndPreservation(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	if _, _, _, err := st.EnsureBootstrapAdmin(ctx, "admin", "strongpass123"); err != nil {
		t.Fatalf("EnsureBootstrapAdmin failed: %v", err)
	}
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	settings.SiteName = "OwnCore-Preserved"
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "HK-Probe", Role: model.RoleBoth, RegionCode: "HK", RegionName: "香港",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Target-01", Host: "1.1.1.1", TCPPort: 443, EnableTCP: true, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer failed: %v", err)
	}
	ch, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name: "Webhook-01", ChannelType: model.AlertChannelWebhook,
		Config: map[string]any{"url": "https://example.invalid/hook"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateAlertChannel failed: %v", err)
	}
	rule, err := st.CreateAlertRule(ctx, model.AlertRule{
		Name: "Latency Rule", RuleType: model.AlertRuleLatency, Threshold: 150,
		Consecutive: 2, CooldownSec: 300, ChannelIDs: []string{ch.ID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateAlertRule failed: %v", err)
	}
	windows, err := st.ListReportTimeWindows(ctx, false)
	if err != nil || len(windows) == 0 {
		t.Fatalf("ListReportTimeWindows failed: len=%d err=%v", len(windows), err)
	}

	seedHistory := func(batchSuffix string) {
		t.Helper()
		now := time.Now().UTC().Truncate(time.Hour)
		nowUnix := now.Unix()
		_, _, err := st.IngestProbeBatch(ctx, probe.ID, "batch-clear-"+batchSuffix,
			[]model.ProbeSample{
				{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 300, EffectiveMs: 25, Reachable: true},
				{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 600, EffectiveMs: 30, Reachable: true},
			},
			[]model.TracerouteSnapshot{
				{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 300, ResolvedIP: "1.1.1.1", EntryCountry: "US"},
			},
		)
		if err != nil {
			t.Fatalf("seed batch failed: %v", err)
		}
		if err := st.RunDownsampleAndPrune(ctx, now, model.DefaultSystemSettings()); err != nil {
			t.Fatalf("seed downsample failed: %v", err)
		}
		if err := st.InsertHostMetric(ctx, model.HostMetric{
			NodeID: probe.ID, TsUnix: nowUnix - 60, CPUPct: 22.0, MemUsed: 1024, MemTotal: 4096,
		}); err != nil {
			t.Fatalf("seed host metric failed: %v", err)
		}
		if _, err := st.InsertAlertEvent(ctx, model.AlertEvent{
			RuleID: rule.ID, RuleName: rule.Name, TargetID: srv.ID, TargetName: srv.Name,
			EventType: model.AlertRuleLatency, Severity: model.SeverityWarn,
			Title: "延迟超限", Detail: "测试告警记录", TsUnix: nowUnix - 60,
		}); err != nil {
			t.Fatalf("seed alert event failed: %v", err)
		}
		if _, _, err := st.GenerateAndSaveWindowReport(ctx, windows[0].ID, now.Format("2006-01-02"), "all", model.WindowTriggerManual); err != nil {
			t.Fatalf("seed window report failed: %v", err)
		}
	}

	seedHistory("1")

	// Invalid scope must fail and leave all tables untouched.
	if _, err := st.ClearHistoricalData(ctx, "invalid_scope"); !errors.Is(err, ErrInvalidHistoryScope) {
		t.Fatalf("expected ErrInvalidHistoryScope, got %v", err)
	}
	stats, err := st.GetDBStats(ctx)
	if err != nil {
		t.Fatalf("GetDBStats failed: %v", err)
	}
	if stats.RawSampleCount != 2 || stats.TraceSnapshotCount != 1 || stats.HostMetricCount != 1 || stats.AlertEventCount != 1 || stats.WindowReportCount != 1 {
		t.Fatalf("unexpected seeded stats: %+v", stats)
	}

	// Scope: traces
	delTraces, err := st.ClearHistoricalData(ctx, "traces")
	if err != nil {
		t.Fatalf("ClearHistoricalData(traces) failed: %v", err)
	}
	if delTraces["traceroute_snapshots"] != 1 {
		t.Fatalf("expected 1 trace deleted, got %+v", delTraces)
	}
	stats, _ = st.GetDBStats(ctx)
	if stats.TraceSnapshotCount != 0 || stats.RawSampleCount != 2 || stats.HostMetricCount != 1 || stats.AlertEventCount != 1 || stats.WindowReportCount != 1 {
		t.Fatalf("traces scope affected wrong tables: %+v", stats)
	}

	// Scope: host_metrics
	delHost, err := st.ClearHistoricalData(ctx, "host_metrics")
	if err != nil || delHost["host_metrics"] != 1 {
		t.Fatalf("ClearHistoricalData(host_metrics) failed: del=%+v err=%v", delHost, err)
	}

	// Scope: alerts
	delAlerts, err := st.ClearHistoricalData(ctx, "alerts")
	if err != nil || delAlerts["alert_events"] != 1 {
		t.Fatalf("ClearHistoricalData(alerts) failed: del=%+v err=%v", delAlerts, err)
	}

	// Scope: reports
	delReports, err := st.ClearHistoricalData(ctx, "reports")
	if err != nil || delReports["window_reports"] != 1 {
		t.Fatalf("ClearHistoricalData(reports) failed: del=%+v err=%v", delReports, err)
	}

	// Scope: metrics (must also clear ingested_batches)
	delMetrics, err := st.ClearHistoricalData(ctx, "metrics")
	if err != nil {
		t.Fatalf("ClearHistoricalData(metrics) failed: %v", err)
	}
	if delMetrics["probe_samples"] != 2 || delMetrics["probe_rollup_5m"] < 1 || delMetrics["probe_rollup_1h"] < 1 || delMetrics["ingested_batches"] != 1 {
		t.Fatalf("unexpected metrics deleted counts: %+v", delMetrics)
	}

	// Re-seed with exact same batch_id "batch-clear-1" to confirm ingested_batches was cleared!
	seedHistory("1")

	// Empty scope defaults to "all"
	delAll, err := st.ClearHistoricalData(ctx, "")
	if err != nil {
		t.Fatalf("ClearHistoricalData(empty) failed: %v", err)
	}
	if delAll["probe_samples"] != 2 || delAll["traceroute_snapshots"] != 1 || delAll["host_metrics"] != 1 || delAll["alert_events"] != 1 || delAll["window_reports"] != 1 || delAll["ingested_batches"] != 1 {
		t.Fatalf("unexpected all deleted counts: %+v", delAll)
	}
	statsAfterAll, err := st.GetDBStats(ctx)
	if err != nil {
		t.Fatalf("GetDBStats after all failed: %v", err)
	}
	if statsAfterAll.RawSampleCount != 0 || statsAfterAll.Rollup5mCount != 0 || statsAfterAll.Rollup1hCount != 0 ||
		statsAfterAll.TraceSnapshotCount != 0 || statsAfterAll.HostMetricCount != 0 || statsAfterAll.AlertEventCount != 0 ||
		statsAfterAll.WindowReportCount != 0 {
		t.Fatalf("expected all historical stats zero after clear all, got %+v", statsAfterAll)
	}

	// Confirm ALL configuration & inventory tables are untouched.
	gotServers, err := st.ListServers(ctx, false)
	if err != nil || len(gotServers) != 1 || gotServers[0].ID != srv.ID {
		t.Fatalf("servers table corrupted: len=%d err=%v", len(gotServers), err)
	}
	gotNodes, err := st.ListNodes(ctx, "all")
	if err != nil || len(gotNodes) != 2 {
		t.Fatalf("monitor_nodes table corrupted: len=%d err=%v", len(gotNodes), err)
	}
	gotSettings, err := st.GetSettings(ctx)
	if err != nil || gotSettings.SiteName != "OwnCore-Preserved" {
		t.Fatalf("settings table corrupted: %+v err=%v", gotSettings, err)
	}
	if _, err := st.AuthenticateAdmin(ctx, "admin", "strongpass123"); err != nil {
		t.Fatalf("admin_users table corrupted: %v", err)
	}
	gotRules, err := st.ListAlertRules(ctx, false)
	if err != nil || len(gotRules) != 1 || gotRules[0].ID != rule.ID {
		t.Fatalf("alert_rules table corrupted: len=%d err=%v", len(gotRules), err)
	}
	gotChannels, err := st.ListAlertChannels(ctx, false)
	if err != nil || len(gotChannels) != 1 || gotChannels[0].ID != ch.ID {
		t.Fatalf("alert_channels table corrupted: len=%d err=%v", len(gotChannels), err)
	}
	gotWindows, err := st.ListReportTimeWindows(ctx, false)
	if err != nil || len(gotWindows) != len(windows) {
		t.Fatalf("report_time_windows table corrupted: len=%d want=%d err=%v", len(gotWindows), len(windows), err)
	}
}

func TestReenrichTracerouteSnapshots(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "SH-Probe", Role: model.RoleProbe, RegionCode: "CN", RegionName: "中国",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	srvCN, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Aliyun-HZ", Host: "223.5.5.5", TCPPort: 443, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer CN failed: %v", err)
	}
	srvHK, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "HK-Detour", Host: "203.218.1.1", TCPPort: 443, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer HK failed: %v", err)
	}

	nowUnix := time.Now().UTC().Unix()
	if err := st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:    srvCN.ID,
		ProbeNodeID: probe.ID,
		TsUnix:      nowUnix - 120,
		ResolvedIP:  "223.5.5.5",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "192.168.1.1", RTTMs: 1.0},
			{TTL: 2, IP: "59.43.10.1", RTTMs: 8.5},
			{TTL: 3, IP: "223.5.5.5", RTTMs: 14.2},
		},
	}); err != nil {
		t.Fatalf("InsertTracerouteSnapshot CN failed: %v", err)
	}
	if err := st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID:    srvHK.ID,
		ProbeNodeID: probe.ID,
		TsUnix:      nowUnix - 60,
		ResolvedIP:  "203.218.1.1",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "202.97.1.1", RTTMs: 12.0},
			{TTL: 2, IP: "1.1.1.1", RTTMs: 155.0},
			{TTL: 3, IP: "203.218.1.1", RTTMs: 210.0},
		},
	}); err != nil {
		t.Fatalf("InsertTracerouteSnapshot HK failed: %v", err)
	}

	resolver := &stubGeoResolver{
		records: map[string]model.GeoInfo{
			"192.168.1.1": {IP: "192.168.1.1", CountryName: "内网/保留", IsPrivate: true},
			"59.43.10.1":  {IP: "59.43.10.1", CountryCode: "CN", CountryName: "中国", City: "上海市", ASN: 4809, Org: "China Telecom CN2", CarrierTag: "电信 CN2 GIA"},
			"223.5.5.5":   {IP: "223.5.5.5", CountryCode: "CN", CountryName: "中国", City: "浙江省杭州市", ASN: 37963, Org: "Alibaba Cloud", CarrierTag: "阿里云"},
			"202.97.1.1":  {IP: "202.97.1.1", CountryCode: "CN", CountryName: "中国", City: "广东省广州市", ASN: 4134, Org: "CHINANET", CarrierTag: "电信 163"},
			"1.1.1.1":     {IP: "1.1.1.1", CountryCode: "US", CountryName: "美国", ASN: 13335, Org: "Cloudflare", CarrierTag: "Cloudflare"},
			"203.218.1.1": {IP: "203.218.1.1", CountryCode: "HK", CountryName: "香港", City: "香港", ASN: 4760, Org: "HKT Limited", CarrierTag: "HKT"},
		},
	}

	updated, err := st.ReenrichTracerouteSnapshots(ctx, resolver, map[string]string{probe.ID: "CN"})
	if err != nil {
		t.Fatalf("ReenrichTracerouteSnapshots failed: %v", err)
	}
	if updated != 2 {
		t.Fatalf("expected 2 updated snapshots, got %d", updated)
	}

	cnSnap, err := st.GetLatestTraceroute(ctx, srvCN.ID, probe.ID)
	if err != nil {
		t.Fatalf("GetLatestTraceroute CN failed: %v", err)
	}
	if cnSnap.EntryCountry != "CN" || cnSnap.EntryCountryName != "中国" || cnSnap.EntryCity != "浙江省杭州市" ||
		cnSnap.EntryASN != 37963 || cnSnap.EntryOrg != "Alibaba Cloud" || cnSnap.PrimaryCarrier != "电信 CN2 GIA" ||
		cnSnap.IsDetour || cnSnap.PathSignature != "CN|电信 CN2 GIA" {
		t.Fatalf("unexpected enriched CN snapshot: %+v", cnSnap)
	}
	if len(cnSnap.Hops) != 3 || !cnSnap.Hops[0].IsPrivate || cnSnap.Hops[1].City != "上海市" || cnSnap.Hops[2].City != "浙江省杭州市" {
		t.Fatalf("unexpected enriched CN hops: %+v", cnSnap.Hops)
	}

	hkSnap, err := st.GetLatestTraceroute(ctx, srvHK.ID, probe.ID)
	if err != nil {
		t.Fatalf("GetLatestTraceroute HK failed: %v", err)
	}
	if hkSnap.EntryCountry != "HK" || hkSnap.EntryASN != 4760 || !hkSnap.IsDetour || hkSnap.DetourReason == "" {
		t.Fatalf("expected HK snapshot detour after re-enrichment, got %+v", hkSnap)
	}
	if len(hkSnap.CountryPath) != 3 || hkSnap.CountryPath[0] != "CN" || hkSnap.CountryPath[1] != "US" || hkSnap.CountryPath[2] != "HK" {
		t.Fatalf("unexpected HK country path: %+v", hkSnap.CountryPath)
	}
}

func TestReenrichTracerouteSnapshotsCleansSquattedDetourAndSlimRows(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "SZ-Aliyun", Role: model.RoleProbe, RegionCode: "CN", RegionName: "广东 深圳",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	srvSG, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "SG-AWS", Host: "18.143.237.221", TCPPort: 443, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer failed: %v", err)
	}

	nowUnix := time.Now().UTC().Unix()
	oldHops := []model.RouteHop{
		{TTL: 1, IP: "11.73.1.132", RTTMs: 1.8, CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
		{TTL: 2, IP: "11.73.35.166", RTTMs: 3.3, CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
		{TTL: 3, IP: "172.29.229.111", RTTMs: 5.3, IsPrivate: true},
		{TTL: 4, IP: "183.2.182.185", RTTMs: 5.2, CountryCode: "CN", CountryName: "中国", ASN: 4134, Org: "Chinanet", CarrierTag: "电信 163"},
		{TTL: 5, IP: "18.143.237.221", RTTMs: 51.8, CountryCode: "SG", CountryName: "新加坡", ASN: 16509, Org: "Amazon.com, Inc.", CarrierTag: "AWS"},
	}

	// Insert 3 snapshots with identical old buggy detour signature so #2 and #3 get slimmed (hops_json == "[]").
	for i := 0; i < 3; i++ {
		ts := nowUnix - int64((3-i)*60)
		if err := st.InsertProbeSample(ctx, model.ProbeSample{
			ServerID: srvSG.ID, ProbeNodeID: probe.ID, TsUnix: ts,
			ResolvedIP: "18.143.237.221", EffectiveMs: 51.8, Reachable: true,
		}); err != nil {
			t.Fatalf("InsertProbeSample #%d: %v", i, err)
		}
		if err := st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
			ServerID:         srvSG.ID,
			ProbeNodeID:      probe.ID,
			TsUnix:           ts,
			ResolvedIP:       "18.143.237.221",
			EntryCountry:     "SG",
			EntryCountryName: "新加坡",
			EntryASN:         16509,
			EntryOrg:         "Amazon.com, Inc.",
			HopCount:         len(oldHops),
			Hops:             oldHops,
			CountryPath:      []string{"US", "CN", "SG"},
			CarrierTags:      []string{"电信 163", "AWS"},
			PrimaryCarrier:   "AWS",
			IsDetour:         true,
			DetourReason:     "绕美访问亚洲节点 (CN -> US -> CN -> SG)",
			PathSignature:    "US->CN->SG|AWS",
		}); err != nil {
			t.Fatalf("InsertTracerouteSnapshot #%d: %v", i, err)
		}
	}

	resolver := &stubGeoResolver{
		records: map[string]model.GeoInfo{
			"11.73.1.132":    {IP: "11.73.1.132", CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
			"11.73.35.166":   {IP: "11.73.35.166", CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
			"172.29.229.111": {IP: "172.29.229.111", CountryName: "内网/保留", IsPrivate: true},
			"183.2.182.185":  {IP: "183.2.182.185", CountryCode: "CN", CountryName: "中国", City: "广东省广州市", ASN: 4134, Org: "Chinanet", CarrierTag: "电信 163"},
			"18.143.237.221": {IP: "18.143.237.221", CountryCode: "SG", CountryName: "新加坡", ASN: 16509, Org: "Amazon.com, Inc.", CarrierTag: "AWS"},
		},
	}

	updated, err := st.ReenrichTracerouteSnapshots(ctx, resolver, map[string]string{probe.ID: "CN"})
	if err != nil {
		t.Fatalf("ReenrichTracerouteSnapshots failed: %v", err)
	}
	if updated != 3 {
		t.Fatalf("expected 3 updated snapshots, got %d", updated)
	}

	latest, err := st.GetLatestTraceroute(ctx, srvSG.ID, probe.ID)
	if err != nil {
		t.Fatalf("GetLatestTraceroute failed: %v", err)
	}
	if latest.IsDetour || latest.DetourReason != "" {
		t.Fatalf("expected cleaned latest trace without detour, got detour=%v reason=%q", latest.IsDetour, latest.DetourReason)
	}
	if len(latest.CountryPath) != 2 || latest.CountryPath[0] != "CN" || latest.CountryPath[1] != "SG" {
		t.Fatalf("expected CountryPath=[CN SG], got %v", latest.CountryPath)
	}
	if !latest.Hops[0].IsPrivate || latest.Hops[0].ASN != 0 || !latest.Hops[1].IsPrivate || latest.Hops[1].ASN != 0 {
		t.Fatalf("expected 11.73.x.x hops sanitized as private underlay, got hop0=%+v hop1=%+v", latest.Hops[0], latest.Hops[1])
	}

	// Verify both full and slimmed rows in traceroute_snapshots are cleaned and slim rows stay slim.
	var detourRows, slimRows int
	if err := st.readDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM traceroute_snapshots WHERE is_detour = 1`).Scan(&detourRows); err != nil {
		t.Fatal(err)
	}
	if err := st.readDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM traceroute_snapshots WHERE hops_json = '[]'`).Scan(&slimRows); err != nil {
		t.Fatal(err)
	}
	if detourRows != 0 || slimRows != 2 {
		t.Fatalf("expected 0 detour rows and 2 slim rows, got detourRows=%d slimRows=%d", detourRows, slimRows)
	}

	report, err := st.BuildStabilityReport(ctx, probe.ID, "24h")
	if err != nil {
		t.Fatalf("BuildStabilityReport failed: %v", err)
	}
	if len(report.Servers) != 1 || report.Servers[0].DetourCount != 0 {
		t.Fatalf("expected StabilityReport DetourCount=0 after reenrich, got %+v", report.Servers)
	}

	// Also verify exported maintenance state getter/setter roundtrip.
	if err := st.SetMaintenanceInt(ctx, "route_enrichment_v", 1); err != nil {
		t.Fatalf("SetMaintenanceInt failed: %v", err)
	}
	gotVer, err := st.GetMaintenanceInt(ctx, "route_enrichment_v")
	if err != nil || gotVer != 1 {
		t.Fatalf("GetMaintenanceInt = (%d, %v), want (1, nil)", gotVer, err)
	}
}
