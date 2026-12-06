package interaction

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestEvolutionStorePersistsGoalsAndCandidatesAcrossRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "evolution.db")
	db1, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	prepareEvolutionTestDatabase(t, db1)
	store1, err := NewPersistentEvolutionStore(db1)
	if err != nil {
		t.Fatalf("store1: %v", err)
	}

	goal1, created, err := store1.UpsertGoalFromOrigin(context.Background(), EvolutionGoal{
		OriginType:      "user_explicit",
		SpaceID:         "space-1",
		CharacterID:     "char-1",
		ConversationID:  "conv-1",
		SourceRequestID: "req-100",
		SourceTurnID:    "turn-100",
		UserMessageID:   "msg-100",
		Objective:       "提高编程能力",
		Scope:           "space:space-1",
		EvidenceRefs:    []string{"msg-100"},
	})
	if err != nil || !created {
		t.Fatalf("upsert goal1: created=%t err=%v", created, err)
	}
	dup, createdDup, err := store1.UpsertGoalFromOrigin(context.Background(), EvolutionGoal{
		OriginType:      "user_explicit",
		SpaceID:         "space-1",
		SourceRequestID: "req-100",
		Objective:       "提高编程能力",
		Scope:           "space:space-1",
	})
	if err != nil || createdDup || dup.ID != goal1.ID {
		t.Fatalf("expected request dedupe to return %s, got id=%s created=%t err=%v", goal1.ID, dup.ID, createdDup, err)
	}

	cand := EvolutionCandidate{
		ID:              "cand-1",
		ProposalID:      "prop-1",
		GoalID:          goal1.ID,
		TargetKind:      "strategy",
		TargetID:        "memory.search",
		SnapshotHash:    "hash-1",
		ArtifactRef:     "artifacts/rsi/cand-1.json",
		ArtifactDigest:  "sha256:abc",
		ContractVersion: "v1",
		ParentIDs:       []string{},
		State:           EvolutionProposed,
		Revision:        1,
		CreatedAt:       time.Now().UTC(),
	}
	if err := store1.Add(cand); err != nil {
		t.Fatalf("add cand: %v", err)
	}
	if _, err := store1.TransitionCAS("cand-1", 1, EvolutionSnapshot, EvolutionActorPlanner); err != nil {
		t.Fatalf("transition cand: %v", err)
	}

	db2, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	store2, err := NewPersistentEvolutionStore(db2)
	if err != nil {
		t.Fatalf("store2: %v", err)
	}
	gotGoal, err := store2.GetGoal(context.Background(), goal1.ID)
	if err != nil || gotGoal.Objective != "提高编程能力" || gotGoal.UserMessageID != "msg-100" {
		t.Fatalf("restored goal mismatch: %+v err=%v", gotGoal, err)
	}
	dupAfterRestart, createdAfterRestart, err := store2.UpsertGoalFromOrigin(context.Background(), EvolutionGoal{
		OriginType:      "user_explicit",
		SpaceID:         "space-1",
		SourceRequestID: "req-100",
		Objective:       "提高编程能力",
		Scope:           "space:space-1",
	})
	if err != nil || createdAfterRestart || dupAfterRestart.ID != goal1.ID {
		t.Fatalf("expected restart dedupe, got id=%s created=%t err=%v", dupAfterRestart.ID, createdAfterRestart, err)
	}
	gotCand, err := store2.Get("cand-1")
	if err != nil || gotCand.State != EvolutionSnapshot || gotCand.Revision != 2 || gotCand.ArtifactDigest != "sha256:abc" {
		t.Fatalf("restored cand mismatch: %+v err=%v", gotCand, err)
	}
	if _, err := store2.TransitionCAS("cand-1", 1, EvolutionTrialing, EvolutionActorPlanner); !errors.Is(err, ErrEvolutionVersion) {
		t.Fatalf("expected version conflict on stale revision, got %v", err)
	}
}
