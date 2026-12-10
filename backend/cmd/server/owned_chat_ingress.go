package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/continuity"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/interaction"
)

type ownedIngressActive struct {
	owner interaction.EntryOwner
	scope interaction.InteractionScope
}

type ownedChatIngress struct {
	services *AppServices
	coreID   string
	mu       sync.Mutex
	active   map[string]ownedIngressActive
}

func newOwnedChatIngress(services *AppServices, coreID string) *ownedChatIngress {
	return &ownedChatIngress{services: services, coreID: coreID, active: map[string]ownedIngressActive{}}
}

func (r *ownedChatIngress) EntryReady() bool {
	return r != nil && r.services != nil && r.services.OwnedBusiness != nil && r.services.DeviceMesh != nil && (r.services.ChatRuntime == nil || r.services.ChatRuntime.IsReady())
}

func (r *ownedChatIngress) owner(ctx context.Context, req *interaction.UnifiedEntryRequest) (interaction.EntryOwner, error) {
	owner, found := interaction.EntryOwnerFromContext(ctx)
	if scope, ok := coordination.FromContext(ctx); ok {
		if err := coordination.ValidateCurrent(ctx); err != nil {
			return owner, err
		}
		owner = interaction.EntryOwner{SpaceID: scope.SpaceID, DeviceID: scope.InitiatorDeviceID, TargetDeviceID: scope.TargetDeviceID, CoreID: scope.CoreID}
		found = true
	} else if actor, ok := auth.FromContext(ctx); ok && actor != nil && actor.SpaceID != "" && actor.DeviceID != "" {
		if found && (owner.SpaceID != actor.SpaceID.String() || owner.DeviceID != actor.DeviceID.String()) {
			return owner, coordination.ErrWrongOwner
		}
		owner.SpaceID, owner.DeviceID, owner.CoreID = actor.SpaceID.String(), actor.DeviceID.String(), r.coreID
		found = true
	}
	if !found || owner.SpaceID == "" || owner.DeviceID == "" || owner.CoreID != r.coreID || req.SpaceID != "" && req.SpaceID != owner.SpaceID {
		return owner, coordination.ErrWrongOwner
	}
	if owner.TargetDeviceID == "" {
		owner.TargetDeviceID = owner.DeviceID
	}
	return owner, nil
}

func (r *ownedChatIngress) ExecuteEntry(ctx context.Context, req *interaction.UnifiedEntryRequest) (*interaction.OrchestrationResult, error) {
	if !r.EntryReady() || req == nil {
		return nil, interaction.ErrOrchestratorNotReady
	}
	owner, err := r.owner(ctx, req)
	if err != nil {
		return nil, err
	}
	if r.services.ContinuityOwner != nil && req.ThreadID == "" && !req.IsInternal && !req.SuppressReplyPersistence {
		replyToMessageID := ""
		if req.ReplyToMessageID != nil {
			replyToMessageID = strings.TrimSpace(*req.ReplyToMessageID)
		}
		hints := []continuity.BindingLookup{
			{Type: "approval", ID: req.ApprovalID},
			{Type: "task_run", ID: req.TaskRunID},
			{Type: "workflow_run", ID: req.WorkflowRunID},
			{Type: "execution", ID: req.ExecutionID},
		}
		req.ThreadID, err = r.services.ContinuityOwner.Resolve(ctx, owner, req.CharacterID, req.ConversationID, req.WorkspaceID, req.Message, replyToMessageID, req.RequestID, continuityOwnerRequestID(req.RequestID+"|continuity-resolve"), hints...)
		if err != nil {
			return nil, err
		}
	}
	attachments, err := ownedIngressAttachments(ctx, req, r.services.Artifact, owner.SpaceID, owner.DeviceID, nil)
	if err != nil {
		return nil, err
	}
	expression, err := json.Marshal(req.ExpressionPlan)
	if err != nil {
		return nil, err
	}
	ctx = business.WithIngress(ctx, business.Ingress{Source: req.Source, Channel: req.Channel, PeerID: req.PeerID, PeerKind: req.PeerKind, ConversationTitle: req.ConversationTitle, SenderName: req.SenderName, SenderID: req.SenderID, MentionNames: req.MentionNames, ReplyExcerpt: req.ReplyExcerpt, SandboxWorkspaceID: req.SandboxWorkspaceID, SandboxRoot: req.SandboxRoot, SandboxAllowNetwork: req.SandboxAllowNetwork, ThreadID: req.ThreadID, SessionID: req.SessionID, DeviceTimezone: req.DeviceTimezone, ProactiveTaskInstruction: req.ProactiveTaskInstruction, ProactiveTimeContext: req.ProactiveTimeContext, ProactiveRecentContext: req.ProactiveRecentContext, ProactiveRelationship: req.ProactiveRelationship, ProactiveEmotion: req.ProactiveEmotion, ProactiveMemory: req.ProactiveMemory, MessageStyle: req.MessageStyle, ExpressionPlan: expression, IsInternal: req.IsInternal, SuppressReplyPersistence: req.SuppressReplyPersistence})
	request := business.Request{SpaceID: owner.SpaceID, DeviceID: owner.DeviceID, TargetDeviceID: owner.TargetDeviceID, CoreID: owner.CoreID, RoleID: req.CharacterID, ConversationID: req.ConversationID, RequestID: req.RequestID, Message: req.Message, PermissionMode: req.PermissionMode, Attachments: attachments, ModelConfigID: req.ModelConfigID, ReasoningEffort: req.ReasoningEffort, ReasoningEnabled: req.ReasoningEnabled, SenderName: req.SenderName, SenderID: req.SenderID, MentionNames: req.MentionNames, ReplyExcerpt: req.ReplyExcerpt, FileURL: req.FileUrl, FileName: req.FileName}
	if req.WorkspaceID != "" {
		workspaceDeviceID := req.WorkspaceDeviceID
		if workspaceDeviceID == "" {
			workspaceDeviceID = owner.TargetDeviceID
		}
		request.PrimaryWorkspaceID = req.WorkspaceID
		request.ProjectWorkspaces = []business.ProjectWorkspace{{
			ID: req.WorkspaceID, DeviceID: workspaceDeviceID, Name: req.WorkspaceName,
			Kind: req.WorkspaceKind, RootURI: req.WorkspaceRootURI,
		}}
	}
	if reference := strings.TrimSpace(req.ReplyExcerpt); reference != "" && (req.ReplyToMessageID == nil || strings.TrimSpace(*req.ReplyToMessageID) == "") {
		request.ExternalQuote = &business.ExternalQuote{SenderName: req.SenderName, Content: reference}
	} else if req.ReplyToMessageID != nil && strings.TrimSpace(*req.ReplyToMessageID) != "" {
		request.Quote, err = r.reviewReplyReference(ctx, request, strings.TrimSpace(*req.ReplyToMessageID))
		if err != nil {
			return nil, err
		}
	}
	activeKey := owner.SpaceID + "\x00" + owner.DeviceID + "\x00" + req.RequestID
	r.mu.Lock()
	if _, exists := r.active[activeKey]; exists {
		r.mu.Unlock()
		return nil, interaction.ErrOrchestratorProcessing
	}
	r.active[activeKey] = ownedIngressActive{owner: owner, scope: interaction.InteractionScope{SpaceID: owner.SpaceID, CharacterID: req.CharacterID, ConversationID: req.ConversationID, Channel: req.Channel, PeerID: req.PeerID, SessionID: req.SessionID, ThreadID: req.ThreadID, RequestID: req.RequestID, Source: req.Source}}
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.active, activeKey); r.mu.Unlock() }()
	started := time.Now()
	response, err := r.services.OwnedBusiness.Run(ctx, request)
	result := &interaction.OrchestrationResult{Outcome: interaction.OutcomeCompleted, Duration: time.Since(started)}
	if err != nil {
		result.Outcome, result.Error = interaction.OutcomeFailed, err.Error()
		if errors.Is(err, business.ErrInterrupted) || errors.Is(err, context.Canceled) {
			result.Outcome = interaction.OutcomeCancelled
		}
		if r.services.RSIRuntime != nil {
			observeErr := r.services.RSIRuntime.ObserveChatTurn(ctx, interaction.InteractionScope{SpaceID: owner.SpaceID, CharacterID: req.CharacterID, ConversationID: req.ConversationID}, req.RequestID, "", "", "", req.Message, "", err)
			if observeErr != nil {
				return result, errors.Join(err, fmt.Errorf("rsi: observe failed chat turn: %w", observeErr))
			}
		}
		return result, err
	}
	if tracker := r.services.WorkbenchTaskTracker; tracker != nil {
		key := ownedParentKey(business.Inference{Scope: response.Scope, ConversationID: response.ConversationID})
		if parent, found, lookupErr := tracker.GetByRequestID(ctx, response.Scope.SpaceID, key); lookupErr != nil {
			return nil, lookupErr
		} else if found && parent != nil {
			result.InteractionID = parent.ID
		}
	}
	result.Response = &interaction.ProcessResponse{ConversationID: response.ConversationID, ThreadID: req.ThreadID, TurnID: response.TurnID, Reply: response.Text, Reasoning: response.Reasoning, CharacterID: response.Scope.RoleID, MessageIDs: []string{response.RequestID + "/user", response.RequestID + "/assistant"}, ForceVoice: response.ForceVoice, RequestID: response.RequestID}
	if response.Suppressed || req.SuppressReplyPersistence {
		result.Response.Reply, result.Response.Reasoning = "", ""
		result.Response.MessageIDs = nil
		result.Response.ForceVoice = false
		return result, nil
	}
	continuityID := ""
	if r.services.ContinuityOwner != nil && req.ThreadID != "" {
		if err := r.services.ContinuityOwner.Observe(ctx, owner, response.Scope.RoleID, req.ThreadID, continuity.ObservePayload{Version: "v1", ThreadID: req.ThreadID, SpaceID: owner.SpaceID, CharacterID: response.Scope.RoleID, ConversationID: response.ConversationID, RequestID: response.RequestID, ExecutionID: response.ExecutionID, UserMessage: req.Message, AssistantReply: response.Text, Source: req.Source}); err != nil {
			return result, fmt.Errorf("回复已保存，持续事项同步失败: %w", err)
		}
		if err := r.services.ContinuityOwner.BindMessages(ctx, owner, response.Scope.RoleID, req.ThreadID, result.Response.MessageIDs); err != nil {
			return result, fmt.Errorf("回复已保存，消息事项绑定失败: %w", err)
		}
		continuityID = req.ThreadID
	}
	if err := ownedIngressResponseOutputs(result.Response, response.Outputs); err != nil {
		return nil, err
	}
	if response.Saved && req.PeerID != "" && req.Channel != "" && !strings.EqualFold(req.Channel, "web") && !strings.EqualFold(req.Channel, "voice") {
		if err := r.services.DeviceMesh.SubmitChannelDelivery(ctx, response.Scope, coordination.ChannelDeliveryRequest{ConversationID: response.ConversationID, RequestID: response.RequestID, Channel: req.Channel, PeerID: req.PeerID, Text: response.Text, Outputs: response.Outputs}); err != nil {
			return result, fmt.Errorf("回复已保存，渠道交付等待重试: %w", err)
		}
	}
	if r.services.RSIRuntime != nil {
		userMessageID := ""
		if response.Saved && response.UserRevision > 0 && len(response.Evidence) > 0 {
			last := response.Evidence[len(response.Evidence)-1]
			if last.Kind == "message" && last.Revision == response.UserRevision {
				userMessageID = last.ID
			}
		}
		entryTrust := ownedIngressSourceTrust(req)
		receipt, observeErr := r.services.RSIRuntime.observeChatTurnWithReceipt(ctx, interaction.InteractionScope{SpaceID: owner.SpaceID, CharacterID: response.Scope.RoleID, ConversationID: response.ConversationID, ThreadID: continuityID, Source: string(entryTrust)}, response.RequestID, response.TurnID, userMessageID, response.ExecutionID, req.Message, response.Text, nil, ownedIngressObservesDirectUser(req, response.Saved))
		if observeErr != nil {
			return result, fmt.Errorf("回复已保存，反思同步失败: %w", observeErr)
		}
		applyOwnedIngressEvolutionReceipt(result, receipt)
	}
	return result, nil
}

// ownedIngressSourceTrust 返回入口请求的可信来源分级。
// 绑定渠道入口由 inbound 处理器显式标记为 quoted_text；缺失标记的既有直连入口
// 保持历史语义，按直接用户处理。
func ownedIngressSourceTrust(req *interaction.UnifiedEntryRequest) interaction.EntryTrust {
	if req == nil {
		return interaction.EntryTrustPeerText
	}
	trust := interaction.EntryTrust(strings.TrimSpace(req.SourceTrust))
	if trust == "" {
		return interaction.EntryTrustDirectUser
	}
	return trust
}

// ownedIngressObservesDirectUser 判定本轮观察是否代表用户直接输入。
// 内部调用与未保存回复不提交目标；引用文本等非直接来源一律不得创建用户目标。
func ownedIngressObservesDirectUser(req *interaction.UnifiedEntryRequest, saved bool) bool {
	return !req.IsInternal && saved && ownedIngressSourceTrust(req).DirectUser()
}

// applyOwnedIngressEvolutionReceipt 把结构化进化回执写入 ingress 响应扩展字段。
// 回执只在真实提交了目标时出现（GoalID 非空），普通聊天不新增字段。
func applyOwnedIngressEvolutionReceipt(result *interaction.OrchestrationResult, receipt EvolutionIngressReceipt) {
	if result == nil || strings.TrimSpace(receipt.GoalID) == "" {
		return
	}
	if result.Extensions == nil {
		result.Extensions = map[string]any{}
	}
	result.Extensions["evolutionReceipt"] = receipt
}

func (r *ownedChatIngress) CancelEntryScope(scope interaction.InteractionScope) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, active := range r.active {
		current := active.scope
		if scope.SpaceID != "" && scope.SpaceID != current.SpaceID || scope.CharacterID != "" && scope.CharacterID != current.CharacterID || scope.ConversationID != "" && scope.ConversationID != current.ConversationID || scope.Channel != "" && scope.Channel != current.Channel || scope.PeerID != "" && scope.PeerID != current.PeerID || scope.SessionID != "" && scope.SessionID != current.SessionID || scope.ThreadID != "" && scope.ThreadID != current.ThreadID || scope.Source != "" && scope.Source != current.Source || scope.RequestID != "" && scope.RequestID != current.RequestID {
			continue
		}
		if r.services.OwnedBusiness.Interrupt(active.owner.SpaceID, active.owner.DeviceID, current.RequestID) {
			count++
		}
	}
	return count
}

func (r *ownedChatIngress) EntryInteractionActive(id string) bool {
	if r.services.WorkbenchTaskTracker != nil {
		if parent, found, err := r.services.WorkbenchTaskTracker.Get(context.Background(), id); err == nil && found && parent != nil && parent.RecoveryDescriptor != nil && parent.RecoveryDescriptor.OwnedTurn != nil {
			id = parent.RecoveryDescriptor.OwnedTurn.RequestID
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, active := range r.active {
		if strings.TrimSpace(id) == active.scope.RequestID {
			return true
		}
	}
	return false
}
