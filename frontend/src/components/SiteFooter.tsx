import { ShieldCheck } from 'lucide-react'
import {
  resolveIcpUrl,
  resolvePublicSecurityUrl,
  sanitizeFilingText,
} from '../utils/icp'
import { cn } from './ui'

export interface SiteFooterProps {
  enabled?: boolean
  icpNumber?: string
  icpUrl?: string
  publicSecurityNumber?: string
  preview?: boolean
  className?: string
}

export function SiteFooter({
  enabled,
  icpNumber,
  icpUrl,
  publicSecurityNumber,
  preview = false,
  className,
}: SiteFooterProps) {
  if (!enabled) return null

  const trimmedIcp = sanitizeFilingText(icpNumber)
  const trimmedMps = sanitizeFilingText(publicSecurityNumber)
  if (!trimmedIcp && !trimmedMps) return null

  const resolvedIcpUrl = resolveIcpUrl(icpUrl)
  const resolvedMpsUrl = resolvePublicSecurityUrl(trimmedMps)

  return (
    <footer
      aria-label="站点备案信息"
      className={cn(
        preview
          ? 'w-full rounded-xl border border-zinc-200/85 bg-white/85 px-4 py-2 dark:border-white/[0.08] dark:bg-[#111114]/90'
          : 'liquid-glass-footer relative z-20 shrink-0 border-t px-4 py-1.5',
        className,
      )}
    >
      <div className="mx-auto flex flex-wrap items-center justify-center gap-x-3 gap-y-1 text-center text-[11.5px] leading-5 text-zinc-500 dark:text-zinc-400">
        {trimmedIcp && (
          <a
            href={resolvedIcpUrl}
            target="_blank"
            rel="noopener noreferrer nofollow"
            title="前往工业和信息化部政务服务平台核验 ICP 备案信息"
            className="num-tabular inline-flex items-center gap-1.5 text-zinc-500 underline-offset-4 transition-colors hover:text-zinc-900 hover:underline dark:text-zinc-400 dark:hover:text-zinc-100"
          >
            <span>{trimmedIcp}</span>
          </a>
        )}

        {trimmedIcp && trimmedMps && (
          <span
            aria-hidden="true"
            className="hidden h-3 w-px bg-zinc-300/80 sm:inline-block dark:bg-white/[0.12]"
          />
        )}

        {trimmedMps && (
          <a
            href={resolvedMpsUrl}
            target="_blank"
            rel="noopener noreferrer nofollow"
            title="前往全国互联网安全管理服务平台核验公安联网备案信息"
            className="num-tabular inline-flex items-center gap-1.5 text-zinc-500 underline-offset-4 transition-colors hover:text-zinc-900 hover:underline dark:text-zinc-400 dark:hover:text-zinc-100"
          >
            <ShieldCheck
              className="h-3.5 w-3.5 shrink-0 text-zinc-400 dark:text-zinc-500"
              strokeWidth={1.75}
              aria-hidden="true"
            />
            <span>{trimmedMps}</span>
          </a>
        )}
      </div>
    </footer>
  )
}
