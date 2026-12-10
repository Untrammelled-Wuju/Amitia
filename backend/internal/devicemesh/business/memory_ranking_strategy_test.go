package business

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

var rsiR0403CommitSeq atomic.Int64

func nextR0403CommitScope(scope coordination.ExecutionScope) coordination.ExecutionScope {
	scope.RequestID = fmt.Sprintf("%s-r0403-%d", scope.RequestID, rsiR0403CommitSeq.Add(1))
	return scope
}

func applyMemoryRankerStrategySnapshot(t *testing.T, db *sql.DB, scope coordination.ExecutionScope, snapshot MemoryRankerStrategySnapshot, revision int64) {
	t.Helper()
	_, err := coordination.NewOwnershipStore(db, scope.ResourceOwnerID).Apply(t.Context(), coordination.Commit{Scope: nextR0403CommitScope(scope), Mutations: []coordination.Mutation{{
		Kind: "checkpoint", ID: MemoryRankerStrategyResourceID(MemoryRankerStrategyTarget), RoleID: scope.RoleID,
		ExpectedRevision: revision, Body: body(snapshot),
	}}})
	if err != nil {
		t.Fatalf("写入记忆排名策略快照: %v", err)
	}
}

func dropMemoryRankerStrategySnapshot(t *testing.T, db *sql.DB, scope coordination.ExecutionScope, revision int64) {
	t.Helper()
	_, err := coordination.NewOwnershipStore(db, scope.ResourceOwnerID).Apply(t.Context(), coordination.Commit{Scope: nextR0403CommitScope(scope), Mutations: []coordination.Mutation{{
		Kind: "checkpoint", ID: MemoryRankerStrategyResourceID(MemoryRankerStrategyTarget), RoleID: scope.RoleID,
		ExpectedRevision: revision, Deleted: true, Body: body(nil),
	}}})
	if err != nil {
		t.Fatalf("回退记忆排名策略快照: %v", err)
	}
}

func seedMemoryWithVector(t *testing.T, db *sql.DB, scope coordination.ExecutionScope, id, value string, importance int, vector []float32) {
	t.Helper()
	mutations := []coordination.Mutation{
		{Kind: "memory", ID: id, RoleID: scope.RoleID, Body: json.RawMessage(`{"key":"` + id + `","content":{"value":"` + value + `","importance":` + jsonNumberLiteral(importance) + `,"source":"manual"}}`)},
		{Kind: "vector", ID: "v-" + id, RoleID: scope.RoleID, SourceID: id, Body: json.RawMessage(`{"content":{"values":[` + jsonFloatLiteral(vector[0]) + `,` + jsonFloatLiteral(vector[1]) + `],"modelFingerprint":"model"}}`)},
	}
	if _, err := coordination.NewOwnershipStore(db, scope.ResourceOwnerID).Apply(t.Context(), coordination.Commit{Scope: nextR0403CommitScope(scope), Mutations: mutations}); err != nil {
		t.Fatalf("种子记忆 %s: %v", id, err)
	}
}

func jsonNumberLiteral(value int) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func jsonFloatLiteral(values ...float32) string {
	encoded, _ := json.Marshal(values)
	return strings.TrimSuffix(strings.TrimPrefix(string(encoded), "["), "]")
}

func memoryIDs(page MemoryManagementResponse) []string {
	ids := make([]string, 0, len(page.Resources))
	for _, resource := range page.Resources {
		ids = append(ids, resource.ID)
	}
	return ids
}

func TestRSIR0403MemoryRankerConsumesActiveStrategyVersion(t *testing.T) {
	engine, db, _, model := engineHarness(t)
	engine.model = &semanticTestModel{testModel: model}
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-r04-03-rank"}
	view, err := engine.Query(t.Context(), request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatal(err)
	}
	seedMemoryWithVector(t, db, view.Scope, "alpha", "铁观音茶", 0, []float32{1, 0})
	seedMemoryWithVector(t, db, view.Scope, "beta", "奶茶", 9, []float32{.6, .8})

	rank := func() []string {
		page, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Mode: "hybrid", Query: "茶", Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		return memoryIDs(page)
	}
	if got := rank(); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Fatalf("默认排名应 alpha>beta，实际 %v", got)
	}

	applyMemoryRankerStrategySnapshot(t, db, view.Scope, MemoryRankerStrategySnapshot{
		Target: MemoryRankerStrategyTarget, Version: "r1", ContractVersion: MemoryRankerStrategyContractVersion,
		SnapshotHash: "sha-r1", VectorWeight: .1, KeywordWeight: .8, RecencyWeight: .1, TopK: 5,
	}, 0)
	if got := rank(); len(got) != 2 || got[0] != "beta" || got[1] != "alpha" {
		t.Fatalf("策略 r1 应翻转排名为 beta>alpha，实际 %v", got)
	}
	page, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Mode: "hybrid", Query: "茶", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alpha", "beta"} {
		if page.ScoreDetails[id].StrategyVersion != "r1" {
			t.Fatalf("评分详情未回执 candidate version: %s=%q", id, page.ScoreDetails[id].StrategyVersion)
		}
	}

	dropMemoryRankerStrategySnapshot(t, db, view.Scope, 1)
	if got := rank(); len(got) != 2 || got[0] != "alpha" || got[1] != "beta" {
		t.Fatalf("回退后应恢复 alpha>beta，实际 %v", got)
	}
	page, err = engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Mode: "hybrid", Query: "茶", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if version := page.ScoreDetails["alpha"].StrategyVersion; version != "" {
		t.Fatalf("回退后不得残留策略版本: %q", version)
	}
}

func TestRSIR0403MemoryRankerTopKAndChatRecallPath(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-r04-03-topk"}
	view, err := engine.Query(t.Context(), request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"m1", "m2", "m3", "m4"} {
		if _, err := coordination.NewOwnershipStore(db, view.Scope.ResourceOwnerID).Apply(t.Context(), coordination.Commit{Scope: nextR0403CommitScope(view.Scope), Mutations: []coordination.Mutation{{
			Kind: "memory", ID: id, RoleID: view.Scope.RoleID,
			Body: json.RawMessage(`{"key":"` + id + `","content":{"value":"茶饮记录","importance":5,"source":"manual"}}`),
		}}}); err != nil {
			t.Fatal(err)
		}
	}

	search := func() MemoryManagementResponse {
		page, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Mode: "keyword", Query: "茶", Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	chatRecall := func() int {
		response, err := engine.MemoryTool(t.Context(), request, "query_memory", map[string]interface{}{"query": "茶", "mode": "keyword", "limit": 10})
		if err != nil {
			t.Fatal(err)
		}
		return len(response.Resources)
	}
	if page := search(); len(page.Resources) != 4 {
		t.Fatalf("默认应返回 4 条，实际 %d", len(page.Resources))
	}
	if n := chatRecall(); n != 4 {
		t.Fatalf("聊天召回默认应返回 4 条，实际 %d", n)
	}

	applyMemoryRankerStrategySnapshot(t, db, view.Scope, MemoryRankerStrategySnapshot{
		Target: MemoryRankerStrategyTarget, Version: "rsi-topk-1", ContractVersion: MemoryRankerStrategyContractVersion,
		VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2,
	}, 0)
	if page := search(); len(page.Resources) != 2 {
		t.Fatalf("策略 topK=2 应截断为 2 条，实际 %d", len(page.Resources))
	} else if version := page.ScoreDetails[page.Resources[0].ID].StrategyVersion; version != "rsi-topk-1" {
		t.Fatalf("TopK 生效但未回执 candidate version: %q", version)
	}
	if n := chatRecall(); n != 2 {
		t.Fatalf("聊天召回路径必须与策略消费一致，实际 %d 条", n)
	}

	dropMemoryRankerStrategySnapshot(t, db, view.Scope, 1)
	if page := search(); len(page.Resources) != 4 {
		t.Fatalf("回退后应恢复 4 条，实际 %d", len(page.Resources))
	}
	if n := chatRecall(); n != 4 {
		t.Fatalf("回退后聊天召回应恢复 4 条，实际 %d", n)
	}
}

func TestRSIR0403ExplicitStrategyOverridesFeedbackLearning(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-r04-03-feedback"}
	view, err := engine.Query(t.Context(), request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = coordination.NewOwnershipStore(db, view.Scope.ResourceOwnerID).Apply(t.Context(), coordination.Commit{Scope: nextR0403CommitScope(view.Scope), Mutations: []coordination.Mutation{{
		Kind: "checkpoint", ID: "memory-ranking-profile/" + view.Scope.RoleID, RoleID: view.Scope.RoleID,
		Body: body(memoryRankingProfile{Weights: memoryRankingWeights{Semantic: .5}, SampleCount: 7}),
	}}})
	if err != nil {
		t.Fatal(err)
	}

	learned, _, err := engine.memoryRankingProfile(t.Context(), view.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if learned.StrategyVersion != "" || learned.Weights.Semantic <= .9 {
		t.Fatalf("学习档案语义权重应约 0.917 且无策略版本: %+v", learned)
	}

	applyMemoryRankerStrategySnapshot(t, db, view.Scope, MemoryRankerStrategySnapshot{
		Target: MemoryRankerStrategyTarget, Version: "r3", ContractVersion: MemoryRankerStrategyContractVersion,
		VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 4,
	}, 0)
	explicit, _, err := engine.memoryRankingProfile(t.Context(), view.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if explicit.StrategyVersion != "r3" || explicit.StrategyTopK != 4 {
		t.Fatalf("显式策略版本/TopK 未生效: %+v", explicit)
	}
	if diff := explicit.Weights.Semantic - .469828; diff < -.0001 || diff > .0001 {
		t.Fatalf("显式策略未覆盖学习语义权重: got=%f want≈0.469828", explicit.Weights.Semantic)
	}

	mutation, err := engine.memoryRankingProfileMutation(t.Context(), view.Scope, map[string]json.RawMessage{}, "helpful", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var written memoryRankingProfile
	if err := json.Unmarshal(mutation.Body, &written); err != nil {
		t.Fatal(err)
	}
	if written.Weights.Semantic < .85 {
		t.Fatalf("反馈写入不得吸收显式策略权重: got=%f learned=%f", written.Weights.Semantic, learned.Weights.Semantic)
	}

	dropMemoryRankerStrategySnapshot(t, db, view.Scope, 1)
	restored, _, err := engine.memoryRankingProfile(t.Context(), view.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if restored.StrategyVersion != "" {
		t.Fatalf("回退后不得残留策略版本: %+v", restored)
	}
	if diff := restored.Weights.Semantic - learned.Weights.Semantic; diff < -.0001 || diff > .0001 {
		t.Fatalf("回退后学习权重未恢复: got=%f learned=%f", restored.Weights.Semantic, learned.Weights.Semantic)
	}
}

func TestRSIR0403InvalidStrategySnapshotRejected(t *testing.T) {
	for _, tc := range []struct {
		name     string
		snapshot MemoryRankerStrategySnapshot
		want     string
	}{
		{"目标错位", MemoryRankerStrategySnapshot{Target: "knowledge.search", Version: "r1", ContractVersion: MemoryRankerStrategyContractVersion, VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2}, "目标不匹配"},
		{"契约版本错位", MemoryRankerStrategySnapshot{Target: MemoryRankerStrategyTarget, Version: "r1", ContractVersion: "strategy-v9", VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2}, "契约版本不匹配"},
		{"权重非正", MemoryRankerStrategySnapshot{Target: MemoryRankerStrategyTarget, Version: "r1", ContractVersion: MemoryRankerStrategyContractVersion, VectorWeight: 0, KeywordWeight: 0, RecencyWeight: 0, TopK: 2}, "权重非法"},
		{"TopK 越界", MemoryRankerStrategySnapshot{Target: MemoryRankerStrategyTarget, Version: "r1", ContractVersion: MemoryRankerStrategyContractVersion, VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 201}, "越界"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine, db, _, _ := engineHarness(t)
			request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-r04-03-invalid"}
			view, err := engine.Query(t.Context(), request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
			if err != nil {
				t.Fatal(err)
			}
			applyMemoryRankerStrategySnapshot(t, db, view.Scope, tc.snapshot, 0)
			if _, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Mode: "keyword", Query: "茶", Limit: 1}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("非法快照应原样报错并含 %q: %v", tc.want, err)
			}
			dropMemoryRankerStrategySnapshot(t, db, view.Scope, 1)
		})
	}
}

// memoryRankerCheckpointStubPort 记录写侧收到的 mutation，并可注入 CAS 冲突。
type memoryRankerCheckpointStubPort struct {
	resource *coordination.Resource
	commit   func(context.Context, coordination.Mutation) error
	last     *coordination.Mutation
}

func (p *memoryRankerCheckpointStubPort) Resource(context.Context, coordination.ExecutionScope, string, string) (*coordination.Resource, error) {
	return p.resource, nil
}

func (p *memoryRankerCheckpointStubPort) Commit(_ context.Context, commit coordination.Commit) (coordination.Acknowledgement, error) {
	p.last = &commit.Mutations[0]
	if p.commit != nil {
		return coordination.Acknowledgement{}, p.commit(context.Background(), commit.Mutations[0])
	}
	return coordination.Acknowledgement{}, nil
}

func TestWriteMemoryRankerStrategyCheckpointRequiresValidatedSnapshot(t *testing.T) {
	port := &memoryRankerCheckpointStubPort{}
	snapshot := MemoryRankerStrategySnapshot{
		Target: MemoryRankerStrategyTarget, Version: "w-r1", ContractVersion: MemoryRankerStrategyContractVersion,
		VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 0,
	}
	scope := coordination.ExecutionScope{SpaceID: "core", ResourceOwnerID: "a", RoleID: "role", RequestID: "write-rank"}
	err := WriteMemoryRankerStrategyCheckpoint(t.Context(), port, scope, snapshot)
	if err == nil || !strings.Contains(err.Error(), "越界") {
		t.Fatalf("非法快照必须原样拒绝: %v", err)
	}
	if port.last != nil {
		t.Fatalf("非法快照不得产生 mutation: %+v", port.last)
	}
}

func TestWriteMemoryRankerStrategyCheckpointUsesCASAndIsIdempotent(t *testing.T) {
	port := &memoryRankerCheckpointStubPort{}
	scope := coordination.ExecutionScope{SpaceID: "core", ResourceOwnerID: "a", RoleID: "role", RequestID: "write-rank"}
	snapshot := MemoryRankerStrategySnapshot{
		Target: MemoryRankerStrategyTarget, Version: "w-r1", ContractVersion: MemoryRankerStrategyContractVersion,
		SnapshotHash: "sha-w-r1", VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 5,
	}
	if err := WriteMemoryRankerStrategyCheckpoint(t.Context(), port, scope, snapshot); err != nil {
		t.Fatalf("首次写入: %v", err)
	}
	if port.last == nil || port.last.Kind != "checkpoint" ||
		port.last.ID != MemoryRankerStrategyResourceID(MemoryRankerStrategyTarget) ||
		port.last.RoleID != "role" || port.last.ExpectedRevision != 0 {
		t.Fatalf("首次写入 mutation 不符: %+v", port.last)
	}
	encoded, _ := json.Marshal(snapshot)
	port.resource = &coordination.Resource{Kind: "checkpoint", ID: port.last.ID, RoleID: "role", Revision: 1, Body: encoded}
	port.last = nil
	if err := WriteMemoryRankerStrategyCheckpoint(t.Context(), port, scope, snapshot); err != nil {
		t.Fatalf("同内容重放: %v", err)
	}
	if port.last != nil {
		t.Fatalf("同内容必须幂等跳过 commit: %+v", port.last)
	}

	previous, _ := json.Marshal(MemoryRankerStrategySnapshot{
		Target: MemoryRankerStrategyTarget, Version: "w-r0", ContractVersion: MemoryRankerStrategyContractVersion,
		VectorWeight: .4, KeywordWeight: .4, RecencyWeight: .2, TopK: 5,
	})
	port.resource = &coordination.Resource{Kind: "checkpoint", ID: MemoryRankerStrategyResourceID(MemoryRankerStrategyTarget), RoleID: "role", Revision: 3, Body: previous}
	port.commit = func(context.Context, coordination.Mutation) error {
		return fmt.Errorf("stale write: %w", coordination.ErrResourceVersion)
	}
	err := WriteMemoryRankerStrategyCheckpoint(t.Context(), port, scope, snapshot)
	if !errors.Is(err, coordination.ErrResourceVersion) {
		t.Fatalf("CAS 冲突必须原样上抛: %v", err)
	}
}

// TestEngineWriteMemoryRankerStrategyClosesRecallLoop 用真实 Engine 验证写侧与召回侧
// 作用域一致：写入 checkpoint 后 SearchOwnedMemories 立即回执该版本，且同内容重放不涨 revision。
func TestEngineWriteMemoryRankerStrategyClosesRecallLoop(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-write-rank-recall"}
	view, err := engine.Query(t.Context(), request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatal(err)
	}
	seedMemoryWithVector(t, db, view.Scope, "alpha", "铁观音茶", 5, []float32{1, 0})

	snapshot := MemoryRankerStrategySnapshot{
		Target: MemoryRankerStrategyTarget, Version: "w-r2", ContractVersion: MemoryRankerStrategyContractVersion,
		SnapshotHash: "sha-w-r2", VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 5,
	}
	if err := engine.WriteMemoryRankerStrategy(t.Context(), request, snapshot); err != nil {
		t.Fatalf("write strategy checkpoint: %v", err)
	}
	store := coordination.NewOwnershipStore(db, view.Scope.ResourceOwnerID)
	stored, err := store.Get(t.Context(), "checkpoint", MemoryRankerStrategyResourceID(MemoryRankerStrategyTarget))
	if err != nil || stored == nil || stored.Revision != 1 {
		t.Fatalf("checkpoint=%+v err=%v want revision 1", stored, err)
	}

	page, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Mode: "keyword", Query: "茶", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got := page.ScoreDetails["alpha"].StrategyVersion; got != "w-r2" {
		t.Fatalf("召回未回执写入版本: %q", got)
	}

	if err := engine.WriteMemoryRankerStrategy(t.Context(), request, snapshot); err != nil {
		t.Fatalf("replay write: %v", err)
	}
	replayed, err := store.Get(t.Context(), "checkpoint", MemoryRankerStrategyResourceID(MemoryRankerStrategyTarget))
	if err != nil || replayed == nil || replayed.Revision != 1 {
		t.Fatalf("同内容重放不得增长 revision: %+v err=%v", replayed, err)
	}
}
