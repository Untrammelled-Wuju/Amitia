package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extensioncontext"
)

type chatEffectsSourceCallKey struct{}

func (p *meshLocalDataPort) CommitOwnedChatEffects(ctx context.Context, scope coordination.ExecutionScope, request coordination.OwnedChatEffectsRequest) error {
	if scope.ResourceOwnerID != p.ownerID || (scope.RoleOwnerID != p.ownerID && scope.RoleOwnerID != scope.CoreID) {
		return coordination.ErrWrongOwner
	}
	if request.ConversationID == "" || !request.Abort && request.MessageID == "" || request.RequestID != scope.RequestID || len(request.ConversationID) > 512 || len(request.ThreadID) > 512 {
		return coordination.ErrRequestConflict
	}
	if err := coordination.ValidateCurrent(ctx); err != nil {
		return err
	}
	ctx = coordination.WithoutAdditionalGuard(ctx)
	if callID, ok := ctx.Value(chatEffectsSourceCallKey{}).(string); ok {
		ctx = coordination.WithAdditionalGuard(ctx, func(current context.Context) error {
			db := p.services.KernelContainer.DeviceRegistry.Database()
			if err := coordination.ValidateSourceCall(current, db, scope.SpaceID, callID); err != nil {
				return err
			}
			return coordination.ValidateSourceAuthority(current, db, scope)
		})
	}
	if err := p.WithSourceRole(ctx, scope, func() error {
		return coordination.CommitCurrent(ctx, func() error { return p.commitOwnedChatEffectsLocked(ctx, scope, request) })
	}); err != nil {
		return fmt.Errorf("群聊回复后处理失败: %w", err)
	}
	return nil
}

func (p *meshLocalDataPort) dispatchTurnCommit(ctx context.Context, request extensioncontext.Request) error {
	if p.services == nil || p.services.KernelContainer.ToolFacade == nil {
		return nil
	}
	provider := newKernelExtensionContextProvider(p.services.KernelContainer.ToolFacade, p.services.KernelContainer.PluginActivation)
	raw, err := provider.Resolve(ctx, "chat.turn.commit", request)
	if err != nil {
		return err
	}
	snapshot, err := extensioncontext.Decode(raw)
	if err != nil {
		return err
	}
	for _, contribution := range snapshot.Contributions {
		if contribution.Error != "" {
			return fmt.Errorf("%s: %s", contribution.Source, contribution.Error)
		}
	}
	return nil
}

func (p *meshLocalDataPort) commitOwnedChatEffectsLocked(ctx context.Context, scope coordination.ExecutionScope, request coordination.OwnedChatEffectsRequest) error {
	if request.Abort {
		message, err := p.store.Get(ctx, "message", request.RequestID+"/assistant")
		if err != nil {
			return err
		}
		if message != nil && !message.Deleted && message.RoleID == coordination.StorageRole(scope, "message") {
			checkpoint, err := p.store.Get(ctx, "checkpoint", "turn/"+request.RequestID)
			if err != nil {
				return err
			}
			var state struct {
				Status string `json:"status"`
			}
			if checkpoint != nil && json.Unmarshal(checkpoint.Body, &state) == nil && state.Status == "completed" {
				return nil
			}
		}
		return p.dispatchTurnCommit(ctx, extensioncontext.Request{
			SpaceID:        p.ownerID,
			CharacterID:    scope.RoleID,
			ConversationID: request.ConversationID,
			RequestID:      request.RequestID,
			TurnID:         scope.TurnID,
			Source:         request.Source,
			IsInternal:     request.IsInternal,
			Phase:          "abort",
			Abort:          true,
			At:             time.Now().UTC(),
		})
	}
	requestBody, err := json.Marshal(request)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(requestBody)
	fingerprint := hex.EncodeToString(digest[:])
	receiptID := "chat-effects/" + request.RequestID
	receipt, err := p.store.Get(ctx, "checkpoint", receiptID)
	if err != nil {
		return err
	}
	if receipt != nil {
		var saved struct {
			Hash string `json:"hash"`
		}
		if receipt.Deleted || receipt.RoleID != scope.RoleID || json.Unmarshal(receipt.Body, &saved) != nil || saved.Hash != fingerprint {
			return coordination.ErrRequestConflict
		}
		return nil
	}
	resource, err := p.store.Get(ctx, "message", request.MessageID)
	if err != nil {
		return err
	}
	if resource == nil || resource.Deleted || resource.RoleID != coordination.StorageRole(scope, "message") {
		return fmt.Errorf("assistant resource: %w", coordination.ErrWrongOwner)
	}
	var assistant struct {
		ConversationID string `json:"conversationId"`
		Role           string `json:"role"`
		Content        string `json:"content"`
		RequestID      string `json:"requestId"`
	}
	if err := json.Unmarshal(resource.Body, &assistant); err != nil {
		return err
	}
	if assistant.Role != "assistant" || assistant.ConversationID != request.ConversationID || assistant.RequestID != request.RequestID {
		return fmt.Errorf("assistant identity: %w", coordination.ErrWrongOwner)
	}
	userMessageID := request.UserMessageID
	if userMessageID == "" {
		userMessageID = request.RequestID + "/user"
	}
	userResource, err := p.store.Get(ctx, "message", userMessageID)
	if err != nil {
		return err
	}
	if userResource == nil || userResource.Deleted || userResource.RoleID != coordination.StorageRole(scope, "message") {
		return fmt.Errorf("user resource: %w", coordination.ErrWrongOwner)
	}
	var current struct {
		Content        string `json:"content"`
		RequestID      string `json:"requestId"`
		ConversationID string `json:"conversationId"`
		Role           string `json:"role"`
	}
	if err := json.Unmarshal(userResource.Body, &current); err != nil {
		return err
	}
	if (request.GroupRoundID == "" && current.RequestID != request.RequestID) || current.ConversationID != request.ConversationID || current.Role != "user" {
		return fmt.Errorf("user identity: %w", coordination.ErrWrongOwner)
	}
	if !request.IsInternal {
		proactive := strings.Contains(strings.ToLower(request.Source), "proactive") || strings.Contains(strings.ToLower(request.Source), "active_message")
		if err := p.dispatchTurnCommit(ctx, extensioncontext.Request{
			SpaceID:            p.ownerID,
			CharacterID:        scope.RoleID,
			ConversationID:     request.ConversationID,
			RequestID:          request.RequestID,
			TurnID:             scope.TurnID,
			Source:             request.Source,
			IsInternal:         request.IsInternal,
			Phase:              "commit",
			MessageID:          request.MessageID,
			UserMessage:        current.Content,
			AssistantInitiated: proactive,
			At:                 time.Now().UTC(),
		}); err != nil {
			return err
		}
	}
	encoded, err := json.Marshal(map[string]any{"hash": fingerprint})
	if err != nil {
		return err
	}
	receiptScope := scope
	receiptScope.RequestID += "|effects"
	_, err = p.store.Apply(ctx, coordination.Commit{Scope: receiptScope, Mutations: []coordination.Mutation{{Kind: "checkpoint", ID: receiptID, RoleID: scope.RoleID, Body: encoded}}})
	return err
}
