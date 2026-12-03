package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"owncore.ping/internal/model"
)

// ListAlertRules returns configured alert rules.
func (s *Store) ListAlertRules(ctx context.Context, onlyEnabled bool) ([]model.AlertRule, error) {
	if cached, ok := s.cache.getAlertRules(onlyEnabled); ok {
		return cached, nil
	}
	query := `
SELECT id, name, rule_type, scope_json, threshold, consecutive, cooldown_sec,
       channel_ids_json, notify_recovery, enabled, created_at, updated_at
FROM alert_rules
ORDER BY created_at ASC`

	rows, err := s.readDB.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list alert rules: %w", err)
	}
	defer rows.Close()

	all := make([]model.AlertRule, 0)
	for rows.Next() {
		r, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.cache.setAlertRules(all)

	if !onlyEnabled {
		return all, nil
	}
	out := make([]model.AlertRule, 0, len(all))
	for _, r := range all {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out, nil
}

// GetAlertRule fetches a single alert rule by ID.
func (s *Store) GetAlertRule(ctx context.Context, id string) (*model.AlertRule, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, name, rule_type, scope_json, threshold, consecutive, cooldown_sec,
       channel_ids_json, notify_recovery, enabled, created_at, updated_at
FROM alert_rules WHERE id = ?`, id)

	r, err := scanAlertRule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get alert rule %s: %w", id, err)
	}
	return &r, nil
}

// CreateAlertRule inserts a new alert rule.
func (s *Store) CreateAlertRule(ctx context.Context, rule model.AlertRule) (model.AlertRule, error) {
	rule = normalizeAlertRule(rule)
	if rule.Name == "" || rule.RuleType == "" {
		return model.AlertRule{}, errors.New("alert rule name and ruleType are required")
	}
	if rule.ID == "" {
		rule.ID = newID("rule")
	}
	nowStr := nowRFC3339()
	rule.CreatedAt = nowStr
	rule.UpdatedAt = nowStr

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err := s.writeDB.ExecContext(ctx, `
INSERT INTO alert_rules (
	id, name, rule_type, scope_json, threshold, consecutive, cooldown_sec,
	channel_ids_json, notify_recovery, enabled, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rule.ID, rule.Name, rule.RuleType,
		marshalJSONOrDefault(rule.Scope, "{}"),
		rule.Threshold, rule.Consecutive, rule.CooldownSec,
		marshalJSONOrDefault(rule.ChannelIDs, "[]"),
		boolToInt(rule.NotifyRecovery), boolToInt(rule.Enabled),
		rule.CreatedAt, rule.UpdatedAt,
	)
	if err != nil {
		return model.AlertRule{}, fmt.Errorf("insert alert rule: %w", err)
	}
	s.cache.invalidateAlertRules()
	return rule, nil
}

// UpdateAlertRule updates an existing alert rule.
func (s *Store) UpdateAlertRule(ctx context.Context, rule model.AlertRule) (model.AlertRule, error) {
	if strings.TrimSpace(rule.ID) == "" {
		return model.AlertRule{}, errors.New("alert rule id is required")
	}
	existing, err := s.GetAlertRule(ctx, rule.ID)
	if err != nil {
		return model.AlertRule{}, err
	}

	rule = normalizeAlertRule(rule)
	if rule.Name == "" || rule.RuleType == "" {
		return model.AlertRule{}, errors.New("alert rule name and ruleType are required")
	}
	rule.CreatedAt = existing.CreatedAt
	rule.UpdatedAt = nowRFC3339()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err = s.writeDB.ExecContext(ctx, `
UPDATE alert_rules
SET name = ?, rule_type = ?, scope_json = ?, threshold = ?, consecutive = ?, cooldown_sec = ?,
    channel_ids_json = ?, notify_recovery = ?, enabled = ?, updated_at = ?
WHERE id = ?`,
		rule.Name, rule.RuleType,
		marshalJSONOrDefault(rule.Scope, "{}"),
		rule.Threshold, rule.Consecutive, rule.CooldownSec,
		marshalJSONOrDefault(rule.ChannelIDs, "[]"),
		boolToInt(rule.NotifyRecovery), boolToInt(rule.Enabled),
		rule.UpdatedAt, rule.ID,
	)
	if err != nil {
		return model.AlertRule{}, fmt.Errorf("update alert rule %s: %w", rule.ID, err)
	}
	s.cache.invalidateAlertRules()
	return rule, nil
}

// DeleteAlertRule deletes an alert rule by ID.
func (s *Store) DeleteAlertRule(ctx context.Context, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM alert_rules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete alert rule %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	s.cache.invalidateAlertRules()
	return nil
}

// ListAlertChannels returns configured outbound alert notification channels.
func (s *Store) ListAlertChannels(ctx context.Context, onlyEnabled bool) ([]model.AlertChannel, error) {
	if cached, ok := s.cache.getAlertChannels(onlyEnabled); ok {
		return cached, nil
	}
	query := `
SELECT id, name, channel_type, config_json, enabled, created_at, updated_at
FROM alert_channels
ORDER BY created_at ASC`

	rows, err := s.readDB.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list alert channels: %w", err)
	}
	defer rows.Close()

	all := make([]model.AlertChannel, 0)
	for rows.Next() {
		ch, err := scanAlertChannel(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.cache.setAlertChannels(all)

	if !onlyEnabled {
		return all, nil
	}
	out := make([]model.AlertChannel, 0, len(all))
	for _, ch := range all {
		if ch.Enabled {
			out = append(out, ch)
		}
	}
	return out, nil
}

// GetAlertChannel fetches one alert channel by ID.
func (s *Store) GetAlertChannel(ctx context.Context, id string) (*model.AlertChannel, error) {
	row := s.readDB.QueryRowContext(ctx, `
SELECT id, name, channel_type, config_json, enabled, created_at, updated_at
FROM alert_channels WHERE id = ?`, id)

	ch, err := scanAlertChannel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get alert channel %s: %w", id, err)
	}
	return &ch, nil
}

// CreateAlertChannel inserts a new notification channel.
func (s *Store) CreateAlertChannel(ctx context.Context, ch model.AlertChannel) (model.AlertChannel, error) {
	ch.Name = strings.TrimSpace(ch.Name)
	ch.ChannelType = strings.TrimSpace(ch.ChannelType)
	if ch.Name == "" || ch.ChannelType == "" {
		return model.AlertChannel{}, errors.New("channel name and channelType are required")
	}
	if ch.ID == "" {
		ch.ID = newID("chan")
	}
	if ch.Config == nil {
		ch.Config = map[string]any{}
	}
	nowStr := nowRFC3339()
	ch.CreatedAt = nowStr
	ch.UpdatedAt = nowStr

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err := s.writeDB.ExecContext(ctx, `
INSERT INTO alert_channels (id, name, channel_type, config_json, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ch.ID, ch.Name, ch.ChannelType, marshalJSONOrDefault(ch.Config, "{}"),
		boolToInt(ch.Enabled), ch.CreatedAt, ch.UpdatedAt,
	)
	if err != nil {
		return model.AlertChannel{}, fmt.Errorf("insert alert channel: %w", err)
	}
	s.cache.invalidateAlertChannels()
	return ch, nil
}

// UpdateAlertChannel updates an existing notification channel.
func (s *Store) UpdateAlertChannel(ctx context.Context, ch model.AlertChannel) (model.AlertChannel, error) {
	if strings.TrimSpace(ch.ID) == "" {
		return model.AlertChannel{}, errors.New("channel id is required")
	}
	existing, err := s.GetAlertChannel(ctx, ch.ID)
	if err != nil {
		return model.AlertChannel{}, err
	}

	ch.Name = strings.TrimSpace(ch.Name)
	ch.ChannelType = strings.TrimSpace(ch.ChannelType)
	if ch.Name == "" || ch.ChannelType == "" {
		return model.AlertChannel{}, errors.New("channel name and channelType are required")
	}
	if ch.Config == nil {
		ch.Config = map[string]any{}
	}
	ch.CreatedAt = existing.CreatedAt
	ch.UpdatedAt = nowRFC3339()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err = s.writeDB.ExecContext(ctx, `
UPDATE alert_channels
SET name = ?, channel_type = ?, config_json = ?, enabled = ?, updated_at = ?
WHERE id = ?`,
		ch.Name, ch.ChannelType, marshalJSONOrDefault(ch.Config, "{}"),
		boolToInt(ch.Enabled), ch.UpdatedAt, ch.ID,
	)
	if err != nil {
		return model.AlertChannel{}, fmt.Errorf("update alert channel %s: %w", ch.ID, err)
	}
	s.cache.invalidateAlertChannels()
	return ch, nil
}

// DeleteAlertChannel deletes a notification channel by ID.
func (s *Store) DeleteAlertChannel(ctx context.Context, id string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM alert_channels WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete alert channel %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	s.cache.invalidateAlertChannels()
	return nil
}

// InsertAlertEvent records an emitted alert or recovery event.
func (s *Store) InsertAlertEvent(ctx context.Context, ev model.AlertEvent) (model.AlertEvent, error) {
	if ev.TsUnix <= 0 {
		ev.TsUnix = time.Now().UTC().Unix()
	}
	ev.Timestamp = unixToRFC3339(ev.TsUnix)

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	res, err := s.writeDB.ExecContext(ctx, `
INSERT INTO alert_events (
	rule_id, rule_name, target_id, target_name, probe_node_id, probe_node_name,
	event_type, severity, title, detail, metric_value, ts_unix
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullIfEmpty(ev.RuleID), ev.RuleName, ev.TargetID, ev.TargetName,
		ev.ProbeNodeID, ev.ProbeNodeName, ev.EventType, ev.Severity,
		ev.Title, ev.Detail, ev.MetricValue, ev.TsUnix,
	)
	if err != nil {
		return model.AlertEvent{}, fmt.Errorf("insert alert event: %w", err)
	}
	ev.ID, _ = res.LastInsertId()
	return ev, nil
}

// ListAlertEvents returns recent alert events sorted newest-first, optionally filtered by targetID and start time.
func (s *Store) ListAlertEvents(ctx context.Context, limit int, targetID string, fromUnix int64) ([]model.AlertEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	var conds []string
	var args []any
	if strings.TrimSpace(targetID) != "" {
		conds = append(conds, `target_id = ?`)
		args = append(args, strings.TrimSpace(targetID))
	}
	if fromUnix > 0 {
		conds = append(conds, `ts_unix >= ?`)
		args = append(args, fromUnix)
	}

	query := `
SELECT id, rule_id, rule_name, target_id, target_name, probe_node_id, probe_node_name,
       event_type, severity, title, detail, metric_value, ts_unix
FROM alert_events`
	if len(conds) > 0 {
		query += ` WHERE ` + strings.Join(conds, ` AND `)
	}
	query += ` ORDER BY ts_unix DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list alert events: %w", err)
	}
	defer rows.Close()

	out := make([]model.AlertEvent, 0)
	for rows.Next() {
		var ev model.AlertEvent
		var ruleID sql.NullString
		if err := rows.Scan(
			&ev.ID, &ruleID, &ev.RuleName, &ev.TargetID, &ev.TargetName,
			&ev.ProbeNodeID, &ev.ProbeNodeName, &ev.EventType, &ev.Severity,
			&ev.Title, &ev.Detail, &ev.MetricValue, &ev.TsUnix,
		); err != nil {
			return nil, err
		}
		if ruleID.Valid {
			ev.RuleID = ruleID.String
		}
		ev.Timestamp = unixToRFC3339(ev.TsUnix)
		out = append(out, ev)
	}
	return out, rows.Err()
}

func normalizeAlertRule(r model.AlertRule) model.AlertRule {
	r.ID = strings.TrimSpace(r.ID)
	r.Name = strings.TrimSpace(r.Name)
	r.RuleType = strings.TrimSpace(r.RuleType)
	if r.Consecutive < 1 {
		r.Consecutive = 1
	}
	if r.CooldownSec < 0 {
		r.CooldownSec = 0
	}
	if r.ChannelIDs == nil {
		r.ChannelIDs = []string{}
	}
	return r
}

func scanAlertRule(sc rowScanner) (model.AlertRule, error) {
	var r model.AlertRule
	var scopeJSON, chanJSON string
	var notifyRecovery, enabled int
	if err := sc.Scan(
		&r.ID, &r.Name, &r.RuleType, &scopeJSON, &r.Threshold, &r.Consecutive, &r.CooldownSec,
		&chanJSON, &notifyRecovery, &enabled, &r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return model.AlertRule{}, err
	}
	r.NotifyRecovery = intToBool(notifyRecovery)
	r.Enabled = intToBool(enabled)
	if scopeJSON != "" {
		_ = json.Unmarshal([]byte(scopeJSON), &r.Scope)
	}
	r.ChannelIDs = []string{}
	if chanJSON != "" {
		_ = json.Unmarshal([]byte(chanJSON), &r.ChannelIDs)
	}
	return r, nil
}

func scanAlertChannel(sc rowScanner) (model.AlertChannel, error) {
	var ch model.AlertChannel
	var cfgJSON string
	var enabled int
	if err := sc.Scan(
		&ch.ID, &ch.Name, &ch.ChannelType, &cfgJSON, &enabled, &ch.CreatedAt, &ch.UpdatedAt,
	); err != nil {
		return model.AlertChannel{}, err
	}
	ch.Enabled = intToBool(enabled)
	ch.Config = map[string]any{}
	if cfgJSON != "" {
		_ = json.Unmarshal([]byte(cfgJSON), &ch.Config)
	}
	return ch, nil
}
