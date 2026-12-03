package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminCompactDBEndpoint(t *testing.T) {
	srv, _, _, adminPass := newTestServer(t)
	handler := srv.Handler()

	// 1. Unauthenticated caller must be rejected with 401.
	reqUnauth := httptest.NewRequest(http.MethodPost, "/api/admin/maintenance/compact", bytes.NewBufferString(`{"mode":"incremental"}`))
	reqUnauth.Header.Set("Content-Type", "application/json")
	recUnauth := httptest.NewRecorder()
	handler.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated compact, got %d", recUnauth.Code)
	}

	cookie := loginAdmin(t, handler, adminPass)

	// 2. Invalid mode returns 400.
	reqBad := httptest.NewRequest(http.MethodPost, "/api/admin/maintenance/compact", bytes.NewBufferString(`{"mode":"invalid"}`))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.AddCookie(cookie)
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid compact mode, got %d (%s)", recBad.Code, recBad.Body.String())
	}

	// 3. Default / incremental mode succeeds and returns enriched dbStats.
	reqOK := httptest.NewRequest(http.MethodPost, "/api/admin/maintenance/compact", bytes.NewBufferString(`{"mode":"incremental"}`))
	reqOK.Header.Set("Content-Type", "application/json")
	reqOK.AddCookie(cookie)
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for incremental compact, got %d (%s)", recOK.Code, recOK.Body.String())
	}

	var resp struct {
		OK      bool   `json:"ok"`
		Mode    string `json:"mode"`
		DBStats struct {
			PageSize    int64  `json:"pageSize"`
			JournalMode string `json:"journalMode"`
		} `json:"dbStats"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode compact response: %v", err)
	}
	if !resp.OK || resp.Mode != "incremental" || resp.DBStats.PageSize <= 0 {
		t.Fatalf("unexpected compact response: %+v", resp)
	}
}
