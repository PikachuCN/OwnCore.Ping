package network

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"owncore.ping/internal/model"
)

var (
	rePingTime      = regexp.MustCompile(`(?i)time[=<]\s*(\d+(?:\.\d+)?)\s*ms`)
	rePingLoss      = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)%\s*(?:packet\s+)?loss`)
	reTraceHopLine  = regexp.MustCompile(`^\s*(\d+)\s+(.*)$`)
	reTracepathLine = regexp.MustCompile(`^\s*(\d+)\??:\s+(.*)$`)
	reMTRLine       = regexp.MustCompile(`^\s*(\d+)\.\|--\s+(\S+)\s+([\d.]+)%\s+\d+\s+([\d.]+)\s+([\d.]+)`)
	reRTTMs         = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*ms`)
)

// parsePingOutput parses stdout from Linux iputils/busybox or macOS ping commands.
func parsePingOutput(output string, expectedCount int) (minMs, avgMs, maxMs, jitterMs, packetLossPct float64, ok bool) {
	if strings.TrimSpace(output) == "" {
		return 0, 0, 0, 0, 100, false
	}

	matches := rePingTime.FindAllStringSubmatch(output, -1)
	rtts := make([]float64, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= 0 {
			rtts = append(rtts, round2(v))
		}
	}

	lossParsed := false
	if lm := rePingLoss.FindStringSubmatch(output); len(lm) >= 2 {
		if v, err := strconv.ParseFloat(lm[1], 64); err == nil {
			if v < 0 {
				v = 0
			}
			if v > 100 {
				v = 100
			}
			packetLossPct = round2(v)
			lossParsed = true
		}
	}

	if len(rtts) == 0 && !lossParsed {
		return 0, 0, 0, 0, 100, false
	}

	if !lossParsed {
		if expectedCount <= 0 {
			expectedCount = len(rtts)
		}
		if expectedCount <= 0 {
			packetLossPct = 100
		} else {
			lost := expectedCount - len(rtts)
			if lost < 0 {
				lost = 0
			}
			packetLossPct = round2(float64(lost) * 100.0 / float64(expectedCount))
		}
	}

	if len(rtts) == 0 {
		return 0, 0, 0, 0, packetLossPct, true
	}

	minMs, avgMs, maxMs, jitterMs = computeRTTStats(rtts)
	return minMs, avgMs, maxMs, jitterMs, packetLossPct, true
}

// parseTracerouteOutput parses numeric output from traceroute -n, mtr -n -r, or tracepath -n.
func parseTracerouteOutput(output string) []model.RouteHop {
	if strings.TrimSpace(output) == "" {
		return nil
	}

	lines := strings.Split(output, "\n")
	hops := make([]model.RouteHop, 0, 16)
	seenTTL := make(map[int]int)

	addHop := func(h model.RouteHop) {
		if h.TTL <= 0 {
			return
		}
		if idx, exists := seenTTL[h.TTL]; exists {
			// Prefer a non-timeout hop if the same TTL appears twice (e.g. tracepath).
			if hops[idx].Timeout && !h.Timeout {
				hops[idx] = h
			}
			return
		}
		seenTTL[h.TTL] = len(hops)
		hops = append(hops, h)
	}

	for _, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "traceroute") ||
			strings.HasPrefix(strings.ToLower(trimmed), "start:") ||
			strings.HasPrefix(strings.ToLower(trimmed), "host:") {
			continue
		}

		// 1. mtr -n -r format: "  1.|-- 192.168.1.1  0.0%  2  0.5  0.6  ..."
		if m := reMTRLine.FindStringSubmatch(line); len(m) >= 6 {
			ttl, _ := strconv.Atoi(m[1])
			hostToken := strings.TrimSpace(m[2])
			if hostToken == "???" || hostToken == "*" {
				addHop(model.RouteHop{TTL: ttl, Timeout: true})
				continue
			}
			if ipStr, ok := extractFirstIP(hostToken); ok {
				avgVal, _ := strconv.ParseFloat(m[5], 64)
				addHop(model.RouteHop{
					TTL:       ttl,
					IP:        ipStr,
					Timeout:   false,
					RTTMs:     round2(avgVal),
					IsPrivate: isPrivateIP(ipStr),
				})
			}
			continue
		}

		// 2. tracepath -n format: " 1:  192.168.1.1   0.512ms" or " 2:  no reply"
		if m := reTracepathLine.FindStringSubmatch(line); len(m) >= 3 {
			ttl, _ := strconv.Atoi(m[1])
			body := strings.TrimSpace(m[2])
			if strings.Contains(body, "[LOCALHOST]") {
				continue
			}
			if strings.Contains(strings.ToLower(body), "no reply") {
				addHop(model.RouteHop{TTL: ttl, Timeout: true})
				continue
			}
			if ipStr, ok := extractFirstIP(body); ok {
				addHop(model.RouteHop{
					TTL:       ttl,
					IP:        ipStr,
					Timeout:   false,
					RTTMs:     averageParsedRTTs(body),
					IsPrivate: isPrivateIP(ipStr),
				})
			}
			continue
		}

		// 3. Standard traceroute -n format: " 1  192.168.1.1  1.123 ms  1.456 ms" or " 2  * *"
		if m := reTraceHopLine.FindStringSubmatch(line); len(m) >= 3 {
			ttl, _ := strconv.Atoi(m[1])
			body := strings.TrimSpace(m[2])
			if isAllTimeoutTokens(body) {
				addHop(model.RouteHop{TTL: ttl, Timeout: true})
				continue
			}
			if ipStr, ok := extractFirstIP(body); ok {
				addHop(model.RouteHop{
					TTL:       ttl,
					IP:        ipStr,
					Timeout:   false,
					RTTMs:     averageParsedRTTs(body),
					IsPrivate: isPrivateIP(ipStr),
				})
			}
		}
	}

	return hops
}

func isAllTimeoutTokens(body string) bool {
	fields := strings.Fields(body)
	if len(fields) == 0 {
		return true
	}
	for _, f := range fields {
		if f != "*" {
			return false
		}
	}
	return true
}

func extractFirstIP(text string) (string, bool) {
	for _, tok := range strings.Fields(text) {
		cand := strings.Trim(tok, "()[],;:")
		if cand == "" {
			continue
		}
		if addr, err := netip.ParseAddr(cand); err == nil {
			return addr.Unmap().String(), true
		}
	}
	return "", false
}

func averageParsedRTTs(text string) float64 {
	matches := reRTTMs.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return 0
	}
	var sum float64
	var count int
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v >= 0 {
			sum += v
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return round2(sum / float64(count))
}
