package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/model"
	"owncore.ping/internal/protocol"
	"owncore.ping/internal/store"
)

// pipeListener provides a pure in-memory net.Listener backed by net.Pipe so full
// HTTP + WebSocket tests run with zero OS sockets inside restricted sandboxes.
type pipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{
		ch:     make(chan net.Conn, 16),
		closed: make(chan struct{}),
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr {
	return pipeAddr("inmem")
}

func (l *pipeListener) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.ch <- c2:
		return c1, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, errors.New("listener closed")
	case <-ctx.Done():
		_ = c1.Close()
		_ = c2.Close()
		return nil, ctx.Err()
	}
}

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

func startInMemHubServer(t *testing.T, h *Hub) (*http.Client, func()) {
	t.Helper()
	ln := newPipeListener()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/node", h.ServeWS)
	srv := &http.Server{Handler: mux}
	go func() {
		_ = srv.Serve(ln)
	}()

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: ln.DialContext,
		},
	}
	cleanup := func() {
		h.CloseAll()
		_ = srv.Close()
		_ = ln.Close()
	}
	return client, cleanup
}

func sendEnv(t *testing.T, ctx context.Context, conn *websocket.Conn, msgType, reqID string, payload any) {
	t.Helper()
	env, err := protocol.NewEnvelope(msgType, reqID, payload)
	if err != nil {
		t.Fatalf("new envelope %s: %v", msgType, err)
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Fatalf("write ws %s: %v", msgType, err)
	}
}

func readEnvOfType(t *testing.T, ctx context.Context, conn *websocket.Conn, wantType string) protocol.Envelope {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		rctx, cancel := context.WithDeadline(ctx, deadline)
		_, raw, err := conn.Read(rctx)
		cancel()
		if err != nil {
			t.Fatalf("read ws waiting for %s: %v", wantType, err)
		}
		var env protocol.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("unmarshal env: %v", err)
		}
		if env.Type == wantType {
			return env
		}
	}
	t.Fatalf("timed out waiting for message type %s", wantType)
	return protocol.Envelope{}
}

func TestHubAuthConfigSyncBatchDedupTraceAndMetrics(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	geoRes, err := geo.NewResolver(t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("new geo resolver: %v", err)
	}
	defer geoRes.Close()

	var alertMu sync.Mutex
	var emittedAlerts []model.AlertEvent
	eng := alert.NewEngine(st, func(ev model.AlertEvent) {
		alertMu.Lock()
		emittedAlerts = append(emittedAlerts, ev)
		alertMu.Unlock()
	})
	eng.SetSyncDispatch(true)

	h := New(st, geoRes, eng)
	client, cleanup := startInMemHubServer(t, h)
	defer cleanup()

	// Seed server, alert rules, and dual-role node.
	srv1, err := st.CreateServer(ctx, model.ServerTarget{
		Name:        "Cloudflare-DNS",
		Host:        "1.1.1.1",
		TCPPort:     443,
		EnableTCP:   true,
		EnableICMP:  true,
		EnableTrace: true,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}

	_, err = st.CreateAlertRule(ctx, model.AlertRule{
		Name:        "Outage Alert",
		RuleType:    model.AlertRuleOutage,
		Consecutive: 1,
		CooldownSec: 60,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create outage rule: %v", err)
	}
	_, err = st.CreateAlertRule(ctx, model.AlertRule{
		Name:        "High CPU",
		RuleType:    model.AlertRuleCPU,
		Threshold:   80,
		Consecutive: 1,
		CooldownSec: 60,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("create cpu rule: %v", err)
	}

	node, plainToken, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "HK-Both-01",
		Role:       model.RoleBoth,
		RegionCode: "HK",
		RegionName: "香港",
		Latitude:   22.32,
		Longitude:  114.17,
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	// 1. Reject bad token with 401.
	_, resp, err := websocket.Dial(ctx, "ws://inmem/ws/node", &websocket.DialOptions{
		HTTPClient: client,
		HTTPHeader: http.Header{"Authorization": []string{"Bearer invalid-token"}},
	})
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad token, got err=%v resp=%v", err, resp)
	}

	// Subscribe to SSE before node connects.
	sseSub := h.SubscribeSSE()
	defer h.UnsubscribeSSE(sseSub)

	// 2. Connect with valid Bearer token.
	conn, _, err := websocket.Dial(ctx, "ws://inmem/ws/node", &websocket.DialOptions{
		HTTPClient: client,
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + plainToken}},
	})
	if err != nil {
		t.Fatalf("dial with valid token: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")

	// Receive initial ConfigSync.
	cfgEnv := readEnvOfType(t, ctx, conn, protocol.MsgConfigSync)
	cfg1, err := protocol.DecodePayload[protocol.ConfigSync](cfgEnv)
	if err != nil {
		t.Fatalf("decode config sync: %v", err)
	}
	if len(cfg1.Targets) != 1 || cfg1.Targets[0].ID != srv1.ID {
		t.Fatalf("expected 1 target %s, got %+v", srv1.ID, cfg1.Targets)
	}

	// 3. Send Hello and expect Welcome + ConfigSync.
	sendEnv(t, ctx, conn, protocol.MsgHello, "hello-1", protocol.Hello{
		Version:  "1.0.0",
		Role:     model.RoleBoth,
		PublicIP: "203.218.1.2",
		Capabilities: model.NodeCapabilities{
			ICMPMode: "dgram",
			CanICMP:  true,
			CanTrace: true,
			CanHTTP:  true,
		},
		HostMeta: &model.HostMeta{
			Hostname: "hk-node-1",
			OS:       "linux",
			Arch:     "amd64",
			CPUCores: 4,
		},
	})
	welEnv := readEnvOfType(t, ctx, conn, protocol.MsgWelcome)
	wel, err := protocol.DecodePayload[protocol.Welcome](welEnv)
	if err != nil || wel.NodeID != node.ID {
		t.Fatalf("unexpected welcome: %+v err=%v", wel, err)
	}
	_ = readEnvOfType(t, ctx, conn, protocol.MsgConfigSync)

	if !h.IsNodeConnected(node.ID) {
		t.Fatalf("expected node %s to be connected", node.ID)
	}

	// 4. Add a second server and BroadcastConfig -> probe receives updated ConfigVersion and 2 targets.
	srv2, err := st.CreateServer(ctx, model.ServerTarget{
		Name:      "Google-DNS",
		Host:      "8.8.8.8",
		TCPPort:   53,
		EnableTCP: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("create server 2: %v", err)
	}
	if err := h.BroadcastConfig(ctx); err != nil {
		t.Fatalf("broadcast config: %v", err)
	}
	cfgEnv2 := readEnvOfType(t, ctx, conn, protocol.MsgConfigSync)
	cfg2, err := protocol.DecodePayload[protocol.ConfigSync](cfgEnv2)
	if err != nil || cfg2.ConfigVersion <= cfg1.ConfigVersion || len(cfg2.Targets) != 2 {
		t.Fatalf("unexpected updated config: %+v err=%v", cfg2, err)
	}

	// 5. Historical replayed outage batch -> accepted, persisted, ZERO outage alerts!
	histBatch := protocol.ProbeBatch{
		BatchID:    "batch-hist-001",
		Historical: true,
		Samples: []model.ProbeSample{
			{ServerID: srv1.ID, TsUnix: time.Now().UTC().Add(-20 * time.Minute).Unix(), Reachable: false, EffectiveLossPct: 100},
		},
	}
	sendEnv(t, ctx, conn, protocol.MsgProbeBatch, "req-h1", histBatch)
	ackEnv := readEnvOfType(t, ctx, conn, protocol.MsgBatchAck)
	ack, _ := protocol.DecodePayload[protocol.BatchAck](ackEnv)
	if !ack.Accepted || ack.Duplicate || ack.BatchID != "batch-hist-001" {
		t.Fatalf("unexpected hist ack: %+v", ack)
	}

	// Re-send same batch_id -> duplicate=true!
	sendEnv(t, ctx, conn, protocol.MsgProbeBatch, "req-h1-dup", histBatch)
	ackDupEnv := readEnvOfType(t, ctx, conn, protocol.MsgBatchAck)
	ackDup, _ := protocol.DecodePayload[protocol.BatchAck](ackDupEnv)
	if !ackDup.Accepted || !ackDup.Duplicate {
		t.Fatalf("expected duplicate ack, got %+v", ackDup)
	}

	alertMu.Lock()
	if len(emittedAlerts) != 0 {
		t.Fatalf("expected 0 alerts after historical replay, got %+v", emittedAlerts)
	}
	alertMu.Unlock()

	// 6. Realtime batch with unreachable sample + unenriched trace -> fires outage alert & enriches hops with GeoIP!
	rtBatch := protocol.ProbeBatch{
		BatchID:    "batch-rt-001",
		Historical: false,
		Samples: []model.ProbeSample{
			{ServerID: srv1.ID, TsUnix: time.Now().UTC().Unix(), Reachable: false, EffectiveLossPct: 100, ErrorMsg: "connect timeout"},
		},
		Traces: []model.TracerouteSnapshot{
			{
				ServerID:   srv2.ID,
				TsUnix:     time.Now().UTC().Unix(),
				ResolvedIP: "8.8.8.8",
				Hops: []model.RouteHop{
					{TTL: 1, IP: "10.0.0.1", RTTMs: 1.2},
					{TTL: 2, IP: "59.43.1.1", RTTMs: 18.5},
					{TTL: 3, IP: "8.8.8.8", RTTMs: 42.1},
				},
			},
		},
	}
	sendEnv(t, ctx, conn, protocol.MsgProbeBatch, "req-rt1", rtBatch)
	ackRTEnv := readEnvOfType(t, ctx, conn, protocol.MsgBatchAck)
	ackRT, _ := protocol.DecodePayload[protocol.BatchAck](ackRTEnv)
	if !ackRT.Accepted || ackRT.Duplicate {
		t.Fatalf("unexpected rt ack: %+v", ackRT)
	}

	// Check enriched trace persisted in DB.
	tr, err := st.GetLatestTraceroute(ctx, srv2.ID, node.ID)
	if err != nil {
		t.Fatalf("get latest traceroute: %v", err)
	}
	if tr.PrimaryCarrier != "CN2 GIA/GT" || tr.EntryCountry != "US" || tr.EntryCountryName != "美国" {
		t.Fatalf("expected GeoIP-enriched trace (CN2 GIA/GT, US/美国), got carrier=%q country=%q/%q", tr.PrimaryCarrier, tr.EntryCountry, tr.EntryCountryName)
	}

	// 7. Send HostMetric -> persisted + triggers high CPU alert.
	sendEnv(t, ctx, conn, protocol.MsgHostMetric, "hm-1", protocol.HostMetricMsg{
		Metric: model.HostMetric{
			CPUPct:    92.4,
			MemUsed:   2048,
			MemTotal:  4096,
			DiskUsed:  10000,
			DiskTotal: 50000,
			NetRxBps:  125000,
			NetTxBps:  64000,
		},
	})
	// Wait briefly for server goroutine to process host metric.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m, _ := st.GetLatestHostMetric(ctx, node.ID)
		if m != nil && m.CPUPct > 90 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	latestHM, err := st.GetLatestHostMetric(ctx, node.ID)
	if err != nil || latestHM == nil || latestHM.CPUPct < 90 {
		t.Fatalf("expected persisted host metric, got %+v err=%v", latestHM, err)
	}

	// 8. Dispatch on-demand RunTrace and verify probe receives RunTraceCmd and replies with TraceResultMsg.
	cmdID, dispatched := h.DispatchRunTrace(ctx, srv1, node.ID)
	if cmdID == "" || len(dispatched) != 1 || dispatched[0] != node.ID {
		t.Fatalf("unexpected dispatch result: cmd=%q dispatched=%v", cmdID, dispatched)
	}
	traceCmdEnv := readEnvOfType(t, ctx, conn, protocol.MsgRunTrace)
	traceCmd, err := protocol.DecodePayload[protocol.RunTraceCmd](traceCmdEnv)
	if err != nil || traceCmd.CommandID != cmdID || traceCmd.ServerID != srv1.ID {
		t.Fatalf("unexpected run_trace cmd: %+v err=%v", traceCmd, err)
	}
	sendEnv(t, ctx, conn, protocol.MsgTraceResult, cmdID, protocol.TraceResultMsg{
		CommandID: cmdID,
		Snapshot: model.TracerouteSnapshot{
			ServerID:   srv1.ID,
			ResolvedIP: "1.1.1.1",
			Hops: []model.RouteHop{
				{TTL: 1, IP: "1.1.1.1", RTTMs: 5.2},
			},
		},
	})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap, sErr := st.GetLatestTraceroute(ctx, srv1.ID, node.ID)
		if sErr == nil && snap != nil && snap.EntryCountry == "US" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap1, err := st.GetLatestTraceroute(ctx, srv1.ID, node.ID)
	if err != nil || snap1.EntryCountry != "US" {
		t.Fatalf("expected persisted on-demand trace for srv1, got %+v err=%v", snap1, err)
	}

	// Verify both outage and CPU alerts fired.
	alertMu.Lock()
	alertCount := len(emittedAlerts)
	alertMu.Unlock()
	if alertCount < 2 {
		t.Fatalf("expected at least 2 realtime alerts (outage + cpu), got %d", alertCount)
	}

	// Verify SSE subscriber received events.
	gotEvents := make(map[string]bool)
drainSSE:
	for {
		select {
		case msg := <-sseSub.Ch:
			gotEvents[msg.Event] = true
		default:
			break drainSSE
		}
	}
	for _, want := range []string{"node_status", "probe_update", "host_metric"} {
		if !gotEvents[want] {
			t.Errorf("expected SSE event %q, got %v", want, gotEvents)
		}
	}

	// 9. Dispatch remote uninstall command and verify UninstallAck roundtrip.
	uninstallDone := make(chan protocol.UninstallAck, 1)
	uninstallErrCh := make(chan error, 1)
	go func() {
		ack, dErr := h.DispatchUninstall(ctx, node.ID, true)
		uninstallDone <- ack
		uninstallErrCh <- dErr
	}()

	uEnv := readEnvOfType(t, ctx, conn, protocol.MsgUninstall)
	uCmd, err := protocol.DecodePayload[protocol.UninstallCmd](uEnv)
	if err != nil || uCmd.CommandID == "" || !uCmd.KeepData {
		t.Fatalf("unexpected uninstall cmd: %+v err=%v", uCmd, err)
	}
	sendEnv(t, ctx, conn, protocol.MsgUninstallAck, uCmd.CommandID, protocol.UninstallAck{
		CommandID:   uCmd.CommandID,
		Accepted:    true,
		InstallType: "systemd",
		Message:     "scheduled",
	})

	uAck := <-uninstallDone
	uErr := <-uninstallErrCh
	if uErr != nil || !uAck.Accepted || uAck.InstallType != "systemd" || uAck.NodeID != node.ID {
		t.Fatalf("unexpected uninstall ack: %+v err=%v", uAck, uErr)
	}

	// 10. Disconnect node from center and confirm DispatchUninstall reports ErrNodeNotConnected.
	h.DisconnectNode(node.ID)
	if h.IsNodeConnected(node.ID) {
		t.Fatalf("expected node %s to be disconnected", node.ID)
	}
	if _, offErr := h.DispatchUninstall(ctx, node.ID, false); !errors.Is(offErr, ErrNodeNotConnected) {
		t.Fatalf("expected ErrNodeNotConnected for offline node, got %v", offErr)
	}
}
