package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	coreeval "github.com/u-ai/backend/internal/evaluation"
	"github.com/u-ai/backend/internal/interaction"
)

const budgetTestSpace = "space-budget"

func budgetTargetScope(targetID string) interaction.BudgetScope {
	return interaction.BudgetScope{Kind: interaction.BudgetScopeTarget, Key: "strategy\x00" + targetID}
}

func budgetUserScope(approver string) interaction.BudgetScope {
	return interaction.BudgetScope{Kind: interaction.BudgetScopeUser, Key: budgetTestSpace + "\x00" + approver}
}

func budgetCycleRequest(targetID, objective string) RSIEvolutionCycleRequest {
	return RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       targetID,
		Objective:      objective,
		SourceRevision: "budget-" + objective,
		Explicit:       true,
		SpaceID:        budgetTestSpace,
		ApproverID:     "operator-budget",
		ApproverType:   "user",
	}
}

func budgetFailingPredictions() []coreeval.Prediction {
	return []coreeval.Prediction{
		{CaseID: "holdout-1", Ranked: []string{"wrong-1"}},
		{CaseID: "holdout-2", Ranked: []string{"wrong-2"}},
	}
}

func budgetAccountUsed(t *testing.T, orch *rsiOrchestrator, scope interaction.BudgetScope) interaction.EvolutionBudgetAccount {
	t.Helper()
	account, ok := orch.EvolutionBudgetAccount(scope)
	if !ok {
		t.Fatalf("budget account missing: %+v", scope)
	}
	return account
}

func TestRSIBudgetConcurrentReserveNeverExceedsTargetLimit(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-budget-concurrent.db")
	_, orch := newTestRSIRouter(openTestRSIDB(t, dbPath))
	const targetLimit = 3
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy"), targetLimit); err != nil {
		t.Fatalf("set target limit: %v", err)
	}
	const contenders = 8
	var wg sync.WaitGroup
	errs := make(chan error, contenders)
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			req := budgetCycleRequest("core.strategy", fmt.Sprintf("concurrent-%d", index))
			req.Predictions = budgetFailingPredictions()
			_, cycleErr := orch.RunEvolutionCycle(context.Background(), req)
			errs <- cycleErr
		}(i)
	}
	wg.Wait()
	close(errs)
	budgetRejections := 0
	completed := 0
	for cycleErr := range errs {
		switch {
		case cycleErr == nil:
			t.Fatalf("failing holdout predictions must not promote")
		case errors.Is(cycleErr, interaction.ErrEvolutionBudget):
			budgetRejections++
		default:
			completed++
		}
	}
	if budgetRejections != contenders-targetLimit || completed != targetLimit {
		t.Fatalf("admission mismatch: completed=%d rejected=%d", completed, budgetRejections)
	}
	account := budgetAccountUsed(t, orch, budgetTargetScope("core.strategy"))
	if account.Used != targetLimit || account.Reserved != 0 {
		t.Fatalf("target accounting exceeded limit: %+v", account)
	}
}

func TestRSIBudgetMultiGoalIsolation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-budget-isolation.db")
	_, orch := newTestRSIRouter(openTestRSIDB(t, dbPath))
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy.a"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy.b"), 5); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy.a", "goal-a")); err != nil {
		t.Fatalf("first goal must pass: %v", err)
	}
	if _, secondErr := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy.a", "goal-a-second")); !errors.Is(secondErr, interaction.ErrEvolutionBudget) {
		t.Fatalf("exhausted goal must be rejected: %v", secondErr)
	}
	if _, otherErr := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy.b", "goal-b")); otherErr != nil {
		t.Fatalf("other goal must not be drained by sibling: %v", otherErr)
	}
	accountA := budgetAccountUsed(t, orch, budgetTargetScope("core.strategy.a"))
	accountB := budgetAccountUsed(t, orch, budgetTargetScope("core.strategy.b"))
	if accountA.Used != 1 || accountB.Used != 1 {
		t.Fatalf("per-goal usage mismatch: a=%+v b=%+v", accountA, accountB)
	}
}

func TestRSIBudgetUnknownCostBlocksInsteadOfTreatingAsFree(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-budget-unknown.db")
	_, orch := newTestRSIRouter(openTestRSIDB(t, dbPath))
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy", "unknown-cost")); err != nil {
		t.Fatalf("first cycle must pass: %v", err)
	}
	account := budgetAccountUsed(t, orch, budgetTargetScope("core.strategy"))
	if account.Used != 1 || account.Unknown != 1 || !account.Exhausted() {
		t.Fatalf("unmeasured cost must consume budget conservatively: %+v", account)
	}
	if _, err := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy", "unknown-cost-next")); !errors.Is(err, interaction.ErrEvolutionBudget) {
		t.Fatalf("unknown cost must not leave budget available: %v", err)
	}
}

func TestRSIBudgetSimulatedUsageIsChargeable(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-budget-simusage.db")
	_, orch := newTestRSIRouter(openTestRSIDB(t, dbPath))
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy"), 3); err != nil {
		t.Fatal(err)
	}
	first := budgetCycleRequest("core.strategy", "sim-usage-1")
	first.BudgetCostUnits = 2
	if _, err := orch.RunEvolutionCycle(context.Background(), first); err != nil {
		t.Fatalf("simulated usage within limit must pass: %v", err)
	}
	account := budgetAccountUsed(t, orch, budgetTargetScope("core.strategy"))
	if account.Used != 2 || account.Unknown != 0 {
		t.Fatalf("simulated known usage mismatch: %+v", account)
	}
	second := budgetCycleRequest("core.strategy", "sim-usage-2")
	second.BudgetCostUnits = 2
	if _, err := orch.RunEvolutionCycle(context.Background(), second); !errors.Is(err, interaction.ErrEvolutionBudget) {
		t.Fatalf("simulated usage beyond remaining must be rejected: %v", err)
	}
	if account = budgetAccountUsed(t, orch, budgetTargetScope("core.strategy")); account.Used != 2 || account.Reserved != 0 {
		t.Fatalf("rejected simulated usage must not leak reservation: %+v", account)
	}
}

func TestRSIBudgetCancelSignalReleasesReservation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-budget-cancel.db")
	_, orch := newTestRSIRouter(openTestRSIDB(t, dbPath))
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy"), 5); err != nil {
		t.Fatal(err)
	}
	req := budgetCycleRequest("core.strategy", "cancel-release")
	req.StopSignal = "cancel"
	req.BudgetCostUnits = 3
	rec, err := orch.RunEvolutionCycle(context.Background(), req)
	if err == nil {
		t.Fatal("cancel signal must stop the cycle")
	}
	account := budgetAccountUsed(t, orch, budgetTargetScope("core.strategy"))
	if account.Used != 0 || account.Reserved != 0 {
		t.Fatalf("cancelled cycle must release reservation: %+v", account)
	}
	state := orch.budgetLedger.State()
	found := false
	for _, reservation := range state.Reservations {
		if reservation.ID == "budget:"+rec.CycleID {
			found = true
			if reservation.State != interaction.BudgetReservationReleased {
				t.Fatalf("reservation not released: %+v", reservation)
			}
		}
	}
	if !found {
		t.Fatalf("reservation %s missing from ledger state", rec.CycleID)
	}
}

func TestRSIBudgetUserLimitUpdateUnblocksWithoutDrainingOtherGoals(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-budget-user-limit.db")
	_, orch := newTestRSIRouter(openTestRSIDB(t, dbPath))
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetUserScope("operator-budget"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy.a", "user-first")); err != nil {
		t.Fatalf("first user cycle must pass: %v", err)
	}
	if _, blockedErr := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy.b", "user-second")); !errors.Is(blockedErr, interaction.ErrEvolutionBudget) {
		t.Fatalf("user cap must block additional cycles: %v", blockedErr)
	}
	account, err := orch.UpdateEvolutionBudgetLimit(budgetUserScope("operator-budget"), 2)
	if err != nil {
		t.Fatalf("raise user limit: %v", err)
	}
	if account.Available() != 1 {
		t.Fatalf("raised user limit not effective: %+v", account)
	}
	if _, err := orch.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy.b", "user-second")); err != nil {
		t.Fatalf("raised user limit must unblock: %v", err)
	}
	userAccount := budgetAccountUsed(t, orch, budgetUserScope("operator-budget"))
	if userAccount.Used != 2 {
		t.Fatalf("user usage mismatch: %+v", userAccount)
	}
}

func TestRSIBudgetRestartRestoresUsageAndReleasesOrphanReservation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-budget-restart.db")
	_, orch := newTestRSIRouter(openTestRSIDB(t, dbPath))
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy"), 2); err != nil {
		t.Fatal(err)
	}
	first := budgetCycleRequest("core.strategy", "restart-first")
	first.BudgetCostUnits = 1
	if _, err := orch.RunEvolutionCycle(context.Background(), first); err != nil {
		t.Fatalf("first restart cycle: %v", err)
	}
	orphanReq := budgetCycleRequest("core.strategy", "restart-orphan")
	orphanID, err := orch.reserveEvolutionBudget("cycle-orphan", budgetTestSpace, "strategy", "core.strategy", orphanReq.Objective, orphanReq.ApproverID, orphanReq, 1)
	if err != nil {
		t.Fatalf("create orphan reservation: %v", err)
	}
	_, restarted := newTestRSIRouter(openTestRSIDB(t, dbPath))
	account := budgetAccountUsed(t, restarted, budgetTargetScope("core.strategy"))
	if account.Used != 1 || account.Reserved != 0 {
		t.Fatalf("restart must keep usage and drop stale reservation: %+v", account)
	}
	state := restarted.budgetLedger.State()
	found := false
	for _, reservation := range state.Reservations {
		if reservation.ID == orphanID {
			found = true
			if reservation.State != interaction.BudgetReservationReleased {
				t.Fatalf("orphan reservation must be reconciled as released: %+v", reservation)
			}
		}
	}
	if !found {
		t.Fatalf("orphan reservation missing after restart: %s", orphanID)
	}

	second := budgetCycleRequest("core.strategy", "restart-second")
	second.BudgetCostUnits = 1
	if _, err := restarted.RunEvolutionCycle(context.Background(), second); err != nil {
		t.Fatalf("second restart cycle must consume persisted headroom: %v", err)
	}
	if _, err := restarted.RunEvolutionCycle(context.Background(), budgetCycleRequest("core.strategy", "restart-third")); !errors.Is(err, interaction.ErrEvolutionBudget) {
		t.Fatalf("persisted budget must stay exhausted across restart: %v", err)
	}
}

func TestRSIBudgetExhaustionPausesCampaignUntilLimitRaised(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	orch.EnableSimulationFixtures()
	runner := orch.CampaignRunner()
	setSchedulerResearchFixture(orch)
	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy"), 1); err != nil {
		t.Fatal(err)
	}
	spend := budgetCycleRequest("core.strategy", "campaign-budget-spend")
	spend.Predictions = budgetFailingPredictions()
	if _, err := orch.RunEvolutionCycle(context.Background(), spend); err == nil {
		t.Fatal("expected failing-gate spend cycle to report gate failure")
	}
	account := budgetAccountUsed(t, orch, budgetTargetScope("core.strategy"))
	if account.Used != 1 || !account.Exhausted() {
		t.Fatalf("campaign budget not exhausted: %+v", account)
	}

	rec := newSchedulerTestCampaign(t, runner, "space-prod", "budget exhaustion pause")
	result, err := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	if err != nil {
		t.Fatalf("research step before budgeted build: %v", err)
	}
	if result.Campaign.Phase != string(CampaignPhaseBuild) {
		t.Fatalf("research did not advance to build: %+v", result.Campaign)
	}
	paused, stepErr := runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	if stepErr == nil || !errors.Is(stepErr, interaction.ErrEvolutionBudget) {
		t.Fatalf("budget exhaustion must surface budget cause: %+v err=%v", paused, stepErr)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusPaused) || stored.ConsecutiveFailures != 0 {
		t.Fatalf("budget exhaustion must pause without failure counter: %+v", stored)
	}

	if _, err := orch.UpdateEvolutionBudgetLimit(budgetTargetScope("core.strategy"), 2); err != nil {
		t.Fatalf("raise campaign budget: %v", err)
	}
	resumed, err := runner.ControlCampaign(context.Background(), rec.ID, rec.SpaceID, "resume")
	if err != nil || resumed.Status != string(CampaignStatusQueued) {
		t.Fatalf("resume after raising limit must requeue: %+v err=%v", resumed, err)
	}
}
