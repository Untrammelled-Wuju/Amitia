package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

type r11BusinessConsumer struct {
	version string
	err     error
}

func (c r11BusinessConsumer) ConsumeStrategy(_ context.Context, targetID, _ string) (RSIStrategyConsumptionEvidence, error) {
	if c.err != nil {
		return RSIStrategyConsumptionEvidence{}, c.err
	}
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     "r11.test_consumer",
		ConsumedVersion: c.version,
		Result:          "consumed",
		Receipt:         "verified:business:r11:test:" + c.version,
	}, nil
}

func TestRSIExperienceVerifiedByRealBusinessReceipt(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	submitter := &r05ExperienceSubmitter{}
	orch.SetReflectionSubmitter(submitter.SubmitReflectionCandidate)
	goal := seedR05ExperienceGoal(t, orch, interaction.EvolutionGoal{
		ID: "goal-r11-exp", SpaceID: "space-prod", CharacterID: "char-owner", ConversationID: "conv-owner",
		Objective: "verified experience", Scope: "space:space-prod", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy",
	})
	orch.SetStrategyBusinessConsumer("core.strategy", r11BusinessConsumer{version: "v-r11"})

	rec := RSICycleRecord{
		SpaceID: "space-prod", CycleID: "cycle-r11-exp", GoalID: goal.ID, CandidateID: "cand-r11-exp",
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy",
		EvaluationDigest: "eval-r11-exp", HiddenMRR: 0.81, Promoted: true,
		Champion: promotioncore.Champion{ID: "core.strategy", Version: "v-r11"},
	}
	cand := interaction.EvolutionCandidate{ID: rec.CandidateID, GoalID: rec.GoalID, TargetKind: rec.TargetKind, TargetID: rec.TargetID}
	if err := orch.recordCycleTraceAndMemory(ctx, cand, rec, nil, false); err != nil {
		t.Fatalf("record verified experience: %v", err)
	}
	requests := submitter.requests()
	if len(requests) != 1 {
		t.Fatalf("expected one experience memory, got %d", len(requests))
	}
	verified := requests[0]
	if !verified.Verified || verified.Status != "verified" {
		t.Fatalf("business receipt must upgrade experience to verified: %+v", verified)
	}
	if !strings.Contains(verified.Abstract, "business:verified:business:r11:test:v-r11") {
		t.Fatalf("verified experience lost business receipt evidence: %q", verified.Abstract)
	}

	orch.SetStrategyBusinessConsumer("core.strategy", r11BusinessConsumer{err: errors.New("consumer offline")})
	failed := rec
	failed.CycleID = "cycle-r11-exp-unknown"
	failed.CandidateID = "cand-r11-exp-unknown"
	if err := orch.recordCycleTraceAndMemory(ctx, interaction.EvolutionCandidate{ID: failed.CandidateID, GoalID: failed.GoalID}, failed, nil, false); err != nil {
		t.Fatalf("record unknown experience: %v", err)
	}
	requests = submitter.requests()
	if len(requests) != 2 {
		t.Fatalf("expected two experience memories, got %d", len(requests))
	}
	if requests[1].Verified || requests[1].Status != "hypothesis" {
		t.Fatalf("unknown business evidence must stay hypothesis: %+v", requests[1])
	}

	trials, total, err := orch.evolutionStore.ListTrialTraces(ctx, "space-prod", "", 20, 0)
	if err != nil || total != 2 {
		t.Fatalf("verified experience not retrievable: total=%d err=%v", total, err)
	}
	for _, trial := range trials {
		if trial.CycleID == rec.CycleID && !trial.Promoted {
			t.Fatalf("verified trial lost promoted flag: %+v", trial)
		}
	}
}

func TestRSIHistoryQueryIsDurableAndSpaceScoped(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	store := orch.evolutionStore.HistoryStore()
	if store == nil {
		t.Fatal("evolution history store unavailable")
	}
	entries := []interaction.EvolutionHistoryEntry{
		{Kind: interaction.EvolutionHistoryKindCycle, SpaceID: "space-prod", GoalID: "goal-own", TargetID: "core.strategy", RefID: "cycle-own", PayloadJSON: `{"cycleId":"cycle-own"}`, CreatedAt: time.Now().UTC()},
		{Kind: interaction.EvolutionHistoryKindCycle, SpaceID: "space-foreign", GoalID: "goal-foreign", TargetID: "core.strategy", RefID: "cycle-foreign", PayloadJSON: `{"cycleId":"cycle-foreign"}`, CreatedAt: time.Now().UTC()},
	}
	for _, entry := range entries {
		if err := store.Append(ctx, entry); err != nil {
			t.Fatalf("append history: %v", err)
		}
	}
	code, body := doRSIJSON(t, router, http.MethodGet, "/api/rsi/history?kind=cycle&limit=10&offset=0", nil)
	if code != http.StatusOK {
		t.Fatalf("history query status=%d body=%v", code, body)
	}
	if body["total"] != float64(1) {
		t.Fatalf("foreign space history leaked: %v", body)
	}
	items, _ := body["history"].([]any)
	if len(items) != 1 {
		t.Fatalf("history items missing: %v", body)
	}
	first, _ := items[0].(map[string]any)
	if first["refId"] != "cycle-own" || first["spaceId"] != "space-prod" {
		t.Fatalf("unexpected history item: %v", first)
	}

	views, total, err := orch.ListEvolutionHistory(ctx, RSIHistoryQuery{Kind: interaction.EvolutionHistoryKindCycle, SpaceID: "space-prod"})
	if err != nil || total != 1 || len(views) != 1 || views[0].RefID != "cycle-own" {
		t.Fatalf("unified history read mismatch: views=%+v total=%d err=%v", views, total, err)
	}

	views, _, err = orch.ListEvolutionHistory(ctx, RSIHistoryQuery{Kind: interaction.EvolutionHistoryKindCycle, SpaceID: "space-prod", Limit: 1, Offset: 1})
	if err != nil || len(views) != 0 {
		t.Fatalf("history pagination failed: %+v err=%v", views, err)
	}
}

func TestRSIActiveCandidateCyclesSurvivePruneProtection(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	orch.cycleHistory = []RSICycleRecord{
		{CycleID: "cycle-old", CandidateID: "cand-old"},
		{CycleID: "cycle-active", CandidateID: "cand-active"},
	}
	orch.pluginActiveBindings = map[string]RSIPluginBindingState{
		"cap.active": {CandidateID: "cand-active", RuntimeInstanceID: "rt-1", ChampionVersion: "v-active"},
	}
	protected := orch.durableHistoryProtectedRefsLocked(interaction.EvolutionHistoryKindCycle)
	joined := strings.Join(protected, ",")
	if !strings.Contains(joined, "cycle-active") {
		t.Fatalf("active candidate cycle not protected: %v", protected)
	}
	if strings.Contains(joined, "cycle-old") {
		t.Fatalf("oldest non-active cycle must remain prunable: %v", protected)
	}
	activeRefs := orch.durableActiveCandidateRefsLocked()
	if _, ok := activeRefs["cand-active"]; !ok {
		t.Fatalf("active candidate refs missing: %v", activeRefs)
	}
}

func TestRSIBudgetSettingRoundTripAndRestart(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()

	code, body := doRSIJSON(t, router, http.MethodPut, "/api/rsi/budget", map[string]any{"limit": 250})
	if code != http.StatusOK {
		t.Fatalf("budget write status=%d body=%v", code, body)
	}
	if body["writeStatus"] != "verified" {
		t.Fatalf("budget write not verified: %v", body)
	}
	account, _ := body["account"].(map[string]any)
	if account["limit"] != float64(250) {
		t.Fatalf("budget account limit mismatch: %v", body)
	}

	code, snapshot := doRSIJSON(t, router, http.MethodGet, "/api/rsi/budget", nil)
	if code != http.StatusOK {
		t.Fatalf("budget read status=%d body=%v", code, snapshot)
	}
	global, _ := snapshot["global"].(map[string]any)
	if global["limit"] != float64(250) || global["remaining"] != float64(250) {
		t.Fatalf("budget snapshot mismatch: %v", snapshot)
	}
	if snapshot["settingValue"] != "250" {
		t.Fatalf("budget setting readback mismatch: %v", snapshot)
	}

	if _, err := orch.reserveEvolutionBudget("cycle-over", "space-prod", "strategy", "core.strategy", "objective", "device-owner-1", RSIEvolutionCycleRequest{BudgetLimit: 5}, 300); err == nil {
		t.Fatal("budget limit did not constrain next experiment")
	}
	reservationID, err := orch.reserveEvolutionBudget("cycle-within", "space-prod", "strategy", "core.strategy", "objective", "device-owner-1", RSIEvolutionCycleRequest{BudgetLimit: 5}, 5)
	if err != nil {
		t.Fatalf("within-limit reservation failed: %v", err)
	}
	if err := orch.settleEvolutionBudget(reservationID, interaction.BudgetSettlementKnown, 5); err != nil {
		t.Fatalf("settle reservation: %v", err)
	}

	restarted := newRSIOrchestrator(orch.db, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if err := restarted.WireRuntimeConsumers(); err != nil {
		t.Fatalf("restart wire consumers: %v", err)
	}
	restartedSnapshot, err := restarted.BudgetSnapshot(ctx, "space-prod", "", "", "", "device-owner-1")
	if err != nil {
		t.Fatalf("restart budget snapshot: %v", err)
	}
	if restartedSnapshot.Global.Limit != 250 {
		t.Fatalf("budget limit lost after restart: %+v", restartedSnapshot.Global)
	}
	if restartedSnapshot.SettingValue != "250" {
		t.Fatalf("budget setting lost after restart: %+v", restartedSnapshot)
	}
}
