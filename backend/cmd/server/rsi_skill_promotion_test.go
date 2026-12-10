package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
)

func writePromotedSkillWorkspace(t *testing.T, version, marker string) (*interaction.EvolutionBuildWorkspace, interaction.EvolutionCandidate) {
	t.Helper()
	ws := interaction.NewEvolutionBuildWorkspace()
	ref := "artifacts/rsi/m15-s05/skill/cand-promo/SKILL.md"
	guideRef := "artifacts/rsi/m15-s05/skill/cand-promo/references/guide.md"
	skillMD := []byte("---\nname: promo-demo\ndescription: Use when the user asks for a promoted demo\nmetadata:\n  version: " + version + "\nrequiredTools:\n  - id: notes.read\n    required: true\nactivation:\n  mode: auto\n  keywords:\n    - promo-demo\n---\n\n" + marker + "\n")
	if err := ws.Write(ref, skillMD); err != nil {
		t.Fatal(err)
	}
	if err := ws.Write(guideRef, []byte("# Promoted guide\n\n"+marker+"\n")); err != nil {
		t.Fatal(err)
	}
	digest, err := ws.SkillArtifactDigest(ref)
	if err != nil {
		t.Fatal(err)
	}
	cand := interaction.EvolutionCandidate{
		ID:              "cand-skill-promo",
		GoalID:          "goal-skill-promo",
		TargetKind:      interaction.EvolutionTargetKindSkill,
		TargetID:        "skill.promo-demo",
		SnapshotHash:    "cand:" + digest,
		ArtifactRef:     ref,
		ArtifactDigest:  digest,
		ContractVersion: "skill-v1",
		TargetRevision:  version,
		State:           interaction.EvolutionPromoted,
		Revision:        1,
	}
	return ws, cand
}

func TestRSIPromotedSkillUsesExistingInstallAndRuntime(t *testing.T) {
	ctx := t.Context()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-skill-promotion.db"))
	root := t.TempDir()
	extensionRoot := filepath.Join(root, "extensions")
	container, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(root, "kernel.db")).WithExtensionRoot(extensionRoot).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	runtimeInstance, err := extensionkernel.NewRuntime(extensionRoot)
	if err != nil {
		t.Fatal(err)
	}
	runtimeInstance.SetContainer(container)
	ws, cand := writePromotedSkillWorkspace(t, "2.0.0", "promoted skill v2 instructions")
	evoStore := interaction.NewEvolutionStore()
	if err := evoStore.Add(cand); err != nil {
		t.Fatal(err)
	}
	championTable := promotionlifecycle.NewChampionTable()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, ws, championTable, promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), container)
	targetID := cand.TargetID
	orch.mu.Lock()
	prev := promotioncore.Champion{ID: targetID, Version: "0.0.0", Digest: "sha256:base", Generation: "gen-0"}
	if err := orch.championTable.CommitChampion(orch.championTable.CurrentRevision(), prev); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	orch.championHistory[targetID] = []promotioncore.Champion{prev}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: targetID, Version: "2.0.0", Digest: cand.SnapshotHash, Generation: "gen-1",
	}); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	rec := RSICycleRecord{SpaceID: "space-promo", TargetKind: interaction.EvolutionTargetKindSkill, TargetID: targetID, CandidateID: cand.ID}
	if err := orch.applyPromotedBindingLocked(ctx, cand, targetID, &rec); err != nil {
		orch.mu.Unlock()
		t.Fatalf("apply promoted skill binding: %v", err)
	}
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	binding := orch.skillActiveBindings[targetID]
	orch.mu.Unlock()
	if !rec.SkillBound || rec.SkillVersion != "2.0.0" {
		t.Fatalf("cycle record skill binding=%+v", rec)
	}
	if !binding.InstalledByRSI || binding.ExtensionID == "" {
		t.Fatalf("skill binding=%+v", binding)
	}
	service := container.AgentSkillRuntime
	definition, err := service.GetInstalled(ctx, "space-promo", binding.ExtensionID)
	if err != nil {
		t.Fatal(err)
	}
	if definition.Name != "promo-demo" || definition.Version != "2.0.0" || definition.OwnerSpaceID != "space-promo" {
		t.Fatalf("installed definition=%#v", definition)
	}
	if len(definition.RequiredTools) != 1 || definition.RequiredTools[0].ToolID != "notes.read" {
		t.Fatalf("required tools=%#v", definition.RequiredTools)
	}
	items, total, err := service.Installed(ctx, "space-promo", "", "", "", "", 1, 20)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("installed list items=%#v total=%d err=%v", items, total, err)
	}
	scope := extensionkernel.InvocationScope{SpaceID: "space-promo", TraceID: "trace-promo"}
	catalog, activated, activationErrors := container.ToolFacade.PrepareAgentSkillPrompt(ctx, scope, "请用 promo-demo 处理")
	if !strings.Contains(catalog, "promo-demo") || len(activated) != 1 || len(activationErrors) != 0 {
		t.Fatalf("normal agent discovery catalog=%q activated=%#v errors=%#v", catalog, activated, activationErrors)
	}
	output := service.ReadResource(ctx, scope, extensionkernel.ReadSkillResourceInput{
		Skill: "promo-demo", Path: "resources/promo-demo/references/guide.md",
	})
	if output.Error != "" || !strings.Contains(output.Content, "promoted skill v2 instructions") {
		t.Fatalf("skill execution resource=%#v", output)
	}
	service.EndRound(scope)
	if err := container.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(root, "kernel.db")).WithExtensionRoot(extensionRoot).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	restartedRuntime, err := extensionkernel.NewRuntime(extensionRoot)
	if err != nil {
		t.Fatal(err)
	}
	restartedRuntime.SetContainer(restarted)
	if err := restarted.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if items := restarted.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: "space-promo"}); len(items) != 1 || items[0].Version != "2.0.0" {
		t.Fatalf("skills after restart=%#v", items)
	}

	restartedOrch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, ws, championTable, promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), restarted)
	if _, err := restartedOrch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: targetID, Reason: "test rollback"}); err != nil {
		t.Fatalf("rollback promoted skill: %v", err)
	}
	if items := restarted.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: "space-promo"}); len(items) != 0 {
		t.Fatalf("skill remained after rollback: %#v", items)
	}

	oldWS, _ := writePromotedSkillWorkspace(t, "1.0.0", "promoted skill v1 instructions")
	oldFiles := map[string][]byte{}
	for _, file := range oldWS.Files() {
		data, _ := oldWS.Read(file)
		oldFiles[file] = data
	}
	extensionID, err := acquisition.InstallWorkspaceSkill(ctx, restarted.AcquisitionSkillPort, "space-promo", oldFiles)
	if err != nil {
		t.Fatal(err)
	}
	definition, err = restarted.AgentSkillRuntime.GetInstalled(ctx, "space-promo", extensionID)
	if err != nil {
		t.Fatal(err)
	}
	if definition.Version != "1.0.0" || !strings.Contains(definition.Instructions.Text, "promoted skill v1 instructions") {
		t.Fatalf("rollback restore definition=%#v", definition)
	}
}
