package interaction

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/outbox"
	"gorm.io/gorm"
)

type captureReflectionMemorySubmitter struct {
	reqs []ReflectionCandidateSubmitRequest
}

func (c *captureReflectionMemorySubmitter) SubmitReflectionCandidate(req ReflectionCandidateSubmitRequest) error {
	c.reqs = append(c.reqs, req)
	return nil
}

func TestP05EvolutionTrialPaginationAndReflectionMemoryStatus(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "p05_trials.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	store, err := NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatalf("new persistent evolution store: %v", err)
	}
	ctx := context.Background()
	for i := 0; i < 45; i++ {
		gid := "goal-a"
		if i%2 == 1 {
			gid = "goal-b"
		}
		if err := store.RecordTrialTrace(ctx, EvolutionTrialTrace{
			ID:         fmt.Sprintf("trial-%03d", i),
			GoalID:     gid,
			CycleID:    fmt.Sprintf("cycle-%03d", i),
			TargetKind: EvolutionTargetKindStrategy,
			TargetID:   "core.strategy",
			Promoted:   i%5 == 0,
		}); err != nil {
			t.Fatalf("RecordTrial %d failed: %v", i, err)
		}
	}

	page1, total, err := store.ListTrialTraces(ctx, "", 40, 0)
	if err != nil || total != 45 || len(page1) != 40 {
		t.Fatalf("expected total=45 len(page1)=40, got total=%d len=%d err=%v", total, len(page1), err)
	}
	page2, total2, err := store.ListTrialTraces(ctx, "", 40, 40)
	if err != nil || total2 != 45 || len(page2) != 5 {
		t.Fatalf("expected total=45 len(page2)=5, got total=%d len=%d err=%v", total2, len(page2), err)
	}

	filtered, filteredTotal, err := store.ListTrialTraces(ctx, "goal-a", 40, 0)
	if err != nil || filteredTotal != 23 || len(filtered) != 23 {
		t.Fatalf("expected 23 filtered trials for goal-a, got total=%d len=%d err=%v", filteredTotal, len(filtered), err)
	}

	sub := &captureReflectionMemorySubmitter{}
	pub := NewReflectionMemoryPublisher(sub, nil)

	hypPayload, _ := json.Marshal(map[string]any{
		"candidateId": "cand-h1",
		"characterId": "char-1",
		"confidence":  0.65,
		"topic":       "tool_timeout_pattern",
		"abstract":    "Timeouts correlate with cold start",
		"sourceIds":   []string{"obs-1"},
	})
	if err := pub.Publish(outbox.OutboxRecord{EventType: ReflectionMemoryAbstractionEventType, Payload: hypPayload}); err != nil {
		t.Fatalf("publish hypothesis failed: %v", err)
	}

	noEvPayload, _ := json.Marshal(map[string]any{
		"candidateId": "cand-v0",
		"characterId": "char-1",
		"confidence":  0.9,
		"topic":       "missing_evidence",
		"abstract":    "Claimed verified without source ids",
	})
	if err := pub.Publish(outbox.OutboxRecord{EventType: ReflectionCandidateApprovedEventType, Payload: noEvPayload}); err != nil {
		t.Fatalf("publish no-evidence failed: %v", err)
	}

	verPayload, _ := json.Marshal(map[string]any{
		"candidateId": "cand-v1",
		"characterId": "char-1",
		"confidence":  0.9,
		"topic":       "verified_rule",
		"abstract":    "Always verify digest before promote",
		"sourceIds":   []string{"eval-1"},
	})
	if err := pub.Publish(outbox.OutboxRecord{EventType: ReflectionCandidateApprovedEventType, Payload: verPayload}); err != nil {
		t.Fatalf("publish verified failed: %v", err)
	}

	if len(sub.reqs) != 2 {
		t.Fatalf("expected exactly 2 submitted memories (hypothesis + evidenced verified), got %d (%+v)", len(sub.reqs), sub.reqs)
	}
	if sub.reqs[0].Verified || sub.reqs[0].Status != "hypothesis" {
		t.Fatalf("expected first memory tagged hypothesis, got %+v", sub.reqs[0])
	}
	if !sub.reqs[1].Verified || sub.reqs[1].Status != "verified" {
		t.Fatalf("expected second memory tagged verified, got %+v", sub.reqs[1])
	}
}
