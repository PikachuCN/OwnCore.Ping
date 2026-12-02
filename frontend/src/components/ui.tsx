import {
  forwardRef,
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ButtonHTMLAttributes,
  type HTMLAttributes,
  type InputHTMLAttributes,
  type KeyboardEvent as ReactKeyboardEvent,
  type MouseEvent,
  type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown, Loader2, Minus, X } from 'lucide-react'

export function cn(
  ...classes: Array<string | false | null | undefined>
): string {
  return classes.filter(Boolean).join(' ')
}

/* -------------------------------------------------------------------------- */
/* BrandLogo (Geometric SVG, Zero Emoji)                                      */
/* -------------------------------------------------------------------------- */

export function BrandLogo({ className = 'h-7 w-7' }: { className?: string }) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 32 32"
      fill="none"
      className={cn('shrink-0', className)}
      aria-hidden="true"
    >
      <rect
        width="32"
        height="32"
        rx="8"
        className="fill-zinc-900 dark:fill-[#16161B]"
      />
      <rect
        x="0.75"
        y="0.75"
        width="30.5"
        height="30.5"
        rx="7.25"
        className="stroke-zinc-800 dark:stroke-white/[0.12]"
        strokeWidth="1.5"
      />
      <circle
        cx="16"
        cy="16"
        r="10"
        stroke="#3B82F6"
        strokeOpacity="0.38"
        strokeWidth="1.5"
      />
      <circle
        cx="16"
        cy="16"
        r="6"
        stroke="#3B82F6"
        strokeOpacity="0.82"
        strokeWidth="1.6"
      />
      <circle cx="16" cy="16" r="2.5" fill="#10B981" />
      <path
        d="M16 6V9.5M26 16H22.5M16 26V22.5M6 16H9.5"
        stroke="#60A5FA"
        strokeWidth="1.4"
        strokeLinecap="round"
      />
    </svg>
  )
}

/* -------------------------------------------------------------------------- */
/* SurfaceCard                                                                */
/* -------------------------------------------------------------------------- */

export type SurfacePadding = 'none' | 'sm' | 'md' | 'lg'
export type SurfaceTone =
  | 'default'
  | 'subtle'
  | 'accent'
  | 'success'
  | 'warning'
  | 'danger'

export interface SurfaceCardProps extends HTMLAttributes<HTMLDivElement> {
  padding?: SurfacePadding
  interactive?: boolean
  tone?: SurfaceTone
}

const SURFACE_PADDING: Record<SurfacePadding, string> = {
  none: '',
  sm: 'p-3',
  md: 'p-4',
  lg: 'p-5',
}

export const SurfaceCard = forwardRef<HTMLDivElement, SurfaceCardProps>(
  function SurfaceCard(
    {
      padding = 'md',
      interactive = false,
      tone = 'default',
      className,
      children,
      ...rest
    },
    ref,
  ) {
    return (
      <div
        ref={ref}
        data-surface-tone={tone}
        className={cn(
          'liquid-glass-card rounded-2xl border',
          SURFACE_PADDING[padding],
          interactive && 'card-interactive cursor-pointer',
          className,
        )}
        {...rest}
      >
        {children}
      </div>
    )
  },
)

/* -------------------------------------------------------------------------- */
/* PageHeader                                                                 */
/* -------------------------------------------------------------------------- */

export interface PageHeaderProps {
  title: string
  description?: string
  step?: string
  actions?: ReactNode
  meta?: ReactNode
  className?: string
}

export function PageHeader({
  title,
  description,
  step,
  actions,
  meta,
  className,
}: PageHeaderProps) {
  return (
    <header
      className={cn(
        'flex flex-wrap items-start justify-between gap-3',
        className,
      )}
    >
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          {step && (
            <span className="num-tabular inline-flex items-center rounded-md border border-zinc-200/90 bg-zinc-100/90 px-1.5 py-0.5 font-mono-code text-[10.5px] font-semibold tracking-wider text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400">
              {step}
            </span>
          )}
          <h1 className="truncate text-[20px] font-semibold leading-tight tracking-[-0.02em] text-zinc-950 dark:text-zinc-50">
            {title}
          </h1>
          {meta && <div className="flex flex-wrap items-center gap-1.5">{meta}</div>}
        </div>
        {description && (
          <p className="mt-1 text-[12.5px] leading-relaxed text-zinc-500 dark:text-zinc-400">
            {description}
          </p>
        )}
      </div>

      {actions && (
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          {actions}
        </div>
      )}
    </header>
  )
}

/* -------------------------------------------------------------------------- */
/* SectionHeader                                                              */
/* -------------------------------------------------------------------------- */

export interface SectionHeaderProps {
  icon?: ReactNode
  title: string
  subtitle?: string
  right?: ReactNode
  className?: string
}

export function SectionHeader({
  icon,
  title,
  subtitle,
  right,
  className,
}: SectionHeaderProps) {
  return (
    <div
      className={cn(
        'flex flex-wrap items-center justify-between gap-2.5',
        className,
      )}
    >
      <div className="flex min-w-0 items-center gap-2">
        {icon && (
          <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg border border-zinc-200/80 bg-zinc-50 text-zinc-600 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-zinc-300">
            {icon}
          </span>
        )}
        <div className="min-w-0">
          <h2 className="truncate text-[13.5px] font-semibold tracking-[-0.01em] text-zinc-900 dark:text-zinc-100">
            {title}
          </h2>
          {subtitle && (
            <p className="truncate text-[11.5px] text-zinc-500 dark:text-zinc-400">
              {subtitle}
            </p>
          )}
        </div>
      </div>

      {right && (
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          {right}
        </div>
      )}
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* Button                                                                     */
/* -------------------------------------------------------------------------- */

export type ButtonVariant =
  | 'primary'
  | 'accent'
  | 'secondary'
  | 'ghost'
  | 'danger'
export type ButtonSize = 'xs' | 'sm' | 'md'

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  loading?: boolean
}

const BUTTON_VARIANT: Record<ButtonVariant, string> = {
  primary:
    'border-zinc-900 bg-zinc-900 text-white shadow-[0_1px_2px_rgba(0,0,0,0.14)] hover:bg-zinc-800 dark:border-white/90 dark:bg-zinc-100 dark:text-zinc-950 dark:hover:bg-white',
  accent:
    'border-blue-600/90 bg-blue-600 text-white shadow-[0_1px_2px_rgba(37,99,235,0.28),inset_0_1px_0_rgba(255,255,255,0.16)] hover:bg-blue-500 dark:border-blue-500/80 dark:bg-blue-600 dark:hover:bg-blue-500',
  secondary:
    'border-zinc-200/90 bg-white text-zinc-700 shadow-[0_1px_1px_rgba(15,23,42,0.03)] hover:border-zinc-300 hover:bg-zinc-50 hover:text-zinc-950 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-200 dark:hover:border-white/[0.16] dark:hover:bg-white/[0.07] dark:hover:text-white',
  ghost:
    'border-transparent bg-transparent text-zinc-600 hover:bg-zinc-100/90 hover:text-zinc-950 dark:text-zinc-400 dark:hover:bg-white/[0.06] dark:hover:text-zinc-100',
  danger:
    'border-rose-500/25 bg-rose-500/10 text-rose-700 hover:border-rose-500/40 hover:bg-rose-500/18 dark:border-rose-500/30 dark:bg-rose-500/12 dark:text-rose-300 dark:hover:bg-rose-500/20',
}

const BUTTON_SIZE: Record<ButtonSize, string> = {
  xs: 'h-7 rounded-lg px-2.5 text-[11.5px] gap-1.5',
  sm: 'h-8 rounded-lg px-3 text-[12.5px] gap-1.5',
  md: 'h-9 rounded-xl px-3.5 text-[13px] gap-2',
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(
  function Button(
    {
      variant = 'secondary',
      size = 'sm',
      loading = false,
      disabled,
      type = 'button',
      className,
      children,
      ...rest
    },
    ref,
  ) {
    return (
      <button
        ref={ref}
        type={type}
        disabled={disabled || loading}
        className={cn(
          'inline-flex shrink-0 cursor-pointer select-none items-center justify-center whitespace-nowrap border font-medium transition-all duration-150 active:scale-[0.98] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500/35 disabled:cursor-not-allowed disabled:opacity-45 disabled:active:scale-100',
          BUTTON_VARIANT[variant],
          BUTTON_SIZE[size],
          className,
        )}
        {...rest}
      >
        {loading && <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin" />}
        {children}
      </button>
    )
  },
)

/* -------------------------------------------------------------------------- */
/* ToggleSwitch                                                               */
/* -------------------------------------------------------------------------- */

export interface ToggleSwitchProps {
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  label?: string
  description?: string
  badge?: ReactNode
  className?: string
}

export function ToggleSwitch({
  checked,
  onChange,
  disabled = false,
  label,
  description,
  badge,
  className,
}: ToggleSwitchProps) {
  const id = useId()

  const switchTrack = (
    <button
      id={id}
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      onClick={() => {
        if (!disabled) onChange(!checked)
      }}
      className={cn(
        'relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border border-transparent transition-colors duration-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500/35 disabled:cursor-not-allowed disabled:opacity-45',
        checked
          ? 'bg-blue-600 dark:bg-blue-500'
          : 'bg-zinc-300/90 hover:bg-zinc-300 dark:bg-zinc-700/80 dark:hover:bg-zinc-600/80',
      )}
    >
      <span
        className={cn(
          'pointer-events-none inline-block h-4 w-4 rounded-full bg-white shadow-[0_1px_3px_rgba(0,0,0,0.28)] transition-transform duration-200 ease-[cubic-bezier(0.34,1.56,0.64,1)]',
          checked ? 'translate-x-4' : 'translate-x-0.5',
        )}
      />
    </button>
  )

  if (!label && !description) {
    return <span className={cn('inline-flex items-center', className)}>{switchTrack}</span>
  }

  return (
    <div
      className={cn(
        'flex items-center justify-between gap-3',
        disabled && 'opacity-55',
        className,
      )}
    >
      <label
        htmlFor={id}
        className={cn(
          'min-w-0 flex-1 select-none',
          disabled ? 'cursor-not-allowed' : 'cursor-pointer',
        )}
      >
        <div className="flex flex-wrap items-center gap-1.5">
          {label && (
            <span className="text-[12.5px] font-medium text-zinc-800 dark:text-zinc-200">
              {label}
            </span>
          )}
          {badge}
        </div>
        {description && (
          <p className="mt-0.5 text-[11.5px] leading-snug text-zinc-500 dark:text-zinc-400">
            {description}
          </p>
        )}
      </label>
      {switchTrack}
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* SegmentedControl                                                           */
/* -------------------------------------------------------------------------- */

export interface SegmentedOption<T extends string> {
  value: T
  label: string
  icon?: ReactNode
  hint?: string
  badge?: string | number
}

export interface SegmentedControlProps<T extends string> {
  options: Array<SegmentedOption<T>>
  value: T
  onChange: (value: T) => void
  size?: 'xs' | 'sm'
  fullWidth?: boolean
  className?: string
}

export function SegmentedControl<T extends string>({
  options,
  value,
  onChange,
  size = 'sm',
  fullWidth = false,
  className,
}: SegmentedControlProps<T>) {
  return (
    <div
      role="tablist"
      className={cn(
        'inline-flex items-center gap-0.5 rounded-lg border border-zinc-200/80 bg-zinc-200/55 p-0.5 dark:border-white/[0.08] dark:bg-white/[0.05]',
        fullWidth && 'flex w-full',
        className,
      )}
    >
      {options.map((opt) => {
        const active = opt.value === value
        return (
          <button
            key={opt.value}
            type="button"
            role="tab"
            aria-selected={active}
            title={opt.hint}
            onClick={() => onChange(opt.value)}
            className={cn(
              'inline-flex cursor-pointer select-none items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-all duration-150',
              size === 'xs'
                ? 'h-6 px-2 text-[11px]'
                : 'h-7 px-2.5 text-[12px]',
              fullWidth && 'flex-1',
              active
                ? 'bg-white/95 text-zinc-950 shadow-[0_1px_2px_rgba(15,23,42,0.08)] dark:bg-white/[0.14] dark:text-zinc-50 dark:shadow-[0_1px_2px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.1)]'
                : 'text-zinc-600 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100',
            )}
          >
            {opt.icon && <span className="shrink-0">{opt.icon}</span>}
            <span>{opt.label}</span>
            {opt.badge !== undefined && (
              <span
                className={cn(
                  'num-tabular rounded px-1 py-[1px] text-[10px] leading-none',
                  active
                    ? 'bg-zinc-100 text-zinc-600 dark:bg-white/[0.09] dark:text-zinc-300'
                    : 'bg-zinc-200/70 text-zinc-500 dark:bg-white/[0.05] dark:text-zinc-500',
                )}
              >
                {opt.badge}
              </span>
            )}
          </button>
        )
      })}
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* FieldInput                                                                 */
/* -------------------------------------------------------------------------- */

export interface FieldInputProps
  extends Omit<InputHTMLAttributes<HTMLInputElement>, 'size'> {
  label?: string
  hint?: string
  suffix?: ReactNode
  mono?: boolean
  inputSize?: 'sm' | 'md'
  containerClassName?: string
}

export const FieldInput = forwardRef<HTMLInputElement, FieldInputProps>(
  function FieldInput(
    {
      label,
      hint,
      suffix,
      mono = false,
      inputSize = 'sm',
      containerClassName,
      className,
      id: providedId,
      ...rest
    },
    ref,
  ) {
    const autoId = useId()
    const id = providedId ?? autoId

    return (
      <div className={cn('flex flex-col gap-1', containerClassName)}>
        {label && (
          <label
            htmlFor={id}
            className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300"
          >
            {label}
          </label>
        )}
        <div className="relative flex items-center">
          <input
            ref={ref}
            id={id}
            className={cn(
              'w-full rounded-lg border border-zinc-200/90 bg-white px-2.5 text-[12.5px] text-zinc-900 outline-none transition placeholder:text-zinc-400 focus:border-blue-500 focus:ring-2 focus:ring-blue-500/15 disabled:cursor-not-allowed disabled:opacity-50 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100 dark:placeholder:text-zinc-500 dark:focus:border-blue-500/80 dark:focus:ring-blue-500/20',
              inputSize === 'md' ? 'h-9' : 'h-8',
              mono && 'font-mono-code num-tabular text-[12px]',
              suffix ? 'pr-12' : '',
              className,
            )}
            {...rest}
          />
          {suffix && (
            <span className="pointer-events-none absolute right-2.5 select-none text-[11px] font-medium text-zinc-400 dark:text-zinc-500">
              {suffix}
            </span>
          )}
        </div>
        {hint && (
          <p className="text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
            {hint}
          </p>
        )}
      </div>
    )
  },
)

/* -------------------------------------------------------------------------- */
/* NumberField                                                                */
/* -------------------------------------------------------------------------- */

export interface NumberFieldProps {
  label?: string
  hint?: string
  suffix?: string
  value: number
  min?: number
  max?: number
  step?: number
  disabled?: boolean
  className?: string
  onChange: (value: number) => void
}

export function NumberField({
  label,
  hint,
  suffix,
  value,
  min,
  max,
  step = 1,
  disabled = false,
  className,
  onChange,
}: NumberFieldProps) {
  const id = useId()

  const clamp = (raw: number) => {
    let next = raw
    if (min !== undefined && next < min) next = min
    if (max !== undefined && next > max) next = max
    return next
  }

  return (
    <div className={cn('flex flex-col gap-1', className)}>
      {label && (
        <label
          htmlFor={id}
          className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300"
        >
          {label}
        </label>
      )}
      <div className="relative flex items-center">
        <input
          id={id}
          type="number"
          value={Number.isFinite(value) ? value : 0}
          min={min}
          max={max}
          step={step}
          disabled={disabled}
          onChange={(e) => {
            const parsed = Number(e.target.value)
            if (Number.isFinite(parsed)) {
              onChange(parsed)
            }
          }}
          onBlur={(e) => {
            const parsed = Number(e.target.value)
            const safe = Number.isFinite(parsed) ? clamp(parsed) : clamp(0)
            if (safe !== value) {
              onChange(safe)
            }
          }}
          className={cn(
            'num-tabular h-8 w-full rounded-lg border border-zinc-200/90 bg-white px-2.5 font-mono-code text-[12.5px] text-zinc-900 outline-none transition focus:border-blue-500 focus:ring-2 focus:ring-blue-500/15 disabled:cursor-not-allowed disabled:opacity-50 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100 dark:focus:border-blue-500/80 dark:focus:ring-blue-500/20',
            suffix ? 'pr-12' : '',
          )}
        />
        {suffix && (
          <span className="pointer-events-none absolute right-2.5 select-none text-[11px] font-medium text-zinc-400 dark:text-zinc-500">
            {suffix}
          </span>
        )}
      </div>
      {hint && (
        <p className="text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
          {hint}
        </p>
      )}
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* FieldSelect                                                                */
/* -------------------------------------------------------------------------- */

export interface SelectOption {
  value: string
  label: string
  badge?: string | number
  description?: string
  disabled?: boolean
}

export interface FieldSelectProps {
  label?: string
  hint?: string
  placeholder?: string
  value: string
  onChange: (value: string) => void
  options: SelectOption[]
  disabled?: boolean
  size?: 'sm' | 'md'
  className?: string
}

interface SelectMenuCoords {
  top?: number
  bottom?: number
  left: number
  minWidth: number
  maxWidth: number
  maxHeight: number
  placement: 'down' | 'up'
}

export function FieldSelect({
  label,
  hint,
  placeholder,
  value,
  onChange,
  options,
  disabled = false,
  size = 'sm',
  className,
}: FieldSelectProps) {
  const id = useId()
  const labelId = `${id}-label`
  const listboxId = `${id}-listbox`

  const [open, setOpen] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)
  const [coords, setCoords] = useState<SelectMenuCoords | null>(null)

  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const menuRef = useRef<HTMLDivElement | null>(null)
  const listRef = useRef<HTMLDivElement | null>(null)
  const typeaheadRef = useRef<{ buffer: string; timer: number | null }>({
    buffer: '',
    timer: null,
  })

  const selectedIndex = useMemo(
    () => options.findIndex((opt) => opt.value === value),
    [options, value],
  )
  const selectedOption = selectedIndex >= 0 ? options[selectedIndex] : undefined

  const findNextEnabledIndex = useCallback(
    (start: number, delta: 1 | -1): number => {
      if (options.length === 0) return -1
      for (let step = 0; step < options.length; step++) {
        const idx = (start + delta * step + options.length) % options.length
        if (!options[idx]?.disabled) return idx
      }
      return -1
    },
    [options],
  )

  const findBoundaryEnabledIndex = useCallback(
    (edge: 'first' | 'last'): number => {
      if (options.length === 0) return -1
      if (edge === 'first') {
        return options.findIndex((o) => !o.disabled)
      }
      for (let i = options.length - 1; i >= 0; i--) {
        if (!options[i]?.disabled) return i
      }
      return -1
    },
    [options],
  )

  const updatePosition = useCallback(() => {
    const trigger = triggerRef.current
    if (!trigger || typeof window === 'undefined') return
    const rect = trigger.getBoundingClientRect()
    const margin = 8
    const gap = 6
    const maxViewportW = Math.max(120, window.innerWidth - margin * 2)
    const minWidth = Math.min(Math.max(rect.width, 136), maxViewportW)
    const maxWidth = Math.max(minWidth, Math.min(360, maxViewportW))

    const measuredW = menuRef.current?.offsetWidth ?? minWidth
    const effectiveW = Math.min(maxWidth, Math.max(minWidth, measuredW))
    const left = Math.max(
      margin,
      Math.min(rect.left, window.innerWidth - effectiveW - margin),
    )

    const spaceBelow = Math.max(0, window.innerHeight - rect.bottom - margin - gap)
    const spaceAbove = Math.max(0, rect.top - margin - gap)
    const menuChromeY = 10 // border (2px) + p-1 vertical padding (8px)
    const estimatedHeight = Math.min(280, Math.max(46, options.length * 34 + menuChromeY))
    const openUpward =
      spaceBelow < Math.min(220, estimatedHeight) && spaceAbove > spaceBelow
    const availableSpace = openUpward ? spaceAbove : spaceBelow
    const maxHeight = Math.max(
      88,
      Math.min(272, Math.floor(availableSpace - menuChromeY)),
    )

    const next: SelectMenuCoords = openUpward
      ? {
          bottom: Math.max(margin, window.innerHeight - rect.top + gap),
          left,
          minWidth,
          maxWidth,
          maxHeight,
          placement: 'up',
        }
      : {
          top: rect.bottom + gap,
          left,
          minWidth,
          maxWidth,
          maxHeight,
          placement: 'down',
        }

    setCoords((prev) => {
      if (
        prev &&
        prev.placement === next.placement &&
        prev.top === next.top &&
        prev.bottom === next.bottom &&
        Math.abs(prev.left - next.left) < 0.5 &&
        Math.abs(prev.minWidth - next.minWidth) < 0.5 &&
        Math.abs(prev.maxWidth - next.maxWidth) < 0.5 &&
        Math.abs(prev.maxHeight - next.maxHeight) < 0.5
      ) {
        return prev
      }
      return next
    })
  }, [options.length])

  useEffect(() => {
    if (disabled && open) {
      setOpen(false)
    }
  }, [disabled, open])

  useEffect(() => {
    return () => {
      if (typeaheadRef.current.timer !== null) {
        window.clearTimeout(typeaheadRef.current.timer)
      }
    }
  }, [])

  const openMenu = useCallback(
    (preferredIndex?: number) => {
      if (disabled) return
      const initial =
        preferredIndex !== undefined &&
        preferredIndex >= 0 &&
        !options[preferredIndex]?.disabled
          ? preferredIndex
          : selectedIndex >= 0 && !options[selectedIndex]?.disabled
            ? selectedIndex
            : findBoundaryEnabledIndex('first')
      setActiveIndex(Math.max(0, initial))
      setOpen(true)
    },
    [disabled, findBoundaryEnabledIndex, options, selectedIndex],
  )

  useLayoutEffect(() => {
    if (!open) return
    updatePosition()
  }, [open, updatePosition, options])

  // Re-clamp horizontal alignment once the portaled menu measures its true content width.
  useLayoutEffect(() => {
    if (!open || !coords) return
    updatePosition()
  }, [open, coords?.placement, updatePosition])

  useEffect(() => {
    if (!open) return

    const handleOutside = (e: globalThis.MouseEvent) => {
      const target = e.target as Node | null
      if (!target) return
      if (
        triggerRef.current?.contains(target) ||
        menuRef.current?.contains(target)
      ) {
        return
      }
      setOpen(false)
    }

    const handleKeyCapture = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        setOpen(false)
        triggerRef.current?.focus()
      } else if (e.key === 'Tab') {
        setOpen(false)
      }
    }

    const handleResize = () => updatePosition()

    const handleScroll = (e: Event) => {
      const target = e.target as Node | null
      if (target && menuRef.current?.contains(target)) {
        return
      }
      const rect = triggerRef.current?.getBoundingClientRect()
      if (
        rect &&
        (rect.bottom < 0 ||
          rect.top > window.innerHeight ||
          rect.right < 0 ||
          rect.left > window.innerWidth)
      ) {
        setOpen(false)
        return
      }
      updatePosition()
    }

    window.addEventListener('mousedown', handleOutside)
    window.addEventListener('keydown', handleKeyCapture, true)
    window.addEventListener('resize', handleResize)
    window.addEventListener('scroll', handleScroll, true)
    return () => {
      window.removeEventListener('mousedown', handleOutside)
      window.removeEventListener('keydown', handleKeyCapture, true)
      window.removeEventListener('resize', handleResize)
      window.removeEventListener('scroll', handleScroll, true)
    }
  }, [open, updatePosition])

  useEffect(() => {
    if (!open || !listRef.current) return
    const el = listRef.current.querySelector<HTMLElement>(
      `[data-select-option-idx="${activeIndex}"]`,
    )
    el?.scrollIntoView({ block: 'nearest' })
  }, [open, activeIndex])

  const handleSelect = useCallback(
    (nextVal: string) => {
      if (nextVal !== value) {
        onChange(nextVal)
      }
      setOpen(false)
      triggerRef.current?.focus()
    },
    [onChange, value],
  )

  const handleTriggerKeyDown = (e: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (disabled) return

    if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (!open) {
        openMenu()
        return
      }
      const next = findNextEnabledIndex(activeIndex + 1, 1)
      if (next >= 0) setActiveIndex(next)
      return
    }

    if (e.key === 'ArrowUp') {
      e.preventDefault()
      if (!open) {
        openMenu()
        return
      }
      const prev = findNextEnabledIndex(activeIndex - 1, -1)
      if (prev >= 0) setActiveIndex(prev)
      return
    }

    if (e.key === 'Home' && open) {
      e.preventDefault()
      const first = findBoundaryEnabledIndex('first')
      if (first >= 0) setActiveIndex(first)
      return
    }

    if (e.key === 'End' && open) {
      e.preventDefault()
      const last = findBoundaryEnabledIndex('last')
      if (last >= 0) setActiveIndex(last)
      return
    }

    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      if (!open) {
        openMenu()
        return
      }
      const targetOpt = options[activeIndex]
      if (targetOpt && !targetOpt.disabled) {
        handleSelect(targetOpt.value)
      } else {
        setOpen(false)
      }
      return
    }

    // Typeahead quick jump for printable single keys
    if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
      if (typeaheadRef.current.timer !== null) {
        window.clearTimeout(typeaheadRef.current.timer)
      }
      const nextBuffer = (typeaheadRef.current.buffer + e.key).toLowerCase()
      typeaheadRef.current.buffer = nextBuffer
      typeaheadRef.current.timer = window.setTimeout(() => {
        typeaheadRef.current.buffer = ''
        typeaheadRef.current.timer = null
      }, 500)

      const matchIdx =
        options.findIndex(
          (o) => !o.disabled && o.label.toLowerCase().startsWith(nextBuffer),
        ) !== -1
          ? options.findIndex(
              (o) => !o.disabled && o.label.toLowerCase().startsWith(nextBuffer),
            )
          : options.findIndex(
              (o) => !o.disabled && o.label.toLowerCase().includes(nextBuffer),
            )

      if (matchIdx >= 0) {
        setActiveIndex(matchIdx)
        if (!open) {
          onChange(options[matchIdx].value)
        }
      }
    }
  }

  return (
    <div className={cn('flex flex-col gap-1', className)}>
      {label && (
        <label
          id={labelId}
          htmlFor={id}
          className="text-[11.5px] font-medium text-zinc-700 dark:text-zinc-300"
        >
          {label}
        </label>
      )}
      <div className="relative">
        <button
          ref={triggerRef}
          id={id}
          type="button"
          role="combobox"
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-controls={open ? listboxId : undefined}
          aria-labelledby={label ? labelId : undefined}
          disabled={disabled}
          onClick={() => {
            if (open) {
              setOpen(false)
            } else {
              openMenu()
            }
          }}
          onKeyDown={handleTriggerKeyDown}
          className={cn(
            'liquid-glass-control group flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg border px-2.5 text-left text-[12.5px] text-zinc-900 outline-none transition-all duration-150 focus-visible:border-blue-500 focus-visible:ring-2 focus-visible:ring-blue-500/20 disabled:cursor-not-allowed disabled:opacity-50 dark:text-zinc-100 dark:focus-visible:border-blue-400/80 dark:focus-visible:ring-blue-500/25',
            size === 'md' ? 'h-9' : 'h-8',
            open &&
              '!border-blue-500/65 ring-2 ring-blue-500/18 dark:!border-blue-400/60 dark:ring-blue-500/22',
          )}
        >
          <span className="flex min-w-0 flex-1 items-center gap-1.5">
            <span
              className={cn(
                'num-tabular truncate',
                !selectedOption && 'text-zinc-400 dark:text-zinc-500',
              )}
            >
              {selectedOption ? selectedOption.label : placeholder ?? ''}
            </span>
            {selectedOption?.badge !== undefined && (
              <span className="num-tabular shrink-0 rounded-md bg-zinc-200/75 px-1.5 py-[1px] font-mono-code text-[10px] font-medium leading-tight text-zinc-600 dark:bg-white/[0.08] dark:text-zinc-300">
                {selectedOption.badge}
              </span>
            )}
          </span>
          <ChevronDown
            className={cn(
              'h-3.5 w-3.5 shrink-0 text-zinc-400 transition-transform duration-150 group-hover:text-zinc-600 dark:text-zinc-500 dark:group-hover:text-zinc-300',
              open && 'rotate-180 !text-blue-500 dark:!text-blue-400',
            )}
            strokeWidth={1.8}
          />
        </button>

        {open &&
          coords &&
          typeof document !== 'undefined' &&
          createPortal(
            <div
              ref={menuRef}
              id={listboxId}
              role="listbox"
              aria-labelledby={label ? labelId : undefined}
              onClick={(e) => e.stopPropagation()}
              onMouseDown={(e) => e.stopPropagation()}
              style={{
                top: coords.top,
                bottom: coords.bottom,
                left: coords.left,
                minWidth: coords.minWidth,
                maxWidth: coords.maxWidth,
              }}
              className={cn(
                'liquid-glass-popover fixed z-[70] flex flex-col overflow-hidden rounded-xl border p-1',
                coords.placement === 'up'
                  ? 'dropdown-enter-up'
                  : 'dropdown-enter-down',
              )}
            >
              <div
                ref={listRef}
                style={{ maxHeight: coords.maxHeight }}
                className="flex flex-col gap-0.5 overflow-y-auto overscroll-contain"
              >
                {options.length === 0 ? (
                  <div className="px-2.5 py-3 text-center text-[11.5px] text-zinc-400 dark:text-zinc-500">
                    暂无可选项
                  </div>
                ) : (
                  options.map((opt, idx) => {
                    const selected = opt.value === value
                    const highlighted = idx === activeIndex
                    return (
                      <button
                        key={`${opt.value}::${idx}`}
                        type="button"
                        role="option"
                        aria-selected={selected}
                        disabled={opt.disabled}
                        data-select-option-idx={idx}
                        title={opt.label}
                        onMouseDown={(e) => e.preventDefault()}
                        onMouseEnter={() => {
                          if (!opt.disabled) setActiveIndex(idx)
                        }}
                        onClick={() => {
                          if (opt.disabled) return
                          handleSelect(opt.value)
                        }}
                        className={cn(
                          'flex w-full cursor-pointer items-center justify-between gap-2.5 rounded-lg px-2.5 py-1.5 text-left text-[12.5px] transition-colors duration-100 disabled:cursor-not-allowed disabled:opacity-45',
                          selected
                            ? highlighted
                              ? 'bg-blue-500/[0.15] font-medium text-blue-700 dark:bg-blue-500/[0.22] dark:text-blue-200'
                              : 'bg-blue-500/[0.1] font-medium text-blue-700 dark:bg-blue-500/[0.15] dark:text-blue-300'
                            : highlighted
                              ? 'bg-zinc-900/[0.06] text-zinc-950 dark:bg-white/[0.08] dark:text-white'
                              : 'text-zinc-700 hover:bg-zinc-900/[0.05] hover:text-zinc-950 dark:text-zinc-200 dark:hover:bg-white/[0.07] dark:hover:text-white',
                        )}
                      >
                        <div className="min-w-0 flex-1">
                          <div className="num-tabular truncate leading-snug">
                            {opt.label}
                          </div>
                          {opt.description && (
                            <div className="mt-0.5 truncate text-[10.5px] font-normal text-zinc-400 dark:text-zinc-500">
                              {opt.description}
                            </div>
                          )}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          {opt.badge !== undefined && (
                            <span
                              className={cn(
                                'num-tabular rounded-md px-1.5 py-[1px] font-mono-code text-[10.5px] font-medium leading-tight',
                                selected
                                  ? 'bg-blue-500/15 text-blue-700 dark:bg-blue-400/20 dark:text-blue-200'
                                  : 'bg-zinc-200/75 text-zinc-500 dark:bg-white/[0.08] dark:text-zinc-400',
                              )}
                            >
                              {opt.badge}
                            </span>
                          )}
                          <span className="flex h-3.5 w-3.5 shrink-0 items-center justify-center">
                            {selected && (
                              <Check
                                className="h-3.5 w-3.5 text-blue-600 dark:text-blue-400"
                                strokeWidth={2.25}
                              />
                            )}
                          </span>
                        </div>
                      </button>
                    )
                  })
                )}
              </div>
            </div>,
            document.body,
          )}
      </div>
      {hint && (
        <p className="text-[11px] leading-snug text-zinc-500 dark:text-zinc-400">
          {hint}
        </p>
      )}
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* KpiTile                                                                    */
/* -------------------------------------------------------------------------- */

export type KpiTone = 'default' | 'accent' | 'emerald' | 'amber' | 'rose'

export interface KpiTileProps {
  label: string
  value: ReactNode
  sub?: ReactNode
  tone?: KpiTone
  icon?: ReactNode
  className?: string
  onClick?: () => void
}

const KPI_VALUE_TONE: Record<KpiTone, string> = {
  default: 'text-zinc-950 dark:text-zinc-50',
  accent: 'text-blue-600 dark:text-blue-400',
  emerald: 'text-emerald-600 dark:text-emerald-400',
  amber: 'text-amber-600 dark:text-amber-400',
  rose: 'text-rose-600 dark:text-rose-400',
}

const KPI_DOT_TONE: Record<KpiTone, string> = {
  default: 'bg-zinc-400/70 dark:bg-zinc-600',
  accent: 'bg-blue-500',
  emerald: 'bg-emerald-500',
  amber: 'bg-amber-500',
  rose: 'bg-rose-500',
}

export function KpiTile({
  label,
  value,
  sub,
  tone = 'default',
  icon,
  className,
  onClick,
}: KpiTileProps) {
  return (
    <div
      onClick={onClick}
      className={cn(
        'liquid-glass-card flex flex-col justify-between rounded-xl border px-3.5 py-3',
        onClick && 'card-interactive cursor-pointer',
        className,
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <span
            className={cn('h-1.5 w-1.5 shrink-0 rounded-full', KPI_DOT_TONE[tone])}
          />
          <span className="truncate text-[11.5px] font-medium text-zinc-500 dark:text-zinc-400">
            {label}
          </span>
        </div>
        {icon && (
          <span className="shrink-0 text-zinc-400 dark:text-zinc-500">
            {icon}
          </span>
        )}
      </div>

      <div
        className={cn(
          'num-tabular mt-1.5 truncate text-[19px] font-semibold leading-tight tracking-[-0.02em]',
          KPI_VALUE_TONE[tone],
        )}
      >
        {value}
      </div>

      {sub && (
        <div className="mt-1 truncate text-[11px] text-zinc-500 dark:text-zinc-400">
          {sub}
        </div>
      )}
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* Badge                                                                      */
/* -------------------------------------------------------------------------- */

export type BadgeTone =
  | 'neutral'
  | 'accent'
  | 'emerald'
  | 'amber'
  | 'rose'
  | 'violet'

export interface BadgeProps {
  tone?: BadgeTone
  dot?: boolean
  size?: 'xs' | 'sm'
  className?: string
  title?: string
  children: ReactNode
}

const BADGE_TONE: Record<BadgeTone, string> = {
  neutral:
    'border-zinc-200/90 bg-zinc-100/90 text-zinc-600 dark:border-white/[0.08] dark:bg-white/[0.06] dark:text-zinc-300',
  accent:
    'border-blue-500/25 bg-blue-500/10 text-blue-700 dark:border-blue-400/25 dark:bg-blue-500/15 dark:text-blue-300',
  emerald:
    'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:border-emerald-400/25 dark:bg-emerald-500/15 dark:text-emerald-300',
  amber:
    'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:border-amber-400/25 dark:bg-amber-500/15 dark:text-amber-300',
  rose:
    'border-rose-500/30 bg-rose-500/10 text-rose-700 dark:border-rose-400/25 dark:bg-rose-500/15 dark:text-rose-300',
  violet:
    'border-violet-500/25 bg-violet-500/10 text-violet-700 dark:border-violet-400/25 dark:bg-violet-500/15 dark:text-violet-300',
}

const BADGE_DOT: Record<BadgeTone, string> = {
  neutral: 'bg-zinc-400 dark:bg-zinc-500',
  accent: 'bg-blue-500 dark:bg-blue-400',
  emerald: 'bg-emerald-500 dark:bg-emerald-400',
  amber: 'bg-amber-500 dark:bg-amber-400',
  rose: 'bg-rose-500 dark:bg-rose-400',
  violet: 'bg-violet-500 dark:bg-violet-400',
}

export function Badge({
  tone = 'neutral',
  dot = false,
  size = 'sm',
  className,
  title,
  children,
}: BadgeProps) {
  return (
    <span
      title={title}
      className={cn(
        'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md border font-medium leading-none',
        size === 'xs'
          ? 'px-1.5 py-[3px] text-[10px]'
          : 'px-2 py-1 text-[11px]',
        BADGE_TONE[tone],
        className,
      )}
    >
      {dot && (
        <span
          className={cn('h-1.5 w-1.5 shrink-0 rounded-full', BADGE_DOT[tone])}
        />
      )}
      {children}
    </span>
  )
}

/* -------------------------------------------------------------------------- */
/* EmptyState                                                                 */
/* -------------------------------------------------------------------------- */

export interface EmptyStateProps {
  icon: ReactNode
  title: string
  description: string
  actions?: ReactNode
  className?: string
}

export function EmptyState({
  icon,
  title,
  description,
  actions,
  className,
}: EmptyStateProps) {
  return (
    <div
      className={cn(
        'flex flex-col items-center justify-center rounded-2xl border border-dashed border-zinc-200/90 bg-white/60 px-6 py-12 text-center dark:border-white/[0.09] dark:bg-[#111114]/70',
        className,
      )}
    >
      <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-zinc-200/90 bg-zinc-50 text-zinc-500 shadow-[0_1px_2px_rgba(15,23,42,0.04)] dark:border-white/[0.08] dark:bg-[#18181C] dark:text-zinc-400">
        {icon}
      </div>
      <h3 className="mt-3.5 text-[14.5px] font-semibold tracking-[-0.01em] text-zinc-900 dark:text-zinc-100">
        {title}
      </h3>
      <p className="mt-1.5 max-w-md text-[12.5px] leading-relaxed text-zinc-500 dark:text-zinc-400">
        {description}
      </p>
      {actions && (
        <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
          {actions}
        </div>
      )}
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* SettingRow                                                                 */
/* -------------------------------------------------------------------------- */

export interface SettingRowProps {
  label: string
  description?: string
  control: ReactNode
  borderTop?: boolean
  className?: string
}

export function SettingRow({
  label,
  description,
  control,
  borderTop = false,
  className,
}: SettingRowProps) {
  return (
    <div
      className={cn(
        'flex flex-wrap items-center justify-between gap-4 py-2.5',
        borderTop &&
          'border-t border-zinc-200/75 pt-3.5 dark:border-white/[0.06]',
        className,
      )}
    >
      <div className="min-w-0 flex-1">
        <div className="text-[13px] font-medium text-zinc-900 dark:text-zinc-100">
          {label}
        </div>
        {description && (
          <p className="mt-0.5 text-[11.5px] leading-relaxed text-zinc-500 dark:text-zinc-400">
            {description}
          </p>
        )}
      </div>
      <div className="shrink-0">{control}</div>
    </div>
  )
}

/* -------------------------------------------------------------------------- */
/* CheckBox                                                                   */
/* -------------------------------------------------------------------------- */

export interface CheckBoxProps {
  checked: boolean
  indeterminate?: boolean
  disabled?: boolean
  onToggle: (e: MouseEvent<HTMLButtonElement>) => void
  title?: string
  ariaLabel?: string
  className?: string
}

export function CheckBox({
  checked,
  indeterminate = false,
  disabled = false,
  onToggle,
  title,
  ariaLabel,
  className,
}: CheckBoxProps) {
  const active = checked || indeterminate
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={indeterminate ? 'mixed' : checked}
      aria-label={ariaLabel ?? title}
      title={title}
      disabled={disabled}
      onClick={(e) => {
        e.stopPropagation()
        if (!disabled) onToggle(e)
      }}
      className={cn(
        'inline-flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded-[5px] border transition-all duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-blue-500/35 disabled:cursor-not-allowed disabled:opacity-45',
        active
          ? 'border-blue-600 bg-blue-600 text-white shadow-[0_1px_2px_rgba(37,99,235,0.28)] dark:border-blue-500 dark:bg-blue-500'
          : 'border-zinc-300 bg-white hover:border-zinc-400 dark:border-white/[0.16] dark:bg-[#18181C] dark:hover:border-white/[0.32]',
        className,
      )}
    >
      {indeterminate ? (
        <Minus className="h-3 w-3" strokeWidth={2.75} />
      ) : checked ? (
        <Check className="h-3 w-3" strokeWidth={2.75} />
      ) : null}
    </button>
  )
}

/* -------------------------------------------------------------------------- */
/* ModalDialog                                                                */
/* -------------------------------------------------------------------------- */

export interface ModalDialogProps {
  open: boolean
  title: string
  subtitle?: string
  onClose: () => void
  maxWidthClass?: string
  footer?: ReactNode
  children: ReactNode
}

export function ModalDialog({
  open,
  title,
  subtitle,
  onClose,
  maxWidthClass = 'max-w-xl',
  footer,
  children,
}: ModalDialogProps) {
  useEffect(() => {
    if (!open) return
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [open, onClose])

  if (!open || typeof document === 'undefined') return null
  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onClick={onClose}
      className="backdrop-enter fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/50 px-4 py-6 backdrop-blur-[2px] dark:bg-black/72"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className={cn(
          'modal-enter liquid-glass-modal flex max-h-[88vh] w-full flex-col overflow-hidden rounded-2xl border',
          maxWidthClass,
        )}
      >
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-zinc-200/80 px-5 py-3.5 dark:border-white/[0.08]">
          <div className="min-w-0">
            <h3 className="truncate text-[14.5px] font-semibold tracking-[-0.015em] text-zinc-950 dark:text-zinc-50">
              {title}
            </h3>
            {subtitle && (
              <p className="mt-0.5 truncate text-[11.5px] text-zinc-500 dark:text-zinc-400">
                {subtitle}
              </p>
            )}
          </div>
          <Button
            variant="ghost"
            size="xs"
            onClick={onClose}
            aria-label="关闭弹窗"
            className="h-7 w-7 px-0"
          >
            <X className="h-4 w-4" />
          </Button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
          {children}
        </div>

        {footer && (
          <div className="flex shrink-0 items-center justify-end gap-2 border-t border-zinc-200/80 bg-zinc-50/70 px-5 py-3 dark:border-white/[0.07] dark:bg-black/25">
            {footer}
          </div>
        )}
      </div>
    </div>,
    document.body,
  )
}
