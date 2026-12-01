//go:build rsi_bench

package knowledge

import (
	"context"
	"fmt"
	"strings"
)

func RunBenchmarkForEvaluation(ctx context.Context, tenantID string, req BenchmarkRequest, settings runtimeSettings, search benchmarkSearchFunc) (BenchmarkResponse, error) {
	if search == nil {
		return BenchmarkResponse{}, fmt.Errorf("评估适配器缺少检索函数")
	}
	if strings.TrimSpace(tenantID) == "" {
		return BenchmarkResponse{}, fmt.Errorf("评估适配器缺少租户范围")
	}
	response, err := runRetrievalBenchmark(ctx, tenantID, req, settings, search)
	if err != nil {
		return BenchmarkResponse{}, fmt.Errorf("领域评估基准执行失败: %w", err)
	}
	return response, nil
}

func DomainVector(resp BenchmarkResponse) map[string]float64 {
	summary := resp.Summary
	return map[string]float64{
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
}
