//go:build rsi_inspectcas

package system

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInspectInvalid   = errors.New("system: inspect request invalid")
	ErrRevisionRequired = errors.New("system: expected revision is required")
	ErrSettingConflict  = errors.New("system: setting revision conflict")
	ErrSettingVerify    = errors.New("system: setting readback mismatch")
)

type SettingRevisionConflict struct {
	Key      string
	Expected int64
	Actual   int64
}

func (e *SettingRevisionConflict) Error() string {
	return fmt.Sprintf("system: setting %q conflict: expected=%d actual=%d", e.Key, e.Expected, e.Actual)
}

func (e *SettingRevisionConflict) Unwrap() error {
	return ErrSettingConflict
}

type SettingSnapshot struct {
	Key      string
	Value    string
	Revision int64
	Exists   bool
}

type RevisionedStore interface {
	Get(key string) (string, int64, error)
	SetWithCAS(key, value string, baseRevision int64) (int64, error)
}

func InspectSetting(store RevisionedStore, key string) (SettingSnapshot, error) {
	if store == nil || strings.TrimSpace(key) == "" {
		return SettingSnapshot{}, fmt.Errorf("%w: store or key is empty", ErrInspectInvalid)
	}
	value, revision, err := store.Get(key)
	if err != nil {
		return SettingSnapshot{}, fmt.Errorf("system: inspect %q: %w", key, err)
	}
	return SettingSnapshot{Key: key, Value: value, Revision: revision, Exists: revision > 0}, nil
}

func UpdateWithRevision(ctx context.Context, store RevisionedStore, key, value string, expectedRevision *int64) (SettingSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return SettingSnapshot{}, err
	}
	if store == nil || strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
		return SettingSnapshot{}, fmt.Errorf("%w: store, key or value is empty", ErrInspectInvalid)
	}
	if expectedRevision == nil {
		return SettingSnapshot{}, fmt.Errorf("%w: key=%q", ErrRevisionRequired, key)
	}
	snapshot, err := InspectSetting(store, key)
	if err != nil {
		return SettingSnapshot{}, err
	}
	if snapshot.Revision != *expectedRevision {
		return snapshot, &SettingRevisionConflict{Key: key, Expected: *expectedRevision, Actual: snapshot.Revision}
	}
	if snapshot.Exists && snapshot.Value == value {
		return snapshot, nil
	}
	newRevision, err := store.SetWithCAS(key, value, snapshot.Revision)
	if err != nil {
		return snapshot, fmt.Errorf("system: write %q: %w", key, err)
	}
	readbackValue, readbackRevision, err := store.Get(key)
	if err != nil {
		return snapshot, fmt.Errorf("system: read back %q: %w", key, err)
	}
	if readbackValue != value || readbackRevision != newRevision {
		return snapshot, fmt.Errorf("%w: key=%q value=%q revision=%d want value=%q revision=%d", ErrSettingVerify, key, readbackValue, readbackRevision, value, newRevision)
	}
	return SettingSnapshot{Key: key, Value: readbackValue, Revision: readbackRevision, Exists: true}, nil
}

func UpdateUsingSnapshot(ctx context.Context, store RevisionedStore, snapshot SettingSnapshot, value string) (SettingSnapshot, error) {
	if strings.TrimSpace(snapshot.Key) == "" {
		return SettingSnapshot{}, fmt.Errorf("%w: snapshot key is empty", ErrInspectInvalid)
	}
	revision := snapshot.Revision
	return UpdateWithRevision(ctx, store, snapshot.Key, value, &revision)
}
