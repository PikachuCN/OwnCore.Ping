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
  BatchDeleteServersResponse,
  BatchTraceServersResponse,
  BatchUpdateServersResponse,
  BootstrapResponse,
  CreateNodeResponse,
  DashboardMonitorResponse,
  DashboardOverviewResponse,
  DayTypeFilter,
  DBCompactResult,
  DBStats,
  GeoDBStatus,
  GlassTuning,
  MonitorNode,
  ReportRange,
  ReportTimeWindow,
  ReportWindowsResponse,
  ResolvedAppearanceState,
  RestoreMode,
  RotateTokenResponse,
  ServerBatchPatch,
  ServerDetailView,
  ServerTarget,
  SkinExportRequest,
  SkinPackage,
  SSEEventPayload,
  StabilitySummary,
  SurfaceMaterial,
  SystemSettings,
  TimeRange,
  TimeWindowAnalysis,
  UninstallNodeResponse,
  WindowArchivesResponse,
  WindowReport,
} from '../types/api'
import {
  BUILTIN_SKIN_PACKAGES,
  createInitialAppearanceState,
  DEFAULT_SKIN_ID,
  normalizeGlassTuning,
  normalizeSurfaceMaterial,
  toSkinSummary,
} from '../utils/appearance'
import { isPrivateIPv4OrV6, normalizeCountryCode } from '../utils/geoCoords'
import { resolveIcpUrl, sanitizeFilingText } from '../utils/icp'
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

let demoAppearancePackages: SkinPackage[] = BUILTIN_SKIN_PACKAGES.map((p) => ({
  ...p,
  manifest: {
    ...p.manifest,
    dark: p.manifest.dark ? { ...p.manifest.dark } : undefined,
    light: p.manifest.light ? { ...p.manifest.light } : undefined,
  },
}))
let demoAppearanceState: ResolvedAppearanceState = {
  ...createInitialAppearanceState(DEFAULT_SKIN_ID, 'solid'),
  skinsDir: './data/skins (演示模式)',
  wallpapersDir: './data/wallpapers (演示模式)',
}

function syncDemoAppearanceState(): ResolvedAppearanceState {
  const activeId = demoAppearanceState.settings.activeSkinId || DEFAULT_SKIN_ID
  const matched =
    demoAppearancePackages.find((p) => p.manifest.id === activeId) ??
    demoAppearancePackages[0]
  demoAppearanceState = {
    ...demoAppearanceState,
    settings: {
      ...demoAppearanceState.settings,
      activeSkinId: matched.manifest.id,
      surfaceMaterial: normalizeSurfaceMaterial(
        demoAppearanceState.settings.surfaceMaterial,
      ),
      customWallpaper: {
        shared: demoAppearanceState.settings.customWallpaper?.shared ?? '',
        dark: demoAppearanceState.settings.customWallpaper?.dark ?? '',
        light: demoAppearanceState.settings.customWallpaper?.light ?? '',
        separateByTheme: Boolean(
          demoAppearanceState.settings.customWallpaper?.separateByTheme,
        ),
      },
      glass: normalizeGlassTuning(demoAppearanceState.settings.glass),
    },
    skins: demoAppearancePackages.map(toSkinSummary),
    activeSkin: matched,
  }
  return {
    ...demoAppearanceState,
    settings: {
      ...demoAppearanceState.settings,
      customWallpaper: { ...demoAppearanceState.settings.customWallpaper },
      glass: demoAppearanceState.settings.glass
        ? { ...demoAppearanceState.settings.glass }
        : undefined,
    },
    skins: [...demoAppearanceState.skins],
  }
}

function parseFilenameFromDisposition(
  header: string | null,
  fallback: string,
): string {
  if (!header) return fallback
  const utf8Match = /filename\*=UTF-8''([^;\r\n]+)/i.exec(header)
  if (utf8Match?.[1]) {
    try {
      return decodeURIComponent(utf8Match[1].trim())
    } catch {
      return utf8Match[1].trim()
    }
  }
  const plainMatch = /filename="([^"]+)"/i.exec(header) || /filename=([^;\r\n]+)/i.exec(header)
  if (plainMatch?.[1]) {
    return plainMatch[1].trim()
  }
  return fallback
}

function triggerBlobDownload(blob: Blob, filename: string): void {
  if (typeof document === 'undefined' || typeof URL === 'undefined') return
  const href = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = href
  link.download = filename
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  window.setTimeout(() => URL.revokeObjectURL(href), 1500)
}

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
        appearance: syncDemoAppearanceState(),
        icpEnabled: Boolean(demoSettings.icpEnabled),
        icpNumber: demoSettings.icpEnabled ? demoSettings.icpNumber : '',
        icpUrl: demoSettings.icpEnabled ? demoSettings.icpUrl : '',
        publicSecurityNumber: demoSettings.icpEnabled
          ? demoSettings.publicSecurityNumber
          : '',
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
      demoSettings = {
        ...settings,
        icpEnabled: Boolean(settings.icpEnabled),
        icpNumber: sanitizeFilingText(settings.icpNumber),
        icpUrl: resolveIcpUrl(settings.icpUrl),
        publicSecurityNumber: sanitizeFilingText(settings.publicSecurityNumber),
      }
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
        hidden: Boolean(payload.hidden),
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
      const updated: ServerTarget = {
        ...payload,
        hidden: Boolean(payload.hidden),
        id,
      }
      demoServers = demoServers.map((s) => (s.id === id ? updated : s))
      return updated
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
          hidden: false,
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

  async batchUpdateServers(
    ids: string[],
    patch: ServerBatchPatch,
  ): Promise<BatchUpdateServersResponse> {
    if (isDemoMode()) {
      const idSet = new Set(ids.map((v) => v.trim()).filter(Boolean))
      const cleanProbes = Array.from(
        new Set((patch.probeNodeIds ?? []).map((v) => v.trim()).filter(Boolean)),
      )
      const cleanTags = Array.from(
        new Set((patch.tags ?? []).map((v) => v.trim()).filter(Boolean)),
      )
      const removeSet = new Set(cleanTags)
      const updated: ServerTarget[] = []
      const nowIso = new Date().toISOString()

      demoServers = demoServers.map((srv) => {
        if (!idSet.has(srv.id)) return srv
        const next: ServerTarget = {
          ...srv,
          groupName:
            patch.groupName !== undefined
              ? patch.groupName.trim()
              : srv.groupName,
          tcpPort:
            patch.tcpPort !== undefined &&
            patch.tcpPort >= 1 &&
            patch.tcpPort <= 65535
              ? patch.tcpPort
              : srv.tcpPort,
          enableTcp:
            patch.enableTcp !== undefined ? patch.enableTcp : srv.enableTcp,
          enableIcmp:
            patch.enableIcmp !== undefined ? patch.enableIcmp : srv.enableIcmp,
          enableTrace:
            patch.enableTrace !== undefined
              ? patch.enableTrace
              : srv.enableTrace,
          enableHttp:
            patch.enableHttp !== undefined ? patch.enableHttp : srv.enableHttp,
          enabled: patch.enabled !== undefined ? patch.enabled : srv.enabled,
          hidden:
            patch.hidden !== undefined
              ? Boolean(patch.hidden)
              : Boolean(srv.hidden),
          probeNodeIds: patch.setProbeNodeIds
            ? [...cleanProbes]
            : [...(srv.probeNodeIds ?? [])],
          tags: (() => {
            const cur = Array.from(
              new Set((srv.tags ?? []).map((t) => t.trim()).filter(Boolean)),
            )
            if (patch.tagsMode === 'replace') return [...cleanTags]
            if (patch.tagsMode === 'add') {
              const merged = [...cur]
              for (const t of cleanTags) {
                if (!merged.includes(t)) merged.push(t)
              }
              return merged
            }
            if (patch.tagsMode === 'remove') {
              return cur.filter((t) => !removeSet.has(t))
            }
            return cur
          })(),
          updatedAt: nowIso,
        }
        updated.push(next)
        return next
      })
      return { updated, count: updated.length }
    }
    return request<BatchUpdateServersResponse>('/api/admin/servers/batch/update', {
      method: 'POST',
      body: JSON.stringify({ ids, patch }),
    })
  },

  async batchDeleteServers(ids: string[]): Promise<BatchDeleteServersResponse> {
    if (isDemoMode()) {
      const idSet = new Set(ids.map((v) => v.trim()).filter(Boolean))
      const deletedIds: string[] = []
      demoServers = demoServers.filter((srv) => {
        if (idSet.has(srv.id)) {
          deletedIds.push(srv.id)
          return false
        }
        return true
      })
      return { deleted: true, deletedIds, count: deletedIds.length }
    }
    return request<BatchDeleteServersResponse>('/api/admin/servers/batch/delete', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    })
  },

  async batchTriggerServerTrace(
    ids: string[],
    probeNodeId?: string,
  ): Promise<BatchTraceServersResponse> {
    if (isDemoMode()) {
      const idSet = new Set(ids.map((v) => v.trim()).filter(Boolean))
      const matched = demoServers.filter((s) => idSet.has(s.id))
      const probes = [probeNodeId || 'center']
      return {
        serverCount: matched.length,
        dispatched: matched.length * probes.length,
        probeNodeIds: probes,
      }
    }
    return request<BatchTraceServersResponse>('/api/admin/servers/batch/trace', {
      method: 'POST',
      body: JSON.stringify({
        ids,
        ...(probeNodeId ? { probeNodeId } : {}),
      }),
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

  async uninstallNode(
    id: string,
    options?: { keepData?: boolean; deleteNode?: boolean },
  ): Promise<UninstallNodeResponse> {
    if (isDemoMode()) {
      const target = demoNodes.find((n) => n.id === id)
      if (!target) {
        throw new ApiError(404, '未找到监控节点')
      }
      if (target.status !== 'online') {
        throw new ApiError(
          409,
          '节点当前处于离线状态，无法下发远程卸载指令，请复制一键卸载代码在被控机执行',
        )
      }
      const isWin = (target.capabilities?.os ?? '').toLowerCase().includes('win')
      const installType = isWin ? 'windows_task' : 'systemd'
      const deleted = Boolean(options?.deleteNode)
      if (deleted) {
        demoNodes = demoNodes.filter((n) => n.id !== id)
      } else {
        demoNodes = demoNodes.map((n) =>
          n.id === id ? { ...n, status: 'offline' } : n,
        )
      }
      return {
        nodeId: id,
        commandId: `demo-uninstall-${Date.now().toString(36)}`,
        accepted: true,
        deleted,
        installType,
        message: isWin
          ? '已接收远程卸载指令，正在注销 Windows 计划任务并清理安装目录（演示模式）'
          : '已接收远程卸载指令，正在停止 systemd 服务并清理安装文件（演示模式）',
      }
    }
    return request<UninstallNodeResponse>(
      `/api/admin/nodes/${encodeURIComponent(id)}/uninstall`,
      {
        method: 'POST',
        body: JSON.stringify({
          keepData: Boolean(options?.keepData),
          deleteNode: Boolean(options?.deleteNode),
        }),
      },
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
      demoDbStats.mainSizeBytes = Math.max(524_288, remainingRows * 92)
      demoDbStats.walSizeBytes = 0
      demoDbStats.freelistCount = 0
      demoDbStats.reclaimableBytes = 0
      demoDbStats.fileSizeBytes = demoDbStats.mainSizeBytes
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

  async compactDatabase(
    mode: 'incremental' | 'full' = 'incremental',
  ): Promise<DBCompactResult> {
    if (isDemoMode()) {
      const beforeSize = demoDbStats.fileSizeBytes
      const beforeWal = demoDbStats.walSizeBytes ?? 0
      const reclaimedPages = demoDbStats.freelistCount ?? 0
      const reclaimedBytes = demoDbStats.reclaimableBytes ?? 0
      demoDbStats.mainSizeBytes = Math.max(
        524_288,
        (demoDbStats.mainSizeBytes ?? beforeSize) - reclaimedBytes,
      )
      demoDbStats.walSizeBytes = 0
      demoDbStats.freelistCount = 0
      demoDbStats.reclaimableBytes = 0
      demoDbStats.fileSizeBytes = demoDbStats.mainSizeBytes
      return {
        ok: true,
        mode,
        durationMs: 18,
        beforeSizeBytes: beforeSize,
        afterSizeBytes: demoDbStats.fileSizeBytes,
        beforeWalBytes: beforeWal,
        afterWalBytes: 0,
        reclaimedPages,
        checkpointLogFrames: beforeWal > 0 ? Math.ceil(beforeWal / 4096) : 0,
        checkpointDoneFrames: beforeWal > 0 ? Math.ceil(beforeWal / 4096) : 0,
        dbStats: { ...demoDbStats },
      }
    }
    return request<DBCompactResult>('/api/admin/maintenance/compact', {
      method: 'POST',
      body: JSON.stringify({ mode }),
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

  /* ----------------------- Admin Appearance & Skins ---------------------- */

  async getAdminAppearance(): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>('/api/admin/appearance')
  },

  async updateSurfaceMaterial(
    surfaceMaterial: SurfaceMaterial,
  ): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      demoAppearanceState = {
        ...demoAppearanceState,
        settings: {
          ...demoAppearanceState.settings,
          surfaceMaterial: normalizeSurfaceMaterial(surfaceMaterial),
        },
      }
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>('/api/admin/appearance/material', {
      method: 'PUT',
      body: JSON.stringify({ surfaceMaterial }),
    })
  },

  async updateGlassTuning(
    tuning: GlassTuning,
  ): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      demoAppearanceState = {
        ...demoAppearanceState,
        settings: {
          ...demoAppearanceState.settings,
          glass: normalizeGlassTuning(tuning),
        },
      }
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>('/api/admin/appearance/glass', {
      method: 'PUT',
      body: JSON.stringify(tuning),
    })
  },

  async selectSkin(
    skinId: string,
    clearCustomWallpaper = true,
  ): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      const id = skinId.trim() || DEFAULT_SKIN_ID
      const pkg = demoAppearancePackages.find((p) => p.manifest.id === id)
      if (!pkg) {
        throw new ApiError(404, `未找到指定皮肤 "${id}"`)
      }
      const nextSettings = { ...demoAppearanceState.settings }
      nextSettings.activeSkinId = pkg.manifest.id
      if (clearCustomWallpaper) {
        nextSettings.useCustomWallpaper = false
      }
      if (!nextSettings.useCustomWallpaper) {
        const skinGlass = pkg.manifest.dark?.glass ?? pkg.manifest.light?.glass
        if (skinGlass) {
          nextSettings.glass = normalizeGlassTuning(skinGlass)
        }
      }
      if (
        pkg.manifest.id !== DEFAULT_SKIN_ID &&
        normalizeSurfaceMaterial(nextSettings.surfaceMaterial) === 'solid'
      ) {
        const pref = normalizeSurfaceMaterial(pkg.manifest.preferredMaterial)
        nextSettings.surfaceMaterial = pref === 'solid' ? 'glass' : pref
      }
      demoAppearanceState = {
        ...demoAppearanceState,
        settings: nextSettings,
      }
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>('/api/admin/appearance/skin/select', {
      method: 'POST',
      body: JSON.stringify({ skinId, clearCustomWallpaper }),
    })
  },

  async uploadWallpaper(
    slot: 'shared' | 'dark' | 'light',
    file: File,
  ): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      const objUrl = URL.createObjectURL(file)
      const wp = {
        shared: demoAppearanceState.settings.customWallpaper?.shared ?? '',
        dark: demoAppearanceState.settings.customWallpaper?.dark ?? '',
        light: demoAppearanceState.settings.customWallpaper?.light ?? '',
        separateByTheme: Boolean(
          demoAppearanceState.settings.customWallpaper?.separateByTheme,
        ),
      }
      let sharedUrl = demoAppearanceState.customWallpaperSharedUrl
      let darkUrl = demoAppearanceState.customWallpaperDarkUrl
      let lightUrl = demoAppearanceState.customWallpaperLightUrl
      if (slot === 'dark') {
        wp.dark = file.name
        wp.separateByTheme = true
        darkUrl = objUrl
      } else if (slot === 'light') {
        wp.light = file.name
        wp.separateByTheme = true
        lightUrl = objUrl
      } else {
        wp.shared = file.name
        wp.separateByTheme = false
        sharedUrl = objUrl
      }
      const currentMat = normalizeSurfaceMaterial(
        demoAppearanceState.settings.surfaceMaterial,
      )
      demoAppearanceState = {
        ...demoAppearanceState,
        settings: {
          ...demoAppearanceState.settings,
          customWallpaper: wp,
          useCustomWallpaper: true,
          surfaceMaterial: currentMat === 'solid' ? 'glass' : currentMat,
        },
        customWallpaperSharedUrl: sharedUrl,
        customWallpaperDarkUrl: darkUrl,
        customWallpaperLightUrl: lightUrl,
      }
      return syncDemoAppearanceState()
    }
    const fd = new FormData()
    fd.append('slot', slot)
    fd.append('file', file)
    return request<ResolvedAppearanceState>('/api/admin/appearance/wallpaper', {
      method: 'POST',
      body: fd,
    })
  },

  async clearWallpaper(
    slot: 'all' | 'shared' | 'dark' | 'light',
  ): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      const wp = {
        shared: demoAppearanceState.settings.customWallpaper?.shared ?? '',
        dark: demoAppearanceState.settings.customWallpaper?.dark ?? '',
        light: demoAppearanceState.settings.customWallpaper?.light ?? '',
        separateByTheme: Boolean(
          demoAppearanceState.settings.customWallpaper?.separateByTheme,
        ),
      }
      let sharedUrl = demoAppearanceState.customWallpaperSharedUrl
      let darkUrl = demoAppearanceState.customWallpaperDarkUrl
      let lightUrl = demoAppearanceState.customWallpaperLightUrl
      if (slot === 'shared') {
        wp.shared = ''
        sharedUrl = undefined
      } else if (slot === 'dark') {
        wp.dark = ''
        darkUrl = undefined
      } else if (slot === 'light') {
        wp.light = ''
        lightUrl = undefined
      } else {
        wp.shared = ''
        wp.dark = ''
        wp.light = ''
        sharedUrl = undefined
        darkUrl = undefined
        lightUrl = undefined
      }
      const hasAny = Boolean(wp.shared || wp.dark || wp.light)
      demoAppearanceState = {
        ...demoAppearanceState,
        settings: {
          ...demoAppearanceState.settings,
          customWallpaper: wp,
          useCustomWallpaper: hasAny
            ? demoAppearanceState.settings.useCustomWallpaper
            : false,
        },
        customWallpaperSharedUrl: sharedUrl,
        customWallpaperDarkUrl: darkUrl,
        customWallpaperLightUrl: lightUrl,
      }
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>(
      `/api/admin/appearance/wallpaper?slot=${encodeURIComponent(slot)}`,
      { method: 'DELETE' },
    )
  },

  async setSeparateThemeWallpapers(
    separateByTheme: boolean,
  ): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      const wp = {
        shared: demoAppearanceState.settings.customWallpaper?.shared ?? '',
        dark: demoAppearanceState.settings.customWallpaper?.dark ?? '',
        light: demoAppearanceState.settings.customWallpaper?.light ?? '',
        separateByTheme,
      }
      let sharedUrl = demoAppearanceState.customWallpaperSharedUrl
      let darkUrl = demoAppearanceState.customWallpaperDarkUrl
      let lightUrl = demoAppearanceState.customWallpaperLightUrl
      if (separateByTheme && wp.shared) {
        if (!wp.dark) {
          wp.dark = wp.shared
          darkUrl = sharedUrl
        }
        if (!wp.light) {
          wp.light = wp.shared
          lightUrl = sharedUrl
        }
      }
      if (!separateByTheme && !wp.shared) {
        if (wp.dark) {
          wp.shared = wp.dark
          sharedUrl = darkUrl
        } else if (wp.light) {
          wp.shared = wp.light
          sharedUrl = lightUrl
        }
      }
      demoAppearanceState = {
        ...demoAppearanceState,
        settings: {
          ...demoAppearanceState.settings,
          customWallpaper: wp,
        },
        customWallpaperSharedUrl: sharedUrl,
        customWallpaperDarkUrl: darkUrl,
        customWallpaperLightUrl: lightUrl,
      }
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>(
      '/api/admin/appearance/wallpaper/separate',
      {
        method: 'PUT',
        body: JSON.stringify({ separateByTheme }),
      },
    )
  },

  async reloadSkins(): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>('/api/admin/appearance/skins/reload', {
      method: 'POST',
    })
  },

  async importSkinZip(file: File): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      if (!file.name.toLowerCase().endsWith('.zip')) {
        throw new ApiError(400, '仅支持导入 .zip 格式的皮肤插件包')
      }
      const slug =
        file.name
          .replace(/\.zip$/i, '')
          .toLowerCase()
          .replace(/[^a-z0-9-]+/g, '-')
          .replace(/^-+|-+$/g, '') || `imported-${Date.now().toString(36)}`
      const pkg: SkinPackage = {
        builtin: false,
        hasCustomCss: true,
        installedAt: new Date().toISOString(),
        manifest: {
          schemaVersion: 1,
          id: slug,
          name: file.name.replace(/\.zip$/i, '') || '导入皮肤包',
          version: '1.0.0',
          author: '演示导入',
          description: '在演示模式下模拟导入的外部皮肤插件包。',
          preferredTheme: 'auto',
          preferredMaterial: 'glass',
          dark: {
            accentColor: '#6366f1',
            backdropCss:
              'radial-gradient(ellipse 65% 55% at 18% 16%, rgba(99, 102, 241, 0.42) 0%, transparent 70%), radial-gradient(ellipse 60% 52% at 84% 82%, rgba(236, 72, 153, 0.28) 0%, transparent 72%), linear-gradient(155deg, #0b0a18 0%, #110f24 100%)',
          },
          light: {
            accentColor: '#4f46e5',
            backdropCss:
              'radial-gradient(ellipse 65% 55% at 18% 16%, rgba(129, 140, 248, 0.36) 0%, transparent 70%), radial-gradient(ellipse 60% 52% at 84% 82%, rgba(244, 114, 182, 0.24) 0%, transparent 72%), linear-gradient(155deg, #f5f3ff 0%, #eef2ff 100%)',
          },
        },
      }
      demoAppearancePackages = [
        ...demoAppearancePackages.filter((p) => p.manifest.id !== slug),
        pkg,
      ]
      return api.selectSkin(slug, true)
    }
    const fd = new FormData()
    fd.append('file', file)
    return request<ResolvedAppearanceState>('/api/admin/appearance/skins/import', {
      method: 'POST',
      body: fd,
    })
  },

  async exportCurrentAsSkin(
    req: SkinExportRequest,
  ): Promise<{ filename: string; blob: Blob }> {
    const safeSlug =
      (req.id || req.name || 'owncore-skin')
        .trim()
        .toLowerCase()
        .replace(/[^a-z0-9-]+/g, '-')
        .replace(/^-+|-+$/g, '') || 'owncore-skin'
    const fallbackName = `${safeSlug}.zip`

    if (isDemoMode()) {
      const payload = JSON.stringify(
        {
          note: '演示模式导出的皮肤配置清单预览',
          request: req,
          settings: demoAppearanceState.settings,
        },
        null,
        2,
      )
      const blob = new Blob([payload], { type: 'application/json' })
      triggerBlobDownload(blob, `${safeSlug}-demo-manifest.json`)
      return { filename: `${safeSlug}-demo-manifest.json`, blob }
    }

    const resp = await fetch('/api/admin/appearance/skins/export', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(req),
    })
    if (!resp.ok) {
      const text = await resp.text()
      let msg = `导出皮肤包失败 (${resp.status})`
      if (text) {
        try {
          const obj = JSON.parse(text) as { error?: unknown }
          if (obj?.error) msg = String(obj.error)
        } catch {
          if (text.trim()) msg = text.trim()
        }
      }
      throw new ApiError(resp.status, msg)
    }
    const blob = await resp.blob()
    const filename = parseFilenameFromDisposition(
      resp.headers.get('Content-Disposition'),
      fallbackName,
    )
    triggerBlobDownload(blob, filename)
    return { filename, blob }
  },

  async createSampleSkinTemplate(): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      const sampleId = 'sample-liquid-skin'
      if (!demoAppearancePackages.some((p) => p.manifest.id === sampleId)) {
        demoAppearancePackages = [
          ...demoAppearancePackages,
          {
            builtin: false,
            hasCustomCss: true,
            installedAt: new Date().toISOString(),
            manifest: {
              schemaVersion: 1,
              id: sampleId,
              name: '液态蓝雾示例皮肤',
              version: '1.0.0',
              author: 'OwnCore.Ping Template',
              description:
                '可编辑的声明式皮肤插件示例模板，包含 skin.json 与受沙箱净化的 theme.css。',
              preferredTheme: 'auto',
              preferredMaterial: 'glass',
              dark: {
                accentColor: '#38bdf8',
                cardRadiusPx: 18,
                backdropCss:
                  'radial-gradient(ellipse 68% 54% at 15% 15%, rgba(56, 189, 248, 0.36) 0%, transparent 70%), radial-gradient(ellipse 58% 52% at 85% 84%, rgba(99, 102, 241, 0.32) 0%, transparent 72%), linear-gradient(160deg, #060c18 0%, #0a1426 100%)',
              },
              light: {
                accentColor: '#0284c7',
                cardRadiusPx: 18,
                backdropCss:
                  'radial-gradient(ellipse 68% 54% at 15% 15%, rgba(125, 211, 252, 0.42) 0%, transparent 70%), radial-gradient(ellipse 58% 52% at 85% 84%, rgba(165, 180, 252, 0.36) 0%, transparent 72%), linear-gradient(160deg, #f0f9ff 0%, #e0f2fe 100%)',
              },
            },
          },
        ]
      }
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>('/api/admin/appearance/skins/sample', {
      method: 'POST',
    })
  },

  async deleteSkin(skinId: string): Promise<ResolvedAppearanceState> {
    if (isDemoMode()) {
      const target = demoAppearancePackages.find((p) => p.manifest.id === skinId)
      if (!target) {
        throw new ApiError(404, '未找到已安装的外部皮肤')
      }
      if (target.builtin) {
        throw new ApiError(400, '内置皮肤不可卸载')
      }
      demoAppearancePackages = demoAppearancePackages.filter(
        (p) => p.manifest.id !== skinId,
      )
      if (demoAppearanceState.settings.activeSkinId === skinId) {
        demoAppearanceState = {
          ...demoAppearanceState,
          settings: {
            ...demoAppearanceState.settings,
            activeSkinId: DEFAULT_SKIN_ID,
          },
        }
      }
      return syncDemoAppearanceState()
    }
    return request<ResolvedAppearanceState>(
      `/api/admin/appearance/skins/${encodeURIComponent(skinId)}`,
      { method: 'DELETE' },
    )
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
      'appearance_update',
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
