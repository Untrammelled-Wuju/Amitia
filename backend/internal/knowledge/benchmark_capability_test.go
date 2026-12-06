package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/evaluation"
)

func capabilityBenchmarkPayload(t *testing.T, req BenchmarkRequest) []byte {
	t.Helper()
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("序列化基准请求失败: %v", err)
	}
	return payload
}

func capabilityBenchmarkRegistry(t *testing.T, search benchmarkSearchFunc) *evaluation.CapabilityRegistry {
	t.Helper()
	checker, err := NewBenchmarkCapabilityChecker(defaultRuntimeSettings(), search)
	if err != nil {
		t.Fatalf("构造基准能力检查器失败: %v", err)
	}
	registry, err := evaluation.NewCapabilityRegistry(checker)
	if err != nil {
		t.Fatalf("构造能力注册表失败: %v", err)
	}
	return registry
}

func TestBenchmarkCapabilityCheckerContractAndGuards(t *testing.T) {
	contract := evaluation.CapabilityContract{Kind: evaluation.CapabilityKindRetrieval, Name: evaluation.CapabilityContractSearch}
	checker, err := NewBenchmarkCapabilityChecker(defaultRuntimeSettings(), func(ctx context.Context, tenant string, req SearchRequest) (SearchResponse, error) {
		return SearchResponse{}, nil
	})
	if err != nil {
		t.Fatalf("构造检查器失败: %v", err)
	}
	got := checker.Contract()
	if got.Kind != contract.Kind || got.Name != contract.Name {
		t.Fatalf("契约不匹配 got=%s want=%s", got.Key(), contract.Key())
	}
	if _, err := NewBenchmarkCapabilityChecker(defaultRuntimeSettings(), nil); err == nil {
		t.Fatal("缺少检索函数应被拒绝")
	}
	_, err = checker.Check(context.Background(), evaluation.CapabilityRequest{Payload: capabilityBenchmarkPayload(t, BenchmarkRequest{
		K:     1,
		Cases: []BenchmarkCase{{Query: "q", ExpectedNoAnswer: true}},
	})})
	if err == nil || !strings.Contains(err.Error(), "tenantId") {
		t.Fatalf("缺少租户应返回原始错误，得到 %v", err)
	}
	var syntaxErr *json.SyntaxError
	_, err = checker.Check(context.Background(), evaluation.CapabilityRequest{
		Payload:  []byte("{not-json"),
		Metadata: map[string]string{BenchmarkCapabilityTenantMetadata: "tenant-1"},
	})
	if !errors.As(err, &syntaxErr) {
		t.Fatalf("非法负载应原样返回 JSON 语法错误，得到 %v", err)
	}
}

func TestBenchmarkCapabilityPassesWithProfessionalRetrievalMetrics(t *testing.T) {
	search := func(ctx context.Context, tenant string, req SearchRequest) (SearchResponse, error) {
		return SearchResponse{
			RetrievalLevel: RetrievalLevelFast,
			AnswerState:    AnswerStateSufficient,
			Sufficient:     true,
			Evidence:       []Evidence{{ID: "e1", SourceID: "s1", SourceRevision: 1}},
		}, nil
	}
	registry := capabilityBenchmarkRegistry(t, search)
	request := evaluation.CapabilityRequest{
		Payload:  capabilityBenchmarkPayload(t, BenchmarkRequest{K: 1, Cases: []BenchmarkCase{{ID: "c1", Query: "known", Relevant: []BenchmarkRelevantEvidence{{EvidenceID: "e1", Grade: 3}}, CitationEvidenceIDs: []string{"e1"}}}}),
		Metadata: map[string]string{BenchmarkCapabilityTenantMetadata: "tenant-1"},
	}
	verdict, err := registry.EvaluateWithGate(context.Background(), evaluation.CapabilityContract{Kind: evaluation.CapabilityKindRetrieval, Name: evaluation.CapabilityContractSearch}, request, evaluation.CapabilityGate{
		"recall":     {Min: capFloat64(1)},
		"mrr":        {Min: capFloat64(1)},
		"error_rate": {Max: capFloat64(0)},
	})
	if err != nil {
		t.Fatalf("基准能力评估失败: %v", err)
	}
	if !verdict.Passed {
		t.Fatalf("达标基准应通过: failures=%v", verdict.Failures)
	}
	for _, key := range []string{"recall", "mrr", "ndcg", "context_precision", "context_recall", "no_answer_accuracy", "citation_precision", "citation_recall", "grounded", "error_rate", "p95_latency_ms"} {
		if _, ok := verdict.Observation.Metrics[key]; !ok {
			t.Fatalf("专业指标 %s 缺失: %v", key, verdict.Observation.Metrics)
		}
	}
}

func TestBenchmarkCapabilityErrorCaseNeverPasses(t *testing.T) {
	rawErr := errors.New("retrieval backend down")
	search := func(ctx context.Context, tenant string, req SearchRequest) (SearchResponse, error) {
		return SearchResponse{}, rawErr
	}
	req := BenchmarkRequest{
		K:     1,
		Gate:  BenchmarkGate{MaxErrorRate: capFloat64(0)},
		Cases: []BenchmarkCase{{ID: "c1", Query: "known", Relevant: []BenchmarkRelevantEvidence{{EvidenceID: "e1", Grade: 3}}}},
	}
	resp, err := runRetrievalBenchmark(context.Background(), "tenant-1", req, defaultRuntimeSettings(), search)
	if err != nil {
		t.Fatalf("基准执行返回错误: %v", err)
	}
	if resp.Summary.Passed {
		t.Fatalf("含错误用例的基准不得通过: %+v", resp.Summary)
	}
	if resp.Summary.ErrorCases != 1 || len(resp.Results) != 1 || strings.TrimSpace(resp.Results[0].Error) == "" {
		t.Fatalf("错误用例未保留原始错误: %+v", resp)
	}
	if !containsString(resp.Results[0].Violations, "search_error") {
		t.Fatalf("错误用例缺少 search_error: %v", resp.Results[0].Violations)
	}

	registry := capabilityBenchmarkRegistry(t, search)
	verdict, err := registry.EvaluateWithGate(context.Background(), evaluation.CapabilityContract{Kind: evaluation.CapabilityKindRetrieval, Name: evaluation.CapabilityContractSearch}, evaluation.CapabilityRequest{
		Payload:  capabilityBenchmarkPayload(t, req),
		Metadata: map[string]string{BenchmarkCapabilityTenantMetadata: "tenant-1"},
	}, evaluation.CapabilityGate{"error_rate": {Max: capFloat64(0)}})
	if err != nil {
		t.Fatalf("基准能力评估返回错误: %v", err)
	}
	if verdict.Passed || !verdict.Observation.Errored {
		t.Fatalf("错误指标不得判定通过: passed=%t errored=%t failures=%v", verdict.Passed, verdict.Observation.Errored, verdict.Failures)
	}
	if !containsString(verdict.Failures, "capability_error") {
		t.Fatalf("缺少 capability_error: %v", verdict.Failures)
	}
	if verdict.Observation.Error != rawErr.Error() {
		t.Fatalf("原始错误未透传: got %q want %q", verdict.Observation.Error, rawErr.Error())
	}
}

func TestBenchmarkCapabilityKeepsNoAnswerAndCitationSpecialization(t *testing.T) {
	calls := 0
	search := func(ctx context.Context, tenant string, req SearchRequest) (SearchResponse, error) {
		calls++
		if calls == 1 {
			return SearchResponse{
				RetrievalLevel: RetrievalLevelDeep,
				AnswerState:    AnswerStateSufficient,
				Sufficient:     true,
				Evidence:       []Evidence{{ID: "e1", SourceID: "s1", SourceRevision: 1}},
			}, nil
		}
		return SearchResponse{RetrievalLevel: RetrievalLevelFast, AnswerState: AnswerStateInsufficient, Sufficient: false}, nil
	}
	req := BenchmarkRequest{
		K: 1,
		Cases: []BenchmarkCase{
			{ID: "positive", Query: "known", Relevant: []BenchmarkRelevantEvidence{{EvidenceID: "e1", Grade: 3}}, CitationEvidenceIDs: []string{"e1"}},
			{ID: "no-answer", Query: "unknown", ExpectedNoAnswer: true},
		},
	}
	resp, err := runRetrievalBenchmark(context.Background(), "tenant-1", req, defaultRuntimeSettings(), search)
	if err != nil {
		t.Fatalf("基准执行失败: %v", err)
	}
	observation := BenchmarkCapabilityObservation(resp)
	if observation.Errored || observation.Error != "" {
		t.Fatalf("无错误基准被误判错误: errored=%t error=%q", observation.Errored, observation.Error)
	}
	if got := observation.Metrics["no_answer_accuracy"]; got != 1 {
		t.Fatalf("无答案准确率指标丢失: %v", observation.Metrics)
	}
	if got := observation.Metrics["citation_recall"]; got != 1 {
		t.Fatalf("引用召回指标丢失: %v", observation.Metrics)
	}
	if got := observation.Metrics["context_recall"]; got != 1 {
		t.Fatalf("上下文召回指标丢失: %v", observation.Metrics)
	}
	if len(resp.Results[0].Violations) != 0 {
		t.Fatalf("达标用例不应带违规项: %v", resp.Results[0].Violations)
	}
}

func capFloat64(value float64) *float64 { return &value }

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
