package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	BackupScopeFull       = "full"
	BackupScopeConfig     = "config"
	RestoreModeFull       = "full"
	RestoreModeConfigOnly = "config_only"

	settingsKeyBackupMeta = "backup_meta"

	// Safety limits against oversized uploads and gzip bombs.
	MaxBackupUploadBytes       int64 = 256 << 20 // 256 MiB uploaded file cap
	MaxBackupDecompressedBytes int64 = 512 << 20 // 512 MiB decompressed SQLite cap
)

var (
	ErrInvalidBackupScope = errors.New("invalid backup scope")
	ErrInvalidRestoreMode = errors.New("invalid restore mode")
	ErrInvalidBackupFile  = errors.New("invalid backup file")
	ErrBackupNotFound     = errors.New("backup not found")
	ErrBackupDirUnset     = errors.New("backup directory unavailable for in-memory database")

	sqliteHeaderMagic = []byte("SQLite format 3\x00")
	backupIDPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// BackupCounts summarizes record counts stored inside a backup snapshot or restored database.
type BackupCounts struct {
	Servers        int64 `json:"servers"`
	Nodes          int64 `json:"nodes"`
	AlertRules     int64 `json:"alertRules"`
	AlertChannels  int64 `json:"alertChannels"`
	ReportWindows  int64 `json:"reportWindows"`
	RawSamples     int64 `json:"rawSamples"`
	Rollup5m       int64 `json:"rollup5m"`
	Rollup1h       int64 `json:"rollup1h"`
	TraceSnapshots int64 `json:"traceSnapshots"`
	HostMetrics    int64 `json:"hostMetrics"`
	AlertEvents    int64 `json:"alertEvents"`
	WindowReports  int64 `json:"windowReports"`
	AdminUsers     int64 `json:"adminUsers"`
}

// BackupRecord describes a local server-side backup snapshot file.
type BackupRecord struct {
	ID                string       `json:"id"`
	Filename          string       `json:"filename"`
	Scope             string       `json:"scope"`
	Format            string       `json:"format"`
	Note              string       `json:"note,omitempty"`
	AppVersion        string       `json:"appVersion,omitempty"`
	SchemaVersion     int          `json:"schemaVersion"`
	SiteName          string       `json:"siteName,omitempty"`
	SizeBytes         int64        `json:"sizeBytes"`
	UncompressedBytes int64        `json:"uncompressedBytes,omitempty"`
	SHA256            string       `json:"sha256,omitempty"`
	CreatedAt         string       `json:"createdAt"`
	Auto              bool         `json:"auto,omitempty"`
	Counts            BackupCounts `json:"counts"`
}

// BackupInspectResult holds validation results and content summary for an uploaded or local backup file.
type BackupInspectResult struct {
	Valid             bool         `json:"valid"`
	Format            string       `json:"format"`
	Scope             string       `json:"scope"`
	AppVersion        string       `json:"appVersion,omitempty"`
	SchemaVersion     int          `json:"schemaVersion"`
	SiteName          string       `json:"siteName,omitempty"`
	Note              string       `json:"note,omitempty"`
	CreatedAt         string       `json:"createdAt,omitempty"`
	CompressedBytes   int64        `json:"compressedBytes"`
	UncompressedBytes int64        `json:"uncompressedBytes"`
	SHA256            string       `json:"sha256"`
	Counts            BackupCounts `json:"counts"`
}

// CreateBackupOptions controls local or streamed backup generation.
type CreateBackupOptions struct {
	Scope      string
	Note       string
	AppVersion string
	Auto       bool
}

// RestoreOptions controls how a validated backup is applied to the live database.
type RestoreOptions struct {
	Mode               string
	PreserveAdminAuth  bool
	CreateSafetyBackup bool
	AppVersion         string
}

// RestoreResult reports the outcome of a live restore operation.
type RestoreResult struct {
	Mode              string        `json:"mode"`
	PreserveAdminAuth bool          `json:"preserveAdminAuth"`
	ReloginRequired   bool          `json:"reloginRequired"`
	Summary           BackupCounts  `json:"summary"`
	SafetyBackup      *BackupRecord `json:"safetyBackup,omitempty"`
}

type embeddedBackupMeta struct {
	Scope      string `json:"scope"`
	Note       string `json:"note,omitempty"`
	AppVersion string `json:"appVersion,omitempty"`
	CreatedAt  string `json:"createdAt"`
	Auto       bool   `json:"auto,omitempty"`
}

// SetBackupDir overrides the local server backup directory (primarily for tests or custom paths).
func (s *Store) SetBackupDir(dir string) {
	s.writeMu.Lock()
	s.backupDir = strings.TrimSpace(dir)
	s.writeMu.Unlock()
}

// BackupDir returns the directory where server-side local backups are stored.
func (s *Store) BackupDir() string {
	s.writeMu.Lock()
	override := s.backupDir
	path := s.path
	s.writeMu.Unlock()
	if override != "" {
		return override
	}
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file::memory:") {
		return ""
	}
	return filepath.Join(filepath.Dir(path), "backups")
}

// NormalizeBackupScope validates and normalizes backup scope ("full" or "config").
func NormalizeBackupScope(scope string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", BackupScopeFull:
		return BackupScopeFull, nil
	case BackupScopeConfig:
		return BackupScopeConfig, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidBackupScope, scope)
	}
}

// NormalizeRestoreMode validates and normalizes restore mode ("full" or "config_only").
func NormalizeRestoreMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", RestoreModeFull:
		return RestoreModeFull, nil
	case RestoreModeConfigOnly, "config":
		return RestoreModeConfigOnly, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidRestoreMode, mode)
	}
}

func validateBackupID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" || strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return "", ErrBackupNotFound
	}
	if !backupIDPattern.MatchString(id) {
		return "", ErrBackupNotFound
	}
	lower := strings.ToLower(id)
	if !strings.HasSuffix(lower, ".db.gz") &&
		!strings.HasSuffix(lower, ".db") &&
		!strings.HasSuffix(lower, ".sqlite") &&
		!strings.HasSuffix(lower, ".sqlite3") {
		return "", ErrBackupNotFound
	}
	return id, nil
}

func escapeSQLiteString(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func latestMigrationVersion() int {
	maxVer := 0
	for _, m := range schemaMigrations {
		if m.version > maxVer {
			maxVer = m.version
		}
	}
	return maxVer
}

func sanitizeNote(note string) string {
	note = strings.TrimSpace(note)
	runes := []rune(note)
	if len(runes) > 120 {
		note = string(runes[:120])
	}
	return note
}

func randomShortHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%04x", time.Now().UnixNano()&0xffff)
	}
	return hex.EncodeToString(b)
}

// ExportBackupToWriter streams a consistent, point-in-time gzip-compressed SQLite backup
// to w and returns the generated backup metadata record.
func (s *Store) ExportBackupToWriter(ctx context.Context, w io.Writer, opts CreateBackupOptions) (BackupRecord, error) {
	tmpDir, err := os.MkdirTemp("", "owncore-export-*")
	if err != nil {
		return BackupRecord{}, fmt.Errorf("create export temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	scope, err := NormalizeBackupScope(opts.Scope)
	if err != nil {
		return BackupRecord{}, err
	}
	opts.Scope = scope

	now := time.Now().UTC()
	filename := fmt.Sprintf("owncore-ping-backup-%s-%s.db.gz", scope, now.Format("20060102-150405"))
	destPath := filepath.Join(tmpDir, filename)

	rec, err := s.buildBackupArchive(ctx, destPath, filename, now, opts)
	if err != nil {
		return BackupRecord{}, err
	}

	f, err := os.Open(destPath)
	if err != nil {
		return BackupRecord{}, fmt.Errorf("open exported backup: %w", err)
	}
	defer f.Close()

	if _, err := io.Copy(w, f); err != nil {
		return BackupRecord{}, fmt.Errorf("stream exported backup: %w", err)
	}
	return rec, nil
}

// CreateLocalBackup generates a point-in-time gzipped SQLite snapshot in BackupDir()
// along with its fast-list metadata sidecar.
func (s *Store) CreateLocalBackup(ctx context.Context, opts CreateBackupOptions) (BackupRecord, error) {
	dir := s.BackupDir()
	if dir == "" {
		return BackupRecord{}, ErrBackupDirUnset
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return BackupRecord{}, fmt.Errorf("create backup directory: %w", err)
	}

	scope, err := NormalizeBackupScope(opts.Scope)
	if err != nil {
		return BackupRecord{}, err
	}
	opts.Scope = scope

	now := time.Now().UTC()
	prefix := scope
	if opts.Auto {
		prefix = "pre-restore"
	}
	id := fmt.Sprintf("owncore-backup-%s-%s-%s.db.gz", prefix, now.Format("20060102-150405"), randomShortHex(2))
	destPath := filepath.Join(dir, id)

	rec, err := s.buildBackupArchive(ctx, destPath, id, now, opts)
	if err != nil {
		return BackupRecord{}, err
	}

	metaBytes, err := json.MarshalIndent(rec, "", "  ")
	if err == nil {
		_ = writeFileAtomic(destPath+".meta.json", metaBytes, 0o600)
	}
	return rec, nil
}

func (s *Store) buildBackupArchive(ctx context.Context, destPath, id string, createdAt time.Time, opts CreateBackupOptions) (BackupRecord, error) {
	tmpDir, err := os.MkdirTemp("", "owncore-snap-*")
	if err != nil {
		return BackupRecord{}, fmt.Errorf("create snapshot temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	snapPath := filepath.Join(tmpDir, "snapshot.db")

	// Step 1: Flush buffered writes and take a consistent point-in-time snapshot via SQLite VACUUM INTO under writeMu.
	s.FlushPendingWrites(ctx)
	s.writeMu.Lock()
	vacuumSQL := fmt.Sprintf("VACUUM INTO '%s'", escapeSQLiteString(filepath.ToSlash(snapPath)))
	_, err = s.writeDB.ExecContext(ctx, vacuumSQL)
	s.writeMu.Unlock()
	if err != nil {
		return BackupRecord{}, fmt.Errorf("sqlite vacuum into snapshot: %w", err)
	}

	// Step 2: Open standalone snapshot DB to prune historical tables (if config-only),
	// stamp backup_meta, and gather summary counts without holding live DB locks.
	snapDSN := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(DELETE)&_pragma=foreign_keys(OFF)", filepath.ToSlash(snapPath))
	snapDB, err := sql.Open("sqlite", snapDSN)
	if err != nil {
		return BackupRecord{}, fmt.Errorf("open snapshot db: %w", err)
	}
	snapDB.SetMaxOpenConns(1)

	createdStr := createdAt.Format(time.RFC3339)
	note := sanitizeNote(opts.Note)

	var counts BackupCounts
	var schemaVer int
	var siteName string

	err = func() error {
		defer snapDB.Close()

		if opts.Scope == BackupScopeConfig {
			historyTables := []string{
				"probe_samples",
				"probe_rollup_5m",
				"probe_rollup_1h",
				"traceroute_snapshots",
				"host_metrics",
				"latest_probe_samples",
				"latest_traceroutes",
				"latest_host_metrics",
				"maintenance_state",
				"alert_events",
				"window_reports",
				"ingested_batches",
			}
			for _, tbl := range historyTables {
				if _, execErr := snapDB.ExecContext(ctx, `DELETE FROM `+tbl); execErr != nil {
					return fmt.Errorf("prune snapshot table %s: %w", tbl, execErr)
				}
			}
			_, _ = snapDB.ExecContext(ctx, `DELETE FROM sqlite_sequence WHERE name IN ('probe_samples','traceroute_snapshots','host_metrics','alert_events')`)
		}

		metaPayload, mErr := json.Marshal(embeddedBackupMeta{
			Scope:      opts.Scope,
			Note:       note,
			AppVersion: strings.TrimSpace(opts.AppVersion),
			CreatedAt:  createdStr,
			Auto:       opts.Auto,
		})
		if mErr != nil {
			return mErr
		}
		if _, execErr := snapDB.ExecContext(ctx,
			`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
			 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
			settingsKeyBackupMeta, string(metaPayload), createdStr,
		); execErr != nil {
			return fmt.Errorf("stamp backup metadata: %w", execErr)
		}

		if opts.Scope == BackupScopeConfig {
			if _, execErr := snapDB.ExecContext(ctx, `VACUUM`); execErr != nil {
				return fmt.Errorf("compact config snapshot: %w", execErr)
			}
		}

		counts = queryBackupCounts(ctx, snapDB)
		schemaVer = querySchemaVersion(ctx, snapDB)
		siteName = querySiteName(ctx, snapDB)
		return nil
	}()
	if err != nil {
		return BackupRecord{}, err
	}

	// Step 3: Gzip-compress standalone snapshot atomically into destPath while computing SHA-256.
	srcFile, err := os.Open(snapPath)
	if err != nil {
		return BackupRecord{}, fmt.Errorf("open snapshot file: %w", err)
	}
	defer srcFile.Close()

	fi, err := srcFile.Stat()
	if err != nil {
		return BackupRecord{}, err
	}
	uncompressedBytes := fi.Size()

	tmpOut, err := os.CreateTemp(filepath.Dir(destPath), ".backup-*.tmp")
	if err != nil {
		return BackupRecord{}, fmt.Errorf("create backup temp output: %w", err)
	}
	tmpOutPath := tmpOut.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmpOut.Close()
			_ = os.Remove(tmpOutPath)
		}
	}()

	hasher := sha256.New()
	cw := &countingWriter{w: io.MultiWriter(tmpOut, hasher)}
	gz, err := gzip.NewWriterLevel(cw, gzip.DefaultCompression)
	if err != nil {
		return BackupRecord{}, err
	}
	gz.Name = "owncore.db"
	gz.ModTime = createdAt

	if _, err := io.Copy(gz, srcFile); err != nil {
		_ = gz.Close()
		return BackupRecord{}, fmt.Errorf("compress backup snapshot: %w", err)
	}
	if err := gz.Close(); err != nil {
		return BackupRecord{}, fmt.Errorf("finalize gzip stream: %w", err)
	}
	if err := tmpOut.Sync(); err != nil {
		return BackupRecord{}, fmt.Errorf("sync backup output: %w", err)
	}
	if err := tmpOut.Close(); err != nil {
		return BackupRecord{}, err
	}
	if err := os.Chmod(tmpOutPath, 0o600); err != nil {
		_ = os.Chmod(tmpOutPath, 0o644)
	}
	if err := os.Rename(tmpOutPath, destPath); err != nil {
		return BackupRecord{}, fmt.Errorf("move backup file into place: %w", err)
	}
	cleanupTmp = false

	return BackupRecord{
		ID:                id,
		Filename:          id,
		Scope:             opts.Scope,
		Format:            "sqlite+gzip",
		Note:              note,
		AppVersion:        strings.TrimSpace(opts.AppVersion),
		SchemaVersion:     schemaVer,
		SiteName:          siteName,
		SizeBytes:         cw.n,
		UncompressedBytes: uncompressedBytes,
		SHA256:            hex.EncodeToString(hasher.Sum(nil)),
		CreatedAt:         createdStr,
		Auto:              opts.Auto,
		Counts:            counts,
	}, nil
}

// ListLocalBackups returns all saved server-side backup snapshots sorted newest first.
func (s *Store) ListLocalBackups(ctx context.Context) ([]BackupRecord, int64, error) {
	dir := s.BackupDir()
	if dir == "" {
		return []BackupRecord{}, 0, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []BackupRecord{}, 0, nil
		}
		return nil, 0, fmt.Errorf("read backup directory: %w", err)
	}

	records := make([]BackupRecord, 0, len(entries))
	var totalBytes int64
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if _, err := validateBackupID(name); err != nil {
			continue
		}
		fullPath := filepath.Join(dir, name)
		fi, err := entry.Info()
		if err != nil || fi.Size() <= 0 {
			continue
		}
		totalBytes += fi.Size()

		rec, ok := readBackupSidecar(fullPath + ".meta.json")
		if ok && rec.SizeBytes == fi.Size() {
			rec.ID = name
			rec.Filename = name
			records = append(records, rec)
			continue
		}

		// Fallback: inspect archive directly (e.g. file placed manually in backups/).
		f, openErr := os.Open(fullPath)
		if openErr != nil {
			continue
		}
		inspectRes, inspErr := InspectBackupReader(ctx, f)
		_ = f.Close()
		if inspErr != nil {
			continue
		}
		created := inspectRes.CreatedAt
		if created == "" {
			created = fi.ModTime().UTC().Format(time.RFC3339)
		}
		rec = BackupRecord{
			ID:                name,
			Filename:          name,
			Scope:             inspectRes.Scope,
			Format:            inspectRes.Format,
			Note:              inspectRes.Note,
			AppVersion:        inspectRes.AppVersion,
			SchemaVersion:     inspectRes.SchemaVersion,
			SiteName:          inspectRes.SiteName,
			SizeBytes:         fi.Size(),
			UncompressedBytes: inspectRes.UncompressedBytes,
			SHA256:            inspectRes.SHA256,
			CreatedAt:         created,
			Counts:            inspectRes.Counts,
		}
		records = append(records, rec)
	}

	sort.Slice(records, func(i, j int) bool {
		if records[i].CreatedAt != records[j].CreatedAt {
			return records[i].CreatedAt > records[j].CreatedAt
		}
		return records[i].ID > records[j].ID
	})

	return records, totalBytes, nil
}

// LocalBackupPath resolves and verifies a saved backup ID inside BackupDir().
func (s *Store) LocalBackupPath(id string) (string, error) {
	dir := s.BackupDir()
	if dir == "" {
		return "", ErrBackupNotFound
	}
	cleanID, err := validateBackupID(id)
	if err != nil {
		return "", ErrBackupNotFound
	}
	fullPath := filepath.Join(dir, cleanID)
	fi, err := os.Stat(fullPath)
	if err != nil || fi.IsDir() {
		return "", ErrBackupNotFound
	}
	return fullPath, nil
}

// DeleteLocalBackup deletes a saved server-side backup file and its metadata sidecar.
func (s *Store) DeleteLocalBackup(id string) error {
	fullPath, err := s.LocalBackupPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(fullPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrBackupNotFound
		}
		return fmt.Errorf("remove backup file: %w", err)
	}
	_ = os.Remove(fullPath + ".meta.json")
	return nil
}

// InspectBackupReader validates a backup stream (gzipped SQLite or plain SQLite) without
// modifying the live database, returning its schema version and table counts.
func InspectBackupReader(ctx context.Context, r io.Reader) (BackupInspectResult, error) {
	tmpDir, err := os.MkdirTemp("", "owncore-inspect-*")
	if err != nil {
		return BackupInspectResult{}, fmt.Errorf("create inspect temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	stagedPath, res, err := stageAndValidateBackup(ctx, r, tmpDir, false)
	_ = stagedPath
	return res, err
}

// RestoreFromLocalBackup restores the live database atomically from a saved local backup ID.
func (s *Store) RestoreFromLocalBackup(ctx context.Context, id string, opts RestoreOptions) (RestoreResult, error) {
	fullPath, err := s.LocalBackupPath(id)
	if err != nil {
		return RestoreResult{}, err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("open local backup: %w", err)
	}
	defer f.Close()
	return s.RestoreFromReader(ctx, f, opts)
}

// RestoreFromReader validates an uploaded/local backup stream, optionally creates a pre-restore
// safety snapshot, and atomically applies the backup inside a single SQLite write transaction
// without closing live reader/writer handles (safe on both Windows and Linux).
func (s *Store) RestoreFromReader(ctx context.Context, r io.Reader, opts RestoreOptions) (RestoreResult, error) {
	mode, err := NormalizeRestoreMode(opts.Mode)
	if err != nil {
		return RestoreResult{}, err
	}
	opts.Mode = mode

	tmpDir, err := os.MkdirTemp("", "owncore-restore-*")
	if err != nil {
		return RestoreResult{}, fmt.Errorf("create restore temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// Stage, verify integrity (PRAGMA quick_check + schema validation), and migrate older schemas forward.
	stagedPath, inspectRes, err := stageAndValidateBackup(ctx, r, tmpDir, true)
	if err != nil {
		return RestoreResult{}, err
	}

	var safetyBackup *BackupRecord
	if opts.CreateSafetyBackup && s.BackupDir() != "" {
		rec, bErr := s.CreateLocalBackup(ctx, CreateBackupOptions{
			Scope:      BackupScopeFull,
			Note:       "恢复前自动保护快照",
			AppVersion: opts.AppVersion,
			Auto:       true,
		})
		if bErr != nil {
			return RestoreResult{}, fmt.Errorf("create pre-restore safety backup: %w", bErr)
		}
		safetyBackup = &rec
	}

	preserveAdmin := opts.PreserveAdminAuth
	// Never allow restoring zero admin users into a running instance.
	if !preserveAdmin && inspectRes.Counts.AdminUsers == 0 {
		preserveAdmin = true
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.secretMu.RLock()
	prevSecret := append([]byte(nil), s.sessionSecret...)
	s.secretMu.RUnlock()

	prevAdminDigest, _ := s.adminUsersDigest(ctx)

	conn, err := s.writeDB.Conn(ctx)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("acquire sqlite write connection: %w", err)
	}
	attached := false
	defer func() {
		if conn == nil {
			return
		}
		if attached {
			_, _ = conn.ExecContext(context.Background(), `DETACH DATABASE backup_src`)
		}
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`)
		_ = conn.Close()
	}()

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return RestoreResult{}, fmt.Errorf("disable foreign keys for restore: %w", err)
	}

	attachSQL := fmt.Sprintf("ATTACH DATABASE '%s' AS backup_src", escapeSQLiteString(filepath.ToSlash(stagedPath)))
	if _, err := conn.ExecContext(ctx, attachSQL); err != nil {
		return RestoreResult{}, fmt.Errorf("attach backup database: %w", err)
	}
	attached = true

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return RestoreResult{}, fmt.Errorf("begin restore transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()

	// 1. Restore settings table (skipping backup_meta; preserving auth_session_secret if preserveAdmin).
	if preserveAdmin {
		if _, err := conn.ExecContext(ctx, `DELETE FROM main.settings WHERE key != ?`, settingsKeySessionSecret); err != nil {
			return RestoreResult{}, fmt.Errorf("clear settings: %w", err)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT OR REPLACE INTO main.settings (key, value_json, updated_at)
			 SELECT key, value_json, updated_at FROM backup_src.settings
			 WHERE key NOT IN (?, ?)`,
			settingsKeySessionSecret, settingsKeyBackupMeta,
		); err != nil {
			return RestoreResult{}, fmt.Errorf("restore settings: %w", err)
		}
	} else {
		if _, err := conn.ExecContext(ctx, `DELETE FROM main.settings`); err != nil {
			return RestoreResult{}, fmt.Errorf("clear settings: %w", err)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT OR REPLACE INTO main.settings (key, value_json, updated_at)
			 SELECT key, value_json, updated_at FROM backup_src.settings
			 WHERE key != ?`,
			settingsKeyBackupMeta,
		); err != nil {
			return RestoreResult{}, fmt.Errorf("restore settings: %w", err)
		}
	}

	// 2. Restore admin_users only when explicitly requested and backup contains admins.
	if !preserveAdmin {
		if err := copyTableColumnsTx(ctx, conn, "admin_users"); err != nil {
			return RestoreResult{}, fmt.Errorf("restore admin_users: %w", err)
		}
	}

	// 3. Restore core configuration and inventory tables.
	configTables := []string{
		"monitor_nodes",
		"servers",
		"alert_rules",
		"alert_channels",
		"report_time_windows",
	}
	for _, tbl := range configTables {
		if err := copyTableColumnsTx(ctx, conn, tbl); err != nil {
			return RestoreResult{}, fmt.Errorf("restore table %s: %w", tbl, err)
		}
	}

	// 4. Restore or reconcile historical tables according to mode.
	historyTables := []string{
		"ingested_batches",
		"probe_samples",
		"probe_rollup_5m",
		"probe_rollup_1h",
		"traceroute_snapshots",
		"host_metrics",
		"latest_probe_samples",
		"latest_traceroutes",
		"latest_host_metrics",
		"alert_events",
		"window_reports",
	}
	if mode == RestoreModeFull {
		for _, tbl := range historyTables {
			if err := copyTableColumnsTx(ctx, conn, tbl); err != nil {
				return RestoreResult{}, fmt.Errorf("restore table %s: %w", tbl, err)
			}
		}
		// Reset maintenance watermarks so incremental downsampling reconciles cleanly on restored data.
		if _, err := conn.ExecContext(ctx, `DELETE FROM main.maintenance_state`); err != nil {
			return RestoreResult{}, fmt.Errorf("reset maintenance_state: %w", err)
		}
	} else {
		// Config-only restore: preserve existing historical metrics for matching servers/nodes,
		// while pruning orphaned rows so foreign key constraints stay 100% consistent.
		cleanupQueries := []string{
			`DELETE FROM main.probe_samples WHERE server_id NOT IN (SELECT id FROM main.servers) OR probe_node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`DELETE FROM main.probe_rollup_5m WHERE server_id NOT IN (SELECT id FROM main.servers) OR probe_node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`DELETE FROM main.probe_rollup_1h WHERE server_id NOT IN (SELECT id FROM main.servers) OR probe_node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`DELETE FROM main.traceroute_snapshots WHERE server_id NOT IN (SELECT id FROM main.servers) OR probe_node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`DELETE FROM main.host_metrics WHERE node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`DELETE FROM main.latest_probe_samples WHERE server_id NOT IN (SELECT id FROM main.servers) OR probe_node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`DELETE FROM main.latest_traceroutes WHERE server_id NOT IN (SELECT id FROM main.servers) OR probe_node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`DELETE FROM main.latest_host_metrics WHERE node_id NOT IN (SELECT id FROM main.monitor_nodes)`,
			`UPDATE main.alert_events SET rule_id = NULL WHERE rule_id IS NOT NULL AND rule_id NOT IN (SELECT id FROM main.alert_rules)`,
		}
		for _, q := range cleanupQueries {
			if _, err := conn.ExecContext(ctx, q); err != nil {
				return RestoreResult{}, fmt.Errorf("reconcile historical references: %w", err)
			}
		}
	}

	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return RestoreResult{}, fmt.Errorf("commit restore transaction: %w", err)
	}
	committed = true

	if _, err := conn.ExecContext(ctx, `DETACH DATABASE backup_src`); err != nil {
		return RestoreResult{}, fmt.Errorf("detach backup database: %w", err)
	}
	attached = false

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		return RestoreResult{}, fmt.Errorf("re-enable foreign keys: %w", err)
	}

	// Verify foreign-key integrity post-restore.
	fkRows, err := conn.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err == nil {
		hasFKViolation := fkRows.Next()
		_ = fkRows.Close()
		if hasFKViolation {
			return RestoreResult{}, errors.New("foreign key check failed after restore")
		}
	}

	// Release dedicated conn before calling helper methods on s.writeDB (MaxOpenConns=1).
	_ = conn.Close()
	conn = nil

	s.wb.resetAll()
	s.cache.invalidateAll()

	// Re-verify platform invariants (session secret, default settings, center node, report windows).
	newSecret, err := s.ensureSessionSecret(ctx)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("reload session secret: %w", err)
	}
	s.setSessionSecret(newSecret)

	settings, err := s.ensureDefaultSettings(ctx)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("ensure settings after restore: %w", err)
	}
	if err := s.ensureCenterNode(ctx, settings); err != nil {
		return RestoreResult{}, fmt.Errorf("ensure center node after restore: %w", err)
	}
	if err := s.ensureDefaultReportTimeWindows(ctx); err != nil {
		return RestoreResult{}, fmt.Errorf("ensure report windows after restore: %w", err)
	}

	_, _ = s.writeDB.ExecContext(ctx, `PRAGMA incremental_vacuum(400)`)
	_, _ = s.writeDB.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)

	newAdminDigest, _ := s.adminUsersDigest(ctx)
	reloginRequired := !preserveAdmin && (!bytes.Equal(prevSecret, newSecret) || prevAdminDigest != newAdminDigest)

	summary := queryBackupCounts(ctx, s.writeDB)
	return RestoreResult{
		Mode:              mode,
		PreserveAdminAuth: preserveAdmin,
		ReloginRequired:   reloginRequired,
		Summary:           summary,
		SafetyBackup:      safetyBackup,
	}, nil
}

func (s *Store) adminUsersDigest(ctx context.Context) (string, error) {
	rows, err := s.writeDB.QueryContext(ctx, `SELECT username, password_hash FROM admin_users ORDER BY username ASC`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var u, p string
		if err := rows.Scan(&u, &p); err != nil {
			return "", err
		}
		_, _ = h.Write([]byte(u))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), rows.Err()
}

func copyTableColumnsTx(ctx context.Context, conn *sql.Conn, table string) error {
	mainCols, err := queryTableColumnsConn(ctx, conn, "main", table)
	if err != nil {
		return err
	}
	srcCols, err := queryTableColumnsConn(ctx, conn, "backup_src", table)
	if err != nil {
		return err
	}
	srcSet := make(map[string]struct{}, len(srcCols))
	for _, c := range srcCols {
		srcSet[c] = struct{}{}
	}
	common := make([]string, 0, len(mainCols))
	for _, c := range mainCols {
		if _, ok := srcSet[c]; ok {
			common = append(common, `"`+strings.ReplaceAll(c, `"`, `""`)+`"`)
		}
	}
	if len(common) == 0 {
		return fmt.Errorf("no common columns for table %s", table)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM main.`+table); err != nil {
		return err
	}
	colList := strings.Join(common, ", ")
	copySQL := fmt.Sprintf("INSERT INTO main.%s (%s) SELECT %s FROM backup_src.%s", table, colList, colList, table)
	if _, err := conn.ExecContext(ctx, copySQL); err != nil {
		return err
	}
	return nil
}

func queryTableColumnsConn(ctx context.Context, conn *sql.Conn, schema, table string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, fmt.Sprintf("PRAGMA %s.table_info(%s)", schema, table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make([]string, 0, 16)
	for rows.Next() {
		var (
			cid     int
			name    string
			colType string
			notNull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

func stageAndValidateBackup(ctx context.Context, r io.Reader, tmpDir string, migrateForward bool) (string, BackupInspectResult, error) {
	if r == nil {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 空文件", ErrInvalidBackupFile)
	}

	rawPath := filepath.Join(tmpDir, "upload.raw")
	rawFile, err := os.Create(rawPath)
	if err != nil {
		return "", BackupInspectResult{}, fmt.Errorf("create upload temp file: %w", err)
	}
	hasher := sha256.New()
	lim := io.LimitReader(r, MaxBackupUploadBytes+1)
	compressedBytes, copyErr := io.Copy(io.MultiWriter(rawFile, hasher), lim)
	closeErr := rawFile.Close()
	if copyErr != nil {
		return "", BackupInspectResult{}, fmt.Errorf("read backup stream: %w", copyErr)
	}
	if closeErr != nil {
		return "", BackupInspectResult{}, closeErr
	}
	if compressedBytes == 0 {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 备份文件为空", ErrInvalidBackupFile)
	}
	if compressedBytes > MaxBackupUploadBytes {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 备份文件超过大小上限 (%d MiB)", ErrInvalidBackupFile, MaxBackupUploadBytes>>20)
	}
	shaHex := hex.EncodeToString(hasher.Sum(nil))

	// Sniff magic header bytes.
	rf, err := os.Open(rawPath)
	if err != nil {
		return "", BackupInspectResult{}, err
	}
	header := make([]byte, 16)
	n, _ := io.ReadFull(rf, header)
	_ = rf.Close()
	if n < 2 {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 文件内容过短", ErrInvalidBackupFile)
	}

	stagedPath := filepath.Join(tmpDir, "staged.db")
	var format string
	var uncompressedBytes int64

	switch {
	case header[0] == 0x1f && header[1] == 0x8b:
		format = "sqlite+gzip"
		in, openErr := os.Open(rawPath)
		if openErr != nil {
			return "", BackupInspectResult{}, openErr
		}
		gz, gzErr := gzip.NewReader(in)
		if gzErr != nil {
			_ = in.Close()
			return "", BackupInspectResult{}, fmt.Errorf("%w: 无效的 Gzip 压缩文件", ErrInvalidBackupFile)
		}
		out, createErr := os.Create(stagedPath)
		if createErr != nil {
			_ = gz.Close()
			_ = in.Close()
			return "", BackupInspectResult{}, createErr
		}
		uncompressedBytes, copyErr = io.Copy(out, io.LimitReader(gz, MaxBackupDecompressedBytes+1))
		_ = gz.Close()
		_ = in.Close()
		_ = out.Close()
		if copyErr != nil {
			return "", BackupInspectResult{}, fmt.Errorf("%w: 解压备份文件失败: %v", ErrInvalidBackupFile, copyErr)
		}
		if uncompressedBytes > MaxBackupDecompressedBytes {
			return "", BackupInspectResult{}, fmt.Errorf("%w: 解压后数据库超过大小上限 (%d MiB)", ErrInvalidBackupFile, MaxBackupDecompressedBytes>>20)
		}
	case n >= len(sqliteHeaderMagic) && bytes.Equal(header[:len(sqliteHeaderMagic)], sqliteHeaderMagic):
		format = "sqlite"
		uncompressedBytes = compressedBytes
		if err := os.Rename(rawPath, stagedPath); err != nil {
			if cpErr := copyFile(rawPath, stagedPath); cpErr != nil {
				return "", BackupInspectResult{}, cpErr
			}
		}
	default:
		return "", BackupInspectResult{}, fmt.Errorf("%w: 不支持的文件格式（请上传 .db.gz 或 SQLite .db 文件）", ErrInvalidBackupFile)
	}

	// Verify decompressed file begins with valid SQLite 3 magic header.
	sf, err := os.Open(stagedPath)
	if err != nil {
		return "", BackupInspectResult{}, err
	}
	magic := make([]byte, len(sqliteHeaderMagic))
	mn, _ := io.ReadFull(sf, magic)
	_ = sf.Close()
	if mn < len(sqliteHeaderMagic) || !bytes.Equal(magic, sqliteHeaderMagic) {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 解压后内容不是有效的 SQLite 数据库文件", ErrInvalidBackupFile)
	}

	// Open staged SQLite database and validate integrity + OwnCore.Ping schema.
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(DELETE)", filepath.ToSlash(stagedPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 无法打开 SQLite 数据库: %v", ErrInvalidBackupFile, err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()

	var checkResult string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&checkResult); err != nil || !strings.EqualFold(strings.TrimSpace(checkResult), "ok") {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 数据库完整性校验失败 (%s)", ErrInvalidBackupFile, checkResult)
	}

	requiredTables := []string{"settings", "servers", "monitor_nodes", "alert_rules", "alert_channels"}
	existingTables := make(map[string]bool, 16)
	tRows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 读取数据表目录失败", ErrInvalidBackupFile)
	}
	for tRows.Next() {
		var name string
		if scanErr := tRows.Scan(&name); scanErr == nil {
			existingTables[name] = true
		}
	}
	_ = tRows.Close()

	for _, req := range requiredTables {
		if !existingTables[req] {
			return "", BackupInspectResult{}, fmt.Errorf("%w: 缺少 OwnCore.Ping 核心数据表 %s", ErrInvalidBackupFile, req)
		}
	}

	schemaVer := querySchemaVersion(ctx, db)
	maxSupported := latestMigrationVersion()
	if schemaVer > maxSupported {
		return "", BackupInspectResult{}, fmt.Errorf("%w: 备份数据结构版本 (v%d) 高于当前主控支持版本 (v%d)，请先升级程序", ErrInvalidBackupFile, schemaVer, maxSupported)
	}

	if migrateForward {
		if err := runMigrations(ctx, db); err != nil {
			return "", BackupInspectResult{}, fmt.Errorf("%w: 迁移旧版备份数据结构失败: %v", ErrInvalidBackupFile, err)
		}
		schemaVer = querySchemaVersion(ctx, db)
	}

	counts := queryBackupCounts(ctx, db)
	siteName := querySiteName(ctx, db)
	meta := queryEmbeddedBackupMeta(ctx, db)

	scope := meta.Scope
	if scope == "" {
		if counts.RawSamples+counts.Rollup5m+counts.Rollup1h+counts.TraceSnapshots+counts.HostMetrics+counts.AlertEvents+counts.WindowReports == 0 {
			scope = BackupScopeConfig
		} else {
			scope = BackupScopeFull
		}
	}

	return stagedPath, BackupInspectResult{
		Valid:             true,
		Format:            format,
		Scope:             scope,
		AppVersion:        meta.AppVersion,
		SchemaVersion:     schemaVer,
		SiteName:          siteName,
		Note:              meta.Note,
		CreatedAt:         meta.CreatedAt,
		CompressedBytes:   compressedBytes,
		UncompressedBytes: uncompressedBytes,
		SHA256:            shaHex,
		Counts:            counts,
	}, nil
}

func querySchemaVersion(ctx context.Context, db *sql.DB) int {
	var ver sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&ver); err != nil || !ver.Valid {
		return 0
	}
	return int(ver.Int64)
}

func querySiteName(ctx context.Context, db *sql.DB) string {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeySystem).Scan(&raw); err != nil {
		return ""
	}
	settings, err := unmarshalSystemSettings(raw)
	if err != nil {
		return ""
	}
	return settings.SiteName
}

func queryEmbeddedBackupMeta(ctx context.Context, db *sql.DB) embeddedBackupMeta {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeyBackupMeta).Scan(&raw); err != nil {
		return embeddedBackupMeta{}
	}
	var meta embeddedBackupMeta
	_ = json.Unmarshal([]byte(raw), &meta)
	return meta
}

func queryBackupCounts(ctx context.Context, db *sql.DB) BackupCounts {
	countTable := func(tbl string) int64 {
		var n int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM `+tbl).Scan(&n); err != nil {
			return 0
		}
		return n
	}
	return BackupCounts{
		Servers:        countTable("servers"),
		Nodes:          countTable("monitor_nodes"),
		AlertRules:     countTable("alert_rules"),
		AlertChannels:  countTable("alert_channels"),
		ReportWindows:  countTable("report_time_windows"),
		RawSamples:     countTable("probe_samples"),
		Rollup5m:       countTable("probe_rollup_5m"),
		Rollup1h:       countTable("probe_rollup_1h"),
		TraceSnapshots: countTable("traceroute_snapshots"),
		HostMetrics:    countTable("host_metrics"),
		AlertEvents:    countTable("alert_events"),
		WindowReports:  countTable("window_reports"),
		AdminUsers:     countTable("admin_users"),
	}
}

func readBackupSidecar(path string) (BackupRecord, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return BackupRecord{}, false
	}
	var rec BackupRecord
	if err := json.Unmarshal(raw, &rec); err != nil || rec.ID == "" {
		return BackupRecord{}, false
	}
	return rec, true
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".meta-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, perm)
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
