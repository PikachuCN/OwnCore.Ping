package skin

import "owncore.ping/internal/model"

const (
	// DefaultSkinID is the canonical built-in zero-wallpaper default skin.
	DefaultSkinID = "default"
)

func builtinSkinPackages() []model.SkinPackage {
	clearTuning := model.GlassTuningForPreset("clear")
	balancedTuning := model.GlassTuningForPreset("balanced")
	frostedTuning := model.GlassTuningForPreset("frosted")

	return []model.SkinPackage{
		{
			Builtin: true,
			Manifest: model.SkinManifest{
				SchemaVersion:     1,
				ID:                DefaultSkinID,
				Name:              "原生默认",
				Version:           "1.0.0",
				Author:            "OwnCore.Ping",
				Description:       "默认无壁纸与零样式覆写，保留 OwnCore.Ping 克制的中性色板与清爽高对比度监测体验。",
				PreferredTheme:    "auto",
				PreferredMaterial: model.SurfaceMaterialSolid,
			},
		},
		{
			Builtin: true,
			Manifest: model.SkinManifest{
				SchemaVersion:     1,
				ID:                "aurora-glass",
				Name:              "极光琉璃",
				Version:           "1.0.0",
				Author:            "OwnCore.Ping",
				Description:       "冷色调蓝靛青多层径向极光氛围，配合通透琉璃折射质感，适合全天候大屏监测，清澈克制。",
				PreferredTheme:    "auto",
				PreferredMaterial: model.SurfaceMaterialGlass,
				Dark: model.SkinThemeTokens{
					AccentColor: "#3b82f6",
					BackdropCSS: "radial-gradient(ellipse 68% 58% at 14% 12%, rgba(59, 130, 246, 0.44) 0%, rgba(59, 130, 246, 0) 70%), radial-gradient(ellipse 60% 52% at 86% 18%, rgba(56, 189, 248, 0.34) 0%, rgba(56, 189, 248, 0) 68%), radial-gradient(ellipse 64% 56% at 52% 90%, rgba(99, 102, 241, 0.38) 0%, rgba(99, 102, 241, 0) 72%), radial-gradient(ellipse 46% 42% at 88% 82%, rgba(20, 184, 166, 0.24) 0%, rgba(20, 184, 166, 0) 70%), linear-gradient(155deg, #070b16 0%, #0b1122 52%, #090d1a 100%)",
					Glass:       &clearTuning,
				},
				Light: model.SkinThemeTokens{
					AccentColor: "#2563eb",
					BackdropCSS: "radial-gradient(ellipse 68% 58% at 14% 12%, rgba(96, 165, 250, 0.46) 0%, rgba(96, 165, 250, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 16%, rgba(125, 211, 252, 0.44) 0%, rgba(125, 211, 252, 0) 68%), radial-gradient(ellipse 62% 54% at 54% 90%, rgba(165, 180, 252, 0.42) 0%, rgba(165, 180, 252, 0) 72%), radial-gradient(ellipse 46% 42% at 16% 84%, rgba(153, 246, 228, 0.32) 0%, rgba(153, 246, 228, 0) 70%), linear-gradient(160deg, #eef4ff 0%, #e6f0ff 50%, #edf4fb 100%)",
					Glass:       &clearTuning,
				},
			},
		},
		{
			Builtin: true,
			Manifest: model.SkinManifest{
				SchemaVersion:     1,
				ID:                "amber-mist",
				Name:              "琥珀暖雾",
				Version:           "1.0.0",
				Author:            "OwnCore.Ping",
				Description:       "深色暖琥珀红铜暮光与浅色象牙杏雾双主题氛围，柔和护眼，长时间阅读拓扑与报表依然舒适。",
				PreferredTheme:    "auto",
				PreferredMaterial: model.SurfaceMaterialGlass,
				Dark: model.SkinThemeTokens{
					AccentColor: "#f59e0b",
					BackdropCSS: "radial-gradient(ellipse 66% 56% at 16% 14%, rgba(245, 158, 11, 0.36) 0%, rgba(245, 158, 11, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 20%, rgba(249, 115, 22, 0.28) 0%, rgba(249, 115, 22, 0) 68%), radial-gradient(ellipse 62% 54% at 54% 88%, rgba(225, 29, 72, 0.22) 0%, rgba(225, 29, 72, 0) 72%), radial-gradient(ellipse 44% 40% at 14% 84%, rgba(217, 119, 6, 0.22) 0%, rgba(217, 119, 6, 0) 70%), linear-gradient(160deg, #120d0a 0%, #19120d 50%, #110c0b 100%)",
					Glass:       &balancedTuning,
				},
				Light: model.SkinThemeTokens{
					AccentColor: "#d97706",
					BackdropCSS: "radial-gradient(ellipse 66% 56% at 16% 12%, rgba(251, 191, 36, 0.38) 0%, rgba(251, 191, 36, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 18%, rgba(253, 186, 116, 0.42) 0%, rgba(253, 186, 116, 0) 68%), radial-gradient(ellipse 60% 54% at 50% 90%, rgba(253, 164, 175, 0.30) 0%, rgba(253, 164, 175, 0) 72%), linear-gradient(160deg, #fdf8f1 0%, #faf1e4 52%, #f8f2ec 100%)",
					Glass:       &balancedTuning,
				},
			},
		},
		{
			Builtin: true,
			Manifest: model.SkinManifest{
				SchemaVersion:     1,
				ID:                "emerald-depth",
				Name:              "翡翠深海",
				Version:           "1.0.0",
				Author:            "OwnCore.Ping",
				Description:       "深海青翠与玉雾薄荷渐变光场，搭配柔雾沉浸磨砂卡片，让运维指标与延迟曲线沉静聚焦。",
				PreferredTheme:    "auto",
				PreferredMaterial: model.SurfaceMaterialGlass,
				Dark: model.SkinThemeTokens{
					AccentColor: "#10b981",
					BackdropCSS: "radial-gradient(ellipse 66% 56% at 14% 14%, rgba(16, 185, 129, 0.36) 0%, rgba(16, 185, 129, 0) 70%), radial-gradient(ellipse 60% 52% at 86% 18%, rgba(20, 184, 166, 0.30) 0%, rgba(20, 184, 166, 0) 68%), radial-gradient(ellipse 64% 56% at 54% 90%, rgba(14, 165, 233, 0.28) 0%, rgba(14, 165, 233, 0) 72%), linear-gradient(160deg, #061210 0%, #091819 52%, #071115 100%)",
					Glass:       &frostedTuning,
				},
				Light: model.SkinThemeTokens{
					AccentColor: "#059669",
					BackdropCSS: "radial-gradient(ellipse 66% 56% at 14% 12%, rgba(52, 211, 153, 0.36) 0%, rgba(52, 211, 153, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 18%, rgba(45, 212, 191, 0.34) 0%, rgba(45, 212, 191, 0) 68%), radial-gradient(ellipse 60% 54% at 52% 90%, rgba(125, 211, 252, 0.34) 0%, rgba(125, 211, 252, 0) 72%), linear-gradient(160deg, #edfbf5 0%, #e8f8f5 52%, #edf6fa 100%)",
					Glass:       &frostedTuning,
				},
			},
		},
	}
}

func isBuiltinSkinID(id string) bool {
	for _, pkg := range builtinSkinPackages() {
		if pkg.Manifest.ID == id {
			return true
		}
	}
	return false
}
