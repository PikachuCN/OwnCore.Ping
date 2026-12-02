import { useLayoutEffect } from 'react'
import type {
  AppearanceSettings,
  GlassTuning,
  ResolvedAppearanceState,
  SkinPackage,
  SkinSummary,
  SkinThemeTokens,
  SurfaceMaterial,
  ThemeMode,
} from '../types/api'

export type GlassPresetId = 'clear' | 'balanced' | 'frosted'

export const DEFAULT_SKIN_ID = 'default'
export const DEFAULT_SURFACE_MATERIAL: SurfaceMaterial = 'solid'

export const GLASS_PRESETS: Record<
  GlassPresetId,
  {
    id: GlassPresetId
    label: string
    hint: string
    tuning: GlassTuning
  }
> = {
  clear: {
    id: 'clear',
    label: '通透琉璃',
    hint: '更轻的壁纸模糊与高通透液态玻璃，适合简洁壁纸与强氛围表现',
    tuning: {
      preset: 'clear',
      wallpaperBlurPx: 2,
      scrimOpacity: 20,
      glassTransparency: 72,
      fit: 'cover',
    },
  },
  balanced: {
    id: 'balanced',
    label: '均衡护眼',
    hint: '通透质感与文字对比度兼顾，适合日常长时间监控巡检',
    tuning: {
      preset: 'balanced',
      wallpaperBlurPx: 6,
      scrimOpacity: 34,
      glassTransparency: 52,
      fit: 'cover',
    },
  },
  frosted: {
    id: 'frosted',
    label: '柔雾沉浸',
    hint: '柔焦壁纸与高可读性磨砂面板，适合色彩丰富的高清摄影图',
    tuning: {
      preset: 'frosted',
      wallpaperBlurPx: 14,
      scrimOpacity: 50,
      glassTransparency: 32,
      fit: 'cover',
    },
  },
}

export function normalizeSurfaceMaterial(raw?: string | null): SurfaceMaterial {
  const val = (raw ?? '').trim().toLowerCase()
  if (val === 'glass' || val === 'mica' || val === 'solid') {
    return val
  }
  return DEFAULT_SURFACE_MATERIAL
}

export function createDefaultGlassTuning(): GlassTuning {
  return { ...GLASS_PRESETS.balanced.tuning }
}

export function createDefaultAppearanceSettings(): AppearanceSettings {
  return {
    activeSkinId: DEFAULT_SKIN_ID,
    surfaceMaterial: DEFAULT_SURFACE_MATERIAL,
    customWallpaper: {
      shared: '',
      dark: '',
      light: '',
      separateByTheme: false,
    },
    useCustomWallpaper: false,
    glass: createDefaultGlassTuning(),
  }
}

export function normalizeGlassTuning(raw?: GlassTuning | null): GlassTuning {
  if (!raw) return createDefaultGlassTuning()
  const isZero =
    !raw.preset &&
    !raw.wallpaperBlurPx &&
    !raw.scrimOpacity &&
    !raw.glassTransparency &&
    !raw.fit
  if (isZero) return createDefaultGlassTuning()

  const presetRaw = (raw.preset ?? '').trim().toLowerCase()
  const preset =
    presetRaw === 'clear' ||
    presetRaw === 'balanced' ||
    presetRaw === 'frosted' ||
    presetRaw === 'custom'
      ? presetRaw
      : 'custom'

  const blurRaw = Number(raw.wallpaperBlurPx ?? 6)
  const scrimRaw = Number(raw.scrimOpacity ?? 34)
  const transRaw = Number(raw.glassTransparency ?? 52)

  return {
    preset,
    wallpaperBlurPx: Math.max(
      0,
      Math.min(24, Math.round(Number.isFinite(blurRaw) ? blurRaw : 6)),
    ),
    scrimOpacity: Math.max(
      0,
      Math.min(85, Math.round(Number.isFinite(scrimRaw) ? scrimRaw : 34)),
    ),
    glassTransparency: Math.max(
      0,
      Math.min(100, Math.round(Number.isFinite(transRaw) ? transRaw : 52)),
    ),
    fit: raw.fit === 'contain' ? 'contain' : 'cover',
  }
}

export const BUILTIN_SKIN_PACKAGES: SkinPackage[] = [
  {
    builtin: true,
    hasCustomCss: false,
    manifest: {
      schemaVersion: 1,
      id: DEFAULT_SKIN_ID,
      name: '原生默认',
      version: '1.0.0',
      author: 'OwnCore.Ping',
      description:
        '默认无壁纸与零样式覆写，完整保留克制中性色板与高对比监控界面质感。',
      preferredTheme: 'auto',
      preferredMaterial: 'solid',
      dark: {},
      light: {},
    },
  },
  {
    builtin: true,
    hasCustomCss: false,
    manifest: {
      schemaVersion: 1,
      id: 'aurora-glass',
      name: '极光琉璃',
      version: '1.0.0',
      author: 'OwnCore.Ping',
      description:
        '冷色调蓝靛青多层径向极光氛围，配合通透琉璃折射质感，清澈克制。',
      preferredTheme: 'auto',
      preferredMaterial: 'glass',
      dark: {
        accentColor: '#3b82f6',
        backdropCss:
          'radial-gradient(ellipse 68% 58% at 14% 12%, rgba(59, 130, 246, 0.44) 0%, rgba(59, 130, 246, 0) 70%), radial-gradient(ellipse 60% 52% at 86% 18%, rgba(56, 189, 248, 0.34) 0%, rgba(56, 189, 248, 0) 68%), radial-gradient(ellipse 64% 56% at 52% 90%, rgba(99, 102, 241, 0.38) 0%, rgba(99, 102, 241, 0) 72%), radial-gradient(ellipse 46% 42% at 88% 82%, rgba(20, 184, 166, 0.24) 0%, rgba(20, 184, 166, 0) 70%), linear-gradient(155deg, #070b16 0%, #0b1122 52%, #090d1a 100%)',
        glass: { ...GLASS_PRESETS.clear.tuning },
      },
      light: {
        accentColor: '#2563eb',
        backdropCss:
          'radial-gradient(ellipse 68% 58% at 14% 12%, rgba(96, 165, 250, 0.46) 0%, rgba(96, 165, 250, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 16%, rgba(125, 211, 252, 0.44) 0%, rgba(125, 211, 252, 0) 68%), radial-gradient(ellipse 62% 54% at 54% 90%, rgba(165, 180, 252, 0.42) 0%, rgba(165, 180, 252, 0) 72%), radial-gradient(ellipse 46% 42% at 16% 84%, rgba(153, 246, 228, 0.32) 0%, rgba(153, 246, 228, 0) 70%), linear-gradient(160deg, #eef4ff 0%, #e6f0ff 50%, #edf4fb 100%)',
        glass: { ...GLASS_PRESETS.clear.tuning },
      },
    },
  },
  {
    builtin: true,
    hasCustomCss: false,
    manifest: {
      schemaVersion: 1,
      id: 'amber-mist',
      name: '琥珀暖雾',
      version: '1.0.0',
      author: 'OwnCore.Ping',
      description:
        '深色暖琥珀红铜暮光与浅色象牙杏雾双主题氛围，柔和护眼、长时间巡检舒适。',
      preferredTheme: 'auto',
      preferredMaterial: 'glass',
      dark: {
        accentColor: '#f59e0b',
        backdropCss:
          'radial-gradient(ellipse 66% 56% at 16% 14%, rgba(245, 158, 11, 0.36) 0%, rgba(245, 158, 11, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 20%, rgba(249, 115, 22, 0.28) 0%, rgba(249, 115, 22, 0) 68%), radial-gradient(ellipse 62% 54% at 54% 88%, rgba(225, 29, 72, 0.22) 0%, rgba(225, 29, 72, 0) 72%), radial-gradient(ellipse 44% 40% at 14% 84%, rgba(217, 119, 6, 0.22) 0%, rgba(217, 119, 6, 0) 70%), linear-gradient(160deg, #120d0a 0%, #19120d 50%, #110c0b 100%)',
        glass: { ...GLASS_PRESETS.balanced.tuning },
      },
      light: {
        accentColor: '#d97706',
        backdropCss:
          'radial-gradient(ellipse 66% 56% at 16% 12%, rgba(251, 191, 36, 0.38) 0%, rgba(251, 191, 36, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 18%, rgba(253, 186, 116, 0.42) 0%, rgba(253, 186, 116, 0) 68%), radial-gradient(ellipse 60% 54% at 50% 90%, rgba(253, 164, 175, 0.30) 0%, rgba(253, 164, 175, 0) 72%), linear-gradient(160deg, #fdf8f1 0%, #faf1e4 52%, #f8f2ec 100%)',
        glass: { ...GLASS_PRESETS.balanced.tuning },
      },
    },
  },
  {
    builtin: true,
    hasCustomCss: false,
    manifest: {
      schemaVersion: 1,
      id: 'emerald-depth',
      name: '翡翠深海',
      version: '1.0.0',
      author: 'OwnCore.Ping',
      description:
        '深海青翠与玉雾薄荷渐变光场，搭配柔雾沉浸磨砂卡片，沉静专注。',
      preferredTheme: 'auto',
      preferredMaterial: 'glass',
      dark: {
        accentColor: '#10b981',
        backdropCss:
          'radial-gradient(ellipse 66% 56% at 14% 14%, rgba(16, 185, 129, 0.36) 0%, rgba(16, 185, 129, 0) 70%), radial-gradient(ellipse 60% 52% at 86% 18%, rgba(20, 184, 166, 0.30) 0%, rgba(20, 184, 166, 0) 68%), radial-gradient(ellipse 64% 56% at 54% 90%, rgba(14, 165, 233, 0.28) 0%, rgba(14, 165, 233, 0) 72%), linear-gradient(160deg, #061210 0%, #091819 52%, #071115 100%)',
        glass: { ...GLASS_PRESETS.frosted.tuning },
      },
      light: {
        accentColor: '#059669',
        backdropCss:
          'radial-gradient(ellipse 66% 56% at 14% 12%, rgba(52, 211, 153, 0.36) 0%, rgba(52, 211, 153, 0) 70%), radial-gradient(ellipse 58% 50% at 86% 18%, rgba(45, 212, 191, 0.34) 0%, rgba(45, 212, 191, 0) 68%), radial-gradient(ellipse 60% 54% at 52% 90%, rgba(125, 211, 252, 0.34) 0%, rgba(125, 211, 252, 0) 72%), linear-gradient(160deg, #edfbf5 0%, #e8f8f5 52%, #edf6fa 100%)',
        glass: { ...GLASS_PRESETS.frosted.tuning },
      },
    },
  },
]

export function toSkinSummary(pkg: SkinPackage): SkinSummary {
  return {
    id: pkg.manifest.id,
    name: pkg.manifest.name,
    version: pkg.manifest.version,
    author: pkg.manifest.author,
    description: pkg.manifest.description,
    builtin: pkg.builtin,
    preferredTheme: pkg.manifest.preferredTheme,
    preferredMaterial: pkg.manifest.preferredMaterial,
    previewUrl: pkg.previewUrl,
    darkWallpaperUrl: pkg.darkWallpaperUrl,
    lightWallpaperUrl: pkg.lightWallpaperUrl,
    darkBackdropCss: pkg.manifest.dark?.backdropCss,
    lightBackdropCss: pkg.manifest.light?.backdropCss,
    darkAccentColor: pkg.manifest.dark?.accentColor,
    lightAccentColor: pkg.manifest.light?.accentColor,
    hasCustomCss: pkg.hasCustomCss,
    cssWarnings: pkg.cssWarnings,
    installedAt: pkg.installedAt,
  }
}

export function createInitialAppearanceState(
  initialSkinId?: string | null,
  surfaceMaterial: SurfaceMaterial = DEFAULT_SURFACE_MATERIAL,
): ResolvedAppearanceState {
  const targetId = (initialSkinId ?? '').trim().toLowerCase()
  const matched =
    BUILTIN_SKIN_PACKAGES.find((p) => p.manifest.id === targetId) ??
    BUILTIN_SKIN_PACKAGES[0]
  const glass =
    matched.manifest.dark?.glass ??
    matched.manifest.light?.glass ??
    createDefaultGlassTuning()

  return {
    settings: {
      activeSkinId: matched.manifest.id,
      surfaceMaterial: normalizeSurfaceMaterial(surfaceMaterial),
      customWallpaper: {
        shared: '',
        dark: '',
        light: '',
        separateByTheme: false,
      },
      useCustomWallpaper: false,
      glass: { ...glass },
    },
    skins: BUILTIN_SKIN_PACKAGES.map(toSkinSummary),
    activeSkin: matched,
    skinsDir: '',
    wallpapersDir: '',
  }
}

export function normalizeAppearanceState(
  raw?: ResolvedAppearanceState | null,
): ResolvedAppearanceState {
  if (!raw || !raw.settings) {
    return createInitialAppearanceState()
  }
  const activeSkinId = (raw.settings.activeSkinId ?? '').trim() || DEFAULT_SKIN_ID
  const surfaceMaterial = normalizeSurfaceMaterial(raw.settings.surfaceMaterial)
  const fallbackSkin =
    BUILTIN_SKIN_PACKAGES.find((p) => p.manifest.id === activeSkinId) ??
    BUILTIN_SKIN_PACKAGES[0]

  return {
    ...raw,
    settings: {
      activeSkinId,
      surfaceMaterial,
      customWallpaper: {
        shared: raw.settings.customWallpaper?.shared ?? '',
        dark: raw.settings.customWallpaper?.dark ?? '',
        light: raw.settings.customWallpaper?.light ?? '',
        separateByTheme: Boolean(raw.settings.customWallpaper?.separateByTheme),
      },
      useCustomWallpaper: Boolean(raw.settings.useCustomWallpaper),
      glass: normalizeGlassTuning(raw.settings.glass),
    },
    skins:
      raw.skins && raw.skins.length > 0
        ? raw.skins
        : BUILTIN_SKIN_PACKAGES.map(toSkinSummary),
    activeSkin: raw.activeSkin ?? fallbackSkin,
  }
}

export interface EffectiveBackdrop {
  kind: 'image' | 'css' | 'none'
  source: 'custom' | 'skin' | 'none'
  imageUrl?: string
  backdropCss?: string
}

export function resolveEffectiveBackdrop(
  state: ResolvedAppearanceState,
  theme: ThemeMode,
): EffectiveBackdrop {
  const settings = state.settings
  const separate = Boolean(settings.customWallpaper?.separateByTheme)

  if (settings.useCustomWallpaper) {
    const customUrl = separate
      ? theme === 'dark'
        ? state.customWallpaperDarkUrl || state.customWallpaperSharedUrl
        : state.customWallpaperLightUrl || state.customWallpaperSharedUrl
      : state.customWallpaperSharedUrl ||
        (theme === 'dark'
          ? state.customWallpaperDarkUrl
          : state.customWallpaperLightUrl)

    if (customUrl) {
      return {
        kind: 'image',
        source: 'custom',
        imageUrl: customUrl,
      }
    }
  }

  const activeSkin = state.activeSkin
  if (activeSkin && activeSkin.manifest.id !== DEFAULT_SKIN_ID) {
    const skinImg =
      theme === 'dark'
        ? activeSkin.darkWallpaperUrl || activeSkin.lightWallpaperUrl
        : activeSkin.lightWallpaperUrl || activeSkin.darkWallpaperUrl
    if (skinImg) {
      return {
        kind: 'image',
        source: 'skin',
        imageUrl: skinImg,
      }
    }
    const tokens =
      theme === 'dark' ? activeSkin.manifest.dark : activeSkin.manifest.light
    const fallbackTokens =
      theme === 'dark' ? activeSkin.manifest.light : activeSkin.manifest.dark
    const cssBackdrop = tokens?.backdropCss || fallbackTokens?.backdropCss
    if (cssBackdrop) {
      return {
        kind: 'css',
        source: 'skin',
        backdropCss: cssBackdrop,
      }
    }
  }

  return { kind: 'none', source: 'none' }
}

export function getActiveSkinTokens(
  state: ResolvedAppearanceState,
  theme: ThemeMode,
): SkinThemeTokens {
  const pkg = state.activeSkin
  if (!pkg) return {}
  return theme === 'dark'
    ? (pkg.manifest.dark ?? {})
    : (pkg.manifest.light ?? {})
}

function hexToRgba(hex: string, alpha: number): string {
  const clean = hex.trim().replace(/^#/, '')
  if (!/^[0-9a-fA-F]{6}$/.test(clean)) {
    return `rgba(37, 99, 235, ${alpha})`
  }
  const r = parseInt(clean.slice(0, 2), 16)
  const g = parseInt(clean.slice(2, 4), 16)
  const b = parseInt(clean.slice(4, 6), 16)
  return `rgba(${r}, ${g}, ${b}, ${alpha})`
}

function clamp(v: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, v))
}

export function computeGlassCSSVars(
  tuning: GlassTuning,
  theme: ThemeMode,
  surfaceMaterial: SurfaceMaterial,
  tokens: SkinThemeTokens,
): Record<string, string> {
  const norm = normalizeGlassTuning(tuning)
  const t = norm.glassTransparency / 100 // 0 = frosted/opaque, 1 = ultra-translucent
  const isMica = surfaceMaterial === 'mica'
  const micaBoost = isMica ? 0.12 : 0

  const accent =
    tokens.accentColor && /^#[0-9a-fA-F]{6}$/.test(tokens.accentColor)
      ? tokens.accentColor
      : theme === 'dark'
        ? '#3b82f6'
        : '#2563eb'

  const cardBlur = Math.round(isMica ? 12 + (1 - t) * 8 : 16 + (1 - t) * 10)
  const sidebarBlur = Math.round(isMica ? 15 + (1 - t) * 8 : 19 + (1 - t) * 10)
  const topbarBlur = Math.round(
    isMica ? 16 + (1 - t) * 8 : 21 + (1 - t) * 10,
  )
  const modalBlur = Math.round(isMica ? 22 + (1 - t) * 6 : 26 + (1 - t) * 8)
  const saturate = (isMica ? 1.32 + t * 0.16 : 1.48 + t * 0.42).toFixed(2)

  const cardAlpha =
    theme === 'dark'
      ? clamp(0.82 - t * 0.46 + micaBoost, 0.34, 0.92)
      : clamp(0.86 - t * 0.44 + micaBoost, 0.4, 0.94)
  const cardSubtleAlpha =
    theme === 'dark'
      ? clamp(0.74 - t * 0.42 + micaBoost, 0.28, 0.88)
      : clamp(0.78 - t * 0.42 + micaBoost, 0.34, 0.9)
  const sidebarAlpha =
    theme === 'dark'
      ? clamp(0.78 - t * 0.46 + micaBoost, 0.3, 0.9)
      : clamp(0.82 - t * 0.44 + micaBoost, 0.36, 0.92)
  const topbarAlpha =
    theme === 'dark'
      ? clamp(0.8 - t * 0.42 + micaBoost, 0.34, 0.9)
      : clamp(0.84 - t * 0.42 + micaBoost, 0.38, 0.92)
  const modalAlpha =
    theme === 'dark'
      ? clamp(0.88 - t * 0.2 + micaBoost * 0.5, 0.66, 0.95)
      : clamp(0.91 - t * 0.22 + micaBoost * 0.5, 0.68, 0.96)
  const insetAlpha =
    theme === 'dark'
      ? clamp(0.11 - t * 0.04, 0.05, 0.14)
      : clamp(0.74 - t * 0.28 + micaBoost * 0.5, 0.44, 0.88)
  const specularAlpha =
    theme === 'dark'
      ? clamp(0.09 + t * 0.1, 0.08, 0.2)
      : clamp(0.74 + t * 0.2, 0.72, 0.95)

  const vars: Record<string, string> = {
    '--skin-accent': accent,
    '--skin-accent-soft': hexToRgba(accent, theme === 'dark' ? 0.2 : 0.14),
    '--glass-blur-topbar': `${topbarBlur}px`,
    '--glass-blur-titlebar': `${topbarBlur}px`,
    '--glass-blur-sidebar': `${sidebarBlur}px`,
    '--glass-blur-card': `${cardBlur}px`,
    '--glass-blur-modal': `${modalBlur}px`,
    '--glass-saturate': saturate,
    '--glass-alpha-topbar': topbarAlpha.toFixed(3),
    '--glass-alpha-titlebar': topbarAlpha.toFixed(3),
    '--glass-alpha-sidebar': sidebarAlpha.toFixed(3),
    '--glass-alpha-card': cardAlpha.toFixed(3),
    '--glass-alpha-card-subtle': cardSubtleAlpha.toFixed(3),
    '--glass-alpha-modal': modalAlpha.toFixed(3),
    '--glass-alpha-inset': insetAlpha.toFixed(3),
    '--glass-specular-alpha': specularAlpha.toFixed(3),
  }

  if (tokens.cardRadiusPx && tokens.cardRadiusPx >= 8 && tokens.cardRadiusPx <= 24) {
    vars['--skin-card-radius'] = `${tokens.cardRadiusPx}px`
  }

  return vars
}

export const SKIN_STYLE_ELEMENT_ID = 'owncore-skin-custom-css'

/**
 * Synchronously applies data attributes, optical Liquid Glass CSS variables,
 * and backend-sanitized custom skin CSS onto <html> before paint.
 */
export function useAppearanceEffect(
  state: ResolvedAppearanceState,
  theme: ThemeMode,
): EffectiveBackdrop {
  const backdrop = resolveEffectiveBackdrop(state, theme)
  const hasWallpaper = backdrop.kind !== 'none'
  const activeSkinId = state.settings.activeSkinId || DEFAULT_SKIN_ID
  const surfaceMaterial = normalizeSurfaceMaterial(state.settings.surfaceMaterial)
  const tokens = getActiveSkinTokens(state, theme)
  const tuning = normalizeGlassTuning(state.settings.glass)
  const sanitizedCss = state.activeSkin?.sanitizedCss ?? ''

  useLayoutEffect(() => {
    const root = document.documentElement
    root.dataset.windowMaterial = surfaceMaterial
    root.dataset.hasWallpaper = hasWallpaper ? 'true' : 'false'
    root.dataset.skinId = activeSkinId

    const hasCustomRadius = Boolean(
      tokens.cardRadiusPx &&
        tokens.cardRadiusPx >= 8 &&
        tokens.cardRadiusPx <= 24,
    )
    if (hasCustomRadius) {
      root.dataset.skinCustomRadius = 'true'
    } else {
      delete root.dataset.skinCustomRadius
    }

    const vars = computeGlassCSSVars(tuning, theme, surfaceMaterial, tokens)
    for (const [k, v] of Object.entries(vars)) {
      root.style.setProperty(k, v)
    }
    if (!hasCustomRadius) {
      root.style.removeProperty('--skin-card-radius')
    }

    let styleEl = document.getElementById(
      SKIN_STYLE_ELEMENT_ID,
    ) as HTMLStyleElement | null
    if (sanitizedCss.trim()) {
      if (!styleEl) {
        styleEl = document.createElement('style')
        styleEl.id = SKIN_STYLE_ELEMENT_ID
        document.head.appendChild(styleEl)
      }
      if (styleEl.textContent !== sanitizedCss) {
        styleEl.textContent = sanitizedCss
      }
    } else if (styleEl) {
      styleEl.remove()
    }
  }, [
    activeSkinId,
    hasWallpaper,
    sanitizedCss,
    surfaceMaterial,
    theme,
    tokens,
    tuning,
  ])

  return backdrop
}
