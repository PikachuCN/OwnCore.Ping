package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
	"owncore.ping/internal/protocol"
	"owncore.ping/internal/store"
)

const (
	wsReadLimitBytes = 4 << 20 // 4 MiB max frame size for large probe batches
	wsWriteTimeout   = 15 * time.Second
	heartbeatSec     = 15
)

// SSEMessage represents a single Server-Sent Event pushed to connected browsers.
type SSEMessage struct {
	Event string
	Data  any
}

// SSESubscriber receives real-time events for one browser SSE stream.
type SSESubscriber struct {
	ID string
	Ch chan SSEMessage
}

type nodeConn struct {
	nodeID      string
	node        model.MonitorNode
	conn        *websocket.Conn
	sendCh      chan []byte
	closedCh    chan struct{}
	remoteIP    string
	connectedAt time.Time
	closeOnce   sync.Once
	cancel      context.CancelFunc
}

func (nc *nodeConn) enqueue(raw []byte) bool {
	select {
	case nc.sendCh <- raw:
		return true
	default:
		return false
	}
}

func (nc *nodeConn) close(code websocket.StatusCode, reason string) {
	nc.closeOnce.Do(func() {
		if nc.closedCh != nil {
			close(nc.closedCh)
		}
		if nc.cancel != nil {
			nc.cancel()
		}
		if nc.conn != nil {
			_ = nc.conn.Close(code, reason)
		}
	})
}

// Hub coordinates WebSocket connections from remote Probe/Agent nodes and broadcasts
// live updates to browser clients over SSE.
type Hub struct {
	store       *store.Store
	geo         *geo.Resolver
	alertEngine *alert.Engine

	configVersion atomic.Int64

	mu       sync.RWMutex
	conns    map[string]*nodeConn
	sseMu    sync.RWMutex
	sseSubs  map[string]*SSESubscriber

	uninstallMu      sync.Mutex
	uninstallWaiters map[string]chan protocol.UninstallAck
}

// New creates a new Hub wired to the SQLite store, optional GeoIP resolver, and optional alert engine.
func New(st *store.Store, geoResolver *geo.Resolver, alertEngine *alert.Engine) *Hub {
	h := &Hub{
		store:            st,
		geo:              geoResolver,
		alertEngine:      alertEngine,
		conns:            make(map[string]*nodeConn),
		sseSubs:          make(map[string]*SSESubscriber),
		uninstallWaiters: make(map[string]chan protocol.UninstallAck),
	}
	h.configVersion.Store(1)
	return h
}

// SetAlertEngine attaches or replaces the alert engine (e.g. when circularly wiring SSE callback).
func (h *Hub) SetAlertEngine(eng *alert.Engine) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.alertEngine = eng
}

// ConfigVersion returns the current monotonic configuration version pushed to probes.
func (h *Hub) ConfigVersion() int64 {
	return h.configVersion.Load()
}

// SubscribeSSE registers a browser SSE client and returns its subscriber handle.
func (h *Hub) SubscribeSSE() *SSESubscriber {
	sub := &SSESubscriber{
		ID: randomHexID("sse"),
		Ch: make(chan SSEMessage, 64),
	}
	h.sseMu.Lock()
	h.sseSubs[sub.ID] = sub
	h.sseMu.Unlock()
	return sub
}

// UnsubscribeSSE removes a browser SSE client.
func (h *Hub) UnsubscribeSSE(sub *SSESubscriber) {
	if sub == nil {
		return
	}
	h.sseMu.Lock()
	delete(h.sseSubs, sub.ID)
	h.sseMu.Unlock()
}

// BroadcastSSE pushes an event non-blockingly to all connected SSE subscribers.
func (h *Hub) BroadcastSSE(event string, data any) {
	msg := SSEMessage{Event: event, Data: data}
	h.sseMu.RLock()
	subs := make([]*SSESubscriber, 0, len(h.sseSubs))
	for _, s := range h.sseSubs {
		subs = append(subs, s)
	}
	h.sseMu.RUnlock()

	for _, s := range subs {
		select {
		case s.Ch <- msg:
		default:
			// Slow consumer: drop oldest unread message to keep stream fresh.
			select {
			case <-s.Ch:
			default:
			}
			select {
			case s.Ch <- msg:
			default:
			}
		}
	}
}

// BroadcastAlertEvent publishes an AlertEvent over SSE.
func (h *Hub) BroadcastAlertEvent(ev model.AlertEvent) {
	h.BroadcastSSE("alert_event", ev)
}

// BroadcastSettings publishes updated global system flags over SSE.
func (h *Hub) BroadcastSettings(settings model.SystemSettings) {
	icpNumber := ""
	icpURL := ""
	publicSecurityNumber := ""
	if settings.ICPEnabled {
		icpNumber = settings.ICPNumber
		icpURL = settings.ICPURL
		publicSecurityNumber = settings.PublicSecurityNumber
	}
	h.BroadcastSSE("settings_update", map[string]any{
		"siteName":             settings.SiteName,
		"monitoringEnabled":    settings.MonitoringEnabled,
		"centerProbeEnabled":   settings.CenterProbeEnabled,
		"requireLogin":         settings.RequireLogin,
		"guestPrivacyMode":     settings.GuestPrivacyMode,
		"icpEnabled":           settings.ICPEnabled,
		"icpNumber":            icpNumber,
		"icpUrl":               icpURL,
		"publicSecurityNumber": publicSecurityNumber,
	})
}

// BroadcastAppearance publishes a public-safe ResolvedAppearanceState update over SSE.
// Local server filesystem paths are stripped before broadcast.
func (h *Hub) BroadcastAppearance(state model.ResolvedAppearanceState) {
	state.SkinsDir = ""
	state.WallpapersDir = ""
	if state.ActiveSkin != nil {
		cp := *state.ActiveSkin
		cp.DirPath = ""
		state.ActiveSkin = &cp
	}
	h.BroadcastSSE("appearance_update", state)
}

// IsNodeConnected reports whether nodeID currently holds an active WebSocket connection.
func (h *Hub) IsNodeConnected(nodeID string) bool {
	h.mu.RLock()
	_, ok := h.conns[nodeID]
	h.mu.RUnlock()
	return ok
}

// OnlineNodeIDs returns a snapshot of all currently connected WebSocket node IDs.
func (h *Hub) OnlineNodeIDs() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := make([]string, 0, len(h.conns))
	for id := range h.conns {
		ids = append(ids, id)
	}
	return ids
}

// DisconnectNode closes any live WebSocket session for nodeID.
func (h *Hub) DisconnectNode(nodeID string) {
	h.mu.Lock()
	nc, ok := h.conns[nodeID]
	if ok {
		delete(h.conns, nodeID)
	}
	h.mu.Unlock()
	if ok && nc != nil {
		nc.close(websocket.StatusNormalClosure, "disconnected by center")
	}
}

// CloseAll gracefully closes all active node WebSocket connections during server shutdown.
func (h *Hub) CloseAll() {
	h.mu.Lock()
	conns := make([]*nodeConn, 0, len(h.conns))
	for id, nc := range h.conns {
		conns = append(conns, nc)
		delete(h.conns, id)
	}
	h.mu.Unlock()
	for _, nc := range conns {
		nc.close(websocket.StatusGoingAway, "center shutting down")
	}
}

// ServeWS authenticates an incoming Probe/Agent WebSocket connection and runs its message loop.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	token := extractBearerToken(r)
	if token == "" {
		writeWSAuthError(w, http.StatusUnauthorized, "missing node bearer token")
		return
	}

	node, err := h.store.GetNodeByToken(r.Context(), token)
	if err != nil || node == nil {
		writeWSAuthError(w, http.StatusUnauthorized, "invalid node bearer token")
		return
	}

	wsConn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		CompressionMode:    websocket.CompressionContextTakeover,
	})
	if err != nil {
		log.Printf("[hub] accept ws for node %s failed: %v", node.ID, err)
		return
	}
	wsConn.SetReadLimit(wsReadLimitBytes)

	connCtx, cancel := context.WithCancel(r.Context())
	remoteIP := extractClientIP(r)
	nc := &nodeConn{
		nodeID:      node.ID,
		node:        *node,
		conn:        wsConn,
		sendCh:      make(chan []byte, 64),
		closedCh:    make(chan struct{}),
		remoteIP:    remoteIP,
		connectedAt: time.Now().UTC(),
		cancel:      cancel,
	}

	// Register connection, replacing any stale socket for the same node ID.
	h.mu.Lock()
	old := h.conns[node.ID]
	h.conns[node.ID] = nc
	h.mu.Unlock()
	if old != nil {
		old.close(websocket.StatusPolicyViolation, "replaced by newer connection")
	}

	nowUnix := time.Now().UTC().Unix()
	ipForConnect := ""
	if remoteIP != "" {
		if network.IsPublicIP(remoteIP) || !network.IsPublicIP(nc.node.PublicIP) {
			ipForConnect = remoteIP
		}
	}
	_ = h.store.UpdateNodeHeartbeat(connCtx, node.ID, model.NodeStatusOnline, node.Version, ipForConnect, nil, nil, nowUnix)
	nc.node.Status = model.NodeStatusOnline
	nc.node.LastSeenUnix = nowUnix
	if ipForConnect != "" {
		nc.node.PublicIP = ipForConnect
	}

	if eng := h.getAlertEngine(); eng != nil {
		eng.EvaluateNodeStatus(context.Background(), nc.node, true)
	}
	h.broadcastNodeStatus(nc.node, model.NodeStatusOnline, nowUnix)

	// Start dedicated writer goroutine.
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		h.writeLoop(connCtx, nc)
	}()

	// Push initial config immediately upon connect.
	_ = h.sendConfigSyncToConn(connCtx, nc)

	// Run read loop until disconnect or context cancellation.
	h.readLoop(connCtx, nc)

	nc.close(websocket.StatusNormalClosure, "session ended")
	<-writeDone

	// Only mark offline if this connection is still the active entry for nodeID.
	isCurrent := false
	h.mu.Lock()
	if cur, ok := h.conns[node.ID]; ok && cur == nc {
		delete(h.conns, node.ID)
		isCurrent = true
	}
	h.mu.Unlock()

	if isCurrent {
		offUnix := time.Now().UTC().Unix()
		bgCtx, bgCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer bgCancel()
		if updatedNode, getErr := h.store.GetNode(bgCtx, node.ID); getErr == nil && updatedNode != nil {
			_ = h.store.UpdateNodeHeartbeat(bgCtx, node.ID, model.NodeStatusOffline, "", "", nil, nil, updatedNode.LastSeenUnix)
			updatedNode.Status = model.NodeStatusOffline
			if eng := h.getAlertEngine(); eng != nil {
				eng.EvaluateNodeStatus(bgCtx, *updatedNode, false)
			}
			h.broadcastNodeStatus(*updatedNode, model.NodeStatusOffline, offUnix)
		}
	}
}

func (h *Hub) writeLoop(ctx context.Context, nc *nodeConn) {
	pingTicker := time.NewTicker(30 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case raw := <-nc.sendCh:
			wctx, cancel := context.WithTimeout(ctx, wsWriteTimeout)
			err := nc.conn.Write(wctx, websocket.MessageText, raw)
			cancel()
			if err != nil {
				nc.close(websocket.StatusAbnormalClosure, "write error")
				return
			}
		case <-pingTicker.C:
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := nc.conn.Ping(pctx)
			cancel()
			if err != nil {
				nc.close(websocket.StatusAbnormalClosure, "ping timeout")
				return
			}
		}
	}
}

func (h *Hub) readLoop(ctx context.Context, nc *nodeConn) {
	for {
		_, data, err := nc.conn.Read(ctx)
		if err != nil {
			return
		}
		var env protocol.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			h.sendEnvelope(nc, protocol.MsgError, "", protocol.ErrorMsg{
				Code:    "invalid_json",
				Message: "malformed envelope frame",
			})
			continue
		}
		h.handleEnvelope(ctx, nc, env)
	}
}

func (h *Hub) handleEnvelope(ctx context.Context, nc *nodeConn, env protocol.Envelope) {
	switch env.Type {
	case protocol.MsgHello:
		h.handleHello(ctx, nc, env)
	case protocol.MsgHeartbeat:
		h.handleHeartbeat(ctx, nc, env)
	case protocol.MsgProbeBatch:
		h.handleProbeBatch(ctx, nc, env)
	case protocol.MsgHostMetric:
		h.handleHostMetric(ctx, nc, env)
	case protocol.MsgTraceResult:
		h.handleTraceResult(ctx, nc, env)
	case protocol.MsgUninstallAck:
		h.handleUninstallAck(nc, env)
	case protocol.MsgPing:
		h.sendEnvelope(nc, protocol.MsgPong, env.RequestID, map[string]int64{"serverTime": time.Now().UTC().Unix()})
	case protocol.MsgPong:
		// Keepalive acknowledgement; no action needed.
	default:
		h.sendEnvelope(nc, protocol.MsgError, env.RequestID, protocol.ErrorMsg{
			Code:    "unknown_type",
			Message: "unsupported message type: " + env.Type,
		})
	}
}

func (h *Hub) handleHello(ctx context.Context, nc *nodeConn, env protocol.Envelope) {
	hello, err := protocol.DecodePayload[protocol.Hello](env)
	if err != nil {
		h.sendEnvelope(nc, protocol.MsgError, env.RequestID, protocol.ErrorMsg{Code: "bad_hello", Message: err.Error()})
		return
	}

	helloIP := strings.TrimSpace(hello.PublicIP)
	var pubIP string
	switch {
	case network.IsPublicIP(helloIP):
		pubIP = helloIP
	case network.IsPublicIP(nc.remoteIP):
		pubIP = nc.remoteIP
	case !network.IsPublicIP(nc.node.PublicIP):
		if helloIP != "" {
			pubIP = helloIP
		} else if nc.remoteIP != "" {
			pubIP = nc.remoteIP
		}
	}
	nowUnix := time.Now().UTC().Unix()
	_ = h.store.UpdateNodeHeartbeat(ctx, nc.nodeID, model.NodeStatusOnline, hello.Version, pubIP, &hello.Capabilities, hello.HostMeta, nowUnix)

	effectiveIP := pubIP
	if !network.IsPublicIP(effectiveIP) && network.IsPublicIP(nc.node.PublicIP) {
		effectiveIP = nc.node.PublicIP
	}
	h.autoLocateNodeFromIP(ctx, nc.nodeID, effectiveIP)

	if fresh, getErr := h.store.GetNode(ctx, nc.nodeID); getErr == nil && fresh != nil {
		nc.node = *fresh
	} else {
		nc.node.Version = hello.Version
		nc.node.Capabilities = hello.Capabilities
		nc.node.HostMeta = hello.HostMeta
		if pubIP != "" {
			nc.node.PublicIP = pubIP
		}
		nc.node.Status = model.NodeStatusOnline
		nc.node.LastSeenUnix = nowUnix
	}

	welcome := protocol.Welcome{
		NodeID:        nc.node.ID,
		NodeName:      nc.node.Name,
		Role:          nc.node.Role,
		RegionCode:    nc.node.RegionCode,
		RegionName:    nc.node.RegionName,
		Latitude:      nc.node.Latitude,
		Longitude:     nc.node.Longitude,
		ServerTime:    nowUnix,
		ConfigVersion: h.configVersion.Load(),
		HeartbeatSec:  heartbeatSec,
	}
	h.sendEnvelope(nc, protocol.MsgWelcome, env.RequestID, welcome)
	_ = h.sendConfigSyncToConn(ctx, nc)
	h.broadcastNodeStatus(nc.node, model.NodeStatusOnline, nowUnix)
}

func (h *Hub) handleHeartbeat(ctx context.Context, nc *nodeConn, env protocol.Envelope) {
	hb, err := protocol.DecodePayload[protocol.Heartbeat](env)
	if err != nil {
		return
	}
	nowUnix := time.Now().UTC().Unix()
	caps := nc.node.Capabilities
	if hb.Capabilities != nil {
		caps = *hb.Capabilities
	}
	caps.SpoolPending = hb.SpoolPending
	caps.SpoolBytes = hb.SpoolBytes
	nc.node.Capabilities = caps
	nc.node.LastSeenUnix = nowUnix
	nc.node.Status = model.NodeStatusOnline

	hbIP := strings.TrimSpace(hb.PublicIP)
	var ipUpdate string
	if hbIP != "" {
		if network.IsPublicIP(hbIP) || !network.IsPublicIP(nc.node.PublicIP) {
			ipUpdate = hbIP
			nc.node.PublicIP = hbIP
		}
	}

	_ = h.store.RecordNodeHeartbeat(ctx, nc.nodeID, model.NodeStatusOnline, "", ipUpdate, &caps, nil, nowUnix)
	if network.IsPublicIP(ipUpdate) {
		if h.autoLocateNodeFromIP(ctx, nc.nodeID, ipUpdate) {
			if fresh, getErr := h.store.GetNode(ctx, nc.nodeID); getErr == nil && fresh != nil {
				nc.node = *fresh
				h.broadcastNodeStatus(nc.node, model.NodeStatusOnline, nowUnix)
			}
		}
	}
	if env.RequestID != "" {
		h.sendEnvelope(nc, protocol.MsgPong, env.RequestID, map[string]int64{"serverTime": nowUnix})
	}
}

// autoLocateNodeFromIP automatically fills a node's city-level region name and fuzzy coordinates
// from its public IP when the node has unset or coarse country-level geography.
func (h *Hub) autoLocateNodeFromIP(ctx context.Context, nodeID, publicIP string) bool {
	if h == nil || h.geo == nil || h.store == nil || !network.IsPublicIP(publicIP) {
		return false
	}
	info := h.geo.LookupIP(publicIP)
	if info.IsPrivate {
		return false
	}
	fc := geo.ResolveFuzzyCoord(info.CountryCode, info.CountryName, info.City)
	if !fc.OK {
		return false
	}
	updated, err := h.store.UpdateNodeAutoGeo(
		ctx,
		nodeID,
		fc.RegionCode,
		fc.RegionName,
		fc.Latitude,
		fc.Longitude,
		false,
		geo.IsCoarseOrDefaultNodeGeo,
	)
	if err != nil {
		return false
	}
	return updated
}

func (h *Hub) handleProbeBatch(ctx context.Context, nc *nodeConn, env protocol.Envelope) {
	batch, err := protocol.DecodePayload[protocol.ProbeBatch](env)
	if err != nil {
		h.sendEnvelope(nc, protocol.MsgBatchAck, env.RequestID, protocol.BatchAck{
			Accepted: false,
			Error:    err.Error(),
		})
		return
	}

	batch.NodeID = nc.nodeID
	for i := range batch.Samples {
		batch.Samples[i].ProbeNodeID = nc.nodeID
	}
	for i := range batch.Traces {
		batch.Traces[i].ProbeNodeID = nc.nodeID
		h.EnrichTraceroute(&batch.Traces[i], nc.node.RegionCode)
	}

	inserted, duplicate, err := h.store.IngestProbeBatch(ctx, nc.nodeID, batch.BatchID, batch.Samples, batch.Traces)
	ack := protocol.BatchAck{
		BatchID:   batch.BatchID,
		Accepted:  err == nil,
		Duplicate: duplicate,
	}
	if err != nil {
		ack.Error = err.Error()
		log.Printf("[hub] ingest probe batch %s from %s failed: %v", batch.BatchID, nc.nodeID, err)
	}
	h.sendEnvelope(nc, protocol.MsgBatchAck, env.RequestID, ack)

	nowUnix := time.Now().UTC().Unix()
	_ = h.store.RecordNodeHeartbeat(ctx, nc.nodeID, model.NodeStatusOnline, "", "", nil, nil, nowUnix)

	if err != nil || duplicate || !inserted {
		return
	}

	if !batch.Historical {
		if eng := h.getAlertEngine(); eng != nil {
			eng.EvaluateProbeBatch(ctx, nc.node, batch)
		}
	}

	serverSet := make(map[string]struct{})
	for _, s := range batch.Samples {
		if s.ServerID != "" {
			serverSet[s.ServerID] = struct{}{}
		}
	}
	for _, t := range batch.Traces {
		if t.ServerID != "" {
			serverSet[t.ServerID] = struct{}{}
		}
	}
	serverIDs := make([]string, 0, len(serverSet))
	for id := range serverSet {
		serverIDs = append(serverIDs, id)
	}
	h.BroadcastSSE("probe_update", map[string]any{
		"probeNodeId": nc.nodeID,
		"serverIds":   serverIDs,
		"sampleCount": len(batch.Samples),
		"traceCount":  len(batch.Traces),
		"tsUnix":      nowUnix,
	})
}

func (h *Hub) handleHostMetric(ctx context.Context, nc *nodeConn, env protocol.Envelope) {
	msg, err := protocol.DecodePayload[protocol.HostMetricMsg](env)
	if err != nil {
		return
	}
	metric := msg.Metric
	metric.NodeID = nc.nodeID
	if metric.TsUnix <= 0 {
		metric.TsUnix = time.Now().UTC().Unix()
	}
	if metric.Timestamp == "" {
		metric.Timestamp = time.Unix(metric.TsUnix, 0).UTC().Format(time.RFC3339)
	}

	if err := h.store.EnqueueHostMetric(ctx, metric); err != nil {
		log.Printf("[hub] enqueue host metric for %s failed: %v", nc.nodeID, err)
		return
	}
	nowUnix := time.Now().UTC().Unix()
	_ = h.store.RecordNodeHeartbeat(ctx, nc.nodeID, model.NodeStatusOnline, "", "", nil, nil, nowUnix)

	if eng := h.getAlertEngine(); eng != nil {
		eng.EvaluateHostMetric(ctx, nc.node, metric)
	}
	h.BroadcastSSE("host_metric", map[string]any{
		"nodeId": nc.nodeID,
		"metric": metric,
	})
}

func (h *Hub) handleTraceResult(ctx context.Context, nc *nodeConn, env protocol.Envelope) {
	res, err := protocol.DecodePayload[protocol.TraceResultMsg](env)
	if err != nil {
		return
	}
	if res.Error != "" {
		log.Printf("[hub] on-demand trace %s from %s failed: %s", res.CommandID, nc.nodeID, res.Error)
		return
	}
	snap := res.Snapshot
	snap.ProbeNodeID = nc.nodeID
	if snap.TsUnix <= 0 {
		snap.TsUnix = time.Now().UTC().Unix()
	}
	h.EnrichTraceroute(&snap, nc.node.RegionCode)

	if err := h.store.InsertTracerouteSnapshot(ctx, snap); err != nil {
		log.Printf("[hub] persist trace result from %s failed: %v", nc.nodeID, err)
		return
	}

	if eng := h.getAlertEngine(); eng != nil {
		if srv, sErr := h.store.GetServer(ctx, snap.ServerID); sErr == nil && srv != nil {
			eng.EvaluateTrace(ctx, *srv, nc.node, snap, false)
		}
	}
	h.BroadcastSSE("probe_update", map[string]any{
		"probeNodeId": nc.nodeID,
		"serverIds":   []string{snap.ServerID},
		"sampleCount": 0,
		"traceCount":  1,
		"tsUnix":      snap.TsUnix,
	})
}

// EmitLocalProbeResult persists and broadcasts a single sample and/or traceroute collected by Center's local probe.
func (h *Hub) EmitLocalProbeResult(ctx context.Context, probeNode model.MonitorNode, sample *model.ProbeSample, trace *model.TracerouteSnapshot) error {
	var samples []model.ProbeSample
	var traces []model.TracerouteSnapshot
	if sample != nil {
		samples = []model.ProbeSample{*sample}
	}
	if trace != nil {
		traces = []model.TracerouteSnapshot{*trace}
	}
	return h.EmitLocalProbeBatch(ctx, probeNode, samples, traces)
}

// EmitLocalProbeBatch persists and broadcasts a full round of samples and/or traceroutes collected by Center's
// local probe in a single SQLite transaction and a single SSE broadcast.
func (h *Hub) EmitLocalProbeBatch(ctx context.Context, probeNode model.MonitorNode, rawSamples []model.ProbeSample, rawTraces []model.TracerouteSnapshot) error {
	if len(rawSamples) == 0 && len(rawTraces) == 0 {
		return nil
	}

	nowUnix := time.Now().UTC().Unix()
	samples := make([]model.ProbeSample, 0, len(rawSamples))
	traces := make([]model.TracerouteSnapshot, 0, len(rawTraces))
	serverSet := make(map[string]struct{}, len(rawSamples)+len(rawTraces))

	for _, smp := range rawSamples {
		if smp.ProbeNodeID == "" {
			smp.ProbeNodeID = probeNode.ID
		}
		if smp.TsUnix <= 0 {
			smp.TsUnix = nowUnix
		}
		if smp.ServerID != "" {
			serverSet[smp.ServerID] = struct{}{}
		}
		samples = append(samples, smp)
	}
	for _, tr := range rawTraces {
		if tr.ProbeNodeID == "" {
			tr.ProbeNodeID = probeNode.ID
		}
		if tr.TsUnix <= 0 {
			tr.TsUnix = nowUnix
		}
		h.EnrichTraceroute(&tr, probeNode.RegionCode)
		if tr.ServerID != "" {
			serverSet[tr.ServerID] = struct{}{}
		}
		traces = append(traces, tr)
	}

	if _, _, err := h.store.IngestProbeBatch(ctx, probeNode.ID, "", samples, traces); err != nil {
		return err
	}

	if eng := h.getAlertEngine(); eng != nil {
		eng.EvaluateProbeBatch(ctx, probeNode, protocol.ProbeBatch{
			NodeID:     probeNode.ID,
			Historical: false,
			Samples:    samples,
			Traces:     traces,
		})
	}

	serverIDs := make([]string, 0, len(serverSet))
	for id := range serverSet {
		serverIDs = append(serverIDs, id)
	}
	h.BroadcastSSE("probe_update", map[string]any{
		"probeNodeId": probeNode.ID,
		"serverIds":   serverIDs,
		"sampleCount": len(samples),
		"traceCount":  len(traces),
		"tsUnix":      time.Now().UTC().Unix(),
	})
	return nil
}

// NotifyNodeOffline handles stale-node transitions detected by the periodic scheduler.
func (h *Hub) NotifyNodeOffline(ctx context.Context, node model.MonitorNode) {
	if eng := h.getAlertEngine(); eng != nil {
		eng.EvaluateNodeStatus(ctx, node, false)
	}
	h.broadcastNodeStatus(node, model.NodeStatusOffline, time.Now().UTC().Unix())
}

// BroadcastConfig increments configVersion and pushes fresh ConfigSync frames to every connected node.
func (h *Hub) BroadcastConfig(ctx context.Context) error {
	h.configVersion.Add(1)

	h.mu.RLock()
	conns := make([]*nodeConn, 0, len(h.conns))
	for _, nc := range h.conns {
		conns = append(conns, nc)
	}
	h.mu.RUnlock()

	var firstErr error
	for _, nc := range conns {
		if err := h.sendConfigSyncToConn(ctx, nc); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// DispatchRunTrace sends an immediate RunTraceCmd to either a single probeNodeID or all online
// probes assigned to srv. Returns the generated command ID and list of remote probe IDs dispatched.
func (h *Hub) DispatchRunTrace(ctx context.Context, srv model.ServerTarget, targetProbeID string) (string, []string) {
	settings, err := h.store.GetSettings(ctx)
	if err != nil {
		settings = model.DefaultSystemSettings()
	}
	cmdID := randomHexID("trace")
	cmd := protocol.RunTraceCmd{
		CommandID:  cmdID,
		ServerID:   srv.ID,
		Host:       srv.Host,
		TCPPort:    srv.TCPPort,
		MaxHops:    settings.MaxTraceHops,
		TimeoutSec: settings.TimeoutSec,
	}

	allowed := make(map[string]struct{}, len(srv.ProbeNodeIDs))
	for _, pid := range srv.ProbeNodeIDs {
		allowed[pid] = struct{}{}
	}

	h.mu.RLock()
	var targets []*nodeConn
	for _, nc := range h.conns {
		if !nc.node.CanRunProbes() {
			continue
		}
		if targetProbeID != "" && targetProbeID != "all" {
			if nc.nodeID == targetProbeID {
				targets = append(targets, nc)
			}
			continue
		}
		if len(allowed) > 0 {
			if _, ok := allowed[nc.nodeID]; !ok {
				continue
			}
		}
		targets = append(targets, nc)
	}
	h.mu.RUnlock()

	dispatched := make([]string, 0, len(targets))
	for _, nc := range targets {
		if h.sendEnvelope(nc, protocol.MsgRunTrace, cmdID, cmd) {
			dispatched = append(dispatched, nc.nodeID)
		}
	}
	return cmdID, dispatched
}

// DispatchUninstall sends a remote self-uninstall command to an online node and waits briefly for its UninstallAck.
func (h *Hub) DispatchUninstall(ctx context.Context, nodeID string, keepData bool) (protocol.UninstallAck, error) {
	h.mu.RLock()
	nc, ok := h.conns[nodeID]
	h.mu.RUnlock()
	if !ok || nc == nil {
		return protocol.UninstallAck{}, ErrNodeNotConnected
	}

	cmdID := randomHexID("uninstall")
	waitCh := make(chan protocol.UninstallAck, 1)
	h.uninstallMu.Lock()
	h.uninstallWaiters[cmdID] = waitCh
	h.uninstallMu.Unlock()
	defer func() {
		h.uninstallMu.Lock()
		delete(h.uninstallWaiters, cmdID)
		h.uninstallMu.Unlock()
	}()

	cmd := protocol.UninstallCmd{
		CommandID: cmdID,
		KeepData:  keepData,
	}
	if !h.sendEnvelope(nc, protocol.MsgUninstall, cmdID, cmd) {
		return protocol.UninstallAck{
			CommandID: cmdID,
			NodeID:    nodeID,
			Accepted:  false,
			Error:     "节点下发队列已满，请稍后重试",
		}, errors.New("node send queue is full")
	}

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()

	select {
	case ack := <-waitCh:
		if ack.CommandID == "" {
			ack.CommandID = cmdID
		}
		if ack.NodeID == "" {
			ack.NodeID = nodeID
		}
		return ack, nil
	case <-nc.closedCh:
		select {
		case ack := <-waitCh:
			if ack.CommandID == "" {
				ack.CommandID = cmdID
			}
			if ack.NodeID == "" {
				ack.NodeID = nodeID
			}
			return ack, nil
		default:
		}
		return protocol.UninstallAck{
			CommandID:   cmdID,
			NodeID:      nodeID,
			Accepted:    false,
			InstallType: "disconnected",
			Error:       "等待节点卸载回执期间连接已断开，请确认被控机服务状态或复制一键卸载命令清理",
		}, nil
	case <-ctx.Done():
		return protocol.UninstallAck{
			CommandID: cmdID,
			NodeID:    nodeID,
			Accepted:  false,
			Error:     ctx.Err().Error(),
		}, ctx.Err()
	case <-timer.C:
		return protocol.UninstallAck{
			CommandID:   cmdID,
			NodeID:      nodeID,
			Accepted:    false,
			InstallType: "unsupported",
			Error:       "远端节点未响应远程卸载指令（可能是旧版本 Agent 尚未支持），请复制下方一键卸载命令在被控机执行",
		}, nil
	}
}

func (h *Hub) handleUninstallAck(nc *nodeConn, env protocol.Envelope) {
	ack, err := protocol.DecodePayload[protocol.UninstallAck](env)
	if err != nil {
		return
	}
	if ack.NodeID == "" {
		ack.NodeID = nc.nodeID
	}
	if ack.CommandID == "" {
		ack.CommandID = env.RequestID
	}
	if ack.CommandID == "" {
		return
	}
	h.uninstallMu.Lock()
	ch, ok := h.uninstallWaiters[ack.CommandID]
	if ok {
		delete(h.uninstallWaiters, ack.CommandID)
	}
	h.uninstallMu.Unlock()
	if ok {
		select {
		case ch <- ack:
		default:
		}
	}
}

// EnrichTraceroute populates missing hop GeoIP/ASN/carrier info, country path, backbone tags,
// entry metadata, detour diagnosis, and path signature using the shared network route analyzer.
func (h *Hub) EnrichTraceroute(snap *model.TracerouteSnapshot, originCountry string) {
	if snap == nil {
		return
	}
	if h.geo != nil {
		network.EnrichTraceroute(snap, originCountry, h.geo)
	} else {
		network.EnrichTraceroute(snap, originCountry, nil)
	}
}

func (h *Hub) sendConfigSyncToConn(ctx context.Context, nc *nodeConn) error {
	settings, err := h.store.GetSettings(ctx)
	if err != nil {
		return err
	}
	// Refresh node role/region from store in case admin updated node metadata.
	if fresh, gErr := h.store.GetNode(ctx, nc.nodeID); gErr == nil && fresh != nil {
		nc.node.Name = fresh.Name
		nc.node.Role = fresh.Role
		nc.node.RegionCode = fresh.RegionCode
		nc.node.RegionName = fresh.RegionName
		nc.node.Latitude = fresh.Latitude
		nc.node.Longitude = fresh.Longitude
	}

	var targets []model.ServerTarget
	if nc.node.CanRunProbes() {
		targets, err = h.store.ListServersForProbe(ctx, nc.nodeID)
		if err != nil {
			return err
		}
	} else {
		targets = []model.ServerTarget{}
	}

	cfg := protocol.ConfigSync{
		ConfigVersion: h.configVersion.Load(),
		NodeID:        nc.nodeID,
		Role:          nc.node.Role,
		RegionCode:    nc.node.RegionCode,
		RegionName:    nc.node.RegionName,
		Policy: protocol.ProbePolicy{
			MonitoringEnabled:     settings.MonitoringEnabled,
			IntervalSec:           settings.ProbeIntervalSec,
			SamplesPerRound:       settings.SamplesPerRound,
			TimeoutSec:            settings.TimeoutSec,
			RouteCheckEvery:       settings.RouteCheckEvery,
			MaxTraceHops:          settings.MaxTraceHops,
			Concurrency:           settings.Concurrency,
			HostMetricIntervalSec: settings.HostMetricIntervalSec,
		},
		Targets: targets,
	}
	h.sendEnvelope(nc, protocol.MsgConfigSync, "", cfg)
	return nil
}

func (h *Hub) sendEnvelope(nc *nodeConn, msgType, requestID string, payload any) bool {
	env, err := protocol.NewEnvelope(msgType, requestID, payload)
	if err != nil {
		return false
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return false
	}
	return nc.enqueue(raw)
}

func (h *Hub) broadcastNodeStatus(node model.MonitorNode, status string, seenUnix int64) {
	h.BroadcastSSE("node_status", map[string]any{
		"nodeId":       node.ID,
		"name":         node.Name,
		"role":         node.Role,
		"status":       status,
		"lastSeenUnix": seenUnix,
	})
}

func (h *Hub) getAlertEngine() *alert.Engine {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.alertEngine
}

func extractBearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

func extractClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			return strings.TrimSpace(parts[0])
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func writeWSAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func randomHexID(prefix string) string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return prefix + "-" + hex.EncodeToString(buf)
}

// ErrNodeNotConnected is returned when targeting an offline node directly.
var ErrNodeNotConnected = errors.New("node is not connected")
