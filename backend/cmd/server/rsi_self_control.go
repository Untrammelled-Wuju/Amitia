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

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	approvalexec "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/log"
)

var (
	ErrRSISettingUnknown        = errors.New("rsi: setting is not available in dynamic catalog")
	ErrRSISettingNoConsumer     = errors.New("rsi: setting has no verified runtime consumer")
	ErrRSIApprovalInvalid       = errors.New("rsi: approval missing, expired, mismatched or already consumed")
	ErrRSIPreAuthUnavailable    = errors.New("rsi: 无可用预授权")
	ErrRSIPreAuthHighRisk       = errors.New("rsi: 高风险晋升不适用预授权自动签发")
	ErrRSIPreAuthGrantForbidden = errors.New("rsi: 候选主体不得授予或撤销预授权")
	ErrRSIPreAuthNotFound       = errors.New("rsi: 预授权不存在")
)

type RSIApprovalRecord struct {
	ID             string    `json:"id"`
	SpaceID        string    `json:"spaceId"`
	Action         string    `json:"action"`
	Target         string    `json:"target"`
	ArgumentsHash  string    `json:"argumentsHash"`
	PromotionJSON  string    `json:"-"`
	PromotionState string    `json:"promotionState,omitempty"`
	PromotionError string    `json:"promotionError,omitempty"`
	Summary        string    `json:"summary,omitempty"`
	RequestedBy    string    `json:"requestedBy"`
	Status         string    `json:"status"`
	ResolvedBy     string    `json:"resolvedBy,omitempty"`
	ResolvedByType string    `json:"resolvedByType,omitempty"`
	SessionID      string    `json:"sessionId,omitempty"`
	Consumed       bool      `json:"consumed"`
	ExpiresAt      time.Time `json:"expiresAt"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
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

func (o *rsiOrchestrator) approvalBroker() (*approvalexec.ApprovalBroker, error) {
	if o == nil || o.approvalBrokerRef == nil {
		return nil, errors.New("rsi: unified approval broker unavailable")
	}
	return o.approvalBrokerRef, nil
}

func rsiApprovalFromRequest(request approvalexec.ApprovalRequest) RSIApprovalRecord {
	promotionJSON := ""
	if request.Payload != nil {
		if raw, ok := request.Payload["promotion"].(string); ok {
			promotionJSON = raw
		}
	}
	expiresAt, _ := time.Parse(time.RFC3339Nano, request.ExpiresAt)
	createdAt, _ := time.Parse(time.RFC3339Nano, request.CreatedAt)
	resolvedAt, _ := time.Parse(time.RFC3339Nano, request.ResolvedAt)
	return RSIApprovalRecord{
		ID:             request.ID,
		SpaceID:        request.SpaceID,
		Action:         request.Action,
		Target:         request.TargetID,
		ArgumentsHash:  request.ArgumentsHash,
		PromotionJSON:  promotionJSON,
		PromotionState: request.PromotionState,
		PromotionError: request.PromotionError,
		Summary:        request.CandidateSummary,
		RequestedBy:    request.RequestedBy,
		Status:         string(request.Status),
		ResolvedBy:     request.ResolvedBy,
		ResolvedByType: request.ResolvedByType,
		SessionID:      request.SessionID,
		Consumed:       request.Consumed,
		ExpiresAt:      expiresAt,
		CreatedAt:      createdAt,
		UpdatedAt:      resolvedAt,
	}
}

func (o *rsiOrchestrator) createPendingApproval(ctx context.Context, spaceID, action, target, argumentsHash, summary, requestedBy string, promotion ...RSIPendingPromotion) (RSIApprovalRecord, error) {
	broker, err := o.approvalBroker()
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	spaceID = strings.TrimSpace(spaceID)
	action = strings.TrimSpace(action)
	target = strings.TrimSpace(target)
	if spaceID == "" {
		spaceID = "default"
	}
	payload := map[string]any{
		"argumentsHash": strings.TrimSpace(argumentsHash),
		"requestedBy":   strings.TrimSpace(requestedBy),
	}
	promotionState := ""
	if len(promotion) > 0 {
		if strings.TrimSpace(promotion[0].Candidate.ID) != "" || len(promotion[0].ArtifactFiles) > 0 {
			promotion[0].fillPendingPromotionIdentity()
			if err := validatePendingPromotionPlan(promotion[0]); err != nil {
				return RSIApprovalRecord{}, err
			}
		}
		promotionState = "ready"
		data, err := json.Marshal(promotion[0])
		if err != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: encode pending promotion: %w", err)
		}
		payload["promotion"] = string(data)
	}
	request, err := broker.Create(ctx, approvalexec.ApprovalRequest{
		SpaceID:          spaceID,
		Action:           action,
		TargetID:         target,
		CandidateSummary: strings.TrimSpace(summary),
		ArgumentsHash:    strings.TrimSpace(argumentsHash),
		RequestedBy:      strings.TrimSpace(requestedBy),
		Scope:            spaceID,
		RiskLevel:        "high",
		Payload:          payload,
		PromotionState:   promotionState,
	})
	if err != nil {
		return RSIApprovalRecord{}, fmt.Errorf("rsi: create approval: %w", err)
	}
	rec := rsiApprovalFromRequest(request)
	if len(promotion) > 0 {
		promotion[0].CycleRecord.ApprovalID = rec.ID
		promotion[0].CycleRecord.WaitingApproval = true
		data, err := json.Marshal(promotion[0])
		if err != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: encode pending promotion: %w", err)
		}
		payload["promotion"] = string(data)
		if err := broker.SetPayload(ctx, rec.ID, payload); err != nil {
			return RSIApprovalRecord{}, fmt.Errorf("rsi: update approval payload: %w", err)
		}
	}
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
	broker, err := o.approvalBroker()
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	current, err := broker.Get(approvalID)
	if err != nil {
		return RSIApprovalRecord{}, fmt.Errorf("%w: %s", ErrRSIApprovalInvalid, approvalID)
	}
	rec := rsiApprovalFromRequest(current)
	if rec.SpaceID != spaceID {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approval belongs to different space", ErrRSIApprovalInvalid)
	}
	if strings.EqualFold(strings.TrimSpace(actorType), "candidate") {
		return RSIApprovalRecord{}, fmt.Errorf("%w: candidate principal cannot approve promotion", ErrRSIApprovalInvalid)
	}
	if rec.Action == "evolution.promote" && approved && rec.Status == "approved" && !rec.Consumed && rec.PromotionState == "ready" && rec.ResolvedBy == strings.TrimSpace(actorID) && rec.ResolvedByType == strings.TrimSpace(actorType) && rec.SessionID == strings.TrimSpace(sessionID) {
		return rec, nil
	}
	if err := broker.ResolveWithActor(approvalID, approved, approvalexec.ApprovalActor{ID: strings.TrimSpace(actorID), PrincipalType: strings.TrimSpace(actorType), SessionID: strings.TrimSpace(sessionID)}); err != nil {
		return RSIApprovalRecord{}, fmt.Errorf("%w: %v", ErrRSIApprovalInvalid, err)
	}
	resolved, err := broker.Get(approvalID)
	if err != nil {
		return RSIApprovalRecord{}, fmt.Errorf("%w: %s", ErrRSIApprovalInvalid, approvalID)
	}
	updated := rsiApprovalFromRequest(resolved)
	if !approved && strings.EqualFold(strings.TrimSpace(updated.Action), "evolution.promote") {
		if cleanupErr := o.discardPluginCandidateForRejectedApproval(ctx, updated); cleanupErr != nil {
			return updated, fmt.Errorf("rsi: cleanup rejected plugin candidate: %w", cleanupErr)
		}
	}
	return updated, nil
}

func (o *rsiOrchestrator) setPromotionState(ctx context.Context, approval RSIApprovalRecord, expected, next, originalError string) (RSIApprovalRecord, error) {
	broker, err := o.approvalBroker()
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	if err := broker.SetPromotionOutcome(ctx, approval.ID, expected, next, originalError); err != nil {
		current, _ := broker.Get(approval.ID)
		return rsiApprovalFromRequest(current), err
	}
	updated, err := broker.Get(approval.ID)
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	return rsiApprovalFromRequest(updated), nil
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

// recoverInterruptedPromotions 在启动时对账所有停留在 applying 的已批准晋升。
// 只有在权威绑定回读确认计划已实际生效时，才放行幂等提交路径完成 CAS 与
// Champion 切换；否则把审批显式标记为 unknown 并保留「进程重启」原始原因。
// 不依赖内存会话推断结果，也不会重复应用已生效的绑定。
func (o *rsiOrchestrator) recoverInterruptedPromotions(ctx context.Context) {
	if o == nil {
		return
	}
	broker, err := o.approvalBroker()
	if err != nil {
		o.initializationError = errors.Join(o.initializationError, err)
		return
	}
	for _, item := range broker.All("") {
		if item.Action != "evolution.promote" || item.Status != approvalexec.ApprovalStatusApproved || item.Consumed || item.PromotionState != "applying" {
			continue
		}
		rec := rsiApprovalFromRequest(item)
		var pending RSIPendingPromotion
		if parseErr := json.Unmarshal([]byte(rec.PromotionJSON), &pending); parseErr != nil {
			o.markInterruptedPromotionUnknown(ctx, broker, rec, fmt.Errorf("rsi: decode interrupted promotion plan: %w", parseErr))
			continue
		}
		pending.fillPendingPromotionIdentity()
		if !o.interruptedPromotionObservedApplied(pending) {
			o.markInterruptedPromotionUnknown(ctx, broker, rec, errors.New("rsi: process restarted while promotion was applying; outcome requires verification"))
			continue
		}
		storedCandidate, getErr := o.evolutionStore.Get(pending.Candidate.ID)
		if getErr == nil && storedCandidate.State == interaction.EvolutionPromoted {
			if convergeErr := o.convergeAppliedInterruptedPromotion(ctx, broker, rec, pending); convergeErr != nil {
				o.markInterruptedPromotionUnknown(ctx, broker, rec, fmt.Errorf("rsi: process restarted while promotion was applying; converge failed: %w", convergeErr))
			}
			continue
		}
		// 绑定已回读确认生效但 candidate CAS 尚未落盘：放行幂等提交路径补完。
		if rearmed := broker.SetPromotionOutcome(ctx, rec.ID, "applying", "ready", ""); rearmed != nil {
			o.initializationError = errors.Join(o.initializationError, fmt.Errorf("rsi: rearm interrupted promotion %s: %w", rec.ID, rearmed))
			continue
		}
		armed, getErr := broker.Get(rec.ID)
		if getErr != nil {
			o.initializationError = errors.Join(o.initializationError, fmt.Errorf("rsi: reload interrupted promotion %s: %w", rec.ID, getErr))
			continue
		}
		if _, _, execErr := o.executeApprovedPromotion(ctx, rsiApprovalFromRequest(armed)); execErr != nil {
			o.markInterruptedPromotionUnknown(ctx, broker, rec, fmt.Errorf("rsi: process restarted while promotion was applying; resume failed: %w", execErr))
		}
	}
}

// convergeAppliedInterruptedPromotion 处理「绑定与 candidate CAS 都已落盘、
// 只差审批收尾」的中断：对齐 Champion 后直接把审批置为 applied_unverified，
// 不再重放绑定。
func (o *rsiOrchestrator) convergeAppliedInterruptedPromotion(ctx context.Context, broker *approvalexec.ApprovalBroker, rec RSIApprovalRecord, pending RSIPendingPromotion) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if pending.UserOverrideGeneration != o.userOverrideGeneration[pending.TargetID] {
		return fmt.Errorf("%w: 用户已显式回退目标 %s，中断晋升 %s 不得继续收敛", interaction.ErrEvolutionVersion, pending.TargetID, pending.Candidate.ID)
	}
	expectedRev := uint64(0)
	if pending.ExpectedRevision != nil {
		expectedRev = *pending.ExpectedRevision
	}
	current, aligned := o.championTable.Lookup(pending.TargetID)
	if !aligned || current.Version != pending.SourceRev || current.Digest != pending.Candidate.SnapshotHash {
		if o.championTable.CurrentRevision() != expectedRev {
			return fmt.Errorf("%w: champion revision changed after interrupted apply: expected %d, actual %d", interaction.ErrEvolutionVersion, expectedRev, o.championTable.CurrentRevision())
		}
		next := promotioncore.Champion{
			ID:         pending.TargetID,
			Version:    pending.SourceRev,
			Digest:     pending.Candidate.SnapshotHash,
			Generation: fmt.Sprintf("gen-%d", expectedRev+1),
		}
		if err := o.championTable.Switch(expectedRev, next); err != nil {
			return err
		}
		if err := o.recordChampionVersion(pending.TargetID, next.Version, next.Digest); err != nil {
			return err
		}
	}
	if err := o.persistStateLocked(); err != nil {
		return err
	}
	armed, err := broker.Get(rec.ID)
	if err != nil {
		return err
	}
	if _, err := o.setPromotionState(ctx, rsiApprovalFromRequest(armed), "applying", "applied_unverified", ""); err != nil {
		return err
	}
	return nil
}

func (o *rsiOrchestrator) markInterruptedPromotionUnknown(ctx context.Context, broker *approvalexec.ApprovalBroker, rec RSIApprovalRecord, cause error) {
	if err := broker.SetPromotionOutcome(ctx, rec.ID, "applying", "unknown", cause.Error()); err != nil {
		o.initializationError = errors.Join(o.initializationError, fmt.Errorf("rsi: mark interrupted promotion %s unknown: %w", rec.ID, err))
	}
}

// interruptedPromotionObservedApplied 按冻结计划声明的绑定类别回读权威状态。
// 任一类别无法确认已生效都返回 false，由调用方落入明确失败而不是猜测成功。
func (o *rsiOrchestrator) interruptedPromotionObservedApplied(pending RSIPendingPromotion) bool {
	if o == nil {
		return false
	}
	kind := strings.ToLower(strings.TrimSpace(pending.BindingKind))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(pending.Candidate.TargetKind))
	}
	switch kind {
	case interaction.EvolutionTargetKindStrategy:
		if pending.TargetID == interaction.ToolRankingStrategyTarget && o.kernelContainer != nil && o.kernelContainer.ToolFacade != nil && o.kernelContainer.ToolFacade.RankingPolicy() != nil {
			want := strings.TrimSpace(pending.Candidate.ID) + "@" + strings.TrimSpace(pending.Candidate.TargetRevision)
			if got := o.kernelContainer.ToolFacade.RankingPolicy().Snapshot().Version; got == want {
				return true
			}
		}
		if cfg, ok := o.strategyLoader.Active(pending.TargetID); ok && cfg.Version == strings.TrimSpace(pending.SourceRev) {
			return true
		}
		return false
	case interaction.EvolutionTargetKindPlugin:
		o.mu.Lock()
		active, ok := o.pluginActiveBindings[pending.TargetID]
		o.mu.Unlock()
		return ok && strings.TrimSpace(active.CandidateID) == strings.TrimSpace(pending.Candidate.ID) && strings.TrimSpace(active.RuntimeInstanceID) != ""
	case interaction.EvolutionTargetKindSkill:
		binding, ok := o.skillBindingSnapshot(pending.TargetID)
		return ok && binding.InstalledByRSI && strings.TrimSpace(binding.CandidateID) == strings.TrimSpace(pending.Candidate.ID) && strings.TrimSpace(binding.ExtensionID) != ""
	default:
		return false
	}
}

func (o *rsiOrchestrator) ListApprovals(ctx context.Context, spaceID string) ([]RSIApprovalRecord, error) {
	if o == nil {
		return nil, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	broker, err := o.approvalBroker()
	if err != nil {
		return nil, err
	}
	items := broker.List(strings.TrimSpace(spaceID), "")
	out := make([]RSIApprovalRecord, 0, len(items))
	for _, item := range items {
		out = append(out, rsiApprovalFromRequest(item))
	}
	return out, nil
}

func (o *rsiOrchestrator) listPendingApprovalsLocked(spaceID string) ([]RSIApprovalRecord, error) {
	broker, err := o.approvalBroker()
	if err != nil {
		return nil, err
	}
	items := broker.List(strings.TrimSpace(spaceID), "")
	out := make([]RSIApprovalRecord, 0, len(items))
	for _, item := range items {
		if item.Status == approvalexec.ApprovalStatusPending && !item.Consumed {
			out = append(out, rsiApprovalFromRequest(item))
		}
	}
	return out, nil
}

func (o *rsiOrchestrator) loadApprovalLocked(ctx context.Context, approvalID string) (RSIApprovalRecord, error) {
	broker, err := o.approvalBroker()
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	request, err := broker.Get(approvalID)
	if err != nil {
		return RSIApprovalRecord{}, fmt.Errorf("%w: %s", ErrRSIApprovalInvalid, approvalID)
	}
	return rsiApprovalFromRequest(request), nil
}

func (o *rsiOrchestrator) consumeVerifiedApproval(ctx context.Context, approvalID, spaceID, action, target, argumentsHash string) (RSIApprovalRecord, error) {
	approvalID = strings.TrimSpace(approvalID)
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		spaceID = "default"
	}
	broker, err := o.approvalBroker()
	if err != nil {
		return RSIApprovalRecord{}, err
	}
	current, err := broker.Get(approvalID)
	if err != nil {
		return RSIApprovalRecord{}, fmt.Errorf("%w: %s", ErrRSIApprovalInvalid, approvalID)
	}
	rec := rsiApprovalFromRequest(current)
	if rec.SpaceID != spaceID || rec.Action != action || rec.Target != target || rec.ArgumentsHash != argumentsHash {
		return RSIApprovalRecord{}, fmt.Errorf("%w: approval context mismatch", ErrRSIApprovalInvalid)
	}
	if rec.Status != "approved" || rec.Consumed || strings.TrimSpace(rec.ResolvedBy) == "" {
		return RSIApprovalRecord{}, fmt.Errorf("%w: status=%s consumed=%t", ErrRSIApprovalInvalid, rec.Status, rec.Consumed)
	}
	consumed, err := broker.Consume(ctx, approvalID, approvalexec.ApprovalActor{ID: rec.ResolvedBy, PrincipalType: rec.ResolvedByType})
	if err != nil {
		return RSIApprovalRecord{}, fmt.Errorf("%w: %v", ErrRSIApprovalInvalid, err)
	}
	return rsiApprovalFromRequest(consumed), nil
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
	var hooks coresystem.SettingApplyHooks
	if o.settingsCatalog != nil {
		hooks = coresystem.SettingApplyHooks{
			NotifyApplied:     o.settingsCatalog.NotifyApplied,
			ReadConsumerState: o.settingsCatalog.ReadConsumerState,
		}
	}
	applyResult, err := coresystem.ApplySettingPlanAndConsume(ctx, o.settingsStore, coresystem.SettingPlan{
		Key:              key,
		ExpectedRevision: targetRevision,
		TargetValue:      normalizedValue,
	}, hooks)
	response := RSISelfControlResponse{WriteStatus: applyResult.WriteStatus, ApplyResult: applyResult, Intent: intent, UtteranceDecision: utterDecision}
	if err != nil {
		return response, err
	}
	if o.settingsCatalog != nil && applyResult.WriteStatus == "verified" {
		if state, ok, stateErr := o.settingsCatalog.ReadConsumerState(ctx, key); stateErr == nil && ok {
			response.ConsumerState = state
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
			consumerState, hasState, stateErr := o.settingsCatalog.ReadConsumerState(ctx, effect.Target)
			if stateErr != nil {
				return workspace.UndoOutcomeUnknown, stateErr
			}
			if hasState && consumerState != consumerTarget {
				return workspace.UndoOutcomeUnknown, fmt.Errorf("%w: key=%q consumer state=%q restored=%q", coresystem.ErrSettingVerifyFailed, effect.Target, consumerState, consumerTarget)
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

// RSIPreAuthorizationRequest 是用户或可信服务授予预授权的请求。Target 支持 "*"，
// Scope 为空时按进化周期写操作的 scope（strategy）处理。
type RSIPreAuthorizationRequest struct {
	SpaceID     string    `json:"spaceId"`
	TargetKind  string    `json:"targetKind,omitempty"`
	Target      string    `json:"target"`
	Permissions []string  `json:"permissions,omitempty"`
	MaxBudget   int       `json:"maxBudget"`
	Scope       string    `json:"scope"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

func (o *rsiOrchestrator) rejectCandidatePrincipal(actorType, action string) error {
	if strings.EqualFold(strings.TrimSpace(actorType), "candidate") {
		return fmt.Errorf("%w: %s", ErrRSIPreAuthGrantForbidden, action)
	}
	return nil
}

// GrantPreAuthorization 由用户或可信服务签发预授权。候选主体一律拒绝，且不允许
// 通过伪造 actorType 绕过：NewPreAuthorization 会再次校验授予主体类型。
func (o *rsiOrchestrator) GrantPreAuthorization(ctx context.Context, req RSIPreAuthorizationRequest, actorID, actorType, sessionID string) (interaction.PreAuthorization, error) {
	if o == nil {
		return interaction.PreAuthorization{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return interaction.PreAuthorization{}, err
	}
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return interaction.PreAuthorization{}, fmt.Errorf("%w: actorId is required", ErrRSIApprovalInvalid)
	}
	if err := o.rejectCandidatePrincipal(actorType, "grant"); err != nil {
		return interaction.PreAuthorization{}, err
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		return interaction.PreAuthorization{}, fmt.Errorf("%w: spaceId is required", ErrRSIApprovalInvalid)
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		return interaction.PreAuthorization{}, fmt.Errorf("%w: target is required", ErrRSIApprovalInvalid)
	}
	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		scope = rsiPromotionScopeKey
	}
	targetKind := strings.ToLower(strings.TrimSpace(req.TargetKind))
	activatedAt := time.Now().UTC()
	expiresAt := req.ExpiresAt
	session := strings.TrimSpace(sessionID)
	if session == "" {
		session = "unset"
	}
	id := fmt.Sprintf("preauth-%s-%d", session, activatedAt.UnixNano())
	preAuth, err := interaction.NewPreAuthorization(id, spaceID, targetKind, target, scope, actorID, actorType, req.Permissions, req.MaxBudget, activatedAt, expiresAt)
	if err != nil {
		return interaction.PreAuthorization{}, err
	}
	o.mu.Lock()
	if o.preAuthorizations == nil {
		o.preAuthorizations = make(map[string]interaction.PreAuthorization)
	}
	o.preAuthorizations[preAuth.ID] = preAuth
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	if persistErr != nil {
		o.mu.Lock()
		delete(o.preAuthorizations, preAuth.ID)
		o.mu.Unlock()
		return interaction.PreAuthorization{}, fmt.Errorf("rsi: persist pre-authorization: %w", persistErr)
	}
	return preAuth, nil
}

// RevokePreAuthorization 立即撤销预授权。撤销后 Allows 会对新晋升返回
// ErrPreAuthorizationRevoked；已发生的晋升不受影响。
func (o *rsiOrchestrator) RevokePreAuthorization(ctx context.Context, preAuthID, spaceID, actorID, actorType, reason string) (interaction.PreAuthorization, error) {
	if o == nil {
		return interaction.PreAuthorization{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return interaction.PreAuthorization{}, err
	}
	preAuthID = strings.TrimSpace(preAuthID)
	spaceID = strings.TrimSpace(spaceID)
	actorID = strings.TrimSpace(actorID)
	if preAuthID == "" || spaceID == "" || actorID == "" {
		return interaction.PreAuthorization{}, fmt.Errorf("%w: preAuthId, spaceId and actorId are required", ErrRSIPreAuthNotFound)
	}
	if err := o.rejectCandidatePrincipal(actorType, "revoke"); err != nil {
		return interaction.PreAuthorization{}, err
	}
	o.mu.Lock()
	current, ok := o.preAuthorizations[preAuthID]
	if !ok || current.SpaceID != spaceID {
		o.mu.Unlock()
		return interaction.PreAuthorization{}, fmt.Errorf("%w: preAuthId=%s spaceId=%s", ErrRSIPreAuthNotFound, preAuthID, spaceID)
	}
	previous := current
	if !current.Revoked {
		current = current.RevokedCopy(reason, time.Now().UTC())
		o.preAuthorizations[preAuthID] = current
	}
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		// 持久化失败时回滚内存状态，避免重启后已被撤销的授权死而复生。
		o.preAuthorizations[preAuthID] = previous
	}
	o.mu.Unlock()
	if persistErr != nil {
		return interaction.PreAuthorization{}, fmt.Errorf("rsi: persist pre-authorization revocation: %w", persistErr)
	}
	return current, nil
}

// ListPreAuthorizations 返回指定空间内的全部预授权（含已撤销），按 ID 排序。
func (o *rsiOrchestrator) ListPreAuthorizations(ctx context.Context, spaceID string) ([]interaction.PreAuthorization, error) {
	if o == nil {
		return nil, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]interaction.PreAuthorization, 0)
	for _, item := range o.preAuthorizations {
		if item.SpaceID == strings.TrimSpace(spaceID) {
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
