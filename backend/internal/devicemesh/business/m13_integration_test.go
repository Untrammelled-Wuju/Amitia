package business

import (
	"encoding/json"
	"testing"
)

func TestM13IntegrationStrategyTypeCanonical(t *testing.T) {
	if got := CanonicalMemoryType("strategy"); got != MemoryTypeStrategy {
		t.Fatalf("canonical strategy=%s", got)
	}
	if got := CanonicalMemoryType(" STRATEGY "); got != MemoryTypeStrategy {
		t.Fatalf("canonical spaced strategy=%s", got)
	}
	if _, ok := ValidateMemoryType("strategy"); !ok {
		t.Fatal("strategy must be a valid memory type")
	}
	if EvolutionStrategyMemoryType != string(MemoryTypeStrategy) {
		t.Fatalf("evolution strategy type=%q memory type=%q", EvolutionStrategyMemoryType, MemoryTypeStrategy)
	}
	if got := CanonicalMemoryType("preference"); got != MemoryTypePreference {
		t.Fatalf("preference canonicalized to %s", got)
	}
}

func TestM13IntegrationVerifyStatesUnified(t *testing.T) {
	if len(MemoryVerifyStates) != 6 {
		t.Fatalf("verify states=%d", len(MemoryVerifyStates))
	}
	for _, state := range MemoryVerifyStates {
		if !memoryVerificationStates[MemoryVerificationState(state)] {
			t.Fatalf("meta state set missing %s", state)
		}
		body, err := json.Marshal(MemoryEvolutionMeta{VerificationState: string(state)})
		if err != nil {
			t.Fatalf("marshal %s: %v", state, err)
		}
		var decoded MemoryEvolutionMeta
		if err := json.Unmarshal(body, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", state, err)
		}
		if err := decoded.Validate(); err != nil {
			t.Fatalf("state %s rejected: %v", state, err)
		}
	}
	if err := (MemoryEvolutionMeta{VerificationState: "failed"}).Validate(); err == nil {
		t.Fatal("unknown verify state must be rejected")
	}
}

func TestM13IntegrationPreferenceStaysPreference(t *testing.T) {
	preference := CanonicalMemoryType("preference")
	if preference == MemoryTypeStrategy {
		t.Fatal("preference must not collapse into strategy")
	}
	if MemoryVerificationApplicable(string(preference), "") {
		t.Fatal("preference memory must not be treated as strategy verification target")
	}
}
