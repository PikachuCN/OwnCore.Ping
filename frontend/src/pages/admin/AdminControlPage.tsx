import { useEffect, useState } from 'react'
import {
  AlertTriangle,
  Database,
  Globe2,
  HardDrive,
  Pause,
  Play,
  Radio,
  RefreshCw,
  Save,
  SlidersHorizontal,
  Trash2,
  Wrench,
} from 'lucide-react'
import { api } from '../../api/client'
import {
  Badge,
  Button,
  FieldInput,
  FieldSelect,
  KpiTile,
  ModalDialog,
  NumberField,
  PageHeader,
  SectionHeader,
  SettingRow,
  SurfaceCard,
  ToggleSwitch,
  cn,
} from '../../components/ui'
import type { BackupRestoreResponse, DBStats, SystemSettings } from '../../types/api'
import { extractErrorMessage, formatBytes } from '../../utils/format'
import {
  findRegionPresetKey,
  REGION_PRESET_OPTIONS,
} from '../../utils/geoCoords'
import { usePrivacy } from '../../utils/privacy'
import { BackupRestoreSection } from './BackupRestoreSection'

type ClearHistoryScope =
  | 'all'
  | 'metrics'
  | 'traces'
  | 'host_metrics'
  | 'alerts'
  | 'reports'

const CLEAR_SCOPE_OPTIONS: Array<{
  value: ClearHistoryScope
  label: string
  description: string
}> = [
  {
    value: 'all',
    label: '全部历史数据',
    description: '采样 + 5m/1h 聚合桶 + 路由快照 + 主机遥测 + 告警记录 + 时段归档',
  },
  {
    value: 'metrics',
    label: '仅探测采样与 5m/1h 聚合桶',
    description: '清理原始探测采样、5 分钟与 1 小时降采样聚合桶及补传批次记录',
  },
  {
    value: 'traces',
    label: '仅历史 Traceroute 路由快照',
    description: '清理所有历史逐跳路由快照与路径归属记录',
  },
  {
    value: 'host_metrics',
    label: '仅主机 Agent 历史遥测',
    description: '清理目标机 CPU、内存、磁盘、网卡流量历史时序记录',
  },
  {
    value: 'alerts',
    label: '仅历史告警事件记录',
    description: '清理已落盘的历史告警触发/恢复事件并重置防抖状态机',
  },
  {
    value: 'reports',
    label: '仅分时段归档报告',
    description: '清理自动与手动生成的分时段对比历史归档报告',
  },
]

const TABLE_LABEL_ZH: Record<string, string> = {
  probe_samples: '探测采样',
  probe_rollup_5m: '5m 聚合',
  probe_rollup_1h: '1h 聚合',
  ingested_batches: '补传批次',
  traceroute_snapshots: '路由快照',
  host_metrics: '主机遥测',
  alert_events: '告警事件',
  window_reports: '时段归档',
}

interface AdminControlPageProps {
  onSettingsChanged: (settings: SystemSettings) => void
  onReloginRequired?: () => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

export function AdminControlPage({
  onSettingsChanged,
  onReloginRequired,
  onNotify,
}: AdminControlPageProps) {
  const { maskIP } = usePrivacy()
  const [settings, setSettings] = useState<SystemSettings | null>(null)
  const [dbStats, setDbStats] = useState<DBStats | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [toggling, setToggling] = useState(false)

  // Data maintenance & force refresh states
  const [refreshingTopology, setRefreshingTopology] = useState(false)
  const [refreshingGeoMode, setRefreshingGeoMode] = useState<
    'reload' | 'redownload' | null
  >(null)
  const [clearModalOpen, setClearModalOpen] = useState(false)
  const [clearScope, setClearScope] = useState<ClearHistoryScope>('all')
  const [clearing, setClearing] = useState(false)
  const [compacting, setCompacting] = useState(false)

  useEffect(() => {
    let cancelled = false
    api
      .getAdminSettings()
      .then((res) => {
        if (!cancelled) {
          setSettings(res.settings)
          setDbStats(res.dbStats ?? null)
        }
      })
      .catch((err) => {
        if (!cancelled) {
          onNotify('error', '加载运行总控配置失败', extractErrorMessage(err))
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [onNotify])

  const handleToggleMonitoring = async () => {
    if (!settings) return
    setToggling(true)
    try {
      const nextEnabled = !settings.monitoringEnabled
      const res = await api.toggleMonitoring(nextEnabled)
      const updated = res.settings ?? { ...settings, monitoringEnabled: res.monitoringEnabled }
      setSettings(updated)
      onSettingsChanged(updated)
      onNotify(
        'success',
        res.monitoringEnabled ? '已启动全网 7×24 持续监测' : '已暂停全网持续监测',
        '状态已实时同步下发至主控本地引擎与所有在线远端探针',
      )
    } catch (err) {
      onNotify('error', '切换监测状态失败', extractErrorMessage(err))
    } finally {
      setToggling(false)
    }
  }

  const handleSave = async () => {
    if (!settings) return
    setSaving(true)
    try {
      const res = await api.updateAdminSettings(settings)
      setSettings(res.settings)
      onSettingsChanged(res.settings)
      onNotify('success', '运行总控参数已保存', '新参数已实时同步至全部在线探针节点')
    } catch (err) {
      onNotify('error', '保存运行参数失败', extractErrorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  const handleForceRefreshTopology = async () => {
    setRefreshingTopology(true)
    try {
      const res = await api.forceRefreshTopology()
      const probeCount = res.probeNodeIds?.length ?? 0
      const parts = [
        `覆盖 ${res.serverCount} 台启用目标`,
        res.localTriggered ? '主控本地探测已触发' : '主控本地未启用',
        `远端下发 ${res.remoteDispatched} 次（${probeCount} 个在线探针）`,
      ]
      onNotify('success', '已下发全网拓扑强制刷新指令', parts.join(' · '))
    } catch (err) {
      onNotify('error', '强制刷新拓扑数据失败', extractErrorMessage(err))
    } finally {
      setRefreshingTopology(false)
    }
  }

  const handleForceRefreshGeo = async (redownload: boolean) => {
    setRefreshingGeoMode(redownload ? 'redownload' : 'reload')
    try {
      const res = await api.forceRefreshGeoData(redownload)
      const detailParts = [
        `回刷 ${res.updatedTraces.toLocaleString()} 条路由快照`,
        `刷新 ${res.updatedNodes} 个节点归属`,
      ]
      if (res.centerPublicIp) {
        detailParts.push(`主控外网 IP：${maskIP(res.centerPublicIp)}`)
      }
      onNotify(
        'success',
        redownload
          ? '已完成离线 IP 库更新与归属全量回刷'
          : '已强制刷新 IP 归属数据',
        detailParts.join(' · '),
      )
    } catch (err) {
      onNotify('error', '强制刷新 IP 归属数据失败', extractErrorMessage(err))
    } finally {
      setRefreshingGeoMode(null)
    }
  }

  const handleCompactDatabase = async () => {
    setCompacting(true)
    try {
      const res = await api.compactDatabase('incremental')
      if (res.dbStats) {
        setDbStats(res.dbStats)
      }
      const savedBytes = Math.max(0, res.beforeSizeBytes - res.afterSizeBytes)
      const parts = [
        `耗时 ${res.durationMs} ms`,
        `总体积 ${formatBytes(res.beforeSizeBytes)} -> ${formatBytes(res.afterSizeBytes)}`,
        `WAL ${formatBytes(res.afterWalBytes)}`,
      ]
      if (res.reclaimedPages > 0 || savedBytes > 0) {
        parts.push(`回收 ${res.reclaimedPages.toLocaleString()} 页`)
      }
      onNotify('success', '已完成 SQLite 检查点与空间整理', parts.join(' · '))
    } catch (err) {
      onNotify('error', '整理数据库失败', extractErrorMessage(err))
    } finally {
      setCompacting(false)
    }
  }

  const handleConfirmClearHistory = async () => {
    setClearing(true)
    try {
      const res = await api.clearHistoryData(clearScope)
      if (res.dbStats) {
        setDbStats(res.dbStats)
      }
      setClearModalOpen(false)
      const entries = Object.entries(res.deleted ?? {})
      const totalDeleted = entries.reduce((sum, [, count]) => sum + count, 0)
      const breakdown = entries
        .filter(([, count]) => count > 0)
        .map(([table, count]) => `${TABLE_LABEL_ZH[table] ?? table} ${count.toLocaleString()} 条`)
        .join(' · ')
      onNotify(
        'success',
        `已清空历史监控数据（共清理 ${totalDeleted.toLocaleString()} 条记录）`,
        breakdown || '所选范围当前无残留历史记录，已执行数据库空间回收',
      )
    } catch (err) {
      onNotify('error', '清空历史监控数据失败', extractErrorMessage(err))
    } finally {
      setClearing(false)
    }
  }

  if (loading || !settings) {
    return (
      <div className="py-16 text-center text-xs text-zinc-400">
        正在加载运行总控配置...
      </div>
    )
  }

  return (
    <div className="page-enter space-y-4 pb-6">
      <PageHeader
        step="01"
        title="运行总控与降采样策略"
        description="统一调度全局 7×24 探测启停、采样频率、主控本地探针坐标与 SQLite 三级数据保留策略"
        actions={
          <Button
            variant="accent"
            size="sm"
            loading={saving}
            onClick={() => void handleSave()}
          >
            {!saving && <Save className="h-3.5 w-3.5" />}
            <span>保存并下发配置</span>
          </Button>
        }
      />

      {/* Global Monitoring Switch Card */}
      <SurfaceCard
        padding="md"
        tone={settings.monitoringEnabled ? 'success' : 'warning'}
      >
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl border border-zinc-200/80 bg-white/80 dark:border-white/[0.1] dark:bg-[#141418]">
              <Radio
                className={
                  settings.monitoringEnabled
                    ? 'h-5 w-5 text-emerald-500'
                    : 'h-5 w-5 text-amber-500'
                }
              />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-[14.5px] font-semibold text-zinc-950 dark:text-zinc-50">
                  全局 7×24 持续探测调度
                </h2>
                <Badge
                  tone={settings.monitoringEnabled ? 'emerald' : 'amber'}
                  dot
                >
                  {settings.monitoringEnabled ? '持续运行中' : '已暂停探测'}
                </Badge>
              </div>
              <p className="mt-0.5 text-[12px] text-zinc-600 dark:text-zinc-400">
                {settings.monitoringEnabled
                  ? '主控与全部在线远端探测点正按设定间隔自动执行 DNS / TCPing / ICMP / 路由追踪与 HTTP 探测。'
                  : '当前已暂停所有探测任务；在线主机 Agent 仍可保持心跳，恢复后无需重启任何节点。'}
              </p>
            </div>
          </div>

          <Button
            variant={settings.monitoringEnabled ? 'danger' : 'accent'}
            size="md"
            loading={toggling}
            onClick={() => void handleToggleMonitoring()}
          >
            {!toggling &&
              (settings.monitoringEnabled ? (
                <Pause className="h-3.5 w-3.5" />
              ) : (
                <Play className="h-3.5 w-3.5 fill-current" />
              ))}
            <span>{settings.monitoringEnabled ? '暂停全局监测' : '立即恢复监测'}</span>
          </Button>
        </div>
      </SurfaceCard>

      {/* Probe Policy Parameters */}
      <SurfaceCard padding="md" className="space-y-4">
        <SectionHeader
          icon={<SlidersHorizontal className="h-3.5 w-3.5" />}
          title="全局探测策略参数"
          subtitle="保存后主控将递增配置版本号，通过 WebSocket 自动下发至所有远端探针"
        />
        <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-2 lg:grid-cols-3">
          <NumberField
            label="探测轮询间隔"
            suffix="秒"
            min={5}
            max={3600}
            value={settings.probeIntervalSec}
            onChange={(v) => setSettings({ ...settings, probeIntervalSec: v })}
            hint="建议 10–30 秒，过短会增加 SQLite 写入与目标连接压力"
          />
          <NumberField
            label="每轮采样次数"
            suffix="次"
            min={1}
            max={10}
            value={settings.samplesPerRound}
            onChange={(v) => setSettings({ ...settings, samplesPerRound: v })}
            hint="每轮计算 Min / Avg / Max / Jitter 的探测次数"
          />
          <NumberField
            label="单次探测超时"
            suffix="秒"
            min={1}
            max={30}
            value={settings.timeoutSec}
            onChange={(v) => setSettings({ ...settings, timeoutSec: v })}
            hint="TCPing / ICMP / HTTP 单次请求最大等待时间"
          />
          <NumberField
            label="周期路由追踪间隔"
            suffix="轮"
            min={1}
            max={1000}
            value={settings.routeCheckEvery}
            onChange={(v) => setSettings({ ...settings, routeCheckEvery: v })}
            hint="每 N 轮执行一次完整逐跳 Traceroute 以检测绕路与漂移"
          />
          <NumberField
            label="Traceroute 最大跳数"
            suffix="跳"
            min={5}
            max={64}
            value={settings.maxTraceHops}
            onChange={(v) => setSettings({ ...settings, maxTraceHops: v })}
          />
          <NumberField
            label="单节点并发任务数"
            suffix="并发"
            min={1}
            max={64}
            value={settings.concurrency}
            onChange={(v) => setSettings({ ...settings, concurrency: v })}
          />
          <NumberField
            label="Agent 主机遥测上报周期"
            suffix="秒"
            min={2}
            max={300}
            value={settings.hostMetricIntervalSec}
            onChange={(v) =>
              setSettings({ ...settings, hostMetricIntervalSec: v })
            }
          />
        </div>
      </SurfaceCard>

      {/* Local Center Probe Config */}
      <SurfaceCard padding="md" className="space-y-3">
        <SectionHeader
          icon={<Globe2 className="h-3.5 w-3.5" />}
          title="主控本机探测点（Center）"
          subtitle="开启后主控服务器自身将作为一个探测视角参与探测，并在全球拓扑地图上标注出发位置"
        />
        <SettingRow
          label="启用主控本机探测引擎"
          description="若主控仅作为数据中心不参与拨测（全部交由远端 Probe 执行），可关闭此项"
          control={
            <ToggleSwitch
              checked={settings.centerProbeEnabled}
              onChange={(checked) =>
                setSettings({ ...settings, centerProbeEnabled: checked })
              }
            />
          }
        />
        <div className="grid grid-cols-1 gap-3 border-t border-zinc-200/75 pt-3 sm:grid-cols-2 lg:grid-cols-4 dark:border-white/[0.06]">
          <FieldInput
            label="主控节点显示名称"
            value={settings.centerName}
            onChange={(e) =>
              setSettings({ ...settings, centerName: e.target.value })
            }
          />
          <FieldSelect
            label="快捷地区坐标预设"
            value={findRegionPresetKey(
              settings.centerRegionCode,
              settings.centerRegionName,
              settings.centerLatitude,
              settings.centerLongitude,
            )}
            onChange={(key) => {
              const found = REGION_PRESET_OPTIONS.find((r) => r.key === key)
              if (found) {
                setSettings({
                  ...settings,
                  centerRegionCode: found.code || 'CN',
                  centerRegionName: found.key === 'AUTO' ? '中国' : found.name,
                  centerLatitude: found.lat,
                  centerLongitude: found.lon,
                })
              }
            }}
            options={REGION_PRESET_OPTIONS.map((r) => ({
              value: r.key,
              label: r.code ? `${r.name} (${r.code})` : r.name,
            }))}
          />
          <FieldInput
            label="地域标签"
            value={settings.centerRegionName}
            onChange={(e) =>
              setSettings({ ...settings, centerRegionName: e.target.value })
            }
            placeholder="如：上海电信"
          />
          <div className="grid grid-cols-2 gap-2">
            <NumberField
              label="纬度 Lat"
              step={0.01}
              min={-90}
              max={90}
              value={settings.centerLatitude}
              onChange={(v) => setSettings({ ...settings, centerLatitude: v })}
            />
            <NumberField
              label="经度 Lon"
              step={0.01}
              min={-180}
              max={180}
              value={settings.centerLongitude}
              onChange={(v) => setSettings({ ...settings, centerLongitude: v })}
            />
          </div>
        </div>
      </SurfaceCard>

      {/* 3-Tier Retention & SQLite Footprint */}
      <SurfaceCard padding="md" className="space-y-4">
        <SectionHeader
          icon={<Database className="h-3.5 w-3.5" />}
          title="SQLite 三级降采样与数据保留"
          subtitle="后台增量聚合 5 分钟与 1 小时桶、分批清理过期记录并自动回收空闲页，兼顾毫秒查询与长期稳定体积"
          right={
            <Button
              variant="secondary"
              size="xs"
              loading={compacting}
              onClick={() => void handleCompactDatabase()}
            >
              {!compacting && <HardDrive className="h-3 w-3" strokeWidth={1.75} />}
              <span>整理与检查点</span>
            </Button>
          }
        />
        <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-3">
          <NumberField
            label="原始高精度采样保留"
            suffix="小时"
            min={1}
            max={720}
            value={settings.rawRetentionHours}
            onChange={(v) => setSettings({ ...settings, rawRetentionHours: v })}
            hint="默认 48 小时（用于 1h / 6h / 24h 高精曲线）"
          />
          <NumberField
            label="5 分钟聚合桶保留"
            suffix="天"
            min={1}
            max={365}
            value={settings.rollup5mRetentionDays}
            onChange={(v) =>
              setSettings({ ...settings, rollup5mRetentionDays: v })
            }
            hint="默认 14 天（用于 7d 监控与稳定性汇报）"
          />
          <NumberField
            label="1 小时聚合桶保留"
            suffix="天"
            min={1}
            max={1095}
            value={settings.rollup1hRetentionDays}
            onChange={(v) =>
              setSettings({ ...settings, rollup1hRetentionDays: v })
            }
            hint="默认 90 天（用于 30d+ 长期趋势归档）"
          />
        </div>

        {dbStats && (
          <div className="grid grid-cols-2 gap-2.5 border-t border-zinc-200/75 pt-3.5 lg:grid-cols-4 dark:border-white/[0.06]">
            <KpiTile
              label="数据库体积"
              value={formatBytes(dbStats.fileSizeBytes)}
              sub={
                dbStats.mainSizeBytes !== undefined
                  ? `主库 ${formatBytes(dbStats.mainSizeBytes)} · WAL ${formatBytes(dbStats.walSizeBytes ?? 0)} · 可回收 ${formatBytes(dbStats.reclaimableBytes ?? 0)}`
                  : dbStats.filePath
              }
              tone="accent"
            />
            <KpiTile
              label="原始探测样本"
              value={dbStats.rawSampleCount.toLocaleString()}
              sub={`5m桶 ${dbStats.rollup5mCount.toLocaleString()} · 1h桶 ${dbStats.rollup1hCount.toLocaleString()}`}
            />
            <KpiTile
              label="路由快照 / 主机遥测"
              value={`${dbStats.traceSnapshotCount.toLocaleString()}`}
              sub={`主机指标 ${dbStats.hostMetricCount.toLocaleString()} 条`}
            />
            <KpiTile
              label="历史告警事件"
              value={dbStats.alertEventCount.toLocaleString()}
              sub={
                dbStats.windowReportCount !== undefined
                  ? `时段归档 ${dbStats.windowReportCount.toLocaleString()} 份`
                  : '已落盘审计记录'
              }
            />
          </div>
        )}
      </SurfaceCard>

      {/* Backup & Restore */}
      <BackupRestoreSection
        onRestored={(res: BackupRestoreResponse) => {
          if (res.settings) {
            setSettings(res.settings)
            onSettingsChanged(res.settings)
          }
          if (res.dbStats) {
            setDbStats(res.dbStats)
          }
          if (res.reloginRequired && onReloginRequired) {
            onReloginRequired()
          }
        }}
        onNotify={onNotify}
      />

      {/* Data Operations & Force Refresh */}
      <SurfaceCard padding="md" className="space-y-4">
        <SectionHeader
          icon={<Wrench className="h-3.5 w-3.5" />}
          title="数据运维与强制刷新"
          subtitle="立即触发全网探测与路由追踪、重载并回刷离线 IP 归属数据，或按范围安全清理历史监控记录"
        />

        <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
          {/* Action 1: Force Refresh Topology */}
          <SurfaceCard
            padding="sm"
            tone="subtle"
            className="flex flex-col justify-between gap-3"
          >
            <div className="space-y-1.5">
              <div className="flex items-center gap-2">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg border border-blue-500/25 bg-blue-500/10 text-blue-600 dark:border-blue-400/25 dark:bg-blue-500/15 dark:text-blue-300">
                  <RefreshCw className="h-3.5 w-3.5" strokeWidth={1.75} />
                </span>
                <h3 className="text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
                  强制刷新拓扑数据
                </h3>
              </div>
              <p className="text-[11.5px] leading-relaxed text-zinc-500 dark:text-zinc-400">
                立即向主控与全部在线远端探针下发全量探测与逐跳 Traceroute，实时更新路由地图与路径快照。
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2 pt-0.5">
              <Button
                variant="secondary"
                size="xs"
                loading={refreshingTopology}
                onClick={() => void handleForceRefreshTopology()}
              >
                {!refreshingTopology && (
                  <RefreshCw className="h-3 w-3" strokeWidth={1.75} />
                )}
                <span>强制刷新拓扑</span>
              </Button>
            </div>
          </SurfaceCard>

          {/* Action 2: Force Refresh IP Geolocation */}
          <SurfaceCard
            padding="sm"
            tone="subtle"
            className="flex flex-col justify-between gap-3"
          >
            <div className="space-y-1.5">
              <div className="flex items-center gap-2">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg border border-emerald-500/25 bg-emerald-500/10 text-emerald-600 dark:border-emerald-400/25 dark:bg-emerald-500/15 dark:text-emerald-300">
                  <Globe2 className="h-3.5 w-3.5" strokeWidth={1.75} />
                </span>
                <h3 className="text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
                  强制刷新 IP 归属数据
                </h3>
              </div>
              <p className="text-[11.5px] leading-relaxed text-zinc-500 dark:text-zinc-400">
                重新加载离线 MMDB / 纯真 IP 库、刷新主控外网 IP 并全量回刷历史路由快照归属与运营商标签。
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2 pt-0.5">
              <Button
                variant="primary"
                size="xs"
                loading={refreshingGeoMode === 'reload'}
                disabled={refreshingGeoMode === 'redownload'}
                onClick={() => void handleForceRefreshGeo(false)}
              >
                {refreshingGeoMode !== 'reload' && (
                  <RefreshCw className="h-3 w-3" strokeWidth={1.75} />
                )}
                <span>刷新归属数据</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                loading={refreshingGeoMode === 'redownload'}
                disabled={refreshingGeoMode === 'reload'}
                onClick={() => void handleForceRefreshGeo(true)}
              >
                <span>更新库并刷新</span>
              </Button>
            </div>
          </SurfaceCard>

          {/* Action 3: Clear Historical Monitoring Data */}
          <SurfaceCard
            padding="sm"
            tone="subtle"
            className="flex flex-col justify-between gap-3"
          >
            <div className="space-y-1.5">
              <div className="flex items-center gap-2">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg border border-rose-500/25 bg-rose-500/10 text-rose-600 dark:border-rose-400/25 dark:bg-rose-500/15 dark:text-rose-300">
                  <Trash2 className="h-3.5 w-3.5" strokeWidth={1.75} />
                </span>
                <h3 className="text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
                  清空历史监控数据
                </h3>
              </div>
              <p className="text-[11.5px] leading-relaxed text-zinc-500 dark:text-zinc-400">
                按范围清理采样、聚合桶、路由快照、主机遥测、告警事件或时段归档（保留所有服务器、节点、规则与系统配置）。
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2 pt-0.5">
              <Button
                variant="danger"
                size="xs"
                onClick={() => {
                  setClearScope('all')
                  setClearModalOpen(true)
                }}
              >
                <Trash2 className="h-3 w-3" strokeWidth={1.75} />
                <span>清空历史数据...</span>
              </Button>
            </div>
          </SurfaceCard>
        </div>
      </SurfaceCard>

      {/* Clear History Confirmation Modal */}
      <ModalDialog
        open={clearModalOpen}
        title="清空历史监控数据"
        subtitle="请选择需要清理的历史数据范围，确认后立即执行并回收数据库空间"
        maxWidthClass="max-w-lg"
        onClose={() => {
          if (!clearing) setClearModalOpen(false)
        }}
        footer={
          <>
            <Button
              variant="secondary"
              size="sm"
              disabled={clearing}
              onClick={() => setClearModalOpen(false)}
            >
              取消
            </Button>
            <Button
              variant="danger"
              size="sm"
              loading={clearing}
              onClick={() => void handleConfirmClearHistory()}
            >
              {!clearing && <Trash2 className="h-3.5 w-3.5" strokeWidth={1.75} />}
              <span>确认清空所选数据</span>
            </Button>
          </>
        }
      >
        <div className="space-y-3.5">
          <div className="space-y-1.5" role="radiogroup" aria-label="清理数据范围">
            <div className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
              选择清理范围
            </div>
            <div className="grid grid-cols-1 gap-2">
              {CLEAR_SCOPE_OPTIONS.map((opt) => {
                const selected = clearScope === opt.value
                return (
                  <button
                    key={opt.value}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    disabled={clearing}
                    onClick={() => setClearScope(opt.value)}
                    className={cn(
                      'flex w-full cursor-pointer items-start gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-all',
                      selected
                        ? 'border-rose-500/45 bg-rose-500/[0.07] ring-1 ring-rose-500/20 dark:border-rose-400/40 dark:bg-rose-500/[0.11]'
                        : 'border-zinc-200/85 bg-white hover:border-zinc-300 hover:bg-zinc-50/80 dark:border-white/[0.08] dark:bg-[#18181C] dark:hover:border-white/[0.16] dark:hover:bg-white/[0.04]',
                    )}
                  >
                    <span
                      className={cn(
                        'mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full border',
                        selected
                          ? 'border-rose-500 bg-rose-500 dark:border-rose-400 dark:bg-rose-500'
                          : 'border-zinc-300 bg-white dark:border-white/[0.2] dark:bg-transparent',
                      )}
                    >
                      {selected && (
                        <span className="h-1.5 w-1.5 rounded-full bg-white" />
                      )}
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="text-[12.5px] font-semibold text-zinc-900 dark:text-zinc-100">
                        {opt.label}
                      </div>
                      <div className="mt-0.5 text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
                        {opt.description}
                      </div>
                    </div>
                  </button>
                )
              })}
            </div>
          </div>

          <div className="flex items-start gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-[11.5px] leading-relaxed text-amber-800 dark:border-amber-400/25 dark:bg-amber-500/10 dark:text-amber-300">
            <AlertTriangle
              className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400"
              strokeWidth={1.75}
            />
            <span>
              此操作不可撤销；服务器列表、探针节点、告警规则、时段配置与管理员账号均不受影响。
            </span>
          </div>
        </div>
      </ModalDialog>
    </div>
  )
}
