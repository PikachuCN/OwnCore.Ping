package geo

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang"

	"owncore.ping/internal/model"
)

const (
	defaultGeoDir      = "./data/geo"
	defaultCountryFile = "country.mmdb"
	defaultASNFile     = "GeoLite2-ASN.mmdb"
	defaultQQWryFile   = "qqwry.dat"
)

// Resolver performs offline GeoIP2 Country, ASN MMDB, and domestic QQWry lookups
// with hot-reload support and graceful heuristic fallback.
type Resolver struct {
	mu sync.RWMutex

	geoDir      string
	countryPath string // optional explicit path override
	asnPath     string // optional explicit path override
	qqwryPath   string // optional explicit path override

	countryReader       *maxminddb.Reader
	countryDBType       string
	resolvedCountryPath string
	countrySize         int64
	countryUpdatedAt    string

	asnReader       *maxminddb.Reader
	asnDBType       string
	resolvedASNPath string
	asnSize         int64
	asnUpdatedAt    string

	qqwryDB           *QQWryDB
	resolvedQQWryPath string
	qqwrySize         int64
	qqwryUpdatedAt    string

	lastMessage string

	// Download configuration (overridable in tests).
	httpClient     *http.Client
	countryMirrors []string
	asnMirrors     []string
	qqwryMirrors   []string
}

// NewResolver creates a new GeoIP/ASN/QQWry resolver rooted at geoDir.
// Missing database files are non-fatal; the resolver starts cleanly in fallback mode.
func NewResolver(geoDir, countryPath, asnPath string) (*Resolver, error) {
	geoDir = strings.TrimSpace(geoDir)
	if geoDir == "" {
		geoDir = defaultGeoDir
	}

	r := &Resolver{
		geoDir:      geoDir,
		countryPath: strings.TrimSpace(countryPath),
		asnPath:     strings.TrimSpace(asnPath),
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
		countryMirrors: append([]string(nil), defaultCountryMirrors...),
		asnMirrors:     append([]string(nil), defaultASNMirrors...),
		qqwryMirrors:   append([]string(nil), defaultQQWryMirrors...),
	}

	_ = r.Reload()
	return r, nil
}

// IdentifyCarrier delegates to the package-level backbone carrier matcher.
func (r *Resolver) IdentifyCarrier(ip string, asn uint, org string) string {
	return IdentifyCarrier(ip, asn, org)
}

// Reload opens (or re-opens) the local Country, ASN MMDB, and QQWry database files atomically.
func (r *Resolver) Reload() error {
	countryCandidate := r.findCountryFile()
	asnCandidate := r.findASNFile()
	qqwryCandidate := r.findQQWryFile()

	var (
		newCountry     *maxminddb.Reader
		newCountryPath string
		newCountrySize int64
		newCountryMod  string
		countryErr     error
	)
	if countryCandidate != "" {
		reader, size, mod, err := openMMDBWithStat(countryCandidate)
		if err != nil {
			countryErr = fmt.Errorf("country mmdb (%s): %w", filepath.Base(countryCandidate), err)
		} else {
			newCountry = reader
			newCountryPath = countryCandidate
			newCountrySize = size
			newCountryMod = mod
		}
	}

	var (
		newASN     *maxminddb.Reader
		newASNPath string
		newASNSize int64
		newASNMod  string
		asnErr     error
	)
	if asnCandidate != "" {
		reader, size, mod, err := openMMDBWithStat(asnCandidate)
		if err != nil {
			asnErr = fmt.Errorf("asn mmdb (%s): %w", filepath.Base(asnCandidate), err)
		} else {
			newASN = reader
			newASNPath = asnCandidate
			newASNSize = size
			newASNMod = mod
		}
	}

	var (
		newQQWry     *QQWryDB
		newQQWryPath string
		newQQWrySize int64
		newQQWryMod  string
		qqwryErr     error
	)
	if qqwryCandidate != "" {
		db, size, mod, err := OpenQQWry(qqwryCandidate)
		if err != nil {
			qqwryErr = fmt.Errorf("qqwry dat (%s): %w", filepath.Base(qqwryCandidate), err)
		} else {
			newQQWry = db
			newQQWryPath = qqwryCandidate
			newQQWrySize = size
			newQQWryMod = mod
		}
	}

	r.mu.Lock()
	oldCountry := r.countryReader
	oldASN := r.asnReader

	r.countryReader = newCountry
	r.resolvedCountryPath = newCountryPath
	r.countrySize = newCountrySize
	r.countryUpdatedAt = newCountryMod
	if newCountry != nil {
		r.countryDBType = newCountry.Metadata.DatabaseType
	} else {
		r.countryDBType = ""
	}

	r.asnReader = newASN
	r.resolvedASNPath = newASNPath
	r.asnSize = newASNSize
	r.asnUpdatedAt = newASNMod
	if newASN != nil {
		r.asnDBType = newASN.Metadata.DatabaseType
	} else {
		r.asnDBType = ""
	}

	r.qqwryDB = newQQWry
	r.resolvedQQWryPath = newQQWryPath
	r.qqwrySize = newQQWrySize
	r.qqwryUpdatedAt = newQQWryMod

	r.lastMessage = buildStatusMessage(newCountry != nil, newASN != nil, newQQWry != nil, countryErr, asnErr, qqwryErr)
	r.mu.Unlock()

	if oldCountry != nil {
		_ = oldCountry.Close()
	}
	if oldASN != nil {
		_ = oldASN.Close()
	}

	var errs []string
	if countryErr != nil {
		errs = append(errs, countryErr.Error())
	}
	if asnErr != nil {
		errs = append(errs, asnErr.Error())
	}
	if qqwryErr != nil {
		errs = append(errs, qqwryErr.Error())
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// Close releases any open MMDB memory maps and clears the in-memory QQWry reference.
func (r *Resolver) Close() error {
	r.mu.Lock()
	c := r.countryReader
	a := r.asnReader
	r.countryReader = nil
	r.asnReader = nil
	r.qqwryDB = nil
	r.mu.Unlock()

	var errs []string
	if c != nil {
		if err := c.Close(); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if a != nil {
		if err := a.Close(); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("close mmdb readers: %s", strings.Join(errs, "; "))
	}
	return nil
}

// Status reports the current load status of all offline GeoIP, ASN, and QQWry databases.
func (r *Resolver) Status() model.GeoDBStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()

	countryLoaded := r.countryReader != nil
	asnLoaded := r.asnReader != nil
	qqwryLoaded := r.qqwryDB != nil
	var qqwryVersion string
	var qqwryRecordCount int
	if r.qqwryDB != nil {
		qqwryVersion = r.qqwryDB.Version()
		qqwryRecordCount = r.qqwryDB.RecordCount()
	}
	msg := r.lastMessage
	if msg == "" {
		msg = buildStatusMessage(countryLoaded, asnLoaded, qqwryLoaded, nil, nil, nil)
	}

	return model.GeoDBStatus{
		GeoDir:           r.geoDir,
		CountryLoaded:    countryLoaded,
		CountryPath:      r.resolvedCountryPath,
		CountrySize:      r.countrySize,
		CountryUpdatedAt: r.countryUpdatedAt,
		ASNLoaded:        asnLoaded,
		ASNPath:          r.resolvedASNPath,
		ASNSize:          r.asnSize,
		ASNUpdatedAt:     r.asnUpdatedAt,
		QQWryLoaded:      qqwryLoaded,
		QQWryPath:        r.resolvedQQWryPath,
		QQWrySize:        r.qqwrySize,
		QQWryUpdatedAt:   r.qqwryUpdatedAt,
		QQWryVersion:     qqwryVersion,
		QQWryRecordCount: qqwryRecordCount,
		UsingFallback:    !countryLoaded || !asnLoaded,
		Message:          msg,
	}
}

// LookupIP resolves country, city, ASN, organization, and carrier tag for an IPv4 or IPv6 address.
func (r *Resolver) LookupIP(ip string) model.GeoInfo {
	cleaned := cleanIPString(ip)
	if cleaned == "" {
		return model.GeoInfo{}
	}

	addr, err := netip.ParseAddr(cleaned)
	if err != nil {
		return model.GeoInfo{IP: cleaned}
	}
	addr = addr.Unmap()
	canonicalIP := addr.String()

	if isPrivateOrReserved(addr) {
		return model.GeoInfo{
			IP:          canonicalIP,
			CountryName: "内网/保留",
			IsPrivate:   true,
		}
	}

	netIP := net.IP(addr.AsSlice())
	info := model.GeoInfo{IP: canonicalIP}

	r.mu.RLock()
	if r.countryReader != nil {
		code, name, city := lookupCountryMMDB(r.countryReader, r.countryDBType, netIP)
		info.CountryCode = code
		info.CountryName = name
		info.City = city
	}
	if r.asnReader != nil {
		asn, org := lookupASNMMDB(r.asnReader, r.asnDBType, netIP)
		info.ASN = asn
		info.Org = org
	}
	qqwry := r.qqwryDB
	r.mu.RUnlock()

	var qqwryOrgHint string
	if qqwry != nil && addr.Is4() {
		if countryRaw, areaRaw, ok := qqwry.LookupIPv4(addr.As4()); ok {
			qCode, qName, qCity, qOrg, isChinaRegion := parseQQWryLocation(countryRaw, areaRaw)
			normMMDBCode := normalizeCountryCode(info.CountryCode)
			mmdbIsChina := normMMDBCode == "CN" || normMMDBCode == "HK" || normMMDBCode == "MO" || normMMDBCode == "TW"

			if (mmdbIsChina && (isChinaRegion || qCode == "")) || (normMMDBCode == "" && isChinaRegion) {
				if isChinaRegion {
					if qCode != "" && (normMMDBCode == "" || mmdbIsChina) {
						info.CountryCode = qCode
					}
					if qName != "" {
						info.CountryName = qName
					}
					if qCity != "" {
						info.City = qCity
					}
				}
				if info.Org == "" && qOrg != "" {
					info.Org = qOrg
				}
				if qOrg != "" {
					qqwryOrgHint = qOrg
				}
			} else if normMMDBCode == "" && (qCode != "" || qName != "") {
				if qCode != "" {
					info.CountryCode = qCode
				}
				if qName != "" {
					info.CountryName = qName
				}
				if info.City == "" && qCity != "" {
					info.City = qCity
				}
				if info.Org == "" && qOrg != "" {
					info.Org = qOrg
				}
				if qOrg != "" {
					qqwryOrgHint = qOrg
				}
			}
		}
	}

	// Graceful fallback heuristics when one or both MMDB databases are unavailable or have no record.
	if info.CountryCode == "" || info.ASN == 0 || info.Org == "" {
		if fb, ok := lookupFallbackPrefix(addr); ok {
			if info.CountryCode == "" {
				info.CountryCode = fb.countryCode
			}
			if info.City == "" {
				info.City = fb.city
			}
			if info.ASN == 0 {
				info.ASN = fb.asn
			}
			if info.Org == "" {
				info.Org = fb.org
			}
		}
	}

	if info.CountryCode != "" {
		info.CountryCode = normalizeCountryCode(info.CountryCode)
		zhName := CountryNameZH(info.CountryCode)
		if zhName != "" && zhName != info.CountryCode {
			info.CountryName = zhName
		} else if info.CountryName == "" {
			info.CountryName = zhName
		}
	}

	info.CarrierTag = IdentifyCarrier(info.IP, info.ASN, info.Org)
	if info.CarrierTag == "" && qqwryOrgHint != "" {
		info.CarrierTag = IdentifyCarrier(info.IP, 0, qqwryOrgHint)
	}
	if fc := ResolveFuzzyCoord(info.CountryCode, info.CountryName, info.City); fc.OK {
		info.Latitude = fc.Latitude
		info.Longitude = fc.Longitude
	}
	return info
}

func (r *Resolver) targetCountryPath() string {
	if r.countryPath != "" {
		return r.countryPath
	}
	return filepath.Join(r.geoDir, defaultCountryFile)
}

func (r *Resolver) targetASNPath() string {
	if r.asnPath != "" {
		return r.asnPath
	}
	return filepath.Join(r.geoDir, defaultASNFile)
}

func (r *Resolver) targetQQWryPath() string {
	if r.qqwryPath != "" {
		return r.qqwryPath
	}
	return filepath.Join(r.geoDir, defaultQQWryFile)
}

func (r *Resolver) findCountryFile() string {
	candidates := []string{}
	if r.countryPath != "" {
		candidates = append(candidates, r.countryPath)
	}
	candidates = append(candidates,
		filepath.Join(r.geoDir, defaultCountryFile),
		filepath.Join(r.geoDir, "Country.mmdb"),
		filepath.Join(r.geoDir, "GeoLite2-Country.mmdb"),
		filepath.Join(r.geoDir, "GeoLite2-City.mmdb"),
	)
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			return p
		}
	}
	return ""
}

func (r *Resolver) findASNFile() string {
	candidates := []string{}
	if r.asnPath != "" {
		candidates = append(candidates, r.asnPath)
	}
	candidates = append(candidates,
		filepath.Join(r.geoDir, defaultASNFile),
		filepath.Join(r.geoDir, "asn.mmdb"),
		filepath.Join(r.geoDir, "ASN.mmdb"),
	)
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			return p
		}
	}
	return ""
}

func (r *Resolver) findQQWryFile() string {
	candidates := []string{}
	if r.qqwryPath != "" {
		candidates = append(candidates, r.qqwryPath)
	}
	candidates = append(candidates,
		filepath.Join(r.geoDir, defaultQQWryFile),
		filepath.Join(r.geoDir, "qqwry_lastest.dat"),
		filepath.Join(r.geoDir, "QQWry.dat"),
	)
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			return p
		}
	}
	return ""
}

func openMMDBWithStat(path string) (*maxminddb.Reader, int64, string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, "", err
	}
	if fi.IsDir() || fi.Size() == 0 {
		return nil, 0, "", fmt.Errorf("invalid mmdb file")
	}
	reader, err := maxminddb.Open(path)
	if err != nil {
		return nil, 0, "", err
	}
	// Quick sanity probe to confirm tree integrity.
	var probe any
	if err := reader.Lookup(net.ParseIP("8.8.8.8"), &probe); err != nil {
		_ = reader.Close()
		return nil, 0, "", fmt.Errorf("mmdb lookup sanity check failed: %w", err)
	}
	return reader, fi.Size(), fi.ModTime().UTC().Format(time.RFC3339), nil
}

func buildStatusMessage(countryLoaded, asnLoaded, qqwryLoaded bool, countryErr, asnErr, qqwryErr error) string {
	var base string
	switch {
	case countryLoaded && asnLoaded:
		if qqwryLoaded {
			return "离线 Country、ASN 与纯真国内 IP 数据库均已加载"
		}
		base = "离线 Country 与 ASN 数据库均已加载"
	case countryLoaded && !asnLoaded:
		if asnErr != nil {
			base = fmt.Sprintf("Country 数据库已加载；ASN 加载失败（已启用兜底）: %v", asnErr)
		} else {
			base = "Country 数据库已加载；缺少 ASN 数据库（已启用内置骨干网兜底）"
		}
	case !countryLoaded && asnLoaded:
		if countryErr != nil {
			base = fmt.Sprintf("ASN 数据库已加载；Country 加载失败（已启用兜底）: %v", countryErr)
		} else {
			base = "ASN 数据库已加载；缺少 Country 数据库（已启用兜底）"
		}
	default:
		if countryErr != nil || asnErr != nil {
			base = fmt.Sprintf("数据库加载异常（已启用内置兜底）: %v %v", countryErr, asnErr)
		} else if qqwryLoaded {
			return "纯真国内 IP 数据库已加载；缺少 Country / ASN MMDB（全球路由使用内置兜底）"
		} else {
			base = "未检测到离线 MMDB 数据库，当前使用内置启发式兜底；可在后台系统设置页面一键下载"
		}
	}

	if qqwryLoaded {
		return base + "；纯真国内 IP 数据库已加载"
	}
	if qqwryErr != nil {
		return fmt.Sprintf("%s；纯真国内 IP 库加载失败: %v", base, qqwryErr)
	}
	return base
}

type maxmindCountryRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	RegisteredCountry struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"registered_country"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
}

func lookupCountryMMDB(reader *maxminddb.Reader, dbType string, ip net.IP) (code, name, city string) {
	switch dbType {
	case "sing-geoip":
		var raw string
		if err := reader.Lookup(ip, &raw); err == nil {
			code = normalizeCountryCode(raw)
		}
		return code, CountryNameZH(code), ""

	case "Meta-geoip0":
		var raw any
		if err := reader.Lookup(ip, &raw); err == nil {
			code = extractMetaCountryCode(raw)
		}
		return code, CountryNameZH(code), ""

	default:
		var rec maxmindCountryRecord
		if err := reader.Lookup(ip, &rec); err == nil {
			code = normalizeCountryCode(rec.Country.ISOCode)
			names := rec.Country.Names
			if code == "" {
				code = normalizeCountryCode(rec.RegisteredCountry.ISOCode)
				names = rec.RegisteredCountry.Names
			}
			if names != nil {
				if zh := names["zh-CN"]; zh != "" {
					name = zh
				} else if en := names["en"]; en != "" {
					name = en
				}
			}
			if rec.City.Names != nil {
				if zh := rec.City.Names["zh-CN"]; zh != "" {
					city = zh
				} else if en := rec.City.Names["en"]; en != "" {
					city = en
				}
			}
		}
		// Fallback for non-standard MetaCubeX/sing databases whose DatabaseType label differs.
		if code == "" {
			var raw any
			if err := reader.Lookup(ip, &raw); err == nil {
				code = extractMetaCountryCode(raw)
			}
		}
		if code != "" && name == "" {
			name = CountryNameZH(code)
		}
		return code, name, city
	}
}

func extractMetaCountryCode(raw any) string {
	switch v := raw.(type) {
	case string:
		return pickValidCountryCode([]string{v})
	case []any:
		items := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				items = append(items, s)
			}
		}
		return pickValidCountryCode(items)
	case map[string]any:
		if c, ok := v["country"].(map[string]any); ok {
			if iso, ok := c["iso_code"].(string); ok {
				return normalizeCountryCode(iso)
			}
		}
		if iso, ok := v["iso_code"].(string); ok {
			return normalizeCountryCode(iso)
		}
	}
	return ""
}

func pickValidCountryCode(candidates []string) string {
	var fallback string
	for _, c := range candidates {
		norm := normalizeCountryCode(c)
		if len(norm) != 2 {
			continue
		}
		if _, known := countryNameZHMap[norm]; known {
			return norm
		}
		if fallback == "" && isASCIIAlpha2(norm) {
			fallback = norm
		}
	}
	return fallback
}

func isASCIIAlpha2(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

type geoLite2ASNRecord struct {
	Number uint   `maxminddb:"autonomous_system_number"`
	Org    string `maxminddb:"autonomous_system_organization"`
}

type ipinfoASNRecord struct {
	ASN  string `maxminddb:"asn"`
	Name string `maxminddb:"name"`
}

func lookupASNMMDB(reader *maxminddb.Reader, dbType string, ip net.IP) (uint, string) {
	if strings.Contains(strings.ToLower(dbType), "ipinfo") {
		var rec ipinfoASNRecord
		if err := reader.Lookup(ip, &rec); err == nil && (rec.ASN != "" || rec.Name != "") {
			return parseASNNumber(rec.ASN), strings.TrimSpace(rec.Name)
		}
	}

	var rec geoLite2ASNRecord
	if err := reader.Lookup(ip, &rec); err == nil && (rec.Number > 0 || rec.Org != "") {
		return rec.Number, strings.TrimSpace(rec.Org)
	}

	// Secondary fallback for IPInfo-like schema even if DatabaseType doesn't mention ipinfo.
	var alt ipinfoASNRecord
	if err := reader.Lookup(ip, &alt); err == nil && (alt.ASN != "" || alt.Name != "") {
		return parseASNNumber(alt.ASN), strings.TrimSpace(alt.Name)
	}
	return 0, ""
}

func parseASNNumber(s string) uint {
	s = strings.TrimSpace(strings.ToUpper(s))
	s = strings.TrimPrefix(s, "AS")
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0
	}
	return uint(n)
}

func normalizeCountryCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "UK" {
		return "GB"
	}
	return code
}

func cleanIPString(ip string) string {
	s := strings.TrimSpace(ip)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = s[1 : len(s)-1]
	}
	if idx := strings.IndexByte(s, '%'); idx > 0 {
		s = s[:idx]
	}
	return s
}

var reservedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT / RFC 6598
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("100::/64"),
}

func isPrivateOrReserved(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, p := range reservedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

type fallbackPrefixEntry struct {
	prefix      netip.Prefix
	countryCode string
	city        string
	asn         uint
	org         string
}

// Well-known backbone, DNS, and cloud prefixes used when offline MMDB files are not yet present.
var fallbackPrefixes = []fallbackPrefixEntry{
	// Chinese backbones & public resolvers
	{netip.MustParsePrefix("59.43.0.0/16"), "CN", "", 4809, "China Telecom Next Carrying Network (CN2)"},
	{netip.MustParsePrefix("202.97.0.0/16"), "CN", "", 4134, "CHINANET-BACKBONE"},
	{netip.MustParsePrefix("202.96.0.0/16"), "CN", "", 4134, "CHINANET"},
	{netip.MustParsePrefix("218.105.0.0/16"), "CN", "", 9929, "China Unicom Industrial Internet Backbone"},
	{netip.MustParsePrefix("210.51.0.0/16"), "CN", "", 9929, "China Unicom Industrial Internet Backbone"},
	{netip.MustParsePrefix("219.158.0.0/16"), "CN", "", 4837, "CHINA169-BACKBONE"},
	{netip.MustParsePrefix("223.120.0.0/16"), "HK", "香港", 58453, "China Mobile International Limited"},
	{netip.MustParsePrefix("221.183.0.0/16"), "CN", "", 9808, "China Mobile Communications Corporation"},
	{netip.MustParsePrefix("221.176.0.0/16"), "CN", "", 9808, "China Mobile Communications Corporation"},
	{netip.MustParsePrefix("114.114.114.0/24"), "CN", "南京", 4134, "Nanjing Xinfeng Information Technologies"},
	{netip.MustParsePrefix("223.5.5.0/24"), "CN", "杭州", 37963, "Alibaba Cloud DNS"},
	{netip.MustParsePrefix("223.6.6.0/24"), "CN", "杭州", 37963, "Alibaba Cloud DNS"},
	{netip.MustParsePrefix("119.29.29.0/24"), "CN", "深圳", 45090, "Tencent Cloud"},

	// Cloudflare / Google / GCP / AWS / Quad9 / OpenDNS
	{netip.MustParsePrefix("1.1.1.0/24"), "US", "", 13335, "Cloudflare, Inc."},
	{netip.MustParsePrefix("1.0.0.0/24"), "US", "", 13335, "Cloudflare, Inc."},
	{netip.MustParsePrefix("104.16.0.0/12"), "US", "", 13335, "Cloudflare, Inc."},
	{netip.MustParsePrefix("172.64.0.0/13"), "US", "", 13335, "Cloudflare, Inc."},
	{netip.MustParsePrefix("2606:4700::/32"), "US", "", 13335, "Cloudflare, Inc."},
	{netip.MustParsePrefix("8.8.8.0/24"), "US", "", 15169, "Google LLC"},
	{netip.MustParsePrefix("8.8.4.0/24"), "US", "", 15169, "Google LLC"},
	{netip.MustParsePrefix("34.64.0.0/10"), "US", "", 396982, "Google Cloud"},
	{netip.MustParsePrefix("35.184.0.0/13"), "US", "", 396982, "Google Cloud"},
	{netip.MustParsePrefix("2001:4860::/32"), "US", "", 15169, "Google LLC"},
	{netip.MustParsePrefix("52.0.0.0/11"), "US", "", 16509, "Amazon.com, Inc."},
	{netip.MustParsePrefix("54.144.0.0/12"), "US", "", 16509, "Amazon.com, Inc."},
	{netip.MustParsePrefix("9.9.9.0/24"), "US", "", 19281, "Quad9"},
	{netip.MustParsePrefix("208.67.222.0/24"), "US", "", 36692, "Cisco OpenDNS, LLC"},

	// Asia-Pacific Backbones
	{netip.MustParsePrefix("129.250.0.0/16"), "JP", "东京", 2914, "NTT America, Inc."},
	{netip.MustParsePrefix("202.232.0.0/16"), "JP", "东京", 2497, "Internet Initiative Japan Inc."},
	{netip.MustParsePrefix("210.130.0.0/16"), "JP", "东京", 2497, "Internet Initiative Japan Inc."},
	{netip.MustParsePrefix("126.0.0.0/8"), "JP", "", 17676, "SoftBank BB Corp."},
	{netip.MustParsePrefix("63.218.0.0/16"), "HK", "香港", 3491, "PCCW Global"},
	{netip.MustParsePrefix("63.223.0.0/16"), "HK", "香港", 3491, "PCCW Global"},
	{netip.MustParsePrefix("203.218.0.0/16"), "HK", "香港", 4760, "HKT Limited"},
	{netip.MustParsePrefix("218.188.0.0/16"), "HK", "香港", 9304, "HGC Global Communications Limited"},
	{netip.MustParsePrefix("168.95.0.0/16"), "TW", "台北", 3462, "Chunghwa Telecom Co., Ltd."},
	{netip.MustParsePrefix("168.126.0.0/16"), "KR", "首尔", 4766, "Korea Telecom"},
	{netip.MustParsePrefix("165.21.0.0/16"), "SG", "新加坡", 7473, "Singapore Telecommunications"},
	{netip.MustParsePrefix("47.52.0.0/14"), "HK", "香港", 45102, "Alibaba (US) Technology Co., Ltd."},
	{netip.MustParsePrefix("47.76.0.0/16"), "HK", "香港", 45102, "Alibaba (US) Technology Co., Ltd."},
	{netip.MustParsePrefix("47.238.0.0/16"), "HK", "香港", 45102, "Alibaba (US) Technology Co., Ltd."},
	{netip.MustParsePrefix("47.242.0.0/15"), "HK", "香港", 45102, "Alibaba (US) Technology Co., Ltd."},
	{netip.MustParsePrefix("47.244.0.0/15"), "HK", "香港", 45102, "Alibaba (US) Technology Co., Ltd."},
	{netip.MustParsePrefix("118.193.0.0/16"), "HK", "香港", 135377, "UCloud Information Technology (HK) Limited"},

	// Global Tier-1 Backbones
	{netip.MustParsePrefix("154.54.0.0/16"), "US", "", 174, "Cogent Communications"},
	{netip.MustParsePrefix("38.0.0.0/8"), "US", "", 174, "Cogent Communications"},
	{netip.MustParsePrefix("72.52.64.0/18"), "US", "", 6939, "Hurricane Electric LLC"},
	{netip.MustParsePrefix("184.105.0.0/16"), "US", "", 6939, "Hurricane Electric LLC"},
	{netip.MustParsePrefix("62.115.0.0/16"), "SE", "", 1299, "Arelion Sweden AB"},
	{netip.MustParsePrefix("4.68.0.0/14"), "US", "", 3356, "Level 3 Parent, LLC (Lumen)"},
}

func lookupFallbackPrefix(addr netip.Addr) (fallbackPrefixEntry, bool) {
	for _, entry := range fallbackPrefixes {
		if entry.prefix.Contains(addr) {
			return entry, true
		}
	}
	return fallbackPrefixEntry{}, false
}
