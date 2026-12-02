package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"owncore.ping/internal/model"
)

func unmarshalAppearanceSettings(raw string) (model.AppearanceSettings, error) {
	settings := model.DefaultAppearanceSettings()
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return model.AppearanceSettings{}, err
	}
	model.NormalizeAppearanceSettings(&settings)
	return settings, nil
}

// GetAppearanceSettings returns the persisted normalized site-wide appearance settings,
// defaulting to model.DefaultAppearanceSettings() when not yet configured.
func (s *Store) GetAppearanceSettings(ctx context.Context) (model.AppearanceSettings, error) {
	var raw string
	err := s.readDB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key = ?`, settingsKeyAppearance).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return model.DefaultAppearanceSettings(), nil
	}
	if err != nil {
		return model.AppearanceSettings{}, fmt.Errorf("get appearance settings: %w", err)
	}
	settings, err := unmarshalAppearanceSettings(raw)
	if err != nil {
		return model.DefaultAppearanceSettings(), nil
	}
	return settings, nil
}

// SaveAppearanceSettings validates, normalizes, and persists site-wide appearance settings.
func (s *Store) SaveAppearanceSettings(ctx context.Context, settings model.AppearanceSettings) (model.AppearanceSettings, error) {
	model.NormalizeAppearanceSettings(&settings)
	payload, err := json.Marshal(settings)
	if err != nil {
		return model.AppearanceSettings{}, err
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if _, err := s.writeDB.ExecContext(ctx,
		`INSERT INTO settings (key, value_json, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		settingsKeyAppearance, string(payload), nowRFC3339(),
	); err != nil {
		return model.AppearanceSettings{}, fmt.Errorf("save appearance settings: %w", err)
	}
	return settings, nil
}
