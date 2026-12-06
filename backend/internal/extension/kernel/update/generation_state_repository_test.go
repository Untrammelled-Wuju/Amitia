package update

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSetActiveGenerationDoesNotReportCommittedRollbackAsError(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "generation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`
		CREATE TABLE kernel_generation_states (
			generation_id TEXT PRIMARY KEY,
			extension_id TEXT NOT NULL,
			version TEXT NOT NULL DEFAULT '',
			generation_num INTEGER NOT NULL DEFAULT 0,
			state TEXT NOT NULL DEFAULT 'preparing',
			definition_hash TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			activated_at TEXT,
			stopped_at TEXT,
			invocations INTEGER NOT NULL DEFAULT 0
		);
		INSERT INTO kernel_generation_states (generation_id, extension_id, state, created_at)
		VALUES ('old', 'ext', 'active', '2026-01-01T00:00:00Z'),
		       ('next', 'ext', 'retired', '2026-01-01T00:00:00Z');
	`); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	if err := NewGenerationStateRepository(db).SetActiveGeneration(context.Background(), "ext", "next"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), sql.ErrTxDone.Error()) {
		t.Fatalf("expected committed transaction rollback to be ignored, logs=%q", logs.String())
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM kernel_generation_states WHERE generation_id = 'next'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "active" {
		t.Fatalf("state=%q, want active", state)
	}
}

func TestMissingActiveGenerationDoesNotDrainCurrent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE kernel_generation_states (generation_id TEXT PRIMARY KEY, extension_id TEXT, state TEXT, activated_at TEXT); INSERT INTO kernel_generation_states VALUES ('old', 'ext', 'active', NULL)`); err != nil {
		t.Fatal(err)
	}
	err = NewGenerationStateRepository(db).SetActiveGeneration(context.Background(), "ext", "missing")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing target did not retain error: %v", err)
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM kernel_generation_states WHERE generation_id='old'`).Scan(&state); err != nil || state != "active" {
		t.Fatalf("stable generation changed: state=%q error=%v", state, err)
	}
}

func TestGenerationPersistenceFailureLeavesMemoryUnchanged(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE kernel_generation_states (generation_id TEXT PRIMARY KEY, extension_id TEXT NOT NULL, version TEXT NOT NULL, generation_num INTEGER NOT NULL, state TEXT NOT NULL, definition_hash TEXT NOT NULL, created_at TEXT NOT NULL, activated_at TEXT, stopped_at TEXT, invocations INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	manager := NewGenerationManagerWithRepo(NewGenerationStateRepository(db))
	gen, prepareErr := manager.Prepare(context.Background(), "ext", "1", "hash")
	if prepareErr != nil {
		t.Fatal(prepareErr)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Transition(context.Background(), "ext", gen.GenerationID, GenerationStateValidated); err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("database error was lost: %v", err)
	}
	if err := manager.RemoveGeneration(context.Background(), "ext", gen.GenerationID); err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("delete database error was lost: %v", err)
	}
	stored, err := manager.Get(context.Background(), "ext", gen.GenerationID)
	if err != nil || stored.State != GenerationStatePreparing {
		t.Fatalf("failed persistence changed memory: generation=%+v error=%v", stored, err)
	}
}

func TestPreparePersistenceFailureLeavesMemoryUnchanged(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	manager := NewGenerationManagerWithRepo(NewGenerationStateRepository(db))
	gen, err := manager.Prepare(context.Background(), "ext", "1", "hash")
	if err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("database error was lost: %v", err)
	}
	if gen.GenerationID != "" || len(manager.List(context.Background(), "ext")) != 0 {
		t.Fatalf("failed prepare published generation: %+v", gen)
	}
}
