import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
} from 'react'
import { createPortal } from 'react-dom'
import { CornerDownLeft, History, Search, X } from 'lucide-react'
import { usePrivacy } from '../utils/privacy'
import { CountryBadge } from './CountryBadge'
import { cn } from './ui'

export interface SearchSuggestionItem {
  value: string
  label: string
  category: string
  sublabel?: string
  countryCode?: string
  statusDot?: 'emerald' | 'rose' | 'neutral'
}

export interface SearchSuggestInputProps {
  value: string
  onChange: (value: string) => void
  suggestions: SearchSuggestionItem[]
  placeholder?: string
  storageKey?: string
  size?: 'xs' | 'sm'
  className?: string
  inputClassName?: string
  ariaLabel?: string
}

const MAX_RECENT_ITEMS = 5
const MAX_ITEMS_PER_CATEGORY_EMPTY = 8
const MAX_ITEMS_PER_CATEGORY_FILTERED = 15

function readRecentHistory(storageKey?: string): string[] {
  if (!storageKey || typeof window === 'undefined') return []
  try {
    const raw = window.localStorage.getItem(storageKey)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter((item): item is string => typeof item === 'string' && item.trim().length > 0)
      .slice(0, MAX_RECENT_ITEMS)
  } catch {
    return []
  }
}

function writeRecentHistory(storageKey: string | undefined, items: string[]): void {
  if (!storageKey || typeof window === 'undefined') return
  try {
    if (items.length === 0) {
      window.localStorage.removeItem(storageKey)
    } else {
      window.localStorage.setItem(storageKey, JSON.stringify(items.slice(0, MAX_RECENT_ITEMS)))
    }
  } catch {
    // Ignore storage quota or private mode failures.
  }
}

interface PopoverCoords {
  top?: number
  bottom?: number
  left: number
  width: number
  popoverMaxHeight: number
  listMaxHeight: number
}

export function SearchSuggestInput({
  value,
  onChange,
  suggestions,
  placeholder = '搜索...',
  storageKey,
  size = 'sm',
  className,
  inputClassName,
  ariaLabel,
}: SearchSuggestInputProps) {
  const { maskText } = usePrivacy()
  const [open, setOpen] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)
  const [recent, setRecent] = useState<string[]>(() => readRecentHistory(storageKey))
  const [coords, setCoords] = useState<PopoverCoords | null>(null)

  const wrapperRef = useRef<HTMLDivElement | null>(null)
  const inputRef = useRef<HTMLInputElement | null>(null)
  const dropdownRef = useRef<HTMLDivElement | null>(null)
  const listRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    setRecent(readRecentHistory(storageKey))
  }, [storageKey])

  const recordRecent = useCallback(
    (rawVal: string) => {
      const trimmed = rawVal.trim()
      if (!storageKey || !trimmed) return
      setRecent((prev) => {
        const next = [
          trimmed,
          ...prev.filter((item) => item.toLowerCase() !== trimmed.toLowerCase()),
        ].slice(0, MAX_RECENT_ITEMS)
        writeRecentHistory(storageKey, next)
        return next
      })
    },
    [storageKey],
  )

  const clearRecent = useCallback(() => {
    setRecent([])
    writeRecentHistory(storageKey, [])
  }, [storageKey])

  const dedupedSuggestions = useMemo(() => {
    const seen = new Set<string>()
    const result: SearchSuggestionItem[] = []
    for (const item of suggestions) {
      const key = item.value.trim().toLowerCase()
      if (!key || seen.has(key)) continue
      seen.add(key)
      result.push(item)
    }
    return result
  }, [suggestions])

  const { groupedSections, flatItems } = useMemo(() => {
    const q = value.trim().toLowerCase()
    const tokens = q ? q.split(/\s+/).filter(Boolean) : []
    const filtered =
      tokens.length === 0
        ? dedupedSuggestions
        : dedupedSuggestions.filter((item) => {
            const haystack = [
              item.label,
              item.value,
              item.sublabel ?? '',
              item.category,
              item.countryCode ?? '',
            ]
              .join(' ')
              .toLowerCase()
            return tokens.every((tok) => haystack.includes(tok))
          })

    const perCategoryLimit =
      tokens.length === 0 ? MAX_ITEMS_PER_CATEGORY_EMPTY : MAX_ITEMS_PER_CATEGORY_FILTERED
    const byCategory = new Map<string, SearchSuggestionItem[]>()
    for (const item of filtered) {
      const cat = item.category || '建议'
      const bucket = byCategory.get(cat)
      if (!bucket) {
        byCategory.set(cat, [item])
      } else if (bucket.length < perCategoryLimit) {
        bucket.push(item)
      }
    }

    const sections: Array<{
      category: string
      entries: Array<{ item: SearchSuggestionItem; flatIndex: number }>
    }> = []
    const flat: SearchSuggestionItem[] = []
    for (const [category, items] of byCategory.entries()) {
      const entries = items.map((item) => {
        const flatIndex = flat.length
        flat.push(item)
        return { item, flatIndex }
      })
      sections.push({ category, entries })
    }
    return { groupedSections: sections, flatItems: flat }
  }, [dedupedSuggestions, value])

  useEffect(() => {
    setActiveIndex(0)
  }, [value, open])

  const updatePosition = useCallback(() => {
    if (!wrapperRef.current || typeof window === 'undefined') return
    const rect = wrapperRef.current.getBoundingClientRect()
    const margin = 8
    const gap = 6
    const footerReserve = 42
    const width = Math.min(Math.max(rect.width, 280), window.innerWidth - margin * 2)
    const left = Math.max(margin, Math.min(rect.left, window.innerWidth - width - margin))
    const spaceBelow = Math.max(0, window.innerHeight - rect.bottom - margin - gap)
    const spaceAbove = Math.max(0, rect.top - margin - gap)

    const openUpward = spaceBelow < 280 && spaceAbove > spaceBelow
    const availableSpace = openUpward ? spaceAbove : spaceBelow
    const popoverMaxHeight = Math.max(120, Math.min(360, availableSpace))
    const listMaxHeight = Math.max(80, Math.min(320, popoverMaxHeight - footerReserve))

    if (openUpward) {
      setCoords({
        bottom: Math.max(margin, window.innerHeight - rect.top + gap),
        left,
        width,
        popoverMaxHeight,
        listMaxHeight,
      })
    } else {
      setCoords({
        top: rect.bottom + gap,
        left,
        width,
        popoverMaxHeight,
        listMaxHeight,
      })
    }
  }, [])

  useLayoutEffect(() => {
    if (!open) return
    updatePosition()
  }, [open, updatePosition, value, flatItems.length, recent.length])

  useEffect(() => {
    if (!open) return
    const handleOutside = (e: MouseEvent) => {
      const target = e.target as Node | null
      if (!target) return
      if (
        wrapperRef.current?.contains(target) ||
        dropdownRef.current?.contains(target)
      ) {
        return
      }
      setOpen(false)
    }
    const handleViewportChange = () => updatePosition()

    window.addEventListener('mousedown', handleOutside)
    window.addEventListener('resize', handleViewportChange)
    window.addEventListener('scroll', handleViewportChange, true)
    return () => {
      window.removeEventListener('mousedown', handleOutside)
      window.removeEventListener('resize', handleViewportChange)
      window.removeEventListener('scroll', handleViewportChange, true)
    }
  }, [open, updatePosition])

  useEffect(() => {
    if (!open || !listRef.current) return
    const el = listRef.current.querySelector<HTMLElement>(
      `[data-suggest-idx="${activeIndex}"]`,
    )
    el?.scrollIntoView({ block: 'nearest' })
  }, [open, activeIndex])

  const selectValue = useCallback(
    (nextVal: string) => {
      onChange(nextVal)
      recordRecent(nextVal)
      setOpen(false)
    },
    [onChange, recordRecent],
  )

  const handleKeyDown = (e: ReactKeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Escape') {
      if (open) {
        e.preventDefault()
        setOpen(false)
      }
      return
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (!open) {
        setOpen(true)
        setActiveIndex(0)
        return
      }
      if (flatItems.length > 0) {
        setActiveIndex((prev) => (prev + 1) % flatItems.length)
      }
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      if (!open) {
        setOpen(true)
        setActiveIndex(Math.max(0, flatItems.length - 1))
        return
      }
      if (flatItems.length > 0) {
        setActiveIndex((prev) => (prev - 1 + flatItems.length) % flatItems.length)
      }
      return
    }
    if (e.key === 'Enter' && open) {
      if (flatItems[activeIndex]) {
        e.preventDefault()
        selectValue(flatItems[activeIndex].value)
      } else if (value.trim()) {
        recordRecent(value)
        setOpen(false)
      }
    }
  }

  const showRecent = Boolean(storageKey) && value.trim() === '' && recent.length > 0
  const hasContent = showRecent || groupedSections.length > 0
  const isXs = size === 'xs'

  return (
    <div ref={wrapperRef} className={cn('relative inline-block', className)}>
      <Search
        className={cn(
          'pointer-events-none absolute top-1/2 -translate-y-1/2 text-zinc-400 dark:text-zinc-500',
          isXs ? 'left-2 h-3 w-3' : 'left-2.5 h-3.5 w-3.5',
        )}
        strokeWidth={1.75}
      />
      <input
        ref={inputRef}
        type="text"
        role="combobox"
        aria-expanded={open}
        aria-autocomplete="list"
        aria-label={ariaLabel ?? placeholder}
        value={value}
        onFocus={() => setOpen(true)}
        onClick={() => setOpen(true)}
        onChange={(e) => {
          onChange(e.target.value)
          if (!open) setOpen(true)
        }}
        onKeyDown={handleKeyDown}
        placeholder={placeholder}
        className={cn(
          'w-full rounded-lg border border-zinc-200/90 bg-white text-zinc-900 outline-none transition placeholder:text-zinc-400 focus:border-blue-500 focus:ring-2 focus:ring-blue-500/15 dark:border-white/[0.09] dark:bg-[#18181C] dark:text-zinc-100 dark:placeholder:text-zinc-500 dark:focus:border-blue-500/80 dark:focus:ring-blue-500/20',
          isXs ? 'h-7 pl-7 text-[11.5px]' : 'h-8 pl-8 text-[12px]',
          value ? (isXs ? 'pr-6' : 'pr-7') : 'pr-2.5',
          inputClassName,
        )}
      />
      {value && (
        <button
          type="button"
          aria-label="清空搜索"
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => {
            onChange('')
            inputRef.current?.focus()
            setOpen(true)
          }}
          className={cn(
            'absolute top-1/2 -translate-y-1/2 inline-flex cursor-pointer items-center justify-center rounded text-zinc-400 transition-colors hover:bg-zinc-100 hover:text-zinc-700 dark:text-zinc-500 dark:hover:bg-white/[0.08] dark:hover:text-zinc-200',
            isXs ? 'right-1.5 h-4 w-4' : 'right-1.5 h-5 w-5',
          )}
        >
          <X className={isXs ? 'h-2.5 w-2.5' : 'h-3 w-3'} strokeWidth={1.75} />
        </button>
      )}

      {open &&
        coords &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            ref={dropdownRef}
            role="listbox"
            style={{
              top: coords.top,
              bottom: coords.bottom,
              left: coords.left,
              width: coords.width,
              maxHeight: coords.popoverMaxHeight,
            }}
            className="modal-enter fixed z-40 flex flex-col overflow-hidden rounded-xl border border-zinc-200/90 bg-white shadow-[0_18px_48px_-12px_rgba(15,23,42,0.22)] dark:border-white/[0.1] dark:bg-[#141418] dark:shadow-[0_22px_56px_-12px_rgba(0,0,0,0.82),inset_0_1px_0_rgba(255,255,255,0.06)]"
          >
            <div
              ref={listRef}
              style={{ maxHeight: coords.listMaxHeight }}
              className="min-h-0 flex-1 overflow-y-auto p-1.5"
            >
              {showRecent && (
                <div className="mb-1.5 border-b border-zinc-200/75 px-1.5 pb-2 pt-0.5 dark:border-white/[0.07]">
                  <div className="mb-1.5 flex items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1 text-[10.5px] font-semibold tracking-wide text-zinc-400 dark:text-zinc-500">
                      <History className="h-3 w-3" strokeWidth={1.75} />
                      <span>最近搜索</span>
                    </span>
                    <button
                      type="button"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={clearRecent}
                      className="cursor-pointer rounded px-1 py-0.5 text-[10px] font-medium text-zinc-400 transition-colors hover:bg-zinc-100 hover:text-zinc-700 dark:text-zinc-500 dark:hover:bg-white/[0.06] dark:hover:text-zinc-200"
                    >
                      清空
                    </button>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {recent.map((term) => {
                      const displayTerm = maskText(term)
                      return (
                        <button
                          key={term}
                          type="button"
                          onMouseDown={(e) => e.preventDefault()}
                          onClick={() => selectValue(term)}
                          className="max-w-full cursor-pointer truncate rounded-md border border-zinc-200/90 bg-zinc-50 px-2 py-0.5 text-[11px] font-medium text-zinc-700 transition-colors hover:border-blue-500/35 hover:bg-blue-500/10 hover:text-blue-700 dark:border-white/[0.08] dark:bg-white/[0.04] dark:text-zinc-300 dark:hover:border-blue-400/35 dark:hover:bg-blue-500/15 dark:hover:text-blue-300"
                        >
                          {displayTerm}
                        </button>
                      )
                    })}
                  </div>
                </div>
              )}

              {!hasContent ? (
                <div className="px-3 py-6 text-center text-[11.5px] text-zinc-400 dark:text-zinc-500">
                  {value.trim()
                    ? `未找到匹配「${maskText(value.trim())}」的筛选项`
                    : '暂无可用快捷筛选项'}
                </div>
              ) : groupedSections.length === 0 ? (
                <div className="px-3 py-4 text-center text-[11.5px] text-zinc-400 dark:text-zinc-500">
                  输入关键词继续筛选
                </div>
              ) : (
                <div className="flex flex-col gap-1.5">
                  {groupedSections.map((section) => (
                    <div key={section.category}>
                      <div className="px-2 pb-0.5 pt-0.5 text-[10px] font-semibold tracking-wide text-zinc-400 dark:text-zinc-500">
                        {section.category}
                      </div>
                      <div className="flex flex-col gap-0.5">
                        {section.entries.map(({ item, flatIndex }) => {
                          const isActive = flatIndex === activeIndex
                          const safeLabel = maskText(item.label)
                          const safeSublabel = item.sublabel ? maskText(item.sublabel) : ''
                          return (
                            <button
                              key={`${section.category}:${item.value}`}
                              type="button"
                              role="option"
                              aria-selected={isActive}
                              data-suggest-idx={flatIndex}
                              onMouseDown={(e) => e.preventDefault()}
                              onMouseEnter={() => setActiveIndex(flatIndex)}
                              onClick={() => selectValue(item.value)}
                              className={cn(
                                'flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2 py-1.5 text-left transition-colors',
                                isActive
                                  ? 'bg-zinc-100 text-zinc-950 dark:bg-white/[0.09] dark:text-white'
                                  : 'text-zinc-700 hover:bg-zinc-100/75 dark:text-zinc-300 dark:hover:bg-white/[0.05]',
                              )}
                            >
                              <div className="flex min-w-0 flex-1 items-center gap-1.5">
                                {item.statusDot && (
                                  <span
                                    className={cn(
                                      'h-1.5 w-1.5 shrink-0 rounded-full',
                                      item.statusDot === 'emerald'
                                        ? 'bg-emerald-500'
                                        : item.statusDot === 'rose'
                                          ? 'bg-rose-500'
                                          : 'bg-zinc-400/70 dark:bg-zinc-600',
                                    )}
                                  />
                                )}
                                {item.countryCode && (
                                  <CountryBadge
                                    code={item.countryCode}
                                    labelMode="zh"
                                    size="xs"
                                  />
                                )}
                                <span className="truncate text-[12px] font-medium">
                                  {safeLabel}
                                </span>
                              </div>
                              <div className="flex shrink-0 items-center gap-1.5">
                                {safeSublabel && (
                                  <span className="num-tabular max-w-[130px] truncate font-mono-code text-[10.5px] text-zinc-400 dark:text-zinc-500">
                                    {safeSublabel}
                                  </span>
                                )}
                                {isActive && (
                                  <CornerDownLeft
                                    className="h-3 w-3 shrink-0 text-zinc-400 dark:text-zinc-500"
                                    strokeWidth={1.75}
                                  />
                                )}
                              </div>
                            </button>
                          )
                        })}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {flatItems.length > 0 && (
              <div className="flex shrink-0 items-center justify-between border-t border-zinc-200/75 bg-[#FBFBFD] px-2.5 py-1.5 text-[10px] text-zinc-400 dark:border-white/[0.06] dark:bg-[#0F0F12] dark:text-zinc-500">
                <div className="flex items-center gap-2">
                  <span>↑↓ 切换</span>
                  <span>Enter 选择</span>
                  <span>ESC 关闭</span>
                </div>
                <span className="num-tabular">{flatItems.length} 项建议</span>
              </div>
            )}
          </div>,
          document.body,
        )}
    </div>
  )
}
