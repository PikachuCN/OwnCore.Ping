import { createPortal } from 'react-dom'
import {
  AlertTriangle,
  CheckCircle2,
  Info,
  X,
  XCircle,
} from 'lucide-react'
import type { ToastItem } from '../types/api'
import { cn } from './ui'

interface ToastContainerProps {
  toasts: ToastItem[]
  onDismiss: (id: string) => void
}

export function ToastContainer({ toasts, onDismiss }: ToastContainerProps) {
  if (toasts.length === 0 || typeof document === 'undefined') return null

  return createPortal(
    <div
      aria-live="polite"
      className="pointer-events-none fixed bottom-4 right-4 z-[80] flex w-full max-w-sm flex-col gap-2"
    >
      {toasts.map((t) => {
        const Icon =
          t.type === 'success'
            ? CheckCircle2
            : t.type === 'warning'
              ? AlertTriangle
              : t.type === 'error'
                ? XCircle
                : Info
        const iconClass =
          t.type === 'success'
            ? 'text-emerald-500'
            : t.type === 'warning'
              ? 'text-amber-500'
              : t.type === 'error'
                ? 'text-rose-500'
                : 'text-blue-500'

        return (
          <div
            key={t.id}
            className={cn(
              'toast-enter pointer-events-auto flex items-start gap-2.5 rounded-xl border border-zinc-200/90 bg-white/96 px-3.5 py-2.5 shadow-[0_12px_32px_-8px_rgba(15,23,42,0.18)] backdrop-blur-md dark:border-white/[0.1] dark:bg-[#141418]/96 dark:shadow-[0_18px_42px_-12px_rgba(0,0,0,0.85)]',
            )}
          >
            <Icon className={cn('mt-0.5 h-4 w-4 shrink-0', iconClass)} strokeWidth={1.75} />
            <div className="min-w-0 flex-1">
              <div className="text-[12.5px] font-semibold text-zinc-900 dark:text-zinc-100">
                {t.title}
              </div>
              {t.detail && (
                <p className="mt-0.5 text-[11.5px] leading-snug text-zinc-500 dark:text-zinc-400">
                  {t.detail}
                </p>
              )}
            </div>
            <button
              type="button"
              onClick={() => onDismiss(t.id)}
              aria-label="关闭通知"
              className="cursor-pointer rounded-md p-0.5 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700 dark:hover:bg-white/[0.08] dark:hover:text-zinc-200"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )
      })}
    </div>,
    document.body,
  )
}
