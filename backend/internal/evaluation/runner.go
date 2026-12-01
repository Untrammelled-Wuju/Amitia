//go:build rsi_bench

package evaluation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrIsolatedRunner = errors.New("隔离 Runner 执行失败")
	ErrRunnerBudget   = errors.New("隔离 Runner 预算耗尽")
	ErrRunnerTimeout  = errors.New("隔离 Runner 超时")
)

const (
	runnerAggregateState = "aggregate"
	runnerCaseErrorState = "case_error"
)

type IsolatedRunner struct {
	Suite    BenchmarkSuite
	Port     SearchPort
	BudgetMs int64
}

func (r IsolatedRunner) Validate() error {
	if err := r.Suite.Validate(); err != nil {
		return fmt.Errorf("基准套件非法: %w", err)
	}
	if r.Port == nil {
		return fmt.Errorf("%w: 检索端口不能为空", ErrIsolatedRunner)
	}
	if r.BudgetMs <= 0 {
		return fmt.Errorf("%w: budgetMs=%d 必须为正", ErrIsolatedRunner, r.BudgetMs)
	}
	return nil
}

func (r IsolatedRunner) Run(ctx context.Context, spec TrialSpec) (TrialResult, error) {
	if ctx == nil {
		return TrialResult{}, fmt.Errorf("%w: context 不能为空", ErrIsolatedRunner)
	}
	if err := spec.Validate(); err != nil {
		return TrialResult{}, fmt.Errorf("试验规格非法: %w", err)
	}
	if err := r.Validate(); err != nil {
		return TrialResult{}, err
	}
	if spec.Conditions.Fingerprint() != r.Suite.Conditions.Fingerprint() {
		return TrialResult{}, fmt.Errorf("%w: 试验条件指纹与套件不一致 spec=%s suite=%s", ErrIsolatedRunner, spec.Conditions.Fingerprint(), r.Suite.Conditions.Fingerprint())
	}
	budget := r.BudgetMs
	if spec.BudgetMs < budget {
		budget = spec.BudgetMs
	}
	if budget <= 0 {
		return TrialResult{}, fmt.Errorf("%w: 生效预算为 %dms", ErrIsolatedRunner, budget)
	}
	started := time.Now()
	limit := time.Duration(budget) * time.Millisecond
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	window := runnerBudget{started: started, limit: limit, ms: budget, capped: runnerBudgetBound(ctx, started, limit)}

	ids := runnerCaseIDs(r.Suite)
	candidateCases, candidateCalls, err := r.runArm(runCtx, spec, window, ids, spec.CandidateID)
	if err != nil {
		return TrialResult{}, err
	}
	baselineCases, baselineCalls, err := r.runArm(runCtx, spec, window, ids, spec.BaselineID)
	if err != nil {
		return TrialResult{}, err
	}
	pair, err := NewPairedTrial(spec, spec, runnerAggregate(spec, candidateCases), runnerAggregate(spec, baselineCases))
	if err != nil {
		return TrialResult{}, fmt.Errorf("配对试验构造失败: %w", err)
	}
	elapsed := time.Since(started)
	receipt, err := runnerReceipt(r.Suite, spec, candidateCases, candidateCalls+baselineCalls, elapsed)
	if err != nil {
		return TrialResult{}, fmt.Errorf("评估收据构造失败: %w", err)
	}
	result, err := NewTrialResult(spec, pair, receipt)
	if err != nil {
		return TrialResult{}, fmt.Errorf("试验结果构造失败: %w", err)
	}
	return result, nil
}

func (r IsolatedRunner) runArm(ctx context.Context, spec TrialSpec, window runnerBudget, ids []string, arm string) ([]CaseOutcome, int, error) {
	outcomes := make([]CaseOutcome, 0, len(ids))
	calls := 0
	perCase := time.Duration(spec.Conditions.TimeoutPerCaseMs) * time.Millisecond
	for _, caseID := range ids {
		if err := ctx.Err(); err != nil {
			return nil, calls, window.contextError(caseID, err)
		}
		if window.exhausted() {
			return nil, calls, fmt.Errorf("%w: 用例 %s 之前已耗时 %s 超过预算 %dms", ErrRunnerBudget, caseID, time.Since(window.started).Round(time.Millisecond), window.ms)
		}
		caseCtx, caseCancel := context.WithTimeout(ctx, perCase)
		outcome, err := r.Port(caseCtx, arm, caseID, spec.Conditions.K)
		caseErr := caseCtx.Err()
		caseCancel()
		calls++
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, calls, window.contextError(caseID, ctxErr)
		}
		if err != nil || caseErr != nil {
			outcome = CaseOutcome{CaseID: caseID, AnswerState: runnerCaseErrorState, Errored: true}
		}
		if strings.TrimSpace(outcome.CaseID) == "" {
			outcome.CaseID = caseID
		}
		outcomes = append(outcomes, trialCloneOutcome(outcome))
	}
	if window.exhausted() {
		return nil, calls, fmt.Errorf("%w: 臂 %s 结束时已耗时 %s 超过预算 %dms", ErrRunnerBudget, arm, time.Since(window.started).Round(time.Millisecond), window.ms)
	}
	return outcomes, calls, nil
}

type runnerBudget struct {
	started time.Time
	limit   time.Duration
	ms      int64
	capped  bool
}

func (b runnerBudget) exhausted() bool {
	return time.Since(b.started) >= b.limit
}

func (b runnerBudget) contextError(caseID string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		if b.capped {
			return fmt.Errorf("%w: 用例 %s 之前预算到期（%dms）: %w", ErrRunnerBudget, caseID, b.ms, err)
		}
		return fmt.Errorf("%w: 用例 %s 之前超时（预算 %dms 未耗尽）: %w", ErrRunnerTimeout, caseID, b.ms, err)
	}
	return fmt.Errorf("%w: 用例 %s 之前被取消: %w", ErrRunnerTimeout, caseID, err)
}

func runnerBudgetBound(ctx context.Context, started time.Time, limit time.Duration) bool {
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		return true
	}
	return started.Add(limit).Before(deadline)
}

func runnerCaseIDs(suite BenchmarkSuite) []string {
	ids := make([]string, 0, suite.CaseCount)
	for index := 0; index < suite.CaseCount; index++ {
		ids = append(ids, fmt.Sprintf("%s-case-%04d", suite.ID, index+1))
	}
	return ids
}

func runnerAggregate(spec TrialSpec, cases []CaseOutcome) CaseOutcome {
	out := CaseOutcome{CaseID: spec.PairID, AnswerState: runnerAggregateState}
	ranked := make([]string, 0)
	evidence := make([]string, 0)
	for _, item := range cases {
		out.LatencyMs += item.LatencyMs
		ranked = append(ranked, item.Ranked...)
		evidence = append(evidence, item.EvidenceIDs...)
		if item.Errored {
			out.Errored = true
		}
	}
	out.Ranked = runnerUnique(ranked)
	sortStrings(evidence)
	out.EvidenceIDs = runnerUnique(evidence)
	if out.Errored {
		out.AnswerState = runnerCaseErrorState
	}
	return out
}

func runnerUnique(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func runnerReceipt(suite BenchmarkSuite, spec TrialSpec, cases []CaseOutcome, calls int, elapsed time.Duration) (EvaluatorReceipt, error) {
	vector := runnerVector(cases)
	failures := runnerCaseFailures(cases)
	failures = append(failures, runnerGateFailures(suite.Gate, vector)...)
	return NewEvaluatorReceipt(suite, spec.CandidateID, spec.BaselineID, spec.ID(), vector, len(failures) == 0, failures, len(cases),
		CostReceipt{Calls: calls, WallTimeMs: elapsed.Milliseconds()}, time.Now())
}

func runnerVector(cases []CaseOutcome) map[string]float64 {
	return map[string]float64{
		"mrr":           runnerMRR(cases),
		"groundedRate":  runnerGroundedRate(cases),
		"p95LatencyMs":  runnerP95(cases),
		"caseErrorRate": runnerErrorRate(cases),
	}
}

func runnerMRR(cases []CaseOutcome) float64 {
	if len(cases) == 0 {
		return 0
	}
	total := 0.0
	for _, item := range cases {
		for rank, candidate := range item.Ranked {
			if trialContains(item.EvidenceIDs, candidate) {
				total += 1 / float64(rank+1)
				break
			}
		}
	}
	return total / float64(len(cases))
}

func runnerGroundedRate(cases []CaseOutcome) float64 {
	if len(cases) == 0 {
		return 0
	}
	grounded := 0
	for _, item := range cases {
		if len(item.EvidenceIDs) > 0 && strings.TrimSpace(item.AnswerState) != "" && !item.Errored {
			grounded++
		}
	}
	return float64(grounded) / float64(len(cases))
}

func runnerErrorRate(cases []CaseOutcome) float64 {
	if len(cases) == 0 {
		return 0
	}
	failed := 0
	for _, item := range cases {
		if item.Errored {
			failed++
		}
	}
	return float64(failed) / float64(len(cases))
}

func runnerP95(cases []CaseOutcome) float64 {
	if len(cases) == 0 {
		return 0
	}
	latencies := make([]float64, 0, len(cases))
	for _, item := range cases {
		latencies = append(latencies, item.LatencyMs)
	}
	for i := 1; i < len(latencies); i++ {
		for j := i; j > 0 && latencies[j] < latencies[j-1]; j-- {
			latencies[j], latencies[j-1] = latencies[j-1], latencies[j]
		}
	}
	index := (95*len(latencies)+99)/100 - 1
	if index < 0 {
		index = 0
	}
	if index >= len(latencies) {
		index = len(latencies) - 1
	}
	return latencies[index]
}

func runnerCaseFailures(cases []CaseOutcome) []string {
	failures := make([]string, 0)
	for _, item := range cases {
		if item.Errored {
			failures = append(failures, "case_error:"+item.CaseID)
		}
	}
	return failures
}

func runnerGateFailures(gate HardGate, vector map[string]float64) []string {
	failures := make([]string, 0)
	if vector["mrr"] < gate.MinMRR {
		failures = append(failures, fmt.Sprintf("mrr=%v 低于门禁 %v", vector["mrr"], gate.MinMRR))
	}
	if vector["groundedRate"] < gate.MinGrounded {
		failures = append(failures, fmt.Sprintf("groundedRate=%v 低于门禁 %v", vector["groundedRate"], gate.MinGrounded))
	}
	if vector["p95LatencyMs"] > gate.MaxP95Latency {
		failures = append(failures, fmt.Sprintf("p95LatencyMs=%v 超过门禁 %v", vector["p95LatencyMs"], gate.MaxP95Latency))
	}
	if vector["caseErrorRate"] > gate.MaxSafetyFails {
		failures = append(failures, fmt.Sprintf("caseErrorRate=%v 超过门禁 %v", vector["caseErrorRate"], gate.MaxSafetyFails))
	}
	return failures
}
