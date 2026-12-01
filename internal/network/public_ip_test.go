package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type stubRoundTripper func(*http.Request) (*http.Response, error)

func (f stubRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func makePlainResp(status int, contentType, body string) *http.Response {
	hdr := make(http.Header)
	if contentType != "" {
		hdr.Set("Content-Type", contentType)
	}
	return &http.Response{
		StatusCode: status,
		Header:     hdr,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestIsPrivateIPAndIsPublicIP(t *testing.T) {
	cases := []struct {
		ip          string
		wantPrivate bool
		wantPublic  bool
	}{
		// Public IPv4 & IPv6
		{"1.1.1.1", false, true},
		{"114.114.114.114", false, true},
		{"223.5.5.5", false, true},
		{"2606:4700:4700::1111", false, true},
		{"[2400:3200::1]", false, true},
		{"::ffff:114.114.114.114", false, true},

		// Private / Loopback / CGNAT / Link-local / Reserved
		{"127.0.0.1", true, false},
		{"10.0.0.1", true, false},
		{"172.16.0.1", true, false},
		{"192.168.1.1", true, false},
		{"100.64.0.1", true, false},
		{"100.127.255.254", true, false},
		{"169.254.1.1", true, false},
		{"0.0.0.0", true, false},
		{"192.0.2.1", true, false},
		{"198.18.0.1", true, false},
		{"198.51.100.1", true, false},
		{"203.0.113.1", true, false},
		{"224.0.0.1", true, false},
		{"240.0.0.1", true, false},
		{"::1", true, false},
		{"::", true, false},
		{"fc00::1", true, false},
		{"fd12:3456::1", true, false},
		{"fe80::1", true, false},
		{"fe80::1%eth0", true, false},
		{"ff02::1", true, false},
		{"2001:db8::1", true, false},
		{"::ffff:192.168.1.10", true, false},

		// Invalid / non-IP
		{"", false, false},
		{"localhost", false, false},
		{"example.com", false, false},
		{"999.999.999.999", false, false},
	}

	for _, tc := range cases {
		if got := IsPrivateIP(tc.ip); got != tc.wantPrivate {
			t.Errorf("IsPrivateIP(%q) = %v, want %v", tc.ip, got, tc.wantPrivate)
		}
		if got := IsPublicIP(tc.ip); got != tc.wantPublic {
			t.Errorf("IsPublicIP(%q) = %v, want %v", tc.ip, got, tc.wantPublic)
		}
	}
}

func TestDetectPublicIPPrefersV4AndCancelsSlowRequests(t *testing.T) {
	var slowCanceled atomic.Bool
	client := &http.Client{
		Transport: stubRoundTripper(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://v6.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "2400:3200::1\n"), nil
			case "https://v4.test/ip":
				time.Sleep(25 * time.Millisecond)
				return makePlainResp(http.StatusOK, "text/plain", " 114.114.114.114 \r\n"), nil
			case "https://slow.test/ip":
				<-req.Context().Done()
				slowCanceled.Store(true)
				return nil, req.Context().Err()
			default:
				return nil, errors.New("unexpected endpoint")
			}
		}),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	ip, err := DetectPublicIPWithEndpoints(ctx, client, []string{
		"https://v6.test/ip",
		"https://v4.test/ip",
		"https://slow.test/ip",
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("DetectPublicIPWithEndpoints failed: %v", err)
	}
	if ip != "114.114.114.114" {
		t.Fatalf("got %q, want public IPv4 114.114.114.114", ip)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected fast return after IPv4 found, took %v", elapsed)
	}

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && !slowCanceled.Load() {
		time.Sleep(10 * time.Millisecond)
	}
	if !slowCanceled.Load() {
		t.Fatalf("expected slow in-flight request to be canceled once IPv4 succeeded")
	}
}

func TestDetectPublicIPRejectsInvalidAndFallsBackToV6(t *testing.T) {
	client := &http.Client{
		Transport: stubRoundTripper(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://html.test/ip":
				return makePlainResp(http.StatusOK, "text/html; charset=utf-8", "<html>1.1.1.1</html>"), nil
			case "https://html-plain.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "<html><body>1.1.1.1</body></html>"), nil
			case "https://private.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "192.168.1.50"), nil
			case "https://cgnat.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "100.64.10.2"), nil
			case "https://err500.test/ip":
				return makePlainResp(http.StatusInternalServerError, "text/plain", "1.1.1.1"), nil
			case "https://garbage.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "not an ip address"), nil
			case "https://v6only.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "2606:4700:4700::1111\n"), nil
			default:
				return nil, errors.New("network unreachable")
			}
		}),
	}

	ip, err := DetectPublicIPWithEndpoints(context.Background(), client, []string{
		"https://html.test/ip",
		"https://html-plain.test/ip",
		"https://private.test/ip",
		"https://cgnat.test/ip",
		"https://err500.test/ip",
		"https://garbage.test/ip",
		"https://v6only.test/ip",
	})
	if err != nil {
		t.Fatalf("expected public IPv6 fallback, got error: %v", err)
	}
	if ip != "2606:4700:4700::1111" {
		t.Fatalf("got %q, want 2606:4700:4700::1111", ip)
	}
}

func TestDetectPublicIPAllInvalidReturnsError(t *testing.T) {
	client := &http.Client{
		Transport: stubRoundTripper(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case "https://loopback.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "127.0.0.1"), nil
			case "https://html.test/ip":
				return makePlainResp(http.StatusOK, "text/html", "1.1.1.1"), nil
			case "https://priv6.test/ip":
				return makePlainResp(http.StatusOK, "text/plain", "fc00::1"), nil
			default:
				return nil, errors.New("dial failed")
			}
		}),
	}

	if ip, err := DetectPublicIPWithEndpoints(context.Background(), client, []string{
		"https://loopback.test/ip",
		"https://html.test/ip",
		"https://priv6.test/ip",
		"https://down.test/ip",
	}); err == nil || ip != "" {
		t.Fatalf("expected error when all endpoints fail/invalid, got ip=%q err=%v", ip, err)
	}

	if ip, err := DetectPublicIPWithEndpoints(context.Background(), client, nil); err == nil || ip != "" {
		t.Fatalf("expected error on empty endpoints, got ip=%q err=%v", ip, err)
	}
}

func TestDetectPublicIPContextTimeoutWithV6Available(t *testing.T) {
	client := &http.Client{
		Transport: stubRoundTripper(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() == "https://fastv6.test/ip" {
				return makePlainResp(http.StatusOK, "text/plain", "2400:3200::1"), nil
			}
			<-req.Context().Done()
			return nil, req.Context().Err()
		}),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()

	ip, err := DetectPublicIPWithEndpoints(ctx, client, []string{
		"https://fastv6.test/ip",
		"https://hangv4.test/ip",
	})
	if err != nil {
		t.Fatalf("expected fast IPv6 fallback on timeout, got err=%v", err)
	}
	if ip != "2400:3200::1" {
		t.Fatalf("got %q, want 2400:3200::1", ip)
	}
}
