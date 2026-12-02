package model

import "strings"

// SurfaceMaterial constants control how cards, top bar, sidebar, and modals render over the backdrop.
const (
	SurfaceMaterialSolid = "solid"
	SurfaceMaterialGlass = "glass"
	SurfaceMaterialMica  = "mica"
)

// WallpaperSlotConfig holds managed filenames for admin-uploaded custom wallpapers.
// By default all slots are empty.
type WallpaperSlotConfig struct {
	Shared          string `json:"shared,omitempty"`
	Dark            string `json:"dark,omitempty"`
	Light           string `json:"light,omitempty"`
	SeparateByTheme bool   `json:"separateByTheme,omitempty"`
}

// GlassTuning controls how Liquid Glass surfaces interact with an active wallpaper or optical skin backdrop.
type GlassTuning struct {
	Preset            string `json:"preset,omitempty"`  // "clear", "balanced", "frosted", "custom"
	WallpaperBlurPx   int    `json:"wallpaperBlurPx"`   // 0..24
	ScrimOpacity      int    `json:"scrimOpacity"`      // 0..85 (%)
	GlassTransparency int    `json:"glassTransparency"` // 0..100 (higher = more translucent glass)
	Fit               string `json:"fit,omitempty"`     // "cover", "contain"
}

// AppearanceSettings persists the site-wide active skin plugin, surface material, optional custom wallpaper,
// and Liquid Glass optical tuning.
type AppearanceSettings struct {
	ActiveSkinID       string              `json:"activeSkinId,omitempty"`    // default "default"
	SurfaceMaterial    string              `json:"surfaceMaterial,omitempty"` // "solid", "glass", "mica" (default "solid")
	CustomWallpaper    WallpaperSlotConfig `json:"customWallpaper,omitempty"`
	UseCustomWallpaper bool                `json:"useCustomWallpaper,omitempty"`
	Glass              GlassTuning         `json:"glass,omitempty"`
}

// SkinThemeTokens defines theme-specific visual tokens for either dark or light mode inside a skin plugin.
type SkinThemeTokens struct {
	AccentColor  string       `json:"accentColor,omitempty"`  // validated #RRGGBB
	Wallpaper    string       `json:"wallpaper,omitempty"`    // relative asset path inside skin dir
	BackdropCSS  string       `json:"backdropCss,omitempty"`  // validated pure CSS gradient/mesh
	CardRadiusPx int          `json:"cardRadiusPx,omitempty"` // optional 8..24
	Glass        *GlassTuning `json:"glass,omitempty"`        // optional preset override
}

// SkinManifest represents the declarative skin.json schema v1 inside a skin plugin package.
type SkinManifest struct {
	SchemaVersion     int             `json:"schemaVersion"`
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Version           string          `json:"version"`
	Author            string          `json:"author,omitempty"`
	Description       string          `json:"description,omitempty"`
	Preview           string          `json:"preview,omitempty"`
	PreferredTheme    string          `json:"preferredTheme,omitempty"`    // "auto", "dark", "light"
	PreferredMaterial string          `json:"preferredMaterial,omitempty"` // "glass", "mica", "solid"
	CustomCSSFile     string          `json:"customCssFile,omitempty"`     // e.g. "theme.css"
	Dark              SkinThemeTokens `json:"dark,omitempty"`
	Light             SkinThemeTokens `json:"light,omitempty"`
}

// SkinSummary is a lightweight catalog item displayed in the Appearance management grid.
type SkinSummary struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Version           string   `json:"version"`
	Author            string   `json:"author,omitempty"`
	Description       string   `json:"description,omitempty"`
	Builtin           bool     `json:"builtin"`
	PreferredTheme    string   `json:"preferredTheme,omitempty"`
	PreferredMaterial string   `json:"preferredMaterial,omitempty"`
	PreviewURL        string   `json:"previewUrl,omitempty"`
	DarkWallpaperURL  string   `json:"darkWallpaperUrl,omitempty"`
	LightWallpaperURL string   `json:"lightWallpaperUrl,omitempty"`
	DarkBackdropCSS   string   `json:"darkBackdropCss,omitempty"`
	LightBackdropCSS  string   `json:"lightBackdropCss,omitempty"`
	DarkAccentColor   string   `json:"darkAccentColor,omitempty"`
	LightAccentColor  string   `json:"lightAccentColor,omitempty"`
	HasCustomCSS      bool     `json:"hasCustomCss"`
	CSSWarnings       []string `json:"cssWarnings,omitempty"`
	InstalledAt       string   `json:"installedAt,omitempty"`
}

// SkinPackage contains the fully resolved active skin manifest, asset URLs, and backend-sanitized CSS.
type SkinPackage struct {
	Manifest          SkinManifest `json:"manifest"`
	Builtin           bool         `json:"builtin"`
	DirPath           string       `json:"dirPath,omitempty"`
	PreviewURL        string       `json:"previewUrl,omitempty"`
	DarkWallpaperURL  string       `json:"darkWallpaperUrl,omitempty"`
	LightWallpaperURL string       `json:"lightWallpaperUrl,omitempty"`
	HasCustomCSS      bool         `json:"hasCustomCss"`
	SanitizedCSS      string       `json:"sanitizedCss,omitempty"`
	CSSWarnings       []string     `json:"cssWarnings,omitempty"`
	InstalledAt       string       `json:"installedAt,omitempty"`
}

// SkinExportRequest captures admin-provided metadata when exporting the current appearance as a .zip skin pack.
type SkinExportRequest struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Author      string `json:"author,omitempty"`
	Description string `json:"description,omitempty"`
}

// ResolvedAppearanceState is the complete appearance payload returned by public bootstrap and admin APIs.
// Server-local filesystem paths (SkinsDir, WallpapersDir, ActiveSkin.DirPath) are stripped for public callers and SSE.
type ResolvedAppearanceState struct {
	Settings                 AppearanceSettings `json:"settings"`
	Skins                    []SkinSummary      `json:"skins"`
	ActiveSkin               *SkinPackage       `json:"activeSkin,omitempty"`
	CustomWallpaperSharedURL string             `json:"customWallpaperSharedUrl,omitempty"`
	CustomWallpaperDarkURL   string             `json:"customWallpaperDarkUrl,omitempty"`
	CustomWallpaperLightURL  string             `json:"customWallpaperLightUrl,omitempty"`
	SkinsDir                 string             `json:"skinsDir,omitempty"`
	WallpapersDir            string             `json:"wallpapersDir,omitempty"`
}

// NormalizeSurfaceMaterial returns a canonical surface material constant, defaulting to "solid".
func NormalizeSurfaceMaterial(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SurfaceMaterialGlass:
		return SurfaceMaterialGlass
	case SurfaceMaterialMica:
		return SurfaceMaterialMica
	default:
		return SurfaceMaterialSolid
	}
}

// GlassTuningForPreset returns the canonical optical tuning values for a named preset.
func GlassTuningForPreset(preset string) GlassTuning {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "clear":
		return GlassTuning{
			Preset:            "clear",
			WallpaperBlurPx:   2,
			ScrimOpacity:      20,
			GlassTransparency: 72,
			Fit:               "cover",
		}
	case "frosted":
		return GlassTuning{
			Preset:            "frosted",
			WallpaperBlurPx:   14,
			ScrimOpacity:      50,
			GlassTransparency: 32,
			Fit:               "cover",
		}
	default:
		return GlassTuning{
			Preset:            "balanced",
			WallpaperBlurPx:   6,
			ScrimOpacity:      34,
			GlassTransparency: 52,
			Fit:               "cover",
		}
	}
}

// DefaultGlassTuning returns the balanced eye-comfort default tuning used when a wallpaper or optical skin is active.
func DefaultGlassTuning() GlassTuning {
	return GlassTuningForPreset("balanced")
}

// DefaultAppearanceSettings returns the clean out-of-the-box appearance state:
// built-in default skin, solid surface material, and no custom wallpaper.
func DefaultAppearanceSettings() AppearanceSettings {
	return AppearanceSettings{
		ActiveSkinID:       "default",
		SurfaceMaterial:    SurfaceMaterialSolid,
		CustomWallpaper:    WallpaperSlotConfig{},
		UseCustomWallpaper: false,
		Glass:              DefaultGlassTuning(),
	}
}

// NormalizeGlassTuning clamps and sanitizes optical tuning parameters in place.
func NormalizeGlassTuning(g *GlassTuning) {
	if g == nil {
		return
	}
	isZero := g.Preset == "" && g.WallpaperBlurPx == 0 && g.ScrimOpacity == 0 && g.GlassTransparency == 0 && g.Fit == ""
	if isZero {
		*g = DefaultGlassTuning()
		return
	}

	preset := strings.ToLower(strings.TrimSpace(g.Preset))
	switch preset {
	case "clear", "balanced", "frosted", "custom":
		g.Preset = preset
	default:
		g.Preset = "custom"
	}

	if g.WallpaperBlurPx < 0 {
		g.WallpaperBlurPx = 0
	} else if g.WallpaperBlurPx > 24 {
		g.WallpaperBlurPx = 24
	}

	if g.ScrimOpacity < 0 {
		g.ScrimOpacity = 0
	} else if g.ScrimOpacity > 85 {
		g.ScrimOpacity = 85
	}

	if g.GlassTransparency < 0 {
		g.GlassTransparency = 0
	} else if g.GlassTransparency > 100 {
		g.GlassTransparency = 100
	}

	fit := strings.ToLower(strings.TrimSpace(g.Fit))
	if fit != "contain" {
		fit = "cover"
	}
	g.Fit = fit
}

// NormalizeAppearanceSettings validates and normalizes persisted appearance settings in place.
func NormalizeAppearanceSettings(a *AppearanceSettings) {
	if a == nil {
		return
	}
	a.ActiveSkinID = strings.TrimSpace(a.ActiveSkinID)
	if a.ActiveSkinID == "" {
		a.ActiveSkinID = "default"
	}
	a.SurfaceMaterial = NormalizeSurfaceMaterial(a.SurfaceMaterial)
	a.CustomWallpaper.Shared = strings.TrimSpace(a.CustomWallpaper.Shared)
	a.CustomWallpaper.Dark = strings.TrimSpace(a.CustomWallpaper.Dark)
	a.CustomWallpaper.Light = strings.TrimSpace(a.CustomWallpaper.Light)

	hasAnyCustom := a.CustomWallpaper.Shared != "" || a.CustomWallpaper.Dark != "" || a.CustomWallpaper.Light != ""
	if !hasAnyCustom {
		a.UseCustomWallpaper = false
	}
	NormalizeGlassTuning(&a.Glass)
}
