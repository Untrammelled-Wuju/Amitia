package main

import (
	"context"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/interaction"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
)

func failureEvidenceCampaigns(t *testing.T, orch *rsiOrchestrator, spaceID, sourceCampaignID string) []RSICampaignRecord {
	t.Helper()
	var campaigns []RSICampaignRecord
	if err := orch.db.Where("space_id = ? AND objective = ?", spaceID, "resolve campaign failure "+sourceCampaignID).Find(&campaigns).Error; err != nil {
		t.Fatalf("list failure evidence campaigns: %v", err)
	}
	return campaigns
}

func TestRSICampaignExhaustionEnqueuesFailureEvidenceOnce(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setSchedulerResearchFixture(orch)
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)
	rec := newSchedulerTestCampaign(t, runner, "space-prod", "failure evidence exhaustion")

	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{
		"attempt": rec.MaxAttempts,
	}).Error; err != nil {
		t.Fatalf("seed exhausted campaign: %v", err)
	}

	result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	if err == nil || !strings.Contains(err.Error(), "budget or consecutive failure limit exhausted") {
		t.Fatalf("expected exhaustion error, got %+v err=%v", result, err)
	}
	if result.Campaign.Status != string(CampaignStatusFailed) {
		t.Fatalf("exhausted campaign must converge to failed, got %+v", result.Campaign)
	}

	campaigns := failureEvidenceCampaigns(t, orch, "space-prod", rec.ID)
	if len(campaigns) != 1 {
		t.Fatalf("exhaustion must produce exactly one opportunity signal, got %d", len(campaigns))
	}
	signal := campaigns[0]
	if !strings.Contains(signal.Objective, "resolve campaign failure "+rec.ID) {
		t.Fatalf("signal objective lost failure evidence: %+v", signal)
	}
	if signal.TargetKind != rec.TargetKind || signal.TargetID != rec.TargetID {
		t.Fatalf("signal must target the failed objective: %+v", signal)
	}

	var goal interaction.EvolutionGoalRecord
	if err := orch.db.Where("id = ?", signal.GoalID).Take(&goal).Error; err != nil {
		t.Fatalf("load failure evidence goal: %v", err)
	}
	if goal.OriginType != "campaign_failure" || goal.SpaceID != "space-prod" {
		t.Fatalf("failure evidence goal origin mismatch: %+v", goal)
	}
	if !strings.Contains(goal.EvidenceRefs, "campaign:"+rec.ID) {
		t.Fatalf("goal evidence refs missing campaign ref: %+v", goal)
	}
	if !strings.Contains(goal.EvidenceRefs, "goal:"+rec.GoalID) {
		t.Fatalf("goal evidence refs missing goal ref: %+v", goal)
	}

	duplicate, created, err := runner.EnqueueCampaignFailureEvidence(context.Background(), result.Campaign)
	if err != nil || created || duplicate.ID != signal.ID {
		t.Fatalf("repeat failure evidence must dedupe, got created=%t duplicate=%+v err=%v", created, duplicate, err)
	}
	if recount := failureEvidenceCampaigns(t, orch, "space-prod", rec.ID); len(recount) != 1 {
		t.Fatalf("dedupe must not create a second signal, got %d", len(recount))
	}
}

func TestRSINextRoundFailureStopEnqueuesFailureEvidence(t *testing.T) {
	ctx := context.Background()
	orch, runner, _, rec := newNextRoundStopCampaign(t)
	mockNextRoundPlan(t, orch, metapolicy.PlanStopFailure, []string{"cand-a"})

	stopped, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err == nil || stopped.Campaign.Status != string(CampaignStatusFailed) {
		t.Fatalf("expected failure stop, got %+v err=%v", stopped, err)
	}

	campaigns := failureEvidenceCampaigns(t, orch, rec.SpaceID, rec.ID)
	if len(campaigns) != 1 {
		t.Fatalf("meta failure stop must produce exactly one opportunity signal, got %d", len(campaigns))
	}
	if !strings.Contains(campaigns[0].Objective, "resolve campaign failure "+rec.ID) {
		t.Fatalf("signal objective lost failure evidence: %+v", campaigns[0])
	}
	var goal interaction.EvolutionGoalRecord
	if err := orch.db.Where("id = ?", campaigns[0].GoalID).Take(&goal).Error; err != nil {
		t.Fatalf("load failure evidence goal: %v", err)
	}
	if !strings.Contains(goal.EvidenceRefs, "campaign:"+rec.ID) {
		t.Fatalf("goal evidence refs missing campaign ref: %+v", goal)
	}
}
