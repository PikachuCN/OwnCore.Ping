package network

import (
	"fmt"
	"math"
	"net/netip"
	"strings"

	"owncore.ping/internal/model"
)

const (
	// localHopRTTThresholdMs defines the conservative RTT threshold for identifying
	// local access/VPC underlay hops near the probe origin.
	localHopRTTThresholdMs = 25.0
	// localOriginReappearRTTThresholdMs allows slightly higher RTT for the first
	// local ISP egress hop right after a cloud VPC private cluster.
	localOriginReappearRTTThresholdMs = 30.0
	// HopCountryNameSquatted labels intermediate hops inside unrouted/squatted
	// public IP blocks repurposed as cloud or ISP underlay networks.
	HopCountryNameSquatted = "内网/私用"
	// HopCountryNameUnlocated labels intermediate public hops whose GeoIP country
	// violates inter-region fiber speed-of-light RTT bounds (e.g. Anycast or
	// mis-geolocated global backbone blocks).
	HopCountryNameUnlocated = "未定位"
)

// squattedUnderlayPrefixes lists historically allocated military/unrouted IPv4 /8
// blocks that do not carry commercial public Internet transit, yet are widely
// squatted by cloud providers (e.g. Alibaba Cloud 11.0.0.0/8 & 30.0.0.0/8) and
// private overlays (e.g. 25.0.0.0/8) as internal underlay infrastructure.
var squattedUnderlayPrefixes = []netip.Prefix{
	netip.MustParsePrefix("6.0.0.0/8"),
	netip.MustParsePrefix("7.0.0.0/8"),
	netip.MustParsePrefix("11.0.0.0/8"),
	netip.MustParsePrefix("21.0.0.0/8"),
	netip.MustParsePrefix("22.0.0.0/8"),
	netip.MustParsePrefix("25.0.0.0/8"),
	netip.MustParsePrefix("26.0.0.0/8"),
	netip.MustParsePrefix("28.0.0.0/8"),
	netip.MustParsePrefix("29.0.0.0/8"),
	netip.MustParsePrefix("30.0.0.0/8"),
	netip.MustParsePrefix("33.0.0.0/8"),
	netip.MustParsePrefix("55.0.0.0/8"),
	netip.MustParsePrefix("214.0.0.0/8"),
	netip.MustParsePrefix("215.0.0.0/8"),
}

func isSquattedUnderlayAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.WithZone("").Unmap()
	if !addr.Is4() {
		return false
	}
	for _, p := range squattedUnderlayPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func isSquattedUnderlayASN(asn uint) bool {
	switch asn {
	case 668, 721, 749: // US DoD non-commercial military ASNs
		return true
	default:
		return false
	}
}

// IsSquattedUnderlayHop reports whether an intermediate traceroute hop belongs to a
// non-commercial military/unrouted IP block or ASN commonly squatted for cloud/ISP
// internal underlay routing (such as Alibaba Cloud's 11.0.0.0/8 -> AS749), unless the
// probe destination itself lies inside that address space.
func IsSquattedUnderlayHop(hopIP string, hopASN uint, resolvedTargetIP string) bool {
	hopAddr, err := parseIPAddr(hopIP)
	if err != nil {
		return isSquattedUnderlayASN(hopASN)
	}
	if targetAddr, tErr := parseIPAddr(resolvedTargetIP); tErr == nil {
		if hopAddr == targetAddr || isSquattedUnderlayAddr(targetAddr) {
			return false
		}
	}
	return isSquattedUnderlayAddr(hopAddr) || isSquattedUnderlayASN(hopASN)
}

func markPrivateUnderlayHop(h *model.RouteHop, countryName string) {
	h.IsPrivate = true
	h.CountryCode = ""
	h.CountryName = countryName
	h.City = ""
	h.ASN = 0
	h.Org = ""
	h.CarrierTag = ""
}

// computeHopRTTBounds returns, for each hop index i, the minimum positive RTT
// observed at hop i or any downstream hop j >= i. Because packets must traverse
// hop i to reach hop j, a single rate-limited hop cannot mask the true low
// propagation latency revealed by subsequent hops.
func computeHopRTTBounds(hops []model.RouteHop) []float64 {
	bounds := make([]float64, len(hops))
	minSuffix := 0.0
	for i := len(hops) - 1; i >= 0; i-- {
		if !hops[i].Timeout && hops[i].RTTMs > 0 {
			if minSuffix == 0 || hops[i].RTTMs < minSuffix {
				minSuffix = hops[i].RTTMs
			}
		}
		bounds[i] = minSuffix
	}
	return bounds
}

func sameIPString(a, b string) bool {
	addrA, errA := parseIPAddr(a)
	if errA != nil {
		return false
	}
	addrB, errB := parseIPAddr(b)
	if errB != nil {
		return false
	}
	return addrA == addrB
}

// minPhysicalInterRegionRTTMs returns a conservative fiber speed-of-light RTT lower
// bound (in ms) between two countries in different macro regions. Values are kept
// well below the shortest real commercial cable RTT so legitimate detours are never
// dropped, while impossible low-RTT Anycast/GeoIP/squatted-IP hops are filtered out.
func minPhysicalInterRegionRTTMs(originCountry, hopCountry string) float64 {
	r1 := countryRegion(originCountry)
	r2 := countryRegion(hopCountry)
	if r1 == regionUnknown || r2 == regionUnknown || r1 == r2 {
		return 0
	}
	if r1 > r2 {
		r1, r2 = r2, r1
	}

	// Ordered lexicographically by geoRegion string value:
	// east_asia < europe < middle_east < north_america < oceania < se_asia < south_america < south_asia
	switch {
	case r1 == regionEastAsia && r2 == regionNorthAmerica:
		return 55
	case r1 == regionNorthAmerica && r2 == regionSEAsia:
		return 75
	case r1 == regionNorthAmerica && r2 == regionSouthAsia:
		return 95
	case (r1 == regionEastAsia || r1 == regionSEAsia || r1 == regionSouthAsia) && r2 == regionSouthAmerica:
		return 100
	case r1 == regionSouthAmerica && (r2 == regionSEAsia || r2 == regionSouthAsia):
		return 100
	case r1 == regionEastAsia && r2 == regionEurope:
		return 45
	case r1 == regionEurope && r2 == regionSEAsia:
		return 70
	case r1 == regionEurope && r2 == regionSouthAsia:
		return 35
	case r1 == regionEurope && r2 == regionNorthAmerica:
		return 35
	case r1 == regionEurope && r2 == regionSouthAmerica:
		return 45
	case r1 == regionEastAsia && r2 == regionOceania:
		return 50
	case r1 == regionOceania && r2 == regionSEAsia:
		return 20
	case r1 == regionOceania && r2 == regionSouthAsia:
		return 45
	case r1 == regionNorthAmerica && r2 == regionOceania:
		return 75
	case r1 == regionEurope && r2 == regionOceania:
		return 100
	case r1 == regionOceania && r2 == regionSouthAmerica:
		return 80
	case r1 == regionMiddleEast && r2 == regionNorthAmerica:
		return 75
	case r1 == regionMiddleEast && r2 == regionSouthAmerica:
		return 85
	case r1 == regionMiddleEast && r2 == regionOceania:
		return 75
	case r1 == regionEastAsia && r2 == regionMiddleEast:
		return 40
	default:
		return 0
	}
}

// IsPhysicallyImplausibleHopCountry reports whether hopCountry violates fiber
// speed-of-light RTT bounds for an intermediate hop at index idx from originCountry.
func IsPhysicallyImplausibleHopCountry(
	hops []model.RouteHop,
	idx int,
	hopCountry string,
	originCountry string,
	resolvedTargetIP string,
) bool {
	if idx < 0 || idx >= len(hops) {
		return false
	}
	h := hops[idx]
	if h.Timeout || h.IsPrivate || h.IP == "" || sameIPString(h.IP, resolvedTargetIP) {
		return false
	}
	origin := normalizeCountryCode(originCountry)
	cc := normalizeCountryCode(hopCountry)
	if origin == "" || cc == "" || origin == cc {
		return false
	}
	minRTT := minPhysicalInterRegionRTTMs(origin, cc)
	if minRTT <= 0 {
		return false
	}
	bounds := computeHopRTTBounds(hops)
	return bounds[idx] > 0 && bounds[idx] < minRTT
}

func inferAnchorOriginCountry(
	originCountry string,
	hops []model.RouteHop,
	bounds []float64,
	lastLocalStdPrivateIdx int,
	resolvedTargetIP string,
) string {
	if norm := normalizeCountryCode(originCountry); norm != "" {
		return norm
	}

	// Prefer the first local public egress hop immediately after any local RFC1918/CGNAT cluster.
	if lastLocalStdPrivateIdx >= 0 {
		for i := lastLocalStdPrivateIdx + 1; i < len(hops); i++ {
			h := hops[i]
			if h.Timeout || h.IsPrivate || h.IP == "" || sameIPString(h.IP, resolvedTargetIP) {
				continue
			}
			if bounds[i] > 0 && bounds[i] <= localOriginReappearRTTThresholdMs {
				if cc := normalizeCountryCode(h.CountryCode); cc != "" && cc != "ZZ" && cc != "XX" && cc != "PRIVATE" {
					return cc
				}
			}
		}
	}

	// Otherwise pick the majority (breaking ties toward the later hop) among low-RTT local hops.
	counts := make(map[string]int)
	lastIdx := make(map[string]int)
	for i, h := range hops {
		if h.Timeout || h.IsPrivate || h.IP == "" || sameIPString(h.IP, resolvedTargetIP) {
			continue
		}
		if bounds[i] <= 0 || bounds[i] > localHopRTTThresholdMs {
			continue
		}
		cc := normalizeCountryCode(h.CountryCode)
		if cc == "" || cc == "ZZ" || cc == "XX" || cc == "PRIVATE" {
			continue
		}
		counts[cc]++
		lastIdx[cc] = i
	}
	bestCode := ""
	bestCount := 0
	bestPos := -1
	for cc, cnt := range counts {
		if cnt > bestCount || (cnt == bestCount && lastIdx[cc] > bestPos) {
			bestCode = cc
			bestCount = cnt
			bestPos = lastIdx[cc]
		}
	}
	return bestCode
}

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

// sanitizeTracerouteHops applies three complementary defenses against false
// trans-oceanic detours caused by cloud/ISP squatted underlay IPs, pre-private
// local routers, and physically impossible Anycast/GeoIP cross-region tags.
func sanitizeTracerouteHops(
	hops []model.RouteHop,
	stdPrivate []bool,
	originCountry string,
	resolvedTargetIP string,
) {
	if len(hops) == 0 {
		return
	}

	bounds := computeHopRTTBounds(hops)

	// Layer 1: Non-commercial military / unrouted /8 blocks (e.g. Alibaba Cloud
	// 11.0.0.0/8 & 30.0.0.0/8 -> AS749) squatted as internal cloud/ISP underlay.
	for i := range hops {
		h := &hops[i]
		if h.Timeout || h.IsPrivate || h.IP == "" {
			continue
		}
		if IsSquattedUnderlayHop(h.IP, h.ASN, resolvedTargetIP) {
			markPrivateUnderlayHop(h, HopCountryNameSquatted)
		}
	}

	// Locate the last local standard RFC1918/CGNAT hop near the probe origin.
	lastLocalStdPrivateIdx := -1
	for i := range hops {
		if i < len(stdPrivate) && stdPrivate[i] && bounds[i] > 0 && bounds[i] <= localHopRTTThresholdMs {
			lastLocalStdPrivateIdx = i
		}
	}

	anchorOrigin := inferAnchorOriginCountry(originCountry, hops, bounds, lastLocalStdPrivateIdx, resolvedTargetIP)
	if anchorOrigin == "" {
		return
	}
	anchorReg := countryRegion(anchorOrigin)

	originReappearsLocallyAfter := false
	if lastLocalStdPrivateIdx >= 0 {
		for k := lastLocalStdPrivateIdx + 1; k < len(hops); k++ {
			hk := hops[k]
			if hk.Timeout || hk.IsPrivate || hk.IP == "" || sameIPString(hk.IP, resolvedTargetIP) {
				continue
			}
			if bounds[k] > 0 && bounds[k] <= localOriginReappearRTTThresholdMs &&
				normalizeCountryCode(hk.CountryCode) == anchorOrigin {
				originReappearsLocallyAfter = true
				break
			}
		}
	}

	// Layer 2: Topological pre-private underlay detection.
	// Public-looking low-RTT hops appearing strictly before local RFC1918/CGNAT hops
	// whose GeoIP contradicts the probe's local origin are VPC/access underlay hops.
	if lastLocalStdPrivateIdx > 0 {
		for i := 0; i < lastLocalStdPrivateIdx; i++ {
			h := &hops[i]
			if h.Timeout || h.IsPrivate || h.IP == "" || sameIPString(h.IP, resolvedTargetIP) {
				continue
			}
			if bounds[i] <= 0 || bounds[i] > localHopRTTThresholdMs {
				continue
			}
			cc := normalizeCountryCode(h.CountryCode)
			if cc == "" || cc == anchorOrigin {
				continue
			}
			hopReg := countryRegion(cc)
			crossRegion := anchorReg != regionUnknown && hopReg != regionUnknown && anchorReg != hopReg
			if crossRegion || originReappearsLocallyAfter {
				markPrivateUnderlayHop(h, HopCountryNameSquatted)
			}
		}
	}

	// Layer 3: Cross-region fiber speed-of-light RTT sanity check.
	// Real public Anycast or globally registered backbone routers (e.g. US-registered
	// NTT/Lumen/AWS/Cloudflare IPs deployed in HK/SG) retain their ASN/Org/CarrierTag,
	// while physically impossible GeoIP country/city labels are stripped so they never
	// pollute CountryPath or trigger false trans-oceanic detours.
	for i := range hops {
		h := &hops[i]
		if h.Timeout || h.IsPrivate || h.IP == "" || sameIPString(h.IP, resolvedTargetIP) {
			continue
		}
		cc := normalizeCountryCode(h.CountryCode)
		if cc == "" || cc == anchorOrigin {
			continue
		}
		minRTT := minPhysicalInterRegionRTTMs(anchorOrigin, cc)
		if minRTT > 0 && bounds[i] > 0 && bounds[i] < minRTT {
			h.CountryCode = ""
			h.CountryName = HopCountryNameUnlocated
			h.City = ""
		}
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

	stdPrivate := make([]bool, len(snap.Hops))
	for i := range snap.Hops {
		h := &snap.Hops[i]
		if h.Timeout || h.IP == "" {
			continue
		}
		if isPrivateIP(h.IP) {
			stdPrivate[i] = true
			markPrivateUnderlayHop(h, "内网/保留")
			continue
		}
		if resolver != nil {
			h.IsPrivate = false
			info := resolver.LookupIP(h.IP)
			if info.IsPrivate {
				stdPrivate[i] = true
				markPrivateUnderlayHop(h, "内网/保留")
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
		} else if h.IsPrivate && h.CountryName != HopCountryNameSquatted {
			stdPrivate[i] = true
		}
	}

	sanitizeTracerouteHops(snap.Hops, stdPrivate, originCountry, snap.ResolvedIP)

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
