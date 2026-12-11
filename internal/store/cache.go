package store

import (
	"sort"
	"sync"
	"time"

	"owncore.ping/internal/model"
)

const (
	sparklineMaxPoints  = 24
	sparklineWindowSecs = 6 * 3600
)

type sparkPoint struct {
	tsUnix int64
	val    float64
}

type rollup24hEntry struct {
	bucketFloor5m int64
	totals        map[string]uptimeCounts
}

type uptimeCounts struct {
	total int
	ok    int
}

type traceSigSummary struct {
	tsUnix        int64
	resolvedIP    string
	pathSignature string
	isDetour      bool
	hopCount      int
}

// storeCache holds tightly-bounded in-memory read-mostly caches and hot ring buffers
// to avoid repeated SQLite full-table / full-index scans on high-frequency dashboard and alert paths.
// All fields are guarded by mu and invalidated immediately on relevant writes or restores.
type storeCache struct {
	mu sync.RWMutex

	hasSettings bool
	settings    model.SystemSettings

	hasServers     bool
	servers        []model.ServerTarget
	validServerIDs map[string]struct{}

	hasAlertRules bool
	alertRules    []model.AlertRule

	hasAlertChannels bool
	alertChannels    []model.AlertChannel

	// Cached 5m-rollup 24h uptime totals keyed by probeNodeID ("all" or specific probe ID).
	// Combined on read with the tiny unrolled probe_samples tail (id > last_rolled_sample_id)
	// for 100% real-time accuracy without scanning 24h of raw samples.
	rollup24h map[string]rollup24hEntry

	// Bounded per-(server, probe) ring buffer of up to 24 recent latency points for dashboard sparklines.
	sparklinesLoaded bool
	sparklines       map[samplePairKey][]sparkPoint

	// Cached latest traceroute signature per (server, probe) for unchanged-path hops_json slimming.
	latestTraceSigs map[samplePairKey]traceSigSummary
}

func newStoreCache() *storeCache {
	return &storeCache{
		rollup24h:       make(map[string]rollup24hEntry),
		sparklines:      make(map[samplePairKey][]sparkPoint),
		latestTraceSigs: make(map[samplePairKey]traceSigSummary),
	}
}

func (c *storeCache) invalidateAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	c.hasSettings = false
	c.hasServers = false
	c.servers = nil
	c.validServerIDs = nil
	c.hasAlertRules = false
	c.alertRules = nil
	c.hasAlertChannels = false
	c.alertChannels = nil
	c.rollup24h = make(map[string]rollup24hEntry)
	c.sparklinesLoaded = false
	c.sparklines = make(map[samplePairKey][]sparkPoint)
	c.latestTraceSigs = make(map[samplePairKey]traceSigSummary)
}

func (c *storeCache) getSettings() (model.SystemSettings, bool) {
	if c == nil {
		return model.SystemSettings{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasSettings {
		return model.SystemSettings{}, false
	}
	return c.settings, true
}

func (c *storeCache) setSettings(s model.SystemSettings) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.settings = s
	c.hasSettings = true
	c.mu.Unlock()
}

func (c *storeCache) invalidateSettings() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.hasSettings = false
	c.mu.Unlock()
}

func cloneServerTarget(s model.ServerTarget) model.ServerTarget {
	cp := s
	if s.ProbeNodeIDs != nil {
		cp.ProbeNodeIDs = append([]string(nil), s.ProbeNodeIDs...)
	} else {
		cp.ProbeNodeIDs = []string{}
	}
	if s.Tags != nil {
		cp.Tags = append([]string(nil), s.Tags...)
	} else {
		cp.Tags = []string{}
	}
	return cp
}

func (c *storeCache) getServers(onlyEnabled bool) ([]model.ServerTarget, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasServers {
		return nil, false
	}
	out := make([]model.ServerTarget, 0, len(c.servers))
	for _, srv := range c.servers {
		if onlyEnabled && !srv.Enabled {
			continue
		}
		out = append(out, cloneServerTarget(srv))
	}
	return out, true
}

func (c *storeCache) getValidServerIDs() (map[string]struct{}, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasServers || c.validServerIDs == nil {
		return nil, false
	}
	// validServerIDs map is treated as immutable once published.
	return c.validServerIDs, true
}

func (c *storeCache) setServers(all []model.ServerTarget) {
	if c == nil {
		return
	}
	cloned := make([]model.ServerTarget, len(all))
	valid := make(map[string]struct{}, len(all))
	for i, srv := range all {
		cloned[i] = cloneServerTarget(srv)
		valid[srv.ID] = struct{}{}
	}
	c.mu.Lock()
	c.servers = cloned
	c.validServerIDs = valid
	c.hasServers = true
	c.mu.Unlock()
}

func (c *storeCache) invalidateServers() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.hasServers = false
	c.servers = nil
	c.validServerIDs = nil
	c.mu.Unlock()
}

func cloneAlertRule(r model.AlertRule) model.AlertRule {
	cp := r
	if r.Scope.ServerIDs != nil {
		cp.Scope.ServerIDs = append([]string(nil), r.Scope.ServerIDs...)
	}
	if r.Scope.ProbeNodeIDs != nil {
		cp.Scope.ProbeNodeIDs = append([]string(nil), r.Scope.ProbeNodeIDs...)
	}
	if r.Scope.AgentNodeIDs != nil {
		cp.Scope.AgentNodeIDs = append([]string(nil), r.Scope.AgentNodeIDs...)
	}
	if r.Scope.Groups != nil {
		cp.Scope.Groups = append([]string(nil), r.Scope.Groups...)
	}
	if r.ChannelIDs != nil {
		cp.ChannelIDs = append([]string(nil), r.ChannelIDs...)
	} else {
		cp.ChannelIDs = []string{}
	}
	return cp
}

func cloneAlertChannel(ch model.AlertChannel) model.AlertChannel {
	cp := ch
	if ch.Config != nil {
		cfg := make(map[string]any, len(ch.Config))
		for k, v := range ch.Config {
			cfg[k] = v
		}
		cp.Config = cfg
	} else {
		cp.Config = map[string]any{}
	}
	return cp
}

func (c *storeCache) getAlertRules(onlyEnabled bool) ([]model.AlertRule, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasAlertRules {
		return nil, false
	}
	out := make([]model.AlertRule, 0, len(c.alertRules))
	for _, r := range c.alertRules {
		if onlyEnabled && !r.Enabled {
			continue
		}
		out = append(out, cloneAlertRule(r))
	}
	return out, true
}

func (c *storeCache) setAlertRules(all []model.AlertRule) {
	if c == nil {
		return
	}
	cloned := make([]model.AlertRule, len(all))
	for i, r := range all {
		cloned[i] = cloneAlertRule(r)
	}
	c.mu.Lock()
	c.alertRules = cloned
	c.hasAlertRules = true
	c.mu.Unlock()
}

func (c *storeCache) invalidateAlertRules() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.hasAlertRules = false
	c.alertRules = nil
	c.mu.Unlock()
}

func (c *storeCache) getAlertChannels(onlyEnabled bool) ([]model.AlertChannel, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasAlertChannels {
		return nil, false
	}
	out := make([]model.AlertChannel, 0, len(c.alertChannels))
	for _, ch := range c.alertChannels {
		if onlyEnabled && !ch.Enabled {
			continue
		}
		out = append(out, cloneAlertChannel(ch))
	}
	return out, true
}

func (c *storeCache) setAlertChannels(all []model.AlertChannel) {
	if c == nil {
		return
	}
	cloned := make([]model.AlertChannel, len(all))
	for i, ch := range all {
		cloned[i] = cloneAlertChannel(ch)
	}
	c.mu.Lock()
	c.alertChannels = cloned
	c.hasAlertChannels = true
	c.mu.Unlock()
}

func (c *storeCache) invalidateAlertChannels() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.hasAlertChannels = false
	c.alertChannels = nil
	c.mu.Unlock()
}

func (c *storeCache) getRollup24h(probeNodeID string, bucketFloor5m int64) (map[string]uptimeCounts, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.rollup24h[probeNodeID]
	if !ok || entry.bucketFloor5m != bucketFloor5m {
		return nil, false
	}
	return entry.totals, true
}

func (c *storeCache) setRollup24h(probeNodeID string, bucketFloor5m int64, totals map[string]uptimeCounts) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.rollup24h[probeNodeID] = rollup24hEntry{
		bucketFloor5m: bucketFloor5m,
		totals:        totals,
	}
	c.mu.Unlock()
}

func (c *storeCache) invalidateRollup24h() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.rollup24h = make(map[string]rollup24hEntry)
	c.mu.Unlock()
}

func (c *storeCache) isSparklinesLoaded() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	loaded := c.sparklinesLoaded
	c.mu.RUnlock()
	return loaded
}

func (c *storeCache) setSparklinesBulk(data map[samplePairKey][]sparkPoint) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.sparklines = data
	c.sparklinesLoaded = true
	c.mu.Unlock()
}

func (c *storeCache) appendSparklinePoints(points map[samplePairKey][]sparkPoint) {
	if c == nil || len(points) == 0 {
		return
	}
	cutoff := time.Now().UTC().Unix() - sparklineWindowSecs
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.sparklinesLoaded {
		return
	}
	for pk, incoming := range points {
		cur := c.sparklines[pk]
		// Drop points older than the 6h window first.
		keepIdx := 0
		for keepIdx < len(cur) && cur[keepIdx].tsUnix < cutoff {
			keepIdx++
		}
		if keepIdx > 0 {
			cur = append([]sparkPoint(nil), cur[keepIdx:]...)
		}
		needSort := false
		for _, pt := range incoming {
			if pt.tsUnix < cutoff {
				continue
			}
			if len(cur) > 0 && pt.tsUnix < cur[len(cur)-1].tsUnix {
				needSort = true
			}
			cur = append(cur, pt)
		}
		if needSort {
			sort.SliceStable(cur, func(i, j int) bool { return cur[i].tsUnix < cur[j].tsUnix })
		}
		if len(cur) > sparklineMaxPoints {
			cur = append([]sparkPoint(nil), cur[len(cur)-sparklineMaxPoints:]...)
		}
		c.sparklines[pk] = cur
	}
}

func (c *storeCache) readSparklines(probeNodeID string, serverFilter string, maxPerServer int) map[string][]float64 {
	if c == nil {
		return nil
	}
	if maxPerServer <= 0 {
		maxPerServer = sparklineMaxPoints
	}
	cutoff := time.Now().UTC().Unix() - sparklineWindowSecs

	c.mu.RLock()
	defer c.mu.RUnlock()

	if probeNodeID != "" && probeNodeID != "all" {
		out := make(map[string][]float64)
		for pk, pts := range c.sparklines {
			if pk.probeNodeID != probeNodeID {
				continue
			}
			if serverFilter != "" && pk.serverID != serverFilter {
				continue
			}
			vals := extractRecentSparkValues(pts, cutoff, maxPerServer)
			if len(vals) > 0 {
				out[pk.serverID] = vals
			}
		}
		return out
	}

	merged := make(map[string][]sparkPoint)
	for pk, pts := range c.sparklines {
		if serverFilter != "" && pk.serverID != serverFilter {
			continue
		}
		for _, pt := range pts {
			if pt.tsUnix >= cutoff {
				merged[pk.serverID] = append(merged[pk.serverID], pt)
			}
		}
	}
	out := make(map[string][]float64, len(merged))
	for srvID, pts := range merged {
		if len(pts) > 1 {
			sort.SliceStable(pts, func(i, j int) bool { return pts[i].tsUnix < pts[j].tsUnix })
		}
		if len(pts) > maxPerServer {
			pts = pts[len(pts)-maxPerServer:]
		}
		vals := make([]float64, len(pts))
		for i, pt := range pts {
			vals[i] = pt.val
		}
		out[srvID] = vals
	}
	return out
}

func extractRecentSparkValues(pts []sparkPoint, cutoff int64, maxPoints int) []float64 {
	start := 0
	for start < len(pts) && pts[start].tsUnix < cutoff {
		start++
	}
	active := pts[start:]
	if len(active) == 0 {
		return nil
	}
	if len(active) > maxPoints {
		active = active[len(active)-maxPoints:]
	}
	vals := make([]float64, len(active))
	for i, pt := range active {
		vals[i] = pt.val
	}
	return vals
}

func (c *storeCache) invalidateSparklines() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.sparklinesLoaded = false
	c.sparklines = make(map[samplePairKey][]sparkPoint)
	c.mu.Unlock()
}

func (c *storeCache) dropServer(serverID string) {
	c.dropServers([]string{serverID})
}

func (c *storeCache) dropServers(serverIDs []string) {
	if c == nil || len(serverIDs) == 0 {
		return
	}
	dropSet := make(map[string]struct{}, len(serverIDs))
	for _, id := range serverIDs {
		if id != "" {
			dropSet[id] = struct{}{}
		}
	}
	if len(dropSet) == 0 {
		return
	}
	c.mu.Lock()
	c.hasServers = false
	c.servers = nil
	c.validServerIDs = nil
	c.rollup24h = make(map[string]rollup24hEntry)
	for pk := range c.sparklines {
		if _, ok := dropSet[pk.serverID]; ok {
			delete(c.sparklines, pk)
		}
	}
	for pk := range c.latestTraceSigs {
		if _, ok := dropSet[pk.serverID]; ok {
			delete(c.latestTraceSigs, pk)
		}
	}
	c.mu.Unlock()
}

func (c *storeCache) dropNode(nodeID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	// Deleting a node may NULL servers.bound_agent_id via ON DELETE SET NULL.
	c.hasServers = false
	c.servers = nil
	c.validServerIDs = nil
	c.rollup24h = make(map[string]rollup24hEntry)
	for pk := range c.sparklines {
		if pk.probeNodeID == nodeID {
			delete(c.sparklines, pk)
		}
	}
	for pk := range c.latestTraceSigs {
		if pk.probeNodeID == nodeID {
			delete(c.latestTraceSigs, pk)
		}
	}
	c.mu.Unlock()
}

func (c *storeCache) getLatestTraceSig(pk samplePairKey) (traceSigSummary, bool) {
	if c == nil {
		return traceSigSummary{}, false
	}
	c.mu.RLock()
	sig, ok := c.latestTraceSigs[pk]
	c.mu.RUnlock()
	return sig, ok
}

func (c *storeCache) setLatestTraceSig(pk samplePairKey, sig traceSigSummary) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if prev, ok := c.latestTraceSigs[pk]; !ok || sig.tsUnix >= prev.tsUnix {
		c.latestTraceSigs[pk] = sig
	}
	c.mu.Unlock()
}

func (c *storeCache) invalidateLatestTraceSigs() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.latestTraceSigs = make(map[samplePairKey]traceSigSummary)
	c.mu.Unlock()
}
