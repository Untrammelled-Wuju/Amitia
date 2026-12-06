package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/log"
	"gorm.io/gorm"
)

var (
	ErrRSISettingUnknown    = errors.New("rsi: setting is not available in dynamic catalog")
	ErrRSISettingNoConsumer = errors.New("rsi: setting has no verified runtime consumer")
	ErrRSIApprovalInvalid   = errors.New("rsi: approval missing, expired, mismatched or already consumed")
)

type RSIApprovalRecord struct {
	ID             string    `gorm:"column:id;primaryKey" json:"id"`
	SpaceID        string    `gorm:"column:space_id;not null;index" json:"spaceId"`
	Action         string    `gorm:"column:action;not null" json:"action"`
	Target         string    `gorm:"column:target;not null" json:"target"`
	ArgumentsHash  string    `gorm:"column:arguments_hash;not null" json:"argumentsHash"`
	PromotionJSON  string    `gorm:"column:promotion_json" json:"-"`
	PromotionState string    `gorm:"column:promotion_state" json:"promotionState,omitempty"`
	PromotionError string    `gorm:"column:promotion_error" json:"promotionError,omitempty"`
	Summary        string    `gorm:"column:summary" json:"summary,omitempty"`
	RequestedBy    string    `gorm:"column:requested_by;not null" json:"requestedBy"`
	Status         string    `gorm:"column:status;not null" json:"status"`
	ResolvedBy     string    `gorm:"column:resolved_by" json:"resolvedBy,omitempty"`
	ResolvedByType string    `gorm:"column:resolved_by_type" json:"resolvedByType,omitempty"`
	SessionID      string    `gorm:"column:session_id" json:"sessionId,omitempty"`
	Consumed       bool      `gorm:"column:consumed;not null;default:false" json:"consumed"`
	ExpiresAt      time.Time `gorm:"column:expires_at;not null" json:"expiresAt"`
	CreatedAt      time.Time `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt      time.Time `gorm:"column:updated_at;not null" json:"updatedAt"`
}

func (RSIApprovalRecord) TableName() string {
	return "rsi_approvals"
}

type RSISelfSettingView struct {
	Key             string   `json:"key"`
	Value           string   `json:"value"`
	Revision        int64    `json:"revision"`
	Present         bool     `json:"present"`
	ValueType       string   `json:"valueType,omitempty"`
	Scope           string   `json:"scope,omitempty"`
	Risk            string   `json:"risk,omitempty"`
	Writable        bool     `json:"writable"`
	Owner           string   `json:"owner,omitempty"`
	Consumer        string   `json:"consumer,omitempty"`
	HasConsumer     bool     `json:"hasConsumer"`
	ConsumerState   string   `json:"consumerState,omitempty"`
	RequiresRestart bool     `json:"requiresRestart,omitempty"`
	AllowedValues   []string `json:"allowedValues,omitempty"`
	Description     string   `json:"description,omitempty"`
}

type RSISelfControlRequest struct {
	Utterance             string            `json:"utterance"`
	Key                   string            `json:"key"`
	Value                 string            `json:"value"`
	Scope                 string            `json:"scope"`
	SpaceID               string            `json:"-"`
	Explicit              bool              `json:"explicit"`
	Source                string            `json:"source"`
	ActorID               string            `json:"actorId"`
	SessionID             string            `json:"sessionId"`
	Destructive           bool              `json:"destructive"`
	Confirmed             bool              `json:"confirmed"`
	ApprovalID            string            `json:"approvalId,omitempty"`
	ExpectedRevision      *int64            `json:"expectedRevision,omitempty"`
	Provenance            []chat.Provenance `json:"provenance"`
	serverTrustedApproved bool
}

type RSISelfControlRecord struct {
	InvocationID     string `json:"invocationId"`
	SnapshotID       string `json:"snapshotId,omitempty"`
	IntentClass      string `json:"intentClass"`
	Key              string `json:"key"`
	PreviousValue    string `json:"previousValue"`
	PreviousRevision int64  `json:"previousRevision"`
	NewValue         string `json:"newValue"`
	NewRevision      int64  `json:"newRevision"`
	Changed          bool   `json:"changed"`
	EchoDigest       string `json:"echoDigest"`
	StageVerified    bool   `json:"stageVerified"`
	Reverted         bool   `json:"reverted"`
	ActorID          string `json:"actorId"`
	RecordedAt       string `json:"recordedAt"`
}

type RSISelfControlResponse struct {
	Record            RSISelfControlRecord          `json:"record"`
	Intent            chat.InteractionIntent        `json:"intent"`
	UtteranceDecision chat.UtteranceDecision        `json:"utteranceDecision"`
	StageVerify       coreexec.StageVerify          `json:"stageVerify"`
	EchoVerified      bool                          `json:"echoVerified"`
	Settings          []RSISelfSettingView          `json:"settings"`
	WriteStatus       string                        `json:"writeStatus"`
	ApprovalID        string                        `json:"approvalId,omitempty"`
	ConsumerState     string                        `json:"consumerState,omitempty"`
	ApplyResult       coresystem.SettingApplyResult `json:"applyResult"`
}

type RSISelfUndoRequest struct {
	SnapshotID string `json:"snapshotId"`
	ActorID    string `json:"actorId"`
	SessionID  string `json:"sessionId"`
	Scope      string `json:"scope"`
}

type RSISelfUndoResponse struct {
	SnapshotID       string               `json:"snapshotId"`
	Operation        string               `json:"operation"`
	RestoredSettings map[string]string    `json:"restoredSettings"`
	Settings         []RSISelfSettingView `json:"settings"`
	WriteStatus      string               `json:"writeStatus"`
}

func (o *rsiOrchestrator) IsCatalogSettingKnown(key string) bool {
	if o == nil || o.settingsCatalog == nil {
		return false
	}
	_, ok := o.settingsCatalog.Describe(key)
	return ok
}

func (o *rsiOrchestrator) HasVerifiedSettingConsumer(key string) bool {
	if o == nil || o.settingsCatalog == nil {
		return false
	}
	return o.settingsCatalog.HasConsumer(key)
}

func (o *rsiOrchestrator) InspectSelfControl(ctx context.Context, key string) ([]RSISelfSettingView, error) {
	if o == nil || o.settingsStore == nil {
		return nil, errors.New("rsi: settings store unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.inspectSelfControlLocked(key)
}

func (o *rsiOrchestrator) SetFeatureEnabledFunc(fn func(string) bool) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.featureEnabledFn = fn
	o.mu.Unlock()
}

func (o *rsiOrchestrator) isFeatureEnabledLocked(name string) bool {
	if o.featureEnabledFn != nil {
		return o.featureEnabledFn(name)
	}
	return true
}

func (o *rsiOrchestrator) inspectSelfControlLocked(key string) ([]RSISelfSettingView, error) {
	if o.settingsStore == nil {
		return nil, errors.New("rsi: settings store unavailable")
	}
	if o.settingsCatalog == nil {
		o.settingsCatalog = coresystem.NewSettingsCatalog()
	}
	trimmed := strings.TrimSpace(key)
	var descriptors []coresystem.SettingDescriptor
	if trimmed != "" {
		desc, ok := o.settingsCatalog.Describe(trimmed)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrRSISettingUnknown, trimmed)
		}
		descriptors = []coresystem.SettingDescriptor{desc}
	} else {
		descriptors = o.settingsCatalog.List()
	}
	views := make([]RSISelfSettingView, 0, len(descriptors))
	for _, desc := range descriptors {
		itemKey := desc.Key
		val, rev, err := o.settingsStore.Get(itemKey)
		if err != nil {
			return nil, err
		}
		if itemKey == "features.route-inventory" && val == "" {
			if o.isFeatureEnabledLocked("route-inventory") {
				val = "true"
			} else {
				val = "false"
			}
		}
		if itemKey == "features.runtime-canary" && val == "" {
			if o.isFeatureEnabledLocked("runtime-canary") {
				val = "true"
			} else {
				val = "false"
			}
		}
		hasConsumer := o.settingsCatalog.HasConsumer(itemKey)
		consumerState := ""
		if stateVal, ok, stateErr := o.settingsCatalog.ReadConsumerState(context.Background(), itemKey); stateErr == nil && ok {
			consumerState = stateVal
		}
		views = append(views, RSISelfSettingView{
			Key:             itemKey,
			Value:           val,
			Revision:        rev,
			Present:         rev > 0,
			ValueType:       desc.ValueType,
			Scope:           desc.Scope,
			Risk:            desc.Risk,
			Writable:        desc.Writable && hasConsumer,
			Owner:           desc.Owner,
			Consumer:        desc.Consumer,
			HasConsumer:     hasConsumer,
			ConsumerState:   consumerState,
			RequiresRestart: desc.RequiresRestart,
			AllowedValues:   append([]string(nil), desc.AllowedValues...),
			Description:     desc.Description,
		})
	}
	return views, nil
}

func (o *rsiOrchestrator) createPendingApproval(ctx context.Context, spaceID, action, target, argumentsHash, summary, requestedBy string, promotion ...RSIPendingPromotion) (RSIApprovalRecord, error) {
	now := time.Now().UTC()
	rec := RSIApprovalRecord{
		ID:            "rsi-appr-" + uuid.NewString(),
		SpaceID:       strings.TrimSpace(spaceID),
		Action:        strings.TrimSpace(action),
		Target:        strings.TrimSpace(target),
		ArgumentsHash: strings.TrimSpace(argumentsHash),
		Summary:       strings.TrimSpace(summary),
		RequestedBy:   strings.TrimSpace(requestedBy),
		Status:        "pending",
		Consumed:      false,
		ExpiresAt:     now.Add(10 * time.Minute),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if rec.SpaceID == "" {
		rec.SpaceID = "default"
	}
	if len(promotion) > 0 {
		rec.PromotionState = "ready"
		promotion[0].CycleRecord.ApprovalID = rec.ID
		promotion[0].CycleRecord.WaitingApproval = true
		data, err := json.Marshal(promotion[0])
		if err != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: encode pending promotion: %w", err)
		}
		rec.PromotionJSON = string(data)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.db != nil {
		if err := o.db.WithContext(ctx).Create(&rec).Error; err != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: persist approval: %w", err)
		}
	}
	if o.memApprovals == nil {
		o.memApprovals = make(map[string]RSIApprovalRecord)
	}
	o.memApprovals[rec.ID] = rec
	return rec, nil
}

func (o *rsiOrchestrator) ResolveApproval(ctx context.Context, approvalID, spaceID, actorID, actorType, sessionID string, approved bool) (RSIApprovalRecord, error) {
	if o == nil {
		return RSIApprovalRecord{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIApprovalRecord{}, err
	}
	approvalID = strings.TrimSpace(approvalID)
	spaceID = strings.TrimSpace(spaceID)
	if approvalID == "" || spaceID == "" || strings.TrimSpace(actorID) == "" {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approvalId, spaceId and actorId are required", ErrRSIApprovalInvalid)
	}
	if strings.EqualFold(strings.TrimSpace(actorType), "candidate") {
		return RSIApprovalRecord{}, fmt.Errorf("%w: candidate principal cannot approve promotion", ErrRSIApprovalInvalid)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	rec, err := o.loadApprovalLocked(ctx, approvalID)
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	if rec.SpaceID != spaceID {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approval belongs to different space", ErrRSIApprovalInvalid)
	}
	if rec.Action == "evolution.promote" && approved && rec.Status == "approved" && !rec.Consumed && rec.PromotionState == "ready" && rec.ResolvedBy == strings.TrimSpace(actorID) && rec.ResolvedByType == strings.TrimSpace(actorType) && rec.SessionID == strings.TrimSpace(sessionID) {
		if time.Now().UTC().After(rec.ExpiresAt) {
			return RSIApprovalRecord{}, fmt.Errorf("%w: approval expired", ErrRSIApprovalInvalid)
		}
		return rec, nil
	}
	if rec.Consumed || rec.Status != "pending" {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approval status=%s consumed=%t promotionState=%s promotionError=%s", ErrRSIApprovalInvalid, rec.Status, rec.Consumed, rec.PromotionState, rec.PromotionError)
	}
	if time.Now().UTC().After(rec.ExpiresAt) {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approval expired", ErrRSIApprovalInvalid)
	}
	status := "denied"
	if approved {
		status = "approved"
	}
	now := time.Now().UTC()
	rec.Status = status
	rec.ResolvedBy = strings.TrimSpace(actorID)
	rec.ResolvedByType = strings.TrimSpace(actorType)
	rec.SessionID = strings.TrimSpace(sessionID)
	rec.UpdatedAt = now
	if o.db != nil {
		res := o.db.WithContext(ctx).Model(&RSIApprovalRecord{}).
			Where("id = ? AND space_id = ? AND status = ? AND consumed = ?", rec.ID, spaceID, "pending", false).
			Updates(map[string]any{
				"status":           rec.Status,
				"resolved_by":      rec.ResolvedBy,
				"resolved_by_type": rec.ResolvedByType,
				"session_id":       rec.SessionID,
				"updated_at":       now,
			})
		if res.Error != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: update approval: %w", res.Error)
		}
		if res.RowsAffected != 1 {
			return RSIApprovalRecord{}, fmt.Errorf("%w: approval already decided", ErrRSIApprovalInvalid)
		}
	}
	if o.memApprovals == nil {
		o.memApprovals = make(map[string]RSIApprovalRecord)
	}
	o.memApprovals[rec.ID] = rec
	return rec, nil
}

func (o *rsiOrchestrator) setPromotionState(ctx context.Context, approval RSIApprovalRecord, expected, next, originalError string) (RSIApprovalRecord, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	current, err := o.loadApprovalLocked(ctx, approval.ID)
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	if current.SpaceID != approval.SpaceID || current.Action != "evolution.promote" || current.Status != "approved" || current.Consumed || current.PromotionState != expected {
		return current, fmt.Errorf("rsi: promotion state conflict: state=%s, error=%s", current.PromotionState, current.PromotionError)
	}
	now := time.Now().UTC()
	if o.db != nil {
		result := o.db.WithContext(ctx).Model(&RSIApprovalRecord{}).
			Where("id = ? AND space_id = ? AND action = ? AND status = ? AND consumed = ? AND promotion_state = ?", current.ID, current.SpaceID, "evolution.promote", "approved", false, expected).
			Updates(map[string]any{"promotion_state": next, "promotion_error": originalError, "updated_at": now})
		if result.Error != nil {
			return current, fmt.Errorf("rsi: persist promotion state: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return current, errors.New("rsi: promotion state compare-and-swap conflict")
		}
	}
	current.PromotionState = next
	current.PromotionError = originalError
	current.UpdatedAt = now
	o.memApprovals[current.ID] = current
	return current, nil
}

func (o *rsiOrchestrator) executeApprovedPromotion(ctx context.Context, approval RSIApprovalRecord) (RSICycleRecord, RSIApprovalRecord, error) {
	claimed, err := o.setPromotionState(ctx, approval, "ready", "applying", "")
	if err != nil {
		return RSICycleRecord{}, claimed, err
	}
	cycle, promoted, promotionErr := o.finalizeApprovedEvolution(ctx, claimed)
	if promotionErr == nil && !promoted {
		promotionErr = errors.New("rsi: approved promotion did not execute")
	}
	if runner := o.CampaignRunner(); runner != nil {
		status := string(CampaignStatusAppliedUnverified)
		lastError := ""
		if promotionErr != nil {
			status = string(CampaignStatusFailed)
			lastError = promotionErr.Error()
		}
		found, markErr := runner.reconcileApprovalOutcome(ctx, claimed.SpaceID, claimed.Target, status, lastError)
		if markErr != nil {
			promotionErr = errors.Join(promotionErr, fmt.Errorf("rsi: reconcile approval campaign: %w", markErr))
		} else if !found {
			log.Info("RSI 审批后无对应待审批 Campaign approval=", claimed.ID, "target=", claimed.Target)
		}
	}
	state := "applied_unverified"
	errorText := ""
	if promotionErr != nil {
		state = "unknown"
		errorText = promotionErr.Error()
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	updated, stateErr := o.setPromotionState(finishCtx, claimed, "applying", state, errorText)
	if stateErr != nil {
		return cycle, claimed, errors.Join(promotionErr, stateErr)
	}
	return cycle, updated, promotionErr
}

func (o *rsiOrchestrator) ListApprovals(ctx context.Context, spaceID string) ([]RSIApprovalRecord, error) {
	if o == nil {
		return nil, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.db != nil {
		var rows []RSIApprovalRecord
		q := o.db.WithContext(ctx).Order("created_at DESC")
		if strings.TrimSpace(spaceID) != "" {
			q = q.Where("space_id = ?", strings.TrimSpace(spaceID))
		}
		if err := q.Limit(100).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("rsi: list approvals: %w", err)
		}
		return rows, nil
	}
	return o.listPendingApprovalsLocked(spaceID)
}

func (o *rsiOrchestrator) listPendingApprovalsLocked(spaceID string) ([]RSIApprovalRecord, error) {
	if o.db != nil {
		var rows []RSIApprovalRecord
		q := o.db.Where("status = ? AND consumed = ?", "pending", false).Order("created_at DESC")
		if strings.TrimSpace(spaceID) != "" {
			q = q.Where("space_id = ?", strings.TrimSpace(spaceID))
		}
		if err := q.Limit(50).Find(&rows).Error; err != nil {
			return nil, err
		}
		return rows, nil
	}
	out := make([]RSIApprovalRecord, 0, len(o.memApprovals))
	for _, item := range o.memApprovals {
		if spaceID != "" && item.SpaceID != spaceID {
			continue
		}
		if item.Status == "pending" && !item.Consumed {
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (o *rsiOrchestrator) loadApprovalLocked(ctx context.Context, approvalID string) (RSIApprovalRecord, error) {
	if o.db != nil {
		var rec RSIApprovalRecord
		err := o.db.WithContext(ctx).Where("id = ?", approvalID).Take(&rec).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return RSIApprovalRecord{}, fmt.Errorf("%w: %s: %w", ErrRSIApprovalInvalid, approvalID, err)
		}
		if err != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: load approval %s: %w", approvalID, err)
		}
		return rec, nil
	}
	rec, ok := o.memApprovals[approvalID]
	if !ok {
		return RSIApprovalRecord{}, fmt.Errorf("%w: %s", ErrRSIApprovalInvalid, approvalID)
	}
	return rec, nil
}

func (o *rsiOrchestrator) consumeVerifiedApproval(ctx context.Context, approvalID, spaceID, action, target, argumentsHash string) (RSIApprovalRecord, error) {
	approvalID = strings.TrimSpace(approvalID)
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		spaceID = "default"
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	rec, err := o.loadApprovalLocked(ctx, approvalID)
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	if rec.SpaceID != spaceID || rec.Action != action || rec.Target != target || rec.ArgumentsHash != argumentsHash {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approval context mismatch", ErrRSIApprovalInvalid)
	}
	if rec.Status != "approved" || rec.Consumed || strings.TrimSpace(rec.ResolvedBy) == "" {
		return RSIApprovalRecord{}, fmt.Errorf("%w: status=%s consumed=%t", ErrRSIApprovalInvalid, rec.Status, rec.Consumed)
	}
	if time.Now().UTC().After(rec.ExpiresAt) {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approval expired", ErrRSIApprovalInvalid)
	}
	now := time.Now().UTC()
	if o.db != nil {
		res := o.db.WithContext(ctx).Model(&RSIApprovalRecord{}).
			Where("id = ? AND status = ? AND consumed = ?", rec.ID, "approved", false).
			Updates(map[string]any{"consumed": true, "updated_at": now})
		if res.Error != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: consume approval %s: %w", rec.ID, res.Error)
		}
		if res.RowsAffected != 1 {
			return RSIApprovalRecord{}, fmt.Errorf("%w: approval already consumed", ErrRSIApprovalInvalid)
		}
	}
	rec.Consumed = true
	rec.UpdatedAt = now
	if o.memApprovals != nil {
		o.memApprovals[rec.ID] = rec
	}
	return rec, nil
}

func (o *rsiOrchestrator) ExecuteSelfControl(ctx context.Context, req RSISelfControlRequest) (RSISelfControlResponse, error) {
	if o == nil || o.settingsStore == nil {
		return RSISelfControlResponse{}, errors.New("rsi: settings store unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSISelfControlResponse{}, err
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return RSISelfControlResponse{}, fmt.Errorf("%w: setting key is empty", coresystem.ErrSettingPlanInvalid)
	}
	if o.settingsCatalog != nil {
		desc, ok := o.settingsCatalog.Describe(key)
		if !ok {
			return RSISelfControlResponse{}, fmt.Errorf("%w: %s", ErrRSISettingUnknown, key)
		}
		if !desc.Writable || !o.settingsCatalog.HasConsumer(key) {
			return RSISelfControlResponse{}, fmt.Errorf("%w: %s", ErrRSISettingNoConsumer, key)
		}
	}
	normalizedValue, err := coresystem.ValidateAppSetting(key, req.Value)
	if err != nil {
		return RSISelfControlResponse{}, err
	}

	sourceTrust := chat.SourceTrust(strings.TrimSpace(req.Source))
	if sourceTrust == "" {
		sourceTrust = chat.TrustDirectUser
	}
	scopeStr := strings.TrimSpace(req.Scope)
	if scopeStr == "" {
		scopeStr = "global"
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		spaceID = "default"
	}
	actorID := strings.TrimSpace(req.ActorID)
	if actorID == "" {
		actorID = "local-operator"
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		sessionID = "rsi-self-control-session"
	}
	utterance := strings.TrimSpace(req.Utterance)
	if utterance == "" {
		if strings.HasPrefix(key, "theme") {
			utterance = fmt.Sprintf("修改界面 改样式 %s=%s", key, normalizedValue)
		} else {
			utterance = fmt.Sprintf("开启设置 %s=%s", key, normalizedValue)
		}
	}

	intent, err := chat.ClassifyInteraction(ctx, chat.InteractionInput{
		Text:       utterance,
		Source:     sourceTrust,
		Scope:      chat.IntentScope(scopeStr),
		Explicit:   req.Explicit,
		TargetHint: key,
	})
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	if !intent.Actionable {
		return RSISelfControlResponse{}, fmt.Errorf("%w: interaction is not actionable (class=%s source=%s reason=%s)", chat.ErrInteractionInvalid, intent.Class, intent.SourceTrust, intent.Reason)
	}

	provenance := req.Provenance
	if len(provenance) == 0 {
		provenance = []chat.Provenance{{
			Kind:     mapTrustToProvenance(sourceTrust),
			SourceID: actorID,
			Verified: req.Explicit && sourceTrust == chat.TrustDirectUser,
		}}
	}
	invocationID := fmt.Sprintf("self-ctrl-%d", time.Now().UTC().UnixNano())
	mutReq := chat.MutationRequest{
		RequestID:  invocationID,
		Action:     "update_setting",
		Scope:      scopeStr,
		Explicit:   req.Explicit,
		Provenance: provenance,
	}
	mutDecision, err := chat.AuthorizeMutation(
		mutReq,
		map[string]bool{"update_setting": true},
		map[string]bool{"global": true, "workspace": true, "device": true, "conversation": true},
	)
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	if err := o.mutationJournal.Apply(mutReq, mutDecision); err != nil {
		return RSISelfControlResponse{}, err
	}

	utterDecision, err := chat.AnalyzeUtterance(ctx, utterance, string(sourceTrust))
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	approvedHighRisk := req.Confirmed || req.serverTrustedApproved
	if err := chat.ConfirmUtterance(utterDecision, approvedHighRisk); err != nil {
		return RSISelfControlResponse{}, err
	}

	risk := coreexec.PlanRiskMedium
	if req.Destructive || utterDecision.Destructive || strings.HasPrefix(key, "features.") || key == "rsi.auto_evolve" || key == "task_runtime_max_concurrent" {
		risk = coreexec.PlanRiskHigh
	}
	if o.settingsCatalog != nil {
		if desc, ok := o.settingsCatalog.Describe(key); ok && desc.Risk == "high" {
			risk = coreexec.PlanRiskHigh
		}
	}
	inputBytes := []byte(fmt.Sprintf("%s=%s", key, normalizedValue))
	inputSum := sha256.Sum256(inputBytes)
	inputHash := hex.EncodeToString(inputSum[:])

	plan := coreexec.CallPlan{
		PlanID: "plan-" + invocationID,
		Calls: []coreexec.PlannedCall{
			{
				CallID:       "call-apply-setting",
				Tool:         "system.apply_setting_plan",
				Risk:         risk,
				Args:         map[string]interface{}{"key": key, "value": normalizedValue},
				RequiredArgs: []string{"key", "value"},
				Permitted:    true,
			},
		},
	}
	var confirmation coreexec.Confirmation
	if risk == coreexec.PlanRiskHigh {
		if strings.TrimSpace(req.ApprovalID) != "" {
			consumedApproval, approvalErr := o.consumeVerifiedApproval(ctx, req.ApprovalID, spaceID, "self_control:"+key, key, inputHash)
			if approvalErr != nil {
				return RSISelfControlResponse{WriteStatus: "not_applied", Intent: intent, UtteranceDecision: utterDecision}, approvalErr
			}
			confirmation, err = o.confirmAuthority.Issue(ctx, plan, consumedApproval.ResolvedBy)
			if err != nil {
				return RSISelfControlResponse{}, err
			}
		} else if approvedHighRisk {
			confirmation, err = o.confirmAuthority.Issue(ctx, plan, actorID)
			if err != nil {
				return RSISelfControlResponse{}, err
			}
		} else {
			pending, pendingErr := o.createPendingApproval(ctx, spaceID, "self_control:"+key, key, inputHash, fmt.Sprintf("修改高风险设置 %s=%s", key, normalizedValue), actorID)
			if pendingErr != nil {
				return RSISelfControlResponse{WriteStatus: "not_applied", Intent: intent, UtteranceDecision: utterDecision}, pendingErr
			}
			return RSISelfControlResponse{
				WriteStatus:       "waiting_approval",
				ApprovalID:        pending.ID,
				Intent:            intent,
				UtteranceDecision: utterDecision,
			}, fmt.Errorf("%w: high-risk setting %q requires confirmation (approvalId=%s)", coreexec.ErrPlanConfirmationRequired, key, pending.ID)
		}
	}
	if _, err := o.confirmAuthority.Validate(ctx, plan, confirmation); err != nil {
		return RSISelfControlResponse{}, err
	}

	ledger := o.executionService.StageLedger()
	if err := ledger.Invoke(ctx, coreexec.StageInvocation{
		ID:           invocationID,
		CapabilityID: "system.settings.self_control",
		InputHash:    inputHash,
		Attempt:      1,
	}); err != nil {
		return RSISelfControlResponse{}, err
	}

	snapshot, err := coresystem.InspectSetting(o.settingsStore, key)
	if err != nil {
		return RSISelfControlResponse{}, err
	}
	targetRevision := snapshot.Revision
	if req.ExpectedRevision != nil {
		targetRevision = *req.ExpectedRevision
	}
	applyResult, err := coresystem.ApplySettingPlan(ctx, o.settingsStore, coresystem.SettingPlan{
		Key:              key,
		ExpectedRevision: targetRevision,
		TargetValue:      normalizedValue,
	})
	response := RSISelfControlResponse{WriteStatus: applyResult.WriteStatus, ApplyResult: applyResult, Intent: intent, UtteranceDecision: utterDecision}
	if err != nil {
		return response, err
	}

	if o.settingsCatalog != nil {
		if notifyErr := o.settingsCatalog.NotifyApplied(ctx, applyResult.Key, applyResult.Value); notifyErr != nil {
			response.WriteStatus = "applied_unverified"
			return response, notifyErr
		}
		consumerState, hasState, stateErr := o.settingsCatalog.ReadConsumerState(ctx, applyResult.Key)
		if stateErr != nil {
			response.WriteStatus = "applied_unverified"
			return response, stateErr
		}
		if hasState {
			response.ConsumerState = consumerState
			if consumerState != applyResult.Value {
				response.WriteStatus = "applied_unverified"
				return response, fmt.Errorf("%w: consumer state for %q got=%q want=%q", coresystem.ErrSettingVerifyFailed, applyResult.Key, consumerState, applyResult.Value)
			}
		}
	}

	outputPayload := []byte(fmt.Sprintf("%s=%s@rev=%d", applyResult.Key, applyResult.Value, applyResult.Revision))
	outputSum := sha256.Sum256(outputPayload)
	outputHash := hex.EncodeToString(outputSum[:])
	_, err = ledger.RecordReceipt(ctx, coreexec.StageReceipt{
		InvocationID:    invocationID,
		OutputHash:      outputHash,
		Status:          coreexec.ReceiptSucceeded,
		SideEffectCount: 1,
		RecordedAt:      time.Now().UTC(),
	})
	if err != nil {
		return response, err
	}
	stageVerify, err := ledger.Verify(ctx, invocationID, outputPayload)
	if err != nil {
		return response, err
	}

	echo, err := chat.EchoSettingRead(ctx, invocationID, applyResult.Key, applyResult.Value, time.Now().UTC())
	if err != nil {
		return response, err
	}
	if err := chat.ValidateResultEcho(echo); err != nil {
		return response, err
	}

	var undoSnapshot workspace.UndoSnapshot
	if applyResult.Changed {
		undoSnapshot, err = o.workspaceService.UndoRegistry().Record(
			ctx,
			workspace.UndoSnapshot{
				ID:        "undo-" + invocationID,
				OwnerID:   actorID,
				Scope:     scopeStr,
				SessionID: sessionID,
				Operation: "self_control:" + key,
				Effects: []workspace.UndoEffect{
					{
						Target:        key,
						Before:        []byte(applyResult.PreviousValue),
						After:         []byte(applyResult.Value),
						Reversible:    true,
						BeforeExists:  applyResult.PreviousRevision > 0,
						AfterRevision: applyResult.Revision,
					},
				},
			},
		)
		if err != nil {
			return response, err
		}
	}

	record := RSISelfControlRecord{
		InvocationID:     invocationID,
		SnapshotID:       undoSnapshot.ID,
		IntentClass:      string(intent.Class),
		Key:              applyResult.Key,
		PreviousValue:    applyResult.PreviousValue,
		PreviousRevision: applyResult.PreviousRevision,
		NewValue:         applyResult.Value,
		NewRevision:      applyResult.Revision,
		Changed:          applyResult.Changed,
		EchoDigest:       echo.Verify.ReceiptHash,
		StageVerified:    stageVerify.Verified,
		ActorID:          actorID,
		RecordedAt:       time.Now().UTC().Format(time.RFC3339),
	}
	response.Record = record
	response.StageVerify = stageVerify
	response.EchoVerified = echo.Verify.Verified

	o.mu.Lock()
	o.selfControlHistory = append(o.selfControlHistory, record)
	persistErr := o.persistStateLocked()
	settingsView, inspectErr := o.inspectSelfControlLocked("")
	o.mu.Unlock()
	response.Settings = settingsView
	if err := errors.Join(persistErr, inspectErr); err != nil {
		return response, err
	}

	return response, nil
}

func mapTrustToProvenance(trust chat.SourceTrust) chat.ProvenanceKind {
	switch trust {
	case chat.TrustDirectUser:
		return chat.ProvDirectUser
	case chat.TrustQuotedText:
		return chat.ProvQuotedText
	case chat.TrustToolOutput:
		return chat.ProvToolResult
	case chat.TrustPlugin:
		return chat.ProvPluginOutput
	case chat.TrustSystem:
		return chat.ProvSystem
	default:
		return chat.ProvQuotedText
	}
}

func defaultRestoredConsumerValue(key string) string {
	switch key {
	case "rsi.auto_reflect":
		return "true"
	case "rsi.auto_evolve":
		return "false"
	default:
		return ""
	}
}

func (o *rsiOrchestrator) UndoSelfControl(ctx context.Context, req RSISelfUndoRequest) (RSISelfUndoResponse, error) {
	if o == nil || o.settingsStore == nil {
		return RSISelfUndoResponse{}, errors.New("rsi: settings store unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSISelfUndoResponse{}, err
	}
	snapshotID := strings.TrimSpace(req.SnapshotID)
	actorID := strings.TrimSpace(req.ActorID)
	if actorID == "" {
		actorID = "local-operator"
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		sessionID = "rsi-self-control-session"
	}
	scopeStr := strings.TrimSpace(req.Scope)
	if scopeStr == "" {
		scopeStr = "global"
	}
	response := RSISelfUndoResponse{SnapshotID: snapshotID, WriteStatus: "not_applied"}
	undoResult, err := o.workspaceService.UndoRegistry().Undo(ctx, snapshotID, actorID, scopeStr, sessionID, func(effects []workspace.UndoEffect) (workspace.UndoOutcome, error) {
		if len(effects) != 1 || effects[0].AfterRevision <= 0 {
			return workspace.UndoNotApplied, fmt.Errorf("%w: setting undo requires one revisioned effect", workspace.ErrUndoInvalid)
		}
		effect := effects[0]
		current, err := coresystem.InspectSetting(o.settingsStore, effect.Target)
		if err != nil {
			return workspace.UndoNotApplied, err
		}
		if current.Revision != effect.AfterRevision {
			return workspace.UndoNotApplied, &coresystem.RevisionConflictError{Key: effect.Target, Expected: effect.AfterRevision, Actual: current.Revision}
		}
		if !current.Exists || current.Value != string(effect.After) {
			return workspace.UndoNotApplied, fmt.Errorf("%w: key=%q current=%q expected=%q", coresystem.ErrSettingVerifyFailed, effect.Target, current.Value, string(effect.After))
		}
		if err := ctx.Err(); err != nil {
			return workspace.UndoNotApplied, err
		}
		response.WriteStatus = "unknown"
		var newRevision int64
		if effect.BeforeExists {
			newRevision, err = o.settingsStore.SetWithCAS(effect.Target, string(effect.Before), effect.AfterRevision)
		} else {
			newRevision, err = o.settingsStore.DeleteWithTombstone(effect.Target, effect.AfterRevision)
		}
		if err != nil {
			return workspace.UndoOutcomeUnknown, err
		}
		response.WriteStatus = "applied_unverified"
		readbackValue, readbackRevision, readbackExists, err := o.settingsStore.GetWithTombstone(effect.Target)
		if err != nil {
			return workspace.UndoOutcomeUnknown, err
		}
		if readbackExists != effect.BeforeExists || (effect.BeforeExists && readbackValue != string(effect.Before)) || readbackRevision != newRevision {
			return workspace.UndoOutcomeUnknown, fmt.Errorf("%w: key=%q exists=%t value=%q revision=%d expected exists=%t value=%q revision=%d", coresystem.ErrSettingVerifyFailed, effect.Target, readbackExists, readbackValue, readbackRevision, effect.BeforeExists, string(effect.Before), newRevision)
		}
		if o.settingsCatalog != nil {
			consumerTarget := string(effect.Before)
			if !effect.BeforeExists {
				consumerTarget = defaultRestoredConsumerValue(effect.Target)
			}
			if notifyErr := o.settingsCatalog.NotifyApplied(ctx, effect.Target, consumerTarget); notifyErr != nil {
				return workspace.UndoOutcomeUnknown, notifyErr
			}
		}
		response.WriteStatus = "verified"
		return workspace.UndoApplied, nil
	})
	if err != nil {
		if errors.Is(err, workspace.ErrUndoUnknown) {
			response.WriteStatus = "unknown"
		}
		return response, err
	}
	restored := make(map[string]string, len(undoResult.Restored))
	for key, value := range undoResult.Restored {
		restored[key] = string(value)
	}
	response.Operation = undoResult.Operation
	response.RestoredSettings = restored

	o.mu.Lock()
	for i := range o.selfControlHistory {
		if o.selfControlHistory[i].SnapshotID == snapshotID {
			o.selfControlHistory[i].Reverted = true
		}
	}
	persistErr := o.persistStateLocked()
	settingsView, inspectErr := o.inspectSelfControlLocked("")
	o.mu.Unlock()
	response.Settings = settingsView
	if err := errors.Join(persistErr, inspectErr); err != nil {
		return response, err
	}
	return response, nil
}
