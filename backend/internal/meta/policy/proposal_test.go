package policy

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/meta"
)

func proposalTrace() SearchTrace {
	good := 0.95
	bad := 0.5
	failed := 0.2
	return SearchTrace{
		RootID: "meta-root",
		Nodes: []SearchNode{
			{ID: "meta-root", Attempt: 1, Order: 1, CostMicro: 100},
			{ID: "cand-hub", ParentID: "meta-root", Attempt: 1, Order: 2, CostMicro: 100, Unexplored: []string{"cand-x", "cand-y"}},
			{ID: "cand-x", ParentID: "cand-hub", Attempt: 2, Order: 3, CostMicro: 100, OutcomeMetric: &good},
			{ID: "cand-y", ParentID: "cand-hub", Attempt: 3, Order: 4, CostMicro: 500, OutcomeMetric: &bad},
			{ID: "cand-z", ParentID: "cand-hub", Attempt: 1, Order: 5, CostMicro: 100, OutcomeMetric: &failed, FailureReason: "hard_gate_failed"},
		},
	}
}

func TestProposalCompareSameBudgetSelectsBetterHead(t *testing.T) {
	trace := proposalTrace()
	if err := trace.Validate(); err != nil {
		t.Fatalf("trace invalid: %v", err)
	}
	baseline := DefaultMetaPolicy()
	candidate, err := ApplyCandidate(baseline, map[string]int{"priority.novelty_weight_permille": 200})
	if err != nil {
		t.Fatalf("apply candidate: %v", err)
	}
	comparison, err := ComparePolicyReplay(trace, baseline, candidate)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if !comparison.SameTotalBudget {
		t.Fatal("同总预算对照被误判为不公平")
	}
	if comparison.BaselineSelected[0] != "cand-y" || comparison.CandidateSelected[0] != "cand-x" {
		t.Fatalf("队首选择未按优先级权重改变: baseline=%v candidate=%v", comparison.BaselineSelected, comparison.CandidateSelected)
	}
	if !comparison.SelectionChanged || comparison.Verdict != meta.VerdictProven {
		t.Fatalf("更优队首应判 PROVEN: changed=%t verdict=%s reason=%s", comparison.SelectionChanged, comparison.Verdict, comparison.Reason)
	}
	if comparison.CandidateScore-comparison.BaselineScore <= proposalGainEpsilon {
		t.Fatalf("候选分数未高于基线: base=%.6f cand=%.6f", comparison.BaselineScore, comparison.CandidateScore)
	}
	if comparison.FailureDelta != 0 || comparison.CostDelta != 0 {
		t.Fatalf("同预算对照出现失败/成本回归: failure=%d cost=%d", comparison.FailureDelta, comparison.CostDelta)
	}
	if !strings.HasPrefix(comparison.Digest, PolicyProposalPrefix) {
		t.Fatalf("对照摘要前缀错误: %s", comparison.Digest)
	}
	again, err := ComparePolicyReplay(trace, baseline, candidate)
	if err != nil || again.Digest != comparison.Digest {
		t.Fatalf("对照摘要不稳定: %v", err)
	}
}

func TestProposalRejectsDifferentTotalBudget(t *testing.T) {
	trace := proposalTrace()
	baseline := DefaultMetaPolicy()
	candidate, err := ApplyCandidate(baseline, map[string]int{"budget.max_cost_micro": 600000})
	if err != nil {
		t.Fatalf("apply candidate: %v", err)
	}
	if _, err := ComparePolicyReplay(trace, baseline, candidate); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("不同总预算必须拒绝: %v", err)
	}
	candidates, err := ProposePolicyCandidates(trace, baseline)
	if err != nil {
		t.Fatalf("propose candidates: %v", err)
	}
	if len(candidates) == 0 {
		t.Fatal("应有候选产生")
	}
	for _, candidate := range candidates {
		if candidate.BudgetValue("max_cost_micro") != baseline.BudgetValue("max_cost_micro") {
			t.Fatalf("候选改变了总预算: %d", candidate.BudgetValue("max_cost_micro"))
		}
		if err := candidate.Validate(); err != nil {
			t.Fatalf("候选非法: %v", err)
		}
		group, _ := candidate.Group(SectionPriority)
		for key, bound := range group.Bounds {
			value := group.Values[key]
			if value > bound.HardCap {
				t.Fatalf("候选越过硬上限 %s=%d cap=%d", key, value, bound.HardCap)
			}
		}
	}
}

func flatProposalTrace() SearchTrace {
	metric := 0.5
	return SearchTrace{
		RootID: "meta-root",
		Nodes: []SearchNode{
			{ID: "meta-root", Attempt: 1, Order: 1, CostMicro: 100},
			{ID: "cand-hub", ParentID: "meta-root", Attempt: 1, Order: 2, CostMicro: 100, Unexplored: []string{"cand-x", "cand-y"}},
			{ID: "cand-x", ParentID: "cand-hub", Attempt: 1, Order: 3, CostMicro: 100, OutcomeMetric: &metric},
			{ID: "cand-y", ParentID: "cand-hub", Attempt: 1, Order: 4, CostMicro: 100, OutcomeMetric: &metric},
		},
	}
}

func TestProposalNoGainReturnsNil(t *testing.T) {
	trace := flatProposalTrace()
	baseline := DefaultMetaPolicy()
	same := baseline.Clone()
	comparison, err := ComparePolicyReplay(trace, baseline, same)
	if err != nil {
		t.Fatalf("compare identical: %v", err)
	}
	if comparison.Verdict != meta.VerdictNoGain || comparison.SelectionChanged {
		t.Fatalf("相同策略必须无增益: verdict=%s changed=%t", comparison.Verdict, comparison.SelectionChanged)
	}
	proposal, err := SelectProposalFromHistory([]SearchTrace{trace}, baseline)
	if err != nil {
		t.Fatalf("select proposal: %v", err)
	}
	if proposal != nil {
		t.Fatalf("无增益不得提议: %+v", proposal)
	}
}

func TestProposalMissingMetricsDoesNotClaimGain(t *testing.T) {
	trace := proposalTrace()
	trace.Nodes[2].OutcomeMetric = nil
	trace.Nodes[3].OutcomeMetric = nil
	trace.Nodes[4].OutcomeMetric = nil
	baseline := DefaultMetaPolicy()
	candidate, err := ApplyCandidate(baseline, map[string]int{"priority.novelty_weight_permille": 200})
	if err != nil {
		t.Fatalf("apply candidate: %v", err)
	}
	comparison, err := ComparePolicyReplay(trace, baseline, candidate)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if comparison.ScoreAvailable || comparison.Verdict == meta.VerdictProven {
		t.Fatalf("缺少结果指标不得声称提升: available=%t verdict=%s", comparison.ScoreAvailable, comparison.Verdict)
	}
	proposal, err := SelectProposalFromHistory([]SearchTrace{trace}, baseline)
	if err != nil {
		t.Fatalf("select proposal: %v", err)
	}
	if proposal != nil {
		t.Fatalf("证据不足不得提议: %+v", proposal)
	}
}

func TestProposalRegressionRejected(t *testing.T) {
	trace := proposalTrace()
	extra := 0.1
	trace.Nodes = append(trace.Nodes, SearchNode{ID: "cand-w", ParentID: "cand-hub", Attempt: 1, Order: 6, CostMicro: 100, OutcomeMetric: &extra})
	baseline, err := ApplyCandidate(DefaultMetaPolicy(), map[string]int{"budget.max_expansions": 4})
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	candidate := DefaultMetaPolicy()
	comparison, err := ComparePolicyReplay(trace, baseline, candidate)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if comparison.CostDelta <= 0 {
		t.Fatalf("放宽扩展上限应增加回放成本: %d", comparison.CostDelta)
	}
	if comparison.Verdict != meta.VerdictNotProven {
		t.Fatalf("成本回归必须 NOT_PROVEN: %s reason=%s", comparison.Verdict, comparison.Reason)
	}
}

func TestProposalSelectsBestCandidateAcrossHistory(t *testing.T) {
	trace := proposalTrace()
	second := proposalTrace()
	second.RootID = "meta-root-2"
	second.Nodes[0].ID = "meta-root-2"
	for index := range second.Nodes {
		if index > 0 {
			second.Nodes[index].ParentID = "meta-root-2"
		}
	}
	baseline := DefaultMetaPolicy()
	proposal, err := SelectProposalFromHistory([]SearchTrace{trace, second}, baseline)
	if err != nil {
		t.Fatalf("select proposal: %v", err)
	}
	if proposal == nil {
		t.Fatal("应有更优候选被选中")
	}
	if proposal.Candidate.PriorityValue("novelty_weight_permille") != 200 {
		t.Fatalf("应选择 novelty=200，得到 patch=%v", proposal.Patch)
	}
	if proposal.Gain <= proposalGainEpsilon || proposal.CandidateScore <= proposal.BaselineScore {
		t.Fatalf("提议增益不显著: gain=%.6f base=%.6f cand=%.6f", proposal.Gain, proposal.BaselineScore, proposal.CandidateScore)
	}
	if proposal.Verdict != meta.VerdictProven {
		t.Fatalf("提议结论错误: %s", proposal.Verdict)
	}
	if len(proposal.TraceDigests) != 2 {
		t.Fatalf("提议未绑定全部轨迹: %v", proposal.TraceDigests)
	}
	patched, err := ApplyCandidate(baseline, proposal.Patch)
	if err != nil {
		t.Fatalf("重放补丁失败: %v", err)
	}
	if patched.Digest() != proposal.Candidate.Digest() {
		t.Fatalf("补丁与候选不一致: %v vs %s", proposal.Patch, proposal.Candidate.Digest())
	}
	if math.IsNaN(proposal.Gain) || math.IsInf(proposal.Gain, 0) {
		t.Fatalf("增益非有限值: %v", proposal.Gain)
	}
}

func TestProposalClampsWithinBounds(t *testing.T) {
	trace := proposalTrace()
	baseline, err := ApplyCandidate(DefaultMetaPolicy(), map[string]int{
		"selection.beam_width":          1,
		"priority.cost_weight_permille": 900,
		"early_stop.max_failures":       8,
	})
	if err != nil {
		t.Fatalf("baseline: %v", err)
	}
	candidates, err := ProposePolicyCandidates(trace, baseline)
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	for _, candidate := range candidates {
		if err := candidate.Validate(); err != nil {
			t.Fatalf("边界候选非法: %v", err)
		}
		if candidate.SelectionValue("beam_width") < 1 || candidate.PriorityValue("cost_weight_permille") < 0 || candidate.EarlyStopValue("max_failures") < 1 {
			t.Fatalf("候选越界: %+v", candidate)
		}
	}
}
