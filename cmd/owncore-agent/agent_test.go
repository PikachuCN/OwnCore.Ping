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
