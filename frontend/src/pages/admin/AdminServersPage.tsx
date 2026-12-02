import { useEffect, useMemo, useState } from 'react'
import {
  AlertTriangle,
  Cpu,
  Edit3,
  Eye,
  Lock,
  Plus,
  Route,
  Server,
  Trash2,
  Upload,
} from 'lucide-react'
import { api } from '../../api/client'
import {
  SearchSuggestInput,
  type SearchSuggestionItem,
} from '../../components/SearchSuggestInput'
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
  ToggleSwitch,
} from '../../components/ui'
import type { MonitorNode, ServerTarget } from '../../types/api'
import { extractErrorMessage } from '../../utils/format'
import { isPrivateIPv4OrV6 } from '../../utils/geoCoords'
import { usePrivacy } from '../../utils/privacy'

function isPrivateOrLoopbackHost(raw?: string): boolean {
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

interface AdminServersPageProps {
  onMutated: () => void
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type VisibilityFilter = 'all' | 'public' | 'hidden'

const EMPTY_DRAFT: Omit<ServerTarget, 'id' | 'createdAt' | 'updatedAt'> = {
  name: '',
  groupName: '默认分组',
  host: '',
  tcpPort: 443,
  httpUrl: '',
  enableTcp: true,
  enableIcmp: true,
  enableTrace: true,
  enableHttp: false,
  probeNodeIds: [],
  boundAgentId: '',
  enabled: true,
  hidden: false,
  sortOrder: 0,
  tags: [],
}

export function AdminServersPage({
  onMutated,
  onNotify,
}: AdminServersPageProps) {
  const { maskHost, maskText } = usePrivacy()
  const [servers, setServers] = useState<ServerTarget[]>([])
  const [nodes, setNodes] = useState<MonitorNode[]>([])
  const [loading, setLoading] = useState(true)
  const [search, setSearch] = useState('')
  const [visibilityFilter, setVisibilityFilter] =
    useState<VisibilityFilter>('all')

  const [editOpen, setEditOpen] = useState(false)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [draft, setDraft] =
    useState<Omit<ServerTarget, 'id' | 'createdAt' | 'updatedAt'>>(EMPTY_DRAFT)
  const [tagsText, setTagsText] = useState('')
  const [saving, setSaving] = useState(false)

  const [batchOpen, setBatchOpen] = useState(false)
  const [batchText, setBatchText] = useState('')
  const [importing, setImporting] = useState(false)
  const [tracingId, setTracingId] = useState<string | null>(null)
  const [togglingHiddenId, setTogglingHiddenId] = useState<string | null>(null)

  const loadAll = async () => {
    try {
      const [srvList, nodeList] = await Promise.all([
        api.listAdminServers(),
        api.listAdminNodes(),
      ])
      setServers(srvList)
      setNodes(nodeList)
    } catch (err) {
      onNotify('error', '加载服务器列表失败', extractErrorMessage(err))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void loadAll()
  }, [])

  const probeNodes = useMemo(
    () => nodes.filter((n) => n.role !== 'agent'),
    [nodes],
  )
  const agentNodes = useMemo(
    () => nodes.filter((n) => n.role === 'agent' || n.role === 'both'),
    [nodes],
  )
  const isDraftHostPrivate = useMemo(
    () => isPrivateOrLoopbackHost(draft.host),
    [draft.host],
  )
  const selectedBoundAgent = useMemo(
    () => agentNodes.find((a) => a.id === draft.boundAgentId) ?? null,
    [agentNodes, draft.boundAgentId],
  )
  const boundAgentPublicIp = useMemo(() => {
    const ip = selectedBoundAgent?.publicIp?.trim() ?? ''
    if (!ip || isPrivateOrLoopbackHost(ip)) return ''
    return ip
  }, [selectedBoundAgent])

  const searchSuggestions = useMemo<SearchSuggestionItem[]>(() => {
    const items: SearchSuggestionItem[] = []
    const groupMap = new Map<string, number>()
    const tagMap = new Map<string, number>()

    for (const s of servers) {
      const grp = (s.groupName ?? '').trim()
      if (grp) {
        groupMap.set(grp, (groupMap.get(grp) ?? 0) + 1)
      }
      for (const t of s.tags ?? []) {
        const clean = t.trim()
        if (clean) {
          tagMap.set(clean, (tagMap.get(clean) ?? 0) + 1)
        }
      }
    }

    for (const [group, count] of Array.from(groupMap.entries()).sort(
      (a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )) {
      items.push({
        value: group,
        label: group,
        category: '分组',
        sublabel: `${count} 台`,
      })
    }

    for (const [tag, count] of Array.from(tagMap.entries()).sort(
      (a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )) {
      items.push({
        value: tag,
        label: tag,
        category: '标签',
        sublabel: `${count} 台`,
      })
    }

    for (const s of servers) {
      const safeName = maskText(s.name)
      const safeHost = maskHost(s.host)
      items.push({
        value: safeName,
        label: safeName,
        category: '服务器',
        statusDot: s.enabled ? 'emerald' : 'neutral',
        sublabel: [safeHost, s.groupName].filter(Boolean).join(' · '),
      })
    }

    for (const s of servers) {
      const safeHost = maskHost(s.host)
      if (!safeHost) continue
      items.push({
        value: safeHost,
        label: safeHost,
        category: '主机地址',
        statusDot: s.enabled ? 'emerald' : 'neutral',
        sublabel: maskText(s.name),
      })
    }

    return items
  }, [servers, maskHost, maskText])

  const visibilityCounts = useMemo(() => {
    let hidden = 0
    for (const s of servers) {
      if (s.hidden) hidden += 1
    }
    return {
      all: servers.length,
      public: servers.length - hidden,
      hidden,
    }
  }, [servers])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return servers.filter((s) => {
      if (visibilityFilter === 'public' && s.hidden) return false
      if (visibilityFilter === 'hidden' && !s.hidden) return false
      if (!q) return true
      return (
        s.name.toLowerCase().includes(q) ||
        s.host.toLowerCase().includes(q) ||
        maskHost(s.host).toLowerCase().includes(q) ||
        (s.groupName ?? '').toLowerCase().includes(q) ||
        (s.tags ?? []).some((t) => t.toLowerCase().includes(q))
      )
    })
  }, [servers, search, visibilityFilter, maskHost])

  const openCreate = () => {
    setEditingId(null)
    setDraft({ ...EMPTY_DRAFT, sortOrder: servers.length + 1 })
    setTagsText('')
    setEditOpen(true)
  }

  const openEdit = (srv: ServerTarget) => {
    setEditingId(srv.id)
    setDraft({
      name: srv.name,
      groupName: srv.groupName || '',
      host: srv.host,
      tcpPort: srv.tcpPort || 443,
      httpUrl: srv.httpUrl || '',
      enableTcp: srv.enableTcp,
      enableIcmp: srv.enableIcmp,
      enableTrace: srv.enableTrace,
      enableHttp: srv.enableHttp,
      probeNodeIds: srv.probeNodeIds ?? [],
      boundAgentId: srv.boundAgentId || '',
      enabled: srv.enabled,
      hidden: Boolean(srv.hidden),
      sortOrder: srv.sortOrder,
      tags: srv.tags ?? [],
    })
    setTagsText((srv.tags ?? []).join(', '))
    setEditOpen(true)
  }

  const handleSave = async () => {
    if (!draft.name.trim() || !draft.host.trim()) {
      onNotify('warning', '请填写服务器名称与主机地址')
      return
    }
    setSaving(true)
    const tags = tagsText
      .split(/[,，]/)
      .map((t) => t.trim())
      .filter(Boolean)
    const payload = { ...draft, hidden: Boolean(draft.hidden), tags }
    try {
      if (editingId) {
        await api.updateServer(editingId, { ...payload, id: editingId })
        onNotify('success', '服务器配置已更新')
      } else {
        await api.createServer(payload)
        onNotify('success', '已新增被监控服务器')
      }
      setEditOpen(false)
      await loadAll()
      onMutated()
    } catch (err) {
      onNotify('error', '保存服务器失败', extractErrorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async (srv: ServerTarget) => {
    if (!window.confirm(`确定删除服务器「${srv.name}」及其关联监控配置？`)) {
      return
    }
    try {
      await api.deleteServer(srv.id)
      onNotify('info', `已删除服务器「${srv.name}」`)
      await loadAll()
      onMutated()
    } catch (err) {
      onNotify('error', '删除失败', extractErrorMessage(err))
    }
  }

  const handleBatchImport = async () => {
    if (!batchText.trim()) {
      onNotify('warning', '请粘贴至少一行服务器目标')
      return
    }
    setImporting(true)
    try {
      const res = await api.batchImportServers(batchText)
      onNotify('success', `批量导入成功，共新增 ${res.count} 台服务器`)
      setBatchText('')
      setBatchOpen(false)
      await loadAll()
      onMutated()
    } catch (err) {
      onNotify('error', '批量导入失败', extractErrorMessage(err))
    } finally {
      setImporting(false)
    }
  }

  const handleTrace = async (srv: ServerTarget) => {
    setTracingId(srv.id)
    try {
      const res = await api.triggerServerTrace(srv.id)
      onNotify(
        'success',
        `已向 ${res.dispatched} 个探针下发即时路由追踪`,
        srv.name,
      )
    } catch (err) {
      onNotify('error', '触发即时追踪失败', extractErrorMessage(err))
    } finally {
      setTracingId(null)
    }
  }

  const handleToggleHidden = async (srv: ServerTarget) => {
    const nextHidden = !srv.hidden
    setTogglingHiddenId(srv.id)
    try {
      await api.updateServer(srv.id, { ...srv, hidden: nextHidden })
      onNotify(
        'success',
        nextHidden
          ? `已将「${srv.name}」设为仅登录可见`
          : `已将「${srv.name}」恢复公开可见`,
      )
      await loadAll()
      onMutated()
    } catch (err) {
      onNotify('error', '切换服务器可见性失败', extractErrorMessage(err))
    } finally {
      setTogglingHiddenId(null)
    }
  }

  const toggleProbeAssign = (probeId: string) => {
    const cur = new Set(draft.probeNodeIds)
    if (cur.has(probeId)) cur.delete(probeId)
    else cur.add(probeId)
    setDraft({ ...draft, probeNodeIds: Array.from(cur) })
  }

  return (
    <div className="page-enter space-y-4 pb-6">
      <PageHeader
        step="02"
        title="被监控服务器管理"
        description="维护全部探测目标的 TCP/ICMP/Traceroute/HTTP 开关、指定探针集合与目标机 Agent 绑定"
        actions={
          <>
            <Button variant="secondary" size="sm" onClick={() => setBatchOpen(true)}>
              <Upload className="h-3.5 w-3.5" />
              <span>批量导入</span>
            </Button>
            <Button variant="accent" size="sm" onClick={openCreate}>
              <Plus className="h-3.5 w-3.5" />
              <span>新增服务器</span>
            </Button>
          </>
        }
      />

      <SurfaceCard padding="none" className="overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 px-4 py-2.5 dark:border-white/[0.07]">
          <div className="flex flex-wrap items-center gap-2">
            <SearchSuggestInput
              size="sm"
              value={search}
              onChange={setSearch}
              suggestions={searchSuggestions}
              storageKey="owncore-search-admin-servers"
              placeholder="搜索名称、主机、分组、标签..."
              ariaLabel="搜索被监控服务器"
              className="w-60"
            />
            <SegmentedControl<VisibilityFilter>
              size="xs"
              value={visibilityFilter}
              onChange={setVisibilityFilter}
              options={[
                { value: 'all', label: '全部', badge: visibilityCounts.all },
                {
                  value: 'public',
                  label: '公开可见',
                  badge: visibilityCounts.public,
                },
                {
                  value: 'hidden',
                  label: '仅登录可见',
                  icon: <Lock className="h-3 w-3" />,
                  badge: visibilityCounts.hidden,
                },
              ]}
            />
          </div>
          <span className="num-tabular text-[11.5px] text-zinc-500">
            共 {filtered.length} 台服务器
          </span>
        </div>

        {loading ? (
          <div className="py-12 text-center text-xs text-zinc-400">加载中...</div>
        ) : servers.length === 0 ? (
          <div className="p-6">
            <EmptyState
              icon={<Server className="h-5 w-5" />}
              title="暂无监控目标服务器"
              description="点击右上角「新增服务器」或「批量导入」快速添加域名与端口。"
              actions={
                <Button variant="accent" size="sm" onClick={openCreate}>
                  <Plus className="h-3.5 w-3.5" />
                  <span>新增第一台服务器</span>
                </Button>
              }
            />
          </div>
        ) : filtered.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 py-12 text-xs text-zinc-400 dark:text-zinc-500">
            <span>当前筛选条件下没有匹配的服务器</span>
            <Button
              variant="ghost"
              size="xs"
              onClick={() => {
                setSearch('')
                setVisibilityFilter('all')
              }}
            >
              重置筛选
            </Button>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[1040px] border-collapse text-left text-xs">
              <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                  <th className="px-4 py-2">名称 / 分组</th>
                  <th className="px-3 py-2">主机与端口</th>
                  <th className="px-3 py-2">探测能力</th>
                  <th className="px-3 py-2">探测范围</th>
                  <th className="px-3 py-2">绑定主机 Agent</th>
                  <th className="px-3 py-2">可见性</th>
                  <th className="px-3 py-2">状态</th>
                  <th className="px-4 py-2 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                {filtered.map((srv) => {
                  const bound = agentNodes.find((a) => a.id === srv.boundAgentId)
                  return (
                    <tr
                      key={srv.id}
                      className="transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]"
                    >
                      <td className="px-4 py-2.5">
                        <div className="font-semibold text-zinc-900 dark:text-zinc-100">
                          {srv.name}
                        </div>
                        {srv.groupName && (
                          <div className="mt-0.5 text-[10.5px] text-zinc-400">
                            {srv.groupName}
                          </div>
                        )}
                      </td>
                      <td className="px-3 py-2.5 font-mono-code">
                        <div className="flex flex-wrap items-center gap-1.5 text-zinc-800 dark:text-zinc-100">
                          <span>
                            {srv.host}:{srv.tcpPort}
                          </span>
                          {isPrivateOrLoopbackHost(srv.host) && (
                            <span
                              title="当前为内网地址，建议改为外网公网 IP 或域名以准确识别路由出口归属地"
                              className="inline-flex shrink-0 font-sans"
                            >
                              <Badge tone="amber" size="xs">
                                内网地址
                              </Badge>
                            </span>
                          )}
                        </div>
                        {srv.httpUrl && (
                          <div className="max-w-[220px] truncate text-[10px] text-zinc-400">
                            {srv.httpUrl}
                          </div>
                        )}
                      </td>
                      <td className="px-3 py-2.5">
                        <div className="flex flex-wrap gap-1">
                          {srv.enableTcp && (
                            <Badge tone="accent" size="xs">
                              TCP
                            </Badge>
                          )}
                          {srv.enableIcmp && (
                            <Badge tone="emerald" size="xs">
                              ICMP
                            </Badge>
                          )}
                          {srv.enableTrace && (
                            <Badge tone="violet" size="xs">
                              Trace
                            </Badge>
                          )}
                          {srv.enableHttp && (
                            <Badge tone="amber" size="xs">
                              HTTP
                            </Badge>
                          )}
                        </div>
                      </td>
                      <td className="px-3 py-2.5 text-[11px] text-zinc-600 dark:text-zinc-300">
                        {!srv.probeNodeIds || srv.probeNodeIds.length === 0
                          ? '全部可用探针'
                          : `指定 ${srv.probeNodeIds.length} 个探针`}
                      </td>
                      <td className="px-3 py-2.5">
                        {bound ? (
                          <Badge tone="neutral" size="xs">
                            <Cpu className="h-3 w-3 text-blue-500" />
                            <span>{bound.name}</span>
                          </Badge>
                        ) : (
                          <span className="text-zinc-400">—</span>
                        )}
                      </td>
                      <td className="px-3 py-2.5">
                        {srv.hidden ? (
                          <Badge
                            tone="violet"
                            size="xs"
                            title="仅管理员登录后可见，未登录访客不可见"
                          >
                            <Lock className="h-3 w-3" />
                            <span>仅登录可见</span>
                          </Badge>
                        ) : (
                          <Badge tone="neutral" size="xs">
                            公开
                          </Badge>
                        )}
                      </td>
                      <td className="px-3 py-2.5">
                        <Badge tone={srv.enabled ? 'emerald' : 'neutral'} dot size="xs">
                          {srv.enabled ? '启用' : '停用'}
                        </Badge>
                      </td>
                      <td className="px-4 py-2.5">
                        <div className="flex items-center justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="xs"
                            loading={togglingHiddenId === srv.id}
                            title={
                              srv.hidden
                                ? '点击恢复为公开可见（未登录访客可见）'
                                : '点击设为仅登录可见（对未登录访客隐藏）'
                            }
                            onClick={() => void handleToggleHidden(srv)}
                            className={
                              srv.hidden
                                ? 'text-violet-600 hover:bg-violet-500/10 hover:text-violet-700 dark:text-violet-400 dark:hover:text-violet-300'
                                : undefined
                            }
                          >
                            {togglingHiddenId !== srv.id &&
                              (srv.hidden ? (
                                <Eye className="h-3.5 w-3.5" />
                              ) : (
                                <Lock className="h-3.5 w-3.5" />
                              ))}
                            <span>{srv.hidden ? '公开' : '隐藏'}</span>
                          </Button>
                          <Button
                            variant="ghost"
                            size="xs"
                            loading={tracingId === srv.id}
                            title="立即触发所有在线探针执行一次路由追踪"
                            onClick={() => void handleTrace(srv)}
                          >
                            {tracingId !== srv.id && <Route className="h-3.5 w-3.5" />}
                            <span>追踪</span>
                          </Button>
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => openEdit(srv)}
                          >
                            <Edit3 className="h-3.5 w-3.5" />
                            <span>编辑</span>
                          </Button>
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => void handleDelete(srv)}
                            className="text-rose-600 hover:bg-rose-500/10 hover:text-rose-700 dark:text-rose-400"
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

      {/* Create / Edit Server Modal */}
      <ModalDialog
        open={editOpen}
        title={editingId ? '编辑监控服务器' : '新增监控服务器'}
        subtitle="配置目标主机地址、探测协议开关与分配探针"
        onClose={() => setEditOpen(false)}
        footer={
          <>
            <Button variant="secondary" size="sm" onClick={() => setEditOpen(false)}>
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={saving}
              onClick={() => void handleSave()}
            >
              保存服务器
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <FieldInput
              label="显示名称"
              value={draft.name}
              onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              placeholder="如：香港核心网关 GIA"
            />
            <FieldInput
              label="分组名称"
              value={draft.groupName ?? ''}
              onChange={(e) => setDraft({ ...draft, groupName: e.target.value })}
              placeholder="如：亚太核心"
            />
            <FieldInput
              label="主机域名或 IP"
              mono
              value={draft.host}
              onChange={(e) => setDraft({ ...draft, host: e.target.value })}
              placeholder="1.1.1.1 或 hk.example.com"
            />
            <NumberField
              label="TCPing 端口"
              min={1}
              max={65535}
              value={draft.tcpPort}
              onChange={(v) => setDraft({ ...draft, tcpPort: v })}
            />
          </div>

          {isDraftHostPrivate && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[11.5px] text-amber-800 dark:border-amber-400/25 dark:bg-amber-500/10 dark:text-amber-300">
              <div className="flex min-w-0 flex-1 items-start gap-2">
                <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
                <span className="leading-snug">
                  检测到内网地址：服务器建议使用外网公网 IP 或域名，否则路由出口将显示为内网。
                </span>
              </div>
              {boundAgentPublicIp && (
                <Button
                  variant="secondary"
                  size="xs"
                  onClick={() => setDraft({ ...draft, host: boundAgentPublicIp })}
                >
                  <span>改用绑定主机外网 IP ({boundAgentPublicIp})</span>
                </Button>
              )}
            </div>
          )}

          <FieldInput
            label="可选 HTTP/HTTPS 探测 URL"
            mono
            value={draft.httpUrl ?? ''}
            onChange={(e) => setDraft({ ...draft, httpUrl: e.target.value })}
            placeholder="https://example.com/health（开启 HTTP 探测时生效）"
          />

          <div className="grid grid-cols-2 gap-3 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/65 p-3 dark:border-white/[0.07] dark:bg-[#18181C]/70">
            <ToggleSwitch
              label="TCPing 延迟"
              checked={draft.enableTcp}
              onChange={(v) => setDraft({ ...draft, enableTcp: v })}
            />
            <ToggleSwitch
              label="ICMP Ping / 丢包"
              checked={draft.enableIcmp}
              onChange={(v) => setDraft({ ...draft, enableIcmp: v })}
            />
            <ToggleSwitch
              label="周期 Traceroute"
              checked={draft.enableTrace}
              onChange={(v) => setDraft({ ...draft, enableTrace: v })}
            />
            <ToggleSwitch
              label="HTTP 状态探测"
              checked={draft.enableHttp}
              onChange={(v) => setDraft({ ...draft, enableHttp: v })}
            />
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <FieldSelect
              label="绑定目标机 Agent（可选）"
              value={draft.boundAgentId ?? ''}
              onChange={(v) => setDraft({ ...draft, boundAgentId: v })}
              options={[
                { value: '', label: '不绑定主机 Agent' },
                ...agentNodes.map((a) => ({
                  value: a.id,
                  label: `${a.name} (${a.status === 'online' ? '在线' : '离线'})`,
                })),
              ]}
            />
            <FieldInput
              label="标签（逗号分隔）"
              value={tagsText}
              onChange={(e) => setTagsText(e.target.value)}
              placeholder="核心, CN2 GIA"
            />
          </div>

          {/* Assigned Probes Selector */}
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
                分配探测节点（留空表示全部可用探针均探测此目标）
              </span>
              {draft.probeNodeIds.length > 0 && (
                <button
                  type="button"
                  onClick={() => setDraft({ ...draft, probeNodeIds: [] })}
                  className="cursor-pointer text-[11px] text-blue-600 hover:underline dark:text-blue-400"
                >
                  重置为全部探针
                </button>
              )}
            </div>
            <div className="grid grid-cols-2 gap-1.5">
              {probeNodes.map((p) => {
                const checked = draft.probeNodeIds.includes(p.id)
                return (
                  <div
                    key={p.id}
                    onClick={() => toggleProbeAssign(p.id)}
                    className="flex cursor-pointer items-center gap-2 rounded-lg border border-zinc-200/80 px-2.5 py-1.5 text-[12px] hover:bg-zinc-50 dark:border-white/[0.08] dark:hover:bg-white/[0.04]"
                  >
                    <CheckBox
                      checked={checked}
                      onToggle={() => toggleProbeAssign(p.id)}
                    />
                    <span className="truncate text-zinc-800 dark:text-zinc-200">
                      {p.name}
                    </span>
                  </div>
                )
              })}
            </div>
          </div>

          <div className="space-y-3 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/50 p-3 dark:border-white/[0.07] dark:bg-[#18181C]/60">
            <ToggleSwitch
              label="启用此监控目标"
              description="停用后将暂停对该目标的新采样，保留历史数据"
              checked={draft.enabled}
              onChange={(v) => setDraft({ ...draft, enabled: v })}
            />
            <div className="border-t border-zinc-200/70 pt-3 dark:border-white/[0.06]">
              <ToggleSwitch
                label="隐藏服务器（仅登录后可见）"
                description="开启后，未登录访客在路由拓扑、实时监控、汇报归档及实时流中均不可见此服务器；专属绑定的主机 Agent 也将同步隐藏，后台探测与告警不受影响"
                badge={
                  draft.hidden ? (
                    <Badge tone="violet" size="xs">
                      <Lock className="h-2.5 w-2.5" />
                      <span>仅登录可见</span>
                    </Badge>
                  ) : undefined
                }
                checked={Boolean(draft.hidden)}
                onChange={(v) => setDraft({ ...draft, hidden: v })}
              />
            </div>
          </div>
        </div>
      </ModalDialog>

      {/* Batch Import Modal */}
      <ModalDialog
        open={batchOpen}
        title="批量文本导入服务器"
        subtitle="每行一条，支持 host、host:port 或 名称,主机,端口,分组 格式"
        onClose={() => setBatchOpen(false)}
        footer={
          <>
            <Button variant="secondary" size="sm" onClick={() => setBatchOpen(false)}>
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={importing}
              onClick={() => void handleBatchImport()}
            >
              开始批量导入
            </Button>
          </>
        }
      >
        <div className="space-y-2.5">
          <textarea
            rows={9}
            value={batchText}
            onChange={(e) => setBatchText(e.target.value)}
            placeholder={`# 支持以下任意格式（# 开头为注释）\nCloudflare DNS,1.1.1.1,443,基础网络\nGoogle DNS,8.8.8.8,53,基础网络\nhk-edge.example.com:443\ntyo-node.example.com`}
            className="font-mono-code w-full rounded-xl border border-zinc-200/90 bg-white p-3 text-[12px] leading-relaxed text-zinc-900 outline-none focus:border-blue-500 focus:ring-2 focus:ring-blue-500/15 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100"
          />
          <p className="text-[11px] text-zinc-500 dark:text-zinc-400">
            导入的服务器默认开启 TCPing、ICMP 与周期 Traceroute，并自动下发给全部在线探针节点。
          </p>
          <div className="flex items-start gap-2 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-800 dark:border-amber-400/25 dark:bg-amber-500/10 dark:text-amber-300">
            <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" />
            <span className="leading-snug">
              建议优先填写外网公网 IP 或域名；若填写私有内网 IP，探测路由出口与归属地将仅识别为内网。
            </span>
          </div>
        </div>
      </ModalDialog>
    </div>
  )
}
