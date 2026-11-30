package network

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

var (
	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")
	testNet1Prefix  = netip.MustParsePrefix("192.0.2.0/24")
	testNet2Prefix  = netip.MustParsePrefix("198.51.100.0/24")
	testNet3Prefix  = netip.MustParsePrefix("203.0.113.0/24")
	reservedPrefix  = netip.MustParsePrefix("240.0.0.0/4")
)

// MeasureDNS resolves host and returns the preferred IP (IPv4 preferred over IPv6) and resolution latency in ms.
// If host is already an IP literal, it returns immediately with 0ms latency.
func MeasureDNS(ctx context.Context, host string, timeout time.Duration) (resolvedIP string, dnsMs float64, err error) {
	clean := cleanHostString(host)
	if clean == "" {
		return "", 0, errors.New("empty host")
	}

	if addr, parseErr := netip.ParseAddr(clean); parseErr == nil {
		return addr.Unmap().String(), 0, nil
	}

	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	dnsCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	addrs, lookupErr := net.DefaultResolver.LookupIPAddr(dnsCtx, clean)
	elapsedMs := round2(float64(time.Since(start).Microseconds()) / 1000.0)
	if lookupErr != nil {
		return "", elapsedMs, lookupErr
	}
	if len(addrs) == 0 {
		return "", elapsedMs, fmt.Errorf("no IP addresses resolved for %q", clean)
	}

	// Prefer IPv4 for broad ICMP/TCP compatibility; fall back to IPv6.
	var fallback string
	for _, a := range addrs {
		if a.IP == nil {
			continue
		}
		if v4 := a.IP.To4(); v4 != nil {
			return v4.String(), elapsedMs, nil
		}
		if fallback == "" {
			fallback = a.IP.String()
		}
	}
	if fallback != "" {
		return fallback, elapsedMs, nil
	}
	return "", elapsedMs, fmt.Errorf("no valid IP addresses resolved for %q", clean)
}

// TCPing performs repeated TCP handshakes against target:port (default 5 samples) and computes
// min/avg/max RTT, jitter, failure rate percentage, and overall reachability.
func TCPing(ctx context.Context, target string, port int, samples int, timeout time.Duration) (minMs, avgMs, maxMs, jitterMs, failRatePct float64, reachable bool) {
	clean := cleanHostString(target)
	if clean == "" || port <= 0 || port > 65535 {
		return 0, 0, 0, 0, 100, false
	}
	if samples <= 0 {
		samples = 5
	}
	if timeout <= 0 {
		timeout = 2500 * time.Millisecond
	}

	address := net.JoinHostPort(clean, strconv.Itoa(port))
	rtts := make([]float64, 0, samples)
	attempted := 0
	failed := 0

tcpLoop:
	for i := 0; i < samples; i++ {
		if ctx.Err() != nil {
			break
		}

		dialer := net.Dialer{Timeout: timeout}
		start := time.Now()
		conn, err := dialer.DialContext(ctx, "tcp", address)
		elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
		attempted++

		if err == nil {
			_ = conn.Close()
			rtts = append(rtts, round2(elapsedMs))
		} else {
			failed++
		}

		if i+1 < samples {
			select {
			case <-ctx.Done():
				break tcpLoop
			case <-time.After(25 * time.Millisecond):
			}
		}
	}

	if attempted == 0 {
		return 0, 0, 0, 0, 100, false
	}

	failRatePct = round2(float64(failed) * 100.0 / float64(attempted))
	if len(rtts) == 0 {
		return 0, 0, 0, 0, failRatePct, false
	}

	minMs, avgMs, maxMs, jitterMs = computeRTTStats(rtts)
	return minMs, avgMs, maxMs, jitterMs, failRatePct, true
}

func computeRTTStats(rtts []float64) (minMs, avgMs, maxMs, jitterMs float64) {
	if len(rtts) == 0 {
		return 0, 0, 0, 0
	}
	minVal := rtts[0]
	maxVal := rtts[0]
	sum := 0.0
	for _, v := range rtts {
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
		sum += v
	}
	avgVal := sum / float64(len(rtts))

	var jitterVal float64
	if len(rtts) >= 2 {
		diffSum := 0.0
		for i := 1; i < len(rtts); i++ {
			diffSum += math.Abs(rtts[i] - rtts[i-1])
		}
		jitterVal = diffSum / float64(len(rtts)-1)
	}

	return round2(minVal), round2(avgVal), round2(maxVal), round2(jitterVal)
}

func cleanHostString(host string) string {
	s := strings.TrimSpace(host)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = s[1 : len(s)-1]
	}
	return strings.TrimSpace(s)
}

func isPrivateIP(ipStr string) bool {
	addr, err := netip.ParseAddr(cleanHostString(ipStr))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	if addr.Is4() {
		if cgnatPrefix.Contains(addr) || benchmarkPrefix.Contains(addr) ||
			testNet1Prefix.Contains(addr) || testNet2Prefix.Contains(addr) ||
			testNet3Prefix.Contains(addr) || reservedPrefix.Contains(addr) {
			return true
		}
	}
	return false
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func clampDuration(d, minD, maxD time.Duration) time.Duration {
	if d < minD {
		return minD
	}
	if d > maxD {
		return maxD
	}
	return d
}

func clampTimeoutToContext(ctx context.Context, timeout time.Duration) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		rem := time.Until(dl)
		if rem <= 0 {
			return 0
		}
		if rem < timeout {
			return rem
		}
	}
	return timeout
}

func parseTargetIP(ip string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(cleanHostString(ip))
	if err != nil {
		return netip.Addr{}, fmt.Errorf("invalid IP address %q: %w", ip, err)
	}
	return addr.Unmap(), nil
}
