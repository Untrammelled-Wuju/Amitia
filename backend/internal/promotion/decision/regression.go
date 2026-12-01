//go:build rsi_promote

package decision

import (
	"fmt"
	"sort"
	"time"

	"github.com/u-ai/backend/internal/promotion/core"
)

type WindowPlan struct {
	ScopeKey string
	Samples  int
	Duration time.Duration
}

type Sample struct {
	Success   bool
	Errored   bool
	Crashed   bool
	LatencyMs float64
	At        time.Time
}

type WindowReport struct {
	ScopeKey   string
	Samples    int
	Metrics    core.Metrics
	Sufficient bool
}

type RegressionPolicy struct {
	MinSamples        int
	MinSuccessRate    float64
	MaxErrorRate      float64
	MaxErrorRateDelta float64
	MaxP95Ratio       float64
	MaxCrashes        int
}

func (p RegressionPolicy) Validate() error {
	if p.MinSamples < 1 {
		return fmt.Errorf("%w: minSamples=%d", core.ErrPromotionInput, p.MinSamples)
	}
	for label, value := range map[string]float64{
		"minSuccessRate":    p.MinSuccessRate,
		"maxErrorRate":      p.MaxErrorRate,
		"maxErrorRateDelta": p.MaxErrorRateDelta,
	} {
		if value < 0 || value > 1 {
			return fmt.Errorf("%w: %s=%v", core.ErrPromotionInput, label, value)
		}
	}
	if p.MaxP95Ratio <= 0 {
		return fmt.Errorf("%w: maxP95Ratio=%v", core.ErrPromotionInput, p.MaxP95Ratio)
	}
	if p.MaxCrashes < 0 {
		return fmt.Errorf("%w: maxCrashes=%d", core.ErrPromotionInput, p.MaxCrashes)
	}
	return nil
}

type Regression struct {
	Detected bool
	Reasons  []string
}

type Demotion struct {
	Action  string
	Level   string
	Reasons []string
}

func ObserveWindow(plan WindowPlan, samples []Sample) WindowReport {
	report := WindowReport{ScopeKey: plan.ScopeKey, Samples: len(samples)}
	if len(samples) == 0 {
		return report
	}
	latencies := make([]float64, 0, len(samples))
	success, errors, crashes := 0, 0, 0
	for _, sample := range samples {
		if sample.Success && !sample.Errored && !sample.Crashed {
			success++
		}
		if sample.Errored || sample.Crashed {
			errors++
		}
		if sample.Crashed {
			crashes++
		}
		if sample.LatencyMs > 0 {
			latencies = append(latencies, sample.LatencyMs)
		}
	}
	total := float64(len(samples))
	report.Metrics = core.Metrics{
		Samples:     len(samples),
		SuccessRate: float64(success) / total,
		ErrorRate:   float64(errors) / total,
		CrashCount:  crashes,
		P95Latency:  promotionPercentile(latencies, 95),
	}
	report.Sufficient = len(samples) >= plan.Samples
	return report
}

func DetectRegression(baseline, current core.Metrics, policy RegressionPolicy) (Regression, error) {
	if err := policy.Validate(); err != nil {
		return Regression{}, err
	}
	result := Regression{}
	if current.Samples < policy.MinSamples {
		result.Reasons = append(result.Reasons, "insufficient_samples")
		return result, nil
	}
	if current.CrashCount > policy.MaxCrashes {
		result.Reasons = append(result.Reasons, "crash_count_above_max")
	}
	if current.SuccessRate < policy.MinSuccessRate {
		result.Reasons = append(result.Reasons, "success_rate_below_min")
	}
	if current.ErrorRate > policy.MaxErrorRate {
		result.Reasons = append(result.Reasons, "error_rate_above_max")
	}
	if baseline.Samples > 0 && current.ErrorRate-baseline.ErrorRate > policy.MaxErrorRateDelta {
		result.Reasons = append(result.Reasons, "error_rate_delta_above_max")
	}
	if baseline.P95Latency > 0 && current.P95Latency > baseline.P95Latency*policy.MaxP95Ratio {
		result.Reasons = append(result.Reasons, "p95_latency_ratio_above_max")
	}
	sort.Strings(result.Reasons)
	result.Detected = len(result.Reasons) > 0
	return result, nil
}

func DecideDemotion(baseline core.Metrics, report WindowReport, policy RegressionPolicy) (Demotion, error) {
	if err := policy.Validate(); err != nil {
		return Demotion{}, err
	}
	if !report.Sufficient {
		return Demotion{Action: "none", Level: "insufficient", Reasons: []string{"insufficient_samples"}}, nil
	}
	regression, err := DetectRegression(baseline, report.Metrics, policy)
	if err != nil {
		return Demotion{}, err
	}
	if !regression.Detected {
		return Demotion{Action: "none", Level: "none"}, nil
	}
	level := "pause"
	for _, reason := range regression.Reasons {
		if reason == "crash_count_above_max" || reason == "success_rate_below_min" {
			level = "rollback"
		}
	}
	return Demotion{Action: level, Level: level, Reasons: regression.Reasons}, nil
}

func promotionPercentile(values []float64, percentile int) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if percentile <= 0 {
		return sorted[0]
	}
	if percentile >= 100 {
		return sorted[len(sorted)-1]
	}
	index := (len(sorted)*percentile + 99) / 100
	if index < 1 {
		index = 1
	}
	if index > len(sorted) {
		index = len(sorted)
	}
	return sorted[index-1]
}
