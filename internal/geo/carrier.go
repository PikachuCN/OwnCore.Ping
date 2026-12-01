package geo

import (
	"net/netip"
	"strings"
)

// asnCarrierMap maps well-known Chinese and international backbone ASNs to concise carrier labels.
var asnCarrierMap = map[uint]string{
	// China Telecom
	4809:  "CN2 GIA/GT",
	23764: "电信 CTGNet",
	4134:  "电信 163",
	4812:  "电信 163",
	4811:  "电信 163",
	4816:  "电信 163",

	// China Unicom
	9929:  "联通 9929",
	10099: "联通 9929",
	4837:  "联通 169",
	17621: "联通 169",
	17622: "联通 169",
	17623: "联通 169",

	// China Mobile
	58807: "移动 CMIN2",
	58453: "CMI",
	9808:  "移动 CMNET",
	56040: "移动 CMNET",
	56041: "移动 CMNET",
	56042: "移动 CMNET",
	56044: "移动 CMNET",
	56046: "移动 CMNET",
	56047: "移动 CMNET",
	56048: "移动 CMNET",

	// China Education & Research Network
	4538: "教育网 CERNET",

	// Hong Kong / Taiwan / Singapore / Korea / Japan Backbones
	3491:  "PCCW",
	4760:  "HKT",
	9304:  "HGC",
	9269:  "HKBN",
	4515:  "HKBN",
	3462:  "HiNet",
	7473:  "Singtel",
	2914:  "NTT",
	2497:  "IIJ",
	17676: "SoftBank",
	4725:  "SoftBank",
	2516:  "KDDI",
	4766:  "KT",
	9644:  "SKT",
	9318:  "SKT",
	3786:  "LG",
	17858: "LG",

	// Tier-1 Global Transit & Major Cloud/CDN Networks
	174:    "Cogent",
	6939:   "HE",
	1299:   "Arelion",
	3356:   "Lumen",
	3257:   "GTT",
	6453:   "TATA",
	6762:   "Sparkle",
	5511:   "Orange",
	3320:   "DTAG",
	701:    "Verizon",
	7018:   "AT&T",
	7922:   "Comcast",
	13335:  "Cloudflare",
	15169:  "Google",
	396982: "GCP",
	16509:  "AWS",
	14618:  "AWS",
	8075:   "Microsoft",
	31898:  "Oracle",
	45102:  "Alibaba Cloud",
	132203: "Tencent Cloud",
	45090:  "Tencent Cloud",
	136907: "Huawei Cloud",
	24940:  "Hetzner",
	16276:  "OVH",
	14061:  "DigitalOcean",
	20473:  "Vultr",
	63949:  "Akamai/Linode",
	9009:   "M247",
}

type prefixCarrierRule struct {
	prefix netip.Prefix
	tag    string
}

var prefixCarrierRules = []prefixCarrierRule{
	{netip.MustParsePrefix("59.43.0.0/16"), "CN2 GIA/GT"},
	{netip.MustParsePrefix("218.105.0.0/16"), "联通 9929"},
	{netip.MustParsePrefix("210.51.0.0/16"), "联通 9929"},
	{netip.MustParsePrefix("202.97.0.0/16"), "电信 163"},
	{netip.MustParsePrefix("219.158.0.0/16"), "联通 169"},
	{netip.MustParsePrefix("223.120.0.0/16"), "CMI"},
	{netip.MustParsePrefix("221.183.0.0/16"), "移动 CMNET"},
}

type orgCarrierKeyword struct {
	keyword string
	tag     string
}

// Ordered from most specific to most general.
var orgCarrierKeywords = []orgCarrierKeyword{
	{"cn2", "CN2 GIA/GT"},
	{"next carrying", "CN2 GIA/GT"},
	{"ctgnet", "电信 CTGNet"},
	{"china telecom global", "电信 CTGNet"},
	{"9929", "联通 9929"},
	{"china unicom industrial", "联通 9929"},
	{"cuii", "联通 9929"},
	{"cmin2", "移动 CMIN2"},
	{"china mobile international", "CMI"},
	{"中国移动国际", "CMI"},
	{"移动国际", "CMI"},
	{"chinanet", "电信 163"},
	{"china telecom", "电信 163"},
	{"china169", "联通 169"},
	{"china unicom", "联通 169"},
	{"china mobile", "移动 CMNET"},
	{"cmnet", "移动 CMNET"},
	{"cernet", "教育网 CERNET"},
	{"教育网", "教育网 CERNET"},
	{"广电", "中国广电"},
	{"ntt", "NTT"},
	{"internet initiative japan", "IIJ"},
	{"softbank", "SoftBank"},
	{"kddi", "KDDI"},
	{"cogent", "Cogent"},
	{"hurricane electric", "HE"},
	{"arelion", "Arelion"},
	{"telia", "Arelion"},
	{"lumen", "Lumen"},
	{"level 3", "Lumen"},
	{"cloudflare", "Cloudflare"},
	{"pccw", "PCCW"},
	{"电讯盈科", "PCCW"},
	{"hkt ", "HKT"},
	{"hong kong telecommunications", "HKT"},
	{"hgc ", "HGC"},
	{"hutchison global", "HGC"},
	{"korea telecom", "KT"},
	{"sk broadband", "SKT"},
	{"sk telecom", "SKT"},
	{"lg dacom", "LG"},
	{"lg uplus", "LG"},
	{"chunghwa telecom", "HiNet"},
	{"中华电信", "HiNet"},
	{"singtel", "Singtel"},
	{"google cloud", "GCP"},
	{"google", "Google"},
	{"谷歌", "Google"},
	{"amazon", "AWS"},
	{"aws", "AWS"},
	{"microsoft", "Microsoft"},
	{"alibaba", "Alibaba Cloud"},
	{"阿里云", "Alibaba Cloud"},
	{"阿里巴巴", "Alibaba Cloud"},
	{"tencent", "Tencent Cloud"},
	{"腾讯云", "Tencent Cloud"},
	{"huawei cloud", "Huawei Cloud"},
	{"华为云", "Huawei Cloud"},
	{"hetzner", "Hetzner"},
	{"ovh", "OVH"},
	{"vultr", "Vultr"},
	{"choopa", "Vultr"},
	{"digitalocean", "DigitalOcean"},
	{"linode", "Akamai/Linode"},
	// Generic Chinese ISP keywords (placed after CN2/CTG/9929/CMIN2/CMI/HiNet/Cloud rules).
	{"电信", "电信 163"},
	{"联通", "联通 169"},
	{"移动", "移动 CMNET"},
}

// IdentifyCarrier detects Chinese and major international backbone carrier tags
// from an IP address, ASN, and organization name.
func IdentifyCarrier(ip string, asn uint, org string) string {
	ipStr := cleanIPString(ip)
	var addr netip.Addr
	if ipStr != "" {
		if parsed, err := netip.ParseAddr(ipStr); err == nil {
			addr = parsed.Unmap()
			if isPrivateOrReserved(addr) {
				return ""
			}
			// 59.43.0.0/16 is definitively China Telecom CN2 regardless of ASN mapping.
			if prefixCarrierRules[0].prefix.Contains(addr) {
				return prefixCarrierRules[0].tag
			}
		}
	}

	if asn > 0 {
		if tag, ok := asnCarrierMap[asn]; ok {
			return tag
		}
	}

	if addr.IsValid() {
		for _, rule := range prefixCarrierRules[1:] {
			if rule.prefix.Contains(addr) {
				return rule.tag
			}
		}
	}

	if org != "" {
		lower := strings.ToLower(strings.TrimSpace(org))
		for _, kw := range orgCarrierKeywords {
			if strings.Contains(lower, kw.keyword) {
				return kw.tag
			}
		}
	}

	return ""
}

// countryNameZHMap maps ISO 3166-1 alpha-2 country/region codes (plus common alias UK) to Chinese names.
var countryNameZHMap = map[string]string{
	"CN": "中国",
	"HK": "香港",
	"TW": "台湾",
	"MO": "澳门",
	"JP": "日本",
	"SG": "新加坡",
	"US": "美国",
	"GB": "英国",
	"UK": "英国",
	"DE": "德国",
	"KR": "韩国",
	"FR": "法国",
	"NL": "荷兰",
	"CA": "加拿大",
	"AU": "澳大利亚",
	"RU": "俄罗斯",
	"IN": "印度",
	"BR": "巴西",
	"AR": "阿根廷",
	"TR": "土耳其",
	"VN": "越南",
	"TH": "泰国",
	"MY": "马来西亚",
	"PH": "菲律宾",
	"ID": "印度尼西亚",
	"CH": "瑞士",
	"SE": "瑞典",
	"NO": "挪威",
	"FI": "芬兰",
	"DK": "丹麦",
	"IT": "意大利",
	"ES": "西班牙",
	"PT": "葡萄牙",
	"PL": "波兰",
	"IE": "爱尔兰",
	"AT": "奥地利",
	"BE": "比利时",
	"CZ": "捷克",
	"HU": "匈牙利",
	"RO": "罗马尼亚",
	"BG": "保加利亚",
	"GR": "希腊",
	"UA": "乌克兰",
	"IL": "以色列",
	"AE": "阿联酋",
	"SA": "沙特阿拉伯",
	"ZA": "南非",
	"NG": "尼日利亚",
	"EG": "埃及",
	"MX": "墨西哥",
	"CL": "智利",
	"CO": "哥伦比亚",
	"PE": "秘鲁",
	"NZ": "新西兰",
	"LU": "卢森堡",
	"IS": "冰岛",
	"EE": "爱沙尼亚",
	"LV": "拉脱维亚",
	"LT": "立陶宛",
	"SK": "斯洛伐克",
	"SI": "斯洛文尼亚",
	"HR": "克罗地亚",
	"RS": "塞尔维亚",
	"MD": "摩尔多瓦",
	"BY": "白俄罗斯",
	"KZ": "哈萨克斯坦",
	"UZ": "乌兹别克斯坦",
	"KH": "柬埔寨",
	"LA": "老挝",
	"MM": "缅甸",
	"BD": "孟加拉国",
	"PK": "巴基斯坦",
	"LK": "斯里兰卡",
	"NP": "尼泊尔",
	"MN": "蒙古",
	"CY": "塞浦路斯",
	"MT": "马耳他",
	"AL": "阿尔巴尼亚",
	"MK": "北马其顿",
	"BA": "波黑",
	"GE": "格鲁吉亚",
	"AM": "亚美尼亚",
	"AZ": "阿塞拜疆",
	"QA": "卡塔尔",
	"KW": "科威特",
	"BH": "巴林",
	"OM": "阿曼",
	"JO": "约旦",
	"IQ": "伊拉克",
	"IR": "伊朗",
	"KE": "肯尼亚",
	"MA": "摩洛哥",
	"TN": "突尼斯",
	"PA": "巴拿马",
	"CR": "哥斯达黎加",
	"EC": "厄瓜多尔",
	"UY": "乌拉圭",
	"VE": "委内瑞拉",
	"PR": "波多黎各",
	"GU": "关岛",
	"KP": "朝鲜",
	"AQ": "南极洲",
}

// CountryNameZH returns the Chinese display name for a 2-letter ISO country code.
func CountryNameZH(code string) string {
	norm := strings.ToUpper(strings.TrimSpace(code))
	if norm == "" {
		return ""
	}
	if name, ok := countryNameZHMap[norm]; ok {
		return name
	}
	return norm
}
