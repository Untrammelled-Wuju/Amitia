package execution

import (
	"context"
	"encoding/json"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type ServiceFirstDispatcher interface {
	Dispatch(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult
	DispatchStream(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage, emitter capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool)
}

func (d *RuntimeDispatcher) SetServiceFirstDispatcher(dispatcher ServiceFirstDispatcher) {
	if d == nil || dispatcher == nil {
		return
	}
	d.serviceFirst = dispatcher
}

func (d *RuntimeDispatcher) Dispatch(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult {
	if d == nil {
		return dispatcherUnavailableResult(inv)
	}
	if d.serviceFirst != nil {
		return d.serviceFirst.Dispatch(ctx, tool, inv, input)
	}
	return d.dispatchRuntime(ctx, tool, inv, input)
}

func (d *RuntimeDispatcher) DispatchStream(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage, emitter capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool) {
	if d == nil {
		return dispatcherUnavailableResult(inv), false
	}
	if d.serviceFirst != nil {
		return d.serviceFirst.DispatchStream(ctx, tool, inv, input, emitter)
	}
	return d.dispatchStreamRuntime(ctx, tool, inv, input, emitter)
}

type RuntimeDispatchDelegate struct {
	dispatcher *RuntimeDispatcher
}

func NewRuntimeDispatchDelegate(dispatcher *RuntimeDispatcher) *RuntimeDispatchDelegate {
	return &RuntimeDispatchDelegate{dispatcher: dispatcher}
}

func (d *RuntimeDispatchDelegate) Dispatch(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult {
	if d == nil || d.dispatcher == nil {
		return dispatcherUnavailableResult(inv)
	}
	return d.dispatcher.dispatchRuntime(ctx, tool, inv, input)
}

func (d *RuntimeDispatchDelegate) DispatchStream(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, input json.RawMessage, emitter capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool) {
	if d == nil || d.dispatcher == nil {
		return dispatcherUnavailableResult(inv), false
	}
	return d.dispatcher.dispatchStreamRuntime(ctx, tool, inv, input, emitter)
}

func dispatcherUnavailableResult(inv capability.ToolInvocationContext) capability.UnifiedToolResult {
	return capability.UnifiedToolResult{
		InvocationID: inv.InvocationID,
		Status:       capability.ToolResultStatusFailed,
		Error: &capability.ToolError{
			Code:    capability.ErrorCodeRuntimeUnavailable,
			Message: "运行时派发器未初始化，无法派发工具调用",
		},
	}
}
