package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

func seedUnknownPromotionCampaign(t *testing.T, orch *rsiOrchestrator, goalID, spaceID, candidateID, targetID, phase, checkpoint string) RSICampaignRecord {
	t.Helper()
	now := time.Now().UTC()
	rec := RSICampaignRecord{
		ID:                  fmt.Sprintf("camp-unknown-%d", now.UnixNano()),
		GoalID:              goalID,
		SpaceID:             spaceID,
		TargetKind:          interaction.EvolutionTargetKindStrategy,
		TargetID:            targetID,
		Objective:           "unknown reconcile " + goalID,
		SignalKey:           "test:unknown:" + goalID + ":" + phase + ":" + candidateID,
		Phase:               phase,
		Status:              string(CampaignStatusUnknown),
		Attempt:             2,
		MaxAttempts:         3,
		ConsecutiveFailures: 1,
		LeaseID:             "lease-stale",
		LeaseOwner:          "crashed-worker",
		LeaseExpiresAt:      now.Add(-time.Minute),
		LastCandidateID:     candidateID,
		CheckpointJSON:      checkpoint,
		LastError:           "rsi campaign: lease expired while running; outcome requires reconciliation",
		Revision:            1,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := orch.db.Create(&rec).Error; err != nil {
		t.Fatalf("seed unknown campaign: %v", err)
	}
	return rec
}

func TestRSICampaignUnknownRetryAppliedVerdictAdvancesToVerify(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	const hash = "sha256:unknown-applied"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	goalID := "goal-" + schedulerTestTarget
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", candidateID, schedulerTestTarget, string(CampaignPhaseBuild), "{}")
	runner := orch.CampaignRunner()
	orch.autoEvolveEnabled.Store(true)

	retried, err := runner.ControlCampaign(context.Background(), rec.ID, rec.SpaceID, "retry")
	if err != nil {
		t.Fatalf("applied unknown retry: %v", err)
	}
	if retried.Status != string(CampaignStatusAppliedUnverified) || retried.Phase != string(CampaignPhaseApply) {
		t.Fatalf("applied unknown must advance to verification, got %+v", retried)
	}
	if retried.Attempt != 0 || retried.ConsecutiveFailures != 0 || retried.LeaseID != "" || retried.LeaseOwner != "" || !retried.LeaseExpiresAt.IsZero() {
		t.Fatalf("applied retry must reset counters and lease: %+v", retried)
	}
	if retried.UnknownReconciliation == nil || retried.UnknownReconciliation.Verdict != RSIUnknownVerdictApplied {
		t.Fatalf("applied verdict missing: %+v", retried.UnknownReconciliation)
	}
	if len(retried.UnknownReconciliation.AllowedActions) != 1 || retried.UnknownReconciliation.AllowedActions[0] != "verify" {
		t.Fatalf("applied verdict must only allow verify: %+v", retried.UnknownReconciliation)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusAppliedUnverified) || stored.Revision != rec.Revision+1 {
		t.Fatalf("applied verdict was not persisted: %+v", stored)
	}
	checkpoint := loadSchedulerCheckpoint(t, stored.CheckpointJSON)
	verification, ok := checkpoint[campaignCheckpointUnknownReconciliation].(map[string]any)
	if !ok || verification["verdict"] != string(RSIUnknownVerdictApplied) {
		t.Fatalf("applied verdict missing from checkpoint: %s", stored.CheckpointJSON)
	}

	orch.mu.Lock()
	cyclesBefore := len(orch.cycleHistory)
	revisionBefore := orch.championTable.CurrentRevision()
	orch.mu.Unlock()

	result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil {
		t.Fatalf("verify applied campaign: %v", err)
	}
	if result.Campaign.Status != string(CampaignStatusCompleted) {
		t.Fatalf("applied campaign must complete verification: %+v", result.Campaign)
	}

	orch.mu.Lock()
	cyclesAfter := len(orch.cycleHistory)
	revisionAfter := orch.championTable.CurrentRevision()
	orch.mu.Unlock()
	if cyclesBefore != cyclesAfter || revisionBefore != revisionAfter {
		t.Fatalf("verification must not rebuild or reinstall: cycles %d->%d revision %d->%d", cyclesBefore, cyclesAfter, revisionBefore, revisionAfter)
	}
	active, ok := orch.strategyLoader.Active(schedulerTestTarget)
	if !ok || active.Version != "v7" {
		t.Fatalf("live binding must remain untouched: %+v", active)
	}
}

func TestRSICampaignUnknownRetryNotAppliedRequeuesInterruptedPhase(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	goalID := "goal-unknown-not-applied"
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", "", schedulerTestTarget, string(CampaignPhaseBuild), "{}")

	retried, err := orch.CampaignRunner().ControlCampaign(context.Background(), rec.ID, rec.SpaceID, "retry")
	if err != nil {
		t.Fatalf("not-applied unknown retry: %v", err)
	}
	if retried.Status != string(CampaignStatusQueued) || retried.Phase != string(CampaignPhaseBuild) {
		t.Fatalf("not-applied unknown must requeue the interrupted phase: %+v", retried)
	}
	if retried.UnknownReconciliation == nil || retried.UnknownReconciliation.Verdict != RSIUnknownVerdictNotApplied {
		t.Fatalf("not-applied verdict missing: %+v", retried.UnknownReconciliation)
	}
	if len(retried.UnknownReconciliation.AllowedActions) != 1 || retried.UnknownReconciliation.AllowedActions[0] != "retry" {
		t.Fatalf("not-applied verdict must allow retry: %+v", retried.UnknownReconciliation)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusQueued) || stored.LeaseID != "" || !stored.LeaseExpiresAt.IsZero() || stored.LastError != "" {
		t.Fatalf("not-applied retry must clear lease and error: %+v", stored)
	}
}

func TestRSICampaignUnknownRetryUnverifiableStaysUnknown(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	goalID := "goal-unknown-unverifiable"
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", "cand-missing", schedulerTestTarget, string(CampaignPhaseBuild), "{}")

	retried, err := orch.CampaignRunner().ControlCampaign(context.Background(), rec.ID, rec.SpaceID, "retry")
	if err == nil || !strings.Contains(err.Error(), "rsi campaign: cannot retry unknown outcome") {
		t.Fatalf("unverifiable unknown must refuse blind replay: %v", err)
	}
	if retried.UnknownReconciliation == nil || retried.UnknownReconciliation.Verdict != RSIUnknownVerdictUnverifiable {
		t.Fatalf("unverifiable verdict missing: %+v", retried.UnknownReconciliation)
	}
	actions := strings.Join(retried.UnknownReconciliation.AllowedActions, ",")
	if !strings.Contains(actions, "inspect") || !strings.Contains(actions, "cancel") || strings.Contains(actions, "retry") {
		t.Fatalf("unverifiable verdict must expose inspect/cancel only: %+v", retried.UnknownReconciliation)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusUnknown) || stored.Revision != rec.Revision+1 {
		t.Fatalf("refused retry must keep unknown and persist verdict: %+v", stored)
	}
	if stored.LeaseID != "" || stored.LeaseOwner != "" || !stored.LeaseExpiresAt.IsZero() {
		t.Fatalf("refused retry must clear stale lease ownership: %+v", stored)
	}
	if !strings.Contains(stored.LastError, "lease expired") {
		t.Fatalf("refused retry must preserve original error: %+v", stored)
	}
}

func TestRSICampaignUnknownRetryPendingApprovalBlocksReplay(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	broker, err := orch.approvalBroker()
	if err != nil {
		t.Fatal(err)
	}
	approval, err := orch.createPendingApproval(ctx, "space-prod", "evolution.promote", "cand-pending", "digest-pending", "pending promotion", "owner")
	if err != nil {
		t.Fatal(err)
	}
	goalID := "goal-unknown-pending-approval"
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", "", schedulerTestTarget, string(CampaignPhaseBuild),
		fmt.Sprintf(`{"approvalId":%q}`, approval.ID))

	before := len(broker.List("space-prod", ""))
	retried, err := orch.CampaignRunner().ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
	if err == nil || !strings.Contains(err.Error(), "rsi campaign: cannot retry unknown outcome") {
		t.Fatalf("pending approval must block blind replay: %v", err)
	}
	if retried.UnknownReconciliation == nil || retried.UnknownReconciliation.Verdict != RSIUnknownVerdictNotApplied {
		t.Fatalf("pending approval verdict mismatch: %+v", retried.UnknownReconciliation)
	}
	actions := strings.Join(retried.UnknownReconciliation.AllowedActions, ",")
	if !strings.Contains(actions, "approve") || !strings.Contains(actions, "cancel") || strings.Contains(actions, "retry") {
		t.Fatalf("pending approval must expose approve/cancel only: %+v", retried.UnknownReconciliation)
	}
	if after := len(broker.List("space-prod", "")); after != before {
		t.Fatalf("blocked retry must not create another approval: %d -> %d", before, after)
	}
	if stored := loadSchedulerCampaign(t, orch, rec.ID); stored.Status != string(CampaignStatusUnknown) {
		t.Fatalf("blocked retry must keep unknown: %+v", stored)
	}

	if err := broker.Resolve(approval.ID, false); err != nil {
		t.Fatalf("deny approval: %v", err)
	}
	deniedGoalID := "goal-unknown-denied-approval"
	seedProposedGoal(t, orch, deniedGoalID, "space-prod")
	denied := seedUnknownPromotionCampaign(t, orch, deniedGoalID, "space-prod", "", schedulerTestTarget, string(CampaignPhaseBuild),
		fmt.Sprintf(`{"approvalId":%q}`, approval.ID))
	requeued, err := orch.CampaignRunner().ControlCampaign(ctx, denied.ID, denied.SpaceID, "retry")
	if err != nil {
		t.Fatalf("denied approval must allow retry: %v", err)
	}
	if requeued.Status != string(CampaignStatusQueued) {
		t.Fatalf("denied approval retry must requeue: %+v", requeued)
	}
}

func TestRSICampaignUnknownRetryConsumedApprovalAdvancesToVerify(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	broker, err := orch.approvalBroker()
	if err != nil {
		t.Fatal(err)
	}
	approval, err := orch.createPendingApproval(ctx, "space-prod", "evolution.promote", "cand-consumed", "digest-consumed", "consumed promotion", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := broker.Resolve(approval.ID, true); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if err := broker.SetPromotionOutcome(ctx, approval.ID, "", "applying", ""); err != nil {
		t.Fatalf("claim promotion: %v", err)
	}
	if err := broker.SetPromotionOutcome(ctx, approval.ID, "applying", "applied_unverified", ""); err != nil {
		t.Fatalf("set promotion outcome: %v", err)
	}
	goalID := "goal-unknown-consumed-approval"
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", "", schedulerTestTarget, string(CampaignPhaseBuild),
		fmt.Sprintf(`{"approvalId":%q}`, approval.ID))

	retried, err := orch.CampaignRunner().ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
	if err != nil {
		t.Fatalf("consumed approval retry: %v", err)
	}
	if retried.Status != string(CampaignStatusAppliedUnverified) || retried.Phase != string(CampaignPhaseApply) {
		t.Fatalf("consumed approval must advance to verification: %+v", retried)
	}
	if retried.UnknownReconciliation == nil || retried.UnknownReconciliation.Verdict != RSIUnknownVerdictApplied {
		t.Fatalf("consumed approval verdict mismatch: %+v", retried.UnknownReconciliation)
	}
}

func TestRSICampaignRetryValidatesOwningGoalState(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	goalID := "goal-unknown-paused"
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", "", schedulerTestTarget, string(CampaignPhaseResearch), "{}")
	if err := orch.db.Model(&interaction.EvolutionGoalRecord{}).Where("id = ?", goalID).Update("status", string(interaction.EvolutionGoalPaused)).Error; err != nil {
		t.Fatalf("pause goal: %v", err)
	}

	_, err := orch.CampaignRunner().ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
	if err == nil || !strings.Contains(err.Error(), "owning goal") || !strings.Contains(err.Error(), "paused") {
		t.Fatalf("paused owning goal must block retry: %v", err)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusUnknown) || stored.Revision != rec.Revision {
		t.Fatalf("blocked retry must not mutate campaign: %+v", stored)
	}
}

func TestRSICampaignDisconnectRecoveryReconcilesBeforeRetry(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	const hash = "sha256:disconnect-recovery"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	goalID := "goal-" + schedulerTestTarget
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", candidateID, schedulerTestTarget, string(CampaignPhaseBuild), "{}")
	futureLease := time.Now().UTC().Add(time.Hour)
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{
		"status":           string(CampaignStatusRunning),
		"lease_id":         "lease-crashed",
		"lease_owner":      "crashed-worker",
		"lease_expires_at": futureLease,
	}).Error; err != nil {
		t.Fatalf("seed running campaign: %v", err)
	}

	runner := orch.CampaignRunner()
	recovered, err := runner.RecoverExpiredLeases(ctx, futureLease.Add(time.Minute))
	if err != nil || recovered != 1 {
		t.Fatalf("expire disconnected lease: recovered=%d err=%v", recovered, err)
	}
	interrupted := loadSchedulerCampaign(t, orch, rec.ID)
	if interrupted.Status != string(CampaignStatusUnknown) || !interrupted.LeaseExpiresAt.IsZero() {
		t.Fatalf("disconnected step must settle unknown without lease: %+v", interrupted)
	}

	requeued, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
	if err != nil {
		t.Fatalf("recover then retry: %v", err)
	}
	if requeued.Status != string(CampaignStatusAppliedUnverified) || requeued.Phase != string(CampaignPhaseApply) {
		t.Fatalf("recovered promotion must advance to verification: %+v", requeued)
	}
	orch.autoEvolveEnabled.Store(true)
	result, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil || result.Campaign.Status != string(CampaignStatusCompleted) {
		t.Fatalf("recovered campaign must verify once: %+v err=%v", result.Campaign, err)
	}
}

func TestRSICampaignUnknownReconciliationExposedViaListAPI(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	goalID := "goal-unknown-api"
	seedProposedGoal(t, orch, goalID, "space-prod")
	rec := seedUnknownPromotionCampaign(t, orch, goalID, "space-prod", "cand-missing", schedulerTestTarget, string(CampaignPhaseBuild), "{}")
	if _, err := orch.CampaignRunner().ControlCampaign(context.Background(), rec.ID, rec.SpaceID, "retry"); err == nil {
		t.Fatal("unverifiable campaign must refuse blind retry before exposing the verdict")
	}

	code, body := doRSIJSON(t, router, http.MethodGet, "/api/rsi/campaigns?limit=20", nil)
	if code != http.StatusOK {
		t.Fatalf("list campaigns status=%d body=%v", code, body)
	}
	items, ok := body["campaigns"].([]any)
	if !ok {
		t.Fatalf("campaigns missing: %v", body)
	}
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok || item["id"] != rec.ID {
			continue
		}
		reconciliation, ok := item["unknownReconciliation"].(map[string]any)
		if !ok || reconciliation["verdict"] != string(RSIUnknownVerdictUnverifiable) {
			t.Fatalf("list API must expose the pending reconciliation verdict: %v", item)
		}
		actions, ok := reconciliation["allowedActions"].([]any)
		if !ok || len(actions) == 0 {
			t.Fatalf("list API must expose allowed actions: %v", reconciliation)
		}
		return
	}
	t.Fatalf("seeded campaign %s not found in list response", rec.ID)
}

func TestRSICampaignDuplicateApprovalReconcileIsIdempotent(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	candidateID := seedStrategyVersion(t, orch, "v7", "sha256:duplicate-reconcile")
	rec := seedWaitingApprovalCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget)

	const workers = 4
	var wg sync.WaitGroup
	results := make(chan error, workers)
	found := make(chan bool, workers)
	for index := 0; index < workers; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := orch.CampaignRunner().reconcileApprovalOutcome(ctx, rec.SpaceID, candidateID, string(CampaignStatusAppliedUnverified), "")
			found <- ok
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	close(found)
	for err := range results {
		if err != nil {
			t.Fatalf("duplicate approval reconcile must be idempotent: %v", err)
		}
	}
	handled := 0
	for ok := range found {
		if ok {
			handled++
		}
	}
	if handled < 1 {
		t.Fatal("duplicate approval reconcile must handle the campaign at least once")
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusAppliedUnverified) || stored.Phase != string(CampaignPhaseApply) || stored.Revision != rec.Revision+1 {
		t.Fatalf("duplicate reconcile must persist exactly one outcome: %+v", stored)
	}
}
