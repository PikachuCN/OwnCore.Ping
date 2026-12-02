import { Fragment, useCallback, useEffect, useMemo, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  Archive,
  CalendarClock,
  Check,
  Clock,
  Copy,
  FileJson,
  FileText,
  Lock,
  RefreshCw,
  Server,
  ShieldAlert,
  ShieldCheck,
  TrendingUp,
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
  KpiTile,
  SectionHeader,
  SegmentedControl,
  SurfaceCard,
  cn,
  type BadgeTone,
} from '../../components/ui'
import type {
  DeltaSeverity,
  MetricDelta,
  ReportTimeWindow,
  ThemeMode,
  WindowReport,
  WindowReportServerStat,
} from '../../types/api'
import {
  extractErrorMessage,
  formatDateTime,
  formatMs,
  formatTimeAxis,
  getLatencyColorClass,
  getLossColorClass,
  getScoreColorClass,
  getStabilityGradeMeta,
  getUptimeColorClass,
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

interface WindowArchivesPanelProps {
  probeId: string
  theme: ThemeMode
  authenticated?: boolean
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type GroupViewMode = 'flat' | 'region'

function ArchiveScoreRing({ score, grade }: { score: number; grade?: string }) {
  const safe = Math.max(0, Math.min(100, score))
  const r = 32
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
    <div className="relative flex h-[78px] w-[78px] shrink-0 items-center justify-center">
      <svg className="-rotate-90" width={78} height={78} viewBox="0 0 78 78">
        <circle
          cx={39}
          cy={39}
          r={r}
          fill="none"
          stroke="currentColor"
          strokeWidth={5.5}
          className="text-zinc-200/80 dark:text-white/[0.08]"
        />
        <circle
          cx={39}
          cy={39}
          r={r}
          fill="none"
          stroke={strokeColor}
          strokeWidth={5.5}
          strokeLinecap="round"
          strokeDasharray={c}
          strokeDashoffset={offset}
          className="transition-all duration-500 ease-out"
        />
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">
        <span className="num-tabular font-mono-code text-[18px] font-bold leading-none text-zinc-950 dark:text-zinc-50">
          {safe.toFixed(1)}
        </span>
        <span className="mt-1 text-[9.5px] font-medium text-zinc-400 dark:text-zinc-500">
          时段评分
        </span>
      </div>
    </div>
  )
}

function getDeltaVisual(severity?: DeltaSeverity): {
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
  return `${v > 0 ? '+' : ''}${v.toFixed(1)} ms`
}

function formatSignedPct(v: number): string {
  return `${v > 0 ? '+' : ''}${v.toFixed(1)}%`
}

function getTriggerLabel(src: WindowReport['triggerSource']): {
  label: string
  tone: BadgeTone
} {
  switch (src) {
    case 'manual':
      return { label: '手动', tone: 'accent' }
    case 'backfill':
      return { label: '补录', tone: 'violet' }
    case 'auto':
    default:
      return { label: '自动', tone: 'neutral' }
  }
}

function getNotifyLabel(status: WindowReport['notifyStatus']): {
  label: string
  tone: BadgeTone
} {
  switch (status) {
    case 'sent':
      return { label: '已推送', tone: 'emerald' }
    case 'failed':
      return { label: '推送失败', tone: 'rose' }
    case 'skipped':
    default:
      return { label: '未推送', tone: 'neutral' }
  }
}

function DeltaComparisonCard({
  title,
  delta,
  currentAvgMs,
  emptyHint,
}: {
  title: string
  delta?: MetricDelta
  currentAvgMs: number
  emptyHint: string
}) {
  const vis = getDeltaVisual(delta?.severity)
  const available = Boolean(delta && delta.available)

  return (
    <SurfaceCard padding="sm" className="flex flex-col justify-between gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11.5px] font-medium text-zinc-500 dark:text-zinc-400">
          {title}
        </span>
        {available ? (
          <Badge tone={vis.tone} dot size="xs">
            {vis.label}
          </Badge>
        ) : (
          <Badge tone="neutral" size="xs">
            无对比
          </Badge>
        )}
      </div>

      {available && delta ? (
        <>
          <div className="num-tabular flex items-baseline gap-2">
            <span
              className={cn(
                'font-mono-code text-[17px] font-semibold',
                vis.textClass,
              )}
            >
              {formatSignedMs(delta.avgMsDelta)}
            </span>
            <span
              className={cn(
                'font-mono-code text-[12px] font-medium',
                vis.textClass,
              )}
            >
              ({formatSignedPct(delta.avgMsPct)})
            </span>
          </div>
          <div className="num-tabular space-y-0.5 text-[11px] text-zinc-500 dark:text-zinc-400">
            <div className="flex items-center justify-between">
              <span>{delta.referenceLabel || '参考均值'}</span>
              <span className="font-mono-code text-zinc-700 dark:text-zinc-200">
                {delta.refAvgMs.toFixed(1)} → {currentAvgMs.toFixed(1)} ms
              </span>
            </div>
            <div className="flex items-center justify-between">
              <span>P95 / 丢包差值</span>
              <span className="font-mono-code">
                {formatSignedMs(delta.p95MsDelta)} ·{' '}
                {delta.lossPctDelta >= 0 ? '+' : ''}
                {delta.lossPctDelta.toFixed(2)}%
              </span>
            </div>
          </div>
        </>
      ) : (
        <div className="py-2 text-[11.5px] text-zinc-400 dark:text-zinc-500">
          {emptyHint}
        </div>
      )}
    </SurfaceCard>
  )
}

function DeltaTableCell({ delta }: { delta?: MetricDelta }) {
  if (!delta || !delta.available) {
    return <span className="text-zinc-400 dark:text-zinc-500">—</span>
  }
  const vis = getDeltaVisual(delta.severity)
  return (
    <div className="num-tabular leading-tight">
      <div className={cn('font-mono-code font-semibold', vis.textClass)}>
        {formatSignedMs(delta.avgMsDelta)}
      </div>
      <div className="font-mono-code text-[10px] text-zinc-400 dark:text-zinc-500">
        {formatSignedPct(delta.avgMsPct)}
      </div>
    </div>
  )
}

function buildArchiveMarkdown(
  report: WindowReport,
  maskHost: (h?: string) => string,
  maskText: (t?: string) => string,
): string {
  const grade = getStabilityGradeMeta(report.stabilityGrade).label
  const fmtDelta = (d?: MetricDelta) =>
    d && d.available
      ? `${formatSignedMs(d.avgMsDelta)} (${formatSignedPct(d.avgMsPct)})`
      : '—'
  const lines: string[] = [
    `# OwnCore.Ping 时段归档报告：${report.reportDate} ${report.windowName}（${report.startTime}-${report.endTime}）`,
    '',
    `- **观测视角**：${maskText(report.probeNodeName)}`,
    `- **统计区间**：${formatDateTime(report.fromUnix)} -> ${formatDateTime(report.toUnix)}（时区 ${report.timezone}）`,
    `- **日期属性**：${report.isWeekend ? '周末' : '工作日'} · 覆盖 ${report.serverCount} 台 · 采样 ${report.totalSamples.toLocaleString()} 次`,
    `- **综合评分**：${report.stabilityScore.toFixed(1)} / 100（${grade}）`,
    '',
  ]
  if (report.summary) {
    lines.push('## 核心结论', '', maskText(report.summary), '')
  }
  lines.push(
    '## 核心指标与多维对比',
    '',
    '| 指标 | 数值 |',
    '| --- | --- |',
    `| 平均 / P95 / 峰值延迟 | ${report.overallAvgLatencyMs.toFixed(1)} ms / ${report.overallP95LatencyMs.toFixed(1)} ms / ${report.overallMaxLatencyMs.toFixed(1)} ms |`,
    `| 综合可用率 / 平均抖动 / 丢包率 | ${report.overallUptimePct.toFixed(2)}% / ${report.overallJitterMs.toFixed(1)} ms / ${report.overallAvgLossPct.toFixed(2)}% |`,
    `| 相对基线时段 | ${fmtDelta(report.vsBaseline)} |`,
    `| 相对昨日同时段 | ${fmtDelta(report.vsYesterday)} |`,
    `| 相对近 7 日同时段 | ${fmtDelta(report.vs7dAvg)} |`,
    '',
  )

  if (report.servers && report.servers.length > 0) {
    lines.push(
      '## 各服务器明细',
      '',
      '| 名称 | 地区 | 主机 | 平均延迟 | P95 | 丢包 | 相对基线 | 相对昨日 | 相对近7日 | 评分 |',
      '| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |',
    )
    for (const s of report.servers) {
      const cc = getCountryNameZh(s.entryCountry, s.entryCountryName)
      lines.push(
        `| ${maskText(s.serverName)} | ${cc} | \`${maskHost(s.host)}\` | ${s.latencyAvgMs.toFixed(1)} ms | ${s.latencyP95Ms.toFixed(1)} ms | ${s.lossAvgPct.toFixed(2)}% | ${fmtDelta(s.vsBaseline)} | ${fmtDelta(s.vsYesterday)} | ${fmtDelta(s.vs7dAvg)} | ${s.stabilityScore.toFixed(1)} |`,
      )
    }
  }
  if (report.recommendations && report.recommendations.length > 0) {
    lines.push('', '## 诊断与建议', '')
    for (const rec of report.recommendations) {
      lines.push(`- ${maskText(rec)}`)
    }
  }
  return lines.join('\n')
}

export function WindowArchivesPanel({
  probeId,
  theme,
  authenticated = false,
  onNotify,
}: WindowArchivesPanelProps) {
  const { maskHost, maskIP, maskIpPort, maskText, privacyMode } = usePrivacy()
  const [windows, setWindows] = useState<ReportTimeWindow[]>([])
  const [windowFilter, setWindowFilter] = useState('')
  const [dateFrom, setDateFrom] = useState('')
  const [dateTo, setDateTo] = useState('')
  const [archives, setArchives] = useState<WindowReport[]>([])
  const [totalArchives, setTotalArchives] = useState(0)
  const [loadingList, setLoadingList] = useState(true)

  const [selectedId, setSelectedId] = useState<string>('')
  const [detail, setDetail] = useState<WindowReport | null>(null)
  const [loadingDetail, setLoadingDetail] = useState(false)
  const [copiedMd, setCopiedMd] = useState(false)

  const [countryFilter, setCountryFilter] = useState<string>('ALL')
  const [groupByRegion, setGroupByRegion] = useState<boolean>(false)
  const [serverSearch, setServerSearch] = useState<string>('')

  useEffect(() => {
    let cancelled = false
    api
      .getPublicReportWindows()
      .then((res) => {
        if (!cancelled) setWindows(res.windows ?? [])
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [])

  const fetchArchives = useCallback(async () => {
    setLoadingList(true)
    try {
      const res = await api.listWindowArchives({
        probeId: probeId || 'all',
        windowId: windowFilter || undefined,
        dateFrom: dateFrom || undefined,
        dateTo: dateTo || undefined,
        limit: 80,
      })
      const list = res.reports ?? []
      setArchives(list)
      setTotalArchives(res.total ?? list.length)
      setSelectedId((cur) => {
        if (cur && list.some((r) => r.id === cur)) return cur
        return list[0]?.id ?? ''
      })
    } catch (err) {
      onNotify('error', '加载归档报告列表失败', extractErrorMessage(err))
    } finally {
      setLoadingList(false)
    }
  }, [probeId, windowFilter, dateFrom, dateTo, privacyMode, authenticated, onNotify])

  useEffect(() => {
    void fetchArchives()
  }, [fetchArchives])

  useEffect(() => {
    if (!selectedId) {
      setDetail(null)
      return
    }
    let cancelled = false
    setLoadingDetail(true)
    api
      .getWindowArchiveDetail(selectedId)
      .then((res) => {
        if (!cancelled) setDetail(res)
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载归档报告详情失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setLoadingDetail(false)
      })
    return () => {
      cancelled = true
    }
  }, [selectedId, privacyMode, authenticated, onNotify])

  const windowFilterOptions = useMemo(
    () => [
      { value: '', label: '全部时段' },
      ...windows.map((w) => ({
        value: w.id,
        label: `${w.name} (${w.startTime}-${w.endTime})`,
      })),
    ],
    [windows],
  )

  const timelineData = useMemo(() => {
    const pts = detail?.timeline ?? []
    return pts.map((pt) => ({
      time: formatTimeAxis(pt.tsUnix || pt.timestamp, '24h'),
      avgMs: pt.reachable || pt.avgMs > 0 ? Number(pt.avgMs.toFixed(1)) : null,
      p95Ms:
        pt.reachable || pt.p95Ms || pt.maxMs
          ? Number(((pt.p95Ms || pt.maxMs) || 0).toFixed(1))
          : null,
      lossPct: Number((pt.lossPct ?? 0).toFixed(2)),
    }))
  }, [detail])

  const sortedServers = useMemo(() => {
    const list = detail?.servers ?? []
    return [...list].sort((a, b) => {
      const aPct = a.vsBaseline.available ? a.vsBaseline.avgMsPct : -999
      const bPct = b.vsBaseline.available ? b.vsBaseline.avgMsPct : -999
      if (aPct !== bPct) return bPct - aPct
      return b.latencyAvgMs - a.latencyAvgMs
    })
  }, [detail])

  const regionBuckets = useMemo(
    () =>
      aggregateByRegion(sortedServers, (s) => ({
        entryCountry: s.entryCountry,
        entryCountryName: s.entryCountryName,
        entryCity: s.entryCity,
        resolvedIp: s.resolvedIp,
        reachable: s.uptimePct > 0 || s.latencyAvgMs > 0,
        latencyMs: s.latencyAvgMs,
        p95Ms: s.latencyP95Ms,
        lossPct: s.lossAvgPct,
        uptimePct: s.uptimePct,
        score: s.stabilityScore,
      })),
    [sortedServers],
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

    for (const s of sortedServers) {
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
      if (carrier) carrierMap.set(carrier, (carrierMap.get(carrier) ?? 0) + 1)
      const grp = (s.groupName ?? '').trim()
      if (grp) groupMap.set(grp, (groupMap.get(grp) ?? 0) + 1)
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

    for (const s of sortedServers) {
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
        sublabel: `${resolved.label}${safeHost ? ` · ${safeHost}` : ''}`,
        countryCode: resolved.code,
        statusDot:
          s.uptimePct >= 99 ? 'emerald' : s.uptimePct < 90 ? 'rose' : 'neutral',
      })
    }

    return items
  }, [regionBuckets, sortedServers, maskHost, maskText])

  const filteredServers = useMemo(() => {
    const q = serverSearch.trim().toLowerCase()
    return sortedServers.filter((s) => {
      if (countryFilter !== 'ALL') {
        const rk = resolveRegionKey(
          s.entryCountry,
          s.entryCountryName,
          s.resolvedIp,
        ).key
        if (rk !== countryFilter) return false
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
  }, [
    sortedServers,
    countryFilter,
    serverSearch,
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
            reachable: s.uptimePct > 0 || s.latencyAvgMs > 0,
            latencyMs: s.latencyAvgMs,
            p95Ms: s.latencyP95Ms,
            lossPct: s.lossAvgPct,
            uptimePct: s.uptimePct,
            score: s.stabilityScore,
          }))
        : [],
    [groupByRegion, filteredServers],
  )

  const handleCopyMarkdown = async () => {
    if (!detail) return
    try {
      const md = buildArchiveMarkdown(detail, maskHost, maskText)
      await navigator.clipboard.writeText(md)
      setCopiedMd(true)
      window.setTimeout(() => setCopiedMd(false), 2000)
      onNotify('success', '已复制时段归档 Markdown 报告')
    } catch (err) {
      onNotify('error', '复制归档报告失败', extractErrorMessage(err))
    }
  }

  const handleExport = (format: 'md' | 'json') => {
    if (!detail) return
    if (isDemoMode()) {
      const content =
        format === 'md'
          ? buildArchiveMarkdown(detail, maskHost, maskText)
          : JSON.stringify(detail, null, 2)
      const blob = new Blob([content], {
        type:
          format === 'md'
            ? 'text/markdown;charset=utf-8'
            : 'application/json;charset=utf-8',
      })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `owncore-window-report-${detail.reportDate}-${detail.windowSlug}.${format}`
      a.click()
      URL.revokeObjectURL(url)
      onNotify('success', `已导出 ${format.toUpperCase()} 时段归档报告`)
      return
    }
    const url = api.getWindowArchiveExportUrl(detail.id, format)
    window.open(url, '_blank', 'noopener')
  }

  const isDark = theme === 'dark'
  const gridStroke = isDark ? 'rgba(255,255,255,0.06)' : 'rgba(24,24,27,0.07)'
  const axisTickColor = '#71717a'
  const hasDateFilter = Boolean(dateFrom || dateTo || windowFilter)

  const renderArchiveServerRow = (s: WindowReportServerStat) => {
    const gMeta = getStabilityGradeMeta(s.stabilityGrade)
    const ccZh = getCountryNameZh(s.entryCountry, s.entryCountryName)
    const subRegion = formatSubRegionLabel(s.entryCity, ccZh)
    return (
      <tr
        key={s.serverId}
        className="transition-colors hover:bg-zinc-50/80 dark:hover:bg-white/[0.025]"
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
                className="max-w-[88px] truncate text-[10px] text-zinc-400 dark:text-zinc-500"
              >
                {subRegion}
              </span>
            )}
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
        <td className="num-tabular whitespace-nowrap px-2 py-2">
          <div
            className={cn(
              'font-mono-code font-semibold',
              getLatencyColorClass(s.latencyAvgMs),
            )}
          >
            {formatMs(s.latencyAvgMs, 1)}
          </div>
          <div className="text-[10px] text-zinc-400">
            P95 {formatMs(s.latencyP95Ms, 0)}
          </div>
        </td>
        <td className="num-tabular px-2 py-2">
          <div
            className={cn(
              'font-mono-code font-semibold',
              getLossColorClass(s.lossAvgPct),
            )}
          >
            {s.lossAvgPct.toFixed(2)}%
          </div>
          <div className={cn('text-[10px]', getUptimeColorClass(s.uptimePct))}>
            {s.uptimePct.toFixed(2)}%
          </div>
        </td>
        <td className="px-2 py-2">
          <DeltaTableCell delta={s.vsBaseline} />
        </td>
        <td className="px-2 py-2">
          <DeltaTableCell delta={s.vsYesterday} />
        </td>
        <td className="px-2 py-2">
          <DeltaTableCell delta={s.vs7dAvg} />
        </td>
        <td className="num-tabular px-2.5 py-2 text-right">
          <span
            className={cn('font-mono-code font-semibold', gMeta.textClass)}
          >
            {s.stabilityScore.toFixed(1)}
          </span>
        </td>
      </tr>
    )
  }

  return (
    <div className="page-enter min-h-0 flex-1 space-y-3 overflow-y-auto pr-1 pb-3">
      {/* 1. Filter Bar */}
      <SurfaceCard padding="sm">
        <div className="flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <FieldSelect
              size="sm"
              value={windowFilter}
              onChange={setWindowFilter}
              options={windowFilterOptions}
              className="w-48"
            />
            <div className="flex items-center gap-1.5">
              <input
                type="date"
                value={dateFrom}
                onChange={(e) => setDateFrom(e.target.value)}
                aria-label="开始日期"
                className="num-tabular h-8 rounded-lg border border-zinc-200/90 bg-white px-2 font-mono-code text-[11.5px] text-zinc-800 outline-none focus:border-blue-500 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100"
              />
              <span className="text-[11px] text-zinc-400">至</span>
              <input
                type="date"
                value={dateTo}
                onChange={(e) => setDateTo(e.target.value)}
                aria-label="结束日期"
                className="num-tabular h-8 rounded-lg border border-zinc-200/90 bg-white px-2 font-mono-code text-[11.5px] text-zinc-800 outline-none focus:border-blue-500 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100"
              />
            </div>
            {hasDateFilter && (
              <Button
                variant="ghost"
                size="xs"
                onClick={() => {
                  setWindowFilter('')
                  setDateFrom('')
                  setDateTo('')
                }}
              >
                重置筛选
              </Button>
            )}
          </div>

          <div className="flex items-center gap-2">
            <Badge tone="neutral" size="xs" className="num-tabular">
              共 {totalArchives} 份归档
            </Badge>
            <Button
              variant="secondary"
              size="xs"
              loading={loadingList}
              onClick={() => void fetchArchives()}
            >
              <RefreshCw className="h-3.5 w-3.5" />
              <span>刷新</span>
            </Button>
          </div>
        </div>
      </SurfaceCard>

      {loadingList && archives.length === 0 ? (
        <div className="flex min-h-[260px] items-center justify-center text-xs text-zinc-400">
          正在加载已归档的时段报告...
        </div>
      ) : archives.length === 0 ? (
        <EmptyState
          icon={<Archive className="h-5 w-5" strokeWidth={1.65} />}
          title="暂无时段归档报告"
          description="系统会在每个启用时段结束后自动汇总并归档报告；管理员也可在管理后台「时段报告」中手动触发或补生成历史归档。"
          className="w-full"
        />
      ) : (
        /* 2. Master-Detail Split View */
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
          {/* Left 4 cols: Archive List */}
          <SurfaceCard
            padding="none"
            className="flex max-h-[780px] flex-col overflow-hidden lg:col-span-4"
          >
            <div className="flex shrink-0 items-center justify-between border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3.5 py-2.5 dark:border-white/[0.07] dark:bg-[#141418]">
              <div className="flex items-center gap-1.5">
                <CalendarClock className="h-3.5 w-3.5 text-zinc-500" />
                <span className="text-[12.5px] font-semibold text-zinc-900 dark:text-zinc-100">
                  归档报告列表
                </span>
              </div>
              <span className="num-tabular text-[11px] text-zinc-400">
                {archives.length} 条
              </span>
            </div>

            <div className="min-h-0 flex-1 divide-y divide-zinc-100 overflow-y-auto dark:divide-white/[0.05]">
              {archives.map((item) => {
                const active = item.id === selectedId
                const trig = getTriggerLabel(item.triggerSource)
                const notif = getNotifyLabel(item.notifyStatus)
                const baseVis = getDeltaVisual(item.vsBaseline.severity)
                const yestVis = getDeltaVisual(item.vsYesterday.severity)

                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setSelectedId(item.id)}
                    className={cn(
                      'w-full cursor-pointer px-3.5 py-2.5 text-left transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]',
                      active &&
                        'bg-blue-500/[0.07] shadow-[inset_3px_0_0_#3b82f6] dark:bg-blue-500/[0.11]',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <span className="num-tabular font-mono-code text-[12px] font-semibold text-zinc-900 dark:text-zinc-50">
                          {item.reportDate}
                        </span>
                        {item.isWeekend && (
                          <Badge tone="violet" size="xs">
                            周末
                          </Badge>
                        )}
                        <span className="truncate text-[12px] font-medium text-zinc-700 dark:text-zinc-200">
                          {item.windowName}
                        </span>
                      </div>
                      <span
                        className={cn(
                          'num-tabular font-mono-code text-[12.5px] font-semibold',
                          getScoreColorClass(item.stabilityScore),
                        )}
                      >
                        {item.stabilityScore.toFixed(1)}
                      </span>
                    </div>

                    <div className="mt-1 flex flex-wrap items-center justify-between gap-1.5 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                      <span className="num-tabular truncate font-mono-code">
                        {item.startTime}–{item.endTime} ·{' '}
                        {maskText(item.probeNodeName)}
                      </span>
                      <div className="flex items-center gap-1">
                        <Badge tone={trig.tone} size="xs">
                          {trig.label}
                        </Badge>
                        {item.notifyStatus !== 'skipped' && (
                          <Badge tone={notif.tone} size="xs">
                            {notif.label}
                          </Badge>
                        )}
                      </div>
                    </div>

                    <div className="num-tabular mt-1.5 flex flex-wrap items-center gap-1.5 text-[10.5px]">
                      <span
                        className={cn(
                          'font-mono-code font-semibold',
                          getLatencyColorClass(item.overallAvgLatencyMs),
                        )}
                      >
                        均 {formatMs(item.overallAvgLatencyMs, 1)}
                      </span>
                      {item.vsBaseline.available && (
                        <Badge tone={baseVis.tone} size="xs" className="num-tabular">
                          基线 {formatSignedPct(item.vsBaseline.avgMsPct)}
                        </Badge>
                      )}
                      {item.vsYesterday.available && (
                        <Badge tone={yestVis.tone} size="xs" className="num-tabular">
                          昨日 {formatSignedPct(item.vsYesterday.avgMsPct)}
                        </Badge>
                      )}
                    </div>
                  </button>
                )
              })}
            </div>
          </SurfaceCard>

          {/* Right 8 cols: Rich Report Detail Panel */}
          <div className="space-y-3 lg:col-span-8">
            {loadingDetail && !detail ? (
              <SurfaceCard
                padding="lg"
                className="flex min-h-[280px] items-center justify-center"
              >
                <span className="text-xs text-zinc-400">
                  正在加载归档报告明细...
                </span>
              </SurfaceCard>
            ) : !detail ? (
              <EmptyState
                icon={<FileText className="h-5 w-5" strokeWidth={1.65} />}
                title="请选择左侧归档报告"
                description="点击左侧任意时间窗口归档记录，查看完整多维对比指标、时段内延迟走势及各服务器明细。"
              />
            ) : (
              <>
                {/* Detail Hero Card */}
                {(() => {
                  const gradeMeta = getStabilityGradeMeta(detail.stabilityGrade)
                  const trig = getTriggerLabel(detail.triggerSource)
                  const notif = getNotifyLabel(detail.notifyStatus)
                  return (
                    <SurfaceCard padding="md" tone={gradeMeta.surfaceTone}>
                      <div className="flex flex-wrap items-start justify-between gap-4">
                        <div className="flex min-w-0 flex-1 items-start gap-3.5">
                          <ArchiveScoreRing
                            score={detail.stabilityScore}
                            grade={detail.stabilityGrade}
                          />
                          <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <h2 className="truncate text-[15.5px] font-semibold tracking-[-0.015em] text-zinc-950 dark:text-zinc-50">
                                {detail.reportDate} · {detail.windowName}（
                                {detail.startTime}–{detail.endTime}）
                              </h2>
                              <Badge tone={gradeMeta.badgeTone} dot size="xs">
                                {gradeMeta.label}
                              </Badge>
                              <Badge
                                tone={detail.isWeekend ? 'violet' : 'neutral'}
                                size="xs"
                              >
                                {detail.isWeekend ? '周末' : '工作日'}
                              </Badge>
                              <Badge tone={trig.tone} size="xs">
                                {trig.label}
                              </Badge>
                              <Badge
                                tone={notif.tone}
                                size="xs"
                                title={detail.notifyError || undefined}
                              >
                                {notif.label}
                              </Badge>
                            </div>

                            <div className="num-tabular mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11.5px] text-zinc-500 dark:text-zinc-400">
                              <span className="inline-flex items-center gap-1">
                                <Clock className="h-3 w-3" />
                                {formatDateTime(detail.fromUnix)} →{' '}
                                {formatDateTime(detail.toUnix)}
                              </span>
                              <span>视角 {maskText(detail.probeNodeName)}</span>
                              <span>时区 {detail.timezone}</span>
                              <span>
                                覆盖 {detail.serverCount} 台 ·{' '}
                                {detail.totalSamples.toLocaleString()} 次采样
                              </span>
                            </div>

                            {detail.summary && (
                              <p className="mt-2 text-[12.5px] leading-relaxed text-zinc-700 dark:text-zinc-200">
                                {maskText(detail.summary)}
                              </p>
                            )}
                          </div>
                        </div>

                        <div className="flex shrink-0 flex-wrap items-center gap-1.5">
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

                      {detail.recommendations &&
                        detail.recommendations.length > 0 && (
                          <div className="mt-3 border-t border-zinc-200/70 pt-3 dark:border-white/[0.08]">
                            <div className="mb-1.5 text-[11px] font-semibold tracking-wide text-zinc-600 dark:text-zinc-300">
                              时段诊断与建议
                            </div>
                            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                              {detail.recommendations.map((rec, idx) => {
                                const isWarn =
                                  rec.includes('上涨') ||
                                  rec.includes('劣化') ||
                                  rec.includes('丢包') ||
                                  rec.includes('避开') ||
                                  rec.includes('拥塞')
                                return (
                                  <div
                                    key={idx}
                                    className="flex items-start gap-2 rounded-xl border border-zinc-200/75 bg-white/75 px-3 py-2 text-[11.5px] leading-relaxed text-zinc-700 dark:border-white/[0.07] dark:bg-[#141418]/75 dark:text-zinc-200"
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
                  )
                })()}

                {/* 3-Column Multi-Dimension Delta Cards */}
                <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                  <DeltaComparisonCard
                    title="相对基线时段"
                    delta={detail.vsBaseline}
                    currentAvgMs={detail.overallAvgLatencyMs}
                    emptyHint="本报告对应基线时段或当日无基线样本"
                  />
                  <DeltaComparisonCard
                    title="相对昨日同时段"
                    delta={detail.vsYesterday}
                    currentAvgMs={detail.overallAvgLatencyMs}
                    emptyHint="昨日同时段暂无已归档对比样本"
                  />
                  <DeltaComparisonCard
                    title="相对近 7 日同时段"
                    delta={detail.vs7dAvg}
                    currentAvgMs={detail.overallAvgLatencyMs}
                    emptyHint="近 7 日同时段历史归档样本不足"
                  />
                </div>

                {/* 4 Compact KPI Tiles */}
                <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                  <KpiTile
                    label="平均 / P95 延迟"
                    value={formatMs(detail.overallAvgLatencyMs, 1)}
                    sub={`P95 ${formatMs(detail.overallP95LatencyMs, 1)} · 峰值 ${formatMs(detail.overallMaxLatencyMs, 0)}`}
                    tone={
                      detail.overallAvgLatencyMs <= 80
                        ? 'emerald'
                        : detail.overallAvgLatencyMs <= 160
                          ? 'accent'
                          : 'amber'
                    }
                    icon={<Activity className="h-3.5 w-3.5" />}
                  />
                  <KpiTile
                    label="综合可用率"
                    value={`${detail.overallUptimePct.toFixed(2)}%`}
                    sub={`中断 ${detail.totalOutages} 次 · 漂移 ${detail.totalRouteChanges} 次`}
                    tone={
                      detail.overallUptimePct >= 99
                        ? 'emerald'
                        : detail.overallUptimePct >= 95
                          ? 'accent'
                          : 'amber'
                    }
                    icon={<Server className="h-3.5 w-3.5" />}
                  />
                  <KpiTile
                    label="平均抖动 / 丢包"
                    value={`${detail.overallJitterMs.toFixed(1)} ms`}
                    sub={`综合丢包 ${detail.overallAvgLossPct.toFixed(2)}%`}
                    tone={
                      detail.overallAvgLossPct <= 0.5
                        ? 'emerald'
                        : detail.overallAvgLossPct <= 3
                          ? 'amber'
                          : 'rose'
                    }
                    icon={<TrendingUp className="h-3.5 w-3.5" />}
                  />
                  <KpiTile
                    label="最显著波动节点"
                    value={
                      detail.worstDegradedServerName
                        ? maskText(detail.worstDegradedServerName)
                        : '全网平稳'
                    }
                    sub={
                      detail.worstDegradedDeltaMs &&
                      detail.worstDegradedDeltaMs > 0
                        ? `${formatSignedMs(detail.worstDegradedDeltaMs)} / ${formatSignedPct(detail.worstDegradedDeltaPct ?? 0)}`
                        : '无明显延迟抬升'
                    }
                    tone={
                      (detail.worstDegradedDeltaPct ?? 0) >= 30
                        ? 'rose'
                        : (detail.worstDegradedDeltaPct ?? 0) >= 15
                          ? 'amber'
                          : 'default'
                    }
                    icon={<AlertTriangle className="h-3.5 w-3.5" />}
                  />
                </div>

                {/* In-Window Timeline Chart */}
                <SurfaceCard
                  padding="none"
                  className="flex h-[248px] flex-col overflow-hidden"
                >
                  <div className="flex shrink-0 items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3.5 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
                    <span className="text-[12px] font-semibold text-zinc-900 dark:text-zinc-100">
                      时段内延迟与丢包走势（{detail.startTime}–{detail.endTime}）
                    </span>
                    <div className="flex items-center gap-3 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-blue-500" />{' '}
                        平均延迟
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-amber-500" />{' '}
                        P95 延迟
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-sm bg-rose-500/75" />{' '}
                        丢包率 %
                      </span>
                    </div>
                  </div>
                  <div className="min-h-0 flex-1 px-2.5 py-2">
                    {timelineData.length === 0 ? (
                      <div className="flex h-full items-center justify-center text-xs text-zinc-400">
                        该归档报告未记录细粒度时间轴采样
                      </div>
                    ) : (
                      <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                        <ComposedChart
                          data={timelineData}
                          margin={{ top: 6, right: 8, left: -10, bottom: 0 }}
                        >
                          <defs>
                            <linearGradient
                              id="archAvgGrad"
                              x1="0"
                              y1="0"
                              x2="0"
                              y2="1"
                            >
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
                            minTickGap={24}
                          />
                          <YAxis
                            yAxisId="ms"
                            tick={{ fontSize: 10.5, fill: axisTickColor }}
                            tickLine={false}
                            axisLine={false}
                            tickFormatter={(v) => `${v}ms`}
                            width={52}
                          />
                          <YAxis
                            yAxisId="loss"
                            orientation="right"
                            domain={[0, 100]}
                            tick={{ fontSize: 10, fill: axisTickColor }}
                            tickLine={false}
                            axisLine={false}
                            tickFormatter={(v) => `${v}%`}
                            width={36}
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
                            fill="url(#archAvgGrad)"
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

                {/* Per-Server Table */}
                <SurfaceCard padding="none">
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-t-2xl border-b border-zinc-200/80 px-3.5 py-2.5 dark:border-white/[0.07]">
                    <SectionHeader
                      icon={<Server className="h-3.5 w-3.5" />}
                      title={`各服务器本时段明细 (${filteredServers.length}/${sortedServers.length})`}
                      subtitle="按相对基线延迟涨幅降序排列，同时展示相对昨日与近 7 日同时段的变化幅度"
                    />
                    {sortedServers.length > 0 && (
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
                          storageKey="owncore-search-window-archives"
                          value={serverSearch}
                          onChange={setServerSearch}
                          suggestions={searchSuggestions}
                          placeholder="搜索服务器、地区、线路..."
                          className="w-44"
                          ariaLabel="搜索归档报告服务器"
                        />
                      </div>
                    )}
                  </div>
                  {sortedServers.length === 0 ? (
                    <div className="py-8 text-center text-xs text-zinc-400">
                      本报告暂无服务器级别统计明细
                    </div>
                  ) : filteredServers.length === 0 ? (
                    <div className="flex flex-col items-center justify-center gap-2 py-8 text-xs text-zinc-400">
                      <span>当前筛选条件下没有匹配的服务器</span>
                      <Button
                        variant="ghost"
                        size="xs"
                        onClick={() => {
                          setCountryFilter('ALL')
                          setServerSearch('')
                        }}
                      >
                        清除筛选
                      </Button>
                    </div>
                  ) : (
                    <div className="overflow-x-auto rounded-b-2xl">
                      <table className="w-full min-w-[780px] border-collapse text-left text-xs">
                        <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                          <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                            <th className="w-[92px] px-3 py-2">地区</th>
                            <th className="min-w-[180px] px-2 py-2">
                              服务器 / 主机
                            </th>
                            <th className="w-[120px] px-2 py-2">均值 / P95</th>
                            <th className="w-[96px] px-2 py-2">丢包 / 可用率</th>
                            <th className="w-[104px] px-2 py-2">相对基线</th>
                            <th className="w-[104px] px-2 py-2">相对昨日</th>
                            <th className="w-[104px] px-2 py-2">相对近 7 日</th>
                            <th className="w-[72px] px-2.5 py-2 text-right">
                              评分
                            </th>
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
                                      <td colSpan={8} className="px-3 py-1.5">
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
                                              均 / P95{' '}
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
                                              {' / '}
                                              {formatMs(bucket.p95LatencyMs, 0)}
                                            </span>
                                            <span>
                                              丢包{' '}
                                              <strong
                                                className={cn(
                                                  'font-semibold',
                                                  getLossColorClass(
                                                    bucket.avgLossPct,
                                                  ),
                                                )}
                                              >
                                                {bucket.avgLossPct.toFixed(2)}%
                                              </strong>
                                            </span>
                                            <span>
                                              均分{' '}
                                              <strong
                                                className={cn(
                                                  'font-semibold',
                                                  getScoreColorClass(
                                                    bucket.avgScore,
                                                  ),
                                                )}
                                              >
                                                {bucket.avgScore.toFixed(1)}
                                              </strong>
                                            </span>
                                          </div>
                                        </div>
                                      </td>
                                    </tr>
                                    {bucket.items.map((s) =>
                                      renderArchiveServerRow(s),
                                    )}
                                  </Fragment>
                                )
                              })
                            : filteredServers.map((s) =>
                                renderArchiveServerRow(s),
                              )}
                        </tbody>
                      </table>
                    </div>
                  )}
                </SurfaceCard>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
