package providerrouter

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type Dispatcher interface {
	Dispatch(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult
	DispatchStream(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage, emitter capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool)
}

type ServiceFirstDispatcher struct {
	next   Dispatcher
	router *Router
}

func NewServiceFirstDispatcher(next Dispatcher, router *Router) *ServiceFirstDispatcher {
	return &ServiceFirstDispatcher{next: next, router: router}
}

func (d *ServiceFirstDispatcher) Dispatch(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult {
	serviceID, routed := serviceIDOf(tool)
	if !routed {
		return d.delegate(ctx, tool, inv, input)
	}
	result, err := d.router.Dispatch(ctx, serviceDispatchRequest(inv, input, serviceID))
	if err != nil {
		return serviceDispatchFailure(tool, inv, serviceID, err)
	}
	return serviceDispatchSuccess(tool, inv, result)
}

func (d *ServiceFirstDispatcher) DispatchStream(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage, emitter capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool) {
	serviceID, routed := serviceIDOf(tool)
	if !routed {
		return d.delegateStream(ctx, tool, inv, input, emitter)
	}
	result, err := d.router.Dispatch(ctx, serviceDispatchRequest(inv, input, serviceID))
	if err != nil {
		return serviceDispatchFailure(tool, inv, serviceID, err), false
	}
	return serviceDispatchSuccess(tool, inv, result), false
}

func (d *ServiceFirstDispatcher) delegate(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult {
	if d == nil || d.next == nil {
		return nextDispatcherUnavailableResult(inv)
	}
	return d.next.Dispatch(ctx, tool, inv, input)
}

func (d *ServiceFirstDispatcher) delegateStream(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage, emitter capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool) {
	if d == nil || d.next == nil {
		return nextDispatcherUnavailableResult(inv), false
	}
	return d.next.DispatchStream(ctx, tool, inv, input, emitter)
}

func serviceIDOf(tool capability.ToolDefinition) (string, bool) {
	if len(tool.Metadata) == 0 {
		return "", false
	}
	raw, exists := tool.Metadata["serviceId"]
	if !exists {
		return "", false
	}
	value, typed := raw.(string)
	if !typed {
		return "", false
	}
	serviceID := strings.TrimSpace(value)
	if serviceID == "" {
		return "", false
	}
	return serviceID, true
}

// serviceDispatchRequest 刻意不设置 ReadOnly：工具调用方不能自行声明只读，
// ReadOnly 必须由 RouterConfig.ReadOnlyOf 的可信装配声明与调用方声称共同成立。
func serviceDispatchRequest(inv capability.ToolInvocationContext, input json.RawMessage, serviceID string) DispatchRequest {
	idempotencyKey := strings.TrimSpace(inv.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = strings.TrimSpace(inv.InvocationID)
	}
	return DispatchRequest{
		ServiceID:      serviceID,
		ScopeKey:       dispatchScopeKey(inv),
		InvocationID:   strings.TrimSpace(inv.InvocationID),
		IdempotencyKey: idempotencyKey,
		Input:          input,
		RootID:         strings.TrimSpace(inv.RootID),
		ParentID:       strings.TrimSpace(inv.ParentID),
		DeviceID:       strings.TrimSpace(string(inv.ExecutionTarget.DeviceID)),
		TraceID:        strings.TrimSpace(inv.TraceID),
	}
}

func dispatchScopeKey(inv capability.ToolInvocationContext) string {
	parts := []string{
		inv.SpaceID,
		inv.CharacterID,
		string(inv.ExecutionTarget.DeviceID),
		inv.SessionID,
	}
	empty := true
	for index := range parts {
		parts[index] = strings.ReplaceAll(strings.TrimSpace(parts[index]), "\x1f", " ")
		if parts[index] != "" {
			empty = false
		}
	}
	if empty {
		return "global"
	}
	return strings.Join(parts, "\x1f")
}

func serviceDispatchSuccess(tool capability.ToolDefinition, inv capability.ToolInvocationContext, result DispatchResult) capability.UnifiedToolResult {
	return capability.UnifiedToolResult{
		InvocationID: inv.InvocationID,
		ToolID:       tool.ID,
		Status:       capability.ToolResultStatusSuccess,
		Structured:   result.Output,
		Metadata: map[string]any{
			"providerId":     result.ProviderID,
			"serviceId":      result.Trace.ServiceID,
			"traceId":        result.Trace.TraceID,
			"receiptState":   string(result.Receipt.State),
			"receiptAttempt": result.Receipt.Attempt,
		},
	}
}

func serviceDispatchFailure(tool capability.ToolDefinition, inv capability.ToolInvocationContext, serviceID string, err error) capability.UnifiedToolResult {
	reason := ReasonOf(err)
	return capability.UnifiedToolResult{
		InvocationID: inv.InvocationID,
		ToolID:       tool.ID,
		Status:       capability.ToolResultStatusFailed,
		Error: &capability.ToolError{
			Code:        serviceDispatchErrorCode(reason),
			Message:     err.Error(),
			Category:    serviceDispatchErrorCategory(reason),
			Retryable:   reason.RetrySafe(),
			UserVisible: false,
			Details: map[string]any{
				"reason":    string(reason),
				"serviceId": serviceID,
			},
			Cause: err,
		},
	}
}

func serviceDispatchErrorCode(reason Reason) string {
	switch reason {
	case ReasonNoBuiltin:
		return capability.ErrorCodeNotAvailable
	case ReasonUnavailable:
		return capability.ErrorCodeProviderUnavailable
	case ReasonUnknown:
		return capability.ErrorCodeIdempotencyIndeterminate
	case ReasonRejected:
		return capability.ErrorCodePermissionDenied
	default:
		return capability.ErrorCodeExecutionFailed
	}
}

func serviceDispatchErrorCategory(reason Reason) capability.ToolErrorCategory {
	switch reason {
	case ReasonNoBuiltin, ReasonUnavailable:
		return capability.ToolErrorCategoryAvailability
	case ReasonUnknown:
		return capability.ToolErrorCategoryConflict
	case ReasonRejected:
		return capability.ToolErrorCategoryPermission
	default:
		return capability.ToolErrorCategoryRuntime
	}
}

func nextDispatcherUnavailableResult(inv capability.ToolInvocationContext) capability.UnifiedToolResult {
	return capability.UnifiedToolResult{
		InvocationID: inv.InvocationID,
		Status:       capability.ToolResultStatusFailed,
		Error: &capability.ToolError{
			Code:    capability.ErrorCodeRuntimeUnavailable,
			Message: "服务优先派发器缺少下层派发器，无法派发工具调用",
		},
	}
}
