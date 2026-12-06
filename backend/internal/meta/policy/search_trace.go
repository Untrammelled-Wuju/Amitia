package policy

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

const (
	DecisionExpand     = "expand"
	DecisionSkipFailed = "skip_failed"
	DecisionStopBudget = "stop_budget"
	DecisionStopEarly  = "stop_early"

	StopReasonComplete = "complete"
	StopReasonBudget   = "budget_exhausted"
	StopReasonEarly    = "failure_budget_exhausted"
)

type SearchNode struct {
	ID                string
	ParentID          string
	CandidatePolicyID string
	ParentVersion     string
	Attempt           int
	Order             int
	CandidateCount    int
	BudgetAllocation  map[string]int64
	ObservedCostMicro *int64
	OutcomeMetric     *float64
	CostUnknown       bool
	FailureReason     string
	CostMicro         int64
	Unexplored        []string
}

func (n SearchNode) Failed() bool {
	return strings.TrimSpace(n.FailureReason) != ""
}

func (n SearchNode) ResolvedCostMicro() (int64, bool) {
	if n.CostUnknown {
		return 0, false
	}
	if n.ObservedCostMicro != nil {
		return *n.ObservedCostMicro, true
	}
	return n.CostMicro, true
}

func costToken(cost *int64) string {
	if cost == nil {
		return "unknown"
	}
	return strconv.FormatInt(*cost, 10)
}

func outcomeToken(metric *float64) string {
	if metric == nil {
		return "none"
	}
	return strconv.FormatFloat(*metric, 'g', -1, 64)
}

func budgetAllocationTokens(allocation map[string]int64) []string {
	keys := make([]string, 0, len(allocation))
	for key := range allocation {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	tokens := make([]string, 0, len(keys))
	for _, key := range keys {
		tokens = append(tokens, key+"="+strconv.FormatInt(allocation[key], 10))
	}
	return tokens
}

type SearchTrace struct {
	RootID string
	Nodes  []SearchNode
}

func (t SearchTrace) index() map[string]SearchNode {
	index := make(map[string]SearchNode, len(t.Nodes))
	for _, node := range t.Nodes {
		index[node.ID] = node
	}
	return index
}

func (t SearchTrace) Validate() error {
	if strings.TrimSpace(t.RootID) == "" {
		return fmt.Errorf("%w: 搜索轨迹缺少根候选", meta.ErrMetaInput)
	}
	if len(t.Nodes) == 0 {
		return fmt.Errorf("%w: 搜索轨迹没有节点", meta.ErrMetaInput)
	}
	seen := make(map[string]bool, len(t.Nodes))
	orders := make(map[int]bool, len(t.Nodes))
	previous := 0
	for position, node := range t.Nodes {
		id := strings.TrimSpace(node.ID)
		if id == "" {
			return fmt.Errorf("%w: 第 %d 个节点缺少标识", meta.ErrMetaInput, position)
		}
		if node.ID != id {
			return fmt.Errorf("%w: 节点标识 %q 含首尾空白", meta.ErrMetaInput, node.ID)
		}
		if seen[id] {
			return fmt.Errorf("%w: 节点标识 %s 重复", meta.ErrMetaInput, id)
		}
		seen[id] = true
		if node.Order <= 0 {
			return fmt.Errorf("%w: 节点 %s 的顺序 %d 非正", meta.ErrMetaInput, id, node.Order)
		}
		if orders[node.Order] {
			return fmt.Errorf("%w: 节点 %s 的顺序 %d 重复", meta.ErrMetaInput, id, node.Order)
		}
		orders[node.Order] = true
		if node.Order <= previous {
			return fmt.Errorf("%w: 节点 %s 的顺序 %d 未严格递增", meta.ErrMetaInput, id, node.Order)
		}
		previous = node.Order
		if node.Attempt <= 0 {
			return fmt.Errorf("%w: 节点 %s 的尝试次数 %d 非正", meta.ErrMetaInput, id, node.Attempt)
		}
		if node.CostMicro < 0 {
			return fmt.Errorf("%w: 节点 %s 的成本 %d 为负", meta.ErrMetaInput, id, node.CostMicro)
		}
		if node.CostUnknown {
			if node.ObservedCostMicro != nil {
				return fmt.Errorf("%w: 节点 %s 同时标记成本未知并给出观测成本 %d", meta.ErrMetaInput, id, *node.ObservedCostMicro)
			}
			if node.CostMicro != 0 {
				return fmt.Errorf("%w: 节点 %s 成本未知时不得保留 legacy 成本 %d", meta.ErrMetaInput, id, node.CostMicro)
			}
		}
		if node.ObservedCostMicro != nil && *node.ObservedCostMicro < 0 {
			return fmt.Errorf("%w: 节点 %s 的观测成本 %d 为负", meta.ErrMetaInput, id, *node.ObservedCostMicro)
		}
		if node.OutcomeMetric != nil && (math.IsNaN(*node.OutcomeMetric) || math.IsInf(*node.OutcomeMetric, 0)) {
			return fmt.Errorf("%w: 节点 %s 的结果指标 %v 非有限值", meta.ErrMetaInput, id, *node.OutcomeMetric)
		}
		if strings.TrimSpace(node.CandidatePolicyID) != node.CandidatePolicyID {
			return fmt.Errorf("%w: 节点 %s 的候选策略标识 %q 含首尾空白", meta.ErrMetaInput, id, node.CandidatePolicyID)
		}
		if strings.TrimSpace(node.ParentVersion) != node.ParentVersion {
			return fmt.Errorf("%w: 节点 %s 的父版本 %q 含首尾空白", meta.ErrMetaInput, id, node.ParentVersion)
		}
		if node.CandidateCount < 0 {
			return fmt.Errorf("%w: 节点 %s 的候选数量 %d 为负", meta.ErrMetaInput, id, node.CandidateCount)
		}
		for key, value := range node.BudgetAllocation {
			if strings.TrimSpace(key) == "" {
				return fmt.Errorf("%w: 节点 %s 的预算分配含空键", meta.ErrMetaInput, id)
			}
			if key != strings.TrimSpace(key) {
				return fmt.Errorf("%w: 节点 %s 的预算分配键 %q 含首尾空白", meta.ErrMetaInput, id, key)
			}
			if value < 0 {
				return fmt.Errorf("%w: 节点 %s 的预算分配 %s=%d 为负", meta.ErrMetaInput, id, key, value)
			}
		}
		if node.ID == t.RootID {
			if node.ParentID != "" {
				return fmt.Errorf("%w: 根节点 %s 不得声明父节点", meta.ErrMetaInput, id)
			}
		} else if strings.TrimSpace(node.ParentID) == "" {
			return fmt.Errorf("%w: 非根节点 %s 缺少父节点", meta.ErrMetaInput, id)
		}
		for _, branch := range node.Unexplored {
			if strings.TrimSpace(branch) == "" {
				return fmt.Errorf("%w: 节点 %s 的未探索分支含空标识", meta.ErrMetaInput, id)
			}
			if branch != strings.TrimSpace(branch) {
				return fmt.Errorf("%w: 节点 %s 的未探索分支 %q 含首尾空白", meta.ErrMetaInput, id, branch)
			}
			if branch == id {
				return fmt.Errorf("%w: 节点 %s 的未探索分支包含自身", meta.ErrMetaInput, id)
			}
		}
		if !sort.StringsAreSorted(node.Unexplored) {
			return fmt.Errorf("%w: 节点 %s 的未探索分支未排序", meta.ErrMetaInput, id)
		}
		for position := 1; position < len(node.Unexplored); position++ {
			if node.Unexplored[position] == node.Unexplored[position-1] {
				return fmt.Errorf("%w: 节点 %s 的未探索分支 %s 重复", meta.ErrMetaInput, id, node.Unexplored[position])
			}
		}
	}
	for _, node := range t.Nodes {
		if node.ParentID == "" {
			continue
		}
		if _, ok := seen[node.ParentID]; !ok {
			return fmt.Errorf("%w: 节点 %s 的父节点 %s 不在轨迹内", meta.ErrMetaInput, node.ID, node.ParentID)
		}
	}
	return nil
}

func (t SearchTrace) TraceDigest() string {
	parts := make([]string, 0, len(t.Nodes)+1)
	parts = append(parts, "root="+t.RootID)
	for _, node := range t.Nodes {
		branches := append([]string(nil), node.Unexplored...)
		sort.Strings(branches)
		parts = append(parts, strings.Join([]string{
			node.ID,
			node.ParentID,
			node.CandidatePolicyID,
			node.ParentVersion,
			strconv.Itoa(node.Attempt),
			strconv.Itoa(node.Order),
			strconv.Itoa(node.CandidateCount),
			strings.Join(budgetAllocationTokens(node.BudgetAllocation), ","),
			costToken(node.ObservedCostMicro),
			outcomeToken(node.OutcomeMetric),
			strconv.FormatBool(node.CostUnknown),
			node.FailureReason,
			strconv.FormatInt(node.CostMicro, 10),
			strings.Join(branches, ","),
		}, "|"))
	}
	return meta.MetaDigest(TraceDigestPrefix, parts...)
}

type ReplayStep struct {
	NodeID            string
	Order             int
	Attempt           int
	Decision          string
	Reason            string
	FailureReason     string
	CostMicro         int64
	CostKnown         bool
	ObservedCostMicro *int64
	OutcomeMetric     *float64
	CumulativeMicro   int64
	Unexplored        []string
}

type ReplayReport struct {
	TraceDigest      string
	PolicyDigest     string
	Steps            []ReplayStep
	Expanded         int
	Skipped          int
	Failures         int
	TotalCostMicro   int64
	UnknownCostNodes int
	StopReason       string
	Digest           string
}

func (r ReplayReport) nodeDecisions() map[string]string {
	decisions := make(map[string]string, len(r.Steps))
	for _, step := range r.Steps {
		decisions[step.NodeID] = step.Decision
	}
	return decisions
}

func ReplayTrace(trace SearchTrace, policy MetaPolicy) (ReplayReport, error) {
	if err := policy.Validate(); err != nil {
		return ReplayReport{}, fmt.Errorf("回放元策略非法: %w", err)
	}
	if err := trace.Validate(); err != nil {
		return ReplayReport{}, fmt.Errorf("回放搜索轨迹非法: %w", err)
	}

	maxExpansions := policy.BudgetValue("max_expansions")
	maxCost := int64(policy.BudgetValue("max_cost_micro"))
	maxFailures := policy.EarlyStopValue("max_failures")

	report := ReplayReport{
		TraceDigest:  trace.TraceDigest(),
		PolicyDigest: policy.Digest(),
		Steps:        make([]ReplayStep, 0, len(trace.Nodes)),
	}
	halt := ""
	haltDecision := ""
	haltReason := ""
	expanded := 0
	failures := 0
	unknownCosts := 0
	cumulative := int64(0)

	for _, node := range trace.Nodes {
		costMicro, costKnown := node.ResolvedCostMicro()
		if !costKnown {
			unknownCosts++
		}
		step := ReplayStep{
			NodeID:            node.ID,
			Order:             node.Order,
			Attempt:           node.Attempt,
			FailureReason:     node.FailureReason,
			CostMicro:         costMicro,
			CostKnown:         costKnown,
			ObservedCostMicro: node.ObservedCostMicro,
			OutcomeMetric:     node.OutcomeMetric,
			Unexplored:        append([]string(nil), node.Unexplored...),
		}
		if halt == "" {
			switch {
			case costKnown && cumulative+costMicro > maxCost:
				halt = StopReasonBudget
				haltDecision = DecisionStopBudget
				haltReason = fmt.Sprintf("累计成本 %d 再加节点成本 %d 超过预算 %d", cumulative, costMicro, maxCost)
			case node.Failed():
				failures++
				if costKnown {
					cumulative += costMicro
				}
				step.Decision = DecisionSkipFailed
				step.Reason = node.FailureReason
				if failures >= maxFailures {
					halt = StopReasonEarly
					haltDecision = DecisionStopEarly
					haltReason = fmt.Sprintf("失败次数 %d 达到早停上限 %d", failures, maxFailures)
				}
			case expanded >= maxExpansions:
				halt = StopReasonBudget
				haltDecision = DecisionStopBudget
				haltReason = fmt.Sprintf("扩展次数 %d 达到预算 %d", expanded, maxExpansions)
			default:
				expanded++
				if costKnown {
					cumulative += costMicro
				}
				step.Decision = DecisionExpand
			}
		}
		if haltDecision != "" && step.Decision == "" {
			step.Decision = haltDecision
			step.Reason = haltReason
		}
		step.CumulativeMicro = cumulative
		report.Steps = append(report.Steps, step)
	}

	report.Expanded = expanded
	report.Skipped = failures
	report.Failures = failures
	report.TotalCostMicro = cumulative
	report.UnknownCostNodes = unknownCosts
	report.StopReason = halt
	if report.StopReason == "" {
		report.StopReason = StopReasonComplete
	}
	report.Digest = replayDigest(report)
	return report, nil
}

func replayDigest(report ReplayReport) string {
	parts := make([]string, 0, len(report.Steps)+5)
	parts = append(parts,
		"trace="+report.TraceDigest,
		"policy="+report.PolicyDigest,
		"expanded="+strconv.Itoa(report.Expanded),
		"skipped="+strconv.Itoa(report.Skipped),
		"unknown_costs="+strconv.Itoa(report.UnknownCostNodes),
		"stop="+report.StopReason,
	)
	for _, step := range report.Steps {
		parts = append(parts, strings.Join([]string{
			step.NodeID,
			strconv.Itoa(step.Order),
			strconv.Itoa(step.Attempt),
			step.Decision,
			step.Reason,
			step.FailureReason,
			strconv.FormatInt(step.CostMicro, 10),
			strconv.FormatBool(step.CostKnown),
			costToken(step.ObservedCostMicro),
			outcomeToken(step.OutcomeMetric),
			strconv.FormatInt(step.CumulativeMicro, 10),
			strings.Join(step.Unexplored, ","),
		}, "|"))
	}
	return meta.MetaDigest(ReplayDigestPrefix, parts...)
}
