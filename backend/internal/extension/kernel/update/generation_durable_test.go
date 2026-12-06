package update

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func durableGenerationDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE kernel_generation_states (generation_id TEXT PRIMARY KEY, extension_id TEXT NOT NULL, version TEXT NOT NULL, generation_num INTEGER NOT NULL, state TEXT NOT NULL, definition_hash TEXT NOT NULL, created_at TEXT NOT NULL, activated_at TEXT, stopped_at TEXT, invocations INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestGenerationDurableLifecycleAndNumbering(t *testing.T) {
	ctx := context.Background()
	db := durableGenerationDB(t)
	repo := NewGenerationStateRepository(db)
	manager := NewGenerationManagerWithRepo(repo)
	first := activateGeneration(t, manager, ctx, "ext", "1", "hash")
	second, err := manager.Prepare(ctx, "ext", "2", "hash2")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.RemoveGeneration(ctx, "ext", second.GenerationID); err != nil {
		t.Fatal(err)
	}
	restarted := NewGenerationManagerWithRepo(repo)
	if err := restarted.LoadFromStore(ctx); err != nil {
		t.Fatal(err)
	}
	if active := restarted.Active(ctx, "ext"); active == nil || active.GenerationID != first.GenerationID {
		t.Fatalf("active generation not restored: %+v", active)
	}
	if _, err := restarted.Get(ctx, "ext", second.GenerationID); err == nil {
		t.Fatal("removed generation returned as available")
	}
	third, err := restarted.Prepare(ctx, "ext", "3", "hash3")
	if err != nil || third.Generation != 3 || third.GenerationID == second.GenerationID {
		t.Fatalf("generation number was reused: %+v err=%v", third, err)
	}
	if err := restarted.DrainGeneration(ctx, "ext", first.GenerationID); err != nil {
		t.Fatal(err)
	}
	if err := restarted.StopGeneration(ctx, "ext", first.GenerationID); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Reactivate(ctx, "ext", first.GenerationID); err != nil {
		t.Fatal(err)
	}
	if err := restarted.IncrementInvocation(ctx, "ext"); err != nil {
		t.Fatal(err)
	}
	reloaded := NewGenerationManagerWithRepo(repo)
	if err := reloaded.LoadFromStore(ctx); err != nil {
		t.Fatal(err)
	}
	if active := reloaded.Active(ctx, "ext"); active == nil || active.GenerationID != first.GenerationID || active.Invocations != 1 {
		t.Fatalf("reactivation not persisted: %+v", active)
	}
}

func TestGenerationDurableFailuresKeepMemory(t *testing.T) {
	ctx := context.Background()
	db := durableGenerationDB(t)
	manager := NewGenerationManagerWithRepo(NewGenerationStateRepository(db))
	active := activateGeneration(t, manager, ctx, "ext", "1", "hash")
	next, err := manager.Prepare(ctx, "ext", "2", "hash2")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []GenerationState{GenerationStateValidated, GenerationStateRuntimeReady} {
		if err := manager.Transition(ctx, "ext", next.GenerationID, state); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for name, operation := range map[string]func() error{
		"drain":      func() error { return manager.DrainGeneration(ctx, "ext", active.GenerationID) },
		"switch":     func() error { return manager.CASActive(ctx, "ext", next.GenerationID, active.Generation) },
		"invocation": func() error { return manager.IncrementInvocation(ctx, "ext") },
	} {
		if err := operation(); err == nil || !strings.Contains(err.Error(), "database is closed") {
			t.Fatalf("%s did not return original error: %v", name, err)
		}
	}
	if got := manager.Active(ctx, "ext"); got == nil || got.GenerationID != active.GenerationID || got.State != GenerationStateActive || got.Invocations != 0 {
		t.Fatalf("failure changed active generation: %+v", got)
	}
	got, err := manager.Get(ctx, "ext", next.GenerationID)
	if err != nil || got.State != GenerationStateRuntimeReady {
		t.Fatalf("failure changed candidate: %+v %v", got, err)
	}
}

func TestGenerationDurableRejectsInvalidStoredTimestamp(t *testing.T) {
	ctx := context.Background()
	db := durableGenerationDB(t)
	manager := NewGenerationManagerWithRepo(NewGenerationStateRepository(db))
	gen, err := manager.Prepare(ctx, "ext", "1", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE kernel_generation_states SET created_at = ? WHERE generation_id = ?", "invalid", gen.GenerationID); err != nil {
		t.Fatal(err)
	}
	if err := manager.LoadFromStore(ctx); err == nil || !strings.Contains(err.Error(), "cannot parse") {
		t.Fatalf("timestamp error was lost: %v", err)
	}
	if _, err := manager.Get(ctx, "ext", gen.GenerationID); err != nil {
		t.Fatalf("failed load changed memory: %v", err)
	}
}

func TestGenerationConcurrentManagersDoNotOverwrite(t *testing.T) {
	ctx := context.Background()
	db := durableGenerationDB(t)
	repo := NewGenerationStateRepository(db)
	first := NewGenerationManagerWithRepo(repo)
	second := NewGenerationManagerWithRepo(repo)
	gen, err := first.Prepare(ctx, "ext", "first", "first-hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Prepare(ctx, "ext", "second", "second-hash"); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("duplicate generation was not rejected: %v", err)
	}
	stored, err := repo.GetGeneration(ctx, gen.GenerationID)
	if err != nil || stored == nil || stored.DefinitionHash != "first-hash" {
		t.Fatalf("original generation was overwritten: %+v err=%v", stored, err)
	}
	if len(second.List(ctx, "ext")) != 0 {
		t.Fatal("failed insert changed memory")
	}
}

func TestGenerationCASRejectsMissingExpectedActive(t *testing.T) {
	ctx := context.Background()
	manager := NewGenerationManager()
	gen, err := manager.Prepare(ctx, "ext", "1", "hash")
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []GenerationState{GenerationStateValidated, GenerationStateRuntimeReady} {
		if err := manager.Transition(ctx, "ext", gen.GenerationID, state); err != nil {
			t.Fatal(err)
		}
	}
	if err := manager.CASActive(ctx, "ext", gen.GenerationID, 1); err == nil || !strings.Contains(err.Error(), "no active generation") {
		t.Fatalf("missing expected generation accepted: %v", err)
	}
}

func TestGenerationCASRejectsStalePersistedBinding(t *testing.T) {
	ctx := context.Background()
	db := durableGenerationDB(t)
	repo := NewGenerationStateRepository(db)
	manager := NewGenerationManagerWithRepo(repo)
	active := activateGeneration(t, manager, ctx, "ext", "1", "hash1")
	var candidates []Generation
	for _, version := range []string{"2", "3"} {
		gen, err := manager.Prepare(ctx, "ext", version, version)
		if err != nil {
			t.Fatal(err)
		}
		for _, state := range []GenerationState{GenerationStateValidated, GenerationStateRuntimeReady} {
			if err := manager.Transition(ctx, "ext", gen.GenerationID, state); err != nil {
				t.Fatal(err)
			}
		}
		candidates = append(candidates, gen)
	}
	stale := NewGenerationManagerWithRepo(repo)
	if err := stale.LoadFromStore(ctx); err != nil {
		t.Fatal(err)
	}
	if err := manager.CASActive(ctx, "ext", candidates[0].GenerationID, active.Generation); err != nil {
		t.Fatal(err)
	}
	if err := stale.CASActive(ctx, "ext", candidates[1].GenerationID, active.Generation); err == nil || !strings.Contains(err.Error(), "CAS failed") {
		t.Fatalf("stale binding accepted: %v", err)
	}
	reloaded := NewGenerationManagerWithRepo(repo)
	if err := reloaded.LoadFromStore(ctx); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Active(ctx, "ext"); got == nil || got.GenerationID != candidates[0].GenerationID {
		t.Fatalf("stale switch changed persisted binding: %+v", got)
	}
}
