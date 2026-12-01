package interaction

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/mindruntime"
)

const (
	TaskExperienceTagSucceeded = "task:succeeded"
	TaskExperienceTagFailed    = "task:failed"
	TaskExperienceTopicPrefix  = "task_experience"
	MaxTaskExperiences         = MaxEvidenceMemories
)

type TaskExperienceOutcome string

const (
	TaskExperienceOutcomeSucceeded TaskExperienceOutcome = "succeeded"
	TaskExperienceOutcomeFailed    TaskExperienceOutcome = "failed"
)

type TaskExperienceSource interface {
	ListInteractionRecords(
		ctx context.Context,
		scope ReflectionScopeKey,
		cutoff time.Time,
		limit int,
	) ([]*InteractionRecord, error)
}

type TaskExperienceEvidenceReader struct {
	Source TaskExperienceSource
}

func NewTaskExperienceEvidenceReader(source TaskExperienceSource) *TaskExperienceEvidenceReader {
	return &TaskExperienceEvidenceReader{Source: source}
}

func (r *TaskExperienceEvidenceReader) LoadVerifiedEvidence(
	ctx context.Context,
	scope ReflectionScopeKey,
	cutoff time.Time,
	limit int,
) (ReflectionExternalEvidence, error) {
	if ctx == nil {
		return ReflectionExternalEvidence{}, fmt.Errorf("reflection: 任务经验证据上下文不能为空")
	}
	if err := ctx.Err(); err != nil {
		return ReflectionExternalEvidence{}, fmt.Errorf("reflection: 任务经验证据上下文不可用: %w", err)
	}
	if r == nil || r.Source == nil {
		return ReflectionExternalEvidence{}, fmt.Errorf("reflection: 任务经验证据源未配置")
	}
	records, err := r.Source.ListInteractionRecords(ctx, scope, cutoff, limit)
	if err != nil {
		return ReflectionExternalEvidence{}, fmt.Errorf("reflection: 读取交互记录失败: %w", err)
	}
	filtered := FilterTaskExperienceRecords(records, scope, cutoff)
	memories := ExtractTaskExperiences(filtered)
	if limit > 0 && len(memories) > limit {
		memories = memories[len(memories)-limit:]
	}
	return ReflectionExternalEvidence{Memories: memories}, nil
}

func FilterTaskExperienceRecords(
	records []*InteractionRecord,
	scope ReflectionScopeKey,
	cutoff time.Time,
) []*InteractionRecord {
	key := scope.Normalize()
	filtered := make([]*InteractionRecord, 0, len(records))
	for _, record := range records {
		if record == nil {
			continue
		}
		if !recordScopeMatches(record, key) {
			continue
		}
		if !cutoff.IsZero() && taskExperienceTimestamp(record).Before(cutoff.UTC()) {
			continue
		}
		filtered = append(filtered, record)
	}
	return filtered
}

func ExtractTaskExperiences(records []*InteractionRecord) []mindruntime.VerifiedMemory {
	memories := make([]mindruntime.VerifiedMemory, 0, len(records))
	seen := make(map[string]bool, len(records))
	for _, record := range records {
		if record == nil {
			continue
		}
		memory, ok := taskExperienceMemory(record)
		if !ok {
			continue
		}
		if seen[memory.ID] {
			continue
		}
		seen[memory.ID] = true
		memories = append(memories, memory)
	}
	sort.Slice(memories, func(i, j int) bool {
		if !memories[i].CreatedAt.Equal(memories[j].CreatedAt) {
			return memories[i].CreatedAt.Before(memories[j].CreatedAt)
		}
		return memories[i].ID < memories[j].ID
	})
	return memories
}

func TaskExperienceOutcomeOf(record *InteractionRecord) (TaskExperienceOutcome, bool) {
	if record == nil {
		return "", false
	}
	if !record.IsTerminal() {
		return "", false
	}
	switch record.Status {
	case InteractionStatusCompleted:
		return TaskExperienceOutcomeSucceeded, true
	case InteractionStatusFailed, InteractionStatusInterrupted:
		return TaskExperienceOutcomeFailed, true
	default:
		return "", false
	}
}

func taskExperienceMemory(record *InteractionRecord) (mindruntime.VerifiedMemory, bool) {
	outcome, ok := TaskExperienceOutcomeOf(record)
	if !ok {
		return mindruntime.VerifiedMemory{}, false
	}
	taskID := strings.TrimSpace(record.ID)
	if taskID == "" {
		return mindruntime.VerifiedMemory{}, false
	}
	timestamp := taskExperienceTimestamp(record)
	ref := "interaction:" + taskID
	tags := []string{taskExperienceOutcomeTag(outcome)}
	if pathType := strings.TrimSpace(record.PathType); pathType != "" {
		tags = append(tags, "task:path/"+strings.ToLower(pathType))
	}
	if outcome == TaskExperienceOutcomeFailed {
		signature := mindruntime.NormalizeDefectSignature(record.PathType, record.ErrorCode, record.ErrorMessage)
		if signature != "" {
			tags = append(tags, signature)
		}
	}
	sort.Strings(tags)
	return mindruntime.VerifiedMemory{
		ID:         taskExperienceID(taskID, record.Status, outcome),
		Topic:      TaskExperienceTopicPrefix + "/" + string(outcome),
		Content:    taskExperienceContent(record, outcome, timestamp, ref),
		Tags:       tags,
		Importance: taskExperienceImportance(record, outcome),
		CreatedAt:  timestamp,
	}, true
}

func taskExperienceOutcomeTag(outcome TaskExperienceOutcome) string {
	if outcome == TaskExperienceOutcomeFailed {
		return TaskExperienceTagFailed
	}
	return TaskExperienceTagSucceeded
}

func taskExperienceID(taskID string, status InteractionStatus, outcome TaskExperienceOutcome) string {
	raw := fmt.Sprintf("task-experience|%s|%s|%s", taskID, status, outcome)
	sum := sha256.Sum256([]byte(raw))
	return "task-exp-" + hex.EncodeToString(sum[:])[:16]
}

func taskExperienceContent(record *InteractionRecord, outcome TaskExperienceOutcome, timestamp time.Time, ref string) string {
	parts := []string{
		fmt.Sprintf("task=%s", strings.TrimSpace(record.ID)),
		fmt.Sprintf("outcome=%s", outcome),
		fmt.Sprintf("status=%s", record.Status),
		fmt.Sprintf("ref=%s", ref),
	}
	if pathType := strings.TrimSpace(record.PathType); pathType != "" {
		parts = append(parts, fmt.Sprintf("path=%s", pathType))
	}
	if code := strings.TrimSpace(record.ErrorCode); code != "" {
		parts = append(parts, fmt.Sprintf("errorCode=%s", code))
	}
	if message := normalizeTaskExperienceText(record.ErrorMessage); message != "" {
		parts = append(parts, fmt.Sprintf("errorMessage=%s", message))
	}
	if resultRef := strings.TrimSpace(record.ResultRef); resultRef != "" {
		parts = append(parts, fmt.Sprintf("resultRef=%s", resultRef))
	}
	if duration := taskExperienceDuration(record); duration > 0 {
		parts = append(parts, fmt.Sprintf("durationMs=%d", duration.Milliseconds()))
	}
	if !timestamp.IsZero() {
		parts = append(parts, fmt.Sprintf("completedAt=%s", timestamp.UTC().Format(time.RFC3339)))
	}
	return strings.Join(parts, ";")
}

func taskExperienceImportance(record *InteractionRecord, outcome TaskExperienceOutcome) float64 {
	importance := 0.4
	if outcome == TaskExperienceOutcomeFailed {
		importance = 0.6
	}
	if strings.TrimSpace(record.ErrorCode) != "" {
		importance += 0.1
	}
	if importance > 1 {
		importance = 1
	}
	return importance
}

func taskExperienceDuration(record *InteractionRecord) time.Duration {
	if record.StartedAt.IsZero() {
		return 0
	}
	end := taskExperienceTimestamp(record)
	if end.IsZero() || end.Before(record.StartedAt) {
		return 0
	}
	return end.Sub(record.StartedAt)
}

func taskExperienceTimestamp(record *InteractionRecord) time.Time {
	if !record.CompletedAt.IsZero() {
		return record.CompletedAt.UTC()
	}
	if !record.UpdatedAt.IsZero() {
		return record.UpdatedAt.UTC()
	}
	return record.CreatedAt.UTC()
}

func recordScopeMatches(record *InteractionRecord, key ReflectionScopeKey) bool {
	if key.SpaceID != "" && strings.TrimSpace(record.Scope.SpaceID) != key.SpaceID {
		return false
	}
	if key.CharacterID != "" && strings.TrimSpace(record.Scope.CharacterID) != key.CharacterID {
		return false
	}
	if key.ConversationID != "" && strings.TrimSpace(record.Scope.ConversationID) != key.ConversationID {
		return false
	}
	return true
}

func normalizeTaskExperienceText(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	replaced := strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(trimmed)
	return strings.Join(strings.Fields(replaced), " ")
}
