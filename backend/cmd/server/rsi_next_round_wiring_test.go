package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	coreeval "github.com/u-ai/backend/internal/evaluation"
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

func setNextRoundActivePolicy(t *testing.T, o *rsiOrchestrator, patch map[string]int) {
	t.Helper()
	policy, err := metapolicy.ApplyCandidate(metapolicy.DefaultMetaPolicy(), patch)
	if err != nil {
		t.Fatalf("construct meta policy: %v", err)
	}
	o.metaController.mu.Lock()
	o.metaController.activePolicy = policy
	o.metaController.mu.Unlock()
}

func planNextRoundDecisionWithPolicy(t *testing.T, o *rsiOrchestrator, goalID string, patch map[string]int) metapolicy.NextRoundDecision {
	t.Helper()
	ctx := context.Background()
	policy := o.metaController.ActivePolicy()
	if len(patch) > 0 {
		patched, err := metapolicy.ApplyCandidate(policy, patch)
		if err != nil {
			t.Fatalf("construct meta policy: %v", err)
		}
		policy = patched
	}
	records, _, err := o.evolutionStore.ListSearchTraces(ctx, goalID, 50, 0)
	if err != nil {
		t.Fatalf("list search traces: %v", err)
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].CreatedAt.Equal(records[j].CreatedAt) {
			return records[i].RootID < records[j].RootID
		}
		return records[i].CreatedAt.Before(records[j].CreatedAt)
	})
	traces := make([]metapolicy.SearchTrace, 0, len(records))
	for _, record := range records {
		traces = append(traces, record.Trace)
	}
	decision, err := metapolicy.NewSearchNextRoundPlanner().PlanNextRound(traces, policy)
	if err != nil {
		t.Fatalf("plan next round decision: %v", err)
	}
	return decision
}

func newNextRoundCycleEnv(t *testing.T) (*rsiOrchestrator, *interaction.EvolutionStore) {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "next-round-cycle.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	orch.EnableSimulationFixtures()
	metaController, err := NewRSIMetaController(db)
	if err != nil {
		t.Fatalf("open meta controller: %v", err)
	}
	orch.metaController = metaController
	return orch, orch.evolutionStore
}

func createNextRoundGoal(t *testing.T, store *interaction.EvolutionStore, goalID string) interaction.EvolutionGoal {
	t.Helper()
	goal, _, err := store.UpsertGoalFromOrigin(context.Background(), interaction.EvolutionGoal{
		ID:              goalID,
		OriginType:      "test",
		SourceRequestID: "test-" + goalID,
		SpaceID:         "space-prod",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        interaction.ToolRankingStrategyTarget,
		Objective:       "promote tool ranking policy",
		Scope:           "space:space-prod",
	})
	if err != nil {
		t.Fatalf("create goal %s: %v", goalID, err)
	}
	return goal
}

type recordingNextRoundBuilder struct {
	mu        sync.Mutex
	calls     int
	kind      string
	proposals []interaction.EvolutionProposal
	snapshots []interaction.CandidateSnapshot
}

func (b *recordingNextRoundBuilder) Kind() string { return b.kind }

func (b *recordingNextRoundBuilder) Build(proposal interaction.EvolutionProposal, snapshot interaction.CandidateSnapshot) (interaction.EvolutionCandidate, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	b.proposals = append(b.proposals, proposal)
	b.snapshots = append(b.snapshots, snapshot)
	id := fmt.Sprintf("built-%d", b.calls)
	return interaction.EvolutionCandidate{
		ID:             id,
		ProposalID:     proposal.ID,
		GoalID:         proposal.GoalID,
		TargetKind:     interaction.EvolutionTargetKindStrategy,
		TargetID:       snapshot.Target,
		SnapshotHash:   snapshot.ComputeSnapshotHash(),
		TargetRevision: snapshot.Revision,
		State:          interaction.EvolutionSnapshot,
		Revision:       1,
		ArtifactRef:    interaction.EvolutionBuildArtifactsPrefix + "strategy/" + id + ".json",
		ArtifactDigest: "sha256:" + id,
	}, nil
}

func failingNextRoundMeasuredCases() []coreeval.MeasuredCase {
	return []coreeval.MeasuredCase{{CaseID: "eval-fail", Recall: 0.1, MRR: 0.1, NDCG: 0.1, Groundedness: 0.1, LatencyMs: 10, SafetyFails: 0}}
}

func TestRSINextRoundSelectionFollowsMetaPolicyOrder(t *testing.T) {
	ctx := context.Background()
	o, store := newNextRoundWiringEnv(t)
	addNextRoundCandidate(t, store, "cand-b")
	addNextRoundCandidate(t, store, "cand-a")
	recordNextRoundTrace(t, store, "goal-next", 300, 100)

	defaultPlan, err := o.PlanNextRoundCandidates(ctx, "goal-next", 50)
	if err != nil {
		t.Fatalf("default plan: %v", err)
	}
	if got := strings.Join(defaultPlan.CandidateIDs, ","); got != "cand-b,cand-a" {
		t.Fatalf("default policy order = %q want cand-b,cand-a", got)
	}

	pool := []interaction.EvolutionCandidate{
		{ID: "cand-a", GoalID: "goal-next", TargetKind: "strategy", TargetID: "core.strategy", State: interaction.EvolutionSnapshot, Revision: 1},
		{ID: "cand-b", GoalID: "goal-next", TargetKind: "strategy", TargetID: "core.strategy", State: interaction.EvolutionSnapshot, Revision: 1},
	}
	goals := map[string]interaction.EvolutionGoal{"goal-next": {ID: "goal-next", SpaceID: "space-x"}}
	scope := interaction.NextRoundScope{GoalID: "goal-next", SpaceID: "space-x", TargetKind: "strategy", TargetID: "core.strategy"}
	budget := interaction.NextRoundBudget{TotalMicro: 500000, PerCandidateMicro: 40000, MaxExpansions: 8}

	defaultSelection := interaction.SelectNextRoundCandidates(defaultPlan.CandidateIDs, budget, pool, goals, scope)
	if defaultSelection.SelectedID != "cand-b" || !defaultSelection.SelectedReuse {
		t.Fatalf("default selection must reuse cheaper candidate first: %+v", defaultSelection)
	}
	if got := strings.Join(defaultSelection.QueueIDs(), ","); got != "cand-b,cand-a" {
		t.Fatalf("default queue = %q", got)
	}

	setNextRoundActivePolicy(t, o, map[string]int{"priority.cost_weight_permille": 0})
	noCostPlan, err := o.PlanNextRoundCandidates(ctx, "goal-next", 50)
	if err != nil {
		t.Fatalf("no-cost plan: %v", err)
	}
	if got := strings.Join(noCostPlan.CandidateIDs, ","); got != "cand-a,cand-b" {
		t.Fatalf("zero cost-weight order = %q want cand-a,cand-b", got)
	}
	noCostSelection := interaction.SelectNextRoundCandidates(noCostPlan.CandidateIDs, budget, pool, goals, scope)
	if noCostSelection.SelectedID != "cand-a" || !noCostSelection.SelectedReuse {
		t.Fatalf("zero cost-weight selection must switch to cand-a: %+v", noCostSelection)
	}
	if defaultSelection.SelectedID == noCostSelection.SelectedID {
		t.Fatal("different meta policies produced the same executed candidate")
	}
	t.Logf("policy orders: default=%v selected=%s; zero-cost=%v selected=%s",
		defaultPlan.CandidateIDs, defaultSelection.SelectedID, noCostPlan.CandidateIDs, noCostSelection.SelectedID)
}

func TestRSINextRoundExecutionReachesBuilderAndForgeryIsOverwritten(t *testing.T) {
	ctx := context.Background()
	o, store := newNextRoundCycleEnv(t)
	createNextRoundGoal(t, store, "goal-cycle")
	recordNextRoundTrace(t, store, "goal-cycle", 300, 100)

	recorder := &recordingNextRoundBuilder{kind: interaction.EvolutionTargetKindStrategy}
	o.evolutionBuilderForKind = func(kind string, _ *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error) {
		if kind != interaction.EvolutionTargetKindStrategy {
			t.Fatalf("unexpected builder kind %q", kind)
		}
		return recorder, nil
	}

	decision := planNextRoundDecisionWithPolicy(t, o, "goal-cycle", nil)
	execution := &RSINextRoundExecution{
		CandidateIDs:          decision.CandidateIDs,
		DecisionDigest:        decision.Digest,
		PolicyDigest:          decision.PolicyDigest,
		StopReason:            decision.StopReason,
		TotalCostMicro:        decision.Budget.TotalMicro,
		PerCandidateCostMicro: decision.Budget.PerCandidateMicro,
		MaxExpansions:         decision.Budget.MaxExpansions,
	}
	payload := map[string]string{
		"kind":                    "strategy",
		"lexical":                 "1.0",
		"domain":                  "0.5",
		"usage":                   "0.0",
		"explicit":                "0.0",
		"nextRoundCandidateIds":   "forged-cand-z",
		"nextRoundSelectedId":     "forged-selected",
		"nextRoundDecisionDigest": "forged-digest",
	}
	req := RSIEvolutionCycleRequest{
		SpaceID:       "space-prod",
		GoalID:        "goal-cycle",
		TargetKind:    interaction.EvolutionTargetKindStrategy,
		TargetID:      interaction.ToolRankingStrategyTarget,
		Objective:     "promote tool ranking policy",
		Source:        "test",
		Explicit:      true,
		ApproverID:    "owner-1",
		Payload:       payload,
		MeasuredCases: failingNextRoundMeasuredCases(),
		NextRound:     execution,
	}
	rec, cycleErr := o.RunEvolutionCycle(ctx, req)
	if cycleErr == nil || !strings.Contains(cycleErr.Error(), "hard gate failed") {
		t.Fatalf("expected deterministic hard-gate failure after build, got rec=%+v err=%v", rec, cycleErr)
	}
	if recorder.calls != 1 {
		t.Fatalf("builder must be called once for the selected expansion, calls=%d", recorder.calls)
	}
	snapshot := recorder.snapshots[0]
	if got := snapshot.Payload["nextRoundCandidateIds"]; got != strings.Join(decision.CandidateIDs, ",") {
		t.Fatalf("authoritative planned ids not carried into builder input: %q", got)
	}
	if got := snapshot.Payload["nextRoundSelectedId"]; got != "cand-b" {
		t.Fatalf("builder input selected id = %q want cand-b", got)
	}
	if got := snapshot.Payload["nextRoundSelectedReuse"]; got != "false" {
		t.Fatalf("builder input reuse flag = %q want false", got)
	}
	if got := snapshot.Payload["nextRoundDecisionDigest"]; got != decision.Digest {
		t.Fatalf("builder input decision digest = %q want %q", got, decision.Digest)
	}
	if rec.CandidateID != "built-1" || rec.NextRoundSelectedID != "cand-b" {
		t.Fatalf("selection/log mismatch: candidate=%s selected=%s", rec.CandidateID, rec.NextRoundSelectedID)
	}
	if strings.Join(rec.NextRoundQueueIDs, ",") != strings.Join(decision.CandidateIDs, ",") {
		t.Fatalf("recorded queue %v does not match planned order %v", rec.NextRoundQueueIDs, decision.CandidateIDs)
	}
	if rec.NextRoundDecisionDigest != decision.Digest || rec.NextRoundPolicyDigest != decision.PolicyDigest {
		t.Fatalf("cycle record missing decision summary: %+v", rec)
	}

	setNextRoundActivePolicy(t, o, map[string]int{"priority.cost_weight_permille": 0})
	secondDecision := planNextRoundDecisionWithPolicy(t, o, "goal-cycle", map[string]int{"priority.cost_weight_permille": 0})
	execution.CandidateIDs = secondDecision.CandidateIDs
	execution.DecisionDigest = secondDecision.Digest
	execution.PolicyDigest = secondDecision.PolicyDigest
	secondRec, secondErr := o.RunEvolutionCycle(ctx, req)
	if secondErr == nil || !strings.Contains(secondErr.Error(), "hard gate failed") {
		t.Fatalf("expected deterministic hard-gate failure on second run, got rec=%+v err=%v", secondRec, secondErr)
	}
	if recorder.calls != 2 {
		t.Fatalf("second policy must drive a second builder call in its own order, calls=%d", recorder.calls)
	}
	if got := recorder.snapshots[1].Payload["nextRoundSelectedId"]; got != "cand-a" {
		t.Fatalf("second policy builder input selected id = %q want cand-a", got)
	}
	if secondRec.CandidateID != "built-2" || secondRec.NextRoundSelectedID != "cand-a" {
		t.Fatalf("second selection/log mismatch: candidate=%s selected=%s", secondRec.CandidateID, secondRec.NextRoundSelectedID)
	}
	t.Logf("builder call order: [%s,%s]; selected ids: [%s,%s]",
		recorder.snapshots[0].Payload["nextRoundSelectedId"], recorder.snapshots[1].Payload["nextRoundSelectedId"],
		rec.NextRoundSelectedID, secondRec.NextRoundSelectedID)
}

func TestRSINextRoundReuseSkipsBuilderAndMatchesCandidateID(t *testing.T) {
	ctx := context.Background()
	o, store := newNextRoundCycleEnv(t)
	createNextRoundGoal(t, store, "goal-reuse")
	if err := store.Add(interaction.EvolutionCandidate{
		ID: "cand-b", GoalID: "goal-reuse", ProposalID: "proposal-past", TargetKind: interaction.EvolutionTargetKindStrategy,
		TargetID: interaction.ToolRankingStrategyTarget, SnapshotHash: "cand:past", ArtifactRef: interaction.EvolutionBuildArtifactsPrefix + "strategy/past.json",
		ArtifactDigest: "sha256:past", ContractVersion: "tool-ranking-v1", TargetRevision: "rev-past",
		State: interaction.EvolutionSnapshot, Revision: 1,
	}); err != nil {
		t.Fatalf("seed reusable candidate: %v", err)
	}
	if err := store.Add(interaction.EvolutionCandidate{
		ID: "cand-a", GoalID: "goal-reuse", ProposalID: "proposal-past-a", TargetKind: interaction.EvolutionTargetKindStrategy,
		TargetID: interaction.ToolRankingStrategyTarget, SnapshotHash: "cand:past-a", ArtifactRef: interaction.EvolutionBuildArtifactsPrefix + "strategy/past-a.json",
		ArtifactDigest: "sha256:past-a", ContractVersion: "tool-ranking-v1", TargetRevision: "rev-past",
		State: interaction.EvolutionSnapshot, Revision: 1,
	}); err != nil {
		t.Fatalf("seed companion candidate: %v", err)
	}
	recordNextRoundTrace(t, store, "goal-reuse", 300, 100)

	recorder := &recordingNextRoundBuilder{kind: interaction.EvolutionTargetKindStrategy}
	o.evolutionBuilderForKind = func(kind string, _ *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error) {
		return recorder, nil
	}
	plan, err := o.PlanNextRoundCandidates(ctx, "goal-reuse", 50)
	if err != nil {
		t.Fatalf("plan next round: %v", err)
	}
	req := RSIEvolutionCycleRequest{
		SpaceID:       "space-prod",
		GoalID:        "goal-reuse",
		TargetKind:    interaction.EvolutionTargetKindStrategy,
		TargetID:      interaction.ToolRankingStrategyTarget,
		Objective:     "promote tool ranking policy",
		Source:        "test",
		Explicit:      true,
		ApproverID:    "owner-1",
		Payload:       map[string]string{"kind": "strategy", "lexical": "1.0", "domain": "0.5", "usage": "0.0", "explicit": "0.0"},
		MeasuredCases: failingNextRoundMeasuredCases(),
		NextRound: &RSINextRoundExecution{
			CandidateIDs:          plan.CandidateIDs,
			DecisionDigest:        plan.Decision.Digest,
			PolicyDigest:          plan.Decision.PolicyDigest,
			StopReason:            plan.Decision.StopReason,
			TotalCostMicro:        plan.TotalCostMicro,
			PerCandidateCostMicro: plan.PerCandidateCostMicro,
			MaxExpansions:         plan.MaxExpansions,
		},
	}
	rec, cycleErr := o.RunEvolutionCycle(ctx, req)
	if cycleErr == nil || !strings.Contains(cycleErr.Error(), "hard gate failed") {
		t.Fatalf("expected deterministic hard-gate failure, got rec=%+v err=%v", rec, cycleErr)
	}
	if recorder.calls != 0 {
		t.Fatalf("reusable candidate must skip the builder, calls=%d", recorder.calls)
	}
	if rec.CandidateID != "cand-b" || rec.NextRoundSelectedID != "cand-b" || !rec.NextRoundSelectedReuse {
		t.Fatalf("reuse selection/log mismatch: %+v", rec)
	}
	stored, getErr := store.Get("cand-b")
	if getErr != nil {
		t.Fatalf("load reused candidate: %v", getErr)
	}
	if stored.State != interaction.EvolutionRejected {
		t.Fatalf("reused candidate must flow through trialing to evaluated/rejected, state=%s", stored.State)
	}
}

func TestRSINextRoundSelectionFiltersScopeDependenciesAndBudget(t *testing.T) {
	pool := []interaction.EvolutionCandidate{
		{ID: "cand-wrong-target", GoalID: "goal-x", TargetKind: "strategy", TargetID: "other.target", State: interaction.EvolutionProposed, Revision: 1},
		{ID: "cand-dep-unmet", GoalID: "goal-x", TargetKind: "strategy", TargetID: "core.strategy", DependsOn: []string{"dep-missing"}, State: interaction.EvolutionProposed, Revision: 1},
		{ID: "cand-terminal", GoalID: "goal-x", TargetKind: "strategy", TargetID: "core.strategy", State: interaction.EvolutionRejected, Revision: 1},
		{ID: "dep-ok", GoalID: "goal-x", TargetKind: "skill", TargetID: "skill.x", State: interaction.EvolutionEvaluated, Revision: 2},
		{ID: "cand-ok", GoalID: "goal-x", TargetKind: "strategy", TargetID: "core.strategy", DependsOn: []string{"dep-ok"}, State: interaction.EvolutionSnapshot, Revision: 1},
	}
	goals := map[string]interaction.EvolutionGoal{"goal-x": {ID: "goal-x", SpaceID: "space-x"}}
	scope := interaction.NextRoundScope{GoalID: "goal-x", SpaceID: "space-x", TargetKind: "strategy", TargetID: "core.strategy"}
	budget := interaction.NextRoundBudget{TotalMicro: 500000, PerCandidateMicro: 40000, MaxExpansions: 8}
	selection := interaction.SelectNextRoundCandidates(
		[]string{"cand-wrong-target", "cand-dep-unmet", "cand-terminal", "cand-ok"}, budget, pool, goals, scope)
	if selection.SelectedID != "cand-ok" || !selection.SelectedReuse {
		t.Fatalf("scope/dependency/terminal candidates must be skipped, selected=%+v", selection.SelectedID)
	}
	reasons := make(map[string]string, len(selection.Queue))
	for _, choice := range selection.Queue {
		reasons[choice.CandidateID] = choice.Reason
	}
	if reasons["cand-wrong-target"] != "target_mismatch" || reasons["cand-dep-unmet"] != "dependency_unmet:dep-missing" || reasons["cand-terminal"] != "unavailable_terminal" {
		t.Fatalf("unexpected filter reasons: %+v", reasons)
	}

	tightBudget := interaction.NextRoundBudget{TotalMicro: 40000, PerCandidateMicro: 40000, MaxExpansions: 1}
	tight := interaction.SelectNextRoundCandidates([]string{"cand-ok", "cand-terminal"}, tightBudget, pool, goals, scope)
	if tight.SelectedID != "cand-ok" {
		t.Fatalf("budget must keep the first eligible candidate, got %q", tight.SelectedID)
	}
	if len(tight.Queue) != 2 || tight.Queue[1].Reason != "budget_exceeded" {
		t.Fatalf("second candidate must be blocked by budget: %+v", tight.Queue)
	}
}
