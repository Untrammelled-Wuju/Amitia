package interaction

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/mindruntime"
)

var _ ReflectionEvidenceReader = (*TaskExperienceEvidenceReader)(nil)

type fakeTaskExperienceSource struct {
	records []*InteractionRecord
	err     error
	calls   int
	lastKey ReflectionScopeKey
}

func (f *fakeTaskExperienceSource) ListInteractionRecords(
	ctx context.Context,
	scope ReflectionScopeKey,
	cutoff time.Time,
	limit int,
) ([]*InteractionRecord, error) {
	f.calls++
	f.lastKey = scope
	if f.err != nil {
		return nil, f.err
	}
	return f.records, nil
}

func m13TaskRecord(id string, status InteractionStatus, completedAt time.Time) *InteractionRecord {
	record := &InteractionRecord{
		ID:          id,
		Scope:       InteractionScope{CharacterID: "char-1", ConversationID: "conv-1"},
		Status:      status,
		PathType:    "tool_call",
		CreatedAt:   completedAt.Add(-2 * time.Minute),
		UpdatedAt:   completedAt,
		CompletedAt: completedAt,
	}
	return record
}

func TestM13S03CompletedRecordYieldsSucceededExperience(t *testing.T) {
	now := time.Now().UTC()
	memories := ExtractTaskExperiences([]*InteractionRecord{m13TaskRecord("task-ok", InteractionStatusCompleted, now)})
	if len(memories) != 1 {
		t.Fatalf("expected 1 experience, got %d", len(memories))
	}
	memory := memories[0]
	if memory.Topic != TaskExperienceTopicPrefix+"/succeeded" {
		t.Fatalf("expected succeeded topic, got %s", memory.Topic)
	}
	if !m13HasTag(memory, "task:succeeded") {
		t.Fatalf("expected succeeded tag, got %v", memory.Tags)
	}
	if memory.Importance <= 0 || memory.Importance > 1 {
		t.Fatalf("expected bounded importance, got %f", memory.Importance)
	}
}

func TestM13S03FailedRecordYieldsFailedExperience(t *testing.T) {
	now := time.Now().UTC()
	record := m13TaskRecord("task-bad", InteractionStatusFailed, now)
	record.ErrorCode = "E_TIMEOUT"
	record.ErrorMessage = "工具超时\n重试失败"
	memories := ExtractTaskExperiences([]*InteractionRecord{record})
	if len(memories) != 1 {
		t.Fatalf("expected 1 experience, got %d", len(memories))
	}
	memory := memories[0]
	if memory.Topic != TaskExperienceTopicPrefix+"/failed" {
		t.Fatalf("expected failed topic, got %s", memory.Topic)
	}
	if !strings.Contains(memory.Content, "outcome=failed") {
		t.Fatalf("expected failed outcome in content, got %s", memory.Content)
	}
	if !m13HasTag(memory, "task:failed") {
		t.Fatalf("expected failed tag, got %v", memory.Tags)
	}
	if !strings.Contains(memory.Content, "errorCode=E_TIMEOUT") {
		t.Fatalf("expected error code in content, got %s", memory.Content)
	}
	if strings.Contains(memory.Content, "\n") {
		t.Fatalf("expected single line content, got %q", memory.Content)
	}
}

func TestM13S03NonTerminalRecordYieldsNothing(t *testing.T) {
	now := time.Now().UTC()
	records := []*InteractionRecord{
		m13TaskRecord("task-processing", InteractionStatusProcessing, now),
		m13TaskRecord("task-queued", InteractionStatusQueued, now),
		m13TaskRecord("task-delivered", InteractionStatusDelivered, now),
	}
	memories := ExtractTaskExperiences(records)
	if len(memories) != 0 {
		t.Fatalf("non-terminal records must not yield experiences, got %d", len(memories))
	}
}

func TestM13S03CancelledRecordYieldsNothing(t *testing.T) {
	now := time.Now().UTC()
	records := []*InteractionRecord{
		m13TaskRecord("task-cancelled", InteractionStatusCancelled, now),
		m13TaskRecord("task-superseded", InteractionStatusSuperseded, now),
		m13TaskRecord("task-archived", InteractionStatusArchived, now),
	}
	memories := ExtractTaskExperiences(records)
	if len(memories) != 0 {
		t.Fatalf("records without success/failure outcome must not yield experiences, got %d", len(memories))
	}
}

func TestM13S03RepeatedExtractionIsIdentical(t *testing.T) {
	now := time.Now().UTC()
	records := []*InteractionRecord{
		m13TaskRecord("task-1", InteractionStatusCompleted, now),
		m13TaskRecord("task-2", InteractionStatusFailed, now.Add(time.Minute)),
	}
	first := ExtractTaskExperiences(records)
	second := ExtractTaskExperiences(records)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("expected identical repeated extraction, got %+v vs %+v", first, second)
	}
}

func TestM13S03ExperienceIDDeterministic(t *testing.T) {
	now := time.Now().UTC()
	record := m13TaskRecord("task-stable", InteractionStatusCompleted, now)
	first := ExtractTaskExperiences([]*InteractionRecord{record})
	second := ExtractTaskExperiences([]*InteractionRecord{record})
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("expected single experience, got %d and %d", len(first), len(second))
	}
	if first[0].ID != second[0].ID {
		t.Fatalf("expected deterministic id, got %s vs %s", first[0].ID, second[0].ID)
	}
	if !strings.HasPrefix(first[0].ID, "task-exp-") {
		t.Fatalf("expected task-experience id prefix, got %s", first[0].ID)
	}
	other := ExtractTaskExperiences([]*InteractionRecord{m13TaskRecord("task-other", InteractionStatusCompleted, now)})
	if other[0].ID == first[0].ID {
		t.Fatal("different task must not share experience id")
	}
}

func TestM13S03ExperienceKeepsOriginalRef(t *testing.T) {
	now := time.Now().UTC()
	memories := ExtractTaskExperiences([]*InteractionRecord{m13TaskRecord("task-ref", InteractionStatusCompleted, now)})
	if len(memories) != 1 {
		t.Fatalf("expected 1 experience, got %d", len(memories))
	}
	if !strings.Contains(memories[0].Content, "ref=interaction:task-ref") {
		t.Fatalf("expected original interaction ref, got %s", memories[0].Content)
	}
	if !strings.Contains(memories[0].Content, "task=task-ref") {
		t.Fatalf("expected task id in content, got %s", memories[0].Content)
	}
}

func TestM13S03FailureCarriesDefectSignatureTag(t *testing.T) {
	now := time.Now().UTC()
	record := m13TaskRecord("task-sig", InteractionStatusFailed, now)
	record.ErrorCode = "E_TIMEOUT"
	record.ErrorMessage = "工具调用 4512 超时"
	memories := ExtractTaskExperiences([]*InteractionRecord{record})
	if len(memories) != 1 {
		t.Fatalf("expected 1 experience, got %d", len(memories))
	}
	expected := mindruntime.NormalizeDefectSignature(record.PathType, record.ErrorCode, record.ErrorMessage)
	if expected == "" {
		t.Fatal("expected defect signature")
	}
	if !m13HasTag(memories[0], expected) {
		t.Fatalf("expected defect signature tag %s, got %v", expected, memories[0].Tags)
	}
}

func TestM13S03ReaderFiltersScopeAndCutoff(t *testing.T) {
	now := time.Now().UTC()
	matching := m13TaskRecord("task-match", InteractionStatusCompleted, now)
	otherScope := m13TaskRecord("task-other-scope", InteractionStatusCompleted, now)
	otherScope.Scope = InteractionScope{CharacterID: "char-2", ConversationID: "conv-2"}
	old := m13TaskRecord("task-old", InteractionStatusCompleted, now.Add(-48*time.Hour))
	source := &fakeTaskExperienceSource{records: []*InteractionRecord{matching, otherScope, old}}
	reader := NewTaskExperienceEvidenceReader(source)

	evidence, err := reader.LoadVerifiedEvidence(
		context.Background(),
		ReflectionScopeKey{CharacterID: "char-1", ConversationID: "conv-1"},
		now.Add(-24*time.Hour),
		0,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if source.calls != 1 {
		t.Fatalf("expected single source call, got %d", source.calls)
	}
	if len(evidence.Memories) != 1 {
		t.Fatalf("expected 1 filtered memory, got %d", len(evidence.Memories))
	}
	if !strings.Contains(evidence.Memories[0].Content, "task=task-match") {
		t.Fatalf("expected matching task, got %s", evidence.Memories[0].Content)
	}
}

func TestM13S03ReaderEnforcesLimit(t *testing.T) {
	now := time.Now().UTC()
	records := []*InteractionRecord{
		m13TaskRecord("task-a", InteractionStatusCompleted, now.Add(-3*time.Minute)),
		m13TaskRecord("task-b", InteractionStatusCompleted, now.Add(-2*time.Minute)),
		m13TaskRecord("task-c", InteractionStatusCompleted, now.Add(-1*time.Minute)),
	}
	reader := NewTaskExperienceEvidenceReader(&fakeTaskExperienceSource{records: records})
	evidence, err := reader.LoadVerifiedEvidence(
		context.Background(),
		ReflectionScopeKey{CharacterID: "char-1"},
		time.Time{},
		2,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(evidence.Memories) != 2 {
		t.Fatalf("expected 2 memories with limit, got %d", len(evidence.Memories))
	}
	if !strings.Contains(evidence.Memories[0].Content, "task=task-b") || !strings.Contains(evidence.Memories[1].Content, "task=task-c") {
		t.Fatalf("expected most recent memories, got %s / %s", evidence.Memories[0].Content, evidence.Memories[1].Content)
	}
}

func TestM13S03ReaderWrapsSourceError(t *testing.T) {
	reader := NewTaskExperienceEvidenceReader(&fakeTaskExperienceSource{err: fmt.Errorf("存储不可用")})
	_, err := reader.LoadVerifiedEvidence(context.Background(), ReflectionScopeKey{CharacterID: "char-1"}, time.Time{}, 0)
	if err == nil {
		t.Fatal("expected wrapped source error")
	}
	if !strings.Contains(err.Error(), "读取交互记录失败") || !strings.Contains(err.Error(), "存储不可用") {
		t.Fatalf("expected wrapped error with cause, got %v", err)
	}
}

func m13HasTag(memory mindruntime.VerifiedMemory, tag string) bool {
	for _, value := range memory.Tags {
		if value == tag {
			return true
		}
	}
	return false
}
