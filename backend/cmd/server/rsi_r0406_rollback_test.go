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
	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
)

// r0406PromoteStrategyViaCycle 与 r0405PromoteStrategy 相同路径，但允许调用方
// 在审批后自行决定何时落地，用于构造「 pending 已冻结、用户先撤销」的冲突。
func r0406StartPendingStrategy(t *testing.T, router *gin.Engine, orch *rsiOrchestrator, objective, revision string) (string, string) {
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

// TestRSIUserRollbackSupersedesPendingAutoPromotion 验证用户显式撤销优先于
// 早已冻结的自动进化候选：撤销后 finalize 必须以版本冲突拒绝，且真实业务
// 消费路径（StrategyLoader active）保持用户选择的版本。
func TestRSIUserRollbackSupersedesPendingAutoPromotion(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0406_override.db")
	router, orch, _ := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
	r0405EnableStrategyEvaluation(orch)
	ctx := context.Background()
	r0405PromoteStrategy(t, router, orch, "first strategy promotion", "ov-r1")
	r0405PromoteStrategy(t, router, orch, "second strategy promotion", "ov-r2")

	approvalID, _ := r0406StartPendingStrategy(t, router, orch, "pending strategy promotion", "ov-r3")

	rolled, err := orch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: "core.strategy", Reason: "撤销刚才的进化"})
	if err != nil {
		t.Fatalf("user rollback: %v", err)
	}
	if rolled.Restored.Version != "ov-r1" {
		t.Fatalf("rollback restored=%+v want ov-r1", rolled.Restored)
	}
	active, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "ov-r1" {
		t.Fatalf("next business call must use ov-r1, got %+v ok=%t", active, ok)
	}

	approved, err := orch.ResolveApproval(ctx, approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := orch.executeApprovedPromotion(ctx, approved); err == nil || !errors.Is(err, interaction.ErrEvolutionVersion) {
		t.Fatalf("stale pending promotion must be rejected by override fence, got err=%v", err)
	} else if !strings.Contains(err.Error(), "显式回退") {
		t.Fatalf("rejection must name explicit override, got %q", err.Error())
	}

	active, ok = orch.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "ov-r1" {
		t.Fatalf("override winner must survive stale finalize: %+v ok=%t", active, ok)
	}
	orch.mu.Lock()
	champ, found := orch.championTable.Lookup("core.strategy")
	generation := orch.userOverrideGeneration["core.strategy"]
	orch.mu.Unlock()
	if !found || champ.Version != "ov-r1" {
		t.Fatalf("champion must stay ov-r1, got %+v found=%t", champ, found)
	}
	if generation == 0 {
		t.Fatal("explicit rollback must bump user override generation")
	}
}

// TestRSIRollbackExpectedRevisionCASRejectsStaleUndo 是 champion 版 undo ABA：
// 请求里携带的 expectedRevision 已过期时，撤销必须整体拒绝，不能部分生效。
func TestRSIRollbackExpectedRevisionCASRejectsStaleUndo(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0406_aba.db")
	router, orch, _ := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
	r0405EnableStrategyEvaluation(orch)
	ctx := context.Background()
	r0405PromoteStrategy(t, router, orch, "aba first", "aba-r1")
	r0405PromoteStrategy(t, router, orch, "aba second", "aba-r2")

	orch.mu.Lock()
	staleRev := orch.championTable.CurrentRevision()
	orch.mu.Unlock()

	if _, err := orch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: "core.strategy", Reason: "intervening explicit change"}); err != nil {
		t.Fatalf("intervening rollback: %v", err)
	}
	active, _ := orch.StrategyLoader().Active("core.strategy")
	if active.Version != "aba-r1" {
		t.Fatalf("intervening rollback must land aba-r1, got %+v", active)
	}

	_, err := orch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: "core.strategy", Reason: "stale undo", ExpectedRevision: &staleRev})
	if err == nil || !errors.Is(err, interaction.ErrEvolutionVersion) {
		t.Fatalf("stale undo must be rejected by revision CAS, got err=%v", err)
	}
	active, _ = orch.StrategyLoader().Active("core.strategy")
	if active.Version != "aba-r1" {
		t.Fatalf("rejected undo must not touch binding, got %+v", active)
	}
	orch.mu.Lock()
	champ, _ := orch.championTable.Lookup("core.strategy")
	orch.mu.Unlock()
	if champ.Version != "aba-r1" {
		t.Fatalf("rejected undo must not touch champion, got %+v", champ)
	}
}

// TestRSIRollbackRefusesToOverwriteExplicitBindingChange 验证撤销本身不得
// 覆盖撤销之后的用户显式修改：绑定身份与 champion 不一致时整体拒绝。
func TestRSIRollbackRefusesToOverwriteExplicitBindingChange(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0406_drift.db")
	router, orch, _ := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
	r0405EnableStrategyEvaluation(orch)
	ctx := context.Background()
	r0405PromoteStrategy(t, router, orch, "drift base", "drift-r1")

	manual := interaction.StrategyCandidateConfig{
		Target: "core.strategy", Version: "manual-core", ContractVersion: "strategy-v1",
		VectorWeight: 0.6, KeywordWeight: 0.3, RecencyWeight: 0.1, TopK: 5,
	}
	if err := orch.StrategyLoader().Activate(manual); err != nil {
		t.Fatalf("explicit manual binding: %v", err)
	}

	_, err := orch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: "core.strategy", Reason: "撤销刚才的进化"})
	if err == nil || !errors.Is(err, interaction.ErrEvolutionVersion) {
		t.Fatalf("rollback over explicit binding change must be refused, got err=%v", err)
	}
	active, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "manual-core" {
		t.Fatalf("explicit binding must survive refused rollback, got %+v ok=%t", active, ok)
	}
	orch.mu.Lock()
	champ, _ := orch.championTable.Lookup("core.strategy")
	orch.mu.Unlock()
	if champ.Version != "drift-r1" {
		t.Fatalf("refused rollback must leave champion untouched, got %+v", champ)
	}
}

// r0406SeedPluginPromotion 复用真实插件候选宿主事务完成一次绑定，返回宿主实例号。
func r0406SeedPluginPromotion(t *testing.T, orch *rsiOrchestrator, container *extensionkernel.Container, targetCap string) string {
	t.Helper()
	ctx := context.Background()
	sum := sha256.Sum256([]byte("r0406-plugin-cand"))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	cand := interaction.EvolutionCandidate{
		ID: "cand-r0406-plugin", GoalID: "goal-r0406-plugin",
		TargetKind: interaction.EvolutionTargetKindPlugin, TargetID: targetCap,
		TargetRevision: "1.0.0", ArtifactDigest: digest, ContractVersion: "plugin-v1",
		EntryPoint: "index.js", SnapshotHash: digest,
		State: interaction.EvolutionPromoted, Revision: 1,
	}
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-r0406-binding", ExtensionID: "com.example/rsi-plugin-test",
		Capability: capability.ParseCapabilityID(targetCap),
		Manifest:   []byte(rsiPluginCandidateTestManifest),
		EntryRef:   cand.EntryPoint,
		EntryCode:  []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start plugin candidate: %v", err)
	}
	orch.storePluginCandidate(cand.ID, handle)

	orch.mu.Lock()
	defer orch.mu.Unlock()
	base := promotioncore.Champion{ID: targetCap, Version: "0.0.0", Digest: "sha256:base", Generation: "gen-0"}
	if err := orch.championTable.CommitChampion(orch.championTable.CurrentRevision(), base); err != nil {
		t.Fatal(err)
	}
	orch.championHistory[targetCap] = []promotioncore.Champion{base}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: targetCap, Version: "1.0.0", Digest: digest, Generation: "gen-1",
	}); err != nil {
		t.Fatal(err)
	}
	prev := RSIPluginBindingState{HasPrevious: false, TargetID: targetCap}
	orch.pluginActiveBindings[targetCap] = prev
	orch.pluginBindingHistory[targetCap] = []RSIPluginBindingState{prev}
	var rec RSICycleRecord
	if err := orch.applyPromotedBindingLocked(ctx, cand, targetCap, &rec); err != nil {
		t.Fatalf("apply promoted plugin binding: %v", err)
	}
	if err := orch.persistStateLocked(); err != nil {
		t.Fatal(err)
	}
	return handle.RuntimeInstanceID()
}

// TestRSIRealBindingRollbackForStrategyPluginSkill 对三类目标各做一次真实
// 运行回退，并核对下一业务入口读到恢复后的版本。
func TestRSIRealBindingRollbackForStrategyPluginSkill(t *testing.T) {
	t.Run("strategy", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "rsi_r0406_strategy.db")
		router, orch, _ := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
		r0405EnableStrategyEvaluation(orch)
		ctx := context.Background()
		r0405PromoteStrategy(t, router, orch, "real first", "real-r1")
		r0405PromoteStrategy(t, router, orch, "real second", "real-r2")

		res, err := orch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: "core.strategy", Reason: "恢复默认"})
		if err != nil {
			t.Fatalf("strategy rollback: %v", err)
		}
		if res.Restored.Version != "real-r1" {
			t.Fatalf("restored=%+v want real-r1", res.Restored)
		}
		active, ok := orch.StrategyLoader().Active("core.strategy")
		if !ok || active.Version != "real-r1" {
			t.Fatalf("strategy business caller must use real-r1, got %+v ok=%t", active, ok)
		}
	})

	t.Run("plugin", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "rsi_r0406_plugin.db")
		db := openTestRSIDB(t, dbPath)
		container, _, _ := newRSIPluginCandidateTestKernel(t)
		seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")
		orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
		if err := orch.WireProductionEvaluator(); err != nil {
			t.Fatalf("wire evaluator: %v", err)
		}
		targetCap := "notes.r0406"
		instanceID := r0406SeedPluginPromotion(t, orch, container, targetCap)

		defs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(targetCap))
		if len(defs) != 1 || defs[0].Runtime.RuntimeID != instanceID {
			t.Fatalf("pre-rollback providers=%+v want runtime %s", defs, instanceID)
		}
		if _, err := orch.RollbackChampion(context.Background(), RSIRollbackRequest{TargetID: targetCap, Reason: "撤销刚才的进化"}); err != nil {
			t.Fatalf("plugin rollback: %v", err)
		}
		if defs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(targetCap)); len(defs) != 0 {
			t.Fatalf("business routing must no longer see promoted provider, got %+v", defs)
		}
		orch.mu.Lock()
		_, stillBound := orch.pluginActiveBindings[targetCap]
		orch.mu.Unlock()
		if stillBound {
			t.Fatal("plugin binding must be cleared after rollback")
		}
	})

	t.Run("skill", func(t *testing.T) {
		ctx := context.Background()
		db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_r0406_skill.db"))
		root := t.TempDir()
		extensionRoot := filepath.Join(root, "extensions")
		container, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(root, "kernel.db")).WithExtensionRoot(extensionRoot).Build(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer container.Close()
		runtimeInstance, err := extensionkernel.NewRuntime(extensionRoot)
		if err != nil {
			t.Fatal(err)
		}
		runtimeInstance.SetContainer(container)
		ws, cand := writePromotedSkillWorkspace(t, "2.0.0", "r0406 promoted instructions")
		evoStore := interaction.NewEvolutionStore()
		if err := evoStore.Add(cand); err != nil {
			t.Fatal(err)
		}
		orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, ws, promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), container)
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
			t.Fatalf("apply promoted skill: %v", err)
		}
		if err := orch.persistStateLocked(); err != nil {
			orch.mu.Unlock()
			t.Fatal(err)
		}
		orch.mu.Unlock()

		if items := container.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: "space-promo"}); len(items) != 1 {
			t.Fatalf("pre-rollback skills=%+v", items)
		}
		if _, err := orch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: targetID, Reason: "恢复默认"}); err != nil {
			t.Fatalf("skill rollback: %v", err)
		}
		if items := container.AgentSkillRuntime.Available(ctx, extensionkernel.InvocationScope{SpaceID: "space-promo"}); len(items) != 0 {
			t.Fatalf("skill business directory must be empty after rollback, got %+v", items)
		}
	})
}

// TestRSIRollbackCompensatesFailedBindingRemoval 验证不可逆副作用只补偿不伪装：
// 绑定移除失败时 champion 必须回到回退前版本，错误链原样上报，绝不留下
// 「回退成功」假象。
func TestRSIRollbackCompensatesFailedBindingRemoval(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_r0406_compensate.db"))
	root := t.TempDir()
	extensionRoot := filepath.Join(root, "extensions")
	container, err := extensionkernel.NewContainerBuilder().WithDBPath(filepath.Join(root, "kernel.db")).WithExtensionRoot(extensionRoot).Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer container.Close()
	runtimeInstance, err := extensionkernel.NewRuntime(extensionRoot)
	if err != nil {
		t.Fatal(err)
	}
	runtimeInstance.SetContainer(container)
	ws, cand := writePromotedSkillWorkspace(t, "2.0.0", "compensate instructions")
	evoStore := interaction.NewEvolutionStore()
	if err := evoStore.Add(cand); err != nil {
		t.Fatal(err)
	}
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, ws, promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), container)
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
		t.Fatalf("apply promoted skill: %v", err)
	}
	port := container.AcquisitionSkillPort
	container.AcquisitionSkillPort = nil
	orch.mu.Unlock()

	_, err = orch.RollbackChampion(ctx, RSIRollbackRequest{TargetID: targetID, Reason: "撤销刚才的进化"})
	container.AcquisitionSkillPort = port
	if err == nil || !strings.Contains(err.Error(), "agent skill installer unavailable") {
		t.Fatalf("rollback must report original compensation failure, got %v", err)
	}
	orch.mu.Lock()
	champ, _ := orch.championTable.Lookup(targetID)
	_, stillBound := orch.skillActiveBindings[targetID]
	orch.mu.Unlock()
	if champ.Version != "2.0.0" {
		t.Fatalf("failed binding rollback must restore champion 2.0.0, got %+v", champ)
	}
	if !stillBound {
		t.Fatal("binding evidence must stay for later verification after compensation failure")
	}
}
