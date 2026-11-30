package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"owncore.ping/internal/model"
	"owncore.ping/internal/store"
)

func (s *Scheduler) now() time.Time {
	if s.opts.NowFunc != nil {
		return s.opts.NowFunc()
	}
	return time.Now()
}

func (s *Scheduler) windowReportLoop(ctx context.Context) {
	// Brief startup delay so HTTP listener and store initialize cleanly before 24h backfill.
	select {
	case <-ctx.Done():
		return
	case <-time.After(3 * time.Second):
	}

	backfillCtx, cancelBackfill := context.WithTimeout(ctx, 2*time.Minute)
	if count, err := s.RunWindowReportsOnce(backfillCtx, true); err != nil && ctx.Err() == nil {
		log.Printf("[scheduler] window report startup backfill error: %v", err)
	} else if count > 0 {
		log.Printf("[scheduler] window report startup backfill generated %d archive(s)", count)
	}
	cancelBackfill()

	ticker := time.NewTicker(s.opts.WindowReportCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			if _, err := s.RunWindowReportsOnce(runCtx, false); err != nil && ctx.Err() == nil {
				log.Printf("[scheduler] window report check error: %v", err)
			}
			cancel()
		}
	}
}

// RunWindowReportsOnce inspects all enabled AutoArchive time windows and generates any completed
// archived reports that have passed WindowReportGracePeriod and do not yet exist in SQLite.
// When backfill24h is true, it scans the last 24 hours silently (triggerSource="backfill") and
// never dispatches external notifications.
func (s *Scheduler) RunWindowReportsOnce(ctx context.Context, backfill24h bool) (int, error) {
	if s.store == nil {
		return 0, nil
	}

	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return 0, err
	}
	if !settings.WindowReportEnabled {
		return 0, nil
	}

	loc, _ := store.LoadReportLocation(settings.ReportTimezone)
	windows, err := s.store.ListReportTimeWindows(ctx, true)
	if err != nil {
		return 0, err
	}
	if len(windows) == 0 {
		return 0, nil
	}

	needProbers := false
	for _, w := range windows {
		if w.Enabled && w.AutoArchive && w.ProbeScope == model.ProbeScopeAllAndEach {
			needProbers = true
			break
		}
	}
	var probers []model.MonitorNode
	if needProbers {
		probers, err = s.store.ListNodes(ctx, "probers")
		if err != nil {
			return 0, err
		}
	}

	nowLoc := s.now().In(loc)
	grace := s.opts.WindowReportGracePeriod
	if grace <= 0 {
		grace = 2 * time.Minute
	}
	latestEndUnix := nowLoc.Add(-grace).Unix()

	var earliestEndUnix int64
	var triggerSource string
	if backfill24h {
		earliestEndUnix = nowLoc.Add(-24 * time.Hour).Unix()
		triggerSource = model.WindowTriggerBackfill
	} else {
		earliestEndUnix = nowLoc.Add(-(2*grace + 15*time.Minute)).Unix()
		triggerSource = model.WindowTriggerAuto
	}

	generated := 0
	var errs []error

	for _, win := range windows {
		if !win.Enabled || !win.AutoArchive {
			continue
		}
		probeIDs := resolveWindowProbeIDs(win, probers)

		// Evaluate candidate start dates (today-2d, today-1d, today) in chronological order so
		// normal windows, 19:00-24:00 windows, and cross-midnight windows (e.g. 23:00-02:00)
		// all resolve accurately against [earliestEndUnix, latestEndUnix].
		for _, dayOffset := range []int{-2, -1, 0} {
			if ctx.Err() != nil {
				return generated, ctx.Err()
			}
			reportDate := nowLoc.AddDate(0, 0, dayOffset).Format("2006-01-02")
			_, toUnix, _, err := store.ResolveWindowBounds(win, reportDate, loc)
			if err != nil {
				errs = append(errs, fmt.Errorf("resolve window %s (%s): %w", win.ID, reportDate, err))
				continue
			}
			if toUnix < earliestEndUnix || toUnix > latestEndUnix {
				continue
			}

			for _, probeID := range probeIDs {
				exists, err := s.store.WindowReportExists(ctx, win.ID, reportDate, probeID)
				if err != nil {
					errs = append(errs, fmt.Errorf("check window report %s/%s/%s: %w", win.ID, reportDate, probeID, err))
					continue
				}
				if exists {
					continue
				}

				rep, created, err := s.store.GenerateAndSaveWindowReport(ctx, win.ID, reportDate, probeID, triggerSource)
				if err != nil {
					errs = append(errs, fmt.Errorf("generate window report %s/%s/%s: %w", win.ID, reportDate, probeID, err))
					continue
				}
				if !created || rep == nil {
					continue
				}
				generated++

				if triggerSource == model.WindowTriggerAuto && win.AutoNotify && len(win.ChannelIDs) > 0 && s.opts.ReportNotifier != nil {
					if sendErr := s.dispatchWindowReportNotification(ctx, rep, win.ChannelIDs); sendErr != nil {
						log.Printf("[scheduler] auto-notify window report %s (%s %s) failed: %v", rep.ID, rep.ReportDate, rep.WindowName, sendErr)
					}
				}
			}
		}
	}

	return generated, errors.Join(errs...)
}

// GenerateWindowReportsManual generates or refreshes window reports manually for a given
// reportDate (defaults to today in configured reportTimezone) and probeNodeID (defaults to "all").
// When windowID is empty or "all", all enabled time windows are generated.
func (s *Scheduler) GenerateWindowReportsManual(
	ctx context.Context,
	windowID, reportDate, probeNodeID string,
	sendNotify bool,
) ([]model.WindowReport, error) {
	if s.store == nil {
		return nil, errors.New("store is not initialized")
	}

	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	loc, _ := store.LoadReportLocation(settings.ReportTimezone)

	reportDate = strings.TrimSpace(reportDate)
	if reportDate == "" {
		reportDate = s.now().In(loc).Format("2006-01-02")
	} else {
		if _, parseErr := time.Parse("2006-01-02", reportDate); parseErr != nil {
			return nil, fmt.Errorf("报告日期格式无效，应为 YYYY-MM-DD: %w", parseErr)
		}
	}

	probeNodeID = strings.TrimSpace(probeNodeID)
	if probeNodeID == "" {
		probeNodeID = "all"
	}

	windowID = strings.TrimSpace(windowID)
	var targetWindows []model.ReportTimeWindow
	if windowID == "" || strings.EqualFold(windowID, "all") {
		list, listErr := s.store.ListReportTimeWindows(ctx, true)
		if listErr != nil {
			return nil, listErr
		}
		if len(list) == 0 {
			return nil, errors.New("当前没有已启用的时段规则")
		}
		targetWindows = list
	} else {
		win, getErr := s.store.GetReportTimeWindow(ctx, windowID)
		if getErr != nil {
			return nil, getErr
		}
		targetWindows = []model.ReportTimeWindow{*win}
	}

	reports := make([]model.WindowReport, 0, len(targetWindows))
	for _, win := range targetWindows {
		rep, _, genErr := s.store.GenerateAndSaveWindowReport(ctx, win.ID, reportDate, probeNodeID, model.WindowTriggerManual)
		if genErr != nil {
			return reports, genErr
		}
		if rep == nil {
			continue
		}
		if sendNotify && len(win.ChannelIDs) > 0 && s.opts.ReportNotifier != nil {
			_ = s.dispatchWindowReportNotification(ctx, rep, win.ChannelIDs)
		}
		reports = append(reports, *rep)
	}
	return reports, nil
}

// NotifyWindowReport sends (or re-sends) an archived window report through overrideChannelIDs
// or, if empty, the channel IDs configured on the report's time window rule.
func (s *Scheduler) NotifyWindowReport(
	ctx context.Context,
	reportID string,
	overrideChannelIDs []string,
) (*model.WindowReport, error) {
	if s.store == nil {
		return nil, errors.New("store is not initialized")
	}
	rep, err := s.store.GetWindowReport(ctx, strings.TrimSpace(reportID))
	if err != nil {
		return nil, err
	}

	channelIDs := cleanChannelIDs(overrideChannelIDs)
	if len(channelIDs) == 0 && rep.WindowID != "" {
		if win, winErr := s.store.GetReportTimeWindow(ctx, rep.WindowID); winErr == nil && win != nil {
			channelIDs = cleanChannelIDs(win.ChannelIDs)
		}
	}
	if len(channelIDs) == 0 {
		return rep, errors.New("未指定通知渠道且该时段未绑定通知渠道")
	}
	if s.opts.ReportNotifier == nil {
		return rep, errors.New("通知引擎未初始化")
	}

	if sendErr := s.dispatchWindowReportNotification(ctx, rep, channelIDs); sendErr != nil {
		return rep, sendErr
	}
	return rep, nil
}

func (s *Scheduler) dispatchWindowReportNotification(ctx context.Context, rep *model.WindowReport, channelIDs []string) error {
	ev := buildWindowReportAlertEvent(rep, s.now())
	sentCount, sendErr := s.opts.ReportNotifier.SendCustomNotification(ctx, channelIDs, ev)

	status := model.NotifyStatusSent
	errText := ""
	if sendErr != nil {
		status = model.NotifyStatusFailed
		errText = sendErr.Error()
	} else if sentCount == 0 {
		sendErr = errors.New("未找到已启用的通知渠道")
		status = model.NotifyStatusFailed
		errText = sendErr.Error()
	}

	rep.NotifyStatus = status
	rep.NotifyError = errText
	if updateErr := s.store.UpdateWindowReportNotifyStatus(ctx, rep.ID, status, errText); updateErr != nil {
		log.Printf("[scheduler] update window report notify status (%s) failed: %v", rep.ID, updateErr)
	}
	return sendErr
}

func buildWindowReportAlertEvent(rep *model.WindowReport, now time.Time) model.AlertEvent {
	severity := model.SeverityInfo
	if rep.VsBaseline.Severity == model.DeltaSeverityDegraded {
		severity = model.SeverityWarn
	}

	title := fmt.Sprintf("时段网络报告 | %s %s (%s-%s)", rep.ReportDate, rep.WindowName, rep.StartTime, rep.EndTime)

	parts := []string{
		fmt.Sprintf(
			"监测 %d 台服务器（样本 %d 条），平均延迟 %.1f ms，P95 %.1f ms，丢包 %.2f%%，在线率 %.2f%%，综合评分 %.1f",
			rep.ServerCount,
			rep.TotalSamples,
			rep.OverallAvgLatencyMs,
			rep.OverallP95LatencyMs,
			rep.OverallAvgLossPct,
			rep.OverallUptimePct,
			rep.StabilityScore,
		),
	}
	if rep.VsBaseline.Available {
		refLabel := strings.TrimSpace(rep.VsBaseline.ReferenceLabel)
		if refLabel == "" {
			refLabel = "基线时段"
		}
		parts = append(parts, fmt.Sprintf(
			"对比%s: %+.1f ms (%+.1f%%)，丢包 %+.2f%% [%s]",
			refLabel,
			rep.VsBaseline.AvgMsDelta,
			rep.VsBaseline.AvgMsPct,
			rep.VsBaseline.LossPctDelta,
			windowDeltaSeverityZh(rep.VsBaseline.Severity),
		))
	}
	if rep.VsYesterday.Available {
		parts = append(parts, fmt.Sprintf(
			"对比昨日同时段: %+.1f ms (%+.1f%%)，丢包 %+.2f%%",
			rep.VsYesterday.AvgMsDelta,
			rep.VsYesterday.AvgMsPct,
			rep.VsYesterday.LossPctDelta,
		))
	}
	if rep.WorstDegradedServerName != "" {
		parts = append(parts, fmt.Sprintf(
			"劣化最明显节点: %s (%+.1f ms / %+.1f%%)",
			rep.WorstDegradedServerName,
			rep.WorstDegradedDeltaMs,
			rep.WorstDegradedDeltaPct,
		))
	}

	probeName := strings.TrimSpace(rep.ProbeNodeName)
	if probeName == "" {
		if rep.ProbeNodeID == "" || rep.ProbeNodeID == "all" {
			probeName = "全部汇聚视图"
		} else {
			probeName = rep.ProbeNodeID
		}
	}

	nowUTC := now.UTC()
	return model.AlertEvent{
		RuleID:        rep.WindowID,
		RuleName:      "时段自动报告: " + rep.WindowName,
		TargetID:      rep.ID,
		TargetName:    fmt.Sprintf("%s %s (%s-%s)", rep.ReportDate, rep.WindowName, rep.StartTime, rep.EndTime),
		ProbeNodeID:   rep.ProbeNodeID,
		ProbeNodeName: probeName,
		EventType:     "window_report",
		Severity:      severity,
		Title:         title,
		Detail:        strings.Join(parts, "；"),
		MetricValue:   rep.OverallAvgLatencyMs,
		TsUnix:        nowUTC.Unix(),
		Timestamp:     nowUTC.Format(time.RFC3339),
	}
}

func resolveWindowProbeIDs(win model.ReportTimeWindow, probers []model.MonitorNode) []string {
	ids := []string{"all"}
	seen := map[string]struct{}{"all": {}}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	switch win.ProbeScope {
	case model.ProbeScopeAllAndEach:
		for _, p := range probers {
			add(p.ID)
		}
	case model.ProbeScopeCustom:
		for _, pid := range win.ProbeNodeIDs {
			add(pid)
		}
	default:
		// ProbeScopeAllAggregate -> ["all"] only.
	}
	return ids
}

func cleanChannelIDs(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		id := strings.TrimSpace(item)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func windowDeltaSeverityZh(sev string) string {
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
