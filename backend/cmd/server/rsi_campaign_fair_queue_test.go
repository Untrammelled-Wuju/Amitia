package main

import (
	"context"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/interaction"
)

func seedQueuedCampaignInSpace(t *testing.T, orch *rsiOrchestrator, spaceID, suffix string, createdAt time.Time) RSICampaignRecord {
	t.Helper()
	goalID := "goal-fair-" + spaceID + "-" + suffix
	seedProposedGoal(t, orch, goalID, spaceID)
	rec := RSICampaignRecord{
		ID:             "camp-fair-" + spaceID + "-" + suffix,
		GoalID:         goalID,
		SpaceID:        spaceID,
		TargetKind:     interaction.EvolutionTargetKindStrategy,
		TargetID:       schedulerTestTarget,
		Objective:      "fair queue across spaces",
		SignalKey:      "goal:" + goalID,
		Phase:          string(CampaignPhaseResearch),
		Status:         string(CampaignStatusQueued),
		MaxAttempts:    3,
		CheckpointJSON: "{}",
		Revision:       1,
		CreatedAt:      createdAt,
		UpdatedAt:      createdAt,
	}
	if err := orch.db.Create(&rec).Error; err != nil {
		t.Fatalf("seed queued campaign %s: %v", rec.ID, err)
	}
	return rec
}

func TestRSIListQueuedCampaignsFairAcrossSpaces(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	runner.research = func(_ context.Context, rec RSICampaignRecord) (RSICampaignResearchResult, error) {
		return testResearchResult(rec)
	}
	base := time.Now().UTC().Add(-time.Hour)
	firstA := seedQueuedCampaignInSpace(t, orch, "space-a", "oldest", base)
	secondA := seedQueuedCampaignInSpace(t, orch, "space-a", "newer", base.Add(time.Minute))
	firstB := seedQueuedCampaignInSpace(t, orch, "space-b", "only", base.Add(2*time.Minute))

	batch, err := runner.ListQueuedCampaigns(context.Background(), 2)
	if err != nil {
		t.Fatalf("list queued campaigns: %v", err)
	}
	if len(batch) != 2 {
		t.Fatalf("expected batch of 2, got %d", len(batch))
	}
	seen := map[string]bool{}
	for _, item := range batch {
		seen[item.ID] = true
	}
	if !seen[firstA.ID] || !seen[firstB.ID] {
		t.Fatalf("batch must include oldest campaign of each space: %+v", batch)
	}
	if seen[secondA.ID] {
		t.Fatalf("single space must not occupy whole batch: %+v", batch)
	}

	all, err := runner.ListQueuedCampaigns(context.Background(), 50)
	if err != nil {
		t.Fatalf("list all queued campaigns: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 queued campaigns, got %d", len(all))
	}
}

func TestRSIFairRoundRobinKeepsPerSpaceOrder(t *testing.T) {
	items := []RSICampaignRecord{
		{ID: "a1", SpaceID: "space-a"},
		{ID: "a2", SpaceID: "space-a"},
		{ID: "b1", SpaceID: "space-b"},
		{ID: "c1", SpaceID: "space-c"},
	}
	got := fairRoundRobinBySpace(items, 3)
	want := []string{"a1", "b1", "c1"}
	if len(got) != len(want) {
		t.Fatalf("unexpected length: %+v", got)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("round %d: expected %s got %s (%+v)", i, id, got[i].ID, got)
		}
	}

	got = fairRoundRobinBySpace(items, 4)
	want = []string{"a1", "b1", "c1", "a2"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("second round %d: expected %s got %s (%+v)", i, id, got[i].ID, got)
		}
	}
}
