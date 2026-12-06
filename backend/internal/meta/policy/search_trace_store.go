package policy

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/meta"
)

const DefaultTraceStorePageSize = 40

type SearchTraceRecord struct {
	RootID            string      `json:"rootId"`
	GoalID            string      `json:"goalId,omitempty"`
	CandidatePolicyID string      `json:"candidatePolicyId,omitempty"`
	CreatedAt         time.Time   `json:"createdAt"`
	Trace             SearchTrace `json:"trace"`
}

func (r *SearchTraceRecord) normalize() error {
	if r == nil {
		return fmt.Errorf("%w: 轨迹记录为空", meta.ErrMetaInput)
	}
	r.RootID = strings.TrimSpace(r.RootID)
	r.GoalID = strings.TrimSpace(r.GoalID)
	r.CandidatePolicyID = strings.TrimSpace(r.CandidatePolicyID)
	if r.RootID == "" {
		r.RootID = strings.TrimSpace(r.Trace.RootID)
	}
	if r.RootID == "" {
		return fmt.Errorf("%w: 轨迹记录缺少根候选", meta.ErrMetaInput)
	}
	r.Trace.RootID = r.RootID
	if err := r.Trace.Validate(); err != nil {
		return fmt.Errorf("轨迹记录 %s 非法: %w", r.RootID, err)
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	return nil
}

type TraceStore interface {
	Append(ctx context.Context, record SearchTraceRecord) error
	List(ctx context.Context, goalID string, limit, offset int) ([]SearchTraceRecord, int, error)
	Get(ctx context.Context, rootID string) (SearchTraceRecord, error)
	Close() error
}

type JSONFileTraceStore struct {
	path string
	mu   sync.Mutex
	file *os.File
}

func OpenJSONFileTraceStore(path string) (*JSONFileTraceStore, error) {
	cleaned := strings.TrimSpace(path)
	if cleaned == "" {
		return nil, fmt.Errorf("%w: 轨迹存储路径为空", meta.ErrMetaInput)
	}
	file, err := os.OpenFile(cleaned, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &JSONFileTraceStore{path: cleaned, file: file}, nil
}

func (s *JSONFileTraceStore) Append(ctx context.Context, record SearchTraceRecord) error {
	if s == nil || s.file == nil {
		return fmt.Errorf("%w: 轨迹存储不可用", meta.ErrMetaInput)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := record.normalize(); err != nil {
		return err
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.file.Write(append(raw, '\n')); err != nil {
		return err
	}
	if err := s.file.Sync(); err != nil {
		return err
	}
	return nil
}

func (s *JSONFileTraceStore) List(ctx context.Context, goalID string, limit, offset int) ([]SearchTraceRecord, int, error) {
	records, err := s.readAll(ctx)
	if err != nil {
		return nil, 0, err
	}
	trimmedGoal := strings.TrimSpace(goalID)
	matched := make([]SearchTraceRecord, 0, len(records))
	for _, record := range records {
		if trimmedGoal != "" && record.GoalID != trimmedGoal {
			continue
		}
		matched = append(matched, record)
	}
	total := len(matched)
	if limit <= 0 {
		limit = DefaultTraceStorePageSize
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return append([]SearchTraceRecord(nil), matched[offset:end]...), total, nil
}

func (s *JSONFileTraceStore) Get(ctx context.Context, rootID string) (SearchTraceRecord, error) {
	records, err := s.readAll(ctx)
	if err != nil {
		return SearchTraceRecord{}, err
	}
	target := strings.TrimSpace(rootID)
	if target == "" {
		return SearchTraceRecord{}, fmt.Errorf("%w: 查询轨迹缺少根候选标识", meta.ErrMetaInput)
	}
	found := SearchTraceRecord{}
	hit := false
	for _, record := range records {
		if record.RootID == target {
			found = record
			hit = true
		}
	}
	if !hit {
		return SearchTraceRecord{}, fmt.Errorf("%w: 轨迹 %s 不存在", meta.ErrMetaInput, target)
	}
	return found, nil
}

func (s *JSONFileTraceStore) Close() error {
	if s == nil {
		return fmt.Errorf("%w: 轨迹存储为空", meta.ErrMetaInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

func (s *JSONFileTraceStore) readAll(ctx context.Context) ([]SearchTraceRecord, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return nil, fmt.Errorf("%w: 轨迹存储不可用", meta.ErrMetaInput)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	path := s.path
	s.mu.Unlock()
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	records := make([]SearchTraceRecord, 0)
	lineNo := 0
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			lineNo++
			trimmed := strings.TrimRight(line, "\r\n")
			if strings.TrimSpace(trimmed) != "" {
				var record SearchTraceRecord
				if err := json.Unmarshal([]byte(trimmed), &record); err != nil {
					return nil, fmt.Errorf("轨迹存储第 %d 行解析失败: %w", lineNo, err)
				}
				if err := record.normalize(); err != nil {
					return nil, fmt.Errorf("轨迹存储第 %d 行校验失败: %w", lineNo, err)
				}
				records = append(records, record)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	return records, nil
}
