package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/migration"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RSICampaignPhase string

const (
	CampaignPhaseResearch RSICampaignPhase = "research"
	CampaignPhaseBuild    RSICampaignPhase = "build"
	CampaignPhaseEvaluate RSICampaignPhase = "evaluate"
	CampaignPhaseApply    RSICampaignPhase = "apply"
)

type RSICampaignStatus string

const (
	CampaignStatusQueued            RSICampaignStatus = "queued"
	CampaignStatusRunning           RSICampaignStatus = "running"
	CampaignStatusPaused            RSICampaignStatus = "paused"
	CampaignStatusCancelled         RSICampaignStatus = "cancelled"
	CampaignStatusCompleted         RSICampaignStatus = "completed"
	CampaignStatusFailed            RSICampaignStatus = "failed"
	CampaignStatusWaitingApproval   RSICampaignStatus = "waiting_approval"
	CampaignStatusUnknown           RSICampaignStatus = "unknown"
	CampaignStatusAppliedUnverified RSICampaignStatus = "applied_unverified"
)

type RSICampaignRecord struct {
	ID                  string    `gorm:"column:id;primaryKey" json:"id"`
	GoalID              string    `gorm:"column:goal_id;not null;index" json:"goalId"`
	SpaceID             string    `gorm:"column:space_id;not null;index" json:"spaceId"`
	TargetKind          string    `gorm:"column:target_kind;not null" json:"targetKind"`
	TargetID            string    `gorm:"column:target_id;not null" json:"targetId"`
	Objective           string    `gorm:"column:objective;not null" json:"objective"`
	SignalKey           string    `gorm:"column:signal_key;uniqueIndex" json:"signalKey"`
	CompositeScore      float64   `gorm:"column:composite_score;not null" json:"compositeScore"`
	Phase               string    `gorm:"column:phase;not null" json:"phase"`
	Status              string    `gorm:"column:status;not null" json:"status"`
	Attempt             int       `gorm:"column:attempt;not null" json:"attempt"`
	MaxAttempts         int       `gorm:"column:max_attempts;not null" json:"maxAttempts"`
	ConsecutiveFailures int       `gorm:"column:consecutive_failures;not null" json:"consecutiveFailures"`
	LeaseID             string    `gorm:"column:lease_id" json:"leaseId,omitempty"`
	LeaseOwner          string    `gorm:"column:lease_owner" json:"leaseOwner,omitempty"`
	LeaseExpiresAt      time.Time `gorm:"column:lease_expires_at" json:"leaseExpiresAt"`
	CheckpointJSON      string    `gorm:"column:checkpoint_json" json:"checkpointJson,omitempty"`
	LastCandidateID     string    `gorm:"column:last_candidate_id" json:"lastCandidateId,omitempty"`
	LastCycleID         string    `gorm:"column:last_cycle_id" json:"lastCycleId,omitempty"`
	LastError           string    `gorm:"column:last_error" json:"lastError,omitempty"`
	Revision            int64     `gorm:"column:revision;not null" json:"revision"`
	CreatedAt           time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt           time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (RSICampaignRecord) TableName() string {
	return "rsi_campaigns"
}

type RSIOpportunitySignal struct {
	SpaceID     string   `json:"spaceId"`
	OriginType  string   `json:"originType"`
	TargetKind  string   `json:"targetKind"`
	TargetID    string   `json:"targetId"`
	Scope       string   `json:"scope"`
	Objective   string   `json:"objective"`
	SignalRefs  []string `json:"signalRefs"`
	Benefit     float64  `json:"benefit"`
	Risk        float64  `json:"risk"`
	Cost        float64  `json:"cost"`
	MaxAttempts int      `json:"maxAttempts"`
}

type RSICampaignStepOptions struct {
	ForegroundBusy   bool
	BypassAutoEvolve bool
	Payload          map[string]string
	ApprovalID       string
	LeaseDuration    time.Duration
}

type RSICampaignStepResult struct {
	Campaign  RSICampaignRecord `json:"campaign"`
	Cycle     *RSICycleRecord   `json:"cycle,omitempty"`
	Deferred  bool              `json:"deferred,omitempty"`
	DeferCode string            `json:"deferCode,omitempty"`
}

type RSICampaignRunner struct {
	mu             sync.Mutex
	goalMu         sync.Mutex
	db             *gorm.DB
	orch           *rsiOrchestrator
	research       RSICampaignResearchFunc
	verifyBusiness func(context.Context, RSICampaignRecord, RSIApplicationVerification) (string, error)
	activeCancels  map[string]context.CancelFunc
}

func NewRSICampaignRunner(db *gorm.DB, orch *rsiOrchestrator) (*RSICampaignRunner, error) {
	if db != nil {
		if err := migration.ValidateModels(db, &RSICampaignRecord{}); err != nil {
			return nil, fmt.Errorf("rsi campaign: validate table: %w", err)
		}
	}
	return &RSICampaignRunner{db: db, orch: orch, activeCancels: make(map[string]context.CancelFunc)}, nil
}

func (r *RSICampaignRunner) EnqueueGoal(ctx context.Context, goal interaction.EvolutionGoal) (RSICampaignRecord, bool, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: runner or db unavailable")
	}
	if strings.TrimSpace(goal.ID) == "" || strings.TrimSpace(goal.SpaceID) == "" || strings.TrimSpace(goal.Objective) == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: goal id, space and objective are required")
	}
	r.goalMu.Lock()
	defer r.goalMu.Unlock()
	var stored interaction.EvolutionGoalRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", goal.ID, goal.SpaceID).Take(&stored).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: load goal: %w", err)
	}
	var existing RSICampaignRecord
	err := r.db.WithContext(ctx).Where("signal_key = ? AND goal_id = ? AND space_id = ?", "goal:"+stored.ID, stored.ID, stored.SpaceID).Take(&existing).Error
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: lookup goal campaign: %w", err)
	}
	if stored.Status != string(interaction.EvolutionProposed) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: goal status %s cannot be queued", stored.Status)
	}
	if stored.Objective != goal.Objective || stored.TargetKind != goal.TargetKind || stored.TargetID != goal.TargetID {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: goal no longer matches persisted record")
	}
	now := time.Now().UTC()
	rec := RSICampaignRecord{
		ID: "cmp-" + uuid.NewString()[:12], GoalID: stored.ID, SpaceID: stored.SpaceID,
		TargetKind: stored.TargetKind, TargetID: stored.TargetID, Objective: stored.Objective,
		SignalKey: "goal:" + stored.ID, Phase: string(CampaignPhaseResearch), Status: string(CampaignStatusQueued),
		MaxAttempts: 5, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	result := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "signal_key"}}, DoNothing: true}).Create(&rec)
	if result.Error != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: queue goal: %w", result.Error)
	}
	if result.RowsAffected == 1 {
		return rec, true, nil
	}
	if err := r.db.WithContext(ctx).Where("signal_key = ? AND goal_id = ? AND space_id = ?", rec.SignalKey, stored.ID, stored.SpaceID).Take(&rec).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: load existing goal campaign: %w", err)
	}
	return rec, false, nil
}

func (r *RSICampaignRunner) EnqueueOpportunitySignal(ctx context.Context, sig RSIOpportunitySignal) (RSICampaignRecord, bool, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: runner or db unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSICampaignRecord{}, false, err
	}
	spaceID := strings.TrimSpace(sig.SpaceID)
	if spaceID == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: authenticated space is required")
	}
	scope := strings.TrimSpace(sig.Scope)
	if scope == "" {
		scope = "space:" + spaceID
	}
	objective := strings.TrimSpace(sig.Objective)
	if objective == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: objective is required")
	}
	signalKey := interaction.EvolutionGoalDedupeKey(fmt.Sprintf("%d:%s%s", len(spaceID), spaceID, scope), objective, sig.SignalRefs)

	var existing RSICampaignRecord
	err := r.db.WithContext(ctx).Where("signal_key = ?", signalKey).Take(&existing).Error
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: lookup signal: %w", err)
	}

	scored, err := interaction.EvolutionCompositeScore(interaction.EvolutionGoalMetrics{
		Benefit: sig.Benefit,
		Risk:    sig.Risk,
		Cost:    sig.Cost,
	}, interaction.EvolutionWeightConfig{Benefit: 0.6, Risk: 0.25, Cost: 0.15})
	if err != nil {
		return RSICampaignRecord{}, false, err
	}

	targetKind := strings.TrimSpace(sig.TargetKind)
	if targetKind == "" {
		targetKind = interaction.EvolutionTargetKindStrategy
	}
	targetID := strings.TrimSpace(sig.TargetID)
	if targetID == "" {
		targetID = rsiProviderDefault
	}
	originType := strings.TrimSpace(sig.OriginType)
	if originType == "" {
		originType = "multi_signal"
	}
	goal, _, err := r.orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
		OriginType:      originType,
		SpaceID:         spaceID,
		SourceRequestID: "signal:" + signalKey,
		TargetKind:      targetKind,
		TargetID:        targetID,
		Objective:       objective,
		Scope:           scope,
		EvidenceRefs:    sig.SignalRefs,
	})
	if err != nil {
		return RSICampaignRecord{}, false, err
	}
	maxAttempts := sig.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	now := time.Now().UTC()
	rec := RSICampaignRecord{
		ID:             "cmp-" + uuid.NewString()[:12],
		GoalID:         goal.ID,
		SpaceID:        goal.SpaceID,
		TargetKind:     targetKind,
		TargetID:       targetID,
		Objective:      objective,
		SignalKey:      signalKey,
		CompositeScore: scored.Composite,
		Phase:          string(CampaignPhaseResearch),
		Status:         string(CampaignStatusQueued),
		Attempt:        0,
		MaxAttempts:    maxAttempts,
		Revision:       1,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := r.db.WithContext(ctx).Create(&rec).Error; err != nil {
		return RSICampaignRecord{}, false, fmt.Errorf("rsi campaign: create record: %w", err)
	}
	return rec, true, nil
}

func (r *RSICampaignRunner) RecoverExpiredLeases(ctx context.Context, now time.Time) (int, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("rsi campaign: runner or db unavailable")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("status = ? AND lease_expires_at <= ?", string(CampaignStatusRunning), now).
		Updates(map[string]any{
			"status":     string(CampaignStatusUnknown),
			"lease_id":   "",
			"revision":   gorm.Expr("revision + 1"),
			"updated_at": now,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("rsi campaign: recover leases: %w", res.Error)
	}
	return int(res.RowsAffected), nil
}

func (r *RSICampaignRunner) ListCampaigns(ctx context.Context, spaceID string, limit, offset int) ([]RSICampaignRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("rsi campaign: db unavailable")
	}
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return nil, 0, errors.New("rsi campaign: authenticated space is required")
	}
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, fmt.Errorf("rsi campaign: invalid pagination limit=%d offset=%d", limit, offset)
	}
	var total int64
	if err := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).Where("space_id = ?", spaceID).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("rsi campaign: count campaigns: %w", err)
	}
	items := []RSICampaignRecord{}
	if err := r.db.WithContext(ctx).Where("space_id = ?", spaceID).Order("created_at DESC, id ASC").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("rsi campaign: list campaigns: %w", err)
	}
	return items, total, nil
}

func (r *RSICampaignRunner) ListQueuedCampaigns(ctx context.Context, limit int) ([]RSICampaignRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("rsi campaign: db unavailable")
	}
	if limit < 1 || limit > maxEvolutionSchedulerBatch {
		return nil, fmt.Errorf("rsi campaign: invalid queued limit=%d", limit)
	}
	items := []RSICampaignRecord{}
	query := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("(rsi_campaigns.status = ? OR (rsi_campaigns.status = ? AND rsi_campaigns.phase = ?))", string(CampaignStatusQueued), string(CampaignStatusAppliedUnverified), string(CampaignPhaseApply)).
		Where("EXISTS (SELECT 1 FROM rsi_evolution_goals WHERE rsi_evolution_goals.id = rsi_campaigns.goal_id AND rsi_evolution_goals.space_id = rsi_campaigns.space_id AND rsi_evolution_goals.status = ?)", string(interaction.EvolutionProposed))
	if r.research == nil {
		query = query.Where("rsi_campaigns.phase NOT IN ?", []string{string(CampaignPhaseResearch), string(CampaignPhaseBuild), string(CampaignPhaseEvaluate)})
	}
	if r.verifyBusiness == nil {
		query = query.Where("rsi_campaigns.phase <> ?", string(CampaignPhaseApply))
	}
	scan := limit * 4
	if scan > maxEvolutionSchedulerBatch {
		scan = maxEvolutionSchedulerBatch
	}
	if err := query.
		Order("CASE WHEN rsi_campaigns.status = 'applied_unverified' THEN 0 ELSE 1 END, rsi_campaigns.composite_score DESC, rsi_campaigns.created_at ASC, rsi_campaigns.id ASC").
		Limit(scan).
		Find(&items).Error; err != nil {
		return nil, fmt.Errorf("rsi campaign: list queued campaigns: %w", err)
	}
	return fairRoundRobinBySpace(items, limit), nil
}

// fairRoundRobinBySpace interleaves queued campaigns across spaces so a busy
// space cannot starve others within one scheduling batch. Per-space ordering by
// creation time is preserved; no space contributes more than ceil(limit/spaces)
// entries in a single batch.
func fairRoundRobinBySpace(items []RSICampaignRecord, limit int) []RSICampaignRecord {
	if len(items) == 0 {
		return items
	}
	bySpace := map[string][]RSICampaignRecord{}
	order := []string{}
	for _, item := range items {
		if _, ok := bySpace[item.SpaceID]; !ok {
			order = append(order, item.SpaceID)
		}
		bySpace[item.SpaceID] = append(bySpace[item.SpaceID], item)
	}
	fair := make([]RSICampaignRecord, 0, limit)
	for len(fair) < limit {
		added := 0
		for _, space := range order {
			if len(fair) >= limit {
				break
			}
			group := bySpace[space]
			if len(group) == 0 {
				continue
			}
			fair = append(fair, group[0])
			bySpace[space] = group[1:]
			added++
		}
		if added == 0 {
			break
		}
	}
	return fair
}

// reconcileApprovalOutcome moves a waiting_approval campaign forward after the
// linked promotion approval was applied or failed. Missing campaigns are not an
// error because cycles can run outside campaign context.
func (r *RSICampaignRunner) reconcileApprovalOutcome(ctx context.Context, spaceID, candidateID, status, lastError string) (bool, error) {
	if r == nil || r.db == nil {
		return false, errors.New("rsi campaign: db unavailable")
	}
	var rec RSICampaignRecord
	err := r.db.WithContext(ctx).
		Where("status = ? AND space_id = ? AND last_candidate_id = ?", string(CampaignStatusWaitingApproval), spaceID, candidateID).
		Take(&rec).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("rsi campaign: load waiting campaign: %w", err)
	}
	checkpoint := map[string]any{}
	if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
		return false, fmt.Errorf("rsi campaign: decode approval checkpoint: %w", err)
	}
	if checkpoint == nil {
		return false, errors.New("rsi campaign: approval checkpoint is null")
	}
	outcome := map[string]any{
		"status":      status,
		"candidateId": candidateID,
		"at":          time.Now().UTC().Format(time.RFC3339),
	}
	if strings.TrimSpace(lastError) != "" {
		outcome["error"] = lastError
	}
	checkpoint["approvalOutcome"] = outcome
	cpBytes, err := json.Marshal(checkpoint)
	if err != nil {
		return false, fmt.Errorf("rsi campaign: encode approval outcome: %w", err)
	}
	updates := map[string]any{
		"phase":           string(CampaignPhaseApply),
		"status":          status,
		"lease_id":        "",
		"last_error":      lastError,
		"checkpoint_json": string(cpBytes),
		"revision":        rec.Revision + 1,
		"updated_at":      time.Now().UTC(),
	}
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ?", rec.ID, rec.Revision).
		Updates(updates)
	if res.Error != nil {
		return false, fmt.Errorf("rsi campaign: persist approval outcome: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return false, fmt.Errorf("rsi campaign: approval outcome revision conflict for %s", rec.ID)
	}
	return true, nil
}

func (r *RSICampaignRunner) controlGoalCampaigns(ctx context.Context, goalID, spaceID, action string) ([]RSICampaignRecord, error) {
	var campaigns []RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("goal_id = ? AND space_id = ?", goalID, spaceID).Order("id ASC").Find(&campaigns).Error; err != nil {
		return nil, fmt.Errorf("rsi campaign: list goal campaigns: %w", err)
	}
	for index, campaign := range campaigns {
		switch campaign.Status {
		case string(CampaignStatusCompleted), string(CampaignStatusFailed), string(CampaignStatusCancelled):
			continue
		case string(CampaignStatusUnknown), string(CampaignStatusAppliedUnverified):
			return campaigns, fmt.Errorf("rsi campaign: goal campaign %s requires reconciliation: status=%s", campaign.ID, campaign.Status)
		case string(CampaignStatusWaitingApproval):
			if action != "cancel" {
				return campaigns, fmt.Errorf("rsi campaign: goal campaign %s is waiting for approval", campaign.ID)
			}
		case string(CampaignStatusQueued):
			if action == "resume" {
				continue
			}
		case string(CampaignStatusPaused):
			if action == "pause" {
				continue
			}
		case string(CampaignStatusRunning):
		default:
			return campaigns, fmt.Errorf("rsi campaign: unsupported goal campaign status %s", campaign.Status)
		}
		updated, err := r.ControlCampaign(ctx, campaign.ID, spaceID, action)
		if err != nil {
			return campaigns, fmt.Errorf("rsi campaign: control goal campaign %s: %w", campaign.ID, err)
		}
		campaigns[index] = updated
		if updated.Status == string(CampaignStatusUnknown) {
			return campaigns, fmt.Errorf("rsi campaign: goal campaign %s execution outcome is unknown", campaign.ID)
		}
	}
	return campaigns, nil
}

func (r *RSICampaignRunner) ControlCampaign(ctx context.Context, campaignID, spaceID, action string) (RSICampaignRecord, error) {
	if r == nil || r.db == nil {
		return RSICampaignRecord{}, errors.New("rsi campaign: db unavailable")
	}
	if strings.TrimSpace(spaceID) == "" {
		return RSICampaignRecord{}, errors.New("rsi campaign: authenticated space is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var rec RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", campaignID, spaceID).Take(&rec).Error; err != nil {
		return RSICampaignRecord{}, err
	}
	nextStatus := rec.Status
	retryResetCounters := false
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "pause":
		if rec.Status == string(CampaignStatusRunning) {
			nextStatus = string(CampaignStatusUnknown)
		} else if rec.Status == string(CampaignStatusQueued) {
			nextStatus = string(CampaignStatusPaused)
		} else {
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot pause status %s", rec.Status)
		}
	case "cancel":
		if rec.Status == string(CampaignStatusCompleted) || rec.Status == string(CampaignStatusFailed) || rec.Status == string(CampaignStatusCancelled) {
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot cancel status %s", rec.Status)
		}
		if rec.Status == string(CampaignStatusWaitingApproval) {
			return r.cancelWaitingApproval(ctx, rec)
		}
		if rec.Status == string(CampaignStatusQueued) || rec.Status == string(CampaignStatusPaused) {
			nextStatus = string(CampaignStatusCancelled)
		} else {
			nextStatus = string(CampaignStatusUnknown)
		}
	case "resume":
		if rec.Status == string(CampaignStatusPaused) {
			nextStatus = string(CampaignStatusQueued)
		} else {
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot resume status %s", rec.Status)
		}
	case "retry":
		switch rec.Status {
		case string(CampaignStatusQueued):
			if nextStatus == string(CampaignStatusUnknown) || nextStatus == string(CampaignStatusCancelled) || nextStatus == string(CampaignStatusPaused) {
		if r.activeCancels != nil {
			if cancel, ok := r.activeCancels[rec.ID]; ok && cancel != nil {
				cancel()
			}
		}
	}
	return rec, nil
		case string(CampaignStatusFailed), string(CampaignStatusUnknown):
			nextStatus = string(CampaignStatusQueued)
			retryResetCounters = true
		default:
			return RSICampaignRecord{}, fmt.Errorf("rsi campaign: cannot retry status %s", rec.Status)
		}
	default:
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: unsupported control action %q", action)
	}
	now := time.Now().UTC()
	updates := map[string]any{"status": nextStatus, "revision": rec.Revision + 1, "updated_at": now}
	if retryResetCounters {
		updates["attempt"] = 0
		updates["consecutive_failures"] = 0
		updates["lease_id"] = ""
		updates["lease_owner"] = ""
		updates["last_error"] = ""
	}
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ?", rec.ID, rec.Revision).
		Updates(updates)
	if res.Error != nil {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: control cas failed: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return RSICampaignRecord{}, errors.New("rsi campaign: control cas conflict")
	}
	rec.Status = nextStatus
	rec.Revision++
	rec.UpdatedAt = now
	if retryResetCounters {
		rec.Attempt = 0
		rec.ConsecutiveFailures = 0
		rec.LeaseID = ""
		rec.LeaseOwner = ""
		rec.LastError = ""
	}
	if nextStatus == string(CampaignStatusUnknown) || nextStatus == string(CampaignStatusCancelled) || nextStatus == string(CampaignStatusPaused) {
		if r.activeCancels != nil {
			if cancel, ok := r.activeCancels[rec.ID]; ok && cancel != nil {
				cancel()
			}
		}
	}
	return rec, nil
}

func (r *RSICampaignRunner) cancelWaitingApproval(ctx context.Context, rec RSICampaignRecord) (RSICampaignRecord, error) {
	if r.orch == nil || r.orch.db != r.db {
		return RSICampaignRecord{}, errors.New("rsi campaign: approval and campaign must share the same database")
	}
	var checkpoint struct {
		ApprovalID string `json:"approvalId"`
	}
	if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: decode approval checkpoint: %w", err)
	}
	if strings.TrimSpace(checkpoint.ApprovalID) == "" || strings.TrimSpace(rec.LastCandidateID) == "" {
		return RSICampaignRecord{}, errors.New("rsi campaign: approval checkpoint or candidate is missing")
	}
	r.orch.mu.Lock()
	defer r.orch.mu.Unlock()
	now := time.Now().UTC()
	var approval RSIApprovalRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND space_id = ? AND action = ? AND target = ?", checkpoint.ApprovalID, rec.SpaceID, "evolution.promote", rec.LastCandidateID).Take(&approval).Error; err != nil {
			return fmt.Errorf("rsi campaign: load linked approval: %w", err)
		}
		if approval.Consumed || approval.PromotionState != "ready" || (approval.Status != "pending" && approval.Status != "approved") {
			return fmt.Errorf("rsi campaign: approval cannot be revoked: status=%s consumed=%t promotionState=%s promotionError=%s", approval.Status, approval.Consumed, approval.PromotionState, approval.PromotionError)
		}
		result := tx.Model(&RSIApprovalRecord{}).Where("id = ? AND space_id = ? AND status = ? AND consumed = ? AND promotion_state = ?", approval.ID, rec.SpaceID, approval.Status, false, "ready").Updates(map[string]any{"status": "cancelled", "updated_at": now})
		if result.Error != nil {
			return fmt.Errorf("rsi campaign: revoke approval: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return errors.New("rsi campaign: approval changed during cancellation")
		}
		result = tx.Model(&RSICampaignRecord{}).Where("id = ? AND space_id = ? AND status = ? AND revision = ?", rec.ID, rec.SpaceID, string(CampaignStatusWaitingApproval), rec.Revision).Updates(map[string]any{"status": string(CampaignStatusCancelled), "revision": rec.Revision + 1, "updated_at": now})
		if result.Error != nil {
			return fmt.Errorf("rsi campaign: cancel awaiting campaign: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return errors.New("rsi campaign: campaign changed during cancellation")
		}
		return nil
	})
	if err != nil {
		return RSICampaignRecord{}, err
	}
	approval.Status = "cancelled"
	approval.UpdatedAt = now
	if r.orch.memApprovals != nil {
		r.orch.memApprovals[approval.ID] = approval
	}
	rec.Status = string(CampaignStatusCancelled)
	rec.Revision++
	rec.UpdatedAt = now
	return rec, nil
}

func campaignSteppable(rec RSICampaignRecord) bool {
	return rec.Status == string(CampaignStatusQueued) ||
		(rec.Status == string(CampaignStatusAppliedUnverified) && rec.Phase == string(CampaignPhaseApply))
}

func campaignSteppableStatuses(rec RSICampaignRecord) []string {
	if rec.Status == string(CampaignStatusAppliedUnverified) && rec.Phase == string(CampaignPhaseApply) {
		return []string{string(CampaignStatusQueued), string(CampaignStatusAppliedUnverified)}
	}
	return []string{string(CampaignStatusQueued)}
}

const rsiNextRoundHistoryLimit = 50

// applyNextRoundPlan enriches a build/evaluate checkpoint with the planner's
// next-round decision and propagates the selected candidate IDs into the cycle
// payload so the decision is actually carried by the produced candidate.
func (r *RSICampaignRunner) applyNextRoundPlan(ctx context.Context, rec RSICampaignRecord, checkpoint map[string]any, payload map[string]string) {
	if r == nil || r.orch == nil || len(rec.GoalID) == 0 {
		return
	}
	plan, err := r.orch.PlanNextRoundCandidates(ctx, rec.GoalID, rsiNextRoundHistoryLimit)
	if err != nil {
		checkpoint["nextRoundPlanError"] = err.Error()
		return
	}
	checkpoint["nextRoundPlan"] = plan
	if len(plan.CandidateIDs) > 0 {
		payload["nextRoundCandidateIds"] = strings.Join(plan.CandidateIDs, ",")
	}
	if plan.Decision.Digest != "" {
		payload["nextRoundDecisionDigest"] = plan.Decision.Digest
	}
	if plan.Decision.StopReason != "" {
		payload["nextRoundStopReason"] = plan.Decision.StopReason
	}
}

func (r *RSICampaignRunner) StepCampaign(ctx context.Context, campaignID, spaceID string, opts RSICampaignStepOptions) (RSICampaignStepResult, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignStepResult{}, errors.New("rsi campaign: runner unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSICampaignStepResult{}, err
	}
	if strings.TrimSpace(spaceID) == "" {
		return RSICampaignStepResult{}, errors.New("rsi campaign: authenticated space is required")
	}
	var rec RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", campaignID, spaceID).Take(&rec).Error; err != nil {
		return RSICampaignStepResult{}, err
	}
	if !opts.BypassAutoEvolve && !r.orch.IsAutoEvolveEnabled() {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "auto_evolve_disabled"}, nil
	}
	if opts.ForegroundBusy {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "foreground_priority_yield"}, nil
	}
	if strings.TrimSpace(rec.GoalID) != "" {
		var goal interaction.EvolutionGoalRecord
		if err := r.db.WithContext(ctx).Where("id = ? AND space_id = ?", rec.GoalID, rec.SpaceID).Take(&goal).Error; err != nil {
			return RSICampaignStepResult{Campaign: rec}, fmt.Errorf("rsi campaign: load owning goal: %w", err)
		}
		if goal.Status != string(interaction.EvolutionProposed) {
			return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "goal_status_" + goal.Status}, nil
		}
	}
	if !campaignSteppable(rec) {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "status_" + rec.Status}, nil
	}
	if r.research == nil && (rec.Phase == string(CampaignPhaseResearch) || rec.Phase == string(CampaignPhaseBuild) || rec.Phase == string(CampaignPhaseEvaluate)) {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "research_executor_unavailable"}, nil
	}
	if rec.Phase == string(CampaignPhaseApply) && r.verifyBusiness == nil {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "business_verifier_unavailable"}, nil
	}
	if rec.Attempt >= rec.MaxAttempts || rec.ConsecutiveFailures >= 3 {
		previousStatus := rec.Status
		rec.Status = string(CampaignStatusFailed)
		if previousStatus == string(CampaignStatusAppliedUnverified) {
			rec.Status = string(CampaignStatusUnknown)
		}
		rec.LastError = "budget or consecutive failure limit exhausted"
		rec.Revision++
		res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
			Where("id = ? AND revision = ? AND status = ?", rec.ID, rec.Revision-1, previousStatus).
			Updates(map[string]any{"status": rec.Status, "last_error": rec.LastError, "revision": rec.Revision, "updated_at": time.Now().UTC()})
		if res.Error != nil {
			return RSICampaignStepResult{}, fmt.Errorf("rsi campaign: persist exhausted budget: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return RSICampaignStepResult{}, errors.New("rsi campaign: exhausted budget cas conflict")
		}
		return RSICampaignStepResult{Campaign: rec}, errors.New(rec.LastError)
	}

	leaseDur := opts.LeaseDuration
	if leaseDur <= 0 {
		leaseDur = 2 * time.Minute
	}
	now := time.Now().UTC()
	leaseID := "lease-" + uuid.NewString()[:12]
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ? AND status IN ?", rec.ID, rec.Revision, campaignSteppableStatuses(rec)).
		Updates(map[string]any{
			"status":           string(CampaignStatusRunning),
			"lease_id":         leaseID,
			"lease_owner":      "continuity-worker",
			"lease_expires_at": now.Add(leaseDur),
			"attempt":          rec.Attempt + 1,
			"revision":         rec.Revision + 1,
			"updated_at":       now,
		})
	if res.Error != nil {
		return RSICampaignStepResult{}, res.Error
	}
	if res.RowsAffected != 1 {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "lease_conflict"}, nil
	}
	rec.Status = string(CampaignStatusRunning)
	rec.LeaseID = leaseID
	rec.Attempt++
	rec.Revision++

	stepCtx, stepCancel := context.WithCancel(ctx)
	r.mu.Lock()
	if r.activeCancels == nil {
		r.activeCancels = make(map[string]context.CancelFunc)
	}
	r.activeCancels[rec.ID] = stepCancel
	r.mu.Unlock()
	defer func() {
		stepCancel()
		r.mu.Lock()
		delete(r.activeCancels, rec.ID)
		r.mu.Unlock()
	}()

	checkpoint := map[string]any{}
	if strings.TrimSpace(rec.CheckpointJSON) != "" {
		if err := json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint); err != nil {
			decodeErr := fmt.Errorf("rsi campaign: decode checkpoint: %w", err)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = decodeErr.Error()
			rec.ConsecutiveFailures++
			rec.LeaseID = ""
			rec.Revision++
			rec.UpdatedAt = time.Now().UTC()
			finishCtx, cancel := context.WithTimeout(context.WithoutCancel(stepCtx), 2*time.Second)
			defer cancel()
			return RSICampaignStepResult{Campaign: rec}, errors.Join(decodeErr, r.finishStep(finishCtx, rec, leaseID))
		}
	}

	var phaseErr error
	switch RSICampaignPhase(rec.Phase) {
	case CampaignPhaseResearch:
		research, researchErr := r.research(stepCtx, rec)
		if researchErr == nil {
			researchErr = stepCtx.Err()
		}
		if researchErr != nil {
			phaseErr = fmt.Errorf("rsi campaign: research: %w", researchErr)
			rec.Status = string(CampaignStatusUnknown)
			rec.ConsecutiveFailures++
			rec.LastError = phaseErr.Error()
			break
		}
		if researchErr = validateResearchResult(rec, research); researchErr != nil {
			phaseErr = fmt.Errorf("rsi campaign: validate research result: %w", researchErr)
			rec.Status = string(CampaignStatusUnknown)
			rec.ConsecutiveFailures++
			rec.LastError = phaseErr.Error()
			break
		}
		rec.ConsecutiveFailures = 0
		rec.LastError = ""
		checkpoint["research"] = research
		rec.Phase = string(CampaignPhaseBuild)
		rec.Status = string(CampaignStatusQueued)
	case CampaignPhaseBuild, CampaignPhaseEvaluate:
		var research RSICampaignResearchResult
		rawResearch, marshalErr := json.Marshal(checkpoint["research"])
		if marshalErr != nil {
			phaseErr = fmt.Errorf("rsi campaign: encode research checkpoint: %w", marshalErr)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		if err := json.Unmarshal(rawResearch, &research); err != nil {
			phaseErr = fmt.Errorf("rsi campaign: decode research checkpoint: %w", err)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		if err := validateResearchResult(rec, research); err != nil {
			phaseErr = fmt.Errorf("rsi campaign: validate research checkpoint: %w", err)
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		payload := make(map[string]string, len(research.Payload)+len(opts.Payload))
		for key, value := range research.Payload {
			payload[key] = value
		}
		for key, value := range opts.Payload {
			payload[key] = value
		}
		r.applyNextRoundPlan(stepCtx, rec, checkpoint, payload)
		cycleReq := RSIEvolutionCycleRequest{
			TargetKind: rec.TargetKind,
			TargetID:   rec.TargetID,
			Objective:  rec.Objective,
			Source:     "continuity-campaign",
			Explicit:   true,
			SpaceID:    rec.SpaceID,
			GoalID:     rec.GoalID,
			ApproverID: "continuity-worker",
			ApprovalID: opts.ApprovalID,
			Payload:    payload,
			Notes:      research.Summary,
		}
		cycleRec, cycleErr := r.orch.RunEvolutionCycle(stepCtx, cycleReq)
		if cycleErr != nil {
			rec.ConsecutiveFailures++
			rec.LastError = cycleErr.Error()
			rec.Status = string(CampaignStatusUnknown)
		} else {
			rec.ConsecutiveFailures = 0
			rec.LastError = ""
			rec.LastCandidateID = cycleRec.CandidateID
			rec.LastCycleID = cycleRec.CycleID
			rec.Phase = string(CampaignPhaseApply)
			if cycleRec.Promoted {
				rec.Phase = string(CampaignPhaseApply)
				rec.Status = string(CampaignStatusAppliedUnverified)
			} else if cycleRec.WaitingApproval && cycleRec.ApprovalID != "" {
				checkpoint["approvalId"] = cycleRec.ApprovalID
				rec.Status = string(CampaignStatusWaitingApproval)
			} else {
				rec.Status = string(CampaignStatusUnknown)
				rec.LastError = "rsi campaign: cycle did not produce a promotion or pending approval"
			}
		}
		cpBytes, marshalErr := json.Marshal(checkpoint)
		if marshalErr != nil {
			return RSICampaignStepResult{Campaign: rec, Cycle: &cycleRec}, errors.Join(cycleErr, fmt.Errorf("rsi campaign: encode checkpoint: %w", marshalErr))
		}
		rec.CheckpointJSON = string(cpBytes)
		rec.LeaseID = ""
		rec.Revision++
		rec.UpdatedAt = time.Now().UTC()
		finishCtx := stepCtx
		if stepCtx.Err() != nil {
			var finishCancel context.CancelFunc
			finishCtx, finishCancel = context.WithTimeout(context.WithoutCancel(stepCtx), 2*time.Second)
			defer finishCancel()
		}
		if persistErr := r.finishStep(finishCtx, rec, leaseID); persistErr != nil {
			return RSICampaignStepResult{Campaign: rec, Cycle: &cycleRec}, errors.Join(cycleErr, persistErr)
		}
		return RSICampaignStepResult{Campaign: rec, Cycle: &cycleRec}, cycleErr
	case CampaignPhaseApply:
		verification, verifyErr := r.orch.VerifyCampaignApplication(stepCtx, rec)
		if verifyErr != nil {
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = fmt.Errorf("rsi campaign: application verification error: %w", verifyErr)
			rec.LastError = phaseErr.Error()
			break
		}
		if !verification.Verified {
			phaseErr = fmt.Errorf("rsi campaign: application unverified: %s; rollback requires reconciliation", verification.Reason)
			checkpoint["applicationVerification"] = map[string]any{
				"verified":   false,
				"reason":     verification.Reason,
				"rolledBack": false,
			}
			rec.Status = string(CampaignStatusUnknown)
			rec.LastError = phaseErr.Error()
			break
		}
		receipt, err := r.verifyBusiness(stepCtx, rec, verification)
		if err != nil {
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = fmt.Errorf("rsi campaign: verify business binding: %w", err)
			rec.LastError = phaseErr.Error()
			break
		}
		if strings.TrimSpace(receipt) == "" {
			rec.Status = string(CampaignStatusUnknown)
			phaseErr = errors.New("rsi campaign: verified business receipt is missing")
			rec.LastError = phaseErr.Error()
			break
		}
		checkpoint["applicationVerification"] = map[string]any{
			"verified":        true,
			"businessReceipt": receipt,
			"championVersion": verification.ChampionVersion,
			"verifiedAt":      time.Now().UTC().Format(time.RFC3339),
		}
		rec.Status = string(CampaignStatusCompleted)
	default:
		return RSICampaignStepResult{Campaign: rec}, fmt.Errorf("rsi campaign: unsupported phase %q", rec.Phase)
	}

	cpBytes, err := json.Marshal(checkpoint)
	if err != nil {
		return RSICampaignStepResult{Campaign: rec}, errors.Join(phaseErr, fmt.Errorf("rsi campaign: encode checkpoint: %w", err))
	}
	rec.CheckpointJSON = string(cpBytes)
	rec.LeaseID = ""
	rec.Revision++
	rec.UpdatedAt = time.Now().UTC()
	finishCtx := stepCtx
	if stepCtx.Err() != nil {
		var cancel context.CancelFunc
		finishCtx, cancel = context.WithTimeout(context.WithoutCancel(stepCtx), 2*time.Second)
		defer cancel()
	}
	if err := r.finishStep(finishCtx, rec, leaseID); err != nil {
		return RSICampaignStepResult{}, errors.Join(phaseErr, err)
	}
	return RSICampaignStepResult{Campaign: rec}, phaseErr
}

func (r *RSICampaignRunner) finishStep(ctx context.Context, rec RSICampaignRecord, leaseID string) error {
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND status = ? AND lease_id = ? AND revision = ? AND lease_expires_at > ?", rec.ID, string(CampaignStatusRunning), leaseID, rec.Revision-1, time.Now().UTC()).
		Updates(map[string]any{"phase": rec.Phase, "status": rec.Status, "consecutive_failures": rec.ConsecutiveFailures, "last_error": rec.LastError, "last_candidate_id": rec.LastCandidateID, "last_cycle_id": rec.LastCycleID, "checkpoint_json": rec.CheckpointJSON, "lease_id": "", "revision": rec.Revision, "updated_at": rec.UpdatedAt})
	if res.Error != nil {
		return fmt.Errorf("rsi campaign: persist step: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return errors.New("rsi campaign: step lease or revision changed")
	}
	return nil
}
