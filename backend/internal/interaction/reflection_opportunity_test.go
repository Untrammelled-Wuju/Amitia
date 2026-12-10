package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/mindruntime"
)

type fakeProposalEnqueuer struct {
	mu       sync.Mutex
	requests []ImprovementProposalEnqueueRequest
	err      error
}

func (f *fakeProposalEnqueuer) EnqueueImprovementProposal(ctx context.Context, req ImprovementProposalEnqueueRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	return f.err
}

func (f *fakeProposalEnqueuer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func r02SupervisorConfig() mindruntime.SupervisorConfig {
	return mindruntime.SupervisorConfig{
		MinEvidenceCount:  1,
		MaxCounterexample: 100,
		MinAuthority:      0,
		SensitiveEscalate: false,
	}
}

func newR02ReflectionService(
	ob ReflectionOutbox,
	reader ReflectionEvidenceReader,
	approvalConfig mindruntime.ReflectionApprovalConfig,
	enqueuer ImprovementProposalEnqueuer,
) *ReflectionService {
	runConfig := mindruntime.DefaultReflectionRunConfig()
	runConfig.EnableImprovementProposals = true
	return NewReflectionService(
		WithReflectionTriggerConfig(mindruntime.ReflectionTriggerConfig{
			EventCountThreshold:     1,
			RelationChangeThreshold: 0,
			AnomalyScoreThreshold:   0,
		}),
		WithReflectionRunConfig(runConfig),
		WithReflectionApprovalConfig(approvalConfig),
		WithReflectionSupervisorConfig(r02SupervisorConfig()),
		WithReflectionOutbox(ob),
		WithReflectionEvidenceReader(reader),
		WithReflectionOpportunityEnqueuer(enqueuer),
		WithReflectionNowFunc(func() time.Time { return time.Now().UTC() }),
	)
}

func r02Input(spaceID, characterID, obsID string, ts time.Time) ReflectionProcessInput {
	return ReflectionProcessInput{
		Scope:        InteractionScope{SpaceID: spaceID, CharacterID: characterID, ConversationID: "conv-r02"},
		Observation:  &decision.Observation{ID: obsID, Kind: decision.ObservationKindToolResult, Outcome: decision.ObservationOutcomeSucceeded, ObservedAt: ts},
		GoalProgress: decision.GoalProgressBatchResult{},
		Continuation: decision.ContinuationDecision{},
		Now:          ts,
	}
}

func r02Reader() *fakeEvidenceReader {
	return &fakeEvidenceReader{
		memories: []mindruntime.VerifiedMemory{
			{ID: "mem-r02-1", Topic: "topic_a", Content: "c1", CreatedAt: time.Now()},
			{ID: "mem-r02-2", Topic: "topic_a", Content: "c2", CreatedAt: time.Now()},
		},
	}
}

func r02ApprovalConfig() mindruntime.ReflectionApprovalConfig {
	return mindruntime.ReflectionApprovalConfig{
		MinEvidenceForApproval:   1,
		MinConfidenceForApproval: 0.1,
		MaxBeliefAdjustPerCycle:  5,
		MaxAbstractionsPerCycle:  10,
		MaxProposalsPerCycle:     10,
		RequireManualReview:      false,
		AutoApproveThreshold:     0.8,
	}
}

func TestImprovementProposalPayloadWithoutScoresStillDeserializes(t *testing.T) {
	oldPayload := `{
		"candidateId": "ref-1",
		"characterId": "char-1",
		"conversationId": "conv-1",
		"requestId": "req-1",
		"confidence": 0.7,
		"memoryAbstractions": [],
		"proposals": [{
			"id": "prop-1",
			"candidateId": "ref-1",
			"kind": "memory_abstraction",
			"subject": "topic_a",
			"action": "abstract_memory",
			"summary": "s",
			"evidenceRefs": ["memory:m1"],
			"confidence": 0.7,
			"status": "executable"
		}]
	}`
	var payload reflectionCandidateApprovedPayload
	if err := json.Unmarshal([]byte(oldPayload), &payload); err != nil {
		t.Fatalf("legacy payload must deserialize: %v", err)
	}
	if len(payload.Proposals) != 1 {
		t.Fatalf("expected 1 proposal, got %d", len(payload.Proposals))
	}
	proposal := payload.Proposals[0]
	if proposal.Benefit != nil || proposal.Risk != nil || proposal.Cost != nil {
		t.Fatalf("legacy payload must leave scores nil, got benefit=%v risk=%v cost=%v", proposal.Benefit, proposal.Risk, proposal.Cost)
	}

	var direct mindruntime.ImprovementProposal
	if err := json.Unmarshal([]byte(`{"id":"prop-1","kind":"belief_adjustment"}`), &direct); err != nil {
		t.Fatalf("legacy proposal json must deserialize: %v", err)
	}
	if direct.Benefit != nil || direct.Scores().Benefit != mindruntime.DefaultImprovementProposalScores(mindruntime.ProposalKindBeliefAdjustment).Benefit {
		t.Fatal("missing explicit score must fall back to kind default")
	}
}

func TestImprovementProposalScoresRoundTripAndClamp(t *testing.T) {
	benefit, risk, cost := 0.9, 0.1, 0.05
	proposal := mindruntime.ImprovementProposal{Kind: mindruntime.ProposalKindRelationUpdate, Benefit: &benefit, Risk: &risk, Cost: &cost}
	raw, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	var decoded mindruntime.ImprovementProposal
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Scores() != (mindruntime.ImprovementProposalScores{Benefit: 0.9, Risk: 0.1, Cost: 0.05}) {
		t.Fatalf("score round trip mismatch: %+v", decoded.Scores())
	}

	over := 1.5
	clamped := mindruntime.ImprovementProposal{Benefit: &over}.Scores()
	if clamped.Benefit != 1 {
		t.Fatalf("out-of-range score must clamp to 1, got %v", clamped.Benefit)
	}
}

func TestApprovedReflectionEnqueuesImprovementProposal(t *testing.T) {
	ob := &fakeReflectionOutbox{}
	enqueuer := &fakeProposalEnqueuer{}
	svc := newR02ReflectionService(ob, r02Reader(), r02ApprovalConfig(), enqueuer)

	now := time.Now().UTC()
	result, err := svc.ProcessReflection(context.Background(), r02Input("space-r02", "char-r02-ok", "obs-r02-1", now))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Approved || result.Escalated {
		t.Fatalf("expected approved non-escalated candidate, got %+v", result)
	}
	if ob.Count() != 1 {
		t.Fatalf("expected 1 approved outbox event, got %d", ob.Count())
	}
	if enqueuer.count() != 1 {
		t.Fatalf("expected exactly 1 enqueued proposal, got %d", enqueuer.count())
	}
	req := enqueuer.requests[0]
	if req.SpaceID != "space-r02" || req.CharacterID != "char-r02-ok" || req.CandidateID != result.CandidateID {
		t.Fatalf("enqueue request lost scope provenance: %+v", req)
	}
	if req.Proposal.ID == "" || req.Proposal.Kind != mindruntime.ProposalKindMemoryAbstraction {
		t.Fatalf("unexpected enqueued proposal: %+v", req.Proposal)
	}
}

func TestEscalatedReflectionDoesNotEnqueue(t *testing.T) {
	ob := &fakeReflectionOutbox{}
	enqueuer := &fakeProposalEnqueuer{}
	approvalConfig := r02ApprovalConfig()
	approvalConfig.RequireManualReview = true
	approvalConfig.AutoApproveThreshold = 0.99
	svc := newR02ReflectionService(ob, r02Reader(), approvalConfig, enqueuer)

	now := time.Now().UTC()
	result, err := svc.ProcessReflection(context.Background(), r02Input("space-r02", "char-r02-esc", "obs-r02-esc", now))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Escalated || enqueuer.count() != 0 || ob.Count() != 0 {
		t.Fatalf("escalated candidate must not enqueue or emit approved event: result=%+v enqueued=%d outbox=%d", result, enqueuer.count(), ob.Count())
	}
}

func TestRejectedReflectionDoesNotEnqueue(t *testing.T) {
	ob := &fakeReflectionOutbox{}
	enqueuer := &fakeProposalEnqueuer{}
	approvalConfig := r02ApprovalConfig()
	approvalConfig.MinConfidenceForApproval = 0.99
	svc := newR02ReflectionService(ob, r02Reader(), approvalConfig, enqueuer)

	now := time.Now().UTC()
	result, err := svc.ProcessReflection(context.Background(), r02Input("space-r02", "char-r02-rej", "obs-r02-rej", now))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Approved || enqueuer.count() != 0 || ob.Count() != 0 {
		t.Fatalf("rejected candidate must not enqueue: result=%+v enqueued=%d outbox=%d", result, enqueuer.count(), ob.Count())
	}
}

func TestEnqueueFailurePropagatesWithoutLosingApprovedEvent(t *testing.T) {
	ob := &fakeReflectionOutbox{}
	enqueuer := &fakeProposalEnqueuer{err: errors.New("queue down")}
	svc := newR02ReflectionService(ob, r02Reader(), r02ApprovalConfig(), enqueuer)

	now := time.Now().UTC()
	result, err := svc.ProcessReflection(context.Background(), r02Input("space-r02", "char-r02-err", "obs-r02-err", now))
	if err == nil || !strings.Contains(err.Error(), "queue down") || !strings.Contains(err.Error(), "reflection opportunity enqueue failed") {
		t.Fatalf("expected original enqueue error to propagate, got %v", err)
	}
	if ob.Count() != 1 || result.OutboxEventID == "" {
		t.Fatalf("approved event must be persisted before enqueue failure: outbox=%d eventID=%q", ob.Count(), result.OutboxEventID)
	}
}
