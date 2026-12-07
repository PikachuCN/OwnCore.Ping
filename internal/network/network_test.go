package network

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"owncore.ping/internal/model"
)

type stubGeoResolver struct {
	byIP map[string]model.GeoInfo
}

func (s *stubGeoResolver) LookupIP(ip string) model.GeoInfo {
	if info, ok := s.byIP[ip]; ok {
		return info
	}
	return model.GeoInfo{IP: ip, IsPrivate: isPrivateIP(ip)}
}

func (s *stubGeoResolver) IdentifyCarrier(ip string, asn uint, _ string) string {
	if info, ok := s.byIP[ip]; ok && info.CarrierTag != "" {
		return info.CarrierTag
	}
	switch asn {
	case 4809:
		return "CN2 GIA"
	case 9929:
		return "联通 9929"
	case 58807:
		return "移动 CMIN2"
	case 4134:
		return "电信 163"
	case 2497:
		return "IIJ"
	default:
		return ""
	}
}

func TestExtractCountryPathAndCarriers(t *testing.T) {
	hops := []model.RouteHop{
		{TTL: 1, IP: "192.168.1.1", IsPrivate: true, CountryCode: "CN", CarrierTag: "LAN"},
		{TTL: 2, IP: "202.97.33.1", CountryCode: "cn", CarrierTag: "电信 163"},
		{TTL: 3, IP: "59.43.130.1", CountryCode: "CN", CarrierTag: "CN2 GIA"},
		{TTL: 4, Timeout: true},
		{TTL: 5, IP: "203.119.1.1", CountryCode: "HK", CarrierTag: "PCCW"},
		{TTL: 6, IP: "203.119.2.1", CountryCode: "HK"},
		{TTL: 7, IP: "210.130.1.1", CountryCode: "JP", CarrierTag: "IIJ"},
	}

	gotPath := ExtractCountryPath(hops)
	wantPath := []string{"CN", "HK", "JP"}
	if !reflect.DeepEqual(gotPath, wantPath) {
		t.Fatalf("ExtractCountryPath() = %v, want %v", gotPath, wantPath)
	}

	tags, primary := ExtractCarriers(hops)
	wantTags := []string{"电信 163", "CN2 GIA", "PCCW", "IIJ"}
	if !reflect.DeepEqual(tags, wantTags) {
		t.Fatalf("ExtractCarriers tags = %v, want %v", tags, wantTags)
	}
	if primary != "CN2 GIA" {
		t.Fatalf("ExtractCarriers primary = %q, want CN2 GIA", primary)
	}

	sig := PathSignature(gotPath, primary)
	if sig != "CN->HK->JP|CN2 GIA" {
		t.Fatalf("PathSignature = %q, want %q", sig, "CN->HK->JP|CN2 GIA")
	}
}

func TestDetectDetourOriginAware(t *testing.T) {
	tests := []struct {
		name       string
		origin     string
		path       []string
		target     string
		wantDetour bool
	}{
		{"direct CN->HK->JP", "CN", []string{"CN", "HK", "JP"}, "JP", false},
		{"direct CN->JP->US", "CN", []string{"CN", "JP", "US"}, "US", false},
		{"detour CN->US->JP", "CN", []string{"CN", "US", "JP"}, "JP", true},
		{"detour anchored by origin CN with first public hop US->SG", "CN", []string{"US", "SG"}, "SG", true},
		{"detour CN->DE->JP", "CN", []string{"CN", "DE", "JP"}, "JP", true},
		{"detour CN->US->DE", "CN", []string{"CN", "US", "DE"}, "DE", true},
		{"direct US->GB->DE from US probe", "US", []string{"US", "GB", "DE"}, "DE", false},
		{"detour US->JP->DE from US probe", "US", []string{"US", "JP", "DE"}, "DE", true},
		{"detour DE->US->FR intra-Europe", "DE", []string{"DE", "US", "FR"}, "FR", true},
		{"detour US->DE->CA intra-NA", "US", []string{"US", "DE", "CA"}, "CA", true},
		{"backtracking CN->JP->US->JP", "CN", []string{"CN", "JP", "US", "JP"}, "JP", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			detour, reason := DetectDetour(tc.origin, tc.path, tc.target)
			if detour != tc.wantDetour {
				t.Fatalf("DetectDetour(%q, %v, %q) = (%v, %q), want %v", tc.origin, tc.path, tc.target, detour, reason, tc.wantDetour)
			}
			if detour && reason == "" {
				t.Fatalf("expected non-empty detour reason")
			}
		})
	}
}

func TestEnrichTracerouteAndStabilityScore(t *testing.T) {
	geo := &stubGeoResolver{
		byIP: map[string]model.GeoInfo{
			"59.43.80.1":  {IP: "59.43.80.1", CountryCode: "CN", CountryName: "中国", ASN: 4809, CarrierTag: "CN2 GIA"},
			"154.54.1.1":  {IP: "154.54.1.1", CountryCode: "US", CountryName: "美国", ASN: 174, CarrierTag: "Cogent"},
			"210.130.1.1": {IP: "210.130.1.1", CountryCode: "JP", CountryName: "日本", ASN: 2497, CarrierTag: "IIJ"},
		},
	}
	snap := model.TracerouteSnapshot{
		ServerID:    "srv-1",
		ProbeNodeID: "probe-cn",
		ResolvedIP:  "210.130.1.1",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "192.168.1.1", RTTMs: 1.0},
			{TTL: 2, IP: "59.43.80.1", RTTMs: 18.0},
			{TTL: 3, IP: "154.54.1.1", RTTMs: 140.0},
			{TTL: 4, IP: "210.130.1.1", RTTMs: 185.0},
		},
	}

	EnrichTraceroute(&snap, "CN", geo)

	if snap.EntryCountry != "JP" || snap.EntryASN != 2497 {
		t.Fatalf("unexpected entry metadata: %+v", snap)
	}
	if !snap.Hops[0].IsPrivate {
		t.Fatalf("expected hop 1 to be private")
	}
	if !snap.IsDetour {
		t.Fatalf("expected CN->US->JP detour to be detected")
	}
	if snap.PrimaryCarrier != "CN2 GIA" {
		t.Fatalf("expected PrimaryCarrier=CN2 GIA, got %q", snap.PrimaryCarrier)
	}
	if snap.PathSignature != "CN->US->JP|CN2 GIA" {
		t.Fatalf("PathSignature = %q, want CN->US->JP|CN2 GIA", snap.PathSignature)
	}

	score, grade := ComputeStabilityScore(99.8, 35, 2.0, 0, 0, 0)
	if score < 95 || grade != model.GradeExcellent {
		t.Fatalf("ComputeStabilityScore(excellent) = (%.1f, %s)", score, grade)
	}
	poorScore, poorGrade := ComputeStabilityScore(0, 0, 0, 100, 0, 0)
	if poorScore != 0 || poorGrade != model.GradePoor {
		t.Fatalf("ComputeStabilityScore(down) = (%.1f, %s)", poorScore, poorGrade)
	}

	sampleScore, sampleGrade := ComputeSampleScore(model.ProbeSample{
		Reachable:         true,
		EffectiveMs:       30,
		EffectiveJitterMs: 1.5,
		EffectiveLossPct:  0,
	}, "CN2 GIA", []string{"CN2 GIA"}, false)
	if sampleScore < 90 || sampleGrade != model.GradeExcellent {
		t.Fatalf("ComputeSampleScore(elite) = (%.2f, %s)", sampleScore, sampleGrade)
	}
}

func TestUnixPingAndTracerouteParsers(t *testing.T) {
	pingOut := `PING 1.1.1.1 (1.1.1.1) 56(84) bytes of data.
64 bytes from 1.1.1.1: icmp_seq=1 ttl=57 time=12.4 ms
64 bytes from 1.1.1.1: icmp_seq=2 ttl=57 time=14.6 ms
64 bytes from 1.1.1.1: icmp_seq=3 ttl=57 time=13.0 ms

--- 1.1.1.1 ping statistics ---
4 packets transmitted, 3 received, 25% packet loss, time 3004ms`

	minMs, avgMs, maxMs, jitterMs, lossPct, ok := parsePingOutput(pingOut, 4)
	if !ok {
		t.Fatalf("parsePingOutput failed")
	}
	if minMs != 12.4 || maxMs != 14.6 || lossPct != 25 || avgMs <= 0 || jitterMs <= 0 {
		t.Fatalf("unexpected parsed ping stats: min=%.2f avg=%.2f max=%.2f jitter=%.2f loss=%.2f",
			minMs, avgMs, maxMs, jitterMs, lossPct)
	}

	traceOut := `traceroute to 1.1.1.1 (1.1.1.1), 30 hops max, 60 byte packets
 1  192.168.1.1  0.500 ms  0.700 ms
 2  * *
 3  59.43.80.1  15.200 ms  16.800 ms
 4  1.1.1.1  32.000 ms  34.000 ms`

	hops := parseTracerouteOutput(traceOut)
	if len(hops) != 4 {
		t.Fatalf("parsed %d hops, want 4: %+v", len(hops), hops)
	}
	if hops[0].IP != "192.168.1.1" || !hops[0].IsPrivate || hops[0].RTTMs != 0.6 {
		t.Fatalf("unexpected hop 1: %+v", hops[0])
	}
	if !hops[1].Timeout || hops[1].TTL != 2 {
		t.Fatalf("unexpected hop 2: %+v", hops[1])
	}
	if hops[2].IP != "59.43.80.1" || hops[2].RTTMs != 16 {
		t.Fatalf("unexpected hop 3: %+v", hops[2])
	}
	if hops[3].IP != "1.1.1.1" || hops[3].RTTMs != 33 {
		t.Fatalf("unexpected hop 4: %+v", hops[3])
	}

	mtrOut := `Start: 2026-11-30T10:00:00+0000
HOST: probe-hk        Loss%   Snt   Last   Avg  Best  Wrst StDev
  1.|-- 10.0.0.1       0.0%     2    0.4   0.5   0.4   0.6   0.1
  2.|-- ???          100.0%     2    0.0   0.0   0.0   0.0   0.0
  3.|-- 1.1.1.1        0.0%     2    4.2   4.5   4.2   4.8   0.3`
	mtrHops := parseTracerouteOutput(mtrOut)
	if len(mtrHops) != 3 || !mtrHops[1].Timeout || mtrHops[2].IP != "1.1.1.1" || mtrHops[2].RTTMs != 4.5 {
		t.Fatalf("unexpected mtr parsed hops: %+v", mtrHops)
	}
}

func TestMeasureDNSLiteralTCPingAndHTTPProbe(t *testing.T) {
	ctx := context.Background()

	ip, dnsMs, err := MeasureDNS(ctx, "127.0.0.1", time.Second)
	if err != nil || ip != "127.0.0.1" || dnsMs != 0 {
		t.Fatalf("MeasureDNS(127.0.0.1) = (%q, %.2f, %v)", ip, dnsMs, err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback tcp listen blocked in sandbox: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)
	if probeConn, dErr := net.DialTimeout("tcp", tcpAddr.String(), 300*time.Millisecond); dErr != nil {
		if isSandboxNetBlocked(dErr) {
			t.Skipf("loopback tcp dial blocked in sandbox: %v", dErr)
		}
		t.Fatalf("unexpected loopback dial error: %v", dErr)
	} else {
		_ = probeConn.Close()
	}

	minMs, avgMs, maxMs, jitterMs, failRate, reachable := TCPing(ctx, "127.0.0.1", tcpAddr.Port, 3, time.Second)
	if !reachable || failRate != 0 || avgMs < minMs || maxMs < avgMs || jitterMs < 0 {
		t.Fatalf("unexpected TCPing result: min=%.2f avg=%.2f max=%.2f jitter=%.2f fail=%.2f ok=%v",
			minMs, avgMs, maxMs, jitterMs, failRate, reachable)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/err" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer ts.Close()

	okRes := HTTPProbe(ctx, ts.URL, HTTPProbeOptions{Timeout: 2 * time.Second})
	if !okRes.Reachable || okRes.StatusCode != 200 || okRes.TotalMs < 0 {
		t.Fatalf("unexpected HTTPProbe 200 result: %+v", okRes)
	}
	errRes := HTTPProbe(ctx, ts.URL+"/err", HTTPProbeOptions{Timeout: 2 * time.Second})
	if errRes.Reachable || errRes.StatusCode != 503 {
		t.Fatalf("unexpected HTTPProbe 503 result: %+v", errRes)
	}

	// End-to-end Prober test against local TCP + HTTP listener.
	prober := NewProber(&stubGeoResolver{})
	res := prober.ProbeTarget(ctx, model.ServerTarget{
		ID:          "srv-local",
		Name:        "Local",
		Host:        "127.0.0.1",
		TCPPort:     tcpAddr.Port,
		HTTPURL:     ts.URL,
		EnableTCP:   true,
		EnableICMP:  false,
		EnableTrace: false,
		EnableHTTP:  true,
		Enabled:     true,
	}, ProbeOptions{
		ProbeNodeID: "center",
		Samples:     2,
		Timeout:     2 * time.Second,
	})
	if !res.Sample.Reachable || res.Sample.HTTPStatus != 200 || res.Sample.TCPFailPct != 0 {
		t.Fatalf("unexpected Prober.ProbeTarget result: %+v", res.Sample)
	}
}

func TestWindowsICMPPingAndTracerouteLoopback(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows native iphlpapi.dll test runs on Windows only")
	}

	icmpMode, traceMode, canICMP, _ := DetectICMPCapability()
	t.Logf("DetectICMPCapability: icmpMode=%s traceMode=%s canICMP=%v", icmpMode, traceMode, canICMP)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	minMs, avgMs, maxMs, jitterMs, lossPct, err := PingIP(ctx, "127.0.0.1", 2, 1000*time.Millisecond)
	if err != nil {
		if strings.Contains(err.Error(), "IcmpCreateFile") {
			t.Skipf("IcmpCreateFile blocked by Windows sandbox policy: %v", err)
		}
		t.Fatalf("PingIP(127.0.0.1) error: %v", err)
	}
	if lossPct != 0 || minMs < 0 || avgMs < minMs || maxMs < avgMs || jitterMs < 0 {
		t.Fatalf("unexpected PingIP stats: min=%.2f avg=%.2f max=%.2f jitter=%.2f loss=%.2f",
			minMs, avgMs, maxMs, jitterMs, lossPct)
	}

	hops, err := TracerouteIP(ctx, "127.0.0.1", 5, 1000*time.Millisecond)
	if err != nil {
		if strings.Contains(err.Error(), "IcmpCreateFile") {
			t.Skipf("IcmpCreateFile blocked by Windows sandbox policy: %v", err)
		}
		t.Fatalf("TracerouteIP(127.0.0.1) error: %v", err)
	}
	if len(hops) != 1 || hops[0].IP != "127.0.0.1" {
		t.Fatalf("unexpected loopback trace hops: %+v", hops)
	}
}

func TestHTTPProbeValidationAndProberOffline(t *testing.T) {
	ctx := context.Background()

	bad := HTTPProbe(ctx, "ftp://example.com", HTTPProbeOptions{Timeout: time.Second})
	if bad.Reachable || bad.Error == "" {
		t.Fatalf("expected invalid scheme error, got %+v", bad)
	}

	empty := HTTPProbe(ctx, "", HTTPProbeOptions{Timeout: time.Second})
	if empty.Reachable || empty.Error == "" {
		t.Fatalf("expected empty url error, got %+v", empty)
	}

	prober := NewProber(&stubGeoResolver{})
	res := prober.ProbeTarget(ctx, model.ServerTarget{
		ID:      "srv-noop",
		Host:    "127.0.0.1",
		Enabled: true,
	}, ProbeOptions{ProbeNodeID: "center"})
	if res.Sample.Reachable || res.Sample.ErrorMsg == "" || res.Sample.ResolvedIP != "127.0.0.1" {
		t.Fatalf("unexpected noop probe result: %+v", res.Sample)
	}
}

func TestMeasureDNSPreferredIPOrder(t *testing.T) {
	toAddrs := func(ips ...string) []net.IPAddr {
		out := make([]net.IPAddr, 0, len(ips))
		for _, raw := range ips {
			out = append(out, net.IPAddr{IP: net.ParseIP(raw)})
		}
		return out
	}

	cases := []struct {
		name string
		ips  []string
		want string
	}{
		{
			name: "public IPv4 wins over private IPv4 and public IPv6",
			ips:  []string{"192.168.1.10", "100.64.0.2", "2606:4700:4700::1111", "114.114.114.114"},
			want: "114.114.114.114",
		},
		{
			name: "public IPv6 wins over private IPv4",
			ips:  []string{"10.0.0.5", "fe80::1", "2400:3200::1"},
			want: "2400:3200::1",
		},
		{
			name: "private IPv4 wins over private IPv6",
			ips:  []string{"fe80::1", "fc00::5", "192.168.8.8"},
			want: "192.168.8.8",
		},
		{
			name: "private IPv6 fallback when only private IPv6 present",
			ips:  []string{"fd00::1234"},
			want: "fd00::1234",
		},
		{
			name: "mapped IPv4 public wins over private",
			ips:  []string{"::ffff:192.168.1.2", "::ffff:223.5.5.5"},
			want: "223.5.5.5",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectPreferredIP(toAddrs(tc.ips...)); got != tc.want {
				t.Fatalf("selectPreferredIP(%v) = %q, want %q", tc.ips, got, tc.want)
			}
		})
	}
}

func TestEnrichTracerouteEntryCity(t *testing.T) {
	geo := &stubGeoResolver{
		byIP: map[string]model.GeoInfo{
			"114.114.114.114": {
				IP:          "114.114.114.114",
				CountryCode: "CN",
				CountryName: "中国",
				City:        "江苏省南京市",
				ASN:         4134,
				Org:         "电信",
				CarrierTag:  "电信 163",
			},
			"192.168.1.10": {
				IP:          "192.168.1.10",
				CountryName: "内网/保留",
				IsPrivate:   true,
			},
		},
	}

	snap := model.TracerouteSnapshot{
		ServerID:         "srv-cn",
		ProbeNodeID:      "center",
		ResolvedIP:       "114.114.114.114",
		EntryCountryName: "内网/保留",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "114.114.114.114", RTTMs: 12.3},
		},
	}
	EnrichTraceroute(&snap, "CN", geo)
	if snap.EntryCountry != "CN" || snap.EntryCountryName != "中国" || snap.EntryCity != "江苏省南京市" {
		t.Fatalf("unexpected enriched entry metadata: country=%q name=%q city=%q", snap.EntryCountry, snap.EntryCountryName, snap.EntryCity)
	}
	if snap.Hops[0].City != "江苏省南京市" {
		t.Fatalf("expected hop 0 city=江苏省南京市, got %q", snap.Hops[0].City)
	}

	// Private IP clears stale EntryCity.
	privSnap := model.TracerouteSnapshot{
		ServerID:   "srv-lan",
		ResolvedIP: "192.168.1.10",
		EntryCity:  "旧城市",
	}
	EnrichTraceroute(&privSnap, "CN", geo)
	if privSnap.EntryCity != "" {
		t.Fatalf("expected private ResolvedIP to clear stale EntryCity, got %q", privSnap.EntryCity)
	}
}

func TestEnrichTracerouteAliyunSquattedDoDNoFalseDetour(t *testing.T) {
	geo := &stubGeoResolver{
		byIP: map[string]model.GeoInfo{
			"11.73.1.132":    {IP: "11.73.1.132", CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
			"11.73.35.166":   {IP: "11.73.35.166", CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
			"11.73.76.107":   {IP: "11.73.76.107", CountryCode: "US", CountryName: "美国", ASN: 749, Org: "United States Department of Defense"},
			"183.2.182.185":  {IP: "183.2.182.185", CountryCode: "CN", CountryName: "中国", City: "广东广州电信", ASN: 4134, Org: "Chinanet", CarrierTag: "电信 163"},
			"113.147.220.69": {IP: "113.147.220.69", CountryCode: "CN", CountryName: "中国", City: "广东深圳", ASN: 4134, Org: "Chinanet", CarrierTag: "电信 163"},
			"18.143.237.221": {IP: "18.143.237.221", CountryCode: "SG", CountryName: "新加坡", ASN: 16509, Org: "Amazon.com, Inc.", CarrierTag: "AWS"},
		},
	}

	makeSnap := func() model.TracerouteSnapshot {
		return model.TracerouteSnapshot{
			ServerID:    "srv-sg-aws",
			ProbeNodeID: "probe-sz-aliyun",
			ResolvedIP:  "18.143.237.221",
			Hops: []model.RouteHop{
				{TTL: 1, IP: "11.73.1.132", RTTMs: 1.8},
				{TTL: 2, IP: "11.73.35.166", RTTMs: 3.3},
				{TTL: 3, IP: "11.73.76.107", RTTMs: 1.9},
				{TTL: 4, IP: "172.29.229.111", RTTMs: 5.3},
				{TTL: 5, IP: "10.250.61.242", RTTMs: 57.4},
				{TTL: 6, IP: "10.210.210.123", RTTMs: 5.1},
				{TTL: 7, IP: "10.210.153.22", RTTMs: 4.2},
				{TTL: 8, Timeout: true},
				{TTL: 9, IP: "183.2.182.185", RTTMs: 5.2},
				{TTL: 10, IP: "113.147.220.69", RTTMs: 8.5},
				{TTL: 11, Timeout: true},
			},
		}
	}

	for _, origin := range []string{"CN", ""} {
		snap := makeSnap()
		EnrichTraceroute(&snap, origin, geo)

		if snap.IsDetour {
			t.Fatalf("origin=%q: expected IsDetour=false, got true (%s)", origin, snap.DetourReason)
		}
		if !reflect.DeepEqual(snap.CountryPath, []string{"CN", "SG"}) {
			t.Fatalf("origin=%q: CountryPath = %v, want [CN SG]", origin, snap.CountryPath)
		}
		if snap.PrimaryCarrier != "AWS" {
			t.Fatalf("origin=%q: PrimaryCarrier = %q, want AWS", origin, snap.PrimaryCarrier)
		}
		for i := 0; i < 3; i++ {
			h := snap.Hops[i]
			if !h.IsPrivate || h.CountryCode != "" || h.CountryName != HopCountryNameSquatted || h.ASN != 0 || h.Org != "" {
				t.Fatalf("origin=%q: hop #%d (%s) expected sanitized squatted private hop, got %+v", origin, h.TTL, h.IP, h)
			}
		}
		if snap.Hops[8].CountryCode != "CN" || snap.Hops[8].IsPrivate {
			t.Fatalf("origin=%q: expected hop #9 to stay CN public, got %+v", origin, snap.Hops[8])
		}
	}

	// Even without intervening RFC1918 hops, Layer 1 still neutralizes squatted DoD /8 underlay.
	noPrivateSnap := model.TracerouteSnapshot{
		ServerID:    "srv-sg-aws",
		ProbeNodeID: "probe-sz-aliyun",
		ResolvedIP:  "18.143.237.221",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "11.73.1.132", RTTMs: 1.8},
			{TTL: 2, IP: "183.2.182.185", RTTMs: 5.2},
			{TTL: 3, IP: "18.143.237.221", RTTMs: 51.8},
		},
	}
	EnrichTraceroute(&noPrivateSnap, "CN", geo)
	if noPrivateSnap.IsDetour || !noPrivateSnap.Hops[0].IsPrivate || !reflect.DeepEqual(noPrivateSnap.CountryPath, []string{"CN", "SG"}) {
		t.Fatalf("unexpected result without RFC1918 cluster: detour=%v path=%v hop0=%+v",
			noPrivateSnap.IsDetour, noPrivateSnap.CountryPath, noPrivateSnap.Hops[0])
	}
}

func TestEnrichTraceroutePrePrivateUnderlayAndNoFalsePositive(t *testing.T) {
	geo := &stubGeoResolver{
		byIP: map[string]model.GeoInfo{
			"9.12.34.56":     {IP: "9.12.34.56", CountryCode: "US", CountryName: "美国", ASN: 199524, Org: "Squatted Corp"},
			"119.29.29.29":   {IP: "119.29.29.29", CountryCode: "CN", CountryName: "中国", ASN: 45090, Org: "Tencent Cloud", CarrierTag: "Tencent Cloud"},
			"113.100.1.1":    {IP: "113.100.1.1", CountryCode: "CN", CountryName: "中国", ASN: 4134, Org: "Chinanet", CarrierTag: "电信 163"},
			"202.97.33.1":    {IP: "202.97.33.1", CountryCode: "CN", CountryName: "中国", ASN: 4134, Org: "Chinanet", CarrierTag: "电信 163"},
			"154.54.1.1":     {IP: "154.54.1.1", CountryCode: "US", CountryName: "美国", ASN: 174, Org: "Cogent", CarrierTag: "Cogent"},
			"210.130.1.1":    {IP: "210.130.1.1", CountryCode: "JP", CountryName: "日本", ASN: 2497, Org: "IIJ", CarrierTag: "IIJ"},
			"18.143.237.221": {IP: "18.143.237.221", CountryCode: "SG", CountryName: "新加坡", ASN: 16509, Org: "Amazon.com, Inc.", CarrierTag: "AWS"},
		},
	}

	// Layer 2: Non-DoD squatted IP (9.x) before local RFC1918 hop is marked private underlay.
	squatted := model.TracerouteSnapshot{
		ResolvedIP: "18.143.237.221",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "9.12.34.56", RTTMs: 1.5},
			{TTL: 2, IP: "10.200.1.1", RTTMs: 4.0},
			{TTL: 3, IP: "119.29.29.29", RTTMs: 6.2},
			{TTL: 4, IP: "18.143.237.221", RTTMs: 48.0},
		},
	}
	EnrichTraceroute(&squatted, "CN", geo)
	if squatted.IsDetour || !squatted.Hops[0].IsPrivate || squatted.Hops[0].CountryName != HopCountryNameSquatted ||
		!reflect.DeepEqual(squatted.CountryPath, []string{"CN", "SG"}) {
		t.Fatalf("Layer 2 failed on pre-private squatted hop: detour=%v path=%v hop0=%+v",
			squatted.IsDetour, squatted.CountryPath, squatted.Hops[0])
	}

	// No false positive on legitimate nearby cross-border hop (HK -> CN -> ISP MPLS 10.x -> CN).
	hkToCN := model.TracerouteSnapshot{
		ResolvedIP: "119.29.29.29",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "192.168.1.1", RTTMs: 0.8},
			{TTL: 2, IP: "113.100.1.1", RTTMs: 6.0},
			{TTL: 3, IP: "10.1.1.1", RTTMs: 9.0},
			{TTL: 4, IP: "202.97.33.1", RTTMs: 15.0},
			{TTL: 5, IP: "119.29.29.29", RTTMs: 22.0},
		},
	}
	EnrichTraceroute(&hkToCN, "HK", geo)
	if hkToCN.Hops[1].IsPrivate || hkToCN.Hops[1].CountryCode != "CN" {
		t.Fatalf("legitimate HK->CN hop before ISP MPLS should remain public CN, got %+v", hkToCN.Hops[1])
	}

	// No false negative on real detour followed by remote datacenter private hop (180 ms).
	realDetour := model.TracerouteSnapshot{
		ResolvedIP: "210.130.1.1",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "192.168.1.1", RTTMs: 1.0},
			{TTL: 2, IP: "202.97.33.1", RTTMs: 12.0},
			{TTL: 3, IP: "154.54.1.1", RTTMs: 145.0},
			{TTL: 4, IP: "10.0.0.1", RTTMs: 180.0},
			{TTL: 5, IP: "210.130.1.1", RTTMs: 185.0},
		},
	}
	EnrichTraceroute(&realDetour, "CN", geo)
	if !realDetour.IsDetour || !reflect.DeepEqual(realDetour.CountryPath, []string{"CN", "US", "JP"}) {
		t.Fatalf("real detour with remote private hop must still trigger detour: detour=%v path=%v",
			realDetour.IsDetour, realDetour.CountryPath)
	}
}

func TestEnrichTraceroutePhysicalRTTFiltersAnycastKeepsRealDetour(t *testing.T) {
	geo := &stubGeoResolver{
		byIP: map[string]model.GeoInfo{
			"202.97.33.1":    {IP: "202.97.33.1", CountryCode: "CN", CountryName: "中国", ASN: 4134, Org: "Chinanet", CarrierTag: "电信 163"},
			"52.93.1.1":      {IP: "52.93.1.1", CountryCode: "US", CountryName: "美国", City: "Ashburn", ASN: 16509, Org: "Amazon.com, Inc.", CarrierTag: "AWS"},
			"18.143.237.221": {IP: "18.143.237.221", CountryCode: "SG", CountryName: "新加坡", ASN: 16509, Org: "Amazon.com, Inc.", CarrierTag: "AWS"},
			"1.1.1.1":        {IP: "1.1.1.1", CountryCode: "US", CountryName: "美国", ASN: 13335, Org: "Cloudflare, Inc.", CarrierTag: "Cloudflare"},
		},
	}

	// Layer 3: US-registered global backbone hop physically located in HK/SG at 32 ms.
	anycastMid := model.TracerouteSnapshot{
		ResolvedIP: "18.143.237.221",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "202.97.33.1", RTTMs: 10.0},
			{TTL: 2, IP: "52.93.1.1", RTTMs: 32.0},
			{TTL: 3, IP: "18.143.237.221", RTTMs: 50.0},
		},
	}
	EnrichTraceroute(&anycastMid, "CN", geo)
	if anycastMid.IsDetour {
		t.Fatalf("expected low-RTT US-registered backbone hop not to trigger detour, got %s", anycastMid.DetourReason)
	}
	if !reflect.DeepEqual(anycastMid.CountryPath, []string{"CN", "SG"}) {
		t.Fatalf("CountryPath = %v, want [CN SG]", anycastMid.CountryPath)
	}
	hMid := anycastMid.Hops[1]
	if hMid.IsPrivate || hMid.CountryCode != "" || hMid.CountryName != HopCountryNameUnlocated || hMid.City != "" ||
		hMid.ASN != 16509 || hMid.CarrierTag != "AWS" {
		t.Fatalf("expected Layer 3 hop to drop implausible geo while keeping ASN/Carrier, got %+v", hMid)
	}

	// Layer 3 handles ICMP rate-limited single-hop RTT spikes via downstream RTT upper bound.
	rateLimited := model.TracerouteSnapshot{
		ResolvedIP: "18.143.237.221",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "52.93.1.1", RTTMs: 95.0},
			{TTL: 2, IP: "202.97.33.1", RTTMs: 8.0},
			{TTL: 3, IP: "18.143.237.221", RTTMs: 49.0},
		},
	}
	EnrichTraceroute(&rateLimited, "CN", geo)
	if rateLimited.IsDetour || !reflect.DeepEqual(rateLimited.CountryPath, []string{"CN", "SG"}) {
		t.Fatalf("rate-limited early hop with 8ms downstream CN hop must not trigger detour: detour=%v path=%v",
			rateLimited.IsDetour, rateLimited.CountryPath)
	}

	// Destination target IP itself (e.g. Cloudflare 1.1.1.1 Anycast at 18ms) keeps its target country.
	anycastTarget := model.TracerouteSnapshot{
		ResolvedIP: "1.1.1.1",
		Hops: []model.RouteHop{
			{TTL: 1, IP: "202.97.33.1", RTTMs: 8.0},
			{TTL: 2, IP: "1.1.1.1", RTTMs: 18.0},
		},
	}
	EnrichTraceroute(&anycastTarget, "CN", geo)
	if anycastTarget.IsDetour || anycastTarget.Hops[1].CountryCode != "US" || !reflect.DeepEqual(anycastTarget.CountryPath, []string{"CN", "US"}) {
		t.Fatalf("Anycast target IP should preserve target country: detour=%v path=%v hop1=%+v",
			anycastTarget.IsDetour, anycastTarget.CountryPath, anycastTarget.Hops[1])
	}
}

func TestMinPhysicalInterRegionRTTMsSymmetry(t *testing.T) {
	samples := []string{"CN", "SG", "IN", "US", "BR", "DE", "AU", "AE"}
	for _, a := range samples {
		for _, b := range samples {
			ab := minPhysicalInterRegionRTTMs(a, b)
			ba := minPhysicalInterRegionRTTMs(b, a)
			if ab != ba {
				t.Fatalf("minPhysicalInterRegionRTTMs(%s, %s)=%.1f != (%s, %s)=%.1f", a, b, ab, b, a, ba)
			}
			if a == b && ab != 0 {
				t.Fatalf("expected 0 for same country %s, got %.1f", a, ab)
			}
		}
	}
	if minPhysicalInterRegionRTTMs("CN", "US") < 50 {
		t.Fatalf("expected CN<->US physical RTT floor >= 50ms, got %.1f", minPhysicalInterRegionRTTMs("CN", "US"))
	}
	if minPhysicalInterRegionRTTMs("CN", "DE") < 40 {
		t.Fatalf("expected CN<->DE physical RTT floor >= 40ms, got %.1f", minPhysicalInterRegionRTTMs("CN", "DE"))
	}
}

func isSandboxNetBlocked(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "access is denied") ||
		strings.Contains(msg, "forbidden by its access permissions") ||
		strings.Contains(msg, "permission denied") ||
		strings.Contains(msg, "operation not permitted")
}
