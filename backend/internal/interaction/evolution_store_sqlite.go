package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/u-ai/backend/internal/meta/policy"
	"github.com/u-ai/backend/internal/migration"
)

type EvolutionGoalRecord struct {
	ID              string     `gorm:"column:id;primaryKey"`
	OpportunityID   string     `gorm:"column:opportunity_id;not null"`
	OriginType      string     `gorm:"column:origin_type;not null"`
	SpaceID         string     `gorm:"column:space_id;not null;index"`
	CharacterID     string     `gorm:"column:character_id;index"`
	ConversationID  string     `gorm:"column:conversation_id;index"`
	SourceRequestID string     `gorm:"column:source_request_id;index"`
	SourceTurnID    string     `gorm:"column:source_turn_id"`
	UserMessageID   string     `gorm:"column:user_message_id"`
	TargetKind      string     `gorm:"column:target_kind"`
	TargetID        string     `gorm:"column:target_id"`
	Objective       string     `gorm:"column:objective;not null"`
	Scope           string     `gorm:"column:scope;not null"`
	EvidenceRefs    string     `gorm:"column:evidence_refs_json;not null"`
	BudgetRef       string     `gorm:"column:budget_ref"`
	LongTerm        bool       `gorm:"column:long_term;not null;default:false"`
	CurrentRound    int        `gorm:"column:current_round;not null;default:0"`
	CooldownUntil   *time.Time `gorm:"column:cooldown_until;index"`
	Status          string     `gorm:"column:status;not null"`
	Revision        int64      `gorm:"column:revision;not null"`
	CreatedAt       time.Time  `gorm:"column:created_at;not null"`
	UpdatedAt       time.Time  `gorm:"column:updated_at;not null"`
}

func (EvolutionGoalRecord) TableName() string {
	return "rsi_evolution_goals"
}

type EvolutionCandidateRecord struct {
	ID              string    `gorm:"column:id;primaryKey"`
	ProposalID      string    `gorm:"column:proposal_id;not null;index"`
	GoalID          string    `gorm:"column:goal_id;index"`
	TargetKind      string    `gorm:"column:target_kind"`
	TargetID        string    `gorm:"column:target_id"`
	SnapshotHash    string    `gorm:"column:snapshot_hash;not null"`
	ArtifactRef     string    `gorm:"column:artifact_ref"`
	ArtifactDigest  string    `gorm:"column:artifact_digest"`
	ContractVersion string    `gorm:"column:contract_version"`
	EntryPoint      string    `gorm:"column:entry_point"`
	ParentIDsJSON   string    `gorm:"column:parent_ids_json;not null"`
	DependsOnJSON   string    `gorm:"column:depends_on_json;not null"`
	ConflictsJSON   string    `gorm:"column:conflicts_json;not null"`
	TargetRevision  string    `gorm:"column:target_revision"`
	State           string    `gorm:"column:state;not null"`
	Revision        int64     `gorm:"column:revision;not null"`
	CreatedAt       time.Time `gorm:"column:created_at;not null"`
	UpdatedAt       time.Time `gorm:"column:updated_at;not null"`
}

func (EvolutionCandidateRecord) TableName() string {
	return "rsi_evolution_candidates"
}

type EvolutionTrialTrace struct {
	ID               string    `json:"id"`
	GoalID           string    `json:"goalId"`
	CycleID          string    `json:"cycleId"`
	ProposalID       string    `json:"proposalId"`
	CandidateID      string    `json:"candidateId"`
	ParentIDs        []string  `json:"parentIds"`
	TargetKind       string    `json:"targetKind"`
	TargetID         string    `json:"targetId"`
	ArtifactRef      string    `json:"artifactRef"`
	EvaluationDigest string    `json:"evaluationDigest"`
	HiddenHitRate    float64   `json:"hiddenHitRate"`
	HiddenMRR        float64   `json:"hiddenMrr"`
	Promoted         bool      `json:"promoted"`
	Approved         bool      `json:"approved"`
	Error            string    `json:"error,omitempty"`
	CostMicroUSD     *int64    `json:"costMicroUsd"`
	DurationMs       int64     `json:"durationMs"`
	CreatedAt        time.Time `json:"createdAt"`
}

type EvolutionTrialRecord struct {
	ID               string    `gorm:"column:id;primaryKey"`
	GoalID           string    `gorm:"column:goal_id;index"`
	CycleID          string    `gorm:"column:cycle_id;index"`
	ProposalID       string    `gorm:"column:proposal_id"`
	CandidateID      string    `gorm:"column:candidate_id;index"`
	ParentIDsJSON    string    `gorm:"column:parent_ids_json;not null"`
	TargetKind       string    `gorm:"column:target_kind"`
	TargetID         string    `gorm:"column:target_id"`
	ArtifactRef      string    `gorm:"column:artifact_ref"`
	EvaluationDigest string    `gorm:"column:evaluation_digest"`
	HiddenHitRate    float64   `gorm:"column:hidden_hit_rate"`
	HiddenMRR        float64   `gorm:"column:hidden_mrr"`
	Promoted         bool      `gorm:"column:promoted"`
	Approved         bool      `gorm:"column:approved"`
	Error            string    `gorm:"column:error"`
	CostMicroUSD     *int64    `gorm:"column:cost_micro_usd"`
	DurationMs       int64     `gorm:"column:duration_ms"`
	CreatedAt        time.Time `gorm:"column:created_at;not null;index"`
}

func (EvolutionTrialRecord) TableName() string {
	return "rsi_evolution_trials"
}

func NewPersistentEvolutionStore(db *gorm.DB) (*EvolutionStore, error) {
	store := NewEvolutionStore()
	if err := store.EnablePersistence(db); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *EvolutionStore) EnablePersistence(db *gorm.DB) error {
	if s == nil {
		return fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if db == nil {
		return nil
	}
	if err := migration.ValidateModels(db, &EvolutionGoalRecord{}, &EvolutionCandidateRecord{}, &EvolutionTrialRecord{}); err != nil {
		return fmt.Errorf("evolution: validate tables: %w", err)
	}
	searchTraceStore, err := NewEvolutionSearchTraceStore(db)
	if err != nil {
		return err
	}
	if _, err := attachEvolutionHistoryStore(s, db); err != nil {
		return fmt.Errorf("evolution: attach history ledger: %w", err)
	}
	var goalRows []EvolutionGoalRecord
	if err := db.Order("created_at ASC, id ASC").Find(&goalRows).Error; err != nil {
		return fmt.Errorf("evolution: load goals: %w", err)
	}
	var candRows []EvolutionCandidateRecord
	if err := db.Order("created_at ASC, id ASC").Find(&candRows).Error; err != nil {
		return fmt.Errorf("evolution: load candidates: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db = db
	s.searchTraces = searchTraceStore
	if s.goals == nil {
		s.goals = make(map[string]EvolutionGoal)
	}
	if s.goalByReq == nil {
		s.goalByReq = make(map[string]string)
	}
	if s.candidates == nil {
		s.candidates = make(map[string]EvolutionCandidate)
	}
	for _, row := range goalRows {
		goal, err := goalFromRecord(row)
		if err != nil {
			return err
		}
		s.goals[goal.ID] = goal
		if reqKey := goalRequestDedupeKey(goal.SpaceID, goal.SourceRequestID); reqKey != "" {
			s.goalByReq[reqKey] = goal.ID
		}
	}
	for _, row := range candRows {
		cand, err := candidateFromRecord(row)
		if err != nil {
			return err
		}
		s.candidates[cand.ID] = cand
	}
	return nil
}

func goalRequestDedupeKey(spaceID, requestID string) string {
	spaceID = strings.TrimSpace(spaceID)
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return ""
	}
	return spaceID + "\x00" + requestID
}

func goalUserMessageDedupeKey(spaceID, messageID string) string {
	spaceID = strings.TrimSpace(spaceID)
	messageID = strings.TrimSpace(messageID)
	if spaceID == "" || messageID == "" {
		return ""
	}
	return spaceID + "\x00message\x00" + messageID
}

func goalFromRecord(row EvolutionGoalRecord) (EvolutionGoal, error) {
	var refs []string
	if strings.TrimSpace(row.EvidenceRefs) != "" {
		if err := json.Unmarshal([]byte(row.EvidenceRefs), &refs); err != nil {
			return EvolutionGoal{}, fmt.Errorf("evolution: decode goal %s evidenceRefs: %w", row.ID, err)
		}
	}
	return EvolutionGoal{
		ID:              row.ID,
		OpportunityID:   row.OpportunityID,
		OriginType:      row.OriginType,
		SpaceID:         row.SpaceID,
		CharacterID:     row.CharacterID,
		ConversationID:  row.ConversationID,
		SourceRequestID: row.SourceRequestID,
		SourceTurnID:    row.SourceTurnID,
		UserMessageID:   row.UserMessageID,
		TargetKind:      row.TargetKind,
		TargetID:        row.TargetID,
		Objective:       row.Objective,
		Scope:           row.Scope,
		EvidenceRefs:    refs,
		BudgetRef:       row.BudgetRef,
		LongTerm:        row.LongTerm,
		CurrentRound:    row.CurrentRound,
		CooldownUntil:   row.CooldownUntil,
		Status:          EvolutionState(row.Status),
		Revision:        row.Revision,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}, nil
}

func candidateFromRecord(row EvolutionCandidateRecord) (EvolutionCandidate, error) {
	var parents, deps, conflicts []string
	if err := json.Unmarshal([]byte(row.ParentIDsJSON), &parents); err != nil {
		return EvolutionCandidate{}, fmt.Errorf("evolution: decode candidate %s parents: %w", row.ID, err)
	}
	if err := json.Unmarshal([]byte(row.DependsOnJSON), &deps); err != nil {
		return EvolutionCandidate{}, fmt.Errorf("evolution: decode candidate %s dependsOn: %w", row.ID, err)
	}
	if err := json.Unmarshal([]byte(row.ConflictsJSON), &conflicts); err != nil {
		return EvolutionCandidate{}, fmt.Errorf("evolution: decode candidate %s conflicts: %w", row.ID, err)
	}
	return EvolutionCandidate{
		ID:              row.ID,
		ProposalID:      row.ProposalID,
		GoalID:          row.GoalID,
		TargetKind:      row.TargetKind,
		TargetID:        row.TargetID,
		SnapshotHash:    row.SnapshotHash,
		ArtifactRef:     row.ArtifactRef,
		ArtifactDigest:  row.ArtifactDigest,
		ContractVersion: row.ContractVersion,
		EntryPoint:      row.EntryPoint,
		ParentIDs:       parents,
		DependsOn:       deps,
		Conflicts:       conflicts,
		TargetRevision:  row.TargetRevision,
		State:           EvolutionState(row.State),
		Revision:        row.Revision,
		CreatedAt:       row.CreatedAt,
	}, nil
}

func (s *EvolutionStore) persistCandidateLocked(c EvolutionCandidate) error {
	parents, err := json.Marshal(nonNilStrings(c.ParentIDs))
	if err != nil {
		return err
	}
	deps, err := json.Marshal(nonNilStrings(c.DependsOn))
	if err != nil {
		return err
	}
	conflicts, err := json.Marshal(nonNilStrings(c.Conflicts))
	if err != nil {
		return err
	}
	now := c.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	row := EvolutionCandidateRecord{
		ID:              c.ID,
		ProposalID:      c.ProposalID,
		GoalID:          c.GoalID,
		TargetKind:      c.TargetKind,
		TargetID:        c.TargetID,
		SnapshotHash:    c.SnapshotHash,
		ArtifactRef:     c.ArtifactRef,
		ArtifactDigest:  c.ArtifactDigest,
		ContractVersion: c.ContractVersion,
		EntryPoint:      c.EntryPoint,
		ParentIDsJSON:   string(parents),
		DependsOnJSON:   string(deps),
		ConflictsJSON:   string(conflicts),
		TargetRevision:  c.TargetRevision,
		State:           string(c.State),
		Revision:        c.Revision,
		CreatedAt:       now,
		UpdatedAt:       time.Now().UTC(),
	}
	if err := s.db.Create(&row).Error; err != nil {
		return fmt.Errorf("evolution: persist candidate %s: %w", c.ID, err)
	}
	return nil
}

func (s *EvolutionStore) transitionCandidateCASLocked(prev, next EvolutionCandidate) error {
	res := s.db.Model(&EvolutionCandidateRecord{}).
		Where("id = ? AND revision = ?", prev.ID, prev.Revision).
		Updates(map[string]any{
			"state":      string(next.State),
			"revision":   next.Revision,
			"updated_at": time.Now().UTC(),
		})
	if res.Error != nil {
		return fmt.Errorf("evolution: update candidate %s: %w", prev.ID, res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("%w: 候选 %s 数据库版本冲突 (expected=%d)", ErrEvolutionVersion, prev.ID, prev.Revision)
	}
	return nil
}

func (s *EvolutionStore) UpsertGoalFromOrigin(ctx context.Context, goal EvolutionGoal) (EvolutionGoal, bool, error) {
	if s == nil {
		return EvolutionGoal{}, false, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionGoal{}, false, err
	}
	goal.Objective = strings.TrimSpace(goal.Objective)
	goal.Scope = strings.TrimSpace(goal.Scope)
	if goal.Objective == "" || goal.Scope == "" {
		return EvolutionGoal{}, false, fmt.Errorf("%w: objective and scope are required", ErrEvolutionDomain)
	}
	if strings.TrimSpace(goal.OpportunityID) == "" {
		goal.OpportunityID = evolutionDigest(EvolutionPrefixOpportunity, goal.OriginType, goal.SourceRequestID, goal.Objective)
	}
	if strings.TrimSpace(goal.ID) == "" {
		goal.ID = evolutionDigest(EvolutionPrefixGoal, goal.SpaceID, goal.SourceRequestID, goal.Scope, goal.Objective)
	}
	if goal.Status == "" {
		goal.Status = EvolutionProposed
	}
	if !EvolutionGoalStatusKnown(goal.Status) {
		return EvolutionGoal{}, false, fmt.Errorf("%w: goal status %s unknown", ErrEvolutionState, goal.Status)
	}
	if goal.Revision < 1 {
		goal.Revision = 1
	}
	now := time.Now().UTC()
	if goal.CreatedAt.IsZero() {
		goal.CreatedAt = now
	}
	goal.UpdatedAt = now
	if strings.TrimSpace(goal.OriginType) == "" {
		goal.OriginType = "operator"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.goals == nil {
		s.goals = map[string]EvolutionGoal{}
	}
	if s.goalByReq == nil {
		s.goalByReq = map[string]string{}
	}
	reqKey := goalRequestDedupeKey(goal.SpaceID, goal.SourceRequestID)
	if reqKey != "" {
		if existingID, ok := s.goalByReq[reqKey]; ok {
			if existing, exists := s.goals[existingID]; exists {
				return existing, false, nil
			}
		}
	}
	if existing, exists := s.goals[goal.ID]; exists {
		return existing, false, nil
	}
	msgKey := goalUserMessageDedupeKey(goal.SpaceID, goal.UserMessageID)
	if msgKey != "" {
		for _, existing := range s.goals {
			if goalUserMessageDedupeKey(existing.SpaceID, existing.UserMessageID) == msgKey {
				return existing, false, nil
			}
		}
	}
	if s.db != nil {
		if reqKey != "" {
			var existingRow EvolutionGoalRecord
			err := s.db.WithContext(ctx).Where("space_id = ? AND source_request_id = ?", goal.SpaceID, goal.SourceRequestID).Take(&existingRow).Error
			if err == nil {
				existing, convErr := goalFromRecord(existingRow)
				if convErr != nil {
					return EvolutionGoal{}, false, convErr
				}
				s.goals[existing.ID] = existing
				s.goalByReq[reqKey] = existing.ID
				return existing, false, nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return EvolutionGoal{}, false, fmt.Errorf("evolution: query goal by request: %w", err)
			}
		}
		if msgKey != "" {
			var existingRow EvolutionGoalRecord
			err := s.db.WithContext(ctx).Where("space_id = ? AND user_message_id = ?", goal.SpaceID, goal.UserMessageID).Order("created_at ASC, id ASC").Take(&existingRow).Error
			if err == nil {
				existing, convErr := goalFromRecord(existingRow)
				if convErr != nil {
					return EvolutionGoal{}, false, convErr
				}
				s.goals[existing.ID] = existing
				if reqKey != "" {
					s.goalByReq[reqKey] = existing.ID
				}
				return existing, false, nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return EvolutionGoal{}, false, fmt.Errorf("evolution: query goal by user message: %w", err)
			}
		}
		refsRaw, err := json.Marshal(nonNilStrings(goal.EvidenceRefs))
		if err != nil {
			return EvolutionGoal{}, false, err
		}
		row := EvolutionGoalRecord{
			ID:              goal.ID,
			OpportunityID:   goal.OpportunityID,
			OriginType:      goal.OriginType,
			SpaceID:         goal.SpaceID,
			CharacterID:     goal.CharacterID,
			ConversationID:  goal.ConversationID,
			SourceRequestID: goal.SourceRequestID,
			SourceTurnID:    goal.SourceTurnID,
			UserMessageID:   goal.UserMessageID,
			TargetKind:      goal.TargetKind,
			TargetID:        goal.TargetID,
			Objective:       goal.Objective,
			Scope:           goal.Scope,
			EvidenceRefs:    string(refsRaw),
			BudgetRef:       goal.BudgetRef,
			LongTerm:        goal.LongTerm,
			CurrentRound:    goal.CurrentRound,
			CooldownUntil:   goal.CooldownUntil,
			Status:          string(goal.Status),
			Revision:        goal.Revision,
			CreatedAt:       goal.CreatedAt,
			UpdatedAt:       goal.UpdatedAt,
		}
		if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
			return EvolutionGoal{}, false, fmt.Errorf("evolution: persist goal %s: %w", goal.ID, err)
		}
	}
	s.goals[goal.ID] = goal
	if reqKey != "" {
		s.goalByReq[reqKey] = goal.ID
	}
	return goal, true, nil
}

func (s *EvolutionStore) GetGoal(ctx context.Context, id string) (EvolutionGoal, error) {
	if s == nil {
		return EvolutionGoal{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionGoal{}, err
	}
	id = strings.TrimSpace(id)
	s.mu.RLock()
	goal, ok := s.goals[id]
	db := s.db
	s.mu.RUnlock()
	if ok {
		return goal, nil
	}
	if db == nil {
		return EvolutionGoal{}, fmt.Errorf("%w: 目标 %s 不存在", ErrEvolutionDomain, id)
	}
	var row EvolutionGoalRecord
	err := db.WithContext(ctx).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return EvolutionGoal{}, fmt.Errorf("%w: 目标 %s 不存在", ErrEvolutionDomain, id)
	}
	if err != nil {
		return EvolutionGoal{}, fmt.Errorf("evolution: get goal %s: %w", id, err)
	}
	return goalFromRecord(row)
}

func (s *EvolutionStore) ListGoals(ctx context.Context, spaceID string, status EvolutionState, limit, offset int) ([]EvolutionGoal, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	s.mu.RLock()
	out := make([]EvolutionGoal, 0, len(s.goals))
	for _, g := range s.goals {
		if spaceID != "" && g.SpaceID != spaceID {
			continue
		}
		if status != "" && g.Status != status {
			continue
		}
		out = append(out, g)
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	if offset >= len(out) {
		return []EvolutionGoal{}, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

func (s *EvolutionStore) AddGoalEvidence(ctx context.Context, goalID, spaceID, ref string) (EvolutionGoal, error) {
	if s == nil {
		return EvolutionGoal{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionGoal{}, err
	}
	goalID, spaceID, ref = strings.TrimSpace(goalID), strings.TrimSpace(spaceID), strings.TrimSpace(ref)
	if goalID == "" || spaceID == "" || ref == "" {
		return EvolutionGoal{}, fmt.Errorf("%w: goal id, space id and evidence are required", ErrEvolutionDomain)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	goal, ok := s.goals[goalID]
	if !ok || goal.SpaceID != spaceID {
		return EvolutionGoal{}, fmt.Errorf("%w: goal unavailable in authenticated space", ErrEvolutionDomain)
	}
	for _, existing := range goal.EvidenceRefs {
		if existing == ref {
			return goal, nil
		}
	}
	next := goal
	next.EvidenceRefs = append(append([]string(nil), goal.EvidenceRefs...), ref)
	next.Revision++
	next.UpdatedAt = time.Now().UTC()
	next.CooldownUntil = nil
	if s.db != nil {
		encoded, err := json.Marshal(next.EvidenceRefs)
		if err != nil {
			return EvolutionGoal{}, fmt.Errorf("evolution: encode goal evidence: %w", err)
		}
		result := s.db.WithContext(ctx).Model(&EvolutionGoalRecord{}).
			Where("id = ? AND space_id = ? AND revision = ?", goal.ID, spaceID, goal.Revision).
			Updates(map[string]any{"evidence_refs_json": string(encoded), "cooldown_until": nil, "revision": next.Revision, "updated_at": next.UpdatedAt})
		if result.Error != nil {
			return EvolutionGoal{}, fmt.Errorf("evolution: persist goal evidence: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return EvolutionGoal{}, fmt.Errorf("%w: goal evidence revision conflict", ErrEvolutionVersion)
		}
	}
	s.goals[goal.ID] = next
	return next, nil
}

func (s *EvolutionStore) UpdateGoalStatusCAS(ctx context.Context, id string, expectedRevision int64, target EvolutionState) (EvolutionGoal, error) {
	if s == nil {
		return EvolutionGoal{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionGoal{}, err
	}
	if !EvolutionStateKnown(target) && target != EvolutionGoalPaused {
		return EvolutionGoal{}, fmt.Errorf("%w: 目标状态 %s 未定义", ErrEvolutionState, target)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	goal, ok := s.goals[id]
	if !ok {
		return EvolutionGoal{}, fmt.Errorf("%w: 目标 %s 不存在", ErrEvolutionDomain, id)
	}
	if goal.Revision != expectedRevision {
		return goal, fmt.Errorf("%w: 目标 %s 期望版本 %d 实际版本 %d", ErrEvolutionVersion, id, expectedRevision, goal.Revision)
	}
	if goal.Status == target {
		return goal, nil
	}
	next := goal
	next.Status = target
	next.Revision = goal.Revision + 1
	next.UpdatedAt = time.Now().UTC()
	if s.db != nil {
		res := s.db.WithContext(ctx).Model(&EvolutionGoalRecord{}).
			Where("id = ? AND revision = ?", goal.ID, goal.Revision).
			Updates(map[string]any{
				"status":     string(next.Status),
				"revision":   next.Revision,
				"updated_at": next.UpdatedAt,
			})
		if res.Error != nil {
			return goal, fmt.Errorf("evolution: update goal %s: %w", id, res.Error)
		}
		if res.RowsAffected != 1 {
			return goal, fmt.Errorf("%w: 目标 %s 数据库版本冲突", ErrEvolutionVersion, id)
		}
	}
	s.goals[id] = next
	return next, nil
}

// CompleteGoalCAS 在一次性目标的 campaign 到达已验证终态后，把目标从 proposed
// 收敛到指定终态枚举。row 必须是调用方刚刚读取的最新记录；状态与版本均以
// row 为基准做 CAS，paused/abandoned 等状态不会被收敛。
func (s *EvolutionStore) CompleteGoalCAS(ctx context.Context, row EvolutionGoalRecord, target EvolutionState) (EvolutionGoal, error) {
	if s == nil {
		return EvolutionGoal{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionGoal{}, err
	}
	if strings.TrimSpace(row.ID) == "" || strings.TrimSpace(row.SpaceID) == "" {
		return EvolutionGoal{}, fmt.Errorf("%w: goal id and space id are required", ErrEvolutionDomain)
	}
	if !EvolutionStateTerminal(target) {
		return EvolutionGoal{}, fmt.Errorf("%w: 目标收敛状态 %s 不是终态", ErrEvolutionState, target)
	}
	current, err := goalFromRecord(row)
	if err != nil {
		return EvolutionGoal{}, err
	}
	if current.Status == target {
		return current, nil
	}
	if current.Status != EvolutionProposed {
		return current, fmt.Errorf("%w: 目标 %s 状态 %s 不接受收敛到 %s", ErrEvolutionState, row.ID, current.Status, target)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.goals[row.ID]; ok && cached.Revision != row.Revision {
		return current, fmt.Errorf("%w: 目标 %s 内存版本 %d 与读取版本 %d 不一致", ErrEvolutionVersion, row.ID, cached.Revision, row.Revision)
	}
	next := current
	next.Status = target
	next.Revision = row.Revision + 1
	next.UpdatedAt = time.Now().UTC()
	if s.db != nil {
		res := s.db.WithContext(ctx).Model(&EvolutionGoalRecord{}).
			Where("id = ? AND space_id = ? AND revision = ? AND status = ?", row.ID, row.SpaceID, row.Revision, string(EvolutionProposed)).
			Updates(map[string]any{
				"status":     string(next.Status),
				"revision":   next.Revision,
				"updated_at": next.UpdatedAt,
			})
		if res.Error != nil {
			return current, fmt.Errorf("evolution: complete goal %s: %w", row.ID, res.Error)
		}
		if res.RowsAffected != 1 {
			return current, fmt.Errorf("%w: 目标 %s 数据库版本冲突", ErrEvolutionVersion, row.ID)
		}
	}
	s.goals[row.ID] = next
	return next, nil
}

// AdvanceGoalRoundCAS 记录长期目标已完成 round 轮并写入下一轮冷却截止时间。
// 仅 proposed 状态可推进；round 不大于当前轮次时按幂等成功返回。
func (s *EvolutionStore) AdvanceGoalRoundCAS(ctx context.Context, row EvolutionGoalRecord, round int, cooldownUntil *time.Time) (EvolutionGoal, error) {
	if s == nil {
		return EvolutionGoal{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionGoal{}, err
	}
	if strings.TrimSpace(row.ID) == "" || strings.TrimSpace(row.SpaceID) == "" {
		return EvolutionGoal{}, fmt.Errorf("%w: goal id and space id are required", ErrEvolutionDomain)
	}
	if round < 1 {
		return EvolutionGoal{}, fmt.Errorf("%w: 目标轮次必须为正", ErrEvolutionDomain)
	}
	current, err := goalFromRecord(row)
	if err != nil {
		return EvolutionGoal{}, err
	}
	if !current.LongTerm {
		return current, fmt.Errorf("%w: 目标 %s 不是长期目标", ErrEvolutionDomain, row.ID)
	}
	if current.Status == EvolutionGoalPaused || EvolutionStateTerminal(current.Status) {
		return current, fmt.Errorf("%w: 目标 %s 状态 %s 不接受轮次推进", ErrEvolutionState, row.ID, current.Status)
	}
	if current.Status != EvolutionProposed {
		return current, fmt.Errorf("%w: 目标 %s 状态 %s 不接受轮次推进", ErrEvolutionState, row.ID, current.Status)
	}
	if round <= current.CurrentRound {
		return current, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.goals[row.ID]; ok && cached.Revision != row.Revision {
		return current, fmt.Errorf("%w: 目标 %s 内存版本 %d 与读取版本 %d 不一致", ErrEvolutionVersion, row.ID, cached.Revision, row.Revision)
	}
	next := current
	next.CurrentRound = round
	if cooldownUntil != nil {
		normalized := cooldownUntil.UTC()
		next.CooldownUntil = &normalized
	} else {
		next.CooldownUntil = nil
	}
	next.Revision = row.Revision + 1
	next.UpdatedAt = time.Now().UTC()
	if s.db != nil {
		res := s.db.WithContext(ctx).Model(&EvolutionGoalRecord{}).
			Where("id = ? AND space_id = ? AND revision = ? AND status = ? AND current_round < ?", row.ID, row.SpaceID, row.Revision, string(EvolutionProposed), round).
			Updates(map[string]any{
				"current_round":  next.CurrentRound,
				"cooldown_until": next.CooldownUntil,
				"revision":       next.Revision,
				"updated_at":     next.UpdatedAt,
			})
		if res.Error != nil {
			return current, fmt.Errorf("evolution: advance goal %s round: %w", row.ID, res.Error)
		}
		if res.RowsAffected != 1 {
			return current, fmt.Errorf("%w: 目标 %s 数据库版本冲突", ErrEvolutionVersion, row.ID)
		}
	}
	s.goals[row.ID] = next
	return next, nil
}

func (s *EvolutionStore) ResolveGoalTarget(ctx context.Context, goalID, spaceID string, expectedRevision int64, target EvolvableTarget, scope string) (EvolutionGoal, error) {
	if s == nil {
		return EvolutionGoal{}, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return EvolutionGoal{}, err
	}
	goalID = strings.TrimSpace(goalID)
	spaceID = strings.TrimSpace(spaceID)
	scope = strings.TrimSpace(scope)
	if goalID == "" || spaceID == "" || scope == "" {
		return EvolutionGoal{}, fmt.Errorf("%w: goal id, space id and scope are required", ErrEvolutionDomain)
	}
	normalized, err := ValidateEvolvableTarget(target)
	if err != nil {
		return EvolutionGoal{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	goal, ok := s.goals[goalID]
	if !ok {
		return EvolutionGoal{}, fmt.Errorf("%w: 目标 %s 不存在", ErrEvolutionDomain, goalID)
	}
	if goal.SpaceID != spaceID {
		return EvolutionGoal{}, fmt.Errorf("%w: goal unavailable in authenticated space", ErrEvolutionDomain)
	}
	if goal.Revision != expectedRevision {
		return goal, fmt.Errorf("%w: 目标 %s 期望版本 %d 实际版本 %d", ErrEvolutionVersion, goalID, expectedRevision, goal.Revision)
	}
	if goal.Status == EvolutionProposed && goal.TargetKind == normalized.Kind && goal.TargetID == normalized.ID && goal.Scope == scope {
		return goal, nil
	}
	resolvable := goal.Status == EvolutionPendingTarget || (goal.Status == EvolutionProposed && strings.TrimSpace(goal.TargetID) == "")
	if !resolvable {
		return goal, fmt.Errorf("%w: 目标 %s 状态 %s 不接受目标解析", ErrEvolutionState, goalID, goal.Status)
	}
	next := goal
	next.TargetKind = normalized.Kind
	next.TargetID = normalized.ID
	next.Scope = scope
	next.Status = EvolutionProposed
	next.Revision = goal.Revision + 1
	next.UpdatedAt = time.Now().UTC()
	if s.db != nil {
		res := s.db.WithContext(ctx).Model(&EvolutionGoalRecord{}).
			Where("id = ? AND space_id = ? AND revision = ?", goal.ID, spaceID, goal.Revision).
			Updates(map[string]any{
				"target_kind": next.TargetKind,
				"target_id":   next.TargetID,
				"scope":       next.Scope,
				"status":      string(next.Status),
				"revision":    next.Revision,
				"updated_at":  next.UpdatedAt,
			})
		if res.Error != nil {
			return goal, fmt.Errorf("evolution: resolve goal %s target: %w", goalID, res.Error)
		}
		if res.RowsAffected != 1 {
			return goal, fmt.Errorf("%w: 目标 %s 数据库版本冲突", ErrEvolutionVersion, goalID)
		}
	}
	s.goals[goal.ID] = next
	return next, nil
}

func nonNilStrings(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func (s *EvolutionStore) RecordTrialTrace(ctx context.Context, trial EvolutionTrialTrace) error {
	return s.RecordTrialAndSearchTrace(ctx, trial, nil)
}

func (s *EvolutionStore) RecordTrialAndSearchTrace(ctx context.Context, trial EvolutionTrialTrace, search *policy.SearchTraceRecord) error {
	if s == nil {
		return fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(trial.ID) == "" {
		trial.ID = strings.TrimSpace(trial.CycleID)
	}
	if strings.TrimSpace(trial.ID) == "" {
		return fmt.Errorf("%w: trial id 不能为空", ErrEvolutionDomain)
	}
	if trial.CreatedAt.IsZero() {
		trial.CreatedAt = time.Now().UTC()
	}
	parentRaw, err := json.Marshal(nonNilStrings(trial.ParentIDs))
	if err != nil {
		return err
	}
	var searchRow *EvolutionSearchTraceRecord
	if search != nil {
		normalized, normErr := normalizeEvolutionSearchTraceRecord(*search)
		if normErr != nil {
			return normErr
		}
		rawSearch, marshalErr := json.Marshal(normalized)
		if marshalErr != nil {
			return marshalErr
		}
		searchRow = &EvolutionSearchTraceRecord{
			RootID:            normalized.RootID,
			GoalID:            normalized.GoalID,
			CandidatePolicyID: normalized.CandidatePolicyID,
			TraceJSON:         string(rawSearch),
			CreatedAt:         normalized.CreatedAt,
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		var searchStore *EvolutionSearchTraceStore
		if searchRow != nil {
			var stErr error
			searchStore, stErr = s.searchTraceStoreLocked()
			if stErr != nil {
				return stErr
			}
			searchStore.mu.Lock()
			defer searchStore.mu.Unlock()
		}
		row := EvolutionTrialRecord{
			ID:               trial.ID,
			GoalID:           trial.GoalID,
			CycleID:          trial.CycleID,
			ProposalID:       trial.ProposalID,
			CandidateID:      trial.CandidateID,
			ParentIDsJSON:    string(parentRaw),
			TargetKind:       trial.TargetKind,
			TargetID:         trial.TargetID,
			ArtifactRef:      trial.ArtifactRef,
			EvaluationDigest: trial.EvaluationDigest,
			HiddenHitRate:    trial.HiddenHitRate,
			HiddenMRR:        trial.HiddenMRR,
			Promoted:         trial.Promoted,
			Approved:         trial.Approved,
			Error:            trial.Error,
			CostMicroUSD:     trial.CostMicroUSD,
			DurationMs:       trial.DurationMs,
			CreatedAt:        trial.CreatedAt,
		}
		if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("evolution: persist trial %s: %w", trial.ID, err)
			}
			if searchRow != nil {
				if err := tx.Create(searchRow).Error; err != nil {
					return fmt.Errorf("evolution: persist search trace %s: %w", searchRow.RootID, err)
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	s.trials = append(s.trials, trial)
	return nil
}

func (s *EvolutionStore) ListTrialTraces(ctx context.Context, spaceID, goalID string, limit, offset int) ([]EvolutionTrialTrace, int, error) {
	if s == nil {
		return nil, 0, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil, 0, fmt.Errorf("%w: space id is required", ErrEvolutionDomain)
	}
	if limit <= 0 {
		limit = 40
	}
	if offset < 0 {
		offset = 0
	}
	trimmedGoal := strings.TrimSpace(goalID)
	s.mu.RLock()
	db := s.db
	s.mu.RUnlock()
	if db != nil {
		ownedGoals := db.WithContext(ctx).Model(&EvolutionGoalRecord{}).Select("id").Where("space_id = ?", spaceID)
		q := db.WithContext(ctx).Model(&EvolutionTrialRecord{}).Where("goal_id IN (?)", ownedGoals)
		if trimmedGoal != "" {
			q = q.Where("goal_id = ?", trimmedGoal)
		}
		var total64 int64
		if err := q.Count(&total64).Error; err != nil {
			return nil, 0, fmt.Errorf("evolution: count trials: %w", err)
		}
		var rows []EvolutionTrialRecord
		if err := q.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
			return nil, 0, fmt.Errorf("evolution: list trials: %w", err)
		}
		out := make([]EvolutionTrialTrace, 0, len(rows))
		for _, r := range rows {
			var parents []string
			if strings.TrimSpace(r.ParentIDsJSON) != "" {
				if err := json.Unmarshal([]byte(r.ParentIDsJSON), &parents); err != nil {
					return nil, 0, fmt.Errorf("evolution: decode trial %s parent ids: %w", r.ID, err)
				}
			}
			out = append(out, EvolutionTrialTrace{
				ID:               r.ID,
				GoalID:           r.GoalID,
				CycleID:          r.CycleID,
				ProposalID:       r.ProposalID,
				CandidateID:      r.CandidateID,
				ParentIDs:        parents,
				TargetKind:       r.TargetKind,
				TargetID:         r.TargetID,
				ArtifactRef:      r.ArtifactRef,
				EvaluationDigest: r.EvaluationDigest,
				HiddenHitRate:    r.HiddenHitRate,
				HiddenMRR:        r.HiddenMRR,
				Promoted:         r.Promoted,
				Approved:         r.Approved,
				Error:            r.Error,
				CostMicroUSD:     r.CostMicroUSD,
				DurationMs:       r.DurationMs,
				CreatedAt:        r.CreatedAt,
			})
		}
		return out, int(total64), nil
	}
	s.mu.RLock()
	filtered := make([]EvolutionTrialTrace, 0, len(s.trials))
	for _, item := range s.trials {
		goal, exists := s.goals[item.GoalID]
		if !exists || goal.SpaceID != spaceID {
			continue
		}
		if trimmedGoal != "" && item.GoalID != trimmedGoal {
			continue
		}
		filtered = append(filtered, item)
	}
	s.mu.RUnlock()
	sort.Slice(filtered, func(i, j int) bool {
		if !filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
		}
		return filtered[i].ID > filtered[j].ID
	})
	total := len(filtered)
	if offset >= total {
		return []EvolutionTrialTrace{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return filtered[offset:end], total, nil
}

func (s *EvolutionStore) searchTraceStoreLocked() (*EvolutionSearchTraceStore, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: 存储为空", ErrEvolutionDomain)
	}
	if s.searchTraces == nil {
		return nil, fmt.Errorf("%w: 搜索轨迹持久化未启用", ErrEvolutionDomain)
	}
	return s.searchTraces, nil
}

func (s *EvolutionStore) RecordSearchTrace(ctx context.Context, record policy.SearchTraceRecord) error {
	s.mu.RLock()
	store, err := s.searchTraceStoreLocked()
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	return store.Append(ctx, record)
}

func (s *EvolutionStore) ListSearchTraces(ctx context.Context, goalID string, limit, offset int) ([]policy.SearchTraceRecord, int, error) {
	s.mu.RLock()
	store, err := s.searchTraceStoreLocked()
	s.mu.RUnlock()
	if err != nil {
		return nil, 0, err
	}
	return store.List(ctx, goalID, limit, offset)
}

func (s *EvolutionStore) GetSearchTrace(ctx context.Context, rootID string) (policy.SearchTraceRecord, error) {
	s.mu.RLock()
	store, err := s.searchTraceStoreLocked()
	s.mu.RUnlock()
	if err != nil {
		return policy.SearchTraceRecord{}, err
	}
	return store.Get(ctx, rootID)
}
