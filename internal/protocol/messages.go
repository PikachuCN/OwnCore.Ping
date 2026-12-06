package protocol

import (
	"encoding/json"
	"fmt"
	"time"

	"owncore.ping/internal/model"
)

// WebSocket message type constants for Center <-> Probe/Agent communication.
const (
	MsgHello       = "hello"
	MsgWelcome     = "welcome"
	MsgHeartbeat   = "heartbeat"
	MsgConfigSync  = "config_sync"
	MsgProbeBatch  = "probe_batch"
	MsgBatchAck    = "batch_ack"
	MsgHostMetric  = "host_metric"
	MsgRunTrace     = "run_trace"
	MsgTraceResult  = "trace_result"
	MsgUninstall    = "uninstall"
	MsgUninstallAck = "uninstall_ack"
	MsgPing         = "ping"
	MsgPong         = "pong"
	MsgError        = "error"
)

// Envelope wraps every JSON-over-WebSocket frame exchanged between Center and nodes.
type Envelope struct {
	Type      string          `json:"type"`
	RequestID string          `json:"requestId,omitempty"`
	Timestamp int64           `json:"timestamp"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// NewEnvelope marshals payload into an Envelope stamped with the current UTC unix time.
func NewEnvelope(msgType, requestID string, payload any) (Envelope, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return Envelope{}, fmt.Errorf("marshal payload for %s: %w", msgType, err)
		}
		raw = b
	}
	return Envelope{
		Type:      msgType,
		RequestID: requestID,
		Timestamp: time.Now().UTC().Unix(),
		Payload:   raw,
	}, nil
}

// DecodePayload unmarshals an Envelope payload into the target typed struct.
func DecodePayload[T any](env Envelope) (T, error) {
	var zero T
	if len(env.Payload) == 0 {
		return zero, fmt.Errorf("empty payload for message type %s", env.Type)
	}
	var out T
	if err := json.Unmarshal(env.Payload, &out); err != nil {
		return zero, fmt.Errorf("unmarshal payload for %s: %w", env.Type, err)
	}
	return out, nil
}

// Hello is sent by a Probe/Agent immediately after establishing the WebSocket connection.
type Hello struct {
	Version      string                 `json:"version"`
	Role         string                 `json:"role"` // "probe", "agent", "both"
	Capabilities model.NodeCapabilities `json:"capabilities"`
	HostMeta     *model.HostMeta        `json:"hostMeta,omitempty"`
	PublicIP     string                 `json:"publicIp,omitempty"`
}

// Welcome is sent by Center in response to Hello after authenticating the node token.
type Welcome struct {
	NodeID        string  `json:"nodeId"`
	NodeName      string  `json:"nodeName"`
	Role          string  `json:"role"`
	RegionCode    string  `json:"regionCode,omitempty"`
	RegionName    string  `json:"regionName,omitempty"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
	ServerTime    int64   `json:"serverTime"`
	ConfigVersion int64   `json:"configVersion"`
	HeartbeatSec  int     `json:"heartbeatSec"`
}

// Heartbeat is sent periodically by a Probe/Agent to maintain liveness and report spool depth.
type Heartbeat struct {
	NodeID       string                  `json:"nodeId,omitempty"`
	Timestamp    int64                   `json:"timestamp"`
	SpoolPending int                     `json:"spoolPending"`
	SpoolBytes   int64                   `json:"spoolBytes"`
	Capabilities *model.NodeCapabilities `json:"capabilities,omitempty"`
	PublicIP     string                  `json:"publicIp,omitempty"`
}

// ProbePolicy defines live probing cadence and limits pushed from Center to Probe nodes.
type ProbePolicy struct {
	MonitoringEnabled     bool `json:"monitoringEnabled"`
	IntervalSec           int  `json:"intervalSec"`
	SamplesPerRound       int  `json:"samplesPerRound"`
	TimeoutSec            int  `json:"timeoutSec"`
	RouteCheckEvery       int  `json:"routeCheckEvery"`
	MaxTraceHops          int  `json:"maxTraceHops"`
	Concurrency           int  `json:"concurrency"`
	HostMetricIntervalSec int  `json:"hostMetricIntervalSec"`
}

// ConfigSync pushes the latest authoritative target list and policy from Center to a node.
type ConfigSync struct {
	ConfigVersion int64                `json:"configVersion"`
	NodeID        string               `json:"nodeId"`
	Role          string               `json:"role"`
	RegionCode    string               `json:"regionCode,omitempty"`
	RegionName    string               `json:"regionName,omitempty"`
	Policy        ProbePolicy          `json:"policy"`
	Targets       []model.ServerTarget `json:"targets"`
}

// ProbeBatch carries one round (or offline-spooled replay batch) of samples and traces from a Probe.
type ProbeBatch struct {
	BatchID     string                     `json:"batchId"`
	NodeID      string                     `json:"nodeId,omitempty"`
	Historical  bool                       `json:"historical,omitempty"`
	CreatedUnix int64                      `json:"createdUnix"`
	Samples     []model.ProbeSample        `json:"samples,omitempty"`
	Traces      []model.TracerouteSnapshot `json:"traces,omitempty"`
}

// BatchAck acknowledges idempotent ingestion of a ProbeBatch so the Probe can advance its spool.
type BatchAck struct {
	BatchID   string `json:"batchId"`
	Accepted  bool   `json:"accepted"`
	Duplicate bool   `json:"duplicate,omitempty"`
	Error     string `json:"error,omitempty"`
}

// HostMetricMsg carries a live host telemetry sample from an Agent or Both node.
type HostMetricMsg struct {
	NodeID string           `json:"nodeId,omitempty"`
	Metric model.HostMetric `json:"metric"`
}

// RunTraceCmd requests an immediate on-demand traceroute from a connected Probe to a target server.
type RunTraceCmd struct {
	CommandID  string `json:"commandId"`
	ServerID   string `json:"serverId"`
	Host       string `json:"host"`
	TCPPort    int    `json:"tcpPort,omitempty"`
	MaxHops    int    `json:"maxHops,omitempty"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
}

// TraceResultMsg returns the outcome of an on-demand RunTraceCmd to Center.
type TraceResultMsg struct {
	CommandID string                   `json:"commandId"`
	NodeID    string                   `json:"nodeId,omitempty"`
	Snapshot  model.TracerouteSnapshot `json:"snapshot"`
	Error     string                   `json:"error,omitempty"`
}

// UninstallCmd requests an online Probe/Agent to cleanly stop and remove its standard installation.
type UninstallCmd struct {
	CommandID string `json:"commandId"`
	KeepData  bool   `json:"keepData,omitempty"`
}

// UninstallAck reports whether the Probe/Agent accepted and scheduled local self-uninstall.
type UninstallAck struct {
	CommandID   string `json:"commandId"`
	NodeID      string `json:"nodeId,omitempty"`
	Accepted    bool   `json:"accepted"`
	InstallType string `json:"installType,omitempty"` // "systemd", "windows_task", "docker", "manual", "unsupported"
	Message     string `json:"message,omitempty"`
	Error       string `json:"error,omitempty"`
}

// ErrorMsg carries protocol-level error feedback over WebSocket.
type ErrorMsg struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
