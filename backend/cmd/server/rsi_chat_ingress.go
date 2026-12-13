package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/chat"
	coredecision "github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/interaction"
	"strings"
	"time"
)

func buildRSIChatObservation(scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) (*coredecision.Observation, error) {
	if strings.TrimSpace(scope.CharacterID) == "" || strings.TrimSpace(requestID) == "" {
		return nil, errors.New("rsi: chat observation requires character and request identity")
	}
	evidence, err := json.Marshal(struct {
		UserMessage    string `json:"userMessage"`
		AssistantReply string `json:"assistantReply"`
	}{UserMessage: userMessage, AssistantReply: assistantReply})
	if err != nil {
		return nil, fmt.Errorf("rsi: encode chat observation: %w", err)
	}
	outcome := coredecision.ObservationOutcomeSucceeded
	var obsErr *coredecision.ObservationError
	if turnErr != nil {
		outcome = coredecision.ObservationOutcomeFailed
		obsErr = &coredecision.ObservationError{Code: "CHAT_TURN_FAILED", Message: turnErr.Error()}
	}
	return &coredecision.Observation{
		Version:        coredecision.ObservationVersionV1,
		ID:             "chat-request-" + strings.TrimSpace(requestID) + "-" + string(outcome),
		InteractionID:  strings.TrimSpace(turnID),
		RequestID:      strings.TrimSpace(requestID),
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		Kind:           coredecision.ObservationKindToolResult,
		TargetKind:     coredecision.ObservationTargetTool,
		Outcome:        outcome,
		ToolID:         "chat.ingress",
		Evidence: coredecision.ObservationEvidence{
			Structured: evidence,
			Error:      obsErr,
			Metadata:   map[string]any{"userMessageId": userMessageID, "executionId": executionID},
		},
		ObservedAt: time.Now().UTC(),
	}, nil
}

// evolutionReceiptCampaignStatus 把真实 campaign 状态映射成回执状态。关闭自动进化时
// queued 表示"已入队但不会被调度推进"，与 StepCampaign 的 auto_evolve_disabled defer 码一致。
func evolutionReceiptCampaignStatus(campaignStatus string, autoEvolveEnabled bool) string {
	switch strings.ToLower(strings.TrimSpace(campaignStatus)) {
	case string(CampaignStatusQueued):
		if !autoEvolveEnabled {
			return EvolutionReceiptAutoEvolveDisabled
		}
		return EvolutionReceiptAccepted
	case string(CampaignStatusRunning):
		return EvolutionReceiptRunning
	case string(CampaignStatusFailed):
		return EvolutionReceiptFailed
	case string(CampaignStatusWaitingApproval):
		return EvolutionReceiptWaitingApproval
	case string(CampaignStatusCompleted), string(CampaignStatusAppliedUnverified):
		return EvolutionReceiptApplied
	case string(CampaignStatusPaused):
		return EvolutionReceiptPaused
	case string(CampaignStatusCancelled):
		return EvolutionReceiptCancelled
	default:
		return EvolutionReceiptUnknown
	}
}

// newEvolutionIngressReceipt 从 submitResolvedGoal 的真实结果构造回执；没有目标提交时返回零值。
func newEvolutionIngressReceipt(result rsiGoalSubmissionResult, autoEvolveEnabled bool) EvolutionIngressReceipt {
	if result.ReusedCapability != nil {
		return EvolutionIngressReceipt{
			Status:           EvolutionReceiptCapabilityReused,
			CapabilityReused: true,
			CapabilityID:     result.ReusedCapability.CapabilityID,
			TargetKind:       result.ReusedCapability.Kind,
			TargetID:         result.ReusedCapability.CapabilityID,
		}
	}
	if result.Goal.ID == "" {
		return EvolutionIngressReceipt{}
	}
	receipt := EvolutionIngressReceipt{
		GoalID:          result.Goal.ID,
		GoalStatus:      string(result.Goal.Status),
		TargetKind:      result.Goal.TargetKind,
		TargetID:        result.Goal.TargetID,
		Created:         result.GoalCreated,
		CampaignCreated: result.CampaignCreated,
	}
	if result.Campaign != nil {
		snapshot := *result.Campaign
		receipt.CampaignID = snapshot.ID
		receipt.CampaignStatus = snapshot.Status
		receipt.Queued = snapshot.Status == string(CampaignStatusQueued) || snapshot.Status == string(CampaignStatusPaused)
		receipt.Status = evolutionReceiptCampaignStatus(snapshot.Status, autoEvolveEnabled)
		if receipt.Status == EvolutionReceiptAutoEvolveDisabled {
			receipt.DeferCode = "auto_evolve_disabled"
		}
		return receipt
	}
	if result.Goal.Status == interaction.EvolutionPendingTarget {
		receipt.Status = EvolutionReceiptPendingTarget
		return receipt
	}
	receipt.Status = string(result.Goal.Status)
	return receipt
}

// ObserveChatTurn 保持既有错误口径，仅在不关心回执的调用方使用。
func (o *rsiOrchestrator) ObserveChatTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) error {
	_, err := o.observeChatTurn(ctx, scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr, true)
	return err
}

// ObserveChatTurnWithReceipt 在观察聊天轮次的同时返回结构化进化回执，供 ingress 附在响应扩展字段。
func (o *rsiOrchestrator) ObserveChatTurnWithReceipt(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) (EvolutionIngressReceipt, error) {
	return o.observeChatTurnWithReceipt(ctx, scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr, true)
}

func (o *rsiOrchestrator) observeChatTurnWithReceipt(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error, directUser bool) (EvolutionIngressReceipt, error) {
	return o.observeChatTurn(ctx, scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr, directUser)
}

func (o *rsiOrchestrator) observeChatTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error, directUser bool) (EvolutionIngressReceipt, error) {
	if o == nil || o.reflection == nil {
		return EvolutionIngressReceipt{}, errors.New("rsi: reflection service unavailable")
	}
	if err := ctx.Err(); err != nil {
		return EvolutionIngressReceipt{}, err
	}
	obs, err := buildRSIChatObservation(scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr)
	if err != nil {
		return EvolutionIngressReceipt{}, err
	}

	var submission rsiGoalSubmissionResult
	var goalErr error
	if directUser && turnErr == nil && strings.TrimSpace(userMessage) != "" && o.evolutionStore != nil {
		submission, goalErr = o.commitEvolutionGoalFromTurn(ctx, scope, requestID, turnID, userMessageID, userMessage)
	}
	receipt := newEvolutionIngressReceipt(submission, o.IsAutoEvolveEnabled())

	if !o.IsAutoReflectEnabled() {
		rec := RSIReflectionRecord{
			ID:            obs.ID,
			ScopeKey:      interaction.NewReflectionScopeKey(scope).String(),
			Suppressed:    true,
			TriggerReason: "disabled by rsi.auto_reflect=false",
			RecordedAt:    time.Now().UTC().Format(time.RFC3339),
		}
		o.mu.Lock()
		o.reflectionHistory = append(o.reflectionHistory, rec)
		persistErr := o.persistStateLocked()
		if persistErr != nil {
			o.persistenceError = persistErr.Error()
		}
		o.mu.Unlock()
		return receipt, errors.Join(goalErr, persistErr)
	}

	res, err := o.reflection.ProcessReflection(ctx, interaction.ReflectionProcessInput{
		Scope:       scope,
		Observation: obs,
		Now:         time.Now().UTC(),
	})
	rec := buildReflectionRecord(obs.ID, scope, res, err)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reflectionHistory = append(o.reflectionHistory, rec)
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
	return receipt, errors.Join(goalErr, err, persistErr)
}

// submitResolvedGoal 是用户目标的共享提交内核：目标解析 → 持久化目标 → CAS 补全目标 →
// 可选 continuity 关联 → 入队 campaign。ThreadID 只是可选关联，不再是入队前置条件；
// 只有已解析且处于 proposed 的目标才进入队列。SourceRequestID 幂等去重由 UpsertGoalFromOrigin 保证。
func (o *rsiOrchestrator) submitResolvedGoal(ctx context.Context, in rsiGoalSubmission) (rsiGoalSubmissionResult, error) {
	if o == nil || o.evolutionStore == nil {
		return rsiGoalSubmissionResult{}, errors.New("rsi: evolution store unavailable")
	}
	spaceScope := strings.TrimSpace(in.SpaceID)
	if spaceScope == "" {
		return rsiGoalSubmissionResult{}, errors.New("rsi: authenticated space is required for evolution goal")
	}
	objective := strings.TrimSpace(in.Objective)
	if objective == "" {
		return rsiGoalSubmissionResult{}, errors.New("rsi: goal objective is required")
	}
	scope := strings.TrimSpace(in.Scope)
	if scope == "" {
		scope = "space:" + spaceScope
	}
	var refs []string
	if messageID := strings.TrimSpace(in.UserMessageID); messageID != "" {
		refs = append(refs, messageID)
	}
	if requestID := strings.TrimSpace(in.RequestID); requestID != "" {
		refs = append(refs, "request:"+requestID)
	}
	resolution := o.resolveGoalSubmissionTarget(objective, scope, in.TargetKindHint, in.TargetIDHint)
	var requirements *RSICapabilityRequirement
	plan := o.planCapabilityDiscoveryFirst(ctx, in, scope, resolution)
	if plan.err != nil {
		return rsiGoalSubmissionResult{}, plan.err
	}
	if plan.reuse != nil {
		return rsiGoalSubmissionResult{ReusedCapability: plan.reuse}, nil
	}
	resolution = plan.resolution
	requirements = plan.requirements
	if requirements != nil {
		refs = append(refs, rsiRequirementRef(*requirements))
	}
	goalInput := interaction.EvolutionGoal{
		OriginType:      strings.TrimSpace(in.OriginType),
		SpaceID:         spaceScope,
		CharacterID:     in.CharacterID,
		ConversationID:  in.ConversationID,
		SourceRequestID: strings.TrimSpace(in.RequestID),
		SourceTurnID:    strings.TrimSpace(in.TurnID),
		UserMessageID:   strings.TrimSpace(in.UserMessageID),
		Objective:       objective,
		Scope:           scope,
		EvidenceRefs:    refs,
	}
	if requirements != nil {
		goalInput.BudgetRef = RSICapabilityRequirementContract
	}
	if resolution.Resolved {
		goalInput.TargetKind = resolution.TargetKind
		goalInput.TargetID = resolution.TargetID
	} else {
		goalInput.Status = interaction.EvolutionPendingTarget
	}
	goal, goalCreated, err := o.evolutionStore.UpsertGoalFromOrigin(ctx, goalInput)
	if err != nil {
		return rsiGoalSubmissionResult{}, err
	}
	if resolution.Resolved && (goal.Status == interaction.EvolutionPendingTarget || (goal.Status == interaction.EvolutionProposed && strings.TrimSpace(goal.TargetID) == "")) {
		goal, err = o.evolutionStore.ResolveGoalTarget(ctx, goal.ID, spaceScope, goal.Revision, interaction.EvolvableTarget{Kind: resolution.TargetKind, ID: resolution.TargetID}, scope)
		if err != nil {
			return rsiGoalSubmissionResult{}, err
		}
	}
	var evidenceErr, enqueueErr error
	if threadID := strings.TrimSpace(in.ThreadID); threadID != "" {
		goal, evidenceErr = o.evolutionStore.AddGoalEvidence(ctx, goal.ID, spaceScope, "continuity:"+threadID)
	}
	result := rsiGoalSubmissionResult{Goal: goal, GoalCreated: goalCreated}
	if goal.Status == interaction.EvolutionProposed && strings.TrimSpace(goal.TargetKind) != "" && strings.TrimSpace(goal.TargetID) != "" {
		runner := o.CampaignRunner()
		if runner == nil {
			enqueueErr = errors.New("rsi: campaign runner unavailable for user goal")
		} else {
			campaign, created, err := runner.EnqueueGoal(ctx, goal)
			if err != nil {
				enqueueErr = err
			} else {
				snapshot := campaign
				if requirements != nil {
					stamped, stampErr := o.stampCampaignCapabilityRequirement(ctx, snapshot.ID, snapshot.SpaceID, *requirements)
					if stampErr != nil {
						enqueueErr = stampErr
					} else {
						snapshot.CheckpointJSON = stamped
					}
				}
				result.Campaign = &snapshot
				result.CampaignCreated = created
			}
		}
	}
	return result, errors.Join(evidenceErr, enqueueErr)
}

// resolveGoalSubmissionTarget 优先采用可校验的结构化目标提示，否则回落到文本解析。
// 非法提示（例如 knowledge 类）不会直接落库，而是继续走 R01-01 的解析链。
func (o *rsiOrchestrator) resolveGoalSubmissionTarget(objective, scope, targetKindHint, targetIDHint string) RSIGoalTargetResolution {
	kind := strings.ToLower(strings.TrimSpace(targetKindHint))
	id := strings.TrimSpace(targetIDHint)
	if kind != "" && id != "" {
		if normalized, err := interaction.ValidateEvolvableTarget(interaction.EvolvableTarget{Kind: kind, ID: id}); err == nil {
			return RSIGoalTargetResolution{Resolved: true, TargetKind: normalized.Kind, TargetID: normalized.ID, Scope: scope, Contract: goalTargetContract(normalized.Kind)}
		}
	}
	return o.resolveChatGoalTarget(objective, scope)
}

// sourceTrustFromScope 把入口可信来源分级映射为 chat.SourceTrust。
// 空值保持历史行为（本地 UI/可信设备直连观察入口）；只有 direct_user 才允许提交目标，
// 引用文本与其它非直接来源一律按聊天数据处理，避免渠道对端文字创建用户目标。
func sourceTrustFromScope(source string) chat.SourceTrust {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "", string(chat.TrustDirectUser):
		return chat.TrustDirectUser
	case string(chat.TrustToolOutput), string(chat.TrustPlugin), string(chat.TrustSystem):
		return chat.SourceTrust(strings.ToLower(strings.TrimSpace(source)))
	default:
		return chat.TrustQuotedText
	}
}

// commitEvolutionGoalFromTurn 是聊天进化目标的统一提交入口：分类 → submitResolvedGoal
// （目标解析 → 持久化目标 → 可选 continuity 关联 → 入队 campaign）。
// ThreadID 只是可选关联，不再是入队前置条件；只有已解析且处于 proposed 的目标才进入队列。
// 返回真实提交结果供回执使用；非进化意图或不可执行时返回零值且不产生错误。
func (o *rsiOrchestrator) commitEvolutionGoalFromTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, userMessage string) (rsiGoalSubmissionResult, error) {
	if o == nil || o.evolutionStore == nil {
		return rsiGoalSubmissionResult{}, errors.New("rsi: evolution store unavailable")
	}
	intent, err := chat.ClassifyInteraction(ctx, chat.InteractionInput{
		Text:   userMessage,
		Source: sourceTrustFromScope(scope.Source),
		Scope:  chat.ScopeConversation,
	})
	if err != nil {
		return rsiGoalSubmissionResult{}, err
	}
	if intent.Class != chat.ClassEvolve || !intent.Actionable {
		return rsiGoalSubmissionResult{}, nil
	}
	return o.submitResolvedGoal(ctx, rsiGoalSubmission{
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		ThreadID:       scope.ThreadID,
		RequestID:      requestID,
		TurnID:         turnID,
		UserMessageID:  userMessageID,
		OriginType:     "user_explicit",
		Objective:      userMessage,
	})
}

func (o *rsiOrchestrator) TriggerReflection(ctx context.Context, req RSIReflectRequest) (RSIReflectionRecord, error) {
	if o == nil {
		return RSIReflectionRecord{}, errors.New("rsi: orchestrator unavailable")
	}
	scope := req.Scope
	if strings.TrimSpace(scope.SpaceID) == "" {
		scope.SpaceID = "default"
	}
	if strings.TrimSpace(scope.CharacterID) == "" {
		scope.CharacterID = "default-companion"
	}
	if strings.TrimSpace(scope.ConversationID) == "" {
		scope.ConversationID = "rsi-reflection-console"
	}
	obsID := strings.TrimSpace(req.Observation)
	if obsID == "" {
		obsID = fmt.Sprintf("reflect-%d", time.Now().UTC().UnixNano())
	}
	outcome := coredecision.ObservationOutcomeSucceeded
	if strings.EqualFold(strings.TrimSpace(req.Outcome), string(coredecision.ObservationOutcomeFailed)) {
		outcome = coredecision.ObservationOutcomeFailed
	}
	toolID := strings.TrimSpace(req.ToolID)
	if toolID == "" {
		toolID = "rsi.reflection"
	}
	now := time.Now().UTC()
	if req.Force {
		now = now.Add(24 * time.Hour)
	}
	obs := &coredecision.Observation{
		Version:        coredecision.ObservationVersionV1,
		ID:             obsID,
		InteractionID:  obsID,
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		Kind:           coredecision.ObservationKindToolResult,
		TargetKind:     coredecision.ObservationTargetTool,
		Outcome:        outcome,
		ToolID:         toolID,
		Evidence: coredecision.ObservationEvidence{
			Contents: []coredecision.ObservationContent{{Kind: coredecision.ObservationContentText, Text: strings.TrimSpace(req.Summary)}},
		},
		ObservedAt: now,
	}
	res, err := o.reflection.ProcessReflection(ctx, interaction.ReflectionProcessInput{
		Scope:       scope,
		Observation: obs,
		Now:         now,
	})
	rec := buildReflectionRecord(obsID, scope, res, err)
	o.mu.Lock()
	o.reflectionHistory = append(o.reflectionHistory, rec)
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	return rec, errors.Join(err, persistErr)
}

func buildReflectionRecord(obsID string, scope interaction.InteractionScope, res interaction.ReflectionProcessResult, err error) RSIReflectionRecord {
	kinds := make([]string, 0, len(res.TriggerKinds))
	for _, kind := range res.TriggerKinds {
		kinds = append(kinds, string(kind))
	}
	rec := RSIReflectionRecord{
		ID:            obsID,
		ScopeKey:      interaction.NewReflectionScopeKey(scope).String(),
		Triggered:     res.Triggered,
		TriggerKinds:  kinds,
		Suppressed:    res.Suppressed,
		TriggerReason: res.TriggerReason,
		CandidateID:   res.CandidateID,
		Significant:   res.Significant,
		Approved:      res.Approved,
		Escalated:     res.Escalated,
		OutboxEventID: res.OutboxEventID,
		RecordedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if err != nil {
		rec.Error = err.Error()
	}
	return rec
}
