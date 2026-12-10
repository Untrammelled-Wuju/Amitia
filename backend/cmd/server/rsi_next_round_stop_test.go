package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/interaction"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
)

// newNextRoundStopCampaign 建立一个可推进到 build 阶段的真实 campaign，并注入
// 记录型 builder 与 Mock Meta planner 钩子。返回的 campaign 已停在 build 阶段，
// 下一次 StepCampaign 会消费 nextRoundPlanHook 给出的决策。
func newNextRoundStopCampaign(t *testing.T) (*rsiOrchestrator, *RSICampaignRunner, *recordingNextRoundBuilder, RSICampaignRecord) {
	t.Helper()
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	setSchedulerResearchFixture(orch)
	orch.autoEvolveEnabled.Store(true)
	runner := orch.CampaignRunner()
	if runner == nil {
		t.Fatal("expected campaign runner initialized")
	}
	recorder := &recordingNextRoundBuilder{kind: interaction.EvolutionTargetKindStrategy}
	orch.evolutionBuilderForKind = func(kind string, _ *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error) {
		if kind != interaction.EvolutionTargetKindStrategy {
			t.Fatalf("unexpected builder kind %q", kind)
		}
		return recorder, nil
	}
	rec, created, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID:     "space-prod",
		TargetKind:  interaction.EvolutionTargetKindStrategy,
		TargetID:    interaction.ToolRankingStrategyTarget,
		Objective:   "meta stop scheduling test",
		SignalRefs:  []string{"stop-evidence"},
		Benefit:     0.85,
		Risk:        0.15,
		Cost:        0.20,
		MaxAttempts: 3,
	})
	if err != nil || !created {
		t.Fatalf("enqueue campaign: created=%t err=%v", created, err)
	}
	step, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil || step.Campaign.Phase != string(CampaignPhaseBuild) {
		t.Fatalf("expected research to reach build phase: %+v err=%v", step, err)
	}
	return orch, runner, recorder, loadSchedulerCampaign(t, orch, rec.ID)
}

func mockNextRoundPlan(t *testing.T, orch *rsiOrchestrator, reason string, candidateIDs []string) {
	t.Helper()
	orch.nextRoundPlanHook = func(_ context.Context, _ string) (interaction.EvolutionNextRoundPlan, error) {
		return interaction.EvolutionNextRoundPlan{
			Decision: metapolicy.NextRoundDecision{
				PolicyDigest:   "meta-policy:test",
				StopReason:     reason,
				CandidateIDs:   candidateIDs,
				CandidateCount: len(candidateIDs),
			},
			CandidateIDs:          candidateIDs,
			TotalCostMicro:        1000,
			PerCandidateCostMicro: 1000,
			MaxExpansions:         2,
		}, nil
	}
}

func TestRSINextRoundStopSuppressesExecutionAndConverges(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name       string
		reason     string
		candidates []string
		wantClass  interaction.NextRoundStopClass
		wantStatus RSICampaignStatus
	}{
		{"预算停止", metapolicy.PlanStopNodeBudget, []string{"cand-a"}, interaction.NextRoundStopClassBudget, CampaignStatusPaused},
		{"重复失败停止", metapolicy.PlanStopFailure, []string{"cand-a"}, interaction.NextRoundStopClassFailure, CampaignStatusFailed},
		{"目标已满足停止", metapolicy.PlanStopComplete, nil, interaction.NextRoundStopClassComplete, CampaignStatusPaused},
		{"无候选停止", "", nil, interaction.NextRoundStopClassNoCandidate, CampaignStatusPaused},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			orch, runner, recorder, rec := newNextRoundStopCampaign(t)
			mockNextRoundPlan(t, orch, testCase.reason, testCase.candidates)

			result, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
			if testCase.wantStatus == CampaignStatusFailed {
				if err == nil || !strings.Contains(err.Error(), string(testCase.wantClass)) {
					t.Fatalf("failure stop must surface original reason: %v", err)
				}
			} else if err != nil {
				t.Fatalf("clean meta stop must not report unknown failure: %v", err)
			}
			if recorder.calls != 0 {
				t.Fatalf("meta stop must not invoke executor/builder, calls=%d", recorder.calls)
			}
			if result.Campaign.Status != string(testCase.wantStatus) {
				t.Fatalf("status = %q want %q", result.Campaign.Status, testCase.wantStatus)
			}
			if result.Campaign.LastError == "" || !strings.Contains(result.Campaign.LastError, testCase.reason) {
				t.Fatalf("stop reason must be visible: %q", result.Campaign.LastError)
			}
			if result.Campaign.NextRoundStop == nil || result.Campaign.NextRoundStop.Class != testCase.wantClass {
				t.Fatalf("stop classification mismatch: %+v", result.Campaign.NextRoundStop)
			}
			queued, queueErr := runner.ListQueuedCampaigns(ctx, 10)
			if queueErr != nil {
				t.Fatalf("list queued campaigns: %v", queueErr)
			}
			for _, item := range queued {
				if item.ID == rec.ID {
					t.Fatalf("stopped campaign must not be scheduled again: %+v", item)
				}
			}
			projected, _, listErr := runner.ListCampaigns(ctx, rec.SpaceID, 10, 0)
			if listErr != nil {
				t.Fatalf("list campaigns: %v", listErr)
			}
			var found bool
			for _, item := range projected {
				if item.ID != rec.ID {
					continue
				}
				found = true
				if item.NextRoundStop == nil || item.NextRoundStop.Class != testCase.wantClass {
					t.Fatalf("UI projection missing stop reason: %+v", item.NextRoundStop)
				}
			}
			if !found {
				t.Fatalf("campaign %s missing from list projection", rec.ID)
			}
		})
	}
}

func TestRSINextRoundContinueStillBuilds(t *testing.T) {
	ctx := context.Background()
	orch, runner, recorder, rec := newNextRoundStopCampaign(t)
	mockNextRoundPlan(t, orch, metapolicy.PlanStopComplete, []string{"cand-a"})

	// 记录型 builder 不落地真实产物，执行器会在构建后按既有 integrity 规则报错；
	// 本例只断言继续决策确实触发了执行器调用。
	_, _ = runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if recorder.calls != 1 {
		t.Fatalf("continue plan must execute exactly one selected candidate, calls=%d", recorder.calls)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.NextRoundStop != nil && stored.NextRoundStop.Stopping() {
		t.Fatalf("continuing campaign must not record a stop: %+v", stored.NextRoundStop)
	}
}

func TestRSINextRoundStopRecoversAfterReauthorization(t *testing.T) {
	ctx := context.Background()
	orch, runner, recorder, rec := newNextRoundStopCampaign(t)
	mockNextRoundPlan(t, orch, metapolicy.PlanStopNodeBudget, []string{"cand-a"})

	stopped, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil || stopped.Campaign.Status != string(CampaignStatusPaused) {
		t.Fatalf("expected budget stop pause: %+v err=%v", stopped, err)
	}
	if recorder.calls != 0 {
		t.Fatalf("stop must not build, calls=%d", recorder.calls)
	}

	resumed, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "resume")
	if err != nil || resumed.Status != string(CampaignStatusQueued) {
		t.Fatalf("resume must requeue paused campaign: %+v err=%v", resumed, err)
	}
	projected, _, err := runner.ListCampaigns(ctx, rec.SpaceID, 10, 0)
	if err != nil {
		t.Fatalf("list campaigns: %v", err)
	}
	for _, item := range projected {
		if item.ID == rec.ID && item.NextRoundStop != nil {
			t.Fatalf("resume must clear stale stop reason: %+v", item.NextRoundStop)
		}
	}

	mockNextRoundPlan(t, orch, metapolicy.PlanStopComplete, []string{"cand-a"})
	_, _ = runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if recorder.calls != 1 {
		t.Fatalf("recovery must invoke executor once, calls=%d", recorder.calls)
	}
}

func TestRSINextRoundFailureStopRecoversViaRetry(t *testing.T) {
	ctx := context.Background()
	orch, runner, recorder, rec := newNextRoundStopCampaign(t)
	mockNextRoundPlan(t, orch, metapolicy.PlanStopFailure, []string{"cand-a"})

	stopped, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err == nil || stopped.Campaign.Status != string(CampaignStatusFailed) {
		t.Fatalf("expected failure stop: %+v err=%v", stopped, err)
	}
	retried, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
	if err != nil || retried.Status != string(CampaignStatusQueued) {
		t.Fatalf("retry must requeue failed campaign: %+v err=%v", retried, err)
	}
	mockNextRoundPlan(t, orch, metapolicy.PlanStopComplete, []string{"cand-a"})
	_, _ = runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if recorder.calls != 1 {
		t.Fatalf("retry recovery must invoke executor once, calls=%d", recorder.calls)
	}
}

func TestRSINextRoundPlannerErrorIsNotStop(t *testing.T) {
	ctx := context.Background()
	orch, runner, recorder, rec := newNextRoundStopCampaign(t)
	orch.nextRoundPlanHook = func(_ context.Context, _ string) (interaction.EvolutionNextRoundPlan, error) {
		return interaction.EvolutionNextRoundPlan{}, errors.New("planner unavailable")
	}
	if _, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{}); err == nil {
		t.Fatal("planner error must surface as before")
	}
	if recorder.calls != 1 {
		t.Fatalf("planner error must preserve legacy build path, calls=%d", recorder.calls)
	}
}
