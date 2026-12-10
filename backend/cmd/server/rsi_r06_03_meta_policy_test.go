package main

import (
	"context"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/meta"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
)

func r0603Metric(value float64) *float64 {
	return &value
}

func r0603RecordOutcome(t *testing.T, controller *RSIMetaController, parentID, candidateID string, attempt int, costMicro int64, metric *float64, failure string, unexplored ...string) {
	t.Helper()
	if err := controller.RecordSearchOutcomeWithMetric(context.Background(), parentID, candidateID, attempt, costMicro, metric, failure, unexplored...); err != nil {
		t.Fatalf("record outcome %s: %v", candidateID, err)
	}
}

func r0603MockHistory(t *testing.T, controller *RSIMetaController) {
	t.Helper()
	r0603RecordOutcome(t, controller, "meta-root", "cand-hub", 1, 100, nil, "", "cand-x", "cand-y")
	r0603RecordOutcome(t, controller, "cand-hub", "cand-x", 2, 100, r0603Metric(0.95), "")
	r0603RecordOutcome(t, controller, "cand-hub", "cand-y", 3, 500, r0603Metric(0.5), "")
	r0603RecordOutcome(t, controller, "cand-hub", "cand-z", 1, 100, r0603Metric(0.2), "hard_gate_failed")
}

func r0603RankedSelected(t *testing.T, trace metapolicy.SearchTrace, policy metapolicy.MetaPolicy) []string {
	t.Helper()
	plan, err := metapolicy.PlanMetaSearchWithConfig(trace, policy, metapolicy.DefaultMetaSearchConfig())
	if err != nil {
		t.Fatalf("plan meta search: %v", err)
	}
	return metapolicy.RankCandidates([]metapolicy.SearchTrace{trace}, plan.Selected, policy)
}

func r0603SetActivePolicy(t *testing.T, controller *RSIMetaController, patch map[string]int) {
	t.Helper()
	base := metapolicy.DefaultMetaPolicy()
	if controller != nil {
		controller.mu.Lock()
		base = controller.activePolicy.Clone()
		controller.mu.Unlock()
	}
	next, err := metapolicy.ApplyCandidate(base, patch)
	if err != nil {
		t.Fatalf("apply active policy: %v", err)
	}
	controller.mu.Lock()
	controller.activePolicy = next
	controller.mu.Unlock()
}

func r0603PersistTrace(t *testing.T, store *interaction.EvolutionStore, goalID string, trace metapolicy.SearchTrace) {
	t.Helper()
	if err := store.RecordSearchTrace(context.Background(), metapolicy.SearchTraceRecord{RootID: trace.RootID, GoalID: goalID, Trace: trace}); err != nil {
		t.Fatalf("persist search trace: %v", err)
	}
}

func TestRSIR0603MaintenanceProposesAndAppliesAtEqualBudget(t *testing.T) {
	ctx := context.Background()
	o, store := newNextRoundWiringEnv(t)
	mc := o.metaController
	r0603MockHistory(t, mc)

	trace := metapolicy.SearchTrace{RootID: mc.trace.RootID, Nodes: append([]metapolicy.SearchNode(nil), mc.trace.Nodes...)}
	defaultSelected := r0603RankedSelected(t, trace, mc.ActivePolicy())
	if len(defaultSelected) == 0 || defaultSelected[0] != "cand-y" {
		t.Fatalf("默认策略队首应为 cand-y，得到 %v", defaultSelected)
	}

	runner := &RSICampaignRunner{orch: o}
	result, err := runner.MaintainMetaPolicy(ctx)
	if err != nil {
		t.Fatalf("maintain meta policy: %v", err)
	}
	if !result.Applied || result.Proposal == nil || result.Adjudication == nil {
		t.Fatalf("应提议并应用更优策略: %+v", result)
	}
	if result.Adjudication.Verdict != meta.VerdictProven {
		t.Fatalf("裁决应为 PROVEN: %+v", result.Adjudication)
	}
	if result.Adjudication.AdjudicatorID == result.Adjudication.CandidateID {
		t.Fatalf("裁决主体与候选主体不得相同: %+v", result.Adjudication)
	}
	if !result.Proposal.Latest.SameTotalBudget {
		t.Fatal("同预算对照被拒")
	}
	if result.Proposal.Candidate.BudgetValue("max_cost_micro") != metapolicy.DefaultMetaPolicy().BudgetValue("max_cost_micro") {
		t.Fatal("晋升策略改变了总预算")
	}
	active := mc.ActivePolicy()
	if active.PriorityValue("novelty_weight_permille") != 200 {
		t.Fatalf("active policy 应晋升 novelty=200，得到 patch=%v", result.Proposal.Patch)
	}
	candidateSelected := r0603RankedSelected(t, trace, active)
	if len(candidateSelected) == 0 || candidateSelected[0] != "cand-x" {
		t.Fatalf("晋升后队首应为 cand-x，得到 %v", candidateSelected)
	}

	goalID := "goal-r0603"
	if _, _, err := store.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
		ID: goalID, OriginType: "test", SpaceID: "space-prod",
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy",
		Objective: "r0603", Scope: "space:space-prod",
	}); err != nil {
		t.Fatalf("create goal: %v", err)
	}
	r0603PersistTrace(t, store, goalID, trace)
	addNextRoundCandidate(t, store, "cand-x")
	addNextRoundCandidate(t, store, "cand-y")
	plan, err := o.PlanNextRoundCandidates(ctx, goalID, 50)
	if err != nil {
		t.Fatalf("plan next round with active policy: %v", err)
	}
	if len(plan.CandidateIDs) == 0 || plan.CandidateIDs[0] != "cand-x" {
		t.Fatalf("下一轮真实候选顺序必须使用 active policy: %v", plan.CandidateIDs)
	}
	if plan.Decision.PolicyDigest != active.Digest() {
		t.Fatalf("下一轮决策未绑定 active policy: %s vs %s", plan.Decision.PolicyDigest, active.Digest())
	}
	r0603SetActivePolicy(t, mc, map[string]int{"priority.novelty_weight_permille": 300})
	defaultPlan, err := o.PlanNextRoundCandidates(ctx, goalID, 50)
	if err != nil {
		t.Fatalf("plan next round with default policy: %v", err)
	}
	if len(defaultPlan.CandidateIDs) == 0 || defaultPlan.CandidateIDs[0] != "cand-y" {
		t.Fatalf("默认策略下队首应回到 cand-y: %v", defaultPlan.CandidateIDs)
	}
	if strings.Join(plan.CandidateIDs, ",") == strings.Join(defaultPlan.CandidateIDs, ",") {
		t.Fatal("不同元策略产生相同实际候选顺序")
	}
}

func TestRSIR0603NoGainDoesNotPromote(t *testing.T) {
	ctx := context.Background()
	o, _ := newNextRoundWiringEnv(t)
	mc := o.metaController
	metric := 0.5
	r0603RecordOutcome(t, mc, "meta-root", "cand-hub", 1, 100, nil, "", "cand-x", "cand-y")
	r0603RecordOutcome(t, mc, "cand-hub", "cand-x", 1, 100, &metric, "")
	r0603RecordOutcome(t, mc, "cand-hub", "cand-y", 1, 100, &metric, "")

	runner := &RSICampaignRunner{orch: o}
	result, err := runner.MaintainMetaPolicy(ctx)
	if err != nil {
		t.Fatalf("maintain meta policy: %v", err)
	}
	if result.Applied || result.Proposal != nil || result.Adjudication != nil {
		t.Fatalf("无效果不得提议或晋升: %+v", result)
	}
	if mc.ActivePolicy().Digest() != metapolicy.DefaultMetaPolicy().Digest() {
		t.Fatal("无效果不得改变 active policy")
	}
}

func TestRSIR0603DegradationRollsBackAndVetoes(t *testing.T) {
	ctx := context.Background()
	o, _ := newNextRoundWiringEnv(t)
	mc := o.metaController
	r0603MockHistory(t, mc)

	runner := &RSICampaignRunner{orch: o}
	first, err := runner.MaintainMetaPolicy(ctx)
	if err != nil || !first.Applied {
		t.Fatalf("首次维护应晋升: %+v err=%v", first, err)
	}
	promoted := mc.ActivePolicy().Digest()

	worse := 0.0
	r0603RecordOutcome(t, mc, "cand-hub", "cand-worse", 1, 100, &worse, "")
	second, err := runner.MaintainMetaPolicy(ctx)
	if err != nil {
		t.Fatalf("劣化维护: %v", err)
	}
	if !second.RolledBack {
		t.Fatalf("劣化应触发回退: %+v", second)
	}
	if second.Vetoed == "" {
		t.Fatal("回退必须留痕被否决策略")
	}
	if mc.ActivePolicy().Digest() != metapolicy.DefaultMetaPolicy().Digest() {
		t.Fatalf("回退后应恢复基线策略: %s", mc.ActivePolicy().Digest())
	}
	if snap := mc.Snapshot(); snap.RollbacksCount != 1 {
		t.Fatalf("回退计数错误: %d", snap.RollbacksCount)
	}

	third, err := runner.MaintainMetaPolicy(ctx)
	if err != nil {
		t.Fatalf("三次维护: %v", err)
	}
	if third.Applied || third.RolledBack || third.Vetoed != promoted {
		t.Fatalf("被否决策略不得再次晋升: %+v", third)
	}
}

func TestRSIR0603SchedulerTickRunsMetaMaintenance(t *testing.T) {
	ctx := context.Background()
	o, _ := newNextRoundWiringEnv(t)
	mc := o.metaController
	r0603MockHistory(t, mc)
	runner := &RSICampaignRunner{orch: o, db: o.db}
	o.campaignRunner = runner
	o.autoEvolveEnabled.Store(true)

	scheduler := NewRSIEvolutionScheduler(o)
	if err := scheduler.tick(ctx); err != nil {
		t.Fatalf("scheduler tick: %v", err)
	}
	if mc.ActivePolicy().PriorityValue("novelty_weight_permille") != 200 {
		t.Fatalf("调度 tick 应完成元策略维护，得到 %s", mc.ActivePolicy().Digest())
	}
}
