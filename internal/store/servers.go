package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"owncore.ping/internal/model"
)

// ListServers returns configured server targets sorted by sort_order then created_at.
func (s *Store) ListServers(ctx context.Context, onlyEnabled bool) ([]model.ServerTarget, error) {
	if cached, ok := s.cache.getServers(onlyEnabled); ok {
		return cached, nil
	}
	query := `
SELECT id, name, group_name, host, tcp_port, http_url,
       enable_tcp, enable_icmp, enable_trace, enable_http,
       probe_node_ids_json, bound_agent_id, enabled, hidden, sort_order, tags_json,
       created_at, updated_at
FROM servers
ORDER BY sort_order ASC, created_at ASC`

	rows, err := s.readDB.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list servers: %w", err)
	}
	defer rows.Close()

	all := make([]model.ServerTarget, 0)
	for rows.Next() {
		srv, err := scanServerTarget(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, srv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.cache.setServers(all)

	if !onlyEnabled {
		return all, nil
	}
	out := make([]model.ServerTarget, 0, len(all))
	for _, srv := range all {
		if srv.Enabled {
			out = append(out, srv)
		}
	}
	return out, nil
}

func (s *Store) getValidServerIDSet(ctx context.Context) (map[string]struct{}, error) {
	if valid, ok := s.cache.getValidServerIDs(); ok {
		return valid, nil
	}
	if _, err := s.ListServers(ctx, false); err != nil {
		return nil, err
	}
	if valid, ok := s.cache.getValidServerIDs(); ok {
		return valid, nil
	}
	return map[string]struct{}{}, nil
}

// ListHiddenAccessScope returns:
//   - hiddenServerIDs: all server IDs configured with Hidden=true (enabled or disabled).
//   - hiddenAgentIDs: all boundAgentIds referenced by at least one hidden server and NOT referenced by any non-hidden server.
func (s *Store) ListHiddenAccessScope(ctx context.Context) (hiddenServerIDs map[string]struct{}, hiddenAgentIDs map[string]struct{}, err error) {
	servers, err := s.ListServers(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	hiddenServerIDs = make(map[string]struct{})
	hiddenBoundAgents := make(map[string]struct{})
	publicBoundAgents := make(map[string]struct{})

	for _, srv := range servers {
		agentID := strings.TrimSpace(srv.BoundAgentID)
		if srv.Hidden {
			hiddenServerIDs[srv.ID] = struct{}{}
			if agentID != "" {
				hiddenBoundAgents[agentID] = struct{}{}
			}
		} else if agentID != "" {
			publicBoundAgents[agentID] = struct{}{}
		}
	}

	hiddenAgentIDs = make(map[string]struct{}, len(hiddenBoundAgents))
	for agentID := range hiddenBoundAgents {
		if _, sharedWithPublic := publicBoundAgents[agentID]; !sharedWithPublic {
			hiddenAgentIDs[agentID] = struct{}{}
		}
	}
	return hiddenServerIDs, hiddenAgentIDs, nil
}

// ListServersForProbe returns all enabled targets assigned to probeNodeID (or with empty probeNodeIds = all probes).
func (s *Store) ListServersForProbe(ctx context.Context, probeNodeID string) ([]model.ServerTarget, error) {
	all, err := s.ListServers(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make([]model.ServerTarget, 0, len(all))
	for _, srv := range all {
		if len(srv.ProbeNodeIDs) == 0 {
			out = append(out, srv)
			continue
		}
		for _, pid := range srv.ProbeNodeIDs {
			if pid == probeNodeID {
				out = append(out, srv)
				break
			}
		}
	}
	return out, nil
}

// GetServer fetches one target server by ID.
func (s *Store) GetServer(ctx context.Context, id string) (*model.ServerTarget, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, name, group_name, host, tcp_port, http_url,
       enable_tcp, enable_icmp, enable_trace, enable_http,
       probe_node_ids_json, bound_agent_id, enabled, hidden, sort_order, tags_json,
       created_at, updated_at
FROM servers WHERE id = ?`, id)

	srv, err := scanServerTarget(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get server %s: %w", id, err)
	}
	return &srv, nil
}

// CreateServer inserts a new monitored target server.
func (s *Store) CreateServer(ctx context.Context, srv model.ServerTarget) (model.ServerTarget, error) {
	srv = normalizeServerTarget(srv)
	if srv.Host == "" {
		return model.ServerTarget{}, errors.New("server host is required")
	}
	if srv.Name == "" {
		srv.Name = srv.Host
	}
	if srv.ID == "" {
		srv.ID = newID("srv")
	}
	nowStr := nowRFC3339()
	srv.CreatedAt = nowStr
	srv.UpdatedAt = nowStr

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if err := insertServerTx(ctx, s.writeDB, srv); err != nil {
		return model.ServerTarget{}, err
	}
	s.cache.invalidateServers()
	return srv, nil
}

// CreateServersBatch inserts multiple server targets inside a single transaction.
func (s *Store) CreateServersBatch(ctx context.Context, servers []model.ServerTarget) ([]model.ServerTarget, error) {
	if len(servers) == 0 {
		return nil, nil
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	nowStr := nowRFC3339()
	created := make([]model.ServerTarget, 0, len(servers))
	for _, item := range servers {
		srv := normalizeServerTarget(item)
		if srv.Host == "" {
			continue
		}
		if srv.Name == "" {
			srv.Name = srv.Host
		}
		if srv.ID == "" {
			srv.ID = newID("srv")
		}
		srv.CreatedAt = nowStr
		srv.UpdatedAt = nowStr
		if err := insertServerTx(ctx, tx, srv); err != nil {
			return nil, err
		}
		created = append(created, srv)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.cache.invalidateServers()
	return created, nil
}

// UpdateServer modifies an existing target server.
func (s *Store) UpdateServer(ctx context.Context, srv model.ServerTarget) (model.ServerTarget, error) {
	if strings.TrimSpace(srv.ID) == "" {
		return model.ServerTarget{}, errors.New("server id is required")
	}
	existing, err := s.GetServer(ctx, srv.ID)
	if err != nil {
		return model.ServerTarget{}, err
	}

	srv = normalizeServerTarget(srv)
	if srv.Host == "" {
		return model.ServerTarget{}, errors.New("server host is required")
	}
	if srv.Name == "" {
		srv.Name = srv.Host
	}
	srv.CreatedAt = existing.CreatedAt
	srv.UpdatedAt = nowRFC3339()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err = s.writeDB.ExecContext(ctx, `
UPDATE servers
SET name = ?, group_name = ?, host = ?, tcp_port = ?, http_url = ?,
    enable_tcp = ?, enable_icmp = ?, enable_trace = ?, enable_http = ?,
    probe_node_ids_json = ?, bound_agent_id = ?, enabled = ?, hidden = ?, sort_order = ?, tags_json = ?,
    updated_at = ?
WHERE id = ?`,
		srv.Name, srv.GroupName, srv.Host, srv.TCPPort, srv.HTTPURL,
		boolToInt(srv.EnableTCP), boolToInt(srv.EnableICMP), boolToInt(srv.EnableTrace), boolToInt(srv.EnableHTTP),
		marshalJSONOrDefault(srv.ProbeNodeIDs, "[]"),
		nullIfEmpty(srv.BoundAgentID),
		boolToInt(srv.Enabled),
		boolToInt(srv.Hidden),
		srv.SortOrder,
		marshalJSONOrDefault(srv.Tags, "[]"),
		srv.UpdatedAt,
		srv.ID,
	)
	if err != nil {
		return model.ServerTarget{}, fmt.Errorf("update server %s: %w", srv.ID, err)
	}
	s.cache.invalidateServers()
	return srv, nil
}

// DeleteServer removes a target server and cascades its samples/rollups/traces.
func (s *Store) DeleteServer(ctx context.Context, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM servers WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete server %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	s.cache.dropServer(id)
	return nil
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertServerTx(ctx context.Context, ex sqlExecer, srv model.ServerTarget) error {
	_, err := ex.ExecContext(ctx, `
INSERT INTO servers (
	id, name, group_name, host, tcp_port, http_url,
	enable_tcp, enable_icmp, enable_trace, enable_http,
	probe_node_ids_json, bound_agent_id, enabled, hidden, sort_order, tags_json,
	created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		srv.ID, srv.Name, srv.GroupName, srv.Host, srv.TCPPort, srv.HTTPURL,
		boolToInt(srv.EnableTCP), boolToInt(srv.EnableICMP), boolToInt(srv.EnableTrace), boolToInt(srv.EnableHTTP),
		marshalJSONOrDefault(srv.ProbeNodeIDs, "[]"),
		nullIfEmpty(srv.BoundAgentID),
		boolToInt(srv.Enabled),
		boolToInt(srv.Hidden),
		srv.SortOrder,
		marshalJSONOrDefault(srv.Tags, "[]"),
		srv.CreatedAt, srv.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert server %s: %w", srv.ID, err)
	}
	return nil
}

func normalizeServerTarget(srv model.ServerTarget) model.ServerTarget {
	srv.ID = strings.TrimSpace(srv.ID)
	srv.Name = strings.TrimSpace(srv.Name)
	srv.GroupName = strings.TrimSpace(srv.GroupName)
	srv.Host = strings.TrimSpace(srv.Host)
	srv.HTTPURL = strings.TrimSpace(srv.HTTPURL)
	srv.BoundAgentID = strings.TrimSpace(srv.BoundAgentID)
	if srv.TCPPort <= 0 || srv.TCPPort > 65535 {
		srv.TCPPort = 443
	}
	if srv.ProbeNodeIDs == nil {
		srv.ProbeNodeIDs = []string{}
	}
	if srv.Tags == nil {
		srv.Tags = []string{}
	}
	return srv
}

func scanServerTarget(sc rowScanner) (model.ServerTarget, error) {
	var srv model.ServerTarget
	var enableTCP, enableICMP, enableTrace, enableHTTP, enabled, hidden int
	var probeIDsJSON, tagsJSON string
	var boundAgent sql.NullString

	if err := sc.Scan(
		&srv.ID, &srv.Name, &srv.GroupName, &srv.Host, &srv.TCPPort, &srv.HTTPURL,
		&enableTCP, &enableICMP, &enableTrace, &enableHTTP,
		&probeIDsJSON, &boundAgent, &enabled, &hidden, &srv.SortOrder, &tagsJSON,
		&srv.CreatedAt, &srv.UpdatedAt,
	); err != nil {
		return model.ServerTarget{}, err
	}
	srv.EnableTCP = intToBool(enableTCP)
	srv.EnableICMP = intToBool(enableICMP)
	srv.EnableTrace = intToBool(enableTrace)
	srv.EnableHTTP = intToBool(enableHTTP)
	srv.Enabled = intToBool(enabled)
	srv.Hidden = intToBool(hidden)
	if boundAgent.Valid {
		srv.BoundAgentID = boundAgent.String
	}
	srv.ProbeNodeIDs = []string{}
	if probeIDsJSON != "" {
		_ = json.Unmarshal([]byte(probeIDsJSON), &srv.ProbeNodeIDs)
	}
	srv.Tags = []string{}
	if tagsJSON != "" {
		_ = json.Unmarshal([]byte(tagsJSON), &srv.Tags)
	}
	return srv, nil
}
