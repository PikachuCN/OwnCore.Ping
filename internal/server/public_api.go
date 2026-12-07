package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"owncore.ping/internal/geo"
	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
	"owncore.ping/internal/store"
)

func isAdminAuthenticated(ctx context.Context) bool {
	_, ok := adminUserFromContext(ctx)
	return ok
}

func filterVisibleNodes(nodes []model.MonitorNode, hiddenAgentIDs map[string]struct{}) []model.MonitorNode {
	if len(hiddenAgentIDs) == 0 || len(nodes) == 0 {
		return nodes
	}
	out := make([]model.MonitorNode, 0, len(nodes))
	for _, n := range nodes {
		if _, hidden := hiddenAgentIDs[n.ID]; hidden {
			continue
		}
		out = append(out, n)
	}
	return out
}

func publicFilingFields(settings model.SystemSettings) (bool, string, string, string) {
	if !settings.ICPEnabled {
		return false, "", "", ""
	}
	return true, settings.ICPNumber, settings.ICPURL, settings.PublicSecurityNumber
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取系统配置失败")
		return
	}

	username, authed := s.authenticateRequest(r)
	privacyEnforced := !authed && settings.GuestPrivacyMode
	privacyMasked := privacyEnforced || clientRequestedPrivacy(r)
	appearance := s.resolveAppearanceState(ctx, authed)
	icpEnabled, icpNumber, icpURL, publicSecurityNumber := publicFilingFields(settings)

	if settings.RequireLogin && !authed {
		writeJSON(w, http.StatusOK, map[string]any{
			"siteName":             settings.SiteName,
			"version":              s.version,
			"monitoringEnabled":    settings.MonitoringEnabled,
			"centerProbeEnabled":   settings.CenterProbeEnabled,
			"probeIntervalSec":     settings.ProbeIntervalSec,
			"samplesPerRound":      settings.SamplesPerRound,
			"timeoutSec":           settings.TimeoutSec,
			"routeCheckEvery":      settings.RouteCheckEvery,
			"requireLogin":         true,
			"guestPrivacyMode":     settings.GuestPrivacyMode,
			"privacyEnforced":      privacyEnforced,
			"privacyMasked":        privacyMasked,
			"authenticated":        false,
			"adminUser":            "",
			"probes":               []model.MonitorNode{},
			"agentCount":           0,
			"onlineAgentCount":     0,
			"geoStatus":            nil,
			"appearance":           appearance,
			"icpEnabled":           icpEnabled,
			"icpNumber":            icpNumber,
			"icpUrl":               icpURL,
			"publicSecurityNumber": publicSecurityNumber,
		})
		return
	}

	probes, err := s.store.ListNodes(ctx, "probers")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取探针节点失败")
		return
	}
	agents, err := s.store.ListNodes(ctx, "agents")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取主机节点失败")
		return
	}
	if !authed {
		_, hiddenAgentIDs, scopeErr := s.store.ListHiddenAccessScope(ctx)
		if scopeErr != nil {
			writeError(w, http.StatusInternalServerError, "读取节点可见范围失败")
			return
		}
		agents = filterVisibleNodes(agents, hiddenAgentIDs)
	}

	onlineAgents := 0
	for _, a := range agents {
		if a.Status == model.NodeStatusOnline {
			onlineAgents++
		}
	}

	s.enrichMonitorNodesGeo(probes)
	if privacyMasked {
		probes = maskMonitorNodes(probes)
	}

	var geoStatus *model.GeoDBStatus
	if s.geo != nil {
		st := s.geo.Status()
		if !authed || privacyMasked {
			st.GeoDir = ""
			st.CountryPath = ""
			st.ASNPath = ""
			st.QQWryPath = ""
		}
		geoStatus = &st
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"siteName":             settings.SiteName,
		"version":              s.version,
		"monitoringEnabled":    settings.MonitoringEnabled,
		"centerProbeEnabled":   settings.CenterProbeEnabled,
		"probeIntervalSec":     settings.ProbeIntervalSec,
		"samplesPerRound":      settings.SamplesPerRound,
		"timeoutSec":           settings.TimeoutSec,
		"routeCheckEvery":      settings.RouteCheckEvery,
		"requireLogin":         settings.RequireLogin,
		"guestPrivacyMode":     settings.GuestPrivacyMode,
		"privacyEnforced":      privacyEnforced,
		"privacyMasked":        privacyMasked,
		"authenticated":        authed,
		"adminUser":            username,
		"probes":               probes,
		"agentCount":           len(agents),
		"onlineAgentCount":     onlineAgents,
		"geoStatus":            geoStatus,
		"appearance":           appearance,
		"icpEnabled":           icpEnabled,
		"icpNumber":            icpNumber,
		"icpUrl":               icpURL,
		"publicSecurityNumber": publicSecurityNumber,
	})
}

func (s *Server) handleDashboardOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	privacy := isPrivacyEnforced(ctx)

	probeID := strings.TrimSpace(r.URL.Query().Get("probeId"))
	if probeID == "" {
		probeID = "all"
	}

	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取系统配置失败")
		return
	}
	allNodes, err := s.store.ListNodes(ctx, "all")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取节点列表失败")
		return
	}
	probes := make([]model.MonitorNode, 0, len(allNodes))
	agents := make([]model.MonitorNode, 0, len(allNodes))
	for _, n := range allNodes {
		if n.CanRunProbes() {
			probes = append(probes, n)
		}
		if n.CanReportHostMetrics() {
			agents = append(agents, n)
		}
	}
	if !authed {
		_, hiddenAgentIDs, scopeErr := s.store.ListHiddenAccessScope(ctx)
		if scopeErr != nil {
			writeError(w, http.StatusInternalServerError, "读取节点可见范围失败")
			return
		}
		agents = filterVisibleNodes(agents, hiddenAgentIDs)
	}
	servers, err := s.store.ListAggregatedServersWithOptions(ctx, probeID, authed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载服务器总览失败")
		return
	}

	s.enrichMonitorNodesGeo(probes)
	syncServerViewsProbeGeo(servers, probes)
	s.enrichServerViewsGeo(servers)

	probeName := "全部汇聚视图"
	onlineProbes := 0
	for _, p := range probes {
		if p.Status == model.NodeStatusOnline {
			onlineProbes++
		}
		if p.ID == probeID {
			probeName = p.Name
		}
	}
	onlineAgents := 0
	for _, a := range agents {
		if a.Status == model.NodeStatusOnline {
			onlineAgents++
		}
	}

	var onlineServers, detourCount int
	var sumLat, sumLoss, sumScore float64
	var latCount, lossCount int
	reachableList := make([]model.AggregatedServerView, 0, len(servers))

	for _, srv := range servers {
		if srv.Reachable {
			onlineServers++
			reachableList = append(reachableList, srv)
			if srv.EffectiveMs > 0 {
				sumLat += srv.EffectiveMs
				latCount++
			}
		}
		if srv.IsDetour {
			detourCount++
		}
		if srv.LatestTestedUnix > 0 {
			sumLoss += srv.EffectiveLossPct
			lossCount++
		}
		sumScore += srv.StabilityScore
	}

	sort.SliceStable(reachableList, func(i, j int) bool {
		if reachableList[i].EffectiveMs <= 0 {
			return false
		}
		if reachableList[j].EffectiveMs <= 0 {
			return true
		}
		return reachableList[i].EffectiveMs < reachableList[j].EffectiveMs
	})
	if len(reachableList) > 10 {
		reachableList = reachableList[:10]
	}

	avgLat := 0.0
	if latCount > 0 {
		avgLat = round2(sumLat / float64(latCount))
	}
	avgLoss := 0.0
	if lossCount > 0 {
		avgLoss = round2(sumLoss / float64(lossCount))
	}
	avgScore := 0.0
	if len(servers) > 0 {
		avgScore = round1(sumScore / float64(len(servers)))
	}

	if privacy {
		probeName = MaskText(probeName)
		probes = maskMonitorNodes(probes)
		servers = maskAggregatedServerViews(servers)
		reachableList = maskAggregatedServerViews(reachableList)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"probeId":           probeID,
		"probeName":         probeName,
		"monitoringEnabled": settings.MonitoringEnabled,
		"privacyEnforced":   privacy,
		"generatedAt":       time.Now().UTC().Format(time.RFC3339),
		"probes":            probes,
		"servers":           servers,
		"topFastest":        reachableList,
		"kpis": map[string]any{
			"totalServers":   len(servers),
			"onlineServers":  onlineServers,
			"offlineServers": len(servers) - onlineServers,
			"avgLatencyMs":   avgLat,
			"avgLossPct":     avgLoss,
			"avgScore":       avgScore,
			"detourCount":    detourCount,
			"onlineProbes":   onlineProbes,
			"totalProbes":    len(probes),
			"onlineAgents":   onlineAgents,
			"totalAgents":    len(agents),
		},
	})
}

func (s *Server) handleDashboardServerDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "缺少服务器 ID")
		return
	}
	rangeStr := r.URL.Query().Get("range")
	probeID := r.URL.Query().Get("probeId")

	detail, err := s.store.GetServerDetail(ctx, id, probeID, rangeStr)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到目标服务器")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "加载服务器详情失败")
		return
	}
	if !authed && detail.Summary.Server.Hidden {
		writeError(w, http.StatusNotFound, "未找到目标服务器")
		return
	}
	if probes, pErr := s.store.ListNodes(ctx, "probers"); pErr == nil {
		s.enrichMonitorNodesGeo(probes)
		syncServerViewProbeGeo(&detail.Summary, probes)
	}
	s.enrichServerViewGeo(&detail.Summary)
	detail.PerProbe = detail.Summary.PerProbe
	s.enrichMonitorNodeGeo(detail.BoundAgent)
	if isPrivacyEnforced(ctx) {
		detail = maskServerDetailView(detail)
	} else {
		detail.PrivacyEnforced = false
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDashboardMonitor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	privacy := isPrivacyEnforced(ctx)

	probeID := strings.TrimSpace(r.URL.Query().Get("probeId"))
	if probeID == "" {
		probeID = "all"
	}
	serverID := strings.TrimSpace(r.URL.Query().Get("serverId"))
	normCountry := normalizeCountryFilter(r.URL.Query().Get("country"))
	dur, normRange := store.ParseRangeDuration(r.URL.Query().Get("range"))
	toUnix := time.Now().UTC().Unix()
	fromUnix := toUnix - int64(dur.Seconds())

	var hiddenServerIDs, hiddenAgentIDs map[string]struct{}
	if !authed {
		var scopeErr error
		hiddenServerIDs, hiddenAgentIDs, scopeErr = s.store.ListHiddenAccessScope(ctx)
		if scopeErr != nil {
			writeError(w, http.StatusInternalServerError, "读取服务器可见范围失败")
			return
		}
		if serverID != "" {
			if _, isHidden := hiddenServerIDs[serverID]; isHidden {
				writeError(w, http.StatusNotFound, "未找到目标服务器")
				return
			}
		}
	}

	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取系统配置失败")
		return
	}
	servers, err := s.store.ListAggregatedServersWithOptions(ctx, probeID, authed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询实时服务器列表失败")
		return
	}
	if probes, pErr := s.store.ListNodes(ctx, "probers"); pErr == nil {
		s.enrichMonitorNodesGeo(probes)
		syncServerViewsProbeGeo(servers, probes)
	}
	s.enrichServerViewsGeo(servers)

	var (
		timeline   []model.TimelinePoint
		alerts     []model.AlertEvent
		kpiServers []model.AggregatedServerView
	)

	if serverID == "" && normCountry != "" {
		matchedIDs := make([]string, 0, len(servers))
		matchedSet := make(map[string]struct{}, len(servers))
		kpiServers = make([]model.AggregatedServerView, 0, len(servers))
		for _, srv := range servers {
			if resolveServerRegionKey(srv) == normCountry {
				matchedIDs = append(matchedIDs, srv.Server.ID)
				matchedSet[srv.Server.ID] = struct{}{}
				kpiServers = append(kpiServers, srv)
			}
		}

		timeline, err = s.store.QueryTimelineForServers(ctx, matchedIDs, probeID, fromUnix, toUnix, 120)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查询监控时间序列失败")
			return
		}
		allAlerts, err := s.store.ListAlertEvents(ctx, 200, "", fromUnix)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查询近期告警事件失败")
			return
		}
		alerts = make([]model.AlertEvent, 0, len(allAlerts))
		for _, ev := range allAlerts {
			if _, ok := matchedSet[ev.TargetID]; ok {
				alerts = append(alerts, ev)
				if len(alerts) >= 60 {
					break
				}
			}
		}
	} else if !authed && serverID == "" {
		visibleIDs := make([]string, 0, len(servers))
		for _, srv := range servers {
			visibleIDs = append(visibleIDs, srv.Server.ID)
		}
		timeline, err = s.store.QueryTimelineForServers(ctx, visibleIDs, probeID, fromUnix, toUnix, 120)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查询监控时间序列失败")
			return
		}
		rawAlerts, err := s.store.ListAlertEvents(ctx, 200, "", fromUnix)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查询近期告警事件失败")
			return
		}
		alerts = make([]model.AlertEvent, 0, 60)
		for _, ev := range rawAlerts {
			if _, hidden := hiddenServerIDs[ev.TargetID]; hidden {
				continue
			}
			if _, hidden := hiddenAgentIDs[ev.TargetID]; hidden {
				continue
			}
			alerts = append(alerts, ev)
			if len(alerts) >= 60 {
				break
			}
		}
		kpiServers = servers
	} else {
		timeline, err = s.store.QueryTimeline(ctx, serverID, probeID, fromUnix, toUnix, 120)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查询监控时间序列失败")
			return
		}
		alerts, err = s.store.ListAlertEvents(ctx, 60, serverID, fromUnix)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "查询近期告警事件失败")
			return
		}
		kpiServers = servers
	}

	if timeline == nil {
		timeline = []model.TimelinePoint{}
	}
	if alerts == nil {
		alerts = []model.AlertEvent{}
	}

	onlineServers := 0
	var sumLat, sumLoss, sumUptime float64
	var latCount, lossCount, upCount int
	for _, srv := range kpiServers {
		if srv.Reachable {
			onlineServers++
			if srv.EffectiveMs > 0 {
				sumLat += srv.EffectiveMs
				latCount++
			}
		}
		if srv.LatestTestedUnix > 0 {
			sumLoss += srv.EffectiveLossPct
			lossCount++
			up := srv.UptimePct24h
			if up == 0 && srv.Reachable {
				up = 100
			}
			sumUptime += up
			upCount++
		}
	}

	var sumP95 float64
	var p95Count int
	for _, pt := range timeline {
		if pt.P95Ms > 0 {
			sumP95 += pt.P95Ms
			p95Count++
		}
	}
	activeAlerts := 0
	for _, ev := range alerts {
		if ev.Severity == model.SeverityCritical || ev.Severity == model.SeverityWarn {
			activeAlerts++
		}
	}

	avgLat := 0.0
	if latCount > 0 {
		avgLat = round2(sumLat / float64(latCount))
	}
	p95Lat := avgLat
	if p95Count > 0 {
		p95Lat = round2(sumP95 / float64(p95Count))
	}
	avgLoss := 0.0
	if lossCount > 0 {
		avgLoss = round2(sumLoss / float64(lossCount))
	}
	avgUptime := 0.0
	if upCount > 0 {
		avgUptime = round2(sumUptime / float64(upCount))
	}

	if privacy {
		servers = maskAggregatedServerViews(servers)
		alerts = maskAlertEvents(alerts)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"probeId":           probeID,
		"range":             normRange,
		"serverId":          serverID,
		"country":           normCountry,
		"monitoringEnabled": settings.MonitoringEnabled,
		"privacyEnforced":   privacy,
		"policy": map[string]any{
			"probeIntervalSec": settings.ProbeIntervalSec,
			"samplesPerRound":  settings.SamplesPerRound,
			"timeoutSec":       settings.TimeoutSec,
			"routeCheckEvery":  settings.RouteCheckEvery,
			"concurrency":      settings.Concurrency,
		},
		"kpis": map[string]any{
			"totalServers":  len(kpiServers),
			"onlineServers": onlineServers,
			"avgLatencyMs":  avgLat,
			"p95LatencyMs":  p95Lat,
			"avgLossPct":    avgLoss,
			"avgUptimePct":  avgUptime,
			"activeAlerts":  activeAlerts,
		},
		"timeline":     timeline,
		"servers":      servers,
		"recentAlerts": alerts,
	})
}

func normalizeCountryFilter(raw string) string {
	c := strings.ToUpper(strings.TrimSpace(raw))
	if c == "" || c == "ALL" {
		return ""
	}
	if c == "UK" {
		return "GB"
	}
	return c
}

func resolveServerRegionKey(srv model.AggregatedServerView) string {
	code := strings.ToUpper(strings.TrimSpace(srv.EntryCountry))
	if code == "UK" {
		code = "GB"
	}
	if code != "" && code != "ZZ" && code != "XX" {
		return code
	}
	if strings.TrimSpace(srv.EntryCountryName) == "内网/保留" {
		return "PRIVATE"
	}
	resolvedIP := strings.TrimSpace(srv.ResolvedIP)
	if resolvedIP != "" && network.IsPrivateIP(resolvedIP) {
		return "PRIVATE"
	}
	host := strings.TrimSpace(srv.Server.Host)
	if resolvedIP == "" && (network.IsPrivateIP(host) || strings.EqualFold(host, "localhost")) {
		return "PRIVATE"
	}
	return "UNKNOWN"
}

func (s *Server) handleDashboardAgents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	privacy := isPrivacyEnforced(ctx)

	agents, err := s.store.ListNodes(ctx, "agents")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询主机探针列表失败")
		return
	}
	if !authed {
		_, hiddenAgentIDs, scopeErr := s.store.ListHiddenAccessScope(ctx)
		if scopeErr != nil {
			writeError(w, http.StatusInternalServerError, "读取主机可见范围失败")
			return
		}
		agents = filterVisibleNodes(agents, hiddenAgentIDs)
	}
	online := 0
	for _, a := range agents {
		if a.Status == model.NodeStatusOnline {
			online++
		}
	}
	s.enrichMonitorNodesGeo(agents)
	if privacy {
		agents = maskMonitorNodes(agents)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"agents":          agents,
		"total":           len(agents),
		"online":          online,
		"privacyEnforced": privacy,
	})
}

func (s *Server) handleDashboardAgentHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "缺少主机节点 ID")
		return
	}
	if !authed {
		_, hiddenAgentIDs, scopeErr := s.store.ListHiddenAccessScope(ctx)
		if scopeErr != nil {
			writeError(w, http.StatusInternalServerError, "读取主机可见范围失败")
			return
		}
		if _, hidden := hiddenAgentIDs[id]; hidden {
			writeError(w, http.StatusNotFound, "未找到主机节点")
			return
		}
	}

	node, err := s.store.GetNode(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到主机节点")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取主机节点失败")
		return
	}

	rangeParam := r.URL.Query().Get("range")
	if strings.TrimSpace(rangeParam) == "" {
		rangeParam = "6h"
	}
	dur, normRange := store.ParseRangeDuration(rangeParam)
	toUnix := time.Now().UTC().Unix()
	fromUnix := toUnix - int64(dur.Seconds())

	history, err := s.store.ListHostMetricHistory(ctx, id, fromUnix, toUnix, 180)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询主机历史曲线失败")
		return
	}

	privacy := isPrivacyEnforced(ctx)
	nodeOut := *node
	s.enrichMonitorNodeGeo(&nodeOut)
	if privacy {
		nodeOut = maskMonitorNode(nodeOut)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"node":            nodeOut,
		"range":           normRange,
		"history":         history,
		"privacyEnforced": privacy,
	})
}

func (s *Server) handleDashboardReport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	probeID := strings.TrimSpace(r.URL.Query().Get("probeId"))
	rangeStr := r.URL.Query().Get("range")

	report, err := s.store.BuildStabilityReportWithOptions(ctx, probeID, rangeStr, authed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成稳定性汇报失败")
		return
	}
	s.enrichStabilityReportGeo(ctx, report)
	if isPrivacyEnforced(ctx) {
		report = maskStabilitySummary(report)
	} else {
		report.PrivacyEnforced = false
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleDashboardReportExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	probeID := strings.TrimSpace(r.URL.Query().Get("probeId"))
	rangeStr := r.URL.Query().Get("range")
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "md"
	}

	report, err := s.store.BuildStabilityReportWithOptions(ctx, probeID, rangeStr, authed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "导出稳定性汇报失败")
		return
	}
	s.enrichStabilityReportGeo(ctx, report)
	if isPrivacyEnforced(ctx) {
		report = maskStabilitySummary(report)
	} else {
		report.PrivacyEnforced = false
	}

	if format == "json" {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "序列化 JSON 失败")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="owncore-report-%s.json"`, report.Range))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
		return
	}

	md := renderStabilityMarkdown(report)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="owncore-report-%s.md"`, report.Range))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	_, authed := s.authenticateRequest(r)
	clientPrivacy := isClientPrivacy(r.Context())
	privacy := isPrivacyEnforced(r.Context()) || clientPrivacy

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sub := s.hub.SubscribeSSE()
	defer s.hub.UnsubscribeSSE(sub)

	writeSSEEvent(w, flusher, "connected", map[string]any{
		"ts":            time.Now().UTC().Unix(),
		"privacyMasked": privacy,
	})

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case msg := <-sub.Ch:
			payload := msg.Data
			if !authed && msg.Event == "settings_update" {
				if m, ok := payload.(map[string]any); ok {
					if gpm, ok := m["guestPrivacyMode"].(bool); ok {
						privacy = clientPrivacy || gpm
					}
					if reqLogin, ok := m["requireLogin"].(bool); ok && reqLogin {
						writeSSEEvent(w, flusher, msg.Event, payload)
						return
					}
				}
			}
			if !authed {
				filtered, allow := s.filterSSEEventForGuest(r.Context(), msg.Event, payload)
				if !allow {
					continue
				}
				payload = filtered
			}
			if privacy {
				switch msg.Event {
				case "alert_event":
					if ev, ok := payload.(model.AlertEvent); ok {
						payload = maskAlertEvent(ev)
					} else if evPtr, ok := payload.(*model.AlertEvent); ok && evPtr != nil {
						payload = maskAlertEvent(*evPtr)
					}
				case "node_status":
					if m, ok := payload.(map[string]any); ok {
						cp := make(map[string]any, len(m))
						for k, v := range m {
							cp[k] = v
						}
						if name, ok := cp["name"].(string); ok {
							cp["name"] = MaskText(name)
						}
						payload = cp
					}
				}
			}
			writeSSEEvent(w, flusher, msg.Event, payload)
		}
	}
}

func (s *Server) filterSSEEventForGuest(ctx context.Context, event string, payload any) (any, bool) {
	switch event {
	case "probe_update", "alert_event", "host_metric", "node_status":
	default:
		return payload, true
	}

	hiddenServerIDs, hiddenAgentIDs, err := s.store.ListHiddenAccessScope(ctx)
	if err != nil {
		// Fail closed on error so hidden targets cannot leak during transient failures.
		return nil, false
	}
	if len(hiddenServerIDs) == 0 && len(hiddenAgentIDs) == 0 {
		return payload, true
	}

	switch event {
	case "probe_update":
		m, ok := payload.(map[string]any)
		if !ok {
			return payload, true
		}
		rawIDs, hasIDs := m["serverIds"]
		if !hasIDs {
			return payload, true
		}
		var origIDs []string
		switch typed := rawIDs.(type) {
		case []string:
			origIDs = typed
		case []any:
			origIDs = make([]string, 0, len(typed))
			for _, item := range typed {
				if str, ok := item.(string); ok {
					origIDs = append(origIDs, str)
				}
			}
		default:
			return payload, true
		}
		if len(origIDs) == 0 {
			return payload, true
		}
		visible := make([]string, 0, len(origIDs))
		for _, id := range origIDs {
			if _, hidden := hiddenServerIDs[id]; hidden {
				continue
			}
			visible = append(visible, id)
		}
		if len(visible) == 0 {
			return nil, false
		}
		if len(visible) == len(origIDs) {
			return payload, true
		}
		cp := make(map[string]any, len(m))
		for k, v := range m {
			cp[k] = v
		}
		cp["serverIds"] = visible
		return cp, true

	case "alert_event":
		var targetID string
		switch ev := payload.(type) {
		case model.AlertEvent:
			targetID = ev.TargetID
		case *model.AlertEvent:
			if ev != nil {
				targetID = ev.TargetID
			}
		case map[string]any:
			targetID, _ = ev["targetId"].(string)
		}
		if targetID != "" {
			if _, hidden := hiddenServerIDs[targetID]; hidden {
				return nil, false
			}
			if _, hidden := hiddenAgentIDs[targetID]; hidden {
				return nil, false
			}
		}
		return payload, true

	case "host_metric":
		var nodeID string
		switch hm := payload.(type) {
		case map[string]any:
			nodeID, _ = hm["nodeId"].(string)
			if nodeID == "" {
				if mVal, ok := hm["metric"].(model.HostMetric); ok {
					nodeID = mVal.NodeID
				} else if mPtr, ok := hm["metric"].(*model.HostMetric); ok && mPtr != nil {
					nodeID = mPtr.NodeID
				}
			}
		case model.HostMetric:
			nodeID = hm.NodeID
		case *model.HostMetric:
			if hm != nil {
				nodeID = hm.NodeID
			}
		}
		if nodeID != "" {
			if _, hidden := hiddenAgentIDs[nodeID]; hidden {
				return nil, false
			}
		}
		return payload, true

	case "node_status":
		if m, ok := payload.(map[string]any); ok {
			nodeID, _ := m["nodeId"].(string)
			role, _ := m["role"].(string)
			if nodeID != "" && role == model.RoleAgent {
				if _, hidden := hiddenAgentIDs[nodeID]; hidden {
					return nil, false
				}
			}
		}
		return payload, true
	}

	return payload, true
}

func writeSSEEvent(w http.ResponseWriter, flusher http.Flusher, event string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
	flusher.Flush()
}

func renderStabilityMarkdown(r *model.StabilitySummary) string {
	var b strings.Builder
	b.WriteString("# OwnCore.Ping 网络稳定性监测汇报\n\n")
	b.WriteString(fmt.Sprintf("- 统计周期: `%s`\n", r.Range))
	b.WriteString(fmt.Sprintf("- 观测视角: %s (`%s`)\n", r.ProbeNodeName, r.ProbeNodeID))
	b.WriteString(fmt.Sprintf("- 生成时间: %s\n", r.GeneratedAt))
	b.WriteString(fmt.Sprintf("- 监测服务器数: %d（当前在线 %d）\n", r.ServerCount, r.OnlineServerCount))
	b.WriteString(fmt.Sprintf("- 有效样本总数: %d\n", r.TotalSamples))
	b.WriteString(fmt.Sprintf("- 综合稳定性评分: **%.1f** (%s)\n\n", r.StabilityScore, gradeLabelZh(r.StabilityGrade)))

	b.WriteString("## 核心汇总指标\n\n")
	b.WriteString("| 指标 | 数值 |\n")
	b.WriteString("| --- | --- |\n")
	b.WriteString(fmt.Sprintf("| 整体在线率 | %.2f%% |\n", r.OverallUptimePct))
	b.WriteString(fmt.Sprintf("| 平均延迟 | %.1f ms |\n", r.OverallAvgLatencyMs))
	b.WriteString(fmt.Sprintf("| P95 延迟 | %.1f ms |\n", r.OverallP95LatencyMs))
	b.WriteString(fmt.Sprintf("| 平均抖动 | %.1f ms |\n", r.OverallJitterMs))
	b.WriteString(fmt.Sprintf("| 平均丢包率 | %.2f%% |\n", r.OverallAvgLossPct))
	b.WriteString(fmt.Sprintf("| 中断事件总数 | %d |\n", r.TotalOutages))
	b.WriteString(fmt.Sprintf("| 路由漂移次数 | %d |\n", r.TotalRouteChanges))
	b.WriteString(fmt.Sprintf("| 告警事件数 | %d |\n\n", r.TotalAlerts))

	if r.Summary != "" {
		b.WriteString("## 综合结论\n\n")
		b.WriteString(r.Summary + "\n\n")
	}

	if len(r.Recommendations) > 0 {
		b.WriteString("## 运维建议\n\n")
		for _, rec := range r.Recommendations {
			b.WriteString("- " + rec + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## 服务器稳定性明细\n\n")
	b.WriteString("| 服务器 | 地址 | 地区/线路 | 在线率 | Avg/P95/Max (ms) | 抖动 (ms) | 丢包率 | 中断 | 漂移 | 评分 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, st := range r.Servers {
		addr := st.Host
		if st.TCPPort > 0 {
			addr = fmt.Sprintf("%s:%d", st.Host, st.TCPPort)
		}
		region := st.EntryCountryName
		if region == "" && st.EntryCountry != "" {
			region = geo.CountryNameZH(st.EntryCountry)
		}
		if region == "" {
			region = "-"
		}
		if st.EntryCity != "" && st.EntryCity != region {
			if region == "-" {
				region = st.EntryCity
			} else {
				region += " · " + st.EntryCity
			}
		}
		if st.PrimaryCarrier != "" {
			region += " / " + st.PrimaryCarrier
		}
		b.WriteString(fmt.Sprintf(
			"| %s | `%s` | %s | %.2f%% | %.1f / %.1f / %.1f | %.1f | %.2f%% | %d | %d | %.1f (%s) |\n",
			escapeMDCell(st.ServerName),
			escapeMDCell(addr),
			escapeMDCell(region),
			st.UptimePct,
			st.LatencyAvgMs, st.LatencyP95Ms, st.LatencyMaxMs,
			st.JitterAvgMs,
			st.LossAvgPct,
			st.OutageCount,
			st.RouteChangeCount,
			st.StabilityScore,
			gradeLabelZh(st.StabilityGrade),
		))
	}

	if len(r.RecentEvents) > 0 {
		b.WriteString("\n## 近期告警与异常记录\n\n")
		limit := len(r.RecentEvents)
		if limit > 30 {
			limit = 30
		}
		for _, ev := range r.RecentEvents[:limit] {
			b.WriteString(fmt.Sprintf("- [%s] [%s] %s — %s\n", ev.Timestamp, ev.Severity, ev.Title, ev.Detail))
		}
	}

	return b.String()
}

func gradeLabelZh(grade string) string {
	switch grade {
	case model.GradeExcellent:
		return "极佳"
	case model.GradeGood:
		return "良好"
	case model.GradeFair:
		return "一般"
	default:
		return "较差"
	}
}

func escapeMDCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// --- Live GeoIP / QQWry Enrichment Helpers ---

func (s *Server) enrichMonitorNodeGeo(n *model.MonitorNode) {
	if n == nil {
		return
	}
	ip := strings.TrimSpace(n.PublicIP)
	if s.geo != nil && ip != "" && network.IsPublicIP(ip) {
		info := s.geo.LookupIP(ip)
		if !info.IsPrivate {
			n.PublicIPGeo = &info
			if geo.IsCoarseOrDefaultNodeGeo(n.RegionCode, n.RegionName, n.Latitude, n.Longitude) {
				if fc := geo.ResolveFuzzyCoord(info.CountryCode, info.CountryName, info.City); fc.OK {
					n.RegionCode = fc.RegionCode
					n.RegionName = fc.RegionName
					n.Latitude = fc.Latitude
					n.Longitude = fc.Longitude
				}
			}
		}
	}

	// Fallback: if coordinates are still unset (0,0) but regionName or regionCode is configured,
	// resolve fuzzy coordinates offline so the node still renders accurately on the map.
	if math.Abs(n.Latitude) < 0.0001 && math.Abs(n.Longitude) < 0.0001 &&
		(strings.TrimSpace(n.RegionName) != "" || strings.TrimSpace(n.RegionCode) != "") {
		if fc := geo.ResolveFuzzyCoord(n.RegionCode, "", n.RegionName); fc.OK {
			if strings.TrimSpace(n.RegionCode) == "" {
				n.RegionCode = fc.RegionCode
			}
			if strings.TrimSpace(n.RegionName) == "" {
				n.RegionName = fc.RegionName
			}
			n.Latitude = fc.Latitude
			n.Longitude = fc.Longitude
		}
	}
}

func (s *Server) enrichMonitorNodesGeo(nodes []model.MonitorNode) {
	for i := range nodes {
		s.enrichMonitorNodeGeo(&nodes[i])
	}
}

func syncServerViewsProbeGeo(views []model.AggregatedServerView, probes []model.MonitorNode) {
	if len(views) == 0 || len(probes) == 0 {
		return
	}
	byID := make(map[string]model.MonitorNode, len(probes))
	for _, p := range probes {
		byID[p.ID] = p
	}
	for i := range views {
		syncServerViewProbeGeoFromMap(&views[i], byID)
	}
}

func syncServerViewProbeGeo(v *model.AggregatedServerView, probes []model.MonitorNode) {
	if v == nil || len(probes) == 0 {
		return
	}
	byID := make(map[string]model.MonitorNode, len(probes))
	for _, p := range probes {
		byID[p.ID] = p
	}
	syncServerViewProbeGeoFromMap(v, byID)
}

func syncServerViewProbeGeoFromMap(v *model.AggregatedServerView, byID map[string]model.MonitorNode) {
	if v == nil {
		return
	}
	if bp, ok := byID[v.BestProbeNodeID]; ok {
		if bp.RegionCode != "" {
			v.BestOriginCountry = bp.RegionCode
		}
		if bp.RegionName != "" {
			v.BestOriginRegionName = bp.RegionName
		}
		if math.Abs(bp.Latitude) > 0.0001 || math.Abs(bp.Longitude) > 0.0001 {
			v.BestOriginLat = bp.Latitude
			v.BestOriginLng = bp.Longitude
		}
	}
	for i := range v.PerProbe {
		pp := &v.PerProbe[i]
		p, ok := byID[pp.ProbeNodeID]
		if !ok {
			continue
		}
		if p.RegionCode != "" {
			pp.ProbeRegionCode = p.RegionCode
		}
		if p.RegionName != "" {
			pp.ProbeRegionName = p.RegionName
		}
		if math.Abs(p.Latitude) > 0.0001 || math.Abs(p.Longitude) > 0.0001 {
			pp.OriginLatitude = p.Latitude
			pp.OriginLongitude = p.Longitude
		}
	}
}

func (s *Server) enrichTracerouteSnapshotLive(tr *model.TracerouteSnapshot, originCountry, fallbackPublicIP string) {
	if s.geo == nil || tr == nil {
		return
	}
	entryIP := ""
	switch {
	case network.IsPublicIP(tr.ResolvedIP):
		entryIP = strings.TrimSpace(tr.ResolvedIP)
	case network.IsPublicIP(fallbackPublicIP):
		entryIP = strings.TrimSpace(fallbackPublicIP)
	}
	if entryIP != "" {
		info := s.geo.LookupIP(entryIP)
		if !info.IsPrivate {
			if tr.EntryCountryName == "内网/保留" {
				tr.EntryCountryName = ""
			}
			if info.CountryCode != "" {
				if tr.EntryCountry != "" && tr.EntryCountry != info.CountryCode && info.City == "" {
					tr.EntryCity = ""
				}
				tr.EntryCountry = info.CountryCode
			}
			if info.CountryName != "" {
				tr.EntryCountryName = info.CountryName
			}
			if info.City != "" {
				tr.EntryCity = info.City
			}
			if info.ASN != 0 {
				tr.EntryASN = info.ASN
			}
			if info.Org != "" {
				tr.EntryOrg = info.Org
			}
			if tr.PrimaryCarrier == "" && info.CarrierTag != "" {
				tr.PrimaryCarrier = info.CarrierTag
			}
		}
	}

	for i := range tr.Hops {
		h := &tr.Hops[i]
		if h.Timeout || h.IP == "" || h.IsPrivate || !network.IsPublicIP(h.IP) {
			continue
		}
		if network.IsSquattedUnderlayHop(h.IP, h.ASN, tr.ResolvedIP) {
			h.IsPrivate = true
			h.CountryCode = ""
			h.CountryName = network.HopCountryNameSquatted
			h.City = ""
			h.ASN = 0
			h.Org = ""
			h.CarrierTag = ""
			continue
		}
		hInfo := s.geo.LookupIP(h.IP)
		if hInfo.IsPrivate {
			h.IsPrivate = true
			h.CountryCode = ""
			h.CountryName = "内网/保留"
			h.City = ""
			h.ASN = 0
			h.Org = ""
			h.CarrierTag = ""
			continue
		}
		if network.IsSquattedUnderlayHop(h.IP, hInfo.ASN, tr.ResolvedIP) {
			h.IsPrivate = true
			h.CountryCode = ""
			h.CountryName = network.HopCountryNameSquatted
			h.City = ""
			h.ASN = 0
			h.Org = ""
			h.CarrierTag = ""
			continue
		}
		implausibleGeo := (h.CountryCode == "" && h.CountryName == network.HopCountryNameUnlocated) ||
			network.IsPhysicallyImplausibleHopCountry(tr.Hops, i, hInfo.CountryCode, originCountry, tr.ResolvedIP)
		if implausibleGeo {
			h.CountryCode = ""
			h.CountryName = network.HopCountryNameUnlocated
			h.City = ""
		} else {
			if hInfo.CountryCode != "" {
				h.CountryCode = hInfo.CountryCode
			}
			if hInfo.CountryName != "" {
				h.CountryName = hInfo.CountryName
			}
			if hInfo.City != "" {
				h.City = hInfo.City
			}
		}
		if hInfo.ASN != 0 {
			h.ASN = hInfo.ASN
		}
		if hInfo.Org != "" {
			h.Org = hInfo.Org
		}
		if hInfo.CarrierTag != "" {
			h.CarrierTag = hInfo.CarrierTag
		}
	}
}

func (s *Server) enrichServerViewGeo(v *model.AggregatedServerView) {
	if s.geo == nil || v == nil {
		return
	}

	var boundAgentPublicIP string
	if v.BoundAgent != nil {
		s.enrichMonitorNodeGeo(v.BoundAgent)
		if network.IsPublicIP(v.BoundAgent.PublicIP) {
			boundAgentPublicIP = strings.TrimSpace(v.BoundAgent.PublicIP)
		}
	}

	lookupIP := ""
	switch {
	case network.IsPublicIP(v.ResolvedIP):
		lookupIP = strings.TrimSpace(v.ResolvedIP)
	case boundAgentPublicIP != "":
		// Fallback for internal/LAN servers bound to an Agent with a real public egress IP.
		lookupIP = boundAgentPublicIP
	case network.IsPublicIP(v.Server.Host):
		lookupIP = strings.TrimSpace(v.Server.Host)
	}

	if lookupIP != "" {
		info := s.geo.LookupIP(lookupIP)
		if !info.IsPrivate {
			if v.EntryCountryName == "内网/保留" {
				v.EntryCountryName = ""
			}
			if info.CountryCode != "" {
				if v.EntryCountry != "" && v.EntryCountry != info.CountryCode && info.City == "" {
					v.EntryCity = ""
				}
				v.EntryCountry = info.CountryCode
			}
			if info.CountryName != "" {
				v.EntryCountryName = info.CountryName
			}
			if info.City != "" {
				v.EntryCity = info.City
			}
			if info.ASN != 0 {
				v.EntryASN = info.ASN
			}
			if info.Org != "" {
				v.EntryOrg = info.Org
			}
			if v.PrimaryCarrier == "" && info.CarrierTag != "" {
				v.PrimaryCarrier = info.CarrierTag
			}
		}
	}

	for i := range v.PerProbe {
		if v.PerProbe[i].LatestTrace != nil {
			s.enrichTracerouteSnapshotLive(v.PerProbe[i].LatestTrace, v.PerProbe[i].ProbeRegionCode, boundAgentPublicIP)
		}
	}
}

func (s *Server) enrichServerViewsGeo(views []model.AggregatedServerView) {
	if s.geo == nil {
		return
	}
	for i := range views {
		s.enrichServerViewGeo(&views[i])
	}
}

func (s *Server) enrichStabilityReportGeo(ctx context.Context, report *model.StabilitySummary) {
	if s.geo == nil || report == nil {
		return
	}

	var boundAgentIPByServer map[string]string
	loadBoundAgentIPs := func() map[string]string {
		if boundAgentIPByServer != nil {
			return boundAgentIPByServer
		}
		boundAgentIPByServer = make(map[string]string)
		if s.store == nil {
			return boundAgentIPByServer
		}
		srvs, err := s.store.ListServers(ctx, true)
		if err != nil {
			return boundAgentIPByServer
		}
		agents, err := s.store.ListNodes(ctx, "agents")
		if err != nil {
			return boundAgentIPByServer
		}
		agentIPs := make(map[string]string, len(agents))
		for _, a := range agents {
			if network.IsPublicIP(a.PublicIP) {
				agentIPs[a.ID] = strings.TrimSpace(a.PublicIP)
			}
		}
		for _, srv := range srvs {
			if srv.BoundAgentID != "" {
				if ip, ok := agentIPs[srv.BoundAgentID]; ok {
					boundAgentIPByServer[srv.ID] = ip
				}
			}
		}
		return boundAgentIPByServer
	}

	for i := range report.Servers {
		st := &report.Servers[i]
		lookupIP := ""
		switch {
		case network.IsPublicIP(st.ResolvedIP):
			lookupIP = strings.TrimSpace(st.ResolvedIP)
		case network.IsPublicIP(st.Host):
			lookupIP = strings.TrimSpace(st.Host)
		default:
			if ip := loadBoundAgentIPs()[st.ServerID]; network.IsPublicIP(ip) {
				lookupIP = ip
			}
		}
		if lookupIP == "" {
			continue
		}
		info := s.geo.LookupIP(lookupIP)
		if info.IsPrivate {
			continue
		}
		if st.EntryCountryName == "内网/保留" {
			st.EntryCountryName = ""
		}
		if info.CountryCode != "" {
			st.EntryCountry = info.CountryCode
		}
		if info.CountryName != "" {
			st.EntryCountryName = info.CountryName
		}
		if info.City != "" {
			st.EntryCity = info.City
		}
		if info.ASN != 0 {
			st.EntryASN = info.ASN
		}
		if info.Org != "" {
			st.EntryOrg = info.Org
		}
		if st.PrimaryCarrier == "" && info.CarrierTag != "" {
			st.PrimaryCarrier = info.CarrierTag
		}
	}
}
