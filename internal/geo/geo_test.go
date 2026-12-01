package geo

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestIdentifyCarrier(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		asn  uint
		org  string
		want string
	}{
		{"CN2 prefix 59.43", "59.43.130.1", 0, "", "CN2 GIA/GT"},
		{"CN2 prefix overrides ASN4134", "59.43.80.10", 4134, "CHINANET", "CN2 GIA/GT"},
		{"CN2 ASN4809", "203.1.2.3", 4809, "", "CN2 GIA/GT"},
		{"Unicom 9929", "218.105.1.1", 9929, "", "联通 9929"},
		{"Unicom 10099", "203.1.2.4", 10099, "China Unicom Global", "联通 9929"},
		{"Mobile CMIN2", "183.1.2.3", 58807, "", "移动 CMIN2"},
		{"Telecom 163", "202.97.33.1", 4134, "", "电信 163"},
		{"Unicom 169", "219.158.3.1", 4837, "", "联通 169"},
		{"Mobile CMNET", "221.183.10.1", 9808, "", "移动 CMNET"},
		{"CMI", "223.120.2.1", 58453, "", "CMI"},
		{"NTT", "129.250.2.1", 2914, "", "NTT"},
		{"IIJ", "202.232.2.1", 2497, "", "IIJ"},
		{"SoftBank", "126.1.2.3", 17676, "", "SoftBank"},
		{"PCCW", "63.218.1.1", 3491, "", "PCCW"},
		{"Cloudflare", "1.1.1.1", 13335, "", "Cloudflare"},
		{"AWS", "52.1.2.3", 16509, "", "AWS"},
		{"GCP ASN", "34.64.1.1", 396982, "", "GCP"},
		{"GCP Org", "34.64.1.1", 0, "Google Cloud", "GCP"},
		{"Org heuristic fallback", "8.9.10.11", 0, "Hurricane Electric LLC", "HE"},
		{"Private IP returns empty", "10.0.0.1", 4809, "CN2", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := IdentifyCarrier(tc.ip, tc.asn, tc.org)
			if got != tc.want {
				t.Fatalf("IdentifyCarrier(%q, %d, %q) = %q, want %q", tc.ip, tc.asn, tc.org, got, tc.want)
			}
		})
	}
}

func TestCountryNameZH(t *testing.T) {
	cases := map[string]string{
		"HK": "香港",
		"us": "美国",
		"JP": "日本",
		"SG": "新加坡",
		"TW": "台湾",
		"GB": "英国",
		"UK": "英国",
		"DE": "德国",
		"KR": "韩国",
		"CN": "中国",
		"":   "",
		"XX": "XX",
	}
	for code, want := range cases {
		if got := CountryNameZH(code); got != want {
			t.Errorf("CountryNameZH(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestResolverFallbackAndPrivateIPs(t *testing.T) {
	dir := t.TempDir()
	r, err := NewResolver(dir, "", "")
	if err != nil {
		t.Fatalf("NewResolver failed: %v", err)
	}
	defer r.Close()

	st := r.Status()
	if !st.UsingFallback {
		t.Fatalf("expected UsingFallback=true when no MMDB present")
	}
	if st.CountryLoaded || st.ASNLoaded {
		t.Fatalf("expected neither DB loaded, got country=%v asn=%v", st.CountryLoaded, st.ASNLoaded)
	}

	privIPs := []string{
		"10.0.0.1",
		"172.16.5.4",
		"192.168.1.1",
		"100.64.0.1",
		"127.0.0.1",
		"169.254.1.1",
		"::1",
		"fe80::1",
		"fc00::1234",
		"::ffff:10.1.2.3",
	}
	for _, ip := range privIPs {
		info := r.LookupIP(ip)
		if !info.IsPrivate {
			t.Errorf("LookupIP(%q).IsPrivate = false, want true", ip)
		}
		if info.CountryCode != "" {
			t.Errorf("LookupIP(%q).CountryCode = %q, want empty for private IP", ip, info.CountryCode)
		}
	}

	cn2 := r.LookupIP("59.43.80.1")
	if cn2.IsPrivate || cn2.CountryCode != "CN" || cn2.ASN != 4809 || cn2.CarrierTag != "CN2 GIA/GT" {
		t.Fatalf("unexpected CN2 fallback info: %+v", cn2)
	}

	cf := r.LookupIP("1.1.1.1")
	if cf.CountryCode != "US" || cf.CountryName != "美国" || cf.ASN != 13335 || cf.CarrierTag != "Cloudflare" {
		t.Fatalf("unexpected Cloudflare fallback info: %+v", cf)
	}

	gcp := r.LookupIP("34.64.10.20")
	if gcp.CountryCode != "US" || gcp.ASN != 396982 || gcp.CarrierTag != "GCP" {
		t.Fatalf("unexpected GCP fallback info: %+v", gcp)
	}
}

func TestResolverMMDBImportHotReloadAndDownload(t *testing.T) {
	dir := t.TempDir()
	r, err := NewResolver(dir, "", "")
	if err != nil {
		t.Fatalf("NewResolver failed: %v", err)
	}
	defer r.Close()

	countryBytes := buildMinimalGeoLite2CountryMMDB("JP", "日本", "Japan", "Tokyo")
	metaCountryBytes := buildMinimalMetaGeoIPMMDB([]string{"private", "HK"})
	asnBytes := buildMinimalGeoLite2ASNMMDB(2914, "NTT America, Inc.")

	// 1. Corrupt MMDB rejected
	badFile := filepath.Join(t.TempDir(), "bad.mmdb")
	if err := os.WriteFile(badFile, []byte("not a valid mmdb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ImportDatabase("country", badFile); err == nil {
		t.Fatalf("expected error importing corrupt MMDB")
	}

	// 2. Import via file and via io.Reader
	srcCountry := filepath.Join(t.TempDir(), "source-country.mmdb")
	if err := os.WriteFile(srcCountry, countryBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := r.ImportDatabase("country", srcCountry)
	if err != nil {
		t.Fatalf("ImportDatabase(country) failed: %v", err)
	}
	if !st.CountryLoaded || !st.UsingFallback {
		t.Fatalf("expected CountryLoaded=true, UsingFallback=true, got %+v", st)
	}

	st, err = r.ImportDatabaseReader("asn", bytes.NewReader(asnBytes))
	if err != nil {
		t.Fatalf("ImportDatabaseReader(asn) failed: %v", err)
	}
	if !st.CountryLoaded || !st.ASNLoaded || st.UsingFallback {
		t.Fatalf("expected both DBs loaded and UsingFallback=false, got %+v", st)
	}

	info := r.LookupIP("198.51.101.42")
	if info.CountryCode != "JP" || info.CountryName != "日本" || info.City != "Tokyo" {
		t.Fatalf("expected MMDB country JP/日本/Tokyo, got %+v", info)
	}
	if info.ASN != 2914 || info.Org != "NTT America, Inc." || info.CarrierTag != "NTT" {
		t.Fatalf("expected MMDB ASN 2914/NTT, got %+v", info)
	}

	// 3. DownloadDatabases with mirror fallback and hot-reload
	qqwryBytes := buildSyntheticQQWryForTest(t, []qqwryTestEntry{
		{startIP: [4]byte{114, 114, 114, 0}, endIP: [4]byte{114, 114, 114, 255}, country: "江苏省南京市", area: "电信"},
		{startIP: [4]byte{255, 255, 255, 0}, endIP: [4]byte{255, 255, 255, 255}, country: "纯真网络", area: "2026年04月01日IP数据"},
	})
	var hits atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits.Add(1)
		switch req.URL.Path {
		case "/fail":
			w.WriteHeader(http.StatusInternalServerError)
		case "/corrupt":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("corrupt mmdb payload"))
		case "/meta-country.mmdb":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(metaCountryBytes)
		case "/asn.mmdb":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(asnBytes)
		case "/qqwry.dat":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(qqwryBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	r.httpClient = &http.Client{Transport: handlerRoundTripper(handler)}
	r.countryMirrors = []string{"https://mirror.test/fail", "https://mirror.test/corrupt", "https://mirror.test/meta-country.mmdb"}
	r.asnMirrors = []string{"https://mirror.test/fail", "https://mirror.test/asn.mmdb"}
	r.qqwryMirrors = []string{"https://mirror.test/fail", "https://mirror.test/corrupt", "https://mirror.test/qqwry.dat"}

	var progressCount int
	st, err = r.DownloadDatabases(context.Background(), func(p DownloadProgress) {
		progressCount++
	})
	if err != nil {
		t.Fatalf("DownloadDatabases failed: %v", err)
	}
	if progressCount == 0 {
		t.Fatalf("expected progress callbacks during DownloadDatabases")
	}
	if !st.CountryLoaded || !st.ASNLoaded || !st.QQWryLoaded || st.UsingFallback {
		t.Fatalf("unexpected status after download: %+v", st)
	}

	reloaded := r.LookupIP("198.51.101.42")
	if reloaded.CountryCode != "HK" || reloaded.CountryName != "香港" {
		t.Fatalf("expected hot-reloaded Meta-geoip0 HK/香港, got %+v", reloaded)
	}
	if hits.Load() != 8 {
		t.Errorf("expected 8 mirror requests (3 country + 2 asn + 3 qqwry), got %d", hits.Load())
	}
}

type handlerRoundTripper http.HandlerFunc

func (fn handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	fn(rec, req)
	return rec.Result(), nil
}

func buildMinimalMMDB(dbType string, dataRecord []byte) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x00, 0x00, 0x11, 0x00, 0x00, 0x11})
	buf.Write(make([]byte, 16))
	buf.Write(dataRecord)
	buf.Write([]byte("\xab\xcd\xefMaxMind.com"))
	buf.Write(mmdbMapHeader(7))
	buf.Write(mmdbString("binary_format_major_version"))
	buf.Write(mmdbUint16(2))
	buf.Write(mmdbString("binary_format_minor_version"))
	buf.Write(mmdbUint16(0))
	buf.Write(mmdbString("build_epoch"))
	buf.Write(mmdbUint64(1700000000))
	buf.Write(mmdbString("database_type"))
	buf.Write(mmdbString(dbType))
	buf.Write(mmdbString("ip_version"))
	buf.Write(mmdbUint16(6))
	buf.Write(mmdbString("node_count"))
	buf.Write(mmdbUint32(1))
	buf.Write(mmdbString("record_size"))
	buf.Write(mmdbUint16(24))
	return buf.Bytes()
}

func buildMinimalGeoLite2CountryMMDB(isoCode, zhName, enName, cityEN string) []byte {
	var rec bytes.Buffer
	rec.Write(mmdbMapHeader(2))
	rec.Write(mmdbString("country"))
	rec.Write(mmdbMapHeader(2))
	rec.Write(mmdbString("iso_code"))
	rec.Write(mmdbString(isoCode))
	rec.Write(mmdbString("names"))
	rec.Write(mmdbMapHeader(2))
	rec.Write(mmdbString("zh-CN"))
	rec.Write(mmdbString(zhName))
	rec.Write(mmdbString("en"))
	rec.Write(mmdbString(enName))
	rec.Write(mmdbString("city"))
	rec.Write(mmdbMapHeader(1))
	rec.Write(mmdbString("names"))
	rec.Write(mmdbMapHeader(1))
	rec.Write(mmdbString("en"))
	rec.Write(mmdbString(cityEN))
	return buildMinimalMMDB("GeoLite2-Country", rec.Bytes())
}

func buildMinimalMetaGeoIPMMDB(tags []string) []byte {
	var rec bytes.Buffer
	rec.WriteByte(byte(len(tags)))
	rec.WriteByte(4)
	for _, tag := range tags {
		rec.Write(mmdbString(tag))
	}
	return buildMinimalMMDB("Meta-geoip0", rec.Bytes())
}

func buildMinimalGeoLite2ASNMMDB(asn uint32, org string) []byte {
	var rec bytes.Buffer
	rec.Write(mmdbMapHeader(2))
	rec.Write(mmdbString("autonomous_system_number"))
	rec.Write(mmdbUint32(asn))
	rec.Write(mmdbString("autonomous_system_organization"))
	rec.Write(mmdbString(org))
	return buildMinimalMMDB("GeoLite2-ASN", rec.Bytes())
}

func mmdbMapHeader(pairs int) []byte {
	return []byte{byte((7 << 5) | pairs)}
}

func mmdbString(s string) []byte {
	b := []byte(s)
	if len(b) < 29 {
		return append([]byte{byte((2 << 5) | len(b))}, b...)
	}
	return append([]byte{byte((2 << 5) | 29), byte(len(b) - 29)}, b...)
}

func mmdbUint16(v uint16) []byte {
	if v == 0 {
		return []byte{byte(5 << 5)}
	}
	var tmp [2]byte
	binary.BigEndian.PutUint16(tmp[:], v)
	if tmp[0] == 0 {
		return []byte{byte((5 << 5) | 1), tmp[1]}
	}
	return []byte{byte((5 << 5) | 2), tmp[0], tmp[1]}
}

func mmdbUint32(v uint32) []byte {
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], v)
	start := 0
	for start < 4 && tmp[start] == 0 {
		start++
	}
	payload := tmp[start:]
	return append([]byte{byte((6 << 5) | len(payload))}, payload...)
}

func mmdbUint64(v uint64) []byte {
	var tmp [8]byte
	binary.BigEndian.PutUint64(tmp[:], v)
	start := 0
	for start < 8 && tmp[start] == 0 {
		start++
	}
	payload := tmp[start:]
	return append([]byte{byte(len(payload)), 2}, payload...)
}
