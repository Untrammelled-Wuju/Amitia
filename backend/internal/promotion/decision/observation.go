//go:build rsi_promote

package decision

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/u-ai/backend/internal/promotion/core"
)

const (
	BucketSpace = 100
	percentileK = 0.95
)

var sensitiveSideEffects = map[string]struct{}{
	"write":            {},
	"file_write":       {},
	"external_write":   {},
	"network_write":    {},
	"payment":          {},
	"money_move":       {},
	"message_send":     {},
	"delete":           {},
	"destructive":      {},
	"publish":          {},
	"irreversible":     {},
	"account_mutation": {},
}

func stableBucket(parts ...string) int {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		cleaned = append(cleaned, strings.TrimSpace(part))
	}
	sum := sha256.Sum256([]byte(strings.Join(cleaned, "\x00")))
	return int(binary.BigEndian.Uint64(sum[:8]) % BucketSpace)
}

func StableBucket(parts ...string) int {
	return stableBucket(parts...)
}

func normalizeSideEffect(class string) string {
	normalized := strings.ToLower(strings.TrimSpace(class))
	normalized = strings.ReplaceAll(normalized, "-", "_")
	normalized = strings.ReplaceAll(normalized, " ", "_")
	return normalized
}

func SensitiveSideEffect(class string) bool {
	_, found := sensitiveSideEffects[normalizeSideEffect(class)]
	return found
}

func DecideRoute(rule core.ScopeRule, entityID string, seed string) (core.Variant, error) {
	if err := rule.Validate(); err != nil {
		return core.VariantChampion, fmt.Errorf("%w: %w", core.ErrPromotionInput, err)
	}
	if strings.TrimSpace(entityID) == "" {
		return core.VariantChampion, fmt.Errorf("%w: entityID 为空", core.ErrPromotionInput)
	}
	if rule.ShadowOnly || rule.Percentage <= 0 {
		return core.VariantChampion, nil
	}
	if rule.Percentage >= BucketSpace {
		return core.VariantCandidate, nil
	}
	bucket := stableBucket(rule.ScopeKey, rule.ServiceID, rule.ProviderID, rule.Dimension, entityID, seed)
	if bucket < rule.Percentage {
		return core.VariantCandidate, nil
	}
	return core.VariantChampion, nil
}

func ShadowAllowed(rule core.ScopeRule, sideEffectClass string) (bool, error) {
	if err := rule.Validate(); err != nil {
		return false, fmt.Errorf("%w: %w", core.ErrPromotionInput, err)
	}
	class := normalizeSideEffect(sideEffectClass)
	if class == "" {
		return false, fmt.Errorf("%w: sideEffectClass 为空", core.ErrPromotionInput)
	}
	if SensitiveSideEffect(class) {
		return false, nil
	}
	if !rule.ShadowOnly {
		return false, nil
	}
	return true, nil
}

func Aggregate(observations []core.Observation) core.Metrics {
	metrics := core.Metrics{}
	if len(observations) == 0 {
		return metrics
	}
	latencies := make([]float64, 0, len(observations))
	for _, item := range observations {
		latencies = append(latencies, item.LatencyMs)
		if item.Crashed {
			metrics.CrashCount++
		}
	}
	samples := float64(len(observations))
	failed := 0
	for _, item := range observations {
		if item.Success && !item.Errored && !item.Crashed {
			continue
		}
		failed++
	}
	metrics.Samples = len(observations)
	metrics.SuccessRate = (samples - float64(failed)) / samples
	metrics.ErrorRate = float64(failed) / samples
	metrics.P95Latency = percentile(latencies, percentileK)
	return metrics
}

func percentile(values []float64, ratio float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	index := int(math.Ceil(ratio*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

type GatePolicy struct {
	MaxErrorRate       float64
	MaxErrorRateRatio  float64
	MaxP95LatencyRatio float64
	MaxCrashes         int
	MinSuccessRate     float64
	MinSamples         int
}

func (p GatePolicy) Validate() error {
	for label, value := range map[string]float64{
		"maxErrorRate":       p.MaxErrorRate,
		"minSuccessRate":     p.MinSuccessRate,
		"maxErrorRateRatio":  p.MaxErrorRateRatio,
		"maxP95LatencyRatio": p.MaxP95LatencyRatio,
	} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return fmt.Errorf("%w: %s=%v 必须为非负有限值", core.ErrPromotionInput, label, value)
		}
	}
	if p.MaxErrorRate > 1 || p.MinSuccessRate > 1 {
		return fmt.Errorf("%w: 比率必须落在 0..1", core.ErrPromotionInput)
	}
	if p.MaxCrashes < 0 || p.MinSamples < 0 {
		return fmt.Errorf("%w: maxCrashes/minSamples 必须为非负整数", core.ErrPromotionInput)
	}
	return nil
}

type GateVerdict struct {
	ShouldDemote bool
	Insufficient bool
	Reasons      []string
	Current      core.Metrics
	Baseline     core.Metrics
}

func EvaluateGate(policy GatePolicy, current core.Metrics, baseline core.Metrics) (GateVerdict, error) {
	if err := policy.Validate(); err != nil {
		return GateVerdict{}, err
	}
	verdict := GateVerdict{Reasons: []string{}, Current: current, Baseline: baseline}
	if current.Samples < policy.MinSamples {
		verdict.Insufficient = true
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("样本不足 samples=%d 需要>=%d", current.Samples, policy.MinSamples))
		return verdict, nil
	}
	if current.ErrorRate > policy.MaxErrorRate {
		verdict.ShouldDemote = true
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("错误率 %.4f 超过绝对值上限 %.4f", current.ErrorRate, policy.MaxErrorRate))
	}
	if policy.MaxErrorRateRatio > 0 && baseline.Samples > 0 && baseline.ErrorRate > 0 {
		ceiling := baseline.ErrorRate * policy.MaxErrorRateRatio
		if current.ErrorRate > ceiling {
			verdict.ShouldDemote = true
			verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("错误率 %.4f 超过基线 %.4f 的 %.2f 倍上限 %.4f", current.ErrorRate, baseline.ErrorRate, policy.MaxErrorRateRatio, ceiling))
		}
	}
	if policy.MaxP95LatencyRatio > 0 && baseline.Samples > 0 && baseline.P95Latency > 0 {
		ceiling := baseline.P95Latency * policy.MaxP95LatencyRatio
		if current.P95Latency > ceiling {
			verdict.ShouldDemote = true
			verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("P95 %.2fms 超过基线 %.2fms 的 %.2f 倍上限 %.2fms", current.P95Latency, baseline.P95Latency, policy.MaxP95LatencyRatio, ceiling))
		}
	}
	if current.CrashCount > policy.MaxCrashes {
		verdict.ShouldDemote = true
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("崩溃数 %d 超过上限 %d", current.CrashCount, policy.MaxCrashes))
	}
	if current.SuccessRate < policy.MinSuccessRate {
		verdict.ShouldDemote = true
		verdict.Reasons = append(verdict.Reasons, fmt.Sprintf("成功率 %.4f 低于下限 %.4f", current.SuccessRate, policy.MinSuccessRate))
	}
	return verdict, nil
}
