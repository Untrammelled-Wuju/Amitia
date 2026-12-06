package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

func TestRSIEvolutionResearchFailurePreservesUnknownState(t *testing.T) {
	for _, mode := range []string{"error", "empty", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			_, orch, _ := setupTestRSIEvalRouter(t)
			runner := orch.CampaignRunner()
			rec := newSchedulerTestCampaign(t, runner, "space-prod", "research failure "+mode)
			original := errors.New("research provider original failure")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			runner.research = func(_ context.Context, rec RSICampaignRecord) (RSICampaignResearchResult, error) {
				switch mode {
				case "error":
					return RSICampaignResearchResult{}, original
				case "cancelled":
					cancel()
					return testResearchResult(rec)
				default:
					return RSICampaignResearchResult{}, nil
				}
			}
			result, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
			if err == nil || (mode == "error" && !errors.Is(err, original)) || (mode == "cancelled" && !errors.Is(err, context.Canceled)) {
				t.Fatalf("original failure not returned: result=%+v err=%v", result, err)
			}
			got := loadSchedulerCampaign(t, orch, rec.ID)
			if got.Status != string(CampaignStatusUnknown) || got.Phase != string(CampaignPhaseResearch) || got.LeaseID != "" || got.ConsecutiveFailures != 1 || got.LastError != err.Error() {
				t.Fatalf("failure not persisted as unknown: %+v err=%v", got, err)
			}
			if _, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true}); err != nil {
				t.Fatalf("unknown campaign should not be replayed: %v", err)
			}
			if replay := loadSchedulerCampaign(t, orch, rec.ID); replay.Attempt != 1 {
				t.Fatalf("unknown campaign replayed: %+v", replay)
			}
		})
	}
}

func newSchedulerTestCampaign(t *testing.T, runner *RSICampaignRunner, spaceID, objective string) RSICampaignRecord {
	t.Helper()
	rec, created, err := runner.EnqueueOpportunitySignal(context.Background(), RSIOpportunitySignal{
		SpaceID:     spaceID,
		TargetKind:  "strategy",
		TargetID:    "core.strategy",
		Objective:   objective,
		SignalRefs:  []string{"err-scheduler-" + objective},
		Benefit:     0.85,
		Risk:        0.15,
		Cost:        0.20,
		MaxAttempts: 3,
	})
	if err != nil || !created {
		t.Fatalf("enqueue scheduler test campaign: created=%t err=%v", created, err)
	}
	return rec
}

func setSchedulerResearchFixture(orch *rsiOrchestrator) {
	orch.CampaignRunner().research = func(ctx context.Context, rec RSICampaignRecord) (RSICampaignResearchResult, error) {
		if err := ctx.Err(); err != nil {
			return RSICampaignResearchResult{}, err
		}
		return testResearchResult(rec)
	}
}

func loadSchedulerCampaign(t *testing.T, orch *rsiOrchestrator, id string) RSICampaignRecord {
	t.Helper()
	var got RSICampaignRecord
	if err := orch.db.Where("id = ?", id).Take(&got).Error; err != nil {
		t.Fatalf("load campaign %s: %v", id, err)
	}
	return got
}

func TestRSIEvolutionSchedulerDisabledDoesNotStep(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	if runner == nil {
		t.Fatal("expected campaign runner initialized")
	}
	rec := newSchedulerTestCampaign(t, runner, "space-prod", "improve semantic ranking margin")

	NewRSIEvolutionScheduler(orch).tick(context.Background())

	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Status != string(CampaignStatusQueued) || got.Attempt != 0 || got.LeaseID != "" || got.Phase != string(CampaignPhaseResearch) {
		t.Fatalf("disabled auto evolve must leave campaign untouched: %+v", got)
	}
}

func TestRSIEvolutionSchedulerDoesNotTreatPlanAsResearch(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "research needs evidence")
	orch.autoEvolveEnabled.Store(true)
	NewRSIEvolutionScheduler(orch).tick(context.Background())
	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Attempt != 1 || got.Phase != string(CampaignPhaseBuild) || !strings.Contains(string(got.CheckpointJSON), "research") {
		t.Fatalf("campaign must be advanced by the real research executor with an evidence digest: %+v", got)
	}
}

func TestRSIEvolutionSchedulerYieldsToForeground(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setSchedulerResearchFixture(orch)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "foreground priority")
	orch.autoEvolveEnabled.Store(true)
	scheduler := NewRSIEvolutionScheduler(orch)
	if err := scheduler.tickWork(context.Background(), func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Status != string(CampaignStatusQueued) || got.Attempt != 0 {
		t.Fatalf("foreground work must prevent campaign start: %+v", got)
	}
}

func TestRSIEvolutionSchedulerUsesContinuityWorkerTick(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setSchedulerResearchFixture(orch)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "worker tick integration")
	port := setupMeshLocalDataPort(t)
	db := port.services.KernelContainer.DeviceRegistry.Database()
	engine := business.NewEngine(coordination.NewService(db), port, continuityTestModel{})
	scheduler := NewRSIEvolutionScheduler(orch)
	engine.SetContinuityWork(scheduler.Tick)
	orch.autoEvolveEnabled.Store(true)
	if err := engine.TickContinuity(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Phase != string(CampaignPhaseBuild) || got.Attempt != 1 {
		t.Fatalf("continuity tick did not run registered research fixture: %+v", got)
	}
	if err := engine.TickContinuity(t.Context()); err != nil {
		t.Fatal(err)
	}
	got = loadSchedulerCampaign(t, orch, rec.ID)
	if got.Attempt != 1 {
		t.Fatalf("repeated worker tick must respect interval: %+v", got)
	}
}

func TestRSIEvolutionSchedulerStopsStartingAfterDisable(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	first := newSchedulerTestCampaign(t, runner, "space-prod", "disable first")
	second := newSchedulerTestCampaign(t, runner, "space-prod", "disable second")
	runner.research = func(_ context.Context, rec RSICampaignRecord) (RSICampaignResearchResult, error) {
		orch.autoEvolveEnabled.Store(false)
		return testResearchResult(rec)
	}
	orch.autoEvolveEnabled.Store(true)
	if err := NewRSIEvolutionScheduler(orch).tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := loadSchedulerCampaign(t, orch, first.ID)
	b := loadSchedulerCampaign(t, orch, second.ID)
	if a.Attempt+b.Attempt != 1 {
		t.Fatalf("disabling must prevent a second task from starting: %+v %+v", a, b)
	}
}

func TestRSIEvolutionSchedulerAdvancesQueuedGoalCampaign(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setSchedulerResearchFixture(orch)
	runner := orch.CampaignRunner()
	rec := newSchedulerTestCampaign(t, runner, "space-prod", "improve memory recall precision")
	orch.autoEvolveEnabled.Store(true)

	NewRSIEvolutionScheduler(orch).tick(context.Background())

	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Phase != string(CampaignPhaseBuild) || got.Status != string(CampaignStatusQueued) || got.Attempt != 1 {
		t.Fatalf("queued campaign must advance through research into build: %+v", got)
	}
	if !strings.Contains(got.CheckpointJSON, "research") {
		t.Fatalf("expected test research digest in checkpoint: %s", got.CheckpointJSON)
	}
	queued, err := runner.ListQueuedCampaigns(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	foundQueued := false
	for _, item := range queued {
		if item.ID != rec.ID {
			continue
		}
		foundQueued = true
		if item.Phase != string(CampaignPhaseBuild) {
			t.Fatalf("queued campaign must have completed research: %+v", item)
		}
	}
	if !foundQueued {
		t.Fatalf("expected advanced campaign to stay queued for the build phase")
	}
}

func TestRSIEvolutionSchedulerRecoversExpiredLeases(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	rec := newSchedulerTestCampaign(t, runner, "space-prod", "harden prompt injection defenses")
	past := time.Now().UTC().Add(-time.Minute)
	res := orch.db.Model(&RSICampaignRecord{}).Where("id = ? AND revision = ?", rec.ID, rec.Revision).Updates(map[string]any{
		"status":           string(CampaignStatusRunning),
		"lease_id":         "lease-stale",
		"lease_owner":      "test-owner",
		"lease_expires_at": past,
		"revision":         rec.Revision + 1,
		"updated_at":       past,
	})
	if res.Error != nil || res.RowsAffected != 1 {
		t.Fatalf("seed stale lease: rows=%d err=%v", res.RowsAffected, res.Error)
	}

	NewRSIEvolutionScheduler(orch).tick(context.Background())

	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Status != string(CampaignStatusUnknown) || got.LeaseID != "" || got.Phase != string(CampaignPhaseResearch) {
		t.Fatalf("expired research lease must remain unknown without replay: %+v", got)
	}
}

func TestRSIEvolutionSchedulerDoesNotStarveAppliedVerification(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	runner := orch.CampaignRunner()
	for index := 0; index < defaultEvolutionSchedulerBatch+1; index++ {
		newSchedulerTestCampaign(t, runner, "space-prod", fmt.Sprintf("waiting research %d", index))
	}
	const hash = "sha256:scheduled-verification"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget, string(CampaignStatusAppliedUnverified))
	orch.autoEvolveEnabled.Store(true)
	if err := NewRSIEvolutionScheduler(orch).tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Status != string(CampaignStatusCompleted) {
		t.Fatalf("unavailable research must not starve applied verification: %+v", got)
	}
}

func TestRSIEvolutionSchedulerProcessesMultipleQueuedCampaigns(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setSchedulerResearchFixture(orch)
	runner := orch.CampaignRunner()
	first := newSchedulerTestCampaign(t, runner, "space-prod", "first scheduler objective")
	second := newSchedulerTestCampaign(t, runner, "space-prod", "second scheduler objective")
	orch.autoEvolveEnabled.Store(true)

	NewRSIEvolutionScheduler(orch).tick(context.Background())

	for _, rec := range []RSICampaignRecord{first, second} {
		got := loadSchedulerCampaign(t, orch, rec.ID)
		if got.Phase != string(CampaignPhaseBuild) || got.Attempt != 1 {
			t.Fatalf("campaign %s must be advanced: %+v", rec.ID, got)
		}
	}
}

func TestRSIEvolutionSchedulerListQueuedValidatesLimit(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	if _, err := runner.ListQueuedCampaigns(context.Background(), 0); err == nil {
		t.Fatal("expected invalid limit rejection")
	}
	if _, err := runner.ListQueuedCampaigns(context.Background(), maxEvolutionSchedulerBatch+1); err == nil {
		t.Fatal("expected oversize limit rejection")
	}
}
