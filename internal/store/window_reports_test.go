package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"owncore.ping/internal/model"
)

func TestModelWindowHelpersAndDeltaClassification(t *testing.T) {
	if got := model.FormatMinuteOfDay(0); got != "00:00" {
		t.Fatalf("FormatMinuteOfDay(0) = %q, want 00:00", got)
	}
	if got := model.FormatMinuteOfDay(420); got != "07:00" {
		t.Fatalf("FormatMinuteOfDay(420) = %q, want 07:00", got)
	}
	if got := model.FormatMinuteOfDay(1440); got != "24:00" {
		t.Fatalf("FormatMinuteOfDay(1440) = %q, want 24:00", got)
	}

	if m, err := model.ParseTimeOfDay("00:00", false); err != nil || m != 0 {
		t.Fatalf("ParseTimeOfDay(00:00) = %d, %v", m, err)
	}
	if m, err := model.ParseTimeOfDay("24:00", true); err != nil || m != 1440 {
		t.Fatalf("ParseTimeOfDay(24:00, true) = %d, %v", m, err)
	}
	if _, err := model.ParseTimeOfDay("24:00", false); err == nil {
		t.Fatalf("expected error for 24:00 with allow24=false")
	}
	for _, bad := range []string{"", "25:00", "24:01", "12:60", "12:5", "-1:00", "abc"} {
		if _, err := model.ParseTimeOfDay(bad, true); err == nil {
			t.Fatalf("expected error for invalid time %q", bad)
		}
	}

	// Normal window via StartTime/EndTime.
	wNorm, err := (model.ReportTimeWindow{
		Name:      "晚高峰",
		StartTime: "19:00",
		EndTime:   "24:00",
		Enabled:   true,
	}).Normalize()
	if err != nil {
		t.Fatalf("Normalize normal window failed: %v", err)
	}
	if wNorm.StartMinute != 1140 || wNorm.EndMinute != 1440 || wNorm.IsCrossMidnight() || wNorm.DurationMinutes() != 300 {
		t.Fatalf("unexpected normalized window: %+v", wNorm)
	}
	if wNorm.ProbeScope != model.ProbeScopeAllAggregate || wNorm.ChannelIDs == nil || wNorm.ProbeNodeIDs == nil {
		t.Fatalf("expected default probeScope and non-nil slices: %+v", wNorm)
	}
	if !wNorm.ContainsMinute(1140) || !wNorm.ContainsMinute(1439) || wNorm.ContainsMinute(1139) || wNorm.ContainsMinute(0) {
		t.Fatalf("unexpected ContainsMinute behavior for 19:00-24:00")
	}

	// Cross-midnight window 23:00-02:00.
	wCross, err := (model.ReportTimeWindow{
		Name:         "深夜跨零点",
		StartTime:    "23:00",
		EndTime:      "02:00",
		ProbeScope:   model.ProbeScopeCustom,
		ProbeNodeIDs: []string{"p1", " p1 ", "p2"},
		Enabled:      true,
	}).Normalize()
	if err != nil {
		t.Fatalf("Normalize cross-midnight window failed: %v", err)
	}
	if !wCross.IsCrossMidnight() || wCross.DurationMinutes() != 180 || len(wCross.ProbeNodeIDs) != 2 {
		t.Fatalf("unexpected cross-midnight window: %+v", wCross)
	}
	if !wCross.ContainsMinute(23*60) || !wCross.ContainsMinute(23*60+59) || !wCross.ContainsMinute(0) || !wCross.ContainsMinute(119) {
		t.Fatalf("cross-midnight should contain 23:00..01:59")
	}
	if wCross.ContainsMinute(120) || wCross.ContainsMinute(22*60+59) {
		t.Fatalf("cross-midnight should exclude 02:00 and 22:59")
	}

	// Equal start and end must fail.
	if _, err := (model.ReportTimeWindow{Name: "Bad", StartMinute: 600, EndMinute: 600}).Normalize(); err == nil {
		t.Fatalf("expected error when StartMinute == EndMinute")
	}

	// Delta classification & computation.
	if got := model.ClassifyPingDelta(55, 10, 0); got != model.DeltaSeverityDegraded {
		t.Fatalf("expected degraded for +55ms, got %s", got)
	}
	if got := model.ClassifyPingDelta(10, 36, 0); got != model.DeltaSeverityDegraded {
		t.Fatalf("expected degraded for +36%%, got %s", got)
	}
	if got := model.ClassifyPingDelta(0, 0, 2.5); got != model.DeltaSeverityDegraded {
		t.Fatalf("expected degraded for +2.5%% loss, got %s", got)
	}
	if got := model.ClassifyPingDelta(22, 10, 0); got != model.DeltaSeverityElevated {
		t.Fatalf("expected elevated for +22ms, got %s", got)
	}
	if got := model.ClassifyPingDelta(5, 16, 0); got != model.DeltaSeverityElevated {
		t.Fatalf("expected elevated for +16%%, got %s", got)
	}
	if got := model.ClassifyPingDelta(0, 0, 0.8); got != model.DeltaSeverityElevated {
		t.Fatalf("expected elevated for +0.8%% loss, got %s", got)
	}
	if got := model.ClassifyPingDelta(-25, -10, 0); got != model.DeltaSeverityImproved {
		t.Fatalf("expected improved for -25ms, got %s", got)
	}
	if got := model.ClassifyPingDelta(3, 5, 0.1); got != model.DeltaSeverityStable {
		t.Fatalf("expected stable, got %s", got)
	}

	d := model.ComputeMetricDelta("凌晨低峰", 90, 120, 8, 2.5, 97, 78, 50, 60, 2, 0, 100, 96, 20)
	if !d.Available || d.AvgMsDelta != 40 || d.AvgMsPct != 80 || d.Severity != model.DeltaSeverityDegraded {
		t.Fatalf("unexpected computed delta: %+v", d)
	}
	dEmpty := model.ComputeMetricDelta("凌晨低峰", 90, 120, 8, 0, 100, 90, 0, 0, 0, 0, 0, 0, 0)
	if dEmpty.Available || dEmpty.Severity != model.DeltaSeverityStable {
		t.Fatalf("expected unavailable delta for refSamples=0, got %+v", dEmpty)
	}

	// SystemSettings ReportTimezone normalization.
	sDefault := (model.SystemSettings{}).Normalize()
	if sDefault.ReportTimezone != "Asia/Shanghai" {
		t.Fatalf("expected empty timezone normalized to Asia/Shanghai, got %q", sDefault.ReportTimezone)
	}
	sInvalid := (model.SystemSettings{ReportTimezone: "Invalid/NoSuchZone"}).Normalize()
	if sInvalid.ReportTimezone != "Asia/Shanghai" {
		t.Fatalf("expected invalid timezone normalized to Asia/Shanghai, got %q", sInvalid.ReportTimezone)
	}
	sValid := (model.SystemSettings{ReportTimezone: "America/New_York"}).Normalize()
	if sValid.ReportTimezone != "America/New_York" {
		t.Fatalf("expected valid timezone preserved, got %q", sValid.ReportTimezone)
	}
}

func TestDefaultWindowsSeedSentinelAndLegacySettingsCompat(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "seed_test.db")

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// Default settings include WindowReportEnabled=true and ReportTimezone=Asia/Shanghai.
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if !settings.WindowReportEnabled || settings.ReportTimezone != "Asia/Shanghai" {
		t.Fatalf("unexpected default window report settings: %+v", settings)
	}

	// Default 4 windows seeded on first open.
	wins, err := st.ListReportTimeWindows(ctx, false)
	if err != nil {
		t.Fatalf("ListReportTimeWindows failed: %v", err)
	}
	if len(wins) != 4 {
		t.Fatalf("expected 4 default windows, got %d", len(wins))
	}
	if wins[0].ID != "win-off-peak" || !wins[0].IsBaseline || wins[0].StartTime != "00:00" || wins[0].EndTime != "07:00" {
		t.Fatalf("unexpected first default window: %+v", wins[0])
	}
	if wins[3].ID != "win-evening-peak" || wins[3].StartTime != "19:00" || wins[3].EndTime != "24:00" {
		t.Fatalf("unexpected fourth default window: %+v", wins[3])
	}

	// Delete all 4 windows intentionally, close, and reopen: sentinel prevents re-seeding.
	for _, w := range wins {
		if err := st.DeleteReportTimeWindow(ctx, w.ID); err != nil {
			t.Fatalf("DeleteReportTimeWindow(%s) failed: %v", w.ID, err)
		}
	}

	// Simulate legacy settings JSON that lacked windowReportEnabled and reportTimezone keys.
	legacyJSON := `{"siteName":"LegacySite","monitoringEnabled":true,"centerProbeEnabled":true,"guestPrivacyMode":false}`
	if _, err := st.writeDB.ExecContext(ctx, `UPDATE settings SET value_json = ? WHERE key = ?`, legacyJSON, settingsKeySystem); err != nil {
		t.Fatalf("write legacy settings failed: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Re-Open failed: %v", err)
	}
	defer func() { _ = st2.Close() }()

	winsAfter, err := st2.ListReportTimeWindows(ctx, false)
	if err != nil {
		t.Fatalf("ListReportTimeWindows after reopen failed: %v", err)
	}
	if len(winsAfter) != 0 {
		t.Fatalf("expected 0 windows after intentional deletion and reopen, got %d", len(winsAfter))
	}

	legacyLoaded, err := st2.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings on legacy JSON failed: %v", err)
	}
	if legacyLoaded.SiteName != "LegacySite" || legacyLoaded.GuestPrivacyMode {
		t.Fatalf("expected legacy fields preserved: %+v", legacyLoaded)
	}
	if !legacyLoaded.WindowReportEnabled || legacyLoaded.ReportTimezone != "Asia/Shanghai" {
		t.Fatalf("expected missing keys in legacy JSON to default WindowReportEnabled=true and Asia/Shanghai, got %+v", legacyLoaded)
	}

	// Explicit false must persist cleanly.
	legacyLoaded.WindowReportEnabled = false
	legacyLoaded.ReportTimezone = "Asia/Tokyo"
	saved, err := st2.SaveSettings(ctx, legacyLoaded)
	if err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	reloaded, err := st2.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings after save failed: %v", err)
	}
	if saved.WindowReportEnabled || reloaded.WindowReportEnabled || reloaded.ReportTimezone != "Asia/Tokyo" {
		t.Fatalf("expected persisted false and Asia/Tokyo, got %+v", reloaded)
	}
}

func TestReportTimeWindowCRUDAndBaselineExclusivity(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// Create a new cross-midnight window as baseline -> old baseline win-off-peak must be cleared.
	created, err := st.CreateReportTimeWindow(ctx, model.ReportTimeWindow{
		Name:        "深夜跨日窗",
		StartTime:   "23:00",
		EndTime:     "02:00",
		IsBaseline:  true,
		Enabled:     true,
		AutoArchive: true,
		AutoNotify:  true,
		ChannelIDs:  []string{"ch-1"},
		ProbeScope:  model.ProbeScopeAllAndEach,
		SortOrder:   5,
	})
	if err != nil {
		t.Fatalf("CreateReportTimeWindow failed: %v", err)
	}
	if created.ID == "" || !created.IsBaseline || !created.IsCrossMidnight() {
		t.Fatalf("unexpected created window: %+v", created)
	}

	oldBase, err := st.GetReportTimeWindow(ctx, "win-off-peak")
	if err != nil {
		t.Fatalf("GetReportTimeWindow(win-off-peak) failed: %v", err)
	}
	if oldBase.IsBaseline {
		t.Fatalf("expected win-off-peak isBaseline to be cleared after creating new baseline")
	}

	// Update win-daytime to be baseline -> created window must lose baseline flag.
	daytime, err := st.GetReportTimeWindow(ctx, "win-daytime")
	if err != nil {
		t.Fatalf("GetReportTimeWindow(win-daytime) failed: %v", err)
	}
	daytime.IsBaseline = true
	daytime.Name = "日间基准"
	updated, err := st.UpdateReportTimeWindow(ctx, *daytime)
	if err != nil {
		t.Fatalf("UpdateReportTimeWindow failed: %v", err)
	}
	if !updated.IsBaseline || updated.Name != "日间基准" {
		t.Fatalf("unexpected updated window: %+v", updated)
	}

	createdReloaded, err := st.GetReportTimeWindow(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetReportTimeWindow(created) failed: %v", err)
	}
	if createdReloaded.IsBaseline {
		t.Fatalf("expected previous custom baseline to be cleared after update")
	}

	if err := st.DeleteReportTimeWindow(ctx, created.ID); err != nil {
		t.Fatalf("DeleteReportTimeWindow failed: %v", err)
	}
	if _, err := st.GetReportTimeWindow(ctx, created.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	if err := st.DeleteReportTimeWindow(ctx, "win-nonexistent"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound on unknown delete, got %v", err)
	}
}

func TestLoadReportLocationAndResolveWindowBounds(t *testing.T) {
	locSH, tzSH := LoadReportLocation("")
	if locSH == nil || tzSH != "Asia/Shanghai" {
		t.Fatalf("LoadReportLocation('') = (%v, %q)", locSH, tzSH)
	}
	locNY, tzNY := LoadReportLocation("America/New_York")
	if locNY == nil || tzNY != "America/New_York" {
		t.Fatalf("LoadReportLocation(America/New_York) = (%v, %q)", locNY, tzNY)
	}
	locFallback, tzFallback := LoadReportLocation("Not/AZone")
	if locFallback == nil || tzFallback != "Asia/Shanghai" {
		t.Fatalf("LoadReportLocation(invalid) = (%v, %q)", locFallback, tzFallback)
	}

	// Monday 2026-11-30, normal window 00:00-07:00
	from1, to1, wknd1, err := ResolveWindowBounds(model.ReportTimeWindow{StartMinute: 0, EndMinute: 420}, "2026-11-30", locSH)
	if err != nil || wknd1 || to1-from1 != 7*3600 {
		t.Fatalf("ResolveWindowBounds 00:00-07:00: from=%d to=%d wknd=%v err=%v", from1, to1, wknd1, err)
	}

	// Monday 2026-11-30, end-of-day 19:00-24:00
	from2, to2, wknd2, err := ResolveWindowBounds(model.ReportTimeWindow{StartMinute: 1140, EndMinute: 1440}, "2026-11-30", locSH)
	if err != nil || wknd2 || to2-from2 != 5*3600 {
		t.Fatalf("ResolveWindowBounds 19:00-24:00: from=%d to=%d wknd=%v err=%v", from2, to2, wknd2, err)
	}
	if time.Unix(to2, 0).In(locSH).Format("2006-01-02 15:04") != "2026-12-01 00:00" {
		t.Fatalf("expected 24:00 to resolve to next day 00:00, got %s", time.Unix(to2, 0).In(locSH).Format("2006-01-02 15:04"))
	}

	// Saturday 2026-11-28, cross-midnight 23:00-02:00
	from3, to3, wknd3, err := ResolveWindowBounds(model.ReportTimeWindow{StartMinute: 1380, EndMinute: 120}, "2026-11-28", locSH)
	if err != nil || !wknd3 || to3-from3 != 3*3600 {
		t.Fatalf("ResolveWindowBounds 23:00-02:00: from=%d to=%d wknd=%v err=%v", from3, to3, wknd3, err)
	}
	if time.Unix(from3, 0).In(locSH).Format("2006-01-02 15:04") != "2026-11-28 23:00" ||
		time.Unix(to3, 0).In(locSH).Format("2006-01-02 15:04") != "2026-11-29 02:00" {
		t.Fatalf("unexpected cross-midnight bounds: %s -> %s",
			time.Unix(from3, 0).In(locSH).Format("2006-01-02 15:04"),
			time.Unix(to3, 0).In(locSH).Format("2006-01-02 15:04"))
	}
}

func TestBuildTimeWindowAnalysisMultiTierAndFilters(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	probe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "东京探针",
		Role:       model.RoleProbe,
		RegionCode: "JP",
		RegionName: "日本",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	srvPeak, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "洛杉矶晚高峰波动机",
		GroupName: "北美",
		Host:      "us-west.example.com",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateServer srvPeak failed: %v", err)
	}
	srvStable, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "香港稳定线路",
		GroupName: "亚太",
		Host:      "hk-cn2.example.com",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateServer srvStable failed: %v", err)
	}

	loc, _ := LoadReportLocation("Asia/Shanghai")
	nowLocal := time.Now().In(loc)
	// Build samples across the past 6 complete calendar days (so both weekdays and weekend are guaranteed present).
	var samples []model.ProbeSample
	var traces []model.TracerouteSnapshot
	for daysAgo := 1; daysAgo <= 6; daysAgo++ {
		d := nowLocal.AddDate(0, 0, -daysAgo)
		mkTs := func(hour, min int) int64 {
			return time.Date(d.Year(), d.Month(), d.Day(), hour, min, 0, 0, loc).Unix()
		}
		// Off-peak (02:00): both servers fast
		samples = append(samples,
			model.ProbeSample{
				ServerID: srvPeak.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(2, 10), ResolvedIP: "203.0.113.10",
				EffectiveMs: 120, EffectiveJitterMs: 2.0, EffectiveLossPct: 0, Reachable: true,
			},
			model.ProbeSample{
				ServerID: srvStable.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(2, 10), ResolvedIP: "198.51.100.20",
				EffectiveMs: 32, EffectiveJitterMs: 1.0, EffectiveLossPct: 0, Reachable: true,
			},
		)
		// Morning peak (09:00)
		samples = append(samples,
			model.ProbeSample{
				ServerID: srvPeak.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(9, 15), ResolvedIP: "203.0.113.10",
				EffectiveMs: 132, EffectiveJitterMs: 3.0, EffectiveLossPct: 0, Reachable: true,
			},
			model.ProbeSample{
				ServerID: srvStable.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(9, 15), ResolvedIP: "198.51.100.20",
				EffectiveMs: 35, EffectiveJitterMs: 1.2, EffectiveLossPct: 0, Reachable: true,
			},
		)
		// Evening peak (21:00): srvPeak severely degraded (+80% latency + 4% loss), srvStable stays steady.
		samples = append(samples,
			model.ProbeSample{
				ServerID: srvPeak.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(21, 5), ResolvedIP: "203.0.113.10",
				EffectiveMs: 216, EffectiveJitterMs: 18.0, EffectiveLossPct: 4.0, Reachable: true,
			},
			model.ProbeSample{
				ServerID: srvStable.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(21, 5), ResolvedIP: "198.51.100.20",
				EffectiveMs: 34, EffectiveJitterMs: 1.5, EffectiveLossPct: 0, Reachable: true,
			},
		)
		if daysAgo == 1 {
			traces = append(traces,
				model.TracerouteSnapshot{
					ServerID: srvPeak.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(2, 15), ResolvedIP: "203.0.113.10",
					EntryCountry: "US", EntryCountryName: "美国", PrimaryCarrier: "163", PathSignature: "JP>US|163",
				},
				model.TracerouteSnapshot{
					ServerID: srvPeak.ID, ProbeNodeID: probe.ID, TsUnix: mkTs(21, 10), ResolvedIP: "203.0.113.10",
					EntryCountry: "US", EntryCountryName: "美国", PrimaryCarrier: "NTT", IsDetour: true, DetourReason: "晚高峰绕行",
					PathSignature: "JP>SG>US|NTT",
				},
			)
		}
	}

	if _, _, err := st.IngestProbeBatch(ctx, probe.ID, "batch-win-analysis", samples, traces); err != nil {
		t.Fatalf("IngestProbeBatch failed: %v", err)
	}

	// Raw fallback works for 7d before RunDownsampleAndPrune is even called.
	analysis, err := st.BuildTimeWindowAnalysis(ctx, TimeWindowAnalysisQuery{
		ProbeNodeID: "all",
		Range:       "7d",
		DayType:     model.DayTypeAll,
	})
	if err != nil {
		t.Fatalf("BuildTimeWindowAnalysis(7d raw fallback) failed: %v", err)
	}
	if analysis.ServerCount != 2 || analysis.TotalSamples != len(samples) {
		t.Fatalf("unexpected counts: servers=%d samples=%d (want 2 / %d)", analysis.ServerCount, analysis.TotalSamples, len(samples))
	}
	if len(analysis.HourlyProfile) != 24 {
		t.Fatalf("expected 24 hourly profile points, got %d", len(analysis.HourlyProfile))
	}
	if analysis.HourlyProfile[21].WindowID != "win-evening-peak" || analysis.HourlyProfile[21].SampleCount == 0 {
		t.Fatalf("unexpected hour 21 profile: %+v", analysis.HourlyProfile[21])
	}
	if len(analysis.AvailableGroups) != 2 || analysis.AvailableGroups[0] != "亚太" || analysis.AvailableGroups[1] != "北美" {
		t.Fatalf("unexpected AvailableGroups: %+v", analysis.AvailableGroups)
	}
	if analysis.BaselineWindowID != "win-off-peak" {
		t.Fatalf("expected baseline win-off-peak, got %q", analysis.BaselineWindowID)
	}

	// Verify evening peak global bucket reflects degradation and route drift/detour.
	var eveningBucket *model.WindowMetricBucket
	for i := range analysis.Windows {
		if analysis.Windows[i].WindowID == "win-evening-peak" {
			eveningBucket = &analysis.Windows[i]
		}
	}
	if eveningBucket == nil || !eveningBucket.VsBaseline.Available || eveningBucket.VsBaseline.Severity != model.DeltaSeverityDegraded {
		t.Fatalf("expected degraded evening peak bucket, got %+v", eveningBucket)
	}
	if eveningBucket.RouteChangeCount != 1 || eveningBucket.DetourCount != 1 {
		t.Fatalf("expected routeChange=1 detour=1 in evening peak, got %+v", eveningBucket)
	}

	// Verify servers sorted by WorstDeltaPct DESC: srvPeak first!
	if len(analysis.Servers) != 2 || analysis.Servers[0].ServerID != srvPeak.ID {
		t.Fatalf("expected srvPeak ranked first, got %+v", analysis.Servers)
	}
	if analysis.Servers[0].WorstWindowID != "win-evening-peak" || analysis.Servers[0].WorstSeverity != model.DeltaSeverityDegraded {
		t.Fatalf("unexpected worst server breakdown: %+v", analysis.Servers[0])
	}
	if len(analysis.Servers[0].DailyTrends) == 0 || len(analysis.DailyTrends) == 0 {
		t.Fatalf("expected populated daily trends globally and per-server")
	}
	if analysis.Summary == "" || len(analysis.Recommendations) == 0 {
		t.Fatalf("expected Chinese summary and recommendations")
	}

	// Group filter & DayType filter checks.
	asiaOnly, err := st.BuildTimeWindowAnalysis(ctx, TimeWindowAnalysisQuery{
		ProbeNodeID: probe.ID,
		Range:       "7d",
		GroupName:   "亚太",
	})
	if err != nil {
		t.Fatalf("BuildTimeWindowAnalysis(group=亚太) failed: %v", err)
	}
	if asiaOnly.ServerCount != 1 || asiaOnly.Servers[0].ServerID != srvStable.ID {
		t.Fatalf("expected only srvStable for 亚太 group, got %+v", asiaOnly.Servers)
	}
	if len(asiaOnly.AvailableGroups) != 2 {
		t.Fatalf("expected AvailableGroups to retain all groups even when filtered, got %+v", asiaOnly.AvailableGroups)
	}

	wkndAnalysis, err := st.BuildTimeWindowAnalysis(ctx, TimeWindowAnalysisQuery{
		Range:   "7d",
		DayType: model.DayTypeWeekend,
	})
	if err != nil {
		t.Fatalf("BuildTimeWindowAnalysis(weekend) failed: %v", err)
	}
	wkdayAnalysis, err := st.BuildTimeWindowAnalysis(ctx, TimeWindowAnalysisQuery{
		Range:   "7d",
		DayType: model.DayTypeWeekday,
	})
	if err != nil {
		t.Fatalf("BuildTimeWindowAnalysis(weekday) failed: %v", err)
	}
	if wkndAnalysis.TotalSamples == 0 || wkdayAnalysis.TotalSamples == 0 || wkndAnalysis.TotalSamples+wkdayAnalysis.TotalSamples != analysis.TotalSamples {
		t.Fatalf("weekday (%d) + weekend (%d) should equal all (%d)", wkdayAnalysis.TotalSamples, wkndAnalysis.TotalSamples, analysis.TotalSamples)
	}

	// Single-server filter check.
	singleSrv, err := st.BuildTimeWindowAnalysis(ctx, TimeWindowAnalysisQuery{
		Range:    "7d",
		ServerID: srvPeak.ID,
	})
	if err != nil {
		t.Fatalf("BuildTimeWindowAnalysis(serverId) failed: %v", err)
	}
	if singleSrv.ServerCount != 1 || singleSrv.Servers[0].ServerID != srvPeak.ID {
		t.Fatalf("expected single server breakdown, got %+v", singleSrv.Servers)
	}

	// Downsample into 5m and 1h rollups and verify 7d (5m tier) & 30d (1h tier) analysis still work!
	if err := st.RunDownsampleAndPrune(ctx, time.Now().UTC(), model.DefaultSystemSettings()); err != nil {
		t.Fatalf("RunDownsampleAndPrune failed: %v", err)
	}
	analysis7dRollup, err := st.BuildTimeWindowAnalysis(ctx, TimeWindowAnalysisQuery{Range: "7d"})
	if err != nil {
		t.Fatalf("BuildTimeWindowAnalysis(7d rollup) failed: %v", err)
	}
	if analysis7dRollup.TotalSamples != len(samples) {
		t.Fatalf("expected 7d rollup totalSamples=%d, got %d", len(samples), analysis7dRollup.TotalSamples)
	}
	analysis30dRollup, err := st.BuildTimeWindowAnalysis(ctx, TimeWindowAnalysisQuery{Range: "30d"})
	if err != nil {
		t.Fatalf("BuildTimeWindowAnalysis(30d rollup) failed: %v", err)
	}
	if analysis30dRollup.TotalSamples != len(samples) {
		t.Fatalf("expected 30d 1h-rollup totalSamples=%d, got %d", len(samples), analysis30dRollup.TotalSamples)
	}
}

func TestGenerateAndSaveWindowReportDualDeltasIdempotencyAndPruning(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	srv1, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "日本晚高峰测试服",
		GroupName: "亚太",
		Host:      "jp-test.example.com",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateServer srv1 failed: %v", err)
	}
	srv2, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "新加坡平稳服",
		GroupName: "亚太",
		Host:      "sg-test.example.com",
		TCPPort:   443,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("CreateServer srv2 failed: %v", err)
	}

	loc, _ := LoadReportLocation("Asia/Shanghai")
	nowLocal := time.Now().In(loc)
	// Use yesterday as targetDate so the full day's windows are safely in the past.
	targetDay := nowLocal.AddDate(0, 0, -1)
	targetDate := targetDay.Format("2006-01-02")

	var samples []model.ProbeSample
	// Populate prior 3 days (d-3, d-2, d-1 relative to targetDay) evening-peak samples for VsYesterday & Vs7dAvg.
	for back := 1; back <= 3; back++ {
		d := targetDay.AddDate(0, 0, -back)
		tsEv := time.Date(d.Year(), d.Month(), d.Day(), 20, 30, 0, 0, loc).Unix()
		samples = append(samples,
			model.ProbeSample{
				ServerID: srv1.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsEv, ResolvedIP: "192.0.2.1",
				EffectiveMs: 60, EffectiveJitterMs: 2.0, EffectiveLossPct: 0, Reachable: true,
			},
			model.ProbeSample{
				ServerID: srv2.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsEv, ResolvedIP: "192.0.2.2",
				EffectiveMs: 40, EffectiveJitterMs: 1.0, EffectiveLossPct: 0, Reachable: true,
			},
		)
	}

	// Target day off-peak baseline (03:00): srv1=50ms, srv2=40ms.
	tsBase := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 3, 0, 0, 0, loc).Unix()
	// Exact boundary sample at 19:00:00: must belong ONLY to evening_peak [19:00, 24:00), NOT daytime [11:00, 19:00).
	tsBoundary := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 19, 0, 0, 0, loc).Unix()
	tsEvening := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 21, 0, 0, 0, loc).Unix()

	samples = append(samples,
		model.ProbeSample{
			ServerID: srv1.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsBase, ResolvedIP: "192.0.2.1",
			EffectiveMs: 50, EffectiveJitterMs: 1.5, EffectiveLossPct: 0, Reachable: true,
		},
		model.ProbeSample{
			ServerID: srv2.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsBase, ResolvedIP: "192.0.2.2",
			EffectiveMs: 40, EffectiveJitterMs: 1.0, EffectiveLossPct: 0, Reachable: true,
		},
		// Target day evening peak: srv1 jumps to 110ms (+120% vs baseline 50ms, +83.3% vs yesterday 60ms) with 3% loss.
		model.ProbeSample{
			ServerID: srv1.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsBoundary, ResolvedIP: "192.0.2.1",
			EffectiveMs: 100, EffectiveJitterMs: 8.0, EffectiveLossPct: 2.0, Reachable: true,
		},
		model.ProbeSample{
			ServerID: srv1.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsEvening, ResolvedIP: "192.0.2.1",
			EffectiveMs: 120, EffectiveJitterMs: 10.0, EffectiveLossPct: 4.0, Reachable: true,
		},
		model.ProbeSample{
			ServerID: srv2.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsEvening, ResolvedIP: "192.0.2.2",
			EffectiveMs: 42, EffectiveJitterMs: 1.2, EffectiveLossPct: 0, Reachable: true,
		},
	)

	if _, _, err := st.IngestProbeBatch(ctx, model.DefaultCenterNodeID, "batch-window-report", samples, nil); err != nil {
		t.Fatalf("IngestProbeBatch failed: %v", err)
	}

	// Verify boundary check: daytime [11:00, 19:00) must have 0 samples (19:00:00 excluded!).
	dayRep, dayCreated, err := st.GenerateAndSaveWindowReport(ctx, "win-daytime", targetDate, "all", model.WindowTriggerAuto)
	if err != nil {
		t.Fatalf("GenerateAndSaveWindowReport(daytime) failed: %v", err)
	}
	if !dayCreated || dayRep.TotalSamples != 0 {
		t.Fatalf("expected daytime report created with 0 samples (19:00 excluded), got created=%v samples=%d", dayCreated, dayRep.TotalSamples)
	}

	// Generate target evening peak report (auto).
	existsBefore, err := st.WindowReportExists(ctx, "win-evening-peak", targetDate, "all")
	if err != nil || existsBefore {
		t.Fatalf("expected WindowReportExists=false before generate, got %v err=%v", existsBefore, err)
	}

	rep, created, err := st.GenerateAndSaveWindowReport(ctx, "win-evening-peak", targetDate, "all", model.WindowTriggerAuto)
	if err != nil {
		t.Fatalf("GenerateAndSaveWindowReport(evening) failed: %v", err)
	}
	if !created {
		t.Fatalf("expected created=true on first auto generation")
	}
	if rep.TotalSamples != 3 || rep.ServerCount != 2 {
		t.Fatalf("expected totalSamples=3 serverCount=2, got %d / %d", rep.TotalSamples, rep.ServerCount)
	}
	if !rep.VsBaseline.Available || rep.VsBaseline.ReferenceLabel != "凌晨低峰" || rep.VsBaseline.Severity != model.DeltaSeverityDegraded {
		t.Fatalf("unexpected VsBaseline: %+v", rep.VsBaseline)
	}
	if !rep.VsYesterday.Available || rep.VsYesterday.ReferenceLabel != "昨日同时段" {
		t.Fatalf("unexpected VsYesterday: %+v", rep.VsYesterday)
	}
	if !rep.Vs7dAvg.Available || rep.Vs7dAvg.ReferenceLabel != "近7日同时段均值" {
		t.Fatalf("unexpected Vs7dAvg: %+v", rep.Vs7dAvg)
	}
	if rep.WorstDegradedServerID != srv1.ID || rep.WorstDegradedDeltaPct < 100 {
		t.Fatalf("expected srv1 as worst degraded server, got id=%s pct=%.2f", rep.WorstDegradedServerID, rep.WorstDegradedDeltaPct)
	}
	if len(rep.Servers) != 2 || !rep.Servers[0].VsBaseline.Available || !rep.Servers[0].VsYesterday.Available || !rep.Servers[0].Vs7dAvg.Available {
		t.Fatalf("expected per-server dual-dimension deltas populated: %+v", rep.Servers)
	}
	if len(rep.Timeline) == 0 || !strings.Contains(rep.Summary, "晚高峰") {
		t.Fatalf("expected timeline and Chinese summary, got tl=%d summary=%q", len(rep.Timeline), rep.Summary)
	}

	existsAfter, err := st.WindowReportExists(ctx, "win-evening-peak", targetDate, "all")
	if err != nil || !existsAfter {
		t.Fatalf("expected WindowReportExists=true after generate, got %v err=%v", existsAfter, err)
	}

	// Idempotent auto/backfill re-run must NOT overwrite and returns created=false with same ID.
	if err := st.UpdateWindowReportNotifyStatus(ctx, rep.ID, model.NotifyStatusSent, ""); err != nil {
		t.Fatalf("UpdateWindowReportNotifyStatus failed: %v", err)
	}
	repDup, createdDup, err := st.GenerateAndSaveWindowReport(ctx, "win-evening-peak", targetDate, "all", model.WindowTriggerBackfill)
	if err != nil {
		t.Fatalf("backfill GenerateAndSaveWindowReport failed: %v", err)
	}
	if createdDup || repDup.ID != rep.ID || repDup.NotifyStatus != model.NotifyStatusSent {
		t.Fatalf("expected backfill to return existing untouched report, got created=%v id=%s notify=%s", createdDup, repDup.ID, repDup.NotifyStatus)
	}

	// Manual regeneration recomputes in place while preserving ID and CreatedAt.
	if err := st.InsertProbeSample(ctx, model.ProbeSample{
		ServerID: srv1.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: tsEvening + 60, ResolvedIP: "192.0.2.1",
		EffectiveMs: 140, EffectiveJitterMs: 12.0, EffectiveLossPct: 5.0, Reachable: true,
	}); err != nil {
		t.Fatalf("InsertProbeSample failed: %v", err)
	}
	repManual, createdManual, err := st.GenerateAndSaveWindowReport(ctx, "win-evening-peak", targetDate, "all", model.WindowTriggerManual)
	if err != nil {
		t.Fatalf("manual GenerateAndSaveWindowReport failed: %v", err)
	}
	if createdManual || repManual.ID != rep.ID || repManual.CreatedAt != rep.CreatedAt || repManual.TotalSamples != 4 {
		t.Fatalf("expected manual regeneration to preserve ID/CreatedAt and update TotalSamples=4, got created=%v id=%s samples=%d",
			createdManual, repManual.ID, repManual.TotalSamples)
	}

	// Compact list vs full get & DBStats check.
	list, total, err := st.ListWindowReports(ctx, WindowReportListFilter{
		ProbeNodeID: "all",
		WindowID:    "win-evening-peak",
		DateFrom:    targetDate,
		DateTo:      targetDate,
		Limit:       10,
	})
	if err != nil {
		t.Fatalf("ListWindowReports failed: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].ID != rep.ID {
		t.Fatalf("unexpected ListWindowReports result: total=%d len=%d", total, len(list))
	}
	if len(list[0].Servers) != 0 || len(list[0].Timeline) != 0 {
		t.Fatalf("expected compact ListWindowReports to omit Servers and Timeline")
	}

	fullRep, err := st.GetWindowReport(ctx, rep.ID)
	if err != nil {
		t.Fatalf("GetWindowReport failed: %v", err)
	}
	if len(fullRep.Servers) != 2 || len(fullRep.Timeline) == 0 {
		t.Fatalf("expected GetWindowReport to include Servers and Timeline")
	}

	dbStats, err := st.GetDBStats(ctx)
	if err != nil {
		t.Fatalf("GetDBStats failed: %v", err)
	}
	if dbStats.WindowReportCount != 2 {
		t.Fatalf("expected WindowReportCount=2, got %d", dbStats.WindowReportCount)
	}

	// Verify baseline window report itself falls back to same-day 24h average for VsBaseline.
	baseRep, baseCreated, err := st.GenerateAndSaveWindowReport(ctx, "win-off-peak", targetDate, "all", model.WindowTriggerAuto)
	if err != nil {
		t.Fatalf("GenerateAndSaveWindowReport(off-peak) failed: %v", err)
	}
	if !baseCreated || !baseRep.VsBaseline.Available || baseRep.VsBaseline.ReferenceLabel != "当日全天均值" {
		t.Fatalf("expected baseline window report to compare against 当日全天均值, got %+v", baseRep.VsBaseline)
	}

	// Verify RunDownsampleAndPrune prunes expired window_reports older than Rollup1hRetentionDays.
	oldDate := nowLocal.AddDate(0, 0, -120).Format("2006-01-02")
	oldRep, _, err := st.GenerateAndSaveWindowReport(ctx, "win-evening-peak", oldDate, "all", model.WindowTriggerManual)
	if err != nil {
		t.Fatalf("GenerateAndSaveWindowReport(oldDate) failed: %v", err)
	}
	if err := st.RunDownsampleAndPrune(ctx, time.Now().UTC(), model.DefaultSystemSettings()); err != nil {
		t.Fatalf("RunDownsampleAndPrune failed: %v", err)
	}
	if _, err := st.GetWindowReport(ctx, oldRep.ID); err != ErrNotFound {
		t.Fatalf("expected old window report (>90d) to be pruned, got err=%v", err)
	}
	if _, err := st.GetWindowReport(ctx, rep.ID); err != nil {
		t.Fatalf("expected recent window report to remain after prune, got err=%v", err)
	}

	// DeleteWindowReport check.
	if err := st.DeleteWindowReport(ctx, rep.ID); err != nil {
		t.Fatalf("DeleteWindowReport failed: %v", err)
	}
	if _, err := st.GetWindowReport(ctx, rep.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after DeleteWindowReport, got %v", err)
	}
}
