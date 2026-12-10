package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

func setupTestRSIEvalRouter(t *testing.T) (*gin.Engine, *rsiOrchestrator, *extensionkernel.Container) {
	t.Helper()
	t.Chdir(t.TempDir())
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_p04.db"))
	toolReg := capability.NewToolRegistry()
	provReg := capability.NewProviderRegistry()
	container := &extensionkernel.Container{
		ToolRegistry:        toolReg,
		CapabilityProviders: provReg,
	}
	container.ReleaseRegistry = testReleaseRegistry(t)
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	orch.WireRuntimeConsumers()
	orch.WireProductionEvaluator()
	orch.SetResearchGateway(testResearchGateway{})
	orch.productionEvaluator.strategyBenchmarks = []StrategyBenchmarkCase{
		{CaseID: "test-semantic", Items: []interaction.StrategyScoreItem{{ID: "relevant", VectorScore: .96, KeywordScore: .55, RecencyScore: .7}, {ID: "noise", VectorScore: .15, KeywordScore: .85, RecencyScore: .4}}, RelevantIDs: []string{"relevant"}},
		{CaseID: "test-balanced", Items: []interaction.StrategyScoreItem{{ID: "relevant", VectorScore: .88, KeywordScore: .72, RecencyScore: .8}, {ID: "noise", VectorScore: .1, KeywordScore: .95, RecencyScore: .2}}, RelevantIDs: []string{"relevant"}},
	}

	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-prod"),
		DeviceID:      runtimeidentity.DeviceID("device-owner-1"),
		SessionID:     "sess-owner-1",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("actorContext", actor)
		c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		c.Next()
	})
	registerRSIRoutes(router.Group("/api"), &AppServices{RSIRuntime: orch, KernelContainer: container})
	return router, orch, container
}

func TestRSIStrategyEvaluationRequiresTrustedEvidence(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	orch.productionEvaluator.strategyBenchmarks = nil
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "improve memory search", SourceRevision: "no-evidence",
		Payload: map[string]string{"vectorWeight": "0.80", "keywordWeight": "0.10", "recencyWeight": "0.10", "topK": "2"},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["error"]), "no strategy benchmarks configured") {
		t.Fatalf("expected unavailable evidence rather than default examples: %d %v", code, body)
	}
	result, ok := body["result"].(map[string]any)
	if !ok {
		t.Fatalf("cycle result missing: %v", body)
	}
	goalID, _ := result["goalId"].(string)
	candidateID, _ := result["candidateId"].(string)
	if goalID == "" || candidateID == "" {
		t.Fatalf("cycle identity missing: %v", result)
	}
	trials, total, err := orch.evolutionStore.ListTrialTraces(context.Background(), "space-prod", goalID, 10, 0)
	if err != nil || total != 1 || len(trials) != 1 || !strings.Contains(trials[0].Error, "no strategy benchmarks configured") || trials[0].CostMicroUSD != nil {
		t.Fatalf("failed trial missing original error or unknown cost: %+v total=%d error=%v", trials, total, err)
	}
	traces, total, err := orch.evolutionStore.ListSearchTraces(context.Background(), goalID, 10, 0)
	if err != nil || total != 1 || len(traces) != 1 || len(traces[0].Trace.Nodes) != 1 {
		t.Fatalf("search trace missing: %+v total=%d error=%v", traces, total, err)
	}
	node := traces[0].Trace.Nodes[0]
	if node.ID != candidateID || !node.CostUnknown || node.ObservedCostMicro != nil || node.OutcomeMetric != nil || !strings.Contains(node.FailureReason, "no strategy benchmarks configured") {
		t.Fatalf("search trace contains incorrect evidence: %+v", node)
	}
	restored, err := interaction.NewPersistentEvolutionStore(orch.db)
	if err != nil {
		t.Fatal(err)
	}
	if traces, total, err := restored.ListSearchTraces(context.Background(), goalID, 10, 0); err != nil || total != 1 || traces[0].Trace.Nodes[0].ID != candidateID {
		t.Fatalf("search trace did not survive restart: %+v total=%d error=%v", traces, total, err)
	}
	approvals, err := orch.ListApprovals(context.Background(), "space-prod")
	if err != nil || len(approvals) != 0 {
		t.Fatalf("unverified candidate must not create promotion approval: %+v %v", approvals, err)
	}
}

func TestRSIP04RejectsTargetOnlyApprovalForNewCandidate(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	approval, err := orch.createPendingApproval(ctx, "space-prod", "evolution.promote", "core.strategy", "", "target-only", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orch.ResolveApproval(ctx, approval.ID, "space-prod", "owner", "user", "session", true); err != nil {
		t.Fatal(err)
	}
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "check approval binding", SourceRevision: "target-only", ApprovalID: approval.ID,
		Payload: map[string]string{"vectorWeight": "0.80", "keywordWeight": "0.10", "recencyWeight": "0.10", "topK": "2"},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["error"]), "approval context mismatch") {
		t.Fatalf("target-only approval must be rejected: status=%d body=%v", code, body)
	}
	stored, err := orch.loadApprovalLocked(ctx, approval.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Consumed {
		t.Fatal("unrelated target-only approval was consumed")
	}
	if _, active := orch.StrategyLoader().Active("core.strategy"); active {
		t.Fatal("strategy was activated without candidate-bound approval")
	}
}

func TestRSIP04ApprovalPreservesCorruptCampaignCheckpoint(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "check reconciliation", SourceRevision: "checkpoint-test",
		Payload: map[string]string{"vectorWeight": "0.80", "keywordWeight": "0.10", "recencyWeight": "0.10", "topK": "2"},
	})
	approvalID, _ := body["approvalId"].(string)
	candidateID, _ := body["candidateId"].(string)
	if code != http.StatusOK || approvalID == "" || candidateID == "" {
		t.Fatalf("candidate approval missing: %d %v", code, body)
	}
	campaign := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "corrupt checkpoint")
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", campaign.ID).Updates(map[string]any{"status": string(CampaignStatusWaitingApproval), "last_candidate_id": candidateID, "checkpoint_json": "{"}).Error; err != nil {
		t.Fatal(err)
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/approvals/"+approvalID+"/decision", map[string]any{"approved": true})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["error"]), "unexpected end of JSON input") {
		t.Fatalf("checkpoint error must reach caller: status=%d body=%v", code, body)
	}
	cycle, ok := body["promotedCycle"].(map[string]any)
	if !ok || cycle["promoted"] != true || cycle["strategyBound"] != true {
		t.Fatalf("already applied promotion must remain visible: %v", body)
	}
	var stored RSICampaignRecord
	if err := orch.db.Where("id = ?", campaign.ID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.CheckpointJSON != "{" || stored.Status != string(CampaignStatusWaitingApproval) {
		t.Fatalf("corrupt campaign evidence was overwritten: %+v", stored)
	}
	storedApproval, err := orch.loadApprovalLocked(context.Background(), approvalID)
	if err != nil {
		t.Fatal(err)
	}
	if storedApproval.PromotionState != "unknown" || !strings.Contains(storedApproval.PromotionError, "unexpected end of JSON input") {
		t.Fatalf("unreconciled promotion must remain visible: %+v", storedApproval)
	}
}

func TestRSITracePersistenceFailurePreservesOriginalError(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	if err := orch.db.Migrator().DropTable(&interaction.EvolutionSearchTraceRecord{}); err != nil {
		t.Fatal(err)
	}
	candidate := interaction.EvolutionCandidate{ID: "candidate-record", GoalID: "goal-record"}
	rec := RSICycleRecord{CycleID: "cycle-record", GoalID: "goal-record", CandidateID: candidate.ID, Error: "original evaluator error"}
	err := orch.recordCycleTraceAndMemory(context.Background(), candidate, rec, nil, false)
	if err == nil || !strings.Contains(err.Error(), "rsi_evolution_search_traces") {
		t.Fatalf("database error was lost: %v", err)
	}
	var count int64
	if err := orch.db.Model(&interaction.EvolutionTrialRecord{}).Where("id = ? AND error = ?", rec.CycleID, rec.Error).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("completed trial record lost: count=%d error=%v", count, err)
	}
}

func TestRSIP04ProductionEvaluationTrustedApprovalAndRealBindingRollback(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)

	code, badBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "bad keyword heavy weights should fail benchmark",
		SourceRevision: "r0-bad",
		Payload: map[string]string{
			"vectorWeight":  "0.05",
			"keywordWeight": "0.90",
			"recencyWeight": "0.05",
			"topK":          "2",
		},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(badBody["error"]), "hard gate failed") {
		t.Fatalf("expected bad strategy weights to fail hard gate, got code=%d body=%v", code, badBody)
	}
	code, trialBody := doRSIJSON(t, router, http.MethodGet, "/api/rsi/trials", nil)
	if code != http.StatusOK || trialBody["total"] != float64(1) {
		t.Fatalf("expected failed cycle to remain visible in owning space: %d %v", code, trialBody)
	}

	code, forgedBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "reject candidate self approval",
		SourceRevision: "r1",
		ApproverType:   "candidate",
		Payload: map[string]string{
			"vectorWeight":  "0.80",
			"keywordWeight": "0.10",
			"recencyWeight": "0.10",
			"topK":          "2",
		},
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected candidate self-approve rejection 403, got %d %v", code, forgedBody)
	}

	for _, rev := range []struct {
		rev string
		vec string
	}{{"r1", "0.80"}, {"r2", "0.90"}} {
		code, waitBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
			TargetKind:     "strategy",
			TargetID:       "core.strategy",
			Objective:      "tune vector weight " + rev.rev,
			SourceRevision: rev.rev,
			Payload: map[string]string{
				"vectorWeight":  rev.vec,
				"keywordWeight": "0.05",
				"recencyWeight": "0.05",
				"topK":          "2",
			},
		})
		if code != http.StatusOK || waitBody["waitingApproval"] != true || waitBody["promoted"] == true {
			t.Fatalf("expected waitingApproval cycle for %s, got code=%d body=%v", rev.rev, code, waitBody)
		}
		approvalID, _ := waitBody["approvalId"].(string)
		if approvalID == "" {
			t.Fatalf("expected non-empty approvalId for %s", rev.rev)
		}

		code, decBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/approvals/"+approvalID+"/decision", map[string]any{"approved": true})
		if code != http.StatusOK {
			t.Fatalf("expected approval promote success for %s, got code=%d body=%v", rev.rev, code, decBody)
		}
		promoCycle, _ := decBody["promotedCycle"].(map[string]any)
		if promoCycle["promoted"] != true || promoCycle["strategyBound"] != true || promoCycle["strategyVersion"] != rev.rev {
			t.Fatalf("expected promoted and strategyBound=%s, got %v", rev.rev, promoCycle)
		}
	}

	activeCfg, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || activeCfg.Version != "r2" {
		t.Fatalf("expected active strategy loader bound to r2, got ok=%t cfg=%+v", ok, activeCfg)
	}

	obsResp, err := orch.RecordProductionSample(context.Background(), RSIObserveRequest{
		ProviderID: "core.strategy",
		Samples: []promotioncore.Observation{
			{Success: false, Errored: true, Crashed: true, LatencyMs: 900},
			{Success: false, Errored: true, Crashed: true, LatencyMs: 950},
		},
	})
	if err != nil {
		t.Fatalf("RecordProductionSample failed: %v", err)
	}
	if !obsResp.AutoRolledBack {
		t.Fatalf("expected crash regression to trigger auto rollback, got %+v", obsResp)
	}
	rolledCfg, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || rolledCfg.Version != "r1" {
		t.Fatalf("expected strategy loader auto-rolled back to r1, got ok=%t cfg=%+v", ok, rolledCfg)
	}
}

// TestRSIRollbackWithoutStrategyHistoryDeactivatesOrphanActive 覆盖 R04-02
// 遗留的「strategy 首次绑定后补偿 Rollback 无历史」场景：没有历史可回退时，
// 新增的 active 必须被显式停用，champion 正常回退，而不是让补偿失败留下孤儿
// active 并上报误导性的 "no prior strategy"。
func TestRSIRollbackWithoutStrategyHistoryDeactivatesOrphanActive(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	previous, ok := orch.championTable.Lookup("core.strategy")
	if !ok {
		t.Fatal("missing baseline")
	}
	current := promotioncore.Champion{ID: previous.ID, Version: "2.0.0", Digest: "current-digest", Generation: "current-generation"}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), current); err != nil {
		t.Fatal(err)
	}
	orch.championHistory[current.ID] = []promotioncore.Champion{previous}
	if err := orch.strategyLoader.Activate(interaction.StrategyCandidateConfig{Target: current.ID, Version: current.Version, VectorWeight: 1, TopK: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.RollbackChampion(context.Background(), RSIRollbackRequest{TargetID: current.ID}); err != nil {
		t.Fatalf("first-bind rollback must deactivate orphan active instead of failing: %v", err)
	}
	active, ok := orch.championTable.Lookup(current.ID)
	if !ok || active != previous || len(orch.championHistory[current.ID]) != 0 {
		t.Fatalf("rollback must restore previous champion and consume history: %+v %v", active, orch.championHistory[current.ID])
	}
	if _, stillActive := orch.StrategyLoader().Active(current.ID); stillActive {
		t.Fatal("orphan strategy active must be deactivated by rollback")
	}

	orphan := promotioncore.Champion{ID: previous.ID, Version: "3.0.0", Digest: "orphan-digest", Generation: "orphan-generation"}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), orphan); err != nil {
		t.Fatal(err)
	}
	orch.championHistory[orphan.ID] = []promotioncore.Champion{previous}
	if err := orch.strategyLoader.Activate(interaction.StrategyCandidateConfig{Target: orphan.ID, Version: orphan.Version, VectorWeight: 1, TopK: 1}); err != nil {
		t.Fatal(err)
	}
	result, err := orch.RecordProductionSample(context.Background(), RSIObserveRequest{ProviderID: orphan.ID, Samples: []promotioncore.Observation{{Errored: true, Crashed: true, LatencyMs: 900}, {Errored: true, Crashed: true, LatencyMs: 950}}})
	if err != nil || !result.AutoRolledBack {
		t.Fatalf("automatic rollback must converge first-bind strategy: %+v %v", result, err)
	}
	if _, stillActive := orch.StrategyLoader().Active(orphan.ID); stillActive {
		t.Fatal("automatic rollback left orphan strategy active")
	}
	restored, ok := orch.championTable.Lookup(orphan.ID)
	if !ok || restored != previous {
		t.Fatalf("automatic rollback must restore previous champion: %+v", restored)
	}
}

func TestRSIObservePreservesPersistenceFailure(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	if err := orch.db.Migrator().DropTable("app_settings"); err != nil {
		t.Fatal(err)
	}
	_, err := orch.RecordProductionSample(context.Background(), RSIObserveRequest{Samples: []promotioncore.Observation{{Success: true, LatencyMs: 1}}})
	if err == nil || !strings.Contains(err.Error(), "app_settings") {
		t.Fatalf("expected original persistence failure, got %v", err)
	}
}

func TestRSIPromotionApprovalSurvivesRestartAndDetectsTampering(t *testing.T) {
	router, orch, container := setupTestRSIEvalRouter(t)
	create := func(revision string) string {
		code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
			TargetKind: "strategy", TargetID: "core.strategy", Objective: "restart approval " + revision, SourceRevision: revision,
			Payload: map[string]string{"vectorWeight": "0.80", "keywordWeight": "0.10", "recencyWeight": "0.10", "topK": "2"},
		})
		id, _ := body["approvalId"].(string)
		if code != http.StatusOK || id == "" || body["waitingApproval"] != true {
			t.Fatalf("expected pending approval: %d %v", code, body)
		}
		return id
	}
	goodID := create("restart-good")
	badID := create("restart-tampered")
	restarted := newRSIOrchestrator(orch.db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	restarted.WireProductionEvaluator()
	ctx := context.Background()
	actor := &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("space-prod"), DeviceID: runtimeidentity.DeviceID("device-owner-1"), SessionID: "session", Permissions: auth.OwnerDevicePermissions()}
	restartRouter := gin.New()
	restartRouter.Use(func(c *gin.Context) {
		c.Set("actorContext", actor)
		c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		c.Next()
	})
	registerRSIRoutes(restartRouter.Group("/api"), &AppServices{RSIRuntime: restarted, KernelContainer: container})
	code, body := doRSIJSON(t, restartRouter, http.MethodPost, "/api/rsi/approvals/"+goodID+"/decision", map[string]any{"approved": true})
	cycle, _ := body["promotedCycle"].(map[string]any)
	if code != http.StatusOK || cycle["strategyBound"] != true || cycle["strategyVersion"] != "restart-good" {
		t.Fatalf("expected verified artifact to activate after restart: %d %v", code, body)
	}
	bad, err := restarted.ResolveApproval(ctx, badID, "space-prod", "device-owner-1", "user", "session", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := restarted.finalizeApprovedEvolution(ctx, bad); err == nil || !strings.Contains(err.Error(), "champion revision changed") {
		t.Fatalf("expected stale approval to fail before promotion, got %v", err)
	}
	var pending RSIPendingPromotion
	if err := json.Unmarshal([]byte(bad.PromotionJSON), &pending); err != nil {
		t.Fatal(err)
	}
	pending.ArtifactFiles[pending.Candidate.ArtifactRef] = []byte("tampered")
	raw, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	bad.PromotionJSON = string(raw)
	if _, _, err := restarted.finalizeApprovedEvolution(ctx, bad); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("expected original artifact integrity failure, got %v", err)
	}
	active, ok := restarted.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "restart-good" {
		t.Fatalf("tampered candidate changed active strategy: %+v %t", active, ok)
	}
}

func TestRSIPromotionDecisionRecoveryAndExecutionFencing(t *testing.T) {
	router, orch, container := setupTestRSIEvalRouter(t)
	create := func(revision string) string {
		code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
			TargetKind: "strategy", TargetID: "core.strategy", Objective: "recover promotion " + revision, SourceRevision: revision,
			Payload: map[string]string{"vectorWeight": "0.80", "keywordWeight": "0.10", "recencyWeight": "0.10", "topK": "2"},
		})
		id, _ := body["approvalId"].(string)
		if code != http.StatusOK || id == "" {
			t.Fatalf("expected pending approval: %d %v", code, body)
		}
		return id
	}
	readyID := create("recover-ready")
	interruptedID := create("recover-interrupted")
	corruptID := create("recover-corrupt")
	ctx := context.Background()
	actorType := string(auth.PrincipalLocalUI)
	ready, err := orch.ResolveApproval(ctx, readyID, "space-prod", "device-owner-1", actorType, "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	interrupted, err := orch.ResolveApproval(ctx, interruptedID, "space-prod", "device-owner-1", actorType, "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orch.setPromotionState(ctx, interrupted, "ready", "applying", ""); err != nil {
		t.Fatal(err)
	}
	restarted := newRSIOrchestrator(orch.db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	restarted.WireProductionEvaluator()
	resumed, err := restarted.ResolveApproval(ctx, ready.ID, ready.SpaceID, ready.ResolvedBy, ready.ResolvedByType, ready.SessionID, true)
	if err != nil {
		t.Fatal(err)
	}
	cycle, updated, err := restarted.executeApprovedPromotion(ctx, resumed)
	if err != nil || !cycle.StrategyBound || updated.PromotionState != "applied_unverified" {
		t.Fatalf("expected approved but unstarted operation to resume: %+v %+v %v", cycle, updated, err)
	}
	if _, err := restarted.ResolveApproval(ctx, ready.ID, ready.SpaceID, ready.ResolvedBy, ready.ResolvedByType, ready.SessionID, true); err == nil {
		t.Fatal("completed promotion must not be replayed")
	}
	if _, err := restarted.ResolveApproval(ctx, interrupted.ID, interrupted.SpaceID, interrupted.ResolvedBy, interrupted.ResolvedByType, interrupted.SessionID, true); err == nil || !strings.Contains(err.Error(), "promotionState=unknown") || !strings.Contains(err.Error(), "process restarted") {
		t.Fatalf("interrupted execution must remain uncertain without replay: %v", err)
	}
	corrupt, err := restarted.ResolveApproval(ctx, corruptID, "space-prod", "device-owner-1", actorType, "sess-owner-1", true)
	if err != nil {
		t.Fatal(err)
	}
	var pending RSIPendingPromotion
	if err := json.Unmarshal([]byte(corrupt.PromotionJSON), &pending); err != nil {
		t.Fatal(err)
	}
	pending.ArtifactFiles[pending.Candidate.ArtifactRef] = []byte("corrupted")
	raw, err := json.Marshal(pending)
	if err != nil {
		t.Fatal(err)
	}
	broker, err := restarted.approvalBroker()
	if err != nil {
		t.Fatal(err)
	}
	corruptRequest, err := broker.Get(corruptID)
	if err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{}
	for key, value := range corruptRequest.Payload {
		payload[key] = value
	}
	payload["promotion"] = string(raw)
	if err := broker.SetPayload(ctx, corruptID, payload); err != nil {
		t.Fatal(err)
	}
	_, failed, err := restarted.executeApprovedPromotion(ctx, corrupt)
	if err == nil || !strings.Contains(err.Error(), "digest mismatch") || failed.PromotionState != "unknown" || failed.PromotionError != err.Error() {
		t.Fatalf("expected persisted original integrity error and unknown status: %+v %v", failed, err)
	}
	if _, err := restarted.ResolveApproval(ctx, corrupt.ID, corrupt.SpaceID, corrupt.ResolvedBy, corrupt.ResolvedByType, corrupt.SessionID, true); err == nil || !strings.Contains(err.Error(), failed.PromotionError) {
		t.Fatalf("expected original error on replay rejection: %v", err)
	}
}

func TestRSIP03ProductionAcquireCapabilityWorkflowAndExistingReuse(t *testing.T) {
	router, orch, container := setupTestRSIEvalRouter(t)

	if err := container.ToolRegistry.Register(context.Background(), capability.ToolDefinition{
		ID:          "weather.existing",
		Name:        "weather.existing",
		Description: "Existing weather lookup tool",
	}); err != nil {
		t.Fatalf("register existing tool failed: %v", err)
	}

	code, reuseBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/capability/acquire", RSIAcquireCapabilityRequest{
		Name:       "weather_dup",
		Capability: "weather.existing",
	})
	if code != http.StatusOK || reuseBody["reusedExisting"] != true {
		t.Fatalf("expected existing capability reuse, got code=%d body=%v", code, reuseBody)
	}

	called := false
	res, err := orch.AcquireCapability(context.Background(), RSIAcquireCapabilityRequest{
		Namespace: "acme", Name: "translator", Version: "1.0.0", Capability: "text.translate",
		EntryCode: `export function run(input) { return input; }`,
		HarnessInvoker: acquisition.HarnessInvokerFunc(func(context.Context, []byte) ([]byte, error) {
			called = true
			return []byte(`{"success":true}`), nil
		}),
	})
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) || called || res.RegisteredInKernel || res.ReleaseStatus != "" {
		t.Fatalf("unverified candidate must be rejected without invocation or release: result=%+v called=%t error=%v", res, called, err)
	}
	if defs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID("text.translate")); len(defs) != 0 {
		t.Fatalf("unverified provider must not be registered: %+v", defs)
	}
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/capability/acquire", RSIAcquireCapabilityRequest{
		Namespace: "acme", Name: "translator", Version: "1.0.0", Capability: "text.translate", EntryCode: `export function run(input) { return input; }`,
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["error"]), ErrProductionEvaluatorUnavailable.Error()) {
		t.Fatalf("API must expose unavailable execution error: code=%d body=%v", code, body)
	}

}
