package network

import (
	"fmt"
	"math"
	"strings"

	"owncore.ping/internal/model"
)

// GeoResolver abstracts offline GeoIP/ASN lookup and carrier tagging for route enrichment.
type GeoResolver interface {
	LookupIP(ip string) model.GeoInfo
	IdentifyCarrier(ip string, asn uint, org string) string
}

// ExtractCountryPath filters timeout, private, and empty-country hops and collapses consecutive identical country codes.
func ExtractCountryPath(hops []model.RouteHop) []string {
	path := make([]string, 0, len(hops))
	for _, h := range hops {
		if h.Timeout || h.IsPrivate || h.IP == "" {
			continue
		}
		code := normalizeCountryCode(h.CountryCode)
		if code == "" || code == "ZZ" || code == "XX" || code == "PRIVATE" {
			continue
		}
		if len(path) == 0 || path[len(path)-1] != code {
			path = append(path, code)
		}
	}
	return path
}

// ExtractCarriers collects unique carrier tags in hop order (plus optional extra fallback tags)
// and chooses PrimaryCarrier prioritizing premium backbones (CN2 GIA / 9929 / CMIN2) over generic ones.
func ExtractCarriers(hops []model.RouteHop, extraTags ...string) (tags []string, primary string) {
	seen := make(map[string]struct{})
	addTag := func(raw string) {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			return
		}
		key := strings.ToUpper(tag)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		tags = append(tags, tag)
	}

	for _, h := range hops {
		if h.Timeout || h.IsPrivate {
			continue
		}
		addTag(h.CarrierTag)
	}
	for _, extra := range extraTags {
		addTag(extra)
	}

	bestPri := -1
	for _, tag := range tags {
		pri := carrierPriority(tag)
		if pri > bestPri {
			bestPri = pri
			primary = tag
		}
	}
	return tags, primary
}

// PathSignature builds a canonical signature from the deduplicated country path and primary carrier
// for route-drift alerting and change tracking.
func PathSignature(countryPath []string, primaryCarrier string) string {
	norm := make([]string, 0, len(countryPath))
	for _, raw := range countryPath {
		c := normalizeCountryCode(raw)
		if c == "" {
			continue
		}
		if len(norm) == 0 || norm[len(norm)-1] != c {
			norm = append(norm, c)
		}
	}
	pathStr := strings.Join(norm, "->")
	carrier := strings.TrimSpace(primaryCarrier)
	switch {
	case pathStr != "" && carrier != "":
		return pathStr + "|" + carrier
	case pathStr != "":
		return pathStr
	case carrier != "":
		return carrier
	default:
		return ""
	}
}

// EnrichTraceroute applies GeoIP/ASN/carrier enrichment across snap's target IP and hops,
// and recomputes CountryPath, CarrierTags, PrimaryCarrier, IsDetour, DetourReason, and PathSignature.
func EnrichTraceroute(snap *model.TracerouteSnapshot, originCountry string, resolver GeoResolver) {
	if snap == nil {
		return
	}

	var entryCarrier string
	if resolver != nil && strings.TrimSpace(snap.ResolvedIP) != "" {
		info := resolver.LookupIP(snap.ResolvedIP)
		if info.IsPrivate {
			snap.EntryCity = ""
		} else {
			if snap.EntryCountryName == "内网/保留" {
				snap.EntryCountryName = ""
			}
			if info.City != "" {
				snap.EntryCity = info.City
			}
		}
		if info.CountryCode != "" {
			snap.EntryCountry = normalizeCountryCode(info.CountryCode)
		}
		if info.CountryName != "" {
			snap.EntryCountryName = info.CountryName
		}
		if info.ASN != 0 {
			snap.EntryASN = info.ASN
		}
		if info.Org != "" {
			snap.EntryOrg = info.Org
		}
		entryCarrier = strings.TrimSpace(info.CarrierTag)
		if entryCarrier == "" && !info.IsPrivate {
			entryCarrier = strings.TrimSpace(resolver.IdentifyCarrier(snap.ResolvedIP, snap.EntryASN, snap.EntryOrg))
		}
	}

	for i := range snap.Hops {
		h := &snap.Hops[i]
		if h.Timeout || h.IP == "" {
			continue
		}
		h.IsPrivate = isPrivateIP(h.IP)
		if resolver != nil {
			info := resolver.LookupIP(h.IP)
			if info.IsPrivate {
				h.IsPrivate = true
				h.City = ""
				continue
			}
			if info.CountryCode != "" {
				h.CountryCode = normalizeCountryCode(info.CountryCode)
			}
			if info.CountryName != "" {
				h.CountryName = info.CountryName
			}
			if info.City != "" {
				h.City = info.City
			}
			if info.ASN != 0 {
				h.ASN = info.ASN
			}
			if info.Org != "" {
				h.Org = info.Org
			}
			carrier := strings.TrimSpace(info.CarrierTag)
			if carrier == "" {
				carrier = strings.TrimSpace(resolver.IdentifyCarrier(h.IP, h.ASN, h.Org))
			}
			h.CarrierTag = carrier
		}
	}

	snap.HopCount = len(snap.Hops)
	path := ExtractCountryPath(snap.Hops)
	if snap.EntryCountry != "" {
		if len(path) == 0 || path[len(path)-1] != snap.EntryCountry {
			path = append(path, snap.EntryCountry)
		}
	}
	snap.CountryPath = path
	snap.CarrierTags, snap.PrimaryCarrier = ExtractCarriers(snap.Hops, entryCarrier)
	snap.IsDetour, snap.DetourReason = DetectDetour(originCountry, snap.CountryPath, snap.EntryCountry)
	snap.PathSignature = PathSignature(snap.CountryPath, snap.PrimaryCarrier)
}

// ComputeStabilityScore computes a 0..100 stability score and grade label,
// delegating to the canonical model formula.
func ComputeStabilityScore(uptimePct, avgMs, jitterMs, lossPct float64, routeChanges, detourCount int) (float64, string) {
	return model.ScoreStability(uptimePct, avgMs, jitterMs, lossPct, routeChanges, detourCount)
}

// ComputeSampleScore computes a 0..100 quality score and grade for a single probe sample + optional route metadata.
func ComputeSampleScore(sample model.ProbeSample, primaryCarrier string, carrierTags []string, isDetour bool) (float64, string) {
	if !sample.Reachable {
		return 0, model.GradePoor
	}

	latMs := sample.EffectiveMs
	if latMs <= 0 {
		switch {
		case sample.TCPAvgMs > 0:
			latMs = sample.TCPAvgMs
		case sample.ICMPAvgMs > 0:
			latMs = sample.ICMPAvgMs
		case sample.HTTPMs > 0:
			latMs = sample.HTTPMs
		default:
			latMs = 500
		}
	}

	// 1. Latency score: 0..55
	latScore := piecewiseScore(latMs, [][2]float64{
		{20, 55},
		{60, 48},
		{120, 38},
		{200, 24},
		{350, 10},
		{600, 2},
		{900, 0},
	})

	// 2. Loss score: 0..22
	lossFactor := math.Max(0, 1.0-sample.EffectiveLossPct/30.0)
	lossScore := 22.0 * lossFactor

	// 3. Jitter score: 0..13
	jitterScore := piecewiseScore(sample.EffectiveJitterMs, [][2]float64{
		{3, 13},
		{15, 9},
		{40, 4},
		{100, 0},
	})

	// 4. Carrier quality bonus: 0..10
	carrierBonus := carrierScoreBonus(primaryCarrier, carrierTags)

	score := latScore + lossScore + jitterScore + carrierBonus
	if isDetour {
		score -= 18.0
	}
	if sample.DNSMs > 500 {
		score -= math.Min(2.0, (sample.DNSMs-500)/500.0)
	}

	score = round2(math.Max(0, math.Min(100, score)))
	return score, model.GradeForScore(score)
}

type geoRegion string

const (
	regionUnknown      geoRegion = ""
	regionEastAsia     geoRegion = "east_asia"
	regionSEAsia       geoRegion = "se_asia"
	regionSouthAsia    geoRegion = "south_asia"
	regionNorthAmerica geoRegion = "north_america"
	regionSouthAmerica geoRegion = "south_america"
	regionEurope       geoRegion = "europe"
	regionOceania      geoRegion = "oceania"
	regionMiddleEast   geoRegion = "middle_east"
)

func countryRegion(code string) geoRegion {
	switch normalizeCountryCode(code) {
	case "CN", "HK", "MO", "TW", "JP", "KR":
		return regionEastAsia
	case "SG", "MY", "TH", "VN", "PH", "ID", "KH", "LA", "MM", "BN":
		return regionSEAsia
	case "IN", "PK", "BD", "LK", "NP":
		return regionSouthAsia
	case "US", "CA", "MX":
		return regionNorthAmerica
	case "BR", "AR", "CL", "CO", "PE":
		return regionSouthAmerica
	case "GB", "DE", "FR", "NL", "IT", "ES", "CH", "SE", "NO", "FI", "DK",
		"PL", "CZ", "AT", "BE", "IE", "PT", "RO", "BG", "UA", "GR", "HU",
		"TR", "LU", "IS", "SK", "SI", "HR", "LT", "LV", "EE", "RS", "MD":
		return regionEurope
	case "AU", "NZ":
		return regionOceania
	case "AE", "IL", "SA", "QA", "BH", "KW", "OM":
		return regionMiddleEast
	default:
		return regionUnknown
	}
}

func isAsianRegion(r geoRegion) bool {
	return r == regionEastAsia || r == regionSEAsia || r == regionSouthAsia
}

func macroContinent(r geoRegion) string {
	switch r {
	case regionEastAsia, regionSEAsia, regionSouthAsia:
		return "ASIA"
	case regionNorthAmerica, regionSouthAmerica:
		return "AMERICA"
	case regionEurope:
		return "EUROPE"
	case regionOceania:
		return "OCEANIA"
	case regionMiddleEast:
		return "ME"
	default:
		return ""
	}
}

func normalizeCountryCode(code string) string {
	c := strings.ToUpper(strings.TrimSpace(code))
	if c == "UK" {
		return "GB"
	}
	return c
}

// DetectDetour performs origin-aware detour analysis across originCountry -> countryPath -> targetCountry,
// identifying inefficient trans-oceanic detours and country/continent backtracking from any probe vantage point.
func DetectDetour(originCountry string, countryPath []string, targetCountry string) (bool, string) {
	normalized := make([]string, 0, len(countryPath)+2)

	if orig := normalizeCountryCode(originCountry); orig != "" {
		normalized = append(normalized, orig)
	}
	for _, raw := range countryPath {
		c := normalizeCountryCode(raw)
		if c == "" {
			continue
		}
		if len(normalized) == 0 || normalized[len(normalized)-1] != c {
			normalized = append(normalized, c)
		}
	}

	target := normalizeCountryCode(targetCountry)
	if target != "" && (len(normalized) == 0 || normalized[len(normalized)-1] != target) {
		normalized = append(normalized, target)
	}
	if len(normalized) < 3 {
		return false, ""
	}

	origin := normalized[0]
	dest := normalized[len(normalized)-1]
	originReg := countryRegion(origin)
	destReg := countryRegion(dest)
	intermediates := normalized[1 : len(normalized)-1]
	pathDisplay := strings.Join(normalized, " -> ")

	// 1. Intra-Asia path detouring via Americas, Europe, or Oceania.
	if isAsianRegion(originReg) && isAsianRegion(destReg) {
		for _, mid := range intermediates {
			switch countryRegion(mid) {
			case regionNorthAmerica, regionSouthAmerica:
				return true, fmt.Sprintf("绕美访问亚洲节点 (%s)", pathDisplay)
			case regionEurope:
				return true, fmt.Sprintf("绕欧访问亚洲节点 (%s)", pathDisplay)
			case regionOceania:
				return true, fmt.Sprintf("绕大洋洲访问亚洲节点 (%s)", pathDisplay)
			}
		}
	}

	// 2. Intra-Europe path detouring via Americas, Asia, or Oceania.
	if originReg == regionEurope && destReg == regionEurope {
		for _, mid := range intermediates {
			switch countryRegion(mid) {
			case regionNorthAmerica, regionSouthAmerica:
				return true, fmt.Sprintf("经美洲绕路访问欧洲节点 (%s)", pathDisplay)
			case regionEastAsia, regionSEAsia, regionSouthAsia:
				return true, fmt.Sprintf("经亚洲绕路访问欧洲节点 (%s)", pathDisplay)
			case regionOceania:
				return true, fmt.Sprintf("经大洋洲绕路访问欧洲节点 (%s)", pathDisplay)
			}
		}
	}

	// 3. Intra-North-America path detouring via Europe, Asia, or Oceania.
	if originReg == regionNorthAmerica && destReg == regionNorthAmerica {
		for _, mid := range intermediates {
			switch countryRegion(mid) {
			case regionEurope:
				return true, fmt.Sprintf("经欧洲绕路访问北美节点 (%s)", pathDisplay)
			case regionEastAsia, regionSEAsia, regionSouthAsia:
				return true, fmt.Sprintf("经亚洲绕路访问北美节点 (%s)", pathDisplay)
			case regionOceania:
				return true, fmt.Sprintf("经大洋洲绕路访问北美节点 (%s)", pathDisplay)
			}
		}
	}

	// 4. Asia <-> Europe detouring via Americas or Oceania.
	if (isAsianRegion(originReg) && destReg == regionEurope) || (originReg == regionEurope && isAsianRegion(destReg)) {
		for _, mid := range intermediates {
			switch countryRegion(mid) {
			case regionNorthAmerica, regionSouthAmerica:
				return true, fmt.Sprintf("经美洲绕路跨欧亚访问 (%s)", pathDisplay)
			case regionOceania:
				return true, fmt.Sprintf("经大洋洲绕路跨欧亚访问 (%s)", pathDisplay)
			}
		}
	}

	// 5. Asia <-> North America detouring via Europe.
	if (isAsianRegion(originReg) && destReg == regionNorthAmerica) || (originReg == regionNorthAmerica && isAsianRegion(destReg)) {
		for _, mid := range intermediates {
			if countryRegion(mid) == regionEurope {
				return true, fmt.Sprintf("经欧洲绕路跨太平洋访问 (%s)", pathDisplay)
			}
		}
	}

	// 6. Europe <-> North America detouring via Asia or Oceania.
	if (originReg == regionEurope && destReg == regionNorthAmerica) || (originReg == regionNorthAmerica && destReg == regionEurope) {
		for _, mid := range intermediates {
			switch countryRegion(mid) {
			case regionEastAsia, regionSEAsia, regionSouthAsia:
				return true, fmt.Sprintf("经亚洲绕路跨大西洋访问 (%s)", pathDisplay)
			case regionOceania:
				return true, fmt.Sprintf("经大洋洲绕路跨大西洋访问 (%s)", pathDisplay)
			}
		}
	}

	// 7. Country backtracking (leaving a country and returning to it, e.g. JP -> US -> JP).
	seenCountry := make(map[string]int, len(normalized))
	for i, c := range normalized {
		if prevIdx, ok := seenCountry[c]; ok && i-prevIdx >= 2 {
			return true, fmt.Sprintf("路由折返绕路 (%s)", pathDisplay)
		}
		seenCountry[c] = i
	}

	// 8. Trans-oceanic continent backtracking or >=3 major continents crossed.
	if len(normalized) > 3 {
		continents := make([]string, 0, len(normalized))
		seenContinent := make(map[string]int)
		for _, c := range normalized {
			cont := macroContinent(countryRegion(c))
			if cont == "" {
				continue
			}
			if len(continents) == 0 || continents[len(continents)-1] != cont {
				if _, already := seenContinent[cont]; already {
					return true, fmt.Sprintf("跨洲折返绕路 (%s)", pathDisplay)
				}
				seenContinent[cont] = len(continents)
				continents = append(continents, cont)
			}
		}
		if len(seenContinent) >= 3 {
			_, hasAsia := seenContinent["ASIA"]
			_, hasAmerica := seenContinent["AMERICA"]
			_, hasEurope := seenContinent["EUROPE"]
			if hasAsia && hasAmerica && hasEurope {
				return true, fmt.Sprintf("跨多洲绕路 (%s)", pathDisplay)
			}
		}
	}

	return false, ""
}

func carrierPriority(tag string) int {
	u := strings.ToUpper(strings.TrimSpace(tag))
	if u == "" {
		return 0
	}
	switch {
	case strings.Contains(u, "IPLC") || strings.Contains(u, "IEPL"):
		return 105
	case strings.Contains(u, "CN2 GIA") || strings.Contains(u, "CN2-GIA") || strings.Contains(u, "GIA"):
		return 100
	case strings.Contains(u, "9929") || strings.Contains(u, "CUII") || strings.Contains(u, "A网"):
		return 95
	case strings.Contains(u, "CMIN2") || strings.Contains(u, "58807"):
		return 95
	case strings.Contains(u, "CN2 GT") || strings.Contains(u, "CN2-GT"):
		return 85
	case strings.Contains(u, "CN2") || strings.Contains(u, "4809"):
		return 90
	case strings.Contains(u, "CTG"):
		return 80
	case strings.Contains(u, "CMI") && !strings.Contains(u, "CMIN2"):
		return 75
	case strings.Contains(u, "IIJ") || strings.Contains(u, "SOFTBANK") || strings.Contains(u, "PCCW") ||
		strings.Contains(u, "HKT") || strings.Contains(u, "HGC") || strings.Contains(u, "NTT") ||
		strings.Contains(u, "SINGTEL") || strings.Contains(u, "CLOUDFLARE") ||
		strings.Contains(u, "KT") || strings.Contains(u, "SKT") || strings.Contains(u, "LG"):
		return 60
	case strings.Contains(u, "ARELION") || strings.Contains(u, "TELIA") || strings.Contains(u, "LUMEN") ||
		strings.Contains(u, "LEVEL3") || strings.Contains(u, "GTT") || strings.Contains(u, "ZAYO") ||
		strings.Contains(u, "AWS") || strings.Contains(u, "GCP") || strings.Contains(u, "GOOGLE"):
		return 50
	case strings.Contains(u, "163") || strings.Contains(u, "169") || strings.Contains(u, "CMNET") ||
		strings.Contains(u, "CHINANET") || strings.Contains(u, "4134") || strings.Contains(u, "4837") || strings.Contains(u, "9808"):
		return 35
	case strings.Contains(u, "COGENT") || strings.Contains(u, "HE") || strings.Contains(u, "HURRICANE"):
		return 30
	default:
		return 20
	}
}

func carrierScoreBonus(primary string, tags []string) float64 {
	best := carrierBonusForTag(primary)
	for _, t := range tags {
		if b := carrierBonusForTag(t); b > best {
			best = b
		}
	}
	return best
}

func carrierBonusForTag(tag string) float64 {
	pri := carrierPriority(tag)
	switch {
	case pri >= 100:
		return 10.0
	case pri >= 95:
		return 9.0
	case pri >= 90:
		return 8.0
	case pri >= 85:
		return 6.5
	case pri >= 75:
		return 5.0
	case pri >= 60:
		return 3.5
	case pri >= 50:
		return 2.0
	case pri >= 35:
		return 1.0
	default:
		return 0.0
	}
}

func piecewiseScore(val float64, pts [][2]float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	if val <= pts[0][0] {
		return pts[0][1]
	}
	for i := 1; i < len(pts); i++ {
		x0, y0 := pts[i-1][0], pts[i-1][1]
		x1, y1 := pts[i][0], pts[i][1]
		if val <= x1 {
			t := (val - x0) / (x1 - x0)
			return y0 + t*(y1-y0)
		}
	}
	return pts[len(pts)-1][1]
}
