package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
)

type skillEffectivenessFixture struct {
	orch      *rsiOrchestrator
	container *extensionkernel.Container
	evoStore  *interaction.EvolutionStore
	ws        *interaction.EvolutionBuildWorkspace
	champions *promotionlifecycle.ChampionTable
	spaceID   string
	root      string
}

func newSkillEffectivenessFixture(t *testing.T) *skillEffectivenessFixture {
	t.Helper()
	ctx := t.Context()
	root := t.TempDir()
	extensionRoot := filepath.Join(root, "extensions")
	db := openTestRSIDB(t, filepath.Join(root, "rsi-skill-effectiveness.db"))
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
	return &skillEffectivenessFixture{orch: orch, container: container, evoStore: evoStore, ws: ws, champions: champions, spaceID: "space-promo", root: root}
}

func (f *skillEffectivenessFixture) addCandidate(t *testing.T, id, version, marker string) interaction.EvolutionCandidate {
	t.Helper()
	ref := "artifacts/rsi/m15-s05/effectiveness/" + id + "/SKILL.md"
	guideRef := "artifacts/rsi/m15-s05/effectiveness/" + id + "/references/guide.md"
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
		ID:              id,
		GoalID:          "goal-" + id,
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
	if err := f.evoStore.Add(cand); err != nil {
		t.Fatal(err)
	}
	return cand
}

func (f *skillEffectivenessFixture) promoteChampion(t *testing.T, cand interaction.EvolutionCandidate) {
	t.Helper()
	f.orch.mu.Lock()
	defer f.orch.mu.Unlock()
	prev := promotioncore.Champion{ID: cand.TargetID, Version: "0.0.0", Digest: "sha256:base", Generation: "gen-0"}
	if err := f.champions.CommitChampion(f.champions.CurrentRevision(), prev); err != nil {
		t.Fatal(err)
	}
	f.orch.championHistory[cand.TargetID] = []promotioncore.Champion{prev}
	if err := f.champions.Switch(f.champions.CurrentRevision(), promotioncore.Champion{
		ID: cand.TargetID, Version: cand.TargetRevision, Digest: cand.SnapshotHash, Generation: "gen-1",
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *skillEffectivenessFixture) promote(t *testing.T, cand interaction.EvolutionCandidate, rec *RSICycleRecord) RSISkillBindingState {
	t.Helper()
	f.orch.mu.Lock()
	defer f.orch.mu.Unlock()
	if err := f.orch.applyPromotedBindingLocked(context.Background(), cand, cand.TargetID, rec); err != nil {
		t.Fatal(err)
	}
	if err := f.orch.persistStateLocked(); err != nil {
		t.Fatal(err)
	}
	return f.orch.skillActiveBindings[cand.TargetID]
}

func TestRSISkillEffectivenessVerificationRecordsRealCapability(t *testing.T) {
	f := newSkillEffectivenessFixture(t)
	ctx := t.Context()
	cand := f.addCandidate(t, "cand-v2", "2.0.0", "promoted skill v2 instructions")
	f.promoteChampion(t, cand)
	rec := RSICycleRecord{SpaceID: f.spaceID, TargetKind: interaction.EvolutionTargetKindSkill, TargetID: cand.TargetID, CandidateID: cand.ID}
	binding := f.promote(t, cand, &rec)
	if !binding.InstalledByRSI || binding.PackageVersion != "2.0.0" || !binding.Enabled || binding.Scope == "" {
		t.Fatalf("install evidence missing: %+v", binding)
	}

	result, err := f.orch.VerifyCampaignApplication(ctx, RSICampaignRecord{
		SpaceID: f.spaceID, TargetKind: cand.TargetKind, TargetID: cand.TargetID, LastCandidateID: cand.ID,
	})
	if err != nil {
		t.Fatalf("verify effectiveness: %v", err)
	}
	if !result.Verified || result.Skill == nil {
		t.Fatalf("verification result=%+v", result)
	}
	evidence := result.Skill
	if evidence.PackageVersion != "2.0.0" || !evidence.Enabled || evidence.Scope == "" {
		t.Fatalf("package/enabled/scope evidence=%+v", evidence)
	}
	if evidence.ExecutionID == "" || evidence.ExecutionStatus != "succeeded" {
		t.Fatalf("execution evidence=%+v", evidence)
	}
	if evidence.ResourcePath == "" || evidence.ResourceVersion == "" || evidence.VerifiedAt == "" {
		t.Fatalf("resource evidence=%+v", evidence)
	}

	stored, ok := f.orch.skillBindingSnapshot(cand.TargetID)
	if !ok || stored.ExecutionID != evidence.ExecutionID || stored.ResourceVersion != evidence.ResourceVersion || stored.VerifiedAt == "" {
		t.Fatalf("persisted binding evidence=%+v ok=%t", stored, ok)
	}

	scope := extensionkernel.InvocationScope{SpaceID: f.spaceID, TraceID: "trace-effectiveness"}
	catalog, activated, activationErrors := f.container.ToolFacade.PrepareAgentSkillPrompt(ctx, scope, "请用 promo-demo 处理")
	if !strings.Contains(catalog, "promo-demo") || len(activated) != 1 || len(activationErrors) != 0 {
		t.Fatalf("normal runtime discovery catalog=%q activated=%#v errors=%#v", catalog, activated, activationErrors)
	}
	output := f.container.AgentSkillRuntime.ReadResource(ctx, scope, extensionkernel.ReadSkillResourceInput{
		Skill: "promo-demo", Path: "resources/promo-demo/references/guide.md",
	})
	if output.Error != "" || !strings.Contains(output.Content, "promoted skill v2 instructions") {
		t.Fatalf("skill capability output=%+v", output)
	}
	f.container.AgentSkillRuntime.EndRound(scope)

	receipt, err := f.orch.verifyCampaignBusiness(ctx, RSICampaignRecord{
		SpaceID: f.spaceID, TargetKind: cand.TargetKind, TargetID: cand.TargetID, LastCandidateID: cand.ID,
	}, result)
	if err != nil {
		t.Fatalf("business receipt: %v", err)
	}
	confirmed, ok := f.orch.skillBindingSnapshot(cand.TargetID)
	if !ok {
		t.Fatal("business verification cleared the promoted binding")
	}
	if confirmed.ExecutionID != evidence.ExecutionID {
		t.Fatalf("business verification re-executed the sample: %s vs %s", confirmed.ExecutionID, evidence.ExecutionID)
	}
	for _, want := range []string{"verified:business:skill:" + cand.ID, "pkg:2.0.0", "exec:" + confirmed.ExecutionID, "resource:" + confirmed.ResourceVersion} {
		if !strings.Contains(receipt, want) {
			t.Fatalf("business receipt %q missing %q", receipt, want)
		}
	}
}

func TestRSISkillEffectivenessVerificationDetectsDisabledBinding(t *testing.T) {
	f := newSkillEffectivenessFixture(t)
	ctx := t.Context()
	cand := f.addCandidate(t, "cand-v2", "2.0.0", "promoted skill v2 instructions")
	f.promoteChampion(t, cand)
	rec := RSICycleRecord{SpaceID: f.spaceID, TargetKind: interaction.EvolutionTargetKindSkill, TargetID: cand.TargetID, CandidateID: cand.ID}
	binding := f.promote(t, cand, &rec)
	service := f.container.AgentSkillRuntime
	if err := service.SetEnabled(ctx, f.spaceID, binding.ExtensionID, false); err != nil {
		t.Fatal(err)
	}
	if available := service.Available(ctx, extensionkernel.InvocationScope{SpaceID: f.spaceID}); len(available) != 0 {
		t.Fatalf("disabled skill must not be discoverable: %#v", available)
	}

	result, err := f.orch.VerifyCampaignApplication(ctx, RSICampaignRecord{
		SpaceID: f.spaceID, TargetKind: cand.TargetKind, TargetID: cand.TargetID, LastCandidateID: cand.ID,
	})
	if err == nil {
		t.Fatalf("disabled binding must fail effectiveness verification: %+v", result)
	}
	if result.Verified {
		t.Fatalf("disabled binding must not be verified: %+v", result)
	}
	if !strings.Contains(err.Error(), "disabl") && !strings.Contains(err.Error(), "enablement") {
		t.Fatalf("error must expose enablement cause: %v", err)
	}
	if _, ok := f.orch.skillBindingSnapshot(cand.TargetID); ok {
		t.Fatalf("failed verification must roll back the promoted binding")
	}
	_, total, err := service.Installed(ctx, f.spaceID, "", "", "", "", 1, 20)
	if err != nil || total != 0 {
		t.Fatalf("half-installed state remains: total=%d err=%v", total, err)
	}
}

func TestRSISkillEffectivenessFailureRestoresPreviousVersion(t *testing.T) {
	f := newSkillEffectivenessFixture(t)
	ctx := t.Context()
	candV1 := f.addCandidate(t, "cand-v1", "1.0.0", "promoted skill v1 instructions")
	candV2 := f.addCandidate(t, "cand-v2", "2.0.0", "promoted skill v2 instructions")
	f.promoteChampion(t, candV2)
	targetID := candV2.TargetID

	f.orch.mu.Lock()
	state, err := f.orch.installVerifiedSkillLocked(ctx, candV2, f.spaceID)
	if err != nil {
		f.orch.mu.Unlock()
		t.Fatal(err)
	}
	state.HasPrevious = true
	state.TargetID = targetID
	state.SpaceID = f.spaceID
	state.CandidateID = candV2.ID
	f.orch.skillBindingHistory[targetID] = append(f.orch.skillBindingHistory[targetID], RSISkillBindingState{
		HasPrevious: false, InstalledByRSI: true, CandidateID: candV1.ID, TargetID: targetID,
		Version: "1.0.0", SpaceID: f.spaceID, SnapshotHash: candV1.SnapshotHash,
	})
	f.orch.skillActiveBindings[targetID] = state
	if err := f.orch.persistStateLocked(); err != nil {
		f.orch.mu.Unlock()
		t.Fatal(err)
	}
	f.orch.mu.Unlock()

	if err := f.container.AgentSkillRuntime.SetEnabled(ctx, f.spaceID, state.ExtensionID, false); err != nil {
		t.Fatal(err)
	}
	result, err := f.orch.VerifyCampaignApplication(ctx, RSICampaignRecord{
		SpaceID: f.spaceID, TargetKind: candV2.TargetKind, TargetID: targetID, LastCandidateID: candV2.ID,
	})
	if err == nil || result.Verified {
		t.Fatalf("failed effectiveness must not verify: %+v %v", result, err)
	}

	available := f.container.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: f.spaceID})
	if len(available) != 1 || available[0].Version != "1.0.0" {
		t.Fatalf("previous skill version was not restored: %#v", available)
	}
	definition, err := f.container.AgentSkillRuntime.GetInstalled(ctx, f.spaceID, available[0].ExtensionID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(definition.Instructions.Text, "promoted skill v1 instructions") {
		t.Fatalf("restored definition=%#v", definition)
	}
	scope := extensionkernel.InvocationScope{SpaceID: f.spaceID, TraceID: "trace-restored"}
	catalog, activated, activationErrors := f.container.ToolFacade.PrepareAgentSkillPrompt(ctx, scope, "请用 promo-demo 处理")
	if !strings.Contains(catalog, "promo-demo") || len(activated) != 1 || len(activationErrors) != 0 {
		t.Fatalf("restored skill is not usable: catalog=%q activated=%#v errors=%#v", catalog, activated, activationErrors)
	}
	output := f.container.AgentSkillRuntime.ReadResource(ctx, scope, extensionkernel.ReadSkillResourceInput{
		Skill: "promo-demo", Path: "resources/promo-demo/references/guide.md",
	})
	if output.Error != "" || !strings.Contains(output.Content, "promoted skill v1 instructions") {
		t.Fatalf("restored resource=%+v", output)
	}
	f.container.AgentSkillRuntime.EndRound(scope)

	restored, ok := f.orch.skillBindingSnapshot(targetID)
	if !ok || restored.CandidateID != candV1.ID || restored.Version != "1.0.0" || !restored.Enabled {
		t.Fatalf("restored binding=%+v ok=%t", restored, ok)
	}
}

func TestRSISkillEffectivenessEvidenceSurvivesRestart(t *testing.T) {
	f := newSkillEffectivenessFixture(t)
	ctx := t.Context()
	cand := f.addCandidate(t, "cand-v2", "2.0.0", "promoted skill v2 instructions")
	f.promoteChampion(t, cand)
	rec := RSICycleRecord{SpaceID: f.spaceID, TargetKind: interaction.EvolutionTargetKindSkill, TargetID: cand.TargetID, CandidateID: cand.ID}
	f.promote(t, cand, &rec)
	first, err := f.orch.VerifyCampaignApplication(ctx, RSICampaignRecord{
		SpaceID: f.spaceID, TargetKind: cand.TargetKind, TargetID: cand.TargetID, LastCandidateID: cand.ID,
	})
	if err != nil || !first.Verified {
		t.Fatalf("initial effectiveness verification: %+v %v", first, err)
	}
	if err := f.container.Close(); err != nil {
		t.Fatal(err)
	}

	extensionRoot := filepath.Join(f.root, "extensions")
	restarted, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(f.root, "kernel.db")).WithExtensionRoot(extensionRoot).Build(ctx)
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
	restartedOrch := newRSIOrchestrator(f.orch.db, interaction.NewReflectionService(), f.evoStore, interaction.NewEvolutionBuildWorkspace(), f.champions, promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), restarted)

	stored, ok := restartedOrch.skillBindingSnapshot(cand.TargetID)
	if !ok {
		t.Fatal("skill binding did not survive restart")
	}
	if stored.PackageVersion != "2.0.0" || !stored.Enabled || stored.ExecutionID == "" || stored.ExecutionStatus != "succeeded" || stored.ResourceVersion == "" || stored.VerifiedAt == "" {
		t.Fatalf("restart binding evidence=%+v", stored)
	}

	second, err := restartedOrch.VerifyCampaignApplication(ctx, RSICampaignRecord{
		SpaceID: f.spaceID, TargetKind: cand.TargetKind, TargetID: cand.TargetID, LastCandidateID: cand.ID,
	})
	if err != nil || !second.Verified || second.Skill == nil {
		t.Fatalf("restart effectiveness verification: %+v %v", second, err)
	}
	if second.Skill.PackageVersion != "2.0.0" || second.Skill.ExecutionID == "" || second.Skill.ResourceVersion == "" {
		t.Fatalf("restart evidence=%+v", second.Skill)
	}
	if available := restarted.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: f.spaceID}); len(available) != 1 || available[0].Version != "2.0.0" {
		t.Fatalf("skills after restart=%#v", available)
	}
}

func TestRSIPromotedSkillRepeatedPromotionDoesNotDuplicateInstall(t *testing.T) {
	f := newSkillEffectivenessFixture(t)
	ctx := t.Context()
	cand := f.addCandidate(t, "cand-v2", "2.0.0", "promoted skill v2 instructions")
	f.promoteChampion(t, cand)
	rec := RSICycleRecord{SpaceID: f.spaceID, TargetKind: interaction.EvolutionTargetKindSkill, TargetID: cand.TargetID, CandidateID: cand.ID}
	first := f.promote(t, cand, &rec)
	service := f.container.AgentSkillRuntime
	_, totalBefore, err := service.Installed(ctx, f.spaceID, "", "", "", "", 1, 20)
	if err != nil {
		t.Fatal(err)
	}

	f.orch.mu.Lock()
	repeatErr := f.orch.applyPromotedBindingLocked(ctx, cand, cand.TargetID, &rec)
	f.orch.mu.Unlock()
	if repeatErr == nil {
		t.Fatal("repeated promotion must not report success")
	}
	if !strings.Contains(repeatErr.Error(), "already has promoted binding") {
		t.Fatalf("repeated promotion error=%v", repeatErr)
	}
	_, totalAfter, err := service.Installed(ctx, f.spaceID, "", "", "", "", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if totalBefore != 1 || totalAfter != 1 {
		t.Fatalf("repeated promotion changed installations: before=%d after=%d", totalBefore, totalAfter)
	}
	definition, err := service.GetInstalled(ctx, f.spaceID, first.ExtensionID)
	if err != nil || definition.Version != "2.0.0" {
		t.Fatalf("existing installation changed: %+v %v", definition, err)
	}
	if binding, ok := f.orch.skillBindingSnapshot(cand.TargetID); !ok || binding.ExtensionID != first.ExtensionID {
		t.Fatalf("repeated promotion changed the active binding: %+v", binding)
	}
}
