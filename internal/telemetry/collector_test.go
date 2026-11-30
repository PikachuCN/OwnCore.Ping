package telemetry

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestCollectorHostMetaAndSample(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c := NewCollector()

	meta, err := c.CollectHostMeta(ctx)
	if err != nil {
		t.Fatalf("CollectHostMeta failed: %v", err)
	}
	if meta.OS == "" {
		t.Fatalf("expected non-empty OS, got %+v", meta)
	}
	if meta.Arch == "" {
		t.Fatalf("expected non-empty Arch, got %+v", meta)
	}
	if meta.CPUCores <= 0 || meta.CPUThreads <= 0 {
		t.Fatalf("expected positive CPU counts, got cores=%d threads=%d", meta.CPUCores, meta.CPUThreads)
	}
	if meta.MemTotal == 0 {
		t.Logf("MemTotal reported 0 (may occur in restricted sandbox on %s)", runtime.GOOS)
	}

	// Small pause so delta counters have non-zero elapsed window.
	time.Sleep(80 * time.Millisecond)

	s1, err := c.Sample(ctx, "agent-1")
	if err != nil {
		t.Fatalf("Sample #1 failed: %v", err)
	}
	if s1.NodeID != "agent-1" {
		t.Fatalf("NodeID = %q, want agent-1", s1.NodeID)
	}
	if s1.TsUnix <= 0 || s1.Timestamp == "" {
		t.Fatalf("missing timestamp fields in sample: %+v", s1)
	}
	if s1.CPUPct < 0 || s1.CPUPct > 100 {
		t.Fatalf("CPUPct out of range [0,100]: %.2f", s1.CPUPct)
	}
	if s1.MemTotal > 0 && s1.MemUsed > s1.MemTotal {
		t.Fatalf("MemUsed %d > MemTotal %d", s1.MemUsed, s1.MemTotal)
	}
	if s1.DiskTotal > 0 && s1.DiskUsed > s1.DiskTotal {
		t.Fatalf("DiskUsed %d > DiskTotal %d", s1.DiskUsed, s1.DiskTotal)
	}

	time.Sleep(80 * time.Millisecond)
	s2, err := c.Sample(ctx, "agent-1")
	if err != nil {
		t.Fatalf("Sample #2 failed: %v", err)
	}
	if s2.TsUnix < s1.TsUnix {
		t.Fatalf("expected monotonic timestamps: %d < %d", s2.TsUnix, s1.TsUnix)
	}
}

func TestIsIgnoredInterface(t *testing.T) {
	ignored := []string{"lo", "lo0", "Loopback Pseudo-Interface 1", "veth1234", "docker0", "br-abcdef"}
	for _, name := range ignored {
		if !isIgnoredInterface(name) {
			t.Errorf("expected %q to be ignored", name)
		}
	}
	kept := []string{"eth0", "ens3", "enp0s3", "Ethernet", "WLAN"}
	for _, name := range kept {
		if isIgnoredInterface(name) {
			t.Errorf("expected %q NOT to be ignored", name)
		}
	}
}
