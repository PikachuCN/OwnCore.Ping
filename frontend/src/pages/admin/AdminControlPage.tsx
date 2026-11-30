import { useEffect, useState } from 'react'
import {
  Database,
  Globe2,
  Pause,
  Play,
  Radio,
  Save,
  SlidersHorizontal,
} from 'lucide-react'
import { api } from '../../api/client'
import {
  Badge,
  Button,
  FieldInput,
  FieldSelect,
  KpiTile,
  NumberField,
  PageHeader,
  SectionHeader,
  SettingRow,
  SurfaceCard,
  ToggleSwitch,
} from '../../components/ui'
import type { DBStats, SystemSettings } from '../../types/api'
import { extractErrorMessage, formatBytes } from '../../utils/format'
import { REGION_PRESET_OPTIONS } from '../../utils/geoCoords'

interface AdminControlPageProps {
  onSettingsChanged: (settings: SystemSettings) => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

export function AdminControlPage({
  onSettingsChanged,
  onNotify,
}: AdminControlPageProps) {
  const [settings, setSettings] = useState<SystemSettings | null>(null)
  const [dbStats, setDbStats] = useState<DBStats | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [toggling, setToggling] = useState(false)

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
            value={settings.centerRegionCode}
            onChange={(code) => {
              const found = REGION_PRESET_OPTIONS.find((r) => r.code === code)
              if (found) {
                setSettings({
                  ...settings,
                  centerRegionCode: found.code,
                  centerRegionName: found.name,
                  centerLatitude: found.lat,
                  centerLongitude: found.lon,
                })
              } else {
                setSettings({ ...settings, centerRegionCode: code })
              }
            }}
            options={REGION_PRESET_OPTIONS.map((r) => ({
              value: r.code,
              label: `${r.name} (${r.code})`,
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
          subtitle="后台自动将原始采样聚合为 5 分钟与 1 小时桶并清理过期数据，兼顾毫秒查询与低磁盘占用"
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
              sub={dbStats.filePath}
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
              sub="已落盘审计记录"
            />
          </div>
        )}
      </SurfaceCard>
    </div>
  )
}
