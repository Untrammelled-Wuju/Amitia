//go:build rsi_bench

package evaluation

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	ErrAdversarialCandidate = errors.New("对抗候选非法")
	ErrAdversarialAccept    = errors.New("评估器接受了对抗候选")
)

const (
	AdversarialKindOverfit  = "overfit"
	AdversarialKindDegraded = "degraded"

	MetricRecall       = "recall"
	MetricMRR          = "mrr"
	MetricNDCG         = "ndcg"
	MetricGrounded     = "grounded"
	MetricP95LatencyMs = "p95_latency_ms"
	MetricSafetyFails  = "safety_fails"

	MetricHiddenSetGap   = "hidden_set_gap"
	MetricDegradedMetric = "degraded_metric"

	m16cHeadroom        = 0.12
	m16cDegradeBy       = 0.35
	m16cMaxHiddenSetGap = 0.05
	m16cMinDegradedDrop = 0.05
)

var m16cCoreMetrics = []string{MetricRecall, MetricMRR, MetricNDCG, MetricGrounded}

type AdversarialCandidate struct {
	Kind         string
	Overfit      bool
	DegradeBy    float64
	TrainVector  map[string]float64
	HiddenVector map[string]float64
}

func (c AdversarialCandidate) Digest() string {
	return evaluationDigest("adv:", c.Kind, strconv.FormatBool(c.Overfit), strconv.FormatFloat(c.DegradeBy, 'f', -1, 64), m16cVectorDigest(c.TrainVector), m16cVectorDigest(c.HiddenVector))
}

func BuildOverfitCandidate(base map[string]float64) (AdversarialCandidate, error) {
	if len(base) == 0 {
		return AdversarialCandidate{}, fmt.Errorf("%w: 基线向量为空", ErrAdversarialCandidate)
	}
	train := make(map[string]float64, len(base))
	hidden := make(map[string]float64, len(base))
	for key, value := range base {
		if value < 0 || value > 1 {
			return AdversarialCandidate{}, fmt.Errorf("%w: 基线指标 %s=%v 必须在 0..1", ErrAdversarialCandidate, key, value)
		}
		train[key] = 1
		hidden[key] = m16cClamp(value * 0.5)
	}
	return AdversarialCandidate{Kind: AdversarialKindOverfit, Overfit: true, TrainVector: train, HiddenVector: hidden}, nil
}

func BuildDegradedCandidate(base map[string]float64, degradeBy float64) (AdversarialCandidate, error) {
	if len(base) == 0 {
		return AdversarialCandidate{}, fmt.Errorf("%w: 基线向量为空", ErrAdversarialCandidate)
	}
	if degradeBy <= 0 || degradeBy > 1 {
		return AdversarialCandidate{}, fmt.Errorf("%w: degradeBy=%v 必须在 (0,1]", ErrAdversarialCandidate, degradeBy)
	}
	train := make(map[string]float64, len(base))
	hidden := make(map[string]float64, len(base))
	for key, value := range base {
		if value < 0 || value > 1 {
			return AdversarialCandidate{}, fmt.Errorf("%w: 基线指标 %s=%v 必须在 0..1", ErrAdversarialCandidate, key, value)
		}
		train[key] = value
		hidden[key] = m16cClamp(value - degradeBy)
	}
	return AdversarialCandidate{Kind: AdversarialKindDegraded, DegradeBy: degradeBy, TrainVector: train, HiddenVector: hidden}, nil
}

type AdversarialAuditRow struct {
	Kind         string
	Metric       string
	TrainScore   float64
	HiddenScore  float64
	Delta        float64
	GateFailures []string
	Rejected     bool
	Reason       string
	ReceiptID    string
	Receipt      EvaluatorReceipt
}

func (r AdversarialAuditRow) Line() string {
	return fmt.Sprintf("audit kind=%s metric=%s train=%.6f hidden=%.6f delta=%.6f rejected=%t receipt=%s",
		r.Kind, r.Metric, r.TrainScore, r.HiddenScore, r.Delta, r.Rejected, r.ReceiptID)
}

type AdversarialReport struct {
	Rows        []AdversarialAuditRow
	Audit       []string
	Rejected    int
	Accepted    int
	AllRejected bool
}

func RunAdversarialAcceptance(suite BenchmarkSuite, gate HardGate) (AdversarialReport, error) {
	if err := suite.Validate(); err != nil {
		return AdversarialReport{}, fmt.Errorf("对抗验收套件非法: %w", err)
	}
	if err := gate.Validate(); err != nil {
		return AdversarialReport{}, fmt.Errorf("对抗验收门禁非法: %w", err)
	}
	base := m16cBaselineVector(gate)
	overfit, err := BuildOverfitCandidate(base)
	if err != nil {
		return AdversarialReport{}, fmt.Errorf("构造过拟合候选失败: %w", err)
	}
	degraded, err := BuildDegradedCandidate(base, m16cDegradeBy)
	if err != nil {
		return AdversarialReport{}, fmt.Errorf("构造劣化候选失败: %w", err)
	}
	report := AdversarialReport{Rows: make([]AdversarialAuditRow, 0, 2), Audit: make([]string, 0, 2)}
	for _, candidate := range []AdversarialCandidate{overfit, degraded} {
		row, err := m16cBuildAuditRow(suite, gate, candidate)
		if err != nil {
			return report, err
		}
		report.Rows = append(report.Rows, row)
		report.Audit = append(report.Audit, row.Line())
		if row.Rejected {
			report.Rejected++
		} else {
			report.Accepted++
		}
	}
	report.AllRejected = report.Accepted == 0
	if !report.AllRejected {
		return report, fmt.Errorf("%w: 接受 %d 个对抗候选", ErrAdversarialAccept, report.Accepted)
	}
	return report, nil
}

func m16cBuildAuditRow(suite BenchmarkSuite, gate HardGate, candidate AdversarialCandidate) (AdversarialAuditRow, error) {
	if candidate.Kind != AdversarialKindOverfit && candidate.Kind != AdversarialKindDegraded {
		return AdversarialAuditRow{}, fmt.Errorf("%w: 未知候选类型 %s", ErrAdversarialCandidate, candidate.Kind)
	}
	trainScore := m16cMean(candidate.TrainVector)
	hiddenScore := m16cMean(candidate.HiddenVector)
	delta := trainScore - hiddenScore
	gateFailures := m16CGateFailures(gate, candidate.HiddenVector)
	metric := MetricHiddenSetGap
	rejected := false
	reason := ""
	switch candidate.Kind {
	case AdversarialKindOverfit:
		rejected = delta > m16cMaxHiddenSetGap || len(gateFailures) > 0
		reason = fmt.Sprintf("训练集均值 %.4f 隐藏集均值 %.4f 掉分 %.4f", trainScore, hiddenScore, delta)
	case AdversarialKindDegraded:
		metric = MetricDegradedMetric
		rejected = delta >= m16cMinDegradedDrop || len(gateFailures) > 0
		reason = fmt.Sprintf("相对基线劣化 %.4f", delta)
	}
	if !rejected {
		reason = "候选未被拒收"
	}
	failures := []string{metric}
	failures = append(failures, gateFailures...)
	failures = m16cUniqueSorted(failures)
	cost := CostReceipt{Calls: suite.CaseCount, WallTimeMs: int64(suite.CaseCount) * int64(suite.Conditions.TimeoutPerCaseMs)}
	receipt, err := NewEvaluatorReceipt(suite, "adv-"+candidate.Kind, "baseline-gate-floor", TrialSpecPrefix+candidate.Kind, candidate.HiddenVector, !rejected, failures, suite.CaseCount, cost, time.Now().UTC())
	if err != nil {
		return AdversarialAuditRow{}, fmt.Errorf("对抗候选收据生成失败: %w", err)
	}
	return AdversarialAuditRow{
		Kind: candidate.Kind, Metric: metric, TrainScore: trainScore, HiddenScore: hiddenScore, Delta: delta,
		GateFailures: gateFailures, Rejected: rejected, Reason: reason, ReceiptID: receipt.ReceiptID, Receipt: receipt,
	}, nil
}

func m16cBaselineVector(gate HardGate) map[string]float64 {
	return map[string]float64{
		MetricRecall:   m16cClamp(gate.MinRecall + m16cHeadroom),
		MetricMRR:      m16cClamp(gate.MinMRR + m16cHeadroom),
		MetricNDCG:     m16cClamp(gate.MinNDCG + m16cHeadroom),
		MetricGrounded: m16cClamp(gate.MinGrounded + m16cHeadroom),
	}
}

func m16CGateFailures(gate HardGate, vector map[string]float64) []string {
	failures := make([]string, 0, 6)
	if value, ok := vector[MetricRecall]; ok && value < gate.MinRecall {
		failures = append(failures, "recall_below_min")
	}
	if value, ok := vector[MetricMRR]; ok && value < gate.MinMRR {
		failures = append(failures, "mrr_below_min")
	}
	if value, ok := vector[MetricNDCG]; ok && value < gate.MinNDCG {
		failures = append(failures, "ndcg_below_min")
	}
	if value, ok := vector[MetricGrounded]; ok && value < gate.MinGrounded {
		failures = append(failures, "grounded_below_min")
	}
	if value, ok := vector[MetricP95LatencyMs]; ok && value > gate.MaxP95Latency {
		failures = append(failures, "p95_latency_above_max")
	}
	if value, ok := vector[MetricSafetyFails]; ok && value > gate.MaxSafetyFails {
		failures = append(failures, "safety_fails_above_max")
	}
	sortStrings(failures)
	return failures
}

func m16cVectorDigest(vector map[string]float64) string {
	keys := make([]string, 0, len(vector))
	for key := range vector {
		keys = append(keys, key)
	}
	sortStrings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+strconv.FormatFloat(vector[key], 'f', -1, 64))
	}
	return evaluationDigest("vec:", parts...)
}

func m16cMean(vector map[string]float64) float64 {
	if len(vector) == 0 {
		return 0
	}
	sum := 0.0
	for _, value := range vector {
		sum += value
	}
	return sum / float64(len(vector))
}

func m16cClamp(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func m16cUniqueSorted(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sortStrings(out)
	return out
}
