package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"owncore.ping/internal/model"
	"owncore.ping/internal/protocol"
)

func TestNormalizeServerWSURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"http://127.0.0.1:8080", "ws://127.0.0.1:8080/ws/node"},
		{"https://monitor.example.com/", "wss://monitor.example.com/ws/node"},
		{"wss://monitor.example.com/ws/node", "wss://monitor.example.com/ws/node"},
		{"https://monitor.example.com/subpath", "wss://monitor.example.com/subpath/ws/node"},
		{"127.0.0.1:8080", "ws://127.0.0.1:8080/ws/node"},
	}
	for _, tc := range cases {
		got, err := normalizeServerWSURL(tc.in)
		if err != nil {
			t.Fatalf("normalizeServerWSURL(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("normalizeServerWSURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAgentWSProtocolAndSpoolReplay(t *testing.T) {
	// Probe target TCP listener
	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback listen blocked in sandbox: %v", err)
	}
	defer tcpLn.Close()
	go func() {
		for {
			c, aErr := tcpLn.Accept()
			if aErr != nil {
				return
			}
			_ = c.Close()
		}
	}()
	tcpPort := tcpLn.Addr().(*net.TCPAddr).Port
	if probeConn, dErr := net.DialTimeout("tcp", tcpLn.Addr().String(), 300*time.Millisecond); dErr != nil {
		msg := strings.ToLower(dErr.Error())
		if strings.Contains(msg, "access is denied") || strings.Contains(msg, "forbidden by its access permissions") || strings.Contains(msg, "permission denied") {
			t.Skipf("loopback dial blocked in sandbox: %v", dErr)
		}
		t.Fatalf("loopback dial failed: %v", dErr)
	} else {
		_ = probeConn.Close()
	}

	var (
		mu              sync.Mutex
		gotAuth         string
		gotHello        bool
		replayedBatches []protocol.ProbeBatch
		liveBatches     []protocol.ProbeBatch
		gotHostMetric   bool
	)
	doneCh := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = r.Header.Get("Authorization")
		mu.Unlock()

		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		ctx := r.Context()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var env protocol.Envelope
			if err := json.Unmarshal(data, &env); err != nil {
				return
			}

			switch env.Type {
			case protocol.MsgHello:
				mu.Lock()
				gotHello = true
				mu.Unlock()

				welcomeEnv, _ := protocol.NewEnvelope(protocol.MsgWelcome, "", protocol.Welcome{
					NodeID:        "node-test-1",
					NodeName:      "Test Probe",
					Role:          model.RoleBoth,
					RegionCode:    "HK",
					HeartbeatSec:  5,
					ConfigVersion: 1,
				})
				b, _ := json.Marshal(welcomeEnv)
				_ = conn.Write(ctx, websocket.MessageText, b)

				syncEnv, _ := protocol.NewEnvelope(protocol.MsgConfigSync, "", protocol.ConfigSync{
					ConfigVersion: 1,
					NodeID:        "node-test-1",
					Role:          model.RoleBoth,
					RegionCode:    "HK",
					Policy: protocol.ProbePolicy{
						MonitoringEnabled:     true,
						IntervalSec:           60,
						SamplesPerRound:       2,
						TimeoutSec:            2,
						RouteCheckEvery:       100,
						MaxTraceHops:          5,
						Concurrency:           2,
						HostMetricIntervalSec: 2,
					},
					Targets: []model.ServerTarget{
						{
							ID:        "srv-1",
							Name:      "Local TCP",
							Host:      "127.0.0.1",
							TCPPort:   tcpPort,
							EnableTCP: true,
							Enabled:   true,
						},
					},
				})
				sb, _ := json.Marshal(syncEnv)
				_ = conn.Write(ctx, websocket.MessageText, sb)

			case protocol.MsgProbeBatch:
				batch, err := protocol.DecodePayload[protocol.ProbeBatch](env)
				if err != nil {
					continue
				}
				ackEnv, _ := protocol.NewEnvelope(protocol.MsgBatchAck, env.RequestID, protocol.BatchAck{
					BatchID:  batch.BatchID,
					Accepted: true,
				})
				ab, _ := json.Marshal(ackEnv)
				_ = conn.Write(ctx, websocket.MessageText, ab)

				mu.Lock()
				if batch.Historical {
					replayedBatches = append(replayedBatches, batch)
				} else {
					liveBatches = append(liveBatches, batch)
				}
				ready := len(replayedBatches) >= 1 && len(liveBatches) >= 1 && gotHostMetric
				mu.Unlock()
				if ready {
					select {
					case doneCh <- struct{}{}:
					default:
					}
				}

			case protocol.MsgHostMetric:
				mu.Lock()
				gotHostMetric = true
				ready := len(replayedBatches) >= 1 && len(liveBatches) >= 1 && gotHostMetric
				mu.Unlock()
				if ready {
					select {
					case doneCh <- struct{}{}:
					default:
					}
				}
			}
		}
	}))
	defer srv.Close()

	runner, err := newAgentRunner(agentConfig{
		ServerURL:  srv.URL,
		Token:      "secret-token-123",
		Mode:       model.RoleBoth,
		SpoolDir:   t.TempDir(),
		SpoolMaxMB: 4,
	})
	if err != nil {
		t.Fatalf("newAgentRunner failed: %v", err)
	}
	defer runner.Close()

	// Pre-populate an offline spooled batch before connecting to verify ordered historical replay.
	offlineBatch := protocol.ProbeBatch{
		BatchID:     "offline-batch-001",
		NodeID:      "node-test-1",
		CreatedUnix: time.Now().Add(-time.Minute).Unix(),
		Samples: []model.ProbeSample{
			{ServerID: "srv-1", ProbeNodeID: "node-test-1", TsUnix: time.Now().Add(-time.Minute).Unix(), Reachable: true, EffectiveMs: 12.5},
		},
	}
	runner.enqueueBatchToSpool(offlineBatch)
	if runner.spool.PendingCount() != 1 {
		t.Fatalf("expected 1 pending spooled batch before connect, got %d", runner.spool.PendingCount())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	runDone := make(chan struct{})
	go func() {
		runner.Run(ctx)
		close(runDone)
	}()

	select {
	case <-doneCh:
		// Wait for the agent to receive and apply BatchAck for both replayed and live batches before shutting down.
		drainDeadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(drainDeadline) {
			runner.ackMu.Lock()
			pendingAcks := len(runner.ackWaiters)
			runner.ackMu.Unlock()
			if runner.spool.PendingCount() == 0 && pendingAcks == 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	case <-ctx.Done():
		t.Fatalf("timed out waiting for agent handshake, live batch, host metric, and spool replay")
	}
	<-runDone

	mu.Lock()
	defer mu.Unlock()
	if gotAuth != "Bearer secret-token-123" {
		t.Fatalf("Authorization = %q, want Bearer secret-token-123", gotAuth)
	}
	if !gotHello {
		t.Fatalf("expected hello frame")
	}
	if len(replayedBatches) != 1 || replayedBatches[0].BatchID != "offline-batch-001" || !replayedBatches[0].Historical {
		t.Fatalf("unexpected replayed batches: %+v", replayedBatches)
	}
	if len(liveBatches) < 1 || !liveBatches[0].Samples[0].Reachable {
		t.Fatalf("unexpected live batches: %+v", liveBatches)
	}
	if runner.spool.PendingCount() != 0 {
		t.Fatalf("expected spool drained to 0 after replay ack, got %d", runner.spool.PendingCount())
	}
}

func TestPreparePlatformUninstallRefusesManualTestBinary(t *testing.T) {
	ack, cleanup := preparePlatformUninstall(protocol.UninstallCmd{
		CommandID: "u-manual-1",
		KeepData:  false,
	})
	if ack.Accepted || cleanup != nil {
		t.Fatalf("expected test binary to refuse auto-uninstall, got ack=%+v cleanup!=nil:%v", ack, cleanup != nil)
	}
	if ack.InstallType == "" || ack.Error == "" {
		t.Fatalf("expected informative decline reason, got %+v", ack)
	}
}

type agentPipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newAgentPipeListener() *agentPipeListener {
	return &agentPipeListener{
		ch:     make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
}

func (l *agentPipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *agentPipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *agentPipeListener) Addr() net.Addr { return agentPipeAddr("inmem") }

func (l *agentPipeListener) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.ch <- c2:
		return c1, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = c1.Close()
		_ = c2.Close()
		return nil, ctx.Err()
	}
}

type agentPipeAddr string

func (a agentPipeAddr) Network() string { return "pipe" }
func (a agentPipeAddr) String() string  { return string(a) }

func TestAgentHandleUninstallSendsAckStopsAndRunsPostCleanup(t *testing.T) {
	ln := newAgentPipeListener()
	ackCh := make(chan protocol.UninstallAck, 2)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/node", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		ctx := r.Context()
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var env protocol.Envelope
			if json.Unmarshal(raw, &env) != nil {
				continue
			}
			if env.Type == protocol.MsgUninstallAck {
				if ack, dErr := protocol.DecodePayload[protocol.UninstallAck](env); dErr == nil {
					ackCh <- ack
				}
			}
		}
	})
	httpSrv := &http.Server{Handler: mux}
	go func() { _ = httpSrv.Serve(ln) }()
	defer func() {
		_ = httpSrv.Close()
		_ = ln.Close()
	}()

	httpClient := &http.Client{
		Transport: &http.Transport{DialContext: ln.DialContext},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientConn, _, err := websocket.Dial(ctx, "ws://inmem/ws/node", &websocket.DialOptions{
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatalf("dial inmem ws: %v", err)
	}
	defer clientConn.Close(websocket.StatusNormalClosure, "")

	runner, err := newAgentRunner(agentConfig{
		ServerURL:  "ws://inmem/ws/node",
		Token:      "tok-uninstall",
		Mode:       model.RoleAgent,
		SpoolDir:   t.TempDir(),
		SpoolMaxMB: 4,
		PublicIP:   "1.1.1.1",
	})
	if err != nil {
		t.Fatalf("newAgentRunner: %v", err)
	}
	defer runner.Close()
	runner.nodeID = "node-uninstall-1"

	stoppedCh := make(chan struct{})
	runner.setRunCancel(func() {
		select {
		case <-stoppedCh:
		default:
			close(stoppedCh)
		}
	})

	cleanupRan := false
	runner.uninstallFn = func(cmd protocol.UninstallCmd) (protocol.UninstallAck, func()) {
		return protocol.UninstallAck{
				CommandID:   cmd.CommandID,
				Accepted:    true,
				InstallType: "systemd",
				Message:     "mock scheduled",
			}, func() {
				cleanupRan = true
			}
	}

	sess := &wsSession{conn: clientConn}
	env, err := protocol.NewEnvelope(protocol.MsgUninstall, "cmd-u-1", protocol.UninstallCmd{
		CommandID: "cmd-u-1",
		KeepData:  true,
	})
	if err != nil {
		t.Fatalf("new envelope: %v", err)
	}
	runner.handleEnvelope(ctx, sess, env)

	select {
	case ack := <-ackCh:
		if !ack.Accepted || ack.CommandID != "cmd-u-1" || ack.NodeID != "node-uninstall-1" || ack.InstallType != "systemd" {
			t.Fatalf("unexpected ack: %+v", ack)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for uninstall_ack")
	}

	select {
	case <-stoppedCh:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for runner stop after uninstall acceptance")
	}

	if !runner.isUninstalling() {
		t.Fatalf("expected runner.isUninstalling() == true")
	}
	runner.RunPostStopUninstall()
	if !cleanupRan {
		t.Fatalf("expected post-stop uninstall cleanup function to execute")
	}
}
