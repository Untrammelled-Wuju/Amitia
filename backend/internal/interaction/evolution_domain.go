package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrEvolutionDomain     = errors.New("进化领域字段非法")
	ErrEvolutionState      = errors.New("进化状态转移非法")
	ErrEvolutionTarget     = errors.New("对象不是可进化对象")
	ErrEvolutionBudget     = errors.New("进化预算不可用")
	ErrEvolutionAuthz      = errors.New("进化授权已冻结或失效")
	ErrEvolutionLineage    = errors.New("进化候选谱系非法")
	ErrEvolutionVersion    = errors.New("进化版本冲突")
	ErrEvolutionStopSignal = errors.New("进化停止信号非法")
)

const (
	EvolutionPrefixOpportunity = "evo-opp-"
	EvolutionPrefixGoal        = "evo-goal-"
	EvolutionPrefixProposal    = "evo-prop-"
	EvolutionPrefixCandidate   = "evo-cand-"
	EvolutionPrefixTrial       = "evo-trial-"
	EvolutionPrefixPromotion   = "evo-promo-"
	EvolutionIDLength          = 16

	// DefaultLongTermCooldown 是长期目标完成一轮后进入下一轮前的默认冷却期。
	// 取值属于产品口径，可由后续配置覆盖；新证据出现时冷却会被清除。
	DefaultLongTermCooldown = 24 * time.Hour
)

type EvolutionState string

const EvolutionGoalPaused EvolutionState = "paused"

const EvolutionPendingTarget EvolutionState = "pending_target"

const (
	EvolutionProposed    EvolutionState = "proposed"
	EvolutionSnapshot    EvolutionState = "snapshot"
	EvolutionTrialing    EvolutionState = "trial"
	EvolutionEvaluated   EvolutionState = "evaluated"
	EvolutionPromoted    EvolutionState = "promoted"
	EvolutionRejected    EvolutionState = "rejected"
	EvolutionAbandoned   EvolutionState = "abandoned"
	EvolutionInvalidated EvolutionState = "invalidated"
)

type EvolutionOpportunity struct {
	ID             string
	Source         string
	SourceRevision string
	Benefit        float64
	Risk           float64
	Cost           float64
	SignalRefs     []string
	CreatedAt      time.Time
}

type EvolutionGoal struct {
	ID              string         `json:"id"`
	OpportunityID   string         `json:"opportunityId"`
	OriginType      string         `json:"originType,omitempty"`
	SpaceID         string         `json:"spaceId,omitempty"`
	CharacterID     string         `json:"characterId,omitempty"`
	ConversationID  string         `json:"conversationId,omitempty"`
	SourceRequestID string         `json:"sourceRequestId,omitempty"`
	SourceTurnID    string         `json:"sourceTurnId,omitempty"`
	UserMessageID   string         `json:"userMessageId,omitempty"`
	TargetKind      string         `json:"targetKind,omitempty"`
	TargetID        string         `json:"targetId,omitempty"`
	Objective       string         `json:"objective"`
	Scope           string         `json:"scope"`
	EvidenceRefs    []string       `json:"evidenceRefs,omitempty"`
	BudgetRef       string         `json:"budgetRef,omitempty"`
	LongTerm        bool           `json:"longTerm"`
	CurrentRound    int            `json:"currentRound"`
	CooldownUntil   *time.Time     `json:"cooldownUntil,omitempty"`
	Status          EvolutionState `json:"status"`
	Revision        int64          `json:"revision"`
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt,omitempty"`
}

type EvolutionProposal struct {
	ID           string
	GoalID       string
	Kind         string
	Target       string
	EvidenceRefs []string
	Status       EvolutionState
	Revision     int64
	CreatedAt    time.Time
}

type EvolutionCandidate struct {
	ID              string
	ProposalID      string
	GoalID          string
	TargetKind      string
	TargetID        string
	SnapshotHash    string
	ArtifactRef     string
	ArtifactDigest  string
	ContractVersion string
	EntryPoint      string
	ParentIDs       []string
	DependsOn       []string
	Conflicts       []string
	TargetRevision  string
	State           EvolutionState
	Revision        int64
	CreatedAt       time.Time
}

type EvolutionTrialOutcome string

const (
	EvolutionTrialPending   EvolutionTrialOutcome = "pending"
	EvolutionTrialSucceeded EvolutionTrialOutcome = "succeeded"
	EvolutionTrialFailed    EvolutionTrialOutcome = "failed"
	EvolutionTrialAborted   EvolutionTrialOutcome = "aborted"
)

type EvolutionTrial struct {
	ID          string
	CandidateID string
	Attempt     int
	Budget      time.Duration
	Outcome     EvolutionTrialOutcome
	Evidence    []string
	StartedAt   time.Time
	FinishedAt  time.Time
}

type EvolutionPromotion struct {
	ID          string
	CandidateID string
	TrialIDs    []string
	Authority   string
	State       EvolutionState
	Revision    int64
	CreatedAt   time.Time
}

func evolutionDigest(prefix string, parts ...string) string {
	cleaned := make([]string, 0, len(parts)+1)
	cleaned = append(cleaned, strings.TrimSpace(prefix))
	for _, part := range parts {
		cleaned = append(cleaned, strings.TrimSpace(part))
	}
	sum := sha256.Sum256([]byte(strings.Join(cleaned, "\x00")))
	return prefix + hex.EncodeToString(sum[:])[:EvolutionIDLength]
}

func NewEvolutionOpportunity(source, sourceRevision string, benefit, risk, cost float64, signalRefs []string, now time.Time) (EvolutionOpportunity, error) {
	if strings.TrimSpace(source) == "" || strings.TrimSpace(sourceRevision) == "" {
		return EvolutionOpportunity{}, fmt.Errorf("%w: source/sourceRevision", ErrEvolutionDomain)
	}
	for label, value := range map[string]float64{"benefit": benefit, "risk": risk, "cost": cost} {
		if value < 0 || value > 1 {
			return EvolutionOpportunity{}, fmt.Errorf("%w: %s=%v 必须在 0..1", ErrEvolutionDomain, label, value)
		}
	}
	refs := append([]string(nil), signalRefs...)
	sort.Strings(refs)
	return EvolutionOpportunity{
		ID:             evolutionDigest(EvolutionPrefixOpportunity, source, sourceRevision),
		Source:         strings.TrimSpace(source),
		SourceRevision: strings.TrimSpace(sourceRevision),
		Benefit:        benefit,
		Risk:           risk,
		Cost:           cost,
		SignalRefs:     refs,
		CreatedAt:      now,
	}, nil
}

func NewEvolutionGoal(opportunityID, objective, scope string, now time.Time) (EvolutionGoal, error) {
	if strings.TrimSpace(opportunityID) == "" || strings.TrimSpace(objective) == "" || strings.TrimSpace(scope) == "" {
		return EvolutionGoal{}, fmt.Errorf("%w: opportunityId/objective/scope", ErrEvolutionDomain)
	}
	return EvolutionGoal{
		ID:            evolutionDigest(EvolutionPrefixGoal, opportunityID, scope, objective),
		OpportunityID: strings.TrimSpace(opportunityID),
		Objective:     strings.TrimSpace(objective),
		Scope:         strings.TrimSpace(scope),
		Status:        EvolutionProposed,
		Revision:      1,
		CreatedAt:     now,
	}, nil
}

func NewEvolutionProposal(goalID, kind, target string, evidenceRefs []string, now time.Time) (EvolutionProposal, error) {
	if strings.TrimSpace(goalID) == "" || strings.TrimSpace(kind) == "" || strings.TrimSpace(target) == "" {
		return EvolutionProposal{}, fmt.Errorf("%w: goalId/kind/target", ErrEvolutionDomain)
	}
	refs := append([]string(nil), evidenceRefs...)
	sort.Strings(refs)
	return EvolutionProposal{
		ID:           evolutionDigest(EvolutionPrefixProposal, goalID, kind, target, strings.Join(refs, ",")),
		GoalID:       strings.TrimSpace(goalID),
		Kind:         strings.TrimSpace(kind),
		Target:       strings.TrimSpace(target),
		EvidenceRefs: refs,
		Status:       EvolutionProposed,
		Revision:     1,
		CreatedAt:    now,
	}, nil
}

func NewEvolutionCandidate(proposalID, snapshotHash, targetRevision string, now time.Time) (EvolutionCandidate, error) {
	if strings.TrimSpace(proposalID) == "" || strings.TrimSpace(snapshotHash) == "" || strings.TrimSpace(targetRevision) == "" {
		return EvolutionCandidate{}, fmt.Errorf("%w: proposalId/snapshotHash/targetRevision", ErrEvolutionDomain)
	}
	return EvolutionCandidate{
		ID:             evolutionDigest(EvolutionPrefixCandidate, proposalID, snapshotHash),
		ProposalID:     strings.TrimSpace(proposalID),
		SnapshotHash:   strings.TrimSpace(snapshotHash),
		TargetRevision: strings.TrimSpace(targetRevision),
		State:          EvolutionSnapshot,
		Revision:       1,
		CreatedAt:      now,
	}, nil
}

func NewEvolutionTrial(candidateID string, attempt int, budget time.Duration, now time.Time) (EvolutionTrial, error) {
	if strings.TrimSpace(candidateID) == "" || attempt < 1 || budget <= 0 {
		return EvolutionTrial{}, fmt.Errorf("%w: candidateId/attempt/budget", ErrEvolutionDomain)
	}
	return EvolutionTrial{
		ID:          evolutionDigest(EvolutionPrefixTrial, candidateID, fmt.Sprintf("%d", attempt)),
		CandidateID: strings.TrimSpace(candidateID),
		Attempt:     attempt,
		Budget:      budget,
		Outcome:     EvolutionTrialPending,
		StartedAt:   now,
	}, nil
}

func NewEvolutionPromotion(candidateID, authority string, trialIDs []string, now time.Time) (EvolutionPromotion, error) {
	if strings.TrimSpace(candidateID) == "" || strings.TrimSpace(authority) == "" || len(trialIDs) == 0 {
		return EvolutionPromotion{}, fmt.Errorf("%w: candidateId/authority/trialIds", ErrEvolutionDomain)
	}
	trials := append([]string(nil), trialIDs...)
	sort.Strings(trials)
	return EvolutionPromotion{
		ID:          evolutionDigest(EvolutionPrefixPromotion, candidateID, authority, strings.Join(trials, ",")),
		CandidateID: strings.TrimSpace(candidateID),
		TrialIDs:    trials,
		Authority:   strings.TrimSpace(authority),
		State:       EvolutionEvaluated,
		Revision:    1,
		CreatedAt:   now,
	}, nil
}

func EvolutionStateTerminal(state EvolutionState) bool {
	return state == EvolutionPromoted || state == EvolutionRejected || state == EvolutionAbandoned || state == EvolutionInvalidated
}

func EvolutionStateKnown(state EvolutionState) bool {
	switch state {
	case EvolutionProposed, EvolutionSnapshot, EvolutionTrialing, EvolutionEvaluated, EvolutionPromoted, EvolutionRejected, EvolutionAbandoned, EvolutionInvalidated:
		return true
	}
	return false
}

func EvolutionGoalStatusKnown(state EvolutionState) bool {
	return EvolutionStateKnown(state) || state == EvolutionGoalPaused || state == EvolutionPendingTarget
}

func SortedEvolutionRefs(refs []string) []string {
	cleaned := make([]string, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		value := strings.TrimSpace(ref)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		cleaned = append(cleaned, value)
	}
	sort.Strings(cleaned)
	return cleaned
}
