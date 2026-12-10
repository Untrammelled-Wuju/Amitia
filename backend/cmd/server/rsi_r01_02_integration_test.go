package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
)

func TestRSIR0102NoThreadIDGoalEnqueuesAndSchedulerConsumes(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0102-no-thread.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	orch.SetResearchGateway(resolutionAwareResearchGateway{})

	scope := interaction.InteractionScope{SpaceID: "space-r0102", CharacterID: "char-r0102", ConversationID: "conv-r0102"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"
	if err := orch.ObserveChatTurn(ctx, scope, "req-r0102-1", "turn-r0102-1", "msg-r0102-1", "exec-r0102-1", objective, "我已记下这个目标", nil); err != nil {
		t.Fatalf("observe without thread: %v", err)
	}
	goals, err := evoStore.ListGoals(ctx, "space-r0102", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("expected exactly one goal: %+v %v", goals, err)
	}
	goal := goals[0]
	if goal.Status != interaction.EvolutionProposed || goal.TargetKind != interaction.EvolutionTargetKindSkill || goal.TargetID != RSIEvolutionTargetCoding {
		t.Fatalf("no-thread goal must be persisted resolved and proposed: %+v", goal)
	}
	for _, ref := range goal.EvidenceRefs {
		if strings.HasPrefix(ref, "continuity:") {
			t.Fatalf("no-thread observation must not attach continuity: %+v", goal.EvidenceRefs)
		}
	}
	runner := orch.CampaignRunner()
	if runner == nil {
		t.Fatal("campaign runner must be wired")
	}
	campaigns, total, err := runner.ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].GoalID != goal.ID || campaigns[0].SignalKey != "goal:"+goal.ID || campaigns[0].Status != string(CampaignStatusQueued) {
		t.Fatalf("no-thread goal must enqueue exactly one queued campaign: %+v total=%d err=%v", campaigns, total, err)
	}

	for i := 0; i < 2; i++ {
		if err := orch.ObserveChatTurn(ctx, scope, "req-r0102-1", "turn-r0102-1", "msg-r0102-1", "exec-r0102-1", objective, "重复观察", nil); err != nil {
			t.Fatalf("repeat observation %d: %v", i, err)
		}
	}
	goals, err = evoStore.ListGoals(ctx, "space-r0102", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("duplicate observations must not create goals: %+v %v", goals, err)
	}
	_, total, err = runner.ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 1 {
		t.Fatalf("duplicate observations must not create campaigns: total=%d err=%v", total, err)
	}

	restartedStore, err := interaction.NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("reopen persistent store: %v", err)
	}
	orch2 := newRSIOrchestrator(db, interaction.NewReflectionService(), restartedStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch2.WireProductionEvaluator(); err != nil {
		t.Fatalf("rewire evaluator: %v", err)
	}
	orch2.SetResearchGateway(resolutionAwareResearchGateway{})
	reconciled, err := orch2.CampaignRunner().ReconcileOrphanGoals(ctx, 50)
	if err != nil || reconciled != 0 {
		t.Fatalf("restart reconciliation must stay idempotent: reconciled=%d err=%v", reconciled, err)
	}
	queued, err := orch2.CampaignRunner().ListQueuedCampaigns(ctx, 50)
	if err != nil || len(queued) != 1 || queued[0].GoalID != goal.ID {
		t.Fatalf("restarted scheduler view must expose the single queued campaign: %+v err=%v", queued, err)
	}

	orch2.autoEvolveEnabled.Store(true)
	scheduler := NewRSIEvolutionScheduler(orch2)
	if err := scheduler.tick(ctx); err != nil {
		t.Fatalf("scheduler tick must consume the queued campaign: %v", err)
	}
	consumed, total, err := orch2.CampaignRunner().ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 1 || consumed[0].Attempt < 1 {
		t.Fatalf("scheduler must have stepped the queued campaign: %+v total=%d err=%v", consumed, total, err)
	}
}

func TestRSIR0102ThreadIDContinuityStaysOptionalAssociation(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0102-thread.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	orch.SetResearchGateway(resolutionAwareResearchGateway{})

	scope := interaction.InteractionScope{SpaceID: "space-r0102", CharacterID: "char-r0102", ConversationID: "conv-r0102", ThreadID: "continuity/thread-r0102"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"
	if err := orch.ObserveChatTurn(ctx, scope, "req-r0102-t1", "turn-r0102-t1", "msg-r0102-t1", "exec-r0102-t1", objective, "我已记下这个目标", nil); err != nil {
		t.Fatalf("observe with thread: %v", err)
	}
	goals, err := evoStore.ListGoals(ctx, "space-r0102", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("expected exactly one goal: %+v %v", goals, err)
	}
	goal := goals[0]
	if goal.Status != interaction.EvolutionProposed || goal.TargetID != RSIEvolutionTargetCoding {
		t.Fatalf("thread goal must be persisted resolved and proposed: %+v", goal)
	}
	if strings.Count(strings.Join(goal.EvidenceRefs, ","), "continuity:continuity/thread-r0102") != 1 {
		t.Fatalf("thread goal must carry exactly one continuity reference: %+v", goal.EvidenceRefs)
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].GoalID != goal.ID {
		t.Fatalf("thread goal must enqueue exactly one campaign: %+v total=%d err=%v", campaigns, total, err)
	}

	for i := 0; i < 2; i++ {
		if err := orch.ObserveChatTurn(ctx, scope, "req-r0102-t1", "turn-r0102-t1", "msg-r0102-t1", "exec-r0102-t1", objective, "重复观察", nil); err != nil {
			t.Fatalf("repeat thread observation %d: %v", i, err)
		}
	}
	goals, err = evoStore.ListGoals(ctx, "space-r0102", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("duplicate thread observations must not create goals: %+v %v", goals, err)
	}
	if strings.Count(strings.Join(goals[0].EvidenceRefs, ","), "continuity:continuity/thread-r0102") != 1 {
		t.Fatalf("continuity reference must be idempotent: %+v", goals[0].EvidenceRefs)
	}
	_, total, err = orch.CampaignRunner().ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 1 {
		t.Fatalf("duplicate thread observations must not create campaigns: total=%d err=%v", total, err)
	}

	restartedStore, err := interaction.NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("reopen persistent store: %v", err)
	}
	orch2 := newRSIOrchestrator(db, interaction.NewReflectionService(), restartedStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch2.WireProductionEvaluator(); err != nil {
		t.Fatalf("rewire evaluator: %v", err)
	}
	reconciled, err := orch2.CampaignRunner().ReconcileOrphanGoals(ctx, 50)
	if err != nil || reconciled != 0 {
		t.Fatalf("thread campaign must survive restart without duplicates: reconciled=%d err=%v", reconciled, err)
	}
}

func TestRSIR0102InterruptedCommitIsCompensated(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0102-interrupted.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)

	scope := interaction.InteractionScope{SpaceID: "space-r0102", CharacterID: "char-r0102", ConversationID: "conv-r0102"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"
	if orch.CampaignRunner() != nil {
		t.Fatal("orchestrator without production evaluator must not expose a campaign runner")
	}
	err := orch.ObserveChatTurn(ctx, scope, "req-r0102-x1", "turn-r0102-x1", "msg-r0102-x1", "exec-r0102-x1", objective, "我已记下这个目标", nil)
	if err == nil || !strings.Contains(err.Error(), "campaign runner unavailable") {
		t.Fatalf("interrupted commit must surface the missing queue step: %v", err)
	}
	goals, err := evoStore.ListGoals(ctx, "space-r0102", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("interrupted commit must still persist the resolved goal: %+v %v", goals, err)
	}
	goal := goals[0]
	if goal.Status != interaction.EvolutionProposed || goal.TargetKind != interaction.EvolutionTargetKindSkill || goal.TargetID != RSIEvolutionTargetCoding {
		t.Fatalf("interrupted goal must stay resolved and proposed: %+v", goal)
	}
	queued, err := orch.evolutionStore.ListGoals(ctx, "space-r0102", interaction.EvolutionProposed, 20, 0)
	if err != nil || len(queued) != 1 {
		t.Fatalf("orphan must remain manageable as proposed: %+v %v", queued, err)
	}

	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("rewire evaluator: %v", err)
	}
	orch.SetResearchGateway(resolutionAwareResearchGateway{})
	runner := orch.CampaignRunner()
	reconciled, err := runner.ReconcileOrphanGoals(ctx, 50)
	if err != nil || reconciled != 1 {
		t.Fatalf("orphan goal must be compensated exactly once: reconciled=%d err=%v", reconciled, err)
	}
	campaigns, total, err := runner.ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].GoalID != goal.ID || campaigns[0].SignalKey != "goal:"+goal.ID || campaigns[0].Status != string(CampaignStatusQueued) {
		t.Fatalf("compensation must enqueue the orphaned goal: %+v total=%d err=%v", campaigns, total, err)
	}
	reconciled, err = runner.ReconcileOrphanGoals(ctx, 50)
	if err != nil || reconciled != 0 {
		t.Fatalf("repeated reconciliation must stay idempotent: reconciled=%d err=%v", reconciled, err)
	}

	pending := interaction.EvolutionGoal{
		OriginType: "user_explicit", SpaceID: "space-r0102", SourceRequestID: "req-r0102-pending",
		Objective: "改进一些尚未明确的东西", Scope: "space:space-r0102", Status: interaction.EvolutionPendingTarget,
	}
	if _, _, err := evoStore.UpsertGoalFromOrigin(ctx, pending); err != nil {
		t.Fatalf("seed pending goal: %v", err)
	}
	targetless := interaction.EvolutionGoal{
		OriginType: "user_explicit", SpaceID: "space-r0102", SourceRequestID: "req-r0102-targetless",
		Objective: "一个没有解析目标的提议", Scope: "space:space-r0102",
	}
	if _, _, err := evoStore.UpsertGoalFromOrigin(ctx, targetless); err != nil {
		t.Fatalf("seed targetless goal: %v", err)
	}
	reconciled, err = runner.ReconcileOrphanGoals(ctx, 50)
	if err != nil || reconciled != 0 {
		t.Fatalf("pending or targetless goals must not be force-queued: reconciled=%d err=%v", reconciled, err)
	}
	_, total, err = runner.ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 1 {
		t.Fatalf("guard scan must not create campaigns: total=%d err=%v", total, err)
	}
}

func TestRSIR0102UnauthorizedIngressDoesNotCommit(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0102-unauthorized.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}

	scope := interaction.InteractionScope{SpaceID: "space-r0102", CharacterID: "char-r0102", ConversationID: "conv-r0102"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"
	if _, err := orch.observeChatTurn(ctx, scope, "req-r0102-u1", "turn-r0102-u1", "msg-r0102-u1", "exec-r0102-u1", objective, "内部任务回复", nil, false); err != nil {
		t.Fatalf("internal observation must still be processed: %v", err)
	}
	if err := orch.ObserveChatTurn(ctx, scope, "req-r0102-u2", "turn-r0102-u2", "msg-r0102-u2", "exec-r0102-u2", objective, "", errors.New("turn failed")); err != nil {
		t.Fatalf("failed turn observation must still be processed: %v", err)
	}
	goals, err := evoStore.ListGoals(ctx, "space-r0102", "", 20, 0)
	if err != nil || len(goals) != 0 {
		t.Fatalf("unauthorized or failed turns must not create goals: %+v %v", goals, err)
	}
	_, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-r0102", 20, 0)
	if err != nil || total != 0 {
		t.Fatalf("unauthorized or failed turns must not enqueue campaigns: total=%d err=%v", total, err)
	}
	reconciled, err := orch.CampaignRunner().ReconcileOrphanGoals(ctx, 50)
	if err != nil || reconciled != 0 {
		t.Fatalf("nothing to reconcile without goals: reconciled=%d err=%v", reconciled, err)
	}
}
