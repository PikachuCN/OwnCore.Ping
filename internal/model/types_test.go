package model

import "testing"

func TestDefaultSystemSettings(t *testing.T) {
	def := DefaultSystemSettings()
	if !def.GuestPrivacyMode {
		t.Fatalf("expected DefaultSystemSettings().GuestPrivacyMode to be true by default")
	}
	if def.RequireLogin {
		t.Fatalf("expected DefaultSystemSettings().RequireLogin to be false by default")
	}
}

func TestSystemSettingsNormalize(t *testing.T) {
	s := (SystemSettings{
		CenterRegionCode:      " hk ",
		ProbeIntervalSec:      1,
		SamplesPerRound:       0,
		TimeoutSec:            999,
		RouteCheckEvery:       0,
		MaxTraceHops:          2,
		Concurrency:           999,
		HostMetricIntervalSec: 0,
		RawRetentionHours:     0,
		Rollup5mRetentionDays: 0,
		Rollup1hRetentionDays: 0,
	}).Normalize()

	if s.SiteName != "OwnCore.Ping" {
		t.Fatalf("expected default SiteName, got %q", s.SiteName)
	}
	if s.CenterRegionCode != "HK" {
		t.Fatalf("expected uppercased HK, got %q", s.CenterRegionCode)
	}
	if s.ProbeIntervalSec != 5 {
		t.Fatalf("expected clamped ProbeIntervalSec=5, got %d", s.ProbeIntervalSec)
	}
	if s.TimeoutSec != 30 {
		t.Fatalf("expected clamped TimeoutSec=30, got %d", s.TimeoutSec)
	}
	if s.Concurrency != 64 {
		t.Fatalf("expected clamped Concurrency=64, got %d", s.Concurrency)
	}
	if s.RawRetentionHours != 48 || s.Rollup5mRetentionDays != 14 || s.Rollup1hRetentionDays != 90 {
		t.Fatalf("unexpected retention defaults: %+v", s)
	}
}

func TestScoreStability(t *testing.T) {
	score, grade := ScoreStability(100, 28, 2, 0, 0, 0)
	if score < 95 || grade != GradeExcellent {
		t.Fatalf("expected excellent score >=95, got %.1f (%s)", score, grade)
	}

	scoreZero, gradeZero := ScoreStability(0, 0, 0, 100, 0, 0)
	if scoreZero != 0 || gradeZero != GradePoor {
		t.Fatalf("expected 0/poor on 0%% uptime, got %.1f (%s)", scoreZero, gradeZero)
	}

	scoreDegraded, gradeDegraded := ScoreStability(92, 220, 45, 8, 2, 1)
	if scoreDegraded >= score || gradeDegraded == GradeExcellent {
		t.Fatalf("expected degraded score < %.1f, got %.1f (%s)", score, scoreDegraded, gradeDegraded)
	}
}

func TestMonitorNodeRoleHelpers(t *testing.T) {
	cases := []struct {
		role   string
		probe  bool
		metric bool
	}{
		{RoleCenter, true, false},
		{RoleProbe, true, false},
		{RoleAgent, false, true},
		{RoleBoth, true, true},
	}
	for _, tc := range cases {
		n := MonitorNode{Role: tc.role}
		if n.CanRunProbes() != tc.probe || n.CanReportHostMetrics() != tc.metric {
			t.Fatalf("role %s: got probe=%v metric=%v, want %v/%v", tc.role, n.CanRunProbes(), n.CanReportHostMetrics(), tc.probe, tc.metric)
		}
	}
}
