package policy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/meta"
)

func p06Int64(value int64) *int64 {
	return &value
}

func p06Float(value float64) *float64 {
	return &value
}

func p06Trace(root string) SearchTrace {
	return SearchTrace{
		RootID: root,
		Nodes: []SearchNode{
			{
				ID:               root,
				Attempt:          1,
				Order:            1,
				CandidateCount:   2,
				BudgetAllocation: map[string]int64{"max_cost_micro": 500},
				Unexplored:       []string{"cand-a", "cand-b"},
			},
			{
				ID:                "cand-a",
				ParentID:          root,
				CandidatePolicyID: "policy-a",
				ParentVersion:     "rev-1",
				Attempt:           1,
				Order:             2,
				ObservedCostMicro: p06Int64(0),
				OutcomeMetric:     p06Float(0.75),
				CandidateCount:    1,
				BudgetAllocation:  map[string]int64{"per_node_cost_micro": 100},
			},
			{
				ID:                "cand-b",
				ParentID:          root,
				CandidatePolicyID: "policy-b",
				ParentVersion:     "rev-1",
				Attempt:           1,
				Order:             3,
				CostUnknown:       true,
				FailureReason:     "hard_gate_failed: raw provider error",
				CandidateCount:    1,
			},
		},
	}
}

func p06Record(root, goal string) SearchTraceRecord {
	return SearchTraceRecord{
		RootID:            root,
		GoalID:            goal,
		CandidatePolicyID: "run-policy",
		CreatedAt:         time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC),
		Trace:             p06Trace(root),
	}
}

func TestP06TraceStoreRestartRoundTrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "search-traces.jsonl")
	store, err := OpenJSONFileTraceStore(path)
	if err != nil {
		t.Fatalf("打开轨迹存储失败: %v", err)
	}
	first := p06Record("root-a", "goal-1")
	second := p06Record("root-b", "goal-1")
	if err := store.Append(ctx, first); err != nil {
		t.Fatalf("追加首条轨迹失败: %v", err)
	}
	if err := store.Append(ctx, second); err != nil {
		t.Fatalf("追加次条轨迹失败: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("关闭首个存储失败: %v", err)
	}

	reopened, err := OpenJSONFileTraceStore(path)
	if err != nil {
		t.Fatalf("重建轨迹存储失败: %v", err)
	}
	defer reopened.Close()
	records, total, err := reopened.List(ctx, "goal-1", 10, 0)
	if err != nil {
		t.Fatalf("重启后读取历史失败: %v", err)
	}
	if total != 2 || len(records) != 2 {
		t.Fatalf("重启后历史数量错误: total=%d len=%d", total, len(records))
	}
	got := records[0]
	if got.RootID != "root-a" || got.GoalID != "goal-1" || got.CandidatePolicyID != "run-policy" {
		t.Fatalf("记录元数据丢失: %+v", got)
	}
	if !got.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("创建时间丢失: %v != %v", got.CreatedAt, first.CreatedAt)
	}
	knownNode := got.Trace.Nodes[1]
	if knownNode.CandidatePolicyID != "policy-a" || knownNode.ParentVersion != "rev-1" {
		t.Fatalf("候选策略或父版本丢失: %+v", knownNode)
	}
	if knownNode.ObservedCostMicro == nil || *knownNode.ObservedCostMicro != 0 {
		t.Fatalf("真实零成本未往返: %+v", knownNode.ObservedCostMicro)
	}
	if knownNode.OutcomeMetric == nil || *knownNode.OutcomeMetric != 0.75 {
		t.Fatalf("结果指标未往返: %+v", knownNode.OutcomeMetric)
	}
	if knownNode.CandidateCount != 1 || knownNode.BudgetAllocation["per_node_cost_micro"] != 100 {
		t.Fatalf("候选数量或预算分配丢失: %+v", knownNode)
	}
	unknownNode := got.Trace.Nodes[2]
	if !unknownNode.CostUnknown || unknownNode.ObservedCostMicro != nil {
		t.Fatalf("未知成本未被区分保存: %+v", unknownNode)
	}
	if unknownNode.FailureReason != "hard_gate_failed: raw provider error" {
		t.Fatalf("原始失败原因丢失: %q", unknownNode.FailureReason)
	}

	fetched, err := reopened.Get(ctx, "root-b")
	if err != nil {
		t.Fatalf("按根标识读取失败: %v", err)
	}
	if fetched.RootID != "root-b" || len(fetched.Trace.Nodes) != 3 {
		t.Fatalf("按根标识读取结果错误: %+v", fetched)
	}
	if _, err := reopened.Get(ctx, "root-missing"); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("缺失轨迹应返回输入错误: %v", err)
	}
}

func TestP06TraceStoreCorruptRecordReturnsRawError(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "corrupt.jsonl")
	valid := p06Record("root-good", "goal-1")
	raw, err := json.Marshal(valid)
	if err != nil {
		t.Fatalf("序列化合法记录失败: %v", err)
	}
	content := append(raw, '\n')
	content = append(content, []byte("{\"rootId\": broken\n")...)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("写入损坏文件失败: %v", err)
	}
	store, err := OpenJSONFileTraceStore(path)
	if err != nil {
		t.Fatalf("打开损坏存储失败: %v", err)
	}
	defer store.Close()

	records, _, err := store.List(ctx, "", 10, 0)
	if err == nil {
		t.Fatalf("损坏记录被静默跳过: %v", records)
	}
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &syntaxErr) {
		t.Fatalf("应原样透传 JSON 解析错误: %v", err)
	}
	if !strings.Contains(err.Error(), "第 2 行") || !strings.Contains(err.Error(), "invalid character") {
		t.Fatalf("解析错误缺少行号或原始信息: %v", err)
	}
	if _, err := store.Get(ctx, "root-good"); err == nil {
		t.Fatal("Get 路径也丢弃了解析错误")
	}
}

func TestP06TraceStorePaginationAndGoalFilter(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "paged.jsonl")
	store, err := OpenJSONFileTraceStore(path)
	if err != nil {
		t.Fatalf("打开轨迹存储失败: %v", err)
	}
	for index := 1; index <= 5; index++ {
		root := "root-" + string(rune('0'+index))
		if err := store.Append(ctx, p06Record(root, "goal-page")); err != nil {
			t.Fatalf("追加第 %d 条失败: %v", index, err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("关闭存储失败: %v", err)
	}
	reopened, err := OpenJSONFileTraceStore(path)
	if err != nil {
		t.Fatalf("重建存储失败: %v", err)
	}
	defer reopened.Close()
	page, total, err := reopened.List(ctx, "goal-page", 2, 1)
	if err != nil {
		t.Fatalf("分页读取失败: %v", err)
	}
	if total != 5 || len(page) != 2 {
		t.Fatalf("分页总数错误: total=%d len=%d", total, len(page))
	}
	if page[0].RootID != "root-2" || page[1].RootID != "root-3" {
		t.Fatalf("分页偏移错误: %s,%s", page[0].RootID, page[1].RootID)
	}
	other, otherTotal, err := reopened.List(ctx, "goal-other", 10, 0)
	if err != nil {
		t.Fatalf("跨目标查询失败: %v", err)
	}
	if otherTotal != 0 || len(other) != 0 {
		t.Fatalf("目标过滤失效: total=%d len=%d", otherTotal, len(other))
	}
}

func TestP06TraceStoreAppendRejectsInvalidTrace(t *testing.T) {
	ctx := context.Background()
	store, err := OpenJSONFileTraceStore(filepath.Join(t.TempDir(), "invalid.jsonl"))
	if err != nil {
		t.Fatalf("打开轨迹存储失败: %v", err)
	}
	defer store.Close()
	bad := p06Record("root-bad", "goal-1")
	bad.Trace.Nodes[1].Order = 0
	if err := store.Append(ctx, bad); !errors.Is(err, meta.ErrMetaInput) {
		t.Fatalf("非法轨迹应返回输入错误: %v", err)
	}
}
