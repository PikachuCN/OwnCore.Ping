//go:build !windows

package network

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"

	"owncore.ping/internal/model"
)

const (
	protoICMP   = 1
	protoICMPv6 = 58
)

var (
	unixICMPPayload = []byte("OwnCorePing-ICMP-Probe-Payload32")
	unixEchoIDSeq   atomic.Uint32
)

// DetectICMPCapability probes available ICMP ping and traceroute mechanisms on Unix systems:
// unprivileged DGRAM socket -> raw ICMP socket -> system ping/traceroute fallback -> none.
func DetectICMPCapability() (icmpMode, traceMode string, canICMP, canTrace bool) {
	if conn, err := icmp.ListenPacket("udp4", "0.0.0.0"); err == nil {
		_ = conn.Close()
		icmpMode = "dgram"
		canICMP = true
	} else if conn, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0"); err == nil {
		_ = conn.Close()
		icmpMode = "raw"
		canICMP = true
	} else if _, err := exec.LookPath("ping"); err == nil {
		icmpMode = "exec"
		canICMP = true
	} else {
		icmpMode = "none"
	}

	if conn, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0"); err == nil {
		_ = conn.Close()
		traceMode = "native"
		canTrace = true
	} else if hasAnyCommand("traceroute", "mtr", "tracepath") {
		traceMode = "exec"
		canTrace = true
	} else {
		traceMode = "none"
	}
	return icmpMode, traceMode, canICMP, canTrace
}

func hasAnyCommand(names ...string) bool {
	for _, name := range names {
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

// PingIP sends count ICMP Echo probes on Unix systems, preferring unprivileged DGRAM ICMP,
// falling back to raw ICMP, and finally falling back to the system ping utility.
func PingIP(ctx context.Context, ip string, count int, timeout time.Duration) (minMs, avgMs, maxMs, jitterMs, packetLossPct float64, err error) {
	addr, parseErr := parseTargetIP(ip)
	if parseErr != nil {
		return 0, 0, 0, 0, 100, parseErr
	}
	if count <= 0 {
		count = 5
	}
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}

	minMs, avgMs, maxMs, jitterMs, packetLossPct, err = pingNativeUnix(ctx, addr, count, timeout)
	if err == nil {
		return minMs, avgMs, maxMs, jitterMs, packetLossPct, nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return 0, 0, 0, 0, 100, err
	}

	// Graceful fallback to system ping command when neither DGRAM nor raw ICMP sockets are allowed.
	return pingExecFallback(ctx, addr, count, timeout)
}

func pingNativeUnix(ctx context.Context, addr netip.Addr, count int, timeout time.Duration) (minMs, avgMs, maxMs, jitterMs, packetLossPct float64, err error) {
	isV6 := addr.Is6()
	var (
		conn    *icmp.PacketConn
		isDgram bool
		proto   int
		reqType icmp.Type
		repType icmp.Type
		dst     net.Addr
	)

	if isV6 {
		proto = protoICMPv6
		reqType = ipv6.ICMPTypeEchoRequest
		repType = ipv6.ICMPTypeEchoReply
		if c, e := icmp.ListenPacket("udp6", "::"); e == nil {
			conn = c
			isDgram = true
			dst = &net.UDPAddr{IP: net.IP(addr.AsSlice())}
		} else if c, e := icmp.ListenPacket("ip6:ipv6-icmp", "::"); e == nil {
			conn = c
			dst = &net.IPAddr{IP: net.IP(addr.AsSlice())}
		} else {
			return 0, 0, 0, 0, 100, fmt.Errorf("icmpv6 socket unavailable: %w", e)
		}
	} else {
		proto = protoICMP
		reqType = ipv4.ICMPTypeEcho
		repType = ipv4.ICMPTypeEchoReply
		if c, e := icmp.ListenPacket("udp4", "0.0.0.0"); e == nil {
			conn = c
			isDgram = true
			dst = &net.UDPAddr{IP: net.IP(addr.AsSlice())}
		} else if c, e := icmp.ListenPacket("ip4:icmp", "0.0.0.0"); e == nil {
			conn = c
			dst = &net.IPAddr{IP: net.IP(addr.AsSlice())}
		} else {
			return 0, 0, 0, 0, 100, fmt.Errorf("icmpv4 socket unavailable: %w", e)
		}
	}
	defer conn.Close()

	echoID := nextEchoID()
	targetStr := addr.String()
	buf := make([]byte, 1500)
	rtts := make([]float64, 0, count)
	sent := 0

pingLoop:
	for seq := 1; seq <= count; seq++ {
		if ctx.Err() != nil {
			if sent == 0 {
				return 0, 0, 0, 0, 100, ctx.Err()
			}
			break
		}

		probeTimeout := clampTimeoutToContext(ctx, timeout)
		if probeTimeout <= 0 {
			if sent == 0 {
				return 0, 0, 0, 0, 100, context.DeadlineExceeded
			}
			break
		}

		msg := icmp.Message{
			Type: reqType,
			Code: 0,
			Body: &icmp.Echo{
				ID:   echoID,
				Seq:  seq,
				Data: unixICMPPayload,
			},
		}
		wire, mErr := msg.Marshal(nil)
		if mErr != nil {
			return 0, 0, 0, 0, 100, mErr
		}

		start := time.Now()
		deadline := start.Add(probeTimeout)
		if err := conn.SetDeadline(deadline); err != nil {
			return 0, 0, 0, 0, 100, err
		}
		if _, err := conn.WriteTo(wire, dst); err != nil {
			return 0, 0, 0, 0, 100, err
		}
		sent++

		for {
			if ctx.Err() != nil {
				break pingLoop
			}
			n, peer, rErr := conn.ReadFrom(buf)
			if rErr != nil {
				var ne net.Error
				if errors.As(rErr, &ne) && ne.Timeout() {
					break
				}
				break
			}
			elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
			rm, pErr := icmp.ParseMessage(proto, buf[:n])
			if pErr != nil || rm.Type != repType {
				continue
			}
			echo, ok := rm.Body.(*icmp.Echo)
			if !ok || echo.Seq != seq {
				continue
			}
			// On Linux DGRAM sockets the kernel rewrites Echo.ID; in raw mode validate ID + peer IP.
			if !isDgram {
				if echo.ID != echoID {
					continue
				}
				if peerIP := peerAddrIP(peer); peerIP != "" && peerIP != targetStr {
					continue
				}
			}
			rtts = append(rtts, round2(elapsedMs))
			break
		}

		if seq < count {
			select {
			case <-ctx.Done():
				break pingLoop
			case <-time.After(40 * time.Millisecond):
			}
		}
	}

	if sent == 0 {
		return 0, 0, 0, 0, 100, ctx.Err()
	}
	lost := sent - len(rtts)
	packetLossPct = round2(float64(lost) * 100.0 / float64(sent))
	if len(rtts) == 0 {
		return 0, 0, 0, 0, packetLossPct, nil
	}
	minMs, avgMs, maxMs, jitterMs = computeRTTStats(rtts)
	return minMs, avgMs, maxMs, jitterMs, packetLossPct, nil
}

func pingExecFallback(ctx context.Context, addr netip.Addr, count int, timeout time.Duration) (minMs, avgMs, maxMs, jitterMs, packetLossPct float64, err error) {
	bin := "ping"
	if addr.Is6() && runtime.GOOS == "darwin" {
		if _, lpErr := exec.LookPath("ping6"); lpErr == nil {
			bin = "ping6"
		}
	}
	if _, lpErr := exec.LookPath(bin); lpErr != nil {
		return 0, 0, 0, 0, 100, fmt.Errorf("system %s not found: %w", bin, lpErr)
	}

	perProbeSec := int(math.Ceil(timeout.Seconds()))
	if perProbeSec < 1 {
		perProbeSec = 1
	}

	args := make([]string, 0, 10)
	if addr.Is6() && bin == "ping" {
		args = append(args, "-6")
	}
	args = append(args, "-n", "-c", strconv.Itoa(count))
	if runtime.GOOS == "darwin" {
		args = append(args, "-W", strconv.Itoa(int(timeout/time.Millisecond)))
	} else {
		args = append(args, "-W", strconv.Itoa(perProbeSec))
	}
	args = append(args, addr.String())

	totalTimeout := time.Duration(count)*timeout + 2*time.Second
	cmdCtx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, bin, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()

	minMs, avgMs, maxMs, jitterMs, packetLossPct, parsed := parsePingOutput(out.String(), count)
	if parsed {
		return minMs, avgMs, maxMs, jitterMs, packetLossPct, nil
	}
	if runErr != nil {
		return 0, 0, 0, 0, 100, fmt.Errorf("ping exec failed: %w", runErr)
	}
	return 0, 0, 0, 0, 100, errors.New("unable to parse ping output")
}

// TracerouteIP traces the network path on Unix systems using native raw ICMP TTL probing
// with concurrent windowing, falling back to system traceroute/mtr/tracepath if unprivileged.
func TracerouteIP(ctx context.Context, ip string, maxHops int, timeout time.Duration) ([]model.RouteHop, error) {
	addr, parseErr := parseTargetIP(ip)
	if parseErr != nil {
		return nil, parseErr
	}
	if maxHops <= 0 {
		maxHops = 30
	}
	if maxHops > 64 {
		maxHops = 64
	}
	if timeout <= 0 {
		timeout = 1200 * time.Millisecond
	}

	hops, err := tracerouteNativeUnix(ctx, addr, maxHops, timeout)
	if err == nil {
		return hops, nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return hops, err
	}

	return tracerouteExecFallback(ctx, addr, maxHops, timeout)
}

func tracerouteNativeUnix(ctx context.Context, addr netip.Addr, maxHops int, timeout time.Duration) ([]model.RouteHop, error) {
	// Verify raw ICMP permission once before launching windowed probes.
	networkName, listenAddr := "ip4:icmp", "0.0.0.0"
	if addr.Is6() {
		networkName, listenAddr = "ip6:ipv6-icmp", "::"
	}
	testConn, err := icmp.ListenPacket(networkName, listenAddr)
	if err != nil {
		return nil, fmt.Errorf("raw icmp unavailable: %w", err)
	}
	_ = testConn.Close()

	const (
		windowSize        = 6
		maxConsecTimeouts = 5
		probesPerHop      = 2
	)

	targetStr := addr.String()
	hops := make([]model.RouteHop, 0, maxHops)
	consecutiveTimeouts := 0

	type hopRes struct {
		hop     model.RouteHop
		reached bool
		err     error
	}

	for startTTL := 1; startTTL <= maxHops; startTTL += windowSize {
		if ctx.Err() != nil {
			return hops, ctx.Err()
		}

		endTTL := startTTL + windowSize - 1
		if endTTL > maxHops {
			endTTL = maxHops
		}
		count := endTTL - startTTL + 1
		results := make([]hopRes, count)

		var wg sync.WaitGroup
		for idx := 0; idx < count; idx++ {
			ttl := startTTL + idx
			wg.Add(1)
			go func(slot, hopTTL int) {
				defer wg.Done()
				h, reached, hErr := traceSingleHopUnix(ctx, addr, targetStr, hopTTL, probesPerHop, timeout)
				results[slot] = hopRes{hop: h, reached: reached, err: hErr}
			}(idx, ttl)
		}
		wg.Wait()

		for _, r := range results {
			if r.err != nil {
				return hops, r.err
			}
			hops = append(hops, r.hop)
			if r.reached {
				return hops, nil
			}
			if r.hop.Timeout {
				consecutiveTimeouts++
				if consecutiveTimeouts >= maxConsecTimeouts {
					return hops, nil
				}
			} else {
				consecutiveTimeouts = 0
			}
		}
	}

	return hops, nil
}

func traceSingleHopUnix(
	ctx context.Context,
	addr netip.Addr,
	targetStr string,
	ttl int,
	probes int,
	timeout time.Duration,
) (model.RouteHop, bool, error) {
	isV6 := addr.Is6()
	networkName, listenAddr := "ip4:icmp", "0.0.0.0"
	proto := protoICMP
	reqType := icmp.Type(ipv4.ICMPTypeEcho)
	if isV6 {
		networkName, listenAddr = "ip6:ipv6-icmp", "::"
		proto = protoICMPv6
		reqType = ipv6.ICMPTypeEchoRequest
	}

	conn, err := icmp.ListenPacket(networkName, listenAddr)
	if err != nil {
		return model.RouteHop{TTL: ttl, Timeout: true}, false, err
	}
	defer conn.Close()

	if isV6 {
		if err := conn.IPv6PacketConn().SetHopLimit(ttl); err != nil {
			return model.RouteHop{TTL: ttl, Timeout: true}, false, err
		}
	} else {
		if err := conn.IPv4PacketConn().SetTTL(ttl); err != nil {
			return model.RouteHop{TTL: ttl, Timeout: true}, false, err
		}
	}

	dst := &net.IPAddr{IP: net.IP(addr.AsSlice())}
	echoID := nextEchoID()
	buf := make([]byte, 1500)

	var (
		bestIP   string
		reached  bool
		rttSum   float64
		rttCount int
		bestRTT  float64
	)

	for seq := 1; seq <= probes; seq++ {
		if ctx.Err() != nil {
			return model.RouteHop{TTL: ttl, Timeout: true}, false, ctx.Err()
		}
		probeTimeout := clampTimeoutToContext(ctx, timeout)
		if probeTimeout <= 0 {
			return model.RouteHop{TTL: ttl, Timeout: true}, false, context.DeadlineExceeded
		}

		msg := icmp.Message{
			Type: reqType,
			Code: 0,
			Body: &icmp.Echo{
				ID:   echoID,
				Seq:  seq,
				Data: unixICMPPayload,
			},
		}
		wire, mErr := msg.Marshal(nil)
		if mErr != nil {
			return model.RouteHop{TTL: ttl, Timeout: true}, false, mErr
		}

		start := time.Now()
		_ = conn.SetDeadline(start.Add(probeTimeout))
		if _, wErr := conn.WriteTo(wire, dst); wErr != nil {
			continue
		}

		for {
			n, peer, rErr := conn.ReadFrom(buf)
			if rErr != nil {
				break
			}
			elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
			hopIP := peerAddrIP(peer)
			matched, isReached := matchTraceReply(proto, isV6, buf[:n], echoID, seq)
			if !matched || hopIP == "" {
				continue
			}
			if hopIP == targetStr {
				isReached = true
			}
			rtt := round2(elapsedMs)
			if bestIP == "" || (isReached && !reached) {
				bestIP = hopIP
				reached = isReached
				bestRTT = rtt
				rttSum = rtt
				rttCount = 1
			} else if hopIP == bestIP {
				rttSum += rtt
				rttCount++
				if rtt < bestRTT {
					bestRTT = rtt
				}
			} else if rtt < bestRTT && !reached {
				bestIP = hopIP
				bestRTT = rtt
				rttSum = rtt
				rttCount = 1
			}
			if isReached {
				reached = true
			}
			break
		}
	}

	if bestIP == "" {
		return model.RouteHop{TTL: ttl, Timeout: true}, false, nil
	}
	avgRTT := bestRTT
	if rttCount > 0 {
		avgRTT = round2(rttSum / float64(rttCount))
	}
	return model.RouteHop{
		TTL:       ttl,
		IP:        bestIP,
		Timeout:   false,
		RTTMs:     avgRTT,
		IsPrivate: isPrivateIP(bestIP),
	}, reached, nil
}

func matchTraceReply(proto int, isV6 bool, pkt []byte, wantID, wantSeq int) (matched bool, reached bool) {
	rm, err := icmp.ParseMessage(proto, pkt)
	if err != nil {
		return false, false
	}

	switch body := rm.Body.(type) {
	case *icmp.Echo:
		if (isV6 && rm.Type == ipv6.ICMPTypeEchoReply) || (!isV6 && rm.Type == ipv4.ICMPTypeEchoReply) {
			if body.ID == wantID && body.Seq == wantSeq {
				return true, true
			}
		}
	case *icmp.TimeExceeded:
		if matchQuotedICMP(isV6, body.Data, wantID, wantSeq) {
			return true, false
		}
	case *icmp.DstUnreach:
		if matchQuotedICMP(isV6, body.Data, wantID, wantSeq) {
			return true, true
		}
	}
	return false, false
}

func matchQuotedICMP(isV6 bool, quoted []byte, wantID, wantSeq int) bool {
	if isV6 {
		// IPv6 header is fixed 40 bytes, followed by 8-byte ICMPv6 header (type, code, csum, id, seq).
		if len(quoted) < 48 {
			return false
		}
		origID := int(binary.BigEndian.Uint16(quoted[44:46]))
		origSeq := int(binary.BigEndian.Uint16(quoted[46:48]))
		return origID == wantID && origSeq == wantSeq
	}
	// IPv4 header length = IHL * 4 (min 20 bytes), followed by 8-byte ICMP header.
	if len(quoted) < 28 {
		return false
	}
	ihl := int(quoted[0]&0x0f) * 4
	if ihl < 20 || len(quoted) < ihl+8 {
		return false
	}
	origID := int(binary.BigEndian.Uint16(quoted[ihl+4 : ihl+6]))
	origSeq := int(binary.BigEndian.Uint16(quoted[ihl+6 : ihl+8]))
	return origID == wantID && origSeq == wantSeq
}

func tracerouteExecFallback(ctx context.Context, addr netip.Addr, maxHops int, timeout time.Duration) ([]model.RouteHop, error) {
	waitSec := int(math.Ceil(timeout.Seconds()))
	if waitSec < 1 {
		waitSec = 1
	}
	if waitSec > 3 {
		waitSec = 3
	}

	type candidate struct {
		bin  string
		args []string
	}
	var candidates []candidate

	if _, err := exec.LookPath("traceroute"); err == nil {
		args := []string{"-n", "-q", "2", "-w", strconv.Itoa(waitSec), "-m", strconv.Itoa(maxHops)}
		if addr.Is6() {
			args = append([]string{"-6"}, args...)
		}
		args = append(args, addr.String())
		candidates = append(candidates, candidate{bin: "traceroute", args: args})
	}
	if _, err := exec.LookPath("mtr"); err == nil {
		args := []string{"-n", "-r", "-c", "2", "-m", strconv.Itoa(maxHops), addr.String()}
		candidates = append(candidates, candidate{bin: "mtr", args: args})
	}
	if _, err := exec.LookPath("tracepath"); err == nil {
		args := []string{"-n", "-m", strconv.Itoa(maxHops), addr.String()}
		candidates = append(candidates, candidate{bin: "tracepath", args: args})
	}

	if len(candidates) == 0 {
		return nil, errors.New("no native raw ICMP permission and no traceroute/mtr/tracepath command found")
	}

	totalTimeout := clampDuration(time.Duration(maxHops)*timeout/2, 8*time.Second, 30*time.Second)
	var lastErr error
	for _, cand := range candidates {
		cmdCtx, cancel := context.WithTimeout(ctx, totalTimeout)
		cmd := exec.CommandContext(cmdCtx, cand.bin, cand.args...)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		runErr := cmd.Run()
		cancel()

		hops := parseTracerouteOutput(out.String())
		if len(hops) > 0 {
			return hops, nil
		}
		if runErr != nil {
			lastErr = fmt.Errorf("%s failed: %w", cand.bin, runErr)
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("traceroute fallback returned no hops")
}

func peerAddrIP(peer net.Addr) string {
	switch a := peer.(type) {
	case *net.IPAddr:
		if addr, ok := netip.AddrFromSlice(a.IP); ok {
			return addr.Unmap().String()
		}
	case *net.UDPAddr:
		if addr, ok := netip.AddrFromSlice(a.IP); ok {
			return addr.Unmap().String()
		}
	}
	if peer != nil {
		if addr, err := netip.ParseAddr(cleanHostString(peer.String())); err == nil {
			return addr.Unmap().String()
		}
	}
	return ""
}

func nextEchoID() int {
	base := uint32(os.Getpid() & 0x7fff)
	step := unixEchoIDSeq.Add(1)
	id := int((base + step) & 0xffff)
	if id == 0 {
		id = 1
	}
	return id
}
