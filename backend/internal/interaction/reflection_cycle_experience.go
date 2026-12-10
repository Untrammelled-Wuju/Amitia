package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

const (
	CycleExperienceOutcomeSucceeded CycleExperienceOutcome = "succeeded"
	CycleExperienceOutcomeFailed    CycleExperienceOutcome = "failed"
	DefaultCycleExperienceOwner                            = "default-companion"
	MaxCycleExperienceTextRunes                            = 4096
)

type CycleExperienceOutcome string

type CycleExperienceEvidence struct {
	Outcome          CycleExperienceOutcome
	Scope            ReflectionScopeKey
	GoalID           string
	TargetKind       string
	TargetID         string
	CandidateID      string
	ProposalID       string
	CycleID          string
	TrialID          string
	EvaluationDigest string
	HiddenMRR        float64
	Error            string
	CostMicroUSD     *int64
	EvidenceRefs     []string
	Verified         bool
}

func (e CycleExperienceEvidence) trialIdentity() string {
	return firstNonEmptyTrimmed(e.TrialID, e.CycleID)
}

func (e CycleExperienceEvidence) outcomeValue() CycleExperienceOutcome {
	outcome := CycleExperienceOutcome(strings.TrimSpace(string(e.Outcome)))
	if outcome != "" {
		return outcome
	}
	if strings.TrimSpace(e.Error) != "" {
		return CycleExperienceOutcomeFailed
	}
	return CycleExperienceOutcomeSucceeded
}

func cycleExperienceID(trialID string, outcome CycleExperienceOutcome) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		strings.TrimSpace(trialID),
		strings.TrimSpace(string(outcome)),
	}, "\x00")))
	return "cycle-exp-" + hex.EncodeToString(sum[:])[:16]
}

func BuildCycleExperienceMemory(evidence CycleExperienceEvidence) (ReflectionCandidateSubmitRequest, bool) {
	trialID := evidence.trialIdentity()
	if trialID == "" {
		return ReflectionCandidateSubmitRequest{}, false
	}
	outcome := evidence.outcomeValue()
	if outcome != CycleExperienceOutcomeSucceeded && outcome != CycleExperienceOutcomeFailed {
		return ReflectionCandidateSubmitRequest{}, false
	}
	scope := evidence.Scope.Normalize()
	characterID := scope.CharacterID
	if characterID == "" {
		characterID = DefaultCycleExperienceOwner
	}
	targetKind := strings.TrimSpace(evidence.TargetKind)
	topic := TaskExperienceTopicPrefix + "/" + string(outcome)
	if targetKind != "" {
		topic += "/" + targetKind
	}
	status := "hypothesis"
	if evidence.Verified {
		status = "verified"
	}
	return ReflectionCandidateSubmitRequest{
		CharacterID:    characterID,
		ConversationID: scope.ConversationID,
		Topic:          topic,
		Abstract:       cycleExperienceContent(evidence, outcome),
		Importance:     cycleExperienceImportance(outcome),
		Confidence:     cycleExperienceConfidence(evidence),
		SourceIDs:      cycleExperienceSourceIDs(evidence, trialID),
		CandidateID:    cycleExperienceID(trialID, outcome),
		RequestID:      trialID,
		Verified:       evidence.Verified,
		Status:         status,
	}, true
}

func cycleExperienceContent(evidence CycleExperienceEvidence, outcome CycleExperienceOutcome) string {
	scope := evidence.Scope.Normalize()
	parts := []string{
		"outcome=" + string(outcome),
		"target=" + strings.TrimSpace(evidence.TargetKind) + "/" + strings.TrimSpace(evidence.TargetID),
		"scope=" + scope.String(),
	}
	if goalID := strings.TrimSpace(evidence.GoalID); goalID != "" {
		parts = append(parts, "goal="+goalID)
	}
	if candidateID := strings.TrimSpace(evidence.CandidateID); candidateID != "" {
		parts = append(parts, "candidate="+candidateID)
	}
	if proposalID := strings.TrimSpace(evidence.ProposalID); proposalID != "" {
		parts = append(parts, "proposal="+proposalID)
	}
	if digest := strings.TrimSpace(evidence.EvaluationDigest); digest != "" {
		parts = append(parts, "evaluation="+digest)
	}
	if cost := evidence.CostMicroUSD; cost != nil {
		parts = append(parts, "costMicroUsd="+strconv.FormatInt(*cost, 10))
	}
	if message := normalizeCycleExperienceText(evidence.Error); message != "" {
		parts = append(parts, "counterexample="+truncateCycleExperienceRunes(message, MaxCycleExperienceTextRunes))
	}
	if refs := cycleExperienceSourceIDs(evidence, evidence.trialIdentity()); len(refs) > 0 {
		parts = append(parts, "evidence="+strings.Join(refs, ","))
	}
	return strings.Join(parts, ";")
}

func cycleExperienceImportance(outcome CycleExperienceOutcome) int {
	if outcome == CycleExperienceOutcomeFailed {
		return 7
	}
	return 6
}

func cycleExperienceConfidence(evidence CycleExperienceEvidence) float64 {
	confidence := evidence.HiddenMRR
	if confidence < 0 {
		return 0
	}
	if confidence > 1 {
		return 1
	}
	return confidence
}

func cycleExperienceSourceIDs(evidence CycleExperienceEvidence, trialID string) []string {
	refs := append([]string(nil), evidence.EvidenceRefs...)
	if trialID != "" {
		refs = append(refs, "trial:"+trialID)
	}
	if cycleID := strings.TrimSpace(evidence.CycleID); cycleID != "" {
		refs = append(refs, "cycle:"+cycleID)
	}
	if proposalID := strings.TrimSpace(evidence.ProposalID); proposalID != "" {
		refs = append(refs, "proposal:"+proposalID)
	}
	if digest := strings.TrimSpace(evidence.EvaluationDigest); digest != "" {
		refs = append(refs, "evaluation:"+digest)
	}
	return SortedEvolutionRefs(refs)
}

func normalizeCycleExperienceText(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	replaced := strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(trimmed)
	return strings.Join(strings.Fields(replaced), " ")
}

func truncateCycleExperienceRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func firstNonEmptyTrimmed(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
