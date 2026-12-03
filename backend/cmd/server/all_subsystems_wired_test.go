package main

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/devicemesh/business"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	kernelexecution "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/featuregate"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
	"gorm.io/gorm"
)

func TestProductionFlagsAndUnifiedWiringEnabled(t *testing.T) {
	if !featuregate.Enabled(featuregate.NameRuntimeCanary) {
		t.Fatal("expected featuregate NameRuntimeCanary enabled by default")
	}
	if !featuregate.Enabled(featuregate.NameRouteInventory) {
		t.Fatal("expected featuregate NameRouteInventory enabled by default")
	}
	if !business.MemoryEvolutionIntentDedupeDefault || !business.MemoryEvolutionIntentDedupeEnabled() {
		t.Fatal("expected MemoryEvolutionIntentDedupe enabled by default")
	}
	if !business.MemorySourceMarkerWriteDefault || !business.MemorySourceMarkerWritesEnabled() {
		t.Fatal("expected MemorySourceMarkerWrites enabled by default")
	}

	execSvc := coreexec.NewExecutionService()
	if execSvc.StageLedger() == nil || execSvc.ConfirmationAuthority() == nil {
		t.Fatal("expected StageLedger and ConfirmationAuthority initialized on ExecutionService")
	}

	wsSvc := workspace.NewService(nil, nil)
	if wsSvc.UndoRegistry() == nil {
		t.Fatal("expected UndoRegistry initialized on workspace.Service")
	}

	registry := capability.NewToolRegistry()
	if err := registry.Register(context.Background(), capability.ToolDefinition{
		ID:           "tool.search.notes",
		CapabilityID: "notes.search",
		Name:         "search_notes",
		Description:  "search workspace notes by keyword",
		Enabled:      true,
	}); err != nil {
		t.Fatalf("register tool failed: %v", err)
	}
	facade := kernel.NewToolFacade(registry, &kernelexecution.ExecutionPipeline{})
	if facade.AsToolExecutor() == nil {
		t.Fatal("expected ToolFacade.AsToolExecutor non-nil")
	}
	agentCtx, err := facade.BuildAgentContext(context.Background(), kernel.InvocationScope{
		SpaceID:        "space-1",
		CharacterID:    "char-1",
		ConversationID: "conv-1",
	}, "search workspace notes", 2048, 5, false)
	if err != nil {
		t.Fatalf("BuildAgentContext failed: %v", err)
	}
	if len(agentCtx.Tools) == 0 {
		t.Fatal("expected BuildAgentContext to select matching tool")
	}

	_ = promotionlifecycle.NewChampionTable()
	_ = promotionlifecycle.NewBreakerTable()
	_ = interaction.NewEvolutionStore()
}

func TestTrackerTaskExperienceSourceFiltersScopeAndCutoff(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open memory sqlite failed: %v", err)
	}
	tracker := interaction.NewSQLiteInteractionTracker(db)
	if err := tracker.InitSchema(); err != nil {
		t.Fatalf("InitSchema failed: %v", err)
	}
	now := time.Now().UTC()
	if err := tracker.Create(context.Background(), &interaction.InteractionRecord{
		ID: "rec-1",
		Scope: interaction.InteractionScope{
			SpaceID:        "space-1",
			CharacterID:    "char-1",
			ConversationID: "conv-1",
			Channel:        "web",
		},
		Status:    interaction.InteractionStatusCompleted,
		CreatedAt: now.Add(-2 * time.Minute),
		UpdatedAt: now.Add(-time.Minute),
	}); err != nil {
		t.Fatalf("Create rec-1 failed: %v", err)
	}
	source := &trackerTaskExperienceSource{tracker: tracker}
	records, err := source.ListInteractionRecords(context.Background(), interaction.ReflectionScopeKey{
		SpaceID:        "space-1",
		CharacterID:    "char-1",
		ConversationID: "conv-1",
	}, now.Add(-10*time.Minute), 10)
	if err != nil {
		t.Fatalf("ListInteractionRecords failed: %v", err)
	}
	if len(records) != 1 || records[0].ID != "rec-1" {
		t.Fatalf("unexpected records: %+v", records)
	}
}

func TestTrackerTaskExperienceSourceRejectsMissingTracker(t *testing.T) {
	source := &trackerTaskExperienceSource{}
	if _, err := source.ListInteractionRecords(t.Context(), interaction.ReflectionScopeKey{CharacterID: "char1"}, time.Time{}, 10); err == nil {
		t.Fatal("missing tracker reported as empty evidence")
	}
}
