import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  CalendarClock,
  Clock,
  Download,
  Edit3,
  FileText,
  Globe,
  Play,
  Plus,
  RefreshCw,
  Save,
  Send,
  Trash2,
} from 'lucide-react'
import { api, isDemoMode } from '../../api/client'
import {
  Badge,
  Button,
  CheckBox,
  EmptyState,
  FieldInput,
  FieldSelect,
  ModalDialog,
  NumberField,
  PageHeader,
  SectionHeader,
  SegmentedControl,
  SettingRow,
  SurfaceCard,
  ToggleSwitch,
  type BadgeTone,
  cn,
} from '../../components/ui'
import type {
  AlertChannel,
  DeltaSeverity,
  MetricDelta,
  MonitorNode,
  ReportTimeWindow,
  WindowProbeScope,
  WindowReport,
} from '../../types/api'
import {
  extractErrorMessage,
  formatMs,
  formatScore,
  getChannelTypeLabel,
  getLatencyColorClass,
  getLossColorClass,
  getScoreColorClass,
  getStabilityGradeMeta,
} from '../../utils/format'

interface AdminWindowReportsPageProps {
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type WindowReportsSubTab = 'rules' | 'archives'

const CUSTOM_TZ_VALUE = '__custom__'

const COMMON_TIMEZONES: Array<{ value: string; label: string }> = [
  { value: 'Asia/Shanghai', label: 'Asia/Shanghai (北京时间 UTC+8)' },
  { value: 'Asia/Hong_Kong', label: 'Asia/Hong_Kong (香港时间 UTC+8)' },
  { value: 'Asia/Tokyo', label: 'Asia/Tokyo (东京时间 UTC+9)' },
  { value: 'Asia/Singapore', label: 'Asia/Singapore (新加坡时间 UTC+8)' },
  { value: 'UTC', label: 'UTC (协调世界时 UTC+0)' },
  { value: 'America/Los_Angeles', label: 'America/Los_Angeles (美国太平洋时间)' },
  { value: 'America/New_York', label: 'America/New_York (美国东部时间)' },
  { value: 'Europe/London', label: 'Europe/London (伦敦时间)' },
  { value: 'Europe/Frankfurt', label: 'Europe/Frankfurt (法兰克福时间)' },
  { value: CUSTOM_TZ_VALUE, label: '自定义 IANA 时区...' },
]

const PRESET_TZ_SET = new Set(
  COMMON_TIMEZONES.map((item) => item.value).filter((v) => v !== CUSTOM_TZ_VALUE),
)

interface WindowFormDraft {
  name: string
  slug: string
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
}

function getTodayDateString(): string {
  const now = new Date()
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const d = String(now.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

function parseTimeOfDay(raw: string, allow24: boolean): number | null {
  const trimmed = raw.trim()
  const match = /^(\d{1,2}):(\d{2})$/.exec(trimmed)
  if (!match) return null
  const hour = Number(match[1])
  const minute = Number(match[2])
  if (!Number.isInteger(hour) || !Number.isInteger(minute)) return null
  if (allow24 && hour === 24 && minute === 0) return 1440
  if (hour < 0 || hour > 23 || minute < 0 || minute > 59) return null
  const total = hour * 60 + minute
  if (allow24 && total === 0) return null
  return total
}

function formatMinuteOfDay(minute: number): string {
  if (minute >= 1440) return '24:00'
  const clamped = Math.max(0, Math.min(1439, Math.floor(minute)))
  const h = String(Math.floor(clamped / 60)).padStart(2, '0')
  const m = String(clamped % 60).padStart(2, '0')
  return `${h}:${m}`
}

function getDurationMinutes(startMinute: number, endMinute: number): number {
  if (endMinute > startMinute) return endMinute - startMinute
  return 1440 - startMinute + endMinute
}

function formatDurationZh(minutes: number): string {
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (h > 0 && m > 0) return `${h} 小时 ${m} 分`
  if (h > 0) return `${h} 小时`
  return `${m} 分钟`
}

function buildSlugFromName(name: string): string {
  const ascii = name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
  if (ascii) return ascii
  return `win_${Date.now().toString(36)}`
}

function getDeltaTone(severity?: DeltaSeverity): BadgeTone {
  switch (severity) {
    case 'degraded':
      return 'rose'
    case 'elevated':
      return 'amber'
    case 'improved':
      return 'emerald'
    case 'stable':
    default:
      return 'neutral'
  }
}

function formatDeltaCompact(delta?: MetricDelta): string {
  if (!delta || !delta.available) return '—'
  const msSign = delta.avgMsDelta >= 0 ? '+' : ''
  const pctSign = delta.avgMsPct >= 0 ? '+' : ''
  return `${msSign}${delta.avgMsDelta.toFixed(1)} ms (${pctSign}${delta.avgMsPct.toFixed(1)}%)`
}

function getTriggerMeta(source: WindowReport['triggerSource']): {
  label: string
  tone: BadgeTone
} {
  switch (source) {
    case 'auto':
      return { label: '自动', tone: 'accent' }
    case 'backfill':
      return { label: '补录', tone: 'neutral' }
    case 'manual':
      return { label: '手动', tone: 'violet' }
    default:
      return { label: source, tone: 'neutral' }
  }
}

function getNotifyStatusMeta(status: WindowReport['notifyStatus']): {
  label: string
  tone: BadgeTone
  dot: boolean
} {
  switch (status) {
    case 'sent':
      return { label: '已推送', tone: 'emerald', dot: true }
    case 'failed':
      return { label: '失败', tone: 'rose', dot: true }
    case 'skipped':
    default:
      return { label: '未推送', tone: 'neutral', dot: false }
  }
}

function getProbeScopeLabel(w: ReportTimeWindow): string {
  if (w.probeScope === 'all_and_each') return '汇聚 + 全探针'
  if (w.probeScope === 'custom') {
    const count = (w.probeNodeIds ?? []).length
    return `汇聚 + ${count} 个探针`
  }
  return '全部汇聚视图'
}

function buildArchiveMarkdownClient(report: WindowReport): string {
  const gradeLabel = getStabilityGradeMeta(report.stabilityGrade).label
  const lines = [
    `# OwnCore.Ping 分时段归档报告（${report.reportDate} · ${report.windowName}）`,
    '',
    `- 统计时段：${report.startTime} - ${report.endTime}（时区：${report.timezone}）`,
    `- 观测视角：${report.probeNodeName || (report.probeNodeId === 'all' ? '全部汇聚视图' : report.probeNodeId)}`,
    `- 覆盖规模：${report.serverCount} 台服务器 · 累计 ${report.totalSamples} 次采样`,
    `- 触发来源：${getTriggerMeta(report.triggerSource).label} · 推送状态：${getNotifyStatusMeta(report.notifyStatus).label}`,
    '',
    '## 核心指标总览',
    '',
    '| 指标 | 数值 |',
    '| --- | --- |',
    `| 综合稳定性评分 | ${report.stabilityScore.toFixed(1)} / 100（${gradeLabel}） |`,
    `| 综合可用率 | ${report.overallUptimePct.toFixed(2)}% |`,
    `| 平均 / P95 / 峰值延迟 | ${report.overallAvgLatencyMs.toFixed(1)} ms / ${report.overallP95LatencyMs.toFixed(1)} ms / ${report.overallMaxLatencyMs.toFixed(1)} ms |`,
    `| 平均抖动 / 丢包率 | ${report.overallJitterMs.toFixed(1)} ms / ${report.overallAvgLossPct.toFixed(2)}% |`,
    `| 对比基线变化 | ${formatDeltaCompact(report.vsBaseline)} |`,
    `| 对比昨日同时段 | ${formatDeltaCompact(report.vsYesterday)} |`,
    `| 对比近7日同时段 | ${formatDeltaCompact(report.vs7dAvg)} |`,
    '',
  ]
  if (report.summary) {
    lines.push('## 诊断摘要', '', report.summary, '')
  }
  if (report.recommendations && report.recommendations.length > 0) {
    lines.push('## 优化建议', '')
    for (const rec of report.recommendations) {
      lines.push(`- ${rec}`)
    }
    lines.push('')
  }
  if (report.servers && report.servers.length > 0) {
    lines.push(
      '## 各服务器时段明细',
      '',
      '| 服务器 | 主机 | 评分 | 可用率 | 平均延迟 | P95 延迟 | 丢包率 | 相对基线 | 相对昨日 |',
      '| --- | --- | --- | --- | --- | --- | --- | --- | --- |',
    )
    for (const s of report.servers) {
      lines.push(
        `| ${s.serverName} | \`${s.host}\` | ${s.stabilityScore.toFixed(1)} | ${s.uptimePct.toFixed(2)}% | ${s.latencyAvgMs.toFixed(1)} ms | ${s.latencyP95Ms.toFixed(1)} ms | ${s.lossAvgPct.toFixed(2)}% | ${formatDeltaCompact(s.vsBaseline)} | ${formatDeltaCompact(s.vsYesterday)} |`,
      )
    }
  }
  return lines.join('\n')
}

export function AdminWindowReportsPage({ onNotify }: AdminWindowReportsPageProps) {
  const [subTab, setSubTab] = useState<WindowReportsSubTab>('rules')
  const [loading, setLoading] = useState(true)

  // Global config state
  const [windowReportEnabled, setWindowReportEnabled] = useState(true)
  const [timezoneSelect, setTimezoneSelect] = useState('Asia/Shanghai')
  const [customTimezone, setCustomTimezone] = useState('')
  const [savingConfig, setSavingConfig] = useState(false)

  // Core data
  const [windows, setWindows] = useState<ReportTimeWindow[]>([])
  const [channels, setChannels] = useState<AlertChannel[]>([])
  const [nodes, setNodes] = useState<MonitorNode[]>([])
  const [archives, setArchives] = useState<WindowReport[]>([])
  const [archiveTotal, setArchiveTotal] = useState(0)
  const [archivesLoading, setArchivesLoading] = useState(false)

  // Window CRUD modal state
  const [modalOpen, setModalOpen] = useState(false)
  const [editingWindowId, setEditingWindowId] = useState<string | null>(null)
  const [draft, setDraft] = useState<WindowFormDraft>({
    name: '',
    slug: '',
    startTime: '19:00',
    endTime: '24:00',
    isBaseline: false,
    enabled: true,
    autoArchive: true,
    autoNotify: false,
    channelIds: [],
    probeScope: 'all_aggregate',
    probeNodeIds: [],
    sortOrder: 10,
  })
  const [savingWindow, setSavingWindow] = useState(false)
  const [togglingId, setTogglingId] = useState<string | null>(null)

  // Manual generation controls
  const [genWindowId, setGenWindowId] = useState('')
  const [genDate, setGenDate] = useState(() => getTodayDateString())
  const [genProbeId, setGenProbeId] = useState('all')
  const [genNotify, setGenNotify] = useState(false)
  const [generating, setGenerating] = useState(false)

  // Archive filters & row actions
  const [filterWindowId, setFilterWindowId] = useState('')
  const [filterProbeId, setFilterProbeId] = useState('')
  const [pushModalReport, setPushModalReport] = useState<WindowReport | null>(null)
  const [pushChannelIds, setPushChannelIds] = useState<string[]>([])
  const [pushingId, setPushingId] = useState<string | null>(null)
  const [exportingId, setExportingId] = useState<string | null>(null)

  const proberNodes = useMemo(
    () =>
      nodes.filter(
        (n) => n.role === 'center' || n.role === 'probe' || n.role === 'both',
      ),
    [nodes],
  )

  const effectiveTimezone =
    timezoneSelect === CUSTOM_TZ_VALUE ? customTimezone.trim() : timezoneSelect

  const applyTimezoneState = useCallback((tz?: string) => {
    const normalized = (tz || 'Asia/Shanghai').trim() || 'Asia/Shanghai'
    if (PRESET_TZ_SET.has(normalized)) {
      setTimezoneSelect(normalized)
      setCustomTimezone('')
    } else {
      setTimezoneSelect(CUSTOM_TZ_VALUE)
      setCustomTimezone(normalized)
    }
  }, [])

  const loadArchives = useCallback(
    async (opts?: { windowId?: string; probeId?: string }) => {
      setArchivesLoading(true)
      try {
        const wId = opts?.windowId !== undefined ? opts.windowId : filterWindowId
        const pId = opts?.probeId !== undefined ? opts.probeId : filterProbeId
        const res = await api.listAdminWindowArchives({
          windowId: wId || undefined,
          probeId: pId || undefined,
          limit: 100,
        })
        setArchives(res.reports ?? [])
        setArchiveTotal(res.total ?? (res.reports ?? []).length)
      } catch (err) {
        onNotify('error', '加载历史归档列表失败', extractErrorMessage(err))
      } finally {
        setArchivesLoading(false)
      }
    },
    [filterWindowId, filterProbeId, onNotify],
  )

  const loadCore = useCallback(async () => {
    try {
      const [winRes, chList, nodeList] = await Promise.all([
        api.listAdminReportWindows(),
        api.listAlertChannels(),
        api.listAdminNodes(),
      ])
      setWindows(winRes.windows ?? [])
      setWindowReportEnabled(
        winRes.windowReportEnabled ?? winRes.enabled ?? true,
      )
      applyTimezoneState(winRes.timezone)
      setChannels(chList ?? [])
      setNodes(nodeList ?? [])
    } catch (err) {
      onNotify('error', '加载时段报告配置失败', extractErrorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [applyTimezoneState, onNotify])

  const loadAll = useCallback(async () => {
    await Promise.all([loadCore(), loadArchives()])
  }, [loadCore, loadArchives])

  useEffect(() => {
    void loadCore()
  }, [loadCore])

  useEffect(() => {
    void loadArchives()
  }, [loadArchives])

  /* ---------------------------- Global Config ---------------------------- */

  const handleSaveConfig = async () => {
    if (!effectiveTimezone) {
      onNotify('warning', '请填写有效的 IANA 时区名称', '例如 Asia/Shanghai 或 UTC')
      return
    }
    setSavingConfig(true)
    try {
      const res = await api.updateWindowReportConfig({
        windowReportEnabled,
        reportTimezone: effectiveTimezone,
      })
      const nextEnabled =
        res.settings?.windowReportEnabled ?? windowReportEnabled
      const nextTz = res.settings?.reportTimezone || effectiveTimezone
      setWindowReportEnabled(nextEnabled)
      applyTimezoneState(nextTz)
      onNotify(
        'success',
        '时段报告全局配置已保存',
        `时区：${nextTz} · 自动归档：${nextEnabled ? '已启用' : '已暂停'}`,
      )
    } catch (err) {
      onNotify('error', '保存全局配置失败', extractErrorMessage(err))
    } finally {
      setSavingConfig(false)
    }
  }

  /* --------------------------- Time Window CRUD -------------------------- */

  const openCreateWindow = () => {
    const nextOrder =
      windows.length > 0
        ? Math.max(...windows.map((w) => w.sortOrder || 0)) + 1
        : 1
    setEditingWindowId(null)
    setDraft({
      name: '',
      slug: '',
      startTime: '20:00',
      endTime: '23:00',
      isBaseline: windows.length === 0,
      enabled: true,
      autoArchive: true,
      autoNotify: false,
      channelIds: [],
      probeScope: 'all_aggregate',
      probeNodeIds: [],
      sortOrder: nextOrder,
    })
    setModalOpen(true)
  }

  const openEditWindow = (win: ReportTimeWindow) => {
    setEditingWindowId(win.id)
    setDraft({
      name: win.name,
      slug: win.slug,
      startTime: win.startTime || formatMinuteOfDay(win.startMinute),
      endTime: win.endTime || formatMinuteOfDay(win.endMinute),
      isBaseline: win.isBaseline,
      enabled: win.enabled,
      autoArchive: win.autoArchive,
      autoNotify: win.autoNotify,
      channelIds: [...(win.channelIds ?? [])],
      probeScope: win.probeScope || 'all_aggregate',
      probeNodeIds: [...(win.probeNodeIds ?? [])],
      sortOrder: win.sortOrder ?? 0,
    })
    setModalOpen(true)
  }

  const draftTimePreview = useMemo(() => {
    const startMin = parseTimeOfDay(draft.startTime, false)
    const endMin = parseTimeOfDay(draft.endTime, true)
    if (startMin === null) {
      return { valid: false, error: '起始时间格式无效（需在 00:00 至 23:59 之间）' }
    }
    if (endMin === null) {
      return { valid: false, error: '结束时间格式无效（需在 00:01 至 24:00 之间）' }
    }
    if (startMin === endMin) {
      return { valid: false, error: '起始时间与结束时间不能相同' }
    }
    const crossMidnight = endMin < startMin
    const durationMin = getDurationMinutes(startMin, endMin)
    return {
      valid: true,
      startMin,
      endMin,
      crossMidnight,
      durationMin,
      error: '',
    }
  }, [draft.startTime, draft.endTime])

  const handleSaveWindow = async () => {
    const name = draft.name.trim()
    if (!name) {
      onNotify('warning', '请填写时段名称')
      return
    }
    if (!draftTimePreview.valid || draftTimePreview.startMin === undefined || draftTimePreview.endMin === undefined) {
      onNotify('warning', '时段起止时间校验未通过', draftTimePreview.error)
      return
    }
    if (draft.probeScope === 'custom' && draft.probeNodeIds.length === 0) {
      onNotify('warning', '请选择至少一个指定探针，或切换为仅全部汇聚视图')
      return
    }
    if (draft.autoNotify && draft.channelIds.length === 0) {
      onNotify('warning', '已开启自动推送通知，请至少勾选一个通知渠道')
      return
    }

    const startMinute = draftTimePreview.startMin
    const endMinute = draftTimePreview.endMin
    const startTime = formatMinuteOfDay(startMinute)
    const endTime = formatMinuteOfDay(endMinute)
    const slug = draft.slug.trim() || buildSlugFromName(name)

    const payload: Omit<ReportTimeWindow, 'id' | 'createdAt' | 'updatedAt'> = {
      name,
      slug,
      startMinute,
      endMinute,
      startTime,
      endTime,
      isBaseline: draft.isBaseline,
      enabled: draft.enabled,
      autoArchive: draft.autoArchive,
      autoNotify: draft.autoNotify,
      channelIds: draft.channelIds,
      probeScope: draft.probeScope,
      probeNodeIds: draft.probeScope === 'custom' ? draft.probeNodeIds : [],
      sortOrder: draft.sortOrder,
    }

    setSavingWindow(true)
    try {
      if (editingWindowId) {
        await api.updateReportWindow(editingWindowId, {
          ...payload,
          id: editingWindowId,
        })
        onNotify('success', `时段规则「${name}」已更新`)
      } else {
        await api.createReportWindow(payload)
        onNotify('success', `时段规则「${name}」已创建`)
      }
      setModalOpen(false)
      await loadAll()
    } catch (err) {
      onNotify('error', '保存时段规则失败', extractErrorMessage(err))
    } finally {
      setSavingWindow(false)
    }
  }

  const handleToggleWindowEnabled = async (win: ReportTimeWindow, next: boolean) => {
    setTogglingId(win.id)
    try {
      await api.updateReportWindow(win.id, { ...win, enabled: next })
      setWindows((prev) =>
        prev.map((item) =>
          item.id === win.id ? { ...item, enabled: next } : item,
        ),
      )
      onNotify(
        'info',
        `时段「${win.name}」已${next ? '启用' : '停用'}`,
      )
    } catch (err) {
      onNotify('error', '切换时段状态失败', extractErrorMessage(err))
    } finally {
      setTogglingId(null)
    }
  }

  const handleDeleteWindow = async (win: ReportTimeWindow) => {
    if (
      !window.confirm(
        `确定删除时段规则「${win.name}」(${win.startTime} - ${win.endTime})？已生成的历史归档将保留。`,
      )
    ) {
      return
    }
    try {
      await api.deleteReportWindow(win.id)
      onNotify('info', `已删除时段规则「${win.name}」`)
      await loadAll()
    } catch (err) {
      onNotify('error', '删除时段规则失败', extractErrorMessage(err))
    }
  }

  const toggleDraftChannel = (chId: string) => {
    setDraft((prev) => {
      const exists = prev.channelIds.includes(chId)
      return {
        ...prev,
        channelIds: exists
          ? prev.channelIds.filter((id) => id !== chId)
          : [...prev.channelIds, chId],
      }
    })
  }

  const toggleDraftProbe = (nodeId: string) => {
    setDraft((prev) => {
      const exists = prev.probeNodeIds.includes(nodeId)
      return {
        ...prev,
        probeNodeIds: exists
          ? prev.probeNodeIds.filter((id) => id !== nodeId)
          : [...prev.probeNodeIds, nodeId],
      }
    })
  }

  /* ---------------------- Manual Generate & Archives --------------------- */

  const handleGenerate = async () => {
    if (genDate && !/^\d{4}-\d{2}-\d{2}$/.test(genDate.trim())) {
      onNotify('warning', '报告日期格式无效', '请使用 YYYY-MM-DD 格式')
      return
    }
    setGenerating(true)
    try {
      const res = await api.generateWindowReports({
        windowId: genWindowId || undefined,
        reportDate: genDate.trim() || undefined,
        probeNodeId: genProbeId || 'all',
        notify: genNotify,
      })
      onNotify(
        'success',
        `已生成 ${res.count} 份时段归档报告`,
        genNotify ? '已同步尝试发送绑定渠道推送' : undefined,
      )
      await loadArchives()
    } catch (err) {
      onNotify('error', '生成时段报告失败', extractErrorMessage(err))
    } finally {
      setGenerating(false)
    }
  }

  const openPushModal = (report: WindowReport) => {
    if (channels.length === 0) {
      onNotify(
        'warning',
        '尚未配置通知渠道',
        '请先前往「告警中心 -> 通知渠道」新增至少一个推送渠道',
      )
      return
    }
    const matchedWin = windows.find((w) => w.id === report.windowId)
    const preset =
      matchedWin && matchedWin.channelIds && matchedWin.channelIds.length > 0
        ? matchedWin.channelIds.filter((id) => channels.some((c) => c.id === id))
        : channels.filter((c) => c.enabled).map((c) => c.id)
    setPushChannelIds(preset)
    setPushModalReport(report)
  }

  const handleConfirmPush = async () => {
    if (!pushModalReport) return
    if (pushChannelIds.length === 0) {
      onNotify('warning', '请至少选择一个通知渠道')
      return
    }
    const reportId = pushModalReport.id
    setPushingId(reportId)
    try {
      const res = await api.notifyWindowArchive(reportId, pushChannelIds)
      setArchives((prev) =>
        prev.map((item) => (item.id === reportId ? { ...item, ...res.report } : item)),
      )
      setPushModalReport(null)
      onNotify(
        'success',
        `归档报告推送成功 · ${pushModalReport.reportDate} ${pushModalReport.windowName}`,
      )
    } catch (err) {
      onNotify('error', '推送归档报告失败', extractErrorMessage(err))
      await loadArchives()
    } finally {
      setPushingId(null)
    }
  }

  const handleExportMarkdown = async (report: WindowReport) => {
    setExportingId(report.id)
    try {
      if (!isDemoMode()) {
        const url = api.getWindowArchiveExportUrl(report.id, 'md')
        const a = document.createElement('a')
        a.href = url
        a.download = `owncore-window-${report.reportDate}-${report.windowSlug || report.windowId}.md`
        document.body.appendChild(a)
        a.click()
        a.remove()
        onNotify('info', '正在下载 Markdown 归档报告')
        return
      }
      const detail = await api.getWindowArchiveDetail(report.id)
      const md = buildArchiveMarkdownClient(detail)
      const blob = new Blob([md], { type: 'text/markdown;charset=utf-8' })
      const objUrl = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = objUrl
      a.download = `owncore-window-${report.reportDate}-${report.windowSlug || report.windowId}.md`
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(objUrl)
      onNotify('success', '已导出 Markdown 归档报告')
    } catch (err) {
      onNotify('error', '导出 Markdown 失败', extractErrorMessage(err))
    } finally {
      setExportingId(null)
    }
  }

  const handleDeleteArchive = async (report: WindowReport) => {
    if (
      !window.confirm(
        `确定删除 ${report.reportDate}「${report.windowName}」(${report.probeNodeName || report.probeNodeId}) 的归档报告？`,
      )
    ) {
      return
    }
    try {
      await api.deleteWindowArchive(report.id)
      onNotify('info', '已删除归档报告')
      await loadArchives()
    } catch (err) {
      onNotify('error', '删除归档报告失败', extractErrorMessage(err))
    }
  }

  const enabledWindowsCount = windows.filter((w) => w.enabled).length

  return (
    <div className="page-enter space-y-4 pb-6">
      <PageHeader
        step="05"
        title="分时段报告与自动归档"
        description="按低峰、早高峰、日间平峰、晚高峰或跨午夜时段持续归档 Ping 变化趋势，支持多视角生成与渠道推送"
        meta={
          <SegmentedControl<WindowReportsSubTab>
            size="sm"
            value={subTab}
            onChange={setSubTab}
            options={[
              { value: 'rules', label: '时段规则与配置', badge: windows.length },
              { value: 'archives', label: '历史归档与补生成', badge: archiveTotal },
            ]}
          />
        }
        actions={
          subTab === 'rules' ? (
            <>
              <Button variant="secondary" size="sm" onClick={() => void loadAll()}>
                <RefreshCw className="h-3.5 w-3.5" />
                <span>刷新</span>
              </Button>
              <Button variant="accent" size="sm" onClick={openCreateWindow}>
                <Plus className="h-3.5 w-3.5" />
                <span>新增时段规则</span>
              </Button>
            </>
          ) : (
            <Button
              variant="secondary"
              size="sm"
              loading={archivesLoading}
              onClick={() => void loadArchives()}
            >
              {!archivesLoading && <RefreshCw className="h-3.5 w-3.5" />}
              <span>刷新归档列表</span>
            </Button>
          )
        }
      />

      {loading ? (
        <div className="py-16 text-center text-xs text-zinc-400">
          正在加载分时段报告配置...
        </div>
      ) : subTab === 'rules' ? (
        <div className="space-y-4">
          {/* Global Settings Card */}
          <SurfaceCard padding="md" className="space-y-3.5">
            <SectionHeader
              icon={<Globe className="h-3.5 w-3.5" />}
              title="全局归档调度与统计时区"
              subtitle="所有时段边界、工作日/周末划分以及每日归档日期均按此处 IANA 时区计算"
              right={
                <div className="flex items-center gap-2">
                  <Badge
                    tone={windowReportEnabled ? 'emerald' : 'amber'}
                    dot
                    size="xs"
                  >
                    {windowReportEnabled
                      ? `自动调度运行中 · ${enabledWindowsCount} 个启用时段`
                      : '自动归档已暂停'}
                  </Badge>
                  <Button
                    variant="accent"
                    size="xs"
                    loading={savingConfig}
                    onClick={() => void handleSaveConfig()}
                  >
                    {!savingConfig && <Save className="h-3 w-3" />}
                    <span>保存配置</span>
                  </Button>
                </div>
              }
            />

            <SettingRow
              borderTop
              label="启用分时段自动归档报告"
              description="开启后，主控中心在每个已启用且开启自动归档的时段结束后自动汇总并持久化报告，启动时静默补齐近 24 小时缺失记录"
              control={
                <ToggleSwitch
                  checked={windowReportEnabled}
                  onChange={setWindowReportEnabled}
                />
              }
            />

            <div className="grid grid-cols-1 gap-3 border-t border-zinc-200/75 pt-3.5 sm:grid-cols-2 dark:border-white/[0.06]">
              <FieldSelect
                label="统计与归档时区"
                value={timezoneSelect}
                onChange={(val) => {
                  setTimezoneSelect(val)
                  if (val === CUSTOM_TZ_VALUE && !customTimezone) {
                    setCustomTimezone('Asia/Shanghai')
                  }
                }}
                options={COMMON_TIMEZONES}
                hint="默认使用 Asia/Shanghai (北京时间 UTC+8)，内置完整 IANA 时区数据"
              />
              {timezoneSelect === CUSTOM_TZ_VALUE ? (
                <FieldInput
                  label="自定义 IANA 时区标识"
                  mono
                  value={customTimezone}
                  onChange={(e) => setCustomTimezone(e.target.value)}
                  placeholder="例如 Asia/Taipei 或 Europe/Berlin"
                  hint="填写标准 IANA 时区名（区分大小写），如无效将自动回退至 Asia/Shanghai"
                />
              ) : (
                <div className="flex flex-col justify-center rounded-xl border border-zinc-200/75 bg-[#F4F4F6]/65 px-3.5 py-2.5 dark:border-white/[0.06] dark:bg-[#18181C]/70">
                  <div className="text-[11px] font-medium text-zinc-500 dark:text-zinc-400">
                    当前生效统计时区
                  </div>
                  <div className="mt-0.5 flex items-center gap-2">
                    <span className="font-mono-code text-[13px] font-semibold text-zinc-900 dark:text-zinc-100">
                      {effectiveTimezone}
                    </span>
                    <Badge tone="neutral" size="xs">
                      IANA
                    </Badge>
                  </div>
                </div>
              )}
            </div>
          </SurfaceCard>

          {/* Time Windows CRUD Card */}
          <SurfaceCard padding="none" className="overflow-hidden">
            <div className="border-b border-zinc-200/80 px-4 py-3 dark:border-white/[0.07]">
              <SectionHeader
                icon={<CalendarClock className="h-3.5 w-3.5" />}
                title="时段规则列表"
                subtitle="支持自定义起止时间与跨午夜时段；标记为基线的时段将作为延迟涨幅（vsBaseline）参照"
                right={
                  <Button variant="secondary" size="xs" onClick={openCreateWindow}>
                    <Plus className="h-3 w-3" />
                    <span>新增时段</span>
                  </Button>
                }
              />
            </div>

            {windows.length === 0 ? (
              <div className="p-6">
                <EmptyState
                  icon={<Clock className="h-5 w-5" />}
                  title="尚未配置时段规则"
                  description="创建凌晨低峰、早高峰、日间平峰或晚高峰等时段规则，开启周期性网络质量对比与自动归档。"
                  actions={
                    <Button variant="accent" size="sm" onClick={openCreateWindow}>
                      <Plus className="h-3.5 w-3.5" />
                      <span>创建第一个时段规则</span>
                    </Button>
                  }
                />
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full min-w-[880px] border-collapse text-left text-xs">
                  <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                    <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                      <th className="px-4 py-2">时段名称</th>
                      <th className="px-3 py-2">起止时间</th>
                      <th className="px-3 py-2">归档视角范围</th>
                      <th className="px-3 py-2">自动归档与推送</th>
                      <th className="px-3 py-2">排序</th>
                      <th className="px-3 py-2">启用</th>
                      <th className="px-4 py-2 text-right">操作</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                    {windows.map((w) => {
                      const crossMidnight = w.endMinute < w.startMinute
                      const durMin = getDurationMinutes(w.startMinute, w.endMinute)
                      const boundChannels = (w.channelIds ?? []).map((cid) => ({
                        id: cid,
                        name: channels.find((c) => c.id === cid)?.name ?? cid,
                      }))
                      const customProbeTitle =
                        w.probeScope === 'custom' && (w.probeNodeIds ?? []).length > 0
                          ? (w.probeNodeIds ?? [])
                              .map((pid) => nodes.find((n) => n.id === pid)?.name ?? pid)
                              .join('、')
                          : undefined

                      return (
                        <tr
                          key={w.id}
                          className="transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]"
                        >
                          <td className="px-4 py-2.5">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="font-semibold text-zinc-900 dark:text-zinc-100">
                                {w.name}
                              </span>
                              {w.isBaseline && (
                                <Badge tone="violet" size="xs">
                                  基线时段
                                </Badge>
                              )}
                            </div>
                            <div className="mt-0.5 font-mono-code text-[10.5px] text-zinc-400 dark:text-zinc-500">
                              {w.slug}
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="num-tabular font-mono-code font-medium text-zinc-800 dark:text-zinc-100">
                                {w.startTime || formatMinuteOfDay(w.startMinute)} -{' '}
                                {w.endTime || formatMinuteOfDay(w.endMinute)}
                              </span>
                              {crossMidnight && (
                                <Badge tone="amber" size="xs">
                                  跨午夜
                                </Badge>
                              )}
                            </div>
                            <div className="mt-0.5 text-[10.5px] text-zinc-400 dark:text-zinc-500">
                              时长 {formatDurationZh(durMin)}
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <Badge
                              tone={w.probeScope === 'all_aggregate' ? 'neutral' : 'accent'}
                              size="xs"
                              title={customProbeTitle}
                            >
                              {getProbeScopeLabel(w)}
                            </Badge>
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="flex flex-wrap items-center gap-1">
                              <Badge
                                tone={w.autoArchive ? 'emerald' : 'neutral'}
                                dot={w.autoArchive}
                                size="xs"
                              >
                                {w.autoArchive ? '自动归档' : '仅手动'}
                              </Badge>
                              <Badge
                                tone={w.autoNotify ? 'accent' : 'neutral'}
                                size="xs"
                              >
                                {w.autoNotify ? '自动推送' : '不推送'}
                              </Badge>
                            </div>
                            {boundChannels.length > 0 && (
                              <div className="mt-1 flex flex-wrap gap-1">
                                {boundChannels.map((ch) => (
                                  <Badge key={ch.id} tone="neutral" size="xs">
                                    {ch.name}
                                  </Badge>
                                ))}
                              </div>
                            )}
                          </td>
                          <td className="num-tabular px-3 py-2.5 font-mono-code text-zinc-500 dark:text-zinc-400">
                            {w.sortOrder}
                          </td>
                          <td className="px-3 py-2.5">
                            <ToggleSwitch
                              checked={w.enabled}
                              disabled={togglingId === w.id}
                              onChange={(next) =>
                                void handleToggleWindowEnabled(w, next)
                              }
                            />
                          </td>
                          <td className="px-4 py-2.5">
                            <div className="flex items-center justify-end gap-1">
                              <Button
                                variant="ghost"
                                size="xs"
                                onClick={() => openEditWindow(w)}
                              >
                                <Edit3 className="h-3.5 w-3.5" />
                                <span>编辑</span>
                              </Button>
                              <Button
                                variant="ghost"
                                size="xs"
                                onClick={() => void handleDeleteWindow(w)}
                                className="text-rose-600 hover:bg-rose-500/10 dark:text-rose-400"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </Button>
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </SurfaceCard>
        </div>
      ) : (
        <div className="space-y-4">
          {/* Manual Generation / Backfill Bar */}
          <SurfaceCard padding="md" className="space-y-3.5">
            <SectionHeader
              icon={<Play className="h-3.5 w-3.5" />}
              title="手动生成与历史日期补录"
              subtitle="按指定日期、时段与观测视角即时重算并保存报告；如已存在同维度归档，手动执行将覆盖刷新"
            />

            <div className="grid grid-cols-1 gap-3 pt-1 sm:grid-cols-2 lg:grid-cols-4">
              <FieldSelect
                label="目标时段"
                value={genWindowId}
                onChange={setGenWindowId}
                options={[
                  { value: '', label: '全部启用时段' },
                  ...windows.map((w) => ({
                    value: w.id,
                    label: `${w.name} (${w.startTime} - ${w.endTime})`,
                  })),
                ]}
              />
              <FieldInput
                label="报告日期 (YYYY-MM-DD)"
                type="date"
                mono
                value={genDate}
                onChange={(e) => setGenDate(e.target.value)}
              />
              <FieldSelect
                label="观测探针视角"
                value={genProbeId}
                onChange={setGenProbeId}
                options={[
                  { value: 'all', label: '全部汇聚视图' },
                  ...proberNodes.map((n) => ({
                    value: n.id,
                    label: n.regionName ? `${n.name} (${n.regionName})` : n.name,
                  })),
                ]}
              />
              <div className="flex flex-col justify-end">
                <Button
                  variant="accent"
                  size="sm"
                  loading={generating}
                  onClick={() => void handleGenerate()}
                  className="w-full"
                >
                  {!generating && <Play className="h-3.5 w-3.5" />}
                  <span>立即生成报告</span>
                </Button>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-zinc-200/75 pt-3 dark:border-white/[0.06]">
              <ToggleSwitch
                checked={genNotify}
                onChange={setGenNotify}
                label="生成后立即推送通知"
                description="仅对已绑定通知渠道的时段生效，开启后将在报告生成完毕时向对应渠道发送汇总消息"
              />
            </div>
          </SurfaceCard>

          {/* Archived Reports Management Table */}
          <SurfaceCard padding="none" className="overflow-hidden">
            <div className="flex flex-wrap items-center justify-between gap-3 border-b border-zinc-200/80 px-4 py-3 dark:border-white/[0.07]">
              <SectionHeader
                icon={<FileText className="h-3.5 w-3.5" />}
                title="已归档时段报告"
                subtitle={`共 ${archiveTotal} 份归档记录 · 支持即时重推通知、导出 Markdown 与清理`}
              />
              <div className="flex flex-wrap items-center gap-2">
                <FieldSelect
                  value={filterWindowId}
                  onChange={setFilterWindowId}
                  options={[
                    { value: '', label: '全部时段' },
                    ...windows.map((w) => ({
                      value: w.id,
                      label: w.name,
                    })),
                  ]}
                  className="w-36"
                />
                <FieldSelect
                  value={filterProbeId}
                  onChange={setFilterProbeId}
                  options={[
                    { value: '', label: '全部视角' },
                    { value: 'all', label: '全部汇聚视图' },
                    ...proberNodes.map((n) => ({
                      value: n.id,
                      label: n.name,
                    })),
                  ]}
                  className="w-40"
                />
              </div>
            </div>

            {archivesLoading && archives.length === 0 ? (
              <div className="py-12 text-center text-xs text-zinc-400">
                正在加载历史归档...
              </div>
            ) : archives.length === 0 ? (
              <div className="p-6">
                <EmptyState
                  icon={<FileText className="h-5 w-5" />}
                  title="暂无时段归档报告"
                  description="等待已启用的时段自动结束归档，或在上方选择日期与时段点击「立即生成报告」。"
                />
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full min-w-[1040px] border-collapse text-left text-xs">
                  <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                    <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                      <th className="px-4 py-2">日期 / 时段</th>
                      <th className="px-3 py-2">观测视角</th>
                      <th className="px-3 py-2">采样 / 可用率</th>
                      <th className="px-3 py-2">平均 / P95 延迟</th>
                      <th className="px-3 py-2">相对基线</th>
                      <th className="px-3 py-2">相对昨日</th>
                      <th className="px-3 py-2">综合评分</th>
                      <th className="px-3 py-2">来源 / 推送</th>
                      <th className="px-4 py-2 text-right">操作</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                    {archives.map((r) => {
                      const triggerMeta = getTriggerMeta(r.triggerSource)
                      const notifyMeta = getNotifyStatusMeta(r.notifyStatus)
                      const gradeMeta = getStabilityGradeMeta(r.stabilityGrade)

                      return (
                        <tr
                          key={r.id}
                          className="transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]"
                        >
                          <td className="px-4 py-2.5">
                            <div className="flex items-center gap-1.5">
                              <span className="num-tabular font-mono-code font-semibold text-zinc-900 dark:text-zinc-100">
                                {r.reportDate}
                              </span>
                              {r.isWeekend && (
                                <Badge tone="neutral" size="xs">
                                  周末
                                </Badge>
                              )}
                            </div>
                            <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                              <span className="font-medium text-zinc-700 dark:text-zinc-300">
                                {r.windowName}
                              </span>
                              <span className="num-tabular font-mono-code text-[10.5px] text-zinc-400">
                                {r.startTime}-{r.endTime}
                              </span>
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="font-medium text-zinc-800 dark:text-zinc-200">
                              {r.probeNodeName ||
                                (r.probeNodeId === 'all'
                                  ? '全部汇聚视图'
                                  : r.probeNodeId)}
                            </div>
                            <div className="num-tabular mt-0.5 text-[10.5px] text-zinc-400">
                              {r.serverCount} 台服务器
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="num-tabular font-mono-code font-medium text-zinc-800 dark:text-zinc-200">
                              {r.totalSamples.toLocaleString()}
                            </div>
                            <div className="num-tabular mt-0.5 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                              可用 {r.overallUptimePct.toFixed(1)}% ·{' '}
                              <span className={getLossColorClass(r.overallAvgLossPct)}>
                                丢包 {r.overallAvgLossPct.toFixed(2)}%
                              </span>
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <div
                              className={cn(
                                'num-tabular font-mono-code font-semibold',
                                getLatencyColorClass(r.overallAvgLatencyMs),
                              )}
                            >
                              {formatMs(r.overallAvgLatencyMs, 1)}
                            </div>
                            <div className="num-tabular mt-0.5 font-mono-code text-[10.5px] text-zinc-400">
                              P95 {formatMs(r.overallP95LatencyMs, 1)}
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            {r.vsBaseline?.available ? (
                              <Badge
                                tone={getDeltaTone(r.vsBaseline.severity)}
                                size="xs"
                                className="num-tabular font-mono-code"
                                title={
                                  r.vsBaseline.referenceLabel
                                    ? `参照：${r.vsBaseline.referenceLabel}`
                                    : undefined
                                }
                              >
                                {formatDeltaCompact(r.vsBaseline)}
                              </Badge>
                            ) : (
                              <span className="text-zinc-400">—</span>
                            )}
                          </td>
                          <td className="px-3 py-2.5">
                            {r.vsYesterday?.available ? (
                              <Badge
                                tone={getDeltaTone(r.vsYesterday.severity)}
                                size="xs"
                                className="num-tabular font-mono-code"
                                title={
                                  r.vsYesterday.referenceLabel
                                    ? `参照：${r.vsYesterday.referenceLabel}`
                                    : undefined
                                }
                              >
                                {formatDeltaCompact(r.vsYesterday)}
                              </Badge>
                            ) : (
                              <span className="text-zinc-400">—</span>
                            )}
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="flex items-center gap-1.5">
                              <span
                                className={cn(
                                  'num-tabular font-mono-code font-semibold',
                                  getScoreColorClass(r.stabilityScore),
                                )}
                              >
                                {formatScore(r.stabilityScore)}
                              </span>
                              <Badge tone={gradeMeta.badgeTone} size="xs">
                                {gradeMeta.short}
                              </Badge>
                            </div>
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="flex flex-wrap items-center gap-1">
                              <Badge tone={triggerMeta.tone} size="xs">
                                {triggerMeta.label}
                              </Badge>
                              <Badge
                                tone={notifyMeta.tone}
                                dot={notifyMeta.dot}
                                size="xs"
                                title={
                                  r.notifyStatus === 'failed'
                                    ? r.notifyError || '通知发送失败'
                                    : undefined
                                }
                              >
                                {notifyMeta.label}
                              </Badge>
                            </div>
                          </td>
                          <td className="px-4 py-2.5">
                            <div className="flex items-center justify-end gap-1">
                              <Button
                                variant="secondary"
                                size="xs"
                                loading={pushingId === r.id}
                                onClick={() => openPushModal(r)}
                              >
                                {pushingId !== r.id && <Send className="h-3 w-3" />}
                                <span>发送推送</span>
                              </Button>
                              <Button
                                variant="ghost"
                                size="xs"
                                loading={exportingId === r.id}
                                onClick={() => void handleExportMarkdown(r)}
                              >
                                {exportingId !== r.id && (
                                  <Download className="h-3.5 w-3.5" />
                                )}
                                <span>导出 MD</span>
                              </Button>
                              <Button
                                variant="ghost"
                                size="xs"
                                onClick={() => void handleDeleteArchive(r)}
                                className="text-rose-600 hover:bg-rose-500/10 dark:text-rose-400"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </Button>
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </SurfaceCard>
        </div>
      )}

      {/* Create / Edit Time Window Modal */}
      <ModalDialog
        open={modalOpen}
        title={editingWindowId ? '编辑时段规则' : '新增时段规则'}
        subtitle="配置统计起止时间、基线标记、归档视角范围与自动推送渠道"
        onClose={() => setModalOpen(false)}
        maxWidthClass="max-w-2xl"
        footer={
          <>
            <Button variant="secondary" size="sm" onClick={() => setModalOpen(false)}>
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={savingWindow}
              onClick={() => void handleSaveWindow()}
            >
              保存时段规则
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <FieldInput
              label="时段名称"
              value={draft.name}
              onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              placeholder="如：晚高峰"
              containerClassName="sm:col-span-2"
            />
            <NumberField
              label="排序权重"
              value={draft.sortOrder}
              min={0}
              max={999}
              onChange={(v) => setDraft({ ...draft, sortOrder: v })}
              hint="数值越小越靠前"
            />
          </div>

          <div className="space-y-2 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/65 p-3.5 dark:border-white/[0.07] dark:bg-[#18181C]/70">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <FieldInput
                label="起始时间 (00:00 - 23:59)"
                mono
                maxLength={5}
                value={draft.startTime}
                onChange={(e) => setDraft({ ...draft, startTime: e.target.value })}
                placeholder="19:00"
              />
              <FieldInput
                label="结束时间 (00:01 - 24:00)"
                mono
                maxLength={5}
                value={draft.endTime}
                onChange={(e) => setDraft({ ...draft, endTime: e.target.value })}
                placeholder="24:00"
              />
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5 text-[11px]">
              <span className="text-zinc-500 dark:text-zinc-400">
                支持 24 小时制 HH:MM；若结束时间早于起始时间（例如 23:00 → 02:00），系统自动按跨午夜时段统计至次日。
              </span>
              {draftTimePreview.valid && draftTimePreview.durationMin !== undefined ? (
                <div className="flex items-center gap-1.5">
                  {draftTimePreview.crossMidnight && (
                    <Badge tone="amber" size="xs">
                      跨午夜时段
                    </Badge>
                  )}
                  <Badge tone="neutral" size="xs" className="num-tabular">
                    时长 {formatDurationZh(draftTimePreview.durationMin)}
                  </Badge>
                </div>
              ) : (
                <span className="font-medium text-rose-600 dark:text-rose-400">
                  {draftTimePreview.error}
                </span>
              )}
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/65 p-3.5 sm:grid-cols-3 dark:border-white/[0.07] dark:bg-[#18181C]/70">
            <ToggleSwitch
              label="设为基线时段"
              description="作为涨幅参照基准"
              checked={draft.isBaseline}
              onChange={(v) => setDraft({ ...draft, isBaseline: v })}
            />
            <ToggleSwitch
              label="启用该时段"
              description="参与分析与调度"
              checked={draft.enabled}
              onChange={(v) => setDraft({ ...draft, enabled: v })}
            />
            <ToggleSwitch
              label="自动归档"
              description="结束后落盘报告"
              checked={draft.autoArchive}
              onChange={(v) => setDraft({ ...draft, autoArchive: v })}
            />
          </div>

          {/* Probe Scope */}
          <div className="space-y-2">
            <label className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
              归档视角范围
            </label>
            <SegmentedControl<WindowProbeScope>
              size="sm"
              fullWidth
              value={draft.probeScope}
              onChange={(scope) => setDraft({ ...draft, probeScope: scope })}
              options={[
                { value: 'all_aggregate', label: '仅全部汇聚视图' },
                { value: 'all_and_each', label: '汇聚 + 每个探针' },
                { value: 'custom', label: '汇聚 + 指定探针' },
              ]}
            />
            {draft.probeScope === 'custom' && (
              <div className="pt-1">
                {proberNodes.length === 0 ? (
                  <p className="text-[11.5px] text-zinc-400">
                    当前暂无可用探测节点，请先在「探针与 Agent」中添加探针或启用中心节点探测。
                  </p>
                ) : (
                  <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                    {proberNodes.map((node) => {
                      const checked = draft.probeNodeIds.includes(node.id)
                      return (
                        <div
                          key={node.id}
                          onClick={() => toggleDraftProbe(node.id)}
                          className="flex cursor-pointer items-center justify-between gap-2 rounded-lg border border-zinc-200/80 px-2.5 py-1.5 text-[12px] transition hover:bg-zinc-50 dark:border-white/[0.08] dark:hover:bg-white/[0.04]"
                        >
                          <div className="flex min-w-0 items-center gap-2">
                            <CheckBox
                              checked={checked}
                              onToggle={() => toggleDraftProbe(node.id)}
                            />
                            <span className="truncate font-medium text-zinc-800 dark:text-zinc-200">
                              {node.name}
                            </span>
                          </div>
                          <Badge
                            tone={node.status === 'online' ? 'emerald' : 'neutral'}
                            dot
                            size="xs"
                          >
                            {node.regionName || (node.status === 'online' ? '在线' : '离线')}
                          </Badge>
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Auto Notify & Channel Selection */}
          <div className="space-y-2.5 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/65 p-3.5 dark:border-white/[0.07] dark:bg-[#18181C]/70">
            <ToggleSwitch
              label="自动归档后推送通知"
              description="仅在自动调度生成新归档时推送，重启补录历史时段不会触发重复告警风暴"
              checked={draft.autoNotify}
              onChange={(v) => setDraft({ ...draft, autoNotify: v })}
            />

            <div className="space-y-1.5 border-t border-zinc-200/75 pt-2.5 dark:border-white/[0.06]">
              <span className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
                绑定通知渠道
              </span>
              {channels.length === 0 ? (
                <p className="text-[11.5px] text-zinc-500 dark:text-zinc-400">
                  尚未配置任何通知渠道，请先前往「告警中心 → 通知渠道」创建 Telegram、飞书、钉钉、企业微信、SMTP 或 Webhook 渠道。
                </p>
              ) : (
                <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                  {channels.map((ch) => {
                    const checked = draft.channelIds.includes(ch.id)
                    return (
                      <div
                        key={ch.id}
                        onClick={() => toggleDraftChannel(ch.id)}
                        className="flex cursor-pointer items-center justify-between gap-2 rounded-lg border border-zinc-200/80 bg-white px-2.5 py-1.5 text-[12px] transition hover:border-zinc-300 dark:border-white/[0.08] dark:bg-[#111114] dark:hover:border-white/[0.16]"
                      >
                        <div className="flex min-w-0 items-center gap-2">
                          <CheckBox
                            checked={checked}
                            onToggle={() => toggleDraftChannel(ch.id)}
                          />
                          <span className="truncate font-medium text-zinc-800 dark:text-zinc-200">
                            {ch.name}
                          </span>
                        </div>
                        <div className="flex shrink-0 items-center gap-1">
                          <Badge tone="accent" size="xs">
                            {getChannelTypeLabel(ch.channelType)}
                          </Badge>
                          {!ch.enabled && (
                            <Badge tone="neutral" size="xs">
                              停用
                            </Badge>
                          )}
                        </div>
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          </div>
        </div>
      </ModalDialog>

      {/* Push Notification Channel Selection Modal */}
      <ModalDialog
        open={pushModalReport !== null}
        title="推送时段归档报告"
        subtitle={
          pushModalReport
            ? `${pushModalReport.reportDate} · ${pushModalReport.windowName} (${pushModalReport.startTime} - ${pushModalReport.endTime})`
            : undefined
        }
        onClose={() => setPushModalReport(null)}
        maxWidthClass="max-w-lg"
        footer={
          <>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setPushModalReport(null)}
            >
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={pushModalReport !== null && pushingId === pushModalReport.id}
              onClick={() => void handleConfirmPush()}
            >
              <Send className="h-3.5 w-3.5" />
              <span>立即发送推送</span>
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          <p className="text-[12px] leading-relaxed text-zinc-500 dark:text-zinc-400">
            选择要接收本次归档汇总摘要的通知渠道（仅向启用状态的渠道投递）：
          </p>
          <div className="grid grid-cols-1 gap-1.5">
            {channels.map((ch) => {
              const checked = pushChannelIds.includes(ch.id)
              return (
                <div
                  key={ch.id}
                  onClick={() =>
                    setPushChannelIds((prev) =>
                      prev.includes(ch.id)
                        ? prev.filter((id) => id !== ch.id)
                        : [...prev, ch.id],
                    )
                  }
                  className="flex cursor-pointer items-center justify-between gap-2 rounded-lg border border-zinc-200/80 px-3 py-2 text-[12px] transition hover:bg-zinc-50 dark:border-white/[0.08] dark:hover:bg-white/[0.04]"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <CheckBox
                      checked={checked}
                      onToggle={() =>
                        setPushChannelIds((prev) =>
                          prev.includes(ch.id)
                            ? prev.filter((id) => id !== ch.id)
                            : [...prev, ch.id],
                        )
                      }
                    />
                    <span className="truncate font-medium text-zinc-800 dark:text-zinc-200">
                      {ch.name}
                    </span>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <Badge tone="accent" size="xs">
                      {getChannelTypeLabel(ch.channelType)}
                    </Badge>
                    <Badge
                      tone={ch.enabled ? 'emerald' : 'neutral'}
                      dot
                      size="xs"
                    >
                      {ch.enabled ? '启用' : '停用'}
                    </Badge>
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      </ModalDialog>
    </div>
  )
}
