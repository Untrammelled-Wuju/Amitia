//go:build rsi_evolution

package interaction

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/mindruntime"
)

type evolutionLoopSource struct {
	records []*InteractionRecord
	err     error
}

func (s evolutionLoopSource) ListInteractionRecords(context.Context, ReflectionScopeKey, time.Time, int) ([]*InteractionRecord, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.records, nil
}

func evolutionLoopScope() ReflectionScopeKey {
	return ReflectionScopeKey{SpaceID: "space-1", CharacterID: "char-1", ConversationID: "conv-1"}
}

func evolutionLoopConfig(now time.Time) EvolutionLoopConfig {
	return EvolutionLoopConfig{
		Scope:          evolutionLoopScope(),
		RunConfig:      mindruntime.DefaultReflectionRunConfig(),
		ProposalConfig: mindruntime.DefaultImprovementProposalConfig(),
		EvidenceLimit:  16,
		Now:            now,
	}
}

func evolutionLoopCorrection(text string) EvolutionCorrection {
	return EvolutionCorrection{
		MemoryID:    "mem-1",
		Key:         "preference.reply_style",
		Content:     text,
		Correction:  text,
		Scope:       evolutionLoopScope(),
		CorrectedAt: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
	}
}

func evolutionLoopRecord(id string, status InteractionStatus, at time.Time) *InteractionRecord {
	return &InteractionRecord{
		ID:          id,
		Scope:       InteractionScope{SpaceID: "space-1", CharacterID: "char-1", ConversationID: "conv-1"},
		Status:      status,
		CompletedAt: at,
		CreatedAt:   at,
		UpdatedAt:   at,
	}
}

func TestEvolutionLoopCorrectionBecomesEvidence(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	result, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{evolutionLoopCorrection("回答请先给结论")}, evolutionLoopSource{}, evolutionLoopConfig(now))
	if err != nil {
		t.Fatalf("loop: %v", err)
	}
	if len(result.Memories) != 1 {
		t.Fatalf("memories=%d", len(result.Memories))
	}
	memory := result.Memories[0]
	if !strings.HasPrefix(memory.ID, "memory:") {
		t.Fatalf("memory id=%s", memory.ID)
	}
	if !containsTag(memory.Tags, "source:user_correction") {
		t.Fatalf("tags=%v", memory.Tags)
	}
	if len(result.Evidence.Memories) != 1 || result.Evidence.Memories[0].Content != "回答请先给结论" {
		t.Fatalf("evidence memories=%+v", result.Evidence.Memories)
	}
	if result.Applied {
		t.Fatal("loop must never apply proposals")
	}
}

func TestEvolutionLoopFailedTaskProducesFailedExperience(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	source := evolutionLoopSource{records: []*InteractionRecord{
		evolutionLoopRecord("rec-failed", InteractionStatusFailed, now.Add(-2*time.Hour)),
		evolutionLoopRecord("rec-done", InteractionStatusCompleted, now.Add(-time.Hour)),
	}}
	result, err := RunEvolutionLoop(context.Background(), nil, source, evolutionLoopConfig(now))
	if err != nil {
		t.Fatalf("loop: %v", err)
	}
	if len(result.Evidence.Memories) != 2 {
		t.Fatalf("memories=%d", len(result.Evidence.Memories))
	}
	failed, succeeded := 0, 0
	for _, memory := range result.Evidence.Memories {
		if containsTag(memory.Tags, TaskExperienceTagFailed) {
			failed++
		}
		if containsTag(memory.Tags, TaskExperienceTagSucceeded) {
			succeeded++
		}
	}
	if failed != 1 || succeeded != 1 {
		t.Fatalf("failed=%d succeeded=%d", failed, succeeded)
	}
}

func TestEvolutionLoopDedupesIdenticalCorrections(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	correction := evolutionLoopCorrection("回答请先给结论")
	result, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{correction, correction}, evolutionLoopSource{}, evolutionLoopConfig(now))
	if err != nil {
		t.Fatalf("loop: %v", err)
	}
	if len(result.Memories) != 1 {
		t.Fatalf("memories=%d", len(result.Memories))
	}
}

func TestEvolutionLoopDeterministicAcrossRuns(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	first, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{evolutionLoopCorrection("回答请先给结论")}, evolutionLoopSource{}, evolutionLoopConfig(now))
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{evolutionLoopCorrection("回答请先给结论")}, evolutionLoopSource{}, evolutionLoopConfig(now))
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.Candidate.ID != second.Candidate.ID {
		t.Fatalf("candidate id %s != %s", first.Candidate.ID, second.Candidate.ID)
	}
	if len(first.Proposals) != len(second.Proposals) {
		t.Fatalf("proposals %d != %d", len(first.Proposals), len(second.Proposals))
	}
	for index := range first.Proposals {
		if first.Proposals[index].ID != second.Proposals[index].ID {
			t.Fatalf("proposal %d id changed", index)
		}
	}
}

func TestEvolutionLoopRejectsForeignScope(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	correction := evolutionLoopCorrection("回答请先给结论")
	correction.Scope = ReflectionScopeKey{SpaceID: "space-2", CharacterID: "char-1", ConversationID: "conv-1"}
	_, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{correction}, evolutionLoopSource{}, evolutionLoopConfig(now))
	if !errors.Is(err, ErrEvolutionLoopScope) {
		t.Fatalf("foreign scope: %v", err)
	}
}

func TestEvolutionLoopRejectsIncompleteInput(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	if _, err := RunEvolutionLoop(nil, nil, evolutionLoopSource{}, evolutionLoopConfig(now)); !errors.Is(err, ErrEvolutionLoopInput) {
		t.Fatalf("nil ctx: %v", err)
	}
	empty := evolutionLoopConfig(now)
	empty.Scope.CharacterID = ""
	if _, err := RunEvolutionLoop(context.Background(), nil, evolutionLoopSource{}, empty); !errors.Is(err, ErrEvolutionLoopInput) {
		t.Fatalf("empty character: %v", err)
	}
	if _, err := RunEvolutionLoop(context.Background(), nil, nil, evolutionLoopConfig(now)); !errors.Is(err, ErrEvolutionLoopInput) {
		t.Fatalf("nil source: %v", err)
	}
	limited := evolutionLoopConfig(now)
	limited.EvidenceLimit = 0
	if _, err := RunEvolutionLoop(context.Background(), nil, evolutionLoopSource{}, limited); !errors.Is(err, ErrEvolutionLoopInput) {
		t.Fatalf("zero limit: %v", err)
	}
	broken := evolutionLoopSource{err: errors.New("原始读取失败")}
	if _, err := RunEvolutionLoop(context.Background(), nil, broken, evolutionLoopConfig(now)); err == nil || !strings.Contains(err.Error(), "原始读取失败") {
		t.Fatalf("source error not propagated: %v", err)
	}
	if _, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{{MemoryID: "m", Key: "k"}}, evolutionLoopSource{}, evolutionLoopConfig(now)); !errors.Is(err, ErrEvolutionLoopInput) {
		t.Fatalf("missing content: %v", err)
	}
}

func TestEvolutionLoopNeverAppliesAndClassifiesProposals(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	source := evolutionLoopSource{records: []*InteractionRecord{
		evolutionLoopRecord("rec-1", InteractionStatusFailed, now.Add(-3*time.Hour)),
		evolutionLoopRecord("rec-2", InteractionStatusFailed, now.Add(-2*time.Hour)),
		evolutionLoopRecord("rec-3", InteractionStatusCompleted, now.Add(-time.Hour)),
	}}
	result, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{evolutionLoopCorrection("回答请先给结论")}, source, evolutionLoopConfig(now))
	if err != nil {
		t.Fatalf("loop: %v", err)
	}
	if result.Applied {
		t.Fatal("loop must never apply proposals")
	}
	if result.Pending+result.Executable != len(result.Proposals) {
		t.Fatalf("pending=%d executable=%d proposals=%d", result.Pending, result.Executable, len(result.Proposals))
	}
	for _, proposal := range result.Proposals {
		if proposal.Status != mindruntime.ProposalStatusExecutable && proposal.Status != mindruntime.ProposalStatusNeedsEvidence {
			t.Fatalf("proposal status=%s", proposal.Status)
		}
		if proposal.Status == mindruntime.ProposalStatusExecutable && len(proposal.EvidenceRefs) < 2 {
			t.Fatalf("executable proposal without refs: %s", proposal.ID)
		}
	}
}

func TestEvolutionLoopExecutableProposalsCarryEvidenceRefs(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	source := evolutionLoopSource{records: []*InteractionRecord{
		evolutionLoopRecord("rec-a", InteractionStatusFailed, now.Add(-4*time.Hour)),
		evolutionLoopRecord("rec-b", InteractionStatusFailed, now.Add(-3*time.Hour)),
		evolutionLoopRecord("rec-c", InteractionStatusFailed, now.Add(-2*time.Hour)),
		evolutionLoopRecord("rec-d", InteractionStatusCompleted, now.Add(-time.Hour)),
	}}
	result, err := RunEvolutionLoop(context.Background(), []EvolutionCorrection{evolutionLoopCorrection("回答请先给结论")}, source, evolutionLoopConfig(now))
	if err != nil {
		t.Fatalf("loop: %v", err)
	}
	for _, proposal := range result.Proposals {
		if proposal.Status != mindruntime.ProposalStatusExecutable {
			continue
		}
		for _, ref := range proposal.EvidenceRefs {
			if !strings.Contains(ref, ":") {
				t.Fatalf("proposal %s ref=%q", proposal.ID, ref)
			}
		}
	}
	if result.Candidate.ID == "" {
		t.Fatal("candidate id empty")
	}
}

func containsTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}
