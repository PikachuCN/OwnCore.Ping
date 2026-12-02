package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/skin"
	"owncore.ping/internal/store"
)

var testTinyPNG = func() []byte {
	b, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")
	if err != nil {
		panic(err)
	}
	return b
}()

var testTinyGIF = func() []byte {
	b, err := base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7")
	if err != nil {
		panic(err)
	}
	return b
}()

func newAppearanceTestServer(t *testing.T) (*Server, *store.Store, *hub.Hub, *skin.Manager, string, string) {
	t.Helper()
	ctx := context.Background()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	_, _, _, err = st.EnsureBootstrapAdmin(ctx, "admin", "secretpass123")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	tmpDir := t.TempDir()
	geoRes, err := geo.NewResolver(filepath.Join(tmpDir, "geo"), "", "")
	if err != nil {
		t.Fatalf("geo resolver: %v", err)
	}
	t.Cleanup(func() { _ = geoRes.Close() })

	h := hub.New(st, geoRes, nil)
	eng := alert.NewEngine(st, h.BroadcastAlertEvent)
	eng.SetSyncDispatch(true)
	h.SetAlertEngine(eng)

	skinMgr := skin.NewManager(filepath.Join(tmpDir, "skins"), filepath.Join(tmpDir, "wallpapers"))

	webFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte(`<!doctype html><html><body>OwnCore.Ping SPA</body></html>`)},
	}

	srv := New(Options{
		Store:       st,
		Hub:         h,
		AlertEngine: eng,
		Geo:         geoRes,
		Skins:       skinMgr,
		WebFS:       webFS,
		Version:     "1.0.0-test",
	})
	return srv, st, h, skinMgr, tmpDir, "secretpass123"
}

func doMultipartReq(t *testing.T, handler http.Handler, method, target string, fields map[string]string, fileField, filename string, fileData []byte, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	if fileField != "" {
		fw, err := mw.CreateFormFile(fileField, filename)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := fw.Write(fileData); err != nil {
			t.Fatalf("write form file: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req := httptest.NewRequest(method, target, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func expectSSEAppearanceUpdate(t *testing.T, sub *hub.SSESubscriber) model.ResolvedAppearanceState {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-sub.Ch:
			if msg.Event != "appearance_update" {
				continue
			}
			state, ok := msg.Data.(model.ResolvedAppearanceState)
			if !ok {
				t.Fatalf("appearance_update payload type = %T, want model.ResolvedAppearanceState", msg.Data)
			}
			if state.SkinsDir != "" || state.WallpapersDir != "" {
				t.Fatalf("SSE appearance_update leaked server local dirs: skins=%q wallpapers=%q", state.SkinsDir, state.WallpapersDir)
			}
			if state.ActiveSkin != nil && state.ActiveSkin.DirPath != "" {
				t.Fatalf("SSE appearance_update leaked ActiveSkin.DirPath: %q", state.ActiveSkin.DirPath)
			}
			return state
		case <-deadline:
			t.Fatalf("timed out waiting for SSE appearance_update event")
		}
	}
}

func TestAppearanceBootstrapRequireLoginAndAuthGuard(t *testing.T) {
	srv, st, _, _, _, adminPass := newAppearanceTestServer(t)
	h := srv.Handler()

	// 1. Public bootstrap includes appearance with no local disk paths.
	rec := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/bootstrap status=%d body=%s", rec.Code, rec.Body.String())
	}
	var boot struct {
		Appearance model.ResolvedAppearanceState `json:"appearance"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &boot); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	if boot.Appearance.Settings.ActiveSkinID != skin.DefaultSkinID || boot.Appearance.Settings.SurfaceMaterial != model.SurfaceMaterialSolid {
		t.Fatalf("unexpected default bootstrap appearance: %+v", boot.Appearance.Settings)
	}
	if len(boot.Appearance.Skins) != 4 {
		t.Fatalf("expected 4 builtin skins in bootstrap, got %d", len(boot.Appearance.Skins))
	}
	if boot.Appearance.SkinsDir != "" || boot.Appearance.WallpapersDir != "" {
		t.Fatalf("unauthenticated bootstrap leaked local paths: %+v", boot.Appearance)
	}

	// 2. Unauthenticated admin appearance endpoints must return 401.
	adminEndpoints := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/admin/appearance"},
		{http.MethodPut, "/api/admin/appearance/material"},
		{http.MethodPut, "/api/admin/appearance/glass"},
		{http.MethodPost, "/api/admin/appearance/skin/select"},
		{http.MethodPost, "/api/admin/appearance/wallpaper"},
		{http.MethodDelete, "/api/admin/appearance/wallpaper"},
		{http.MethodPut, "/api/admin/appearance/wallpaper/separate"},
		{http.MethodPost, "/api/admin/appearance/skins/reload"},
		{http.MethodPost, "/api/admin/appearance/skins/import"},
		{http.MethodPost, "/api/admin/appearance/skins/export"},
		{http.MethodPost, "/api/admin/appearance/skins/sample"},
		{http.MethodDelete, "/api/admin/appearance/skins/sample-liquid-skin"},
	}
	for _, ep := range adminEndpoints {
		unauthRec := doReq(t, h, ep.method, ep.path, nil)
		if unauthRec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without auth returned %d, want 401", ep.method, ep.path, unauthRec.Code)
		}
	}

	// 3. Authenticated bootstrap includes local paths.
	cookie := loginAdmin(t, h, adminPass)
	authBootRec := doReq(t, h, http.MethodGet, "/api/bootstrap", nil, cookie)
	if authBootRec.Code != http.StatusOK {
		t.Fatalf("authed GET /api/bootstrap status=%d", authBootRec.Code)
	}
	var authBoot struct {
		Appearance model.ResolvedAppearanceState `json:"appearance"`
	}
	if err := json.Unmarshal(authBootRec.Body.Bytes(), &authBoot); err != nil {
		t.Fatalf("decode authed bootstrap: %v", err)
	}
	if authBoot.Appearance.SkinsDir == "" || authBoot.Appearance.WallpapersDir == "" {
		t.Fatalf("authed bootstrap missing local dirs: %+v", authBoot.Appearance)
	}

	// 4. Enable require_login=true and upload a wallpaper; unauthenticated bootstrap AND wallpaper asset must still work for login page!
	upRec := doMultipartReq(t, h, http.MethodPost, "/api/admin/appearance/wallpaper", map[string]string{"slot": "shared"}, "file", "bg.png", testTinyPNG, cookie)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload wallpaper failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upState model.ResolvedAppearanceState
	if err := json.Unmarshal(upRec.Body.Bytes(), &upState); err != nil {
		t.Fatalf("decode upload state: %v", err)
	}
	if upState.CustomWallpaperSharedURL == "" {
		t.Fatalf("expected non-empty customWallpaperSharedUrl")
	}

	sysSettings, err := st.GetSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sysSettings.RequireLogin = true
	if _, err := st.SaveSettings(context.Background(), sysSettings); err != nil {
		t.Fatal(err)
	}

	reqLoginBoot := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
	if reqLoginBoot.Code != http.StatusOK {
		t.Fatalf("GET /api/bootstrap with require_login=true status=%d", reqLoginBoot.Code)
	}
	var lockedBoot struct {
		RequireLogin bool                          `json:"requireLogin"`
		Appearance   model.ResolvedAppearanceState `json:"appearance"`
	}
	if err := json.Unmarshal(reqLoginBoot.Body.Bytes(), &lockedBoot); err != nil {
		t.Fatalf("decode locked bootstrap: %v", err)
	}
	if !lockedBoot.RequireLogin {
		t.Fatalf("expected requireLogin=true")
	}
	if !lockedBoot.Appearance.Settings.UseCustomWallpaper || lockedBoot.Appearance.CustomWallpaperSharedURL == "" {
		t.Fatalf("require_login bootstrap missing active wallpaper appearance: %+v", lockedBoot.Appearance)
	}
	if lockedBoot.Appearance.SkinsDir != "" || lockedBoot.Appearance.WallpapersDir != "" {
		t.Fatalf("require_login bootstrap leaked server dirs: %+v", lockedBoot.Appearance)
	}

	// Fetch the wallpaper URL directly without auth even while require_login=true.
	wpRec := doReq(t, h, http.MethodGet, lockedBoot.Appearance.CustomWallpaperSharedURL, nil)
	if wpRec.Code != http.StatusOK || !bytes.Equal(wpRec.Body.Bytes(), testTinyPNG) {
		t.Fatalf("GET %s with require_login=true returned status=%d len=%d", lockedBoot.Appearance.CustomWallpaperSharedURL, wpRec.Code, wpRec.Body.Len())
	}
	if got := wpRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("wallpaper missing nosniff header, got %q", got)
	}
}

func TestAppearanceAdminFullWorkflowAndSSE(t *testing.T) {
	srv, _, nodeHub, _, tmpDir, adminPass := newAppearanceTestServer(t)
	h := srv.Handler()
	cookie := loginAdmin(t, h, adminPass)

	sub := nodeHub.SubscribeSSE()
	defer nodeHub.UnsubscribeSSE(sub)

	// 1. GET /api/admin/appearance
	getRec := doReq(t, h, http.MethodGet, "/api/admin/appearance", nil, cookie)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/admin/appearance status=%d", getRec.Code)
	}
	var state model.ResolvedAppearanceState
	if err := json.Unmarshal(getRec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.Settings.SurfaceMaterial != model.SurfaceMaterialSolid || state.SkinsDir == "" {
		t.Fatalf("unexpected initial admin appearance: %+v", state)
	}

	// 2. PUT /api/admin/appearance/material validation and persistence
	badMat := doReq(t, h, http.MethodPut, "/api/admin/appearance/material", map[string]string{"surfaceMaterial": "acrylic"}, cookie)
	if badMat.Code != http.StatusBadRequest {
		t.Fatalf("invalid material status=%d, want 400", badMat.Code)
	}
	micaRec := doReq(t, h, http.MethodPut, "/api/admin/appearance/material", map[string]string{"surfaceMaterial": "mica"}, cookie)
	if micaRec.Code != http.StatusOK {
		t.Fatalf("PUT material mica status=%d body=%s", micaRec.Code, micaRec.Body.String())
	}
	sseState := expectSSEAppearanceUpdate(t, sub)
	if sseState.Settings.SurfaceMaterial != model.SurfaceMaterialMica {
		t.Fatalf("SSE material = %q, want mica", sseState.Settings.SurfaceMaterial)
	}

	// Switch back to solid to verify auto-upgrade on skin select.
	solidRec := doReq(t, h, http.MethodPut, "/api/admin/appearance/material", map[string]string{"surfaceMaterial": "solid"}, cookie)
	if solidRec.Code != http.StatusOK {
		t.Fatalf("PUT material solid failed")
	}
	_ = expectSSEAppearanceUpdate(t, sub)

	// 3. POST /api/admin/appearance/skin/select auto-upgrades solid->glass and adopts skin glass tuning.
	notFoundSkin := doReq(t, h, http.MethodPost, "/api/admin/appearance/skin/select", map[string]any{"skinId": "missing-skin"}, cookie)
	if notFoundSkin.Code != http.StatusNotFound {
		t.Fatalf("select missing skin status=%d, want 404", notFoundSkin.Code)
	}

	selRec := doReq(t, h, http.MethodPost, "/api/admin/appearance/skin/select", map[string]any{"skinId": "aurora-glass", "clearCustomWallpaper": true}, cookie)
	if selRec.Code != http.StatusOK {
		t.Fatalf("select aurora-glass status=%d body=%s", selRec.Code, selRec.Body.String())
	}
	var selState model.ResolvedAppearanceState
	if err := json.Unmarshal(selRec.Body.Bytes(), &selState); err != nil {
		t.Fatal(err)
	}
	if selState.Settings.ActiveSkinID != "aurora-glass" || selState.Settings.SurfaceMaterial != model.SurfaceMaterialGlass || selState.Settings.Glass.Preset != "clear" {
		t.Fatalf("select aurora-glass unexpected state: %+v", selState.Settings)
	}
	sseSel := expectSSEAppearanceUpdate(t, sub)
	if sseSel.Settings.ActiveSkinID != "aurora-glass" || sseSel.Settings.SurfaceMaterial != model.SurfaceMaterialGlass {
		t.Fatalf("SSE after select unexpected: %+v", sseSel.Settings)
	}

	// 4. PUT /api/admin/appearance/glass updates optical tuning.
	glassRec := doReq(t, h, http.MethodPut, "/api/admin/appearance/glass", model.GlassTuning{
		Preset:            "custom",
		WallpaperBlurPx:   12,
		ScrimOpacity:      40,
		GlassTransparency: 66,
		Fit:               "contain",
	}, cookie)
	if glassRec.Code != http.StatusOK {
		t.Fatalf("PUT glass status=%d body=%s", glassRec.Code, glassRec.Body.String())
	}
	sseGlass := expectSSEAppearanceUpdate(t, sub)
	if sseGlass.Settings.Glass.WallpaperBlurPx != 12 || sseGlass.Settings.Glass.Fit != "contain" {
		t.Fatalf("SSE glass tuning mismatch: %+v", sseGlass.Settings.Glass)
	}

	// 5. Wallpaper upload, separate-by-theme seeding, replacement pruning, and clearing.
	// Reset to solid first to verify upload auto-upgrades to glass.
	doReq(t, h, http.MethodPut, "/api/admin/appearance/material", map[string]string{"surfaceMaterial": "solid"}, cookie)
	_ = expectSSEAppearanceUpdate(t, sub)

	badWP := doMultipartReq(t, h, http.MethodPost, "/api/admin/appearance/wallpaper", map[string]string{"slot": "shared"}, "file", "fake.png", []byte("not-a-png"), cookie)
	if badWP.Code != http.StatusBadRequest {
		t.Fatalf("forged wallpaper upload status=%d, want 400", badWP.Code)
	}

	upShared := doMultipartReq(t, h, http.MethodPost, "/api/admin/appearance/wallpaper", map[string]string{"slot": "shared"}, "file", "shared.png", testTinyPNG, cookie)
	if upShared.Code != http.StatusOK {
		t.Fatalf("upload shared wallpaper failed: %d %s", upShared.Code, upShared.Body.String())
	}
	var wpState model.ResolvedAppearanceState
	_ = json.Unmarshal(upShared.Body.Bytes(), &wpState)
	if !wpState.Settings.UseCustomWallpaper || wpState.Settings.SurfaceMaterial != model.SurfaceMaterialGlass || wpState.CustomWallpaperSharedURL == "" {
		t.Fatalf("unexpected state after shared wallpaper upload: %+v", wpState)
	}
	_ = expectSSEAppearanceUpdate(t, sub)

	// Toggle separateByTheme=true -> seeds dark and light from shared.
	sepRec := doReq(t, h, http.MethodPut, "/api/admin/appearance/wallpaper/separate", map[string]bool{"separateByTheme": true}, cookie)
	if sepRec.Code != http.StatusOK {
		t.Fatalf("PUT separate failed: %d %s", sepRec.Code, sepRec.Body.String())
	}
	var sepState model.ResolvedAppearanceState
	_ = json.Unmarshal(sepRec.Body.Bytes(), &sepState)
	if !sepState.Settings.CustomWallpaper.SeparateByTheme || sepState.Settings.CustomWallpaper.Dark == "" || sepState.Settings.CustomWallpaper.Light == "" {
		t.Fatalf("separateByTheme did not seed dark/light slots: %+v", sepState.Settings.CustomWallpaper)
	}
	_ = expectSSEAppearanceUpdate(t, sub)

	// Upload distinct dark wallpaper.
	upDark := doMultipartReq(t, h, http.MethodPost, "/api/admin/appearance/wallpaper", map[string]string{"slot": "dark"}, "file", "dark.gif", testTinyGIF, cookie)
	if upDark.Code != http.StatusOK {
		t.Fatalf("upload dark wallpaper failed: %d %s", upDark.Code, upDark.Body.String())
	}
	var darkState model.ResolvedAppearanceState
	_ = json.Unmarshal(upDark.Body.Bytes(), &darkState)
	if !strings.HasSuffix(darkState.Settings.CustomWallpaper.Dark, ".gif") {
		t.Fatalf("expected .gif dark wallpaper, got %q", darkState.Settings.CustomWallpaper.Dark)
	}
	_ = expectSSEAppearanceUpdate(t, sub)

	// 6. Export current appearance as .zip skin pack (streaming application/zip).
	badExport := doReq(t, h, http.MethodPost, "/api/admin/appearance/skins/export", model.SkinExportRequest{Name: ""}, cookie)
	if badExport.Code != http.StatusBadRequest {
		t.Fatalf("empty export name status=%d, want 400", badExport.Code)
	}

	expRec := doReq(t, h, http.MethodPost, "/api/admin/appearance/skins/export", model.SkinExportRequest{
		ID:          "ops-theme",
		Name:        "运维定制皮肤",
		Version:     "2.0.0",
		Author:      "Ops",
		Description: "用于验证导出与导入闭环",
	}, cookie)
	if expRec.Code != http.StatusOK {
		t.Fatalf("export zip status=%d body=%s", expRec.Code, expRec.Body.String())
	}
	if ct := expRec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Errorf("export Content-Type = %q, want application/zip", ct)
	}
	if cd := expRec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="ops-theme.zip"`) {
		t.Errorf("export Content-Disposition = %q, want filename=\"ops-theme.zip\"", cd)
	}
	exportedZip := expRec.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(exportedZip), int64(len(exportedZip)))
	if err != nil {
		t.Fatalf("exported body is not a valid zip: %v", err)
	}
	if len(zr.File) < 2 {
		t.Fatalf("expected skin.json + assets in exported zip, got %d entries", len(zr.File))
	}

	// 7. Import the exported .zip via multipart upload -> installs & selects with clearCustomWallpaper=true.
	impRec := doMultipartReq(t, h, http.MethodPost, "/api/admin/appearance/skins/import", nil, "file", "ops-theme.zip", exportedZip, cookie)
	if impRec.Code != http.StatusOK {
		t.Fatalf("import zip status=%d body=%s", impRec.Code, impRec.Body.String())
	}
	var impState model.ResolvedAppearanceState
	_ = json.Unmarshal(impRec.Body.Bytes(), &impState)
	if impState.Settings.ActiveSkinID != "ops-theme" || impState.Settings.UseCustomWallpaper {
		t.Fatalf("unexpected state after zip import: %+v", impState.Settings)
	}
	if impState.ActiveSkin == nil || impState.ActiveSkin.DirPath == "" || impState.ActiveSkin.DarkWallpaperURL == "" {
		t.Fatalf("expected active imported skin with dirPath and darkWallpaperUrl: %+v", impState.ActiveSkin)
	}
	sseImp := expectSSEAppearanceUpdate(t, sub)
	if sseImp.Settings.ActiveSkinID != "ops-theme" {
		t.Fatalf("SSE after import activeSkinId = %q, want ops-theme", sseImp.Settings.ActiveSkinID)
	}

	// Verify public serving of imported external skin asset.
	assetRec := doReq(t, h, http.MethodGet, impState.ActiveSkin.DarkWallpaperURL, nil)
	if assetRec.Code != http.StatusOK || !bytes.Equal(assetRec.Body.Bytes(), testTinyGIF) {
		t.Fatalf("GET external skin asset %s status=%d len=%d", impState.ActiveSkin.DarkWallpaperURL, assetRec.Code, assetRec.Body.Len())
	}
	if cc := assetRec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("external skin asset Cache-Control = %q, want no-cache", cc)
	}

	// 8. Clear all custom wallpapers.
	clearRec := doReq(t, h, http.MethodDelete, "/api/admin/appearance/wallpaper?slot=all", nil, cookie)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("DELETE wallpaper status=%d", clearRec.Code)
	}
	var clearState model.ResolvedAppearanceState
	_ = json.Unmarshal(clearRec.Body.Bytes(), &clearState)
	if clearState.Settings.UseCustomWallpaper || clearState.CustomWallpaperSharedURL != "" || clearState.CustomWallpaperDarkURL != "" || clearState.CustomWallpaperLightURL != "" {
		t.Fatalf("expected all custom wallpapers cleared: %+v", clearState)
	}
	_ = expectSSEAppearanceUpdate(t, sub)

	// 9. Create sample template & reload fallback check.
	sampleRec := doReq(t, h, http.MethodPost, "/api/admin/appearance/skins/sample", nil, cookie)
	if sampleRec.Code != http.StatusOK {
		t.Fatalf("POST sample status=%d body=%s", sampleRec.Code, sampleRec.Body.String())
	}
	_ = expectSSEAppearanceUpdate(t, sub)

	// Select sample-liquid-skin, then delete its directory externally and hit /reload -> falls back to default.
	doReq(t, h, http.MethodPost, "/api/admin/appearance/skin/select", map[string]any{"skinId": "sample-liquid-skin"}, cookie)
	_ = expectSSEAppearanceUpdate(t, sub)
	if err := os.RemoveAll(filepath.Join(tmpDir, "skins", "sample-liquid-skin")); err != nil {
		t.Fatal(err)
	}
	reloadRec := doReq(t, h, http.MethodPost, "/api/admin/appearance/skins/reload", nil, cookie)
	if reloadRec.Code != http.StatusOK {
		t.Fatalf("POST reload status=%d body=%s", reloadRec.Code, reloadRec.Body.String())
	}
	var reloadState model.ResolvedAppearanceState
	_ = json.Unmarshal(reloadRec.Body.Bytes(), &reloadState)
	if reloadState.Settings.ActiveSkinID != skin.DefaultSkinID {
		t.Fatalf("expected fallback to default after active external skin removed, got %q", reloadState.Settings.ActiveSkinID)
	}
	_ = expectSSEAppearanceUpdate(t, sub)

	// 10. Delete active external skin (ops-theme) -> reverts to default; deleting builtin fails 400.
	doReq(t, h, http.MethodPost, "/api/admin/appearance/skin/select", map[string]any{"skinId": "ops-theme"}, cookie)
	_ = expectSSEAppearanceUpdate(t, sub)

	delBuiltin := doReq(t, h, http.MethodDelete, "/api/admin/appearance/skins/aurora-glass", nil, cookie)
	if delBuiltin.Code != http.StatusBadRequest {
		t.Fatalf("DELETE builtin skin status=%d, want 400", delBuiltin.Code)
	}
	delMissing := doReq(t, h, http.MethodDelete, "/api/admin/appearance/skins/nonexistent", nil, cookie)
	if delMissing.Code != http.StatusNotFound {
		t.Fatalf("DELETE nonexistent skin status=%d, want 404", delMissing.Code)
	}
	delOK := doReq(t, h, http.MethodDelete, "/api/admin/appearance/skins/ops-theme", nil, cookie)
	if delOK.Code != http.StatusOK {
		t.Fatalf("DELETE ops-theme status=%d body=%s", delOK.Code, delOK.Body.String())
	}
	var delState model.ResolvedAppearanceState
	_ = json.Unmarshal(delOK.Body.Bytes(), &delState)
	if delState.Settings.ActiveSkinID != skin.DefaultSkinID {
		t.Fatalf("expected activeSkinId to revert to default after delete, got %q", delState.Settings.ActiveSkinID)
	}
	_ = expectSSEAppearanceUpdate(t, sub)
}

func TestAppearanceNilSkinsFallbackInServerNew(t *testing.T) {
	srv, _, _, _ := newTestServer(t) // passes Skins: nil
	rec := doReq(t, srv.Handler(), http.MethodGet, "/api/bootstrap", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/bootstrap with nil Skins status=%d body=%s", rec.Code, rec.Body.String())
	}
	var boot struct {
		Appearance model.ResolvedAppearanceState `json:"appearance"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &boot); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	if len(boot.Appearance.Skins) < 4 || boot.Appearance.Settings.ActiveSkinID != skin.DefaultSkinID {
		t.Fatalf("expected default builtin appearance when Options.Skins is nil: %+v", boot.Appearance)
	}
	if boot.Appearance.SkinsDir != "" || boot.Appearance.WallpapersDir != "" {
		t.Fatalf("expected stripped local dirs for guest bootstrap: %+v", boot.Appearance)
	}
}
