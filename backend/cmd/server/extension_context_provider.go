package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extensioncontext"
)

type extensionContextActivator interface {
	EnsureActivated(ctx context.Context, pluginID string, trigger enablement.TriggerKind) (enablement.RuntimeHandle, error)
}

type kernelExtensionContextProvider struct {
	facade    extensionContextFacade
	activator extensionContextActivator
}

type extensionContextFacade interface {
	ListContextProviders(ctx context.Context, slot string) []capability.ToolDefinition
	ExecuteTool(ctx context.Context, toolID capability.CapabilityID, input json.RawMessage, scope kernel.InvocationScope, externalCallID string, idempotencyKey string) (kernel.ToolDispatchResult, bool)
}

func newKernelExtensionContextProvider(facade extensionContextFacade, activators ...extensionContextActivator) *kernelExtensionContextProvider {
	var activator extensionContextActivator
	for _, candidate := range activators {
		if candidate != nil {
			activator = candidate
			break
		}
	}
	return &kernelExtensionContextProvider{facade: facade, activator: activator}
}

func (p *kernelExtensionContextProvider) Resolve(ctx context.Context, slot string, request extensioncontext.Request) (json.RawMessage, error) {
	if p == nil || p.facade == nil {
		return nil, fmt.Errorf("extension context provider is unavailable")
	}
	slot = strings.TrimSpace(slot)
	if slot == "" {
		return nil, fmt.Errorf("extension context slot is required")
	}
	payload := map[string]any{
		"spaceId":        request.SpaceID,
		"characterId":    request.CharacterID,
		"conversationId": request.ConversationID,
		"at":             request.At.Format(time.RFC3339Nano),
	}
	if request.RequestID != "" {
		payload["requestId"] = request.RequestID
	}
	if request.TurnID != "" {
		payload["turnId"] = request.TurnID
	}
	if request.Channel != "" {
		payload["channel"] = request.Channel
	}
	if request.Source != "" {
		payload["source"] = request.Source
	}
	if request.Message != "" {
		payload["message"] = request.Message
	}
	if request.IsInternal {
		payload["isInternal"] = true
	}
	if request.Phase != "" {
		payload["phase"] = request.Phase
	}
	if request.MessageID != "" {
		payload["messageId"] = request.MessageID
	}
	if request.UserMessage != "" {
		payload["userMessage"] = request.UserMessage
	}
	if request.AssistantInitiated {
		payload["assistantInitiated"] = true
	}
	if request.Abort {
		payload["abort"] = true
	}
	input, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	providers := p.facade.ListContextProviders(ctx, slot)
	snapshot := extensioncontext.Snapshot{
		Slot:          slot,
		Contributions: make([]extensioncontext.Contribution, 0, len(providers)),
	}
	for _, provider := range providers {
		contribution := extensioncontext.Contribution{
			Source:      kernel.ContextProviderSource(provider),
			ExtensionID: provider.ExtensionID,
			ModuleID:    provider.ModuleID,
			ToolID:      provider.ID,
			Priority:    kernel.ContextProviderPriority(provider),
		}
		if p.activator != nil && provider.ExtensionID != "" {
			if _, actErr := p.activator.EnsureActivated(ctx, provider.ExtensionID, enablement.TriggerExplicit); actErr != nil {
				contribution.Error = actErr.Error()
				snapshot.Contributions = append(snapshot.Contributions, contribution)
				continue
			}
		}
		idempotencyKey := fmt.Sprintf("extension-context:%s:%s:%s:%d", slot, provider.ID, request.CharacterID, request.At.UnixNano())
		if request.RequestID != "" {
			idempotencyKey = fmt.Sprintf("extension-context:%s:%s:%s:%s:%s", slot, provider.ID, request.CharacterID, request.RequestID, request.Phase)
		}
		result, found := p.facade.ExecuteTool(
			ctx,
			capability.CapabilityID(provider.ID),
			input,
			kernel.InvocationScope{
				SpaceID:        request.SpaceID,
				CharacterID:    request.CharacterID,
				ConversationID: request.ConversationID,
				Trigger:        "extension_context",
			},
			"",
			idempotencyKey,
		)
		switch {
		case !found:
			contribution.Error = "context provider unavailable"
		case result.Error != nil:
			contribution.Error = fmt.Sprintf("%s: %s", result.Error.Code, result.Error.Message)
		case !strings.EqualFold(result.Status, "SUCCESS"):
			contribution.Error = fmt.Sprintf("context provider failed: %s", result.Status)
		case len(result.Output) == 0:
			contribution.Error = "context provider returned empty output"
		default:
			contribution.Data = result.Output
		}
		snapshot.Contributions = append(snapshot.Contributions, contribution)
	}
	return json.Marshal(snapshot)
}
