package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
)

// ErrInvalidHistoryScope is returned when ClearHistoricalData receives an unsupported scope.
var ErrInvalidHistoryScope = errors.New("invalid historical data scope")

// ParseRangeDuration parses dashboard/report range strings ("1h","6h","24h","48h","7d","14d","30d","90d").
func ParseRangeDuration(rangeStr string) (time.Duration, string) {
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "1h":
		return time.Hour, "1h"
	case "6h":
		return 6 * time.Hour, "6h"
	case "12h":
		return 12 * time.Hour, "12h"
	case "24h", "1d":
		return 24 * time.Hour, "24h"
	case "48h", "2d":
		return 48 * time.Hour, "48h"
	case "7d":
		return 7 * 24 * time.Hour, "7d"
	case "14d":
		return 14 * 24 * time.Hour, "14d"
	case "30d":
		return 30 * 24 * time.Hour, "30d"
	case "90d":
		return 90 * 24 * time.Hour, "90d"
	default:
		return 24 * time.Hour, "24h"
	}
}

// IngestProbeBatch idempotently records a batch of samples and traceroute snapshots using batchID dedup.
// Returns (inserted=false, duplicate=true, nil) when batchID was already ingested earlier.
func (s *Store) IngestProbeBatch(
	ctx context.Context,
	nodeID, batchID string,
	samples []model.ProbeSample,
	traces []model.TracerouteSnapshot,
) (inserted bool, duplicate bool, err error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, false, err
	}
	defer func() { _ = tx.Rollback() }()

	nowUnix := time.Now().UTC().Unix()
	batchID = strings.TrimSpace(batchID)
	if batchID != "" {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM ingested_batches WHERE batch_id = ?`, batchID).Scan(&exists); err != nil {
			return false, false, fmt.Errorf("check ingested batch %s: %w", batchID, err)
		}
		if exists > 0 {
			return false, true, nil
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO ingested_batches (batch_id, probe_node_id, ingested_unix) VALUES (?, ?, ?)`,
			batchID, nodeID, nowUnix,
		); err != nil {
			return false, false, fmt.Errorf("record ingested batch %s: %w", batchID, err)
		}
	}

	// Build valid server set so replayed batches referencing deleted servers do not fail FK checks.
	validServers := make(map[string]struct{})
	srvRows, err := tx.QueryContext(ctx, `SELECT id FROM servers`)
	if err != nil {
		return false, false, fmt.Errorf("load valid server ids: %w", err)
	}
	for srvRows.Next() {
		var id string
		if scanErr := srvRows.Scan(&id); scanErr == nil {
			validServers[id] = struct{}{}
		}
	}
	srvRows.Close()

	sampleStmt, err := tx.PrepareContext(ctx, `
INSERT INTO probe_samples (
	server_id, probe_node_id, ts_unix, resolved_ip, dns_ms,
	tcp_min_ms, tcp_avg_ms, tcp_max_ms, tcp_jitter_ms, tcp_fail_pct,
	icmp_min_ms, icmp_avg_ms, icmp_max_ms, icmp_jitter_ms, icmp_loss_pct,
	http_status, http_ms, effective_ms, effective_jitter_ms, effective_loss_pct,
	reachable, error_msg
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return false, false, fmt.Errorf("prepare probe_samples insert: %w", err)
	}
	defer sampleStmt.Close()

	for _, sample := range samples {
		if _, ok := validServers[sample.ServerID]; !ok {
			continue
		}
		pNode := sample.ProbeNodeID
		if pNode == "" {
			pNode = nodeID
		}
		ts := sample.TsUnix
		if ts <= 0 {
			ts = nowUnix
		}
		if _, err := sampleStmt.ExecContext(ctx,
			sample.ServerID, pNode, ts, sample.ResolvedIP, sample.DNSMs,
			sample.TCPMinMs, sample.TCPAvgMs, sample.TCPMaxMs, sample.TCPJitterMs, sample.TCPFailPct,
			sample.ICMPMinMs, sample.ICMPAvgMs, sample.ICMPMaxMs, sample.ICMPJitterMs, sample.ICMPLossPct,
			sample.HTTPStatus, sample.HTTPMs, sample.EffectiveMs, sample.EffectiveJitterMs, sample.EffectiveLossPct,
			boolToInt(sample.Reachable), sample.ErrorMsg,
		); err != nil {
			return false, false, fmt.Errorf("insert probe sample (%s/%s): %w", sample.ServerID, pNode, err)
		}
	}

	traceStmt, err := tx.PrepareContext(ctx, `
INSERT INTO traceroute_snapshots (
	server_id, probe_node_id, ts_unix, resolved_ip,
	entry_country, entry_country_name, entry_city, entry_asn, entry_org,
	hop_count, hops_json, country_path_json, carrier_tags_json,
	primary_carrier, is_detour, detour_reason, path_signature
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return false, false, fmt.Errorf("prepare traceroute insert: %w", err)
	}
	defer traceStmt.Close()

	for _, tr := range traces {
		if _, ok := validServers[tr.ServerID]; !ok {
			continue
		}
		pNode := tr.ProbeNodeID
		if pNode == "" {
			pNode = nodeID
		}
		ts := tr.TsUnix
		if ts <= 0 {
			ts = nowUnix
		}
		hopCount := tr.HopCount
		if hopCount == 0 && len(tr.Hops) > 0 {
			hopCount = len(tr.Hops)
		}
		if _, err := traceStmt.ExecContext(ctx,
			tr.ServerID, pNode, ts, tr.ResolvedIP,
			tr.EntryCountry, tr.EntryCountryName, tr.EntryCity, tr.EntryASN, tr.EntryOrg,
			hopCount,
			marshalJSONOrDefault(tr.Hops, "[]"),
			marshalJSONOrDefault(tr.CountryPath, "[]"),
			marshalJSONOrDefault(tr.CarrierTags, "[]"),
			tr.PrimaryCarrier, boolToInt(tr.IsDetour), tr.DetourReason, tr.PathSignature,
		); err != nil {
			return false, false, fmt.Errorf("insert traceroute (%s/%s): %w", tr.ServerID, pNode, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, false, err
	}
	return true, false, nil
}

// InsertProbeSample inserts a single probe sample directly (e.g. from local Center probing).
func (s *Store) InsertProbeSample(ctx context.Context, sample model.ProbeSample) error {
	_, _, err := s.IngestProbeBatch(ctx, sample.ProbeNodeID, "", []model.ProbeSample{sample}, nil)
	return err
}

// InsertTracerouteSnapshot inserts a single traceroute snapshot directly.
func (s *Store) InsertTracerouteSnapshot(ctx context.Context, snap model.TracerouteSnapshot) error {
	_, _, err := s.IngestProbeBatch(ctx, snap.ProbeNodeID, "", nil, []model.TracerouteSnapshot{snap})
	return err
}

// GetLatestTraceroute returns the newest traceroute snapshot for (serverID, probeNodeID).
func (s *Store) GetLatestTraceroute(ctx context.Context, serverID, probeNodeID string) (*model.TracerouteSnapshot, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, server_id, probe_node_id, ts_unix, resolved_ip,
       entry_country, entry_country_name, entry_city, entry_asn, entry_org,
       hop_count, hops_json, country_path_json, carrier_tags_json,
       primary_carrier, is_detour, detour_reason, path_signature
FROM traceroute_snapshots
WHERE server_id = ? AND probe_node_id = ?
ORDER BY ts_unix DESC, id DESC
LIMIT 1`, serverID, probeNodeID)

	snap, err := scanTracerouteSnapshotWithCity(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get latest traceroute: %w", err)
	}
	return &snap, nil
}

// InsertHostMetric records a single Agent host telemetry snapshot.
func (s *Store) InsertHostMetric(ctx context.Context, m model.HostMetric) error {
	if m.NodeID == "" {
		return errors.New("host metric nodeId is required")
	}
	if m.TsUnix <= 0 {
		m.TsUnix = time.Now().UTC().Unix()
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err := s.writeDB.ExecContext(ctx, `
INSERT INTO host_metrics (
	node_id, ts_unix, cpu_pct, load_1, load_5, load_15,
	mem_used, mem_total, swap_used, swap_total,
	disk_used, disk_total, net_rx_bps, net_tx_bps,
	net_rx_total, net_tx_total, tcp_conns, uptime_sec
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.NodeID, m.TsUnix, m.CPUPct, m.Load1, m.Load5, m.Load15,
		int64(m.MemUsed), int64(m.MemTotal), int64(m.SwapUsed), int64(m.SwapTotal),
		int64(m.DiskUsed), int64(m.DiskTotal), int64(m.NetRxBps), int64(m.NetTxBps),
		int64(m.NetRxTotal), int64(m.NetTxTotal), m.TCPConns, int64(m.UptimeSec),
	)
	if err != nil {
		return fmt.Errorf("insert host metric (%s): %w", m.NodeID, err)
	}
	return nil
}

// GetLatestHostMetric returns the most recent HostMetric for nodeID, or nil if none exists.
func (s *Store) GetLatestHostMetric(ctx context.Context, nodeID string) (*model.HostMetric, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, node_id, ts_unix, cpu_pct, load_1, load_5, load_15,
       mem_used, mem_total, swap_used, swap_total,
       disk_used, disk_total, net_rx_bps, net_tx_bps,
       net_rx_total, net_tx_total, tcp_conns, uptime_sec
FROM host_metrics
WHERE node_id = ?
ORDER BY ts_unix DESC, id DESC
LIMIT 1`, nodeID)

	m, err := scanHostMetric(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest host metric (%s): %w", nodeID, err)
	}
	return &m, nil
}

func (s *Store) loadLatestHostMetricsMap(ctx context.Context) (map[string]model.HostMetric, error) {
	rows, err := s.readDB.QueryContext(ctx, `
SELECT h.id, h.node_id, h.ts_unix, h.cpu_pct, h.load_1, h.load_5, h.load_15,
       h.mem_used, h.mem_total, h.swap_used, h.swap_total,
       h.disk_used, h.disk_total, h.net_rx_bps, h.net_tx_bps,
       h.net_rx_total, h.net_tx_total, h.tcp_conns, h.uptime_sec
FROM host_metrics h
INNER JOIN (
	SELECT node_id, MAX(id) AS max_id
	FROM host_metrics
	GROUP BY node_id
) latest ON h.id = latest.max_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]model.HostMetric)
	for rows.Next() {
		m, scanErr := scanHostMetric(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		res[m.NodeID] = m
	}
	return res, rows.Err()
}

// ListHostMetricHistory returns time-ordered host metrics for nodeID, adaptively downsampled to <= maxPoints.
func (s *Store) ListHostMetricHistory(ctx context.Context, nodeID string, fromUnix, toUnix int64, maxPoints int) ([]model.HostMetric, error) {
	if maxPoints <= 0 {
		maxPoints = 180
	}
	rows, err := s.readDB.QueryContext(ctx, `
SELECT id, node_id, ts_unix, cpu_pct, load_1, load_5, load_15,
       mem_used, mem_total, swap_used, swap_total,
       disk_used, disk_total, net_rx_bps, net_tx_bps,
       net_rx_total, net_tx_total, tcp_conns, uptime_sec
FROM host_metrics
WHERE node_id = ? AND ts_unix >= ? AND ts_unix <= ?
ORDER BY ts_unix ASC, id ASC`, nodeID, fromUnix, toUnix)
	if err != nil {
		return nil, fmt.Errorf("list host metric history (%s): %w", nodeID, err)
	}
	defer rows.Close()

	all := make([]model.HostMetric, 0)
	for rows.Next() {
		m, scanErr := scanHostMetric(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		all = append(all, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(all) <= maxPoints {
		return all, nil
	}

	step := float64(len(all)-1) / float64(maxPoints-1)
	sampled := make([]model.HostMetric, 0, maxPoints)
	for i := 0; i < maxPoints; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(all) {
			idx = len(all) - 1
		}
		sampled = append(sampled, all[idx])
	}
	return sampled, nil
}

type rollupKey struct {
	serverID    string
	probeNodeID string
	bucketUnix  int64
}

type rawRollupAccum struct {
	sampleCount int
	okCount     int
	latencies   []float64
	sumMs       float64
	maxMs       float64
	sumJitter   float64
	sumLoss     float64
}

type rollupRow struct {
	serverID    string
	probeNodeID string
	bucketUnix  int64
	sampleCount int
	okCount     int
	avgMs       float64
	p95Ms       float64
	maxMs       float64
	avgJitter   float64
	avgLoss     float64
}

const (
	downsampleScanBatchSize = 50000
	pruneBatchSize          = 3000
	pruneMaxChunksPerTable  = 64
)

type timeRangeSeg struct {
	start int64
	end   int64
}

func coalesceBucketRanges(buckets []int64, step int64) []timeRangeSeg {
	if len(buckets) == 0 {
		return nil
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i] < buckets[j] })
	segs := make([]timeRangeSeg, 0, 4)
	curStart := buckets[0]
	curEnd := buckets[0] + step - 1
	for i := 1; i < len(buckets); i++ {
		b := buckets[i]
		if b <= curEnd+1 {
			if b+step-1 > curEnd {
				curEnd = b + step - 1
			}
		} else {
			segs = append(segs, timeRangeSeg{start: curStart, end: curEnd})
			curStart = b
			curEnd = b + step - 1
		}
	}
	segs = append(segs, timeRangeSeg{start: curStart, end: curEnd})
	return segs
}

// RunDownsampleAndPrune incrementally rolls newly arrived probe_samples -> probe_rollup_5m -> probe_rollup_1h
// using a durable sample_id watermark (so late-arriving historical replay batches are never missed),
// prunes expired records in small lock-yielding batches, and performs adaptive space reclamation and WAL maintenance.
func (s *Store) RunDownsampleAndPrune(ctx context.Context, now time.Time, settings model.SystemSettings) error {
	settings = settings.Normalize()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUnix := now.UTC().Unix()

	// Phase A (read-only on readDB, no writeMu held): discover dirty 5m buckets from newly arrived samples.
	lastSampleID, err := s.getMaintenanceInt(ctx, maintKeyLastRolledSampleID)
	if err != nil {
		return err
	}

	dirty5m := make(map[rollupKey]struct{})
	dirty5mByPair := make(map[samplePairKey][]int64)
	dirty1h := make(map[rollupKey]struct{})
	cursorID := lastSampleID

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		scanRows, qErr := s.readDB.QueryContext(ctx, `
SELECT id, server_id, probe_node_id, ts_unix
FROM probe_samples
WHERE id > ?
ORDER BY id ASC
LIMIT ?`, cursorID, downsampleScanBatchSize)
		if qErr != nil {
			return fmt.Errorf("scan new probe_samples for incremental rollup: %w", qErr)
		}
		batchCount := 0
		for scanRows.Next() {
			var id, ts int64
			var srvID, probeID string
			if sErr := scanRows.Scan(&id, &srvID, &probeID, &ts); sErr != nil {
				scanRows.Close()
				return sErr
			}
			batchCount++
			if id > cursorID {
				cursorID = id
			}
			b5 := (ts / 300) * 300
			k5 := rollupKey{serverID: srvID, probeNodeID: probeID, bucketUnix: b5}
			if _, exists := dirty5m[k5]; !exists {
				dirty5m[k5] = struct{}{}
				pk := samplePairKey{serverID: srvID, probeNodeID: probeID}
				dirty5mByPair[pk] = append(dirty5mByPair[pk], b5)
			}
			k1h := rollupKey{serverID: srvID, probeNodeID: probeID, bucketUnix: (b5 / 3600) * 3600}
			dirty1h[k1h] = struct{}{}
		}
		if rErr := scanRows.Err(); rErr != nil {
			scanRows.Close()
			return rErr
		}
		scanRows.Close()
		if batchCount < downsampleScanBatchSize {
			break
		}
	}

	// Cold-start / post-restore safety: if watermark is 0, also reconcile any pre-existing 5m rollups into 1h.
	if lastSampleID == 0 {
		r5Keys, qErr := s.readDB.QueryContext(ctx, `
SELECT DISTINCT server_id, probe_node_id, (bucket_unix / 3600) * 3600
FROM probe_rollup_5m`)
		if qErr != nil {
			return fmt.Errorf("scan existing 5m rollups for 1h reconciliation: %w", qErr)
		}
		for r5Keys.Next() {
			var srvID, probeID string
			var b1h int64
			if sErr := r5Keys.Scan(&srvID, &probeID, &b1h); sErr != nil {
				r5Keys.Close()
				return sErr
			}
			dirty1h[rollupKey{serverID: srvID, probeNodeID: probeID, bucketUnix: b1h}] = struct{}{}
		}
		if rErr := r5Keys.Err(); rErr != nil {
			r5Keys.Close()
			return rErr
		}
		r5Keys.Close()
	}

	// Re-aggregate ONLY dirty 5m buckets via narrow index range seeks on readDB (outside writeMu).
	buckets5m := make(map[rollupKey]*rawRollupAccum, len(dirty5m))
	for pk, bList := range dirty5mByPair {
		segs := coalesceBucketRanges(bList, 300)
		for _, seg := range segs {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			rawRows, qErr := s.readDB.QueryContext(ctx, `
SELECT ts_unix, effective_ms, effective_jitter_ms, effective_loss_pct, reachable
FROM probe_samples
WHERE server_id = ? AND probe_node_id = ? AND ts_unix >= ? AND ts_unix <= ?`,
				pk.serverID, pk.probeNodeID, seg.start, seg.end,
			)
			if qErr != nil {
				return fmt.Errorf("query dirty 5m raw bucket (%s/%s): %w", pk.serverID, pk.probeNodeID, qErr)
			}
			for rawRows.Next() {
				var ts int64
				var effMs, effJitter, effLoss float64
				var reachable int
				if sErr := rawRows.Scan(&ts, &effMs, &effJitter, &effLoss, &reachable); sErr != nil {
					rawRows.Close()
					return sErr
				}
				k5 := rollupKey{
					serverID:    pk.serverID,
					probeNodeID: pk.probeNodeID,
					bucketUnix:  (ts / 300) * 300,
				}
				if _, want := dirty5m[k5]; !want {
					continue
				}
				acc := buckets5m[k5]
				if acc == nil {
					acc = &rawRollupAccum{}
					buckets5m[k5] = acc
				}
				acc.sampleCount++
				acc.sumLoss += effLoss
				if reachable != 0 {
					acc.okCount++
					if effMs > 0 {
						acc.latencies = append(acc.latencies, effMs)
						acc.sumMs += effMs
						if effMs > acc.maxMs {
							acc.maxMs = effMs
						}
					}
					acc.sumJitter += effJitter
				}
			}
			if rErr := rawRows.Err(); rErr != nil {
				rawRows.Close()
				return rErr
			}
			rawRows.Close()
		}
	}

	// Phase B (short writeMu lock): upsert only dirty 5m buckets, recompute only dirty 1h buckets, advance watermark.
	if len(buckets5m) > 0 || len(dirty1h) > 0 || cursorID > lastSampleID {
		if err := s.commitDirtyRollups(ctx, buckets5m, dirty1h, cursorID, lastSampleID); err != nil {
			return err
		}
	}

	// Phase C: prune expired tiers in bounded lock-yielding chunks.
	rawCutoff := nowUnix - int64(settings.RawRetentionHours)*3600
	rollup5mCutoff := nowUnix - int64(settings.Rollup5mRetentionDays)*86400
	rollup1hCutoff := nowUnix - int64(settings.Rollup1hRetentionDays)*86400
	batchCutoff := nowUnix - 7*86400

	pruneSpecs := []struct {
		name   string
		query  string
		cutoff int64
	}{
		{"probe_samples", `DELETE FROM probe_samples WHERE id IN (SELECT id FROM probe_samples WHERE ts_unix < ? LIMIT ?)`, rawCutoff},
		{"host_metrics", `DELETE FROM host_metrics WHERE id IN (SELECT id FROM host_metrics WHERE ts_unix < ? LIMIT ?)`, rawCutoff},
		{"probe_rollup_5m", `DELETE FROM probe_rollup_5m WHERE rowid IN (SELECT rowid FROM probe_rollup_5m WHERE bucket_unix < ? LIMIT ?)`, rollup5mCutoff},
		{"traceroute_snapshots", `DELETE FROM traceroute_snapshots WHERE id IN (SELECT id FROM traceroute_snapshots WHERE ts_unix < ? LIMIT ?)`, rollup5mCutoff},
		{"probe_rollup_1h", `DELETE FROM probe_rollup_1h WHERE rowid IN (SELECT rowid FROM probe_rollup_1h WHERE bucket_unix < ? LIMIT ?)`, rollup1hCutoff},
		{"alert_events", `DELETE FROM alert_events WHERE id IN (SELECT id FROM alert_events WHERE ts_unix < ? LIMIT ?)`, rollup1hCutoff},
		{"window_reports", `DELETE FROM window_reports WHERE rowid IN (SELECT rowid FROM window_reports WHERE to_unix < ? LIMIT ?)`, rollup1hCutoff},
		{"ingested_batches", `DELETE FROM ingested_batches WHERE rowid IN (SELECT rowid FROM ingested_batches WHERE ingested_unix < ? LIMIT ?)`, batchCutoff},
	}
	for _, spec := range pruneSpecs {
		if err := s.pruneTableChunked(ctx, spec.name, spec.query, spec.cutoff); err != nil {
			return err
		}
	}

	// Phase D: adaptive incremental_vacuum, bounded WAL checkpoint, and periodic PRAGMA optimize.
	lastOptUnix, _ := s.getMaintenanceInt(ctx, maintKeyLastOptimizeUnix)

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var freelist int64
	if err := s.writeDB.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&freelist); err == nil && freelist > 0 {
		pages := freelist / 2
		if pages < 200 {
			pages = freelist
		}
		if pages > 2000 {
			pages = 2000
		}
		_, _ = s.writeDB.ExecContext(ctx, fmt.Sprintf(`PRAGMA incremental_vacuum(%d)`, pages))
	}

	if s.walFileSizeBytes() >= defaultWALTruncateThresholdBytes {
		_, _ = s.writeDB.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	} else {
		_, _ = s.writeDB.ExecContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`)
	}

	if nowUnix-lastOptUnix >= defaultOptimizeIntervalSec {
		_, _ = s.writeDB.ExecContext(ctx, `PRAGMA optimize`)
		_ = setMaintenanceIntExec(ctx, s.writeDB, maintKeyLastOptimizeUnix, nowUnix)
	}

	return nil
}

func (s *Store) commitDirtyRollups(
	ctx context.Context,
	buckets5m map[rollupKey]*rawRollupAccum,
	dirty1h map[rollupKey]struct{},
	newMaxSampleID, prevSampleID int64,
) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin incremental rollup tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if len(buckets5m) > 0 {
		stmt5m, err := tx.PrepareContext(ctx, `
INSERT INTO probe_rollup_5m (
	server_id, probe_node_id, bucket_unix, sample_count, ok_count,
	avg_ms, p95_ms, max_ms, avg_jitter_ms, avg_loss_pct
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(server_id, probe_node_id, bucket_unix) DO UPDATE SET
	sample_count = excluded.sample_count,
	ok_count = excluded.ok_count,
	avg_ms = excluded.avg_ms,
	p95_ms = excluded.p95_ms,
	max_ms = excluded.max_ms,
	avg_jitter_ms = excluded.avg_jitter_ms,
	avg_loss_pct = excluded.avg_loss_pct`)
		if err != nil {
			return fmt.Errorf("prepare 5m rollup upsert: %w", err)
		}
		for key, acc := range buckets5m {
			var avgMs, p95Ms, avgJitter float64
			if len(acc.latencies) > 0 {
				avgMs = acc.sumMs / float64(len(acc.latencies))
				p95Ms = percentileFloat64(acc.latencies, 0.95)
			}
			if acc.okCount > 0 {
				avgJitter = acc.sumJitter / float64(acc.okCount)
			}
			avgLoss := acc.sumLoss / float64(acc.sampleCount)
			if _, err := stmt5m.ExecContext(ctx,
				key.serverID, key.probeNodeID, key.bucketUnix,
				acc.sampleCount, acc.okCount,
				round2(avgMs), round2(p95Ms), round2(acc.maxMs), round2(avgJitter), round2(avgLoss),
			); err != nil {
				stmt5m.Close()
				return fmt.Errorf("upsert 5m rollup: %w", err)
			}
		}
		stmt5m.Close()
	}

	if len(dirty1h) > 0 {
		type hourAccum struct {
			sampleCount int
			okCount     int
			weightedMs  float64
			weightedJit float64
			weightedLos float64
			p95Values   []float64
			maxMs       float64
		}
		dirty1hByPair := make(map[samplePairKey][]int64)
		for k1h := range dirty1h {
			pk := samplePairKey{serverID: k1h.serverID, probeNodeID: k1h.probeNodeID}
			dirty1hByPair[pk] = append(dirty1hByPair[pk], k1h.bucketUnix)
		}

		buckets1h := make(map[rollupKey]*hourAccum, len(dirty1h))
		for pk, hList := range dirty1hByPair {
			segs := coalesceBucketRanges(hList, 3600)
			for _, seg := range segs {
				r5Rows, qErr := tx.QueryContext(ctx, `
SELECT bucket_unix, sample_count, ok_count, avg_ms, p95_ms, max_ms, avg_jitter_ms, avg_loss_pct
FROM probe_rollup_5m
WHERE server_id = ? AND probe_node_id = ? AND bucket_unix >= ? AND bucket_unix <= ?`,
					pk.serverID, pk.probeNodeID, seg.start, seg.end,
				)
				if qErr != nil {
					return fmt.Errorf("query dirty 5m rollups for 1h (%s/%s): %w", pk.serverID, pk.probeNodeID, qErr)
				}
				for r5Rows.Next() {
					var bUnix int64
					var sCount, okCount int
					var avgMs, p95Ms, maxMs, avgJit, avgLoss float64
					if sErr := r5Rows.Scan(&bUnix, &sCount, &okCount, &avgMs, &p95Ms, &maxMs, &avgJit, &avgLoss); sErr != nil {
						r5Rows.Close()
						return sErr
					}
					k1h := rollupKey{
						serverID:    pk.serverID,
						probeNodeID: pk.probeNodeID,
						bucketUnix:  (bUnix / 3600) * 3600,
					}
					if _, want := dirty1h[k1h]; !want {
						continue
					}
					acc := buckets1h[k1h]
					if acc == nil {
						acc = &hourAccum{}
						buckets1h[k1h] = acc
					}
					acc.sampleCount += sCount
					acc.okCount += okCount
					if okCount > 0 {
						acc.weightedMs += avgMs * float64(okCount)
						acc.weightedJit += avgJit * float64(okCount)
					}
					if sCount > 0 {
						acc.weightedLos += avgLoss * float64(sCount)
					}
					if p95Ms > 0 {
						acc.p95Values = append(acc.p95Values, p95Ms)
					}
					if maxMs > acc.maxMs {
						acc.maxMs = maxMs
					}
				}
				if rErr := r5Rows.Err(); rErr != nil {
					r5Rows.Close()
					return rErr
				}
				r5Rows.Close()
			}
		}

		if len(buckets1h) > 0 {
			stmt1h, err := tx.PrepareContext(ctx, `
INSERT INTO probe_rollup_1h (
	server_id, probe_node_id, bucket_unix, sample_count, ok_count,
	avg_ms, p95_ms, max_ms, avg_jitter_ms, avg_loss_pct
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(server_id, probe_node_id, bucket_unix) DO UPDATE SET
	sample_count = excluded.sample_count,
	ok_count = excluded.ok_count,
	avg_ms = excluded.avg_ms,
	p95_ms = excluded.p95_ms,
	max_ms = excluded.max_ms,
	avg_jitter_ms = excluded.avg_jitter_ms,
	avg_loss_pct = excluded.avg_loss_pct`)
			if err != nil {
				return fmt.Errorf("prepare 1h rollup upsert: %w", err)
			}
			for key, acc := range buckets1h {
				var avgMs, avgJitter, avgLoss, p95Ms float64
				if acc.okCount > 0 {
					avgMs = acc.weightedMs / float64(acc.okCount)
					avgJitter = acc.weightedJit / float64(acc.okCount)
				}
				if acc.sampleCount > 0 {
					avgLoss = acc.weightedLos / float64(acc.sampleCount)
				}
				if len(acc.p95Values) > 0 {
					p95Ms = percentileFloat64(acc.p95Values, 0.95)
				}
				if _, err := stmt1h.ExecContext(ctx,
					key.serverID, key.probeNodeID, key.bucketUnix,
					acc.sampleCount, acc.okCount,
					round2(avgMs), round2(p95Ms), round2(acc.maxMs), round2(avgJitter), round2(avgLoss),
				); err != nil {
					stmt1h.Close()
					return fmt.Errorf("upsert 1h rollup: %w", err)
				}
			}
			stmt1h.Close()
		}
	}

	if newMaxSampleID > prevSampleID {
		if err := setMaintenanceIntExec(ctx, tx, maintKeyLastRolledSampleID, newMaxSampleID); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit incremental rollup: %w", err)
	}
	return nil
}

func (s *Store) pruneTableChunked(ctx context.Context, name, query string, cutoff int64) error {
	for chunk := 0; chunk < pruneMaxChunksPerTable; chunk++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var affected int64
		err := func() error {
			s.writeMu.Lock()
			defer s.writeMu.Unlock()
			res, execErr := s.writeDB.ExecContext(ctx, query, cutoff, pruneBatchSize)
			if execErr != nil {
				return fmt.Errorf("prune %s: %w", name, execErr)
			}
			affected, _ = res.RowsAffected()
			return nil
		}()
		if err != nil {
			return err
		}
		if affected < pruneBatchSize {
			break
		}
	}
	return nil
}

// ClearHistoricalData deletes historical time-series, snapshot, alert event, and archived window report rows
// according to scope ("all", "metrics", "traces", "alerts", "reports", "host_metrics"; empty defaults to "all").
// Configuration and inventory tables (servers, monitor_nodes, settings, admin_users, alert_rules, alert_channels,
// report_time_windows) are never modified.
func (s *Store) ClearHistoricalData(ctx context.Context, scope string) (map[string]int64, error) {
	norm := strings.ToLower(strings.TrimSpace(scope))
	if norm == "" {
		norm = "all"
	}

	var tables []string
	var auxTables []string
	resetRollupWatermark := false
	switch norm {
	case "all":
		tables = []string{
			"probe_samples",
			"probe_rollup_5m",
			"probe_rollup_1h",
			"ingested_batches",
			"traceroute_snapshots",
			"host_metrics",
			"alert_events",
			"window_reports",
		}
		auxTables = []string{"latest_probe_samples", "latest_traceroutes", "latest_host_metrics"}
		resetRollupWatermark = true
	case "metrics":
		tables = []string{
			"probe_samples",
			"probe_rollup_5m",
			"probe_rollup_1h",
			"ingested_batches",
		}
		auxTables = []string{"latest_probe_samples"}
		resetRollupWatermark = true
	case "traces":
		tables = []string{"traceroute_snapshots"}
		auxTables = []string{"latest_traceroutes"}
	case "host_metrics":
		tables = []string{"host_metrics"}
		auxTables = []string{"latest_host_metrics"}
	case "alerts":
		tables = []string{"alert_events"}
	case "reports":
		tables = []string{"window_reports"}
	default:
		return nil, fmt.Errorf("%w: %q", ErrInvalidHistoryScope, scope)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin clear historical data tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	deleted := make(map[string]int64, len(tables))
	for _, tbl := range tables {
		res, execErr := tx.ExecContext(ctx, "DELETE FROM "+tbl)
		if execErr != nil {
			return nil, fmt.Errorf("clear table %s: %w", tbl, execErr)
		}
		affected, _ := res.RowsAffected()
		deleted[tbl] = affected
	}
	for _, aux := range auxTables {
		if _, execErr := tx.ExecContext(ctx, "DELETE FROM "+aux); execErr != nil {
			return nil, fmt.Errorf("clear materialized table %s: %w", aux, execErr)
		}
	}
	if resetRollupWatermark {
		if err := setMaintenanceIntExec(ctx, tx, maintKeyLastRolledSampleID, 0); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit clear historical data: %w", err)
	}

	_, _ = s.writeDB.ExecContext(ctx, `PRAGMA incremental_vacuum`)
	_, _ = s.writeDB.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return deleted, nil
}

// ReenrichTracerouteSnapshots re-evaluates all stored traceroute snapshots against the current GeoResolver
// (MaxMind Country/ASN + QQWry) and probe node origin countries, updating persisted geo/route columns in place.
func (s *Store) ReenrichTracerouteSnapshots(
	ctx context.Context,
	resolver network.GeoResolver,
	nodeRegionByID map[string]string,
) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin reenrich traceroutes tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `
SELECT id, server_id, probe_node_id, ts_unix, resolved_ip,
       entry_country, entry_country_name, entry_city, entry_asn, entry_org,
       hop_count, hops_json, country_path_json, carrier_tags_json,
       primary_carrier, is_detour, detour_reason, path_signature
FROM traceroute_snapshots
ORDER BY id ASC`)
	if err != nil {
		return 0, fmt.Errorf("query traceroute snapshots for reenrich: %w", err)
	}

	var snaps []model.TracerouteSnapshot
	for rows.Next() {
		snap, scanErr := scanTracerouteSnapshotWithCity(rows)
		if scanErr != nil {
			rows.Close()
			return 0, scanErr
		}
		snaps = append(snaps, snap)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	if len(snaps) == 0 {
		return 0, nil
	}

	stmt, err := tx.PrepareContext(ctx, `
UPDATE traceroute_snapshots
SET entry_country = ?,
    entry_country_name = ?,
    entry_city = ?,
    entry_asn = ?,
    entry_org = ?,
    hops_json = ?,
    country_path_json = ?,
    carrier_tags_json = ?,
    primary_carrier = ?,
    is_detour = ?,
    detour_reason = ?,
    path_signature = ?
WHERE id = ?`)
	if err != nil {
		return 0, fmt.Errorf("prepare traceroute reenrich update: %w", err)
	}
	defer stmt.Close()

	updated := 0
	for i := range snaps {
		snap := snaps[i]
		originCountry := ""
		if nodeRegionByID != nil {
			originCountry = nodeRegionByID[snap.ProbeNodeID]
		}
		network.EnrichTraceroute(&snap, originCountry, resolver)

		res, execErr := stmt.ExecContext(ctx,
			snap.EntryCountry,
			snap.EntryCountryName,
			snap.EntryCity,
			snap.EntryASN,
			snap.EntryOrg,
			marshalJSONOrDefault(snap.Hops, "[]"),
			marshalJSONOrDefault(snap.CountryPath, "[]"),
			marshalJSONOrDefault(snap.CarrierTags, "[]"),
			snap.PrimaryCarrier,
			boolToInt(snap.IsDetour),
			snap.DetourReason,
			snap.PathSignature,
			snap.ID,
		)
		if execErr != nil {
			return 0, fmt.Errorf("update traceroute snapshot %d: %w", snap.ID, execErr)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			updated++
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit reenrich traceroutes: %w", err)
	}
	return updated, nil
}

// QueryTimeline routes time-series queries across raw (<=48h), 5m rollup (<=14d), and 1h rollup (>14d) tiers,
// adaptively bucketing into <= maxPoints points for smooth frontend charts.
func (s *Store) QueryTimeline(
	ctx context.Context,
	serverID, probeNodeID string,
	fromUnix, toUnix int64,
	maxPoints int,
) ([]model.TimelinePoint, error) {
	var serverIDs []string
	if trimmed := strings.TrimSpace(serverID); trimmed != "" {
		serverIDs = []string{trimmed}
	}
	return s.queryTimelineRouted(ctx, serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
}

// QueryTimelineForServers routes time-series queries across raw/5m/1h tiers restricted to serverIDs.
// An empty serverIDs slice returns an empty non-nil TimelinePoint slice without hitting the database.
func (s *Store) QueryTimelineForServers(
	ctx context.Context,
	serverIDs []string,
	probeNodeID string,
	fromUnix, toUnix int64,
	maxPoints int,
) ([]model.TimelinePoint, error) {
	clean := make([]string, 0, len(serverIDs))
	seen := make(map[string]struct{}, len(serverIDs))
	for _, raw := range serverIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return []model.TimelinePoint{}, nil
	}
	if len(clean) == 1 {
		return s.QueryTimeline(ctx, clean[0], probeNodeID, fromUnix, toUnix, maxPoints)
	}
	return s.queryTimelineRouted(ctx, clean, probeNodeID, fromUnix, toUnix, maxPoints)
}

func (s *Store) queryTimelineRouted(
	ctx context.Context,
	serverIDs []string,
	probeNodeID string,
	fromUnix, toUnix int64,
	maxPoints int,
) ([]model.TimelinePoint, error) {
	if toUnix <= 0 {
		toUnix = time.Now().UTC().Unix()
	}
	if fromUnix <= 0 || fromUnix >= toUnix {
		fromUnix = toUnix - 24*3600
	}
	if maxPoints <= 0 {
		maxPoints = 120
	}

	span := toUnix - fromUnix
	if span <= 48*3600 {
		pts, err := s.queryTimelineRaw(ctx, serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
		if err != nil {
			return nil, err
		}
		if len(pts) > 0 {
			return pts, nil
		}
		return s.queryTimelineRollup(ctx, "probe_rollup_5m", serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
	}

	if span <= 14*86400 {
		pts, err := s.queryTimelineRollup(ctx, "probe_rollup_5m", serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
		if err != nil {
			return nil, err
		}
		if len(pts) > 0 {
			return pts, nil
		}
		return s.queryTimelineRaw(ctx, serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
	}

	pts, err := s.queryTimelineRollup(ctx, "probe_rollup_1h", serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
	if err != nil {
		return nil, err
	}
	if len(pts) > 0 {
		return pts, nil
	}
	pts5m, err := s.queryTimelineRollup(ctx, "probe_rollup_5m", serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
	if err != nil {
		return nil, err
	}
	if len(pts5m) > 0 {
		return pts5m, nil
	}
	return s.queryTimelineRaw(ctx, serverIDs, probeNodeID, fromUnix, toUnix, maxPoints)
}

func appendServerIDFilter(query string, args []any, serverIDs []string) (string, []any) {
	if len(serverIDs) == 0 {
		return query, args
	}
	if len(serverIDs) == 1 {
		return query + ` AND server_id = ?`, append(args, serverIDs[0])
	}
	placeholders := make([]string, len(serverIDs))
	for i, id := range serverIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	return query + ` AND server_id IN (` + strings.Join(placeholders, ",") + `)`, args
}

func (s *Store) queryTimelineRaw(
	ctx context.Context,
	serverIDs []string,
	probeNodeID string,
	fromUnix, toUnix int64,
	maxPoints int,
) ([]model.TimelinePoint, error) {
	query := `
SELECT server_id, ts_unix, effective_ms, effective_jitter_ms, effective_loss_pct, reachable
FROM probe_samples
WHERE ts_unix >= ? AND ts_unix <= ?`
	args := []any{fromUnix, toUnix}
	query, args = appendServerIDFilter(query, args, serverIDs)
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY ts_unix ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query raw timeline: %w", err)
	}
	defer rows.Close()

	bucketSec := computeBucketSizeSec(fromUnix, toUnix, maxPoints, 15)
	type bucketAgg struct {
		tsUnix        int64
		latencies     []float64
		sumMs         float64
		maxMs         float64
		sumJitter     float64
		sumLoss       float64
		sampleCount   int
		okCount       int
		onlineServers map[string]struct{}
		totalServers  map[string]struct{}
	}
	byBucket := make(map[int64]*bucketAgg)
	var keys []int64

	for rows.Next() {
		var srvID string
		var ts int64
		var effMs, effJitter, effLoss float64
		var reachable int
		if err := rows.Scan(&srvID, &ts, &effMs, &effJitter, &effLoss, &reachable); err != nil {
			return nil, err
		}
		b := (ts / bucketSec) * bucketSec
		agg := byBucket[b]
		if agg == nil {
			agg = &bucketAgg{
				tsUnix:        b,
				onlineServers: make(map[string]struct{}),
				totalServers:  make(map[string]struct{}),
			}
			byBucket[b] = agg
			keys = append(keys, b)
		}
		agg.sampleCount++
		agg.sumLoss += effLoss
		agg.totalServers[srvID] = struct{}{}
		if reachable != 0 {
			agg.okCount++
			agg.onlineServers[srvID] = struct{}{}
			if effMs > 0 {
				agg.latencies = append(agg.latencies, effMs)
				agg.sumMs += effMs
				if effMs > agg.maxMs {
					agg.maxMs = effMs
				}
			}
			agg.sumJitter += effJitter
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]model.TimelinePoint, 0, len(keys))
	for _, k := range keys {
		agg := byBucket[k]
		var avgMs, p95Ms, jitterMs, lossPct, uptimePct float64
		if len(agg.latencies) > 0 {
			avgMs = agg.sumMs / float64(len(agg.latencies))
			p95Ms = percentileFloat64(agg.latencies, 0.95)
		}
		if agg.okCount > 0 {
			jitterMs = agg.sumJitter / float64(agg.okCount)
		}
		if agg.sampleCount > 0 {
			lossPct = agg.sumLoss / float64(agg.sampleCount)
			uptimePct = (float64(agg.okCount) / float64(agg.sampleCount)) * 100.0
		}
		out = append(out, model.TimelinePoint{
			TsUnix:      agg.tsUnix,
			Timestamp:   unixToRFC3339(agg.tsUnix),
			AvgMs:       round2(avgMs),
			P95Ms:       round2(p95Ms),
			MaxMs:       round2(agg.maxMs),
			JitterMs:    round2(jitterMs),
			LossPct:     round2(lossPct),
			UptimePct:   round2(uptimePct),
			OnlineCount: len(agg.onlineServers),
			TotalCount:  len(agg.totalServers),
			Reachable:   agg.okCount > 0,
			SampleCount: agg.sampleCount,
		})
	}
	return out, nil
}

func (s *Store) queryTimelineRollup(
	ctx context.Context,
	tableName string,
	serverIDs []string,
	probeNodeID string,
	fromUnix, toUnix int64,
	maxPoints int,
) ([]model.TimelinePoint, error) {
	if tableName != "probe_rollup_5m" && tableName != "probe_rollup_1h" {
		return nil, fmt.Errorf("invalid rollup table %q", tableName)
	}
	minStep := int64(300)
	if tableName == "probe_rollup_1h" {
		minStep = 3600
	}

	query := fmt.Sprintf(`
SELECT server_id, bucket_unix, sample_count, ok_count, avg_ms, p95_ms, max_ms, avg_jitter_ms, avg_loss_pct
FROM %s
WHERE bucket_unix >= ? AND bucket_unix <= ?`, tableName)
	args := []any{fromUnix, toUnix}
	query, args = appendServerIDFilter(query, args, serverIDs)
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY bucket_unix ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query %s timeline: %w", tableName, err)
	}
	defer rows.Close()

	bucketSec := computeBucketSizeSec(fromUnix, toUnix, maxPoints, minStep)
	type bucketAgg struct {
		tsUnix        int64
		sampleCount   int
		okCount       int
		weightedMs    float64
		weightedJit   float64
		weightedLoss  float64
		p95Vals       []float64
		maxMs         float64
		onlineServers map[string]struct{}
		totalServers  map[string]struct{}
	}
	byBucket := make(map[int64]*bucketAgg)
	var keys []int64

	for rows.Next() {
		var srvID string
		var bUnix int64
		var sCount, okCount int
		var avgMs, p95Ms, maxMs, avgJit, avgLoss float64
		if err := rows.Scan(&srvID, &bUnix, &sCount, &okCount, &avgMs, &p95Ms, &maxMs, &avgJit, &avgLoss); err != nil {
			return nil, err
		}
		b := (bUnix / bucketSec) * bucketSec
		agg := byBucket[b]
		if agg == nil {
			agg = &bucketAgg{
				tsUnix:        b,
				onlineServers: make(map[string]struct{}),
				totalServers:  make(map[string]struct{}),
			}
			byBucket[b] = agg
			keys = append(keys, b)
		}
		agg.sampleCount += sCount
		agg.okCount += okCount
		agg.totalServers[srvID] = struct{}{}
		if okCount > 0 {
			agg.onlineServers[srvID] = struct{}{}
			agg.weightedMs += avgMs * float64(okCount)
			agg.weightedJit += avgJit * float64(okCount)
		}
		if sCount > 0 {
			agg.weightedLoss += avgLoss * float64(sCount)
		}
		if p95Ms > 0 {
			agg.p95Vals = append(agg.p95Vals, p95Ms)
		}
		if maxMs > agg.maxMs {
			agg.maxMs = maxMs
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]model.TimelinePoint, 0, len(keys))
	for _, k := range keys {
		agg := byBucket[k]
		var avgMs, p95Ms, jitterMs, lossPct, uptimePct float64
		if agg.okCount > 0 {
			avgMs = agg.weightedMs / float64(agg.okCount)
			jitterMs = agg.weightedJit / float64(agg.okCount)
		}
		if agg.sampleCount > 0 {
			lossPct = agg.weightedLoss / float64(agg.sampleCount)
			uptimePct = (float64(agg.okCount) / float64(agg.sampleCount)) * 100.0
		}
		if len(agg.p95Vals) > 0 {
			p95Ms = percentileFloat64(agg.p95Vals, 0.95)
		}
		out = append(out, model.TimelinePoint{
			TsUnix:      agg.tsUnix,
			Timestamp:   unixToRFC3339(agg.tsUnix),
			AvgMs:       round2(avgMs),
			P95Ms:       round2(p95Ms),
			MaxMs:       round2(agg.maxMs),
			JitterMs:    round2(jitterMs),
			LossPct:     round2(lossPct),
			UptimePct:   round2(uptimePct),
			OnlineCount: len(agg.onlineServers),
			TotalCount:  len(agg.totalServers),
			Reachable:   agg.okCount > 0,
			SampleCount: agg.sampleCount,
		})
	}
	return out, nil
}

// ListAggregatedServers constructs the dashboard server list for either "all" vantage points
// or a single specific probeNodeID, including 24h uptime, sparklines, route info, and bound agent info.
// Includes hidden servers for backward compatibility with internal callers and admin views.
func (s *Store) ListAggregatedServers(ctx context.Context, probeNodeID string) ([]model.AggregatedServerView, error) {
	return s.ListAggregatedServersWithOptions(ctx, probeNodeID, true)
}

// ListAggregatedServersWithOptions constructs the dashboard server list for either "all" vantage points
// or a single specific probeNodeID. When includeHidden is false, servers marked Hidden=true are excluded
// prior to aggregation and ranking.
func (s *Store) ListAggregatedServersWithOptions(ctx context.Context, probeNodeID string, includeHidden bool) ([]model.AggregatedServerView, error) {
	probeNodeID = strings.TrimSpace(probeNodeID)
	if probeNodeID == "" {
		probeNodeID = "all"
	}

	servers, err := s.ListServers(ctx, true)
	if err != nil {
		return nil, err
	}
	if !includeHidden {
		visible := make([]model.ServerTarget, 0, len(servers))
		for _, srv := range servers {
			if !srv.Hidden {
				visible = append(visible, srv)
			}
		}
		servers = visible
	}
	if len(servers) == 0 {
		return []model.AggregatedServerView{}, nil
	}
	nodes, err := s.ListNodes(ctx, "all")
	if err != nil {
		return nil, err
	}
	nodeMap := make(map[string]model.MonitorNode, len(nodes))
	proberNodes := make([]model.MonitorNode, 0, len(nodes))
	for _, n := range nodes {
		nodeMap[n.ID] = n
		if n.CanRunProbes() {
			proberNodes = append(proberNodes, n)
		}
	}

	latestSamples, err := s.loadLatestSamplesMap(ctx)
	if err != nil {
		return nil, err
	}
	latestTraces, err := s.loadLatestTracesMap(ctx)
	if err != nil {
		return nil, err
	}

	nowUnix := time.Now().UTC().Unix()
	uptime24h, err := s.load24hUptimeMap(ctx, probeNodeID, nowUnix-24*3600)
	if err != nil {
		return nil, err
	}
	sparklines, err := s.loadRecentSparklines(ctx, probeNodeID, 24)
	if err != nil {
		return nil, err
	}

	views := make([]model.AggregatedServerView, 0, len(servers))
	for _, srv := range servers {
		assignedProbes := resolveAssignedProbes(srv, proberNodes)
		if probeNodeID != "all" {
			// Filter to requested vantage point.
			var filtered []model.MonitorNode
			for _, pn := range assignedProbes {
				if pn.ID == probeNodeID {
					filtered = append(filtered, pn)
					break
				}
			}
			if len(filtered) == 0 {
				if n, ok := nodeMap[probeNodeID]; ok {
					filtered = []model.MonitorNode{n}
				}
			}
			assignedProbes = filtered
		}

		view := buildAggregatedView(srv, probeNodeID, assignedProbes, nodeMap, latestSamples, latestTraces, uptime24h[srv.ID], sparklines[srv.ID])
		views = append(views, view)
	}

	sort.SliceStable(views, func(i, j int) bool {
		if views[i].Reachable != views[j].Reachable {
			return views[i].Reachable
		}
		if views[i].StabilityScore != views[j].StabilityScore {
			return views[i].StabilityScore > views[j].StabilityScore
		}
		if views[i].EffectiveMs > 0 && views[j].EffectiveMs > 0 && views[i].EffectiveMs != views[j].EffectiveMs {
			return views[i].EffectiveMs < views[j].EffectiveMs
		}
		return views[i].Server.SortOrder < views[j].Server.SortOrder
	})
	for i := range views {
		views[i].Rank = i + 1
	}

	return views, nil
}

// GetServerDetail loads comprehensive per-probe breakdown, traceroute hops, timeline, bound agent telemetry,
// and recent alert events for one target server.
func (s *Store) GetServerDetail(ctx context.Context, serverID, probeNodeID, rangeStr string) (*model.ServerDetailView, error) {
	srv, err := s.GetServer(ctx, serverID)
	if err != nil {
		return nil, err
	}
	probeNodeID = strings.TrimSpace(probeNodeID)
	if probeNodeID == "" {
		probeNodeID = "all"
	}

	dur, normRange := ParseRangeDuration(rangeStr)
	nowUnix := time.Now().UTC().Unix()
	fromUnix := nowUnix - int64(dur.Seconds())

	nodes, err := s.ListNodes(ctx, "all")
	if err != nil {
		return nil, err
	}
	nodeMap := make(map[string]model.MonitorNode, len(nodes))
	proberNodes := make([]model.MonitorNode, 0, len(nodes))
	for _, n := range nodes {
		nodeMap[n.ID] = n
		if n.CanRunProbes() {
			proberNodes = append(proberNodes, n)
		}
	}

	latestSamples, err := s.loadLatestSamplesMap(ctx)
	if err != nil {
		return nil, err
	}
	latestTraces, err := s.loadLatestTracesMap(ctx)
	if err != nil {
		return nil, err
	}
	uptime24h, err := s.load24hUptimeMap(ctx, probeNodeID, nowUnix-24*3600)
	if err != nil {
		return nil, err
	}
	sparklines, err := s.loadRecentSparklines(ctx, probeNodeID, 24)
	if err != nil {
		return nil, err
	}

	assignedProbes := resolveAssignedProbes(*srv, proberNodes)
	summary := buildAggregatedView(*srv, probeNodeID, assignedProbes, nodeMap, latestSamples, latestTraces, uptime24h[srv.ID], sparklines[srv.ID])

	timeline, err := s.QueryTimeline(ctx, srv.ID, probeNodeID, fromUnix, nowUnix, 120)
	if err != nil {
		return nil, err
	}

	var boundAgent *model.MonitorNode
	var agentHistory []model.HostMetric
	if srv.BoundAgentID != "" {
		if n, ok := nodeMap[srv.BoundAgentID]; ok {
			cp := n
			boundAgent = &cp
			hist, hErr := s.ListHostMetricHistory(ctx, n.ID, fromUnix, nowUnix, 120)
			if hErr == nil {
				agentHistory = hist
			}
		}
	}

	recentAlerts, err := s.ListAlertEvents(ctx, 30, srv.ID, fromUnix)
	if err != nil {
		return nil, err
	}

	return &model.ServerDetailView{
		Summary:      summary,
		Range:        normRange,
		PerProbe:     summary.PerProbe,
		Timeline:     timeline,
		BoundAgent:   boundAgent,
		AgentHistory: agentHistory,
		RecentAlerts: recentAlerts,
	}, nil
}

// BuildStabilityReport computes comprehensive per-server and overall stability statistics
// over a report window ("24h", "7d", "30d", "90d") for all probes or one probeNodeID.
// Includes hidden servers for backward compatibility with internal callers and admin views.
func (s *Store) BuildStabilityReport(ctx context.Context, probeNodeID, rangeStr string) (*model.StabilitySummary, error) {
	return s.BuildStabilityReportWithOptions(ctx, probeNodeID, rangeStr, true)
}

// BuildStabilityReportWithOptions computes comprehensive per-server and overall stability statistics
// over a report window ("24h", "7d", "30d", "90d") for all probes or one probeNodeID.
// When includeHidden is false, hidden servers, their samples in the global timeline, and alert events
// targeting hidden servers or exclusively-hidden bound agents are strictly excluded.
func (s *Store) BuildStabilityReportWithOptions(ctx context.Context, probeNodeID, rangeStr string, includeHidden bool) (*model.StabilitySummary, error) {
	probeNodeID = strings.TrimSpace(probeNodeID)
	if probeNodeID == "" {
		probeNodeID = "all"
	}
	dur, normRange := ParseRangeDuration(rangeStr)
	now := time.Now().UTC()
	toUnix := now.Unix()
	fromUnix := toUnix - int64(dur.Seconds())

	probeName := "全部汇聚视图"
	if probeNodeID != "all" {
		if n, err := s.GetNode(ctx, probeNodeID); err == nil && n != nil {
			probeName = n.Name
		} else {
			probeName = probeNodeID
		}
	}

	servers, err := s.ListServers(ctx, true)
	if err != nil {
		return nil, err
	}

	var hiddenServerIDs, hiddenAgentIDs map[string]struct{}
	if !includeHidden {
		hiddenServerIDs, hiddenAgentIDs, err = s.ListHiddenAccessScope(ctx)
		if err != nil {
			return nil, err
		}
		visible := make([]model.ServerTarget, 0, len(servers))
		for _, srv := range servers {
			if !srv.Hidden {
				visible = append(visible, srv)
			}
		}
		servers = visible
	}

	traceStats, err := s.loadTraceWindowStats(ctx, probeNodeID, fromUnix, toUnix)
	if err != nil {
		return nil, err
	}

	var recentEvents []model.AlertEvent
	if !includeHidden {
		rawEvents, evErr := s.ListAlertEvents(ctx, 300, "", fromUnix)
		if evErr != nil {
			return nil, evErr
		}
		recentEvents = make([]model.AlertEvent, 0, len(rawEvents))
		for _, ev := range rawEvents {
			if _, hidden := hiddenServerIDs[ev.TargetID]; hidden {
				continue
			}
			if _, hidden := hiddenAgentIDs[ev.TargetID]; hidden {
				continue
			}
			recentEvents = append(recentEvents, ev)
			if len(recentEvents) >= 100 {
				break
			}
		}
	} else {
		recentEvents, err = s.ListAlertEvents(ctx, 100, "", fromUnix)
		if err != nil {
			return nil, err
		}
	}

	var globalTimeline []model.TimelinePoint
	if !includeHidden {
		visibleIDs := make([]string, 0, len(servers))
		for _, srv := range servers {
			visibleIDs = append(visibleIDs, srv.ID)
		}
		globalTimeline, err = s.QueryTimelineForServers(ctx, visibleIDs, probeNodeID, fromUnix, toUnix, 96)
	} else {
		globalTimeline, err = s.QueryTimeline(ctx, "", probeNodeID, fromUnix, toUnix, 96)
	}
	if err != nil {
		return nil, err
	}

	span := toUnix - fromUnix
	useRaw := span <= 48*3600
	rollupTable := "probe_rollup_5m"
	if span > 14*86400 {
		rollupTable = "probe_rollup_1h"
	}

	serverStats := make([]model.ServerStabilityStat, 0, len(servers))
	gradeDist := map[string]int{
		model.GradeExcellent: 0,
		model.GradeGood:      0,
		model.GradeFair:      0,
		model.GradePoor:      0,
	}

	var totalSamples int
	var totalOk int
	var onlineCount int
	var sumAvgLatency float64
	var latencyServers int
	var sumP95Latency float64
	var p95Servers int
	var sumJitter float64
	var jitterServers int
	var sumLoss float64
	var lossServers int
	var sumScore float64
	var totalOutages int
	var totalRouteChanges int

	for _, srv := range servers {
		var st model.ServerStabilityStat
		if useRaw {
			st, err = s.computeServerStatRaw(ctx, srv, probeNodeID, fromUnix, toUnix)
			if err != nil {
				return nil, err
			}
			if st.SampleCount == 0 {
				st, err = s.computeServerStatRollup(ctx, "probe_rollup_5m", srv, probeNodeID, fromUnix, toUnix)
				if err != nil {
					return nil, err
				}
			}
		} else {
			st, err = s.computeServerStatRollup(ctx, rollupTable, srv, probeNodeID, fromUnix, toUnix)
			if err != nil {
				return nil, err
			}
			if st.SampleCount == 0 && rollupTable == "probe_rollup_1h" {
				st, err = s.computeServerStatRollup(ctx, "probe_rollup_5m", srv, probeNodeID, fromUnix, toUnix)
				if err != nil {
					return nil, err
				}
			}
			if st.SampleCount == 0 {
				st, err = s.computeServerStatRaw(ctx, srv, probeNodeID, fromUnix, toUnix)
				if err != nil {
					return nil, err
				}
			}
		}

		if ts, ok := traceStats[srv.ID]; ok {
			st.RouteCheckCount = ts.checkCount
			st.RouteChangeCount = ts.changeCount
			st.DetourCount = ts.detourCount
			if ts.latest != nil {
				st.EntryCountry = ts.latest.EntryCountry
				st.EntryCountryName = ts.latest.EntryCountryName
				st.EntryCity = ts.latest.EntryCity
				st.EntryASN = ts.latest.EntryASN
				st.EntryOrg = ts.latest.EntryOrg
				st.PrimaryCarrier = ts.latest.PrimaryCarrier
				st.LatestPath = ts.latest.CountryPath
				st.LatestDetour = ts.latest.IsDetour
				st.LatestDetourReason = ts.latest.DetourReason
				if st.ResolvedIP == "" {
					st.ResolvedIP = ts.latest.ResolvedIP
				}
			}
		}

		if st.SampleCount > 0 {
			st.StabilityScore, st.StabilityGrade = model.ScoreStability(
				st.UptimePct, st.LatencyAvgMs, st.JitterAvgMs, st.LossAvgPct,
				st.RouteChangeCount, st.DetourCount,
			)
		} else {
			st.StabilityScore = 0
			st.StabilityGrade = model.GradePoor
		}

		tl, tlErr := s.QueryTimeline(ctx, srv.ID, probeNodeID, fromUnix, toUnix, 48)
		if tlErr == nil {
			st.Timeline = tl
		}
		if includeHidden {
			st.Hidden = srv.Hidden
		}

		serverStats = append(serverStats, st)
		gradeDist[st.StabilityGrade]++
		totalSamples += st.SampleCount
		totalOk += st.OkCount
		totalOutages += st.OutageCount
		totalRouteChanges += st.RouteChangeCount
		if st.LatestReachable {
			onlineCount++
		}
		if st.LatencyAvgMs > 0 {
			sumAvgLatency += st.LatencyAvgMs
			latencyServers++
		}
		if st.LatencyP95Ms > 0 {
			sumP95Latency += st.LatencyP95Ms
			p95Servers++
		}
		if st.SampleCount > 0 {
			sumJitter += st.JitterAvgMs
			jitterServers++
			sumLoss += st.LossAvgPct
			lossServers++
		}
		sumScore += st.StabilityScore
	}

	sort.SliceStable(serverStats, func(i, j int) bool {
		if serverStats[i].StabilityScore != serverStats[j].StabilityScore {
			return serverStats[i].StabilityScore > serverStats[j].StabilityScore
		}
		return serverStats[i].LatencyAvgMs < serverStats[j].LatencyAvgMs
	})

	report := &model.StabilitySummary{
		Range:             normRange,
		ProbeNodeID:       probeNodeID,
		ProbeNodeName:     probeName,
		GeneratedAt:       now.Format(time.RFC3339),
		FromUnix:          fromUnix,
		ToUnix:            toUnix,
		ServerCount:       len(serverStats),
		OnlineServerCount: onlineCount,
		TotalSamples:      totalSamples,
		GradeDistribution: gradeDist,
		TotalOutages:      totalOutages,
		TotalRouteChanges: totalRouteChanges,
		TotalAlerts:       len(recentEvents),
		Timeline:          globalTimeline,
		Servers:           serverStats,
		RecentEvents:      recentEvents,
	}

	if totalSamples > 0 {
		report.OverallUptimePct = round2((float64(totalOk) / float64(totalSamples)) * 100.0)
	}
	if latencyServers > 0 {
		report.OverallAvgLatencyMs = round2(sumAvgLatency / float64(latencyServers))
	}
	if p95Servers > 0 {
		report.OverallP95LatencyMs = round2(sumP95Latency / float64(p95Servers))
	}
	if jitterServers > 0 {
		report.OverallJitterMs = round2(sumJitter / float64(jitterServers))
	}
	if lossServers > 0 {
		report.OverallAvgLossPct = round2(sumLoss / float64(lossServers))
	}
	if len(serverStats) > 0 {
		report.StabilityScore = round1(sumScore / float64(len(serverStats)))
		report.StabilityGrade = model.GradeForScore(report.StabilityScore)
		best := serverStats[0]
		worst := serverStats[len(serverStats)-1]
		report.BestServerID = best.ServerID
		report.BestServerName = best.ServerName
		report.BestServerScore = best.StabilityScore
		report.WorstServerID = worst.ServerID
		report.WorstServerName = worst.ServerName
		report.WorstServerScore = worst.StabilityScore
	} else {
		report.StabilityGrade = model.GradePoor
	}

	report.Summary, report.Recommendations = buildReportNarrative(report)
	return report, nil
}

func (s *Store) computeServerStatRaw(
	ctx context.Context,
	srv model.ServerTarget,
	probeNodeID string,
	fromUnix, toUnix int64,
) (model.ServerStabilityStat, error) {
	st := model.ServerStabilityStat{
		ServerID:   srv.ID,
		ServerName: srv.Name,
		GroupName:  srv.GroupName,
		Host:       srv.Host,
		TCPPort:    srv.TCPPort,
	}

	query := `
SELECT probe_node_id, ts_unix, resolved_ip, effective_ms, effective_jitter_ms, effective_loss_pct, reachable
FROM probe_samples
WHERE server_id = ? AND ts_unix >= ? AND ts_unix <= ?`
	args := []any{srv.ID, fromUnix, toUnix}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY ts_unix ASC, id ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return st, fmt.Errorf("compute raw stability stat (%s): %w", srv.ID, err)
	}
	defer rows.Close()

	var latencies []float64
	var sumLat, sumJitter, sumLoss float64
	prevReachableByProbe := make(map[string]bool)
	seenProbe := make(map[string]bool)

	for rows.Next() {
		var pNode, resolvedIP string
		var ts int64
		var effMs, effJit, effLoss float64
		var reachInt int
		if err := rows.Scan(&pNode, &ts, &resolvedIP, &effMs, &effJit, &effLoss, &reachInt); err != nil {
			return st, err
		}
		reachable := reachInt != 0
		st.SampleCount++
		sumLoss += effLoss
		if effLoss > st.LossMaxPct {
			st.LossMaxPct = effLoss
		}
		if resolvedIP != "" {
			st.ResolvedIP = resolvedIP
		}
		if reachable {
			st.OkCount++
			if effMs > 0 {
				latencies = append(latencies, effMs)
				sumLat += effMs
			}
			sumJitter += effJit
		} else {
			st.FailCount++
			if !seenProbe[pNode] || prevReachableByProbe[pNode] {
				st.OutageCount++
			}
		}
		seenProbe[pNode] = true
		prevReachableByProbe[pNode] = reachable
		st.LatestReachable = reachable
		st.LatestLatencyMs = round2(effMs)
		st.LatestTestedAt = unixToRFC3339(ts)
	}
	if err := rows.Err(); err != nil {
		return st, err
	}

	if st.SampleCount > 0 {
		st.UptimePct = round2((float64(st.OkCount) / float64(st.SampleCount)) * 100.0)
		st.LossAvgPct = round2(sumLoss / float64(st.SampleCount))
		st.LossMaxPct = round2(st.LossMaxPct)
	}
	if st.OkCount > 0 {
		st.JitterAvgMs = round2(sumJitter / float64(st.OkCount))
	}
	if len(latencies) > 0 {
		sort.Float64s(latencies)
		st.LatencyMinMs = round2(latencies[0])
		st.LatencyAvgMs = round2(sumLat / float64(len(latencies)))
		st.LatencyP50Ms = round2(percentileSorted(latencies, 0.50))
		st.LatencyP95Ms = round2(percentileSorted(latencies, 0.95))
		st.LatencyP99Ms = round2(percentileSorted(latencies, 0.99))
		st.LatencyMaxMs = round2(latencies[len(latencies)-1])
	}

	return st, nil
}

func (s *Store) computeServerStatRollup(
	ctx context.Context,
	tableName string,
	srv model.ServerTarget,
	probeNodeID string,
	fromUnix, toUnix int64,
) (model.ServerStabilityStat, error) {
	st := model.ServerStabilityStat{
		ServerID:   srv.ID,
		ServerName: srv.Name,
		GroupName:  srv.GroupName,
		Host:       srv.Host,
		TCPPort:    srv.TCPPort,
	}

	query := fmt.Sprintf(`
SELECT probe_node_id, bucket_unix, sample_count, ok_count, avg_ms, p95_ms, max_ms, avg_jitter_ms, avg_loss_pct
FROM %s
WHERE server_id = ? AND bucket_unix >= ? AND bucket_unix <= ?`, tableName)
	args := []any{srv.ID, fromUnix, toUnix}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY bucket_unix ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return st, fmt.Errorf("compute %s stability stat (%s): %w", tableName, srv.ID, err)
	}
	defer rows.Close()

	var avgSamples, p95Samples []float64
	var weightedMs, weightedJit, weightedLoss float64
	minMs := math.MaxFloat64
	prevOkByProbe := make(map[string]bool)
	seenProbe := make(map[string]bool)

	for rows.Next() {
		var pNode string
		var bUnix int64
		var sCount, okCount int
		var avgMs, p95Ms, maxMs, avgJit, avgLoss float64
		if err := rows.Scan(&pNode, &bUnix, &sCount, &okCount, &avgMs, &p95Ms, &maxMs, &avgJit, &avgLoss); err != nil {
			return st, err
		}
		st.SampleCount += sCount
		st.OkCount += okCount
		st.FailCount += sCount - okCount
		weightedLoss += avgLoss * float64(sCount)
		if avgLoss > st.LossMaxPct {
			st.LossMaxPct = avgLoss
		}
		if okCount > 0 {
			weightedMs += avgMs * float64(okCount)
			weightedJit += avgJit * float64(okCount)
			if avgMs > 0 {
				avgSamples = append(avgSamples, avgMs)
				if avgMs < minMs {
					minMs = avgMs
				}
			}
			if p95Ms > 0 {
				p95Samples = append(p95Samples, p95Ms)
			}
			if maxMs > st.LatencyMaxMs {
				st.LatencyMaxMs = maxMs
			}
		} else {
			if !seenProbe[pNode] || prevOkByProbe[pNode] {
				st.OutageCount++
			}
		}
		seenProbe[pNode] = true
		prevOkByProbe[pNode] = okCount > 0
		st.LatestReachable = okCount > 0
		st.LatestLatencyMs = round2(avgMs)
		st.LatestTestedAt = unixToRFC3339(bUnix)
	}
	if err := rows.Err(); err != nil {
		return st, err
	}

	if st.SampleCount > 0 {
		st.UptimePct = round2((float64(st.OkCount) / float64(st.SampleCount)) * 100.0)
		st.LossAvgPct = round2(weightedLoss / float64(st.SampleCount))
		st.LossMaxPct = round2(st.LossMaxPct)
	}
	if st.OkCount > 0 {
		st.LatencyAvgMs = round2(weightedMs / float64(st.OkCount))
		st.JitterAvgMs = round2(weightedJit / float64(st.OkCount))
	}
	if len(avgSamples) > 0 {
		sort.Float64s(avgSamples)
		if minMs < math.MaxFloat64 {
			st.LatencyMinMs = round2(minMs)
		}
		st.LatencyP50Ms = round2(percentileSorted(avgSamples, 0.50))
	}
	if len(p95Samples) > 0 {
		sort.Float64s(p95Samples)
		st.LatencyP95Ms = round2(percentileSorted(p95Samples, 0.95))
		st.LatencyP99Ms = round2(percentileSorted(p95Samples, 0.99))
	}
	st.LatencyMaxMs = round2(st.LatencyMaxMs)

	return st, nil
}

type samplePairKey struct {
	serverID    string
	probeNodeID string
}

func (s *Store) loadLatestSamplesMap(ctx context.Context) (map[samplePairKey]model.ProbeSample, error) {
	rows, err := s.readDB.QueryContext(ctx, `
SELECT p.id, p.server_id, p.probe_node_id, p.ts_unix, p.resolved_ip, p.dns_ms,
       p.tcp_min_ms, p.tcp_avg_ms, p.tcp_max_ms, p.tcp_jitter_ms, p.tcp_fail_pct,
       p.icmp_min_ms, p.icmp_avg_ms, p.icmp_max_ms, p.icmp_jitter_ms, p.icmp_loss_pct,
       p.http_status, p.http_ms, p.effective_ms, p.effective_jitter_ms, p.effective_loss_pct,
       p.reachable, p.error_msg
FROM probe_samples p
INNER JOIN (
	SELECT server_id, probe_node_id, MAX(id) AS max_id
	FROM probe_samples
	GROUP BY server_id, probe_node_id
) latest ON p.id = latest.max_id`)
	if err != nil {
		return nil, fmt.Errorf("load latest samples: %w", err)
	}
	defer rows.Close()

	res := make(map[samplePairKey]model.ProbeSample)
	for rows.Next() {
		var sample model.ProbeSample
		var reach int
		if err := rows.Scan(
			&sample.ID, &sample.ServerID, &sample.ProbeNodeID, &sample.TsUnix, &sample.ResolvedIP, &sample.DNSMs,
			&sample.TCPMinMs, &sample.TCPAvgMs, &sample.TCPMaxMs, &sample.TCPJitterMs, &sample.TCPFailPct,
			&sample.ICMPMinMs, &sample.ICMPAvgMs, &sample.ICMPMaxMs, &sample.ICMPJitterMs, &sample.ICMPLossPct,
			&sample.HTTPStatus, &sample.HTTPMs, &sample.EffectiveMs, &sample.EffectiveJitterMs, &sample.EffectiveLossPct,
			&reach, &sample.ErrorMsg,
		); err != nil {
			return nil, err
		}
		sample.Reachable = reach != 0
		sample.Timestamp = unixToRFC3339(sample.TsUnix)
		res[samplePairKey{serverID: sample.ServerID, probeNodeID: sample.ProbeNodeID}] = sample
	}
	return res, rows.Err()
}

func (s *Store) loadLatestTracesMap(ctx context.Context) (map[samplePairKey]model.TracerouteSnapshot, error) {
	rows, err := s.readDB.QueryContext(ctx, `
SELECT t.id, t.server_id, t.probe_node_id, t.ts_unix, t.resolved_ip,
       t.entry_country, t.entry_country_name, t.entry_city, t.entry_asn, t.entry_org,
       t.hop_count, t.hops_json, t.country_path_json, t.carrier_tags_json,
       t.primary_carrier, t.is_detour, t.detour_reason, t.path_signature
FROM traceroute_snapshots t
INNER JOIN (
	SELECT server_id, probe_node_id, MAX(id) AS max_id
	FROM traceroute_snapshots
	GROUP BY server_id, probe_node_id
) latest ON t.id = latest.max_id`)
	if err != nil {
		return nil, fmt.Errorf("load latest traces: %w", err)
	}
	defer rows.Close()

	res := make(map[samplePairKey]model.TracerouteSnapshot)
	for rows.Next() {
		snap, scanErr := scanTracerouteSnapshotWithCity(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		res[samplePairKey{serverID: snap.ServerID, probeNodeID: snap.ProbeNodeID}] = snap
	}
	return res, rows.Err()
}

func (s *Store) load24hUptimeMap(ctx context.Context, probeNodeID string, fromUnix int64) (map[string]float64, error) {
	query := `
SELECT server_id, COUNT(1) AS total, SUM(CASE WHEN reachable != 0 THEN 1 ELSE 0 END) AS ok
FROM probe_samples
WHERE ts_unix >= ?`
	args := []any{fromUnix}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` GROUP BY server_id`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]float64)
	for rows.Next() {
		var srvID string
		var total, ok int
		if err := rows.Scan(&srvID, &total, &ok); err != nil {
			return nil, err
		}
		if total > 0 {
			out[srvID] = round2((float64(ok) / float64(total)) * 100.0)
		}
	}
	return out, rows.Err()
}

func (s *Store) loadRecentSparklines(ctx context.Context, probeNodeID string, maxPerServer int) (map[string][]float64, error) {
	if maxPerServer <= 0 {
		maxPerServer = 24
	}
	fromUnix := time.Now().UTC().Add(-6 * time.Hour).Unix()
	query := `
SELECT server_id, ts_unix, effective_ms, reachable
FROM probe_samples
WHERE ts_unix >= ?`
	args := []any{fromUnix}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY ts_unix ASC, id ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	raw := make(map[string][]float64)
	for rows.Next() {
		var srvID string
		var ts int64
		var effMs float64
		var reach int
		if err := rows.Scan(&srvID, &ts, &effMs, &reach); err != nil {
			return nil, err
		}
		if reach == 0 {
			raw[srvID] = append(raw[srvID], 0)
		} else {
			raw[srvID] = append(raw[srvID], round2(effMs))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make(map[string][]float64, len(raw))
	for srvID, vals := range raw {
		if len(vals) > maxPerServer {
			vals = vals[len(vals)-maxPerServer:]
		}
		out[srvID] = vals
	}
	return out, nil
}

type traceWindowAgg struct {
	checkCount  int
	changeCount int
	detourCount int
	latest      *model.TracerouteSnapshot
}

func (s *Store) loadTraceWindowStats(ctx context.Context, probeNodeID string, fromUnix, toUnix int64) (map[string]traceWindowAgg, error) {
	query := `
SELECT id, server_id, probe_node_id, ts_unix, resolved_ip,
       entry_country, entry_country_name, entry_city, entry_asn, entry_org,
       hop_count, hops_json, country_path_json, carrier_tags_json,
       primary_carrier, is_detour, detour_reason, path_signature
FROM traceroute_snapshots
WHERE ts_unix >= ? AND ts_unix <= ?`
	args := []any{fromUnix, toUnix}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY ts_unix ASC, id ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load trace window stats: %w", err)
	}
	defer rows.Close()

	res := make(map[string]traceWindowAgg)
	lastSig := make(map[samplePairKey]string)
	for rows.Next() {
		snap, scanErr := scanTracerouteSnapshotWithCity(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		agg := res[snap.ServerID]
		agg.checkCount++
		if snap.IsDetour {
			agg.detourCount++
		}
		pk := samplePairKey{serverID: snap.ServerID, probeNodeID: snap.ProbeNodeID}
		if snap.PathSignature != "" {
			if prev, exists := lastSig[pk]; exists && prev != "" && prev != snap.PathSignature {
				agg.changeCount++
			}
			lastSig[pk] = snap.PathSignature
		}
		cp := snap
		agg.latest = &cp
		res[snap.ServerID] = agg
	}
	return res, rows.Err()
}

func resolveAssignedProbes(srv model.ServerTarget, probers []model.MonitorNode) []model.MonitorNode {
	if len(srv.ProbeNodeIDs) == 0 {
		return probers
	}
	allowed := make(map[string]struct{}, len(srv.ProbeNodeIDs))
	for _, id := range srv.ProbeNodeIDs {
		allowed[id] = struct{}{}
	}
	out := make([]model.MonitorNode, 0, len(srv.ProbeNodeIDs))
	for _, pn := range probers {
		if _, ok := allowed[pn.ID]; ok {
			out = append(out, pn)
		}
	}
	return out
}

func buildAggregatedView(
	srv model.ServerTarget,
	viewProbeID string,
	assignedProbes []model.MonitorNode,
	nodeMap map[string]model.MonitorNode,
	latestSamples map[samplePairKey]model.ProbeSample,
	latestTraces map[samplePairKey]model.TracerouteSnapshot,
	uptime24h float64,
	sparkline []float64,
) model.AggregatedServerView {
	view := model.AggregatedServerView{
		Server:       srv,
		ProbeNodeID:  viewProbeID,
		TotalProbes:  len(assignedProbes),
		UptimePct24h: uptime24h,
		Sparkline:    sparkline,
		PerProbe:     make([]model.ProbeMetricSummary, 0, len(assignedProbes)),
	}
	if srv.BoundAgentID != "" {
		if agentNode, ok := nodeMap[srv.BoundAgentID]; ok {
			cp := agentNode
			view.BoundAgent = &cp
		}
	}

	var bestSample *model.ProbeSample
	var bestProbe *model.MonitorNode
	var bestTrace *model.TracerouteSnapshot
	var fallbackSample *model.ProbeSample
	var fallbackTrace *model.TracerouteSnapshot

	for i := range assignedProbes {
		pn := assignedProbes[i]
		pk := samplePairKey{serverID: srv.ID, probeNodeID: pn.ID}
		summary := model.ProbeMetricSummary{
			ProbeNodeID:     pn.ID,
			ProbeName:       pn.Name,
			ProbeRegionCode: pn.RegionCode,
			ProbeRegionName: pn.RegionName,
			ProbeStatus:     pn.Status,
			OriginLatitude:  pn.Latitude,
			OriginLongitude: pn.Longitude,
		}
		if smp, ok := latestSamples[pk]; ok {
			cp := smp
			summary.LatestSample = &cp
			if fallbackSample == nil || cp.TsUnix > fallbackSample.TsUnix {
				fallbackSample = &cp
			}
			if cp.Reachable {
				view.OnlineProbes++
				sc, gr := model.ScoreStability(100, cp.EffectiveMs, cp.EffectiveJitterMs, cp.EffectiveLossPct, 0, 0)
				summary.StabilityScore = sc
				summary.StabilityGrade = gr
				if bestSample == nil || (cp.EffectiveMs > 0 && (bestSample.EffectiveMs <= 0 || cp.EffectiveMs < bestSample.EffectiveMs)) {
					bestSample = &cp
					pCopy := pn
					bestProbe = &pCopy
				}
			} else {
				summary.StabilityScore = 0
				summary.StabilityGrade = model.GradePoor
			}
		}
		if tr, ok := latestTraces[pk]; ok {
			cp := tr
			summary.LatestTrace = &cp
			if fallbackTrace == nil || cp.TsUnix > fallbackTrace.TsUnix {
				fallbackTrace = &cp
			}
			if bestProbe != nil && bestProbe.ID == pn.ID {
				bestTrace = &cp
			}
		}
		view.PerProbe = append(view.PerProbe, summary)
	}

	chosenSample := bestSample
	if chosenSample == nil {
		chosenSample = fallbackSample
	}
	if bestProbe != nil {
		if tr, ok := latestTraces[samplePairKey{serverID: srv.ID, probeNodeID: bestProbe.ID}]; ok {
			cp := tr
			bestTrace = &cp
		}
	}
	chosenTrace := bestTrace
	if chosenTrace == nil {
		chosenTrace = fallbackTrace
	}

	if chosenSample != nil {
		view.ResolvedIP = chosenSample.ResolvedIP
		view.Reachable = chosenSample.Reachable
		view.DNSLatencyMs = chosenSample.DNSMs
		view.TCPMinMs = chosenSample.TCPMinMs
		view.TCPAvgMs = chosenSample.TCPAvgMs
		view.TCPMaxMs = chosenSample.TCPMaxMs
		view.TCPJitterMs = chosenSample.TCPJitterMs
		view.TCPFailPct = chosenSample.TCPFailPct
		view.ICMPMinMs = chosenSample.ICMPMinMs
		view.ICMPAvgMs = chosenSample.ICMPAvgMs
		view.ICMPMaxMs = chosenSample.ICMPMaxMs
		view.ICMPJitterMs = chosenSample.ICMPJitterMs
		view.ICMPLossPct = chosenSample.ICMPLossPct
		view.HTTPStatus = chosenSample.HTTPStatus
		view.HTTPMs = chosenSample.HTTPMs
		view.EffectiveMs = chosenSample.EffectiveMs
		view.EffectiveJitterMs = chosenSample.EffectiveJitterMs
		view.EffectiveLossPct = chosenSample.EffectiveLossPct
		view.LatestTestedAt = chosenSample.Timestamp
		view.LatestTestedUnix = chosenSample.TsUnix
		view.LatestError = chosenSample.ErrorMsg
	}

	if bestProbe != nil {
		view.BestProbeNodeID = bestProbe.ID
		view.BestProbeName = bestProbe.Name
		view.BestOriginCountry = bestProbe.RegionCode
		view.BestOriginRegionName = bestProbe.RegionName
		view.BestOriginLat = bestProbe.Latitude
		view.BestOriginLng = bestProbe.Longitude
	} else if len(assignedProbes) > 0 {
		view.BestProbeNodeID = assignedProbes[0].ID
		view.BestProbeName = assignedProbes[0].Name
		view.BestOriginCountry = assignedProbes[0].RegionCode
		view.BestOriginRegionName = assignedProbes[0].RegionName
		view.BestOriginLat = assignedProbes[0].Latitude
		view.BestOriginLng = assignedProbes[0].Longitude
	}

	detourCount := 0
	if chosenTrace != nil {
		if view.ResolvedIP == "" {
			view.ResolvedIP = chosenTrace.ResolvedIP
		}
		view.EntryCountry = chosenTrace.EntryCountry
		view.EntryCountryName = chosenTrace.EntryCountryName
		view.EntryCity = chosenTrace.EntryCity
		view.EntryASN = chosenTrace.EntryASN
		view.EntryOrg = chosenTrace.EntryOrg
		view.PrimaryCarrier = chosenTrace.PrimaryCarrier
		view.CarrierTags = chosenTrace.CarrierTags
		view.CountryPath = chosenTrace.CountryPath
		view.HopCount = chosenTrace.HopCount
		view.IsDetour = chosenTrace.IsDetour
		view.DetourReason = chosenTrace.DetourReason
		if chosenTrace.IsDetour {
			detourCount = 1
		}
	}

	effectiveUptime := view.UptimePct24h
	if effectiveUptime == 0 && view.Reachable {
		effectiveUptime = 100
	}
	if chosenSample != nil {
		view.StabilityScore, view.StabilityGrade = model.ScoreStability(
			effectiveUptime, view.EffectiveMs, view.EffectiveJitterMs, view.EffectiveLossPct, 0, detourCount,
		)
	} else {
		view.StabilityScore = 0
		view.StabilityGrade = model.GradePoor
	}

	return view
}

func buildReportNarrative(r *model.StabilitySummary) (string, []string) {
	if r.ServerCount == 0 || r.TotalSamples == 0 {
		return "所选时间窗口内暂无有效监测样本，请确认后台持续监测已开启且探针节点在线。", []string{
			"检查管理后台运行总控中的全局持续监测开关与探针在线状态。",
		}
	}

	summary := fmt.Sprintf(
		"在 %s 统计周期内（视角：%s），共监测 %d 台服务器，采集 %d 次有效样本；整体在线率 %.2f%%，平均延迟 %.1f ms（P95 %.1f ms），平均丢包 %.2f%%，综合稳定性评分 %.1f。",
		r.Range, r.ProbeNodeName, r.ServerCount, r.TotalSamples,
		r.OverallUptimePct, r.OverallAvgLatencyMs, r.OverallP95LatencyMs, r.OverallAvgLossPct, r.StabilityScore,
	)

	var recs []string
	if r.TotalOutages > 0 {
		recs = append(recs, fmt.Sprintf("周期内检测到 %d 次中断事件，建议核查最差服务器 %s（评分 %.1f）的链路稳定性与主机负载。", r.TotalOutages, r.WorstServerName, r.WorstServerScore))
	}
	if r.TotalRouteChanges > 0 {
		recs = append(recs, fmt.Sprintf("监测到 %d 次路由路径漂移，建议在详情抽屉核对各探针点的逐跳 Traceroute 记录。", r.TotalRouteChanges))
	}
	if r.OverallAvgLossPct >= 2.0 {
		recs = append(recs, fmt.Sprintf("整体平均丢包率为 %.2f%%，建议排查高峰时段跨网出口拥塞或切换更优骨干线路。", r.OverallAvgLossPct))
	}
	if len(recs) == 0 {
		recs = append(recs, "全部监测目标运行平稳，延迟与丢包处于健康区间，可继续保持当前探测周期与告警阈值。")
	}
	return summary, recs
}

func scanTracerouteSnapshot(sc rowScanner) (model.TracerouteSnapshot, error) {
	var tr model.TracerouteSnapshot
	var hopsJSON, pathJSON, carrierJSON string
	var isDetour int
	if err := sc.Scan(
		&tr.ID, &tr.ServerID, &tr.ProbeNodeID, &tr.TsUnix, &tr.ResolvedIP,
		&tr.EntryCountry, &tr.EntryCountryName, &tr.EntryASN, &tr.EntryOrg,
		&tr.HopCount, &hopsJSON, &pathJSON, &carrierJSON,
		&tr.PrimaryCarrier, &isDetour, &tr.DetourReason, &tr.PathSignature,
	); err != nil {
		return model.TracerouteSnapshot{}, err
	}
	return finalizeScannedTraceroute(tr, hopsJSON, pathJSON, carrierJSON, isDetour), nil
}

func scanTracerouteSnapshotWithCity(sc rowScanner) (model.TracerouteSnapshot, error) {
	var tr model.TracerouteSnapshot
	var hopsJSON, pathJSON, carrierJSON string
	var isDetour int
	if err := sc.Scan(
		&tr.ID, &tr.ServerID, &tr.ProbeNodeID, &tr.TsUnix, &tr.ResolvedIP,
		&tr.EntryCountry, &tr.EntryCountryName, &tr.EntryCity, &tr.EntryASN, &tr.EntryOrg,
		&tr.HopCount, &hopsJSON, &pathJSON, &carrierJSON,
		&tr.PrimaryCarrier, &isDetour, &tr.DetourReason, &tr.PathSignature,
	); err != nil {
		return model.TracerouteSnapshot{}, err
	}
	return finalizeScannedTraceroute(tr, hopsJSON, pathJSON, carrierJSON, isDetour), nil
}

func finalizeScannedTraceroute(tr model.TracerouteSnapshot, hopsJSON, pathJSON, carrierJSON string, isDetour int) model.TracerouteSnapshot {
	tr.IsDetour = intToBool(isDetour)
	tr.Timestamp = unixToRFC3339(tr.TsUnix)
	if hopsJSON != "" {
		_ = json.Unmarshal([]byte(hopsJSON), &tr.Hops)
	}
	if pathJSON != "" {
		_ = json.Unmarshal([]byte(pathJSON), &tr.CountryPath)
	}
	if carrierJSON != "" {
		_ = json.Unmarshal([]byte(carrierJSON), &tr.CarrierTags)
	}
	return tr
}

func scanHostMetric(sc rowScanner) (model.HostMetric, error) {
	var m model.HostMetric
	var memU, memT, swapU, swapT, diskU, diskT, rxB, txB, rxT, txT, up int64
	if err := sc.Scan(
		&m.ID, &m.NodeID, &m.TsUnix, &m.CPUPct, &m.Load1, &m.Load5, &m.Load15,
		&memU, &memT, &swapU, &swapT, &diskU, &diskT,
		&rxB, &txB, &rxT, &txT, &m.TCPConns, &up,
	); err != nil {
		return model.HostMetric{}, err
	}
	m.MemUsed = uint64(maxInt64(0, memU))
	m.MemTotal = uint64(maxInt64(0, memT))
	m.SwapUsed = uint64(maxInt64(0, swapU))
	m.SwapTotal = uint64(maxInt64(0, swapT))
	m.DiskUsed = uint64(maxInt64(0, diskU))
	m.DiskTotal = uint64(maxInt64(0, diskT))
	m.NetRxBps = uint64(maxInt64(0, rxB))
	m.NetTxBps = uint64(maxInt64(0, txB))
	m.NetRxTotal = uint64(maxInt64(0, rxT))
	m.NetTxTotal = uint64(maxInt64(0, txT))
	m.UptimeSec = uint64(maxInt64(0, up))
	m.Timestamp = unixToRFC3339(m.TsUnix)
	return m, nil
}

func computeBucketSizeSec(fromUnix, toUnix int64, maxPoints int, minStep int64) int64 {
	if minStep < 1 {
		minStep = 1
	}
	span := toUnix - fromUnix
	if span <= 0 || maxPoints <= 0 {
		return minStep
	}
	ideal := span / int64(maxPoints)
	if ideal <= minStep {
		return minStep
	}
	// Round up to a clean multiple of minStep.
	rem := ideal % minStep
	if rem > 0 {
		ideal += minStep - rem
	}
	return ideal
}

func percentileFloat64(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	return percentileSorted(cp, p)
}

func percentileSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
