package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

const schedulerTestTarget = "semantic.ranking"

func setBusinessVerificationFixture(orch *rsiOrchestrator) {
	orch.CampaignRunner().verifyBusiness = func(ctx context.Context, rec RSICampaignRecord, verification RSIApplicationVerification) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "test-business-receipt", nil
	}
}

func seedStrategyVersion(t *testing.T, orch *rsiOrchestrator, version, hash string) string {
	t.Helper()
	targetID := schedulerTestTarget
	candidateID := "cand-" + targetID + "-" + version
	candidate := interaction.EvolutionCandidate{
		ID:              candidateID,
		GoalID:          "goal-" + targetID,
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        targetID,
		SnapshotHash:    hash,
		ArtifactRef:     "strategy://" + targetID + "/" + version,
		ContractVersion: "core.strategy.candidate/v1",
		State:           interaction.EvolutionPromoted,
		Revision:        1,
		CreatedAt:       time.Now().UTC(),
	}
	if err := orch.evolutionStore.Add(candidate); err != nil {
		t.Fatalf("seed promoted candidate: %v", err)
	}
	cfg := interaction.StrategyCandidateConfig{
		Target:          targetID,
		Version:         version,
		ContractVersion: "core.strategy.candidate/v1",
		VectorWeight:    0.7,
		KeywordWeight:   0.2,
		RecencyWeight:   0.1,
		TopK:            8,
		SnapshotHash:    hash,
	}
	if err := orch.strategyLoader.StageCandidate(candidateID, cfg); err != nil {
		t.Fatalf("stage strategy candidate: %v", err)
	}
	if err := orch.strategyLoader.Activate(cfg); err != nil {
		t.Fatalf("activate strategy candidate: %v", err)
	}
	// 该夹具没有真实知识/记忆业务入口，注入 loader 回声消费者以隔离验证 campaign
	// 状态机；R04-04 的真实消费回执由 rsi_r0404_consumption_test.go 覆盖。
	orch.SetStrategyBusinessConsumer(targetID, loaderEchoStrategyConsumer{loader: orch.strategyLoader})
	return candidateID
}

// loaderEchoStrategyConsumer 只回声 StrategyCandidateLoader 当前 active 版本，
// 用于与业务消费无关的 campaign 状态机测试；真实消费证明不得使用该实现。
type loaderEchoStrategyConsumer struct {
	loader *interaction.StrategyCandidateLoader
}

func (c loaderEchoStrategyConsumer) ConsumeStrategy(_ context.Context, targetID, _ string) (RSIStrategyConsumptionEvidence, error) {
	cfg, ok := c.loader.Active(targetID)
	if !ok {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: loader has no active strategy for %s", ErrRSIStrategyNotConsumed, targetID)
	}
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     "test.loader-echo",
		ConsumedVersion: cfg.Version,
		Result:          "activeBindingRead=1",
		Receipt:         "verified:business:" + targetID + ":" + cfg.Version + ":source=test.loader-echo",
	}, nil
}

func switchChampionTo(t *testing.T, orch *rsiOrchestrator, champion promotioncore.Champion) {
	t.Helper()
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), champion); err != nil {
		t.Fatalf("switch champion to %+v: %v", champion, err)
	}
}

func setPromotedProvider(t *testing.T, orch *rsiOrchestrator, targetID, value string) {
	t.Helper()
	orch.mu.Lock()
	defer orch.mu.Unlock()
	switch {
	case strings.HasPrefix(value, "toolranking:"):
		orch.toolRankingActive = &RSIToolRankingBindingState{Version: strings.TrimPrefix(value, "toolranking:")}
	case strings.HasPrefix(value, "strategy:"):
		cfg := interaction.StrategyCandidateConfig{
			Target:          targetID,
			Version:         strings.TrimPrefix(value, "strategy:"),
			ContractVersion: "core.strategy.candidate/v1",
			VectorWeight:    0.7,
			KeywordWeight:   0.2,
			RecencyWeight:   0.1,
			TopK:            8,
		}
		if err := orch.strategyLoader.Activate(cfg); err != nil {
			t.Fatalf("activate strategy binding %s: %v", targetID, err)
		}
	case strings.HasPrefix(value, "plugin:"):
		orch.pluginActiveBindings[targetID] = RSIPluginBindingState{HasPrevious: true, CandidateID: strings.TrimPrefix(value, "plugin:"), TargetID: targetID}
	default:
		t.Fatalf("unsupported promoted provider value %q", value)
	}
}

func seedProposedGoal(t *testing.T, orch *rsiOrchestrator, goalID, spaceID string) {
	t.Helper()
	now := time.Now().UTC()
	goal := interaction.EvolutionGoalRecord{
		ID:            goalID,
		OpportunityID: "opp-" + goalID,
		OriginType:    "user",
		SpaceID:       spaceID,
		Objective:     "scheduler apply verification test",
		Scope:         "device",
		EvidenceRefs:  "[]",
		Status:        string(interaction.EvolutionProposed),
		Revision:      1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := orch.db.Create(&goal).Error; err != nil {
		t.Fatalf("seed goal: %v", err)
	}
}

func seedApplyCampaign(t *testing.T, orch *rsiOrchestrator, goalID, spaceID, candidateID, targetID, status string) RSICampaignRecord {
	t.Helper()
	now := time.Now().UTC()
	rec := RSICampaignRecord{
		ID:              "camp-" + goalID,
		GoalID:          goalID,
		SpaceID:         spaceID,
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        targetID,
		Objective:       "verify applied promotion",
		SignalKey:       "goal:" + goalID,
		Phase:           string(CampaignPhaseApply),
		Status:          status,
		MaxAttempts:     3,
		LastCandidateID: candidateID,
		CheckpointJSON:  "{}",
		Revision:        1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := orch.db.Create(&rec).Error; err != nil {
		t.Fatalf("seed campaign: %v", err)
	}
	return rec
}

func TestRSIApplicationVerifyStrategyBindingMatches(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	const hash = "sha256:application-match"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})

	res, err := orch.VerifyCampaignApplication(context.Background(), RSICampaignRecord{
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        schedulerTestTarget,
		LastCandidateID: candidateID,
	})
	if err != nil {
		t.Fatalf("verify matching application: %v", err)
	}
	if !res.Verified || res.ChampionVersion != "v7" || res.ChampionDigest != hash {
		t.Fatalf("expected verified application: %+v", res)
	}
}

func TestRSIApplicationVerifyDetectsBindingDrift(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	const hash = "sha256:application-drift"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	drifted := interaction.StrategyCandidateConfig{
		Target:          schedulerTestTarget,
		Version:         "v8",
		ContractVersion: "core.strategy.candidate/v1",
		VectorWeight:    0.5,
		KeywordWeight:   0.3,
		RecencyWeight:   0.2,
		TopK:            4,
		SnapshotHash:    "sha256:drifted-snapshot",
	}
	if err := orch.strategyLoader.StageCandidate(candidateID+"-drift", drifted); err != nil {
		t.Fatal(err)
	}
	if err := orch.strategyLoader.Activate(drifted); err != nil {
		t.Fatal(err)
	}

	res, err := orch.VerifyCampaignApplication(context.Background(), RSICampaignRecord{
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        schedulerTestTarget,
		LastCandidateID: candidateID,
	})
	if err != nil {
		t.Fatalf("verify drifted application: %v", err)
	}
	if res.Verified || !strings.Contains(res.Reason, "not consumed") || !strings.Contains(res.Reason, `consumed="v8"`) {
		t.Fatalf("expected unverified drift reason: %+v", res)
	}
}

func TestRSIApplicationVerifyMissingPluginContainerReturnsError(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	candidate := interaction.EvolutionCandidate{ID: "candidate-plugin", GoalID: "goal-plugin", TargetKind: interaction.EvolutionTargetKindPlugin, TargetID: "plugin-target", SnapshotHash: "sha256:plugin", State: interaction.EvolutionPromoted, Revision: 1}
	if err := orch.evolutionStore.Add(candidate); err != nil {
		t.Fatal(err)
	}
	switchChampionTo(t, orch, promotioncore.Champion{ID: candidate.TargetID, Version: "v1", Digest: candidate.SnapshotHash, Generation: "gen"})
	orch.kernelContainer = nil
	_, err := orch.VerifyCampaignApplication(context.Background(), RSICampaignRecord{GoalID: candidate.GoalID, TargetID: candidate.TargetID, TargetKind: candidate.TargetKind, LastCandidateID: candidate.ID})
	if err == nil || !strings.Contains(err.Error(), "kernel container unavailable") {
		t.Fatalf("missing container must return the underlying failure: %v", err)
	}
}

func TestRSICampaignApplyCompletesWhenVerified(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	const hash = "sha256:apply-complete"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget, string(CampaignStatusQueued))
	orch.autoEvolveEnabled.Store(true)

	result, err := orch.CampaignRunner().StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil {
		t.Fatalf("step apply phase: %v", err)
	}
	if result.Campaign.Status != string(CampaignStatusCompleted) || result.Campaign.Attempt != 1 {
		t.Fatalf("expected completed apply: %+v", result.Campaign)
	}
	checkpoint := loadSchedulerCheckpoint(t, result.Campaign.CheckpointJSON)
	verification, ok := checkpoint["applicationVerification"].(map[string]any)
	if !ok || verification["verified"] != true {
		t.Fatalf("expected verified application evidence: %s", result.Campaign.CheckpointJSON)
	}
}

func TestRSICampaignRequiresBusinessReceiptBeforeCompletion(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	const hash = "sha256:local-binding-only"
	candidateID := seedStrategyVersion(t, orch, "v7", hash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: hash, Generation: "gen-v7"})
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget, string(CampaignStatusAppliedUnverified))
	orch.autoEvolveEnabled.Store(true)
	result, err := orch.CampaignRunner().StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil || result.DeferCode != "business_verifier_unavailable" || result.Campaign.Attempt != 0 || result.Campaign.Status != string(CampaignStatusAppliedUnverified) {
		t.Fatalf("local loader state alone must not count as business verification: %+v %v", result, err)
	}
	if err := NewRSIEvolutionScheduler(orch).tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusAppliedUnverified) || stored.Attempt != 0 {
		t.Fatalf("unavailable verifier must not consume repeated attempts: %+v", stored)
	}
}

func TestRSICampaignApplyDoesNotRollBackChangedChampion(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	const priorHash = "sha256:rollback-prior"
	priorChampion := promotioncore.Champion{ID: schedulerTestTarget, Version: "v6", Digest: priorHash, Generation: "gen-v6"}
	seedStrategyVersion(t, orch, "v6", priorHash)
	switchChampionTo(t, orch, priorChampion)
	setPromotedProvider(t, orch, schedulerTestTarget, "strategy:v6")

	const promotedHash = "sha256:apply-rollback"
	candidateID := seedStrategyVersion(t, orch, "v7", promotedHash)
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: promotedHash, Generation: "gen-v7"})
	setPromotedProvider(t, orch, schedulerTestTarget, "strategy:v7")
	orch.mu.Lock()
	orch.championHistory[schedulerTestTarget] = []promotioncore.Champion{priorChampion}
	orch.mu.Unlock()

	current, ok := orch.championTable.Lookup(schedulerTestTarget)
	if !ok {
		t.Fatal("expected champion after v7 promotion")
	}
	tampered := promotioncore.Champion{ID: schedulerTestTarget, Version: current.Version, Digest: "sha256:tampered-by-external-change", Generation: current.Generation}
	switchChampionTo(t, orch, tampered)

	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget, string(CampaignStatusAppliedUnverified))
	orch.autoEvolveEnabled.Store(true)

	result, err := orch.CampaignRunner().StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err == nil || !strings.Contains(err.Error(), "rollback requires reconciliation") {
		t.Fatalf("changed champion must require reconciliation: %+v %v", result, err)
	}
	if result.Campaign.Status != string(CampaignStatusUnknown) {
		t.Fatalf("expected unknown campaign on drift: %+v", result.Campaign)
	}
	if !strings.Contains(result.Campaign.LastError, "unverified") {
		t.Fatalf("expected unverified reason: %s", result.Campaign.LastError)
	}
	restored, found := orch.championTable.Lookup(schedulerTestTarget)
	if !found || restored.Digest != tampered.Digest || restored.Version != tampered.Version {
		t.Fatalf("changed champion must remain untouched: %+v", restored)
	}
	active, activeOK := orch.strategyLoader.Active(schedulerTestTarget)
	if !activeOK || active.Version != "v7" {
		t.Fatalf("changed champion must not trigger strategy rollback: %+v", active)
	}
	checkpoint := loadSchedulerCheckpoint(t, result.Campaign.CheckpointJSON)
	verification, ok := checkpoint["applicationVerification"].(map[string]any)
	if !ok || verification["verified"] != false || verification["rolledBack"] != false {
		t.Fatalf("expected reconciliation evidence: %s", result.Campaign.CheckpointJSON)
	}
}

func TestRSICampaignApplyMissingPromotionEvidenceFails(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", "", schedulerTestTarget, string(CampaignStatusQueued))
	orch.autoEvolveEnabled.Store(true)

	result, err := orch.CampaignRunner().StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err == nil || !strings.Contains(err.Error(), "missing promotion candidate evidence") {
		t.Fatalf("expected original missing evidence error: %v", err)
	}
	if result.Campaign.Status != string(CampaignStatusUnknown) {
		t.Fatalf("expected unknown campaign for missing evidence: %+v", result.Campaign)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusUnknown) || !strings.Contains(stored.LastError, "missing promotion candidate evidence") {
		t.Fatalf("expected failed campaign with evidence error: %+v", stored)
	}
}

func TestRSICampaignAppliedBudgetExhaustionRemainsUnknown(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", "candidate", schedulerTestTarget, string(CampaignStatusAppliedUnverified))
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Update("attempt", rec.MaxAttempts).Error; err != nil {
		t.Fatal(err)
	}
	orch.autoEvolveEnabled.Store(true)
	result, err := orch.CampaignRunner().StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err == nil || !strings.Contains(err.Error(), "budget") || result.Campaign.Status != string(CampaignStatusUnknown) {
		t.Fatalf("applied outcome must remain unknown after budget exhaustion: %+v %v", result, err)
	}
	stored := loadSchedulerCampaign(t, orch, rec.ID)
	if stored.Status != string(CampaignStatusUnknown) {
		t.Fatalf("expected persisted unknown status: %+v", stored)
	}
}

func TestRSICampaignApplyDoesNotRollBackUnknownBinding(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	setBusinessVerificationFixture(orch)
	prior := promotioncore.Champion{ID: schedulerTestTarget, Version: "v6", Digest: "sha256:prior", Generation: "gen-v6"}
	seedStrategyVersion(t, orch, "v6", prior.Digest)
	switchChampionTo(t, orch, prior)
	candidateID := seedStrategyVersion(t, orch, "v7", "sha256:promoted")
	switchChampionTo(t, orch, promotioncore.Champion{ID: schedulerTestTarget, Version: "v7", Digest: "sha256:promoted", Generation: "gen-v7"})
	setPromotedProvider(t, orch, schedulerTestTarget, "strategy:v7")
	orch.mu.Lock()
	orch.championHistory[schedulerTestTarget] = []promotioncore.Champion{prior}
	orch.mu.Unlock()
	seedStrategyVersion(t, orch, "v8", "sha256:drift")
	seedProposedGoal(t, orch, "goal-"+schedulerTestTarget, "space-prod")
	rec := seedApplyCampaign(t, orch, "goal-"+schedulerTestTarget, "space-prod", candidateID, schedulerTestTarget, string(CampaignStatusAppliedUnverified))
	orch.autoEvolveEnabled.Store(true)
	result, err := orch.CampaignRunner().StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err == nil || result.Campaign.Status != string(CampaignStatusUnknown) {
		t.Fatalf("expected reconciliation for binding drift: %+v %v", result, err)
	}
	current, found := orch.championTable.Lookup(schedulerTestTarget)
	if !found || current.Digest != "sha256:promoted" {
		t.Fatalf("unverified binding must not trigger rollback: %+v", current)
	}
	active, ok := orch.strategyLoader.Active(schedulerTestTarget)
	if !ok || active.Version != "v8" {
		t.Fatalf("unverified binding must remain untouched: %+v", active)
	}
}

func loadSchedulerCheckpoint(t *testing.T, raw string) map[string]any {
	t.Helper()
	var checkpoint map[string]any
	if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil {
		t.Fatalf("parse checkpoint: %v", err)
	}
	return checkpoint
}
