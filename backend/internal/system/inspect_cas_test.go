//go:build rsi_inspectcas

package system

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

type lockedRevisionStore struct {
	mu          sync.Mutex
	values      map[string]string
	revisions   map[string]int64
	sets        int
	setErr      error
	readback    *string
	readbackRev *int64
}

func newLockedStore() *lockedRevisionStore {
	return &lockedRevisionStore{values: map[string]string{}, revisions: map[string]int64{}}
}

func (s *lockedRevisionStore) Get(key string) (string, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value := s.values[key]
	revision := s.revisions[key]
	if s.readback != nil && s.sets > 0 {
		value = *s.readback
	}
	if s.readbackRev != nil && s.sets > 0 {
		revision = *s.readbackRev
	}
	return value, revision, nil
}

func (s *lockedRevisionStore) SetWithCAS(key, value string, baseRevision int64) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setErr != nil {
		return 0, s.setErr
	}
	if s.revisions[key] != baseRevision {
		return 0, errors.New("store: revision mismatch")
	}
	s.sets++
	s.values[key] = value
	s.revisions[key] = baseRevision + 1
	return s.revisions[key], nil
}

func expected(value int64) *int64 {
	return &value
}

func TestRevisionedSettingInspectReturnsValue(t *testing.T) {
	store := newLockedStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 4
	snapshot, err := InspectSetting(store, "flag")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if !snapshot.Exists || snapshot.Value != "true" || snapshot.Revision != 4 {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	t.Logf("m09-s10 inspect exists=true revision=4")
}

func TestRevisionedSettingInspectMissingKey(t *testing.T) {
	snapshot, err := InspectSetting(newLockedStore(), "missing")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if snapshot.Exists || snapshot.Revision != 0 {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	t.Logf("m09-s10 inspect missing exists=false revision=0")
}

func TestRevisionedSettingUpdateRequiresRevision(t *testing.T) {
	store := newLockedStore()
	if _, err := UpdateWithRevision(context.Background(), store, "flag", "true", nil); !errors.Is(err, ErrRevisionRequired) {
		t.Fatalf("err=%v", err)
	}
	if store.sets != 0 {
		t.Fatalf("write happened without revision: sets=%d", store.sets)
	}
	t.Logf("m09-s10 missing_expected rejected=true sets=0")
}

func TestRevisionedSettingUpdateStaleConflicts(t *testing.T) {
	store := newLockedStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 3
	_, err := UpdateWithRevision(context.Background(), store, "flag", "false", expected(1))
	if !errors.Is(err, ErrSettingConflict) {
		t.Fatalf("err=%v", err)
	}
	var conflict *SettingRevisionConflict
	if !errors.As(err, &conflict) || conflict.Expected != 1 || conflict.Actual != 3 {
		t.Fatalf("conflict=%+v", conflict)
	}
	if store.sets != 0 {
		t.Fatalf("stale write happened: sets=%d", store.sets)
	}
	t.Logf("m09-s10 stale expected=1 actual=3 sets=0")
}

func TestRevisionedSettingUpdateMissingConflicts(t *testing.T) {
	store := newLockedStore()
	_, err := UpdateWithRevision(context.Background(), store, "flag", "true", expected(2))
	if !errors.Is(err, ErrSettingConflict) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s10 missing_with_revision conflict=true")
}

func TestRevisionedSettingUpdateCreates(t *testing.T) {
	store := newLockedStore()
	snapshot, err := UpdateWithRevision(context.Background(), store, "flag", "true", expected(0))
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if snapshot.Revision != 1 || snapshot.Value != "true" || !snapshot.Exists {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	t.Logf("m09-s10 create revision=1")
}

func TestRevisionedSettingUpdateBumpsRevision(t *testing.T) {
	store := newLockedStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 1
	snapshot, err := UpdateWithRevision(context.Background(), store, "flag", "false", expected(1))
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if snapshot.Revision != 2 || snapshot.Value != "false" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	t.Logf("m09-s10 update revision=2 value=false")
}

func TestRevisionedSettingUpdateNoOp(t *testing.T) {
	store := newLockedStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 2
	snapshot, err := UpdateWithRevision(context.Background(), store, "flag", "true", expected(2))
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if store.sets != 0 || snapshot.Revision != 2 {
		t.Fatalf("snapshot=%+v sets=%d", snapshot, store.sets)
	}
	t.Logf("m09-s10 noop sets=0 revision=2")
}

func TestRevisionedSettingUpdateConcurrent(t *testing.T) {
	store := newLockedStore()
	store.values["flag"] = "old"
	store.revisions["flag"] = 1
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	conflicts := 0
	for _, value := range []string{"a", "b"} {
		wg.Add(1)
		go func(candidate string) {
			defer wg.Done()
			_, err := UpdateWithRevision(context.Background(), store, "flag", candidate, expected(1))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else if errors.Is(err, ErrSettingConflict) {
				conflicts++
			}
		}(value)
	}
	wg.Wait()
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d", successes, conflicts)
	}
	t.Logf("m09-s10 concurrent successes=1 conflicts=1")
}

func TestRevisionedSettingUpdateReadbackMismatch(t *testing.T) {
	store := newLockedStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 1
	wrong := "true"
	store.readback = &wrong
	if _, err := UpdateWithRevision(context.Background(), store, "flag", "false", expected(1)); !errors.Is(err, ErrSettingVerify) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s10 readback_mismatch rejected=true")
}

func TestRevisionedSettingUpdateEmptyKey(t *testing.T) {
	store := newLockedStore()
	if _, err := UpdateWithRevision(context.Background(), store, " ", "v", expected(0)); !errors.Is(err, ErrInspectInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s10 empty_key rejected=true")
}

func TestRevisionedSettingUpdateStoreError(t *testing.T) {
	boom := errors.New("db down")
	store := newLockedStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 1
	store.setErr = boom
	if _, err := UpdateWithRevision(context.Background(), store, "flag", "false", expected(1)); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s10 store_error preserved=true")
}

func TestRevisionedSettingUpdateSnapshotConflict(t *testing.T) {
	store := newLockedStore()
	store.values["flag"] = "true"
	store.revisions["flag"] = 1
	snapshot, err := InspectSetting(store, "flag")
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	store.values["flag"] = "winner"
	store.revisions["flag"] = 2
	if _, err := UpdateUsingSnapshot(context.Background(), store, snapshot, "mine"); !errors.Is(err, ErrSettingConflict) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s10 snapshot_conflict rejected=true")
}

func TestRevisionedSettingUpdateCanceled(t *testing.T) {
	store := newLockedStore()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := UpdateWithRevision(ctx, store, "flag", "true", expected(0)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if store.sets != 0 {
		t.Fatalf("canceled write happened")
	}
	t.Logf("m09-s10 canceled sets=0")
}

func TestRevisionedSettingInspectEmptyKey(t *testing.T) {
	if _, err := InspectSetting(newLockedStore(), " "); !errors.Is(err, ErrInspectInvalid) {
		t.Fatalf("err=%v", err)
	}
	if !strings.Contains(ErrRevisionRequired.Error(), "revision") {
		t.Fatalf("unexpected sentinel text")
	}
	t.Logf("m09-s10 inspect_empty_key rejected=true")
}
