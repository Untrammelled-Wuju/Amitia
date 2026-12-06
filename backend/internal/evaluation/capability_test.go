package evaluation

import (
	"context"
	"errors"
	"math"
	"testing"
)

func capTestF64(value float64) *float64 { return &value }

func capTestHasValue(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func capTestObservationRegistry(t *testing.T, observation CapabilityObservation, err error) *CapabilityRegistry {
	t.Helper()
	checker, checkerErr := NewFunctionCapabilityChecker(
		CapabilityContract{Kind: CapabilityKindSkill, Name: CapabilityContractSkillDraft},
		func(ctx context.Context, request CapabilityRequest) (CapabilityObservation, error) {
			return observation, err
		},
	)
	if checkerErr != nil {
		t.Fatalf("构造检查器失败: %v", checkerErr)
	}
	registry, registryErr := NewCapabilityRegistry(checker)
	if registryErr != nil {
		t.Fatalf("构造注册表失败: %v", registryErr)
	}
	return registry
}

func capTestStandardRegistry(t *testing.T) *CapabilityRegistry {
	t.Helper()
	checkers := make([]CapabilityChecker, 0, len(StandardCapabilityContracts()))
	for _, contract := range StandardCapabilityContracts() {
		current := contract
		checker, err := NewFunctionCapabilityChecker(current, func(ctx context.Context, request CapabilityRequest) (CapabilityObservation, error) {
			return CapabilityObservation{Metrics: CapabilityMetrics{"contract_metric:" + current.Key(): 1}}, nil
		})
		if err != nil {
			t.Fatalf("构造检查器 %s 失败: %v", current.Key(), err)
		}
		checkers = append(checkers, checker)
	}
	registry, err := NewCapabilityRegistry(checkers...)
	if err != nil {
		t.Fatalf("构造标准注册表失败: %v", err)
	}
	return registry
}

func TestCapabilitySelectionRoutesEachStandardContract(t *testing.T) {
	registry := capTestStandardRegistry(t)
	for _, contract := range StandardCapabilityContracts() {
		selected, err := registry.Select(contract)
		if err != nil {
			t.Fatalf("选择契约 %s 失败: %v", contract.Key(), err)
		}
		got, err := NormalizeCapabilityContract(selected.Contract())
		if err != nil {
			t.Fatalf("规范化选中契约失败: %v", err)
		}
		want, err := NormalizeCapabilityContract(contract)
		if err != nil {
			t.Fatalf("规范化期望契约失败: %v", err)
		}
		if got != want {
			t.Fatalf("契约不匹配 got=%s want=%s", got.Key(), want.Key())
		}
		verdict, err := registry.Evaluate(context.Background(), contract, CapabilityRequest{CaseID: "case-1"})
		if err != nil {
			t.Fatalf("评估契约 %s 失败: %v", contract.Key(), err)
		}
		if !verdict.Passed || len(verdict.Failures) != 0 {
			t.Fatalf("契约 %s 应通过: passed=%t failures=%v", contract.Key(), verdict.Passed, verdict.Failures)
		}
		value, ok := verdict.Observation.Metrics["contract_metric:"+contract.Key()]
		if !ok || value != 1 {
			t.Fatalf("契约 %s 指标缺失或错误: %v", contract.Key(), verdict.Observation.Metrics)
		}
	}
}

func TestCapabilityUnknownContractUnavailable(t *testing.T) {
	registry := capTestStandardRegistry(t)
	cases := []CapabilityContract{
		{Kind: CapabilityKind("memory"), Name: "recall"},
		{Kind: CapabilityKindStrategy, Name: "unknown-contract"},
		{Kind: CapabilityKind(""), Name: "search"},
	}
	for _, contract := range cases {
		if _, err := registry.Select(contract); !errors.Is(err, ErrCapabilityUnavailable) {
			t.Fatalf("契约 %q 应返回不可用错误，得到 %v", contract.Key(), err)
		}
		verdict, err := registry.Evaluate(context.Background(), contract, CapabilityRequest{})
		if !errors.Is(err, ErrCapabilityUnavailable) {
			t.Fatalf("评估契约 %q 应返回不可用错误，得到 %v", contract.Key(), err)
		}
		if verdict.Passed {
			t.Fatalf("不可用契约 %q 不得判定通过", contract.Key())
		}
	}
}

func TestCapabilityDuplicateRegistrationRejected(t *testing.T) {
	contract := CapabilityContract{Kind: CapabilityKindUI, Name: CapabilityContractUIDefinition}
	first, err := NewFunctionCapabilityChecker(contract, func(ctx context.Context, request CapabilityRequest) (CapabilityObservation, error) {
		return CapabilityObservation{Metrics: CapabilityMetrics{"definition_valid": 1}}, nil
	})
	if err != nil {
		t.Fatalf("构造首个检查器失败: %v", err)
	}
	second, err := NewFunctionCapabilityChecker(contract, func(ctx context.Context, request CapabilityRequest) (CapabilityObservation, error) {
		return CapabilityObservation{Metrics: CapabilityMetrics{"definition_valid": 1}}, nil
	})
	if err != nil {
		t.Fatalf("构造第二个检查器失败: %v", err)
	}
	if _, err := NewCapabilityRegistry(first, second); !errors.Is(err, ErrCapabilityUnavailable) {
		t.Fatalf("重复注册应被拒绝，得到 %v", err)
	}
}

func TestCapabilityErrorsAndInvalidMetricsNeverPass(t *testing.T) {
	cases := []struct {
		name        string
		observation CapabilityObservation
		wantFailure string
	}{
		{
			name:        "errored_with_perfect_metrics",
			observation: CapabilityObservation{Errored: true, Metrics: CapabilityMetrics{"recall": 1, "mrr": 1}},
			wantFailure: "capability_error",
		},
		{
			name:        "error_text_only",
			observation: CapabilityObservation{Error: "search backend exploded", Metrics: CapabilityMetrics{"recall": 1}},
			wantFailure: "capability_error",
		},
		{
			name:        "nan_metric",
			observation: CapabilityObservation{Metrics: CapabilityMetrics{"recall": math.NaN()}},
			wantFailure: "metric_not_finite:recall",
		},
		{
			name:        "positive_inf_metric",
			observation: CapabilityObservation{Metrics: CapabilityMetrics{"mrr": math.Inf(1)}},
			wantFailure: "metric_not_finite:mrr",
		},
		{
			name:        "missing_metrics",
			observation: CapabilityObservation{Violations: []string{"draft_invalid"}},
			wantFailure: "metrics_missing",
		},
		{
			name:        "domain_violation",
			observation: CapabilityObservation{Metrics: CapabilityMetrics{"draft_valid": 1}, Violations: []string{"draft_invalid"}},
			wantFailure: "draft_invalid",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			registry := capTestObservationRegistry(t, item.observation, nil)
			verdict, err := registry.Evaluate(context.Background(), CapabilityContract{Kind: CapabilityKindSkill, Name: CapabilityContractSkillDraft}, CapabilityRequest{})
			if err != nil {
				t.Fatalf("评估不应返回错误: %v", err)
			}
			if verdict.Passed {
				t.Fatalf("异常观察不得判定通过: %+v", verdict.Observation)
			}
			if !capTestHasValue(verdict.Failures, item.wantFailure) {
				t.Fatalf("缺少失败项 %s，得到 %v", item.wantFailure, verdict.Failures)
			}
		})
	}
}

func TestCapabilityValidObservationPasses(t *testing.T) {
	registry := capTestObservationRegistry(t, CapabilityObservation{Metrics: CapabilityMetrics{"draft_valid": 1}}, nil)
	verdict, err := registry.Evaluate(context.Background(), CapabilityContract{Kind: CapabilityKindSkill, Name: CapabilityContractSkillDraft}, CapabilityRequest{})
	if err != nil {
		t.Fatalf("评估失败: %v", err)
	}
	if !verdict.Passed || len(verdict.Failures) != 0 {
		t.Fatalf("合法观察应通过: passed=%t failures=%v", verdict.Passed, verdict.Failures)
	}
}

func TestCapabilityCheckErrorPropagatesVerbatim(t *testing.T) {
	sentinel := errors.New("raw capability failure")
	registry := capTestObservationRegistry(t, CapabilityObservation{}, sentinel)
	contract := CapabilityContract{Kind: CapabilityKindSkill, Name: CapabilityContractSkillDraft}
	verdict, err := registry.Evaluate(context.Background(), contract, CapabilityRequest{})
	if !errors.Is(err, sentinel) {
		t.Fatalf("原始错误链丢失: %v", err)
	}
	if err.Error() != sentinel.Error() {
		t.Fatalf("错误被包装或改写: got %q want %q", err.Error(), sentinel.Error())
	}
	if verdict.Passed {
		t.Fatal("检查错误不得判定通过")
	}
	if !capTestHasValue(verdict.Failures, "check_error") || !capTestHasValue(verdict.Failures, "capability_error") {
		t.Fatalf("失败项不完整: %v", verdict.Failures)
	}
	if verdict.Observation.Error != sentinel.Error() {
		t.Fatalf("观察未保留原始错误: %q", verdict.Observation.Error)
	}
}

func TestCapabilityGateOnlyEnforcesDeclaredMetrics(t *testing.T) {
	registry := capTestObservationRegistry(t, CapabilityObservation{Metrics: CapabilityMetrics{"draft_valid": 1}}, nil)
	contract := CapabilityContract{Kind: CapabilityKindSkill, Name: CapabilityContractSkillDraft}

	passed, err := registry.EvaluateWithGate(context.Background(), contract, CapabilityRequest{}, CapabilityGate{
		"draft_valid": {Min: capTestF64(0.9)},
	})
	if err != nil {
		t.Fatalf("同域门禁评估失败: %v", err)
	}
	if !passed.Passed {
		t.Fatalf("声明指标满足门禁应通过: %v", passed.Failures)
	}

	foreign, err := registry.EvaluateWithGate(context.Background(), contract, CapabilityRequest{}, CapabilityGate{
		"recall": {Min: capTestF64(0.8)},
	})
	if err != nil {
		t.Fatalf("跨域门禁评估失败: %v", err)
	}
	if foreign.Passed || !capTestHasValue(foreign.Failures, "metric_missing:recall") {
		t.Fatalf("非本域指标只能由显式门禁约束，得到 passed=%t failures=%v", foreign.Passed, foreign.Failures)
	}

	invalid, err := registry.EvaluateWithGate(context.Background(), contract, CapabilityRequest{}, CapabilityGate{
		"draft_valid": {Min: capTestF64(0.9), Max: capTestF64(0.5)},
	})
	if err == nil || invalid.Passed {
		t.Fatalf("非法门禁应返回错误且不通过: verdict=%+v err=%v", invalid, err)
	}
}

func TestCapabilityContractNormalizationAndSorting(t *testing.T) {
	normalized, err := NormalizeCapabilityContract(CapabilityContract{Kind: CapabilityKind(" SKILL "), Name: " Skill-Draft "})
	if err != nil {
		t.Fatalf("规范化失败: %v", err)
	}
	if normalized.Kind != CapabilityKindSkill || normalized.Name != CapabilityContractSkillDraft {
		t.Fatalf("规范化结果错误: %+v", normalized)
	}
	if normalized.Key() != "skill@skill-draft" {
		t.Fatalf("契约键错误: %s", normalized.Key())
	}
	if (CapabilityContract{Kind: CapabilityKindWorkflow}).Key() != "workflow" {
		t.Fatalf("默认契约键错误")
	}
	if !KnownCapabilityKind(CapabilityKind(" UI ")) || KnownCapabilityKind(CapabilityKind("page")) {
		t.Fatalf("能力类型识别错误")
	}

	registry := capTestStandardRegistry(t)
	contracts := registry.Contracts()
	if len(contracts) != len(StandardCapabilityContracts()) {
		t.Fatalf("契约数量不匹配 got=%d want=%d", len(contracts), len(StandardCapabilityContracts()))
	}
	for index := 1; index < len(contracts); index++ {
		if contracts[index-1].Key() >= contracts[index].Key() {
			t.Fatalf("契约未排序: %s >= %s", contracts[index-1].Key(), contracts[index].Key())
		}
	}
}
