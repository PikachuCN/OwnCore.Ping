import { useEffect, useState } from 'react'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  Cpu,
  Edit3,
  ExternalLink,
  KeyRound,
  Plus,
  Terminal,
  Trash2,
  Unplug,
} from 'lucide-react'
import { api } from '../../api/client'
import { CountryBadge } from '../../components/CountryBadge'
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
  SegmentedControl,
  SurfaceCard,
  cn,
} from '../../components/ui'
import type {
  GeoInfo,
  MonitorNode,
  UninstallNodeResponse,
} from '../../types/api'
import {
  extractErrorMessage,
  formatBytes,
  formatRelativeTime,
  getNodeRoleLabel,
} from '../../utils/format'
import {
  findRegionPresetKey,
  getCountryNameZh,
  isCoarseChinaRegionName,
  isPrivateIPv4OrV6,
  REGION_PRESET_OPTIONS,
} from '../../utils/geoCoords'

function isPrivateOrLoopbackAddress(raw?: string): boolean {
  if (!raw) return false
  let host = raw.trim().toLowerCase()
  if (!host) return false
  if (host.includes('://')) {
    try {
      host = new URL(host).hostname.toLowerCase()
    } catch {
      // Keep raw host for fallback parsing below.
    }
  }
  if (host.startsWith('[')) {
    const end = host.indexOf(']')
    if (end > 1) host = host.slice(1, end)
  } else if (/^\d+\.\d+\.\d+\.\d+:\d+$/.test(host)) {
    host = host.split(':')[0]
  } else if (/^localhost:\d+$/.test(host)) {
    host = 'localhost'
  }
  host = host.split('%')[0]
  if (host === 'localhost' || host.endsWith('.localhost')) return true
  if (host.includes(':')) {
    if (host === '::1' || host === '::') return true
    if (/^f[cd][0-9a-f]{2}:/i.test(host) || /^fe[89ab][0-9a-f]:/i.test(host)) {
      return true
    }
    if (host.startsWith('::ffff:')) {
      return isPrivateIPv4OrV6(host.slice(7))
    }
    return false
  }
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(host)) {
    return isPrivateIPv4OrV6(host)
  }
  return false
}

function formatNodePublicGeo(geo?: GeoInfo): string {
  if (!geo || geo.isPrivate) return ''
  const country =
    geo.countryCode || geo.countryName
      ? getCountryNameZh(geo.countryCode, geo.countryName)
      : ''
  const city = (geo.city ?? '').trim()
  const parts: string[] = []
  if (country && country !== '未识别') parts.push(country)
  if (city && city !== country && city !== `中国${country}`) parts.push(city)
  return parts.join(' · ')
}

interface AdminNodesPageProps {
  onMutated: () => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type InstallTab = 'linux' | 'windows' | 'docker'
type DownloadSource = 'github' | 'local'
type UninstallCmdStyle = 'script' | 'inline'

const GITHUB_RELEASES_URL = 'https://github.com/PikachuCN/OwnCore.Ping/releases'

function formatUninstallInstallType(installType?: string): string {
  switch ((installType ?? '').toLowerCase()) {
    case 'systemd':
      return 'Linux systemd'
    case 'windows_task':
      return 'Windows 计划任务'
    case 'docker':
      return 'Docker 容器'
    case 'manual':
      return '手动运行'
    case 'unsupported':
      return '旧版 Agent'
    case 'disconnected':
      return '连接已断开'
    default:
      return installType || '未知环境'
  }
}

function normalizeReleaseTag(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed || trimmed.toLowerCase() === 'latest') return 'latest'
  return trimmed.startsWith('v') ? trimmed : `v${trimmed}`
}

export function AdminNodesPage({ onMutated, onNotify }: AdminNodesPageProps) {
  const [nodes, setNodes] = useState<MonitorNode[]>([])
  const [loading, setLoading] = useState(true)

  // Create/Edit Node Modal
  const [formOpen, setFormOpen] = useState(false)
  const [editingNode, setEditingNode] = useState<MonitorNode | null>(null)
  const [name, setName] = useState('')
  const [role, setRole] = useState<'probe' | 'agent' | 'both'>('both')
  const [presetKey, setPresetKey] = useState('AUTO')
  const [regionCode, setRegionCode] = useState('')
  const [regionName, setRegionName] = useState('')
  const [latitude, setLatitude] = useState(0)
  const [longitude, setLongitude] = useState(0)
  const [saving, setSaving] = useState(false)

  // Install Command Modal
  const [installModal, setInstallModal] = useState<{
    node: MonitorNode
    token: string
  } | null>(null)
  const [installTab, setInstallTab] = useState<InstallTab>('linux')
  const [downloadSource, setDownloadSource] = useState<DownloadSource>('github')
  const [releaseVersion, setReleaseVersion] = useState('latest')
  const [githubProxy, setGithubProxy] = useState('')
  const [centerBaseUrl, setCenterBaseUrl] = useState(() =>
    typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:8080',
  )
  const [copiedCmd, setCopiedCmd] = useState(false)

  // One-Click Uninstall Modal (supports both remote uninstall for a node & generic uninstall commands)
  const [uninstallModal, setUninstallModal] = useState<{
    node: MonitorNode | null
  } | null>(null)
  const [uninstallTab, setUninstallTab] = useState<InstallTab>('linux')
  const [uninstallCmdStyle, setUninstallCmdStyle] =
    useState<UninstallCmdStyle>('script')
  const [uninstallKeepData, setUninstallKeepData] = useState(false)
  const [uninstallDeleteNode, setUninstallDeleteNode] = useState(true)
  const [confirmRemoteUninstall, setConfirmRemoteUninstall] = useState(false)
  const [uninstalling, setUninstalling] = useState(false)
  const [uninstallResult, setUninstallResult] =
    useState<UninstallNodeResponse | null>(null)
  const [copiedUninstallCmd, setCopiedUninstallCmd] = useState(false)

  const loadNodes = async () => {
    try {
      const list = await api.listAdminNodes()
      setNodes(list)
    } catch (err) {
      onNotify('error', '加载节点列表失败', extractErrorMessage(err))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void loadNodes()
  }, [])

  const openCreate = () => {
    setEditingNode(null)
    setName('')
    setRole('both')
    setPresetKey('AUTO')
    setRegionCode('')
    setRegionName('')
    setLatitude(0)
    setLongitude(0)
    setFormOpen(true)
  }

  const openEdit = (n: MonitorNode) => {
    setEditingNode(n)
    setName(n.name)
    setRole(n.role === 'center' ? 'both' : n.role)
    const rc = n.regionCode || n.publicIpGeo?.countryCode || ''
    const rn = n.regionName || n.publicIpGeo?.city || ''
    const lat = n.latitude || n.publicIpGeo?.latitude || 0
    const lon = n.longitude || n.publicIpGeo?.longitude || 0
    setPresetKey(findRegionPresetKey(rc, rn, lat, lon))
    setRegionCode(rc)
    setRegionName(rn)
    setLatitude(lat)
    setLongitude(lon)
    setFormOpen(true)
  }

  const handleSave = async () => {
    if (!name.trim()) {
      onNotify('warning', '请填写节点名称')
      return
    }
    setSaving(true)
    try {
      if (editingNode) {
        await api.updateNode(editingNode.id, {
          ...editingNode,
          name: name.trim(),
          role: editingNode.role === 'center' ? 'center' : role,
          regionCode: regionCode.trim().toUpperCase(),
          regionName: regionName.trim(),
          latitude,
          longitude,
        })
        onNotify('success', '节点信息已更新')
        setFormOpen(false)
      } else {
        const res = await api.createNode({
          name: name.trim(),
          role,
          regionCode: regionCode.trim().toUpperCase(),
          regionName: regionName.trim(),
          latitude,
          longitude,
        })
        setFormOpen(false)
        setInstallModal({ node: res.node, token: res.token })
        setInstallTab('linux')
        onNotify('success', `节点「${res.node.name}」已创建`, '请复制下方安装命令并保存 Token')
      }
      await loadNodes()
      onMutated()
    } catch (err) {
      onNotify('error', '保存节点失败', extractErrorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  const handleRotateToken = async (node: MonitorNode) => {
    if (
      !window.confirm(
        `确定为节点「${node.name}」轮换新 Token？旧 Token 将立即失效，需在节点端更新启动命令。`,
      )
    ) {
      return
    }
    try {
      const res = await api.rotateNodeToken(node.id)
      setInstallModal({ node, token: res.token })
      setInstallTab('linux')
      onNotify('success', 'Token 已重置', '请使用新生成的部署命令重新接入')
    } catch (err) {
      onNotify('error', '重置 Token 失败', extractErrorMessage(err))
    }
  }

  const handleDelete = async (node: MonitorNode) => {
    if (
      !window.confirm(
        `确定删除节点「${node.name}」？\n仅会移除主控端记录；如需一并停止并清理被控机程序，请使用「卸载」功能。`,
      )
    ) {
      return
    }
    try {
      await api.deleteNode(node.id)
      onNotify('info', `已删除节点「${node.name}」`)
      await loadNodes()
      onMutated()
    } catch (err) {
      onNotify('error', '删除节点失败', extractErrorMessage(err))
    }
  }

  const openUninstallModal = (node: MonitorNode | null) => {
    const os = (node?.capabilities?.os ?? node?.hostMeta?.os ?? '').toLowerCase()
    setUninstallTab(os.includes('win') ? 'windows' : 'linux')
    setUninstallCmdStyle('script')
    setUninstallKeepData(false)
    setUninstallDeleteNode(true)
    setConfirmRemoteUninstall(false)
    setUninstalling(false)
    setUninstallResult(null)
    setCopiedUninstallCmd(false)
    setUninstallModal({ node })
  }

  const handleRemoteUninstall = async () => {
    const node = uninstallModal?.node
    if (!node) return
    setUninstalling(true)
    setUninstallResult(null)
    try {
      const res = await api.uninstallNode(node.id, {
        keepData: uninstallKeepData,
        deleteNode: uninstallDeleteNode,
      })
      setUninstallResult(res)
      setConfirmRemoteUninstall(false)
      if (res.accepted) {
        onNotify(
          'success',
          `已向节点「${node.name}」下发远程卸载指令`,
          res.deleted
            ? '远端服务正在自动清理，节点记录已从主控移除'
            : res.message || '远端服务正在自动停止并清理安装文件',
        )
        await loadNodes()
        onMutated()
      } else {
        if (res.installType === 'docker') {
          setUninstallTab('docker')
        }
        onNotify(
          'warning',
          '远端节点未执行自动卸载',
          res.error || '请复制下方一键卸载代码在被控机终端执行',
        )
      }
    } catch (err) {
      setConfirmRemoteUninstall(false)
      onNotify('error', '远程卸载失败', extractErrorMessage(err))
    } finally {
      setUninstalling(false)
    }
  }

  const buildUninstallCommand = (
    node: MonitorNode | null,
    tab: InstallTab,
    style: UninstallCmdStyle,
    keepData: boolean,
  ): string => {
    const cleanBase = centerBaseUrl.replace(/\/+$/, '')
    const querySuffix = keepData ? '?keep_data=1' : ''

    if (tab === 'linux') {
      if (style === 'script') {
        return `curl -fsSL "${cleanBase}/api/uninstall/agent.sh${querySuffix}" | sudo bash`
      }
      const dataStep = keepData
        ? '# 已保留本地缓冲目录 /var/lib/owncore-agent'
        : 'rm -rf /var/lib/owncore-agent'
      return `sudo bash -c '
systemctl stop owncore-agent.service 2>/dev/null || true
systemctl disable owncore-agent.service 2>/dev/null || true
rm -f /etc/systemd/system/owncore-agent.service
systemctl daemon-reload 2>/dev/null || true
systemctl reset-failed owncore-agent.service 2>/dev/null || true
pkill -x owncore-agent 2>/dev/null || true
rm -f /usr/local/bin/owncore-agent /usr/local/bin/owncore-agent.tmp /usr/local/bin/owncore-agent.sha256.tmp
${dataStep}
echo "[OwnCore.Ping] Uninstall complete."
'`
    }

    if (tab === 'windows') {
      if (style === 'script') {
        return `irm "${cleanBase}/api/uninstall/agent.ps1${querySuffix}" | iex`
      }
      const dataStep = keepData
        ? `$Dir = Join-Path $env:ProgramData "OwnCore.Ping"
Remove-Item -Force (Join-Path $Dir "owncore-agent.exe"),(Join-Path $Dir "owncore-agent.exe.tmp"),(Join-Path $Dir "owncore-agent.exe.sha256.tmp") -ErrorAction SilentlyContinue`
        : `Remove-Item -Recurse -Force (Join-Path $env:ProgramData "OwnCore.Ping") -ErrorAction SilentlyContinue`
      return `Stop-ScheduledTask -TaskName "OwnCorePingAgent" -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName "OwnCorePingAgent" -Confirm:$false -ErrorAction SilentlyContinue
Get-Process -Name "owncore-agent" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 500
${dataStep}
Write-Host "[OwnCore.Ping] Uninstall complete."`
    }

    const containerName = node
      ? `owncore-agent-${node.id.slice(0, 8)}`
      : 'owncore-agent'
    const lines = [
      '# 停止并移除探针 / Agent 容器',
      `docker rm -f ${containerName}`,
      '',
      '# 若通过 Docker Compose 部署，可在对应编排目录执行：',
      'docker compose down --remove-orphans',
    ]
    if (!keepData) {
      lines.push(
        '',
        '# 如需同时清理本地 Spool 缓冲目录与镜像（可选）：',
        '# rm -rf ./spool && docker rmi ghcr.io/pikachucn/owncore-agent:latest',
      )
    }
    return lines.join('\n')
  }

  const copyUninstallCommand = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopiedUninstallCmd(true)
      window.setTimeout(() => setCopiedUninstallCmd(false), 2000)
      onNotify('success', '卸载命令已复制到剪贴板')
    } catch (err) {
      onNotify('error', '复制失败', extractErrorMessage(err))
    }
  }

  const buildInstallCommand = (
    node: MonitorNode,
    token: string,
    tab: InstallTab,
  ): string => {
    const cleanBase = centerBaseUrl.replace(/\/+$/, '')
    const mode = node.role === 'center' ? 'both' : node.role
    const safeToken = token || '<YOUR_NODE_TOKEN>'
    const wsBase = cleanBase.replace(/^http:\/\//i, 'ws://').replace(/^https:\/\//i, 'wss://')
    const verTag = normalizeReleaseTag(releaseVersion)
    const trimmedProxy = githubProxy.trim().replace(/\/+$/, '')

    const buildScriptUrl = (endpoint: string): string => {
      const params: string[] = [
        `server=${encodeURIComponent(cleanBase)}`,
        `token=${encodeURIComponent(safeToken)}`,
        `mode=${encodeURIComponent(mode)}`,
        `source=${encodeURIComponent(downloadSource)}`,
      ]
      if (downloadSource === 'github') {
        if (verTag !== 'latest') {
          params.push(`version=${encodeURIComponent(verTag)}`)
        }
        if (trimmedProxy) {
          params.push(`gh_proxy=${encodeURIComponent(trimmedProxy)}`)
        }
      }
      return `${cleanBase}${endpoint}?${params.join('&')}`
    }

    if (tab === 'linux') {
      const url = buildScriptUrl('/api/install/agent.sh')
      return `curl -fsSL "${url}" | sudo bash`
    }
    if (tab === 'windows') {
      const url = buildScriptUrl('/api/install/agent.ps1')
      return `irm "${url}" | iex`
    }
    const dockerImage =
      downloadSource === 'github'
        ? `ghcr.io/pikachucn/owncore-agent:${verTag}`
        : 'owncore-agent:latest'
    return `services:
  owncore-agent:
    image: ${dockerImage}
    container_name: owncore-agent-${node.id.slice(0, 8)}
    restart: unless-stopped
    network_mode: host
    cap_add:
      - NET_RAW
    command:
      - --server=${wsBase}/ws/node
      - --token=${safeToken}
      - --mode=${mode}
      - --spool-dir=/data/spool
      - --spool-max-mb=32
    volumes:
      - ./spool:/data/spool`
  }

  const copyCommand = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopiedCmd(true)
      window.setTimeout(() => setCopiedCmd(false), 2000)
      onNotify('success', '部署命令已复制到剪贴板')
    } catch (err) {
      onNotify('error', '复制失败', extractErrorMessage(err))
    }
  }

  return (
    <div className="page-enter space-y-4 pb-6">
      <PageHeader
        step="03"
        title="远端探针与主机 Agent"
        description="管理分布式远端探测点（Probe）与目标主机监控节点（Agent / Both），支持一键生成 Linux / Windows / Docker 部署与卸载命令"
        actions={
          <>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => openUninstallModal(null)}
            >
              <Unplug className="h-3.5 w-3.5" />
              <span>一键卸载代码</span>
            </Button>
            <Button variant="accent" size="sm" onClick={openCreate}>
              <Plus className="h-3.5 w-3.5" />
              <span>新增探针 / Agent</span>
            </Button>
          </>
        }
      />

      <SurfaceCard padding="none" className="overflow-hidden">
        {loading ? (
          <div className="py-12 text-center text-xs text-zinc-400">加载中...</div>
        ) : nodes.length === 0 ? (
          <div className="p-6">
            <EmptyState
              icon={<Cpu className="h-5 w-5" />}
              title="暂无监控节点"
              description="新增远端探针或目标机 Agent 以扩展全球多点探测视角与主机资源遥测。"
              actions={
                <Button variant="accent" size="sm" onClick={openCreate}>
                  <Plus className="h-3.5 w-3.5" />
                  <span>新增节点</span>
                </Button>
              }
            />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[1020px] border-collapse text-left text-xs">
              <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                  <th className="px-4 py-2">节点名称 / 角色</th>
                  <th className="px-3 py-2">地理位置</th>
                  <th className="px-3 py-2">在线状态 / 心跳</th>
                  <th className="px-3 py-2">公网 IP / 版本</th>
                  <th className="px-3 py-2">ICMP 权限 / 缓冲队列</th>
                  <th className="px-4 py-2 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                {nodes.map((node) => {
                  const isCenter = node.role === 'center'
                  const online = node.status === 'online'
                  const spoolPending = node.capabilities?.spoolPending ?? 0
                  return (
                    <tr
                      key={node.id}
                      className="transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]"
                    >
                      <td className="px-4 py-2.5">
                        <div className="flex items-center gap-2">
                          <span
                            className={cn(
                              'h-2 w-2 shrink-0 rounded-full',
                              online ? 'bg-emerald-500' : 'bg-zinc-400',
                            )}
                          />
                          <span className="font-semibold text-zinc-900 dark:text-zinc-100">
                            {node.name}
                          </span>
                          <Badge
                            tone={
                              isCenter
                                ? 'accent'
                                : node.role === 'both'
                                  ? 'violet'
                                  : node.role === 'probe'
                                    ? 'emerald'
                                    : 'neutral'
                            }
                            size="xs"
                          >
                            {getNodeRoleLabel(node.role)}
                          </Badge>
                        </div>
                        <div className="mt-0.5 pl-4 font-mono-code text-[10px] text-zinc-400">
                          ID: {node.id}
                        </div>
                      </td>
                      <td className="px-3 py-2.5">
                        {(() => {
                          const effCode = node.regionCode || node.publicIpGeo?.countryCode || ''
                          const cityFromGeo = !node.publicIpGeo?.isPrivate
                            ? (node.publicIpGeo?.city ?? '').trim()
                            : ''
                          const effRegionName =
                            (!isCoarseChinaRegionName(node.regionName) ? node.regionName : '') ||
                            cityFromGeo ||
                            node.regionName ||
                            ''
                          const effLat = node.latitude || node.publicIpGeo?.latitude || 0
                          const effLon = node.longitude || node.publicIpGeo?.longitude || 0
                          const hasCoord = Math.abs(effLat) > 0.001 || Math.abs(effLon) > 0.001
                          const countryLabel = effCode ? getCountryNameZh(effCode, effRegionName) : ''
                          const displayRegion =
                            effRegionName && effRegionName !== countryLabel
                              ? effRegionName
                              : ''

                          return (
                            <>
                              <div className="flex flex-wrap items-center gap-1.5">
                                {effCode || effRegionName ? (
                                  <CountryBadge
                                    code={effCode}
                                    fallbackName={effRegionName}
                                    labelMode="zh"
                                    size="xs"
                                  />
                                ) : (
                                  <Badge tone="neutral" size="xs">
                                    自动定位
                                  </Badge>
                                )}
                                {displayRegion && (
                                  <span
                                    title={displayRegion}
                                    className="max-w-[140px] truncate font-medium text-zinc-700 dark:text-zinc-200"
                                  >
                                    {displayRegion}
                                  </span>
                                )}
                              </div>
                              <div className="num-tabular mt-0.5 font-mono-code text-[10px] text-zinc-400">
                                {hasCoord
                                  ? `${effLat.toFixed(2)}, ${effLon.toFixed(2)}`
                                  : '连接后按公网 IP 自动解析'}
                              </div>
                            </>
                          )
                        })()}
                      </td>
                      <td className="px-3 py-2.5">
                        <Badge tone={online ? 'emerald' : 'neutral'} dot size="xs">
                          {online ? '在线' : '离线'}
                        </Badge>
                        <div className="mt-0.5 text-[10.5px] text-zinc-400">
                          {formatRelativeTime(node.lastSeenAt || node.lastSeenUnix)}
                        </div>
                      </td>
                      <td className="px-3 py-2.5">
                        {(() => {
                          const isPrivIp =
                            Boolean(node.publicIpGeo?.isPrivate) ||
                            isPrivateOrLoopbackAddress(node.publicIp)
                          const geoLocation = formatNodePublicGeo(node.publicIpGeo)
                          const carrierTag = !isPrivIp
                            ? node.publicIpGeo?.carrierTag?.trim() ?? ''
                            : ''
                          return (
                            <>
                              <div className="flex flex-wrap items-center gap-1.5 font-mono-code text-zinc-700 dark:text-zinc-200">
                                <span>{node.publicIp || '—'}</span>
                                {node.publicIp && isPrivIp && (
                                  <span
                                    title="未探测到外网 IP，建议检查节点外网连通性或手动配置外网地址"
                                    className="inline-flex shrink-0 font-sans"
                                  >
                                    <Badge tone="amber" size="xs">
                                      内网 IP
                                    </Badge>
                                  </span>
                                )}
                              </div>
                              {(geoLocation || carrierTag) && (
                                <div className="mt-0.5 flex flex-wrap items-center gap-1 text-[10.5px] text-zinc-500 dark:text-zinc-400">
                                  {geoLocation && (
                                    <span
                                      title={geoLocation}
                                      className="max-w-[180px] truncate text-zinc-600 dark:text-zinc-300"
                                    >
                                      {geoLocation}
                                    </span>
                                  )}
                                  {carrierTag && (
                                    <Badge tone="neutral" size="xs">
                                      {carrierTag}
                                    </Badge>
                                  )}
                                </div>
                              )}
                              <div className="mt-0.5 font-mono-code text-[10px] text-zinc-400">
                                {node.version || '—'}{' '}
                                {node.capabilities?.os
                                  ? `· ${node.capabilities.os}/${node.capabilities.arch}`
                                  : ''}
                              </div>
                            </>
                          )
                        })()}
                      </td>
                      <td className="px-3 py-2.5">
                        <div className="flex flex-wrap items-center gap-1">
                          {node.capabilities?.icmpMode && (
                            <Badge
                              tone={
                                node.capabilities.icmpMode === 'none'
                                  ? 'amber'
                                  : 'neutral'
                              }
                              size="xs"
                            >
                              ICMP: {node.capabilities.icmpMode}
                            </Badge>
                          )}
                          {spoolPending > 0 ? (
                            <Badge tone="amber" size="xs">
                              待补传 {spoolPending} 批 ({formatBytes(node.capabilities.spoolBytes)})
                            </Badge>
                          ) : (
                            <span className="text-[10.5px] text-zinc-400">
                              队列清空
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="px-4 py-2.5">
                        <div className="flex items-center justify-end gap-1">
                          {!isCenter && (
                            <>
                              <Button
                                variant="secondary"
                                size="xs"
                                onClick={() => {
                                  setInstallModal({ node, token: '' })
                                  setInstallTab('linux')
                                }}
                              >
                                <Terminal className="h-3 w-3" />
                                <span>安装命令</span>
                              </Button>
                              <Button
                                variant="ghost"
                                size="xs"
                                title="远程一键卸载或复制卸载代码"
                                onClick={() => openUninstallModal(node)}
                                className="hover:bg-rose-500/10 hover:text-rose-600 dark:hover:text-rose-400"
                              >
                                <Unplug className="h-3.5 w-3.5" />
                                <span>卸载</span>
                              </Button>
                              <Button
                                variant="ghost"
                                size="xs"
                                title="重置接入 Token"
                                onClick={() => void handleRotateToken(node)}
                              >
                                <KeyRound className="h-3.5 w-3.5" />
                                <span>重置 Token</span>
                              </Button>
                            </>
                          )}
                          <Button
                            variant="ghost"
                            size="xs"
                            title="编辑节点信息"
                            onClick={() => openEdit(node)}
                          >
                            <Edit3 className="h-3.5 w-3.5" />
                          </Button>
                          {!isCenter && (
                            <Button
                              variant="ghost"
                              size="xs"
                              title="仅删除主控节点记录"
                              onClick={() => void handleDelete(node)}
                              className="text-rose-600 hover:bg-rose-500/10 dark:text-rose-400"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          )}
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

      {/* Create / Edit Node Modal */}
      <ModalDialog
        open={formOpen}
        title={editingNode ? '编辑节点信息' : '新增远端探针 / 主机 Agent'}
        subtitle="配置节点角色与地图定位坐标，创建完成后将立即生成一键安装命令"
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="secondary" size="sm" onClick={() => setFormOpen(false)}>
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={saving}
              onClick={() => void handleSave()}
            >
              {editingNode ? '保存修改' : '创建并生成 Token'}
            </Button>
          </>
        }
      >
        <div className="space-y-3.5">
          <FieldInput
            label="节点显示名称"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="如：香港 BGP 探测节点"
          />

          {(!editingNode || editingNode.role !== 'center') && (
            <FieldSelect
              label="节点运行角色"
              value={role}
              onChange={(v) => setRole(v as 'probe' | 'agent' | 'both')}
              options={[
                { value: 'both', label: '双向节点（既做远端探针，也上报本机主机指标）' },
                { value: 'probe', label: '远端探测点 Probe（仅执行网络拨测与路由追踪）' },
                { value: 'agent', label: '目标主机 Agent（仅采集本机 CPU/内存/磁盘/带宽）' },
              ]}
            />
          )}

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <FieldSelect
              label="地区坐标预设"
              value={presetKey}
              onChange={(key) => {
                setPresetKey(key)
                const preset = REGION_PRESET_OPTIONS.find((r) => r.key === key)
                if (preset) {
                  setRegionCode(preset.code)
                  setRegionName(preset.key === 'AUTO' ? '' : preset.name)
                  setLatitude(preset.lat)
                  setLongitude(preset.lon)
                }
              }}
              options={REGION_PRESET_OPTIONS.map((r) => ({
                value: r.key,
                label: r.code ? `${r.name} (${r.code})` : r.name,
              }))}
            />
            <FieldInput
              label="城市 / 地域名称"
              value={regionName}
              onChange={(e) => setRegionName(e.target.value)}
              placeholder="留空则按公网 IP 自动解析，如：广东 深圳"
            />
            <NumberField
              label="纬度 Latitude"
              step={0.01}
              min={-90}
              max={90}
              value={latitude}
              onChange={setLatitude}
              hint="设为 0 时自动根据公网 IP 或城市名解析模糊坐标"
            />
            <NumberField
              label="经度 Longitude"
              step={0.01}
              min={-180}
              max={180}
              value={longitude}
              onChange={setLongitude}
              hint="支持国内省市城市级路由拓扑定位"
            />
          </div>
        </div>
      </ModalDialog>

      {/* One-Click Install Command Modal */}
      <ModalDialog
        open={Boolean(installModal)}
        title={`节点接入部署命令 · ${installModal?.node.name ?? ''}`}
        subtitle="探针通过主动出站 WebSocket/HTTPS 连接到主控中心，无需在被控机开放任何入站端口"
        maxWidthClass="max-w-2xl"
        onClose={() => setInstallModal(null)}
        footer={
          <div className="flex w-full items-center justify-between gap-2">
            {installModal ? (
              <Button
                variant="ghost"
                size="sm"
                onClick={() => {
                  const targetNode = installModal.node
                  setInstallModal(null)
                  openUninstallModal(targetNode)
                }}
                className="text-zinc-600 hover:bg-rose-500/10 hover:text-rose-600 dark:text-zinc-400 dark:hover:text-rose-400"
              >
                <Unplug className="h-3.5 w-3.5" />
                <span>查看卸载代码</span>
              </Button>
            ) : (
              <span />
            )}
            <Button variant="secondary" size="sm" onClick={() => setInstallModal(null)}>
              关闭
            </Button>
          </div>
        }
      >
        {installModal && (
          <div className="space-y-4">
            {installModal.token ? (
              <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/10 p-3 text-xs text-emerald-800 dark:border-emerald-400/25 dark:text-emerald-200">
                <div className="font-semibold">新节点 Token（仅展示一次，请妥善保存）</div>
                <div className="mt-1.5 flex items-center justify-between gap-2 rounded-lg border border-emerald-500/20 bg-white/80 px-2.5 py-1.5 font-mono-code text-[12px] text-zinc-900 dark:bg-[#111114] dark:text-zinc-100">
                  <span className="truncate">{installModal.token}</span>
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => void copyCommand(installModal.token)}
                  >
                    <Copy className="h-3 w-3" />
                    <span>复制 Token</span>
                  </Button>
                </div>
              </div>
            ) : (
              <div className="flex items-center justify-between gap-2 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:border-amber-400/25 dark:text-amber-300">
                <span>
                  出于安全策略，已有节点的明文 Token 不再保存；如需重新获取请点击右侧「重置 Token」。
                </span>
                <Button
                  variant="secondary"
                  size="xs"
                  onClick={() => void handleRotateToken(installModal.node)}
                >
                  <KeyRound className="h-3 w-3" />
                  <span>立即重置</span>
                </Button>
              </div>
            )}

            <div className="space-y-2">
              <FieldInput
                label="主控中心公网访问地址（被控节点用于连接主控）"
                mono
                value={centerBaseUrl}
                onChange={(e) => setCenterBaseUrl(e.target.value)}
                placeholder="https://ping.example.com"
              />
              {isPrivateOrLoopbackAddress(centerBaseUrl) && (
                <div className="flex items-start gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11.5px] text-amber-800 dark:border-amber-400/25 dark:bg-amber-500/10 dark:text-amber-300">
                  <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                  <span className="leading-snug">
                    当前主控地址为内网地址；若远端探针/主机位于公网，请改为主控的外网域名或公网 IP。
                  </span>
                </div>
              )}
            </div>

            <div className="space-y-2.5 rounded-xl border border-zinc-200/80 bg-zinc-50/70 p-3 dark:border-white/[0.08] dark:bg-white/[0.02]">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
                  安装包下载源
                </div>
                {downloadSource === 'github' && (
                  <a
                    href={GITHUB_RELEASES_URL}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 text-[11px] font-medium text-blue-600 transition hover:text-blue-500 dark:text-blue-400 dark:hover:text-blue-300"
                  >
                    <span>PikachuCN/OwnCore.Ping Releases</span>
                    <ExternalLink className="h-3 w-3" />
                  </a>
                )}
              </div>

              <SegmentedControl<DownloadSource>
                size="sm"
                fullWidth
                value={downloadSource}
                onChange={setDownloadSource}
                options={[
                  { value: 'github', label: 'GitHub Releases（推荐）' },
                  { value: 'local', label: '主控本地目录（/downloads）' },
                ]}
              />

              {downloadSource === 'github' ? (
                installTab === 'docker' ? (
                  <FieldInput
                    label="GHCR 镜像版本标签"
                    mono
                    value={releaseVersion}
                    onChange={(e) => setReleaseVersion(e.target.value)}
                    placeholder="latest 或 v1.0.13"
                    hint="直接拉取 ghcr.io/pikachucn/owncore-agent 多架构镜像（linux/amd64、linux/arm64）"
                  />
                ) : (
                  <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                    <FieldInput
                      label="发布版本（Tag）"
                      mono
                      value={releaseVersion}
                      onChange={(e) => setReleaseVersion(e.target.value)}
                      placeholder="latest 或 v1.0.13"
                      hint="默认拉取最新正式版并自动校验 SHA256SUMS"
                    />
                    <FieldInput
                      label="GitHub 加速代理（可选）"
                      mono
                      value={githubProxy}
                      onChange={(e) => setGithubProxy(e.target.value)}
                      placeholder="留空直连，如 https://ghfast.top"
                      hint="网络访问 GitHub 受限时可填写反向代理前缀"
                    />
                  </div>
                )
              ) : (
                <div className="text-[11px] leading-relaxed text-zinc-500 dark:text-zinc-400">
                  {installTab === 'docker'
                    ? '本地镜像模式使用本机自行构建的 owncore-agent:latest 镜像，不会从远程镜像仓库拉取。'
                    : `本地目录模式将从 ${centerBaseUrl.replace(/\/+$/, '')}/downloads/ 拉取二进制，请确认主控 --downloads-dir（默认 ./build）下存在对应架构的 owncore-agent 文件，否则可能下载失败。`}
                </div>
              )}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2">
              <SegmentedControl<InstallTab>
                size="sm"
                value={installTab}
                onChange={setInstallTab}
                className="max-w-full overflow-x-auto"
                options={[
                  { value: 'linux', label: 'Linux systemd' },
                  { value: 'windows', label: 'Windows PowerShell' },
                  { value: 'docker', label: 'Docker Compose' },
                ]}
              />
              <Button
                variant="accent"
                size="xs"
                onClick={() =>
                  void copyCommand(
                    buildInstallCommand(
                      installModal.node,
                      installModal.token,
                      installTab,
                    ),
                  )
                }
              >
                {copiedCmd ? (
                  <Check className="h-3.5 w-3.5" />
                ) : (
                  <Copy className="h-3.5 w-3.5" />
                )}
                <span>{copiedCmd ? '已复制' : '一键复制'}</span>
              </Button>
            </div>

            <pre className="font-mono-code overflow-x-auto rounded-xl border border-zinc-200/90 bg-zinc-950 p-3.5 text-[11.5px] leading-relaxed text-zinc-100 dark:border-white/[0.1] dark:bg-[#09090B]">
              {buildInstallCommand(
                installModal.node,
                installModal.token,
                installTab,
              )}
            </pre>
          </div>
        )}
      </ModalDialog>

      {/* One-Click Uninstall & Cleanup Modal */}
      <ModalDialog
        open={Boolean(uninstallModal)}
        title={
          uninstallModal?.node
            ? `一键卸载节点 · ${uninstallModal.node.name}`
            : '探针 / Agent 一键卸载代码'
        }
        subtitle={
          uninstallModal?.node
            ? '支持向在线标准安装节点下发远程自卸载指令，或复制下方平台卸载代码在被控机执行'
            : '在被控节点终端执行下方命令，自动停止服务并清理 owncore-agent 程序与缓存目录'
        }
        maxWidthClass="max-w-2xl"
        onClose={() => setUninstallModal(null)}
        footer={
          <Button variant="secondary" size="sm" onClick={() => setUninstallModal(null)}>
            关闭
          </Button>
        }
      >
        {uninstallModal && (
          <div className="space-y-4">
            {/* Section 1: Remote One-Click Uninstall (only when opened for a specific node) */}
            {uninstallModal.node && (() => {
              const targetNode = uninstallModal.node
              const liveNode = nodes.find((n) => n.id === targetNode.id) ?? targetNode
              const isDeleted = Boolean(uninstallResult?.deleted)
              const isOnline = !isDeleted && liveNode.status === 'online'
              const isAccepted = Boolean(uninstallResult?.accepted)
              return (
                <div className="space-y-3 rounded-xl border border-rose-500/20 bg-rose-500/[0.04] p-3.5 dark:border-rose-400/20 dark:bg-rose-500/[0.06]">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <Unplug className="h-4 w-4 text-rose-600 dark:text-rose-400" />
                      <span className="text-[12.5px] font-semibold text-zinc-900 dark:text-zinc-100">
                        远程一键卸载（实时下发）
                      </span>
                    </div>
                    <Badge
                      tone={isDeleted ? 'neutral' : isOnline ? 'emerald' : 'neutral'}
                      dot
                      size="xs"
                    >
                      {isDeleted ? '节点已删除' : isOnline ? '在线可执行' : '节点离线'}
                    </Badge>
                  </div>

                  <p className="text-[11.5px] leading-relaxed text-zinc-600 dark:text-zinc-400">
                    {isOnline
                      ? '通过当前 WebSocket 长连接向被控节点下发自卸载指令，自动停止服务并清理标准路径下的程序与缓冲目录；适用于一键脚本安装的 Linux systemd 与 Windows 计划任务节点。Docker 容器或旧版 Agent 请使用下方一键卸载代码。'
                      : '该节点当前未在线，无法下发远程卸载指令；请直接复制下方一键卸载代码在被控机终端执行。'}
                  </p>

                  <div className="flex flex-col gap-2 pt-0.5 text-[12px] text-zinc-700 dark:text-zinc-300">
                    <label className="inline-flex cursor-pointer items-center gap-2 select-none">
                      <CheckBox
                        checked={uninstallDeleteNode}
                        disabled={uninstalling || isAccepted}
                        onToggle={() => setUninstallDeleteNode((v) => !v)}
                        ariaLabel="卸载成功后同步删除主控节点记录"
                      />
                      <span>卸载指令生效后，同时从主控删除该节点记录</span>
                    </label>
                    <label className="inline-flex cursor-pointer items-center gap-2 select-none">
                      <CheckBox
                        checked={uninstallKeepData}
                        disabled={uninstalling || isAccepted}
                        onToggle={() => setUninstallKeepData((v) => !v)}
                        ariaLabel="保留本地 Spool 断网缓冲目录"
                      />
                      <span>保留本地 Spool 断网缓冲数据（keep_data）</span>
                    </label>
                  </div>

                  {uninstallResult && (
                    <div
                      className={cn(
                        'flex items-start gap-2 rounded-xl border px-3 py-2.5 text-[11.5px]',
                        uninstallResult.accepted
                          ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-800 dark:border-emerald-400/25 dark:text-emerald-200'
                          : 'border-amber-500/30 bg-amber-500/10 text-amber-800 dark:border-amber-400/25 dark:text-amber-300',
                      )}
                    >
                      {uninstallResult.accepted ? (
                        <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
                      ) : (
                        <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                      )}
                      <div className="min-w-0 flex-1 space-y-0.5 leading-snug">
                        <div className="flex flex-wrap items-center gap-1.5 font-semibold">
                          <span>
                            {uninstallResult.accepted
                              ? '远程卸载指令已生效'
                              : '远程自动卸载未执行'}
                          </span>
                          {uninstallResult.installType && (
                            <Badge
                              tone={uninstallResult.accepted ? 'emerald' : 'amber'}
                              size="xs"
                            >
                              {formatUninstallInstallType(uninstallResult.installType)}
                            </Badge>
                          )}
                          {uninstallResult.deleted && (
                            <Badge tone="neutral" size="xs">
                              已从主控删除
                            </Badge>
                          )}
                        </div>
                        <p>
                          {uninstallResult.accepted
                            ? uninstallResult.message ||
                              '被控节点正在停止服务并清理安装文件。'
                            : uninstallResult.error ||
                              '请使用下方一键卸载代码手动执行清理。'}
                        </p>
                      </div>
                    </div>
                  )}

                  <div className="flex flex-wrap items-center justify-end gap-2 pt-0.5">
                    {confirmRemoteUninstall ? (
                      <>
                        <span className="mr-auto text-[11.5px] font-medium text-rose-700 dark:text-rose-300">
                          确认立即向「{targetNode.name}」下发远程卸载指令？此操作不可撤销。
                        </span>
                        <Button
                          variant="secondary"
                          size="xs"
                          disabled={uninstalling}
                          onClick={() => setConfirmRemoteUninstall(false)}
                        >
                          取消
                        </Button>
                        <Button
                          variant="danger"
                          size="xs"
                          loading={uninstalling}
                          onClick={() => void handleRemoteUninstall()}
                        >
                          <Unplug className="h-3.5 w-3.5" />
                          <span>确认远程卸载</span>
                        </Button>
                      </>
                    ) : (
                      <Button
                        variant="danger"
                        size="sm"
                        disabled={!isOnline || uninstalling || isAccepted}
                        onClick={() => setConfirmRemoteUninstall(true)}
                      >
                        <Unplug className="h-3.5 w-3.5" />
                        <span>
                          {isAccepted ? '已下发卸载指令' : '一键远程卸载该节点'}
                        </span>
                      </Button>
                    )}
                  </div>
                </div>
              )
            })()}

            {/* Section 2: Copyable One-Click Uninstall Code */}
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="text-[12.5px] font-semibold text-zinc-900 dark:text-zinc-100">
                  一键卸载代码（支持离线 / Docker / 任意版本节点）
                </div>
                {!uninstallModal.node && (
                  <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11.5px] text-zinc-600 select-none dark:text-zinc-400">
                    <CheckBox
                      checked={uninstallKeepData}
                      onToggle={() => setUninstallKeepData((v) => !v)}
                      ariaLabel="保留本地 Spool 缓冲目录"
                    />
                    <span>保留 Spool 缓冲目录</span>
                  </label>
                )}
              </div>

              {uninstallTab !== 'docker' && uninstallCmdStyle === 'script' && (
                <div className="space-y-2">
                  <FieldInput
                    label="主控中心访问地址（用于拉取在线卸载脚本）"
                    mono
                    value={centerBaseUrl}
                    onChange={(e) => setCenterBaseUrl(e.target.value)}
                    placeholder="https://ping.example.com"
                  />
                  {isPrivateOrLoopbackAddress(centerBaseUrl) && (
                    <div className="flex items-start gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11.5px] text-amber-800 dark:border-amber-400/25 dark:text-amber-300">
                      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                      <span className="leading-snug">
                        当前主控地址为内网地址；若远端主机无法访问主控，可切换下方「离线代码」直接复制执行，无需联网拉取脚本。
                      </span>
                    </div>
                  )}
                </div>
              )}

              <div className="flex flex-wrap items-center justify-between gap-2">
                <SegmentedControl<InstallTab>
                  size="sm"
                  value={uninstallTab}
                  onChange={setUninstallTab}
                  className="max-w-full overflow-x-auto"
                  options={[
                    { value: 'linux', label: 'Linux systemd' },
                    { value: 'windows', label: 'Windows PowerShell' },
                    { value: 'docker', label: 'Docker Compose' },
                  ]}
                />

                <div className="flex items-center gap-2">
                  {uninstallTab !== 'docker' && (
                    <SegmentedControl<UninstallCmdStyle>
                      size="xs"
                      value={uninstallCmdStyle}
                      onChange={setUninstallCmdStyle}
                      options={[
                        { value: 'script', label: '在线脚本' },
                        { value: 'inline', label: '离线代码' },
                      ]}
                    />
                  )}
                  <Button
                    variant="accent"
                    size="xs"
                    onClick={() =>
                      void copyUninstallCommand(
                        buildUninstallCommand(
                          uninstallModal.node,
                          uninstallTab,
                          uninstallCmdStyle,
                          uninstallKeepData,
                        ),
                      )
                    }
                  >
                    {copiedUninstallCmd ? (
                      <Check className="h-3.5 w-3.5" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                    <span>{copiedUninstallCmd ? '已复制' : '一键复制'}</span>
                  </Button>
                </div>
              </div>

              <pre className="font-mono-code overflow-x-auto rounded-xl border border-zinc-200/90 bg-zinc-950 p-3.5 text-[11.5px] leading-relaxed text-zinc-100 dark:border-white/[0.1] dark:bg-[#09090B]">
                {buildUninstallCommand(
                  uninstallModal.node,
                  uninstallTab,
                  uninstallCmdStyle,
                  uninstallKeepData,
                )}
              </pre>

              <div className="rounded-xl border border-zinc-200/80 bg-zinc-50/70 px-3 py-2 text-[11px] leading-relaxed text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.02] dark:text-zinc-400">
                {uninstallTab === 'linux'
                  ? `清理范围：停止并禁用 systemd 服务 owncore-agent.service，删除 /etc/systemd/system/owncore-agent.service 与 /usr/local/bin/owncore-agent${uninstallKeepData ? '（已勾选保留 /var/lib/owncore-agent）' : ' 及缓冲目录 /var/lib/owncore-agent'}。`
                  : uninstallTab === 'windows'
                    ? `清理范围：需以管理员身份打开 PowerShell 执行，将停止并注销计划任务 OwnCorePingAgent，结束进程并删除 %ProgramData%\\OwnCore.Ping${uninstallKeepData ? '\\owncore-agent.exe（保留本地缓冲目录）' : ' 目录'}。`
                    : '清理范围：停止并删除对应的 owncore-agent 容器；若通过 docker compose 管理，可在编排目录执行 docker compose down 完成清理。'}
              </div>
            </div>
          </div>
        )}
      </ModalDialog>
    </div>
  )
}
