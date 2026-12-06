package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

func seedWaitingApprovalCampaign(t *testing.T, orch *rsiOrchestrator, goalID, spaceID, candidateID, targetID string) RSICampaignRecord {
	t.Helper()
	now := time.Now().UTC()
	rec := RSICampaignRecord{
		ID:              "camp-wait-" + goalID,
		GoalID:          goalID,
		SpaceID:         spaceID,
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        targetID,
		Objective:       "reconcile approved promotion",
		SignalKey:       "goal:" + goalID,
		Phase:           string(CampaignPhaseBuild),
		Status:          string(CampaignStatusWaitingApproval),
		MaxAttempts:     3,
		LastCandidateID: candidateID,
		CheckpointJSON:  `{"approvalId":"appr-reconcile"}`,
		Revision:        1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := orch.db.Create(&rec).Error; err != nil {
		t.Fatalf("seed waiting approval campaign: %v", err)
	}
	return rec
}

func TestRSICampaignReconcileAppliedOutcomeCompletesApply(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	const hash = "sha256:reconcile-apply"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedWaitingApprovalCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget)
	runner := orch.CampaignRunner()

	found, err := runner.reconcileApprovalOutcome(context.Background(), rec.SpaceID, candidateID, string(CampaignStatusAppliedUnverified), "")
	if err != nil || !found {
		t.Fatalf("reconcile applied outcome: found=%t err=%v", found, err)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusAppliedUnverified) || stored.Phase != string(CampaignPhaseApply) || stored.LeaseID != "" {
		t.Fatalf("expected applied_unverified apply campaign: %+v", stored)
	}
	checkpoint := loadSchedulerCheckpoint(t, stored.CheckpointJSON)
	outcome, ok := checkpoint["approvalOutcome"].(map[string]any)
	if !ok || outcome["status"] != string(CampaignStatusAppliedUnverified) {
		t.Fatalf("expected approval outcome evidence: %s", stored.CheckpointJSON)
	}

	setBusinessVerificationFixture(orch)
	orch.autoEvolveEnabled.Store(true)
	result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil {
		t.Fatalf("step reconciled apply: %v", err)
	}
	if result.Campaign.Status != string(CampaignStatusCompleted) {
		t.Fatalf("expected reconciled campaign to complete verification: %+v deferred=%t deferCode=%s", result.Campaign, result.Deferred, result.DeferCode)
	}
}

func TestRSICampaignReconcileFailedOutcomeMarksCampaignFailed(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	candidateID := seedStrategyVersion(t, orch, "v7", "sha256:reconcile-fail")
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedWaitingApprovalCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget)
	runner := orch.CampaignRunner()

	found, err := runner.reconcileApprovalOutcome(context.Background(), rec.SpaceID, candidateID, string(CampaignStatusFailed), "promotion binding rejected")
	if err != nil || !found {
		t.Fatalf("reconcile failed outcome: found=%t err=%v", found, err)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusFailed) || !strings.Contains(stored.LastError, "promotion binding rejected") {
		t.Fatalf("expected failed campaign with reason: %+v", stored)
	}
	orch.autoEvolveEnabled.Store(true)
	result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil {
		t.Fatalf("step failed campaign: %v", err)
	}
	if !result.Deferred || result.DeferCode != "status_"+string(CampaignStatusFailed) {
		t.Fatalf("failed campaign must not be steppable: %+v", result)
	}
}

func TestRSICampaignReconcileWithoutMatchingCampaignIsNoop(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	found, err := orch.CampaignRunner().reconcileApprovalOutcome(context.Background(), "space-prod", "cand-absent", string(CampaignStatusAppliedUnverified), "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if found {
		t.Fatal("expected no campaign match")
	}
}
