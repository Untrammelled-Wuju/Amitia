package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

func TestRSIR02LongResearchRenewsLeaseWithoutReplay(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	runner.leaseDuration = 60 * time.Millisecond
	rec := newSchedulerTestCampaign(t, runner, "space-r02-renew", "long research renewal")

	started := time.Now().UTC()
	var maxSeen time.Time
	runner.research = func(ctx context.Context, _ RSICampaignRecord) (RSICampaignResearchResult, error) {
		deadline := time.Now().Add(320 * time.Millisecond)
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return RSICampaignResearchResult{}, ctx.Err()
			case <-time.After(10 * time.Millisecond):
			}
			stored := loadSchedulerCampaign(t, orch, rec.ID)
			if stored.LeaseExpiresAt.After(maxSeen) {
				maxSeen = stored.LeaseExpiresAt
			}
		}
		return testResearchResult(rec)
	}

	result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	if err != nil {
		t.Fatalf("long research step: %v", err)
	}
	if result.Campaign.Attempt != 1 || result.Campaign.Status != string(CampaignStatusQueued) || result.Campaign.Phase != string(CampaignPhaseBuild) {
		t.Fatalf("long research must complete once into build: %+v", result.Campaign)
	}
	if result.Campaign.LeaseID != "" || result.Campaign.LeaseOwner != "" {
		t.Fatalf("completed step must release lease: %+v", result.Campaign)
	}
	if !maxSeen.After(started.Add(120 * time.Millisecond)) {
		t.Fatalf("heartbeat did not renew lease during long research: maxSeen=%s started=%s", maxSeen, started)
	}
	queued, err := runner.ListQueuedCampaigns(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, item := range queued {
		if item.ID == rec.ID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("completed campaign must be queued exactly once, got %d", count)
	}
}

func TestRSIR02HeartbeatStopsStepWhenRenewalFails(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	runner.leaseDuration = 60 * time.Millisecond
	rec := newSchedulerTestCampaign(t, runner, "space-r02-heartbeat", "heartbeat fencing")

	entered := make(chan struct{})
	returned := make(chan error, 1)
	runner.research = func(ctx context.Context, _ RSICampaignRecord) (RSICampaignResearchResult, error) {
		close(entered)
		<-ctx.Done()
		return RSICampaignResearchResult{}, ctx.Err()
	}
	go func() {
		_, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
		returned <- err
	}()
	<-entered

	// 模拟租约被其他进程回收：状态已变，续租 CAS 必须影响 0 行并中止步骤。
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).
		Updates(map[string]any{"status": string(CampaignStatusUnknown), "lease_id": ""}).Error; err != nil {
		t.Fatalf("simulate lease loss: %v", err)
	}
	select {
	case err := <-returned:
		if err == nil || !errors.Is(err, errCampaignLeaseLost) {
			t.Fatalf("step must abort with lease-lost cause, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("step kept running after lease renewal stopped matching")
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusUnknown) || stored.LeaseID != "" {
		t.Fatalf("lost lease must settle unknown without lease: %+v", stored)
	}
}

func TestRSIR02ForegroundYieldPausesSlowResearchAndResumesSafely(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	runner.leaseDuration = 5 * time.Second
	rec := newSchedulerTestCampaign(t, runner, "space-r02-yield", "foreground yield probe")

	entered := make(chan struct{})
	returned := make(chan struct {
		result RSICampaignStepResult
		err    error
	}, 1)
	runner.research = func(ctx context.Context, _ RSICampaignRecord) (RSICampaignResearchResult, error) {
		close(entered)
		<-ctx.Done()
		return RSICampaignResearchResult{}, ctx.Err()
	}
	go func() {
		result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
		returned <- struct {
			result RSICampaignStepResult
			err    error
		}{result, err}
	}()
	<-entered
	runner.PreemptForeground(task_runtime.ForegroundReasonYields)
	select {
	case done := <-returned:
		if done.err != nil {
			t.Fatalf("cooperative foreground yield must not be reported as failure: %v", done.err)
		}
		if !done.result.Deferred || done.result.DeferCode != "foreground_priority_yield" {
			t.Fatalf("expected foreground yield defer, got %+v", done.result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("research did not yield to foreground")
	}

	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusPaused) || stored.Phase != string(CampaignPhaseResearch) {
		t.Fatalf("interrupted research must pause in place: %+v", stored)
	}
	if stored.LeaseID != "" || stored.LeaseOwner != "" || stored.ConsecutiveFailures != 0 {
		t.Fatalf("paused campaign must release lease and not count failure: %+v", stored)
	}
	if !strings.Contains(stored.LastError, errCampaignForegroundYield.Error()) {
		t.Fatalf("paused campaign must record yield reason: %+v", stored)
	}

	blocked, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	if err != nil || !blocked.Deferred || blocked.DeferCode != "foreground_priority_yield" {
		t.Fatalf("closed gate must block new work: %+v err=%v", blocked, err)
	}
	if again := loadSchedulerCampaign(t, orch, rec.ID); again.Attempt != 1 {
		t.Fatalf("blocked attempt must not consume budget: %+v", again)
	}

	runner.ReleaseForeground()
	resumed, err := runner.ControlCampaign(context.Background(), rec.ID, rec.SpaceID, "resume")
	if err != nil || resumed.Status != string(CampaignStatusQueued) || resumed.LastError != "" {
		t.Fatalf("resume must requeue and clear yield error: %+v err=%v", resumed, err)
	}
	runner.research = func(ctx context.Context, rec RSICampaignRecord) (RSICampaignResearchResult, error) {
		if err := ctx.Err(); err != nil {
			return RSICampaignResearchResult{}, err
		}
		return testResearchResult(rec)
	}
	advanced, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	if err != nil || advanced.Campaign.Phase != string(CampaignPhaseBuild) || advanced.Campaign.Attempt != 2 {
		t.Fatalf("resumed research must advance exactly once: %+v err=%v", advanced.Campaign, err)
	}
}

func TestRSIR02UninterruptibleApplyEffectLandsUnknown(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	const hash = "sha256:r02-apply-interrupt"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget, string(CampaignStatusAppliedUnverified))

	verifyEntered := make(chan struct{})
	runner.verifyBusiness = func(ctx context.Context, _ RSICampaignRecord, _ RSIApplicationVerification) (string, error) {
		close(verifyEntered)
		// 故意不返回取消错误：即使观察到让路也继续产出业务回执，模拟不可中断的副作用。
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
		return "business-receipt", nil
	}
	orch.autoEvolveEnabled.Store(true)

	returned := make(chan struct {
		result RSICampaignStepResult
		err    error
	}, 1)
	go func() {
		result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
		returned <- struct {
			result RSICampaignStepResult
			err    error
		}{result, err}
	}()
	<-verifyEntered
	runner.PreemptForeground(task_runtime.ForegroundReasonYields)

	select {
	case done := <-returned:
		if done.err == nil || !errors.Is(done.err, errCampaignForegroundYield) {
			t.Fatalf("uninterruptible apply must report foreground yield, got %+v err=%v", done.result, done.err)
		}
		if done.result.Campaign.Status != string(CampaignStatusUnknown) {
			t.Fatalf("ignored preemption must not be treated as success: %+v", done.result.Campaign)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("apply step did not settle after ignored preemption")
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusUnknown) || strings.Contains(stored.CheckpointJSON, `"verified":true`) {
		t.Fatalf("unverified apply effect must stay unknown: %+v checkpoint=%s", stored, stored.CheckpointJSON)
	}
	goal, err := orch.evolutionStore.GetGoal(context.Background(), rec.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	if goal.Status == "promoted" || goal.Status == "completed" {
		t.Fatalf("unverified apply must not finalize goal: %+v", goal)
	}
}

func TestRSIR02ConcurrentTicksKeepSingleLeaseOwner(t *testing.T) {
	t.Run("throttled tick", func(t *testing.T) {
		_, orch, _ := setupTestRSIEvalRouter(t)
		setSchedulerResearchFixture(orch)
		runner := orch.CampaignRunner()
		orch.autoEvolveEnabled.Store(true)
		rec := newSchedulerTestCampaign(t, runner, "space-r02-concurrent", "concurrent throttled tick")
		scheduler := NewRSIEvolutionScheduler(orch)
		var wg sync.WaitGroup
		for index := 0; index < 8; index++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := scheduler.Tick(context.Background(), nil); err != nil {
					t.Errorf("tick: %v", err)
				}
			}()
		}
		wg.Wait()
		stored := loadSchedulerCampaign(t, orch, rec.ID)
		if stored.Attempt != 1 || stored.Status != string(CampaignStatusQueued) || stored.Phase != string(CampaignPhaseBuild) {
			t.Fatalf("throttled ticks must step once: %+v", stored)
		}
	})

	t.Run("contended steps", func(t *testing.T) {
		_, orch, _ := setupTestRSIEvalRouter(t)
		runner := orch.CampaignRunner()
		entered := make(chan struct{})
		proceed := make(chan struct{})
		var enteredOnce sync.Once
		runner.research = func(ctx context.Context, rec RSICampaignRecord) (RSICampaignResearchResult, error) {
			enteredOnce.Do(func() { close(entered) })
			select {
			case <-proceed:
			case <-ctx.Done():
				return RSICampaignResearchResult{}, ctx.Err()
			}
			return testResearchResult(rec)
		}
		orch.autoEvolveEnabled.Store(true)
		rec := newSchedulerTestCampaign(t, runner, "space-r02-contended", "concurrent contended steps")
		results := make(chan RSICampaignStepResult, 8)
		var wg sync.WaitGroup
		for index := 0; index < 8; index++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				result, _ := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
				results <- result
			}()
		}
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("no contender claimed the campaign")
		}
		deferred := 0
		deadline := time.After(3 * time.Second)
		for deferred < 7 {
			select {
			case result := <-results:
				if !result.Deferred {
					t.Fatalf("non-winner must be fenced by lease CAS: %+v", result)
				}
				deferred++
			case <-deadline:
				t.Fatalf("expected 7 losing contenders, got %d", deferred)
			}
		}
		close(proceed)
		winner, ok := <-results
		if !ok || winner.Deferred {
			t.Fatalf("expected exactly one lease owner, got %+v", winner)
		}
		wg.Wait()
		stored := loadSchedulerCampaign(t, orch, rec.ID)
		if stored.Attempt != 1 || stored.Status != string(CampaignStatusQueued) || stored.Phase != string(CampaignPhaseBuild) {
			t.Fatalf("CAS must fence duplicate step execution: %+v", stored)
		}
		if stored.LeaseID != "" || stored.LeaseOwner != "" {
			t.Fatalf("settled step must release lease ownership: %+v", stored)
		}
	})
}

func TestRSIR02RecoverExpiredLeasesUsesSimulatedClockAndClearsOwnership(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	ctx := context.Background()

	expiring := newSchedulerTestCampaign(t, runner, "space-r02-recover", "simulated clock expiry")
	futureLease := time.Now().UTC().Add(time.Hour)
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", expiring.ID).Updates(map[string]any{
		"status":           string(CampaignStatusRunning),
		"lease_id":         "lease-sim-future",
		"lease_owner":      "other-worker",
		"lease_expires_at": futureLease,
		"revision":         expiring.Revision + 1,
	}).Error; err != nil {
		t.Fatalf("seed future lease: %v", err)
	}
	recovered, err := runner.RecoverExpiredLeases(ctx, futureLease.Add(time.Minute))
	if err != nil || recovered != 1 {
		t.Fatalf("simulated clock must expire future lease: recovered=%d err=%v", recovered, err)
	}
	stored := loadSchedulerCampaign(t, orch, expiring.ID)
	if stored.Status != string(CampaignStatusUnknown) || stored.LeaseID != "" || stored.LeaseOwner != "" {
		t.Fatalf("expired lease must settle unknown and drop ownership: %+v", stored)
	}
	if !strings.Contains(stored.LastError, "lease expired") {
		t.Fatalf("expired lease must record reconciliation reason: %+v", stored)
	}
	if again, err := runner.RecoverExpiredLeases(ctx, futureLease.Add(2*time.Minute)); err != nil || again != 0 {
		t.Fatalf("recovery must be idempotent: recovered=%d err=%v", again, err)
	}
	deferred, err := runner.StepCampaign(ctx, expiring.ID, expiring.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	if err != nil || !deferred.Deferred || deferred.Campaign.Status != string(CampaignStatusUnknown) {
		t.Fatalf("unknown campaign must not replay: %+v err=%v", deferred, err)
	}

	expired := newSchedulerTestCampaign(t, runner, "space-r02-recover", "real past expiry")
	past := time.Now().UTC().Add(-time.Minute)
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", expired.ID).Updates(map[string]any{
		"status":           string(CampaignStatusRunning),
		"lease_id":         "lease-past",
		"lease_owner":      "crashed-worker",
		"lease_expires_at": past,
	}).Error; err != nil {
		t.Fatalf("seed past lease: %v", err)
	}
	recovered, err = runner.RecoverExpiredLeases(ctx, time.Now().UTC())
	if err != nil || recovered != 1 {
		t.Fatalf("past lease must be recovered: recovered=%d err=%v", recovered, err)
	}
	if got := loadSchedulerCampaign(t, orch, expired.ID); got.Status != string(CampaignStatusUnknown) || got.LeaseOwner != "" {
		t.Fatalf("past lease recovery mismatch: %+v", got)
	}
}

func TestRSIR02CancelActiveStepReleasesLeaseAndRejectsWriteback(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	ctx := context.Background()
	rec := newSchedulerTestCampaign(t, runner, "space-r02-cancel", "cancel active step lease cleanup")

	entered := make(chan struct{})
	returned := make(chan error, 1)
	runner.research = func(stepCtx context.Context, _ RSICampaignRecord) (RSICampaignResearchResult, error) {
		close(entered)
		<-stepCtx.Done()
		return RSICampaignResearchResult{}, stepCtx.Err()
	}
	go func() {
		_, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
		returned <- err
	}()
	<-entered
	cancelled, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "cancel")
	if err != nil {
		t.Fatalf("cancel active step: %v", err)
	}
	if cancelled.Status != string(CampaignStatusUnknown) || cancelled.LeaseID != "" || cancelled.LeaseOwner != "" {
		t.Fatalf("cancel must settle unknown and clear lease ownership: %+v", cancelled)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.LeaseID != "" || stored.LeaseOwner != "" {
		t.Fatalf("cancelled row must not keep lease fields: %+v", stored)
	}
	select {
	case err := <-returned:
		if err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("active step must observe cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("active step did not stop after cancel")
	}
	final := loadSchedulerCampaign(t, orch, rec.ID)
	if final.Status != string(CampaignStatusUnknown) {
		t.Fatalf("finishStep must not overwrite cancelled state: %+v", final)
	}
}
