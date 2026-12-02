package skin

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"owncore.ping/internal/model"
)

// Minimal valid 1x1 transparent PNG.
var tinyPNG = mustDecodeBase64("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

// Minimal valid 1x1 GIF89a.
var tinyGIF = mustDecodeBase64("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7")

// Minimal valid WebP header (RIFF....WEBP).
var tinyWebP = []byte{'R', 'I', 'F', 'F', 0x1A, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', 'L', 0x00, 0x00, 0x00, 0x00}

// Minimal AVIF ftyp box header.
var tinyAVIF = []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f', 0x00, 0x00, 0x00, 0x00, 'm', 'i', 'f', '1', 'a', 'v', 'i', 'f'}

func mustDecodeBase64(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func TestBuiltinsAndResolveLocalPathStripping(t *testing.T) {
	tmp := t.TempDir()
	mgr := NewManager(filepath.Join(tmp, "skins"), filepath.Join(tmp, "wallpapers"))

	summaries := mgr.ListSummaries()
	if len(summaries) != 4 {
		t.Fatalf("expected 4 built-in skins, got %d", len(summaries))
	}
	if summaries[0].ID != DefaultSkinID || !summaries[0].Builtin {
		t.Fatalf("first skin = %+v, want builtin default", summaries[0])
	}
	for _, s := range summaries {
		if s.Author != "OwnCore.Ping" {
			t.Errorf("builtin skin %q author = %q, want OwnCore.Ping", s.ID, s.Author)
		}
		if strings.Contains(s.Description, "Windows") || strings.Contains(s.Description, "DWM") {
			t.Errorf("builtin skin %q description should not mention Windows/DWM: %q", s.ID, s.Description)
		}
	}
	if summaries[0].DarkWallpaperURL != "" || summaries[0].DarkBackdropCSS != "" {
		t.Fatalf("default skin should have no wallpaper or backdrop CSS")
	}

	def := model.DefaultAppearanceSettings()
	if def.SurfaceMaterial != model.SurfaceMaterialSolid || def.ActiveSkinID != DefaultSkinID {
		t.Fatalf("unexpected DefaultAppearanceSettings: %+v", def)
	}

	// Public resolution must strip server-local paths.
	pubResolved := mgr.ResolveAppearance(def, false)
	if pubResolved.SkinsDir != "" || pubResolved.WallpapersDir != "" {
		t.Fatalf("public ResolveAppearance leaked local dirs: skins=%q wallpapers=%q", pubResolved.SkinsDir, pubResolved.WallpapersDir)
	}
	if pubResolved.ActiveSkin == nil || pubResolved.ActiveSkin.DirPath != "" {
		t.Fatalf("public ResolveAppearance activeSkin invalid or leaked dirPath: %+v", pubResolved.ActiveSkin)
	}
	if pubResolved.Settings.SurfaceMaterial != model.SurfaceMaterialSolid {
		t.Fatalf("expected default surfaceMaterial=solid, got %q", pubResolved.Settings.SurfaceMaterial)
	}

	// Admin resolution must include absolute local paths.
	adminResolved := mgr.ResolveAppearance(def, true)
	if adminResolved.SkinsDir == "" || adminResolved.WallpapersDir == "" {
		t.Fatalf("admin ResolveAppearance missing local dirs: %+v", adminResolved)
	}
}

func TestModelNormalization(t *testing.T) {
	if got := model.NormalizeSurfaceMaterial("GLASS"); got != model.SurfaceMaterialGlass {
		t.Errorf("NormalizeSurfaceMaterial(GLASS) = %q, want glass", got)
	}
	if got := model.NormalizeSurfaceMaterial("mica"); got != model.SurfaceMaterialMica {
		t.Errorf("NormalizeSurfaceMaterial(mica) = %q, want mica", got)
	}
	if got := model.NormalizeSurfaceMaterial("unknown"); got != model.SurfaceMaterialSolid {
		t.Errorf("NormalizeSurfaceMaterial(unknown) = %q, want solid", got)
	}

	g := model.GlassTuning{
		Preset:            "bad",
		WallpaperBlurPx:   99,
		ScrimOpacity:      120,
		GlassTransparency: -5,
		Fit:               "stretch",
	}
	model.NormalizeGlassTuning(&g)
	if g.Preset != "custom" || g.WallpaperBlurPx != 24 || g.ScrimOpacity != 85 || g.GlassTransparency != 0 || g.Fit != "cover" {
		t.Fatalf("unexpected normalized glass tuning: %+v", g)
	}

	a := model.AppearanceSettings{
		ActiveSkinID:       "  ",
		SurfaceMaterial:    "invalid",
		UseCustomWallpaper: true,
	}
	model.NormalizeAppearanceSettings(&a)
	if a.ActiveSkinID != "default" || a.SurfaceMaterial != model.SurfaceMaterialSolid || a.UseCustomWallpaper {
		t.Fatalf("unexpected normalized appearance settings: %+v", a)
	}
}

func TestSanitizeSkinCSSBlocksUnsafeAndRewritesLocalAssets(t *testing.T) {
	skinDir := t.TempDir()
	assetPath := filepath.Join(skinDir, "assets", "grain.png")
	if err := os.MkdirAll(filepath.Dir(assetPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(assetPath, tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}

	rawCSS := `
/* comment hiding @import */
@import url("https://evil.example/a.css");
@charset "utf-8";
@namespace url("http://www.w3.org/1999/xhtml");
.card {
  background-image: url("assets/grain.png");
  list-style-image: url("https://tracker.example/pixel.png");
  cursor: url("javascript:alert(1)");
  mask-image: url("data:image/svg+xml,<svg/>");
  content: url("../secret.png");
  border-image: url("assets/missing.png");
  width: expression(alert(1));
  behavior: url(xss.htc);
  -moz-binding: url("xbl.xml#xss");
}
`
	sanitized, warnings := SanitizeSkinCSS(rawCSS, "my-skin", AssetBaseURL, skinDir)

	lower := strings.ToLower(sanitized)
	for _, forbidden := range []string{"@import", "@charset", "@namespace", "tracker.example", "javascript:", "svg+xml", "secret.png", "missing.png", "expression(", "behavior", "-moz-binding"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("sanitized CSS still contains forbidden token %q:\n%s", forbidden, sanitized)
		}
	}

	wantLocal := `url("/api/appearance/skins/my-skin/assets/grain.png")`
	if !strings.Contains(sanitized, wantLocal) {
		t.Fatalf("sanitized CSS missing rewritten local URL %q:\n%s", wantLocal, sanitized)
	}
	if len(warnings) == 0 {
		t.Fatalf("expected sanitizer warnings for stripped unsafe rules")
	}

	// Test size cap truncation.
	huge := strings.Repeat(".a{color:red;}\n", 30000)
	trunc, truncWarnings := SanitizeSkinCSS(huge, "my-skin", AssetBaseURL, skinDir)
	if len(trunc) > MaxCustomCSSBytes {
		t.Fatalf("expected truncated CSS <= %d bytes, got %d", MaxCustomCSSBytes, len(trunc))
	}
	if len(truncWarnings) == 0 {
		t.Fatalf("expected truncation warning for oversized CSS")
	}
}

func TestImportWallpaperBytesDedupPruneAndHTTPServe(t *testing.T) {
	tmp := t.TempDir()
	mgr := NewManager(filepath.Join(tmp, "skins"), filepath.Join(tmp, "wallpapers"))

	// Reject empty and forged non-image payloads.
	if _, err := mgr.ImportWallpaperBytes(nil, "empty.png"); err == nil {
		t.Fatalf("expected empty wallpaper to be rejected")
	}
	if _, err := mgr.ImportWallpaperBytes([]byte("not a real png image at all"), "fake.png"); err == nil {
		t.Fatalf("expected forged image payload to be rejected")
	}

	// Accept PNG, GIF, WebP, AVIF and verify SHA-256 content deduplication.
	png1, err := mgr.ImportWallpaperBytes(tinyPNG, "bg1.png")
	if err != nil {
		t.Fatalf("ImportWallpaperBytes(png1) failed: %v", err)
	}
	png2, err := mgr.ImportWallpaperBytes(tinyPNG, "other-name.jpg")
	if err != nil {
		t.Fatalf("ImportWallpaperBytes(png2) failed: %v", err)
	}
	if png1 != png2 || !strings.HasPrefix(png1, "wp-") || !strings.HasSuffix(png1, ".png") {
		t.Fatalf("unexpected deduped filename: %q vs %q", png1, png2)
	}

	gifName, err := mgr.ImportWallpaperBytes(tinyGIF, "anim.gif")
	if err != nil || !strings.HasSuffix(gifName, ".gif") {
		t.Fatalf("ImportWallpaperBytes(gif) = %q, %v", gifName, err)
	}
	webpName, err := mgr.ImportWallpaperBytes(tinyWebP, "pic.webp")
	if err != nil || !strings.HasSuffix(webpName, ".webp") {
		t.Fatalf("ImportWallpaperBytes(webp) = %q, %v", webpName, err)
	}
	avifName, err := mgr.ImportWallpaperBytes(tinyAVIF, "pic.avif")
	if err != nil || !strings.HasSuffix(avifName, ".avif") {
		t.Fatalf("ImportWallpaperBytes(avif) = %q, %v", avifName, err)
	}

	// ServeWallpaper returns file with nosniff and immutable cache.
	req := httptest.NewRequest(http.MethodGet, "/api/appearance/wallpapers/"+png1, nil)
	rec := httptest.NewRecorder()
	mgr.ServeWallpaper(rec, req, png1)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), tinyPNG) {
		t.Fatalf("ServeWallpaper status=%d len=%d, want 200 len=%d", rec.Code, rec.Body.Len(), len(tinyPNG))
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("Cache-Control = %q, want immutable", got)
	}

	// Block traversal and unsupported methods.
	for _, bad := range []string{"../secret.png", "..\\secret.png", "sub/file.png", "bad.js"} {
		badRec := httptest.NewRecorder()
		mgr.ServeWallpaper(badRec, httptest.NewRequest(http.MethodGet, "/api/appearance/wallpapers/x", nil), bad)
		if badRec.Code != http.StatusNotFound && badRec.Code != http.StatusForbidden {
			t.Errorf("ServeWallpaper(%q) status=%d, want 404 or 403", bad, badRec.Code)
		}
	}
	postRec := httptest.NewRecorder()
	mgr.ServeWallpaper(postRec, httptest.NewRequest(http.MethodPost, "/api/appearance/wallpapers/"+png1, nil), png1)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST ServeWallpaper status=%d, want 405", postRec.Code)
	}

	// Prune keeps only referenced files.
	mgr.PruneUnusedWallpapers([]string{png1})
	if _, err := os.Stat(filepath.Join(tmp, "wallpapers", png1)); err != nil {
		t.Fatalf("referenced wallpaper %s should remain: %v", png1, err)
	}
	for _, pruned := range []string{gifName, webpName, avifName} {
		if _, err := os.Stat(filepath.Join(tmp, "wallpapers", pruned)); !os.IsNotExist(err) {
			t.Errorf("unreferenced wallpaper %s should have been pruned", pruned)
		}
	}
}

func TestExportAndImportZipRoundTripAndSecurity(t *testing.T) {
	tmp := t.TempDir()
	mgr := NewManager(filepath.Join(tmp, "skins"), filepath.Join(tmp, "wallpapers"))

	wpManaged, err := mgr.ImportWallpaperBytes(tinyPNG, "hero.png")
	if err != nil {
		t.Fatal(err)
	}

	settings := model.DefaultAppearanceSettings()
	settings.ActiveSkinID = "aurora-glass"
	settings.SurfaceMaterial = model.SurfaceMaterialGlass
	settings.UseCustomWallpaper = true
	settings.CustomWallpaper.Shared = wpManaged
	settings.Glass = model.GlassTuning{
		Preset:            "custom",
		WallpaperBlurPx:   10,
		ScrimOpacity:      28,
		GlassTransparency: 64,
		Fit:               "cover",
	}

	var buf bytes.Buffer
	err = mgr.ExportZipToWriter(&buf, model.SkinExportRequest{
		ID:          "neon-wave",
		Name:        "霓虹波浪",
		Version:     "1.2.0",
		Author:      "Tester",
		Description: "导出测试皮肤",
	}, settings)
	if err != nil {
		t.Fatalf("ExportZipToWriter failed: %v", err)
	}

	installed, err := mgr.ImportZipReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("ImportZipReader failed: %v", err)
	}
	if installed.Manifest.ID != "neon-wave" || installed.Manifest.Name != "霓虹波浪" || installed.Builtin {
		t.Fatalf("unexpected installed skin: %+v", installed)
	}
	if !strings.HasPrefix(installed.DarkWallpaperURL, "/api/appearance/skins/neon-wave/") {
		t.Fatalf("unexpected dark wallpaper URL: %q", installed.DarkWallpaperURL)
	}
	if installed.LightWallpaperURL == "" {
		t.Fatalf("expected light wallpaper URL in imported skin")
	}

	// Verify public ResolveAppearance strips external ActiveSkin.DirPath while admin keeps it.
	settingsImported := model.DefaultAppearanceSettings()
	settingsImported.ActiveSkinID = "neon-wave"
	pubState := mgr.ResolveAppearance(settingsImported, false)
	if pubState.ActiveSkin == nil || pubState.ActiveSkin.DirPath != "" || pubState.SkinsDir != "" {
		t.Fatalf("public state leaked external skin dirPath: %+v", pubState)
	}
	admState := mgr.ResolveAppearance(settingsImported, true)
	if admState.ActiveSkin == nil || admState.ActiveSkin.DirPath == "" || admState.SkinsDir == "" {
		t.Fatalf("admin state missing external skin dirPath: %+v", admState)
	}

	// ServeSkinAsset serves bundled wallpaper with nosniff and no-cache.
	assetRec := httptest.NewRecorder()
	mgr.ServeSkinAsset(assetRec, httptest.NewRequest(http.MethodGet, "/api/appearance/skins/neon-wave/assets/wallpaper.png", nil), "neon-wave", "assets/wallpaper.png")
	if assetRec.Code != http.StatusOK || !bytes.Equal(assetRec.Body.Bytes(), tinyPNG) {
		t.Fatalf("ServeSkinAsset status=%d len=%d, want 200 len=%d", assetRec.Code, assetRec.Body.Len(), len(tinyPNG))
	}
	if got := assetRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := assetRec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", got)
	}

	// ServeSkinAsset blocks traversal and skin.json reads.
	for _, rel := range []string{"../secret.png", "skin.json", "assets/../../etc/passwd"} {
		badRec := httptest.NewRecorder()
		mgr.ServeSkinAsset(badRec, httptest.NewRequest(http.MethodGet, "/api/appearance/skins/neon-wave/x", nil), "neon-wave", rel)
		if badRec.Code != http.StatusForbidden && badRec.Code != http.StatusNotFound {
			t.Errorf("ServeSkinAsset(%q) status=%d, want 403/404", rel, badRec.Code)
		}
	}

	// Import single top-level directory archive succeeds.
	nestedZip := buildTestZipBytes(t, map[string][]byte{
		"folder-skin/skin.json":        []byte(`{"schemaVersion":1,"id":"nested-skin","name":"嵌套皮肤","version":"1.0.0","dark":{"wallpaper":"assets/bg.png"}}`),
		"folder-skin/assets/bg.png":    tinyPNG,
	})
	nestedPkg, err := mgr.ImportZipReader(bytes.NewReader(nestedZip), int64(len(nestedZip)))
	if err != nil {
		t.Fatalf("ImportZipReader(nested) failed: %v", err)
	}
	if nestedPkg.Manifest.ID != "nested-skin" {
		t.Fatalf("nested skin ID = %q, want nested-skin", nestedPkg.Manifest.ID)
	}

	// Reject Zip-Slip archive (root and nested).
	evilZip := buildTestZipBytes(t, map[string][]byte{
		"skin.json":      []byte(`{"schemaVersion":1,"id":"evil","name":"Evil","version":"1.0.0"}`),
		"../escaped.txt": []byte("owned"),
	})
	if _, err := mgr.ImportZipReader(bytes.NewReader(evilZip), int64(len(evilZip))); err == nil {
		t.Fatalf("expected Zip-Slip archive to be rejected")
	}

	evilNestedZip := buildTestZipBytes(t, map[string][]byte{
		"wrap/skin.json": []byte(`{"schemaVersion":1,"id":"evil2","name":"Evil2","version":"1.0.0"}`),
		"../escaped.txt": []byte("owned"),
	})
	if _, err := mgr.ImportZipReader(bytes.NewReader(evilNestedZip), int64(len(evilNestedZip))); err == nil {
		t.Fatalf("expected nested Zip-Slip archive to be rejected")
	}

	// Reject disallowed file extension (.js).
	jsZip := buildTestZipBytes(t, map[string][]byte{
		"skin.json": []byte(`{"schemaVersion":1,"id":"js-skin","name":"JS","version":"1.0.0"}`),
		"evil.js":   []byte(`alert(1)`),
	})
	if _, err := mgr.ImportZipReader(bytes.NewReader(jsZip), int64(len(jsZip))); err == nil {
		t.Fatalf("expected disallowed extension archive to be rejected")
	}

	// Reject forged image inside zip.
	forgedImgZip := buildTestZipBytes(t, map[string][]byte{
		"skin.json":     []byte(`{"schemaVersion":1,"id":"badimg","name":"BadImg","version":"1.0.0"}`),
		"assets/bg.png": []byte("fake png bytes here"),
	})
	if _, err := mgr.ImportZipReader(bytes.NewReader(forgedImgZip), int64(len(forgedImgZip))); err == nil {
		t.Fatalf("expected forged image inside zip to be rejected")
	}

	// Reject symlink entry inside zip.
	symlinkZip := buildSymlinkZipBytes(t)
	if _, err := mgr.ImportZipReader(bytes.NewReader(symlinkZip), int64(len(symlinkZip))); err == nil {
		t.Fatalf("expected symlink zip entry to be rejected")
	}

	// Reject >100 entries.
	tooMany := make(map[string][]byte, maxZipEntries+2)
	tooMany["skin.json"] = []byte(`{"schemaVersion":1,"id":"many","name":"Many","version":"1.0.0"}`)
	for i := 0; i < maxZipEntries+1; i++ {
		tooMany[fmt.Sprintf("notes/%03d.txt", i)] = []byte("x")
	}
	manyZip := buildTestZipBytes(t, tooMany)
	if _, err := mgr.ImportZipReader(bytes.NewReader(manyZip), int64(len(manyZip))); err == nil {
		t.Fatalf("expected >100 entries zip to be rejected")
	}

	// Reject overriding built-in skin ID.
	conflictZip := buildTestZipBytes(t, map[string][]byte{
		"skin.json": []byte(`{"schemaVersion":1,"id":"default","name":"Fake Default","version":"1.0.0"}`),
	})
	if _, err := mgr.ImportZipReader(bytes.NewReader(conflictZip), int64(len(conflictZip))); err == nil {
		t.Fatalf("expected built-in ID collision zip to be rejected")
	}

	// DeleteSkin checks.
	if err := mgr.DeleteSkin("neon-wave"); err != nil {
		t.Fatalf("DeleteSkin(neon-wave) failed: %v", err)
	}
	if err := mgr.DeleteSkin(DefaultSkinID); !errors.Is(err, ErrBuiltinSkin) {
		t.Fatalf("DeleteSkin(default) = %v, want ErrBuiltinSkin", err)
	}
	if err := mgr.DeleteSkin("no-such-skin"); !errors.Is(err, ErrSkinNotFound) {
		t.Fatalf("DeleteSkin(no-such-skin) = %v, want ErrSkinNotFound", err)
	}
	if err := mgr.DeleteSkin("../bad"); !errors.Is(err, ErrInvalidSkinID) {
		t.Fatalf("DeleteSkin(../bad) = %v, want ErrInvalidSkinID", err)
	}
}

func TestCreateSampleTemplateAndExportWithCustomCSS(t *testing.T) {
	tmp := t.TempDir()
	mgr := NewManager(filepath.Join(tmp, "skins"), filepath.Join(tmp, "wallpapers"))

	pkg, err := mgr.CreateSampleTemplate()
	if err != nil {
		t.Fatalf("CreateSampleTemplate failed: %v", err)
	}
	if pkg.Manifest.ID != "sample-liquid-skin" || !pkg.HasCustomCSS || pkg.SanitizedCSS == "" {
		t.Fatalf("unexpected sample template pkg: %+v", pkg)
	}
	if pkg.Manifest.Author != "OwnCore.Ping" {
		t.Fatalf("sample author = %q, want OwnCore.Ping", pkg.Manifest.Author)
	}
	if len(pkg.CSSWarnings) != 0 {
		t.Fatalf("sample template CSS should have 0 warnings, got %v", pkg.CSSWarnings)
	}

	readmeBytes, err := os.ReadFile(filepath.Join(tmp, "skins", "sample-liquid-skin", "README.txt"))
	if err != nil {
		t.Fatalf("read sample README.txt: %v", err)
	}
	if !strings.Contains(string(readmeBytes), "OwnCore.Ping") {
		t.Fatalf("README.txt missing OwnCore.Ping branding")
	}

	// Re-exporting the sample skin preserves theme.css.
	var exported bytes.Buffer
	st := model.DefaultAppearanceSettings()
	st.ActiveSkinID = "sample-liquid-skin"
	st.SurfaceMaterial = model.SurfaceMaterialGlass
	if err := mgr.ExportZipToWriter(&exported, model.SkinExportRequest{
		ID:   "re-exported-sample",
		Name: "导出示例",
	}, st); err != nil {
		t.Fatalf("ExportZipToWriter(sample) failed: %v", err)
	}
	reimported, err := mgr.ImportZipReader(bytes.NewReader(exported.Bytes()), int64(exported.Len()))
	if err != nil {
		t.Fatalf("ImportZipReader(re-exported) failed: %v", err)
	}
	if !reimported.HasCustomCSS || !strings.Contains(reimported.SanitizedCSS, ".liquid-glass-card") {
		t.Fatalf("expected custom CSS to round-trip, got %+v", reimported)
	}
}

func buildTestZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildSymlinkZipBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("skin.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`{"schemaVersion":1,"id":"sym-skin","name":"Sym","version":"1.0.0"}`))

	hdr := &zip.FileHeader{Name: "assets/link.png"}
	hdr.SetMode(os.ModeSymlink | 0o777)
	sw, err := zw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = sw.Write([]byte("/etc/passwd"))

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
