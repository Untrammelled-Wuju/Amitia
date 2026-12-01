//go:build rsi_bench

package knowledge

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func m16CBenchmarkRequest() BenchmarkRequest {
	return BenchmarkRequest{
		K: 5,
		Cases: []BenchmarkCase{
			{
				ID:                  "case-1",
				Scenario:            "faq",
				Query:               "如何回滚知识库 revision",
				Relevant:            []BenchmarkRelevantEvidence{{EvidenceID: "ev-1", SourceID: "src-1", SourceRevision: 3}},
				CitationEvidenceIDs: []string{"ev-1"},
			},
		},
	}
}

func m16CBenchmarkSearch(captured *[]SearchRequest) benchmarkSearchFunc {
	return func(ctx context.Context, tenantID string, req SearchRequest) (SearchResponse, error) {
		if err := ctx.Err(); err != nil {
			return SearchResponse{}, err
		}
		if captured != nil {
			*captured = append(*captured, req)
		}
		return SearchResponse{
			Evidence: []Evidence{{
				ID:             "ev-1",
				SourceType:     "file",
				SourceID:       "src-1",
				SourceRevision: 3,
				Title:          "revision rollback",
				Content:        "回滚 revision 的步骤",
			}},
			Sufficient:  true,
			AnswerState: AnswerStateSufficient,
		}, nil
	}
}

func TestM16CS02AdapterRunsWithoutPersistence(t *testing.T) {
	settings := defaultRuntimeSettings()
	response, err := RunBenchmarkForEvaluation(context.Background(), "tenant-a", m16CBenchmarkRequest(), settings, m16CBenchmarkSearch(nil))
	if err != nil {
		t.Fatalf("适配器执行失败: %v", err)
	}
	summary := response.Summary
	if summary.Cases != 1 || summary.PositiveCases != 1 || len(response.Results) != 1 {
		t.Fatalf("基准统计错误 cases=%d positive=%d results=%d", summary.Cases, summary.PositiveCases, len(response.Results))
	}
	if summary.RecallAtK != 1 || summary.MRR != 1 || summary.NDCGAtK != 1 {
		t.Fatalf("正例指标错误 recall=%v mrr=%v ndcg=%v", summary.RecallAtK, summary.MRR, summary.NDCGAtK)
	}
	if !summary.Passed || summary.FailedCases != 0 || len(summary.Violations) != 0 {
		t.Fatalf("基准应通过 passed=%t failed=%d violations=%v", summary.Passed, summary.FailedCases, summary.Violations)
	}
	if summary.ConfigHash != settings.ConfigHash {
		t.Fatalf("配置摘要不一致 %s != %s", summary.ConfigHash, settings.ConfigHash)
	}
	if response.Results[0].ID != "case-1" || len(response.Results[0].EvidenceIDs) != 1 {
		t.Fatalf("用例结果错误 %+v", response.Results[0])
	}
}

func TestM16CS02AdapterSkipsTrace(t *testing.T) {
	var captured []SearchRequest
	if _, err := RunBenchmarkForEvaluation(context.Background(), "tenant-a", m16CBenchmarkRequest(), defaultRuntimeSettings(), m16CBenchmarkSearch(&captured)); err != nil {
		t.Fatalf("适配器执行失败: %v", err)
	}
	if len(captured) != 1 {
		t.Fatalf("检索调用数=%d", len(captured))
	}
	for index, req := range captured {
		if !req.SkipTrace {
			t.Fatalf("第 %d 次检索 SkipTrace 必须为 true", index+1)
		}
		if req.Limit < 5 {
			t.Fatalf("检索 limit=%d 未对齐 k", req.Limit)
		}
	}
	source, err := os.ReadFile("benchmark.go")
	if err != nil {
		t.Fatalf("读取基准源码失败: %v", err)
	}
	if !strings.Contains(string(source), "SkipTrace: true") {
		t.Fatal("基准检索必须固定 SkipTrace: true 字面量")
	}
}

func TestM16CS02DomainVectorMatchesSummary(t *testing.T) {
	response, err := RunBenchmarkForEvaluation(context.Background(), "tenant-a", m16CBenchmarkRequest(), defaultRuntimeSettings(), m16CBenchmarkSearch(nil))
	if err != nil {
		t.Fatalf("适配器执行失败: %v", err)
	}
	vector := DomainVector(response)
	summary := response.Summary
	checks := map[string]float64{
		"recall":             summary.RecallAtK,
		"mrr":                summary.MRR,
		"ndcg":               summary.NDCGAtK,
		"context_precision":  summary.ContextPrecision,
		"context_recall":     summary.ContextRecall,
		"no_answer_accuracy": summary.NoAnswerAccuracy,
		"citation_precision": summary.CitationPrecision,
		"citation_recall":    summary.CitationRecall,
		"grounded":           summary.Groundedness,
		"error_rate":         summary.ErrorRate,
		"p95_latency_ms":     float64(summary.P95LatencyMs),
		"cases":              float64(summary.Cases),
	}
	if len(vector) != len(checks) {
		t.Fatalf("向量字段数=%d want %d", len(vector), len(checks))
	}
	for key, want := range checks {
		got, ok := vector[key]
		if !ok {
			t.Fatalf("向量缺少字段 %s", key)
		}
		if got != want {
			t.Fatalf("向量字段 %s=%v want %v", key, got, want)
		}
	}
	vector["recall"] = 0
	if DomainVector(response)["recall"] != summary.RecallAtK {
		t.Fatal("领域向量必须是只读映射")
	}
}

func TestM16CS02AdapterSourceGuard(t *testing.T) {
	source, err := os.ReadFile("benchmark_eval_adapter.go")
	if err != nil {
		t.Fatalf("读取适配器源码失败: %v", err)
	}
	body := string(source)
	if !strings.HasPrefix(body, "//go:build rsi_bench") {
		t.Fatal("适配器必须放在 rsi_bench 构建标签内")
	}
	for _, forbidden := range []string{"RecordBenchmarkRun", "s.repo", "AutoMigrate", "database/sql", "net/http", "RunBenchmark("} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("适配器不得包含 %s", forbidden)
		}
	}
	for _, required := range []string{"runRetrievalBenchmark", "func RunBenchmarkForEvaluation(", "func DomainVector(", "benchmarkSearchFunc", "runtimeSettings"} {
		if !strings.Contains(body, required) {
			t.Fatalf("适配器缺少 %s", required)
		}
	}
}

func TestM16CS02AdapterRejectsInvalidInput(t *testing.T) {
	settings := defaultRuntimeSettings()
	if _, err := RunBenchmarkForEvaluation(context.Background(), "tenant-a", m16CBenchmarkRequest(), settings, nil); err == nil {
		t.Fatal("缺少检索函数必须报错")
	}
	if _, err := RunBenchmarkForEvaluation(context.Background(), "  ", m16CBenchmarkRequest(), settings, m16CBenchmarkSearch(nil)); err == nil {
		t.Fatal("缺少租户必须报错")
	}
	empty := BenchmarkRequest{}
	if _, err := RunBenchmarkForEvaluation(context.Background(), "tenant-a", empty, settings, m16CBenchmarkSearch(nil)); err == nil || !strings.Contains(err.Error(), "benchmark cases required") {
		t.Fatalf("空用例必须原样透传校验错误: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunBenchmarkForEvaluation(cancelled, "tenant-a", m16CBenchmarkRequest(), settings, m16CBenchmarkSearch(nil)); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消上下文必须透传: %v", err)
	}
}
