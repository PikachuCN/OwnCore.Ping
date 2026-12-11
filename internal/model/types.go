package model

import (
	"math"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Node role constants.
const (
	RoleCenter = "center"
	RoleProbe  = "probe"
	RoleAgent  = "agent"
	RoleBoth   = "both"
)

// Node online status constants.
const (
	NodeStatusOnline  = "online"
	NodeStatusOffline = "offline"
)

// Alert rule type constants.
const (
	AlertRuleOutage      = "outage"
	AlertRuleLatency     = "latency"
	AlertRuleLoss        = "loss"
	AlertRuleRouteDrift  = "route_drift"
	AlertRuleDetour      = "detour"
	AlertRuleNodeOffline = "node_offline"
	AlertRuleCPU         = "cpu"
	AlertRuleMem         = "mem"
	AlertRuleDisk        = "disk"
)

// Alert channel type constants.
const (
	AlertChannelWebhook  = "webhook"
	AlertChannelTelegram = "telegram"
	AlertChannelFeishu   = "feishu"
	AlertChannelDingTalk = "dingtalk"
	AlertChannelWeCom    = "wecom"
	AlertChannelSMTP     = "smtp"
)

// Alert severity constants.
const (
	SeverityCritical = "critical"
	SeverityWarn     = "warn"
	SeverityInfo     = "info"
	SeverityResolved = "resolved"
)

// Stability grade constants.
const (
	GradeExcellent = "excellent"
	GradeGood      = "good"
	GradeFair      = "fair"
	GradePoor      = "poor"
)

// DefaultCenterNodeID is the fixed ID for the built-in Center local vantage point.
const DefaultCenterNodeID = "center"

// Official China website filing query endpoints.
const (
	DefaultICPURL            = "https://beian.miit.gov.cn/"
	DefaultPublicSecurityURL = "https://beian.mps.gov.cn/#/query/webSearch"
)

// GeoInfo describes offline GeoIP/ASN lookup metadata for an IP address.
type GeoInfo struct {
	IP          string  `json:"ip,omitempty"`
	CountryCode string  `json:"countryCode,omitempty"`
	CountryName string  `json:"countryName,omitempty"`
	City        string  `json:"city,omitempty"`
	Latitude    float64 `json:"latitude,omitempty"`
	Longitude   float64 `json:"longitude,omitempty"`
	ASN         uint    `json:"asn,omitempty"`
	Org         string  `json:"org,omitempty"`
	CarrierTag  string  `json:"carrierTag,omitempty"`
	IsPrivate   bool    `json:"isPrivate,omitempty"`
}

// GeoDBStatus describes the load status of local offline GeoIP2, ASN MMDB, and QQWry databases.
type GeoDBStatus struct {
	GeoDir           string `json:"geoDir"`
	CountryLoaded    bool   `json:"countryLoaded"`
	CountryPath      string `json:"countryPath,omitempty"`
	CountrySize      int64  `json:"countrySize"`
	CountryUpdatedAt string `json:"countryUpdatedAt,omitempty"`
	ASNLoaded        bool   `json:"asnLoaded"`
	ASNPath          string `json:"asnPath,omitempty"`
	ASNSize          int64  `json:"asnSize"`
	ASNUpdatedAt     string `json:"asnUpdatedAt,omitempty"`
	QQWryLoaded      bool   `json:"qqwryLoaded"`
	QQWryPath        string `json:"qqwryPath,omitempty"`
	QQWrySize        int64  `json:"qqwrySize"`
	QQWryUpdatedAt   string `json:"qqwryUpdatedAt,omitempty"`
	QQWryVersion     string `json:"qqwryVersion,omitempty"`
	QQWryRecordCount int    `json:"qqwryRecordCount,omitempty"`
	UsingFallback    bool   `json:"usingFallback"`
	Message          string `json:"message,omitempty"`
}

// SystemSettings holds global platform configuration controlled from /admin.
type SystemSettings struct {
	SiteName              string  `json:"siteName"`
	MonitoringEnabled     bool    `json:"monitoringEnabled"`
	CenterProbeEnabled    bool    `json:"centerProbeEnabled"`
	CenterName            string  `json:"centerName"`
	CenterRegionCode      string  `json:"centerRegionCode"`
	CenterRegionName      string  `json:"centerRegionName"`
	CenterLatitude        float64 `json:"centerLatitude"`
	CenterLongitude       float64 `json:"centerLongitude"`
	ProbeIntervalSec      int     `json:"probeIntervalSec"`
	SamplesPerRound       int     `json:"samplesPerRound"`
	TimeoutSec            int     `json:"timeoutSec"`
	RouteCheckEvery       int     `json:"routeCheckEvery"`
	MaxTraceHops          int     `json:"maxTraceHops"`
	Concurrency           int     `json:"concurrency"`
	HostMetricIntervalSec int     `json:"hostMetricIntervalSec"`
	RawRetentionHours     int     `json:"rawRetentionHours"`
	Rollup5mRetentionDays int     `json:"rollup5mRetentionDays"`
	Rollup1hRetentionDays int     `json:"rollup1hRetentionDays"`
	RequireLogin          bool    `json:"requireLogin"`
	GuestPrivacyMode      bool    `json:"guestPrivacyMode"`
	GeoDir                string  `json:"geoDir"`
	WindowReportEnabled   bool    `json:"windowReportEnabled"`
	ReportTimezone        string  `json:"reportTimezone"`
	ICPEnabled            bool    `json:"icpEnabled"`
	ICPNumber             string  `json:"icpNumber"`
	ICPURL                string  `json:"icpUrl"`
	PublicSecurityNumber  string  `json:"publicSecurityNumber"`
}

// DefaultSystemSettings returns balanced production defaults for 7x24 monitoring.
func DefaultSystemSettings() SystemSettings {
	return SystemSettings{
		SiteName:              "OwnCore.Ping",
		MonitoringEnabled:     true,
		CenterProbeEnabled:    true,
		CenterName:            "主控本机探测点",
		CenterRegionCode:      "CN",
		CenterRegionName:      "中国",
		CenterLatitude:        31.23,
		CenterLongitude:       121.47,
		ProbeIntervalSec:      15,
		SamplesPerRound:       3,
		TimeoutSec:            5,
		RouteCheckEvery:       12,
		MaxTraceHops:          30,
		Concurrency:           8,
		HostMetricIntervalSec: 5,
		RawRetentionHours:     48,
		Rollup5mRetentionDays: 14,
		Rollup1hRetentionDays: 90,
		RequireLogin:          false,
		GuestPrivacyMode:      true,
		GeoDir:                "./data/geo",
		WindowReportEnabled:   true,
		ReportTimezone:        "Asia/Shanghai",
		ICPEnabled:            false,
		ICPNumber:             "",
		ICPURL:                DefaultICPURL,
		PublicSecurityNumber:  "",
	}
}

// Normalize clamps out-of-range fields to safe operational bounds.
func (s SystemSettings) Normalize() SystemSettings {
	def := DefaultSystemSettings()
	if strings.TrimSpace(s.SiteName) == "" {
		s.SiteName = def.SiteName
	}
	if strings.TrimSpace(s.CenterName) == "" {
		s.CenterName = def.CenterName
	}
	if strings.TrimSpace(s.CenterRegionCode) == "" {
		s.CenterRegionCode = def.CenterRegionCode
	} else {
		s.CenterRegionCode = strings.ToUpper(strings.TrimSpace(s.CenterRegionCode))
	}
	if strings.TrimSpace(s.CenterRegionName) == "" {
		s.CenterRegionName = def.CenterRegionName
	}
	if s.ProbeIntervalSec < 5 {
		s.ProbeIntervalSec = 5
	}
	if s.ProbeIntervalSec > 3600 {
		s.ProbeIntervalSec = 3600
	}
	if s.SamplesPerRound < 1 {
		s.SamplesPerRound = def.SamplesPerRound
	}
	if s.SamplesPerRound > 10 {
		s.SamplesPerRound = 10
	}
	if s.TimeoutSec < 1 {
		s.TimeoutSec = def.TimeoutSec
	}
	if s.TimeoutSec > 30 {
		s.TimeoutSec = 30
	}
	if s.RouteCheckEvery < 1 {
		s.RouteCheckEvery = def.RouteCheckEvery
	}
	if s.RouteCheckEvery > 1000 {
		s.RouteCheckEvery = 1000
	}
	if s.MaxTraceHops < 5 {
		s.MaxTraceHops = def.MaxTraceHops
	}
	if s.MaxTraceHops > 64 {
		s.MaxTraceHops = 64
	}
	if s.Concurrency < 1 {
		s.Concurrency = def.Concurrency
	}
	if s.Concurrency > 64 {
		s.Concurrency = 64
	}
	if s.HostMetricIntervalSec < 2 {
		s.HostMetricIntervalSec = def.HostMetricIntervalSec
	}
	if s.HostMetricIntervalSec > 300 {
		s.HostMetricIntervalSec = 300
	}
	if s.RawRetentionHours < 1 {
		s.RawRetentionHours = def.RawRetentionHours
	}
	if s.Rollup5mRetentionDays < 1 {
		s.Rollup5mRetentionDays = def.Rollup5mRetentionDays
	}
	if s.Rollup1hRetentionDays < 1 {
		s.Rollup1hRetentionDays = def.Rollup1hRetentionDays
	}
	if strings.TrimSpace(s.GeoDir) == "" {
		s.GeoDir = def.GeoDir
	}
	tz := strings.TrimSpace(s.ReportTimezone)
	if tz == "" || len(tz) > 64 || strings.ContainsAny(tz, " \t\r\n\\") || strings.Contains(tz, "..") || strings.HasPrefix(tz, "/") {
		s.ReportTimezone = def.ReportTimezone
	} else if _, err := time.LoadLocation(tz); err != nil {
		if _, defErr := time.LoadLocation(def.ReportTimezone); defErr == nil {
			s.ReportTimezone = def.ReportTimezone
		} else {
			s.ReportTimezone = tz
		}
	} else {
		s.ReportTimezone = tz
	}
	s.ICPNumber = sanitizeSingleLineText(s.ICPNumber, 128)
	s.ICPURL = normalizeFilingURL(s.ICPURL, DefaultICPURL)
	s.PublicSecurityNumber = sanitizeSingleLineText(s.PublicSecurityNumber, 128)
	return s
}

func sanitizeSingleLineText(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	prevSpace := false
	runeCount := 0
	for _, r := range trimmed {
		if r == '\r' || r == '\n' || r == '\t' || unicode.IsControl(r) {
			if !prevSpace && runeCount > 0 {
				b.WriteByte(' ')
				prevSpace = true
				runeCount++
			}
			continue
		}
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
				runeCount++
			}
		} else {
			b.WriteRune(r)
			prevSpace = false
			runeCount++
		}
		if maxRunes > 0 && runeCount >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func normalizeFilingURL(raw, fallback string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" || len(cleaned) > 256 || strings.ContainsAny(cleaned, "\r\n\t ") {
		return fallback
	}
	u, err := url.Parse(cleaned)
	if err != nil {
		return fallback
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "https" && scheme != "http") || strings.TrimSpace(u.Host) == "" {
		return fallback
	}
	return cleaned
}

// NodeCapabilities captures runtime OS, probe privileges, and offline spool state of a node.
type NodeCapabilities struct {
	ICMPMode       string `json:"icmpMode,omitempty"`  // "win32", "dgram", "raw", "exec", "none"
	TraceMode      string `json:"traceMode,omitempty"` // "win32", "native", "exec", "none"
	CanICMP        bool   `json:"canIcmp"`
	CanTrace       bool   `json:"canTrace"`
	CanHTTP        bool   `json:"canHttp"`
	CanHostMetrics bool   `json:"canHostMetrics"`
	OS             string `json:"os,omitempty"`
	Arch           string `json:"arch,omitempty"`
	SpoolPending   int    `json:"spoolPending,omitempty"`
	SpoolBytes     int64  `json:"spoolBytes,omitempty"`
}

// HostMeta describes static hardware and operating system metadata reported by an Agent.
type HostMeta struct {
	Hostname        string `json:"hostname,omitempty"`
	OS              string `json:"os,omitempty"`
	Platform        string `json:"platform,omitempty"`
	PlatformVersion string `json:"platformVersion,omitempty"`
	KernelVersion   string `json:"kernelVersion,omitempty"`
	Arch            string `json:"arch,omitempty"`
	CPUModel        string `json:"cpuModel,omitempty"`
	CPUCores        int    `json:"cpuCores,omitempty"`
	CPUThreads      int    `json:"cpuThreads,omitempty"`
	MemTotal        uint64 `json:"memTotal,omitempty"`
	SwapTotal       uint64 `json:"swapTotal,omitempty"`
	DiskTotal       uint64 `json:"diskTotal,omitempty"`
}

// MonitorNode represents Center, a remote Probe vantage point, a Target Agent, or a dual-role node.
type MonitorNode struct {
	ID               string           `json:"id"`
	Name             string           `json:"name"`
	Role             string           `json:"role"` // "center", "probe", "agent", "both"
	TokenHash        string           `json:"-"`
	RegionCode       string           `json:"regionCode,omitempty"`
	RegionName       string           `json:"regionName,omitempty"`
	Latitude         float64          `json:"latitude"`
	Longitude        float64          `json:"longitude"`
	PublicIP         string           `json:"publicIp,omitempty"`
	PublicIPGeo      *GeoInfo         `json:"publicIpGeo,omitempty"`
	Status           string           `json:"status"` // "online", "offline"
	Version          string           `json:"version,omitempty"`
	Capabilities     NodeCapabilities `json:"capabilities"`
	HostMeta         *HostMeta        `json:"hostMeta,omitempty"`
	LatestHostMetric *HostMetric      `json:"latestHostMetric,omitempty"`
	LastSeenAt       string           `json:"lastSeenAt,omitempty"`
	LastSeenUnix     int64            `json:"lastSeenUnix,omitempty"`
	CreatedAt        string           `json:"createdAt,omitempty"`
	UpdatedAt        string           `json:"updatedAt,omitempty"`
}

// CanRunProbes reports whether this node participates in network probing.
func (n MonitorNode) CanRunProbes() bool {
	return n.Role == RoleCenter || n.Role == RoleProbe || n.Role == RoleBoth
}

// CanReportHostMetrics reports whether this node reports host telemetry.
func (n MonitorNode) CanReportHostMetrics() bool {
	return n.Role == RoleAgent || n.Role == RoleBoth
}

// ServerTarget represents a monitored remote server/endpoint configured in /admin.
type ServerTarget struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	GroupName    string   `json:"groupName,omitempty"`
	Host         string   `json:"host"`
	TCPPort      int      `json:"tcpPort"`
	HTTPURL      string   `json:"httpUrl,omitempty"`
	EnableTCP    bool     `json:"enableTcp"`
	EnableICMP   bool     `json:"enableIcmp"`
	EnableTrace  bool     `json:"enableTrace"`
	EnableHTTP   bool     `json:"enableHttp"`
	ProbeNodeIDs []string `json:"probeNodeIds"` // empty means all active probe nodes
	BoundAgentID string   `json:"boundAgentId,omitempty"`
	Enabled      bool     `json:"enabled"`
	Hidden       bool     `json:"hidden"`
	SortOrder    int      `json:"sortOrder"`
	Tags         []string `json:"tags"`
	CreatedAt    string   `json:"createdAt,omitempty"`
	UpdatedAt    string   `json:"updatedAt,omitempty"`
}

// ServerBatchPatch defines optional fields to apply across multiple servers in a single batch operation.
// Nil pointer fields are left unchanged on each target server.
type ServerBatchPatch struct {
	GroupName       *string  `json:"groupName,omitempty"`
	TCPPort         *int     `json:"tcpPort,omitempty"`
	EnableTCP       *bool    `json:"enableTcp,omitempty"`
	EnableICMP      *bool    `json:"enableIcmp,omitempty"`
	EnableTrace     *bool    `json:"enableTrace,omitempty"`
	EnableHTTP      *bool    `json:"enableHttp,omitempty"`
	Enabled         *bool    `json:"enabled,omitempty"`
	Hidden          *bool    `json:"hidden,omitempty"`
	SetProbeNodeIDs bool     `json:"setProbeNodeIds,omitempty"`
	ProbeNodeIDs    []string `json:"probeNodeIds,omitempty"`
	TagsMode        string   `json:"tagsMode,omitempty"` // "", "replace", "add", "remove"
	Tags            []string `json:"tags,omitempty"`
}

// HasChanges reports whether the patch specifies at least one modification.
func (p ServerBatchPatch) HasChanges() bool {
	return p.GroupName != nil ||
		p.TCPPort != nil ||
		p.EnableTCP != nil ||
		p.EnableICMP != nil ||
		p.EnableTrace != nil ||
		p.EnableHTTP != nil ||
		p.Enabled != nil ||
		p.Hidden != nil ||
		p.SetProbeNodeIDs ||
		strings.TrimSpace(p.TagsMode) != ""
}

// ProbeSample holds one raw probe round measurement for (server_id, probe_node_id, ts_unix).
type ProbeSample struct {
	ID                int64   `json:"id,omitempty"`
	ServerID          string  `json:"serverId"`
	ProbeNodeID       string  `json:"probeNodeId"`
	TsUnix            int64   `json:"tsUnix"`
	Timestamp         string  `json:"timestamp,omitempty"`
	ResolvedIP        string  `json:"resolvedIp,omitempty"`
	DNSMs             float64 `json:"dnsMs"`
	TCPMinMs          float64 `json:"tcpMinMs"`
	TCPAvgMs          float64 `json:"tcpAvgMs"`
	TCPMaxMs          float64 `json:"tcpMaxMs"`
	TCPJitterMs       float64 `json:"tcpJitterMs"`
	TCPFailPct        float64 `json:"tcpFailPct"`
	ICMPMinMs         float64 `json:"icmpMinMs"`
	ICMPAvgMs         float64 `json:"icmpAvgMs"`
	ICMPMaxMs         float64 `json:"icmpMaxMs"`
	ICMPJitterMs      float64 `json:"icmpJitterMs"`
	ICMPLossPct       float64 `json:"icmpLossPct"`
	HTTPStatus        int     `json:"httpStatus,omitempty"`
	HTTPMs            float64 `json:"httpMs,omitempty"`
	EffectiveMs       float64 `json:"effectiveMs"`
	EffectiveJitterMs float64 `json:"effectiveJitterMs"`
	EffectiveLossPct  float64 `json:"effectiveLossPct"`
	Reachable         bool    `json:"reachable"`
	ErrorMsg          string  `json:"errorMsg,omitempty"`
}

// RouteHop describes one hop along a traceroute path.
type RouteHop struct {
	TTL         int     `json:"ttl"`
	IP          string  `json:"ip,omitempty"`
	Timeout     bool    `json:"timeout"`
	RTTMs       float64 `json:"rttMs"`
	CountryCode string  `json:"countryCode,omitempty"`
	CountryName string  `json:"countryName,omitempty"`
	City        string  `json:"city,omitempty"`
	ASN         uint    `json:"asn,omitempty"`
	Org         string  `json:"org,omitempty"`
	CarrierTag  string  `json:"carrierTag,omitempty"`
	IsPrivate   bool    `json:"isPrivate"`
}

// TracerouteSnapshot stores an enriched traceroute execution from a probe node to a target server.
type TracerouteSnapshot struct {
	ID               int64      `json:"id,omitempty"`
	ServerID         string     `json:"serverId"`
	ProbeNodeID      string     `json:"probeNodeId"`
	TsUnix           int64      `json:"tsUnix"`
	Timestamp        string     `json:"timestamp,omitempty"`
	ResolvedIP       string     `json:"resolvedIp,omitempty"`
	EntryCountry     string     `json:"entryCountry,omitempty"`
	EntryCountryName string     `json:"entryCountryName,omitempty"`
	EntryCity        string     `json:"entryCity,omitempty"`
	EntryASN         uint       `json:"entryAsn,omitempty"`
	EntryOrg         string     `json:"entryOrg,omitempty"`
	HopCount         int        `json:"hopCount"`
	Hops             []RouteHop `json:"hops,omitempty"`
	CountryPath      []string   `json:"countryPath,omitempty"`
	CarrierTags      []string   `json:"carrierTags,omitempty"`
	PrimaryCarrier   string     `json:"primaryCarrier,omitempty"`
	IsDetour         bool       `json:"isDetour"`
	DetourReason     string     `json:"detourReason,omitempty"`
	PathSignature    string     `json:"pathSignature,omitempty"`
}

// HostMetric holds a single host telemetry snapshot reported by a target Agent.
type HostMetric struct {
	ID         int64   `json:"id,omitempty"`
	NodeID     string  `json:"nodeId"`
	TsUnix     int64   `json:"tsUnix"`
	Timestamp  string  `json:"timestamp,omitempty"`
	CPUPct     float64 `json:"cpuPct"`
	Load1      float64 `json:"load1"`
	Load5      float64 `json:"load5"`
	Load15     float64 `json:"load15"`
	MemUsed    uint64  `json:"memUsed"`
	MemTotal   uint64  `json:"memTotal"`
	SwapUsed   uint64  `json:"swapUsed"`
	SwapTotal  uint64  `json:"swapTotal"`
	DiskUsed   uint64  `json:"diskUsed"`
	DiskTotal  uint64  `json:"diskTotal"`
	NetRxBps   uint64  `json:"netRxBps"`
	NetTxBps   uint64  `json:"netTxBps"`
	NetRxTotal uint64  `json:"netRxTotal"`
	NetTxTotal uint64  `json:"netTxTotal"`
	TCPConns   int     `json:"tcpConns"`
	UptimeSec  uint64  `json:"uptimeSec"`
}

// TimelinePoint represents one time bucket in monitoring and stability charts.
type TimelinePoint struct {
	TsUnix      int64   `json:"tsUnix"`
	Timestamp   string  `json:"timestamp"`
	AvgMs       float64 `json:"avgMs"`
	P95Ms       float64 `json:"p95Ms,omitempty"`
	MaxMs       float64 `json:"maxMs"`
	JitterMs    float64 `json:"jitterMs"`
	LossPct     float64 `json:"lossPct"`
	UptimePct   float64 `json:"uptimePct"`
	OnlineCount int     `json:"onlineCount,omitempty"`
	TotalCount  int     `json:"totalCount,omitempty"`
	Reachable   bool    `json:"reachable"`
	SampleCount int     `json:"sampleCount"`
}

// ProbeMetricSummary summarizes the latest sample and traceroute from one vantage point to a target.
type ProbeMetricSummary struct {
	ProbeNodeID     string              `json:"probeNodeId"`
	ProbeName       string              `json:"probeName"`
	ProbeRegionCode string              `json:"probeRegionCode,omitempty"`
	ProbeRegionName string              `json:"probeRegionName,omitempty"`
	ProbeStatus     string              `json:"probeStatus"`
	OriginLatitude  float64             `json:"originLatitude"`
	OriginLongitude float64             `json:"originLongitude"`
	LatestSample    *ProbeSample        `json:"latestSample,omitempty"`
	LatestTrace     *TracerouteSnapshot `json:"latestTrace,omitempty"`
	StabilityScore  float64             `json:"stabilityScore"`
	StabilityGrade  string              `json:"stabilityGrade"`
}

// AggregatedServerView is the unified frontend card/table row for one server across all or one probe node.
type AggregatedServerView struct {
	Server            ServerTarget         `json:"server"`
	ProbeNodeID       string               `json:"probeNodeId"` // "all" or specific probe node ID
	ResolvedIP        string               `json:"resolvedIp,omitempty"`
	EntryCountry      string               `json:"entryCountry,omitempty"`
	EntryCountryName  string               `json:"entryCountryName,omitempty"`
	EntryCity         string               `json:"entryCity,omitempty"`
	EntryASN          uint                 `json:"entryAsn,omitempty"`
	EntryOrg          string               `json:"entryOrg,omitempty"`
	PrimaryCarrier    string               `json:"primaryCarrier,omitempty"`
	CarrierTags       []string             `json:"carrierTags,omitempty"`
	CountryPath       []string             `json:"countryPath,omitempty"`
	HopCount          int                  `json:"hopCount"`
	IsDetour          bool                 `json:"isDetour"`
	DetourReason      string               `json:"detourReason,omitempty"`
	Reachable         bool                 `json:"reachable"`
	OnlineProbes      int                  `json:"onlineProbes"`
	TotalProbes       int                  `json:"totalProbes"`
	DNSLatencyMs      float64              `json:"dnsLatencyMs"`
	TCPMinMs          float64              `json:"tcpMinMs"`
	TCPAvgMs          float64              `json:"tcpAvgMs"`
	TCPMaxMs          float64              `json:"tcpMaxMs"`
	TCPJitterMs       float64              `json:"tcpJitterMs"`
	TCPFailPct        float64              `json:"tcpFailPct"`
	ICMPMinMs         float64              `json:"icmpMinMs"`
	ICMPAvgMs         float64              `json:"icmpAvgMs"`
	ICMPMaxMs         float64              `json:"icmpMaxMs"`
	ICMPJitterMs      float64              `json:"icmpJitterMs"`
	ICMPLossPct       float64              `json:"icmpLossPct"`
	HTTPStatus        int                  `json:"httpStatus,omitempty"`
	HTTPMs            float64              `json:"httpMs,omitempty"`
	EffectiveMs       float64              `json:"effectiveMs"`
	EffectiveJitterMs float64              `json:"effectiveJitterMs"`
	EffectiveLossPct  float64              `json:"effectiveLossPct"`
	UptimePct24h      float64              `json:"uptimePct24h"`
	StabilityScore    float64              `json:"stabilityScore"`
	StabilityGrade    string               `json:"stabilityGrade"`
	Rank              int                  `json:"rank"`
	BestProbeNodeID      string               `json:"bestProbeNodeId,omitempty"`
	BestProbeName        string               `json:"bestProbeName,omitempty"`
	BestOriginCountry    string               `json:"bestOriginCountry,omitempty"`
	BestOriginRegionName string               `json:"bestOriginRegionName,omitempty"`
	BestOriginLat        float64              `json:"bestOriginLat,omitempty"`
	BestOriginLng        float64              `json:"bestOriginLng,omitempty"`
	LatestTestedAt    string               `json:"latestTestedAt,omitempty"`
	LatestTestedUnix  int64                `json:"latestTestedUnix,omitempty"`
	LatestError       string               `json:"latestError,omitempty"`
	Sparkline         []float64            `json:"sparkline,omitempty"`
	BoundAgent        *MonitorNode         `json:"boundAgent,omitempty"`
	PerProbe          []ProbeMetricSummary `json:"perProbe,omitempty"`
}

// ServerDetailView bundles complete multi-probe detail, traceroutes, history, and bound agent telemetry.
type ServerDetailView struct {
	Summary         AggregatedServerView `json:"summary"`
	Range           string               `json:"range"`
	PrivacyEnforced bool                 `json:"privacyEnforced"`
	PerProbe        []ProbeMetricSummary `json:"perProbe"`
	Timeline        []TimelinePoint      `json:"timeline"`
	BoundAgent      *MonitorNode         `json:"boundAgent,omitempty"`
	AgentHistory    []HostMetric         `json:"agentHistory,omitempty"`
	RecentAlerts    []AlertEvent         `json:"recentAlerts,omitempty"`
}

// ServerStabilityStat summarizes historical stability metrics for one server over a report window.
type ServerStabilityStat struct {
	ServerID           string          `json:"serverId"`
	ServerName         string          `json:"serverName"`
	GroupName          string          `json:"groupName,omitempty"`
	Hidden             bool            `json:"hidden,omitempty"`
	Host               string          `json:"host"`
	ResolvedIP         string          `json:"resolvedIp,omitempty"`
	TCPPort            int             `json:"tcpPort"`
	EntryCountry       string          `json:"entryCountry,omitempty"`
	EntryCountryName   string          `json:"entryCountryName,omitempty"`
	EntryCity          string          `json:"entryCity,omitempty"`
	EntryASN           uint            `json:"entryAsn,omitempty"`
	EntryOrg           string          `json:"entryOrg,omitempty"`
	PrimaryCarrier     string          `json:"primaryCarrier,omitempty"`
	SampleCount        int             `json:"sampleCount"`
	OkCount            int             `json:"okCount"`
	FailCount          int             `json:"failCount"`
	UptimePct          float64         `json:"uptimePct"`
	LatencyMinMs       float64         `json:"latencyMinMs"`
	LatencyAvgMs       float64         `json:"latencyAvgMs"`
	LatencyP50Ms       float64         `json:"latencyP50Ms"`
	LatencyP95Ms       float64         `json:"latencyP95Ms"`
	LatencyP99Ms       float64         `json:"latencyP99Ms"`
	LatencyMaxMs       float64         `json:"latencyMaxMs"`
	JitterAvgMs        float64         `json:"jitterAvgMs"`
	LossAvgPct         float64         `json:"lossAvgPct"`
	LossMaxPct         float64         `json:"lossMaxPct"`
	OutageCount        int             `json:"outageCount"`
	RouteCheckCount    int             `json:"routeCheckCount"`
	RouteChangeCount   int             `json:"routeChangeCount"`
	DetourCount        int             `json:"detourCount"`
	LatestPath         []string        `json:"latestPath,omitempty"`
	LatestDetour       bool            `json:"latestDetour"`
	LatestDetourReason string          `json:"latestDetourReason,omitempty"`
	LatestReachable    bool            `json:"latestReachable"`
	LatestLatencyMs    float64         `json:"latestLatencyMs"`
	LatestTestedAt     string          `json:"latestTestedAt,omitempty"`
	StabilityScore     float64         `json:"stabilityScore"`
	StabilityGrade     string          `json:"stabilityGrade"`
	Timeline           []TimelinePoint `json:"timeline,omitempty"`
}

// StabilitySummary aggregates long-term monitoring quality across all servers for report views and exports.
type StabilitySummary struct {
	Range               string                `json:"range"`
	ProbeNodeID         string                `json:"probeNodeId"`
	ProbeNodeName       string                `json:"probeNodeName"`
	PrivacyEnforced     bool                  `json:"privacyEnforced"`
	GeneratedAt         string                `json:"generatedAt"`
	FromUnix            int64                 `json:"fromUnix"`
	ToUnix              int64                 `json:"toUnix"`
	ServerCount         int                   `json:"serverCount"`
	OnlineServerCount   int                   `json:"onlineServerCount"`
	TotalSamples        int                   `json:"totalSamples"`
	OverallUptimePct    float64               `json:"overallUptimePct"`
	OverallAvgLatencyMs float64               `json:"overallAvgLatencyMs"`
	OverallP95LatencyMs float64               `json:"overallP95LatencyMs"`
	OverallAvgLossPct   float64               `json:"overallAvgLossPct"`
	OverallJitterMs     float64               `json:"overallJitterMs"`
	StabilityScore      float64               `json:"stabilityScore"`
	StabilityGrade      string                `json:"stabilityGrade"`
	GradeDistribution   map[string]int        `json:"gradeDistribution"`
	TotalOutages        int                   `json:"totalOutages"`
	TotalRouteChanges   int                   `json:"totalRouteChanges"`
	TotalAlerts         int                   `json:"totalAlerts"`
	BestServerID        string                `json:"bestServerId,omitempty"`
	BestServerName      string                `json:"bestServerName,omitempty"`
	BestServerScore     float64               `json:"bestServerScore,omitempty"`
	WorstServerID       string                `json:"worstServerId,omitempty"`
	WorstServerName     string                `json:"worstServerName,omitempty"`
	WorstServerScore    float64               `json:"worstServerScore,omitempty"`
	Summary             string                `json:"summary,omitempty"`
	Recommendations     []string              `json:"recommendations,omitempty"`
	Timeline            []TimelinePoint       `json:"timeline,omitempty"`
	Servers             []ServerStabilityStat `json:"servers"`
	RecentEvents        []AlertEvent          `json:"recentEvents,omitempty"`
}

// AlertScope optionally restricts an AlertRule to specific servers, probes, agents, or groups.
type AlertScope struct {
	ServerIDs    []string `json:"serverIds,omitempty"`
	ProbeNodeIDs []string `json:"probeNodeIds,omitempty"`
	AgentNodeIDs []string `json:"agentNodeIds,omitempty"`
	Groups       []string `json:"groups,omitempty"`
}

// AlertRule defines a stateful alert trigger with consecutive-hit debounce and cooldown.
type AlertRule struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	RuleType       string     `json:"ruleType"` // outage|latency|loss|route_drift|detour|node_offline|cpu|mem|disk
	Scope          AlertScope `json:"scope"`
	Threshold      float64    `json:"threshold"`
	Consecutive    int        `json:"consecutive"`
	CooldownSec    int        `json:"cooldownSec"`
	ChannelIDs     []string   `json:"channelIds"`
	NotifyRecovery bool       `json:"notifyRecovery"`
	Enabled        bool       `json:"enabled"`
	CreatedAt      string     `json:"createdAt,omitempty"`
	UpdatedAt      string     `json:"updatedAt,omitempty"`
}

// AlertChannel configures one outbound notification target (Webhook, Telegram, Feishu, DingTalk, WeCom, SMTP).
type AlertChannel struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	ChannelType string         `json:"channelType"` // webhook|telegram|feishu|dingtalk|wecom|smtp
	Config      map[string]any `json:"config"`
	Enabled     bool           `json:"enabled"`
	CreatedAt   string         `json:"createdAt,omitempty"`
	UpdatedAt   string         `json:"updatedAt,omitempty"`
}

// AlertEvent records an emitted alert or recovery notification for auditing and live feeds.
type AlertEvent struct {
	ID            int64   `json:"id,omitempty"`
	RuleID        string  `json:"ruleId,omitempty"`
	RuleName      string  `json:"ruleName,omitempty"`
	TargetID      string  `json:"targetId,omitempty"`
	TargetName    string  `json:"targetName,omitempty"`
	ProbeNodeID   string  `json:"probeNodeId,omitempty"`
	ProbeNodeName string  `json:"probeNodeName,omitempty"`
	EventType     string  `json:"eventType"`
	Severity      string  `json:"severity"` // critical|warn|info|resolved
	Title         string  `json:"title"`
	Detail        string  `json:"detail,omitempty"`
	MetricValue   float64 `json:"metricValue,omitempty"`
	TsUnix        int64   `json:"tsUnix"`
	Timestamp     string  `json:"timestamp,omitempty"`
}

// AdminUser represents an authenticated administrator record stored in SQLite.
type AdminUser struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	CreatedAt    string `json:"createdAt,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

// DBStats exposes storage footprint, WAL/freelist health, and row counts to the Admin Control page.
type DBStats struct {
	FilePath           string `json:"filePath"`
	FileSizeBytes      int64  `json:"fileSizeBytes"`
	MainSizeBytes      int64  `json:"mainSizeBytes"`
	WALSizeBytes       int64  `json:"walSizeBytes"`
	PageSize           int64  `json:"pageSize"`
	PageCount          int64  `json:"pageCount"`
	FreelistCount      int64  `json:"freelistCount"`
	ReclaimableBytes   int64  `json:"reclaimableBytes"`
	JournalMode        string `json:"journalMode,omitempty"`
	RawSampleCount     int64  `json:"rawSampleCount"`
	Rollup5mCount      int64  `json:"rollup5mCount"`
	Rollup1hCount      int64  `json:"rollup1hCount"`
	TraceSnapshotCount int64  `json:"traceSnapshotCount"`
	HostMetricCount    int64  `json:"hostMetricCount"`
	AlertEventCount    int64  `json:"alertEventCount"`
	WindowReportCount  int64  `json:"windowReportCount"`
}

// DBCompactResult reports the outcome of a manual database checkpoint and compaction operation.
type DBCompactResult struct {
	Mode                 string  `json:"mode"`
	DurationMs           int64   `json:"durationMs"`
	BeforeSizeBytes      int64   `json:"beforeSizeBytes"`
	AfterSizeBytes       int64   `json:"afterSizeBytes"`
	BeforeWALBytes       int64   `json:"beforeWalBytes"`
	AfterWALBytes        int64   `json:"afterWalBytes"`
	ReclaimedPages       int64   `json:"reclaimedPages"`
	CheckpointLogFrames  int64   `json:"checkpointLogFrames"`
	CheckpointDoneFrames int64   `json:"checkpointDoneFrames"`
	DBStats              DBStats `json:"dbStats"`
}

// GradeForScore maps a 0..100 stability score to its grade label.
func GradeForScore(score float64) string {
	switch {
	case score >= 90:
		return GradeExcellent
	case score >= 75:
		return GradeGood
	case score >= 55:
		return GradeFair
	default:
		return GradePoor
	}
}

// ScoreStability computes a unified 0..100 stability score and grade from uptime, latency, jitter, loss, and route anomalies.
func ScoreStability(uptimePct, avgMs, jitterMs, lossPct float64, routeChanges, detourCount int) (float64, string) {
	if uptimePct < 0 {
		uptimePct = 0
	}
	if uptimePct > 100 {
		uptimePct = 100
	}
	if lossPct < 0 {
		lossPct = 0
	}
	if lossPct > 100 {
		lossPct = 100
	}

	// Base starts from uptime (0..55) + packet delivery (0..20) + latency quality (0..15) + jitter stability (0..10)
	uptimePart := (uptimePct / 100.0) * 55.0
	lossPart := math.Max(0, 1.0-(lossPct/25.0)) * 20.0

	var latencyPart float64
	switch {
	case avgMs <= 0:
		latencyPart = 0
	case avgMs <= 50:
		latencyPart = 15
	case avgMs <= 150:
		latencyPart = 15 - ((avgMs-50)/100.0)*4.0
	case avgMs <= 300:
		latencyPart = 11 - ((avgMs-150)/150.0)*6.0
	case avgMs <= 600:
		latencyPart = 5 - ((avgMs-300)/300.0)*5.0
	default:
		latencyPart = 0
	}

	var jitterPart float64
	switch {
	case jitterMs <= 5:
		jitterPart = 10
	case jitterMs <= 30:
		jitterPart = 10 - ((jitterMs-5)/25.0)*5.0
	case jitterMs <= 100:
		jitterPart = 5 - ((jitterMs-30)/70.0)*5.0
	default:
		jitterPart = 0
	}

	penalty := math.Min(10.0, float64(routeChanges)*2.0) + math.Min(8.0, float64(detourCount)*3.0)
	score := uptimePart + lossPart + latencyPart + jitterPart - penalty
	if uptimePct == 0 {
		score = 0
	}
	score = math.Round(math.Max(0, math.Min(100, score))*10) / 10
	return score, GradeForScore(score)
}
