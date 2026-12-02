import { Fragment, useCallback, useEffect, useMemo, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  Archive,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Award,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Clock,
  Copy,
  FileBarChart2,
  FileJson,
  FileText,
  Globe,
  Lock,
  Route,
  Server,
  ShieldAlert,
  ShieldCheck,
  TrendingUp,
  X,
} from 'lucide-react'
import {
  Area,
  Bar,
  CartesianGrid,
  ComposedChart,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api, isDemoMode } from '../../api/client'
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
  SectionHeader,
  SegmentedControl,
  SurfaceCard,
  cn,
} from '../../components/ui'
import type {
  ReportRange,
  ServerStabilityStat,
  StabilitySummary,
  ThemeMode,
} from '../../types/api'
import {
  extractErrorMessage,
  formatDateTime,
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
  mergeServerTimelines,
  resolveRegionKey,
} from '../../utils/regionAggregate'
import { WindowAnalysisPanel } from './WindowAnalysisPanel'
import { WindowArchivesPanel } from './WindowArchivesPanel'

interface StabilityReportViewProps {
  probeId: string
  theme: ThemeMode
  authenticated?: boolean
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type ReportSubMode = 'overview' | 'windows' | 'archives'
type ChartMode = 'global' | 'server' | 'compare'
type TableFilter = 'all' | 'healthy' | 'issues' | 'route'
type TableGroupMode = 'rank' | 'region'
type EventFilter = 'all' | 'outage' | 'loss' | 'latency' | 'route'
type SortKey =
  | 'score'
  | 'uptime'
  | 'p95Ms'
  | 'jitter'
  | 'loss'
  | 'routeChanges'

const COMPARE_LINE_COLORS = ['#10b981', '#3b82f6', '#f59e0b', '#f43f5e']

function ScoreRing({ score, grade }: { score: number; grade?: string }) {
  const safe = Math.max(0, Math.min(100, score))
  const r = 34
  const c = 2 * Math.PI * r
  const offset = c * (1 - safe / 100)
  const strokeColor =
    grade === 'excellent'
      ? '#10b981'
      : grade === 'good'
        ? '#3b82f6'
        : grade === 'fair'
          ? '#f59e0b'
          : '#f43f5e'

  return (
    <div className="relative flex h-[84px] w-[84px] shrink-0 items-center justify-center">
      <svg className="-rotate-90" width={84} height={84} viewBox="0 0 84 84">
        <circle
          cx={42}
          cy={42}
          r={r}
          fill="none"
          stroke="currentColor"
          strokeWidth={6}
          className="text-zinc-200/80 dark:text-white/[0.08]"
        />
        <circle
          cx={42}
          cy={42}
          r={r}
          fill="none"
          stroke={strokeColor}
          strokeWidth={6}
          strokeLinecap="round"
          strokeDasharray={c}
          strokeDashoffset={offset}
          className="transition-all duration-500 ease-out"
        />
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">
        <span className="num-tabular font-mono-code text-[19px] font-bold leading-none text-zinc-950 dark:text-zinc-50">
          {safe.toFixed(1)}
        </span>
        <span className="mt-1 text-[9.5px] font-medium text-zinc-400 dark:text-zinc-500">
          稳定性分
        </span>
      </div>
    </div>
  )
}

function gradeFromScore(score: number): 'excellent' | 'good' | 'fair' | 'poor' {
  if (score >= 90) return 'excellent'
  if (score >= 75) return 'good'
  if (score >= 55) return 'fair'
  return 'poor'
}

function buildReportMarkdown(
  report: StabilitySummary,
  maskHost: (h?: string) => string,
  maskText: (t?: string) => string,
): string {
  const grade = getStabilityGradeMeta(report.stabilityGrade).label
  const lines = [
    `# OwnCore.Ping 网络稳定性汇报（${report.range}）`,
    '',
    `- **观测视角**：${maskText(report.probeNodeName)}`,
    `- **统计区间**：${formatDateTime(report.fromUnix)} → ${formatDateTime(report.toUnix)}`,
    `- **覆盖规模**：${report.serverCount} 台服务器 · 累计 ${report.totalSamples} 次采样`,
    '',
    '## 综合稳定性总览',
    '',
    maskText(report.summary || ''),
    '',
    '| 指标 | 数值 |',
    '| --- | --- |',
    `| 综合稳定性评分 | ${report.stabilityScore.toFixed(1)} / 100（${grade}） |`,
    `| 综合可用率 | ${report.overallUptimePct.toFixed(2)}%（在线 ${report.onlineServerCount}/${report.serverCount}） |`,
    `| 平均 / P95 延迟 | ${report.overallAvgLatencyMs.toFixed(1)} ms / ${report.overallP95LatencyMs.toFixed(1)} ms |`,
    `| 平均抖动 / 丢包率 | ${report.overallJitterMs.toFixed(1)} ms / ${report.overallAvgLossPct.toFixed(2)}% |`,
    `| 中断 / 路由漂移 / 告警 | ${report.totalOutages} 次 / ${report.totalRouteChanges} 次 / ${report.totalAlerts} 条 |`,
    '',
    '## 各服务器稳定性明细',
    '',
    '| 排名 | 名称 | 主机 | 地区 | 评分 | 可用率 | 平均延迟 | P95 延迟 | 丢包率 | 路径 |',
    '| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |',
  ]
  report.servers.forEach((s, idx) => {
    const cc = getCountryNameZh(s.entryCountry, s.entryCountryName)
    const sub = formatSubRegionLabel(s.entryCity, cc)
    const regionText = sub ? `${cc} · ${sub}` : cc
    const path = formatCountryPathZh(s.latestPath) || cc
    lines.push(
      `| #${idx + 1} | ${maskText(s.serverName)} | \`${maskHost(s.host)}\` | ${regionText} | ${s.stabilityScore.toFixed(1)} | ${s.uptimePct.toFixed(2)}% | ${s.latencyAvgMs.toFixed(1)} ms | ${s.latencyP95Ms.toFixed(1)} ms | ${s.lossAvgPct.toFixed(2)}% | ${path} |`,
    )
  })
  return lines.join('\n')
}

export function StabilityReportView({
  probeId,
  theme,
  authenticated = false,
  onNotify,
}: StabilityReportViewProps) {
  const { maskHost, maskIP, maskIpPort, maskText, privacyMode } = usePrivacy()
  const [subMode, setSubMode] = useState<ReportSubMode>('overview')
  const [range, setRange] = useState<ReportRange>('24h')
  const [report, setReport] = useState<StabilitySummary | null>(null)
  const [loading, setLoading] = useState(true)

  const [countryFilter, setCountryFilter] = useState<string>('ALL')
  const [groupByRegion, setGroupByRegion] = useState<boolean>(false)
  const [regionCardsExpanded, setRegionCardsExpanded] = useState<boolean>(true)
  const [chartMode, setChartMode] = useState<ChartMode>('global')
  const [inspectedServerId, setInspectedServerId] = useState<string>('')
  const [tableSearch, setTableSearch] = useState('')
  const [tableFilter, setTableFilter] = useState<TableFilter>('all')
  const [sortKey, setSortKey] = useState<SortKey>('score')
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc')
  const [eventFilter, setEventFilter] = useState<EventFilter>('all')
  const [copiedMd, setCopiedMd] = useState(false)

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    api
      .getReport(probeId, range)
      .then((res) => {
        if (!cancelled) {
          setReport(res)
          if (res.servers.length > 0) {
            setInspectedServerId((cur) =>
              res.servers.some((s) => s.serverId === cur)
                ? cur
                : res.servers[0].serverId,
            )
          }
        }
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载稳定性汇报失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [probeId, range, privacyMode, authenticated, onNotify])

  const servers = report?.servers ?? []

  const regionBuckets = useMemo(
    () =>
      aggregateByRegion(servers, (s) => ({
        entryCountry: s.entryCountry,
        entryCountryName: s.entryCountryName,
        entryCity: s.entryCity,
        resolvedIp: s.resolvedIp,
        reachable: s.latestReachable,
        latencyMs: s.latencyAvgMs,
        p95Ms: s.latencyP95Ms,
        lossPct: s.lossAvgPct,
        uptimePct: s.uptimePct,
        score: s.stabilityScore,
      })),
    [servers],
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

  const scopedServers = useMemo<ServerStabilityStat[]>(
    () => (activeRegionBucket ? activeRegionBucket.items : servers),
    [activeRegionBucket, servers],
  )

  const handleSelectCountry = useCallback(
    (nextCountry: string) => {
      setCountryFilter(nextCountry)
      if (nextCountry !== 'ALL') {
        const bucket = regionBuckets.find((b) => b.key === nextCountry)
        if (
          bucket &&
          bucket.items.length > 0 &&
          !bucket.items.some((s) => s.serverId === inspectedServerId)
        ) {
          setInspectedServerId(bucket.items[0].serverId)
        }
      }
    },
    [regionBuckets, inspectedServerId],
  )

  const scopedEvents = useMemo(() => {
    const allEvents = report?.recentEvents ?? []
    if (!activeRegionBucket) return allEvents
    const idSet = new Set(activeRegionBucket.items.map((s) => s.serverId))
    return allEvents.filter((ev) => Boolean(ev.targetId && idSet.has(ev.targetId)))
  }, [report, activeRegionBucket])

  const scopedSummary = useMemo(() => {
    if (!report) return null
    if (!activeRegionBucket) {
      const best =
        servers.find((s) => s.serverId === report.bestServerId) ??
        servers[0] ??
        null
      const worst =
        servers.length > 1
          ? servers.find((s) => s.serverId === report.worstServerId) ??
            servers[servers.length - 1]
          : null
      return {
        serverCount: report.serverCount,
        onlineServerCount: report.onlineServerCount,
        totalSamples: report.totalSamples,
        overallUptimePct: report.overallUptimePct,
        overallAvgLatencyMs: report.overallAvgLatencyMs,
        overallP95LatencyMs: report.overallP95LatencyMs,
        overallJitterMs: report.overallJitterMs,
        overallAvgLossPct: report.overallAvgLossPct,
        totalOutages: report.totalOutages,
        totalRouteChanges: report.totalRouteChanges,
        totalAlerts: report.totalAlerts,
        stabilityScore: report.stabilityScore,
        stabilityGrade: report.stabilityGrade,
        gradeDistribution: report.gradeDistribution,
        bestServer: best,
        worstServer: worst,
        timeline: report.timeline ?? [],
      }
    }

    const list = activeRegionBucket.items
    const totalSamples = list.reduce((acc, s) => acc + (s.sampleCount || 0), 0)
    const overallJitterMs =
      list.length > 0
        ? list.reduce((acc, s) => acc + (s.jitterAvgMs || 0), 0) / list.length
        : 0
    const totalOutages = list.reduce((acc, s) => acc + (s.outageCount || 0), 0)
    const totalRouteChanges = list.reduce(
      (acc, s) => acc + (s.routeChangeCount || 0),
      0,
    )
    const gradeDist: Record<string, number> = {
      excellent: 0,
      good: 0,
      fair: 0,
      poor: 0,
    }
    for (const s of list) {
      const g = s.stabilityGrade
      if (g in gradeDist) gradeDist[g] += 1
    }
    const sortedByScore = [...list].sort(
      (a, b) => b.stabilityScore - a.stabilityScore,
    )
    const score = activeRegionBucket.avgScore

    return {
      serverCount: activeRegionBucket.count,
      onlineServerCount: activeRegionBucket.onlineCount,
      totalSamples,
      overallUptimePct: activeRegionBucket.avgUptimePct,
      overallAvgLatencyMs: activeRegionBucket.avgLatencyMs,
      overallP95LatencyMs: activeRegionBucket.p95LatencyMs,
      overallJitterMs,
      overallAvgLossPct: activeRegionBucket.avgLossPct,
      totalOutages,
      totalRouteChanges,
      totalAlerts: scopedEvents.length,
      stabilityScore: score,
      stabilityGrade: gradeFromScore(score),
      gradeDistribution: gradeDist,
      bestServer: sortedByScore[0] ?? null,
      worstServer:
        sortedByScore.length > 1
          ? sortedByScore[sortedByScore.length - 1]
          : null,
      timeline: mergeServerTimelines(list.map((s) => s.timeline)),
    }
  }, [report, activeRegionBucket, servers, scopedEvents])

  const inspectedServer = useMemo(
    () =>
      scopedServers.find((s) => s.serverId === inspectedServerId) ??
      scopedServers[0] ??
      null,
    [scopedServers, inspectedServerId],
  )

  const serverSelectOptions = useMemo(
    () =>
      scopedServers.map((s) => {
        const cc = getCountryNameZh(s.entryCountry, s.entryCountryName)
        const sub = formatSubRegionLabel(s.entryCity, cc)
        return {
          value: s.serverId,
          label: `${sub ? `${cc} ${sub}` : cc} · ${maskText(s.serverName)} (${s.stabilityScore.toFixed(1)}分)`,
        }
      }),
    [scopedServers, maskText],
  )

  const compareTargets = useMemo<ServerStabilityStat[]>(() => {
    if (scopedServers.length <= 4) return scopedServers
    const sorted = [...scopedServers].sort(
      (a, b) => b.stabilityScore - a.stabilityScore,
    )
    const picked = [sorted[0], sorted[1]]
    for (const tail of [sorted[sorted.length - 2], sorted[sorted.length - 1]]) {
      if (!picked.some((p) => p.serverId === tail.serverId)) picked.push(tail)
    }
    return picked.slice(0, 4)
  }, [scopedServers])

  const globalOrServerChartData = useMemo(() => {
    const src =
      chartMode === 'server' && inspectedServer
        ? inspectedServer.timeline ?? []
        : scopedSummary?.timeline ?? []
    return src.map((pt) => ({
      time: formatTimeAxis(pt.tsUnix || pt.timestamp, range),
      avgMs: pt.reachable || pt.avgMs > 0 ? Number(pt.avgMs.toFixed(1)) : null,
      peakMs:
        pt.reachable || pt.p95Ms || pt.maxMs
          ? Number(
              (
                (chartMode === 'server' ? pt.maxMs : pt.p95Ms || pt.maxMs) || 0
              ).toFixed(1),
            )
          : null,
      lossPct: Number((pt.lossPct ?? 0).toFixed(1)),
      jitterMs: Number((pt.jitterMs ?? 0).toFixed(1)),
    }))
  }, [scopedSummary, chartMode, inspectedServer, range])

  const compareChartData = useMemo(() => {
    if (compareTargets.length === 0) return []
    const maxLen = Math.max(...compareTargets.map((s) => s.timeline?.length ?? 0))
    const rows: Array<Record<string, string | number | null>> = []
    for (let i = 0; i < maxLen; i++) {
      const refPt = compareTargets.find((s) => s.timeline?.[i])?.timeline?.[i]
      if (!refPt) continue
      const row: Record<string, string | number | null> = {
        time: formatTimeAxis(refPt.tsUnix || refPt.timestamp, range),
      }
      compareTargets.forEach((srv, idx) => {
        const pt = srv.timeline?.[i]
        row[`s${idx}`] =
          pt && pt.reachable && pt.avgMs > 0 ? Number(pt.avgMs.toFixed(1)) : null
      })
      rows.push(row)
    }
    return rows
  }, [compareTargets, range])

  const searchSuggestions = useMemo<SearchSuggestionItem[]>(() => {
    const items: SearchSuggestionItem[] = []
    const cityMap = new Map<
      string,
      { label: string; countryLabel: string; countryCode: string; count: number }
    >()
    const carrierMap = new Map<string, number>()
    const groupMap = new Map<string, number>()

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
        sublabel: `${b.count} 台 · 均分 ${b.avgScore.toFixed(1)}`,
        countryCode: b.code,
      })
    }

    for (const s of servers) {
      const resolved = resolveRegionKey(
        s.entryCountry,
        s.entryCountryName,
        s.resolvedIp,
      )
      const sub = formatSubRegionLabel(s.entryCity, resolved.label)
      if (sub) {
        const cur = cityMap.get(sub)
        if (cur) {
          cur.count += 1
        } else {
          cityMap.set(sub, {
            label: sub,
            countryLabel: resolved.label,
            countryCode: resolved.code,
            count: 1,
          })
        }
      }
      const carrier = (s.primaryCarrier ?? '').trim()
      if (carrier) {
        carrierMap.set(carrier, (carrierMap.get(carrier) ?? 0) + 1)
      }
      const grp = (s.groupName ?? '').trim()
      if (grp) {
        groupMap.set(grp, (groupMap.get(grp) ?? 0) + 1)
      }
    }

    for (const c of cityMap.values()) {
      items.push({
        value: c.label,
        label: c.label,
        category: '城市区域',
        sublabel: `${c.countryLabel} · ${c.count} 台`,
        countryCode: c.countryCode,
      })
    }

    for (const [carrier, count] of carrierMap.entries()) {
      items.push({
        value: carrier,
        label: carrier,
        category: '骨干线路',
        sublabel: `${count} 台服务器`,
      })
    }

    for (const [grp, count] of groupMap.entries()) {
      items.push({
        value: grp,
        label: grp,
        category: '分组',
        sublabel: `${count} 台服务器`,
      })
    }

    for (const s of servers) {
      const resolved = resolveRegionKey(
        s.entryCountry,
        s.entryCountryName,
        s.resolvedIp,
      )
      const sub = formatSubRegionLabel(s.entryCity, resolved.label)
      const safeName = maskText(s.serverName)
      const safeHost = maskHost(s.host)
      items.push({
        value: safeName,
        label: safeName,
        category: '服务器',
        sublabel: `${resolved.label}${sub ? ` · ${sub}` : ''}${safeHost ? ` · ${safeHost}` : ''}`,
        countryCode: resolved.code,
        statusDot: s.latestReachable ? 'emerald' : 'rose',
      })
    }

    return items
  }, [regionBuckets, servers, maskHost, maskText])

  const filteredServers = useMemo(() => {
    const q = tableSearch.trim().toLowerCase()
    const list = scopedServers.filter((s) => {
      if (tableFilter === 'healthy') {
        if (s.stabilityGrade !== 'excellent' && s.stabilityGrade !== 'good')
          return false
      } else if (tableFilter === 'issues') {
        if (
          s.stabilityGrade !== 'fair' &&
          s.stabilityGrade !== 'poor' &&
          s.outageCount === 0
        ) {
          return false
        }
      } else if (tableFilter === 'route') {
        if (s.routeChangeCount === 0 && !s.latestDetour) return false
      }
      if (!q) return true
      const ccZh = getCountryNameZh(s.entryCountry, s.entryCountryName)
      const safeName = maskText(s.serverName).toLowerCase()
      const safeHost = maskHost(s.host).toLowerCase()
      const safeIp = maskIP(s.resolvedIp).toLowerCase()
      return (
        safeName.includes(q) ||
        s.serverName.toLowerCase().includes(q) ||
        (s.groupName ?? '').toLowerCase().includes(q) ||
        safeHost.includes(q) ||
        safeIp.includes(q) ||
        (!privacyMode && s.host.toLowerCase().includes(q)) ||
        (!privacyMode && (s.resolvedIp ?? '').toLowerCase().includes(q)) ||
        ccZh.toLowerCase().includes(q) ||
        (s.entryCity ?? '').toLowerCase().includes(q) ||
        (s.primaryCarrier ?? '').toLowerCase().includes(q)
      )
    })

    const dir = sortDir === 'asc' ? 1 : -1
    return [...list].sort((a, b) => {
      switch (sortKey) {
        case 'uptime':
          return (a.uptimePct - b.uptimePct) * dir
        case 'p95Ms':
          return ((a.latencyP95Ms || 99999) - (b.latencyP95Ms || 99999)) * dir
        case 'jitter':
          return (a.jitterAvgMs - b.jitterAvgMs) * dir
        case 'loss':
          return (a.lossAvgPct - b.lossAvgPct) * dir
        case 'routeChanges':
          return (a.routeChangeCount - b.routeChangeCount) * dir
        case 'score':
        default:
          return (a.stabilityScore - b.stabilityScore) * dir
      }
    })
  }, [
    scopedServers,
    tableSearch,
    tableFilter,
    sortKey,
    sortDir,
    maskHost,
    maskIP,
    maskText,
    privacyMode,
  ])

  const groupedFilteredBuckets = useMemo(
    () =>
      groupByRegion
        ? aggregateByRegion(filteredServers, (s) => ({
            entryCountry: s.entryCountry,
            entryCountryName: s.entryCountryName,
            entryCity: s.entryCity,
            resolvedIp: s.resolvedIp,
            reachable: s.latestReachable,
            latencyMs: s.latencyAvgMs,
            p95Ms: s.latencyP95Ms,
            lossPct: s.lossAvgPct,
            uptimePct: s.uptimePct,
            score: s.stabilityScore,
          }))
        : [],
    [groupByRegion, filteredServers],
  )

  const filteredEvents = useMemo(() => {
    return scopedEvents.filter((ev) => {
      if (eventFilter === 'outage') {
        return ev.eventType === 'outage' || ev.eventType === 'recovery'
      }
      if (eventFilter === 'loss')
        return ev.eventType === 'loss' || ev.eventType === 'loss_spike'
      if (eventFilter === 'latency') {
        return ev.eventType === 'latency' || ev.eventType === 'latency_spike'
      }
      if (eventFilter === 'route') {
        return (
          ev.eventType === 'route_drift' ||
          ev.eventType === 'route_change' ||
          ev.eventType === 'detour'
        )
      }
      return true
    })
  }, [scopedEvents, eventFilter])

  const handleSort = (col: SortKey) => {
    if (sortKey === col) {
      setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))
    } else {
      setSortKey(col)
      setSortDir(col === 'p95Ms' || col === 'jitter' ? 'asc' : 'desc')
    }
  }

  const SortIcon = ({ col }: { col: SortKey }) => {
    if (sortKey !== col) return <ArrowUpDown className="h-3 w-3 opacity-35" />
    return sortDir === 'asc' ? (
      <ArrowUp className="h-3 w-3 text-blue-500" />
    ) : (
      <ArrowDown className="h-3 w-3 text-blue-500" />
    )
  }

  const handleCopyMarkdown = async () => {
    if (!report) return
    try {
      const md = buildReportMarkdown(report, maskHost, maskText)
      await navigator.clipboard.writeText(md)
      setCopiedMd(true)
      window.setTimeout(() => setCopiedMd(false), 2000)
      onNotify('success', '已复制 Markdown 稳定性汇报到剪贴板')
    } catch (err) {
      onNotify('error', '复制汇报失败', extractErrorMessage(err))
    }
  }

  const handleExport = (format: 'md' | 'json') => {
    if (!report) return
    if (isDemoMode()) {
      const content =
        format === 'md'
          ? buildReportMarkdown(report, maskHost, maskText)
          : JSON.stringify(report, null, 2)
      const blob = new Blob([content], {
        type:
          format === 'md'
            ? 'text/markdown;charset=utf-8'
            : 'application/json;charset=utf-8',
      })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `owncore-ping-report-${range}.${format}`
      a.click()
      URL.revokeObjectURL(url)
      onNotify('success', `已导出 ${format.toUpperCase()} 稳定性汇报`)
      return
    }
    const url = api.getReportExportUrl(probeId, range, format)
    window.open(url, '_blank', 'noopener')
  }

  const isDark = theme === 'dark'
  const gridStroke = isDark ? 'rgba(255,255,255,0.06)' : 'rgba(24,24,27,0.07)'
  const axisTickColor = '#71717a'

  const modeHeader = (
    <div className="flex shrink-0 flex-wrap items-center justify-between gap-2.5 rounded-2xl border border-zinc-200/90 bg-white px-3.5 py-2 shadow-[0_1px_2px_rgba(15,23,42,0.03)] dark:border-white/[0.08] dark:bg-[#111114]">
      <SegmentedControl<ReportSubMode>
        size="sm"
        value={subMode}
        onChange={setSubMode}
        options={[
          {
            value: 'overview',
            label: '周期总览',
            icon: <FileBarChart2 className="h-3.5 w-3.5" />,
          },
          {
            value: 'windows',
            label: '时段对比分析',
            icon: <Clock className="h-3.5 w-3.5" />,
          },
          {
            value: 'archives',
            label: '归档报告',
            icon: <Archive className="h-3.5 w-3.5" />,
          },
        ]}
      />
      <span className="hidden text-[11.5px] text-zinc-500 sm:inline dark:text-zinc-400">
        {subMode === 'overview'
          ? '多周期综合稳定性评分、趋势曲线与异常事件审计'
          : subMode === 'windows'
            ? '对比凌晨低峰、早高峰、日间与晚高峰 Ping 变化与基线膨胀'
            : '浏览每日自动生成或手动归档的时段报告与多维对比明细'}
      </span>
    </div>
  )

  if (subMode === 'windows') {
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
        {modeHeader}
        <WindowAnalysisPanel
          probeId={probeId}
          theme={theme}
          authenticated={authenticated}
          onNotify={onNotify}
        />
      </div>
    )
  }

  if (subMode === 'archives') {
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
        {modeHeader}
        <WindowArchivesPanel
          probeId={probeId}
          theme={theme}
          authenticated={authenticated}
          onNotify={onNotify}
        />
      </div>
    )
  }

  if (loading && !report) {
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
        {modeHeader}
        <div className="flex min-h-0 flex-1 items-center justify-center text-xs text-zinc-400">
          正在汇总历史稳定性汇报...
        </div>
      </div>
    )
  }

  if (!report || !scopedSummary || report.servers.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
        {modeHeader}
        <div className="flex min-h-0 flex-1 items-center justify-center p-4">
          <EmptyState
            icon={<FileBarChart2 className="h-5 w-5" strokeWidth={1.65} />}
            title="暂无周期稳定性汇报数据"
            description="系统会在后台持续累计采样与降采样指标，完成数轮探测后即可在此生成 24h / 7d / 30d 综合稳定性评分与审计汇报。"
            className="w-full max-w-xl"
          />
        </div>
      </div>
    )
  }

  const gradeMeta = getStabilityGradeMeta(scopedSummary.stabilityGrade)
  const bestServer = scopedSummary.bestServer
  const worstServer = scopedSummary.worstServer

  const renderServerRow = (s: ServerStabilityStat, rankIndex: number) => {
    const gMeta = getStabilityGradeMeta(s.stabilityGrade)
    const selected = chartMode === 'server' && inspectedServerId === s.serverId
    const pathZh = formatCountryPathZh(s.latestPath)
    const ccZh = getCountryNameZh(s.entryCountry, s.entryCountryName)
    const subRegion = formatSubRegionLabel(s.entryCity, ccZh)
    return (
      <tr
        key={s.serverId}
        onClick={() => {
          setInspectedServerId(s.serverId)
          setChartMode('server')
        }}
        className={cn(
          'cursor-pointer transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]',
          selected &&
            'bg-blue-500/[0.07] shadow-[inset_3px_0_0_#3b82f6] dark:bg-blue-500/[0.11]',
        )}
      >
        <td className="num-tabular px-3 py-2">
          <span
            className={cn(
              'inline-flex h-5 min-w-6 items-center justify-center rounded-md px-1 text-[10.5px] font-bold',
              rankIndex < 3
                ? 'border border-amber-500/25 bg-amber-500/12 text-amber-700 dark:text-amber-300'
                : 'bg-zinc-100 text-zinc-600 dark:bg-white/[0.06] dark:text-zinc-300',
            )}
          >
            #{rankIndex + 1}
          </span>
        </td>
        <td className="px-2 py-2">
          <div className="min-w-0">
            <div className="flex items-center gap-1.5">
              <CountryBadge
                code={s.entryCountry}
                fallbackName={s.entryCountryName}
                labelMode="zh"
                size="xs"
              />
              {subRegion && (
                <span
                  title={subRegion}
                  className="max-w-[96px] truncate text-[11px] font-medium text-zinc-600 dark:text-zinc-300"
                >
                  {subRegion}
                </span>
              )}
            </div>
          </div>
        </td>
        <td className="px-2 py-2">
          <div className="flex items-center gap-1.5">
            <span className="max-w-[140px] truncate font-medium text-zinc-900 dark:text-zinc-100">
              {maskText(s.serverName)}
            </span>
            {authenticated && s.hidden && (
              <Badge
                tone="violet"
                size="xs"
                title="仅管理员登录后可见，未登录访客不可见"
              >
                <Lock className="h-2.5 w-2.5" />
                <span>私密</span>
              </Badge>
            )}
            {s.primaryCarrier && (
              <Badge tone="neutral" size="xs">
                {s.primaryCarrier}
              </Badge>
            )}
          </div>
          <div className="truncate font-mono-code text-[10px] text-zinc-400">
            {maskHost(s.host)}
            {s.resolvedIp ? ` · ${maskIpPort(s.resolvedIp, s.tcpPort)}` : ''}
          </div>
        </td>
        <td className="num-tabular px-2 py-2">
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
        <td className="num-tabular px-2 py-2">
          <div className={cn('font-semibold', getUptimeColorClass(s.uptimePct))}>
            {s.uptimePct.toFixed(2)}%
          </div>
          <div className="text-[10px] text-zinc-400">
            {s.outageCount > 0 ? `中断 ${s.outageCount} 次` : '0 中断'}
          </div>
        </td>
        <td className="num-tabular whitespace-nowrap px-2 py-2">
          <div className="flex items-baseline gap-1.5">
            <span
              className={cn(
                'font-semibold',
                getLatencyColorClass(s.latencyAvgMs),
              )}
            >
              {formatMs(s.latencyAvgMs, 1)}
            </span>
            <span className="text-[10.5px] text-zinc-500">
              P95 {formatMs(s.latencyP95Ms, 0)}
            </span>
          </div>
          <div className="text-[10px] text-zinc-400">
            {formatMs(s.latencyMinMs, 0)} ~ {formatMs(s.latencyMaxMs, 0)}
          </div>
        </td>
        <td className="num-tabular px-2 py-2 text-zinc-600 dark:text-zinc-300">
          {s.jitterAvgMs.toFixed(1)}ms
        </td>
        <td className="num-tabular px-2 py-2">
          <span className={cn('font-semibold', getLossColorClass(s.lossAvgPct))}>
            {s.lossAvgPct.toFixed(1)}%
          </span>
        </td>
        <td className="px-2 py-2">
          <StabilitySparkline
            points={s.timeline}
            grade={s.stabilityGrade}
            width={80}
            height={22}
          />
        </td>
        <td className="px-2.5 py-2">
          <div className="flex flex-wrap items-center gap-1">
            {s.latestDetour && (
              <Badge tone="amber" size="xs">
                绕路
              </Badge>
            )}
            {s.routeChangeCount > 0 && (
              <Badge tone="violet" size="xs">
                漂移 {s.routeChangeCount} 次
              </Badge>
            )}
            {pathZh && (
              <span className="whitespace-nowrap text-[11px] text-zinc-600 dark:text-zinc-300">
                {pathZh}
              </span>
            )}
          </div>
        </td>
      </tr>
    )
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
      {modeHeader}
      <div className="page-enter min-h-0 flex-1 space-y-3 overflow-y-auto pr-1 pb-3">
        {/* 1. Executive Verdict Hero Card */}
        <SurfaceCard padding="md" tone={gradeMeta.surfaceTone}>
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="flex min-w-0 flex-1 items-start gap-4">
              <ScoreRing
                score={scopedSummary.stabilityScore}
                grade={scopedSummary.stabilityGrade}
              />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="truncate text-[16px] font-semibold tracking-[-0.015em] text-zinc-950 dark:text-zinc-50">
                    网络稳定性汇报 · {maskText(report.probeNodeName)}
                  </h2>
                  <Badge tone={gradeMeta.badgeTone} dot>
                    {gradeMeta.label}
                  </Badge>
                  <Badge tone="neutral" size="xs">
                    统计周期 {range}
                  </Badge>
                  {activeRegionBucket && (
                    <span className="num-tabular inline-flex items-center gap-1.5 rounded-lg border border-blue-500/30 bg-blue-500/10 px-2 py-0.5 text-[11px] font-medium text-blue-700 dark:border-blue-400/30 dark:bg-blue-500/15 dark:text-blue-300">
                      <span>
                        地区筛选：{activeRegionBucket.label} ·{' '}
                        {activeRegionBucket.count} 台
                      </span>
                      <button
                        type="button"
                        onClick={() => handleSelectCountry('ALL')}
                        className="inline-flex cursor-pointer items-center gap-0.5 rounded px-1 py-0.5 text-[10.5px] font-semibold text-blue-700 hover:bg-blue-500/15 dark:text-blue-200 dark:hover:bg-blue-400/20"
                      >
                        <X className="h-3 w-3" strokeWidth={1.75} />
                        <span>清除筛选</span>
                      </button>
                    </span>
                  )}
                </div>
                <div className="num-tabular mt-1.5 flex flex-wrap items-center gap-x-3.5 gap-y-1 text-[11.5px] text-zinc-500 dark:text-zinc-400">
                  <span className="inline-flex items-center gap-1">
                    <Clock className="h-3 w-3" />
                    {formatDateTime(report.fromUnix)} →{' '}
                    {formatDateTime(report.toUnix)}
                  </span>
                  <span>
                    覆盖 {scopedSummary.serverCount} 台服务器
                    {activeRegionBucket ? `（全网 ${report.serverCount} 台）` : ''}
                  </span>
                  <span>
                    累计 {scopedSummary.totalSamples.toLocaleString()} 次采样
                  </span>
                </div>
                {report.summary && (
                  <p className="mt-2 text-[12.5px] leading-relaxed text-zinc-700 dark:text-zinc-200">
                    {maskText(report.summary)}
                  </p>
                )}
              </div>
            </div>

            <div className="flex shrink-0 flex-wrap items-center gap-1.5">
              <SegmentedControl<ReportRange>
                size="xs"
                value={range}
                onChange={setRange}
                options={[
                  { value: '24h', label: '24 小时' },
                  { value: '7d', label: '7 天' },
                  { value: '30d', label: '30 天' },
                ]}
              />
              <Button
                variant="secondary"
                size="xs"
                onClick={() => void handleCopyMarkdown()}
              >
                {copiedMd ? (
                  <Check className="h-3.5 w-3.5 text-emerald-500" />
                ) : (
                  <Copy className="h-3.5 w-3.5" />
                )}
                <span>{copiedMd ? '已复制' : '复制摘要'}</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                onClick={() => handleExport('md')}
              >
                <FileText className="h-3.5 w-3.5" />
                <span>Markdown</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                onClick={() => handleExport('json')}
              >
                <FileJson className="h-3.5 w-3.5" />
                <span>JSON</span>
              </Button>
            </div>
          </div>

          {report.recommendations && report.recommendations.length > 0 && (
            <div className="mt-3.5 border-t border-zinc-200/70 pt-3 dark:border-white/[0.08]">
              <div className="mb-1.5 text-[11px] font-semibold tracking-wide text-zinc-600 dark:text-zinc-300">
                核心诊断与选线建议
              </div>
              <div className="grid grid-cols-1 gap-1.5 lg:grid-cols-2">
                {report.recommendations.map((rec, idx) => {
                  const isWarn =
                    rec.includes('绕路') ||
                    rec.includes('丢包') ||
                    rec.includes('异常') ||
                    rec.includes('风险')
                  return (
                    <div
                      key={idx}
                      className="flex items-start gap-2 rounded-xl border border-zinc-200/75 bg-white/75 px-3 py-2 text-[12px] leading-relaxed text-zinc-700 dark:border-white/[0.07] dark:bg-[#141418]/75 dark:text-zinc-200"
                    >
                      {isWarn ? (
                        <ShieldAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-500" />
                      ) : (
                        <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-500" />
                      )}
                      <span>{maskText(rec)}</span>
                    </div>
                  )
                })}
              </div>
            </div>
          )}
        </SurfaceCard>

        {/* 2. 5 Key KPIs */}
        <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-5">
          <KpiTile
            label="综合可用率 (Uptime)"
            value={`${scopedSummary.overallUptimePct.toFixed(2)}%`}
            sub={`当前在线 ${scopedSummary.onlineServerCount}/${scopedSummary.serverCount} 台`}
            tone={
              scopedSummary.overallUptimePct >= 99
                ? 'emerald'
                : scopedSummary.overallUptimePct >= 95
                  ? 'accent'
                  : 'amber'
            }
            icon={<Server className="h-3.5 w-3.5" />}
          />
          <KpiTile
            label="平均延迟"
            value={formatMs(scopedSummary.overallAvgLatencyMs, 1)}
            sub={`P95 尾部延迟 ${formatMs(scopedSummary.overallP95LatencyMs, 1)}`}
            tone={
              scopedSummary.overallAvgLatencyMs <= 80
                ? 'emerald'
                : scopedSummary.overallAvgLatencyMs <= 160
                  ? 'accent'
                  : 'amber'
            }
            icon={<Activity className="h-3.5 w-3.5" />}
          />
          <KpiTile
            label="平均抖动"
            value={formatMs(scopedSummary.overallJitterMs, 1)}
            sub={
              activeRegionBucket
                ? `${activeRegionBucket.label} 周期 RTT 离散度`
                : '反映周期内 RTT 离散度'
            }
            tone={scopedSummary.overallJitterMs <= 5 ? 'emerald' : 'accent'}
            icon={<TrendingUp className="h-3.5 w-3.5" />}
          />
          <KpiTile
            label="综合丢包率"
            value={`${scopedSummary.overallAvgLossPct.toFixed(2)}%`}
            sub={`共触发 ${scopedSummary.totalAlerts} 条告警记录`}
            tone={
              scopedSummary.overallAvgLossPct <= 0.5
                ? 'emerald'
                : scopedSummary.overallAvgLossPct <= 3
                  ? 'amber'
                  : 'rose'
            }
            icon={<AlertTriangle className="h-3.5 w-3.5" />}
          />
          <KpiTile
            label="中断 / 路由漂移"
            value={`${scopedSummary.totalOutages} / ${scopedSummary.totalRouteChanges}`}
            sub="断连次数 / 路径变化次数"
            tone={
              scopedSummary.totalOutages === 0 &&
              scopedSummary.totalRouteChanges === 0
                ? 'emerald'
                : 'amber'
            }
            icon={<Route className="h-3.5 w-3.5" />}
          />
        </div>

        {/* 2.5 Country/Region Aggregation Overview Cards */}
        {regionBuckets.length > 0 && (
          <SurfaceCard padding="sm">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex min-w-0 items-center gap-2">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg border border-zinc-200/80 bg-zinc-50 text-zinc-600 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-zinc-300">
                  <Globe className="h-3.5 w-3.5" strokeWidth={1.65} />
                </span>
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-[13px] font-semibold tracking-[-0.01em] text-zinc-900 dark:text-zinc-100">
                      按国家/地区聚合概览
                    </h3>
                    <Badge tone="neutral" size="xs" className="num-tabular">
                      {regionBuckets.length} 个地区
                    </Badge>
                  </div>
                  <p className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                    点击任意地区卡片即可联动筛选上方 KPI、分级分布、趋势曲线与明细排行
                  </p>
                </div>
              </div>

              <div className="flex shrink-0 items-center gap-1.5">
                {activeRegionBucket && (
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => handleSelectCountry('ALL')}
                  >
                    <X className="h-3 w-3" />
                    <span>显示全部地区</span>
                  </Button>
                )}
                <Button
                  variant="ghost"
                  size="xs"
                  onClick={() => setRegionCardsExpanded((v) => !v)}
                  aria-label={regionCardsExpanded ? '收起地区聚合' : '展开地区聚合'}
                >
                  {regionCardsExpanded ? (
                    <ChevronUp className="h-3.5 w-3.5" />
                  ) : (
                    <ChevronDown className="h-3.5 w-3.5" />
                  )}
                  <span>{regionCardsExpanded ? '收起' : '展开'}</span>
                </Button>
              </div>
            </div>

            {regionCardsExpanded && (
              <div className="mt-2.5 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
                {regionBuckets.map((b) => {
                  const selected = countryFilter === b.key
                  const subPreview = formatSubRegionsPreview(b.subRegions, 2)
                  return (
                    <button
                      key={b.key}
                      type="button"
                      onClick={() =>
                        handleSelectCountry(selected ? 'ALL' : b.key)
                      }
                      className={cn(
                        'card-interactive flex cursor-pointer flex-col justify-between gap-2 rounded-xl border p-2.5 text-left transition-all duration-150',
                        selected
                          ? 'border-blue-500/50 bg-blue-500/[0.06] ring-1 ring-blue-500/40 dark:border-blue-400/50 dark:bg-blue-500/[0.11]'
                          : 'border-zinc-200/85 bg-[#FBFBFD] hover:border-zinc-300 hover:bg-white dark:border-white/[0.07] dark:bg-[#141418] dark:hover:border-white/[0.15] dark:hover:bg-[#18181C]',
                      )}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5">
                            <CountryBadge
                              code={b.code}
                              fallbackName={b.label}
                              labelMode="zh"
                              size="xs"
                            />
                            <span className="num-tabular font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                              {b.count} 台
                            </span>
                          </div>
                          {subPreview && (
                            <div
                              title={b.subRegions.join(' / ')}
                              className="mt-1 truncate text-[10.5px] text-zinc-500 dark:text-zinc-400"
                            >
                              {subPreview}
                            </div>
                          )}
                        </div>
                        <div className="num-tabular shrink-0 text-right">
                          <div
                            className={cn(
                              'font-mono-code text-[14px] font-semibold leading-none',
                              getScoreColorClass(b.avgScore),
                            )}
                          >
                            {b.avgScore.toFixed(1)}
                          </div>
                          <div className="mt-0.5 text-[9.5px] text-zinc-400 dark:text-zinc-500">
                            均分
                          </div>
                        </div>
                      </div>

                      <div className="num-tabular grid grid-cols-3 gap-1.5 border-t border-zinc-200/70 pt-1.5 text-[10.5px] dark:border-white/[0.06]">
                        <div className="min-w-0">
                          <div className="text-[9.5px] text-zinc-400 dark:text-zinc-500">
                            可用率
                          </div>
                          <div
                            className={cn(
                              'truncate font-mono-code font-semibold',
                              getUptimeColorClass(b.avgUptimePct),
                            )}
                          >
                            {b.avgUptimePct.toFixed(2)}%
                          </div>
                        </div>
                        <div className="min-w-0">
                          <div className="text-[9.5px] text-zinc-400 dark:text-zinc-500">
                            均 / P95
                          </div>
                          <div className="truncate font-mono-code font-medium text-zinc-700 dark:text-zinc-200">
                            <span className={getLatencyColorClass(b.avgLatencyMs)}>
                              {formatMs(b.avgLatencyMs, 0)}
                            </span>
                            <span className="text-zinc-400"> / </span>
                            <span>{formatMs(b.p95LatencyMs, 0)}</span>
                          </div>
                        </div>
                        <div className="min-w-0 text-right">
                          <div className="text-[9.5px] text-zinc-400 dark:text-zinc-500">
                            丢包率
                          </div>
                          <div
                            className={cn(
                              'truncate font-mono-code font-semibold',
                              getLossColorClass(b.avgLossPct),
                            )}
                          >
                            {b.avgLossPct.toFixed(2)}%
                          </div>
                        </div>
                      </div>
                    </button>
                  )
                })}
              </div>
            )}
          </SurfaceCard>
        )}

        {/* 3. Trend Chart (8 cols) + Grade Distribution & Spotlights (4 cols) */}
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
          <SurfaceCard
            padding="none"
            className="flex h-[300px] flex-col overflow-hidden lg:col-span-8"
          >
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3.5 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
              <div className="flex flex-wrap items-center gap-2">
                <SegmentedControl<ChartMode>
                  size="xs"
                  value={chartMode}
                  onChange={setChartMode}
                  options={[
                    {
                      value: 'global',
                      label: activeRegionBucket
                        ? `${activeRegionBucket.label}趋势`
                        : '全局趋势',
                    },
                    { value: 'server', label: '单台详情' },
                    { value: 'compare', label: '多台对比' },
                  ]}
                />
                {activeRegionBucket && chartMode !== 'server' && (
                  <Badge tone="accent" dot size="xs" className="num-tabular">
                    {activeRegionBucket.label} · {activeRegionBucket.count} 台聚合
                  </Badge>
                )}
                {chartMode === 'server' && serverSelectOptions.length > 0 && (
                  <FieldSelect
                    size="sm"
                    value={inspectedServer?.serverId ?? ''}
                    onChange={setInspectedServerId}
                    options={serverSelectOptions}
                    className="w-56"
                  />
                )}
              </div>

              {chartMode === 'compare' ? (
                <div className="flex flex-wrap items-center gap-2.5 text-[10.5px] text-zinc-500">
                  {compareTargets.map((srv, idx) => (
                    <span
                      key={srv.serverId}
                      className="inline-flex items-center gap-1"
                    >
                      <span
                        className="h-2 w-2 rounded-full"
                        style={{
                          backgroundColor:
                            COMPARE_LINE_COLORS[idx % COMPARE_LINE_COLORS.length],
                        }}
                      />
                      <span className="max-w-[100px] truncate">
                        {maskText(srv.serverName)}
                      </span>
                    </span>
                  ))}
                </div>
              ) : (
                <div className="flex items-center gap-3 text-[10.5px] text-zinc-500">
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-full bg-blue-500" /> 平均延迟
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-full bg-amber-500" />
                    {chartMode === 'server' ? '峰值延迟' : 'P95 延迟'}
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-sm bg-rose-500/75" /> 丢包率 %
                  </span>
                </div>
              )}
            </div>

            <div className="min-h-0 flex-1 px-2.5 py-2.5">
              {chartMode === 'compare' ? (
                <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                  <LineChart
                    data={compareChartData}
                    margin={{ top: 6, right: 12, left: -10, bottom: 0 }}
                  >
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
                      tick={{ fontSize: 10.5, fill: axisTickColor }}
                      tickLine={false}
                      axisLine={false}
                      tickFormatter={(v) => `${v}ms`}
                      width={54}
                    />
                    <Tooltip
                      contentStyle={{
                        backgroundColor: isDark ? '#141418' : '#ffffff',
                        borderColor: isDark
                          ? 'rgba(255,255,255,0.1)'
                          : '#e4e4e7',
                        borderRadius: 12,
                        fontSize: 11.5,
                      }}
                    />
                    {compareTargets.map((srv, idx) => (
                      <Line
                        key={srv.serverId}
                        type="monotone"
                        dataKey={`s${idx}`}
                        name={maskText(srv.serverName)}
                        stroke={
                          COMPARE_LINE_COLORS[idx % COMPARE_LINE_COLORS.length]
                        }
                        strokeWidth={1.85}
                        dot={false}
                        connectNulls={false}
                        isAnimationActive={false}
                      />
                    ))}
                  </LineChart>
                </ResponsiveContainer>
              ) : (
                <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                  <ComposedChart
                    data={globalOrServerChartData}
                    margin={{ top: 6, right: 8, left: -12, bottom: 0 }}
                  >
                    <defs>
                      <linearGradient id="repAvgGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop
                          offset="0%"
                          stopColor="#3b82f6"
                          stopOpacity={isDark ? 0.3 : 0.22}
                        />
                        <stop
                          offset="100%"
                          stopColor="#3b82f6"
                          stopOpacity={0.01}
                        />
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
                      contentStyle={{
                        backgroundColor: isDark ? '#141418' : '#ffffff',
                        borderColor: isDark
                          ? 'rgba(255,255,255,0.1)'
                          : '#e4e4e7',
                        borderRadius: 12,
                        fontSize: 11.5,
                      }}
                    />
                    <Bar
                      yAxisId="loss"
                      dataKey="lossPct"
                      name="丢包率 %"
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
                      name="平均延迟 ms"
                      stroke="#3b82f6"
                      strokeWidth={2}
                      fill="url(#repAvgGrad)"
                      connectNulls={false}
                      dot={false}
                      isAnimationActive={false}
                    />
                    <Line
                      yAxisId="ms"
                      type="monotone"
                      dataKey="peakMs"
                      name={chartMode === 'server' ? '峰值延迟 ms' : 'P95 延迟 ms'}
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

          {/* Right 4 cols: Grade distribution + Best/Worst Highlights */}
          <div className="flex flex-col gap-2.5 lg:col-span-4">
            <SurfaceCard padding="sm" className="shrink-0">
              <div className="mb-2 flex items-center justify-between">
                <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                  稳定性分级分布
                  {activeRegionBucket ? ` · ${activeRegionBucket.label}` : ''}
                </span>
                <span className="num-tabular text-[11px] text-zinc-400">
                  共 {scopedServers.length} 台
                </span>
              </div>
              <div className="space-y-1.5">
                {(
                  [
                    {
                      key: 'excellent',
                      label: '极佳稳定',
                      bar: 'bg-emerald-500',
                      text: 'text-emerald-600 dark:text-emerald-400',
                    },
                    {
                      key: 'good',
                      label: '良好稳定',
                      bar: 'bg-blue-500',
                      text: 'text-blue-600 dark:text-blue-400',
                    },
                    {
                      key: 'fair',
                      label: '存在波动',
                      bar: 'bg-amber-500',
                      text: 'text-amber-600 dark:text-amber-400',
                    },
                    {
                      key: 'poor',
                      label: '不稳定',
                      bar: 'bg-rose-500',
                      text: 'text-rose-600 dark:text-rose-400',
                    },
                  ] as const
                ).map((tier) => {
                  const count =
                    scopedSummary.gradeDistribution?.[tier.key] ??
                    scopedServers.filter((s) => s.stabilityGrade === tier.key)
                      .length
                  const pct =
                    scopedServers.length > 0
                      ? (count / scopedServers.length) * 100
                      : 0
                  return (
                    <div
                      key={tier.key}
                      className="flex items-center gap-2 text-[11px]"
                    >
                      <span className="w-14 shrink-0 text-zinc-600 dark:text-zinc-300">
                        {tier.label}
                      </span>
                      <div className="h-2 flex-1 overflow-hidden rounded-full bg-zinc-100 dark:bg-white/[0.06]">
                        <div
                          style={{ width: `${pct}%` }}
                          className={cn('h-full rounded-full', tier.bar)}
                        />
                      </div>
                      <span
                        className={cn(
                          'num-tabular w-9 text-right font-mono-code font-semibold',
                          tier.text,
                        )}
                      >
                        {count} 台
                      </span>
                    </div>
                  )
                })}
              </div>
            </SurfaceCard>

            {bestServer && (
              <SurfaceCard
                padding="sm"
                interactive
                onClick={() => {
                  setInspectedServerId(bestServer.serverId)
                  setChartMode('server')
                }}
                className="flex-1"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5">
                    <Award className="h-3.5 w-3.5 text-emerald-500" />
                    <span className="text-[11.5px] font-semibold text-zinc-800 dark:text-zinc-100">
                      最稳定服务器
                    </span>
                  </div>
                  <Badge tone="emerald" size="xs" className="num-tabular">
                    {bestServer.stabilityScore.toFixed(1)} 分
                  </Badge>
                </div>
                <div className="mt-1.5 flex items-center gap-1.5">
                  <CountryBadge
                    code={bestServer.entryCountry}
                    fallbackName={bestServer.entryCountryName}
                    labelMode="zh"
                    size="xs"
                  />
                  {(() => {
                    const sub = formatSubRegionLabel(
                      bestServer.entryCity,
                      getCountryNameZh(
                        bestServer.entryCountry,
                        bestServer.entryCountryName,
                      ),
                    )
                    return sub ? (
                      <span className="shrink-0 text-[11px] text-zinc-500 dark:text-zinc-400">
                        {sub}
                      </span>
                    ) : null
                  })()}
                  <span className="truncate text-[12px] font-semibold text-zinc-900 dark:text-zinc-50">
                    {maskText(bestServer.serverName)}
                  </span>
                  {authenticated && bestServer.hidden && (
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
                <div className="num-tabular mt-1 flex flex-wrap items-center gap-x-2.5 text-[11px] text-zinc-500">
                  <span>可用率 {bestServer.uptimePct.toFixed(2)}%</span>
                  <span>P95 {formatMs(bestServer.latencyP95Ms, 1)}</span>
                  <span>丢包 {bestServer.lossAvgPct.toFixed(1)}%</span>
                </div>
              </SurfaceCard>
            )}

            {worstServer && worstServer.serverId !== bestServer?.serverId && (
              <SurfaceCard
                padding="sm"
                interactive
                onClick={() => {
                  setInspectedServerId(worstServer.serverId)
                  setChartMode('server')
                }}
                className="flex-1"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5">
                    <AlertTriangle className="h-3.5 w-3.5 text-amber-500" />
                    <span className="text-[11.5px] font-semibold text-zinc-800 dark:text-zinc-100">
                      波动最大 / 需关注
                    </span>
                  </div>
                  <Badge
                    tone={
                      getStabilityGradeMeta(worstServer.stabilityGrade)
                        .badgeTone
                    }
                    size="xs"
                    className="num-tabular"
                  >
                    {worstServer.stabilityScore.toFixed(1)} 分
                  </Badge>
                </div>
                <div className="mt-1.5 flex items-center gap-1.5">
                  <CountryBadge
                    code={worstServer.entryCountry}
                    fallbackName={worstServer.entryCountryName}
                    labelMode="zh"
                    size="xs"
                  />
                  {(() => {
                    const sub = formatSubRegionLabel(
                      worstServer.entryCity,
                      getCountryNameZh(
                        worstServer.entryCountry,
                        worstServer.entryCountryName,
                      ),
                    )
                    return sub ? (
                      <span className="shrink-0 text-[11px] text-zinc-500 dark:text-zinc-400">
                        {sub}
                      </span>
                    ) : null
                  })()}
                  <span className="truncate text-[12px] font-semibold text-zinc-900 dark:text-zinc-50">
                    {maskText(worstServer.serverName)}
                  </span>
                  {authenticated && worstServer.hidden && (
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
                <div className="num-tabular mt-1 flex flex-wrap items-center gap-x-2.5 text-[11px] text-zinc-500">
                  <span>可用率 {worstServer.uptimePct.toFixed(2)}%</span>
                  <span>中断 {worstServer.outageCount} 次</span>
                  <span>丢包 {worstServer.lossAvgPct.toFixed(1)}%</span>
                </div>
              </SurfaceCard>
            )}
          </div>
        </div>

        {/* 4. Sortable Per-Server Stability Table */}
        <SurfaceCard padding="none">
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-t-2xl border-b border-zinc-200/80 px-3.5 py-2.5 dark:border-white/[0.07]">
            <SectionHeader
              icon={<Server className="h-3.5 w-3.5" />}
              title={`各服务器稳定性综合排行 (${filteredServers.length}/${servers.length})`}
              subtitle="点击任意行在上方切换该服务器的完整历史时序曲线"
            />
            <div className="flex flex-wrap items-center gap-1.5">
              <FieldSelect
                size="sm"
                value={countryFilter}
                onChange={handleSelectCountry}
                options={countrySelectOptions}
                className="w-32"
              />
              <SegmentedControl<TableGroupMode>
                size="xs"
                value={groupByRegion ? 'region' : 'rank'}
                onChange={(v) => setGroupByRegion(v === 'region')}
                options={[
                  { value: 'rank', label: '综合排行' },
                  { value: 'region', label: '按地区分组' },
                ]}
              />
              <SearchSuggestInput
                size="xs"
                storageKey="owncore-search-report"
                value={tableSearch}
                onChange={setTableSearch}
                suggestions={searchSuggestions}
                placeholder="搜索名称、主机、地区..."
                className="w-48"
                ariaLabel="搜索稳定性汇报服务器"
              />
              <SegmentedControl<TableFilter>
                size="xs"
                value={tableFilter}
                onChange={setTableFilter}
                options={[
                  { value: 'all', label: '全部' },
                  { value: 'healthy', label: '极佳与良好' },
                  { value: 'issues', label: '波动与异常' },
                  { value: 'route', label: '路由异常' },
                ]}
              />
            </div>
          </div>

          <div className="overflow-x-auto rounded-b-2xl">
            <table className="w-full min-w-[1040px] border-collapse text-left text-xs">
              <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                  <th className="w-[50px] px-3 py-2">排名</th>
                  <th className="w-[144px] px-2 py-2">地区</th>
                  <th className="w-[220px] px-2 py-2">服务器 / 主机 IP</th>
                  <th className="w-[100px] px-2 py-2">
                    <button
                      type="button"
                      onClick={() => handleSort('score')}
                      className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <span>稳定性评分</span>
                      <SortIcon col="score" />
                    </button>
                  </th>
                  <th className="w-[96px] px-2 py-2">
                    <button
                      type="button"
                      onClick={() => handleSort('uptime')}
                      className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <span>可用率 / 中断</span>
                      <SortIcon col="uptime" />
                    </button>
                  </th>
                  <th className="w-[144px] px-2 py-2">
                    <button
                      type="button"
                      onClick={() => handleSort('p95Ms')}
                      className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <span>延迟 (均 / P95)</span>
                      <SortIcon col="p95Ms" />
                    </button>
                  </th>
                  <th className="w-[62px] px-2 py-2">
                    <button
                      type="button"
                      onClick={() => handleSort('jitter')}
                      className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <span>抖动</span>
                      <SortIcon col="jitter" />
                    </button>
                  </th>
                  <th className="w-[74px] px-2 py-2">
                    <button
                      type="button"
                      onClick={() => handleSort('loss')}
                      className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <span>丢包</span>
                      <SortIcon col="loss" />
                    </button>
                  </th>
                  <th className="w-[94px] px-2 py-2">趋势</th>
                  <th className="min-w-[185px] px-2.5 py-2">
                    <button
                      type="button"
                      onClick={() => handleSort('routeChanges')}
                      className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <span>路由路径与漂移</span>
                      <SortIcon col="routeChanges" />
                    </button>
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                {filteredServers.length === 0 ? (
                  <tr>
                    <td
                      colSpan={10}
                      className="py-10 text-center text-xs text-zinc-400 dark:text-zinc-500"
                    >
                      当前筛选条件下没有匹配的服务器
                    </td>
                  </tr>
                ) : groupByRegion ? (
                  groupedFilteredBuckets.map((bucket) => {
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
                                  tone="neutral"
                                  size="xs"
                                  className="num-tabular"
                                >
                                  {bucket.count} 台
                                </Badge>
                                {subPreview && (
                                  <span className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                                    {subPreview}
                                  </span>
                                )}
                              </div>
                              <div className="num-tabular flex flex-wrap items-center gap-3 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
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
                                <span>
                                  可用率{' '}
                                  <strong
                                    className={cn(
                                      'font-semibold',
                                      getUptimeColorClass(bucket.avgUptimePct),
                                    )}
                                  >
                                    {bucket.avgUptimePct.toFixed(2)}%
                                  </strong>
                                </span>
                                <span>
                                  均 / P95{' '}
                                  <strong
                                    className={cn(
                                      'font-semibold',
                                      getLatencyColorClass(bucket.avgLatencyMs),
                                    )}
                                  >
                                    {formatMs(bucket.avgLatencyMs, 1)}
                                  </strong>
                                  {' / '}
                                  {formatMs(bucket.p95LatencyMs, 0)}
                                </span>
                                <span>
                                  丢包{' '}
                                  <strong
                                    className={cn(
                                      'font-semibold',
                                      getLossColorClass(bucket.avgLossPct),
                                    )}
                                  >
                                    {bucket.avgLossPct.toFixed(2)}%
                                  </strong>
                                </span>
                              </div>
                            </div>
                          </td>
                        </tr>
                        {bucket.items.map((s, idx) => renderServerRow(s, idx))}
                      </Fragment>
                    )
                  })
                ) : (
                  filteredServers.map((s, idx) => renderServerRow(s, idx))
                )}
              </tbody>
            </table>
          </div>
        </SurfaceCard>

        {/* 5. Incident Timeline Filter */}
        <SurfaceCard padding="none" className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 px-3.5 py-2.5 dark:border-white/[0.07]">
            <SectionHeader
              icon={<AlertTriangle className="h-3.5 w-3.5 text-amber-500" />}
              title={`周期异常与路由审计流 (${filteredEvents.length})`}
              subtitle={
                activeRegionBucket
                  ? `已按地区筛选：${activeRegionBucket.label} · 按时间倒序记录中断、恢复、丢包与路由漂移`
                  : '按时间倒序记录中断、恢复、丢包超限、延迟飙升与路由漂移事件'
              }
            />
            <SegmentedControl<EventFilter>
              size="xs"
              value={eventFilter}
              onChange={setEventFilter}
              options={[
                { value: 'all', label: '全部' },
                { value: 'outage', label: '中断与恢复' },
                { value: 'loss', label: '丢包超限' },
                { value: 'latency', label: '延迟超限' },
                { value: 'route', label: '路由与绕路' },
              ]}
            />
          </div>

          {filteredEvents.length === 0 ? (
            <div className="flex items-center justify-center gap-2 py-8 text-xs text-zinc-500 dark:text-zinc-400">
              <CheckCircle2 className="h-4 w-4 text-emerald-500" />
              <span>该筛选条件下无异常事件记录</span>
            </div>
          ) : (
            <div className="max-h-72 divide-y divide-zinc-100 overflow-y-auto dark:divide-white/[0.05]">
              {filteredEvents.map((ev, idx) => {
                const meta = getAlertEventMeta(ev.eventType, ev.severity)
                return (
                  <div
                    key={ev.id ?? `${ev.tsUnix}-${idx}`}
                    onClick={() => {
                      if (ev.targetId) {
                        setInspectedServerId(ev.targetId)
                        setChartMode('server')
                      }
                    }}
                    className="flex cursor-pointer flex-wrap items-center gap-2 px-3.5 py-2 text-xs transition-colors hover:bg-zinc-50 dark:hover:bg-white/[0.03]"
                  >
                    <span className="num-tabular w-28 shrink-0 font-mono-code text-[11px] text-zinc-400">
                      {formatDateTime(ev.tsUnix || ev.timestamp)}
                    </span>
                    <Badge tone={meta.tone} dot size="xs">
                      {meta.label}
                    </Badge>
                    {ev.targetName && (
                      <span className="font-medium text-zinc-900 dark:text-zinc-100">
                        {maskText(ev.targetName)}
                      </span>
                    )}
                    <span className="min-w-0 flex-1 truncate text-[11.5px] text-zinc-600 dark:text-zinc-300">
                      {maskText(ev.detail || ev.title)}
                    </span>
                  </div>
                )
              })}
            </div>
          )}
        </SurfaceCard>
      </div>
    </div>
  )
}
