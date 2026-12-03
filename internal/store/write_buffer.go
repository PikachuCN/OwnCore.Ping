package store

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"owncore.ping/internal/model"
)

const (
	hostMetricFlushInterval = 1500 * time.Millisecond
	hostMetricFlushBatchMax = 64
	heartbeatFlushInterval  = 15 * time.Second
)

type pendingNodeHeartbeat struct {
	nodeID   string
	status   string
	seenUnix int64
	caps     *model.NodeCapabilities
}

// writeBuffer coalesces high-frequency Agent host_metrics and routine online node heartbeats
// into periodic batched SQLite transactions while keeping live reads zero-latency via in-memory overlays.
type writeBuffer struct {
	store *Store

	mu                 sync.Mutex
	closed             bool
	pendingHostMetrics []model.HostMetric
	latestHostOverlay  map[string]model.HostMetric
	pendingHeartbeats  map[string]pendingNodeHeartbeat

	flushHostCh chan struct{}
	stopCh      chan struct{}
	doneCh      chan struct{}
	stopOnce    sync.Once
}

func newWriteBuffer(st *Store) *writeBuffer {
	wb := &writeBuffer{
		store:             st,
		latestHostOverlay: make(map[string]model.HostMetric),
		pendingHeartbeats: make(map[string]pendingNodeHeartbeat),
		flushHostCh:       make(chan struct{}, 1),
		stopCh:            make(chan struct{}),
		doneCh:            make(chan struct{}),
	}
	go wb.run()
	return wb
}

func (wb *writeBuffer) run() {
	defer close(wb.doneCh)

	hostTicker := time.NewTicker(hostMetricFlushInterval)
	hbTicker := time.NewTicker(heartbeatFlushInterval)
	defer hostTicker.Stop()
	defer hbTicker.Stop()

	for {
		select {
		case <-wb.stopCh:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			wb.flushHostMetrics(ctx)
			wb.flushHeartbeats(ctx)
			cancel()
			return
		case <-wb.flushHostCh:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			wb.flushHostMetrics(ctx)
			cancel()
		case <-hostTicker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			wb.flushHostMetrics(ctx)
			cancel()
		case <-hbTicker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			wb.flushHeartbeats(ctx)
			cancel()
		}
	}
}

func (wb *writeBuffer) stopAndFlush() {
	if wb == nil {
		return
	}
	wb.stopOnce.Do(func() {
		wb.mu.Lock()
		wb.closed = true
		wb.mu.Unlock()
		close(wb.stopCh)
	})
	<-wb.doneCh
}

func (wb *writeBuffer) flushAll(ctx context.Context) {
	if wb == nil {
		return
	}
	wb.flushHostMetrics(ctx)
	wb.flushHeartbeats(ctx)
}

func (wb *writeBuffer) enqueueHostMetric(m model.HostMetric) bool {
	if wb == nil || m.NodeID == "" {
		return false
	}
	if m.TsUnix <= 0 {
		m.TsUnix = time.Now().UTC().Unix()
	}
	if m.Timestamp == "" {
		m.Timestamp = unixToRFC3339(m.TsUnix)
	}

	wb.mu.Lock()
	if wb.closed {
		wb.mu.Unlock()
		return false
	}
	wb.pendingHostMetrics = append(wb.pendingHostMetrics, m)
	if cur, ok := wb.latestHostOverlay[m.NodeID]; !ok || m.TsUnix >= cur.TsUnix {
		wb.latestHostOverlay[m.NodeID] = m
	}
	shouldSignal := len(wb.pendingHostMetrics) >= hostMetricFlushBatchMax
	wb.mu.Unlock()

	if shouldSignal {
		select {
		case wb.flushHostCh <- struct{}{}:
		default:
		}
	}
	return true
}

func (wb *writeBuffer) flushHostMetrics(ctx context.Context) {
	if wb == nil {
		return
	}
	wb.mu.Lock()
	if len(wb.pendingHostMetrics) == 0 {
		wb.mu.Unlock()
		return
	}
	batch := wb.pendingHostMetrics
	wb.pendingHostMetrics = nil
	wb.mu.Unlock()

	if err := wb.store.insertHostMetricsBatchInternal(ctx, batch, true); err != nil {
		log.Printf("[store] flush %d buffered host_metrics failed: %v", len(batch), err)
	}
}

func (wb *writeBuffer) recordLatestHostOverlay(metrics []model.HostMetric) {
	if wb == nil || len(metrics) == 0 {
		return
	}
	wb.mu.Lock()
	for _, m := range metrics {
		if cur, ok := wb.latestHostOverlay[m.NodeID]; !ok || m.TsUnix >= cur.TsUnix {
			wb.latestHostOverlay[m.NodeID] = m
		}
	}
	wb.mu.Unlock()
}

func (wb *writeBuffer) getLatestHostOverlay(nodeID string) (model.HostMetric, bool) {
	if wb == nil {
		return model.HostMetric{}, false
	}
	wb.mu.Lock()
	m, ok := wb.latestHostOverlay[nodeID]
	wb.mu.Unlock()
	return m, ok
}

func (wb *writeBuffer) copyLatestHostOverlay() map[string]model.HostMetric {
	if wb == nil {
		return nil
	}
	wb.mu.Lock()
	defer wb.mu.Unlock()
	if len(wb.latestHostOverlay) == 0 {
		return nil
	}
	out := make(map[string]model.HostMetric, len(wb.latestHostOverlay))
	for k, v := range wb.latestHostOverlay {
		out[k] = v
	}
	return out
}

func (wb *writeBuffer) hasPendingHostMetricsForNode(nodeID string) bool {
	if wb == nil {
		return false
	}
	wb.mu.Lock()
	defer wb.mu.Unlock()
	for _, m := range wb.pendingHostMetrics {
		if m.NodeID == nodeID {
			return true
		}
	}
	return false
}

func (wb *writeBuffer) recordRoutineHeartbeat(nodeID string, caps *model.NodeCapabilities, seenUnix int64) bool {
	if wb == nil || nodeID == "" {
		return false
	}
	if seenUnix <= 0 {
		seenUnix = time.Now().UTC().Unix()
	}
	var capsCopy *model.NodeCapabilities
	if caps != nil {
		cp := *caps
		capsCopy = &cp
	}

	wb.mu.Lock()
	defer wb.mu.Unlock()
	if wb.closed {
		return false
	}
	cur, ok := wb.pendingHeartbeats[nodeID]
	if ok && cur.seenUnix > seenUnix {
		seenUnix = cur.seenUnix
	}
	if capsCopy == nil && ok {
		capsCopy = cur.caps
	}
	wb.pendingHeartbeats[nodeID] = pendingNodeHeartbeat{
		nodeID:   nodeID,
		status:   model.NodeStatusOnline,
		seenUnix: seenUnix,
		caps:     capsCopy,
	}
	return true
}

func (wb *writeBuffer) clearNodeHeartbeat(nodeID string) {
	if wb == nil {
		return
	}
	wb.mu.Lock()
	delete(wb.pendingHeartbeats, nodeID)
	wb.mu.Unlock()
}

func (wb *writeBuffer) flushHeartbeats(ctx context.Context) {
	if wb == nil {
		return
	}
	wb.mu.Lock()
	if len(wb.pendingHeartbeats) == 0 {
		wb.mu.Unlock()
		return
	}
	batch := make([]pendingNodeHeartbeat, 0, len(wb.pendingHeartbeats))
	for _, hb := range wb.pendingHeartbeats {
		batch = append(batch, hb)
	}
	wb.pendingHeartbeats = make(map[string]pendingNodeHeartbeat)
	wb.mu.Unlock()

	if err := wb.store.flushHeartbeatsBatch(ctx, batch); err != nil {
		log.Printf("[store] flush %d buffered node heartbeats failed: %v", len(batch), err)
	}
}

func (wb *writeBuffer) overlayNodeLiveness(node *model.MonitorNode) {
	if wb == nil || node == nil {
		return
	}
	wb.mu.Lock()
	hb, ok := wb.pendingHeartbeats[node.ID]
	wb.mu.Unlock()
	if !ok {
		return
	}
	if hb.seenUnix > node.LastSeenUnix {
		node.LastSeenUnix = hb.seenUnix
		node.LastSeenAt = unixToRFC3339(hb.seenUnix)
		if hb.status != "" {
			node.Status = hb.status
		}
	}
	if hb.caps != nil {
		node.Capabilities = *hb.caps
	}
}

func (wb *writeBuffer) latestHeartbeatUnix(nodeID string) int64 {
	if wb == nil {
		return 0
	}
	wb.mu.Lock()
	hb, ok := wb.pendingHeartbeats[nodeID]
	wb.mu.Unlock()
	if !ok {
		return 0
	}
	return hb.seenUnix
}

func (wb *writeBuffer) dropNode(nodeID string) {
	if wb == nil {
		return
	}
	wb.mu.Lock()
	delete(wb.pendingHeartbeats, nodeID)
	delete(wb.latestHostOverlay, nodeID)
	if len(wb.pendingHostMetrics) > 0 {
		kept := wb.pendingHostMetrics[:0]
		for _, m := range wb.pendingHostMetrics {
			if m.NodeID != nodeID {
				kept = append(kept, m)
			}
		}
		wb.pendingHostMetrics = kept
	}
	wb.mu.Unlock()
}

func (wb *writeBuffer) clearHostMetrics() {
	if wb == nil {
		return
	}
	wb.mu.Lock()
	wb.pendingHostMetrics = nil
	wb.latestHostOverlay = make(map[string]model.HostMetric)
	wb.mu.Unlock()
}

func (wb *writeBuffer) resetAll() {
	if wb == nil {
		return
	}
	wb.mu.Lock()
	wb.pendingHostMetrics = nil
	wb.latestHostOverlay = make(map[string]model.HostMetric)
	wb.pendingHeartbeats = make(map[string]pendingNodeHeartbeat)
	wb.mu.Unlock()
}

// FlushPendingWrites forces all buffered host_metrics and node heartbeats to be committed to SQLite immediately.
func (s *Store) FlushPendingWrites(ctx context.Context) {
	if s == nil || s.wb == nil {
		return
	}
	s.wb.flushAll(ctx)
}

// EnqueueHostMetric buffers an Agent host telemetry snapshot for micro-batched SQLite insertion
// while immediately exposing it through GetLatestHostMetric and ListNodes.
func (s *Store) EnqueueHostMetric(ctx context.Context, m model.HostMetric) error {
	if strings.TrimSpace(m.NodeID) == "" {
		return errHostMetricNodeRequired
	}
	if s.wb != nil && s.wb.enqueueHostMetric(m) {
		return nil
	}
	return s.InsertHostMetric(ctx, m)
}

// RecordNodeHeartbeat records node liveness with throttled batched persistence for routine online keepalives.
// Structural state transitions (offline, IP/version change, static HostMeta) are persisted synchronously.
func (s *Store) RecordNodeHeartbeat(
	ctx context.Context,
	nodeID, status, version, publicIP string,
	caps *model.NodeCapabilities,
	meta *model.HostMeta,
	seenUnix int64,
) error {
	if seenUnix <= 0 {
		seenUnix = time.Now().UTC().Unix()
	}
	isRoutineOnline := (status == "" || status == model.NodeStatusOnline) &&
		strings.TrimSpace(version) == "" &&
		strings.TrimSpace(publicIP) == "" &&
		meta == nil

	if isRoutineOnline && s.wb != nil && s.wb.recordRoutineHeartbeat(nodeID, caps, seenUnix) {
		return nil
	}
	if s.wb != nil {
		s.wb.clearNodeHeartbeat(nodeID)
	}
	return s.UpdateNodeHeartbeat(ctx, nodeID, status, version, publicIP, caps, meta, seenUnix)
}

func (s *Store) flushHeartbeatsBatch(ctx context.Context, batch []pendingNodeHeartbeat) error {
	if len(batch) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	nowStr := nowRFC3339()
	stmtWithCaps, err := tx.PrepareContext(ctx, `
UPDATE monitor_nodes
SET capabilities_json = ?, last_seen_unix = ?, last_seen_at = ?, updated_at = ?
WHERE id = ? AND status = 'online' AND last_seen_unix <= ?`)
	if err != nil {
		return err
	}
	defer stmtWithCaps.Close()

	stmtNoCaps, err := tx.PrepareContext(ctx, `
UPDATE monitor_nodes
SET last_seen_unix = ?, last_seen_at = ?, updated_at = ?
WHERE id = ? AND status = 'online' AND last_seen_unix <= ?`)
	if err != nil {
		return err
	}
	defer stmtNoCaps.Close()

	for _, hb := range batch {
		seenAt := unixToRFC3339(hb.seenUnix)
		if hb.caps != nil {
			capsJSON := marshalJSONOrDefault(hb.caps, "{}")
			if _, err := stmtWithCaps.ExecContext(ctx, capsJSON, hb.seenUnix, seenAt, nowStr, hb.nodeID, hb.seenUnix); err != nil {
				return err
			}
		} else {
			if _, err := stmtNoCaps.ExecContext(ctx, hb.seenUnix, seenAt, nowStr, hb.nodeID, hb.seenUnix); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}
