//go:build rsi_evolve

package interaction

import (
	"errors"
	"sort"
	"testing"
	"time"
)

func evolutionTestNow() time.Time {
	return time.Date(2026, 11, 30, 20, 0, 0, 0, time.UTC)
}

func TestEvolutionDomainOpportunityDeterministic(t *testing.T) {
	now := evolutionTestNow()
	first, err := NewEvolutionOpportunity("reflection", "rev-1", 0.8, 0.2, 0.4, []string{"memory:m2", "memory:m1"}, now)
	if err != nil {
		t.Fatalf("opportunity: %v", err)
	}
	second, err := NewEvolutionOpportunity("reflection", "rev-1", 0.8, 0.2, 0.4, []string{"memory:m1", "memory:m2"}, now)
	if err != nil {
		t.Fatalf("opportunity: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("opportunity id not deterministic: %s != %s", first.ID, second.ID)
	}
	if first.ID[:len(EvolutionPrefixOpportunity)] != EvolutionPrefixOpportunity {
		t.Fatalf("prefix=%s", first.ID)
	}
	if !sort.StringsAreSorted(first.SignalRefs) {
		t.Fatalf("refs not sorted: %v", first.SignalRefs)
	}
}

func TestEvolutionDomainOpportunityRejectsInvalid(t *testing.T) {
	now := evolutionTestNow()
	if _, err := NewEvolutionOpportunity("", "rev-1", 0.5, 0.5, 0.5, nil, now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("empty source: %v", err)
	}
	if _, err := NewEvolutionOpportunity("reflection", "rev-1", 1.2, 0.5, 0.5, nil, now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("benefit out of range: %v", err)
	}
	if _, err := NewEvolutionOpportunity("reflection", "rev-1", 0.5, -0.1, 0.5, nil, now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("risk out of range: %v", err)
	}
}

func TestEvolutionDomainGoalShape(t *testing.T) {
	now := evolutionTestNow()
	goal, err := NewEvolutionGoal("evo-opp-1", "少用长句", "space-1", now)
	if err != nil {
		t.Fatalf("goal: %v", err)
	}
	if goal.Status != EvolutionProposed || goal.Revision != 1 {
		t.Fatalf("goal state=%s revision=%d", goal.Status, goal.Revision)
	}
	again, err := NewEvolutionGoal("evo-opp-1", "少用长句", "space-1", now)
	if err != nil {
		t.Fatalf("goal: %v", err)
	}
	if goal.ID != again.ID {
		t.Fatalf("goal id not deterministic")
	}
	if _, err := NewEvolutionGoal("", "x", "space-1", now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("empty opportunity: %v", err)
	}
}

func TestEvolutionDomainProposalIgnoresEvidenceOrder(t *testing.T) {
	now := evolutionTestNow()
	first, err := NewEvolutionProposal("evo-goal-1", "strategy", "reply_style", []string{"b", "a"}, now)
	if err != nil {
		t.Fatalf("proposal: %v", err)
	}
	second, err := NewEvolutionProposal("evo-goal-1", "strategy", "reply_style", []string{"a", "b"}, now)
	if err != nil {
		t.Fatalf("proposal: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("proposal id depends on evidence order")
	}
	if len(first.EvidenceRefs) != 2 || first.EvidenceRefs[0] != "a" {
		t.Fatalf("refs=%v", first.EvidenceRefs)
	}
}

func TestEvolutionDomainCandidateStartsAtSnapshot(t *testing.T) {
	now := evolutionTestNow()
	candidate, err := NewEvolutionCandidate("evo-prop-1", "cand:abcd", "rev-7", now)
	if err != nil {
		t.Fatalf("candidate: %v", err)
	}
	if candidate.State != EvolutionSnapshot || candidate.Revision != 1 {
		t.Fatalf("state=%s revision=%d", candidate.State, candidate.Revision)
	}
	if candidate.SnapshotHash != "cand:abcd" || candidate.TargetRevision != "rev-7" {
		t.Fatalf("candidate=%+v", candidate)
	}
	if _, err := NewEvolutionCandidate("evo-prop-1", "", "rev-7", now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("empty hash: %v", err)
	}
}

func TestEvolutionDomainTrialAttempts(t *testing.T) {
	now := evolutionTestNow()
	first, err := NewEvolutionTrial("evo-cand-1", 1, time.Minute, now)
	if err != nil {
		t.Fatalf("trial: %v", err)
	}
	second, err := NewEvolutionTrial("evo-cand-1", 2, time.Minute, now)
	if err != nil {
		t.Fatalf("trial: %v", err)
	}
	if first.ID == second.ID {
		t.Fatal("attempt must change trial id")
	}
	if first.Outcome != EvolutionTrialPending {
		t.Fatalf("outcome=%s", first.Outcome)
	}
	if _, err := NewEvolutionTrial("evo-cand-1", 0, time.Minute, now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("zero attempt: %v", err)
	}
	if _, err := NewEvolutionTrial("evo-cand-1", 1, 0, now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("zero budget: %v", err)
	}
}

func TestEvolutionDomainPromotionShape(t *testing.T) {
	now := evolutionTestNow()
	promotion, err := NewEvolutionPromotion("evo-cand-1", "user", []string{"evo-trial-b", "evo-trial-a"}, now)
	if err != nil {
		t.Fatalf("promotion: %v", err)
	}
	if promotion.State != EvolutionEvaluated || promotion.Revision != 1 {
		t.Fatalf("state=%s revision=%d", promotion.State, promotion.Revision)
	}
	if !sort.StringsAreSorted(promotion.TrialIDs) {
		t.Fatalf("trials not sorted: %v", promotion.TrialIDs)
	}
	if _, err := NewEvolutionPromotion("evo-cand-1", "", []string{"t"}, now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("empty authority: %v", err)
	}
	if _, err := NewEvolutionPromotion("evo-cand-1", "user", nil, now); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("empty trials: %v", err)
	}
}

func TestEvolutionDomainStatePredicates(t *testing.T) {
	for _, state := range []EvolutionState{EvolutionPromoted, EvolutionRejected, EvolutionAbandoned, EvolutionInvalidated} {
		if !EvolutionStateTerminal(state) {
			t.Fatalf("%s must be terminal", state)
		}
		if !EvolutionStateKnown(state) {
			t.Fatalf("%s must be known", state)
		}
	}
	for _, state := range []EvolutionState{EvolutionProposed, EvolutionSnapshot, EvolutionTrialing, EvolutionEvaluated} {
		if EvolutionStateTerminal(state) {
			t.Fatalf("%s must not be terminal", state)
		}
	}
	if EvolutionStateKnown(EvolutionState("bogus")) {
		t.Fatal("bogus state must be unknown")
	}
}

func TestEvolutionDomainSortedRefs(t *testing.T) {
	refs := SortedEvolutionRefs([]string{" b", "a", "b", "", "  ", "c"})
	if len(refs) != 3 {
		t.Fatalf("refs=%v", refs)
	}
	if refs[0] != "a" || refs[2] != "c" {
		t.Fatalf("refs=%v", refs)
	}
}
