//go:build windows

package network

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"owncore.ping/internal/model"
)

var (
	modIphlpapi         = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFile  = modIphlpapi.NewProc("IcmpCreateFile")
	procIcmpCloseHandle = modIphlpapi.NewProc("IcmpCloseHandle")
	procIcmpSendEcho    = modIphlpapi.NewProc("IcmpSendEcho")
	procIcmp6CreateFile = modIphlpapi.NewProc("Icmp6CreateFile")
	procIcmp6SendEcho2  = modIphlpapi.NewProc("Icmp6SendEcho2")
)

const (
	ipSuccess             uint32 = 0
	ipDestNetUnreachable  uint32 = 11002
	ipDestHostUnreachable uint32 = 11003
	ipDestProtUnreachable uint32 = 11004
	ipDestPortUnreachable uint32 = 11005
	ipReqTimedOut         uint32 = 11010
	ipTTLExpiredTransit   uint32 = 11013
	ipTTLExpiredReassem   uint32 = 11014
)

var icmpPayload = []byte("OwnCorePing-ICMP-Probe-Payload32")

// ipOptionInformation mirrors Win32 IP_OPTION_INFORMATION (16 bytes on 64-bit, 8 bytes on 32-bit).
type ipOptionInformation struct {
	TTL         uint8
	Tos         uint8
	Flags       uint8
	OptionsSize uint8
	OptionsData uintptr
}

// icmpEchoReply mirrors Win32 ICMP_ECHO_REPLY (40 bytes on 64-bit, 28 bytes on 32-bit).
type icmpEchoReply struct {
	Address       uint32
	Status        uint32
	RoundTripTime uint32
	DataSize      uint16
	Reserved      uint16
	Data          uintptr
	Options       ipOptionInformation
}

// rawSockaddrInet6 mirrors WinSock2 SOCKADDR_IN6 (28 bytes).
type rawSockaddrInet6 struct {
	Family   uint16
	Port     uint16
	FlowInfo uint32
	Addr     [16]byte
	ScopeID  uint32
}

type icmpProbeOutcome struct {
	responded bool
	reached   bool
	hopIP     string
	rttMs     float64
	status    uint32
	err       error
}

// DetectICMPCapability probes whether Windows native iphlpapi.dll ICMP handles can be opened.
func DetectICMPCapability() (icmpMode, traceMode string, canICMP, canTrace bool) {
	if err := checkICMPDLL(false); err != nil {
		return "none", "none", false, false
	}
	handle, _, _ := procIcmpCreateFile.Call()
	if handle == 0 || handle == uintptr(windows.InvalidHandle) {
		return "none", "none", false, false
	}
	_, _, _ = procIcmpCloseHandle.Call(handle)
	return "win32", "win32", true, true
}

// PingIP sends count ICMP Echo probes to ip via Windows native iphlpapi.dll without Administrator privileges.
// If the host drops all ICMP packets cleanly, packetLossPct is 100 and err is nil.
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

	if err := checkICMPDLL(addr.Is6()); err != nil {
		return 0, 0, 0, 0, 100, err
	}

	rtts := make([]float64, 0, count)
	sent := 0
pingLoop:
	for i := 0; i < count; i++ {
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

		outcome := runSingleICMPProbe(ctx, addr, 0, probeTimeout)
		if outcome.err != nil {
			if errors.Is(outcome.err, context.Canceled) || errors.Is(outcome.err, context.DeadlineExceeded) {
				if sent == 0 {
					return 0, 0, 0, 0, 100, outcome.err
				}
				break
			}
			return 0, 0, 0, 0, 100, outcome.err
		}

		sent++
		if outcome.reached {
			rtts = append(rtts, outcome.rttMs)
		}

		if i+1 < count {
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

// TracerouteIP traces the network path to ip using Windows native iphlpapi.dll with TTL=1..maxHops.
// It uses 2 probes per hop with concurrent TTL windowing for speed and stops early on reaching ip
// or after 5 consecutive all-timeout hops.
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

	if err := checkICMPDLL(addr.Is6()); err != nil {
		return nil, err
	}

	const (
		windowSize        = 8
		maxConsecTimeouts = 5
		probesPerHop      = 2
		probeStaggerDelay = 50 * time.Millisecond
	)

	targetStr := addr.String()
	hops := make([]model.RouteHop, 0, maxHops)
	consecutiveTimeouts := 0

	type hopResult struct {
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
		windowResults := make([]hopResult, count)

		var wg sync.WaitGroup
		for idx := 0; idx < count; idx++ {
			ttl := startTTL + idx
			wg.Add(1)
			go func(slot, hopTTL int) {
				defer wg.Done()
				hop, reached, err := traceSingleHop(ctx, addr, targetStr, hopTTL, probesPerHop, probeStaggerDelay, timeout)
				windowResults[slot] = hopResult{hop: hop, reached: reached, err: err}
			}(idx, ttl)
		}
		wg.Wait()

		for _, res := range windowResults {
			if res.err != nil {
				return hops, res.err
			}
			hops = append(hops, res.hop)
			if res.reached {
				return hops, nil
			}
			if res.hop.Timeout {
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

func traceSingleHop(
	ctx context.Context,
	target netip.Addr,
	targetStr string,
	ttl int,
	probes int,
	stagger time.Duration,
	timeout time.Duration,
) (model.RouteHop, bool, error) {
	if probes <= 0 {
		probes = 2
	}

	outcomes := make([]icmpProbeOutcome, probes)
	var wg sync.WaitGroup
	for i := 0; i < probes; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx > 0 && stagger > 0 {
				select {
				case <-ctx.Done():
					outcomes[idx] = icmpProbeOutcome{err: ctx.Err()}
					return
				case <-time.After(time.Duration(idx) * stagger):
				}
			}
			probeTimeout := clampTimeoutToContext(ctx, timeout)
			if probeTimeout <= 0 {
				outcomes[idx] = icmpProbeOutcome{err: context.DeadlineExceeded}
				return
			}
			outcomes[idx] = runSingleICMPProbe(ctx, target, uint8(ttl), probeTimeout)
		}(i)
	}
	wg.Wait()

	var (
		bestIP   string
		reached  bool
		rttSum   float64
		rttCount int
		bestRTT  float64
		firstErr error
	)

	for _, o := range outcomes {
		if o.err != nil && firstErr == nil {
			firstErr = o.err
		}
		if !o.responded || o.hopIP == "" {
			continue
		}
		isTarget := o.reached || o.hopIP == targetStr
		if bestIP == "" || (isTarget && !reached) {
			bestIP = o.hopIP
			reached = isTarget
			bestRTT = o.rttMs
			rttSum = o.rttMs
			rttCount = 1
			continue
		}
		if o.hopIP == bestIP {
			rttSum += o.rttMs
			rttCount++
			if o.rttMs < bestRTT {
				bestRTT = o.rttMs
			}
		} else if o.rttMs < bestRTT && !reached {
			bestIP = o.hopIP
			bestRTT = o.rttMs
			rttSum = o.rttMs
			rttCount = 1
		}
		if isTarget {
			reached = true
		}
	}

	if bestIP == "" {
		if firstErr != nil {
			return model.RouteHop{TTL: ttl, Timeout: true}, false, firstErr
		}
		return model.RouteHop{
			TTL:     ttl,
			Timeout: true,
		}, false, nil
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

func runSingleICMPProbe(ctx context.Context, addr netip.Addr, ttl uint8, timeout time.Duration) icmpProbeOutcome {
	if ctx.Err() != nil {
		return icmpProbeOutcome{err: ctx.Err()}
	}

	ch := make(chan icmpProbeOutcome, 1)
	go func() {
		if addr.Is6() {
			ch <- sendICMPv6Once(addr, ttl, timeout)
		} else {
			ch <- sendICMPv4Once(addr, ttl, timeout)
		}
	}()

	select {
	case <-ctx.Done():
		return icmpProbeOutcome{err: ctx.Err()}
	case res := <-ch:
		return res
	}
}

func sendICMPv4Once(addr netip.Addr, ttl uint8, timeout time.Duration) icmpProbeOutcome {
	handle, _, callErr := procIcmpCreateFile.Call()
	if handle == 0 || handle == uintptr(windows.InvalidHandle) {
		return icmpProbeOutcome{err: fmt.Errorf("IcmpCreateFile failed: %w", callErr)}
	}
	defer procIcmpCloseHandle.Call(handle)

	ip4 := addr.As4()
	dstAddr := binary.LittleEndian.Uint32(ip4[:])

	var optPtr *ipOptionInformation
	var opt ipOptionInformation
	if ttl > 0 {
		opt.TTL = ttl
		optPtr = &opt
	}

	replySize := int(unsafe.Sizeof(icmpEchoReply{})) + len(icmpPayload) + 128
	replyBuf := make([]byte, replySize)

	timeoutMs := uint32(timeout / time.Millisecond)
	if timeoutMs == 0 {
		timeoutMs = 1
	}

	start := time.Now()
	ret, _, lastErr := procIcmpSendEcho.Call(
		handle,
		uintptr(dstAddr),
		uintptr(unsafe.Pointer(&icmpPayload[0])),
		uintptr(len(icmpPayload)),
		uintptr(unsafe.Pointer(optPtr)),
		uintptr(unsafe.Pointer(&replyBuf[0])),
		uintptr(len(replyBuf)),
		uintptr(timeoutMs),
	)
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	reply := *(*icmpEchoReply)(unsafe.Pointer(&replyBuf[0]))
	runtime.KeepAlive(optPtr)
	runtime.KeepAlive(&replyBuf[0])
	runtime.KeepAlive(icmpPayload)
	if ret == 0 {
		if reply.Address != 0 && (reply.Status == ipTTLExpiredTransit || reply.Status == ipTTLExpiredReassem || reply.Status == ipSuccess) {
			hopIP := uint32ToIPv4(reply.Address)
			return icmpProbeOutcome{
				responded: true,
				reached:   reply.Status == ipSuccess || hopIP == addr.String(),
				hopIP:     hopIP,
				rttMs:     chooseRTTMs(reply.RoundTripTime, elapsedMs),
				status:    reply.Status,
			}
		}
		if errno, ok := lastErr.(windows.Errno); ok {
			switch uint32(errno) {
			case ipReqTimedOut, ipTTLExpiredTransit, ipTTLExpiredReassem,
				ipDestNetUnreachable, ipDestHostUnreachable, ipDestProtUnreachable, ipDestPortUnreachable:
				return icmpProbeOutcome{responded: false, status: uint32(errno)}
			}
		}
		return icmpProbeOutcome{responded: false, status: ipReqTimedOut}
	}

	hopIP := ""
	if reply.Address != 0 {
		hopIP = uint32ToIPv4(reply.Address)
	}
	rttMs := chooseRTTMs(reply.RoundTripTime, elapsedMs)

	switch reply.Status {
	case ipSuccess:
		if hopIP == "" {
			hopIP = addr.String()
		}
		return icmpProbeOutcome{
			responded: true,
			reached:   true,
			hopIP:     hopIP,
			rttMs:     rttMs,
			status:    reply.Status,
		}
	case ipTTLExpiredTransit, ipTTLExpiredReassem:
		return icmpProbeOutcome{
			responded: hopIP != "",
			reached:   false,
			hopIP:     hopIP,
			rttMs:     rttMs,
			status:    reply.Status,
		}
	case ipDestNetUnreachable, ipDestHostUnreachable, ipDestProtUnreachable, ipDestPortUnreachable:
		return icmpProbeOutcome{
			responded: hopIP != "",
			reached:   hopIP == addr.String(),
			hopIP:     hopIP,
			rttMs:     rttMs,
			status:    reply.Status,
		}
	default:
		return icmpProbeOutcome{responded: false, status: reply.Status}
	}
}

func sendICMPv6Once(addr netip.Addr, ttl uint8, timeout time.Duration) icmpProbeOutcome {
	handle, _, callErr := procIcmp6CreateFile.Call()
	if handle == 0 || handle == uintptr(windows.InvalidHandle) {
		return icmpProbeOutcome{err: fmt.Errorf("Icmp6CreateFile failed: %w", callErr)}
	}
	defer procIcmpCloseHandle.Call(handle)

	src := rawSockaddrInet6{Family: windows.AF_INET6}
	dst := rawSockaddrInet6{
		Family: windows.AF_INET6,
		Addr:   addr.As16(),
	}

	var optPtr *ipOptionInformation
	var opt ipOptionInformation
	if ttl > 0 {
		opt.TTL = ttl
		optPtr = &opt
	}

	replyBuf := make([]byte, 512)

	timeoutMs := uint32(timeout / time.Millisecond)
	if timeoutMs == 0 {
		timeoutMs = 1
	}

	start := time.Now()
	ret, _, lastErr := procIcmp6SendEcho2.Call(
		handle,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&src)),
		uintptr(unsafe.Pointer(&dst)),
		uintptr(unsafe.Pointer(&icmpPayload[0])),
		uintptr(len(icmpPayload)),
		uintptr(unsafe.Pointer(optPtr)),
		uintptr(unsafe.Pointer(&replyBuf[0])),
		uintptr(len(replyBuf)),
		uintptr(timeoutMs),
	)
	elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
	runtime.KeepAlive(&src)
	runtime.KeepAlive(&dst)
	runtime.KeepAlive(optPtr)
	runtime.KeepAlive(&replyBuf[0])
	runtime.KeepAlive(icmpPayload)

	var ip6Bytes [16]byte
	copy(ip6Bytes[:], replyBuf[6:22])
	replyAddr := netip.AddrFrom16(ip6Bytes)
	hasReplyAddr := !replyAddr.IsUnspecified()
	status := binary.LittleEndian.Uint32(replyBuf[28:32])
	kernelRTT := binary.LittleEndian.Uint32(replyBuf[32:36])
	rttMs := chooseRTTMs(kernelRTT, elapsedMs)

	if ret == 0 {
		if hasReplyAddr && (status == ipTTLExpiredTransit || status == ipTTLExpiredReassem || status == ipSuccess) {
			hopIP := replyAddr.String()
			return icmpProbeOutcome{
				responded: true,
				reached:   status == ipSuccess || hopIP == addr.String(),
				hopIP:     hopIP,
				rttMs:     rttMs,
				status:    status,
			}
		}
		if errno, ok := lastErr.(windows.Errno); ok {
			return icmpProbeOutcome{responded: false, status: uint32(errno)}
		}
		return icmpProbeOutcome{responded: false, status: ipReqTimedOut}
	}

	hopIP := ""
	if hasReplyAddr {
		hopIP = replyAddr.String()
	}

	switch status {
	case ipSuccess:
		if hopIP == "" {
			hopIP = addr.String()
		}
		return icmpProbeOutcome{
			responded: true,
			reached:   true,
			hopIP:     hopIP,
			rttMs:     rttMs,
			status:    status,
		}
	case ipTTLExpiredTransit, ipTTLExpiredReassem:
		return icmpProbeOutcome{
			responded: hopIP != "",
			reached:   false,
			hopIP:     hopIP,
			rttMs:     rttMs,
			status:    status,
		}
	case ipDestNetUnreachable, ipDestHostUnreachable, ipDestProtUnreachable, ipDestPortUnreachable:
		return icmpProbeOutcome{
			responded: hopIP != "",
			reached:   hopIP == addr.String(),
			hopIP:     hopIP,
			rttMs:     rttMs,
			status:    status,
		}
	default:
		return icmpProbeOutcome{responded: false, status: status}
	}
}

func checkICMPDLL(isIPv6 bool) error {
	if err := modIphlpapi.Load(); err != nil {
		return fmt.Errorf("load iphlpapi.dll: %w", err)
	}
	if err := procIcmpCloseHandle.Find(); err != nil {
		return fmt.Errorf("find IcmpCloseHandle: %w", err)
	}
	if isIPv6 {
		if err := procIcmp6CreateFile.Find(); err != nil {
			return fmt.Errorf("find Icmp6CreateFile: %w", err)
		}
		if err := procIcmp6SendEcho2.Find(); err != nil {
			return fmt.Errorf("find Icmp6SendEcho2: %w", err)
		}
		return nil
	}
	if err := procIcmpCreateFile.Find(); err != nil {
		return fmt.Errorf("find IcmpCreateFile: %w", err)
	}
	if err := procIcmpSendEcho.Find(); err != nil {
		return fmt.Errorf("find IcmpSendEcho: %w", err)
	}
	return nil
}

func uint32ToIPv4(v uint32) string {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b).String()
}

func chooseRTTMs(kernelMs uint32, elapsedMs float64) float64 {
	if kernelMs == 0 {
		if elapsedMs < 0 {
			return 0
		}
		return round2(elapsedMs)
	}
	kf := float64(kernelMs)
	if math.Abs(elapsedMs-kf) > 5.0 {
		return round2(kf)
	}
	return round2(elapsedMs)
}
