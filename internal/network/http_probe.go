package network

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const (
	defaultHTTPTimeout      = 5 * time.Second
	defaultHTTPMaxRedirects = 5
	maxHTTPDrainBytes       = 64 * 1024
)

// HTTPProbeResult holds status code, TTFB, total latency, and error for an HTTP/HTTPS GET probe.
type HTTPProbeResult struct {
	StatusCode int     `json:"status_code"`
	TTFBMs     float64 `json:"ttfb_ms"`
	TotalMs    float64 `json:"total_ms"`
	Reachable  bool    `json:"reachable"`
	Error      string  `json:"error,omitempty"`
}

// HTTPProbeOptions configures optional HTTP/HTTPS GET probing.
type HTTPProbeOptions struct {
	Timeout            time.Duration
	InsecureSkipVerify bool
	MaxRedirects       int
	UserAgent          string
}

// HTTPProbe executes a bounded HTTP/HTTPS GET request against rawURL, measuring TTFB and total latency.
func HTTPProbe(ctx context.Context, rawURL string, opts HTTPProbeOptions) HTTPProbeResult {
	targetURL := strings.TrimSpace(rawURL)
	if targetURL == "" {
		return HTTPProbeResult{Error: "empty http url"}
	}
	if !strings.Contains(targetURL, "://") {
		targetURL = "https://" + targetURL
	}
	parsed, err := url.Parse(targetURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return HTTPProbeResult{Error: fmt.Sprintf("invalid http url %q", rawURL)}
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	maxRedirects := opts.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = defaultHTTPMaxRedirects
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = "OwnCore.Ping/1.0"
	}

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   clampDuration(timeout/2, 1500*time.Millisecond, 5*time.Second),
			KeepAlive: -1,
		}).DialContext,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   clampDuration(timeout/2, 1500*time.Millisecond, 5*time.Second),
		ResponseHeaderTimeout: timeout,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: opts.InsecureSkipVerify,
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			return nil
		},
	}

	var firstByteNano atomic.Int64
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() {
			firstByteNano.CompareAndSwap(0, time.Now().UnixNano())
		},
	}

	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(probeCtx, trace), http.MethodGet, targetURL, nil)
	if err != nil {
		return HTTPProbeResult{Error: fmt.Sprintf("build request: %v", err)}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		totalMs := round2(float64(time.Since(start).Microseconds()) / 1000.0)
		return HTTPProbeResult{
			TotalMs:   totalMs,
			Reachable: false,
			Error:     err.Error(),
		}
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxHTTPDrainBytes))
	totalMs := round2(float64(time.Since(start).Microseconds()) / 1000.0)

	ttfbMs := totalMs
	if fb := firstByteNano.Load(); fb > 0 {
		delta := time.Duration(fb - start.UnixNano())
		if delta >= 0 {
			ttfbMs = round2(float64(delta.Microseconds()) / 1000.0)
		}
	}

	res := HTTPProbeResult{
		StatusCode: resp.StatusCode,
		TTFBMs:     ttfbMs,
		TotalMs:    totalMs,
		Reachable:  resp.StatusCode >= 100 && resp.StatusCode < 500,
	}
	if resp.StatusCode >= 500 {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return res
}
