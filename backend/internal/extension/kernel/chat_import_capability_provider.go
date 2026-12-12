package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

const (
	ChatImportProviderID  = "builtin.core/core/" + plugincontract.CoreChatImportServiceID
	ChatImportHandlerName = plugincontract.CoreChatImportServiceID
	chatImportInstanceID  = ChatImportProviderID + "/instance"
)

// registerChatImportCapabilityProvider 登记 chat.import 的可执行 Builtin 能力提供者。
// HandlerName=chat.import，真实执行委托给 builtinDispatcher 的 chat.import 分支，
// 再由 ChatImportBridge 调用既有聊天导入实现，避免平行逻辑。
func registerChatImportCapabilityProvider(registry *capability.ProviderRegistry) error {
	if registry == nil {
		return errors.New("chat import capability provider registry is nil")
	}
	definition := capability.CapabilityProviderDefinition{
		ID:           capability.ProviderID(ChatImportProviderID),
		CapabilityID: capability.CapabilityID(plugincontract.CoreChatImportServiceID),
		Kind:         capability.ProviderKindBuiltin,
		Placement:    capability.ProviderPlacementCore,
		RoutingMode:  capability.RoutingModeProviderRequired,
		Runtime: capability.RuntimeBinding{
			RuntimeType: capability.RuntimeTypeBuiltin,
			RuntimeID:   "builtin",
			HandlerName: ChatImportHandlerName,
		},
		Priority: plugincontract.CoreServicePriority,
		Metadata: map[string]any{
			"coreService": true,
			"serviceId":   plugincontract.CoreChatImportServiceID,
		},
	}
	if err := registry.RegisterDefinition(definition); err != nil {
		return fmt.Errorf("register chat import provider definition: %w", err)
	}
	instance := capability.CapabilityProviderInstance{
		ID:           capability.ProviderInstanceID(chatImportInstanceID),
		ProviderID:   definition.ID,
		CapabilityID: definition.CapabilityID,
		Placement:    definition.Placement,
		Health:       capability.HealthReady,
		Availability: capability.ProviderAvailabilityAvailable,
		Metadata: map[string]any{
			"coreService": true,
		},
	}
	if err := registry.RegisterInstance(instance); err != nil {
		return fmt.Errorf("register chat import provider instance: %w", err)
	}
	return nil
}

// dispatchChatImportViaBridge 把路由输入交给既有 ChatImportBridge，绝不复制
// 解析/确认/晋升逻辑；operation 从信封读取，input 保持原样下传。
func dispatchChatImportViaBridge(ctx context.Context, bridge *ChatImportBridge, input json.RawMessage) (capability.BuiltinDispatchResult, error) {
	var envelope struct {
		Operation string          `json:"operation"`
		Input     json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(input, &envelope); err != nil {
		return capability.BuiltinDispatchResult{}, err
	}
	operation := strings.TrimSpace(envelope.Operation)
	if operation == "" {
		return capability.BuiltinDispatchResult{}, errors.New("chat import operation is required")
	}
	inner := append(json.RawMessage(nil), envelope.Input...)
	if len(inner) == 0 {
		inner = json.RawMessage(`{}`)
	}
	if bridge == nil {
		return capability.BuiltinDispatchResult{}, errors.New("chat import service is unavailable")
	}
	output, err := bridge.Execute(ctx, host_api.CallRequest{Input: inner}, operation, inner)
	if err != nil {
		return capability.BuiltinDispatchResult{}, err
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return capability.BuiltinDispatchResult{}, err
	}
	return capability.BuiltinDispatchResult{Output: encoded, Status: capability.ToolResultStatusSuccess}, nil
}
