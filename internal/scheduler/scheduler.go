package scheduler

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
	"owncore.ping/internal/store"
)

// ProbeOptions controls one local probing round executed by Center.
type ProbeOptions struct {
	SamplesPerRound int
	Timeout         time.Duration
	MaxTraceHops    int
	RunTrace        bool
}

// LocalProber abstracts Center's local network probing and on-demand traceroute engine.
type LocalProber interface {
	ProbeTarget(ctx context.Context, target model.ServerTarget, probeNodeID, originCountry string, opts ProbeOptions) (model.ProbeSample, *model.TracerouteSnapshot)
	RunTrace(ctx context.Context, target model.ServerTarget, probeNodeID, originCountry string, maxHops int, timeout time.Duration) *model.TracerouteSnapshot
}

// WindowReportNotifier abstracts outbound notification delivery for archived window reports.
type WindowReportNotifier interface {
	SendCustomNotification(ctx context.Context, channelIDs []string, ev model.AlertEvent) (int, error)
}

// Options allows tuning periodic intervals (useful for tests).
type Options struct {
	DownsampleInterval        time.Duration
	StaleCheckInterval        time.Duration
	StaleNodeTimeout          time.Duration
	WindowReportCheckInterval time.Duration
	WindowReportGracePeriod   time.Duration
	PublicIPRefreshInterval   time.Duration
	PublicIPDetector          func(ctx context.Context) (string, error)
	Geo                       *geo.Resolver
	ReportNotifier            WindowReportNotifier
	NowFunc                   func() time.Time
	LocalCapabilities         *model.NodeCapabilities
}

// Scheduler runs Center's local probing loop, 3-tier downsampling & pruning job,
// and stale remote node offline detection.
type Scheduler struct {
	store  *store.Store
	hub    *hub.Hub
	prober LocalProber
	opts   Options

	configCh chan struct{}
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu             sync.Mutex
	started        bool
	roundCounts    map[string]int
	centerPublicIP string
}

// New creates a Scheduler bound to store, hub, and an optional local network prober.
func New(st *store.Store, h *hub.Hub, prober LocalProber, opts Options) *Scheduler {
	if opts.DownsampleInterval <= 0 {
		opts.DownsampleInterval = 5 * time.Minute
	}
	if opts.StaleCheckInterval <= 0 {
		opts.StaleCheckInterval = 10 * time.Second
	}
	if opts.StaleNodeTimeout <= 0 {
		opts.StaleNodeTimeout = 35 * time.Second
	}
	if opts.WindowReportCheckInterval <= 0 {
		opts.WindowReportCheckInterval = 1 * time.Minute
	}
	if opts.WindowReportGracePeriod <= 0 {
		opts.WindowReportGracePeriod = 2 * time.Minute
	}
	if opts.PublicIPRefreshInterval <= 0 {
		opts.PublicIPRefreshInterval = 15 * time.Minute
	}
	if opts.PublicIPDetector == nil {
		opts.PublicIPDetector = network.DetectPublicIP
	}
	if opts.NowFunc == nil {
		opts.NowFunc = time.Now
	}
	return &Scheduler{
		store:       st,
		hub:         h,
		prober:      prober,
		opts:        opts,
		configCh:    make(chan struct{}, 1),
		roundCounts: make(map[string]int),
	}
}

// CenterPublicIP returns the latest cached public egress IP detected for the built-in Center node.
func (s *Scheduler) CenterPublicIP() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.centerPublicIP
}

// RefreshCenterPublicIP detects Center's public egress IP, caches it, and persists it onto the built-in
// center node record regardless of whether CenterProbeEnabled is true.
func (s *Scheduler) RefreshCenterPublicIP(ctx context.Context) string {
	if s == nil {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	fallbackExisting := func() string {
		if cached := s.CenterPublicIP(); cached != "" {
			return cached
		}
		if s.store != nil {
			if n, err := s.store.GetNode(ctx, model.DefaultCenterNodeID); err == nil && n != nil {
				return strings.TrimSpace(n.PublicIP)
			}
		}
		return ""
	}
	if s.opts.PublicIPDetector == nil {
		return fallbackExisting()
	}
	detCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	ip, err := s.opts.PublicIPDetector(detCtx)
	cancel()
	if err != nil {
		return fallbackExisting()
	}
	ip = strings.TrimSpace(ip)
	if !network.IsPublicIP(ip) {
		return fallbackExisting()
	}

	s.mu.Lock()
	prev := s.centerPublicIP
	s.centerPublicIP = ip
	s.mu.Unlock()

	if ip != prev {
		log.Printf("[scheduler] detected center public egress IP: %s", ip)
	}

	if s.store != nil {
		pCtx, pCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.store.UpdateNodeHeartbeat(
			pCtx,
			model.DefaultCenterNodeID,
			model.NodeStatusOnline,
			"center",
			ip,
			s.opts.LocalCapabilities,
			nil,
			s.opts.NowFunc().UTC().Unix(),
		)
		if s.opts.Geo != nil {
			info := s.opts.Geo.LookupIP(ip)
			if !info.IsPrivate {
				if fc := geo.ResolveFuzzyCoord(info.CountryCode, info.CountryName, info.City); fc.OK {
					if updated, uErr := s.store.UpdateNodeAutoGeo(
						pCtx,
						model.DefaultCenterNodeID,
						fc.RegionCode,
						fc.RegionName,
						fc.Latitude,
						fc.Longitude,
						false,
						geo.IsCoarseOrDefaultNodeGeo,
					); uErr == nil && updated {
						log.Printf("[scheduler] auto-located center node to %s (%s, %.2f, %.2f)", fc.RegionName, fc.RegionCode, fc.Latitude, fc.Longitude)
					}
				}
			}
		}
		pCancel()
	}
	return ip
}

// Start launches all background scheduler loops until ctx is canceled or Stop is called.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.started = true
	s.mu.Unlock()

	s.wg.Add(5)
	go func() {
		defer s.wg.Done()
		s.probeLoop(runCtx)
	}()
	go func() {
		defer s.wg.Done()
		s.downsampleLoop(runCtx)
	}()
	go func() {
		defer s.wg.Done()
		s.staleNodeLoop(runCtx)
	}()
	go func() {
		defer s.wg.Done()
		s.windowReportLoop(runCtx)
	}()
	go func() {
		defer s.wg.Done()
		s.publicIPLoop(runCtx)
	}()
}

// Stop cancels all background loops and waits for clean termination.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.started = false
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

// NotifyConfigChanged wakes the local probing loop immediately when admin updates settings or targets.
func (s *Scheduler) NotifyConfigChanged() {
	select {
	case s.configCh <- struct{}{}:
	default:
	}
}

// TriggerLocalTrace dispatches an asynchronous on-demand traceroute from Center's local probe
// if center_probe_enabled is true and a LocalProber is attached.
func (s *Scheduler) TriggerLocalTrace(ctx context.Context, srv model.ServerTarget) bool {
	if s.prober == nil || s.store == nil || s.hub == nil {
		return false
	}
	settings, err := s.store.GetSettings(ctx)
	if err != nil || !settings.CenterProbeEnabled {
		return false
	}

	go func() {
		traceCtx, cancel := context.WithTimeout(context.Background(), time.Duration(maxInt(settings.TimeoutSec*4, 25))*time.Second)
		defer cancel()

		centerNode := s.loadCenterNode(traceCtx, settings)
		snap := s.prober.RunTrace(
			traceCtx,
			srv,
			model.DefaultCenterNodeID,
			centerNode.RegionCode,
			settings.MaxTraceHops,
			time.Duration(settings.TimeoutSec)*time.Second,
		)
		if snap == nil {
			return
		}
		if err := s.hub.EmitLocalProbeResult(traceCtx, centerNode, nil, snap); err != nil {
			log.Printf("[scheduler] emit local on-demand trace for %s failed: %v", srv.ID, err)
		}
	}()
	return true
}

// ForceRefreshTopology immediately launches an asynchronous full local probe + traceroute sweep
// across all enabled targets assigned to Center when CenterProbeEnabled is true and a LocalProber is attached.
func (s *Scheduler) ForceRefreshTopology(ctx context.Context) (serverCount int, localTriggered bool) {
	if s == nil || s.store == nil {
		return 0, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	targets, err := s.store.ListServersForProbe(ctx, model.DefaultCenterNodeID)
	if err != nil {
		return 0, false
	}
	if len(targets) == 0 {
		return 0, false
	}
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return len(targets), false
	}
	if s.prober == nil || s.hub == nil || !settings.CenterProbeEnabled {
		return len(targets), false
	}

	snapshotTargets := append([]model.ServerTarget(nil), targets...)
	go func() {
		sweepCtx, sweepCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer sweepCancel()

		nowUnix := s.opts.NowFunc().UTC().Unix()
		_ = s.store.UpdateNodeHeartbeat(
			sweepCtx,
			model.DefaultCenterNodeID,
			model.NodeStatusOnline,
			"center",
			s.CenterPublicIP(),
			s.opts.LocalCapabilities,
			nil,
			nowUnix,
		)

		centerNode := s.loadCenterNode(sweepCtx, settings)
		concurrency := settings.Concurrency
		if concurrency < 1 {
			concurrency = 4
		}
		if concurrency > len(snapshotTargets) {
			concurrency = len(snapshotTargets)
		}

		sem := make(chan struct{}, concurrency)
		var wg sync.WaitGroup
		var resMu sync.Mutex
		batchSamples := make([]model.ProbeSample, 0, len(snapshotTargets))
		batchTraces := make([]model.TracerouteSnapshot, 0, len(snapshotTargets))
		for _, srv := range snapshotTargets {
			if sweepCtx.Err() != nil {
				break
			}
			target := srv
			sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()

				roundTimeout := time.Duration(maxInt(settings.TimeoutSec*(settings.SamplesPerRound+2), 15)) * time.Second
				if target.EnableTrace {
					roundTimeout += 20 * time.Second
				}
				pCtx, cancel := context.WithTimeout(sweepCtx, roundTimeout)
				defer cancel()

				sample, trace := s.prober.ProbeTarget(pCtx, target, model.DefaultCenterNodeID, centerNode.RegionCode, ProbeOptions{
					SamplesPerRound: settings.SamplesPerRound,
					Timeout:         time.Duration(settings.TimeoutSec) * time.Second,
					MaxTraceHops:    settings.MaxTraceHops,
					RunTrace:        target.EnableTrace,
				})
				resMu.Lock()
				batchSamples = append(batchSamples, sample)
				if trace != nil {
					batchTraces = append(batchTraces, *trace)
				}
				resMu.Unlock()
			}()
		}
		wg.Wait()

		if len(batchSamples) > 0 || len(batchTraces) > 0 {
			if err := s.hub.EmitLocalProbeBatch(sweepCtx, centerNode, batchSamples, batchTraces); err != nil {
				log.Printf("[scheduler] force refresh local probe batch failed: %v", err)
			}
		}
	}()

	return len(targets), true
}

// RunProbeRoundOnce executes one immediate local probing pass (also useful in tests).
func (s *Scheduler) RunProbeRoundOnce(ctx context.Context) error {
	if s.prober == nil || s.store == nil || s.hub == nil {
		return nil
	}
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.MonitoringEnabled || !settings.CenterProbeEnabled {
		return nil
	}

	nowUnix := time.Now().UTC().Unix()
	_ = s.store.RecordNodeHeartbeat(ctx, model.DefaultCenterNodeID, model.NodeStatusOnline, "", "", s.opts.LocalCapabilities, nil, nowUnix)

	targets, err := s.store.ListServersForProbe(ctx, model.DefaultCenterNodeID)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}

	centerNode := s.loadCenterNode(ctx, settings)
	concurrency := settings.Concurrency
	if concurrency < 1 {
		concurrency = 4
	}
	if concurrency > len(targets) {
		concurrency = len(targets)
	}

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var resMu sync.Mutex
	batchSamples := make([]model.ProbeSample, 0, len(targets))
	batchTraces := make([]model.TracerouteSnapshot, 0)
	for _, srv := range targets {
		if ctx.Err() != nil {
			break
		}
		target := srv
		runTrace := false
		if target.EnableTrace {
			s.mu.Lock()
			rc := s.roundCounts[target.ID]
			if rc == 0 || (settings.RouteCheckEvery > 0 && rc%settings.RouteCheckEvery == 0) {
				runTrace = true
			}
			s.roundCounts[target.ID] = rc + 1
			s.mu.Unlock()
		}

		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			roundTimeout := time.Duration(maxInt(settings.TimeoutSec*(settings.SamplesPerRound+2), 15)) * time.Second
			if runTrace {
				roundTimeout += 20 * time.Second
			}
			pCtx, cancel := context.WithTimeout(ctx, roundTimeout)
			defer cancel()

			sample, trace := s.prober.ProbeTarget(pCtx, target, model.DefaultCenterNodeID, centerNode.RegionCode, ProbeOptions{
				SamplesPerRound: settings.SamplesPerRound,
				Timeout:         time.Duration(settings.TimeoutSec) * time.Second,
				MaxTraceHops:    settings.MaxTraceHops,
				RunTrace:        runTrace,
			})
			resMu.Lock()
			batchSamples = append(batchSamples, sample)
			if trace != nil {
				batchTraces = append(batchTraces, *trace)
			}
			resMu.Unlock()
		}()
	}
	wg.Wait()

	if len(batchSamples) > 0 || len(batchTraces) > 0 {
		if err := s.hub.EmitLocalProbeBatch(ctx, centerNode, batchSamples, batchTraces); err != nil {
			log.Printf("[scheduler] persist local probe batch failed: %v", err)
		}
	}
	return nil
}

// RunDownsampleOnce runs one 5m/1h rollup and retention pruning pass immediately.
func (s *Scheduler) RunDownsampleOnce(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return err
	}
	return s.store.RunDownsampleAndPrune(ctx, time.Now().UTC(), settings)
}

// CheckStaleNodesOnce marks timed-out remote nodes offline and emits offline notifications.
func (s *Scheduler) CheckStaleNodesOnce(ctx context.Context) ([]model.MonitorNode, error) {
	if s.store == nil {
		return nil, nil
	}
	cutoff := time.Now().UTC().Add(-s.opts.StaleNodeTimeout).Unix()
	stale, err := s.store.MarkStaleNodesOffline(ctx, cutoff)
	if err != nil {
		return nil, err
	}
	for _, n := range stale {
		if s.hub != nil {
			s.hub.DisconnectNode(n.ID)
			s.hub.NotifyNodeOffline(ctx, n)
		}
	}
	return stale, nil
}

func (s *Scheduler) probeLoop(ctx context.Context) {
	// Small startup delay so server binds cleanly before first local probe round.
	select {
	case <-ctx.Done():
		return
	case <-time.After(1 * time.Second):
	case <-s.configCh:
	}

	for {
		if ctx.Err() != nil {
			return
		}
		settings, err := s.store.GetSettings(ctx)
		if err != nil {
			settings = model.DefaultSystemSettings()
		}

		if settings.MonitoringEnabled && settings.CenterProbeEnabled && s.prober != nil {
			if err := s.RunProbeRoundOnce(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[scheduler] local probe round error: %v", err)
			}
		}

		waitDur := time.Duration(maxInt(settings.ProbeIntervalSec, 5)) * time.Second
		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.configCh:
			timer.Stop()
		}
	}
}

func (s *Scheduler) downsampleLoop(ctx context.Context) {
	ticker := time.NewTicker(s.opts.DownsampleInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			if err := s.RunDownsampleOnce(runCtx); err != nil && ctx.Err() == nil {
				log.Printf("[scheduler] downsample & prune error: %v", err)
			}
			cancel()
		}
	}
}

func (s *Scheduler) staleNodeLoop(ctx context.Context) {
	ticker := time.NewTicker(s.opts.StaleCheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if _, err := s.CheckStaleNodesOnce(runCtx); err != nil && ctx.Err() == nil {
				log.Printf("[scheduler] stale node scan error: %v", err)
			}
			cancel()
		}
	}
}

func (s *Scheduler) publicIPLoop(ctx context.Context) {
	// Async/non-blocking initial detection at startup.
	s.RefreshCenterPublicIP(ctx)

	ticker := time.NewTicker(s.opts.PublicIPRefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RefreshCenterPublicIP(ctx)
		}
	}
}

func (s *Scheduler) loadCenterNode(ctx context.Context, settings model.SystemSettings) model.MonitorNode {
	if n, err := s.store.GetNode(ctx, model.DefaultCenterNodeID); err == nil && n != nil {
		return *n
	}
	return model.MonitorNode{
		ID:         model.DefaultCenterNodeID,
		Name:       settings.CenterName,
		Role:       model.RoleCenter,
		RegionCode: settings.CenterRegionCode,
		RegionName: settings.CenterRegionName,
		Latitude:   settings.CenterLatitude,
		Longitude:  settings.CenterLongitude,
		Status:     model.NodeStatusOnline,
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
