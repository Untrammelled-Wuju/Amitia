//go:build rsi_bench

package evaluation

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type DomainKind string

const (
	DomainKindKnowledge  DomainKind = "knowledge"
	DomainKindCapability DomainKind = "capability"
	DomainKindStrategy   DomainKind = "strategy"
)

var m16cDomainKinds = []DomainKind{DomainKindKnowledge, DomainKindCapability, DomainKindStrategy}

func KnownDomainKind(kind DomainKind) bool {
	for _, candidate := range m16cDomainKinds {
		if candidate == kind {
			return true
		}
	}
	return false
}

type DomainObservation struct {
	Vector   map[string]float64
	Coverage int
	Failures []string
	Cost     CostReceipt
}

type DomainEvaluator interface {
	Kind() DomainKind
	Evaluate(ctx context.Context, suite BenchmarkSuite) (DomainObservation, error)
}

type DomainRegistry struct {
	evaluators map[DomainKind]DomainEvaluator
}

func NewDomainRegistry() *DomainRegistry {
	return &DomainRegistry{evaluators: make(map[DomainKind]DomainEvaluator)}
}

func (r *DomainRegistry) RegisterDomain(evaluator DomainEvaluator) error {
	if r == nil {
		return fmt.Errorf("%w: 领域注册表未初始化", ErrEvalDomain)
	}
	if evaluator == nil {
		return fmt.Errorf("%w: 领域评估器为空", ErrEvalDomain)
	}
	kind := DomainKind(strings.TrimSpace(string(evaluator.Kind())))
	if !KnownDomainKind(kind) {
		return fmt.Errorf("%w: 未知领域 %q", ErrEvalDomain, kind)
	}
	if r.evaluators == nil {
		r.evaluators = make(map[DomainKind]DomainEvaluator)
	}
	if _, exists := r.evaluators[kind]; exists {
		return fmt.Errorf("%w: 领域 %s 重复注册", ErrEvalDomain, kind)
	}
	r.evaluators[kind] = evaluator
	return nil
}

func (r *DomainRegistry) Kinds() []DomainKind {
	if r == nil {
		return nil
	}
	kinds := make([]DomainKind, 0, len(r.evaluators))
	for kind := range r.evaluators {
		kinds = append(kinds, kind)
	}
	m16cSortKinds(kinds)
	return kinds
}

func (r *DomainRegistry) Evaluator(kind DomainKind) (DomainEvaluator, bool) {
	if r == nil {
		return nil, false
	}
	evaluator, ok := r.evaluators[kind]
	return evaluator, ok
}

type DomainResult struct {
	Kind    DomainKind
	Receipt EvaluatorReceipt
}

type DomainReport struct {
	Results  []DomainResult
	Passed   bool
	Failures []string
}

func (r *DomainRegistry) EvaluateAllDomains(ctx context.Context, suite BenchmarkSuite) (DomainReport, error) {
	report := DomainReport{}
	if err := suite.Validate(); err != nil {
		return report, fmt.Errorf("领域评估套件非法: %w", err)
	}
	if r == nil || len(r.evaluators) == 0 {
		return report, fmt.Errorf("%w: 未注册任何领域评估器", ErrEvalDomain)
	}
	if ctx == nil {
		return report, fmt.Errorf("%w: 领域评估上下文为空", ErrEvalDomain)
	}
	if err := ctx.Err(); err != nil {
		return report, fmt.Errorf("领域评估上下文已取消: %w", err)
	}
	kinds := r.Kinds()
	report.Results = make([]DomainResult, 0, len(kinds))
	now := time.Now().UTC()
	for _, kind := range kinds {
		observation, err := r.evaluators[kind].Evaluate(ctx, suite)
		if err != nil {
			return report, fmt.Errorf("领域 %s 评估失败: %w", kind, err)
		}
		vector := copyVector(observation.Vector)
		if len(vector) == 0 {
			return report, fmt.Errorf("%w: 领域 %s 未产出指标向量", ErrEvalDomain, kind)
		}
		if missing := m16cMissingCoreMetrics(vector); len(missing) > 0 {
			return report, fmt.Errorf("%w: 领域 %s 缺少指标 %s", ErrEvalDomain, kind, strings.Join(missing, ","))
		}
		if observation.Coverage < 0 {
			return report, fmt.Errorf("%w: 领域 %s 覆盖率 %d 非法", ErrEvalDomain, kind, observation.Coverage)
		}
		failures := append([]string(nil), observation.Failures...)
		failures = append(failures, m16CGateFailures(suite.Gate, vector)...)
		if observation.Coverage < suite.CaseCount {
			failures = append(failures, "coverage_below_case_count")
		}
		failures = m16cUniqueSorted(failures)
		receipt, err := NewEvaluatorReceipt(suite, "domain-"+string(kind), "baseline-"+suite.ID, TrialSpecPrefix+string(kind)+"@"+suite.Version, vector, len(failures) == 0, failures, observation.Coverage, observation.Cost, now)
		if err != nil {
			return report, fmt.Errorf("领域 %s 收据生成失败: %w", kind, err)
		}
		if err := VerifyEvaluatorReceipt(receipt, suite); err != nil {
			return report, fmt.Errorf("领域 %s 收据校验失败: %w", kind, err)
		}
		report.Results = append(report.Results, DomainResult{Kind: kind, Receipt: receipt})
	}
	for _, result := range report.Results {
		if result.Receipt.Passed {
			continue
		}
		for _, failure := range result.Receipt.Failures {
			report.Failures = append(report.Failures, string(result.Kind)+":"+failure)
		}
	}
	report.Failures = m16cUniqueSorted(report.Failures)
	report.Passed = len(report.Failures) == 0
	return report, nil
}

func m16cMissingCoreMetrics(vector map[string]float64) []string {
	missing := make([]string, 0, len(m16cCoreMetrics))
	for _, key := range m16cCoreMetrics {
		if _, ok := vector[key]; !ok {
			missing = append(missing, key)
		}
	}
	sortStrings(missing)
	return missing
}

func m16cSortKinds(kinds []DomainKind) {
	for i := 1; i < len(kinds); i++ {
		for j := i; j > 0 && string(kinds[j]) < string(kinds[j-1]); j-- {
			kinds[j], kinds[j-1] = kinds[j-1], kinds[j]
		}
	}
}
