package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/interaction"
)

type r05ExperienceSubmitter struct {
	mu   sync.Mutex
	reqs []interaction.ReflectionCandidateSubmitRequest
	err  error
}

func (s *r05ExperienceSubmitter) SubmitReflectionCandidate(req interaction.ReflectionCandidateSubmitRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, req)
	return s.err
}

func (s *r05ExperienceSubmitter) requests() []interaction.ReflectionCandidateSubmitRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]interaction.ReflectionCandidateSubmitRequest(nil), s.reqs...)
}

func seedR05ExperienceGoal(t *testing.T, orch *rsiOrchestrator, goal interaction.EvolutionGoal) interaction.EvolutionGoal {
	t.Helper()
	stored, _, err := orch.evolutionStore.UpsertGoalFromOrigin(context.Background(), goal)
	if err != nil {
		t.Fatalf("seed goal %s: %v", goal.ID, err)
	}
	return stored
}

func TestRSICycleExperienceUnifiesSuccessAndFailure(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	submitter := &r05ExperienceSubmitter{}
	orch.SetReflectionSubmitter(submitter.SubmitReflectionCandidate)
	goal := seedR05ExperienceGoal(t, orch, interaction.EvolutionGoal{
		ID: "goal-r05-success", SpaceID: "space-prod", CharacterID: "char-owner", ConversationID: "conv-owner",
		Objective: "improve retrieval grounding", Scope: "space:space-prod", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy",
	})

	cand := interaction.EvolutionCandidate{ID: "cand-r05", GoalID: goal.ID, ProposalID: "prop-r05", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy"}
	success := RSICycleRecord{
		SpaceID: "space-prod", CycleID: "cycle-r05-success", GoalID: goal.ID, ProposalID: "prop-r05", CandidateID: cand.ID,
		TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy", EvaluationDigest: "eval-r05-success",
		Promoted: true, HiddenMRR: 0.82, RecordedAt: "2026-12-09T00:00:00Z",
	}
	if err := orch.recordCycleTraceAndMemory(ctx, cand, success, nil, false); err != nil {
		t.Fatalf("record success experience: %v", err)
	}

	failure := success
	failure.CycleID = "cycle-r05-failure"
	failure.Promoted = false
	failure.HiddenMRR = 0
	failure.Error = "evaluation hard gate failed: safety violation"
	if err := orch.recordCycleTraceAndMemory(ctx, cand, failure, nil, false); err != nil {
		t.Fatalf("record failure experience: %v", err)
	}

	requests := submitter.requests()
	if len(requests) != 2 {
		t.Fatalf("expected 2 experience memories, got %d: %+v", len(requests), requests)
	}
	succeeded := requests[0]
	if succeeded.CharacterID != "char-owner" || succeeded.ConversationID != "conv-owner" {
		t.Fatalf("success memory lost owner scope: %+v", succeeded)
	}
	if succeeded.Status != "hypothesis" || succeeded.Verified {
		t.Fatalf("unverified success must remain hypothesis: %+v", succeeded)
	}
	for _, want := range []string{"outcome=succeeded", "goal=" + goal.ID, "candidate=cand-r05", "evaluation=eval-r05-success"} {
		if !strings.Contains(succeeded.Abstract, want) {
			t.Fatalf("success abstract missing %q: %q", want, succeeded.Abstract)
		}
	}
	failed := requests[1]
	if !strings.Contains(failed.Topic, "failed") || !strings.Contains(failed.Abstract, "counterexample=evaluation hard gate failed: safety violation") {
		t.Fatalf("failure counterexample missing: %+v", failed)
	}

	trials, total, err := orch.evolutionStore.ListTrialTraces(ctx, "space-prod", goal.ID, 20, 0)
	if err != nil || total != 2 {
		t.Fatalf("trial experience not retrievable: total=%d err=%v", total, err)
	}
	var succeededTrial, failedTrial bool
	for _, trial := range trials {
		if trial.CycleID == success.CycleID && trial.Promoted {
			succeededTrial = true
		}
		if trial.CycleID == failure.CycleID && trial.Error == failure.Error {
			failedTrial = true
		}
	}
	if !succeededTrial || !failedTrial {
		t.Fatalf("success/failure trials not retrievable: %+v", trials)
	}
	traces, traceTotal, err := orch.evolutionStore.ListSearchTraces(ctx, goal.ID, 20, 0)
	if err != nil || traceTotal != 2 || len(traces) != 2 {
		t.Fatalf("search experience not retrievable: total=%d err=%v", traceTotal, err)
	}
	var counterexample bool
	for _, record := range traces {
		for _, node := range record.Trace.Nodes {
			if strings.Contains(node.FailureReason, "safety violation") {
				counterexample = true
			}
		}
	}
	if !counterexample {
		t.Fatalf("search traces lost failure reason: %+v", traces)
	}
}

func TestRSICycleExperienceDuplicateWriteIdentityStable(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	submitter := &r05ExperienceSubmitter{}
	orch.SetReflectionSubmitter(submitter.SubmitReflectionCandidate)
	goal := seedR05ExperienceGoal(t, orch, interaction.EvolutionGoal{ID: "goal-r05-dupe", SpaceID: "space-prod", Objective: "repeat", Scope: "space:space-prod"})
	rec := RSICycleRecord{SpaceID: "space-prod", CycleID: "cycle-r05-dupe", GoalID: goal.ID, CandidateID: "cand-r05-dupe", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy", EvaluationDigest: "eval-r05-dupe", Promoted: true}
	cand := interaction.EvolutionCandidate{ID: rec.CandidateID, GoalID: goal.ID, TargetKind: rec.TargetKind, TargetID: rec.TargetID}
	if err := orch.recordCycleTraceAndMemory(ctx, cand, rec, nil, false); err != nil {
		t.Fatal(err)
	}
	replayed, ok := interaction.BuildCycleExperienceMemory(orch.cycleExperienceEvidence(ctx, cand, rec, rec.CycleID, nil))
	if !ok {
		t.Fatal("rebuild experience memory")
	}
	requests := submitter.requests()
	if len(requests) != 1 {
		t.Fatalf("expected one recorded experience, got %d", len(requests))
	}
	recorded := requests[0]
	if recorded.CandidateID != replayed.CandidateID || recorded.RequestID != replayed.RequestID || recorded.Topic != replayed.Topic || recorded.Abstract != replayed.Abstract {
		t.Fatalf("duplicate experience identity differs: %+v vs %+v", recorded, replayed)
	}
	if memorySubmissionFingerprint(recorded.RequestID, recorded.CandidateID, recorded.Topic) != memorySubmissionFingerprint(replayed.RequestID, replayed.CandidateID, replayed.Topic) {
		t.Fatalf("duplicate experience would not hit the same owner receipt")
	}
}

func TestRSICycleExperienceDoesNotCopyGoalObjective(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	submitter := &r05ExperienceSubmitter{}
	orch.SetReflectionSubmitter(submitter.SubmitReflectionCandidate)
	raw := strings.Repeat("绝密原始消息", 200)
	goal := seedR05ExperienceGoal(t, orch, interaction.EvolutionGoal{ID: "goal-r05-raw", SpaceID: "space-prod", CharacterID: "char-owner", Objective: raw, Scope: "space:space-prod"})
	rec := RSICycleRecord{SpaceID: "space-prod", CycleID: "cycle-r05-raw", GoalID: goal.ID, CandidateID: "cand-r05-raw", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy", Promoted: true}
	if err := orch.recordCycleTraceAndMemory(context.Background(), interaction.EvolutionCandidate{ID: rec.CandidateID, GoalID: goal.ID}, rec, nil, false); err != nil {
		t.Fatal(err)
	}
	requests := submitter.requests()
	if len(requests) != 1 {
		t.Fatalf("expected one experience memory, got %d", len(requests))
	}
	if !strings.Contains(requests[0].Abstract, "goal="+goal.ID) {
		t.Fatalf("goal association missing: %q", requests[0].Abstract)
	}
	if strings.Contains(requests[0].Abstract, raw) || strings.Contains(requests[0].Abstract, "绝密原始消息") {
		t.Fatalf("user goal text was copied into unified memory: %q", requests[0].Abstract)
	}
}

func TestRSICycleExperienceHonorsGoalOwnerScope(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	submitter := &r05ExperienceSubmitter{}
	orch.SetReflectionSubmitter(submitter.SubmitReflectionCandidate)
	own := seedR05ExperienceGoal(t, orch, interaction.EvolutionGoal{ID: "goal-r05-own", SpaceID: "space-prod", CharacterID: "char-own", ConversationID: "conv-own", Objective: "own", Scope: "space:space-prod"})
	foreign := seedR05ExperienceGoal(t, orch, interaction.EvolutionGoal{ID: "goal-r05-foreign", SpaceID: "space-foreign", CharacterID: "char-foreign", ConversationID: "conv-foreign", Objective: "foreign", Scope: "space:space-foreign"})

	ownRec := RSICycleRecord{SpaceID: "space-prod", CycleID: "cycle-r05-own", GoalID: own.ID, CandidateID: "cand-own", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy", Promoted: true, Error: ""}
	foreignRec := RSICycleRecord{SpaceID: "space-foreign", CycleID: "cycle-r05-foreign", GoalID: foreign.ID, CandidateID: "cand-foreign", TargetKind: interaction.EvolutionTargetKindStrategy, TargetID: "core.strategy", Error: "foreign failure"}
	if err := orch.recordCycleTraceAndMemory(ctx, interaction.EvolutionCandidate{ID: ownRec.CandidateID, GoalID: own.ID}, ownRec, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := orch.recordCycleTraceAndMemory(ctx, interaction.EvolutionCandidate{ID: foreignRec.CandidateID, GoalID: foreign.ID}, foreignRec, nil, false); err != nil {
		t.Fatal(err)
	}
	requests := submitter.requests()
	if len(requests) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(requests))
	}
	if requests[0].CharacterID != "char-own" || requests[0].ConversationID != "conv-own" {
		t.Fatalf("owner scope not honored: %+v", requests[0])
	}
	if requests[1].CharacterID != "char-foreign" || strings.Contains(requests[0].Abstract, "char-foreign") {
		t.Fatalf("cross-role scope leaked: %+v", requests)
	}

	visible, total, err := orch.evolutionStore.ListTrialTraces(ctx, "space-prod", "", 20, 0)
	if err != nil || total != 1 || visible[0].CycleID != ownRec.CycleID {
		t.Fatalf("foreign-space trial must not be readable: total=%d trials=%+v err=%v", total, visible, err)
	}
	visibleForeign, foreignTotal, err := orch.evolutionStore.ListTrialTraces(ctx, "space-foreign", "", 20, 0)
	if err != nil || foreignTotal != 1 || visibleForeign[0].CycleID != foreignRec.CycleID {
		t.Fatalf("owner must read own foreign-space trials: total=%d err=%v", foreignTotal, err)
	}
}

func TestRSICycleExperienceDeletedMemoryNotRetrievable(t *testing.T) {
	engine, db := newR0404MemoryEngine(t)
	ctx := context.Background()
	request := business.Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "r05-experience-delete"}
	view, err := engine.Query(ctx, request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatalf("query memory scope: %v", err)
	}
	experience, ok := interaction.BuildCycleExperienceMemory(interaction.CycleExperienceEvidence{
		Outcome:          interaction.CycleExperienceOutcomeFailed,
		Scope:            interaction.ReflectionScopeKey{SpaceID: "core", CharacterID: "role", ConversationID: "conv-r05"},
		GoalID:           "goal-r05-delete",
		TargetKind:       interaction.EvolutionTargetKindStrategy,
		TargetID:         "core.strategy",
		CandidateID:      "cand-r05-delete",
		CycleID:          "cycle-r05-delete",
		TrialID:          "cycle-r05-delete",
		EvaluationDigest: "eval-r05-delete",
		Error:            "evaluation hard gate failed: safety violation",
	})
	if !ok {
		t.Fatal("build experience memory")
	}
	memoryID := experience.CandidateID
	body, err := json.Marshal(map[string]any{
		"key": "reflection:" + experience.Status + ":" + experience.CandidateID + ":" + experience.Topic,
		"content": map[string]any{
			"value":         experience.Abstract,
			"memoryType":    "fact",
			"importance":    experience.Importance,
			"source":        "reviewed",
			"sourceSpaceId": "core",
			"sourceRoleId":  "role",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	applyR0404MemoryMutation(t, db, view.Scope, coordination.Mutation{Kind: "memory", ID: memoryID, RoleID: view.Scope.RoleID, Body: body})

	found, err := engine.SearchOwnedMemories(ctx, request, business.MemoryManagementQuery{Mode: "keyword", Query: "safety violation", Limit: 10})
	if err != nil {
		t.Fatalf("search owned memories before delete: %v", err)
	}
	if len(found.Resources) != 1 || found.Resources[0].ID != memoryID {
		t.Fatalf("experience memory not retrievable before delete: %+v", found.Resources)
	}

	_, err = engine.DeleteOwnedMemory(ctx, request, business.MemoryConsumerEntry{
		Resource: coordination.Resource{OwnerID: view.Scope.ResourceOwnerID, Kind: "memory", ID: memoryID, Revision: 1, RoleID: view.Scope.RoleID},
		Scope:    view.Scope,
	}, "all")
	if err != nil {
		t.Fatalf("delete owned experience memory: %v", err)
	}
	after, err := engine.SearchOwnedMemories(ctx, request, business.MemoryManagementQuery{Mode: "keyword", Query: "safety violation", Limit: 10})
	if err != nil {
		t.Fatalf("search owned memories after delete: %v", err)
	}
	if len(after.Resources) != 0 {
		t.Fatalf("deleted experience memory still retrievable: %+v", after.Resources)
	}
}
