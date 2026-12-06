package policy

import (
	"strings"
	"testing"
)

func p06Policy(t *testing.T, patch map[string]int) MetaPolicy {
	t.Helper()
	policy, err := ApplyCandidate(DefaultMetaPolicy(), patch)
	if err != nil {
		t.Fatalf("构造元策略失败: %v", err)
	}
	return policy
}

func TestP06NextRoundPolicyChangesCandidateOrder(t *testing.T) {
	history := []SearchTrace{
		{
			RootID: "past-root",
			Nodes: []SearchNode{
				{ID: "past-root", Attempt: 1, Order: 1, CostMicro: 10},
				{ID: "cand-z", ParentID: "past-root", Attempt: 1, Order: 2, ObservedCostMicro: p06Int64(100)},
				{ID: "cand-a", ParentID: "past-root", Attempt: 1, Order: 3, ObservedCostMicro: p06Int64(500)},
			},
		},
		{
			RootID: "current-root",
			Nodes: []SearchNode{
				{ID: "current-root", Attempt: 1, Order: 1, CostMicro: 10, Unexplored: []string{"cand-a", "cand-z"}},
			},
		},
	}
	planner := NewSearchNextRoundPlanner()

	defaultDecision, err := planner.PlanNextRound(history, DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("默认策略决策失败: %v", err)
	}
	if strings.Join(defaultDecision.CandidateIDs, ",") != "cand-z,cand-a" {
		t.Fatalf("固定历史下默认策略顺序错误: %v", defaultDecision.CandidateIDs)
	}
	if defaultDecision.CandidateCount != 2 || defaultDecision.PolicyDigest != DefaultMetaPolicy().Digest() {
		t.Fatalf("结构化决策字段错误: %+v", defaultDecision)
	}
	if defaultDecision.Budget.TotalMicro != 500000 || defaultDecision.Budget.PerCandidateMicro != 40000 {
		t.Fatalf("预算分配错误: %+v", defaultDecision.Budget)
	}

	cheapFirst := p06Policy(t, map[string]int{"priority.cost_weight_permille": 900})
	cheapDecision, err := planner.PlanNextRound(history, cheapFirst)
	if err != nil {
		t.Fatalf("高成本权重决策失败: %v", err)
	}
	if strings.Join(cheapDecision.CandidateIDs, ",") != "cand-z,cand-a" {
		t.Fatalf("高成本权重顺序错误: %v", cheapDecision.CandidateIDs)
	}
	if cheapDecision.Digest == defaultDecision.Digest {
		t.Fatalf("不同策略产生相同决策摘要")
	}

	noCostWeight := p06Policy(t, map[string]int{"priority.cost_weight_permille": 0})
	noCostDecision, err := planner.PlanNextRound(history, noCostWeight)
	if err != nil {
		t.Fatalf("零成本权重决策失败: %v", err)
	}
	if strings.Join(noCostDecision.CandidateIDs, ",") != "cand-a,cand-z" {
		t.Fatalf("策略未改变下一轮候选顺序: %v", noCostDecision.CandidateIDs)
	}
	if noCostDecision.Digest == defaultDecision.Digest {
		t.Fatalf("策略选择未进入决策摘要")
	}
}

func TestP06NextRoundUnknownCostIsNotFree(t *testing.T) {
	nodes := []SearchNode{
		{ID: "past-root", Attempt: 1, Order: 1, CostMicro: 10},
		{ID: "cand-zero", ParentID: "past-root", Attempt: 1, Order: 2, ObservedCostMicro: p06Int64(0)},
		{ID: "cand-unknown", ParentID: "past-root", Attempt: 1, Order: 3, CostUnknown: true},
	}
	average, ok := knownCostAverage(nodes[1:])
	if !ok || average != 0 {
		t.Fatalf("未知成本参与了均值: avg=%d ok=%t", average, ok)
	}
	onlyUnknown := []SearchNode{{ID: "u", Attempt: 1, Order: 1, CostUnknown: true}}
	if _, ok := knownCostAverage(onlyUnknown); ok {
		t.Fatal("全部未知时不应给出均值")
	}

	history := []SearchTrace{
		{RootID: "past-root", Nodes: nodes},
		{
			RootID: "current-root",
			Nodes: []SearchNode{
				{ID: "current-root", Attempt: 1, Order: 1, CostMicro: 10, Unexplored: []string{"cand-unknown", "cand-zero"}},
			},
		},
	}
	planner := NewSearchNextRoundPlanner()
	decision, err := planner.PlanNextRound(history, p06Policy(t, map[string]int{"priority.cost_weight_permille": 0}))
	if err != nil {
		t.Fatalf("未知成本决策失败: %v", err)
	}
	if strings.Join(decision.CandidateIDs, ",") != "cand-zero,cand-unknown" {
		t.Fatalf("未知成本被当作免费或排序未区分: %v", decision.CandidateIDs)
	}

	unknownReport, err := ReplayTrace(history[0], DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("未知成本回放失败: %v", err)
	}
	if unknownReport.UnknownCostNodes != 1 || unknownReport.TotalCostMicro != 10 {
		t.Fatalf("未知成本被计入总成本: unknown=%d total=%d", unknownReport.UnknownCostNodes, unknownReport.TotalCostMicro)
	}
	if unknownReport.Steps[2].CostKnown {
		t.Fatal("未知成本节点被标记为已知")
	}
	zeroTrace := SearchTrace{
		RootID: "past-root",
		Nodes: []SearchNode{
			{ID: "past-root", Attempt: 1, Order: 1, CostMicro: 10},
			{ID: "cand-zero", ParentID: "past-root", Attempt: 1, Order: 2, ObservedCostMicro: p06Int64(0)},
			{ID: "cand-unknown", ParentID: "past-root", Attempt: 1, Order: 3, ObservedCostMicro: p06Int64(0)},
		},
	}
	zeroReport, err := ReplayTrace(zeroTrace, DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("真实零成本回放失败: %v", err)
	}
	if zeroReport.UnknownCostNodes != 0 || !zeroReport.Steps[2].CostKnown {
		t.Fatalf("真实零成本未被区分: unknown=%d known=%t", zeroReport.UnknownCostNodes, zeroReport.Steps[2].CostKnown)
	}
	if zeroReport.Digest == unknownReport.Digest {
		t.Fatal("未知成本与真实零成本回放摘要相同")
	}
}

func TestP06NextRoundPrunesFailedBranches(t *testing.T) {
	history := []SearchTrace{
		{
			RootID: "past-root",
			Nodes: []SearchNode{
				{ID: "past-root", Attempt: 1, Order: 1, CostMicro: 10},
				{ID: "cand-dead", ParentID: "past-root", Attempt: 1, Order: 2, FailureReason: "hard_gate_failed: raw error", CostMicro: 10},
				{ID: "cand-live", ParentID: "past-root", Attempt: 1, Order: 3, ObservedCostMicro: p06Int64(10)},
			},
		},
		{
			RootID: "current-root",
			Nodes: []SearchNode{
				{ID: "current-root", Attempt: 1, Order: 1, CostMicro: 10, Unexplored: []string{"cand-dead", "cand-live"}},
			},
		},
	}
	current := history[len(history)-1]
	rawPlan, err := PlanMetaSearch(current, DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("搜索器结构计划失败: %v", err)
	}
	if strings.Join(rawPlan.Selected, ",") != "cand-dead,cand-live" {
		t.Fatalf("前置计划未包含待剪枝候选: %v", rawPlan.Selected)
	}
	planner := NewSearchNextRoundPlanner()
	decision, err := planner.PlanNextRound(history, DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("剪枝决策失败: %v", err)
	}
	if strings.Join(decision.CandidateIDs, ",") != "cand-live" {
		t.Fatalf("失败分支未被搜索器剪枝: %v", decision.CandidateIDs)
	}
	if decision.CandidateCount != 1 {
		t.Fatalf("剪枝后候选数量错误: %d", decision.CandidateCount)
	}
}

func TestP06NextRoundBudgetAndBeamFollowPolicy(t *testing.T) {
	history := []SearchTrace{
		{RootID: "past-root", Nodes: []SearchNode{
			{ID: "past-root", Attempt: 1, Order: 1, CostMicro: 10},
			{ID: "cand-a", ParentID: "past-root", Attempt: 1, Order: 2, ObservedCostMicro: p06Int64(100)},
			{ID: "cand-b", ParentID: "past-root", Attempt: 1, Order: 3, ObservedCostMicro: p06Int64(200)},
			{ID: "cand-c", ParentID: "past-root", Attempt: 1, Order: 4, ObservedCostMicro: p06Int64(300)},
		}},
		{RootID: "current-root", Nodes: []SearchNode{
			{ID: "current-root", Attempt: 1, Order: 1, CostMicro: 10, Unexplored: []string{"cand-a", "cand-b", "cand-c"}},
		}},
	}
	planner := NewSearchNextRoundPlanner()
	decision, err := planner.PlanNextRound(history, p06Policy(t, map[string]int{"selection.beam_width": 2}))
	if err != nil {
		t.Fatalf("束宽决策失败: %v", err)
	}
	if len(decision.CandidateIDs) != 2 || decision.CandidateCount != 2 {
		t.Fatalf("束宽未限制候选数量: %v", decision.CandidateIDs)
	}
	if strings.Join(decision.CandidateIDs, ",") != "cand-a,cand-b" {
		t.Fatalf("按成本排序的候选顺序错误: %v", decision.CandidateIDs)
	}
	if decision.Budget.PerCandidateMicro != 40000 {
		t.Fatalf("单候选预算上限错误: %d", decision.Budget.PerCandidateMicro)
	}
}

func TestP06NextRoundRejectsBadInput(t *testing.T) {
	planner := NewSearchNextRoundPlanner()
	if _, err := planner.PlanNextRound(nil, DefaultMetaPolicy()); err == nil {
		t.Fatal("空历史应被拒绝")
	}
	invalid := DefaultMetaPolicy()
	invalid.Selection.Values["beam_width"] = 0
	if _, err := planner.PlanNextRound([]SearchTrace{p06Trace("root")}, invalid); err == nil {
		t.Fatal("非法元策略应被拒绝")
	}
	broken := p06Trace("root")
	broken.Nodes[1].ParentID = "missing-parent"
	if _, err := planner.PlanNextRound([]SearchTrace{broken}, DefaultMetaPolicy()); err == nil {
		t.Fatal("损坏历史应被拒绝")
	}
}
