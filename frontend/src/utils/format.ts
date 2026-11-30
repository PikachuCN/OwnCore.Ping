import type { BadgeTone, SurfaceTone } from '../components/ui'

export function formatMs(ms?: number, decimals = 0): string {
  if (ms === undefined || ms === null || Number.isNaN(ms) || ms <= 0) return '—'
  if (decimals > 0 || ms < 10) {
    return `${ms.toFixed(1)} ms`
  }
  return `${Math.round(ms)} ms`
}

export function formatScore(score?: number): string {
  if (score === undefined || score === null || Number.isNaN(score) || score <= 0) return '—'
  return score.toFixed(1)
}

export function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = bytes
  let idx = 0
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024
    idx++
  }
  return `${v >= 100 ? v.toFixed(0) : v >= 10 ? v.toFixed(1) : v.toFixed(2)} ${units[idx]}`
}

export function formatBytesPerSec(bps?: number): string {
  if (!bps || bps <= 0) return '0 B/s'
  const units = ['B/s', 'KB/s', 'MB/s', 'GB/s']
  let v = bps
  let idx = 0
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024
    idx++
  }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[idx]}`
}

export function formatUptime(seconds?: number): string {
  const safe = Math.max(0, Math.floor(seconds ?? 0))
  if (safe === 0) return '—'
  const days = Math.floor(safe / 86400)
  const hours = Math.floor((safe % 86400) / 3600)
  const mins = Math.floor((safe % 3600) / 60)
  if (days > 0) return `${days} 天 ${hours} 小时`
  if (hours > 0) return `${hours} 小时 ${mins} 分`
  return `${Math.max(1, mins)} 分钟`
}

export function formatDateTime(input?: string | number): string {
  if (input === undefined || input === null || input === '') return '—'
  const d =
    typeof input === 'number'
      ? new Date(input > 1e12 ? input : input * 1000)
      : new Date(input)
  if (Number.isNaN(d.getTime())) return String(input)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function formatTimeAxis(tsUnixOrIso: number | string, range?: string): string {
  const d =
    typeof tsUnixOrIso === 'number'
      ? new Date(tsUnixOrIso > 1e12 ? tsUnixOrIso : tsUnixOrIso * 1000)
      : new Date(tsUnixOrIso)
  if (Number.isNaN(d.getTime())) return String(tsUnixOrIso)
  const pad = (n: number) => String(n).padStart(2, '0')
  if (range === '7d' || range === '14d' || range === '30d') {
    return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:00`
  }
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function formatRelativeTime(input?: string | number): string {
  if (!input) return '从未'
  const ms =
    typeof input === 'number'
      ? input > 1e12
        ? input
        : input * 1000
      : new Date(input).getTime()
  if (Number.isNaN(ms)) return '—'
  const diffSec = Math.max(0, Math.floor((Date.now() - ms) / 1000))
  if (diffSec < 10) return '刚刚'
  if (diffSec < 60) return `${diffSec} 秒前`
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`
  return `${Math.floor(diffSec / 86400)} 天前`
}

export function getLatencyColorClass(ms?: number): string {
  if (!ms || ms <= 0) return 'text-zinc-400 dark:text-zinc-500'
  if (ms <= 60) return 'text-emerald-600 dark:text-emerald-400'
  if (ms <= 130) return 'text-sky-600 dark:text-sky-400'
  if (ms <= 220) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

export function getScoreColorClass(score?: number): string {
  if (!score || score <= 0) return 'text-zinc-400 dark:text-zinc-500'
  if (score >= 85) return 'text-emerald-600 dark:text-emerald-400'
  if (score >= 70) return 'text-blue-600 dark:text-blue-400'
  if (score >= 50) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

export function getLossColorClass(loss?: number): string {
  if (loss === undefined || loss === null || Number.isNaN(loss)) return 'text-zinc-400'
  if (loss <= 0) return 'text-emerald-600 dark:text-emerald-400'
  if (loss <= 5) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

export function getUptimeColorClass(uptimePct?: number): string {
  if (uptimePct === undefined || uptimePct === null) {
    return 'text-zinc-400 dark:text-zinc-500'
  }
  if (uptimePct >= 99) return 'text-emerald-600 dark:text-emerald-400'
  if (uptimePct >= 95) return 'text-blue-600 dark:text-blue-400'
  if (uptimePct >= 88) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
}

export function getUsageBarClass(pct: number): string {
  if (pct >= 90) return 'bg-rose-500'
  if (pct >= 75) return 'bg-amber-500'
  if (pct >= 50) return 'bg-blue-500'
  return 'bg-emerald-500'
}

export function getUsageTextClass(pct: number): string {
  if (pct >= 90) return 'text-rose-600 dark:text-rose-400'
  if (pct >= 75) return 'text-amber-600 dark:text-amber-400'
  return 'text-zinc-700 dark:text-zinc-200'
}

export function extractErrorMessage(err: unknown): string {
  if (err instanceof Error && err.message) return err.message
  if (typeof err === 'string' && err.trim()) return err
  try {
    return JSON.stringify(err)
  } catch {
    return '未知错误'
  }
}

export interface CarrierStyle {
  badgeClass: string
  priority: number
}

export function getCarrierBadgeStyle(tag: string): CarrierStyle {
  const upper = tag.toUpperCase()
  if (upper.includes('CN2 GIA') || upper.includes('IPLC') || upper.includes('IEPL')) {
    return {
      badgeClass:
        'bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/35 ring-1 ring-inset ring-amber-400/20',
      priority: 1,
    }
  }
  if (upper.includes('CN2')) {
    return {
      badgeClass:
        'bg-yellow-500/15 text-yellow-700 dark:text-yellow-300 border-yellow-500/35',
      priority: 2,
    }
  }
  if (upper.includes('9929') || upper.includes('CUII')) {
    return {
      badgeClass:
        'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/35',
      priority: 2,
    }
  }
  if (upper.includes('CMIN2') || upper.includes('CMI')) {
    return {
      badgeClass:
        'bg-cyan-500/15 text-cyan-700 dark:text-cyan-300 border-cyan-500/35',
      priority: 2,
    }
  }
  if (
    upper.includes('NTT') ||
    upper.includes('IIJ') ||
    upper.includes('SOFTBANK') ||
    upper.includes('PCCW') ||
    upper.includes('HKT') ||
    upper.includes('HGC') ||
    upper.includes('CLOUDFLARE') ||
    upper.includes('AWS') ||
    upper.includes('GCP')
  ) {
    return {
      badgeClass:
        'bg-sky-500/12 text-sky-700 dark:text-sky-300 border-sky-500/30',
      priority: 3,
    }
  }
  if (upper.includes('163') || upper.includes('169') || upper.includes('CMNET')) {
    return {
      badgeClass:
        'bg-zinc-500/12 text-zinc-700 dark:text-zinc-300 border-zinc-400/30 dark:border-zinc-600/50',
      priority: 4,
    }
  }
  return {
    badgeClass:
      'bg-indigo-500/10 text-indigo-700 dark:text-indigo-300 border-indigo-500/25',
    priority: 5,
  }
}

export function isPremiumCarrier(tag: string): boolean {
  const u = tag.toUpperCase()
  return (
    u.includes('CN2') ||
    u.includes('9929') ||
    u.includes('CMIN2') ||
    u.includes('IPLC') ||
    u.includes('IEPL')
  )
}

export function getStabilityGradeMeta(grade?: string): {
  label: string
  short: string
  badgeTone: BadgeTone
  surfaceTone: SurfaceTone
  textClass: string
  barClass: string
  dotClass: string
} {
  switch (grade) {
    case 'excellent':
      return {
        label: '极佳稳定',
        short: '极佳',
        badgeTone: 'emerald',
        surfaceTone: 'success',
        textClass: 'text-emerald-600 dark:text-emerald-400',
        barClass: 'bg-emerald-500',
        dotClass: 'bg-emerald-500',
      }
    case 'good':
      return {
        label: '良好稳定',
        short: '良好',
        badgeTone: 'accent',
        surfaceTone: 'accent',
        textClass: 'text-blue-600 dark:text-blue-400',
        barClass: 'bg-blue-500',
        dotClass: 'bg-blue-500',
      }
    case 'fair':
      return {
        label: '存在波动',
        short: '波动',
        badgeTone: 'amber',
        surfaceTone: 'warning',
        textClass: 'text-amber-600 dark:text-amber-400',
        barClass: 'bg-amber-500',
        dotClass: 'bg-amber-500',
      }
    case 'poor':
    default:
      return {
        label: '不稳定',
        short: '不稳定',
        badgeTone: 'rose',
        surfaceTone: 'danger',
        textClass: 'text-rose-600 dark:text-rose-400',
        barClass: 'bg-rose-500',
        dotClass: 'bg-rose-500',
      }
  }
}

export function getAlertEventMeta(
  eventType: string,
  severity?: string,
): {
  label: string
  tone: BadgeTone
  dotClass: string
} {
  if (severity === 'resolved' || eventType === 'recovery') {
    return { label: '故障恢复', tone: 'emerald', dotClass: 'bg-emerald-500' }
  }
  switch (eventType) {
    case 'outage':
      return { label: '目标离线', tone: 'rose', dotClass: 'bg-rose-500' }
    case 'loss':
    case 'loss_spike':
      return {
        label: '丢包超限',
        tone: severity === 'critical' ? 'rose' : 'amber',
        dotClass: severity === 'critical' ? 'bg-rose-500' : 'bg-amber-500',
      }
    case 'latency':
    case 'latency_spike':
      return { label: '延迟超限', tone: 'amber', dotClass: 'bg-amber-500' }
    case 'route_drift':
    case 'route_change':
      return { label: '路由漂移', tone: 'violet', dotClass: 'bg-violet-500' }
    case 'detour':
      return { label: '跨洲绕路', tone: 'amber', dotClass: 'bg-amber-500' }
    case 'node_offline':
      return { label: '节点离线', tone: 'rose', dotClass: 'bg-rose-500' }
    case 'cpu':
      return { label: 'CPU 过高', tone: 'amber', dotClass: 'bg-amber-500' }
    case 'mem':
      return { label: '内存过高', tone: 'amber', dotClass: 'bg-amber-500' }
    case 'disk':
      return { label: '磁盘告警', tone: 'rose', dotClass: 'bg-rose-500' }
    default:
      return {
        label: severity === 'critical' ? '严重告警' : '运行事件',
        tone: severity === 'critical' ? 'rose' : severity === 'warn' ? 'amber' : 'neutral',
        dotClass:
          severity === 'critical'
            ? 'bg-rose-500'
            : severity === 'warn'
              ? 'bg-amber-500'
              : 'bg-zinc-400',
      }
  }
}

export function getNodeRoleLabel(role: string): string {
  switch (role) {
    case 'center':
      return '主控中心'
    case 'probe':
      return '远端探测点'
    case 'agent':
      return '目标机 Agent'
    case 'both':
      return '双向探针 + Agent'
    default:
      return role
  }
}

export function getChannelTypeLabel(channelType: string): string {
  switch (channelType) {
    case 'webhook':
      return '通用 Webhook'
    case 'telegram':
      return 'Telegram Bot'
    case 'feishu':
      return '飞书机器人'
    case 'dingtalk':
      return '钉钉机器人'
    case 'wecom':
      return '企业微信'
    case 'smtp':
      return 'SMTP 邮件'
    default:
      return channelType
  }
}

export function getRuleTypeLabel(ruleType: string): string {
  switch (ruleType) {
    case 'outage':
      return '服务器离线'
    case 'latency':
      return '延迟超限 (ms)'
    case 'loss':
      return '丢包率超限 (%)'
    case 'route_drift':
      return '路由路径漂移'
    case 'detour':
      return '跨洲绕路警告'
    case 'node_offline':
      return '探针/Agent 离线'
    case 'cpu':
      return '主机 CPU 超限 (%)'
    case 'mem':
      return '主机内存超限 (%)'
    case 'disk':
      return '主机磁盘超限 (%)'
    default:
      return ruleType
  }
}
