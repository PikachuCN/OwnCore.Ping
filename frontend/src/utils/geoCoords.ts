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

export interface ChinaCityMatch {
  key: string
  shortName: string
  fullName: string
  province?: string
  lon: number
  lat: number
}

interface ChinaCityEntry {
  name: string
  province?: string
  lat: number
  lon: number
  aliases?: string[]
}

interface ChinaProvinceEntry {
  name: string
  capital: string
  lat: number
  lon: number
  aliases?: string[]
}

const CHINA_MUNICIPALITIES: ChinaCityEntry[] = [
  { name: '北京', lat: 39.9, lon: 116.41, aliases: ['北京市', 'beijing', 'peking'] },
  { name: '上海', lat: 31.23, lon: 121.47, aliases: ['上海市', 'shanghai'] },
  { name: '天津', lat: 39.13, lon: 117.2, aliases: ['天津市', 'tianjin'] },
  { name: '重庆', lat: 29.56, lon: 106.55, aliases: ['重庆市', 'chongqing'] },
]

const CHINA_PROVINCES: ChinaProvinceEntry[] = [
  { name: '北京', capital: '北京', lat: 39.9, lon: 116.41, aliases: ['beijing'] },
  { name: '上海', capital: '上海', lat: 31.23, lon: 121.47, aliases: ['shanghai'] },
  { name: '天津', capital: '天津', lat: 39.13, lon: 117.2, aliases: ['tianjin'] },
  { name: '重庆', capital: '重庆', lat: 29.56, lon: 106.55, aliases: ['chongqing'] },
  { name: '广东', capital: '广州', lat: 23.13, lon: 113.26, aliases: ['guangdong'] },
  { name: '浙江', capital: '杭州', lat: 30.27, lon: 120.15, aliases: ['zhejiang'] },
  { name: '江苏', capital: '南京', lat: 32.06, lon: 118.8, aliases: ['jiangsu'] },
  { name: '四川', capital: '成都', lat: 30.67, lon: 104.07, aliases: ['sichuan'] },
  { name: '湖北', capital: '武汉', lat: 30.59, lon: 114.31, aliases: ['hubei'] },
  { name: '陕西', capital: '西安', lat: 34.34, lon: 108.94, aliases: ['shaanxi'] },
  { name: '山东', capital: '济南', lat: 36.65, lon: 117.12, aliases: ['shandong'] },
  { name: '河南', capital: '郑州', lat: 34.75, lon: 113.62, aliases: ['henan'] },
  { name: '湖南', capital: '长沙', lat: 28.23, lon: 112.94, aliases: ['hunan'] },
  { name: '安徽', capital: '合肥', lat: 31.82, lon: 117.23, aliases: ['anhui'] },
  { name: '福建', capital: '福州', lat: 26.07, lon: 119.3, aliases: ['fujian'] },
  { name: '江西', capital: '南昌', lat: 28.68, lon: 115.86, aliases: ['jiangxi'] },
  { name: '河北', capital: '石家庄', lat: 38.04, lon: 114.51, aliases: ['hebei'] },
  { name: '山西', capital: '太原', lat: 37.87, lon: 112.55, aliases: ['shanxi'] },
  { name: '辽宁', capital: '沈阳', lat: 41.8, lon: 123.43, aliases: ['liaoning'] },
  { name: '吉林', capital: '长春', lat: 43.82, lon: 125.32, aliases: ['jilin'] },
  { name: '黑龙江', capital: '哈尔滨', lat: 45.8, lon: 126.53, aliases: ['heilongjiang'] },
  { name: '内蒙古', capital: '呼和浩特', lat: 40.84, lon: 111.75, aliases: ['inner mongolia', 'neimenggu'] },
  { name: '广西', capital: '南宁', lat: 22.82, lon: 108.37, aliases: ['guangxi'] },
  { name: '海南', capital: '海口', lat: 20.04, lon: 110.2, aliases: ['hainan'] },
  { name: '云南', capital: '昆明', lat: 25.04, lon: 102.71, aliases: ['yunnan'] },
  { name: '贵州', capital: '贵阳', lat: 26.65, lon: 106.63, aliases: ['guizhou'] },
  { name: '甘肃', capital: '兰州', lat: 36.06, lon: 103.83, aliases: ['gansu'] },
  { name: '青海', capital: '西宁', lat: 36.62, lon: 101.78, aliases: ['qinghai'] },
  { name: '宁夏', capital: '银川', lat: 38.49, lon: 106.23, aliases: ['ningxia'] },
  { name: '新疆', capital: '乌鲁木齐', lat: 43.83, lon: 87.62, aliases: ['xinjiang'] },
  { name: '西藏', capital: '拉萨', lat: 29.65, lon: 91.17, aliases: ['tibet', 'xizang'] },
]

const CHINA_CITIES: ChinaCityEntry[] = [
  // Guangdong
  { name: '广州', province: '广东', lat: 23.13, lon: 113.26, aliases: ['guangzhou', 'canton'] },
  { name: '深圳', province: '广东', lat: 22.54, lon: 114.06, aliases: ['shenzhen'] },
  { name: '东莞', province: '广东', lat: 23.02, lon: 113.75, aliases: ['dongguan'] },
  { name: '佛山', province: '广东', lat: 23.02, lon: 113.12, aliases: ['foshan'] },
  { name: '珠海', province: '广东', lat: 22.27, lon: 113.58, aliases: ['zhuhai'] },
  { name: '中山', province: '广东', lat: 22.52, lon: 113.39, aliases: ['zhongshan'] },
  { name: '惠州', province: '广东', lat: 23.11, lon: 114.42, aliases: ['huizhou'] },
  { name: '汕头', province: '广东', lat: 23.35, lon: 116.68, aliases: ['shantou'] },
  { name: '江门', province: '广东', lat: 22.58, lon: 113.08, aliases: ['jiangmen'] },
  { name: '湛江', province: '广东', lat: 21.27, lon: 110.36, aliases: ['zhanjiang'] },
  { name: '茂名', province: '广东', lat: 21.66, lon: 110.93, aliases: ['maoming'] },
  { name: '肇庆', province: '广东', lat: 23.05, lon: 112.47, aliases: ['zhaoqing'] },
  { name: '清远', province: '广东', lat: 23.68, lon: 113.06, aliases: ['qingyuan'] },
  { name: '揭阳', province: '广东', lat: 23.55, lon: 116.37, aliases: ['jieyang'] },
  { name: '潮州', province: '广东', lat: 23.66, lon: 116.62, aliases: ['chaozhou'] },
  { name: '梅州', province: '广东', lat: 24.29, lon: 116.12, aliases: ['meizhou'] },
  { name: '韶关', province: '广东', lat: 24.81, lon: 113.6, aliases: ['shaoguan'] },
  { name: '河源', province: '广东', lat: 23.74, lon: 114.7, aliases: ['heyuan'] },
  { name: '阳江', province: '广东', lat: 21.86, lon: 111.98, aliases: ['yangjiang'] },
  { name: '汕尾', province: '广东', lat: 22.79, lon: 115.38, aliases: ['shanwei'] },
  { name: '云浮', province: '广东', lat: 22.92, lon: 112.04, aliases: ['yunfu'] },

  // Zhejiang
  { name: '杭州', province: '浙江', lat: 30.27, lon: 120.15, aliases: ['hangzhou'] },
  { name: '宁波', province: '浙江', lat: 29.87, lon: 121.54, aliases: ['ningbo'] },
  { name: '温州', province: '浙江', lat: 28.0, lon: 120.7, aliases: ['wenzhou'] },
  { name: '嘉兴', province: '浙江', lat: 30.75, lon: 120.76, aliases: ['jiaxing'] },
  { name: '湖州', province: '浙江', lat: 30.89, lon: 120.09, aliases: ['huzhou'] },
  { name: '绍兴', province: '浙江', lat: 30.03, lon: 120.58, aliases: ['shaoxing'] },
  { name: '金华', province: '浙江', lat: 29.08, lon: 119.65, aliases: ['jinhua', '义乌'] },
  { name: '衢州', province: '浙江', lat: 28.97, lon: 118.86, aliases: ['quzhou'] },
  { name: '舟山', province: '浙江', lat: 30.02, lon: 122.21, aliases: ['zhoushan'] },
  { name: '台州', province: '浙江', lat: 28.66, lon: 121.42, aliases: ['taizhou'] },
  { name: '丽水', province: '浙江', lat: 28.47, lon: 119.92, aliases: ['lishui'] },

  // Jiangsu
  { name: '南京', province: '江苏', lat: 32.06, lon: 118.8, aliases: ['nanjing'] },
  { name: '苏州', province: '江苏', lat: 31.3, lon: 120.58, aliases: ['suzhou', '昆山'] },
  { name: '无锡', province: '江苏', lat: 31.49, lon: 120.31, aliases: ['wuxi', '江阴'] },
  { name: '常州', province: '江苏', lat: 31.81, lon: 119.97, aliases: ['changzhou'] },
  { name: '南通', province: '江苏', lat: 31.98, lon: 120.89, aliases: ['nantong'] },
  { name: '徐州', province: '江苏', lat: 34.21, lon: 117.28, aliases: ['xuzhou'] },
  { name: '扬州', province: '江苏', lat: 32.39, lon: 119.41, aliases: ['yangzhou'] },
  { name: '镇江', province: '江苏', lat: 32.19, lon: 119.43, aliases: ['zhenjiang'] },
  { name: '盐城', province: '江苏', lat: 33.35, lon: 120.16, aliases: ['yancheng'] },
  { name: '淮安', province: '江苏', lat: 33.61, lon: 119.02, aliases: ['huaian'] },
  { name: '连云港', province: '江苏', lat: 34.6, lon: 119.22, aliases: ['lianyungang'] },
  { name: '泰州', province: '江苏', lat: 32.46, lon: 119.92 },
  { name: '宿迁', province: '江苏', lat: 33.96, lon: 118.28, aliases: ['suqian'] },

  // Sichuan
  { name: '成都', province: '四川', lat: 30.67, lon: 104.07, aliases: ['chengdu'] },
  { name: '绵阳', province: '四川', lat: 31.47, lon: 104.68, aliases: ['mianyang'] },
  { name: '德阳', province: '四川', lat: 31.13, lon: 104.4, aliases: ['deyang'] },
  { name: '宜宾', province: '四川', lat: 28.75, lon: 104.64, aliases: ['yibin'] },
  { name: '泸州', province: '四川', lat: 28.87, lon: 105.44, aliases: ['luzhou'] },
  { name: '南充', province: '四川', lat: 30.84, lon: 106.11, aliases: ['nanchong'] },
  { name: '乐山', province: '四川', lat: 29.55, lon: 103.77, aliases: ['leshan'] },
  { name: '达州', province: '四川', lat: 31.21, lon: 107.47, aliases: ['dazhou'] },
  { name: '眉山', province: '四川', lat: 30.08, lon: 103.85, aliases: ['meishan'] },
  { name: '自贡', province: '四川', lat: 29.34, lon: 104.78, aliases: ['zigong'] },
  { name: '内江', province: '四川', lat: 29.58, lon: 105.06, aliases: ['neijiang'] },
  { name: '攀枝花', province: '四川', lat: 26.58, lon: 101.72, aliases: ['panzhihua'] },

  // Hubei
  { name: '武汉', province: '湖北', lat: 30.59, lon: 114.31, aliases: ['wuhan'] },
  { name: '宜昌', province: '湖北', lat: 30.69, lon: 111.29, aliases: ['yichang'] },
  { name: '襄阳', province: '湖北', lat: 32.01, lon: 112.12, aliases: ['xiangyang'] },
  { name: '荆州', province: '湖北', lat: 30.34, lon: 112.24, aliases: ['jingzhou'] },
  { name: '十堰', province: '湖北', lat: 32.63, lon: 110.8, aliases: ['shiyan'] },
  { name: '黄石', province: '湖北', lat: 30.2, lon: 115.04, aliases: ['huangshi'] },
  { name: '孝感', province: '湖北', lat: 30.92, lon: 113.92, aliases: ['xiaogan'] },
  { name: '黄冈', province: '湖北', lat: 30.45, lon: 114.87, aliases: ['huanggang'] },
  { name: '咸宁', province: '湖北', lat: 29.84, lon: 114.32, aliases: ['xianning'] },
  { name: '荆门', province: '湖北', lat: 31.04, lon: 112.2, aliases: ['jingmen'] },
  { name: '鄂州', province: '湖北', lat: 30.39, lon: 114.89, aliases: ['ezhou'] },
  { name: '恩施', province: '湖北', lat: 30.27, lon: 109.49, aliases: ['enshi'] },

  // Shaanxi
  { name: '西安', province: '陕西', lat: 34.34, lon: 108.94, aliases: ['xian', "xi'an"] },
  { name: '咸阳', province: '陕西', lat: 34.33, lon: 108.71, aliases: ['xianyang'] },
  { name: '宝鸡', province: '陕西', lat: 34.36, lon: 107.24, aliases: ['baoji'] },
  { name: '渭南', province: '陕西', lat: 34.5, lon: 109.51, aliases: ['weinan'] },
  { name: '榆林', province: '陕西', lat: 38.29, lon: 109.73, aliases: ['yulin'] },
  { name: '延安', province: '陕西', lat: 36.59, lon: 109.49, aliases: ['yanan'] },
  { name: '汉中', province: '陕西', lat: 33.07, lon: 107.02, aliases: ['hanzhong'] },
  { name: '安康', province: '陕西', lat: 32.68, lon: 109.03, aliases: ['ankang'] },

  // Shandong
  { name: '济南', province: '山东', lat: 36.65, lon: 117.12, aliases: ['jinan'] },
  { name: '青岛', province: '山东', lat: 36.07, lon: 120.38, aliases: ['qingdao'] },
  { name: '烟台', province: '山东', lat: 37.46, lon: 121.45, aliases: ['yantai'] },
  { name: '潍坊', province: '山东', lat: 36.71, lon: 119.16, aliases: ['weifang'] },
  { name: '临沂', province: '山东', lat: 35.1, lon: 118.36, aliases: ['linyi'] },
  { name: '淄博', province: '山东', lat: 36.81, lon: 118.05, aliases: ['zibo'] },
  { name: '济宁', province: '山东', lat: 35.41, lon: 116.59, aliases: ['jining'] },
  { name: '威海', province: '山东', lat: 37.51, lon: 122.12, aliases: ['weihai'] },
  { name: '泰安', province: '山东', lat: 36.2, lon: 117.09, aliases: ['taian'] },
  { name: '日照', province: '山东', lat: 35.42, lon: 119.53, aliases: ['rizhao'] },
  { name: '东营', province: '山东', lat: 37.43, lon: 118.67, aliases: ['dongying'] },
  { name: '德州', province: '山东', lat: 37.43, lon: 116.36, aliases: ['dezhou'] },
  { name: '聊城', province: '山东', lat: 36.46, lon: 115.99, aliases: ['liaocheng'] },
  { name: '滨州', province: '山东', lat: 37.38, lon: 117.97, aliases: ['binzhou'] },
  { name: '菏泽', province: '山东', lat: 35.23, lon: 115.48, aliases: ['heze'] },
  { name: '枣庄', province: '山东', lat: 34.81, lon: 117.32, aliases: ['zaozhuang'] },

  // Henan
  { name: '郑州', province: '河南', lat: 34.75, lon: 113.62, aliases: ['zhengzhou'] },
  { name: '洛阳', province: '河南', lat: 34.62, lon: 112.45, aliases: ['luoyang'] },
  { name: '开封', province: '河南', lat: 34.8, lon: 114.31, aliases: ['kaifeng'] },
  { name: '南阳', province: '河南', lat: 32.99, lon: 112.53, aliases: ['nanyang'] },
  { name: '新乡', province: '河南', lat: 35.3, lon: 113.93, aliases: ['xinxiang'] },
  { name: '安阳', province: '河南', lat: 36.1, lon: 114.39, aliases: ['anyang'] },
  { name: '许昌', province: '河南', lat: 34.04, lon: 113.85, aliases: ['xuchang'] },
  { name: '焦作', province: '河南', lat: 35.22, lon: 113.24, aliases: ['jiaozuo'] },
  { name: '平顶山', province: '河南', lat: 33.77, lon: 113.19, aliases: ['pingdingshan'] },
  { name: '商丘', province: '河南', lat: 34.41, lon: 115.66, aliases: ['shangqiu'] },
  { name: '信阳', province: '河南', lat: 32.15, lon: 114.09, aliases: ['xinyang'] },
  { name: '周口', province: '河南', lat: 33.63, lon: 114.7, aliases: ['zhoukou'] },
  { name: '驻马店', province: '河南', lat: 33.01, lon: 114.02, aliases: ['zhumadian'] },

  // Hunan
  { name: '长沙', province: '湖南', lat: 28.23, lon: 112.94, aliases: ['changsha'] },
  { name: '株洲', province: '湖南', lat: 27.83, lon: 113.13, aliases: ['zhuzhou'] },
  { name: '湘潭', province: '湖南', lat: 27.83, lon: 112.94, aliases: ['xiangtan'] },
  { name: '衡阳', province: '湖南', lat: 26.89, lon: 112.57, aliases: ['hengyang'] },
  { name: '岳阳', province: '湖南', lat: 29.36, lon: 113.13, aliases: ['yueyang'] },
  { name: '常德', province: '湖南', lat: 29.03, lon: 111.7, aliases: ['changde'] },
  { name: '郴州', province: '湖南', lat: 25.77, lon: 113.01, aliases: ['chenzhou'] },
  { name: '邵阳', province: '湖南', lat: 27.24, lon: 111.47, aliases: ['shaoyang'] },
  { name: '益阳', province: '湖南', lat: 28.55, lon: 112.36, aliases: ['yiyang'] },
  { name: '永州', province: '湖南', lat: 26.42, lon: 111.61, aliases: ['yongzhou'] },
  { name: '怀化', province: '湖南', lat: 27.57, lon: 110.0, aliases: ['huaihua'] },
  { name: '张家界', province: '湖南', lat: 29.12, lon: 110.48, aliases: ['zhangjiajie'] },
  { name: '娄底', province: '湖南', lat: 27.7, lon: 112.0, aliases: ['loudi'] },

  // Anhui
  { name: '合肥', province: '安徽', lat: 31.82, lon: 117.23, aliases: ['hefei'] },
  { name: '芜湖', province: '安徽', lat: 31.35, lon: 118.43, aliases: ['wuhu'] },
  { name: '蚌埠', province: '安徽', lat: 32.92, lon: 117.39, aliases: ['bengbu'] },
  { name: '马鞍山', province: '安徽', lat: 31.67, lon: 118.51, aliases: ['maanshan'] },
  { name: '安庆', province: '安徽', lat: 30.54, lon: 117.06, aliases: ['anqing'] },
  { name: '滁州', province: '安徽', lat: 32.3, lon: 118.32, aliases: ['chuzhou'] },
  { name: '阜阳', province: '安徽', lat: 32.89, lon: 115.81, aliases: ['fuyang'] },
  { name: '宿州', province: '安徽', lat: 33.65, lon: 116.96 },
  { name: '六安', province: '安徽', lat: 31.74, lon: 116.52, aliases: ['luan'] },
  { name: '黄山', province: '安徽', lat: 29.71, lon: 118.34, aliases: ['huangshan'] },
  { name: '淮南', province: '安徽', lat: 32.63, lon: 117.0, aliases: ['huainan'] },
  { name: '淮北', province: '安徽', lat: 33.96, lon: 116.8, aliases: ['huaibei'] },
  { name: '铜陵', province: '安徽', lat: 30.95, lon: 117.81, aliases: ['tongling'] },
  { name: '亳州', province: '安徽', lat: 33.84, lon: 115.78, aliases: ['bozhou'] },
  { name: '宣城', province: '安徽', lat: 30.94, lon: 118.76, aliases: ['xuancheng'] },

  // Fujian
  { name: '福州', province: '福建', lat: 26.07, lon: 119.3, aliases: ['fuzhou'] },
  { name: '厦门', province: '福建', lat: 24.48, lon: 118.09, aliases: ['xiamen', 'amoy'] },
  { name: '泉州', province: '福建', lat: 24.87, lon: 118.68, aliases: ['quanzhou', '晋江'] },
  { name: '漳州', province: '福建', lat: 24.51, lon: 117.65, aliases: ['zhangzhou'] },
  { name: '莆田', province: '福建', lat: 25.45, lon: 119.01, aliases: ['putian'] },
  { name: '龙岩', province: '福建', lat: 25.08, lon: 117.02, aliases: ['longyan'] },
  { name: '三明', province: '福建', lat: 26.26, lon: 117.64, aliases: ['sanming'] },
  { name: '南平', province: '福建', lat: 26.64, lon: 118.18, aliases: ['nanping'] },
  { name: '宁德', province: '福建', lat: 26.67, lon: 119.55, aliases: ['ningde'] },

  // Jiangxi
  { name: '南昌', province: '江西', lat: 28.68, lon: 115.86, aliases: ['nanchang'] },
  { name: '赣州', province: '江西', lat: 25.83, lon: 114.93, aliases: ['ganzhou'] },
  { name: '九江', province: '江西', lat: 29.71, lon: 116.0, aliases: ['jiujiang'] },
  { name: '上饶', province: '江西', lat: 28.45, lon: 117.94, aliases: ['shangrao'] },
  { name: '宜春', province: '江西', lat: 27.81, lon: 114.42, aliases: ['yichun'] },
  { name: '吉安', province: '江西', lat: 27.11, lon: 114.99, aliases: ['jian'] },
  { name: '抚州', province: '江西', lat: 27.95, lon: 116.36 },
  { name: '景德镇', province: '江西', lat: 29.27, lon: 117.18, aliases: ['jingdezhen'] },
  { name: '萍乡', province: '江西', lat: 27.62, lon: 113.85, aliases: ['pingxiang'] },
  { name: '新余', province: '江西', lat: 27.82, lon: 114.92, aliases: ['xinyu'] },
  { name: '鹰潭', province: '江西', lat: 28.26, lon: 117.07, aliases: ['yingtan'] },

  // Hebei
  { name: '石家庄', province: '河北', lat: 38.04, lon: 114.51, aliases: ['shijiazhuang'] },
  { name: '唐山', province: '河北', lat: 39.63, lon: 118.18, aliases: ['tangshan'] },
  { name: '廊坊', province: '河北', lat: 39.54, lon: 116.68, aliases: ['langfang', '固安', '三河', '燕郊'] },
  { name: '保定', province: '河北', lat: 38.87, lon: 115.46, aliases: ['baoding'] },
  { name: '张家口', province: '河北', lat: 40.77, lon: 114.88, aliases: ['zhangjiakou', '张北', '怀来'] },
  { name: '秦皇岛', province: '河北', lat: 39.94, lon: 119.6, aliases: ['qinhuangdao'] },
  { name: '邯郸', province: '河北', lat: 36.63, lon: 114.54, aliases: ['handan'] },
  { name: '沧州', province: '河北', lat: 38.3, lon: 116.84, aliases: ['cangzhou'] },
  { name: '邢台', province: '河北', lat: 37.07, lon: 114.5, aliases: ['xingtai'] },
  { name: '承德', province: '河北', lat: 40.95, lon: 117.96, aliases: ['chengde'] },
  { name: '衡水', province: '河北', lat: 37.74, lon: 115.67, aliases: ['hengshui'] },

  // Shanxi
  { name: '太原', province: '山西', lat: 37.87, lon: 112.55, aliases: ['taiyuan'] },
  { name: '大同', province: '山西', lat: 40.08, lon: 113.3, aliases: ['datong'] },
  { name: '运城', province: '山西', lat: 35.03, lon: 111.01, aliases: ['yuncheng'] },
  { name: '长治', province: '山西', lat: 36.2, lon: 113.12, aliases: ['changzhi'] },
  { name: '晋中', province: '山西', lat: 37.69, lon: 112.75, aliases: ['jinzhong'] },
  { name: '临汾', province: '山西', lat: 36.09, lon: 111.52, aliases: ['linfen'] },
  { name: '晋城', province: '山西', lat: 35.49, lon: 112.85, aliases: ['jincheng'] },
  { name: '阳泉', province: '山西', lat: 37.86, lon: 113.58, aliases: ['yangquan'] },
  { name: '朔州', province: '山西', lat: 39.33, lon: 112.43, aliases: ['shuozhou'] },
  { name: '忻州', province: '山西', lat: 38.42, lon: 112.73, aliases: ['xinzhou'] },
  { name: '吕梁', province: '山西', lat: 37.52, lon: 111.14, aliases: ['lvliang'] },

  // Northeast
  { name: '沈阳', province: '辽宁', lat: 41.8, lon: 123.43, aliases: ['shenyang'] },
  { name: '大连', province: '辽宁', lat: 38.91, lon: 121.61, aliases: ['dalian'] },
  { name: '鞍山', province: '辽宁', lat: 41.11, lon: 122.99, aliases: ['anshan'] },
  { name: '锦州', province: '辽宁', lat: 41.11, lon: 121.13, aliases: ['jinzhou'] },
  { name: '丹东', province: '辽宁', lat: 40.0, lon: 124.35, aliases: ['dandong'] },
  { name: '营口', province: '辽宁', lat: 40.67, lon: 122.24, aliases: ['yingkou'] },
  { name: '抚顺', province: '辽宁', lat: 41.88, lon: 123.96, aliases: ['fushun'] },
  { name: '盘锦', province: '辽宁', lat: 41.12, lon: 122.07, aliases: ['panjin'] },
  { name: '葫芦岛', province: '辽宁', lat: 40.71, lon: 120.84, aliases: ['huludao'] },
  { name: '长春', province: '吉林', lat: 43.82, lon: 125.32, aliases: ['changchun'] },
  { name: '吉林', province: '吉林', lat: 43.84, lon: 126.55, aliases: ['吉林市', 'jilin city'] },
  { name: '延边', province: '吉林', lat: 42.89, lon: 129.51, aliases: ['yanbian', '延吉'] },
  { name: '四平', province: '吉林', lat: 43.17, lon: 124.35, aliases: ['siping'] },
  { name: '通化', province: '吉林', lat: 41.73, lon: 125.94, aliases: ['tonghua'] },
  { name: '松原', province: '吉林', lat: 45.14, lon: 124.83, aliases: ['songyuan'] },
  { name: '哈尔滨', province: '黑龙江', lat: 45.8, lon: 126.53, aliases: ['harbin'] },
  { name: '大庆', province: '黑龙江', lat: 46.59, lon: 125.1, aliases: ['daqing'] },
  { name: '齐齐哈尔', province: '黑龙江', lat: 47.35, lon: 123.92, aliases: ['qiqihar'] },
  { name: '牡丹江', province: '黑龙江', lat: 44.55, lon: 129.63, aliases: ['mudanjiang'] },
  { name: '佳木斯', province: '黑龙江', lat: 46.8, lon: 130.32, aliases: ['jiamusi'] },
  { name: '绥化', province: '黑龙江', lat: 46.65, lon: 126.97, aliases: ['suihua'] },

  // Inner Mongolia
  { name: '呼和浩特', province: '内蒙古', lat: 40.84, lon: 111.75, aliases: ['hohhot', 'huhehaote'] },
  { name: '包头', province: '内蒙古', lat: 40.66, lon: 109.84, aliases: ['baotou'] },
  { name: '乌兰察布', province: '内蒙古', lat: 40.99, lon: 113.13, aliases: ['ulanqab', 'wulanchabu'] },
  { name: '赤峰', province: '内蒙古', lat: 42.26, lon: 118.89, aliases: ['chifeng'] },
  { name: '鄂尔多斯', province: '内蒙古', lat: 39.61, lon: 109.78, aliases: ['ordos', 'eerduosi'] },
  { name: '通辽', province: '内蒙古', lat: 43.65, lon: 122.24, aliases: ['tongliao'] },
  { name: '呼伦贝尔', province: '内蒙古', lat: 49.21, lon: 119.77, aliases: ['hulunbuir'] },
  { name: '巴彦淖尔', province: '内蒙古', lat: 40.74, lon: 107.39, aliases: ['bayannur'] },

  // South / Southwest / Northwest
  { name: '南宁', province: '广西', lat: 22.82, lon: 108.37, aliases: ['nanning'] },
  { name: '柳州', province: '广西', lat: 24.33, lon: 109.43, aliases: ['liuzhou'] },
  { name: '桂林', province: '广西', lat: 25.27, lon: 110.29, aliases: ['guilin'] },
  { name: '北海', province: '广西', lat: 21.48, lon: 109.12, aliases: ['beihai'] },
  { name: '玉林', province: '广西', lat: 22.65, lon: 110.18 },
  { name: '梧州', province: '广西', lat: 23.48, lon: 111.28, aliases: ['wuzhou'] },
  { name: '海口', province: '海南', lat: 20.04, lon: 110.2, aliases: ['haikou'] },
  { name: '三亚', province: '海南', lat: 18.25, lon: 109.51, aliases: ['sanya'] },
  { name: '儋州', province: '海南', lat: 19.52, lon: 109.58, aliases: ['danzhou'] },
  { name: '昆明', province: '云南', lat: 25.04, lon: 102.71, aliases: ['kunming'] },
  { name: '大理', province: '云南', lat: 25.61, lon: 100.27, aliases: ['dali'] },
  { name: '丽江', province: '云南', lat: 26.86, lon: 100.23, aliases: ['lijiang'] },
  { name: '曲靖', province: '云南', lat: 25.49, lon: 103.8, aliases: ['qujing'] },
  { name: '贵阳', province: '贵州', lat: 26.65, lon: 106.63, aliases: ['guiyang', '贵安'] },
  { name: '遵义', province: '贵州', lat: 27.73, lon: 106.93, aliases: ['zunyi'] },
  { name: '六盘水', province: '贵州', lat: 26.59, lon: 104.83, aliases: ['liupanshui'] },
  { name: '安顺', province: '贵州', lat: 26.25, lon: 105.95, aliases: ['anshun'] },
  { name: '兰州', province: '甘肃', lat: 36.06, lon: 103.83, aliases: ['lanzhou'] },
  { name: '天水', province: '甘肃', lat: 34.58, lon: 105.72, aliases: ['tianshui'] },
  { name: '酒泉', province: '甘肃', lat: 39.73, lon: 98.49, aliases: ['jiuquan'] },
  { name: '西宁', province: '青海', lat: 36.62, lon: 101.78, aliases: ['xining'] },
  { name: '银川', province: '宁夏', lat: 38.49, lon: 106.23, aliases: ['yinchuan'] },
  { name: '中卫', province: '宁夏', lat: 37.5, lon: 105.2, aliases: ['zhongwei'] },
  { name: '乌鲁木齐', province: '新疆', lat: 43.83, lon: 87.62, aliases: ['urumqi', 'wulumuqi'] },
  { name: '克拉玛依', province: '新疆', lat: 45.58, lon: 84.89, aliases: ['karamay'] },
  { name: '伊犁', province: '新疆', lat: 43.92, lon: 81.32, aliases: ['yili', '伊宁'] },
  { name: '喀什', province: '新疆', lat: 39.47, lon: 75.99, aliases: ['kashgar'] },
  { name: '库尔勒', province: '新疆', lat: 41.73, lon: 86.17, aliases: ['korla'] },
  { name: '拉萨', province: '西藏', lat: 29.65, lon: 91.17, aliases: ['lhasa'] },
  { name: '林芝', province: '西藏', lat: 29.65, lon: 94.36, aliases: ['nyingchi'] },
]

function containsAliasToken(text: string, lower: string, name: string, aliases?: string[]): boolean {
  if (name && text.includes(name)) return true
  if (!aliases) return false
  for (const a of aliases) {
    if (!a) continue
    const al = a.toLowerCase()
    if (/^[\x00-\x7F]+$/.test(al)) {
      const re = new RegExp(`(?:^|[^a-z])${al.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(?:$|[^a-z])`)
      if (re.test(lower)) return true
    } else if (text.includes(a)) {
      return true
    }
  }
  return false
}

function matchChinaProvince(text: string): ChinaProvinceEntry | null {
  const lower = text.toLowerCase()
  for (const p of CHINA_PROVINCES) {
    if (text.includes(p.name)) return p
    if (p.aliases?.some((a) => lower.includes(a.toLowerCase()))) return p
  }
  return null
}

export function resolveChinaCityLocation(rawText?: string): ChinaCityMatch | null {
  const text = (rawText ?? '').trim()
  if (!text || text === '中国' || text === '中国大陆' || text.toLowerCase() === 'china') {
    return null
  }
  const lower = text.toLowerCase()
  const prov = matchChinaProvince(text)

  for (const m of CHINA_MUNICIPALITIES) {
    if (containsAliasToken(text, lower, m.name, m.aliases)) {
      return {
        key: `CN:${m.name}`,
        shortName: m.name,
        fullName: m.name,
        lon: m.lon,
        lat: m.lat,
      }
    }
  }

  let best: ChinaCityEntry | null = null
  let bestScore = 0
  for (const c of CHINA_CITIES) {
    if (c.name === '吉林' && prov?.name === '吉林') {
      if (!text.includes('吉林市') && !text.endsWith('吉林 吉林') && text !== '吉林') {
        continue
      }
    }
    if (!containsAliasToken(text, lower, c.name, c.aliases)) continue
    let score = c.name.length * 10
    if (prov && c.province === prov.name) score += 100
    if (score > bestScore) {
      bestScore = score
      best = c
    }
  }

  if (best) {
    return {
      key: `CN:${best.name}`,
      shortName: best.name,
      fullName: best.province ? `${best.province} ${best.name}` : best.name,
      province: best.province,
      lon: best.lon,
      lat: best.lat,
    }
  }

  if (prov) {
    return {
      key: `CN:${prov.capital}`,
      shortName: prov.capital,
      fullName: text.replace(/^中国\s*/, '').trim() || prov.name,
      province: prov.name,
      lon: prov.lon,
      lat: prov.lat,
    }
  }

  return null
}

export function isCoarseChinaRegionName(name?: string): boolean {
  const clean = (name ?? '').trim()
  return (
    !clean ||
    clean === '中国' ||
    clean === '中国大陆' ||
    clean.toLowerCase() === 'china' ||
    clean === 'CN' ||
    clean === '自动定位' ||
    clean === '未识别'
  )
}

export function isCoarseChinaCoord(lat?: number, lon?: number): boolean {
  const la = lat ?? 0
  const lo = lon ?? 0
  if (Math.abs(la) < 0.001 && Math.abs(lo) < 0.001) return true
  if (Math.abs(la - 35.8) < 0.05 && (Math.abs(lo - 116.4) < 0.05 || Math.abs(lo - 104.19) < 0.05)) {
    return true
  }
  return false
}

const OVERSEAS_CITY_COORDS: Record<string, { code: string; coord: [number, number] }> = {
  'hong kong': { code: 'HK', coord: [114.17, 22.32] },
  香港: { code: 'HK', coord: [114.17, 22.32] },
  macau: { code: 'MO', coord: [113.54, 22.2] },
  macao: { code: 'MO', coord: [113.54, 22.2] },
  澳门: { code: 'MO', coord: [113.54, 22.2] },
  taipei: { code: 'TW', coord: [121.56, 25.03] },
  台北: { code: 'TW', coord: [121.56, 25.03] },
  tokyo: { code: 'JP', coord: [139.69, 35.69] },
  东京: { code: 'JP', coord: [139.69, 35.69] },
  osaka: { code: 'JP', coord: [135.5, 34.69] },
  大阪: { code: 'JP', coord: [135.5, 34.69] },
  seoul: { code: 'KR', coord: [126.98, 37.57] },
  首尔: { code: 'KR', coord: [126.98, 37.57] },
  singapore: { code: 'SG', coord: [103.82, 1.35] },
  新加坡: { code: 'SG', coord: [103.82, 1.35] },
  'los angeles': { code: 'US', coord: [-118.24, 34.05] },
  'san jose': { code: 'US', coord: [-121.89, 37.34] },
  seattle: { code: 'US', coord: [-122.33, 47.61] },
  dallas: { code: 'US', coord: [-96.8, 32.78] },
  'new york': { code: 'US', coord: [-74.01, 40.71] },
  ashburn: { code: 'US', coord: [-77.49, 39.04] },
  chicago: { code: 'US', coord: [-87.63, 41.88] },
  miami: { code: 'US', coord: [-80.19, 25.76] },
  london: { code: 'GB', coord: [-0.13, 51.51] },
  frankfurt: { code: 'DE', coord: [8.68, 50.11] },
  amsterdam: { code: 'NL', coord: [4.9, 52.37] },
  paris: { code: 'FR', coord: [2.35, 48.86] },
  sydney: { code: 'AU', coord: [151.21, -33.87] },
}

export function getCoordForLocation(
  countryCode?: string,
  city?: string,
): [number, number] | null {
  const cc = normalizeCountryCode(countryCode)
  if (city) {
    const trimmed = city.trim()
    if (cc === 'CN' || !cc) {
      const cnHit = resolveChinaCityLocation(trimmed)
      if (cnHit) return [cnHit.lon, cnHit.lat]
    }
    const key = trimmed.toLowerCase()
    const overseas = OVERSEAS_CITY_COORDS[key] ?? OVERSEAS_CITY_COORDS[trimmed]
    if (overseas && (!cc || overseas.code === cc)) {
      return overseas.coord
    }
  }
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

export interface RegionPresetOption {
  key: string
  code: string
  name: string
  lat: number
  lon: number
}

export const REGION_PRESET_OPTIONS: RegionPresetOption[] = [
  { key: 'AUTO', code: '', name: '自动定位（按公网 IP 解析）', lat: 0, lon: 0 },
  { key: 'CN-BJ', code: 'CN', name: '北京', lat: 39.9, lon: 116.41 },
  { key: 'CN-SH', code: 'CN', name: '上海', lat: 31.23, lon: 121.47 },
  { key: 'CN-GZ', code: 'CN', name: '广东 广州', lat: 23.13, lon: 113.26 },
  { key: 'CN-SZ', code: 'CN', name: '广东 深圳', lat: 22.54, lon: 114.06 },
  { key: 'CN-HZ', code: 'CN', name: '浙江 杭州', lat: 30.27, lon: 120.15 },
  { key: 'CN-NJ', code: 'CN', name: '江苏 南京', lat: 32.06, lon: 118.8 },
  { key: 'CN-CD', code: 'CN', name: '四川 成都', lat: 30.67, lon: 104.07 },
  { key: 'CN-CQ', code: 'CN', name: '重庆', lat: 29.56, lon: 106.55 },
  { key: 'CN-WH', code: 'CN', name: '湖北 武汉', lat: 30.59, lon: 114.31 },
  { key: 'CN-XA', code: 'CN', name: '陕西 西安', lat: 34.34, lon: 108.94 },
  { key: 'CN-TJ', code: 'CN', name: '天津', lat: 39.13, lon: 117.2 },
  { key: 'CN-QD', code: 'CN', name: '山东 青岛', lat: 36.07, lon: 120.38 },
  { key: 'CN-ZZ', code: 'CN', name: '河南 郑州', lat: 34.75, lon: 113.62 },
  { key: 'CN-CS', code: 'CN', name: '湖南 长沙', lat: 28.23, lon: 112.94 },
  { key: 'CN-XM', code: 'CN', name: '福建 厦门', lat: 24.48, lon: 118.09 },
  { key: 'CN-SY', code: 'CN', name: '辽宁 沈阳', lat: 41.8, lon: 123.43 },
  { key: 'CN-UR', code: 'CN', name: '新疆 乌鲁木齐', lat: 43.83, lon: 87.62 },
  { key: 'HK', code: 'HK', name: '香港', lat: 22.32, lon: 114.17 },
  { key: 'MO', code: 'MO', name: '澳门', lat: 22.2, lon: 113.54 },
  { key: 'TW', code: 'TW', name: '台湾', lat: 25.03, lon: 121.56 },
  { key: 'JP', code: 'JP', name: '日本 东京', lat: 35.69, lon: 139.69 },
  { key: 'SG', code: 'SG', name: '新加坡', lat: 1.35, lon: 103.82 },
  { key: 'KR', code: 'KR', name: '韩国 首尔', lat: 37.57, lon: 126.98 },
  { key: 'US-LAX', code: 'US', name: '美国 洛杉矶', lat: 34.05, lon: -118.24 },
  { key: 'US-SJC', code: 'US', name: '美国 圣何塞', lat: 37.34, lon: -121.89 },
  { key: 'DE', code: 'DE', name: '德国 法兰克福', lat: 50.11, lon: 8.68 },
  { key: 'GB', code: 'GB', name: '英国 伦敦', lat: 51.51, lon: -0.13 },
  { key: 'NL', code: 'NL', name: '荷兰 阿姆斯特丹', lat: 52.37, lon: 4.9 },
  { key: 'AU', code: 'AU', name: '澳大利亚 悉尼', lat: -33.87, lon: 151.21 },
]

export function findRegionPresetKey(
  code?: string,
  name?: string,
  lat?: number,
  lon?: number,
): string {
  const cc = normalizeCountryCode(code)
  const cleanName = (name ?? '').trim()
  if ((!cc && !cleanName) || ((lat ?? 0) === 0 && (lon ?? 0) === 0 && !cleanName)) {
    return 'AUTO'
  }
  if (cc === 'CN' && cleanName) {
    const cnHit = resolveChinaCityLocation(cleanName)
    if (cnHit) {
      const byCity = REGION_PRESET_OPTIONS.find(
        (r) => r.code === 'CN' && r.name.includes(cnHit.shortName),
      )
      if (byCity) return byCity.key
    }
  }
  if (lat !== undefined && lon !== undefined && (Math.abs(lat) > 0.001 || Math.abs(lon) > 0.001)) {
    const near = REGION_PRESET_OPTIONS.find(
      (r) =>
        r.key !== 'AUTO' &&
        (!cc || r.code === cc) &&
        Math.abs(r.lat - lat) < 0.2 &&
        Math.abs(r.lon - lon) < 0.2,
    )
    if (near) return near.key
  }
  const byCode = REGION_PRESET_OPTIONS.find((r) => r.key !== 'AUTO' && r.code === cc)
  return byCode?.key ?? 'AUTO'
}
