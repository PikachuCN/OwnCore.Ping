package geo

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// encodeGBKForTest reverses gbkToUTF16 so tests can synthesize authentic GBK-encoded qqwry.dat binaries
// with zero external dependencies.
var (
	reverseGBKOnce sync.Once
	reverseGBKMap  map[rune][2]byte
)

func encodeGBKForTest(t *testing.T, s string) []byte {
	t.Helper()
	reverseGBKOnce.Do(func() {
		reverseGBKMap = make(map[rune][2]byte, 22000)
		for hi := 0x81; hi <= 0xFE; hi++ {
			for lo := 0x40; lo <= 0xFE; lo++ {
				u := gbkToUTF16[(hi-0x81)*191+(lo-0x40)]
				if u != 0 {
					r := rune(u)
					if _, exists := reverseGBKMap[r]; !exists {
						reverseGBKMap[r] = [2]byte{byte(hi), byte(lo)}
					}
				}
			}
		}
	})

	out := make([]byte, 0, len(s)*2)
	for _, r := range s {
		if r < 0x80 {
			out = append(out, byte(r))
			continue
		}
		if r == 0x20ac {
			out = append(out, 0x80)
			continue
		}
		pair, ok := reverseGBKMap[r]
		if !ok {
			t.Fatalf("rune %U (%q) not found in GBK table", r, r)
		}
		out = append(out, pair[0], pair[1])
	}
	return out
}

type qqwryTestMode int

const (
	qqwryModePlain qqwryTestMode = iota
	qqwryMode1Plain
	qqwryMode2
	qqwryMode1Then2
	qqwryMode2WithAreaRedirect
	qqwryMode2WithZeroArea
)

type qqwryTestEntry struct {
	startIP [4]byte
	endIP   [4]byte
	country string
	area    string
	mode    qqwryTestMode
}

func appendUint24LE(buf *bytes.Buffer, v uint32) {
	buf.WriteByte(byte(v & 0xFF))
	buf.WriteByte(byte((v >> 8) & 0xFF))
	buf.WriteByte(byte((v >> 16) & 0xFF))
}

func appendUint32LE(buf *bytes.Buffer, v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	buf.Write(b[:])
}

// buildSyntheticQQWryForTest constructs a valid little-endian qqwry.dat binary exercising
// plain records as well as Mode 1, Mode 2, nested Mode 1->Mode 2, and area redirection.
func buildSyntheticQQWryForTest(t *testing.T, entries []qqwryTestEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	// Reserve 8-byte header.
	buf.Write(make([]byte, 8))

	recordOffsets := make([]uint32, len(entries))
	for i, e := range entries {
		cBytes := append(encodeGBKForTest(t, e.country), 0x00)
		aBytes := append(encodeGBKForTest(t, e.area), 0x00)
		endIPNum := binary.BigEndian.Uint32(e.endIP[:])

		switch e.mode {
		case qqwryModePlain:
			recordOffsets[i] = uint32(buf.Len())
			appendUint32LE(&buf, endIPNum)
			buf.Write(cBytes)
			buf.Write(aBytes)

		case qqwryMode1Plain:
			targetOff := uint32(buf.Len())
			buf.Write(cBytes)
			buf.Write(aBytes)

			recordOffsets[i] = uint32(buf.Len())
			appendUint32LE(&buf, endIPNum)
			buf.WriteByte(0x01)
			appendUint24LE(&buf, targetOff)

		case qqwryMode2:
			countryOff := uint32(buf.Len())
			buf.Write(cBytes)

			recordOffsets[i] = uint32(buf.Len())
			appendUint32LE(&buf, endIPNum)
			buf.WriteByte(0x02)
			appendUint24LE(&buf, countryOff)
			buf.Write(aBytes)

		case qqwryMode1Then2:
			countryOff := uint32(buf.Len())
			buf.Write(cBytes)

			midOff := uint32(buf.Len())
			buf.WriteByte(0x02)
			appendUint24LE(&buf, countryOff)
			buf.Write(aBytes)

			recordOffsets[i] = uint32(buf.Len())
			appendUint32LE(&buf, endIPNum)
			buf.WriteByte(0x01)
			appendUint24LE(&buf, midOff)

		case qqwryMode2WithAreaRedirect:
			countryOff := uint32(buf.Len())
			buf.Write(cBytes)
			areaOff := uint32(buf.Len())
			buf.Write(aBytes)

			recordOffsets[i] = uint32(buf.Len())
			appendUint32LE(&buf, endIPNum)
			buf.WriteByte(0x02)
			appendUint24LE(&buf, countryOff)
			buf.WriteByte(0x02)
			appendUint24LE(&buf, areaOff)

		case qqwryMode2WithZeroArea:
			countryOff := uint32(buf.Len())
			buf.Write(cBytes)

			recordOffsets[i] = uint32(buf.Len())
			appendUint32LE(&buf, endIPNum)
			buf.WriteByte(0x02)
			appendUint24LE(&buf, countryOff)
			buf.WriteByte(0x02)
			appendUint24LE(&buf, 0)
		}
	}

	firstIndex := uint32(buf.Len())
	for i, e := range entries {
		startIPNum := binary.BigEndian.Uint32(e.startIP[:])
		appendUint32LE(&buf, startIPNum)
		appendUint24LE(&buf, recordOffsets[i])
	}
	lastIndex := firstIndex + uint32((len(entries)-1)*7)

	out := buf.Bytes()
	binary.LittleEndian.PutUint32(out[0:4], firstIndex)
	binary.LittleEndian.PutUint32(out[4:8], lastIndex)
	return out
}

func TestDecodeGBK(t *testing.T) {
	// Verify explicit GBK byte sequences from CP936 standard.
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"empty", nil, ""},
		{"pure ASCII", []byte("CZ88.NET 2026-04-01"), "CZ88.NET 2026-04-01"},
		{"euro sign 0x80", []byte{'E', 'U', 'R', ' ', 0x80}, "EUR €"},
		{"中国", []byte{0xD6, 0xD0, 0xB9, 0xFA}, "中国"},
		{"广东省深圳市", []byte{0xB9, 0xE3, 0xB6, 0xAB, 0xCA, 0xA1, 0xC9, 0xEE, 0xDB, 0xDA, 0xCA, 0xD0}, "广东省深圳市"},
		{"浙江省杭州市", []byte{0xD5, 0xE3, 0xBD, 0xAD, 0xCA, 0xA1, 0xBA, 0xBC, 0xD6, 0xDD, 0xCA, 0xD0}, "浙江省杭州市"},
		{"电信联通移动教育网纯真网络", []byte{
			0xB5, 0xE7, 0xD0, 0xC5, // 电信
			0xC1, 0xAA, 0xCD, 0xA8, // 联通
			0xD2, 0xC6, 0xB6, 0xAF, // 移动
			0xBD, 0xCC, 0xD3, 0xFD, 0xCD, 0xF8, // 教育网
			0xB4, 0xBF, 0xD5, 0xE6, 0xCD, 0xF8, 0xC2, 0xE7, // 纯真网络
		}, "电信联通移动教育网纯真网络"},
		{"mixed ASCII and Chinese", append([]byte("IP "), []byte{0xB1, 0xB1, 0xBE, 0xA9, 0xCA, 0xD0}...), "IP 北京市"},
		{"truncated trailing lead byte does not panic", []byte{'A', 0xB9, 0xE3, 0xD6}, "A广"},
		{"invalid bytes skipped safely", []byte{0xFF, 'O', 'K', 0x81, 0x7F, '!'}, "OK\x7f!"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := decodeGBK(tc.raw)
			if got != tc.want {
				t.Fatalf("decodeGBK(%x) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestQQWryBinaryParserModesAndVersion(t *testing.T) {
	raw := buildSyntheticQQWryForTest(t, []qqwryTestEntry{
		{
			startIP: [4]byte{1, 1, 1, 0},
			endIP:   [4]byte{1, 1, 1, 255},
			country: "美国 加利福尼亚州",
			area:    "Cloudflare",
			mode:    qqwryModePlain,
		},
		{
			startIP: [4]byte{36, 110, 0, 0},
			endIP:   [4]byte{36, 110, 255, 255},
			country: "北京市海淀区",
			area:    "电信",
			mode:    qqwryMode1Plain,
		},
		{
			startIP: [4]byte{114, 114, 114, 0},
			endIP:   [4]byte{114, 114, 114, 255},
			country: "江苏省南京市",
			area:    "电信",
			mode:    qqwryMode2,
		},
		{
			startIP: [4]byte{119, 29, 29, 0},
			endIP:   [4]byte{119, 29, 29, 255},
			country: "中国广东省深圳市",
			area:    "腾讯云",
			mode:    qqwryMode1Then2,
		},
		{
			startIP: [4]byte{223, 5, 5, 0},
			endIP:   [4]byte{223, 5, 5, 255},
			country: "浙江省杭州市",
			area:    "阿里云",
			mode:    qqwryMode2WithAreaRedirect,
		},
		{
			startIP: [4]byte{223, 6, 6, 0},
			endIP:   [4]byte{223, 6, 6, 255},
			country: "香港",
			area:    "",
			mode:    qqwryMode2WithZeroArea,
		},
		{
			startIP: [4]byte{255, 255, 255, 0},
			endIP:   [4]byte{255, 255, 255, 255},
			country: "纯真网络 CZ88.NET",
			area:    "2026年04月01日IP数据 CZ88.NET",
			mode:    qqwryModePlain,
		},
	})

	db, err := ParseQQWry(raw)
	if err != nil {
		t.Fatalf("ParseQQWry failed: %v", err)
	}
	if db.RecordCount() != 7 {
		t.Fatalf("RecordCount() = %d, want 7", db.RecordCount())
	}
	if db.Version() != "纯真网络 2026年04月01日IP数据" {
		t.Fatalf("Version() = %q, want %q", db.Version(), "纯真网络 2026年04月01日IP数据")
	}

	lookups := []struct {
		ip          [4]byte
		wantCountry string
		wantArea    string
		wantOK      bool
	}{
		{[4]byte{1, 1, 1, 1}, "美国 加利福尼亚州", "Cloudflare", true},
		{[4]byte{36, 110, 12, 34}, "北京市海淀区", "电信", true},
		{[4]byte{114, 114, 114, 114}, "江苏省南京市", "电信", true},
		{[4]byte{119, 29, 29, 29}, "中国广东省深圳市", "腾讯云", true},
		{[4]byte{223, 5, 5, 5}, "浙江省杭州市", "阿里云", true},
		{[4]byte{223, 6, 6, 6}, "香港", "", true},
		// Gap IP not covered by any range
		{[4]byte{50, 50, 50, 50}, "", "", false},
	}

	for _, tc := range lookups {
		c, a, ok := db.LookupIPv4(tc.ip)
		if ok != tc.wantOK || c != tc.wantCountry || a != tc.wantArea {
			t.Errorf("LookupIPv4(%v) = (%q, %q, %v), want (%q, %q, %v)", tc.ip, c, a, ok, tc.wantCountry, tc.wantArea, tc.wantOK)
		}
	}
}

func TestQQWryMalformedInputsNeverPanic(t *testing.T) {
	// 1. Too small / bad header alignment / out-of-bounds lastIndex
	badPayloads := [][]byte{
		nil,
		[]byte("short"),
		make([]byte, 14),
		// firstIndex < 8
		{0, 0, 0, 0, 7, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		// lastIndex < firstIndex
		{20, 0, 0, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		// unaligned index span (lastIndex - firstIndex = 3)
		{8, 0, 0, 0, 11, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		// lastIndex beyond EOF
		{8, 0, 0, 0, 100, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	}
	for idx, payload := range badPayloads {
		if _, err := ParseQQWry(payload); err == nil {
			t.Errorf("case %d: expected ParseQQWry error for malformed header", idx)
		}
	}

	// 2. Cyclic Mode 1 redirect must terminate safely without stack overflow or panic.
	var cyclic bytes.Buffer
	cyclic.Write(make([]byte, 8)) // header
	recOff := uint32(cyclic.Len())
	appendUint32LE(&cyclic, 0xFFFFFFFF) // endIP
	// Mode 1 pointing back to itself (recOff + 4)
	cyclic.WriteByte(0x01)
	appendUint24LE(&cyclic, recOff+4)
	firstIdx := uint32(cyclic.Len())
	appendUint32LE(&cyclic, 0x00000000) // startIP
	appendUint24LE(&cyclic, recOff)

	out := cyclic.Bytes()
	binary.LittleEndian.PutUint32(out[0:4], firstIdx)
	binary.LittleEndian.PutUint32(out[4:8], firstIdx)

	db, err := ParseQQWry(out)
	if err != nil {
		t.Fatalf("ParseQQWry on structurally valid cyclic payload failed: %v", err)
	}
	c, a, ok := db.LookupIPv4([4]byte{1, 2, 3, 4})
	if !ok || c != "" || a != "" {
		t.Fatalf("cyclic redirect expected empty strings with ok=true, got (%q, %q, %v)", c, a, ok)
	}
}

func TestParseQQWryLocation(t *testing.T) {
	cases := []struct {
		countryRaw string
		areaRaw    string
		wantCode   string
		wantName   string
		wantCity   string
		wantOrg    string
		wantChina  bool
	}{
		{"广东省深圳市", "电信", "CN", "中国", "广东省深圳市", "电信", true},
		{"中国广东省深圳市", "腾讯云 CZ88.NET", "CN", "中国", "广东省深圳市", "腾讯云", true},
		{"北京市海淀区", "联通", "CN", "中国", "北京市海淀区", "联通", true},
		{"浙江省杭州市", "阿里云", "CN", "中国", "浙江省杭州市", "阿里云", true},
		{"内蒙古自治区呼和浩特市", "移动", "CN", "中国", "内蒙古自治区呼和浩特市", "移动", true},
		{"新疆维吾尔自治区乌鲁木齐市", "电信", "CN", "中国", "新疆维吾尔自治区乌鲁木齐市", "电信", true},
		{"黑龙江省哈尔滨市", "联通", "CN", "中国", "黑龙江省哈尔滨市", "联通", true},
		{"中国", "教育网", "CN", "中国", "", "教育网", true},
		{"中国电信", "CZ88.NET", "CN", "中国", "", "中国电信", true},
		{"香港", "电讯盈科", "HK", "香港", "香港", "电讯盈科", true},
		{"中国香港", "阿里云", "HK", "香港", "香港", "阿里云", true},
		{"香港特别行政区", "PCCW", "HK", "香港", "香港", "PCCW", true},
		{"澳门", "澳门电讯", "MO", "澳门", "澳门", "澳门电讯", true},
		{"台湾省台北市", "中华电信", "TW", "台湾", "台湾台北市", "中华电信", true},
		{"中国台湾", "中华电信", "TW", "台湾", "台湾", "中华电信", true},
		// metowolf/qqwry.dat CZDB->DAT en-dash hierarchy formats
		{"中国–江苏–南京", "南京信风网络科技有限公司GreatbitDNS服务器", "CN", "中国", "江苏 南京", "南京信风网络科技有限公司GreatbitDNS服务器", true},
		{"中国–广东–广州–番禺区", "电信", "CN", "中国", "广东 广州 番禺区", "电信", true},
		{"中国–北京–北京", "华为云", "CN", "中国", "北京", "华为云", true},
		{"中国–上海–上海–青浦区", "电信", "CN", "中国", "上海 青浦区", "电信", true},
		{"中国–天津–天津–滨海新区", "联通", "CN", "中国", "天津 滨海新区", "联通", true},
		{"中国–重庆–重庆–永川区", "联通", "CN", "中国", "重庆 永川区", "联通", true},
		{"中国–内蒙古–赤峰–巴林左旗", "联通", "CN", "中国", "内蒙古 赤峰 巴林左旗", "联通", true},
		{"中国–香港", "UCloud", "HK", "香港", "香港", "UCloud", true},
		{"中国–澳门", "澳门电讯", "MO", "澳门", "澳门", "澳门电讯", true},
		{"中国–台湾–彰化县", "Google云计算数据中心", "TW", "台湾", "台湾彰化县", "Google云计算数据中心", true},
		{"美国–加利福尼亚州–圣克拉拉–山景城", "谷歌公司DNS服务器", "US", "美国", "加利福尼亚州 圣克拉拉 山景城", "谷歌公司DNS服务器", false},
		{"日本–东京都", "Amazon", "JP", "日本", "东京都", "Amazon", false},
		{"美国 加利福尼亚州", "Cloudflare", "US", "美国", "加利福尼亚州", "Cloudflare", false},
		{"日本 东京都", "NTT", "JP", "日本", "东京都", "NTT", false},
		{"印度尼西亚 雅加达", "Telkom", "ID", "印度尼西亚", "雅加达", "Telkom", false},
		{"拉丁美洲", "CZ88.NET", "", "拉丁美洲", "", "", false},
	}

	for _, tc := range cases {
		code, name, city, org, isCN := parseQQWryLocation(tc.countryRaw, tc.areaRaw)
		if code != tc.wantCode || name != tc.wantName || city != tc.wantCity || org != tc.wantOrg || isCN != tc.wantChina {
			t.Errorf("parseQQWryLocation(%q, %q) = (%q, %q, %q, %q, %v), want (%q, %q, %q, %q, %v)",
				tc.countryRaw, tc.areaRaw, code, name, city, org, isCN,
				tc.wantCode, tc.wantName, tc.wantCity, tc.wantOrg, tc.wantChina)
		}
	}
}

func TestIdentifyCarrierChineseKeywords(t *testing.T) {
	cases := []struct {
		org  string
		want string
	}{
		{"电信", "电信 163"},
		{"电信CN2", "CN2 GIA/GT"},
		{"联通", "联通 169"},
		{"联通9929", "联通 9929"},
		{"移动", "移动 CMNET"},
		{"移动CMIN2", "移动 CMIN2"},
		{"中国移动国际", "CMI"},
		{"教育网", "教育网 CERNET"},
		{"中国广电", "中国广电"},
		{"阿里云", "Alibaba Cloud"},
		{"阿里巴巴anycast公共DNS", "Alibaba Cloud"},
		{"谷歌公司DNS服务器", "Google"},
		{"腾讯云", "Tencent Cloud"},
		{"华为云", "Huawei Cloud"},
		{"中华电信", "HiNet"},
		{"电讯盈科", "PCCW"},
	}
	for _, tc := range cases {
		got := IdentifyCarrier("203.0.114.10", 0, tc.org)
		if got != tc.want {
			t.Errorf("IdentifyCarrier(org=%q) = %q, want %q", tc.org, got, tc.want)
		}
	}
}

func TestResolverQQWryMergeUploadDownloadAndHotReload(t *testing.T) {
	dir := t.TempDir()
	r, err := NewResolver(dir, "", "")
	if err != nil {
		t.Fatalf("NewResolver failed: %v", err)
	}
	defer r.Close()

	// 1. Load Country MMDB (generic CN with English city "Shenzhen") + ASN MMDB (unknown org without carrier tag).
	cnMMDB := buildMinimalGeoLite2CountryMMDB("CN", "中国", "China", "Shenzhen")
	asnMMDB := buildMinimalGeoLite2ASNMMDB(134774, "Regional Broadband Network")

	if _, err := r.ImportDatabaseReader("country", bytes.NewReader(cnMMDB)); err != nil {
		t.Fatalf("import country failed: %v", err)
	}
	if _, err := r.ImportDatabaseReader("asn", bytes.NewReader(asnMMDB)); err != nil {
		t.Fatalf("import asn failed: %v", err)
	}

	// 2. Corrupt QQWry upload must be rejected.
	if _, err := r.ImportDatabaseReader("qqwry", strings.NewReader("not a valid qqwry file")); err == nil {
		t.Fatalf("expected error importing corrupt qqwry file")
	}

	// 3. Import valid QQWry via reader and check detailed domestic enrichment & carrier hint.
	qqwryV1 := buildSyntheticQQWryForTest(t, []qqwryTestEntry{
		{startIP: [4]byte{114, 114, 114, 0}, endIP: [4]byte{114, 114, 114, 255}, country: "江苏省南京市", area: "电信"},
		{startIP: [4]byte{120, 76, 0, 0}, endIP: [4]byte{120, 76, 255, 255}, country: "广东省深圳市南山区", area: "阿里云"},
		{startIP: [4]byte{183, 60, 0, 0}, endIP: [4]byte{183, 60, 255, 255}, country: "广东省广州市", area: "电信"},
		{startIP: [4]byte{255, 255, 255, 0}, endIP: [4]byte{255, 255, 255, 255}, country: "纯真网络", area: "2026年04月01日IP数据"},
	})

	st, err := r.ImportDatabaseReader("qqwry", bytes.NewReader(qqwryV1))
	if err != nil {
		t.Fatalf("ImportDatabaseReader(qqwry) failed: %v", err)
	}
	if !st.QQWryLoaded || st.QQWryRecordCount != 4 || st.QQWryVersion != "纯真网络 2026年04月01日IP数据" || st.QQWrySize <= 0 {
		t.Fatalf("unexpected QQWry status: %+v", st)
	}

	// MaxMind says CN / "Shenzhen" + ASN 134774 (no carrier tag); QQWry upgrades City to "广东省深圳市南山区" and CarrierTag to "Alibaba Cloud".
	sz := r.LookupIP("120.76.10.20")
	if sz.CountryCode != "CN" || sz.CountryName != "中国" || sz.City != "广东省深圳市南山区" {
		t.Fatalf("expected QQWry detailed Shenzhen city, got %+v", sz)
	}
	if sz.ASN != 134774 || sz.Org != "Regional Broadband Network" {
		t.Fatalf("expected ASN MMDB org preserved, got %+v", sz)
	}
	if sz.CarrierTag != "Alibaba Cloud" {
		t.Fatalf("expected QQWry org hint to resolve CarrierTag=Alibaba Cloud, got %+v", sz)
	}

	// Private IP must remain private even when QQWry is loaded.
	priv := r.LookupIP("192.168.1.10")
	if !priv.IsPrivate || priv.City != "" {
		t.Fatalf("expected private IP untouched by QQWry, got %+v", priv)
	}

	// 4. Hot-replace QQWry via DownloadDatabase("qqwry") with mirror fallback (works without file-lock on Windows).
	qqwryV2 := buildSyntheticQQWryForTest(t, []qqwryTestEntry{
		{startIP: [4]byte{114, 114, 114, 0}, endIP: [4]byte{114, 114, 114, 255}, country: "江苏省南京市鼓楼区", area: "电信"},
		{startIP: [4]byte{120, 76, 0, 0}, endIP: [4]byte{120, 76, 255, 255}, country: "浙江省杭州市余杭区", area: "阿里云"},
		{startIP: [4]byte{255, 255, 255, 0}, endIP: [4]byte{255, 255, 255, 255}, country: "纯真网络", area: "2026年05月01日IP数据"},
	})

	r.httpClient = &http.Client{
		Transport: handlerRoundTripper(func(w http.ResponseWriter, req *http.Request) {
			switch req.URL.Path {
			case "/bad":
				w.WriteHeader(http.StatusBadGateway)
			case "/corrupt":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("corrupt qqwry payload"))
			case "/qqwry_lastest.dat":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(qqwryV2)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}),
	}
	r.qqwryMirrors = []string{
		"https://mirror.test/bad",
		"https://mirror.test/corrupt",
		"https://mirror.test/qqwry_lastest.dat",
	}

	var sawProgress bool
	st, err = r.DownloadDatabase(context.Background(), "qqwry", func(p DownloadProgress) {
		sawProgress = true
	})
	if err != nil {
		t.Fatalf("DownloadDatabase(qqwry) failed: %v", err)
	}
	if !sawProgress {
		t.Fatalf("expected progress events during QQWry download")
	}
	if !st.QQWryLoaded || st.QQWryRecordCount != 3 || st.QQWryVersion != "纯真网络 2026年05月01日IP数据" {
		t.Fatalf("unexpected QQWry status after hot-reload download: %+v", st)
	}

	hz := r.LookupIP("120.76.10.20")
	if hz.City != "浙江省杭州市余杭区" {
		t.Fatalf("expected hot-reloaded city 浙江省杭州市余杭区, got %+v", hz)
	}
}

func TestResolverQQWryStandaloneAndAlternateFilename(t *testing.T) {
	dir := t.TempDir()
	qqwryRaw := buildSyntheticQQWryForTest(t, []qqwryTestEntry{
		{startIP: [4]byte{114, 114, 114, 0}, endIP: [4]byte{114, 114, 114, 255}, country: "江苏省南京市", area: "电信"},
		{startIP: [4]byte{180, 101, 0, 0}, endIP: [4]byte{180, 101, 255, 255}, country: "江苏省苏州市", area: "联通"},
		{startIP: [4]byte{203, 0, 114, 0}, endIP: [4]byte{203, 0, 114, 255}, country: "日本 东京都", area: "NTT"},
		{startIP: [4]byte{255, 255, 255, 0}, endIP: [4]byte{255, 255, 255, 255}, country: "纯真网络", area: "2026年04月01日IP数据"},
	})

	// Drop qqwry_lastest.dat (legacy alternate filename) without any MMDB files.
	altPath := filepath.Join(dir, "qqwry_lastest.dat")
	if err := os.WriteFile(altPath, qqwryRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := NewResolver(dir, "", "")
	if err != nil {
		t.Fatalf("NewResolver failed: %v", err)
	}
	defer r.Close()

	st := r.Status()
	if !st.QQWryLoaded || st.QQWryPath != altPath || st.QQWryRecordCount != 4 {
		t.Fatalf("expected qqwry_lastest.dat auto-discovered, got %+v", st)
	}

	// Domestic IP resolved cleanly without MaxMind MMDB.
	suzhou := r.LookupIP("180.101.49.12")
	if suzhou.CountryCode != "CN" || suzhou.CountryName != "中国" || suzhou.City != "江苏省苏州市" || suzhou.Org != "联通" || suzhou.CarrierTag != "联通 169" {
		t.Fatalf("unexpected standalone QQWry domestic lookup: %+v", suzhou)
	}

	// Foreign IP falls back gracefully to QQWry when Country MMDB is missing.
	tokyo := r.LookupIP("203.0.114.5")
	if tokyo.CountryCode != "JP" || tokyo.CountryName != "日本" || tokyo.City != "东京都" || tokyo.CarrierTag != "NTT" {
		t.Fatalf("unexpected standalone QQWry foreign fallback lookup: %+v", tokyo)
	}

	// ImportDatabase from file path copies to canonical qqwry.dat and reloads cleanly.
	srcFile := filepath.Join(t.TempDir(), "custom.dat")
	if err := os.WriteFile(srcFile, qqwryRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err = r.ImportDatabase("qqwry", srcFile)
	if err != nil {
		t.Fatalf("ImportDatabase(qqwry) failed: %v", err)
	}
	if !st.QQWryLoaded || filepath.Base(st.QQWryPath) != defaultQQWryFile {
		t.Fatalf("expected canonical qqwry.dat after ImportDatabase, got %+v", st)
	}
}

func TestParseQQWryAll31ProvincesRoundTrip(t *testing.T) {
	provinces := []string{
		"北京市朝阳区", "天津市和平区", "上海市浦东新区", "重庆市渝中区",
		"河北省石家庄市", "山西省太原市", "辽宁省沈阳市", "吉林省长春市", "黑龙江省哈尔滨市",
		"江苏省南京市", "浙江省杭州市", "安徽省合肥市", "福建省福州市", "江西省南昌市", "山东省济南市",
		"河南省郑州市", "湖北省武汉市", "湖南省长沙市", "广东省深圳市", "海南省海口市",
		"四川省成都市", "贵州省贵阳市", "云南省昆明市", "陕西省西安市", "甘肃省兰州市", "青海省西宁市",
		"内蒙古自治区呼和浩特市", "广西壮族自治区南宁市", "西藏自治区拉萨市", "宁夏回族自治区银川市", "新疆维吾尔自治区乌鲁木齐市",
	}
	for _, p := range provinces {
		gbk := encodeGBKForTest(t, p)
		decoded := decodeGBK(gbk)
		if decoded != p {
			t.Fatalf("GBK roundtrip mismatch: got %q, want %q", decoded, p)
		}
		code, name, city, org, isCN := parseQQWryLocation(decoded, "电信")
		if !isCN || code != "CN" || name != "中国" || city != p || org != "电信" {
			t.Errorf("parseQQWryLocation(%q) = (%q, %q, %q, %q, %v), want CN/中国/%q/电信/true", p, code, name, city, org, isCN, p)
		}
	}
}

func TestValidateQQWryFileAndConcurrentReload(t *testing.T) {
	dir := t.TempDir()
	goodRaw := buildSyntheticQQWryForTest(t, []qqwryTestEntry{
		{startIP: [4]byte{114, 114, 114, 0}, endIP: [4]byte{114, 114, 114, 255}, country: "江苏省南京市", area: "电信"},
		{startIP: [4]byte{255, 255, 255, 0}, endIP: [4]byte{255, 255, 255, 255}, country: "纯真网络", area: "2026年04月01日IP数据"},
	})
	goodPath := filepath.Join(dir, "qqwry.dat")
	if err := os.WriteFile(goodPath, goodRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateQQWryFile(goodPath); err != nil {
		t.Fatalf("ValidateQQWryFile(good) failed: %v", err)
	}

	// File missing both 114.114.114.114 and 255.255.255.0 must fail sanity validation.
	emptyLookupRaw := buildSyntheticQQWryForTest(t, []qqwryTestEntry{
		{startIP: [4]byte{1, 1, 1, 0}, endIP: [4]byte{1, 1, 1, 255}, country: "美国", area: "Cloudflare"},
	})
	emptyLookupPath := filepath.Join(dir, "missing_sanity.dat")
	if err := os.WriteFile(emptyLookupPath, emptyLookupRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ValidateQQWryFile(emptyLookupPath); err == nil {
		t.Fatalf("expected ValidateQQWryFile to reject file failing sanity lookups")
	}

	// Concurrent LookupIP and Reload must never race or panic.
	r, err := NewResolver(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				info := r.LookupIP("114.114.114.114")
				if info.CountryCode != "CN" || info.City != "江苏省南京市" {
					t.Errorf("unexpected concurrent lookup result: %+v", info)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 10; j++ {
			_ = r.Reload()
		}
	}()
	wg.Wait()
}

func TestDefaultQQWryMirrorsUseMetowolf(t *testing.T) {
	if len(defaultQQWryMirrors) == 0 {
		t.Fatal("defaultQQWryMirrors must not be empty")
	}
	const wantPrimary = "https://github.com/metowolf/qqwry.dat/releases/latest/download/qqwry.dat"
	if defaultQQWryMirrors[0] != wantPrimary {
		t.Fatalf("primary mirror = %q, want %q", defaultQQWryMirrors[0], wantPrimary)
	}
	for _, u := range defaultQQWryMirrors {
		if !strings.Contains(u, "metowolf/qqwry.dat/releases/latest/download/qqwry.dat") {
			t.Errorf("mirror %q does not target metowolf/qqwry.dat release asset", u)
		}
	}
}

func TestRealQQWryFileFromEnv(t *testing.T) {
	datPath := strings.TrimSpace(os.Getenv("OWNCORE_TEST_QQWRY_FILE"))
	if datPath == "" {
		t.Skip("set OWNCORE_TEST_QQWRY_FILE to run real qqwry.dat verification")
	}
	db, size, _, err := OpenQQWry(datPath)
	if err != nil {
		t.Fatalf("OpenQQWry(%s): %v", datPath, err)
	}
	if size <= 0 || db.RecordCount() < 100000 {
		t.Fatalf("unexpected real qqwry stats: size=%d records=%d", size, db.RecordCount())
	}
	if err := ValidateQQWryFile(datPath); err != nil {
		t.Fatalf("ValidateQQWryFile: %v", err)
	}

	dir := t.TempDir()
	raw, err := os.ReadFile(datPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, defaultQQWryFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := NewResolver(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Close()

	checks := []struct {
		ip       string
		wantCode string
		wantCity string
		wantTag  string
	}{
		{"114.114.114.114", "CN", "江苏 南京", "电信 163"},
		{"223.5.5.5", "CN", "浙江 杭州", "Alibaba Cloud"},
		{"119.29.29.29", "CN", "广东 广州", "Tencent Cloud"},
		{"180.76.76.76", "CN", "北京", "电信 163"},
		{"117.131.0.1", "CN", "上海", "移动 CMNET"},
		{"119.147.15.88", "CN", "广东 深圳", "Tencent Cloud"},
		{"47.242.185.225", "HK", "香港", "Alibaba Cloud"},
		{"104.199.160.203", "TW", "台湾彰化县", "Google"},
		{"202.175.3.8", "MO", "澳门", ""},
	}
	for _, tc := range checks {
		info := res.LookupIP(tc.ip)
		t.Logf("%-15s -> cc=%q name=%q city=%q org=%q carrier=%q",
			tc.ip, info.CountryCode, info.CountryName, info.City, info.Org, info.CarrierTag)
		if info.CountryCode != tc.wantCode || info.City != tc.wantCity {
			t.Errorf("LookupIP(%s) = cc=%q city=%q, want cc=%q city=%q",
				tc.ip, info.CountryCode, info.City, tc.wantCode, tc.wantCity)
		}
		if tc.wantTag != "" && info.CarrierTag != tc.wantTag {
			t.Errorf("LookupIP(%s) carrier = %q, want %q", tc.ip, info.CarrierTag, tc.wantTag)
		}
		if strings.ContainsAny(info.City, "–—") {
			t.Errorf("LookupIP(%s) city still contains raw dash separator: %q", tc.ip, info.City)
		}
	}
}
