//go:build rsi_bench

package evaluation

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var (
	ErrTrial     = errors.New("试验规格非法")
	ErrTrialPair = errors.New("配对试验非法")
)

type TrialSpec struct {
	PairID      string
	CandidateID string
	BaselineID  string
	Attempt     int
	Seed        int64
	Conditions  TrialConditions
	BudgetMs    int64
}

func (s TrialSpec) Validate() error {
	if strings.TrimSpace(s.PairID) == "" {
		return fmt.Errorf("%w: pairId 不能为空", ErrTrial)
	}
	if strings.TrimSpace(s.CandidateID) == "" {
		return fmt.Errorf("%w: candidateId 不能为空", ErrTrial)
	}
	if strings.TrimSpace(s.BaselineID) == "" {
		return fmt.Errorf("%w: baselineId 不能为空", ErrTrial)
	}
	if strings.TrimSpace(s.CandidateID) == strings.TrimSpace(s.BaselineID) {
		return fmt.Errorf("%w: candidateId 与 baselineId 相同 %q", ErrTrial, s.CandidateID)
	}
	if s.Attempt < 1 {
		return fmt.Errorf("%w: attempt=%d 必须不小于 1", ErrTrial, s.Attempt)
	}
	if s.BudgetMs <= 0 {
		return fmt.Errorf("%w: budgetMs=%d 必须为正", ErrTrial, s.BudgetMs)
	}
	if err := s.Conditions.Validate(); err != nil {
		return fmt.Errorf("试验条件非法: %w", err)
	}
	return nil
}

func (s TrialSpec) ID() string {
	return evaluationDigest(TrialSpecPrefix, s.PairID, s.CandidateID, s.BaselineID,
		strconv.Itoa(s.Attempt), strconv.FormatInt(s.Seed, 10), s.Conditions.Fingerprint(), strconv.FormatInt(s.BudgetMs, 10))
}

func (s TrialSpec) Fingerprint() string {
	return s.Conditions.Fingerprint()
}

type PairedTrial struct {
	Candidate CaseOutcome
	Baseline  CaseOutcome
}

func NewPairedTrial(candidateSpec, baselineSpec TrialSpec, candidate, baseline CaseOutcome) (PairedTrial, error) {
	if err := candidateSpec.Validate(); err != nil {
		return PairedTrial{}, fmt.Errorf("候选侧试验规格非法: %w", err)
	}
	if err := baselineSpec.Validate(); err != nil {
		return PairedTrial{}, fmt.Errorf("基线侧试验规格非法: %w", err)
	}
	if candidateSpec.PairID != baselineSpec.PairID {
		return PairedTrial{}, fmt.Errorf("%w: pairId 不一致 candidate=%q baseline=%q", ErrTrialPair, candidateSpec.PairID, baselineSpec.PairID)
	}
	if candidateSpec.CandidateID != baselineSpec.CandidateID {
		return PairedTrial{}, fmt.Errorf("%w: candidateId 不一致 candidate=%q baseline=%q", ErrTrialPair, candidateSpec.CandidateID, baselineSpec.CandidateID)
	}
	if candidateSpec.BaselineID != baselineSpec.BaselineID {
		return PairedTrial{}, fmt.Errorf("%w: baselineId 不一致 candidate=%q baseline=%q", ErrTrialPair, candidateSpec.BaselineID, baselineSpec.BaselineID)
	}
	if candidateSpec.Attempt != baselineSpec.Attempt {
		return PairedTrial{}, fmt.Errorf("%w: attempt 不一致 candidate=%d baseline=%d", ErrTrialPair, candidateSpec.Attempt, baselineSpec.Attempt)
	}
	if candidateSpec.Seed != baselineSpec.Seed {
		return PairedTrial{}, fmt.Errorf("%w: seed 不一致 candidate=%d baseline=%d", ErrTrialPair, candidateSpec.Seed, baselineSpec.Seed)
	}
	if candidateSpec.BudgetMs != baselineSpec.BudgetMs {
		return PairedTrial{}, fmt.Errorf("%w: budgetMs 不一致 candidate=%d baseline=%d", ErrTrialPair, candidateSpec.BudgetMs, baselineSpec.BudgetMs)
	}
	candidateFP := candidateSpec.Conditions.Fingerprint()
	baselineFP := baselineSpec.Conditions.Fingerprint()
	if candidateFP != baselineFP {
		return PairedTrial{}, fmt.Errorf("%w: 条件指纹不等 candidate=%s baseline=%s", ErrTrialPair, candidateFP, baselineFP)
	}
	if strings.TrimSpace(candidate.CaseID) == "" || strings.TrimSpace(baseline.CaseID) == "" {
		return PairedTrial{}, fmt.Errorf("%w: 两侧用例标识不能为空", ErrTrialPair)
	}
	if candidate.CaseID != baseline.CaseID {
		return PairedTrial{}, fmt.Errorf("%w: 用例不一致 candidate=%q baseline=%q", ErrTrialPair, candidate.CaseID, baseline.CaseID)
	}
	return PairedTrial{Candidate: trialCloneOutcome(candidate), Baseline: trialCloneOutcome(baseline)}, nil
}

type TrialDelta struct {
	RankedDelta    int
	EvidenceDelta  int
	LatencyDeltaMs float64
	CandidateError bool
	BaselineError  bool
}

type TrialResult struct {
	Candidate CaseOutcome
	Baseline  CaseOutcome
	Delta     TrialDelta
	Receipt   EvaluatorReceipt
}

func NewTrialResult(spec TrialSpec, pair PairedTrial, receipt EvaluatorReceipt) (TrialResult, error) {
	if err := spec.Validate(); err != nil {
		return TrialResult{}, fmt.Errorf("试验规格非法: %w", err)
	}
	if strings.TrimSpace(pair.Candidate.CaseID) == "" || pair.Candidate.CaseID != pair.Baseline.CaseID {
		return TrialResult{}, fmt.Errorf("%w: 配对结果用例不一致 candidate=%q baseline=%q", ErrTrialPair, pair.Candidate.CaseID, pair.Baseline.CaseID)
	}
	if receipt.ReceiptID != "" || receipt.TrialID != "" {
		if receipt.TrialID != spec.ID() {
			return TrialResult{}, fmt.Errorf("%w: 收据 trialId=%q 与试验 %q 不一致", ErrTrialPair, receipt.TrialID, spec.ID())
		}
		if receipt.CandidateID != spec.CandidateID || receipt.BaselineID != spec.BaselineID {
			return TrialResult{}, fmt.Errorf("%w: 收据候选/基线 %q/%q 与试验 %q/%q 不一致", ErrTrialPair, receipt.CandidateID, receipt.BaselineID, spec.CandidateID, spec.BaselineID)
		}
		if receipt.Conditions.Fingerprint() != spec.Conditions.Fingerprint() {
			return TrialResult{}, fmt.Errorf("%w: 收据条件指纹与试验不一致", ErrTrialPair)
		}
	}
	candidate := trialCloneOutcome(pair.Candidate)
	baseline := trialCloneOutcome(pair.Baseline)
	return TrialResult{
		Candidate: candidate,
		Baseline:  baseline,
		Delta:     trialDeltaOf(candidate, baseline),
		Receipt:   receipt,
	}, nil
}

func trialDeltaOf(candidate, baseline CaseOutcome) TrialDelta {
	return TrialDelta{
		RankedDelta:    len(candidate.Ranked) - len(baseline.Ranked),
		EvidenceDelta:  len(candidate.EvidenceIDs) - len(baseline.EvidenceIDs),
		LatencyDeltaMs: candidate.LatencyMs - baseline.LatencyMs,
		CandidateError: candidate.Errored,
		BaselineError:  baseline.Errored,
	}
}

func trialContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func trialCloneOutcome(outcome CaseOutcome) CaseOutcome {
	clone := outcome
	clone.Ranked = append([]string(nil), outcome.Ranked...)
	clone.EvidenceIDs = append([]string(nil), outcome.EvidenceIDs...)
	return clone
}
