//go:build rsi_meta

package policy

import (
	"fmt"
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
	ID            string
	ParentID      string
	Attempt       int
	Order         int
	FailureReason string
	CostMicro     int64
	Unexplored    []string
}

func (n SearchNode) Failed() bool {
	return strings.TrimSpace(n.FailureReason) != ""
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
			strconv.Itoa(node.Attempt),
			strconv.Itoa(node.Order),
			node.FailureReason,
			strconv.FormatInt(node.CostMicro, 10),
			strings.Join(branches, ","),
		}, "|"))
	}
	return meta.MetaDigest(TraceDigestPrefix, parts...)
}

type ReplayStep struct {
	NodeID          string
	Order           int
	Attempt         int
	Decision        string
	Reason          string
	FailureReason   string
	CostMicro       int64
	CumulativeMicro int64
	Unexplored      []string
}

type ReplayReport struct {
	TraceDigest    string
	PolicyDigest   string
	Steps          []ReplayStep
	Expanded       int
	Skipped        int
	Failures       int
	TotalCostMicro int64
	StopReason     string
	Digest         string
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
	cumulative := int64(0)

	for _, node := range trace.Nodes {
		step := ReplayStep{
			NodeID:        node.ID,
			Order:         node.Order,
			Attempt:       node.Attempt,
			FailureReason: node.FailureReason,
			CostMicro:     node.CostMicro,
			Unexplored:    append([]string(nil), node.Unexplored...),
		}
		if halt == "" {
			switch {
			case cumulative+node.CostMicro > maxCost:
				halt = StopReasonBudget
				haltDecision = DecisionStopBudget
				haltReason = fmt.Sprintf("累计成本 %d 再加节点成本 %d 超过预算 %d", cumulative, node.CostMicro, maxCost)
			case node.Failed():
				failures++
				cumulative += node.CostMicro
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
				cumulative += node.CostMicro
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
			strconv.FormatInt(step.CumulativeMicro, 10),
			strings.Join(step.Unexplored, ","),
		}, "|"))
	}
	return meta.MetaDigest(ReplayDigestPrefix, parts...)
}
