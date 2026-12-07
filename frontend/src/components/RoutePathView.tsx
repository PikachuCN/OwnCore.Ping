import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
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
  rightSlot?: ReactNode
}

type PathRenderItem =
  | { kind: 'country'; code: string; key: string }
  | { kind: 'ellipsis'; hiddenCount: number; hiddenTitle: string; key: string }

function estimateTextWidth(text: string, fontSize: number): number {
  let width = 0
  for (const ch of text) {
    const code = ch.codePointAt(0) ?? 0
    width += code > 0x2e7f ? fontSize * 1.04 : fontSize * 0.64
  }
  return width
}

function estimateCountryPillWidth(code: string): number {
  const label = getCountryNameZh(code)
  // px-1.5 (12px) + 2px border + 3px buffer
  return Math.ceil(estimateTextWidth(label, 10.5)) + 17
}

function estimateCarrierTagWidth(tag: string): number {
  // px-1.5 (12px) + 2px border + 3px buffer
  return Math.ceil(estimateTextWidth(tag, 10.5)) + 17
}

const PATH_SEPARATOR_WIDTH = 16
const PATH_ELLIPSIS_WIDTH = 24
const DETOUR_BADGE_WIDTH = 76
const OVERFLOW_BADGE_WIDTH = 28
const TAG_GAP_WIDTH = 4

export function RoutePathPills({
  countryPath,
  carrierTags,
  primaryCarrier,
  isDetour,
  detourReason,
  compact = false,
  rightSlot,
}: RoutePathPillsProps) {
  const path = useMemo(
    () => (countryPath ?? []).filter((c) => !isUnknownCountryCode(c)),
    [countryPath],
  )
  const uniqueTags = useMemo(
    () =>
      Array.from(
        new Set(
          [...(primaryCarrier ? [primaryCarrier] : []), ...(carrierTags ?? [])].filter(
            Boolean,
          ),
        ),
      ),
    [primaryCarrier, carrierTags],
  )

  const pathRowRef = useRef<HTMLDivElement | null>(null)
  const tagRowRef = useRef<HTMLDivElement | null>(null)
  const [pathRowWidth, setPathRowWidth] = useState(0)
  const [tagRowWidth, setTagRowWidth] = useState(0)

  useLayoutEffect(() => {
    if (!compact) return
    const pathEl = pathRowRef.current
    const tagEl = tagRowRef.current

    const syncWidths = () => {
      if (pathEl) {
        const w = Math.floor(pathEl.clientWidth)
        if (w > 0) setPathRowWidth((prev) => (prev === w ? prev : w))
      }
      if (tagEl) {
        const w = Math.floor(tagEl.clientWidth)
        if (w > 0) setTagRowWidth((prev) => (prev === w ? prev : w))
      }
    }

    syncWidths()

    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(syncWidths)
    if (pathEl) observer.observe(pathEl)
    if (tagEl) observer.observe(tagEl)
    return () => observer.disconnect()
  }, [compact, path.length, uniqueTags.length, Boolean(isDetour), Boolean(rightSlot)])

  const fullPathLabel = useMemo(
    () => path.map((code) => getCountryNameZh(code)).join(' → '),
    [path],
  )

  const compactPathItems = useMemo<PathRenderItem[]>(() => {
    if (!compact || path.length === 0) return []
    const avail = pathRowWidth > 0 ? pathRowWidth : 240
    const widths = path.map(estimateCountryPillWidth)
    const fullWidth =
      widths.reduce((acc, w) => acc + w, 0) +
      Math.max(0, path.length - 1) * PATH_SEPARATOR_WIDTH

    if (path.length <= 2 || fullWidth <= avail) {
      return path.map((code, idx) => ({
        kind: 'country',
        code,
        key: `${code}-${idx}`,
      }))
    }

    const lastIdx = path.length - 1
    const lastWidth = widths[lastIdx]
    let chosenHeadCount = 1
    for (let headCount = path.length - 2; headCount >= 1; headCount--) {
      let w = 0
      for (let i = 0; i < headCount; i++) w += widths[i]
      w += PATH_ELLIPSIS_WIDTH + lastWidth + (headCount + 1) * PATH_SEPARATOR_WIDTH
      if (w <= avail) {
        chosenHeadCount = headCount
        break
      }
    }

    const hiddenSlice = path.slice(chosenHeadCount, lastIdx)
    const items: PathRenderItem[] = []
    for (let i = 0; i < chosenHeadCount; i++) {
      items.push({ kind: 'country', code: path[i], key: `${path[i]}-${i}` })
    }
    items.push({
      kind: 'ellipsis',
      hiddenCount: hiddenSlice.length,
      hiddenTitle: `省略 ${hiddenSlice.length} 跳（${hiddenSlice
        .map((c) => getCountryNameZh(c))
        .join(' → ')}） · 完整路径：${fullPathLabel}`,
      key: `ellipsis-${chosenHeadCount}`,
    })
    items.push({
      kind: 'country',
      code: path[lastIdx],
      key: `${path[lastIdx]}-${lastIdx}`,
    })
    return items
  }, [compact, path, pathRowWidth, fullPathLabel])

  const compactTagsLayout = useMemo(() => {
    if (!compact) {
      return { visibleTags: uniqueTags, hiddenTags: [] as string[] }
    }
    if (uniqueTags.length === 0) {
      return { visibleTags: [] as string[], hiddenTags: [] as string[] }
    }
    const avail = tagRowWidth > 0 ? tagRowWidth : 300
    const tagWidths = uniqueTags.map(estimateCarrierTagWidth)
    const baseUsed = isDetour ? DETOUR_BADGE_WIDTH : 0
    const totalNeeded =
      baseUsed +
      tagWidths.reduce((acc, w) => acc + w, 0) +
      Math.max(0, (isDetour ? uniqueTags.length : uniqueTags.length - 1)) *
        TAG_GAP_WIDTH

    if (totalNeeded <= avail) {
      return { visibleTags: uniqueTags, hiddenTags: [] as string[] }
    }

    const reserveForOverflow = OVERFLOW_BADGE_WIDTH + TAG_GAP_WIDTH
    const budget = Math.max(0, avail - reserveForOverflow)
    let used = baseUsed
    let count = 0
    for (let i = 0; i < uniqueTags.length; i++) {
      const gap = count > 0 || isDetour ? TAG_GAP_WIDTH : 0
      if (used + gap + tagWidths[i] <= budget) {
        used += gap + tagWidths[i]
        count++
      } else {
        break
      }
    }
    if (count === 0 && !isDetour && uniqueTags.length > 0) {
      count = 1
    }
    return {
      visibleTags: uniqueTags.slice(0, count),
      hiddenTags: uniqueTags.slice(count),
    }
  }, [compact, uniqueTags, isDetour, tagRowWidth])

  if (compact) {
    return (
      <div className="flex min-w-0 flex-col gap-1.5">
        <div className="flex min-w-0 items-center justify-between gap-2">
          <div
            ref={pathRowRef}
            title={fullPathLabel || undefined}
            className="flex h-[20px] min-w-0 flex-1 flex-nowrap items-center gap-0.5 overflow-hidden"
          >
            {compactPathItems.length > 0 ? (
              compactPathItems.map((item, idx) => (
                <span
                  key={item.key}
                  className="inline-flex shrink-0 items-center gap-0.5 whitespace-nowrap"
                >
                  {item.kind === 'country' ? (
                    <CountryBadge code={item.code} labelMode="zh" size="xs" />
                  ) : (
                    <span
                      title={item.hiddenTitle}
                      className="inline-flex shrink-0 items-center justify-center whitespace-nowrap rounded-md border border-zinc-200/80 bg-zinc-100/80 px-1 py-0 text-[10px] font-medium leading-[18px] text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400"
                    >
                      …
                    </span>
                  )}
                  {idx < compactPathItems.length - 1 && (
                    <ChevronRight className="h-3 w-3 shrink-0 text-zinc-400 dark:text-zinc-600" />
                  )}
                </span>
              ))
            ) : (
              <span className="truncate text-[11px] text-zinc-400 dark:text-zinc-500">
                未获取国家路径
              </span>
            )}
          </div>
          {rightSlot && <div className="shrink-0">{rightSlot}</div>}
        </div>

        {(uniqueTags.length > 0 || isDetour) && (
          <div
            ref={tagRowRef}
            className="flex h-[20px] min-w-0 flex-nowrap items-center gap-1 overflow-hidden"
          >
            {isDetour && (
              <span
                title={
                  localizeCountryCodesInText(detourReason) ||
                  '检测到路由存在跨洲/非最优绕路'
                }
                className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-rose-500/30 bg-rose-500/10 px-1.5 py-0 text-[10.5px] font-medium leading-[18px] text-rose-700 dark:border-rose-400/25 dark:bg-rose-500/14 dark:text-rose-300"
              >
                <AlertTriangle className="h-3 w-3 shrink-0" />
                <span>绕路警告</span>
              </span>
            )}
            {compactTagsLayout.visibleTags.map((tag) => {
              const style = getCarrierBadgeStyle(tag)
              return (
                <span
                  key={tag}
                  title={tag}
                  className={`inline-flex shrink-0 items-center whitespace-nowrap rounded-md border px-1.5 py-0 text-[10.5px] font-medium leading-[18px] ${style.badgeClass}`}
                >
                  {tag}
                </span>
              )
            })}
            {compactTagsLayout.hiddenTags.length > 0 && (
              <span
                title={`其余线路：${compactTagsLayout.hiddenTags.join(' / ')}`}
                className="num-tabular inline-flex shrink-0 items-center whitespace-nowrap rounded-md border border-zinc-200/80 bg-zinc-100/80 px-1 py-0 text-[10px] font-medium leading-[18px] text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400"
              >
                +{compactTagsLayout.hiddenTags.length}
              </span>
            )}
          </div>
        )}
      </div>
    )
  }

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
              className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border border-rose-500/30 bg-rose-500/10 px-1.5 py-0.5 text-[10.5px] font-medium text-rose-700 dark:border-rose-400/25 dark:bg-rose-500/14 dark:text-rose-300"
            >
              <AlertTriangle className="h-3 w-3 shrink-0" />
              <span>绕路警告</span>
            </span>
          )}
          {uniqueTags.map((tag) => {
            const style = getCarrierBadgeStyle(tag)
            return (
              <span
                key={tag}
                className={`inline-flex shrink-0 items-center whitespace-nowrap rounded-md border px-1.5 py-0.5 text-[10.5px] font-medium ${style.badgeClass}`}
              >
                {tag}
              </span>
            )
          })}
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
                            <span
                              title={
                                hop.countryName === '内网/私用'
                                  ? '云或运营商底层私用内网段（已排除出绕路判定）'
                                  : '标准私有或保留内网地址'
                              }
                              className="shrink-0 whitespace-nowrap rounded-md border border-zinc-200/80 bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-500 dark:border-white/[0.07] dark:bg-white/[0.06] dark:text-zinc-400"
                            >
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
                            <span
                              title={
                                !hop.countryCode && hop.countryName === '未定位'
                                  ? '延迟低于跨区光速物理下限（Anycast 或归属库偏差），已排除出绕路判定'
                                  : undefined
                              }
                              className="inline-flex items-center gap-1.5 whitespace-nowrap text-zinc-700 dark:text-zinc-200"
                            >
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
