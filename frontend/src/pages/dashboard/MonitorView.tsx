import {
  Fragment,
  useCallback,
  useEffect,
  useMemo,
  useState,
  type CSSProperties,
} from 'react'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  FileBarChart2,
  Globe,
  LayoutGrid,
  List,
  Lock,
  Radio,
  Server,
  ShieldCheck,
} from 'lucide-react'
import {
  Area,
  Bar,
  CartesianGrid,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api } from '../../api/client'
import { CountryBadge } from '../../components/CountryBadge'
import {
  SearchSuggestInput,
  type SearchSuggestionItem,
} from '../../components/SearchSuggestInput'
import { StabilitySparkline } from '../../components/StabilitySparkline'
import {
  Badge,
  Button,
  EmptyState,
  FieldSelect,
  KpiTile,
  SegmentedControl,
  SurfaceCard,
  cn,
} from '../../components/ui'
import type {
  AggregatedServerView,
  DashboardMonitorResponse,
  ThemeMode,
  TimeRange,
} from '../../types/api'
import {
  extractErrorMessage,
  formatMs,
  formatTimeAxis,
  getAlertEventMeta,
  getLatencyColorClass,
  getLossColorClass,
  getScoreColorClass,
  getStabilityGradeMeta,
  getUptimeColorClass,
} from '../../utils/format'
import { formatCountryPathZh, getCountryNameZh } from '../../utils/geoCoords'
import { usePrivacy } from '../../utils/privacy'
import {
  aggregateByRegion,
  buildRegionSelectOptions,
  formatSubRegionLabel,
  formatSubRegionsPreview,
  resolveRegionKey,
} from '../../utils/regionAggregate'

interface MonitorViewProps {
  probeId: string
  theme: ThemeMode
  refreshNonce: number
  authenticated?: boolean
  onOpenReport: () => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type MonitorDisplayMode = 'list' | 'card'
type GroupViewMode = 'flat' | 'region'

const MONITOR_DISPLAY_STORAGE_KEY = 'owncore-ping-monitor-display'

export function MonitorView({
  probeId,
  theme,
  refreshNonce,
  authenticated = false,
  onOpenReport,
  onNotify,
}: MonitorViewProps) {
  const { maskHost, maskIP, maskIpPort, maskText, privacyMode } = usePrivacy()
  const [range, setRange] = useState<TimeRange>('6h')
  const [focusedServerId, setFocusedServerId] = useState<string>('')
  const [countryFilter, setCountryFilter] = useState<string>('ALL')
  const [groupByRegion, setGroupByRegion] = useState<boolean>(false)
  const [data, setData] = useState<DashboardMonitorResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [tableSearch, setTableSearch] = useState('')
  const [displayMode, setDisplayMode] = useState<MonitorDisplayMode>(() => {
    if (typeof window === 'undefined') return 'list'
    return window.localStorage.getItem(MONITOR_DISPLAY_STORAGE_KEY) === 'card'
      ? 'card'
      : 'list'
  })

  const countryParam = countryFilter === 'ALL' ? '' : countryFilter

  const handleChangeDisplayMode = (next: MonitorDisplayMode) => {
    setDisplayMode(next)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(MONITOR_DISPLAY_STORAGE_KEY, next)
    }
  }

  useEffect(() => {
    let cancelled = false
    setLoading((prev) => prev || data === null)
    api
      .getMonitorData(probeId, range, focusedServerId, countryParam)
      .then((res) => {
        if (!cancelled) setData(res)
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载实时监控数据失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [probeId, range, focusedServerId, countryParam, refreshNonce, authenticated, onNotify])

  const allServers = data?.servers ?? []

  const regionBuckets = useMemo(
    () =>
      aggregateByRegion(allServers, (s) => ({
        entryCountry: s.entryCountry,
        entryCountryName: s.entryCountryName,
        entryCity: s.entryCity,
        resolvedIp: s.resolvedIp,
        reachable: s.reachable,
        latencyMs: s.tcpAvgMs || s.effectiveMs,
        p95Ms: s.tcpMaxMs || s.effectiveMs,
        lossPct: s.effectiveLossPct,
        uptimePct: s.uptimePct24h,
        score: s.stabilityScore,
      })),
    [allServers],
  )

  useEffect(() => {
    if (
      countryFilter !== 'ALL' &&
      regionBuckets.length > 0 &&
      !regionBuckets.some((b) => b.key === countryFilter)
    ) {
      setCountryFilter('ALL')
    }
  }, [countryFilter, regionBuckets])

  const countrySelectOptions = useMemo(
    () => buildRegionSelectOptions(regionBuckets),
    [regionBuckets],
  )

  const activeRegionBucket = useMemo(
    () =>
      countryFilter === 'ALL'
        ? null
        : regionBuckets.find((b) => b.key === countryFilter) ?? null,
    [countryFilter, regionBuckets],
  )

  const handleSelectCountry = useCallback(
    (nextCountry: string) => {
      setCountryFilter(nextCountry)
      if (nextCountry !== 'ALL' && focusedServerId) {
        const focused = allServers.find((s) => s.server.id === focusedServerId)
        if (focused) {
          const rk = resolveRegionKey(
            focused.entryCountry,
            focused.entryCountryName,
            focused.resolvedIp,
          ).key
          if (rk !== nextCountry) {
            setFocusedServerId('')
          }
        }
      }
    },
    [focusedServerId, allServers],
  )

  const focusedServer: AggregatedServerView | null = useMemo(() => {
    if (!focusedServerId) return null
    return allServers.find((s) => s.server.id === focusedServerId) ?? null
  }, [allServers, focusedServerId])

  const allServersOverview = useMemo(() => {
    let online = 0
    let latSum = 0
    let latCnt = 0
    for (const s of allServers) {
      if (s.reachable) online += 1
      const lat = s.tcpAvgMs || s.effectiveMs
      if (lat > 0 && Number.isFinite(lat)) {
        latSum += lat
        latCnt += 1
      }
    }
    return {
      total: allServers.length,
      online,
      avgLatencyMs: latCnt > 0 ? latSum / latCnt : 0,
    }
  }, [allServers])

  const countryScopedServers = useMemo(() => {
    if (countryFilter === 'ALL') return allServers
    return allServers.filter(
      (s) =>
        resolveRegionKey(s.entryCountry, s.entryCountryName, s.resolvedIp)
          .key === countryFilter,
    )
  }, [allServers, countryFilter])

  const chartData = useMemo(() => {
    return (data?.timeline ?? []).map((pt) => ({
      tsUnix: pt.tsUnix,
      time: formatTimeAxis(pt.tsUnix || pt.timestamp, range),
      avgMs: pt.reachable || pt.avgMs > 0 ? Number(pt.avgMs.toFixed(1)) : null,
      peakMs:
        pt.reachable || pt.p95Ms || pt.maxMs
          ? Number(
              ((focusedServer ? pt.maxMs : pt.p95Ms || pt.maxMs) || 0).toFixed(
                1,
              ),
            )
          : null,
      lossPct: Number((pt.lossPct ?? 0).toFixed(1)),
      jitterMs: Number((pt.jitterMs ?? 0).toFixed(1)),
      onlineCount: pt.onlineCount ?? 0,
      totalCount: pt.totalCount ?? 0,
    }))
  }, [data, focusedServer, range])

  const searchSuggestions = useMemo<SearchSuggestionItem[]>(() => {
    const items: SearchSuggestionItem[] = []
    const cityCounts = new Map<
      string,
      { label: string; countryLabel: string; countryCode: string; count: number }
    >()
    const carrierCounts = new Map<string, number>()
    const groupCounts = new Map<string, number>()

    for (const b of regionBuckets) {
      items.push({
        value: b.label,
        label:
          b.key === 'PRIVATE'
            ? '内网节点'
            : b.key === 'UNKNOWN'
              ? '未识别地区'
              : `${b.label}地区`,
        category: '国家地区',
        sublabel: `${b.onlineCount}/${b.count} 在线 · ${formatMs(b.avgLatencyMs, 0)}`,
        countryCode: b.code,
      })
    }

    for (const s of allServers) {
      const resolved = resolveRegionKey(
        s.entryCountry,
        s.entryCountryName,
        s.resolvedIp,
      )
      const sub = formatSubRegionLabel(s.entryCity, resolved.label)
      if (sub) {
        const cur = cityCounts.get(sub)
        if (cur) {
          cur.count += 1
        } else {
          cityCounts.set(sub, {
            label: sub,
            countryLabel: resolved.label,
            countryCode: resolved.code,
            count: 1,
          })
        }
      }
      const carrier = (s.primaryCarrier ?? '').trim()
      if (carrier) {
        carrierCounts.set(carrier, (carrierCounts.get(carrier) ?? 0) + 1)
      }
      const groupName = (s.server.groupName ?? '').trim()
      if (groupName) {
        groupCounts.set(groupName, (groupCounts.get(groupName) ?? 0) + 1)
      }
    }

    for (const city of cityCounts.values()) {
      items.push({
        value: city.label,
        label: city.label,
        category: '城市区域',
        sublabel: `${city.countryLabel} · ${city.count} 台`,
        countryCode: city.countryCode,
      })
    }

    for (const [carrier, count] of carrierCounts.entries()) {
      items.push({
        value: carrier,
        label: carrier,
        category: '骨干线路',
        sublabel: `${count} 台服务器`,
      })
    }

    for (const [groupName, count] of groupCounts.entries()) {
      items.push({
        value: groupName,
        label: groupName,
        category: '分组',
        sublabel: `${count} 台服务器`,
      })
    }

    for (const s of allServers) {
      const resolved = resolveRegionKey(
        s.entryCountry,
        s.entryCountryName,
        s.resolvedIp,
      )
      const sub = formatSubRegionLabel(s.entryCity, resolved.label)
      const safeName = maskText(s.server.name)
      const safeHost = maskHost(s.server.host)
      items.push({
        value: safeName,
        label: safeName,
        category: '服务器',
        sublabel: `${resolved.label}${sub ? ` · ${sub}` : ''}${safeHost ? ` · ${safeHost}` : ''}`,
        countryCode: resolved.code,
        statusDot: s.reachable ? 'emerald' : 'rose',
      })
    }

    return items
  }, [regionBuckets, allServers, maskHost, maskText])

  const filteredServers = useMemo(() => {
    const q = tableSearch.trim().toLowerCase()
    if (!q) return countryScopedServers
    return countryScopedServers.filter((s) => {
      const ccZh = getCountryNameZh(s.entryCountry, s.entryCountryName)
      const safeName = maskText(s.server.name).toLowerCase()
      const safeHost = maskHost(s.server.host).toLowerCase()
      const safeIp = maskIP(s.resolvedIp).toLowerCase()
      return (
        safeName.includes(q) ||
        s.server.name.toLowerCase().includes(q) ||
        (s.server.groupName ?? '').toLowerCase().includes(q) ||
        safeHost.includes(q) ||
        safeIp.includes(q) ||
        (!privacyMode && s.server.host.toLowerCase().includes(q)) ||
        (!privacyMode && (s.resolvedIp ?? '').toLowerCase().includes(q)) ||
        ccZh.toLowerCase().includes(q) ||
        (s.entryCity ?? '').toLowerCase().includes(q) ||
        (s.primaryCarrier ?? '').toLowerCase().includes(q) ||
        (s.carrierTags ?? []).some((tag) => tag.toLowerCase().includes(q))
      )
    })
  }, [countryScopedServers, tableSearch, maskHost, maskIP, maskText, privacyMode])

  const groupedFilteredBuckets = useMemo(
    () =>
      groupByRegion
        ? aggregateByRegion(filteredServers, (s) => ({
            entryCountry: s.entryCountry,
            entryCountryName: s.entryCountryName,
            entryCity: s.entryCity,
            resolvedIp: s.resolvedIp,
            reachable: s.reachable,
            latencyMs: s.tcpAvgMs || s.effectiveMs,
            p95Ms: s.tcpMaxMs || s.effectiveMs,
            lossPct: s.effectiveLossPct,
            uptimePct: s.uptimePct24h,
            score: s.stabilityScore,
          }))
        : [],
    [groupByRegion, filteredServers],
  )

  const avgScore = useMemo(() => {
    if (countryScopedServers.length === 0) return 0
    return (
      countryScopedServers.reduce((acc, s) => acc + s.stabilityScore, 0) /
      countryScopedServers.length
    )
  }, [countryScopedServers])

  const overallGrade =
    avgScore >= 90
      ? 'excellent'
      : avgScore >= 75
        ? 'good'
        : avgScore >= 55
          ? 'fair'
          : 'poor'

  const isDark = theme === 'dark'
  const gridStroke = isDark ? 'rgba(255,255,255,0.06)' : 'rgba(24,24,27,0.07)'
  const axisTickColor = '#71717a'

  if (loading && !data) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center text-xs text-zinc-400">
        正在加载实时监控遥测数据...
      </div>
    )
  }

  if (!data || data.servers.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center p-4">
        <EmptyState
          icon={<Radio className="h-5 w-5" strokeWidth={1.65} />}
          title="暂无实时监测采样数据"
          description="请确认已在管理后台添加目标服务器并开启 7×24 持续监测，首轮采样完成后将自动绘制延迟与丢包曲线。"
          className="w-full max-w-xl"
        />
      </div>
    )
  }

  const kpis = data.kpis
  const gradeMeta = getStabilityGradeMeta(overallGrade)
  const alerts = data.recentAlerts ?? []

  const renderServerRow = (s: AggregatedServerView) => {
    const gMeta = getStabilityGradeMeta(s.stabilityGrade)
    const active = focusedServerId === s.server.id
    const pathZh = formatCountryPathZh(s.countryPath)
    const ccZh = getCountryNameZh(s.entryCountry, s.entryCountryName)
    const subRegion = formatSubRegionLabel(s.entryCity, ccZh)
    const sparkPoints = (s.sparkline ?? []).map((ms) => ({
      avgMs: ms,
      reachable: ms > 0,
    }))
    return (
      <tr
        key={s.server.id}
        onClick={() =>
          setFocusedServerId((cur) => (cur === s.server.id ? '' : s.server.id))
        }
        className={cn(
          'cursor-pointer transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]',
          active &&
            'bg-blue-500/[0.07] shadow-[inset_3px_0_0_#3b82f6] dark:bg-blue-500/[0.11]',
        )}
      >
        <td className="px-3 py-1.5">
          <div className="flex min-w-0 items-center gap-1.5">
            <span
              className={cn(
                'h-2 w-2 shrink-0 rounded-full',
                s.reachable ? 'bg-emerald-500' : 'bg-rose-500',
              )}
            />
            <span className="max-w-[160px] truncate font-medium text-zinc-900 dark:text-zinc-100">
              {maskText(s.server.name)}
            </span>
            {authenticated && s.server.hidden && (
              <Badge
                tone="violet"
                size="xs"
                title="仅管理员登录后可见，未登录访客不可见"
              >
                <Lock className="h-2.5 w-2.5" />
                <span>私密</span>
              </Badge>
            )}
          </div>
          <div className="truncate pl-3.5 font-mono-code text-[10px] text-zinc-400 dark:text-zinc-500">
            {maskHost(s.server.host)}
            {s.resolvedIp
              ? ` · ${maskIpPort(s.resolvedIp, s.server.tcpPort)}`
              : ''}
          </div>
        </td>
        <td className="px-2 py-1.5">
          <div className="flex flex-col items-start gap-0.5">
            <CountryBadge
              code={s.entryCountry}
              fallbackName={s.entryCountryName}
              labelMode="zh"
              size="xs"
            />
            {subRegion && (
              <span
                title={subRegion}
                className="max-w-[92px] truncate text-[10px] text-zinc-400 dark:text-zinc-500"
              >
                {subRegion}
              </span>
            )}
          </div>
        </td>
        <td className="num-tabular px-2 py-1.5">
          <div className="flex items-center gap-1.5">
            <span
              className={cn(
                'font-mono-code text-[12px] font-semibold',
                gMeta.textClass,
              )}
            >
              {s.stabilityScore.toFixed(1)}
            </span>
            <Badge tone={gMeta.badgeTone} size="xs">
              {gMeta.short}
            </Badge>
          </div>
        </td>
        <td className="num-tabular px-2 py-1.5">
          <span className={cn('font-semibold', getUptimeColorClass(s.uptimePct24h))}>
            {s.uptimePct24h.toFixed(2)}%
          </span>
        </td>
        <td className="num-tabular px-2 py-1.5">
          {s.reachable ? (
            <span
              className={cn(
                'font-semibold',
                getLatencyColorClass(s.tcpAvgMs || s.effectiveMs),
              )}
            >
              {formatMs(s.tcpAvgMs || s.effectiveMs, 1)}
            </span>
          ) : (
            <Badge tone="rose" size="xs">
              超时
            </Badge>
          )}
        </td>
        <td className="num-tabular px-2 py-1.5">
          <span className={getLatencyColorClass(s.icmpAvgMs)}>
            {formatMs(s.icmpAvgMs, 1)}
          </span>
        </td>
        <td className="num-tabular px-2 py-1.5 text-zinc-600 dark:text-zinc-300">
          {s.effectiveJitterMs.toFixed(1)}ms
        </td>
        <td className="num-tabular px-2 py-1.5">
          <span className={cn('font-semibold', getLossColorClass(s.effectiveLossPct))}>
            {s.effectiveLossPct.toFixed(1)}%
          </span>
        </td>
        <td className="px-2 py-1.5">
          <StabilitySparkline points={sparkPoints} grade={s.stabilityGrade} />
        </td>
        <td className="px-2.5 py-1.5">
          <div className="flex flex-wrap items-center gap-1">
            {s.isDetour && (
              <Badge tone="amber" size="xs">
                绕路
              </Badge>
            )}
            {s.primaryCarrier && (
              <Badge tone="neutral" size="xs">
                {s.primaryCarrier}
              </Badge>
            )}
            {pathZh && (
              <span className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                {pathZh}
              </span>
            )}
          </div>
        </td>
      </tr>
    )
  }

  const renderServerCard = (s: AggregatedServerView, idx: number) => {
    const gMeta = getStabilityGradeMeta(s.stabilityGrade)
    const active = focusedServerId === s.server.id
    const pathZh = formatCountryPathZh(s.countryPath)
    const ccZh = getCountryNameZh(s.entryCountry, s.entryCountryName)
    const subRegion = formatSubRegionLabel(s.entryCity, ccZh)
    const sparkPoints = (s.sparkline ?? []).map((ms) => ({
      avgMs: ms,
      reachable: ms > 0,
    }))
    return (
      <div
        key={s.server.id}
        role="button"
        tabIndex={0}
        style={
          {
            '--stagger-index': Math.min(idx, 12),
          } as CSSProperties
        }
        onClick={() =>
          setFocusedServerId((cur) => (cur === s.server.id ? '' : s.server.id))
        }
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            setFocusedServerId((cur) => (cur === s.server.id ? '' : s.server.id))
          }
        }}
        className={cn(
          'stagger-item card-interactive flex cursor-pointer flex-col gap-2.5 rounded-xl border p-3 text-left shadow-[0_1px_2px_rgba(15,23,42,0.04)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500/35 dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]',
          active
            ? 'border-blue-500/55 bg-blue-500/[0.05] ring-1 ring-blue-500/25 dark:border-blue-500/50 dark:bg-blue-500/[0.09]'
            : 'border-zinc-200/90 bg-white dark:border-white/[0.08] dark:bg-[#141418]',
        )}
      >
        {/* Card Header */}
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-1.5">
              <span
                className={cn(
                  'h-2 w-2 shrink-0 rounded-full',
                  s.reachable ? 'bg-emerald-500' : 'bg-rose-500',
                )}
              />
              <h3 className="truncate text-[12.5px] font-semibold text-zinc-950 dark:text-zinc-50">
                {maskText(s.server.name)}
              </h3>
              {authenticated && s.server.hidden && (
                <Badge
                  tone="violet"
                  size="xs"
                  title="仅管理员登录后可见，未登录访客不可见"
                >
                  <Lock className="h-2.5 w-2.5" />
                  <span>私密</span>
                </Badge>
              )}
              {active && (
                <Badge tone="accent" size="xs">
                  曲线聚焦
                </Badge>
              )}
            </div>
            <div className="mt-1 flex items-center gap-1.5 text-[10.5px] text-zinc-400 dark:text-zinc-500">
              <CountryBadge
                code={s.entryCountry}
                fallbackName={s.entryCountryName}
                labelMode="zh"
                size="xs"
              />
              {subRegion && (
                <span className="shrink-0 text-[10px] text-zinc-500 dark:text-zinc-400">
                  {subRegion}
                </span>
              )}
              <span className="truncate font-mono-code text-[10px]">
                {maskHost(s.server.host)}
                {s.resolvedIp
                  ? ` · ${maskIpPort(s.resolvedIp, s.server.tcpPort)}`
                  : ''}
              </span>
            </div>
          </div>

          <div className="num-tabular flex shrink-0 items-center gap-1.5">
            <span
              className={cn(
                'font-mono-code text-[13px] font-semibold',
                gMeta.textClass,
              )}
            >
              {s.stabilityScore.toFixed(1)}
            </span>
            <Badge tone={gMeta.badgeTone} size="xs">
              {gMeta.short}
            </Badge>
          </div>
        </div>

        {/* 4-Column Metrics Inset Grid */}
        <div className="num-tabular grid grid-cols-2 gap-x-2.5 gap-y-2 rounded-lg border border-zinc-200/75 bg-[#F4F4F6]/70 px-2.5 py-2 sm:grid-cols-4 dark:border-white/[0.06] dark:bg-[#18181C]/85">
          <div className="min-w-0">
            <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
              TCPing
            </div>
            <div className="mt-0.5 truncate">
              {s.reachable ? (
                <span
                  className={cn(
                    'font-mono-code text-[11.5px] font-semibold',
                    getLatencyColorClass(s.tcpAvgMs || s.effectiveMs),
                  )}
                >
                  {formatMs(s.tcpAvgMs || s.effectiveMs, 1)}
                </span>
              ) : (
                <Badge tone="rose" size="xs">
                  超时
                </Badge>
              )}
            </div>
          </div>

          <div className="min-w-0">
            <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
              ICMP
            </div>
            <div
              className={cn(
                'mt-0.5 truncate font-mono-code text-[11.5px] font-medium',
                getLatencyColorClass(s.icmpAvgMs),
              )}
            >
              {formatMs(s.icmpAvgMs, 1)}
            </div>
          </div>

          <div className="min-w-0">
            <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
              丢包 / 抖动
            </div>
            <div className="mt-0.5 flex items-baseline gap-1 truncate font-mono-code text-[11.5px]">
              <span
                className={cn(
                  'font-semibold',
                  getLossColorClass(s.effectiveLossPct),
                )}
              >
                {s.effectiveLossPct.toFixed(1)}%
              </span>
              <span className="text-[10px] text-zinc-400 dark:text-zinc-500">
                {s.effectiveJitterMs.toFixed(1)}ms
              </span>
            </div>
          </div>

          <div className="min-w-0 sm:text-right">
            <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
              24h 可用
            </div>
            <div
              className={cn(
                'mt-0.5 truncate font-mono-code text-[11.5px] font-semibold',
                getUptimeColorClass(s.uptimePct24h),
              )}
            >
              {s.uptimePct24h.toFixed(2)}%
            </div>
          </div>
        </div>

        {/* Card Footer: Route & Carrier + Sparkline */}
        <div className="mt-auto flex items-center justify-between gap-2 border-t border-zinc-200/70 pt-2 dark:border-white/[0.06]">
          <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
            {s.isDetour && (
              <Badge tone="amber" size="xs">
                绕路
              </Badge>
            )}
            {s.primaryCarrier && (
              <Badge tone="neutral" size="xs">
                {s.primaryCarrier}
              </Badge>
            )}
            {pathZh ? (
              <span className="truncate text-[10.5px] text-zinc-500 dark:text-zinc-400">
                {pathZh}
              </span>
            ) : !s.primaryCarrier && !s.isDetour ? (
              <span className="text-[10.5px] text-zinc-400 dark:text-zinc-500">
                暂无路由记录
              </span>
            ) : null}
          </div>
          <div className="shrink-0">
            <StabilitySparkline
              points={sparkPoints}
              grade={s.stabilityGrade}
              width={76}
              height={22}
            />
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className="page-enter flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto pr-0.5 lg:overflow-hidden lg:pr-0">
      {/* Row 1: Read-Only Live Policy Strip */}
      <SurfaceCard
        padding="sm"
        tone={data.monitoringEnabled ? 'success' : 'subtle'}
        className="shrink-0"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-[240px] flex-1 items-center gap-3">
            <div
              className={cn(
                'relative flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border',
                data.monitoringEnabled
                  ? 'border-emerald-500/30 bg-emerald-500/12 text-emerald-600 dark:text-emerald-400'
                  : 'border-zinc-300/80 bg-zinc-200/70 text-zinc-500 dark:border-white/[0.1] dark:bg-white/[0.06] dark:text-zinc-400',
              )}
            >
              {data.monitoringEnabled && (
                <span className="radar-ping absolute inset-0 rounded-xl border border-emerald-500/45" />
              )}
              <Radio className="h-4 w-4" strokeWidth={1.75} />
            </div>
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[13px] font-semibold text-zinc-950 dark:text-zinc-50">
                  {data.monitoringEnabled
                    ? '7×24 后台持续监测运行中'
                    : '后台持续监测已暂停'}
                </span>
                <Badge
                  tone={data.monitoringEnabled ? 'emerald' : 'neutral'}
                  dot
                  size="xs"
                  className="num-tabular"
                >
                  每 {data.policy.probeIntervalSec} 秒探测
                </Badge>
                <Badge tone="neutral" size="xs" className="num-tabular">
                  每轮 {data.policy.samplesPerRound} 次采样
                </Badge>
                <Badge tone="neutral" size="xs" className="num-tabular">
                  每 {data.policy.routeCheckEvery} 轮路由追踪
                </Badge>
                <Badge tone="neutral" size="xs" className="num-tabular">
                  并发 {data.policy.concurrency} · 超时 {data.policy.timeoutSec}s
                </Badge>
              </div>
              <p className="mt-0.5 text-[11.5px] text-zinc-600 sm:truncate dark:text-zinc-400">
                探测启停与采样策略由管理后台统一调度下发至主控与全部远端探针；公开监控页仅展示只读实时遥测。
              </p>
            </div>
          </div>

          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <SegmentedControl<TimeRange>
              size="xs"
              value={range}
              onChange={setRange}
              options={[
                { value: '1h', label: '1h' },
                { value: '6h', label: '6h' },
                { value: '24h', label: '24h' },
                { value: '7d', label: '7d' },
                { value: '30d', label: '30d' },
              ]}
            />
            <Button variant="secondary" size="xs" onClick={onOpenReport}>
              <FileBarChart2 className="h-3.5 w-3.5" />
              <span>稳定性汇报</span>
            </Button>
          </div>
        </div>
      </SurfaceCard>

      {/* Row 2: 5 KPI Summary Tiles */}
      <div className="grid shrink-0 grid-cols-2 gap-2 lg:grid-cols-5">
        <KpiTile
          label={
            activeRegionBucket
              ? `在线服务器 · ${activeRegionBucket.label}`
              : '在线服务器'
          }
          value={`${kpis.onlineServers}/${kpis.totalServers}`}
          sub={
            activeRegionBucket
              ? `地区聚合 · 窗口 ${range}`
              : `时间窗口 ${range}`
          }
          tone={
            kpis.onlineServers === kpis.totalServers
              ? 'emerald'
              : kpis.onlineServers > 0
                ? 'amber'
                : 'rose'
          }
          icon={<Server className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="综合可用率"
          value={`${kpis.avgUptimePct.toFixed(2)}%`}
          sub={
            activeRegionBucket
              ? `${activeRegionBucket.label} 窗口平均连通率`
              : '窗口内平均连通率'
          }
          tone={
            kpis.avgUptimePct >= 99
              ? 'emerald'
              : kpis.avgUptimePct >= 95
                ? 'accent'
                : kpis.avgUptimePct >= 88
                  ? 'amber'
                  : 'rose'
          }
          icon={<CheckCircle2 className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="平均 / P95 延迟"
          value={formatMs(kpis.avgLatencyMs, 1)}
          sub={`P95 尾部 ${formatMs(kpis.p95LatencyMs, 1)}`}
          tone={
            kpis.avgLatencyMs <= 80
              ? 'emerald'
              : kpis.avgLatencyMs <= 160
                ? 'accent'
                : 'amber'
          }
          icon={<Activity className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="综合丢包与告警"
          value={`${kpis.avgLossPct.toFixed(2)}%`}
          sub={`近期告警记录 ${kpis.activeAlerts} 条`}
          tone={
            kpis.avgLossPct <= 0.5
              ? 'emerald'
              : kpis.avgLossPct <= 3
                ? 'amber'
                : 'rose'
          }
          icon={<AlertTriangle className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="综合稳定性评分"
          value={`${avgScore.toFixed(1)} 分`}
          sub={`评级：${gradeMeta.label}`}
          tone={
            overallGrade === 'excellent'
              ? 'emerald'
              : overallGrade === 'good'
                ? 'accent'
                : overallGrade === 'fair'
                  ? 'amber'
                  : 'rose'
          }
          icon={<ShieldCheck className="h-3.5 w-3.5" />}
          onClick={onOpenReport}
        />
      </div>

      {/* Region Aggregation Strip (Compact Scrollable Horizontal Pills) */}
      {regionBuckets.length > 0 && (
        <div
          aria-label="国家地区聚合筛选"
          className="flex shrink-0 items-center gap-1.5 overflow-x-auto pb-0.5"
        >
          <button
            type="button"
            onClick={() => handleSelectCountry('ALL')}
            className={cn(
              'num-tabular inline-flex h-8 shrink-0 cursor-pointer items-center gap-2 rounded-xl border px-2.5 text-[11.5px] transition-all duration-150',
              countryFilter === 'ALL'
                ? 'border-blue-500/50 bg-blue-500/[0.08] text-blue-700 ring-1 ring-blue-500/25 dark:border-blue-400/50 dark:bg-blue-500/[0.12] dark:text-blue-200'
                : 'border-zinc-200/90 bg-white text-zinc-600 hover:border-zinc-300 hover:text-zinc-950 dark:border-white/[0.08] dark:bg-[#111114] dark:text-zinc-300 dark:hover:border-white/[0.16] dark:hover:text-zinc-100',
            )}
          >
            <Globe className="h-3.5 w-3.5 shrink-0 opacity-75" strokeWidth={1.65} />
            <span className="font-medium">全部地区</span>
            <span className="font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
              {allServersOverview.online}/{allServersOverview.total}
            </span>
            {allServersOverview.avgLatencyMs > 0 && (
              <span
                className={cn(
                  'font-mono-code text-[11px] font-medium',
                  getLatencyColorClass(allServersOverview.avgLatencyMs),
                )}
              >
                {formatMs(allServersOverview.avgLatencyMs, 0)}
              </span>
            )}
          </button>

          {regionBuckets.map((b) => {
            const active = countryFilter === b.key
            const subPreview = formatSubRegionsPreview(b.subRegions, 2)
            return (
              <button
                key={b.key}
                type="button"
                title={
                  subPreview
                    ? `${b.label}（${subPreview}） · 在线 ${b.onlineCount}/${b.count} · 均延迟 ${formatMs(b.avgLatencyMs, 1)} · 均分 ${b.avgScore.toFixed(1)}`
                    : `${b.label} · 在线 ${b.onlineCount}/${b.count} · 均延迟 ${formatMs(b.avgLatencyMs, 1)} · 均分 ${b.avgScore.toFixed(1)}`
                }
                onClick={() =>
                  handleSelectCountry(active ? 'ALL' : b.key)
                }
                className={cn(
                  'num-tabular inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl border px-2.5 text-[11.5px] transition-all duration-150',
                  active
                    ? 'border-blue-500/50 bg-blue-500/[0.08] ring-1 ring-blue-500/25 dark:border-blue-400/50 dark:bg-blue-500/[0.12]'
                    : 'border-zinc-200/90 bg-white hover:border-zinc-300 dark:border-white/[0.08] dark:bg-[#111114] dark:hover:border-white/[0.16]',
                )}
              >
                <CountryBadge
                  code={b.code}
                  fallbackName={b.label}
                  labelMode="zh"
                  size="xs"
                />
                <span
                  className={cn(
                    'font-mono-code text-[11px] font-medium',
                    b.onlineCount === b.count
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : b.onlineCount > 0
                        ? 'text-amber-600 dark:text-amber-400'
                        : 'text-rose-600 dark:text-rose-400',
                  )}
                >
                  {b.onlineCount}/{b.count}
                </span>
                <span className="text-zinc-300 dark:text-white/[0.12]">·</span>
                <span
                  className={cn(
                    'font-mono-code text-[11px] font-medium',
                    getLatencyColorClass(b.avgLatencyMs),
                  )}
                >
                  {formatMs(b.avgLatencyMs, 0)}
                </span>
                <span
                  className={cn(
                    'font-mono-code text-[10.5px]',
                    getScoreColorClass(b.avgScore),
                  )}
                >
                  {b.avgScore.toFixed(0)}分
                </span>
              </button>
            )
          })}
        </div>
      )}

      {/* Row 3: ComposedChart (8 cols) + Alert Event Feed (4 cols) */}
      <div className="grid shrink-0 grid-cols-1 gap-2 lg:min-h-[195px] lg:flex-[0.92] lg:shrink lg:basis-0 lg:grid-cols-12">
        <SurfaceCard
          padding="none"
          className="flex h-[235px] min-h-0 flex-col overflow-hidden lg:col-span-8 lg:h-auto"
        >
          <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3.5 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <Activity className="h-3.5 w-3.5 shrink-0 text-blue-500" />
              <span className="truncate text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                {focusedServer
                  ? `${maskText(focusedServer.server.name)} · 延迟与丢包曲线 (${range})`
                  : activeRegionBucket
                    ? `${activeRegionBucket.label} · 延迟与丢包聚合曲线 (${range})`
                    : `全局平均/P95 延迟与丢包复合曲线 (${range})`}
              </span>
              {authenticated && focusedServer?.server.hidden && (
                <Badge
                  tone="violet"
                  size="xs"
                  title="仅管理员登录后可见，未登录访客不可见"
                >
                  <Lock className="h-2.5 w-2.5" />
                  <span>私密</span>
                </Badge>
              )}
              {activeRegionBucket && (
                <Badge tone="accent" dot size="xs" className="num-tabular">
                  地区聚合：{activeRegionBucket.label} ({activeRegionBucket.count} 台)
                </Badge>
              )}
              {focusedServer ? (
                <button
                  type="button"
                  onClick={() => setFocusedServerId('')}
                  className="cursor-pointer rounded-md border border-blue-500/25 bg-blue-500/10 px-1.5 py-0.5 text-[10.5px] font-medium text-blue-700 hover:bg-blue-500/18 dark:text-blue-300"
                >
                  {activeRegionBucket
                    ? `返回${activeRegionBucket.label}聚合`
                    : '返回全局汇总'}
                </button>
              ) : activeRegionBucket ? (
                <button
                  type="button"
                  onClick={() => handleSelectCountry('ALL')}
                  className="cursor-pointer rounded-md border border-blue-500/25 bg-blue-500/10 px-1.5 py-0.5 text-[10.5px] font-medium text-blue-700 hover:bg-blue-500/18 dark:text-blue-300"
                >
                  返回全局汇总
                </button>
              ) : null}
            </div>
            <div className="flex items-center gap-3 text-[10.5px] text-zinc-500 dark:text-zinc-400">
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-full bg-blue-500" />
                平均延迟
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-full bg-amber-500" />
                {focusedServer ? '峰值延迟' : 'P95 延迟'}
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-sm bg-rose-500/75" />
                丢包率 %
              </span>
            </div>
          </div>

          <div className="min-h-0 flex-1 px-2 py-2">
            {chartData.length === 0 ? (
              <div className="flex h-full items-center justify-center text-xs text-zinc-400">
                所选时间窗口暂无采样点
              </div>
            ) : (
              <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                <ComposedChart
                  data={chartData}
                  margin={{ top: 6, right: 8, left: -12, bottom: 0 }}
                >
                  <defs>
                    <linearGradient id="monAvgGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop
                        offset="0%"
                        stopColor="#3b82f6"
                        stopOpacity={isDark ? 0.3 : 0.22}
                      />
                      <stop offset="100%" stopColor="#3b82f6" stopOpacity={0.01} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid
                    strokeDasharray="3 3"
                    stroke={gridStroke}
                    vertical={false}
                  />
                  <XAxis
                    dataKey="time"
                    tick={{ fontSize: 10.5, fill: axisTickColor }}
                    tickLine={false}
                    axisLine={{ stroke: gridStroke }}
                    minTickGap={28}
                  />
                  <YAxis
                    yAxisId="ms"
                    tick={{ fontSize: 10.5, fill: axisTickColor }}
                    tickLine={false}
                    axisLine={false}
                    tickFormatter={(v) => `${v}ms`}
                    width={54}
                  />
                  <YAxis
                    yAxisId="loss"
                    orientation="right"
                    domain={[0, 100]}
                    tick={{ fontSize: 10, fill: axisTickColor }}
                    tickLine={false}
                    axisLine={false}
                    tickFormatter={(v) => `${v}%`}
                    width={38}
                  />
                  <Tooltip
                    content={({ active, payload }) => {
                      if (!active || !payload || payload.length === 0) return null
                      const d = payload[0].payload as (typeof chartData)[number]
                      return (
                        <div className="num-tabular rounded-xl border border-zinc-200/90 bg-white/96 px-3 py-2 text-[11.5px] shadow-lg backdrop-blur-md dark:border-white/[0.1] dark:bg-[#141418]/96">
                          <div className="mb-1 font-mono-code font-semibold text-zinc-900 dark:text-zinc-100">
                            {d.time}
                          </div>
                          <div className="space-y-0.5 text-zinc-600 dark:text-zinc-300">
                            <div className="flex items-center justify-between gap-4">
                              <span>平均延迟</span>
                              <span className="font-mono-code font-semibold text-blue-600 dark:text-blue-400">
                                {d.avgMs !== null ? `${d.avgMs} ms` : '离线'}
                              </span>
                            </div>
                            <div className="flex items-center justify-between gap-4">
                              <span>{focusedServer ? '峰值延迟' : 'P95 延迟'}</span>
                              <span className="font-mono-code font-medium text-amber-600 dark:text-amber-400">
                                {d.peakMs !== null ? `${d.peakMs} ms` : '—'}
                              </span>
                            </div>
                            <div className="flex items-center justify-between gap-4">
                              <span>抖动</span>
                              <span className="font-mono-code">{d.jitterMs} ms</span>
                            </div>
                            <div className="flex items-center justify-between gap-4">
                              <span>丢包率</span>
                              <span
                                className={cn(
                                  'font-mono-code font-semibold',
                                  getLossColorClass(d.lossPct),
                                )}
                              >
                                {d.lossPct}%
                              </span>
                            </div>
                          </div>
                        </div>
                      )
                    }}
                  />
                  <Bar
                    yAxisId="loss"
                    dataKey="lossPct"
                    fill="#f43f5e"
                    fillOpacity={0.38}
                    radius={[2, 2, 0, 0]}
                    maxBarSize={10}
                    isAnimationActive={false}
                  />
                  <Area
                    yAxisId="ms"
                    type="monotone"
                    dataKey="avgMs"
                    stroke="#3b82f6"
                    strokeWidth={2}
                    fill="url(#monAvgGrad)"
                    connectNulls={false}
                    dot={false}
                    isAnimationActive={false}
                  />
                  <Line
                    yAxisId="ms"
                    type="monotone"
                    dataKey="peakMs"
                    stroke="#f59e0b"
                    strokeWidth={1.35}
                    strokeDasharray="4 3"
                    dot={false}
                    connectNulls={false}
                    isAnimationActive={false}
                  />
                </ComposedChart>
              </ResponsiveContainer>
            )}
          </div>
        </SurfaceCard>

        {/* Recent Anomaly & Alert Event Feed */}
        <SurfaceCard
          padding="none"
          className="flex max-h-[215px] min-h-0 flex-col overflow-hidden lg:col-span-4 lg:max-h-none"
        >
          <div className="flex shrink-0 items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
            <div className="flex items-center gap-1.5">
              <AlertTriangle className="h-3.5 w-3.5 text-amber-500" />
              <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                近期异常与告警事件流
              </span>
            </div>
            <Badge
              tone={alerts.length > 0 ? 'amber' : 'emerald'}
              size="xs"
              className="num-tabular"
            >
              {alerts.length} 条
            </Badge>
          </div>

          <div className="min-h-0 flex-1 divide-y divide-zinc-100 overflow-y-auto dark:divide-white/[0.05]">
            {alerts.length === 0 ? (
              <div className="flex h-full flex-col items-center justify-center px-4 text-center">
                <CheckCircle2 className="h-5 w-5 text-emerald-500/80" />
                <p className="mt-1.5 text-xs font-medium text-zinc-700 dark:text-zinc-300">
                  监测平稳，暂无异常告警
                </p>
              </div>
            ) : (
              alerts.map((ev, i) => {
                const meta = getAlertEventMeta(ev.eventType, ev.severity)
                return (
                  <div
                    key={ev.id ?? `${ev.tsUnix}-${i}`}
                    onClick={() => {
                      if (ev.targetId) setFocusedServerId(ev.targetId)
                    }}
                    className="cursor-pointer px-3 py-2 transition-colors hover:bg-zinc-50 dark:hover:bg-white/[0.03]"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <span
                          className={cn(
                            'h-1.5 w-1.5 shrink-0 rounded-full',
                            meta.dotClass,
                          )}
                        />
                        <Badge tone={meta.tone} size="xs">
                          {meta.label}
                        </Badge>
                        <span className="truncate text-[11.5px] font-medium text-zinc-800 dark:text-zinc-200">
                          {maskText(ev.targetName || ev.title)}
                        </span>
                      </div>
                      <span className="num-tabular shrink-0 font-mono-code text-[10px] text-zinc-400">
                        {formatTimeAxis(ev.tsUnix || ev.timestamp || 0, range)}
                      </span>
                    </div>
                    {ev.detail && (
                      <p className="mt-1 line-clamp-2 text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
                        {maskText(ev.detail)}
                      </p>
                    )}
                  </div>
                )
              })
            )}
          </div>
        </SurfaceCard>
      </div>

      {/* Row 4: Live Server List / Card View with Sparklines */}
      <SurfaceCard
        padding="none"
        className="flex shrink-0 flex-col lg:min-h-[205px] lg:flex-[1.08] lg:shrink lg:basis-0"
      >
        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 rounded-t-2xl border-b border-zinc-200/80 px-3 py-2 dark:border-white/[0.07]">
          <div className="flex min-w-0 items-center gap-2">
            <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
              各服务器实时监测指标 ({filteredServers.length}
              {countryFilter !== 'ALL' || tableSearch.trim()
                ? `/${allServers.length}`
                : ''}
              )
            </span>
            <span className="hidden text-[11px] text-zinc-400 xl:inline dark:text-zinc-500">
              点击任意服务器切换上方延迟与丢包曲线
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <FieldSelect
              size="sm"
              value={countryFilter}
              onChange={handleSelectCountry}
              options={countrySelectOptions}
              className="w-32"
            />
            <SegmentedControl<GroupViewMode>
              size="xs"
              value={groupByRegion ? 'region' : 'flat'}
              onChange={(v) => setGroupByRegion(v === 'region')}
              options={[
                { value: 'flat', label: '平铺' },
                { value: 'region', label: '按地区分组' },
              ]}
            />
            <SearchSuggestInput
              size="xs"
              storageKey="owncore-search-monitor"
              value={tableSearch}
              onChange={setTableSearch}
              suggestions={searchSuggestions}
              placeholder="过滤服务器、地区、线路..."
              className="w-48"
              ariaLabel="过滤实时监控服务器"
            />
            <SegmentedControl<MonitorDisplayMode>
              size="xs"
              value={displayMode}
              onChange={handleChangeDisplayMode}
              options={[
                {
                  value: 'list',
                  label: '列表',
                  icon: <List className="h-3 w-3" />,
                  hint: '高密度数据表格视图',
                },
                {
                  value: 'card',
                  label: '卡片',
                  icon: <LayoutGrid className="h-3 w-3" />,
                  hint: '网格卡片概览视图',
                },
              ]}
            />
          </div>
        </div>

        {displayMode === 'list' ? (
          <div className="min-h-0 flex-1 overflow-auto rounded-b-2xl">
            <table className="w-full min-w-[920px] border-collapse text-left text-xs">
              <thead className="sticky top-0 z-10 bg-[#F4F4F6]/95 backdrop-blur-sm dark:bg-[#141418]/95">
                <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                  <th className="w-[210px] px-3 py-2">服务器 / IP</th>
                  <th className="w-[96px] px-2 py-2">地区</th>
                  <th className="w-[96px] px-2 py-2">稳定性评分</th>
                  <th className="w-[88px] px-2 py-2">24h 可用率</th>
                  <th className="w-[84px] px-2 py-2">TCPing</th>
                  <th className="w-[84px] px-2 py-2">ICMP</th>
                  <th className="w-[58px] px-2 py-2">抖动</th>
                  <th className="w-[68px] px-2 py-2">丢包率</th>
                  <th className="w-[90px] px-2 py-2">趋势</th>
                  <th className="min-w-[155px] px-2.5 py-2">路由与骨干</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                {groupByRegion
                  ? groupedFilteredBuckets.map((bucket) => {
                      const subPreview = formatSubRegionsPreview(
                        bucket.subRegions,
                        3,
                      )
                      return (
                        <Fragment key={bucket.key}>
                          <tr className="bg-[#F4F4F6]/85 dark:bg-[#16161B]">
                            <td colSpan={10} className="px-3 py-1.5">
                              <div className="flex flex-wrap items-center justify-between gap-2">
                                <div className="flex min-w-0 items-center gap-2">
                                  <CountryBadge
                                    code={bucket.code}
                                    fallbackName={bucket.label}
                                    labelMode="zh"
                                    size="xs"
                                  />
                                  <Badge
                                    tone={
                                      bucket.onlineCount === bucket.count
                                        ? 'emerald'
                                        : bucket.onlineCount > 0
                                          ? 'amber'
                                          : 'rose'
                                    }
                                    size="xs"
                                    className="num-tabular"
                                  >
                                    在线 {bucket.onlineCount}/{bucket.count}
                                  </Badge>
                                  {subPreview && (
                                    <span className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                                      {subPreview}
                                    </span>
                                  )}
                                </div>
                                <div className="num-tabular flex flex-wrap items-center gap-3 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                                  <span>
                                    均延迟{' '}
                                    <strong
                                      className={cn(
                                        'font-semibold',
                                        getLatencyColorClass(
                                          bucket.avgLatencyMs,
                                        ),
                                      )}
                                    >
                                      {formatMs(bucket.avgLatencyMs, 1)}
                                    </strong>
                                  </span>
                                  <span>
                                    均丢包{' '}
                                    <strong
                                      className={cn(
                                        'font-semibold',
                                        getLossColorClass(bucket.avgLossPct),
                                      )}
                                    >
                                      {bucket.avgLossPct.toFixed(1)}%
                                    </strong>
                                  </span>
                                  <span>
                                    均分{' '}
                                    <strong
                                      className={cn(
                                        'font-semibold',
                                        getScoreColorClass(bucket.avgScore),
                                      )}
                                    >
                                      {bucket.avgScore.toFixed(1)}
                                    </strong>
                                  </span>
                                </div>
                              </div>
                            </td>
                          </tr>
                          {bucket.items.map((s) => renderServerRow(s))}
                        </Fragment>
                      )
                    })
                  : filteredServers.map((s) => renderServerRow(s))}
              </tbody>
            </table>

            {filteredServers.length === 0 && (
              <div className="py-10 text-center text-xs text-zinc-400 dark:text-zinc-500">
                当前过滤条件下没有匹配的服务器
              </div>
            )}
          </div>
        ) : (
          <div className="min-h-0 flex-1 overflow-y-auto rounded-b-2xl bg-[#FBFBFD]/70 p-3 dark:bg-[#0C0C0F]/60">
            {filteredServers.length === 0 ? (
              <div className="flex h-full min-h-[120px] items-center justify-center text-xs text-zinc-400 dark:text-zinc-500">
                当前过滤条件下没有匹配的服务器
              </div>
            ) : groupByRegion ? (
              <div className="space-y-4">
                {groupedFilteredBuckets.map((bucket) => {
                  const subPreview = formatSubRegionsPreview(
                    bucket.subRegions,
                    3,
                  )
                  return (
                    <section key={bucket.key} className="space-y-2">
                      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/85 px-3 py-1.5 dark:border-white/[0.07] dark:bg-[#141418]">
                        <div className="flex min-w-0 items-center gap-2">
                          <CountryBadge
                            code={bucket.code}
                            fallbackName={bucket.label}
                            labelMode="zh"
                            size="xs"
                          />
                          <Badge
                            tone={
                              bucket.onlineCount === bucket.count
                                ? 'emerald'
                                : bucket.onlineCount > 0
                                  ? 'amber'
                                  : 'rose'
                            }
                            size="xs"
                            className="num-tabular"
                          >
                            在线 {bucket.onlineCount}/{bucket.count}
                          </Badge>
                          {subPreview && (
                            <span className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                              {subPreview}
                            </span>
                          )}
                        </div>
                        <div className="num-tabular flex flex-wrap items-center gap-3 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                          <span>
                            均延迟{' '}
                            <strong
                              className={cn(
                                'font-semibold',
                                getLatencyColorClass(bucket.avgLatencyMs),
                              )}
                            >
                              {formatMs(bucket.avgLatencyMs, 1)}
                            </strong>
                          </span>
                          <span>
                            均丢包{' '}
                            <strong
                              className={cn(
                                'font-semibold',
                                getLossColorClass(bucket.avgLossPct),
                              )}
                            >
                              {bucket.avgLossPct.toFixed(1)}%
                            </strong>
                          </span>
                          <span>
                            均分{' '}
                            <strong
                              className={cn(
                                'font-semibold',
                                getScoreColorClass(bucket.avgScore),
                              )}
                            >
                              {bucket.avgScore.toFixed(1)}
                            </strong>
                          </span>
                        </div>
                      </div>
                      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
                        {bucket.items.map((s, idx) => renderServerCard(s, idx))}
                      </div>
                    </section>
                  )
                })}
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
                {filteredServers.map((s, idx) => renderServerCard(s, idx))}
              </div>
            )}
          </div>
        )}
      </SurfaceCard>
    </div>
  )
}
