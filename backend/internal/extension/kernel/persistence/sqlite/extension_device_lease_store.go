package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrLeaseOccupied         = errors.New("extension lease already occupied")
	ErrLeaseNotOwner         = errors.New("extension lease owned by another device")
	ErrLeaseRevisionConflict = errors.New("extension lease revision conflict")
)

type ExtensionDeviceLeaseRecord struct {
	SpaceID        string          `json:"spaceId"`
	ExtensionID    string          `json:"extensionId"`
	LeaseKey       string          `json:"leaseKey"`
	OwnerDeviceID  string          `json:"ownerDeviceId"`
	OwnerSessionID string          `json:"ownerSessionId,omitempty"`
	State          string          `json:"state"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
	Revision       int64           `json:"revision"`
	ExpiresAt      *time.Time      `json:"expiresAt,omitempty"`
	UpdatedAt      time.Time       `json:"updatedAt"`
}

type ExtensionDeviceLeaseStoreRepository struct {
	db *sql.DB
}

func NewExtensionDeviceLeaseStore(db *sql.DB) *ExtensionDeviceLeaseStoreRepository {
	return &ExtensionDeviceLeaseStoreRepository{db: db}
}

func normalizeLeaseKey(leaseKey string) string {
	trimmed := strings.TrimSpace(leaseKey)
	if trimmed == "" {
		return "default"
	}
	return trimmed
}

func (r *ExtensionDeviceLeaseStoreRepository) Acquire(
	ctx context.Context,
	spaceID string,
	extensionID string,
	leaseKey string,
	ownerDeviceID string,
	ownerSessionID string,
	metadata json.RawMessage,
	ttlSeconds int,
	expectedRevision *int64,
) (*ExtensionDeviceLeaseRecord, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("sqlite: extension device lease database unavailable")
	}
	sid := strings.TrimSpace(spaceID)
	extID := strings.TrimSpace(extensionID)
	key := normalizeLeaseKey(leaseKey)
	devID := strings.TrimSpace(ownerDeviceID)
	if sid == "" || extID == "" || devID == "" {
		return nil, fmt.Errorf("sqlite: spaceId, extensionId and ownerDeviceId are required")
	}
	rawMeta := "{}"
	if len(metadata) > 0 {
		rawMeta = string(metadata)
	}
	now := time.Now().UTC()
	var expiresAt *time.Time
	if ttlSeconds > 0 {
		exp := now.Add(time.Duration(ttlSeconds) * time.Second)
		expiresAt = &exp
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("sqlite: begin lease acquire tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	var currentOwner string
	var currentState string
	var currentRev int64
	var currentExp sql.NullTime
	scanErr := tx.QueryRowContext(ctx,
		`SELECT owner_device_id, state, revision, expires_at FROM extension_device_leases WHERE space_id = ? AND extension_id = ? AND lease_key = ?`,
		sid, extID, key,
	).Scan(&currentOwner, &currentState, &currentRev, &currentExp)

	nextRev := int64(1)
	if scanErr != nil {
		if scanErr != sql.ErrNoRows {
			err = fmt.Errorf("sqlite: load extension device lease: %w", scanErr)
			return nil, err
		}
		if expectedRevision != nil && *expectedRevision != 0 {
			err = fmt.Errorf("%w: expected=%d actual=0", ErrLeaseRevisionConflict, *expectedRevision)
			return nil, err
		}
		if _, execErr := tx.ExecContext(ctx,
			`INSERT INTO extension_device_leases (space_id, extension_id, lease_key, owner_device_id, owner_session_id, state, metadata_json, revision, expires_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`,
			sid, extID, key, devID, strings.TrimSpace(ownerSessionID), rawMeta, nextRev, expiresAt, now,
		); execErr != nil {
			err = fmt.Errorf("sqlite: insert extension device lease: %w", execErr)
			return nil, err
		}
	} else {
		if expectedRevision != nil && *expectedRevision != currentRev {
			err = fmt.Errorf("%w: expected=%d actual=%d", ErrLeaseRevisionConflict, *expectedRevision, currentRev)
			return nil, err
		}
		expired := currentExp.Valid && !currentExp.Time.After(now)
		heldByOther := currentOwner != "" && currentOwner != devID && currentState != "released" && !expired
		if heldByOther {
			err = fmt.Errorf("%w: lease=%s/%s held by device %s (state=%s)", ErrLeaseOccupied, extID, key, currentOwner, currentState)
			return nil, err
		}
		nextRev = currentRev + 1
		if _, execErr := tx.ExecContext(ctx,
			`UPDATE extension_device_leases
			 SET owner_device_id = ?, owner_session_id = ?, state = 'active', metadata_json = ?, revision = ?, expires_at = ?, updated_at = ?
			 WHERE space_id = ? AND extension_id = ? AND lease_key = ?`,
			devID, strings.TrimSpace(ownerSessionID), rawMeta, nextRev, expiresAt, now, sid, extID, key,
		); execErr != nil {
			err = fmt.Errorf("sqlite: update extension device lease: %w", execErr)
			return nil, err
		}
	}

	if commitErr := tx.Commit(); commitErr != nil {
		err = fmt.Errorf("sqlite: commit extension device lease acquire: %w", commitErr)
		return nil, err
	}
	return &ExtensionDeviceLeaseRecord{
		SpaceID:        sid,
		ExtensionID:    extID,
		LeaseKey:       key,
		OwnerDeviceID:  devID,
		OwnerSessionID: strings.TrimSpace(ownerSessionID),
		State:          "active",
		Metadata:       json.RawMessage(rawMeta),
		Revision:       nextRev,
		ExpiresAt:      expiresAt,
		UpdatedAt:      now,
	}, nil
}

func (r *ExtensionDeviceLeaseStoreRepository) Release(
	ctx context.Context,
	spaceID string,
	extensionID string,
	leaseKey string,
	ownerDeviceID string,
	expectedRevision *int64,
) (*ExtensionDeviceLeaseRecord, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("sqlite: extension device lease database unavailable")
	}
	sid := strings.TrimSpace(spaceID)
	extID := strings.TrimSpace(extensionID)
	key := normalizeLeaseKey(leaseKey)
	devID := strings.TrimSpace(ownerDeviceID)
	now := time.Now().UTC()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("sqlite: begin lease release tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	var currentOwner, currentSession, currentState, rawMeta string
	var currentRev int64
	scanErr := tx.QueryRowContext(ctx,
		`SELECT owner_device_id, owner_session_id, state, metadata_json, revision FROM extension_device_leases WHERE space_id = ? AND extension_id = ? AND lease_key = ?`,
		sid, extID, key,
	).Scan(&currentOwner, &currentSession, &currentState, &rawMeta, &currentRev)
	if scanErr != nil {
		if scanErr == sql.ErrNoRows {
			_ = tx.Rollback()
			return &ExtensionDeviceLeaseRecord{
				SpaceID:     sid,
				ExtensionID: extID,
				LeaseKey:    key,
				State:       "released",
				Metadata:    json.RawMessage(`{}`),
				UpdatedAt:   now,
			}, nil
		}
		err = fmt.Errorf("sqlite: load extension device lease for release: %w", scanErr)
		return nil, err
	}
	if expectedRevision != nil && *expectedRevision != currentRev {
		err = fmt.Errorf("%w: expected=%d actual=%d", ErrLeaseRevisionConflict, *expectedRevision, currentRev)
		return nil, err
	}
	if currentState != "released" && devID != "" && currentOwner != "" && currentOwner != devID {
		err = fmt.Errorf("%w: lease=%s/%s held by device %s", ErrLeaseNotOwner, extID, key, currentOwner)
		return nil, err
	}
	nextRev := currentRev + 1
	if _, execErr := tx.ExecContext(ctx,
		`UPDATE extension_device_leases SET state = 'released', revision = ?, expires_at = NULL, updated_at = ? WHERE space_id = ? AND extension_id = ? AND lease_key = ?`,
		nextRev, now, sid, extID, key,
	); execErr != nil {
		err = fmt.Errorf("sqlite: release extension device lease: %w", execErr)
		return nil, err
	}
	if commitErr := tx.Commit(); commitErr != nil {
		err = fmt.Errorf("sqlite: commit extension device lease release: %w", commitErr)
		return nil, err
	}
	return &ExtensionDeviceLeaseRecord{
		SpaceID:        sid,
		ExtensionID:    extID,
		LeaseKey:       key,
		OwnerDeviceID:  currentOwner,
		OwnerSessionID: currentSession,
		State:          "released",
		Metadata:       json.RawMessage(rawMeta),
		Revision:       nextRev,
		UpdatedAt:      now,
	}, nil
}

func (r *ExtensionDeviceLeaseStoreRepository) Get(ctx context.Context, spaceID, extensionID, leaseKey string) (*ExtensionDeviceLeaseRecord, bool, error) {
	if r == nil || r.db == nil {
		return nil, false, fmt.Errorf("sqlite: extension device lease database unavailable")
	}
	ex := getExecutor(ctx, r.db)
	var rec ExtensionDeviceLeaseRecord
	var rawMeta string
	var exp sql.NullTime
	err := ex.QueryRowContext(ctx,
		`SELECT space_id, extension_id, lease_key, owner_device_id, owner_session_id, state, metadata_json, revision, expires_at, updated_at
		 FROM extension_device_leases WHERE space_id = ? AND extension_id = ? AND lease_key = ?`,
		strings.TrimSpace(spaceID), strings.TrimSpace(extensionID), normalizeLeaseKey(leaseKey),
	).Scan(&rec.SpaceID, &rec.ExtensionID, &rec.LeaseKey, &rec.OwnerDeviceID, &rec.OwnerSessionID, &rec.State, &rawMeta, &rec.Revision, &exp, &rec.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("sqlite: get extension device lease: %w", err)
	}
	if rawMeta == "" {
		rawMeta = "{}"
	}
	rec.Metadata = json.RawMessage(rawMeta)
	if exp.Valid {
		t := exp.Time
		rec.ExpiresAt = &t
		if rec.State != "released" && !t.After(time.Now().UTC()) {
			rec.State = "expired"
		}
	}
	return &rec, true, nil
}

func (r *ExtensionDeviceLeaseStoreRepository) ListByExtension(ctx context.Context, spaceID, extensionID string) ([]ExtensionDeviceLeaseRecord, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("sqlite: extension device lease database unavailable")
	}
	ex := getExecutor(ctx, r.db)
	rows, err := ex.QueryContext(ctx,
		`SELECT space_id, extension_id, lease_key, owner_device_id, owner_session_id, state, metadata_json, revision, expires_at, updated_at
		 FROM extension_device_leases WHERE space_id = ? AND extension_id = ? ORDER BY updated_at DESC`,
		strings.TrimSpace(spaceID), strings.TrimSpace(extensionID),
	)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list extension device leases: %w", err)
	}
	defer rows.Close()
	now := time.Now().UTC()
	items := make([]ExtensionDeviceLeaseRecord, 0)
	for rows.Next() {
		var rec ExtensionDeviceLeaseRecord
		var rawMeta string
		var exp sql.NullTime
		if err := rows.Scan(&rec.SpaceID, &rec.ExtensionID, &rec.LeaseKey, &rec.OwnerDeviceID, &rec.OwnerSessionID, &rec.State, &rawMeta, &rec.Revision, &exp, &rec.UpdatedAt); err != nil {
			return nil, fmt.Errorf("sqlite: scan extension device lease: %w", err)
		}
		if rawMeta == "" {
			rawMeta = "{}"
		}
		rec.Metadata = json.RawMessage(rawMeta)
		if exp.Valid {
			t := exp.Time
			rec.ExpiresAt = &t
			if rec.State != "released" && !t.After(now) {
				rec.State = "expired"
			}
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: iterate extension device leases: %w", err)
	}
	return items, nil
}

func (r *ExtensionDeviceLeaseStoreRepository) MarkOwnerDisconnected(ctx context.Context, spaceID, deviceID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	sid := strings.TrimSpace(spaceID)
	devID := strings.TrimSpace(deviceID)
	if sid == "" || devID == "" {
		return nil
	}
	ex := getExecutor(ctx, r.db)
	_, err := ex.ExecContext(ctx,
		`UPDATE extension_device_leases SET state = 'paused', revision = revision + 1, updated_at = ?
		 WHERE space_id = ? AND owner_device_id = ? AND state = 'active'`,
		time.Now().UTC(), sid, devID,
	)
	if err != nil {
		return fmt.Errorf("sqlite: mark extension device leases disconnected: %w", err)
	}
	return nil
}

func (r *ExtensionDeviceLeaseStoreRepository) ReconcileOwnerReady(ctx context.Context, spaceID, deviceID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	sid := strings.TrimSpace(spaceID)
	devID := strings.TrimSpace(deviceID)
	if sid == "" || devID == "" {
		return nil
	}
	now := time.Now().UTC()
	ex := getExecutor(ctx, r.db)
	_, err := ex.ExecContext(ctx,
		`UPDATE extension_device_leases SET state = 'active', revision = revision + 1, updated_at = ?
		 WHERE space_id = ? AND owner_device_id = ? AND state = 'paused' AND (expires_at IS NULL OR expires_at > ?)`,
		now, sid, devID, now,
	)
	if err != nil {
		return fmt.Errorf("sqlite: reconcile extension device leases ready: %w", err)
	}
	return nil
}
