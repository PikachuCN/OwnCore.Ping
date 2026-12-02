package skin

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ServeWallpaper serves a managed custom wallpaper file from wallpapersDir with strict path traversal protection.
func (m *Manager) ServeWallpaper(w http.ResponseWriter, r *http.Request, filename string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.ContainsAny(filename, `/\`) {
		http.NotFound(w, r)
		return
	}
	cleanName, err := validateManagedWallpaperName(filename)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	absDir, err := filepath.Abs(m.wallpapersDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	fullPath := filepath.Join(absDir, cleanName)
	if !isSubpath(absDir, fullPath) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	evalDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	evalPath, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !isSubpath(evalDir, evalPath) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	immutable := strings.HasPrefix(cleanName, "wp-")
	serveStaticFile(w, r, evalPath, immutable)
}

// ServeSkinAsset serves a validated image or font asset from an installed external skin directory.
func (m *Manager) ServeSkinAsset(w http.ResponseWriter, r *http.Request, skinID, relPath string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	skinID = strings.TrimSpace(skinID)
	if !IsValidSkinID(skinID) {
		http.NotFound(w, r)
		return
	}
	cleanRel, err := CleanSkinRelativeAssetPath(relPath, false)
	if err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	m.mu.RLock()
	pkg, exists := m.skins[skinID]
	m.mu.RUnlock()
	if !exists || pkg.Builtin || pkg.DirPath == "" {
		http.NotFound(w, r)
		return
	}
	absSkinDir, err := filepath.Abs(pkg.DirPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	fullPath := filepath.Join(absSkinDir, filepath.FromSlash(cleanRel))
	if !isSubpath(absSkinDir, fullPath) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	evalSkinDir, err := filepath.EvalSymlinks(absSkinDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	evalPath, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !isSubpath(evalSkinDir, evalPath) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	serveStaticFile(w, r, evalPath, false)
}

func serveStaticFile(w http.ResponseWriter, r *http.Request, fullPath string, immutable bool) {
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ext := strings.ToLower(filepath.Ext(fullPath))
	if ct := contentTypeForExt(ext); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if immutable {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, fullPath)
}

func contentTypeForExt(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".gif":
		return "image/gif"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	default:
		return mime.TypeByExtension(ext)
	}
}
