package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	kernelsqlite "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/interaction"
	coreknowledge "github.com/u-ai/backend/internal/knowledge"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

var r0404CommitSeq atomic.Int64

func nextR0404CommitScope(scope coordination.ExecutionScope) coordination.ExecutionScope {
	scope.RequestID = fmt.Sprintf("%s-r0404-%d", scope.RequestID, r0404CommitSeq.Add(1))
	return scope
}

// seedR0404StrategyPromotion 写入已晋升候选并切换 champion，返回该候选。
func seedR0404StrategyPromotion(t *testing.T, orch *rsiOrchestrator, targetID, version, hash string) interaction.EvolutionCandidate {
	t.Helper()
	cand := interaction.EvolutionCandidate{
		ID:             "cand-" + targetID + "-" + version,
		GoalID:         "goal-" + targetID,
		TargetKind:     interaction.EvolutionTargetKindStrategy,
		TargetID:       targetID,
		TargetRevision: version,
		SnapshotHash:   hash,
		State:          interaction.EvolutionPromoted,
		Revision:       1,
		CreatedAt:      time.Now().UTC(),
	}
	if err := orch.evolutionStore.Add(cand); err != nil {
		t.Fatalf("seed promoted candidate: %v", err)
	}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: targetID, Version: version, Digest: hash, Generation: "gen-" + version,
	}); err != nil {
		t.Fatalf("switch champion: %v", err)
	}
	return cand
}

func r0404Verify(t *testing.T, orch *rsiOrchestrator, rec RSICampaignRecord) RSIApplicationVerification {
	t.Helper()
	res, err := orch.VerifyCampaignApplication(context.Background(), rec)
	if err != nil {
		t.Fatalf("verify campaign application: %v", err)
	}
	return res
}

func newR0404ToolRegistry(t *testing.T, tools ...capability.ToolDefinition) *capability.ToolRegistry {
	t.Helper()
	reg := capability.NewToolRegistry()
	for _, tool := range tools {
		if err := reg.Register(context.Background(), tool); err != nil {
			t.Fatalf("register tool %s: %v", tool.ID, err)
		}
	}
	return reg
}

func r0404Tool(id, name, description string, metadata map[string]any) capability.ToolDefinition {
	return capability.ToolDefinition{
		ID:          id,
		Name:        name,
		ModelName:   name,
		Description: description,
		Enabled:     true,
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Metadata:    metadata,
	}
}

func newR0404RankingOrchestrator(t *testing.T, tools ...capability.ToolDefinition) (*rsiOrchestrator, *extensionkernel.Container) {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0404-ranking.db"))
	reg := newR0404ToolRegistry(t, tools...)
	facade := extensionkernel.NewToolFacade(reg, nil)
	container := &extensionkernel.Container{
		ToolRegistry:        reg,
		ToolFacade:          facade,
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	container.ReleaseRegistry = testReleaseRegistry(t)
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireRuntimeConsumers(); err != nil {
		t.Fatalf("wire runtime consumers: %v", err)
	}
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire production evaluator: %v", err)
	}
	return orch, container
}

func activateR0404RankingVersion(t *testing.T, orch *rsiOrchestrator, version string, weights capability.RankingWeights) {
	t.Helper()
	policy := orch.kernelContainer.ToolFacade.RankingPolicy()
	if err := policy.RegisterCandidate(context.Background(), version, weights, nil); err != nil {
		t.Fatalf("register ranking candidate %s: %v", version, err)
	}
	if err := policy.Activate(context.Background(), version); err != nil {
		t.Fatalf("activate ranking candidate %s: %v", version, err)
	}
}

func TestRSIR0404ToolRankingConsumedByOrdinarySelector(t *testing.T) {
	orch, _ := newR0404RankingOrchestrator(t,
		r0404Tool("tool.memory", "memory_search", "semantic memory lookup", map[string]any{"keywords": []string{"memory"}, "domains": []string{"memory"}}),
		r0404Tool("tool.weather", "weather_forecast", "local weather lookup", map[string]any{"keywords": []string{"weather"}, "domains": []string{"weather"}}),
	)
	const hash = "sha256:r0404-ranking"
	cand := seedR0404StrategyPromotion(t, orch, interaction.ToolRankingStrategyTarget, "r1", hash)
	version := cand.ID + "@" + cand.TargetRevision
	activateR0404RankingVersion(t, orch, version, capability.RankingWeights{Lexical: 1})

	res := r0404Verify(t, orch, RSICampaignRecord{
		GoalID:          "goal-" + interaction.ToolRankingStrategyTarget,
		SpaceID:         "space-prod",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        interaction.ToolRankingStrategyTarget,
		LastCandidateID: cand.ID,
	})
	if !res.Verified || res.Strategy == nil {
		t.Fatalf("ordinary selector consumption must verify: %+v", res)
	}
	if res.Strategy.ConsumerKey != "capability.tool_ranking" || res.Strategy.ConsumedVersion != version {
		t.Fatalf("receipt mismatch: %+v", res.Strategy)
	}
	if !strings.Contains(res.Strategy.Receipt, version) || !strings.Contains(res.Strategy.Result, "selectorInvocations=") {
		t.Fatalf("receipt must carry consumed version and call result: %+v", res.Strategy)
	}
	receipt, err := orch.verifyCampaignBusiness(context.Background(), RSICampaignRecord{
		SpaceID:         "space-prod",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        interaction.ToolRankingStrategyTarget,
		LastCandidateID: cand.ID,
	}, res)
	if err != nil || !strings.Contains(receipt, version) {
		t.Fatalf("business receipt=%q err=%v want version %s", receipt, err, version)
	}
}

func TestRSIR0404ToolRankingRejectsOldRouteAndBypass(t *testing.T) {
	tools := []capability.ToolDefinition{
		r0404Tool("tool.memory", "memory_search", "semantic memory lookup", map[string]any{"keywords": []string{"memory"}}),
		r0404Tool("tool.exact", "exact_probe", "exact route probe", map[string]any{"routes": []string{rsiRankingConsumptionProbeQuery}}),
	}
	orch, _ := newR0404RankingOrchestrator(t, tools...)
	const hash = "sha256:r0404-ranking-old"
	cand := seedR0404StrategyPromotion(t, orch, interaction.ToolRankingStrategyTarget, "r2", hash)
	version := cand.ID + "@" + cand.TargetRevision
	activateR0404RankingVersion(t, orch, version, capability.RankingWeights{Lexical: 1})
	rec := RSICampaignRecord{
		GoalID:          "goal-" + interaction.ToolRankingStrategyTarget,
		SpaceID:         "space-prod",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        interaction.ToolRankingStrategyTarget,
		LastCandidateID: cand.ID,
	}

	// exact route 命中探针查询时普通 selector 完全绕过 RankingPolicy，必须未生效。
	res := r0404Verify(t, orch, rec)
	if res.Verified || !strings.Contains(res.Reason, "not consumed") {
		t.Fatalf("exact-route bypass must not verify: %+v", res)
	}

	// 移除 exact route 后真实链路恢复；再把 active 切回 lexical 旧版必须未生效。
	if err := orch.kernelContainer.ToolRegistry.Unregister(context.Background(), "tool.exact"); err != nil {
		t.Fatalf("unregister exact tool: %v", err)
	}
	res = r0404Verify(t, orch, rec)
	if !res.Verified {
		t.Fatalf("expected verified after removing exact route: %+v", res)
	}
	policy := orch.kernelContainer.ToolFacade.RankingPolicy()
	if err := policy.Activate(context.Background(), capability.RankingVersionLexical); err != nil {
		t.Fatalf("activate lexical baseline: %v", err)
	}
	res = r0404Verify(t, orch, rec)
	if res.Verified || !strings.Contains(res.Reason, "not consumed") || !strings.Contains(res.Reason, capability.RankingVersionLexical) {
		t.Fatalf("old-version routing must not verify: %+v", res)
	}
}

func newR0404KnowledgeRuntime(t *testing.T) *coreknowledge.RetrievalRuntime {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	if err := db.AutoMigrate(
		&coreknowledge.Source{}, &coreknowledge.SourceRevision{}, &coreknowledge.DocumentUnit{},
		&coreknowledge.Chunk{}, &coreknowledge.IngestJob{}, &coreknowledge.IndexOutbox{},
		&coreknowledge.IndexAlias{}, &coreknowledge.BenchmarkRunRecord{},
	); err != nil {
		t.Fatalf("migrate knowledge schema: %v", err)
	}
	return coreknowledge.NewRetrievalRuntime(coreknowledge.NewRepository(db), nil)
}

func newR0404KnowledgeOrchestrator(t *testing.T, runtime *coreknowledge.RetrievalRuntime) *rsiOrchestrator {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0404-knowledge.db"))
	container := &extensionkernel.Container{CapabilityProviders: capability.NewProviderRegistry()}
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireRuntimeConsumers(); err != nil {
		t.Fatalf("wire runtime consumers: %v", err)
	}
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire production evaluator: %v", err)
	}
	if runtime != nil {
		runtime.SetStrategySource(orch.strategyLoader)
		orch.strategySearch = runtime
	}
	return orch
}

func activateR0404KnowledgeStrategy(t *testing.T, orch *rsiOrchestrator, targetID, version string) {
	t.Helper()
	cfg := interaction.StrategyCandidateConfig{
		Target:          targetID,
		Version:         version,
		ContractVersion: "strategy-v1",
		VectorWeight:    .5,
		KeywordWeight:   .3,
		RecencyWeight:   .2,
		TopK:            8,
		SnapshotHash:    "sha-" + version,
	}
	if err := orch.strategyLoader.Activate(cfg); err != nil {
		t.Fatalf("activate knowledge strategy %s@%s: %v", targetID, version, err)
	}
}

func TestRSIR0404KnowledgeSearchConsumesActiveStrategyVersion(t *testing.T) {
	runtime := newR0404KnowledgeRuntime(t)
	orch := newR0404KnowledgeOrchestrator(t, runtime)
	const version = "know-r1"
	const hash = "sha256:r0404-knowledge"
	activateR0404KnowledgeStrategy(t, orch, "semantic.ranking", version)
	seedR0404StrategyPromotion(t, orch, "semantic.ranking", version, hash)
	rec := RSICampaignRecord{
		GoalID:          "goal-semantic.ranking",
		SpaceID:         "tenant-r0404",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        "semantic.ranking",
		LastCandidateID: "cand-semantic.ranking-" + version,
	}

	res := r0404Verify(t, orch, rec)
	if !res.Verified || res.Strategy == nil || res.Strategy.ConsumedVersion != version {
		t.Fatalf("live knowledge search must consume active version: %+v", res)
	}
	if !strings.Contains(res.Strategy.Receipt, version) {
		t.Fatalf("knowledge receipt must carry trace version: %+v", res.Strategy)
	}

	// 路由仍走旧版：active 切回 v0 而 champion 仍是 v1，必须未生效。
	activateR0404KnowledgeStrategy(t, orch, "semantic.ranking", "know-r0")
	res = r0404Verify(t, orch, rec)
	if res.Verified || !strings.Contains(res.Reason, "not consumed") || !strings.Contains(res.Reason, `consumed="know-r0"`) {
		t.Fatalf("old-version knowledge routing must not verify: %+v", res)
	}
}

func TestRSIR0404KnowledgeSearchFailsWhenStrategyNotConsumed(t *testing.T) {
	runtime := newR0404KnowledgeRuntime(t)
	orch := newR0404KnowledgeOrchestrator(t, runtime)
	const version = "know-r2"
	const hash = "sha256:r0404-knowledge-silent"
	activateR0404KnowledgeStrategy(t, orch, "core.strategy", version)
	seedR0404StrategyPromotion(t, orch, "core.strategy", version, hash)
	rec := RSICampaignRecord{
		GoalID:          "goal-core.strategy",
		SpaceID:         "tenant-r0404",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        "core.strategy",
		LastCandidateID: "cand-core.strategy-" + version,
	}

	// 配置已保存但检索运行时不携带策略源：Search 成功却无版本回执，不得 verified。
	silentRuntime := newR0404KnowledgeRuntime(t)
	orch.strategySearch = silentRuntime
	res := r0404Verify(t, orch, rec)
	if res.Verified || !strings.Contains(res.Reason, "no strategy version receipt") {
		t.Fatalf("saved-but-unconsumed knowledge strategy must not verify: %+v", res)
	}

	// 断开消费者：没有任何真实检索入口时不得 verified。
	orch.strategySearch = nil
	res = r0404Verify(t, orch, rec)
	if res.Verified || !strings.Contains(res.Reason, "no verified business consumer") {
		t.Fatalf("disconnected knowledge consumer must not verify: %+v", res)
	}
}

// r0404DataPort 是 devicemesh 协调存储的最小真实端口，用于驱动真实 Engine。
type r0404DataPort struct {
	db   *sql.DB
	role coordination.Role
}

func (p r0404DataPort) Roles(context.Context, coordination.ExecutionScope) ([]coordination.Role, error) {
	return []coordination.Role{p.role}, nil
}

func (p r0404DataPort) Snapshot(ctx context.Context, scope coordination.ExecutionScope, _ coordination.DataQuery) (coordination.DataSnapshot, error) {
	snapshot := coordination.DataSnapshot{OwnerID: scope.ResourceOwnerID, Role: p.role}
	store := coordination.NewOwnershipStore(p.db, scope.ResourceOwnerID)
	for _, kind := range []string{"conversation", "message", "checkpoint", "memory", "fact", "vector", "graph", "working", "summary", "profile", "episodic", "worldbook", business.EmotionSnapshotKind} {
		resources, err := store.List(ctx, kind, coordination.StorageRole(scope, kind), false)
		if err != nil {
			return snapshot, err
		}
		snapshot.Resources = append(snapshot.Resources, resources...)
	}
	return snapshot, nil
}

func (p r0404DataPort) Commit(ctx context.Context, commit coordination.Commit) (coordination.Acknowledgement, error) {
	return coordination.NewOwnershipStore(p.db, commit.Scope.ResourceOwnerID).Apply(ctx, commit)
}

func (p r0404DataPort) Resource(ctx context.Context, scope coordination.ExecutionScope, kind, id string) (*coordination.Resource, error) {
	resource, err := coordination.NewOwnershipStore(p.db, scope.ResourceOwnerID).Get(ctx, kind, id)
	if resource != nil && resource.RoleID != coordination.StorageRole(scope, kind) {
		return nil, coordination.ErrWrongOwner
	}
	return resource, err
}

type r0404Model struct{}

func (r0404Model) GenerateOwnedReply(context.Context, business.Inference) (business.Generation, error) {
	return business.Generation{Text: "ok"}, nil
}

func (r0404Model) ExtractOwnedMemory(context.Context, business.Inference, business.Generation) ([]business.DerivedMemory, error) {
	return nil, nil
}

func newR0404MemoryEngine(t *testing.T) (*business.Engine, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "rsi-r0404-memory.db"))
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := kernelsqlite.Migrate(context.Background(), db); err != nil {
		t.Fatalf("migrate kernel schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES('a','core','trusted','now','now')`); err != nil {
		t.Fatalf("seed kernel device: %v", err)
	}
	role := coordination.Role{ID: "role", Revision: 1, Profile: json.RawMessage(`{"characterId":"role","name":"device-role"}`)}
	return business.NewEngine(coordination.NewService(db), r0404DataPort{db: db, role: role}, r0404Model{}), db
}

func applyR0404MemoryMutation(t *testing.T, db *sql.DB, scope coordination.ExecutionScope, mutation coordination.Mutation) {
	t.Helper()
	if _, err := coordination.NewOwnershipStore(db, scope.ResourceOwnerID).Apply(context.Background(), coordination.Commit{
		Scope:     nextR0404CommitScope(scope),
		Mutations: []coordination.Mutation{mutation},
	}); err != nil {
		t.Fatalf("apply mutation %s/%s: %v", mutation.Kind, mutation.ID, err)
	}
}

// r0404MemoryRankerConsumer 通过真实 Engine.SearchOwnedMemories 消费 checkpoint
// active-strategy/memory.ranker，并从 ScoreDetails 读取 strategyVersion 回执。
type r0404MemoryRankerConsumer struct {
	engine  *business.Engine
	request business.Request
}

func (c r0404MemoryRankerConsumer) ConsumeStrategy(ctx context.Context, targetID, _ string) (RSIStrategyConsumptionEvidence, error) {
	page, err := c.engine.SearchOwnedMemories(ctx, c.request, business.MemoryManagementQuery{Mode: "keyword", Query: "茶", Limit: 10})
	if err != nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: live memory ranker call: %w", err)
	}
	version := ""
	for _, detail := range page.ScoreDetails {
		if value := strings.TrimSpace(detail.StrategyVersion); value != "" {
			version = value
			break
		}
	}
	if version == "" {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: memory search returned no strategy version receipt", ErrRSIStrategyNotConsumed)
	}
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     "chat.memory_recall",
		ConsumedVersion: version,
		Result:          fmt.Sprintf("resources=%d", len(page.Resources)),
		Receipt:         fmt.Sprintf("verified:business:%s:%s:score-details-strategy-version=%s", targetID, version, version),
	}, nil
}

func TestRSIR0404MemoryRankerRealConsumerReceipt(t *testing.T) {
	engine, db := newR0404MemoryEngine(t)
	orch := newR0404KnowledgeOrchestrator(t, nil)

	request := business.Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-r0404-memory"}
	view, err := engine.Query(context.Background(), request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatalf("query memory scope: %v", err)
	}
	applyR0404MemoryMutation(t, db, view.Scope, coordination.Mutation{
		Kind: "memory", ID: "alpha", RoleID: view.Scope.RoleID,
		Body: json.RawMessage(`{"key":"alpha","content":{"value":"铁观音茶","importance":5,"source":"manual"}}`),
	})

	const version = "mem-r1"
	const hash = "sha256:r0404-memory"
	snapshot, err := json.Marshal(business.MemoryRankerStrategySnapshot{
		Target: business.MemoryRankerStrategyTarget, Version: version, ContractVersion: business.MemoryRankerStrategyContractVersion,
		SnapshotHash: hash, VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 5,
	})
	if err != nil {
		t.Fatalf("marshal memory strategy snapshot: %v", err)
	}
	applyR0404MemoryMutation(t, db, view.Scope, coordination.Mutation{
		Kind: "checkpoint", ID: business.MemoryRankerStrategyResourceID(business.MemoryRankerStrategyTarget), RoleID: view.Scope.RoleID, Body: snapshot,
	})
	orch.SetStrategyBusinessConsumer(business.MemoryRankerStrategyTarget, r0404MemoryRankerConsumer{engine: engine, request: request})
	seedR0404StrategyPromotion(t, orch, business.MemoryRankerStrategyTarget, version, hash)
	rec := RSICampaignRecord{
		GoalID:          "goal-memory.ranker",
		SpaceID:         "core",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        business.MemoryRankerStrategyTarget,
		LastCandidateID: "cand-memory.ranker-" + version,
	}

	res := r0404Verify(t, orch, rec)
	if !res.Verified || res.Strategy == nil || res.Strategy.ConsumedVersion != version {
		t.Fatalf("real memory consumer must produce version receipt: %+v", res)
	}

	// 断开真实业务源（软删除 checkpoint）后必须失败且不得 verified。
	applyR0404MemoryMutation(t, db, view.Scope, coordination.Mutation{
		Kind: "checkpoint", ID: business.MemoryRankerStrategyResourceID(business.MemoryRankerStrategyTarget), RoleID: view.Scope.RoleID, Deleted: true, ExpectedRevision: 1, Body: json.RawMessage("null"),
	})
	res = r0404Verify(t, orch, rec)
	if res.Verified || !strings.Contains(res.Reason, "not consumed") {
		t.Fatalf("disconnected memory consumer must not verify: %+v", res)
	}

	// 彻底移除注册的消费者探针同样不得 verified（不恢复已软删除的 checkpoint）。
	orch.SetStrategyBusinessConsumer(business.MemoryRankerStrategyTarget, nil)
	res = r0404Verify(t, orch, rec)
	if res.Verified || !strings.Contains(res.Reason, "no verified business consumer") {
		t.Fatalf("missing memory consumer must not verify: %+v", res)
	}
}

type staticR0404StrategyConsumer struct{ version string }

func (c staticR0404StrategyConsumer) ConsumeStrategy(_ context.Context, targetID, _ string) (RSIStrategyConsumptionEvidence, error) {
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     "test.static",
		ConsumedVersion: c.version,
		Result:          "registered=1",
		Receipt:         "verified:business:" + targetID + ":" + c.version + ":source=test.static",
	}, nil
}

func TestRSIR0404DedicatedTargetsRequireVerifiedConsumer(t *testing.T) {
	for _, targetID := range []string{"context.prompt", "scheduler.policy", "orchestration.plan"} {
		t.Run(targetID, func(t *testing.T) {
			orch := newR0404KnowledgeOrchestrator(t, nil)
			const version = "dedicated-r1"
			const hash = "sha256:r0404-dedicated"
			seedR0404StrategyPromotion(t, orch, targetID, version, hash)
			rec := RSICampaignRecord{
				GoalID:          "goal-" + targetID,
				SpaceID:         "space-prod",
				TargetKind:      interaction.EvolutionTargetKindStrategy,
				TargetID:        targetID,
				LastCandidateID: "cand-" + targetID + "-" + version,
			}

			res := r0404Verify(t, orch, rec)
			if res.Verified || !strings.Contains(res.Reason, "no verified business consumer") {
				t.Fatalf("no wired consumer must not verify: %+v", res)
			}

			orch.SetStrategyBusinessConsumer(targetID, staticR0404StrategyConsumer{version: version})
			res = r0404Verify(t, orch, rec)
			if !res.Verified || res.Strategy == nil || res.Strategy.ConsumedVersion != version {
				t.Fatalf("registered consumer must verify: %+v", res)
			}

			orch.SetStrategyBusinessConsumer(targetID, nil)
			res = r0404Verify(t, orch, rec)
			if res.Verified || !strings.Contains(res.Reason, "no verified business consumer") {
				t.Fatalf("disconnected consumer must not verify: %+v", res)
			}
		})
	}
}
