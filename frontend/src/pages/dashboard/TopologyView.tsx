import { useEffect, useMemo, useState, type CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  BarChart3,
  Cpu,
  EyeOff,
  Globe2,
  HardDrive,
  LayoutGrid,
  List,
  Lock,
  Network,
  PanelTop,
  RefreshCw,
  Route,
  Server,
  X,
} from 'lucide-react'
import { api } from '../../api/client'
import { CountryBadge } from '../../components/CountryBadge'
import { RoutePathPills, TracerouteTable } from '../../components/RoutePathView'
import {
  SearchSuggestInput,
  type SearchSuggestionItem,
} from '../../components/SearchSuggestInput'
import { StabilitySparkline } from '../../components/StabilitySparkline'
import {
  WorldRouteMap,
  type MapServerRoute,
} from '../../components/WorldRouteMap'
import {
  Badge,
  Button,
  EmptyState,
  FieldSelect,
  SegmentedControl,
  SurfaceCard,
  cn,
} from '../../components/ui'
import type {
  AggregatedServerView,
  MonitorNode,
  ProbeMetricSummary,
  ServerDetailView,
  ThemeMode,
} from '../../types/api'
import {
  extractErrorMessage,
  formatBytes,
  formatBytesPerSec,
  formatMs,
  formatRelativeTime,
  formatScore,
  getLatencyColorClass,
  getLossColorClass,
  getScoreColorClass,
  getUsageBarClass,
  isPremiumCarrier,
} from '../../utils/format'
import {
  formatCountryPathZh,
  getCountryNameZh,
  inferCountryCode,
  isPrivateIPv4OrV6,
  normalizeCountryCode,
} from '../../utils/geoCoords'
import { usePrivacy } from '../../utils/privacy'

interface TopologyViewProps {
  servers: AggregatedServerView[]
  probes: MonitorNode[]
  activeProbeId: string
  theme: ThemeMode
  authenticated: boolean
  externalSelectServerId?: string | null
  onClearExternalSelect?: () => void
  onOpenAdminServers?: () => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type ViewMode = 'split' | 'map' | 'top10' | 'nomap'
type DisplayMode = 'list' | 'card'
type QuickFilter = 'all' | 'reachable' | 'premium' | 'detour'
type SortKey =
  | 'score'
  | 'country'
  | 'name'
  | 'tcp'
  | 'icmp'
  | 'http'
  | 'loss'

const TOPOLOGY_VIEW_STORAGE_KEY = 'owncore-ping-topology-view'
const TOPOLOGY_DISPLAY_STORAGE_KEY = 'owncore-ping-topology-display'

function formatSubRegion(city?: string, countryName?: string): string {
  const c = (city ?? '').trim()
  if (!c) return ''
  const cnName = (countryName ?? '').trim()
  if (cnName && (c === cnName || c === `中国${cnName}`)) return ''
  return c
}

const CARD_SORT_OPTIONS: Array<{ value: SortKey; label: string }> = [
  { value: 'score', label: '按评分' },
  { value: 'tcp', label: '按 TCP' },
  { value: 'icmp', label: '按 ICMP' },
  { value: 'loss', label: '按丢包' },
  { value: 'http', label: '按 HTTP' },
  { value: 'country', label: '按地区' },
  { value: 'name', label: '按名称' },
]

export function TopologyView({
  servers,
  probes,
  activeProbeId,
  theme,
  authenticated,
  externalSelectServerId,
  onClearExternalSelect,
  onOpenAdminServers,
  onNotify,
}: TopologyViewProps) {
  const { maskHost, maskAddress, maskIpPort, maskText, privacyMode } = usePrivacy()

  const [viewMode, setViewMode] = useState<ViewMode>(() => {
    if (typeof window === 'undefined') return 'split'
    const stored = window.localStorage.getItem(TOPOLOGY_VIEW_STORAGE_KEY)
    if (
      stored === 'split' ||
      stored === 'map' ||
      stored === 'top10' ||
      stored === 'nomap'
    ) {
      return stored
    }
    return 'split'
  })
  const [lastPanelMode, setLastPanelMode] = useState<'split' | 'top10'>('split')
  const [displayMode, setDisplayMode] = useState<DisplayMode>(() => {
    if (typeof window === 'undefined') return 'list'
    return window.localStorage.getItem(TOPOLOGY_DISPLAY_STORAGE_KEY) === 'card'
      ? 'card'
      : 'list'
  })
  const [mapFullscreen, setMapFullscreen] = useState(false)

  const handleChangeViewMode = (next: ViewMode) => {
    if (next === 'split' || next === 'top10') {
      setLastPanelMode(next)
    }
    setViewMode(next)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(TOPOLOGY_VIEW_STORAGE_KEY, next)
    }
  }

  const handleChangeDisplayMode = (next: DisplayMode) => {
    setDisplayMode(next)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(TOPOLOGY_DISPLAY_STORAGE_KEY, next)
    }
  }

  const [search, setSearch] = useState('')
  const [countryFilter, setCountryFilter] = useState('ALL')
  const [carrierFilter, setCarrierFilter] = useState('ALL')
  const [groupFilter, setGroupFilter] = useState('ALL')
  const [quickFilter, setQuickFilter] = useState<QuickFilter>('all')
  const [sortKey, setSortKey] = useState<SortKey>('score')
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('desc')

  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [detail, setDetail] = useState<ServerDetailView | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [drawerProbeId, setDrawerProbeId] = useState<string>('')
  const [tracing, setTracing] = useState(false)

  useEffect(() => {
    if (!drawerOpen && !mapFullscreen) return
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        if (mapFullscreen) {
          setMapFullscreen(false)
        } else if (drawerOpen) {
          setDrawerOpen(false)
          setSelectedId(null)
        }
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [drawerOpen, mapFullscreen])

  useEffect(() => {
    if (externalSelectServerId) {
      setSelectedId(externalSelectServerId)
      setDrawerOpen(true)
      onClearExternalSelect?.()
    }
  }, [externalSelectServerId, onClearExternalSelect])

  useEffect(() => {
    if (!drawerOpen || !selectedId) {
      setDetail(null)
      return
    }
    let cancelled = false
    setDetailLoading(true)
    api
      .getServerDetail(selectedId, '24h', activeProbeId)
      .then((res) => {
        if (cancelled) return
        setDetail(res)
        const preferred =
          activeProbeId !== 'all' &&
          res.perProbe.some((p) => p.probeNodeId === activeProbeId)
            ? activeProbeId
            : res.summary.bestProbeNodeId || res.perProbe[0]?.probeNodeId || ''
        setDrawerProbeId(preferred)
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载服务器路由明细失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setDetailLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [drawerOpen, selectedId, activeProbeId, privacyMode, onNotify])

  const normalizedRows = useMemo(() => {
    return servers.map((item) => {
      const resolvedIp = item.resolvedIp || ''
      const isPriv = isPrivateIPv4OrV6(resolvedIp)
      let cc = normalizeCountryCode(item.entryCountry)
      let inferred = false
      if (!cc && !isPriv) {
        const guessed = inferCountryCode(item.server.host, item.server.name)
        if (guessed) {
          cc = guessed
          inferred = true
        }
      }
      const countryName = cc
        ? getCountryNameZh(cc, item.entryCountryName)
        : isPriv
          ? '内网'
          : getCountryNameZh('', item.entryCountryName)

      const allCarriers = Array.from(
        new Set(
          [item.primaryCarrier, ...(item.carrierTags ?? [])].filter(
            (x): x is string => Boolean(x),
          ),
        ),
      )

      const effectivePath = (item.countryPath ?? [])
        .map((c) => normalizeCountryCode(c))
        .filter(Boolean)
      if (
        cc &&
        (effectivePath.length === 0 ||
          effectivePath[effectivePath.length - 1] !== cc)
      ) {
        effectivePath.push(cc)
      }

      const sparkPoints = (item.sparkline ?? []).map((ms) => ({
        avgMs: ms,
        reachable: ms > 0,
      }))
      const entryCity = formatSubRegion(item.entryCity, countryName)

      return {
        item,
        cc,
        countryName,
        entryCity,
        inferred,
        allCarriers,
        effectivePath,
        sparkPoints,
      }
    })
  }, [servers])

  const countrySelectOptions = useMemo(() => {
    const counts = new Map<string, number>()
    for (const r of normalizedRows) {
      const key = r.cc || (r.countryName === '内网' ? 'PRIVATE' : 'UNKNOWN')
      counts.set(key, (counts.get(key) ?? 0) + 1)
    }
    return [
      { value: 'ALL', label: '全部地区' },
      ...Array.from(counts.entries())
        .sort((a, b) => b[1] - a[1])
        .map(([cc, cnt]) => ({
          value: cc,
          label:
            cc === 'UNKNOWN'
              ? `未识别 (${cnt})`
              : cc === 'PRIVATE'
                ? `内网 (${cnt})`
                : `${getCountryNameZh(cc)} (${cnt})`,
        })),
    ]
  }, [normalizedRows])

  const carrierSelectOptions = useMemo(() => {
    const set = new Set<string>()
    for (const r of normalizedRows) {
      for (const c of r.allCarriers) set.add(c)
    }
    return [
      { value: 'ALL', label: '全部骨干' },
      ...Array.from(set)
        .sort()
        .map((c) => ({ value: c, label: c })),
    ]
  }, [normalizedRows])

  const groupSelectOptions = useMemo(() => {
    const set = new Set<string>()
    for (const r of normalizedRows) {
      if (r.item.server.groupName) set.add(r.item.server.groupName)
    }
    return [
      { value: 'ALL', label: '全部分组' },
      ...Array.from(set)
        .sort()
        .map((g) => ({ value: g, label: g })),
    ]
  }, [normalizedRows])

  const stats = useMemo(() => {
    const reachable = normalizedRows.filter((r) => r.item.reachable).length
    const detours = normalizedRows.filter((r) => r.item.isDetour).length
    const premium = normalizedRows.filter((r) =>
      r.allCarriers.some((c) => isPremiumCarrier(c)),
    ).length
    const regions = new Set(
      normalizedRows.map((r) => r.cc || r.countryName).filter(Boolean),
    ).size
    return { reachable, detours, premium, regions }
  }, [normalizedRows])

  const searchSuggestions = useMemo<SearchSuggestionItem[]>(() => {
    const items: SearchSuggestionItem[] = []
    const countryMap = new Map<string, { code: string; label: string; count: number }>()
    const cityMap = new Map<string, { code: string; count: number }>()
    const carrierMap = new Map<string, number>()
    const groupMap = new Map<string, number>()

    for (const r of normalizedRows) {
      if (r.countryName) {
        const key = r.cc || r.countryName
        const existing = countryMap.get(key)
        if (existing) {
          existing.count += 1
        } else {
          countryMap.set(key, { code: r.cc, label: r.countryName, count: 1 })
        }
      }
      if (r.entryCity) {
        const existing = cityMap.get(r.entryCity)
        if (existing) {
          existing.count += 1
        } else {
          cityMap.set(r.entryCity, { code: r.cc, count: 1 })
        }
      }
      for (const c of r.allCarriers) {
        carrierMap.set(c, (carrierMap.get(c) ?? 0) + 1)
      }
      const grp = (r.item.server.groupName ?? '').trim()
      if (grp) {
        groupMap.set(grp, (groupMap.get(grp) ?? 0) + 1)
      }
    }

    for (const entry of Array.from(countryMap.values()).sort(
      (a, b) => b.count - a.count || a.label.localeCompare(b.label, 'zh-Hans-CN'),
    )) {
      items.push({
        value: entry.label,
        label: entry.label,
        category: '国家地区',
        countryCode: entry.code || undefined,
        sublabel: `${entry.count} 台`,
      })
    }

    for (const [city, info] of Array.from(cityMap.entries()).sort(
      (a, b) => b[1].count - a[1].count || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )) {
      items.push({
        value: city,
        label: city,
        category: '城市区域',
        countryCode: info.code || undefined,
        sublabel: `${info.count} 台`,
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

    for (const [group, count] of Array.from(groupMap.entries()).sort(
      (a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )) {
      items.push({
        value: group,
        label: group,
        category: '分组',
        sublabel: `${count} 台`,
      })
    }

    for (const r of normalizedRows) {
      const safeName = maskText(r.item.server.name) || maskHost(r.item.server.host)
      const safeHost = maskHost(r.item.server.host)
      const latencyText =
        r.item.reachable && r.item.effectiveMs > 0
          ? formatMs(r.item.effectiveMs)
          : '离线'
      items.push({
        value: safeName,
        label: safeName,
        category: '服务器',
        countryCode: r.cc || undefined,
        statusDot: r.item.reachable ? 'emerald' : 'rose',
        sublabel: [safeHost, latencyText].filter(Boolean).join(' · '),
      })
    }

    return items
  }, [normalizedRows, maskHost, maskText])

  const filteredRows = useMemo(() => {
    const q = search.trim().toLowerCase()
    const list = normalizedRows.filter((r) => {
      if (countryFilter !== 'ALL') {
        const key = r.cc || (r.countryName === '内网' ? 'PRIVATE' : 'UNKNOWN')
        if (key !== countryFilter) return false
      }
      if (carrierFilter !== 'ALL' && !r.allCarriers.includes(carrierFilter)) {
        return false
      }
      if (
        groupFilter !== 'ALL' &&
        (r.item.server.groupName || '') !== groupFilter
      ) {
        return false
      }
      if (quickFilter === 'reachable' && !r.item.reachable) return false
      if (quickFilter === 'detour' && !r.item.isDetour) return false
      if (
        quickFilter === 'premium' &&
        !r.allCarriers.some((c) => isPremiumCarrier(c))
      ) {
        return false
      }
      if (!q) return true
      return (
        r.item.server.name.toLowerCase().includes(q) ||
        r.item.server.host.toLowerCase().includes(q) ||
        maskHost(r.item.server.host).toLowerCase().includes(q) ||
        (r.item.resolvedIp ?? '').toLowerCase().includes(q) ||
        r.countryName.toLowerCase().includes(q) ||
        r.entryCity.toLowerCase().includes(q) ||
        (r.item.entryCity ?? '').toLowerCase().includes(q) ||
        r.cc.toLowerCase().includes(q) ||
        (r.item.server.groupName ?? '').toLowerCase().includes(q) ||
        (r.item.entryOrg ?? '').toLowerCase().includes(q) ||
        r.allCarriers.some((c) => c.toLowerCase().includes(q))
      )
    })

    const dir = sortDir === 'asc' ? 1 : -1
    return [...list].sort((a, b) => {
      switch (sortKey) {
        case 'country':
          return a.countryName.localeCompare(b.countryName, 'zh-Hans-CN') * dir
        case 'name':
          return (
            a.item.server.name.localeCompare(b.item.server.name, 'zh-Hans-CN') *
            dir
          )
        case 'tcp':
          return (
            ((a.item.tcpAvgMs || 99999) - (b.item.tcpAvgMs || 99999)) * dir
          )
        case 'icmp':
          return (
            ((a.item.icmpAvgMs || 99999) - (b.item.icmpAvgMs || 99999)) * dir
          )
        case 'http':
          return ((a.item.httpMs || 99999) - (b.item.httpMs || 99999)) * dir
        case 'loss':
          return (a.item.effectiveLossPct - b.item.effectiveLossPct) * dir
        case 'score':
        default:
          if (a.item.stabilityScore !== b.item.stabilityScore) {
            return (a.item.stabilityScore - b.item.stabilityScore) * dir
          }
          return (
            ((a.item.effectiveMs || 99999) - (b.item.effectiveMs || 99999)) *
            (sortDir === 'desc' ? 1 : -1)
          )
      }
    })
  }, [
    normalizedRows,
    search,
    countryFilter,
    carrierFilter,
    groupFilter,
    quickFilter,
    sortKey,
    sortDir,
    maskHost,
  ])

  const activeProbeNode = useMemo(
    () =>
      activeProbeId !== 'all'
        ? probes.find((p) => p.id === activeProbeId) ?? null
        : null,
    [probes, activeProbeId],
  )

  const mapRoutes = useMemo<MapServerRoute[]>(() => {
    const probeById = new Map<string, MonitorNode>()
    for (const p of probes) {
      probeById.set(p.id, p)
    }

    return filteredRows.map((r) => {
      const primaryProbe =
        activeProbeNode ??
        (r.item.bestProbeNodeId ? probeById.get(r.item.bestProbeNodeId) : undefined) ??
        probes[0]

      const originCode =
        activeProbeNode?.regionCode ||
        r.item.bestOriginCountry ||
        primaryProbe?.regionCode ||
        primaryProbe?.publicIpGeo?.countryCode ||
        'CN'
      const originName = activeProbeNode?.name || r.item.bestProbeName || primaryProbe?.name
      const originRegionName =
        activeProbeNode?.regionName ||
        activeProbeNode?.publicIpGeo?.city ||
        r.item.bestOriginRegionName ||
        primaryProbe?.regionName ||
        primaryProbe?.publicIpGeo?.city
      const originLat =
        activeProbeNode?.latitude ||
        activeProbeNode?.publicIpGeo?.latitude ||
        r.item.bestOriginLat ||
        primaryProbe?.latitude ||
        primaryProbe?.publicIpGeo?.latitude
      const originLng =
        activeProbeNode?.longitude ||
        activeProbeNode?.publicIpGeo?.longitude ||
        r.item.bestOriginLng ||
        primaryProbe?.longitude ||
        primaryProbe?.publicIpGeo?.longitude

      const primaryPerProbe =
        activeProbeId !== 'all'
          ? r.item.perProbe?.find((p) => p.probeNodeId === activeProbeId)
          : r.item.perProbe?.find((p) => p.probeNodeId === r.item.bestProbeNodeId) ??
            r.item.perProbe?.find((p) => Boolean(p.latestTrace?.hops?.length))

      const extraOrigins =
        activeProbeId === 'all' && r.item.perProbe
          ? r.item.perProbe
              .filter((p) => (p.probeRegionCode || p.probeRegionName) && p.latestSample?.reachable)
              .map((p) => {
                const nodeRef = probeById.get(p.probeNodeId)
                return {
                  probeId: p.probeNodeId,
                  probeName: p.probeName,
                  originCode: p.probeRegionCode || nodeRef?.regionCode || 'CN',
                  originRegionName:
                    p.probeRegionName ||
                    nodeRef?.regionName ||
                    nodeRef?.publicIpGeo?.city,
                  originLat: p.originLatitude || nodeRef?.latitude || nodeRef?.publicIpGeo?.latitude,
                  originLng: p.originLongitude || nodeRef?.longitude || nodeRef?.publicIpGeo?.longitude,
                  countryPath: p.latestTrace?.countryPath,
                  hops: p.latestTrace?.hops,
                  latencyMs: p.latestSample?.effectiveMs ?? 0,
                  reachable: Boolean(p.latestSample?.reachable),
                  isDetour: p.latestTrace?.isDetour,
                }
              })
          : undefined

      return {
        key: r.item.server.id,
        name: r.item.server.name,
        host: r.item.server.host,
        resolvedIp: r.item.resolvedIp,
        countryCode: r.cc,
        countryName: r.countryName,
        entryCity: r.entryCity || undefined,
        inferredCountry: r.inferred,
        reachable: r.item.reachable,
        tested: Boolean(r.item.latestTestedUnix || r.item.effectiveMs > 0),
        latencyMs: r.item.effectiveMs,
        icmpMs: r.item.icmpAvgMs,
        packetLoss: r.item.effectiveLossPct,
        hopCount: r.item.hopCount,
        score: r.item.stabilityScore,
        rank: r.item.rank,
        primaryCarrier: r.item.primaryCarrier || r.allCarriers[0],
        carrierTags: r.allCarriers,
        isDetour: r.item.isDetour,
        detourReason: r.item.detourReason,
        countryPath: r.effectivePath,
        hops: primaryPerProbe?.latestTrace?.hops,
        originCode,
        originName,
        originRegionName,
        originLat,
        originLng,
        extraOrigins,
      }
    })
  }, [filteredRows, activeProbeNode, probes, activeProbeId])

  const top10Data = useMemo(() => {
    return normalizedRows
      .filter((r) => r.item.reachable && r.item.effectiveMs > 0)
      .sort((a, b) => a.item.effectiveMs - b.item.effectiveMs)
      .slice(0, 10)
      .map((r, idx) => ({
        key: r.item.server.id,
        order: idx + 1,
        name: r.item.server.name,
        host: r.item.server.host,
        hidden: Boolean(r.item.server.hidden),
        cc: r.cc,
        countryName: r.countryName,
        latencyMs: Number(r.item.effectiveMs.toFixed(1)),
        carrier: r.item.primaryCarrier || r.allCarriers[0] || '',
        score: r.item.stabilityScore,
        isDetour: r.item.isDetour,
      }))
  }, [normalizedRows])

  const maxTop10Ms = Math.max(50, ...top10Data.map((d) => d.latencyMs))

  const selectedRow = useMemo(
    () =>
      selectedId
        ? normalizedRows.find((r) => r.item.server.id === selectedId) ?? null
        : null,
    [normalizedRows, selectedId],
  )

  const selectedDrawerProbe: ProbeMetricSummary | null = useMemo(() => {
    const list = detail?.perProbe ?? selectedRow?.item.perProbe ?? []
    if (list.length === 0) return null
    return list.find((p) => p.probeNodeId === drawerProbeId) ?? list[0]
  }, [detail, selectedRow, drawerProbeId])

  const handleSort = (key: SortKey) => {
    if (sortKey === key) {
      setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))
    } else {
      setSortKey(key)
      setSortDir(key === 'score' ? 'desc' : 'asc')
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

  const handleTriggerTrace = async (serverId: string, probeId?: string) => {
    setTracing(true)
    try {
      const res = await api.triggerServerTrace(serverId, probeId)
      onNotify(
        'success',
        '已下发即时路由追踪指令',
        `已向 ${res.dispatched} 个探针节点发送追踪任务`,
      )
      window.setTimeout(() => {
        if (selectedId === serverId) {
          api
            .getServerDetail(serverId, '24h', activeProbeId)
            .then((d) => setDetail(d))
            .catch(() => {})
        }
      }, 1500)
    } catch (err) {
      onNotify('error', '触发即时路由追踪失败', extractErrorMessage(err))
    } finally {
      setTracing(false)
    }
  }

  const barColorClass = (ms: number, isDetour: boolean) => {
    if (isDetour) return 'bg-gradient-to-r from-amber-500 to-orange-500'
    if (ms <= 60) return 'bg-gradient-to-r from-emerald-500 to-teal-400'
    if (ms <= 130) return 'bg-gradient-to-r from-blue-500 to-sky-400'
    if (ms <= 220) return 'bg-gradient-to-r from-amber-500 to-yellow-400'
    return 'bg-gradient-to-r from-rose-500 to-pink-500'
  }

  if (servers.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center p-4">
        <EmptyState
          icon={<Server className="h-5 w-5" strokeWidth={1.65} />}
          title="尚未配置被监控服务器"
          description="请前往管理后台添加目标服务器（支持批量文本导入与绑定主机 Agent），系统将立即通过分布式探针启动 7×24 路由与延迟监测。"
          actions={
            onOpenAdminServers && (
              <Button variant="accent" size="sm" onClick={onOpenAdminServers}>
                <span>前往管理后台添加</span>
              </Button>
            )
          }
          className="w-full max-w-xl"
        />
      </div>
    )
  }

  const viewModeSwitcher = (
    <SegmentedControl<ViewMode>
      size="xs"
      value={viewMode}
      onChange={handleChangeViewMode}
      options={[
        {
          value: 'split',
          label: '分屏',
          icon: <PanelTop className="h-3 w-3" />,
          hint: '地图与节点分屏展示',
        },
        {
          value: 'map',
          label: '大图',
          icon: <Globe2 className="h-3 w-3" />,
          hint: '全高路由地图与侧栏列表',
        },
        {
          value: 'top10',
          label: 'Top 10',
          icon: <BarChart3 className="h-3 w-3" />,
          hint: '最快延迟排行与节点视图',
        },
        {
          value: 'nomap',
          label: '无地图',
          icon: <EyeOff className="h-3 w-3" />,
          hint: '隐藏地图，全高浏览节点',
        },
      ]}
    />
  )

  const displayModeSwitcher = (
    <SegmentedControl<DisplayMode>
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
  )

  return (
    <div className="page-enter relative flex h-full min-h-0 flex-col gap-2.5 overflow-hidden">
      {viewMode === 'map' ? (
        /* Full-Height Big Map Workspace */
        <div className="grid min-h-0 flex-1 grid-cols-1 gap-2.5 lg:grid-cols-12">
          <div className="min-h-[360px] lg:col-span-9">
            <WorldRouteMap
              routes={mapRoutes}
              probes={probes}
              activeProbeId={activeProbeId}
              selectedKey={selectedId}
              hoveredKey={hoveredId}
              onHoverServer={setHoveredId}
              onSelectServer={(k) => {
                setSelectedId(k)
                if (!k) setDrawerOpen(false)
              }}
              onSelectCountry={(cc) =>
                setCountryFilter((cur) => (cur === cc ? 'ALL' : cc))
              }
              theme={theme}
              headerLeft={viewModeSwitcher}
            />
          </div>

          <SurfaceCard
            padding="none"
            className="flex min-h-0 flex-col overflow-hidden lg:col-span-3"
          >
            <div className="flex shrink-0 items-center justify-between border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3 py-2 dark:border-white/[0.07] dark:bg-[#141418]">
              <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                服务器拓扑 ({filteredRows.length})
              </span>
              {selectedId && (
                <button
                  type="button"
                  onClick={() => setSelectedId(null)}
                  className="cursor-pointer text-[11px] font-medium text-blue-600 hover:underline dark:text-blue-400"
                >
                  全部
                </button>
              )}
            </div>

            <div
              onMouseLeave={() => setHoveredId(null)}
              className="min-h-0 flex-1 divide-y divide-zinc-100 overflow-y-auto dark:divide-white/[0.05]"
            >
              {filteredRows.map((row) => {
                const active = selectedId === row.item.server.id
                const isHovered = hoveredId === row.item.server.id
                const pathLabel = formatCountryPathZh(row.effectivePath)
                return (
                  <div
                    key={row.item.server.id}
                    role="button"
                    tabIndex={0}
                    onMouseEnter={() => setHoveredId(row.item.server.id)}
                    onMouseLeave={() =>
                      setHoveredId((cur) =>
                        cur === row.item.server.id ? null : cur,
                      )
                    }
                    onClick={() => {
                      setSelectedId(row.item.server.id)
                      setDrawerOpen(true)
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        setSelectedId(row.item.server.id)
                        setDrawerOpen(true)
                      }
                    }}
                    className={cn(
                      'flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors hover:bg-zinc-50 dark:hover:bg-white/[0.03]',
                      active
                        ? 'bg-blue-500/[0.09] ring-1 ring-inset ring-blue-500/30 dark:bg-blue-500/[0.12]'
                        : isHovered
                          ? 'bg-blue-500/[0.05] dark:bg-blue-500/[0.08]'
                          : '',
                    )}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <span
                          className={cn(
                            'h-1.5 w-1.5 shrink-0 rounded-full',
                            row.item.reachable ? 'bg-emerald-500' : 'bg-rose-500',
                          )}
                        />
                        <span className="truncate font-medium text-zinc-900 dark:text-zinc-100">
                          {row.item.server.name}
                        </span>
                        {authenticated && row.item.server.hidden && (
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
                      <div className="mt-0.5 flex items-center gap-1.5 text-[10.5px] text-zinc-400 dark:text-zinc-500">
                        <CountryBadge
                          code={row.cc}
                          fallbackName={row.countryName}
                          inferred={row.inferred}
                          labelMode="zh"
                          size="xs"
                        />
                        {row.entryCity && (
                          <span
                            title={row.entryCity}
                            className="shrink-0 text-zinc-600 dark:text-zinc-300"
                          >
                            {row.entryCity}
                          </span>
                        )}
                        {pathLabel && (
                          <span className="truncate">{pathLabel}</span>
                        )}
                      </div>
                    </div>
                    <div className="num-tabular shrink-0 text-right">
                      <div
                        className={cn(
                          'text-[11.5px] font-semibold',
                          getLatencyColorClass(row.item.effectiveMs),
                        )}
                      >
                        {formatMs(row.item.effectiveMs)}
                      </div>
                      <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                        {row.item.hopCount ? `${row.item.hopCount} 跳` : '待追踪'}
                      </div>
                    </div>
                  </div>
                )
              })}
            </div>
          </SurfaceCard>
        </div>
      ) : (
        /* Split / Top 10 / No-Map Mode */
        <>
          {viewMode !== 'nomap' && (
            <div className="min-h-[300px] flex-[1.12] basis-0 overflow-hidden">
              {viewMode === 'split' ? (
                <WorldRouteMap
                  routes={mapRoutes}
                  probes={probes}
                  activeProbeId={activeProbeId}
                  selectedKey={selectedId}
                  hoveredKey={hoveredId}
                  onHoverServer={setHoveredId}
                  onSelectServer={(k) => {
                    setSelectedId(k)
                    if (k) setDrawerOpen(true)
                    else setDrawerOpen(false)
                  }}
                  onSelectCountry={(cc) =>
                    setCountryFilter((cur) => (cur === cc ? 'ALL' : cc))
                  }
                  theme={theme}
                  onToggleFullscreen={() => setMapFullscreen(true)}
                  headerLeft={viewModeSwitcher}
                />
              ) : (
                <SurfaceCard
                  padding="none"
                  className="flex h-full w-full flex-col overflow-hidden"
                >
                  <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3 py-1.5 dark:border-white/[0.07] dark:bg-[#141418]">
                    <div className="flex items-center gap-2.5">
                      {viewModeSwitcher}
                      <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                        最快延迟排行 Top {top10Data.length || 10}
                      </span>
                      <span className="hidden text-[11px] text-zinc-400 sm:inline dark:text-zinc-500">
                        点击任意条目查看多探针对比与逐跳路由明细
                      </span>
                    </div>
                    <div className="flex items-center gap-3 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-emerald-500" />
                        ≤60ms
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-blue-500" />
                        ≤130ms
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="h-2 w-2 rounded-full bg-amber-500" />
                        偏高 / 绕路
                      </span>
                    </div>
                  </div>
                  <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
                    {top10Data.length === 0 ? (
                      <div className="flex h-full flex-col items-center justify-center text-center">
                        <BarChart3 className="h-6 w-6 text-zinc-300 dark:text-zinc-700" />
                        <p className="mt-2 text-xs font-medium text-zinc-600 dark:text-zinc-300">
                          暂无可达延迟排行数据
                        </p>
                      </div>
                    ) : (
                      <div className="flex h-full flex-col justify-between gap-1.5">
                        {top10Data.map((d) => {
                          const pct = Math.max(
                            4,
                            Math.min(100, (d.latencyMs / maxTop10Ms) * 100),
                          )
                          return (
                            <div
                              key={d.key}
                              role="button"
                              tabIndex={0}
                              onClick={() => {
                                setSelectedId(d.key)
                                setDrawerOpen(true)
                              }}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter' || e.key === ' ') {
                                  e.preventDefault()
                                  setSelectedId(d.key)
                                  setDrawerOpen(true)
                                }
                              }}
                              className="group flex w-full cursor-pointer items-center gap-3 rounded-lg px-2 py-1 text-left transition-colors hover:bg-zinc-100/80 dark:hover:bg-white/[0.04]"
                            >
                              <div className="flex w-64 shrink-0 items-center gap-2">
                                <span
                                  className={cn(
                                    'num-tabular inline-flex h-5 w-6 shrink-0 items-center justify-center rounded-md text-[10px] font-bold',
                                    d.order <= 3
                                      ? 'border border-amber-500/25 bg-amber-500/12 text-amber-700 dark:text-amber-300'
                                      : 'bg-zinc-100 text-zinc-500 dark:bg-white/[0.06] dark:text-zinc-400',
                                  )}
                                >
                                  #{d.order}
                                </span>
                                <CountryBadge
                                  code={d.cc}
                                  fallbackName={d.countryName}
                                  labelMode="zh"
                                  size="xs"
                                />
                                <span className="truncate text-[12px] font-medium text-zinc-800 group-hover:text-blue-600 dark:text-zinc-100 dark:group-hover:text-blue-400">
                                  {d.name || maskHost(d.host)}
                                </span>
                                {authenticated && d.hidden && (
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
                              <div className="relative h-3.5 flex-1 overflow-hidden rounded-md bg-zinc-100 dark:bg-white/[0.06]">
                                <div
                                  style={{ width: `${pct}%` }}
                                  className={`h-full rounded-md transition-all duration-500 ease-out ${barColorClass(
                                    d.latencyMs,
                                    d.isDetour,
                                  )}`}
                                />
                              </div>
                              <div className="num-tabular flex w-56 shrink-0 items-center justify-end gap-2.5 text-[11px]">
                                <span
                                  className={cn(
                                    'w-16 text-right font-semibold',
                                    getLatencyColorClass(d.latencyMs),
                                  )}
                                >
                                  {d.latencyMs.toFixed(1)} ms
                                </span>
                                <span className="w-16 truncate text-right text-[10.5px] text-zinc-500 dark:text-zinc-400">
                                  {d.carrier || '直连'}
                                </span>
                                <span
                                  className={cn(
                                    'w-10 text-right font-semibold',
                                    getScoreColorClass(d.score),
                                  )}
                                >
                                  {formatScore(d.score)}
                                </span>
                              </div>
                            </div>
                          )
                        })}
                      </div>
                    )}
                  </div>
                </SurfaceCard>
              )}
            </div>
          )}

          {/* Server List / Card Panel */}
          <SurfaceCard
            padding="none"
            className="flex min-h-[210px] flex-1 basis-0 flex-col overflow-hidden"
          >
            {/* No-Map Mode Top Bar (keeps ViewMode switcher pinned at top-left) */}
            {viewMode === 'nomap' && (
              <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3 py-1.5 dark:border-white/[0.07] dark:bg-[#141418]">
                <div className="flex flex-wrap items-center gap-2.5">
                  {viewModeSwitcher}
                  <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                    节点监测总览
                  </span>
                  <span className="num-tabular hidden text-[11px] text-zinc-400 sm:inline dark:text-zinc-500">
                    {stats.reachable}/{normalizedRows.length} 可达 · {stats.regions} 地区
                    {activeProbeNode ? ` · 视角：${activeProbeNode.name}` : ' · 多源汇聚'}
                  </span>
                </div>
                <Button
                  variant="secondary"
                  size="xs"
                  onClick={() => handleChangeViewMode(lastPanelMode)}
                >
                  <Globe2 className="h-3 w-3" />
                  <span>显示地图</span>
                </Button>
              </div>
            )}

            {/* Compact Filter Bar */}
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 px-3 py-2 dark:border-white/[0.07]">
              <div className="flex flex-wrap items-center gap-2">
                <SearchSuggestInput
                  size="sm"
                  value={search}
                  onChange={setSearch}
                  suggestions={searchSuggestions}
                  storageKey="owncore-search-topology"
                  placeholder="搜索名称、主机、IP、地区、线路..."
                  ariaLabel="搜索路由拓扑服务器"
                  className="w-44 2xl:w-52"
                />
                <FieldSelect
                  size="sm"
                  value={countryFilter}
                  onChange={setCountryFilter}
                  options={countrySelectOptions}
                  className="w-28"
                />
                <FieldSelect
                  size="sm"
                  value={carrierFilter}
                  onChange={setCarrierFilter}
                  options={carrierSelectOptions}
                  className="w-28"
                />
                {groupSelectOptions.length > 1 && (
                  <FieldSelect
                    size="sm"
                    value={groupFilter}
                    onChange={setGroupFilter}
                    options={groupSelectOptions}
                    className="w-28"
                  />
                )}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <SegmentedControl<QuickFilter>
                  size="xs"
                  value={quickFilter}
                  onChange={setQuickFilter}
                  options={[
                    { value: 'all', label: '全部' },
                    { value: 'reachable', label: '仅可达', badge: stats.reachable },
                    { value: 'premium', label: '优质骨干', badge: stats.premium || undefined },
                    { value: 'detour', label: '绕路', badge: stats.detours || undefined },
                  ]}
                />
                {displayMode === 'card' && (
                  <div className="flex items-center gap-1">
                    <FieldSelect
                      size="sm"
                      value={sortKey}
                      onChange={(val) => {
                        const nextKey = val as SortKey
                        setSortKey(nextKey)
                        setSortDir(nextKey === 'score' ? 'desc' : 'asc')
                      }}
                      options={CARD_SORT_OPTIONS}
                      className="w-[100px]"
                    />
                    <Button
                      variant="secondary"
                      size="xs"
                      onClick={() =>
                        setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))
                      }
                      title={sortDir === 'asc' ? '当前升序，点击切换降序' : '当前降序，点击切换升序'}
                      className="h-8 w-8 px-0 text-zinc-500 dark:text-zinc-400"
                    >
                      {sortDir === 'asc' ? (
                        <ArrowUp className="h-3.5 w-3.5" />
                      ) : (
                        <ArrowDown className="h-3.5 w-3.5" />
                      )}
                    </Button>
                  </div>
                )}
                {displayModeSwitcher}
                <span className="num-tabular text-[11px] text-zinc-400 dark:text-zinc-500">
                  {filteredRows.length}/{normalizedRows.length}
                </span>
                {viewMode !== 'nomap' && (
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => handleChangeViewMode('nomap')}
                    title="不显示地图，全高浏览节点"
                    className="h-7 px-2 text-zinc-500 dark:text-zinc-400"
                  >
                    <EyeOff className="h-3.5 w-3.5" />
                    <span className="hidden xl:inline">隐藏地图</span>
                  </Button>
                )}
              </div>
            </div>

            {/* Table OR Card Grid Body */}
            {displayMode === 'list' ? (
              <div className="min-h-0 flex-1 overflow-auto">
                <table className="w-full min-w-[1080px] border-collapse text-left text-xs">
                  <thead className="sticky top-0 z-10 bg-[#F4F4F6]/95 backdrop-blur-sm dark:bg-[#141418]/95">
                    <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                      <th className="w-[88px] whitespace-nowrap px-3 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('score')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>排名 / 评分</span>
                          <SortIcon col="score" />
                        </button>
                      </th>
                      <th className="w-[158px] whitespace-nowrap px-2 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('country')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>地区 / ASN</span>
                          <SortIcon col="country" />
                        </button>
                      </th>
                      <th className="w-[210px] px-2 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('name')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>服务器名称 / 主机 IP</span>
                          <SortIcon col="name" />
                        </button>
                      </th>
                      <th className="w-[104px] whitespace-nowrap px-2 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('tcp')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>TCPing / 抖动</span>
                          <SortIcon col="tcp" />
                        </button>
                      </th>
                      <th className="w-[116px] whitespace-nowrap px-2 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('icmp')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>ICMP / 丢包 / 跳数</span>
                          <SortIcon col="icmp" />
                        </button>
                      </th>
                      <th className="w-[82px] whitespace-nowrap px-2 py-2">
                        <button
                          type="button"
                          onClick={() => handleSort('http')}
                          className="inline-flex cursor-pointer items-center gap-1 hover:text-zinc-900 dark:hover:text-zinc-100"
                        >
                          <span>HTTP</span>
                          <SortIcon col="http" />
                        </button>
                      </th>
                      <th className="min-w-[190px] px-2.5 py-2">
                        途经国家路径与骨干线路
                      </th>
                      <th className="w-[96px] whitespace-nowrap px-2.5 py-2 text-right">
                        近期趋势
                      </th>
                    </tr>
                  </thead>
                  <tbody
                    onMouseLeave={() => setHoveredId(null)}
                    className="divide-y divide-zinc-100 dark:divide-white/[0.05]"
                  >
                    {filteredRows.map((row) => {
                      const s = row.item
                      const selected = selectedId === s.server.id
                      const isHovered = hoveredId === s.server.id
                      return (
                        <tr
                          key={s.server.id}
                          onMouseEnter={() => setHoveredId(s.server.id)}
                          onMouseLeave={() =>
                            setHoveredId((cur) =>
                              cur === s.server.id ? null : cur,
                            )
                          }
                          onClick={() => {
                            setSelectedId(s.server.id)
                            setDrawerOpen(true)
                          }}
                          className={cn(
                            'group cursor-pointer transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]',
                            selected
                              ? 'bg-blue-500/[0.07] ring-1 ring-inset ring-blue-500/25 dark:bg-blue-500/[0.11]'
                              : isHovered
                                ? 'bg-blue-500/[0.05] shadow-[inset_2px_0_0_#3b82f6] dark:bg-blue-500/[0.08]'
                                : '',
                          )}
                        >
                          <td className="num-tabular px-3 py-1.5">
                            <div className="flex items-center gap-1.5">
                              <span
                                className={cn(
                                  'inline-flex h-5 min-w-6 items-center justify-center rounded-md px-1 text-[10.5px] font-bold',
                                  s.rank > 0 && s.rank <= 3
                                    ? 'border border-amber-500/25 bg-amber-500/12 text-amber-700 dark:text-amber-300'
                                    : 'bg-zinc-100 text-zinc-600 dark:bg-white/[0.06] dark:text-zinc-300',
                                )}
                              >
                                {s.rank > 0 ? `#${s.rank}` : '—'}
                              </span>
                              <span
                                className={cn(
                                  'font-semibold',
                                  getScoreColorClass(s.stabilityScore),
                                )}
                              >
                                {formatScore(s.stabilityScore)}
                              </span>
                            </div>
                          </td>

                          <td className="px-2 py-1.5">
                            <div className="min-w-0">
                              <div className="flex items-center gap-1.5">
                                <CountryBadge
                                  code={row.cc}
                                  labelMode="zh"
                                  fallbackName={row.countryName}
                                  inferred={row.inferred}
                                  size="xs"
                                />
                                {row.entryCity && (
                                  <span
                                    title={row.entryCity}
                                    className="max-w-[104px] truncate text-[11px] font-medium text-zinc-700 dark:text-zinc-300"
                                  >
                                    {row.entryCity}
                                  </span>
                                )}
                              </div>
                              {s.entryAsn ? (
                                <div className="num-tabular mt-0.5 truncate pl-0.5 font-mono-code text-[10px] text-zinc-400 dark:text-zinc-500">
                                  AS{s.entryAsn}
                                </div>
                              ) : null}
                            </div>
                          </td>

                          <td className="px-2 py-1.5">
                            <div className="flex items-center gap-1.5">
                              <span
                                className={cn(
                                  'h-2 w-2 shrink-0 rounded-full',
                                  s.reachable ? 'bg-emerald-500' : 'bg-rose-500',
                                )}
                                title={s.reachable ? '在线可达' : '离线不可达'}
                              />
                              <span className="max-w-[165px] truncate text-[12px] font-semibold text-zinc-900 dark:text-zinc-100">
                                {s.server.name}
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
                              {s.boundAgent && (
                                <span
                                  title={`已绑定主机 Agent：${s.boundAgent.name}`}
                                  className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded border border-blue-500/25 bg-blue-500/10 text-blue-600 dark:text-blue-400"
                                >
                                  <Cpu className="h-2.5 w-2.5" />
                                </span>
                              )}
                            </div>
                            <div className="mt-0.5 truncate pl-3.5 font-mono-code text-[10px] text-zinc-400 dark:text-zinc-500">
                              {s.resolvedIp
                                ? `${maskHost(s.server.host)} · ${maskIpPort(s.resolvedIp, s.server.tcpPort)}`
                                : maskAddress(s.server.host, s.server.tcpPort)}
                            </div>
                          </td>

                          <td className="num-tabular px-2 py-1.5">
                            <div className="flex items-baseline gap-1">
                              <span
                                className={cn(
                                  'font-semibold',
                                  getLatencyColorClass(s.tcpAvgMs || s.effectiveMs),
                                )}
                              >
                                {formatMs(s.tcpAvgMs || s.effectiveMs)}
                              </span>
                              {s.tcpJitterMs > 0 && (
                                <span className="text-[10px] text-zinc-400 dark:text-zinc-500">
                                  ±{s.tcpJitterMs.toFixed(1)}
                                </span>
                              )}
                            </div>
                            <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                              可用 {s.uptimePct24h.toFixed(1)}%
                            </div>
                          </td>

                          <td className="num-tabular px-2 py-1.5">
                            <div className="flex items-center gap-1.5">
                              <span
                                className={cn(
                                  'font-medium',
                                  getLatencyColorClass(s.icmpAvgMs),
                                )}
                              >
                                {formatMs(s.icmpAvgMs)}
                              </span>
                              <span
                                className={cn(
                                  'text-[10px] font-medium',
                                  getLossColorClass(s.effectiveLossPct),
                                )}
                              >
                                丢{s.effectiveLossPct.toFixed(1)}%
                              </span>
                            </div>
                            <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                              {s.hopCount > 0 ? `${s.hopCount} 跳` : '未追踪'}
                              {s.totalProbes > 1 && activeProbeId === 'all'
                                ? ` · ${s.onlineProbes}/${s.totalProbes}探针`
                                : ''}
                            </div>
                          </td>

                          <td className="num-tabular px-2 py-1.5">
                            {s.httpStatus ? (
                              <div>
                                <Badge
                                  tone={
                                    s.httpStatus >= 200 && s.httpStatus < 400
                                      ? 'emerald'
                                      : 'rose'
                                  }
                                  size="xs"
                                >
                                  {s.httpStatus}
                                </Badge>
                                <div className="mt-0.5 text-[10px] text-zinc-400 dark:text-zinc-500">
                                  {formatMs(s.httpMs)}
                                </div>
                              </div>
                            ) : (
                              <span className="text-zinc-400 dark:text-zinc-600">—</span>
                            )}
                          </td>

                          <td className="px-2.5 py-1.5">
                            {row.effectivePath.length > 0 || row.allCarriers.length > 0 ? (
                              <RoutePathPills
                                countryPath={row.effectivePath}
                                carrierTags={s.carrierTags}
                                primaryCarrier={s.primaryCarrier}
                                isDetour={s.isDetour}
                                detourReason={s.detourReason}
                                compact
                              />
                            ) : (
                              <span className="inline-flex items-center gap-1 text-[11px] text-zinc-400 dark:text-zinc-500">
                                <Route className="h-3 w-3" />
                                <span>等待追踪</span>
                              </span>
                            )}
                          </td>

                          <td className="px-2.5 py-1.5">
                            <div className="flex justify-end">
                              <StabilitySparkline
                                points={row.sparkPoints}
                                grade={s.stabilityGrade}
                                width={82}
                                height={22}
                              />
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>

                {filteredRows.length === 0 && (
                  <div className="py-10 text-center text-xs text-zinc-400 dark:text-zinc-500">
                    当前筛选条件下没有匹配的服务器
                  </div>
                )}
              </div>
            ) : (
              <div
                onMouseLeave={() => setHoveredId(null)}
                className="min-h-0 flex-1 overflow-y-auto bg-[#FBFBFD]/70 p-3 dark:bg-[#0C0C0F]/60"
              >
                {filteredRows.length === 0 ? (
                  <div className="flex h-full min-h-[140px] items-center justify-center text-xs text-zinc-400 dark:text-zinc-500">
                    当前筛选条件下没有匹配的服务器
                  </div>
                ) : (
                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
                    {filteredRows.map((row, idx) => {
                      const s = row.item
                      const selected = selectedId === s.server.id
                      const isHovered = hoveredId === s.server.id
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
                          onMouseEnter={() => setHoveredId(s.server.id)}
                          onMouseLeave={() =>
                            setHoveredId((cur) =>
                              cur === s.server.id ? null : cur,
                            )
                          }
                          onClick={() => {
                            setSelectedId(s.server.id)
                            setDrawerOpen(true)
                          }}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault()
                              setSelectedId(s.server.id)
                              setDrawerOpen(true)
                            }
                          }}
                          className={cn(
                            'stagger-item card-interactive flex cursor-pointer flex-col gap-2.5 rounded-xl border p-3 text-left shadow-[0_1px_2px_rgba(15,23,42,0.04)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500/35 dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]',
                            selected
                              ? 'border-blue-500/50 bg-blue-500/[0.05] ring-1 ring-blue-500/25 dark:border-blue-500/45 dark:bg-blue-500/[0.09]'
                              : isHovered
                                ? 'border-blue-400/50 bg-blue-500/[0.03] dark:border-blue-400/40 dark:bg-[#16161C]'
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
                                  title={s.reachable ? '在线可达' : '离线不可达'}
                                />
                                <h3 className="truncate text-[13px] font-semibold text-zinc-950 dark:text-zinc-50">
                                  {s.server.name}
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
                                {s.boundAgent && (
                                  <span
                                    title={`已绑定主机 Agent：${s.boundAgent.name}`}
                                    className="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded border border-blue-500/25 bg-blue-500/10 text-blue-600 dark:text-blue-400"
                                  >
                                    <Cpu className="h-2.5 w-2.5" />
                                  </span>
                                )}
                                {s.server.groupName && (
                                  <Badge tone="neutral" size="xs" className="hidden sm:inline-flex">
                                    {s.server.groupName}
                                  </Badge>
                                )}
                              </div>

                              <div className="mt-1 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10.5px] text-zinc-400 dark:text-zinc-500">
                                <CountryBadge
                                  code={row.cc}
                                  labelMode="zh"
                                  fallbackName={row.countryName}
                                  inferred={row.inferred}
                                  size="xs"
                                />
                                {row.entryCity && (
                                  <span
                                    title={row.entryCity}
                                    className="max-w-[120px] truncate font-medium text-zinc-600 dark:text-zinc-300"
                                  >
                                    {row.entryCity}
                                  </span>
                                )}
                                {s.entryAsn ? (
                                  <span className="num-tabular shrink-0 font-mono-code text-[10px]">
                                    AS{s.entryAsn}
                                  </span>
                                ) : null}
                                <span className="min-w-0 truncate font-mono-code text-[10px]">
                                  {s.resolvedIp
                                    ? `${maskHost(s.server.host)} · ${maskIpPort(s.resolvedIp, s.server.tcpPort)}`
                                    : maskAddress(s.server.host, s.server.tcpPort)}
                                </span>
                              </div>
                            </div>

                            <div className="num-tabular flex shrink-0 items-center gap-1.5">
                              <span
                                className={cn(
                                  'inline-flex h-5 min-w-6 items-center justify-center rounded-md px-1 text-[10.5px] font-bold',
                                  s.rank > 0 && s.rank <= 3
                                    ? 'border border-amber-500/25 bg-amber-500/12 text-amber-700 dark:text-amber-300'
                                    : 'bg-zinc-100 text-zinc-600 dark:bg-white/[0.06] dark:text-zinc-300',
                                )}
                              >
                                {s.rank > 0 ? `#${s.rank}` : '—'}
                              </span>
                              <span
                                className={cn(
                                  'font-mono-code text-[13px] font-semibold',
                                  getScoreColorClass(s.stabilityScore),
                                )}
                              >
                                {formatScore(s.stabilityScore)}
                              </span>
                            </div>
                          </div>

                          {/* Metrics Inset Grid */}
                          <div className="num-tabular grid grid-cols-3 gap-2 rounded-lg border border-zinc-200/75 bg-[#F4F4F6]/70 px-2.5 py-2 dark:border-white/[0.06] dark:bg-[#18181C]/85">
                            <div className="min-w-0">
                              <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                                TCPing
                              </div>
                              <div className="mt-0.5 flex items-baseline gap-1">
                                <span
                                  className={cn(
                                    'truncate font-mono-code text-[12px] font-semibold',
                                    getLatencyColorClass(s.tcpAvgMs || s.effectiveMs),
                                  )}
                                >
                                  {formatMs(s.tcpAvgMs || s.effectiveMs)}
                                </span>
                                {s.tcpJitterMs > 0 && (
                                  <span className="shrink-0 text-[9.5px] text-zinc-400 dark:text-zinc-500">
                                    ±{s.tcpJitterMs.toFixed(1)}
                                  </span>
                                )}
                              </div>
                              <div className="mt-0.5 truncate text-[10px] text-zinc-400 dark:text-zinc-500">
                                可用 {s.uptimePct24h.toFixed(1)}%
                              </div>
                            </div>

                            <div className="min-w-0">
                              <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                                ICMP / 丢包
                              </div>
                              <div className="mt-0.5 flex items-baseline gap-1">
                                <span
                                  className={cn(
                                    'truncate font-mono-code text-[12px] font-medium',
                                    getLatencyColorClass(s.icmpAvgMs),
                                  )}
                                >
                                  {formatMs(s.icmpAvgMs)}
                                </span>
                                <span
                                  className={cn(
                                    'shrink-0 text-[10px] font-medium',
                                    getLossColorClass(s.effectiveLossPct),
                                  )}
                                >
                                  {s.effectiveLossPct.toFixed(1)}%
                                </span>
                              </div>
                              <div className="mt-0.5 truncate text-[10px] text-zinc-400 dark:text-zinc-500">
                                {s.hopCount > 0 ? `${s.hopCount} 跳` : '未追踪'}
                                {s.totalProbes > 1 && activeProbeId === 'all'
                                  ? ` · ${s.onlineProbes}/${s.totalProbes}探针`
                                  : ''}
                              </div>
                            </div>

                            <div className="min-w-0 text-right">
                              <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                                HTTP
                              </div>
                              <div className="mt-0.5 flex justify-end">
                                {s.httpStatus ? (
                                  <Badge
                                    tone={
                                      s.httpStatus >= 200 && s.httpStatus < 400
                                        ? 'emerald'
                                        : 'rose'
                                    }
                                    size="xs"
                                  >
                                    {s.httpStatus}
                                  </Badge>
                                ) : (
                                  <span className="font-mono-code text-[12px] text-zinc-400 dark:text-zinc-600">
                                    —
                                  </span>
                                )}
                              </div>
                              <div className="mt-0.5 truncate text-[10px] text-zinc-400 dark:text-zinc-500">
                                {s.httpStatus
                                  ? formatMs(s.httpMs)
                                  : s.reachable
                                    ? '在线可达'
                                    : '离线超时'}
                              </div>
                            </div>
                          </div>

                          {/* Card Footer: 2-Line Route Pills + Sparkline */}
                          <div className="mt-auto border-t border-zinc-200/70 pt-2 dark:border-white/[0.06]">
                            {row.effectivePath.length > 0 ||
                            row.allCarriers.length > 0 ||
                            s.isDetour ? (
                              <RoutePathPills
                                countryPath={row.effectivePath}
                                carrierTags={s.carrierTags}
                                primaryCarrier={s.primaryCarrier}
                                isDetour={s.isDetour}
                                detourReason={s.detourReason}
                                compact
                                rightSlot={
                                  <StabilitySparkline
                                    points={row.sparkPoints}
                                    grade={s.stabilityGrade}
                                    width={76}
                                    height={20}
                                  />
                                }
                              />
                            ) : (
                              <div className="flex h-[20px] items-center justify-between gap-2">
                                <span className="inline-flex items-center gap-1 text-[11px] text-zinc-400 dark:text-zinc-500">
                                  <Route className="h-3 w-3" />
                                  <span>等待追踪</span>
                                </span>
                                <StabilitySparkline
                                  points={row.sparkPoints}
                                  grade={s.stabilityGrade}
                                  width={76}
                                  height={20}
                                />
                              </div>
                            )}
                          </div>
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>
            )}
          </SurfaceCard>
        </>
      )}

      {/* Right Slide-Over Server Detail Drawer */}
      {drawerOpen &&
        selectedRow &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            className="backdrop-enter fixed inset-0 z-40 flex justify-end bg-black/45 backdrop-blur-[2px]"
            onClick={() => {
              setDrawerOpen(false)
              setSelectedId(null)
            }}
          >
          <div
            className="drawer-enter flex h-full w-full max-w-[820px] flex-col border-l border-zinc-200/90 bg-white shadow-2xl dark:border-white/[0.08] dark:bg-[#111114]"
            onClick={(e) => e.stopPropagation()}
          >
            {/* Drawer Header */}
            <div className="flex shrink-0 items-center justify-between gap-3 border-b border-zinc-200/80 px-4 py-3 dark:border-white/[0.07]">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span
                    className={cn(
                      'h-2 w-2 shrink-0 rounded-full',
                      selectedRow.item.reachable ? 'bg-emerald-500' : 'bg-rose-500',
                    )}
                  />
                  <span className="truncate text-[14.5px] font-semibold text-zinc-950 dark:text-zinc-50">
                    {selectedRow.item.server.name}
                  </span>
                  {authenticated && selectedRow.item.server.hidden && (
                    <Badge
                      tone="violet"
                      size="xs"
                      title="仅管理员登录后可见，未登录访客不可见"
                    >
                      <Lock className="h-2.5 w-2.5" />
                      <span>私密</span>
                    </Badge>
                  )}
                  <CountryBadge
                    code={selectedRow.cc}
                    labelMode="zh"
                    fallbackName={selectedRow.countryName}
                    size="xs"
                  />
                  {selectedRow.entryCity && (
                    <span className="text-[12px] font-medium text-zinc-600 dark:text-zinc-300">
                      {selectedRow.entryCity}
                    </span>
                  )}
                  {selectedRow.item.server.groupName && (
                    <Badge tone="neutral" size="xs">
                      {selectedRow.item.server.groupName}
                    </Badge>
                  )}
                </div>
                <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                  <span className="font-mono-code">
                    {maskAddress(selectedRow.item.server.host, selectedRow.item.server.tcpPort)}
                  </span>
                  {selectedRow.item.resolvedIp && (
                    <span className="font-mono-code">
                      IP: {maskIpPort(selectedRow.item.resolvedIp)}
                    </span>
                  )}
                  {selectedRow.item.entryAsn ? (
                    <span className="font-mono-code">
                      AS{selectedRow.item.entryAsn}
                    </span>
                  ) : null}
                  <span>
                    组织：{selectedRow.item.entryOrg || '未知'}
                  </span>
                  {selectedRow.item.latestTestedAt && (
                    <span>
                      更新：{formatRelativeTime(selectedRow.item.latestTestedAt)}
                    </span>
                  )}
                </div>
              </div>

              <div className="flex shrink-0 items-center gap-1.5">
                {authenticated && (
                  <Button
                    variant="secondary"
                    size="xs"
                    loading={tracing}
                    onClick={() =>
                      void handleTriggerTrace(
                        selectedRow.item.server.id,
                        drawerProbeId || undefined,
                      )
                    }
                  >
                    {!tracing && <RefreshCw className="h-3 w-3" />}
                    <span>即时追踪</span>
                  </Button>
                )}
                <Button
                  variant="ghost"
                  size="xs"
                  onClick={() => {
                    setDrawerOpen(false)
                    setSelectedId(null)
                  }}
                  className="h-7 w-7 px-0"
                >
                  <X className="h-4 w-4" />
                </Button>
              </div>
            </div>

            {/* Drawer Body */}
            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
              {/* Bound Agent Live Host Telemetry Bar */}
              {(detail?.boundAgent ?? selectedRow.item.boundAgent) && (() => {
                const agent = (detail?.boundAgent ?? selectedRow.item.boundAgent)!
                const hm = agent.latestHostMetric
                const memPct =
                  hm && hm.memTotal > 0 ? (hm.memUsed / hm.memTotal) * 100 : 0
                const diskPct =
                  hm && hm.diskTotal > 0 ? (hm.diskUsed / hm.diskTotal) * 100 : 0
                return (
                  <SurfaceCard padding="sm" tone="subtle">
                    <div className="flex flex-wrap items-center justify-between gap-2 pb-2">
                      <div className="flex items-center gap-2 text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                        <Cpu className="h-3.5 w-3.5 text-blue-500" />
                        <span>绑定主机 Agent 实时状态 · {agent.name}</span>
                        <Badge
                          tone={agent.status === 'online' ? 'emerald' : 'neutral'}
                          dot
                          size="xs"
                        >
                          {agent.status === 'online' ? '在线' : '离线'}
                        </Badge>
                      </div>
                      {agent.hostMeta?.platform && (
                        <span className="font-mono-code text-[10.5px] text-zinc-500 dark:text-zinc-400">
                          {agent.hostMeta.platform} · {agent.hostMeta.arch}
                        </span>
                      )}
                    </div>
                    {hm ? (
                      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                        <div>
                          <div className="flex items-center justify-between text-[11px]">
                            <span className="text-zinc-500 dark:text-zinc-400">CPU</span>
                            <span className="num-tabular font-mono-code font-semibold text-zinc-800 dark:text-zinc-100">
                              {hm.cpuPct.toFixed(1)}%
                            </span>
                          </div>
                          <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-zinc-200/80 dark:bg-white/[0.08]">
                            <div
                              className={cn('h-full rounded-full', getUsageBarClass(hm.cpuPct))}
                              style={{ width: `${Math.min(100, hm.cpuPct)}%` }}
                            />
                          </div>
                          <div className="num-tabular mt-0.5 text-[10px] text-zinc-400">
                            Load {hm.load1.toFixed(2)} / {hm.load5.toFixed(2)}
                          </div>
                        </div>
                        <div>
                          <div className="flex items-center justify-between text-[11px]">
                            <span className="text-zinc-500 dark:text-zinc-400">内存</span>
                            <span className="num-tabular font-mono-code font-semibold text-zinc-800 dark:text-zinc-100">
                              {memPct.toFixed(0)}%
                            </span>
                          </div>
                          <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-zinc-200/80 dark:bg-white/[0.08]">
                            <div
                              className={cn('h-full rounded-full', getUsageBarClass(memPct))}
                              style={{ width: `${Math.min(100, memPct)}%` }}
                            />
                          </div>
                          <div className="num-tabular mt-0.5 text-[10px] text-zinc-400">
                            {formatBytes(hm.memUsed)} / {formatBytes(hm.memTotal)}
                          </div>
                        </div>
                        <div>
                          <div className="flex items-center justify-between text-[11px]">
                            <span className="inline-flex items-center gap-1 text-zinc-500 dark:text-zinc-400">
                              <HardDrive className="h-3 w-3" />
                              磁盘
                            </span>
                            <span className="num-tabular font-mono-code font-semibold text-zinc-800 dark:text-zinc-100">
                              {diskPct.toFixed(0)}%
                            </span>
                          </div>
                          <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-zinc-200/80 dark:bg-white/[0.08]">
                            <div
                              className={cn('h-full rounded-full', getUsageBarClass(diskPct))}
                              style={{ width: `${Math.min(100, diskPct)}%` }}
                            />
                          </div>
                          <div className="num-tabular mt-0.5 text-[10px] text-zinc-400">
                            {formatBytes(hm.diskUsed)} / {formatBytes(hm.diskTotal)}
                          </div>
                        </div>
                        <div>
                          <div className="flex items-center justify-between text-[11px]">
                            <span className="inline-flex items-center gap-1 text-zinc-500 dark:text-zinc-400">
                              <Network className="h-3 w-3" />
                              实时网络
                            </span>
                            <span className="num-tabular text-[10px] text-zinc-400">
                              {hm.tcpConns} TCP
                            </span>
                          </div>
                          <div className="num-tabular mt-1 space-y-0.5 font-mono-code text-[10.5px]">
                            <div className="text-emerald-600 dark:text-emerald-400">
                              ↓ {formatBytesPerSec(hm.netRxBps)}
                            </div>
                            <div className="text-blue-600 dark:text-blue-400">
                              ↑ {formatBytesPerSec(hm.netTxBps)}
                            </div>
                          </div>
                        </div>
                      </div>
                    ) : (
                      <div className="text-[11.5px] text-zinc-400">等待主机 Agent 上报遥测数据...</div>
                    )}
                  </SurfaceCard>
                )
              })()}

              {/* Multi-Probe Latency Comparison Matrix */}
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold text-zinc-800 dark:text-zinc-200">
                    各探测点实时延迟对比矩阵（点击切换下方逐跳 Traceroute）
                  </span>
                  {detailLoading && (
                    <span className="text-[11px] text-zinc-400">加载明细中...</span>
                  )}
                </div>

                <div className="overflow-x-auto rounded-xl border border-zinc-200/90 bg-white dark:border-white/[0.08] dark:bg-[#141418]">
                  <table className="w-full border-collapse text-left text-xs">
                    <thead>
                      <tr className="border-b border-zinc-200/80 bg-[#F4F4F6]/85 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:bg-[#18181C] dark:text-zinc-400">
                        <th className="px-3 py-2">探测节点</th>
                        <th className="px-2 py-2">TCPing / 抖动</th>
                        <th className="px-2 py-2">ICMP / 丢包</th>
                        <th className="px-2 py-2">HTTP</th>
                        <th className="px-2 py-2">途经路径与骨干</th>
                        <th className="px-2.5 py-2 text-right">评分</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                      {(detail?.perProbe ?? selectedRow.item.perProbe ?? []).map((p) => {
                        const active = p.probeNodeId === selectedDrawerProbe?.probeNodeId
                        const sm = p.latestSample
                        const tr = p.latestTrace
                        return (
                          <tr
                            key={p.probeNodeId}
                            onClick={() => setDrawerProbeId(p.probeNodeId)}
                            className={cn(
                              'cursor-pointer transition-colors hover:bg-zinc-50 dark:hover:bg-white/[0.03]',
                              active &&
                                'bg-blue-500/[0.07] shadow-[inset_3px_0_0_#3b82f6] dark:bg-blue-500/[0.11]',
                            )}
                          >
                            <td className="whitespace-nowrap px-3 py-2">
                              <div className="flex items-center gap-1.5">
                                <span
                                  className={cn(
                                    'h-1.5 w-1.5 rounded-full',
                                    p.probeStatus === 'online'
                                      ? 'bg-emerald-500'
                                      : 'bg-zinc-400',
                                  )}
                                />
                                <CountryBadge
                                  code={p.probeRegionCode}
                                  fallbackName={p.probeRegionName}
                                  labelMode="zh"
                                  size="xs"
                                />
                                <span className="font-medium text-zinc-900 dark:text-zinc-100">
                                  {p.probeName}
                                </span>
                              </div>
                            </td>
                            <td className="num-tabular whitespace-nowrap px-2 py-2">
                              {sm ? (
                                <>
                                  <span
                                    className={cn(
                                      'font-semibold',
                                      getLatencyColorClass(sm.tcpAvgMs || sm.effectiveMs),
                                    )}
                                  >
                                    {formatMs(sm.tcpAvgMs || sm.effectiveMs, 1)}
                                  </span>
                                  {sm.tcpJitterMs > 0 && (
                                    <span className="ml-1 text-[10px] text-zinc-400">
                                      ±{sm.tcpJitterMs.toFixed(1)}
                                    </span>
                                  )}
                                </>
                              ) : (
                                <span className="text-zinc-400">—</span>
                              )}
                            </td>
                            <td className="num-tabular whitespace-nowrap px-2 py-2">
                              {sm ? (
                                <div className="flex items-center gap-1.5">
                                  <span className={getLatencyColorClass(sm.icmpAvgMs)}>
                                    {formatMs(sm.icmpAvgMs, 1)}
                                  </span>
                                  <span
                                    className={cn(
                                      'text-[10.5px] font-medium',
                                      getLossColorClass(sm.effectiveLossPct),
                                    )}
                                  >
                                    丢{sm.effectiveLossPct.toFixed(1)}%
                                  </span>
                                </div>
                              ) : (
                                <span className="text-zinc-400">—</span>
                              )}
                            </td>
                            <td className="num-tabular whitespace-nowrap px-2 py-2">
                              {sm?.httpStatus ? (
                                <span className="text-[11px] text-zinc-600 dark:text-zinc-300">
                                  {sm.httpStatus} · {formatMs(sm.httpMs)}
                                </span>
                              ) : (
                                <span className="text-zinc-400">—</span>
                              )}
                            </td>
                            <td className="px-2 py-2">
                              <div className="flex flex-wrap items-center gap-1">
                                {tr?.isDetour && (
                                  <Badge tone="amber" size="xs">
                                    绕路
                                  </Badge>
                                )}
                                <span className="text-[11px] text-zinc-600 dark:text-zinc-300">
                                  {formatCountryPathZh(tr?.countryPath) || '—'}
                                </span>
                                {tr?.primaryCarrier && (
                                  <Badge tone="neutral" size="xs">
                                    {tr.primaryCarrier}
                                  </Badge>
                                )}
                              </div>
                            </td>
                            <td className="num-tabular whitespace-nowrap px-2.5 py-2 text-right font-semibold">
                              <span className={getScoreColorClass(p.stabilityScore)}>
                                {formatScore(p.stabilityScore)}
                              </span>
                            </td>
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                </div>
              </div>

              {/* Selected Probe Traceroute Hops */}
              {selectedRow.item.latestError && (
                <div className="flex items-center gap-2 rounded-xl border border-rose-500/25 bg-rose-500/10 px-3 py-2 text-xs text-rose-700 dark:border-rose-400/25 dark:text-rose-300">
                  <AlertTriangle className="h-4 w-4 shrink-0" />
                  <span>最近探测异常：{selectedRow.item.latestError}</span>
                </div>
              )}

              <TracerouteTable
                hops={selectedDrawerProbe?.latestTrace?.hops}
                isDetour={selectedDrawerProbe?.latestTrace?.isDetour ?? selectedRow.item.isDetour}
                detourReason={
                  selectedDrawerProbe?.latestTrace?.detourReason ??
                  selectedRow.item.detourReason
                }
                countryPath={
                  selectedDrawerProbe?.latestTrace?.countryPath ??
                  selectedRow.effectivePath
                }
                carrierTags={
                  selectedDrawerProbe?.latestTrace?.carrierTags ??
                  selectedRow.item.carrierTags
                }
                primaryCarrier={
                  selectedDrawerProbe?.latestTrace?.primaryCarrier ??
                  selectedRow.item.primaryCarrier
                }
              />
            </div>
          </div>
        </div>,
          document.body,
        )}

      {/* Fullscreen Map Modal */}
      {mapFullscreen &&
        typeof document !== 'undefined' &&
        createPortal(
          <div className="backdrop-enter fixed inset-0 z-50 flex flex-col bg-black/75 p-3.5 backdrop-blur-sm">
            <div className="modal-enter min-h-0 flex-1">
              <WorldRouteMap
                routes={mapRoutes}
                probes={probes}
                activeProbeId={activeProbeId}
                selectedKey={selectedId}
                hoveredKey={hoveredId}
                onHoverServer={setHoveredId}
                onSelectServer={(k) => {
                  setSelectedId(k)
                  if (k) {
                    setMapFullscreen(false)
                    setDrawerOpen(true)
                  }
                }}
                onSelectCountry={(cc) =>
                  setCountryFilter((cur) => (cur === cc ? 'ALL' : cc))
                }
                theme={theme}
                isFullscreen
                onToggleFullscreen={() => setMapFullscreen(false)}
              />
            </div>
          </div>,
          document.body,
        )}
    </div>
  )
}
