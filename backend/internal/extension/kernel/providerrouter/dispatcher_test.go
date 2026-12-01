package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type recordingDispatcher struct {
	mu           sync.Mutex
	dispatchHits int
	streamHits   int
	result       capability.UnifiedToolResult
	streamResult capability.UnifiedToolResult
	streamed     bool
}

func (r *recordingDispatcher) Dispatch(context.Context, capability.ToolDefinition, capability.ToolInvocationContext, json.RawMessage) capability.UnifiedToolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dispatchHits++
	return r.result
}

func (r *recordingDispatcher) DispatchStream(context.Context, capability.ToolDefinition, capability.ToolInvocationContext, json.RawMessage, capability.ToolStreamEmitter) (capability.UnifiedToolResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.streamHits++
	return r.streamResult, r.streamed
}

func (r *recordingDispatcher) dispatchCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dispatchHits
}

func (r *recordingDispatcher) streamCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.streamHits
}

func serviceTool(metadata map[string]any) capability.ToolDefinition {
	return capability.ToolDefinition{ID: "tool.service", Metadata: metadata}
}

func serviceInvocation() capability.ToolInvocationContext {
	return capability.ToolInvocationContext{
		InvocationID:   "inv-service",
		IdempotencyKey: "key-service",
		SpaceID:        "space-a",
		CharacterID:    "char-a",
		SessionID:      "session-a",
		TraceID:        "trace-a",
	}
}

func successResult() capability.UnifiedToolResult {
	return capability.UnifiedToolResult{
		InvocationID: "inv-service",
		ToolID:       "tool.service",
		Status:       capability.ToolResultStatusSuccess,
		Structured:   json.RawMessage(`{"answer":"本地下层结果"}`),
		Metadata:     map[string]any{"origin": "next", "attempt": 1},
	}
}

func failureResult() capability.UnifiedToolResult {
	return capability.UnifiedToolResult{
		InvocationID: "inv-service",
		ToolID:       "tool.service",
		Status:       capability.ToolResultStatusFailed,
		Error: &capability.ToolError{
			Code:        capability.ErrorCodeExecutionFailed,
			Message:     "下层派发失败：上游返回 500 原始报文",
			Category:    capability.ToolErrorCategoryRuntime,
			UserVisible: true,
			Details:     map[string]any{"reason": "upstream_error"},
		},
	}
}

func TestServiceFirstDispatcherDelegatesVerbatimWithoutServiceMetadata(t *testing.T) {
	cases := map[string]map[string]any{
		"metadata_nil":        nil,
		"metadata_empty":      {},
		"service_id_missing":  {"other": "x"},
		"service_id_non_str":  {"serviceId": 42},
		"service_id_blank":    {"serviceId": "   "},
		"service_id_tab_only": {"serviceId": "\t\n"},
	}

	for name, metadata := range cases {
		t.Run(name, func(t *testing.T) {
			for label, canonical := range map[string]capability.UnifiedToolResult{"success": successResult(), "failure": failureResult()} {
				next := &recordingDispatcher{result: canonical}
				invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{"router":"should-not-run"}`)}}
				router := newTestRouter(t, []plugincontract.ServiceDescriptor{
					serviceDescriptor("provider.must-not-run", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
				}, nil, invoker)
				dispatcher := NewServiceFirstDispatcher(next, router)

				tool := serviceTool(metadata)
				inv := serviceInvocation()
				got := dispatcher.Dispatch(context.Background(), tool, inv, json.RawMessage(`{"q":1}`))
				want := next.Dispatch(context.Background(), tool, inv, json.RawMessage(`{"q":1}`))

				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%s 路径委托结果应与裸派发逐字节一致：got=%+v want=%+v", label, got, want)
				}
				if !reflect.DeepEqual(got, canonical) {
					t.Fatalf("%s 路径应原样返还下层结果：got=%+v", label, got)
				}
				if next.dispatchCount() != 2 {
					t.Fatalf("下层派发被调用次数应为 1 次委托 + 1 次基线，实际=%d", next.dispatchCount())
				}
				if invoker.callCount() != 0 {
					t.Fatalf("无 serviceId 时 Router 不应被调用，实际 invoker 调用=%d", invoker.callCount())
				}
			}
		})
	}
}

func TestServiceFirstDispatcherRoutesWithoutTouchingNext(t *testing.T) {
	next := &recordingDispatcher{result: successResult()}
	invoker := &fakeInvoker{result: InvokeResult{
		Output:  json.RawMessage(`{"answer":"来自内置提供者"}`),
		Receipt: json.RawMessage(`"effect-1"`),
	}}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.builtin", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)
	dispatcher := NewServiceFirstDispatcher(next, router)

	result := dispatcher.Dispatch(context.Background(), serviceTool(map[string]any{"serviceId": " svc.chat "}), serviceInvocation(), json.RawMessage(`{"q":1}`))
	if result.Status != capability.ToolResultStatusSuccess {
		t.Fatalf("服务派发应成功，实际状态=%s 错误=%+v", result.Status, result.Error)
	}
	if next.dispatchCount() != 0 {
		t.Fatalf("存在 serviceId 时下层派发不应被调用，实际=%d", next.dispatchCount())
	}
	if invoker.callCount() != 1 {
		t.Fatalf("Router 应被调用一次，实际 invoker 调用=%d", invoker.callCount())
	}
	if string(result.Structured) != `{"answer":"来自内置提供者"}` {
		t.Fatalf("结果应携带 Router 输出，实际=%s", string(result.Structured))
	}
	if result.Metadata["providerId"] != "provider.builtin" || result.Metadata["serviceId"] != "svc.chat" {
		t.Fatalf("结果元数据缺少派发证据：%+v", result.Metadata)
	}
	if result.Metadata["receiptState"] != string(ReceiptReceipted) || result.Metadata["receiptAttempt"] != 1 {
		t.Fatalf("结果元数据缺少回执证据：%+v", result.Metadata)
	}
}

func TestServiceFirstDispatcherPassesRouterErrorThroughVerbatim(t *testing.T) {
	sentinel := errors.New("上游服务返回 502，原始报文体不得改写")
	next := &recordingDispatcher{result: successResult()}
	invoker := &fakeInvoker{err: sentinel}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.builtin", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)
	dispatcher := NewServiceFirstDispatcher(next, router)

	inv := serviceInvocation()
	result := dispatcher.Dispatch(context.Background(), serviceTool(map[string]any{"serviceId": "svc.chat"}), inv, json.RawMessage(`{"q":1}`))
	if result.Status != capability.ToolResultStatusFailed {
		t.Fatalf("Router 失败时结果状态应为失败，实际=%s", result.Status)
	}
	if result.Error == nil {
		t.Fatal("失败结果必须携带 ToolError")
	}

	baseline := serviceDispatchRequest(inv, json.RawMessage(`{"q":1}`), "svc.chat")
	baseline.IdempotencyKey = "key-service-baseline"
	_, routerErr := router.Dispatch(context.Background(), baseline)
	if routerErr == nil {
		t.Fatal("基线 Router 派发应失败")
	}
	if result.Error.Message != routerErr.Error() {
		t.Fatalf("错误文本必须逐字透传：got=%q want=%q", result.Error.Message, routerErr.Error())
	}
	if !errors.Is(result.Error, sentinel) {
		t.Fatalf("ToolError 必须保留可 errors.Is 判定的 cause，实际=%v", result.Error)
	}
	var dispatchErr *DispatchError
	if !errors.As(result.Error, &dispatchErr) {
		t.Fatalf("ToolError 应能解出 *DispatchError，实际=%T", result.Error)
	}
	if dispatchErr.Reason != ReasonUnavailable {
		t.Fatalf("回执原因应为 unavailable，实际=%s", dispatchErr.Reason)
	}
	if result.Error.Retryable != true {
		t.Fatalf("unavailable 属于可安全重试的失败，实际 retryable=%v", result.Error.Retryable)
	}
	if next.dispatchCount() != 0 {
		t.Fatalf("Router 失败时也不应落到下层派发，实际=%d", next.dispatchCount())
	}
}

func TestServiceFirstDispatcherRejectsServiceWithoutProvider(t *testing.T) {
	next := &recordingDispatcher{result: successResult()}
	router, err := NewRouter(RouterConfig{
		Graph:   plugincontract.ServiceGraphRequest{},
		Invoker: &fakeInvoker{},
	})
	if err != nil {
		t.Fatalf("构造 Router 失败: %v", err)
	}
	dispatcher := NewServiceFirstDispatcher(next, router)

	result := dispatcher.Dispatch(context.Background(), serviceTool(map[string]any{"serviceId": "svc.missing"}), serviceInvocation(), json.RawMessage(`{}`))
	if result.Status != capability.ToolResultStatusFailed || result.Error == nil {
		t.Fatalf("无提供者时应失败，实际=%+v", result)
	}
	if !errors.Is(result.Error, ErrNoBuiltin) {
		t.Fatalf("应可判定为 no_builtin，实际=%v", result.Error)
	}
	if result.Error.Code != capability.ErrorCodeNotAvailable {
		t.Fatalf("no_builtin 应映射为 not_available，实际=%s", result.Error.Code)
	}
	if next.dispatchCount() != 0 {
		t.Fatalf("服务失败时不应回落到下层派发，实际=%d", next.dispatchCount())
	}
}

func TestServiceFirstDispatcherStreamDelegatesVerbatimWithoutServiceMetadata(t *testing.T) {
	next := &recordingDispatcher{streamResult: successResult(), streamed: true}
	dispatcher := NewServiceFirstDispatcher(next, nil)
	tool := serviceTool(nil)
	inv := serviceInvocation()

	got, gotStreamed := dispatcher.DispatchStream(context.Background(), tool, inv, json.RawMessage(`{}`), nil)
	want, wantStreamed := next.DispatchStream(context.Background(), tool, inv, json.RawMessage(`{}`), nil)

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("流式委托结果应与裸派发一致：got=%+v want=%+v", got, want)
	}
	if gotStreamed != wantStreamed {
		t.Fatalf("流式标记应与裸派发一致：got=%v want=%v", gotStreamed, wantStreamed)
	}
	if next.streamCount() != 2 {
		t.Fatalf("下层流式派发被调用次数应为 1 次委托 + 1 次基线，实际=%d", next.streamCount())
	}
}

func TestServiceFirstDispatcherStreamRoutesThroughRouter(t *testing.T) {
	next := &recordingDispatcher{streamResult: successResult(), streamed: true}
	invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{"answer":"流式请求按非流式回退"}`)}}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.builtin", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)
	dispatcher := NewServiceFirstDispatcher(next, router)

	result, streamed := dispatcher.DispatchStream(context.Background(), serviceTool(map[string]any{"serviceId": "svc.chat"}), serviceInvocation(), json.RawMessage(`{}`), nil)
	if result.Status != capability.ToolResultStatusSuccess {
		t.Fatalf("服务流式派发应成功，实际=%s 错误=%+v", result.Status, result.Error)
	}
	if streamed {
		t.Fatal("Router 无增量输出，流式标记必须为 false")
	}
	if next.streamCount() != 0 {
		t.Fatalf("存在 serviceId 时下层流式派发不应被调用，实际=%d", next.streamCount())
	}
	if invoker.callCount() != 1 {
		t.Fatalf("Router 应被调用一次，实际=%d", invoker.callCount())
	}
}

func TestRouterResolvesGraphOnEveryDispatch(t *testing.T) {
	invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{"answer":"活图提供者"}`)}}
	var mu sync.Mutex
	graph := plugincontract.ServiceGraphRequest{}
	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			mu.Lock()
			defer mu.Unlock()
			return graph, nil
		},
		Invoker: invoker,
	})
	if err != nil {
		t.Fatalf("构造 Router 失败: %v", err)
	}

	request := dispatchRequest("svc.chat")
	if _, err := router.Dispatch(context.Background(), request); !errors.Is(err, ErrNoBuiltin) {
		t.Fatalf("装配期图为空时应失败为 no_builtin，实际=%v", err)
	}

	mu.Lock()
	graph = plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.late", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}}
	mu.Unlock()

	request.IdempotencyKey = "key-2"
	result, err := router.Dispatch(context.Background(), request)
	if err != nil {
		t.Fatalf("活图更新后派发应成功，实际=%v", err)
	}
	if result.ProviderID != "provider.late" {
		t.Fatalf("应使用最新图选中的提供者，实际=%s", result.ProviderID)
	}
}

func TestRouterGraphProviderErrorIsPreserved(t *testing.T) {
	sentinel := errors.New("服务目录读取失败：底层存储不可用")
	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			return plugincontract.ServiceGraphRequest{}, sentinel
		},
		Invoker: &fakeInvoker{},
	})
	if err != nil {
		t.Fatalf("构造 Router 失败: %v", err)
	}
	_, dispatchErr := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if !errors.Is(dispatchErr, sentinel) {
		t.Fatalf("图提供者错误必须沿 cause 链保留，实际=%v", dispatchErr)
	}
	if ReasonOf(dispatchErr) != ReasonUnavailable {
		t.Fatalf("图提供者失败应映射为 unavailable，实际=%s", ReasonOf(dispatchErr))
	}
}
