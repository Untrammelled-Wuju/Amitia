package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type ExtensionDeviceStateRecord struct {
	SpaceID     string          `json:"spaceId"`
	ExtensionID string          `json:"extensionId"`
	DeviceID    string          `json:"deviceId"`
	StateKey    string          `json:"stateKey"`
	Value       json.RawMessage `json:"value"`
	Revision    int64           `json:"revision"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

type ExtensionDeviceStateStoreRepository struct {
	db *sql.DB
}

func NewExtensionDeviceStateStore(db *sql.DB) *ExtensionDeviceStateStoreRepository {
	return &ExtensionDeviceStateStoreRepository{db: db}
}

func (r *ExtensionDeviceStateStoreRepository) Get(ctx context.Context, spaceID, extensionID, deviceID, stateKey string) (*ExtensionDeviceStateRecord, bool, error) {
	if r == nil || r.db == nil {
		return nil, false, fmt.Errorf("sqlite: extension device state database unavailable")
	}
	ex := getExecutor(ctx, r.db)
	var raw string
	var revision int64
	var updatedAt time.Time
	err := ex.QueryRowContext(ctx,
		`SELECT value_json, revision, updated_at FROM extension_device_states WHERE space_id = ? AND extension_id = ? AND device_id = ? AND state_key = ?`,
		strings.TrimSpace(spaceID), strings.TrimSpace(extensionID), strings.TrimSpace(deviceID), strings.TrimSpace(stateKey),
	).Scan(&raw, &revision, &updatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("sqlite: query extension device state: %w", err)
	}
	return &ExtensionDeviceStateRecord{
		SpaceID:     strings.TrimSpace(spaceID),
		ExtensionID: strings.TrimSpace(extensionID),
		DeviceID:    strings.TrimSpace(deviceID),
		StateKey:    strings.TrimSpace(stateKey),
		Value:       json.RawMessage(raw),
		Revision:    revision,
		UpdatedAt:   updatedAt,
	}, true, nil
}

func (r *ExtensionDeviceStateStoreRepository) Set(ctx context.Context, spaceID, extensionID, deviceID, stateKey string, value json.RawMessage) (*ExtensionDeviceStateRecord, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("sqlite: extension device state database unavailable")
	}
	spaceID = strings.TrimSpace(spaceID)
	extensionID = strings.TrimSpace(extensionID)
	deviceID = strings.TrimSpace(deviceID)
	stateKey = strings.TrimSpace(stateKey)
	if spaceID == "" || extensionID == "" || deviceID == "" || stateKey == "" {
		return nil, fmt.Errorf("sqlite: spaceId, extensionId, deviceId and stateKey are required")
	}
	if len(value) == 0 {
		value = json.RawMessage(`null`)
	}
	now := time.Now().UTC()
	ex := getExecutor(ctx, r.db)
	if _, err := ex.ExecContext(ctx, `
		INSERT INTO extension_device_states (space_id, extension_id, device_id, state_key, value_json, revision, updated_at)
		VALUES (?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT(space_id, extension_id, device_id, state_key) DO UPDATE SET
			value_json = excluded.value_json,
			revision = extension_device_states.revision + 1,
			updated_at = excluded.updated_at
	`, spaceID, extensionID, deviceID, stateKey, string(value), now); err != nil {
		return nil, fmt.Errorf("sqlite: upsert extension device state: %w", err)
	}
	rec, _, err := r.Get(ctx, spaceID, extensionID, deviceID, stateKey)
	if err != nil {
		return nil, err
	}
	return rec, nil
}

func (r *ExtensionDeviceStateStoreRepository) List(ctx context.Context, spaceID, extensionID, deviceID string) ([]ExtensionDeviceStateRecord, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("sqlite: extension device state database unavailable")
	}
	ex := getExecutor(ctx, r.db)
	spaceID = strings.TrimSpace(spaceID)
	extensionID = strings.TrimSpace(extensionID)
	deviceID = strings.TrimSpace(deviceID)
	query := `SELECT space_id, extension_id, device_id, state_key, value_json, revision, updated_at FROM extension_device_states WHERE space_id = ? AND extension_id = ?`
	args := []any{spaceID, extensionID}
	if deviceID != "" {
		query += ` AND device_id = ?`
		args = append(args, deviceID)
	}
	query += ` ORDER BY updated_at DESC`
	rows, err := ex.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list extension device states: %w", err)
	}
	defer rows.Close()
	items := make([]ExtensionDeviceStateRecord, 0)
	for rows.Next() {
		var rec ExtensionDeviceStateRecord
		var raw string
		if err := rows.Scan(&rec.SpaceID, &rec.ExtensionID, &rec.DeviceID, &rec.StateKey, &raw, &rec.Revision, &rec.UpdatedAt); err != nil {
			return nil, fmt.Errorf("sqlite: scan extension device state: %w", err)
		}
		rec.Value = json.RawMessage(raw)
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: iterate extension device states: %w", err)
	}
	return items, nil
}
