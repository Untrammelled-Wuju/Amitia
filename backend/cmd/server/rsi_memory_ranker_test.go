package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

func seedMemoryRankerPromotion(t *testing.T, orch *rsiOrchestrator, targetID, version, hash, artifactRef string) interaction.EvolutionCandidate {
	t.Helper()
	cand := interaction.EvolutionCandidate{
		ID:              "cand-" + targetID + "-" + version,
		GoalID:          "goal-" + targetID,
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        targetID,
		TargetRevision:  version,
		ContractVersion: business.MemoryRankerStrategyContractVersion,
		SnapshotHash:    hash,
		ArtifactRef:     artifactRef,
		State:           interaction.EvolutionPromoted,
		Revision:        1,
		CreatedAt:       time.Now().UTC(),
	}
	if err := orch.evolutionStore.Add(cand); err != nil {
		t.Fatalf("seed promoted memory ranker candidate: %v", err)
	}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: targetID, Version: version, Digest: hash, Generation: "gen-" + version,
	}); err != nil {
		t.Fatalf("switch memory ranker champion: %v", err)
	}
	return cand
}

func writeMemoryRankerArtifact(t *testing.T, orch *rsiOrchestrator, targetID, version, hash string, vectorWeight, keywordWeight, recencyWeight float64, topK int) string {
	t.Helper()
	raw, err := json.Marshal(interaction.StrategyCandidateConfig{
		Target:          targetID,
		Version:         version,
		ContractVersion: business.MemoryRankerStrategyContractVersion,
		VectorWeight:    vectorWeight,
		KeywordWeight:   keywordWeight,
		RecencyWeight:   recencyWeight,
		TopK:            topK,
		SnapshotHash:    hash,
	})
	if err != nil {
		t.Fatalf("marshal memory ranker artifact: %v", err)
	}
	ref := "artifacts/rsi/m15-s05/memory-ranker-" + version + ".json"
	if err := orch.evolutionWorkspace.Write(ref, raw); err != nil {
		t.Fatalf("write memory ranker artifact: %v", err)
	}
	return ref
}

// TestRSIMemoryRankerBindingWritesCheckpointAndProbeConsumes 走完整绑定链：
// 晋升绑定成功 → Owner 作用域 checkpoint 落盘 → 真实 SearchOwnedMemories 回执版本一致
// → VerifyCampaignApplication/verifyCampaignBusiness 对 memory.ranker 判定 consumed。
func TestRSIMemoryRankerBindingWritesCheckpointAndProbeConsumes(t *testing.T) {
	engine, db := newR0404MemoryEngine(t)
	orch := newR0404KnowledgeOrchestrator(t, nil)
	ctx := context.Background()
	targetID := business.MemoryRankerStrategyTarget

	request := business.Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-memory-ranker-bind"}
	view, err := engine.Query(ctx, request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatalf("query memory scope: %v", err)
	}
	applyR0404MemoryMutation(t, db, view.Scope, coordination.Mutation{
		Kind: "memory", ID: "alpha", RoleID: view.Scope.RoleID,
		Body: json.RawMessage(`{"key":"alpha","content":{"value":"铁观音茶","importance":5,"source":"manual"}}`),
	})

	const version = "mem-prod-r1"
	const hash = "sha256:mem-prod-r1"
	ref := writeMemoryRankerArtifact(t, orch, targetID, version, hash, .5, .3, .2, 5)
	cand := seedMemoryRankerPromotion(t, orch, targetID, version, hash, ref)

	base := business.Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role"}
	orch.SetStrategyCheckpointWriter(&rsiMemoryRankerStrategyWriter{engine: engine, base: base})
	orch.SetStrategyBusinessConsumer(targetID, rsiMemoryRankerConsumer{engine: engine, base: base})

	rec := RSICycleRecord{SpaceID: "core", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: targetID}
	orch.mu.Lock()
	bindErr := orch.applyPromotedBindingLocked(ctx, cand, targetID, &rec)
	orch.mu.Unlock()
	if bindErr != nil {
		t.Fatalf("bind memory ranker promotion: %v", bindErr)
	}
	if !rec.StrategyBound || rec.StrategyVersion != version {
		t.Fatalf("cycle record must carry bound version: %+v", rec)
	}
	active, ok := orch.strategyLoader.Active(targetID)
	if !ok || active.Version != version {
		t.Fatalf("loader active=%+v ok=%t want %s", active, ok, version)
	}

	stored, err := coordination.NewOwnershipStore(db, view.Scope.ResourceOwnerID).Get(ctx, "checkpoint", business.MemoryRankerStrategyResourceID(targetID))
	if err != nil || stored == nil || stored.Deleted {
		t.Fatalf("active strategy checkpoint missing: %+v err=%v", stored, err)
	}
	var snapshot business.MemoryRankerStrategySnapshot
	if err := json.Unmarshal(stored.Body, &snapshot); err != nil || snapshot.Version != version || snapshot.Target != targetID {
		t.Fatalf("checkpoint snapshot=%+v err=%v", snapshot, err)
	}

	page, err := engine.SearchOwnedMemories(ctx, request, business.MemoryManagementQuery{Mode: "keyword", Limit: 10})
	if err != nil {
		t.Fatalf("search owned memories: %v", err)
	}
	if got := page.ScoreDetails["alpha"].StrategyVersion; got != version {
		t.Fatalf("SearchOwnedMemories receipt=%q want %q", got, version)
	}

	verifyRec := RSICampaignRecord{
		GoalID:          cand.GoalID,
		SpaceID:         "core",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        targetID,
		LastCandidateID: cand.ID,
	}
	res := r0404Verify(t, orch, verifyRec)
	if !res.Verified || res.Strategy == nil {
		t.Fatalf("memory ranker consumption must verify: %+v", res)
	}
	if res.Strategy.ConsumerKey != "chat.memory_recall" || res.Strategy.ConsumedVersion != version {
		t.Fatalf("consumption evidence mismatch: %+v", res.Strategy)
	}
	receipt, err := orch.verifyCampaignBusiness(ctx, verifyRec, res)
	if err != nil || receipt == "" {
		t.Fatalf("verifyCampaignBusiness receipt=%q err=%v", receipt, err)
	}
	if !strings.Contains(receipt, version) {
		t.Fatalf("business receipt %q must carry consumed version %s", receipt, version)
	}
}

// TestRSIMemoryRankerBindingFailsClosedWhenCheckpointWriteFails 验证写侧失败原样上抛：
// 绑定不得报告成功，且不得留下 checkpoint；后续同一候选重试仍可完成闭环。
func TestRSIMemoryRankerBindingFailsClosedWhenCheckpointWriteFails(t *testing.T) {
	engine, db := newR0404MemoryEngine(t)
	orch := newR0404KnowledgeOrchestrator(t, nil)
	ctx := context.Background()
	targetID := business.MemoryRankerStrategyTarget

	view, err := engine.Query(ctx, business.Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "rsi-memory-ranker-fail"}, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatalf("query memory scope: %v", err)
	}
	applyR0404MemoryMutation(t, db, view.Scope, coordination.Mutation{
		Kind: "memory", ID: "alpha", RoleID: view.Scope.RoleID,
		Body: json.RawMessage(`{"key":"alpha","content":{"value":"铁观音茶","importance":5,"source":"manual"}}`),
	})

	const version = "mem-prod-r2"
	const hash = "sha256:mem-prod-r2"
	ref := writeMemoryRankerArtifact(t, orch, targetID, version, hash, .5, .3, .2, 5)
	cand := seedMemoryRankerPromotion(t, orch, targetID, version, hash, ref)

	casErr := fmt.Errorf("simulated CAS conflict: %w", coordination.ErrResourceVersion)
	orch.SetStrategyCheckpointWriter(failingMemoryRankerCheckpointWriter{err: casErr})

	rec := RSICycleRecord{SpaceID: "core", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: targetID}
	orch.mu.Lock()
	bindErr := orch.applyPromotedBindingLocked(ctx, cand, targetID, &rec)
	orch.mu.Unlock()
	if !errors.Is(bindErr, coordination.ErrResourceVersion) || bindErr.Error() == "" {
		t.Fatalf("checkpoint write failure must propagate verbatim, got %v", bindErr)
	}
	if rec.StrategyBound || rec.StrategyVersion != "" {
		t.Fatalf("failed binding must not report strategy bound: %+v", rec)
	}
	stored, getErr := coordination.NewOwnershipStore(db, view.Scope.ResourceOwnerID).Get(ctx, "checkpoint", business.MemoryRankerStrategyResourceID(targetID))
	if getErr != nil {
		t.Fatalf("read checkpoint: %v", getErr)
	}
	if stored != nil && !stored.Deleted {
		t.Fatalf("failed binding must not leave checkpoint: %+v", stored)
	}
}

type failingMemoryRankerCheckpointWriter struct{ err error }

func (w failingMemoryRankerCheckpointWriter) WriteMemoryRankerStrategy(context.Context, string, business.MemoryRankerStrategySnapshot) error {
	return w.err
}
