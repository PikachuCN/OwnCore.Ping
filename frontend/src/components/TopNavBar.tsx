import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  ChevronDown,
  Cpu,
  Eye,
  EyeOff,
  FileBarChart2,
  Globe2,
  Lock,
  Moon,
  Radio,
  Search,
  Shield,
  Sun,
} from 'lucide-react'
import type { DashboardTab, MonitorNode, ThemeMode } from '../types/api'
import { getCountryNameZh } from '../utils/geoCoords'
import { usePrivacy } from '../utils/privacy'
import { CountryBadge } from './CountryBadge'
import { BrandLogo, SegmentedControl, cn } from './ui'

interface TopNavBarProps {
  siteName: string
  version?: string
  monitoringEnabled: boolean
  sseConnected: boolean
  isDemo: boolean
  activeTab: DashboardTab
  onSelectTab: (tab: DashboardTab) => void
  probes: MonitorNode[]
  activeProbeId: string
  onSelectProbe: (probeId: string) => void
  serverCount: number
  onlineServerCount: number
  agentCount: number
  onlineAgentCount: number
  theme: ThemeMode
  onToggleTheme: () => void
  onOpenCommandPalette: () => void
  onOpenAdmin: () => void
  authenticated: boolean
}

export function TopNavBar({
  siteName,
  version,
  monitoringEnabled,
  sseConnected,
  isDemo,
  activeTab,
  onSelectTab,
  probes,
  activeProbeId,
  onSelectProbe,
  serverCount,
  onlineServerCount,
  agentCount,
  onlineAgentCount,
  theme,
  onToggleTheme,
  onOpenCommandPalette,
  onOpenAdmin,
  authenticated,
}: TopNavBarProps) {
  const { privacyMode, enforced, togglePrivacyMode } = usePrivacy()
  const [probeMenuOpen, setProbeMenuOpen] = useState(false)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const popoverRef = useRef<HTMLDivElement | null>(null)
  const [menuCoords, setMenuCoords] = useState<{
    top: number
    left: number
    width: number
    maxHeight: number
  } | null>(null)

  const updateMenuCoords = useCallback(() => {
    const trigger = triggerRef.current
    if (!trigger) return
    const rect = trigger.getBoundingClientRect()
    const vw = window.innerWidth
    const vh = window.innerHeight
    const width = Math.min(288, Math.max(240, vw - 16))
    const left = Math.max(8, Math.min(rect.left, vw - width - 8))
    const top = Math.max(8, rect.bottom + 6)
    const maxHeight = Math.max(180, Math.min(420, vh - top - 12))
    setMenuCoords({ top, left, width, maxHeight })
  }, [])

  useLayoutEffect(() => {
    if (!probeMenuOpen) {
      setMenuCoords(null)
      return
    }
    updateMenuCoords()
  }, [probeMenuOpen, updateMenuCoords])

  useEffect(() => {
    if (!probeMenuOpen) return
    const handleOutside = (e: MouseEvent) => {
      const target = e.target as Node | null
      if (!target) return
      if (
        triggerRef.current?.contains(target) ||
        popoverRef.current?.contains(target)
      ) {
        return
      }
      setProbeMenuOpen(false)
    }
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setProbeMenuOpen(false)
        triggerRef.current?.focus()
      }
    }
    const handleReposition = () => {
      updateMenuCoords()
    }
    window.addEventListener('mousedown', handleOutside)
    window.addEventListener('keydown', handleKey)
    window.addEventListener('resize', handleReposition)
    window.addEventListener('scroll', handleReposition, true)
    return () => {
      window.removeEventListener('mousedown', handleOutside)
      window.removeEventListener('keydown', handleKey)
      window.removeEventListener('resize', handleReposition)
      window.removeEventListener('scroll', handleReposition, true)
    }
  }, [probeMenuOpen, updateMenuCoords])

  const onlineProbes = probes.filter((p) => p.status === 'online').length
  const selectedProbe =
    activeProbeId !== 'all'
      ? probes.find((p) => p.id === activeProbeId) ?? null
      : null
  const trimmedVersion = (version ?? '').trim()
  const versionLabel = trimmedVersion
    ? trimmedVersion.startsWith('v')
      ? trimmedVersion
      : `v${trimmedVersion}`
    : ''

  return (
    <header className="liquid-glass-topbar relative z-30 flex h-13 shrink-0 items-center justify-between gap-1.5 border-b px-2.5 sm:gap-2 sm:px-3 xl:gap-3 xl:px-4">
      {/* Left: Brand + Version + Live Status Pill + Vantage Point Switcher */}
      <div className="flex min-w-0 flex-1 items-center gap-1.5 sm:gap-2 xl:gap-2.5 lg:flex-none">
        <button
          type="button"
          onClick={() => onSelectTab('topology')}
          className="flex shrink-0 cursor-pointer items-center gap-1.5 text-left sm:gap-2"
        >
          <BrandLogo className="h-7 w-7" />
          <span className="text-[13px] font-semibold tracking-[-0.02em] text-zinc-950 sm:text-[14px] dark:text-zinc-50">
            {siteName || 'OwnCore.Ping'}
          </span>
          {versionLabel && (
            <span
              title={`当前版本 ${versionLabel}`}
              className="num-tabular shrink-0 rounded-md border border-zinc-200/90 bg-zinc-100/85 px-1.5 py-0.5 font-mono-code text-[10px] font-medium leading-none text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400"
            >
              {versionLabel}
            </span>
          )}
        </button>

        {/* Live Status Pill */}
        <span
          title={
            monitoringEnabled
              ? sseConnected
                ? '后台 7×24 监测运行中 · 实时数据流已连接'
                : '后台监测运行中'
              : '全局持续监测已由管理员暂停'
          }
          className={cn(
            'hidden shrink-0 items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium md:inline-flex',
            monitoringEnabled
              ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:border-emerald-400/25 dark:bg-emerald-500/15 dark:text-emerald-300'
              : 'border-zinc-200/90 bg-zinc-100/90 text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400',
          )}
        >
          <span className="relative flex h-1.5 w-1.5">
            {monitoringEnabled && (
              <span className="radar-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
            )}
            <span
              className={cn(
                'relative inline-flex h-1.5 w-1.5 rounded-full',
                monitoringEnabled ? 'bg-emerald-500' : 'bg-zinc-400',
              )}
            />
          </span>
          <span className="lg:hidden xl:inline">
            {monitoringEnabled ? '持续监测中' : '已暂停'}
          </span>
        </span>

        {isDemo && (
          <span className="hidden shrink-0 rounded-md border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 xl:inline-flex dark:border-amber-400/25 dark:text-amber-300">
            演示数据
          </span>
        )}

        <span className="hidden h-4 w-px shrink-0 bg-zinc-200/90 md:inline-block dark:bg-white/[0.08]" />

        {/* Vantage Point Switcher */}
        <div className="relative min-w-0">
          <button
            ref={triggerRef}
            type="button"
            aria-haspopup="menu"
            aria-expanded={probeMenuOpen}
            onClick={() => setProbeMenuOpen((v) => !v)}
            className={cn(
              'flex h-8 w-full max-w-[104px] cursor-pointer items-center gap-1.5 rounded-lg border px-2 text-[11.5px] font-medium transition sm:max-w-[175px] sm:gap-2 sm:px-2.5 sm:text-[12px] md:max-w-[190px] lg:max-w-[120px] xl:max-w-[235px]',
              probeMenuOpen
                ? 'border-blue-500/50 bg-blue-500/[0.06] text-zinc-950 dark:border-blue-400/45 dark:bg-blue-500/[0.1] dark:text-zinc-50'
                : 'liquid-glass-inset text-zinc-700 hover:text-zinc-950 dark:text-zinc-200 dark:hover:text-white',
            )}
          >
            {selectedProbe ? (
              <>
                <span
                  className={cn(
                    'h-1.5 w-1.5 shrink-0 rounded-full',
                    selectedProbe.status === 'online'
                      ? 'bg-emerald-500'
                      : 'bg-zinc-400 dark:bg-zinc-600',
                  )}
                />
                {selectedProbe.regionCode && (
                  <span className="hidden sm:inline-flex">
                    <CountryBadge
                      code={selectedProbe.regionCode}
                      labelMode="zh"
                      size="xs"
                    />
                  </span>
                )}
                <span className="truncate">{selectedProbe.name}</span>
              </>
            ) : (
              <>
                <Globe2 className="h-3.5 w-3.5 shrink-0 text-blue-500" strokeWidth={1.75} />
                <span className="truncate">全部汇聚视图</span>
                <span className="num-tabular hidden shrink-0 rounded bg-zinc-200/80 px-1 py-px text-[10px] text-zinc-600 sm:inline lg:hidden xl:inline dark:bg-white/[0.08] dark:text-zinc-300">
                  {onlineProbes}/{probes.length}
                </span>
              </>
            )}
            <ChevronDown
              className={cn(
                'h-3.5 w-3.5 shrink-0 text-zinc-400 transition-transform duration-150',
                probeMenuOpen && 'rotate-180 text-blue-500 dark:text-blue-400',
              )}
            />
          </button>

          {probeMenuOpen &&
            menuCoords &&
            typeof document !== 'undefined' &&
            createPortal(
              <div
                ref={popoverRef}
                role="menu"
                aria-label="切换探测点视角"
                style={{
                  top: menuCoords.top,
                  left: menuCoords.left,
                  width: menuCoords.width,
                  maxHeight: menuCoords.maxHeight,
                }}
                className="dropdown-enter-down liquid-glass-popover fixed z-[70] flex flex-col overflow-hidden rounded-xl border p-1.5"
              >
                <div className="shrink-0 px-2 py-1 text-[10.5px] font-semibold tracking-wide text-zinc-400 dark:text-zinc-500">
                  切换探测点视角
                </div>

                <button
                  type="button"
                  role="menuitemradio"
                  aria-checked={activeProbeId === 'all'}
                  onClick={() => {
                    onSelectProbe('all')
                    setProbeMenuOpen(false)
                  }}
                  className={cn(
                    'flex w-full shrink-0 cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-[12px] transition',
                    activeProbeId === 'all'
                      ? 'bg-blue-500/10 font-semibold text-blue-700 dark:bg-blue-500/15 dark:text-blue-300'
                      : 'text-zinc-700 hover:bg-zinc-100/80 dark:text-zinc-200 dark:hover:bg-white/[0.05]',
                  )}
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <Globe2 className="h-3.5 w-3.5 shrink-0 text-blue-500" />
                    <div className="min-w-0">
                      <div className="truncate">全部汇聚视图</div>
                      <div className="text-[10.5px] font-normal text-zinc-400 dark:text-zinc-500">
                        自动汇总多探针最优延迟与路径
                      </div>
                    </div>
                  </div>
                  <span className="num-tabular shrink-0 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                    {onlineProbes} 在线
                  </span>
                </button>

                {probes.length > 0 && (
                  <div className="my-1 h-px shrink-0 bg-zinc-200/75 dark:bg-white/[0.07]" />
                )}

                <div className="min-h-0 flex-1 space-y-0.5 overflow-y-auto overscroll-contain">
                  {probes.map((p) => {
                    const active = activeProbeId === p.id
                    const online = p.status === 'online'
                    return (
                      <button
                        key={p.id}
                        type="button"
                        role="menuitemradio"
                        aria-checked={active}
                        onClick={() => {
                          onSelectProbe(p.id)
                          setProbeMenuOpen(false)
                        }}
                        className={cn(
                          'flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12px] transition',
                          active
                            ? 'bg-blue-500/10 font-semibold text-blue-700 dark:bg-blue-500/15 dark:text-blue-300'
                            : 'text-zinc-700 hover:bg-zinc-100/80 dark:text-zinc-200 dark:hover:bg-white/[0.05]',
                        )}
                      >
                        <div className="flex min-w-0 items-center gap-2">
                          <span
                            className={cn(
                              'h-1.5 w-1.5 shrink-0 rounded-full',
                              online ? 'bg-emerald-500' : 'bg-zinc-400 dark:bg-zinc-600',
                            )}
                          />
                          <CountryBadge
                            code={p.regionCode}
                            fallbackName={p.regionName}
                            labelMode="zh"
                            size="xs"
                          />
                          <div className="min-w-0">
                            <div className="truncate">{p.name}</div>
                            <div className="truncate text-[10px] font-normal text-zinc-400 dark:text-zinc-500">
                              {p.regionName || getCountryNameZh(p.regionCode)} ·{' '}
                              {p.role === 'center' ? '主控本机' : p.role === 'both' ? '双向探针' : '远端探针'}
                            </div>
                          </div>
                        </div>
                        <span
                          className={cn(
                            'shrink-0 text-[10px]',
                            online
                              ? 'text-emerald-600 dark:text-emerald-400'
                              : 'text-zinc-400 dark:text-zinc-500',
                          )}
                        >
                          {online ? '在线' : '离线'}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>,
              document.body,
            )}
        </div>
      </div>

      {/* Center: 4 Primary Dashboard Sub-Tabs */}
      <nav aria-label="监控视图切换" className="hidden lg:flex">
        <SegmentedControl<DashboardTab>
          size="sm"
          value={activeTab}
          onChange={onSelectTab}
          options={[
            {
              value: 'topology',
              label: '路由拓扑',
              icon: <Globe2 className="h-3.5 w-3.5" strokeWidth={1.75} />,
              badge:
                serverCount > 0 ? `${onlineServerCount}/${serverCount}` : undefined,
            },
            {
              value: 'monitor',
              label: '实时监控',
              icon: <Radio className="h-3.5 w-3.5" strokeWidth={1.75} />,
            },
            {
              value: 'agents',
              label: '主机探针',
              icon: <Cpu className="h-3.5 w-3.5" strokeWidth={1.75} />,
              badge:
                agentCount > 0 ? `${onlineAgentCount}/${agentCount}` : undefined,
            },
            {
              value: 'report',
              label: '稳定性汇报',
              icon: <FileBarChart2 className="h-3.5 w-3.5" strokeWidth={1.75} />,
            },
          ]}
        />
      </nav>

      {/* Right: Ctrl+K, Privacy Toggle, Theme Toggle, /admin Link */}
      <div className="flex shrink-0 items-center gap-1 sm:gap-1.5">
        <button
          type="button"
          onClick={onOpenCommandPalette}
          title="快捷检索服务器、探针与主机 (Ctrl+K)"
          className="liquid-glass-inset flex h-8 w-8 cursor-pointer items-center justify-center gap-2 rounded-lg border text-[12px] text-zinc-500 transition hover:text-zinc-900 sm:w-auto sm:px-2.5 lg:w-8 lg:px-0 xl:w-auto xl:px-2.5 dark:text-zinc-400 dark:hover:text-zinc-100"
        >
          <Search className="h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
          <span className="hidden xl:inline">检索</span>
          <kbd className="hidden rounded border border-zinc-200/90 bg-white/80 px-1 py-px font-mono-code text-[10px] text-zinc-400 sm:inline lg:hidden xl:inline dark:border-white/[0.08] dark:bg-white/[0.05]">
            Ctrl K
          </kbd>
        </button>

        <button
          type="button"
          onClick={togglePrivacyMode}
          disabled={enforced}
          aria-pressed={privacyMode}
          title={
            enforced
              ? '管理员已开启游客强制隐私脱敏（登录后可查看完整地址）'
              : privacyMode
                ? '隐私模式已开启：域名与 IP 已局部打码（点击关闭）'
                : '开启隐私模式：部分隐藏服务器域名与 IP，便于截图分享'
          }
          className={cn(
            'flex h-8 w-8 items-center justify-center gap-1.5 rounded-lg border text-[12px] font-medium transition md:w-auto md:px-2.5 lg:w-8 lg:px-0 xl:w-auto xl:px-2.5',
            enforced ? 'cursor-default' : 'cursor-pointer',
            privacyMode
              ? 'border-violet-500/35 bg-violet-500/10 text-violet-700 dark:border-violet-400/30 dark:bg-violet-500/15 dark:text-violet-300'
              : 'liquid-glass-inset text-zinc-600 hover:text-zinc-900 dark:text-zinc-300 dark:hover:text-zinc-100',
          )}
        >
          {enforced ? (
            <Lock className="h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
          ) : privacyMode ? (
            <EyeOff className="h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
          ) : (
            <Eye className="h-3.5 w-3.5 shrink-0 text-zinc-400" strokeWidth={1.75} />
          )}
          <span className="hidden md:inline lg:hidden xl:inline">
            {enforced ? '强制脱敏' : privacyMode ? '已脱敏' : '隐私'}
          </span>
        </button>

        <button
          type="button"
          onClick={onToggleTheme}
          title={theme === 'dark' ? '切换至浅色模式' : '切换至深色模式'}
          aria-label="切换明暗主题"
          className="liquid-glass-inset flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border text-zinc-600 transition hover:text-zinc-950 dark:text-zinc-300 dark:hover:text-white"
        >
          {theme === 'dark' ? (
            <Sun className="h-3.5 w-3.5 text-amber-400" strokeWidth={1.75} />
          ) : (
            <Moon className="h-3.5 w-3.5 text-zinc-600" strokeWidth={1.75} />
          )}
        </button>

        <button
          type="button"
          onClick={onOpenAdmin}
          title="管理后台"
          className="liquid-glass-inset flex h-8 w-8 cursor-pointer items-center justify-center gap-1.5 rounded-lg border text-[12px] font-medium text-zinc-700 transition hover:text-zinc-950 sm:w-auto sm:px-2.5 dark:text-zinc-200 dark:hover:text-white"
        >
          <Shield
            className={cn(
              'h-3.5 w-3.5 shrink-0',
              authenticated ? 'text-blue-500' : 'text-zinc-400',
            )}
            strokeWidth={1.75}
          />
          <span className="hidden sm:inline">管理后台</span>
        </button>
      </div>
    </header>
  )
}
