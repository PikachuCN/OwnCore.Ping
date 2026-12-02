package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"owncore.ping/internal/model"
	"owncore.ping/internal/store"
)

func TestHiddenServerStorePersistenceScopeAndProbeList(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	exclusiveAgent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "Exclusive-Hidden-Agent",
		Role: model.RoleAgent,
	})
	if err != nil {
		t.Fatalf("create exclusiveAgent: %v", err)
	}
	sharedAgent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "Shared-Agent",
		Role: model.RoleAgent,
	})
	if err != nil {
		t.Fatalf("create sharedAgent: %v", err)
	}
	publicAgent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "Public-Only-Agent",
		Role: model.RoleAgent,
	})
	if err != nil {
		t.Fatalf("create publicAgent: %v", err)
	}
	unboundAgent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "Unbound-Agent",
		Role: model.RoleAgent,
	})
	if err != nil {
		t.Fatalf("create unboundAgent: %v", err)
	}

	pubSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "Public-Node",
		Host:         "pub.example.test",
		TCPPort:      443,
		EnableTCP:    true,
		BoundAgentID: sharedAgent.ID,
		Enabled:      true,
		Hidden:       false,
	})
	if err != nil {
		t.Fatalf("create pubSrv: %v", err)
	}
	pubSrv2, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "Public-Node-2",
		Host:         "pub2.example.test",
		TCPPort:      443,
		EnableTCP:    true,
		BoundAgentID: publicAgent.ID,
		Enabled:      true,
		Hidden:       false,
	})
	if err != nil {
		t.Fatalf("create pubSrv2: %v", err)
	}

	batchCreated, err := st.CreateServersBatch(ctx, []model.ServerTarget{
		{
			Name:         "Hidden-Enabled",
			Host:         "hid1.secret.test",
			TCPPort:      443,
			EnableTCP:    true,
			BoundAgentID: exclusiveAgent.ID,
			Enabled:      true,
			Hidden:       true,
		},
		{
			Name:         "Hidden-Shared",
			Host:         "hid2.secret.test",
			TCPPort:      443,
			EnableTCP:    true,
			BoundAgentID: sharedAgent.ID,
			Enabled:      true,
			Hidden:       true,
		},
		{
			Name:      "Hidden-Disabled",
			Host:      "hid3.secret.test",
			TCPPort:   443,
			EnableTCP: true,
			Enabled:   false,
			Hidden:    true,
		},
	})
	if err != nil || len(batchCreated) != 3 {
		t.Fatalf("CreateServersBatch failed: len=%d err=%v", len(batchCreated), err)
	}
	hidEnabled := batchCreated[0]
	hidShared := batchCreated[1]
	hidDisabled := batchCreated[2]

	// Verify GetServer & ListServers read Hidden accurately.
	gotHid, err := st.GetServer(ctx, hidEnabled.ID)
	if err != nil || !gotHid.Hidden {
		t.Fatalf("expected hidEnabled.Hidden=true, got %+v err=%v", gotHid, err)
	}
	gotPub, err := st.GetServer(ctx, pubSrv.ID)
	if err != nil || gotPub.Hidden {
		t.Fatalf("expected pubSrv.Hidden=false, got %+v err=%v", gotPub, err)
	}

	// ListServersForProbe MUST still include ALL enabled servers (including hidden) so 7x24 probing continues unaffected!
	probeTargets, err := st.ListServersForProbe(ctx, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("ListServersForProbe: %v", err)
	}
	foundProbeIDs := make(map[string]bool, len(probeTargets))
	for _, srv := range probeTargets {
		foundProbeIDs[srv.ID] = true
	}
	for _, wantID := range []string{pubSrv.ID, pubSrv2.ID, hidEnabled.ID, hidShared.ID} {
		if !foundProbeIDs[wantID] {
			t.Errorf("ListServersForProbe missing enabled server %s (hidden servers must still be probed)", wantID)
		}
	}
	if foundProbeIDs[hidDisabled.ID] {
		t.Errorf("ListServersForProbe should exclude disabled server %s", hidDisabled.ID)
	}

	// Verify ListHiddenAccessScope rules.
	hiddenServers, hiddenAgents, err := st.ListHiddenAccessScope(ctx)
	if err != nil {
		t.Fatalf("ListHiddenAccessScope: %v", err)
	}
	if len(hiddenServers) != 3 {
		t.Fatalf("expected 3 hidden servers, got %d: %v", len(hiddenServers), hiddenServers)
	}
	for _, id := range []string{hidEnabled.ID, hidShared.ID, hidDisabled.ID} {
		if _, ok := hiddenServers[id]; !ok {
			t.Errorf("expected %s in hiddenServerIDs", id)
		}
	}
	if _, ok := hiddenServers[pubSrv.ID]; ok {
		t.Errorf("public server %s must not be in hiddenServerIDs", pubSrv.ID)
	}

	if len(hiddenAgents) != 1 {
		t.Fatalf("expected exactly 1 hidden agent (exclusiveAgent), got %d: %v", len(hiddenAgents), hiddenAgents)
	}
	if _, ok := hiddenAgents[exclusiveAgent.ID]; !ok {
		t.Errorf("expected exclusiveAgent %s in hiddenAgentIDs", exclusiveAgent.ID)
	}
	for _, visibleAgentID := range []string{sharedAgent.ID, publicAgent.ID, unboundAgent.ID} {
		if _, ok := hiddenAgents[visibleAgentID]; ok {
			t.Errorf("agent %s must NOT be in hiddenAgentIDs", visibleAgentID)
		}
	}

	// UpdateServer toggling Hidden from true -> false frees both server and exclusiveAgent.
	hidEnabled.Hidden = false
	updated, err := st.UpdateServer(ctx, hidEnabled)
	if err != nil || updated.Hidden {
		t.Fatalf("UpdateServer unhide failed: %+v err=%v", updated, err)
	}
	hiddenServersAfter, hiddenAgentsAfter, err := st.ListHiddenAccessScope(ctx)
	if err != nil {
		t.Fatalf("ListHiddenAccessScope after unhide: %v", err)
	}
	if _, ok := hiddenServersAfter[hidEnabled.ID]; ok {
		t.Errorf("expected unhidden server %s removed from hiddenServerIDs", hidEnabled.ID)
	}
	if _, ok := hiddenAgentsAfter[exclusiveAgent.ID]; ok {
		t.Errorf("expected exclusiveAgent %s removed from hiddenAgentIDs after server unhidden", exclusiveAgent.ID)
	}
}

func TestHiddenServerZeroLeakageAcrossAllPublicEndpoints(t *testing.T) {
	ctx := context.Background()
	srv, st, adminPass, _ := newTestServerWithScheduler(t)
	h := srv.Handler()
	adminCookie := loginAdmin(t, h, adminPass)

	// Create probes and agents.
	hiddenOnlyProbe, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "Probe-Dedicated-SG",
		Role:       model.RoleProbe,
		RegionCode: "SG",
		RegionName: "新加坡",
		Latitude:   1.35,
		Longitude:  103.82,
	})
	if err != nil {
		t.Fatalf("create hiddenOnlyProbe: %v", err)
	}
	hiddenAgent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "Secret-Vault-Agent-Node",
		Role:       model.RoleAgent,
		RegionCode: "CH",
		RegionName: "瑞士",
	})
	if err != nil {
		t.Fatalf("create hiddenAgent: %v", err)
	}
	sharedAgent, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name:       "Shared-Public-Agent-Node",
		Role:       model.RoleAgent,
		RegionCode: "JP",
		RegionName: "日本",
	})
	if err != nil {
		t.Fatalf("create sharedAgent: %v", err)
	}

	now := time.Now().UTC()
	nowUnix := now.Unix()
	_ = st.UpdateNodeHeartbeat(ctx, hiddenOnlyProbe.ID, model.NodeStatusOnline, "1.0.0", "203.0.113.88", nil, nil, nowUnix)
	_ = st.UpdateNodeHeartbeat(ctx, hiddenAgent.ID, model.NodeStatusOnline, "1.0.0", "198.51.100.99", nil, &model.HostMeta{
		Hostname: "vault-host.classified.internal",
		OS:       "linux",
	}, nowUnix)
	_ = st.UpdateNodeHeartbeat(ctx, sharedAgent.ID, model.NodeStatusOnline, "1.0.0", "203.0.113.55", nil, &model.HostMeta{
		Hostname: "shared-host.public.example",
		OS:       "linux",
	}, nowUnix)

	_ = st.InsertHostMetric(ctx, model.HostMetric{
		NodeID:    hiddenAgent.ID,
		TsUnix:    nowUnix - 30,
		CPUPct:    87.6,
		MemUsed:   6144,
		MemTotal:  8192,
		DiskUsed:  40000,
		DiskTotal: 50000,
	})
	_ = st.InsertHostMetric(ctx, model.HostMetric{
		NodeID:    sharedAgent.ID,
		TsUnix:    nowUnix - 30,
		CPUPct:    14.2,
		MemUsed:   1024,
		MemTotal:  8192,
		DiskUsed:  10000,
		DiskTotal: 50000,
	})

	// Create 1 public server + 2 hidden servers (one bound to exclusive hiddenAgent, one sharing sharedAgent).
	publicSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "Public-Tokyo-Edge",
		GroupName:    "PublicGrp",
		Host:         "pub-tyo.public.example",
		TCPPort:      443,
		EnableTCP:    true,
		EnableICMP:   true,
		EnableTrace:  true,
		ProbeNodeIDs: []string{model.DefaultCenterNodeID},
		BoundAgentID: sharedAgent.ID,
		Enabled:      true,
		Hidden:       false,
	})
	if err != nil {
		t.Fatalf("create publicSrv: %v", err)
	}
	hiddenSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "Secret-Vault-Core",
		GroupName:    "SecretGrp",
		Host:         "vault-99.classified.internal",
		TCPPort:      9443,
		HTTPURL:      "https://vault-99.classified.internal:9443/secret",
		EnableTCP:    true,
		EnableICMP:   true,
		EnableTrace:  true,
		EnableHTTP:   true,
		ProbeNodeIDs: []string{model.DefaultCenterNodeID, hiddenOnlyProbe.ID},
		BoundAgentID: hiddenAgent.ID,
		Enabled:      true,
		Hidden:       true,
	})
	if err != nil {
		t.Fatalf("create hiddenSrv: %v", err)
	}
	hiddenSharedSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name:         "Secret-Shared-App",
		GroupName:    "SecretOnlyGrp2",
		Host:         "app-hidden.classified.internal",
		TCPPort:      8443,
		EnableTCP:    true,
		ProbeNodeIDs: []string{model.DefaultCenterNodeID},
		BoundAgentID: sharedAgent.ID,
		Enabled:      true,
		Hidden:       true,
	})
	if err != nil {
		t.Fatalf("create hiddenSharedSrv: %v", err)
	}

	// Seed probe samples for yesterday's off-peak (03:00 CST) & evening-peak (21:00 CST) + current live round.
	loc, _ := store.LoadReportLocation("Asia/Shanghai")
	reportDate := now.In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	dayStart, _ := time.ParseInLocation("2006-01-02", reportDate, loc)
	offPeakTs := dayStart.Add(3 * time.Hour).UTC().Unix()
	eveningTs := dayStart.Add(21 * time.Hour).UTC().Unix()

	samples := []model.ProbeSample{
		// Public server: low stable latency (~25ms off-peak, ~45ms evening, ~24ms now).
		{ServerID: publicSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: offPeakTs, ResolvedIP: "203.0.113.10", TCPAvgMs: 25, EffectiveMs: 25, Reachable: true},
		{ServerID: publicSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: eveningTs, ResolvedIP: "203.0.113.10", TCPAvgMs: 45, EffectiveMs: 45, Reachable: true},
		{ServerID: publicSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 60, ResolvedIP: "203.0.113.10", TCPAvgMs: 24, EffectiveMs: 24, Reachable: true},
		// Hidden server: huge evening degradation (50ms -> 380ms + 5% loss) and high current latency (320ms).
		{ServerID: hiddenSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: offPeakTs, ResolvedIP: "198.51.100.77", TCPAvgMs: 50, EffectiveMs: 50, Reachable: true},
		{ServerID: hiddenSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: eveningTs, ResolvedIP: "198.51.100.77", TCPAvgMs: 380, EffectiveMs: 380, EffectiveLossPct: 5.0, Reachable: true},
		{ServerID: hiddenSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 60, ResolvedIP: "198.51.100.77", TCPAvgMs: 320, EffectiveMs: 320, Reachable: true},
		// Dedicated probe -> hidden server ONLY (for hidden-only archive).
		{ServerID: hiddenSrv.ID, ProbeNodeID: hiddenOnlyProbe.ID, TsUnix: offPeakTs, ResolvedIP: "198.51.100.77", TCPAvgMs: 60, EffectiveMs: 60, Reachable: true},
		{ServerID: hiddenSrv.ID, ProbeNodeID: hiddenOnlyProbe.ID, TsUnix: eveningTs, ResolvedIP: "198.51.100.77", TCPAvgMs: 410, EffectiveMs: 410, Reachable: true},
		// Second hidden server (sharing sharedAgent).
		{ServerID: hiddenSharedSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: offPeakTs, ResolvedIP: "198.51.100.88", TCPAvgMs: 70, EffectiveMs: 70, Reachable: true},
		{ServerID: hiddenSharedSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: eveningTs, ResolvedIP: "198.51.100.88", TCPAvgMs: 260, EffectiveMs: 260, Reachable: true},
		{ServerID: hiddenSharedSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 60, ResolvedIP: "198.51.100.88", TCPAvgMs: 210, EffectiveMs: 210, Reachable: true},
	}
	traces := []model.TracerouteSnapshot{
		{
			ServerID: publicSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 60,
			ResolvedIP: "203.0.113.10", EntryCountry: "JP", EntryCountryName: "日本", PrimaryCarrier: "NTT",
			CountryPath: []string{"CN", "JP"}, HopCount: 4,
		},
		{
			ServerID: hiddenSrv.ID, ProbeNodeID: model.DefaultCenterNodeID, TsUnix: nowUnix - 60,
			ResolvedIP: "198.51.100.77", EntryCountry: "CH", EntryCountryName: "瑞士", PrimaryCarrier: "Swisscom",
			CountryPath: []string{"CN", "DE", "CH"}, HopCount: 8, IsDetour: true, DetourReason: "经德国绕路 vault-99.classified.internal",
		},
	}
	if _, _, err := st.IngestProbeBatch(ctx, model.DefaultCenterNodeID, "batch-hidden-test-1", samples, traces); err != nil {
		t.Fatalf("IngestProbeBatch: %v", err)
	}

	// Seed alert events for publicSrv, hiddenSrv, hiddenAgent, and sharedAgent.
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID: publicSrv.ID, TargetName: publicSrv.Name, ProbeNodeID: model.DefaultCenterNodeID,
		EventType: model.AlertRuleLatency, Severity: model.SeverityWarn, Title: "Public-Alert-OK", Detail: "公开节点测试告警", TsUnix: nowUnix - 20,
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID: hiddenSrv.ID, TargetName: hiddenSrv.Name, ProbeNodeID: model.DefaultCenterNodeID,
		EventType: model.AlertRuleOutage, Severity: model.SeverityCritical, Title: "Hidden-Server-Alert-SECRET", Detail: "隐藏目标 Secret-Vault-Core 宕机", TsUnix: nowUnix - 15,
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID: hiddenAgent.ID, TargetName: hiddenAgent.Name,
		EventType: model.AlertRuleCPU, Severity: model.SeverityCritical, Title: "Hidden-Agent-CPU-SECRET", Detail: "隐藏主机 Secret-Vault-Agent-Node CPU 过载", TsUnix: nowUnix - 12,
	})
	_, _ = st.InsertAlertEvent(ctx, model.AlertEvent{
		TargetID: sharedAgent.ID, TargetName: sharedAgent.Name,
		EventType: model.AlertRuleMem, Severity: model.SeverityWarn, Title: "Shared-Agent-Mem-OK", Detail: "共享主机内存波动", TsUnix: nowUnix - 10,
	})

	// Generate archived window reports:
	// 1. mixedArchive on probe="all" (contains publicSrv + hiddenSrv + hiddenSharedSrv; hiddenSrv is worst degraded!)
	// 2. hiddenOnlyArchive on probe=hiddenOnlyProbe.ID (contains ONLY hiddenSrv!)
	mixedArchive, _, err := st.GenerateAndSaveWindowReport(ctx, "win-evening-peak", reportDate, "all", model.WindowTriggerManual)
	if err != nil || mixedArchive == nil {
		t.Fatalf("generate mixedArchive: %v", err)
	}
	if mixedArchive.ServerCount != 3 || mixedArchive.WorstDegradedServerID != hiddenSrv.ID {
		t.Fatalf("expected mixedArchive to have 3 servers and worst=%s, got count=%d worst=%s", hiddenSrv.ID, mixedArchive.ServerCount, mixedArchive.WorstDegradedServerID)
	}
	hiddenOnlyArchive, _, err := st.GenerateAndSaveWindowReport(ctx, "win-evening-peak", reportDate, hiddenOnlyProbe.ID, model.WindowTriggerManual)
	if err != nil || hiddenOnlyArchive == nil {
		t.Fatalf("generate hiddenOnlyArchive: %v", err)
	}
	if hiddenOnlyArchive.ServerCount != 1 || len(hiddenOnlyArchive.Servers) != 1 || hiddenOnlyArchive.Servers[0].ServerID != hiddenSrv.ID {
		t.Fatalf("expected hiddenOnlyArchive to contain only hiddenSrv, got %+v", hiddenOnlyArchive.Servers)
	}

	// Forbidden secrets that MUST NEVER appear in any unauthenticated response (whether guest_privacy_mode is false or true!).
	forbidden := []string{
		hiddenSrv.ID,
		hiddenSrv.Name,
		hiddenSrv.Host,
		"198.51.100.77",
		"198.51.100.88",
		"198.51.100.99",
		"9443",
		hiddenSharedSrv.ID,
		hiddenSharedSrv.Name,
		hiddenSharedSrv.Host,
		"SecretGrp",
		"SecretOnlyGrp2",
		hiddenAgent.ID,
		hiddenAgent.Name,
		"vault-host.classified.internal",
		"Hidden-Server-Alert-SECRET",
		"Hidden-Agent-CPU-SECRET",
		hiddenOnlyArchive.ID,
	}

	assertZeroLeak := func(label, body string) {
		t.Helper()
		for _, tok := range forbidden {
			if strings.Contains(body, tok) {
				t.Errorf("%s leaked hidden token %q in response:\n%s", label, tok, body)
			}
		}
	}

	// Run full visitor suite under BOTH guest_privacy_mode=false (strictest zero-leak check!) and guest_privacy_mode=true.
	for _, guestPrivacy := range []bool{false, true} {
		modeName := "privacyOff"
		if guestPrivacy {
			modeName = "privacyOn"
		}
		settings, _ := st.GetSettings(ctx)
		settings.GuestPrivacyMode = guestPrivacy
		if _, err := st.SaveSettings(ctx, settings); err != nil {
			t.Fatalf("SaveSettings(%s): %v", modeName, err)
		}

		// 1. GET /api/bootstrap
		rec := doReq(t, h, http.MethodGet, "/api/bootstrap", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("[%s] bootstrap status=%d body=%s", modeName, rec.Code, rec.Body.String())
		}
		assertZeroLeak(modeName+":bootstrap", rec.Body.String())
		var boot struct {
			AgentCount       int `json:"agentCount"`
			OnlineAgentCount int `json:"onlineAgentCount"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &boot)
		if boot.AgentCount != 1 || boot.OnlineAgentCount != 1 {
			t.Errorf("[%s] bootstrap expected agentCount=1 onlineAgentCount=1 (sharedAgent only), got %+v", modeName, boot)
		}

		// 2. GET /api/dashboard/overview
		rec = doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("[%s] overview status=%d body=%s", modeName, rec.Code, rec.Body.String())
		}
		assertZeroLeak(modeName+":overview", rec.Body.String())
		var ov struct {
			Servers []model.AggregatedServerView `json:"servers"`
			KPIs    struct {
				TotalServers int     `json:"totalServers"`
				AvgLatencyMs float64 `json:"avgLatencyMs"`
				DetourCount  int     `json:"detourCount"`
				TotalAgents  int     `json:"totalAgents"`
				OnlineAgents int     `json:"onlineAgents"`
			} `json:"kpis"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &ov)
		if len(ov.Servers) != 1 || ov.Servers[0].Server.ID != publicSrv.ID || ov.Servers[0].Rank != 1 {
			t.Errorf("[%s] overview expected only publicSrv rank=1, got %+v", modeName, ov.Servers)
		}
		if ov.KPIs.TotalServers != 1 || ov.KPIs.TotalAgents != 1 || ov.KPIs.OnlineAgents != 1 || ov.KPIs.DetourCount != 0 {
			t.Errorf("[%s] overview KPIs polluted by hidden server/agent: %+v", modeName, ov.KPIs)
		}
		if ov.KPIs.AvgLatencyMs > 50 {
			t.Errorf("[%s] overview avgLatencyMs=%.1f polluted by hidden server (expected ~24ms)", modeName, ov.KPIs.AvgLatencyMs)
		}

		// 3. GET /api/dashboard/server/{id}/detail
		recHid := doReq(t, h, http.MethodGet, "/api/dashboard/server/"+hiddenSrv.ID+"/detail", nil)
		recMissing := doReq(t, h, http.MethodGet, "/api/dashboard/server/srv-nonexistent/detail", nil)
		if recHid.Code != http.StatusNotFound || recHid.Body.String() != recMissing.Body.String() {
			t.Errorf("[%s] hidden detail must match nonexistent 404 exactly: hidden=(%d %s) missing=(%d %s)",
				modeName, recHid.Code, recHid.Body.String(), recMissing.Code, recMissing.Body.String())
		}
		recPub := doReq(t, h, http.MethodGet, "/api/dashboard/server/"+publicSrv.ID+"/detail", nil)
		if recPub.Code != http.StatusOK {
			t.Fatalf("[%s] public detail failed: %d %s", modeName, recPub.Code, recPub.Body.String())
		}
		assertZeroLeak(modeName+":public-detail", recPub.Body.String())

		// 4. GET /api/dashboard/monitor (all, hidden serverId, public serverId, hidden-only country)
		rec = doReq(t, h, http.MethodGet, "/api/dashboard/monitor?range=48h", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("[%s] monitor status=%d body=%s", modeName, rec.Code, rec.Body.String())
		}
		assertZeroLeak(modeName+":monitor-all", rec.Body.String())
		var mon struct {
			KPIs struct {
				TotalServers int `json:"totalServers"`
			} `json:"kpis"`
			Servers      []model.AggregatedServerView `json:"servers"`
			Timeline     []model.TimelinePoint        `json:"timeline"`
			RecentAlerts []model.AlertEvent           `json:"recentAlerts"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &mon)
		if len(mon.Servers) != 1 || mon.KPIs.TotalServers != 1 {
			t.Errorf("[%s] monitor expected 1 visible server, got servers=%d kpi=%d", modeName, len(mon.Servers), mon.KPIs.TotalServers)
		}
		for _, pt := range mon.Timeline {
			if pt.AvgMs > 100 || pt.TotalCount > 1 {
				t.Errorf("[%s] monitor timeline point polluted by hidden server: %+v", modeName, pt)
			}
		}
		if len(mon.RecentAlerts) != 2 {
			t.Errorf("[%s] monitor expected 2 visible alerts (publicSrv + sharedAgent), got %d: %+v", modeName, len(mon.RecentAlerts), mon.RecentAlerts)
		}

		recMonHid := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?serverId="+hiddenSrv.ID, nil)
		if recMonHid.Code != http.StatusNotFound {
			t.Errorf("[%s] monitor?serverId=<hidden> expected 404, got %d body=%s", modeName, recMonHid.Code, recMonHid.Body.String())
		}
		recMonCH := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?country=CH&range=48h", nil)
		if recMonCH.Code != http.StatusOK {
			t.Fatalf("[%s] monitor?country=CH status=%d", modeName, recMonCH.Code)
		}
		assertZeroLeak(modeName+":monitor-country-CH", recMonCH.Body.String())
		var monCH struct {
			KPIs struct {
				TotalServers int `json:"totalServers"`
			} `json:"kpis"`
			Timeline []model.TimelinePoint `json:"timeline"`
		}
		_ = json.Unmarshal(recMonCH.Body.Bytes(), &monCH)
		if monCH.KPIs.TotalServers != 0 || len(monCH.Timeline) != 0 {
			t.Errorf("[%s] monitor?country=CH leaked hidden server data: kpis=%+v timeline=%d", modeName, monCH.KPIs, len(monCH.Timeline))
		}

		// 5. GET /api/dashboard/agents & /agents/{id}/history
		rec = doReq(t, h, http.MethodGet, "/api/dashboard/agents", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("[%s] agents status=%d body=%s", modeName, rec.Code, rec.Body.String())
		}
		assertZeroLeak(modeName+":agents", rec.Body.String())
		var agResp struct {
			Agents []model.MonitorNode `json:"agents"`
			Total  int                 `json:"total"`
			Online int                 `json:"online"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &agResp)
		if agResp.Total != 1 || agResp.Online != 1 || len(agResp.Agents) != 1 || agResp.Agents[0].ID != sharedAgent.ID {
			t.Errorf("[%s] agents expected only sharedAgent, got %+v", modeName, agResp)
		}

		recAgHid := doReq(t, h, http.MethodGet, "/api/dashboard/agents/"+hiddenAgent.ID+"/history", nil)
		recAgMiss := doReq(t, h, http.MethodGet, "/api/dashboard/agents/node-nonexistent/history", nil)
		if recAgHid.Code != http.StatusNotFound || recAgHid.Body.String() != recAgMiss.Body.String() {
			t.Errorf("[%s] hidden agent history must match nonexistent 404: hidden=(%d %s) missing=(%d %s)",
				modeName, recAgHid.Code, recAgHid.Body.String(), recAgMiss.Code, recAgMiss.Body.String())
		}
		recAgShared := doReq(t, h, http.MethodGet, "/api/dashboard/agents/"+sharedAgent.ID+"/history", nil)
		if recAgShared.Code != http.StatusOK {
			t.Errorf("[%s] shared agent history expected 200, got %d %s", modeName, recAgShared.Code, recAgShared.Body.String())
		}

		// 6. GET /api/dashboard/report & /export (md + json)
		rec = doReq(t, h, http.MethodGet, "/api/dashboard/report?range=48h", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("[%s] report status=%d body=%s", modeName, rec.Code, rec.Body.String())
		}
		assertZeroLeak(modeName+":report", rec.Body.String())
		var rep model.StabilitySummary
		_ = json.Unmarshal(rec.Body.Bytes(), &rep)
		if rep.ServerCount != 1 || len(rep.Servers) != 1 || rep.Servers[0].ServerID != publicSrv.ID {
			t.Errorf("[%s] report expected 1 visible server, got count=%d servers=%+v", modeName, rep.ServerCount, rep.Servers)
		}
		if rep.OverallAvgLatencyMs > 100 {
			t.Errorf("[%s] report avgLatencyMs=%.1f polluted by hidden servers", modeName, rep.OverallAvgLatencyMs)
		}
		for _, pt := range rep.Timeline {
			if pt.AvgMs > 100 || pt.TotalCount > 1 {
				t.Errorf("[%s] report timeline point polluted by hidden server: %+v", modeName, pt)
			}
		}
		if rep.TotalAlerts != 2 || len(rep.RecentEvents) != 2 {
			t.Errorf("[%s] report expected 2 visible alerts, got total=%d len=%d", modeName, rep.TotalAlerts, len(rep.RecentEvents))
		}

		for _, format := range []string{"md", "json"} {
			expRec := doReq(t, h, http.MethodGet, "/api/dashboard/report/export?range=48h&format="+format, nil)
			if expRec.Code != http.StatusOK {
				t.Fatalf("[%s] report export(%s) status=%d", modeName, format, expRec.Code)
			}
			assertZeroLeak(modeName+":report-export-"+format, expRec.Body.String())
		}

		// 7. GET /api/dashboard/reports/windows/analysis & /export
		rec = doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/analysis?range=7d", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("[%s] window analysis status=%d body=%s", modeName, rec.Code, rec.Body.String())
		}
		assertZeroLeak(modeName+":window-analysis", rec.Body.String())
		var analysis model.TimeWindowAnalysis
		_ = json.Unmarshal(rec.Body.Bytes(), &analysis)
		if analysis.ServerCount != 1 || len(analysis.Servers) != 1 || analysis.Servers[0].ServerID != publicSrv.ID {
			t.Errorf("[%s] window analysis expected only publicSrv, got count=%d servers=%+v", modeName, analysis.ServerCount, analysis.Servers)
		}
		if len(analysis.AvailableGroups) != 1 || analysis.AvailableGroups[0] != "PublicGrp" {
			t.Errorf("[%s] window analysis availableGroups leaked hidden group: %v", modeName, analysis.AvailableGroups)
		}

		// Explicitly querying a hidden serverId in window analysis MUST return zero data!
		recAnHid := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/analysis?range=7d&serverId="+hiddenSrv.ID, nil)
		if recAnHid.Code != http.StatusOK {
			t.Fatalf("[%s] window analysis hidden serverId status=%d", modeName, recAnHid.Code)
		}
		var anHid model.TimeWindowAnalysis
		_ = json.Unmarshal(recAnHid.Body.Bytes(), &anHid)
		if anHid.ServerCount != 0 || anHid.TotalSamples != 0 || len(anHid.Servers) != 0 {
			t.Errorf("[%s] window analysis?serverId=<hidden> leaked data: count=%d samples=%d servers=%d",
				modeName, anHid.ServerCount, anHid.TotalSamples, len(anHid.Servers))
		}
		for _, tok := range []string{hiddenSrv.Name, hiddenSrv.Host, "198.51.100.77", "SecretGrp"} {
			if strings.Contains(recAnHid.Body.String(), tok) {
				t.Errorf("[%s] window analysis?serverId=<hidden> leaked %q", modeName, tok)
			}
		}

		for _, format := range []string{"md", "json"} {
			expAn := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/analysis/export?range=7d&format="+format, nil)
			if expAn.Code != http.StatusOK {
				t.Fatalf("[%s] window analysis export(%s) status=%d", modeName, format, expAn.Code)
			}
			assertZeroLeak(modeName+":window-analysis-export-"+format, expAn.Body.String())
		}

		// 8. GET /api/dashboard/reports/windows/archives (list, detail, export)
		rec = doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives?probeId=*", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("[%s] archives list status=%d body=%s", modeName, rec.Code, rec.Body.String())
		}
		assertZeroLeak(modeName+":archives-list", rec.Body.String())
		var archList struct {
			Reports []model.WindowReport `json:"reports"`
			Total   int                  `json:"total"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &archList)
		if archList.Total != 1 || len(archList.Reports) != 1 || archList.Reports[0].ID != mixedArchive.ID {
			t.Errorf("[%s] archives list expected total=1 (hiddenOnlyArchive dropped), got total=%d len=%d", modeName, archList.Total, len(archList.Reports))
		}
		if archList.Reports[0].ServerCount != 1 || archList.Reports[0].OverallAvgLatencyMs != 45 || archList.Reports[0].WorstDegradedServerID != publicSrv.ID {
			t.Errorf("[%s] pruned archive summary mismatch: count=%d avg=%.1f worst=%s",
				modeName, archList.Reports[0].ServerCount, archList.Reports[0].OverallAvgLatencyMs, archList.Reports[0].WorstDegradedServerID)
		}
		if len(archList.Reports[0].Servers) != 0 || len(archList.Reports[0].Timeline) != 0 {
			t.Errorf("[%s] compact archives list should omit Servers and Timeline", modeName)
		}

		// Detail of mixedArchive: pruned + timeline rebuilt from visible servers only!
		recDet := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+mixedArchive.ID, nil)
		if recDet.Code != http.StatusOK {
			t.Fatalf("[%s] mixedArchive detail status=%d body=%s", modeName, recDet.Code, recDet.Body.String())
		}
		assertZeroLeak(modeName+":archive-mixed-detail", recDet.Body.String())
		var detRep model.WindowReport
		_ = json.Unmarshal(recDet.Body.Bytes(), &detRep)
		if detRep.ServerCount != 1 || len(detRep.Servers) != 1 || detRep.Servers[0].ServerID != publicSrv.ID {
			t.Errorf("[%s] mixedArchive detail expected only publicSrv, got %+v", modeName, detRep.Servers)
		}
		if detRep.OverallAvgLatencyMs != 45 || !detRep.VsBaseline.Available || detRep.VsBaseline.RefAvgMs != 25 || detRep.VsBaseline.AvgMsDelta != 20 {
			t.Errorf("[%s] mixedArchive recomputed metrics/vsBaseline mismatch: avg=%.1f vsBase=%+v", modeName, detRep.OverallAvgLatencyMs, detRep.VsBaseline)
		}
		if len(detRep.Timeline) == 0 {
			t.Errorf("[%s] mixedArchive rebuilt timeline expected non-empty points for publicSrv", modeName)
		}
		for _, pt := range detRep.Timeline {
			if pt.AvgMs != 45 || pt.TotalCount != 1 {
				t.Errorf("[%s] mixedArchive rebuilt timeline polluted by hidden server: %+v", modeName, pt)
			}
		}

		// Export of mixedArchive (md + json)
		for _, format := range []string{"md", "json"} {
			expArch := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+mixedArchive.ID+"/export?format="+format, nil)
			if expArch.Code != http.StatusOK {
				t.Fatalf("[%s] mixedArchive export(%s) status=%d", modeName, format, expArch.Code)
			}
			assertZeroLeak(modeName+":archive-mixed-export-"+format, expArch.Body.String())
		}

		// Hidden-only archive detail & export MUST return 404 matching nonexistent archive!
		recArchMiss := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/wrep-nonexistent", nil)
		recArchHid := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+hiddenOnlyArchive.ID, nil)
		if recArchHid.Code != http.StatusNotFound || recArchHid.Body.String() != recArchMiss.Body.String() {
			t.Errorf("[%s] hiddenOnlyArchive detail expected 404 matching missing: got=(%d %s) missing=(%d %s)",
				modeName, recArchHid.Code, recArchHid.Body.String(), recArchMiss.Code, recArchMiss.Body.String())
		}
		for _, format := range []string{"md", "json"} {
			recArchHidExp := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+hiddenOnlyArchive.ID+"/export?format="+format, nil)
			if recArchHidExp.Code != http.StatusNotFound {
				t.Errorf("[%s] hiddenOnlyArchive export(%s) expected 404, got %d", modeName, format, recArchHidExp.Code)
			}
		}
	}

	// --- Authenticated Admin MUST see EVERYTHING with accurate Hidden flags ---
	bootAdmin := doReq(t, h, http.MethodGet, "/api/bootstrap", nil, adminCookie)
	var bootA struct {
		AgentCount       int `json:"agentCount"`
		OnlineAgentCount int `json:"onlineAgentCount"`
	}
	_ = json.Unmarshal(bootAdmin.Body.Bytes(), &bootA)
	if bootA.AgentCount != 2 || bootA.OnlineAgentCount != 2 {
		t.Errorf("admin bootstrap expected 2 agents, got %+v", bootA)
	}

	ovAdmin := doReq(t, h, http.MethodGet, "/api/dashboard/overview?probeId=all", nil, adminCookie)
	var ovA struct {
		Servers []model.AggregatedServerView `json:"servers"`
		KPIs    struct {
			TotalServers int `json:"totalServers"`
			TotalAgents  int `json:"totalAgents"`
		} `json:"kpis"`
	}
	_ = json.Unmarshal(ovAdmin.Body.Bytes(), &ovA)
	if len(ovA.Servers) != 3 || ovA.KPIs.TotalServers != 3 || ovA.KPIs.TotalAgents != 2 {
		t.Errorf("admin overview expected 3 servers and 2 agents, got servers=%d kpis=%+v", len(ovA.Servers), ovA.KPIs)
	}
	hiddenFlags := make(map[string]bool)
	for _, sv := range ovA.Servers {
		hiddenFlags[sv.Server.ID] = sv.Server.Hidden
	}
	if hiddenFlags[publicSrv.ID] || !hiddenFlags[hiddenSrv.ID] || !hiddenFlags[hiddenSharedSrv.ID] {
		t.Errorf("admin overview hidden flags wrong: %+v", hiddenFlags)
	}

	if rec := doReq(t, h, http.MethodGet, "/api/dashboard/server/"+hiddenSrv.ID+"/detail", nil, adminCookie); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), hiddenSrv.Name) {
		t.Errorf("admin hidden server detail failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, http.MethodGet, "/api/dashboard/monitor?serverId="+hiddenSrv.ID, nil, adminCookie); rec.Code != http.StatusOK {
		t.Errorf("admin monitor?serverId=<hidden> failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, http.MethodGet, "/api/dashboard/agents", nil, adminCookie); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), hiddenAgent.ID) {
		t.Errorf("admin agents missing hiddenAgent: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(t, h, http.MethodGet, "/api/dashboard/agents/"+hiddenAgent.ID+"/history", nil, adminCookie); rec.Code != http.StatusOK {
		t.Errorf("admin hidden agent history failed: %d %s", rec.Code, rec.Body.String())
	}

	repAdminRec := doReq(t, h, http.MethodGet, "/api/dashboard/report?range=48h", nil, adminCookie)
	var repA model.StabilitySummary
	_ = json.Unmarshal(repAdminRec.Body.Bytes(), &repA)
	if repA.ServerCount != 3 || len(repA.RecentEvents) != 4 {
		t.Errorf("admin report expected 3 servers and 4 events, got servers=%d events=%d", repA.ServerCount, len(repA.RecentEvents))
	}
	for _, stStat := range repA.Servers {
		wantHidden := stStat.ServerID != publicSrv.ID
		if stStat.Hidden != wantHidden {
			t.Errorf("admin report stat %s expected Hidden=%v, got %v", stStat.ServerID, wantHidden, stStat.Hidden)
		}
	}

	anAdminRec := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/analysis?range=7d", nil, adminCookie)
	var anA model.TimeWindowAnalysis
	_ = json.Unmarshal(anAdminRec.Body.Bytes(), &anA)
	if anA.ServerCount != 3 {
		t.Errorf("admin window analysis expected 3 servers, got %d", anA.ServerCount)
	}
	for _, bd := range anA.Servers {
		wantHidden := bd.ServerID != publicSrv.ID
		if bd.Hidden != wantHidden {
			t.Errorf("admin window analysis breakdown %s expected Hidden=%v, got %v", bd.ServerID, wantHidden, bd.Hidden)
		}
	}

	archListAdmin := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives?probeId=*", nil, adminCookie)
	var archListA struct {
		Reports []model.WindowReport `json:"reports"`
		Total   int                  `json:"total"`
	}
	_ = json.Unmarshal(archListAdmin.Body.Bytes(), &archListA)
	if archListA.Total != 2 || len(archListA.Reports) != 2 {
		t.Errorf("admin archives list expected total=2, got total=%d len=%d", archListA.Total, len(archListA.Reports))
	}

	mixedAdminRec := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+mixedArchive.ID, nil, adminCookie)
	var mixedA model.WindowReport
	_ = json.Unmarshal(mixedAdminRec.Body.Bytes(), &mixedA)
	if mixedA.ServerCount != 3 || len(mixedA.Servers) != 3 {
		t.Errorf("admin mixedArchive expected 3 servers, got count=%d len=%d", mixedA.ServerCount, len(mixedA.Servers))
	}
	for _, ss := range mixedA.Servers {
		wantHidden := ss.ServerID != publicSrv.ID
		if ss.Hidden != wantHidden {
			t.Errorf("admin archive server stat %s expected Hidden=%v, got %v", ss.ServerID, wantHidden, ss.Hidden)
		}
	}

	if rec := doReq(t, h, http.MethodGet, "/api/dashboard/reports/windows/archives/"+hiddenOnlyArchive.ID, nil, adminCookie); rec.Code != http.StatusOK {
		t.Errorf("admin hiddenOnlyArchive detail expected 200, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestHiddenServerSSEStreamFilteringAndConfigBroadcast(t *testing.T) {
	ctx := context.Background()
	srv, st, _, adminPass := newTestServer(t)
	h := srv.Handler()
	adminCookie := loginAdmin(t, h, adminPass)

	// Disable guest_privacy_mode so raw names/IDs are unmasked and any leak is caught directly.
	settings, _ := st.GetSettings(ctx)
	settings.GuestPrivacyMode = false
	if _, err := st.SaveSettings(ctx, settings); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	hiddenAgent, _, err := st.CreateNode(ctx, model.MonitorNode{Name: "SSE-Hidden-Agent", Role: model.RoleAgent})
	if err != nil {
		t.Fatal(err)
	}
	sharedAgent, _, err := st.CreateNode(ctx, model.MonitorNode{Name: "SSE-Shared-Agent", Role: model.RoleAgent})
	if err != nil {
		t.Fatal(err)
	}
	probeNode, _, err := st.CreateNode(ctx, model.MonitorNode{Name: "SSE-Public-Probe", Role: model.RoleProbe})
	if err != nil {
		t.Fatal(err)
	}

	publicSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "SSE-Public-Srv", Host: "pub.sse.test", TCPPort: 443, EnableTCP: true,
		BoundAgentID: sharedAgent.ID, Enabled: true, Hidden: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	hiddenSrv, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "SSE-Hidden-Srv", Host: "hid.sse.test", TCPPort: 443, EnableTCP: true,
		BoundAgentID: hiddenAgent.ID, Enabled: true, Hidden: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	streamCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	guestReq := httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(streamCtx)
	guestRec := httptest.NewRecorder()
	guestDone := make(chan struct{})
	go func() {
		defer close(guestDone)
		h.ServeHTTP(guestRec, guestReq)
	}()

	adminReq := httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(streamCtx)
	adminReq.AddCookie(adminCookie)
	adminRec := httptest.NewRecorder()
	adminDone := make(chan struct{})
	go func() {
		defer close(adminDone)
		h.ServeHTTP(adminRec, adminReq)
	}()

	time.Sleep(80 * time.Millisecond)

	nowUnix := time.Now().UTC().Unix()
	// 1. probe_update containing ONLY hidden server -> guest MUST drop completely.
	srv.hub.BroadcastSSE("probe_update", map[string]any{
		"probeNodeId": probeNode.ID,
		"serverIds":   []string{hiddenSrv.ID},
		"sampleCount": 1,
		"tsUnix":      nowUnix,
	})
	// 2. probe_update containing BOTH public and hidden server -> guest gets ONLY publicSrv.ID; admin gets BOTH.
	srv.hub.BroadcastSSE("probe_update", map[string]any{
		"probeNodeId": probeNode.ID,
		"serverIds":   []string{publicSrv.ID, hiddenSrv.ID},
		"sampleCount": 2,
		"tsUnix":      nowUnix + 1,
	})
	// 3. alert_event targeting hidden server -> guest MUST drop.
	srv.hub.BroadcastAlertEvent(model.AlertEvent{
		TargetID: hiddenSrv.ID, TargetName: hiddenSrv.Name,
		EventType: model.AlertRuleOutage, Severity: model.SeverityCritical, Title: "SSE-Alert-HiddenSrv", TsUnix: nowUnix,
	})
	// 4. alert_event targeting hidden exclusive agent -> guest MUST drop.
	srv.hub.BroadcastAlertEvent(model.AlertEvent{
		TargetID: hiddenAgent.ID, TargetName: hiddenAgent.Name,
		EventType: model.AlertRuleCPU, Severity: model.SeverityCritical, Title: "SSE-Alert-HiddenAgent", TsUnix: nowUnix,
	})
	// 5. alert_event targeting shared agent -> BOTH receive.
	srv.hub.BroadcastAlertEvent(model.AlertEvent{
		TargetID: sharedAgent.ID, TargetName: sharedAgent.Name,
		EventType: model.AlertRuleMem, Severity: model.SeverityWarn, Title: "SSE-Alert-SharedAgent", TsUnix: nowUnix,
	})
	// 6. host_metric for hidden exclusive agent -> guest MUST drop.
	srv.hub.BroadcastSSE("host_metric", map[string]any{
		"nodeId": hiddenAgent.ID,
		"metric": model.HostMetric{NodeID: hiddenAgent.ID, TsUnix: nowUnix, CPUPct: 99.1},
	})
	// 7. host_metric for shared agent -> BOTH receive.
	srv.hub.BroadcastSSE("host_metric", map[string]any{
		"nodeId": sharedAgent.ID,
		"metric": model.HostMetric{NodeID: sharedAgent.ID, TsUnix: nowUnix, CPUPct: 12.3},
	})
	// 8. node_status for hidden exclusive agent (role=="agent") -> guest MUST drop.
	srv.hub.BroadcastSSE("node_status", map[string]any{
		"nodeId": hiddenAgent.ID, "name": hiddenAgent.Name, "role": model.RoleAgent, "status": model.NodeStatusOnline, "lastSeenUnix": nowUnix,
	})
	// 9. node_status for probe -> BOTH receive.
	srv.hub.BroadcastSSE("node_status", map[string]any{
		"nodeId": probeNode.ID, "name": probeNode.Name, "role": model.RoleProbe, "status": model.NodeStatusOnline, "lastSeenUnix": nowUnix,
	})
	// 10. Admin updates server via API -> notifyConfigUpdated MUST broadcast config_updated probe_update to BOTH.
	updBody := publicSrv
	updBody.Name = "SSE-Public-Srv-Renamed"
	updRec := doReq(t, h, http.MethodPut, "/api/admin/servers/"+publicSrv.ID, updBody, adminCookie)
	if updRec.Code != http.StatusOK {
		t.Fatalf("admin update server failed: %d %s", updRec.Code, updRec.Body.String())
	}

	time.Sleep(150 * time.Millisecond)
	cancel()
	<-guestDone
	<-adminDone

	guestBody := guestRec.Body.String()
	adminBody := adminRec.Body.String()

	// Guest stream MUST NOT contain any hidden server or hidden agent identifiers/events.
	for _, secret := range []string{
		hiddenSrv.ID,
		hiddenSrv.Name,
		hiddenAgent.ID,
		hiddenAgent.Name,
		"SSE-Alert-HiddenSrv",
		"SSE-Alert-HiddenAgent",
		"99.1",
	} {
		if strings.Contains(guestBody, secret) {
			t.Errorf("guest SSE stream leaked %q:\n%s", secret, guestBody)
		}
	}
	// Guest stream MUST still receive public & shared events + config_updated trigger.
	for _, want := range []string{
		publicSrv.ID,
		"SSE-Alert-SharedAgent",
		sharedAgent.ID,
		"SSE-Public-Probe",
		`"reason":"config_updated"`,
	} {
		if !strings.Contains(guestBody, want) {
			t.Errorf("guest SSE stream missing expected visible event %q:\n%s", want, guestBody)
		}
	}

	// Admin stream MUST receive ALL hidden and public events intact (no shared-slice mutation!).
	for _, wantAdmin := range []string{
		hiddenSrv.ID,
		publicSrv.ID,
		"SSE-Alert-HiddenSrv",
		"SSE-Alert-HiddenAgent",
		"SSE-Alert-SharedAgent",
		hiddenAgent.ID,
		"SSE-Hidden-Agent",
		`"reason":"config_updated"`,
	} {
		if !strings.Contains(adminBody, wantAdmin) {
			t.Errorf("admin SSE stream missing expected event %q:\n%s", wantAdmin, adminBody)
		}
	}
}

func TestHiddenServerBackupRestoreV4AndV3Compat(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "owncore_v4.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	if _, _, _, err := st.EnsureBootstrapAdmin(ctx, "admin", "BackupPass123!"); err != nil {
		t.Fatalf("EnsureBootstrapAdmin: %v", err)
	}

	pub, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Backup-Public", Host: "pub.bak.test", TCPPort: 443, EnableTCP: true, Enabled: true, Hidden: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	hid, err := st.CreateServer(ctx, model.ServerTarget{
		Name: "Backup-Hidden", Host: "hid.bak.test", TCPPort: 443, EnableTCP: true, Enabled: true, Hidden: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Export v4 backup, verify schema version 4, mutate Hidden -> false, restore, verify Hidden=true restored.
	var v4Buf bytes.Buffer
	rec, err := st.ExportBackupToWriter(ctx, &v4Buf, store.CreateBackupOptions{
		Scope:      store.BackupScopeFull,
		AppVersion: "1.0.8",
	})
	if err != nil {
		t.Fatalf("ExportBackupToWriter: %v", err)
	}
	if rec.SchemaVersion != 4 {
		t.Fatalf("expected v4 backup schemaVersion=4, got %d", rec.SchemaVersion)
	}

	hidMut := hid
	hidMut.Hidden = false
	if _, err := st.UpdateServer(ctx, hidMut); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RestoreFromReader(ctx, bytes.NewReader(v4Buf.Bytes()), store.RestoreOptions{
		Mode:               store.RestoreModeFull,
		PreserveAdminAuth:  true,
		CreateSafetyBackup: false,
	}); err != nil {
		t.Fatalf("RestoreFromReader(v4): %v", err)
	}

	gotHid, err := st.GetServer(ctx, hid.ID)
	if err != nil || !gotHid.Hidden {
		t.Fatalf("expected restored hidden server Hidden=true, got %+v err=%v", gotHid, err)
	}
	gotPub, err := st.GetServer(ctx, pub.ID)
	if err != nil || gotPub.Hidden {
		t.Fatalf("expected restored public server Hidden=false, got %+v err=%v", gotPub, err)
	}

	// 2. Restore a legacy v3 SQLite backup (lacking servers.hidden column) into v4 store -> forward migration must default Hidden=false.
	v3Path := filepath.Join(t.TempDir(), "legacy_v3.db")
	v3DB, err := sql.Open("sqlite", v3Path)
	if err != nil {
		t.Fatalf("open legacy v3 sqlite: %v", err)
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	legacyDDL := `
CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL);
INSERT INTO schema_migrations (version, applied_at) VALUES (1, '` + nowStr + `'), (2, '` + nowStr + `'), (3, '` + nowStr + `');
CREATE TABLE settings (key TEXT PRIMARY KEY, value_json TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE admin_users (id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE monitor_nodes (id TEXT PRIMARY KEY, name TEXT NOT NULL, role TEXT NOT NULL, token_hash TEXT NOT NULL DEFAULT '', region_code TEXT NOT NULL DEFAULT '', region_name TEXT NOT NULL DEFAULT '', latitude REAL NOT NULL DEFAULT 0, longitude REAL NOT NULL DEFAULT 0, public_ip TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'offline', version TEXT NOT NULL DEFAULT '', capabilities_json TEXT NOT NULL DEFAULT '{}', host_meta_json TEXT NOT NULL DEFAULT '', last_seen_unix INTEGER NOT NULL DEFAULT 0, last_seen_at TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE servers (id TEXT PRIMARY KEY, name TEXT NOT NULL, group_name TEXT NOT NULL DEFAULT '', host TEXT NOT NULL, tcp_port INTEGER NOT NULL DEFAULT 443, http_url TEXT NOT NULL DEFAULT '', enable_tcp INTEGER NOT NULL DEFAULT 1, enable_icmp INTEGER NOT NULL DEFAULT 1, enable_trace INTEGER NOT NULL DEFAULT 1, enable_http INTEGER NOT NULL DEFAULT 0, probe_node_ids_json TEXT NOT NULL DEFAULT '[]', bound_agent_id TEXT DEFAULT NULL, enabled INTEGER NOT NULL DEFAULT 1, sort_order INTEGER NOT NULL DEFAULT 0, tags_json TEXT NOT NULL DEFAULT '[]', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE ingested_batches (batch_id TEXT PRIMARY KEY, probe_node_id TEXT NOT NULL, ingested_unix INTEGER NOT NULL);
CREATE TABLE probe_samples (id INTEGER PRIMARY KEY AUTOINCREMENT, server_id TEXT NOT NULL, probe_node_id TEXT NOT NULL, ts_unix INTEGER NOT NULL, resolved_ip TEXT NOT NULL DEFAULT '', dns_ms REAL NOT NULL DEFAULT 0, tcp_min_ms REAL NOT NULL DEFAULT 0, tcp_avg_ms REAL NOT NULL DEFAULT 0, tcp_max_ms REAL NOT NULL DEFAULT 0, tcp_jitter_ms REAL NOT NULL DEFAULT 0, tcp_fail_pct REAL NOT NULL DEFAULT 0, icmp_min_ms REAL NOT NULL DEFAULT 0, icmp_avg_ms REAL NOT NULL DEFAULT 0, icmp_max_ms REAL NOT NULL DEFAULT 0, icmp_jitter_ms REAL NOT NULL DEFAULT 0, icmp_loss_pct REAL NOT NULL DEFAULT 0, http_status INTEGER NOT NULL DEFAULT 0, http_ms REAL NOT NULL DEFAULT 0, effective_ms REAL NOT NULL DEFAULT 0, effective_jitter_ms REAL NOT NULL DEFAULT 0, effective_loss_pct REAL NOT NULL DEFAULT 0, reachable INTEGER NOT NULL DEFAULT 0, error_msg TEXT NOT NULL DEFAULT '');
CREATE TABLE probe_rollup_5m (server_id TEXT NOT NULL, probe_node_id TEXT NOT NULL, bucket_unix INTEGER NOT NULL, sample_count INTEGER NOT NULL, ok_count INTEGER NOT NULL, avg_ms REAL NOT NULL, p95_ms REAL NOT NULL, max_ms REAL NOT NULL, avg_jitter_ms REAL NOT NULL, avg_loss_pct REAL NOT NULL, PRIMARY KEY (server_id, probe_node_id, bucket_unix));
CREATE TABLE probe_rollup_1h (server_id TEXT NOT NULL, probe_node_id TEXT NOT NULL, bucket_unix INTEGER NOT NULL, sample_count INTEGER NOT NULL, ok_count INTEGER NOT NULL, avg_ms REAL NOT NULL, p95_ms REAL NOT NULL, max_ms REAL NOT NULL, avg_jitter_ms REAL NOT NULL, avg_loss_pct REAL NOT NULL, PRIMARY KEY (server_id, probe_node_id, bucket_unix));
CREATE TABLE traceroute_snapshots (id INTEGER PRIMARY KEY AUTOINCREMENT, server_id TEXT NOT NULL, probe_node_id TEXT NOT NULL, ts_unix INTEGER NOT NULL, resolved_ip TEXT NOT NULL DEFAULT '', entry_country TEXT NOT NULL DEFAULT '', entry_country_name TEXT NOT NULL DEFAULT '', entry_city TEXT NOT NULL DEFAULT '', entry_asn INTEGER NOT NULL DEFAULT 0, entry_org TEXT NOT NULL DEFAULT '', hop_count INTEGER NOT NULL DEFAULT 0, hops_json TEXT NOT NULL DEFAULT '[]', country_path_json TEXT NOT NULL DEFAULT '[]', carrier_tags_json TEXT NOT NULL DEFAULT '[]', primary_carrier TEXT NOT NULL DEFAULT '', is_detour INTEGER NOT NULL DEFAULT 0, detour_reason TEXT NOT NULL DEFAULT '', path_signature TEXT NOT NULL DEFAULT '');
CREATE TABLE host_metrics (id INTEGER PRIMARY KEY AUTOINCREMENT, node_id TEXT NOT NULL, ts_unix INTEGER NOT NULL, cpu_pct REAL NOT NULL DEFAULT 0, load_1 REAL NOT NULL DEFAULT 0, load_5 REAL NOT NULL DEFAULT 0, load_15 REAL NOT NULL DEFAULT 0, mem_used INTEGER NOT NULL DEFAULT 0, mem_total INTEGER NOT NULL DEFAULT 0, swap_used INTEGER NOT NULL DEFAULT 0, swap_total INTEGER NOT NULL DEFAULT 0, disk_used INTEGER NOT NULL DEFAULT 0, disk_total INTEGER NOT NULL DEFAULT 0, net_rx_bps INTEGER NOT NULL DEFAULT 0, net_tx_bps INTEGER NOT NULL DEFAULT 0, net_rx_total INTEGER NOT NULL DEFAULT 0, net_tx_total INTEGER NOT NULL DEFAULT 0, tcp_conns INTEGER NOT NULL DEFAULT 0, uptime_sec INTEGER NOT NULL DEFAULT 0);
CREATE TABLE alert_rules (id TEXT PRIMARY KEY, name TEXT NOT NULL, rule_type TEXT NOT NULL, scope_json TEXT NOT NULL DEFAULT '{}', threshold REAL NOT NULL DEFAULT 0, consecutive INTEGER NOT NULL DEFAULT 1, cooldown_sec INTEGER NOT NULL DEFAULT 300, channel_ids_json TEXT NOT NULL DEFAULT '[]', notify_recovery INTEGER NOT NULL DEFAULT 1, enabled INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE alert_channels (id TEXT PRIMARY KEY, name TEXT NOT NULL, channel_type TEXT NOT NULL, config_json TEXT NOT NULL DEFAULT '{}', enabled INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE alert_events (id INTEGER PRIMARY KEY AUTOINCREMENT, rule_id TEXT DEFAULT NULL, rule_name TEXT NOT NULL DEFAULT '', target_id TEXT NOT NULL DEFAULT '', target_name TEXT NOT NULL DEFAULT '', probe_node_id TEXT NOT NULL DEFAULT '', probe_node_name TEXT NOT NULL DEFAULT '', event_type TEXT NOT NULL, severity TEXT NOT NULL, title TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '', metric_value REAL NOT NULL DEFAULT 0, ts_unix INTEGER NOT NULL);
CREATE TABLE report_time_windows (id TEXT PRIMARY KEY, name TEXT NOT NULL, slug TEXT NOT NULL DEFAULT '', start_minute INTEGER NOT NULL, end_minute INTEGER NOT NULL, is_baseline INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 1, auto_archive INTEGER NOT NULL DEFAULT 1, auto_notify INTEGER NOT NULL DEFAULT 0, channel_ids_json TEXT NOT NULL DEFAULT '[]', probe_scope TEXT NOT NULL DEFAULT 'all_aggregate', probe_node_ids_json TEXT NOT NULL DEFAULT '[]', sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE window_reports (id TEXT PRIMARY KEY, window_id TEXT NOT NULL, window_name TEXT NOT NULL, window_slug TEXT NOT NULL DEFAULT '', start_time TEXT NOT NULL, end_time TEXT NOT NULL, timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai', report_date TEXT NOT NULL, is_weekend INTEGER NOT NULL DEFAULT 0, probe_node_id TEXT NOT NULL, probe_node_name TEXT NOT NULL DEFAULT '', from_unix INTEGER NOT NULL, to_unix INTEGER NOT NULL, trigger_source TEXT NOT NULL DEFAULT 'auto', notify_status TEXT NOT NULL DEFAULT 'skipped', notify_error TEXT NOT NULL DEFAULT '', server_count INTEGER NOT NULL DEFAULT 0, total_samples INTEGER NOT NULL DEFAULT 0, overall_uptime_pct REAL NOT NULL DEFAULT 0, overall_avg_ms REAL NOT NULL DEFAULT 0, overall_p95_ms REAL NOT NULL DEFAULT 0, overall_max_ms REAL NOT NULL DEFAULT 0, overall_jitter_ms REAL NOT NULL DEFAULT 0, overall_loss_pct REAL NOT NULL DEFAULT 0, total_outages INTEGER NOT NULL DEFAULT 0, total_route_changes INTEGER NOT NULL DEFAULT 0, stability_score REAL NOT NULL DEFAULT 0, stability_grade TEXT NOT NULL DEFAULT 'poor', vs_baseline_json TEXT NOT NULL DEFAULT '{}', vs_yesterday_json TEXT NOT NULL DEFAULT '{}', vs_7d_avg_json TEXT NOT NULL DEFAULT '{}', worst_server_id TEXT NOT NULL DEFAULT '', worst_server_name TEXT NOT NULL DEFAULT '', worst_delta_ms REAL NOT NULL DEFAULT 0, worst_delta_pct REAL NOT NULL DEFAULT 0, summary TEXT NOT NULL DEFAULT '', recommendations_json TEXT NOT NULL DEFAULT '[]', timeline_json TEXT NOT NULL DEFAULT '[]', servers_json TEXT NOT NULL DEFAULT '[]', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(window_id, report_date, probe_node_id));
INSERT INTO servers (id, name, group_name, host, tcp_port, enabled, created_at, updated_at) VALUES ('srv-legacy-1', 'Legacy-V3-Server', 'OldGrp', 'legacy.v3.test', 443, 1, '` + nowStr + `', '` + nowStr + `');
`
	if _, err := v3DB.ExecContext(ctx, legacyDDL); err != nil {
		_ = v3DB.Close()
		t.Fatalf("seed legacy v3 sqlite: %v", err)
	}
	_ = v3DB.Close()

	v3Bytes, err := os.ReadFile(v3Path)
	if err != nil {
		t.Fatalf("read legacy v3 sqlite: %v", err)
	}
	if _, err := st.RestoreFromReader(ctx, bytes.NewReader(v3Bytes), store.RestoreOptions{
		Mode:               store.RestoreModeConfigOnly,
		PreserveAdminAuth:  true,
		CreateSafetyBackup: false,
	}); err != nil {
		t.Fatalf("RestoreFromReader(legacy v3): %v", err)
	}
	legacySrv, err := st.GetServer(ctx, "srv-legacy-1")
	if err != nil {
		t.Fatalf("GetServer(srv-legacy-1) after v3 restore: %v", err)
	}
	if legacySrv.Hidden {
		t.Fatalf("expected legacy v3 server to default Hidden=false, got true")
	}
}
