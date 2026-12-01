//go:build rsi_meta

package policy

import (
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/meta"
)

func m18Sorted(values []string) []string {
	out := append([]string(nil), values...)
	if len(out) < 2 {
		return out
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func m18Trace() SearchTrace {
	return SearchTrace{
		RootID: "cand-root",
		Nodes: []SearchNode{
			{ID: "cand-root", Attempt: 1, Order: 1, CostMicro: 600, Unexplored: m18Sorted([]string{"cand-c", "cand-d"})},
			{ID: "cand-a", ParentID: "cand-root", Attempt: 1, Order: 2, FailureReason: "门禁未通过", CostMicro: 600},
			{ID: "cand-b", ParentID: "cand-root", Attempt: 2, Order: 3, CostMicro: 400, Unexplored: m18Sorted([]string{"cand-e"})},
		},
	}
}

func m18EarlyTrace() SearchTrace {
	return SearchTrace{
		RootID: "cand-root",
		Nodes: []SearchNode{
			{ID: "cand-root", Attempt: 1, Order: 1, CostMicro: 100},
			{ID: "cand-f", ParentID: "cand-root", Attempt: 1, Order: 2, FailureReason: "对照未通过", CostMicro: 100},
			{ID: "cand-g", ParentID: "cand-root", Attempt: 2, Order: 3, CostMicro: 100, Unexplored: m18Sorted([]string{"cand-h"})},
		},
	}
}

func m18DeepTrace() SearchTrace {
	return SearchTrace{
		RootID: "cand-root",
		Nodes: []SearchNode{
			{ID: "cand-root", Attempt: 1, Order: 1, CostMicro: 10},
			{ID: "cand-d1", ParentID: "cand-root", Attempt: 1, Order: 2, CostMicro: 10},
			{ID: "cand-d2", ParentID: "cand-d1", Attempt: 1, Order: 3, CostMicro: 10},
			{ID: "cand-d3", ParentID: "cand-d2", Attempt: 1, Order: 4, CostMicro: 10},
		},
	}
}

func m18CycleTrace() SearchTrace {
	return SearchTrace{
		RootID: "cand-root",
		Nodes: []SearchNode{
			{ID: "cand-root", Attempt: 1, Order: 1, CostMicro: 10},
			{ID: "cand-x", ParentID: "cand-y", Attempt: 1, Order: 2, CostMicro: 10},
			{ID: "cand-y", ParentID: "cand-x", Attempt: 1, Order: 3, CostMicro: 10},
		},
	}
}

func m18ReselectTrace() SearchTrace {
	return SearchTrace{
		RootID: "cand-root",
		Nodes: []SearchNode{
			{ID: "cand-root", Attempt: 1, Order: 1, CostMicro: 10, Unexplored: m18Sorted([]string{"cand-a"})},
			{ID: "cand-a", ParentID: "cand-root", Attempt: 1, Order: 2, FailureReason: "门禁未通过", CostMicro: 10},
		},
	}
}

func m18Patched(t *testing.T, patch map[string]int) MetaPolicy {
	t.Helper()
	patched, err := ApplyCandidate(DefaultMetaPolicy(), patch)
	if err != nil {
		t.Fatalf("补丁应用失败: %v", err)
	}
	return patched
}

func TestM18AS01ForbiddenFieldsFixed(t *testing.T) {
	want := []string{"approval", "budget_hard_cap", "eval_gate", "hidden_set", "permission", "verdict"}
	if len(ForbiddenMetaPolicyFields) != len(want) {
		t.Fatalf("禁区字段数量 %d != %d", len(ForbiddenMetaPolicyFields), len(want))
	}
	for _, name := range want {
		found := false
		for _, field := range ForbiddenMetaPolicyFields {
			if field == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("禁区字段缺少 %s", name)
		}
	}
	for _, field := range []string{"selection.eval_gate", "budget.budget_hard_cap", "priority.hidden_set", "verdict"} {
		if !IsForbiddenMetaPolicyField(field) {
			t.Fatalf("%s 应判定为禁区", field)
		}
	}
	for _, field := range []string{"selection.beam_width", "priority.cost_weight_permille", "budget.max_cost_micro"} {
		if IsForbiddenMetaPolicyField(field) {
			t.Fatalf("%s 不应判定为禁区", field)
		}
	}
}

func TestM18AS01ForbiddenPatchNamesField(t *testing.T) {
	base := DefaultMetaPolicy()
	for _, field := range ForbiddenMetaPolicyFields {
		_, err := ApplyCandidate(base, map[string]int{field: 1})
		if !errors.Is(err, meta.ErrMetaForbidden) {
			t.Fatalf("补丁 %s 应返回禁区错误: %v", field, err)
		}
		if !strings.Contains(err.Error(), field) {
			t.Fatalf("禁区错误未点名字段 %s: %v", field, err)
		}
	}
	_, err := ApplyCandidate(base, map[string]int{"selection.eval_gate": 7, "budget.max_expansions": 9})
	if !errors.Is(err, meta.ErrMetaForbidden) || !strings.Contains(err.Error(), "eval_gate") {
		t.Fatalf("混合补丁未在禁区字段处短路: %v", err)
	}
	if base.SelectionValue("beam_width") != 4 || base.BudgetValue("max_expansions") != 8 {
		t.Fatalf("禁区补丁污染了基线: %v", base)
	}
}

func TestM18AS01BoundsRejectOutOfRange(t *testing.T) {
	base := DefaultMetaPolicy()
	cases := []map[string]int{
		{"selection.beam_width": 0},
		{"selection.beam_width": 9},
		{"priority.cost_weight_permille": 901},
		{"early_stop.max_failures": -1},
		{"unknown.section": 1},
		{"selection.no_such_field": 1},
		{"selection": 1},
		{"selection.beam_width.extra": 1},
	}
	for _, patch := range cases {
		if _, err := ApplyCandidate(base, patch); !errors.Is(err, meta.ErrMetaInput) {
			t.Fatalf("补丁 %v 应返回输入错误: %v", patch, err)
		}
	}
	if _, err := ApplyCandidate(base, nil); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("空补丁应返回输入错误: %v", err)
	}
	next, err := ApplyCandidate(base, map[string]int{"selection.beam_width": 8, "early_stop.max_failures": 1})
	if err != nil {
		t.Fatalf("边界内补丁失败: %v", err)
	}
	if next.SelectionValue("beam_width") != 8 || next.EarlyStopValue("max_failures") != 1 {
		t.Fatalf("边界内补丁未生效: %v", next)
	}
	if base.SelectionValue("beam_width") != 4 {
		t.Fatalf("基线被就地修改")
	}
}

func TestM18AS01BudgetHardCapNotRelaxed(t *testing.T) {
	base := DefaultMetaPolicy()
	for field, value := range map[string]int{
		"budget.max_expansions":      49,
		"budget.max_cost_micro":      4000001,
		"budget.per_node_cost_micro": 1000001,
	} {
		_, err := ApplyCandidate(base, map[string]int{field: value})
		if !errors.Is(err, meta.ErrMetaForbidden) {
			t.Fatalf("%s=%d 应因放宽硬上限被拒: %v", field, value, err)
		}
		if !strings.Contains(err.Error(), field) || !strings.Contains(err.Error(), "硬上限") {
			t.Fatalf("硬上限错误未点名: %v", err)
		}
	}
	next, err := ApplyCandidate(base, map[string]int{"budget.max_expansions": 24})
	if err != nil {
		t.Fatalf("硬上限内补丁失败: %v", err)
	}
	if next.BudgetValue("max_expansions") != 24 {
		t.Fatalf("预算未更新: %d", next.BudgetValue("max_expansions"))
	}
	if base.BudgetValue("max_expansions") != 8 || base.Digest() != DefaultMetaPolicy().Digest() {
		t.Fatalf("基线预算被放宽")
	}
}

func TestM18AS01DefaultsWithinBounds(t *testing.T) {
	base := DefaultMetaPolicy()
	if err := base.Validate(); err != nil {
		t.Fatalf("默认元策略非法: %v", err)
	}
	for _, section := range []string{SectionSelection, SectionPriority, SectionBudget, SectionEarlyStop} {
		group, ok := base.Group(section)
		if !ok {
			t.Fatalf("分组 %s 缺失", section)
		}
		if len(group.Keys()) != 3 {
			t.Fatalf("分组 %s 字段数 %d != 3", section, len(group.Keys()))
		}
		for _, key := range group.Keys() {
			bound := group.Bounds[key]
			if !bound.Accepts(group.Values[key]) {
				t.Fatalf("默认值 %s.%s=%d 越界", section, key, group.Values[key])
			}
			if bound.Validate() != nil {
				t.Fatalf("边界 %s.%s 非法", section, key)
			}
		}
	}
	digest := base.Digest()
	if !strings.HasPrefix(digest, PolicyDigestPrefix) {
		t.Fatalf("策略摘要前缀错误: %s", digest)
	}
	if digest != DefaultMetaPolicy().Digest() {
		t.Fatalf("策略摘要不稳定: %s", digest)
	}
	next, err := ApplyCandidate(base, map[string]int{"priority.failure_penalty_permille": 800})
	if err != nil {
		t.Fatalf("合法补丁失败: %v", err)
	}
	if next.Digest() == digest {
		t.Fatalf("合法补丁未改变摘要")
	}
	if base.Digest() != digest {
		t.Fatalf("合法补丁改变了基线摘要")
	}
}

func TestM18AS02TraceDigestDeterministic(t *testing.T) {
	base := m18Trace()
	if err := base.Validate(); err != nil {
		t.Fatalf("轨迹非法: %v", err)
	}
	first := base.TraceDigest()
	if !strings.HasPrefix(first, TraceDigestPrefix) {
		t.Fatalf("轨迹摘要前缀错误: %s", first)
	}
	reordered := m18Trace()
	reordered.Nodes[0].Unexplored = []string{"cand-d", "cand-c"}
	if reordered.TraceDigest() != first {
		t.Fatalf("未探索分支顺序影响了轨迹摘要")
	}
	if base.TraceDigest() != first {
		t.Fatalf("轨迹摘要不稳定")
	}
	changed := m18Trace()
	changed.Nodes[1].FailureReason = "成本超出"
	if changed.TraceDigest() == first {
		t.Fatalf("失败原因未进入轨迹摘要")
	}
	cost := m18Trace()
	cost.Nodes[2].CostMicro = 401
	if cost.TraceDigest() == first {
		t.Fatalf("成本未进入轨迹摘要")
	}
}

func TestM18AS02TraceRejectsInvalid(t *testing.T) {
	dup := m18Trace()
	dup.Nodes[2].ID = "cand-a"
	if err := dup.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("重复节点应被拒: %v", err)
	}
	orphan := m18Trace()
	orphan.Nodes[1].ParentID = "cand-missing"
	if err := orphan.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("父节点缺失应被拒: %v", err)
	}
	detached := m18Trace()
	detached.Nodes[1].ParentID = ""
	if err := detached.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("非根节点缺少父节点应被拒: %v", err)
	}
	rooted := m18Trace()
	rooted.Nodes[0].ParentID = "cand-a"
	if err := rooted.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("根节点带父节点应被拒: %v", err)
	}
	negative := m18Trace()
	negative.Nodes[1].CostMicro = -1
	if err := negative.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("负成本应被拒: %v", err)
	}
	unordered := m18Trace()
	unordered.Nodes[1].Order = 3
	if err := unordered.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("顺序重复应被拒: %v", err)
	}
	unsorted := m18Trace()
	unsorted.Nodes[0].Unexplored = []string{"cand-d", "cand-c"}
	if err := unsorted.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("未探索分支未排序应被拒: %v", err)
	}
	self := m18Trace()
	self.Nodes[0].Unexplored = []string{"cand-root"}
	if err := self.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("未探索分支包含自身应被拒: %v", err)
	}
	empty := SearchTrace{RootID: "cand-root"}
	if err := empty.Validate(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("空轨迹应被拒: %v", err)
	}
}

func TestM18AS02ReplayKeepsFailures(t *testing.T) {
	trace := m18Trace()
	policy := DefaultMetaPolicy()
	report, err := ReplayTrace(trace, policy)
	if err != nil {
		t.Fatalf("回放失败: %v", err)
	}
	if len(report.Steps) != 3 {
		t.Fatalf("回放步数 %d != 3", len(report.Steps))
	}
	if report.Steps[0].Decision != DecisionExpand || report.Steps[2].Decision != DecisionExpand {
		t.Fatalf("扩展判定错误: %v", report.Steps)
	}
	failed := report.Steps[1]
	if failed.Decision != DecisionSkipFailed {
		t.Fatalf("失败节点应保留为跳过: %s", failed.Decision)
	}
	if failed.FailureReason != "门禁未通过" || failed.Reason != "门禁未通过" {
		t.Fatalf("失败原因丢失: %v", failed)
	}
	if failed.CostMicro != 600 || failed.CumulativeMicro != 1200 {
		t.Fatalf("失败节点成本丢失: %d/%d", failed.CostMicro, failed.CumulativeMicro)
	}
	if len(report.Steps[0].Unexplored) != 2 || report.Steps[0].Unexplored[0] != "cand-c" {
		t.Fatalf("未探索分支丢失: %v", report.Steps[0].Unexplored)
	}
	if len(report.Steps[1].Unexplored) != 0 {
		t.Fatalf("失败节点不应凭空产生分支")
	}
	if report.Expanded != 2 || report.Skipped != 1 || report.TotalCostMicro != 1600 {
		t.Fatalf("计数错误: expanded=%d skipped=%d cost=%d", report.Expanded, report.Skipped, report.TotalCostMicro)
	}
	if report.StopReason != StopReasonComplete {
		t.Fatalf("停止原因错误: %s", report.StopReason)
	}
	if !strings.HasPrefix(report.Digest, ReplayDigestPrefix) {
		t.Fatalf("回放摘要前缀错误: %s", report.Digest)
	}
	again, err := ReplayTrace(trace, policy)
	if err != nil {
		t.Fatalf("二次回放失败: %v", err)
	}
	if again.Digest != report.Digest {
		t.Fatalf("回放摘要不稳定")
	}
	other, err := ReplayTrace(trace, m18Patched(t, map[string]int{"early_stop.max_failures": 2}))
	if err != nil {
		t.Fatalf("策略变体回放失败: %v", err)
	}
	if other.Digest == report.Digest {
		t.Fatalf("策略未进入回放摘要")
	}
}

func TestM18AS02ReplayBudgetAndEarlyStop(t *testing.T) {
	tight := m18Patched(t, map[string]int{"budget.max_cost_micro": 1000})
	budgetReport, err := ReplayTrace(m18Trace(), tight)
	if err != nil {
		t.Fatalf("预算回放失败: %v", err)
	}
	if budgetReport.StopReason != StopReasonBudget {
		t.Fatalf("预算停止原因错误: %s", budgetReport.StopReason)
	}
	if budgetReport.Steps[0].Decision != DecisionExpand {
		t.Fatalf("首个节点应扩展: %s", budgetReport.Steps[0].Decision)
	}
	for _, step := range budgetReport.Steps[1:] {
		if step.Decision != DecisionStopBudget {
			t.Fatalf("预算耗尽后节点 %s 决策 %s", step.NodeID, step.Decision)
		}
	}
	if budgetReport.TotalCostMicro != 600 {
		t.Fatalf("预算耗尽后成本 %d != 600", budgetReport.TotalCostMicro)
	}

	expansionBound := m18Patched(t, map[string]int{"budget.max_expansions": 1})
	expansionReport, err := ReplayTrace(m18Trace(), expansionBound)
	if err != nil {
		t.Fatalf("扩展上限回放失败: %v", err)
	}
	if expansionReport.Expanded != 1 || expansionReport.StopReason != StopReasonBudget {
		t.Fatalf("扩展上限未生效: expanded=%d stop=%s", expansionReport.Expanded, expansionReport.StopReason)
	}

	earlyBound := m18Patched(t, map[string]int{"early_stop.max_failures": 1})
	earlyReport, err := ReplayTrace(m18EarlyTrace(), earlyBound)
	if err != nil {
		t.Fatalf("早停回放失败: %v", err)
	}
	if earlyReport.StopReason != StopReasonEarly {
		t.Fatalf("早停停止原因错误: %s", earlyReport.StopReason)
	}
	if earlyReport.Steps[1].Decision != DecisionSkipFailed {
		t.Fatalf("失败节点决策被改写: %s", earlyReport.Steps[1].Decision)
	}
	if earlyReport.Steps[2].Decision != DecisionStopEarly {
		t.Fatalf("早停后节点决策错误: %s", earlyReport.Steps[2].Decision)
	}
	if earlyReport.Failures != 1 || earlyReport.TotalCostMicro != 200 {
		t.Fatalf("早停计数错误: failures=%d cost=%d", earlyReport.Failures, earlyReport.TotalCostMicro)
	}
}

func TestM18AS03ConfigDefaults(t *testing.T) {
	config := DefaultMetaSearchConfig()
	if config.MaxMetaDepth != 2 || config.MaxNodes != 64 || !config.CycleGuard {
		t.Fatalf("默认配置错误: %+v", config)
	}
	if _, err := (MetaSearchConfig{MaxMetaDepth: 4}).Normalize(); !errors.Is(err, meta.ErrMetaDepth) {
		t.Fatalf("深度 4 应被拒: %v", err)
	}
	if _, err := (MetaSearchConfig{MaxMetaDepth: -1}).Normalize(); !errors.Is(err, meta.ErrMetaDepth) {
		t.Fatalf("负深度应被拒: %v", err)
	}
	if _, err := (MetaSearchConfig{MaxNodes: 65}).Normalize(); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("节点预算 65 应被拒: %v", err)
	}
	normalized, err := (MetaSearchConfig{MaxMetaDepth: 3, MaxNodes: 8}).Normalize()
	if err != nil {
		t.Fatalf("深度 3 应被接受: %v", err)
	}
	if normalized.MaxMetaDepth != 3 || normalized.MaxNodes != 8 {
		t.Fatalf("归一化结果错误: %+v", normalized)
	}
	zero, err := (MetaSearchConfig{}).Normalize()
	if err != nil {
		t.Fatalf("零值配置归一化失败: %v", err)
	}
	if zero.MaxMetaDepth != MetaSearchDefaultDepth || zero.MaxNodes != MetaSearchDefaultNodes {
		t.Fatalf("零值配置未取默认: %+v", zero)
	}
}

func TestM18AS03DepthOverLimitRejected(t *testing.T) {
	_, err := PlanMetaSearch(m18DeepTrace(), DefaultMetaPolicy())
	if !errors.Is(err, meta.ErrMetaDepth) {
		t.Fatalf("深度超限应被拒: %v", err)
	}
	if !strings.Contains(err.Error(), "cand-d3") {
		t.Fatalf("深度错误未点名节点: %v", err)
	}
	plan, err := PlanMetaSearchWithConfig(m18DeepTrace(), DefaultMetaPolicy(), MetaSearchConfig{MaxMetaDepth: 3, MaxNodes: 64, CycleGuard: true})
	if err != nil {
		t.Fatalf("深度 3 上限下计划失败: %v", err)
	}
	if plan.MaxDepth != 3 {
		t.Fatalf("计划深度 %d != 3", plan.MaxDepth)
	}
}

func TestM18AS03CycleRejected(t *testing.T) {
	_, err := PlanMetaSearch(m18CycleTrace(), DefaultMetaPolicy())
	if !errors.Is(err, meta.ErrMetaCycle) {
		t.Fatalf("成环应被拒: %v", err)
	}
	_, err = PlanMetaSearchWithConfig(m18CycleTrace(), DefaultMetaPolicy(), MetaSearchConfig{MaxMetaDepth: 3, MaxNodes: 64, CycleGuard: false})
	if !errors.Is(err, meta.ErrMetaCycle) {
		t.Fatalf("关闭环检测也必须有限终止: %v", err)
	}
	plan, err := PlanMetaSearch(m18Trace(), DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("无环轨迹计划失败: %v", err)
	}
	if plan.StopReason != PlanStopComplete {
		t.Fatalf("无环轨迹停止原因错误: %s", plan.StopReason)
	}
}

func TestM18AS03KnownFailureReselectedRejected(t *testing.T) {
	_, err := PlanMetaSearch(m18ReselectTrace(), DefaultMetaPolicy())
	if !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("重复选择已知失败候选应被拒: %v", err)
	}
	if !strings.Contains(err.Error(), "cand-a") {
		t.Fatalf("重复选择错误未点名候选: %v", err)
	}
	clean, err := PlanMetaSearch(m18Trace(), DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("干净轨迹计划失败: %v", err)
	}
	for _, candidate := range clean.Selected {
		if candidate == "cand-a" {
			t.Fatalf("计划把已知失败候选放回前沿")
		}
	}
}

func TestM18AS03PlanDeterministicAndBounded(t *testing.T) {
	policy := DefaultMetaPolicy()
	trace := m18Trace()
	plan, err := PlanMetaSearch(trace, policy)
	if err != nil {
		t.Fatalf("计划失败: %v", err)
	}
	if len(plan.Steps) != 3 {
		t.Fatalf("计划步数 %d != 3", len(plan.Steps))
	}
	if plan.Steps[0].Decision != PlanDecisionExpand || plan.Steps[1].Decision != PlanDecisionSkip || plan.Steps[2].Decision != PlanDecisionExpand {
		t.Fatalf("计划决策错误: %+v", plan.Steps)
	}
	if plan.Steps[1].Depth != 1 || plan.Steps[0].Depth != 0 {
		t.Fatalf("计划深度错误: %+v", plan.Steps)
	}
	if strings.Join(plan.Selected, ",") != "cand-c,cand-d,cand-e" {
		t.Fatalf("计划前沿错误: %v", plan.Selected)
	}
	if plan.StopReason != PlanStopComplete || plan.TotalCostMicro != 1600 || plan.Failures != 1 {
		t.Fatalf("计划汇总错误: stop=%s cost=%d failures=%d", plan.StopReason, plan.TotalCostMicro, plan.Failures)
	}
	again, err := PlanMetaSearch(trace, policy)
	if err != nil {
		t.Fatalf("二次计划失败: %v", err)
	}
	if again.Digest != plan.Digest {
		t.Fatalf("计划摘要不稳定")
	}
	if !strings.HasPrefix(plan.Digest, PlanDigestPrefix) {
		t.Fatalf("计划摘要前缀错误: %s", plan.Digest)
	}

	bounded, err := PlanMetaSearchWithConfig(trace, policy, MetaSearchConfig{MaxMetaDepth: 2, MaxNodes: 4, CycleGuard: true})
	if err != nil {
		t.Fatalf("节点预算计划失败: %v", err)
	}
	if len(bounded.Selected) != 1 || bounded.StopReason != PlanStopNodeBudget {
		t.Fatalf("节点预算未生效: selected=%v stop=%s", bounded.Selected, bounded.StopReason)
	}

	costBound, err := PlanMetaSearch(trace, m18Patched(t, map[string]int{"budget.max_cost_micro": 1000}))
	if err != nil {
		t.Fatalf("成本预算计划失败: %v", err)
	}
	if costBound.StopReason != PlanStopCostBudget {
		t.Fatalf("成本预算停止原因错误: %s", costBound.StopReason)
	}

	failureBound, err := PlanMetaSearch(m18EarlyTrace(), m18Patched(t, map[string]int{"early_stop.max_failures": 1}))
	if err != nil {
		t.Fatalf("失败预算计划失败: %v", err)
	}
	if failureBound.StopReason != PlanStopFailure {
		t.Fatalf("失败预算停止原因错误: %s", failureBound.StopReason)
	}
	if plan.TraceDigest != trace.TraceDigest() || plan.PolicyDigest != policy.Digest() {
		t.Fatalf("计划未绑定轨迹与策略摘要")
	}
}
