import { AlertTriangle, ChevronRight, Globe2, Route } from 'lucide-react'
import type { RouteHop } from '../types/api'
import {
  formatMs,
  getCarrierBadgeStyle,
  getLatencyColorClass,
} from '../utils/format'
import {
  getCountryNameZh,
  isUnknownCountryCode,
  localizeCountryCodesInText,
} from '../utils/geoCoords'
import { CountryBadge } from './CountryBadge'
import { usePrivacy } from '../utils/privacy'

interface RoutePathPillsProps {
  countryPath?: string[]
  carrierTags?: string[]
  primaryCarrier?: string
  isDetour?: boolean
  detourReason?: string
  compact?: boolean
}

export function RoutePathPills({
  countryPath,
  carrierTags,
  primaryCarrier,
  isDetour,
  detourReason,
  compact = false,
}: RoutePathPillsProps) {
  const path = (countryPath ?? []).filter((c) => !isUnknownCountryCode(c))
  const uniqueTags = Array.from(
    new Set(
      [...(primaryCarrier ? [primaryCarrier] : []), ...(carrierTags ?? [])].filter(
        Boolean,
      ),
    ),
  )

  return (
    <div className="flex flex-col gap-1.5">
      {path.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1">
          {path.map((code, idx) => (
            <span
              key={`${code}-${idx}`}
              className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap"
            >
              <CountryBadge code={code} labelMode="zh" size="xs" />
              {idx < path.length - 1 && (
                <ChevronRight className="h-3 w-3 shrink-0 text-zinc-400 dark:text-zinc-600" />
              )}
            </span>
          ))}
        </div>
      ) : (
        <span className="text-xs text-zinc-400 dark:text-zinc-500">
          未获取国家路径
        </span>
      )}

      {(uniqueTags.length > 0 || isDetour) && (
        <div className="flex flex-wrap items-center gap-1">
          {isDetour && (
            <span
              title={
                localizeCountryCodesInText(detourReason) ||
                '检测到路由存在跨洲/非最优绕路'
              }
              className="inline-flex items-center gap-1 rounded-md border border-rose-500/30 bg-rose-500/10 px-1.5 py-0.5 text-[10.5px] font-medium text-rose-700 dark:border-rose-400/25 dark:bg-rose-500/14 dark:text-rose-300"
            >
              <AlertTriangle className="h-3 w-3" />
              <span>绕路警告</span>
            </span>
          )}
          {(compact ? uniqueTags.slice(0, 3) : uniqueTags).map((tag) => {
            const style = getCarrierBadgeStyle(tag)
            return (
              <span
                key={tag}
                className={`inline-flex items-center rounded-md border px-1.5 py-0.5 text-[10.5px] font-medium ${style.badgeClass}`}
              >
                {tag}
              </span>
            )
          })}
          {compact && uniqueTags.length > 3 && (
            <span
              title={uniqueTags.slice(3).join(', ')}
              className="text-[10px] text-zinc-400 dark:text-zinc-500"
            >
              +{uniqueTags.length - 3}
            </span>
          )}
        </div>
      )}
    </div>
  )
}

interface TracerouteTableProps {
  hops?: RouteHop[]
  isDetour?: boolean
  detourReason?: string
  countryPath?: string[]
  carrierTags?: string[]
  primaryCarrier?: string
  emptyMessage?: string
}

export function TracerouteTable({
  hops,
  isDetour,
  detourReason,
  countryPath,
  carrierTags,
  primaryCarrier,
  emptyMessage = '暂无逐跳 Traceroute 数据，等待探针完成下一次周期路由追踪或在后台触发即时追踪。',
}: TracerouteTableProps) {
  const { maskIP } = usePrivacy()
  const list = hops ?? []
  const maxRtt = Math.max(
    1,
    ...list.filter((h) => !h.timeout && h.rttMs > 0).map((h) => h.rttMs),
  )

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs font-semibold text-zinc-800 dark:text-zinc-200">
          <Route className="h-4 w-4 text-blue-500" strokeWidth={1.75} />
          <span>逐跳 Traceroute 明细（共 {list.length} 跳）</span>
        </div>
        <RoutePathPills
          countryPath={countryPath}
          carrierTags={carrierTags}
          primaryCarrier={primaryCarrier}
          isDetour={isDetour}
          detourReason={detourReason}
        />
      </div>

      {isDetour && detourReason && (
        <div className="flex items-center gap-2 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:border-amber-400/25 dark:bg-amber-500/10 dark:text-amber-300">
          <AlertTriangle className="h-4 w-4 shrink-0" />
          <span>绕路分析：{localizeCountryCodesInText(detourReason)}</span>
        </div>
      )}

      {list.length === 0 ? (
        <div className="flex items-center gap-2 rounded-xl border border-dashed border-zinc-200/90 bg-zinc-50/70 px-4 py-6 text-xs text-zinc-500 dark:border-white/[0.08] dark:bg-[#18181C]/60 dark:text-zinc-400">
          <Globe2 className="h-4 w-4 shrink-0" />
          <span>{emptyMessage}</span>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-xl border border-zinc-200/90 bg-white dark:border-white/[0.08] dark:bg-[#141418]">
          <table className="w-full border-collapse text-left text-xs">
            <thead>
              <tr className="border-b border-zinc-200/80 bg-[#F4F4F6]/85 text-[11px] font-medium text-zinc-500 dark:border-white/[0.07] dark:bg-[#18181C] dark:text-zinc-400">
                <th className="whitespace-nowrap px-2.5 py-2">TTL</th>
                <th className="whitespace-nowrap px-2.5 py-2">路由节点 IP</th>
                <th className="whitespace-nowrap px-2.5 py-2">RTT 延迟</th>
                <th className="whitespace-nowrap px-2.5 py-2">国家 / 地区</th>
                <th className="whitespace-nowrap px-2.5 py-2">ASN</th>
                <th className="whitespace-nowrap px-2.5 py-2">运营商组织</th>
                <th className="whitespace-nowrap px-2.5 py-2">骨干线路</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-100 dark:divide-white/[0.05]">
              {list.map((hop) => {
                const barWidth =
                  !hop.timeout && hop.rttMs > 0
                    ? Math.max(6, Math.min(100, (hop.rttMs / maxRtt) * 100))
                    : 0
                return (
                  <tr
                    key={`${hop.ttl}-${hop.ip ?? 'timeout'}`}
                    className={`transition-colors hover:bg-zinc-50/90 dark:hover:bg-white/[0.03] ${
                      hop.timeout ? 'opacity-55' : ''
                    }`}
                  >
                    <td className="num-tabular whitespace-nowrap px-2.5 py-1.5 font-mono-code text-zinc-500 dark:text-zinc-400">
                      #{hop.ttl}
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-1.5 font-mono-code">
                      {hop.timeout ? (
                        <span className="text-zinc-400 dark:text-zinc-500">* 超时</span>
                      ) : (
                        <div className="inline-flex items-center gap-1.5">
                          <span className="text-zinc-800 dark:text-zinc-100">
                            {hop.ip ? maskIP(hop.ip) : '—'}
                          </span>
                          {hop.isPrivate && (
                            <span className="shrink-0 whitespace-nowrap rounded-md border border-zinc-200/80 bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-500 dark:border-white/[0.07] dark:bg-white/[0.06] dark:text-zinc-400">
                              私网
                            </span>
                          )}
                        </div>
                      )}
                    </td>
                    <td className="num-tabular whitespace-nowrap px-2.5 py-1.5">
                      {hop.timeout ? (
                        <span className="text-zinc-400 dark:text-zinc-500">—</span>
                      ) : (
                        <div className="inline-flex items-center gap-2">
                          <span
                            className={`w-14 font-medium ${getLatencyColorClass(hop.rttMs)}`}
                          >
                            {formatMs(hop.rttMs, 1)}
                          </span>
                          <div className="h-1.5 w-11 overflow-hidden rounded-full bg-zinc-200/80 dark:bg-white/[0.07]">
                            <div
                              className="h-full rounded-full bg-blue-500/80 transition-all duration-300"
                              style={{ width: `${barWidth}%` }}
                            />
                          </div>
                        </div>
                      )}
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-1.5">
                      {hop.timeout ? (
                        <span className="text-zinc-400 dark:text-zinc-500">—</span>
                      ) : hop.isPrivate ? (
                        <CountryBadge
                          fallbackName="内网"
                          labelMode="zh"
                          size="xs"
                        />
                      ) : hop.countryCode || hop.countryName ? (
                        (() => {
                          const countryLabel = getCountryNameZh(
                            hop.countryCode,
                            hop.countryName,
                          )
                          const cityLabel = (hop.city ?? '').trim()
                          const showCity =
                            Boolean(cityLabel) &&
                            cityLabel !== countryLabel &&
                            cityLabel !== `中国${countryLabel}`
                          return (
                            <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-zinc-700 dark:text-zinc-200">
                              <CountryBadge
                                code={hop.countryCode}
                                fallbackName={hop.countryName}
                                labelMode="zh"
                                size="xs"
                              />
                              {showCity && (
                                <span
                                  title={cityLabel}
                                  className="max-w-[180px] truncate text-[11.5px] text-zinc-600 dark:text-zinc-300"
                                >
                                  · {cityLabel}
                                </span>
                              )}
                            </span>
                          )
                        })()
                      ) : (
                        <CountryBadge
                          fallbackName="未识别"
                          labelMode="zh"
                          size="xs"
                        />
                      )}
                    </td>
                    <td className="num-tabular whitespace-nowrap px-2.5 py-1.5 font-mono-code text-zinc-600 dark:text-zinc-300">
                      {hop.asn ? `AS${hop.asn}` : '—'}
                    </td>
                    <td
                      title={hop.org || ''}
                      className="max-w-[155px] truncate px-2.5 py-1.5 text-zinc-600 dark:text-zinc-300"
                    >
                      {hop.org || '—'}
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-1.5">
                      {hop.carrierTag ? (
                        <span
                          className={`inline-flex whitespace-nowrap rounded-md border px-1.5 py-0.5 text-[10.5px] font-medium ${
                            getCarrierBadgeStyle(hop.carrierTag).badgeClass
                          }`}
                        >
                          {hop.carrierTag}
                        </span>
                      ) : (
                        <span className="text-zinc-400 dark:text-zinc-500">—</span>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
