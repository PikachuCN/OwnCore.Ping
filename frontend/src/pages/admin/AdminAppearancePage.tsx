import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ChangeEvent,
  type DragEvent,
} from 'react'
import {
  AlertTriangle,
  Check,
  Download,
  FileCode2,
  Image as ImageIcon,
  Layers,
  Moon,
  Palette,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Sliders,
  Sparkles,
  Sun,
  Trash2,
  Upload,
} from 'lucide-react'
import { api } from '../../api/client'
import {
  Badge,
  Button,
  FieldInput,
  PageHeader,
  SectionHeader,
  SegmentedControl,
  SurfaceCard,
  ToggleSwitch,
  cn,
} from '../../components/ui'
import type {
  GlassTuning,
  ResolvedAppearanceState,
  SkinSummary,
  SurfaceMaterial,
  ThemeMode,
} from '../../types/api'
import {
  DEFAULT_SKIN_ID,
  GLASS_PRESETS,
  normalizeGlassTuning,
  normalizeSurfaceMaterial,
  resolveEffectiveBackdrop,
  type GlassPresetId,
} from '../../utils/appearance'
import { extractErrorMessage } from '../../utils/format'

interface AdminAppearancePageProps {
  appearanceState: ResolvedAppearanceState
  theme: ThemeMode
  onToggleTheme: () => void
  onAppearanceChange: (next: ResolvedAppearanceState) => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

const MATERIAL_OPTIONS: Array<{
  value: SurfaceMaterial
  label: string
  hint: string
}> = [
  {
    value: 'glass',
    label: '液态玻璃',
    hint: '高通透实时折射与镜面高光，适合壁纸与光学皮肤',
  },
  {
    value: 'mica',
    label: '云母 Mica',
    hint: '柔和雾面低饱和透视，文字对比度更高',
  },
  {
    value: 'solid',
    label: '纯色',
    hint: '经典中性实色表面，与默认设计 1:1 一致',
  },
]

export function AdminAppearancePage({
  appearanceState,
  theme,
  onToggleTheme,
  onAppearanceChange,
  onNotify,
}: AdminAppearancePageProps) {
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const [exportExpanded, setExportExpanded] = useState(false)
  const [exportName, setExportName] = useState('')
  const [exportAuthor, setExportAuthor] = useState('')
  const [exportVersion, setExportVersion] = useState('1.0.0')
  const [exportDesc, setExportDesc] = useState('')
  const [exporting, setExporting] = useState(false)

  const pendingSlotRef = useRef<'shared' | 'dark' | 'light'>('shared')
  const wallpaperInputRef = useRef<HTMLInputElement | null>(null)
  const zipInputRef = useRef<HTMLInputElement | null>(null)
  const glassDebounceRef = useRef<number | null>(null)
  const latestStateRef = useRef(appearanceState)
  latestStateRef.current = appearanceState

  // Hydrate full admin appearance payload (including server paths & latest skin catalog)
  useEffect(() => {
    let cancelled = false
    api
      .getAdminAppearance()
      .then((res) => {
        if (!cancelled) onAppearanceChange(res)
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载外观配置失败', extractErrorMessage(err))
        }
      })
    return () => {
      cancelled = true
      if (glassDebounceRef.current !== null) {
        window.clearTimeout(glassDebounceRef.current)
        glassDebounceRef.current = null
      }
    }
  }, [onAppearanceChange, onNotify])

  const busy = busyAction !== null

  const settings = appearanceState.settings
  const surfaceMaterial = normalizeSurfaceMaterial(settings.surfaceMaterial)
  const separateByTheme = Boolean(settings.customWallpaper?.separateByTheme)
  const useCustomWallpaper = Boolean(settings.useCustomWallpaper)
  const activeSkinId = settings.activeSkinId || DEFAULT_SKIN_ID
  const activeSkin = appearanceState.activeSkin
  const tuning = normalizeGlassTuning(settings.glass)
  const backdrop = resolveEffectiveBackdrop(appearanceState, theme)
  const skins = appearanceState.skins ?? []

  const isCustomized =
    activeSkinId !== DEFAULT_SKIN_ID ||
    useCustomWallpaper ||
    surfaceMaterial !== 'solid'

  const activePresetValue: GlassPresetId | 'custom' =
    tuning.preset === 'clear' ||
    tuning.preset === 'balanced' ||
    tuning.preset === 'frosted'
      ? tuning.preset
      : 'custom'

  const presetLabel =
    activePresetValue === 'custom'
      ? '自定义调参'
      : GLASS_PRESETS[activePresetValue].label

  const backdropSourceLabel =
    backdrop.source === 'custom'
      ? separateByTheme
        ? '自定义壁纸（深浅独立）'
        : '自定义壁纸（通用）'
      : backdrop.source === 'skin'
        ? backdrop.kind === 'image'
          ? '皮肤内置图片背景'
          : '皮肤内置光学光场'
        : '原生默认无壁纸'

  const commitGlassTuning = useCallback(
    async (nextTuning: GlassTuning) => {
      try {
        const res = await api.updateGlassTuning(nextTuning)
        onAppearanceChange(res)
      } catch (err) {
        onNotify('error', '保存液态玻璃参数失败', extractErrorMessage(err))
      }
    },
    [onAppearanceChange, onNotify],
  )

  const handleGlassChange = useCallback(
    (nextTuning: GlassTuning, commitImmediately = false) => {
      // Immediate optimistic local update for 60fps zero-lag optical refraction preview
      const cur = latestStateRef.current
      onAppearanceChange({
        ...cur,
        settings: {
          ...cur.settings,
          glass: nextTuning,
        },
      })

      if (glassDebounceRef.current !== null) {
        window.clearTimeout(glassDebounceRef.current)
        glassDebounceRef.current = null
      }

      if (commitImmediately) {
        void commitGlassTuning(nextTuning)
      } else {
        glassDebounceRef.current = window.setTimeout(() => {
          glassDebounceRef.current = null
          void commitGlassTuning(nextTuning)
        }, 280)
      }
    },
    [commitGlassTuning, onAppearanceChange],
  )

  const handleMaterialChange = async (next: SurfaceMaterial) => {
    if (next === surfaceMaterial) return
    setBusyAction('material')
    try {
      const res = await api.updateSurfaceMaterial(next)
      onAppearanceChange(res)
      const label =
        next === 'glass'
          ? '液态玻璃'
          : next === 'mica'
            ? '云母 Mica'
            : '纯色'
      onNotify('success', `表面材质已切换为「${label}」`)
    } catch (err) {
      onNotify('error', '切换表面材质失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleSelectSkin = async (skinId: string, clearCustomWallpaper = true) => {
    setBusyAction(`skin:${skinId}`)
    try {
      const res = await api.selectSkin(skinId, clearCustomWallpaper)
      onAppearanceChange(res)
      const matched = res.skins?.find((s) => s.id === skinId)
      onNotify(
        'success',
        `已启用皮肤「${matched?.name ?? skinId}」`,
        '配置已持久化并实时同步至全站',
      )
    } catch (err) {
      onNotify('error', '切换皮肤失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleResetToDefault = async () => {
    setBusyAction('reset')
    try {
      if (useCustomWallpaper) {
        await api.clearWallpaper('all')
      }
      await api.selectSkin(DEFAULT_SKIN_ID, true)
      const res = await api.updateSurfaceMaterial('solid')
      onAppearanceChange(res)
      onNotify('info', '已恢复原生默认外观', '当前使用原生默认皮肤与纯色表面')
    } catch (err) {
      onNotify('error', '恢复默认外观失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const uploadWallpaperFile = async (
    slot: 'shared' | 'dark' | 'light',
    file: File,
  ) => {
    setBusyAction(`wp:${slot}`)
    try {
      const res = await api.uploadWallpaper(slot, file)
      onAppearanceChange(res)
      const slotName =
        slot === 'dark' ? '深色主题' : slot === 'light' ? '浅色主题' : '通用'
      onNotify(
        'success',
        `已更新${slotName}自定义壁纸`,
        '已自动托管至主控中心并推送全站生效',
      )
    } catch (err) {
      onNotify('error', '上传壁纸失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const triggerWallpaperPick = (slot: 'shared' | 'dark' | 'light') => {
    if (busy) return
    pendingSlotRef.current = slot
    wallpaperInputRef.current?.click()
  }

  const handleWallpaperInputChange = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (file) {
      void uploadWallpaperFile(pendingSlotRef.current, file)
    }
  }

  const handleClearWallpaper = async (
    slot: 'all' | 'shared' | 'dark' | 'light',
  ) => {
    setBusyAction(`clear:${slot}`)
    try {
      const res = await api.clearWallpaper(slot)
      onAppearanceChange(res)
      onNotify(
        'info',
        slot === 'all' ? '已清除全部自定义壁纸' : '已清除对应槽位壁纸',
      )
    } catch (err) {
      onNotify('error', '清除壁纸失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleToggleSeparate = async (separate: boolean) => {
    setBusyAction('separate')
    try {
      const res = await api.setSeparateThemeWallpapers(separate)
      onAppearanceChange(res)
    } catch (err) {
      onNotify('error', '切换壁纸分槽模式失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleReloadSkins = async () => {
    setBusyAction('reload')
    try {
      const res = await api.reloadSkins()
      onAppearanceChange(res)
      onNotify(
        'success',
        `皮肤目录热重载完成，共加载 ${res.skins?.length ?? 0} 套皮肤`,
      )
    } catch (err) {
      onNotify('error', '热重载皮肤目录失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleCreateSample = async () => {
    setBusyAction('sample')
    try {
      const res = await api.createSampleSkinTemplate()
      onAppearanceChange(res)
      onNotify(
        'success',
        '已生成示例皮肤插件模板',
        '可在插件目录编辑 skin.json 与 theme.css 后点击热重载',
      )
    } catch (err) {
      onNotify('error', '生成示例模板失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleZipInputChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setBusyAction('import')
    try {
      const res = await api.importSkinZip(file)
      onAppearanceChange(res)
      onNotify(
        'success',
        `已导入并启用皮肤「${res.activeSkin?.manifest.name ?? file.name}」`,
      )
    } catch (err) {
      onNotify('error', '导入 .zip 皮肤包失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleDeleteSkin = async (skinId: string) => {
    setBusyAction(`del:${skinId}`)
    try {
      const res = await api.deleteSkin(skinId)
      onAppearanceChange(res)
      onNotify('info', `已卸载外部皮肤「${skinId}」`)
    } catch (err) {
      onNotify('error', '卸载皮肤失败', extractErrorMessage(err))
    } finally {
      setBusyAction(null)
    }
  }

  const handleExportSubmit = async () => {
    const trimmedName = exportName.trim()
    if (!trimmedName) {
      onNotify('warning', '请先填写导出的皮肤名称')
      return
    }
    setExporting(true)
    try {
      const { filename } = await api.exportCurrentAsSkin({
        name: trimmedName,
        author: exportAuthor.trim() || undefined,
        version: exportVersion.trim() || undefined,
        description: exportDesc.trim() || undefined,
      })
      setExportExpanded(false)
      setExportName('')
      setExportDesc('')
      onNotify('success', `皮肤包已导出：${filename}`)
    } catch (err) {
      onNotify('error', '导出皮肤包失败', extractErrorMessage(err))
    } finally {
      setExporting(false)
    }
  }

  const applyPreset = (presetId: GlassPresetId) => {
    const base = GLASS_PRESETS[presetId].tuning
    handleGlassChange({ ...base, fit: tuning.fit }, true)
  }

  const updateSlider = (patch: Partial<GlassTuning>) => {
    handleGlassChange(
      {
        ...tuning,
        ...patch,
        preset: 'custom',
      },
      false,
    )
  }

  const accentColor =
    (theme === 'dark'
      ? activeSkin?.manifest.dark?.accentColor
      : activeSkin?.manifest.light?.accentColor) || '#3b82f6'

  return (
    <div className="page-enter space-y-4 pb-6">
      {/* Hidden native browser pickers */}
      <input
        ref={wallpaperInputRef}
        type="file"
        accept="image/png,image/jpeg,image/webp,image/avif,image/gif"
        className="hidden"
        onChange={handleWallpaperInputChange}
      />
      <input
        ref={zipInputRef}
        type="file"
        accept=".zip,application/zip,application/x-zip-compressed"
        className="hidden"
        onChange={(e) => void handleZipInputChange(e)}
      />

      <PageHeader
        step="06"
        title="外观与皮肤管理"
        description="统一配置全站背景墙纸、液态玻璃光学折射与声明式皮肤插件包；所有修改即时持久化并同步至全部在线页面"
        actions={
          <>
            <Button variant="secondary" size="sm" onClick={onToggleTheme}>
              {theme === 'dark' ? (
                <>
                  <Sun className="h-3.5 w-3.5 text-amber-400" />
                  <span>切换浅色预览</span>
                </>
              ) : (
                <>
                  <Moon className="h-3.5 w-3.5 text-zinc-600" />
                  <span>切换深色预览</span>
                </>
              )}
            </Button>
            {isCustomized && (
              <Button
                variant="secondary"
                size="sm"
                loading={busyAction === 'reset'}
                disabled={busy}
                onClick={() => void handleResetToDefault()}
              >
                {busyAction !== 'reset' && (
                  <RotateCcw className="h-3.5 w-3.5" />
                )}
                <span>恢复默认外观</span>
              </Button>
            )}
          </>
        }
      />

      {/* Top Live Summary & Surface Material Bar */}
      <SurfaceCard padding="md">
        <div className="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          {/* Live Miniature Preview + Active Summary */}
          <div className="flex min-w-0 items-center gap-3.5">
            <div className="relative h-16 w-28 shrink-0 overflow-hidden rounded-xl border border-zinc-200/85 dark:border-white/[0.1]">
              {backdrop.kind === 'image' && backdrop.imageUrl ? (
                <img
                  src={backdrop.imageUrl}
                  alt="当前背景预览"
                  className="h-full w-full object-cover"
                  style={{
                    filter:
                      tuning.wallpaperBlurPx > 0
                        ? `blur(${Math.min(6, Math.round(tuning.wallpaperBlurPx / 3))}px)`
                        : undefined,
                    transform:
                      tuning.wallpaperBlurPx > 0 ? 'scale(1.08)' : undefined,
                  }}
                />
              ) : backdrop.kind === 'css' && backdrop.backdropCss ? (
                <div
                  className="h-full w-full"
                  style={{ background: backdrop.backdropCss }}
                />
              ) : (
                <div
                  className={cn(
                    'flex h-full w-full items-center justify-center',
                    theme === 'dark'
                      ? 'bg-gradient-to-br from-zinc-900 via-[#141418] to-zinc-950 text-zinc-500'
                      : 'bg-gradient-to-br from-zinc-100 via-white to-zinc-200/80 text-zinc-400',
                  )}
                >
                  <Palette className="h-5 w-5 opacity-60" strokeWidth={1.6} />
                </div>
              )}

              {/* Simulated glass card overlay */}
              <div className="pointer-events-none absolute inset-x-2 bottom-1.5 flex h-5 items-center justify-between rounded-md border border-white/50 bg-white/60 px-2 backdrop-blur-[5px] dark:border-white/20 dark:bg-zinc-950/60">
                <span className="h-1.5 w-9 rounded-full bg-zinc-700/50 dark:bg-white/40" />
                <span
                  className="h-2 w-2 rounded-full"
                  style={{ backgroundColor: accentColor }}
                />
              </div>
            </div>

            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="truncate text-[14.5px] font-semibold tracking-[-0.015em] text-zinc-950 dark:text-zinc-50">
                  {activeSkin?.manifest.name ?? '原生默认'}
                </span>
                <span className="num-tabular rounded border border-zinc-200/80 bg-zinc-100/85 px-1.5 py-0.5 font-mono-code text-[10px] text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400">
                  v{activeSkin?.manifest.version || '1.0.0'}
                </span>
                <Badge tone="emerald" dot size="xs">
                  全站实时同步
                </Badge>
                {useCustomWallpaper && (
                  <Badge tone="accent" size="xs">
                    自定义壁纸生效中
                  </Badge>
                )}
              </div>
              <p className="mt-1 truncate text-[12px] text-zinc-500 dark:text-zinc-400">
                背景来源：{backdropSourceLabel} · 光学调参：{presetLabel}
              </p>
            </div>
          </div>

          {/* Surface Material Selector */}
          <div className="flex shrink-0 flex-col gap-1.5 sm:flex-row sm:items-center lg:flex-col lg:items-end xl:flex-row xl:items-center">
            <span className="text-[12px] font-medium text-zinc-600 dark:text-zinc-300">
              表面材质
            </span>
            <SegmentedControl<SurfaceMaterial>
              size="sm"
              value={surfaceMaterial}
              onChange={(val) => void handleMaterialChange(val)}
              options={MATERIAL_OPTIONS}
            />
          </div>
        </div>
      </SurfaceCard>

      {/* Main Two-Column Controls: Custom Wallpaper + Liquid Glass Optical Tuning */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {/* Left Card: Custom Wallpaper */}
        <SurfaceCard padding="md" className="flex flex-col gap-3.5">
          <SectionHeader
            icon={<ImageIcon className="h-3.5 w-3.5" />}
            title="自定义背景墙纸"
            subtitle="支持 PNG / JPG / WebP / AVIF / GIF，上限 25 MB，自动托管至主控中心"
            right={
              useCustomWallpaper ? (
                <Button
                  variant="ghost"
                  size="xs"
                  disabled={busy}
                  onClick={() => void handleClearWallpaper('all')}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  <span>全部清除</span>
                </Button>
              ) : undefined
            }
          />

          <ToggleSwitch
            checked={separateByTheme}
            onChange={(checked) => void handleToggleSeparate(checked)}
            disabled={busy}
            label="深色 / 浅色主题分别设置壁纸"
            description="关闭时深浅主题共用一张壁纸，自动按当前主题调整护眼蒙版"
            className="rounded-xl border border-zinc-200/80 bg-zinc-100/60 px-3 py-2.5 dark:border-white/[0.07] dark:bg-white/[0.03]"
          />

          {!separateByTheme ? (
            <WallpaperSlotBox
              label="通用壁纸（深浅主题共用）"
              imageUrl={
                useCustomWallpaper
                  ? appearanceState.customWallpaperSharedUrl
                  : undefined
              }
              busy={busy}
              uploading={busyAction === 'wp:shared'}
              onPick={() => triggerWallpaperPick('shared')}
              onDropFile={(file) => void uploadWallpaperFile('shared', file)}
              onClear={() => void handleClearWallpaper('shared')}
            />
          ) : (
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <WallpaperSlotBox
                compact
                label="深色主题壁纸"
                imageUrl={
                  useCustomWallpaper
                    ? appearanceState.customWallpaperDarkUrl
                    : undefined
                }
                busy={busy}
                uploading={busyAction === 'wp:dark'}
                onPick={() => triggerWallpaperPick('dark')}
                onDropFile={(file) => void uploadWallpaperFile('dark', file)}
                onClear={() => void handleClearWallpaper('dark')}
              />
              <WallpaperSlotBox
                compact
                label="浅色主题壁纸"
                imageUrl={
                  useCustomWallpaper
                    ? appearanceState.customWallpaperLightUrl
                    : undefined
                }
                busy={busy}
                uploading={busyAction === 'wp:light'}
                onPick={() => triggerWallpaperPick('light')}
                onDropFile={(file) => void uploadWallpaperFile('light', file)}
                onClear={() => void handleClearWallpaper('light')}
              />
            </div>
          )}

          {/* Contextual revert banner when overriding a non-default skin */}
          {useCustomWallpaper && activeSkinId !== DEFAULT_SKIN_ID && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-blue-500/25 bg-blue-500/[0.08] px-3 py-2 text-[11.5px] text-blue-700 dark:border-blue-400/25 dark:bg-blue-500/[0.12] dark:text-blue-200">
              <span className="min-w-0 truncate">
                当前自定义壁纸已覆盖「{activeSkin?.manifest.name ?? activeSkinId}」内置背景
              </span>
              <button
                type="button"
                disabled={busy}
                onClick={() => void handleSelectSkin(activeSkinId, true)}
                className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md border border-blue-500/30 bg-white/80 px-2 py-0.5 text-[11px] font-medium text-blue-700 transition hover:bg-white disabled:opacity-50 dark:border-blue-400/30 dark:bg-blue-500/20 dark:text-blue-200 dark:hover:bg-blue-500/30"
              >
                <RotateCcw className="h-3 w-3" />
                <span>还原皮肤背景</span>
              </button>
            </div>
          )}
        </SurfaceCard>

        {/* Right Card: Liquid Glass Optical Tuning */}
        <SurfaceCard padding="md" className="flex flex-col gap-3.5">
          <SectionHeader
            icon={<Sliders className="h-3.5 w-3.5" />}
            title="液态玻璃光学调节"
            subtitle="实时调节背景模糊、护眼遮罩与玻璃通透度，拖动即刻生效并自动保存"
            right={
              activePresetValue === 'custom' ? (
                <Badge tone="accent" size="xs">
                  自定义调参
                </Badge>
              ) : (
                <Badge tone="neutral" size="xs">
                  {GLASS_PRESETS[activePresetValue].label}
                </Badge>
              )
            }
          />

          {/* 3 Optical Preset Buttons */}
          <div className="grid grid-cols-3 gap-2">
            {(['clear', 'balanced', 'frosted'] as GlassPresetId[]).map((pid) => {
              const meta = GLASS_PRESETS[pid]
              const active = activePresetValue === pid
              return (
                <button
                  key={pid}
                  type="button"
                  title={meta.hint}
                  onClick={() => applyPreset(pid)}
                  className={cn(
                    'flex cursor-pointer flex-col items-center justify-center rounded-xl border px-2.5 py-2.5 text-center transition active:scale-[0.98]',
                    active
                      ? 'border-blue-500/50 bg-blue-500/12 text-blue-700 dark:border-blue-400/45 dark:bg-blue-500/18 dark:text-blue-200'
                      : 'border-zinc-200/85 bg-zinc-100/60 text-zinc-700 hover:border-zinc-300 hover:bg-white/80 dark:border-white/[0.08] dark:bg-white/[0.03] dark:text-zinc-300 dark:hover:bg-white/[0.07]',
                  )}
                >
                  <span className="text-[12.5px] font-semibold">
                    {meta.label}
                  </span>
                  <span className="mt-0.5 text-[10.5px] opacity-75">
                    {pid === 'clear'
                      ? '高透折射'
                      : pid === 'balanced'
                        ? '默认均衡'
                        : '柔焦清晰'}
                  </span>
                </button>
              )
            })}
          </div>

          {/* 3 Sliders + Fit Selector */}
          <div className="space-y-3 rounded-xl border border-zinc-200/80 bg-zinc-100/55 p-3.5 dark:border-white/[0.07] dark:bg-white/[0.03]">
            <RangeRow
              label="壁纸模糊"
              valueText={`${tuning.wallpaperBlurPx} px`}
              value={tuning.wallpaperBlurPx}
              min={0}
              max={24}
              step={1}
              onChange={(v) => updateSlider({ wallpaperBlurPx: v })}
            />

            <RangeRow
              label="护眼遮罩强度"
              valueText={`${tuning.scrimOpacity}%`}
              value={tuning.scrimOpacity}
              min={0}
              max={85}
              step={1}
              onChange={(v) => updateSlider({ scrimOpacity: v })}
            />

            <RangeRow
              label="玻璃通透度"
              valueText={`${tuning.glassTransparency}%`}
              value={tuning.glassTransparency}
              min={0}
              max={100}
              step={1}
              onChange={(v) => updateSlider({ glassTransparency: v })}
            />

            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-zinc-200/70 pt-2.5 dark:border-white/[0.06]">
              <span className="text-[12px] font-medium text-zinc-700 dark:text-zinc-300">
                画面填充方式
              </span>
              <SegmentedControl<'cover' | 'contain'>
                size="xs"
                value={tuning.fit === 'contain' ? 'contain' : 'cover'}
                onChange={(val) =>
                  handleGlassChange({ ...tuning, fit: val }, true)
                }
                options={[
                  { value: 'cover', label: '铺满裁剪' },
                  { value: 'contain', label: '完整居中' },
                ]}
              />
            </div>
          </div>

          {/* Contextual hints */}
          {surfaceMaterial === 'solid' && backdrop.kind !== 'none' && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11.5px] text-amber-700 dark:border-amber-400/25 dark:bg-amber-500/12 dark:text-amber-300">
              <span>
                当前为「纯色」材质，不透明卡片会遮挡壁纸；切换至「液态玻璃」即可呈现磨砂折射效果。
              </span>
              <Button
                variant="secondary"
                size="xs"
                disabled={busy}
                onClick={() => void handleMaterialChange('glass')}
              >
                <span>切至液态玻璃</span>
              </Button>
            </div>
          )}

          {backdrop.kind === 'none' && (
            <p className="text-[11.5px] leading-relaxed text-zinc-500 dark:text-zinc-400">
              当前处于原生默认无壁纸状态；上传背景墙纸或启用下方任意光学皮肤后，以上三项光学参数将立即呈现透视折射效果。
            </p>
          )}
        </SurfaceCard>
      </div>

      {/* Bottom Full-Width Card: Skin Plugin Library */}
      <SurfaceCard padding="md" className="space-y-4">
        <SectionHeader
          icon={<Layers className="h-3.5 w-3.5" />}
          title="皮肤插件库"
          subtitle="包含官方内置光学皮肤与可扩展的声明式外部皮肤插件包（支持 .zip 导入导出与目录热重载）"
          right={
            <Badge tone="neutral" size="sm">
              共 {skins.length} 套皮肤
            </Badge>
          }
        />

        {/* Toolbar */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="accent"
              size="sm"
              loading={busyAction === 'import'}
              disabled={busy}
              onClick={() => zipInputRef.current?.click()}
            >
              {busyAction !== 'import' && <Upload className="h-3.5 w-3.5" />}
              <span>导入皮肤包 (.zip)</span>
            </Button>
            <Button
              variant="secondary"
              size="sm"
              loading={busyAction === 'reload'}
              disabled={busy}
              onClick={() => void handleReloadSkins()}
              title="重新扫描服务器皮肤目录，热重载手工修改的皮肤文件"
            >
              {busyAction !== 'reload' && <RefreshCw className="h-3.5 w-3.5" />}
              <span>热重载目录</span>
            </Button>
            <Button
              variant="secondary"
              size="sm"
              loading={busyAction === 'sample'}
              disabled={busy}
              onClick={() => void handleCreateSample()}
              title="在服务器皮肤目录生成可编辑示例皮肤模板"
            >
              {busyAction !== 'sample' && <FileCode2 className="h-3.5 w-3.5" />}
              <span>生成示例模板</span>
            </Button>
          </div>

          <Button
            variant={exportExpanded ? 'primary' : 'secondary'}
            size="sm"
            onClick={() => setExportExpanded((v) => !v)}
          >
            <Download className="h-3.5 w-3.5" />
            <span>导出当前为 .zip 皮肤包</span>
          </Button>
        </div>

        {/* Collapsible Export Current Appearance Form */}
        {exportExpanded && (
          <div className="space-y-3 rounded-xl border border-zinc-200/85 bg-zinc-100/60 p-4 dark:border-white/[0.08] dark:bg-white/[0.03]">
            <div className="flex items-center justify-between gap-2">
              <div className="text-[12.5px] font-semibold text-zinc-900 dark:text-zinc-100">
                将当前壁纸、液态玻璃参数与皮肤令牌打包为可分享的 `.zip` 插件包
              </div>
            </div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <FieldInput
                label="皮肤名称 *"
                value={exportName}
                onChange={(e) => setExportName(e.target.value)}
                placeholder="例如：深夜极光监控台"
              />
              <FieldInput
                label="作者（可选）"
                value={exportAuthor}
                onChange={(e) => setExportAuthor(e.target.value)}
                placeholder="例如：你的昵称"
              />
              <FieldInput
                label="版本号（可选）"
                mono
                value={exportVersion}
                onChange={(e) => setExportVersion(e.target.value)}
                placeholder="1.0.0"
              />
            </div>
            <FieldInput
              label="皮肤简介（可选）"
              value={exportDesc}
              onChange={(e) => setExportDesc(e.target.value)}
              placeholder="简述壁纸风格、色彩倾向与适用主题"
            />
            <div className="flex items-center justify-end gap-2 pt-1">
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setExportExpanded(false)}
              >
                <span>取消</span>
              </Button>
              <Button
                variant="accent"
                size="sm"
                loading={exporting}
                disabled={!exportName.trim()}
                onClick={() => void handleExportSubmit()}
              >
                {!exporting && <Sparkles className="h-3.5 w-3.5" />}
                <span>打包并下载 .zip</span>
              </Button>
            </div>
          </div>
        )}

        {/* Responsive Skin Card Grid */}
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          {skins.map((skin) => (
            <SkinCard
              key={skin.id}
              skin={skin}
              theme={theme}
              active={activeSkinId === skin.id}
              overriddenByCustomWP={
                activeSkinId === skin.id && useCustomWallpaper
              }
              busy={busy}
              confirmingDelete={confirmDeleteId === skin.id}
              onSelect={() => void handleSelectSkin(skin.id, true)}
              onRequestDelete={() => setConfirmDeleteId(skin.id)}
              onCancelDelete={() => setConfirmDeleteId(null)}
              onConfirmDelete={() => {
                setConfirmDeleteId(null)
                void handleDeleteSkin(skin.id)
              }}
            />
          ))}
        </div>

        {/* Server Directory & CSS Sandbox Footer */}
        <div className="flex flex-col gap-1.5 rounded-xl border border-zinc-200/75 bg-zinc-100/50 px-3.5 py-2.5 text-[11px] leading-relaxed text-zinc-500 dark:border-white/[0.06] dark:bg-white/[0.025] dark:text-zinc-400">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span className="inline-flex items-center gap-1.5 font-medium text-zinc-700 dark:text-zinc-300">
              <ShieldCheck className="h-3.5 w-3.5 text-emerald-500" />
              <span>CSS 安全沙箱已启用</span>
            </span>
            {appearanceState.skinsDir && (
              <span>
                皮肤目录：
                <span className="font-mono-code text-zinc-700 dark:text-zinc-300">
                  {appearanceState.skinsDir}
                </span>
              </span>
            )}
            {appearanceState.wallpapersDir && (
              <span>
                壁纸目录：
                <span className="font-mono-code text-zinc-700 dark:text-zinc-300">
                  {appearanceState.wallpapersDir}
                </span>
              </span>
            )}
          </div>
          <div>
            外部皮肤仅允许加载声明式清单（skin.json）、白名单图片/字体资源与后端净化后的本地 CSS，自动拦截外部链接、@import、危险协议与脚本；公开接口与 SSE 实时广播会自动剥离服务端本地路径。
          </div>
        </div>
      </SurfaceCard>
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* Subcomponents                                                              */
/* -------------------------------------------------------------------------- */

interface WallpaperSlotBoxProps {
  label: string
  imageUrl?: string
  compact?: boolean
  busy?: boolean
  uploading?: boolean
  onPick: () => void
  onDropFile: (file: File) => void
  onClear: () => void
}

function WallpaperSlotBox({
  label,
  imageUrl,
  compact = false,
  busy = false,
  uploading = false,
  onPick,
  onDropFile,
  onClear,
}: WallpaperSlotBoxProps) {
  const [dragging, setDragging] = useState(false)

  const handleDragOver = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    if (!busy) setDragging(true)
  }

  const handleDragLeave = () => {
    setDragging(false)
  }

  const handleDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    setDragging(false)
    if (busy) return
    const file = e.dataTransfer.files?.[0]
    if (file) onDropFile(file)
  }

  return (
    <div
      className={cn(
        'overflow-hidden rounded-xl border transition-colors',
        dragging
          ? 'border-blue-500/70 bg-blue-500/[0.08] dark:border-blue-400/70'
          : 'border-zinc-200/85 bg-zinc-100/50 dark:border-white/[0.08] dark:bg-white/[0.03]',
      )}
    >
      <div
        onClick={() => !busy && onPick()}
        onDragOver={handleDragOver}
        onDragLeave={handleDragLeave}
        onDrop={handleDrop}
        className={cn(
          'group relative flex w-full cursor-pointer items-center justify-center overflow-hidden bg-zinc-200/45 transition dark:bg-zinc-900/55',
          compact ? 'h-32' : 'h-40',
        )}
      >
        {imageUrl ? (
          <>
            <img
              src={imageUrl}
              alt={label}
              className="h-full w-full object-cover transition duration-200 group-hover:scale-[1.03]"
            />
            <div className="absolute inset-0 flex items-end justify-center bg-gradient-to-t from-black/50 via-transparent to-transparent pb-2 opacity-0 transition group-hover:opacity-100">
              <span className="rounded-md bg-black/55 px-2 py-0.5 text-[10.5px] font-medium text-white backdrop-blur-sm">
                点击或拖入图片以更换
              </span>
            </div>
          </>
        ) : (
          <div className="flex flex-col items-center justify-center px-3 text-center text-zinc-500 dark:text-zinc-400">
            <ImageIcon
              className="mb-1.5 h-5 w-5 opacity-60"
              strokeWidth={1.6}
            />
            <span className="text-[12px] font-medium">
              {uploading ? '正在上传壁纸...' : '点击或拖拽图片至此处'}
            </span>
            {!compact && (
              <span className="mt-0.5 text-[10.5px] opacity-75">
                上传后自动托管于主控中心，并升级为液态玻璃材质
              </span>
            )}
          </div>
        )}
      </div>

      <div className="flex items-center justify-between gap-2 border-t border-zinc-200/70 px-3 py-2 dark:border-white/[0.06]">
        <span className="truncate text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
          {label}
        </span>
        <div className="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            disabled={busy}
            onClick={onPick}
            className="cursor-pointer rounded-md border border-zinc-200/90 bg-white/85 px-2 py-0.5 text-[11px] font-medium text-zinc-700 transition hover:bg-white hover:text-zinc-950 disabled:opacity-45 dark:border-white/[0.1] dark:bg-white/[0.06] dark:text-zinc-200 dark:hover:bg-white/[0.12]"
          >
            {imageUrl ? '更换' : '上传图片'}
          </button>
          {imageUrl && (
            <button
              type="button"
              disabled={busy}
              onClick={onClear}
              className="cursor-pointer rounded-md px-1.5 py-0.5 text-[11px] font-medium text-zinc-500 transition hover:bg-rose-500/10 hover:text-rose-600 disabled:opacity-45 dark:text-zinc-400 dark:hover:text-rose-300"
            >
              清除
            </button>
          )}
        </div>
      </div>
    </div>
  )
}

interface RangeRowProps {
  label: string
  valueText: string
  value: number
  min: number
  max: number
  step?: number
  onChange: (next: number) => void
}

function RangeRow({
  label,
  valueText,
  value,
  min,
  max,
  step = 1,
  onChange,
}: RangeRowProps) {
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2 text-[12px]">
        <span className="font-medium text-zinc-700 dark:text-zinc-300">
          {label}
        </span>
        <span className="num-tabular font-mono-code text-[11.5px] font-semibold text-zinc-900 dark:text-zinc-100">
          {valueText}
        </span>
      </div>
      <input
        type="range"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
        className="glass-range-slider"
      />
    </div>
  )
}

interface SkinCardProps {
  skin: SkinSummary
  theme: ThemeMode
  active: boolean
  overriddenByCustomWP: boolean
  busy?: boolean
  confirmingDelete: boolean
  onSelect: () => void
  onRequestDelete: () => void
  onCancelDelete: () => void
  onConfirmDelete: () => void
}

function SkinCard({
  skin,
  theme,
  active,
  overriddenByCustomWP,
  busy = false,
  confirmingDelete,
  onSelect,
  onRequestDelete,
  onCancelDelete,
  onConfirmDelete,
}: SkinCardProps) {
  const previewImg =
    skin.previewUrl ||
    (theme === 'dark'
      ? skin.darkWallpaperUrl || skin.lightWallpaperUrl
      : skin.lightWallpaperUrl || skin.darkWallpaperUrl)
  const previewCss =
    theme === 'dark'
      ? skin.darkBackdropCss || skin.lightBackdropCss
      : skin.lightBackdropCss || skin.darkBackdropCss
  const accentColor =
    (theme === 'dark' ? skin.darkAccentColor : skin.lightAccentColor) ||
    skin.darkAccentColor ||
    skin.lightAccentColor
  const warnings = skin.cssWarnings ?? []

  return (
    <div
      className={cn(
        'group relative flex flex-col overflow-hidden rounded-xl border transition-all duration-150',
        active
          ? 'border-blue-500/60 bg-blue-500/[0.06] ring-1 ring-blue-500/30 dark:border-blue-400/55 dark:bg-blue-500/[0.1] dark:ring-blue-400/25'
          : 'border-zinc-200/85 bg-white/65 hover:border-zinc-300 dark:border-white/[0.08] dark:bg-white/[0.03] dark:hover:border-white/[0.16]',
      )}
    >
      {/* Visual Preview Header */}
      <button
        type="button"
        disabled={busy}
        onClick={onSelect}
        className="relative h-28 w-full cursor-pointer overflow-hidden text-left disabled:cursor-not-allowed"
      >
        {previewImg ? (
          <img
            src={previewImg}
            alt={skin.name}
            className="h-full w-full object-cover transition duration-200 group-hover:scale-105"
          />
        ) : previewCss ? (
          <div
            className="h-full w-full transition duration-200 group-hover:scale-105"
            style={{ background: previewCss }}
          />
        ) : (
          <div
            className={cn(
              'flex h-full w-full items-center justify-center',
              theme === 'dark'
                ? 'bg-gradient-to-br from-zinc-900 via-zinc-800/90 to-zinc-950 text-zinc-500'
                : 'bg-gradient-to-br from-zinc-100 via-white to-zinc-200/80 text-zinc-400',
            )}
          >
            <Layers className="h-5 w-5 opacity-60" strokeWidth={1.5} />
          </div>
        )}

        {/* Simulated floating liquid glass bar */}
        <div className="pointer-events-none absolute inset-x-3 bottom-2.5 flex h-5 items-center justify-between rounded-md border border-white/45 bg-white/55 px-2 backdrop-blur-[5px] dark:border-white/20 dark:bg-zinc-950/55">
          <span className="h-1.5 w-10 rounded-full bg-zinc-700/50 dark:bg-white/40" />
          <span
            className="h-2 w-2 rounded-full"
            style={{ backgroundColor: accentColor || '#3b82f6' }}
          />
        </div>

        {/* Top-left Builtin / External Plugin Tag */}
        <span className="pointer-events-none absolute left-2.5 top-2.5 rounded bg-black/50 px-1.5 py-[3px] text-[10px] font-medium leading-none text-white backdrop-blur-sm">
          {skin.builtin ? '内置' : '外部插件'}
        </span>

        {/* Top-right Active Check Pill */}
        {active && (
          <span className="pointer-events-none absolute right-2.5 top-2.5 inline-flex items-center gap-0.5 rounded-full bg-blue-600 px-2 py-[3px] text-[10px] font-semibold leading-none text-white shadow-sm">
            <Check className="h-2.5 w-2.5" strokeWidth={2.8} />
            <span>{overriddenByCustomWP ? '已覆图' : '已启用'}</span>
          </span>
        )}
      </button>

      {/* Card Body */}
      <div className="flex flex-1 flex-col justify-between p-3">
        <button
          type="button"
          disabled={busy}
          onClick={onSelect}
          className="cursor-pointer text-left disabled:cursor-not-allowed"
        >
          <div className="flex items-center justify-between gap-1.5">
            <span className="truncate text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
              {skin.name}
            </span>
            <span className="num-tabular shrink-0 font-mono-code text-[10px] text-zinc-400 dark:text-zinc-500">
              v{skin.version || '1.0.0'}
            </span>
          </div>
          {skin.description && (
            <p className="mt-1 line-clamp-2 text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
              {skin.description}
            </p>
          )}
        </button>

        {/* Footer metadata & two-step delete for external plugins */}
        <div className="mt-2.5 flex items-center justify-between gap-1.5 border-t border-zinc-200/65 pt-2 dark:border-white/[0.06]">
          <div className="flex min-w-0 items-center gap-1.5">
            {skin.hasCustomCss && (
              <span className="rounded border border-zinc-200/80 bg-zinc-100 px-1.5 py-[1px] font-mono-code text-[9.5px] font-medium text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400">
                CSS
              </span>
            )}
            {warnings.length > 0 && (
              <span
                title={warnings.join('；')}
                className="inline-flex items-center gap-0.5 rounded bg-amber-500/15 px-1.5 py-[1px] text-[10px] text-amber-700 dark:text-amber-300"
              >
                <AlertTriangle className="h-2.5 w-2.5" />
                <span>已净化 ({warnings.length})</span>
              </span>
            )}
            {!skin.hasCustomCss && warnings.length === 0 && (
              <span className="truncate text-[10.5px] text-zinc-400 dark:text-zinc-500">
                {skin.author || 'OwnCore.Ping'}
              </span>
            )}
          </div>

          {!skin.builtin &&
            (confirmingDelete ? (
              <div className="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  disabled={busy}
                  onClick={onConfirmDelete}
                  className="cursor-pointer rounded bg-rose-600 px-1.5 py-0.5 text-[10px] font-medium text-white hover:bg-rose-500 disabled:opacity-50"
                >
                  确认删除
                </button>
                <button
                  type="button"
                  onClick={onCancelDelete}
                  className="cursor-pointer rounded px-1.5 py-0.5 text-[10px] text-zinc-500 hover:bg-zinc-200/70 dark:text-zinc-400 dark:hover:bg-white/[0.08]"
                >
                  取消
                </button>
              </div>
            ) : (
              <button
                type="button"
                disabled={busy}
                onClick={onRequestDelete}
                title="卸载此外部皮肤插件"
                className="cursor-pointer rounded p-1 text-zinc-400 transition hover:bg-rose-500/10 hover:text-rose-600 disabled:opacity-45 dark:text-zinc-500 dark:hover:text-rose-300"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            ))}
        </div>
      </div>
    </div>
  )
}
