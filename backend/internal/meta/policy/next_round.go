package policy

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/u-ai/backend/internal/meta"
)

const NextRoundDigestPrefix = "meta-next-round:"

const (
	NextRoundStopComplete   = PlanStopComplete
	NextRoundStopNodeBudget = PlanStopNodeBudget
	NextRoundStopCostBudget = PlanStopCostBudget
	NextRoundStopFailure    = PlanStopFailure
)

type BudgetAllocation struct {
	TotalMicro        int64
	PerCandidateMicro int64
	MaxExpansions     int
}

type NextRoundDecision struct {
	Policy         MetaPolicy
	PolicyDigest   string
	CandidateIDs   []string
	CandidateCount int
	Budget         BudgetAllocation
	StopReason     string
	Digest         string
}

type NextRoundPlanner interface {
	PlanNextRound(history []SearchTrace, policy MetaPolicy) (NextRoundDecision, error)
}

type SearchNextRoundPlanner struct{}

func NewSearchNextRoundPlanner() *SearchNextRoundPlanner {
	return &SearchNextRoundPlanner{}
}

func (p *SearchNextRoundPlanner) PlanNextRound(history []SearchTrace, policy MetaPolicy) (NextRoundDecision, error) {
	if p == nil {
		return NextRoundDecision{}, fmt.Errorf("%w: 下一轮规划器不可用", meta.ErrMetaInput)
	}
	if err := policy.Validate(); err != nil {
		return NextRoundDecision{}, fmt.Errorf("元策略非法: %w", err)
	}
	if len(history) == 0 {
		return NextRoundDecision{}, fmt.Errorf("%w: 元搜索历史为空", meta.ErrMetaInput)
	}
	for index, trace := range history {
		if err := trace.Validate(); err != nil {
			return NextRoundDecision{}, fmt.Errorf("元搜索历史第 %d 条非法: %w", index, err)
		}
	}
	current := history[len(history)-1]
	plan, err := PlanMetaSearchWithConfig(current, policy, DefaultMetaSearchConfig())
	if err != nil {
		return NextRoundDecision{}, err
	}
	ranked := rankNextRoundCandidates(history, plan.Selected, policy)
	beam := policy.SelectionValue("beam_width")
	if beam < 1 {
		beam = 1
	}
	if len(ranked) > beam {
		ranked = ranked[:beam]
	}
	candidateIDs := append([]string(nil), ranked...)
	decision := NextRoundDecision{
		Policy:         policy.Clone(),
		PolicyDigest:   policy.Digest(),
		CandidateIDs:   candidateIDs,
		CandidateCount: len(candidateIDs),
		Budget:         allocateNextRoundBudget(policy, len(candidateIDs)),
		StopReason:     plan.StopReason,
	}
	if len(candidateIDs) == 0 && plan.StopReason == PlanStopComplete {
		decision.StopReason = NextRoundStopFailure
	}
	decision.Digest = nextRoundDigest(decision)
	return decision, nil
}

type nextRoundEvidence struct {
	nodes []SearchNode
}

func collectNextRoundEvidence(history []SearchTrace) map[string]*nextRoundEvidence {
	evidence := make(map[string]*nextRoundEvidence)
	for _, trace := range history {
		for _, node := range trace.Nodes {
			stats := evidence[node.ID]
			if stats == nil {
				stats = &nextRoundEvidence{}
				evidence[node.ID] = stats
			}
			stats.nodes = append(stats.nodes, node)
		}
	}
	return evidence
}

func knownCostAverage(nodes []SearchNode) (int64, bool) {
	var sum int64
	count := 0
	for _, node := range nodes {
		cost, known := node.ResolvedCostMicro()
		if !known {
			continue
		}
		sum += cost
		count++
	}
	if count == 0 {
		return 0, false
	}
	return sum / int64(count), true
}

func rankNextRoundCandidates(history []SearchTrace, candidates []string, policy MetaPolicy) []string {
	evidence := collectNextRoundEvidence(history)
	costWeight := int64(policy.PriorityValue("cost_weight_permille"))
	failurePenalty := int64(policy.PriorityValue("failure_penalty_permille"))
	noveltyWeight := int64(policy.PriorityValue("novelty_weight_permille"))
	const unknownCostRank = int64(1) << 62

	type scored struct {
		id      string
		score   int64
		unknown bool
	}
	scoredCandidates := make([]scored, 0, len(candidates))
	for _, candidate := range candidates {
		stats := evidence[candidate]
		if stats == nil {
			scoredCandidates = append(scoredCandidates, scored{id: candidate, unknown: true, score: unknownCostRank})
			continue
		}
		attempts := 0
		failures := 0
		for _, node := range stats.nodes {
			attempts += node.Attempt
			if node.Failed() {
				failures++
			}
		}
		if failures > 0 {
			continue
		}
		item := scored{id: candidate, unknown: true, score: unknownCostRank}
		item.score += int64(failures) * failurePenalty
		item.score -= int64(attempts) * noveltyWeight
		if average, ok := knownCostAverage(stats.nodes); ok {
			item.score += average * costWeight / 1000
			item.unknown = false
		}
		scoredCandidates = append(scoredCandidates, item)
	}
	sort.SliceStable(scoredCandidates, func(i, j int) bool {
		left, right := scoredCandidates[i], scoredCandidates[j]
		if left.unknown != right.unknown {
			return !left.unknown
		}
		if left.score != right.score {
			return left.score < right.score
		}
		return left.id < right.id
	})
	ranked := make([]string, 0, len(scoredCandidates))
	for _, item := range scoredCandidates {
		ranked = append(ranked, item.id)
	}
	return ranked
}

func allocateNextRoundBudget(policy MetaPolicy, count int) BudgetAllocation {
	if count < 1 {
		count = 1
	}
	total := int64(policy.BudgetValue("max_cost_micro"))
	perNode := int64(policy.BudgetValue("per_node_cost_micro"))
	perCandidate := total / int64(count)
	if perCandidate > perNode {
		perCandidate = perNode
	}
	if perCandidate < 0 {
		perCandidate = 0
	}
	return BudgetAllocation{
		TotalMicro:        total,
		PerCandidateMicro: perCandidate,
		MaxExpansions:     policy.BudgetValue("max_expansions"),
	}
}

func nextRoundDigest(decision NextRoundDecision) string {
	parts := []string{
		"policy=" + decision.PolicyDigest,
		"count=" + strconv.Itoa(decision.CandidateCount),
		"budget=" + strconv.FormatInt(decision.Budget.TotalMicro, 10) +
			"/" + strconv.FormatInt(decision.Budget.PerCandidateMicro, 10) +
			"/" + strconv.Itoa(decision.Budget.MaxExpansions),
		"stop=" + decision.StopReason,
	}
	for _, candidate := range decision.CandidateIDs {
		parts = append(parts, "candidate="+candidate)
	}
	return meta.MetaDigest(NextRoundDigestPrefix, parts...)
}
