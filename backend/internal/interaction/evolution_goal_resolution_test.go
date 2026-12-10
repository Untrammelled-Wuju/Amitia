package interaction

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestEvolutionStoreResolveGoalTargetCAS(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "evolution-resolve.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	prepareEvolutionTestDatabase(t, db)
	store, err := NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("store: %v", err)
	}

	goal, created, err := store.UpsertGoalFromOrigin(ctx, EvolutionGoal{
		OriginType:      "user_explicit",
		SpaceID:         "space-1",
		SourceRequestID: "req-resolve-1",
		Objective:       "难以名状的目标",
		Scope:           "space:space-1",
		Status:          EvolutionPendingTarget,
	})
	if err != nil || !created {
		t.Fatalf("upsert pending goal: created=%t err=%v", created, err)
	}
	if goal.Status != EvolutionPendingTarget || goal.Revision != 1 {
		t.Fatalf("pending goal persistence mismatch: %+v", goal)
	}

	resolved, err := store.ResolveGoalTarget(ctx, goal.ID, "space-1", goal.Revision, EvolvableTarget{Kind: EvolutionTargetKindStrategy, ID: "memory.ranker"}, "space:space-1")
	if err != nil || resolved.Status != EvolutionProposed || resolved.TargetKind != EvolutionTargetKindStrategy || resolved.TargetID != "memory.ranker" || resolved.Scope != "space:space-1" || resolved.Revision != goal.Revision+1 {
		t.Fatalf("resolve goal target: %+v %v", resolved, err)
	}

	if _, err := store.ResolveGoalTarget(ctx, goal.ID, "space-1", goal.Revision, EvolvableTarget{Kind: EvolutionTargetKindStrategy, ID: "memory.ranker"}, "space:space-1"); !errors.Is(err, ErrEvolutionVersion) {
		t.Fatalf("stale revision must conflict, got %v", err)
	}
	if _, err := store.ResolveGoalTarget(ctx, goal.ID, "space-2", resolved.Revision, EvolvableTarget{Kind: EvolutionTargetKindStrategy, ID: "memory.ranker"}, "space:space-2"); err == nil {
		t.Fatal("cross-space resolution must be rejected")
	}
	if _, err := store.ResolveGoalTarget(ctx, goal.ID, "space-1", resolved.Revision, EvolvableTarget{Kind: "knowledge", ID: "memory"}, "space:space-1"); !errors.Is(err, ErrEvolutionTarget) {
		t.Fatalf("non-evolvable kind must be rejected, got %v", err)
	}
	if _, err := store.ResolveGoalTarget(ctx, goal.ID, "space-1", resolved.Revision, EvolvableTarget{Kind: EvolutionTargetKindSkill, ID: "coding"}, "space:space-1"); err == nil {
		t.Fatal("resolved goal must not silently change target")
	}
	same, err := store.ResolveGoalTarget(ctx, goal.ID, "space-1", resolved.Revision, EvolvableTarget{Kind: EvolutionTargetKindStrategy, ID: "memory.ranker"}, "space:space-1")
	if err != nil || same.Revision != resolved.Revision {
		t.Fatalf("identical resolution must be idempotent: %+v %v", same, err)
	}

	db2, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	store2, err := NewPersistentEvolutionStore(db2)
	if err != nil {
		t.Fatalf("store2: %v", err)
	}
	persisted, err := store2.GetGoal(ctx, goal.ID)
	if err != nil || persisted.Status != EvolutionProposed || persisted.TargetKind != EvolutionTargetKindStrategy || persisted.TargetID != "memory.ranker" || persisted.Revision != resolved.Revision {
		t.Fatalf("resolved goal did not persist: %+v %v", persisted, err)
	}
}
