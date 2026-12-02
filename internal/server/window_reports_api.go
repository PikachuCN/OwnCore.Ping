package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"owncore.ping/internal/geo"
	"owncore.ping/internal/model"
	"owncore.ping/internal/scheduler"
	"owncore.ping/internal/store"
)

func (s *Server) effectiveScheduler() *scheduler.Scheduler {
	if s.scheduler != nil {
		return s.scheduler
	}
	return scheduler.New(s.store, s.hub, nil, scheduler.Options{
		ReportNotifier: s.alertEngine,
	})
}

// --- Public Dashboard Window Reports API ---

func (s *Server) handleDashboardListReportWindows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取系统配置失败")
		return
	}
	windows, err := s.store.ListReportTimeWindows(ctx, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取时段规则失败")
		return
	}
	privacy := isPrivacyEnforced(ctx)
	out := make([]model.ReportTimeWindow, len(windows))
	for i, item := range windows {
		// Never expose internal alert channel IDs on public endpoints.
		item.ChannelIDs = nil
		if privacy {
			item.Name = MaskText(item.Name)
		}
		out[i] = item
	}
	_, tzName := store.LoadReportLocation(settings.ReportTimezone)
	writeJSON(w, http.StatusOK, map[string]any{
		"windows":             out,
		"timezone":            tzName,
		"enabled":             settings.WindowReportEnabled,
		"windowReportEnabled": settings.WindowReportEnabled,
	})
}

func (s *Server) handleDashboardWindowAnalysis(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := parseWindowAnalysisQuery(r)
	q.IncludeHidden = isAdminAuthenticated(ctx)
	analysis, err := s.store.BuildTimeWindowAnalysis(ctx, q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成分时段对比分析失败")
		return
	}
	if isPrivacyEnforced(ctx) {
		analysis = maskTimeWindowAnalysis(analysis)
	} else {
		analysis.PrivacyEnforced = false
	}
	writeJSON(w, http.StatusOK, analysis)
}

func (s *Server) handleDashboardWindowAnalysisExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := parseWindowAnalysisQuery(r)
	q.IncludeHidden = isAdminAuthenticated(ctx)
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "md"
	}

	analysis, err := s.store.BuildTimeWindowAnalysis(ctx, q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "导出分时段分析报告失败")
		return
	}
	if isPrivacyEnforced(ctx) {
		analysis = maskTimeWindowAnalysis(analysis)
	} else {
		analysis.PrivacyEnforced = false
	}

	fileRange := sanitizeFilenamePart(analysis.Range)
	if fileRange == "" {
		fileRange = "7d"
	}
	if format == "json" {
		b, err := json.MarshalIndent(analysis, "", "  ")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "序列化 JSON 失败")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="owncore-window-analysis-%s.json"`, fileRange))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
		return
	}

	md := renderTimeWindowAnalysisMarkdown(analysis)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="owncore-window-analysis-%s.md"`, fileRange))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}

func stampWindowReportServerVisibility(rep *model.WindowReport, hiddenServerIDs map[string]struct{}) {
	if rep == nil || len(rep.Servers) == 0 {
		return
	}
	for i := range rep.Servers {
		_, rep.Servers[i].Hidden = hiddenServerIDs[rep.Servers[i].ServerID]
	}
}

func filterNonHiddenServers(servers []model.ServerTarget) []model.ServerTarget {
	if len(servers) == 0 {
		return servers
	}
	out := make([]model.ServerTarget, 0, len(servers))
	for _, srv := range servers {
		if !srv.Hidden {
			out = append(out, srv)
		}
	}
	return out
}

func (s *Server) handleDashboardListWindowArchives(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	privacy := isPrivacyEnforced(ctx)
	filter := parseWindowArchiveFilter(r)

	if !authed {
		hiddenServerIDs, _, scopeErr := s.store.ListHiddenAccessScope(ctx)
		if scopeErr != nil {
			writeError(w, http.StatusInternalServerError, "读取服务器可见范围失败")
			return
		}
		if len(hiddenServerIDs) > 0 {
			fullFilter := filter
			fullFilter.IncludeServers = true
			fullFilter.NoLimit = true
			rawReports, _, err := s.store.ListWindowReports(ctx, fullFilter)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "查询归档时段报告失败")
				return
			}
			limit := filter.Limit
			if limit <= 0 {
				limit = 50
			}
			if limit > 500 {
				limit = 500
			}
			var knownServers []model.ServerTarget
			if privacy {
				allKnown, _ := s.store.ListServers(ctx, false)
				knownServers = filterNonHiddenServers(allKnown)
			}
			visibleReports := make([]model.WindowReport, 0, limit)
			visibleTotal := 0
			for i := range rawReports {
				pruned, ok := s.store.PruneHiddenServersFromWindowReport(ctx, &rawReports[i], hiddenServerIDs, false)
				if !ok || pruned == nil {
					continue
				}
				visibleTotal++
				if len(visibleReports) < limit {
					if privacy {
						pruned = maskWindowReportWithServers(pruned, knownServers)
					} else {
						pruned.PrivacyEnforced = false
					}
					pruned.Servers = nil
					pruned.Timeline = nil
					visibleReports = append(visibleReports, *pruned)
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"reports":         visibleReports,
				"total":           visibleTotal,
				"privacyEnforced": privacy,
			})
			return
		}
	}

	reports, total, err := s.store.ListWindowReports(ctx, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询归档时段报告失败")
		return
	}
	if reports == nil {
		reports = []model.WindowReport{}
	}
	if privacy {
		knownServers, _ := s.store.ListServers(ctx, false)
		if !authed {
			knownServers = filterNonHiddenServers(knownServers)
		}
		masked := make([]model.WindowReport, len(reports))
		for i := range reports {
			masked[i] = *maskWindowReportWithServers(&reports[i], knownServers)
		}
		reports = masked
	} else {
		for i := range reports {
			reports[i].PrivacyEnforced = false
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reports":         reports,
		"total":           total,
		"privacyEnforced": privacy,
	})
}

func (s *Server) handleDashboardGetWindowArchive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "缺少归档报告 ID")
		return
	}
	rep, err := s.store.GetWindowReport(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到归档时段报告")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取归档时段报告失败")
		return
	}
	hiddenServerIDs, _, scopeErr := s.store.ListHiddenAccessScope(ctx)
	if scopeErr != nil {
		writeError(w, http.StatusInternalServerError, "读取服务器可见范围失败")
		return
	}
	if !authed {
		if len(hiddenServerIDs) > 0 {
			pruned, ok := s.store.PruneHiddenServersFromWindowReport(ctx, rep, hiddenServerIDs, true)
			if !ok || pruned == nil {
				writeError(w, http.StatusNotFound, "未找到归档时段报告")
				return
			}
			rep = pruned
		}
	} else {
		stampWindowReportServerVisibility(rep, hiddenServerIDs)
	}
	if isPrivacyEnforced(ctx) {
		knownServers, _ := s.store.ListServers(ctx, false)
		if !authed {
			knownServers = filterNonHiddenServers(knownServers)
		}
		rep = maskWindowReportWithServers(rep, knownServers)
	} else {
		rep.PrivacyEnforced = false
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleDashboardExportWindowArchive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	authed := isAdminAuthenticated(ctx)
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "缺少归档报告 ID")
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "md"
	}

	rep, err := s.store.GetWindowReport(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到归档时段报告")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "导出归档时段报告失败")
		return
	}
	hiddenServerIDs, _, scopeErr := s.store.ListHiddenAccessScope(ctx)
	if scopeErr != nil {
		writeError(w, http.StatusInternalServerError, "读取服务器可见范围失败")
		return
	}
	if !authed {
		if len(hiddenServerIDs) > 0 {
			pruned, ok := s.store.PruneHiddenServersFromWindowReport(ctx, rep, hiddenServerIDs, true)
			if !ok || pruned == nil {
				writeError(w, http.StatusNotFound, "未找到归档时段报告")
				return
			}
			rep = pruned
		}
	} else {
		stampWindowReportServerVisibility(rep, hiddenServerIDs)
	}
	if isPrivacyEnforced(ctx) {
		knownServers, _ := s.store.ListServers(ctx, false)
		if !authed {
			knownServers = filterNonHiddenServers(knownServers)
		}
		rep = maskWindowReportWithServers(rep, knownServers)
	} else {
		rep.PrivacyEnforced = false
	}

	slug := rep.WindowSlug
	if slug == "" {
		slug = rep.WindowID
	}
	fileTag := sanitizeFilenamePart(rep.ReportDate + "-" + slug)
	if fileTag == "" {
		fileTag = "archive"
	}

	if format == "json" {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "序列化 JSON 失败")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="owncore-window-report-%s.json"`, fileTag))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
		return
	}

	md := renderWindowReportMarkdown(rep)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="owncore-window-report-%s.md"`, fileTag))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}

// --- Admin Window Reports CRUD, Config, Manual Generate & Notify API ---

func (s *Server) handleAdminListReportWindows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取系统配置失败")
		return
	}
	windows, err := s.store.ListReportTimeWindows(ctx, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取时段规则列表失败")
		return
	}
	if windows == nil {
		windows = []model.ReportTimeWindow{}
	}
	_, tzName := store.LoadReportLocation(settings.ReportTimezone)
	writeJSON(w, http.StatusOK, map[string]any{
		"windows":             windows,
		"timezone":            tzName,
		"enabled":             settings.WindowReportEnabled,
		"windowReportEnabled": settings.WindowReportEnabled,
	})
}

func (s *Server) handleAdminCreateReportWindow(w http.ResponseWriter, r *http.Request) {
	var req model.ReportTimeWindow
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "时段规则参数格式错误")
		return
	}
	created, err := s.store.CreateReportTimeWindow(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"window": created})
}

func (s *Server) handleAdminUpdateReportWindow(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req model.ReportTimeWindow
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "时段规则参数格式错误")
		return
	}
	req.ID = id
	updated, err := s.store.UpdateReportTimeWindow(r.Context(), req)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到时段规则")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"window": updated})
}

func (s *Server) handleAdminDeleteReportWindow(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteReportTimeWindow(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "未找到时段规则")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除时段规则失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleAdminUpdateWindowReportConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		WindowReportEnabled *bool   `json:"windowReportEnabled"`
		ReportTimezone      *string `json:"reportTimezone"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "配置参数格式错误")
		return
	}

	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取系统配置失败")
		return
	}
	if req.WindowReportEnabled != nil {
		settings.WindowReportEnabled = *req.WindowReportEnabled
	}
	if req.ReportTimezone != nil {
		tz := strings.TrimSpace(*req.ReportTimezone)
		if tz == "" {
			tz = "Asia/Shanghai"
		}
		if _, loadErr := time.LoadLocation(tz); loadErr != nil {
			writeError(w, http.StatusBadRequest, "无效的 IANA 时区名称: "+tz)
			return
		}
		settings.ReportTimezone = tz
	}

	saved, err := s.store.SaveSettings(ctx, settings)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存时段报告配置失败")
		return
	}
	if s.hub != nil {
		s.hub.BroadcastSettings(saved)
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": saved})
}

func (s *Server) handleAdminListWindowArchives(w http.ResponseWriter, r *http.Request) {
	filter := parseWindowArchiveFilter(r)
	reports, total, err := s.store.ListWindowReports(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询归档时段报告失败")
		return
	}
	if reports == nil {
		reports = []model.WindowReport{}
	}
	for i := range reports {
		reports[i].PrivacyEnforced = false
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reports":         reports,
		"total":           total,
		"privacyEnforced": false,
	})
}

func (s *Server) handleAdminGenerateWindowReports(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WindowID    string `json:"windowId"`
		ReportDate  string `json:"reportDate"`
		ProbeNodeID string `json:"probeNodeId"`
		ProbeID     string `json:"probeId"`
		Notify      bool   `json:"notify"`
	}
	if r.Body != nil {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "手动生成参数格式错误")
			return
		}
	}
	probeID := strings.TrimSpace(req.ProbeNodeID)
	if probeID == "" {
		probeID = strings.TrimSpace(req.ProbeID)
	}

	reports, err := s.effectiveScheduler().GenerateWindowReportsManual(
		r.Context(),
		req.WindowID,
		req.ReportDate,
		probeID,
		req.Notify,
	)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到指定的时段规则")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if reports == nil {
		reports = []model.WindowReport{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reports": reports,
		"count":   len(reports),
	})
}

func (s *Server) handleAdminNotifyWindowArchive(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "缺少归档报告 ID")
		return
	}
	var req struct {
		ChannelIDs []string `json:"channelIds"`
	}
	if r.Body != nil {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "推送参数格式错误")
			return
		}
	}

	rep, err := s.effectiveScheduler().NotifyWindowReport(r.Context(), id, req.ChannelIDs)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "未找到归档时段报告")
		return
	}
	if err != nil {
		status := http.StatusBadGateway
		if rep != nil && rep.NotifyStatus != model.NotifyStatusFailed {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{
			"ok":     false,
			"error":  err.Error(),
			"report": rep,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"report": rep,
	})
}

func (s *Server) handleAdminDeleteWindowArchive(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteWindowReport(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "未找到归档时段报告")
			return
		}
		writeError(w, http.StatusInternalServerError, "删除归档报告失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

// --- Query Parsers & Markdown Renderers (Zero Emoji) ---

func parseWindowAnalysisQuery(r *http.Request) store.TimeWindowAnalysisQuery {
	q := r.URL.Query()
	return store.TimeWindowAnalysisQuery{
		ProbeNodeID: strings.TrimSpace(q.Get("probeId")),
		Range:       strings.TrimSpace(q.Get("range")),
		DayType:     strings.TrimSpace(q.Get("dayType")),
		GroupName:   strings.TrimSpace(q.Get("group")),
		ServerID:    strings.TrimSpace(q.Get("serverId")),
	}
}

func parseWindowArchiveFilter(r *http.Request) store.WindowReportListFilter {
	q := r.URL.Query()
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	return store.WindowReportListFilter{
		ProbeNodeID: strings.TrimSpace(q.Get("probeId")),
		WindowID:    strings.TrimSpace(q.Get("windowId")),
		DateFrom:    strings.TrimSpace(q.Get("dateFrom")),
		DateTo:      strings.TrimSpace(q.Get("dateTo")),
		Limit:       limit,
	}
}

func renderTimeWindowAnalysisMarkdown(a *model.TimeWindowAnalysis) string {
	var b strings.Builder
	b.WriteString("# OwnCore.Ping 分时段网络质量对比分析\n\n")
	b.WriteString(fmt.Sprintf("- 统计周期: `%s`\n", a.Range))
	b.WriteString(fmt.Sprintf("- 日期筛选: %s\n", dayTypeLabelZh(a.DayType)))
	b.WriteString(fmt.Sprintf("- 观测视角: %s (`%s`)\n", a.ProbeNodeName, a.ProbeNodeID))
	b.WriteString(fmt.Sprintf("- 统计时区: `%s`\n", a.Timezone))
	b.WriteString(fmt.Sprintf("- 基线参照: %s\n", a.BaselineLabel))
	if a.GroupName != "" {
		b.WriteString(fmt.Sprintf("- 分组筛选: %s\n", a.GroupName))
	}
	b.WriteString(fmt.Sprintf("- 监测服务器数: %d\n", a.ServerCount))
	b.WriteString(fmt.Sprintf("- 有效样本总数: %d\n", a.TotalSamples))
	b.WriteString(fmt.Sprintf("- 生成时间: %s\n\n", a.GeneratedAt))

	if a.Summary != "" {
		b.WriteString("## 综合结论\n\n")
		b.WriteString(a.Summary + "\n\n")
	}

	if len(a.Recommendations) > 0 {
		b.WriteString("## 运维建议\n\n")
		for _, rec := range a.Recommendations {
			b.WriteString("- " + rec + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## 各时段汇总与基线对比\n\n")
	b.WriteString("| 时段 | 时间范围 | 样本数 | 在线率 | 平均延迟 (ms) | P95 延迟 (ms) | 抖动 (ms) | 丢包率 | 相对基线变化 | 状态 | 评分 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, wb := range a.Windows {
		deltaText := "基线"
		statusText := "基准"
		if !wb.IsBaseline {
			if wb.VsBaseline.Available {
				deltaText = fmt.Sprintf("%+.1f ms (%+.1f%%)", wb.VsBaseline.AvgMsDelta, wb.VsBaseline.AvgMsPct)
				statusText = deltaSeverityLabelZh(wb.VsBaseline.Severity)
			} else {
				deltaText = "-"
				statusText = "-"
			}
		}
		b.WriteString(fmt.Sprintf(
			"| %s | `%s-%s` | %d | %.2f%% | %.1f | %.1f | %.1f | %.2f%% | %s | %s | %.1f (%s) |\n",
			escapeMDCell(wb.WindowName),
			escapeMDCell(wb.StartTime),
			escapeMDCell(wb.EndTime),
			wb.SampleCount,
			wb.UptimePct,
			wb.LatencyAvgMs,
			wb.LatencyP95Ms,
			wb.JitterAvgMs,
			wb.LossAvgPct,
			escapeMDCell(deltaText),
			escapeMDCell(statusText),
			wb.StabilityScore,
			gradeLabelZh(wb.StabilityGrade),
		))
	}

	if len(a.Servers) > 0 {
		b.WriteString("\n## 服务器分时段劣化明细\n\n")
		b.WriteString("| 服务器 | 地址 | 地区/线路 | 基线延迟 (ms) | 劣化最明显时段 | 相对基线变化 | 状态 |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, st := range a.Servers {
			addr := st.Host
			if st.TCPPort > 0 {
				addr = fmt.Sprintf("%s:%d", st.Host, st.TCPPort)
			}
			region := formatRegionCarrier(st.EntryCountryName, st.EntryCountry, st.PrimaryCarrier)
			worstWin := st.WorstWindowName
			if worstWin == "" {
				worstWin = "-"
			}
			deltaStr := "-"
			if st.WorstWindowName != "" {
				deltaStr = fmt.Sprintf("%+.1f ms (%+.1f%%)", st.WorstDeltaAvgMs, st.WorstDeltaPct)
			}
			b.WriteString(fmt.Sprintf(
				"| %s | `%s` | %s | %.1f | %s | %s | %s |\n",
				escapeMDCell(st.ServerName),
				escapeMDCell(addr),
				escapeMDCell(region),
				st.BaselineAvgMs,
				escapeMDCell(worstWin),
				escapeMDCell(deltaStr),
				escapeMDCell(deltaSeverityLabelZh(st.WorstSeverity)),
			))
		}
	}

	return b.String()
}

func renderWindowReportMarkdown(r *model.WindowReport) string {
	var b strings.Builder
	dayTag := "工作日"
	if r.IsWeekend {
		dayTag = "周末"
	}

	b.WriteString("# OwnCore.Ping 时段网络监测归档报告\n\n")
	b.WriteString(fmt.Sprintf("- 报告日期: `%s` (%s)\n", r.ReportDate, dayTag))
	b.WriteString(fmt.Sprintf("- 监测时段: %s (`%s-%s`, 时区 `%s`)\n", r.WindowName, r.StartTime, r.EndTime, r.Timezone))
	b.WriteString(fmt.Sprintf("- 观测视角: %s (`%s`)\n", r.ProbeNodeName, r.ProbeNodeID))
	b.WriteString(fmt.Sprintf("- 触发方式: %s\n", triggerSourceLabelZh(r.TriggerSource)))
	b.WriteString(fmt.Sprintf("- 监测服务器数: %d\n", r.ServerCount))
	b.WriteString(fmt.Sprintf("- 有效样本总数: %d\n", r.TotalSamples))
	b.WriteString(fmt.Sprintf("- 综合稳定性评分: **%.1f** (%s)\n\n", r.StabilityScore, gradeLabelZh(r.StabilityGrade)))

	b.WriteString("## 核心指标汇总\n\n")
	b.WriteString("| 指标 | 数值 |\n")
	b.WriteString("| --- | --- |\n")
	b.WriteString(fmt.Sprintf("| 整体在线率 | %.2f%% |\n", r.OverallUptimePct))
	b.WriteString(fmt.Sprintf("| 平均延迟 | %.1f ms |\n", r.OverallAvgLatencyMs))
	b.WriteString(fmt.Sprintf("| P95 延迟 | %.1f ms |\n", r.OverallP95LatencyMs))
	b.WriteString(fmt.Sprintf("| 最大延迟 | %.1f ms |\n", r.OverallMaxLatencyMs))
	b.WriteString(fmt.Sprintf("| 平均抖动 | %.1f ms |\n", r.OverallJitterMs))
	b.WriteString(fmt.Sprintf("| 平均丢包率 | %.2f%% |\n", r.OverallAvgLossPct))
	b.WriteString(fmt.Sprintf("| 中断事件总数 | %d |\n", r.TotalOutages))
	b.WriteString(fmt.Sprintf("| 路由漂移次数 | %d |\n\n", r.TotalRouteChanges))

	b.WriteString("## 多维度变化对比\n\n")
	b.WriteString("| 对比维度 | 参照基准 | 参考均延 (ms) | 延迟变化 | 丢包变化 | 评分变化 | 状态 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
	writeDeltaRow := func(label string, d model.MetricDelta) {
		if !d.Available {
			b.WriteString(fmt.Sprintf("| %s | - | - | - | - | - | 无基线数据 |\n", label))
			return
		}
		ref := d.ReferenceLabel
		if ref == "" {
			ref = "-"
		}
		b.WriteString(fmt.Sprintf(
			"| %s | %s | %.1f | %+.1f ms (%+.1f%%) | %+.2f%% | %+.1f | %s |\n",
			label,
			escapeMDCell(ref),
			d.RefAvgMs,
			d.AvgMsDelta,
			d.AvgMsPct,
			d.LossPctDelta,
			d.ScoreDelta,
			deltaSeverityLabelZh(d.Severity),
		))
	}
	writeDeltaRow("相对基线时段", r.VsBaseline)
	writeDeltaRow("相对昨日同时段", r.VsYesterday)
	writeDeltaRow("相对近7日同时段", r.Vs7dAvg)
	b.WriteString("\n")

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

	if len(r.Servers) > 0 {
		b.WriteString("## 服务器时段表现明细\n\n")
		b.WriteString("| 服务器 | 地址 | 地区/线路 | 在线率 | Avg/P95/Max (ms) | 丢包率 | 相对基线 | 相对昨日 | 相对近7日 | 评分 |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for _, st := range r.Servers {
			addr := st.Host
			if st.TCPPort > 0 {
				addr = fmt.Sprintf("%s:%d", st.Host, st.TCPPort)
			}
			region := formatRegionCarrier(st.EntryCountryName, st.EntryCountry, st.PrimaryCarrier)
			b.WriteString(fmt.Sprintf(
				"| %s | `%s` | %s | %.2f%% | %.1f / %.1f / %.1f | %.2f%% | %s | %s | %s | %.1f (%s) |\n",
				escapeMDCell(st.ServerName),
				escapeMDCell(addr),
				escapeMDCell(region),
				st.UptimePct,
				st.LatencyAvgMs, st.LatencyP95Ms, st.LatencyMaxMs,
				st.LossAvgPct,
				formatShortDelta(st.VsBaseline),
				formatShortDelta(st.VsYesterday),
				formatShortDelta(st.Vs7dAvg),
				st.StabilityScore,
				gradeLabelZh(st.StabilityGrade),
			))
		}
	}

	return b.String()
}

func formatRegionCarrier(countryName, countryCode, carrier string) string {
	region := strings.TrimSpace(countryName)
	if region == "" && strings.TrimSpace(countryCode) != "" {
		region = geo.CountryNameZH(countryCode)
	}
	if region == "" {
		region = "-"
	}
	if strings.TrimSpace(carrier) != "" {
		region += " / " + strings.TrimSpace(carrier)
	}
	return region
}

func formatShortDelta(d model.MetricDelta) string {
	if !d.Available {
		return "-"
	}
	return fmt.Sprintf("%+.1f ms (%+.1f%%)", d.AvgMsDelta, d.AvgMsPct)
}

func dayTypeLabelZh(dt string) string {
	switch strings.ToLower(strings.TrimSpace(dt)) {
	case model.DayTypeWeekday:
		return "仅工作日"
	case model.DayTypeWeekend:
		return "仅周末"
	default:
		return "全部日期"
	}
}

func deltaSeverityLabelZh(sev string) string {
	switch sev {
	case model.DeltaSeverityDegraded:
		return "明显劣化"
	case model.DeltaSeverityElevated:
		return "轻度升高"
	case model.DeltaSeverityImproved:
		return "明显改善"
	default:
		return "基本平稳"
	}
}

func triggerSourceLabelZh(src string) string {
	switch src {
	case model.WindowTriggerAuto:
		return "自动归档"
	case model.WindowTriggerBackfill:
		return "启动补录"
	case model.WindowTriggerManual:
		return "手动生成"
	default:
		return src
	}
}

func sanitizeFilenamePart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
