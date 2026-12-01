import { useCallback, useEffect, useRef, useState } from 'react'
import {
  AlertTriangle,
  Archive,
  CheckCircle2,
  Download,
  FileArchive,
  HardDrive,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Trash2,
  Upload,
} from 'lucide-react'
import { api, isDemoMode } from '../../api/client'
import {
  Badge,
  Button,
  EmptyState,
  FieldInput,
  ModalDialog,
  SectionHeader,
  SegmentedControl,
  SettingRow,
  SurfaceCard,
  ToggleSwitch,
  cn,
} from '../../components/ui'
import type {
  BackupCounts,
  BackupInspectResult,
  BackupRecord,
  BackupRestoreResponse,
  BackupScope,
  RestoreMode,
} from '../../types/api'
import { extractErrorMessage, formatBytes, formatDateTime } from '../../utils/format'

interface BackupRestoreSectionProps {
  onRestored: (res: BackupRestoreResponse) => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

const RESTORE_MODE_OPTIONS: Array<{
  value: RestoreMode
  label: string
  description: string
}> = [
  {
    value: 'full',
    label: '完整恢复（配置 + 历史数据）',
    description:
      '用备份中的系统配置、服务器、探针节点、告警与历史监控数据完整替换当前数据库（若备份为仅配置快照，历史表将同步置空）',
  },
  {
    value: 'config_only',
    label: '仅恢复配置（尽量保留现存历史）',
    description:
      '恢复系统设置、服务器、探针节点、告警规则/渠道与时段配置，保留匹配服务器与节点的现有历史采样和报告',
  },
]

function summarizeCounts(counts: BackupCounts): string {
  const historyTotal =
    counts.rawSamples +
    counts.rollup5m +
    counts.rollup1h +
    counts.traceSnapshots +
    counts.hostMetrics +
    counts.alertEvents +
    counts.windowReports
  const parts = [
    `${counts.servers} 服务器`,
    `${counts.nodes} 节点`,
    `${counts.alertRules} 告警规则`,
  ]
  if (historyTotal > 0) {
    parts.push(`${counts.rawSamples.toLocaleString()} 采样`)
    if (counts.traceSnapshots > 0) {
      parts.push(`${counts.traceSnapshots.toLocaleString()} 路由`)
    }
    if (counts.windowReports > 0) {
      parts.push(`${counts.windowReports} 归档`)
    }
  } else {
    parts.push('仅配置数据')
  }
  return parts.join(' · ')
}

function triggerBrowserDownload(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.rel = 'noopener'
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
}

export function BackupRestoreSection({
  onRestored,
  onNotify,
}: BackupRestoreSectionProps) {
  const [backups, setBackups] = useState<BackupRecord[]>([])
  const [totalSizeBytes, setTotalSizeBytes] = useState(0)
  const [backupDir, setBackupDir] = useState('')
  const [loadingList, setLoadingList] = useState(true)

  // Local snapshot creation state
  const [createScope, setCreateScope] = useState<BackupScope>('full')
  const [createNote, setCreateNote] = useState('')
  const [creating, setCreating] = useState(false)

  // Restore modal state (handles both local snapshot & uploaded file)
  const [restoreModalOpen, setRestoreModalOpen] = useState(false)
  const [restoreSource, setRestoreSource] = useState<'local' | 'upload'>('upload')
  const [selectedSnapshot, setSelectedSnapshot] = useState<BackupRecord | null>(null)
  const [uploadFile, setUploadFile] = useState<File | null>(null)
  const [inspecting, setInspecting] = useState(false)
  const [inspectResult, setInspectResult] = useState<BackupInspectResult | null>(null)
  const [inspectError, setInspectError] = useState('')
  const [restoreMode, setRestoreMode] = useState<RestoreMode>('full')
  const [preserveAdminAuth, setPreserveAdminAuth] = useState(true)
  const [createSafetyBackup, setCreateSafetyBackup] = useState(true)
  const [restoring, setRestoring] = useState(false)

  // Delete confirmation state
  const [deleteTarget, setDeleteTarget] = useState<BackupRecord | null>(null)
  const [deleting, setDeleting] = useState(false)

  const fileInputRef = useRef<HTMLInputElement | null>(null)

  const loadBackups = useCallback(
    async (silent = false) => {
      if (!silent) setLoadingList(true)
      try {
        const res = await api.listBackups()
        setBackups(res.backups ?? [])
        setTotalSizeBytes(res.totalSizeBytes ?? 0)
        setBackupDir(res.backupDir ?? '')
      } catch (err) {
        onNotify('error', '加载本地备份列表失败', extractErrorMessage(err))
      } finally {
        if (!silent) setLoadingList(false)
      }
    },
    [onNotify],
  )

  useEffect(() => {
    void loadBackups()
  }, [loadBackups])

  const handleCreateSnapshot = async () => {
    setCreating(true)
    try {
      const res = await api.createBackup(createScope, createNote.trim())
      setCreateNote('')
      onNotify(
        'success',
        createScope === 'config' ? '已创建配置快照' : '已创建完整数据快照',
        `${res.backup.filename}（${formatBytes(res.backup.sizeBytes)}）`,
      )
      await loadBackups(true)
    } catch (err) {
      onNotify('error', '创建本地备份快照失败', extractErrorMessage(err))
    } finally {
      setCreating(false)
    }
  }

  const handleExportDownload = (scope: BackupScope) => {
    if (isDemoMode()) {
      onNotify(
        'info',
        '演示模式不支持真实文件流导出',
        '请连接实际运行的 OwnCore.Ping 服务后导出 .db.gz 备份文件',
      )
      return
    }
    triggerBrowserDownload(api.getBackupExportUrl(scope))
    onNotify(
      'success',
      scope === 'config' ? '已开始导出配置备份' : '已开始导出完整数据备份',
      '系统正在后台执行一致性快照并压缩为 .db.gz 下载',
    )
  }

  const handleDownloadSnapshot = (rec: BackupRecord) => {
    if (isDemoMode()) {
      onNotify('info', '演示模式不支持文件下载', rec.filename)
      return
    }
    triggerBrowserDownload(api.getBackupDownloadUrl(rec.id))
  }

  const openUploadRestoreModal = () => {
    setRestoreSource('upload')
    setSelectedSnapshot(null)
    setUploadFile(null)
    setInspectResult(null)
    setInspectError('')
    setRestoreMode('full')
    setPreserveAdminAuth(true)
    setCreateSafetyBackup(true)
    setRestoreModalOpen(true)
  }

  const openLocalRestoreModal = (rec: BackupRecord) => {
    setRestoreSource('local')
    setSelectedSnapshot(rec)
    setUploadFile(null)
    setInspectResult(null)
    setInspectError('')
    setRestoreMode(rec.scope === 'config' ? 'config_only' : 'full')
    setPreserveAdminAuth(true)
    setCreateSafetyBackup(true)
    setRestoreModalOpen(true)
  }

  const handleFileSelected = async (file?: File) => {
    if (!file) return
    setUploadFile(file)
    setInspectResult(null)
    setInspectError('')
    setInspecting(true)
    try {
      const res = await api.inspectBackupFile(file)
      setInspectResult(res)
      if (res.scope === 'config') {
        setRestoreMode('config_only')
      } else {
        setRestoreMode('full')
      }
    } catch (err) {
      setInspectError(extractErrorMessage(err))
    } finally {
      setInspecting(false)
    }
  }

  const handleConfirmRestore = async () => {
    setRestoring(true)
    try {
      let res: BackupRestoreResponse
      const opts = {
        mode: restoreMode,
        preserveAdminAuth,
        createSafetyBackup,
      }
      if (restoreSource === 'local') {
        if (!selectedSnapshot) return
        res = await api.restoreFromLocalBackup(selectedSnapshot.id, opts)
      } else {
        if (!uploadFile || !inspectResult?.valid) return
        res = await api.restoreFromUploadedFile(uploadFile, opts)
      }

      setRestoreModalOpen(false)
      onRestored(res)
      await loadBackups(true)

      const summaryDetail = [
        `服务器 ${res.summary.servers} 台`,
        `节点 ${res.summary.nodes} 个`,
        `告警规则 ${res.summary.alertRules} 条`,
        `采样 ${res.summary.rawSamples.toLocaleString()} 条`,
        res.safetyBackup ? `已生成保护快照 ${res.safetyBackup.filename}` : '',
      ]
        .filter(Boolean)
        .join(' · ')

      onNotify(
        'success',
        res.reloginRequired ? '数据已恢复，请重新登录' : '数据恢复成功并已热同步',
        summaryDetail,
      )
    } catch (err) {
      onNotify('error', '恢复数据失败', extractErrorMessage(err))
    } finally {
      setRestoring(false)
    }
  }

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await api.deleteBackup(deleteTarget.id)
      onNotify('success', '已删除本地备份快照', deleteTarget.filename)
      setDeleteTarget(null)
      await loadBackups(true)
    } catch (err) {
      onNotify('error', '删除备份快照失败', extractErrorMessage(err))
    } finally {
      setDeleting(false)
    }
  }

  const activePreviewCounts: BackupCounts | null =
    restoreSource === 'local'
      ? selectedSnapshot?.counts ?? null
      : inspectResult?.counts ?? null

  const canConfirmRestore =
    !restoring &&
    !inspecting &&
    (restoreSource === 'local'
      ? Boolean(selectedSnapshot)
      : Boolean(uploadFile && inspectResult?.valid))

  return (
    <>
      <SurfaceCard padding="md" className="space-y-4">
        <SectionHeader
          icon={<Archive className="h-3.5 w-3.5" />}
          title="数据备份与恢复"
          subtitle="支持全量与仅配置两种格式一键导出、主控本地快照归档，以及校验后无停机原子热恢复"
          right={
            <div className="flex flex-wrap items-center gap-1.5">
              <Button
                variant="secondary"
                size="xs"
                onClick={() => handleExportDownload('full')}
              >
                <Download className="h-3 w-3" strokeWidth={1.75} />
                <span>导出完整备份</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                onClick={() => handleExportDownload('config')}
              >
                <Download className="h-3 w-3" strokeWidth={1.75} />
                <span>仅导出配置</span>
              </Button>
              <Button
                variant="primary"
                size="xs"
                onClick={openUploadRestoreModal}
              >
                <Upload className="h-3 w-3" strokeWidth={1.75} />
                <span>上传文件恢复</span>
              </Button>
            </div>
          }
        />

        {/* Quick Create Local Snapshot Bar */}
        <div className="flex flex-col gap-2.5 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/65 p-3 lg:flex-row lg:items-center dark:border-white/[0.06] dark:bg-[#18181C]/70">
          <div className="flex shrink-0 items-center gap-2">
            <span className="text-[11.5px] font-medium text-zinc-600 dark:text-zinc-300">
              快照范围
            </span>
            <SegmentedControl<BackupScope>
              size="xs"
              value={createScope}
              onChange={setCreateScope}
              options={[
                { value: 'full', label: '完整数据' },
                { value: 'config', label: '仅配置' },
              ]}
            />
          </div>

          <div className="min-w-0 flex-1">
            <FieldInput
              inputSize="sm"
              value={createNote}
              onChange={(e) => setCreateNote(e.target.value)}
              placeholder="可选备注，例如：升级前备份、调整告警规则前归档..."
              maxLength={120}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !creating) {
                  e.preventDefault()
                  void handleCreateSnapshot()
                }
              }}
            />
          </div>

          <div className="flex shrink-0 items-center gap-2">
            <Button
              variant="secondary"
              size="sm"
              loading={creating}
              onClick={() => void handleCreateSnapshot()}
            >
              {!creating && <HardDrive className="h-3.5 w-3.5" strokeWidth={1.75} />}
              <span>创建本地快照</span>
            </Button>
            <Button
              variant="ghost"
              size="sm"
              title="刷新本地备份列表"
              onClick={() => void loadBackups()}
            >
              <RefreshCw
                className={cn('h-3.5 w-3.5', loadingList && 'animate-spin')}
                strokeWidth={1.75}
              />
            </Button>
          </div>
        </div>

        {/* Local Snapshots List */}
        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2 text-[11.5px] text-zinc-500 dark:text-zinc-400">
            <div className="flex items-center gap-2">
              <span className="font-medium text-zinc-700 dark:text-zinc-300">
                服务器本地快照
              </span>
              <Badge tone="neutral" size="xs">
                {backups.length} 份
              </Badge>
              {totalSizeBytes > 0 && (
                <span className="num-tabular font-mono-code text-[11px] text-zinc-400 dark:text-zinc-500">
                  共占用 {formatBytes(totalSizeBytes)}
                </span>
              )}
            </div>
            {backupDir && (
              <span
                title={backupDir}
                className="max-w-[340px] truncate font-mono-code text-[10.5px] text-zinc-400 dark:text-zinc-500"
              >
                {backupDir}
              </span>
            )}
          </div>

          {loadingList ? (
            <div className="rounded-xl border border-zinc-200/80 px-4 py-6 text-center text-xs text-zinc-400 dark:border-white/[0.06] dark:text-zinc-500">
              正在读取服务器本地备份快照...
            </div>
          ) : backups.length === 0 ? (
            <EmptyState
              icon={<FileArchive className="h-4 w-4" strokeWidth={1.65} />}
              title="暂无服务器本地备份快照"
              description="可点击上方「创建本地快照」保存在主控磁盘，或直接使用「导出完整备份 / 仅导出配置」下载 .db.gz 文件到本地电脑。"
              className="py-6"
            />
          ) : (
            <div className="divide-y divide-zinc-200/75 overflow-hidden rounded-xl border border-zinc-200/85 bg-white dark:divide-white/[0.06] dark:border-white/[0.08] dark:bg-[#141418]">
              {backups.map((rec) => {
                const isConfig = rec.scope === 'config'
                return (
                  <div
                    key={rec.id}
                    className="flex flex-col gap-2.5 px-3.5 py-2.5 transition-colors hover:bg-zinc-50/80 sm:flex-row sm:items-center sm:justify-between dark:hover:bg-white/[0.025]"
                  >
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="truncate font-mono-code text-[12px] font-medium text-zinc-900 dark:text-zinc-100">
                          {rec.filename}
                        </span>
                        <Badge tone={isConfig ? 'accent' : 'emerald'} size="xs">
                          {isConfig ? '仅配置' : '完整备份'}
                        </Badge>
                        {rec.auto && (
                          <Badge tone="amber" size="xs">
                            恢复前保护
                          </Badge>
                        )}
                        {rec.appVersion && (
                          <Badge tone="neutral" size="xs">
                            v{rec.appVersion.replace(/^v/, '')}
                          </Badge>
                        )}
                      </div>
                      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                        {rec.note && (
                          <span className="font-medium text-zinc-700 dark:text-zinc-300">
                            {rec.note}
                          </span>
                        )}
                        <span className="num-tabular">{summarizeCounts(rec.counts)}</span>
                      </div>
                      <div className="num-tabular flex flex-wrap items-center gap-x-3 gap-y-0.5 font-mono-code text-[10.5px] text-zinc-400 dark:text-zinc-500">
                        <span>{formatDateTime(rec.createdAt)}</span>
                        <span>体积 {formatBytes(rec.sizeBytes)}</span>
                        {rec.uncompressedBytes ? (
                          <span>原始 {formatBytes(rec.uncompressedBytes)}</span>
                        ) : null}
                      </div>
                    </div>

                    <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                      <Button
                        variant="secondary"
                        size="xs"
                        onClick={() => handleDownloadSnapshot(rec)}
                      >
                        <Download className="h-3 w-3" strokeWidth={1.75} />
                        <span>下载</span>
                      </Button>
                      <Button
                        variant="secondary"
                        size="xs"
                        onClick={() => openLocalRestoreModal(rec)}
                      >
                        <RotateCcw className="h-3 w-3" strokeWidth={1.75} />
                        <span>恢复</span>
                      </Button>
                      <Button
                        variant="ghost"
                        size="xs"
                        title="删除此备份快照"
                        onClick={() => setDeleteTarget(rec)}
                      >
                        <Trash2
                          className="h-3.5 w-3.5 text-zinc-400 hover:text-rose-500"
                          strokeWidth={1.75}
                        />
                      </Button>
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </SurfaceCard>

      {/* Restore Modal (Upload File or Local Snapshot) */}
      <ModalDialog
        open={restoreModalOpen}
        title={restoreSource === 'local' ? '从本地快照恢复数据' : '上传备份文件恢复数据'}
        subtitle="系统将在事务内完成完整性校验与热恢复，恢复后自动同步全部在线探针与前端大屏"
        maxWidthClass="max-w-xl"
        onClose={() => {
          if (!restoring) setRestoreModalOpen(false)
        }}
        footer={
          <>
            <Button
              variant="secondary"
              size="sm"
              disabled={restoring}
              onClick={() => setRestoreModalOpen(false)}
            >
              取消
            </Button>
            <Button
              variant="danger"
              size="sm"
              loading={restoring}
              disabled={!canConfirmRestore}
              onClick={() => void handleConfirmRestore()}
            >
              {!restoring && <RotateCcw className="h-3.5 w-3.5" strokeWidth={1.75} />}
              <span>确认执行恢复</span>
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          {restoreSource === 'upload' ? (
            <div className="space-y-2.5">
              <input
                ref={fileInputRef}
                type="file"
                accept=".gz,.db,.sqlite,.sqlite3"
                className="hidden"
                onChange={(e) => {
                  void handleFileSelected(e.target.files?.[0])
                  e.target.value = ''
                }}
              />
              <button
                type="button"
                disabled={inspecting || restoring}
                onClick={() => fileInputRef.current?.click()}
                className="flex w-full cursor-pointer flex-col items-center justify-center gap-1.5 rounded-xl border border-dashed border-zinc-300 bg-zinc-50/70 px-4 py-4 text-center transition hover:border-blue-500/50 hover:bg-blue-500/[0.04] disabled:cursor-not-allowed disabled:opacity-60 dark:border-white/[0.14] dark:bg-[#18181C]/70 dark:hover:border-blue-400/45 dark:hover:bg-blue-500/[0.08]"
              >
                <Upload className="h-4 w-4 text-blue-500" strokeWidth={1.75} />
                <div className="text-[12.5px] font-medium text-zinc-900 dark:text-zinc-100">
                  {uploadFile
                    ? `已选择：${uploadFile.name}（${formatBytes(uploadFile.size)}）`
                    : '点击选择 OwnCore.Ping 备份文件（支持 .db.gz 或 .db / .sqlite）'}
                </div>
                <div className="text-[11px] text-zinc-500 dark:text-zinc-400">
                  {inspecting
                    ? '正在执行 SQLite 完整性与数据结构校验...'
                    : '选择文件后将先进行只读校验并预览备份内容，确认无误再执行恢复'}
                </div>
              </button>

              {inspectError && (
                <div className="flex items-start gap-2 rounded-xl border border-rose-500/30 bg-rose-500/10 px-3 py-2.5 text-[11.5px] text-rose-700 dark:border-rose-400/25 dark:bg-rose-500/12 dark:text-rose-300">
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                  <span>校验失败：{inspectError}</span>
                </div>
              )}

              {inspectResult?.valid && (
                <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/[0.07] p-3 dark:border-emerald-400/25 dark:bg-emerald-500/[0.1]">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5 text-[12px] font-semibold text-emerald-700 dark:text-emerald-300">
                      <CheckCircle2 className="h-3.5 w-3.5" strokeWidth={2} />
                      <span>备份完整性校验通过</span>
                    </div>
                    <div className="num-tabular flex flex-wrap items-center gap-1.5 font-mono-code text-[10.5px] text-emerald-700/85 dark:text-emerald-300/85">
                      <span>{inspectResult.format}</span>
                      <span>·</span>
                      <span>Schema v{inspectResult.schemaVersion}</span>
                      {inspectResult.appVersion && (
                        <>
                          <span>·</span>
                          <span>v{inspectResult.appVersion.replace(/^v/, '')}</span>
                        </>
                      )}
                    </div>
                  </div>
                  <div className="mt-1.5 text-[11px] text-zinc-600 dark:text-zinc-300">
                    站点名称：{inspectResult.siteName || 'OwnCore.Ping'}
                    {inspectResult.note ? ` · 备注：${inspectResult.note}` : ''}
                    {inspectResult.createdAt
                      ? ` · 生成于 ${formatDateTime(inspectResult.createdAt)}`
                      : ''}
                  </div>
                </div>
              )}
            </div>
          ) : (
            selectedSnapshot && (
              <div className="rounded-xl border border-zinc-200/85 bg-[#F4F4F6]/70 p-3 dark:border-white/[0.08] dark:bg-[#18181C]/80">
                <div className="flex flex-wrap items-center gap-2">
                  <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-500" strokeWidth={1.75} />
                  <span className="truncate font-mono-code text-[12px] font-semibold text-zinc-900 dark:text-zinc-100">
                    {selectedSnapshot.filename}
                  </span>
                  <Badge
                    tone={selectedSnapshot.scope === 'config' ? 'accent' : 'emerald'}
                    size="xs"
                  >
                    {selectedSnapshot.scope === 'config' ? '仅配置' : '完整备份'}
                  </Badge>
                </div>
                <div className="num-tabular mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                  {selectedSnapshot.note && <span>备注：{selectedSnapshot.note}</span>}
                  <span>生成时间：{formatDateTime(selectedSnapshot.createdAt)}</span>
                  <span>体积：{formatBytes(selectedSnapshot.sizeBytes)}</span>
                </div>
              </div>
            )
          )}

          {/* Counts Preview Grid */}
          {activePreviewCounts && (
            <div className="num-tabular grid grid-cols-3 gap-2 sm:grid-cols-6">
              {[
                { label: '服务器', val: activePreviewCounts.servers },
                { label: '探针/主机', val: activePreviewCounts.nodes },
                { label: '告警规则', val: activePreviewCounts.alertRules },
                { label: '时段规则', val: activePreviewCounts.reportWindows },
                { label: '探测样本', val: activePreviewCounts.rawSamples },
                { label: '路由快照', val: activePreviewCounts.traceSnapshots },
              ].map((item) => (
                <div
                  key={item.label}
                  className="rounded-lg border border-zinc-200/80 bg-white px-2 py-1.5 text-center dark:border-white/[0.07] dark:bg-[#141418]"
                >
                  <div className="text-[10px] text-zinc-400 dark:text-zinc-500">
                    {item.label}
                  </div>
                  <div className="mt-0.5 font-mono-code text-[12.5px] font-semibold text-zinc-900 dark:text-zinc-100">
                    {item.val.toLocaleString()}
                  </div>
                </div>
              ))}
            </div>
          )}

          {/* Restore Mode Radio Cards */}
          <div className="space-y-1.5" role="radiogroup" aria-label="恢复范围">
            <div className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
              恢复模式
            </div>
            <div className="grid grid-cols-1 gap-2">
              {RESTORE_MODE_OPTIONS.map((opt) => {
                const selected = restoreMode === opt.value
                return (
                  <button
                    key={opt.value}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    disabled={restoring}
                    onClick={() => setRestoreMode(opt.value)}
                    className={cn(
                      'flex w-full cursor-pointer items-start gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-all',
                      selected
                        ? 'border-blue-500/45 bg-blue-500/[0.07] ring-1 ring-blue-500/20 dark:border-blue-400/40 dark:bg-blue-500/[0.11]'
                        : 'border-zinc-200/85 bg-white hover:border-zinc-300 hover:bg-zinc-50/80 dark:border-white/[0.08] dark:bg-[#18181C] dark:hover:border-white/[0.16] dark:hover:bg-white/[0.04]',
                    )}
                  >
                    <span
                      className={cn(
                        'mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full border',
                        selected
                          ? 'border-blue-500 bg-blue-500 dark:border-blue-400 dark:bg-blue-500'
                          : 'border-zinc-300 bg-white dark:border-white/[0.2] dark:bg-transparent',
                      )}
                    >
                      {selected && <span className="h-1.5 w-1.5 rounded-full bg-white" />}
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

          {/* Safety Switches */}
          <div className="divide-y divide-zinc-200/75 rounded-xl border border-zinc-200/85 bg-[#FBFBFD] px-3 dark:divide-white/[0.06] dark:border-white/[0.08] dark:bg-[#141418]">
            <SettingRow
              label="保留当前管理员账号与登录会话"
              description="开启后不覆盖当前管理员密码与登录态，避免恢复旧库后被踢出登录"
              control={
                <ToggleSwitch
                  checked={preserveAdminAuth}
                  disabled={restoring}
                  onChange={setPreserveAdminAuth}
                />
              }
            />
            <SettingRow
              label="恢复前自动创建保护快照"
              description="覆盖当前数据前先在服务器本地备份一份完整快照，随时可一键回退"
              control={
                <ToggleSwitch
                  checked={createSafetyBackup}
                  disabled={restoring}
                  onChange={setCreateSafetyBackup}
                />
              }
            />
          </div>

          <div className="flex items-start gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-[11.5px] leading-relaxed text-amber-800 dark:border-amber-400/25 dark:bg-amber-500/10 dark:text-amber-300">
            <AlertTriangle
              className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400"
              strokeWidth={1.75}
            />
            <span>
              恢复操作将在单个数据库事务内原子替换目标数据并即时同步所有在线探针；如关闭「保留当前管理员账号」，恢复完成后需要使用备份中的管理员密码重新登录。
            </span>
          </div>
        </div>
      </ModalDialog>

      {/* Delete Snapshot Confirmation Modal */}
      <ModalDialog
        open={Boolean(deleteTarget)}
        title="删除本地备份快照"
        subtitle="确认删除此服务器本地备份文件？已下载到您本机的副本不受影响。"
        maxWidthClass="max-w-md"
        onClose={() => {
          if (!deleting) setDeleteTarget(null)
        }}
        footer={
          <>
            <Button
              variant="secondary"
              size="sm"
              disabled={deleting}
              onClick={() => setDeleteTarget(null)}
            >
              取消
            </Button>
            <Button
              variant="danger"
              size="sm"
              loading={deleting}
              onClick={() => void handleConfirmDelete()}
            >
              {!deleting && <Trash2 className="h-3.5 w-3.5" strokeWidth={1.75} />}
              <span>确认删除</span>
            </Button>
          </>
        }
      >
        {deleteTarget && (
          <div className="rounded-xl border border-zinc-200/85 bg-[#F4F4F6]/70 px-3 py-2.5 text-[12px] dark:border-white/[0.08] dark:bg-[#18181C]">
            <div className="truncate font-mono-code font-semibold text-zinc-900 dark:text-zinc-100">
              {deleteTarget.filename}
            </div>
            <div className="num-tabular mt-1 text-[11px] text-zinc-500 dark:text-zinc-400">
              {formatDateTime(deleteTarget.createdAt)} · {formatBytes(deleteTarget.sizeBytes)}
            </div>
          </div>
        )}
      </ModalDialog>
    </>
  )
}
