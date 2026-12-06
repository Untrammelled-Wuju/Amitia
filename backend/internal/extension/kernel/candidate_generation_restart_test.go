package kernel

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCandidateGenerationPersistsAcrossContainerRestart(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(root, "kernel.db")
	extRoot := filepath.Join(root, "extensions")
	container, err := NewContainerBuilder().WithDBPath(dbPath).WithExtensionRoot(extRoot).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	gen, err := container.UpdateGenerationMgr.Prepare(ctx, "restart-test", "1", "test-hash")
	if err != nil {
		t.Fatal(err)
	}
	record := &CandidateRecord{CandidateID: "restart-candidate", ExtensionID: "restart-test", GenerationID: gen.GenerationID, CandidateGeneration: int64(gen.Generation), DefinitionHash: "test-hash", Status: CandidateStatusRegistered}
	if err := container.CandidateRepository.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	if err := container.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewContainerBuilder().WithDBPath(dbPath).WithExtensionRoot(extRoot).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { restarted.Close() })
	if _, err := restarted.UpdateGenerationMgr.Get(ctx, "restart-test", gen.GenerationID); err != nil {
		t.Fatalf("generation missing after restart: %v", err)
	}
	cleaned, err := restarted.CandidateMgr.RecoverOrphanCandidates(ctx)
	if err != nil || len(cleaned) != 1 || cleaned[0] != record.CandidateID {
		t.Fatalf("orphan recovery failed: cleaned=%v err=%v", cleaned, err)
	}
	newGen, err := restarted.UpdateGenerationMgr.Prepare(ctx, "restart-test", "2", "new-hash")
	if err != nil || newGen.Generation <= gen.Generation {
		t.Fatalf("generation was reused: old=%+v new=%+v err=%v", gen, newGen, err)
	}
}
