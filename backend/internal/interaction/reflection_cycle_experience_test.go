package interaction

import (
	"strings"
	"testing"
)

func TestBuildCycleExperienceMemoryUnifiesResultScopeGoalAndEvidence(t *testing.T) {
	cost := int64(80)
	evidence := CycleExperienceEvidence{
		Outcome:          CycleExperienceOutcomeFailed,
		Scope:            ReflectionScopeKey{SpaceID: "space-a", CharacterID: "char-a", ConversationID: "conv-a"},
		GoalID:           "goal-a",
		TargetKind:       EvolutionTargetKindStrategy,
		TargetID:         "core.strategy",
		CandidateID:      "cand-a",
		ProposalID:       "prop-a",
		CycleID:          "cycle-a",
		TrialID:          "cycle-a",
		EvaluationDigest: "eval-a",
		Error:            "evaluation hard gate failed: safety violation",
		CostMicroUSD:     &cost,
		EvidenceRefs:     []string{"search:root-a"},
	}
	request, ok := BuildCycleExperienceMemory(evidence)
	if !ok {
		t.Fatal("expected experience memory to build")
	}
	if request.CharacterID != "char-a" || request.ConversationID != "conv-a" {
		t.Fatalf("owner scope missing: %+v", request)
	}
	if request.Status != "hypothesis" || request.Verified {
		t.Fatalf("unverified experience must stay hypothesis: %+v", request)
	}
	if !strings.Contains(request.Topic, string(CycleExperienceOutcomeFailed)) {
		t.Fatalf("topic does not classify outcome: %q", request.Topic)
	}
	for _, want := range []string{"outcome=" + string(CycleExperienceOutcomeFailed), "scope=space-a|char-a|conv-a", "goal=goal-a", "candidate=cand-a", "evaluation=eval-a", "counterexample=evaluation hard gate failed: safety violation", "costMicroUsd=80", "trial:cycle-a", "search:root-a"} {
		if !strings.Contains(request.Abstract, want) {
			t.Fatalf("abstract missing %q: %q", want, request.Abstract)
		}
	}
	if len(request.SourceIDs) == 0 || request.SourceIDs[0] == "" {
		t.Fatalf("evidence refs missing: %+v", request.SourceIDs)
	}
}

func TestBuildCycleExperienceMemoryDefaultsOutcomeAndOwner(t *testing.T) {
	request, ok := BuildCycleExperienceMemory(CycleExperienceEvidence{
		Scope:      ReflectionScopeKey{SpaceID: "space-a"},
		TargetKind: EvolutionTargetKindStrategy,
		TargetID:   "core.strategy",
		CycleID:    "cycle-b",
		HiddenMRR:  0.75,
	})
	if !ok {
		t.Fatal("expected experience memory to build")
	}
	if !strings.Contains(request.Topic, string(CycleExperienceOutcomeSucceeded)) {
		t.Fatalf("missing outcome default: %q", request.Topic)
	}
	if request.CharacterID != DefaultCycleExperienceOwner {
		t.Fatalf("missing documented owner fallback: %q", request.CharacterID)
	}
	if request.Confidence != 0.75 {
		t.Fatalf("hidden mrr not carried: %v", request.Confidence)
	}
	if request.Importance != cycleExperienceImportance(CycleExperienceOutcomeSucceeded) {
		t.Fatalf("unexpected importance: %d", request.Importance)
	}
}

func TestBuildCycleExperienceMemoryIdempotentIdentity(t *testing.T) {
	first, ok := BuildCycleExperienceMemory(CycleExperienceEvidence{
		Outcome: CycleExperienceOutcomeSucceeded,
		Scope:   ReflectionScopeKey{SpaceID: "space-a", CharacterID: "char-a"},
		TrialID: "cycle-c",
		CycleID: "cycle-c",
		GoalID:  "goal-c",
	})
	if !ok {
		t.Fatal("first build failed")
	}
	second, ok := BuildCycleExperienceMemory(CycleExperienceEvidence{
		Outcome: CycleExperienceOutcomeSucceeded,
		Scope:   ReflectionScopeKey{SpaceID: "space-a", CharacterID: "char-a"},
		TrialID: "cycle-c",
		CycleID: "cycle-c",
		GoalID:  "goal-c",
	})
	if !ok {
		t.Fatal("second build failed")
	}
	if first.CandidateID != second.CandidateID || first.RequestID != second.RequestID || first.Topic != second.Topic {
		t.Fatalf("duplicate write identity differs: %+v vs %+v", first, second)
	}
	failed, ok := BuildCycleExperienceMemory(CycleExperienceEvidence{
		Outcome: CycleExperienceOutcomeFailed,
		Scope:   ReflectionScopeKey{SpaceID: "space-a", CharacterID: "char-a"},
		TrialID: "cycle-c",
		CycleID: "cycle-c",
		GoalID:  "goal-c",
	})
	if !ok {
		t.Fatal("failed build failed")
	}
	if failed.CandidateID == first.CandidateID || failed.Topic == first.Topic {
		t.Fatalf("success and failure must not share identity: %+v vs %+v", first, failed)
	}
}

func TestBuildCycleExperienceMemoryRequiresTrialIdentity(t *testing.T) {
	if _, ok := BuildCycleExperienceMemory(CycleExperienceEvidence{Scope: ReflectionScopeKey{SpaceID: "space-a"}}); ok {
		t.Fatal("experience without trial identity must not build")
	}
	if _, ok := BuildCycleExperienceMemory(CycleExperienceEvidence{CycleID: "cycle-d", Outcome: CycleExperienceOutcome("unknown")}); ok {
		t.Fatal("unknown outcome must not build")
	}
}

func TestBuildCycleExperienceMemoryBoundsCounterexample(t *testing.T) {
	request, ok := BuildCycleExperienceMemory(CycleExperienceEvidence{
		Scope:   ReflectionScopeKey{SpaceID: "space-a", CharacterID: "char-a"},
		TrialID: "cycle-e",
		CycleID: "cycle-e",
		Error:   strings.Repeat("失败", 5000),
	})
	if !ok {
		t.Fatal("build failed")
	}
	start := strings.Index(request.Abstract, "counterexample=") + len("counterexample=")
	counterexample := request.Abstract[start:]
	if end := strings.Index(counterexample, ";"); end >= 0 {
		counterexample = counterexample[:end]
	}
	if got := len([]rune(counterexample)); got != MaxCycleExperienceTextRunes {
		t.Fatalf("counterexample must be bounded to %d runes, got %d", MaxCycleExperienceTextRunes, got)
	}
}
