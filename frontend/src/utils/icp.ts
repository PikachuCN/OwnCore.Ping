export const DEFAULT_ICP_URL = 'https://beian.miit.gov.cn/'
export const DEFAULT_MPS_BASE_URL = 'https://beian.mps.gov.cn/#/query/webSearch'

const STANDARD_ICP_PATTERNS: RegExp[] = [
  /^[京津沪渝冀豫云辽黑湘皖鲁新苏浙赣鄂桂甘晋蒙陕吉闽贵粤青藏川宁琼使领]ICP备\d{6,12}号(?:-\d{1,3})?$/,
  /^[京津沪渝冀豫云辽黑湘皖鲁新苏浙赣鄂桂甘晋蒙陕吉闽贵粤青藏川宁琼]ICP证\d{5,12}号$/,
  /^[京津沪渝冀豫云辽黑湘皖鲁新苏浙赣鄂桂甘晋蒙陕吉闽贵粤青藏川宁琼]B[12]-\d{6,12}(?:-\d{1,3})?$/,
  /^合字B[12]-\d{6,12}(?:-\d{1,3})?$/,
]

const STANDARD_MPS_PATTERN =
  /^[京津沪渝冀豫云辽黑湘皖鲁新苏浙赣鄂桂甘晋蒙陕吉闽贵粤青藏川宁琼]公网安备\s*\d{14,18}号$/

export type FilingFormatCheck = 'empty' | 'standard' | 'custom'

export function sanitizeFilingText(raw?: string): string {
  if (!raw) return ''
  return raw.replace(/[\r\n\t]+/g, ' ').replace(/\s{2,}/g, ' ').trim()
}

export function resolveIcpUrl(raw?: string): string {
  const cleaned = (raw ?? '').trim()
  if (!cleaned || cleaned.length > 256 || /\s/.test(cleaned)) {
    return DEFAULT_ICP_URL
  }
  try {
    const parsed = new URL(cleaned)
    if (
      (parsed.protocol === 'https:' || parsed.protocol === 'http:') &&
      parsed.host
    ) {
      return cleaned
    }
  } catch {
    // Fallback to official MIIT filing portal URL
  }
  return DEFAULT_ICP_URL
}

export function isOfficialMiitUrl(raw?: string): boolean {
  try {
    const parsed = new URL(resolveIcpUrl(raw))
    return parsed.hostname.toLowerCase() === 'beian.miit.gov.cn'
  } catch {
    return false
  }
}

export function extractPublicSecurityCode(raw?: string): string {
  const cleaned = sanitizeFilingText(raw)
  if (!cleaned) return ''
  const matches = cleaned.match(/\d{6,}/g)
  if (!matches || matches.length === 0) return ''
  return matches.reduce((best, cur) => (cur.length > best.length ? cur : best), '')
}

export function resolvePublicSecurityUrl(recordNumber?: string): string {
  const code = extractPublicSecurityCode(recordNumber)
  if (!code) return DEFAULT_MPS_BASE_URL
  return `${DEFAULT_MPS_BASE_URL}?code=${encodeURIComponent(code)}`
}

export function checkIcpNumberFormat(raw?: string): FilingFormatCheck {
  const cleaned = sanitizeFilingText(raw)
  if (!cleaned) return 'empty'
  return STANDARD_ICP_PATTERNS.some((re) => re.test(cleaned))
    ? 'standard'
    : 'custom'
}

export function checkPublicSecurityFormat(raw?: string): FilingFormatCheck {
  const cleaned = sanitizeFilingText(raw)
  if (!cleaned) return 'empty'
  return STANDARD_MPS_PATTERN.test(cleaned) ? 'standard' : 'custom'
}
