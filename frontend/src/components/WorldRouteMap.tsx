import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent,
  type ReactNode,
  type WheelEvent,
} from 'react'
import {
  geoGraticule10,
  geoNaturalEarth1,
  geoPath,
  type GeoPermissibleObjects,
} from 'd3-geo'
import { feature, merge } from 'topojson-client'
import worldAtlas from 'world-atlas/countries-110m.json'
import {
  AlertTriangle,
  Compass,
  Crosshair,
  Maximize2,
  Minimize2,
  Minus,
  Plus,
  RotateCcw,
} from 'lucide-react'
import type { MonitorNode, RouteHop, ThemeMode } from '../types/api'
import { formatMs, isPremiumCarrier } from '../utils/format'
import {
  formatCountryPathZh,
  getCoordForLocation,
  getCountryNameZh,
  isCoarseChinaCoord,
  isCoarseChinaRegionName,
  localizeCountryCodesInText,
  normalizeCountryCode,
  NUMERIC_TO_ISO,
  resolveChinaCityLocation,
} from '../utils/geoCoords'
import { usePrivacy } from '../utils/privacy'

export interface MapOriginInfo {
  id: string
  name: string
  regionCode: string
  regionName?: string
  latitude?: number
  longitude?: number
  status?: string
}

export interface MapServerRoute {
  key: string
  name: string
  host: string
  resolvedIp?: string
  countryCode: string
  countryName: string
  entryCity?: string
  inferredCountry?: boolean
  reachable: boolean
  tested: boolean
  latencyMs: number
  icmpMs: number
  packetLoss: number
  hopCount: number
  score: number
  rank: number
  primaryCarrier?: string
  carrierTags: string[]
  isDetour: boolean
  detourReason?: string
  countryPath: string[]
  hops?: RouteHop[]
  originCode?: string
  originName?: string
  originRegionName?: string
  originLat?: number
  originLng?: number
  extraOrigins?: Array<{
    probeId: string
    probeName: string
    originCode: string
    originRegionName?: string
    originLat?: number
    originLng?: number
    countryPath?: string[]
    hops?: RouteHop[]
    latencyMs: number
    reachable: boolean
    isDetour?: boolean
  }>
}

interface WorldRouteMapProps {
  routes: MapServerRoute[]
  probes?: MonitorNode[]
  activeProbeId?: string
  selectedKey: string | null
  hoveredKey?: string | null
  onHoverServer?: (key: string | null) => void
  onSelectServer: (key: string | null) => void
  onSelectCountry?: (countryCode: string) => void
  theme: ThemeMode
  isFullscreen?: boolean
  onToggleFullscreen?: () => void
  headerLeft?: ReactNode
}

interface AtlasCountryFeature {
  id?: string | number
  type: 'Feature'
  properties?: { name?: string }
  geometry: GeoPermissibleObjects
}

interface AtlasCountryCollection {
  type: 'FeatureCollection'
  features: AtlasCountryFeature[]
}

const MAP_W = 1060
const MAP_H = 385

// China landmass plate includes Mainland China (156), Taiwan (158), Hong Kong (344), and Macao (446).
const CHINA_PLATE_NUMERIC_IDS = new Set(['156', '158', '344', '446'])

function toMapPlateIso(iso: string): string {
  if (iso === 'TW' || iso === 'HK' || iso === 'MO') return 'CN'
  return iso
}

type AtlasTopology = Parameters<typeof feature>[0] & {
  objects: {
    countries: Parameters<typeof feature>[1] & {
      geometries: Array<
        { id?: string | number; properties?: { name?: string } } & Record<string, unknown>
      >
    }
  }
}

const typedWorldAtlas = worldAtlas as unknown as AtlasTopology

const rawAtlasCollection = feature(
  typedWorldAtlas,
  typedWorldAtlas.objects.countries,
) as unknown as AtlasCountryCollection

const chinaPlateGeometries = typedWorldAtlas.objects.countries.geometries.filter(
  (g) => CHINA_PLATE_NUMERIC_IDS.has(String(g.id ?? '').padStart(3, '0')),
)

const unifiedChinaFeature: AtlasCountryFeature | null =
  chinaPlateGeometries.length > 0
    ? {
        id: '156',
        type: 'Feature',
        properties: { name: 'China' },
        geometry: merge(
          typedWorldAtlas,
          chinaPlateGeometries as unknown as Parameters<typeof merge>[1],
        ) as unknown as GeoPermissibleObjects,
      }
    : null

const inhabitedCollection: AtlasCountryCollection = {
  type: 'FeatureCollection',
  features: [
    ...rawAtlasCollection.features.filter((f) => {
      const numId = String(f.id ?? '').padStart(3, '0')
      return numId !== '010' && !CHINA_PLATE_NUMERIC_IDS.has(numId)
    }),
    ...(unifiedChinaFeature ? [unifiedChinaFeature] : []),
  ],
}

const projection = geoNaturalEarth1()
  .rotate([-150, 0])
  .fitExtent(
    [
      [6, 4],
      [MAP_W - 6, MAP_H - 4],
    ],
    inhabitedCollection as unknown as GeoPermissibleObjects,
  )

const pathGenerator = geoPath(projection)
const graticulePath = pathGenerator(geoGraticule10()) ?? ''

const precomputedCountries = inhabitedCollection.features.map((f, idx) => {
  const numId = String(f.id ?? '').padStart(3, '0')
  return {
    id: `${numId}-${idx}`,
    iso: CHINA_PLATE_NUMERIC_IDS.has(numId) ? 'CN' : (NUMERIC_TO_ISO[numId] ?? ''),
    name: f.properties?.name ?? '',
    d: pathGenerator(f as unknown as GeoPermissibleObjects) ?? '',
  }
})

type RegionPreset = 'auto' | 'china' | 'world' | 'apac' | 'pacific' | 'eurasia'

interface ViewTransform {
  scale: number
  tx: number
  ty: number
}

function clampTransform(t: ViewTransform): ViewTransform {
  const scale = Math.max(1, Math.min(10, t.scale))
  if (scale <= 1.01) return { scale: 1, tx: 0, ty: 0 }
  return {
    scale,
    tx: Math.max(MAP_W * (1 - scale) - 40, Math.min(40, t.tx)),
    ty: Math.max(MAP_H * (1 - scale) - 40, Math.min(40, t.ty)),
  }
}

function fixedPresetTransform(preset: Exclude<RegionPreset, 'auto'>): ViewTransform {
  switch (preset) {
    case 'china': {
      const center = projection([105.5, 36.0])
      const scale = 3.55
      if (center) {
        return clampTransform({
          scale,
          tx: MAP_W / 2 - center[0] * scale,
          ty: MAP_H / 2 - center[1] * scale,
        })
      }
      return clampTransform({ scale: 3.55, tx: -920, ty: -300 })
    }
    case 'apac':
      return clampTransform({ scale: 2.35, tx: -395, ty: -230 })
    case 'pacific':
      return clampTransform({ scale: 1.45, tx: -310, ty: -72 })
    case 'eurasia':
      return clampTransform({ scale: 1.72, tx: -35, ty: -80 })
    case 'world':
    default:
      return { scale: 1, tx: 0, ty: 0 }
  }
}

function computeAutoFitTransform(points: Array<{ x: number; y: number }>): ViewTransform {
  if (points.length < 2) return { scale: 1, tx: 0, ty: 0 }
  let minX = Infinity
  let maxX = -Infinity
  let minY = Infinity
  let maxY = -Infinity
  for (const p of points) {
    if (p.x < minX) minX = p.x
    if (p.x > maxX) maxX = p.x
    if (p.y < minY) minY = p.y
    if (p.y > maxY) maxY = p.y
  }
  const spanX = Math.max(68, maxX - minX)
  const spanY = Math.max(46, maxY - minY)
  const padX = Math.max(48, spanX * 0.28)
  const padY = Math.max(34, spanY * 0.34)
  const boxW = spanX + padX * 2
  const boxH = spanY + padY * 2
  const scale = Math.max(1, Math.min(4.8, Math.min(MAP_W / boxW, MAP_H / boxH)))
  if (scale < 1.15) return { scale: 1, tx: 0, ty: 0 }
  const cx = (minX + maxX) / 2
  const cy = (minY + maxY) / 2
  return clampTransform({
    scale,
    tx: MAP_W / 2 - cx * scale,
    ty: MAP_H / 2 - cy * scale,
  })
}

const HUB_LABEL_OFFSET: Record<
  string,
  { dx: number; dy: number; anchor: 'start' | 'end' | 'middle' }
> = {
  CN: { dx: -12, dy: -10, anchor: 'end' },
  'CN:北京': { dx: -9, dy: -8, anchor: 'end' },
  'CN:天津': { dx: 10, dy: -4, anchor: 'start' },
  'CN:上海': { dx: 10, dy: -3, anchor: 'start' },
  'CN:杭州': { dx: 10, dy: 9, anchor: 'start' },
  'CN:南京': { dx: -9, dy: -7, anchor: 'end' },
  'CN:苏州': { dx: -9, dy: 8, anchor: 'end' },
  'CN:广州': { dx: -10, dy: -6, anchor: 'end' },
  'CN:深圳': { dx: -10, dy: 8, anchor: 'end' },
  'CN:东莞': { dx: 10, dy: -7, anchor: 'start' },
  'CN:佛山': { dx: -10, dy: 10, anchor: 'end' },
  'CN:成都': { dx: -10, dy: 3, anchor: 'end' },
  'CN:重庆': { dx: 10, dy: 6, anchor: 'start' },
  'CN:武汉': { dx: -9, dy: -6, anchor: 'end' },
  'CN:西安': { dx: -10, dy: -4, anchor: 'end' },
  'CN:郑州': { dx: -9, dy: -7, anchor: 'end' },
  'CN:长沙': { dx: -9, dy: 8, anchor: 'end' },
  'CN:合肥': { dx: -9, dy: 6, anchor: 'end' },
  'CN:青岛': { dx: 10, dy: 3, anchor: 'start' },
  'CN:济南': { dx: -9, dy: -5, anchor: 'end' },
  'CN:厦门': { dx: 10, dy: 6, anchor: 'start' },
  'CN:福州': { dx: 10, dy: -4, anchor: 'start' },
  'CN:沈阳': { dx: 10, dy: -3, anchor: 'start' },
  'CN:大连': { dx: 10, dy: 7, anchor: 'start' },
  'CN:哈尔滨': { dx: 10, dy: -4, anchor: 'start' },
  'CN:昆明': { dx: -10, dy: 6, anchor: 'end' },
  'CN:贵阳': { dx: -10, dy: 8, anchor: 'end' },
  'CN:南宁': { dx: -10, dy: 9, anchor: 'end' },
  'CN:海口': { dx: 10, dy: 9, anchor: 'start' },
  'CN:乌鲁木齐': { dx: 0, dy: -10, anchor: 'middle' },
  'CN:拉萨': { dx: 0, dy: 12, anchor: 'middle' },
  'CN:呼和浩特': { dx: -9, dy: -8, anchor: 'end' },
  'CN:兰州': { dx: -10, dy: -4, anchor: 'end' },
  KR: { dx: 0, dy: -12, anchor: 'middle' },
  JP: { dx: 12, dy: 4, anchor: 'start' },
  HK: { dx: 10, dy: 8, anchor: 'start' },
  MO: { dx: -10, dy: 13, anchor: 'end' },
  TW: { dx: 11, dy: 4, anchor: 'start' },
  TH: { dx: -11, dy: 4, anchor: 'end' },
  VN: { dx: -10, dy: 10, anchor: 'end' },
  PH: { dx: 11, dy: 5, anchor: 'start' },
  MY: { dx: -11, dy: 4, anchor: 'end' },
  SG: { dx: 11, dy: 4, anchor: 'start' },
  ID: { dx: 11, dy: 6, anchor: 'start' },
  IN: { dx: -11, dy: 4, anchor: 'end' },
  US: { dx: 11, dy: 4, anchor: 'start' },
  CA: { dx: 10, dy: -9, anchor: 'start' },
  BR: { dx: 10, dy: 4, anchor: 'start' },
  AU: { dx: 11, dy: 4, anchor: 'start' },
  NZ: { dx: 10, dy: 4, anchor: 'start' },
  GB: { dx: -11, dy: -4, anchor: 'end' },
  FR: { dx: -11, dy: 11, anchor: 'end' },
  NL: { dx: 3, dy: -12, anchor: 'middle' },
  DE: { dx: 11, dy: 2, anchor: 'start' },
  CH: { dx: 11, dy: 14, anchor: 'start' },
  RU: { dx: 10, dy: -4, anchor: 'start' },
}

function routeStrokeColor(route: { tested?: boolean; reachable: boolean; isDetour?: boolean; latencyMs: number }): string {
  if (route.tested === false) return '#64748b'
  if (!route.reachable) return '#f43f5e'
  if (route.isDetour) return '#f59e0b'
  if (route.latencyMs > 0 && route.latencyMs <= 60) return '#10b981'
  if (route.latencyMs > 0 && route.latencyMs <= 130) return '#0ea5e9'
  if (route.latencyMs > 0 && route.latencyMs <= 220) return '#f59e0b'
  return '#f43f5e'
}

interface ProjectedPoint {
  id: string
  countryCode: string
  name: string
  fullName: string
  isCityLevel?: boolean
  lon: number
  lat: number
  x: number
  y: number
}

interface RenderedRoute {
  route: MapServerRoute
  points: ProjectedPoint[]
  segments: Array<{
    key: string
    d: string
    from: ProjectedPoint
    to: ProjectedPoint
    secondary?: boolean
  }>
  color: string
  premium: boolean
}

interface HubNode {
  id: string
  countryCode: string
  name: string
  fullName: string
  isCityLevel?: boolean
  x: number
  y: number
  isOrigin: boolean
  originLabels: string[]
  destCount: number
  transitCount: number
  bestLatencyMs: number
  servers: MapServerRoute[]
}

export function WorldRouteMap({
  routes,
  probes = [],
  activeProbeId = 'all',
  selectedKey,
  hoveredKey = null,
  onHoverServer,
  onSelectServer,
  onSelectCountry,
  theme,
  isFullscreen = false,
  onToggleFullscreen,
  headerLeft,
}: WorldRouteMapProps) {
  const { maskHost, maskIP } = usePrivacy()
  const isDark = theme === 'dark'
  const svgRef = useRef<SVGSVGElement | null>(null)
  const containerRef = useRef<HTMLDivElement | null>(null)

  const [preset, setPreset] = useState<RegionPreset>('auto')
  const [transform, setTransform] = useState<ViewTransform>({
    scale: 1,
    tx: 0,
    ty: 0,
  })
  const [dragging, setDragging] = useState(false)
  const dragStartRef = useRef<{
    x: number
    y: number
    tx: number
    ty: number
  } | null>(null)
  const dragMovedRef = useRef(false)

  const [hoveredRouteKey, setHoveredRouteKey] = useState<string | null>(null)
  const [hoveredHubCode, setHoveredHubCode] = useState<string | null>(null)
  const [tooltipPos, setTooltipPos] = useState<{ x: number; y: number }>({
    x: 0,
    y: 0,
  })

  const requestedActiveRouteKey = hoveredRouteKey ?? hoveredKey ?? selectedKey
  const isExternalHoverActive = !hoveredRouteKey && Boolean(hoveredKey)

  const activeProbeNode = useMemo(
    () =>
      activeProbeId !== 'all'
        ? probes.find((p) => p.id === activeProbeId) ?? null
        : null,
    [probes, activeProbeId],
  )

  const { renderedRoutes, hubs, traversedCountries, mappedCount } = useMemo(() => {
    const pairTotals = new Map<string, number>()
    const rawPaths: Array<{
      route: MapServerRoute
      points: ProjectedPoint[]
      secondaryPaths: ProjectedPoint[][]
    }> = []

    const resolveProjectedPoint = (opts: {
      code?: string
      cityOrRegion?: string
      fallbackCountryName?: string
      customLat?: number
      customLng?: number
    }): ProjectedPoint | null => {
      let cc = normalizeCountryCode(opts.code)
      const cityText = (opts.cityOrRegion ?? '').trim()
      const hasCustomCoord =
        opts.customLat !== undefined &&
        opts.customLng !== undefined &&
        (Math.abs(opts.customLat) > 0.001 || Math.abs(opts.customLng) > 0.001)

      // China mainland city-level hub resolution so domestic routes render city-to-city arcs.
      if (cc === 'CN' || (!cc && cityText)) {
        const cnCity = resolveChinaCityLocation(cityText)
        if (cnCity) {
          const useCustom =
            hasCustomCoord && !isCoarseChinaCoord(opts.customLat, opts.customLng)
          const coord: [number, number] = useCustom
            ? [opts.customLng!, opts.customLat!]
            : [cnCity.lon, cnCity.lat]
          const xy = projection(coord)
          if (!xy) return null
          return {
            id: cnCity.key,
            countryCode: 'CN',
            name: cnCity.shortName,
            fullName: cnCity.fullName,
            isCityLevel: true,
            lon: coord[0],
            lat: coord[1],
            x: xy[0],
            y: xy[1],
          }
        }
        if (
          cc === 'CN' &&
          hasCustomCoord &&
          !isCoarseChinaCoord(opts.customLat, opts.customLng)
        ) {
          const coord: [number, number] = [opts.customLng!, opts.customLat!]
          const xy = projection(coord)
          if (!xy) return null
          const label = !isCoarseChinaRegionName(cityText)
            ? cityText.split(/\s+/)[0]
            : '中国节点'
          return {
            id: `CN:${label}`,
            countryCode: 'CN',
            name: label,
            fullName: cityText || label,
            isCityLevel: true,
            lon: coord[0],
            lat: coord[1],
            x: xy[0],
            y: xy[1],
          }
        }
      }

      if (!cc) {
        const inferredName = getCountryNameZh('', opts.fallbackCountryName || cityText)
        if (inferredName === '香港') cc = 'HK'
        else if (inferredName === '澳门') cc = 'MO'
        else if (inferredName === '台湾') cc = 'TW'
      }

      const coord = hasCustomCoord
        ? ([opts.customLng!, opts.customLat!] as [number, number])
        : getCoordForLocation(cc, cityText)
      if (!coord) return null
      const xy = projection(coord)
      if (!xy) return null
      const countryZh = getCountryNameZh(cc, opts.fallbackCountryName)
      return {
        id: cc || 'ORG',
        countryCode: cc || 'ORG',
        name: countryZh,
        fullName:
          cityText &&
          cityText !== countryZh &&
          !isCoarseChinaRegionName(cityText) &&
          cc !== 'HK' &&
          cc !== 'MO' &&
          cc !== 'SG'
            ? `${countryZh} · ${cityText}`
            : countryZh,
        isCityLevel: false,
        lon: coord[0],
        lat: coord[1],
        x: xy[0],
        y: xy[1],
      }
    }

    const pushSmartPoint = (list: ProjectedPoint[], pt: ProjectedPoint | null) => {
      if (!pt) return
      if (list.length === 0) {
        list.push(pt)
        return
      }
      const prev = list[list.length - 1]
      if (prev.id === pt.id) return
      // Avoid boomerang hops to generic CN center when an adjacent China city hub is already known.
      if (pt.id === 'CN' && prev.countryCode === 'CN' && prev.isCityLevel) {
        return
      }
      if (prev.id === 'CN' && pt.countryCode === 'CN' && pt.isCityLevel) {
        list[list.length - 1] = pt
        return
      }
      list.push(pt)
    }

    const originHubMap = new Map<string, { pt: ProjectedPoint; labels: string[] }>()
    const registerOrigin = (pt: ProjectedPoint | null, label: string) => {
      if (!pt) return
      const existing = originHubMap.get(pt.id)
      if (existing) {
        if (label && !existing.labels.includes(label)) existing.labels.push(label)
      } else {
        originHubMap.set(pt.id, { pt, labels: label ? [label] : [] })
      }
    }

    const resolveProbePoint = (p: MonitorNode): ProjectedPoint | null =>
      resolveProjectedPoint({
        code: p.regionCode || p.publicIpGeo?.countryCode || 'CN',
        cityOrRegion:
          (!isCoarseChinaRegionName(p.regionName) ? p.regionName : '') ||
          p.publicIpGeo?.city ||
          p.regionName,
        fallbackCountryName: p.publicIpGeo?.countryName || p.regionName,
        customLat: p.latitude || p.publicIpGeo?.latitude,
        customLng: p.longitude || p.publicIpGeo?.longitude,
      })

    if (activeProbeNode) {
      registerOrigin(resolveProbePoint(activeProbeNode), activeProbeNode.name)
    } else {
      for (const p of probes) {
        if (p.role !== 'agent') {
          registerOrigin(resolveProbePoint(p), p.name)
        }
      }
    }

    const defaultOriginProbe = activeProbeNode ?? probes.find((p) => p.role !== 'agent') ?? probes[0]
    const defaultOriginCode =
      normalizeCountryCode(defaultOriginProbe?.regionCode || defaultOriginProbe?.publicIpGeo?.countryCode || 'CN') || 'CN'
    const defaultOriginRegion =
      (!isCoarseChinaRegionName(defaultOriginProbe?.regionName)
        ? defaultOriginProbe?.regionName
        : '') ||
      defaultOriginProbe?.publicIpGeo?.city ||
      defaultOriginProbe?.regionName

    for (const route of routes) {
      const originCC =
        normalizeCountryCode(route.originCode) || defaultOriginCode
      const originRegion =
        (!isCoarseChinaRegionName(route.originRegionName)
          ? route.originRegionName
          : '') ||
        (originCC === defaultOriginCode ? defaultOriginRegion : route.originRegionName)

      const originPt = resolveProjectedPoint({
        code: originCC,
        cityOrRegion: originRegion,
        customLat: route.originLat,
        customLng: route.originLng,
      })
      if (originPt && route.originName) {
        registerOrigin(originPt, route.originName)
      }

      const points: ProjectedPoint[] = []
      pushSmartPoint(points, originPt)

      if (route.hops && route.hops.length > 0) {
        for (const h of route.hops) {
          if (h.timeout || h.isPrivate) continue
          const cc = normalizeCountryCode(h.countryCode)
          if (!cc || cc === 'ZZ' || cc === 'XX') continue
          const hopPt = resolveProjectedPoint({
            code: cc,
            cityOrRegion: h.city,
            fallbackCountryName: h.countryName,
          })
          pushSmartPoint(points, hopPt)
        }
      } else if (route.countryPath.length > 0) {
        for (const c of route.countryPath) {
          const cc = normalizeCountryCode(c)
          if (!cc || cc === 'ZZ' || cc === 'XX') continue
          // Skip redundant generic CN country hop when we already have a specific CN city origin.
          if (cc === 'CN' && points.length > 0 && points[points.length - 1].countryCode === 'CN') {
            continue
          }
          const pathPt = resolveProjectedPoint({ code: cc })
          pushSmartPoint(points, pathPt)
        }
      }

      const destCC = normalizeCountryCode(route.countryCode)
      const destPt =
        destCC || route.entryCity
          ? resolveProjectedPoint({
              code: destCC,
              cityOrRegion: route.entryCity,
              fallbackCountryName: route.countryName,
            })
          : null
      pushSmartPoint(points, destPt)

      // Multi-origin secondary paths in aggregated mode (supports multiple domestic China probes too!)
      const secondaryPaths: ProjectedPoint[][] = []
      if (activeProbeId === 'all' && route.extraOrigins && route.extraOrigins.length > 0 && destPt) {
        for (const eo of route.extraOrigins) {
          const eoPt = resolveProjectedPoint({
            code: eo.originCode,
            cityOrRegion: eo.originRegionName,
            customLat: eo.originLat,
            customLng: eo.originLng,
          })
          if (!eoPt) continue
          registerOrigin(eoPt, eo.probeName)
          if ((originPt && eoPt.id === originPt.id) || eoPt.id === destPt.id) continue
          secondaryPaths.push([eoPt, destPt])
          const pk = `${eoPt.id}->${destPt.id}`
          pairTotals.set(pk, (pairTotals.get(pk) ?? 0) + 1)
        }
      }

      if (points.length >= 1) {
        rawPaths.push({ route, points, secondaryPaths })
        for (let i = 0; i < points.length - 1; i++) {
          const pk = `${points[i].id}->${points[i + 1].id}`
          pairTotals.set(pk, (pairTotals.get(pk) ?? 0) + 1)
        }
      }
    }

    const pairCursor = new Map<string, number>()
    const builtRoutes: RenderedRoute[] = []
    const hubMap = new Map<string, HubNode>()
    const countrySet = new Set<string>()
    let mapped = 0

    const ensureHub = (pt: ProjectedPoint): HubNode => {
      let hub = hubMap.get(pt.id)
      if (!hub) {
        const originEntry = originHubMap.get(pt.id)
        const oLabels = originEntry?.labels ?? []
        hub = {
          id: pt.id,
          countryCode: pt.countryCode,
          name: pt.name,
          fullName: pt.fullName,
          isCityLevel: pt.isCityLevel,
          x: pt.x,
          y: pt.y,
          isOrigin: oLabels.length > 0,
          originLabels: oLabels,
          destCount: 0,
          transitCount: 0,
          bestLatencyMs: 0,
          servers: [],
        }
        hubMap.set(pt.id, hub)
      }
      return hub
    }

    // Ensure all active origin hubs appear even if no routes are populated yet
    for (const entry of originHubMap.values()) {
      countrySet.add(entry.pt.countryCode)
      ensureHub(entry.pt)
    }

    const buildArc = (from: ProjectedPoint, to: ProjectedPoint): string => {
      const pk = `${from.id}->${to.id}`
      const total = pairTotals.get(pk) ?? 1
      const idx = pairCursor.get(pk) ?? 0
      pairCursor.set(pk, idx + 1)

      const dx = to.x - from.x
      const dy = to.y - from.y
      const dist = Math.hypot(dx, dy)

      if (Math.abs(dx) > MAP_W * 0.65) {
        return (
          pathGenerator({
            type: 'LineString',
            coordinates: [
              [from.lon, from.lat],
              [to.lon, to.lat],
            ],
          }) ?? ''
        )
      }
      if (dist <= 0.8) return ''
      const mx = (from.x + to.x) / 2
      const my = (from.y + to.y) / 2
      const nx = -dy / dist
      const ny = dx / dist
      const northSign = ny < 0 ? 1 : -1
      const baseCurve =
        Math.min(58, Math.max(Math.min(12, dist * 0.28), dist * 0.19)) *
        northSign
      const maxSpread = Math.min(36, Math.max(6, dist * 0.34))
      const spread =
        total > 1
          ? ((idx - (total - 1) / 2) / Math.max(1, total - 1)) *
            Math.min(maxSpread, total * 7.5)
          : 0
      const offset = baseCurve + spread
      const cx = mx + nx * offset
      const cy = my + ny * offset
      return `M ${from.x.toFixed(1)} ${from.y.toFixed(1)} Q ${cx.toFixed(1)} ${cy.toFixed(1)} ${to.x.toFixed(1)} ${to.y.toFixed(1)}`
    }

    for (const { route, points, secondaryPaths } of rawPaths) {
      if (points.length >= 2 || secondaryPaths.length > 0) mapped++

      for (let i = 0; i < points.length; i++) {
        const pt = points[i]
        countrySet.add(pt.countryCode)
        const hub = ensureHub(pt)
        if (i === points.length - 1 && points.length >= 2) {
          hub.destCount++
          hub.servers.push(route)
          if (
            route.reachable &&
            route.latencyMs > 0 &&
            (hub.bestLatencyMs === 0 || route.latencyMs < hub.bestLatencyMs)
          ) {
            hub.bestLatencyMs = route.latencyMs
          }
        } else if (i > 0 && i < points.length - 1) {
          hub.transitCount++
        } else if (points.length === 1) {
          hub.destCount++
          hub.servers.push(route)
        }
      }

      const segments: RenderedRoute['segments'] = []
      for (let i = 0; i < points.length - 1; i++) {
        const d = buildArc(points[i], points[i + 1])
        if (d) {
          segments.push({
            key: `${route.key}-p-${i}`,
            d,
            from: points[i],
            to: points[i + 1],
          })
        }
      }

      for (let sIdx = 0; sIdx < secondaryPaths.length; sIdx++) {
        const sp = secondaryPaths[sIdx]
        if (sp.length === 2) {
          countrySet.add(sp[0].countryCode)
          ensureHub(sp[0])
          const d = buildArc(sp[0], sp[1])
          if (d) {
            segments.push({
              key: `${route.key}-s-${sIdx}`,
              d,
              from: sp[0],
              to: sp[1],
              secondary: true,
            })
          }
        }
      }

      const premium = [route.primaryCarrier, ...route.carrierTags]
        .filter((x): x is string => Boolean(x))
        .some((t) => isPremiumCarrier(t))

      builtRoutes.push({
        route,
        points,
        segments,
        color: routeStrokeColor(route),
        premium,
      })
    }

    return {
      renderedRoutes: builtRoutes,
      hubs: Array.from(hubMap.values()),
      traversedCountries: countrySet,
      mappedCount: mapped,
    }
  }, [routes, probes, activeProbeId, activeProbeNode])

  useEffect(() => {
    if (preset !== 'auto') return
    setTransform(computeAutoFitTransform(hubs))
  }, [preset, hubs])

  const activeRenderedRoute = useMemo(
    () =>
      requestedActiveRouteKey
        ? renderedRoutes.find((r) => r.route.key === requestedActiveRouteKey) ??
          null
        : null,
    [requestedActiveRouteKey, renderedRoutes],
  )
  const activeRouteKey = activeRenderedRoute
    ? activeRenderedRoute.route.key
    : null

  const activeDestHubId = useMemo(() => {
    if (!activeRenderedRoute || activeRenderedRoute.points.length === 0) {
      return ''
    }
    return activeRenderedRoute.points[activeRenderedRoute.points.length - 1].id
  }, [activeRenderedRoute])

  const activeDestCountryCode = useMemo(() => {
    if (!activeRenderedRoute || activeRenderedRoute.points.length === 0) {
      return ''
    }
    return activeRenderedRoute.points[activeRenderedRoute.points.length - 1].countryCode
  }, [activeRenderedRoute])

  const activeRouteHubIds = useMemo(() => {
    const set = new Set<string>()
    if (!activeRenderedRoute) return set
    for (const p of activeRenderedRoute.points) set.add(p.id)
    for (const s of activeRenderedRoute.segments) {
      set.add(s.from.id)
      set.add(s.to.id)
    }
    return set
  }, [activeRenderedRoute])

  const activeRouteCountries = useMemo(() => {
    const set = new Set<string>()
    if (!activeRenderedRoute) return set
    for (const p of activeRenderedRoute.points) set.add(p.countryCode)
    for (const s of activeRenderedRoute.segments) {
      set.add(s.from.countryCode)
      set.add(s.to.countryCode)
    }
    return set
  }, [activeRenderedRoute])

  const activeDestPlateIso = useMemo(
    () => (activeDestCountryCode ? toMapPlateIso(activeDestCountryCode) : ''),
    [activeDestCountryCode],
  )

  const activeRoutePlateCountries = useMemo(() => {
    const set = new Set<string>()
    for (const cc of activeRouteCountries) {
      if (cc) set.add(toMapPlateIso(cc))
    }
    return set
  }, [activeRouteCountries])

  const traversedPlateCountries = useMemo(() => {
    const set = new Set<string>()
    for (const cc of traversedCountries) {
      if (cc) set.add(toMapPlateIso(cc))
    }
    return set
  }, [traversedCountries])

  const orderedHubs = useMemo(() => {
    if (!activeRouteKey) return hubs
    const others: HubNode[] = []
    const active: HubNode[] = []
    for (const h of hubs) {
      if (activeRouteHubIds.has(h.id)) active.push(h)
      else others.push(h)
    }
    return [...others, ...active]
  }, [hubs, activeRouteKey, activeRouteHubIds])

  const hoveredRenderedRoute = useMemo(
    () =>
      hoveredRouteKey
        ? renderedRoutes.find((r) => r.route.key === hoveredRouteKey) ?? null
        : null,
    [hoveredRouteKey, renderedRoutes],
  )
  const hoveredRoute = hoveredRenderedRoute?.route ?? null

  const hoveredHub = useMemo(
    () =>
      hoveredHubCode
        ? hubs.find((h) => h.id === hoveredHubCode) ?? null
        : null,
    [hoveredHubCode, hubs],
  )

  const applyPreset = (p: RegionPreset) => {
    setPreset(p)
    if (p === 'auto') {
      setTransform(computeAutoFitTransform(hubs))
    } else {
      setTransform(fixedPresetTransform(p))
    }
  }

  const zoomBy = (factor: number, centerX = MAP_W / 2, centerY = MAP_H / 2) => {
    setTransform((prev) => {
      const nextScale = Math.max(1, Math.min(10, prev.scale * factor))
      if (nextScale <= 1.01) return { scale: 1, tx: 0, ty: 0 }
      const ratio = nextScale / prev.scale
      const tx = centerX - (centerX - prev.tx) * ratio
      const ty = centerY - (centerY - prev.ty) * ratio
      return clampTransform({ scale: nextScale, tx, ty })
    })
  }

  const handleWheel = (e: WheelEvent<SVGSVGElement>) => {
    e.preventDefault()
    const svg = svgRef.current
    if (!svg) return
    const rect = svg.getBoundingClientRect()
    const cx = ((e.clientX - rect.left) / rect.width) * MAP_W
    const cy = ((e.clientY - rect.top) / rect.height) * MAP_H
    zoomBy(e.deltaY < 0 ? 1.22 : 1 / 1.22, cx, cy)
  }

  const handleMouseDown = (e: MouseEvent<SVGSVGElement>) => {
    if (e.button !== 0) return
    setDragging(true)
    dragMovedRef.current = false
    dragStartRef.current = {
      x: e.clientX,
      y: e.clientY,
      tx: transform.tx,
      ty: transform.ty,
    }
  }

  const handleMouseMove = (e: MouseEvent<SVGSVGElement>) => {
    const container = containerRef.current
    const svg = svgRef.current
    if (container) {
      const rect = container.getBoundingClientRect()
      setTooltipPos({
        x: e.clientX - rect.left,
        y: e.clientY - rect.top,
      })
    }
    if (!dragging || !dragStartRef.current || !svg) return
    const rect = svg.getBoundingClientRect()
    const dxScreen = e.clientX - dragStartRef.current.x
    const dyScreen = e.clientY - dragStartRef.current.y
    if (Math.hypot(dxScreen, dyScreen) > 4) {
      dragMovedRef.current = true
    }
    const dxSvg = (dxScreen / rect.width) * MAP_W
    const dySvg = (dyScreen / rect.height) * MAP_H
    setTransform((prev) =>
      clampTransform({
        scale: prev.scale,
        tx: dragStartRef.current!.tx + dxSvg,
        ty: dragStartRef.current!.ty + dySvg,
      }),
    )
  }

  const handleMouseUp = () => {
    setDragging(false)
    dragStartRef.current = null
  }

  const orderedRoutes = useMemo(() => {
    if (!activeRouteKey) return renderedRoutes
    const others: RenderedRoute[] = []
    const active: RenderedRoute[] = []
    for (const r of renderedRoutes) {
      if (r.route.key === activeRouteKey) active.push(r)
      else others.push(r)
    }
    return [...others, ...active]
  }, [renderedRoutes, activeRouteKey])

  const invScale = 1 / transform.scale

  return (
    <div
      className={`flex h-full w-full flex-col overflow-hidden rounded-2xl border ${
        isDark
          ? 'border-white/[0.08] bg-[#111114] shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]'
          : 'border-zinc-200/90 bg-white shadow-[0_1px_2px_rgba(15,23,42,0.04)]'
      }`}
    >
      {/* Slim Non-Overlapping Header Bar */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-[#F4F4F6]/85 px-3 py-1.5 dark:border-white/[0.07] dark:bg-[#141418]">
        <div className="flex flex-wrap items-center gap-2.5">
          {headerLeft ?? (
            <div className="flex items-center gap-1.5">
              <Compass className="h-3.5 w-3.5 text-blue-500" strokeWidth={1.75} />
              <span className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                全球分布式路由拓扑
              </span>
            </div>
          )}

          <span className="num-tabular text-[11px] text-zinc-500 dark:text-zinc-400">
            {mappedCount}/{routes.length} 链路 ·{' '}
            {hubs.length > traversedCountries.size
              ? `${traversedCountries.size} 地区 / ${hubs.length} 枢纽`
              : `${traversedCountries.size} 地区`}
            {activeProbeNode ? ` · 视角：${activeProbeNode.name}` : ' · 多源汇聚'}
          </span>

          <div className="hidden items-center gap-2.5 border-l border-zinc-200/90 pl-2.5 text-[10.5px] text-zinc-500 dark:border-white/[0.08] dark:text-zinc-400 xl:flex">
            <span className="inline-flex items-center gap-1">
              <span className="h-1.5 w-2.5 rounded-full bg-emerald-500" />
              ≤60ms
            </span>
            <span className="inline-flex items-center gap-1">
              <span className="h-1.5 w-2.5 rounded-full bg-sky-500" />
              ≤130ms
            </span>
            <span className="inline-flex items-center gap-1">
              <span className="h-1.5 w-2.5 rounded-full bg-amber-500" />
              偏高/绕路
            </span>
            <span className="inline-flex items-center gap-1">
              <span className="h-1.5 w-2.5 rounded-full bg-rose-500" />
              &gt;220ms
            </span>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {selectedKey && (
            <button
              type="button"
              onClick={() => onSelectServer(null)}
              className="cursor-pointer rounded-md border border-blue-500/25 bg-blue-500/10 px-2 py-0.5 text-[10.5px] font-medium text-blue-700 transition hover:bg-blue-500/18 dark:border-blue-400/25 dark:bg-blue-500/15 dark:text-blue-300"
            >
              取消聚焦
            </button>
          )}

          <div className="flex items-center rounded-lg border border-zinc-200/80 bg-zinc-100/90 p-0.5 text-[10.5px] dark:border-white/[0.07] dark:bg-[#18181C]">
            {(
              [
                { id: 'auto', label: '自适应', icon: Crosshair },
                { id: 'china', label: '中国', icon: null },
                { id: 'world', label: '全球', icon: null },
                { id: 'apac', label: '亚太', icon: null },
                { id: 'pacific', label: '跨太', icon: null },
                { id: 'eurasia', label: '欧亚', icon: null },
              ] as const
            ).map((p) => {
              const Icon = p.icon
              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => applyPreset(p.id)}
                  className={`inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 font-medium transition ${
                    preset === p.id
                      ? 'bg-white text-zinc-950 shadow-[0_1px_2px_rgba(15,23,42,0.08)] dark:bg-[#27272D] dark:text-zinc-50 dark:shadow-[0_1px_2px_rgba(0,0,0,0.45)]'
                      : 'text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-200'
                  }`}
                >
                  {Icon && <Icon className="h-2.5 w-2.5" />}
                  <span>{p.label}</span>
                </button>
              )
            })}
          </div>

          <div className="flex items-center rounded-lg border border-zinc-200/80 bg-white p-0.5 dark:border-white/[0.08] dark:bg-[#18181C]">
            <button
              type="button"
              onClick={() => zoomBy(1.3)}
              title="放大"
              className="cursor-pointer rounded-md p-1 text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-white/[0.07] dark:hover:text-zinc-100"
            >
              <Plus className="h-3 w-3" />
            </button>
            <button
              type="button"
              onClick={() => zoomBy(1 / 1.3)}
              title="缩小"
              className="cursor-pointer rounded-md p-1 text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-white/[0.07] dark:hover:text-zinc-100"
            >
              <Minus className="h-3 w-3" />
            </button>
            <button
              type="button"
              onClick={() => applyPreset('auto')}
              title="重置视野"
              className="cursor-pointer rounded-md p-1 text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-white/[0.07] dark:hover:text-zinc-100"
            >
              <RotateCcw className="h-3 w-3" />
            </button>
          </div>

          {onToggleFullscreen && (
            <button
              type="button"
              onClick={onToggleFullscreen}
              title={isFullscreen ? '退出全屏' : '全屏查看拓扑地图'}
              className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-zinc-200/90 bg-white px-2 py-1 text-[10.5px] font-medium text-zinc-600 transition hover:border-zinc-300 hover:bg-zinc-50 hover:text-zinc-950 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-300 dark:hover:border-white/[0.16] dark:hover:bg-white/[0.07] dark:hover:text-white"
            >
              {isFullscreen ? (
                <>
                  <Minimize2 className="h-3 w-3" />
                  <span>退出全屏</span>
                </>
              ) : (
                <>
                  <Maximize2 className="h-3 w-3" />
                  <span>全屏</span>
                </>
              )}
            </button>
          )}
        </div>
      </div>

      {/* Full-Bleed Interactive SVG Map */}
      <div
        ref={containerRef}
        style={{
          background: isDark
            ? 'radial-gradient(ellipse at 48% 46%, #102038 0%, #070e1b 100%)'
            : 'radial-gradient(ellipse at 48% 46%, #f4f8fc 0%, #e4edf7 100%)',
        }}
        className="relative min-h-0 flex-1 overflow-hidden"
      >
        <svg
          ref={svgRef}
          viewBox={`0 0 ${MAP_W} ${MAP_H}`}
          preserveAspectRatio="xMidYMid meet"
          onWheel={handleWheel}
          onMouseDown={handleMouseDown}
          onMouseMove={handleMouseMove}
          onMouseUp={handleMouseUp}
          onMouseLeave={() => {
            handleMouseUp()
            if (hoveredRouteKey) {
              setHoveredRouteKey(null)
              onHoverServer?.(null)
            }
            setHoveredHubCode(null)
          }}
          onClick={() => {
            if (!dragMovedRef.current && selectedKey) {
              onSelectServer(null)
            }
          }}
          className={`h-full w-full select-none ${dragging ? 'cursor-grabbing' : 'cursor-grab'}`}
        >
          <defs>
            <filter id="routeGlow" x="-25%" y="-25%" width="150%" height="150%">
              <feGaussianBlur stdDeviation="2.4" result="blur" />
              <feMerge>
                <feMergeNode in="blur" />
                <feMergeNode in="SourceGraphic" />
              </feMerge>
            </filter>
          </defs>

          <g
            transform={`translate(${transform.tx.toFixed(1)}, ${transform.ty.toFixed(1)}) scale(${transform.scale.toFixed(3)})`}
          >
            <path
              d={graticulePath}
              fill="none"
              stroke={
                isDark ? 'rgba(51, 65, 85, 0.28)' : 'rgba(148, 163, 184, 0.30)'
              }
              strokeWidth={0.55 * invScale}
            />

            {/* Countries */}
            <g>
              {precomputedCountries.map((c) => {
                const isDestActive = c.iso !== '' && c.iso === activeDestPlateIso
                const isInActive = c.iso !== '' && activeRoutePlateCountries.has(c.iso)
                const isTraversed = c.iso !== '' && traversedPlateCountries.has(c.iso)
                const fill = isDestActive
                  ? isDark
                    ? '#23508a'
                    : '#60a5fa'
                  : isInActive
                    ? isDark
                      ? '#1e4273'
                      : '#93c5fd'
                    : isTraversed
                      ? isDark
                        ? '#172e4c'
                        : '#bfdbfe'
                      : isDark
                        ? '#142033'
                        : '#dbe4f0'
                const stroke = isDestActive
                  ? isDark
                    ? '#7dd3fc'
                    : '#1d4ed8'
                  : isInActive
                    ? isDark
                      ? '#38bdf8'
                      : '#2563eb'
                    : isDark
                      ? '#273854'
                      : '#cbd5e1'
                return (
                  <path
                    key={c.id}
                    d={c.d}
                    fill={fill}
                    stroke={stroke}
                    strokeWidth={(isDestActive ? 1.15 : isInActive ? 0.95 : 0.48) * invScale}
                  />
                )
              })}
            </g>

            {/* Route Arcs */}
            <g>
              {orderedRoutes.map((item) => {
                const isActive = activeRouteKey === item.route.key
                const isDimmed = Boolean(activeRouteKey) && !isActive

                return (
                  <g
                    key={item.route.key}
                    onMouseEnter={(e) => {
                      e.stopPropagation()
                      setHoveredHubCode(null)
                      setHoveredRouteKey(item.route.key)
                      onHoverServer?.(item.route.key)
                    }}
                    onMouseLeave={() => {
                      setHoveredRouteKey(null)
                      onHoverServer?.(null)
                    }}
                    onClick={(e) => {
                      e.stopPropagation()
                      onSelectServer(
                        selectedKey === item.route.key ? null : item.route.key,
                      )
                    }}
                    className="cursor-pointer transition-opacity duration-150"
                  >
                    {item.segments.map((seg) => {
                      const isSec = Boolean(seg.secondary)
                      if (isSec && !isActive && activeRouteKey) return null
                      const baseOpacity = isDimmed
                        ? isDark
                          ? 0.08
                          : 0.12
                        : isActive
                          ? isSec
                            ? 0.65
                            : 1
                          : isSec
                            ? 0.28
                            : item.route.reachable
                              ? 0.84
                              : 0.48
                      const strokeW =
                        (isActive
                          ? isSec
                            ? 1.8
                            : 3.1
                          : isSec
                            ? 1.1
                            : item.premium
                              ? 2.05
                              : 1.55) * invScale

                      return (
                        <g key={seg.key}>
                          <path
                            d={seg.d}
                            fill="none"
                            stroke="transparent"
                            strokeWidth={11 * invScale}
                          />
                          {isActive && !isSec && (
                            <path
                              d={seg.d}
                              fill="none"
                              stroke={item.color}
                              strokeWidth={6.8 * invScale}
                              strokeOpacity={isDark ? 0.28 : 0.22}
                              strokeLinecap="round"
                              filter="url(#routeGlow)"
                            />
                          )}
                          <path
                            d={seg.d}
                            fill="none"
                            stroke={item.color}
                            strokeWidth={strokeW}
                            strokeOpacity={baseOpacity}
                            strokeLinecap="round"
                            strokeDasharray={
                              item.route.isDetour || isSec
                                ? `${5.5 * invScale} ${3.5 * invScale}`
                                : undefined
                            }
                            filter={
                              (isActive && !isSec) || item.premium
                                ? 'url(#routeGlow)'
                                : undefined
                            }
                          />
                          {isActive && !isSec && (
                            <path
                              d={seg.d}
                              fill="none"
                              stroke={isDark ? '#ffffff' : '#0f172a'}
                              strokeWidth={1.65 * invScale}
                              strokeOpacity={0.92}
                              strokeLinecap="round"
                              strokeDasharray={`${5 * invScale} ${13 * invScale}`}
                              className="route-flow-anim"
                            />
                          )}
                        </g>
                      )
                    })}
                  </g>
                )
              })}
            </g>

            {/* Hub Markers */}
            <g>
              {orderedHubs.map((hub) => {
                const isInActiveRoute = activeRouteHubIds.has(hub.id)
                const isActiveDest =
                  Boolean(activeRouteKey) && hub.id === activeDestHubId
                const isActiveHub =
                  hoveredHubCode === hub.id || isInActiveRoute
                const isDimmedHub = Boolean(activeRouteKey) && !isActiveHub
                const radius =
                  (hub.isOrigin
                    ? 5.2
                    : Math.min(
                        7.2,
                        3.6 + Math.sqrt(hub.destCount + hub.transitCount) * 1.2,
                      )) * invScale
                const dotColor =
                  isActiveDest && activeRenderedRoute
                    ? activeRenderedRoute.color
                    : hub.isOrigin
                      ? '#38bdf8'
                      : hub.destCount === 0 && hub.transitCount > 0
                        ? '#60a5fa'
                        : hub.bestLatencyMs > 0 && hub.bestLatencyMs <= 60
                          ? '#10b981'
                          : hub.bestLatencyMs > 0 && hub.bestLatencyMs <= 130
                            ? '#0ea5e9'
                            : hub.bestLatencyMs > 0 && hub.bestLatencyMs <= 220
                              ? '#f59e0b'
                              : '#f43f5e'
                const placement =
                  HUB_LABEL_OFFSET[hub.id] ??
                  HUB_LABEL_OFFSET[hub.countryCode] ?? {
                    dx: 8,
                    dy: 3,
                    anchor: 'start' as const,
                  }

                return (
                  <g
                    key={hub.id}
                    transform={`translate(${hub.x.toFixed(1)}, ${hub.y.toFixed(1)})`}
                    opacity={isDimmedHub ? (isDark ? 0.22 : 0.26) : 1}
                    onMouseEnter={(e) => {
                      e.stopPropagation()
                      if (hoveredRouteKey) {
                        setHoveredRouteKey(null)
                        onHoverServer?.(null)
                      }
                      setHoveredHubCode(hub.id)
                    }}
                    onMouseLeave={() => setHoveredHubCode(null)}
                    onClick={(e) => {
                      e.stopPropagation()
                      if (hub.servers.length === 1) {
                        onSelectServer(hub.servers[0].key)
                      } else if (onSelectCountry && hub.destCount > 0) {
                        onSelectCountry(hub.countryCode)
                      }
                    }}
                    className="cursor-pointer transition-opacity duration-150"
                  >
                    {isActiveDest && (
                      <circle
                        r={radius + 8.5 * invScale}
                        fill="none"
                        stroke={dotColor}
                        strokeWidth={1.6 * invScale}
                        strokeOpacity={0.85}
                      />
                    )}
                    {hub.isOrigin && (
                      <circle
                        r={radius + 6.5 * invScale}
                        fill="none"
                        stroke="#38bdf8"
                        strokeWidth={1.2 * invScale}
                        strokeDasharray={`${3 * invScale} ${2.5 * invScale}`}
                        strokeOpacity={0.7}
                      />
                    )}
                    <circle
                      r={(radius + 4 * invScale) * (isActiveHub ? 1.32 : 1)}
                      fill={dotColor}
                      fillOpacity={isActiveHub ? 0.36 : 0.18}
                    />
                    <circle
                      r={radius * (isActiveDest ? 1.15 : 1)}
                      fill={dotColor}
                      stroke={isDark ? '#08101d' : '#ffffff'}
                      strokeWidth={(isActiveDest ? 1.75 : 1.4) * invScale}
                    />
                    <text
                      x={(placement.dx * invScale).toFixed(1)}
                      y={(placement.dy * invScale).toFixed(1)}
                      textAnchor={placement.anchor}
                      fontSize={(isActiveHub && activeRouteKey ? 11.2 : 10.5) * invScale}
                      fontWeight={isActiveHub && activeRouteKey ? 700 : 600}
                      fontFamily="'Microsoft YaHei UI', 'PingFang SC', 'Segoe UI Variable Text', sans-serif"
                      fill={isDark ? '#f1f5f9' : '#0f172a'}
                      stroke={
                        isDark
                          ? 'rgba(8, 16, 29, 0.94)'
                          : 'rgba(255, 255, 255, 0.96)'
                      }
                      strokeWidth={3.2 * invScale}
                      strokeLinejoin="round"
                      paintOrder="stroke"
                    >
                      {hub.isOrigin
                        ? `探针·${hub.name}${hub.destCount > 0 ? ` (${hub.destCount})` : ''}`
                        : `${hub.name}${hub.destCount > 1 ? ` ×${hub.destCount}` : ''}`}
                    </text>
                  </g>
                )
              })}
            </g>
          </g>
        </svg>

        {/* Bottom-Left Focus HUD */}
        {activeRenderedRoute && !hoveredRoute && !hoveredHub && (
          <div className="pointer-events-none absolute bottom-2.5 left-3 z-20 flex max-w-[calc(100%-24px)] flex-wrap items-center gap-x-2.5 gap-y-1 rounded-xl border border-zinc-200/90 bg-white/94 px-3 py-1.5 text-[11px] shadow-[0_8px_24px_-8px_rgba(15,23,42,0.16)] backdrop-blur-md dark:border-white/[0.1] dark:bg-[#141418]/92 dark:shadow-[0_14px_34px_-10px_rgba(0,0,0,0.75)]">
            <span className="inline-flex shrink-0 items-center gap-1.5">
              <span
                className="h-2 w-2 rounded-full"
                style={{ backgroundColor: activeRenderedRoute.color }}
              />
              <span className="rounded bg-blue-500/12 px-1.5 py-0.5 text-[10px] font-semibold text-blue-700 dark:bg-blue-500/18 dark:text-blue-300">
                {isExternalHoverActive ? '预览拓扑' : '已聚焦'}
              </span>
            </span>

            <span className="max-w-[180px] truncate font-semibold text-zinc-900 dark:text-zinc-50">
              {activeRenderedRoute.route.name || maskHost(activeRenderedRoute.route.host)}
            </span>

            {activeRenderedRoute.route.rank > 0 && (
              <span className="num-tabular rounded border border-amber-500/25 bg-amber-500/12 px-1.5 py-0.5 text-[10px] font-bold leading-none text-amber-700 dark:text-amber-300">
                #{activeRenderedRoute.route.rank}
              </span>
            )}

            <span className="h-3 w-px bg-zinc-200/90 dark:bg-white/[0.1]" />

            <span className="max-w-[260px] truncate font-medium text-zinc-700 dark:text-zinc-200">
              {activeRenderedRoute.points.length >= 2
                ? activeRenderedRoute.points.map((p) => p.name).join(' → ')
                : formatCountryPathZh(
                    activeRenderedRoute.route.countryPath.length > 0
                      ? activeRenderedRoute.route.countryPath
                      : [
                          activeRenderedRoute.route.originCode || 'CN',
                          activeRenderedRoute.route.countryCode,
                        ].filter(Boolean),
                  ) ||
                  getCountryNameZh(
                    activeRenderedRoute.route.countryCode,
                    activeRenderedRoute.route.countryName,
                  )}
            </span>

            <span className="num-tabular font-semibold text-blue-600 dark:text-blue-400">
              {activeRenderedRoute.route.latencyMs > 0
                ? formatMs(activeRenderedRoute.route.latencyMs)
                : activeRenderedRoute.route.tested
                  ? '不可达'
                  : '待测'}
            </span>

            {activeRenderedRoute.route.hopCount > 0 && (
              <span className="num-tabular text-zinc-500 dark:text-zinc-400">
                {activeRenderedRoute.route.hopCount} 跳
              </span>
            )}

            {activeRenderedRoute.route.primaryCarrier && (
              <span className="rounded border border-zinc-200/80 bg-zinc-100/90 px-1.5 py-0.5 text-[10px] font-medium text-zinc-600 dark:border-white/[0.08] dark:bg-white/[0.06] dark:text-zinc-300">
                {activeRenderedRoute.route.primaryCarrier}
              </span>
            )}

            {activeRenderedRoute.route.isDetour && (
              <span className="inline-flex items-center gap-1 rounded border border-amber-500/30 bg-amber-500/12 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:border-amber-400/25 dark:bg-amber-500/15 dark:text-amber-300">
                <AlertTriangle className="h-2.5 w-2.5 shrink-0" />
                <span className="max-w-[160px] truncate">
                  {localizeCountryCodesInText(
                    activeRenderedRoute.route.detourReason,
                  ) || '检测到绕路'}
                </span>
              </span>
            )}
          </div>
        )}

        {/* Floating Tooltip for Hovered Route */}
        {hoveredRoute && (
          <div
            style={{
              left: Math.min(
                Math.max(10, tooltipPos.x + 14),
                (containerRef.current?.clientWidth ?? 700) - 260,
              ),
              top: Math.max(
                10,
                Math.min(
                  tooltipPos.y - 12,
                  (containerRef.current?.clientHeight ?? 360) - 188,
                ),
              ),
            }}
            className="pointer-events-none absolute z-30 w-64 rounded-xl border border-zinc-200/90 bg-white/96 p-2.5 text-[11px] shadow-[0_12px_32px_-8px_rgba(15,23,42,0.16)] backdrop-blur-md dark:border-white/[0.1] dark:bg-[#141418]/96 dark:shadow-[0_18px_42px_-12px_rgba(0,0,0,0.8)]"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="truncate font-semibold text-zinc-900 dark:text-zinc-50">
                {hoveredRoute.name || maskHost(hoveredRoute.host)}
              </span>
              {hoveredRoute.rank > 0 && (
                <span className="rounded-md border border-amber-500/25 bg-amber-500/12 px-1.5 py-0.5 text-[10px] font-bold text-amber-700 dark:text-amber-300">
                  #{hoveredRoute.rank}
                </span>
              )}
            </div>
            <div className="mt-0.5 truncate font-mono-code text-[10px] text-zinc-400 dark:text-zinc-500">
              {maskHost(hoveredRoute.host)}
              {hoveredRoute.resolvedIp ? ` · ${maskIP(hoveredRoute.resolvedIp)}` : ''}
            </div>
            {(() => {
              const cnName = getCountryNameZh(
                hoveredRoute.countryCode,
                hoveredRoute.countryName,
              )
              const city = (hoveredRoute.entryCity ?? '').trim()
              const showCity = Boolean(city) && city !== cnName && city !== `中国${cnName}`
              return (
                <div className="mt-1 flex items-center gap-1 text-[10.5px] text-zinc-600 dark:text-zinc-300">
                  <span className="shrink-0 text-zinc-400 dark:text-zinc-500">地区：</span>
                  <span className="truncate font-medium text-zinc-800 dark:text-zinc-100">
                    {cnName}
                    {showCity ? ` · ${city}` : ''}
                  </span>
                </div>
              )
            })()}
            <div className="mt-1.5 grid grid-cols-2 gap-1 text-[10.5px] text-zinc-600 dark:text-zinc-300">
              <div>
                TCPing：
                <strong className="text-blue-600 dark:text-blue-400">
                  {formatMs(hoveredRoute.latencyMs)}
                </strong>
              </div>
              <div>
                ICMP：<strong>{formatMs(hoveredRoute.icmpMs)}</strong>
              </div>
              <div>
                路由跳数：<strong>{hoveredRoute.hopCount || '—'} 跳</strong>
              </div>
              <div>
                丢包率：<strong>{hoveredRoute.packetLoss.toFixed(1)}%</strong>
              </div>
            </div>
            <div className="mt-1.5 flex flex-wrap items-center gap-1 border-t border-zinc-200/75 pt-1.5 text-[10.5px] dark:border-white/[0.07]">
              <span className="text-zinc-400 dark:text-zinc-500">路径：</span>
              <span className="font-medium text-zinc-700 dark:text-zinc-200">
                {hoveredRenderedRoute && hoveredRenderedRoute.points.length >= 2
                  ? hoveredRenderedRoute.points.map((p) => p.name).join(' → ')
                  : formatCountryPathZh(
                      hoveredRoute.countryPath.length > 0
                        ? hoveredRoute.countryPath
                        : [hoveredRoute.originCode || 'CN', hoveredRoute.countryCode].filter(Boolean),
                    ) ||
                    getCountryNameZh(
                      hoveredRoute.countryCode,
                      hoveredRoute.countryName,
                    )}
              </span>
            </div>
            {hoveredRoute.primaryCarrier && (
              <div className="mt-0.5 text-[10px] text-zinc-500 dark:text-zinc-400">
                骨干：{hoveredRoute.primaryCarrier}
              </div>
            )}
            {hoveredRoute.isDetour && (
              <div className="mt-1 flex items-center gap-1 text-[10px] text-rose-500 dark:text-rose-400">
                <AlertTriangle className="h-3 w-3 shrink-0" />
                <span className="truncate">
                  {localizeCountryCodesInText(hoveredRoute.detourReason) ||
                    '检测到绕路'}
                </span>
              </div>
            )}
          </div>
        )}

        {/* Floating Tooltip for Hovered Hub */}
        {!hoveredRoute && hoveredHub && (
          <div
            style={{
              left: Math.min(
                Math.max(10, tooltipPos.x + 14),
                (containerRef.current?.clientWidth ?? 700) - 240,
              ),
              top: Math.max(
                10,
                Math.min(
                  tooltipPos.y - 10,
                  (containerRef.current?.clientHeight ?? 360) - 135,
                ),
              ),
            }}
            className="pointer-events-none absolute z-30 w-56 rounded-xl border border-zinc-200/90 bg-white/96 p-2.5 text-[11px] shadow-[0_12px_32px_-8px_rgba(15,23,42,0.16)] backdrop-blur-md dark:border-white/[0.1] dark:bg-[#141418]/96 dark:shadow-[0_18px_42px_-12px_rgba(0,0,0,0.8)]"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="font-semibold text-zinc-900 dark:text-zinc-50">
                {hoveredHub.fullName || hoveredHub.name}
              </span>
              <span className="shrink-0 rounded-md border border-blue-500/25 bg-blue-500/10 px-1.5 py-0.5 text-[10px] font-medium text-blue-700 dark:border-blue-400/25 dark:bg-blue-500/15 dark:text-blue-300">
                {hoveredHub.isOrigin
                  ? '探测源枢纽'
                  : hoveredHub.destCount > 0
                    ? '目标机房'
                    : '途经节点'}
              </span>
            </div>
            <div className="mt-1 space-y-0.5 text-[10.5px] text-zinc-600 dark:text-zinc-300">
              {hoveredHub.originLabels.length > 0 && (
                <div className="truncate">
                  探针：{hoveredHub.originLabels.join('、')}
                </div>
              )}
              {hoveredHub.destCount > 0 && (
                <div>目标服务器：{hoveredHub.destCount} 台</div>
              )}
              {hoveredHub.transitCount > 0 && (
                <div>途经路由：{hoveredHub.transitCount} 条</div>
              )}
              {hoveredHub.bestLatencyMs > 0 && (
                <div>
                  最低延迟：
                  <strong className="text-emerald-600 dark:text-emerald-400">
                    {formatMs(hoveredHub.bestLatencyMs)}
                  </strong>
                </div>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
