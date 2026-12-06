package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/meta/policy"
	"github.com/u-ai/backend/internal/migration"
	"gorm.io/gorm"
)

type EvolutionSearchTraceRecord struct {
	Seq               uint64    `gorm:"column:seq;primaryKey;autoIncrement"`
	RootID            string    `gorm:"column:root_id;not null;index"`
	GoalID            string    `gorm:"column:goal_id;index"`
	CandidatePolicyID string    `gorm:"column:candidate_policy_id"`
	TraceJSON         string    `gorm:"column:trace_json;not null"`
	CreatedAt         time.Time `gorm:"column:created_at;not null;index"`
}

func (EvolutionSearchTraceRecord) TableName() string {
	return "rsi_evolution_search_traces"
}

type EvolutionSearchTraceStore struct {
	mu sync.Mutex
	db *gorm.DB
}

func NewEvolutionSearchTraceStore(db *gorm.DB) (*EvolutionSearchTraceStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: 搜索轨迹数据库为空", ErrEvolutionDomain)
	}
	if err := migration.ValidateModels(db, &EvolutionSearchTraceRecord{}); err != nil {
		return nil, fmt.Errorf("evolution search trace schema: %w", err)
	}
	return &EvolutionSearchTraceStore{db: db}, nil
}

func normalizeEvolutionSearchTraceRecord(record policy.SearchTraceRecord) (policy.SearchTraceRecord, error) {
	record.RootID = strings.TrimSpace(record.RootID)
	record.GoalID = strings.TrimSpace(record.GoalID)
	record.CandidatePolicyID = strings.TrimSpace(record.CandidatePolicyID)
	if record.RootID == "" {
		record.RootID = strings.TrimSpace(record.Trace.RootID)
	}
	if record.RootID == "" {
		return policy.SearchTraceRecord{}, fmt.Errorf("%w: 搜索轨迹缺少根候选", ErrEvolutionDomain)
	}
	record.Trace.RootID = record.RootID
	if err := record.Trace.Validate(); err != nil {
		return policy.SearchTraceRecord{}, fmt.Errorf("搜索轨迹记录 %s 非法: %w", record.RootID, err)
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	}
	record.CreatedAt = record.CreatedAt.UTC()
	return record, nil
}

func (s *EvolutionSearchTraceStore) Append(ctx context.Context, record policy.SearchTraceRecord) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("%w: 搜索轨迹存储不可用", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	normalized, err := normalizeEvolutionSearchTraceRecord(record)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	row := EvolutionSearchTraceRecord{
		RootID:            normalized.RootID,
		GoalID:            normalized.GoalID,
		CandidatePolicyID: normalized.CandidatePolicyID,
		TraceJSON:         string(raw),
		CreatedAt:         normalized.CreatedAt,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("evolution: persist search trace %s: %w", normalized.RootID, err)
	}
	return nil
}

func (s *EvolutionSearchTraceStore) List(ctx context.Context, goalID string, limit, offset int) ([]policy.SearchTraceRecord, int, error) {
	if s == nil || s.db == nil {
		return nil, 0, fmt.Errorf("%w: 搜索轨迹存储不可用", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	trimmedGoal := strings.TrimSpace(goalID)
	if limit <= 0 {
		limit = policy.DefaultTraceStorePageSize
	}
	if offset < 0 {
		offset = 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.db.WithContext(ctx).Model(&EvolutionSearchTraceRecord{})
	if trimmedGoal != "" {
		q = q.Where("goal_id = ?", trimmedGoal)
	}
	var total64 int64
	if err := q.Count(&total64).Error; err != nil {
		return nil, 0, fmt.Errorf("evolution: count search traces: %w", err)
	}
	var rows []EvolutionSearchTraceRecord
	if err := q.Order("seq DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("evolution: list search traces: %w", err)
	}
	out := make([]policy.SearchTraceRecord, 0, len(rows))
	for _, row := range rows {
		var record policy.SearchTraceRecord
		if err := json.Unmarshal([]byte(row.TraceJSON), &record); err != nil {
			return nil, 0, fmt.Errorf("evolution: decode search trace root=%s seq=%d: %w", row.RootID, row.Seq, err)
		}
		normalized, err := normalizeEvolutionSearchTraceRecord(record)
		if err != nil {
			return nil, 0, fmt.Errorf("evolution: invalid stored search trace root=%s seq=%d: %w", row.RootID, row.Seq, err)
		}
		out = append(out, normalized)
	}
	return out, int(total64), nil
}

func (s *EvolutionSearchTraceStore) Get(ctx context.Context, rootID string) (policy.SearchTraceRecord, error) {
	if s == nil || s.db == nil {
		return policy.SearchTraceRecord{}, fmt.Errorf("%w: 搜索轨迹存储不可用", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return policy.SearchTraceRecord{}, err
	}
	target := strings.TrimSpace(rootID)
	if target == "" {
		return policy.SearchTraceRecord{}, fmt.Errorf("%w: 查询轨迹缺少根候选标识", ErrEvolutionDomain)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var row EvolutionSearchTraceRecord
	err := s.db.WithContext(ctx).Where("root_id = ?", target).Order("seq DESC").Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return policy.SearchTraceRecord{}, fmt.Errorf("%w: 轨迹 %s 不存在", ErrEvolutionDomain, target)
		}
		return policy.SearchTraceRecord{}, fmt.Errorf("evolution: get search trace %s: %w", target, err)
	}
	var record policy.SearchTraceRecord
	if err := json.Unmarshal([]byte(row.TraceJSON), &record); err != nil {
		return policy.SearchTraceRecord{}, fmt.Errorf("evolution: decode search trace root=%s seq=%d: %w", row.RootID, row.Seq, err)
	}
	normalized, err := normalizeEvolutionSearchTraceRecord(record)
	if err != nil {
		return policy.SearchTraceRecord{}, fmt.Errorf("evolution: invalid stored search trace root=%s seq=%d: %w", row.RootID, row.Seq, err)
	}
	return normalized, nil
}
