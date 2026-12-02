import type { TimelinePoint } from '../types/api'
import {
  getCountryNameZh,
  isPrivateCountryCode,
  isPrivateIPv4OrV6,
  isUnknownCountryCode,
  normalizeCountryCode,
} from './geoCoords'

export interface ResolvedRegion {
  key: string
  code: string
  label: string
}

export interface RegionExtractInput {
  entryCountry?: string
  entryCountryName?: string
  entryCity?: string
  resolvedIp?: string
  reachable?: boolean
  latencyMs?: number
  p95Ms?: number
  lossPct?: number
  uptimePct?: number
  score?: number
}

export interface RegionBucket<T> {
  key: string
  code: string
  label: string
  items: T[]
  count: number
  onlineCount: number
  avgLatencyMs: number
  p95LatencyMs: number
  avgLossPct: number
  avgUptimePct: number
  avgScore: number
  subRegions: string[]
}

export function resolveRegionKey(
  entryCountry?: string,
  entryCountryName?: string,
  resolvedIp?: string,
): ResolvedRegion {
  const cc = normalizeCountryCode(entryCountry)
  if (isPrivateCountryCode(cc, entryCountryName)) {
    return { key: 'PRIVATE', code: 'PRIVATE', label: '内网' }
  }
  if (!isUnknownCountryCode(cc)) {
    return {
      key: cc,
      code: cc,
      label: getCountryNameZh(cc, entryCountryName),
    }
  }
  if (isPrivateIPv4OrV6(resolvedIp)) {
    return { key: 'PRIVATE', code: 'PRIVATE', label: '内网' }
  }
  return { key: 'UNKNOWN', code: 'UNKNOWN', label: '未识别' }
}

export function formatSubRegionLabel(city?: string, countryLabel?: string): string {
  const c = (city ?? '').trim()
  if (!c) return ''
  const cnName = (countryLabel ?? '').trim()
  if (cnName && (c === cnName || c === `中国${cnName}`)) return ''
  return c
}

export function formatSubRegionsPreview(subRegions: string[], maxItems = 2): string {
  if (subRegions.length === 0) return ''
  const head = subRegions.slice(0, maxItems).join(' / ')
  if (subRegions.length > maxItems) {
    return `${head} +${subRegions.length - maxItems}`
  }
  return head
}

export function aggregateByRegion<T>(
  items: T[],
  extract: (item: T) => RegionExtractInput,
): RegionBucket<T>[] {
  interface MutableAccumulator {
    key: string
    code: string
    label: string
    items: T[]
    onlineCount: number
    latencySum: number
    latencyCount: number
    p95Sum: number
    p95Count: number
    lossSum: number
    lossCount: number
    uptimeSum: number
    uptimeCount: number
    scoreSum: number
    scoreCount: number
    subRegionSet: Set<string>
    subRegions: string[]
  }

  const map = new Map<string, MutableAccumulator>()

  for (const item of items) {
    const info = extract(item)
    const resolved = resolveRegionKey(
      info.entryCountry,
      info.entryCountryName,
      info.resolvedIp,
    )

    let acc = map.get(resolved.key)
    if (!acc) {
      acc = {
        key: resolved.key,
        code: resolved.code,
        label: resolved.label,
        items: [],
        onlineCount: 0,
        latencySum: 0,
        latencyCount: 0,
        p95Sum: 0,
        p95Count: 0,
        lossSum: 0,
        lossCount: 0,
        uptimeSum: 0,
        uptimeCount: 0,
        scoreSum: 0,
        scoreCount: 0,
        subRegionSet: new Set<string>(),
        subRegions: [],
      }
      map.set(resolved.key, acc)
    }

    acc.items.push(item)

    const isOnline =
      info.reachable !== undefined
        ? Boolean(info.reachable)
        : Boolean(
            (info.latencyMs !== undefined && info.latencyMs > 0) ||
              (info.uptimePct !== undefined && info.uptimePct > 0),
          )
    if (isOnline) {
      acc.onlineCount += 1
    }

    if (
      info.latencyMs !== undefined &&
      Number.isFinite(info.latencyMs) &&
      info.latencyMs > 0
    ) {
      acc.latencySum += info.latencyMs
      acc.latencyCount += 1
    }

    if (
      info.p95Ms !== undefined &&
      Number.isFinite(info.p95Ms) &&
      info.p95Ms > 0
    ) {
      acc.p95Sum += info.p95Ms
      acc.p95Count += 1
    }

    if (info.lossPct !== undefined && Number.isFinite(info.lossPct)) {
      acc.lossSum += info.lossPct
      acc.lossCount += 1
    }

    if (info.uptimePct !== undefined && Number.isFinite(info.uptimePct)) {
      acc.uptimeSum += info.uptimePct
      acc.uptimeCount += 1
    }

    if (info.score !== undefined && Number.isFinite(info.score)) {
      acc.scoreSum += info.score
      acc.scoreCount += 1
    }

    const sub = formatSubRegionLabel(info.entryCity, resolved.label)
    if (sub && !acc.subRegionSet.has(sub)) {
      acc.subRegionSet.add(sub)
      acc.subRegions.push(sub)
    }
  }

  const buckets: RegionBucket<T>[] = Array.from(map.values()).map((acc) => ({
    key: acc.key,
    code: acc.code,
    label: acc.label,
    items: acc.items,
    count: acc.items.length,
    onlineCount: acc.onlineCount,
    avgLatencyMs: acc.latencyCount > 0 ? acc.latencySum / acc.latencyCount : 0,
    p95LatencyMs: acc.p95Count > 0 ? acc.p95Sum / acc.p95Count : 0,
    avgLossPct: acc.lossCount > 0 ? acc.lossSum / acc.lossCount : 0,
    avgUptimePct: acc.uptimeCount > 0 ? acc.uptimeSum / acc.uptimeCount : 0,
    avgScore: acc.scoreCount > 0 ? acc.scoreSum / acc.scoreCount : 0,
    subRegions: acc.subRegions,
  }))

  buckets.sort((a, b) => {
    if (b.count !== a.count) return b.count - a.count
    if (b.avgScore !== a.avgScore) return b.avgScore - a.avgScore
    return a.label.localeCompare(b.label, 'zh-CN')
  })

  return buckets
}

export function buildRegionSelectOptions<T = unknown>(
  buckets: ReadonlyArray<RegionBucket<T>>,
): Array<{ value: string; label: string; badge?: number }> {
  return [
    { value: 'ALL', label: '全部地区' },
    ...buckets.map((b) => ({
      value: b.key,
      label: b.label,
      badge: b.count,
    })),
  ]
}

export function mergeServerTimelines(
  timelines: Array<TimelinePoint[] | undefined>,
): TimelinePoint[] {
  const bucketMap = new Map<
    string,
    {
      tsUnix: number
      timestamp: string
      avgSum: number
      avgCount: number
      p95Sum: number
      p95Count: number
      maxMs: number
      jitterSum: number
      jitterCount: number
      lossSum: number
      lossCount: number
      uptimeSum: number
      uptimeCount: number
      onlineCount: number
      totalCount: number
      sampleCount: number
    }
  >()

  for (const list of timelines) {
    if (!list || list.length === 0) continue
    for (const pt of list) {
      const key = pt.tsUnix ? String(pt.tsUnix) : pt.timestamp
      if (!key) continue
      let acc = bucketMap.get(key)
      if (!acc) {
        acc = {
          tsUnix: pt.tsUnix,
          timestamp: pt.timestamp,
          avgSum: 0,
          avgCount: 0,
          p95Sum: 0,
          p95Count: 0,
          maxMs: 0,
          jitterSum: 0,
          jitterCount: 0,
          lossSum: 0,
          lossCount: 0,
          uptimeSum: 0,
          uptimeCount: 0,
          onlineCount: 0,
          totalCount: 0,
          sampleCount: 0,
        }
        bucketMap.set(key, acc)
      }

      const ok = Boolean(pt.reachable || pt.avgMs > 0)
      acc.totalCount += 1
      if (ok) {
        acc.onlineCount += 1
      }
      if (pt.avgMs > 0 && Number.isFinite(pt.avgMs)) {
        acc.avgSum += pt.avgMs
        acc.avgCount += 1
      }
      const p95Candidate = pt.p95Ms || pt.maxMs || pt.avgMs
      if (p95Candidate > 0 && Number.isFinite(p95Candidate)) {
        acc.p95Sum += p95Candidate
        acc.p95Count += 1
      }
      if (pt.maxMs > acc.maxMs && Number.isFinite(pt.maxMs)) {
        acc.maxMs = pt.maxMs
      }
      if (Number.isFinite(pt.jitterMs)) {
        acc.jitterSum += pt.jitterMs
        acc.jitterCount += 1
      }
      if (Number.isFinite(pt.lossPct)) {
        acc.lossSum += pt.lossPct
        acc.lossCount += 1
      }
      if (Number.isFinite(pt.uptimePct)) {
        acc.uptimeSum += pt.uptimePct
        acc.uptimeCount += 1
      }
      acc.sampleCount += pt.sampleCount ?? 0
    }
  }

  return Array.from(bucketMap.values())
    .sort((a, b) => {
      if (a.tsUnix && b.tsUnix && a.tsUnix !== b.tsUnix) {
        return a.tsUnix - b.tsUnix
      }
      return a.timestamp.localeCompare(b.timestamp)
    })
    .map((acc) => ({
      tsUnix: acc.tsUnix,
      timestamp: acc.timestamp,
      avgMs: acc.avgCount > 0 ? acc.avgSum / acc.avgCount : 0,
      p95Ms: acc.p95Count > 0 ? acc.p95Sum / acc.p95Count : 0,
      maxMs: acc.maxMs,
      jitterMs: acc.jitterCount > 0 ? acc.jitterSum / acc.jitterCount : 0,
      lossPct: acc.lossCount > 0 ? acc.lossSum / acc.lossCount : 0,
      uptimePct: acc.uptimeCount > 0 ? acc.uptimeSum / acc.uptimeCount : 0,
      onlineCount: acc.onlineCount,
      totalCount: acc.totalCount,
      reachable: acc.onlineCount > 0,
      sampleCount: acc.sampleCount,
    }))
}
