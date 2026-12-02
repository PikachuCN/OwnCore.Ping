package model

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Probe scope constants for scheduled window reports.
const (
	ProbeScopeAllAggregate = "all_aggregate"
	ProbeScopeAllAndEach   = "all_and_each"
	ProbeScopeCustom       = "custom"
)

// Trigger source constants for archived window reports.
const (
	WindowTriggerAuto     = "auto"
	WindowTriggerBackfill = "backfill"
	WindowTriggerManual   = "manual"
)

// Notification dispatch status constants for archived window reports.
const (
	NotifyStatusSkipped = "skipped"
	NotifyStatusSent    = "sent"
	NotifyStatusFailed  = "failed"
)

// Ping delta severity constants comparing a window against a reference baseline.
const (
	DeltaSeverityStable   = "stable"
	DeltaSeverityElevated = "elevated"
	DeltaSeverityDegraded = "degraded"
	DeltaSeverityImproved = "improved"
)

// Day-type filter constants for time-window analysis.
const (
	DayTypeAll     = "all"
	DayTypeWeekday = "weekday"
	DayTypeWeekend = "weekend"
)

// ReportTimeWindow defines one named daily time window used for ping change analysis and auto-archiving.
type ReportTimeWindow struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Slug         string   `json:"slug"`
	StartMinute  int      `json:"startMinute"`
	EndMinute    int      `json:"endMinute"`
	StartTime    string   `json:"startTime"`
	EndTime      string   `json:"endTime"`
	IsBaseline   bool     `json:"isBaseline"`
	Enabled      bool     `json:"enabled"`
	AutoArchive  bool     `json:"autoArchive"`
	AutoNotify   bool     `json:"autoNotify"`
	ChannelIDs   []string `json:"channelIds"`
	ProbeScope   string   `json:"probeScope"`
	ProbeNodeIDs []string `json:"probeNodeIds"`
	SortOrder    int      `json:"sortOrder"`
	CreatedAt    string   `json:"createdAt,omitempty"`
	UpdatedAt    string   `json:"updatedAt,omitempty"`
}

// FormatMinuteOfDay formats a minute offset [0..1440] as "HH:MM" (0 -> "00:00", 1440 -> "24:00").
func FormatMinuteOfDay(m int) string {
	if m < 0 {
		m = 0
	}
	if m > 1440 {
		m = 1440
	}
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// ParseTimeOfDay parses an "HH:MM" string into minute offset from midnight.
// When allow24 is true, "24:00" is accepted and returns 1440.
func ParseTimeOfDay(s string, allow24 bool) (int, error) {
	raw := strings.TrimSpace(s)
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid time format %q (expected HH:MM)", s)
	}
	if len(parts[0]) < 1 || len(parts[0]) > 2 || len(parts[1]) != 2 {
		return 0, fmt.Errorf("invalid time format %q (expected HH:MM)", s)
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, fmt.Errorf("invalid hour in %q: %w", s, err)
	}
	minute, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, fmt.Errorf("invalid minute in %q: %w", s, err)
	}
	if hour < 0 || minute < 0 || minute > 59 {
		return 0, fmt.Errorf("time out of range %q", s)
	}
	if hour == 24 {
		if allow24 && minute == 0 {
			return 1440, nil
		}
		return 0, fmt.Errorf("time out of range %q", s)
	}
	if hour > 23 {
		return 0, fmt.Errorf("time out of range %q", s)
	}
	return hour*60 + minute, nil
}

// IsCrossMidnight reports whether the window wraps across midnight (e.g. 23:00 to 02:00).
func (w ReportTimeWindow) IsCrossMidnight() bool {
	return w.EndMinute < w.StartMinute
}

// ContainsMinute reports whether minute-of-day min (0..1439) falls inside this window.
func (w ReportTimeWindow) ContainsMinute(min int) bool {
	if min < 0 || min >= 1440 {
		return false
	}
	if w.StartMinute == w.EndMinute {
		return false
	}
	if w.IsCrossMidnight() {
		return min >= w.StartMinute || min < w.EndMinute
	}
	return min >= w.StartMinute && min < w.EndMinute
}

// DurationMinutes returns the total length of this window in minutes.
func (w ReportTimeWindow) DurationMinutes() int {
	if w.StartMinute == w.EndMinute {
		return 0
	}
	if w.IsCrossMidnight() {
		return (1440 - w.StartMinute) + w.EndMinute
	}
	return w.EndMinute - w.StartMinute
}

// Normalize validates and normalizes a ReportTimeWindow, accepting either StartTime/EndTime
// or StartMinute/EndMinute and ensuring non-nil slice fields.
func (w ReportTimeWindow) Normalize() (ReportTimeWindow, error) {
	w.ID = strings.TrimSpace(w.ID)
	w.Name = strings.TrimSpace(w.Name)
	w.Slug = strings.TrimSpace(strings.ToLower(w.Slug))

	if w.Name == "" {
		return ReportTimeWindow{}, errors.New("window name is required")
	}

	if strings.TrimSpace(w.StartTime) != "" {
		m, err := ParseTimeOfDay(w.StartTime, false)
		if err != nil {
			return ReportTimeWindow{}, fmt.Errorf("invalid startTime: %w", err)
		}
		w.StartMinute = m
	} else if w.StartMinute < 0 || w.StartMinute >= 1440 {
		return ReportTimeWindow{}, fmt.Errorf("startMinute %d out of range [0, 1439]", w.StartMinute)
	}

	endStr := strings.TrimSpace(w.EndTime)
	if endStr != "" {
		m, err := ParseTimeOfDay(endStr, true)
		if err != nil {
			return ReportTimeWindow{}, fmt.Errorf("invalid endTime: %w", err)
		}
		if m == 0 && w.StartMinute > 0 {
			m = 1440
		}
		w.EndMinute = m
	} else if w.EndMinute < 0 || w.EndMinute > 1440 {
		return ReportTimeWindow{}, fmt.Errorf("endMinute %d out of range [0, 1440]", w.EndMinute)
	}

	if w.StartMinute == w.EndMinute {
		return ReportTimeWindow{}, errors.New("startMinute and endMinute cannot be equal")
	}

	w.StartTime = FormatMinuteOfDay(w.StartMinute)
	w.EndTime = FormatMinuteOfDay(w.EndMinute)

	if w.Slug == "" {
		w.Slug = buildWindowSlug(w.Name, w.ID)
	}

	switch strings.TrimSpace(w.ProbeScope) {
	case ProbeScopeAllAggregate, ProbeScopeAllAndEach, ProbeScopeCustom:
		w.ProbeScope = strings.TrimSpace(w.ProbeScope)
	default:
		w.ProbeScope = ProbeScopeAllAggregate
	}

	w.ChannelIDs = cleanUniqueStrings(w.ChannelIDs)
	w.ProbeNodeIDs = cleanUniqueStrings(w.ProbeNodeIDs)
	return w, nil
}

// DefaultReportTimeWindows returns the 4 built-in Chinese network observation windows.
func DefaultReportTimeWindows() []ReportTimeWindow {
	return []ReportTimeWindow{
		{
			ID:           "win-off-peak",
			Name:         "凌晨低峰",
			Slug:         "off_peak",
			StartMinute:  0,
			EndMinute:    420,
			StartTime:    "00:00",
			EndTime:      "07:00",
			IsBaseline:   true,
			Enabled:      true,
			AutoArchive:  true,
			AutoNotify:   false,
			ChannelIDs:   []string{},
			ProbeScope:   ProbeScopeAllAggregate,
			ProbeNodeIDs: []string{},
			SortOrder:    1,
		},
		{
			ID:           "win-morning-peak",
			Name:         "早高峰",
			Slug:         "morning_peak",
			StartMinute:  420,
			EndMinute:    660,
			StartTime:    "07:00",
			EndTime:      "11:00",
			IsBaseline:   false,
			Enabled:      true,
			AutoArchive:  true,
			AutoNotify:   false,
			ChannelIDs:   []string{},
			ProbeScope:   ProbeScopeAllAggregate,
			ProbeNodeIDs: []string{},
			SortOrder:    2,
		},
		{
			ID:           "win-daytime",
			Name:         "日间平峰",
			Slug:         "daytime",
			StartMinute:  660,
			EndMinute:    1140,
			StartTime:    "11:00",
			EndTime:      "19:00",
			IsBaseline:   false,
			Enabled:      true,
			AutoArchive:  true,
			AutoNotify:   false,
			ChannelIDs:   []string{},
			ProbeScope:   ProbeScopeAllAggregate,
			ProbeNodeIDs: []string{},
			SortOrder:    3,
		},
		{
			ID:           "win-evening-peak",
			Name:         "晚高峰",
			Slug:         "evening_peak",
			StartMinute:  1140,
			EndMinute:    1440,
			StartTime:    "19:00",
			EndTime:      "24:00",
			IsBaseline:   false,
			Enabled:      true,
			AutoArchive:  true,
			AutoNotify:   false,
			ChannelIDs:   []string{},
			ProbeScope:   ProbeScopeAllAggregate,
			ProbeNodeIDs: []string{},
			SortOrder:    4,
		},
	}
}

// MetricDelta captures metric shifts compared against a baseline or historical reference period.
type MetricDelta struct {
	Available      bool    `json:"available"`
	ReferenceLabel string  `json:"referenceLabel,omitempty"`
	RefAvgMs       float64 `json:"refAvgMs"`
	RefP95Ms       float64 `json:"refP95Ms"`
	RefJitterMs    float64 `json:"refJitterMs"`
	RefLossPct     float64 `json:"refLossPct"`
	RefUptimePct   float64 `json:"refUptimePct"`
	RefScore       float64 `json:"refScore"`
	AvgMsDelta     float64 `json:"avgMsDelta"`
	AvgMsPct       float64 `json:"avgMsPct"`
	P95MsDelta     float64 `json:"p95MsDelta"`
	P95MsPct       float64 `json:"p95MsPct"`
	JitterMsDelta  float64 `json:"jitterMsDelta"`
	LossPctDelta   float64 `json:"lossPctDelta"`
	UptimePctDelta float64 `json:"uptimePctDelta"`
	ScoreDelta     float64 `json:"scoreDelta"`
	Severity       string  `json:"severity"`
}

// ClassifyPingDelta classifies latency and packet loss shifts into severity tiers.
func ClassifyPingDelta(avgDelta, avgPct, lossDelta float64) string {
	switch {
	case avgPct >= 35 || avgDelta >= 50 || lossDelta >= 2.0:
		return DeltaSeverityDegraded
	case avgPct >= 15 || avgDelta >= 20 || lossDelta >= 0.5:
		return DeltaSeverityElevated
	case avgPct <= -15 || avgDelta <= -20:
		return DeltaSeverityImproved
	default:
		return DeltaSeverityStable
	}
}

// ComputeMetricDelta computes a complete MetricDelta between current and reference metrics.
func ComputeMetricDelta(
	refLabel string,
	curAvg, curP95, curJitter, curLoss, curUptime, curScore float64,
	refAvg, refP95, refJitter, refLoss, refUptime, refScore float64,
	refSamples int,
) MetricDelta {
	if refSamples <= 0 {
		return MetricDelta{
			Available:      false,
			ReferenceLabel: refLabel,
			Severity:       DeltaSeverityStable,
		}
	}

	var avgDelta, avgPct float64
	if curAvg > 0 && refAvg > 0 {
		avgDelta = curAvg - refAvg
		avgPct = (avgDelta / refAvg) * 100.0
	}
	var p95Delta, p95Pct float64
	if curP95 > 0 && refP95 > 0 {
		p95Delta = curP95 - refP95
		p95Pct = (p95Delta / refP95) * 100.0
	}

	jitterDelta := curJitter - refJitter
	lossDelta := curLoss - refLoss
	uptimeDelta := curUptime - refUptime
	scoreDelta := curScore - refScore

	rAvgDelta := round2Model(avgDelta)
	rAvgPct := round2Model(avgPct)
	rLossDelta := round2Model(lossDelta)

	return MetricDelta{
		Available:      true,
		ReferenceLabel: refLabel,
		RefAvgMs:       round2Model(refAvg),
		RefP95Ms:       round2Model(refP95),
		RefJitterMs:    round2Model(refJitter),
		RefLossPct:     round2Model(refLoss),
		RefUptimePct:   round2Model(refUptime),
		RefScore:       round1Model(refScore),
		AvgMsDelta:     rAvgDelta,
		AvgMsPct:       rAvgPct,
		P95MsDelta:     round2Model(p95Delta),
		P95MsPct:       round2Model(p95Pct),
		JitterMsDelta:  round2Model(jitterDelta),
		LossPctDelta:   rLossDelta,
		UptimePctDelta: round2Model(uptimeDelta),
		ScoreDelta:     round1Model(scoreDelta),
		Severity:       ClassifyPingDelta(rAvgDelta, rAvgPct, rLossDelta),
	}
}

// WindowMetricBucket aggregates probe metrics for one configured time window.
type WindowMetricBucket struct {
	WindowID         string      `json:"windowId"`
	WindowName       string      `json:"windowName"`
	StartTime        string      `json:"startTime"`
	EndTime          string      `json:"endTime"`
	IsBaseline       bool        `json:"isBaseline"`
	SampleCount      int         `json:"sampleCount"`
	OkCount          int         `json:"okCount"`
	UptimePct        float64     `json:"uptimePct"`
	LatencyMinMs     float64     `json:"latencyMinMs"`
	LatencyAvgMs     float64     `json:"latencyAvgMs"`
	LatencyP50Ms     float64     `json:"latencyP50Ms"`
	LatencyP95Ms     float64     `json:"latencyP95Ms"`
	LatencyMaxMs     float64     `json:"latencyMaxMs"`
	JitterAvgMs      float64     `json:"jitterAvgMs"`
	LossAvgPct       float64     `json:"lossAvgPct"`
	OutageCount      int         `json:"outageCount"`
	RouteChangeCount int         `json:"routeChangeCount"`
	DetourCount      int         `json:"detourCount"`
	StabilityScore   float64     `json:"stabilityScore"`
	StabilityGrade   string      `json:"stabilityGrade"`
	VsBaseline       MetricDelta `json:"vsBaseline"`
}

// HourlyProfilePoint summarizes metrics for one hour of the day (0..23) in report timezone.
type HourlyProfilePoint struct {
	Hour        int     `json:"hour"`
	Label       string  `json:"label"`
	WindowID    string  `json:"windowId,omitempty"`
	WindowName  string  `json:"windowName,omitempty"`
	SampleCount int     `json:"sampleCount"`
	AvgMs       float64 `json:"avgMs"`
	P95Ms       float64 `json:"p95Ms"`
	MaxMs       float64 `json:"maxMs"`
	JitterMs    float64 `json:"jitterMs"`
	LossPct     float64 `json:"lossPct"`
	UptimePct   float64 `json:"uptimePct"`
}

// DailyWindowTrendPoint tracks daily metrics for one window across consecutive dates.
type DailyWindowTrendPoint struct {
	Date           string  `json:"date"`
	WindowID       string  `json:"windowId"`
	WindowName     string  `json:"windowName"`
	AvgMs          float64 `json:"avgMs"`
	P95Ms          float64 `json:"p95Ms"`
	JitterMs       float64 `json:"jitterMs"`
	LossPct        float64 `json:"lossPct"`
	UptimePct      float64 `json:"uptimePct"`
	StabilityScore float64 `json:"stabilityScore"`
	SampleCount    int     `json:"sampleCount"`
}

// ServerWindowBreakdown compares one server across all configured daily time windows.
type ServerWindowBreakdown struct {
	ServerID         string                  `json:"serverId"`
	ServerName       string                  `json:"serverName"`
	GroupName        string                  `json:"groupName,omitempty"`
	Hidden           bool                    `json:"hidden,omitempty"`
	Host             string                  `json:"host"`
	ResolvedIP       string                  `json:"resolvedIp,omitempty"`
	TCPPort          int                     `json:"tcpPort"`
	EntryCountry     string                  `json:"entryCountry,omitempty"`
	EntryCountryName string                  `json:"entryCountryName,omitempty"`
	EntryCity        string                  `json:"entryCity,omitempty"`
	PrimaryCarrier   string                  `json:"primaryCarrier,omitempty"`
	BaselineWindowID string                  `json:"baselineWindowId,omitempty"`
	BaselineAvgMs    float64                 `json:"baselineAvgMs"`
	WorstWindowID    string                  `json:"worstWindowId,omitempty"`
	WorstWindowName  string                  `json:"worstWindowName,omitempty"`
	WorstDeltaAvgMs  float64                 `json:"worstDeltaAvgMs"`
	WorstDeltaPct    float64                 `json:"worstDeltaPct"`
	WorstSeverity    string                  `json:"worstSeverity"`
	Windows          []WindowMetricBucket    `json:"windows"`
	DailyTrends      []DailyWindowTrendPoint `json:"dailyTrends,omitempty"`
}

// TimeWindowAnalysis bundles real-time multi-window ping comparison, hourly profile, and daily trends.
type TimeWindowAnalysis struct {
	Range            string                  `json:"range"`
	DayType          string                  `json:"dayType"`
	GroupName        string                  `json:"groupName,omitempty"`
	ServerID         string                  `json:"serverId,omitempty"`
	ProbeNodeID      string                  `json:"probeNodeId"`
	ProbeNodeName    string                  `json:"probeNodeName"`
	Timezone         string                  `json:"timezone"`
	BaselineWindowID string                  `json:"baselineWindowId,omitempty"`
	BaselineLabel    string                  `json:"baselineLabel"`
	PrivacyEnforced  bool                    `json:"privacyEnforced"`
	GeneratedAt      string                  `json:"generatedAt"`
	FromUnix         int64                   `json:"fromUnix"`
	ToUnix           int64                   `json:"toUnix"`
	AvailableGroups  []string                `json:"availableGroups"`
	TotalSamples     int                     `json:"totalSamples"`
	ServerCount      int                     `json:"serverCount"`
	Windows          []WindowMetricBucket    `json:"windows"`
	HourlyProfile    []HourlyProfilePoint    `json:"hourlyProfile"`
	DailyTrends      []DailyWindowTrendPoint `json:"dailyTrends"`
	Servers          []ServerWindowBreakdown `json:"servers"`
	Summary          string                  `json:"summary,omitempty"`
	Recommendations  []string                `json:"recommendations,omitempty"`
}

// WindowReportServerStat captures one server's archived window metrics and multi-dimensional deltas.
type WindowReportServerStat struct {
	ServerID         string      `json:"serverId"`
	ServerName       string      `json:"serverName"`
	GroupName        string      `json:"groupName,omitempty"`
	Hidden           bool        `json:"hidden,omitempty"`
	Host             string      `json:"host"`
	ResolvedIP       string      `json:"resolvedIp,omitempty"`
	TCPPort          int         `json:"tcpPort"`
	EntryCountry     string      `json:"entryCountry,omitempty"`
	EntryCountryName string      `json:"entryCountryName,omitempty"`
	EntryCity        string      `json:"entryCity,omitempty"`
	PrimaryCarrier   string      `json:"primaryCarrier,omitempty"`
	SampleCount      int         `json:"sampleCount"`
	OkCount          int         `json:"okCount"`
	UptimePct        float64     `json:"uptimePct"`
	LatencyMinMs     float64     `json:"latencyMinMs"`
	LatencyAvgMs     float64     `json:"latencyAvgMs"`
	LatencyP50Ms     float64     `json:"latencyP50Ms"`
	LatencyP95Ms     float64     `json:"latencyP95Ms"`
	LatencyMaxMs     float64     `json:"latencyMaxMs"`
	JitterAvgMs      float64     `json:"jitterAvgMs"`
	LossAvgPct       float64     `json:"lossAvgPct"`
	OutageCount      int         `json:"outageCount"`
	RouteChangeCount int         `json:"routeChangeCount"`
	DetourCount      int         `json:"detourCount"`
	StabilityScore   float64     `json:"stabilityScore"`
	StabilityGrade   string      `json:"stabilityGrade"`
	VsBaseline       MetricDelta `json:"vsBaseline"`
	VsYesterday      MetricDelta `json:"vsYesterday"`
	Vs7dAvg          MetricDelta `json:"vs7dAvg"`
}

// WindowReport represents an archived per-window ping change report persisted in SQLite.
type WindowReport struct {
	ID                      string                   `json:"id"`
	WindowID                string                   `json:"windowId"`
	WindowName              string                   `json:"windowName"`
	WindowSlug              string                   `json:"windowSlug"`
	StartTime               string                   `json:"startTime"`
	EndTime                 string                   `json:"endTime"`
	Timezone                string                   `json:"timezone"`
	ReportDate              string                   `json:"reportDate"`
	IsWeekend               bool                     `json:"isWeekend"`
	ProbeNodeID             string                   `json:"probeNodeId"`
	ProbeNodeName           string                   `json:"probeNodeName"`
	FromUnix                int64                    `json:"fromUnix"`
	ToUnix                  int64                    `json:"toUnix"`
	TriggerSource           string                   `json:"triggerSource"`
	NotifyStatus            string                   `json:"notifyStatus"`
	NotifyError             string                   `json:"notifyError,omitempty"`
	PrivacyEnforced         bool                     `json:"privacyEnforced"`
	ServerCount             int                      `json:"serverCount"`
	TotalSamples            int                      `json:"totalSamples"`
	OverallUptimePct        float64                  `json:"overallUptimePct"`
	OverallAvgLatencyMs     float64                  `json:"overallAvgLatencyMs"`
	OverallP95LatencyMs     float64                  `json:"overallP95LatencyMs"`
	OverallMaxLatencyMs     float64                  `json:"overallMaxLatencyMs"`
	OverallJitterMs         float64                  `json:"overallJitterMs"`
	OverallAvgLossPct       float64                  `json:"overallAvgLossPct"`
	TotalOutages            int                      `json:"totalOutages"`
	TotalRouteChanges       int                      `json:"totalRouteChanges"`
	StabilityScore          float64                  `json:"stabilityScore"`
	StabilityGrade          string                   `json:"stabilityGrade"`
	VsBaseline              MetricDelta              `json:"vsBaseline"`
	VsYesterday             MetricDelta              `json:"vsYesterday"`
	Vs7dAvg                 MetricDelta              `json:"vs7dAvg"`
	WorstDegradedServerID   string                   `json:"worstDegradedServerId,omitempty"`
	WorstDegradedServerName string                   `json:"worstDegradedServerName,omitempty"`
	WorstDegradedDeltaMs    float64                  `json:"worstDegradedDeltaMs,omitempty"`
	WorstDegradedDeltaPct   float64                  `json:"worstDegradedDeltaPct,omitempty"`
	Summary                 string                   `json:"summary,omitempty"`
	Recommendations         []string                 `json:"recommendations,omitempty"`
	Timeline                []TimelinePoint          `json:"timeline,omitempty"`
	Servers                 []WindowReportServerStat `json:"servers,omitempty"`
	CreatedAt               string                   `json:"createdAt"`
	UpdatedAt               string                   `json:"updatedAt"`
}

func round1Model(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2Model(v float64) float64 {
	return math.Round(v*100) / 100
}

func cleanUniqueStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func buildWindowSlug(name, id string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	slug := strings.Trim(b.String(), "_")
	if slug != "" {
		return slug
	}
	if id != "" {
		return strings.ToLower(strings.ReplaceAll(id, "-", "_"))
	}
	return "window"
}
