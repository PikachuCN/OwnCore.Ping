package server

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/scheduler"
	"owncore.ping/internal/store"
)

func TestNodeAutoGeoAndFuzzyCoordinates(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	st, err := store.Open(filepath.Join(tmpDir, "geo_test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	if _, _, _, err := st.EnsureBootstrapAdmin(ctx, "admin", "TestPass123!"); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}

	// Use real repo data/geo if present, otherwise fallback prefix still works.
	geoResolver, err := geo.NewResolver(filepath.Join("..", "..", "data", "geo"), "", "")
	if err != nil {
		t.Fatalf("new geo resolver: %v", err)
	}
	defer func() { _ = geoResolver.Close() }()

	// 1. Test UpdateNodeAutoGeo on a newly created auto-locate node (0,0, "").
	node, _, err := st.CreateNode(ctx, model.MonitorNode{
		Name: "深圳探测节点",
		Role: model.RoleBoth,
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	fc := geo.ResolveFuzzyCoord("CN", "中国", "广东 深圳")
	if !fc.OK || fc.ShortCity != "深圳" {
		t.Fatalf("expected Shenzhen fuzzy coord, got %+v", fc)
	}
	updated, err := st.UpdateNodeAutoGeo(ctx, node.ID, fc.RegionCode, fc.RegionName, fc.Latitude, fc.Longitude, false, geo.IsCoarseOrDefaultNodeGeo)
	if err != nil || !updated {
		t.Fatalf("expected auto geo update=true, got updated=%v err=%v", updated, err)
	}

	loaded, err := st.GetNode(ctx, node.ID)
	if err != nil {
		t.Fatalf("get node: %v", err)
	}
	if loaded.RegionCode != "CN" || loaded.RegionName != "广东 深圳" {
		t.Fatalf("expected CN / 广东 深圳, got %q / %q", loaded.RegionCode, loaded.RegionName)
	}
	if math.Abs(loaded.Latitude-22.54) > 0.05 || math.Abs(loaded.Longitude-114.06) > 0.05 {
		t.Fatalf("unexpected Shenzhen coords: %.2f, %.2f", loaded.Latitude, loaded.Longitude)
	}

	// 2. Subsequent auto-geo MUST NOT overwrite an already specific city when force=false.
	fcBJ := geo.ResolveFuzzyCoord("CN", "中国", "北京")
	updatedAgain, err := st.UpdateNodeAutoGeo(ctx, node.ID, fcBJ.RegionCode, fcBJ.RegionName, fcBJ.Latitude, fcBJ.Longitude, false, geo.IsCoarseOrDefaultNodeGeo)
	if err != nil {
		t.Fatalf("second UpdateNodeAutoGeo error: %v", err)
	}
	if updatedAgain {
		t.Fatalf("expected specific city node NOT to be overwritten when force=false")
	}

	// 3. Built-in Center node with default "中国" gets auto-located by Scheduler.RefreshCenterPublicIP
	// and syncs global SystemSettings so unrelated saves preserve the detected city.
	nodeHub := hub.New(st, geoResolver, nil)
	sched := scheduler.New(st, nodeHub, nil, scheduler.Options{
		Geo: geoResolver,
		PublicIPDetector: func(ctx context.Context) (string, error) {
			// 223.5.5.5 (Alibaba DNS, China Hangzhou in QQWry or CN fallback)
			return "223.5.5.5", nil
		},
	})
	detectedIP := sched.RefreshCenterPublicIP(ctx)
	if detectedIP != "223.5.5.5" {
		t.Fatalf("expected detected IP 223.5.5.5, got %q", detectedIP)
	}
	centerNode, err := st.GetNode(ctx, model.DefaultCenterNodeID)
	if err != nil {
		t.Fatalf("get center node: %v", err)
	}
	if centerNode.PublicIP != "223.5.5.5" {
		t.Fatalf("expected center publicIp 223.5.5.5, got %q", centerNode.PublicIP)
	}

	// 4. Test Admin API create node with city regionName & 0,0 auto-resolves fuzzy coords.
	srv := New(Options{
		Store:     st,
		Hub:       nodeHub,
		Geo:       geoResolver,
		Scheduler: sched,
		Version:   "test",
	})
	handler := srv.Handler()
	token, err := st.SignSessionToken("admin", 3600*1e9)
	if err != nil {
		t.Fatalf("sign session: %v", err)
	}

	body, _ := json.Marshal(map[string]any{
		"name":       "成都家庭宽带探针",
		"role":       "probe",
		"regionCode": "CN",
		"regionName": "四川 成都",
		"latitude":   0,
		"longitude":  0,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/admin/nodes", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create node status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var createResp struct {
		Node model.MonitorNode `json:"node"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("unmarshal create node resp: %v", err)
	}
	if math.Abs(createResp.Node.Latitude-30.67) > 0.05 || math.Abs(createResp.Node.Longitude-104.07) > 0.05 {
		t.Fatalf("expected Chengdu fuzzy coords (30.67, 104.07), got (%.2f, %.2f)", createResp.Node.Latitude, createResp.Node.Longitude)
	}

	// 5. Verify live enrichMonitorNodeGeo upgrades an existing coarse node with a public IP.
	coarseNode := model.MonitorNode{
		ID:         "node-coarse",
		Name:       "粗粒度旧节点",
		Role:       model.RoleAgent,
		RegionCode: "CN",
		RegionName: "中国",
		Latitude:   35.8,
		Longitude:  116.4,
		PublicIP:   "223.5.5.5",
	}
	srv.enrichMonitorNodeGeo(&coarseNode)
	if coarseNode.PublicIPGeo == nil {
		t.Fatalf("expected PublicIPGeo populated")
	}
	if coarseNode.PublicIPGeo.Latitude == 0 && coarseNode.PublicIPGeo.Longitude == 0 {
		t.Fatalf("expected PublicIPGeo fuzzy coords populated, got %+v", coarseNode.PublicIPGeo)
	}
}
