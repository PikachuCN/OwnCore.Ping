import { useEffect, useState } from 'react'
import {
  Bell,
  Edit3,
  Plus,
  RefreshCw,
  Send,
  Trash2,
} from 'lucide-react'
import { api } from '../../api/client'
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
import type { AlertChannel, AlertEvent, AlertRule } from '../../types/api'
import {
  extractErrorMessage,
  formatDateTime,
  getAlertEventMeta,
  getChannelTypeLabel,
  getRuleTypeLabel,
} from '../../utils/format'

interface AdminAlertsPageProps {
  onNotify: (
    type: 'info' | 'success' | 'warning' | 'error',
    title: string,
    detail?: string,
  ) => void
}

type AlertsSubTab = 'rules' | 'channels' | 'events'

const EMPTY_RULE: Omit<AlertRule, 'id' | 'createdAt' | 'updatedAt'> = {
  name: '',
  ruleType: 'outage',
  scope: {},
  threshold: 1,
  consecutive: 3,
  cooldownSec: 300,
  channelIds: [],
  notifyRecovery: true,
  enabled: true,
}

export function AdminAlertsPage({ onNotify }: AdminAlertsPageProps) {
  const [subTab, setSubTab] = useState<AlertsSubTab>('rules')
  const [rules, setRules] = useState<AlertRule[]>([])
  const [channels, setChannels] = useState<AlertChannel[]>([])
  const [events, setEvents] = useState<AlertEvent[]>([])
  const [loading, setLoading] = useState(true)

  // Rule modal
  const [ruleOpen, setRuleOpen] = useState(false)
  const [editingRuleId, setEditingRuleId] = useState<string | null>(null)
  const [ruleDraft, setRuleDraft] =
    useState<Omit<AlertRule, 'id' | 'createdAt' | 'updatedAt'>>(EMPTY_RULE)
  const [savingRule, setSavingRule] = useState(false)

  // Channel modal
  const [chOpen, setChOpen] = useState(false)
  const [editingChId, setEditingChId] = useState<string | null>(null)
  const [chName, setChName] = useState('')
  const [chType, setChType] = useState<AlertChannel['channelType']>('webhook')
  const [chEnabled, setChEnabled] = useState(true)
  const [chConfig, setChConfig] = useState<Record<string, unknown>>({})
  const [savingCh, setSavingCh] = useState(false)
  const [testingChId, setTestingChId] = useState<string | null>(null)

  const loadAll = async () => {
    try {
      const [r, c, e] = await Promise.all([
        api.listAlertRules(),
        api.listAlertChannels(),
        api.listAlertEvents(100),
      ])
      setRules(r)
      setChannels(c)
      setEvents(e)
    } catch (err) {
      onNotify('error', '加载告警中心数据失败', extractErrorMessage(err))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void loadAll()
  }, [])

  /* ------------------------------ Rule CRUD ------------------------------ */

  const openCreateRule = () => {
    setEditingRuleId(null)
    setRuleDraft({
      ...EMPTY_RULE,
      channelIds: channels.slice(0, 1).map((c) => c.id),
    })
    setRuleOpen(true)
  }

  const openEditRule = (rule: AlertRule) => {
    setEditingRuleId(rule.id)
    setRuleDraft({
      name: rule.name,
      ruleType: rule.ruleType,
      scope: rule.scope ?? {},
      threshold: rule.threshold,
      consecutive: rule.consecutive,
      cooldownSec: rule.cooldownSec,
      channelIds: rule.channelIds ?? [],
      notifyRecovery: rule.notifyRecovery,
      enabled: rule.enabled,
    })
    setRuleOpen(true)
  }

  const saveRule = async () => {
    if (!ruleDraft.name.trim()) {
      onNotify('warning', '请填写规则名称')
      return
    }
    setSavingRule(true)
    try {
      if (editingRuleId) {
        await api.updateAlertRule(editingRuleId, {
          ...ruleDraft,
          id: editingRuleId,
        })
        onNotify('success', '告警规则已更新')
      } else {
        await api.createAlertRule(ruleDraft)
        onNotify('success', '告警规则已创建')
      }
      setRuleOpen(false)
      await loadAll()
    } catch (err) {
      onNotify('error', '保存规则失败', extractErrorMessage(err))
    } finally {
      setSavingRule(false)
    }
  }

  const deleteRule = async (rule: AlertRule) => {
    if (!window.confirm(`确定删除告警规则「${rule.name}」？`)) return
    try {
      await api.deleteAlertRule(rule.id)
      onNotify('info', '已删除告警规则')
      await loadAll()
    } catch (err) {
      onNotify('error', '删除规则失败', extractErrorMessage(err))
    }
  }

  const toggleRuleChannel = (chId: string) => {
    const set = new Set(ruleDraft.channelIds)
    if (set.has(chId)) set.delete(chId)
    else set.add(chId)
    setRuleDraft({ ...ruleDraft, channelIds: Array.from(set) })
  }

  /* ----------------------------- Channel CRUD ---------------------------- */

  const defaultChannelConfig = (
    type: AlertChannel['channelType'],
  ): Record<string, unknown> => {
    if (type === 'smtp') {
      return { port: 465, useTls: true, startTls: false }
    }
    if (type === 'webhook') {
      return { method: 'POST' }
    }
    return {}
  }

  const openCreateChannel = () => {
    setEditingChId(null)
    setChName('')
    setChType('telegram')
    setChEnabled(true)
    setChConfig(defaultChannelConfig('telegram'))
    setChOpen(true)
  }

  const openEditChannel = (ch: AlertChannel) => {
    setEditingChId(ch.id)
    setChName(ch.name)
    setChType(ch.channelType)
    setChEnabled(ch.enabled)
    setChConfig({ ...defaultChannelConfig(ch.channelType), ...(ch.config ?? {}) })
    setChOpen(true)
  }

  const setCfgField = (key: string, val: unknown) => {
    setChConfig((prev) => ({ ...prev, [key]: val }))
  }

  const saveChannel = async () => {
    if (!chName.trim()) {
      onNotify('warning', '请填写通知渠道名称')
      return
    }
    setSavingCh(true)
    try {
      const normalizedConfig = {
        ...defaultChannelConfig(chType),
        ...chConfig,
      }
      const payload = {
        name: chName.trim(),
        channelType: chType,
        config: normalizedConfig,
        enabled: chEnabled,
      }
      if (editingChId) {
        await api.updateAlertChannel(editingChId, { ...payload, id: editingChId })
        onNotify('success', '通知渠道已更新')
      } else {
        await api.createAlertChannel(payload)
        onNotify('success', '通知渠道已创建')
      }
      setChOpen(false)
      await loadAll()
    } catch (err) {
      onNotify('error', '保存通知渠道失败', extractErrorMessage(err))
    } finally {
      setSavingCh(false)
    }
  }

  const deleteChannel = async (ch: AlertChannel) => {
    if (!window.confirm(`确定删除通知渠道「${ch.name}」？`)) return
    try {
      await api.deleteAlertChannel(ch.id)
      onNotify('info', '已删除通知渠道')
      await loadAll()
    } catch (err) {
      onNotify('error', '删除渠道失败', extractErrorMessage(err))
    }
  }

  const handleTestChannel = async (ch: AlertChannel) => {
    setTestingChId(ch.id)
    try {
      const res = await api.testAlertChannel(ch.id)
      onNotify('success', `测试通知已发送 · ${ch.name}`, res.message)
    } catch (err) {
      onNotify('error', `测试发送失败 · ${ch.name}`, extractErrorMessage(err))
    } finally {
      setTestingChId(null)
    }
  }

  return (
    <div className="page-enter space-y-4 pb-6">
      <PageHeader
        step="04"
        title="告警规则与多渠道通知"
        description="支持连续失败防抖、冷却静默与故障恢复通知，内置 Webhook / Telegram / 飞书 / 钉钉 / 企业微信 / SMTP 六类原生渠道"
        meta={
          <SegmentedControl<AlertsSubTab>
            size="sm"
            value={subTab}
            onChange={setSubTab}
            options={[
              { value: 'rules', label: '告警规则', badge: rules.length },
              { value: 'channels', label: '通知渠道', badge: channels.length },
              { value: 'events', label: '历史告警', badge: events.length },
            ]}
          />
        }
        actions={
          subTab === 'rules' ? (
            <Button variant="accent" size="sm" onClick={openCreateRule}>
              <Plus className="h-3.5 w-3.5" />
              <span>新增告警规则</span>
            </Button>
          ) : subTab === 'channels' ? (
            <Button variant="accent" size="sm" onClick={openCreateChannel}>
              <Plus className="h-3.5 w-3.5" />
              <span>新增通知渠道</span>
            </Button>
          ) : (
            <Button variant="secondary" size="sm" onClick={() => void loadAll()}>
              <RefreshCw className="h-3.5 w-3.5" />
              <span>刷新审计日志</span>
            </Button>
          )
        }
      />

      {loading ? (
        <div className="py-16 text-center text-xs text-zinc-400">加载中...</div>
      ) : subTab === 'rules' ? (
        <SurfaceCard padding="none" className="overflow-hidden">
          {rules.length === 0 ? (
            <div className="p-6">
              <EmptyState
                icon={<Bell className="h-5 w-5" />}
                title="尚未配置告警规则"
                description="添加离线、延迟超限、丢包、路由漂移、绕路或主机 CPU/内存/磁盘告警规则。"
                actions={
                  <Button variant="accent" size="sm" onClick={openCreateRule}>
                    <Plus className="h-3.5 w-3.5" />
                    <span>创建第一条规则</span>
                  </Button>
                }
              />
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[820px] border-collapse text-left text-xs">
                <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                  <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                    <th className="px-4 py-2">规则名称</th>
                    <th className="px-3 py-2">触发类型</th>
                    <th className="px-3 py-2">阈值 / 连续防抖</th>
                    <th className="px-3 py-2">冷却期 / 恢复通知</th>
                    <th className="px-3 py-2">关联渠道</th>
                    <th className="px-3 py-2">状态</th>
                    <th className="px-4 py-2 text-right">操作</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                  {rules.map((r) => (
                    <tr
                      key={r.id}
                      className="transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03]"
                    >
                      <td className="px-4 py-2.5 font-semibold text-zinc-900 dark:text-zinc-100">
                        {r.name}
                      </td>
                      <td className="px-3 py-2.5">
                        <Badge tone="accent" size="xs">
                          {getRuleTypeLabel(r.ruleType)}
                        </Badge>
                      </td>
                      <td className="num-tabular px-3 py-2.5 font-mono-code text-zinc-700 dark:text-zinc-200">
                        阈值 {r.threshold} · 连续 {r.consecutive} 次
                      </td>
                      <td className="num-tabular px-3 py-2.5 text-zinc-600 dark:text-zinc-300">
                        冷却 {r.cooldownSec}s · {r.notifyRecovery ? '恢复通知' : '仅告警'}
                      </td>
                      <td className="px-3 py-2.5">
                        <div className="flex flex-wrap gap-1">
                          {(r.channelIds ?? []).map((cid) => {
                            const ch = channels.find((c) => c.id === cid)
                            return (
                              <Badge key={cid} tone="neutral" size="xs">
                                {ch?.name ?? cid}
                              </Badge>
                            )
                          })}
                        </div>
                      </td>
                      <td className="px-3 py-2.5">
                        <Badge tone={r.enabled ? 'emerald' : 'neutral'} dot size="xs">
                          {r.enabled ? '启用' : '停用'}
                        </Badge>
                      </td>
                      <td className="px-4 py-2.5">
                        <div className="flex items-center justify-end gap-1">
                          <Button variant="ghost" size="xs" onClick={() => openEditRule(r)}>
                            <Edit3 className="h-3.5 w-3.5" />
                            <span>编辑</span>
                          </Button>
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => void deleteRule(r)}
                            className="text-rose-600 hover:bg-rose-500/10 dark:text-rose-400"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </SurfaceCard>
      ) : subTab === 'channels' ? (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          {channels.length === 0 ? (
            <div className="md:col-span-2">
              <EmptyState
                icon={<Send className="h-5 w-5" />}
                title="尚未配置通知渠道"
                description="新增 Telegram、飞书、钉钉、企业微信、SMTP 邮件或通用 Webhook 渠道并一键测试发送。"
                actions={
                  <Button variant="accent" size="sm" onClick={openCreateChannel}>
                    <Plus className="h-3.5 w-3.5" />
                    <span>新增通知渠道</span>
                  </Button>
                }
              />
            </div>
          ) : (
            channels.map((ch) => (
              <SurfaceCard key={ch.id} padding="md" className="flex flex-col gap-3">
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <div className="flex items-center gap-2">
                      <h3 className="text-[13.5px] font-semibold text-zinc-950 dark:text-zinc-50">
                        {ch.name}
                      </h3>
                      <Badge tone="accent" size="xs">
                        {getChannelTypeLabel(ch.channelType)}
                      </Badge>
                    </div>
                    <p className="mt-1 font-mono-code text-[11px] text-zinc-500 dark:text-zinc-400">
                      {String(
                        ch.config?.url ||
                          ch.config?.webhookUrl ||
                          ch.config?.chatId ||
                          ch.config?.host ||
                          '已配置参数',
                      )}
                    </p>
                  </div>
                  <Badge tone={ch.enabled ? 'emerald' : 'neutral'} dot size="xs">
                    {ch.enabled ? '启用' : '停用'}
                  </Badge>
                </div>

                <div className="flex items-center justify-end gap-1.5 border-t border-zinc-200/75 pt-2.5 dark:border-white/[0.06]">
                  <Button
                    variant="secondary"
                    size="xs"
                    loading={testingChId === ch.id}
                    onClick={() => void handleTestChannel(ch)}
                  >
                    {testingChId !== ch.id && <Send className="h-3 w-3" />}
                    <span>测试发送</span>
                  </Button>
                  <Button variant="ghost" size="xs" onClick={() => openEditChannel(ch)}>
                    <Edit3 className="h-3.5 w-3.5" />
                    <span>编辑</span>
                  </Button>
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => void deleteChannel(ch)}
                    className="text-rose-600 hover:bg-rose-500/10 dark:text-rose-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </div>
              </SurfaceCard>
            ))
          )}
        </div>
      ) : (
        <SurfaceCard padding="none" className="overflow-hidden">
          {events.length === 0 ? (
            <div className="py-12 text-center text-xs text-zinc-400">
              暂无历史告警记录
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[820px] border-collapse text-left text-xs">
                <thead className="bg-[#F4F4F6]/90 dark:bg-[#141418]/90">
                  <tr className="border-b border-zinc-200/80 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:text-zinc-400">
                    <th className="w-36 px-4 py-2">触发时间</th>
                    <th className="w-28 px-2 py-2">类型 / 级别</th>
                    <th className="w-44 px-2 py-2">目标 / 探针</th>
                    <th className="px-3 py-2">事件标题与详情</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
                  {events.map((ev, i) => {
                    const meta = getAlertEventMeta(ev.eventType, ev.severity)
                    return (
                      <tr key={ev.id ?? `${ev.tsUnix}-${i}`}>
                        <td className="num-tabular whitespace-nowrap px-4 py-2 font-mono-code text-[11px] text-zinc-500">
                          {formatDateTime(ev.tsUnix || ev.timestamp)}
                        </td>
                        <td className="px-2 py-2">
                          <Badge tone={meta.tone} dot size="xs">
                            {meta.label}
                          </Badge>
                        </td>
                        <td className="px-2 py-2">
                          <div className="font-medium text-zinc-900 dark:text-zinc-100">
                            {ev.targetName || ev.targetId || '—'}
                          </div>
                          {ev.probeNodeName && (
                            <div className="text-[10.5px] text-zinc-400">
                              {ev.probeNodeName}
                            </div>
                          )}
                        </td>
                        <td className="px-3 py-2">
                          <div className="font-medium text-zinc-800 dark:text-zinc-100">
                            {ev.title}
                          </div>
                          {ev.detail && (
                            <div className="mt-0.5 text-[11px] text-zinc-500 dark:text-zinc-400">
                              {ev.detail}
                            </div>
                          )}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </SurfaceCard>
      )}

      {/* Rule Modal */}
      <ModalDialog
        open={ruleOpen}
        title={editingRuleId ? '编辑告警规则' : '新增告警规则'}
        subtitle="配置触发条件、连续命中次数防抖与冷却静默期"
        onClose={() => setRuleOpen(false)}
        footer={
          <>
            <Button variant="secondary" size="sm" onClick={() => setRuleOpen(false)}>
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={savingRule}
              onClick={() => void saveRule()}
            >
              保存规则
            </Button>
          </>
        }
      >
        <div className="space-y-3.5">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <FieldInput
              label="规则名称"
              value={ruleDraft.name}
              onChange={(e) => setRuleDraft({ ...ruleDraft, name: e.target.value })}
              placeholder="如：核心节点高丢包告警"
            />
            <FieldSelect
              label="规则类型"
              value={ruleDraft.ruleType}
              onChange={(v) =>
                setRuleDraft({
                  ...ruleDraft,
                  ruleType: v as AlertRule['ruleType'],
                })
              }
              options={[
                { value: 'outage', label: '服务器离线' },
                { value: 'latency', label: '延迟超限 (ms)' },
                { value: 'loss', label: '丢包率超限 (%)' },
                { value: 'route_drift', label: '路由路径漂移' },
                { value: 'detour', label: '跨洲绕路警告' },
                { value: 'node_offline', label: '探针/Agent 离线' },
                { value: 'cpu', label: '主机 CPU 超限 (%)' },
                { value: 'mem', label: '主机内存超限 (%)' },
                { value: 'disk', label: '主机磁盘超限 (%)' },
              ]}
            />
          </div>

          <div className="grid grid-cols-3 gap-3">
            <NumberField
              label="触发阈值"
              value={ruleDraft.threshold}
              min={0}
              onChange={(v) => setRuleDraft({ ...ruleDraft, threshold: v })}
              hint="离线/绕路填 1；延迟填 ms；丢包/资源填 %"
            />
            <NumberField
              label="连续命中防抖"
              suffix="次"
              min={1}
              max={60}
              value={ruleDraft.consecutive}
              onChange={(v) => setRuleDraft({ ...ruleDraft, consecutive: v })}
            />
            <NumberField
              label="冷却静默期"
              suffix="秒"
              min={30}
              max={86400}
              value={ruleDraft.cooldownSec}
              onChange={(v) => setRuleDraft({ ...ruleDraft, cooldownSec: v })}
            />
          </div>

          <div className="space-y-1.5">
            <span className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
              关联通知渠道
            </span>
            {channels.length === 0 ? (
              <p className="text-[11.5px] text-zinc-400">
                请先在「通知渠道」中创建至少一个渠道
              </p>
            ) : (
              <div className="grid grid-cols-2 gap-1.5">
                {channels.map((ch) => {
                  const checked = ruleDraft.channelIds.includes(ch.id)
                  return (
                    <div
                      key={ch.id}
                      onClick={() => toggleRuleChannel(ch.id)}
                      className="flex cursor-pointer items-center gap-2 rounded-lg border border-zinc-200/80 px-2.5 py-1.5 text-[12px] hover:bg-zinc-50 dark:border-white/[0.08] dark:hover:bg-white/[0.04]"
                    >
                      <CheckBox
                        checked={checked}
                        onToggle={() => toggleRuleChannel(ch.id)}
                      />
                      <span className="truncate">{ch.name}</span>
                    </div>
                  )
                })}
              </div>
            )}
          </div>

          <div className="grid grid-cols-2 gap-3 rounded-xl border border-zinc-200/80 bg-[#F4F4F6]/65 p-3 dark:border-white/[0.07] dark:bg-[#18181C]/70">
            <ToggleSwitch
              label="发送故障恢复通知"
              checked={ruleDraft.notifyRecovery}
              onChange={(v) => setRuleDraft({ ...ruleDraft, notifyRecovery: v })}
            />
            <ToggleSwitch
              label="启用此规则"
              checked={ruleDraft.enabled}
              onChange={(v) => setRuleDraft({ ...ruleDraft, enabled: v })}
            />
          </div>
        </div>
      </ModalDialog>

      {/* Channel Modal */}
      <ModalDialog
        open={chOpen}
        title={editingChId ? '编辑通知渠道' : '新增通知渠道'}
        subtitle="支持 Webhook、Telegram、飞书、钉钉、企业微信与 SMTP 邮件"
        onClose={() => setChOpen(false)}
        footer={
          <>
            <Button variant="secondary" size="sm" onClick={() => setChOpen(false)}>
              取消
            </Button>
            <Button
              variant="accent"
              size="sm"
              loading={savingCh}
              onClick={() => void saveChannel()}
            >
              保存渠道
            </Button>
          </>
        }
      >
        <div className="space-y-3.5">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <FieldInput
              label="渠道名称"
              value={chName}
              onChange={(e) => setChName(e.target.value)}
              placeholder="如：运维值班群"
            />
            <FieldSelect
              label="通知类型"
              value={chType}
              onChange={(v) => {
                const nextType = v as AlertChannel['channelType']
                setChType(nextType)
                setChConfig(defaultChannelConfig(nextType))
              }}
              options={[
                { value: 'webhook', label: '通用 Webhook (自定义 JSON 模板)' },
                { value: 'telegram', label: 'Telegram Bot' },
                { value: 'feishu', label: '飞书自定义机器人' },
                { value: 'dingtalk', label: '钉钉自定义机器人' },
                { value: 'wecom', label: '企业微信机器人' },
                { value: 'smtp', label: 'SMTP 邮件通知' },
              ]}
            />
          </div>

          {chType === 'webhook' && (
            <div className="space-y-3">
              <FieldInput
                label="Webhook URL"
                mono
                value={String(chConfig.url ?? '')}
                onChange={(e) => setCfgField('url', e.target.value)}
                placeholder="https://hooks.example.com/alert"
              />
              <FieldInput
                label="HTTP Method（可选，默认 POST）"
                mono
                value={String(chConfig.method ?? 'POST')}
                onChange={(e) => setCfgField('method', e.target.value)}
              />
              <div className="flex flex-col gap-1">
                <label className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300">
                  自定义 JSON Body 模板（可选，支持 Go 模板变量如 {'{{.Title}}'} / {'{{.Detail}}'}）
                </label>
                <textarea
                  rows={4}
                  value={String(chConfig.bodyTemplate ?? '')}
                  onChange={(e) => setCfgField('bodyTemplate', e.target.value)}
                  placeholder='{"title":"{{.Title}}","detail":"{{.Detail}}","severity":"{{.Severity}}"}'
                  className="font-mono-code w-full rounded-lg border border-zinc-200/90 bg-white p-2.5 text-[12px] text-zinc-900 outline-none focus:border-blue-500 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100"
                />
              </div>
            </div>
          )}

          {chType === 'telegram' && (
            <div className="space-y-3">
              <FieldInput
                label="Bot Token"
                mono
                value={String(chConfig.botToken ?? '')}
                onChange={(e) => setCfgField('botToken', e.target.value)}
                placeholder="123456789:AAxxxxxx"
              />
              <FieldInput
                label="Chat ID"
                mono
                value={String(chConfig.chatId ?? '')}
                onChange={(e) => setCfgField('chatId', e.target.value)}
                placeholder="-1001234567890"
              />
              <FieldInput
                label="自定义 API 反代域名（可选）"
                mono
                value={String(chConfig.apiBase ?? '')}
                onChange={(e) => setCfgField('apiBase', e.target.value)}
                placeholder="https://api.telegram.org"
              />
            </div>
          )}

          {(chType === 'feishu' || chType === 'dingtalk') && (
            <div className="space-y-3">
              <FieldInput
                label="Webhook URL"
                mono
                value={String(chConfig.webhookUrl ?? '')}
                onChange={(e) => setCfgField('webhookUrl', e.target.value)}
                placeholder="https://open.feishu.cn/open-apis/bot/v2/hook/..."
              />
              <FieldInput
                label="加签密钥 Secret（可选）"
                mono
                value={String(chConfig.secret ?? '')}
                onChange={(e) => setCfgField('secret', e.target.value)}
                placeholder="开启签名校验时填写"
              />
            </div>
          )}

          {chType === 'wecom' && (
            <FieldInput
              label="企业微信机器人 Webhook URL"
              mono
              value={String(chConfig.webhookUrl ?? '')}
              onChange={(e) => setCfgField('webhookUrl', e.target.value)}
              placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..."
            />
          )}

          {chType === 'smtp' && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <FieldInput
                label="SMTP 服务器"
                mono
                value={String(chConfig.host ?? '')}
                onChange={(e) => setCfgField('host', e.target.value)}
                placeholder="smtp.example.com"
              />
              <NumberField
                label="端口"
                value={Number(chConfig.port ?? 465)}
                min={1}
                max={65535}
                onChange={(v) => setCfgField('port', v)}
              />
              <FieldInput
                label="认证账号"
                value={String(chConfig.username ?? '')}
                onChange={(e) => setCfgField('username', e.target.value)}
              />
              <FieldInput
                label="密码 / 授权码"
                type="password"
                value={String(chConfig.password ?? '')}
                onChange={(e) => setCfgField('password', e.target.value)}
              />
              <FieldInput
                label="发件人 From"
                value={String(chConfig.from ?? '')}
                onChange={(e) => setCfgField('from', e.target.value)}
                placeholder="alert@example.com"
              />
              <FieldInput
                label="收件人 To（多个逗号分隔）"
                value={String(chConfig.to ?? '')}
                onChange={(e) => setCfgField('to', e.target.value)}
                placeholder="ops@example.com"
              />
              <ToggleSwitch
                label="启用隐式 TLS (465)"
                checked={Boolean(chConfig.useTls ?? true)}
                onChange={(v) => setCfgField('useTls', v)}
              />
              <ToggleSwitch
                label="启用 STARTTLS (587)"
                checked={Boolean(chConfig.startTls ?? false)}
                onChange={(v) => setCfgField('startTls', v)}
              />
            </div>
          )}

          <ToggleSwitch
            label="启用此通知渠道"
            checked={chEnabled}
            onChange={setChEnabled}
          />
        </div>
      </ModalDialog>
    </div>
  )
}
