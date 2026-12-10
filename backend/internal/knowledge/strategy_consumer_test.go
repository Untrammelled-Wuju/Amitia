package knowledge

import (
	"context"
	"testing"
	"time"
)

type staticKnowledgeStrategySource struct {
	strategy KnowledgeSearchStrategy
	active   bool
}

func (s staticKnowledgeStrategySource) ActiveKnowledgeSearchStrategy(context.Context) (KnowledgeSearchStrategy, bool) {
	return s.strategy, s.active
}

func r0403AdaptingStrategy(version string, topK int) KnowledgeSearchStrategy {
	return KnowledgeSearchStrategy{
		Target: "core.strategy", Version: version, ContractVersion: RetrievalStrategyContractVersion,
		ConsumerKey: KnowledgeSearchConsumerKey, SnapshotHash: "sha-" + version,
		VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: topK,
	}
}

func TestRSIR0403ResolveKnowledgeSearchStrategyFixedWeights(t *testing.T) {
	req := SearchRequest{Query: "固定查询", Limit: 8, DenseWeight: 1, SparseWeight: 1}
	gotReq, gotLimit, version := ResolveKnowledgeSearchStrategy(req, 8, r0403AdaptingStrategy("r1", 2), true)
	if gotReq.DenseWeight != .5 || gotReq.SparseWeight != .3 {
		t.Fatalf("固定权重未映射: dense=%f sparse=%f", gotReq.DenseWeight, gotReq.SparseWeight)
	}
	if gotLimit != 2 || version != "r1" {
		t.Fatalf("TopK/版本未生效: limit=%d version=%q", gotLimit, version)
	}

	for _, tc := range []struct {
		name     string
		strategy KnowledgeSearchStrategy
		active   bool
	}{
		{"未激活", r0403AdaptingStrategy("r1", 2), false},
		{"记忆排名目标", KnowledgeSearchStrategy{Target: "memory.ranker", Version: "r1", ContractVersion: RetrievalStrategyContractVersion, ConsumerKey: KnowledgeSearchConsumerKey, VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2}, true},
		{"工具排序目标", KnowledgeSearchStrategy{Target: "tools.ranking", Version: "r1", ContractVersion: RetrievalStrategyContractVersion, ConsumerKey: KnowledgeSearchConsumerKey, VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2}, true},
		{"消费者键错位", KnowledgeSearchStrategy{Target: "core.strategy", Version: "r1", ContractVersion: RetrievalStrategyContractVersion, ConsumerKey: "capability.tool_ranking", VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2}, true},
		{"契约版本错位", KnowledgeSearchStrategy{Target: "core.strategy", Version: "r1", ContractVersion: "strategy-v2", ConsumerKey: KnowledgeSearchConsumerKey, VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2}, true},
		{"权重总和为零", KnowledgeSearchStrategy{Target: "core.strategy", Version: "r1", ContractVersion: RetrievalStrategyContractVersion, ConsumerKey: KnowledgeSearchConsumerKey, VectorWeight: 0, KeywordWeight: 0, RecencyWeight: 0, TopK: 2}, true},
		{"TopK 越界", KnowledgeSearchStrategy{Target: "core.strategy", Version: "r1", ContractVersion: RetrievalStrategyContractVersion, ConsumerKey: KnowledgeSearchConsumerKey, VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 201}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotReq, gotLimit, version := ResolveKnowledgeSearchStrategy(req, 8, tc.strategy, tc.active)
			if gotReq.DenseWeight != 1 || gotReq.SparseWeight != 1 || gotLimit != 8 || version != "" {
				t.Fatalf("不适配策略不得被消费: req=%+v limit=%d version=%q", gotReq, gotLimit, version)
			}
		})
	}
}

func seedR0403Chunk(t *testing.T, repo *Repository, tenantID, sourceID, unitID, chunkID, content string, created, updated time.Time) Chunk {
	t.Helper()
	unit := seedReaderUnit(t, repo, tenantID, sourceID, 1, 0, unitID, content, `{"page":1}`)
	chunk := Chunk{
		ID: chunkID, TenantID: tenantID, SourceID: sourceID, SourceRevision: 1, UnitID: unit.ID,
		ChunkIndex: 0, Content: content, EmbeddingText: content, LocatorJSON: `{"page":1}`, MetadataJSON: `{}`,
		Checksum: "sum-" + chunkID, EmbeddingVersion: "active", IndexVersion: DefaultIndexVersion, Status: "indexed",
		CreatedAt: created, UpdatedAt: updated,
	}
	if err := repo.DB().Create(&chunk).Error; err != nil {
		t.Fatalf("seed chunk %s: %v", chunkID, err)
	}
	return chunk
}

func evidenceIDs(resp SearchResponse) []string {
	ids := make([]string, 0, len(resp.Evidence))
	for _, item := range resp.Evidence {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestRSIR0403KnowledgeSearchConsumesCandidateVersionAndRollback(t *testing.T) {
	repo := newKnowledgeTestRepository(t)
	seedReadableKnowledgeSource(t, repo, "tenant-r0403", "source-r0403", 1, RevisionStatusReady)
	now := time.Now().UTC()
	seedR0403Chunk(t, repo, "tenant-r0403", "source-r0403", "u-old", "c-old", "beta beta alpha alpha", now.Add(-48*time.Hour), now.Add(-48*time.Hour))
	seedR0403Chunk(t, repo, "tenant-r0403", "source-r0403", "u-new", "c-new", "alpha gamma beta", now, now)

	runtime := NewRetrievalRuntime(repo, nil, defaultRuntimeSettings())
	request := SearchRequest{Query: "alpha beta", RetrievalLevel: RetrievalLevelFast, Limit: 8, TemporalMode: TemporalModeAll, SkipTrace: true}
	search := func() SearchResponse {
		resp, err := runtime.Search(context.Background(), "tenant-r0403", request)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	base := search()
	if got := evidenceIDs(base); len(got) != 2 || got[0] != "c-old" || got[1] != "c-new" {
		t.Fatalf("默认融合排序应 c-old>c-new，实际 %v", got)
	}
	if base.TraceStrategyVersion != "" {
		t.Fatalf("无策略时不得回执版本: %q", base.TraceStrategyVersion)
	}

	runtime.SetStrategySource(staticKnowledgeStrategySource{strategy: r0403AdaptingStrategy("r1", 1), active: true})
	active := search()
	if len(active.Evidence) != 1 || active.Evidence[0].ID != "c-new" {
		t.Fatalf("recencyWeight=.2 且 topK=1 应只选 c-new，实际 %+v", evidenceIDs(active))
	}
	if active.TraceStrategyVersion != "r1" {
		t.Fatalf("候选版本未回执: %q", active.TraceStrategyVersion)
	}

	runtime.SetStrategySource(nil)
	rolledBack := search()
	if got := evidenceIDs(rolledBack); len(got) != 2 || got[0] != "c-old" || got[1] != "c-new" {
		t.Fatalf("回退后应恢复 c-old>c-new，实际 %v", got)
	}
	if rolledBack.TraceStrategyVersion != "" {
		t.Fatalf("回退后不得残留版本: %q", rolledBack.TraceStrategyVersion)
	}
}

func TestRSIR0403KnowledgeSearchRejectsNonAdaptingSnapshot(t *testing.T) {
	repo := newKnowledgeTestRepository(t)
	seedReadableKnowledgeSource(t, repo, "tenant-r0403-reject", "source-r0403-reject", 1, RevisionStatusReady)
	now := time.Now().UTC()
	seedR0403Chunk(t, repo, "tenant-r0403-reject", "source-r0403-reject", "u-old", "c-old", "beta beta alpha alpha", now.Add(-48*time.Hour), now.Add(-48*time.Hour))
	seedR0403Chunk(t, repo, "tenant-r0403-reject", "source-r0403-reject", "u-new", "c-new", "alpha gamma beta", now, now)

	strategy := r0403AdaptingStrategy("r1", 1)
	strategy.Target = "memory.ranker"
	runtime := NewRetrievalRuntime(repo, nil, defaultRuntimeSettings())
	runtime.SetStrategySource(staticKnowledgeStrategySource{strategy: strategy, active: true})
	resp, err := runtime.Search(context.Background(), "tenant-r0403-reject", SearchRequest{
		Query: "alpha beta", RetrievalLevel: RetrievalLevelFast, Limit: 8, TemporalMode: TemporalModeAll, SkipTrace: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := evidenceIDs(resp); len(got) != 2 || got[0] != "c-old" || got[1] != "c-new" {
		t.Fatalf("记忆排名策略不得被知识检索消费: %v", got)
	}
	if resp.TraceStrategyVersion != "" {
		t.Fatalf("越界策略不得回执版本: %q", resp.TraceStrategyVersion)
	}
}
