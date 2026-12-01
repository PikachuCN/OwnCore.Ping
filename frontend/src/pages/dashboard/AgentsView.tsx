import { useEffect, useMemo, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  Activity,
  ArrowDown,
  ArrowUp,
  Clock,
  Cpu,
  HardDrive,
  LayoutGrid,
  List,
  Network,
  Server,
  X,
} from 'lucide-react'
import {
  Area,
  CartesianGrid,
  ComposedChart,
  Line,
  LineChart,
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
import {
  Badge,
  Button,
  EmptyState,
  KpiTile,
  SegmentedControl,
  SurfaceCard,
  cn,
} from '../../components/ui'
import type {
  AgentHistoryResponse,
  MonitorNode,
  ThemeMode,
} from '../../types/api'
import {
  extractErrorMessage,
  formatBytes,
  formatBytesPerSec,
  formatRelativeTime,
  formatTimeAxis,
  formatUptime,
  getUsageBarClass,
  getUsageTextClass,
} from '../../utils/format'
import {
  getCountryNameZh,
  isCoarseChinaRegionName,
  isPrivateIPv4OrV6,
} from '../../utils/geoCoords'
import { usePrivacy } from '../../utils/privacy'

function isAgentPrivateIp(agent: MonitorNode): boolean {
  if (agent.publicIpGeo?.isPrivate) return true
  const ip = (agent.publicIp ?? '').trim().toLowerCase()
  if (!ip) return false
  if (ip === 'localhost' || ip === '::1' || ip === '::') return true
  if (ip.includes(':')) {
    if (/^f[cd][0-9a-f]{2}:/i.test(ip) || /^fe[89ab][0-9a-f]:/i.test(ip)) {
      return true
    }
    if (ip.startsWith('::ffff:')) {
      return isPrivateIPv4OrV6(ip.slice(7))
    }
    return false
  }
  return isPrivateIPv4OrV6(ip)
}

function formatAgentGeoParts(agent: MonitorNode): {
  full: string
  subRegion: string
  carrierTag: string
  coordsText: string
} {
  const geo = agent.publicIpGeo
  const effLat = agent.latitude || geo?.latitude || 0
  const effLon = agent.longitude || geo?.longitude || 0
  const coordsText =
    Math.abs(effLat) > 0.001 || Math.abs(effLon) > 0.001
      ? `${effLat.toFixed(2)}, ${effLon.toFixed(2)}`
      : ''

  if (!geo || geo.isPrivate) {
    const fallbackRegion = !isCoarseChinaRegionName(agent.regionName)
      ? (agent.regionName ?? '').trim()
      : ''
    return {
      full: fallbackRegion,
      subRegion: fallbackRegion,
      carrierTag: '',
      coordsText,
    }
  }
  const country =
    geo.countryCode || geo.countryName
      ? getCountryNameZh(geo.countryCode, geo.countryName)
      : ''
  const city =
    (geo.city ?? '').trim() ||
    (!isCoarseChinaRegionName(agent.regionName) ? (agent.regionName ?? '').trim() : '')
  const subRegion =
    city && city !== country && city !== `中国${country}` ? city : ''
  const parts: string[] = []
  if (country && country !== '未识别') parts.push(country)
  if (subRegion) parts.push(subRegion)
  return {
    full: parts.join(' · '),
    subRegion,
    carrierTag: (geo.carrierTag ?? '').trim(),
    coordsText,
  }
}

interface AgentsViewProps {
  agents: MonitorNode[]
  theme: ThemeMode
  externalSelectAgentId?: string | null
  onClearExternalSelect?: () => void
  onOpenAdminNodes?: () => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type AgentViewMode = 'grid' | 'table'

export function AgentsView({
  agents,
  theme,
  externalSelectAgentId,
  onClearExternalSelect,
  onOpenAdminNodes,
  onNotify,
}: AgentsViewProps) {
  const { maskIP, maskText, privacyMode } = usePrivacy()
  const [viewMode, setViewMode] = useState<AgentViewMode>('grid')
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<'all' | 'online' | 'offline'>('all')
  const [selectedAgentId, setSelectedAgentId] = useState<string | null>(null)
  const [historyRange, setHistoryRange] = useState<'1h' | '6h' | '24h' | '48h'>('6h')
  const [historyData, setHistoryData] = useState<AgentHistoryResponse | null>(null)
  const [historyLoading, setHistoryLoading] = useState(false)

  useEffect(() => {
    if (externalSelectAgentId) {
      setSelectedAgentId(externalSelectAgentId)
      onClearExternalSelect?.()
    }
  }, [externalSelectAgentId, onClearExternalSelect])

  useEffect(() => {
    if (!selectedAgentId) return
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        setSelectedAgentId(null)
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [selectedAgentId])

  useEffect(() => {
    if (!selectedAgentId) {
      setHistoryData(null)
      return
    }
    let cancelled = false
    setHistoryLoading(true)
    api
      .getAgentHistory(selectedAgentId, historyRange)
      .then((res) => {
        if (!cancelled) setHistoryData(res)
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载主机历史指标失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setHistoryLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [selectedAgentId, historyRange, privacyMode, onNotify])

  const searchSuggestions = useMemo<SearchSuggestionItem[]>(() => {
    const items: SearchSuggestionItem[] = []
    const regionMap = new Map<string, { code?: string; count: number }>()
    const cityMap = new Map<string, { code?: string; count: number }>()
    const platformMap = new Map<string, number>()
    const carrierMap = new Map<string, number>()

    for (const a of agents) {
      const code = a.regionCode || a.publicIpGeo?.countryCode
      const countryZh = code
        ? getCountryNameZh(code, a.regionName || a.publicIpGeo?.countryName)
        : ''
      if (countryZh && countryZh !== '未识别') {
        const existing = regionMap.get(countryZh)
        if (existing) existing.count += 1
        else regionMap.set(countryZh, { code, count: 1 })
      }
      const geoParts = formatAgentGeoParts(a)
      if (geoParts.subRegion) {
        const existing = cityMap.get(geoParts.subRegion)
        if (existing) existing.count += 1
        else cityMap.set(geoParts.subRegion, { code, count: 1 })
      } else if (a.regionName && a.regionName !== countryZh) {
        const existing = cityMap.get(a.regionName)
        if (existing) existing.count += 1
        else cityMap.set(a.regionName, { code, count: 1 })
      }
      const platform = (a.hostMeta?.platform || a.capabilities.os || '').trim()
      if (platform) {
        platformMap.set(platform, (platformMap.get(platform) ?? 0) + 1)
      }
      if (geoParts.carrierTag) {
        carrierMap.set(
          geoParts.carrierTag,
          (carrierMap.get(geoParts.carrierTag) ?? 0) + 1,
        )
      }
    }

    for (const [label, info] of Array.from(regionMap.entries()).sort(
      (a, b) => b[1].count - a[1].count || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )) {
      items.push({
        value: label,
        label,
        category: '国家地区',
        countryCode: info.code,
        sublabel: `${info.count} 台`,
      })
    }

    for (const [city, info] of Array.from(cityMap.entries()).sort(
      (a, b) => b[1].count - a[1].count || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )) {
      items.push({
        value: city,
        label: city,
        category: '城市区域',
        countryCode: info.code,
        sublabel: `${info.count} 台`,
      })
    }

    for (const [platform, count] of Array.from(platformMap.entries()).sort(
      (a, b) => b[1] - a[1] || a[0].localeCompare(b[0]),
    )) {
      items.push({
        value: platform,
        label: platform,
        category: '系统平台',
        sublabel: `${count} 台`,
      })
    }

    for (const [carrier, count] of Array.from(carrierMap.entries()).sort(
      (a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )) {
      items.push({
        value: carrier,
        label: carrier,
        category: '骨干线路',
        sublabel: `${count} 台`,
      })
    }

    for (const a of agents) {
      const safeName = maskText(a.name)
      const subParts = [
        a.hostMeta?.platform || a.capabilities.os,
        a.publicIp ? maskIP(a.publicIp) : undefined,
      ].filter(Boolean)
      items.push({
        value: safeName,
        label: safeName,
        category: '主机',
        countryCode: a.regionCode || a.publicIpGeo?.countryCode,
        statusDot: a.status === 'online' ? 'emerald' : 'rose',
        sublabel: subParts.join(' · '),
      })
    }

    return items
  }, [agents, maskIP, maskText])

  const filteredAgents = useMemo(() => {
    const q = search.trim().toLowerCase()
    return agents.filter((a) => {
      if (statusFilter === 'online' && a.status !== 'online') return false
      if (statusFilter === 'offline' && a.status === 'online') return false
      if (!q) return true
      const countryZh = getCountryNameZh(
        a.regionCode || a.publicIpGeo?.countryCode,
        a.regionName || a.publicIpGeo?.countryName,
      )
      return (
        a.name.toLowerCase().includes(q) ||
        (a.hostMeta?.hostname ?? '').toLowerCase().includes(q) ||
        (a.hostMeta?.platform ?? '').toLowerCase().includes(q) ||
        (a.capabilities.os ?? '').toLowerCase().includes(q) ||
        (a.regionName ?? '').toLowerCase().includes(q) ||
        countryZh.toLowerCase().includes(q) ||
        (a.regionCode ?? '').toLowerCase().includes(q) ||
        (a.publicIp ?? '').toLowerCase().includes(q) ||
        (a.publicIp ? maskIP(a.publicIp).toLowerCase().includes(q) : false) ||
        (a.publicIpGeo?.city ?? '').toLowerCase().includes(q) ||
        (a.publicIpGeo?.countryName ?? '').toLowerCase().includes(q) ||
        (a.publicIpGeo?.carrierTag ?? '').toLowerCase().includes(q)
      )
    })
  }, [agents, search, statusFilter, maskIP])

  const summary = useMemo(() => {
    const online = agents.filter((a) => a.status === 'online')
    const avgCpu =
      online.length > 0
        ? online.reduce((s, a) => s + (a.latestHostMetric?.cpuPct ?? 0), 0) / online.length
        : 0
    const totalRx = online.reduce((s, a) => s + (a.latestHostMetric?.netRxBps ?? 0), 0)
    const totalTx = online.reduce((s, a) => s + (a.latestHostMetric?.netTxBps ?? 0), 0)
    const totalCores = agents.reduce((s, a) => s + (a.hostMeta?.cpuCores ?? 0), 0)
    return {
      total: agents.length,
      online: online.length,
      avgCpu,
      totalRx,
      totalTx,
      totalCores,
    }
  }, [agents])

  const selectedAgent = useMemo(
    () => agents.find((a) => a.id === selectedAgentId) ?? historyData?.node ?? null,
    [agents, selectedAgentId, historyData],
  )

  const chartSeries = useMemo(() => {
    return (historyData?.history ?? []).map((h) => ({
      time: formatTimeAxis(h.tsUnix || h.timestamp || 0, historyRange),
      cpuPct: Number(h.cpuPct.toFixed(1)),
      memPct:
        h.memTotal > 0 ? Number(((h.memUsed / h.memTotal) * 100).toFixed(1)) : 0,
      rxMBs: Number((h.netRxBps / (1024 * 1024)).toFixed(2)),
      txMBs: Number((h.netTxBps / (1024 * 1024)).toFixed(2)),
      load1: Number(h.load1.toFixed(2)),
    }))
  }, [historyData, historyRange])

  const isDark = theme === 'dark'
  const gridStroke = isDark ? 'rgba(255,255,255,0.06)' : 'rgba(24,24,27,0.07)'
  const axisTickColor = '#71717a'

  if (agents.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center p-4">
        <EmptyState
          icon={<Cpu className="h-5 w-5" strokeWidth={1.65} />}
          title="尚未接入目标机 Agent"
          description="前往管理后台创建 Agent 或双向（both）节点并复制一键安装命令部署到被监控服务器，即可实时查看 CPU、内存、磁盘、带宽与系统负载。"
          actions={
            onOpenAdminNodes && (
              <Button variant="accent" size="sm" onClick={onOpenAdminNodes}>
                <span>前往管理后台部署 Agent</span>
              </Button>
            )
          }
          className="w-full max-w-xl"
        />
      </div>
    )
  }

  return (
    <div className="page-enter relative flex min-h-0 flex-1 flex-col gap-3 overflow-hidden">
      {/* Row 1: Summary KPIs */}
      <div className="grid shrink-0 grid-cols-2 gap-2.5 lg:grid-cols-4">
        <KpiTile
          label="在线主机 Agent"
          value={`${summary.online}/${summary.total}`}
          sub={`总计 ${summary.totalCores || '—'} 核心计算资源`}
          tone={summary.online === summary.total ? 'emerald' : 'amber'}
          icon={<Server className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="集群平均 CPU"
          value={`${summary.avgCpu.toFixed(1)}%`}
          sub="在线主机实时平均使用率"
          tone={
            summary.avgCpu < 60 ? 'emerald' : summary.avgCpu < 80 ? 'amber' : 'rose'
          }
          icon={<Cpu className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="聚合下行速率"
          value={formatBytesPerSec(summary.totalRx)}
          sub="全部在线主机网卡总入站"
          tone="accent"
          icon={<ArrowDown className="h-3.5 w-3.5" />}
        />
        <KpiTile
          label="聚合上行速率"
          value={formatBytesPerSec(summary.totalTx)}
          sub="全部在线主机网卡总出站"
          tone="accent"
          icon={<ArrowUp className="h-3.5 w-3.5" />}
        />
      </div>

      {/* Row 2: Filter & View Toggle Toolbar */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <SearchSuggestInput
            size="sm"
            value={search}
            onChange={setSearch}
            suggestions={searchSuggestions}
            storageKey="owncore-search-agents"
            placeholder="搜索主机名、系统、地区、线路..."
            ariaLabel="搜索主机探针 Agent"
            className="w-56"
            inputClassName="dark:bg-[#141418]"
          />
          <SegmentedControl<'all' | 'online' | 'offline'>
            size="xs"
            value={statusFilter}
            onChange={setStatusFilter}
            options={[
              { value: 'all', label: '全部', badge: agents.length },
              { value: 'online', label: '在线', badge: summary.online },
              {
                value: 'offline',
                label: '离线',
                badge: agents.length - summary.online || undefined,
              },
            ]}
          />
        </div>

        <SegmentedControl<AgentViewMode>
          size="xs"
          value={viewMode}
          onChange={setViewMode}
          options={[
            { value: 'grid', label: '卡片', icon: <LayoutGrid className="h-3 w-3" /> },
            { value: 'table', label: '表格', icon: <List className="h-3 w-3" /> },
          ]}
        />
      </div>

      {/* Row 3: Grid Cards OR Dense Table */}
      <div className="min-h-0 flex-1 overflow-y-auto pr-0.5 pb-2">
        {viewMode === 'grid' ? (
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
            {filteredAgents.map((agent, idx) => {
              const m = agent.latestHostMetric
              const memPct = m && m.memTotal > 0 ? (m.memUsed / m.memTotal) * 100 : 0
              const swapPct =
                m && m.swapTotal > 0 ? (m.swapUsed / m.swapTotal) * 100 : 0
              const diskPct =
                m && m.diskTotal > 0 ? (m.diskUsed / m.diskTotal) * 100 : 0
              const online = agent.status === 'online'
              const isPrivIp = isAgentPrivateIp(agent)
              const geoParts = formatAgentGeoParts(agent)

              return (
                <SurfaceCard
                  key={agent.id}
                  padding="md"
                  interactive
                  style={{ '--stagger-index': idx } as React.CSSProperties}
                  onClick={() => setSelectedAgentId(agent.id)}
                  className="stagger-item flex flex-col gap-3"
                >
                  {/* Card Header */}
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span
                          className={cn(
                            'h-2 w-2 shrink-0 rounded-full',
                            online ? 'bg-emerald-500' : 'bg-zinc-400 dark:bg-zinc-600',
                          )}
                        />
                        <h3 className="truncate text-[13.5px] font-semibold text-zinc-950 dark:text-zinc-50">
                          {agent.name}
                        </h3>
                        <CountryBadge
                          code={agent.regionCode || agent.publicIpGeo?.countryCode}
                          fallbackName={agent.regionName || agent.publicIpGeo?.countryName}
                          labelMode="zh"
                          size="xs"
                        />
                        {geoParts.subRegion && (
                          <span
                            title={
                              geoParts.coordsText
                                ? `${geoParts.full || geoParts.subRegion} (${geoParts.coordsText})`
                                : geoParts.full || geoParts.subRegion
                            }
                            className="max-w-[110px] truncate text-[11px] font-medium text-zinc-600 dark:text-zinc-300"
                          >
                            {geoParts.subRegion}
                          </span>
                        )}
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-zinc-500 dark:text-zinc-400">
                        <span>
                          {agent.hostMeta?.platform || agent.capabilities.os || 'Linux'}{' '}
                          · {agent.hostMeta?.arch || agent.capabilities.arch || 'amd64'}
                        </span>
                        {agent.role === 'both' && (
                          <Badge tone="accent" size="xs">
                            兼任探针
                          </Badge>
                        )}
                      </div>
                      {(agent.publicIp || geoParts.full || geoParts.carrierTag) && (
                        <div className="mt-1 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                          {agent.publicIp && (
                            <span className="font-mono-code text-zinc-600 dark:text-zinc-300">
                              {maskIP(agent.publicIp)}
                            </span>
                          )}
                          {isPrivIp ? (
                            <Badge tone="amber" size="xs">
                              内网 IP
                            </Badge>
                          ) : (
                            <>
                              {geoParts.full && (
                                <span
                                  title={geoParts.full}
                                  className="max-w-[170px] truncate text-zinc-600 dark:text-zinc-300"
                                >
                                  {geoParts.full}
                                </span>
                              )}
                              {geoParts.carrierTag && (
                                <Badge tone="neutral" size="xs">
                                  {geoParts.carrierTag}
                                </Badge>
                              )}
                            </>
                          )}
                        </div>
                      )}
                    </div>
                    <div className="shrink-0 text-right">
                      <Badge tone={online ? 'emerald' : 'neutral'} size="xs">
                        {online ? '在线' : '离线'}
                      </Badge>
                      <div className="num-tabular mt-1 text-[10px] text-zinc-400">
                        {m ? `运行 ${formatUptime(m.uptimeSec)}` : formatRelativeTime(agent.lastSeenAt)}
                      </div>
                    </div>
                  </div>

                  {/* Resource Bars */}
                  {m ? (
                    <div className="space-y-2">
                      {/* CPU */}
                      <div>
                        <div className="flex items-center justify-between text-[11px]">
                          <span className="text-zinc-500 dark:text-zinc-400">
                            CPU {agent.hostMeta?.cpuCores ? `(${agent.hostMeta.cpuCores} 核)` : ''}
                          </span>
                          <span
                            className={cn(
                              'num-tabular font-mono-code font-semibold',
                              getUsageTextClass(m.cpuPct),
                            )}
                          >
                            {m.cpuPct.toFixed(1)}%
                          </span>
                        </div>
                        <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-zinc-100 dark:bg-white/[0.07]">
                          <div
                            className={cn(
                              'h-full rounded-full transition-all duration-300',
                              getUsageBarClass(m.cpuPct),
                            )}
                            style={{ width: `${Math.min(100, m.cpuPct)}%` }}
                          />
                        </div>
                      </div>

                      {/* Memory + Swap */}
                      <div>
                        <div className="flex items-center justify-between text-[11px]">
                          <span className="text-zinc-500 dark:text-zinc-400">
                            内存
                            {m.swapTotal > 0 ? ` · Swap ${swapPct.toFixed(0)}%` : ''}
                          </span>
                          <span className="num-tabular font-mono-code text-[11px] font-medium text-zinc-700 dark:text-zinc-200">
                            {formatBytes(m.memUsed)} / {formatBytes(m.memTotal)} ({memPct.toFixed(0)}%)
                          </span>
                        </div>
                        <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-zinc-100 dark:bg-white/[0.07]">
                          <div
                            className={cn(
                              'h-full rounded-full transition-all duration-300',
                              getUsageBarClass(memPct),
                            )}
                            style={{ width: `${Math.min(100, memPct)}%` }}
                          />
                        </div>
                      </div>

                      {/* Disk */}
                      <div>
                        <div className="flex items-center justify-between text-[11px]">
                          <span className="text-zinc-500 dark:text-zinc-400">磁盘</span>
                          <span className="num-tabular font-mono-code text-[11px] font-medium text-zinc-700 dark:text-zinc-200">
                            {formatBytes(m.diskUsed)} / {formatBytes(m.diskTotal)} ({diskPct.toFixed(0)}%)
                          </span>
                        </div>
                        <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-zinc-100 dark:bg-white/[0.07]">
                          <div
                            className={cn(
                              'h-full rounded-full transition-all duration-300',
                              getUsageBarClass(diskPct),
                            )}
                            style={{ width: `${Math.min(100, diskPct)}%` }}
                          />
                        </div>
                      </div>

                      {/* Network & Load Footer */}
                      <div className="grid grid-cols-2 gap-2 border-t border-zinc-200/75 pt-2.5 text-[11px] dark:border-white/[0.07]">
                        <div>
                          <div className="text-[10px] text-zinc-400">实时速率 / 累计流量</div>
                          <div className="num-tabular mt-0.5 flex items-center gap-2 font-mono-code text-[11px]">
                            <span className="text-emerald-600 dark:text-emerald-400">
                              ↓{formatBytesPerSec(m.netRxBps)}
                            </span>
                            <span className="text-blue-600 dark:text-blue-400">
                              ↑{formatBytesPerSec(m.netTxBps)}
                            </span>
                          </div>
                          <div className="num-tabular text-[10px] text-zinc-400">
                            总计 ↓{formatBytes(m.netRxTotal)} · ↑{formatBytes(m.netTxTotal)}
                          </div>
                        </div>
                        <div className="text-right">
                          <div className="text-[10px] text-zinc-400">Load 1 / 5 / 15</div>
                          <div className="num-tabular mt-0.5 font-mono-code text-[11px] font-medium text-zinc-700 dark:text-zinc-200">
                            {m.load1.toFixed(2)} · {m.load5.toFixed(2)} · {m.load15.toFixed(2)}
                          </div>
                          <div className="num-tabular text-[10px] text-zinc-400">
                            TCP {m.tcpConns} 连接
                          </div>
                        </div>
                      </div>
                    </div>
                  ) : (
                    <div className="rounded-xl border border-dashed border-zinc-200/80 py-6 text-center text-xs text-zinc-400 dark:border-white/[0.08]">
                      等待主机 Agent 上报首次遥测数据
                    </div>
                  )}
                </SurfaceCard>
              )
            })}
          </div>
        ) : (
          <SurfaceCard padding="none" className="overflow-hidden">
            <div className="overflow-x-auto">
              <table className="w-full min-w-[1060px] border-collapse text-left text-xs">
                <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                  <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                    <th className="px-3 py-2">主机名称 / 系统</th>
                    <th className="px-2 py-2">地区 / 外网出口</th>
                    <th className="px-2 py-2">CPU</th>
                    <th className="px-2 py-2">内存 / Swap</th>
                    <th className="px-2 py-2">磁盘</th>
                    <th className="px-2 py-2">实时带宽 (↓ / ↑)</th>
                    <th className="px-2 py-2">累计流量</th>
                    <th className="px-2 py-2">Load 1/5/15</th>
                    <th className="px-3 py-2 text-right">在线时长</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                  {filteredAgents.map((agent) => {
                    const m = agent.latestHostMetric
                    const memPct = m && m.memTotal > 0 ? (m.memUsed / m.memTotal) * 100 : 0
                    const diskPct = m && m.diskTotal > 0 ? (m.diskUsed / m.diskTotal) * 100 : 0
                    const isPrivIp = isAgentPrivateIp(agent)
                    const geoParts = formatAgentGeoParts(agent)
                    return (
                      <tr
                        key={agent.id}
                        onClick={() => setSelectedAgentId(agent.id)}
                        className="cursor-pointer transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]"
                      >
                        <td className="px-3 py-2">
                          <div className="flex items-center gap-1.5">
                            <span
                              className={cn(
                                'h-2 w-2 shrink-0 rounded-full',
                                agent.status === 'online'
                                  ? 'bg-emerald-500'
                                  : 'bg-zinc-400',
                              )}
                            />
                            <span className="font-semibold text-zinc-900 dark:text-zinc-100">
                              {agent.name}
                            </span>
                          </div>
                          <div className="pl-3.5 text-[10.5px] text-zinc-400">
                            {agent.hostMeta?.platform || agent.capabilities.os} ·{' '}
                            {agent.hostMeta?.arch || agent.capabilities.arch}
                          </div>
                        </td>
                        <td className="px-2 py-2">
                          <div className="flex flex-wrap items-center gap-1">
                            <CountryBadge
                              code={agent.regionCode || agent.publicIpGeo?.countryCode}
                              fallbackName={agent.regionName || agent.publicIpGeo?.countryName}
                              labelMode="zh"
                              size="xs"
                            />
                            {!isPrivIp && geoParts.subRegion && (
                              <span
                                title={geoParts.full || geoParts.subRegion}
                                className="max-w-[120px] truncate text-[11px] font-medium text-zinc-700 dark:text-zinc-300"
                              >
                                {geoParts.subRegion}
                              </span>
                            )}
                            {!isPrivIp && geoParts.carrierTag && (
                              <Badge tone="neutral" size="xs">
                                {geoParts.carrierTag}
                              </Badge>
                            )}
                          </div>
                          {agent.publicIp && (
                            <div className="mt-0.5 flex items-center gap-1.5 font-mono-code text-[10px] text-zinc-400 dark:text-zinc-500">
                              <span>{maskIP(agent.publicIp)}</span>
                              {isPrivIp && (
                                <span className="font-sans">
                                  <Badge tone="amber" size="xs">
                                    内网 IP
                                  </Badge>
                                </span>
                              )}
                            </div>
                          )}
                        </td>
                        <td className="num-tabular px-2 py-2 font-mono-code">
                          {m ? (
                            <span className={cn('font-semibold', getUsageTextClass(m.cpuPct))}>
                              {m.cpuPct.toFixed(1)}%
                            </span>
                          ) : (
                            '—'
                          )}
                        </td>
                        <td className="num-tabular px-2 py-2 font-mono-code">
                          {m ? `${memPct.toFixed(0)}% (${formatBytes(m.memUsed)})` : '—'}
                        </td>
                        <td className="num-tabular px-2 py-2 font-mono-code">
                          {m ? `${diskPct.toFixed(0)}%` : '—'}
                        </td>
                        <td className="num-tabular px-2 py-2 font-mono-code text-[11px]">
                          {m ? (
                            <div className="flex items-center gap-2">
                              <span className="text-emerald-600 dark:text-emerald-400">
                                ↓{formatBytesPerSec(m.netRxBps)}
                              </span>
                              <span className="text-blue-600 dark:text-blue-400">
                                ↑{formatBytesPerSec(m.netTxBps)}
                              </span>
                            </div>
                          ) : (
                            '—'
                          )}
                        </td>
                        <td className="num-tabular px-2 py-2 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                          {m
                            ? `↓${formatBytes(m.netRxTotal)} / ↑${formatBytes(m.netTxTotal)}`
                            : '—'}
                        </td>
                        <td className="num-tabular px-2 py-2 font-mono-code text-[11px] text-zinc-600 dark:text-zinc-300">
                          {m
                            ? `${m.load1.toFixed(2)} / ${m.load5.toFixed(2)} / ${m.load15.toFixed(2)}`
                            : '—'}
                        </td>
                        <td className="num-tabular px-3 py-2 text-right text-zinc-500 dark:text-zinc-400">
                          {m ? formatUptime(m.uptimeSec) : '离线'}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          </SurfaceCard>
        )}
      </div>

      {/* Right Slide-Over Agent Telemetry History Drawer */}
      {selectedAgentId &&
        selectedAgent &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            className="backdrop-enter fixed inset-0 z-40 flex justify-end bg-black/45 backdrop-blur-[2px]"
            onClick={() => setSelectedAgentId(null)}
          >
            <div
              className="drawer-enter flex h-full w-full max-w-[740px] flex-col border-l border-zinc-200/90 bg-white shadow-2xl dark:border-white/[0.08] dark:bg-[#111114]"
              onClick={(e) => e.stopPropagation()}
            >
              <div className="flex shrink-0 items-center justify-between gap-3 border-b border-zinc-200/80 px-4 py-3 dark:border-white/[0.07]">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span
                      className={cn(
                        'h-2 w-2 rounded-full',
                        selectedAgent.status === 'online' ? 'bg-emerald-500' : 'bg-zinc-400',
                      )}
                    />
                    <span className="truncate text-[14.5px] font-semibold text-zinc-950 dark:text-zinc-50">
                      {selectedAgent.name}
                    </span>
                    <CountryBadge
                      code={selectedAgent.regionCode || selectedAgent.publicIpGeo?.countryCode}
                      fallbackName={selectedAgent.regionName || selectedAgent.publicIpGeo?.countryName}
                      labelMode="zh"
                      size="xs"
                    />
                  </div>
                  {(() => {
                    const isPrivIp = isAgentPrivateIp(selectedAgent)
                    const geoParts = formatAgentGeoParts(selectedAgent)
                    return (
                      <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[11px] text-zinc-500 dark:text-zinc-400">
                        <span>{selectedAgent.hostMeta?.platform || 'Linux'}</span>
                        {selectedAgent.hostMeta?.cpuModel && (
                          <span className="truncate">{selectedAgent.hostMeta.cpuModel}</span>
                        )}
                        {selectedAgent.publicIp && (
                          <span className="font-mono-code">
                            IP: {maskIP(selectedAgent.publicIp)}
                          </span>
                        )}
                        {selectedAgent.publicIp && isPrivIp ? (
                          <Badge tone="amber" size="xs">
                            内网 IP
                          </Badge>
                        ) : (
                          <>
                            {geoParts.full && (
                              <span className="text-zinc-600 dark:text-zinc-300">
                                出口：{geoParts.full}
                              </span>
                            )}
                            {geoParts.coordsText && (
                              <span className="num-tabular font-mono-code text-[10.5px] text-zinc-400">
                                ({geoParts.coordsText})
                              </span>
                            )}
                            {geoParts.carrierTag && (
                              <Badge tone="neutral" size="xs">
                                {geoParts.carrierTag}
                              </Badge>
                            )}
                          </>
                        )}
                      </div>
                    )
                  })()}
                </div>

                <div className="flex shrink-0 items-center gap-2">
                  <SegmentedControl<'1h' | '6h' | '24h' | '48h'>
                    size="xs"
                    value={historyRange}
                    onChange={setHistoryRange}
                    options={[
                      { value: '1h', label: '1h' },
                      { value: '6h', label: '6h' },
                      { value: '24h', label: '24h' },
                      { value: '48h', label: '48h' },
                    ]}
                  />
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => setSelectedAgentId(null)}
                    className="h-7 w-7 px-0"
                  >
                    <X className="h-4 w-4" />
                  </Button>
                </div>
              </div>

              <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
                {/* System Spec Strip */}
                {selectedAgent.latestHostMetric && (
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                    <SurfaceCard padding="sm" tone="subtle">
                      <div className="flex items-center gap-1 text-[10.5px] text-zinc-500">
                        <Cpu className="h-3 w-3" /> CPU / Load1
                      </div>
                      <div className="num-tabular mt-1 font-mono-code text-[14px] font-semibold text-zinc-900 dark:text-zinc-50">
                        {selectedAgent.latestHostMetric.cpuPct.toFixed(1)}%
                      </div>
                      <div className="num-tabular text-[10px] text-zinc-400">
                        Load {selectedAgent.latestHostMetric.load1.toFixed(2)}
                      </div>
                    </SurfaceCard>
                    <SurfaceCard padding="sm" tone="subtle">
                      <div className="flex items-center gap-1 text-[10.5px] text-zinc-500">
                        <Activity className="h-3 w-3" /> 内存
                      </div>
                      <div className="num-tabular mt-1 font-mono-code text-[14px] font-semibold text-zinc-900 dark:text-zinc-50">
                        {formatBytes(selectedAgent.latestHostMetric.memUsed)}
                      </div>
                      <div className="num-tabular text-[10px] text-zinc-400">
                        共 {formatBytes(selectedAgent.latestHostMetric.memTotal)}
                      </div>
                    </SurfaceCard>
                    <SurfaceCard padding="sm" tone="subtle">
                      <div className="flex items-center gap-1 text-[10.5px] text-zinc-500">
                        <HardDrive className="h-3 w-3" /> 磁盘
                      </div>
                      <div className="num-tabular mt-1 font-mono-code text-[14px] font-semibold text-zinc-900 dark:text-zinc-50">
                        {formatBytes(selectedAgent.latestHostMetric.diskUsed)}
                      </div>
                      <div className="num-tabular text-[10px] text-zinc-400">
                        共 {formatBytes(selectedAgent.latestHostMetric.diskTotal)}
                      </div>
                    </SurfaceCard>
                    <SurfaceCard padding="sm" tone="subtle">
                      <div className="flex items-center gap-1 text-[10.5px] text-zinc-500">
                        <Clock className="h-3 w-3" /> 在线时长
                      </div>
                      <div className="num-tabular mt-1 text-[13px] font-semibold text-zinc-900 dark:text-zinc-50">
                        {formatUptime(selectedAgent.latestHostMetric.uptimeSec)}
                      </div>
                      <div className="num-tabular text-[10px] text-zinc-400">
                        TCP {selectedAgent.latestHostMetric.tcpConns} 连接
                      </div>
                    </SurfaceCard>
                  </div>
                )}

                {/* CPU & Memory Chart */}
                <SurfaceCard padding="none" className="overflow-hidden">
                  <div className="flex items-center justify-between border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3.5 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
                    <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                      CPU 与内存使用率趋势 ({historyRange})
                    </span>
                    <div className="flex items-center gap-3 text-[10.5px] text-zinc-500">
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-blue-500" /> CPU %
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-violet-500" /> 内存 %
                      </span>
                    </div>
                  </div>
                  <div className="h-52 px-2 py-2">
                    {historyLoading ? (
                      <div className="flex h-full items-center justify-center text-xs text-zinc-400">
                        加载历史曲线...
                      </div>
                    ) : chartSeries.length === 0 ? (
                      <div className="flex h-full items-center justify-center text-xs text-zinc-400">
                        暂无历史遥测记录
                      </div>
                    ) : (
                      <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                        <ComposedChart
                          data={chartSeries}
                          margin={{ top: 6, right: 10, left: -16, bottom: 0 }}
                        >
                          <defs>
                            <linearGradient id="agCpuGrad" x1="0" y1="0" x2="0" y2="1">
                              <stop offset="0%" stopColor="#3b82f6" stopOpacity={0.28} />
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
                            domain={[0, 100]}
                            tick={{ fontSize: 10.5, fill: axisTickColor }}
                            tickLine={false}
                            axisLine={false}
                            tickFormatter={(v) => `${v}%`}
                            width={46}
                          />
                          <Tooltip
                            contentStyle={{
                              backgroundColor: isDark ? '#141418' : '#ffffff',
                              borderColor: isDark ? 'rgba(255,255,255,0.1)' : '#e4e4e7',
                              borderRadius: 12,
                              fontSize: 11.5,
                            }}
                          />
                          <Area
                            type="monotone"
                            dataKey="cpuPct"
                            name="CPU %"
                            stroke="#3b82f6"
                            strokeWidth={1.9}
                            fill="url(#agCpuGrad)"
                            dot={false}
                            isAnimationActive={false}
                          />
                          <Line
                            type="monotone"
                            dataKey="memPct"
                            name="内存 %"
                            stroke="#8b5cf6"
                            strokeWidth={1.85}
                            dot={false}
                            isAnimationActive={false}
                          />
                        </ComposedChart>
                      </ResponsiveContainer>
                    )}
                  </div>
                </SurfaceCard>

                {/* Network RX / TX Chart */}
                <SurfaceCard padding="none" className="overflow-hidden">
                  <div className="flex items-center justify-between border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3.5 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
                    <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                      <Network className="h-3.5 w-3.5 text-emerald-500" />
                      网卡实时速率趋势 (MB/s)
                    </span>
                    <div className="flex items-center gap-3 text-[10.5px] text-zinc-500">
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-emerald-500" /> 下行 RX
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-blue-500" /> 上行 TX
                      </span>
                    </div>
                  </div>
                  <div className="h-48 px-2 py-2">
                    {chartSeries.length === 0 ? (
                      <div className="flex h-full items-center justify-center text-xs text-zinc-400">
                        暂无网络流量记录
                      </div>
                    ) : (
                      <ResponsiveContainer width="100%" height="100%" minWidth={0}>
                        <LineChart
                          data={chartSeries}
                          margin={{ top: 6, right: 10, left: -10, bottom: 0 }}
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
                            tickFormatter={(v) => `${v}M`}
                            width={46}
                          />
                          <Tooltip
                            contentStyle={{
                              backgroundColor: isDark ? '#141418' : '#ffffff',
                              borderColor: isDark ? 'rgba(255,255,255,0.1)' : '#e4e4e7',
                              borderRadius: 12,
                              fontSize: 11.5,
                            }}
                          />
                          <Line
                            type="monotone"
                            dataKey="rxMBs"
                            name="下行 MB/s"
                            stroke="#10b981"
                            strokeWidth={1.8}
                            dot={false}
                            isAnimationActive={false}
                          />
                          <Line
                            type="monotone"
                            dataKey="txMBs"
                            name="上行 MB/s"
                            stroke="#3b82f6"
                            strokeWidth={1.8}
                            dot={false}
                            isAnimationActive={false}
                          />
                        </LineChart>
                      </ResponsiveContainer>
                    )}
                  </div>
                </SurfaceCard>
              </div>
            </div>
          </div>,
          document.body,
        )}
    </div>
  )
}
