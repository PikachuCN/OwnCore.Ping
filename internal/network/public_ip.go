package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	defaultPublicIPRequestTimeout = 4 * time.Second
	maxPublicIPBodyBytes          = 512
)

var defaultPublicIPEndpoints = []string{
	"https://4.ipw.cn",
	"https://myip.ipip.net/ip",
	"https://api.ipify.org",
	"https://ipv4.icanhazip.com",
	"https://ifconfig.me/ip",
	"https://checkip.amazonaws.com",
}

// DefaultPublicIPEndpoints returns a copy of the built-in plain-text public IP discovery endpoints.
func DefaultPublicIPEndpoints() []string {
	return append([]string(nil), defaultPublicIPEndpoints...)
}

// IsPrivateIP reports whether ipStr parses as a private, loopback, CGNAT, link-local,
// multicast, unspecified, or reserved IPv4/IPv6 address.
func IsPrivateIP(ipStr string) bool {
	return isPrivateIP(ipStr)
}

// IsPublicIP reports whether ipStr parses as a valid globally routable public IPv4 or IPv6 address.
func IsPublicIP(ipStr string) bool {
	addr, err := parseIPAddr(ipStr)
	if err != nil {
		return false
	}
	if addr.Zone() != "" {
		return false
	}
	return !isPrivateAddr(addr)
}

// DetectPublicIP queries the built-in plain-text public IP endpoints in parallel,
// preferring the first valid public IPv4 address (and falling back to public IPv6).
func DetectPublicIP(ctx context.Context) (string, error) {
	return DetectPublicIPWithEndpoints(ctx, nil, defaultPublicIPEndpoints)
}

type publicIPProbeResult struct {
	ip   string
	isV4 bool
	err  error
}

// DetectPublicIPWithEndpoints queries endpoints in parallel using client (or a bounded default HTTP client),
// returning the first valid public IPv4 immediately (canceling remaining requests), or falling back to
// a valid public IPv6 if no IPv4 succeeds. HTML, private/reserved IPs, and invalid bodies are strictly rejected.
func DetectPublicIPWithEndpoints(ctx context.Context, client *http.Client, endpoints []string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	validEndpoints := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		trimmed := strings.TrimSpace(ep)
		if trimmed != "" {
			validEndpoints = append(validEndpoints, trimmed)
		}
	}
	if len(validEndpoints) == 0 {
		return "", errors.New("no public IP endpoints configured")
	}

	httpClient := client
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: defaultPublicIPRequestTimeout,
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	resCh := make(chan publicIPProbeResult, len(validEndpoints))
	for _, endpoint := range validEndpoints {
		ep := endpoint
		go func() {
			ip, isV4, err := fetchPublicIPFromEndpoint(runCtx, httpClient, ep)
			resCh <- publicIPProbeResult{ip: ip, isV4: isV4, err: err}
		}()
	}

	var (
		firstV6 string
		lastErr error
	)
	for i := 0; i < len(validEndpoints); i++ {
		select {
		case <-ctx.Done():
			if firstV6 != "" {
				return firstV6, nil
			}
			return "", ctx.Err()
		case res := <-resCh:
			if res.err != nil {
				lastErr = res.err
				continue
			}
			if res.isV4 {
				cancel()
				return res.ip, nil
			}
			if firstV6 == "" {
				firstV6 = res.ip
			}
		}
	}

	if firstV6 != "" {
		return firstV6, nil
	}
	if lastErr != nil {
		return "", fmt.Errorf("detect public IP failed: %w", lastErr)
	}
	return "", errors.New("detect public IP failed: no valid public IP returned")
}

func fetchPublicIPFromEndpoint(ctx context.Context, client *http.Client, endpoint string) (ip string, isV4 bool, err error) {
	reqCtx, cancel := context.WithTimeout(ctx, defaultPublicIPRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false, fmt.Errorf("build request for %s: %w", endpoint, err)
	}
	req.Header.Set("User-Agent", "OwnCore.Ping/1.0")
	req.Header.Set("Accept", "text/plain")

	resp, err := client.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("request %s: %w", endpoint, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", false, fmt.Errorf("endpoint %s returned status %d", endpoint, resp.StatusCode)
	}

	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") {
		return "", false, fmt.Errorf("endpoint %s returned HTML content type %q", endpoint, ct)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPublicIPBodyBytes))
	if err != nil {
		return "", false, fmt.Errorf("read response from %s: %w", endpoint, err)
	}

	raw := strings.TrimSpace(string(body))
	if raw == "" || strings.ContainsAny(raw, "<>\r\n\t ") {
		return "", false, fmt.Errorf("endpoint %s returned invalid body", endpoint)
	}

	addr, parseErr := netip.ParseAddr(raw)
	if parseErr != nil {
		return "", false, fmt.Errorf("endpoint %s returned non-IP body: %w", endpoint, parseErr)
	}
	if addr.Zone() != "" {
		return "", false, fmt.Errorf("endpoint %s returned zoned IP %q", endpoint, raw)
	}
	addr = addr.Unmap()
	if isPrivateAddr(addr) {
		return "", false, fmt.Errorf("endpoint %s returned non-public IP %s", endpoint, addr.String())
	}
	return addr.String(), addr.Is4(), nil
}
