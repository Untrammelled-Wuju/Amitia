package policy

import (
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/meta"
)

func TestP06TraceValidatesNewFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*SearchTrace)
	}{
		{"候选策略标识空白", func(trace *SearchTrace) { trace.Nodes[1].CandidatePolicyID = " policy-a " }},
		{"父版本空白", func(trace *SearchTrace) { trace.Nodes[1].ParentVersion = " rev-1 " }},
		{"候选数量为负", func(trace *SearchTrace) { trace.Nodes[1].CandidateCount = -1 }},
		{"预算分配为空键", func(trace *SearchTrace) {
			trace.Nodes[1].BudgetAllocation = map[string]int64{"  ": 1}
		}},
		{"预算分配为负", func(trace *SearchTrace) {
			trace.Nodes[1].BudgetAllocation = map[string]int64{"max_cost_micro": -1}
		}},
		{"未知成本携带观测值", func(trace *SearchTrace) {
			trace.Nodes[2].ObservedCostMicro = p06Int64(10)
		}},
		{"未知成本保留 legacy 成本", func(trace *SearchTrace) { trace.Nodes[2].CostMicro = 10 }},
		{"观测成本为负", func(trace *SearchTrace) {
			trace.Nodes[1].ObservedCostMicro = p06Int64(-1)
		}},
	}
	for _, testCase := range cases {
		trace := p06Trace("root-case")
		testCase.mutate(&trace)
		if err := trace.Validate(); !errors.Is(err, meta.ErrMetaInput) {
			t.Fatalf("%s 应返回输入错误: %v", testCase.name, err)
		}
	}
}

func TestP06TraceDigestCarriesRealTraceFields(t *testing.T) {
	base := p06Trace("root-digest")
	first := base.TraceDigest()

	changed := p06Trace("root-digest")
	changed.Nodes[1].CandidatePolicyID = "policy-changed"
	if changed.TraceDigest() == first {
		t.Fatal("候选策略标识未进入轨迹摘要")
	}
	changed = p06Trace("root-digest")
	changed.Nodes[1].ParentVersion = "rev-2"
	if changed.TraceDigest() == first {
		t.Fatal("父版本未进入轨迹摘要")
	}
	changed = p06Trace("root-digest")
	changed.Nodes[1].CandidateCount = 9
	if changed.TraceDigest() == first {
		t.Fatal("候选数量未进入轨迹摘要")
	}
	changed = p06Trace("root-digest")
	changed.Nodes[1].BudgetAllocation = map[string]int64{"per_node_cost_micro": 999}
	if changed.TraceDigest() == first {
		t.Fatal("预算分配未进入轨迹摘要")
	}
	changed = p06Trace("root-digest")
	changed.Nodes[1].OutcomeMetric = p06Float(0.125)
	if changed.TraceDigest() == first {
		t.Fatal("结果指标未进入轨迹摘要")
	}

	unknown := p06Trace("root-digest")
	zero := p06Trace("root-digest")
	zero.Nodes[2].CostUnknown = false
	zero.Nodes[2].ObservedCostMicro = p06Int64(0)
	if unknown.TraceDigest() == zero.TraceDigest() {
		t.Fatal("未知成本与真实零成本轨迹摘要相同")
	}
}
