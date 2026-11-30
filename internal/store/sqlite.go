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
	settingsKeySystem        = "system_settings"
	settingsKeySessionSecret = "auth_session_secret"
)

// Common sentinel errors returned by Store methods.
var (
	ErrNotFound           = errors.New("record not found")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrProtectedNode      = errors.New("built-in center node cannot be deleted or rotated")
)

// Store wraps pure-Go SQLite persistence with serialized writes and concurrent WAL reads.
type Store struct {
	path          string
	writeDB       *sql.DB
	readDB        *sql.DB
	writeMu       sync.Mutex
	sessionSecret []byte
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

	dsn := buildDSN(path, isMemory)
	writeDB, err := sql.Open("sqlite", dsn)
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

	var readDB *sql.DB
	if isMemory {
		readDB = writeDB
	} else {
		readDB, err = sql.Open("sqlite", dsn)
		if err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("open sqlite reader: %w", err)
		}
		readDB.SetMaxOpenConns(8)
		readDB.SetMaxIdleConns(4)
		readDB.SetConnMaxLifetime(5 * time.Minute)
		if err := readDB.Ping(); err != nil {
			_ = readDB.Close()
			_ = writeDB.Close()
			return nil, fmt.Errorf("ping sqlite reader: %w", err)
		}
	}

	s := &Store{
		path:    path,
		writeDB: writeDB,
		readDB:  readDB,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := runMigrations(ctx, s.writeDB); err != nil {
		_ = s.Close()
		return nil, err
	}

	secret, err := s.ensureSessionSecret(ctx)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	s.sessionSecret = secret

	settings, err := s.ensureDefaultSettings(ctx)
	if err != nil {
		_ = s.Close()
		return nil, err
	}

	if err := s.ensureCenterNode(ctx, settings); err != nil {
		_ = s.Close()
		return nil, err
	}

	return s, nil
}

func buildDSN(path string, isMemory bool) string {
	if isMemory {
		return ":memory:?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	}
	cleaned := filepath.ToSlash(path)
	return fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=auto_vacuum(INCREMENTAL)", cleaned)
}

// Close flushes WAL checkpoints and closes all SQLite connections.
func (s *Store) Close() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var firstErr error
	if s.readDB != nil && s.readDB != s.writeDB {
		if err := s.readDB.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.writeDB != nil {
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

func (s *Store) ensureDefaultSettings(ctx context.Context) (model.SystemSettings, error) {
	var raw string
	err := s.writeDB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeySystem).Scan(&raw)
	if err == nil {
		var settings model.SystemSettings
		if unmarshalErr := json.Unmarshal([]byte(raw), &settings); unmarshalErr == nil {
			return settings.Normalize(), nil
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
	var raw string
	err := s.readDB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeySystem).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return model.DefaultSystemSettings(), nil
	}
	if err != nil {
		return model.SystemSettings{}, fmt.Errorf("get settings: %w", err)
	}
	var settings model.SystemSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return model.DefaultSystemSettings(), nil
	}
	return settings.Normalize(), nil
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
	return norm, nil
}

// GetDBStats collects table row counts and on-disk database size for the Admin Control page.
func (s *Store) GetDBStats(ctx context.Context) (model.DBStats, error) {
	stats := model.DBStats{FilePath: s.path}
	if s.path != ":memory:" && !strings.HasPrefix(s.path, "file::memory:") {
		if fi, err := os.Stat(s.path); err == nil {
			stats.FileSizeBytes = fi.Size()
		}
		if fi, err := os.Stat(s.path + "-wal"); err == nil {
			stats.FileSizeBytes += fi.Size()
		}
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
	}
	for _, item := range countQueries {
		if err := s.readDB.QueryRowContext(ctx, item.query).Scan(item.dst); err != nil {
			return stats, fmt.Errorf("count stats (%s): %w", item.query, err)
		}
	}
	return stats, nil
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
