package skin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"owncore.ping/internal/model"
)

const (
	// AssetBaseURL is the public HTTP path prefix serving managed wallpapers and external skin assets.
	AssetBaseURL = "/api/appearance"
	// DefaultSkinsDir is the default directory storing installed external skin plugin folders.
	DefaultSkinsDir = "./data/skins"
	// DefaultWallpapersDir is the default directory storing managed copies of uploaded wallpapers.
	DefaultWallpapersDir = "./data/wallpapers"
	// MaxWallpaperFileBytes caps uploaded custom wallpapers at 25 MB.
	MaxWallpaperFileBytes = 25 * 1024 * 1024
)

// Sentinel errors returned by Manager operations.
var (
	ErrInvalidSkinID = errors.New("invalid skin id")
	ErrBuiltinSkin   = errors.New("built-in skin cannot be deleted")
	ErrSkinNotFound  = errors.New("external skin not found")
)

// Manager loads built-in and external skin plugins, manages uploaded wallpapers, and serves static appearance assets.
type Manager struct {
	mu            sync.RWMutex
	skinsDir      string
	wallpapersDir string
	assetBaseURL  string
	skins         map[string]model.SkinPackage
	order         []string
}

// NewManager initializes a Manager and performs an initial scan of external skins in skinsDir.
// Missing directories on disk are tolerated without creating empty folders until write operations occur.
func NewManager(skinsDir, wallpapersDir string) *Manager {
	if strings.TrimSpace(skinsDir) == "" {
		skinsDir = DefaultSkinsDir
	}
	if strings.TrimSpace(wallpapersDir) == "" {
		wallpapersDir = DefaultWallpapersDir
	}
	m := &Manager{
		skinsDir:      skinsDir,
		wallpapersDir: wallpapersDir,
		assetBaseURL:  AssetBaseURL,
		skins:         map[string]model.SkinPackage{},
	}
	_, _ = m.Reload()
	return m
}

// SkinsDir returns the configured path where external skin plugin directories are stored.
func (m *Manager) SkinsDir() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.skinsDir
}

// WallpapersDir returns the configured path where managed custom wallpapers are stored.
func (m *Manager) WallpapersDir() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.wallpapersDir
}

// Reload re-scans the external skins directory and rebuilds the in-memory skin catalog.
func (m *Manager) Reload() ([]model.SkinSummary, error) {
	nextSkins := make(map[string]model.SkinPackage)
	var builtinOrder []string

	for _, pkg := range builtinSkinPackages() {
		nextSkins[pkg.Manifest.ID] = pkg
		builtinOrder = append(builtinOrder, pkg.Manifest.ID)
	}

	var externalIDs []string
	entries, err := os.ReadDir(m.skinsDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("skin: read directory %s: %w", m.skinsDir, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dirPath := filepath.Join(m.skinsDir, entry.Name())
		pkg, loadErr := m.loadExternalSkinDir(dirPath)
		if loadErr != nil {
			continue
		}
		if isBuiltinSkinID(pkg.Manifest.ID) {
			continue
		}
		if _, exists := nextSkins[pkg.Manifest.ID]; exists {
			continue
		}
		nextSkins[pkg.Manifest.ID] = pkg
		externalIDs = append(externalIDs, pkg.Manifest.ID)
	}

	sort.Slice(externalIDs, func(i, j int) bool {
		a := nextSkins[externalIDs[i]].Manifest.Name
		b := nextSkins[externalIDs[j]].Manifest.Name
		if a != b {
			return strings.ToLower(a) < strings.ToLower(b)
		}
		return externalIDs[i] < externalIDs[j]
	})

	order := append(builtinOrder, externalIDs...)

	m.mu.Lock()
	m.skins = nextSkins
	m.order = order
	m.mu.Unlock()

	return m.ListSummaries(), nil
}

// ListSummaries returns the catalog summaries for all built-in and installed external skins.
func (m *Manager) ListSummaries() []model.SkinSummary {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]model.SkinSummary, 0, len(m.order))
	for _, id := range m.order {
		pkg, ok := m.skins[id]
		if !ok {
			continue
		}
		out = append(out, summarizeSkinPackage(pkg))
	}
	return out
}

// GetSkin returns a copy of one loaded skin package by ID.
func (m *Manager) GetSkin(id string) (model.SkinPackage, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	pkg, ok := m.skins[strings.TrimSpace(id)]
	return pkg, ok
}

// ResolveAppearance resolves settings, active skin, and verified managed wallpaper URLs for clients.
// When includeLocalPaths is false, server filesystem paths (SkinsDir, WallpapersDir, ActiveSkin.DirPath) are stripped.
func (m *Manager) ResolveAppearance(settings model.AppearanceSettings, includeLocalPaths bool) model.ResolvedAppearanceState {
	model.NormalizeAppearanceSettings(&settings)

	m.mu.RLock()
	activePkg, ok := m.skins[settings.ActiveSkinID]
	if !ok {
		settings.ActiveSkinID = DefaultSkinID
		activePkg = m.skins[DefaultSkinID]
	}
	summaries := make([]model.SkinSummary, 0, len(m.order))
	for _, id := range m.order {
		if pkg, exists := m.skins[id]; exists {
			summaries = append(summaries, summarizeSkinPackage(pkg))
		}
	}
	baseURL := m.assetBaseURL
	skinsDir := m.skinsDir
	wallpapersDir := m.wallpapersDir
	m.mu.RUnlock()

	sharedURL := m.resolveManagedWallpaperURL(baseURL, wallpapersDir, settings.CustomWallpaper.Shared)
	if sharedURL == "" {
		settings.CustomWallpaper.Shared = ""
	}
	darkURL := m.resolveManagedWallpaperURL(baseURL, wallpapersDir, settings.CustomWallpaper.Dark)
	if darkURL == "" {
		settings.CustomWallpaper.Dark = ""
	}
	lightURL := m.resolveManagedWallpaperURL(baseURL, wallpapersDir, settings.CustomWallpaper.Light)
	if lightURL == "" {
		settings.CustomWallpaper.Light = ""
	}
	if sharedURL == "" && darkURL == "" && lightURL == "" {
		settings.UseCustomWallpaper = false
	}

	pkgCopy := activePkg
	state := model.ResolvedAppearanceState{
		Settings:                 settings,
		Skins:                    summaries,
		ActiveSkin:               &pkgCopy,
		CustomWallpaperSharedURL: sharedURL,
		CustomWallpaperDarkURL:   darkURL,
		CustomWallpaperLightURL:  lightURL,
	}

	if includeLocalPaths {
		absSkinsDir := skinsDir
		if abs, err := filepath.Abs(skinsDir); err == nil {
			absSkinsDir = abs
		}
		absWallpapersDir := wallpapersDir
		if abs, err := filepath.Abs(wallpapersDir); err == nil {
			absWallpapersDir = abs
		}
		state.SkinsDir = absSkinsDir
		state.WallpapersDir = absWallpapersDir
	} else if state.ActiveSkin != nil {
		state.ActiveSkin.DirPath = ""
	}

	return state
}

func (m *Manager) resolveManagedWallpaperURL(baseURL, wallpapersDir, filename string) string {
	cleanName, err := validateManagedWallpaperName(filename)
	if err != nil {
		return ""
	}
	fullPath := filepath.Join(wallpapersDir, cleanName)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return ""
	}
	ver := strconv.FormatInt(info.ModTime().Unix(), 36)
	return fmt.Sprintf("%s/wallpapers/%s?v=%s", strings.TrimRight(baseURL, "/"), url.PathEscape(cleanName), ver)
}

// ImportWallpaperBytes validates image magic bytes and writes a managed wallpaper copy into wallpapersDir.
// Returns the stable content-addressed managed filename (e.g. "wp-a1b2c3d4e5f60708.webp").
func (m *Manager) ImportWallpaperBytes(raw []byte, origName string) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("壁纸文件为空")
	}
	if len(raw) > MaxWallpaperFileBytes {
		return "", fmt.Errorf("壁纸文件体积 %.1f MB 超过上限 (25 MB)", float64(len(raw))/(1024*1024))
	}

	ext, err := detectSupportedImageExt(raw, filepath.Ext(origName))
	if err != nil {
		return "", err
	}

	sum := sha256.Sum256(raw)
	filename := fmt.Sprintf("wp-%s%s", hex.EncodeToString(sum[:8]), ext)

	if err := os.MkdirAll(m.wallpapersDir, 0o755); err != nil {
		return "", fmt.Errorf("创建壁纸目录失败: %w", err)
	}
	destPath := filepath.Join(m.wallpapersDir, filename)
	if existing, statErr := os.Stat(destPath); statErr == nil && !existing.IsDir() && existing.Size() == int64(len(raw)) {
		return filename, nil
	}

	tmpFile, err := os.CreateTemp(m.wallpapersDir, ".wp-tmp-*")
	if err != nil {
		return "", fmt.Errorf("创建临时壁纸文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return "", fmt.Errorf("写入托管壁纸失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("保存托管壁纸失败: %w", err)
	}
	_ = os.Chmod(tmpPath, 0o644)

	if err := os.Rename(tmpPath, destPath); err != nil {
		if writeErr := os.WriteFile(destPath, raw, 0o644); writeErr != nil {
			return "", fmt.Errorf("保存托管壁纸失败: %w", writeErr)
		}
	} else {
		cleanupTmp = false
	}
	return filename, nil
}

// PruneUnusedWallpapers deletes managed wp-* files in wallpapersDir that are not referenced.
func (m *Manager) PruneUnusedWallpapers(refs []string) {
	keep := make(map[string]struct{}, len(refs))
	for _, name := range refs {
		if clean, err := validateManagedWallpaperName(name); err == nil {
			keep[clean] = struct{}{}
		}
	}
	entries, err := os.ReadDir(m.wallpapersDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "wp-") {
			continue
		}
		if _, ok := keep[name]; !ok {
			_ = os.Remove(filepath.Join(m.wallpapersDir, name))
		}
	}
}

// DeleteSkin uninstalls an external skin plugin directory and reloads the skin catalog.
func (m *Manager) DeleteSkin(skinID string) error {
	id := strings.TrimSpace(skinID)
	if !IsValidSkinID(id) {
		return fmt.Errorf("%w: %q", ErrInvalidSkinID, skinID)
	}
	if isBuiltinSkinID(id) {
		return fmt.Errorf("%w: %q", ErrBuiltinSkin, id)
	}
	m.mu.RLock()
	pkg, ok := m.skins[id]
	m.mu.RUnlock()
	if !ok || pkg.Builtin || pkg.DirPath == "" {
		return fmt.Errorf("%w: %q", ErrSkinNotFound, id)
	}
	absSkins, err := filepath.Abs(m.skinsDir)
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(pkg.DirPath)
	if err != nil {
		return err
	}
	if !isSubpath(absSkins, absTarget) {
		return errors.New("拒绝删除皮肤目录外的路径")
	}
	if err := os.RemoveAll(absTarget); err != nil {
		return fmt.Errorf("卸载皮肤目录失败: %w", err)
	}
	_, err = m.Reload()
	return err
}

func (m *Manager) loadExternalSkinDir(dirPath string) (model.SkinPackage, error) {
	absDir, err := filepath.Abs(dirPath)
	if err != nil {
		return model.SkinPackage{}, err
	}
	manifestPath := filepath.Join(absDir, "skin.json")
	if !isResolvedWithinDir(absDir, manifestPath) {
		return model.SkinPackage{}, errors.New("skin.json resolves outside skin directory")
	}
	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return model.SkinPackage{}, err
	}
	var manifest model.SkinManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return model.SkinPackage{}, fmt.Errorf("decode skin.json: %w", err)
	}
	if err := validateAndNormalizeManifest(&manifest); err != nil {
		return model.SkinPackage{}, err
	}

	info, _ := os.Stat(manifestPath)
	installedAt := ""
	if info != nil {
		installedAt = info.ModTime().UTC().Format(time.RFC3339)
	}

	resolveSkinImg := func(rel string) string {
		if strings.TrimSpace(rel) == "" {
			return ""
		}
		cleanRel, relErr := CleanSkinRelativeAssetPath(rel, true)
		if relErr != nil {
			return ""
		}
		full := filepath.Join(absDir, filepath.FromSlash(cleanRel))
		if !isSubpath(absDir, full) || !isResolvedWithinDir(absDir, full) {
			return ""
		}
		st, statErr := os.Stat(full)
		if statErr != nil || st.IsDir() {
			return ""
		}
		return fmt.Sprintf(
			"%s/skins/%s/%s?v=%s",
			strings.TrimRight(m.assetBaseURL, "/"),
			url.PathEscape(manifest.ID),
			escapeURLPath(cleanRel),
			strconv.FormatInt(st.ModTime().Unix(), 36),
		)
	}

	previewURL := resolveSkinImg(manifest.Preview)
	darkWPURL := resolveSkinImg(manifest.Dark.Wallpaper)
	lightWPURL := resolveSkinImg(manifest.Light.Wallpaper)

	var (
		hasCustomCSS bool
		sanitizedCSS string
		cssWarnings  []string
	)
	if strings.TrimSpace(manifest.CustomCSSFile) != "" {
		cleanCSS := strings.ReplaceAll(strings.TrimSpace(manifest.CustomCSSFile), "\\", "/")
		if !strings.HasPrefix(cleanCSS, "/") && !strings.Contains(cleanCSS, "..") && strings.HasSuffix(strings.ToLower(cleanCSS), ".css") {
			cssFullPath := filepath.Join(absDir, filepath.FromSlash(cleanCSS))
			if isSubpath(absDir, cssFullPath) && isResolvedWithinDir(absDir, cssFullPath) {
				if cssBytes, cssErr := os.ReadFile(cssFullPath); cssErr == nil && len(bytes.TrimSpace(cssBytes)) > 0 {
					hasCustomCSS = true
					sanitizedCSS, cssWarnings = SanitizeSkinCSS(string(cssBytes), manifest.ID, m.assetBaseURL, absDir)
				}
			}
		}
	}

	return model.SkinPackage{
		Manifest:          manifest,
		Builtin:           false,
		DirPath:           absDir,
		PreviewURL:        previewURL,
		DarkWallpaperURL:  darkWPURL,
		LightWallpaperURL: lightWPURL,
		HasCustomCSS:      hasCustomCSS,
		SanitizedCSS:      sanitizedCSS,
		CSSWarnings:       cssWarnings,
		InstalledAt:       installedAt,
	}, nil
}

func validateAndNormalizeManifest(manifest *model.SkinManifest) error {
	if manifest == nil {
		return errors.New("manifest is nil")
	}
	if manifest.SchemaVersion == 0 {
		manifest.SchemaVersion = 1
	}
	if manifest.SchemaVersion != 1 {
		return fmt.Errorf("不支持的皮肤清单版本 schemaVersion=%d（仅支持 1）", manifest.SchemaVersion)
	}
	manifest.ID = strings.ToLower(strings.TrimSpace(manifest.ID))
	if !IsValidSkinID(manifest.ID) {
		return fmt.Errorf("皮肤 ID %q 不合法（仅允许小写字母、数字、连字符与下划线，最长 48 字符）", manifest.ID)
	}
	manifest.Name = strings.TrimSpace(manifest.Name)
	if manifest.Name == "" {
		return errors.New("皮肤名称 (name) 不能为空")
	}
	manifest.Version = strings.TrimSpace(manifest.Version)
	if manifest.Version == "" {
		manifest.Version = "1.0.0"
	}
	manifest.Author = strings.TrimSpace(manifest.Author)
	manifest.Description = strings.TrimSpace(manifest.Description)
	manifest.Preview = strings.TrimSpace(manifest.Preview)
	manifest.CustomCSSFile = strings.TrimSpace(manifest.CustomCSSFile)

	switch strings.ToLower(strings.TrimSpace(manifest.PreferredTheme)) {
	case "dark", "light":
		manifest.PreferredTheme = strings.ToLower(strings.TrimSpace(manifest.PreferredTheme))
	default:
		manifest.PreferredTheme = "auto"
	}

	switch strings.ToLower(strings.TrimSpace(manifest.PreferredMaterial)) {
	case model.SurfaceMaterialGlass, model.SurfaceMaterialMica, model.SurfaceMaterialSolid:
		manifest.PreferredMaterial = strings.ToLower(strings.TrimSpace(manifest.PreferredMaterial))
	default:
		manifest.PreferredMaterial = model.SurfaceMaterialGlass
	}

	normalizeSkinTokens(&manifest.Dark)
	normalizeSkinTokens(&manifest.Light)
	return nil
}

func normalizeSkinTokens(tokens *model.SkinThemeTokens) {
	if tokens == nil {
		return
	}
	tokens.AccentColor = SanitizeHexColor(tokens.AccentColor)
	tokens.BackdropCSS = SanitizeBackdropCSS(tokens.BackdropCSS)
	tokens.Wallpaper = strings.TrimSpace(tokens.Wallpaper)
	if tokens.CardRadiusPx != 0 {
		if tokens.CardRadiusPx < 8 {
			tokens.CardRadiusPx = 8
		} else if tokens.CardRadiusPx > 24 {
			tokens.CardRadiusPx = 24
		}
	}
	if tokens.Glass != nil {
		model.NormalizeGlassTuning(tokens.Glass)
	}
}

func summarizeSkinPackage(pkg model.SkinPackage) model.SkinSummary {
	return model.SkinSummary{
		ID:                pkg.Manifest.ID,
		Name:              pkg.Manifest.Name,
		Version:           pkg.Manifest.Version,
		Author:            pkg.Manifest.Author,
		Description:       pkg.Manifest.Description,
		Builtin:           pkg.Builtin,
		PreferredTheme:    pkg.Manifest.PreferredTheme,
		PreferredMaterial: pkg.Manifest.PreferredMaterial,
		PreviewURL:        pkg.PreviewURL,
		DarkWallpaperURL:  pkg.DarkWallpaperURL,
		LightWallpaperURL: pkg.LightWallpaperURL,
		DarkBackdropCSS:   pkg.Manifest.Dark.BackdropCSS,
		LightBackdropCSS:  pkg.Manifest.Light.BackdropCSS,
		DarkAccentColor:   pkg.Manifest.Dark.AccentColor,
		LightAccentColor:  pkg.Manifest.Light.AccentColor,
		HasCustomCSS:      pkg.HasCustomCSS,
		CSSWarnings:       pkg.CSSWarnings,
		InstalledAt:       pkg.InstalledAt,
	}
}

func validateManagedWallpaperName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", errors.New("empty wallpaper filename")
	}
	if strings.ContainsAny(trimmed, `/\:*?"<>|`) || trimmed == "." || trimmed == ".." {
		return "", fmt.Errorf("invalid wallpaper filename %q", name)
	}
	ext := strings.ToLower(filepath.Ext(trimmed))
	if !allowedWallpaperExts[ext] {
		return "", fmt.Errorf("unsupported wallpaper extension %q", ext)
	}
	return trimmed, nil
}

// detectSupportedImageExt inspects magic bytes to verify the data is a genuine PNG/JPEG/WebP/GIF/AVIF image.
func detectSupportedImageExt(data []byte, fallbackExt string) (string, error) {
	if len(data) < 12 {
		return "", errors.New("图片文件数据不完整或格式不受支持")
	}
	// Check AVIF ISO-BMFF ftyp box (bytes 4..8 == "ftyp" and brand contains avif/avis).
	if bytes.Equal(data[4:8], []byte("ftyp")) {
		headLen := len(data)
		if headLen > 64 {
			headLen = 64
		}
		header := string(data[8:headLen])
		if strings.Contains(header, "avif") || strings.Contains(header, "avis") {
			return ".avif", nil
		}
	}
	// Check WebP RIFF....WEBP explicitly.
	if bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return ".webp", nil
	}
	mimeType := http.DetectContentType(data[:min(512, len(data))])
	switch mimeType {
	case "image/png":
		return ".png", nil
	case "image/jpeg":
		return ".jpg", nil
	case "image/gif":
		return ".gif", nil
	case "image/webp":
		return ".webp", nil
	default:
		_ = fallbackExt
		return "", fmt.Errorf("不支持的图片格式 (%s)，请选择 PNG、JPG、WebP、AVIF 或 GIF 图片", mimeType)
	}
}

func isSubpath(baseDir, targetPath string) bool {
	rel, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

func isResolvedWithinDir(baseDir, targetPath string) bool {
	evalBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return false
	}
	evalTarget, err := filepath.EvalSymlinks(targetPath)
	if err != nil {
		return false
	}
	return isSubpath(evalBase, evalTarget)
}
