//go:build rsi_evolution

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
