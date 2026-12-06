package kernel

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/update"
)

func promoteTestFixture(t *testing.T) (context.Context, string, string, *CandidateContributionManager, *update.GenerationManager, *Container, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db := setupSameIDTestDB(t)
	container := setupSameIDTestContainer(t, db)
	installer := NewTypedContributionInstaller(container)
	ns := NewCandidateNamespace()
	installer.SetCandidateNamespace(ns)
	genMgr := update.NewGenerationManager()

	extID := "ext-promote-error"
	toolID := extID + "/chat"
	seedStableTool(t, ctx, container, extID, toolID, "chat")

	stableGen, err := genMgr.Prepare(ctx, extID, "1.0.0", "stable-hash")
	if err != nil {
		t.Fatalf("prepare stable generation: %v", err)
	}
	for _, state := range []update.GenerationState{update.GenerationStateValidated, update.GenerationStateRuntimeReady, update.GenerationStateActive} {
		if err := genMgr.Transition(ctx, extID, stableGen.GenerationID, state); err != nil {
			t.Fatalf("transition stable generation to %s: %v", state, err)
		}
	}

	candidateGen, err := genMgr.Prepare(ctx, extID, "2.0.0", "candidate-hash")
	if err != nil {
		t.Fatalf("prepare candidate generation: %v", err)
	}
	for _, state := range []update.GenerationState{update.GenerationStateValidated, update.GenerationStateRuntimeReady} {
		if err := genMgr.Transition(ctx, extID, candidateGen.GenerationID, state); err != nil {
			t.Fatalf("transition candidate generation to %s: %v", state, err)
		}
	}

	mgr := NewCandidateContributionManager(installer, genMgr, nil, NewCandidateRepository(db), ns)
	registerCandidateInManager(t, ctx, mgr, extID, candidateGen.GenerationID, int64(candidateGen.Generation), int64(stableGen.Generation), buildCandidateToolContrib(extID, toolID, "chat"))
	return ctx, extID, candidateGen.GenerationID, mgr, genMgr, container, db
}

func TestPromotePreFlightPersistenceFailurePropagatesChain(t *testing.T) {
	ctx, extID, candidateGenID, mgr, genMgr, _, db := promoteTestFixture(t)

	if err := db.Close(); err != nil {
		t.Fatalf("close candidate repository db: %v", err)
	}

	err := mgr.PromoteCandidate(ctx, "cand-1")
	if err == nil {
		t.Fatal("pre-flight persistence failure was swallowed")
	}
	for _, want := range []string{"persist promote status", "persist promote started", "database is closed"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error chain missing %q: %v", want, err)
		}
	}
	if active := genMgr.Active(ctx, extID); active != nil && active.GenerationID == candidateGenID {
		t.Fatalf("candidate generation must not become active, active=%+v", active)
	}
	if _, promoted := mgr.promotedRecords["cand-1"]; promoted {
		t.Fatal("candidate recorded as promoted despite persistence failure")
	}
	record := mgr.candidates["cand-1"]
	if record == nil || record.Status != CandidateStatusPromoting {
		t.Fatalf("candidate in-memory state unexpected: %+v", record)
	}
}

type failingListContributionsRepo struct {
	sqlite.ContributionRepository
	listErr error
}

func (f *failingListContributionsRepo) ListContributions(ctx context.Context, extensionID domain.ExtensionID) ([]domain.ContributionDefinition, error) {
	return nil, f.listErr
}

func TestPromoteSnapshotCaptureFailurePropagatesSentinel(t *testing.T) {
	ctx, extID, candidateGenID, mgr, genMgr, container, _ := promoteTestFixture(t)

	sentinel := errors.New("contribution list exploded")
	container.ContributionRepository = &failingListContributionsRepo{listErr: sentinel}

	err := mgr.PromoteCandidate(ctx, "cand-1")
	if err == nil {
		t.Fatal("snapshot capture failure was swallowed")
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("sentinel cause lost from chain: %v", err)
	}
	for _, want := range []string{"capture stable snapshot before promote", "list contributions for stable snapshot"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error chain missing %q: %v", want, err)
		}
	}
	if active := genMgr.Active(ctx, extID); active == nil || active.GenerationID == candidateGenID {
		t.Fatalf("failed promotion switched active generation: %+v", active)
	}
	if _, promoted := mgr.promotedRecords["cand-1"]; promoted {
		t.Fatal("candidate recorded as promoted despite snapshot capture failure")
	}
}
