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
