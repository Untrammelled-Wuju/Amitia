//go:build rsi_promote

package decision

import (
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/promotion/core"
)

func regressionPolicy() RegressionPolicy {
	return RegressionPolicy{MinSamples: 10, MinSuccessRate: 0.95, MaxErrorRate: 0.05, MaxErrorRateDelta: 0.03, MaxP95Ratio: 1.2, MaxCrashes: 0}
}

func regressionSamples(success int, errored int, crashed int) []Sample {
	samples := make([]Sample, 0, success+errored+crashed)
	for i := 0; i < success; i++ {
		samples = append(samples, Sample{Success: true, LatencyMs: 100})
	}
	for i := 0; i < errored; i++ {
		samples = append(samples, Sample{Errored: true, LatencyMs: 200})
	}
	for i := 0; i < crashed; i++ {
		samples = append(samples, Sample{Crashed: true, LatencyMs: 300})
	}
	return samples
}

func TestM17S04ObserveWindowAggregates(t *testing.T) {
	report := ObserveWindow(WindowPlan{ScopeKey: "space-1", Samples: 10}, regressionSamples(9, 1, 0))
	if report.Samples != 10 || !report.Sufficient {
		t.Fatalf("report=%+v", report)
	}
	if report.Metrics.SuccessRate != 0.9 || report.Metrics.ErrorRate != 0.1 {
		t.Fatalf("metrics=%+v", report.Metrics)
	}
	if report.Metrics.P95Latency != 200 {
		t.Fatalf("p95=%v", report.Metrics.P95Latency)
	}
}

func TestM17S04ObserveWindowEmpty(t *testing.T) {
	report := ObserveWindow(WindowPlan{ScopeKey: "space-1", Samples: 10}, nil)
	if report.Samples != 0 || report.Sufficient || report.Metrics.P95Latency != 0 {
		t.Fatalf("report=%+v", report)
	}
}

func TestM17S04DetectRegressionInsufficientSamples(t *testing.T) {
	regression, err := DetectRegression(core.Metrics{}, core.Metrics{Samples: 3}, regressionPolicy())
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if regression.Detected || len(regression.Reasons) != 1 || regression.Reasons[0] != "insufficient_samples" {
		t.Fatalf("regression=%+v", regression)
	}
}

func TestM17S04DetectRegressionCrash(t *testing.T) {
	current := core.Metrics{Samples: 10, SuccessRate: 0.99, ErrorRate: 0.01, CrashCount: 1, P95Latency: 100}
	regression, err := DetectRegression(core.Metrics{Samples: 10, SuccessRate: 0.99, ErrorRate: 0.01, P95Latency: 100}, current, regressionPolicy())
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !regression.Detected || regression.Reasons[0] != "crash_count_above_max" {
		t.Fatalf("regression=%+v", regression)
	}
}

func TestM17S04DetectRegressionSuccessRate(t *testing.T) {
	current := core.Metrics{Samples: 10, SuccessRate: 0.9, ErrorRate: 0.1, P95Latency: 100}
	regression, err := DetectRegression(core.Metrics{}, current, regressionPolicy())
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !regression.Detected {
		t.Fatalf("regression=%+v", regression)
	}
	found := false
	for _, reason := range regression.Reasons {
		if reason == "success_rate_below_min" {
			found = true
		}
	}
	if !found {
		t.Fatalf("reasons=%v", regression.Reasons)
	}
}

func TestM17S04DetectRegressionDeltaAndP95(t *testing.T) {
	baseline := core.Metrics{Samples: 10, SuccessRate: 0.99, ErrorRate: 0.01, P95Latency: 100}
	current := core.Metrics{Samples: 10, SuccessRate: 0.98, ErrorRate: 0.05, P95Latency: 200}
	regression, err := DetectRegression(baseline, current, regressionPolicy())
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !regression.Detected {
		t.Fatalf("regression=%+v", regression)
	}
	reasons := map[string]bool{}
	for _, reason := range regression.Reasons {
		reasons[reason] = true
	}
	if !reasons["error_rate_delta_above_max"] || !reasons["p95_latency_ratio_above_max"] {
		t.Fatalf("reasons=%v", regression.Reasons)
	}
}

func TestM17S04DecideDemotionNone(t *testing.T) {
	report := ObserveWindow(WindowPlan{Samples: 10}, regressionSamples(10, 0, 0))
	demotion, err := DecideDemotion(core.Metrics{}, report, regressionPolicy())
	if err != nil {
		t.Fatalf("demote: %v", err)
	}
	if demotion.Action != "none" {
		t.Fatalf("demotion=%+v", demotion)
	}
}

func TestM17S04DecideDemotionCrashRollsBack(t *testing.T) {
	report := ObserveWindow(WindowPlan{Samples: 10}, regressionSamples(9, 0, 1))
	demotion, err := DecideDemotion(core.Metrics{}, report, regressionPolicy())
	if err != nil {
		t.Fatalf("demote: %v", err)
	}
	if demotion.Action != "rollback" || demotion.Level != "rollback" {
		t.Fatalf("demotion=%+v", demotion)
	}
}

func TestM17S04DecideDemotionErrorRatePauses(t *testing.T) {
	samples := regressionSamples(19, 0, 0)
	samples = append(samples, Sample{Errored: true, LatencyMs: 100})
	report := ObserveWindow(WindowPlan{Samples: 20}, samples)
	baseline := core.Metrics{Samples: 20, SuccessRate: 0.99, ErrorRate: 0.01, P95Latency: 100}
	demotion, err := DecideDemotion(baseline, report, regressionPolicy())
	if err != nil {
		t.Fatalf("demote: %v", err)
	}
	if demotion.Action != "pause" {
		t.Fatalf("demotion=%+v", demotion)
	}
}

func TestM17S04DecideDemotionInsufficient(t *testing.T) {
	report := ObserveWindow(WindowPlan{Samples: 20}, regressionSamples(5, 0, 0))
	demotion, err := DecideDemotion(core.Metrics{}, report, regressionPolicy())
	if err != nil {
		t.Fatalf("demote: %v", err)
	}
	if demotion.Action != "none" || demotion.Level != "insufficient" {
		t.Fatalf("demotion=%+v", demotion)
	}
}

func TestM17S04PolicyValidation(t *testing.T) {
	if err := (RegressionPolicy{}).Validate(); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("empty policy: %v", err)
	}
	broken := regressionPolicy()
	broken.MaxP95Ratio = 0
	if err := broken.Validate(); !errors.Is(err, core.ErrPromotionInput) {
		t.Fatalf("zero ratio: %v", err)
	}
	if err := regressionPolicy().Validate(); err != nil {
		t.Fatalf("valid policy: %v", err)
	}
}
