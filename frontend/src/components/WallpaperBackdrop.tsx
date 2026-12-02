import { useEffect, useState } from 'react'
import type { GlassTuning, ThemeMode } from '../types/api'
import {
  normalizeGlassTuning,
  type EffectiveBackdrop,
} from '../utils/appearance'

export interface WallpaperBackdropProps {
  backdrop: EffectiveBackdrop
  tuning?: GlassTuning | null
  theme: ThemeMode
}

/**
 * Full-window backdrop canvas rendered at z-0 beneath the Liquid Glass topbar,
 * sidebar, login view, and content surfaces so GPU backdrop-filter refracts the
 * active wallpaper or optical skin mesh in real time.
 */
export function WallpaperBackdrop({
  backdrop,
  tuning,
  theme,
}: WallpaperBackdropProps) {
  const [failedUrl, setFailedUrl] = useState<string | null>(null)
  const [loadedUrl, setLoadedUrl] = useState<string | null>(null)

  useEffect(() => {
    setFailedUrl(null)
  }, [backdrop.imageUrl])

  if (backdrop.kind === 'none') {
    return null
  }

  const norm = normalizeGlassTuning(tuning)
  const blurPx = norm.wallpaperBlurPx
  const scrimAlpha = Math.max(0, Math.min(0.85, norm.scrimOpacity / 100))
  const fitClass = norm.fit === 'contain' ? 'object-contain' : 'object-cover'

  // Slightly scale blurred cover images so Gaussian blur never bleeds transparent edges
  const blurScale = blurPx > 0 && norm.fit === 'cover' ? 1.06 : 1

  const showImage =
    backdrop.kind === 'image' &&
    Boolean(backdrop.imageUrl) &&
    failedUrl !== backdrop.imageUrl

  return (
    <div
      data-wallpaper-backdrop="true"
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 z-0 select-none overflow-hidden"
    >
      {/* Layer 1: Image Wallpaper or Pure CSS Optical Gradient Mesh */}
      {showImage ? (
        <img
          src={backdrop.imageUrl}
          alt=""
          draggable={false}
          onLoad={() => setLoadedUrl(backdrop.imageUrl ?? null)}
          onError={() => setFailedUrl(backdrop.imageUrl ?? null)}
          className={`h-full w-full transition-opacity duration-300 ${fitClass} ${
            loadedUrl === backdrop.imageUrl ? 'opacity-100' : 'opacity-95'
          }`}
          style={{
            filter: blurPx > 0 ? `blur(${blurPx}px)` : undefined,
            transform: blurScale > 1 ? `scale(${blurScale})` : undefined,
            willChange: blurPx > 0 ? 'filter, transform' : undefined,
          }}
        />
      ) : backdrop.kind === 'css' && backdrop.backdropCss ? (
        <div
          className="h-full w-full transition-[background,filter] duration-300"
          style={{
            background: backdrop.backdropCss,
            filter: blurPx > 0 ? `blur(${Math.round(blurPx * 0.8)}px)` : undefined,
            transform: blurPx > 0 ? 'scale(1.04)' : undefined,
          }}
        />
      ) : null}

      {/* Layer 2: Adaptive Theme Readability Veil + Soft Vignette */}
      <div
        className="absolute inset-0 transition-colors duration-200"
        style={{
          background:
            theme === 'dark'
              ? `radial-gradient(ellipse 110% 95% at 50% 42%, rgba(9, 9, 11, ${(scrimAlpha * 0.78).toFixed(3)}) 0%, rgba(9, 9, 11, ${Math.min(0.92, scrimAlpha * 1.15).toFixed(3)}) 100%)`
              : `radial-gradient(ellipse 110% 95% at 50% 42%, rgba(251, 251, 253, ${(scrimAlpha * 0.84).toFixed(3)}) 0%, rgba(244, 246, 251, ${Math.min(0.92, scrimAlpha * 1.1).toFixed(3)}) 100%)`,
        }}
      />
    </div>
  )
}
