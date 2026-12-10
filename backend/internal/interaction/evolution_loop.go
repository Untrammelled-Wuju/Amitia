package interaction

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/mindruntime"
)

var (
	ErrEvolutionLoopInput = errors.New("进化闭环输入不完整")
	ErrEvolutionLoopScope = errors.New("进化闭环作用域不一致")
)

type EvolutionCorrection struct {
	MemoryID    string
	Key         string
	Content     string
	Correction  string
	Scope       ReflectionScopeKey
	CorrectedAt time.Time
}

type EvolutionLoopConfig struct {
	Scope          ReflectionScopeKey
	RunConfig      mindruntime.ReflectionRunConfig
	ProposalConfig mindruntime.ImprovementProposalConfig
	EvidenceLimit  int
	EvidenceWindow time.Duration
	Now            time.Time
}

type EvolutionLoopResult struct {
	CharacterID string
	Memories    []mindruntime.VerifiedMemory
	Evidence    mindruntime.ReflectionEvidence
	Candidate   mindruntime.ReflectionCandidate
	Proposals   []mindruntime.ImprovementProposal
	Pending     int
	Executable  int
	Applied     bool
}

func evolutionCorrectionID(correction EvolutionCorrection) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		correction.Scope.SpaceID,
		correction.Scope.CharacterID,
		correction.Scope.ConversationID,
		correction.MemoryID,
		correction.Key,
		correction.Content,
		correction.Correction,
	}, "\x00")))
	return "memory:" + hex.EncodeToString(sum[:])[:16]
}

func EvolutionCorrectionMemory(correction EvolutionCorrection) (mindruntime.VerifiedMemory, error) {
	if strings.TrimSpace(correction.MemoryID) == "" || strings.TrimSpace(correction.Key) == "" || strings.TrimSpace(correction.Content) == "" {
		return mindruntime.VerifiedMemory{}, fmt.Errorf("%w: memoryId/key/content", ErrEvolutionLoopInput)
	}
	memory := mindruntime.VerifiedMemory{
		ID:         evolutionCorrectionID(correction),
		Topic:      strings.TrimSpace(correction.Key),
		Content:    strings.TrimSpace(correction.Content),
		Tags:       []string{"source:user_correction", "key:" + strings.TrimSpace(correction.Key)},
		Importance: 0.9,
		CreatedAt:  correction.CorrectedAt,
	}
	if strings.TrimSpace(correction.Correction) != "" {
		memory.Tags = append(memory.Tags, "correction")
	}
	return memory, nil
}

func RunEvolutionLoop(ctx context.Context, corrections []EvolutionCorrection, source TaskExperienceSource, cfg EvolutionLoopConfig) (EvolutionLoopResult, error) {
	if ctx == nil {
		return EvolutionLoopResult{}, fmt.Errorf("%w: ctx", ErrEvolutionLoopInput)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionLoopResult{}, fmt.Errorf("%w: %w", ErrEvolutionLoopInput, err)
	}
	scope := cfg.Scope.Normalize()
	if strings.TrimSpace(scope.CharacterID) == "" {
		return EvolutionLoopResult{}, fmt.Errorf("%w: characterId", ErrEvolutionLoopInput)
	}
	if source == nil {
		return EvolutionLoopResult{}, fmt.Errorf("%w: 任务经验来源未配置", ErrEvolutionLoopInput)
	}
	if cfg.EvidenceLimit <= 0 {
		return EvolutionLoopResult{}, fmt.Errorf("%w: evidenceLimit", ErrEvolutionLoopInput)
	}
	now := cfg.Now
	if now.IsZero() {
		now = time.Now()
	}

	memories := make([]mindruntime.VerifiedMemory, 0, len(corrections))
	seen := map[string]bool{}
	for _, correction := range corrections {
		correctionScope := correction.Scope.Normalize()
		if correctionScope.CharacterID != "" && correctionScope != scope {
			return EvolutionLoopResult{}, fmt.Errorf("%w: memoryId=%s", ErrEvolutionLoopScope, correction.MemoryID)
		}
		correction.Scope = scope
		memory, err := EvolutionCorrectionMemory(correction)
		if err != nil {
			return EvolutionLoopResult{}, err
		}
		if seen[memory.ID] {
			continue
		}
		seen[memory.ID] = true
		memories = append(memories, memory)
	}

	window := cfg.EvidenceWindow
	if window <= 0 {
		window = 24 * time.Hour
	}
	external, err := NewTaskExperienceEvidenceReader(source).LoadVerifiedEvidence(ctx, scope, now.Add(-window), cfg.EvidenceLimit)
	if err != nil {
		return EvolutionLoopResult{}, fmt.Errorf("%w: %w", ErrEvolutionLoopInput, err)
	}

	evidence := mindruntime.ReflectionEvidence{
		Memories:  append(append([]mindruntime.VerifiedMemory(nil), memories...), external.Memories...),
		Relations: external.Relations,
	}
	runConfig := cfg.RunConfig
	runConfig.EnableImprovementProposals = true
	candidate := mindruntime.RunReflection(scope.CharacterID, evidence, runConfig, now)
	proposals := mindruntime.DeriveImprovementProposals(candidate, evidence, cfg.ProposalConfig)

	result := EvolutionLoopResult{
		CharacterID: scope.CharacterID,
		Memories:    memories,
		Evidence:    evidence,
		Candidate:   candidate,
		Proposals:   proposals,
		Applied:     false,
	}
	for _, proposal := range proposals {
		switch proposal.Status {
		case mindruntime.ProposalStatusExecutable:
			if len(proposal.EvidenceRefs) < 2 {
				return EvolutionLoopResult{}, fmt.Errorf("%w: proposal=%s evidenceRefs=%d", ErrEvolutionLoopInput, proposal.ID, len(proposal.EvidenceRefs))
			}
			result.Executable++
		case mindruntime.ProposalStatusNeedsEvidence:
			result.Pending++
		default:
			return EvolutionLoopResult{}, fmt.Errorf("%w: proposal=%s status=%s", ErrEvolutionLoopInput, proposal.ID, proposal.Status)
		}
	}
	return result, nil
}

// NextRoundScope 描述下一轮候选必须命中的目标与空间范围。
type NextRoundScope struct {
	GoalID     string
	SpaceID    string
	TargetKind string
	TargetID   string
}

// NextRoundBudget 是 Meta 决策为下一轮分配的预算约束。
type NextRoundBudget struct {
	TotalMicro        int64
	PerCandidateMicro int64
	MaxExpansions     int
}

// NextRoundCandidateChoice 是候选池中一个候选的可用性判定结果。
type NextRoundCandidateChoice struct {
	CandidateID string
	Reuse       bool
	Eligible    bool
	Reason      string
}

// NextRoundSelection 是按 Meta 有序候选消费出的实际执行选择：Queue 保留策略
// 顺序与每个候选的判定理由，SelectedID 是构建前最终选定要复用或扩展的候选。
type NextRoundSelection struct {
	Queue                 []NextRoundCandidateChoice
	SelectedID            string
	SelectedReuse         bool
	SelectedReason        string
	TotalCostMicro        int64
	PerCandidateCostMicro int64
	MaxExpansions         int
}

// QueueIDs 返回按策略顺序排列的候选标识，供日志与轨迹核对。
func (s NextRoundSelection) QueueIDs() []string {
	ids := make([]string, 0, len(s.Queue))
	for _, choice := range s.Queue {
		ids = append(ids, choice.CandidateID)
	}
	return ids
}

// SelectNextRoundCandidates 在构建前按可用、同 scope、依赖、预算消费 Meta
// 规划器给出的有序候选：可复用的既有候选标记 Reuse，不在池中的候选作为新建
// 扩展位；scope、依赖或预算不满足的候选被跳过，选择第一个符合条件的候选。
// 该函数只做确定性判定，不采信任何调用方 payload 中的策略结论。
func SelectNextRoundCandidates(candidateIDs []string, budget NextRoundBudget, pool []EvolutionCandidate, goals map[string]EvolutionGoal, scope NextRoundScope) NextRoundSelection {
	selection := NextRoundSelection{
		TotalCostMicro:        budget.TotalMicro,
		PerCandidateCostMicro: budget.PerCandidateMicro,
		MaxExpansions:         budget.MaxExpansions,
	}
	index := make(map[string]EvolutionCandidate, len(pool))
	for _, candidate := range pool {
		id := strings.TrimSpace(candidate.ID)
		if id == "" {
			continue
		}
		index[id] = candidate
	}
	budgetSlots := -1
	if budget.PerCandidateMicro > 0 && budget.TotalMicro >= 0 {
		budgetSlots = int(budget.TotalMicro / budget.PerCandidateMicro)
	}
	newExpansions := 0
	seen := make(map[string]bool, len(candidateIDs))
	for position, rawID := range candidateIDs {
		id := strings.TrimSpace(rawID)
		choice := NextRoundCandidateChoice{CandidateID: id}
		if id == "" || id != rawID {
			choice.Reason = "invalid_candidate_id"
			selection.Queue = append(selection.Queue, choice)
			continue
		}
		if seen[id] {
			choice.Reason = "duplicate_candidate_id"
			selection.Queue = append(selection.Queue, choice)
			continue
		}
		seen[id] = true
		if budgetSlots >= 0 && position >= budgetSlots {
			choice.Reason = "budget_exceeded"
			selection.Queue = append(selection.Queue, choice)
			continue
		}
		candidate, exists := index[id]
		if !exists {
			if budget.MaxExpansions > 0 && newExpansions >= budget.MaxExpansions {
				choice.Reason = "expansion_budget_exceeded"
				selection.Queue = append(selection.Queue, choice)
				continue
			}
			newExpansions++
			choice.Eligible = true
			choice.Reason = "missing_candidate"
			selection.Queue = append(selection.Queue, choice)
			if selection.SelectedID == "" {
				selection.SelectedID = id
				selection.SelectedReason = choice.Reason
			}
			continue
		}
		if kind := strings.TrimSpace(scope.TargetKind); kind != "" && !strings.EqualFold(strings.TrimSpace(candidate.TargetKind), kind) {
			choice.Reason = "target_kind_mismatch"
			selection.Queue = append(selection.Queue, choice)
			continue
		}
		if targetID := strings.TrimSpace(scope.TargetID); targetID != "" && !strings.EqualFold(strings.TrimSpace(candidate.TargetID), targetID) {
			choice.Reason = "target_mismatch"
			selection.Queue = append(selection.Queue, choice)
			continue
		}
		if goalID := strings.TrimSpace(candidate.GoalID); goalID != "" {
			goal, ok := goals[goalID]
			if !ok {
				choice.Reason = "goal_scope_unknown"
				selection.Queue = append(selection.Queue, choice)
				continue
			}
			if spaceID := strings.TrimSpace(scope.SpaceID); spaceID != "" && strings.TrimSpace(goal.SpaceID) != spaceID {
				choice.Reason = "space_mismatch"
				selection.Queue = append(selection.Queue, choice)
				continue
			}
			if expectedGoal := strings.TrimSpace(scope.GoalID); expectedGoal != "" && strings.TrimSpace(goal.ID) != expectedGoal {
				choice.Reason = "goal_mismatch"
				selection.Queue = append(selection.Queue, choice)
				continue
			}
		} else if strings.TrimSpace(scope.GoalID) != "" {
			choice.Reason = "goal_missing"
			selection.Queue = append(selection.Queue, choice)
			continue
		}
		if dependencyBlock := nextRoundDependencyBlock(candidate, index); dependencyBlock != "" {
			choice.Reason = dependencyBlock
			selection.Queue = append(selection.Queue, choice)
			continue
		}
		switch candidate.State {
		case EvolutionSnapshot, EvolutionTrialing:
			choice.Eligible = true
			choice.Reuse = true
			choice.Reason = "reusable"
		case EvolutionProposed:
			choice.Reason = "pending_snapshot"
		case EvolutionEvaluated, EvolutionPromoted:
			choice.Reason = "already_evaluated"
		case EvolutionRejected, EvolutionAbandoned, EvolutionInvalidated:
			choice.Reason = "unavailable_terminal"
		default:
			choice.Reason = "unknown_state"
		}
		selection.Queue = append(selection.Queue, choice)
		if choice.Eligible && selection.SelectedID == "" {
			selection.SelectedID = id
			selection.SelectedReuse = true
			selection.SelectedReason = choice.Reason
		}
	}
	return selection
}

func nextRoundDependencyBlock(candidate EvolutionCandidate, index map[string]EvolutionCandidate) string {
	for _, raw := range candidate.DependsOn {
		dependencyID := strings.TrimSpace(raw)
		if dependencyID == "" {
			return "invalid_dependency"
		}
		dependency, ok := index[dependencyID]
		if !ok {
			return "dependency_unmet:" + dependencyID
		}
		if dependency.State != EvolutionPromoted && dependency.State != EvolutionEvaluated {
			return "dependency_unmet:" + dependencyID
		}
	}
	return ""
}
