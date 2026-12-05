import type {
  AgentHistoryResponse,
  AgentsListResponse,
  AggregatedServerView,
  AlertChannel,
  AlertEvent,
  AlertRule,
  BootstrapResponse,
  DailyWindowTrendPoint,
  DashboardMonitorResponse,
  DashboardOverviewResponse,
  DayTypeFilter,
  DBStats,
  DeltaSeverity,
  GeoDBStatus,
  HostMetric,
  HourlyProfilePoint,
  MetricDelta,
  MonitorNode,
  ProbeMetricSummary,
  ReportRange,
  ReportTimeWindow,
  RouteHop,
  ServerDetailView,
  ServerStabilityStat,
  ServerTarget,
  ServerWindowBreakdown,
  StabilitySummary,
  SystemSettings,
  TimeRange,
  TimeWindowAnalysis,
  TimelinePoint,
  WindowMetricBucket,
  WindowReport,
  WindowReportServerStat,
} from '../types/api'

const NOW_SEC = Math.floor(Date.now() / 1000)
const ISO_NOW = new Date().toISOString()

function makeTimeline(
  baseMs: number,
  jitter: number,
  lossBase: number,
  points = 36,
  stepSec = 300,
): TimelinePoint[] {
  const out: TimelinePoint[] = []
  for (let i = points - 1; i >= 0; i--) {
    const ts = NOW_SEC - i * stepSec
    const wave = Math.sin(i * 0.42) * jitter * 0.8 + Math.cos(i * 0.19) * jitter * 0.5
    const spike = i === 9 ? jitter * 3.1 : 0
    const avgMs = Math.max(2.5, Number((baseMs + wave + spike).toFixed(1)))
    const p95Ms = Number((avgMs + jitter * 1.45 + spike * 0.5).toFixed(1))
    const maxMs = Number((p95Ms + jitter * 0.9).toFixed(1))
    const loss = i === 9 ? Math.min(100, Number((lossBase + 8).toFixed(1))) : lossBase
    out.push({
      tsUnix: ts,
      timestamp: new Date(ts * 1000).toISOString(),
      avgMs,
      p95Ms,
      maxMs,
      jitterMs: Number(Math.max(0.4, jitter + Math.abs(wave) * 0.25).toFixed(1)),
      lossPct: loss,
      uptimePct: loss >= 50 ? 0 : 100,
      onlineCount: loss >= 50 ? 5 : 6,
      totalCount: 6,
      reachable: loss < 50,
      sampleCount: 3,
    })
  }
  return out
}

function makeHostHistory(
  nodeId: string,
  baseCpu: number,
  memTotalGB: number,
  memRatio: number,
  diskTotalGB: number,
  diskRatio: number,
  baseRxMB: number,
  baseTxMB: number,
): HostMetric[] {
  const out: HostMetric[] = []
  const gb = 1024 * 1024 * 1024
  const mb = 1024 * 1024
  for (let i = 35; i >= 0; i--) {
    const ts = NOW_SEC - i * 300
    const cpu = Number(
      Math.max(2, Math.min(98, baseCpu + Math.sin(i * 0.5) * 9 + Math.cos(i * 0.23) * 5)).toFixed(1),
    )
    const memUsed = Math.round(memTotalGB * gb * Math.min(0.95, Math.max(0.12, memRatio + Math.sin(i * 0.2) * 0.03)))
    const rx = Math.round(Math.max(0.2, baseRxMB + Math.sin(i * 0.6) * baseRxMB * 0.45) * mb)
    const tx = Math.round(Math.max(0.2, baseTxMB + Math.cos(i * 0.55) * baseTxMB * 0.45) * mb)
    out.push({
      nodeId,
      tsUnix: ts,
      timestamp: new Date(ts * 1000).toISOString(),
      cpuPct: cpu,
      load1: Number(((cpu / 100) * 3.2).toFixed(2)),
      load5: Number(((cpu / 100) * 2.8).toFixed(2)),
      load15: Number(((cpu / 100) * 2.5).toFixed(2)),
      memUsed,
      memTotal: Math.round(memTotalGB * gb),
      swapUsed: Math.round(0.35 * gb),
      swapTotal: Math.round(2 * gb),
      diskUsed: Math.round(diskTotalGB * gb * diskRatio),
      diskTotal: Math.round(diskTotalGB * gb),
      netRxBps: rx,
      netTxBps: tx,
      netRxTotal: Math.round(1420 * gb + (36 - i) * rx * 300),
      netTxTotal: Math.round(1890 * gb + (36 - i) * tx * 300),
      tcpConns: 140 + Math.round(Math.sin(i * 0.4) * 35),
      uptimeSec: 1843200 + (36 - i) * 300,
    })
  }
  return out
}

export const DEMO_GEO_STATUS: GeoDBStatus = {
  geoDir: './data/geo',
  countryLoaded: true,
  countryPath: './data/geo/country.mmdb',
  countrySize: 6_842_110,
  countryUpdatedAt: ISO_NOW,
  asnLoaded: true,
  asnPath: './data/geo/GeoLite2-ASN.mmdb',
  asnSize: 8_912_400,
  asnUpdatedAt: ISO_NOW,
  qqwryLoaded: true,
  qqwryPath: './data/geo/qqwry.dat',
  qqwrySize: 27_579_273,
  qqwryUpdatedAt: ISO_NOW,
  qqwryVersion: '纯真网络 2026年11月25日IP数据',
  qqwryRecordCount: 1_593_681,
  usingFallback: false,
  message: '离线 Country、ASN 与纯真国内 IP 库均已加载',
}

export const DEMO_SETTINGS: SystemSettings = {
  siteName: 'OwnCore.Ping',
  monitoringEnabled: true,
  centerProbeEnabled: true,
  centerName: '上海主控探测点',
  centerRegionCode: 'CN',
  centerRegionName: '上海电信',
  centerLatitude: 31.23,
  centerLongitude: 121.47,
  probeIntervalSec: 15,
  samplesPerRound: 3,
  timeoutSec: 5,
  routeCheckEvery: 12,
  maxTraceHops: 30,
  concurrency: 8,
  hostMetricIntervalSec: 5,
  rawRetentionHours: 48,
  rollup5mRetentionDays: 14,
  rollup1hRetentionDays: 90,
  requireLogin: false,
  guestPrivacyMode: true,
  geoDir: './data/geo',
  windowReportEnabled: true,
  reportTimezone: 'Asia/Shanghai',
  icpEnabled: false,
  icpNumber: '',
  icpUrl: 'https://beian.miit.gov.cn/',
  publicSecurityNumber: '',
}

export const DEMO_DB_STATS: DBStats = {
  filePath: './data/owncore.db',
  fileSizeBytes: 28_456_960,
  mainSizeBytes: 26_120_192,
  walSizeBytes: 2_336_768,
  pageSize: 4096,
  pageCount: 6377,
  freelistCount: 312,
  reclaimableBytes: 1_277_952,
  journalMode: 'wal',
  rawSampleCount: 184_230,
  rollup5mCount: 42_610,
  rollup1hCount: 8_920,
  traceSnapshotCount: 4_812,
  hostMetricCount: 64_120,
  alertEventCount: 128,
  windowReportCount: 16,
}

const agentHistHK = makeHostHistory('node-hk-edge', 24.6, 8, 0.48, 120, 0.36, 18.4, 26.2)
const agentHistSZ = makeHostHistory('node-cn-sz', 31.4, 16, 0.54, 200, 0.42, 42.6, 38.9)
const agentHistJP = makeHostHistory('node-jp-tyo', 41.2, 16, 0.62, 240, 0.51, 32.1, 41.8)
const agentHistUS = makeHostHistory('node-us-lax', 68.4, 32, 0.74, 500, 0.64, 54.0, 48.3)
const agentHistDE = makeHostHistory('node-de-fra', 16.8, 8, 0.34, 160, 0.28, 9.6, 11.4)

export const DEMO_NODES: MonitorNode[] = [
  {
    id: 'center',
    name: '上海主控探测点',
    role: 'center',
    regionCode: 'CN',
    regionName: '上海市',
    latitude: 31.23,
    longitude: 121.47,
    publicIp: '101.88.24.19',
    publicIpGeo: {
      ip: '101.88.24.19',
      countryCode: 'CN',
      countryName: '中国',
      city: '上海',
      latitude: 31.23,
      longitude: 121.47,
      asn: 4134,
      org: '中国电信',
      carrierTag: '电信 163',
      isPrivate: false,
    },
    status: 'online',
    version: 'v1.0.0',
    capabilities: {
      icmpMode: 'dgram',
      traceMode: 'native',
      canIcmp: true,
      canTrace: true,
      canHttp: true,
      canHostMetrics: false,
      os: 'linux',
      arch: 'amd64',
      spoolPending: 0,
      spoolBytes: 0,
    },
    lastSeenAt: ISO_NOW,
    lastSeenUnix: NOW_SEC,
  },
  {
    id: 'node-hk-edge',
    name: '香港 BGP 探测节点',
    role: 'both',
    regionCode: 'HK',
    regionName: '中国香港',
    latitude: 22.32,
    longitude: 114.17,
    publicIp: '45.134.88.12',
    publicIpGeo: {
      ip: '45.134.88.12',
      countryCode: 'HK',
      countryName: '香港',
      city: '香港',
      asn: 137409,
      org: 'OwnCore HK BGP',
      carrierTag: 'PCCW',
      isPrivate: false,
    },
    status: 'online',
    version: 'v1.0.0',
    capabilities: {
      icmpMode: 'dgram',
      traceMode: 'native',
      canIcmp: true,
      canTrace: true,
      canHttp: true,
      canHostMetrics: true,
      os: 'linux',
      arch: 'amd64',
      spoolPending: 0,
      spoolBytes: 0,
    },
    hostMeta: {
      hostname: 'hk-bgp-01.owncore.net',
      os: 'linux',
      platform: 'Debian 12',
      kernelVersion: '6.1.0-25-amd64',
      arch: 'x86_64',
      cpuModel: 'AMD EPYC 7763 4 vCPU',
      cpuCores: 4,
      cpuThreads: 4,
      memTotal: 8 * 1024 ** 3,
      diskTotal: 120 * 1024 ** 3,
    },
    latestHostMetric: agentHistHK[agentHistHK.length - 1],
    lastSeenAt: ISO_NOW,
    lastSeenUnix: NOW_SEC - 2,
  },
  {
    id: 'node-cn-sz',
    name: '深圳华南 BGP 主机',
    role: 'agent',
    regionCode: 'CN',
    regionName: '广东省深圳市',
    latitude: 22.54,
    longitude: 114.06,
    publicIp: '119.147.15.88',
    publicIpGeo: {
      ip: '119.147.15.88',
      countryCode: 'CN',
      countryName: '中国',
      city: '广东 深圳',
      latitude: 22.54,
      longitude: 114.06,
      asn: 4134,
      org: '中国电信',
      carrierTag: '电信 163',
      isPrivate: false,
    },
    status: 'online',
    version: 'v1.0.0',
    capabilities: {
      icmpMode: 'none',
      traceMode: 'none',
      canIcmp: false,
      canTrace: false,
      canHttp: false,
      canHostMetrics: true,
      os: 'linux',
      arch: 'amd64',
      spoolPending: 0,
      spoolBytes: 0,
    },
    hostMeta: {
      hostname: 'sz-ct-edge-01.owncore.net',
      os: 'linux',
      platform: 'Ubuntu 24.04 LTS',
      kernelVersion: '6.8.0-49-generic',
      arch: 'x86_64',
      cpuModel: 'Intel Xeon Gold 6338 8 vCPU',
      cpuCores: 8,
      cpuThreads: 8,
      memTotal: 16 * 1024 ** 3,
      diskTotal: 200 * 1024 ** 3,
    },
    latestHostMetric: agentHistSZ[agentHistSZ.length - 1],
    lastSeenAt: ISO_NOW,
    lastSeenUnix: NOW_SEC - 2,
  },
  {
    id: 'node-jp-tyo',
    name: '东京 IIJ 节点',
    role: 'both',
    regionCode: 'JP',
    regionName: '日本东京',
    latitude: 35.69,
    longitude: 139.69,
    publicIp: '103.79.142.31',
    publicIpGeo: {
      ip: '103.79.142.31',
      countryCode: 'JP',
      countryName: '日本',
      city: '东京',
      asn: 2497,
      org: 'Internet Initiative Japan',
      carrierTag: 'IIJ',
      isPrivate: false,
    },
    status: 'online',
    version: 'v1.0.0',
    capabilities: {
      icmpMode: 'raw',
      traceMode: 'native',
      canIcmp: true,
      canTrace: true,
      canHttp: true,
      canHostMetrics: true,
      os: 'linux',
      arch: 'arm64',
      spoolPending: 0,
      spoolBytes: 0,
    },
    hostMeta: {
      hostname: 'tyo-iij-02.owncore.net',
      os: 'linux',
      platform: 'Ubuntu 24.04 LTS',
      kernelVersion: '6.8.0-45-generic',
      arch: 'aarch64',
      cpuModel: 'Ampere Altra 8 vCPU',
      cpuCores: 8,
      cpuThreads: 8,
      memTotal: 16 * 1024 ** 3,
      diskTotal: 240 * 1024 ** 3,
    },
    latestHostMetric: agentHistJP[agentHistJP.length - 1],
    lastSeenAt: ISO_NOW,
    lastSeenUnix: NOW_SEC - 3,
  },
  {
    id: 'node-us-lax',
    name: '洛杉矶 CN2 主机',
    role: 'agent',
    regionCode: 'US',
    regionName: '美国洛杉矶',
    latitude: 34.05,
    longitude: -118.24,
    publicIp: '38.147.162.88',
    publicIpGeo: {
      ip: '38.147.162.88',
      countryCode: 'US',
      countryName: '美国',
      city: 'Los Angeles',
      asn: 25820,
      org: 'IT7 Networks',
      carrierTag: 'CN2 GIA',
      isPrivate: false,
    },
    status: 'online',
    version: 'v1.0.0',
    capabilities: {
      icmpMode: 'none',
      traceMode: 'none',
      canIcmp: false,
      canTrace: false,
      canHttp: false,
      canHostMetrics: true,
      os: 'linux',
      arch: 'amd64',
      spoolPending: 0,
      spoolBytes: 0,
    },
    hostMeta: {
      hostname: 'lax-cn2-prod.owncore.net',
      os: 'linux',
      platform: 'Rocky Linux 9.4',
      kernelVersion: '5.14.0-427',
      arch: 'x86_64',
      cpuModel: 'Intel Xeon Platinum 8358 16 vCPU',
      cpuCores: 16,
      cpuThreads: 16,
      memTotal: 32 * 1024 ** 3,
      diskTotal: 500 * 1024 ** 3,
    },
    latestHostMetric: agentHistUS[agentHistUS.length - 1],
    lastSeenAt: ISO_NOW,
    lastSeenUnix: NOW_SEC - 4,
  },
  {
    id: 'node-de-fra',
    name: '法兰克福探针节点',
    role: 'both',
    regionCode: 'DE',
    regionName: '德国法兰克福',
    latitude: 50.11,
    longitude: 8.68,
    publicIp: '185.214.68.42',
    publicIpGeo: {
      ip: '185.214.68.42',
      countryCode: 'DE',
      countryName: '德国',
      city: 'Frankfurt',
      asn: 24940,
      org: 'Hetzner Online',
      carrierTag: '联通 9929',
      isPrivate: false,
    },
    status: 'online',
    version: 'v1.0.0',
    capabilities: {
      icmpMode: 'dgram',
      traceMode: 'exec',
      canIcmp: true,
      canTrace: true,
      canHttp: true,
      canHostMetrics: true,
      os: 'linux',
      arch: 'amd64',
      spoolPending: 0,
      spoolBytes: 0,
    },
    hostMeta: {
      hostname: 'fra-9929-01.owncore.net',
      os: 'linux',
      platform: 'Debian 12',
      kernelVersion: '6.1.0-23-amd64',
      arch: 'x86_64',
      cpuModel: 'AMD EPYC 9654 4 vCPU',
      cpuCores: 4,
      cpuThreads: 4,
      memTotal: 8 * 1024 ** 3,
      diskTotal: 160 * 1024 ** 3,
    },
    latestHostMetric: agentHistDE[agentHistDE.length - 1],
    lastSeenAt: ISO_NOW,
    lastSeenUnix: NOW_SEC - 5,
  },
]

const SAMPLE_HOPS_CN_SZ: RouteHop[] = [
  { ttl: 1, ip: '192.168.1.1', timeout: false, rttMs: 0.8, isPrivate: true },
  { ttl: 2, ip: '101.88.0.1', timeout: false, rttMs: 3.9, countryCode: 'CN', countryName: '中国', city: '上海市', asn: 4134, org: '中国电信', carrierTag: '电信 163', isPrivate: false },
  { ttl: 3, ip: '202.97.33.102', timeout: false, rttMs: 11.4, countryCode: 'CN', countryName: '中国', city: '浙江省杭州市', asn: 4134, org: '中国电信骨干网', carrierTag: '电信 163', isPrivate: false },
  { ttl: 4, ip: '202.97.94.66', timeout: false, rttMs: 21.6, countryCode: 'CN', countryName: '中国', city: '广东省广州市', asn: 4134, org: '中国电信骨干网', carrierTag: '电信 163', isPrivate: false },
  { ttl: 5, ip: '119.147.15.88', timeout: false, rttMs: 24.8, countryCode: 'CN', countryName: '中国', city: '广东省深圳市', asn: 4134, org: '中国电信', carrierTag: '电信 163', isPrivate: false },
]

const SAMPLE_HOPS_CN_HZ: RouteHop[] = [
  { ttl: 1, ip: '192.168.1.1', timeout: false, rttMs: 0.7, isPrivate: true },
  { ttl: 2, ip: '101.88.0.1', timeout: false, rttMs: 3.8, countryCode: 'CN', countryName: '中国', city: '上海市', asn: 4134, org: '中国电信', carrierTag: '电信 163', isPrivate: false },
  { ttl: 3, ip: '202.97.50.18', timeout: false, rttMs: 7.4, countryCode: 'CN', countryName: '中国', city: '浙江省杭州市', asn: 4134, org: '中国电信骨干网', carrierTag: '电信 163', isPrivate: false },
  { ttl: 4, ip: '47.96.112.45', timeout: false, rttMs: 9.2, countryCode: 'CN', countryName: '中国', city: '浙江省杭州市', asn: 37963, org: '阿里云 BGP', carrierTag: '电信 163', isPrivate: false },
]

const SAMPLE_HOPS_HK: RouteHop[] = [
  { ttl: 1, ip: '192.168.1.1', timeout: false, rttMs: 0.9, isPrivate: true },
  { ttl: 2, ip: '101.88.0.1', timeout: false, rttMs: 4.2, countryCode: 'CN', countryName: '中国', city: '上海市', asn: 4134, org: 'China Telecom', carrierTag: '电信 163', isPrivate: false },
  { ttl: 3, ip: '59.43.138.12', timeout: false, rttMs: 8.6, countryCode: 'CN', countryName: '中国', city: '上海市', asn: 4809, org: 'China Telecom Next Generation Carrier Network', carrierTag: 'CN2 GIA', isPrivate: false },
  { ttl: 4, ip: '59.43.246.182', timeout: false, rttMs: 28.4, countryCode: 'CN', countryName: '中国', city: '广东省广州市', asn: 4809, org: 'China Telecom CN2', carrierTag: 'CN2 GIA', isPrivate: false },
  { ttl: 5, ip: '203.22.178.9', timeout: false, rttMs: 32.1, countryCode: 'HK', countryName: '香港', city: '香港', asn: 4809, org: 'China Telecom Global HK', carrierTag: 'CN2 GIA', isPrivate: false },
  { ttl: 6, ip: '45.134.88.12', timeout: false, rttMs: 33.4, countryCode: 'HK', countryName: '香港', city: '香港', asn: 137409, org: 'OwnCore HK BGP', carrierTag: 'PCCW', isPrivate: false },
]

const SAMPLE_HOPS_JP: RouteHop[] = [
  { ttl: 1, ip: '192.168.1.1', timeout: false, rttMs: 0.8, isPrivate: true },
  { ttl: 2, ip: '101.88.0.1', timeout: false, rttMs: 4.1, countryCode: 'CN', countryName: '中国', city: '上海市', asn: 4134, org: 'China Telecom', carrierTag: '电信 163', isPrivate: false },
  { ttl: 3, ip: '218.105.2.98', timeout: false, rttMs: 11.4, countryCode: 'CN', countryName: '中国', city: '上海市', asn: 9929, org: 'China Unicom Industrial Internet', carrierTag: '联通 9929', isPrivate: false },
  { ttl: 4, ip: '210.173.176.22', timeout: false, rttMs: 46.8, countryCode: 'JP', countryName: '日本', city: '东京', asn: 2497, org: 'Internet Initiative Japan', carrierTag: 'IIJ', isPrivate: false },
  { ttl: 5, ip: '103.79.142.31', timeout: false, rttMs: 49.2, countryCode: 'JP', countryName: '日本', city: '东京', asn: 2497, org: 'IIJ Tokyo DC', carrierTag: 'IIJ', isPrivate: false },
]

const SAMPLE_HOPS_US: RouteHop[] = [
  { ttl: 1, ip: '192.168.1.1', timeout: false, rttMs: 1.0, isPrivate: true },
  { ttl: 2, ip: '59.43.80.34', timeout: false, rttMs: 6.4, countryCode: 'CN', countryName: '中国', city: '上海市', asn: 4809, org: 'China Telecom CN2', carrierTag: 'CN2 GIA', isPrivate: false },
  { ttl: 3, ip: '59.43.247.14', timeout: false, rttMs: 132.5, countryCode: 'US', countryName: '美国', city: 'Los Angeles', asn: 4809, org: 'China Telecom Americas', carrierTag: 'CN2 GIA', isPrivate: false },
  { ttl: 4, ip: '38.147.162.88', timeout: false, rttMs: 138.4, countryCode: 'US', countryName: '美国', city: 'Los Angeles', asn: 25820, org: 'IT7 Networks', carrierTag: 'CN2 GIA', isPrivate: false },
]

const SAMPLE_HOPS_SG_DETOUR: RouteHop[] = [
  { ttl: 1, ip: '192.168.1.1', timeout: false, rttMs: 1.1, isPrivate: true },
  { ttl: 2, ip: '202.97.53.14', timeout: false, rttMs: 16.5, countryCode: 'CN', countryName: '中国', city: '广东省广州市', asn: 4134, org: 'ChinaNet Backbone', carrierTag: '电信 163', isPrivate: false },
  { ttl: 3, ip: '202.97.90.122', timeout: false, rttMs: 148.2, countryCode: 'US', countryName: '美国', city: 'San Jose', asn: 4134, org: 'China Telecom US POP', carrierTag: '电信 163', isPrivate: false },
  { ttl: 4, ip: '129.250.3.71', timeout: false, rttMs: 214.0, countryCode: 'JP', countryName: '日本', city: '东京', asn: 2914, org: 'NTT America', carrierTag: 'NTT', isPrivate: false },
  { ttl: 5, ip: '103.112.44.91', timeout: false, rttMs: 268.5, countryCode: 'SG', countryName: '新加坡', city: '新加坡', asn: 2914, org: 'NTT Singapore', carrierTag: 'NTT', isPrivate: false },
]

const SAMPLE_HOPS_DE: RouteHop[] = [
  { ttl: 1, ip: '192.168.1.1', timeout: false, rttMs: 0.9, isPrivate: true },
  { ttl: 2, ip: '218.105.2.15', timeout: false, rttMs: 12.1, countryCode: 'CN', countryName: '中国', city: '北京市', asn: 9929, org: 'China Unicom 9929', carrierTag: '联通 9929', isPrivate: false },
  { ttl: 3, ip: '80.81.192.210', timeout: false, rttMs: 146.3, countryCode: 'DE', countryName: '德国', city: 'Frankfurt', asn: 6695, org: 'DE-CIX Frankfurt', carrierTag: '联通 9929', isPrivate: false },
  { ttl: 4, ip: '185.214.68.42', timeout: false, rttMs: 151.8, countryCode: 'DE', countryName: '德国', city: 'Frankfurt', asn: 24940, org: 'Hetzner Online', carrierTag: '联通 9929', isPrivate: false },
]

const DEMO_SERVER_TARGETS: ServerTarget[] = [
  {
    id: 'srv-cn-sz',
    name: '深圳华南电信入口',
    groupName: '国内骨干',
    host: 'sz-ct.owncore.net',
    tcpPort: 443,
    httpUrl: 'https://sz-ct.owncore.net/health',
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: true,
    probeNodeIds: [],
    boundAgentId: 'node-cn-sz',
    enabled: true,
    hidden: false,
    sortOrder: 1,
    tags: ['国内', '华南', '电信'],
  },
  {
    id: 'srv-cn-hz',
    name: '杭州阿里云 BGP 节点',
    groupName: '国内骨干',
    host: 'hz-bgp.owncore.net',
    tcpPort: 443,
    httpUrl: 'https://hz-bgp.owncore.net/health',
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: true,
    probeNodeIds: [],
    enabled: true,
    hidden: false,
    sortOrder: 2,
    tags: ['国内', '华东', 'BGP'],
  },
  {
    id: 'srv-hk-gia',
    name: '香港核心网关 GIA',
    groupName: '亚太核心',
    host: 'hk-gia.owncore.net',
    tcpPort: 443,
    httpUrl: 'https://hk-gia.owncore.net/health',
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: true,
    probeNodeIds: [],
    boundAgentId: 'node-hk-edge',
    enabled: true,
    hidden: false,
    sortOrder: 3,
    tags: ['核心', 'CN2 GIA'],
  },
  {
    id: 'srv-jp-tyo',
    name: '东京 IIJ 节点',
    groupName: '亚太核心',
    host: 'tyo-01.owncore.net',
    tcpPort: 443,
    httpUrl: 'https://tyo-01.owncore.net/health',
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: true,
    probeNodeIds: [],
    boundAgentId: 'node-jp-tyo',
    enabled: true,
    hidden: false,
    sortOrder: 4,
    tags: ['亚太', 'IIJ'],
  },
  {
    id: 'srv-us-lax',
    name: '洛杉矶 CN2 生产机',
    groupName: '北美专线',
    host: 'lax-cn2.owncore.net',
    tcpPort: 443,
    httpUrl: 'https://lax-cn2.owncore.net/ping',
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: true,
    probeNodeIds: [],
    boundAgentId: 'node-us-lax',
    enabled: true,
    hidden: false,
    sortOrder: 5,
    tags: ['北美', 'CN2 GIA'],
  },
  {
    id: 'srv-de-fra',
    name: '法兰克福 9929 枢纽',
    groupName: '欧洲骨干',
    host: 'fra-9929.owncore.net',
    tcpPort: 443,
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: false,
    probeNodeIds: [],
    boundAgentId: 'node-de-fra',
    enabled: true,
    hidden: false,
    sortOrder: 6,
    tags: ['欧洲', '9929'],
  },
  {
    id: 'srv-sg-ntt',
    name: '新加坡 NTT 边缘节点',
    groupName: '亚太边缘',
    host: 'sg-edge.owncore.net',
    tcpPort: 443,
    httpUrl: 'https://sg-edge.owncore.net',
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: true,
    probeNodeIds: [],
    enabled: true,
    hidden: false,
    sortOrder: 7,
    tags: ['亚太', 'NTT'],
  },
  {
    id: 'srv-gb-lon',
    name: '伦敦 CMI 备援网关',
    groupName: '欧洲骨干',
    host: 'lon-cmi.owncore.net',
    tcpPort: 443,
    enableTcp: true,
    enableIcmp: true,
    enableTrace: true,
    enableHttp: false,
    probeNodeIds: [],
    enabled: true,
    hidden: false,
    sortOrder: 8,
    tags: ['欧洲', 'CMI'],
  },
]

function findDemoNode(id: string): MonitorNode | undefined {
  return DEMO_NODES.find((n) => n.id === id)
}

function findDemoTarget(id: string): ServerTarget {
  return DEMO_SERVER_TARGETS.find((s) => s.id === id) ?? DEMO_SERVER_TARGETS[0]
}

function makePerProbe(
  serverId: string,
  resolvedIp: string,
  entryCountry: string,
  entryCountryName: string,
  entryCity: string | undefined,
  entryAsn: number,
  entryOrg: string,
  baseByProbe: Record<string, { ms: number; jitter: number; loss: number; carrier: string; path: string[]; hops: RouteHop[]; detour?: boolean; detourReason?: string; httpMs?: number }>,
): ProbeMetricSummary[] {
  const probeNodes = DEMO_NODES.filter((n) => n.role !== 'agent')
  return probeNodes.map((pn) => {
    const cfg = baseByProbe[pn.id] ?? Object.values(baseByProbe)[0]
    const score = cfg.detour ? 62.4 : cfg.ms <= 60 ? 96.8 : cfg.ms <= 140 ? 91.2 : 82.6
    return {
      probeNodeId: pn.id,
      probeName: pn.name,
      probeRegionCode: pn.regionCode,
      probeRegionName: pn.regionName,
      probeStatus: pn.status,
      originLatitude: pn.latitude,
      originLongitude: pn.longitude,
      stabilityScore: score,
      stabilityGrade: score >= 90 ? 'excellent' : score >= 75 ? 'good' : 'fair',
      latestSample: {
        serverId,
        probeNodeId: pn.id,
        tsUnix: NOW_SEC - 4,
        timestamp: ISO_NOW,
        resolvedIp,
        dnsMs: Number((3.2 + (cfg.ms % 5)).toFixed(1)),
        tcpMinMs: Number((cfg.ms - cfg.jitter).toFixed(1)),
        tcpAvgMs: cfg.ms,
        tcpMaxMs: Number((cfg.ms + cfg.jitter * 1.4).toFixed(1)),
        tcpJitterMs: cfg.jitter,
        tcpFailPct: cfg.loss,
        icmpMinMs: Number((cfg.ms - cfg.jitter - 0.8).toFixed(1)),
        icmpAvgMs: Number((cfg.ms - 0.6).toFixed(1)),
        icmpMaxMs: Number((cfg.ms + cfg.jitter).toFixed(1)),
        icmpJitterMs: Number((cfg.jitter * 0.85).toFixed(1)),
        icmpLossPct: cfg.loss,
        httpStatus: cfg.httpMs ? 200 : undefined,
        httpMs: cfg.httpMs,
        effectiveMs: cfg.ms,
        effectiveJitterMs: cfg.jitter,
        effectiveLossPct: cfg.loss,
        reachable: cfg.loss < 90,
      },
      latestTrace: {
        serverId,
        probeNodeId: pn.id,
        tsUnix: NOW_SEC - 120,
        timestamp: ISO_NOW,
        resolvedIp,
        entryCountry,
        entryCountryName,
        entryCity,
        entryAsn,
        entryOrg,
        hopCount: cfg.hops.length,
        hops: cfg.hops,
        countryPath: cfg.path,
        carrierTags: [cfg.carrier],
        primaryCarrier: cfg.carrier,
        isDetour: Boolean(cfg.detour),
        detourReason: cfg.detourReason,
        pathSignature: cfg.path.join('>'),
      },
    }
  })
}

const DEMO_AGG_SERVERS: AggregatedServerView[] = [
  {
    server: findDemoTarget('srv-cn-hz'),
    probeNodeId: 'all',
    resolvedIp: '47.96.112.45',
    entryCountry: 'CN',
    entryCountryName: '中国',
    entryCity: '浙江省杭州市',
    entryAsn: 37963,
    entryOrg: '阿里云 BGP',
    primaryCarrier: '电信 163',
    carrierTags: ['电信 163'],
    countryPath: ['CN'],
    hopCount: 4,
    isDetour: false,
    reachable: true,
    onlineProbes: 4,
    totalProbes: 4,
    dnsLatencyMs: 2.1,
    tcpMinMs: 8.6,
    tcpAvgMs: 9.2,
    tcpMaxMs: 10.4,
    tcpJitterMs: 0.6,
    tcpFailPct: 0,
    icmpMinMs: 8.2,
    icmpAvgMs: 8.9,
    icmpMaxMs: 9.8,
    icmpJitterMs: 0.5,
    icmpLossPct: 0,
    httpStatus: 200,
    httpMs: 22.6,
    effectiveMs: 9.2,
    effectiveJitterMs: 0.6,
    effectiveLossPct: 0,
    uptimePct24h: 99.99,
    stabilityScore: 99.1,
    stabilityGrade: 'excellent',
    rank: 1,
    bestProbeNodeId: 'center',
    bestProbeName: '上海主控探测点',
    bestOriginCountry: 'CN',
    bestOriginLat: 31.23,
    bestOriginLng: 121.47,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 2,
    sparkline: [9, 9.4, 9.1, 9.3, 9.0, 8.9, 9.2, 9.5, 9.1, 9.2, 9.0, 9.3, 9.2, 9.1, 9.2, 9.2],
    perProbe: makePerProbe('srv-cn-hz', '47.96.112.45', 'CN', '中国', '浙江省杭州市', 37963, '阿里云 BGP', {
      center: { ms: 9.2, jitter: 0.6, loss: 0, carrier: '电信 163', path: ['CN'], hops: SAMPLE_HOPS_CN_HZ, httpMs: 22.6 },
      'node-hk-edge': { ms: 34.8, jitter: 1.4, loss: 0, carrier: 'CN2 GIA', path: ['HK', 'CN'], hops: SAMPLE_HOPS_CN_HZ, httpMs: 68.2 },
      'node-jp-tyo': { ms: 56.4, jitter: 2.0, loss: 0, carrier: 'IIJ', path: ['JP', 'CN'], hops: SAMPLE_HOPS_CN_HZ, httpMs: 112.4 },
      'node-de-fra': { ms: 164.2, jitter: 3.4, loss: 0, carrier: '联通 9929', path: ['DE', 'CN'], hops: SAMPLE_HOPS_CN_HZ, httpMs: 248.0 },
    }),
  },
  {
    server: findDemoTarget('srv-cn-sz'),
    probeNodeId: 'all',
    resolvedIp: '119.147.15.88',
    entryCountry: 'CN',
    entryCountryName: '中国',
    entryCity: '广东省深圳市',
    entryAsn: 4134,
    entryOrg: '中国电信',
    primaryCarrier: '电信 163',
    carrierTags: ['电信 163'],
    countryPath: ['CN'],
    hopCount: 5,
    isDetour: false,
    reachable: true,
    onlineProbes: 4,
    totalProbes: 4,
    dnsLatencyMs: 2.6,
    tcpMinMs: 23.4,
    tcpAvgMs: 24.8,
    tcpMaxMs: 26.9,
    tcpJitterMs: 1.0,
    tcpFailPct: 0,
    icmpMinMs: 22.9,
    icmpAvgMs: 24.1,
    icmpMaxMs: 26.2,
    icmpJitterMs: 0.8,
    icmpLossPct: 0,
    httpStatus: 200,
    httpMs: 49.5,
    effectiveMs: 24.8,
    effectiveJitterMs: 1.0,
    effectiveLossPct: 0,
    uptimePct24h: 99.96,
    stabilityScore: 98.7,
    stabilityGrade: 'excellent',
    rank: 2,
    bestProbeNodeId: 'node-hk-edge',
    bestProbeName: '香港 BGP 探测节点',
    bestOriginCountry: 'HK',
    bestOriginLat: 22.32,
    bestOriginLng: 114.17,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 2,
    sparkline: [24, 25, 24.5, 25.2, 24.8, 24.4, 25.1, 24.6, 24.9, 25.0, 24.7, 24.8, 24.6, 25.1, 24.7, 24.8],
    boundAgent: findDemoNode('node-cn-sz'),
    perProbe: makePerProbe('srv-cn-sz', '119.147.15.88', 'CN', '中国', '广东省深圳市', 4134, '中国电信', {
      center: { ms: 24.8, jitter: 1.0, loss: 0, carrier: '电信 163', path: ['CN'], hops: SAMPLE_HOPS_CN_SZ, httpMs: 49.5 },
      'node-hk-edge': { ms: 7.4, jitter: 0.5, loss: 0, carrier: '电信 163', path: ['HK', 'CN'], hops: SAMPLE_HOPS_CN_SZ.slice(-3), httpMs: 19.2 },
      'node-jp-tyo': { ms: 61.2, jitter: 2.1, loss: 0, carrier: 'IIJ', path: ['JP', 'CN'], hops: SAMPLE_HOPS_CN_SZ, httpMs: 118.0 },
      'node-de-fra': { ms: 171.6, jitter: 3.6, loss: 0, carrier: '联通 9929', path: ['DE', 'CN'], hops: SAMPLE_HOPS_CN_SZ, httpMs: 262.4 },
    }),
  },
  {
    server: findDemoTarget('srv-hk-gia'),
    probeNodeId: 'all',
    resolvedIp: '45.134.88.12',
    entryCountry: 'HK',
    entryCountryName: '香港',
    entryCity: '香港',
    entryAsn: 137409,
    entryOrg: 'OwnCore HK BGP',
    primaryCarrier: 'CN2 GIA',
    carrierTags: ['CN2 GIA', 'PCCW'],
    countryPath: ['CN', 'HK'],
    hopCount: 6,
    isDetour: false,
    reachable: true,
    onlineProbes: 4,
    totalProbes: 4,
    dnsLatencyMs: 3.4,
    tcpMinMs: 31.2,
    tcpAvgMs: 33.4,
    tcpMaxMs: 36.1,
    tcpJitterMs: 1.2,
    tcpFailPct: 0,
    icmpMinMs: 30.8,
    icmpAvgMs: 32.6,
    icmpMaxMs: 35.0,
    icmpJitterMs: 0.9,
    icmpLossPct: 0,
    httpStatus: 200,
    httpMs: 68.4,
    effectiveMs: 33.4,
    effectiveJitterMs: 1.2,
    effectiveLossPct: 0,
    uptimePct24h: 99.98,
    stabilityScore: 98.4,
    stabilityGrade: 'excellent',
    rank: 3,
    bestProbeNodeId: 'center',
    bestProbeName: '上海主控探测点',
    bestOriginCountry: 'CN',
    bestOriginLat: 31.23,
    bestOriginLng: 121.47,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 3,
    sparkline: [32, 34, 33, 33, 35, 32, 34, 33, 32, 34, 33, 33, 34, 33, 32, 33],
    boundAgent: findDemoNode('node-hk-edge'),
    perProbe: makePerProbe('srv-hk-gia', '45.134.88.12', 'HK', '香港', '香港', 137409, 'OwnCore HK BGP', {
      center: { ms: 33.4, jitter: 1.2, loss: 0, carrier: 'CN2 GIA', path: ['CN', 'HK'], hops: SAMPLE_HOPS_HK, httpMs: 68.4 },
      'node-hk-edge': { ms: 2.1, jitter: 0.3, loss: 0, carrier: 'PCCW', path: ['HK'], hops: SAMPLE_HOPS_HK.slice(-2), httpMs: 14.2 },
      'node-jp-tyo': { ms: 48.6, jitter: 1.8, loss: 0, carrier: 'NTT', path: ['JP', 'HK'], hops: SAMPLE_HOPS_HK, httpMs: 92.1 },
      'node-de-fra': { ms: 162.4, jitter: 3.1, loss: 0, carrier: 'PCCW', path: ['DE', 'SG', 'HK'], hops: SAMPLE_HOPS_HK, httpMs: 245.0 },
    }),
  },
  {
    server: findDemoTarget('srv-jp-tyo'),
    probeNodeId: 'all',
    resolvedIp: '103.79.142.31',
    entryCountry: 'JP',
    entryCountryName: '日本',
    entryCity: '东京',
    entryAsn: 2497,
    entryOrg: 'Internet Initiative Japan',
    primaryCarrier: '联通 9929',
    carrierTags: ['联通 9929', 'IIJ'],
    countryPath: ['CN', 'JP'],
    hopCount: 5,
    isDetour: false,
    reachable: true,
    onlineProbes: 4,
    totalProbes: 4,
    dnsLatencyMs: 4.1,
    tcpMinMs: 46.8,
    tcpAvgMs: 49.2,
    tcpMaxMs: 53.5,
    tcpJitterMs: 1.8,
    tcpFailPct: 0,
    icmpMinMs: 46.0,
    icmpAvgMs: 48.5,
    icmpMaxMs: 52.1,
    icmpJitterMs: 1.5,
    icmpLossPct: 0,
    httpStatus: 200,
    httpMs: 94.2,
    effectiveMs: 49.2,
    effectiveJitterMs: 1.8,
    effectiveLossPct: 0,
    uptimePct24h: 99.92,
    stabilityScore: 95.8,
    stabilityGrade: 'excellent',
    rank: 4,
    bestProbeNodeId: 'center',
    bestProbeName: '上海主控探测点',
    bestOriginCountry: 'CN',
    bestOriginLat: 31.23,
    bestOriginLng: 121.47,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 4,
    sparkline: [48, 50, 49, 51, 49, 48, 52, 49, 48, 49, 50, 48, 49, 50, 49, 49],
    boundAgent: findDemoNode('node-jp-tyo'),
    perProbe: makePerProbe('srv-jp-tyo', '103.79.142.31', 'JP', '日本', '东京', 2497, 'Internet Initiative Japan', {
      center: { ms: 49.2, jitter: 1.8, loss: 0, carrier: '联通 9929', path: ['CN', 'JP'], hops: SAMPLE_HOPS_JP, httpMs: 94.2 },
      'node-hk-edge': { ms: 46.1, jitter: 1.5, loss: 0, carrier: 'IIJ', path: ['HK', 'JP'], hops: SAMPLE_HOPS_JP, httpMs: 88.5 },
      'node-jp-tyo': { ms: 1.8, jitter: 0.2, loss: 0, carrier: 'IIJ', path: ['JP'], hops: SAMPLE_HOPS_JP.slice(-2), httpMs: 12.1 },
      'node-de-fra': { ms: 214.0, jitter: 4.4, loss: 0, carrier: 'NTT', path: ['DE', 'US', 'JP'], hops: SAMPLE_HOPS_JP, httpMs: 312.0 },
    }),
  },
  {
    server: findDemoTarget('srv-us-lax'),
    probeNodeId: 'all',
    resolvedIp: '38.147.162.88',
    entryCountry: 'US',
    entryCountryName: '美国',
    entryCity: 'Los Angeles',
    entryAsn: 25820,
    entryOrg: 'IT7 Networks Inc.',
    primaryCarrier: 'CN2 GIA',
    carrierTags: ['CN2 GIA'],
    countryPath: ['CN', 'US'],
    hopCount: 4,
    isDetour: false,
    reachable: true,
    onlineProbes: 4,
    totalProbes: 4,
    dnsLatencyMs: 5.8,
    tcpMinMs: 134.2,
    tcpAvgMs: 138.4,
    tcpMaxMs: 144.8,
    tcpJitterMs: 2.6,
    tcpFailPct: 0,
    icmpMinMs: 133.1,
    icmpAvgMs: 137.0,
    icmpMaxMs: 142.0,
    icmpJitterMs: 2.1,
    icmpLossPct: 0,
    httpStatus: 200,
    httpMs: 248.6,
    effectiveMs: 138.4,
    effectiveJitterMs: 2.6,
    effectiveLossPct: 0,
    uptimePct24h: 99.85,
    stabilityScore: 92.6,
    stabilityGrade: 'excellent',
    rank: 5,
    bestProbeNodeId: 'node-jp-tyo',
    bestProbeName: '东京 IIJ 节点',
    bestOriginCountry: 'JP',
    bestOriginLat: 35.69,
    bestOriginLng: 139.69,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 5,
    sparkline: [137, 139, 138, 140, 136, 138, 141, 139, 138, 137, 139, 138, 140, 138, 137, 138],
    boundAgent: findDemoNode('node-us-lax'),
    perProbe: makePerProbe('srv-us-lax', '38.147.162.88', 'US', '美国', 'Los Angeles', 25820, 'IT7 Networks Inc.', {
      center: { ms: 138.4, jitter: 2.6, loss: 0, carrier: 'CN2 GIA', path: ['CN', 'US'], hops: SAMPLE_HOPS_US, httpMs: 248.6 },
      'node-hk-edge': { ms: 149.2, jitter: 3.0, loss: 0, carrier: 'PCCW', path: ['HK', 'US'], hops: SAMPLE_HOPS_US, httpMs: 265.0 },
      'node-jp-tyo': { ms: 102.5, jitter: 1.9, loss: 0, carrier: 'NTT', path: ['JP', 'US'], hops: SAMPLE_HOPS_US, httpMs: 184.2 },
      'node-de-fra': { ms: 144.8, jitter: 2.8, loss: 0, carrier: 'Cloudflare', path: ['DE', 'GB', 'US'], hops: SAMPLE_HOPS_US, httpMs: 251.4 },
    }),
  },
  {
    server: findDemoTarget('srv-de-fra'),
    probeNodeId: 'all',
    resolvedIp: '185.214.68.42',
    entryCountry: 'DE',
    entryCountryName: '德国',
    entryCity: 'Frankfurt',
    entryAsn: 24940,
    entryOrg: 'Hetzner Online GmbH',
    primaryCarrier: '联通 9929',
    carrierTags: ['联通 9929'],
    countryPath: ['CN', 'DE'],
    hopCount: 4,
    isDetour: false,
    reachable: true,
    onlineProbes: 4,
    totalProbes: 4,
    dnsLatencyMs: 6.2,
    tcpMinMs: 148.5,
    tcpAvgMs: 151.8,
    tcpMaxMs: 158.9,
    tcpJitterMs: 3.1,
    tcpFailPct: 0,
    icmpMinMs: 147.1,
    icmpAvgMs: 150.4,
    icmpMaxMs: 157.0,
    icmpJitterMs: 2.7,
    icmpLossPct: 0,
    effectiveMs: 151.8,
    effectiveJitterMs: 3.1,
    effectiveLossPct: 0,
    uptimePct24h: 99.64,
    stabilityScore: 89.2,
    stabilityGrade: 'good',
    rank: 6,
    bestProbeNodeId: 'node-de-fra',
    bestProbeName: '法兰克福探针节点',
    bestOriginCountry: 'DE',
    bestOriginLat: 50.11,
    bestOriginLng: 8.68,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 6,
    sparkline: [150, 152, 151, 154, 152, 149, 153, 151, 150, 152, 155, 152, 151, 150, 152, 152],
    boundAgent: findDemoNode('node-de-fra'),
    perProbe: makePerProbe('srv-de-fra', '185.214.68.42', 'DE', '德国', 'Frankfurt', 24940, 'Hetzner Online GmbH', {
      center: { ms: 151.8, jitter: 3.1, loss: 0, carrier: '联通 9929', path: ['CN', 'DE'], hops: SAMPLE_HOPS_DE },
      'node-hk-edge': { ms: 168.4, jitter: 3.8, loss: 0, carrier: 'CMI', path: ['HK', 'SG', 'DE'], hops: SAMPLE_HOPS_DE },
      'node-jp-tyo': { ms: 218.2, jitter: 4.5, loss: 0.4, carrier: 'IIJ', path: ['JP', 'DE'], hops: SAMPLE_HOPS_DE },
      'node-de-fra': { ms: 1.4, jitter: 0.2, loss: 0, carrier: '联通 9929', path: ['DE'], hops: SAMPLE_HOPS_DE.slice(-2) },
    }),
  },
  {
    server: findDemoTarget('srv-gb-lon'),
    probeNodeId: 'all',
    resolvedIp: '194.36.110.27',
    entryCountry: 'GB',
    entryCountryName: '英国',
    entryCity: 'London',
    entryAsn: 58453,
    entryOrg: 'China Mobile International UK',
    primaryCarrier: 'CMI',
    carrierTags: ['CMI', 'CMIN2'],
    countryPath: ['CN', 'HK', 'GB'],
    hopCount: 8,
    isDetour: false,
    reachable: true,
    onlineProbes: 4,
    totalProbes: 4,
    dnsLatencyMs: 7.5,
    tcpMinMs: 171.2,
    tcpAvgMs: 178.6,
    tcpMaxMs: 192.4,
    tcpJitterMs: 5.4,
    tcpFailPct: 0.5,
    icmpMinMs: 169.8,
    icmpAvgMs: 176.5,
    icmpMaxMs: 189.2,
    icmpJitterMs: 4.8,
    icmpLossPct: 0.8,
    effectiveMs: 178.6,
    effectiveJitterMs: 5.4,
    effectiveLossPct: 0.8,
    uptimePct24h: 98.42,
    stabilityScore: 81.5,
    stabilityGrade: 'good',
    rank: 7,
    bestProbeNodeId: 'node-de-fra',
    bestProbeName: '法兰克福探针节点',
    bestOriginCountry: 'DE',
    bestOriginLat: 50.11,
    bestOriginLng: 8.68,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 7,
    sparkline: [175, 180, 178, 182, 176, 179, 188, 177, 176, 178, 181, 179, 177, 180, 178, 179],
    perProbe: makePerProbe('srv-gb-lon', '194.36.110.27', 'GB', '英国', 'London', 58453, 'China Mobile International UK', {
      center: { ms: 178.6, jitter: 5.4, loss: 0.8, carrier: 'CMI', path: ['CN', 'HK', 'GB'], hops: SAMPLE_HOPS_DE },
      'node-hk-edge': { ms: 158.0, jitter: 3.4, loss: 0, carrier: 'CMI', path: ['HK', 'GB'], hops: SAMPLE_HOPS_DE },
      'node-jp-tyo': { ms: 205.6, jitter: 6.1, loss: 1.2, carrier: 'NTT', path: ['JP', 'GB'], hops: SAMPLE_HOPS_DE },
      'node-de-fra': { ms: 14.8, jitter: 0.8, loss: 0, carrier: 'CMI', path: ['DE', 'GB'], hops: SAMPLE_HOPS_DE.slice(-2) },
    }),
  },
  {
    server: findDemoTarget('srv-sg-ntt'),
    probeNodeId: 'all',
    resolvedIp: '103.112.44.91',
    entryCountry: 'SG',
    entryCountryName: '新加坡',
    entryCity: '新加坡',
    entryAsn: 2914,
    entryOrg: 'NTT America Singapore',
    primaryCarrier: '电信 163',
    carrierTags: ['电信 163', 'NTT'],
    countryPath: ['CN', 'US', 'JP', 'SG'],
    hopCount: 12,
    isDetour: true,
    detourReason: '亚太目标存在跨美绕路：CN → US → JP → SG',
    reachable: true,
    onlineProbes: 3,
    totalProbes: 4,
    dnsLatencyMs: 9.1,
    tcpMinMs: 242.0,
    tcpAvgMs: 268.5,
    tcpMaxMs: 312.4,
    tcpJitterMs: 18.6,
    tcpFailPct: 4.5,
    icmpMinMs: 239.0,
    icmpAvgMs: 265.2,
    icmpMaxMs: 308.0,
    icmpJitterMs: 16.4,
    icmpLossPct: 6.2,
    httpStatus: 200,
    httpMs: 418.0,
    effectiveMs: 268.5,
    effectiveJitterMs: 18.6,
    effectiveLossPct: 6.2,
    uptimePct24h: 94.1,
    stabilityScore: 61.2,
    stabilityGrade: 'fair',
    rank: 8,
    bestProbeNodeId: 'node-hk-edge',
    bestProbeName: '香港 BGP 探测节点',
    bestOriginCountry: 'HK',
    bestOriginLat: 22.32,
    bestOriginLng: 114.17,
    latestTestedAt: ISO_NOW,
    latestTestedUnix: NOW_SEC - 8,
    sparkline: [250, 268, 290, 255, 272, 310, 266, 260, 278, 295, 262, 268, 270, 265, 274, 269],
    perProbe: makePerProbe('srv-sg-ntt', '103.112.44.91', 'SG', '新加坡', '新加坡', 2914, 'NTT America Singapore', {
      center: { ms: 268.5, jitter: 18.6, loss: 6.2, carrier: '电信 163', path: ['CN', 'US', 'JP', 'SG'], hops: SAMPLE_HOPS_SG_DETOUR, detour: true, detourReason: '亚太目标存在跨美绕路：CN → US → JP → SG', httpMs: 418.0 },
      'node-hk-edge': { ms: 34.2, jitter: 1.4, loss: 0, carrier: 'NTT', path: ['HK', 'SG'], hops: SAMPLE_HOPS_HK, httpMs: 65.2 },
      'node-jp-tyo': { ms: 68.5, jitter: 2.2, loss: 0, carrier: 'NTT', path: ['JP', 'SG'], hops: SAMPLE_HOPS_JP, httpMs: 118.4 },
      'node-de-fra': { ms: 162.8, jitter: 4.1, loss: 1.0, carrier: 'NTT', path: ['DE', 'SG'], hops: SAMPLE_HOPS_DE, httpMs: 256.0 },
    }),
  },
]

export const DEMO_ALERT_EVENTS: AlertEvent[] = [
  {
    id: 101,
    ruleId: 'rule-detour',
    ruleName: '亚太绕路监测',
    targetId: 'srv-sg-ntt',
    targetName: '新加坡 NTT 边缘节点',
    probeNodeId: 'center',
    probeNodeName: '上海主控探测点',
    eventType: 'detour',
    severity: 'warn',
    title: '新加坡 NTT 边缘节点 检测到跨洲绕路',
    detail: '上海主控探测点路径发生绕路：CN → US → JP → SG，当前延迟 268.5 ms',
    metricValue: 268.5,
    tsUnix: NOW_SEC - 420,
    timestamp: new Date((NOW_SEC - 420) * 1000).toISOString(),
  },
  {
    id: 102,
    ruleId: 'rule-loss',
    ruleName: '丢包率超限告警',
    targetId: 'srv-sg-ntt',
    targetName: '新加坡 NTT 边缘节点',
    probeNodeId: 'center',
    probeNodeName: '上海主控探测点',
    eventType: 'loss',
    severity: 'warn',
    title: '新加坡 NTT 边缘节点 丢包率达 6.2%',
    detail: '连续 3 轮检测丢包率超过阈值 5%，ICMP 抖动 16.4 ms',
    metricValue: 6.2,
    tsUnix: NOW_SEC - 1250,
    timestamp: new Date((NOW_SEC - 1250) * 1000).toISOString(),
  },
  {
    id: 103,
    ruleId: 'rule-outage',
    ruleName: '核心网关离线通知',
    targetId: 'srv-gb-lon',
    targetName: '伦敦 CMI 备援网关',
    probeNodeId: 'node-jp-tyo',
    probeNodeName: '东京 IIJ 节点',
    eventType: 'recovery',
    severity: 'resolved',
    title: '伦敦 CMI 备援网关 已恢复连通',
    detail: 'TCPing 恢复正常（178.6 ms），故障历时 45 秒',
    metricValue: 178.6,
    tsUnix: NOW_SEC - 3600,
    timestamp: new Date((NOW_SEC - 3600) * 1000).toISOString(),
  },
  {
    id: 104,
    ruleId: 'rule-cpu',
    ruleName: '目标主机高负载告警',
    targetId: 'node-us-lax',
    targetName: '洛杉矶 CN2 主机',
    eventType: 'cpu',
    severity: 'info',
    title: '洛杉矶 CN2 主机 CPU 峰值 78.4%',
    detail: '1 分钟负载 2.48，内存使用 74%，当前已回落至安全区间',
    metricValue: 78.4,
    tsUnix: NOW_SEC - 5400,
    timestamp: new Date((NOW_SEC - 5400) * 1000).toISOString(),
  },
]

export const DEMO_ALERT_RULES: AlertRule[] = [
  {
    id: 'rule-outage',
    name: '核心网关离线通知',
    ruleType: 'outage',
    scope: {},
    threshold: 1,
    consecutive: 3,
    cooldownSec: 300,
    channelIds: ['ch-tg', 'ch-feishu'],
    notifyRecovery: true,
    enabled: true,
  },
  {
    id: 'rule-loss',
    name: '高丢包预警 (>5%)',
    ruleType: 'loss',
    scope: {},
    threshold: 5,
    consecutive: 3,
    cooldownSec: 600,
    channelIds: ['ch-feishu'],
    notifyRecovery: true,
    enabled: true,
  },
  {
    id: 'rule-detour',
    name: '跨洲绕路与路由漂移',
    ruleType: 'detour',
    scope: {},
    threshold: 1,
    consecutive: 2,
    cooldownSec: 1800,
    channelIds: ['ch-tg'],
    notifyRecovery: false,
    enabled: true,
  },
  {
    id: 'rule-cpu',
    name: '目标主机 CPU 过载 (>85%)',
    ruleType: 'cpu',
    scope: {},
    threshold: 85,
    consecutive: 5,
    cooldownSec: 900,
    channelIds: ['ch-webhook'],
    notifyRecovery: true,
    enabled: true,
  },
]

export const DEMO_ALERT_CHANNELS: AlertChannel[] = [
  {
    id: 'ch-tg',
    name: '运维值班 Telegram',
    channelType: 'telegram',
    config: { botToken: '123456:AA****demo', chatId: '-100192837465', apiBase: 'https://api.telegram.org' },
    enabled: true,
  },
  {
    id: 'ch-feishu',
    name: '飞书网络监控群',
    channelType: 'feishu',
    config: { webhookUrl: 'https://open.feishu.cn/open-apis/bot/v2/hook/demo-token', secret: 'demo-secret' },
    enabled: true,
  },
  {
    id: 'ch-webhook',
    name: '通用 Webhook 回调',
    channelType: 'webhook',
    config: { url: 'https://ops.example.com/hooks/owncore', method: 'POST' },
    enabled: true,
  },
]

function buildStabilityStats(probeId: string): ServerStabilityStat[] {
  return DEMO_AGG_SERVERS.map((agg) => {
    const p = probeId !== 'all' ? agg.perProbe?.find((x) => x.probeNodeId === probeId) : undefined
    const avgMs = p?.latestSample?.effectiveMs ?? agg.effectiveMs
    const jitter = p?.latestSample?.effectiveJitterMs ?? agg.effectiveJitterMs
    const loss = p?.latestSample?.effectiveLossPct ?? agg.effectiveLossPct
    const path = p?.latestTrace?.countryPath ?? agg.countryPath
    const detour = p?.latestTrace?.isDetour ?? agg.isDetour
    const score = p?.stabilityScore ?? agg.stabilityScore
    const grade = p?.stabilityGrade ?? agg.stabilityGrade
    return {
      serverId: agg.server.id,
      serverName: agg.server.name,
      hidden: Boolean(agg.server.hidden),
      groupName: agg.server.groupName,
      host: agg.server.host,
      resolvedIp: agg.resolvedIp,
      tcpPort: agg.server.tcpPort,
      entryCountry: agg.entryCountry,
      entryCountryName: agg.entryCountryName,
      entryCity: agg.entryCity,
      entryAsn: agg.entryAsn,
      entryOrg: agg.entryOrg,
      primaryCarrier: p?.latestTrace?.primaryCarrier ?? agg.primaryCarrier,
      sampleCount: 5760,
      okCount: Math.round(5760 * (agg.uptimePct24h / 100)),
      failCount: Math.round(5760 * (1 - agg.uptimePct24h / 100)),
      uptimePct: agg.uptimePct24h,
      latencyMinMs: Number((avgMs * 0.92).toFixed(1)),
      latencyAvgMs: avgMs,
      latencyP50Ms: Number((avgMs * 0.99).toFixed(1)),
      latencyP95Ms: Number((avgMs + jitter * 2.1).toFixed(1)),
      latencyP99Ms: Number((avgMs + jitter * 3.4).toFixed(1)),
      latencyMaxMs: Number((avgMs + jitter * 4.5).toFixed(1)),
      jitterAvgMs: jitter,
      lossAvgPct: loss,
      lossMaxPct: Number((loss * 2.4).toFixed(1)),
      outageCount: agg.server.id === 'srv-sg-ntt' ? 3 : agg.server.id === 'srv-gb-lon' ? 1 : 0,
      routeCheckCount: 480,
      routeChangeCount: agg.server.id === 'srv-sg-ntt' ? 2 : 0,
      detourCount: detour ? 12 : 0,
      latestPath: path,
      latestDetour: detour,
      latestDetourReason: agg.detourReason,
      latestReachable: agg.reachable,
      latestLatencyMs: avgMs,
      latestTestedAt: ISO_NOW,
      stabilityScore: score,
      stabilityGrade: grade,
      timeline: makeTimeline(avgMs, jitter, loss, 36, 600),
    }
  })
}

export function getDemoBootstrap(): BootstrapResponse {
  const agents = DEMO_NODES.filter((n) => n.role === 'agent' || n.role === 'both')
  return {
    siteName: DEMO_SETTINGS.siteName,
    version: 'v1.0.4-demo',
    monitoringEnabled: DEMO_SETTINGS.monitoringEnabled,
    centerProbeEnabled: DEMO_SETTINGS.centerProbeEnabled,
    probeIntervalSec: DEMO_SETTINGS.probeIntervalSec,
    samplesPerRound: DEMO_SETTINGS.samplesPerRound,
    timeoutSec: DEMO_SETTINGS.timeoutSec,
    routeCheckEvery: DEMO_SETTINGS.routeCheckEvery,
    requireLogin: DEMO_SETTINGS.requireLogin,
    guestPrivacyMode: DEMO_SETTINGS.guestPrivacyMode,
    privacyEnforced: false,
    authenticated: true,
    adminUser: 'admin',
    probes: DEMO_NODES.filter((n) => n.role !== 'agent'),
    agentCount: agents.length,
    onlineAgentCount: agents.filter((a) => a.status === 'online').length,
    geoStatus: DEMO_GEO_STATUS,
    icpEnabled: DEMO_SETTINGS.icpEnabled,
    icpNumber: DEMO_SETTINGS.icpEnabled ? DEMO_SETTINGS.icpNumber : '',
    icpUrl: DEMO_SETTINGS.icpEnabled ? DEMO_SETTINGS.icpUrl : '',
    publicSecurityNumber: DEMO_SETTINGS.icpEnabled
      ? DEMO_SETTINGS.publicSecurityNumber
      : '',
  }
}

export function getDemoOverview(probeId = 'all'): DashboardOverviewResponse {
  const servers = DEMO_AGG_SERVERS.map((agg) => {
    if (probeId === 'all') return agg
    const p = agg.perProbe?.find((x) => x.probeNodeId === probeId)
    if (!p || !p.latestSample) return { ...agg, probeNodeId: probeId }
    const s = p.latestSample
    const t = p.latestTrace
    return {
      ...agg,
      probeNodeId: probeId,
      dnsLatencyMs: s.dnsMs,
      tcpMinMs: s.tcpMinMs,
      tcpAvgMs: s.tcpAvgMs,
      tcpMaxMs: s.tcpMaxMs,
      tcpJitterMs: s.tcpJitterMs,
      tcpFailPct: s.tcpFailPct,
      icmpMinMs: s.icmpMinMs,
      icmpAvgMs: s.icmpAvgMs,
      icmpMaxMs: s.icmpMaxMs,
      icmpJitterMs: s.icmpJitterMs,
      icmpLossPct: s.icmpLossPct,
      httpStatus: s.httpStatus,
      httpMs: s.httpMs,
      effectiveMs: s.effectiveMs,
      effectiveJitterMs: s.effectiveJitterMs,
      effectiveLossPct: s.effectiveLossPct,
      reachable: s.reachable,
      entryCity: t?.entryCity ?? agg.entryCity,
      primaryCarrier: t?.primaryCarrier ?? agg.primaryCarrier,
      carrierTags: t?.carrierTags ?? agg.carrierTags,
      countryPath: t?.countryPath ?? agg.countryPath,
      hopCount: t?.hopCount ?? agg.hopCount,
      isDetour: t?.isDetour ?? false,
      detourReason: t?.detourReason,
      stabilityScore: p.stabilityScore,
      stabilityGrade: p.stabilityGrade,
      bestProbeNodeId: p.probeNodeId,
      bestProbeName: p.probeName,
      bestOriginCountry: p.probeRegionCode,
      bestOriginLat: p.originLatitude,
      bestOriginLng: p.originLongitude,
    }
  })

  const probes = DEMO_NODES.filter((n) => n.role !== 'agent')
  const agents = DEMO_NODES.filter((n) => n.role === 'agent' || n.role === 'both')
  const onlineServers = servers.filter((s) => s.reachable).length

  return {
    probeId,
    probeName:
      probeId === 'all'
        ? '全部汇聚视图'
        : probes.find((p) => p.id === probeId)?.name ?? probeId,
    monitoringEnabled: DEMO_SETTINGS.monitoringEnabled,
    privacyEnforced: false,
    generatedAt: ISO_NOW,
    probes,
    servers,
    topFastest: [...servers].sort((a, b) => a.effectiveMs - b.effectiveMs).slice(0, 10),
    kpis: {
      totalServers: servers.length,
      onlineServers,
      offlineServers: servers.length - onlineServers,
      avgLatencyMs: Number(
        (servers.reduce((acc, s) => acc + s.effectiveMs, 0) / Math.max(1, servers.length)).toFixed(1),
      ),
      avgLossPct: Number(
        (servers.reduce((acc, s) => acc + s.effectiveLossPct, 0) / Math.max(1, servers.length)).toFixed(2),
      ),
      avgScore: Number(
        (servers.reduce((acc, s) => acc + s.stabilityScore, 0) / Math.max(1, servers.length)).toFixed(1),
      ),
      detourCount: servers.filter((s) => s.isDetour).length,
      onlineProbes: probes.filter((p) => p.status === 'online').length,
      totalProbes: probes.length,
      onlineAgents: agents.filter((a) => a.status === 'online').length,
      totalAgents: agents.length,
    },
  }
}

export function getDemoServerDetail(serverId: string, range: string): ServerDetailView {
  const agg = DEMO_AGG_SERVERS.find((s) => s.server.id === serverId) ?? DEMO_AGG_SERVERS[0]
  return {
    summary: agg,
    range,
    perProbe: agg.perProbe ?? [],
    timeline: makeTimeline(agg.effectiveMs, agg.effectiveJitterMs, agg.effectiveLossPct, 48, 300),
    boundAgent: agg.boundAgent,
    agentHistory:
      agg.boundAgent?.id === 'node-hk-edge'
        ? agentHistHK
        : agg.boundAgent?.id === 'node-cn-sz'
          ? agentHistSZ
          : agg.boundAgent?.id === 'node-jp-tyo'
            ? agentHistJP
            : agg.boundAgent?.id === 'node-us-lax'
              ? agentHistUS
              : agg.boundAgent?.id === 'node-de-fra'
                ? agentHistDE
                : undefined,
    recentAlerts: DEMO_ALERT_EVENTS.filter((e) => e.targetId === agg.server.id),
  }
}

export function getDemoMonitor(
  probeId: string,
  range: TimeRange,
  serverId = '',
): DashboardMonitorResponse {
  const ov = getDemoOverview(probeId)
  const targetSrv = serverId
    ? ov.servers.find((s) => s.server.id === serverId)
    : undefined
  const baseMs = targetSrv ? targetSrv.effectiveMs : 118
  const baseJitter = targetSrv ? targetSrv.effectiveJitterMs : 6.2
  const baseLoss = targetSrv ? targetSrv.effectiveLossPct : 1.1
  return {
    probeId,
    range,
    serverId,
    monitoringEnabled: DEMO_SETTINGS.monitoringEnabled,
    policy: {
      probeIntervalSec: DEMO_SETTINGS.probeIntervalSec,
      samplesPerRound: DEMO_SETTINGS.samplesPerRound,
      timeoutSec: DEMO_SETTINGS.timeoutSec,
      routeCheckEvery: DEMO_SETTINGS.routeCheckEvery,
      concurrency: DEMO_SETTINGS.concurrency,
    },
    kpis: {
      totalServers: ov.servers.length,
      onlineServers: ov.servers.filter((s) => s.reachable).length,
      avgLatencyMs: ov.kpis?.avgLatencyMs ?? 119.4,
      p95LatencyMs: 146.8,
      avgLossPct: ov.kpis?.avgLossPct ?? 1.16,
      avgUptimePct: 98.65,
      activeAlerts: DEMO_ALERT_EVENTS.length,
    },
    timeline: makeTimeline(
      baseMs,
      baseJitter,
      baseLoss,
      48,
      range === '1h' ? 120 : range === '6h' ? 600 : 1800,
    ),
    servers: ov.servers,
    recentAlerts: DEMO_ALERT_EVENTS,
  }
}

export function getDemoAgents(): AgentsListResponse {
  const agents = DEMO_NODES.filter((n) => n.role === 'agent' || n.role === 'both')
  return {
    agents,
    online: agents.filter((a) => a.status === 'online').length,
    total: agents.length,
    privacyEnforced: false,
  }
}

export function getDemoAgentHistory(nodeId: string, range: string): AgentHistoryResponse {
  const node = DEMO_NODES.find((n) => n.id === nodeId) ?? DEMO_NODES[1]
  const map: Record<string, HostMetric[]> = {
    'node-hk-edge': agentHistHK,
    'node-cn-sz': agentHistSZ,
    'node-jp-tyo': agentHistJP,
    'node-us-lax': agentHistUS,
    'node-de-fra': agentHistDE,
  }
  return {
    node,
    range,
    history: map[node.id] ?? agentHistHK,
  }
}

export function getDemoReport(probeId: string, range: ReportRange): StabilitySummary {
  const servers = buildStabilityStats(probeId)
  const probe = DEMO_NODES.find((n) => n.id === probeId)
  const rangeSec = range === '24h' ? 86400 : range === '7d' ? 7 * 86400 : 30 * 86400
  return {
    range,
    probeNodeId: probeId,
    probeNodeName: probeId === 'all' ? '全部汇聚视图' : probe?.name ?? probeId,
    generatedAt: ISO_NOW,
    fromUnix: NOW_SEC - rangeSec,
    toUnix: NOW_SEC,
    serverCount: servers.length,
    onlineServerCount: servers.filter((s) => s.latestReachable).length,
    totalSamples: servers.reduce((acc, s) => acc + s.sampleCount, 0),
    overallUptimePct: 98.65,
    overallAvgLatencyMs: 119.4,
    overallP95LatencyMs: 146.8,
    overallAvgLossPct: 1.16,
    overallJitterMs: 5.4,
    stabilityScore: 86.4,
    stabilityGrade: 'good',
    gradeDistribution: {
      excellent: servers.filter((s) => s.stabilityGrade === 'excellent').length,
      good: servers.filter((s) => s.stabilityGrade === 'good').length,
      fair: servers.filter((s) => s.stabilityGrade === 'fair').length,
      poor: servers.filter((s) => s.stabilityGrade === 'poor').length,
    },
    totalOutages: 4,
    totalRouteChanges: 2,
    totalAlerts: DEMO_ALERT_EVENTS.length,
    bestServerId: 'srv-cn-hz',
    bestServerName: '杭州阿里云 BGP 节点',
    bestServerScore: 99.1,
    worstServerId: 'srv-sg-ntt',
    worstServerName: '新加坡 NTT 边缘节点',
    worstServerScore: 61.2,
    summary:
      '周期内全网核心链路整体运行良好，香港 CN2 GIA 与东京 9929 节点可用率超过 99.9%，新加坡 NTT 边缘节点出现经北美绕路与轻微丢包，建议切换至香港中转或优质直连骨干。',
    recommendations: [
      '香港核心网关 GIA（98.4 分）与东京 IIJ 节点（95.8 分）在多探针视角下均表现极佳，推荐作为主力入口承载核心业务流量。',
      '新加坡 NTT 边缘节点（61.2 分）在上海电信视角下检测到跨美绕路（CN → US → JP → SG）且丢包达 6.2%，建议优先从香港 BGP 探测点分流或排查上游路由策略。',
    ],
    timeline: makeTimeline(118, 5.5, 1.1, 48, Math.floor(rangeSec / 48)),
    servers,
    recentEvents: DEMO_ALERT_EVENTS,
  }
}

/* -------------------------------------------------------------------------- */
/* Demo Data: Time-Window Ping Change Analysis & Archived Reports             */
/* -------------------------------------------------------------------------- */

export const DEMO_REPORT_WINDOWS: ReportTimeWindow[] = [
  {
    id: 'win-off-peak',
    name: '凌晨低峰',
    slug: 'off_peak',
    startMinute: 0,
    endMinute: 420,
    startTime: '00:00',
    endTime: '07:00',
    isBaseline: true,
    enabled: true,
    autoArchive: true,
    autoNotify: false,
    channelIds: [],
    probeScope: 'all_aggregate',
    probeNodeIds: [],
    sortOrder: 1,
    createdAt: ISO_NOW,
    updatedAt: ISO_NOW,
  },
  {
    id: 'win-morning-peak',
    name: '早高峰',
    slug: 'morning_peak',
    startMinute: 420,
    endMinute: 660,
    startTime: '07:00',
    endTime: '11:00',
    isBaseline: false,
    enabled: true,
    autoArchive: true,
    autoNotify: false,
    channelIds: [],
    probeScope: 'all_aggregate',
    probeNodeIds: [],
    sortOrder: 2,
    createdAt: ISO_NOW,
    updatedAt: ISO_NOW,
  },
  {
    id: 'win-daytime',
    name: '日间平峰',
    slug: 'daytime',
    startMinute: 660,
    endMinute: 1140,
    startTime: '11:00',
    endTime: '19:00',
    isBaseline: false,
    enabled: true,
    autoArchive: true,
    autoNotify: false,
    channelIds: [],
    probeScope: 'all_aggregate',
    probeNodeIds: [],
    sortOrder: 3,
    createdAt: ISO_NOW,
    updatedAt: ISO_NOW,
  },
  {
    id: 'win-evening-peak',
    name: '晚高峰',
    slug: 'evening_peak',
    startMinute: 1140,
    endMinute: 1440,
    startTime: '19:00',
    endTime: '24:00',
    isBaseline: false,
    enabled: true,
    autoArchive: true,
    autoNotify: true,
    channelIds: ['ch-feishu', 'ch-tg'],
    probeScope: 'all_and_each',
    probeNodeIds: [],
    sortOrder: 4,
    createdAt: ISO_NOW,
    updatedAt: ISO_NOW,
  },
]

interface DemoServerWindowProfile {
  offPeakMs: number
  morningFactor: number
  daytimeFactor: number
  eveningFactor: number
  offPeakLoss: number
  eveningLoss: number
  offPeakJitter: number
  eveningJitter: number
}

const DEMO_SERVER_PROFILES: Record<string, DemoServerWindowProfile> = {
  'srv-cn-hz': {
    offPeakMs: 8.8,
    morningFactor: 1.04,
    daytimeFactor: 1.03,
    eveningFactor: 1.09,
    offPeakLoss: 0.0,
    eveningLoss: 0.0,
    offPeakJitter: 0.5,
    eveningJitter: 0.9,
  },
  'srv-cn-sz': {
    offPeakMs: 23.6,
    morningFactor: 1.05,
    daytimeFactor: 1.04,
    eveningFactor: 1.12,
    offPeakLoss: 0.0,
    eveningLoss: 0.05,
    offPeakJitter: 0.8,
    eveningJitter: 1.5,
  },
  'srv-hk-gia': {
    offPeakMs: 31.8,
    morningFactor: 1.04,
    daytimeFactor: 1.03,
    eveningFactor: 1.13,
    offPeakLoss: 0.0,
    eveningLoss: 0.05,
    offPeakJitter: 0.9,
    eveningJitter: 1.6,
  },
  'srv-jp-tyo': {
    offPeakMs: 46.2,
    morningFactor: 1.08,
    daytimeFactor: 1.05,
    eveningFactor: 1.27,
    offPeakLoss: 0.0,
    eveningLoss: 0.35,
    offPeakJitter: 1.3,
    eveningJitter: 3.1,
  },
  'srv-us-lax': {
    offPeakMs: 132.4,
    morningFactor: 1.04,
    daytimeFactor: 1.02,
    eveningFactor: 1.14,
    offPeakLoss: 0.0,
    eveningLoss: 0.15,
    offPeakJitter: 2.0,
    eveningJitter: 3.4,
  },
  'srv-de-fra': {
    offPeakMs: 146.0,
    morningFactor: 1.06,
    daytimeFactor: 1.04,
    eveningFactor: 1.24,
    offPeakLoss: 0.05,
    eveningLoss: 0.65,
    offPeakJitter: 2.4,
    eveningJitter: 5.2,
  },
  'srv-gb-lon': {
    offPeakMs: 162.4,
    morningFactor: 1.1,
    daytimeFactor: 1.06,
    eveningFactor: 1.38,
    offPeakLoss: 0.2,
    eveningLoss: 2.8,
    offPeakJitter: 3.6,
    eveningJitter: 9.8,
  },
  'srv-sg-ntt': {
    offPeakMs: 184.0,
    morningFactor: 1.25,
    daytimeFactor: 1.18,
    eveningFactor: 1.74,
    offPeakLoss: 1.1,
    eveningLoss: 8.6,
    offPeakJitter: 7.4,
    eveningJitter: 24.5,
  },
}

function round1(n: number): number {
  return Number(n.toFixed(1))
}

function round2(n: number): number {
  return Number(n.toFixed(2))
}

function scoreToGrade(score: number): string {
  if (score >= 90) return 'excellent'
  if (score >= 75) return 'good'
  if (score >= 55) return 'fair'
  return 'poor'
}

function computeDemoScore(avgMs: number, jitterMs: number, lossPct: number, uptimePct: number): number {
  const latPenalty = Math.max(0, (avgMs - 30) * 0.085)
  const jitPenalty = jitterMs * 0.55
  const lossPenalty = lossPct * 3.1
  const upPenalty = Math.max(0, (100 - uptimePct) * 2.2)
  return round1(Math.max(18, Math.min(99.6, 100 - latPenalty - jitPenalty - lossPenalty - upPenalty)))
}

function makeEmptyDelta(referenceLabel?: string): MetricDelta {
  return {
    available: false,
    referenceLabel,
    refAvgMs: 0,
    refP95Ms: 0,
    refJitterMs: 0,
    refLossPct: 0,
    refUptimePct: 0,
    refScore: 0,
    avgMsDelta: 0,
    avgMsPct: 0,
    p95MsDelta: 0,
    p95MsPct: 0,
    jitterMsDelta: 0,
    lossPctDelta: 0,
    uptimePctDelta: 0,
    scoreDelta: 0,
    severity: 'stable',
  }
}

function computeDemoDelta(
  cur: {
    avgMs: number
    p95Ms: number
    jitterMs: number
    lossPct: number
    uptimePct: number
    score: number
  },
  ref: {
    avgMs: number
    p95Ms: number
    jitterMs: number
    lossPct: number
    uptimePct: number
    score: number
  },
  referenceLabel: string,
): MetricDelta {
  const avgMsDelta = round1(cur.avgMs - ref.avgMs)
  const avgMsPct = ref.avgMs > 0 ? round1((avgMsDelta / ref.avgMs) * 100) : 0
  const p95MsDelta = round1(cur.p95Ms - ref.p95Ms)
  const p95MsPct = ref.p95Ms > 0 ? round1((p95MsDelta / ref.p95Ms) * 100) : 0
  const jitterMsDelta = round1(cur.jitterMs - ref.jitterMs)
  const lossPctDelta = round2(cur.lossPct - ref.lossPct)
  const uptimePctDelta = round2(cur.uptimePct - ref.uptimePct)
  const scoreDelta = round1(cur.score - ref.score)

  let severity: DeltaSeverity = 'stable'
  if (avgMsPct >= 30 || avgMsDelta >= 40 || lossPctDelta >= 3 || scoreDelta <= -12) {
    severity = 'degraded'
  } else if (avgMsPct >= 15 || avgMsDelta >= 15 || lossPctDelta >= 1 || scoreDelta <= -5) {
    severity = 'elevated'
  } else if (avgMsPct <= -10 || avgMsDelta <= -8 || scoreDelta >= 5) {
    severity = 'improved'
  }

  return {
    available: true,
    referenceLabel,
    refAvgMs: round1(ref.avgMs),
    refP95Ms: round1(ref.p95Ms),
    refJitterMs: round1(ref.jitterMs),
    refLossPct: round2(ref.lossPct),
    refUptimePct: round2(ref.uptimePct),
    refScore: round1(ref.score),
    avgMsDelta,
    avgMsPct,
    p95MsDelta,
    p95MsPct,
    jitterMsDelta,
    lossPctDelta,
    uptimePctDelta,
    scoreDelta,
    severity,
  }
}

function windowFactorFor(
  win: ReportTimeWindow,
  prof: DemoServerWindowProfile,
  dayType: DayTypeFilter,
): { factor: number; loss: number; jitter: number } {
  const slug = (win.slug || win.name).toLowerCase()
  const weekendBoost = dayType === 'weekend' ? 1.04 : dayType === 'weekday' ? 0.98 : 1
  if (win.isBaseline || slug.includes('off') || win.startMinute < 360) {
    return {
      factor: 1,
      loss: prof.offPeakLoss,
      jitter: prof.offPeakJitter,
    }
  }
  if (slug.includes('morning') || (win.startMinute >= 360 && win.startMinute < 660)) {
    const f =
      dayType === 'weekend'
        ? 1 + (prof.morningFactor - 1) * 0.65
        : prof.morningFactor
    return {
      factor: f,
      loss: round2(prof.offPeakLoss + (prof.eveningLoss - prof.offPeakLoss) * 0.25),
      jitter: round1(prof.offPeakJitter + (prof.eveningJitter - prof.offPeakJitter) * 0.28),
    }
  }
  if (slug.includes('evening') || win.startMinute >= 1080) {
    return {
      factor: 1 + (prof.eveningFactor - 1) * weekendBoost,
      loss: round2(prof.eveningLoss * weekendBoost),
      jitter: round1(prof.eveningJitter * weekendBoost),
    }
  }
  return {
    factor: prof.daytimeFactor,
    loss: round2(prof.offPeakLoss + (prof.eveningLoss - prof.offPeakLoss) * 0.18),
    jitter: round1(prof.offPeakJitter + (prof.eveningJitter - prof.offPeakJitter) * 0.2),
  }
}

function formatDateOffset(daysAgo: number): { dateStr: string; isWeekend: boolean; dayStartUnix: number } {
  const d = new Date((NOW_SEC - daysAgo * 86400) * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  const dateStr = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  const dow = d.getDay()
  const dayStart = new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, 0, 0)
  return {
    dateStr,
    isWeekend: dow === 0 || dow === 6,
    dayStartUnix: Math.floor(dayStart.getTime() / 1000),
  }
}

function probeScaleFactor(probeId: string): number {
  if (probeId === 'node-hk-edge') return 0.78
  if (probeId === 'node-jp-tyo') return 0.92
  if (probeId === 'node-de-fra') return 1.12
  return 1
}

export function getDemoWindowAnalysis(
  params: {
    probeId?: string
    range?: ReportRange
    dayType?: DayTypeFilter
    group?: string
    serverId?: string
  },
  customWindows?: ReportTimeWindow[],
): TimeWindowAnalysis {
  const probeId = params.probeId || 'all'
  const range: ReportRange = params.range || '7d'
  const dayType: DayTypeFilter = params.dayType || 'all'
  const groupFilter = (params.group || '').trim()
  const serverFilter = (params.serverId || '').trim()

  const activeWindows = (customWindows ?? DEMO_REPORT_WINDOWS)
    .filter((w) => w.enabled)
    .sort((a, b) => a.sortOrder - b.sortOrder)
  const windowsList = activeWindows.length > 0 ? activeWindows : DEMO_REPORT_WINDOWS
  const baselineWin = windowsList.find((w) => w.isBaseline) ?? windowsList[0]
  const probe = DEMO_NODES.find((n) => n.id === probeId)
  const probeName = probeId === 'all' ? '全部汇聚视图' : probe?.name ?? probeId
  const pScale = probeScaleFactor(probeId)

  const allGroups = Array.from(
    new Set(
      DEMO_AGG_SERVERS.map((s) => s.server.groupName).filter((g): g is string => Boolean(g)),
    ),
  )

  const matchedAgg = DEMO_AGG_SERVERS.filter((s) => {
    if (groupFilter && s.server.groupName !== groupFilter) return false
    if (serverFilter && s.server.id !== serverFilter) return false
    return true
  })

  const rangeDays = range === '24h' ? 2 : range === '7d' ? 7 : 14
  const rangeSec = range === '24h' ? 86400 : range === '7d' ? 7 * 86400 : 30 * 86400
  const samplesPerDayPerWindow = 180

  const serverBreakdowns: ServerWindowBreakdown[] = matchedAgg.map((agg, sIdx) => {
    const prof = DEMO_SERVER_PROFILES[agg.server.id] ?? {
      offPeakMs: agg.effectiveMs * 0.9,
      morningFactor: 1.08,
      daytimeFactor: 1.04,
      eveningFactor: 1.28,
      offPeakLoss: 0,
      eveningLoss: 1.2,
      offPeakJitter: 1.8,
      eveningJitter: 4.8,
    }

    const rawBuckets = windowsList.map((w) => {
      const wf = windowFactorFor(w, prof, dayType)
      const avgMs = round1(prof.offPeakMs * wf.factor * pScale)
      const jitter = round1(wf.jitter * pScale)
      const p95Ms = round1(avgMs + jitter * 2.2)
      const maxMs = round1(p95Ms + jitter * 1.9)
      const minMs = round1(Math.max(1.8, avgMs - jitter * 1.25))
      const loss = round2(wf.loss)
      const uptime = round2(Math.max(82, Math.min(100, 100 - loss * 0.72)))
      const score = computeDemoScore(avgMs, jitter, loss, uptime)
      const sampleCount = samplesPerDayPerWindow * rangeDays
      const okCount = Math.round(sampleCount * (uptime / 100))
      return {
        window: w,
        avgMs,
        p95Ms,
        maxMs,
        minMs,
        jitter,
        loss,
        uptime,
        score,
        sampleCount,
        okCount,
      }
    })

    const baseRaw = rawBuckets.find((b) => b.window.id === baselineWin.id) ?? rawBuckets[0]

    const buckets: WindowMetricBucket[] = rawBuckets.map((b) => {
      const isBase = b.window.id === baseRaw.window.id
      const delta = isBase
        ? makeEmptyDelta(baseRaw.window.name)
        : computeDemoDelta(
            {
              avgMs: b.avgMs,
              p95Ms: b.p95Ms,
              jitterMs: b.jitter,
              lossPct: b.loss,
              uptimePct: b.uptime,
              score: b.score,
            },
            {
              avgMs: baseRaw.avgMs,
              p95Ms: baseRaw.p95Ms,
              jitterMs: baseRaw.jitter,
              lossPct: baseRaw.loss,
              uptimePct: baseRaw.uptime,
              score: baseRaw.score,
            },
            baseRaw.window.name,
          )
      return {
        windowId: b.window.id,
        windowName: b.window.name,
        startTime: b.window.startTime,
        endTime: b.window.endTime,
        isBaseline: isBase,
        sampleCount: b.sampleCount,
        okCount: b.okCount,
        uptimePct: b.uptime,
        latencyMinMs: b.minMs,
        latencyAvgMs: b.avgMs,
        latencyP50Ms: round1(b.avgMs * 0.98),
        latencyP95Ms: b.p95Ms,
        latencyMaxMs: b.maxMs,
        jitterAvgMs: b.jitter,
        lossAvgPct: b.loss,
        outageCount: b.loss >= 5 ? 2 : b.loss >= 2 ? 1 : 0,
        routeChangeCount: agg.server.id === 'srv-sg-ntt' && !isBase ? 1 : 0,
        detourCount: agg.isDetour ? 6 : 0,
        stabilityScore: b.score,
        stabilityGrade: scoreToGrade(b.score),
        vsBaseline: delta,
      }
    })

    let worstBucket = buckets.find((b) => !b.isBaseline) ?? buckets[0]
    for (const b of buckets) {
      if (b.isBaseline) continue
      if (b.vsBaseline.avgMsPct > worstBucket.vsBaseline.avgMsPct) {
        worstBucket = b
      }
    }

    const dailyTrends: DailyWindowTrendPoint[] = []
    for (let d = rangeDays - 1; d >= 0; d--) {
      const { dateStr, isWeekend } = formatDateOffset(d)
      if (dayType === 'weekday' && isWeekend) continue
      if (dayType === 'weekend' && !isWeekend) continue
      buckets.forEach((b, wIdx) => {
        const wave = Math.sin((d + sIdx * 1.3) * 0.9 + wIdx * 0.7) * 0.06
        const dAvg = round1(Math.max(2, b.latencyAvgMs * (1 + wave)))
        const dP95 = round1(Math.max(dAvg + 1, b.latencyP95Ms * (1 + wave * 1.15)))
        const dLoss = round2(Math.max(0, b.lossAvgPct * (1 + wave * 1.5)))
        dailyTrends.push({
          date: dateStr,
          windowId: b.windowId,
          windowName: b.windowName,
          avgMs: dAvg,
          p95Ms: dP95,
          jitterMs: b.jitterAvgMs,
          lossPct: dLoss,
          uptimePct: b.uptimePct,
          stabilityScore: b.stabilityScore,
          sampleCount: samplesPerDayPerWindow,
        })
      })
    }

    return {
      serverId: agg.server.id,
      serverName: agg.server.name,
      hidden: Boolean(agg.server.hidden),
      groupName: agg.server.groupName,
      host: agg.server.host,
      resolvedIp: agg.resolvedIp,
      tcpPort: agg.server.tcpPort,
      entryCountry: agg.entryCountry,
      entryCountryName: agg.entryCountryName,
      entryCity: agg.entryCity,
      primaryCarrier: agg.primaryCarrier,
      baselineWindowId: baseRaw.window.id,
      baselineAvgMs: baseRaw.avgMs,
      worstWindowId: worstBucket?.windowId,
      worstWindowName: worstBucket?.windowName,
      worstDeltaAvgMs: worstBucket?.vsBaseline.avgMsDelta ?? 0,
      worstDeltaPct: worstBucket?.vsBaseline.avgMsPct ?? 0,
      worstSeverity: worstBucket?.vsBaseline.severity ?? 'stable',
      windows: buckets,
      dailyTrends,
    }
  })

  serverBreakdowns.sort((a, b) => b.worstDeltaPct - a.worstDeltaPct)

  const aggRawBuckets = windowsList.map((w) => {
    const matched = serverBreakdowns
      .map((sb) => sb.windows.find((b) => b.windowId === w.id))
      .filter((b): b is WindowMetricBucket => Boolean(b))
    const n = Math.max(1, matched.length)
    const avgMs = round1(matched.reduce((acc, b) => acc + b.latencyAvgMs, 0) / n)
    const p95Ms = round1(matched.reduce((acc, b) => acc + b.latencyP95Ms, 0) / n)
    const maxMs = round1(Math.max(...matched.map((b) => b.latencyMaxMs), 0))
    const minMs = round1(Math.min(...matched.map((b) => b.latencyMinMs), avgMs))
    const jitter = round1(matched.reduce((acc, b) => acc + b.jitterAvgMs, 0) / n)
    const loss = round2(matched.reduce((acc, b) => acc + b.lossAvgPct, 0) / n)
    const uptime = round2(matched.reduce((acc, b) => acc + b.uptimePct, 0) / n)
    const score = round1(matched.reduce((acc, b) => acc + b.stabilityScore, 0) / n)
    const sampleCount = matched.reduce((acc, b) => acc + b.sampleCount, 0)
    const okCount = matched.reduce((acc, b) => acc + b.okCount, 0)
    const outageCount = matched.reduce((acc, b) => acc + b.outageCount, 0)
    const routeChangeCount = matched.reduce((acc, b) => acc + b.routeChangeCount, 0)
    const detourCount = matched.reduce((acc, b) => acc + b.detourCount, 0)
    return {
      window: w,
      avgMs,
      p95Ms,
      maxMs,
      minMs,
      jitter,
      loss,
      uptime,
      score,
      sampleCount,
      okCount,
      outageCount,
      routeChangeCount,
      detourCount,
    }
  })

  const aggBase = aggRawBuckets.find((b) => b.window.id === baselineWin.id) ?? aggRawBuckets[0]
  const globalWindows: WindowMetricBucket[] = aggRawBuckets.map((b) => {
    const isBase = b.window.id === aggBase.window.id
    return {
      windowId: b.window.id,
      windowName: b.window.name,
      startTime: b.window.startTime,
      endTime: b.window.endTime,
      isBaseline: isBase,
      sampleCount: b.sampleCount,
      okCount: b.okCount,
      uptimePct: b.uptime,
      latencyMinMs: b.minMs,
      latencyAvgMs: b.avgMs,
      latencyP50Ms: round1(b.avgMs * 0.98),
      latencyP95Ms: b.p95Ms,
      latencyMaxMs: b.maxMs,
      jitterAvgMs: b.jitter,
      lossAvgPct: b.loss,
      outageCount: b.outageCount,
      routeChangeCount: b.routeChangeCount,
      detourCount: b.detourCount,
      stabilityScore: b.score,
      stabilityGrade: scoreToGrade(b.score),
      vsBaseline: isBase
        ? makeEmptyDelta(aggBase.window.name)
        : computeDemoDelta(
            {
              avgMs: b.avgMs,
              p95Ms: b.p95Ms,
              jitterMs: b.jitter,
              lossPct: b.loss,
              uptimePct: b.uptime,
              score: b.score,
            },
            {
              avgMs: aggBase.avgMs,
              p95Ms: aggBase.p95Ms,
              jitterMs: aggBase.jitter,
              lossPct: aggBase.loss,
              uptimePct: aggBase.uptime,
              score: aggBase.score,
            },
            aggBase.window.name,
          ),
    }
  })

  // 24-hour realistic latency & loss profile
  const hourCurveFactor = [
    1.03, 1.01, 0.98, 0.97, 0.97, 0.99, 1.02, // 00-06 off-peak
    1.07, 1.12, 1.15, 1.11, // 07-10 morning peak
    1.07, 1.06, 1.05, 1.06, 1.08, 1.1, 1.14, 1.19, // 11-18 daytime
    1.28, 1.41, 1.49, 1.44, 1.32, // 19-23 evening peak
  ]
  const baseGlobalAvg = aggBase?.avgMs || 110
  const baseGlobalJitter = aggBase?.jitter || 3.2
  const hourlyProfile: HourlyProfilePoint[] = hourCurveFactor.map((cf, hour) => {
    const minute = hour * 60 + 30
    const matchedWin = windowsList.find((w) =>
      w.endMinute < w.startMinute
        ? minute >= w.startMinute || minute < w.endMinute
        : minute >= w.startMinute && minute < w.endMinute,
    )
    const dayMod = dayType === 'weekend' && hour >= 7 && hour <= 10 ? 0.95 : dayType === 'weekend' && hour >= 20 ? 1.04 : 1
    const avgMs = round1(baseGlobalAvg * cf * dayMod)
    const jitterMs = round1(baseGlobalJitter * (cf > 1.2 ? cf * 1.45 : cf))
    const p95Ms = round1(avgMs + jitterMs * 2.3)
    const maxMs = round1(p95Ms + jitterMs * 1.6)
    const lossPct = round2(
      cf >= 1.35 ? 2.4 + (cf - 1.35) * 14 : cf >= 1.14 ? 0.45 + (cf - 1.14) * 3 : 0.15,
    )
    const uptimePct = round2(Math.max(92, 100 - lossPct * 0.65))
    return {
      hour,
      label: `${String(hour).padStart(2, '0')}:00`,
      windowId: matchedWin?.id,
      windowName: matchedWin?.name,
      sampleCount: Math.max(120, matchedAgg.length * 60 * rangeDays),
      avgMs,
      p95Ms,
      maxMs,
      jitterMs,
      lossPct,
      uptimePct,
    }
  })

  // Aggregated daily trends across windows
  const dailyMap = new Map<string, DailyWindowTrendPoint[]>()
  for (const sb of serverBreakdowns) {
    for (const pt of sb.dailyTrends ?? []) {
      const k = `${pt.date}|${pt.windowId}`
      const arr = dailyMap.get(k) ?? []
      arr.push(pt)
      dailyMap.set(k, arr)
    }
  }
  const dailyTrends: DailyWindowTrendPoint[] = []
  for (const pts of dailyMap.values()) {
    const n = pts.length
    const first = pts[0]
    dailyTrends.push({
      date: first.date,
      windowId: first.windowId,
      windowName: first.windowName,
      avgMs: round1(pts.reduce((a, x) => a + x.avgMs, 0) / n),
      p95Ms: round1(pts.reduce((a, x) => a + x.p95Ms, 0) / n),
      jitterMs: round1(pts.reduce((a, x) => a + x.jitterMs, 0) / n),
      lossPct: round2(pts.reduce((a, x) => a + x.lossPct, 0) / n),
      uptimePct: round2(pts.reduce((a, x) => a + x.uptimePct, 0) / n),
      stabilityScore: round1(pts.reduce((a, x) => a + x.stabilityScore, 0) / n),
      sampleCount: pts.reduce((a, x) => a + x.sampleCount, 0),
    })
  }
  dailyTrends.sort((a, b) => (a.date === b.date ? a.windowId.localeCompare(b.windowId) : a.date.localeCompare(b.date)))

  const worstGlobal = [...globalWindows]
    .filter((w) => !w.isBaseline)
    .sort((a, b) => b.vsBaseline.avgMsPct - a.vsBaseline.avgMsPct)[0]
  const worstServer = serverBreakdowns[0]

  const summary =
    worstGlobal && worstServer
      ? `以${baselineWin.name}（${baselineWin.startTime}-${baselineWin.endTime}）为基线，全网在${worstGlobal.windowName}（${worstGlobal.startTime}-${worstGlobal.endTime}）延迟抬升最明显，均值上涨 +${worstGlobal.vsBaseline.avgMsDelta.toFixed(1)} ms（+${worstGlobal.vsBaseline.avgMsPct.toFixed(1)}%），平均丢包 ${worstGlobal.lossAvgPct.toFixed(2)}%。其中 ${worstServer.serverName} 高峰膨胀最为突出（+${worstServer.worstDeltaAvgMs.toFixed(1)} ms / +${worstServer.worstDeltaPct.toFixed(1)}%）。`
      : '各时段网络延迟整体保持平稳，未观察到显著的高峰拥塞特征。'

  const recommendations = [
    worstServer && worstServer.worstDeltaPct >= 25
      ? `${worstServer.serverName} 在${worstServer.worstWindowName || '晚高峰'}相对基线抬升 +${worstServer.worstDeltaPct.toFixed(1)}%，建议在高峰时段切换至香港 CN2 GIA 或东京 9929 等低膨胀节点承载交互业务。`
      : '当前全网高峰膨胀幅度可控，主力链路可继续保持现有分流策略。',
    '香港核心网关 GIA 与洛杉矶 CN2 生产机在晚高峰（19:00-24:00）相对凌晨低峰延迟涨幅均低于 15%，跨时段稳定性表现最优。',
  ]

  return {
    range,
    dayType,
    groupName: groupFilter || undefined,
    serverId: serverFilter || undefined,
    probeNodeId: probeId,
    probeNodeName: probeName,
    timezone: DEMO_SETTINGS.reportTimezone || 'Asia/Shanghai',
    baselineWindowId: baselineWin.id,
    baselineLabel: `${baselineWin.name} (${baselineWin.startTime}-${baselineWin.endTime})`,
    privacyEnforced: false,
    generatedAt: ISO_NOW,
    fromUnix: NOW_SEC - rangeSec,
    toUnix: NOW_SEC,
    availableGroups: allGroups,
    totalSamples: globalWindows.reduce((acc, w) => acc + w.sampleCount, 0),
    serverCount: serverBreakdowns.length,
    windows: globalWindows,
    hourlyProfile,
    dailyTrends,
    servers: serverBreakdowns,
    summary,
    recommendations,
  }
}

export function generateDemoWindowReport(
  win: ReportTimeWindow,
  reportDate: string,
  probeId: string,
  triggerSource: 'auto' | 'backfill' | 'manual',
  notify: boolean,
  dayIdx = 0,
): WindowReport {
  const probe = DEMO_NODES.find((n) => n.id === probeId)
  const probeName = probeId === 'all' ? '全部汇聚视图' : probe?.name ?? probeId
  const pScale = probeScaleFactor(probeId)
  const dateObj = new Date(`${reportDate}T00:00:00`)
  const dow = Number.isNaN(dateObj.getTime()) ? 1 : dateObj.getDay()
  const isWeekend = dow === 0 || dow === 6
  const dayStartUnix = Number.isNaN(dateObj.getTime())
    ? NOW_SEC - dayIdx * 86400
    : Math.floor(dateObj.getTime() / 1000)

  const durationMin =
    win.endMinute > win.startMinute
      ? win.endMinute - win.startMinute
      : 1440 - win.startMinute + win.endMinute
  const fromUnix = dayStartUnix + win.startMinute * 60
  const toUnix = fromUnix + durationMin * 60

  const baselineWin = DEMO_REPORT_WINDOWS[0]
  const dayWave = Math.sin((dayIdx + 1) * 1.1) * 0.05

  const serverStats: WindowReportServerStat[] = DEMO_AGG_SERVERS.map((agg, idx) => {
    const prof = DEMO_SERVER_PROFILES[agg.server.id] ?? {
      offPeakMs: agg.effectiveMs * 0.9,
      morningFactor: 1.08,
      daytimeFactor: 1.04,
      eveningFactor: 1.28,
      offPeakLoss: 0,
      eveningLoss: 1.2,
      offPeakJitter: 1.8,
      eveningJitter: 4.8,
    }
    const wf = windowFactorFor(win, prof, isWeekend ? 'weekend' : 'weekday')
    const baseWf = windowFactorFor(baselineWin, prof, isWeekend ? 'weekend' : 'weekday')
    const drift = 1 + dayWave + Math.cos(idx * 0.8 + dayIdx) * 0.03

    const avgMs = round1(prof.offPeakMs * wf.factor * pScale * drift)
    const jitter = round1(wf.jitter * pScale)
    const p95Ms = round1(avgMs + jitter * 2.2)
    const maxMs = round1(p95Ms + jitter * 1.7)
    const minMs = round1(Math.max(1.8, avgMs - jitter * 1.2))
    const loss = round2(Math.max(0, wf.loss * drift))
    const uptime = round2(Math.max(82, Math.min(100, 100 - loss * 0.72)))
    const score = computeDemoScore(avgMs, jitter, loss, uptime)

    const baseAvg = round1(prof.offPeakMs * baseWf.factor * pScale)
    const baseJit = round1(baseWf.jitter * pScale)
    const baseP95 = round1(baseAvg + baseJit * 2.2)
    const baseLoss = round2(baseWf.loss)
    const baseUp = round2(Math.max(85, Math.min(100, 100 - baseLoss * 0.72)))
    const baseScore = computeDemoScore(baseAvg, baseJit, baseLoss, baseUp)

    const yestAvg = round1(avgMs * (1 - 0.04 + (idx % 3) * 0.02))
    const yestP95 = round1(p95Ms * (1 - 0.04 + (idx % 3) * 0.02))
    const yestLoss = round2(Math.max(0, loss * 0.9))
    const yestUp = round2(Math.max(85, Math.min(100, 100 - yestLoss * 0.72)))
    const yestScore = computeDemoScore(yestAvg, jitter * 0.95, yestLoss, yestUp)

    const avg7dMs = round1(avgMs * 0.96)
    const avg7dP95 = round1(p95Ms * 0.95)
    const avg7dLoss = round2(Math.max(0, loss * 0.88))
    const avg7dUp = round2(Math.max(85, Math.min(100, 100 - avg7dLoss * 0.72)))
    const avg7dScore = computeDemoScore(avg7dMs, jitter * 0.92, avg7dLoss, avg7dUp)

    const curObj = { avgMs, p95Ms, jitterMs: jitter, lossPct: loss, uptimePct: uptime, score }
    const sampleCount = Math.max(60, Math.round(durationMin * 3))
    const okCount = Math.round(sampleCount * (uptime / 100))

    return {
      serverId: agg.server.id,
      serverName: agg.server.name,
      hidden: Boolean(agg.server.hidden),
      groupName: agg.server.groupName,
      host: agg.server.host,
      resolvedIp: agg.resolvedIp,
      tcpPort: agg.server.tcpPort,
      entryCountry: agg.entryCountry,
      entryCountryName: agg.entryCountryName,
      entryCity: agg.entryCity,
      primaryCarrier: agg.primaryCarrier,
      sampleCount,
      okCount,
      uptimePct: uptime,
      latencyMinMs: minMs,
      latencyAvgMs: avgMs,
      latencyP50Ms: round1(avgMs * 0.98),
      latencyP95Ms: p95Ms,
      latencyMaxMs: maxMs,
      jitterAvgMs: jitter,
      lossAvgPct: loss,
      outageCount: loss >= 5 ? 2 : loss >= 2 ? 1 : 0,
      routeChangeCount: agg.server.id === 'srv-sg-ntt' && !win.isBaseline ? 1 : 0,
      detourCount: agg.isDetour ? 4 : 0,
      stabilityScore: score,
      stabilityGrade: scoreToGrade(score),
      vsBaseline: win.isBaseline
        ? makeEmptyDelta(baselineWin.name)
        : computeDemoDelta(
            curObj,
            {
              avgMs: baseAvg,
              p95Ms: baseP95,
              jitterMs: baseJit,
              lossPct: baseLoss,
              uptimePct: baseUp,
              score: baseScore,
            },
            baselineWin.name,
          ),
      vsYesterday: computeDemoDelta(
        curObj,
        {
          avgMs: yestAvg,
          p95Ms: yestP95,
          jitterMs: round1(jitter * 0.95),
          lossPct: yestLoss,
          uptimePct: yestUp,
          score: yestScore,
        },
        '昨日同时段',
      ),
      vs7dAvg: computeDemoDelta(
        curObj,
        {
          avgMs: avg7dMs,
          p95Ms: avg7dP95,
          jitterMs: round1(jitter * 0.92),
          lossPct: avg7dLoss,
          uptimePct: avg7dUp,
          score: avg7dScore,
        },
        '近 7 日同时段均值',
      ),
    }
  })

  const n = Math.max(1, serverStats.length)
  const overallAvgLatencyMs = round1(serverStats.reduce((a, s) => a + s.latencyAvgMs, 0) / n)
  const overallP95LatencyMs = round1(serverStats.reduce((a, s) => a + s.latencyP95Ms, 0) / n)
  const overallMaxLatencyMs = round1(Math.max(...serverStats.map((s) => s.latencyMaxMs), 0))
  const overallJitterMs = round1(serverStats.reduce((a, s) => a + s.jitterAvgMs, 0) / n)
  const overallAvgLossPct = round2(serverStats.reduce((a, s) => a + s.lossAvgPct, 0) / n)
  const overallUptimePct = round2(serverStats.reduce((a, s) => a + s.uptimePct, 0) / n)
  const stabilityScore = round1(serverStats.reduce((a, s) => a + s.stabilityScore, 0) / n)
  const totalSamples = serverStats.reduce((a, s) => a + s.sampleCount, 0)
  const totalOutages = serverStats.reduce((a, s) => a + s.outageCount, 0)
  const totalRouteChanges = serverStats.reduce((a, s) => a + s.routeChangeCount, 0)

  const curGlobal = {
    avgMs: overallAvgLatencyMs,
    p95Ms: overallP95LatencyMs,
    jitterMs: overallJitterMs,
    lossPct: overallAvgLossPct,
    uptimePct: overallUptimePct,
    score: stabilityScore,
  }

  const baseGlobalAvg = round1(
    serverStats.reduce((a, s) => a + (s.vsBaseline.available ? s.vsBaseline.refAvgMs : s.latencyAvgMs), 0) / n,
  )
  const baseGlobalP95 = round1(
    serverStats.reduce((a, s) => a + (s.vsBaseline.available ? s.vsBaseline.refP95Ms : s.latencyP95Ms), 0) / n,
  )
  const baseGlobalJit = round1(
    serverStats.reduce((a, s) => a + (s.vsBaseline.available ? s.vsBaseline.refJitterMs : s.jitterAvgMs), 0) / n,
  )
  const baseGlobalLoss = round2(
    serverStats.reduce((a, s) => a + (s.vsBaseline.available ? s.vsBaseline.refLossPct : s.lossAvgPct), 0) / n,
  )
  const baseGlobalUp = round2(
    serverStats.reduce((a, s) => a + (s.vsBaseline.available ? s.vsBaseline.refUptimePct : s.uptimePct), 0) / n,
  )
  const baseGlobalScore = round1(
    serverStats.reduce((a, s) => a + (s.vsBaseline.available ? s.vsBaseline.refScore : s.stabilityScore), 0) / n,
  )

  const vsBaseline = win.isBaseline
    ? makeEmptyDelta(baselineWin.name)
    : computeDemoDelta(
        curGlobal,
        {
          avgMs: baseGlobalAvg,
          p95Ms: baseGlobalP95,
          jitterMs: baseGlobalJit,
          lossPct: baseGlobalLoss,
          uptimePct: baseGlobalUp,
          score: baseGlobalScore,
        },
        baselineWin.name,
      )

  const vsYesterday = computeDemoDelta(
    curGlobal,
    {
      avgMs: round1(overallAvgLatencyMs * (1 - 0.035 + (dayIdx % 2) * 0.05)),
      p95Ms: round1(overallP95LatencyMs * (1 - 0.03 + (dayIdx % 2) * 0.045)),
      jitterMs: round1(overallJitterMs * 0.94),
      lossPct: round2(Math.max(0, overallAvgLossPct - 0.2)),
      uptimePct: round2(Math.min(100, overallUptimePct + 0.15)),
      score: round1(Math.min(100, stabilityScore + 1.1)),
    },
    '昨日同时段',
  )

  const vs7dAvg = computeDemoDelta(
    curGlobal,
    {
      avgMs: round1(overallAvgLatencyMs * 0.95),
      p95Ms: round1(overallP95LatencyMs * 0.94),
      jitterMs: round1(overallJitterMs * 0.9),
      lossPct: round2(Math.max(0, overallAvgLossPct * 0.85)),
      uptimePct: round2(Math.min(100, overallUptimePct + 0.2)),
      score: round1(Math.min(100, stabilityScore + 1.6)),
    },
    '近 7 日同时段均值',
  )

  const worstSrv = [...serverStats].sort(
    (a, b) => (b.vsBaseline.available ? b.vsBaseline.avgMsPct : b.latencyAvgMs) - (a.vsBaseline.available ? a.vsBaseline.avgMsPct : a.latencyAvgMs),
  )[0]

  const tlPoints = 24
  const stepSec = Math.max(300, Math.floor((toUnix - fromUnix) / tlPoints))
  const timeline: TimelinePoint[] = Array.from({ length: tlPoints }, (_, idx) => {
    const ts = fromUnix + idx * stepSec
    const bump = Math.sin((idx / tlPoints) * Math.PI) * overallJitterMs * 1.1
    const avgMs = round1(Math.max(4, overallAvgLatencyMs + bump - overallJitterMs * 0.4))
    const p95Ms = round1(avgMs + overallJitterMs * 2.1)
    const maxMs = round1(p95Ms + overallJitterMs * 1.4)
    const loss = round2(Math.max(0, overallAvgLossPct * (0.7 + Math.sin((idx / tlPoints) * Math.PI) * 0.6)))
    return {
      tsUnix: ts,
      timestamp: new Date(ts * 1000).toISOString(),
      avgMs,
      p95Ms,
      maxMs,
      jitterMs: round1(Math.max(0.5, overallJitterMs * (0.85 + (idx % 4) * 0.08))),
      lossPct: loss,
      uptimePct: round2(Math.max(90, 100 - loss * 0.7)),
      onlineCount: loss >= 10 ? n - 1 : n,
      totalCount: n,
      reachable: true,
      sampleCount: Math.max(12, Math.round(totalSamples / tlPoints)),
    }
  })

  const summary = vsBaseline.available
    ? `${reportDate} ${win.name}（${win.startTime}-${win.endTime}）在 ${probeName} 视角下平均延迟 ${overallAvgLatencyMs.toFixed(1)} ms（P95 ${overallP95LatencyMs.toFixed(1)} ms），较基线${baselineWin.name}${vsBaseline.avgMsDelta >= 0 ? '上升' : '下降'} ${Math.abs(vsBaseline.avgMsDelta).toFixed(1)} ms（${vsBaseline.avgMsPct >= 0 ? '+' : ''}${vsBaseline.avgMsPct.toFixed(1)}%），综合丢包 ${overallAvgLossPct.toFixed(2)}%。`
    : `${reportDate} ${win.name}（${win.startTime}-${win.endTime}）作为低峰基线参考时段，全网平均延迟 ${overallAvgLatencyMs.toFixed(1)} ms，P95 ${overallP95LatencyMs.toFixed(1)} ms，可用率 ${overallUptimePct.toFixed(2)}%，链路整体平稳。`

  const recommendations = [
    worstSrv && worstSrv.vsBaseline.available && worstSrv.vsBaseline.avgMsPct >= 25
      ? `${worstSrv.serverName} 本时段相对基线延迟上涨 +${worstSrv.vsBaseline.avgMsDelta.toFixed(1)} ms（+${worstSrv.vsBaseline.avgMsPct.toFixed(1)}%），建议高峰时段避开该链路。`
      : '本时段内各核心服务器整体波动处于合理区间，无需额外切流。',
    '香港核心网关 GIA 与东京 IIJ 节点在本时段保持低抖动与高可用率，适合作为核心回源通道。',
  ]

  return {
    id: `wr-${reportDate}-${win.slug}-${probeId}`,
    windowId: win.id,
    windowName: win.name,
    windowSlug: win.slug,
    startTime: win.startTime,
    endTime: win.endTime,
    timezone: DEMO_SETTINGS.reportTimezone || 'Asia/Shanghai',
    reportDate,
    isWeekend,
    probeNodeId: probeId,
    probeNodeName: probeName,
    fromUnix,
    toUnix,
    triggerSource,
    notifyStatus: notify ? 'sent' : 'skipped',
    privacyEnforced: false,
    serverCount: serverStats.length,
    totalSamples,
    overallUptimePct,
    overallAvgLatencyMs,
    overallP95LatencyMs,
    overallMaxLatencyMs,
    overallJitterMs,
    overallAvgLossPct,
    totalOutages,
    totalRouteChanges,
    stabilityScore,
    stabilityGrade: scoreToGrade(stabilityScore),
    vsBaseline,
    vsYesterday,
    vs7dAvg,
    worstDegradedServerId: worstSrv?.serverId,
    worstDegradedServerName: worstSrv?.serverName,
    worstDegradedDeltaMs: worstSrv?.vsBaseline.avgMsDelta ?? 0,
    worstDegradedDeltaPct: worstSrv?.vsBaseline.avgMsPct ?? 0,
    summary,
    recommendations,
    timeline,
    servers: serverStats,
    createdAt: new Date(toUnix * 1000).toISOString(),
    updatedAt: new Date(toUnix * 1000).toISOString(),
  }
}

export function buildDemoWindowArchives(customWindows?: ReportTimeWindow[]): WindowReport[] {
  const wins = customWindows ?? DEMO_REPORT_WINDOWS
  const out: WindowReport[] = []
  const ordered = [...wins].sort((a, b) => b.sortOrder - a.sortOrder)
  for (let d = 1; d <= 3; d++) {
    const { dateStr } = formatDateOffset(d)
    for (const w of ordered) {
      const isEvening = w.slug === 'evening_peak'
      out.push(
        generateDemoWindowReport(
          w,
          dateStr,
          'all',
          d === 3 && w.slug === 'off_peak' ? 'backfill' : 'auto',
          isEvening && w.autoNotify,
          d,
        ),
      )
      if (isEvening && d <= 2) {
        out.push(generateDemoWindowReport(w, dateStr, 'center', 'auto', false, d))
      }
    }
  }
  return out
}
