package skin

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"owncore.ping/internal/model"
)

const (
	maxZipEntries           = 100
	maxZipUncompressedBytes = 50 * 1024 * 1024
)

var allowedZipExts = map[string]bool{
	".json":  true,
	".css":   true,
	".png":   true,
	".jpg":   true,
	".jpeg":  true,
	".webp":  true,
	".avif":  true,
	".gif":   true,
	".woff2": true,
	".woff":  true,
	".ttf":   true,
	".md":    true,
	".txt":   true,
}

var reSlugNonAlnum = regexp.MustCompile(`[^a-z0-9_-]+`)

// ImportZipReader validates and installs a .zip skin plugin archive into skinsDir/<id>/ and reloads the catalog.
func (m *Manager) ImportZipReader(r io.ReaderAt, size int64) (model.SkinPackage, error) {
	if r == nil || size <= 0 {
		return model.SkinPackage{}, errors.New("皮肤压缩包为空")
	}

	zr, err := zip.NewReader(r, size)
	if err != nil {
		return model.SkinPackage{}, fmt.Errorf("无法解析皮肤包 (.zip): %w", err)
	}

	if len(zr.File) == 0 {
		return model.SkinPackage{}, errors.New("皮肤压缩包为空")
	}
	if len(zr.File) > maxZipEntries {
		return model.SkinPackage{}, fmt.Errorf("皮肤包内文件数量过多（最多 %d 个）", maxZipEntries)
	}

	// Determine whether skin.json sits at zip root or inside a single top-level directory.
	stripPrefix := ""
	manifestFound := false
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		norm := normalizeZipEntryPath(f.Name)
		if norm == "skin.json" {
			manifestFound = true
			stripPrefix = ""
			break
		}
	}
	if !manifestFound {
		var candidates []string
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			norm := normalizeZipEntryPath(f.Name)
			if strings.Count(norm, "/") == 1 && strings.HasSuffix(norm, "/skin.json") {
				candidates = append(candidates, strings.TrimSuffix(norm, "skin.json"))
			}
		}
		if len(candidates) == 1 {
			manifestFound = true
			stripPrefix = candidates[0]
		}
	}
	if !manifestFound {
		return model.SkinPackage{}, errors.New("皮肤包缺少有效的 skin.json 清单文件")
	}

	// Stage extraction into a temporary directory first for atomic validation and installation.
	if err := os.MkdirAll(m.skinsDir, 0o755); err != nil {
		return model.SkinPackage{}, fmt.Errorf("创建皮肤目录失败: %w", err)
	}
	stageDir, err := os.MkdirTemp(m.skinsDir, ".stage-skin-*")
	if err != nil {
		return model.SkinPackage{}, fmt.Errorf("创建临时解压目录失败: %w", err)
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	absStage, err := filepath.Abs(stageDir)
	if err != nil {
		return model.SkinPackage{}, err
	}

	var totalExtracted int64
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return model.SkinPackage{}, fmt.Errorf("皮肤包包含不安全的符号链接: %s", f.Name)
		}
		rawSlashed := strings.ReplaceAll(strings.TrimSpace(f.Name), "\\", "/")
		if strings.HasPrefix(rawSlashed, "/") || hasTraversalSegment(rawSlashed) {
			return model.SkinPackage{}, fmt.Errorf("皮肤包包含非法路径: %s", f.Name)
		}

		norm := normalizeZipEntryPath(f.Name)
		if norm == "" || strings.HasPrefix(norm, "__MACOSX/") {
			continue
		}
		if stripPrefix != "" {
			if !strings.HasPrefix(norm, stripPrefix) {
				continue
			}
			norm = strings.TrimPrefix(norm, stripPrefix)
		}
		if norm == "" || f.FileInfo().IsDir() {
			continue
		}
		if strings.HasPrefix(norm, "/") || hasTraversalSegment(norm) {
			return model.SkinPackage{}, fmt.Errorf("皮肤包包含非法路径: %s", f.Name)
		}
		ext := strings.ToLower(path.Ext(norm))
		if !allowedZipExts[ext] {
			return model.SkinPackage{}, fmt.Errorf("皮肤包包含不受支持的文件类型: %s", norm)
		}

		destPath := filepath.Join(absStage, filepath.FromSlash(norm))
		absDest, _ := filepath.Abs(destPath)
		if !isSubpath(absStage, absDest) {
			return model.SkinPackage{}, fmt.Errorf("检测到路径穿越风险: %s", f.Name)
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return model.SkinPackage{}, err
		}
		rc, err := f.Open()
		if err != nil {
			return model.SkinPackage{}, err
		}
		limited := io.LimitReader(rc, maxZipUncompressedBytes-totalExtracted+1)
		data, readErr := io.ReadAll(limited)
		_ = rc.Close()
		if readErr != nil {
			return model.SkinPackage{}, readErr
		}
		totalExtracted += int64(len(data))
		if totalExtracted > maxZipUncompressedBytes {
			return model.SkinPackage{}, errors.New("皮肤包解压后体积超过 50 MB 上限")
		}

		// Verify image files match genuine image magic bytes.
		if allowedWallpaperExts[ext] {
			if _, imgErr := detectSupportedImageExt(data, ext); imgErr != nil {
				return model.SkinPackage{}, fmt.Errorf("文件 %s 校验失败: %w", norm, imgErr)
			}
		}

		if err := os.WriteFile(destPath, data, 0o644); err != nil {
			return model.SkinPackage{}, err
		}
	}

	pkg, err := m.loadExternalSkinDir(absStage)
	if err != nil {
		return model.SkinPackage{}, fmt.Errorf("皮肤清单校验失败: %w", err)
	}
	if isBuiltinSkinID(pkg.Manifest.ID) {
		return model.SkinPackage{}, fmt.Errorf("皮肤 ID %q 与内置皮肤冲突，请更换 ID 后重试", pkg.Manifest.ID)
	}

	finalDir := filepath.Join(m.skinsDir, pkg.Manifest.ID)
	backupDir := finalDir + ".bak"
	_ = os.RemoveAll(backupDir)
	hadOld := false
	if _, statErr := os.Stat(finalDir); statErr == nil {
		if err := os.Rename(finalDir, backupDir); err != nil {
			return model.SkinPackage{}, fmt.Errorf("替换旧版本皮肤目录失败: %w", err)
		}
		hadOld = true
	}
	if err := os.Rename(absStage, finalDir); err != nil {
		if hadOld {
			_ = os.Rename(backupDir, finalDir)
		}
		return model.SkinPackage{}, fmt.Errorf("安装皮肤目录失败: %w", err)
	}
	cleanupStage = false
	if hadOld {
		_ = os.RemoveAll(backupDir)
	}

	if _, err := m.Reload(); err != nil {
		return model.SkinPackage{}, err
	}
	installed, ok := m.GetSkin(pkg.Manifest.ID)
	if !ok {
		return model.SkinPackage{}, errors.New("皮肤安装后未能成功加载")
	}
	return installed, nil
}

// SuggestedExportFilename returns a safe ASCII .zip download filename derived from req.
func SuggestedExportFilename(req model.SkinExportRequest) string {
	id := slugifySkinID(req.ID, req.Name)
	if isBuiltinSkinID(id) {
		id = "custom-" + id
	}
	return id + ".zip"
}

// ExportZipToWriter streams a shareable .zip skin plugin containing the current wallpaper(s),
// Liquid Glass tuning, active skin tokens, and optional custom theme.css directly to w.
func (m *Manager) ExportZipToWriter(w io.Writer, req model.SkinExportRequest, settings model.AppearanceSettings) error {
	if w == nil {
		return errors.New("导出目标写入器不能为空")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return errors.New("请先填写皮肤名称")
	}
	id := slugifySkinID(req.ID, name)
	if isBuiltinSkinID(id) {
		id = "custom-" + id
	}
	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = "1.0.0"
	}
	author := strings.TrimSpace(req.Author)
	if author == "" {
		author = "OwnCore.Ping"
	}
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		desc = "由 OwnCore.Ping 外观与皮肤管理导出的自定义液态玻璃皮肤包"
	}

	model.NormalizeAppearanceSettings(&settings)
	glassCopy := settings.Glass
	activePkg, hasActive := m.GetSkin(settings.ActiveSkinID)

	manifest := model.SkinManifest{
		SchemaVersion:     1,
		ID:                id,
		Name:              name,
		Version:           version,
		Author:            author,
		Description:       desc,
		PreferredTheme:    "auto",
		PreferredMaterial: model.NormalizeSurfaceMaterial(settings.SurfaceMaterial),
	}
	if hasActive {
		manifest.Dark = activePkg.Manifest.Dark
		manifest.Light = activePkg.Manifest.Light
	}
	manifest.Dark.Glass = &glassCopy
	manifest.Light.Glass = &glassCopy

	// Collect asset files to bundle into zip: zipRelPath -> diskSourcePath.
	bundledAssets := make(map[string]string)

	bundleImage := func(srcPath, targetBase string) string {
		if srcPath == "" {
			return ""
		}
		if info, err := os.Stat(srcPath); err != nil || info.IsDir() {
			return ""
		}
		ext := strings.ToLower(filepath.Ext(srcPath))
		if !allowedWallpaperExts[ext] {
			return ""
		}
		rel := "assets/" + targetBase + ext
		bundledAssets[rel] = srcPath
		return rel
	}

	if settings.UseCustomWallpaper {
		manifest.Dark.Wallpaper = ""
		manifest.Light.Wallpaper = ""
		if settings.CustomWallpaper.SeparateByTheme {
			if cleanName, err := validateManagedWallpaperName(settings.CustomWallpaper.Dark); err == nil {
				manifest.Dark.Wallpaper = bundleImage(filepath.Join(m.wallpapersDir, cleanName), "wallpaper-dark")
			}
			if cleanName, err := validateManagedWallpaperName(settings.CustomWallpaper.Light); err == nil {
				manifest.Light.Wallpaper = bundleImage(filepath.Join(m.wallpapersDir, cleanName), "wallpaper-light")
			}
			if manifest.Dark.Wallpaper == "" {
				if cleanName, err := validateManagedWallpaperName(settings.CustomWallpaper.Shared); err == nil {
					manifest.Dark.Wallpaper = bundleImage(filepath.Join(m.wallpapersDir, cleanName), "wallpaper-shared")
				}
			}
			if manifest.Light.Wallpaper == "" {
				if cleanName, err := validateManagedWallpaperName(settings.CustomWallpaper.Shared); err == nil {
					manifest.Light.Wallpaper = bundleImage(filepath.Join(m.wallpapersDir, cleanName), "wallpaper-shared")
				}
			}
		} else if cleanName, err := validateManagedWallpaperName(settings.CustomWallpaper.Shared); err == nil {
			rel := bundleImage(filepath.Join(m.wallpapersDir, cleanName), "wallpaper")
			manifest.Dark.Wallpaper = rel
			manifest.Light.Wallpaper = rel
		}
	} else if hasActive && !activePkg.Builtin && activePkg.DirPath != "" {
		if activePkg.Manifest.Dark.Wallpaper != "" {
			if cleanRel, err := CleanSkinRelativeAssetPath(activePkg.Manifest.Dark.Wallpaper, true); err == nil {
				manifest.Dark.Wallpaper = bundleImage(filepath.Join(activePkg.DirPath, filepath.FromSlash(cleanRel)), "wallpaper-dark")
			}
		}
		if activePkg.Manifest.Light.Wallpaper != "" {
			if cleanRel, err := CleanSkinRelativeAssetPath(activePkg.Manifest.Light.Wallpaper, true); err == nil {
				manifest.Light.Wallpaper = bundleImage(filepath.Join(activePkg.DirPath, filepath.FromSlash(cleanRel)), "wallpaper-light")
			}
		}
	}

	if manifest.Dark.Wallpaper != "" {
		manifest.Preview = manifest.Dark.Wallpaper
	} else if manifest.Light.Wallpaper != "" {
		manifest.Preview = manifest.Light.Wallpaper
	}

	var customCSS string
	if hasActive && activePkg.HasCustomCSS && !activePkg.Builtin && activePkg.DirPath != "" {
		cssRel := strings.ReplaceAll(strings.TrimSpace(activePkg.Manifest.CustomCSSFile), "\\", "/")
		if cssRel != "" && !strings.HasPrefix(cssRel, "/") && !hasTraversalSegment(cssRel) && strings.HasSuffix(strings.ToLower(cssRel), ".css") {
			rawCSSPath := filepath.Join(activePkg.DirPath, filepath.FromSlash(cssRel))
			if isSubpath(activePkg.DirPath, rawCSSPath) && isResolvedWithinDir(activePkg.DirPath, rawCSSPath) {
				if b, err := os.ReadFile(rawCSSPath); err == nil && len(b) > 0 {
					customCSS = string(b)
					manifest.CustomCSSFile = "theme.css"
				}
			}
		}
	}

	zw := zip.NewWriter(w)

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		return err
	}
	manifestBytes = append(manifestBytes, '\n')

	if err := writeZipBytes(zw, "skin.json", manifestBytes); err != nil {
		_ = zw.Close()
		return err
	}
	if customCSS != "" {
		if err := writeZipBytes(zw, "theme.css", []byte(customCSS)); err != nil {
			_ = zw.Close()
			return err
		}
	}

	rels := make([]string, 0, len(bundledAssets))
	for rel := range bundledAssets {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	for _, rel := range rels {
		raw, readErr := os.ReadFile(bundledAssets[rel])
		if readErr != nil {
			_ = zw.Close()
			return readErr
		}
		if err := writeZipBytes(zw, rel, raw); err != nil {
			_ = zw.Close()
			return err
		}
	}

	return zw.Close()
}

// CreateSampleTemplate scaffolds a documented sample external skin plugin in <skinsDir>/sample-liquid-skin/.
func (m *Manager) CreateSampleTemplate() (model.SkinPackage, error) {
	const sampleID = "sample-liquid-skin"
	dir := filepath.Join(m.skinsDir, sampleID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return model.SkinPackage{}, fmt.Errorf("创建示例皮肤目录失败: %w", err)
	}

	balanced := model.GlassTuningForPreset("balanced")
	manifest := model.SkinManifest{
		SchemaVersion:     1,
		ID:                sampleID,
		Name:              "示例插件皮肤",
		Version:           "1.0.0",
		Author:            "OwnCore.Ping",
		Description:       "可编辑的外部皮肤插件模板：可直接修改 skin.json、放入图片壁纸或调整 theme.css，然后在后台点击热重载生效。",
		PreferredTheme:    "auto",
		PreferredMaterial: model.SurfaceMaterialGlass,
		CustomCSSFile:     "theme.css",
		Dark: model.SkinThemeTokens{
			AccentColor:  "#8b5cf6",
			BackdropCSS:  "radial-gradient(ellipse 66% 54% at 18% 14%, rgba(139, 92, 246, 0.42) 0%, rgba(139, 92, 246, 0) 70%), radial-gradient(ellipse 58% 50% at 84% 20%, rgba(236, 72, 153, 0.28) 0%, rgba(236, 72, 153, 0) 68%), radial-gradient(ellipse 62% 54% at 52% 90%, rgba(59, 130, 246, 0.30) 0%, rgba(59, 130, 246, 0) 72%), linear-gradient(155deg, #0b0816 0%, #130e24 52%, #0a0b17 100%)",
			CardRadiusPx: 18,
			Glass:        &balanced,
		},
		Light: model.SkinThemeTokens{
			AccentColor:  "#7c3aed",
			BackdropCSS:  "radial-gradient(ellipse 66% 54% at 18% 14%, rgba(167, 139, 250, 0.42) 0%, rgba(167, 139, 250, 0) 70%), radial-gradient(ellipse 58% 50% at 84% 20%, rgba(249, 168, 212, 0.36) 0%, rgba(249, 168, 212, 0) 68%), radial-gradient(ellipse 62% 54% at 52% 90%, rgba(147, 197, 253, 0.36) 0%, rgba(147, 197, 253, 0) 72%), linear-gradient(155deg, #f5f2ff 0%, #f8f1fb 52%, #eef4ff 100%)",
			CardRadiusPx: 18,
			Glass:        &balanced,
		},
	}

	rawManifest, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return model.SkinPackage{}, err
	}
	rawManifest = append(rawManifest, '\n')
	if err := os.WriteFile(filepath.Join(dir, "skin.json"), rawManifest, 0o644); err != nil {
		return model.SkinPackage{}, err
	}

	sampleCSS := `/* OwnCore.Ping 示例皮肤自定义样式（仅作用于当前皮肤激活时） */
/* 提示：后端安全沙箱会拦截 @import 与外部网络链接，请将图片放入当前皮肤目录并使用相对路径引用。 */

html[data-skin-id="sample-liquid-skin"] .liquid-glass-card {
  border-color: rgba(139, 92, 246, 0.22);
}

html.dark[data-skin-id="sample-liquid-skin"] .liquid-glass-card {
  border-color: rgba(167, 139, 250, 0.20);
}
`
	if err := os.WriteFile(filepath.Join(dir, "theme.css"), []byte(sampleCSS), 0o644); err != nil {
		return model.SkinPackage{}, err
	}

	readme := `OwnCore.Ping 外部皮肤插件模板说明
====================================

1. 目录结构
   - skin.json : 皮肤清单（Schema v1），定义名称、版本、深浅两套壁纸/渐变背景、强调色、圆角与默认液态玻璃参数。
   - theme.css : 可选样式覆写文件（加载前由后端自动净化，屏蔽外链与不安全指令）。
   - assets/   : 可选图片目录，可将自定义壁纸放入此目录并在 skin.json 中设置 "wallpaper": "assets/bg.webp"。

2. 快速调试
   修改本目录中的任意文件后，在 OwnCore.Ping 管理后台「外观与皮肤 -> 皮肤插件库」中点击「热重载目录」即可生效，并通过 SSE 实时同步至所有在线页面。

3. 打包分享
   将本目录打包为 .zip（确保 skin.json 位于根目录或单层子目录下），即可在「外观与皮肤」中通过「上传导入 .zip 皮肤包」安装分享。
`
	if err := os.WriteFile(filepath.Join(dir, "README.txt"), []byte(readme), 0o644); err != nil {
		return model.SkinPackage{}, err
	}

	if _, err := m.Reload(); err != nil {
		return model.SkinPackage{}, err
	}
	pkg, ok := m.GetSkin(sampleID)
	if !ok {
		return model.SkinPackage{}, errors.New("示例皮肤模板生成后加载失败")
	}
	return pkg, nil
}

func normalizeZipEntryPath(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimPrefix(s, "/")
	return s
}

func hasTraversalSegment(slashed string) bool {
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func slugifySkinID(rawID, fallbackName string) string {
	candidate := strings.ToLower(strings.TrimSpace(rawID))
	if candidate == "" {
		candidate = strings.ToLower(strings.TrimSpace(fallbackName))
	}
	candidate = reSlugNonAlnum.ReplaceAllString(candidate, "-")
	candidate = strings.Trim(candidate, "-_")
	if len(candidate) > 40 {
		candidate = strings.Trim(candidate[:40], "-_")
	}
	if !IsValidSkinID(candidate) {
		return "custom-skin"
	}
	return candidate
}

func writeZipBytes(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}
