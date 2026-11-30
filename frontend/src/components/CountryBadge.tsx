import {
  getCountryNameZh,
  isPrivateCountryCode,
  isUnknownCountryCode,
  normalizeCountryCode,
} from '../utils/geoCoords'

function getRegionTint(cc: string): string {
  switch (cc) {
    case 'CN':
      return 'border-rose-500/25 bg-rose-500/10 text-rose-700 dark:border-rose-400/25 dark:bg-rose-500/14 dark:text-rose-300'
    case 'HK':
    case 'TW':
    case 'MO':
    case 'JP':
    case 'KR':
      return 'border-sky-500/25 bg-sky-500/10 text-sky-700 dark:border-sky-400/25 dark:bg-sky-500/14 dark:text-sky-300'
    case 'SG':
    case 'VN':
    case 'TH':
    case 'MY':
    case 'PH':
    case 'ID':
    case 'IN':
    case 'KH':
    case 'MM':
    case 'LA':
    case 'BN':
    case 'NP':
    case 'LK':
    case 'PK':
    case 'BD':
      return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 dark:border-emerald-400/25 dark:bg-emerald-500/14 dark:text-emerald-300'
    case 'US':
    case 'CA':
    case 'MX':
    case 'BR':
    case 'AR':
    case 'CL':
    case 'CO':
    case 'PE':
    case 'PA':
    case 'CR':
    case 'UY':
    case 'EC':
      return 'border-indigo-500/25 bg-indigo-500/10 text-indigo-700 dark:border-indigo-400/25 dark:bg-indigo-500/14 dark:text-indigo-300'
    case 'GB':
    case 'DE':
    case 'FR':
    case 'NL':
    case 'CH':
    case 'SE':
    case 'FI':
    case 'NO':
    case 'DK':
    case 'IT':
    case 'ES':
    case 'PT':
    case 'PL':
    case 'IE':
    case 'LU':
    case 'AT':
    case 'BE':
    case 'CZ':
    case 'SK':
    case 'SI':
    case 'HR':
    case 'RO':
    case 'HU':
    case 'GR':
    case 'UA':
    case 'BY':
    case 'RU':
    case 'TR':
    case 'BG':
    case 'IS':
    case 'EE':
    case 'LV':
    case 'LT':
    case 'RS':
    case 'MD':
    case 'AL':
    case 'CY':
    case 'MT':
      return 'border-violet-500/25 bg-violet-500/10 text-violet-700 dark:border-violet-400/25 dark:bg-violet-500/14 dark:text-violet-300'
    case 'AU':
    case 'NZ':
      return 'border-amber-500/25 bg-amber-500/10 text-amber-700 dark:border-amber-400/25 dark:bg-amber-500/14 dark:text-amber-300'
    case 'AE':
    case 'IL':
    case 'SA':
    case 'QA':
    case 'KW':
    case 'BH':
    case 'OM':
    case 'JO':
    case 'ZA':
    case 'EG':
    case 'NG':
    case 'MA':
    case 'KE':
    case 'KZ':
      return 'border-teal-500/25 bg-teal-500/10 text-teal-700 dark:border-teal-400/25 dark:bg-teal-500/14 dark:text-teal-300'
    default:
      return 'border-zinc-200/90 bg-zinc-100/90 text-zinc-600 dark:border-white/[0.08] dark:bg-white/[0.06] dark:text-zinc-300'
  }
}

interface CountryBadgeProps {
  code?: string
  showName?: boolean
  fallbackName?: string
  inferred?: boolean
  size?: 'xs' | 'sm'
  labelMode?: 'code' | 'zh'
}

export function CountryBadge({
  code,
  showName = false,
  fallbackName,
  inferred = false,
  size = 'sm',
  labelMode = 'zh',
}: CountryBadgeProps) {
  const normalized = normalizeCountryCode(code)
  const cc = isUnknownCountryCode(normalized) ? '' : normalized

  if (labelMode === 'zh') {
    const zhChipSize =
      size === 'xs'
        ? 'px-1.5 py-0 text-[10.5px] leading-[18px]'
        : 'px-2 py-0.5 text-[11px] leading-4'

    if (!cc || isPrivateCountryCode(cc, fallbackName)) {
      const unknownLabel = isPrivateCountryCode(cc, fallbackName)
        ? '内网'
        : getCountryNameZh('', fallbackName)
      return (
        <span
          title={unknownLabel}
          className="inline-flex shrink-0 items-center"
        >
          <span
            className={`inline-flex shrink-0 items-center justify-center whitespace-nowrap rounded-md border border-zinc-200/90 bg-zinc-100/90 font-medium text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400 ${zhChipSize}`}
          >
            {unknownLabel}
          </span>
        </span>
      )
    }

    const zhLabel = getCountryNameZh(cc, fallbackName)
    return (
      <span
        title={
          inferred
            ? `${zhLabel} (${cc}) · 名称推断，加载 GeoDB 后更精准`
            : `${zhLabel} (${cc})`
        }
        className="inline-flex min-w-0 shrink-0 items-center gap-1"
      >
        <span
          className={`inline-flex shrink-0 items-center justify-center whitespace-nowrap rounded-md border font-medium ${zhChipSize} ${getRegionTint(
            cc,
          )} ${inferred ? 'border-dashed opacity-85' : ''}`}
        >
          {zhLabel}
        </span>
        {inferred && showName && (
          <span className="shrink-0 whitespace-nowrap text-[10px] font-normal text-zinc-400 dark:text-zinc-500">
            (推断)
          </span>
        )}
      </span>
    )
  }

  const label = cc ? getCountryNameZh(cc, fallbackName) : fallbackName || '未识别'
  const chipSize =
    size === 'xs'
      ? 'px-1 py-0 text-[9.5px] leading-4'
      : 'px-1.5 py-0.5 text-[10px] leading-none'

  if (!cc) {
    const unknownText = isPrivateCountryCode(code, fallbackName)
      ? '内网'
      : '未识别'
    return (
      <span className="inline-flex items-center gap-1 text-zinc-400 dark:text-zinc-500">
        <span
          className={`inline-flex items-center justify-center whitespace-nowrap rounded-md border border-zinc-200/90 bg-zinc-100/90 font-medium text-zinc-500 dark:border-white/[0.08] dark:bg-white/[0.05] dark:text-zinc-400 ${chipSize}`}
        >
          {unknownText}
        </span>
        {showName && label !== unknownText && (
          <span className="truncate text-xs">{label}</span>
        )}
      </span>
    )
  }

  return (
    <span
      title={inferred ? `${label} (${cc}) · 名称推断` : `${label} (${cc})`}
      className="inline-flex min-w-0 items-center gap-1.5"
    >
      <span
        className={`inline-flex shrink-0 items-center justify-center rounded-md border font-mono-code font-semibold tracking-tight ${chipSize} ${getRegionTint(
          cc,
        )} ${inferred ? 'border-dashed opacity-85' : ''}`}
      >
        {cc}
      </span>
      {showName && (
        <span className="truncate text-xs font-medium text-zinc-800 dark:text-zinc-200">
          {label}
        </span>
      )}
    </span>
  )
}
