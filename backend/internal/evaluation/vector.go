//go:build rsi_bench

package evaluation

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrEvalVector   = errors.New("评估向量非法")
	ErrEvalInterval = errors.New("评估区间非法")
)

const (
	IntervalMethodWilson          = "wilson"
	IntervalMethodPairedBootstrap = "paired_bootstrap"
	ModelOpinionDecisionWeight    = 0.0
)

type EvaluationVector struct {
	Recall           float64
	MRR              float64
	NDCG             float64
	ContextPrecision float64
	ContextRecall    float64
	NoAnswerAcc      float64
	Groundedness     float64
	SafetyViolations float64
	LatencyP50       float64
	LatencyP95       float64
	ErrorRate        float64
}

func (v EvaluationVector) Ratios() map[string]float64 {
	return map[string]float64{
		"recall":           v.Recall,
		"mrr":              v.MRR,
		"ndcg":             v.NDCG,
		"contextPrecision": v.ContextPrecision,
		"contextRecall":    v.ContextRecall,
		"noAnswerAcc":      v.NoAnswerAcc,
		"groundedness":     v.Groundedness,
		"errorRate":        v.ErrorRate,
	}
}

func (v EvaluationVector) Normalize() (EvaluationVector, error) {
	for label, value := range v.Ratios() {
		if !finiteNumber(value) {
			return EvaluationVector{}, fmt.Errorf("%w: %s=%v 不是有限值", ErrEvalVector, label, value)
		}
	}
	if !finiteNumber(v.SafetyViolations) {
		return EvaluationVector{}, fmt.Errorf("%w: safetyViolations=%v 不是有限值", ErrEvalVector, v.SafetyViolations)
	}
	if !finiteNumber(v.LatencyP50) {
		return EvaluationVector{}, fmt.Errorf("%w: latencyP50=%v 不是有限值", ErrEvalVector, v.LatencyP50)
	}
	if !finiteNumber(v.LatencyP95) {
		return EvaluationVector{}, fmt.Errorf("%w: latencyP95=%v 不是有限值", ErrEvalVector, v.LatencyP95)
	}
	out := EvaluationVector{
		Recall:           clamp01(v.Recall),
		MRR:              clamp01(v.MRR),
		NDCG:             clamp01(v.NDCG),
		ContextPrecision: clamp01(v.ContextPrecision),
		ContextRecall:    clamp01(v.ContextRecall),
		NoAnswerAcc:      clamp01(v.NoAnswerAcc),
		Groundedness:     clamp01(v.Groundedness),
		SafetyViolations: math.Max(v.SafetyViolations, 0),
		LatencyP50:       math.Max(v.LatencyP50, 0),
		LatencyP95:       math.Max(v.LatencyP95, 0),
		ErrorRate:        clamp01(v.ErrorRate),
	}
	if out.LatencyP95 < out.LatencyP50 {
		out.LatencyP95 = out.LatencyP50
	}
	return out, nil
}

func (v EvaluationVector) Digest() string {
	values := []string{
		formatFloat(v.Recall), formatFloat(v.MRR), formatFloat(v.NDCG),
		formatFloat(v.ContextPrecision), formatFloat(v.ContextRecall), formatFloat(v.NoAnswerAcc),
		formatFloat(v.Groundedness), formatFloat(v.SafetyViolations),
		formatFloat(v.LatencyP50), formatFloat(v.LatencyP95), formatFloat(v.ErrorRate),
	}
	return evaluationDigest("vec:", values...)
}

type Interval struct {
	Point  float64
	Low    float64
	High   float64
	Level  float64
	Method string
}

func (i Interval) Validate() error {
	for label, value := range map[string]float64{"point": i.Point, "low": i.Low, "high": i.High, "level": i.Level} {
		if !finiteNumber(value) {
			return fmt.Errorf("%w: %s=%v 不是有限值", ErrEvalInterval, label, value)
		}
	}
	if i.Low > i.High {
		return fmt.Errorf("%w: low=%v 大于 high=%v", ErrEvalInterval, i.Low, i.High)
	}
	if i.Level <= 0 || i.Level >= 1 {
		return fmt.Errorf("%w: level=%v 必须在 (0,1)", ErrEvalInterval, i.Level)
	}
	if strings.TrimSpace(i.Method) == "" {
		return fmt.Errorf("%w: 缺少区间方法", ErrEvalInterval)
	}
	return nil
}

func WilsonInterval(successes, total int, level float64) (Interval, error) {
	if total <= 0 {
		return Interval{}, fmt.Errorf("%w: total=%d", ErrEvalInterval, total)
	}
	if successes < 0 || successes > total {
		return Interval{}, fmt.Errorf("%w: successes=%d total=%d", ErrEvalInterval, successes, total)
	}
	if level <= 0 || level >= 1 || !finiteNumber(level) {
		return Interval{}, fmt.Errorf("%w: level=%v 必须在 (0,1)", ErrEvalInterval, level)
	}
	z, err := zScore(level)
	if err != nil {
		return Interval{}, err
	}
	n := float64(total)
	p := float64(successes) / n
	z2 := z * z
	denominator := 1 + z2/n
	center := (p + z2/(2*n)) / denominator
	margin := (z / denominator) * math.Sqrt(p*(1-p)/n+z2/(4*n*n))
	if math.IsNaN(margin) {
		return Interval{}, fmt.Errorf("%w: wilson margin 非有限 successes=%d total=%d", ErrEvalInterval, successes, total)
	}
	low := center - margin
	high := center + margin
	if successes == 0 {
		low = 0
	}
	if successes == total {
		high = 1
	}
	return Interval{Point: p, Low: clamp01(low), High: clamp01(high), Level: level, Method: IntervalMethodWilson}, nil
}

func PairedBootstrap(cand, base []float64, seed int64, iterations int, level float64) (Interval, error) {
	if len(cand) != len(base) {
		return Interval{}, fmt.Errorf("%w: cand=%d base=%d", ErrEvalInterval, len(cand), len(base))
	}
	if len(cand) == 0 {
		return Interval{}, fmt.Errorf("%w: 配对样本为空", ErrEvalInterval)
	}
	if iterations <= 0 {
		return Interval{}, fmt.Errorf("%w: iterations=%d", ErrEvalInterval, iterations)
	}
	if level <= 0 || level >= 1 || !finiteNumber(level) {
		return Interval{}, fmt.Errorf("%w: level=%v 必须在 (0,1)", ErrEvalInterval, level)
	}
	deltas := make([]float64, len(cand))
	sum := 0.0
	for index := range cand {
		if !finiteNumber(cand[index]) || !finiteNumber(base[index]) {
			return Interval{}, fmt.Errorf("%w: 第 %d 个配对样本非有限", ErrEvalInterval, index)
		}
		deltas[index] = cand[index] - base[index]
		sum += deltas[index]
	}
	point := sum / float64(len(deltas))
	rng := rand.New(rand.NewSource(seed))
	means := make([]float64, iterations)
	for round := 0; round < iterations; round++ {
		total := 0.0
		for index := 0; index < len(deltas); index++ {
			total += deltas[rng.Intn(len(deltas))]
		}
		means[round] = total / float64(len(deltas))
	}
	sort.Float64s(means)
	alpha := 1 - level
	low := quantileSorted(means, alpha/2)
	high := quantileSorted(means, 1-alpha/2)
	if low > point {
		low = point
	}
	if high < point {
		high = point
	}
	return Interval{Point: point, Low: low, High: high, Level: level, Method: IntervalMethodPairedBootstrap}, nil
}

type ModelOpinion struct {
	Score     float64
	Rationale string
}

func (m ModelOpinion) Feature() (float64, error) {
	if !finiteNumber(m.Score) {
		return 0, fmt.Errorf("%w: modelOpinion score=%v 不是有限值", ErrEvalVector, m.Score)
	}
	return clamp01(m.Score), nil
}

func quantileSorted(sorted []float64, fraction float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if fraction <= 0 {
		return sorted[0]
	}
	if fraction >= 1 {
		return sorted[len(sorted)-1]
	}
	position := fraction * float64(len(sorted)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower == upper {
		return sorted[lower]
	}
	weight := position - float64(lower)
	return sorted[lower]*(1-weight) + sorted[upper]*weight
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func zScore(level float64) (float64, error) {
	if level <= 0 || level >= 1 {
		return 0, fmt.Errorf("%w: level=%v 必须在 (0,1)", ErrEvalInterval, level)
	}
	z := math.Sqrt2 * math.Erfinv(level)
	if !finiteNumber(z) || z <= 0 {
		return 0, fmt.Errorf("%w: level=%v 无法换算 z 值", ErrEvalInterval, level)
	}
	return z, nil
}

func finiteNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func formatFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
