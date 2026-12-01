import { useEffect, useMemo, useState } from 'react'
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
  Clock,
  Copy,
  FileBarChart2,
  FileJson,
  FileText,
  Route,
  Search,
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
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api, isDemoMode } from '../../api/client'
import { CountryBadge } from '../../components/CountryBadge'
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
  getStabilityGradeMeta,
  getUptimeColorClass,
} from '../../utils/format'
import { formatCountryPathZh, getCountryNameZh } from '../../utils/geoCoords'
import { usePrivacy } from '../../utils/privacy'
import { WindowAnalysisPanel } from './WindowAnalysisPanel'
import { WindowArchivesPanel } from './WindowArchivesPanel'

interface StabilityReportViewProps {
  probeId: string
  theme: ThemeMode
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type ReportSubMode = 'overview' | 'windows' | 'archives'
type ChartMode = 'global' | 'server' | 'compare'
type TableFilter = 'all' | 'healthy' | 'issues' | 'route'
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

function formatSubRegion(city?: string, countryName?: string): string {
  const c = (city ?? '').trim()
  if (!c) return ''
  const cnName = (countryName ?? '').trim()
  if (cnName && (c === cnName || c === `中国${cnName}`)) return ''
  return c
}

function buildReportMarkdown(report: StabilitySummary, maskHost: (h?: string) => string): string {
  const grade = getStabilityGradeMeta(report.stabilityGrade).label
  const lines = [
    `# OwnCore.Ping 网络稳定性汇报（${report.range}）`,
    '',
    `- **观测视角**：${report.probeNodeName}`,
    `- **统计区间**：${formatDateTime(report.fromUnix)} → ${formatDateTime(report.toUnix)}`,
    `- **覆盖规模**：${report.serverCount} 台服务器 · 累计 ${report.totalSamples} 次采样`,
    '',
    '## 综合稳定性总览',
    '',
    report.summary || '',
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
    const sub = formatSubRegion(s.entryCity, cc)
    const regionText = sub ? `${cc} · ${sub}` : cc
    const path = formatCountryPathZh(s.latestPath) || cc
    lines.push(
      `| #${idx + 1} | ${s.serverName} | \`${maskHost(s.host)}\` | ${regionText} | ${s.stabilityScore.toFixed(1)} | ${s.uptimePct.toFixed(2)}% | ${s.latencyAvgMs.toFixed(1)} ms | ${s.latencyP95Ms.toFixed(1)} ms | ${s.lossAvgPct.toFixed(2)}% | ${path} |`,
    )
  })
  return lines.join('\n')
}

export function StabilityReportView({
  probeId,
  theme,
  onNotify,
}: StabilityReportViewProps) {
  const { maskHost, maskIpPort, maskText } = usePrivacy()
  const [subMode, setSubMode] = useState<ReportSubMode>('overview')
  const [range, setRange] = useState<ReportRange>('24h')
  const [report, setReport] = useState<StabilitySummary | null>(null)
  const [loading, setLoading] = useState(true)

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
  }, [probeId, range, onNotify])

  const servers = report?.servers ?? []

  const inspectedServer = useMemo(
    () => servers.find((s) => s.serverId === inspectedServerId) ?? servers[0] ?? null,
    [servers, inspectedServerId],
  )

  const serverSelectOptions = useMemo(
    () =>
      servers.map((s) => {
        const cc = getCountryNameZh(s.entryCountry, s.entryCountryName)
        const sub = formatSubRegion(s.entryCity, cc)
        return {
          value: s.serverId,
          label: `${sub ? `${cc} ${sub}` : cc} · ${s.serverName} (${s.stabilityScore.toFixed(1)}分)`,
        }
      }),
    [servers],
  )

  const compareTargets = useMemo<ServerStabilityStat[]>(() => {
    if (servers.length <= 4) return servers
    const picked = [servers[0], servers[1]]
    for (const tail of [servers[servers.length - 2], servers[servers.length - 1]]) {
      if (!picked.some((p) => p.serverId === tail.serverId)) picked.push(tail)
    }
    return picked.slice(0, 4)
  }, [servers])

  const globalOrServerChartData = useMemo(() => {
    const src =
      chartMode === 'server' && inspectedServer
        ? inspectedServer.timeline ?? []
        : report?.timeline ?? []
    return src.map((pt) => ({
      time: formatTimeAxis(pt.tsUnix || pt.timestamp, range),
      avgMs: pt.reachable || pt.avgMs > 0 ? Number(pt.avgMs.toFixed(1)) : null,
      peakMs:
        pt.reachable || pt.p95Ms || pt.maxMs
          ? Number(((chartMode === 'server' ? pt.maxMs : pt.p95Ms || pt.maxMs) || 0).toFixed(1))
          : null,
      lossPct: Number((pt.lossPct ?? 0).toFixed(1)),
      jitterMs: Number((pt.jitterMs ?? 0).toFixed(1)),
    }))
  }, [report, chartMode, inspectedServer, range])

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

  const filteredServers = useMemo(() => {
    const q = tableSearch.trim().toLowerCase()
    const list = servers.filter((s) => {
      if (tableFilter === 'healthy') {
        if (s.stabilityGrade !== 'excellent' && s.stabilityGrade !== 'good') return false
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
      return (
        s.serverName.toLowerCase().includes(q) ||
        s.host.toLowerCase().includes(q) ||
        (s.resolvedIp ?? '').toLowerCase().includes(q) ||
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
  }, [servers, tableSearch, tableFilter, sortKey, sortDir])

  const filteredEvents = useMemo(() => {
    const list = report?.recentEvents ?? []
    return list.filter((ev) => {
      if (eventFilter === 'outage') {
        return ev.eventType === 'outage' || ev.eventType === 'recovery'
      }
      if (eventFilter === 'loss') return ev.eventType === 'loss' || ev.eventType === 'loss_spike'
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
  }, [report, eventFilter])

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
      const md = buildReportMarkdown(report, maskHost)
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
          ? buildReportMarkdown(report, maskHost)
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
        <WindowAnalysisPanel probeId={probeId} theme={theme} onNotify={onNotify} />
      </div>
    )
  }

  if (subMode === 'archives') {
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
        {modeHeader}
        <WindowArchivesPanel probeId={probeId} theme={theme} onNotify={onNotify} />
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

  if (!report || report.servers.length === 0) {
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

  const gradeMeta = getStabilityGradeMeta(report.stabilityGrade)
  const bestServer =
    servers.find((s) => s.serverId === report.bestServerId) ?? servers[0] ?? null
  const worstServer =
    servers.length > 1
      ? servers.find((s) => s.serverId === report.worstServerId) ??
        servers[servers.length - 1]
      : null

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
      {modeHeader}
      <div className="page-enter min-h-0 flex-1 space-y-3 overflow-y-auto pr-1 pb-3">
      {/* 1. Executive Verdict Hero Card */}
      <SurfaceCard padding="md" tone={gradeMeta.surfaceTone}>
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex min-w-0 flex-1 items-start gap-4">
            <ScoreRing
              score={report.stabilityScore}
              grade={report.stabilityGrade}
            />
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="truncate text-[16px] font-semibold tracking-[-0.015em] text-zinc-950 dark:text-zinc-50">
                  网络稳定性汇报 · {report.probeNodeName}
                </h2>
                <Badge tone={gradeMeta.badgeTone} dot>
                  {gradeMeta.label}
                </Badge>
                <Badge tone="neutral" size="xs">
                  统计周期 {range}
                </Badge>
              </div>
              <div className="num-tabular mt-1.5 flex flex-wrap items-center gap-x-3.5 gap-y-1 text-[11.5px] text-zinc-500 dark:text-zinc-400">
                <span className="inline-flex items-center gap-1">
                  <Clock className="h-3 w-3" />
                  {formatDateTime(report.fromUnix)} → {formatDateTime(report.toUnix)}
                </span>
                <span>覆盖 {report.serverCount} 台服务器</span>
                <span>累计 {report.totalSamples.toLocaleString()} 次采样</span>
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
            <Button variant="secondary" size="xs" onClick={() => void handleCopyMarkdown()}>
              {copiedMd ? (
                <Check className="h-3.5 w-3.5 text-emerald-500" />
              ) : (
                <Copy className="h-3.5 w-3.5" />
              )}
              <span>{copiedMd ? '已复制' : '复制摘要'}</span>
            </Button>
            <Button variant="secondary" size="xs" onClick={() => handleExport('md')}>
              <FileText className="h-3.5 w-3.5" />
              <span>Markdown</span>
            </Button>
            <Button variant="secondary" size="xs" onClick={() => handleExport('json')}>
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
          value={`${report.overallUptimePct.toFixed(2)}%`}
          sub={`当前在线 ${report.onlineServerCount}/${report.serverCount} 台`}
          tone={
            report.overallUptimePct >= 99
              ? 'emerald'
              : report.overallUptimePct >= 95
                ? 'accent'
                : 'amber'
          }
          icon={<Server className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="平均延迟"
          value={formatMs(report.overallAvgLatencyMs, 1)}
          sub={`P95 尾部延迟 ${formatMs(report.overallP95LatencyMs, 1)}`}
          tone={
            report.overallAvgLatencyMs <= 80
              ? 'emerald'
              : report.overallAvgLatencyMs <= 160
                ? 'accent'
                : 'amber'
          }
          icon={<Activity className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="平均抖动"
          value={formatMs(report.overallJitterMs, 1)}
          sub="反映周期内 RTT 离散度"
          tone={report.overallJitterMs <= 5 ? 'emerald' : 'accent'}
          icon={<TrendingUp className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="综合丢包率"
          value={`${report.overallAvgLossPct.toFixed(2)}%`}
          sub={`共触发 ${report.totalAlerts} 条告警记录`}
          tone={
            report.overallAvgLossPct <= 0.5
              ? 'emerald'
              : report.overallAvgLossPct <= 3
                ? 'amber'
                : 'rose'
          }
          icon={<AlertTriangle className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="中断 / 路由漂移"
          value={`${report.totalOutages} / ${report.totalRouteChanges}`}
          sub="断连次数 / 路径变化次数"
          tone={
            report.totalOutages === 0 && report.totalRouteChanges === 0
              ? 'emerald'
              : 'amber'
          }
          icon={<Route className="h-3.5 w-3.5" />}
        />
      </div>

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
                  { value: 'global', label: '全局趋势' },
                  { value: 'server', label: '单台详情' },
                  { value: 'compare', label: '多台对比' },
                ]}
              />
              {chartMode === 'server' && serverSelectOptions.length > 0 && (
                <FieldSelect
                  size="sm"
                  value={inspectedServerId}
                  onChange={setInspectedServerId}
                  options={serverSelectOptions}
                  className="w-56"
                />
              )}
            </div>

            {chartMode === 'compare' ? (
              <div className="flex flex-wrap items-center gap-2.5 text-[10.5px] text-zinc-500">
                {compareTargets.map((srv, idx) => (
                  <span key={srv.serverId} className="inline-flex items-center gap-1">
                    <span
                      className="h-2 w-2 rounded-full"
                      style={{
                        backgroundColor:
                          COMPARE_LINE_COLORS[idx % COMPARE_LINE_COLORS.length],
                      }}
                    />
                    <span className="max-w-[100px] truncate">{srv.serverName}</span>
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
                      borderColor: isDark ? 'rgba(255,255,255,0.1)' : '#e4e4e7',
                      borderRadius: 12,
                      fontSize: 11.5,
                    }}
                  />
                  {compareTargets.map((srv, idx) => (
                    <Line
                      key={srv.serverId}
                      type="monotone"
                      dataKey={`s${idx}`}
                      name={srv.serverName}
                      stroke={COMPARE_LINE_COLORS[idx % COMPARE_LINE_COLORS.length]}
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
                    contentStyle={{
                      backgroundColor: isDark ? '#141418' : '#ffffff',
                      borderColor: isDark ? 'rgba(255,255,255,0.1)' : '#e4e4e7',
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
              </span>
              <span className="num-tabular text-[11px] text-zinc-400">
                共 {servers.length} 台
              </span>
            </div>
            <div className="space-y-1.5">
              {(
                [
                  { key: 'excellent', label: '极佳稳定', bar: 'bg-emerald-500', text: 'text-emerald-600 dark:text-emerald-400' },
                  { key: 'good', label: '良好稳定', bar: 'bg-blue-500', text: 'text-blue-600 dark:text-blue-400' },
                  { key: 'fair', label: '存在波动', bar: 'bg-amber-500', text: 'text-amber-600 dark:text-amber-400' },
                  { key: 'poor', label: '不稳定', bar: 'bg-rose-500', text: 'text-rose-600 dark:text-rose-400' },
                ] as const
              ).map((tier) => {
                const count =
                  report.gradeDistribution?.[tier.key] ??
                  servers.filter((s) => s.stabilityGrade === tier.key).length
                const pct = servers.length > 0 ? (count / servers.length) * 100 : 0
                return (
                  <div key={tier.key} className="flex items-center gap-2 text-[11px]">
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
                  const sub = formatSubRegion(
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
                  {bestServer.serverName}
                </span>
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
                  tone={getStabilityGradeMeta(worstServer.stabilityGrade).badgeTone}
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
                  const sub = formatSubRegion(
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
                  {worstServer.serverName}
                </span>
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
      <SurfaceCard padding="none" className="overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 px-3.5 py-2.5 dark:border-white/[0.07]">
          <SectionHeader
            icon={<Server className="h-3.5 w-3.5" />}
            title={`各服务器稳定性综合排行 (${filteredServers.length}/${servers.length})`}
            subtitle="点击任意行在上方切换该服务器的完整历史时序曲线"
          />
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3 w-3 -translate-y-1/2 text-zinc-400" />
              <input
                type="text"
                value={tableSearch}
                onChange={(e) => setTableSearch(e.target.value)}
                placeholder="搜索名称、主机、地区..."
                className="h-7 w-44 rounded-lg border border-zinc-200/90 bg-white pl-7 pr-2 text-[11.5px] text-zinc-900 outline-none focus:border-blue-500 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100"
              />
            </div>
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

        <div className="overflow-x-auto">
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
              {filteredServers.map((s, idx) => {
                const gMeta = getStabilityGradeMeta(s.stabilityGrade)
                const selected =
                  chartMode === 'server' && inspectedServerId === s.serverId
                const pathZh = formatCountryPathZh(s.latestPath)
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
                          idx < 3
                            ? 'border border-amber-500/25 bg-amber-500/12 text-amber-700 dark:text-amber-300'
                            : 'bg-zinc-100 text-zinc-600 dark:bg-white/[0.06] dark:text-zinc-300',
                        )}
                      >
                        #{idx + 1}
                      </span>
                    </td>
                    <td className="px-2 py-2">
                      {(() => {
                        const ccZh = getCountryNameZh(
                          s.entryCountry,
                          s.entryCountryName,
                        )
                        const subRegion = formatSubRegion(s.entryCity, ccZh)
                        return (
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
                        )
                      })()}
                    </td>
                    <td className="px-2 py-2">
                      <div className="flex items-center gap-1.5">
                        <span className="max-w-[140px] truncate font-medium text-zinc-900 dark:text-zinc-100">
                          {s.serverName}
                        </span>
                        {s.primaryCarrier && (
                          <Badge tone="neutral" size="xs">
                            {s.primaryCarrier}
                          </Badge>
                        )}
                      </div>
                      <div className="truncate font-mono-code text-[10px] text-zinc-400">
                        {maskHost(s.host)}
                        {s.resolvedIp
                          ? ` · ${maskIpPort(s.resolvedIp, s.tcpPort)}`
                          : ''}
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
                      <div
                        className={cn(
                          'font-semibold',
                          getUptimeColorClass(s.uptimePct),
                        )}
                      >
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
                      <span
                        className={cn(
                          'font-semibold',
                          getLossColorClass(s.lossAvgPct),
                        )}
                      >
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
              })}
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
            subtitle="按时间倒序记录中断、恢复、丢包超限、延迟飙升与路由漂移事件"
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
