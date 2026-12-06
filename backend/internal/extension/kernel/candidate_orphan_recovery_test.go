package kernel

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/update"
)

func TestOrphanRecoveryPreservesUncertainPromotion(t *testing.T) {
	ctx := context.Background()
	db := setupSameIDTestDB(t)
	repo := NewCandidateRepository(db)
	record := &CandidateRecord{CandidateID: "uncertain", ExtensionID: "example", Status: CandidateStatusPromoting}
	if err := repo.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	manager := NewCandidateContributionManager(nil, update.NewGenerationManager(), nil, repo, nil)
	cleaned, err := manager.RecoverOrphanCandidates(ctx)
	if err == nil || !strings.Contains(err.Error(), "requires recovery") || len(cleaned) != 0 {
		t.Fatalf("uncertain promotion was not preserved: cleaned=%v err=%v", cleaned, err)
	}
	stored, err := repo.Get(ctx, record.CandidateID)
	if err != nil || stored == nil || stored.Status != CandidateStatusPromoting {
		t.Fatalf("promotion evidence lost: record=%+v err=%v", stored, err)
	}
}

func TestOrphanRecoveryStopFailurePreservesRecordAndError(t *testing.T) {
	ctx := context.Background()
	runner, runtime, req := candidateContractFixture(t)
	manager := runner.candidateMgr
	manager.repo = NewCandidateRepository(setupSameIDTestDB(t))
	manager.generationMgr = update.NewGenerationManager()
	gen, err := manager.generationMgr.Prepare(ctx, "acme/weather", "1", req.DefinitionHash)
	if err != nil {
		t.Fatal(err)
	}
	record := manager.candidates[req.CandidateID]
	record.GenerationID = gen.GenerationID
	if err := manager.repo.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	original := errors.New("orphan stop failure")
	runtime.SetStopErr(original)
	cleaned, err := manager.RecoverOrphanCandidates(ctx)
	if !errors.Is(err, original) || len(cleaned) != 0 {
		t.Fatalf("stop error lost: cleaned=%v err=%v", cleaned, err)
	}
	if !errors.Is(manager.RecoveryError("acme/weather"), original) {
		t.Fatalf("runtime quarantine error lost: %v", manager.RecoveryError("acme/weather"))
	}
	stored, err := manager.repo.Get(ctx, req.CandidateID)
	if err != nil || stored == nil || stored.Status != CandidateStatusRequiresRecovery {
		t.Fatalf("recovery state lost: record=%+v err=%v", stored, err)
	}
	if _, err := manager.generationMgr.Get(ctx, "acme/weather", gen.GenerationID); err != nil {
		t.Fatalf("generation lost: %v", err)
	}
}

func TestOrphanRecoveryRegisteredCandidateCompletes(t *testing.T) {
	ctx := context.Background()
	db := setupSameIDTestDB(t)
	repo := NewCandidateRepository(db)
	manager := NewCandidateContributionManager(NewTypedContributionInstaller(&Container{}), update.NewGenerationManager(), nil, repo, nil)
	gen, err := manager.generationMgr.Prepare(ctx, "example", "1", "hash")
	if err != nil {
		t.Fatal(err)
	}
	record := &CandidateRecord{CandidateID: "registered", ExtensionID: "example", GenerationID: gen.GenerationID, Status: CandidateStatusRegistered}
	if err := repo.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	cleaned, err := manager.RecoverOrphanCandidates(ctx)
	if err != nil || len(cleaned) != 1 || cleaned[0] != record.CandidateID {
		t.Fatalf("recovery failed: cleaned=%v err=%v", cleaned, err)
	}
	stored, err := repo.Get(ctx, record.CandidateID)
	if err != nil || stored != nil {
		t.Fatalf("record not removed: record=%+v err=%v", stored, err)
	}
	if _, err := manager.generationMgr.Get(ctx, "example", gen.GenerationID); err == nil {
		t.Fatal("candidate generation was not removed")
	}
}

func TestOrphanRecoveryMissingGenerationPreservesRecord(t *testing.T) {
	ctx := context.Background()
	db := setupSameIDTestDB(t)
	repo := NewCandidateRepository(db)
	record := &CandidateRecord{CandidateID: "missing-generation", ExtensionID: "example", GenerationID: "missing", Status: CandidateStatusRegistered}
	if err := repo.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	manager := NewCandidateContributionManager(nil, update.NewGenerationManager(), nil, repo, nil)
	if _, err := manager.RecoverOrphanCandidates(ctx); err == nil || !strings.Contains(err.Error(), "generation missing not found") {
		t.Fatalf("missing generation error lost: %v", err)
	}
	stored, err := repo.Get(ctx, record.CandidateID)
	if err != nil || stored == nil || stored.Status != CandidateStatusRegistered {
		t.Fatalf("record changed: record=%+v err=%v", stored, err)
	}
}

func TestOrphanRecoveryRejectsCorruptCandidateData(t *testing.T) {
	ctx := context.Background()
	db := setupSameIDTestDB(t)
	repo := NewCandidateRepository(db)
	if err := repo.Save(ctx, &CandidateRecord{CandidateID: "corrupt", ExtensionID: "example", Status: CandidateStatusPromoted}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE kernel_candidate_contributions SET instance_ids_json = ? WHERE candidate_id = ?", "[bad", "corrupt"); err != nil {
		t.Fatal(err)
	}
	manager := NewCandidateContributionManager(nil, nil, nil, repo, nil)
	_, err := manager.RecoverOrphanCandidates(ctx)
	if err == nil || !strings.Contains(err.Error(), "invalid character") {
		t.Fatalf("original JSON error lost: %v", err)
	}
	container := &Container{CandidateMgr: manager}
	if err := container.Recover(ctx); err == nil || !strings.Contains(err.Error(), "invalid character") {
		t.Fatalf("container recovery error lost: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM kernel_candidate_contributions WHERE candidate_id = ?", "corrupt").Scan(&count); err != nil || count != 1 {
		t.Fatalf("corrupt evidence removed: count=%d err=%v", count, err)
	}
}
