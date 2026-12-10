package main

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

func r0405EnableStrategyEvaluation(orch *rsiOrchestrator) {
	orch.SetResearchGateway(testResearchGateway{})
	if orch.productionEvaluator != nil {
		orch.productionEvaluator.strategyBenchmarks = []StrategyBenchmarkCase{
			{CaseID: "test-semantic", Items: []interaction.StrategyScoreItem{{ID: "relevant", VectorScore: .96, KeywordScore: .55, RecencyScore: .7}, {ID: "noise", VectorScore: .15, KeywordScore: .85, RecencyScore: .4}}, RelevantIDs: []string{"relevant"}},
			{CaseID: "test-balanced", Items: []interaction.StrategyScoreItem{{ID: "relevant", VectorScore: .88, KeywordScore: .72, RecencyScore: .8}, {ID: "noise", VectorScore: .1, KeywordScore: .95, RecencyScore: .2}}, RelevantIDs: []string{"relevant"}},
		}
	}
}

func r0405PromoteStrategy(t *testing.T, router *gin.Engine, orch *rsiOrchestrator, objective, revision string) {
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
	approved, err := orch.ResolveApproval(context.Background(), approvalID, "space-prod", "device-owner-1", "user", "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := orch.executeApprovedPromotion(context.Background(), approved); err != nil {
		t.Fatalf("execute strategy promotion %s: %v", revision, err)
	}
}

// TestRSIRestartRestoresStrategyChampionAndRollbackPointer 验证通用策略的
// active 版本与回退指针在进程重启后由权威 StrategyCandidateLoader 恢复，普通
// 聊天使用的 champion/candidate 与重启前一致。
func TestRSIRestartRestoresStrategyChampionAndRollbackPointer(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0405_strategy.db")
	router, orch, container := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
	r0405EnableStrategyEvaluation(orch)
	r0405PromoteStrategy(t, router, orch, "first strategy promotion", "r1")
	r0405PromoteStrategy(t, router, orch, "second strategy promotion", "r2")

	active, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "r2" {
		t.Fatalf("pre-restart active strategy = %+v ok=%t", active, ok)
	}
	champion, ok := orch.championTable.Lookup("core.strategy")
	if !ok || champion.Version != "r2" {
		t.Fatalf("pre-restart champion = %+v ok=%t", champion, ok)
	}

	restartedDB := openTestRSIDB(t, dbPath)
	container2 := r0402RestartRankingContainer(t, container.ApprovalBroker)
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, container2)
	if orch2.initializationError != nil {
		t.Fatalf("restart initialization: %v", orch2.initializationError)
	}
	restored, ok := orch2.StrategyLoader().Active("core.strategy")
	if !ok || restored.Version != "r2" {
		t.Fatalf("restart must restore active strategy r2, got %+v ok=%t", restored, ok)
	}
	restoredChampion, ok := orch2.championTable.Lookup("core.strategy")
	if !ok || restoredChampion.Version != "r2" {
		t.Fatalf("restart must restore champion r2, got %+v ok=%t", restoredChampion, ok)
	}
	if len(orch2.recoveryDrifts) != 0 {
		t.Fatalf("healthy restart must not report drift: %+v", orch2.recoveryDrifts)
	}

	rolled, err := orch2.RollbackChampion(context.Background(), RSIRollbackRequest{TargetID: "core.strategy", Reason: "restart rollback pointer"})
	if err != nil {
		t.Fatalf("rollback after restart must use restored history: %v", err)
	}
	if rolled.Restored.Version != "r1" {
		t.Fatalf("rollback must restore r1 from persisted history, got %+v", rolled.Restored)
	}
	afterRollback, ok := orch2.StrategyLoader().Active("core.strategy")
	if !ok || afterRollback.Version != "r1" {
		t.Fatalf("rollback must activate restored history r1, got %+v ok=%t", afterRollback, ok)
	}
}

// TestRSIRestartHalfAppliedStrategyConverges 构造「绑定已应用、candidate CAS
// 未完成」的半应用中断：重启对账必须能凭恢复后的 active 策略确认已生效并收敛为
// applied_unverified，而不是降级成 unknown。
func TestRSIRestartHalfAppliedStrategyConverges(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0405_half.db")
	router, orch, container := setupClosureRSIRouter(t, dbPath, r0402RankingTools...)
	r0405EnableStrategyEvaluation(orch)
	ctx := context.Background()
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "half applied promotion", SourceRevision: "h1",
		Payload: map[string]string{"vectorWeight": "0.70", "keywordWeight": "0.20", "recencyWeight": "0.10", "topK": "3"},
	})
	approvalID, _ := body["approvalId"].(string)
	if code != http.StatusOK || approvalID == "" {
		t.Fatalf("pending promotion missing: code=%d body=%v", code, body)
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
		t.Fatalf("half-applied promotion must converge, state=%q err=%q", stored.PromotionState, stored.PromotionError)
	}
	active, ok := orch2.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "h1" {
		t.Fatalf("half-applied strategy must stay active h1, got %+v ok=%t", active, ok)
	}
}

// TestRSIRestartUnavailablePluginDoesNotResurrectHealth 构造「持久化插件绑定
// 的宿主实例在重启后不存在」的场景：恢复必须判为待核实并从活跃镜像移除，绝不
// 凭历史注册记录把 provider 重新标记为健康，也不静默重建候选。
func TestRSIRestartUnavailablePluginDoesNotResurrectHealth(t *testing.T) {
	ctx := context.Background()
	container, _, _ := newRSIPluginCandidateTestKernel(t)
	dbPath := filepath.Join(t.TempDir(), "rsi_r0405_plugin.db")
	db := openTestRSIDB(t, dbPath)
	seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)

	cand := interaction.EvolutionCandidate{
		ID: "cand-r0405-plugin", GoalID: "goal-r0405", TargetKind: interaction.EvolutionTargetKindPlugin,
		TargetID: "text.wordcount", TargetRevision: "1.0.0", ArtifactDigest: "sha256:artifact",
		ContractVersion: "plugin-v1", EntryPoint: "index.js", SnapshotHash: "sha256:snapshot",
		State: interaction.EvolutionEvaluated, Revision: 1,
	}
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-r0405-plugin", ExtensionID: "com.example/rsi-plugin-test",
		Capability: capability.ParseCapabilityID("text.wordcount"), Manifest: []byte(rsiPluginCandidateTestManifest),
		EntryRef: "index.js", EntryCode: []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start plugin candidate: %v", err)
	}
	orch.storePluginCandidate(cand.ID, handle)
	var rec RSICycleRecord
	orch.mu.Lock()
	if err := orch.applyPromotedBindingLocked(ctx, cand, cand.TargetID, &rec); err != nil {
		orch.mu.Unlock()
		t.Fatalf("apply promoted binding: %v", err)
	}
	orch.mu.Unlock()
	if _, ok := orch.pluginActiveBindings[cand.TargetID]; !ok {
		t.Fatal("promoted plugin binding missing before restart")
	}
	orch.mu.Lock()
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("persist pre-restart state: %v", err)
	}
	orch.mu.Unlock()

	restartedDB := openTestRSIDB(t, dbPath)
	freshContainer := &extensionkernel.Container{
		ToolRegistry:        container.ToolRegistry,
		ToolFacade:          container.ToolFacade,
		CapabilityProviders: capability.NewProviderRegistry(),
		DevModeRegistry:     container.DevModeRegistry,
		CandidateNS:         container.CandidateNS,
		CandidateMgr:        container.CandidateMgr,
	}
	// 模拟宿主进程消失：新容器使用没有任何实例的 supervisor 与干净 provider 注册表。
	freshContainer.RuntimeSupervisor = runtime_supervisor.NewDefaultSupervisor()
	freshContainer.PromotedProviderRegistrar = capability.NewPromotedProviderRegistrar(nil, freshContainer.CapabilityProviders)
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, freshContainer)
	if orch2.initializationError != nil {
		t.Fatalf("unavailable plugin must not fail startup: %v", orch2.initializationError)
	}
	if _, stillActive := orch2.pluginActiveBindings[cand.TargetID]; stillActive {
		t.Fatal("unavailable plugin binding must not remain in active mirror")
	}
	found := false
	for _, drift := range orch2.recoveryDrifts {
		if drift.TargetID == cand.TargetID && drift.Outcome == RSIRecoveryOutcomeUnverified {
			found = true
			if !strings.Contains(drift.Reason, "host runtime unavailable") {
				t.Fatalf("drift reason must preserve original failure: %+v", drift)
			}
		}
	}
	if !found {
		t.Fatalf("unavailable plugin drift must be observable: %+v", orch2.recoveryDrifts)
	}
	instances := freshContainer.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(cand.TargetID))
	if len(instances) != 0 {
		t.Fatalf("stale health record resurrected provider instance: %+v", instances)
	}
}

// r0405CraftStrategyState 在指定库上构造「active 版本 + champion 版本 +
// 回退历史」的持久化状态，用于模拟不同设备/空间各自演进的策略版本。
func r0405CraftStrategyState(t *testing.T, dbPath, activeVersion, championVersion string) {
	t.Helper()
	db := openTestRSIDB(t, dbPath)
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	orch.mu.Lock()
	previous := promotioncore.Champion{ID: "core.strategy", Version: "v0", Digest: "sha256:v0", Generation: "gen-0"}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), previous); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	current := promotioncore.Champion{ID: "core.strategy", Version: championVersion, Digest: "sha256:" + championVersion, Generation: "gen-1"}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), current); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	orch.championHistory["core.strategy"] = []promotioncore.Champion{previous}
	if err := orch.strategyLoader.Activate(interaction.StrategyCandidateConfig{
		Target: "core.strategy", Version: activeVersion, VectorWeight: 0.8, KeywordWeight: 0.1, RecencyWeight: 0.1, TopK: 2,
	}); err != nil {
		orch.mu.Unlock()
		t.Fatal(err)
	}
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("persist crafted state: %v", err)
	}
	orch.mu.Unlock()
}

// TestRSIRestartChampionAlignsToActualStrategyBinding 构造 champion 声称的
// 版本与真实 active 策略漂移：对账必须以实际绑定为准对齐 champion，并留下
// aligned 漂移证据。
func TestRSIRestartChampionAlignsToActualStrategyBinding(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0405_drift.db")
	r0405CraftStrategyState(t, dbPath, "v1", "v2")

	restartedDB := openTestRSIDB(t, dbPath)
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orch := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if orch.initializationError != nil {
		t.Fatalf("restart initialization: %v", orch.initializationError)
	}
	champion, ok := orch.championTable.Lookup("core.strategy")
	if !ok || champion.Version != "v1" {
		t.Fatalf("champion must align to actual active v1, got %+v ok=%t", champion, ok)
	}
	aligned := false
	for _, drift := range orch.recoveryDrifts {
		if drift.TargetID == "core.strategy" && drift.Outcome == RSIRecoveryOutcomeAligned &&
			drift.ChampionVersion == "v2" && drift.ActualVersion == "v1" {
			aligned = true
		}
	}
	if !aligned {
		t.Fatalf("champion/actual drift must be observable: %+v", orch.recoveryDrifts)
	}
}

// TestRSIRecoveryDriftIsDeviceLocalAndDoesNotPollute 两个设备/空间共享同一
// target 但各自库中版本不同：各自重启对账只修正自己的 champion，漂移证据互不
// 覆盖，不会对彼此做全量重建。
func TestRSIRecoveryDriftIsDeviceLocalAndDoesNotPollute(t *testing.T) {
	deviceA := filepath.Join(t.TempDir(), "device_a.db")
	deviceB := filepath.Join(t.TempDir(), "device_b.db")
	r0405CraftStrategyState(t, deviceA, "v2", "v2")
	r0405CraftStrategyState(t, deviceB, "v1", "v2")

	open := func(dbPath string) *rsiOrchestrator {
		db := openTestRSIDB(t, dbPath)
		container := &extensionkernel.Container{
			ToolRegistry:        capability.NewToolRegistry(),
			CapabilityProviders: capability.NewProviderRegistry(),
		}
		orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
		if orch.initializationError != nil {
			t.Fatalf("restart %s: %v", dbPath, orch.initializationError)
		}
		return orch
	}
	a := open(deviceA)
	b := open(deviceB)

	if len(a.recoveryDrifts) != 0 {
		t.Fatalf("healthy device A must not report drift: %+v", a.recoveryDrifts)
	}
	if len(b.recoveryDrifts) != 1 || b.recoveryDrifts[0].Outcome != RSIRecoveryOutcomeAligned {
		t.Fatalf("device B must report its own aligned drift: %+v", b.recoveryDrifts)
	}
	championA, _ := a.championTable.Lookup("core.strategy")
	championB, _ := b.championTable.Lookup("core.strategy")
	if championA.Version != "v2" || championB.Version != "v1" {
		t.Fatalf("per-device champions diverged: A=%+v B=%+v", championA, championB)
	}
	activeB, ok := b.StrategyLoader().Active("core.strategy")
	if !ok || activeB.Version != "v1" {
		t.Fatalf("device B active must stay v1, got %+v ok=%t", activeB, ok)
	}
}

// TestRSIPluginCandidateSameExtensionUpgradeReclaimsWorkspace 覆盖 R03-07②：
// 同一扩展名再次启动 RSI 候选（升版）时，必须回收上一次遗留的 rsi-evo-/rsi-acq-
// 工作区注册，而不是直接报 extension already has a workspace。
func TestRSIPluginCandidateSameExtensionUpgradeReclaimsWorkspace(t *testing.T) {
	ctx := context.Background()
	container, _, _ := newRSIPluginCandidateTestKernel(t)
	spec := rsiPluginCandidateSpec{
		ExtensionID: "com.example/rsi-plugin-test",
		Capability:  capability.ParseCapabilityID("text.wordcount"),
		Manifest:    []byte(rsiPluginCandidateTestManifest),
		EntryRef:    "index.js",
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	}
	first, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "rsi-evo-c1", ExtensionID: spec.ExtensionID, Capability: spec.Capability,
		Manifest: spec.Manifest, EntryRef: spec.EntryRef, EntryCode: spec.EntryCode,
	})
	if err != nil {
		t.Fatalf("first candidate: %v", err)
	}
	t.Cleanup(func() { _ = first.Discard(context.Background()) })
	if _, err := container.DevModeRegistry.Get("rsi-evo-c1"); err != nil {
		t.Fatalf("first workspace must be registered: %v", err)
	}

	second, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "rsi-evo-c2", ExtensionID: spec.ExtensionID, Capability: spec.Capability,
		Manifest: spec.Manifest, EntryRef: spec.EntryRef, EntryCode: spec.EntryCode,
	})
	if err != nil {
		t.Fatalf("same-extension upgrade must reclaim stale workspace: %v", err)
	}
	t.Cleanup(func() { _ = second.Discard(context.Background()) })
	if _, err := container.DevModeRegistry.Get("rsi-evo-c1"); err == nil {
		t.Fatal("stale rsi-evo workspace must be reclaimed before upgrade")
	}
	if _, err := container.DevModeRegistry.Get("rsi-evo-c2"); err != nil {
		t.Fatalf("new workspace must be registered: %v", err)
	}
}

// r0405StaleHealthSupervisor 模拟「持久化健康记录仍是 healthy、真实探测已失效」
// 的宿主：GetInstance 只返回历史记录，Probe 才反映当前真相。
type r0405StaleHealthSupervisor struct {
	runtime_supervisor.Supervisor
	instanceID     string
	recordedHealth runtime_supervisor.HealthStatus
	probedHealth   runtime_supervisor.HealthStatus
}

func (s *r0405StaleHealthSupervisor) GetInstance(_ context.Context, instanceID string) (runtime_supervisor.InstanceSnapshot, error) {
	if instanceID != s.instanceID {
		return runtime_supervisor.InstanceSnapshot{}, runtime_supervisor.ErrInstanceNotFound
	}
	return runtime_supervisor.InstanceSnapshot{
		InstanceID: instanceID,
		Identity: runtime_supervisor.RuntimeIdentity{
			InstanceID:          instanceID,
			RuntimeDefinitionID: "com.example/rsi-plugin-test/main/plugin",
		},
		Actual: runtime_supervisor.ActualReady,
		Health: s.recordedHealth,
	}, nil
}

func (s *r0405StaleHealthSupervisor) Probe(_ context.Context, defID runtime_supervisor.DefinitionID) runtime_supervisor.ProbeResult {
	stable := s.probedHealth == runtime_supervisor.HealthHealthy || s.probedHealth == runtime_supervisor.HealthDegraded
	return runtime_supervisor.ProbeResult{
		DefinitionID: defID,
		Probed:       1,
		Healthy:      stable,
		Ready:        stable,
		Instances: []runtime_supervisor.ProbeInstance{{
			InstanceID: s.instanceID,
			Health:     s.probedHealth,
			Stable:     stable,
		}},
	}
}

// r0405SeedPluginRecoveryState 在指定库上写入「已绑定插件冠军 + 活跃绑定 +
// 真实宿主实例」的持久化前置状态，用于验证重启对账而不依赖易受并发构建影响
// 的实时晋升事务。
func r0405SeedPluginRecoveryState(t *testing.T, dbPath, workspaceID string) (interaction.EvolutionCandidate, *rsiPluginCandidateHandle) {
	t.Helper()
	ctx := context.Background()
	container, _, _ := newRSIPluginCandidateTestKernel(t)
	seedPluginCandidateInstallation(t, container, "com.example.rsi-plugin-test")
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: dev_mode.WorkspaceID(workspaceID), ExtensionID: "com.example.rsi-plugin-test",
		Capability: capability.ParseCapabilityID("text.wordcount"), Manifest: []byte(rsiPluginCandidateTestManifest),
		EntryRef: "index.js", EntryCode: []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start plugin candidate: %v", err)
	}
	t.Cleanup(func() { _ = handle.Discard(context.Background()) })

	cand := interaction.EvolutionCandidate{
		ID: "cand-r0405-plugin", GoalID: "goal-r0405", TargetKind: interaction.EvolutionTargetKindPlugin,
		TargetID: "text.wordcount", TargetRevision: "1.0.0", ArtifactDigest: "sha256:artifact",
		ContractVersion: "plugin-v1", EntryPoint: "index.js", SnapshotHash: "sha256:snapshot",
		State: interaction.EvolutionEvaluated, Revision: 1,
	}
	db := openTestRSIDB(t, dbPath)
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	orch.mu.Lock()
	defer orch.mu.Unlock()
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: cand.TargetID, Version: cand.TargetRevision, Digest: cand.SnapshotHash, Generation: "gen-1",
	}); err != nil {
		t.Fatalf("seed plugin champion: %v", err)
	}
	orch.pluginActiveBindings[cand.TargetID] = RSIPluginBindingState{
		HasPrevious:        false,
		CandidateID:        cand.ID,
		TargetID:           cand.TargetID,
		ArtifactDigest:     cand.ArtifactDigest,
		ContractVersion:    cand.ContractVersion,
		EntryPoint:         cand.EntryPoint,
		SnapshotHash:       cand.SnapshotHash,
		RuntimeCandidateID: handle.CandidateID(),
		RuntimeInstanceID:  handle.RuntimeInstanceID(),
	}
	if err := orch.persistStateLocked(); err != nil {
		t.Fatalf("persist seeded plugin state: %v", err)
	}
	return cand, handle
}

// TestRSIRestartStaleHealthRecordDoesNotResurrect 构造「持久化记录仍 healthy、
// 真实探测 unhealthy」的场景：对账必须凭本次探测判为待核实并撤销注册/活跃镜像，
// 绝不凭历史健康记录维持可用假象。
func TestRSIRestartStaleHealthRecordDoesNotResurrect(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0405_stale_health.db")
	cand, handle := r0405SeedPluginRecoveryState(t, dbPath, "ws-r0405-stale")

	restartedDB := openTestRSIDB(t, dbPath)
	freshRegistry := capability.NewProviderRegistry()
	freshContainer := &extensionkernel.Container{
		CapabilityProviders:       freshRegistry,
		PromotedProviderRegistrar: capability.NewPromotedProviderRegistrar(nil, freshRegistry),
		RuntimeSupervisor: &r0405StaleHealthSupervisor{
			instanceID:     handle.RuntimeInstanceID(),
			recordedHealth: runtime_supervisor.HealthHealthy,
			probedHealth:   runtime_supervisor.HealthUnhealthy,
		},
	}
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, freshContainer)
	if orch2.initializationError != nil {
		t.Fatalf("stale health record must not fail startup: %v", orch2.initializationError)
	}
	if _, stillActive := orch2.pluginActiveBindings[cand.TargetID]; stillActive {
		t.Fatal("provider with failed probe must not remain in active mirror")
	}
	found := false
	for _, drift := range orch2.recoveryDrifts {
		if drift.TargetID == cand.TargetID && drift.Outcome == RSIRecoveryOutcomeUnverified &&
			strings.Contains(drift.Reason, "host runtime probe") {
			found = true
		}
	}
	if !found {
		t.Fatalf("probe-based rejection must be observable: %+v", orch2.recoveryDrifts)
	}
	if instances := freshRegistry.ListInstancesByCapability(capability.ParseCapabilityID(cand.TargetID)); len(instances) != 0 {
		t.Fatalf("stale health record resurrected provider instance: %+v", instances)
	}
}

// TestRSIRestartPluginScopeRevocationRecordsDrift 恢复后重查 scope/授权：存在
// 显式绑定但被拒时，记录漂移原因并撤销注册，不把「未授权」当作可用。
func TestRSIRestartPluginScopeRevocationRecordsDrift(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rsi_r0405_scope.db")
	cand, _ := r0405SeedPluginRecoveryState(t, dbPath, "ws-r0405-scope")

	store := scope.NewMemoryScopeStore()
	binding, err := scope.NewBinding(scope.SubjectTool, cand.TargetID, scope.NewCharacterScope("character-revoked"), scope.SourceUser)
	if err != nil {
		t.Fatal(err)
	}
	binding.Revoke()
	if err := store.SaveBinding(ctx, *binding); err != nil {
		t.Fatal(err)
	}
	scopeManager := scope.NewScopeManager(store, scope.NewScopeEvaluator(store, nil))

	restartedDB := openTestRSIDB(t, dbPath)
	freshRegistry := capability.NewProviderRegistry()
	freshContainer := &extensionkernel.Container{
		CapabilityProviders:       freshRegistry,
		PromotedProviderRegistrar: capability.NewPromotedProviderRegistrar(nil, freshRegistry),
		ScopeManager:              scopeManager,
	}
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, freshContainer)
	if orch2.initializationError != nil {
		t.Fatalf("scope revocation must not fail startup: %v", orch2.initializationError)
	}
	found := false
	for _, drift := range orch2.recoveryDrifts {
		if drift.TargetID == cand.TargetID && drift.Outcome == RSIRecoveryOutcomeUnverified &&
			strings.Contains(drift.Reason, "scope/authorization re-check denied") &&
			strings.Contains(drift.Reason, scope.ReasonBindingRevoked) {
			found = true
		}
	}
	if !found {
		t.Fatalf("scope revocation drift must preserve reason: %+v", orch2.recoveryDrifts)
	}
	if _, stillActive := orch2.pluginActiveBindings[cand.TargetID]; stillActive {
		t.Fatal("revoked provider must not remain in active mirror")
	}
}

// TestRSIRestartRepeatedIsIdempotent 同一库连续重启两次：首次产生的对齐漂移
// 持久化后，第二次不得重复累计，champion/active 保持稳定。
func TestRSIRestartRepeatedIsIdempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_r0405_idem.db")
	r0405CraftStrategyState(t, dbPath, "v1", "v2")

	open := func() *rsiOrchestrator {
		db := openTestRSIDB(t, dbPath)
		container := &extensionkernel.Container{
			ToolRegistry:        capability.NewToolRegistry(),
			CapabilityProviders: capability.NewProviderRegistry(),
		}
		orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
		if orch.initializationError != nil {
			t.Fatalf("restart: %v", orch.initializationError)
		}
		return orch
	}

	first := open()
	if len(first.recoveryDrifts) != 1 || first.recoveryDrifts[0].Outcome != RSIRecoveryOutcomeAligned {
		t.Fatalf("first restart drifts = %+v", first.recoveryDrifts)
	}
	second := open()
	if len(second.recoveryDrifts) != 1 {
		t.Fatalf("repeated restart must not duplicate drift, got %+v", second.recoveryDrifts)
	}
	champion, ok := second.championTable.Lookup("core.strategy")
	if !ok || champion.Version != "v1" {
		t.Fatalf("champion must stay aligned v1, got %+v ok=%t", champion, ok)
	}
	active, ok := second.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "v1" {
		t.Fatalf("active must stay v1, got %+v ok=%t", active, ok)
	}
}

// TestRSIRestartCrossSpaceStrategyDriftVisible 两个空间各自演进策略版本：各自
// 重启对账互不覆盖，且漂移能通过 Status 观测。
func TestRSIRestartCrossSpaceStrategyDriftVisible(t *testing.T) {
	spaceA := filepath.Join(t.TempDir(), "space-a.db")
	spaceB := filepath.Join(t.TempDir(), "space-b.db")
	r0405CraftStrategyState(t, spaceA, "v2", "v2")
	r0405CraftStrategyState(t, spaceB, "v1", "v2")

	open := func(dbPath string) *rsiOrchestrator {
		db := openTestRSIDB(t, dbPath)
		container := &extensionkernel.Container{
			ToolRegistry:        capability.NewToolRegistry(),
			CapabilityProviders: capability.NewProviderRegistry(),
		}
		orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
		if orch.initializationError != nil {
			t.Fatalf("restart %s: %v", dbPath, orch.initializationError)
		}
		return orch
	}
	a := open(spaceA)
	b := open(spaceB)

	statusA, err := a.Status(context.Background(), "space-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(statusA.RecoveryDrifts) != 0 {
		t.Fatalf("space A must not report drift: %+v", statusA.RecoveryDrifts)
	}
	statusB, err := b.Status(context.Background(), "space-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(statusB.RecoveryDrifts) != 1 || statusB.RecoveryDrifts[0].Outcome != RSIRecoveryOutcomeAligned ||
		statusB.RecoveryDrifts[0].ChampionVersion != "v2" || statusB.RecoveryDrifts[0].ActualVersion != "v1" {
		t.Fatalf("space B drift must be visible via status: %+v", statusB.RecoveryDrifts)
	}
	championB, _ := b.championTable.Lookup("core.strategy")
	if championB.Version != "v1" {
		t.Fatalf("space B champion must align to its own active v1, got %+v", championB)
	}
}
