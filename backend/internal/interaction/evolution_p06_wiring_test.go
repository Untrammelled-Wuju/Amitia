package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/meta/policy"
	"gorm.io/gorm"
)

func p06WiringInt64(value int64) *int64 {
	return &value
}

func p06WiringFloat(value float64) *float64 {
	return &value
}

func p06WiringTrace(root string) policy.SearchTrace {
	return policy.SearchTrace{
		RootID: root,
		Nodes: []policy.SearchNode{
			{
				ID:               root,
				Attempt:          1,
				Order:            1,
				CandidateCount:   2,
				BudgetAllocation: map[string]int64{"max_cost_micro": 500},
				Unexplored:       []string{"cand-a", "cand-b"},
			},
			{
				ID:                "cand-a",
				ParentID:          root,
				CandidatePolicyID: "policy-a",
				ParentVersion:     "rev-1",
				Attempt:           1,
				Order:             2,
				ObservedCostMicro: p06WiringInt64(0),
				OutcomeMetric:     p06WiringFloat(0.75),
				CandidateCount:    1,
				BudgetAllocation:  map[string]int64{"per_node_cost_micro": 100},
			},
			{
				ID:                "cand-b",
				ParentID:          root,
				CandidatePolicyID: "policy-b",
				ParentVersion:     "rev-1",
				Attempt:           1,
				Order:             3,
				CostUnknown:       true,
				FailureReason:     "hard_gate_failed: raw provider error",
				CandidateCount:    1,
			},
		},
	}
}

func TestP06SearchTracePersistenceSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "search-traces.db")
	db1, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	prepareEvolutionTestDatabase(t, db1)
	store1, err := NewPersistentEvolutionStore(db1)
	if err != nil {
		t.Fatalf("new store1: %v", err)
	}
	goal, _, err := store1.UpsertGoalFromOrigin(ctx, EvolutionGoal{SpaceID: "space-a", Objective: "trace-goal", Scope: "space:space-a"})
	if err != nil {
		t.Fatalf("upsert goal: %v", err)
	}
	first := policy.SearchTraceRecord{
		RootID:            "root-a",
		GoalID:            goal.ID,
		CandidatePolicyID: "run-policy",
		CreatedAt:         time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC),
		Trace:             p06WiringTrace("root-a"),
	}
	second := policy.SearchTraceRecord{
		RootID:            "root-b",
		GoalID:            goal.ID,
		CandidatePolicyID: "run-policy",
		CreatedAt:         time.Date(2026, 12, 4, 2, 3, 4, 0, time.UTC),
		Trace:             p06WiringTrace("root-b"),
	}
	if err := store1.RecordSearchTrace(ctx, first); err != nil {
		t.Fatalf("record first trace: %v", err)
	}
	if err := store1.RecordSearchTrace(ctx, second); err != nil {
		t.Fatalf("record second trace: %v", err)
	}

	db2, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	store2, err := NewPersistentEvolutionStore(db2)
	if err != nil {
		t.Fatalf("new store2: %v", err)
	}
	records, total, err := store2.ListSearchTraces(ctx, goal.ID, 10, 0)
	if err != nil {
		t.Fatalf("list after restart: %v", err)
	}
	if total != 2 || len(records) != 2 {
		t.Fatalf("restart history size wrong: total=%d len=%d", total, len(records))
	}
	if records[0].RootID != "root-b" || records[1].RootID != "root-a" {
		t.Fatalf("restart history order wrong: %s,%s", records[0].RootID, records[1].RootID)
	}
	known := records[1].Trace.Nodes[1]
	if known.CandidatePolicyID != "policy-a" || known.ParentVersion != "rev-1" {
		t.Fatalf("candidate policy or parent version lost: %+v", known)
	}
	if known.ObservedCostMicro == nil || *known.ObservedCostMicro != 0 {
		t.Fatalf("real zero cost did not round trip: %+v", known.ObservedCostMicro)
	}
	if known.OutcomeMetric == nil || *known.OutcomeMetric != 0.75 {
		t.Fatalf("outcome metric did not round trip: %+v", known.OutcomeMetric)
	}
	if known.CandidateCount != 1 || known.BudgetAllocation["per_node_cost_micro"] != 100 {
		t.Fatalf("candidate count or budget allocation lost: %+v", known)
	}
	unknown := records[1].Trace.Nodes[2]
	if !unknown.CostUnknown || unknown.ObservedCostMicro != nil {
		t.Fatalf("unknown cost flag not preserved: %+v", unknown)
	}
	if unknown.FailureReason != "hard_gate_failed: raw provider error" {
		t.Fatalf("raw failure reason lost: %q", unknown.FailureReason)
	}
	if !records[1].CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("created time lost: %v != %v", records[1].CreatedAt, first.CreatedAt)
	}

	fetched, err := store2.GetSearchTrace(ctx, "root-a")
	if err != nil {
		t.Fatalf("get trace: %v", err)
	}
	if fetched.RootID != "root-a" || len(fetched.Trace.Nodes) != 3 {
		t.Fatalf("get trace mismatch: %+v", fetched)
	}
	foreign, foreignTotal, err := store2.ListSearchTraces(ctx, "goal-other", 10, 0)
	if err != nil || foreignTotal != 0 || len(foreign) != 0 {
		t.Fatalf("goal filter failed: total=%d len=%d err=%v", foreignTotal, len(foreign), err)
	}
	if _, err := store2.GetSearchTrace(ctx, "root-missing"); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("missing trace should return domain error: %v", err)
	}
}

func TestP06SearchTraceRejectsInvalidRecord(t *testing.T) {
	ctx := context.Background()
	store := NewEvolutionStore()
	if err := store.RecordSearchTrace(ctx, policy.SearchTraceRecord{RootID: "root-x"}); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("store without persistence should reject trace writes: %v", err)
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "invalid-trace.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	prepareEvolutionTestDatabase(t, db)
	persistent, err := NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("new persistent store: %v", err)
	}
	bad := policy.SearchTraceRecord{RootID: "root-bad", Trace: p06WiringTrace("root-bad")}
	bad.Trace.Nodes[1].Order = 0
	if err := persistent.RecordSearchTrace(ctx, bad); !errors.Is(err, ErrEvolutionDomain) && !strings.Contains(err.Error(), "非法") {
		t.Fatalf("invalid trace should be rejected with original validation error: %v", err)
	}
	missing := policy.SearchTraceRecord{GoalID: "goal-1", Trace: policy.SearchTrace{Nodes: []policy.SearchNode{{ID: "n", Attempt: 1, Order: 1}}}}
	if err := persistent.RecordSearchTrace(ctx, missing); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("trace without root should be rejected: %v", err)
	}
}

func TestP06SearchTraceCorruptRecordReturnsRawError(t *testing.T) {
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "corrupt-trace.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	prepareEvolutionTestDatabase(t, db)
	store, err := NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("new persistent store: %v", err)
	}
	record := policy.SearchTraceRecord{
		RootID:    "root-good",
		GoalID:    "goal-1",
		CreatedAt: time.Date(2026, 12, 4, 3, 4, 5, 0, time.UTC),
		Trace:     p06WiringTrace("root-good"),
	}
	if err := store.RecordSearchTrace(ctx, record); err != nil {
		t.Fatalf("record trace: %v", err)
	}
	if err := db.Model(&EvolutionSearchTraceRecord{}).Where("root_id = ?", "root-good").Update("trace_json", "[broken").Error; err != nil {
		t.Fatalf("corrupt row: %v", err)
	}
	_, _, err = store.ListSearchTraces(ctx, "", 10, 0)
	if err == nil {
		t.Fatal("corrupt trace was silently skipped")
	}
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &syntaxErr) {
		t.Fatalf("expected raw json syntax error, got %v", err)
	}
	if !strings.Contains(err.Error(), "root-good") {
		t.Fatalf("decode error lost trace identity: %v", err)
	}
	if _, err := store.GetSearchTrace(ctx, "root-good"); err == nil {
		t.Fatal("Get path discarded the corrupt record error")
	}
}

func TestP06SearchTraceWriteFailurePropagates(t *testing.T) {
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "write-failure.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	prepareEvolutionTestDatabase(t, db)
	store, err := NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("new persistent store: %v", err)
	}
	if err := db.Migrator().DropTable(&EvolutionSearchTraceRecord{}); err != nil {
		t.Fatalf("drop trace table: %v", err)
	}
	err = store.RecordSearchTrace(ctx, policy.SearchTraceRecord{
		RootID:    "root-write",
		GoalID:    "goal-1",
		CreatedAt: time.Date(2026, 12, 4, 4, 5, 6, 0, time.UTC),
		Trace:     p06WiringTrace("root-write"),
	})
	if err == nil {
		t.Fatal("write failure was swallowed")
	}
	if !strings.Contains(err.Error(), "rsi_evolution_search_traces") {
		t.Fatalf("write error lost underlying database failure: %v", err)
	}
}

func TestP06NextRoundDecisionChangesCandidateOrderAndBudget(t *testing.T) {
	pool := []EvolutionCandidate{
		{ID: "cand-a", GoalID: "goal-a", State: EvolutionSnapshot, Revision: 1},
		{ID: "cand-z", GoalID: "goal-a", State: EvolutionSnapshot, Revision: 1},
		{ID: "cand-m", GoalID: "goal-a", State: EvolutionSnapshot, Revision: 1},
	}
	history := []policy.SearchTrace{
		{
			RootID: "past-root",
			Nodes: []policy.SearchNode{
				{ID: "past-root", Attempt: 1, Order: 1, CostMicro: 10},
				{ID: "cand-z", ParentID: "past-root", Attempt: 1, Order: 2, ObservedCostMicro: p06WiringInt64(100)},
				{ID: "cand-a", ParentID: "past-root", Attempt: 1, Order: 3, ObservedCostMicro: p06WiringInt64(500)},
				{ID: "cand-m", ParentID: "past-root", Attempt: 1, Order: 4, ObservedCostMicro: p06WiringInt64(300)},
			},
		},
		{
			RootID: "current-root",
			Nodes: []policy.SearchNode{
				{ID: "current-root", Attempt: 1, Order: 1, CostMicro: 10, Unexplored: []string{"cand-a", "cand-m", "cand-z"}},
			},
		},
	}
	planner := policy.NewSearchNextRoundPlanner()
	defaultDecision, err := planner.PlanNextRound(history, policy.DefaultMetaPolicy())
	if err != nil {
		t.Fatalf("default decision: %v", err)
	}
	defaultPlan, err := PlanEvolutionNextRound(defaultDecision, pool)
	if err != nil {
		t.Fatalf("default plan: %v", err)
	}
	if strings.Join(defaultPlan.CandidateIDs, ",") != "cand-z,cand-m,cand-a" {
		t.Fatalf("default policy order wrong: %v", defaultPlan.CandidateIDs)
	}
	if len(defaultPlan.Candidates) != 3 || defaultPlan.TotalCostMicro != 500000 || defaultPlan.PerCandidateCostMicro != 40000 {
		t.Fatalf("default plan count/budget wrong: ids=%v total=%d per=%d", defaultPlan.CandidateIDs, defaultPlan.TotalCostMicro, defaultPlan.PerCandidateCostMicro)
	}

	noCostPolicy, err := policy.ApplyCandidate(policy.DefaultMetaPolicy(), map[string]int{"priority.cost_weight_permille": 0})
	if err != nil {
		t.Fatalf("apply no-cost policy: %v", err)
	}
	noCostDecision, err := planner.PlanNextRound(history, noCostPolicy)
	if err != nil {
		t.Fatalf("no-cost decision: %v", err)
	}
	noCostPlan, err := PlanEvolutionNextRound(noCostDecision, pool)
	if err != nil {
		t.Fatalf("no-cost plan: %v", err)
	}
	if strings.Join(noCostPlan.CandidateIDs, ",") != "cand-a,cand-m,cand-z" {
		t.Fatalf("policy did not change candidate order: %v", noCostPlan.CandidateIDs)
	}
	if noCostPlan.Decision.Digest == defaultPlan.Decision.Digest {
		t.Fatal("different policies produced identical decision digest")
	}

	beamPolicy, err := policy.ApplyCandidate(policy.DefaultMetaPolicy(), map[string]int{
		"selection.beam_width":       2,
		"budget.max_cost_micro":      90000,
		"budget.per_node_cost_micro": 60000,
	})
	if err != nil {
		t.Fatalf("apply beam policy: %v", err)
	}
	beamDecision, err := planner.PlanNextRound(history, beamPolicy)
	if err != nil {
		t.Fatalf("beam decision: %v", err)
	}
	beamPlan, err := PlanEvolutionNextRound(beamDecision, pool)
	if err != nil {
		t.Fatalf("beam plan: %v", err)
	}
	if strings.Join(beamPlan.CandidateIDs, ",") != "cand-z,cand-m" {
		t.Fatalf("beam width did not change candidate count/order: %v", beamPlan.CandidateIDs)
	}
	if len(beamPlan.Candidates) != 2 || beamPlan.TotalCostMicro != 90000 || beamPlan.PerCandidateCostMicro != 45000 {
		t.Fatalf("beam plan budget wrong: total=%d per=%d", beamPlan.TotalCostMicro, beamPlan.PerCandidateCostMicro)
	}

	ctx := context.Background()
	store := NewEvolutionStore()
	endToEnd, err := store.PlanNextRoundCandidates(ctx, history, noCostPolicy, pool)
	if err != nil {
		t.Fatalf("store next round plan: %v", err)
	}
	if strings.Join(endToEnd.CandidateIDs, ",") != "cand-a,cand-m,cand-z" {
		t.Fatalf("store-driven decision order wrong: %v", endToEnd.CandidateIDs)
	}
	if endToEnd.PerCandidateCostMicro != noCostPlan.PerCandidateCostMicro || endToEnd.Decision.Digest != noCostPlan.Decision.Digest {
		t.Fatalf("store-driven decision diverged from direct planning: %+v", endToEnd.Decision)
	}
	var missing *EvolutionStore
	if _, err := missing.PlanNextRoundCandidates(ctx, history, policy.DefaultMetaPolicy(), pool); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("nil store should return domain error: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.PlanNextRoundCandidates(canceled, history, policy.DefaultMetaPolicy(), pool); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context should propagate: %v", err)
	}
}

func TestP06NextRoundRejectsMalformedDecision(t *testing.T) {
	pool := []EvolutionCandidate{
		{ID: "cand-a", GoalID: "goal-a", State: EvolutionSnapshot, Revision: 1},
	}
	valid := policy.NextRoundDecision{
		PolicyDigest:   "meta-policy:test",
		CandidateIDs:   []string{"cand-a"},
		CandidateCount: 1,
		Budget:         policy.BudgetAllocation{TotalMicro: 1000, PerCandidateMicro: 1000, MaxExpansions: 2},
	}
	if _, err := PlanEvolutionNextRound(valid, pool); err != nil {
		t.Fatalf("valid decision rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*policy.NextRoundDecision)
	}{
		{"缺少策略摘要", func(d *policy.NextRoundDecision) { d.PolicyDigest = "  " }},
		{"预算为负", func(d *policy.NextRoundDecision) { d.Budget.PerCandidateMicro = -1 }},
		{"数量与列表不一致", func(d *policy.NextRoundDecision) { d.CandidateCount = 9 }},
		{"候选不在池内", func(d *policy.NextRoundDecision) {
			d.CandidateIDs = []string{"ghost"}
			d.CandidateCount = 1
		}},
	}
	for _, testCase := range cases {
		decision := valid
		testCase.mutate(&decision)
		if _, err := PlanEvolutionNextRound(decision, pool); !errors.Is(err, ErrEvolutionDomain) {
			t.Fatalf("%s 应返回领域错误: %v", testCase.name, err)
		}
	}
}

func TestP06NextRoundNeverAddsUnselectedCandidates(t *testing.T) {
	pool := []EvolutionCandidate{{ID: "cand-a"}, {ID: "cand-b"}}
	decision := policy.NextRoundDecision{PolicyDigest: "meta-policy:test", StopReason: policy.NextRoundStopNodeBudget}
	plan, err := PlanEvolutionNextRound(decision, pool)
	if err != nil || len(plan.Candidates) != 0 {
		t.Fatalf("empty decision unexpectedly selected candidates: %+v error=%v", plan, err)
	}
	decision.CandidateIDs = []string{"cand-a", "missing"}
	decision.CandidateCount = 2
	if _, err := PlanEvolutionNextRound(decision, pool); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("missing selected candidate must not be replaced: %v", err)
	}
	decision.CandidateIDs = []string{"cand-a", "cand-a"}
	if _, err := PlanEvolutionNextRound(decision, pool); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("duplicate selection must be rejected: %v", err)
	}
}

func TestP05EvolutionStoreDedupeAndPausedStateAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "p05-dedupe.db")
	db1, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	prepareEvolutionTestDatabase(t, db1)
	store1, err := NewPersistentEvolutionStore(db1)
	if err != nil {
		t.Fatalf("new store1: %v", err)
	}
	goal, created, err := store1.UpsertGoalFromOrigin(ctx, EvolutionGoal{
		SpaceID:         "space-a",
		SourceRequestID: "req-dedupe",
		Objective:       "objective-original",
		Scope:           "space:space-a",
	})
	if err != nil || !created {
		t.Fatalf("create goal: created=%t err=%v", created, err)
	}
	dup, createdDup, err := store1.UpsertGoalFromOrigin(ctx, EvolutionGoal{
		SpaceID:         "space-a",
		SourceRequestID: "req-dedupe",
		Objective:       "objective-changed",
		Scope:           "space:space-a",
	})
	if err != nil || createdDup || dup.ID != goal.ID || dup.Objective != "objective-original" {
		t.Fatalf("request dedupe failed: id=%s created=%t objective=%q err=%v", dup.ID, createdDup, dup.Objective, err)
	}
	noRequest, createdNoRequest, err := store1.UpsertGoalFromOrigin(ctx, EvolutionGoal{
		SpaceID:   "space-a",
		Objective: "objective-no-request",
		Scope:     "space:space-a",
	})
	if err != nil || !createdNoRequest {
		t.Fatalf("create no-request goal: created=%t err=%v", createdNoRequest, err)
	}
	noRequestDup, createdNoRequestDup, err := store1.UpsertGoalFromOrigin(ctx, EvolutionGoal{
		SpaceID:   "space-a",
		Objective: "objective-no-request",
		Scope:     "space:space-a",
	})
	if err != nil || createdNoRequestDup || noRequestDup.ID != noRequest.ID {
		t.Fatalf("deterministic goal dedupe failed: id=%s created=%t err=%v", noRequestDup.ID, createdNoRequestDup, err)
	}
	cand := EvolutionCandidate{ID: "cand-dedupe", GoalID: goal.ID, State: EvolutionSnapshot, Revision: 1}
	if err := store1.Add(cand); err != nil {
		t.Fatalf("add candidate: %v", err)
	}
	if err := store1.Add(cand); !errors.Is(err, ErrEvolutionVersion) {
		t.Fatalf("duplicate candidate should be rejected as version conflict: %v", err)
	}
	paused, err := store1.UpdateGoalStatusCAS(ctx, goal.ID, goal.Revision, EvolutionGoalPaused)
	if err != nil {
		t.Fatalf("pause goal: %v", err)
	}
	if paused.Status != EvolutionGoalPaused || paused.Revision != goal.Revision+1 {
		t.Fatalf("pause goal result wrong: %+v", paused)
	}

	db2, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	store2, err := NewPersistentEvolutionStore(db2)
	if err != nil {
		t.Fatalf("new store2: %v", err)
	}
	restored, err := store2.GetGoal(ctx, goal.ID)
	if err != nil || restored.Status != EvolutionGoalPaused || restored.Revision != paused.Revision {
		t.Fatalf("paused goal state not restored: %+v err=%v", restored, err)
	}
	if err := store2.Add(cand); !errors.Is(err, ErrEvolutionVersion) {
		t.Fatalf("duplicate candidate after restart should be rejected: %v", err)
	}
	restoredDup, createdRestoredDup, err := store2.UpsertGoalFromOrigin(ctx, EvolutionGoal{
		SpaceID:         "space-a",
		SourceRequestID: "req-dedupe",
		Objective:       "objective-changed",
		Scope:           "space:space-a",
	})
	if err != nil || createdRestoredDup || restoredDup.ID != goal.ID {
		t.Fatalf("request dedupe after restart failed: id=%s created=%t err=%v", restoredDup.ID, createdRestoredDup, err)
	}
	restoredCand, err := store2.Get("cand-dedupe")
	if err != nil || restoredCand.State != EvolutionSnapshot || restoredCand.Revision != 1 {
		t.Fatalf("candidate state not restored: %+v err=%v", restoredCand, err)
	}
}
