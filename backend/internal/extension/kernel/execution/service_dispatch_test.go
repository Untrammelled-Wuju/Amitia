package execution

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type fakeServiceFirstDispatcher struct {
	dispatchHits int
	streamHits   int
	result       capability.UnifiedToolResult
	streamed     bool
}

func (f *fakeServiceFirstDispatcher) Dispatch(context.Context, capability.ToolDefinition, capability.ToolInvocationContext, json.RawMessage) capability.UnifiedToolResult {
	f.dispatchHits++
	return f.result
}

func (f *fakeServiceFirstDispatcher) DispatchStream(context.Context, capability.ToolDefinition, capability.ToolInvocationContext, json.RawMessage, capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool) {
	f.streamHits++
	return f.result, f.streamed
}

func TestRuntimeDispatcherPrefersInjectedServiceFirstDispatcher(t *testing.T) {
	serviceFirst := &fakeServiceFirstDispatcher{
		result: capability.UnifiedToolResult{
			InvocationID: "inv-1",
			Status:       capability.ToolResultStatusSuccess,
			Structured:   json.RawMessage(`{"via":"service"}`),
		},
	}
	dispatcher := NewRuntimeDispatcher(nil)
	dispatcher.SetServiceFirstDispatcher(serviceFirst)

	result := dispatcher.Dispatch(context.Background(), capability.ToolDefinition{ID: "tool.plain"}, capability.ToolInvocationContext{InvocationID: "inv-1"}, json.RawMessage(`{}`))
	if serviceFirst.dispatchHits != 1 {
		t.Fatalf("注入后派发必须经过服务优先派发器，实际=%d", serviceFirst.dispatchHits)
	}
	if !reflect.DeepEqual(result, serviceFirst.result) {
		t.Fatalf("派发结果应由服务优先派发器决定，实际=%+v", result)
	}

	streamResult, streamed := dispatcher.DispatchStream(context.Background(), capability.ToolDefinition{ID: "tool.plain"}, capability.ToolInvocationContext{InvocationID: "inv-1"}, json.RawMessage(`{}`), nil)
	if serviceFirst.streamHits != 1 {
		t.Fatalf("注入后流式派发必须经过服务优先派发器，实际=%d", serviceFirst.streamHits)
	}
	if !reflect.DeepEqual(streamResult, serviceFirst.result) || streamed != serviceFirst.streamed {
		t.Fatalf("流式派发结果应由服务优先派发器决定，实际=%+v streamed=%v", streamResult, streamed)
	}
}

func TestRuntimeDispatcherWithoutInjectionKeepsRuntimePath(t *testing.T) {
	dispatcher := NewRuntimeDispatcher(nil)
	result := dispatcher.Dispatch(context.Background(), capability.ToolDefinition{ID: "tool.plain"}, capability.ToolInvocationContext{InvocationID: "inv-1"}, json.RawMessage(`{}`))
	if result.Status != capability.ToolResultStatusFailed || result.Error == nil {
		t.Fatalf("未注入时应走原有运行时路径并失败于空适配器注册表，实际=%+v", result)
	}
	if result.Error.Message != "no adapter registry configured" {
		t.Fatalf("原有运行时路径的行为不得改变，实际=%q", result.Error.Message)
	}

	streamResult, streamed := dispatcher.DispatchStream(context.Background(), capability.ToolDefinition{ID: "tool.plain"}, capability.ToolInvocationContext{InvocationID: "inv-1"}, json.RawMessage(`{}`), nil)
	if streamed || streamResult.Error == nil || streamResult.Error.Message != "no adapter registry configured" {
		t.Fatalf("未注入时流式路径行为不得改变，实际=%+v streamed=%v", streamResult, streamed)
	}
}

func TestRuntimeDispatchDelegateBypassesServiceFirst(t *testing.T) {
	serviceFirst := &fakeServiceFirstDispatcher{result: capability.UnifiedToolResult{InvocationID: "inv-1", Status: capability.ToolResultStatusSuccess}}
	dispatcher := NewRuntimeDispatcher(nil)
	dispatcher.SetServiceFirstDispatcher(serviceFirst)
	delegate := NewRuntimeDispatchDelegate(dispatcher)

	result := delegate.Dispatch(context.Background(), capability.ToolDefinition{ID: "tool.plain"}, capability.ToolInvocationContext{InvocationID: "inv-1"}, json.RawMessage(`{}`))
	if serviceFirst.dispatchHits != 0 {
		t.Fatalf("委托必须直达运行时路径，不得再次进入服务优先派发器，实际=%d", serviceFirst.dispatchHits)
	}
	if result.Error == nil || result.Error.Message != "no adapter registry configured" {
		t.Fatalf("委托应落到原有运行时路径，实际=%+v", result)
	}

	streamResult, streamed := delegate.DispatchStream(context.Background(), capability.ToolDefinition{ID: "tool.plain"}, capability.ToolInvocationContext{InvocationID: "inv-1"}, json.RawMessage(`{}`), nil)
	if serviceFirst.streamHits != 0 {
		t.Fatalf("流式委托必须直达运行时路径，实际=%d", serviceFirst.streamHits)
	}
	if streamed || streamResult.Error == nil {
		t.Fatalf("流式委托应落到原有运行时路径，实际=%+v streamed=%v", streamResult, streamed)
	}
}

func TestRuntimeDispatchDelegateWithoutDispatcherFailsLoudly(t *testing.T) {
	delegate := NewRuntimeDispatchDelegate(nil)
	result := delegate.Dispatch(context.Background(), capability.ToolDefinition{ID: "tool.plain"}, capability.ToolInvocationContext{InvocationID: "inv-1"}, json.RawMessage(`{}`))
	if result.Status != capability.ToolResultStatusFailed || result.Error == nil {
		t.Fatalf("缺少下层派发器时必须失败，实际=%+v", result)
	}
	if result.Error.Message == "" {
		t.Fatal("失败信息不得为空")
	}
}
