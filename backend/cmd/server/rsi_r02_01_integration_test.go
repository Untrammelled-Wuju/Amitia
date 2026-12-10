package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/internal/outbox"
)

type r02RecordingOutbox struct {
	records []outbox.OutboxRecord
}

func (o *r02RecordingOutbox) Append(record outbox.OutboxRecord) error {
	o.records = append(o.records, record)
	return nil
}

type r02EvidenceReader struct {
	memories []mindruntime.VerifiedMemory
}

func (r *r02EvidenceReader) LoadVerifiedEvidence(
	ctx context.Context,
	scope interaction.ReflectionScopeKey,
	cutoff time.Time,
	limit int,
) (interaction.ReflectionExternalEvidence, error) {
	return interaction.ReflectionExternalEvidence{Memories: r.memories}, nil
}

func TestRSIR02ApprovalEnqueuesOpportunitySignal(t *testing.T) {
	t.Chdir(t.TempDir())
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_r02.db"))

	runConfig := mindruntime.DefaultReflectionRunConfig()
	runConfig.EnableImprovementProposals = true
	ob := &r02RecordingOutbox{}
	reader := &r02EvidenceReader{memories: []mindruntime.VerifiedMemory{
		{ID: "mem-r02-1", Topic: "topic_a", Content: "c1", CreatedAt: time.Now()},
		{ID: "mem-r02-2", Topic: "topic_a", Content: "c2", CreatedAt: time.Now()},
	}}
	svc := interaction.NewReflectionService(
		interaction.WithReflectionTriggerConfig(mindruntime.ReflectionTriggerConfig{
			EventCountThreshold:     1,
			RelationChangeThreshold: 0,
			AnomalyScoreThreshold:   0,
		}),
		interaction.WithReflectionRunConfig(runConfig),
		interaction.WithReflectionApprovalConfig(mindruntime.ReflectionApprovalConfig{
			MinEvidenceForApproval:   3,
			MinConfidenceForApproval: 0.2,
			MaxBeliefAdjustPerCycle:  5,
			MaxAbstractionsPerCycle:  10,
			MaxProposalsPerCycle:     10,
			RequireManualReview:      false,
			AutoApproveThreshold:     0.8,
		}),
		interaction.WithReflectionSupervisorConfig(mindruntime.DefaultSupervisorConfig()),
		interaction.WithReflectionOutbox(ob),
		interaction.WithReflectionEvidenceReader(reader),
		interaction.WithReflectionNowFunc(func() time.Time { return time.Now().UTC() }),
	)

	store := interaction.NewEvolutionStore()
	if err := store.EnablePersistence(db); err != nil {
		t.Fatalf("enable evolution persistence: %v", err)
	}
	orch := newRSIOrchestrator(db, svc, store, nil, nil, nil, nil, nil, nil, nil)
	runner, err := NewRSICampaignRunner(db, orch)
	if err != nil {
		t.Fatalf("new campaign runner: %v", err)
	}
	svc.SetImprovementProposalEnqueuer(&reflectionOpportunityBridge{runner: runner})

	now := time.Now().UTC()
	result, err := svc.ProcessReflection(context.Background(), interaction.ReflectionProcessInput{
		Scope:        interaction.InteractionScope{SpaceID: "space-r02", CharacterID: "char-r02", ConversationID: "conv-r02"},
		Observation:  &decision.Observation{ID: "obs-r02-1", Kind: decision.ObservationKindToolResult, Outcome: decision.ObservationOutcomeSucceeded, ObservedAt: now},
		GoalProgress: decision.GoalProgressBatchResult{},
		Continuation: decision.ContinuationDecision{},
		Now:          now,
	})
	if err != nil {
		t.Fatalf("process reflection: %v", err)
	}
	if !result.Approved || result.Escalated || result.OutboxEventID == "" {
		t.Fatalf("expected approved reflection with persisted event, got %+v", result)
	}
	if len(ob.records) != 1 {
		t.Fatalf("expected 1 approved outbox event, got %d", len(ob.records))
	}

	var payload struct {
		Proposals []struct {
			ID      string   `json:"id"`
			Kind    string   `json:"kind"`
			Benefit *float64 `json:"benefit"`
			Risk    *float64 `json:"risk"`
			Cost    *float64 `json:"cost"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal(ob.records[0].Payload, &payload); err != nil {
		t.Fatalf("decode approved payload: %v", err)
	}
	if len(payload.Proposals) != 1 {
		t.Fatalf("expected exactly 1 proposal for enqueue-once assertion, got %d", len(payload.Proposals))
	}
	proposal := payload.Proposals[0]
	if proposal.ID == "" || proposal.Benefit == nil || proposal.Risk == nil || proposal.Cost == nil {
		t.Fatalf("proposal payload missing id or scores: %+v", proposal)
	}

	var campaigns []RSICampaignRecord
	if err := db.Where("space_id = ?", "space-r02").Find(&campaigns).Error; err != nil {
		t.Fatalf("list campaigns: %v", err)
	}
	if len(campaigns) != 1 {
		t.Fatalf("expected exactly 1 campaign row from one enqueue, got %d", len(campaigns))
	}
	campaign := campaigns[0]
	if !strings.Contains(campaign.Objective, proposal.ID) {
		t.Fatalf("campaign objective lost proposal provenance: %q", campaign.Objective)
	}
	if campaign.SignalKey == "" || campaign.GoalID == "" || campaign.Status != string(CampaignStatusQueued) {
		t.Fatalf("campaign row incomplete: %+v", campaign)
	}

	goal, err := store.GetGoal(context.Background(), campaign.GoalID)
	if err != nil {
		t.Fatalf("load owning goal: %v", err)
	}
	if !containsString(goal.EvidenceRefs, "proposal:"+proposal.ID) {
		t.Fatalf("goal evidence refs missing proposal provenance: %v", goal.EvidenceRefs)
	}
	if !containsString(goal.EvidenceRefs, "memory:mem-r02-1") || !containsString(goal.EvidenceRefs, "memory:mem-r02-2") {
		t.Fatalf("goal evidence refs missing source memories: %v", goal.EvidenceRefs)
	}

	scores := mindruntime.ImprovementProposalScores{Benefit: *proposal.Benefit, Risk: *proposal.Risk, Cost: *proposal.Cost}
	expected, err := interaction.EvolutionCompositeScore(
		interaction.EvolutionGoalMetrics{Benefit: scores.Benefit, Risk: scores.Risk, Cost: scores.Cost},
		interaction.EvolutionWeightConfig{Benefit: 0.6, Risk: 0.25, Cost: 0.15},
	)
	if err != nil {
		t.Fatalf("expected composite score: %v", err)
	}
	if campaign.CompositeScore != expected.Composite {
		t.Fatalf("composite score mismatch: got %v want %v", campaign.CompositeScore, expected.Composite)
	}

	duplicate, created, err := runner.EnqueueImprovementProposal(context.Background(), "space-r02", mindruntime.ImprovementProposal{
		ID:           proposal.ID,
		Kind:         mindruntime.ImprovementProposalKind(proposal.Kind),
		EvidenceRefs: []string{"memory:mem-r02-1", "memory:mem-r02-2"},
		Benefit:      proposal.Benefit,
		Risk:         proposal.Risk,
		Cost:         proposal.Cost,
	})
	if err != nil || created || duplicate.ID != campaign.ID {
		t.Fatalf("repeat enqueue must dedupe to existing campaign, got created=%t duplicate=%+v err=%v", created, duplicate, err)
	}
	var recount int64
	if err := db.Model(&RSICampaignRecord{}).Where("space_id = ?", "space-r02").Count(&recount).Error; err != nil {
		t.Fatalf("recount campaigns: %v", err)
	}
	if recount != 1 {
		t.Fatalf("dedupe must not create a second campaign, got %d", recount)
	}
}

func TestRSIR02BridgeWithoutRunnerFailsLoudly(t *testing.T) {
	bridge := &reflectionOpportunityBridge{}
	err := bridge.EnqueueImprovementProposal(context.Background(), interaction.ImprovementProposalEnqueueRequest{
		SpaceID:  "space-r02",
		Proposal: mindruntime.ImprovementProposal{ID: "prop-x"},
	})
	if err == nil || !strings.Contains(err.Error(), "campaign runner unavailable") {
		t.Fatalf("expected loud bridge failure, got %v", err)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
