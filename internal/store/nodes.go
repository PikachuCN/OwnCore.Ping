package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"owncore.ping/internal/model"
)

// ListNodes returns all registered monitor nodes, optionally filtered by role ("center", "probe", "agent", "both", "probers", "agents").
// For agent and both nodes, LatestHostMetric is automatically populated.
func (s *Store) ListNodes(ctx context.Context, roleFilter string) ([]model.MonitorNode, error) {
	query := `
SELECT id, name, role, token_hash, region_code, region_name, latitude, longitude,
       public_ip, status, version, capabilities_json, host_meta_json,
       last_seen_unix, last_seen_at, created_at, updated_at
FROM monitor_nodes`
	var args []any

	switch strings.TrimSpace(roleFilter) {
	case "", "all":
	case "probers":
		query += ` WHERE role IN ('center', 'probe', 'both')`
	case "agents":
		query += ` WHERE role IN ('agent', 'both')`
	default:
		query += ` WHERE role = ?`
		args = append(args, strings.TrimSpace(roleFilter))
	}

	query += ` ORDER BY CASE WHEN id = 'center' THEN 0 ELSE 1 END, created_at ASC`

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	defer rows.Close()

	nodes := make([]model.MonitorNode, 0)
	for rows.Next() {
		n, err := scanMonitorNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	latestMetrics, err := s.loadLatestHostMetricsMap(ctx)
	if err == nil && len(latestMetrics) > 0 {
		for i := range nodes {
			if m, ok := latestMetrics[nodes[i].ID]; ok {
				cp := m
				nodes[i].LatestHostMetric = &cp
			}
		}
	}
	for i := range nodes {
		s.wb.overlayNodeLiveness(&nodes[i])
	}

	return nodes, nil
}

// GetNode fetches one monitor node by ID, attaching LatestHostMetric if available.
func (s *Store) GetNode(ctx context.Context, id string) (*model.MonitorNode, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, name, role, token_hash, region_code, region_name, latitude, longitude,
       public_ip, status, version, capabilities_json, host_meta_json,
       last_seen_unix, last_seen_at, created_at, updated_at
FROM monitor_nodes WHERE id = ?`, id)

	n, err := scanMonitorNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get node %s: %w", id, err)
	}
	s.wb.overlayNodeLiveness(&n)
	if n.CanReportHostMetrics() {
		if m, mErr := s.GetLatestHostMetric(ctx, n.ID); mErr == nil && m != nil {
			n.LatestHostMetric = m
		}
	}
	return &n, nil
}

// GetNodeByToken looks up a remote Probe/Agent node using its plain Bearer token.
func (s *Store) GetNodeByToken(ctx context.Context, plainToken string) (*model.MonitorNode, error) {
	plainToken = strings.TrimSpace(plainToken)
	if plainToken == "" {
		return nil, ErrNotFound
	}
	hash := HashNodeToken(plainToken)

	row := s.readDB.QueryRowContext(ctx, `
SELECT id, name, role, token_hash, region_code, region_name, latitude, longitude,
       public_ip, status, version, capabilities_json, host_meta_json,
       last_seen_unix, last_seen_at, created_at, updated_at
FROM monitor_nodes WHERE token_hash = ? AND token_hash != ''`, hash)

	n, err := scanMonitorNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get node by token: %w", err)
	}
	return &n, nil
}

// CreateNode creates a new Probe, Agent, or Both node and returns the one-time plain Bearer token.
func (s *Store) CreateNode(ctx context.Context, node model.MonitorNode) (model.MonitorNode, string, error) {
	node.Name = strings.TrimSpace(node.Name)
	if node.Name == "" {
		return model.MonitorNode{}, "", errors.New("node name is required")
	}
	switch node.Role {
	case model.RoleProbe, model.RoleAgent, model.RoleBoth:
	default:
		return model.MonitorNode{}, "", fmt.Errorf("invalid node role %q (must be probe, agent, or both)", node.Role)
	}
	if strings.TrimSpace(node.ID) == "" {
		node.ID = newID("node")
	}
	if node.ID == model.DefaultCenterNodeID {
		return model.MonitorNode{}, "", ErrProtectedNode
	}

	plainToken, tokenHash, err := GenerateNodeToken()
	if err != nil {
		return model.MonitorNode{}, "", fmt.Errorf("generate node token: %w", err)
	}

	node.RegionCode = strings.ToUpper(strings.TrimSpace(node.RegionCode))
	node.RegionName = strings.TrimSpace(node.RegionName)
	node.Status = model.NodeStatusOffline
	node.TokenHash = tokenHash
	nowStr := nowRFC3339()
	node.CreatedAt = nowStr
	node.UpdatedAt = nowStr

	capsJSON := marshalJSONOrDefault(node.Capabilities, "{}")
	metaJSON := ""
	if node.HostMeta != nil {
		metaJSON = marshalJSONOrDefault(node.HostMeta, "")
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err = s.writeDB.ExecContext(ctx, `
INSERT INTO monitor_nodes (
	id, name, role, token_hash, region_code, region_name, latitude, longitude,
	public_ip, status, version, capabilities_json, host_meta_json,
	last_seen_unix, last_seen_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, '', ?, ?)`,
		node.ID, node.Name, node.Role, node.TokenHash,
		node.RegionCode, node.RegionName, node.Latitude, node.Longitude,
		node.PublicIP, node.Status, node.Version, capsJSON, metaJSON,
		node.CreatedAt, node.UpdatedAt,
	)
	if err != nil {
		return model.MonitorNode{}, "", fmt.Errorf("insert node: %w", err)
	}
	return node, plainToken, nil
}

// UpdateNode modifies metadata (name, role, region, coordinates) of an existing node.
func (s *Store) UpdateNode(ctx context.Context, node model.MonitorNode) (model.MonitorNode, error) {
	if strings.TrimSpace(node.ID) == "" {
		return model.MonitorNode{}, errors.New("node id is required")
	}
	existing, err := s.GetNode(ctx, node.ID)
	if err != nil {
		return model.MonitorNode{}, err
	}

	if strings.TrimSpace(node.Name) != "" {
		existing.Name = strings.TrimSpace(node.Name)
	}
	if existing.ID != model.DefaultCenterNodeID {
		switch node.Role {
		case model.RoleProbe, model.RoleAgent, model.RoleBoth:
			existing.Role = node.Role
		case "":
		default:
			return model.MonitorNode{}, fmt.Errorf("invalid node role %q", node.Role)
		}
	}
	existing.RegionCode = strings.ToUpper(strings.TrimSpace(node.RegionCode))
	existing.RegionName = strings.TrimSpace(node.RegionName)
	existing.Latitude = node.Latitude
	existing.Longitude = node.Longitude
	existing.UpdatedAt = nowRFC3339()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err = s.writeDB.ExecContext(ctx, `
UPDATE monitor_nodes
SET name = ?, role = ?, region_code = ?, region_name = ?, latitude = ?, longitude = ?, updated_at = ?
WHERE id = ?`,
		existing.Name, existing.Role, existing.RegionCode, existing.RegionName,
		existing.Latitude, existing.Longitude, existing.UpdatedAt, existing.ID,
	)
	if err != nil {
		return model.MonitorNode{}, fmt.Errorf("update node: %w", err)
	}
	return *existing, nil
}

// DeleteNode deletes a non-center node (cascading its samples/traces/host_metrics and nulling bound_agent_id).
func (s *Store) DeleteNode(ctx context.Context, id string) error {
	if id == model.DefaultCenterNodeID {
		return ErrProtectedNode
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM monitor_nodes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete node %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	s.wb.dropNode(id)
	s.cache.dropNode(id)
	return nil
}

// RotateNodeToken generates a new Bearer token for a remote node and invalidates the old token.
func (s *Store) RotateNodeToken(ctx context.Context, id string) (string, error) {
	if id == model.DefaultCenterNodeID {
		return "", ErrProtectedNode
	}
	plainToken, tokenHash, err := GenerateNodeToken()
	if err != nil {
		return "", err
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx,
		`UPDATE monitor_nodes SET token_hash = ?, updated_at = ? WHERE id = ?`,
		tokenHash, nowRFC3339(), id,
	)
	if err != nil {
		return "", fmt.Errorf("rotate token for %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return "", ErrNotFound
	}
	return plainToken, nil
}

// UpdateNodeHeartbeat updates connection liveness, version, public IP, capabilities, and static HostMeta.
func (s *Store) UpdateNodeHeartbeat(
	ctx context.Context,
	nodeID, status, version, publicIP string,
	caps *model.NodeCapabilities,
	meta *model.HostMeta,
	seenUnix int64,
) error {
	if seenUnix <= 0 {
		seenUnix = time.Now().UTC().Unix()
	}
	seenAt := unixToRFC3339(seenUnix)
	nowStr := nowRFC3339()

	s.wb.clearNodeHeartbeat(nodeID)

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var curVersion, curIP, curCaps, curMeta string
	err := s.writeDB.QueryRowContext(ctx,
		`SELECT version, public_ip, capabilities_json, host_meta_json FROM monitor_nodes WHERE id = ?`,
		nodeID,
	).Scan(&curVersion, &curIP, &curCaps, &curMeta)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("load node %s for heartbeat: %w", nodeID, err)
	}

	if strings.TrimSpace(version) != "" {
		curVersion = strings.TrimSpace(version)
	}
	if incomingIP := strings.TrimSpace(publicIP); incomingIP != "" {
		// Always prefer a public IP over a private/loopback IP:
		// accept any incoming public IP, and never overwrite an existing public IP with a non-public one.
		if isPublicIPString(incomingIP) || !isPublicIPString(curIP) {
			curIP = incomingIP
		}
	}
	if caps != nil {
		curCaps = marshalJSONOrDefault(caps, "{}")
	}
	if meta != nil {
		curMeta = marshalJSONOrDefault(meta, "")
	}
	if status == "" {
		status = model.NodeStatusOnline
	}

	_, err = s.writeDB.ExecContext(ctx, `
UPDATE monitor_nodes
SET status = ?, version = ?, public_ip = ?, capabilities_json = ?, host_meta_json = ?,
    last_seen_unix = ?, last_seen_at = ?, updated_at = ?
WHERE id = ?`,
		status, curVersion, curIP, curCaps, curMeta,
		seenUnix, seenAt, nowStr, nodeID,
	)
	if err != nil {
		return fmt.Errorf("update node heartbeat %s: %w", nodeID, err)
	}
	return nil
}

// UpdateNodeAutoGeo updates a node's region code, city-level region name, and fuzzy coordinates
// derived from its public IP when shouldUpdate returns true (or when force is true).
// For the built-in center node, it also keeps global SystemSettings center geo fields in sync
// when they are still coarse/default so unrelated settings saves do not revert auto-detected city coords.
func (s *Store) UpdateNodeAutoGeo(
	ctx context.Context,
	nodeID, regionCode, regionName string,
	lat, lon float64,
	force bool,
	shouldUpdate func(curCode, curName string, curLat, curLon float64) bool,
) (bool, error) {
	regionCode = strings.ToUpper(strings.TrimSpace(regionCode))
	regionName = strings.TrimSpace(regionName)
	if regionCode == "" && regionName == "" {
		return false, nil
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var curCode, curName string
	var curLat, curLon float64
	err := s.writeDB.QueryRowContext(ctx,
		`SELECT region_code, region_name, latitude, longitude FROM monitor_nodes WHERE id = ?`,
		nodeID,
	).Scan(&curCode, &curName, &curLat, &curLon)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("load node %s for auto geo: %w", nodeID, err)
	}

	if !force {
		if shouldUpdate != nil && !shouldUpdate(curCode, curName, curLat, curLon) {
			return false, nil
		}
	}

	if regionCode == "" {
		regionCode = curCode
	}
	if regionName == "" {
		regionName = curName
	}

	// Skip no-op writes if values are already identical.
	if curCode == regionCode && curName == regionName &&
		nearlyEqualFloat(curLat, lat, 0.0005) && nearlyEqualFloat(curLon, lon, 0.0005) {
		return false, nil
	}

	nowStr := nowRFC3339()
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
UPDATE monitor_nodes
SET region_code = ?, region_name = ?, latitude = ?, longitude = ?, updated_at = ?
WHERE id = ?`,
		regionCode, regionName, lat, lon, nowStr, nodeID,
	); err != nil {
		return false, fmt.Errorf("update node auto geo %s: %w", nodeID, err)
	}

	// Keep settings.centerRegion* aligned when auto-locating the built-in Center node.
	if nodeID == model.DefaultCenterNodeID {
		var raw string
		if scanErr := tx.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeySystem).Scan(&raw); scanErr == nil && raw != "" {
			if cfg, parseErr := unmarshalSystemSettings(raw); parseErr == nil {
				if force || shouldUpdate == nil || shouldUpdate(cfg.CenterRegionCode, cfg.CenterRegionName, cfg.CenterLatitude, cfg.CenterLongitude) {
					cfg.CenterRegionCode = regionCode
					cfg.CenterRegionName = regionName
					cfg.CenterLatitude = lat
					cfg.CenterLongitude = lon
					if payload, mErr := json.Marshal(cfg.Normalize()); mErr == nil {
						_, _ = tx.ExecContext(ctx,
							`UPDATE settings SET value_json = ?, updated_at = ? WHERE key = ?`,
							string(payload), nowStr, settingsKeySystem,
						)
					}
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	if nodeID == model.DefaultCenterNodeID {
		s.cache.invalidateSettings()
	}
	return true, nil
}

func nearlyEqualFloat(a, b, eps float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff < eps
}

// MarkStaleNodesOffline transitions non-center online nodes whose last_seen_unix < olderThanUnix
// to offline and returns the nodes that changed state so alerts can be emitted.
func (s *Store) MarkStaleNodesOffline(ctx context.Context, olderThanUnix int64) ([]model.MonitorNode, error) {
	// Flush buffered heartbeats first so recently-active nodes with throttled DB writes are never marked stale.
	if s.wb != nil {
		s.wb.flushHeartbeats(ctx)
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	rows, err := s.writeDB.QueryContext(ctx, `
SELECT id, name, role, token_hash, region_code, region_name, latitude, longitude,
       public_ip, status, version, capabilities_json, host_meta_json,
       last_seen_unix, last_seen_at, created_at, updated_at
FROM monitor_nodes
WHERE id != ? AND status = ? AND last_seen_unix < ?`,
		model.DefaultCenterNodeID, model.NodeStatusOnline, olderThanUnix,
	)
	if err != nil {
		return nil, fmt.Errorf("query stale nodes: %w", err)
	}
	var stale []model.MonitorNode
	for rows.Next() {
		n, scanErr := scanMonitorNode(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		// Double-check live in-memory heartbeat in case one arrived right after flushHeartbeats.
		if s.wb != nil && s.wb.latestHeartbeatUnix(n.ID) >= olderThanUnix {
			continue
		}
		stale = append(stale, n)
	}
	rows.Close()
	if len(stale) == 0 {
		return nil, nil
	}

	nowStr := nowRFC3339()
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	for i := range stale {
		if _, err := tx.ExecContext(ctx,
			`UPDATE monitor_nodes SET status = ?, updated_at = ? WHERE id = ?`,
			model.NodeStatusOffline, nowStr, stale[i].ID,
		); err != nil {
			return nil, err
		}
		stale[i].Status = model.NodeStatusOffline
		stale[i].UpdatedAt = nowStr
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return stale, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMonitorNode(sc rowScanner) (model.MonitorNode, error) {
	var n model.MonitorNode
	var capsJSON, metaJSON string
	if err := sc.Scan(
		&n.ID, &n.Name, &n.Role, &n.TokenHash,
		&n.RegionCode, &n.RegionName, &n.Latitude, &n.Longitude,
		&n.PublicIP, &n.Status, &n.Version, &capsJSON, &metaJSON,
		&n.LastSeenUnix, &n.LastSeenAt, &n.CreatedAt, &n.UpdatedAt,
	); err != nil {
		return model.MonitorNode{}, err
	}
	if capsJSON != "" {
		_ = json.Unmarshal([]byte(capsJSON), &n.Capabilities)
	}
	if metaJSON != "" {
		var hm model.HostMeta
		if json.Unmarshal([]byte(metaJSON), &hm) == nil {
			n.HostMeta = &hm
		}
	}
	return n, nil
}

var storeNonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("100::/64"),
}

func isPublicIPString(ipStr string) bool {
	clean := strings.TrimSpace(ipStr)
	if strings.HasPrefix(clean, "[") && strings.HasSuffix(clean, "]") {
		clean = clean[1 : len(clean)-1]
	}
	if clean == "" {
		return false
	}
	addr, err := netip.ParseAddr(clean)
	if err != nil || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, p := range storeNonPublicPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}
