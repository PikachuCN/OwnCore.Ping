import type {
  AdminSettingsResponse,
  AgentHistoryResponse,
  AgentsListResponse,
  AlertChannel,
  AlertEvent,
  AlertRule,
  BackupInspectResult,
  BackupListResponse,
  BackupRecord,
  BackupRestoreResponse,
  BackupScope,
  BootstrapResponse,
  CreateNodeResponse,
  DashboardMonitorResponse,
  DashboardOverviewResponse,
  DayTypeFilter,
  DBStats,
  GeoDBStatus,
  MonitorNode,
  ReportRange,
  ReportTimeWindow,
  ReportWindowsResponse,
  RestoreMode,
  RotateTokenResponse,
  ServerDetailView,
  ServerTarget,
  SSEEventPayload,
  StabilitySummary,
  SystemSettings,
  TimeRange,
  TimeWindowAnalysis,
  WindowArchivesResponse,
  WindowReport,
} from '../types/api'
import { isPrivateIPv4OrV6, normalizeCountryCode } from '../utils/geoCoords'
import {
  buildDemoWindowArchives,
  DEMO_ALERT_CHANNELS,
  DEMO_ALERT_EVENTS,
  DEMO_ALERT_RULES,
  DEMO_DB_STATS,
  DEMO_GEO_STATUS,
  DEMO_NODES,
  DEMO_REPORT_WINDOWS,
  DEMO_SETTINGS,
  generateDemoWindowReport,
  getDemoAgentHistory,
  getDemoAgents,
  getDemoBootstrap,
  getDemoMonitor,
  getDemoOverview,
  getDemoReport,
  getDemoServerDetail,
  getDemoWindowAnalysis,
} from './demoData'

export function isDemoMode(): boolean {
  if (typeof window === 'undefined') return false
  const params = new URLSearchParams(window.location.search)
  return params.get('demo') === '1'
}

const PRIVACY_STORAGE_KEY = 'owncore-ping-privacy'
const PRIVACY_COOKIE_NAME = 'owncore_privacy'

let clientPrivacyTransport = (() => {
  if (typeof window === 'undefined') return false
  try {
    return window.localStorage.getItem(PRIVACY_STORAGE_KEY) === '1'
  } catch {
    return false
  }
})()

export function isClientPrivacyTransportEnabled(): boolean {
  return clientPrivacyTransport
}

export function setClientPrivacyTransport(enabled: boolean): void {
  clientPrivacyTransport = Boolean(enabled)
  if (typeof document !== 'undefined') {
    if (clientPrivacyTransport) {
      document.cookie = `${PRIVACY_COOKIE_NAME}=1; path=/; max-age=31536000; SameSite=Lax`
    } else {
      document.cookie = `${PRIVACY_COOKIE_NAME}=; path=/; max-age=0; SameSite=Lax`
    }
  }
}

function shouldAttachPrivacyTransport(url: string): boolean {
  if (!clientPrivacyTransport) return false
  return url.startsWith('/api/bootstrap') || url.startsWith('/api/dashboard/')
}

export class ApiError extends Error {
  status: number
  requireLogin?: boolean
  constructor(status: number, message: string, requireLogin?: boolean) {
    super(message)
    this.status = status
    this.requireLogin = requireLogin
  }
}

async function request<T>(url: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (
    init.body &&
    !(init.body instanceof FormData) &&
    !headers.has('Content-Type')
  ) {
    headers.set('Content-Type', 'application/json')
  }
  if (shouldAttachPrivacyTransport(url)) {
    headers.set('X-Privacy-Mode', '1')
  }
  const resp = await fetch(url, {
    credentials: 'include',
    ...init,
    headers,
  })
  const text = await resp.text()
  let parsed: unknown = undefined
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = text
    }
  }
  if (!resp.ok) {
    const obj =
      typeof parsed === 'object' && parsed !== null
        ? (parsed as { error?: unknown; requireLogin?: boolean })
        : null
    const msg = obj?.error
      ? String(obj.error)
      : typeof parsed === 'string' && parsed.trim()
        ? parsed.trim()
        : `请求失败 (${resp.status})`
    throw new ApiError(resp.status, msg, obj?.requireLogin)
  }
  return parsed as T
}

let demoSettings: SystemSettings = { ...DEMO_SETTINGS }
let demoDbStats: DBStats = { ...DEMO_DB_STATS }
let demoNodes: MonitorNode[] = [...DEMO_NODES]
let demoServers: ServerTarget[] = getDemoOverview('all').servers.map((s) => ({
  ...s.server,
}))
let demoRules: AlertRule[] = [...DEMO_ALERT_RULES]
let demoChannels: AlertChannel[] = [...DEMO_ALERT_CHANNELS]
let demoReportWindows: ReportTimeWindow[] = DEMO_REPORT_WINDOWS.map((w) => ({
  ...w,
  channelIds: [...w.channelIds],
  probeNodeIds: [...w.probeNodeIds],
}))
let demoWindowArchives: WindowReport[] = buildDemoWindowArchives(demoReportWindows)
let demoBackups: BackupRecord[] = [
  {
    id: 'owncore-backup-full-20261201-120000-demo.db.gz',
    filename: 'owncore-backup-full-20261201-120000-demo.db.gz',
    scope: 'full',
    format: 'sqlite+gzip',
    note: '每日例行全量快照（演示数据）',
    appVersion: '1.0.6',
    schemaVersion: 3,
    siteName: DEMO_SETTINGS.siteName,
    sizeBytes: 3_180_420,
    uncompressedBytes: DEMO_DB_STATS.fileSizeBytes,
    sha256: 'demo1f8a9c4b2e6d0a7f3e5c1b8a9d2e4f6a0b1c2d3e4f5a6b7c8d9e0f1a2b3c',
    createdAt: new Date(Date.now() - 3600_000 * 4).toISOString(),
    counts: {
      servers: demoServers.length,
      nodes: demoNodes.length,
      alertRules: demoRules.length,
      alertChannels: demoChannels.length,
      reportWindows: demoReportWindows.length,
      rawSamples: DEMO_DB_STATS.rawSampleCount,
      rollup5m: DEMO_DB_STATS.rollup5mCount,
      rollup1h: DEMO_DB_STATS.rollup1hCount,
      traceSnapshots: DEMO_DB_STATS.traceSnapshotCount,
      hostMetrics: DEMO_DB_STATS.hostMetricCount,
      alertEvents: DEMO_DB_STATS.alertEventCount,
      windowReports: demoWindowArchives.length,
      adminUsers: 1,
    },
  },
]

export const api = {
  /* ------------------------------ Public APIs ------------------------------ */

  async getBootstrap(): Promise<BootstrapResponse> {
    if (isDemoMode()) {
      const base = getDemoBootstrap()
      const agents = demoNodes.filter((n) => n.role === 'agent' || n.role === 'both')
      return {
        ...base,
        siteName: demoSettings.siteName,
        monitoringEnabled: demoSettings.monitoringEnabled,
        centerProbeEnabled: demoSettings.centerProbeEnabled,
        probeIntervalSec: demoSettings.probeIntervalSec,
        samplesPerRound: demoSettings.samplesPerRound,
        timeoutSec: demoSettings.timeoutSec,
        routeCheckEvery: demoSettings.routeCheckEvery,
        requireLogin: demoSettings.requireLogin,
        guestPrivacyMode: demoSettings.guestPrivacyMode,
        privacyEnforced: !base.authenticated && demoSettings.guestPrivacyMode,
        probes: demoNodes.filter((n) => n.role !== 'agent'),
        agentCount: agents.length,
        onlineAgentCount: agents.filter((a) => a.status === 'online').length,
      }
    }
    return request<BootstrapResponse>('/api/bootstrap')
  },

  async getDashboardOverview(probeId = 'all'): Promise<DashboardOverviewResponse> {
    if (isDemoMode()) {
      return {
        ...getDemoOverview(probeId),
        monitoringEnabled: demoSettings.monitoringEnabled,
      }
    }
    return request<DashboardOverviewResponse>(
      `/api/dashboard/overview?probeId=${encodeURIComponent(probeId)}`,
    )
  },

  async getServerDetail(
    serverId: string,
    range: TimeRange = '24h',
    probeId = 'all',
  ): Promise<ServerDetailView> {
    if (isDemoMode()) return getDemoServerDetail(serverId, range)
    return request<ServerDetailView>(
      `/api/dashboard/server/${encodeURIComponent(serverId)}/detail?range=${encodeURIComponent(range)}&probeId=${encodeURIComponent(probeId)}`,
    )
  },

  async getMonitorData(
    probeId = 'all',
    range: TimeRange = '6h',
    serverId = '',
    country = '',
  ): Promise<DashboardMonitorResponse> {
    if (isDemoMode()) {
      const base = getDemoMonitor(probeId, range, serverId)
      const normCountry = country.trim().toUpperCase()
      if (!serverId && normCountry && normCountry !== 'ALL') {
        const matched = base.servers.filter((s) => {
          const cc = normalizeCountryCode(s.entryCountry)
          if (normCountry === 'PRIVATE') {
            return !cc && isPrivateIPv4OrV6(s.resolvedIp)
          }
          if (normCountry === 'UNKNOWN') {
            return !cc && !isPrivateIPv4OrV6(s.resolvedIp)
          }
          return cc === normCountry
        })
        const matchedIds = new Set(matched.map((s) => s.server.id))
        const onlineMatched = matched.filter((s) => s.reachable)
        const latVals = matched
          .map((s) => s.effectiveMs)
          .filter((v) => v > 0)
          .sort((a, b) => a - b)
        const avgLatencyMs =
          latVals.length > 0
            ? Number(
                (latVals.reduce((acc, v) => acc + v, 0) / latVals.length).toFixed(1),
              )
            : 0
        const p95LatencyMs =
          latVals.length > 0
            ? Number(
                (
                  latVals[
                    Math.min(latVals.length - 1, Math.floor(latVals.length * 0.95))
                  ] * 1.14
                ).toFixed(1),
              )
            : 0
        const avgLossPct =
          matched.length > 0
            ? Number(
                (
                  matched.reduce((acc, s) => acc + s.effectiveLossPct, 0) /
                  matched.length
                ).toFixed(2),
              )
            : 0
        const avgUptimePct =
          matched.length > 0
            ? Number(
                (
                  matched.reduce((acc, s) => acc + (s.uptimePct24h ?? 100), 0) /
                  matched.length
                ).toFixed(2),
              )
            : 0
        const filteredAlerts = base.recentAlerts.filter(
          (a) => !a.targetId || matchedIds.has(a.targetId),
        )
        const ratio =
          base.kpis.avgLatencyMs > 0 && avgLatencyMs > 0
            ? avgLatencyMs / base.kpis.avgLatencyMs
            : 1
        const lossRatio =
          base.kpis.avgLossPct > 0
            ? avgLossPct / base.kpis.avgLossPct
            : avgLossPct > 0
              ? 1
              : 0
        const scaledTimeline =
          matched.length === 0
            ? []
            : base.timeline.map((pt) => {
                const scaledAvg = Number(Math.max(1.5, pt.avgMs * ratio).toFixed(1))
                const scaledP95 =
                  pt.p95Ms !== undefined
                    ? Number(Math.max(scaledAvg, pt.p95Ms * ratio).toFixed(1))
                    : undefined
                const scaledMax = Number(
                  Math.max(scaledP95 ?? scaledAvg, pt.maxMs * ratio).toFixed(1),
                )
                const scaledLoss = Number(
                  Math.min(100, Math.max(0, pt.lossPct * lossRatio)).toFixed(2),
                )
                return {
                  ...pt,
                  avgMs: scaledAvg,
                  p95Ms: scaledP95,
                  maxMs: scaledMax,
                  lossPct: scaledLoss,
                  onlineCount: onlineMatched.length,
                  totalCount: matched.length,
                }
              })
        return {
          ...base,
          kpis: {
            totalServers: matched.length,
            onlineServers: onlineMatched.length,
            avgLatencyMs,
            p95LatencyMs,
            avgLossPct,
            avgUptimePct,
            activeAlerts: filteredAlerts.length,
          },
          timeline: scaledTimeline,
          recentAlerts: filteredAlerts,
        }
      }
      return base
    }
    const params = new URLSearchParams({ probeId, range })
    if (serverId) params.set('serverId', serverId)
    const normCountry = country.trim()
    if (normCountry && normCountry.toUpperCase() !== 'ALL') {
      params.set('country', normCountry)
    }
    return request<DashboardMonitorResponse>(
      `/api/dashboard/monitor?${params.toString()}`,
    )
  },

  async getAgents(): Promise<AgentsListResponse> {
    if (isDemoMode()) return getDemoAgents()
    return request<AgentsListResponse>('/api/dashboard/agents')
  },

  async getAgentHistory(
    nodeId: string,
    range: '1h' | '6h' | '24h' | '48h' = '6h',
  ): Promise<AgentHistoryResponse> {
    if (isDemoMode()) return getDemoAgentHistory(nodeId, range)
    return request<AgentHistoryResponse>(
      `/api/dashboard/agents/${encodeURIComponent(nodeId)}/history?range=${encodeURIComponent(range)}`,
    )
  },

  async getReport(
    probeId = 'all',
    range: ReportRange = '24h',
  ): Promise<StabilitySummary> {
    if (isDemoMode()) return getDemoReport(probeId, range)
    return request<StabilitySummary>(
      `/api/dashboard/report?probeId=${encodeURIComponent(probeId)}&range=${encodeURIComponent(range)}`,
    )
  },

  getReportExportUrl(
    probeId: string,
    range: ReportRange,
    format: 'md' | 'json',
  ): string {
    const qs = new URLSearchParams({
      probeId,
      range,
      format,
    })
    if (clientPrivacyTransport) qs.set('privacy', '1')
    return `/api/dashboard/report/export?${qs.toString()}`
  },

  async getPublicReportWindows(): Promise<ReportWindowsResponse> {
    if (isDemoMode()) {
      return {
        windows: demoReportWindows
          .filter((w) => w.enabled)
          .sort((a, b) => a.sortOrder - b.sortOrder)
          .map((w) => ({ ...w, channelIds: [] })),
        timezone: demoSettings.reportTimezone || 'Asia/Shanghai',
        enabled: demoSettings.windowReportEnabled ?? true,
        windowReportEnabled: demoSettings.windowReportEnabled ?? true,
      }
    }
    const res = await request<ReportWindowsResponse>('/api/dashboard/reports/windows')
    return {
      ...res,
      windows: res.windows ?? [],
    }
  },

  async getWindowAnalysis(params: {
    probeId?: string
    range?: ReportRange
    dayType?: DayTypeFilter
    group?: string
    serverId?: string
  }): Promise<TimeWindowAnalysis> {
    if (isDemoMode()) {
      return getDemoWindowAnalysis(params, demoReportWindows)
    }
    const qs = new URLSearchParams()
    qs.set('probeId', params.probeId || 'all')
    if (params.range) qs.set('range', params.range)
    if (params.dayType) qs.set('dayType', params.dayType)
    if (params.group) qs.set('group', params.group)
    if (params.serverId) qs.set('serverId', params.serverId)
    return request<TimeWindowAnalysis>(
      `/api/dashboard/reports/windows/analysis?${qs.toString()}`,
    )
  },

  getWindowAnalysisExportUrl(params: {
    probeId?: string
    range?: ReportRange
    dayType?: DayTypeFilter
    group?: string
    format: 'md' | 'json'
  }): string {
    const qs = new URLSearchParams()
    qs.set('probeId', params.probeId || 'all')
    if (params.range) qs.set('range', params.range)
    if (params.dayType) qs.set('dayType', params.dayType)
    if (params.group) qs.set('group', params.group)
    qs.set('format', params.format)
    if (clientPrivacyTransport) qs.set('privacy', '1')
    return `/api/dashboard/reports/windows/analysis/export?${qs.toString()}`
  },

  async listWindowArchives(params?: {
    probeId?: string
    windowId?: string
    dateFrom?: string
    dateTo?: string
    limit?: number
  }): Promise<WindowArchivesResponse> {
    if (isDemoMode()) {
      const list = demoWindowArchives.filter((r) => {
        if (params?.probeId && r.probeNodeId !== params.probeId) return false
        if (params?.windowId && r.windowId !== params.windowId) return false
        if (params?.dateFrom && r.reportDate < params.dateFrom) return false
        if (params?.dateTo && r.reportDate > params.dateTo) return false
        return true
      })
      const limited = params?.limit ? list.slice(0, params.limit) : list
      return {
        reports: limited,
        total: list.length,
        privacyEnforced: false,
      }
    }
    const qs = new URLSearchParams()
    if (params?.probeId) qs.set('probeId', params.probeId)
    if (params?.windowId) qs.set('windowId', params.windowId)
    if (params?.dateFrom) qs.set('dateFrom', params.dateFrom)
    if (params?.dateTo) qs.set('dateTo', params.dateTo)
    if (params?.limit) qs.set('limit', String(params.limit))
    const query = qs.toString()
    const res = await request<WindowArchivesResponse>(
      `/api/dashboard/reports/windows/archives${query ? `?${query}` : ''}`,
    )
    const reports = res.reports ?? []
    return {
      ...res,
      reports,
      total: res.total ?? reports.length,
    }
  },

  async getWindowArchiveDetail(id: string): Promise<WindowReport> {
    if (isDemoMode()) {
      const hit =
        demoWindowArchives.find((r) => r.id === id) ?? demoWindowArchives[0]
      if (!hit) {
        throw new ApiError(404, '未找到对应时段归档报告')
      }
      return hit
    }
    const res = await request<WindowReport | { report: WindowReport }>(
      `/api/dashboard/reports/windows/archives/${encodeURIComponent(id)}`,
    )
    if ('report' in res && res.report) {
      return res.report
    }
    return res as WindowReport
  },

  getWindowArchiveExportUrl(id: string, format: 'md' | 'json'): string {
    const qs = new URLSearchParams({ format })
    if (clientPrivacyTransport) qs.set('privacy', '1')
    return `/api/dashboard/reports/windows/archives/${encodeURIComponent(id)}/export?${qs.toString()}`
  },

  /* ------------------------------ Auth APIs ------------------------------ */

  async login(
    username: string,
    password: string,
  ): Promise<{ authenticated: boolean; username: string }> {
    if (isDemoMode()) return { authenticated: true, username: username || 'admin' }
    return request('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    })
  },

  async logout(): Promise<void> {
    if (isDemoMode()) return
    await request('/api/auth/logout', { method: 'POST' })
  },

  async getMe(): Promise<{
    authenticated: boolean
    username?: string
    requireLogin?: boolean
    guestPrivacyMode?: boolean
  }> {
    if (isDemoMode()) return { authenticated: true, username: 'admin' }
    return request('/api/auth/me')
  },

  async changePassword(
    oldPassword: string,
    newPassword: string,
  ): Promise<{ ok: boolean }> {
    if (isDemoMode()) return { ok: true }
    return request('/api/admin/password', {
      method: 'POST',
      body: JSON.stringify({ oldPassword, newPassword }),
    })
  },

  /* --------------------------- Admin Settings ---------------------------- */

  async getAdminSettings(): Promise<AdminSettingsResponse> {
    if (isDemoMode()) return { settings: demoSettings, dbStats: { ...demoDbStats } }
    return request<AdminSettingsResponse>('/api/admin/settings')
  },

  async updateAdminSettings(
    settings: SystemSettings,
  ): Promise<{ settings: SystemSettings }> {
    if (isDemoMode()) {
      demoSettings = { ...settings }
      return { settings: demoSettings }
    }
    return request<{ settings: SystemSettings }>('/api/admin/settings', {
      method: 'PUT',
      body: JSON.stringify(settings),
    })
  },

  async toggleMonitoring(
    enabled: boolean,
  ): Promise<{ monitoringEnabled: boolean; settings?: SystemSettings }> {
    if (isDemoMode()) {
      demoSettings = { ...demoSettings, monitoringEnabled: enabled }
      return { monitoringEnabled: enabled, settings: demoSettings }
    }
    return request('/api/admin/monitoring/toggle', {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    })
  },

  /* ---------------------------- Admin Servers ---------------------------- */

  async listAdminServers(): Promise<ServerTarget[]> {
    if (isDemoMode()) return [...demoServers]
    const res = await request<{ servers: ServerTarget[] }>('/api/admin/servers')
    return res.servers ?? []
  },

  async createServer(
    payload: Omit<ServerTarget, 'id' | 'createdAt' | 'updatedAt'>,
  ): Promise<ServerTarget> {
    if (isDemoMode()) {
      const created: ServerTarget = {
        ...payload,
        id: `srv-${Date.now().toString(36)}`,
        createdAt: new Date().toISOString(),
      }
      demoServers = [...demoServers, created]
      return created
    }
    const res = await request<{ server: ServerTarget }>('/api/admin/servers', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    return res.server
  },

  async updateServer(
    id: string,
    payload: ServerTarget,
  ): Promise<ServerTarget> {
    if (isDemoMode()) {
      demoServers = demoServers.map((s) => (s.id === id ? { ...payload, id } : s))
      return { ...payload, id }
    }
    const res = await request<{ server: ServerTarget }>(
      `/api/admin/servers/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      },
    )
    return res.server
  },

  async deleteServer(id: string): Promise<void> {
    if (isDemoMode()) {
      demoServers = demoServers.filter((s) => s.id !== id)
      return
    }
    await request(`/api/admin/servers/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
  },

  async batchImportServers(
    lines: string,
  ): Promise<{ created: ServerTarget[]; count: number }> {
    if (isDemoMode()) {
      const rawLines = lines
        .split(/\r?\n/)
        .map((l) => l.trim())
        .filter((l) => l && !l.startsWith('#'))
      const created: ServerTarget[] = rawLines.map((line, i) => {
        const parts = line.split(',').map((s) => s.trim())
        let name = ''
        let host = ''
        let port = 443
        let groupName = '默认分组'
        if (parts.length >= 2) {
          name = parts[0]
          host = parts[1]
          port = Number(parts[2]) || 443
          groupName = parts[3] || '默认分组'
        } else {
          const [h, p] = line.includes(':') ? line.split(':') : [line, '443']
          host = h
          name = h
          port = Number(p) || 443
        }
        return {
          id: `srv-imp-${Date.now().toString(36)}-${i}`,
          name,
          groupName,
          host,
          tcpPort: port,
          enableTcp: true,
          enableIcmp: true,
          enableTrace: true,
          enableHttp: false,
          probeNodeIds: [],
          enabled: true,
          sortOrder: demoServers.length + i + 1,
          tags: [],
        }
      })
      demoServers = [...demoServers, ...created]
      return { created, count: created.length }
    }
    return request('/api/admin/servers/batch', {
      method: 'POST',
      body: JSON.stringify({ lines }),
    })
  },

  async triggerServerTrace(
    serverId: string,
    probeNodeId?: string,
  ): Promise<{ dispatched: number; probeNodeIds: string[]; commandId?: string }> {
    if (isDemoMode()) {
      return { dispatched: 1, probeNodeIds: [probeNodeId || 'center'], commandId: 'demo' }
    }
    return request(`/api/admin/servers/${encodeURIComponent(serverId)}/trace`, {
      method: 'POST',
      body: JSON.stringify(probeNodeId ? { probeNodeId } : {}),
    })
  },

  /* ----------------------------- Admin Nodes ----------------------------- */

  async listAdminNodes(): Promise<MonitorNode[]> {
    if (isDemoMode()) return [...demoNodes]
    const res = await request<{ nodes: MonitorNode[] }>('/api/admin/nodes')
    return res.nodes ?? []
  },

  async createNode(payload: {
    name: string
    role: 'probe' | 'agent' | 'both'
    regionCode?: string
    regionName?: string
    latitude?: number
    longitude?: number
  }): Promise<CreateNodeResponse> {
    if (isDemoMode()) {
      const node: MonitorNode = {
        id: `node-${Date.now().toString(36)}`,
        name: payload.name,
        role: payload.role,
        regionCode: payload.regionCode || 'HK',
        regionName: payload.regionName || '香港',
        latitude: payload.latitude ?? 22.32,
        longitude: payload.longitude ?? 114.17,
        status: 'offline',
        capabilities: {
          canIcmp: payload.role !== 'agent',
          canTrace: payload.role !== 'agent',
          canHttp: payload.role !== 'agent',
          canHostMetrics: payload.role !== 'probe',
        },
      }
      demoNodes = [...demoNodes, node]
      return {
        node,
        token: `ocp_demo_${Math.random().toString(36).slice(2, 18)}`,
      }
    }
    return request<CreateNodeResponse>('/api/admin/nodes', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
  },

  async updateNode(
    id: string,
    payload: Partial<MonitorNode>,
  ): Promise<MonitorNode> {
    if (isDemoMode()) {
      let updated: MonitorNode | null = null
      demoNodes = demoNodes.map((n) => {
        if (n.id === id) {
          updated = { ...n, ...payload, id }
          return updated
        }
        return n
      })
      return updated ?? (payload as MonitorNode)
    }
    const res = await request<{ node: MonitorNode }>(
      `/api/admin/nodes/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      },
    )
    return res.node
  },

  async deleteNode(id: string): Promise<void> {
    if (isDemoMode()) {
      demoNodes = demoNodes.filter((n) => n.id !== id)
      return
    }
    await request(`/api/admin/nodes/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
  },

  async rotateNodeToken(id: string): Promise<RotateTokenResponse> {
    if (isDemoMode()) {
      return {
        id,
        token: `ocp_rot_${Math.random().toString(36).slice(2, 18)}`,
      }
    }
    return request<RotateTokenResponse>(
      `/api/admin/nodes/${encodeURIComponent(id)}/rotate-token`,
      { method: 'POST' },
    )
  },

  /* ---------------------------- Admin Alerts ----------------------------- */

  async listAlertRules(): Promise<AlertRule[]> {
    if (isDemoMode()) return [...demoRules]
    const res = await request<{ rules: AlertRule[] }>('/api/admin/alerts/rules')
    return res.rules ?? []
  },

  async createAlertRule(
    payload: Omit<AlertRule, 'id' | 'createdAt' | 'updatedAt'>,
  ): Promise<AlertRule> {
    if (isDemoMode()) {
      const created: AlertRule = {
        ...payload,
        id: `rule-${Date.now().toString(36)}`,
      }
      demoRules = [...demoRules, created]
      return created
    }
    const res = await request<{ rule: AlertRule }>('/api/admin/alerts/rules', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    return res.rule
  },

  async updateAlertRule(id: string, payload: AlertRule): Promise<AlertRule> {
    if (isDemoMode()) {
      demoRules = demoRules.map((r) => (r.id === id ? { ...payload, id } : r))
      return { ...payload, id }
    }
    const res = await request<{ rule: AlertRule }>(
      `/api/admin/alerts/rules/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      },
    )
    return res.rule
  },

  async deleteAlertRule(id: string): Promise<void> {
    if (isDemoMode()) {
      demoRules = demoRules.filter((r) => r.id !== id)
      return
    }
    await request(`/api/admin/alerts/rules/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
  },

  async listAlertChannels(): Promise<AlertChannel[]> {
    if (isDemoMode()) return [...demoChannels]
    const res = await request<{ channels: AlertChannel[] }>(
      '/api/admin/alerts/channels',
    )
    return res.channels ?? []
  },

  async createAlertChannel(
    payload: Omit<AlertChannel, 'id' | 'createdAt' | 'updatedAt'>,
  ): Promise<AlertChannel> {
    if (isDemoMode()) {
      const created: AlertChannel = {
        ...payload,
        id: `ch-${Date.now().toString(36)}`,
      }
      demoChannels = [...demoChannels, created]
      return created
    }
    const res = await request<{ channel: AlertChannel }>(
      '/api/admin/alerts/channels',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    )
    return res.channel
  },

  async updateAlertChannel(
    id: string,
    payload: AlertChannel,
  ): Promise<AlertChannel> {
    if (isDemoMode()) {
      demoChannels = demoChannels.map((c) =>
        c.id === id ? { ...payload, id } : c,
      )
      return { ...payload, id }
    }
    const res = await request<{ channel: AlertChannel }>(
      `/api/admin/alerts/channels/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      },
    )
    return res.channel
  },

  async deleteAlertChannel(id: string): Promise<void> {
    if (isDemoMode()) {
      demoChannels = demoChannels.filter((c) => c.id !== id)
      return
    }
    await request(`/api/admin/alerts/channels/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
  },

  async testAlertChannel(id: string): Promise<{ ok: boolean; message?: string }> {
    if (isDemoMode()) return { ok: true, message: '演示模式已模拟测试发送成功' }
    return request(`/api/admin/alerts/channels/${encodeURIComponent(id)}/test`, {
      method: 'POST',
    })
  },

  async listAlertEvents(limit = 100): Promise<AlertEvent[]> {
    if (isDemoMode()) return [...DEMO_ALERT_EVENTS]
    const res = await request<{ events: AlertEvent[] }>(
      `/api/admin/alerts/events?limit=${limit}`,
    )
    return res.events ?? []
  },

  /* ------------------------- Admin Window Reports ------------------------ */

  async listAdminReportWindows(): Promise<ReportWindowsResponse> {
    if (isDemoMode()) {
      return {
        windows: [...demoReportWindows].sort((a, b) => a.sortOrder - b.sortOrder),
        timezone: demoSettings.reportTimezone || 'Asia/Shanghai',
        enabled: demoSettings.windowReportEnabled ?? true,
        windowReportEnabled: demoSettings.windowReportEnabled ?? true,
      }
    }
    const res = await request<ReportWindowsResponse>('/api/admin/reports/windows')
    return {
      ...res,
      windows: res.windows ?? [],
    }
  },

  async createReportWindow(
    payload: Omit<ReportTimeWindow, 'id' | 'createdAt' | 'updatedAt'>,
  ): Promise<ReportTimeWindow> {
    if (isDemoMode()) {
      const nowIso = new Date().toISOString()
      const created: ReportTimeWindow = {
        ...payload,
        id: `win-${Date.now().toString(36)}`,
        channelIds: [...(payload.channelIds ?? [])],
        probeNodeIds: [...(payload.probeNodeIds ?? [])],
        createdAt: nowIso,
        updatedAt: nowIso,
      }
      if (created.isBaseline) {
        demoReportWindows = demoReportWindows.map((w) => ({ ...w, isBaseline: false }))
      }
      demoReportWindows = [...demoReportWindows, created]
      return created
    }
    const res = await request<ReportTimeWindow | { window: ReportTimeWindow }>(
      '/api/admin/reports/windows',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    )
    return 'window' in res && res.window ? res.window : (res as ReportTimeWindow)
  },

  async updateReportWindow(
    id: string,
    payload: ReportTimeWindow,
  ): Promise<ReportTimeWindow> {
    if (isDemoMode()) {
      const updated: ReportTimeWindow = {
        ...payload,
        id,
        channelIds: [...(payload.channelIds ?? [])],
        probeNodeIds: [...(payload.probeNodeIds ?? [])],
        updatedAt: new Date().toISOString(),
      }
      demoReportWindows = demoReportWindows.map((w) => {
        if (w.id === id) return updated
        return updated.isBaseline ? { ...w, isBaseline: false } : w
      })
      return updated
    }
    const res = await request<ReportTimeWindow | { window: ReportTimeWindow }>(
      `/api/admin/reports/windows/${encodeURIComponent(id)}`,
      {
        method: 'PUT',
        body: JSON.stringify(payload),
      },
    )
    return 'window' in res && res.window ? res.window : (res as ReportTimeWindow)
  },

  async deleteReportWindow(id: string): Promise<void> {
    if (isDemoMode()) {
      demoReportWindows = demoReportWindows.filter((w) => w.id !== id)
      return
    }
    await request(`/api/admin/reports/windows/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
  },

  async updateWindowReportConfig(payload: {
    windowReportEnabled: boolean
    reportTimezone: string
  }): Promise<{ settings: SystemSettings }> {
    if (isDemoMode()) {
      demoSettings = {
        ...demoSettings,
        windowReportEnabled: payload.windowReportEnabled,
        reportTimezone: payload.reportTimezone || 'Asia/Shanghai',
      }
      return { settings: demoSettings }
    }
    return request<{ settings: SystemSettings }>('/api/admin/reports/windows/config', {
      method: 'PUT',
      body: JSON.stringify(payload),
    })
  },

  async listAdminWindowArchives(params?: {
    probeId?: string
    windowId?: string
    limit?: number
  }): Promise<WindowArchivesResponse> {
    if (isDemoMode()) {
      const list = demoWindowArchives.filter((r) => {
        if (params?.probeId && r.probeNodeId !== params.probeId) return false
        if (params?.windowId && r.windowId !== params.windowId) return false
        return true
      })
      const limited = params?.limit ? list.slice(0, params.limit) : list
      return {
        reports: limited,
        total: list.length,
        privacyEnforced: false,
      }
    }
    const qs = new URLSearchParams()
    if (params?.probeId) qs.set('probeId', params.probeId)
    if (params?.windowId) qs.set('windowId', params.windowId)
    if (params?.limit) qs.set('limit', String(params.limit))
    const query = qs.toString()
    const res = await request<WindowArchivesResponse>(
      `/api/admin/reports/windows/archives${query ? `?${query}` : ''}`,
    )
    const reports = res.reports ?? []
    return {
      ...res,
      reports,
      total: res.total ?? reports.length,
    }
  },

  async generateWindowReports(payload: {
    windowId?: string
    reportDate?: string
    probeNodeId?: string
    notify?: boolean
  }): Promise<{ reports: WindowReport[]; count: number }> {
    if (isDemoMode()) {
      const targetWins = payload.windowId
        ? demoReportWindows.filter((w) => w.id === payload.windowId)
        : demoReportWindows.filter((w) => w.enabled)
      const now = new Date()
      const pad = (n: number) => String(n).padStart(2, '0')
      const reportDate =
        payload.reportDate ||
        `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
      const probeNodeId = payload.probeNodeId || 'all'
      const generated = targetWins.map((w) =>
        generateDemoWindowReport(
          w,
          reportDate,
          probeNodeId,
          'manual',
          Boolean(payload.notify),
          0,
        ),
      )
      const genIds = new Set(generated.map((r) => r.id))
      demoWindowArchives = [
        ...generated,
        ...demoWindowArchives.filter((r) => !genIds.has(r.id)),
      ]
      return { reports: generated, count: generated.length }
    }
    const res = await request<{ reports: WindowReport[]; count?: number }>(
      '/api/admin/reports/windows/generate',
      {
        method: 'POST',
        body: JSON.stringify(payload),
      },
    )
    const reports = res.reports ?? []
    return {
      reports,
      count: res.count ?? reports.length,
    }
  },

  async notifyWindowArchive(
    id: string,
    channelIds?: string[],
  ): Promise<{ ok: boolean; report: WindowReport }> {
    if (isDemoMode()) {
      let updated: WindowReport | null = null
      demoWindowArchives = demoWindowArchives.map((r) => {
        if (r.id === id) {
          updated = {
            ...r,
            notifyStatus: 'sent',
            notifyError: undefined,
            updatedAt: new Date().toISOString(),
          }
          return updated
        }
        return r
      })
      if (!updated) {
        throw new ApiError(404, '未找到对应时段归档报告')
      }
      return { ok: true, report: updated }
    }
    return request<{ ok: boolean; report: WindowReport }>(
      `/api/admin/reports/windows/archives/${encodeURIComponent(id)}/notify`,
      {
        method: 'POST',
        body: JSON.stringify(channelIds && channelIds.length > 0 ? { channelIds } : {}),
      },
    )
  },

  async deleteWindowArchive(id: string): Promise<void> {
    if (isDemoMode()) {
      demoWindowArchives = demoWindowArchives.filter((r) => r.id !== id)
      return
    }
    await request(`/api/admin/reports/windows/archives/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
  },

  /* ----------------------------- Admin GeoIP ----------------------------- */

  async getGeoStatus(): Promise<GeoDBStatus> {
    if (isDemoMode()) return DEMO_GEO_STATUS
    return request<GeoDBStatus>('/api/admin/geo/status')
  },

  async downloadGeoDBs(
    target: 'all' | 'country' | 'asn' | 'qqwry' = 'all',
  ): Promise<GeoDBStatus> {
    if (isDemoMode()) return DEMO_GEO_STATUS
    const res = await request<{ ok: boolean; status: GeoDBStatus }>(
      '/api/admin/geo/download',
      {
        method: 'POST',
        body: JSON.stringify({ target }),
      },
    )
    return res.status
  },

  async uploadGeoDB(
    kind: 'country' | 'asn' | 'qqwry',
    file: File,
  ): Promise<GeoDBStatus> {
    if (isDemoMode()) return DEMO_GEO_STATUS
    const fd = new FormData()
    fd.append('kind', kind)
    fd.append('file', file)
    const res = await request<{ ok: boolean; status: GeoDBStatus }>(
      '/api/admin/geo/upload',
      {
        method: 'POST',
        body: fd,
      },
    )
    return res.status
  },

  /* -------------------------- Admin Maintenance -------------------------- */

  async clearHistoryData(
    scope: 'all' | 'metrics' | 'traces' | 'alerts' | 'reports' | 'host_metrics' = 'all',
  ): Promise<{
    ok: boolean
    scope: string
    deleted: Record<string, number>
    dbStats?: DBStats
  }> {
    if (isDemoMode()) {
      const deleted: Record<string, number> = {}
      if (scope === 'all' || scope === 'metrics') {
        deleted.probe_samples = demoDbStats.rawSampleCount
        deleted.probe_rollup_5m = demoDbStats.rollup5mCount
        deleted.probe_rollup_1h = demoDbStats.rollup1hCount
        deleted.ingested_batches = demoDbStats.rawSampleCount > 0 ? 1240 : 0
        demoDbStats.rawSampleCount = 0
        demoDbStats.rollup5mCount = 0
        demoDbStats.rollup1hCount = 0
      }
      if (scope === 'all' || scope === 'traces') {
        deleted.traceroute_snapshots = demoDbStats.traceSnapshotCount
        demoDbStats.traceSnapshotCount = 0
      }
      if (scope === 'all' || scope === 'host_metrics') {
        deleted.host_metrics = demoDbStats.hostMetricCount
        demoDbStats.hostMetricCount = 0
      }
      if (scope === 'all' || scope === 'alerts') {
        deleted.alert_events = demoDbStats.alertEventCount
        demoDbStats.alertEventCount = 0
      }
      if (scope === 'all' || scope === 'reports') {
        deleted.window_reports = demoDbStats.windowReportCount ?? demoWindowArchives.length
        demoDbStats.windowReportCount = 0
        demoWindowArchives = []
      }
      const remainingRows =
        demoDbStats.rawSampleCount +
        demoDbStats.rollup5mCount +
        demoDbStats.rollup1hCount +
        demoDbStats.traceSnapshotCount +
        demoDbStats.hostMetricCount +
        demoDbStats.alertEventCount +
        (demoDbStats.windowReportCount ?? 0)
      demoDbStats.fileSizeBytes = Math.max(524_288, remainingRows * 92)
      return {
        ok: true,
        scope,
        deleted,
        dbStats: { ...demoDbStats },
      }
    }
    return request<{
      ok: boolean
      scope: string
      deleted: Record<string, number>
      dbStats?: DBStats
    }>('/api/admin/maintenance/clear-history', {
      method: 'POST',
      body: JSON.stringify({ scope }),
    })
  },

  async forceRefreshTopology(): Promise<{
    ok: boolean
    serverCount: number
    localTriggered: boolean
    remoteDispatched: number
    probeNodeIds: string[]
  }> {
    if (isDemoMode()) {
      const enabledCount = demoServers.filter((s) => s.enabled).length
      const onlineProbes = demoNodes.filter(
        (n) => n.role !== 'agent' && n.status === 'online',
      )
      const remoteProbes = onlineProbes.filter((n) => n.role !== 'center')
      return {
        ok: true,
        serverCount: enabledCount,
        localTriggered: demoSettings.centerProbeEnabled,
        remoteDispatched: enabledCount * remoteProbes.length,
        probeNodeIds: onlineProbes.map((p) => p.id),
      }
    }
    return request<{
      ok: boolean
      serverCount: number
      localTriggered: boolean
      remoteDispatched: number
      probeNodeIds: string[]
    }>('/api/admin/maintenance/refresh-topology', {
      method: 'POST',
    })
  },

  async forceRefreshGeoData(redownload = false): Promise<{
    ok: boolean
    redownloaded: boolean
    updatedTraces: number
    updatedNodes: number
    centerPublicIp?: string
    geoStatus: GeoDBStatus
  }> {
    if (isDemoMode()) {
      const nowIso = new Date().toISOString()
      const centerNode = demoNodes.find((n) => n.id === 'center')
      return {
        ok: true,
        redownloaded: redownload,
        updatedTraces: demoDbStats.traceSnapshotCount || 128,
        updatedNodes: demoNodes.filter((n) => Boolean(n.publicIp)).length,
        centerPublicIp: centerNode?.publicIp ?? '101.88.24.19',
        geoStatus: {
          ...DEMO_GEO_STATUS,
          countryUpdatedAt: nowIso,
          asnUpdatedAt: nowIso,
          qqwryUpdatedAt: nowIso,
        },
      }
    }
    return request<{
      ok: boolean
      redownloaded: boolean
      updatedTraces: number
      updatedNodes: number
      centerPublicIp?: string
      geoStatus: GeoDBStatus
    }>('/api/admin/maintenance/refresh-geo', {
      method: 'POST',
      body: JSON.stringify({ redownload }),
    })
  },

  /* ----------------------- Admin Backup & Restore ------------------------ */

  async listBackups(): Promise<BackupListResponse> {
    if (isDemoMode()) {
      const totalSizeBytes = demoBackups.reduce((acc, b) => acc + b.sizeBytes, 0)
      return {
        backups: demoBackups.map((b) => ({ ...b, counts: { ...b.counts } })),
        totalSizeBytes,
        backupDir: './data/backups (演示模式)',
      }
    }
    return request<BackupListResponse>('/api/admin/backups')
  },

  async createBackup(
    scope: BackupScope = 'full',
    note = '',
  ): Promise<{ ok: boolean; backup: BackupRecord }> {
    if (isDemoMode()) {
      const now = new Date()
      const stamp = now.toISOString().replace(/[-:T]/g, '').slice(0, 14)
      const id = `owncore-backup-${scope}-${stamp}-demo.db.gz`
      const rec: BackupRecord = {
        id,
        filename: id,
        scope,
        format: 'sqlite+gzip',
        note: note.trim() || undefined,
        appVersion: '1.0.6',
        schemaVersion: 3,
        siteName: demoSettings.siteName,
        sizeBytes: scope === 'config' ? 42_600 : Math.max(512_000, Math.round(demoDbStats.fileSizeBytes * 0.18)),
        uncompressedBytes: scope === 'config' ? 184_320 : demoDbStats.fileSizeBytes,
        sha256: 'demo' + stamp.padEnd(60, '0'),
        createdAt: now.toISOString(),
        counts: {
          servers: demoServers.length,
          nodes: demoNodes.length,
          alertRules: demoRules.length,
          alertChannels: demoChannels.length,
          reportWindows: demoReportWindows.length,
          rawSamples: scope === 'config' ? 0 : demoDbStats.rawSampleCount,
          rollup5m: scope === 'config' ? 0 : demoDbStats.rollup5mCount,
          rollup1h: scope === 'config' ? 0 : demoDbStats.rollup1hCount,
          traceSnapshots: scope === 'config' ? 0 : demoDbStats.traceSnapshotCount,
          hostMetrics: scope === 'config' ? 0 : demoDbStats.hostMetricCount,
          alertEvents: scope === 'config' ? 0 : demoDbStats.alertEventCount,
          windowReports: scope === 'config' ? 0 : (demoDbStats.windowReportCount ?? demoWindowArchives.length),
          adminUsers: 1,
        },
      }
      demoBackups = [rec, ...demoBackups]
      return { ok: true, backup: rec }
    }
    return request<{ ok: boolean; backup: BackupRecord }>('/api/admin/backups', {
      method: 'POST',
      body: JSON.stringify({ scope, note }),
    })
  },

  getBackupExportUrl(scope: BackupScope = 'full'): string {
    return `/api/admin/backups/export?scope=${encodeURIComponent(scope)}`
  },

  getBackupDownloadUrl(id: string): string {
    return `/api/admin/backups/${encodeURIComponent(id)}/download`
  },

  async deleteBackup(id: string): Promise<{ ok: boolean; id: string }> {
    if (isDemoMode()) {
      demoBackups = demoBackups.filter((b) => b.id !== id)
      return { ok: true, id }
    }
    return request<{ ok: boolean; id: string }>(
      `/api/admin/backups/${encodeURIComponent(id)}`,
      { method: 'DELETE' },
    )
  },

  async inspectBackupFile(file: File): Promise<BackupInspectResult> {
    if (isDemoMode()) {
      const lower = file.name.toLowerCase()
      if (!lower.endsWith('.db.gz') && !lower.endsWith('.db') && !lower.endsWith('.sqlite') && !lower.endsWith('.sqlite3')) {
        throw new ApiError(400, '不支持的文件格式（请上传 .db.gz 或 SQLite .db 文件）')
      }
      return {
        valid: true,
        format: lower.endsWith('.gz') ? 'sqlite+gzip' : 'sqlite',
        scope: lower.includes('config') ? 'config' : 'full',
        appVersion: '1.0.6',
        schemaVersion: 3,
        siteName: demoSettings.siteName,
        note: '演示模式上传预览',
        createdAt: new Date().toISOString(),
        compressedBytes: file.size,
        uncompressedBytes: file.size * 4,
        sha256: 'demo' + 'a'.repeat(60),
        counts: {
          servers: demoServers.length,
          nodes: demoNodes.length,
          alertRules: demoRules.length,
          alertChannels: demoChannels.length,
          reportWindows: demoReportWindows.length,
          rawSamples: lower.includes('config') ? 0 : demoDbStats.rawSampleCount,
          rollup5m: lower.includes('config') ? 0 : demoDbStats.rollup5mCount,
          rollup1h: lower.includes('config') ? 0 : demoDbStats.rollup1hCount,
          traceSnapshots: lower.includes('config') ? 0 : demoDbStats.traceSnapshotCount,
          hostMetrics: lower.includes('config') ? 0 : demoDbStats.hostMetricCount,
          alertEvents: lower.includes('config') ? 0 : demoDbStats.alertEventCount,
          windowReports: lower.includes('config') ? 0 : (demoDbStats.windowReportCount ?? demoWindowArchives.length),
          adminUsers: 1,
        },
      }
    }
    const fd = new FormData()
    fd.append('file', file)
    return request<BackupInspectResult>('/api/admin/backups/inspect', {
      method: 'POST',
      body: fd,
    })
  },

  async restoreFromLocalBackup(
    backupId: string,
    opts: {
      mode: RestoreMode
      preserveAdminAuth: boolean
      createSafetyBackup: boolean
    },
  ): Promise<BackupRestoreResponse> {
    if (isDemoMode()) {
      const target = demoBackups.find((b) => b.id === backupId) ?? demoBackups[0]
      let safetyBackup: BackupRecord | undefined
      if (opts.createSafetyBackup) {
        const created = await api.createBackup('full', '恢复前自动保护快照')
        safetyBackup = { ...created.backup, auto: true }
        demoBackups = [safetyBackup, ...demoBackups.filter((b) => b.id !== safetyBackup?.id)]
      }
      return {
        ok: true,
        mode: opts.mode,
        preserveAdminAuth: opts.preserveAdminAuth,
        reloginRequired: false,
        summary: target?.counts ?? {
          servers: demoServers.length,
          nodes: demoNodes.length,
          alertRules: demoRules.length,
          alertChannels: demoChannels.length,
          reportWindows: demoReportWindows.length,
          rawSamples: demoDbStats.rawSampleCount,
          rollup5m: demoDbStats.rollup5mCount,
          rollup1h: demoDbStats.rollup1hCount,
          traceSnapshots: demoDbStats.traceSnapshotCount,
          hostMetrics: demoDbStats.hostMetricCount,
          alertEvents: demoDbStats.alertEventCount,
          windowReports: demoDbStats.windowReportCount ?? demoWindowArchives.length,
          adminUsers: 1,
        },
        safetyBackup,
        settings: { ...demoSettings },
        dbStats: { ...demoDbStats },
      }
    }
    return request<BackupRestoreResponse>('/api/admin/backups/restore', {
      method: 'POST',
      body: JSON.stringify({
        backupId,
        mode: opts.mode,
        preserveAdminAuth: opts.preserveAdminAuth,
        createSafetyBackup: opts.createSafetyBackup,
      }),
    })
  },

  async restoreFromUploadedFile(
    file: File,
    opts: {
      mode: RestoreMode
      preserveAdminAuth: boolean
      createSafetyBackup: boolean
    },
  ): Promise<BackupRestoreResponse> {
    if (isDemoMode()) {
      const insp = await api.inspectBackupFile(file)
      let safetyBackup: BackupRecord | undefined
      if (opts.createSafetyBackup) {
        const created = await api.createBackup('full', '恢复前自动保护快照')
        safetyBackup = { ...created.backup, auto: true }
        demoBackups = [safetyBackup, ...demoBackups.filter((b) => b.id !== safetyBackup?.id)]
      }
      return {
        ok: true,
        mode: opts.mode,
        preserveAdminAuth: opts.preserveAdminAuth,
        reloginRequired: false,
        summary: insp.counts,
        safetyBackup,
        settings: { ...demoSettings },
        dbStats: { ...demoDbStats },
      }
    }
    const fd = new FormData()
    fd.append('file', file)
    fd.append('mode', opts.mode)
    fd.append('preserveAdminAuth', String(opts.preserveAdminAuth))
    fd.append('createSafetyBackup', String(opts.createSafetyBackup))
    return request<BackupRestoreResponse>('/api/admin/backups/restore', {
      method: 'POST',
      body: fd,
    })
  },
}

/* -------------------------------------------------------------------------- */
/* Graceful Reconnecting SSE Stream Client                                    */
/* -------------------------------------------------------------------------- */

export function subscribeLiveStream(
  onEvent: (event: SSEEventPayload) => void,
  onStatusChange?: (connected: boolean) => void,
  privacyActive = false,
): () => void {
  if (
    isDemoMode() ||
    typeof window === 'undefined' ||
    !('EventSource' in window)
  ) {
    onStatusChange?.(isDemoMode())
    return () => {}
  }

  let closed = false
  let es: EventSource | null = null
  let retryTimer: number | null = null
  let retryMs = 2000

  const handleNamed = (type: string) => (ev: MessageEvent) => {
    try {
      const data = ev.data ? JSON.parse(ev.data) : undefined
      onEvent({ type, data, timestamp: Date.now() })
    } catch {
      onEvent({ type, data: ev.data, timestamp: Date.now() })
    }
  }

  const connect = () => {
    if (closed) return
    const streamUrl =
      privacyActive || clientPrivacyTransport
        ? '/api/stream?privacy=1'
        : '/api/stream'
    es = new EventSource(streamUrl, { withCredentials: true })

    es.onopen = () => {
      retryMs = 2000
      onStatusChange?.(true)
    }

    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data) as SSEEventPayload
        onEvent(parsed)
      } catch {
        onEvent({ type: 'message', data: ev.data, timestamp: Date.now() })
      }
    }

    const eventTypes = [
      'connected',
      'probe_update',
      'host_metric',
      'node_status',
      'alert_event',
      'settings_update',
    ]
    for (const et of eventTypes) {
      es.addEventListener(et, handleNamed(et) as EventListener)
    }

    es.onerror = () => {
      onStatusChange?.(false)
      es?.close()
      es = null
      if (!closed) {
        retryTimer = window.setTimeout(() => {
          retryMs = Math.min(30000, Math.round(retryMs * 1.6))
          connect()
        }, retryMs)
      }
    }
  }

  connect()

  return () => {
    closed = true
    if (retryTimer !== null) window.clearTimeout(retryTimer)
    es?.close()
  }
}
