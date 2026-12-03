package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/meta"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
)

func TestRSIP05CampaignLifecycleCrashRecoveryMemoryAndDedupe(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()

	var memMu sync.Mutex
	var recordedMem []interaction.ReflectionCandidateSubmitRequest
	orch.SetReflectionSubmitter(func(req interaction.ReflectionCandidateSubmitRequest) error {
		memMu.Lock()
		recordedMem = append(recordedMem, req)
		memMu.Unlock()
		return nil
	})

	runner := orch.CampaignRunner()
	if runner == nil {
		t.Fatal("expected campaign runner initialized")
	}

	sig := RSIOpportunitySignal{
		SpaceID:     "space-prod",
		TargetKind:  "strategy",
		TargetID:    "core.strategy",
		Objective:   "improve semantic ranking margin",
		SignalRefs:  []string{"err-1", "refl-2"},
		Benefit:     0.85,
		Risk:        0.15,
		Cost:        0.20,
		MaxAttempts: 3,
	}
	cmp1, created1, err := runner.EnqueueOpportunitySignal(ctx, sig)
	if err != nil || !created1 {
		t.Fatalf("expected first enqueue created, got created=%t err=%v", created1, err)
	}
	cmp2, created2, err := runner.EnqueueOpportunitySignal(ctx, sig)
	if err != nil || created2 || cmp2.ID != cmp1.ID || cmp2.GoalID != cmp1.GoalID {
		t.Fatalf("expected duplicate signal deduplicated cleanly, got created=%t cmp2=%+v err=%v", created2, cmp2, err)
	}

	deferredOff, err := runner.StepCampaign(ctx, cmp1.ID, RSICampaignStepOptions{})
	if err != nil || !deferredOff.Deferred || deferredOff.DeferCode != "auto_evolve_disabled" {
		t.Fatalf("expected auto_evolve disabled defer, got %+v err=%v", deferredOff, err)
	}

	orch.autoEvolveEnabled.Store(true)
	deferredFG, err := runner.StepCampaign(ctx, cmp1.ID, RSICampaignStepOptions{ForegroundBusy: true})
	if err != nil || !deferredFG.Deferred || deferredFG.DeferCode != "foreground_priority_yield" {
		t.Fatalf("expected foreground priority yield, got %+v err=%v", deferredFG, err)
	}

	stepResearch, err := runner.StepCampaign(ctx, cmp1.ID, RSICampaignStepOptions{})
	if err != nil || stepResearch.Campaign.Phase != string(CampaignPhaseBuild) {
		t.Fatalf("expected advance research->build, got %+v err=%v", stepResearch, err)
	}

	pastExpiry := time.Now().UTC().Add(-5 * time.Minute)
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", cmp1.ID).Updates(map[string]any{
		"status":           string(CampaignStatusRunning),
		"lease_id":         "crashed-lease",
		"lease_expires_at": pastExpiry,
	}).Error; err != nil {
		t.Fatalf("simulate expired lease failed: %v", err)
	}
	recoveredCount, err := runner.RecoverExpiredLeases(ctx, time.Now().UTC())
	if err != nil || recoveredCount != 1 {
		t.Fatalf("expected 1 crashed lease recovered, got %d err=%v", recoveredCount, err)
	}

	stepFail, err := runner.StepCampaign(ctx, cmp1.ID, RSICampaignStepOptions{
		Payload: map[string]string{
			"vectorWeight":  "0.05",
			"keywordWeight": "0.90",
			"recencyWeight": "0.05",
			"topK":          "2",
		},
	})
	if err == nil || stepFail.Campaign.ConsecutiveFailures != 1 {
		t.Fatalf("expected failing strategy step to increment consecutive failures, got %+v err=%v", stepFail, err)
	}

	paused, err := runner.ControlCampaign(ctx, cmp1.ID, "pause")
	if err != nil || paused.Status != string(CampaignStatusPaused) {
		t.Fatalf("expected paused campaign, got %+v err=%v", paused, err)
	}
	stepPaused, err := runner.StepCampaign(ctx, cmp1.ID, RSICampaignStepOptions{})
	if err != nil || !stepPaused.Deferred || stepPaused.DeferCode != "status_paused" {
		t.Fatalf("expected paused campaign to stop stepping, got %+v err=%v", stepPaused, err)
	}

	memMu.Lock()
	defer memMu.Unlock()
	if len(recordedMem) == 0 || recordedMem[0].Verified || recordedMem[0].Status != "hypothesis" {
		t.Fatalf("expected failed evolution cycle written only as hypothesis memory, got %+v", recordedMem)
	}
}

func TestRSIP06MetaControllerSearchAdjudicationAndRollback(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	mc := orch.MetaController()
	if mc == nil {
		t.Fatal("expected meta controller initialized")
	}

	if err := mc.RecordSearchOutcome(ctx, "meta-root", "cand-bad", 1, 2000, "hard_gate_failed"); err != nil {
		t.Fatalf("record failed search node: %v", err)
	}
	if err := mc.RecordSearchOutcome(ctx, "meta-root", "cand-good", 1, 1500, "", "branch-tune-topK"); err != nil {
		t.Fatalf("record success search node: %v", err)
	}
	plan, err := mc.PlanNextSearch()
	if err != nil {
		t.Fatalf("PlanNextSearch failed: %v", err)
	}
	if len(plan.Selected) == 0 || plan.Failures != 1 {
		t.Fatalf("expected non-empty meta search selection with 1 skipped failure, got %+v", plan)
	}

	nextPol := metapolicy.DefaultMetaPolicy()
	nextPol.Selection.Values["beam_width"] = 6

	if _, _, err := mc.AdjudicateAndApplyPolicy(ctx, "meta-cand-1", "meta-cand-1", nextPol, 0.70, 0.85, true, true, 0); !errors.Is(err, meta.ErrMetaForbidden) {
		t.Fatalf("expected candidate self-adjudication rejected with ErrMetaForbidden, got %v", err)
	}

	noGainAdj, appliedNoGain, err := mc.AdjudicateAndApplyPolicy(ctx, "operator-alice", "meta-cand-1", nextPol, 0.80, 0.80, true, true, 0)
	if err != nil || appliedNoGain || noGainAdj.Verdict != meta.VerdictNoGain {
		t.Fatalf("expected NO_SIGNIFICANT_GAIN not applied, got adj=%+v applied=%t err=%v", noGainAdj, appliedNoGain, err)
	}

	provenAdj, applied, err := mc.AdjudicateAndApplyPolicy(ctx, "operator-alice", "meta-cand-1", nextPol, 0.70, 0.88, true, true, 0)
	if err != nil || !applied || provenAdj.Verdict != meta.VerdictProven {
		t.Fatalf("expected proven meta policy applied, got adj=%+v applied=%t err=%v", provenAdj, applied, err)
	}
	if snap := mc.Snapshot(); snap.ActivePolicy.Selection.Values["beam_width"] != 6 {
		t.Fatalf("expected beam_width=6 after apply, got %+v", snap.ActivePolicy)
	}

	rolledBack, err := mc.ObserveMetaPerformance(ctx, 0.80, 0.62)
	if err != nil || !rolledBack {
		t.Fatalf("expected meta regression to trigger rollback, got rolled=%t err=%v", rolledBack, err)
	}
	if snap := mc.Snapshot(); snap.ActivePolicy.Selection.Values["beam_width"] != 4 || snap.RollbacksCount != 1 {
		t.Fatalf("expected rolled back beam_width=4 and rollbacksCount=1, got %+v", snap)
	}
}
