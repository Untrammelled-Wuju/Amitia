package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

var (
	ErrUndoInvalid         = errors.New("workspace: undo snapshot invalid")
	ErrUndoIrreversible    = errors.New("workspace: undo snapshot contains an irreversible effect")
	ErrUndoDuplicate       = errors.New("workspace: undo snapshot already recorded")
	ErrUndoNotFound        = errors.New("workspace: undo snapshot not found")
	ErrUndoOwnerMismatch   = errors.New("workspace: undo actor does not own the snapshot")
	ErrUndoScopeMismatch   = errors.New("workspace: undo crosses the snapshot scope")
	ErrUndoSessionMismatch = errors.New("workspace: undo crosses the snapshot session")
	ErrUndoExpired         = errors.New("workspace: undo snapshot has expired")
	ErrUndoConsumed        = errors.New("workspace: undo snapshot was already consumed")
	ErrUndoIntegrity       = errors.New("workspace: undo snapshot content was tampered with")
	ErrUndoUnknown         = errors.New("workspace: undo outcome is unknown")
)

type UndoEffect struct {
	Target        string
	Before        []byte
	After         []byte
	Reversible    bool
	BeforeExists  bool
	AfterRevision int64
}

type UndoSnapshot struct {
	ID           string
	OwnerID      string
	Scope        string
	SessionID    string
	Operation    string
	Effects      []UndoEffect
	CreatedAt    time.Time
	ExpiresAt    time.Time
	BeforeHash   string
	AfterHash    string
	Consumed     bool
	Unknown      bool
	UnknownError error
}

type UndoResult struct {
	SnapshotID string
	Operation  string
	Restored   map[string][]byte
}

type UndoSnapshotRecord struct {
	ID           string    `gorm:"column:id;primaryKey"`
	OwnerID      string    `gorm:"column:owner_id;not null;index"`
	Scope        string    `gorm:"column:scope;not null"`
	SessionID    string    `gorm:"column:session_id;not null"`
	Operation    string    `gorm:"column:operation;not null"`
	EffectsJSON  string    `gorm:"column:effects_json;not null"`
	CreatedAt    time.Time `gorm:"column:created_at;not null"`
	ExpiresAt    time.Time `gorm:"column:expires_at;not null"`
	BeforeHash   string    `gorm:"column:before_hash;not null"`
	AfterHash    string    `gorm:"column:after_hash;not null"`
	Consumed     bool      `gorm:"column:consumed;not null;default:false"`
	Unknown      bool      `gorm:"column:unknown_outcome;not null;default:false"`
	UnknownError string    `gorm:"column:unknown_error"`
}

func (UndoSnapshotRecord) TableName() string {
	return "workspace_undo_snapshots"
}

type UndoRegistry struct {
	mu        sync.Mutex
	db        *gorm.DB
	snapshots map[string]*UndoSnapshot
	now       func() time.Time
	ttl       time.Duration
}

func NewUndoRegistry() *UndoRegistry {
	return &UndoRegistry{snapshots: make(map[string]*UndoSnapshot), now: time.Now, ttl: 10 * time.Minute}
}

func NewPersistentUndoRegistry(db *gorm.DB) (*UndoRegistry, error) {
	reg := NewUndoRegistry()
	if db == nil {
		return reg, nil
	}
	if err := db.AutoMigrate(&UndoSnapshotRecord{}); err != nil {
		return nil, fmt.Errorf("workspace: migrate undo snapshots: %w", err)
	}
	reg.db = db
	return reg, nil
}

func hashUndoEffects(effects []UndoEffect, takeBefore bool) string {
	parts := make([]string, 0, len(effects))
	for _, effect := range effects {
		content := effect.After
		if takeBefore {
			content = effect.Before
		}
		sum := sha256.Sum256(content)
		parts = append(parts, fmt.Sprintf("%s|%s|%t|%d", effect.Target, hex.EncodeToString(sum[:]), effect.BeforeExists, effect.AfterRevision))
	}
	sort.Strings(parts)
	total := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(total[:])
}

func (r *UndoRegistry) Record(ctx context.Context, snapshot UndoSnapshot) (UndoSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return UndoSnapshot{}, err
	}
	if strings.TrimSpace(snapshot.ID) == "" || strings.TrimSpace(snapshot.OwnerID) == "" || strings.TrimSpace(snapshot.Scope) == "" || strings.TrimSpace(snapshot.SessionID) == "" || strings.TrimSpace(snapshot.Operation) == "" {
		return UndoSnapshot{}, fmt.Errorf("%w: id, owner, scope, session and operation are required", ErrUndoInvalid)
	}
	if len(snapshot.Effects) == 0 || len(snapshot.Effects) > 8 {
		return UndoSnapshot{}, fmt.Errorf("%w: effects=%d", ErrUndoInvalid, len(snapshot.Effects))
	}
	for _, effect := range snapshot.Effects {
		if strings.TrimSpace(effect.Target) == "" {
			return UndoSnapshot{}, fmt.Errorf("%w: effect target is empty", ErrUndoInvalid)
		}
		if !effect.Reversible {
			return UndoSnapshot{}, fmt.Errorf("%w: target=%q", ErrUndoIrreversible, effect.Target)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.snapshots[snapshot.ID]; exists {
		return UndoSnapshot{}, fmt.Errorf("%w: id=%s", ErrUndoDuplicate, snapshot.ID)
	}
	if r.db != nil {
		var count int64
		if err := r.db.WithContext(ctx).Model(&UndoSnapshotRecord{}).Where("id = ?", snapshot.ID).Count(&count).Error; err != nil {
			return UndoSnapshot{}, fmt.Errorf("workspace: check undo snapshot %s: %w", snapshot.ID, err)
		}
		if count > 0 {
			return UndoSnapshot{}, fmt.Errorf("%w: id=%s", ErrUndoDuplicate, snapshot.ID)
		}
	}
	now := r.now().UTC()
	if snapshot.CreatedAt.IsZero() {
		snapshot.CreatedAt = now
	}
	if snapshot.ExpiresAt.IsZero() {
		snapshot.ExpiresAt = now.Add(r.ttl)
	}
	snapshot.BeforeHash = hashUndoEffects(snapshot.Effects, true)
	snapshot.AfterHash = hashUndoEffects(snapshot.Effects, false)
	snapshot.Effects = cloneUndoEffects(snapshot.Effects)
	if r.db != nil {
		effectsRaw, err := json.Marshal(snapshot.Effects)
		if err != nil {
			return UndoSnapshot{}, fmt.Errorf("workspace: encode undo effects: %w", err)
		}
		row := UndoSnapshotRecord{
			ID:          snapshot.ID,
			OwnerID:     snapshot.OwnerID,
			Scope:       snapshot.Scope,
			SessionID:   snapshot.SessionID,
			Operation:   snapshot.Operation,
			EffectsJSON: string(effectsRaw),
			CreatedAt:   snapshot.CreatedAt,
			ExpiresAt:   snapshot.ExpiresAt,
			BeforeHash:  snapshot.BeforeHash,
			AfterHash:   snapshot.AfterHash,
			Consumed:    snapshot.Consumed,
			Unknown:     snapshot.Unknown,
		}
		if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
			return UndoSnapshot{}, fmt.Errorf("workspace: persist undo snapshot %s: %w", snapshot.ID, err)
		}
	}
	r.snapshots[snapshot.ID] = &snapshot
	result := snapshot
	result.Effects = cloneUndoEffects(snapshot.Effects)
	return result, nil
}

func cloneUndoEffects(effects []UndoEffect) []UndoEffect {
	result := append([]UndoEffect(nil), effects...)
	for i := range result {
		result[i].Before = append([]byte(nil), effects[i].Before...)
		result[i].After = append([]byte(nil), effects[i].After...)
	}
	return result
}

func (r *UndoRegistry) loadSnapshotLocked(ctx context.Context, snapshotID string) (*UndoSnapshot, error) {
	if snapshot, found := r.snapshots[snapshotID]; found {
		return snapshot, nil
	}
	if r.db == nil {
		return nil, fmt.Errorf("%w: id=%s", ErrUndoNotFound, snapshotID)
	}
	var row UndoSnapshotRecord
	err := r.db.WithContext(ctx).Where("id = ?", snapshotID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: id=%s", ErrUndoNotFound, snapshotID)
	}
	if err != nil {
		return nil, fmt.Errorf("workspace: load undo snapshot %s: %w", snapshotID, err)
	}
	var effects []UndoEffect
	if err := json.Unmarshal([]byte(row.EffectsJSON), &effects); err != nil {
		return nil, fmt.Errorf("%w: decode undo effects for %s: %v", ErrUndoIntegrity, snapshotID, err)
	}
	var unknownErr error
	if strings.TrimSpace(row.UnknownError) != "" {
		unknownErr = errors.New(row.UnknownError)
	}
	snapshot := &UndoSnapshot{
		ID:           row.ID,
		OwnerID:      row.OwnerID,
		Scope:        row.Scope,
		SessionID:    row.SessionID,
		Operation:    row.Operation,
		Effects:      effects,
		CreatedAt:    row.CreatedAt,
		ExpiresAt:    row.ExpiresAt,
		BeforeHash:   row.BeforeHash,
		AfterHash:    row.AfterHash,
		Consumed:     row.Consumed,
		Unknown:      row.Unknown,
		UnknownError: unknownErr,
	}
	r.snapshots[snapshotID] = snapshot
	return snapshot, nil
}

type UndoOutcome string

const (
	UndoNotApplied     UndoOutcome = "not_applied"
	UndoApplied        UndoOutcome = "applied"
	UndoOutcomeUnknown UndoOutcome = "unknown"
)

func (r *UndoRegistry) Undo(ctx context.Context, snapshotID, actorID, scope, sessionID string, apply func([]UndoEffect) (UndoOutcome, error)) (UndoResult, error) {
	result := UndoResult{SnapshotID: snapshotID}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	snapshot, err := r.loadSnapshotLocked(ctx, snapshotID)
	if err != nil {
		return result, err
	}
	if snapshot.Consumed {
		return result, fmt.Errorf("%w: id=%s", ErrUndoConsumed, snapshotID)
	}
	if snapshot.Unknown {
		return result, errors.Join(fmt.Errorf("%w: id=%s", ErrUndoUnknown, snapshotID), snapshot.UnknownError)
	}
	if strings.TrimSpace(actorID) != snapshot.OwnerID {
		return result, fmt.Errorf("%w: actor=%q owner=%q", ErrUndoOwnerMismatch, actorID, snapshot.OwnerID)
	}
	if strings.TrimSpace(scope) != snapshot.Scope {
		return result, fmt.Errorf("%w: scope=%q snapshot=%q", ErrUndoScopeMismatch, scope, snapshot.Scope)
	}
	if strings.TrimSpace(sessionID) != snapshot.SessionID {
		return result, fmt.Errorf("%w: session=%q snapshot=%q", ErrUndoSessionMismatch, sessionID, snapshot.SessionID)
	}
	if r.now().UTC().After(snapshot.ExpiresAt) {
		return result, fmt.Errorf("%w: id=%s", ErrUndoExpired, snapshotID)
	}
	if hashUndoEffects(snapshot.Effects, true) != snapshot.BeforeHash || hashUndoEffects(snapshot.Effects, false) != snapshot.AfterHash {
		return result, fmt.Errorf("%w: id=%s", ErrUndoIntegrity, snapshotID)
	}
	for _, effect := range snapshot.Effects {
		if !effect.Reversible {
			return result, fmt.Errorf("%w: target=%q", ErrUndoIrreversible, effect.Target)
		}
	}
	if apply == nil {
		return result, fmt.Errorf("%w: restore function is nil", ErrUndoInvalid)
	}
	outcome, err := apply(cloneUndoEffects(snapshot.Effects))
	if outcome == UndoOutcomeUnknown || (err != nil && outcome != UndoNotApplied) || (err == nil && outcome != UndoApplied) {
		snapshot.Unknown = true
		snapshot.UnknownError = err
		if r.db != nil {
			unknownMsg := ""
			if err != nil {
				unknownMsg = err.Error()
			}
			if dbErr := r.db.WithContext(context.Background()).Model(&UndoSnapshotRecord{}).
				Where("id = ?", snapshot.ID).
				Updates(map[string]any{"unknown_outcome": true, "unknown_error": unknownMsg}).Error; dbErr != nil {
				return result, errors.Join(err, fmt.Errorf("workspace: persist unknown undo state for %s: %w", snapshot.ID, dbErr))
			}
		}
	}
	if err != nil {
		return result, err
	}
	if outcome != UndoApplied {
		return result, fmt.Errorf("%w: invalid restore outcome %q", ErrUndoInvalid, outcome)
	}
	if r.db != nil {
		res := r.db.WithContext(context.Background()).Model(&UndoSnapshotRecord{}).
			Where("id = ? AND consumed = ? AND unknown_outcome = ?", snapshot.ID, false, false).
			Update("consumed", true)
		if res.Error != nil {
			return result, fmt.Errorf("workspace: persist consumed undo state for %s: %w", snapshot.ID, res.Error)
		}
		if res.RowsAffected != 1 {
			return result, fmt.Errorf("%w: id=%s", ErrUndoConsumed, snapshotID)
		}
	}
	snapshot.Consumed = true
	result.Operation = snapshot.Operation
	result.Restored = make(map[string][]byte, len(snapshot.Effects))
	for _, effect := range snapshot.Effects {
		result.Restored[effect.Target] = append([]byte(nil), effect.Before...)
	}
	return result, nil
}

func (r *UndoRegistry) Lookup(snapshotID string) (UndoSnapshot, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	snapshot, err := r.loadSnapshotLocked(context.Background(), snapshotID)
	if err != nil || snapshot == nil {
		return UndoSnapshot{}, false
	}
	result := *snapshot
	result.Effects = cloneUndoEffects(snapshot.Effects)
	return result, true
}
