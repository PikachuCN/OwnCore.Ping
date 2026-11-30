package network

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"owncore.ping/internal/model"
)

// ProbeOptions controls one target probe round or on-demand traceroute execution.
type ProbeOptions struct {
	ProbeNodeID        string
	OriginCountry      string
	Samples            int
	Timeout            time.Duration
	MaxTraceHops       int
	RunTrace           bool
	HTTPInsecureVerify bool
}

// ProbeResult bundles the measurement sample and optional traceroute snapshot of one probe round.
type ProbeResult struct {
	Sample model.ProbeSample
	Trace  *model.TracerouteSnapshot
}

// Prober executes unified DNS, TCPing, ICMP Ping, HTTP/HTTPS, and Traceroute probes
// with optional offline GeoIP/ASN enrichment.
type Prober struct {
	geo GeoResolver
}

// NewProber constructs a Prober backed by an optional GeoResolver (nil is valid on lightweight remote probes).
func NewProber(geo GeoResolver) *Prober {
	return &Prober{geo: geo}
}

// DetectNodeCapabilities probes the current host's OS, arch, and ICMP/Traceroute privileges.
func DetectNodeCapabilities(canHostMetrics bool) model.NodeCapabilities {
	icmpMode, traceMode, canICMP, canTrace := DetectICMPCapability()
	return model.NodeCapabilities{
		ICMPMode:       icmpMode,
		TraceMode:      traceMode,
		CanICMP:        canICMP,
		CanTrace:       canTrace,
		CanHTTP:        true,
		CanHostMetrics: canHostMetrics,
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
	}
}

// ProbeTarget executes one probe round against a single ServerTarget:
// DNS resolution -> optional TCPing -> optional ICMP Ping -> optional HTTP/HTTPS -> optional Traceroute.
func (p *Prober) ProbeTarget(ctx context.Context, target model.ServerTarget, opts ProbeOptions) ProbeResult {
	if ctx == nil {
		ctx = context.Background()
	}

	samples := opts.Samples
	if samples <= 0 {
		samples = 3
	}
	if samples > 10 {
		samples = 10
	}
	baseTimeout := opts.Timeout
	if baseTimeout <= 0 {
		baseTimeout = 5 * time.Second
	}
	maxHops := opts.MaxTraceHops
	if maxHops <= 0 {
		maxHops = 30
	}

	dnsTimeout := clampDuration(baseTimeout, 1500*time.Millisecond, 5*time.Second)
	tcpTimeout := clampDuration(baseTimeout, 1200*time.Millisecond, 4*time.Second)
	pingTimeout := clampDuration(baseTimeout/2, 900*time.Millisecond, 2500*time.Millisecond)
	httpTimeout := clampDuration(baseTimeout, 2*time.Second, 10*time.Second)

	now := time.Now().UTC()
	sample := model.ProbeSample{
		ServerID:    target.ID,
		ProbeNodeID: opts.ProbeNodeID,
		TsUnix:      now.Unix(),
		Timestamp:   now.Format(time.RFC3339),
	}

	// 1. DNS resolution
	host := cleanHostString(target.Host)
	resolvedIP, dnsMs, dnsErr := MeasureDNS(ctx, host, dnsTimeout)
	sample.DNSMs = dnsMs
	sample.ResolvedIP = resolvedIP

	if resolvedIP == "" {
		// Allow HTTP-only targets whose URL carries its own host even if target.Host was empty.
		if target.EnableHTTP && strings.TrimSpace(target.HTTPURL) != "" && !target.EnableTCP && !target.EnableICMP {
			httpRes := HTTPProbe(ctx, target.HTTPURL, HTTPProbeOptions{
				Timeout:            httpTimeout,
				InsecureSkipVerify: opts.HTTPInsecureVerify,
			})
			sample.HTTPStatus = httpRes.StatusCode
			sample.HTTPMs = httpRes.TotalMs
			sample.Reachable = httpRes.Reachable
			if httpRes.Reachable {
				sample.EffectiveMs = httpRes.TotalMs
				sample.EffectiveLossPct = 0
			} else {
				sample.EffectiveLossPct = 100
				sample.ErrorMsg = httpRes.Error
			}
			return ProbeResult{Sample: sample}
		}

		if dnsErr != nil {
			sample.ErrorMsg = fmt.Sprintf("DNS 解析失败: %v", dnsErr)
		} else {
			sample.ErrorMsg = "无法解析目标主机 IP"
		}
		sample.TCPFailPct = 100
		sample.ICMPLossPct = 100
		sample.EffectiveLossPct = 100
		return ProbeResult{Sample: sample}
	}

	// 2. TCPing
	tcpAttempted := false
	tcpOK := false
	if target.EnableTCP && target.TCPPort > 0 && ctx.Err() == nil {
		tcpAttempted = true
		tcpMin, tcpAvg, tcpMax, tcpJitter, tcpFail, ok := TCPing(ctx, resolvedIP, target.TCPPort, samples, tcpTimeout)
		sample.TCPMinMs = tcpMin
		sample.TCPAvgMs = tcpAvg
		sample.TCPMaxMs = tcpMax
		sample.TCPJitterMs = tcpJitter
		sample.TCPFailPct = tcpFail
		tcpOK = ok
		if tcpOK {
			sample.Reachable = true
		}
	}

	// 3. ICMP Ping
	icmpAttempted := false
	icmpErrOccurred := false
	icmpOK := false
	if target.EnableICMP && ctx.Err() == nil {
		icmpAttempted = true
		icmpMin, icmpAvg, icmpMax, icmpJitter, lossPct, pingErr := PingIP(ctx, resolvedIP, samples, pingTimeout)
		if pingErr == nil {
			sample.ICMPMinMs = icmpMin
			sample.ICMPAvgMs = icmpAvg
			sample.ICMPMaxMs = icmpMax
			sample.ICMPJitterMs = icmpJitter
			sample.ICMPLossPct = lossPct
			if lossPct < 100 {
				icmpOK = true
				sample.Reachable = true
			}
		} else {
			icmpErrOccurred = true
			sample.ICMPLossPct = 100
			if !tcpOK && sample.ErrorMsg == "" {
				sample.ErrorMsg = fmt.Sprintf("ICMP 探测不可用: %v", pingErr)
			}
		}
	}

	// 4. Optional HTTP/HTTPS Probe
	httpAttempted := false
	var httpRes HTTPProbeResult
	if target.EnableHTTP && strings.TrimSpace(target.HTTPURL) != "" && ctx.Err() == nil {
		httpAttempted = true
		httpRes = HTTPProbe(ctx, target.HTTPURL, HTTPProbeOptions{
			Timeout:            httpTimeout,
			InsecureSkipVerify: opts.HTTPInsecureVerify,
		})
		sample.HTTPStatus = httpRes.StatusCode
		sample.HTTPMs = httpRes.TotalMs
		if !tcpAttempted && !icmpAttempted {
			sample.Reachable = httpRes.Reachable
		} else if httpRes.Reachable {
			sample.Reachable = true
		}
		if !httpRes.Reachable && httpRes.Error != "" && sample.ErrorMsg == "" {
			sample.ErrorMsg = fmt.Sprintf("HTTP 探测失败: %s", httpRes.Error)
		}
	}

	// 5. Combined effective latency, jitter, and packet loss
	hasTCP := tcpAttempted && tcpOK && sample.TCPAvgMs > 0
	hasICMP := icmpAttempted && !icmpErrOccurred && icmpOK && sample.ICMPAvgMs > 0 && sample.ICMPLossPct < 100
	hasHTTP := httpAttempted && httpRes.Reachable && sample.HTTPMs > 0

	switch {
	case hasTCP && hasICMP:
		sample.EffectiveMs = round2(0.7*sample.TCPAvgMs + 0.3*sample.ICMPAvgMs)
		sample.EffectiveJitterMs = round2(0.7*sample.TCPJitterMs + 0.3*sample.ICMPJitterMs)
		sample.EffectiveLossPct = round2(0.6*sample.TCPFailPct + 0.4*sample.ICMPLossPct)
	case hasTCP:
		sample.EffectiveMs = sample.TCPAvgMs
		sample.EffectiveJitterMs = sample.TCPJitterMs
		// If TCP is 100% healthy while ICMP is 100% dropped, treat ICMP as firewalled.
		if icmpAttempted && !icmpErrOccurred && sample.TCPFailPct == 0 && sample.ICMPLossPct >= 100 {
			sample.EffectiveLossPct = 0
		} else if icmpAttempted && !icmpErrOccurred && sample.ICMPLossPct < 100 {
			sample.EffectiveLossPct = round2(0.6*sample.TCPFailPct + 0.4*sample.ICMPLossPct)
		} else {
			sample.EffectiveLossPct = sample.TCPFailPct
		}
	case hasICMP:
		sample.EffectiveMs = sample.ICMPAvgMs
		sample.EffectiveJitterMs = sample.ICMPJitterMs
		sample.EffectiveLossPct = sample.ICMPLossPct
	case hasHTTP:
		sample.EffectiveMs = sample.HTTPMs
		sample.EffectiveJitterMs = 0
		sample.EffectiveLossPct = 0
	default:
		sample.EffectiveLossPct = 100
	}

	if !sample.Reachable && sample.ErrorMsg == "" {
		switch {
		case tcpAttempted && icmpAttempted:
			sample.ErrorMsg = "TCP 与 ICMP 均不可达"
		case tcpAttempted:
			sample.ErrorMsg = "TCP 握手不可达"
		case icmpAttempted:
			sample.ErrorMsg = "ICMP 不可达"
		case httpAttempted:
			sample.ErrorMsg = "HTTP 探测不可达"
		default:
			sample.ErrorMsg = "未启用任何探测协议"
		}
	}

	// 6. Optional Traceroute (with GeoIP enrichment when p.geo is configured)
	var traceSnap *model.TracerouteSnapshot
	if opts.RunTrace && target.EnableTrace && sample.Reachable && ctx.Err() == nil {
		snap, err := p.TraceTarget(ctx, target.ID, target.Host, resolvedIP, opts)
		if err == nil && len(snap.Hops) > 0 {
			traceSnap = &snap
		}
	}

	return ProbeResult{
		Sample: sample,
		Trace:  traceSnap,
	}
}

// TraceTarget runs a traceroute against host/resolvedIP and enriches it when GeoResolver is available.
func (p *Prober) TraceTarget(
	ctx context.Context,
	serverID string,
	host string,
	resolvedIP string,
	opts ProbeOptions,
) (model.TracerouteSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	baseTimeout := opts.Timeout
	if baseTimeout <= 0 {
		baseTimeout = 5 * time.Second
	}
	maxHops := opts.MaxTraceHops
	if maxHops <= 0 {
		maxHops = 30
	}

	ip := strings.TrimSpace(resolvedIP)
	if ip == "" {
		dnsIP, _, err := MeasureDNS(ctx, host, clampDuration(baseTimeout, 1500*time.Millisecond, 5*time.Second))
		if err != nil {
			return model.TracerouteSnapshot{}, fmt.Errorf("resolve %q for trace: %w", host, err)
		}
		ip = dnsIP
	}

	traceTimeout := clampDuration(baseTimeout/2, 850*time.Millisecond, 1800*time.Millisecond)
	hops, err := TracerouteIP(ctx, ip, maxHops, traceTimeout)
	if err != nil && len(hops) == 0 {
		return model.TracerouteSnapshot{}, err
	}

	now := time.Now().UTC()
	snap := model.TracerouteSnapshot{
		ServerID:    serverID,
		ProbeNodeID: opts.ProbeNodeID,
		TsUnix:      now.Unix(),
		Timestamp:   now.Format(time.RFC3339),
		ResolvedIP:  ip,
		HopCount:    len(hops),
		Hops:        hops,
	}

	if p.geo != nil {
		EnrichTraceroute(&snap, opts.OriginCountry, p.geo)
	}
	return snap, nil
}

// ProbeTargets probes all enabled targets concurrently up to concurrency workers and collects samples and traces.
func (p *Prober) ProbeTargets(
	ctx context.Context,
	targets []model.ServerTarget,
	opts ProbeOptions,
	concurrency int,
) ([]model.ProbeSample, []model.TracerouteSnapshot) {
	enabled := make([]model.ServerTarget, 0, len(targets))
	for _, t := range targets {
		if t.Enabled {
			enabled = append(enabled, t)
		}
	}
	if len(enabled) == 0 {
		return nil, nil
	}

	if concurrency <= 0 {
		concurrency = 8
	}
	if concurrency > len(enabled) {
		concurrency = len(enabled)
	}

	jobs := make(chan model.ServerTarget, len(enabled))
	for _, t := range enabled {
		jobs <- t
	}
	close(jobs)

	var (
		mu      sync.Mutex
		samples = make([]model.ProbeSample, 0, len(enabled))
		traces  = make([]model.TracerouteSnapshot, 0)
		wg      sync.WaitGroup
	)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				if ctx.Err() != nil {
					return
				}
				res := p.ProbeTarget(ctx, t, opts)
				mu.Lock()
				samples = append(samples, res.Sample)
				if res.Trace != nil {
					traces = append(traces, *res.Trace)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return samples, traces
}
