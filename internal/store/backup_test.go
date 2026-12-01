package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"owncore.ping/internal/model"
)

func seedBackupFixtureStore(t *testing.T, st *Store) (srv1ID, srv2ID, probeID, ruleID, chanID string) {
	t.Helper()
	ctx := context.Background()

	if _, _, _, err := st.EnsureBootstrapAdmin(ctx, "admin", "AlphaPass123!"); err != nil {
		t.Fatalf("EnsureBootstrapAdmin: %v", err)
	}

	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.SiteName = "AlphaPing"
	settings.ProbeIntervalSec = 20
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	probeNode, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "东京探针",
		Role:       model.RoleBoth,
		RegionCode: "JP",
		RegionName: "日本",
		Latitude:   35.69,
		Longitude:  139.69,
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	probeID = probeNode.ID

	srv1, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "香港节点",
		GroupName:   "亚太",
		Host:        "hk.example.com",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("CreateServer 1: %v", err)
	}
	srv1ID = srv1.ID

	srv2, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "新加坡节点",
		GroupName:   "亚太",
		Host:        "sg.example.com",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("CreateServer 2: %v", err)
	}
	srv2ID = srv2.ID

	ch, err := st.CreateAlertChannel(ctx, model.AlertChannel{
		Name:        "测试 Webhook",
		ChannelType: model.AlertChannelWebhook,
		Config:      map[string]any{"url": "https://example.invalid/hook"},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("CreateAlertChannel: %v", err)
	}
	chanID = ch.ID

	rule, err := st.CreateAlertRule(ctx, model.AlertRule{
		Name:        "高延迟告警",
		RuleType:    model.AlertRuleLatency,
		Threshold:   180,
		Consecutive: 2,
		CooldownSec: 300,
		ChannelIDs:  []string{ch.ID},
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("CreateAlertRule: %v", err)
	}
	ruleID = rule.ID

	now := time.Now().UTC().Unix()
	if _, _, err := st.IngestProbeBatch(ctx, "batch-seed-1", model.DefaultCenterNodeID,
		[]model.ProbeSample{
			{
				ServerID:    srv1ID,
				ProbeNodeID: model.DefaultCenterNodeID,
				TsUnix:      now - 60,
				ResolvedIP:  "45.134.88.12",
				TCPAvgMs:    32.5,
				EffectiveMs: 32.5,
				Reachable:   true,
			},
			{
				ServerID:    srv2ID,
				ProbeNodeID: probeID,
				TsUnix:      now - 30,
				ResolvedIP:  "149.118.63.191",
				TCPAvgMs:    78.2,
				EffectiveMs: 78.2,
				Reachable:   true,
			},
		},
		[]model.TracerouteSnapshot{
			{
				ServerID:         srv1ID,
				ProbeNodeID:      model.DefaultCenterNodeID,
				TsUnix:           now - 60,
				ResolvedIP:       "45.134.88.12",
				EntryCountry:     "HK",
				EntryCountryName: "香港",
				EntryCity:        "香港",
				HopCount:         6,
				CountryPath:      []string{"CN", "HK"},
				PrimaryCarrier:   "CN2 GIA/GT",
			},
		},
	); err != nil {
		t.Fatalf("IngestProbeBatch: %v", err)
	}

	if err := st.InsertHostMetric(ctx, model.HostMetric{
		NodeID:    probeID,
		TsUnix:    now - 20,
		CPUPct:    22.5,
		MemUsed:   1024,
		MemTotal:  4096,
		DiskUsed:  2048,
		DiskTotal: 8192,
	}); err != nil {
		t.Fatalf("InsertHostMetric: %v", err)
	}

	if _, err := st.InsertAlertEvent(ctx, model.AlertEvent{
		RuleID:    ruleID,
		RuleName:  rule.Name,
		TargetID:  srv1ID,
		EventType: model.AlertRuleLatency,
		Severity:  model.SeverityWarn,
		Title:     "延迟升高测试",
		TsUnix:    now - 10,
	}); err != nil {
		t.Fatalf("InsertAlertEvent: %v", err)
	}

	return srv1ID, srv2ID, probeID, ruleID, chanID
}

func TestBackupExportLocalSnapshotsAndConfigScope(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "owncore.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	seedBackupFixtureStore(t, st)

	// 1. Create full local snapshot.
	fullRec, err := st.CreateLocalBackup(ctx, CreateBackupOptions{
		Scope:      BackupScopeFull,
		Note:       "升级前全量备份",
		AppVersion: "1.0.6",
	})
	if err != nil {
		t.Fatalf("CreateLocalBackup(full): %v", err)
	}
	if fullRec.Scope != BackupScopeFull || fullRec.Format != "sqlite+gzip" || fullRec.SizeBytes <= 0 || fullRec.SHA256 == "" {
		t.Fatalf("unexpected full backup metadata: %+v", fullRec)
	}
	if fullRec.Counts.Servers != 2 || fullRec.Counts.RawSamples != 2 || fullRec.Counts.TraceSnapshots != 1 || fullRec.Counts.AlertEvents != 1 || fullRec.Counts.HostMetrics != 1 {
		t.Fatalf("unexpected full backup counts: %+v", fullRec.Counts)
	}

	// 2. Create config-only local snapshot and verify history tables are pruned.
	cfgRec, err := st.CreateLocalBackup(ctx, CreateBackupOptions{
		Scope:      BackupScopeConfig,
		Note:       "轻量配置备份",
		AppVersion: "1.0.6",
	})
	if err != nil {
		t.Fatalf("CreateLocalBackup(config): %v", err)
	}
	if cfgRec.Scope != BackupScopeConfig || cfgRec.Counts.Servers != 2 || cfgRec.Counts.AlertRules != 1 || cfgRec.Counts.AlertChannels != 1 {
		t.Fatalf("unexpected config backup metadata: %+v", cfgRec)
	}
	if cfgRec.Counts.RawSamples != 0 || cfgRec.Counts.TraceSnapshots != 0 || cfgRec.Counts.HostMetrics != 0 || cfgRec.Counts.AlertEvents != 0 {
		t.Fatalf("expected zero historical records in config-only backup, got: %+v", cfgRec.Counts)
	}

	// 3. List local backups (newest first) and inspect streamed export.
	list, totalBytes, err := st.ListLocalBackups(ctx)
	if err != nil {
		t.Fatalf("ListLocalBackups: %v", err)
	}
	if len(list) != 2 || totalBytes != fullRec.SizeBytes+cfgRec.SizeBytes {
		t.Fatalf("unexpected list result: len=%d totalBytes=%d", len(list), totalBytes)
	}

	var buf bytes.Buffer
	expRec, err := st.ExportBackupToWriter(ctx, &buf, CreateBackupOptions{
		Scope:      BackupScopeFull,
		AppVersion: "1.0.6",
	})
	if err != nil {
		t.Fatalf("ExportBackupToWriter: %v", err)
	}
	inspected, err := InspectBackupReader(ctx, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("InspectBackupReader: %v", err)
	}
	if !inspected.Valid || inspected.Format != "sqlite+gzip" || inspected.SiteName != "AlphaPing" || inspected.SHA256 != expRec.SHA256 {
		t.Fatalf("unexpected inspect result: %+v", inspected)
	}

	// 4. Delete local backup and verify path traversal rejection.
	if err := st.DeleteLocalBackup("../owncore.db"); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("expected ErrBackupNotFound on path traversal, got: %v", err)
	}
	if err := st.DeleteLocalBackup(cfgRec.ID); err != nil {
		t.Fatalf("DeleteLocalBackup: %v", err)
	}
	listAfter, _, err := st.ListLocalBackups(ctx)
	if err != nil || len(listAfter) != 1 || listAfter[0].ID != fullRec.ID {
		t.Fatalf("unexpected list after delete: len=%d err=%v", len(listAfter), err)
	}
}

func TestBackupLiveRestorePreserveAndReplaceAdmin(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "owncore.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	srv1ID, srv2ID, _, _, _ := seedBackupFixtureStore(t, st)

	// Take full snapshot of State A ("AlphaPing", 2 servers, AlphaPass123!).
	snapA, err := st.CreateLocalBackup(ctx, CreateBackupOptions{
		Scope:      BackupScopeFull,
		Note:       "State A",
		AppVersion: "1.0.6",
	})
	if err != nil {
		t.Fatalf("CreateLocalBackup State A: %v", err)
	}

	// Mutate live DB to State B: rename site, delete srv2, clear history, change password.
	sB, _ := st.GetSettings(ctx)
	sB.SiteName = "BetaPing"
	if _, err := st.SaveSettings(ctx, sB); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteServer(ctx, srv2ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ClearHistoricalData(ctx, "all"); err != nil {
		t.Fatal(err)
	}
	if err := st.ChangeAdminPassword(ctx, "admin", "AlphaPass123!", "BetaPass456!"); err != nil {
		t.Fatal(err)
	}
	tokenB, err := st.SignSessionToken("admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Restore State A with PreserveAdminAuth=true & CreateSafetyBackup=true.
	res, err := st.RestoreFromLocalBackup(ctx, snapA.ID, RestoreOptions{
		Mode:               RestoreModeFull,
		PreserveAdminAuth:  true,
		CreateSafetyBackup: true,
		AppVersion:         "1.0.6",
	})
	if err != nil {
		t.Fatalf("RestoreFromLocalBackup(preserveAdmin=true): %v", err)
	}
	if !res.PreserveAdminAuth || res.ReloginRequired {
		t.Fatalf("expected PreserveAdminAuth=true and ReloginRequired=false, got: %+v", res)
	}
	if res.SafetyBackup == nil || !res.SafetyBackup.Auto {
		t.Fatalf("expected automatic pre-restore safety backup, got: %+v", res.SafetyBackup)
	}

	gotSettings, _ := st.GetSettings(ctx)
	if gotSettings.SiteName != "AlphaPing" {
		t.Fatalf("expected restored siteName AlphaPing, got %q", gotSettings.SiteName)
	}
	srvs, _ := st.ListServers(ctx, false)
	if len(srvs) != 2 {
		t.Fatalf("expected 2 restored servers, got %d", len(srvs))
	}
	if res.Summary.RawSamples != 2 || res.Summary.TraceSnapshots != 1 || res.Summary.AlertEvents != 1 {
		t.Fatalf("expected historical records restored, got: %+v", res.Summary)
	}
	// Current admin password (BetaPass456!) & active session cookie MUST still work.
	if _, err := st.AuthenticateAdmin(ctx, "admin", "BetaPass456!"); err != nil {
		t.Fatalf("expected preserved admin password BetaPass456! to remain valid: %v", err)
	}
	if user, ok := st.VerifySessionToken(tokenB); !ok || user != "admin" {
		t.Fatalf("expected active session token to remain valid after preserveAdmin restore")
	}

	// 2. Restore State A with PreserveAdminAuth=false -> restores AlphaPass123! and marks ReloginRequired=true.
	resReplace, err := st.RestoreFromLocalBackup(ctx, snapA.ID, RestoreOptions{
		Mode:               RestoreModeFull,
		PreserveAdminAuth:  false,
		CreateSafetyBackup: false,
	})
	if err != nil {
		t.Fatalf("RestoreFromLocalBackup(preserveAdmin=false): %v", err)
	}
	if resReplace.PreserveAdminAuth || !resReplace.ReloginRequired {
		t.Fatalf("expected PreserveAdminAuth=false and ReloginRequired=true, got: %+v", resReplace)
	}
	if _, err := st.AuthenticateAdmin(ctx, "admin", "AlphaPass123!"); err != nil {
		t.Fatalf("expected restored admin password AlphaPass123! to work: %v", err)
	}
	if _, err := st.AuthenticateAdmin(ctx, "admin", "BetaPass456!"); err == nil {
		t.Fatalf("expected BetaPass456! to be replaced by restored AlphaPass123!")
	}

	// 3. Verify pre-restore safety snapshot can roll back to State B (1 server: srv1ID).
	rollbackRes, err := st.RestoreFromLocalBackup(ctx, res.SafetyBackup.ID, RestoreOptions{
		Mode:               RestoreModeFull,
		PreserveAdminAuth:  true,
		CreateSafetyBackup: false,
	})
	if err != nil {
		t.Fatalf("rollback via safety backup failed: %v", err)
	}
	if rollbackRes.Summary.Servers != 1 {
		t.Fatalf("expected rollback to State B with 1 server, got %+v", rollbackRes.Summary)
	}
	gotSrv, err := st.GetServer(ctx, srv1ID)
	if err != nil || gotSrv.ID != srv1ID {
		t.Fatalf("expected srv1 present after rollback, err=%v", err)
	}
}

func TestBackupConfigOnlyRestoreAndRawSQLiteAndConcurrency(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "owncore.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	srv1ID, srv2ID, _, _, _ := seedBackupFixtureStore(t, st)

	// Export config-only backup as gzip, then also decompress it to test plain .db restore.
	var gzBuf bytes.Buffer
	if _, err := st.ExportBackupToWriter(ctx, &gzBuf, CreateBackupOptions{Scope: BackupScopeConfig}); err != nil {
		t.Fatalf("ExportBackupToWriter(config): %v", err)
	}
	gzReader, err := gzip.NewReader(bytes.NewReader(gzBuf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	rawSQLiteBytes, err := io.ReadAll(gzReader)
	_ = gzReader.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Add a third server + live sample in live DB, then do config_only restore from raw SQLite:
	// samples for srv1 & srv2 MUST be kept, while orphaned sample for srv3 MUST be pruned.
	srv3, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "临时节点",
		Host:      "tmp.example.com",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.IngestProbeBatch(ctx, "batch-srv3", model.DefaultCenterNodeID, []model.ProbeSample{
		{
			ServerID:    srv3.ID,
			ProbeNodeID: model.DefaultCenterNodeID,
			TsUnix:      time.Now().UTC().Unix(),
			EffectiveMs: 50,
			Reachable:   true,
		},
	}, nil); err != nil {
		t.Fatal(err)
	}

	// Concurrent reads while restoring must never error or panic.
	stopReaders := make(chan struct{})
	var wg sync.WaitGroup
	var readErrs sync.Map
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for {
				select {
				case <-stopReaders:
					return
				default:
					if _, err := st.ListServers(ctx, false); err != nil {
						readErrs.Store(id, err)
						return
					}
					if _, err := st.GetSettings(ctx); err != nil {
						readErrs.Store(id+10, err)
						return
					}
				}
			}
		}(i)
	}

	res, err := st.RestoreFromReader(ctx, bytes.NewReader(rawSQLiteBytes), RestoreOptions{
		Mode:               RestoreModeConfigOnly,
		PreserveAdminAuth:  true,
		CreateSafetyBackup: false,
	})
	close(stopReaders)
	wg.Wait()

	if err != nil {
		t.Fatalf("RestoreFromReader(config_only raw sqlite): %v", err)
	}
	readErrs.Range(func(k, v any) bool {
		t.Errorf("concurrent reader %v failed during restore: %v", k, v)
		return true
	})

	// srv1 & srv2 samples preserved (2), srv3 orphaned sample pruned (0).
	if res.Summary.Servers != 2 || res.Summary.RawSamples != 2 {
		t.Fatalf("expected 2 servers and 2 preserved samples (srv3 pruned), got: %+v", res.Summary)
	}
	if _, err := st.GetServer(ctx, srv1ID); err != nil {
		t.Fatalf("expected srv1 preserved: %v", err)
	}
	if _, err := st.GetServer(ctx, srv2ID); err != nil {
		t.Fatalf("expected srv2 preserved: %v", err)
	}
}

func TestBackupRejectsCorruptAndNonOwnCoreSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. Empty stream
	if _, err := InspectBackupReader(ctx, bytes.NewReader(nil)); !errors.Is(err, ErrInvalidBackupFile) {
		t.Fatalf("expected ErrInvalidBackupFile for empty stream, got: %v", err)
	}
	// 2. Random non-SQLite bytes
	if _, err := InspectBackupReader(ctx, strings.NewReader("not a sqlite backup at all")); !errors.Is(err, ErrInvalidBackupFile) {
		t.Fatalf("expected ErrInvalidBackupFile for plain text, got: %v", err)
	}
	// 3. Valid gzip containing non-SQLite bytes
	var badGz bytes.Buffer
	gw := gzip.NewWriter(&badGz)
	_, _ = gw.Write([]byte("hello world not sqlite"))
	_ = gw.Close()
	if _, err := InspectBackupReader(ctx, bytes.NewReader(badGz.Bytes())); !errors.Is(err, ErrInvalidBackupFile) {
		t.Fatalf("expected ErrInvalidBackupFile for gzipped non-sqlite, got: %v", err)
	}
	// 4. Valid SQLite DB missing OwnCore.Ping tables
	foreignPath := filepath.Join(t.TempDir(), "foreign.db")
	fdb, err := sql.Open("sqlite", foreignPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fdb.Exec(`CREATE TABLE random_notes (id INTEGER PRIMARY KEY, body TEXT)`)
	_ = fdb.Close()
	foreignBytes, _ := os.ReadFile(foreignPath)
	if _, err := InspectBackupReader(ctx, bytes.NewReader(foreignBytes)); !errors.Is(err, ErrInvalidBackupFile) {
		t.Fatalf("expected ErrInvalidBackupFile for non-OwnCore sqlite db, got: %v", err)
	}
}
