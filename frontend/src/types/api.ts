export type ThemeMode = 'dark' | 'light'

export type DashboardTab = 'topology' | 'monitor' | 'agents' | 'report'
export type AdminTab =
  | 'control'
  | 'servers'
  | 'nodes'
  | 'alerts'
  | 'window-reports'
  | 'appearance'
  | 'system'
export type TimeRange = '1h' | '6h' | '24h' | '7d' | '30d'
export type ReportRange = '24h' | '7d' | '30d'
export type DayTypeFilter = 'all' | 'weekday' | 'weekend'
export type DeltaSeverity = 'stable' | 'elevated' | 'degraded' | 'improved'
export type WindowProbeScope = 'all_aggregate' | 'all_and_each' | 'custom'

export interface ToastItem {
  id: string
  type: 'info' | 'success' | 'warning' | 'error'
  title: string
  detail?: string
}

export interface GeoDBStatus {
  geoDir: string
  countryLoaded: boolean
  countryPath?: string
  countrySize: number
  countryUpdatedAt?: string
  asnLoaded: boolean
  asnPath?: string
  asnSize: number
  asnUpdatedAt?: string
  qqwryLoaded?: boolean
  qqwryPath?: string
  qqwrySize?: number
  qqwryUpdatedAt?: string
  qqwryVersion?: string
  qqwryRecordCount?: number
  usingFallback: boolean
  message?: string
}

export interface GeoInfo {
  ip?: string
  countryCode?: string
  countryName?: string
  city?: string
  latitude?: number
  longitude?: number
  asn?: number
  org?: string
  carrierTag?: string
  isPrivate?: boolean
}

export interface SystemSettings {
  siteName: string
  monitoringEnabled: boolean
  centerProbeEnabled: boolean
  centerName: string
  centerRegionCode: string
  centerRegionName: string
  centerLatitude: number
  centerLongitude: number
  probeIntervalSec: number
  samplesPerRound: number
  timeoutSec: number
  routeCheckEvery: number
  maxTraceHops: number
  concurrency: number
  hostMetricIntervalSec: number
  rawRetentionHours: number
  rollup5mRetentionDays: number
  rollup1hRetentionDays: number
  requireLogin: boolean
  guestPrivacyMode: boolean
  geoDir: string
  windowReportEnabled?: boolean
  reportTimezone?: string
  icpEnabled: boolean
  icpNumber: string
  icpUrl: string
  publicSecurityNumber: string
}

export interface NodeCapabilities {
  icmpMode?: string
  traceMode?: string
  canIcmp: boolean
  canTrace: boolean
  canHttp: boolean
  canHostMetrics: boolean
  os?: string
  arch?: string
  spoolPending?: number
  spoolBytes?: number
}

export interface HostMeta {
  hostname?: string
  os?: string
  platform?: string
  platformVersion?: string
  kernelVersion?: string
  arch?: string
  cpuModel?: string
  cpuCores?: number
  cpuThreads?: number
  memTotal?: number
  swapTotal?: number
  diskTotal?: number
}

export interface HostMetric {
  id?: number
  nodeId: string
  tsUnix: number
  timestamp?: string
  cpuPct: number
  load1: number
  load5: number
  load15: number
  memUsed: number
  memTotal: number
  swapUsed: number
  swapTotal: number
  diskUsed: number
  diskTotal: number
  netRxBps: number
  netTxBps: number
  netRxTotal: number
  netTxTotal: number
  tcpConns: number
  uptimeSec: number
}

export interface MonitorNode {
  id: string
  name: string
  role: 'center' | 'probe' | 'agent' | 'both'
  regionCode?: string
  regionName?: string
  latitude: number
  longitude: number
  publicIp?: string
  publicIpGeo?: GeoInfo
  status: 'online' | 'offline'
  version?: string
  capabilities: NodeCapabilities
  hostMeta?: HostMeta
  latestHostMetric?: HostMetric
  lastSeenAt?: string
  lastSeenUnix?: number
  createdAt?: string
  updatedAt?: string
}

export interface ServerTarget {
  id: string
  name: string
  groupName?: string
  host: string
  tcpPort: number
  httpUrl?: string
  enableTcp: boolean
  enableIcmp: boolean
  enableTrace: boolean
  enableHttp: boolean
  probeNodeIds: string[]
  boundAgentId?: string
  enabled: boolean
  hidden?: boolean
  sortOrder: number
  tags: string[]
  createdAt?: string
  updatedAt?: string
}

export type ServerBatchTagsMode = '' | 'replace' | 'add' | 'remove'

export interface ServerBatchPatch {
  groupName?: string
  tcpPort?: number
  enableTcp?: boolean
  enableIcmp?: boolean
  enableTrace?: boolean
  enableHttp?: boolean
  enabled?: boolean
  hidden?: boolean
  setProbeNodeIds?: boolean
  probeNodeIds?: string[]
  tagsMode?: ServerBatchTagsMode
  tags?: string[]
}

export interface BatchUpdateServersResponse {
  updated: ServerTarget[]
  count: number
}

export interface BatchDeleteServersResponse {
  deleted: boolean
  deletedIds: string[]
  count: number
}

export interface BatchTraceServersResponse {
  serverCount: number
  dispatched: number
  probeNodeIds: string[]
}

export interface ProbeSample {
  id?: number
  serverId: string
  probeNodeId: string
  tsUnix: number
  timestamp?: string
  resolvedIp?: string
  dnsMs: number
  tcpMinMs: number
  tcpAvgMs: number
  tcpMaxMs: number
  tcpJitterMs: number
  tcpFailPct: number
  icmpMinMs: number
  icmpAvgMs: number
  icmpMaxMs: number
  icmpJitterMs: number
  icmpLossPct: number
  httpStatus?: number
  httpMs?: number
  effectiveMs: number
  effectiveJitterMs: number
  effectiveLossPct: number
  reachable: boolean
  errorMsg?: string
}

export interface RouteHop {
  ttl: number
  ip?: string
  timeout: boolean
  rttMs: number
  countryCode?: string
  countryName?: string
  city?: string
  asn?: number
  org?: string
  carrierTag?: string
  isPrivate: boolean
}

export interface TracerouteSnapshot {
  id?: number
  serverId: string
  probeNodeId: string
  tsUnix: number
  timestamp?: string
  resolvedIp?: string
  entryCountry?: string
  entryCountryName?: string
  entryCity?: string
  entryAsn?: number
  entryOrg?: string
  hopCount: number
  hops?: RouteHop[]
  countryPath?: string[]
  carrierTags?: string[]
  primaryCarrier?: string
  isDetour: boolean
  detourReason?: string
  pathSignature?: string
}

export interface TimelinePoint {
  tsUnix: number
  timestamp: string
  avgMs: number
  p95Ms?: number
  maxMs: number
  jitterMs: number
  lossPct: number
  uptimePct: number
  onlineCount?: number
  totalCount?: number
  reachable: boolean
  sampleCount: number
}

export interface ProbeMetricSummary {
  probeNodeId: string
  probeName: string
  probeRegionCode?: string
  probeRegionName?: string
  probeStatus: string
  originLatitude: number
  originLongitude: number
  latestSample?: ProbeSample
  latestTrace?: TracerouteSnapshot
  stabilityScore: number
  stabilityGrade: string
}

export interface AggregatedServerView {
  server: ServerTarget
  probeNodeId: string
  resolvedIp?: string
  entryCountry?: string
  entryCountryName?: string
  entryCity?: string
  entryAsn?: number
  entryOrg?: string
  primaryCarrier?: string
  carrierTags?: string[]
  countryPath?: string[]
  hopCount: number
  isDetour: boolean
  detourReason?: string
  reachable: boolean
  onlineProbes: number
  totalProbes: number
  dnsLatencyMs: number
  tcpMinMs: number
  tcpAvgMs: number
  tcpMaxMs: number
  tcpJitterMs: number
  tcpFailPct: number
  icmpMinMs: number
  icmpAvgMs: number
  icmpMaxMs: number
  icmpJitterMs: number
  icmpLossPct: number
  httpStatus?: number
  httpMs?: number
  effectiveMs: number
  effectiveJitterMs: number
  effectiveLossPct: number
  uptimePct24h: number
  stabilityScore: number
  stabilityGrade: string
  rank: number
  bestProbeNodeId?: string
  bestProbeName?: string
  bestOriginCountry?: string
  bestOriginRegionName?: string
  bestOriginLat?: number
  bestOriginLng?: number
  latestTestedAt?: string
  latestTestedUnix?: number
  latestError?: string
  sparkline?: number[]
  boundAgent?: MonitorNode
  perProbe?: ProbeMetricSummary[]
}

export interface ServerDetailView {
  summary: AggregatedServerView
  range: string
  privacyEnforced?: boolean
  perProbe: ProbeMetricSummary[]
  timeline: TimelinePoint[]
  boundAgent?: MonitorNode
  agentHistory?: HostMetric[]
  recentAlerts?: AlertEvent[]
}

export interface ServerStabilityStat {
  serverId: string
  serverName: string
  hidden?: boolean
  groupName?: string
  host: string
  resolvedIp?: string
  tcpPort: number
  entryCountry?: string
  entryCountryName?: string
  entryCity?: string
  entryAsn?: number
  entryOrg?: string
  primaryCarrier?: string
  sampleCount: number
  okCount: number
  failCount: number
  uptimePct: number
  latencyMinMs: number
  latencyAvgMs: number
  latencyP50Ms: number
  latencyP95Ms: number
  latencyP99Ms: number
  latencyMaxMs: number
  jitterAvgMs: number
  lossAvgPct: number
  lossMaxPct: number
  outageCount: number
  routeCheckCount: number
  routeChangeCount: number
  detourCount: number
  latestPath?: string[]
  latestDetour: boolean
  latestDetourReason?: string
  latestReachable: boolean
  latestLatencyMs: number
  latestTestedAt?: string
  stabilityScore: number
  stabilityGrade: string
  timeline?: TimelinePoint[]
}

export interface StabilitySummary {
  range: string
  probeNodeId: string
  probeNodeName: string
  privacyEnforced?: boolean
  generatedAt: string
  fromUnix: number
  toUnix: number
  serverCount: number
  onlineServerCount: number
  totalSamples: number
  overallUptimePct: number
  overallAvgLatencyMs: number
  overallP95LatencyMs: number
  overallAvgLossPct: number
  overallJitterMs: number
  stabilityScore: number
  stabilityGrade: string
  gradeDistribution: Record<string, number>
  totalOutages: number
  totalRouteChanges: number
  totalAlerts: number
  bestServerId?: string
  bestServerName?: string
  bestServerScore?: number
  worstServerId?: string
  worstServerName?: string
  worstServerScore?: number
  summary?: string
  recommendations?: string[]
  timeline?: TimelinePoint[]
  servers: ServerStabilityStat[]
  recentEvents?: AlertEvent[]
}

export interface AlertScope {
  serverIds?: string[]
  probeNodeIds?: string[]
  agentNodeIds?: string[]
  groups?: string[]
}

export interface AlertRule {
  id: string
  name: string
  ruleType:
    | 'outage'
    | 'latency'
    | 'loss'
    | 'route_drift'
    | 'detour'
    | 'node_offline'
    | 'cpu'
    | 'mem'
    | 'disk'
  scope: AlertScope
  threshold: number
  consecutive: number
  cooldownSec: number
  channelIds: string[]
  notifyRecovery: boolean
  enabled: boolean
  createdAt?: string
  updatedAt?: string
}

export interface AlertChannel {
  id: string
  name: string
  channelType: 'webhook' | 'telegram' | 'feishu' | 'dingtalk' | 'wecom' | 'smtp'
  config: Record<string, unknown>
  enabled: boolean
  createdAt?: string
  updatedAt?: string
}

export interface AlertEvent {
  id?: number
  ruleId?: string
  ruleName?: string
  targetId?: string
  targetName?: string
  probeNodeId?: string
  probeNodeName?: string
  eventType: string
  severity: 'critical' | 'warn' | 'info' | 'resolved'
  title: string
  detail?: string
  metricValue?: number
  tsUnix: number
  timestamp?: string
}

export interface DBStats {
  filePath: string
  fileSizeBytes: number
  mainSizeBytes?: number
  walSizeBytes?: number
  pageSize?: number
  pageCount?: number
  freelistCount?: number
  reclaimableBytes?: number
  journalMode?: string
  rawSampleCount: number
  rollup5mCount: number
  rollup1hCount: number
  traceSnapshotCount: number
  hostMetricCount: number
  alertEventCount: number
  windowReportCount?: number
}

export interface DBCompactResult {
  ok?: boolean
  mode: 'incremental' | 'full' | string
  durationMs: number
  beforeSizeBytes: number
  afterSizeBytes: number
  beforeWalBytes: number
  afterWalBytes: number
  reclaimedPages: number
  checkpointLogFrames: number
  checkpointDoneFrames: number
  dbStats: DBStats
}

export type BackupScope = 'full' | 'config'
export type RestoreMode = 'full' | 'config_only'

export interface BackupCounts {
  servers: number
  nodes: number
  alertRules: number
  alertChannels: number
  reportWindows: number
  rawSamples: number
  rollup5m: number
  rollup1h: number
  traceSnapshots: number
  hostMetrics: number
  alertEvents: number
  windowReports: number
  adminUsers: number
}

export interface BackupRecord {
  id: string
  filename: string
  scope: BackupScope | string
  format: string
  note?: string
  appVersion?: string
  schemaVersion: number
  siteName?: string
  sizeBytes: number
  uncompressedBytes?: number
  sha256?: string
  createdAt: string
  auto?: boolean
  counts: BackupCounts
}

export interface BackupListResponse {
  backups: BackupRecord[]
  totalSizeBytes: number
  backupDir: string
}

export interface BackupInspectResult {
  valid: boolean
  format: string
  scope: BackupScope | string
  appVersion?: string
  schemaVersion: number
  siteName?: string
  note?: string
  createdAt?: string
  compressedBytes: number
  uncompressedBytes: number
  sha256: string
  counts: BackupCounts
}

export interface BackupRestoreResponse {
  ok: boolean
  mode: RestoreMode | string
  preserveAdminAuth: boolean
  reloginRequired: boolean
  summary: BackupCounts
  safetyBackup?: BackupRecord
  settings?: SystemSettings
  dbStats?: DBStats
}

/* -------------------------------------------------------------------------- */
/* Time-Window Ping Analysis & Auto-Generated Reports                         */
/* -------------------------------------------------------------------------- */

export interface ReportTimeWindow {
  id: string
  name: string
  slug: string
  startMinute: number
  endMinute: number
  startTime: string
  endTime: string
  isBaseline: boolean
  enabled: boolean
  autoArchive: boolean
  autoNotify: boolean
  channelIds: string[]
  probeScope: WindowProbeScope
  probeNodeIds: string[]
  sortOrder: number
  createdAt?: string
  updatedAt?: string
}

export interface MetricDelta {
  available: boolean
  referenceLabel?: string
  refAvgMs: number
  refP95Ms: number
  refJitterMs: number
  refLossPct: number
  refUptimePct: number
  refScore: number
  avgMsDelta: number
  avgMsPct: number
  p95MsDelta: number
  p95MsPct: number
  jitterMsDelta: number
  lossPctDelta: number
  uptimePctDelta: number
  scoreDelta: number
  severity: DeltaSeverity
}

export interface WindowMetricBucket {
  windowId: string
  windowName: string
  startTime: string
  endTime: string
  isBaseline: boolean
  sampleCount: number
  okCount: number
  uptimePct: number
  latencyMinMs: number
  latencyAvgMs: number
  latencyP50Ms: number
  latencyP95Ms: number
  latencyMaxMs: number
  jitterAvgMs: number
  lossAvgPct: number
  outageCount: number
  routeChangeCount: number
  detourCount: number
  stabilityScore: number
  stabilityGrade: string
  vsBaseline: MetricDelta
}

export interface HourlyProfilePoint {
  hour: number
  label: string
  windowId?: string
  windowName?: string
  sampleCount: number
  avgMs: number
  p95Ms: number
  maxMs: number
  jitterMs: number
  lossPct: number
  uptimePct: number
}

export interface DailyWindowTrendPoint {
  date: string
  windowId: string
  windowName: string
  avgMs: number
  p95Ms: number
  jitterMs: number
  lossPct: number
  uptimePct: number
  stabilityScore: number
  sampleCount: number
}

export interface ServerWindowBreakdown {
  serverId: string
  serverName: string
  hidden?: boolean
  groupName?: string
  host: string
  resolvedIp?: string
  tcpPort: number
  entryCountry?: string
  entryCountryName?: string
  entryCity?: string
  primaryCarrier?: string
  baselineWindowId?: string
  baselineAvgMs: number
  worstWindowId?: string
  worstWindowName?: string
  worstDeltaAvgMs: number
  worstDeltaPct: number
  worstSeverity: DeltaSeverity
  windows: WindowMetricBucket[]
  dailyTrends?: DailyWindowTrendPoint[]
}

export interface TimeWindowAnalysis {
  range: string
  dayType: DayTypeFilter
  groupName?: string
  serverId?: string
  probeNodeId: string
  probeNodeName: string
  timezone: string
  baselineWindowId?: string
  baselineLabel: string
  privacyEnforced?: boolean
  generatedAt: string
  fromUnix: number
  toUnix: number
  availableGroups: string[]
  totalSamples: number
  serverCount: number
  windows: WindowMetricBucket[]
  hourlyProfile: HourlyProfilePoint[]
  dailyTrends: DailyWindowTrendPoint[]
  servers: ServerWindowBreakdown[]
  summary?: string
  recommendations?: string[]
}

export interface WindowReportServerStat {
  serverId: string
  serverName: string
  hidden?: boolean
  groupName?: string
  host: string
  resolvedIp?: string
  tcpPort: number
  entryCountry?: string
  entryCountryName?: string
  entryCity?: string
  primaryCarrier?: string
  sampleCount: number
  okCount: number
  uptimePct: number
  latencyMinMs: number
  latencyAvgMs: number
  latencyP50Ms: number
  latencyP95Ms: number
  latencyMaxMs: number
  jitterAvgMs: number
  lossAvgPct: number
  outageCount: number
  routeChangeCount: number
  detourCount: number
  stabilityScore: number
  stabilityGrade: string
  vsBaseline: MetricDelta
  vsYesterday: MetricDelta
  vs7dAvg: MetricDelta
}

export interface WindowReport {
  id: string
  windowId: string
  windowName: string
  windowSlug: string
  startTime: string
  endTime: string
  timezone: string
  reportDate: string
  isWeekend: boolean
  probeNodeId: string
  probeNodeName: string
  fromUnix: number
  toUnix: number
  triggerSource: 'auto' | 'backfill' | 'manual'
  notifyStatus: 'skipped' | 'sent' | 'failed'
  notifyError?: string
  privacyEnforced?: boolean
  serverCount: number
  totalSamples: number
  overallUptimePct: number
  overallAvgLatencyMs: number
  overallP95LatencyMs: number
  overallMaxLatencyMs: number
  overallJitterMs: number
  overallAvgLossPct: number
  totalOutages: number
  totalRouteChanges: number
  stabilityScore: number
  stabilityGrade: string
  vsBaseline: MetricDelta
  vsYesterday: MetricDelta
  vs7dAvg: MetricDelta
  worstDegradedServerId?: string
  worstDegradedServerName?: string
  worstDegradedDeltaMs?: number
  worstDegradedDeltaPct?: number
  summary?: string
  recommendations?: string[]
  timeline?: TimelinePoint[]
  servers?: WindowReportServerStat[]
  createdAt: string
  updatedAt: string
}

export interface ReportWindowsResponse {
  windows: ReportTimeWindow[]
  timezone: string
  enabled?: boolean
  windowReportEnabled?: boolean
}

export interface WindowArchivesResponse {
  reports: WindowReport[]
  total: number
  privacyEnforced?: boolean
}

/* -------------------------------------------------------------------------- */
/* Appearance, Custom Wallpaper & Declarative Skin Plugin System              */
/* -------------------------------------------------------------------------- */

export type SurfaceMaterial = 'solid' | 'glass' | 'mica'

export interface WallpaperSlotConfig {
  shared?: string
  dark?: string
  light?: string
  separateByTheme?: boolean
}

export interface GlassTuning {
  preset?: 'clear' | 'balanced' | 'frosted' | 'custom' | string
  wallpaperBlurPx: number
  scrimOpacity: number
  glassTransparency: number
  fit?: 'cover' | 'contain' | string
}

export interface AppearanceSettings {
  activeSkinId?: string
  surfaceMaterial?: SurfaceMaterial
  customWallpaper?: WallpaperSlotConfig
  useCustomWallpaper?: boolean
  glass?: GlassTuning
}

export interface SkinThemeTokens {
  accentColor?: string
  wallpaper?: string
  backdropCss?: string
  cardRadiusPx?: number
  glass?: GlassTuning
}

export interface SkinManifest {
  schemaVersion: number
  id: string
  name: string
  version: string
  author?: string
  description?: string
  preview?: string
  preferredTheme?: 'auto' | 'dark' | 'light' | string
  preferredMaterial?: SurfaceMaterial | string
  customCssFile?: string
  dark?: SkinThemeTokens
  light?: SkinThemeTokens
}

export interface SkinSummary {
  id: string
  name: string
  version: string
  author?: string
  description?: string
  builtin: boolean
  preferredTheme?: string
  preferredMaterial?: string
  previewUrl?: string
  darkWallpaperUrl?: string
  lightWallpaperUrl?: string
  darkBackdropCss?: string
  lightBackdropCss?: string
  darkAccentColor?: string
  lightAccentColor?: string
  hasCustomCss: boolean
  cssWarnings?: string[]
  installedAt?: string
}

export interface SkinPackage {
  manifest: SkinManifest
  builtin: boolean
  dirPath?: string
  previewUrl?: string
  darkWallpaperUrl?: string
  lightWallpaperUrl?: string
  hasCustomCss: boolean
  sanitizedCss?: string
  cssWarnings?: string[]
  installedAt?: string
}

export interface SkinExportRequest {
  id?: string
  name: string
  version?: string
  author?: string
  description?: string
}

export interface ResolvedAppearanceState {
  settings: AppearanceSettings
  skins: SkinSummary[]
  activeSkin?: SkinPackage
  customWallpaperSharedUrl?: string
  customWallpaperDarkUrl?: string
  customWallpaperLightUrl?: string
  skinsDir?: string
  wallpapersDir?: string
}

/* -------------------------------------------------------------------------- */
/* HTTP API Payload Envelopes (Aligned 1:1 with @center-core #9)              */
/* -------------------------------------------------------------------------- */

export interface BootstrapResponse {
  siteName: string
  version?: string
  monitoringEnabled: boolean
  centerProbeEnabled: boolean
  probeIntervalSec: number
  samplesPerRound: number
  timeoutSec: number
  routeCheckEvery: number
  requireLogin: boolean
  guestPrivacyMode: boolean
  privacyEnforced: boolean
  authenticated: boolean
  adminUser?: string
  probes: MonitorNode[]
  agentCount?: number
  onlineAgentCount?: number
  geoStatus: GeoDBStatus
  appearance?: ResolvedAppearanceState
  icpEnabled?: boolean
  icpNumber?: string
  icpUrl?: string
  publicSecurityNumber?: string
}

export interface DashboardOverviewResponse {
  probeId: string
  probeName?: string
  monitoringEnabled: boolean
  privacyEnforced?: boolean
  generatedAt: string
  probes: MonitorNode[]
  servers: AggregatedServerView[]
  topFastest?: AggregatedServerView[]
  kpis?: {
    totalServers: number
    onlineServers: number
    offlineServers: number
    avgLatencyMs: number
    avgLossPct: number
    avgScore: number
    detourCount: number
    onlineProbes: number
    totalProbes: number
    onlineAgents: number
    totalAgents: number
  }
}

export interface DashboardMonitorResponse {
  probeId: string
  range: TimeRange
  serverId?: string
  monitoringEnabled: boolean
  privacyEnforced?: boolean
  policy: {
    probeIntervalSec: number
    samplesPerRound: number
    timeoutSec: number
    routeCheckEvery: number
    concurrency: number
  }
  kpis: {
    totalServers: number
    onlineServers: number
    avgLatencyMs: number
    p95LatencyMs: number
    avgLossPct: number
    avgUptimePct: number
    activeAlerts: number
  }
  timeline: TimelinePoint[]
  servers: AggregatedServerView[]
  recentAlerts: AlertEvent[]
}

export interface AgentsListResponse {
  agents: MonitorNode[]
  total: number
  online: number
  privacyEnforced?: boolean
}

export interface AgentHistoryResponse {
  node: MonitorNode
  range: string
  history: HostMetric[]
  privacyEnforced?: boolean
}

export interface AdminSettingsResponse {
  settings: SystemSettings
  dbStats?: DBStats
}

export interface CreateNodeResponse {
  node: MonitorNode
  token: string
}

export interface RotateTokenResponse {
  id: string
  token: string
}

export interface UninstallNodeResponse {
  nodeId: string
  commandId?: string
  accepted: boolean
  deleted: boolean
  installType?: string
  message?: string
  error?: string
}

export interface SSEEventPayload {
  type: string
  timestamp?: number
  data?: unknown
}
