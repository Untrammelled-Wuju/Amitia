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
	"gorm.io/gorm"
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
	CampaignStatusQueued    RSICampaignStatus = "queued"
	CampaignStatusRunning   RSICampaignStatus = "running"
	CampaignStatusPaused    RSICampaignStatus = "paused"
	CampaignStatusCancelled RSICampaignStatus = "cancelled"
	CampaignStatusCompleted RSICampaignStatus = "completed"
	CampaignStatusFailed    RSICampaignStatus = "failed"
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
	SpaceID    string   `json:"spaceId"`
	OriginType string   `json:"originType"`
	TargetKind string   `json:"targetKind"`
	TargetID   string   `json:"targetId"`
	Scope      string   `json:"scope"`
	Objective  string   `json:"objective"`
	SignalRefs []string `json:"signalRefs"`
	Benefit    float64  `json:"benefit"`
	Risk       float64  `json:"risk"`
	Cost       float64  `json:"cost"`
	MaxAttempts int     `json:"maxAttempts"`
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
	mu   sync.Mutex
	db   *gorm.DB
	orch *rsiOrchestrator
}

func NewRSICampaignRunner(db *gorm.DB, orch *rsiOrchestrator) (*RSICampaignRunner, error) {
	if db != nil {
		if err := db.AutoMigrate(&RSICampaignRecord{}); err != nil {
			return nil, fmt.Errorf("rsi campaign: migrate table: %w", err)
		}
	}
	return &RSICampaignRunner{db: db, orch: orch}, nil
}

func (r *RSICampaignRunner) EnqueueOpportunitySignal(ctx context.Context, sig RSIOpportunitySignal) (RSICampaignRecord, bool, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: runner or db unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSICampaignRecord{}, false, err
	}
	scope := strings.TrimSpace(sig.Scope)
	if scope == "" {
		scope = "space:" + strings.TrimSpace(sig.SpaceID)
	}
	objective := strings.TrimSpace(sig.Objective)
	if objective == "" {
		return RSICampaignRecord{}, false, errors.New("rsi campaign: objective is required")
	}
	signalKey := interaction.EvolutionGoalDedupeKey(scope, objective, sig.SignalRefs)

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
		SpaceID:         strings.TrimSpace(sig.SpaceID),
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
			"status":     string(CampaignStatusQueued),
			"lease_id":   "",
			"updated_at": now,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("rsi campaign: recover leases: %w", res.Error)
	}
	return int(res.RowsAffected), nil
}

func (r *RSICampaignRunner) ControlCampaign(ctx context.Context, campaignID, action string) (RSICampaignRecord, error) {
	if r == nil || r.db == nil {
		return RSICampaignRecord{}, errors.New("rsi campaign: db unavailable")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var rec RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("id = ?", campaignID).Take(&rec).Error; err != nil {
		return RSICampaignRecord{}, err
	}
	nextStatus := rec.Status
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "pause":
		nextStatus = string(CampaignStatusPaused)
	case "cancel":
		nextStatus = string(CampaignStatusCancelled)
	case "resume":
		if rec.Status == string(CampaignStatusPaused) {
			nextStatus = string(CampaignStatusQueued)
		}
	default:
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: unsupported control action %q", action)
	}
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ?", rec.ID, rec.Revision).
		Updates(map[string]any{"status": nextStatus, "revision": rec.Revision + 1, "updated_at": now})
	if res.Error != nil || res.RowsAffected != 1 {
		return RSICampaignRecord{}, fmt.Errorf("rsi campaign: control cas failed: %v", res.Error)
	}
	rec.Status = nextStatus
	rec.Revision++
	rec.UpdatedAt = now
	return rec, nil
}

func (r *RSICampaignRunner) StepCampaign(ctx context.Context, campaignID string, opts RSICampaignStepOptions) (RSICampaignStepResult, error) {
	if r == nil || r.orch == nil || r.db == nil {
		return RSICampaignStepResult{}, errors.New("rsi campaign: runner unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSICampaignStepResult{}, err
	}
	var rec RSICampaignRecord
	if err := r.db.WithContext(ctx).Where("id = ?", campaignID).Take(&rec).Error; err != nil {
		return RSICampaignStepResult{}, err
	}
	if !opts.BypassAutoEvolve && !r.orch.IsAutoEvolveEnabled() {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "auto_evolve_disabled"}, nil
	}
	if opts.ForegroundBusy {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "foreground_priority_yield"}, nil
	}
	if rec.Status == string(CampaignStatusPaused) || rec.Status == string(CampaignStatusCancelled) || rec.Status == string(CampaignStatusCompleted) || rec.Status == string(CampaignStatusFailed) {
		return RSICampaignStepResult{Campaign: rec, Deferred: true, DeferCode: "status_" + rec.Status}, nil
	}
	if rec.Attempt >= rec.MaxAttempts || rec.ConsecutiveFailures >= 3 {
		rec.Status = string(CampaignStatusFailed)
		rec.LastError = "budget or consecutive failure limit exhausted"
		rec.Revision++
		_ = r.db.WithContext(ctx).Save(&rec).Error
		return RSICampaignStepResult{Campaign: rec}, errors.New(rec.LastError)
	}

	leaseDur := opts.LeaseDuration
	if leaseDur <= 0 {
		leaseDur = 2 * time.Minute
	}
	now := time.Now().UTC()
	leaseID := "lease-" + uuid.NewString()[:12]
	res := r.db.WithContext(ctx).Model(&RSICampaignRecord{}).
		Where("id = ? AND revision = ? AND status IN ?", rec.ID, rec.Revision, []string{string(CampaignStatusQueued)}).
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

	checkpoint := map[string]any{}
	if strings.TrimSpace(rec.CheckpointJSON) != "" {
		_ = json.Unmarshal([]byte(rec.CheckpointJSON), &checkpoint)
	}

	switch RSICampaignPhase(rec.Phase) {
	case CampaignPhaseResearch:
		if r.orch.metaController != nil {
			if plan, planErr := r.orch.metaController.PlanNextSearch(); planErr == nil {
				checkpoint["searchPlanDigest"] = plan.Digest
			}
		}
		rec.Phase = string(CampaignPhaseBuild)
		rec.Status = string(CampaignStatusQueued)
	case CampaignPhaseBuild, CampaignPhaseEvaluate:
		cycleReq := RSIEvolutionCycleRequest{
			TargetKind: rec.TargetKind,
			TargetID:   rec.TargetID,
			Objective:  rec.Objective,
			Source:     "continuity-campaign",
			Explicit:   true,
			SpaceID:    rec.SpaceID,
			ApproverID: "continuity-worker",
			ApprovalID: opts.ApprovalID,
			Payload:    opts.Payload,
		}
		cycleRec, cycleErr := r.orch.RunEvolutionCycle(ctx, cycleReq)
		if cycleErr != nil {
			rec.ConsecutiveFailures++
			rec.LastError = cycleErr.Error()
			rec.Status = string(CampaignStatusQueued)
			if rec.Attempt >= rec.MaxAttempts || rec.ConsecutiveFailures >= 3 {
				rec.Status = string(CampaignStatusFailed)
			}
		} else {
			rec.ConsecutiveFailures = 0
			rec.LastError = ""
			rec.LastCandidateID = cycleRec.CandidateID
			rec.LastCycleID = cycleRec.CycleID
			rec.Phase = string(CampaignPhaseApply)
			if cycleRec.Promoted {
				rec.Phase = string(CampaignPhaseApply)
				rec.Status = string(CampaignStatusCompleted)
			} else {
				checkpoint["approvalId"] = cycleRec.ApprovalID
				rec.Status = string(CampaignStatusQueued)
			}
		}
		cpBytes, _ := json.Marshal(checkpoint)
		rec.CheckpointJSON = string(cpBytes)
		rec.LeaseID = ""
		rec.Revision++
		rec.UpdatedAt = time.Now().UTC()
		_ = r.db.WithContext(ctx).Save(&rec).Error
		return RSICampaignStepResult{Campaign: rec, Cycle: &cycleRec}, cycleErr
	case CampaignPhaseApply:
		rec.Status = string(CampaignStatusCompleted)
	}

	cpBytes, _ := json.Marshal(checkpoint)
	rec.CheckpointJSON = string(cpBytes)
	rec.LeaseID = ""
	rec.Revision++
	rec.UpdatedAt = time.Now().UTC()
	if err := r.db.WithContext(ctx).Save(&rec).Error; err != nil {
		return RSICampaignStepResult{}, err
	}
	return RSICampaignStepResult{Campaign: rec}, nil
}
