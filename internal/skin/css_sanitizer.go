package skin

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// MaxCustomCSSBytes caps custom skin theme.css file size to 256 KB.
	MaxCustomCSSBytes = 256 * 1024
)

var (
	reSkinID        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	reHexColor      = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	reCSSComment    = regexp.MustCompile(`(?s)/\*.*?\*/`)
	reAtRuleBlocked = regexp.MustCompile(`(?im)@(import|charset|namespace|document)\b[^;{]*(\{[^}]*\}|;|$)`)
	reExpression    = regexp.MustCompile(`(?i)expression\s*\([^)]*\)`)
	reBehaviorProp  = regexp.MustCompile(`(?im)(^|[;\s{])(behavior|-moz-binding)\s*:[^;}\n]*;?`)
	reCSSURL        = regexp.MustCompile(`(?i)url\(\s*([^)]*?)\s*\)`)
)

// allowedSkinAssetExts lists file extensions that may be referenced from skin.json or theme.css.
var allowedSkinAssetExts = map[string]bool{
	".png":   true,
	".jpg":   true,
	".jpeg":  true,
	".webp":  true,
	".avif":  true,
	".gif":   true,
	".woff2": true,
	".woff":  true,
	".ttf":   true,
}

// allowedWallpaperExts lists image extensions allowed for wallpapers.
var allowedWallpaperExts = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".webp": true,
	".avif": true,
	".gif":  true,
}

// IsValidSkinID reports whether id is a safe slug suitable as a directory and URL segment.
func IsValidSkinID(id string) bool {
	return reSkinID.MatchString(id)
}

// SanitizeHexColor validates a 6-digit hex color string ("#RRGGBB"). Returns empty string if invalid.
func SanitizeHexColor(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !reHexColor.MatchString(trimmed) {
		return ""
	}
	return strings.ToLower(trimmed)
}

// SanitizeBackdropCSS validates a pure CSS gradient/color backdrop expression (no url(), no block injection).
func SanitizeBackdropCSS(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 4096 {
		return ""
	}
	lower := strings.ToLower(trimmed)
	for _, forbidden := range []string{";", "{", "}", "/*", "*/", "url(", "expression(", "javascript:", "@import", "<", ">"} {
		if strings.Contains(lower, forbidden) {
			return ""
		}
	}
	return trimmed
}

// CleanSkinRelativeAssetPath validates and normalizes a relative asset path inside a skin directory.
// Returns slash-separated clean path (e.g. "assets/bg.webp") or error if unsafe/unsupported.
func CleanSkinRelativeAssetPath(raw string, imageOnly bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty asset path")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return "", fmt.Errorf("invalid control characters in asset path")
	}
	if idx := strings.IndexAny(trimmed, "?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	slashed := strings.ReplaceAll(trimmed, "\\", "/")
	if strings.HasPrefix(slashed, "/") || strings.Contains(slashed, ":") {
		return "", fmt.Errorf("absolute or scheme path %q is not allowed", raw)
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "../") || cleaned == ".." || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("path traversal %q is not allowed", raw)
	}
	ext := strings.ToLower(path.Ext(cleaned))
	if imageOnly {
		if !allowedWallpaperExts[ext] {
			return "", fmt.Errorf("unsupported image extension %q", ext)
		}
	} else if !allowedSkinAssetExts[ext] {
		return "", fmt.Errorf("unsupported skin asset extension %q", ext)
	}
	return cleaned, nil
}

// SanitizeSkinCSS strips dangerous directives and external URLs from a skin's custom theme.css,
// rewriting valid package-local relative url(...) references to "<assetBaseURL>/skins/<skinID>/<rel>".
func SanitizeSkinCSS(rawCSS, skinID, assetBaseURL, skinDir string) (string, []string) {
	if len(rawCSS) == 0 {
		return "", nil
	}
	var warnings []string
	css := rawCSS
	if len(css) > MaxCustomCSSBytes {
		css = css[:MaxCustomCSSBytes]
		warnings = append(warnings, "自定义 CSS 超过 256KB 上限，已自动截断")
	}

	// Strip comments first so blocked tokens cannot be smuggled via comment splitting.
	css = reCSSComment.ReplaceAllString(css, "")

	// Block @import / @charset / @namespace / @document rules.
	if reAtRuleBlocked.MatchString(css) {
		css = reAtRuleBlocked.ReplaceAllString(css, "")
		warnings = append(warnings, "已拦截不允许的 @import / @charset / @namespace / @document 规则")
	}

	// Block legacy expression() / behavior / -moz-binding directives.
	if reExpression.MatchString(css) {
		css = reExpression.ReplaceAllString(css, "none")
		warnings = append(warnings, "已移除不安全的 CSS expression() 表达式")
	}
	if reBehaviorProp.MatchString(css) {
		css = reBehaviorProp.ReplaceAllString(css, "$1")
		warnings = append(warnings, "已移除不安全的 behavior / -moz-binding 属性")
	}

	baseURL := strings.TrimRight(strings.TrimSpace(assetBaseURL), "/")
	if baseURL == "" {
		baseURL = AssetBaseURL
	}
	var absSkinDir string
	if skinDir != "" {
		if abs, err := filepath.Abs(skinDir); err == nil {
			absSkinDir = abs
		}
	}

	blockedExternalURL := false
	blockedInvalidAsset := false

	css = reCSSURL.ReplaceAllStringFunc(css, func(match string) string {
		sub := reCSSURL.FindStringSubmatch(match)
		if len(sub) < 2 {
			return "none"
		}
		rawVal := strings.TrimSpace(sub[1])
		rawVal = strings.Trim(rawVal, `"'`)
		rawVal = strings.TrimSpace(rawVal)
		if rawVal == "" {
			return "none"
		}
		lower := strings.ToLower(rawVal)
		if strings.HasPrefix(lower, "http://") ||
			strings.HasPrefix(lower, "https://") ||
			strings.HasPrefix(lower, "//") ||
			strings.HasPrefix(lower, "javascript:") ||
			strings.HasPrefix(lower, "vbscript:") ||
			strings.HasPrefix(lower, "file:") ||
			strings.HasPrefix(lower, "data:") {
			blockedExternalURL = true
			return "none"
		}

		relPath, err := CleanSkinRelativeAssetPath(rawVal, false)
		if err != nil {
			blockedInvalidAsset = true
			return "none"
		}
		if absSkinDir != "" {
			absPath := filepath.Join(absSkinDir, filepath.FromSlash(relPath))
			if !isSubpath(absSkinDir, absPath) {
				blockedInvalidAsset = true
				return "none"
			}
			info, statErr := os.Stat(absPath)
			if statErr != nil || info.IsDir() {
				blockedInvalidAsset = true
				return "none"
			}
			if !isResolvedWithinDir(absSkinDir, absPath) {
				blockedInvalidAsset = true
				return "none"
			}
		}
		escapedRel := escapeURLPath(relPath)
		return fmt.Sprintf(`url("%s/skins/%s/%s")`, baseURL, url.PathEscape(skinID), escapedRel)
	})

	if blockedExternalURL {
		warnings = append(warnings, "已拦截外部网络链接或危险协议 url()，仅允许引用皮肤包内本地资源")
	}
	if blockedInvalidAsset {
		warnings = append(warnings, "已忽略不存在或不受支持格式的本地资源 url() 引用")
	}

	return strings.TrimSpace(css), warnings
}

func escapeURLPath(relSlash string) string {
	parts := strings.Split(relSlash, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}
