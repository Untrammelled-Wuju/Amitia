package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	approvalexec "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/interaction"
	coresystem "github.com/u-ai/backend/internal/system"
)

var r0402RankingTools = []capability.ToolDefinition{
	{
		ID: "tool.memory", Name: "memory_search", ModelName: "memory_search", Enabled: true,
		InputSchema: []byte(`{"type":"object"}`),
		Metadata:    map[string]any{"keywords": []string{"memory"}, "domains": []string{"memory"}},
	},
}

func r0402RestartRankingContainer(t *testing.T, broker *approvalexec.ApprovalBroker) *extensionkernel.Container {
	t.Helper()
	toolReg := capability.NewToolRegistry()
	for _, tool := range r0402RankingTools {
		if err := toolReg.Register(context.Background(), tool); err != nil {
			t.Fatalf("register tool on restart: %v", err)
		}
	}
	facade := extensionkernel.NewToolFacade(toolReg, nil)
	return &extensionkernel.Container{
		ToolRegistry:        toolReg,
		ToolFacade:          facade,
		CapabilityProviders: capability.NewProviderRegistry(),
		ApprovalBroker:      broker,
	}
}

func r0402StrategyCycle(t *testing.T, router *gin.Engine, orch *rsiOrchestrator, objective, revision string) (string, string) {
	t.Helper()
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: objective, SourceRevision: revision,
		Payload: map[string]string{"vectorWeight": "0.80", "keywordWeight": "0.10", "recencyWeight": "0.10", "topK": "2"},
	})
	approvalID, _ := body["approvalId"].(string)
	candidateID, _ := body["candidateId"].(string)
	if code != http.StatusOK || approvalID == "" || candidateID == "" || body["waitingApproval"] != true {
		t.Fatalf("expected pending strategy promotion: code=%d body=%v", code, body)
	}
	return approvalID, candidateID
}

func TestRSIPromotionBindingFailureLeavesNoPromotedIllusion(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	approvalID, candidateID := r0402StrategyCycle(t, router, orch, "binding failure injection", "bind-fail-1")
	before := orch.championTable.CurrentRevision()
	approved, err := orch.ResolveApproval(ctx, approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	orch.promotionFaults.bindingError = errors.New("injected binding failure")
	cycle, updated, promoErr := orch.executeApprovedPromotion(ctx, approved)
	if promoErr == nil || !strings.Contains(promoErr.Error(), "injected binding failure") {
		t.Fatalf("original binding error must reach caller: %+v %v", cycle, promoErr)
	}
	if cycle.Promoted {
		t.Fatalf("failed binding must not report promoted: %+v", cycle)
	}
	if updated.PromotionState != "unknown" {
		t.Fatalf("failed promotion state=%q", updated.PromotionState)
	}
	stored, err := orch.evolutionStore.Get(candidateID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != interaction.EvolutionEvaluated {
		t.Fatalf("candidate must stay evaluated after binding failure, got %s", stored.State)
	}
	if orch.championTable.CurrentRevision() != before {
		t.Fatalf("champion revision changed after binding failure: before=%d after=%d", before, orch.championTable.CurrentRevision())
	}
	if _, active := orch.StrategyLoader().Active("core.strategy"); active {
		t.Fatal("strategy must not be active after binding failure")
	}
	if _, err := orch.ResolveApproval(ctx, approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true); err == nil {
		t.Fatal("failed promotion must not be replayed into success")
	}
}

func TestRSIPromotionPersistenceFailureSurfacesOriginalError(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	approvalID, candidateID := r0402StrategyCycle(t, router, orch, "persist failure injection", "persist-fail-1")
	approved, err := orch.ResolveApproval(ctx, approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	orch.promotionFaults.persistenceError = errors.New("injected persistence failure")
	cycle, _, promoErr := orch.executeApprovedPromotion(ctx, approved)
	if promoErr == nil || !strings.Contains(promoErr.Error(), "injected persistence failure") {
		t.Fatalf("persistence error must be joined into result: %+v %v", cycle, promoErr)
	}
	if !strings.Contains(orch.persistenceError, "injected persistence failure") {
		t.Fatalf("persistence error must remain observable: %q", orch.persistenceError)
	}
	stored, err := orch.evolutionStore.Get(candidateID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != interaction.EvolutionPromoted {
		t.Fatalf("process-local commit stands while durability failed: %s", stored.State)
	}
}

func TestRSIPromotionCandidateCASConflictCompensatesChampionAndBinding(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0402_cas.db")
	router, orch, container := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
	ctx := context.Background()
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/trusted-cases", map[string]any{
		"toolRankingCases": []RSIToolRankingCase{
			{CaseID: "rk-mem", Query: "memory search", RelevantIDs: []string{"tool.memory"}, Limit: 2, SpaceID: "space-prod"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("seed trusted cases: %d %v", code, body)
	}
	goal, _, err := orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
		OriginType: "user_explicit", SpaceID: "space-prod",
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget,
		Objective: "promote tool ranking policy", Scope: "space:space-prod",
	})
	if err != nil {
		t.Fatal(err)
	}
	code, cycleBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		SpaceID: "space-prod", GoalID: goal.ID,
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget,
		Objective: "promote tool ranking policy", Source: "direct_user", Explicit: true, ApproverID: "owner-1",
		Payload: map[string]string{"kind": "strategy", "lexical": "1.0", "domain": "0.5", "usage": "0.0", "explicit": "0.0"},
	})
	approvalID, _ := cycleBody["approvalId"].(string)
	candidateID, _ := cycleBody["candidateId"].(string)
	if code != http.StatusOK || approvalID == "" || candidateID == "" {
		t.Fatalf("expected pending ranking promotion: %d %v", code, cycleBody)
	}
	beforeChampion, beforeOK := orch.championTable.Lookup(interaction.ToolRankingStrategyTarget)
	approved, err := orch.ResolveApproval(ctx, approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	orch.promotionFaults.candidateCASFail = true
	cycle, _, promoErr := orch.executeApprovedPromotion(ctx, approved)
	if promoErr == nil || !strings.Contains(promoErr.Error(), "模拟 CAS 冲突") {
		t.Fatalf("injected CAS conflict must reach caller: %+v %v", cycle, promoErr)
	}
	if cycle.Promoted {
		t.Fatalf("CAS conflict must not report promoted: %+v", cycle)
	}
	stored, err := orch.evolutionStore.Get(candidateID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != interaction.EvolutionEvaluated {
		t.Fatalf("candidate must stay evaluated after CAS conflict, got %s", stored.State)
	}
	if afterChampion, afterOK := orch.championTable.Lookup(interaction.ToolRankingStrategyTarget); afterOK {
		seeded, _ := baselineChampionForTarget(interaction.ToolRankingStrategyTarget)
		if afterChampion != seeded {
			t.Fatalf("CAS conflict must restore baseline champion: before=%+v ok=%t after=%+v", beforeChampion, beforeOK, afterChampion)
		}
	}
	if got := container.ToolFacade.RankingPolicy().Snapshot().Version; got != capability.RankingVersionLexical {
		t.Fatalf("CAS conflict must compensate ranking binding, got %q", got)
	}

	orch.promotionFaults.candidateCASFail = false
	code, secondBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		SpaceID: "space-prod", GoalID: goal.ID,
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget,
		Objective: "promote tool ranking policy again", Source: "direct_user", Explicit: true, ApproverID: "owner-1",
		Payload: map[string]string{"kind": "strategy", "lexical": "1.0", "domain": "0.5", "usage": "0.0", "explicit": "0.0"},
	})
	secondApproval, _ := secondBody["approvalId"].(string)
	if code != http.StatusOK || secondApproval == "" {
		t.Fatalf("stable path must keep working after compensation: %d %v", code, secondBody)
	}
	secondApproved, err := orch.ResolveApproval(ctx, secondApproval, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := orch.executeApprovedPromotion(ctx, secondApproved); err != nil {
		t.Fatalf("stable promotion path regressed: %v", err)
	}
	if got := container.ToolFacade.RankingPolicy().Snapshot().Version; got == capability.RankingVersionLexical {
		t.Fatalf("stable promotion did not bind ranking policy: %q", got)
	}
}

func TestRSIPromotedPluginRecoversBindingFromFrozenArtifact(t *testing.T) {
	ctx := context.Background()
	container, _, _ := newRSIPluginCandidateTestKernel(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_r0402_recover.db"))
	seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")

	manifest := []byte(rsiPluginCandidateTestManifest)
	entry := []byte(rsiPluginCandidateTestEntry)
	probe := interaction.EvolutionCandidate{TargetKind: interaction.EvolutionTargetKindPlugin, ArtifactRef: "artifacts/rsi/m15-s05/manifest.json", EntryPoint: "index.js"}
	ws := interaction.NewEvolutionBuildWorkspace()
	if err := ws.Write("artifacts/rsi/m15-s05/manifest.json", manifest); err != nil {
		t.Fatal(err)
	}
	if err := ws.Write("artifacts/rsi/m15-s05/index.js", entry); err != nil {
		t.Fatal(err)
	}
	_, snapErr := ws.SnapshotPluginCandidate(probe)
	if snapErr == nil {
		t.Fatal("probe expected digest mismatch to reveal computed artifact digest")
	}
	gotMarker := "got="
	start := strings.Index(snapErr.Error(), gotMarker)
	if start < 0 {
		t.Fatalf("cannot parse artifact digest from %v", snapErr)
	}
	rest := snapErr.Error()[start+len(gotMarker):]
	end := strings.Index(rest, " ")
	if end < 0 {
		t.Fatalf("cannot parse artifact digest from %v", snapErr)
	}
	digest := rest[:end]

	sum := sha256.Sum256(manifest)
	fileDigest := hex.EncodeToString(sum[:])
	cand := interaction.EvolutionCandidate{
		ID: "cand-recover-frozen", GoalID: "goal-recover", TargetKind: interaction.EvolutionTargetKindPlugin,
		TargetID: "text.wordcount", TargetRevision: "1.0.0", ArtifactDigest: digest,
		ContractVersion: "plugin-v1", EntryPoint: "index.js", SnapshotHash: "sha256:" + digest,
		State: interaction.EvolutionEvaluated, Revision: 1, ArtifactRef: "artifacts/rsi/m15-s05/manifest.json",
	}
	zero := uint64(0)
	pending := RSIPendingPromotion{
		Candidate: cand, Objective: "recover frozen plugin", TargetID: cand.TargetID, SourceRev: "1.0.0",
		ExpectedRevision: &zero, CycleRecord: RSICycleRecord{CandidateID: cand.ID, TargetKind: cand.TargetKind, TargetID: cand.TargetID},
		ArtifactFiles: map[string][]byte{"artifacts/rsi/m15-s05/manifest.json": manifest, "artifacts/rsi/m15-s05/index.js": entry},
		ArtifactDigests: map[string]string{"artifacts/rsi/m15-s05/manifest.json": fileDigest, "artifacts/rsi/m15-s05/index.js": func() string {
			s := sha256.Sum256(entry)
			return hex.EncodeToString(s[:])
		}()},
		EvidenceSource: "trusted-runtime",
	}
	pending.fillPendingPromotionIdentity()

	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := restorePromotionArtifacts(orch.evolutionWorkspace, pending); err != nil {
		t.Fatalf("restore frozen artifacts: %v", err)
	}
	if _, ok := orch.peekPluginCandidate(cand.ID); ok {
		t.Fatal("session loss scenario must start without an in-memory candidate handle")
	}
	var rec RSICycleRecord
	orch.mu.Lock()
	err := orch.applyPromotedBindingLocked(ctx, cand, cand.TargetID, &rec)
	orch.mu.Unlock()
	if err != nil {
		t.Fatalf("recover promoted plugin from frozen artifact: %v", err)
	}
	active, ok := orch.pluginActiveBindings[cand.TargetID]
	if !ok || active.RuntimeInstanceID == "" || active.RuntimeInstanceID == cand.ID {
		t.Fatalf("recovered binding must carry host runtime identity: %+v", active)
	}
	instances := container.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(cand.TargetID))
	if len(instances) != 1 || string(instances[0].RuntimeInstanceID) != active.RuntimeInstanceID {
		t.Fatalf("recovered binding did not register provider instance: %+v want=%s", instances, active.RuntimeInstanceID)
	}

	orch.mu.Lock()
	repeatErr := orch.applyPromotedBindingLocked(ctx, cand, cand.TargetID, &rec)
	orch.mu.Unlock()
	if repeatErr != nil {
		t.Fatalf("replay of recovered binding must be idempotent: %v", repeatErr)
	}
	if instances := container.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(cand.TargetID)); len(instances) != 1 {
		t.Fatalf("replay duplicated provider instance: %+v", instances)
	}
}

func TestRSIPromotionInterruptedApplyingRestartRecovery(t *testing.T) {
	t.Run("applied binding converges on restart", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "rsi_r0402_resume.db")
		router, orch, container := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
		ctx := context.Background()
		code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/trusted-cases", map[string]any{
			"toolRankingCases": []RSIToolRankingCase{{CaseID: "rk-mem", Query: "memory search", RelevantIDs: []string{"tool.memory"}, Limit: 2, SpaceID: "space-prod"}},
		})
		if code != http.StatusOK {
			t.Fatalf("seed trusted cases: %d %v", code, body)
		}
		goal, _, err := orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
			OriginType: "user_explicit", SpaceID: "space-prod",
			TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget,
			Objective: "resume applied promotion", Scope: "space:space-prod",
		})
		if err != nil {
			t.Fatal(err)
		}
		code, cycleBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
			SpaceID: "space-prod", GoalID: goal.ID, TargetKind: interaction.EvolutionTargetKindStrategy,
			TargetID: interaction.ToolRankingStrategyTarget, Objective: "resume applied promotion",
			Source: "direct_user", Explicit: true, ApproverID: "owner-1",
			Payload: map[string]string{"kind": "strategy", "lexical": "1.0", "domain": "0.5", "usage": "0.0", "explicit": "0.0"},
		})
		approvalID, _ := cycleBody["approvalId"].(string)
		if code != http.StatusOK || approvalID == "" {
			t.Fatalf("pending promotion missing: %d %v", code, cycleBody)
		}
		approved, err := orch.ResolveApproval(ctx, approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
		if err != nil {
			t.Fatal(err)
		}
		applying, err := orch.setPromotionState(ctx, approved, "ready", "applying", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := orch.finalizeApprovedEvolution(ctx, applying); err != nil {
			t.Fatalf("simulate crash after successful apply: %v", err)
		}

		restartedDB := openTestRSIDB(t, dbPath)
		container2 := r0402RestartRankingContainer(t, container.ApprovalBroker)
		orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, container2)
		if orch2.initializationError != nil {
			t.Fatalf("restart initialization: %v", orch2.initializationError)
		}
		stored, err := orch2.loadApprovalLocked(ctx, approvalID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.PromotionState != "applied_unverified" {
			t.Fatalf("applied interrupted promotion must converge, state=%q err=%q", stored.PromotionState, stored.PromotionError)
		}
		if got := container2.ToolFacade.RankingPolicy().Snapshot().Version; got == capability.RankingVersionLexical {
			t.Fatalf("restored ranking version=%q", got)
		}
	})

	t.Run("unapplied interruption is marked unknown", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "rsi_r0402_unknown.db")
		router, orch, container := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
		ctx := context.Background()
		code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/trusted-cases", map[string]any{
			"toolRankingCases": []RSIToolRankingCase{{CaseID: "rk-mem", Query: "memory search", RelevantIDs: []string{"tool.memory"}, Limit: 2, SpaceID: "space-prod"}},
		})
		if code != http.StatusOK {
			t.Fatalf("seed trusted cases: %d %v", code, body)
		}
		goal, _, err := orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
			OriginType: "user_explicit", SpaceID: "space-prod",
			TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: interaction.ToolRankingStrategyTarget,
			Objective: "interrupted before apply", Scope: "space:space-prod",
		})
		if err != nil {
			t.Fatal(err)
		}
		code, cycleBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
			SpaceID: "space-prod", GoalID: goal.ID, TargetKind: interaction.EvolutionTargetKindStrategy,
			TargetID: interaction.ToolRankingStrategyTarget, Objective: "interrupted before apply",
			Source: "direct_user", Explicit: true, ApproverID: "owner-1",
			Payload: map[string]string{"kind": "strategy", "lexical": "1.0", "domain": "0.5", "usage": "0.0", "explicit": "0.0"},
		})
		approvalID, _ := cycleBody["approvalId"].(string)
		if code != http.StatusOK || approvalID == "" {
			t.Fatalf("pending promotion missing: %d %v", code, cycleBody)
		}
		approved, err := orch.ResolveApproval(ctx, approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := orch.setPromotionState(ctx, approved, "ready", "applying", ""); err != nil {
			t.Fatal(err)
		}

		restartedDB := openTestRSIDB(t, dbPath)
		container2 := r0402RestartRankingContainer(t, container.ApprovalBroker)
		orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, container2)
		if orch2.initializationError != nil {
			t.Fatalf("restart initialization: %v", orch2.initializationError)
		}
		stored, err := orch2.loadApprovalLocked(ctx, approvalID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.PromotionState != "unknown" || !strings.Contains(stored.PromotionError, "process restarted") {
			t.Fatalf("unapplied interruption must be explicit unknown: %+v", stored)
		}
		if got := container2.ToolFacade.RankingPolicy().Snapshot().Version; got != capability.RankingVersionLexical {
			t.Fatalf("unapplied interruption must not bind ranking: %q", got)
		}
	})
}

func TestRSIPackageSnapshotPersistenceRejectsUnboundedRow(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_r0402_snapshot.db"))
	store := coresystem.NewSettingsStore(db)
	persistence := newRSIPackageSnapshotPersistence(store)
	huge := make([]byte, rsiPackageSnapshotMaxBytes+1)
	for i := range huge {
		huge[i] = 'x'
	}
	set := acquisition.PackageSnapshotSet{
		Version: acquisition.PackageSnapshotSetVersion,
		Snapshots: map[string]acquisition.PackageSnapshot{
			"pkg/huge": {Key: "pkg/huge", Files: map[string][]byte{"blob": huge}},
		},
	}
	if err := persistence.Save(context.Background(), set); err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Fatalf("oversized snapshot row must fail explicitly: %v", err)
	}
}
