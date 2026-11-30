import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  type ReactNode,
} from 'react'

export interface PrivacyContextValue {
  privacyMode: boolean
  enforced: boolean
  togglePrivacyMode: () => void
  setPrivacyMode: (enabled: boolean) => void
  maskHost: (host?: string, fallback?: string) => string
  maskIP: (ip?: string, fallback?: string) => string
  maskPort: (port?: number | string) => string
  maskAddress: (host?: string, port?: number | string) => string
  maskIpPort: (ip?: string, port?: number | string) => string
  maskUrl: (url?: string) => string
  maskText: (text?: string) => string
}

const IPV4_EXACT_REGEX = /^(?:\d{1,3}\.){3}\d{1,3}(?:\/\d{1,2})?$/
const IPV4_IN_TEXT_REGEX = /\b(?:\d{1,3}\.){3}\d{1,3}(?:\/\d{1,2})?\b/g
const URL_REGEX = /https?:\/\/[^\s"'<>）)]+/gi

const TWO_PART_TLDS = new Set([
  'co.jp',
  'co.uk',
  'co.kr',
  'com.cn',
  'net.cn',
  'org.cn',
  'com.hk',
  'com.tw',
  'com.sg',
  'com.au',
  'org.uk',
  'ne.jp',
  'or.jp',
])

export function partialMaskIP(ip: string): string {
  const clean = ip.trim()
  if (!clean) return '—'
  if (clean.includes('*')) return clean

  const slashIdx = clean.indexOf('/')
  const addr = slashIdx >= 0 ? clean.slice(0, slashIdx) : clean
  const prefix = slashIdx >= 0 ? clean.slice(slashIdx) : ''

  if (addr.includes(':')) {
    const bare = addr.replace(/^\[|\]$/g, '')
    const groups = bare.split(':')
    const kept: string[] = []
    for (const g of groups) {
      if (g !== '') {
        kept.push(g)
        if (kept.length >= 2) break
      }
    }
    const masked =
      kept.length >= 2
        ? `${kept[0]}:${kept[1]}::*`
        : kept.length === 1
          ? `${kept[0]}::*`
          : '::*'
    return `${masked}${prefix}`
  }

  const octets = addr.split('.')
  if (octets.length === 4) {
    return `${octets[0]}.${octets[1]}.*.*${prefix}`
  }

  if (addr.length <= 4) return '***'
  return `${addr.slice(0, 2)}***${addr.slice(-1)}${prefix}`
}

function maskLabelPartial(label: string): string {
  if (label.length <= 1) return '*'
  if (label.length <= 2) return `${label[0]}***`
  if (label.length <= 5) return `${label.slice(0, 2)}***`
  return `${label.slice(0, 2)}***${label.slice(-1)}`
}

function maskSubdomainPrefix(prefix: string): string {
  if (/\d+-\d+/.test(prefix)) {
    const head = prefix.split('-')[0]
    return `${head.slice(0, 3)}***`
  }
  if (prefix.length > 6) {
    return `${prefix.slice(0, 3)}***`
  }
  return prefix
}

export function partialMaskHost(host: string): string {
  const clean = host.trim()
  if (!clean) return '—'
  if (clean.includes('*')) return clean

  if (IPV4_EXACT_REGEX.test(clean) || clean.includes(':')) {
    return partialMaskIP(clean)
  }

  const parts = clean.split('.').filter(Boolean)
  if (parts.length === 0) return '***'
  if (parts.length === 1) return maskLabelPartial(parts[0])

  let tldParts = 1
  if (parts.length >= 3) {
    const tail2 = `${parts[parts.length - 2].toLowerCase()}.${parts[parts.length - 1].toLowerCase()}`
    if (TWO_PART_TLDS.has(tail2)) {
      tldParts = 2
    }
  }

  const tld = parts.slice(parts.length - tldParts).join('.')
  const body = parts.slice(0, parts.length - tldParts)

  if (body.length === 0) {
    return `${maskLabelPartial(parts[0])}.${parts.slice(1).join('.')}`
  }
  if (body.length === 1) {
    return `${maskLabelPartial(body[0])}.${tld}`
  }

  const sub = maskSubdomainPrefix(body[0])
  return `${sub}.***.${tld}`
}

export function partialMaskPort(port: number | string): string {
  const s = String(port).trim()
  if (!s) return '—'
  if (s.length <= 2) return '**'
  if (s.length === 3) return `${s[0]}**`
  return `${s[0]}${'*'.repeat(s.length - 2)}${s[s.length - 1]}`
}

export function partialMaskUrl(url: string): string {
  const clean = url.trim()
  if (!clean) return ''
  try {
    const parsed = new URL(clean)
    const maskedHost = partialMaskHost(parsed.hostname)
    const portPart = parsed.port ? `:${partialMaskPort(parsed.port)}` : ''
    const hasPathOrQuery =
      (parsed.pathname && parsed.pathname !== '/') || Boolean(parsed.search)
    return `${parsed.protocol}//${maskedHost}${portPart}${hasPathOrQuery ? '/***' : ''}`
  } catch {
    return clean
  }
}

const noopPrivacyContext: PrivacyContextValue = {
  privacyMode: false,
  enforced: false,
  togglePrivacyMode: () => {},
  setPrivacyMode: () => {},
  maskHost: (host, fallback) => host || fallback || '',
  maskIP: (ip, fallback) => ip || fallback || '—',
  maskPort: (port) =>
    port !== undefined && port !== null && port !== '' ? String(port) : '—',
  maskAddress: (host, port) =>
    host && port !== undefined && port !== null && port !== ''
      ? `${host}:${port}`
      : host || '—',
  maskIpPort: (ip, port) =>
    `${ip || '—'}${port !== undefined && port !== null && port !== '' ? `:${port}` : ''}`,
  maskUrl: (url) => url || '',
  maskText: (text) => text || '',
}

const PrivacyContext = createContext<PrivacyContextValue>(noopPrivacyContext)

interface PrivacyProviderProps {
  privacyMode: boolean
  enforced?: boolean
  onChangePrivacyMode: (next: boolean) => void
  children: ReactNode
}

export function PrivacyProvider({
  privacyMode,
  enforced = false,
  onChangePrivacyMode,
  children,
}: PrivacyProviderProps) {
  const effectivePrivacy = enforced || privacyMode

  const togglePrivacyMode = useCallback(() => {
    if (enforced) return
    onChangePrivacyMode(!privacyMode)
  }, [enforced, onChangePrivacyMode, privacyMode])

  const setPrivacyMode = useCallback(
    (enabled: boolean) => {
      if (enforced) return
      onChangePrivacyMode(enabled)
    },
    [enforced, onChangePrivacyMode],
  )

  const maskHost = useCallback(
    (host?: string, fallback?: string): string => {
      const clean = (host ?? '').trim()
      if (!effectivePrivacy) return clean || fallback || ''
      if (!clean) return fallback || '—'
      return partialMaskHost(clean)
    },
    [effectivePrivacy],
  )

  const maskIP = useCallback(
    (ip?: string, fallback?: string): string => {
      const clean = (ip ?? '').trim()
      if (!effectivePrivacy) return clean || fallback || '—'
      if (!clean) return fallback || '—'
      return partialMaskIP(clean)
    },
    [effectivePrivacy],
  )

  const maskPort = useCallback(
    (port?: number | string): string => {
      if (port === undefined || port === null || port === '') return '—'
      if (!effectivePrivacy) return String(port)
      return partialMaskPort(port)
    },
    [effectivePrivacy],
  )

  const maskAddress = useCallback(
    (host?: string, port?: number | string): string => {
      const h = maskHost(host, '—')
      if (port === undefined || port === null || port === '' || Number(port) === 0) {
        return h
      }
      return `${h}:${maskPort(port)}`
    },
    [maskHost, maskPort],
  )

  const maskIpPort = useCallback(
    (ip?: string, port?: number | string): string => {
      const maskedIp = maskIP(ip, '—')
      if (port === undefined || port === null || port === '' || Number(port) === 0) {
        return maskedIp
      }
      return `${maskedIp}:${maskPort(port)}`
    },
    [maskIP, maskPort],
  )

  const maskUrl = useCallback(
    (url?: string): string => {
      const clean = (url ?? '').trim()
      if (!effectivePrivacy || !clean) return clean
      return partialMaskUrl(clean)
    },
    [effectivePrivacy],
  )

  const maskText = useCallback(
    (text?: string): string => {
      if (!effectivePrivacy || !text) return text || ''
      let out = text
      out = out.replace(URL_REGEX, (m) => partialMaskUrl(m))
      out = out.replace(IPV4_IN_TEXT_REGEX, (m) => partialMaskIP(m))
      return out
    },
    [effectivePrivacy],
  )

  const value = useMemo<PrivacyContextValue>(
    () => ({
      privacyMode: effectivePrivacy,
      enforced,
      togglePrivacyMode,
      setPrivacyMode,
      maskHost,
      maskIP,
      maskPort,
      maskAddress,
      maskIpPort,
      maskUrl,
      maskText,
    }),
    [
      effectivePrivacy,
      enforced,
      togglePrivacyMode,
      setPrivacyMode,
      maskHost,
      maskIP,
      maskPort,
      maskAddress,
      maskIpPort,
      maskUrl,
      maskText,
    ],
  )

  return (
    <PrivacyContext.Provider value={value}>{children}</PrivacyContext.Provider>
  )
}

export function usePrivacy(): PrivacyContextValue {
  return useContext(PrivacyContext)
}
