package geo

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	maxQQWryRedirectDepth = 8
	maxQQWryCStringLen    = 1024
)

// QQWryDB is a concurrency-safe, immutable in-memory reader for Pure-IP (qqwry.dat) databases.
// Because the file is copied into memory on load, no OS file handle or mmap lock is retained,
// enabling atomic hot-replacement on both Windows and Linux.
type QQWryDB struct {
	data        []byte
	firstIndex  uint32
	lastIndex   uint32
	recordCount int
	version     string
}

// OpenQQWry reads and validates a local qqwry.dat file into memory, returning the reader,
// file size in bytes, and UTC RFC3339 modification timestamp.
func OpenQQWry(path string) (*QQWryDB, int64, string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, "", err
	}
	if fi.IsDir() || fi.Size() == 0 {
		return nil, 0, "", errors.New("invalid qqwry database file")
	}
	if fi.Size() > maxMMDBSizeBytes {
		return nil, 0, "", fmt.Errorf("qqwry file exceeds max size %d bytes", maxMMDBSizeBytes)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, "", err
	}
	db, err := ParseQQWry(raw)
	if err != nil {
		return nil, 0, "", err
	}
	return db, fi.Size(), fi.ModTime().UTC().Format(time.RFC3339), nil
}

// ParseQQWry validates the binary header and constructs an immutable in-memory QQWryDB.
func ParseQQWry(data []byte) (*QQWryDB, error) {
	if len(data) < 15 {
		return nil, errors.New("qqwry file too small")
	}
	firstIndex := binary.LittleEndian.Uint32(data[0:4])
	lastIndex := binary.LittleEndian.Uint32(data[4:8])

	if firstIndex < 8 {
		return nil, fmt.Errorf("invalid qqwry firstIndex %d", firstIndex)
	}
	if lastIndex < firstIndex {
		return nil, fmt.Errorf("invalid qqwry index range [%d, %d]", firstIndex, lastIndex)
	}
	if uint64(lastIndex)+7 > uint64(len(data)) {
		return nil, fmt.Errorf("qqwry lastIndex %d exceeds file size %d", lastIndex, len(data))
	}
	if (lastIndex-firstIndex)%7 != 0 {
		return nil, fmt.Errorf("qqwry index span %d is not aligned to 7-byte entries", lastIndex-firstIndex)
	}

	recordCount := int((lastIndex-firstIndex)/7) + 1
	db := &QQWryDB{
		data:        data,
		firstIndex:  firstIndex,
		lastIndex:   lastIndex,
		recordCount: recordCount,
	}

	// Validate boundary index entries point inside the file with valid startIP <= endIP.
	if err := db.validateIndexEntry(0); err != nil {
		return nil, fmt.Errorf("invalid first qqwry entry: %w", err)
	}
	if recordCount > 1 {
		if err := db.validateIndexEntry(recordCount - 1); err != nil {
			return nil, fmt.Errorf("invalid last qqwry entry: %w", err)
		}
		if db.indexStartIP(0) > db.indexStartIP(recordCount-1) {
			return nil, errors.New("qqwry index is not sorted")
		}
	}

	db.version = db.extractVersion()
	return db, nil
}

// ValidateQQWryFile opens a candidate qqwry.dat file and performs structural and lookup sanity checks.
func ValidateQQWryFile(path string) error {
	db, _, _, err := OpenQQWry(path)
	if err != nil {
		return err
	}
	if db.recordCount <= 0 {
		return errors.New("qqwry contains no records")
	}

	c1, a1, ok1 := db.LookupIPv4([4]byte{114, 114, 114, 114})
	c2, a2, ok2 := db.LookupIPv4([4]byte{255, 255, 255, 0})
	has1 := ok1 && (strings.TrimSpace(c1) != "" || strings.TrimSpace(a1) != "")
	has2 := ok2 && (strings.TrimSpace(c2) != "" || strings.TrimSpace(a2) != "")
	if !has1 && !has2 {
		return errors.New("qqwry sanity lookup failed for 114.114.114.114 and 255.255.255.0")
	}
	return nil
}

// RecordCount returns the number of IP range entries in the QQWry index.
func (db *QQWryDB) RecordCount() int {
	if db == nil {
		return 0
	}
	return db.recordCount
}

// Version returns the cleaned database version string extracted from the 255.255.255.0 record.
func (db *QQWryDB) Version() string {
	if db == nil {
		return ""
	}
	return db.version
}

// LookupIPv4 performs an O(log N) binary search for an IPv4 address and returns the decoded
// country and area strings along with whether a covering range was found.
func (db *QQWryDB) LookupIPv4(ip [4]byte) (countryRaw, areaRaw string, ok bool) {
	if db == nil || db.recordCount <= 0 {
		return "", "", false
	}

	target := binary.BigEndian.Uint32(ip[:])
	low, high := 0, db.recordCount-1
	found := -1
	for low <= high {
		mid := low + (high-low)/2
		startIP := db.indexStartIP(mid)
		if startIP <= target {
			found = mid
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	if found < 0 {
		return "", "", false
	}

	recOff := int(db.indexRecordOffset(found))
	if recOff < 0 || recOff+4 > len(db.data) {
		return "", "", false
	}
	endIP := binary.LittleEndian.Uint32(db.data[recOff : recOff+4])
	if target > endIP {
		return "", "", false
	}

	country, area := db.readCountryAndArea(recOff+4, 0)
	return country, area, true
}

func (db *QQWryDB) validateIndexEntry(idx int) error {
	startIP := db.indexStartIP(idx)
	recOff := int(db.indexRecordOffset(idx))
	if recOff < 8 || recOff+4 > len(db.data) {
		return fmt.Errorf("record offset %d out of bounds (size %d)", recOff, len(db.data))
	}
	endIP := binary.LittleEndian.Uint32(db.data[recOff : recOff+4])
	if startIP > endIP {
		return fmt.Errorf("startIP %d > endIP %d", startIP, endIP)
	}
	return nil
}

func (db *QQWryDB) indexStartIP(idx int) uint32 {
	off := int(db.firstIndex) + idx*7
	return binary.LittleEndian.Uint32(db.data[off : off+4])
}

func (db *QQWryDB) indexRecordOffset(idx int) uint32 {
	off := int(db.firstIndex) + idx*7 + 4
	return readUint24LE(db.data, off)
}

func (db *QQWryDB) readCountryAndArea(pos int, depth int) (string, string) {
	if depth > maxQQWryRedirectDepth || pos < 0 || pos >= len(db.data) {
		return "", ""
	}
	switch db.data[pos] {
	case 0x01:
		if pos+4 > len(db.data) {
			return "", ""
		}
		next := int(readUint24LE(db.data, pos+1))
		if next == 0 || next >= len(db.data) {
			return "", ""
		}
		return db.readCountryAndArea(next, depth+1)
	case 0x02:
		if pos+4 > len(db.data) {
			return "", ""
		}
		countryOff := int(readUint24LE(db.data, pos+1))
		country := db.readStringFollowRedirect(countryOff, depth+1)
		area := db.readArea(pos+4, depth+1)
		return country, area
	default:
		country, nextPos := db.readCString(pos)
		area := db.readArea(nextPos, depth+1)
		return country, area
	}
}

func (db *QQWryDB) readStringFollowRedirect(pos int, depth int) string {
	if depth > maxQQWryRedirectDepth || pos <= 0 || pos >= len(db.data) {
		return ""
	}
	if db.data[pos] == 0x01 || db.data[pos] == 0x02 {
		if pos+4 > len(db.data) {
			return ""
		}
		next := int(readUint24LE(db.data, pos+1))
		if next == 0 || next >= len(db.data) {
			return ""
		}
		return db.readStringFollowRedirect(next, depth+1)
	}
	s, _ := db.readCString(pos)
	return s
}

func (db *QQWryDB) readArea(pos int, depth int) string {
	if depth > maxQQWryRedirectDepth || pos < 0 || pos >= len(db.data) {
		return ""
	}
	b := db.data[pos]
	if b == 0x01 || b == 0x02 {
		if pos+4 > len(db.data) {
			return ""
		}
		next := int(readUint24LE(db.data, pos+1))
		if next == 0 || next >= len(db.data) {
			return ""
		}
		return db.readArea(next, depth+1)
	}
	s, _ := db.readCString(pos)
	return s
}

func (db *QQWryDB) readCString(pos int) (string, int) {
	if pos < 0 || pos >= len(db.data) {
		return "", len(db.data)
	}
	limit := pos + maxQQWryCStringLen
	if limit > len(db.data) {
		limit = len(db.data)
	}
	end := pos
	for end < limit && db.data[end] != 0 {
		end++
	}
	nextPos := end
	if end < len(db.data) && db.data[end] == 0 {
		nextPos = end + 1
	}
	return decodeGBK(db.data[pos:end]), nextPos
}

func (db *QQWryDB) extractVersion() string {
	cRaw, aRaw, ok := db.LookupIPv4([4]byte{255, 255, 255, 0})
	if !ok {
		return ""
	}
	c := cleanQQWryText(cRaw)
	a := cleanQQWryText(aRaw)
	switch {
	case c != "" && a != "":
		return c + " " + a
	case a != "":
		return a
	default:
		return c
	}
}

func readUint24LE(data []byte, off int) uint32 {
	return uint32(data[off]) | uint32(data[off+1])<<8 | uint32(data[off+2])<<16
}

// chinaMainlandProvinces lists all 31 mainland China provinces, municipalities, and autonomous regions.
var chinaMainlandProvinces = []string{
	"黑龙江", "内蒙古",
	"北京", "天津", "上海", "重庆",
	"河北", "山西", "辽宁", "吉林",
	"江苏", "浙江", "安徽", "福建", "江西", "山东",
	"河南", "湖北", "湖南", "广东", "海南",
	"四川", "贵州", "云南", "陕西", "甘肃", "青海",
	"广西", "西藏", "宁夏", "新疆",
}

// chinaNationwideISPPrefixes identifies nationwide ISP names that should not be treated as cities
// when they appear immediately after a leading "中国" prefix in countryRaw.
var chinaNationwideISPPrefixes = []string{
	"电信", "联通", "移动", "网通", "铁通", "广电", "教育网", "科技网", "长城宽带", "骨干网",
}

type zhCountryAlias struct {
	name string
	code string
}

var foreignCountryAliases []zhCountryAlias

func init() {
	aliases := make([]zhCountryAlias, 0, len(countryNameZHMap))
	seen := make(map[string]struct{}, len(countryNameZHMap))
	for code, name := range countryNameZHMap {
		if code == "CN" || code == "HK" || code == "MO" || code == "TW" || code == "UK" {
			continue
		}
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		aliases = append(aliases, zhCountryAlias{name: name, code: code})
	}
	sort.Slice(aliases, func(i, j int) bool {
		if len(aliases[i].name) != len(aliases[j].name) {
			return len(aliases[i].name) > len(aliases[j].name)
		}
		return aliases[i].name < aliases[j].name
	})
	foreignCountryAliases = aliases
}

// cleanQQWryText removes CZ88.NET watermark tokens and collapses redundant whitespace.
func cleanQQWryText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Strip case-insensitive "CZ88.NET" occurrences without regex overhead.
	var sb strings.Builder
	sb.Grow(len(s))
	const marker = "CZ88.NET"
	for i := 0; i < len(s); {
		if (s[i] == 'C' || s[i] == 'c') && i+len(marker) <= len(s) && strings.EqualFold(s[i:i+len(marker)], marker) {
			i += len(marker)
			continue
		}
		sb.WriteByte(s[i])
		i++
	}
	fields := strings.Fields(sb.String())
	return strings.Join(fields, " ")
}

func trimLocationSeparators(s string) string {
	return strings.TrimLeft(s, " \t-–—·•/|\\,:;")
}

// formatQQWrySubRegion normalizes metowolf/qqwry.dat en-dash/em-dash hierarchies
// (e.g. "广东–广州–番禺区" -> "广东 广州 番禺区", "北京–北京" -> "北京",
// "上海–上海–青浦区" -> "上海 青浦区") while leaving classic unseparated strings untouched.
func formatQQWrySubRegion(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || !strings.ContainsAny(s, "–—") {
		return s
	}
	rawParts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '–' || r == '—'
	})
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if len(parts) > 0 && parts[len(parts)-1] == p {
			continue
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " ")
}

// parseQQWryLocation parses raw QQWry country and area fields into normalized country code,
// Chinese country name, detailed city/province string, ISP/organization string, and whether
// the entry represents China (CN, HK, MO, TW).
func parseQQWryLocation(countryRaw, areaRaw string) (countryCode, countryName, city, org string, isChinaRegion bool) {
	country := cleanQQWryText(countryRaw)
	area := cleanQQWryText(areaRaw)
	org = area

	if country == "" {
		return "", "", "", org, false
	}

	// Recognize Hong Kong, Macau, and Taiwan first (including optional leading "中国").
	if rest, matched := stripRegionPrefix(country, "中国香港", "香港"); matched {
		city = formatSpecialRegionCity("香港", rest)
		return "HK", "香港", city, org, true
	}
	if rest, matched := stripRegionPrefix(country, "中国澳门", "澳门"); matched {
		city = formatSpecialRegionCity("澳门", rest)
		return "MO", "澳门", city, org, true
	}
	if rest, matched := stripRegionPrefix(country, "中国台湾", "台湾"); matched {
		city = formatTaiwanCity(rest)
		return "TW", "台湾", city, org, true
	}

	// Recognize all 31 mainland China provinces, municipalities, and autonomous regions.
	for _, prov := range chinaMainlandProvinces {
		if strings.HasPrefix(country, prov) {
			return "CN", "中国", formatQQWrySubRegion(country), org, true
		}
	}

	// Recognize leading "中国" prefix (e.g. "中国–广东–深圳", "中国广东省深圳市", "中国电信").
	if strings.HasPrefix(country, "中国") {
		rest := trimLocationSeparators(strings.TrimPrefix(country, "中国"))
		if rest == "" {
			return "CN", "中国", "", org, true
		}
		// Check if rest is a nationwide ISP name rather than a geographic region.
		for _, isp := range chinaNationwideISPPrefixes {
			if strings.HasPrefix(rest, isp) {
				if org == "" {
					org = country
				}
				return "CN", "中国", "", org, true
			}
		}
		// Re-check HK/MO/TW if separated by punctuation like "中国–香港".
		if sub, matched := stripRegionPrefix(rest, "香港"); matched {
			return "HK", "香港", formatSpecialRegionCity("香港", sub), org, true
		}
		if sub, matched := stripRegionPrefix(rest, "澳门"); matched {
			return "MO", "澳门", formatSpecialRegionCity("澳门", sub), org, true
		}
		if sub, matched := stripRegionPrefix(rest, "台湾"); matched {
			return "TW", "台湾", formatTaiwanCity(sub), org, true
		}
		return "CN", "中国", formatQQWrySubRegion(rest), org, true
	}

	// Graceful foreign country matching against Chinese country names (longest prefix first).
	for _, alias := range foreignCountryAliases {
		if strings.HasPrefix(country, alias.name) {
			rest := trimLocationSeparators(strings.TrimPrefix(country, alias.name))
			return alias.code, alias.name, formatQQWrySubRegion(rest), org, false
		}
	}

	// Unknown non-China region string.
	return "", country, "", org, false
}

func stripRegionPrefix(s string, prefixes ...string) (string, bool) {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return trimLocationSeparators(strings.TrimPrefix(s, p)), true
		}
	}
	return "", false
}

func formatSpecialRegionCity(base, rest string) string {
	rest = strings.TrimPrefix(rest, "特别行政区")
	rest = formatQQWrySubRegion(trimLocationSeparators(rest))
	if rest == "" || rest == base {
		return base
	}
	if strings.Contains(rest, " ") {
		return base + " " + rest
	}
	return base + rest
}

func formatTaiwanCity(rest string) string {
	rest = strings.TrimPrefix(rest, "省")
	rest = strings.TrimPrefix(rest, "地区")
	rest = formatQQWrySubRegion(trimLocationSeparators(rest))
	if rest == "" || rest == "台湾" {
		return "台湾"
	}
	if strings.Contains(rest, " ") {
		return "台湾 " + rest
	}
	return "台湾" + rest
}
