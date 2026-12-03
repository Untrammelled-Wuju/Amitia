package workspace

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func testUndoApplied([]UndoEffect) (UndoOutcome, error) { return UndoApplied, nil }

func undoSnapshot(id string) UndoSnapshot {
	return UndoSnapshot{
		ID:        id,
		OwnerID:   "user-1",
		Scope:     "space:1",
		SessionID: "conv-1",
		Operation: "setting.write",
		Effects: []UndoEffect{
			{Target: "night_mode", Before: []byte("true"), After: []byte("false"), Reversible: true},
		},
	}
}

func recordUndo(t *testing.T, id string) (*UndoRegistry, UndoSnapshot) {
	t.Helper()
	registry := NewUndoRegistry()
	snapshot, err := registry.Record(context.Background(), undoSnapshot(id))
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	return registry, snapshot
}

func TestUndoRecordComputesHashes(t *testing.T) {
	_, snapshot := recordUndo(t, "undo-1")
	if snapshot.BeforeHash == "" || snapshot.AfterHash == "" || snapshot.BeforeHash == snapshot.AfterHash {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	if snapshot.Consumed {
		t.Fatalf("new snapshot must not be consumed")
	}
	t.Logf("m09-s06 record hashes=2 consumed=false")
}

func TestUndoRestoresBeforeValues(t *testing.T) {
	registry, _ := recordUndo(t, "undo-2")
	result, err := registry.Undo(context.Background(), "undo-2", "user-1", "space:1", "conv-1", testUndoApplied)
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if string(result.Restored["night_mode"]) != "true" || result.Operation != "setting.write" {
		t.Fatalf("result=%+v", result)
	}
	t.Logf("m09-s06 undo restored=true")
}

func TestUndoIsOneShot(t *testing.T) {
	registry, _ := recordUndo(t, "undo-3")
	if _, err := registry.Undo(context.Background(), "undo-3", "user-1", "space:1", "conv-1", testUndoApplied); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := registry.Undo(context.Background(), "undo-3", "user-1", "space:1", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoConsumed) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 one_shot consumed=true")
}

func TestUndoRejectsOtherOwner(t *testing.T) {
	registry, _ := recordUndo(t, "undo-4")
	if _, err := registry.Undo(context.Background(), "undo-4", "user-2", "space:1", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoOwnerMismatch) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 owner_mismatch rejected=true")
}

func TestUndoRejectsOtherScope(t *testing.T) {
	registry, _ := recordUndo(t, "undo-5")
	if _, err := registry.Undo(context.Background(), "undo-5", "user-1", "space:2", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoScopeMismatch) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 scope_mismatch rejected=true")
}

func TestUndoRejectsOtherSession(t *testing.T) {
	registry, _ := recordUndo(t, "undo-6")
	if _, err := registry.Undo(context.Background(), "undo-6", "user-1", "space:1", "conv-2", testUndoApplied); !errors.Is(err, ErrUndoSessionMismatch) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 session_mismatch rejected=true")
}

func TestUndoRejectsExpiredSnapshot(t *testing.T) {
	registry, snapshot := recordUndo(t, "undo-7")
	registry.now = func() time.Time { return snapshot.ExpiresAt.Add(time.Second) }
	if _, err := registry.Undo(context.Background(), "undo-7", "user-1", "space:1", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoExpired) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 expired rejected=true")
}

func TestUndoDetectsTampering(t *testing.T) {
	registry, _ := recordUndo(t, "undo-8")
	registry.snapshots["undo-8"].Effects[0].Before = []byte("tampered")
	if _, err := registry.Undo(context.Background(), "undo-8", "user-1", "space:1", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoIntegrity) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 tamper rejected=true")
}

func TestUndoRejectsIrreversibleEffect(t *testing.T) {
	registry := NewUndoRegistry()
	snapshot := undoSnapshot("undo-9")
	snapshot.Effects[0].Reversible = false
	if _, err := registry.Record(context.Background(), snapshot); !errors.Is(err, ErrUndoIrreversible) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 irreversible rejected=true")
}

func TestUndoRejectsEmptyTarget(t *testing.T) {
	registry := NewUndoRegistry()
	snapshot := undoSnapshot("undo-10")
	snapshot.Effects[0].Target = " "
	if _, err := registry.Record(context.Background(), snapshot); !errors.Is(err, ErrUndoInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 empty_target rejected=true")
}

func TestUndoRejectsDuplicateSnapshot(t *testing.T) {
	registry, _ := recordUndo(t, "undo-11")
	if _, err := registry.Record(context.Background(), undoSnapshot("undo-11")); !errors.Is(err, ErrUndoDuplicate) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 duplicate rejected=true")
}

func TestUndoRejectsIncompleteOwner(t *testing.T) {
	registry := NewUndoRegistry()
	cases := []UndoSnapshot{
		{ID: "a", Scope: "space:1", SessionID: "c", Operation: "op", Effects: undoSnapshot("x").Effects},
		{ID: "b", OwnerID: "u", SessionID: "c", Operation: "op", Effects: undoSnapshot("x").Effects},
		{ID: "c", OwnerID: "u", Scope: "space:1", Operation: "op", Effects: undoSnapshot("x").Effects},
	}
	for _, snapshot := range cases {
		if _, err := registry.Record(context.Background(), snapshot); !errors.Is(err, ErrUndoInvalid) {
			t.Fatalf("snapshot=%+v err=%v", snapshot, err)
		}
	}
	t.Logf("m09-s06 incomplete rejected=3")
}

func TestUndoUnknownSnapshot(t *testing.T) {
	registry := NewUndoRegistry()
	if _, err := registry.Undo(context.Background(), "ghost", "user-1", "space:1", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoNotFound) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s06 unknown rejected=true")
}

func TestUndoMultipleEffects(t *testing.T) {
	registry := NewUndoRegistry()
	snapshot := undoSnapshot("undo-12")
	snapshot.Effects = append(snapshot.Effects, UndoEffect{Target: "font_size", Before: []byte("14"), After: []byte("16"), Reversible: true})
	if _, err := registry.Record(context.Background(), snapshot); err != nil {
		t.Fatalf("record: %v", err)
	}
	result, err := registry.Undo(context.Background(), "undo-12", "user-1", "space:1", "conv-1", testUndoApplied)
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if len(result.Restored) != 2 || string(result.Restored["font_size"]) != "14" {
		t.Fatalf("restored=%v", result.Restored)
	}
	t.Logf("m09-s06 multiple effects=2")
}

func TestUndoOutcomeAndIsolation(t *testing.T) {
	registry, snapshot := recordUndo(t, "outcome")
	snapshot.Effects[0].Before[0] = 'X'
	lookup, ok := registry.Lookup("outcome")
	if !ok || string(lookup.Effects[0].Before) != "true" {
		t.Fatalf("snapshot mutated: %+v", lookup)
	}
	lookup.Effects[0].After[0] = 'X'
	cause := errors.New("write response lost")
	calls := 0
	_, err := registry.Undo(context.Background(), "outcome", "user-1", "space:1", "conv-1", func([]UndoEffect) (UndoOutcome, error) {
		calls++
		return UndoOutcomeUnknown, cause
	})
	if !errors.Is(err, cause) {
		t.Fatalf("lost original error: %v", err)
	}
	_, err = registry.Undo(context.Background(), "outcome", "user-1", "space:1", "conv-1", func([]UndoEffect) (UndoOutcome, error) {
		calls++
		return UndoApplied, nil
	})
	if !errors.Is(err, ErrUndoUnknown) || !errors.Is(err, cause) || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestUndoDoesNotConsumeRejectedRestore(t *testing.T) {
	registry, _ := recordUndo(t, "conflict")
	cause := errors.New("revision conflict")
	_, err := registry.Undo(context.Background(), "conflict", "user-1", "space:1", "conv-1", func([]UndoEffect) (UndoOutcome, error) { return UndoNotApplied, cause })
	if !errors.Is(err, cause) {
		t.Fatalf("err=%v", err)
	}
	_, err = registry.Undo(context.Background(), "conflict", "user-1", "space:1", "conv-1", testUndoApplied)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestUndoConcurrentRunsOnlyOnce(t *testing.T) {
	registry, _ := recordUndo(t, "concurrent")
	entered := make(chan struct{})
	release := make(chan struct{})
	results := make(chan error, 2)
	callback := func([]UndoEffect) (UndoOutcome, error) { close(entered); <-release; return UndoApplied, nil }
	go func() {
		_, err := registry.Undo(context.Background(), "concurrent", "user-1", "space:1", "conv-1", callback)
		results <- err
	}()
	<-entered
	go func() {
		_, err := registry.Undo(context.Background(), "concurrent", "user-1", "space:1", "conv-1", callback)
		results <- err
	}()
	close(release)
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, ErrUndoConsumed)) || (second == nil && errors.Is(first, ErrUndoConsumed))) {
		t.Fatalf("first=%v second=%v", first, second)
	}
}

func TestPersistentUndoSurvivesRestartAndFreezesUnknown(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "undo.db")
	db1, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	reg1, err := NewPersistentUndoRegistry(db1)
	if err != nil {
		t.Fatalf("reg1: %v", err)
	}
	if _, err := reg1.Record(context.Background(), undoSnapshot("persist-ok")); err != nil {
		t.Fatalf("record persist-ok: %v", err)
	}
	if _, err := reg1.Record(context.Background(), undoSnapshot("persist-unknown")); err != nil {
		t.Fatalf("record persist-unknown: %v", err)
	}
	cause := errors.New("persisted unknown write error")
	_, err = reg1.Undo(context.Background(), "persist-unknown", "user-1", "space:1", "conv-1", func([]UndoEffect) (UndoOutcome, error) {
		return UndoOutcomeUnknown, cause
	})
	if !errors.Is(err, cause) {
		t.Fatalf("expected original cause, got %v", err)
	}

	db2, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	reg2, err := NewPersistentUndoRegistry(db2)
	if err != nil {
		t.Fatalf("reg2: %v", err)
	}
	if _, ok := reg2.Lookup("persist-ok"); !ok {
		t.Fatal("expected persist-ok across restart")
	}
	if _, err := reg2.Undo(context.Background(), "persist-unknown", "user-1", "space:1", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoUnknown) || !strings.Contains(err.Error(), cause.Error()) {
		t.Fatalf("expected frozen unknown error across restart, got %v", err)
	}
	res, err := reg2.Undo(context.Background(), "persist-ok", "user-1", "space:1", "conv-1", testUndoApplied)
	if err != nil || string(res.Restored["night_mode"]) != "true" {
		t.Fatalf("expected undo across restart, got res=%+v err=%v", res, err)
	}
	if _, err := reg2.Undo(context.Background(), "persist-ok", "user-1", "space:1", "conv-1", testUndoApplied); !errors.Is(err, ErrUndoConsumed) {
		t.Fatalf("expected consumed after restart undo, got %v", err)
	}
}
