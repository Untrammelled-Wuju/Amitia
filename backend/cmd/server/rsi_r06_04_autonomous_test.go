package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
)

func r0604Policy() RSIAutonomousResearchPolicy {
	policy := DefaultRSIAutonomousResearchPolicy()
	policy.Cooldown = 0
	policy.MaxActivePerSpace = 2
	policy.MaxCreatedPerTheme = 2
	return policy
}

func r0604SeedFailure(t *testing.T, orch *rsiOrchestrator, spaceID, targetKind, targetID string) RSICampaignRecord {
	t.Helper()
	rec, created, err := orch.CampaignRunner().EnqueueOpportunitySignal(context.Background(), RSIOpportunitySignal{
		SpaceID:     spaceID,
		OriginType:  "seed_failure",
		TargetKind:  targetKind,
		TargetID:    targetID,
		Objective:   "连续失败证据 " + targetID,
		SignalRefs:  []string{"seed:" + targetID},
		Benefit:     0.80,
		Risk:        0.20,
		Cost:        0.30,
		MaxAttempts: 3,
	})
	if err != nil || !created {
		t.Fatalf("seed failure campaign for %s: created=%t err=%v", targetID, created, err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	res := orch.db.Model(&RSICampaignRecord{}).Where("id = ? AND revision = ?", rec.ID, rec.Revision).Updates(map[string]any{
		"status":               string(CampaignStatusFailed),
		"consecutive_failures": 3,
		"last_error":           "r0604 seeded failure",
		"revision":             rec.Revision + 1,
		"updated_at":           past,
	})
	if res.Error != nil || res.RowsAffected != 1 {
		t.Fatalf("mark seeded campaign failed: rows=%d err=%v", res.RowsAffected, res.Error)
	}
	rec.Status = string(CampaignStatusFailed)
	rec.ConsecutiveFailures = 3
	rec.Revision++
	return rec
}

func r0604LoadGoal(t *testing.T, orch *rsiOrchestrator, goalID string) interaction.EvolutionGoalRecord {
	t.Helper()
	var goal interaction.EvolutionGoalRecord
	if err := orch.db.Where("id = ?", goalID).Take(&goal).Error; err != nil {
		t.Fatalf("load goal %s: %v", goalID, err)
	}
	return goal
}

func r0604SetCampaignStatus(t *testing.T, orch *rsiOrchestrator, rec RSICampaignRecord, status string) {
	t.Helper()
	res := orch.db.Model(&RSICampaignRecord{}).Where("id = ? AND revision = ?", rec.ID, rec.Revision).Updates(map[string]any{
		"status":     status,
		"revision":   rec.Revision + 1,
		"updated_at": time.Now().UTC(),
	})
	if res.Error != nil || res.RowsAffected != 1 {
		t.Fatalf("set campaign %s status %s: rows=%d err=%v", rec.ID, status, res.RowsAffected, res.Error)
	}
}

func r0604CountAutonomous(t *testing.T, orch *rsiOrchestrator, spaceID string) int64 {
	t.Helper()
	var count int64
	if err := orch.db.Model(&RSICampaignRecord{}).
		Joins("JOIN rsi_evolution_goals g ON g.id = rsi_campaigns.goal_id AND g.space_id = rsi_campaigns.space_id").
		Where("rsi_campaigns.space_id = ? AND g.origin_type = ?", spaceID, RSIAutonomousResearchOrigin).
		Count(&count).Error; err != nil {
		t.Fatalf("count autonomous campaigns: %v", err)
	}
	return count
}

func r0604SingleCreatedCampaign(t *testing.T, plan RSIAutonomousResearchPlan) RSICampaignRecord {
	t.Helper()
	for _, decision := range plan.Decisions {
		if decision.Campaign != nil {
			return *decision.Campaign
		}
	}
	t.Fatalf("plan created no campaign: %+v", plan)
	return RSICampaignRecord{}
}

func TestRSIR0604IdleCreatesBoundedAutonomousResearch(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	runner.SetAutonomousResearchPolicy(r0604Policy())
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")

	plan, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("create autonomous research: %v", err)
	}
	if plan.Created != 1 {
		t.Fatalf("idle space with evidence should create exactly one task: %+v", plan)
	}
	campaign := r0604SingleCreatedCampaign(t, plan)
	if !strings.Contains(campaign.CheckpointJSON, RSIAutonomousResearchOrigin) {
		t.Fatalf("autonomous campaign must carry a user-visible origin marker: %s", campaign.CheckpointJSON)
	}
	goal := r0604LoadGoal(t, orch, campaign.GoalID)
	if goal.OriginType != RSIAutonomousResearchOrigin {
		t.Fatalf("autonomous campaign must be traceable to %s origin: %s", RSIAutonomousResearchOrigin, goal.OriginType)
	}
	if goal.LongTerm || goal.CurrentRound != 0 {
		t.Fatalf("autonomous research must stay bounded (non long-term): %+v", goal)
	}
	if campaign.MaxAttempts != RSICampaignMaxAttemptsDefault {
		t.Fatalf("autonomous campaign attempts must be bounded: %d", campaign.MaxAttempts)
	}

	items, total, err := runner.ListCampaigns(context.Background(), "space-prod", 20, 0)
	if err != nil {
		t.Fatalf("list campaigns: %v", err)
	}
	if total == 0 {
		t.Fatal("autonomous campaign must be visible through ListCampaigns")
	}
	foundVisible := false
	for _, item := range items {
		if item.ID == campaign.ID {
			foundVisible = true
		}
	}
	if !foundVisible {
		t.Fatal("autonomous campaign missing from user-visible campaign list")
	}

	r0604SetCampaignStatus(t, orch, campaign, string(CampaignStatusCompleted))
	cooldownPolicy := r0604Policy()
	cooldownPolicy.Cooldown = time.Hour
	runner.SetAutonomousResearchPolicy(cooldownPolicy)
	second, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("cooldown create: %v", err)
	}
	if second.Created != 0 {
		t.Fatalf("cooldown must prevent immediate recreation: %+v", second)
	}
	cooldownSeen := false
	for _, decision := range second.Decisions {
		if decision.Reason == RSIAutonomousSkipCooldown {
			cooldownSeen = true
		}
	}
	if !cooldownSeen {
		t.Fatalf("expected cooldown skip reason, got %+v", second.Decisions)
	}
}

func TestRSIR0604DisabledAndForegroundDoNotCreate(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	runner.SetAutonomousResearchPolicy(r0604Policy())
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")

	orch.autoEvolveEnabled.Store(false)
	disabled, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("disabled create: %v", err)
	}
	if disabled.Created != 0 || disabled.Reason != RSIAutonomousSkipAutoEvolveDisabled {
		t.Fatalf("disabled auto evolve must not create tasks: %+v", disabled)
	}

	orch.autoEvolveEnabled.Store(true)
	runner.PreemptForeground("r0604-test")
	busy, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	runner.ReleaseForeground()
	if err != nil {
		t.Fatalf("foreground create: %v", err)
	}
	if busy.Created != 0 || busy.Reason != RSIAutonomousSkipForegroundBusy {
		t.Fatalf("foreground busy must not create tasks: %+v", busy)
	}
}

func TestRSIR0604UserGoalPriority(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	runner.SetAutonomousResearchPolicy(r0604Policy())
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")

	goal, _, err := orch.evolutionStore.UpsertGoalFromOrigin(context.Background(), interaction.EvolutionGoal{
		OriginType: "user_explicit", SpaceID: "space-prod",
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "memory.ranker",
		Objective: "用户显式目标", Scope: "space:space-prod",
	})
	if err != nil {
		t.Fatalf("upsert user goal: %v", err)
	}
	if _, created, err := runner.EnqueueGoal(context.Background(), goal); err != nil || !created {
		t.Fatalf("enqueue user goal: created=%t err=%v", created, err)
	}

	plan, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("create with user goal pending: %v", err)
	}
	if plan.Created != 0 {
		t.Fatalf("user explicit goal must take priority over autonomous research: %+v", plan)
	}
	prioritySeen := false
	for _, decision := range plan.Decisions {
		if decision.Reason == RSIAutonomousSkipUserGoalPriority {
			prioritySeen = true
		}
	}
	if !prioritySeen {
		t.Fatalf("expected user_goal_priority skip reason, got %+v", plan.Decisions)
	}
}

func TestRSIR0604MultipleThemesBoundedByMaxActive(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	policy := r0604Policy()
	policy.MaxActivePerSpace = 1
	policy.MaxCreatedPerTheme = 1
	runner.SetAutonomousResearchPolicy(policy)
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, interaction.ToolRankingStrategyTarget)

	first, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("first autonomous create: %v", err)
	}
	if first.Created != 1 {
		t.Fatalf("max active must bound creation to one task: %+v", first)
	}
	firstCampaign := r0604SingleCreatedCampaign(t, first)
	if firstCampaign.TargetID != "core.strategy" {
		t.Fatalf("theme priority must pick preheat_retrieval first: %+v", firstCampaign)
	}
	r0604SetCampaignStatus(t, orch, firstCampaign, string(CampaignStatusCompleted))

	second, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("second autonomous create: %v", err)
	}
	if second.Created != 1 {
		t.Fatalf("next theme should be created after capacity frees: %+v", second)
	}
	secondCampaign := r0604SingleCreatedCampaign(t, second)
	if secondCampaign.TargetID != interaction.ToolRankingStrategyTarget {
		t.Fatalf("expected tool ranking theme next, got %+v", secondCampaign)
	}
	r0604SetCampaignStatus(t, orch, secondCampaign, string(CampaignStatusCompleted))

	third, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("third autonomous create: %v", err)
	}
	if third.Created != 0 {
		t.Fatalf("per-theme attempt cap must stop repeated creation: %+v", third)
	}
	exhaustedSeen := false
	for _, decision := range third.Decisions {
		if decision.Reason == RSIAutonomousSkipAttemptsExhausted {
			exhaustedSeen = true
		}
	}
	if !exhaustedSeen {
		t.Fatalf("expected attempts_exhausted reason, got %+v", third.Decisions)
	}
}

func TestRSIR0604ConsecutiveFailuresConverge(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	policy := r0604Policy()
	policy.MaxCreatedPerTheme = 2
	runner.SetAutonomousResearchPolicy(policy)
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")

	first, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil || first.Created != 1 {
		t.Fatalf("first autonomous create: %+v err=%v", first, err)
	}
	firstCampaign := r0604SingleCreatedCampaign(t, first)
	r0604SetCampaignStatus(t, orch, firstCampaign, string(CampaignStatusFailed))

	second, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil || second.Created != 1 {
		t.Fatalf("evidence-backed retry should be allowed once: %+v err=%v", second, err)
	}
	secondCampaign := r0604SingleCreatedCampaign(t, second)
	r0604SetCampaignStatus(t, orch, secondCampaign, string(CampaignStatusFailed))

	third, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("third autonomous create: %v", err)
	}
	if third.Created != 0 {
		t.Fatalf("consecutive failures must converge instead of looping: %+v", third)
	}
	if got := r0604CountAutonomous(t, orch, "space-prod"); got != 2 {
		t.Fatalf("autonomous campaign count must stay bounded, got %d", got)
	}
}

func TestRSIR0604PauseAndCancelControlRecreation(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	policy := r0604Policy()
	policy.MaxCreatedPerTheme = 1
	runner.SetAutonomousResearchPolicy(policy)
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")

	first, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil || first.Created != 1 {
		t.Fatalf("first autonomous create: %+v err=%v", first, err)
	}
	campaign := r0604SingleCreatedCampaign(t, first)

	paused, err := runner.ControlCampaign(context.Background(), campaign.ID, "space-prod", "pause")
	if err != nil {
		t.Fatalf("pause autonomous campaign: %v", err)
	}
	if paused.Status != string(CampaignStatusPaused) {
		t.Fatalf("expected paused status, got %s", paused.Status)
	}
	whilePaused, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("create while paused: %v", err)
	}
	if whilePaused.Created != 0 {
		t.Fatalf("paused autonomous task must block duplicate creation: %+v", whilePaused)
	}
	activeSeen := false
	for _, decision := range whilePaused.Decisions {
		if decision.Reason == RSIAutonomousSkipThemeActive {
			activeSeen = true
		}
	}
	if !activeSeen {
		t.Fatalf("expected theme_already_active skip reason, got %+v", whilePaused.Decisions)
	}

	if _, err := runner.ControlCampaign(context.Background(), campaign.ID, "space-prod", "cancel"); err != nil {
		t.Fatalf("cancel autonomous campaign: %v", err)
	}
	cancelled, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("create after cancel: %v", err)
	}
	if cancelled.Created != 0 {
		t.Fatalf("cancelled theme must not be recreated once attempts are exhausted: %+v", cancelled)
	}
}

func TestRSIR0604OpenEndedDoesNotSelfIterate(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	policy := r0604Policy()
	policy.MaxCreatedPerTheme = 1
	runner.SetAutonomousResearchPolicy(policy)
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")

	plan, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil || plan.Created != 1 {
		t.Fatalf("autonomous create: %+v err=%v", plan, err)
	}
	campaign := r0604SingleCreatedCampaign(t, plan)
	goal := r0604LoadGoal(t, orch, campaign.GoalID)
	if goal.LongTerm || goal.CooldownUntil != nil || goal.CurrentRound != 0 {
		t.Fatalf("autonomous research must not behave like an open-ended long-term goal: %+v", goal)
	}

	r0604SetCampaignStatus(t, orch, campaign, string(CampaignStatusCompleted))
	if _, err := runner.MaintainMetaPolicy(context.Background()); err != nil {
		t.Fatalf("meta maintenance: %v", err)
	}
	runner.materializeDueLongTermRounds(context.Background(), 10)
	var goalCampaigns int64
	if err := orch.db.Model(&RSICampaignRecord{}).Where("goal_id = ? AND space_id = ?", goal.ID, goal.SpaceID).Count(&goalCampaigns).Error; err != nil {
		t.Fatalf("count goal campaigns: %v", err)
	}
	if goalCampaigns != 1 {
		t.Fatalf("open-ended autonomous research must not spawn next rounds: %d", goalCampaigns)
	}
}

func TestRSIR0604SchedulerCreatesOnlyWhenIdle(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	runner.SetAutonomousResearchPolicy(r0604Policy())
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")
	scheduler := NewRSIEvolutionScheduler(orch)

	if err := scheduler.tick(context.Background()); err != nil {
		t.Fatalf("idle scheduler tick: %v", err)
	}
	if got := r0604CountAutonomous(t, orch, "space-prod"); got != 1 {
		t.Fatalf("idle tick should create one autonomous task, got %d", got)
	}

	rec, created, err := runner.EnqueueOpportunitySignal(context.Background(), RSIOpportunitySignal{
		SpaceID: "space-prod", OriginType: "multi_signal",
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "semantic.ranking",
		Objective: "占用中的工作", SignalRefs: []string{"seed:busy"}, Benefit: 0.8, Risk: 0.2, Cost: 0.3,
	})
	if err != nil || !created {
		t.Fatalf("enqueue busy work: created=%t err=%v", created, err)
	}
	before := r0604CountAutonomous(t, orch, "space-prod")
	if err := scheduler.tickWork(context.Background(), func() bool { return false }); err != nil {
		t.Fatalf("busy scheduler tick: %v", err)
	}
	if after := r0604CountAutonomous(t, orch, "space-prod"); after != before {
		t.Fatalf("busy scheduler must not add autonomous tasks: before=%d after=%d", before, after)
	}
	if got := loadSchedulerCampaign(t, orch, rec.ID); got.Attempt != 1 {
		t.Fatalf("existing queued work must still be stepped first: %+v", got)
	}

	before = r0604CountAutonomous(t, orch, "space-prod")
	if err := scheduler.tickWork(context.Background(), func() bool { return true }); err != nil {
		t.Fatalf("foreground scheduler tick: %v", err)
	}
	if after := r0604CountAutonomous(t, orch, "space-prod"); after != before {
		t.Fatalf("foreground busy must not add autonomous tasks: before=%d after=%d", before, after)
	}
}

func TestRSIR0604MetaEvidenceGatesColdStart(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	policy := r0604Policy()
	policy.RequireMetaEvidence = true
	runner.SetAutonomousResearchPolicy(policy)
	r0604SeedFailure(t, orch, "space-prod", interaction.EvolutionTargetKindStrategy, "core.strategy")

	controller := orch.MetaController()
	if controller == nil {
		t.Fatal("meta controller unavailable")
	}
	if got := controller.ExplorationEvidence(); got.Outcomes != 0 {
		t.Fatalf("fresh meta controller should have no outcomes: %+v", got)
	}
	blocked, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("meta-gated create: %v", err)
	}
	if blocked.Created != 0 {
		t.Fatalf("meta evidence gate must block cold start: %+v", blocked)
	}
	metric := 0.5
	if err := controller.RecordSearchOutcomeWithMetric(context.Background(), "meta-root", "cand-r0604", 1, 100, &metric, ""); err != nil {
		t.Fatalf("record meta outcome: %v", err)
	}
	allowed, err := runner.CreateAutonomousResearch(context.Background(), "space-prod")
	if err != nil {
		t.Fatalf("meta-gated create after evidence: %v", err)
	}
	if allowed.Created != 1 {
		t.Fatalf("meta evidence must unlock autonomous research: %+v", allowed)
	}
}
