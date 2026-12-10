package policy

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

const PolicyProposalPrefix = "meta-proposal:"

const proposalGainEpsilon = 0.01

type ReplayComparison struct {
	TraceDigest       string
	BaselinePolicy    MetaPolicy
	CandidatePolicy   MetaPolicy
	BaselineReplay    ReplayReport
	CandidateReplay   ReplayReport
	BaselineSelected  []string
	CandidateSelected []string
	SameTotalBudget   bool
	ExpandedDelta     float64
	SelectedDelta     float64
	CostDelta         int64
	FailureDelta      int
	SelectionChanged  bool
	BaselineScore     float64
	CandidateScore    float64
	ScoreAvailable    bool
	Verdict           meta.MetaVerdict
	Reason            string
	Digest            string
}

type PolicyProposal struct {
	Baseline       MetaPolicy
	Candidate      MetaPolicy
	Patch          map[string]int
	TraceDigests   []string
	BaselineScore  float64
	CandidateScore float64
	Gain           float64
	Latest         ReplayComparison
	Verdict        meta.MetaVerdict
	Reason         string
	Digest         string
}

func RankCandidates(history []SearchTrace, candidates []string, policy MetaPolicy) []string {
	return rankNextRoundCandidates(history, candidates, policy)
}

func ComparePolicyReplay(trace SearchTrace, baseline, candidate MetaPolicy) (ReplayComparison, error) {
	if err := baseline.Validate(); err != nil {
		return ReplayComparison{}, fmt.Errorf("对照基线元策略非法: %w", err)
	}
	if err := candidate.Validate(); err != nil {
		return ReplayComparison{}, fmt.Errorf("对照候选元策略非法: %w", err)
	}
	if err := trace.Validate(); err != nil {
		return ReplayComparison{}, fmt.Errorf("对照搜索轨迹非法: %w", err)
	}
	baseBudget := int64(baseline.BudgetValue("max_cost_micro"))
	candBudget := int64(candidate.BudgetValue("max_cost_micro"))
	if baseBudget != candBudget {
		return ReplayComparison{}, fmt.Errorf("%w: 对照总预算不等 baseline=%d candidate=%d", meta.ErrMetaUnfair, baseBudget, candBudget)
	}
	baseReplay, err := ReplayTrace(trace, baseline)
	if err != nil {
		return ReplayComparison{}, fmt.Errorf("基线回放失败: %w", err)
	}
	candReplay, err := ReplayTrace(trace, candidate)
	if err != nil {
		return ReplayComparison{}, fmt.Errorf("候选回放失败: %w", err)
	}
	basePlan, err := PlanMetaSearchWithConfig(trace, baseline, DefaultMetaSearchConfig())
	if err != nil {
		return ReplayComparison{}, fmt.Errorf("基线计划失败: %w", err)
	}
	candPlan, err := PlanMetaSearchWithConfig(trace, candidate, DefaultMetaSearchConfig())
	if err != nil {
		return ReplayComparison{}, fmt.Errorf("候选计划失败: %w", err)
	}
	history := []SearchTrace{trace}
	baseRanked := RankCandidates(history, basePlan.Selected, baseline)
	candRanked := RankCandidates(history, candPlan.Selected, candidate)
	baseExpanded, baseExpandedOK := replayExpandedMean(baseReplay)
	candExpanded, candExpandedOK := replayExpandedMean(candReplay)
	baseSelected, baseSelectedOK := selectedHeadOutcome(trace, baseRanked)
	candSelected, candSelectedOK := selectedHeadOutcome(trace, candRanked)
	baseScore, baseOK := combinedOutcomeScore(baseExpanded, baseSelected, baseExpandedOK, baseSelectedOK)
	candScore, candOK := combinedOutcomeScore(candExpanded, candSelected, candExpandedOK, candSelectedOK)

	comparison := ReplayComparison{
		TraceDigest:       trace.TraceDigest(),
		BaselinePolicy:    baseline.Clone(),
		CandidatePolicy:   candidate.Clone(),
		BaselineReplay:    baseReplay,
		CandidateReplay:   candReplay,
		BaselineSelected:  append([]string(nil), baseRanked...),
		CandidateSelected: append([]string(nil), candRanked...),
		SameTotalBudget:   true,
		ExpandedDelta:     deltaOrZero(candExpanded, baseExpanded, baseExpandedOK && candExpandedOK),
		SelectedDelta:     deltaOrZero(candSelected, baseSelected, baseSelectedOK && candSelectedOK),
		CostDelta:         candReplay.TotalCostMicro - baseReplay.TotalCostMicro,
		FailureDelta:      candReplay.Failures - baseReplay.Failures,
		SelectionChanged:  !sameStringOrder(baseRanked, candRanked),
		BaselineScore:     baseScore,
		CandidateScore:    candScore,
		ScoreAvailable:    baseOK && candOK,
	}
	switch {
	case !comparison.ScoreAvailable:
		comparison.Verdict = meta.VerdictNoGain
		comparison.Reason = "历史轨迹缺少可用结果指标，无法证明提升"
	case comparison.FailureDelta > 0:
		comparison.Verdict = meta.VerdictNotProven
		comparison.Reason = fmt.Sprintf("候选失败次数增加 %d", comparison.FailureDelta)
	case comparison.CostDelta > 0:
		comparison.Verdict = meta.VerdictNotProven
		comparison.Reason = fmt.Sprintf("候选回放成本增加 %d", comparison.CostDelta)
	default:
		gain := candScore - baseScore
		switch {
		case gain > proposalGainEpsilon:
			comparison.Verdict = meta.VerdictProven
			comparison.Reason = "同预算回放与候选选择对照显示显著提升"
		case gain < -proposalGainEpsilon:
			comparison.Verdict = meta.VerdictNotProven
			comparison.Reason = "同预算对照显示候选劣化"
		default:
			comparison.Verdict = meta.VerdictNoGain
			comparison.Reason = "同预算对照无显著增益"
		}
	}
	comparison.Digest = comparisonDigest(comparison)
	return comparison, nil
}

func replayExpandedMean(report ReplayReport) (float64, bool) {
	sum := 0.0
	count := 0
	for _, step := range report.Steps {
		if step.Decision != DecisionExpand || step.OutcomeMetric == nil {
			continue
		}
		value := *step.OutcomeMetric
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		sum += value
		count++
	}
	if count == 0 {
		return 0, false
	}
	return sum / float64(count), true
}

func selectedHeadOutcome(trace SearchTrace, selected []string) (float64, bool) {
	metrics := make(map[string]float64, len(trace.Nodes))
	for _, node := range trace.Nodes {
		if node.OutcomeMetric == nil {
			continue
		}
		value := *node.OutcomeMetric
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		metrics[node.ID] = value
	}
	for _, id := range selected {
		value, ok := metrics[id]
		if !ok {
			continue
		}
		return value, true
	}
	return 0, false
}

func combinedOutcomeScore(expanded, selected float64, expandedOK, selectedOK bool) (float64, bool) {
	switch {
	case expandedOK && selectedOK:
		return (expanded + selected) / 2, true
	case expandedOK:
		return expanded, true
	case selectedOK:
		return selected, true
	default:
		return 0, false
	}
}

func deltaOrZero(candidate, baseline float64, bothKnown bool) float64 {
	if !bothKnown {
		return 0
	}
	return candidate - baseline
}

func sameStringOrder(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func comparisonDigest(comparison ReplayComparison) string {
	parts := []string{
		"trace=" + comparison.TraceDigest,
		"baseline=" + comparison.BaselinePolicy.Digest(),
		"candidate=" + comparison.CandidatePolicy.Digest(),
		"expanded=" + formatProposalNumber(comparison.ExpandedDelta),
		"selected=" + formatProposalNumber(comparison.SelectedDelta),
		"cost=" + strconv.FormatInt(comparison.CostDelta, 10),
		"failure=" + strconv.Itoa(comparison.FailureDelta),
		"changed=" + strconv.FormatBool(comparison.SelectionChanged),
		string(comparison.Verdict),
	}
	return meta.MetaDigest(PolicyProposalPrefix, parts...)
}

func formatProposalNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func clampPolicyValue(value, min, max, delta int) (int, bool) {
	next := value + delta
	if next < min {
		next = min
	}
	if next > max {
		next = max
	}
	if next == value {
		return value, false
	}
	return next, true
}

func proposalPatch(baseline MetaPolicy, section, key string, delta int) (map[string]int, bool) {
	group, ok := baseline.Group(section)
	if !ok {
		return nil, false
	}
	value, ok := group.Value(key)
	if !ok {
		return nil, false
	}
	bound, ok := group.Bounds[key]
	if !ok {
		return nil, false
	}
	next, changed := clampPolicyValue(value, bound.Min, bound.Max, delta)
	if !changed {
		return nil, false
	}
	return map[string]int{section + "." + key: next}, true
}

func ProposePolicyCandidates(trace SearchTrace, baseline MetaPolicy) ([]MetaPolicy, error) {
	if err := baseline.Validate(); err != nil {
		return nil, fmt.Errorf("提议基线元策略非法: %w", err)
	}
	if err := trace.Validate(); err != nil {
		return nil, fmt.Errorf("提议搜索轨迹非法: %w", err)
	}
	type step struct {
		section string
		key     string
		delta   int
	}
	steps := []step{
		{section: SectionSelection, key: "beam_width", delta: -1},
		{section: SectionSelection, key: "beam_width", delta: 1},
		{section: SectionPriority, key: "cost_weight_permille", delta: -100},
		{section: SectionPriority, key: "cost_weight_permille", delta: 100},
		{section: SectionPriority, key: "failure_penalty_permille", delta: -100},
		{section: SectionPriority, key: "failure_penalty_permille", delta: 100},
		{section: SectionPriority, key: "novelty_weight_permille", delta: -100},
		{section: SectionPriority, key: "novelty_weight_permille", delta: 100},
		{section: SectionBudget, key: "max_expansions", delta: -1},
		{section: SectionBudget, key: "max_expansions", delta: 1},
	}
	seen := make(map[string]bool)
	candidates := make([]MetaPolicy, 0, len(steps))
	for _, item := range steps {
		patch, ok := proposalPatch(baseline, item.section, item.key, item.delta)
		if !ok {
			continue
		}
		next, err := ApplyCandidate(baseline, patch)
		if err != nil {
			return nil, fmt.Errorf("提议候选应用失败: %w", err)
		}
		digest := next.Digest()
		if seen[digest] {
			continue
		}
		seen[digest] = true
		candidates = append(candidates, next)
	}
	return candidates, nil
}

func SelectProposalFromHistory(history []SearchTrace, baseline MetaPolicy) (*PolicyProposal, error) {
	if len(history) == 0 {
		return nil, fmt.Errorf("%w: 元策略提议历史为空", meta.ErrMetaInput)
	}
	if err := baseline.Validate(); err != nil {
		return nil, fmt.Errorf("提议基线元策略非法: %w", err)
	}
	latest := history[len(history)-1]
	candidates, err := ProposePolicyCandidates(latest, baseline)
	if err != nil {
		return nil, err
	}
	type scoredProposal struct {
		candidate MetaPolicy
		patch     map[string]int
		gain      float64
		baseScore float64
		candScore float64
		latest    ReplayComparison
	}
	scored := make([]scoredProposal, 0, len(candidates))
	for _, candidate := range candidates {
		totalGain := 0.0
		totalBase := 0.0
		totalCand := 0.0
		validTraces := 0
		regressed := false
		var latestComparison ReplayComparison
		for index, trace := range history {
			comparison, err := ComparePolicyReplay(trace, baseline, candidate)
			if err != nil {
				return nil, err
			}
			if index == len(history)-1 {
				latestComparison = comparison
			}
			if !comparison.ScoreAvailable {
				continue
			}
			validTraces++
			totalBase += comparison.BaselineScore
			totalCand += comparison.CandidateScore
			totalGain += comparison.CandidateScore - comparison.BaselineScore
			if comparison.FailureDelta > 0 || comparison.CostDelta > 0 {
				regressed = true
			}
		}
		if validTraces == 0 {
			continue
		}
		count := float64(validTraces)
		proposal := scoredProposal{
			candidate: candidate,
			patch:     PolicyPatch(baseline, candidate),
			gain:      totalGain / count,
			baseScore: totalBase / count,
			candScore: totalCand / count,
			latest:    latestComparison,
		}
		if regressed {
			proposal.gain = math.Min(proposal.gain, 0)
		}
		scored = append(scored, proposal)
	}
	if len(scored) == 0 {
		return nil, nil
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].gain != scored[j].gain {
			return scored[i].gain > scored[j].gain
		}
		return scored[i].candidate.Digest() < scored[j].candidate.Digest()
	})
	best := scored[0]
	if best.gain <= proposalGainEpsilon {
		return nil, nil
	}
	digests := make([]string, 0, len(history))
	for _, trace := range history {
		digests = append(digests, trace.TraceDigest())
	}
	proposal := &PolicyProposal{
		Baseline:       baseline.Clone(),
		Candidate:      best.candidate.Clone(),
		Patch:          best.patch,
		TraceDigests:   digests,
		BaselineScore:  best.baseScore,
		CandidateScore: best.candScore,
		Gain:           best.gain,
		Latest:         best.latest,
		Verdict:        meta.VerdictProven,
		Reason:         "同预算多轨迹回放对照显示显著提升",
	}
	proposal.Digest = proposalDigest(*proposal)
	return proposal, nil
}

func PolicyPatch(baseline, candidate MetaPolicy) map[string]int {
	patch := make(map[string]int)
	for _, section := range policySections {
		group, ok := candidate.Group(section)
		if !ok {
			continue
		}
		baseGroup, ok := baseline.Group(section)
		if !ok {
			continue
		}
		for _, key := range group.Keys() {
			value, ok := group.Value(key)
			if !ok {
				continue
			}
			baseValue, ok := baseGroup.Value(key)
			if !ok || baseValue != value {
				patch[section+"."+key] = value
			}
		}
	}
	return patch
}

func proposalDigest(proposal PolicyProposal) string {
	parts := []string{
		"baseline=" + proposal.Baseline.Digest(),
		"candidate=" + proposal.Candidate.Digest(),
		"patch=" + formatProposalPatch(proposal.Patch),
		"traces=" + strings.Join(proposal.TraceDigests, ","),
		"gain=" + formatProposalNumber(proposal.Gain),
		string(proposal.Verdict),
	}
	return meta.MetaDigest(PolicyProposalPrefix, parts...)
}

func formatProposalPatch(patch map[string]int) string {
	keys := make([]string, 0, len(patch))
	for key := range patch {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+strconv.Itoa(patch[key]))
	}
	return strings.Join(parts, ",")
}
