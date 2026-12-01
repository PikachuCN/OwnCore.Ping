package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"owncore.ping/internal/model"
)

const (
	sessionCookieName = "owncore_session"
	privacyCookieName = "owncore_privacy"
	privacyHeaderName = "X-Privacy-Mode"
)

type contextKey int

const (
	ctxKeyAdminUser contextKey = iota
	ctxKeyPrivacyEnforced
	ctxKeyClientPrivacy
)

func withAdminUser(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, ctxKeyAdminUser, username)
}

func adminUserFromContext(ctx context.Context) (string, bool) {
	u, ok := ctx.Value(ctxKeyAdminUser).(string)
	return u, ok && u != ""
}

func withPrivacyEnforced(ctx context.Context, enforced bool) context.Context {
	return context.WithValue(ctx, ctxKeyPrivacyEnforced, enforced)
}

func isPrivacyEnforced(ctx context.Context) bool {
	v, ok := ctx.Value(ctxKeyPrivacyEnforced).(bool)
	return ok && v
}

func withClientPrivacy(ctx context.Context, requested bool) context.Context {
	return context.WithValue(ctx, ctxKeyClientPrivacy, requested)
}

func isClientPrivacy(ctx context.Context) bool {
	v, ok := ctx.Value(ctxKeyClientPrivacy).(bool)
	return ok && v
}

func parseTruthyFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// clientRequestedPrivacy reports whether the caller explicitly enabled privacy mode
// via X-Privacy-Mode header, ?privacy=1 query parameter, or owncore_privacy cookie.
func clientRequestedPrivacy(r *http.Request) bool {
	if r == nil {
		return false
	}
	if h := strings.TrimSpace(r.Header.Get(privacyHeaderName)); h != "" {
		return parseTruthyFlag(h)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("privacy")); q != "" {
		return parseTruthyFlag(q)
	}
	if c, err := r.Cookie(privacyCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return parseTruthyFlag(c.Value)
	}
	return false
}

func (s *Server) authenticateRequest(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return "", false
	}
	return s.store.VerifySessionToken(cookie.Value)
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username, ok := s.authenticateRequest(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "需要管理员登录鉴权",
			})
			return
		}
		next(w, r.WithContext(withAdminUser(r.Context(), username)))
	}
}

func (s *Server) requireDashboardAccess(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		settings, err := s.store.GetSettings(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取系统配置失败")
			return
		}
		username, authed := s.authenticateRequest(r)
		if settings.RequireLogin && !authed {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":        "当前站点已开启强制登录访问",
				"requireLogin": true,
			})
			return
		}
		ctx := r.Context()
		if authed {
			ctx = withAdminUser(ctx, username)
		}
		clientPriv := clientRequestedPrivacy(r)
		maskTransport := (!authed && settings.GuestPrivacyMode) || clientPriv
		ctx = withClientPrivacy(ctx, clientPriv)
		ctx = withPrivacyEnforced(ctx, maskTransport)
		next(w, r.WithContext(ctx))
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func decodeJSONBody(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	defer r.Body.Close()
	lim := io.LimitReader(r.Body, 2<<20) // 2 MiB JSON cap
	dec := json.NewDecoder(lim)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func isHTTPSRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// --- Server-Side Guest Privacy Masking (aligned with ClashTest privacy.tsx) ---

var (
	ipv4ExactRe     = regexp.MustCompile(`^(?:\d{1,3}\.){3}\d{1,3}(?:/\d{1,2})?$`)
	ipv4InTextRe    = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?:/\d{1,2})?(?::\d{1,5})?\b`)
	ipv6CandidateRe = regexp.MustCompile(`(?i)\[?[0-9a-f:.]*:[0-9a-f:.]*:[0-9a-f:.]*(?:%[0-9a-zA-Z._-]+)?\]?(?:/\d{1,3})?`)
	urlInTextRe     = regexp.MustCompile(`https?://[^\s"'<>）)]+`)
	domainInTextRe  = regexp.MustCompile(`\b(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,16}(?::\d{1,5})?\b`)
	dashDigitsRe    = regexp.MustCompile(`\d+-\d+`)
)

var commonDomainTLDs = map[string]struct{}{
	// Common gTLDs & technical TLDs
	"com": {}, "net": {}, "org": {}, "edu": {}, "gov": {}, "mil": {}, "int": {},
	"info": {}, "biz": {}, "xyz": {}, "top": {}, "vip": {}, "app": {}, "dev": {},
	"cloud": {}, "site": {}, "online": {}, "store": {}, "tech": {}, "pro": {},
	"pub": {}, "icu": {}, "work": {}, "link": {}, "host": {}, "club": {}, "space": {},
	"live": {}, "fun": {}, "asia": {}, "name": {}, "mobi": {}, "wang": {}, "xin": {},
	"ren": {}, "red": {}, "ltd": {}, "shop": {}, "run": {}, "zone": {}, "network": {},
	"systems": {}, "digital": {}, "services": {}, "local": {}, "internal": {},
	"lan": {}, "home": {}, "arpa": {}, "corp": {}, "test": {}, "invalid": {},
	// Common ccTLDs
	"cn": {}, "hk": {}, "tw": {}, "mo": {}, "jp": {}, "kr": {}, "sg": {}, "us": {},
	"uk": {}, "de": {}, "fr": {}, "nl": {}, "au": {}, "ca": {}, "ru": {}, "in": {},
	"br": {}, "mx": {}, "it": {}, "es": {}, "ch": {}, "se": {}, "no": {}, "fi": {},
	"dk": {}, "pl": {}, "cz": {}, "at": {}, "be": {}, "ie": {}, "pt": {}, "tr": {},
	"ae": {}, "il": {}, "za": {}, "nz": {}, "vn": {}, "th": {}, "my": {}, "id": {},
	"ph": {}, "ua": {}, "ro": {}, "hu": {}, "gr": {}, "bg": {}, "lt": {}, "lv": {},
	"ee": {}, "sk": {}, "si": {}, "hr": {}, "lu": {}, "is": {}, "cl": {}, "ar": {},
	"co": {}, "io": {}, "me": {}, "tv": {}, "cc": {}, "ai": {}, "gg": {}, "gs": {},
	"sh": {}, "to": {}, "la": {}, "fm": {}, "ly": {}, "pw": {}, "ws": {}, "im": {},
	"vc": {}, "bz": {}, "tk": {}, "ml": {}, "ga": {}, "cf": {}, "gq": {}, "cx": {},
	"so": {}, "su": {}, "eu": {},
}

var twoPartTLDs = map[string]struct{}{
	"co.jp": {}, "co.uk": {}, "co.kr": {},
	"com.cn": {}, "net.cn": {}, "org.cn": {},
	"com.hk": {}, "com.tw": {}, "com.sg": {},
	"com.au": {}, "org.uk": {}, "ne.jp": {}, "or.jp": {},
}

// MaskIP partially masks an IPv4 or IPv6 address (e.g. 107.148.216.70 -> 107.148.*.*).
func MaskIP(ip string) string {
	clean := strings.TrimSpace(ip)
	if clean == "" {
		return ""
	}
	if strings.Contains(clean, "*") {
		return clean
	}
	addr := clean
	prefix := ""
	if idx := strings.IndexByte(clean, '/'); idx >= 0 {
		addr = clean[:idx]
		prefix = clean[idx:]
	}
	if h, _, err := net.SplitHostPort(addr); err == nil && h != "" {
		addr = h
	}
	bare := strings.Trim(addr, "[]")
	if zoneIdx := strings.IndexByte(bare, '%'); zoneIdx >= 0 {
		bare = bare[:zoneIdx]
	}
	if parsed := net.ParseIP(bare); parsed != nil {
		if ip4 := parsed.To4(); ip4 != nil {
			maskedV4 := fmt.Sprintf("%d.%d.*.*", ip4[0], ip4[1])
			if strings.Contains(bare, ":") {
				return "::ffff:" + maskedV4 + prefix
			}
			return maskedV4 + prefix
		}
		if ip16 := parsed.To16(); ip16 != nil {
			h0 := uint16(ip16[0])<<8 | uint16(ip16[1])
			h1 := uint16(ip16[2])<<8 | uint16(ip16[3])
			switch {
			case h0 == 0 && h1 == 0:
				return "::*" + prefix
			case h1 == 0:
				return fmt.Sprintf("%x::*%s", h0, prefix)
			default:
				return fmt.Sprintf("%x:%x::*%s", h0, h1, prefix)
			}
		}
	}
	if strings.Contains(bare, ":") {
		groups := strings.Split(bare, ":")
		var kept []string
		for _, g := range groups {
			if g != "" && !strings.Contains(g, ".") {
				kept = append(kept, g)
				if len(kept) >= 2 {
					break
				}
			}
		}
		if len(kept) >= 2 {
			return kept[0] + ":" + kept[1] + "::*" + prefix
		}
		if len(kept) == 1 {
			return kept[0] + "::*" + prefix
		}
		return "::*" + prefix
	}
	octets := strings.Split(bare, ".")
	if len(octets) == 4 {
		return octets[0] + "." + octets[1] + ".*.*" + prefix
	}
	if len(bare) <= 4 {
		return "***"
	}
	return bare[:2] + "***" + bare[len(bare)-1:] + prefix
}

func maskLabelPartial(label string) string {
	if len(label) <= 1 {
		return "*"
	}
	if len(label) <= 2 {
		return label[:1] + "***"
	}
	if len(label) <= 5 {
		return label[:2] + "***"
	}
	return label[:2] + "***" + label[len(label)-1:]
}

func maskSubdomainPrefix(prefix string) string {
	if dashDigitsRe.MatchString(prefix) {
		head := strings.Split(prefix, "-")[0]
		if len(head) > 3 {
			head = head[:3]
		}
		return head + "***"
	}
	if len(prefix) > 6 {
		return prefix[:3] + "***"
	}
	return prefix
}

// MaskHost partially masks a domain name or IP literal.
func MaskHost(host string) string {
	clean := strings.TrimSpace(host)
	if clean == "" {
		return ""
	}
	if strings.Contains(clean, "*") {
		return clean
	}
	if h, _, err := net.SplitHostPort(clean); err == nil && h != "" {
		clean = h
	}
	bare := strings.Trim(clean, "[]")
	if ipv4ExactRe.MatchString(bare) || strings.Contains(bare, ":") {
		return MaskIP(bare)
	}
	rawParts := strings.Split(bare, ".")
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return "***"
	}
	if len(parts) == 1 {
		return maskLabelPartial(parts[0])
	}
	tldParts := 1
	if len(parts) >= 3 {
		tail2 := strings.ToLower(parts[len(parts)-2] + "." + parts[len(parts)-1])
		if _, ok := twoPartTLDs[tail2]; ok {
			tldParts = 2
		}
	}
	tld := strings.Join(parts[len(parts)-tldParts:], ".")
	body := parts[:len(parts)-tldParts]
	if len(body) == 0 {
		return maskLabelPartial(parts[0]) + "." + strings.Join(parts[1:], ".")
	}
	if len(body) == 1 {
		return maskLabelPartial(body[0]) + "." + tld
	}
	return maskSubdomainPrefix(body[0]) + ".***." + tld
}

// MaskURL partially masks host, port, and path of an HTTP/HTTPS URL.
func MaskURL(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	parsed, err := url.Parse(clean)
	if err != nil || parsed.Host == "" {
		return MaskHost(clean)
	}
	host := MaskHost(parsed.Hostname())
	portPart := ""
	if parsed.Port() != "" {
		portPart = ":***"
	}
	pathSuffix := ""
	if (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" {
		pathSuffix = "/***"
	}
	return parsed.Scheme + "://" + host + portPart + pathSuffix
}

func isASCIIAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func parseIPv6Candidate(token string) (addr, prefix string, bracketed, ok bool) {
	core := token
	if idx := strings.LastIndexByte(core, '/'); idx >= 0 {
		prefix = core[idx:]
		core = core[:idx]
	}
	if strings.HasPrefix(core, "[") && strings.HasSuffix(core, "]") {
		bracketed = true
		core = core[1 : len(core)-1]
	}
	if zoneIdx := strings.IndexByte(core, '%'); zoneIdx >= 0 {
		core = core[:zoneIdx]
	}
	if core == "" || core == "::" || !strings.Contains(core, ":") {
		return "", "", false, false
	}
	if net.ParseIP(core) == nil {
		return "", "", false, false
	}
	return core, prefix, bracketed, true
}

func maskIPv6InText(text string) string {
	matches := ipv6CandidateRe.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		if start < last {
			continue
		}
		coreStart, coreEnd := start, end
		// Trim trailing sentence dot if any.
		for coreEnd > coreStart && text[coreEnd-1] == '.' {
			coreEnd--
		}
		core := text[coreStart:coreEnd]
		addr, prefix, bracketed, ok := parseIPv6Candidate(core)
		if !ok && strings.HasSuffix(core, ":") && !strings.HasSuffix(core, "::") {
			coreEnd--
			core = text[coreStart:coreEnd]
			addr, prefix, bracketed, ok = parseIPv6Candidate(core)
		}
		if !ok && strings.HasPrefix(core, ":") && !strings.HasPrefix(core, "::") {
			coreStart++
			core = text[coreStart:coreEnd]
			addr, prefix, bracketed, ok = parseIPv6Candidate(core)
		}
		if !ok {
			continue
		}
		// Avoid matching substrings of identifiers (e.g. foo::bar) or already-masked IPv6 (2001:db8::*).
		if !bracketed && coreStart > 0 && isASCIIAlnum(text[coreStart-1]) {
			continue
		}
		if !bracketed && coreEnd < len(text) && isASCIIAlnum(text[coreEnd]) {
			continue
		}
		if strings.HasSuffix(addr, "::") && prefix == "" && coreEnd < len(text) && text[coreEnd] == '*' {
			if !(coreEnd+1 < len(text) && text[coreEnd+1] == '*') {
				continue
			}
		}

		masked := MaskIP(addr + prefix)
		if bracketed {
			if prefix != "" {
				masked = "[" + MaskIP(addr) + "]" + prefix
			} else {
				masked = "[" + masked + "]"
			}
			// Also mask trailing :port after bracketed IPv6 (e.g. [2606:4700::1111]:8443).
			if coreEnd+1 < len(text) && text[coreEnd] == ':' && text[coreEnd+1] >= '0' && text[coreEnd+1] <= '9' {
				portEnd := coreEnd + 1
				for portEnd < len(text) && text[portEnd] >= '0' && text[portEnd] <= '9' {
					portEnd++
				}
				if portEnd-coreEnd-1 <= 5 && (portEnd == len(text) || !isASCIIAlnum(text[portEnd])) {
					masked += ":***"
					coreEnd = portEnd
				}
			}
		}
		b.WriteString(text[last:coreStart])
		b.WriteString(masked)
		last = coreEnd
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

func maskDomainsInText(text string) string {
	return domainInTextRe.ReplaceAllStringFunc(text, func(m string) string {
		hostPart := m
		hasPort := false
		if idx := strings.LastIndexByte(m, ':'); idx > 0 {
			hostPart = m[:idx]
			hasPort = true
		}
		lower := strings.ToLower(hostPart)
		// Never mask product brand name or already-masked tokens.
		if lower == "owncore.ping" || strings.Contains(hostPart, "*") {
			return m
		}
		// Never mask purely numeric tokens or common file extensions (e.g. qqwry.dat, index.html).
		dotIdx := strings.LastIndexByte(lower, '.')
		if dotIdx <= 0 || dotIdx >= len(lower)-1 {
			return m
		}
		tld := lower[dotIdx+1:]
		if _, ok := commonDomainTLDs[tld]; !ok {
			return m
		}
		// Require at least one letter in the pre-TLD host labels so numeric strings are skipped.
		hasLetter := false
		for i := 0; i < dotIdx; i++ {
			c := lower[i]
			if c >= 'a' && c <= 'z' {
				hasLetter = true
				break
			}
		}
		if !hasLetter {
			return m
		}
		masked := MaskHost(hostPart)
		if hasPort {
			return masked + ":***"
		}
		return masked
	})
}

// MaskText scrubs URLs, IPv6, IPv4, and bare domain literals embedded in diagnostic messages or alert details.
func MaskText(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	out := urlInTextRe.ReplaceAllStringFunc(text, MaskURL)
	out = maskIPv6InText(out)
	out = ipv4InTextRe.ReplaceAllStringFunc(out, func(m string) string {
		if idx := strings.LastIndexByte(m, ':'); idx > 0 {
			return MaskIP(m[:idx]) + ":***"
		}
		return MaskIP(m)
	})
	out = maskDomainsInText(out)
	return out
}

func maskMonitorNode(n model.MonitorNode) model.MonitorNode {
	n.TokenHash = ""
	if n.Name != "" {
		n.Name = MaskText(n.Name)
	}
	if n.PublicIP != "" {
		n.PublicIP = MaskIP(n.PublicIP)
	}
	if n.PublicIPGeo != nil {
		cp := *n.PublicIPGeo
		if cp.IP != "" {
			cp.IP = MaskIP(cp.IP)
		}
		if cp.Org != "" {
			cp.Org = MaskText(cp.Org)
		}
		n.PublicIPGeo = &cp
	}
	if n.HostMeta != nil {
		cp := *n.HostMeta
		if cp.Hostname != "" {
			cp.Hostname = MaskHost(cp.Hostname)
		}
		n.HostMeta = &cp
	}
	return n
}

func maskMonitorNodes(nodes []model.MonitorNode) []model.MonitorNode {
	out := make([]model.MonitorNode, len(nodes))
	for i := range nodes {
		out[i] = maskMonitorNode(nodes[i])
	}
	return out
}

func maskServerTarget(srv model.ServerTarget) model.ServerTarget {
	rawHost := strings.TrimSpace(srv.Host)
	maskedHost := MaskHost(srv.Host)
	srv.Host = maskedHost
	srv.TCPPort = 0
	if strings.EqualFold(strings.TrimSpace(srv.Name), rawHost) {
		srv.Name = maskedHost
	} else {
		name := MaskText(srv.Name)
		if rawHost != "" && rawHost != maskedHost {
			name = strings.ReplaceAll(name, rawHost, maskedHost)
		}
		srv.Name = name
	}
	if srv.HTTPURL != "" {
		srv.HTTPURL = MaskURL(srv.HTTPURL)
	}
	if len(srv.Tags) > 0 {
		tags := make([]string, len(srv.Tags))
		for i, tag := range srv.Tags {
			t := MaskText(tag)
			if rawHost != "" && rawHost != maskedHost {
				t = strings.ReplaceAll(t, rawHost, maskedHost)
			}
			tags[i] = t
		}
		srv.Tags = tags
	}
	return srv
}

func maskProbeSample(s *model.ProbeSample) *model.ProbeSample {
	if s == nil {
		return nil
	}
	cp := *s
	if cp.ResolvedIP != "" {
		cp.ResolvedIP = MaskIP(cp.ResolvedIP)
	}
	if cp.ErrorMsg != "" {
		cp.ErrorMsg = MaskText(cp.ErrorMsg)
	}
	return &cp
}

func maskTracerouteSnapshot(t *model.TracerouteSnapshot) *model.TracerouteSnapshot {
	if t == nil {
		return nil
	}
	cp := *t
	if cp.ResolvedIP != "" {
		cp.ResolvedIP = MaskIP(cp.ResolvedIP)
	}
	if cp.DetourReason != "" {
		cp.DetourReason = MaskText(cp.DetourReason)
	}
	if len(cp.Hops) > 0 {
		hops := make([]model.RouteHop, len(cp.Hops))
		for i, h := range cp.Hops {
			if h.IP != "" {
				h.IP = MaskIP(h.IP)
			}
			if h.Org != "" {
				h.Org = MaskText(h.Org)
			}
			hops[i] = h
		}
		cp.Hops = hops
	}
	return &cp
}

func maskProbeMetricSummaries(list []model.ProbeMetricSummary) []model.ProbeMetricSummary {
	if len(list) == 0 {
		return list
	}
	out := make([]model.ProbeMetricSummary, len(list))
	for i, item := range list {
		if item.ProbeName != "" {
			item.ProbeName = MaskText(item.ProbeName)
		}
		item.LatestSample = maskProbeSample(item.LatestSample)
		item.LatestTrace = maskTracerouteSnapshot(item.LatestTrace)
		out[i] = item
	}
	return out
}

func maskAggregatedServerView(v model.AggregatedServerView) model.AggregatedServerView {
	rawHost := strings.TrimSpace(v.Server.Host)
	v.Server = maskServerTarget(v.Server)
	maskedHost := v.Server.Host
	scrubWithHost := func(s string) string {
		out := MaskText(s)
		if rawHost != "" && rawHost != maskedHost {
			out = strings.ReplaceAll(out, rawHost, maskedHost)
		}
		return out
	}
	if v.ResolvedIP != "" {
		v.ResolvedIP = MaskIP(v.ResolvedIP)
	}
	if v.DetourReason != "" {
		v.DetourReason = scrubWithHost(v.DetourReason)
	}
	if v.BestProbeName != "" {
		v.BestProbeName = MaskText(v.BestProbeName)
	}
	if v.LatestError != "" {
		v.LatestError = scrubWithHost(v.LatestError)
	}
	if v.BoundAgent != nil {
		masked := maskMonitorNode(*v.BoundAgent)
		v.BoundAgent = &masked
	}
	v.PerProbe = maskProbeMetricSummaries(v.PerProbe)
	for i := range v.PerProbe {
		if v.PerProbe[i].LatestSample != nil && v.PerProbe[i].LatestSample.ErrorMsg != "" {
			v.PerProbe[i].LatestSample.ErrorMsg = scrubWithHost(v.PerProbe[i].LatestSample.ErrorMsg)
		}
		if v.PerProbe[i].LatestTrace != nil && v.PerProbe[i].LatestTrace.DetourReason != "" {
			v.PerProbe[i].LatestTrace.DetourReason = scrubWithHost(v.PerProbe[i].LatestTrace.DetourReason)
		}
	}
	return v
}

func maskAggregatedServerViews(list []model.AggregatedServerView) []model.AggregatedServerView {
	out := make([]model.AggregatedServerView, len(list))
	for i := range list {
		out[i] = maskAggregatedServerView(list[i])
	}
	return out
}

func maskAlertEvent(ev model.AlertEvent) model.AlertEvent {
	ev.TargetName = MaskText(ev.TargetName)
	ev.ProbeNodeName = MaskText(ev.ProbeNodeName)
	ev.Title = MaskText(ev.Title)
	ev.Detail = MaskText(ev.Detail)
	return ev
}

func maskAlertEvents(list []model.AlertEvent) []model.AlertEvent {
	out := make([]model.AlertEvent, len(list))
	for i := range list {
		out[i] = maskAlertEvent(list[i])
	}
	return out
}

func maskServerDetailView(d *model.ServerDetailView) *model.ServerDetailView {
	if d == nil {
		return nil
	}
	cp := *d
	cp.PrivacyEnforced = true
	cp.Summary = maskAggregatedServerView(cp.Summary)
	cp.PerProbe = maskProbeMetricSummaries(cp.PerProbe)
	if cp.BoundAgent != nil {
		masked := maskMonitorNode(*cp.BoundAgent)
		cp.BoundAgent = &masked
	}
	cp.RecentAlerts = maskAlertEvents(cp.RecentAlerts)
	return &cp
}

func maskStabilitySummary(r *model.StabilitySummary) *model.StabilitySummary {
	if r == nil {
		return nil
	}
	cp := *r
	cp.PrivacyEnforced = true
	cp.ProbeNodeName = MaskText(cp.ProbeNodeName)

	maskedNameByID := make(map[string]string, len(cp.Servers))
	type nameReplacement struct {
		raw    string
		masked string
	}
	var replacements []nameReplacement

	if len(cp.Servers) > 0 {
		srvs := make([]model.ServerStabilityStat, len(cp.Servers))
		for i, st := range cp.Servers {
			rawHost := st.Host
			rawName := st.ServerName
			st.Host = MaskHost(st.Host)
			st.TCPPort = 0
			if strings.EqualFold(strings.TrimSpace(st.ServerName), strings.TrimSpace(rawHost)) {
				st.ServerName = st.Host
			} else {
				st.ServerName = MaskText(st.ServerName)
			}
			if st.ResolvedIP != "" {
				st.ResolvedIP = MaskIP(st.ResolvedIP)
			}
			if st.LatestDetourReason != "" {
				st.LatestDetourReason = MaskText(st.LatestDetourReason)
			}
			if st.ServerID != "" {
				maskedNameByID[st.ServerID] = st.ServerName
			}
			if rawName != "" && rawName != st.ServerName {
				replacements = append(replacements, nameReplacement{raw: rawName, masked: st.ServerName})
			}
			srvs[i] = st
		}
		cp.Servers = srvs
	}

	if cp.BestServerID != "" {
		if masked, ok := maskedNameByID[cp.BestServerID]; ok {
			cp.BestServerName = masked
		} else {
			cp.BestServerName = MaskText(cp.BestServerName)
		}
	} else {
		cp.BestServerName = MaskText(cp.BestServerName)
	}
	if cp.WorstServerID != "" {
		if masked, ok := maskedNameByID[cp.WorstServerID]; ok {
			cp.WorstServerName = masked
		} else {
			cp.WorstServerName = MaskText(cp.WorstServerName)
		}
	} else {
		cp.WorstServerName = MaskText(cp.WorstServerName)
	}

	sanitizeNarrative := func(s string) string {
		for _, rep := range replacements {
			s = strings.ReplaceAll(s, rep.raw, rep.masked)
		}
		return MaskText(s)
	}
	cp.Summary = sanitizeNarrative(cp.Summary)
	if len(cp.Recommendations) > 0 {
		recs := make([]string, len(cp.Recommendations))
		for i, rec := range cp.Recommendations {
			recs[i] = sanitizeNarrative(rec)
		}
		cp.Recommendations = recs
	}
	cp.RecentEvents = maskAlertEvents(cp.RecentEvents)
	return &cp
}

type textReplacement struct {
	raw    string
	masked string
}

func applyTextReplacements(s string, replacements []textReplacement) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	for _, rep := range replacements {
		if rep.raw != "" && rep.raw != rep.masked {
			s = strings.ReplaceAll(s, rep.raw, rep.masked)
		}
	}
	return MaskText(s)
}

func sortTextReplacements(reps []textReplacement) {
	sort.SliceStable(reps, func(i, j int) bool {
		return len(reps[i].raw) > len(reps[j].raw)
	})
}

func maskTimeWindowAnalysis(a *model.TimeWindowAnalysis) *model.TimeWindowAnalysis {
	if a == nil {
		return nil
	}
	cp := *a
	cp.PrivacyEnforced = true
	cp.ProbeNodeName = MaskText(cp.ProbeNodeName)

	var replacements []textReplacement
	if len(cp.Servers) > 0 {
		srvs := make([]model.ServerWindowBreakdown, len(cp.Servers))
		for i, st := range cp.Servers {
			rawHost := st.Host
			rawName := st.ServerName
			st.Host = MaskHost(st.Host)
			st.TCPPort = 0
			if strings.EqualFold(strings.TrimSpace(rawName), strings.TrimSpace(rawHost)) {
				st.ServerName = st.Host
			} else {
				st.ServerName = MaskText(rawName)
			}
			if st.ResolvedIP != "" {
				st.ResolvedIP = MaskIP(st.ResolvedIP)
			}
			if rawName != "" && rawName != st.ServerName {
				replacements = append(replacements, textReplacement{raw: rawName, masked: st.ServerName})
			}
			if rawHost != "" && rawHost != st.Host {
				replacements = append(replacements, textReplacement{raw: rawHost, masked: st.Host})
			}
			srvs[i] = st
		}
		cp.Servers = srvs
	}
	sortTextReplacements(replacements)

	cp.Summary = applyTextReplacements(cp.Summary, replacements)
	if len(cp.Recommendations) > 0 {
		recs := make([]string, len(cp.Recommendations))
		for i, rec := range cp.Recommendations {
			recs[i] = applyTextReplacements(rec, replacements)
		}
		cp.Recommendations = recs
	}
	return &cp
}

func maskWindowReport(r *model.WindowReport) *model.WindowReport {
	return maskWindowReportWithServers(r, nil)
}

func maskWindowReportWithServers(r *model.WindowReport, knownServers []model.ServerTarget) *model.WindowReport {
	if r == nil {
		return nil
	}
	cp := *r
	cp.PrivacyEnforced = true
	cp.ProbeNodeName = MaskText(cp.ProbeNodeName)
	if cp.NotifyError != "" {
		cp.NotifyError = MaskText(cp.NotifyError)
	}

	maskedNameByID := make(map[string]string, len(cp.Servers)+len(knownServers))
	var replacements []textReplacement

	// Pre-populate replacements from known servers so compact archive lists (without Servers slice)
	// still thoroughly scrub bare domains and server names referenced in WorstDegradedServerName/Summary.
	for _, srv := range knownServers {
		rawHost := srv.Host
		rawName := srv.Name
		maskedHost := MaskHost(rawHost)
		maskedName := MaskText(rawName)
		if strings.EqualFold(strings.TrimSpace(rawName), strings.TrimSpace(rawHost)) {
			maskedName = maskedHost
		}
		if srv.ID != "" {
			maskedNameByID[srv.ID] = maskedName
		}
		if rawName != "" && rawName != maskedName {
			replacements = append(replacements, textReplacement{raw: rawName, masked: maskedName})
		}
		if rawHost != "" && rawHost != maskedHost {
			replacements = append(replacements, textReplacement{raw: rawHost, masked: maskedHost})
		}
	}

	if len(cp.Servers) > 0 {
		srvs := make([]model.WindowReportServerStat, len(cp.Servers))
		for i, st := range cp.Servers {
			rawHost := st.Host
			rawName := st.ServerName
			st.Host = MaskHost(st.Host)
			st.TCPPort = 0
			if strings.EqualFold(strings.TrimSpace(rawName), strings.TrimSpace(rawHost)) {
				st.ServerName = st.Host
			} else {
				st.ServerName = MaskText(rawName)
			}
			if st.ResolvedIP != "" {
				st.ResolvedIP = MaskIP(st.ResolvedIP)
			}
			if st.ServerID != "" {
				maskedNameByID[st.ServerID] = st.ServerName
			}
			if rawName != "" && rawName != st.ServerName {
				replacements = append(replacements, textReplacement{raw: rawName, masked: st.ServerName})
			}
			if rawHost != "" && rawHost != st.Host {
				replacements = append(replacements, textReplacement{raw: rawHost, masked: st.Host})
			}
			srvs[i] = st
		}
		cp.Servers = srvs
	}
	sortTextReplacements(replacements)

	if cp.WorstDegradedServerID != "" {
		if masked, ok := maskedNameByID[cp.WorstDegradedServerID]; ok {
			cp.WorstDegradedServerName = masked
		} else {
			cp.WorstDegradedServerName = applyTextReplacements(cp.WorstDegradedServerName, replacements)
		}
	} else {
		cp.WorstDegradedServerName = applyTextReplacements(cp.WorstDegradedServerName, replacements)
	}

	cp.Summary = applyTextReplacements(cp.Summary, replacements)
	if len(cp.Recommendations) > 0 {
		recs := make([]string, len(cp.Recommendations))
		for i, rec := range cp.Recommendations {
			recs[i] = applyTextReplacements(rec, replacements)
		}
		cp.Recommendations = recs
	}
	return &cp
}
