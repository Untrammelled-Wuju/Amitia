//go:build rsi_undo

package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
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
)

type UndoEffect struct {
	Target     string
	Before     []byte
	After      []byte
	Reversible bool
}

type UndoSnapshot struct {
	ID         string
	OwnerID    string
	Scope      string
	SessionID  string
	Operation  string
	Effects    []UndoEffect
	CreatedAt  time.Time
	ExpiresAt  time.Time
	BeforeHash string
	AfterHash  string
	Consumed   bool
}

type UndoResult struct {
	SnapshotID string
	Operation  string
	Restored   map[string][]byte
}

type UndoRegistry struct {
	mu        sync.Mutex
	snapshots map[string]*UndoSnapshot
	now       func() time.Time
	ttl       time.Duration
}

func NewUndoRegistry() *UndoRegistry {
	return &UndoRegistry{snapshots: make(map[string]*UndoSnapshot), now: time.Now, ttl: 10 * time.Minute}
}

func hashUndoEffects(effects []UndoEffect, takeBefore bool) string {
	parts := make([]string, 0, len(effects))
	for _, effect := range effects {
		content := effect.After
		if takeBefore {
			content = effect.Before
		}
		sum := sha256.Sum256(content)
		parts = append(parts, effect.Target+"|"+hex.EncodeToString(sum[:]))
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
	now := r.now().UTC()
	if snapshot.CreatedAt.IsZero() {
		snapshot.CreatedAt = now
	}
	if snapshot.ExpiresAt.IsZero() {
		snapshot.ExpiresAt = now.Add(r.ttl)
	}
	snapshot.BeforeHash = hashUndoEffects(snapshot.Effects, true)
	snapshot.AfterHash = hashUndoEffects(snapshot.Effects, false)
	snapshot.Effects = append([]UndoEffect(nil), snapshot.Effects...)
	r.snapshots[snapshot.ID] = &snapshot
	return snapshot, nil
}

func (r *UndoRegistry) Undo(ctx context.Context, snapshotID, actorID, scope, sessionID string) (UndoResult, error) {
	result := UndoResult{SnapshotID: snapshotID}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	snapshot, found := r.snapshots[snapshotID]
	if !found {
		return result, fmt.Errorf("%w: id=%s", ErrUndoNotFound, snapshotID)
	}
	if snapshot.Consumed {
		return result, fmt.Errorf("%w: id=%s", ErrUndoConsumed, snapshotID)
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
	snapshot, found := r.snapshots[snapshotID]
	if !found {
		return UndoSnapshot{}, false
	}
	return *snapshot, true
}
