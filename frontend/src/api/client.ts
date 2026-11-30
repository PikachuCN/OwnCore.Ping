import type {
  AdminSettingsResponse,
  AgentHistoryResponse,
  AgentsListResponse,
  AlertChannel,
  AlertEvent,
  AlertRule,
  BootstrapResponse,
  CreateNodeResponse,
  DashboardMonitorResponse,
  DashboardOverviewResponse,
  GeoDBStatus,
  MonitorNode,
  ReportRange,
  RotateTokenResponse,
  ServerDetailView,
  ServerTarget,
  SSEEventPayload,
  StabilitySummary,
  SystemSettings,
  TimeRange,
} from '../types/api'
import {
  DEMO_ALERT_CHANNELS,
  DEMO_ALERT_EVENTS,
  DEMO_ALERT_RULES,
  DEMO_DB_STATS,
  DEMO_GEO_STATUS,
  DEMO_NODES,
  DEMO_SETTINGS,
  getDemoAgentHistory,
  getDemoAgents,
  getDemoBootstrap,
  getDemoMonitor,
  getDemoOverview,
  getDemoReport,
  getDemoServerDetail,
} from './demoData'

export function isDemoMode(): boolean {
  if (typeof window === 'undefined') return false
  const params = new URLSearchParams(window.location.search)
  return params.get('demo') === '1'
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
let demoNodes: MonitorNode[] = [...DEMO_NODES]
let demoServers: ServerTarget[] = getDemoOverview('all').servers.map((s) => ({
  ...s.server,
}))
let demoRules: AlertRule[] = [...DEMO_ALERT_RULES]
let demoChannels: AlertChannel[] = [...DEMO_ALERT_CHANNELS]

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
  ): Promise<DashboardMonitorResponse> {
    if (isDemoMode()) return getDemoMonitor(probeId, range, serverId)
    const params = new URLSearchParams({ probeId, range })
    if (serverId) params.set('serverId', serverId)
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
    return `/api/dashboard/report/export?probeId=${encodeURIComponent(probeId)}&range=${encodeURIComponent(range)}&format=${format}`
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
    if (isDemoMode()) return { settings: demoSettings, dbStats: DEMO_DB_STATS }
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

  /* ----------------------------- Admin GeoIP ----------------------------- */

  async getGeoStatus(): Promise<GeoDBStatus> {
    if (isDemoMode()) return DEMO_GEO_STATUS
    return request<GeoDBStatus>('/api/admin/geo/status')
  },

  async downloadGeoDBs(
    target: 'all' | 'country' | 'asn' = 'all',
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

  async uploadGeoDB(kind: 'country' | 'asn', file: File): Promise<GeoDBStatus> {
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
}

/* -------------------------------------------------------------------------- */
/* Graceful Reconnecting SSE Stream Client                                    */
/* -------------------------------------------------------------------------- */

export function subscribeLiveStream(
  onEvent: (event: SSEEventPayload) => void,
  onStatusChange?: (connected: boolean) => void,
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
    es = new EventSource('/api/stream', { withCredentials: true })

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
