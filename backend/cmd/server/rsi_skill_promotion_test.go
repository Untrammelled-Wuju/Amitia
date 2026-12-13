package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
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

type skillUpgradeFixture struct {
	orch      *rsiOrchestrator
	container *extensionkernel.Container
	runtime   *extensionkernel.Runtime
	ws        *interaction.EvolutionBuildWorkspace
	evoStore  *interaction.EvolutionStore
	champions *promotionlifecycle.ChampionTable
	root      string
	spaceID   string
	targetID  string
}

func newSkillUpgradeFixture(t *testing.T) *skillUpgradeFixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	extensionRoot := filepath.Join(root, "extensions")
	db := openTestRSIDB(t, filepath.Join(root, "rsi-skill-upgrade.db"))
	container, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(root, "kernel.db")).WithExtensionRoot(extensionRoot).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	runtimeInstance, err := extensionkernel.NewRuntime(extensionRoot)
	if err != nil {
		t.Fatal(err)
	}
	runtimeInstance.SetContainer(container)
	ws := interaction.NewEvolutionBuildWorkspace()
	evoStore := interaction.NewEvolutionStore()
	champions := promotionlifecycle.NewChampionTable()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, ws, champions, promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), container)
	return &skillUpgradeFixture{orch: orch, container: container, runtime: runtimeInstance, ws: ws, evoStore: evoStore, champions: champions, root: root, spaceID: "space-upgrade", targetID: "skill.promo-demo"}
}

func (f *skillUpgradeFixture) addCandidate(t *testing.T, id, version, marker string) interaction.EvolutionCandidate {
	t.Helper()
	ref := "artifacts/rsi/m15-s05/promo-upgrade/" + id + "/SKILL.md"
	guideRef := "artifacts/rsi/m15-s05/promo-upgrade/" + id + "/references/guide.md"
	skillMD := []byte("---\nname: promo-demo\ndescription: Use when the user asks for a promoted demo\nmetadata:\n  version: " + version + "\nrequiredTools:\n  - id: notes.read\n    required: true\nactivation:\n  mode: auto\n  keywords:\n    - promo-demo\n---\n\n" + marker + "\n")
	if err := f.ws.Write(ref, skillMD); err != nil {
		t.Fatal(err)
	}
	if err := f.ws.Write(guideRef, []byte("# Promoted guide\n\n"+marker+"\n")); err != nil {
		t.Fatal(err)
	}
	digest, err := f.ws.SkillArtifactDigest(ref)
	if err != nil {
		t.Fatal(err)
	}
	cand := interaction.EvolutionCandidate{
		ID:              "cand-" + id,
		GoalID:          "goal-" + id,
		TargetKind:      interaction.EvolutionTargetKindSkill,
		TargetID:        f.targetID,
		SnapshotHash:    "cand:" + digest,
		ArtifactRef:     ref,
		ArtifactDigest:  digest,
		ContractVersion: "skill-v1",
		TargetRevision:  version,
		State:           interaction.EvolutionPromoted,
		Revision:        1,
	}
	if err := f.evoStore.Add(cand); err != nil {
		t.Fatal(err)
	}
	f.orch.mu.Lock()
	defer f.orch.mu.Unlock()
	base := promotioncore.Champion{ID: f.targetID, Version: "0.0.0", Digest: "sha256:base", Generation: "gen-0"}
	if err := f.champions.CommitChampion(f.champions.CurrentRevision(), base); err != nil {
		t.Fatal(err)
	}
	if err := f.champions.Switch(f.champions.CurrentRevision(), promotioncore.Champion{
		ID: f.targetID, Version: version, Digest: cand.SnapshotHash, Generation: "gen-1",
	}); err != nil {
		t.Fatal(err)
	}
	return cand
}

func (f *skillUpgradeFixture) promote(t *testing.T, cand interaction.EvolutionCandidate) RSISkillBindingState {
	t.Helper()
	rec := RSICycleRecord{SpaceID: f.spaceID, TargetKind: interaction.EvolutionTargetKindSkill, TargetID: f.targetID, CandidateID: cand.ID}
	f.orch.mu.Lock()
	defer f.orch.mu.Unlock()
	if err := f.orch.applyPromotedBindingLocked(context.Background(), cand, f.targetID, &rec); err != nil {
		t.Fatal(err)
	}
	if err := f.orch.persistStateLocked(); err != nil {
		t.Fatal(err)
	}
	binding, ok := f.orch.skillActiveBindings[f.targetID]
	if !ok {
		t.Fatal("skill binding missing after promotion")
	}
	return binding
}

func (f *skillUpgradeFixture) installedDefinition(t *testing.T, extensionID string) agent_skill.AgentSkillDefinition {
	t.Helper()
	definition, err := f.container.AgentSkillRuntime.GetInstalled(context.Background(), f.spaceID, extensionID)
	if err != nil {
		t.Fatal(err)
	}
	return definition
}

func TestRSIPromotedSkillConsecutiveUpgradeRollbackAndRestart(t *testing.T) {
	ctx := context.Background()
	f := newSkillUpgradeFixture(t)
	v1 := f.addCandidate(t, "v1", "1.0.0", "promoted skill v1 instructions")
	v2 := f.addCandidate(t, "v2", "2.0.0", "promoted skill v2 instructions")
	v3 := f.addCandidate(t, "v3", "3.0.0", "promoted skill v3 instructions")

	firstBinding := f.promote(t, v1)
	if firstBinding.ExtensionID == "" || firstBinding.Version != "1.0.0" {
		t.Fatalf("first binding=%+v", firstBinding)
	}
	secondBinding := f.promote(t, v2)
	if secondBinding.ExtensionID != firstBinding.ExtensionID || secondBinding.Version != "2.0.0" {
		t.Fatalf("second binding=%+v first=%+v", secondBinding, firstBinding)
	}
	thirdBinding := f.promote(t, v3)
	if thirdBinding.ExtensionID != firstBinding.ExtensionID || thirdBinding.Version != "3.0.0" {
		t.Fatalf("third binding=%+v first=%+v", thirdBinding, firstBinding)
	}
	definition := f.installedDefinition(t, firstBinding.ExtensionID)
	if definition.Version != "3.0.0" || !strings.Contains(definition.Instructions.Text, "promoted skill v3 instructions") {
		t.Fatalf("installed definition=%#v", definition)
	}
	items, total, err := f.container.AgentSkillRuntime.Installed(ctx, f.spaceID, "", "", "", "", 1, 20)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("consecutive upgrades duplicated installations: total=%d items=%d err=%v", total, len(items), err)
	}
	f.orch.mu.Lock()
	historyLen := len(f.orch.skillBindingHistory[f.targetID])
	f.orch.mu.Unlock()
	if historyLen != 3 {
		t.Fatalf("skill binding history length=%d want 3", historyLen)
	}

	duplicate := f.addCandidate(t, "v4-duplicate", "3.0.0", "promoted skill v3 instructions")
	f.orch.mu.Lock()
	duplicateErr := f.orch.applyPromotedBindingLocked(ctx, duplicate, f.targetID, &RSICycleRecord{SpaceID: f.spaceID, TargetKind: interaction.EvolutionTargetKindSkill, TargetID: f.targetID, CandidateID: duplicate.ID})
	f.orch.mu.Unlock()
	if duplicateErr == nil {
		t.Fatal("same-version upgrade must not report success")
	}
	afterFailure, ok := f.orch.skillBindingSnapshot(f.targetID)
	if !ok || afterFailure.CandidateID != v3.ID || afterFailure.Version != "3.0.0" {
		t.Fatalf("failed same-version upgrade changed binding=%+v ok=%t", afterFailure, ok)
	}
	if items, total, err := f.container.AgentSkillRuntime.Installed(ctx, f.spaceID, "", "", "", "", 1, 20); err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("failed same-version upgrade left extra installations: total=%d items=%d err=%v", total, len(items), err)
	}

	f.orch.mu.Lock()
	if err := f.orch.rollbackPromotedSkillBindingLocked(f.targetID); err != nil {
		f.orch.mu.Unlock()
		t.Fatalf("rollback promoted skill: %v", err)
	}
	rolled, _ := f.orch.skillActiveBindings[f.targetID]
	if err := f.orch.persistStateLocked(); err != nil {
		f.orch.mu.Unlock()
		t.Fatal(err)
	}
	f.orch.mu.Unlock()
	if rolled.Version != "2.0.0" {
		t.Fatalf("rollback restored version=%q want 2.0.0", rolled.Version)
	}
	definition = f.installedDefinition(t, firstBinding.ExtensionID)
	if definition.Version != "2.0.0" || !strings.Contains(definition.Instructions.Text, "promoted skill v2 instructions") {
		t.Fatalf("rollback definition=%#v", definition)
	}
	if available := f.container.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: f.spaceID}); len(available) != 1 || available[0].Version != "2.0.0" {
		t.Fatalf("skills after rollback=%#v", available)
	}

	if err := f.container.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(f.root, "kernel.db")).WithExtensionRoot(filepath.Join(f.root, "extensions")).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	restartedRuntime, err := extensionkernel.NewRuntime(filepath.Join(f.root, "extensions"))
	if err != nil {
		t.Fatal(err)
	}
	restartedRuntime.SetContainer(restarted)
	if err := restarted.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	restartedOrch := newRSIOrchestrator(f.orch.db, interaction.NewReflectionService(), f.evoStore, f.ws, f.champions, promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), restarted)
	if restartedOrch.initializationError != nil {
		t.Fatalf("restart initialization: %v", restartedOrch.initializationError)
	}
	stored, ok := restartedOrch.skillBindingSnapshot(f.targetID)
	if !ok || stored.PackageVersion != "2.0.0" || stored.ExtensionID != firstBinding.ExtensionID {
		t.Fatalf("restart binding=%+v ok=%t", stored, ok)
	}
	drifts := restartedOrch.reconcileRestoredState(ctx)
	for _, drift := range drifts {
		if drift.TargetID == f.targetID && (drift.Outcome == RSIRecoveryOutcomeFallback || drift.Outcome == RSIRecoveryOutcomeUnverified) {
			t.Fatalf("healthy restart reported skill drift: %+v", drift)
		}
	}
	if available := restarted.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: f.spaceID}); len(available) != 1 || available[0].Version != "2.0.0" {
		t.Fatalf("skills after restart=%#v", available)
	}
}

func TestRSIPromotedSkillUpgradePreservesUserLock(t *testing.T) {
	ctx := context.Background()
	f := newSkillUpgradeFixture(t)
	v1 := f.addCandidate(t, "v1", "1.0.0", "promoted skill v1 instructions")
	v2 := f.addCandidate(t, "v2", "2.0.0", "promoted skill v2 instructions")
	first := f.promote(t, v1)
	if err := f.container.AgentSkillRuntime.SetEnabled(ctx, f.spaceID, first.ExtensionID, false); err != nil {
		t.Fatal(err)
	}
	locked := f.installedDefinition(t, first.ExtensionID)
	if locked.Enabled {
		t.Fatal("user lock was not applied before upgrade")
	}

	second := f.promote(t, v2)
	if second.ExtensionID != first.ExtensionID || second.Version != "2.0.0" {
		t.Fatalf("upgrade binding=%+v first=%+v", second, first)
	}
	definition := f.installedDefinition(t, first.ExtensionID)
	if definition.Version != "2.0.0" || definition.Enabled {
		t.Fatalf("upgrade lost user lock or version=%#v", definition)
	}
	if _, total, err := f.container.AgentSkillRuntime.Installed(ctx, f.spaceID, "", "", "", "", 1, 20); err != nil || total != 1 {
		t.Fatalf("upgrade changed installations: total=%d err=%v", total, err)
	}
}

func TestRSIPromotedSkillStartupReconcileRequiresRealInstallation(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-skill-reconcile-missing.db"))
	root := t.TempDir()
	container, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(root, "kernel.db")).WithExtensionRoot(filepath.Join(root, "extensions")).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer container.Close()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), interaction.NewEvolutionStore(), interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), container)
	targetID := "skill.promo-demo"
	orch.mu.Lock()
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: targetID, Version: "9.9.9", Digest: "sha256:dead", Generation: "gen-1",
	}); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	orch.skillActiveBindings[targetID] = RSISkillBindingState{
		InstalledByRSI: true, CandidateID: "cand-dead", TargetID: targetID,
		ExtensionID: "local.agentskill/dead-promo-demo", Version: "9.9.9", PackageVersion: "9.9.9",
		SpaceID: "space-dead", SnapshotHash: "sha256:dead",
	}
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	orch.mu.Unlock()

	drifts := orch.reconcileRestoredState(ctx)
	found := false
	for _, drift := range drifts {
		if drift.TargetID == targetID && drift.Outcome == RSIRecoveryOutcomeUnverified {
			found = true
			if !strings.Contains(drift.Reason, "unavailable") && !strings.Contains(drift.Reason, "state=") && !strings.Contains(drift.Reason, "enablement=") {
				t.Fatalf("drift reason=%q", drift.Reason)
			}
		}
	}
	if !found {
		t.Fatalf("missing real installation must report unverified drift: %+v", drifts)
	}
	if _, ok := orch.skillBindingSnapshot(targetID); ok {
		t.Fatal("stale skill binding mirror must be removed after failed reconcile")
	}
}

func TestRSIPromotedSkillIdentityMismatchRejected(t *testing.T) {
	f := newSkillUpgradeFixture(t)
	v1 := f.addCandidate(t, "v1", "1.0.0", "promoted skill v1 instructions")
	first := f.promote(t, v1)

	rawRef := "artifacts/rsi/m15-s05/promo-upgrade/other/SKILL.md"
	if err := f.ws.Write(rawRef, []byte("---\nname: other-demo\ndescription: other\nmetadata:\n  version: 4.0.0\nactivation:\n  mode: auto\n---\n\nother\n")); err != nil {
		t.Fatal(err)
	}
	digest, err := f.ws.SkillArtifactDigest(rawRef)
	if err != nil {
		t.Fatal(err)
	}
	cand := interaction.EvolutionCandidate{
		ID: "cand-other", GoalID: "goal-other", TargetKind: interaction.EvolutionTargetKindSkill,
		TargetID: f.targetID, SnapshotHash: "cand:" + digest, ArtifactRef: rawRef, ArtifactDigest: digest,
		ContractVersion: "skill-v1", TargetRevision: "4.0.0", State: interaction.EvolutionPromoted, Revision: 1,
	}
	if err := f.evoStore.Add(cand); err != nil {
		t.Fatal(err)
	}
	f.orch.mu.Lock()
	err = f.orch.applyPromotedBindingLocked(context.Background(), cand, f.targetID, &RSICycleRecord{SpaceID: f.spaceID, TargetKind: interaction.EvolutionTargetKindSkill, TargetID: f.targetID, CandidateID: cand.ID})
	f.orch.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Fatalf("identity mismatch must be rejected with original cause, got %v", err)
	}
	after, ok := f.orch.skillBindingSnapshot(f.targetID)
	if !ok || after.ExtensionID != first.ExtensionID || after.Version != "1.0.0" {
		t.Fatalf("rejected identity change altered binding=%+v ok=%t", after, ok)
	}
}

func TestRSIPromotedSkillUpgradeAfterInstallationMissingReinstalls(t *testing.T) {
	ctx := context.Background()
	f := newSkillUpgradeFixture(t)
	v1 := f.addCandidate(t, "v1", "1.0.0", "promoted skill v1 instructions")
	v2 := f.addCandidate(t, "v2", "2.0.0", "promoted skill v2 instructions")
	first := f.promote(t, v1)
	f.orch.mu.Lock()
	if err := f.orch.removePromotedSkill(ctx, f.spaceID, first.ExtensionID); err != nil {
		f.orch.mu.Unlock()
		t.Fatalf("remove installed skill: %v", err)
	}
	f.orch.mu.Unlock()
	if _, err := f.container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(first.ExtensionID)); err == nil {
		t.Fatal("installation must be missing before recovery promotion")
	}
	second := f.promote(t, v2)
	if second.ExtensionID != first.ExtensionID || second.Version != "2.0.0" {
		t.Fatalf("recovery binding=%+v first=%+v", second, first)
	}
	definition := f.installedDefinition(t, first.ExtensionID)
	if definition.Version != "2.0.0" || !strings.Contains(definition.Instructions.Text, "promoted skill v2 instructions") {
		t.Fatalf("recovered definition=%#v", definition)
	}
	if available := f.container.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: f.spaceID}); len(available) != 1 || available[0].Version != "2.0.0" {
		t.Fatalf("skills after recovery=%#v", available)
	}
}
