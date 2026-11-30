export interface GeoCoord {
  code: string
  lon: number
  lat: number
  nameZh: string
  numericId?: string // ISO 3166-1 numeric ID matching world-atlas countries-110m.json
}

export function normalizeCountryCode(code?: string): string {
  if (!code) return ''
  const upper = code.trim().toUpperCase()
  if (upper === 'UK') return 'GB'
  return upper
}

export const COUNTRY_COORDS: Record<string, GeoCoord> = {
  CN: { code: 'CN', lon: 116.4, lat: 35.8, nameZh: '中国', numericId: '156' },
  HK: { code: 'HK', lon: 114.17, lat: 22.32, nameZh: '香港', numericId: '344' },
  TW: { code: 'TW', lon: 121.56, lat: 25.03, nameZh: '台湾', numericId: '158' },
  MO: { code: 'MO', lon: 113.54, lat: 22.19, nameZh: '澳门', numericId: '446' },
  JP: { code: 'JP', lon: 139.69, lat: 35.69, nameZh: '日本', numericId: '392' },
  KR: { code: 'KR', lon: 126.98, lat: 37.57, nameZh: '韩国', numericId: '410' },
  SG: { code: 'SG', lon: 103.82, lat: 1.35, nameZh: '新加坡', numericId: '702' },
  VN: { code: 'VN', lon: 106.66, lat: 10.82, nameZh: '越南', numericId: '704' },
  TH: { code: 'TH', lon: 100.5, lat: 13.76, nameZh: '泰国', numericId: '764' },
  MY: { code: 'MY', lon: 101.69, lat: 3.14, nameZh: '马来西亚', numericId: '458' },
  PH: { code: 'PH', lon: 120.98, lat: 14.6, nameZh: '菲律宾', numericId: '608' },
  ID: { code: 'ID', lon: 106.85, lat: -6.21, nameZh: '印尼', numericId: '360' },
  IN: { code: 'IN', lon: 72.88, lat: 19.08, nameZh: '印度', numericId: '356' },
  KH: { code: 'KH', lon: 104.92, lat: 11.56, nameZh: '柬埔寨', numericId: '116' },
  MM: { code: 'MM', lon: 96.16, lat: 16.87, nameZh: '缅甸', numericId: '104' },
  LA: { code: 'LA', lon: 102.63, lat: 17.97, nameZh: '老挝', numericId: '418' },
  BN: { code: 'BN', lon: 114.94, lat: 4.9, nameZh: '文莱', numericId: '096' },
  NP: { code: 'NP', lon: 85.32, lat: 27.72, nameZh: '尼泊尔', numericId: '524' },
  LK: { code: 'LK', lon: 79.86, lat: 6.93, nameZh: '斯里兰卡', numericId: '144' },
  PK: { code: 'PK', lon: 67.01, lat: 24.86, nameZh: '巴基斯坦', numericId: '586' },
  BD: { code: 'BD', lon: 90.41, lat: 23.81, nameZh: '孟加拉国', numericId: '050' },
  MN: { code: 'MN', lon: 106.91, lat: 47.92, nameZh: '蒙古', numericId: '496' },
  KZ: { code: 'KZ', lon: 71.45, lat: 51.17, nameZh: '哈萨克斯坦', numericId: '398' },
  UZ: { code: 'UZ', lon: 69.24, lat: 41.3, nameZh: '乌兹别克斯坦', numericId: '860' },

  // North & South America
  US: { code: 'US', lon: -118.24, lat: 34.05, nameZh: '美国', numericId: '840' },
  CA: { code: 'CA', lon: -123.12, lat: 49.28, nameZh: '加拿大', numericId: '124' },
  MX: { code: 'MX', lon: -99.13, lat: 19.43, nameZh: '墨西哥', numericId: '484' },
  BR: { code: 'BR', lon: -46.63, lat: -23.55, nameZh: '巴西', numericId: '076' },
  AR: { code: 'AR', lon: -58.38, lat: -34.6, nameZh: '阿根廷', numericId: '032' },
  CL: { code: 'CL', lon: -70.67, lat: -33.45, nameZh: '智利', numericId: '152' },
  CO: { code: 'CO', lon: -74.07, lat: 4.71, nameZh: '哥伦比亚', numericId: '170' },
  PE: { code: 'PE', lon: -77.04, lat: -12.05, nameZh: '秘鲁', numericId: '604' },
  PA: { code: 'PA', lon: -79.52, lat: 8.98, nameZh: '巴拿马', numericId: '591' },
  CR: { code: 'CR', lon: -84.09, lat: 9.93, nameZh: '哥斯达黎加', numericId: '188' },
  UY: { code: 'UY', lon: -56.16, lat: -34.9, nameZh: '乌拉圭', numericId: '858' },
  EC: { code: 'EC', lon: -78.47, lat: -0.18, nameZh: '厄瓜多尔', numericId: '218' },

  // Europe
  GB: { code: 'GB', lon: -0.13, lat: 51.51, nameZh: '英国', numericId: '826' },
  DE: { code: 'DE', lon: 8.68, lat: 50.11, nameZh: '德国', numericId: '276' },
  FR: { code: 'FR', lon: 2.35, lat: 48.86, nameZh: '法国', numericId: '250' },
  NL: { code: 'NL', lon: 4.9, lat: 52.37, nameZh: '荷兰', numericId: '528' },
  CH: { code: 'CH', lon: 8.54, lat: 47.37, nameZh: '瑞士', numericId: '756' },
  SE: { code: 'SE', lon: 18.07, lat: 59.33, nameZh: '瑞典', numericId: '752' },
  NO: { code: 'NO', lon: 10.75, lat: 59.91, nameZh: '挪威', numericId: '578' },
  FI: { code: 'FI', lon: 24.94, lat: 60.17, nameZh: '芬兰', numericId: '246' },
  DK: { code: 'DK', lon: 12.57, lat: 55.68, nameZh: '丹麦', numericId: '208' },
  PL: { code: 'PL', lon: 21.01, lat: 52.23, nameZh: '波兰', numericId: '616' },
  IT: { code: 'IT', lon: 9.19, lat: 45.46, nameZh: '意大利', numericId: '380' },
  ES: { code: 'ES', lon: -3.7, lat: 40.42, nameZh: '西班牙', numericId: '724' },
  PT: { code: 'PT', lon: -9.14, lat: 38.72, nameZh: '葡萄牙', numericId: '620' },
  IE: { code: 'IE', lon: -6.26, lat: 53.35, nameZh: '爱尔兰', numericId: '372' },
  LU: { code: 'LU', lon: 6.13, lat: 49.61, nameZh: '卢森堡', numericId: '442' },
  AT: { code: 'AT', lon: 16.37, lat: 48.21, nameZh: '奥地利', numericId: '040' },
  BE: { code: 'BE', lon: 4.35, lat: 50.85, nameZh: '比利时', numericId: '056' },
  CZ: { code: 'CZ', lon: 14.44, lat: 50.08, nameZh: '捷克', numericId: '203' },
  SK: { code: 'SK', lon: 17.11, lat: 48.15, nameZh: '斯洛伐克', numericId: '703' },
  SI: { code: 'SI', lon: 14.51, lat: 46.05, nameZh: '斯洛文尼亚', numericId: '705' },
  HR: { code: 'HR', lon: 15.98, lat: 45.81, nameZh: '克罗地亚', numericId: '191' },
  RO: { code: 'RO', lon: 26.1, lat: 44.43, nameZh: '罗马尼亚', numericId: '642' },
  HU: { code: 'HU', lon: 19.04, lat: 47.5, nameZh: '匈牙利', numericId: '348' },
  GR: { code: 'GR', lon: 23.73, lat: 37.98, nameZh: '希腊', numericId: '300' },
  UA: { code: 'UA', lon: 30.52, lat: 50.45, nameZh: '乌克兰', numericId: '804' },
  BY: { code: 'BY', lon: 27.56, lat: 53.9, nameZh: '白俄罗斯', numericId: '112' },
  RU: { code: 'RU', lon: 37.62, lat: 55.76, nameZh: '俄罗斯', numericId: '643' },
  TR: { code: 'TR', lon: 28.98, lat: 41.01, nameZh: '土耳其', numericId: '792' },
  BG: { code: 'BG', lon: 23.32, lat: 42.7, nameZh: '保加利亚', numericId: '100' },
  IS: { code: 'IS', lon: -21.94, lat: 64.15, nameZh: '冰岛', numericId: '352' },
  EE: { code: 'EE', lon: 24.75, lat: 59.44, nameZh: '爱沙尼亚', numericId: '233' },
  LV: { code: 'LV', lon: 24.11, lat: 56.95, nameZh: '拉脱维亚', numericId: '428' },
  LT: { code: 'LT', lon: 25.28, lat: 54.69, nameZh: '立陶宛', numericId: '440' },
  RS: { code: 'RS', lon: 20.45, lat: 44.79, nameZh: '塞尔维亚', numericId: '688' },
  MD: { code: 'MD', lon: 28.86, lat: 47.01, nameZh: '摩尔多瓦', numericId: '498' },
  AL: { code: 'AL', lon: 19.82, lat: 41.33, nameZh: '阿尔巴尼亚', numericId: '008' },
  CY: { code: 'CY', lon: 33.38, lat: 35.19, nameZh: '塞浦路斯', numericId: '196' },
  MT: { code: 'MT', lon: 14.51, lat: 35.9, nameZh: '马耳他', numericId: '470' },
  GE: { code: 'GE', lon: 44.79, lat: 41.72, nameZh: '格鲁吉亚', numericId: '268' },
  AM: { code: 'AM', lon: 44.51, lat: 40.18, nameZh: '亚美尼亚', numericId: '051' },
  AZ: { code: 'AZ', lon: 49.87, lat: 40.41, nameZh: '阿塞拜疆', numericId: '031' },

  // Oceania, Middle East & Africa
  AU: { code: 'AU', lon: 151.21, lat: -33.87, nameZh: '澳大利亚', numericId: '036' },
  NZ: { code: 'NZ', lon: 174.76, lat: -36.85, nameZh: '新西兰', numericId: '554' },
  AE: { code: 'AE', lon: 55.27, lat: 25.2, nameZh: '阿联酋', numericId: '784' },
  IL: { code: 'IL', lon: 34.78, lat: 32.09, nameZh: '以色列', numericId: '376' },
  SA: { code: 'SA', lon: 46.68, lat: 24.71, nameZh: '沙特', numericId: '682' },
  QA: { code: 'QA', lon: 51.53, lat: 25.29, nameZh: '卡塔尔', numericId: '634' },
  KW: { code: 'KW', lon: 47.98, lat: 29.38, nameZh: '科威特', numericId: '414' },
  BH: { code: 'BH', lon: 50.59, lat: 26.22, nameZh: '巴林', numericId: '048' },
  OM: { code: 'OM', lon: 58.38, lat: 23.59, nameZh: '阿曼', numericId: '512' },
  JO: { code: 'JO', lon: 35.93, lat: 31.95, nameZh: '约旦', numericId: '400' },
  ZA: { code: 'ZA', lon: 28.05, lat: -26.2, nameZh: '南非', numericId: '710' },
  EG: { code: 'EG', lon: 31.24, lat: 30.04, nameZh: '埃及', numericId: '818' },
  NG: { code: 'NG', lon: 3.38, lat: 6.52, nameZh: '尼日利亚', numericId: '566' },
  MA: { code: 'MA', lon: -7.59, lat: 33.57, nameZh: '摩洛哥', numericId: '504' },
  KE: { code: 'KE', lon: 36.82, lat: -1.29, nameZh: '肯尼亚', numericId: '404' },
}

const EXTRA_COUNTRY_NAMES_ZH: Record<string, string> = {
  AP: '亚太',
  EU: '欧洲',
  BA: '波黑',
  MK: '北马其顿',
  ME: '黑山',
  LB: '黎巴嫩',
  IQ: '伊拉克',
  IR: '伊朗',
  SY: '叙利亚',
  YE: '也门',
  AF: '阿富汗',
  KG: '吉尔吉斯斯坦',
  TJ: '塔吉克斯坦',
  TM: '土库曼斯坦',
  KP: '朝鲜',
  BT: '不丹',
  MV: '马尔代夫',
  TL: '东帝汶',
  DZ: '阿尔及利亚',
  TN: '突尼斯',
  LY: '利比亚',
  ET: '埃塞俄比亚',
  GH: '加纳',
  TZ: '坦桑尼亚',
  UG: '乌干达',
  SN: '塞内加尔',
  CM: '喀麦隆',
  CI: '科特迪瓦',
  AO: '安哥拉',
  MU: '毛里求斯',
  VE: '委内瑞拉',
  BO: '玻利维亚',
  PY: '巴拉圭',
  GT: '危地马拉',
  HN: '洪都拉斯',
  SV: '萨尔瓦多',
  NI: '尼加拉瓜',
  CU: '古巴',
  DO: '多米尼加',
  JM: '牙买加',
  PR: '波多黎各',
  TT: '特立尼达和多巴哥',
  BS: '巴哈马',
  BM: '百慕大',
  KY: '开曼群岛',
  GU: '关岛',
  FJ: '斐济',
  PG: '巴布亚新几内亚',
  AD: '安道尔',
  LI: '列支敦士登',
  MC: '摩纳哥',
  SM: '圣马力诺',
  VA: '梵蒂冈',
  GI: '直布罗陀',
  FO: '法罗群岛',
  GL: '格陵兰',
  IM: '马恩岛',
  JE: '泽西岛',
  GG: '根西岛',
  PS: '巴勒斯坦',
  SC: '塞舌尔',
  AQ: '南极洲',
}

let zhRegionDisplayNames: Intl.DisplayNames | null | undefined

function lookupIntlCountryNameZh(cc: string): string {
  if (!/^[A-Z]{2}$/.test(cc) || cc === 'ZZ' || cc === 'XX') return ''
  try {
    if (zhRegionDisplayNames === undefined) {
      zhRegionDisplayNames =
        typeof Intl !== 'undefined' && 'DisplayNames' in Intl
          ? new Intl.DisplayNames(['zh-Hans'], { type: 'region' })
          : null
    }
    const resolved = zhRegionDisplayNames?.of(cc)
    if (!resolved) return ''
    const cleaned = resolved
      .replace(/特别行政区$/, '')
      .replace(/^中国(?=香港|澳门|台湾)/, '')
      .trim()
    if (
      !cleaned ||
      cleaned.toUpperCase() === cc ||
      cleaned === '未知区域' ||
      cleaned === '未知地区' ||
      /^[A-Za-z]{2,3}$/.test(cleaned)
    ) {
      return ''
    }
    return cleaned
  } catch {
    return ''
  }
}

export function isUnknownCountryCode(code?: string): boolean {
  const cc = normalizeCountryCode(code)
  return !cc || cc === 'UNKNOWN' || cc === 'ZZ' || cc === 'XX' || cc === '--'
}

export function isPrivateCountryCode(code?: string, fallback?: string): boolean {
  const cc = normalizeCountryCode(code)
  if (cc === 'PRIVATE' || cc === 'LAN' || cc === 'LOCAL') return true
  const fb = (fallback ?? '').trim()
  return fb.includes('内网') || fb.includes('私网') || fb.includes('局域网')
}

export function getCountryNameZh(code?: string, fallback?: string): string {
  const cc = normalizeCountryCode(code)
  if (cc && COUNTRY_COORDS[cc]?.nameZh) {
    return COUNTRY_COORDS[cc].nameZh
  }
  if (cc && EXTRA_COUNTRY_NAMES_ZH[cc]) {
    return EXTRA_COUNTRY_NAMES_ZH[cc]
  }
  if (isPrivateCountryCode(cc, fallback)) {
    return '内网'
  }
  if (cc && !isUnknownCountryCode(cc)) {
    const intlName = lookupIntlCountryNameZh(cc)
    if (intlName) return intlName
  }
  const fb = (fallback ?? '').trim()
  if (fb) {
    if (fb === '中国大陆') return '中国'
    if (fb === '中国香港') return '香港'
    if (fb === '中国台湾') return '台湾'
    if (fb === '中国澳门') return '澳门'
    if (fb === '印度尼西亚') return '印尼'
    if (fb === '沙特阿拉伯') return '沙特'
    if (fb === '内网/保留') return '内网'
    if (/[\u4e00-\u9fff]/.test(fb)) return fb
  }
  return '未识别'
}

export function formatCountryPathZh(
  path?: string[],
  separator = ' → ',
): string {
  const items = (path ?? [])
    .map((c) => normalizeCountryCode(c))
    .filter((cc) => !isUnknownCountryCode(cc))
    .map((cc) => getCountryNameZh(cc))
  return items.join(separator)
}

export function localizeCountryCodesInText(text?: string): string {
  if (!text) return ''
  return text.replace(
    /\b([A-Z]{2})(?:\s*(?:→|->|>)\s*([A-Z]{2}))+\b/g,
    (match) => {
      const parts = match
        .split(/\s*(?:→|->|>)\s*/)
        .map((code) => getCountryNameZh(code))
      return parts.join(' → ')
    },
  )
}

const CITY_COORDS: Record<string, [number, number]> = {
  beijing: [116.4, 39.9],
  北京: [116.4, 39.9],
  shanghai: [121.47, 31.23],
  上海: [121.47, 31.23],
  guangzhou: [113.26, 23.13],
  广州: [113.26, 23.13],
  shenzhen: [114.06, 22.54],
  深圳: [114.06, 22.54],
  hangzhou: [120.15, 30.27],
  杭州: [120.15, 30.27],
  nanjing: [118.8, 32.06],
  南京: [118.8, 32.06],
  chengdu: [104.07, 30.67],
  成都: [104.07, 30.67],
  'hong kong': [114.17, 22.32],
  香港: [114.17, 22.32],
  taipei: [121.56, 25.03],
  台北: [121.56, 25.03],
  tokyo: [139.69, 35.69],
  东京: [139.69, 35.69],
  osaka: [135.5, 34.69],
  大阪: [135.5, 34.69],
  seoul: [126.98, 37.57],
  首尔: [126.98, 37.57],
  singapore: [103.82, 1.35],
  新加坡: [103.82, 1.35],
  'los angeles': [-118.24, 34.05],
  'san jose': [-121.89, 37.34],
  seattle: [-122.33, 47.61],
  dallas: [-96.8, 32.78],
  'new york': [-74.01, 40.71],
  ashburn: [-77.49, 39.04],
  chicago: [-87.63, 41.88],
  miami: [-80.19, 25.76],
  london: [-0.13, 51.51],
  frankfurt: [8.68, 50.11],
  amsterdam: [4.9, 52.37],
  paris: [2.35, 48.86],
  sydney: [151.21, -33.87],
}

export function getCoordForLocation(
  countryCode?: string,
  city?: string,
): [number, number] | null {
  if (city) {
    const key = city.trim().toLowerCase()
    if (CITY_COORDS[key]) return CITY_COORDS[key]
    if (CITY_COORDS[city.trim()]) return CITY_COORDS[city.trim()]
  }
  const cc = normalizeCountryCode(countryCode)
  const hit = COUNTRY_COORDS[cc]
  if (!hit) return null
  return [hit.lon, hit.lat]
}

export const NUMERIC_TO_ISO: Record<string, string> = Object.fromEntries(
  Object.values(COUNTRY_COORDS)
    .filter((c) => Boolean(c.numericId))
    .map((c) => [c.numericId as string, c.code]),
)

export function isPrivateIPv4OrV6(ip?: string): boolean {
  if (!ip) return false
  const s = ip.trim().toLowerCase()
  if (s === '::1' || s.startsWith('fc') || s.startsWith('fd') || s.startsWith('fe80:')) {
    return true
  }
  const parts = s.split('.')
  if (parts.length !== 4) return false
  const a = Number(parts[0])
  const b = Number(parts[1])
  if (Number.isNaN(a) || Number.isNaN(b)) return false
  if (a === 10 || a === 127 || a === 0) return true
  if (a === 172 && b >= 16 && b <= 31) return true
  if (a === 192 && b === 168) return true
  if (a === 169 && b === 254) return true
  if (a === 100 && b >= 64 && b <= 127) return true
  if (a === 198 && (b === 18 || b === 19)) return true
  return false
}

const HOST_COUNTRY_PATTERNS: Array<{ re: RegExp; code: string }> = [
  { re: /(?:^|[._-])(hk|hongkong)\d*(?:[._-]|$)|香港/i, code: 'HK' },
  { re: /(?:^|[._-])(tw|taiwan|tpe)\d*(?:[._-]|$)|台湾|台灣/i, code: 'TW' },
  { re: /(?:^|[._-])(jp|japan|tyo|osa|nrt|kix)\d*(?:[._-]|$)|日本|东京|大阪/i, code: 'JP' },
  { re: /(?:^|[._-])(sg|sgp|singapore|sin)\d*(?:[._-]|$)|新加坡|狮城/i, code: 'SG' },
  { re: /(?:^|[._-])(us|usa|lax|sjc|sea|nyc|iad|ord|dfw)\d*(?:[._-]|$)|美国|洛杉矶|硅谷|西雅图/i, code: 'US' },
  { re: /(?:^|[._-])(kr|kor|korea|icn|sel)\d*(?:[._-]|$)|韩国|首尔/i, code: 'KR' },
  { re: /(?:^|[._-])(vn|vietnam|sgn|han)\d*(?:[._-]|$)|越南/i, code: 'VN' },
  { re: /(?:^|[._-])(gb|uk|lon|lhr)\d*(?:[._-]|$)|英国|伦敦/i, code: 'GB' },
  { re: /(?:^|[._-])(de|fra|germany)\d*(?:[._-]|$)|德国|法兰克福/i, code: 'DE' },
  { re: /(?:^|[._-])(fr|par|cdg|france)\d*(?:[._-]|$)|法国|巴黎/i, code: 'FR' },
  { re: /(?:^|[._-])(nl|ams)\d*(?:[._-]|$)|荷兰|阿姆斯特丹/i, code: 'NL' },
  { re: /(?:^|[._-])(ca|yvr|yyz|canada)\d*(?:[._-]|$)|加拿大/i, code: 'CA' },
  { re: /(?:^|[._-])(au|syd|mel|australia)\d*(?:[._-]|$)|澳大利亚|澳洲|悉尼/i, code: 'AU' },
  { re: /(?:^|[._-])(cn|bj|sh|gz|sz|china)\d*(?:[._-]|$)|中国|北京|上海|广州|深圳/i, code: 'CN' },
]

export function inferCountryCode(host?: string, name?: string): string {
  for (const text of [host, name]) {
    if (!text) continue
    for (const p of HOST_COUNTRY_PATTERNS) {
      if (p.re.test(text)) return p.code
    }
  }
  return ''
}

export const REGION_PRESET_OPTIONS = [
  { code: 'CN', name: '中国大陆', lat: 35.8, lon: 116.4 },
  { code: 'HK', name: '香港', lat: 22.32, lon: 114.17 },
  { code: 'TW', name: '台湾', lat: 25.03, lon: 121.56 },
  { code: 'JP', name: '日本', lat: 35.69, lon: 139.69 },
  { code: 'SG', name: '新加坡', lat: 1.35, lon: 103.82 },
  { code: 'KR', name: '韩国', lat: 37.57, lon: 126.98 },
  { code: 'US', name: '美国西岸', lat: 34.05, lon: -118.24 },
  { code: 'DE', name: '德国法兰克福', lat: 50.11, lon: 8.68 },
  { code: 'GB', name: '英国伦敦', lat: 51.51, lon: -0.13 },
  { code: 'NL', name: '荷兰阿姆斯特丹', lat: 52.37, lon: 4.9 },
  { code: 'AU', name: '澳大利亚悉尼', lat: -33.87, lon: 151.21 },
]
