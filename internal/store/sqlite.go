package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"owncore.ping/internal/model"
)

const (
	settingsKeySystem              = "system_settings"
	settingsKeyAppearance          = "appearance_settings"
	settingsKeySessionSecret       = "auth_session_secret"
	settingsKeyReportWindowsSeeded = "report_windows_seeded"

	maintKeyLastRolledSampleID = "last_rolled_sample_id"
	maintKeyLastOptimizeUnix   = "last_optimize_unix"

	defaultWALTruncateThresholdBytes = 32 << 20 // 32 MiB
	defaultOptimizeIntervalSec       = 6 * 3600 // 6 hours
)

// Common sentinel errors returned by Store methods.
var (
	ErrNotFound           = errors.New("record not found")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrProtectedNode      = errors.New("built-in center node cannot be deleted or rotated")
)

// Store wraps pure-Go SQLite persistence with serialized writes, concurrent WAL reads,
// tightly-bounded in-memory read caches, and coalesced micro-batch writers.
type Store struct {
	path          string
	backupDir     string
	writeDB       *sql.DB
	readDB        *sql.DB
	writeMu       sync.Mutex
	secretMu      sync.RWMutex
	sessionSecret []byte
	cache         *storeCache
	wb            *writeBuffer
}

// Open initializes SQLite at path (or ":memory:" for tests), runs migrations,
// ensures system settings and session signing secret exist, and seeds the local center node.
func Open(path string) (*Store, error) {
	isMemory := path == ":memory:" || strings.HasPrefix(path, "file::memory:")
	if !isMemory {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory %s: %w", dir, err)
			}
		}
	}

	writeDSN := buildWriteDSN(path, isMemory)
	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite writer: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	writeDB.SetConnMaxLifetime(0)

	if err := writeDB.Ping(); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("ping sqlite writer: %w", err)
	}

	s := &Store{
		path:    path,
		writeDB: writeDB,
		readDB:  writeDB,
		cache:   newStoreCache(),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := runMigrations(ctx, s.writeDB); err != nil {
		_ = s.Close()
		return nil, err
	}

	if !isMemory {
		readDB, err := sql.Open("sqlite", buildReadDSN(path))
		if err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("open sqlite reader: %w", err)
		}
		readDB.SetMaxOpenConns(4)
		readDB.SetMaxIdleConns(4)
		readDB.SetConnMaxLifetime(0)
		if err := readDB.Ping(); err != nil {
			_ = readDB.Close()
			_ = s.Close()
			return nil, fmt.Errorf("ping sqlite reader: %w", err)
		}
		s.readDB = readDB
	}

	secret, err := s.ensureSessionSecret(ctx)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	s.setSessionSecret(secret)

	settings, err := s.ensureDefaultSettings(ctx)
	if err != nil {
		_ = s.Close()
		return nil, err
	}

	if err := s.ensureCenterNode(ctx, settings); err != nil {
		_ = s.Close()
		return nil, err
	}

	if err := s.ensureDefaultReportTimeWindows(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}

	_, _ = s.writeDB.ExecContext(ctx, `PRAGMA optimize`)
	s.wb = newWriteBuffer(s)

	return s, nil
}

func buildWriteDSN(path string, isMemory bool) string {
	if isMemory {
		return ":memory:?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_txlock=immediate"
	}
	cleaned := filepath.ToSlash(path)
	return fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=auto_vacuum(INCREMENTAL)&_pragma=cache_size(-32768)&_pragma=journal_size_limit(67108864)&_pragma=wal_autocheckpoint(1000)&_txlock=immediate", cleaned)
}

func buildReadDSN(path string) string {
	cleaned := filepath.ToSlash(path)
	return fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=query_only(ON)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8192)", cleaned)
}

// Close flushes buffered writes, runs PRAGMA optimize + WAL checkpoint, and closes all SQLite connections.
func (s *Store) Close() error {
	if s.wb != nil {
		s.wb.stopAndFlush()
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var firstErr error
	if s.readDB != nil && s.readDB != s.writeDB {
		if err := s.readDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.writeDB != nil {
		_, _ = s.writeDB.Exec(`PRAGMA optimize`)
		_, _ = s.writeDB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		if err := s.writeDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *Store) ensureSessionSecret(ctx context.Context) ([]byte, error) {
	var raw string
	err := s.writeDB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeySessionSecret).Scan(&raw)
	if err == nil && len(raw) >= 32 {
		var hexStr string
		if json.Unmarshal([]byte(raw), &hexStr) == nil {
			if decoded, decErr := hex.DecodeString(hexStr); decErr == nil && len(decoded) >= 32 {
				return decoded, nil
			}
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("load session secret: %w", err)
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate session secret: %w", err)
	}
	encoded, _ := json.Marshal(hex.EncodeToString(buf))
	if _, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		settingsKeySessionSecret, string(encoded), nowRFC3339(),
	); err != nil {
		return nil, fmt.Errorf("persist session secret: %w", err)
	}
	return buf, nil
}

func unmarshalSystemSettings(raw string) (model.SystemSettings, error) {
	// Start from defaults so newly added fields (such as windowReportEnabled and reportTimezone)
	// preserve their default values when reading legacy settings JSON written by older versions.
	settings := model.DefaultSystemSettings()
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return model.SystemSettings{}, err
	}
	return settings.Normalize(), nil
}

func (s *Store) ensureDefaultSettings(ctx context.Context) (model.SystemSettings, error) {
	var raw string
	err := s.writeDB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeySystem).Scan(&raw)
	if err == nil {
		if settings, unmarshalErr := unmarshalSystemSettings(raw); unmarshalErr == nil {
			return settings, nil
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return model.SystemSettings{}, fmt.Errorf("read system settings: %w", err)
	}

	def := model.DefaultSystemSettings()
	payload, err := json.Marshal(def)
	if err != nil {
		return model.SystemSettings{}, err
	}
	if _, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		settingsKeySystem, string(payload), nowRFC3339(),
	); err != nil {
		return model.SystemSettings{}, fmt.Errorf("seed system settings: %w", err)
	}
	return def, nil
}

func (s *Store) ensureDefaultReportTimeWindows(ctx context.Context) error {
	var seededVal string
	err := s.writeDB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeyReportWindowsSeeded).Scan(&seededVal)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check report windows seeded sentinel: %w", err)
	}

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin seed report windows tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM report_time_windows`).Scan(&count); err != nil {
		return fmt.Errorf("count report_time_windows: %w", err)
	}

	nowStr := nowRFC3339()
	if count == 0 {
		for _, w := range model.DefaultReportTimeWindows() {
			norm, normErr := w.Normalize()
			if normErr != nil {
				return fmt.Errorf("normalize default report window %s: %w", w.ID, normErr)
			}
			norm.CreatedAt = nowStr
			norm.UpdatedAt = nowStr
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
				return fmt.Errorf("seed default report window %s: %w", norm.ID, err)
			}
		}
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		settingsKeyReportWindowsSeeded, "true", nowStr,
	); err != nil {
		return fmt.Errorf("persist report windows seeded sentinel: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit default report windows seed: %w", err)
	}
	return nil
}

func (s *Store) ensureCenterNode(ctx context.Context, settings model.SystemSettings) error {
	var exists int
	if err := s.writeDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM monitor_nodes WHERE id = ?`, model.DefaultCenterNodeID).Scan(&exists); err != nil {
		return fmt.Errorf("check center node: %w", err)
	}
	if exists > 0 {
		return nil
	}

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	status := model.NodeStatusOffline
	if settings.CenterProbeEnabled {
		status = model.NodeStatusOnline
	}
	capsJSON := marshalJSONOrDefault(model.NodeCapabilities{
		CanICMP:  true,
		CanTrace: true,
		CanHTTP:  true,
	}, "{}")

	_, err := s.writeDB.ExecContext(ctx, `
INSERT INTO monitor_nodes (
	id, name, role, token_hash, region_code, region_name, latitude, longitude,
	public_ip, status, version, capabilities_json, host_meta_json,
	last_seen_unix, last_seen_at, created_at, updated_at
) VALUES (?, ?, ?, '', ?, ?, ?, ?, '', ?, 'center', ?, '', ?, ?, ?, ?)`,
		model.DefaultCenterNodeID,
		settings.CenterName,
		model.RoleCenter,
		settings.CenterRegionCode,
		settings.CenterRegionName,
		settings.CenterLatitude,
		settings.CenterLongitude,
		status,
		capsJSON,
		now.Unix(),
		nowStr,
		nowStr,
		nowStr,
	)
	if err != nil {
		return fmt.Errorf("seed center node: %w", err)
	}
	return nil
}

// GetSettings returns the current normalized global system settings.
func (s *Store) GetSettings(ctx context.Context) (model.SystemSettings, error) {
	if cached, ok := s.cache.getSettings(); ok {
		return cached, nil
	}
	var raw string
	err := s.readDB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeySystem).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		def := model.DefaultSystemSettings()
		s.cache.setSettings(def)
		return def, nil
	}
	if err != nil {
		return model.SystemSettings{}, fmt.Errorf("get settings: %w", err)
	}
	settings, err := unmarshalSystemSettings(raw)
	if err != nil {
		def := model.DefaultSystemSettings()
		return def, nil
	}
	s.cache.setSettings(settings)
	return settings, nil
}

// SaveSettings persists updated global settings and synchronizes the local center node row.
func (s *Store) SaveSettings(ctx context.Context, settings model.SystemSettings) (model.SystemSettings, error) {
	norm := settings.Normalize()
	payload, err := json.Marshal(norm)
	if err != nil {
		return model.SystemSettings{}, err
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return model.SystemSettings{}, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		settingsKeySystem, string(payload), nowStr,
	); err != nil {
		return model.SystemSettings{}, fmt.Errorf("save settings: %w", err)
	}

	centerStatus := model.NodeStatusOffline
	if norm.CenterProbeEnabled {
		centerStatus = model.NodeStatusOnline
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE monitor_nodes
SET name = ?, region_code = ?, region_name = ?, latitude = ?, longitude = ?,
    status = ?, last_seen_unix = ?, last_seen_at = ?, updated_at = ?
WHERE id = ?`,
		norm.CenterName, norm.CenterRegionCode, norm.CenterRegionName,
		norm.CenterLatitude, norm.CenterLongitude,
		centerStatus, now.Unix(), nowStr, nowStr,
		model.DefaultCenterNodeID,
	); err != nil {
		return model.SystemSettings{}, fmt.Errorf("sync center node settings: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return model.SystemSettings{}, err
	}
	s.cache.setSettings(norm)
	return norm, nil
}

// GetDBStats collects table row counts, WAL/freelist health, and on-disk database size for the Admin Control page.
func (s *Store) GetDBStats(ctx context.Context) (model.DBStats, error) {
	stats := model.DBStats{FilePath: s.path}
	if s.path != ":memory:" && !strings.HasPrefix(s.path, "file::memory:") {
		if fi, err := os.Stat(s.path); err == nil {
			stats.MainSizeBytes = fi.Size()
		}
		if fi, err := os.Stat(s.path + "-wal"); err == nil {
			stats.WALSizeBytes = fi.Size()
		}
		stats.FileSizeBytes = stats.MainSizeBytes + stats.WALSizeBytes
	}

	_ = s.readDB.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&stats.PageSize)
	_ = s.readDB.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&stats.PageCount)
	_ = s.readDB.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&stats.FreelistCount)
	_ = s.readDB.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&stats.JournalMode)
	if stats.PageSize > 0 && stats.FreelistCount > 0 {
		stats.ReclaimableBytes = stats.PageSize * stats.FreelistCount
	}

	countQueries := []struct {
		query string
		dst   *int64
	}{
		{`SELECT COUNT(1) FROM probe_samples`, &stats.RawSampleCount},
		{`SELECT COUNT(1) FROM probe_rollup_5m`, &stats.Rollup5mCount},
		{`SELECT COUNT(1) FROM probe_rollup_1h`, &stats.Rollup1hCount},
		{`SELECT COUNT(1) FROM traceroute_snapshots`, &stats.TraceSnapshotCount},
		{`SELECT COUNT(1) FROM host_metrics`, &stats.HostMetricCount},
		{`SELECT COUNT(1) FROM alert_events`, &stats.AlertEventCount},
		{`SELECT COUNT(1) FROM window_reports`, &stats.WindowReportCount},
	}
	for _, item := range countQueries {
		if err := s.readDB.QueryRowContext(ctx, item.query).Scan(item.dst); err != nil {
			return stats, fmt.Errorf("count stats (%s): %w", item.query, err)
		}
	}
	return stats, nil
}

// ErrInvalidCompactMode is returned when CompactAndCheckpoint receives an unsupported mode.
var ErrInvalidCompactMode = errors.New("invalid database compact mode")

// CompactAndCheckpoint runs PRAGMA optimize, space reclamation (incremental_vacuum or full VACUUM),
// and a TRUNCATE WAL checkpoint, returning before/after storage metrics.
func (s *Store) CompactAndCheckpoint(ctx context.Context, mode string) (model.DBCompactResult, error) {
	norm := strings.ToLower(strings.TrimSpace(mode))
	if norm == "" {
		norm = "incremental"
	}
	if norm != "incremental" && norm != "full" {
		return model.DBCompactResult{}, fmt.Errorf("%w: %q", ErrInvalidCompactMode, mode)
	}

	started := time.Now()
	s.FlushPendingWrites(ctx)
	beforeStats, err := s.GetDBStats(ctx)
	if err != nil {
		return model.DBCompactResult{}, err
	}

	var freelistBefore int64
	var busy, logFrames, doneFrames int64

	funcErr := func() error {
		s.writeMu.Lock()
		defer s.writeMu.Unlock()

		_ = s.writeDB.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&freelistBefore)
		_, _ = s.writeDB.ExecContext(ctx, `PRAGMA optimize`)

		if norm == "full" {
			if _, err := s.writeDB.ExecContext(ctx, `VACUUM`); err != nil {
				return fmt.Errorf("full vacuum: %w", err)
			}
		} else if freelistBefore > 0 {
			if _, err := s.writeDB.ExecContext(ctx, `PRAGMA incremental_vacuum`); err != nil {
				return fmt.Errorf("incremental vacuum: %w", err)
			}
		}

		_ = s.writeDB.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &doneFrames)
		return nil
	}()
	if funcErr != nil {
		return model.DBCompactResult{}, funcErr
	}

	afterStats, err := s.GetDBStats(ctx)
	if err != nil {
		return model.DBCompactResult{}, err
	}

	reclaimed := freelistBefore - afterStats.FreelistCount
	if reclaimed < 0 {
		reclaimed = 0
	}
	_ = busy

	return model.DBCompactResult{
		Mode:                 norm,
		DurationMs:           time.Since(started).Milliseconds(),
		BeforeSizeBytes:      beforeStats.FileSizeBytes,
		AfterSizeBytes:       afterStats.FileSizeBytes,
		BeforeWALBytes:       beforeStats.WALSizeBytes,
		AfterWALBytes:        afterStats.WALSizeBytes,
		ReclaimedPages:       reclaimed,
		CheckpointLogFrames:  logFrames,
		CheckpointDoneFrames: doneFrames,
		DBStats:              afterStats,
	}, nil
}

func (s *Store) walFileSizeBytes() int64 {
	if s.path == "" || s.path == ":memory:" || strings.HasPrefix(s.path, "file::memory:") {
		return 0
	}
	if fi, err := os.Stat(s.path + "-wal"); err == nil {
		return fi.Size()
	}
	return 0
}

// GetMaintenanceInt reads an integer state marker from maintenance_state (returns 0 if absent).
func (s *Store) GetMaintenanceInt(ctx context.Context, key string) (int64, error) {
	return s.getMaintenanceInt(ctx, key)
}

// SetMaintenanceInt writes an integer state marker to maintenance_state under the write lock.
func (s *Store) SetMaintenanceInt(ctx context.Context, key string, val int64) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return setMaintenanceIntExec(ctx, s.writeDB, key, val)
}

func (s *Store) getMaintenanceInt(ctx context.Context, key string) (int64, error) {
	var val int64
	err := s.readDB.QueryRowContext(ctx, `SELECT int_value FROM maintenance_state WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read maintenance_state(%s): %w", key, err)
	}
	return val, nil
}

func setMaintenanceIntExec(ctx context.Context, ex sqlExecer, key string, val int64) error {
	_, err := ex.ExecContext(ctx, `
INSERT INTO maintenance_state (key, int_value, text_value, updated_at)
VALUES (?, ?, '', ?)
ON CONFLICT(key) DO UPDATE SET int_value = excluded.int_value, updated_at = excluded.updated_at`,
		key, val, nowRFC3339(),
	)
	if err != nil {
		return fmt.Errorf("write maintenance_state(%s): %w", key, err)
	}
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func intToBool(v int) bool {
	return v != 0
}

func nullIfEmpty(v string) any {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return v
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func unixToRFC3339(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

func newID(prefix string) string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(buf))
}

func marshalJSONOrDefault(v any, def string) string {
	if v == nil {
		return def
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return def
	}
	return string(b)
}
