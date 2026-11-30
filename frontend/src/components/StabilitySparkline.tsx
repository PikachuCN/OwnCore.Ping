export interface SparklinePoint {
  avgMs: number
  reachable: boolean
}

function buildSparklineGeometry(
  points: SparklinePoint[] | undefined,
  width = 86,
  height = 22,
): {
  linePath: string
  areaPath: string
  outageDots: Array<{ x: number; y: number }>
  hasData: boolean
} {
  const list = (points ?? []).slice(-36)
  if (list.length === 0) {
    return { linePath: '', areaPath: '', outageDots: [], hasData: false }
  }
  const vals = list.map((p) => (p.reachable && p.avgMs > 0 ? p.avgMs : 0))
  const positive = vals.filter((v) => v > 0)
  const minV = positive.length > 0 ? Math.min(...positive) : 0
  const maxV = positive.length > 0 ? Math.max(...positive) : 100
  const span = Math.max(12, maxV - minV)
  const padY = 3
  const innerH = height - padY * 2
  const stepX = list.length > 1 ? width / (list.length - 1) : 0

  const coords: Array<{ x: number; y: number; ok: boolean }> = list.map((p, i) => {
    const x = list.length > 1 ? i * stepX : width / 2
    if (!p.reachable || p.avgMs <= 0) {
      return { x, y: height - padY, ok: false }
    }
    const norm = (p.avgMs - minV) / span
    const y = height - padY - norm * innerH
    return { x, y, ok: true }
  })

  const outageDots = coords
    .filter((c) => !c.ok)
    .map((c) => ({ x: c.x, y: height - padY - 1 }))

  const okCoords = coords.filter((c) => c.ok)
  if (okCoords.length === 0) {
    return { linePath: '', areaPath: '', outageDots, hasData: true }
  }

  let linePath = ''
  let prevOk = false
  for (const c of coords) {
    if (!c.ok) {
      prevOk = false
      continue
    }
    linePath += `${prevOk ? 'L' : 'M'}${c.x.toFixed(1)},${c.y.toFixed(1)} `
    prevOk = true
  }

  const first = okCoords[0]
  const last = okCoords[okCoords.length - 1]
  const areaPath =
    okCoords.length >= 2
      ? `M${first.x.toFixed(1)},${(height - 1).toFixed(1)} ` +
        okCoords.map((c) => `L${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(' ') +
        ` L${last.x.toFixed(1)},${(height - 1).toFixed(1)} Z`
      : ''

  return { linePath: linePath.trim(), areaPath, outageDots, hasData: true }
}

interface StabilitySparklineProps {
  points?: SparklinePoint[]
  grade?: string
  width?: number
  height?: number
  className?: string
}

export function StabilitySparkline({
  points,
  grade,
  width = 88,
  height = 24,
  className,
}: StabilitySparklineProps) {
  const geom = buildSparklineGeometry(points, width, height)

  if (!geom.hasData) {
    return (
      <div
        style={{ width, height }}
        className={`flex items-center justify-center text-[10px] text-zinc-400 dark:text-zinc-600 ${className ?? ''}`}
      >
        —
      </div>
    )
  }

  const strokeColor =
    grade === 'excellent'
      ? '#10b981'
      : grade === 'good'
        ? '#3b82f6'
        : grade === 'fair'
          ? '#f59e0b'
          : '#f43f5e'

  const fillColor =
    grade === 'excellent'
      ? 'rgba(16, 185, 129, 0.14)'
      : grade === 'good'
        ? 'rgba(59, 130, 246, 0.14)'
        : grade === 'fair'
          ? 'rgba(245, 158, 11, 0.15)'
          : 'rgba(244, 63, 94, 0.15)'

  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      className={`overflow-visible ${className ?? ''}`}
      aria-hidden="true"
    >
      {geom.areaPath && <path d={geom.areaPath} fill={fillColor} />}
      {geom.linePath && (
        <path
          d={geom.linePath}
          fill="none"
          stroke={strokeColor}
          strokeWidth={1.6}
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      )}
      {geom.outageDots.map((dot, idx) => (
        <circle key={idx} cx={dot.x} cy={dot.y} r={2} fill="#f43f5e" />
      ))}
    </svg>
  )
}
