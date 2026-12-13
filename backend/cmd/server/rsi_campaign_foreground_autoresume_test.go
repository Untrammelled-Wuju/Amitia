package main

import (
	"context"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

func TestRSICampaignForegroundYieldAutoResumesAfterRelease(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	runner.leaseDuration = 5 * time.Second
	rec := newSchedulerTestCampaign(t, runner, "space-yield-autoresume", "foreground yield auto resume")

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
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("research did not start")
	}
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
	if stored.Status != string(CampaignStatusPaused) || stored.Attempt != 1 {
		t.Fatalf("yielded research must pause in place without extra attempt: %+v", stored)
	}

	runner.ReleaseForeground()
	scheduler := NewRSIEvolutionScheduler(orch)
	orch.autoEvolveEnabled.Store(false)
	if err := scheduler.tickWork(context.Background(), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	resumed := loadSchedulerCampaign(t, orch, rec.ID)
	if resumed.Status != string(CampaignStatusQueued) || resumed.Attempt != 1 || resumed.LastError != "" {
		t.Fatalf("foreground-yielded campaign must auto-resume without consuming budget: %+v", resumed)
	}

	userPaused, created, err := runner.EnqueueOpportunitySignal(context.Background(), RSIOpportunitySignal{
		SpaceID: "space-yield-autoresume", Objective: "user pause must stay paused", Benefit: .7, Risk: .1, Cost: .1,
	})
	if err != nil || !created {
		t.Fatalf("enqueue user-paused campaign: created=%t err=%v", created, err)
	}
	if _, err := runner.ControlCampaign(context.Background(), userPaused.ID, userPaused.SpaceID, "pause"); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.tickWork(context.Background(), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if got := loadSchedulerCampaign(t, orch, userPaused.ID); got.Status != string(CampaignStatusPaused) {
		t.Fatalf("user pause must not be auto-resumed: %+v", got)
	}

	setSchedulerResearchFixture(orch)
	orch.autoEvolveEnabled.Store(true)
	if err := scheduler.tickWork(context.Background(), func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	advanced := loadSchedulerCampaign(t, orch, rec.ID)
	if advanced.Phase != string(CampaignPhaseBuild) || advanced.Attempt != 2 {
		t.Fatalf("auto-resumed campaign must advance exactly once more: %+v", advanced)
	}
	if got := loadSchedulerCampaign(t, orch, userPaused.ID); got.Status != string(CampaignStatusPaused) {
		t.Fatalf("user pause must remain paused during later ticks: %+v", got)
	}
}
