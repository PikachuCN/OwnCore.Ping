package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"owncore.ping/internal/model"
)

const sessionCookieName = "owncore_session"

type contextKey int

const (
	ctxKeyAdminUser contextKey = iota
	ctxKeyPrivacyEnforced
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
		ctx = withPrivacyEnforced(ctx, !authed && settings.GuestPrivacyMode)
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
	ipv4ExactRe  = regexp.MustCompile(`^(?:\d{1,3}\.){3}\d{1,3}(?:/\d{1,2})?$`)
	ipv4InTextRe = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?:/\d{1,2})?\b`)
	urlInTextRe  = regexp.MustCompile(`https?://[^\s"'<>）)]+`)
	dashDigitsRe = regexp.MustCompile(`\d+-\d+`)
)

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
	addr := clean
	prefix := ""
	if idx := strings.IndexByte(clean, '/'); idx >= 0 {
		addr = clean[:idx]
		prefix = clean[idx:]
	}
	if strings.Contains(addr, ":") {
		bare := strings.Trim(addr, "[]")
		groups := strings.Split(bare, ":")
		var kept []string
		for _, g := range groups {
			if g != "" {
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
	octets := strings.Split(addr, ".")
	if len(octets) == 4 {
		return octets[0] + "." + octets[1] + ".*.*" + prefix
	}
	if len(addr) <= 4 {
		return "***"
	}
	return addr[:2] + "***" + addr[len(addr)-1:] + prefix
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
	if ipv4ExactRe.MatchString(clean) || strings.Contains(clean, ":") {
		return MaskIP(clean)
	}
	rawParts := strings.Split(clean, ".")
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

// MaskText scrubs URLs and IPv4 literals embedded in diagnostic messages or alert details.
func MaskText(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	out := urlInTextRe.ReplaceAllStringFunc(text, MaskURL)
	out = ipv4InTextRe.ReplaceAllStringFunc(out, MaskIP)
	return out
}

func maskMonitorNode(n model.MonitorNode) model.MonitorNode {
	n.TokenHash = ""
	if n.PublicIP != "" {
		n.PublicIP = MaskIP(n.PublicIP)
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
	srv.Host = MaskHost(srv.Host)
	srv.TCPPort = 0
	if srv.HTTPURL != "" {
		srv.HTTPURL = MaskURL(srv.HTTPURL)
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
	if len(cp.Hops) > 0 {
		hops := make([]model.RouteHop, len(cp.Hops))
		for i, h := range cp.Hops {
			if h.IP != "" {
				h.IP = MaskIP(h.IP)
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
		item.LatestSample = maskProbeSample(item.LatestSample)
		item.LatestTrace = maskTracerouteSnapshot(item.LatestTrace)
		out[i] = item
	}
	return out
}

func maskAggregatedServerView(v model.AggregatedServerView) model.AggregatedServerView {
	v.Server = maskServerTarget(v.Server)
	if v.ResolvedIP != "" {
		v.ResolvedIP = MaskIP(v.ResolvedIP)
	}
	if v.LatestError != "" {
		v.LatestError = MaskText(v.LatestError)
	}
	if v.BoundAgent != nil {
		masked := maskMonitorNode(*v.BoundAgent)
		v.BoundAgent = &masked
	}
	v.PerProbe = maskProbeMetricSummaries(v.PerProbe)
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
	cp.Summary = MaskText(cp.Summary)
	if len(cp.Recommendations) > 0 {
		recs := make([]string, len(cp.Recommendations))
		for i, rec := range cp.Recommendations {
			recs[i] = MaskText(rec)
		}
		cp.Recommendations = recs
	}
	if len(cp.Servers) > 0 {
		srvs := make([]model.ServerStabilityStat, len(cp.Servers))
		for i, st := range cp.Servers {
			st.Host = MaskHost(st.Host)
			st.TCPPort = 0
			if st.ResolvedIP != "" {
				st.ResolvedIP = MaskIP(st.ResolvedIP)
			}
			srvs[i] = st
		}
		cp.Servers = srvs
	}
	cp.RecentEvents = maskAlertEvents(cp.RecentEvents)
	return &cp
}
