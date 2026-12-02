import { Fragment, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  BarChart3,
  Check,
  Clock,
  Copy,
  FileJson,
  FileText,
  Globe,
  Layers,
  Lock,
  Server,
  ShieldAlert,
  ShieldCheck,
  TrendingUp,
} from 'lucide-react'
import {
  Area,
  Bar,
  BarChart,
  CartesianGrid,
  ComposedChart,
  Line,
  LineChart,
  ReferenceArea,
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
import {
  Badge,
  Button,
  EmptyState,
  FieldSelect,
  SectionHeader,
  SegmentedControl,
  SurfaceCard,
  cn,
  type BadgeTone,
} from '../../components/ui'
import type {
  DayTypeFilter,
  DeltaSeverity,
  MetricDelta,
  ReportRange,
  ServerWindowBreakdown,
  ThemeMode,
  TimeWindowAnalysis,
  WindowMetricBucket,
} from '../../types/api'
import {
  extractErrorMessage,
  formatDateTime,
  formatMs,
  getLatencyColorClass,
  getLossColorClass,
  getScoreColorClass,
} from '../../utils/format'
import { getCountryNameZh } from '../../utils/geoCoords'
import { usePrivacy } from '../../utils/privacy'
import {
  aggregateByRegion,
  buildRegionSelectOptions,
  formatSubRegionLabel,
  formatSubRegionsPreview,
  resolveRegionKey,
} from '../../utils/regionAggregate'

interface WindowAnalysisPanelProps {
  probeId: string
  theme: ThemeMode
  authenticated?: boolean
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type AnalysisChartTab = 'hourly' | 'bars' | 'daily'
type SeverityFilter = 'all' | 'degraded' | 'elevated' | 'stable'
type GroupViewMode = 'flat' | 'region'
type TableSortKey = 'worstPct' | 'worstMs' | 'baselineMs' | 'name'

const WINDOW_LINE_COLORS = [
  '#10b981', // emerald (baseline)
  '#3b82f6', // blue
  '#8b5cf6', // violet
  '#f43f5e', // rose (peak)
  '#f59e0b', // amber
  '#06b6d4', // cyan
]

function getDeltaMeta(severity?: DeltaSeverity): {
  label: string
  tone: BadgeTone
  textClass: string
} {
  switch (severity) {
    case 'improved':
      return {
        label: '延迟下降',
        tone: 'emerald',
        textClass: 'text-emerald-600 dark:text-emerald-400',
      }
    case 'elevated':
      return {
        label: '轻度抬升',
        tone: 'amber',
        textClass: 'text-amber-600 dark:text-amber-400',
      }
    case 'degraded':
      return {
        label: '显著劣化',
        tone: 'rose',
        textClass: 'text-rose-600 dark:text-rose-400',
      }
    case 'stable':
    default:
      return {
        label: '基本平稳',
        tone: 'neutral',
        textClass: 'text-zinc-600 dark:text-zinc-300',
      }
  }
}

function formatSignedMs(v: number): string {
  const sign = v > 0 ? '+' : ''
  return `${sign}${v.toFixed(1)} ms`
}

function formatSignedPct(v: number): string {
  const sign = v > 0 ? '+' : ''
  return `${sign}${v.toFixed(1)}%`
}

function formatDeltaSummary(delta?: MetricDelta): string {
  if (!delta || !delta.available) return '—'
  return `${formatSignedMs(delta.avgMsDelta)} / ${formatSignedPct(delta.avgMsPct)}`
}

function getDayTypeLabel(dt: DayTypeFilter): string {
  switch (dt) {
    case 'weekday':
      return '仅工作日'
    case 'weekend':
      return '仅周末'
    default:
      return '全部日期'
  }
}

function parseStartHour(hhmm: string): number {
  const parts = hhmm.split(':')
  const h = Number(parts[0])
  return Number.isFinite(h) ? Math.max(0, Math.min(24, h)) : 0
}

function pickWorstPeakInBucket(items: ServerWindowBreakdown[]): {
  worstDeltaPct: number
  worstDeltaAvgMs: number
  worstSeverity: DeltaSeverity
  worstWindowName: string
} {
  let worst = items[0]
  for (const s of items) {
    if (!worst || s.worstDeltaPct > worst.worstDeltaPct) {
      worst = s
    }
  }
  return {
    worstDeltaPct: worst?.worstDeltaPct ?? 0,
    worstDeltaAvgMs: worst?.worstDeltaAvgMs ?? 0,
    worstSeverity: worst?.worstSeverity ?? 'stable',
    worstWindowName: worst?.worstWindowName ?? '',
  }
}

function buildWindowAnalysisMarkdown(
  analysis: TimeWindowAnalysis,
  maskHost: (host?: string) => string,
  maskText: (text?: string) => string,
): string {
  const lines: string[] = [
    `# OwnCore.Ping 分时段 Ping 变化分析（${analysis.range}）`,
    '',
    `- **观测视角**：${maskText(analysis.probeNodeName)}`,
    `- **统计区间**：${formatDateTime(analysis.fromUnix)} -> ${formatDateTime(analysis.toUnix)}（时区 ${analysis.timezone}）`,
    `- **日期筛选**：${getDayTypeLabel(analysis.dayType)}${analysis.groupName ? ` · 分组：${analysis.groupName}` : ''}`,
    `- **基线时段**：${analysis.baselineLabel}`,
    `- **覆盖规模**：${analysis.serverCount} 台服务器 · 累计 ${analysis.totalSamples.toLocaleString()} 次采样`,
    '',
  ]

  if (analysis.summary) {
    lines.push('## 核心结论', '', maskText(analysis.summary), '')
  }

  lines.push(
    '## 各时段延迟对比',
    '',
    '| 时段 | 时间范围 | 平均延迟 | P95 延迟 | 抖动 | 丢包率 | 可用率 | 稳定性分 | 相对基线 |',
    '| --- | --- | --- | --- | --- | --- | --- | --- | --- |',
  )
  for (const w of analysis.windows) {
    const deltaStr = w.isBaseline
      ? '基线时段'
      : formatDeltaSummary(w.vsBaseline)
    lines.push(
      `| ${w.windowName} | ${w.startTime}-${w.endTime} | ${w.latencyAvgMs.toFixed(1)} ms | ${w.latencyP95Ms.toFixed(1)} ms | ${w.jitterAvgMs.toFixed(1)} ms | ${w.lossAvgPct.toFixed(2)}% | ${w.uptimePct.toFixed(2)}% | ${w.stabilityScore.toFixed(1)} | ${deltaStr} |`,
    )
  }

  lines.push('', '## 服务器高峰膨胀排行', '')
  const headerWinCols = analysis.windows.map((w) => w.windowName)
  lines.push(
    `| 服务器 | 地区 | 主机 | 基线均值 | ${headerWinCols.join(' | ')} | 最大高峰抬升 |`,
    `| --- | --- | --- | --- | ${headerWinCols.map(() => '---').join(' | ')} | --- |`,
  )
  for (const s of analysis.servers) {
    const cc = getCountryNameZh(s.entryCountry, s.entryCountryName)
    const cells = analysis.windows.map((w) => {
      const b = s.windows.find((x) => x.windowId === w.windowId)
      if (!b || b.sampleCount === 0) return '—'
      return `${b.latencyAvgMs.toFixed(1)} ms (${b.lossAvgPct.toFixed(1)}%)`
    })
    const worst = s.worstWindowName
      ? `${s.worstWindowName} ${formatSignedMs(s.worstDeltaAvgMs)} (${formatSignedPct(s.worstDeltaPct)})`
      : '平稳'
    lines.push(
      `| ${maskText(s.serverName)} | ${cc} | \`${maskHost(s.host)}\` | ${s.baselineAvgMs.toFixed(1)} ms | ${cells.join(' | ')} | ${worst} |`,
    )
  }

  if (analysis.recommendations && analysis.recommendations.length > 0) {
    lines.push('', '## 选线与优化建议', '')
    for (const rec of analysis.recommendations) {
      lines.push(`- ${maskText(rec)}`)
    }
  }
  return lines.join('\n')
}

export function WindowAnalysisPanel({
  probeId,
  theme,
  authenticated = false,
  onNotify,
}: WindowAnalysisPanelProps) {
  const { maskHost, maskIP, maskText, privacyMode } = usePrivacy()
  const [range, setRange] = useState<ReportRange>('7d')
  const [dayType, setDayType] = useState<DayTypeFilter>('all')
  const [group, setGroup] = useState<string>('')
  const [analysis, setAnalysis] = useState<TimeWindowAnalysis | null>(null)
  const [loading, setLoading] = useState(true)

  const [chartTab, setChartTab] = useState<AnalysisChartTab>('hourly')
  const [drillServerId, setDrillServerId] = useState<string>('')
  const [countryFilter, setCountryFilter] = useState<string>('ALL')
  const [groupByRegion, setGroupByRegion] = useState<boolean>(false)
  const [tableSearch, setTableSearch] = useState('')
  const [severityFilter, setSeverityFilter] = useState<SeverityFilter>('all')
  const [sortKey, setSortKey] = useState<TableSortKey>('worstPct')
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc')
  const [copiedMd, setCopiedMd] = useState(false)

  const chartCardRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    api
      .getWindowAnalysis({
        probeId,
        range,
        dayType,
        group: group || undefined,
      })
      .then((res) => {
        if (!cancelled) {
          setAnalysis(res)
          setDrillServerId((cur) =>
            cur && res.servers.some((s) => s.serverId === cur) ? cur : '',
          )
        }
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载时段对比分析失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [probeId, range, dayType, group, privacyMode, authenticated, onNotify])

  const windows = analysis?.windows ?? []
  const servers = analysis?.servers ?? []

  const regionBuckets = useMemo(
    () =>
      aggregateByRegion(servers, (s) => {
        const validWins = s.windows.filter((w) => w.sampleCount > 0)
        const avgScore =
          validWins.length > 0
            ? validWins.reduce((acc, w) => acc + w.stabilityScore, 0) /
              validWins.length
            : 0
        return {
          entryCountry: s.entryCountry,
          entryCountryName: s.entryCountryName,
          entryCity: s.entryCity,
          resolvedIp: s.resolvedIp,
          reachable: s.baselineAvgMs > 0 || validWins.length > 0,
          latencyMs: s.baselineAvgMs,
          score: avgScore,
        }
      }),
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

  const regionSummaryChips = useMemo(
    () =>
      regionBuckets.map((b) => ({
        ...b,
        ...pickWorstPeakInBucket(b.items),
      })),
    [regionBuckets],
  )

  const countrySelectOptions = useMemo(
    () => buildRegionSelectOptions(regionBuckets),
    [regionBuckets],
  )

  const groupOptions = useMemo(() => {
    const groups = analysis?.availableGroups ?? []
    return [
      { value: '', label: '全部分组' },
      ...groups.map((g) => ({ value: g, label: g })),
    ]
  }, [analysis])

  const drillServerOptions = useMemo(
    () => [
      { value: '', label: '全部服务器均值' },
      ...servers.map((s) => ({
        value: s.serverId,
        label: `${getCountryNameZh(s.entryCountry, s.entryCountryName)} · ${maskText(s.serverName)} (${formatSignedPct(s.worstDeltaPct)})`,
      })),
    ],
    [servers, maskText],
  )

  const selectedDrillServer = useMemo(
    () => servers.find((s) => s.serverId === drillServerId) ?? null,
    [servers, drillServerId],
  )

  const maxWindowAvg = useMemo(
    () => Math.max(1, ...windows.map((w) => w.latencyAvgMs)),
    [windows],
  )

  // Highlight non-baseline peak intervals in the 24h hourly profile chart
  const peakReferenceAreas = useMemo(() => {
    const areas: Array<{
      key: string
      x1: string
      x2: string
      fill: string
      label: string
    }> = []
    windows.forEach((w) => {
      if (w.isBaseline) return
      const startH = parseStartHour(w.startTime)
      const endH = parseStartHour(w.endTime)
      const isDegraded =
        w.vsBaseline.severity === 'degraded' ||
        w.vsBaseline.severity === 'elevated'
      if (!isDegraded) return
      const fill =
        w.vsBaseline.severity === 'degraded'
          ? 'rgba(244, 63, 94, 0.08)'
          : 'rgba(245, 158, 11, 0.07)'
      if (endH > startH) {
        const clampedEnd = Math.min(23, Math.max(startH, endH - 1))
        areas.push({
          key: w.windowId,
          x1: `${String(startH).padStart(2, '0')}:00`,
          x2: `${String(clampedEnd).padStart(2, '0')}:00`,
          fill,
          label: w.windowName,
        })
      } else if (endH < startH) {
        areas.push({
          key: `${w.windowId}-a`,
          x1: `${String(startH).padStart(2, '0')}:00`,
          x2: '23:00',
          fill,
          label: w.windowName,
        })
        if (endH > 0) {
          areas.push({
            key: `${w.windowId}-b`,
            x1: '00:00',
            x2: `${String(Math.min(23, endH - 1)).padStart(2, '0')}:00`,
            fill,
            label: w.windowName,
          })
        }
      }
    })
    return areas
  }, [windows])

  const hourlyChartData = useMemo(() => {
    const pts = analysis?.hourlyProfile ?? []
    return pts.map((p) => ({
      label: p.label || `${String(p.hour).padStart(2, '0')}:00`,
      windowName: p.windowName || '',
      avgMs: p.sampleCount > 0 ? Number(p.avgMs.toFixed(1)) : null,
      p95Ms: p.sampleCount > 0 ? Number(p.p95Ms.toFixed(1)) : null,
      jitterMs: Number(p.jitterMs.toFixed(1)),
      lossPct: Number(p.lossPct.toFixed(2)),
      sampleCount: p.sampleCount,
    }))
  }, [analysis])

  const barChartData = useMemo(
    () =>
      windows.map((w) => ({
        name: w.windowName,
        timeRange: `${w.startTime}-${w.endTime}`,
        avgMs: Number(w.latencyAvgMs.toFixed(1)),
        p95Ms: Number(w.latencyP95Ms.toFixed(1)),
        lossPct: Number(w.lossAvgPct.toFixed(2)),
      })),
    [windows],
  )

  const dailyChartMeta = useMemo(() => {
    const src =
      selectedDrillServer?.dailyTrends &&
      selectedDrillServer.dailyTrends.length > 0
        ? selectedDrillServer.dailyTrends
        : analysis?.dailyTrends ?? []
    const byDate = new Map<string, Record<string, string | number | null>>()
    for (const pt of src) {
      let row = byDate.get(pt.date)
      if (!row) {
        row = {
          date: pt.date.length >= 10 ? pt.date.slice(5) : pt.date,
          fullDate: pt.date,
        }
        byDate.set(pt.date, row)
      }
      row[pt.windowId] = pt.sampleCount > 0 ? Number(pt.avgMs.toFixed(1)) : null
    }
    const rows = Array.from(byDate.entries())
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([, row]) => row)
    return { rows }
  }, [analysis, selectedDrillServer])

  const searchSuggestions = useMemo<SearchSuggestionItem[]>(() => {
    const items: SearchSuggestionItem[] = []
    const cityMap = new Map<
      string,
      { label: string; countryLabel: string; countryCode: string; count: number }
    >()
    const groupMap = new Map<string, number>()
    const carrierMap = new Map<string, number>()

    for (const chip of regionSummaryChips) {
      items.push({
        value: chip.label,
        label:
          chip.key === 'PRIVATE'
            ? '内网节点'
            : chip.key === 'UNKNOWN'
              ? '未识别地区'
              : `${chip.label}地区`,
        category: '国家地区',
        sublabel: `${chip.count} 台 · 峰值 ${formatSignedPct(chip.worstDeltaPct)}`,
        countryCode: chip.code,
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
      const grp = (s.groupName ?? '').trim()
      if (grp) groupMap.set(grp, (groupMap.get(grp) ?? 0) + 1)
      const carrier = (s.primaryCarrier ?? '').trim()
      if (carrier) carrierMap.set(carrier, (carrierMap.get(carrier) ?? 0) + 1)
    }

    for (const city of cityMap.values()) {
      items.push({
        value: city.label,
        label: city.label,
        category: '城市区域',
        sublabel: `${city.countryLabel} · ${city.count} 台`,
        countryCode: city.countryCode,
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

    for (const [carrier, count] of carrierMap.entries()) {
      items.push({
        value: carrier,
        label: carrier,
        category: '骨干线路',
        sublabel: `${count} 台服务器`,
      })
    }

    for (const s of servers) {
      const resolved = resolveRegionKey(
        s.entryCountry,
        s.entryCountryName,
        s.resolvedIp,
      )
      const safeName = maskText(s.serverName)
      const safeHost = maskHost(s.host)
      items.push({
        value: safeName,
        label: safeName,
        category: '服务器',
        sublabel: `${resolved.label} · ${formatSignedPct(s.worstDeltaPct)}${safeHost ? ` · ${safeHost}` : ''}`,
        countryCode: resolved.code,
        statusDot:
          s.worstSeverity === 'degraded'
            ? 'rose'
            : s.worstSeverity === 'improved' || s.worstSeverity === 'stable'
              ? 'emerald'
              : 'neutral',
      })
    }

    return items
  }, [regionSummaryChips, servers, maskHost, maskText])

  const filteredServers = useMemo(() => {
    const q = tableSearch.trim().toLowerCase()
    const list = servers.filter((s) => {
      if (countryFilter !== 'ALL') {
        const rk = resolveRegionKey(
          s.entryCountry,
          s.entryCountryName,
          s.resolvedIp,
        ).key
        if (rk !== countryFilter) return false
      }
      if (severityFilter === 'degraded' && s.worstSeverity !== 'degraded') {
        return false
      }
      if (severityFilter === 'elevated' && s.worstSeverity !== 'elevated') {
        return false
      }
      if (
        severityFilter === 'stable' &&
        s.worstSeverity !== 'stable' &&
        s.worstSeverity !== 'improved'
      ) {
        return false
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
        case 'worstMs':
          return (a.worstDeltaAvgMs - b.worstDeltaAvgMs) * dir
        case 'baselineMs':
          return (a.baselineAvgMs - b.baselineAvgMs) * dir
        case 'name':
          return a.serverName.localeCompare(b.serverName) * dir
        case 'worstPct':
        default:
          return (a.worstDeltaPct - b.worstDeltaPct) * dir
      }
    })
  }, [
    servers,
    countryFilter,
    tableSearch,
    severityFilter,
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
            reachable: s.baselineAvgMs > 0,
            latencyMs: s.baselineAvgMs,
          }))
        : [],
    [groupByRegion, filteredServers],
  )

  const handleSort = (col: TableSortKey) => {
    if (sortKey === col) {
      setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))
    } else {
      setSortKey(col)
      setSortDir(col === 'baselineMs' || col === 'name' ? 'asc' : 'desc')
    }
  }

  const SortIcon = ({ col }: { col: TableSortKey }) => {
    if (sortKey !== col) return <ArrowUpDown className="h-3 w-3 opacity-35" />
    return sortDir === 'asc' ? (
      <ArrowUp className="h-3 w-3 text-blue-500" />
    ) : (
      <ArrowDown className="h-3 w-3 text-blue-500" />
    )
  }

  const handleInspectServer = (srv: ServerWindowBreakdown) => {
    setDrillServerId(srv.serverId)
    setChartTab('daily')
    chartCardRef.current?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
  }

  const handleCopyMarkdown = async () => {
    if (!analysis) return
    try {
      const md = buildWindowAnalysisMarkdown(analysis, maskHost, maskText)
      await navigator.clipboard.writeText(md)
      setCopiedMd(true)
      window.setTimeout(() => setCopiedMd(false), 2000)
      onNotify('success', '已复制分时段分析 Markdown 摘要')
    } catch (err) {
      onNotify('error', '复制摘要失败', extractErrorMessage(err))
    }
  }

  const handleExport = (format: 'md' | 'json') => {
    if (!analysis) return
    if (isDemoMode()) {
      const content =
        format === 'md'
          ? buildWindowAnalysisMarkdown(analysis, maskHost, maskText)
          : JSON.stringify(analysis, null, 2)
      const blob = new Blob([content], {
        type:
          format === 'md'
            ? 'text/markdown;charset=utf-8'
            : 'application/json;charset=utf-8',
      })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `owncore-ping-windows-${range}-${dayType}.${format}`
      a.click()
      URL.revokeObjectURL(url)
      onNotify('success', `已导出 ${format.toUpperCase()} 分时段分析报告`)
      return
    }
    const url = api.getWindowAnalysisExportUrl({
      probeId,
      range,
      dayType,
      group: group || undefined,
      format,
    })
    window.open(url, '_blank', 'noopener')
  }

  const isDark = theme === 'dark'
  const gridStroke = isDark ? 'rgba(255,255,255,0.06)' : 'rgba(24,24,27,0.07)'
  const axisTickColor = '#71717a'
  const tooltipStyle = {
    backgroundColor: isDark ? '#141418' : '#ffffff',
    borderColor: isDark ? 'rgba(255,255,255,0.1)' : '#e4e4e7',
    borderRadius: 12,
    fontSize: 11.5,
  }

  const tableColSpan = 4 + windows.length

  const renderBreakdownRow = (s: ServerWindowBreakdown) => {
    const selected = chartTab === 'daily' && drillServerId === s.serverId
    const worstMeta = getDeltaMeta(s.worstSeverity)
    const ccZh = getCountryNameZh(s.entryCountry, s.entryCountryName)
    const subRegion = formatSubRegionLabel(s.entryCity, ccZh)
    return (
      <tr
        key={s.serverId}
        onClick={() => handleInspectServer(s)}
        className={cn(
          'cursor-pointer transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]',
          selected &&
            'bg-blue-500/[0.07] shadow-[inset_3px_0_0_#3b82f6] dark:bg-blue-500/[0.11]',
        )}
      >
        <td className="px-3 py-2">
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
        <td className="px-2 py-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="max-w-[155px] truncate font-medium text-zinc-900 dark:text-zinc-100">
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
            {s.groupName && (
              <Badge tone="neutral" size="xs">
                {s.groupName}
              </Badge>
            )}
            {s.primaryCarrier && (
              <Badge tone="accent" size="xs">
                {s.primaryCarrier}
              </Badge>
            )}
          </div>
          <div className="truncate font-mono-code text-[10px] text-zinc-400">
            {maskHost(s.host)}
          </div>
        </td>
        <td className="num-tabular px-2 py-2">
          <span className="font-mono-code font-semibold text-zinc-800 dark:text-zinc-100">
            {formatMs(s.baselineAvgMs, 1)}
          </span>
        </td>
        {windows.map((w) => {
          const b = s.windows.find((x) => x.windowId === w.windowId)
          if (!b || b.sampleCount === 0) {
            return (
              <td
                key={w.windowId}
                className="num-tabular px-2 py-2 text-zinc-400"
              >
                —
              </td>
            )
          }
          const dm = getDeltaMeta(b.vsBaseline.severity)
          return (
            <td key={w.windowId} className="num-tabular px-2 py-2">
              <div className="flex items-baseline gap-1.5">
                <span
                  className={cn(
                    'font-mono-code font-semibold',
                    getLatencyColorClass(b.latencyAvgMs),
                  )}
                >
                  {formatMs(b.latencyAvgMs, 1)}
                </span>
                {b.lossAvgPct > 0 && (
                  <span
                    className={cn(
                      'text-[10px] font-medium',
                      getLossColorClass(b.lossAvgPct),
                    )}
                  >
                    {b.lossAvgPct.toFixed(1)}%
                  </span>
                )}
              </div>
              <div className="text-[10px]">
                {b.isBaseline ? (
                  <span className="text-zinc-400 dark:text-zinc-500">
                    基线参考
                  </span>
                ) : b.vsBaseline.available ? (
                  <span className={cn('font-mono-code', dm.textClass)}>
                    {formatSignedMs(b.vsBaseline.avgMsDelta)} (
                    {formatSignedPct(b.vsBaseline.avgMsPct)})
                  </span>
                ) : (
                  <span className="text-zinc-400">—</span>
                )}
              </div>
            </td>
          )
        })}
        <td className="num-tabular px-3 py-2">
          {s.worstWindowName ? (
            <div className="flex flex-col gap-0.5">
              <div className="flex items-center gap-1.5">
                <Badge tone={worstMeta.tone} dot size="xs">
                  {formatSignedMs(s.worstDeltaAvgMs)} /{' '}
                  {formatSignedPct(s.worstDeltaPct)}
                </Badge>
              </div>
              <span className="text-[10px] text-zinc-400 dark:text-zinc-500">
                峰值窗口：{s.worstWindowName}
              </span>
            </div>
          ) : (
            <Badge tone="neutral" size="xs">
              平稳
            </Badge>
          )}
        </td>
      </tr>
    )
  }

  return (
    <div className="page-enter min-h-0 flex-1 space-y-3 overflow-y-auto pr-1 pb-3">
      {/* 1. Controls Bar */}
      <SurfaceCard padding="sm">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex flex-wrap items-center gap-2">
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
            <SegmentedControl<DayTypeFilter>
              size="xs"
              value={dayType}
              onChange={setDayType}
              options={[
                { value: 'all', label: '全部' },
                { value: 'weekday', label: '仅工作日' },
                { value: 'weekend', label: '仅周末' },
              ]}
            />
            {groupOptions.length > 1 && (
              <FieldSelect
                size="sm"
                value={group}
                onChange={setGroup}
                options={groupOptions}
                className="w-36"
              />
            )}
          </div>

          <div className="flex shrink-0 flex-wrap items-center gap-1.5">
            <Button
              variant="secondary"
              size="xs"
              disabled={!analysis}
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
              disabled={!analysis}
              onClick={() => handleExport('md')}
            >
              <FileText className="h-3.5 w-3.5" />
              <span>Markdown</span>
            </Button>
            <Button
              variant="secondary"
              size="xs"
              disabled={!analysis}
              onClick={() => handleExport('json')}
            >
              <FileJson className="h-3.5 w-3.5" />
              <span>JSON</span>
            </Button>
          </div>
        </div>
      </SurfaceCard>

      {loading && !analysis ? (
        <div className="flex min-h-[260px] items-center justify-center text-xs text-zinc-400">
          正在按时间窗口聚合 Ping 分布与基线差值...
        </div>
      ) : !analysis || (windows.length === 0 && servers.length === 0) ? (
        <EmptyState
          icon={<Clock className="h-5 w-5" strokeWidth={1.65} />}
          title="暂无分时段对比分析数据"
          description="请确认已在后台启用时段规则并累计一定数量的探测样本，系统将自动按低峰/高峰窗口统计延迟与丢包变化。"
          className="w-full"
        />
      ) : (
        <>
          {/* 2. Executive Summary Card */}
          <SurfaceCard padding="md" tone="default">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="truncate text-[15.5px] font-semibold tracking-[-0.015em] text-zinc-950 dark:text-zinc-50">
                    分时段 Ping 变化分析 · {maskText(analysis.probeNodeName)}
                  </h2>
                  <Badge tone="accent" size="xs">
                    基线：{analysis.baselineLabel}
                  </Badge>
                  <Badge tone="neutral" size="xs">
                    时区 {analysis.timezone}
                  </Badge>
                  {dayType !== 'all' && (
                    <Badge tone="violet" size="xs">
                      {getDayTypeLabel(dayType)}
                    </Badge>
                  )}
                </div>
                <div className="num-tabular mt-1.5 flex flex-wrap items-center gap-x-3.5 gap-y-1 text-[11.5px] text-zinc-500 dark:text-zinc-400">
                  <span className="inline-flex items-center gap-1">
                    <Clock className="h-3 w-3" />
                    {formatDateTime(analysis.fromUnix)} →{' '}
                    {formatDateTime(analysis.toUnix)}
                  </span>
                  <span>覆盖 {analysis.serverCount} 台服务器</span>
                  <span>累计 {analysis.totalSamples.toLocaleString()} 次采样</span>
                </div>
                {analysis.summary && (
                  <p className="mt-2 text-[12.5px] leading-relaxed text-zinc-700 dark:text-zinc-200">
                    {maskText(analysis.summary)}
                  </p>
                )}
              </div>
            </div>

            {analysis.recommendations && analysis.recommendations.length > 0 && (
              <div className="mt-3 border-t border-zinc-200/70 pt-3 dark:border-white/[0.08]">
                <div className="mb-1.5 text-[11px] font-semibold tracking-wide text-zinc-600 dark:text-zinc-300">
                  高峰诊断与选线建议
                </div>
                <div className="grid grid-cols-1 gap-1.5 lg:grid-cols-2">
                  {analysis.recommendations.map((rec, idx) => {
                    const isWarn =
                      rec.includes('抬升') ||
                      rec.includes('劣化') ||
                      rec.includes('拥塞') ||
                      rec.includes('丢包') ||
                      rec.includes('膨胀')
                    return (
                      <div
                        key={idx}
                        className="flex items-start gap-2 rounded-xl border border-zinc-200/75 bg-[#FBFBFD] px-3 py-2 text-[12px] leading-relaxed text-zinc-700 dark:border-white/[0.07] dark:bg-[#141418]/85 dark:text-zinc-200"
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

          {/* 3. Time-Window Comparison Card Grid */}
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 xl:grid-cols-4">
            {windows.map((w: WindowMetricBucket, idx) => {
              const dMeta = getDeltaMeta(w.vsBaseline.severity)
              const ratioPct = Math.min(100, (w.latencyAvgMs / maxWindowAvg) * 100)
              const barColor = w.isBaseline
                ? 'bg-emerald-500'
                : w.vsBaseline.severity === 'degraded'
                  ? 'bg-rose-500'
                  : w.vsBaseline.severity === 'elevated'
                    ? 'bg-amber-500'
                    : w.vsBaseline.severity === 'improved'
                      ? 'bg-emerald-500'
                      : 'bg-blue-500'

              return (
                <SurfaceCard
                  key={w.windowId}
                  padding="sm"
                  tone={
                    w.isBaseline
                      ? 'accent'
                      : w.vsBaseline.severity === 'degraded'
                        ? 'danger'
                        : w.vsBaseline.severity === 'elevated'
                          ? 'warning'
                          : 'default'
                  }
                  className="stagger-item flex flex-col justify-between gap-2.5"
                  style={{ ['--stagger-index' as string]: idx }}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-[13px] font-semibold text-zinc-950 dark:text-zinc-50">
                          {w.windowName}
                        </span>
                      </div>
                      <div className="num-tabular mt-0.5 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                        {w.startTime} – {w.endTime}
                      </div>
                    </div>

                    {w.isBaseline ? (
                      <Badge tone="accent" dot size="xs">
                        基线时段
                      </Badge>
                    ) : w.vsBaseline.available ? (
                      <Badge tone={dMeta.tone} dot size="xs" className="num-tabular">
                        {formatSignedMs(w.vsBaseline.avgMsDelta)} /{' '}
                        {formatSignedPct(w.vsBaseline.avgMsPct)}
                      </Badge>
                    ) : (
                      <Badge tone="neutral" size="xs">
                        暂无基线
                      </Badge>
                    )}
                  </div>

                  <div>
                    <div className="num-tabular flex items-baseline justify-between gap-2">
                      <span
                        className={cn(
                          'font-mono-code text-[21px] font-semibold leading-none tracking-[-0.02em]',
                          getLatencyColorClass(w.latencyAvgMs),
                        )}
                      >
                        {formatMs(w.latencyAvgMs, 1)}
                      </span>
                      <span className="text-[11px] text-zinc-500 dark:text-zinc-400">
                        P95 {formatMs(w.latencyP95Ms, 1)}
                      </span>
                    </div>
                    <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-zinc-200/75 dark:bg-white/[0.07]">
                      <div
                        style={{ width: `${ratioPct}%` }}
                        className={cn(
                          'h-full rounded-full transition-all duration-300',
                          barColor,
                        )}
                      />
                    </div>
                  </div>

                  <div className="num-tabular grid grid-cols-3 gap-1.5 border-t border-zinc-200/65 pt-2 text-[11px] dark:border-white/[0.06]">
                    <div>
                      <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                        抖动
                      </div>
                      <div className="font-mono-code font-medium text-zinc-700 dark:text-zinc-200">
                        {w.jitterAvgMs.toFixed(1)} ms
                      </div>
                    </div>
                    <div>
                      <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                        丢包
                      </div>
                      <div
                        className={cn(
                          'font-mono-code font-medium',
                          getLossColorClass(w.lossAvgPct),
                        )}
                      >
                        {w.lossAvgPct.toFixed(2)}%
                      </div>
                    </div>
                    <div className="text-right">
                      <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                        稳定性分
                      </div>
                      <div
                        className={cn(
                          'font-mono-code font-semibold',
                          getScoreColorClass(w.stabilityScore),
                        )}
                      >
                        {w.stabilityScore.toFixed(1)}
                      </div>
                    </div>
                  </div>

                  <div className="num-tabular flex items-center justify-between text-[10.5px] text-zinc-400 dark:text-zinc-500">
                    <span>可用率 {w.uptimePct.toFixed(2)}%</span>
                    <span>{w.sampleCount.toLocaleString()} 次采样</span>
                  </div>
                </SurfaceCard>
              )
            })}
          </div>

          {/* 4. Multi-Mode Analysis Chart */}
          <SurfaceCard
            ref={chartCardRef}
            padding="none"
            className="flex h-[324px] flex-col overflow-hidden"
          >
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3.5 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
              <div className="flex flex-wrap items-center gap-2">
                <SegmentedControl<AnalysisChartTab>
                  size="xs"
                  value={chartTab}
                  onChange={setChartTab}
                  options={[
                    {
                      value: 'hourly',
                      label: '24 小时逐小时分布',
                      icon: <Clock className="h-3 w-3" />,
                    },
                    {
                      value: 'bars',
                      label: '时段横向对比',
                      icon: <BarChart3 className="h-3 w-3" />,
                    },
                    {
                      value: 'daily',
                      label: '多日同时段走势',
                      icon: <TrendingUp className="h-3 w-3" />,
                    },
                  ]}
                />

                {chartTab === 'daily' && drillServerOptions.length > 1 && (
                  <FieldSelect
                    size="sm"
                    value={drillServerId}
                    onChange={setDrillServerId}
                    options={drillServerOptions}
                    className="w-60"
                  />
                )}
              </div>

              {chartTab === 'daily' ? (
                <div className="flex flex-wrap items-center gap-2.5 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                  {windows.map((w, idx) => (
                    <span
                      key={w.windowId}
                      className="inline-flex items-center gap-1"
                    >
                      <span
                        className="h-2 w-2 rounded-full"
                        style={{
                          backgroundColor:
                            WINDOW_LINE_COLORS[idx % WINDOW_LINE_COLORS.length],
                        }}
                      />
                      <span>{w.windowName}</span>
                    </span>
                  ))}
                </div>
              ) : chartTab === 'bars' ? (
                <div className="flex items-center gap-3 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-sm bg-blue-500" /> 平均延迟 ms
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-sm bg-amber-500" /> P95 延迟 ms
                  </span>
                </div>
              ) : (
                <div className="flex items-center gap-3 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-full bg-blue-500" /> 平均延迟
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-full bg-amber-500" /> P95 延迟
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <span className="h-2 w-2 rounded-sm bg-rose-500/75" /> 丢包率 %
                  </span>
                </div>
              )}
            </div>

            <div className="min-h-0 flex-1 px-2.5 py-2.5">
              {chartTab === 'hourly' ? (
                <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                  <ComposedChart
                    data={hourlyChartData}
                    margin={{ top: 8, right: 8, left: -10, bottom: 0 }}
                  >
                    <defs>
                      <linearGradient
                        id="winHourlyAvgGrad"
                        x1="0"
                        y1="0"
                        x2="0"
                        y2="1"
                      >
                        <stop
                          offset="0%"
                          stopColor="#3b82f6"
                          stopOpacity={isDark ? 0.3 : 0.2}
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
                    {peakReferenceAreas.map((area) => (
                      <ReferenceArea
                        key={area.key}
                        yAxisId="ms"
                        x1={area.x1}
                        x2={area.x2}
                        fill={area.fill}
                        strokeOpacity={0}
                      />
                    ))}
                    <XAxis
                      dataKey="label"
                      tick={{ fontSize: 10.5, fill: axisTickColor }}
                      tickLine={false}
                      axisLine={{ stroke: gridStroke }}
                      interval={1}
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
                      contentStyle={tooltipStyle}
                      labelFormatter={(label, payload) => {
                        const item = payload?.[0]?.payload as
                          | { windowName?: string }
                          | undefined
                        return item?.windowName
                          ? `${label} · ${item.windowName}`
                          : String(label)
                      }}
                    />
                    <Bar
                      yAxisId="loss"
                      dataKey="lossPct"
                      name="丢包率 %"
                      fill="#f43f5e"
                      fillOpacity={0.36}
                      radius={[2, 2, 0, 0]}
                      maxBarSize={12}
                      isAnimationActive={false}
                    />
                    <Area
                      yAxisId="ms"
                      type="monotone"
                      dataKey="avgMs"
                      name="平均延迟 ms"
                      stroke="#3b82f6"
                      strokeWidth={2}
                      fill="url(#winHourlyAvgGrad)"
                      connectNulls={false}
                      dot={false}
                      isAnimationActive={false}
                    />
                    <Line
                      yAxisId="ms"
                      type="monotone"
                      dataKey="p95Ms"
                      name="P95 延迟 ms"
                      stroke="#f59e0b"
                      strokeWidth={1.45}
                      strokeDasharray="4 3"
                      dot={false}
                      connectNulls={false}
                      isAnimationActive={false}
                    />
                  </ComposedChart>
                </ResponsiveContainer>
              ) : chartTab === 'bars' ? (
                <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                  <BarChart
                    data={barChartData}
                    margin={{ top: 8, right: 16, left: -10, bottom: 0 }}
                    barGap={6}
                  >
                    <CartesianGrid
                      strokeDasharray="3 3"
                      stroke={gridStroke}
                      vertical={false}
                    />
                    <XAxis
                      dataKey="name"
                      tick={{ fontSize: 11, fill: axisTickColor }}
                      tickLine={false}
                      axisLine={{ stroke: gridStroke }}
                    />
                    <YAxis
                      tick={{ fontSize: 10.5, fill: axisTickColor }}
                      tickLine={false}
                      axisLine={false}
                      tickFormatter={(v) => `${v}ms`}
                      width={54}
                    />
                    <Tooltip
                      contentStyle={tooltipStyle}
                      labelFormatter={(label, payload) => {
                        const item = payload?.[0]?.payload as
                          | { timeRange?: string }
                          | undefined
                        return item?.timeRange
                          ? `${label} (${item.timeRange})`
                          : String(label)
                      }}
                    />
                    <Bar
                      dataKey="avgMs"
                      name="平均延迟 ms"
                      fill="#3b82f6"
                      radius={[6, 6, 0, 0]}
                      maxBarSize={38}
                      isAnimationActive={false}
                    />
                    <Bar
                      dataKey="p95Ms"
                      name="P95 延迟 ms"
                      fill="#f59e0b"
                      fillOpacity={0.85}
                      radius={[6, 6, 0, 0]}
                      maxBarSize={38}
                      isAnimationActive={false}
                    />
                  </BarChart>
                </ResponsiveContainer>
              ) : dailyChartMeta.rows.length === 0 ? (
                <div className="flex h-full items-center justify-center text-xs text-zinc-400">
                  当前筛选条件下暂无多日同时段走势样本
                </div>
              ) : (
                <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                  <LineChart
                    data={dailyChartMeta.rows}
                    margin={{ top: 8, right: 16, left: -10, bottom: 0 }}
                  >
                    <CartesianGrid
                      strokeDasharray="3 3"
                      stroke={gridStroke}
                      vertical={false}
                    />
                    <XAxis
                      dataKey="date"
                      tick={{ fontSize: 10.5, fill: axisTickColor }}
                      tickLine={false}
                      axisLine={{ stroke: gridStroke }}
                    />
                    <YAxis
                      tick={{ fontSize: 10.5, fill: axisTickColor }}
                      tickLine={false}
                      axisLine={false}
                      tickFormatter={(v) => `${v}ms`}
                      width={54}
                    />
                    <Tooltip contentStyle={tooltipStyle} />
                    {windows.map((w, idx) => (
                      <Line
                        key={w.windowId}
                        type="monotone"
                        dataKey={w.windowId}
                        name={`${w.windowName} (${w.startTime}-${w.endTime})`}
                        stroke={
                          WINDOW_LINE_COLORS[idx % WINDOW_LINE_COLORS.length]
                        }
                        strokeWidth={w.isBaseline ? 2.1 : 1.85}
                        strokeDasharray={w.isBaseline ? '5 3' : undefined}
                        dot={{ r: 2.5 }}
                        activeDot={{ r: 4.5 }}
                        connectNulls
                        isAnimationActive={false}
                      />
                    ))}
                  </LineChart>
                </ResponsiveContainer>
              )}
            </div>
          </SurfaceCard>

          {/* 5. Per-Server Time-Window Breakdown Table */}
          <SurfaceCard padding="none">
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-t-2xl border-b border-zinc-200/80 px-3.5 py-2.5 dark:border-white/[0.07]">
              <SectionHeader
                icon={<Server className="h-3.5 w-3.5" />}
                title={`服务器分时段 Ping 变化明细 (${filteredServers.length}/${servers.length})`}
                subtitle="默认按高峰相对基线最大膨胀幅度排序，点击任意行可下钻查看单台多日同时段走势"
              />
              <div className="flex flex-wrap items-center gap-1.5">
                <FieldSelect
                  size="sm"
                  value={countryFilter}
                  onChange={setCountryFilter}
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
                  storageKey="owncore-search-window-analysis"
                  value={tableSearch}
                  onChange={setTableSearch}
                  suggestions={searchSuggestions}
                  placeholder="搜索服务器、分组、地区..."
                  className="w-48"
                  ariaLabel="搜索分时段对比服务器"
                />
                <SegmentedControl<SeverityFilter>
                  size="xs"
                  value={severityFilter}
                  onChange={setSeverityFilter}
                  options={[
                    { value: 'all', label: '全部' },
                    { value: 'degraded', label: '显著劣化' },
                    { value: 'elevated', label: '轻度抬升' },
                    { value: 'stable', label: '平稳' },
                  ]}
                />
              </div>
            </div>

            {/* Region Aggregation Summary Chips */}
            {regionSummaryChips.length > 0 && (
              <div className="flex items-center gap-1.5 overflow-x-auto border-b border-zinc-200/70 bg-[#FBFBFD]/80 px-3.5 py-2 dark:border-white/[0.06] dark:bg-[#0F0F12]/70">
                <button
                  type="button"
                  onClick={() => setCountryFilter('ALL')}
                  className={cn(
                    'num-tabular inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border px-2 text-[11px] font-medium transition-colors',
                    countryFilter === 'ALL'
                      ? 'border-blue-500/45 bg-blue-500/10 text-blue-700 ring-1 ring-blue-500/20 dark:border-blue-400/45 dark:bg-blue-500/15 dark:text-blue-200'
                      : 'border-zinc-200/90 bg-white text-zinc-600 hover:border-zinc-300 dark:border-white/[0.08] dark:bg-[#141418] dark:text-zinc-300 dark:hover:border-white/[0.16]',
                  )}
                >
                  <Globe className="h-3 w-3 opacity-75" strokeWidth={1.65} />
                  <span>全部地区</span>
                  <span className="font-mono-code text-[10.5px] opacity-75">
                    {servers.length}
                  </span>
                </button>
                {regionSummaryChips.map((chip) => {
                  const active = countryFilter === chip.key
                  const dm = getDeltaMeta(chip.worstSeverity)
                  return (
                    <button
                      key={chip.key}
                      type="button"
                      title={`${chip.label} · ${chip.count} 台 · 最大高峰抬升 ${formatSignedMs(chip.worstDeltaAvgMs)} (${formatSignedPct(chip.worstDeltaPct)})`}
                      onClick={() =>
                        setCountryFilter(active ? 'ALL' : chip.key)
                      }
                      className={cn(
                        'num-tabular inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border px-2 text-[11px] transition-colors',
                        active
                          ? 'border-blue-500/45 bg-blue-500/10 ring-1 ring-blue-500/20 dark:border-blue-400/45 dark:bg-blue-500/15'
                          : 'border-zinc-200/90 bg-white hover:border-zinc-300 dark:border-white/[0.08] dark:bg-[#141418] dark:hover:border-white/[0.16]',
                      )}
                    >
                      <CountryBadge
                        code={chip.code}
                        fallbackName={chip.label}
                        labelMode="zh"
                        size="xs"
                      />
                      <span className="font-mono-code text-[10.5px] text-zinc-500 dark:text-zinc-400">
                        {chip.count}台
                      </span>
                      <span
                        className={cn(
                          'font-mono-code text-[10.5px] font-semibold',
                          dm.textClass,
                        )}
                      >
                        {chip.worstWindowName
                          ? formatSignedPct(chip.worstDeltaPct)
                          : '平稳'}
                      </span>
                    </button>
                  )
                })}
              </div>
            )}

            {filteredServers.length === 0 ? (
              <div className="flex items-center justify-center gap-2 py-8 text-xs text-zinc-500 dark:text-zinc-400">
                <Layers className="h-4 w-4 text-zinc-400" />
                <span>当前筛选条件下没有匹配的服务器</span>
              </div>
            ) : (
              <div className="overflow-x-auto rounded-b-2xl">
                <table className="w-full min-w-[960px] border-collapse text-left text-xs">
                  <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                    <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                      <th className="w-[96px] px-3 py-2">地区</th>
                      <th className="min-w-[200px] px-2 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('name')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>服务器 / 分组</span>
                          <SortIcon col="name" />
                        </button>
                      </th>
                      <th className="w-[96px] px-2 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('baselineMs')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>基线均值</span>
                          <SortIcon col="baselineMs" />
                        </button>
                      </th>
                      {windows.map((w) => (
                        <th key={w.windowId} className="min-w-[118px] px-2 py-2">
                          <div className="flex flex-col leading-tight">
                            <span className="text-zinc-700 dark:text-zinc-200">
                              {w.windowName}
                            </span>
                            <span className="num-tabular font-mono-code text-[9.5px] font-normal text-zinc-400">
                              {w.startTime}-{w.endTime}
                            </span>
                          </div>
                        </th>
                      ))}
                      <th className="min-w-[168px] px-3 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('worstPct')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>最大高峰抬升</span>
                          <SortIcon col="worstPct" />
                        </button>
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                    {groupByRegion
                      ? groupedFilteredBuckets.map((bucket) => {
                          const peak = pickWorstPeakInBucket(bucket.items)
                          const peakMeta = getDeltaMeta(peak.worstSeverity)
                          const subPreview = formatSubRegionsPreview(
                            bucket.subRegions,
                            3,
                          )
                          return (
                            <Fragment key={bucket.key}>
                              <tr className="bg-[#F4F4F6]/85 dark:bg-[#16161B]">
                                <td colSpan={tableColSpan} className="px-3 py-1.5">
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
                                        基线均{' '}
                                        <strong className="font-semibold text-zinc-800 dark:text-zinc-100">
                                          {formatMs(bucket.avgLatencyMs, 1)}
                                        </strong>
                                      </span>
                                      {peak.worstWindowName ? (
                                        <Badge
                                          tone={peakMeta.tone}
                                          dot
                                          size="xs"
                                          className="num-tabular"
                                        >
                                          峰值最大 {formatSignedMs(peak.worstDeltaAvgMs)} /{' '}
                                          {formatSignedPct(peak.worstDeltaPct)}
                                        </Badge>
                                      ) : (
                                        <Badge tone="neutral" size="xs">
                                          整体平稳
                                        </Badge>
                                      )}
                                    </div>
                                  </div>
                                </td>
                              </tr>
                              {bucket.items.map((s) => renderBreakdownRow(s))}
                            </Fragment>
                          )
                        })
                      : filteredServers.map((s) => renderBreakdownRow(s))}
                  </tbody>
                </table>
              </div>
            )}
          </SurfaceCard>
        </>
      )}
    </div>
  )
}
