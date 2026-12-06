package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/meta"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
)

func TestRSIP05CampaignLifecycleCrashRecoveryMemoryAndDedupe(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setSchedulerResearchFixture(orch)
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

	deferredOff, err := runner.StepCampaign(ctx, cmp1.ID, sig.SpaceID, RSICampaignStepOptions{})
	if err != nil || !deferredOff.Deferred || deferredOff.DeferCode != "auto_evolve_disabled" {
		t.Fatalf("expected auto_evolve disabled defer, got %+v err=%v", deferredOff, err)
	}

	orch.autoEvolveEnabled.Store(true)
	deferredFG, err := runner.StepCampaign(ctx, cmp1.ID, sig.SpaceID, RSICampaignStepOptions{ForegroundBusy: true})
	if err != nil || !deferredFG.Deferred || deferredFG.DeferCode != "foreground_priority_yield" {
		t.Fatalf("expected foreground priority yield, got %+v err=%v", deferredFG, err)
	}

	stepResearch, err := runner.StepCampaign(ctx, cmp1.ID, sig.SpaceID, RSICampaignStepOptions{})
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
	unknown, err := runner.StepCampaign(ctx, cmp1.ID, sig.SpaceID, RSICampaignStepOptions{})
	if err != nil || !unknown.Deferred || unknown.Campaign.Status != string(CampaignStatusUnknown) {
		t.Fatalf("expected interrupted build to remain unknown, got %+v err=%v", unknown, err)
	}
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", cmp1.ID).Update("status", string(CampaignStatusQueued)).Error; err != nil {
		t.Fatalf("prepare isolated failure scenario: %v", err)
	}

	stepFail, err := runner.StepCampaign(ctx, cmp1.ID, sig.SpaceID, RSICampaignStepOptions{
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
	if stepFail.Campaign.Status != string(CampaignStatusUnknown) {
		t.Fatalf("failed execution must not be automatically retried: %+v", stepFail)
	}
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", cmp1.ID).Update("status", string(CampaignStatusQueued)).Error; err != nil {
		t.Fatalf("prepare isolated pause scenario: %v", err)
	}

	paused, err := runner.ControlCampaign(ctx, cmp1.ID, sig.SpaceID, "pause")
	if err != nil || paused.Status != string(CampaignStatusPaused) {
		t.Fatalf("expected paused campaign, got %+v err=%v", paused, err)
	}
	stepPaused, err := runner.StepCampaign(ctx, cmp1.ID, sig.SpaceID, RSICampaignStepOptions{})
	if err != nil || !stepPaused.Deferred || stepPaused.DeferCode != "status_paused" {
		t.Fatalf("expected paused campaign to stop stepping, got %+v err=%v", stepPaused, err)
	}

	memMu.Lock()
	defer memMu.Unlock()
	if len(recordedMem) == 0 || recordedMem[0].Verified || recordedMem[0].Status != "hypothesis" {
		t.Fatalf("expected failed evolution cycle written only as hypothesis memory, got %+v", recordedMem)
	}
}

func TestRSICampaignEndpointEnforcesSpaceOwnership(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	runner := orch.CampaignRunner()
	foreign, _, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{SpaceID: "other-space", Objective: "private foreign task", Benefit: .5, Risk: .1, Cost: .1})
	if err != nil {
		t.Fatal(err)
	}
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/step", map[string]any{"campaignId": foreign.ID})
	if code != http.StatusUnprocessableEntity || strings.Contains(fmt.Sprint(body), "private foreign task") {
		t.Fatalf("foreign campaign must not be read or executed: %d %v", code, body)
	}
	if _, err := runner.ControlCampaign(ctx, foreign.ID, "space-prod", "cancel"); err == nil {
		t.Fatal("cross-space cancellation must fail")
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/control", map[string]any{"campaignId": foreign.ID, "action": "cancel", "spaceId": "other-space"})
	if code != http.StatusUnprocessableEntity || strings.Contains(fmt.Sprint(body), "private foreign task") {
		t.Fatalf("foreign control must fail: %d %v", code, body)
	}
	if _, err := runner.StepCampaign(ctx, foreign.ID, "", RSICampaignStepOptions{}); err == nil {
		t.Fatal("missing space must fail")
	}
	var persisted RSICampaignRecord
	if err := orch.db.Where("id = ?", foreign.ID).Take(&persisted).Error; err != nil || persisted.Revision != foreign.Revision || persisted.Status != foreign.Status {
		t.Fatalf("foreign campaign changed: %+v %v", persisted, err)
	}
	own, _, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{SpaceID: "space-prod", Objective: "own task", Benefit: .5, Risk: .1, Cost: .1})
	if err != nil {
		t.Fatal(err)
	}
	code, body = doRSIJSON(t, router, http.MethodGet, "/api/rsi/campaigns?limit=1&offset=0&spaceId=other-space", nil)
	if code != http.StatusOK || body["total"] != float64(1) || !strings.Contains(fmt.Sprint(body), own.ID) || strings.Contains(fmt.Sprint(body), foreign.ID) {
		t.Fatalf("campaign list must be scoped before pagination: %d %v", code, body)
	}
	code, body = doRSIJSON(t, router, http.MethodGet, "/api/rsi/campaigns?limit=1&offset=1", nil)
	if code != http.StatusOK || body["total"] != float64(1) || len(body["campaigns"].([]any)) != 0 {
		t.Fatalf("campaign pagination: %d %v", code, body)
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/step", map[string]any{"campaignId": own.ID})
	if code != http.StatusOK || body["deferCode"] != "auto_evolve_disabled" {
		t.Fatalf("owner must reach own campaign: %d %v", code, body)
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/control", map[string]any{"campaignId": own.ID, "action": "pause"})
	if code != http.StatusOK || body["campaign"].(map[string]any)["status"] != string(CampaignStatusPaused) {
		t.Fatalf("owner must control own campaign: %d %v", code, body)
	}
}

func TestRSICampaignSignalDedupeUsesAuthenticatedSpace(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	ctx := context.Background()
	signal := RSIOpportunitySignal{SpaceID: "space-one", Scope: "shared-scope", Objective: "shared objective", SignalRefs: []string{"shared-evidence"}, Benefit: .5, Risk: .1, Cost: .1}
	first, created, err := runner.EnqueueOpportunitySignal(ctx, signal)
	if err != nil || !created {
		t.Fatalf("first enqueue: %+v %t %v", first, created, err)
	}
	signal.SpaceID = "space-two"
	second, created, err := runner.EnqueueOpportunitySignal(ctx, signal)
	if err != nil || !created || second.SpaceID != signal.SpaceID || second.ID == first.ID || second.GoalID == first.GoalID {
		t.Fatalf("different spaces must have separate campaigns: %+v %+v %t %v", first, second, created, err)
	}
	repeated, created, err := runner.EnqueueOpportunitySignal(ctx, signal)
	if err != nil || created || repeated.ID != second.ID {
		t.Fatalf("same-space signal must deduplicate: %+v %t %v", repeated, created, err)
	}
	signal.SpaceID = ""
	if _, _, err := runner.EnqueueOpportunitySignal(ctx, signal); err == nil {
		t.Fatal("missing authenticated space must fail")
	}
}

func TestRSICampaignCancellationDoesNotClaimUnverifiedStop(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	ctx := context.Background()
	for _, status := range []RSICampaignStatus{CampaignStatusQueued, CampaignStatusPaused, CampaignStatusRunning, CampaignStatusAppliedUnverified, CampaignStatusUnknown} {
		t.Run(string(status), func(t *testing.T) {
			rec, _, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{SpaceID: "space-prod", Objective: "cancel " + string(status), Benefit: .5, Risk: .1, Cost: .1})
			if err != nil {
				t.Fatal(err)
			}
			if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{"status": string(status), "lease_id": "active-lease", "lease_expires_at": time.Now().Add(time.Minute)}).Error; err != nil {
				t.Fatal(err)
			}
			got, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "cancel")
			if err != nil {
				t.Fatal(err)
			}
			want := CampaignStatusUnknown
			if status == CampaignStatusQueued || status == CampaignStatusPaused {
				want = CampaignStatusCancelled
			}
			if got.Status != string(want) {
				t.Fatalf("cancel %s: expected %s, got %+v", status, want, got)
			}
			if status == CampaignStatusRunning {
				stale := rec
				stale.Revision = got.Revision
				stale.Status = string(CampaignStatusCompleted)
				if err := runner.finishStep(ctx, stale, "active-lease"); err == nil {
					t.Fatal("active worker must not overwrite uncertain cancellation")
				}
			}
		})
	}
}

func TestRSICampaignCancellationRevokesLinkedApproval(t *testing.T) {
	for _, status := range []string{"pending", "approved", "applying"} {
		t.Run(status, func(t *testing.T) {
			router, orch, _ := setupTestRSIEvalRouter(t)
			ctx := context.Background()
			runner := orch.CampaignRunner()
			rec, _, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{SpaceID: "space-prod", Objective: "cancel approval " + status, Benefit: .5, Risk: .1, Cost: .1})
			if err != nil {
				t.Fatal(err)
			}
			approval, err := orch.createPendingApproval(ctx, rec.SpaceID, "evolution.promote", "candidate-1", "digest", "promotion", "owner", RSIPendingPromotion{})
			if err != nil {
				t.Fatal(err)
			}
			if status != "pending" {
				approval, err = orch.ResolveApproval(ctx, approval.ID, rec.SpaceID, "owner", "local", "session", true)
				if err != nil {
					t.Fatal(err)
				}
			}
			if status == "applying" {
				approval, err = orch.setPromotionState(ctx, approval, "ready", "applying", "")
				if err != nil {
					t.Fatal(err)
				}
			}
			checkpoint, err := json.Marshal(map[string]string{"approvalId": approval.ID})
			if err != nil {
				t.Fatal(err)
			}
			if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{"status": string(CampaignStatusWaitingApproval), "last_candidate_id": "candidate-1", "checkpoint_json": string(checkpoint)}).Error; err != nil {
				t.Fatal(err)
			}
			code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/control", map[string]any{"campaignId": rec.ID, "action": "cancel"})
			if status == "applying" {
				if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body), "promotionState=applying") {
					t.Fatalf("in-flight approval must not be marked cancelled: %d %v", code, body)
				}
				var stored RSICampaignRecord
				if err := orch.db.Where("id = ?", rec.ID).Take(&stored).Error; err != nil || stored.Status != string(CampaignStatusWaitingApproval) {
					t.Fatalf("failed transaction changed campaign: %+v %v", stored, err)
				}
				return
			}
			if code != http.StatusOK || body["campaign"].(map[string]any)["status"] != string(CampaignStatusCancelled) {
				t.Fatalf("cancel linked approval: %d %v", code, body)
			}
			if _, err := orch.ResolveApproval(ctx, approval.ID, rec.SpaceID, "owner", "local", "session", true); err == nil {
				t.Fatal("cancelled approval must not resolve")
			}
			if _, _, err := orch.executeApprovedPromotion(ctx, approval); err == nil {
				t.Fatal("cancelled approval must not execute")
			}
			var persisted RSIApprovalRecord
			if err := orch.db.Where("id = ?", approval.ID).Take(&persisted).Error; err != nil || persisted.Status != "cancelled" {
				t.Fatalf("approval cancellation was not persisted: %+v %v", persisted, err)
			}
		})
	}
}

func TestRSICampaignCancellationRollsBackApprovalOnStorageFailure(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	runner := orch.CampaignRunner()
	rec, _, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{SpaceID: "space-prod", Objective: "cancel transaction failure", Benefit: .5, Risk: .1, Cost: .1})
	if err != nil {
		t.Fatal(err)
	}
	approval, err := orch.createPendingApproval(ctx, rec.SpaceID, "evolution.promote", "candidate-1", "digest", "promotion", "owner", RSIPendingPromotion{})
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := json.Marshal(map[string]string{"approvalId": approval.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{"status": string(CampaignStatusWaitingApproval), "last_candidate_id": "candidate-1", "checkpoint_json": string(checkpoint)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := orch.db.Exec(`CREATE TRIGGER fail_campaign_cancel BEFORE UPDATE ON rsi_campaigns WHEN NEW.status = 'cancelled' BEGIN SELECT RAISE(ABORT, 'campaign cancel storage failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "cancel"); err == nil || !strings.Contains(err.Error(), "campaign cancel storage failure") {
		t.Fatalf("expected original transaction failure: %v", err)
	}
	var stored RSIApprovalRecord
	if err := orch.db.Where("id = ?", approval.ID).Take(&stored).Error; err != nil || stored.Status != "pending" {
		t.Fatalf("approval revocation must roll back: %+v %v", stored, err)
	}
	if _, err := orch.ResolveApproval(ctx, approval.ID, rec.SpaceID, "owner", "local", "session", true); err != nil {
		t.Fatalf("rolled-back approval must remain usable: %v", err)
	}
}

func TestRSIStatusAndTrialsAreSpaceScoped(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	for _, spec := range []struct{ id, space string }{{"goal-own", "space-prod"}, {"goal-foreign", "space-foreign"}} {
		if _, _, err := orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{ID: spec.id, SpaceID: spec.space, Objective: spec.id, Scope: "space:" + spec.space}); err != nil {
			t.Fatal(err)
		}
		if err := orch.evolutionStore.RecordTrialTrace(ctx, interaction.EvolutionTrialTrace{ID: "trial-" + spec.id, GoalID: spec.id}); err != nil {
			t.Fatal(err)
		}
		if _, err := orch.createPendingApproval(ctx, spec.space, "test", spec.id, "hash", spec.id, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	orch.cycleHistory = []RSICycleRecord{{SpaceID: "space-prod", CycleID: "cycle-own"}, {SpaceID: "space-foreign", CycleID: "cycle-foreign"}, {CycleID: "cycle-unscoped"}}
	orch.reflectionHistory = []RSIReflectionRecord{{ID: "reflection-own", ScopeKey: "space-prod|role|conversation"}, {ID: "reflection-foreign", ScopeKey: "space-foreign|role|conversation"}}
	code, status := doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	encoded := fmt.Sprint(status)
	if code != http.StatusOK || !strings.Contains(encoded, "goal-own") || !strings.Contains(encoded, "cycle-own") || !strings.Contains(encoded, "reflection-own") || strings.Contains(encoded, "foreign") || strings.Contains(encoded, "cycle-unscoped") {
		t.Fatalf("unexpected scoped status: %d %v", code, status)
	}
	code, trials := doRSIJSON(t, router, http.MethodGet, "/api/rsi/trials", nil)
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(trials), "trial-goal-own") || strings.Contains(fmt.Sprint(trials), "foreign") || trials["total"] != float64(1) {
		t.Fatalf("unexpected scoped trials: %d %v", code, trials)
	}
	code, trials = doRSIJSON(t, router, http.MethodGet, "/api/rsi/trials?goalId=goal-foreign", nil)
	if code != http.StatusOK || trials["total"] != float64(0) {
		t.Fatalf("foreign goal must not reveal trials: %d %v", code, trials)
	}
}

func TestRSIPromotionMemoryRequiresBusinessVerification(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	var recorded interaction.ReflectionCandidateSubmitRequest
	orch.SetReflectionSubmitter(func(req interaction.ReflectionCandidateSubmitRequest) error {
		recorded = req
		return nil
	})
	if err := orch.recordCycleTraceAndMemory(context.Background(), interaction.EvolutionCandidate{ID: "candidate"}, RSICycleRecord{CycleID: "cycle", CandidateID: "candidate", TargetKind: "strategy", TargetID: "core.strategy", Promoted: true, EvaluationDigest: "evaluation"}, nil, true); err != nil {
		t.Fatal(err)
	}
	if recorded.Verified || recorded.Status != "hypothesis" {
		t.Fatalf("promotion without a business receipt must remain a hypothesis: %+v", recorded)
	}
}

func TestRSITracePreservesStorageAndMemoryErrors(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	memoryErr := errors.New("memory persistence original failure")
	orch.SetReflectionSubmitter(func(interaction.ReflectionCandidateSubmitRequest) error { return memoryErr })
	rec := RSICycleRecord{CycleID: "duplicate", CandidateID: "candidate", Promoted: true}
	if err := orch.evolutionStore.RecordTrialTrace(context.Background(), interaction.EvolutionTrialTrace{ID: "duplicate-promo"}); err != nil {
		t.Fatal(err)
	}
	err := orch.recordCycleTraceAndMemory(context.Background(), interaction.EvolutionCandidate{ID: "candidate"}, rec, nil, true)
	if !errors.Is(err, memoryErr) || !strings.Contains(err.Error(), "duplicate-promo") {
		t.Fatalf("expected original memory and storage errors, got %v", err)
	}
}

func TestRSICampaignLeaseFencingAndApprovalWait(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	ctx := context.Background()
	rec, _, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{SpaceID: "space-prod", Objective: "test campaign fencing", Benefit: 0.5, Risk: 0.1, Cost: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{"status": string(CampaignStatusRunning), "phase": string(CampaignPhaseBuild), "lease_id": "lease-test", "lease_expires_at": time.Now().Add(time.Minute), "revision": 2}).Error; err != nil {
		t.Fatal(err)
	}
	paused, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "pause")
	if err != nil || paused.Status != string(CampaignStatusUnknown) {
		t.Fatalf("expected unknown after interrupting an active step: %+v %v", paused, err)
	}
	if _, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "resume"); err == nil {
		t.Fatal("unknown work must not be automatically resumed")
	}
	stale := rec
	stale.Revision = 3
	stale.Status = string(CampaignStatusCompleted)
	if err := runner.finishStep(ctx, stale, "lease-test"); err == nil {
		t.Fatal("stale worker must not overwrite interrupted work")
	}
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{"status": string(CampaignStatusWaitingApproval), "phase": string(CampaignPhaseApply)}).Error; err != nil {
		t.Fatal(err)
	}
	orch.autoEvolveEnabled.Store(true)
	result, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil || !result.Deferred || result.Campaign.Status != string(CampaignStatusWaitingApproval) {
		t.Fatalf("pending approval must not be marked completed: %+v %v", result, err)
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

func TestRSICampaignControlCancelsActiveStep(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	ctx := context.Background()
	orch.autoEvolveEnabled.Store(true)
	rec, _, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID:   "space-prod",
		Objective: "cancel active campaign step",
		Benefit:   0.8,
		Risk:      0.1,
		Cost:      0.1,
	})
	if err != nil {
		t.Fatalf("enqueue campaign: %v", err)
	}
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	runner.research = func(stepCtx context.Context, _ RSICampaignRecord) (RSICampaignResearchResult, error) {
		close(entered)
		<-stepCtx.Done()
		close(cancelled)
		return RSICampaignResearchResult{}, stepCtx.Err()
	}
	stepErrCh := make(chan error, 1)
	go func() {
		_, stepErr := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
		stepErrCh <- stepErr
	}()
	<-entered
	ctrlRec, ctrlErr := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "cancel")
	if ctrlErr != nil || ctrlRec.Status != string(CampaignStatusUnknown) {
		t.Fatalf("cancel running campaign failed: rec=%+v err=%v", ctrlRec, ctrlErr)
	}
	<-cancelled
	if stepErr := <-stepErrCh; !errors.Is(stepErr, context.Canceled) {
		t.Fatalf("expected active step cancellation error, got %v", stepErr)
	}
}

func TestRSITraceAtomicRollbackOnSearchError(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	goal, _, err := orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
		OriginType: "user_explicit",
		SpaceID:    "space-prod",
		TargetKind: interaction.EvolutionTargetKindStrategy,
		TargetID:   "core.strategy",
		Objective:  "atomic trace rollback test",
		Scope:      "space:space-prod",
	})
	if err != nil {
		t.Fatalf("create goal: %v", err)
	}
	badSearch := metapolicy.SearchTraceRecord{
		RootID: "bad-search-root",
		GoalID: goal.ID,
		Trace:  metapolicy.SearchTrace{RootID: ""},
	}
	if err := orch.evolutionStore.RecordTrialAndSearchTrace(ctx, interaction.EvolutionTrialTrace{
		ID:          "atomic-trial-should-rollback",
		GoalID:      goal.ID,
		CandidateID: "cand-atomic",
	}, &badSearch); err == nil {
		t.Fatalf("expected invalid search trace error")
	}
	trials, total, err := orch.evolutionStore.ListTrialTraces(ctx, "space-prod", goal.ID, 10, 0)
	if err != nil {
		t.Fatalf("list trial traces: %v", err)
	}
	if total != 0 || len(trials) != 0 {
		t.Fatalf("trial trace must not be persisted when search trace fails: total=%d trials=%+v", total, trials)
	}
}
