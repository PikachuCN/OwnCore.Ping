package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/store"
)

func setupBackupTestServer(t *testing.T) (*Server, *store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "owncore.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, _, _, err := st.EnsureBootstrapAdmin(ctx, "admin", "InitPass123!"); err != nil {
		t.Fatalf("EnsureBootstrapAdmin: %v", err)
	}
	eng := alert.NewEngine(st, nil)
	h := hub.New(st, nil, eng)
	srv := New(Options{
		Store:       st,
		Hub:         h,
		AlertEngine: eng,
		Version:     "1.0.6",
	})

	tok, err := st.SignSessionToken("admin", time.Hour)
	if err != nil {
		t.Fatalf("SignSessionToken: %v", err)
	}
	return srv, st, tok
}

func TestBackupEndpointsRequireAdminAuth(t *testing.T) {
	srv, _, _ := setupBackupTestServer(t)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/admin/backups"},
		{http.MethodPost, "/api/admin/backups"},
		{http.MethodGet, "/api/admin/backups/export"},
		{http.MethodPost, "/api/admin/backups/inspect"},
		{http.MethodPost, "/api/admin/backups/restore"},
		{http.MethodGet, "/api/admin/backups/sample.db.gz/download"},
		{http.MethodDelete, "/api/admin/backups/sample.db.gz"},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without auth: got %d, want 401", tc.method, tc.path, rec.Code)
		}
	}
}

func TestBackupAPIFullLifecycleAndMultipartRestore(t *testing.T) {
	srv, st, tok := setupBackupTestServer(t)
	ctx := context.Background()

	// Seed server + settings + probe sample.
	settings, _ := st.GetSettings(ctx)
	settings.SiteName = "ProdMonitor"
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	target, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "香港核心节点",
		Host:      "hk.example.net",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.IngestProbeBatch(ctx, "b-http-1", model.DefaultCenterNodeID, []model.ProbeSample{
		{ServerID: target.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: time.Now().UTC().Unix(), EffectiveMs: 19.5, Reachable: true},
	}, nil); err != nil {
		t.Fatal(err)
	}

	doAuth := func(req *http.Request) *httptest.ResponseRecorder {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok})
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	// 1. Create local snapshot via POST /api/admin/backups.
	createReq := httptest.NewRequest(http.MethodPost, "/api/admin/backups", strings.NewReader(`{"scope":"full","note":"发布前快照"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := doAuth(createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/admin/backups = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		OK     bool               `json:"ok"`
		Backup store.BackupRecord `json:"backup"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createResp); err != nil || !createResp.OK || createResp.Backup.ID == "" {
		t.Fatalf("unexpected create backup resp: %s", createRec.Body.String())
	}

	// 2. List local snapshots via GET /api/admin/backups.
	listRec := doAuth(httptest.NewRequest(http.MethodGet, "/api/admin/backups", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/admin/backups = %d", listRec.Code)
	}
	var listResp struct {
		Backups        []store.BackupRecord `json:"backups"`
		TotalSizeBytes int64                `json:"totalSizeBytes"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil || len(listResp.Backups) != 1 {
		t.Fatalf("unexpected list resp: %s", listRec.Body.String())
	}

	// 3. Download local snapshot via GET /api/admin/backups/{id}/download.
	dlRec := doAuth(httptest.NewRequest(http.MethodGet, "/api/admin/backups/"+createResp.Backup.ID+"/download", nil))
	if dlRec.Code != http.StatusOK || dlRec.Body.Len() == 0 {
		t.Fatalf("download snapshot failed: code=%d len=%d", dlRec.Code, dlRec.Body.Len())
	}

	// 4. Stream direct export via GET /api/admin/backups/export?scope=full.
	expRec := doAuth(httptest.NewRequest(http.MethodGet, "/api/admin/backups/export?scope=full", nil))
	if expRec.Code != http.StatusOK || expRec.Body.Len() == 0 || !strings.Contains(expRec.Header().Get("Content-Disposition"), ".db.gz") {
		t.Fatalf("export backup failed: code=%d cd=%q len=%d", expRec.Code, expRec.Header().Get("Content-Disposition"), expRec.Body.Len())
	}
	exportedBytes := expRec.Body.Bytes()

	// 5. Inspect uploaded backup via POST /api/admin/backups/inspect (valid + corrupt).
	makeMultipart := func(filename string, data []byte, fields map[string]string) (*bytes.Buffer, string) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		part, _ := mw.CreateFormFile("file", filename)
		_, _ = io.Copy(part, bytes.NewReader(data))
		_ = mw.Close()
		return &body, mw.FormDataContentType()
	}

	badBody, badCT := makeMultipart("bad.db.gz", []byte("corrupt bytes"), nil)
	badInspectReq := httptest.NewRequest(http.MethodPost, "/api/admin/backups/inspect", badBody)
	badInspectReq.Header.Set("Content-Type", badCT)
	if rec := doAuth(badInspectReq); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for corrupt inspect, got %d: %s", rec.Code, rec.Body.String())
	}

	goodBody, goodCT := makeMultipart("backup.db.gz", exportedBytes, nil)
	goodInspectReq := httptest.NewRequest(http.MethodPost, "/api/admin/backups/inspect", goodBody)
	goodInspectReq.Header.Set("Content-Type", goodCT)
	goodInspectRec := doAuth(goodInspectReq)
	if goodInspectRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid inspect, got %d: %s", goodInspectRec.Code, goodInspectRec.Body.String())
	}
	var inspResp store.BackupInspectResult
	if err := json.Unmarshal(goodInspectRec.Body.Bytes(), &inspResp); err != nil || !inspResp.Valid || inspResp.SiteName != "ProdMonitor" || inspResp.Counts.Servers != 1 {
		t.Fatalf("unexpected inspect payload: %s", goodInspectRec.Body.String())
	}

	// 6. Mutate live data (delete server + rename site), then restore via multipart upload.
	if err := st.DeleteServer(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	mutSettings, _ := st.GetSettings(ctx)
	mutSettings.SiteName = "ChangedSite"
	_, _ = st.SaveSettings(ctx, mutSettings)

	restBody, restCT := makeMultipart("backup.db.gz", exportedBytes, map[string]string{
		"mode":               "full",
		"preserveAdminAuth":  "true",
		"createSafetyBackup": "true",
	})
	restReq := httptest.NewRequest(http.MethodPost, "/api/admin/backups/restore", restBody)
	restReq.Header.Set("Content-Type", restCT)
	restRec := doAuth(restReq)
	if restRec.Code != http.StatusOK {
		t.Fatalf("multipart restore failed: code=%d body=%s", restRec.Code, restRec.Body.String())
	}
	var restResp struct {
		OK              bool                  `json:"ok"`
		ReloginRequired bool                  `json:"reloginRequired"`
		Summary         store.BackupCounts    `json:"summary"`
		SafetyBackup    *store.BackupRecord   `json:"safetyBackup"`
		Settings        model.SystemSettings  `json:"settings"`
	}
	if err := json.Unmarshal(restRec.Body.Bytes(), &restResp); err != nil || !restResp.OK || restResp.ReloginRequired {
		t.Fatalf("unexpected restore resp: %s", restRec.Body.String())
	}
	if restResp.Settings.SiteName != "ProdMonitor" || restResp.Summary.Servers != 1 || restResp.Summary.RawSamples != 1 || restResp.SafetyBackup == nil {
		t.Fatalf("unexpected restored state: %+v", restResp)
	}

	// 7. Restore via local snapshot JSON body (restoring the pre-restore safety backup back to ChangedSite).
	jsonRestoreReq := httptest.NewRequest(http.MethodPost, "/api/admin/backups/restore",
		strings.NewReader(`{"backupId":"`+restResp.SafetyBackup.ID+`","mode":"full","preserveAdminAuth":true,"createSafetyBackup":false}`))
	jsonRestoreReq.Header.Set("Content-Type", "application/json")
	jsonRestoreRec := doAuth(jsonRestoreReq)
	if jsonRestoreRec.Code != http.StatusOK {
		t.Fatalf("local snapshot restore failed: %d %s", jsonRestoreRec.Code, jsonRestoreRec.Body.String())
	}
	afterRollback, _ := st.GetSettings(ctx)
	if afterRollback.SiteName != "ChangedSite" {
		t.Fatalf("expected rollback to ChangedSite, got %q", afterRollback.SiteName)
	}

	// 8. Delete saved snapshot via DELETE /api/admin/backups/{id}.
	delRec := doAuth(httptest.NewRequest(http.MethodDelete, "/api/admin/backups/"+createResp.Backup.ID, nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE backup failed: %d %s", delRec.Code, delRec.Body.String())
	}
}
