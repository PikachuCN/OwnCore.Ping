import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  CornerDownLeft,
  Cpu,
  Eye,
  EyeOff,
  FileBarChart2,
  Globe2,
  History,
  Layers,
  Moon,
  Radio,
  Route,
  Search,
  Server,
  Shield,
  Sun,
} from 'lucide-react'
import type {
  AggregatedServerView,
  DashboardTab,
  MonitorNode,
  ThemeMode,
} from '../types/api'
import { formatMs, getLatencyColorClass } from '../utils/format'
import { getCountryNameZh, normalizeCountryCode } from '../utils/geoCoords'
import { usePrivacy } from '../utils/privacy'
import { CountryBadge } from './CountryBadge'
import { Badge, cn } from './ui'

const PALETTE_RECENT_STORAGE_KEY = 'owncore-ping-palette-recent'
const MAX_PALETTE_RECENT = 4

function readPaletteRecent(): string[] {
  if (typeof window === 'undefined') return []
  try {
    const raw = window.localStorage.getItem(PALETTE_RECENT_STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter((item): item is string => typeof item === 'string' && item.trim().length > 0)
      .slice(0, MAX_PALETTE_RECENT)
  } catch {
    return []
  }
}

function writePaletteRecent(items: string[]): void {
  if (typeof window === 'undefined') return
  try {
    if (items.length === 0) {
      window.localStorage.removeItem(PALETTE_RECENT_STORAGE_KEY)
    } else {
      window.localStorage.setItem(
        PALETTE_RECENT_STORAGE_KEY,
        JSON.stringify(items.slice(0, MAX_PALETTE_RECENT)),
      )
    }
  } catch {
    // Ignore storage failures.
  }
}

interface CommandPaletteProps {
  open: boolean
  onClose: () => void
  servers: AggregatedServerView[]
  probes: MonitorNode[]
  agents: MonitorNode[]
  theme: ThemeMode
  onSelectTab: (tab: DashboardTab) => void
  onSelectProbe: (probeId: string) => void
  onSelectServer: (serverId: string) => void
  onSelectAgent: (nodeId: string) => void
  onOpenAdmin: () => void
  onToggleTheme: () => void
}

type PaletteGroup = 'action' | 'probe' | 'server' | 'agent'

interface PaletteItem {
  id: string
  group: PaletteGroup
  title: string
  subtitle?: string
  countryCode?: string
  latencyMs?: number
  statusDot?: 'emerald' | 'rose' | 'neutral'
  badge?: string
  icon?: typeof Search
  onSelect: () => void
}

const GROUP_LABELS: Record<PaletteGroup, string> = {
  action: '页面与快捷操作',
  probe: '探针视角切换',
  server: '监控服务器',
  agent: '主机探针 Agent',
}

export function CommandPalette({
  open,
  onClose,
  servers,
  probes,
  agents,
  theme,
  onSelectTab,
  onSelectProbe,
  onSelectServer,
  onSelectAgent,
  onOpenAdmin,
  onToggleTheme,
}: CommandPaletteProps) {
  const { privacyMode, enforced, togglePrivacyMode, maskHost, maskIP, maskText } =
    usePrivacy()
  const [query, setQuery] = useState('')
  const [activeIndex, setActiveIndex] = useState(0)
  const [recentSearches, setRecentSearches] = useState<string[]>(() =>
    readPaletteRecent(),
  )
  const inputRef = useRef<HTMLInputElement | null>(null)
  const listRef = useRef<HTMLDivElement | null>(null)

  const recordRecentQuery = useCallback((raw: string) => {
    const trimmed = raw.trim()
    if (!trimmed) return
    setRecentSearches((prev) => {
      const next = [
        trimmed,
        ...prev.filter((item) => item.toLowerCase() !== trimmed.toLowerCase()),
      ].slice(0, MAX_PALETTE_RECENT)
      writePaletteRecent(next)
      return next
    })
  }, [])

  const clearRecentQueries = useCallback(() => {
    setRecentSearches([])
    writePaletteRecent([])
  }, [])

  useEffect(() => {
    if (!open) return
    setQuery('')
    setActiveIndex(0)
    setRecentSearches(readPaletteRecent())
    const frame = window.requestAnimationFrame(() => {
      inputRef.current?.focus()
    })
    return () => window.cancelAnimationFrame(frame)
  }, [open])

  const quickChips = useMemo(() => {
    const chips: Array<{
      key: string
      value: string
      label: string
      kind: 'country' | 'carrier' | 'group'
    }> = []
    const seen = new Set<string>(
      recentSearches.map((r) => r.trim().toLowerCase()),
    )

    const countryCounts = new Map<string, number>()
    const carrierCounts = new Map<string, number>()
    const groupCounts = new Map<string, number>()

    for (const s of servers) {
      const cc = normalizeCountryCode(s.entryCountry)
      if (cc && cc !== 'PRIVATE' && cc !== 'UNKNOWN') {
        const zh = getCountryNameZh(cc, s.entryCountryName)
        if (zh && zh !== '未识别' && zh !== '内网') {
          countryCounts.set(zh, (countryCounts.get(zh) ?? 0) + 1)
        }
      }
      const carriers = new Set(
        [s.primaryCarrier, ...(s.carrierTags ?? [])].filter((c): c is string =>
          Boolean(c && c.trim()),
        ),
      )
      for (const c of carriers) {
        carrierCounts.set(c, (carrierCounts.get(c) ?? 0) + 1)
      }
      const grp = (s.server.groupName ?? '').trim()
      if (grp) {
        groupCounts.set(grp, (groupCounts.get(grp) ?? 0) + 1)
      }
    }

    const pushTop = (
      counts: Map<string, number>,
      kind: 'country' | 'carrier' | 'group',
      limit: number,
    ) => {
      const sorted = Array.from(counts.entries())
        .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'))
        .slice(0, limit)
      for (const [label] of sorted) {
        const lower = label.toLowerCase()
        if (seen.has(lower)) continue
        seen.add(lower)
        chips.push({ key: `${kind}:${label}`, value: label, label, kind })
      }
    }

    pushTop(countryCounts, 'country', 4)
    pushTop(carrierCounts, 'carrier', 3)
    pushTop(groupCounts, 'group', 3)
    return chips
  }, [servers, recentSearches])

  const items = useMemo<PaletteItem[]>(() => {
    const q = query.trim().toLowerCase()
    const matches = (...fields: Array<string | undefined>) => {
      if (!q) return true
      const combined = fields.filter(Boolean).join(' ').toLowerCase()
      return q.split(/\s+/).every((tok) => combined.includes(tok))
    }

    const actions: Array<PaletteItem & { keywords: string }> = [
      {
        id: 'tab:topology',
        group: 'action',
        title: '路由拓扑',
        subtitle: '全球多探针路由地图、Top 10 延迟排行与逐跳追踪',
        icon: Globe2,
        badge: '视图',
        keywords: 'topology map route traceroute 路由 拓扑 地图',
        onSelect: () => onSelectTab('topology'),
      },
      {
        id: 'tab:monitor',
        group: 'action',
        title: '实时监控',
        subtitle: '时间序列延迟、P95、抖动、丢包曲线与近期异常事件流',
        icon: Radio,
        badge: '视图',
        keywords: 'monitor live latency loss 实时 监控 曲线 丢包',
        onSelect: () => onSelectTab('monitor'),
      },
      {
        id: 'tab:agents',
        group: 'action',
        title: '主机探针',
        subtitle: '查看目标服务器 CPU、内存、磁盘、网卡实时速率与负载',
        icon: Cpu,
        badge: '视图',
        keywords: 'agents host cpu memory disk network 主机 探针 负载 带宽',
        onSelect: () => onSelectTab('agents'),
      },
      {
        id: 'tab:report',
        group: 'action',
        title: '稳定性汇报',
        subtitle: '24h / 7d / 30d 综合稳定性评分、多机对比与 Markdown 导出',
        icon: FileBarChart2,
        badge: '汇报',
        keywords: 'report stability uptime export 稳定性 汇报 报告 导出',
        onSelect: () => onSelectTab('report'),
      },
      {
        id: 'nav:admin',
        group: 'action',
        title: '进入管理后台 (/admin)',
        subtitle: '管理服务器、探针与 Agent 安装部署、告警渠道及系统设置',
        icon: Shield,
        badge: '后台',
        keywords: 'admin settings manage 后台 管理 配置 告警',
        onSelect: onOpenAdmin,
      },
      ...(!enforced
        ? [
            {
              id: 'act:privacy',
              group: 'action' as const,
              title: privacyMode
                ? '关闭隐私模式（显示完整地址）'
                : '开启隐私模式（部分打码域名与 IP）',
              subtitle: '便于公开大屏演示与截图分享，保留区域辨识度',
              icon: privacyMode ? Eye : EyeOff,
              badge: privacyMode ? '已脱敏' : '隐私',
              keywords: 'privacy mask hide screenshot 隐私 脱敏 打码',
              onSelect: togglePrivacyMode,
            },
          ]
        : []),
      {
        id: 'act:theme',
        group: 'action',
        title: theme === 'dark' ? '切换至浅色主题' : '切换至深色主题',
        subtitle: '立即切换全站深浅双主题外观并本地记忆',
        icon: theme === 'dark' ? Sun : Moon,
        badge: '外观',
        keywords: 'theme dark light appearance 主题 深色 浅色',
        onSelect: onToggleTheme,
      },
    ]

    const matchedActions = actions
      .filter((a) => matches(a.title, a.subtitle, a.keywords))
      .slice(0, q ? 8 : 5)

    const rawProbeItems: PaletteItem[] = [
      {
        id: 'probe:all',
        group: 'probe',
        title: '全部汇聚视图',
        subtitle: `汇总全部 ${probes.length} 个探测点指标与最优路径`,
        icon: Globe2,
        badge: '汇聚',
        onSelect: () => onSelectProbe('all'),
      },
      ...probes.map<PaletteItem>((p) => ({
        id: `probe:${p.id}`,
        group: 'probe',
        title: p.name,
        subtitle: `${getCountryNameZh(p.regionCode, p.regionName)} · ${p.status === 'online' ? '在线' : '离线'}`,
        countryCode: p.regionCode,
        statusDot: p.status === 'online' ? 'emerald' : 'rose',
        badge: p.role === 'center' ? '主控' : '探针',
        onSelect: () => onSelectProbe(p.id),
      })),
    ]
    const probeItems = rawProbeItems
      .filter((p) =>
        matches(p.title, p.subtitle, p.countryCode, getCountryNameZh(p.countryCode), '探针 probe 视角'),
      )
      .slice(0, q ? 8 : 3)

    const serverItems: PaletteItem[] = servers
      .filter((s) =>
        matches(
          s.server.name,
          s.server.host,
          s.server.groupName,
          s.resolvedIp,
          s.entryCountry,
          s.entryCity,
          getCountryNameZh(s.entryCountry, s.entryCountryName),
          s.primaryCarrier,
          ...(s.carrierTags ?? []),
          ...(s.server.tags ?? []),
        ),
      )
      .slice(0, q ? 12 : 6)
      .map((s) => ({
        id: `srv:${s.server.id}`,
        group: 'server',
        title: maskText(s.server.name) || maskHost(s.server.host),
        subtitle: [
          maskHost(s.server.host),
          s.resolvedIp ? maskIP(s.resolvedIp) : undefined,
          s.primaryCarrier,
          s.server.groupName,
        ]
          .filter(Boolean)
          .join(' · '),
        countryCode: s.entryCountry,
        latencyMs: s.effectiveMs,
        statusDot: s.reachable ? 'emerald' : 'rose',
        badge: s.rank > 0 ? `#${s.rank}` : undefined,
        onSelect: () => onSelectServer(s.server.id),
      }))

    const agentItems: PaletteItem[] = agents
      .filter((a) =>
        matches(
          a.name,
          a.hostMeta?.hostname,
          a.hostMeta?.platform,
          a.regionCode,
          getCountryNameZh(a.regionCode, a.regionName),
          'agent 主机',
        ),
      )
      .slice(0, q ? 8 : 3)
      .map((a) => ({
        id: `agent:${a.id}`,
        group: 'agent',
        title: a.name,
        subtitle: [
          a.hostMeta?.platform || a.capabilities.os,
          a.latestHostMetric
            ? `CPU ${a.latestHostMetric.cpuPct.toFixed(0)}% · 负载 ${a.latestHostMetric.load1.toFixed(2)}`
            : '等待上报',
        ]
          .filter(Boolean)
          .join(' · '),
        countryCode: a.regionCode,
        statusDot: a.status === 'online' ? 'emerald' : 'rose',
        badge: a.status === 'online' ? '在线' : '离线',
        onSelect: () => onSelectAgent(a.id),
      }))

    return [...matchedActions, ...probeItems, ...serverItems, ...agentItems]
  }, [
    query,
    servers,
    probes,
    agents,
    theme,
    privacyMode,
    enforced,
    maskHost,
    maskIP,
    maskText,
    onSelectTab,
    onSelectProbe,
    onSelectServer,
    onSelectAgent,
    onOpenAdmin,
    onToggleTheme,
    togglePrivacyMode,
  ])

  useEffect(() => {
    setActiveIndex(0)
  }, [query])

  useEffect(() => {
    if (!open) return
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
      } else if (e.key === 'ArrowDown') {
        e.preventDefault()
        setActiveIndex((prev) =>
          items.length === 0 ? 0 : (prev + 1) % items.length,
        )
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        setActiveIndex((prev) =>
          items.length === 0 ? 0 : (prev - 1 + items.length) % items.length,
        )
      } else if (e.key === 'Enter' && items[activeIndex]) {
        e.preventDefault()
        if (query.trim()) {
          recordRecentQuery(query)
        }
        items[activeIndex].onSelect()
        onClose()
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [open, items, activeIndex, onClose, query, recordRecentQuery])

  useEffect(() => {
    if (!open || !listRef.current) return
    const el = listRef.current.querySelector<HTMLElement>(
      `[data-palette-idx="${activeIndex}"]`,
    )
    el?.scrollIntoView({ block: 'nearest' })
  }, [open, activeIndex])

  if (!open) return null

  const sections: Array<{
    group: PaletteGroup
    entries: Array<{ item: PaletteItem; flatIndex: number }>
  }> = []
  let cursor = 0
  for (const grp of ['action', 'probe', 'server', 'agent'] as PaletteGroup[]) {
    const entries: Array<{ item: PaletteItem; flatIndex: number }> = []
    while (cursor < items.length && items[cursor].group === grp) {
      entries.push({ item: items[cursor], flatIndex: cursor })
      cursor++
    }
    if (entries.length > 0) sections.push({ group: grp, entries })
  }

  if (typeof document === 'undefined') return null

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label="快捷检索面板"
      onClick={onClose}
      className="backdrop-enter fixed inset-0 z-[60] flex items-start justify-center bg-zinc-950/45 px-4 pt-[11vh] backdrop-blur-[2px] dark:bg-black/68"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="modal-enter flex w-full max-w-[620px] flex-col overflow-hidden rounded-2xl border border-zinc-200/90 bg-white/98 shadow-[0_24px_64px_-16px_rgba(15,23,42,0.28)] dark:border-white/[0.11] dark:bg-[#141418]/98 dark:shadow-[0_28px_72px_-16px_rgba(0,0,0,0.85),inset_0_1px_0_rgba(255,255,255,0.06)]"
      >
        <div className="flex items-center gap-2.5 border-b border-zinc-200/80 px-4 py-3 dark:border-white/[0.08]">
          <Search
            className="h-4 w-4 shrink-0 text-zinc-400 dark:text-zinc-500"
            strokeWidth={1.75}
          />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索服务器、探针视角、主机 Agent、中文国家、线路或快捷操作..."
            className="min-w-0 flex-1 bg-transparent text-[13.5px] text-zinc-900 outline-none placeholder:text-zinc-400 dark:text-zinc-100 dark:placeholder:text-zinc-500"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery('')}
              className="cursor-pointer rounded px-1.5 py-0.5 text-[11px] text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700 dark:hover:bg-white/[0.06] dark:hover:text-zinc-200"
            >
              清空
            </button>
          )}
          <kbd className="rounded-md border border-zinc-200/90 bg-zinc-100/90 px-1.5 py-0.5 font-mono-code text-[10px] font-medium text-zinc-500 dark:border-white/[0.09] dark:bg-white/[0.05] dark:text-zinc-400">
            ESC
          </kbd>
        </div>

        {(recentSearches.length > 0 || quickChips.length > 0) && (
          <div className="flex flex-wrap items-center gap-1.5 border-b border-zinc-200/75 bg-[#FBFBFD] px-4 py-2 dark:border-white/[0.07] dark:bg-[#0F0F12]/80">
            {recentSearches.length > 0 && (
              <>
                <span className="inline-flex items-center gap-1 text-[10.5px] font-medium text-zinc-400 dark:text-zinc-500">
                  <History className="h-3 w-3" strokeWidth={1.75} />
                  <span>最近</span>
                </span>
                {recentSearches.map((term) => {
                  const active = query.trim().toLowerCase() === term.toLowerCase()
                  return (
                    <button
                      key={`recent:${term}`}
                      type="button"
                      onClick={() => {
                        setQuery(active ? '' : term)
                        inputRef.current?.focus()
                      }}
                      className={cn(
                        'inline-flex max-w-[140px] cursor-pointer items-center gap-1 truncate rounded-md border px-2 py-0.5 text-[11px] font-medium transition-colors',
                        active
                          ? 'border-blue-500/40 bg-blue-500/12 text-blue-700 dark:border-blue-400/40 dark:bg-blue-500/20 dark:text-blue-300'
                          : 'border-zinc-200/90 bg-white text-zinc-700 hover:border-zinc-300 hover:bg-zinc-50 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-zinc-300 dark:hover:border-white/[0.16] dark:hover:bg-white/[0.08]',
                      )}
                    >
                      <span className="truncate">{maskText(term)}</span>
                    </button>
                  )
                })}
                <button
                  type="button"
                  onClick={clearRecentQueries}
                  className="cursor-pointer rounded px-1 py-0.5 text-[10px] text-zinc-400 transition-colors hover:bg-zinc-200/60 hover:text-zinc-700 dark:text-zinc-500 dark:hover:bg-white/[0.06] dark:hover:text-zinc-200"
                >
                  清空
                </button>
                {quickChips.length > 0 && (
                  <span className="mx-0.5 h-3 w-px bg-zinc-200 dark:bg-white/[0.09]" />
                )}
              </>
            )}

            {quickChips.map((chip) => {
              const active = query.trim().toLowerCase() === chip.value.toLowerCase()
              const ChipIcon =
                chip.kind === 'country'
                  ? Globe2
                  : chip.kind === 'carrier'
                    ? Route
                    : Layers
              return (
                <button
                  key={chip.key}
                  type="button"
                  onClick={() => {
                    setQuery(active ? '' : chip.value)
                    inputRef.current?.focus()
                  }}
                  className={cn(
                    'inline-flex cursor-pointer items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium transition-colors',
                    active
                      ? 'border-blue-500/40 bg-blue-500/12 text-blue-700 dark:border-blue-400/40 dark:bg-blue-500/20 dark:text-blue-300'
                      : 'border-zinc-200/85 bg-white text-zinc-600 hover:border-zinc-300 hover:text-zinc-950 dark:border-white/[0.08] dark:bg-[#18181C] dark:text-zinc-300 dark:hover:border-white/[0.16] dark:hover:text-white',
                  )}
                >
                  <ChipIcon
                    className="h-2.5 w-2.5 shrink-0 opacity-65"
                    strokeWidth={1.75}
                  />
                  <span>{chip.label}</span>
                </button>
              )
            })}
          </div>
        )}

        <div ref={listRef} className="max-h-[54vh] overflow-y-auto px-2 py-2">
          {sections.length === 0 ? (
            <div className="px-4 py-10 text-center text-[12.5px] text-zinc-400 dark:text-zinc-500">
              未找到匹配「{query}」的服务器、探针或操作
            </div>
          ) : (
            <div className="flex flex-col gap-2.5">
              {sections.map((section) => (
                <div key={section.group}>
                  <div className="px-2.5 pb-1 text-[10.5px] font-semibold tracking-wide text-zinc-400 dark:text-zinc-500">
                    {GROUP_LABELS[section.group]}
                  </div>
                  <div className="flex flex-col gap-0.5">
                    {section.entries.map(({ item, flatIndex }) => {
                      const active = flatIndex === activeIndex
                      const Icon = item.icon
                      return (
                        <button
                          key={item.id}
                          type="button"
                          data-palette-idx={flatIndex}
                          onMouseEnter={() => setActiveIndex(flatIndex)}
                          onClick={() => {
                            if (query.trim()) {
                              recordRecentQuery(query)
                            }
                            item.onSelect()
                            onClose()
                          }}
                          className={cn(
                            'flex w-full cursor-pointer items-center justify-between gap-3 rounded-xl px-2.5 py-2 text-left transition-colors',
                            active
                              ? 'bg-zinc-100 text-zinc-950 dark:bg-white/[0.08] dark:text-white'
                              : 'text-zinc-700 hover:bg-zinc-100/70 dark:text-zinc-300 dark:hover:bg-white/[0.05]',
                          )}
                        >
                          <div className="flex min-w-0 flex-1 items-center gap-2.5">
                            {Icon ? (
                              <span
                                className={cn(
                                  'flex h-7 w-7 shrink-0 items-center justify-center rounded-lg border',
                                  active
                                    ? 'border-zinc-300/90 bg-white text-zinc-900 dark:border-white/[0.14] dark:bg-[#1E1E24] dark:text-zinc-100'
                                    : 'border-zinc-200/80 bg-zinc-50 text-zinc-500 dark:border-white/[0.07] dark:bg-white/[0.03] dark:text-zinc-400',
                                )}
                              >
                                <Icon className="h-3.5 w-3.5" strokeWidth={1.75} />
                              </span>
                            ) : (
                              <div className="flex shrink-0 items-center gap-1.5">
                                <span
                                  className={cn(
                                    'h-1.5 w-1.5 rounded-full',
                                    item.statusDot === 'emerald'
                                      ? 'bg-emerald-500'
                                      : item.statusDot === 'rose'
                                        ? 'bg-rose-500'
                                        : 'bg-zinc-400/70 dark:bg-zinc-600',
                                  )}
                                />
                                {item.countryCode ? (
                                  <CountryBadge
                                    code={item.countryCode}
                                    labelMode="zh"
                                    size="xs"
                                  />
                                ) : (
                                  <Server className="h-3.5 w-3.5 text-zinc-400" />
                                )}
                              </div>
                            )}

                            <div className="min-w-0 flex-1">
                              <div className="truncate text-[13px] font-medium">
                                {item.title}
                              </div>
                              {item.subtitle && (
                                <div className="mt-0.5 truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                                  {item.subtitle}
                                </div>
                              )}
                            </div>
                          </div>

                          <div className="flex shrink-0 items-center gap-2">
                            {item.latencyMs !== undefined && item.latencyMs > 0 && (
                              <span
                                className={cn(
                                  'num-tabular font-mono-code text-[11.5px] font-semibold',
                                  getLatencyColorClass(item.latencyMs),
                                )}
                              >
                                {formatMs(item.latencyMs)}
                              </span>
                            )}
                            {item.badge && (
                              <Badge tone="neutral" size="xs">
                                {item.badge}
                              </Badge>
                            )}
                            {active && (
                              <CornerDownLeft className="h-3.5 w-3.5 text-zinc-400 dark:text-zinc-500" />
                            )}
                          </div>
                        </button>
                      )
                    })}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="flex items-center justify-between border-t border-zinc-200/80 bg-[#FBFBFD] px-4 py-2 text-[11px] text-zinc-500 dark:border-white/[0.07] dark:bg-[#0F0F12] dark:text-zinc-400">
          <div className="flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded border border-zinc-200/90 bg-white px-1 py-[1px] font-mono-code text-[10px] dark:border-white/[0.09] dark:bg-white/[0.05]">
                ↑↓
              </kbd>
              <span>选择</span>
            </span>
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded border border-zinc-200/90 bg-white px-1 py-[1px] font-mono-code text-[10px] dark:border-white/[0.09] dark:bg-white/[0.05]">
                Enter
              </kbd>
              <span>直达</span>
            </span>
          </div>
          <span className="num-tabular text-[10.5px] text-zinc-400 dark:text-zinc-500">
            {servers.length} 台服务器 · {probes.length} 探针 · {agents.length} 主机
          </span>
        </div>
      </div>
    </div>,
    document.body,
  )
}
