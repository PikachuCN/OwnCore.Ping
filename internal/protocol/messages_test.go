package protocol

import (
	"encoding/json"
	"testing"

	"owncore.ping/internal/model"
)

func TestEnvelopeRoundTrip(t *testing.T) {
	batch := ProbeBatch{
		BatchID:     "batch-001",
		NodeID:      "probe-hk",
		Historical:  true,
		CreatedUnix: 1730000000,
		Samples: []model.ProbeSample{
			{
				ServerID:    "srv-1",
				ProbeNodeID: "probe-hk",
				TsUnix:      1730000000,
				TCPAvgMs:    32.5,
				EffectiveMs: 32.5,
				Reachable:   true,
			},
		},
	}

	env, err := NewEnvelope(MsgProbeBatch, "req-42", batch)
	if err != nil {
		t.Fatalf("NewEnvelope failed: %v", err)
	}
	if env.Type != MsgProbeBatch || env.RequestID != "req-42" || env.Timestamp == 0 {
		t.Fatalf("unexpected envelope header: %+v", env)
	}

	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope failed: %v", err)
	}

	var decodedEnv Envelope
	if err := json.Unmarshal(raw, &decodedEnv); err != nil {
		t.Fatalf("unmarshal envelope failed: %v", err)
	}

	decodedBatch, err := DecodePayload[ProbeBatch](decodedEnv)
	if err != nil {
		t.Fatalf("DecodePayload failed: %v", err)
	}
	if decodedBatch.BatchID != "batch-001" || !decodedBatch.Historical || len(decodedBatch.Samples) != 1 {
		t.Fatalf("decoded batch mismatch: %+v", decodedBatch)
	}
}

func TestUninstallEnvelopeRoundTrip(t *testing.T) {
	cmdEnv, err := NewEnvelope(MsgUninstall, "u-1", UninstallCmd{
		CommandID: "u-1",
		KeepData:  true,
	})
	if err != nil {
		t.Fatalf("NewEnvelope uninstall failed: %v", err)
	}
	cmd, err := DecodePayload[UninstallCmd](cmdEnv)
	if err != nil {
		t.Fatalf("DecodePayload UninstallCmd failed: %v", err)
	}
	if cmd.CommandID != "u-1" || !cmd.KeepData {
		t.Fatalf("unexpected UninstallCmd: %+v", cmd)
	}

	ackEnv, err := NewEnvelope(MsgUninstallAck, "u-1", UninstallAck{
		CommandID:   "u-1",
		NodeID:      "node-1",
		Accepted:    true,
		InstallType: "systemd",
		Message:     "scheduled",
	})
	if err != nil {
		t.Fatalf("NewEnvelope uninstall_ack failed: %v", err)
	}
	ack, err := DecodePayload[UninstallAck](ackEnv)
	if err != nil {
		t.Fatalf("DecodePayload UninstallAck failed: %v", err)
	}
	if ack.CommandID != "u-1" || !ack.Accepted || ack.InstallType != "systemd" {
		t.Fatalf("unexpected UninstallAck: %+v", ack)
	}
}
