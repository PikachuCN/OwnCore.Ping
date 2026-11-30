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
const IPV4_IN_TEXT_REGEX = /\b(?:\d{1,3}\.){3}\d{1,3}(?:\/\d{1,2})?(?::\d{1,5})?\b/g
const IPV6_CANDIDATE_REGEX =
  /\[?[0-9a-fA-F:.]*:[0-9a-fA-F:.]*:[0-9a-fA-F:.]*(?:%[0-9a-zA-Z._-]+)?\]?(?:\/\d{1,3})?/g
const URL_REGEX = /https?:\/\/[^\s"'<>）)]+/gi
const HEX_GROUP_REGEX = /^[0-9a-fA-F]{1,4}$/
const ASCII_ALNUM_REGEX = /^[0-9a-zA-Z]$/

function isValidIPv4(addr: string): boolean {
  const parts = addr.split('.')
  if (parts.length !== 4) return false
  return parts.every((p) => {
    if (!/^\d{1,3}$/.test(p)) return false
    const n = Number(p)
    return n >= 0 && n <= 255
  })
}

function expandIPv6Hextets(raw: string): string[] | null {
  const noZone = raw.split('%')[0]
  if (!noZone || !noZone.includes(':') || noZone.includes(':::')) return null
  const halves = noZone.split('::')
  if (halves.length > 2) return null

  const left = halves[0] ? halves[0].split(':') : []
  const rightRaw = halves.length === 2 && halves[1] ? halves[1].split(':') : []

  // Handle embedded IPv4 tail (e.g. ::ffff:192.0.2.128)
  const right: string[] = []
  let hasEmbeddedV4 = false
  if (halves.length === 1) {
    if (left.length === 7 && isValidIPv4(left[6])) {
      hasEmbeddedV4 = true
    } else if (left.length !== 8) {
      return null
    }
    const groups = hasEmbeddedV4 ? left.slice(0, 6) : left
    if (!groups.every((g) => HEX_GROUP_REGEX.test(g))) return null
    if (hasEmbeddedV4) {
      const oct = left[6].split('.').map(Number)
      return [
        ...groups.map((g) => parseInt(g, 16).toString(16)),
        ((oct[0] << 8) | oct[1]).toString(16),
        ((oct[2] << 8) | oct[3]).toString(16),
      ]
    }
    return groups.map((g) => parseInt(g, 16).toString(16))
  }

  for (let i = 0; i < rightRaw.length; i++) {
    const seg = rightRaw[i]
    if (i === rightRaw.length - 1 && isValidIPv4(seg)) {
      hasEmbeddedV4 = true
      const oct = seg.split('.').map(Number)
      right.push(((oct[0] << 8) | oct[1]).toString(16))
      right.push(((oct[2] << 8) | oct[3]).toString(16))
    } else if (HEX_GROUP_REGEX.test(seg)) {
      right.push(parseInt(seg, 16).toString(16))
    } else {
      return null
    }
  }
  if (!left.every((g) => HEX_GROUP_REGEX.test(g))) return null
  const leftNorm = left.map((g) => parseInt(g, 16).toString(16))
  const totalProvided = leftNorm.length + right.length
  if (totalProvided >= 8 || (!hasEmbeddedV4 && totalProvided === 0)) {
    return null
  }
  const zeros = Array<string>(8 - totalProvided).fill('0')
  return [...leftNorm, ...zeros, ...right]
}

function parseIPv6Candidate(token: string): {
  addr: string
  prefix: string
  bracketed: boolean
} | null {
  let core = token
  let prefix = ''
  const slashIdx = core.lastIndexOf('/')
  if (slashIdx >= 0) {
    prefix = core.slice(slashIdx)
    core = core.slice(0, slashIdx)
  }
  let bracketed = false
  if (core.startsWith('[') && core.endsWith(']')) {
    bracketed = true
    core = core.slice(1, -1)
  }
  const noZone = core.split('%')[0]
  if (!noZone || noZone === '::' || !noZone.includes(':')) return null
  if (!expandIPv6Hextets(noZone)) return null
  return { addr: noZone, prefix, bracketed }
}

function maskIPv6InText(text: string): string {
  const re = new RegExp(IPV6_CANDIDATE_REGEX.source, 'g')
  let out = ''
  let last = 0
  let match: RegExpExecArray | null
  while ((match = re.exec(text)) !== null) {
    const start = match.index
    const end = start + match[0].length
    if (start < last) continue

    let coreStart = start
    let coreEnd = end
    while (coreEnd > coreStart && text[coreEnd - 1] === '.') {
      coreEnd--
    }
    let core = text.slice(coreStart, coreEnd)
    let parsed = parseIPv6Candidate(core)
    if (!parsed && core.endsWith(':') && !core.endsWith('::')) {
      coreEnd--
      core = text.slice(coreStart, coreEnd)
      parsed = parseIPv6Candidate(core)
    }
    if (!parsed && core.startsWith(':') && !core.startsWith('::')) {
      coreStart++
      core = text.slice(coreStart, coreEnd)
      parsed = parseIPv6Candidate(core)
    }
    if (!parsed) continue

    if (
      !parsed.bracketed &&
      coreStart > 0 &&
      ASCII_ALNUM_REGEX.test(text[coreStart - 1])
    ) {
      continue
    }
    if (
      !parsed.bracketed &&
      coreEnd < text.length &&
      ASCII_ALNUM_REGEX.test(text[coreEnd])
    ) {
      continue
    }
    if (
      parsed.addr.endsWith('::') &&
      parsed.prefix === '' &&
      coreEnd < text.length &&
      text[coreEnd] === '*' &&
      text[coreEnd + 1] !== '*'
    ) {
      continue
    }

    const maskedCore = partialMaskIP(parsed.addr + parsed.prefix)
    let replacement = parsed.bracketed
      ? parsed.prefix
        ? `[${partialMaskIP(parsed.addr)}]${parsed.prefix}`
        : `[${maskedCore}]`
      : maskedCore
    if (
      parsed.bracketed &&
      coreEnd + 1 < text.length &&
      text[coreEnd] === ':' &&
      text[coreEnd + 1] >= '0' &&
      text[coreEnd + 1] <= '9'
    ) {
      let portEnd = coreEnd + 1
      while (
        portEnd < text.length &&
        text[portEnd] >= '0' &&
        text[portEnd] <= '9'
      ) {
        portEnd++
      }
      if (
        portEnd - coreEnd - 1 <= 5 &&
        (portEnd === text.length || !ASCII_ALNUM_REGEX.test(text[portEnd]))
      ) {
        replacement += ':***'
        coreEnd = portEnd
      }
    }
    out += text.slice(last, coreStart) + replacement
    last = coreEnd
  }
  if (last === 0) return text
  return out + text.slice(last)
}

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
  let addr = slashIdx >= 0 ? clean.slice(0, slashIdx) : clean
  const prefix = slashIdx >= 0 ? clean.slice(slashIdx) : ''

  // Strip port if caller passed [ipv6]:port or ipv4:port.
  const bracketPortMatch = addr.match(/^\[([^\]]+)\]:\d+$/)
  if (bracketPortMatch) {
    addr = bracketPortMatch[1]
  } else {
    const singleColonMatch = addr.match(/^([^:]+):\d+$/)
    if (singleColonMatch && !addr.includes('::')) {
      addr = singleColonMatch[1]
    }
  }

  const bare = addr.replace(/^\[|\]$/g, '').split('%')[0]
  if (bare.includes(':')) {
    const lastColon = bare.lastIndexOf(':')
    const tail = bare.slice(lastColon + 1)
    if (isValidIPv4(tail)) {
      const octets = tail.split('.')
      return `::ffff:${octets[0]}.${octets[1]}.*.*${prefix}`
    }
    const expanded = expandIPv6Hextets(bare)
    if (expanded) {
      const [h0, h1] = expanded
      if (h0 === '0' && h1 === '0') return `::*${prefix}`
      if (h1 === '0') return `${h0}::*${prefix}`
      return `${h0}:${h1}::*${prefix}`
    }
    const groups = bare.split(':')
    const kept: string[] = []
    for (const g of groups) {
      if (g !== '' && !g.includes('.')) {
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

  const octets = bare.split('.')
  if (octets.length === 4) {
    return `${octets[0]}.${octets[1]}.*.*${prefix}`
  }

  if (bare.length <= 4) return '***'
  return `${bare.slice(0, 2)}***${bare.slice(-1)}${prefix}`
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

  let bare = clean
  const bracketPortMatch = bare.match(/^\[([^\]]+)\]:\d+$/)
  if (bracketPortMatch) {
    bare = bracketPortMatch[1]
  } else {
    const singleColonMatch = bare.match(/^([^:]+):\d+$/)
    if (singleColonMatch && !bare.includes('::')) {
      bare = singleColonMatch[1]
    }
  }
  bare = bare.replace(/^\[|\]$/g, '')

  if (IPV4_EXACT_REGEX.test(bare) || bare.includes(':')) {
    return partialMaskIP(bare)
  }

  const parts = bare.split('.').filter(Boolean)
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
      out = maskIPv6InText(out)
      out = out.replace(IPV4_IN_TEXT_REGEX, (m) => {
        const idx = m.lastIndexOf(':')
        if (idx > 0) {
          return `${partialMaskIP(m.slice(0, idx))}:***`
        }
        return partialMaskIP(m)
      })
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
