package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
	"owncore.ping/internal/protocol"
	"owncore.ping/internal/spool"
	"owncore.ping/internal/telemetry"
	"owncore.ping/internal/version"
)

// Version is set at build time via -ldflags "-X main.Version=...".
var Version = version.Default

const (
	defaultSpoolDir         = "./spool"
	defaultSpoolMaxMB       = 32
	defaultHeartbeatSec     = 10
	defaultProbeInterval    = 15
	defaultHostInterval     = 5
	wsReadLimitBytes        = 8 << 20 // 8 MiB
	startupPublicIPWait     = 2500 * time.Millisecond
	publicIPRefreshInterval = 15 * time.Minute
	publicIPRetryInterval   = 1 * time.Minute
)

type agentConfig struct {
	ServerURL  string
	Token      string
	Mode       string // "agent", "probe", "both"
	SpoolDir   string
	SpoolMaxMB int
	PublicIP   string
}

func main() {
	var (
		flagServer     = flag.String("server", envOrDefault("OWNCORE_SERVER", ""), "Center server URL (http/https/ws/wss)")
		flagToken      = flag.String("token", envOrDefault("OWNCORE_TOKEN", ""), "Node authentication token")
		flagMode       = flag.String("mode", envOrDefault("OWNCORE_MODE", model.RoleBoth), "Operating mode: agent, probe, or both")
		flagSpoolDir   = flag.String("spool-dir", envOrDefault("OWNCORE_SPOOL_DIR", defaultSpoolDir), "Local disk spool directory for offline probe batches")
		flagSpoolMaxMB = flag.Int("spool-max-mb", envIntOrDefault("OWNCORE_SPOOL_MAX_MB", defaultSpoolMaxMB), "Maximum disk spool capacity in MiB")
		flagPublicIP   = flag.String("public-ip", envOrDefault("OWNCORE_PUBLIC_IP", ""), "Explicit public egress IP override (env: OWNCORE_PUBLIC_IP)")
		flagVersion    = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *flagVersion {
		fmt.Printf("owncore-agent %s\n", Version)
		return
	}

	cfg := agentConfig{
		ServerURL:  strings.TrimSpace(*flagServer),
		Token:      strings.TrimSpace(*flagToken),
		Mode:       strings.ToLower(strings.TrimSpace(*flagMode)),
		SpoolDir:   strings.TrimSpace(*flagSpoolDir),
		SpoolMaxMB: *flagSpoolMaxMB,
		PublicIP:   strings.TrimSpace(*flagPublicIP),
	}

	if err := validateConfig(&cfg); err != nil {
		log.Fatalf("configuration error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner, err := newAgentRunner(cfg)
	if err != nil {
		log.Fatalf("initialize agent failed: %v", err)
	}
	defer func() {
		if cErr := runner.Close(); cErr != nil {
			log.Printf("agent cleanup warning: %v", cErr)
		}
	}()

	log.Printf("owncore-agent %s starting (mode=%s, server=%s, spool=%s, maxMB=%d)",
		Version, cfg.Mode, runner.wsURL, cfg.SpoolDir, cfg.SpoolMaxMB)

	runner.Run(ctx)
	if cErr := runner.Close(); cErr != nil {
		log.Printf("agent cleanup warning: %v", cErr)
	}
	runner.RunPostStopUninstall()
	log.Printf("owncore-agent stopped cleanly")
}

func validateConfig(cfg *agentConfig) error {
	if cfg.ServerURL == "" {
		return errors.New("--server or OWNCORE_SERVER is required")
	}
	if cfg.Token == "" {
		return errors.New("--token or OWNCORE_TOKEN is required")
	}
	if cfg.Mode == "" {
		cfg.Mode = model.RoleBoth
	}
	switch cfg.Mode {
	case model.RoleAgent, model.RoleProbe, model.RoleBoth:
	default:
		return fmt.Errorf("invalid --mode %q: must be agent, probe, or both", cfg.Mode)
	}
	if cfg.SpoolDir == "" {
		cfg.SpoolDir = defaultSpoolDir
	}
	if cfg.SpoolMaxMB <= 0 {
		cfg.SpoolMaxMB = defaultSpoolMaxMB
	}
	if cfg.PublicIP != "" {
		cleanIP := strings.Trim(strings.TrimSpace(cfg.PublicIP), "[]")
		addr, err := netip.ParseAddr(cleanIP)
		if err != nil {
			return fmt.Errorf("invalid --public-ip %q: %w", cfg.PublicIP, err)
		}
		cfg.PublicIP = addr.Unmap().String()
	}
	return nil
}

func normalizeServerWSURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("empty server URL")
	}
	if !strings.Contains(s, "://") {
		s = "ws://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid server URL %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("unsupported scheme %q in server URL", u.Scheme)
	}

	cleanPath := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(cleanPath, "/ws/node") {
		u.Path = cleanPath + "/ws/node"
	} else {
		u.Path = cleanPath
	}
	return u.String(), nil
}

type wsSession struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
}

func (s *wsSession) send(ctx context.Context, env protocol.Envelope) error {
	data, err := json.Marshal(env)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	wCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.conn.Write(wCtx, websocket.MessageText, data)
}

func (s *wsSession) closeNormal() {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.Close(websocket.StatusNormalClosure, "shutdown")
}

type agentRunner struct {
	cfg       agentConfig
	wsURL     string
	prober    *network.Prober
	collector *telemetry.Collector
	spool     *spool.Spool
	caps      model.NodeCapabilities
	hostMeta  *model.HostMeta

	cfgMu      sync.RWMutex
	nodeID     string
	regionCode string
	heartbeat  int
	syncCfg    protocol.ConfigSync
	hasConfig  bool

	publicIPMu sync.RWMutex
	publicIP   string

	connMu  sync.RWMutex
	session *wsSession

	ackMu      sync.Mutex
	ackWaiters map[string]chan protocol.BatchAck

	configChangedCh     chan struct{}
	hostConfigChangedCh chan struct{}
	replayCh            chan struct{}
	traceSem            chan struct{}

	runCancelMu sync.Mutex
	runCancel   context.CancelFunc

	uninstallOnce     sync.Once
	postStopMu        sync.Mutex
	uninstalling      bool
	postStopUninstall func()
	uninstallFn       func(cmd protocol.UninstallCmd) (protocol.UninstallAck, func())
}

func newAgentRunner(cfg agentConfig) (*agentRunner, error) {
	wsURL, err := normalizeServerWSURL(cfg.ServerURL)
	if err != nil {
		return nil, err
	}

	canProbe := cfg.Mode == model.RoleProbe || cfg.Mode == model.RoleBoth
	canHost := cfg.Mode == model.RoleAgent || cfg.Mode == model.RoleBoth

	var sp *spool.Spool
	if canProbe {
		sp, err = spool.Open(cfg.SpoolDir, int64(cfg.SpoolMaxMB)<<20)
		if err != nil {
			return nil, fmt.Errorf("open disk spool: %w", err)
		}
	}

	var coll *telemetry.Collector
	var meta *model.HostMeta
	if canHost {
		coll = telemetry.NewCollector()
		metaCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		m, _ := coll.CollectHostMeta(metaCtx)
		cancel()
		meta = &m
	}

	caps := network.DetectNodeCapabilities(canHost)
	if sp != nil {
		caps.SpoolPending = sp.PendingCount()
		caps.SpoolBytes = sp.SizeBytes()
	}

	return &agentRunner{
		cfg:                 cfg,
		wsURL:               wsURL,
		prober:              network.NewProber(nil),
		collector:           coll,
		spool:               sp,
		caps:                caps,
		hostMeta:            meta,
		heartbeat:           defaultHeartbeatSec,
		publicIP:            cfg.PublicIP,
		ackWaiters:          make(map[string]chan protocol.BatchAck),
		configChangedCh:     make(chan struct{}, 1),
		hostConfigChangedCh: make(chan struct{}, 1),
		replayCh:            make(chan struct{}, 1),
		traceSem:            make(chan struct{}, 4),
	}, nil
}

func (r *agentRunner) Close() error {
	if sess := r.getSession(); sess != nil {
		sess.closeNormal()
	}
	if r.spool != nil {
		return r.spool.Close()
	}
	return nil
}

func (r *agentRunner) canProbe() bool {
	return r.cfg.Mode == model.RoleProbe || r.cfg.Mode == model.RoleBoth
}

func (r *agentRunner) canReportHost() bool {
	return r.cfg.Mode == model.RoleAgent || r.cfg.Mode == model.RoleBoth
}

// Run starts the WebSocket reconnect loop, probe loop, spool replay loop, and host telemetry loop,
// blocking until ctx is canceled or a remote uninstall triggers clean shutdown.
func (r *agentRunner) Run(ctx context.Context) {
	runCtx, runCancel := context.WithCancel(ctx)
	r.setRunCancel(runCancel)
	defer func() {
		r.setRunCancel(nil)
		runCancel()
	}()

	// Detect public egress IP with a short bounded wait before opening the first WS session
	// so the very first Hello carries the real egress IP without blocking offline startups.
	if r.cfg.PublicIP == "" {
		r.refreshPublicIP(runCtx, startupPublicIPWait)
	}

	var wg sync.WaitGroup

	if r.cfg.PublicIP == "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.publicIPLoop(runCtx)
		}()
	}

	if r.canProbe() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.probeLoop(runCtx)
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			r.replayLoop(runCtx)
		}()
	}

	if r.canReportHost() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.hostMetricLoop(runCtx)
		}()
	}

	r.connectionLoop(runCtx)
	wg.Wait()
}

func (r *agentRunner) setRunCancel(cancel context.CancelFunc) {
	r.runCancelMu.Lock()
	r.runCancel = cancel
	r.runCancelMu.Unlock()
}

func (r *agentRunner) requestStop() {
	r.runCancelMu.Lock()
	cancel := r.runCancel
	r.runCancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (r *agentRunner) connectionLoop(ctx context.Context) {
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}

		connectedAt := time.Now()
		err := r.runSingleConnection(ctx)
		if ctx.Err() != nil {
			return
		}

		if time.Since(connectedAt) > 15*time.Second {
			backoff = time.Second
		}

		log.Printf("websocket disconnected (%v); reconnecting in %s", err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (r *agentRunner) runSingleConnection(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+r.cfg.Token)
	headers.Set("User-Agent", "OwnCore.Ping-Agent/"+Version)

	conn, _, err := websocket.Dial(dialCtx, r.wsURL, &websocket.DialOptions{
		HTTPHeader: headers,
	})
	if err != nil {
		return fmt.Errorf("dial %s: %w", r.wsURL, err)
	}
	conn.SetReadLimit(wsReadLimitBytes)

	sess := &wsSession{conn: conn}
	r.setSession(sess)
	defer func() {
		r.clearSession(sess)
		r.failAllAckWaiters()
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	// Refresh capabilities with current spool depth before sending Hello.
	helloPayload := protocol.Hello{
		Version:      Version,
		Role:         r.cfg.Mode,
		Capabilities: r.currentCapabilities(),
		HostMeta:     r.hostMeta,
		PublicIP:     r.getPublicIP(),
	}
	env, err := protocol.NewEnvelope(protocol.MsgHello, "", helloPayload)
	if err != nil {
		return err
	}
	if err := sess.send(ctx, env); err != nil {
		return fmt.Errorf("send hello: %w", err)
	}

	log.Printf("connected to %s (role=%s)", r.wsURL, r.cfg.Mode)

	sessCtx, sessCancel := context.WithCancel(ctx)
	defer sessCancel()

	go r.heartbeatLoop(sessCtx, sess)

	for {
		_, data, readErr := conn.Read(sessCtx)
		if readErr != nil {
			return readErr
		}
		var incoming protocol.Envelope
		if jErr := json.Unmarshal(data, &incoming); jErr != nil {
			log.Printf("ignoring malformed ws envelope: %v", jErr)
			continue
		}
		r.handleEnvelope(sessCtx, sess, incoming)
	}
}

func (r *agentRunner) handleEnvelope(ctx context.Context, sess *wsSession, env protocol.Envelope) {
	switch env.Type {
	case protocol.MsgWelcome:
		w, err := protocol.DecodePayload[protocol.Welcome](env)
		if err != nil {
			log.Printf("decode welcome error: %v", err)
			return
		}
		r.cfgMu.Lock()
		if w.NodeID != "" {
			r.nodeID = w.NodeID
		}
		if w.RegionCode != "" {
			r.regionCode = w.RegionCode
		}
		if w.HeartbeatSec >= 5 && w.HeartbeatSec <= 60 {
			r.heartbeat = w.HeartbeatSec
		}
		r.cfgMu.Unlock()

		log.Printf("authenticated as node=%s (%s, region=%s, configVersion=%d)",
			w.NodeID, w.NodeName, w.RegionCode, w.ConfigVersion)
		r.signalReplay()

	case protocol.MsgConfigSync:
		cs, err := protocol.DecodePayload[protocol.ConfigSync](env)
		if err != nil {
			log.Printf("decode config_sync error: %v", err)
			return
		}
		r.cfgMu.Lock()
		if cs.NodeID != "" {
			r.nodeID = cs.NodeID
		}
		if cs.RegionCode != "" {
			r.regionCode = cs.RegionCode
		}
		r.syncCfg = cs
		r.hasConfig = true
		r.cfgMu.Unlock()

		log.Printf("config synced: version=%d monitoring=%v targets=%d interval=%ds",
			cs.ConfigVersion, cs.Policy.MonitoringEnabled, len(cs.Targets), cs.Policy.IntervalSec)
		r.signalConfigChanged()
		r.signalReplay()

	case protocol.MsgBatchAck:
		ack, err := protocol.DecodePayload[protocol.BatchAck](env)
		if err != nil {
			log.Printf("decode batch_ack error: %v", err)
			return
		}
		if (ack.Accepted || ack.Duplicate) && r.spool != nil {
			_ = r.spool.Ack(ack.BatchID)
		}
		r.resolveAckWaiter(ack)

	case protocol.MsgRunTrace:
		cmd, err := protocol.DecodePayload[protocol.RunTraceCmd](env)
		if err != nil {
			log.Printf("decode run_trace error: %v", err)
			return
		}
		go r.executeOnDemandTrace(ctx, sess, env.RequestID, cmd)

	case protocol.MsgUninstall:
		cmd, err := protocol.DecodePayload[protocol.UninstallCmd](env)
		if err != nil {
			log.Printf("decode uninstall error: %v", err)
			return
		}
		go r.handleUninstall(ctx, sess, env.RequestID, cmd)

	case protocol.MsgPing:
		if pong, err := protocol.NewEnvelope(protocol.MsgPong, env.RequestID, nil); err == nil {
			_ = sess.send(ctx, pong)
		}

	case protocol.MsgError:
		if eMsg, err := protocol.DecodePayload[protocol.ErrorMsg](env); err == nil {
			log.Printf("center error [%s]: %s", eMsg.Code, eMsg.Message)
		}
	}
}

func (r *agentRunner) heartbeatLoop(ctx context.Context, sess *wsSession) {
	for {
		intervalSec := r.getHeartbeatSec()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(intervalSec) * time.Second):
		}

		caps := r.currentCapabilities()
		hb := protocol.Heartbeat{
			NodeID:       r.getNodeID(),
			Timestamp:    time.Now().UTC().Unix(),
			SpoolPending: caps.SpoolPending,
			SpoolBytes:   caps.SpoolBytes,
			Capabilities: &caps,
			PublicIP:     r.getPublicIP(),
		}
		env, err := protocol.NewEnvelope(protocol.MsgHeartbeat, "", hb)
		if err != nil {
			continue
		}
		if err := sess.send(ctx, env); err != nil {
			return
		}
	}
}

func (r *agentRunner) probeLoop(ctx context.Context) {
	var round int64

	for {
		if ctx.Err() != nil {
			return
		}

		cfg, ok := r.getConfigSync()
		if !ok || !cfg.Policy.MonitoringEnabled || len(cfg.Targets) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-r.configChangedCh:
				continue
			case <-time.After(2 * time.Second):
				continue
			}
		}

		round++
		intervalSec := cfg.Policy.IntervalSec
		if intervalSec < 5 {
			intervalSec = defaultProbeInterval
		}
		routeEvery := cfg.Policy.RouteCheckEvery
		if routeEvery <= 0 {
			routeEvery = 12
		}
		runTrace := round == 1 || (round%int64(routeEvery) == 0)

		samplesPerRound := cfg.Policy.SamplesPerRound
		if samplesPerRound <= 0 {
			samplesPerRound = 3
		}
		timeoutSec := cfg.Policy.TimeoutSec
		if timeoutSec <= 0 {
			timeoutSec = 5
		}
		maxHops := cfg.Policy.MaxTraceHops
		if maxHops <= 0 {
			maxHops = 30
		}
		concurrency := cfg.Policy.Concurrency
		if concurrency <= 0 {
			concurrency = 8
		}

		roundStart := time.Now()
		opts := network.ProbeOptions{
			ProbeNodeID:   r.getNodeID(),
			OriginCountry: r.getRegionCode(),
			Samples:       samplesPerRound,
			Timeout:       time.Duration(timeoutSec) * time.Second,
			MaxTraceHops:  maxHops,
			RunTrace:      runTrace,
		}

		samples, traces := r.prober.ProbeTargets(ctx, cfg.Targets, opts, concurrency)
		if ctx.Err() != nil {
			// Still spool completed samples on normal shutdown if any exist, unless uninstalling.
			if !r.isUninstalling() && (len(samples) > 0 || len(traces) > 0) {
				batch := protocol.ProbeBatch{
					BatchID:     newBatchID(),
					NodeID:      r.getNodeID(),
					Historical:  false,
					CreatedUnix: time.Now().UTC().Unix(),
					Samples:     samples,
					Traces:      traces,
				}
				r.enqueueBatchToSpool(batch)
			}
			return
		}

		if len(samples) > 0 || len(traces) > 0 {
			batch := protocol.ProbeBatch{
				BatchID:     newBatchID(),
				NodeID:      r.getNodeID(),
				Historical:  false,
				CreatedUnix: time.Now().UTC().Unix(),
				Samples:     samples,
				Traces:      traces,
			}
			r.deliverProbeBatch(ctx, batch)
		}

		waitDur := time.Duration(intervalSec)*time.Second - time.Since(roundStart)
		if waitDur < time.Second {
			waitDur = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-r.configChangedCh:
		case <-time.After(waitDur):
		}
	}
}

func (r *agentRunner) deliverProbeBatch(ctx context.Context, batch protocol.ProbeBatch) {
	sess := r.getSession()
	if sess == nil {
		r.enqueueBatchToSpool(batch)
		return
	}

	if err := r.sendBatchAndWaitAck(ctx, sess, batch, 8*time.Second); err != nil {
		log.Printf("live batch %s delivery failed (%v); buffering to local spool", batch.BatchID, err)
		r.enqueueBatchToSpool(batch)
		return
	}

	// Trigger spool catch-up if any historical records are queued.
	if r.spool != nil && r.spool.PendingCount() > 0 {
		r.signalReplay()
	}
}

func (r *agentRunner) enqueueBatchToSpool(batch protocol.ProbeBatch) {
	if r.spool == nil {
		return
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		log.Printf("marshal batch %s for spool failed: %v", batch.BatchID, err)
		return
	}
	if err := r.spool.Enqueue(batch.BatchID, raw); err != nil {
		log.Printf("spool enqueue batch %s failed: %v", batch.BatchID, err)
	}
}

func (r *agentRunner) replayLoop(ctx context.Context) {
	if r.spool == nil {
		return
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-r.replayCh:
			r.drainSpool(ctx)
		case <-ticker.C:
			if r.spool.PendingCount() > 0 && r.getSession() != nil {
				r.drainSpool(ctx)
			}
		}
	}
}

func (r *agentRunner) drainSpool(ctx context.Context) {
	if r.spool == nil {
		return
	}
	for {
		if ctx.Err() != nil {
			return
		}
		sess := r.getSession()
		if sess == nil {
			return
		}
		recs, err := r.spool.Peek(8)
		if err != nil {
			log.Printf("spool peek error: %v", err)
			return
		}
		if len(recs) == 0 {
			return
		}

		for _, rec := range recs {
			if ctx.Err() != nil || r.getSession() != sess {
				return
			}
			var batch protocol.ProbeBatch
			if uErr := json.Unmarshal(rec.Payload, &batch); uErr != nil {
				// Drop corrupted record permanently so replay never stalls.
				log.Printf("dropping malformed spooled batch %s: %v", rec.BatchID, uErr)
				_ = r.spool.Ack(rec.BatchID)
				continue
			}
			if batch.BatchID == "" {
				batch.BatchID = rec.BatchID
			}
			if batch.NodeID == "" {
				batch.NodeID = r.getNodeID()
			}
			// Mark replayed offline records as historical to prevent realtime alert storms on Center.
			batch.Historical = true

			if err := r.sendBatchAndWaitAck(ctx, sess, batch, 10*time.Second); err != nil {
				log.Printf("spool replay paused at batch %s: %v", batch.BatchID, err)
				return
			}
			if err := r.spool.Ack(batch.BatchID); err != nil {
				log.Printf("spool ack %s error: %v", batch.BatchID, err)
				return
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
}

func (r *agentRunner) sendBatchAndWaitAck(ctx context.Context, sess *wsSession, batch protocol.ProbeBatch, timeout time.Duration) error {
	ackCh := r.registerAckWaiter(batch.BatchID)
	defer r.unregisterAckWaiter(batch.BatchID)

	env, err := protocol.NewEnvelope(protocol.MsgProbeBatch, batch.BatchID, batch)
	if err != nil {
		return err
	}
	if err := sess.send(ctx, env); err != nil {
		return err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("timed out waiting for batch_ack")
	case ack, ok := <-ackCh:
		if !ok {
			return errors.New("connection closed before batch_ack")
		}
		if !ack.Accepted && !ack.Duplicate {
			if ack.Error != "" {
				return fmt.Errorf("center rejected batch: %s", ack.Error)
			}
			return errors.New("center rejected batch")
		}
		return nil
	}
}

func (r *agentRunner) hostMetricLoop(ctx context.Context) {
	if r.collector == nil {
		return
	}
	lastIntervalSec := 0
	for {
		intervalSec := defaultHostInterval
		if cfg, ok := r.getConfigSync(); ok && cfg.Policy.HostMetricIntervalSec >= 2 {
			intervalSec = cfg.Policy.HostMetricIntervalSec
		}
		lastIntervalSec = intervalSec

		timer := time.NewTimer(time.Duration(intervalSec) * time.Second)
		reconfigure := false
		for !reconfigure {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-r.hostConfigChangedCh:
				newInterval := defaultHostInterval
				if cfg, ok := r.getConfigSync(); ok && cfg.Policy.HostMetricIntervalSec >= 2 {
					newInterval = cfg.Policy.HostMetricIntervalSec
				}
				if newInterval != lastIntervalSec {
					timer.Stop()
					reconfigure = true
				}
			case <-timer.C:
				goto sampleNow
			}
		}
		continue

	sampleNow:
		sess := r.getSession()
		if sess == nil {
			continue
		}
		sampleCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		metric, err := r.collector.Sample(sampleCtx, r.getNodeID())
		cancel()
		if err != nil {
			continue
		}

		msg := protocol.HostMetricMsg{
			NodeID: r.getNodeID(),
			Metric: metric,
		}
		env, err := protocol.NewEnvelope(protocol.MsgHostMetric, "", msg)
		if err != nil {
			continue
		}
		_ = sess.send(ctx, env)
	}
}

func (r *agentRunner) executeOnDemandTrace(ctx context.Context, sess *wsSession, reqID string, cmd protocol.RunTraceCmd) {
	select {
	case r.traceSem <- struct{}{}:
		defer func() { <-r.traceSem }()
	case <-ctx.Done():
		return
	}

	timeoutSec := cmd.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 5
	}
	maxHops := cmd.MaxHops
	if maxHops <= 0 {
		maxHops = 30
	}

	traceCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec*6)*time.Second)
	defer cancel()

	snap, err := r.prober.TraceTarget(traceCtx, cmd.ServerID, cmd.Host, "", network.ProbeOptions{
		ProbeNodeID:   r.getNodeID(),
		OriginCountry: r.getRegionCode(),
		Timeout:       time.Duration(timeoutSec) * time.Second,
		MaxTraceHops:  maxHops,
	})

	res := protocol.TraceResultMsg{
		CommandID: cmd.CommandID,
		NodeID:    r.getNodeID(),
		Snapshot:  snap,
	}
	if err != nil {
		res.Error = err.Error()
	}

	env, mErr := protocol.NewEnvelope(protocol.MsgTraceResult, reqID, res)
	if mErr != nil {
		return
	}
	_ = sess.send(ctx, env)
}

func (r *agentRunner) currentCapabilities() model.NodeCapabilities {
	caps := r.caps
	if r.spool != nil {
		caps.SpoolPending = r.spool.PendingCount()
		caps.SpoolBytes = r.spool.SizeBytes()
	}
	return caps
}

func (r *agentRunner) getConfigSync() (protocol.ConfigSync, bool) {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	return r.syncCfg, r.hasConfig
}

func (r *agentRunner) getNodeID() string {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	return r.nodeID
}

func (r *agentRunner) getRegionCode() string {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	return r.regionCode
}

func (r *agentRunner) getHeartbeatSec() int {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	if r.heartbeat < 5 {
		return defaultHeartbeatSec
	}
	return r.heartbeat
}

func (r *agentRunner) getPublicIP() string {
	if r.cfg.PublicIP != "" {
		return r.cfg.PublicIP
	}
	r.publicIPMu.RLock()
	defer r.publicIPMu.RUnlock()
	return r.publicIP
}

func (r *agentRunner) refreshPublicIP(ctx context.Context, timeout time.Duration) {
	if r.cfg.PublicIP != "" || ctx.Err() != nil {
		return
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	detCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ip, err := network.DetectPublicIP(detCtx)
	if err != nil || !network.IsPublicIP(ip) {
		return
	}

	r.publicIPMu.Lock()
	prev := r.publicIP
	r.publicIP = ip
	r.publicIPMu.Unlock()

	if ip != prev {
		log.Printf("detected public egress IP: %s", ip)
	}
}

func (r *agentRunner) publicIPLoop(ctx context.Context) {
	for {
		waitDur := publicIPRefreshInterval
		if r.getPublicIP() == "" {
			waitDur = publicIPRetryInterval
		}
		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			r.refreshPublicIP(ctx, 5*time.Second)
		}
	}
}

func (r *agentRunner) setSession(sess *wsSession) {
	r.connMu.Lock()
	r.session = sess
	r.connMu.Unlock()
}

func (r *agentRunner) clearSession(sess *wsSession) {
	r.connMu.Lock()
	if r.session == sess {
		r.session = nil
	}
	r.connMu.Unlock()
}

func (r *agentRunner) getSession() *wsSession {
	r.connMu.RLock()
	defer r.connMu.RUnlock()
	return r.session
}

func (r *agentRunner) signalConfigChanged() {
	select {
	case r.configChangedCh <- struct{}{}:
	default:
	}
	select {
	case r.hostConfigChangedCh <- struct{}{}:
	default:
	}
}

func (r *agentRunner) signalReplay() {
	select {
	case r.replayCh <- struct{}{}:
	default:
	}
}

func (r *agentRunner) registerAckWaiter(batchID string) chan protocol.BatchAck {
	ch := make(chan protocol.BatchAck, 1)
	r.ackMu.Lock()
	r.ackWaiters[batchID] = ch
	r.ackMu.Unlock()
	return ch
}

func (r *agentRunner) unregisterAckWaiter(batchID string) {
	r.ackMu.Lock()
	delete(r.ackWaiters, batchID)
	r.ackMu.Unlock()
}

func (r *agentRunner) resolveAckWaiter(ack protocol.BatchAck) {
	r.ackMu.Lock()
	ch, ok := r.ackWaiters[ack.BatchID]
	if ok {
		delete(r.ackWaiters, ack.BatchID)
	}
	r.ackMu.Unlock()
	if ok {
		select {
		case ch <- ack:
		default:
		}
	}
}

func (r *agentRunner) failAllAckWaiters() {
	r.ackMu.Lock()
	old := r.ackWaiters
	r.ackWaiters = make(map[string]chan protocol.BatchAck)
	r.ackMu.Unlock()
	for _, ch := range old {
		close(ch)
	}
}

func newBatchID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("b-%d-%s", time.Now().UTC().UnixMilli(), hex.EncodeToString(b[:]))
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envIntOrDefault(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
