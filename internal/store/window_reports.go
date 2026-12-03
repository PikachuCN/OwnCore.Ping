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
	_ "time/tzdata"

	"owncore.ping/internal/model"
)

const defaultReportTimezone = "Asia/Shanghai"

// LoadReportLocation resolves an IANA timezone name for window report aggregation.
// Empty or unknown timezones fall back to Asia/Shanghai (and finally fixed CST+08:00).
func LoadReportLocation(tz string) (*time.Location, string) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = defaultReportTimezone
	}
	if loc, err := time.LoadLocation(tz); err == nil && loc != nil {
		return loc, tz
	}
	if loc, err := time.LoadLocation(defaultReportTimezone); err == nil && loc != nil {
		return loc, defaultReportTimezone
	}
	return time.FixedZone("CST", 8*3600), defaultReportTimezone
}

// ResolveWindowBounds computes the half-open Unix timestamp interval [fromUnix, toUnix)
// and weekend flag for win on reportDate ("YYYY-MM-DD") in loc.
// For cross-midnight windows (e.g. 23:00-02:00), reportDate is the start date and toUnix falls on the next day.
func ResolveWindowBounds(win model.ReportTimeWindow, reportDate string, loc *time.Location) (fromUnix, toUnix int64, isWeekend bool, err error) {
	if loc == nil {
		loc, _ = LoadReportLocation("")
	}
	dateStr := strings.TrimSpace(reportDate)
	day, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil {
		return 0, 0, false, fmt.Errorf("invalid reportDate %q (expected YYYY-MM-DD): %w", reportDate, err)
	}

	startMin := win.StartMinute
	endMin := win.EndMinute
	if strings.TrimSpace(win.StartTime) != "" && strings.TrimSpace(win.EndTime) != "" && startMin == 0 && endMin == 0 {
		sMin, sErr := model.ParseTimeOfDay(win.StartTime, false)
		if sErr != nil {
			return 0, 0, false, fmt.Errorf("invalid window startTime: %w", sErr)
		}
		eMin, eErr := model.ParseTimeOfDay(win.EndTime, true)
		if eErr != nil {
			return 0, 0, false, fmt.Errorf("invalid window endTime: %w", eErr)
		}
		if eMin == 0 && sMin > 0 {
			eMin = 1440
		}
		startMin = sMin
		endMin = eMin
	}
	if startMin < 0 || startMin >= 1440 {
		return 0, 0, false, fmt.Errorf("window startMinute %d out of range", startMin)
	}
	if endMin < 0 || endMin > 1440 {
		return 0, 0, false, fmt.Errorf("window endMinute %d out of range", endMin)
	}
	if startMin == endMin {
		return 0, 0, false, errors.New("window startMinute and endMinute cannot be equal")
	}

	wd := day.Weekday()
	isWeekend = wd == time.Saturday || wd == time.Sunday

	fromTime := time.Date(day.Year(), day.Month(), day.Day(), startMin/60, startMin%60, 0, 0, loc)
	var toTime time.Time
	switch {
	case endMin == 1440:
		toTime = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc)
	case endMin < startMin:
		toTime = time.Date(day.Year(), day.Month(), day.Day()+1, endMin/60, endMin%60, 0, 0, loc)
	default:
		toTime = time.Date(day.Year(), day.Month(), day.Day(), endMin/60, endMin%60, 0, 0, loc)
	}
	if toTime.Unix() <= fromTime.Unix() {
		return 0, 0, false, errors.New("resolved window end time must be after start time")
	}
	return fromTime.Unix(), toTime.Unix(), isWeekend, nil
}

// ListReportTimeWindows returns configured time windows ordered by sort_order then created_at.
func (s *Store) ListReportTimeWindows(ctx context.Context, enabledOnly bool) ([]model.ReportTimeWindow, error) {
	query := `
SELECT id, name, slug, start_minute, end_minute, is_baseline, enabled,
       auto_archive, auto_notify, channel_ids_json, probe_scope, probe_node_ids_json,
       sort_order, created_at, updated_at
FROM report_time_windows`
	if enabledOnly {
		query += ` WHERE enabled = 1`
	}
	query += ` ORDER BY sort_order ASC, created_at ASC`

	rows, err := s.readDB.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list report time windows: %w", err)
	}
	defer rows.Close()

	out := make([]model.ReportTimeWindow, 0)
	for rows.Next() {
		w, scanErr := scanReportTimeWindow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// GetReportTimeWindow fetches a single report time window by ID.
func (s *Store) GetReportTimeWindow(ctx context.Context, id string) (*model.ReportTimeWindow, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, name, slug, start_minute, end_minute, is_baseline, enabled,
       auto_archive, auto_notify, channel_ids_json, probe_scope, probe_node_ids_json,
       sort_order, created_at, updated_at
FROM report_time_windows
WHERE id = ?`, strings.TrimSpace(id))

	w, err := scanReportTimeWindow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get report time window %s: %w", id, err)
	}
	return &w, nil
}

// CreateReportTimeWindow creates a new time window, enforcing single baseline exclusivity when IsBaseline is true.
func (s *Store) CreateReportTimeWindow(ctx context.Context, w model.ReportTimeWindow) (model.ReportTimeWindow, error) {
	norm, err := w.Normalize()
	if err != nil {
		return model.ReportTimeWindow{}, err
	}
	if norm.ID == "" {
		norm.ID = newID("win")
	}
	nowStr := nowRFC3339()
	norm.CreatedAt = nowStr
	norm.UpdatedAt = nowStr

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return model.ReportTimeWindow{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if norm.IsBaseline {
		if _, err := tx.ExecContext(ctx, `UPDATE report_time_windows SET is_baseline = 0, updated_at = ? WHERE is_baseline = 1`, nowStr); err != nil {
			return model.ReportTimeWindow{}, fmt.Errorf("clear previous baseline window: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `
INSERT INTO report_time_windows (
	id, name, slug, start_minute, end_minute, is_baseline, enabled,
	auto_archive, auto_notify, channel_ids_json, probe_scope, probe_node_ids_json,
	sort_order, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		norm.ID, norm.Name, norm.Slug, norm.StartMinute, norm.EndMinute,
		boolToInt(norm.IsBaseline), boolToInt(norm.Enabled),
		boolToInt(norm.AutoArchive), boolToInt(norm.AutoNotify),
		marshalJSONOrDefault(norm.ChannelIDs, "[]"),
		norm.ProbeScope,
		marshalJSONOrDefault(norm.ProbeNodeIDs, "[]"),
		norm.SortOrder, norm.CreatedAt, norm.UpdatedAt,
	); err != nil {
		return model.ReportTimeWindow{}, fmt.Errorf("insert report time window %s: %w", norm.ID, err)
	}

	if err := tx.Commit(); err != nil {
		return model.ReportTimeWindow{}, err
	}
	return norm, nil
}

// UpdateReportTimeWindow updates an existing time window, maintaining baseline exclusivity in the same transaction.
func (s *Store) UpdateReportTimeWindow(ctx context.Context, w model.ReportTimeWindow) (model.ReportTimeWindow, error) {
	id := strings.TrimSpace(w.ID)
	if id == "" {
		return model.ReportTimeWindow{}, errors.New("window id is required")
	}
	existing, err := s.GetReportTimeWindow(ctx, id)
	if err != nil {
		return model.ReportTimeWindow{}, err
	}

	norm, err := w.Normalize()
	if err != nil {
		return model.ReportTimeWindow{}, err
	}
	norm.ID = existing.ID
	norm.CreatedAt = existing.CreatedAt
	norm.UpdatedAt = nowRFC3339()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return model.ReportTimeWindow{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if norm.IsBaseline {
		if _, err := tx.ExecContext(ctx, `UPDATE report_time_windows SET is_baseline = 0, updated_at = ? WHERE id != ? AND is_baseline = 1`, norm.UpdatedAt, norm.ID); err != nil {
			return model.ReportTimeWindow{}, fmt.Errorf("clear previous baseline window: %w", err)
		}
	}

	res, err := tx.ExecContext(ctx, `
UPDATE report_time_windows
SET name = ?, slug = ?, start_minute = ?, end_minute = ?, is_baseline = ?, enabled = ?,
    auto_archive = ?, auto_notify = ?, channel_ids_json = ?, probe_scope = ?, probe_node_ids_json = ?,
    sort_order = ?, updated_at = ?
WHERE id = ?`,
		norm.Name, norm.Slug, norm.StartMinute, norm.EndMinute,
		boolToInt(norm.IsBaseline), boolToInt(norm.Enabled),
		boolToInt(norm.AutoArchive), boolToInt(norm.AutoNotify),
		marshalJSONOrDefault(norm.ChannelIDs, "[]"),
		norm.ProbeScope,
		marshalJSONOrDefault(norm.ProbeNodeIDs, "[]"),
		norm.SortOrder, norm.UpdatedAt, norm.ID,
	)
	if err != nil {
		return model.ReportTimeWindow{}, fmt.Errorf("update report time window %s: %w", norm.ID, err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return model.ReportTimeWindow{}, ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return model.ReportTimeWindow{}, err
	}
	return norm, nil
}

// DeleteReportTimeWindow removes a configured report time window without deleting historical archived reports.
func (s *Store) DeleteReportTimeWindow(ctx context.Context, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM report_time_windows WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return fmt.Errorf("delete report time window %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanReportTimeWindow(sc rowScanner) (model.ReportTimeWindow, error) {
	var w model.ReportTimeWindow
	var isBaseline, enabled, autoArchive, autoNotify int
	var chJSON, probeJSON string
	if err := sc.Scan(
		&w.ID, &w.Name, &w.Slug, &w.StartMinute, &w.EndMinute,
		&isBaseline, &enabled, &autoArchive, &autoNotify,
		&chJSON, &w.ProbeScope, &probeJSON, &w.SortOrder,
		&w.CreatedAt, &w.UpdatedAt,
	); err != nil {
		return model.ReportTimeWindow{}, err
	}
	w.StartTime = model.FormatMinuteOfDay(w.StartMinute)
	w.EndTime = model.FormatMinuteOfDay(w.EndMinute)
	w.IsBaseline = intToBool(isBaseline)
	w.Enabled = intToBool(enabled)
	w.AutoArchive = intToBool(autoArchive)
	w.AutoNotify = intToBool(autoNotify)
	w.ChannelIDs = []string{}
	if chJSON != "" {
		_ = json.Unmarshal([]byte(chJSON), &w.ChannelIDs)
	}
	if w.ChannelIDs == nil {
		w.ChannelIDs = []string{}
	}
	w.ProbeNodeIDs = []string{}
	if probeJSON != "" {
		_ = json.Unmarshal([]byte(probeJSON), &w.ProbeNodeIDs)
	}
	if w.ProbeNodeIDs == nil {
		w.ProbeNodeIDs = []string{}
	}
	return w, nil
}

// TimeWindowAnalysisQuery specifies filters for real-time time-window ping comparison.
type TimeWindowAnalysisQuery struct {
	ProbeNodeID   string
	Range         string
	DayType       string
	GroupName     string
	ServerID      string
	IncludeHidden bool
}

type windowStatAccum struct {
	sampleCount    int
	okCount        int
	okWithLatCount int
	isRollup       bool
	latencies      []float64
	p95Vals        []float64
	weightedMs     float64
	weightedJit    float64
	weightedLoss   float64
	minMs          float64
	maxMs          float64
	outageCount    int
	routeChanges   int
	detourCount    int
	prevOkByKey    map[samplePairKey]bool
	seenByKey      map[samplePairKey]bool
}

func newWindowStatAccum() *windowStatAccum {
	return &windowStatAccum{
		minMs:       math.MaxFloat64,
		prevOkByKey: make(map[samplePairKey]bool),
		seenByKey:   make(map[samplePairKey]bool),
	}
}

func (a *windowStatAccum) addRaw(serverID, probeNodeID string, effMs, effJitter, effLoss float64, reachable bool) {
	a.sampleCount++
	a.weightedLoss += effLoss
	pk := samplePairKey{serverID: serverID, probeNodeID: probeNodeID}
	if reachable {
		a.okCount++
		a.weightedJit += effJitter
		if effMs > 0 {
			a.okWithLatCount++
			a.latencies = append(a.latencies, effMs)
			a.weightedMs += effMs
			if effMs < a.minMs {
				a.minMs = effMs
			}
			if effMs > a.maxMs {
				a.maxMs = effMs
			}
		}
	} else {
		if !a.seenByKey[pk] || a.prevOkByKey[pk] {
			a.outageCount++
		}
	}
	a.seenByKey[pk] = true
	a.prevOkByKey[pk] = reachable
}

func (a *windowStatAccum) addRollup(serverID, probeNodeID string, sCount, okCount int, avgMs, p95Ms, maxMs, avgJitter, avgLoss float64) {
	a.isRollup = true
	a.sampleCount += sCount
	a.okCount += okCount
	a.weightedLoss += avgLoss * float64(sCount)
	pk := samplePairKey{serverID: serverID, probeNodeID: probeNodeID}
	if okCount > 0 {
		a.weightedJit += avgJitter * float64(okCount)
		if avgMs > 0 {
			a.okWithLatCount += okCount
			a.weightedMs += avgMs * float64(okCount)
			a.latencies = append(a.latencies, avgMs)
			if avgMs < a.minMs {
				a.minMs = avgMs
			}
		}
		if p95Ms > 0 {
			a.p95Vals = append(a.p95Vals, p95Ms)
		}
		if maxMs > a.maxMs {
			a.maxMs = maxMs
		}
	} else if sCount > 0 {
		if !a.seenByKey[pk] || a.prevOkByKey[pk] {
			a.outageCount++
		}
	}
	a.seenByKey[pk] = true
	a.prevOkByKey[pk] = okCount > 0
}

type finalizedStat struct {
	sampleCount      int
	okCount          int
	uptimePct        float64
	minMs            float64
	avgMs            float64
	p50Ms            float64
	p95Ms            float64
	maxMs            float64
	jitterMs         float64
	lossPct          float64
	outageCount      int
	routeChangeCount int
	detourCount      int
	score            float64
	grade            string
}

func (a *windowStatAccum) finalize() finalizedStat {
	if a == nil || a.sampleCount == 0 {
		return finalizedStat{grade: model.GradePoor}
	}
	fs := finalizedStat{
		sampleCount:      a.sampleCount,
		okCount:          a.okCount,
		uptimePct:        round2((float64(a.okCount) / float64(a.sampleCount)) * 100.0),
		lossPct:          round2(a.weightedLoss / float64(a.sampleCount)),
		outageCount:      a.outageCount,
		routeChangeCount: a.routeChanges,
		detourCount:      a.detourCount,
	}
	if a.okCount > 0 {
		fs.jitterMs = round2(a.weightedJit / float64(a.okCount))
	}
	if a.okWithLatCount > 0 {
		fs.avgMs = round2(a.weightedMs / float64(a.okWithLatCount))
	}
	if len(a.latencies) > 0 {
		sorted := make([]float64, len(a.latencies))
		copy(sorted, a.latencies)
		sort.Float64s(sorted)
		if a.minMs < math.MaxFloat64 {
			fs.minMs = round2(a.minMs)
		} else {
			fs.minMs = round2(sorted[0])
		}
		fs.p50Ms = round2(percentileSorted(sorted, 0.50))
		if a.isRollup {
			if len(a.p95Vals) > 0 {
				fs.p95Ms = round2(percentileFloat64(a.p95Vals, 0.95))
			} else {
				fs.p95Ms = round2(percentileSorted(sorted, 0.95))
			}
			fs.maxMs = round2(a.maxMs)
		} else {
			fs.p95Ms = round2(percentileSorted(sorted, 0.95))
			fs.maxMs = round2(sorted[len(sorted)-1])
		}
	}
	fs.score, fs.grade = model.ScoreStability(fs.uptimePct, fs.avgMs, fs.jitterMs, fs.lossPct, fs.routeChangeCount, fs.detourCount)
	return fs
}

type metricFeedRow struct {
	serverID    string
	probeNodeID string
	tsUnix      int64
	resolvedIP  string
	isRollup    bool
	sampleCount int
	okCount     int
	effMs       float64
	p95Ms       float64
	maxMs       float64
	effJitter   float64
	effLoss     float64
	reachable   bool
}

func (s *Store) loadMetricsRawRange(
	ctx context.Context,
	probeNodeID, serverID string,
	fromUnix, toUnix int64,
	inclusiveEnd bool,
) ([]metricFeedRow, error) {
	op := "<"
	if inclusiveEnd {
		op = "<="
	}
	query := fmt.Sprintf(`
SELECT server_id, probe_node_id, ts_unix, resolved_ip, effective_ms, effective_jitter_ms, effective_loss_pct, reachable
FROM probe_samples
WHERE ts_unix >= ? AND ts_unix %s ?`, op)
	args := []any{fromUnix, toUnix}
	if serverID != "" {
		query += ` AND server_id = ?`
		args = append(args, serverID)
	}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY ts_unix ASC, id ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load raw metrics range: %w", err)
	}
	defer rows.Close()

	out := make([]metricFeedRow, 0)
	for rows.Next() {
		var r metricFeedRow
		var reach int
		if err := rows.Scan(&r.serverID, &r.probeNodeID, &r.tsUnix, &r.resolvedIP, &r.effMs, &r.effJitter, &r.effLoss, &reach); err != nil {
			return nil, err
		}
		r.reachable = reach != 0
		r.sampleCount = 1
		if r.reachable {
			r.okCount = 1
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) loadMetricsRollupRange(
	ctx context.Context,
	tableName, probeNodeID, serverID string,
	fromUnix, toUnix int64,
	inclusiveEnd bool,
) ([]metricFeedRow, error) {
	if tableName != "probe_rollup_5m" && tableName != "probe_rollup_1h" {
		return nil, fmt.Errorf("invalid rollup table %q", tableName)
	}
	op := "<"
	if inclusiveEnd {
		op = "<="
	}
	query := fmt.Sprintf(`
SELECT server_id, probe_node_id, bucket_unix, sample_count, ok_count, avg_ms, p95_ms, max_ms, avg_jitter_ms, avg_loss_pct
FROM %s
WHERE bucket_unix >= ? AND bucket_unix %s ?`, tableName, op)
	args := []any{fromUnix, toUnix}
	if serverID != "" {
		query += ` AND server_id = ?`
		args = append(args, serverID)
	}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY bucket_unix ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load %s metrics range: %w", tableName, err)
	}
	defer rows.Close()

	out := make([]metricFeedRow, 0)
	for rows.Next() {
		var r metricFeedRow
		if err := rows.Scan(&r.serverID, &r.probeNodeID, &r.tsUnix, &r.sampleCount, &r.okCount,
			&r.effMs, &r.p95Ms, &r.maxMs, &r.effJitter, &r.effLoss); err != nil {
			return nil, err
		}
		r.isRollup = true
		r.reachable = r.okCount > 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func filterFeedRowsByServerMap(rows []metricFeedRow, allowed map[string]struct{}) []metricFeedRow {
	if len(rows) == 0 || len(allowed) == 0 {
		return nil
	}
	out := make([]metricFeedRow, 0, len(rows))
	for _, r := range rows {
		if _, ok := allowed[r.serverID]; ok {
			out = append(out, r)
		}
	}
	return out
}

func (s *Store) loadTieredFeedRows(
	ctx context.Context,
	probeNodeID, serverID string,
	allowed map[string]struct{},
	fromUnix, toUnix int64,
	inclusiveEnd bool,
	preferRaw bool,
) ([]metricFeedRow, error) {
	span := toUnix - fromUnix
	var order []string
	switch {
	case preferRaw || span <= 48*3600:
		order = []string{"raw", "probe_rollup_5m", "probe_rollup_1h"}
	case span <= 14*86400:
		order = []string{"probe_rollup_5m", "raw", "probe_rollup_1h"}
	default:
		order = []string{"probe_rollup_1h", "probe_rollup_5m", "raw"}
	}

	for _, tier := range order {
		var rows []metricFeedRow
		var err error
		if tier == "raw" {
			rows, err = s.loadMetricsRawRange(ctx, probeNodeID, serverID, fromUnix, toUnix, inclusiveEnd)
		} else {
			rows, err = s.loadMetricsRollupRange(ctx, tier, probeNodeID, serverID, fromUnix, toUnix, inclusiveEnd)
		}
		if err != nil {
			return nil, err
		}
		filtered := filterFeedRowsByServerMap(rows, allowed)
		if len(filtered) > 0 {
			return filtered, nil
		}
	}
	return nil, nil
}

func matchesDayType(localTime time.Time, dayType string) bool {
	wd := localTime.Weekday()
	isWknd := wd == time.Saturday || wd == time.Sunday
	switch dayType {
	case model.DayTypeWeekday:
		return !isWknd
	case model.DayTypeWeekend:
		return isWknd
	default:
		return true
	}
}

func windowDateForTimestamp(w model.ReportTimeWindow, localTime time.Time) string {
	minute := localTime.Hour()*60 + localTime.Minute()
	if w.IsCrossMidnight() && minute < w.EndMinute {
		return localTime.AddDate(0, 0, -1).Format("2006-01-02")
	}
	return localTime.Format("2006-01-02")
}

func deltaSeverityRank(sev string) int {
	switch sev {
	case model.DeltaSeverityDegraded:
		return 3
	case model.DeltaSeverityElevated:
		return 2
	case model.DeltaSeverityStable:
		return 1
	case model.DeltaSeverityImproved:
		return 0
	default:
		return 1
	}
}

func (s *Store) resolveProbeDisplayName(ctx context.Context, probeNodeID string) string {
	if probeNodeID == "" || probeNodeID == "all" {
		return "全部汇聚视图"
	}
	if n, err := s.GetNode(ctx, probeNodeID); err == nil && n != nil && strings.TrimSpace(n.Name) != "" {
		return n.Name
	}
	return probeNodeID
}

// BuildTimeWindowAnalysis aggregates multi-tier probe data across configured daily time windows,
// producing hourly profiles, daily window trends, baseline deltas, and per-server degradation rankings.
func (s *Store) BuildTimeWindowAnalysis(ctx context.Context, q TimeWindowAnalysisQuery) (*model.TimeWindowAnalysis, error) {
	probeNodeID := strings.TrimSpace(q.ProbeNodeID)
	if probeNodeID == "" {
		probeNodeID = "all"
	}
	rangeInput := strings.TrimSpace(q.Range)
	if rangeInput == "" {
		rangeInput = "7d"
	}
	dur, normRange := ParseRangeDuration(rangeInput)

	dayType := strings.ToLower(strings.TrimSpace(q.DayType))
	switch dayType {
	case model.DayTypeWeekday, model.DayTypeWeekend:
	default:
		dayType = model.DayTypeAll
	}
	groupName := strings.TrimSpace(q.GroupName)
	serverID := strings.TrimSpace(q.ServerID)

	settings, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	loc, tzName := LoadReportLocation(settings.ReportTimezone)

	windows, err := s.ListReportTimeWindows(ctx, true)
	if err != nil {
		return nil, err
	}
	if len(windows) == 0 {
		windows, err = s.ListReportTimeWindows(ctx, false)
		if err != nil {
			return nil, err
		}
	}
	if len(windows) == 0 {
		windows = model.DefaultReportTimeWindows()
	}

	windowOrder := make(map[string]int, len(windows))
	windowByID := make(map[string]model.ReportTimeWindow, len(windows))
	var configuredBaseline *model.ReportTimeWindow
	for idx, w := range windows {
		windowOrder[w.ID] = idx
		windowByID[w.ID] = w
		if w.IsBaseline && configuredBaseline == nil {
			cp := w
			configuredBaseline = &cp
		}
	}

	allEnabledServers, err := s.ListServers(ctx, true)
	if err != nil {
		return nil, err
	}
	if !q.IncludeHidden {
		visible := make([]model.ServerTarget, 0, len(allEnabledServers))
		for _, srv := range allEnabledServers {
			if !srv.Hidden {
				visible = append(visible, srv)
			}
		}
		allEnabledServers = visible
	}

	groupSet := make(map[string]struct{})
	for _, srv := range allEnabledServers {
		if srv.GroupName != "" {
			groupSet[srv.GroupName] = struct{}{}
		}
	}
	availableGroups := make([]string, 0, len(groupSet))
	for g := range groupSet {
		availableGroups = append(availableGroups, g)
	}
	sort.Strings(availableGroups)

	selectedServers := make([]model.ServerTarget, 0, len(allEnabledServers))
	if serverID != "" {
		found := false
		for _, srv := range allEnabledServers {
			if srv.ID == serverID {
				selectedServers = append(selectedServers, srv)
				found = true
				break
			}
		}
		if !found {
			if srv, gErr := s.GetServer(ctx, serverID); gErr == nil && srv != nil {
				if q.IncludeHidden || !srv.Hidden {
					selectedServers = append(selectedServers, *srv)
				}
			}
		}
	} else {
		for _, srv := range allEnabledServers {
			if groupName != "" && srv.GroupName != groupName {
				continue
			}
			if probeNodeID != "all" && len(srv.ProbeNodeIDs) > 0 && !containsString(srv.ProbeNodeIDs, probeNodeID) {
				continue
			}
			selectedServers = append(selectedServers, srv)
		}
	}

	allowedServerIDs := make(map[string]struct{}, len(selectedServers))
	for _, srv := range selectedServers {
		allowedServerIDs[srv.ID] = struct{}{}
	}

	now := time.Now().UTC()
	toUnix := now.Unix()
	fromUnix := toUnix - int64(dur.Seconds())

	feedRows, err := s.loadTieredFeedRows(ctx, probeNodeID, serverID, allowedServerIDs, fromUnix, toUnix, true, false)
	if err != nil {
		return nil, err
	}

	type dailyKey struct {
		date     string
		windowID string
	}

	overallAcc := newWindowStatAccum()
	hourlyAcc := make([]*windowStatAccum, 24)
	for h := 0; h < 24; h++ {
		hourlyAcc[h] = newWindowStatAccum()
	}

	globalWinAcc := make(map[string]*windowStatAccum, len(windows))
	for _, w := range windows {
		globalWinAcc[w.ID] = newWindowStatAccum()
	}
	globalDailyAcc := make(map[dailyKey]*windowStatAccum)

	srvOverallAcc := make(map[string]*windowStatAccum, len(selectedServers))
	srvWinAcc := make(map[string]map[string]*windowStatAccum, len(selectedServers))
	srvDailyAcc := make(map[string]map[dailyKey]*windowStatAccum, len(selectedServers))
	srvResolvedIP := make(map[string]string, len(selectedServers))
	for _, srv := range selectedServers {
		srvOverallAcc[srv.ID] = newWindowStatAccum()
		wMap := make(map[string]*windowStatAccum, len(windows))
		for _, w := range windows {
			wMap[w.ID] = newWindowStatAccum()
		}
		srvWinAcc[srv.ID] = wMap
		srvDailyAcc[srv.ID] = make(map[dailyKey]*windowStatAccum)
	}

	for _, r := range feedRows {
		lt := time.Unix(r.tsUnix, 0).In(loc)
		if !matchesDayType(lt, dayType) {
			continue
		}
		if r.resolvedIP != "" {
			srvResolvedIP[r.serverID] = r.resolvedIP
		}

		addTo := func(acc *windowStatAccum) {
			if r.isRollup {
				acc.addRollup(r.serverID, r.probeNodeID, r.sampleCount, r.okCount, r.effMs, r.p95Ms, r.maxMs, r.effJitter, r.effLoss)
			} else {
				acc.addRaw(r.serverID, r.probeNodeID, r.effMs, r.effJitter, r.effLoss, r.reachable)
			}
		}

		addTo(overallAcc)
		addTo(hourlyAcc[lt.Hour()])
		if acc := srvOverallAcc[r.serverID]; acc != nil {
			addTo(acc)
		}

		minuteOfDay := lt.Hour()*60 + lt.Minute()
		for _, w := range windows {
			if !w.ContainsMinute(minuteOfDay) {
				continue
			}
			addTo(globalWinAcc[w.ID])
			if wMap := srvWinAcc[r.serverID]; wMap != nil {
				addTo(wMap[w.ID])
			}
			dk := dailyKey{date: windowDateForTimestamp(w, lt), windowID: w.ID}
			gda := globalDailyAcc[dk]
			if gda == nil {
				gda = newWindowStatAccum()
				globalDailyAcc[dk] = gda
			}
			addTo(gda)

			if sdaMap := srvDailyAcc[r.serverID]; sdaMap != nil {
				sda := sdaMap[dk]
				if sda == nil {
					sda = newWindowStatAccum()
					sdaMap[dk] = sda
				}
				addTo(sda)
			}
		}
	}

	// Enrich route change / detour counts per window and server geo/carrier metadata.
	srvLatestTrace, err := s.applyTracesToWindowAccums(ctx, probeNodeID, serverID, allowedServerIDs, fromUnix, toUnix, true, loc, dayType, windows, globalWinAcc, srvWinAcc)
	if err != nil {
		return nil, err
	}
	latestTracesFallback, _ := s.loadLatestTracesMap(ctx)
	for _, srv := range selectedServers {
		if _, ok := srvLatestTrace[srv.ID]; ok {
			continue
		}
		var best *model.TracerouteSnapshot
		for pk, tr := range latestTracesFallback {
			if pk.serverID != srv.ID {
				continue
			}
			if probeNodeID != "all" && pk.probeNodeID != probeNodeID {
				continue
			}
			if best == nil || tr.TsUnix > best.TsUnix {
				cp := tr
				best = &cp
			}
		}
		if best != nil {
			srvLatestTrace[srv.ID] = best
		}
	}

	// Finalize global window buckets and compute baseline delta.
	globalStats := make(map[string]finalizedStat, len(windows))
	for _, w := range windows {
		globalStats[w.ID] = globalWinAcc[w.ID].finalize()
	}
	overallFinal := overallAcc.finalize()

	var baseWindowID string
	baseLabel := "全时段均值"
	baseStat := overallFinal
	if configuredBaseline != nil {
		if bs := globalStats[configuredBaseline.ID]; bs.sampleCount > 0 {
			baseWindowID = configuredBaseline.ID
			baseLabel = configuredBaseline.Name
			baseStat = bs
		}
	}

	windowBuckets := make([]model.WindowMetricBucket, 0, len(windows))
	for _, w := range windows {
		fs := globalStats[w.ID]
		delta := computeBucketDelta(baseLabel, fs, baseStat)
		windowBuckets = append(windowBuckets, finalizedToBucket(w, fs, delta))
	}

	// Build 24-hour profile (0..23).
	hourlyProfile := make([]model.HourlyProfilePoint, 0, 24)
	for h := 0; h < 24; h++ {
		fs := hourlyAcc[h].finalize()
		var winID, winName string
		for _, w := range windows {
			if w.ContainsMinute(h * 60) {
				winID = w.ID
				winName = w.Name
				break
			}
		}
		hourlyProfile = append(hourlyProfile, model.HourlyProfilePoint{
			Hour:        h,
			Label:       fmt.Sprintf("%02d:00", h),
			WindowID:    winID,
			WindowName:  winName,
			SampleCount: fs.sampleCount,
			AvgMs:       fs.avgMs,
			P95Ms:       fs.p95Ms,
			MaxMs:       fs.maxMs,
			JitterMs:    fs.jitterMs,
			LossPct:     fs.lossPct,
			UptimePct:   fs.uptimePct,
		})
	}

	// Build sorted global DailyTrends.
	dailyTrends := buildDailyTrendSlice(globalDailyAcc, windowByID, windowOrder)

	// Build per-server window breakdowns.
	serverBreakdowns := make([]model.ServerWindowBreakdown, 0, len(selectedServers))
	for _, srv := range selectedServers {
		sOverall := srvOverallAcc[srv.ID].finalize()
		sWinStats := make(map[string]finalizedStat, len(windows))
		for _, w := range windows {
			sWinStats[w.ID] = srvWinAcc[srv.ID][w.ID].finalize()
		}

		srvBaseID := ""
		srvBaseLabel := "全时段均值"
		srvBaseStat := sOverall
		if configuredBaseline != nil {
			if bs := sWinStats[configuredBaseline.ID]; bs.sampleCount > 0 {
				srvBaseID = configuredBaseline.ID
				srvBaseLabel = configuredBaseline.Name
				srvBaseStat = bs
			}
		}

		srvBuckets := make([]model.WindowMetricBucket, 0, len(windows))
		var worstBucket *model.WindowMetricBucket
		for _, w := range windows {
			fs := sWinStats[w.ID]
			delta := computeBucketDelta(srvBaseLabel, fs, srvBaseStat)
			bucket := finalizedToBucket(w, fs, delta)
			srvBuckets = append(srvBuckets, bucket)
		}

		// Select worst degraded non-baseline window (fallback to any window with samples).
		for i := range srvBuckets {
			b := &srvBuckets[i]
			if b.SampleCount == 0 || !b.VsBaseline.Available {
				continue
			}
			if srvBaseID != "" && b.WindowID == srvBaseID {
				continue
			}
			if worstBucket == nil || isMoreDegradedDelta(b.VsBaseline, worstBucket.VsBaseline) {
				worstBucket = b
			}
		}
		if worstBucket == nil {
			for i := range srvBuckets {
				b := &srvBuckets[i]
				if b.SampleCount == 0 {
					continue
				}
				if worstBucket == nil || isMoreDegradedDelta(b.VsBaseline, worstBucket.VsBaseline) {
					worstBucket = b
				}
			}
		}

		bd := model.ServerWindowBreakdown{
			ServerID:         srv.ID,
			ServerName:       srv.Name,
			GroupName:        srv.GroupName,
			Hidden:           q.IncludeHidden && srv.Hidden,
			Host:             srv.Host,
			ResolvedIP:       srvResolvedIP[srv.ID],
			TCPPort:          srv.TCPPort,
			BaselineWindowID: srvBaseID,
			BaselineAvgMs:    srvBaseStat.avgMs,
			WorstSeverity:    model.DeltaSeverityStable,
			Windows:          srvBuckets,
			DailyTrends:      buildDailyTrendSlice(srvDailyAcc[srv.ID], windowByID, windowOrder),
		}
		if tr := srvLatestTrace[srv.ID]; tr != nil {
			bd.EntryCountry = tr.EntryCountry
			bd.EntryCountryName = tr.EntryCountryName
			bd.PrimaryCarrier = tr.PrimaryCarrier
			if bd.ResolvedIP == "" {
				bd.ResolvedIP = tr.ResolvedIP
			}
		}
		if worstBucket != nil {
			bd.WorstWindowID = worstBucket.WindowID
			bd.WorstWindowName = worstBucket.WindowName
			bd.WorstDeltaAvgMs = worstBucket.VsBaseline.AvgMsDelta
			bd.WorstDeltaPct = worstBucket.VsBaseline.AvgMsPct
			bd.WorstSeverity = worstBucket.VsBaseline.Severity
		}
		serverBreakdowns = append(serverBreakdowns, bd)
	}

	sort.SliceStable(serverBreakdowns, func(i, j int) bool {
		if serverBreakdowns[i].WorstDeltaPct != serverBreakdowns[j].WorstDeltaPct {
			return serverBreakdowns[i].WorstDeltaPct > serverBreakdowns[j].WorstDeltaPct
		}
		if serverBreakdowns[i].WorstDeltaAvgMs != serverBreakdowns[j].WorstDeltaAvgMs {
			return serverBreakdowns[i].WorstDeltaAvgMs > serverBreakdowns[j].WorstDeltaAvgMs
		}
		return serverBreakdowns[i].ServerName < serverBreakdowns[j].ServerName
	})

	analysis := &model.TimeWindowAnalysis{
		Range:            normRange,
		DayType:          dayType,
		GroupName:        groupName,
		ServerID:         serverID,
		ProbeNodeID:      probeNodeID,
		ProbeNodeName:    s.resolveProbeDisplayName(ctx, probeNodeID),
		Timezone:         tzName,
		BaselineWindowID: baseWindowID,
		BaselineLabel:    baseLabel,
		GeneratedAt:      now.Format(time.RFC3339),
		FromUnix:         fromUnix,
		ToUnix:           toUnix,
		AvailableGroups:  availableGroups,
		TotalSamples:     overallFinal.sampleCount,
		ServerCount:      len(serverBreakdowns),
		Windows:          windowBuckets,
		HourlyProfile:    hourlyProfile,
		DailyTrends:      dailyTrends,
		Servers:          serverBreakdowns,
	}
	analysis.Summary, analysis.Recommendations = buildTimeWindowAnalysisNarrative(analysis)
	return analysis, nil
}

func (s *Store) applyTracesToWindowAccums(
	ctx context.Context,
	probeNodeID, serverID string,
	allowed map[string]struct{},
	fromUnix, toUnix int64,
	inclusiveEnd bool,
	loc *time.Location,
	dayType string,
	windows []model.ReportTimeWindow,
	globalWinAcc map[string]*windowStatAccum,
	srvWinAcc map[string]map[string]*windowStatAccum,
) (map[string]*model.TracerouteSnapshot, error) {
	op := "<"
	if inclusiveEnd {
		op = "<="
	}
	query := fmt.Sprintf(`
SELECT id, server_id, probe_node_id, ts_unix, resolved_ip,
       entry_country, entry_country_name, entry_city, entry_asn, entry_org,
       hop_count, country_path_json, carrier_tags_json,
       primary_carrier, is_detour, detour_reason, path_signature
FROM traceroute_snapshots
WHERE ts_unix >= ? AND ts_unix %s ?`, op)
	args := []any{fromUnix, toUnix}
	if serverID != "" {
		query += ` AND server_id = ?`
		args = append(args, serverID)
	}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY ts_unix ASC, id ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load traces for time window analysis: %w", err)
	}
	defer rows.Close()

	latestRaw := make(map[string]rawTraceSummary)
	lastSig := make(map[samplePairKey]string)
	for rows.Next() {
		item, scanErr := scanTracerouteSummaryNoHops(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		snap := item.snap
		if _, ok := allowed[snap.ServerID]; !ok {
			continue
		}
		lt := time.Unix(snap.TsUnix, 0).In(loc)
		if !matchesDayType(lt, dayType) {
			continue
		}
		latestRaw[snap.ServerID] = item

		changed := false
		pk := samplePairKey{serverID: snap.ServerID, probeNodeID: snap.ProbeNodeID}
		if snap.PathSignature != "" {
			if prev, exists := lastSig[pk]; exists && prev != "" && prev != snap.PathSignature {
				changed = true
			}
			lastSig[pk] = snap.PathSignature
		}

		minuteOfDay := lt.Hour()*60 + lt.Minute()
		for _, w := range windows {
			if !w.ContainsMinute(minuteOfDay) {
				continue
			}
			if changed {
				globalWinAcc[w.ID].routeChanges++
				if wMap := srvWinAcc[snap.ServerID]; wMap != nil {
					wMap[w.ID].routeChanges++
				}
			}
			if snap.IsDetour {
				globalWinAcc[w.ID].detourCount++
				if wMap := srvWinAcc[snap.ServerID]; wMap != nil {
					wMap[w.ID].detourCount++
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	latestByServer := make(map[string]*model.TracerouteSnapshot, len(latestRaw))
	for srvID, raw := range latestRaw {
		fin := raw.finalize()
		latestByServer[srvID] = &fin
	}
	return latestByServer, nil
}

func computeBucketDelta(refLabel string, cur, ref finalizedStat) model.MetricDelta {
	if cur.sampleCount <= 0 || ref.sampleCount <= 0 {
		return model.MetricDelta{
			Available:      false,
			ReferenceLabel: refLabel,
			Severity:       model.DeltaSeverityStable,
		}
	}
	return model.ComputeMetricDelta(
		refLabel,
		cur.avgMs, cur.p95Ms, cur.jitterMs, cur.lossPct, cur.uptimePct, cur.score,
		ref.avgMs, ref.p95Ms, ref.jitterMs, ref.lossPct, ref.uptimePct, ref.score,
		ref.sampleCount,
	)
}

func finalizedToBucket(w model.ReportTimeWindow, fs finalizedStat, delta model.MetricDelta) model.WindowMetricBucket {
	return model.WindowMetricBucket{
		WindowID:         w.ID,
		WindowName:       w.Name,
		StartTime:        w.StartTime,
		EndTime:          w.EndTime,
		IsBaseline:       w.IsBaseline,
		SampleCount:      fs.sampleCount,
		OkCount:          fs.okCount,
		UptimePct:        fs.uptimePct,
		LatencyMinMs:     fs.minMs,
		LatencyAvgMs:     fs.avgMs,
		LatencyP50Ms:     fs.p50Ms,
		LatencyP95Ms:     fs.p95Ms,
		LatencyMaxMs:     fs.maxMs,
		JitterAvgMs:      fs.jitterMs,
		LossAvgPct:       fs.lossPct,
		OutageCount:      fs.outageCount,
		RouteChangeCount: fs.routeChangeCount,
		DetourCount:      fs.detourCount,
		StabilityScore:   fs.score,
		StabilityGrade:   fs.grade,
		VsBaseline:       delta,
	}
}

func isMoreDegradedDelta(a, b model.MetricDelta) bool {
	ra := deltaSeverityRank(a.Severity)
	rb := deltaSeverityRank(b.Severity)
	if ra != rb {
		return ra > rb
	}
	if a.AvgMsPct != b.AvgMsPct {
		return a.AvgMsPct > b.AvgMsPct
	}
	if a.AvgMsDelta != b.AvgMsDelta {
		return a.AvgMsDelta > b.AvgMsDelta
	}
	return a.LossPctDelta > b.LossPctDelta
}

func buildDailyTrendSlice[K ~struct {
	date     string
	windowID string
}](dailyMap map[K]*windowStatAccum, windowByID map[string]model.ReportTimeWindow, windowOrder map[string]int) []model.DailyWindowTrendPoint {
	type item struct {
		date     string
		windowID string
		acc      *windowStatAccum
	}
	items := make([]item, 0, len(dailyMap))
	for k, acc := range dailyMap {
		if acc == nil || acc.sampleCount == 0 {
			continue
		}
		kv := struct {
			date     string
			windowID string
		}(k)
		items = append(items, item{date: kv.date, windowID: kv.windowID, acc: acc})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].date != items[j].date {
			return items[i].date < items[j].date
		}
		return windowOrder[items[i].windowID] < windowOrder[items[j].windowID]
	})

	out := make([]model.DailyWindowTrendPoint, 0, len(items))
	for _, it := range items {
		fs := it.acc.finalize()
		winName := it.windowID
		if w, ok := windowByID[it.windowID]; ok {
			winName = w.Name
		}
		out = append(out, model.DailyWindowTrendPoint{
			Date:           it.date,
			WindowID:       it.windowID,
			WindowName:     winName,
			AvgMs:          fs.avgMs,
			P95Ms:          fs.p95Ms,
			JitterMs:       fs.jitterMs,
			LossPct:        fs.lossPct,
			UptimePct:      fs.uptimePct,
			StabilityScore: fs.score,
			SampleCount:    fs.sampleCount,
		})
	}
	return out
}

func buildTimeWindowAnalysisNarrative(a *model.TimeWindowAnalysis) (string, []string) {
	if a.TotalSamples == 0 || a.ServerCount == 0 {
		return "所选统计范围与筛选条件下暂无有效监测样本，请确认后台持续监测已开启或放宽筛选条件。", []string{
			"核查探针节点在线状态与全局监测开关，积累多时段样本后即可自动输出高峰延迟对比分析。",
		}
	}

	var worstWin *model.WindowMetricBucket
	for i := range a.Windows {
		b := &a.Windows[i]
		if b.SampleCount == 0 || !b.VsBaseline.Available {
			continue
		}
		if a.BaselineWindowID != "" && b.WindowID == a.BaselineWindowID {
			continue
		}
		if worstWin == nil || isMoreDegradedDelta(b.VsBaseline, worstWin.VsBaseline) {
			worstWin = b
		}
	}

	dayLabel := "全部日期"
	if a.DayType == model.DayTypeWeekday {
		dayLabel = "工作日"
	} else if a.DayType == model.DayTypeWeekend {
		dayLabel = "周末"
	}

	var summary string
	if worstWin != nil {
		summary = fmt.Sprintf(
			"在近 %s（%s，视角：%s，时区：%s）共统计 %d 台服务器、%d 条有效样本。以%s（%.1f ms）为基线，%s平均延迟 %.1f ms（P95 %.1f ms），较基线变化 %+.1f%%（%+.1f ms）。",
			a.Range, dayLabel, a.ProbeNodeName, a.Timezone, a.ServerCount, a.TotalSamples,
			a.BaselineLabel, worstWin.VsBaseline.RefAvgMs,
			worstWin.WindowName, worstWin.LatencyAvgMs, worstWin.LatencyP95Ms,
			worstWin.VsBaseline.AvgMsPct, worstWin.VsBaseline.AvgMsDelta,
		)
	} else {
		summary = fmt.Sprintf(
			"在近 %s（%s，视角：%s，时区：%s）共统计 %d 台服务器、%d 条有效样本，当前仅单一时段具备数据，待更多时段采集完成后将自动计算基线对比。",
			a.Range, dayLabel, a.ProbeNodeName, a.Timezone, a.ServerCount, a.TotalSamples,
		)
	}

	recs := make([]string, 0, 4)
	if worstWin != nil && (worstWin.VsBaseline.Severity == model.DeltaSeverityDegraded || worstWin.VsBaseline.Severity == model.DeltaSeverityElevated) {
		recs = append(recs, fmt.Sprintf(
			"%s（%s-%s）存在明显高峰拥塞，平均延迟较%s上升 %+.1f%%（%+.1f ms），丢包变化 %+.2f%%，建议在高峰时段核查国际出口拥塞与备选线路。",
			worstWin.WindowName, worstWin.StartTime, worstWin.EndTime,
			a.BaselineLabel, worstWin.VsBaseline.AvgMsPct, worstWin.VsBaseline.AvgMsDelta, worstWin.VsBaseline.LossPctDelta,
		))
	}
	if len(a.Servers) > 0 {
		top := a.Servers[0]
		if top.WorstWindowName != "" && (top.WorstSeverity == model.DeltaSeverityDegraded || top.WorstSeverity == model.DeltaSeverityElevated) {
			recs = append(recs, fmt.Sprintf(
				"劣化最显著服务器为 %s，在%s较基线延迟变化 %+.1f%%（%+.1f ms），建议结合路由拓扑排查该目标高峰时段回程线路。",
				top.ServerName, top.WorstWindowName, top.WorstDeltaPct, top.WorstDeltaAvgMs,
			))
		}
	}
	for _, b := range a.Windows {
		if b.RouteChangeCount > 0 || b.DetourCount > 0 {
			recs = append(recs, fmt.Sprintf(
				"%s期间检测到 %d 次路由漂移与 %d 次绕路记录，建议核对高峰前后 Traceroute 逐跳路径差异。",
				b.WindowName, b.RouteChangeCount, b.DetourCount,
			))
			break
		}
	}
	if len(recs) == 0 {
		recs = append(recs, "各监测时段延迟与丢包变化处于平稳区间，未发现显著高峰劣化，建议维持当前探测周期与线路配置。")
	}
	return summary, recs
}

// intervalMetricsSnapshot holds aggregated overall + per-server stats for a specific [fromUnix, toUnix) interval.
type intervalMetricsSnapshot struct {
	totalSamples int
	totalOk      int
	avgMs        float64
	p95Ms        float64
	maxMs        float64
	jitterMs     float64
	lossPct      float64
	uptimePct    float64
	totalOutages int
	totalRoutes  int
	score        float64
	grade        string
	serverStats  map[string]finalizedStat
	serverOrder  []model.ServerTarget
	resolvedIPs  map[string]string
	latestTraces map[string]*model.TracerouteSnapshot
}

func (s *Store) computeIntervalWindowStats(
	ctx context.Context,
	servers []model.ServerTarget,
	probeNodeID string,
	fromUnix, toUnix int64,
	fallbackTraces map[samplePairKey]model.TracerouteSnapshot,
) (*intervalMetricsSnapshot, error) {
	allowed := make(map[string]struct{}, len(servers))
	for _, srv := range servers {
		allowed[srv.ID] = struct{}{}
	}

	feedRows, err := s.loadTieredFeedRows(ctx, probeNodeID, "", allowed, fromUnix, toUnix, false, true)
	if err != nil {
		return nil, err
	}

	srvAcc := make(map[string]*windowStatAccum, len(servers))
	resolvedIPs := make(map[string]string, len(servers))
	for _, srv := range servers {
		srvAcc[srv.ID] = newWindowStatAccum()
	}

	for _, r := range feedRows {
		acc := srvAcc[r.serverID]
		if acc == nil {
			continue
		}
		if r.resolvedIP != "" {
			resolvedIPs[r.serverID] = r.resolvedIP
		}
		if r.isRollup {
			acc.addRollup(r.serverID, r.probeNodeID, r.sampleCount, r.okCount, r.effMs, r.p95Ms, r.maxMs, r.effJitter, r.effLoss)
		} else {
			acc.addRaw(r.serverID, r.probeNodeID, r.effMs, r.effJitter, r.effLoss, r.reachable)
		}
	}

	traceStats, err := s.loadTraceWindowStatsHalfOpen(ctx, probeNodeID, fromUnix, toUnix)
	if err != nil {
		return nil, err
	}

	snap := &intervalMetricsSnapshot{
		grade:        model.GradePoor,
		serverStats:  make(map[string]finalizedStat, len(servers)),
		serverOrder:  servers,
		resolvedIPs:  resolvedIPs,
		latestTraces: make(map[string]*model.TracerouteSnapshot, len(servers)),
	}

	var (
		sumAvg, sumP95, sumJit, sumLoss, sumScore float64
		latServers, p95Servers, activeServers     int
	)

	for _, srv := range servers {
		acc := srvAcc[srv.ID]
		if ts, ok := traceStats[srv.ID]; ok {
			acc.routeChanges = ts.changeCount
			acc.detourCount = ts.detourCount
			if ts.latest != nil {
				snap.latestTraces[srv.ID] = ts.latest
				if snap.resolvedIPs[srv.ID] == "" && ts.latest.ResolvedIP != "" {
					snap.resolvedIPs[srv.ID] = ts.latest.ResolvedIP
				}
			}
		} else if len(fallbackTraces) > 0 {
			var best *model.TracerouteSnapshot
			for pk, tr := range fallbackTraces {
				if pk.serverID != srv.ID {
					continue
				}
				if probeNodeID != "all" && pk.probeNodeID != probeNodeID {
					continue
				}
				if best == nil || tr.TsUnix > best.TsUnix {
					cp := tr
					best = &cp
				}
			}
			if best != nil {
				snap.latestTraces[srv.ID] = best
				if snap.resolvedIPs[srv.ID] == "" && best.ResolvedIP != "" {
					snap.resolvedIPs[srv.ID] = best.ResolvedIP
				}
			}
		}

		fs := acc.finalize()
		snap.serverStats[srv.ID] = fs
		snap.totalSamples += fs.sampleCount
		snap.totalOk += fs.okCount
		snap.totalOutages += fs.outageCount
		snap.totalRoutes += fs.routeChangeCount
		if fs.maxMs > snap.maxMs {
			snap.maxMs = fs.maxMs
		}
		if fs.avgMs > 0 {
			sumAvg += fs.avgMs
			latServers++
		}
		if fs.p95Ms > 0 {
			sumP95 += fs.p95Ms
			p95Servers++
		}
		if fs.sampleCount > 0 {
			sumJit += fs.jitterMs
			sumLoss += fs.lossPct
			sumScore += fs.score
			activeServers++
		}
	}

	if snap.totalSamples > 0 {
		snap.uptimePct = round2((float64(snap.totalOk) / float64(snap.totalSamples)) * 100.0)
	}
	if latServers > 0 {
		snap.avgMs = round2(sumAvg / float64(latServers))
	}
	if p95Servers > 0 {
		snap.p95Ms = round2(sumP95 / float64(p95Servers))
	}
	snap.maxMs = round2(snap.maxMs)
	if activeServers > 0 {
		snap.jitterMs = round2(sumJit / float64(activeServers))
		snap.lossPct = round2(sumLoss / float64(activeServers))
		snap.score = round1(sumScore / float64(activeServers))
		snap.grade = model.GradeForScore(snap.score)
	}
	return snap, nil
}

func (s *Store) loadTraceWindowStatsHalfOpen(ctx context.Context, probeNodeID string, fromUnix, toUnix int64) (map[string]traceWindowAgg, error) {
	query := `
SELECT id, server_id, probe_node_id, ts_unix, resolved_ip,
       entry_country, entry_country_name, entry_city, entry_asn, entry_org,
       hop_count, country_path_json, carrier_tags_json,
       primary_carrier, is_detour, detour_reason, path_signature
FROM traceroute_snapshots
WHERE ts_unix >= ? AND ts_unix < ?`
	args := []any{fromUnix, toUnix}
	if probeNodeID != "" && probeNodeID != "all" {
		query += ` AND probe_node_id = ?`
		args = append(args, probeNodeID)
	}
	query += ` ORDER BY ts_unix ASC, id ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load half-open trace window stats: %w", err)
	}
	defer rows.Close()

	res := make(map[string]traceWindowAgg)
	latestRaw := make(map[string]rawTraceSummary)
	lastSig := make(map[samplePairKey]string)
	for rows.Next() {
		item, scanErr := scanTracerouteSummaryNoHops(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		snap := item.snap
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
		res[snap.ServerID] = agg
		latestRaw[snap.ServerID] = item
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for srvID, raw := range latestRaw {
		agg := res[srvID]
		fin := raw.finalize()
		agg.latest = &fin
		res[srvID] = agg
	}
	return res, nil
}

type refMetricSummary struct {
	samples   int
	avgMs     float64
	p95Ms     float64
	jitterMs  float64
	lossPct   float64
	uptimePct float64
	score     float64
}

type dayRefSnapshot struct {
	overall refMetricSummary
	servers map[string]refMetricSummary
}

func snapshotToDayRef(snap *intervalMetricsSnapshot) *dayRefSnapshot {
	if snap == nil || snap.totalSamples == 0 {
		return nil
	}
	dr := &dayRefSnapshot{
		overall: refMetricSummary{
			samples:   snap.totalSamples,
			avgMs:     snap.avgMs,
			p95Ms:     snap.p95Ms,
			jitterMs:  snap.jitterMs,
			lossPct:   snap.lossPct,
			uptimePct: snap.uptimePct,
			score:     snap.score,
		},
		servers: make(map[string]refMetricSummary, len(snap.serverStats)),
	}
	for srvID, fs := range snap.serverStats {
		if fs.sampleCount == 0 {
			continue
		}
		dr.servers[srvID] = refMetricSummary{
			samples:   fs.sampleCount,
			avgMs:     fs.avgMs,
			p95Ms:     fs.p95Ms,
			jitterMs:  fs.jitterMs,
			lossPct:   fs.lossPct,
			uptimePct: fs.uptimePct,
			score:     fs.score,
		}
	}
	return dr
}

func archivedReportToDayRef(rep *model.WindowReport) *dayRefSnapshot {
	if rep == nil || rep.TotalSamples == 0 {
		return nil
	}
	dr := &dayRefSnapshot{
		overall: refMetricSummary{
			samples:   rep.TotalSamples,
			avgMs:     rep.OverallAvgLatencyMs,
			p95Ms:     rep.OverallP95LatencyMs,
			jitterMs:  rep.OverallJitterMs,
			lossPct:   rep.OverallAvgLossPct,
			uptimePct: rep.OverallUptimePct,
			score:     rep.StabilityScore,
		},
		servers: make(map[string]refMetricSummary, len(rep.Servers)),
	}
	for _, st := range rep.Servers {
		if st.SampleCount == 0 {
			continue
		}
		dr.servers[st.ServerID] = refMetricSummary{
			samples:   st.SampleCount,
			avgMs:     st.LatencyAvgMs,
			p95Ms:     st.LatencyP95Ms,
			jitterMs:  st.JitterAvgMs,
			lossPct:   st.LossAvgPct,
			uptimePct: st.UptimePct,
			score:     st.StabilityScore,
		}
	}
	return dr
}

func averageDayRefs(refs []*dayRefSnapshot) *dayRefSnapshot {
	if len(refs) == 0 {
		return nil
	}
	type avgAccum struct {
		samples    int
		days       int
		avgDays    int
		p95Days    int
		sumAvg     float64
		sumP95     float64
		sumJit     float64
		sumLoss    float64
		sumUptime  float64
		sumScore   float64
	}
	add := func(acc *avgAccum, m refMetricSummary) {
		if m.samples <= 0 {
			return
		}
		acc.samples += m.samples
		acc.days++
		if m.avgMs > 0 {
			acc.sumAvg += m.avgMs
			acc.avgDays++
		}
		if m.p95Ms > 0 {
			acc.sumP95 += m.p95Ms
			acc.p95Days++
		}
		acc.sumJit += m.jitterMs
		acc.sumLoss += m.lossPct
		acc.sumUptime += m.uptimePct
		acc.sumScore += m.score
	}
	toSummary := func(acc *avgAccum) refMetricSummary {
		if acc == nil || acc.days == 0 {
			return refMetricSummary{}
		}
		out := refMetricSummary{
			samples:   acc.samples,
			jitterMs:  round2(acc.sumJit / float64(acc.days)),
			lossPct:   round2(acc.sumLoss / float64(acc.days)),
			uptimePct: round2(acc.sumUptime / float64(acc.days)),
			score:     round1(acc.sumScore / float64(acc.days)),
		}
		if acc.avgDays > 0 {
			out.avgMs = round2(acc.sumAvg / float64(acc.avgDays))
		}
		if acc.p95Days > 0 {
			out.p95Ms = round2(acc.sumP95 / float64(acc.p95Days))
		}
		return out
	}

	var overallAcc avgAccum
	srvAccs := make(map[string]*avgAccum)
	for _, r := range refs {
		if r == nil {
			continue
		}
		add(&overallAcc, r.overall)
		for srvID, sm := range r.servers {
			sa := srvAccs[srvID]
			if sa == nil {
				sa = &avgAccum{}
				srvAccs[srvID] = sa
			}
			add(sa, sm)
		}
	}
	if overallAcc.days == 0 {
		return nil
	}
	out := &dayRefSnapshot{
		overall: toSummary(&overallAcc),
		servers: make(map[string]refMetricSummary, len(srvAccs)),
	}
	for srvID, sa := range srvAccs {
		out.servers[srvID] = toSummary(sa)
	}
	return out
}

func computeRefDelta(refLabel string, curSamples int, curAvg, curP95, curJit, curLoss, curUptime, curScore float64, ref refMetricSummary) model.MetricDelta {
	if curSamples <= 0 || ref.samples <= 0 {
		return model.MetricDelta{
			Available:      false,
			ReferenceLabel: refLabel,
			Severity:       model.DeltaSeverityStable,
		}
	}
	return model.ComputeMetricDelta(
		refLabel,
		curAvg, curP95, curJit, curLoss, curUptime, curScore,
		ref.avgMs, ref.p95Ms, ref.jitterMs, ref.lossPct, ref.uptimePct, ref.score,
		ref.samples,
	)
}

// GenerateAndSaveWindowReport computes a complete archived report for (windowID, reportDate, probeNodeID)
// with dual-dimension deltas (VsBaseline, VsYesterday, Vs7dAvg) and persists it idempotently.
// For non-manual trigger sources ("auto", "backfill"), an existing report is returned as-is with created=false.
// For "manual", an existing report is recomputed and updated in place (preserving ID and createdAt).
func (s *Store) GenerateAndSaveWindowReport(
	ctx context.Context,
	windowID, reportDate, probeNodeID, triggerSource string,
) (*model.WindowReport, bool, error) {
	windowID = strings.TrimSpace(windowID)
	reportDate = strings.TrimSpace(reportDate)
	probeNodeID = strings.TrimSpace(probeNodeID)
	if probeNodeID == "" {
		probeNodeID = "all"
	}
	triggerSource = strings.TrimSpace(strings.ToLower(triggerSource))
	switch triggerSource {
	case model.WindowTriggerAuto, model.WindowTriggerBackfill, model.WindowTriggerManual:
	default:
		triggerSource = model.WindowTriggerManual
	}

	// Fast path for non-manual idempotency check.
	if triggerSource != model.WindowTriggerManual {
		if existing, err := s.getWindowReportByKey(ctx, windowID, reportDate, probeNodeID); err == nil && existing != nil {
			return existing, false, nil
		}
	}

	win, err := s.GetReportTimeWindow(ctx, windowID)
	if err != nil {
		return nil, false, err
	}

	settings, err := s.GetSettings(ctx)
	if err != nil {
		return nil, false, err
	}
	loc, tzName := LoadReportLocation(settings.ReportTimezone)

	fromUnix, toUnix, isWeekend, err := ResolveWindowBounds(*win, reportDate, loc)
	if err != nil {
		return nil, false, err
	}
	baseDay, err := time.ParseInLocation("2006-01-02", reportDate, loc)
	if err != nil {
		return nil, false, err
	}

	var servers []model.ServerTarget
	if probeNodeID == "all" {
		servers, err = s.ListServers(ctx, true)
	} else {
		servers, err = s.ListServersForProbe(ctx, probeNodeID)
	}
	if err != nil {
		return nil, false, err
	}

	fallbackTraces, _ := s.loadLatestTracesMap(ctx)
	curSnap, err := s.computeIntervalWindowStats(ctx, servers, probeNodeID, fromUnix, toUnix, fallbackTraces)
	if err != nil {
		return nil, false, err
	}

	// 1. Resolve same-day baseline reference (configured baseline window on reportDate, else same-day 24h average).
	allWindows, err := s.ListReportTimeWindows(ctx, false)
	if err != nil {
		return nil, false, err
	}
	var baselineWin *model.ReportTimeWindow
	for i := range allWindows {
		if allWindows[i].IsBaseline {
			cp := allWindows[i]
			baselineWin = &cp
			break
		}
	}

	var baselineRef *dayRefSnapshot
	baselineLabel := "当日全天均值"
	if baselineWin != nil && baselineWin.ID != win.ID {
		if bFrom, bTo, _, bErr := ResolveWindowBounds(*baselineWin, reportDate, loc); bErr == nil {
			if bSnap, sErr := s.computeIntervalWindowStats(ctx, servers, probeNodeID, bFrom, bTo, nil); sErr == nil && bSnap.totalSamples > 0 {
				baselineRef = snapshotToDayRef(bSnap)
				baselineLabel = baselineWin.Name
			}
		}
	}
	if baselineRef == nil {
		dayStart := time.Date(baseDay.Year(), baseDay.Month(), baseDay.Day(), 0, 0, 0, 0, loc).Unix()
		dayEnd := time.Date(baseDay.Year(), baseDay.Month(), baseDay.Day()+1, 0, 0, 0, 0, loc).Unix()
		if dSnap, sErr := s.computeIntervalWindowStats(ctx, servers, probeNodeID, dayStart, dayEnd, nil); sErr == nil && dSnap.totalSamples > 0 {
			baselineRef = snapshotToDayRef(dSnap)
			baselineLabel = "当日全天均值"
		}
	}

	// 2. Resolve yesterday (d=1) and prior 7-day average (d=1..7) for the same window.
	var yesterdayRef *dayRefSnapshot
	priorRefs := make([]*dayRefSnapshot, 0, 7)
	for d := 1; d <= 7; d++ {
		prevDate := baseDay.AddDate(0, 0, -d).Format("2006-01-02")
		var dr *dayRefSnapshot
		if archived, aErr := s.getWindowReportByKey(ctx, win.ID, prevDate, probeNodeID); aErr == nil && archived != nil && archived.TotalSamples > 0 {
			dr = archivedReportToDayRef(archived)
		} else if pFrom, pTo, _, bErr := ResolveWindowBounds(*win, prevDate, loc); bErr == nil {
			if pSnap, sErr := s.computeIntervalWindowStats(ctx, servers, probeNodeID, pFrom, pTo, nil); sErr == nil && pSnap.totalSamples > 0 {
				dr = snapshotToDayRef(pSnap)
			}
		}
		if dr != nil {
			if d == 1 {
				yesterdayRef = dr
			}
			priorRefs = append(priorRefs, dr)
		}
	}
	avg7dRef := averageDayRefs(priorRefs)

	// 3. Build overall deltas.
	var baseOverall, yestOverall, avg7dOverall refMetricSummary
	if baselineRef != nil {
		baseOverall = baselineRef.overall
	}
	if yesterdayRef != nil {
		yestOverall = yesterdayRef.overall
	}
	if avg7dRef != nil {
		avg7dOverall = avg7dRef.overall
	}

	overallVsBaseline := computeRefDelta(baselineLabel, curSnap.totalSamples,
		curSnap.avgMs, curSnap.p95Ms, curSnap.jitterMs, curSnap.lossPct, curSnap.uptimePct, curSnap.score, baseOverall)
	overallVsYesterday := computeRefDelta("昨日同时段", curSnap.totalSamples,
		curSnap.avgMs, curSnap.p95Ms, curSnap.jitterMs, curSnap.lossPct, curSnap.uptimePct, curSnap.score, yestOverall)
	overallVs7dAvg := computeRefDelta("近7日同时段均值", curSnap.totalSamples,
		curSnap.avgMs, curSnap.p95Ms, curSnap.jitterMs, curSnap.lossPct, curSnap.uptimePct, curSnap.score, avg7dOverall)

	// 4. Build per-server stats & deltas.
	serverStats := make([]model.WindowReportServerStat, 0, len(servers))
	var worstSrv *model.WindowReportServerStat
	for _, srv := range servers {
		fs := curSnap.serverStats[srv.ID]
		var srvBase, srvYest, srv7d refMetricSummary
		if baselineRef != nil {
			srvBase = baselineRef.servers[srv.ID]
		}
		if yesterdayRef != nil {
			srvYest = yesterdayRef.servers[srv.ID]
		}
		if avg7dRef != nil {
			srv7d = avg7dRef.servers[srv.ID]
		}

		st := model.WindowReportServerStat{
			ServerID:         srv.ID,
			ServerName:       srv.Name,
			GroupName:        srv.GroupName,
			Host:             srv.Host,
			ResolvedIP:       curSnap.resolvedIPs[srv.ID],
			TCPPort:          srv.TCPPort,
			SampleCount:      fs.sampleCount,
			OkCount:          fs.okCount,
			UptimePct:        fs.uptimePct,
			LatencyMinMs:     fs.minMs,
			LatencyAvgMs:     fs.avgMs,
			LatencyP50Ms:     fs.p50Ms,
			LatencyP95Ms:     fs.p95Ms,
			LatencyMaxMs:     fs.maxMs,
			JitterAvgMs:      fs.jitterMs,
			LossAvgPct:       fs.lossPct,
			OutageCount:      fs.outageCount,
			RouteChangeCount: fs.routeChangeCount,
			DetourCount:      fs.detourCount,
			StabilityScore:   fs.score,
			StabilityGrade:   fs.grade,
			VsBaseline:       computeRefDelta(baselineLabel, fs.sampleCount, fs.avgMs, fs.p95Ms, fs.jitterMs, fs.lossPct, fs.uptimePct, fs.score, srvBase),
			VsYesterday:      computeRefDelta("昨日同时段", fs.sampleCount, fs.avgMs, fs.p95Ms, fs.jitterMs, fs.lossPct, fs.uptimePct, fs.score, srvYest),
			Vs7dAvg:          computeRefDelta("近7日同时段均值", fs.sampleCount, fs.avgMs, fs.p95Ms, fs.jitterMs, fs.lossPct, fs.uptimePct, fs.score, srv7d),
		}
		if tr := curSnap.latestTraces[srv.ID]; tr != nil {
			st.EntryCountry = tr.EntryCountry
			st.EntryCountryName = tr.EntryCountryName
			st.PrimaryCarrier = tr.PrimaryCarrier
			if st.ResolvedIP == "" {
				st.ResolvedIP = tr.ResolvedIP
			}
		}
		serverStats = append(serverStats, st)
	}

	sort.SliceStable(serverStats, func(i, j int) bool {
		ri := deltaSeverityRank(serverStats[i].VsBaseline.Severity)
		rj := deltaSeverityRank(serverStats[j].VsBaseline.Severity)
		if ri != rj {
			return ri > rj
		}
		if serverStats[i].VsBaseline.AvgMsPct != serverStats[j].VsBaseline.AvgMsPct {
			return serverStats[i].VsBaseline.AvgMsPct > serverStats[j].VsBaseline.AvgMsPct
		}
		if serverStats[i].StabilityScore != serverStats[j].StabilityScore {
			return serverStats[i].StabilityScore < serverStats[j].StabilityScore
		}
		return serverStats[i].LatencyAvgMs > serverStats[j].LatencyAvgMs
	})

	for i := range serverStats {
		st := &serverStats[i]
		if st.SampleCount == 0 || !st.VsBaseline.Available {
			continue
		}
		if worstSrv == nil || isMoreDegradedDelta(st.VsBaseline, worstSrv.VsBaseline) {
			worstSrv = st
		}
	}

	timelineEnd := toUnix - 1
	if timelineEnd <= fromUnix {
		timelineEnd = toUnix
	}
	timeline, err := s.QueryTimeline(ctx, "", probeNodeID, fromUnix, timelineEnd, 48)
	if err != nil {
		return nil, false, err
	}
	if timeline == nil {
		timeline = []model.TimelinePoint{}
	}

	nowStr := nowRFC3339()
	report := &model.WindowReport{
		ID:                  newID("wrep"),
		WindowID:            win.ID,
		WindowName:          win.Name,
		WindowSlug:          win.Slug,
		StartTime:           win.StartTime,
		EndTime:             win.EndTime,
		Timezone:            tzName,
		ReportDate:          reportDate,
		IsWeekend:           isWeekend,
		ProbeNodeID:         probeNodeID,
		ProbeNodeName:       s.resolveProbeDisplayName(ctx, probeNodeID),
		FromUnix:            fromUnix,
		ToUnix:              toUnix,
		TriggerSource:       triggerSource,
		NotifyStatus:        model.NotifyStatusSkipped,
		ServerCount:         len(serverStats),
		TotalSamples:        curSnap.totalSamples,
		OverallUptimePct:    curSnap.uptimePct,
		OverallAvgLatencyMs: curSnap.avgMs,
		OverallP95LatencyMs: curSnap.p95Ms,
		OverallMaxLatencyMs: curSnap.maxMs,
		OverallJitterMs:     curSnap.jitterMs,
		OverallAvgLossPct:   curSnap.lossPct,
		TotalOutages:        curSnap.totalOutages,
		TotalRouteChanges:   curSnap.totalRoutes,
		StabilityScore:      curSnap.score,
		StabilityGrade:      curSnap.grade,
		VsBaseline:          overallVsBaseline,
		VsYesterday:         overallVsYesterday,
		Vs7dAvg:             overallVs7dAvg,
		Timeline:            timeline,
		Servers:             serverStats,
		CreatedAt:           nowStr,
		UpdatedAt:           nowStr,
	}
	if worstSrv != nil {
		report.WorstDegradedServerID = worstSrv.ServerID
		report.WorstDegradedServerName = worstSrv.ServerName
		report.WorstDegradedDeltaMs = worstSrv.VsBaseline.AvgMsDelta
		report.WorstDegradedDeltaPct = worstSrv.VsBaseline.AvgMsPct
	}
	report.Summary, report.Recommendations = buildWindowReportNarrative(report)

	// Persist under write lock with strict idempotency on (window_id, report_date, probe_node_id).
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var existingID, existingCreatedAt string
	checkErr := s.writeDB.QueryRowContext(ctx, `
SELECT id, created_at
FROM window_reports
WHERE window_id = ? AND report_date = ? AND probe_node_id = ?`,
		report.WindowID, report.ReportDate, report.ProbeNodeID,
	).Scan(&existingID, &existingCreatedAt)
	if checkErr != nil && !errors.Is(checkErr, sql.ErrNoRows) {
		return nil, false, fmt.Errorf("check existing window report: %w", checkErr)
	}

	existed := checkErr == nil
	if existed && triggerSource != model.WindowTriggerManual {
		existing, loadErr := s.getWindowReportTx(ctx, s.writeDB, existingID)
		if loadErr != nil {
			return nil, false, loadErr
		}
		return existing, false, nil
	}

	if existed {
		report.ID = existingID
		report.CreatedAt = existingCreatedAt
		report.UpdatedAt = nowRFC3339()
	}

	if _, err := s.writeDB.ExecContext(ctx, `
INSERT INTO window_reports (
	id, window_id, window_name, window_slug, start_time, end_time, timezone,
	report_date, is_weekend, probe_node_id, probe_node_name, from_unix, to_unix,
	trigger_source, notify_status, notify_error, server_count, total_samples,
	overall_uptime_pct, overall_avg_ms, overall_p95_ms, overall_max_ms,
	overall_jitter_ms, overall_loss_pct, total_outages, total_route_changes,
	stability_score, stability_grade, vs_baseline_json, vs_yesterday_json, vs_7d_avg_json,
	worst_server_id, worst_server_name, worst_delta_ms, worst_delta_pct,
	summary, recommendations_json, timeline_json, servers_json, created_at, updated_at
) VALUES (
	?, ?, ?, ?, ?, ?, ?,
	?, ?, ?, ?, ?, ?,
	?, ?, ?, ?, ?,
	?, ?, ?, ?,
	?, ?, ?, ?,
	?, ?, ?, ?, ?,
	?, ?, ?, ?,
	?, ?, ?, ?, ?, ?
)
ON CONFLICT(window_id, report_date, probe_node_id) DO UPDATE SET
	window_name = excluded.window_name,
	window_slug = excluded.window_slug,
	start_time = excluded.start_time,
	end_time = excluded.end_time,
	timezone = excluded.timezone,
	is_weekend = excluded.is_weekend,
	probe_node_name = excluded.probe_node_name,
	from_unix = excluded.from_unix,
	to_unix = excluded.to_unix,
	trigger_source = excluded.trigger_source,
	notify_status = excluded.notify_status,
	notify_error = excluded.notify_error,
	server_count = excluded.server_count,
	total_samples = excluded.total_samples,
	overall_uptime_pct = excluded.overall_uptime_pct,
	overall_avg_ms = excluded.overall_avg_ms,
	overall_p95_ms = excluded.overall_p95_ms,
	overall_max_ms = excluded.overall_max_ms,
	overall_jitter_ms = excluded.overall_jitter_ms,
	overall_loss_pct = excluded.overall_loss_pct,
	total_outages = excluded.total_outages,
	total_route_changes = excluded.total_route_changes,
	stability_score = excluded.stability_score,
	stability_grade = excluded.stability_grade,
	vs_baseline_json = excluded.vs_baseline_json,
	vs_yesterday_json = excluded.vs_yesterday_json,
	vs_7d_avg_json = excluded.vs_7d_avg_json,
	worst_server_id = excluded.worst_server_id,
	worst_server_name = excluded.worst_server_name,
	worst_delta_ms = excluded.worst_delta_ms,
	worst_delta_pct = excluded.worst_delta_pct,
	summary = excluded.summary,
	recommendations_json = excluded.recommendations_json,
	timeline_json = excluded.timeline_json,
	servers_json = excluded.servers_json,
	updated_at = excluded.updated_at`,
		report.ID, report.WindowID, report.WindowName, report.WindowSlug, report.StartTime, report.EndTime, report.Timezone,
		report.ReportDate, boolToInt(report.IsWeekend), report.ProbeNodeID, report.ProbeNodeName, report.FromUnix, report.ToUnix,
		report.TriggerSource, report.NotifyStatus, report.NotifyError, report.ServerCount, report.TotalSamples,
		report.OverallUptimePct, report.OverallAvgLatencyMs, report.OverallP95LatencyMs, report.OverallMaxLatencyMs,
		report.OverallJitterMs, report.OverallAvgLossPct, report.TotalOutages, report.TotalRouteChanges,
		report.StabilityScore, report.StabilityGrade,
		marshalJSONOrDefault(report.VsBaseline, "{}"),
		marshalJSONOrDefault(report.VsYesterday, "{}"),
		marshalJSONOrDefault(report.Vs7dAvg, "{}"),
		report.WorstDegradedServerID, report.WorstDegradedServerName, report.WorstDegradedDeltaMs, report.WorstDegradedDeltaPct,
		report.Summary,
		marshalJSONOrDefault(report.Recommendations, "[]"),
		marshalJSONOrDefault(report.Timeline, "[]"),
		marshalJSONOrDefault(report.Servers, "[]"),
		report.CreatedAt, report.UpdatedAt,
	); err != nil {
		return nil, false, fmt.Errorf("upsert window report: %w", err)
	}

	return report, !existed, nil
}

func buildWindowReportNarrative(r *model.WindowReport) (string, []string) {
	if r.ServerCount == 0 || r.TotalSamples == 0 {
		return fmt.Sprintf("%s %s（%s-%s，视角：%s）期间暂无有效监测样本，无法生成延迟变化对比。",
				r.ReportDate, r.WindowName, r.StartTime, r.EndTime, r.ProbeNodeName),
			[]string{"核查该时段内全局监测开关、探针连接与目标服务器启用状态。"}
	}

	var deltaParts []string
	if r.VsBaseline.Available {
		deltaParts = append(deltaParts, fmt.Sprintf("较%s %+.1f%%（%+.1f ms）", r.VsBaseline.ReferenceLabel, r.VsBaseline.AvgMsPct, r.VsBaseline.AvgMsDelta))
	}
	if r.VsYesterday.Available {
		deltaParts = append(deltaParts, fmt.Sprintf("较昨日同时段 %+.1f%%（%+.1f ms）", r.VsYesterday.AvgMsPct, r.VsYesterday.AvgMsDelta))
	}
	if r.Vs7dAvg.Available {
		deltaParts = append(deltaParts, fmt.Sprintf("较近7日同时段均值 %+.1f%%", r.Vs7dAvg.AvgMsPct))
	}
	deltaText := ""
	if len(deltaParts) > 0 {
		deltaText = "；" + strings.Join(deltaParts, "，")
	}

	summary := fmt.Sprintf(
		"%s %s（%s-%s，视角：%s）共监测 %d 台服务器、%d 次样本，整体在线率 %.2f%%，平均延迟 %.1f ms（P95 %.1f ms），平均丢包 %.2f%%，稳定性评分 %.1f%s。",
		r.ReportDate, r.WindowName, r.StartTime, r.EndTime, r.ProbeNodeName,
		r.ServerCount, r.TotalSamples, r.OverallUptimePct, r.OverallAvgLatencyMs, r.OverallP95LatencyMs,
		r.OverallAvgLossPct, r.StabilityScore, deltaText,
	)

	recs := make([]string, 0, 4)
	if r.VsBaseline.Available && (r.VsBaseline.Severity == model.DeltaSeverityDegraded || r.VsBaseline.Severity == model.DeltaSeverityElevated) {
		recs = append(recs, fmt.Sprintf(
			"本时段整体延迟较%s上升 %+.1f%%（%+.1f ms），丢包变化 %+.2f%%，建议关注高峰出口负载与骨干网拥塞情况。",
			r.VsBaseline.ReferenceLabel, r.VsBaseline.AvgMsPct, r.VsBaseline.AvgMsDelta, r.VsBaseline.LossPctDelta,
		))
	}
	if r.WorstDegradedServerName != "" && (r.WorstDegradedDeltaPct >= 15 || r.WorstDegradedDeltaMs >= 20) {
		recs = append(recs, fmt.Sprintf(
			"劣化最明显目标为 %s，较基线延迟变化 %+.1f%%（%+.1f ms），建议检查该节点的路由跳数与运营商链路质量。",
			r.WorstDegradedServerName, r.WorstDegradedDeltaPct, r.WorstDegradedDeltaMs,
		))
	}
	if r.TotalOutages > 0 || r.TotalRouteChanges > 0 {
		recs = append(recs, fmt.Sprintf(
			"时段内记录 %d 次中断与 %d 次路由路径变化，建议结合详情时间线与 Traceroute 记录进一步定位。",
			r.TotalOutages, r.TotalRouteChanges,
		))
	}
	if len(recs) == 0 {
		recs = append(recs, "本时段全部目标链路表现平稳，延迟与丢包符合预期基线。")
	}
	return summary, recs
}

// WindowReportExists checks whether an archived report already exists for (windowID, reportDate, probeNodeID).
func (s *Store) WindowReportExists(ctx context.Context, windowID, reportDate, probeNodeID string) (bool, error) {
	probeNodeID = strings.TrimSpace(probeNodeID)
	if probeNodeID == "" {
		probeNodeID = "all"
	}
	var count int
	err := s.readDB.QueryRowContext(ctx, `
SELECT COUNT(1)
FROM window_reports
WHERE window_id = ? AND report_date = ? AND probe_node_id = ?`,
		strings.TrimSpace(windowID), strings.TrimSpace(reportDate), probeNodeID,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check window report exists: %w", err)
	}
	return count > 0, nil
}

// WindowReportListFilter narrows archived window report queries.
type WindowReportListFilter struct {
	ProbeNodeID    string
	WindowID       string
	DateFrom       string
	DateTo         string
	Limit          int
	IncludeServers bool
	NoLimit        bool
}

// ListWindowReports returns compact archived window reports (excluding heavy timeline & server arrays
// unless filter.IncludeServers is set) and total count.
func (s *Store) ListWindowReports(ctx context.Context, filter WindowReportListFilter) ([]model.WindowReport, int, error) {
	where := make([]string, 0, 4)
	args := make([]any, 0, 5)

	if pid := strings.TrimSpace(filter.ProbeNodeID); pid != "" && pid != "*" {
		where = append(where, `probe_node_id = ?`)
		args = append(args, pid)
	}
	if wid := strings.TrimSpace(filter.WindowID); wid != "" {
		where = append(where, `window_id = ?`)
		args = append(args, wid)
	}
	if df := strings.TrimSpace(filter.DateFrom); df != "" {
		where = append(where, `report_date >= ?`)
		args = append(args, df)
	}
	if dt := strings.TrimSpace(filter.DateTo); dt != "" {
		where = append(where, `report_date <= ?`)
		args = append(args, dt)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM window_reports`+whereClause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count window reports: %w", err)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	serversCol := ""
	if filter.IncludeServers {
		serversCol = ", servers_json"
	}
	query := `
SELECT id, window_id, window_name, window_slug, start_time, end_time, timezone,
       report_date, is_weekend, probe_node_id, probe_node_name, from_unix, to_unix,
       trigger_source, notify_status, notify_error, server_count, total_samples,
       overall_uptime_pct, overall_avg_ms, overall_p95_ms, overall_max_ms,
       overall_jitter_ms, overall_loss_pct, total_outages, total_route_changes,
       stability_score, stability_grade, vs_baseline_json, vs_yesterday_json, vs_7d_avg_json,
       worst_server_id, worst_server_name, worst_delta_ms, worst_delta_pct,
       summary, recommendations_json` + serversCol + `, created_at, updated_at
FROM window_reports` + whereClause + ` ORDER BY report_date DESC, to_unix DESC, created_at DESC`
	queryArgs := append([]any{}, args...)
	if !filter.NoLimit {
		query += ` LIMIT ?`
		queryArgs = append(queryArgs, limit)
	}

	rows, err := s.readDB.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list window reports: %w", err)
	}
	defer rows.Close()

	out := make([]model.WindowReport, 0)
	for rows.Next() {
		var rep model.WindowReport
		var scanErr error
		if filter.IncludeServers {
			rep, scanErr = scanWindowReportWithServers(rows)
		} else {
			rep, scanErr = scanWindowReportCompact(rows)
		}
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, rep)
	}
	return out, total, rows.Err()
}

// PruneHiddenServersFromWindowReport removes hidden servers from an archived WindowReport
// and recomputes all aggregate metrics, deltas, worst server, summary, recommendations, and
// (when rebuildTimeline is true) the timeline strictly from remaining visible servers.
// If the original report had servers and zero visible servers remain, returns (nil, false).
func (s *Store) PruneHiddenServersFromWindowReport(
	ctx context.Context,
	rep *model.WindowReport,
	hiddenServerIDs map[string]struct{},
	rebuildTimeline bool,
) (*model.WindowReport, bool) {
	if rep == nil {
		return nil, false
	}
	cp := *rep
	if len(rep.Recommendations) > 0 {
		cp.Recommendations = append([]string(nil), rep.Recommendations...)
	}
	if len(rep.Servers) > 0 {
		cp.Servers = append([]model.WindowReportServerStat(nil), rep.Servers...)
	}
	if len(rep.Timeline) > 0 {
		cp.Timeline = append([]model.TimelinePoint(nil), rep.Timeline...)
	}
	if len(hiddenServerIDs) == 0 {
		return &cp, true
	}

	if len(cp.Servers) == 0 {
		if cp.WorstDegradedServerID != "" {
			if _, hidden := hiddenServerIDs[cp.WorstDegradedServerID]; hidden {
				return nil, false
			}
		}
		if !rebuildTimeline {
			cp.Timeline = nil
		}
		return &cp, true
	}

	kept := make([]model.WindowReportServerStat, 0, len(cp.Servers))
	visibleIDs := make([]string, 0, len(cp.Servers))
	removed := 0
	for _, st := range cp.Servers {
		if _, hidden := hiddenServerIDs[st.ServerID]; hidden {
			removed++
			continue
		}
		st.Hidden = false
		kept = append(kept, st)
		if st.ServerID != "" {
			visibleIDs = append(visibleIDs, st.ServerID)
		}
	}

	if len(kept) == 0 {
		return nil, false
	}

	timelineEnd := cp.ToUnix - 1
	if timelineEnd <= cp.FromUnix {
		timelineEnd = cp.ToUnix
	}

	if removed == 0 {
		if rebuildTimeline && len(visibleIDs) > 0 {
			if tl, err := s.QueryTimelineForServers(ctx, visibleIDs, cp.ProbeNodeID, cp.FromUnix, timelineEnd, 72); err == nil && len(tl) > 0 {
				cp.Timeline = tl
			}
		} else if !rebuildTimeline {
			cp.Timeline = nil
		}
		return &cp, true
	}

	cp.Servers = kept

	var (
		totalSamples, totalOk, totalOutages, totalRoutes int
		maxMs                                            float64
		sumAvg, sumP95, sumJit, sumLoss, sumScore        float64
		latServers, p95Servers, activeServers            int
	)
	for _, st := range kept {
		totalSamples += st.SampleCount
		totalOk += st.OkCount
		totalOutages += st.OutageCount
		totalRoutes += st.RouteChangeCount
		if st.LatencyMaxMs > maxMs {
			maxMs = st.LatencyMaxMs
		}
		if st.LatencyAvgMs > 0 {
			sumAvg += st.LatencyAvgMs
			latServers++
		}
		if st.LatencyP95Ms > 0 {
			sumP95 += st.LatencyP95Ms
			p95Servers++
		}
		if st.SampleCount > 0 {
			sumJit += st.JitterAvgMs
			sumLoss += st.LossAvgPct
			sumScore += st.StabilityScore
			activeServers++
		}
	}

	cp.ServerCount = len(kept)
	cp.TotalSamples = totalSamples
	cp.TotalOutages = totalOutages
	cp.TotalRouteChanges = totalRoutes
	cp.OverallMaxLatencyMs = round2(maxMs)

	if totalSamples > 0 {
		cp.OverallUptimePct = round2((float64(totalOk) / float64(totalSamples)) * 100.0)
	} else {
		cp.OverallUptimePct = 0
	}
	if latServers > 0 {
		cp.OverallAvgLatencyMs = round2(sumAvg / float64(latServers))
	} else {
		cp.OverallAvgLatencyMs = 0
	}
	if p95Servers > 0 {
		cp.OverallP95LatencyMs = round2(sumP95 / float64(p95Servers))
	} else {
		cp.OverallP95LatencyMs = 0
	}
	if activeServers > 0 {
		cp.OverallJitterMs = round2(sumJit / float64(activeServers))
		cp.OverallAvgLossPct = round2(sumLoss / float64(activeServers))
		cp.StabilityScore = round1(sumScore / float64(activeServers))
		cp.StabilityGrade = model.GradeForScore(cp.StabilityScore)
	} else {
		cp.OverallJitterMs = 0
		cp.OverallAvgLossPct = 0
		cp.StabilityScore = 0
		cp.StabilityGrade = model.GradePoor
	}

	cp.VsBaseline = aggregateServerMetricDelta(
		kept, rep.VsBaseline.ReferenceLabel, cp.TotalSamples,
		cp.OverallAvgLatencyMs, cp.OverallP95LatencyMs, cp.OverallJitterMs, cp.OverallAvgLossPct, cp.OverallUptimePct, cp.StabilityScore,
		func(st model.WindowReportServerStat) model.MetricDelta { return st.VsBaseline },
	)
	cp.VsYesterday = aggregateServerMetricDelta(
		kept, rep.VsYesterday.ReferenceLabel, cp.TotalSamples,
		cp.OverallAvgLatencyMs, cp.OverallP95LatencyMs, cp.OverallJitterMs, cp.OverallAvgLossPct, cp.OverallUptimePct, cp.StabilityScore,
		func(st model.WindowReportServerStat) model.MetricDelta { return st.VsYesterday },
	)
	cp.Vs7dAvg = aggregateServerMetricDelta(
		kept, rep.Vs7dAvg.ReferenceLabel, cp.TotalSamples,
		cp.OverallAvgLatencyMs, cp.OverallP95LatencyMs, cp.OverallJitterMs, cp.OverallAvgLossPct, cp.OverallUptimePct, cp.StabilityScore,
		func(st model.WindowReportServerStat) model.MetricDelta { return st.Vs7dAvg },
	)

	var worstSrv *model.WindowReportServerStat
	for i := range kept {
		st := &kept[i]
		if st.SampleCount == 0 || !st.VsBaseline.Available {
			continue
		}
		if worstSrv == nil || isMoreDegradedDelta(st.VsBaseline, worstSrv.VsBaseline) {
			worstSrv = st
		}
	}
	cp.WorstDegradedServerID = ""
	cp.WorstDegradedServerName = ""
	cp.WorstDegradedDeltaMs = 0
	cp.WorstDegradedDeltaPct = 0
	if worstSrv != nil {
		cp.WorstDegradedServerID = worstSrv.ServerID
		cp.WorstDegradedServerName = worstSrv.ServerName
		cp.WorstDegradedDeltaMs = worstSrv.VsBaseline.AvgMsDelta
		cp.WorstDegradedDeltaPct = worstSrv.VsBaseline.AvgMsPct
	}

	cp.Summary, cp.Recommendations = buildWindowReportNarrative(&cp)

	if rebuildTimeline {
		tl, err := s.QueryTimelineForServers(ctx, visibleIDs, cp.ProbeNodeID, cp.FromUnix, timelineEnd, 72)
		if err != nil || tl == nil {
			cp.Timeline = []model.TimelinePoint{}
		} else {
			cp.Timeline = tl
		}
	} else {
		cp.Timeline = nil
	}

	return &cp, true
}

func aggregateServerMetricDelta(
	kept []model.WindowReportServerStat,
	fallbackLabel string,
	curSamples int,
	curAvg, curP95, curJit, curLoss, curUptime, curScore float64,
	pick func(model.WindowReportServerStat) model.MetricDelta,
) model.MetricDelta {
	label := fallbackLabel
	var (
		refCount, avgCount, p95Count                                         int
		sumRefAvg, sumRefP95, sumRefJit, sumRefLoss, sumRefUp, sumRefScore   float64
	)
	for _, st := range kept {
		d := pick(st)
		if label == "" && d.ReferenceLabel != "" {
			label = d.ReferenceLabel
		}
		if !d.Available {
			continue
		}
		if d.ReferenceLabel != "" {
			label = d.ReferenceLabel
		}
		refCount++
		if d.RefAvgMs > 0 {
			sumRefAvg += d.RefAvgMs
			avgCount++
		}
		if d.RefP95Ms > 0 {
			sumRefP95 += d.RefP95Ms
			p95Count++
		}
		sumRefJit += d.RefJitterMs
		sumRefLoss += d.RefLossPct
		sumRefUp += d.RefUptimePct
		sumRefScore += d.RefScore
	}
	if curSamples <= 0 || refCount == 0 {
		return model.MetricDelta{
			Available:      false,
			ReferenceLabel: label,
			Severity:       model.DeltaSeverityStable,
		}
	}
	var refAvg, refP95 float64
	if avgCount > 0 {
		refAvg = sumRefAvg / float64(avgCount)
	}
	if p95Count > 0 {
		refP95 = sumRefP95 / float64(p95Count)
	}
	return model.ComputeMetricDelta(
		label,
		curAvg, curP95, curJit, curLoss, curUptime, curScore,
		refAvg, refP95,
		sumRefJit/float64(refCount),
		sumRefLoss/float64(refCount),
		sumRefUp/float64(refCount),
		sumRefScore/float64(refCount),
		refCount,
	)
}

// GetWindowReport loads a complete archived window report including Timeline and Servers details.
func (s *Store) GetWindowReport(ctx context.Context, id string) (*model.WindowReport, error) {
	return s.getWindowReportTx(ctx, s.readDB, strings.TrimSpace(id))
}

func (s *Store) getWindowReportByKey(ctx context.Context, windowID, reportDate, probeNodeID string) (*model.WindowReport, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, window_id, window_name, window_slug, start_time, end_time, timezone,
       report_date, is_weekend, probe_node_id, probe_node_name, from_unix, to_unix,
       trigger_source, notify_status, notify_error, server_count, total_samples,
       overall_uptime_pct, overall_avg_ms, overall_p95_ms, overall_max_ms,
       overall_jitter_ms, overall_loss_pct, total_outages, total_route_changes,
       stability_score, stability_grade, vs_baseline_json, vs_yesterday_json, vs_7d_avg_json,
       worst_server_id, worst_server_name, worst_delta_ms, worst_delta_pct,
       summary, recommendations_json, timeline_json, servers_json, created_at, updated_at
FROM window_reports
WHERE window_id = ? AND report_date = ? AND probe_node_id = ?`,
		windowID, reportDate, probeNodeID,
	)
	rep, err := scanWindowReportFull(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get window report by key: %w", err)
	}
	return &rep, nil
}

type sqlQueryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) getWindowReportTx(ctx context.Context, q sqlQueryRower, id string) (*model.WindowReport, error) {
	row := q.QueryRowContext(ctx, `
SELECT id, window_id, window_name, window_slug, start_time, end_time, timezone,
       report_date, is_weekend, probe_node_id, probe_node_name, from_unix, to_unix,
       trigger_source, notify_status, notify_error, server_count, total_samples,
       overall_uptime_pct, overall_avg_ms, overall_p95_ms, overall_max_ms,
       overall_jitter_ms, overall_loss_pct, total_outages, total_route_changes,
       stability_score, stability_grade, vs_baseline_json, vs_yesterday_json, vs_7d_avg_json,
       worst_server_id, worst_server_name, worst_delta_ms, worst_delta_pct,
       summary, recommendations_json, timeline_json, servers_json, created_at, updated_at
FROM window_reports
WHERE id = ?`, id)
	rep, err := scanWindowReportFull(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get window report %s: %w", id, err)
	}
	return &rep, nil
}

// DeleteWindowReport removes an archived window report by ID.
func (s *Store) DeleteWindowReport(ctx context.Context, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM window_reports WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return fmt.Errorf("delete window report %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateWindowReportNotifyStatus updates notification dispatch status and error message on an archived report.
func (s *Store) UpdateWindowReportNotifyStatus(ctx context.Context, id, status, notifyErr string) error {
	status = strings.TrimSpace(strings.ToLower(status))
	switch status {
	case model.NotifyStatusSkipped, model.NotifyStatusSent, model.NotifyStatusFailed:
	default:
		return fmt.Errorf("invalid notify status %q", status)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `
UPDATE window_reports
SET notify_status = ?, notify_error = ?, updated_at = ?
WHERE id = ?`, status, strings.TrimSpace(notifyErr), nowRFC3339(), strings.TrimSpace(id))
	if err != nil {
		return fmt.Errorf("update window report notify status %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanWindowReportCompact(sc rowScanner) (model.WindowReport, error) {
	var r model.WindowReport
	var isWeekend int
	var baseJSON, yestJSON, avg7JSON, recsJSON string
	if err := sc.Scan(
		&r.ID, &r.WindowID, &r.WindowName, &r.WindowSlug, &r.StartTime, &r.EndTime, &r.Timezone,
		&r.ReportDate, &isWeekend, &r.ProbeNodeID, &r.ProbeNodeName, &r.FromUnix, &r.ToUnix,
		&r.TriggerSource, &r.NotifyStatus, &r.NotifyError, &r.ServerCount, &r.TotalSamples,
		&r.OverallUptimePct, &r.OverallAvgLatencyMs, &r.OverallP95LatencyMs, &r.OverallMaxLatencyMs,
		&r.OverallJitterMs, &r.OverallAvgLossPct, &r.TotalOutages, &r.TotalRouteChanges,
		&r.StabilityScore, &r.StabilityGrade, &baseJSON, &yestJSON, &avg7JSON,
		&r.WorstDegradedServerID, &r.WorstDegradedServerName, &r.WorstDegradedDeltaMs, &r.WorstDegradedDeltaPct,
		&r.Summary, &recsJSON, &r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return model.WindowReport{}, err
	}
	r.IsWeekend = intToBool(isWeekend)
	decodeWindowReportDeltas(&r, baseJSON, yestJSON, avg7JSON, recsJSON)
	return r, nil
}

func scanWindowReportWithServers(sc rowScanner) (model.WindowReport, error) {
	var r model.WindowReport
	var isWeekend int
	var baseJSON, yestJSON, avg7JSON, recsJSON, serversJSON string
	if err := sc.Scan(
		&r.ID, &r.WindowID, &r.WindowName, &r.WindowSlug, &r.StartTime, &r.EndTime, &r.Timezone,
		&r.ReportDate, &isWeekend, &r.ProbeNodeID, &r.ProbeNodeName, &r.FromUnix, &r.ToUnix,
		&r.TriggerSource, &r.NotifyStatus, &r.NotifyError, &r.ServerCount, &r.TotalSamples,
		&r.OverallUptimePct, &r.OverallAvgLatencyMs, &r.OverallP95LatencyMs, &r.OverallMaxLatencyMs,
		&r.OverallJitterMs, &r.OverallAvgLossPct, &r.TotalOutages, &r.TotalRouteChanges,
		&r.StabilityScore, &r.StabilityGrade, &baseJSON, &yestJSON, &avg7JSON,
		&r.WorstDegradedServerID, &r.WorstDegradedServerName, &r.WorstDegradedDeltaMs, &r.WorstDegradedDeltaPct,
		&r.Summary, &recsJSON, &serversJSON, &r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return model.WindowReport{}, err
	}
	r.IsWeekend = intToBool(isWeekend)
	decodeWindowReportDeltas(&r, baseJSON, yestJSON, avg7JSON, recsJSON)
	r.Servers = []model.WindowReportServerStat{}
	if serversJSON != "" {
		_ = json.Unmarshal([]byte(serversJSON), &r.Servers)
	}
	if r.Servers == nil {
		r.Servers = []model.WindowReportServerStat{}
	}
	return r, nil
}

func scanWindowReportFull(sc rowScanner) (model.WindowReport, error) {
	var r model.WindowReport
	var isWeekend int
	var baseJSON, yestJSON, avg7JSON, recsJSON, timelineJSON, serversJSON string
	if err := sc.Scan(
		&r.ID, &r.WindowID, &r.WindowName, &r.WindowSlug, &r.StartTime, &r.EndTime, &r.Timezone,
		&r.ReportDate, &isWeekend, &r.ProbeNodeID, &r.ProbeNodeName, &r.FromUnix, &r.ToUnix,
		&r.TriggerSource, &r.NotifyStatus, &r.NotifyError, &r.ServerCount, &r.TotalSamples,
		&r.OverallUptimePct, &r.OverallAvgLatencyMs, &r.OverallP95LatencyMs, &r.OverallMaxLatencyMs,
		&r.OverallJitterMs, &r.OverallAvgLossPct, &r.TotalOutages, &r.TotalRouteChanges,
		&r.StabilityScore, &r.StabilityGrade, &baseJSON, &yestJSON, &avg7JSON,
		&r.WorstDegradedServerID, &r.WorstDegradedServerName, &r.WorstDegradedDeltaMs, &r.WorstDegradedDeltaPct,
		&r.Summary, &recsJSON, &timelineJSON, &serversJSON, &r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return model.WindowReport{}, err
	}
	r.IsWeekend = intToBool(isWeekend)
	decodeWindowReportDeltas(&r, baseJSON, yestJSON, avg7JSON, recsJSON)
	r.Timeline = []model.TimelinePoint{}
	if timelineJSON != "" {
		_ = json.Unmarshal([]byte(timelineJSON), &r.Timeline)
	}
	if r.Timeline == nil {
		r.Timeline = []model.TimelinePoint{}
	}
	r.Servers = []model.WindowReportServerStat{}
	if serversJSON != "" {
		_ = json.Unmarshal([]byte(serversJSON), &r.Servers)
	}
	if r.Servers == nil {
		r.Servers = []model.WindowReportServerStat{}
	}
	return r, nil
}

func decodeWindowReportDeltas(r *model.WindowReport, baseJSON, yestJSON, avg7JSON, recsJSON string) {
	if baseJSON != "" {
		_ = json.Unmarshal([]byte(baseJSON), &r.VsBaseline)
	}
	if r.VsBaseline.Severity == "" {
		r.VsBaseline.Severity = model.DeltaSeverityStable
	}
	if yestJSON != "" {
		_ = json.Unmarshal([]byte(yestJSON), &r.VsYesterday)
	}
	if r.VsYesterday.Severity == "" {
		r.VsYesterday.Severity = model.DeltaSeverityStable
	}
	if avg7JSON != "" {
		_ = json.Unmarshal([]byte(avg7JSON), &r.Vs7dAvg)
	}
	if r.Vs7dAvg.Severity == "" {
		r.Vs7dAvg.Severity = model.DeltaSeverityStable
	}
	r.Recommendations = []string{}
	if recsJSON != "" {
		_ = json.Unmarshal([]byte(recsJSON), &r.Recommendations)
	}
	if r.Recommendations == nil {
		r.Recommendations = []string{}
	}
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
