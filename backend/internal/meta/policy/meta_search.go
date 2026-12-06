package policy

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

const (
	MetaSearchDefaultDepth   = 2
	MetaSearchDepthHardLimit = 3
	MetaSearchDefaultNodes   = 64
)

const (
	PlanDecisionExpand  = "expand"
	PlanDecisionSkip    = "skip"
	PlanDecisionBlocked = "blocked"

	PlanStopComplete   = "search_complete"
	PlanStopNodeBudget = "node_budget"
	PlanStopCostBudget = "cost_budget"
	PlanStopFailure    = "failure_budget"
)

type MetaSearchConfig struct {
	MaxMetaDepth int
	MaxNodes     int
	CycleGuard   bool
}

func DefaultMetaSearchConfig() MetaSearchConfig {
	return MetaSearchConfig{
		MaxMetaDepth: MetaSearchDefaultDepth,
		MaxNodes:     MetaSearchDefaultNodes,
		CycleGuard:   true,
	}
}

func (c MetaSearchConfig) Normalize() (MetaSearchConfig, error) {
	depth := c.MaxMetaDepth
	if depth == 0 {
		depth = MetaSearchDefaultDepth
	}
	if depth < 0 {
		return MetaSearchConfig{}, fmt.Errorf("%w: 元搜索深度 %d 为负", meta.ErrMetaDepth, depth)
	}
	if depth > MetaSearchDepthHardLimit {
		return MetaSearchConfig{}, fmt.Errorf("%w: 元搜索深度 %d 超过硬上限 %d", meta.ErrMetaDepth, depth, MetaSearchDepthHardLimit)
	}
	nodes := c.MaxNodes
	if nodes == 0 {
		nodes = MetaSearchDefaultNodes
	}
	if nodes < 1 {
		return MetaSearchConfig{}, fmt.Errorf("%w: 元搜索节点预算 %d 非正", meta.ErrMetaInput, nodes)
	}
	if nodes > MetaSearchDefaultNodes {
		return MetaSearchConfig{}, fmt.Errorf("%w: 元搜索节点预算 %d 超过硬上限 %d", meta.ErrMetaInput, nodes, MetaSearchDefaultNodes)
	}
	return MetaSearchConfig{MaxMetaDepth: depth, MaxNodes: nodes, CycleGuard: c.CycleGuard}, nil
}

type MetaSearchStep struct {
	NodeID            string
	Depth             int
	Decision          string
	Reason            string
	FailureReason     string
	CostMicro         int64
	CostKnown         bool
	ObservedCostMicro *int64
	OutcomeMetric     *float64
	Unexplored        []string
}

type MetaSearchPlan struct {
	TraceDigest      string
	PolicyDigest     string
	ReplayDigest     string
	Config           MetaSearchConfig
	RootID           string
	MaxDepth         int
	Steps            []MetaSearchStep
	Selected         []string
	Failures         int
	TotalCostMicro   int64
	UnknownCostNodes int
	StopReason       string
	Digest           string
}

func metaSearchDepth(index map[string]SearchNode, node SearchNode, guard bool) (int, error) {
	depth := 0
	steps := 0
	visited := map[string]bool{node.ID: true}
	current := node
	for current.ParentID != "" {
		if guard && visited[current.ParentID] {
			return 0, fmt.Errorf("%w: 节点 %s 的父链在 %s 处回头", meta.ErrMetaCycle, node.ID, current.ParentID)
		}
		parent, ok := index[current.ParentID]
		if !ok {
			return 0, fmt.Errorf("%w: 节点 %s 的父节点 %s 不在轨迹内", meta.ErrMetaInput, node.ID, current.ParentID)
		}
		steps++
		if steps > len(index) {
			return 0, fmt.Errorf("%w: 节点 %s 的父链长度超过节点总数 %d", meta.ErrMetaCycle, node.ID, len(index))
		}
		visited[current.ParentID] = true
		depth++
		current = parent
	}
	return depth, nil
}

func planDecision(decision string) string {
	switch decision {
	case DecisionExpand:
		return PlanDecisionExpand
	case DecisionSkipFailed:
		return PlanDecisionSkip
	default:
		return PlanDecisionBlocked
	}
}

func PlanMetaSearch(trace SearchTrace, policy MetaPolicy) (MetaSearchPlan, error) {
	return PlanMetaSearchWithConfig(trace, policy, DefaultMetaSearchConfig())
}

func PlanMetaSearchWithConfig(trace SearchTrace, policy MetaPolicy, config MetaSearchConfig) (MetaSearchPlan, error) {
	normalized, err := config.Normalize()
	if err != nil {
		return MetaSearchPlan{}, err
	}
	replay, err := ReplayTrace(trace, policy)
	if err != nil {
		return MetaSearchPlan{}, err
	}

	index := trace.index()
	depths := make(map[string]int, len(trace.Nodes))
	observed := 0
	for _, node := range trace.Nodes {
		depth, err := metaSearchDepth(index, node, normalized.CycleGuard)
		if err != nil {
			return MetaSearchPlan{}, err
		}
		if depth > normalized.MaxMetaDepth {
			return MetaSearchPlan{}, fmt.Errorf("%w: 节点 %s 深度 %d 超过上限 %d", meta.ErrMetaDepth, node.ID, depth, normalized.MaxMetaDepth)
		}
		if depth > observed {
			observed = depth
		}
		depths[node.ID] = depth
	}

	plan := MetaSearchPlan{
		TraceDigest:      replay.TraceDigest,
		PolicyDigest:     replay.PolicyDigest,
		ReplayDigest:     replay.Digest,
		Config:           normalized,
		RootID:           trace.RootID,
		MaxDepth:         observed,
		Steps:            make([]MetaSearchStep, 0, len(replay.Steps)),
		Failures:         replay.Failures,
		TotalCostMicro:   replay.TotalCostMicro,
		UnknownCostNodes: replay.UnknownCostNodes,
	}

	failed := make(map[string]bool, len(trace.Nodes))
	for _, node := range trace.Nodes {
		if node.Failed() {
			failed[node.ID] = true
		}
	}

	frontier := make(map[string]bool)
	for _, step := range replay.Steps {
		decision := planDecision(step.Decision)
		planned := MetaSearchStep{
			NodeID:            step.NodeID,
			Depth:             depths[step.NodeID],
			Decision:          decision,
			Reason:            step.Reason,
			FailureReason:     step.FailureReason,
			CostMicro:         step.CostMicro,
			CostKnown:         step.CostKnown,
			ObservedCostMicro: step.ObservedCostMicro,
			OutcomeMetric:     step.OutcomeMetric,
			Unexplored:        append([]string(nil), step.Unexplored...),
		}
		if decision == PlanDecisionSkip && planned.Reason == "" {
			planned.Reason = step.FailureReason
		}
		plan.Steps = append(plan.Steps, planned)
		if decision == PlanDecisionExpand {
			for _, branch := range step.Unexplored {
				frontier[branch] = true
			}
		}
	}

	candidates := make([]string, 0, len(frontier))
	for candidate := range frontier {
		candidates = append(candidates, candidate)
	}
	sort.Strings(candidates)
	for _, candidate := range candidates {
		if failed[candidate] {
			return MetaSearchPlan{}, fmt.Errorf("%w: 前沿重新选择已知失败候选 %s", meta.ErrMetaInput, candidate)
		}
	}

	truncated := false
	remaining := normalized.MaxNodes - len(trace.Nodes)
	if remaining < len(candidates) {
		if remaining < 0 {
			return MetaSearchPlan{}, fmt.Errorf("%w: 轨迹节点数 %d 超过计划预算 %d", meta.ErrMetaInput, len(trace.Nodes), normalized.MaxNodes)
		}
		candidates = candidates[:remaining]
		truncated = true
	}
	plan.Selected = append([]string(nil), candidates...)

	switch {
	case replay.StopReason == StopReasonEarly:
		plan.StopReason = PlanStopFailure
	case replay.StopReason == StopReasonBudget:
		plan.StopReason = PlanStopCostBudget
	case truncated:
		plan.StopReason = PlanStopNodeBudget
	default:
		plan.StopReason = PlanStopComplete
	}
	plan.Digest = planDigest(plan)
	return plan, nil
}

func planDigest(plan MetaSearchPlan) string {
	parts := make([]string, 0, len(plan.Steps)+8)
	parts = append(parts,
		"trace="+plan.TraceDigest,
		"policy="+plan.PolicyDigest,
		"replay="+plan.ReplayDigest,
		"depth="+strconv.Itoa(plan.Config.MaxMetaDepth),
		"nodes="+strconv.Itoa(plan.Config.MaxNodes),
		"unknown_costs="+strconv.Itoa(plan.UnknownCostNodes),
		"stop="+plan.StopReason,
		"selected="+strings.Join(plan.Selected, ","),
	)
	for _, step := range plan.Steps {
		parts = append(parts, strings.Join([]string{
			step.NodeID,
			strconv.Itoa(step.Depth),
			step.Decision,
			step.Reason,
			step.FailureReason,
			strconv.FormatInt(step.CostMicro, 10),
			strconv.FormatBool(step.CostKnown),
			costToken(step.ObservedCostMicro),
			outcomeToken(step.OutcomeMetric),
			strings.Join(step.Unexplored, ","),
		}, "|"))
	}
	return meta.MetaDigest(PlanDigestPrefix, parts...)
}
