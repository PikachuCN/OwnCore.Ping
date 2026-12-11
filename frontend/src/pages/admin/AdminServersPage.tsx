import { useEffect, useMemo, useState } from 'react'
import {
  AlertTriangle,
  CheckCircle2,
  Cpu,
  Edit3,
  Eye,
  Lock,
  PauseCircle,
  Plus,
  Route,
  Server,
  SlidersHorizontal,
  Tag,
  Trash2,
  Upload,
  X,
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
  cn,
} from '../../components/ui'
import type {
  MonitorNode,
  ServerBatchPatch,
  ServerTarget,
} from '../../types/api'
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

function parseTagList(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(/[,，]/)) {
    const clean = part.trim()
    if (!clean || seen.has(clean)) continue
    seen.add(clean)
    out.push(clean)
  }
  return out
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
type StatusFilter = 'all' | 'enabled' | 'disabled'
type TriState = 'keep' | 'on' | 'off'
type ProbeScopeMode = 'keep' | 'all' | 'custom'
type TagsBatchMode = 'keep' | 'add' | 'remove' | 'replace'
type QuickBatchAction =
  | null
  | 'enable'
  | 'disable'
  | 'public'
  | 'hidden'
  | 'trace'

interface BatchEditForm {
  applyGroup: boolean
  groupName: string
  applyTcpPort: boolean
  tcpPort: number
  enabled: TriState
  hidden: TriState
  enableTcp: TriState
  enableIcmp: TriState
  enableTrace: TriState
  enableHttp: TriState
  probeScope: ProbeScopeMode
  probeNodeIds: string[]
  tagsMode: TagsBatchMode
  tagsText: string
}

const UNGROUPED_FILTER_VALUE = '__ungrouped__'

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

const EMPTY_BATCH_EDIT: BatchEditForm = {
  applyGroup: false,
  groupName: '',
  applyTcpPort: false,
  tcpPort: 443,
  enabled: 'keep',
  hidden: 'keep',
  enableTcp: 'keep',
  enableIcmp: 'keep',
  enableTrace: 'keep',
  enableHttp: 'keep',
  probeScope: 'keep',
  probeNodeIds: [],
  tagsMode: 'keep',
  tagsText: '',
}

function buildBatchPatch(form: BatchEditForm): {
  patch: ServerBatchPatch
  changedCount: number
  parsedTags: string[]
} {
  const patch: ServerBatchPatch = {}
  let changedCount = 0

  if (form.applyGroup) {
    patch.groupName = form.groupName.trim()
    changedCount += 1
  }
  if (form.applyTcpPort) {
    patch.tcpPort = form.tcpPort
    changedCount += 1
  }
  if (form.enabled !== 'keep') {
    patch.enabled = form.enabled === 'on'
    changedCount += 1
  }
  if (form.hidden !== 'keep') {
    patch.hidden = form.hidden === 'on'
    changedCount += 1
  }
  if (form.enableTcp !== 'keep') {
    patch.enableTcp = form.enableTcp === 'on'
    changedCount += 1
  }
  if (form.enableIcmp !== 'keep') {
    patch.enableIcmp = form.enableIcmp === 'on'
    changedCount += 1
  }
  if (form.enableTrace !== 'keep') {
    patch.enableTrace = form.enableTrace === 'on'
    changedCount += 1
  }
  if (form.enableHttp !== 'keep') {
    patch.enableHttp = form.enableHttp === 'on'
    changedCount += 1
  }
  if (form.probeScope === 'all') {
    patch.setProbeNodeIds = true
    patch.probeNodeIds = []
    changedCount += 1
  } else if (form.probeScope === 'custom') {
    patch.setProbeNodeIds = true
    patch.probeNodeIds = [...form.probeNodeIds]
    changedCount += 1
  }

  const parsedTags = parseTagList(form.tagsText)
  if (form.tagsMode !== 'keep') {
    patch.tagsMode = form.tagsMode
    patch.tags = parsedTags
    changedCount += 1
  }

  return { patch, changedCount, parsedTags }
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
  const [groupFilter, setGroupFilter] = useState<string>('all')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')

  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set())
  const [lastSelectedId, setLastSelectedId] = useState<string | null>(null)

  const [editOpen, setEditOpen] = useState(false)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [draft, setDraft] =
    useState<Omit<ServerTarget, 'id' | 'createdAt' | 'updatedAt'>>(EMPTY_DRAFT)
  const [tagsText, setTagsText] = useState('')
  const [saving, setSaving] = useState(false)

  const [batchImportOpen, setBatchImportOpen] = useState(false)
  const [batchText, setBatchText] = useState('')
  const [importing, setImporting] = useState(false)

  const [batchAction, setBatchAction] = useState<QuickBatchAction>(null)
  const [batchEditOpen, setBatchEditOpen] = useState(false)
  const [batchEditForm, setBatchEditForm] =
    useState<BatchEditForm>(EMPTY_BATCH_EDIT)
  const [batchEditSaving, setBatchEditSaving] = useState(false)

  const [deleteTargets, setDeleteTargets] = useState<ServerTarget[]>([])
  const [deleting, setDeleting] = useState(false)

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
      const validSet = new Set(srvList.map((s) => s.id))
      setSelectedIds((prev) => {
        if (prev.size === 0) return prev
        const next = new Set<string>()
        for (const id of prev) {
          if (validSet.has(id)) next.add(id)
        }
        return next.size === prev.size ? prev : next
      })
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

  const { existingGroups, existingTags, groupFilterOptions } = useMemo(() => {
    const groupCounts = new Map<string, number>()
    const tagCounts = new Map<string, number>()
    let ungroupedCount = 0

    for (const s of servers) {
      const grp = (s.groupName ?? '').trim()
      if (grp) {
        groupCounts.set(grp, (groupCounts.get(grp) ?? 0) + 1)
      } else {
        ungroupedCount += 1
      }
      for (const t of s.tags ?? []) {
        const clean = t.trim()
        if (clean) {
          tagCounts.set(clean, (tagCounts.get(clean) ?? 0) + 1)
        }
      }
    }

    const sortedGroups = Array.from(groupCounts.entries()).sort(
      (a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )
    const sortedTags = Array.from(tagCounts.entries()).sort(
      (a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-Hans-CN'),
    )

    const options: Array<{ value: string; label: string; badge?: number }> = [
      { value: 'all', label: '全部分组', badge: servers.length },
      ...sortedGroups.map(([name, count]) => ({
        value: name,
        label: name,
        badge: count,
      })),
    ]
    if (ungroupedCount > 0) {
      options.push({
        value: UNGROUPED_FILTER_VALUE,
        label: '未分组',
        badge: ungroupedCount,
      })
    }

    return {
      existingGroups: sortedGroups.map(([name]) => name),
      existingTags: sortedTags.map(([name]) => name),
      groupFilterOptions: options,
    }
  }, [servers])

  useEffect(() => {
    if (
      groupFilter !== 'all' &&
      !groupFilterOptions.some((opt) => opt.value === groupFilter)
    ) {
      setGroupFilter('all')
    }
  }, [groupFilter, groupFilterOptions])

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

  const statusCounts = useMemo(() => {
    let enabled = 0
    for (const s of servers) {
      if (s.enabled) enabled += 1
    }
    return {
      all: servers.length,
      enabled,
      disabled: servers.length - enabled,
    }
  }, [servers])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return servers.filter((s) => {
      if (visibilityFilter === 'public' && s.hidden) return false
      if (visibilityFilter === 'hidden' && !s.hidden) return false
      if (statusFilter === 'enabled' && !s.enabled) return false
      if (statusFilter === 'disabled' && s.enabled) return false
      if (groupFilter === UNGROUPED_FILTER_VALUE) {
        if ((s.groupName ?? '').trim() !== '') return false
      } else if (groupFilter !== 'all') {
        if ((s.groupName ?? '').trim() !== groupFilter) return false
      }
      if (!q) return true
      return (
        s.name.toLowerCase().includes(q) ||
        s.host.toLowerCase().includes(q) ||
        maskHost(s.host).toLowerCase().includes(q) ||
        (s.groupName ?? '').toLowerCase().includes(q) ||
        (s.tags ?? []).some((t) => t.toLowerCase().includes(q))
      )
    })
  }, [servers, search, visibilityFilter, statusFilter, groupFilter, maskHost])

  const hasActiveFilter =
    search.trim() !== '' ||
    visibilityFilter !== 'all' ||
    groupFilter !== 'all' ||
    statusFilter !== 'all'

  const resetFilters = () => {
    setSearch('')
    setVisibilityFilter('all')
    setGroupFilter('all')
    setStatusFilter('all')
  }

  /* --------------------------- Selection State --------------------------- */

  const selectedServers = useMemo(
    () => servers.filter((s) => selectedIds.has(s.id)),
    [servers, selectedIds],
  )
  const selectedIdList = useMemo(
    () => selectedServers.map((s) => s.id),
    [selectedServers],
  )
  const selectedInFilteredCount = useMemo(() => {
    let count = 0
    for (const s of filtered) {
      if (selectedIds.has(s.id)) count += 1
    }
    return count
  }, [filtered, selectedIds])

  const allFilteredSelected =
    filtered.length > 0 && selectedInFilteredCount === filtered.length
  const someFilteredSelected =
    selectedInFilteredCount > 0 && !allFilteredSelected

  const allSelectedEnabled =
    selectedServers.length > 0 && selectedServers.every((s) => s.enabled)
  const allSelectedDisabled =
    selectedServers.length > 0 && selectedServers.every((s) => !s.enabled)
  const allSelectedHidden =
    selectedServers.length > 0 && selectedServers.every((s) => Boolean(s.hidden))
  const allSelectedPublic =
    selectedServers.length > 0 && selectedServers.every((s) => !s.hidden)

  const batchBusy = batchAction !== null || batchEditSaving || deleting

  const toggleSelectAllFiltered = () => {
    setSelectedIds((prev) => {
      const next = new Set(prev)
      if (allFilteredSelected) {
        for (const s of filtered) next.delete(s.id)
      } else {
        for (const s of filtered) next.add(s.id)
      }
      return next
    })
  }

  const selectAllServers = () => {
    setSelectedIds(new Set(servers.map((s) => s.id)))
  }

  const clearSelection = () => {
    setSelectedIds(new Set())
    setLastSelectedId(null)
  }

  const toggleRowSelection = (srvId: string, shiftKey: boolean) => {
    setSelectedIds((prev) => {
      const next = new Set(prev)
      const targetChecked = !prev.has(srvId)
      if (shiftKey && lastSelectedId) {
        const startIdx = filtered.findIndex((s) => s.id === lastSelectedId)
        const endIdx = filtered.findIndex((s) => s.id === srvId)
        if (startIdx >= 0 && endIdx >= 0) {
          const from = Math.min(startIdx, endIdx)
          const to = Math.max(startIdx, endIdx)
          for (let i = from; i <= to; i += 1) {
            const id = filtered[i].id
            if (targetChecked) next.add(id)
            else next.delete(id)
          }
          return next
        }
      }
      if (targetChecked) next.add(srvId)
      else next.delete(srvId)
      return next
    })
    setLastSelectedId(srvId)
  }

  /* --------------------------- Single CRUD Ops --------------------------- */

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
    const tags = parseTagList(tagsText)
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

  const openDeleteConfirm = (targets: ServerTarget[]) => {
    if (targets.length === 0) return
    setDeleteTargets(targets)
  }

  const handleConfirmDelete = async () => {
    if (deleteTargets.length === 0) return
    setDeleting(true)
    try {
      if (deleteTargets.length === 1) {
        const target = deleteTargets[0]
        await api.deleteServer(target.id)
        setSelectedIds((prev) => {
          if (!prev.has(target.id)) return prev
          const next = new Set(prev)
          next.delete(target.id)
          return next
        })
        onNotify('info', `已删除服务器「${target.name}」`)
      } else {
        const ids = deleteTargets.map((s) => s.id)
        const res = await api.batchDeleteServers(ids)
        const removedSet = new Set(res.deletedIds)
        setSelectedIds((prev) => {
          const next = new Set(prev)
          for (const id of removedSet) next.delete(id)
          return next
        })
        onNotify('info', `批量删除成功，已移除 ${res.count} 台服务器`)
      }
      setDeleteTargets([])
      await loadAll()
      onMutated()
    } catch (err) {
      onNotify(
        'error',
        deleteTargets.length > 1 ? '批量删除服务器失败' : '删除服务器失败',
        extractErrorMessage(err),
      )
    } finally {
      setDeleting(false)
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
      setBatchImportOpen(false)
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

  /* --------------------------- Batch Operations -------------------------- */

  const handleQuickBatchPatch = async (
    action: Exclude<QuickBatchAction, null | 'trace'>,
    patch: ServerBatchPatch,
    successLabel: string,
  ) => {
    if (selectedIdList.length === 0) return
    setBatchAction(action)
    try {
      const res = await api.batchUpdateServers(selectedIdList, patch)
      onNotify('success', `${successLabel}（共 ${res.count} 台）`)
      await loadAll()
      onMutated()
    } catch (err) {
      onNotify('error', '批量更新服务器失败', extractErrorMessage(err))
    } finally {
      setBatchAction(null)
    }
  }

  const handleBatchTrace = async () => {
    if (selectedIdList.length === 0) return
    setBatchAction('trace')
    try {
      const res = await api.batchTriggerServerTrace(selectedIdList)
      onNotify(
        'success',
        `已为 ${res.serverCount} 台服务器下发即时路由追踪`,
        `累计调度 ${res.dispatched} 次探针任务`,
      )
    } catch (err) {
      onNotify('error', '批量触发路由追踪失败', extractErrorMessage(err))
    } finally {
      setBatchAction(null)
    }
  }

  const openBatchEdit = () => {
    if (selectedServers.length === 0) return
    setBatchEditForm(EMPTY_BATCH_EDIT)
    setBatchEditOpen(true)
  }

  const batchPatchPreview = useMemo(
    () => buildBatchPatch(batchEditForm),
    [batchEditForm],
  )

  const toggleBatchProbeAssign = (probeId: string) => {
    setBatchEditForm((prev) => {
      const cur = new Set(prev.probeNodeIds)
      if (cur.has(probeId)) cur.delete(probeId)
      else cur.add(probeId)
      return { ...prev, probeNodeIds: Array.from(cur) }
    })
  }

  const appendTagToBatchInput = (tag: string) => {
    setBatchEditForm((prev) => {
      const cur = parseTagList(prev.tagsText)
      if (cur.includes(tag)) return prev
      return { ...prev, tagsText: [...cur, tag].join(', ') }
    })
  }

  const handleApplyBatchEdit = async () => {
    if (selectedIdList.length === 0) return
    const { patch, changedCount, parsedTags } = batchPatchPreview
    if (changedCount === 0) {
      onNotify('warning', '请至少选择一项需要批量修改的配置')
      return
    }
    if (
      batchEditForm.probeScope === 'custom' &&
      batchEditForm.probeNodeIds.length === 0
    ) {
      onNotify(
        'warning',
        '请至少勾选一个探测节点',
        '如需重置为全部可用探针，请切换上方选项为「全部可用探针」',
      )
      return
    }
    if (
      (batchEditForm.tagsMode === 'add' ||
        batchEditForm.tagsMode === 'remove') &&
      parsedTags.length === 0
    ) {
      onNotify('warning', '请填写至少一个需要追加或移除的标签')
      return
    }

    setBatchEditSaving(true)
    try {
      const res = await api.batchUpdateServers(selectedIdList, patch)
      onNotify(
        'success',
        `已批量更新 ${res.count} 台服务器配置`,
        `本次应用了 ${changedCount} 项变更`,
      )
      setBatchEditOpen(false)
      await loadAll()
      onMutated()
    } catch (err) {
      onNotify('error', '批量更新服务器失败', extractErrorMessage(err))
    } finally {
      setBatchEditSaving(false)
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
        description="维护全部探测目标的 TCP/ICMP/Traceroute/HTTP 开关、指定探针集合、目标机 Agent 绑定与批量管理"
        actions={
          <>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setBatchImportOpen(true)}
            >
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
        {/* Filter Toolbar */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 px-4 py-2.5 dark:border-white/[0.07]">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <SearchSuggestInput
              size="sm"
              value={search}
              onChange={setSearch}
              suggestions={searchSuggestions}
              storageKey="owncore-search-admin-servers"
              placeholder="搜索名称、主机、分组、标签..."
              ariaLabel="搜索被监控服务器"
              className="w-full min-w-[180px] sm:w-56"
            />
            <SegmentedControl<VisibilityFilter>
              size="xs"
              value={visibilityFilter}
              onChange={setVisibilityFilter}
              className="max-w-full overflow-x-auto"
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
            {groupFilterOptions.length > 1 && (
              <FieldSelect
                size="sm"
                value={groupFilter}
                onChange={setGroupFilter}
                options={groupFilterOptions}
                className="w-full sm:w-36"
              />
            )}
            <FieldSelect
              size="sm"
              value={statusFilter}
              onChange={(v) => setStatusFilter(v as StatusFilter)}
              options={[
                { value: 'all', label: '全部状态', badge: statusCounts.all },
                {
                  value: 'enabled',
                  label: '仅启用',
                  badge: statusCounts.enabled,
                },
                {
                  value: 'disabled',
                  label: '仅停用',
                  badge: statusCounts.disabled,
                },
              ]}
              className="w-full sm:w-32"
            />
          </div>

          <div className="flex items-center gap-2">
            {hasActiveFilter && (
              <Button variant="ghost" size="xs" onClick={resetFilters}>
                重置筛选
              </Button>
            )}
            <span className="num-tabular text-[11.5px] text-zinc-500 dark:text-zinc-400">
              {filtered.length !== servers.length
                ? `已筛 ${filtered.length} / ${servers.length} 台`
                : `共 ${servers.length} 台服务器`}
            </span>
          </div>
        </div>

        {/* Contextual Batch Management Bar */}
        {selectedServers.length > 0 && (
          <div
            role="region"
            aria-label="批量管理操作栏"
            className="flex flex-wrap items-center justify-between gap-2 border-b border-blue-500/20 bg-blue-50/75 px-4 py-2 dark:border-blue-400/20 dark:bg-blue-500/[0.08]"
          >
            <div className="flex min-w-0 flex-wrap items-center gap-2 text-[12px]">
              <span className="inline-flex items-center gap-1.5 whitespace-nowrap font-medium text-zinc-800 dark:text-zinc-100">
                <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-blue-500" />
                <span>已选</span>
                <span className="num-tabular font-semibold text-blue-700 dark:text-blue-300">
                  {selectedServers.length}
                </span>
                <span>台服务器</span>
              </span>
              {selectedServers.length > selectedInFilteredCount && (
                <span className="num-tabular text-[11px] text-zinc-500 dark:text-zinc-400">
                  （当前列表含 {selectedInFilteredCount} 台）
                </span>
              )}
              {allFilteredSelected && selectedServers.length < servers.length && (
                <button
                  type="button"
                  onClick={selectAllServers}
                  className="cursor-pointer text-[11.5px] font-medium text-blue-600 hover:underline dark:text-blue-400"
                >
                  全选全部 {servers.length} 台
                </button>
              )}
              <button
                type="button"
                onClick={clearSelection}
                className="inline-flex cursor-pointer items-center gap-0.5 text-[11.5px] text-zinc-500 transition-colors hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
              >
                <X className="h-3 w-3" />
                <span>清空选择</span>
              </button>
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              <Button
                variant="secondary"
                size="xs"
                disabled={batchBusy}
                onClick={openBatchEdit}
              >
                <SlidersHorizontal className="h-3.5 w-3.5" />
                <span>批量编辑</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                loading={batchAction === 'enable'}
                disabled={batchBusy || allSelectedEnabled}
                title={
                  allSelectedEnabled
                    ? '所选服务器均已处于启用状态'
                    : '批量启用所选服务器的监控采样'
                }
                onClick={() =>
                  void handleQuickBatchPatch(
                    'enable',
                    { enabled: true },
                    '已批量启用服务器',
                  )
                }
              >
                {batchAction !== 'enable' && (
                  <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
                )}
                <span>启用</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                loading={batchAction === 'disable'}
                disabled={batchBusy || allSelectedDisabled}
                title={
                  allSelectedDisabled
                    ? '所选服务器均已处于停用状态'
                    : '批量停用所选服务器的新采样（保留历史数据）'
                }
                onClick={() =>
                  void handleQuickBatchPatch(
                    'disable',
                    { enabled: false },
                    '已批量停用服务器',
                  )
                }
              >
                {batchAction !== 'disable' && (
                  <PauseCircle className="h-3.5 w-3.5 text-zinc-500 dark:text-zinc-400" />
                )}
                <span>停用</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                loading={batchAction === 'public'}
                disabled={batchBusy || allSelectedPublic}
                title={
                  allSelectedPublic
                    ? '所选服务器均已公开可见'
                    : '批量恢复为公开可见'
                }
                onClick={() =>
                  void handleQuickBatchPatch(
                    'public',
                    { hidden: false },
                    '已批量恢复公开可见',
                  )
                }
              >
                {batchAction !== 'public' && <Eye className="h-3.5 w-3.5" />}
                <span>公开</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                loading={batchAction === 'hidden'}
                disabled={batchBusy || allSelectedHidden}
                title={
                  allSelectedHidden
                    ? '所选服务器均已设为仅登录可见'
                    : '批量设为仅登录可见（对未登录访客隐藏）'
                }
                onClick={() =>
                  void handleQuickBatchPatch(
                    'hidden',
                    { hidden: true },
                    '已批量设为仅登录可见',
                  )
                }
              >
                {batchAction !== 'hidden' && (
                  <Lock className="h-3.5 w-3.5 text-violet-600 dark:text-violet-400" />
                )}
                <span>仅登录可见</span>
              </Button>
              <Button
                variant="secondary"
                size="xs"
                loading={batchAction === 'trace'}
                disabled={batchBusy}
                title="对所选服务器立即触发所有在线探针执行一次路由追踪"
                onClick={() => void handleBatchTrace()}
              >
                {batchAction !== 'trace' && <Route className="h-3.5 w-3.5" />}
                <span>即时追踪</span>
              </Button>

              <span className="mx-0.5 hidden h-4 w-px bg-zinc-300/80 sm:inline-block dark:bg-white/[0.12]" />

              <Button
                variant="danger"
                size="xs"
                disabled={batchBusy}
                onClick={() => openDeleteConfirm(selectedServers)}
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>批量删除 ({selectedServers.length})</span>
              </Button>
            </div>
          </div>
        )}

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
            <Button variant="ghost" size="xs" onClick={resetFilters}>
              重置筛选
            </Button>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[1080px] border-collapse text-left text-xs">
              <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                  <th className="w-10 py-2 pl-4 pr-1">
                    <div className="flex items-center">
                      <CheckBox
                        checked={allFilteredSelected}
                        indeterminate={someFilteredSelected}
                        onToggle={toggleSelectAllFiltered}
                        ariaLabel="全选或取消全选当前列表服务器"
                        title={
                          allFilteredSelected
                            ? '取消全选当前列表'
                            : '全选当前列表（按住 Shift 可连续多选）'
                        }
                      />
                    </div>
                  </th>
                  <th className="px-3 py-2">名称 / 分组</th>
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
                  const isSelected = selectedIds.has(srv.id)
                  const visibleTags = (srv.tags ?? []).slice(0, 2)
                  const extraTagCount = Math.max(
                    0,
                    (srv.tags ?? []).length - visibleTags.length,
                  )

                  return (
                    <tr
                      key={srv.id}
                      className={cn(
                        'transition-colors',
                        isSelected
                          ? 'bg-blue-500/[0.06] hover:bg-blue-500/[0.09] dark:bg-blue-500/[0.09] dark:hover:bg-blue-500/[0.13]'
                          : 'hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]',
                      )}
                    >
                      <td
                        onClick={(e) => toggleRowSelection(srv.id, e.shiftKey)}
                        className="w-10 cursor-pointer py-2.5 pl-4 pr-1 align-middle"
                      >
                        <div className="flex items-center">
                          <CheckBox
                            checked={isSelected}
                            onToggle={(e) =>
                              toggleRowSelection(srv.id, e.shiftKey)
                            }
                            ariaLabel={`选择服务器 ${srv.name}`}
                          />
                        </div>
                      </td>
                      <td className="px-3 py-2.5">
                        <div className="font-semibold text-zinc-900 dark:text-zinc-100">
                          {srv.name}
                        </div>
                        {(srv.groupName || visibleTags.length > 0) && (
                          <div className="mt-0.5 flex flex-wrap items-center gap-1">
                            {srv.groupName && (
                              <span className="text-[10.5px] text-zinc-400">
                                {srv.groupName}
                              </span>
                            )}
                            {visibleTags.map((tag) => (
                              <span
                                key={tag}
                                className="inline-flex items-center rounded border border-zinc-200/80 bg-zinc-100/80 px-1 py-[1px] text-[9.5px] text-zinc-500 dark:border-white/[0.07] dark:bg-white/[0.05] dark:text-zinc-400"
                              >
                                {tag}
                              </span>
                            ))}
                            {extraTagCount > 0 && (
                              <span
                                title={(srv.tags ?? []).join(', ')}
                                className="num-tabular text-[9.5px] text-zinc-400"
                              >
                                +{extraTagCount}
                              </span>
                            )}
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
                        <Badge
                          tone={srv.enabled ? 'emerald' : 'neutral'}
                          dot
                          size="xs"
                        >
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
                            {tracingId !== srv.id && (
                              <Route className="h-3.5 w-3.5" />
                            )}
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
                            aria-label={`删除服务器 ${srv.name}`}
                            title="删除服务器"
                            onClick={() => openDeleteConfirm([srv])}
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
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setEditOpen(false)}
            >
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
              onChange={(e) =>
                setDraft({ ...draft, groupName: e.target.value })
              }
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
                  检测到内网地址：服务器建议使用外网公网 IP
                  或域名，否则路由出口将显示为内网。
                </span>
              </div>
              {boundAgentPublicIp && (
                <Button
                  variant="secondary"
                  size="xs"
                  onClick={() =>
                    setDraft({ ...draft, host: boundAgentPublicIp })
                  }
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

      {/* Batch Edit / Manage Modal */}
      <ModalDialog
        open={batchEditOpen}
        title="批量管理服务器配置"
        subtitle={`将统一修改已选中的 ${selectedServers.length} 台服务器，保持不变的字段不会被改动`}
        maxWidthClass="max-w-2xl"
        onClose={() => {
          if (!batchEditSaving) setBatchEditOpen(false)
        }}
        footer={
          <>
            <span className="num-tabular mr-auto text-[11.5px] text-zinc-500 dark:text-zinc-400">
              {batchPatchPreview.changedCount > 0
                ? `已配置 ${batchPatchPreview.changedCount} 项批量变更`
                : '请至少修改一项配置'}
            </span>
            <Button
              variant="secondary"
              size="sm"
              disabled={batchEditSaving}
              onClick={() => setBatchEditOpen(false)}
            >
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={batchEditSaving}
              disabled={batchPatchPreview.changedCount === 0}
              onClick={() => void handleApplyBatchEdit()}
            >
              应用到 {selectedServers.length} 台服务器
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          {/* Selected Targets Preview Strip */}
          <div className="rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/65 px-3 py-2.5 dark:border-white/[0.07] dark:bg-[#18181C]/70">
            <div className="mb-1.5 flex items-center justify-between text-[11px] font-medium text-zinc-500 dark:text-zinc-400">
              <span>生效目标范围</span>
              <span className="num-tabular">共 {selectedServers.length} 台</span>
            </div>
            <div className="flex max-h-20 flex-wrap gap-1.5 overflow-y-auto">
              {selectedServers.slice(0, 12).map((srv) => (
                <Badge key={srv.id} tone="neutral" size="xs">
                  <span className="max-w-[160px] truncate">{srv.name}</span>
                </Badge>
              ))}
              {selectedServers.length > 12 && (
                <Badge tone="accent" size="xs">
                  +{selectedServers.length - 12} 台
                </Badge>
              )}
            </div>
          </div>

          {/* Group & Port */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-2 rounded-xl border border-zinc-200/80 p-3 dark:border-white/[0.08]">
              <div
                onClick={() =>
                  setBatchEditForm((prev) => ({
                    ...prev,
                    applyGroup: !prev.applyGroup,
                  }))
                }
                className="flex cursor-pointer items-center gap-2"
              >
                <CheckBox
                  checked={batchEditForm.applyGroup}
                  onToggle={() =>
                    setBatchEditForm((prev) => ({
                      ...prev,
                      applyGroup: !prev.applyGroup,
                    }))
                  }
                  ariaLabel="启用批量修改分组"
                />
                <span className="text-[12px] font-medium text-zinc-800 dark:text-zinc-100">
                  修改分组名称
                </span>
              </div>
              <FieldInput
                disabled={!batchEditForm.applyGroup}
                value={batchEditForm.groupName}
                onChange={(e) =>
                  setBatchEditForm((prev) => ({
                    ...prev,
                    groupName: e.target.value,
                  }))
                }
                placeholder="输入新分组名称（留空则清空分组）"
              />
              {existingGroups.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {existingGroups.slice(0, 6).map((grp) => (
                    <button
                      key={grp}
                      type="button"
                      onClick={() =>
                        setBatchEditForm((prev) => ({
                          ...prev,
                          applyGroup: true,
                          groupName: grp,
                        }))
                      }
                      className="cursor-pointer rounded-md border border-zinc-200/80 bg-zinc-50 px-1.5 py-0.5 text-[10.5px] text-zinc-600 transition-colors hover:border-blue-500/40 hover:text-blue-600 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-zinc-300 dark:hover:border-blue-400/40 dark:hover:text-blue-300"
                    >
                      {grp}
                    </button>
                  ))}
                </div>
              )}
            </div>

            <div className="space-y-2 rounded-xl border border-zinc-200/80 p-3 dark:border-white/[0.08]">
              <div
                onClick={() =>
                  setBatchEditForm((prev) => ({
                    ...prev,
                    applyTcpPort: !prev.applyTcpPort,
                  }))
                }
                className="flex cursor-pointer items-center gap-2"
              >
                <CheckBox
                  checked={batchEditForm.applyTcpPort}
                  onToggle={() =>
                    setBatchEditForm((prev) => ({
                      ...prev,
                      applyTcpPort: !prev.applyTcpPort,
                    }))
                  }
                  ariaLabel="启用批量修改 TCPing 端口"
                />
                <span className="text-[12px] font-medium text-zinc-800 dark:text-zinc-100">
                  修改 TCPing 端口
                </span>
              </div>
              <NumberField
                disabled={!batchEditForm.applyTcpPort}
                min={1}
                max={65535}
                value={batchEditForm.tcpPort}
                onChange={(v) =>
                  setBatchEditForm((prev) => ({ ...prev, tcpPort: v }))
                }
                hint="统一调整所选服务器的 TCP 探测端口（1-65535）"
              />
            </div>
          </div>

          {/* Status & Visibility */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1.5 rounded-xl border border-zinc-200/80 p-3 dark:border-white/[0.08]">
              <span className="text-[12px] font-medium text-zinc-800 dark:text-zinc-100">
                监控状态
              </span>
              <SegmentedControl<TriState>
                size="xs"
                fullWidth
                value={batchEditForm.enabled}
                onChange={(v) =>
                  setBatchEditForm((prev) => ({ ...prev, enabled: v }))
                }
                options={[
                  { value: 'keep', label: '保持不变' },
                  { value: 'on', label: '批量启用' },
                  { value: 'off', label: '批量停用' },
                ]}
              />
            </div>

            <div className="space-y-1.5 rounded-xl border border-zinc-200/80 p-3 dark:border-white/[0.08]">
              <span className="text-[12px] font-medium text-zinc-800 dark:text-zinc-100">
                前台可见性
              </span>
              <SegmentedControl<TriState>
                size="xs"
                fullWidth
                value={batchEditForm.hidden}
                onChange={(v) =>
                  setBatchEditForm((prev) => ({ ...prev, hidden: v }))
                }
                options={[
                  { value: 'keep', label: '保持不变' },
                  { value: 'off', label: '公开可见' },
                  { value: 'on', label: '仅登录可见' },
                ]}
              />
            </div>
          </div>

          {/* Probe Capabilities Tri-state */}
          <div className="space-y-2.5 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/50 p-3 dark:border-white/[0.07] dark:bg-[#18181C]/60">
            <div className="text-[12px] font-medium text-zinc-800 dark:text-zinc-100">
              探测能力开关
            </div>
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              {(
                [
                  ['enableTcp', 'TCPing 延迟'],
                  ['enableIcmp', 'ICMP Ping / 丢包'],
                  ['enableTrace', '周期 Traceroute'],
                  ['enableHttp', 'HTTP 状态探测'],
                ] as const
              ).map(([field, label]) => (
                <div
                  key={field}
                  className="flex items-center justify-between gap-2 rounded-lg border border-zinc-200/75 bg-white/80 px-2.5 py-2 dark:border-white/[0.07] dark:bg-[#111114]/80"
                >
                  <span className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-200">
                    {label}
                  </span>
                  <SegmentedControl<TriState>
                    size="xs"
                    value={batchEditForm[field]}
                    onChange={(v) =>
                      setBatchEditForm((prev) => ({ ...prev, [field]: v }))
                    }
                    options={[
                      { value: 'keep', label: '不变' },
                      { value: 'on', label: '开启' },
                      { value: 'off', label: '关闭' },
                    ]}
                  />
                </div>
              ))}
            </div>
          </div>

          {/* Assigned Probes Batch Scope */}
          <div className="space-y-2 rounded-xl border border-zinc-200/80 p-3 dark:border-white/[0.08]">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[12px] font-medium text-zinc-800 dark:text-zinc-100">
                分配探测节点
              </span>
              <SegmentedControl<ProbeScopeMode>
                size="xs"
                value={batchEditForm.probeScope}
                onChange={(v) =>
                  setBatchEditForm((prev) => ({ ...prev, probeScope: v }))
                }
                options={[
                  { value: 'keep', label: '保持不变' },
                  { value: 'all', label: '全部可用探针' },
                  { value: 'custom', label: '指定探测节点' },
                ]}
              />
            </div>

            {batchEditForm.probeScope === 'custom' && (
              <div className="grid grid-cols-2 gap-1.5 pt-1">
                {probeNodes.map((p) => {
                  const checked = batchEditForm.probeNodeIds.includes(p.id)
                  return (
                    <div
                      key={p.id}
                      onClick={() => toggleBatchProbeAssign(p.id)}
                      className="flex cursor-pointer items-center gap-2 rounded-lg border border-zinc-200/80 px-2.5 py-1.5 text-[12px] hover:bg-zinc-50 dark:border-white/[0.08] dark:hover:bg-white/[0.04]"
                    >
                      <CheckBox
                        checked={checked}
                        onToggle={() => toggleBatchProbeAssign(p.id)}
                      />
                      <span className="truncate text-zinc-800 dark:text-zinc-200">
                        {p.name}
                      </span>
                    </div>
                  )
                })}
              </div>
            )}
          </div>

          {/* Tags Batch Operation */}
          <div className="space-y-2 rounded-xl border border-zinc-200/80 p-3 dark:border-white/[0.08]">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 text-[12px] font-medium text-zinc-800 dark:text-zinc-100">
                <Tag className="h-3.5 w-3.5 text-zinc-400" />
                <span>标签批量调整</span>
              </span>
              <SegmentedControl<TagsBatchMode>
                size="xs"
                value={batchEditForm.tagsMode}
                onChange={(v) =>
                  setBatchEditForm((prev) => ({ ...prev, tagsMode: v }))
                }
                options={[
                  { value: 'keep', label: '保持不变' },
                  { value: 'add', label: '追加' },
                  { value: 'remove', label: '移除' },
                  { value: 'replace', label: '覆盖替换' },
                ]}
              />
            </div>

            {batchEditForm.tagsMode !== 'keep' && (
              <div className="space-y-2 pt-1">
                <FieldInput
                  value={batchEditForm.tagsText}
                  onChange={(e) =>
                    setBatchEditForm((prev) => ({
                      ...prev,
                      tagsText: e.target.value,
                    }))
                  }
                  placeholder="多个标签以逗号分隔，如：主力, CN2 GIA"
                  hint={
                    batchEditForm.tagsMode === 'replace'
                      ? '将使用上方标签替换原标签；留空并应用会清空所选服务器的全部标签'
                      : batchEditForm.tagsMode === 'add'
                        ? '保留已有标签并追加新标签（自动去重）'
                        : '从所选服务器中移除匹配的标签'
                  }
                />
                {existingTags.length > 0 && (
                  <div className="flex flex-wrap gap-1">
                    {existingTags.slice(0, 10).map((tag) => (
                      <button
                        key={tag}
                        type="button"
                        onClick={() => appendTagToBatchInput(tag)}
                        className="cursor-pointer rounded-md border border-zinc-200/80 bg-zinc-50 px-1.5 py-0.5 text-[10.5px] text-zinc-600 transition-colors hover:border-blue-500/40 hover:text-blue-600 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-zinc-300 dark:hover:border-blue-400/40 dark:hover:text-blue-300"
                      >
                        + {tag}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      </ModalDialog>

      {/* Unified Delete / Batch Delete Confirmation Modal */}
      <ModalDialog
        open={deleteTargets.length > 0}
        title={
          deleteTargets.length > 1
            ? `确认批量删除 ${deleteTargets.length} 台服务器`
            : '确认删除服务器'
        }
        subtitle="删除操作不可恢复，请核对待移除的目标服务器列表"
        maxWidthClass="max-w-lg"
        onClose={() => {
          if (!deleting) setDeleteTargets([])
        }}
        footer={
          <>
            <Button
              variant="secondary"
              size="sm"
              disabled={deleting}
              onClick={() => setDeleteTargets([])}
            >
              取消
            </Button>
            <Button
              variant="danger"
              size="sm"
              loading={deleting}
              onClick={() => void handleConfirmDelete()}
            >
              <Trash2 className="h-3.5 w-3.5" />
              <span>
                {deleteTargets.length > 1
                  ? `确认删除 ${deleteTargets.length} 台服务器`
                  : '确认删除'}
              </span>
            </Button>
          </>
        }
      >
        <div className="space-y-3">
          <div className="flex items-start gap-2.5 rounded-xl border border-rose-500/25 bg-rose-500/10 px-3.5 py-2.5 text-[12px] text-rose-800 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-200">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-600 dark:text-rose-400" />
            <p className="leading-relaxed">
              确认后将永久移除
              {deleteTargets.length > 1
                ? `以下 ${deleteTargets.length} 台服务器`
                : '该服务器'}
              的监控配置，并同步清理关联的历史延迟采样、聚合指标与路由追踪快照。
            </p>
          </div>

          <div className="max-h-56 divide-y divide-zinc-100 overflow-y-auto rounded-xl border border-zinc-200/80 dark:divide-white/[0.06] dark:border-white/[0.08]">
            {deleteTargets.map((srv) => (
              <div
                key={srv.id}
                className="flex items-center justify-between gap-3 px-3 py-2 text-[12px]"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate font-semibold text-zinc-900 dark:text-zinc-100">
                      {srv.name}
                    </span>
                    {srv.groupName && (
                      <span className="shrink-0 text-[10.5px] text-zinc-400">
                        {srv.groupName}
                      </span>
                    )}
                  </div>
                  <div className="font-mono-code truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                    {srv.host}:{srv.tcpPort}
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  {srv.hidden && (
                    <Badge tone="violet" size="xs">
                      仅登录可见
                    </Badge>
                  )}
                  <Badge tone={srv.enabled ? 'emerald' : 'neutral'} size="xs">
                    {srv.enabled ? '启用' : '停用'}
                  </Badge>
                </div>
              </div>
            ))}
          </div>
        </div>
      </ModalDialog>

      {/* Batch Import Modal */}
      <ModalDialog
        open={batchImportOpen}
        title="批量文本导入服务器"
        subtitle="每行一条，支持 host、host:port 或 名称,主机,端口,分组 格式"
        onClose={() => setBatchImportOpen(false)}
        footer={
          <>
            <Button
              variant="secondary"
              size="sm"
              onClick={() => setBatchImportOpen(false)}
            >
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
