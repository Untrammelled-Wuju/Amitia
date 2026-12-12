package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type ChatImportProvider interface {
	ExecuteChatImport(context.Context, host_api.CallRequest, string, json.RawMessage) (any, error)
}

// ChatImportRoutedProvider 由宿主侧适配器实现，使路由派发仍走既有真实实现。
type ChatImportRoutedProvider interface {
	ExecuteRouted(context.Context, host_api.CallRequest, string, json.RawMessage) (*ChatImportRoutedOutput, error)
}

// ChatImportRouter 是路由派发需要的最小路由面，便于测试注入 mock。
type ChatImportRouter interface {
	Dispatch(ctx context.Context, req providerrouter.DispatchRequest) (providerrouter.DispatchResult, error)
}

type ChatImportBridge struct {
	mu       sync.RWMutex
	provider ChatImportProvider
}

func NewChatImportBridge() *ChatImportBridge {
	return &ChatImportBridge{}
}

func (b *ChatImportBridge) SetProvider(provider ChatImportProvider) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.provider = provider
	b.mu.Unlock()
}

func (b *ChatImportBridge) Execute(ctx context.Context, request host_api.CallRequest, operation string, input json.RawMessage) (any, error) {
	if b == nil {
		return nil, fmt.Errorf("chat import service is unavailable")
	}
	b.mu.RLock()
	provider := b.provider
	b.mu.RUnlock()
	if provider == nil {
		return nil, fmt.Errorf("chat import service is unavailable")
	}
	return provider.ExecuteChatImport(ctx, request, operation, input)
}

// ChatImportRoutedOutput 保持既有导入输出语义，并把 ProviderRouter 回执
// state/attempt 写入 metadata，供宿主 API 观测与幂等追踪。
type ChatImportRoutedOutput struct {
	Output   any            `json:"output"`
	Metadata map[string]any `json:"metadata"`
}

// ExecuteRouted 优先委托给实现了路由面的宿主适配器；未实现时返回明确错误，
// 绝不静默退回直连，避免绕过 ProviderRouter 的回执链。
func (b *ChatImportBridge) ExecuteRouted(ctx context.Context, request host_api.CallRequest, operation string, input json.RawMessage) (*ChatImportRoutedOutput, error) {
	if b == nil {
		return nil, fmt.Errorf("chat import service is unavailable")
	}
	b.mu.RLock()
	provider := b.provider
	b.mu.RUnlock()
	if provider == nil {
		return nil, fmt.Errorf("chat import service is unavailable")
	}
	routed, ok := provider.(ChatImportRoutedProvider)
	if !ok {
		return nil, fmt.Errorf("chat import provider does not support routed dispatch")
	}
	return routed.ExecuteRouted(ctx, request, operation, input)
}

// DispatchChatImportRouted 经 ProviderRouter.Dispatch 派发 chat.import；真实执行由
// builtinDispatcher→ChatImportBridge.Execute→既有 chatImportHostAdapter 完成。
// 无候选时 Router 的 DispatchError 原样返回，不吞 cause。
func DispatchChatImportRouted(ctx context.Context, router ChatImportRouter, request host_api.CallRequest, operation string, input json.RawMessage) (*ChatImportRoutedOutput, error) {
	if router == nil {
		return nil, fmt.Errorf("chat import router is unavailable")
	}
	operation = strings.TrimSpace(operation)
	if operation == "" {
		return nil, fmt.Errorf("operation is required")
	}
	inner := append(json.RawMessage(nil), input...)
	if len(inner) == 0 {
		inner = json.RawMessage(`{}`)
	}
	envelope, err := json.Marshal(map[string]any{"operation": operation, "input": json.RawMessage(inner)})
	if err != nil {
		return nil, err
	}
	invocationID := strings.TrimSpace(request.InvocationID)
	if invocationID == "" {
		invocationID = "chat-import-" + uuid.NewString()
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = invocationID
	}
	result, err := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      plugincontract.CoreChatImportServiceID,
		ScopeKey:       chatImportScopeKey(request),
		InvocationID:   invocationID,
		IdempotencyKey: idempotencyKey,
		Input:          envelope,
		RootID:         strings.TrimSpace(request.RootExecutionID),
		ParentID:       strings.TrimSpace(request.ParentID),
		TraceID:        strings.TrimSpace(request.TraceID),
	})
	if err != nil {
		return nil, err
	}
	var output any
	if len(result.Output) > 0 {
		if err := json.Unmarshal(result.Output, &output); err != nil {
			return nil, err
		}
	}
	return &ChatImportRoutedOutput{
		Output: output,
		Metadata: map[string]any{
			"providerId":     result.ProviderID,
			"serviceId":      result.Trace.ServiceID,
			"traceId":        result.Trace.TraceID,
			"receiptState":   string(result.Receipt.State),
			"receiptAttempt": result.Receipt.Attempt,
		},
	}, nil
}

func chatImportScopeKey(request host_api.CallRequest) string {
	parts := make([]string, 0, 3)
	for _, part := range []string{request.SpaceID, request.CharacterID, request.ConversationID} {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) == 0 {
		return "global"
	}
	return strings.Join(parts, "\x1f")
}
