package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
)

func newR02LongTermGoal(t *testing.T, orch *rsiOrchestrator, objective string) interaction.EvolutionGoal {
	t.Helper()
	goal, _, err := orch.evolutionStore.UpsertGoalFromOrigin(context.Background(), interaction.EvolutionGoal{
		Objective:  objective,
		Scope:      "space:r02-long-term",
		SpaceID:    "r02-long-term",
		TargetKind: "strategy",
		TargetID:   "memory.ranker",
		LongTerm:   true,
	})
	if err != nil {
		t.Fatalf("create long-term goal: %v", err)
	}
	return goal
}

func TestRSIR02LongTermCreatesUniqueNextRoundWithCooldown(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r02-02-rounds.db"))
	_, orch := newTestRSIRouter(db)
	runner, err := NewRSICampaignRunner(db, orch)
	if err != nil {
		t.Fatalf("campaign runner: %v", err)
	}
	ctx := context.Background()
	goal := newR02LongTermGoal(t, orch, "长期优化记忆")

	first, created, err := runner.EnqueueGoal(ctx, goal)
	if err != nil || !created {
		t.Fatalf("first round enqueue: created=%v err=%v", created, err)
	}
	if first.SignalKey != "goal:"+goal.ID {
		t.Fatalf("first signal key=%q", first.SignalKey)
	}
	if err := db.WithContext(ctx).Model(&RSICampaignRecord{}).Where("id = ?", first.ID).Update("status", string(CampaignStatusCompleted)).Error; err != nil {
		t.Fatalf("complete first round: %v", err)
	}
	next, created, err := runner.CreateGoalNextRound(ctx, goal.ID, goal.SpaceID)
	if err != nil || !created {
		t.Fatalf("next round: created=%v err=%v", created, err)
	}
	if next.SignalKey != "goal:"+goal.ID+":round:2" {
		t.Fatalf("next signal key=%q want unique round id", next.SignalKey)
	}
	stored, err := orch.evolutionStore.GetGoal(ctx, goal.ID)
	if err != nil {
		t.Fatalf("load goal: %v", err)
	}
	if stored.CurrentRound != 2 || stored.CooldownUntil == nil || !stored.CooldownUntil.After(time.Now().UTC()) {
		t.Fatalf("goal state round=%d cooldown=%v", stored.CurrentRound, stored.CooldownUntil)
	}

	restart, err := orch.evolutionStore.GetGoal(ctx, goal.ID)
	if err != nil || restart.CurrentRound != 2 {
		t.Fatalf("restart view round=%d err=%v", restart.CurrentRound, err)
	}
	duplicate, created, err := runner.CreateGoalNextRound(ctx, goal.ID, goal.SpaceID)
	if err != nil || created {
		t.Fatalf("same round must be idempotent: created=%v err=%v", created, err)
	}
	if duplicate.ID != next.ID {
		t.Fatalf("idempotent round returned different campaign %q vs %q", duplicate.ID, next.ID)
	}
}

func TestRSIR02MaterializesOnlyWhenCooldownExpired(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r02-02-cooldown.db"))
	_, orch := newTestRSIRouter(db)
	runner, err := NewRSICampaignRunner(db, orch)
	if err != nil {
		t.Fatalf("campaign runner: %v", err)
	}
	ctx := context.Background()
	goal := newR02LongTermGoal(t, orch, "长期目标冷却")
	first, _, err := runner.EnqueueGoal(ctx, goal)
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := db.WithContext(ctx).Model(&RSICampaignRecord{}).Where("id = ?", first.ID).Update("status", string(CampaignStatusCompleted)).Error; err != nil {
		t.Fatalf("complete first round: %v", err)
	}
	if _, _, err := runner.CreateGoalNextRound(ctx, goal.ID, goal.SpaceID); err != nil {
		t.Fatalf("open round 2: %v", err)
	}
	var roundTwo RSICampaignRecord
	if err := db.WithContext(ctx).Where("goal_id = ? AND signal_key = ?", goal.ID, "goal:"+goal.ID+":round:2").Take(&roundTwo).Error; err != nil {
		t.Fatalf("load round 2: %v", err)
	}
	if err := db.WithContext(ctx).Model(&RSICampaignRecord{}).Where("id = ?", roundTwo.ID).Update("status", string(CampaignStatusCompleted)).Error; err != nil {
		t.Fatalf("complete round 2: %v", err)
	}

	runner.materializeDueLongTermRounds(ctx, 10)
	var count int64
	db.Model(&RSICampaignRecord{}).Where("goal_id = ? AND signal_key LIKE 'goal:%:round:%'", goal.ID).Count(&count)
	if count != 1 {
		t.Fatalf("cooling-down goal must not materialize a new round: rounds=%d", count)
	}

	past := time.Now().UTC().Add(-time.Hour)
	if err := db.Model(&interaction.EvolutionGoalRecord{}).Where("id = ?", goal.ID).Update("cooldown_until", past).Error; err != nil {
		t.Fatalf("expire cooldown: %v", err)
	}
	runner.materializeDueLongTermRounds(ctx, 10)
	db.Model(&RSICampaignRecord{}).Where("goal_id = ?", goal.ID).Count(&count)
	if count < 2 {
		t.Fatalf("expired cooldown must materialize next round: campaigns=%d", count)
	}
}

func TestRSIR02PausedOrCancelledGoalBlocksNextRound(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r02-02-paused.db"))
	_, orch := newTestRSIRouter(db)
	runner, err := NewRSICampaignRunner(db, orch)
	if err != nil {
		t.Fatalf("campaign runner: %v", err)
	}
	ctx := context.Background()
	goal := newR02LongTermGoal(t, orch, "会被暂停的长期目标")
	if _, _, err := runner.EnqueueGoal(ctx, goal); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	pausedGoal, err := orch.evolutionStore.GetGoal(ctx, goal.ID)
	if err != nil {
		t.Fatalf("reload before pause: %v", err)
	}
	if _, err := orch.evolutionStore.UpdateGoalStatusCAS(ctx, goal.ID, pausedGoal.Revision, interaction.EvolutionGoalPaused); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if _, _, err := runner.CreateGoalNextRound(ctx, goal.ID, goal.SpaceID); err == nil {
		t.Fatal("paused long-term goal must not start a new round")
	}
	if _, _, err := runner.EnqueueGoal(ctx, goal); err == nil {
		t.Fatal("paused goal must not re-enqueue")
	}
}
