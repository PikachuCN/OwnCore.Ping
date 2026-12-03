package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"owncore.ping/internal/model"
)

func TestIncrementalRollupAndLateHistoricalReplay(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "HK-Probe",
		Role:       model.RoleProbe,
		RegionCode: "HK",
		RegionName: "香港",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Edge-1", Host: "1.1.1.1", TCPPort: 443, EnableTCP: true, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Hour)
	nowUnix := now.Unix()

	// 1. Live batch arrives first at now - 60s.
	_, _, err = st.IngestProbeBatch(ctx, probe.ID, "live-1", []model.ProbeSample{
		{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 60, EffectiveMs: 18.5, EffectiveJitterMs: 1.0, Reachable: true},
		{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 45, EffectiveMs: 20.5, EffectiveJitterMs: 1.2, Reachable: true},
	}, []model.TracerouteSnapshot{
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 60,
			ResolvedIP: "1.1.1.1", EntryCountry: "HK", PrimaryCarrier: "CN2", PathSignature: "HK|CN2",
			HopCount: 2, Hops: []model.RouteHop{{TTL: 1, IP: "10.0.0.1", RTTMs: 1}, {TTL: 2, IP: "1.1.1.1", RTTMs: 18}},
		},
	})
	if err != nil {
		t.Fatalf("IngestProbeBatch live-1: %v", err)
	}

	settings := model.DefaultSystemSettings()
	if err := st.RunDownsampleAndPrune(ctx, now, settings); err != nil {
		t.Fatalf("RunDownsampleAndPrune #1: %v", err)
	}
	wm1, err := st.getMaintenanceInt(ctx, maintKeyLastRolledSampleID)
	if err != nil || wm1 != 2 {
		t.Fatalf("expected watermark=2 after first rollup, got %d err=%v", wm1, err)
	}

	// 2. Late historical replay arrives AFTER live batch (3h ago + 5d ago), with worse latency and older trace.
	_, _, err = st.IngestProbeBatch(ctx, probe.ID, "replay-old-1", []model.ProbeSample{
		{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 3*3600, EffectiveMs: 88.0, Reachable: false, EffectiveLossPct: 100},
		{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 5*86400, EffectiveMs: 95.0, Reachable: true},
	}, []model.TracerouteSnapshot{
		{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 3*3600,
			ResolvedIP: "1.1.1.1", EntryCountry: "US", PrimaryCarrier: "163", PathSignature: "US|163",
			HopCount: 3, Hops: []model.RouteHop{{TTL: 1, IP: "202.97.1.1", RTTMs: 40}},
		},
	})
	if err != nil {
		t.Fatalf("IngestProbeBatch replay-old-1: %v", err)
	}

	// Materialized latest_probe_samples & latest_traceroutes MUST NOT regress to older replayed timestamps.
	latestSamples, err := st.loadLatestSamplesMap(ctx)
	if err != nil {
		t.Fatalf("loadLatestSamplesMap: %v", err)
	}
	ls := latestSamples[samplePairKey{serverID: srv.ID, probeNodeID: probe.ID}]
	if ls.TsUnix != nowUnix-45 || !ls.Reachable {
		t.Fatalf("historical replay regressed latest_probe_samples: got %+v", ls)
	}
	lt, err := st.GetLatestTraceroute(ctx, srv.ID, probe.ID)
	if err != nil || lt.TsUnix != nowUnix-60 || lt.EntryCountry != "HK" {
		t.Fatalf("historical replay regressed latest_traceroutes: got %+v err=%v", lt, err)
	}

	// 3. Second incremental downsample MUST pick up late historical samples (id > wm1) into 5m & 1h rollups,
	// while pruning the 5-day-old raw sample.
	if err := st.RunDownsampleAndPrune(ctx, now, settings); err != nil {
		t.Fatalf("RunDownsampleAndPrune #2: %v", err)
	}
	wm2, err := st.getMaintenanceInt(ctx, maintKeyLastRolledSampleID)
	if err != nil || wm2 != 4 {
		t.Fatalf("expected watermark=4 after second rollup, got %d err=%v", wm2, err)
	}

	tl7d, err := st.QueryTimeline(ctx, srv.ID, probe.ID, nowUnix-7*86400, nowUnix, 60)
	if err != nil || len(tl7d) < 3 {
		t.Fatalf("expected >=3 rollup points (5d, 3h, now) after incremental replay rollup, got len=%d err=%v", len(tl7d), err)
	}

	// 4. Hybrid 24h uptime: rolled-up 5m buckets (2 ok + 1 fail = 3 samples in 24h) + 1 brand-new unrolled tail fail -> 2/4 = 50%.
	_, _, err = st.IngestProbeBatch(ctx, probe.ID, "live-2", []model.ProbeSample{
		{ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: nowUnix - 15, EffectiveMs: 0, EffectiveLossPct: 100, Reachable: false},
	}, nil)
	if err != nil {
		t.Fatalf("IngestProbeBatch live-2: %v", err)
	}
	uptimeMap, err := st.load24hUptimeMap(ctx, probe.ID, nowUnix-24*3600)
	if err != nil {
		t.Fatalf("load24hUptimeMap: %v", err)
	}
	if uptimeMap[srv.ID] != 50.0 {
		t.Fatalf("expected hybrid 24h uptime 50.0%% (2 ok / 4 total), got %.2f%%", uptimeMap[srv.ID])
	}
}

func TestLegacyV4MigrationToV5BackfillsLatestTables(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy_v4.db")

	// Build a real v4 SQLite database using migrations 1..4 only.
	rawDB, err := sql.Open("sqlite", buildWriteDSN(dbPath, false))
	if err != nil {
		t.Fatalf("open raw v4 db: %v", err)
	}
	rawDB.SetMaxOpenConns(1)
	if _, err := rawDB.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	for _, m := range schemaMigrations {
		if m.version > 4 {
			continue
		}
		if _, err := rawDB.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply v%d migration: %v", m.version, err)
		}
		if _, err := rawDB.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, m.version, nowStr); err != nil {
			t.Fatalf("record v%d migration: %v", m.version, err)
		}
	}

	nowUnix := time.Now().UTC().Unix()
	if _, err := rawDB.ExecContext(ctx, `
INSERT INTO monitor_nodes (id, name, role, status, created_at, updated_at)
VALUES ('node-v4', 'V4-Both', 'both', 'online', ?, ?)`, nowStr, nowStr); err != nil {
		t.Fatalf("seed v4 node: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
INSERT INTO servers (id, name, host, tcp_port, enabled, hidden, created_at, updated_at)
VALUES ('srv-v4', 'V4-Server', '1.1.1.1', 443, 1, 0, ?, ?)`, nowStr, nowStr); err != nil {
		t.Fatalf("seed v4 server: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
INSERT INTO probe_samples (server_id, probe_node_id, ts_unix, effective_ms, reachable)
VALUES ('srv-v4', 'node-v4', ?, 40.0, 1), ('srv-v4', 'node-v4', ?, 19.5, 1)`, nowUnix-120, nowUnix-30); err != nil {
		t.Fatalf("seed v4 samples: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
INSERT INTO traceroute_snapshots (server_id, probe_node_id, ts_unix, resolved_ip, entry_country, entry_city, hop_count, hops_json, path_signature)
VALUES ('srv-v4', 'node-v4', ?, '1.1.1.1', 'SG', '新加坡', 2, '[{"ttl":1,"ip":"1.1.1.1","rttMs":19.5}]', 'SG|CF')`, nowUnix-30); err != nil {
		t.Fatalf("seed v4 trace: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
INSERT INTO host_metrics (node_id, ts_unix, cpu_pct, mem_used, mem_total)
VALUES ('node-v4', ?, 12.0, 1000, 4000), ('node-v4', ?, 55.5, 2000, 4000)`, nowUnix-60, nowUnix-10); err != nil {
		t.Fatalf("seed v4 host_metrics: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw v4 db: %v", err)
	}

	// Open with current Store (auto-applies v5 and backfills latest_* materialized tables).
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(legacy v4): %v", err)
	}
	defer st.Close()

	views, err := st.ListAggregatedServers(ctx, "node-v4")
	if err != nil || len(views) != 1 {
		t.Fatalf("ListAggregatedServers after v5 migration: len=%d err=%v", len(views), err)
	}
	if views[0].EffectiveMs != 19.5 || views[0].EntryCountry != "SG" {
		t.Fatalf("expected backfilled latest sample (19.5ms) & trace (SG), got %+v", views[0])
	}

	tr, err := st.GetLatestTraceroute(ctx, "srv-v4", "node-v4")
	if err != nil || len(tr.Hops) != 1 {
		t.Fatalf("expected backfilled latest_traceroutes with hops, got %+v err=%v", tr, err)
	}
	hm, err := st.GetLatestHostMetric(ctx, "node-v4")
	if err != nil || hm == nil || hm.CPUPct != 55.5 {
		t.Fatalf("expected backfilled latest_host_metrics (55.5%%), got %+v err=%v", hm, err)
	}
}

func TestTracerouteUnchangedPathSlimmingAndReportAccuracy(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "SH-Probe", Role: model.RoleProbe, RegionCode: "CN", RegionName: "中国",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Target-HK", Host: "203.218.1.1", TCPPort: 443, EnableTCP: true, EnableTrace: true, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateServer: %v", err)
	}

	makeHops := func(midIP string) []model.RouteHop {
		hops := make([]model.RouteHop, 0, 12)
		for i := 1; i <= 11; i++ {
			hops = append(hops, model.RouteHop{
				TTL: i, IP: midIP, RTTMs: float64(i * 4), CountryCode: "CN", CountryName: "中国",
				City: "上海市", ASN: 4809, Org: "China Telecom CN2", CarrierTag: "电信 CN2 GIA",
			})
		}
		hops = append(hops, model.RouteHop{
			TTL: 12, IP: "203.218.1.1", RTTMs: 32.5, CountryCode: "HK", CountryName: "香港",
			City: "香港", ASN: 4760, Org: "HKT Limited", CarrierTag: "HKT",
		})
		return hops
	}

	baseTs := time.Now().UTC().Unix() - 3600
	// Insert 20 consecutive unchanged traces + 1 changed trace.
	for i := 0; i < 20; i++ {
		err := st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
			ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: baseTs + int64(i*60),
			ResolvedIP: "203.218.1.1", EntryCountry: "HK", EntryCountryName: "香港", EntryCity: "香港",
			EntryASN: 4760, EntryOrg: "HKT Limited", PrimaryCarrier: "电信 CN2 GIA",
			CountryPath: []string{"CN", "HK"}, CarrierTags: []string{"电信 CN2 GIA", "HKT"},
			PathSignature: "CN>HK|电信 CN2 GIA", HopCount: 12, Hops: makeHops("59.43.10.1"),
		})
		if err != nil {
			t.Fatalf("InsertTracerouteSnapshot #%d: %v", i, err)
		}
	}
	// Trace #21 changes route signature (detour via US).
	if err := st.InsertTracerouteSnapshot(ctx, model.TracerouteSnapshot{
		ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: baseTs + 20*60,
		ResolvedIP: "203.218.1.1", EntryCountry: "HK", EntryCountryName: "香港", EntryCity: "香港",
		EntryASN: 4760, EntryOrg: "HKT Limited", PrimaryCarrier: "电信 163",
		CountryPath: []string{"CN", "US", "HK"}, CarrierTags: []string{"电信 163", "Cloudflare"},
		IsDetour: true, DetourReason: "经北美绕行", PathSignature: "CN>US>HK|电信 163",
		HopCount: 12, Hops: makeHops("202.97.1.1"),
	}); err != nil {
		t.Fatalf("InsertTracerouteSnapshot #21: %v", err)
	}

	// Verify DB storage slimming: rows #2..#20 must have hops_json == "[]", while #1 and #21 retain full JSON.
	rows, err := st.readDB.QueryContext(ctx, `SELECT id, LENGTH(hops_json), hops_json FROM traceroute_snapshots ORDER BY id ASC`)
	if err != nil {
		t.Fatalf("query hops_json lengths: %v", err)
	}
	defer rows.Close()
	slimCount := 0
	fullCount := 0
	idx := 0
	for rows.Next() {
		var id, length int
		var raw string
		if err := rows.Scan(&id, &length, &raw); err != nil {
			t.Fatal(err)
		}
		if idx == 0 || idx == 20 {
			if length < 500 {
				t.Fatalf("trace #%d expected full hops_json, got len=%d", idx+1, length)
			}
			fullCount++
		} else {
			if raw != "[]" {
				t.Fatalf("unchanged trace #%d expected slim hops_json='[]', got len=%d", idx+1, length)
			}
			slimCount++
		}
		idx++
	}
	if fullCount != 2 || slimCount != 19 {
		t.Fatalf("expected 2 full + 19 slim traces, got full=%d slim=%d", fullCount, slimCount)
	}

	// Latest traceroute ALWAYS carries full hops.
	latest, err := st.GetLatestTraceroute(ctx, srv.ID, probe.ID)
	if err != nil || len(latest.Hops) != 12 || !latest.IsDetour {
		t.Fatalf("expected latest trace with 12 hops & IsDetour=true, got %+v err=%v", latest, err)
	}

	// Stability report MUST still count all 21 checks, 1 route change, and 1 detour accurately.
	if err := st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: srv.ID, ProbeNodeID: probe.ID, TsUnix: baseTs + 20*60, EffectiveMs: 32.5, Reachable: true,
	}); err != nil {
		t.Fatal(err)
	}
	rep, err := st.BuildStabilityReport(ctx, probe.ID, "24h")
	if err != nil {
		t.Fatalf("BuildStabilityReport: %v", err)
	}
	if len(rep.Servers) != 1 || rep.Servers[0].RouteCheckCount != 21 || rep.Servers[0].RouteChangeCount != 1 || rep.Servers[0].DetourCount != 1 {
		t.Fatalf("unexpected route stats after slimming: %+v", rep.Servers)
	}

	// Chunked ReenrichTracerouteSnapshots keeps slim rows slim and updates latest_traceroutes.
	res := &stubGeoResolver{
		records: map[string]model.GeoInfo{
			"59.43.10.1":  {IP: "59.43.10.1", CountryCode: "CN", CountryName: "中国", City: "上海市", ASN: 4809, Org: "CN2", CarrierTag: "电信 CN2 GIA"},
			"202.97.1.1":  {IP: "202.97.1.1", CountryCode: "CN", CountryName: "中国", City: "广州市", ASN: 4134, Org: "163", CarrierTag: "电信 163"},
			"203.218.1.1": {IP: "203.218.1.1", CountryCode: "HK", CountryName: "香港", City: "九龙", ASN: 4760, Org: "HKT Limited", CarrierTag: "HKT"},
		},
	}
	updated, err := st.ReenrichTracerouteSnapshots(ctx, res, map[string]string{probe.ID: "CN"})
	if err != nil || updated != 21 {
		t.Fatalf("ReenrichTracerouteSnapshots: updated=%d err=%v", updated, err)
	}
	latestAfter, err := st.GetLatestTraceroute(ctx, srv.ID, probe.ID)
	if err != nil || latestAfter.EntryCity != "九龙" || len(latestAfter.Hops) != 12 {
		t.Fatalf("expected latest_traceroutes updated with EntryCity=九龙 and 12 hops, got %+v err=%v", latestAfter, err)
	}
}

func TestHostMetricMicroBatchAndHeartbeatThrottling(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	agent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "SG-Agent", Role: model.RoleAgent, RegionCode: "SG", RegionName: "新加坡",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	nowUnix := time.Now().UTC().Unix()
	// Mark online synchronously with an old DB timestamp (50s ago).
	if err := st.UpdateNodeHeartbeat(ctx, agent.ID, model.NodeStatusOnline, "1.0.17", "1.2.3.4", nil, nil, nowUnix-50); err != nil {
		t.Fatalf("UpdateNodeHeartbeat: %v", err)
	}

	// Record a routine online heartbeat via throttled path (recent timestamp = nowUnix).
	if err := st.RecordNodeHeartbeat(ctx, agent.ID, model.NodeStatusOnline, "", "", nil, nil, nowUnix); err != nil {
		t.Fatalf("RecordNodeHeartbeat: %v", err)
	}

	// MarkStaleNodesOffline with cutoff = nowUnix - 35 MUST NOT mark this active node offline!
	stale, err := st.MarkStaleNodesOffline(ctx, nowUnix-35)
	if err != nil {
		t.Fatalf("MarkStaleNodesOffline: %v", err)
	}
	if len(stale) != 0 {
		t.Fatalf("expected 0 stale nodes for active throttled heartbeat, got %+v", stale)
	}

	// Disconnect node immediately after a routine heartbeat -> flush must NEVER flip it back online.
	_ = st.RecordNodeHeartbeat(ctx, agent.ID, model.NodeStatusOnline, "", "", nil, nil, nowUnix+1)
	if err := st.UpdateNodeHeartbeat(ctx, agent.ID, model.NodeStatusOffline, "", "", nil, nil, nowUnix+1); err != nil {
		t.Fatalf("UpdateNodeHeartbeat offline: %v", err)
	}
	st.FlushPendingWrites(ctx)
	gotNode, err := st.GetNode(ctx, agent.ID)
	if err != nil || gotNode.Status != model.NodeStatusOffline {
		t.Fatalf("expected node to remain offline after flush, got %+v err=%v", gotNode, err)
	}

	// Enqueue buffered host metrics: immediately readable via GetLatestHostMetric & ListNodes before timer fires!
	for i := 0; i < 5; i++ {
		if err := st.EnqueueHostMetric(ctx, model.HostMetric{
			NodeID: agent.ID, TsUnix: nowUnix - 20 + int64(i*5),
			CPUPct: float64(20 + i*10), MemUsed: uint64(1024 * (i + 1)), MemTotal: 8192,
		}); err != nil {
			t.Fatalf("EnqueueHostMetric #%d: %v", i, err)
		}
	}
	latest, err := st.GetLatestHostMetric(ctx, agent.ID)
	if err != nil || latest == nil || latest.CPUPct != 60.0 {
		t.Fatalf("expected immediate overlay latest CPU=60.0, got %+v err=%v", latest, err)
	}

	// ListHostMetricHistory flushes pending items for this node automatically.
	hist, err := st.ListHostMetricHistory(ctx, agent.ID, nowUnix-60, nowUnix+10, 60)
	if err != nil || len(hist) != 5 {
		t.Fatalf("expected 5 flushed host metrics in history, got len=%d err=%v", len(hist), err)
	}

	// Test SQL-side bucket aggregation over a wide 24h range with 600 raw rows (downsampled to <= 120 points).
	wideBatch := make([]model.HostMetric, 0, 600)
	for i := 0; i < 600; i++ {
		wideBatch = append(wideBatch, model.HostMetric{
			NodeID: agent.ID, TsUnix: nowUnix - 86400 + int64(i*140),
			CPUPct: 35.0 + float64(i%10), MemUsed: 2048, MemTotal: 8192,
			NetRxBps: 50000, NetTxBps: 25000,
		})
	}
	if err := st.InsertHostMetricsBatch(ctx, wideBatch); err != nil {
		t.Fatalf("InsertHostMetricsBatch wide: %v", err)
	}
	bucketed, err := st.ListHostMetricHistory(ctx, agent.ID, nowUnix-86400, nowUnix+10, 120)
	if err != nil {
		t.Fatalf("ListHostMetricHistory wide: %v", err)
	}
	if len(bucketed) == 0 || len(bucketed) > 125 {
		t.Fatalf("expected SQL-bucketed history <=125 points, got %d", len(bucketed))
	}
}

func TestCompactAndCheckpointAndDBStatsHealth(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	srv, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Compact-Target", Host: "1.1.1.1", TCPPort: 443, EnableTCP: true, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	nowUnix := time.Now().UTC().Unix()
	batch := make([]model.ProbeSample, 0, 3000)
	for i := 0; i < 3000; i++ {
		batch = append(batch, model.ProbeSample{
			ServerID: srv.ID, ProbeNodeID: model.DefaultCenterNodeID,
			TsUnix: nowUnix - 100*3600 + int64(i*10), EffectiveMs: 25.0, Reachable: true,
			ErrorMsg: "padding-payload-to-allocate-multiple-sqlite-pages",
		})
	}
	if _, _, err := st.IngestProbeBatch(ctx, model.DefaultCenterNodeID, "compact-seed", batch, nil); err != nil {
		t.Fatal(err)
	}

	statsBefore, err := st.GetDBStats(ctx)
	if err != nil {
		t.Fatalf("GetDBStats before: %v", err)
	}
	if statsBefore.PageSize <= 0 || statsBefore.PageCount <= 0 || statsBefore.MainSizeBytes <= 0 || statsBefore.JournalMode != "wal" {
		t.Fatalf("unexpected DBStats health fields: %+v", statsBefore)
	}

	// Delete raw rows via ClearHistoricalData or direct SQL to generate free pages, then test CompactAndCheckpoint.
	if _, err := st.writeDB.ExecContext(ctx, `DELETE FROM probe_samples`); err != nil {
		t.Fatal(err)
	}

	if _, err := st.CompactAndCheckpoint(ctx, "bogus"); !errors.Is(err, ErrInvalidCompactMode) {
		t.Fatalf("expected ErrInvalidCompactMode, got %v", err)
	}

	resInc, err := st.CompactAndCheckpoint(ctx, "incremental")
	if err != nil {
		t.Fatalf("CompactAndCheckpoint(incremental): %v", err)
	}
	if resInc.Mode != "incremental" || resInc.AfterWALBytes != 0 || resInc.DBStats.FreelistCount != 0 {
		t.Fatalf("unexpected incremental compact result: %+v", resInc)
	}

	resFull, err := st.CompactAndCheckpoint(ctx, "full")
	if err != nil {
		t.Fatalf("CompactAndCheckpoint(full): %v", err)
	}
	if resFull.Mode != "full" || resFull.AfterWALBytes != 0 {
		t.Fatalf("unexpected full compact result: %+v", resFull)
	}
}

// seedPerfBenchmarkStore seeds a realistic medium-scale 7x24 database for reproducible benchmarks:
// numServers x numProbes x samplesPerPair raw samples + rolled-up 5m/1h tiers + traces + host metrics.
func seedPerfBenchmarkStore(b *testing.B, numServers, numProbes, samplesPerPair int) (*Store, []string, []string, int64) {
	b.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(b.TempDir(), "bench.db")
	st, err := Open(dbPath)
	if err != nil {
		b.Fatalf("Open bench store: %v", err)
	}
	b.Cleanup(func() { _ = st.Close() })

	probeIDs := make([]string, 0, numProbes)
	probeIDs = append(probeIDs, model.DefaultCenterNodeID)
	for i := 1; i < numProbes; i++ {
		n, _, err := st.CreateNode(ctx, model.MonitorNode{
			Name: fmt.Sprintf("Probe-%02d", i), Role: model.RoleBoth,
			RegionCode: "HK", RegionName: "香港", Latitude: 22.3, Longitude: 114.1,
		})
		if err != nil {
			b.Fatal(err)
		}
		probeIDs = append(probeIDs, n.ID)
	}

	serverIDs := make([]string, 0, numServers)
	for i := 0; i < numServers; i++ {
		srv, err := st.CreateServer(ctx, model.ServerTarget{
			Name: fmt.Sprintf("Target-%03d", i), GroupName: fmt.Sprintf("G%d", i%4),
			Host: fmt.Sprintf("10.10.%d.%d", i/250, i%250+1), TCPPort: 443,
			EnableTCP: true, EnableICMP: true, EnableTrace: true, Enabled: true,
		})
		if err != nil {
			b.Fatal(err)
		}
		serverIDs = append(serverIDs, srv.ID)
	}

	now := time.Now().UTC().Truncate(time.Minute)
	nowUnix := now.Unix()
	startUnix := nowUnix - int64(samplesPerPair*15)

	hops := make([]model.RouteHop, 0, 10)
	for h := 1; h <= 10; h++ {
		hops = append(hops, model.RouteHop{
			TTL: h, IP: fmt.Sprintf("59.43.1.%d", h), RTTMs: float64(h * 3),
			CountryCode: "CN", CountryName: "中国", ASN: 4809, Org: "China Telecom CN2",
		})
	}

	for pIdx, pID := range probeIDs {
		batchSamples := make([]model.ProbeSample, 0, 2000)
		batchTraces := make([]model.TracerouteSnapshot, 0, numServers*4)
		batchNum := 0
		for sIdx, sID := range serverIDs {
			for k := 0; k < samplesPerPair; k++ {
				ts := startUnix + int64(k*15)
				reach := (k+sIdx)%50 != 0
				lat := 22.0 + float64((k+sIdx+pIdx)%40)
				loss := 0.0
				if !reach {
					lat = 0
					loss = 100
				}
				batchSamples = append(batchSamples, model.ProbeSample{
					ServerID: sID, ProbeNodeID: pID, TsUnix: ts, ResolvedIP: "1.1.1.1",
					EffectiveMs: lat, EffectiveJitterMs: 1.5, EffectiveLossPct: loss, Reachable: reach,
				})
				if len(batchSamples) >= 2000 {
					batchNum++
					if _, _, err := st.IngestProbeBatch(ctx, pID, fmt.Sprintf("seed-%d-%d", pIdx, batchNum), batchSamples, nil); err != nil {
						b.Fatal(err)
					}
					batchSamples = batchSamples[:0]
				}
			}
			for tIdx := 0; tIdx < 4; tIdx++ {
				batchTraces = append(batchTraces, model.TracerouteSnapshot{
					ServerID: sID, ProbeNodeID: pID, TsUnix: startUnix + int64(tIdx*900),
					ResolvedIP: "1.1.1.1", EntryCountry: "HK", EntryCountryName: "香港",
					PrimaryCarrier: "电信 CN2 GIA", CountryPath: []string{"CN", "HK"},
					PathSignature: "CN>HK|电信 CN2 GIA", HopCount: 10, Hops: hops,
				})
			}
		}
		if len(batchSamples) > 0 || len(batchTraces) > 0 {
			batchNum++
			if _, _, err := st.IngestProbeBatch(ctx, pID, fmt.Sprintf("seed-%d-%d", pIdx, batchNum), batchSamples, batchTraces); err != nil {
				b.Fatal(err)
			}
		}
	}

	// Seed 10,000 host metrics across remote agents.
	if len(probeIDs) > 1 {
		hmBatch := make([]model.HostMetric, 0, 2000)
		for _, pID := range probeIDs[1:] {
			for k := 0; k < 2500; k++ {
				hmBatch = append(hmBatch, model.HostMetric{
					NodeID: pID, TsUnix: nowUnix - 2500*5 + int64(k*5),
					CPUPct: 25.0 + float64(k%30), MemUsed: 2 << 30, MemTotal: 8 << 30,
					NetRxBps: 100000, NetTxBps: 80000,
				})
				if len(hmBatch) >= 2000 {
					if err := st.InsertHostMetricsBatch(ctx, hmBatch); err != nil {
						b.Fatal(err)
					}
					hmBatch = hmBatch[:0]
				}
			}
		}
		if len(hmBatch) > 0 {
			if err := st.InsertHostMetricsBatch(ctx, hmBatch); err != nil {
				b.Fatal(err)
			}
		}
	}

	// Run initial rollup so 5m/1h tiers and watermark are populated.
	if err := st.RunDownsampleAndPrune(ctx, now, model.DefaultSystemSettings()); err != nil {
		b.Fatalf("initial RunDownsampleAndPrune: %v", err)
	}
	return st, serverIDs, probeIDs, nowUnix
}

func BenchmarkRunDownsampleAndPruneIncremental(b *testing.B) {
	st, serverIDs, probeIDs, nowUnix := seedPerfBenchmarkStore(b, 50, 5, 400) // 100,000 raw samples
	ctx := context.Background()
	settings := model.DefaultSystemSettings()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		// Simulate 1 fresh round arriving across 50 servers before next maintenance pass.
		ts := nowUnix + int64((i+1)*15)
		delta := make([]model.ProbeSample, 0, len(serverIDs))
		for _, sID := range serverIDs {
			delta = append(delta, model.ProbeSample{
				ServerID: sID, ProbeNodeID: probeIDs[0], TsUnix: ts, EffectiveMs: 25.0, Reachable: true,
			})
		}
		if _, _, err := st.IngestProbeBatch(ctx, probeIDs[0], fmt.Sprintf("inc-%d", i), delta, nil); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()

		if err := st.RunDownsampleAndPrune(ctx, time.Unix(ts, 0).UTC(), settings); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkListAggregatedServers(b *testing.B) {
	st, _, _, _ := seedPerfBenchmarkStore(b, 50, 5, 400) // 100,000 raw samples
	ctx := context.Background()

	// Warm caches once to mirror steady-state 7x24 dashboard traffic.
	if _, err := st.ListAggregatedServers(ctx, "all"); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		views, err := st.ListAggregatedServers(ctx, "all")
		if err != nil || len(views) != 50 {
			b.Fatalf("ListAggregatedServers failed: len=%d err=%v", len(views), err)
		}
	}
}

func BenchmarkBuildStabilityReport24h(b *testing.B) {
	st, _, _, _ := seedPerfBenchmarkStore(b, 50, 5, 400) // 100,000 raw samples
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep, err := st.BuildStabilityReport(ctx, "all", "24h")
		if err != nil || rep.ServerCount != 50 {
			b.Fatalf("BuildStabilityReport 24h failed: count=%d err=%v", rep.ServerCount, err)
		}
	}
}

func BenchmarkBuildStabilityReport30d(b *testing.B) {
	st, _, _, _ := seedPerfBenchmarkStore(b, 50, 5, 400)
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep, err := st.BuildStabilityReport(ctx, "all", "30d")
		if err != nil || rep.ServerCount != 50 {
			b.Fatalf("BuildStabilityReport 30d failed: count=%d err=%v", rep.ServerCount, err)
		}
	}
}

func BenchmarkListHostMetricHistory(b *testing.B) {
	st, _, probeIDs, nowUnix := seedPerfBenchmarkStore(b, 20, 5, 100)
	ctx := context.Background()
	targetAgent := probeIDs[1]

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pts, err := st.ListHostMetricHistory(ctx, targetAgent, nowUnix-24*3600, nowUnix, 180)
		if err != nil || len(pts) == 0 {
			b.Fatalf("ListHostMetricHistory failed: len=%d err=%v", len(pts), err)
		}
	}
}

func BenchmarkIngestProbeBatch(b *testing.B) {
	st, serverIDs, probeIDs, nowUnix := seedPerfBenchmarkStore(b, 50, 2, 100)
	ctx := context.Background()

	hops := []model.RouteHop{
		{TTL: 1, IP: "59.43.1.1", RTTMs: 3.2, CountryCode: "CN", ASN: 4809},
		{TTL: 2, IP: "1.1.1.1", RTTMs: 22.1, CountryCode: "HK", ASN: 13335},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ts := nowUnix + int64((i+1)*15)
		samples := make([]model.ProbeSample, 0, len(serverIDs))
		traces := make([]model.TracerouteSnapshot, 0, len(serverIDs))
		for _, sID := range serverIDs {
			samples = append(samples, model.ProbeSample{
				ServerID: sID, ProbeNodeID: probeIDs[0], TsUnix: ts, ResolvedIP: "1.1.1.1",
				EffectiveMs: 24.5, EffectiveJitterMs: 1.1, Reachable: true,
			})
			traces = append(traces, model.TracerouteSnapshot{
				ServerID: sID, ProbeNodeID: probeIDs[0], TsUnix: ts, ResolvedIP: "1.1.1.1",
				EntryCountry: "HK", PrimaryCarrier: "电信 CN2 GIA", PathSignature: "CN>HK|电信 CN2 GIA",
				HopCount: 10, Hops: hops,
			})
		}
		if _, _, err := st.IngestProbeBatch(ctx, probeIDs[0], fmt.Sprintf("bench-batch-%d", i), samples, traces); err != nil {
			b.Fatal(err)
		}
	}
}
