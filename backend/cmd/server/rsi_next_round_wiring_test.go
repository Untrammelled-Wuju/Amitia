package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/u-ai/backend/internal/interaction"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
)

func newNextRoundWiringEnv(t *testing.T) (*rsiOrchestrator, *interaction.EvolutionStore) {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "next-round.db"))
	store, err := interaction.NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("open evolution store: %v", err)
	}
	metaController, err := NewRSIMetaController(db)
	if err != nil {
		t.Fatalf("open meta controller: %v", err)
	}
	return &rsiOrchestrator{db: db, evolutionStore: store, metaController: metaController}, store
}

func addNextRoundCandidate(t *testing.T, store *interaction.EvolutionStore, id string) {
	t.Helper()
	if err := store.Add(interaction.EvolutionCandidate{ID: id, State: interaction.EvolutionProposed, Revision: 1}); err != nil {
		t.Fatalf("add candidate %s: %v", id, err)
	}
}

func recordNextRoundTrace(t *testing.T, store *interaction.EvolutionStore, goalID string, costA, costB int64) {
	t.Helper()
	ctx := context.Background()
	metric := 0.9
	past := metapolicy.SearchTraceRecord{
		RootID: "past-root",
		GoalID: goalID,
		Trace: metapolicy.SearchTrace{
			RootID: "past-root",
			Nodes: []metapolicy.SearchNode{
				{ID: "past-root", Order: 1, Attempt: 1, ObservedCostMicro: &costA},
				{ID: "cand-a", ParentID: "past-root", Order: 2, Attempt: 1, ObservedCostMicro: &costA, OutcomeMetric: &metric},
				{ID: "cand-b", ParentID: "past-root", Order: 3, Attempt: 1, ObservedCostMicro: &costB, OutcomeMetric: &metric},
			},
		},
	}
	if err := store.RecordSearchTrace(ctx, past); err != nil {
		t.Fatalf("record past search trace: %v", err)
	}
	current := metapolicy.SearchTraceRecord{
		RootID: "current-root",
		GoalID: goalID,
		Trace: metapolicy.SearchTrace{
			RootID: "current-root",
			Nodes: []metapolicy.SearchNode{
				{ID: "current-root", Order: 1, Attempt: 1, Unexplored: []string{"cand-a", "cand-b"}},
			},
		},
	}
	if err := store.RecordSearchTrace(ctx, current); err != nil {
		t.Fatalf("record current search trace: %v", err)
	}
}

func TestRSIOrchestratorPlanNextRoundCandidatesShapesNextRoundSet(t *testing.T) {
	ctx := context.Background()
	o, store := newNextRoundWiringEnv(t)
	addNextRoundCandidate(t, store, "cand-b")
	addNextRoundCandidate(t, store, "cand-a")

	if _, err := o.PlanNextRoundCandidates(ctx, "goal-next", 50); err == nil {
		t.Fatalf("planning without persisted traces must fail")
	}
	recordNextRoundTrace(t, store, "goal-next", 100, 300)

	plan, err := o.PlanNextRoundCandidates(ctx, "goal-next", 50)
	if err != nil {
		t.Fatalf("plan next round candidates: %v", err)
	}
	if len(plan.CandidateIDs) != 2 || plan.CandidateIDs[0] != "cand-a" || plan.CandidateIDs[1] != "cand-b" {
		t.Fatalf("planner must rank lower-cost candidate first: %+v", plan.CandidateIDs)
	}
	if plan.Decision.CandidateCount != len(plan.CandidateIDs) || plan.Decision.PolicyDigest == "" {
		t.Fatalf("incomplete decision: %+v", plan.Decision)
	}

	records, _, err := store.ListSearchTraces(ctx, "goal-next", 50, 0)
	if err != nil || len(records) != 2 {
		t.Fatalf("persisted traces not listable: records=%+v err=%v", records, err)
	}
	foundCurrent := false
	for _, record := range records {
		got, getErr := store.GetSearchTrace(ctx, record.RootID)
		if getErr != nil || got.Trace.RootID != record.RootID {
			t.Fatalf("persisted trace %s not gettable: %+v err=%v", record.RootID, got, getErr)
		}
		if record.RootID == "current-root" && len(got.Trace.Nodes) == 1 && len(got.Trace.Nodes[0].Unexplored) == 2 {
			foundCurrent = true
		}
	}
	if !foundCurrent {
		t.Fatalf("current frontier trace missing from persistence: %+v", records)
	}
}

func TestRSICampaignRunnerApplyNextRoundPlanFeedsCyclePayload(t *testing.T) {
	ctx := context.Background()
	o, store := newNextRoundWiringEnv(t)
	addNextRoundCandidate(t, store, "cand-b")
	addNextRoundCandidate(t, store, "cand-a")
	recordNextRoundTrace(t, store, "goal-next", 100, 300)

	r := &RSICampaignRunner{orch: o}
	checkpoint := map[string]any{}
	payload := map[string]string{}
	r.applyNextRoundPlan(ctx, RSICampaignRecord{GoalID: "goal-next"}, checkpoint, payload)

	_, ok := checkpoint["nextRoundPlan"].(interaction.EvolutionNextRoundPlan)
	if !ok {
		t.Fatalf("checkpoint missing next round plan: %+v", checkpoint)
	}
	if payload["nextRoundCandidateIds"] != "cand-a,cand-b" {
		t.Fatalf("cycle payload must carry planned candidate ids: %q", payload["nextRoundCandidateIds"])
	}
	if payload["nextRoundDecisionDigest"] == "" || payload["nextRoundStopReason"] == "" {
		t.Fatalf("cycle payload missing decision evidence: %+v", payload)
	}

	emptyCheckpoint := map[string]any{}
	emptyPayload := map[string]string{}
	r.applyNextRoundPlan(ctx, RSICampaignRecord{GoalID: "goal-empty"}, emptyCheckpoint, emptyPayload)
	errText, _ := emptyCheckpoint["nextRoundPlanError"].(string)
	if errText == "" {
		t.Fatalf("missing history must surface planner error in checkpoint: %+v", emptyCheckpoint)
	}
}
