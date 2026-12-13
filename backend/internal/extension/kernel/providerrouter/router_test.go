package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type fakeInvoker struct {
	mu     sync.Mutex
	calls  []InvokeRequest
	result InvokeResult
	err    error
}

func (f *fakeInvoker) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	return f.result, f.err
}

func (f *fakeInvoker) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func serviceDescriptor(providerID, serviceID string, priority int, placement plugincontract.ServicePlacement, contractHash string) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID:   providerID,
		Module:       plugincontract.ModuleRef{PluginID: "com.example/plugin", ModuleID: providerID},
		ServiceID:    serviceID,
		Version:      "1.0.0",
		ContractHash: contractHash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
		Placement:    placement,
		Priority:     priority,
	}
}

func trustMap(levels map[string]plugincontract.TrustLevel) TrustResolver {
	return TrustFunc(func(providerID string) plugincontract.TrustLevel {
		if level, ok := levels[providerID]; ok {
			return level
		}
		return plugincontract.TrustUntrusted
	})
}

func dispatchRequest(serviceID string) DispatchRequest {
	return DispatchRequest{
		ServiceID:      serviceID,
		ScopeKey:       "space-a",
		InvocationID:   "inv-1",
		IdempotencyKey: "key-1",
		Input:          json.RawMessage(`{"query":"hello"}`),
	}
}

func newTestRouter(t *testing.T, providers []plugincontract.ServiceDescriptor, trust TrustResolver, invoker ProviderInvoker) *Router {
	t.Helper()
	router, err := NewRouter(RouterConfig{
		Graph:   plugincontract.ServiceGraphRequest{Providers: providers},
		Invoker: invoker,
		Trust:   trust,
	})
	if err != nil {
		t.Fatalf("构造 Router 失败: %v", err)
	}
	return router
}

func TestRouterDispatchSelectsHighestPriority(t *testing.T) {
	invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{"ok":true}`), Receipt: json.RawMessage(`"effect-1"`)}}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.low", "svc.chat", 5, plugincontract.ServicePlacementCore, ""),
		serviceDescriptor("provider.high", "svc.chat", 20, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)

	result, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if err != nil {
		t.Fatalf("Dispatch 不应失败: %v", err)
	}
	if result.ProviderID != "provider.high" {
		t.Fatalf("应选中优先级更高的提供者，实际=%s", result.ProviderID)
	}
	if string(result.Output) != `{"ok":true}` {
		t.Fatalf("输出应原样透传，实际=%s", string(result.Output))
	}
	if result.Receipt.State != ReceiptReceipted {
		t.Fatalf("成功派发后回执应停在 receipted，实际=%s", result.Receipt.State)
	}
	if result.Receipt.Attempt != 1 {
		t.Fatalf("首次派发的 attempt 应为 1，实际=%d", result.Receipt.Attempt)
	}
	if len(result.Trace.Selection) != 2 || result.Trace.Selection[0].ProviderID != "provider.high" {
		t.Fatalf("选择轨迹应按优先级排序，实际=%+v", result.Trace.Selection)
	}
	if result.Trace.ServiceID != "svc.chat" || result.Trace.ProviderID != "provider.high" {
		t.Fatalf("轨迹缺少服务或提供者: %+v", result.Trace)
	}
	if result.Trace.TraceID == "" || result.Trace.RootID != "inv-1" {
		t.Fatalf("轨迹标识不完整: %+v", result.Trace)
	}
	if invoker.callCount() != 1 {
		t.Fatalf("应只调用一次 invoker，实际=%d", invoker.callCount())
	}
	if invoker.calls[0].ProviderID != "provider.high" || invoker.calls[0].Attempt != 1 {
		t.Fatalf("invoker 请求不正确: %+v", invoker.calls[0])
	}
}

func TestRouterDispatchTieBreaksByProviderIDAscending(t *testing.T) {
	invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{}`)}}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.b", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
		serviceDescriptor("provider.a", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)

	result, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if err != nil {
		t.Fatalf("Dispatch 不应失败: %v", err)
	}
	if result.ProviderID != "provider.a" {
		t.Fatalf("同分应按 providerId 升序，实际=%s", result.ProviderID)
	}
}

func TestRouterDispatchFiltersByContractHash(t *testing.T) {
	invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{}`)}}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.old", "svc.chat", 30, plugincontract.ServicePlacementCore, "hash-old"),
		serviceDescriptor("provider.new", "svc.chat", 10, plugincontract.ServicePlacementCore, "hash-new"),
	}, nil, invoker)

	request := dispatchRequest("svc.chat")
	request.ContractHash = "hash-new"
	result, err := router.Dispatch(context.Background(), request)
	if err != nil {
		t.Fatalf("Dispatch 不应失败: %v", err)
	}
	if result.ProviderID != "provider.new" {
		t.Fatalf("应按契约哈希过滤，实际=%s", result.ProviderID)
	}
}

func TestRouterDispatchInvalidGraphFailsFast(t *testing.T) {
	invoker := &fakeInvoker{}
	broken := serviceDescriptor("provider.broken", "svc.chat", 10, plugincontract.ServicePlacementCore, "")
	broken.Version = "not-a-version"
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{broken}, nil, invoker)

	_, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if err == nil {
		t.Fatal("无效服务图必须失败")
	}
	if reason := ReasonOf(err); reason != ReasonRejected {
		t.Fatalf("无效服务图应归类为 rejected，实际=%s", reason)
	}
	if !errors.Is(err, plugincontract.ErrServiceGraphInvalid) {
		t.Fatalf("必须保留 plugincontract 原始错误因果链: %v", err)
	}
	if !strings.Contains(err.Error(), "invalid_service_version") {
		t.Fatalf("错误文本必须包含原始图问题，实际=%v", err)
	}
	if invoker.callCount() != 0 {
		t.Fatalf("无效服务图不得派发，实际调用=%d", invoker.callCount())
	}
}

func TestRouterDispatchNoBuiltin(t *testing.T) {
	invoker := &fakeInvoker{}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.other", "svc.other", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)

	_, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if !errors.Is(err, ErrNoBuiltin) {
		t.Fatalf("无实现应返回 ErrNoBuiltin，实际=%v", err)
	}
	if reason := ReasonOf(err); reason != ReasonNoBuiltin {
		t.Fatalf("reason 应为 no_builtin，实际=%s", reason)
	}
	if invoker.callCount() != 0 {
		t.Fatalf("无实现不得派发")
	}
}

func TestRouterDispatchPlacementGateReturnsUnavailable(t *testing.T) {
	invoker := &fakeInvoker{}
	router, err := NewRouter(RouterConfig{
		Graph: plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
			serviceDescriptor("provider.cloud", "svc.chat", 10, plugincontract.ServicePlacementCloud, ""),
		}},
		Invoker:    invoker,
		Placements: []plugincontract.ServicePlacement{plugincontract.ServicePlacementCore},
	})
	if err != nil {
		t.Fatalf("构造 Router 失败: %v", err)
	}

	result, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("落地位不满足应返回 ErrUnavailable，实际=%v", err)
	}
	if len(result.Trace.Rejections) != 1 || result.Trace.Rejections[0].Gate != GatePlacement {
		t.Fatalf("应记录落地位拒绝原因，实际=%+v", result.Trace.Rejections)
	}
	if invoker.callCount() != 0 {
		t.Fatalf("前置闸拒绝不得派发")
	}
}

func TestRouterDispatchTrustOrderRejectedAndApproved(t *testing.T) {
	providers := []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.lowtrust", "svc.chat", 30, plugincontract.ServicePlacementCore, ""),
		serviceDescriptor("provider.official", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}
	trust := trustMap(map[string]plugincontract.TrustLevel{
		"provider.lowtrust": plugincontract.TrustUntrusted,
		"provider.official": plugincontract.TrustOfficial,
	})
	invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{}`)}}
	router := newTestRouter(t, providers, trust, invoker)

	_, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if !errors.Is(err, ErrTrustOrder) {
		t.Fatalf("胜者信任等级低于被压制候选应返回 ErrTrustOrder，实际=%v", err)
	}
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("信任顺序拒绝应同时归类为 ErrRejected，实际=%v", err)
	}
	if invoker.callCount() != 0 {
		t.Fatalf("信任顺序拒绝不得派发")
	}

	approved := dispatchRequest("svc.chat")
	approved.ApprovalToken = "approval-1"
	result, err := router.Dispatch(context.Background(), approved)
	if err != nil {
		t.Fatalf("带 approval token 应放行: %v", err)
	}
	if result.ProviderID != "provider.lowtrust" {
		t.Fatalf("放行后应仍按优先级选择，实际=%s", result.ProviderID)
	}
}

func TestRouterDispatchUnknownNeverRetried(t *testing.T) {
	invoker := &fakeInvoker{err: context.DeadlineExceeded}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.only", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)

	_, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if !errors.Is(err, ErrUnknown) {
		t.Fatalf("歧义失败应归类为 ErrUnknown，实际=%v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("必须透传原始 cause，实际=%v", err)
	}
	receipt, found, err := router.Receipts().Get(context.Background(), "space-a", "key-1", 1)
	if err != nil {
		t.Fatalf("读取回执失败: %v", err)
	}
	if !found || receipt.State != ReceiptInvoked {
		t.Fatalf("未知结果应停在 invoked，实际 found=%v receipt=%+v", found, receipt)
	}

	if _, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat")); !errors.Is(err, ErrUnknown) {
		t.Fatalf("同一幂等键重试必须仍被拒绝为 ErrUnknown，实际=%v", err)
	}
	if invoker.callCount() != 1 {
		t.Fatalf("未知结果绝不能重试，实际调用=%d", invoker.callCount())
	}
}

func TestRouterDispatchDefiniteFailureIsUnavailable(t *testing.T) {
	cause := errors.New("provider not started")
	invoker := &fakeInvoker{err: cause}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.only", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)

	_, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("确定性失败应归类为 ErrUnavailable，实际=%v", err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("必须透传原始 cause，实际=%v", err)
	}
	if strings.Contains(err.Error(), "provider not started") == false {
		t.Fatalf("错误文本必须包含原始错误: %v", err)
	}
}

func TestRouterDispatchRejectsInvalidRequest(t *testing.T) {
	invoker := &fakeInvoker{}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.only", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)

	request := dispatchRequest("svc.chat")
	request.Input = json.RawMessage(`{"broken":`)
	_, err := router.Dispatch(context.Background(), request)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("非法输入应归类为 ErrRejected，实际=%v", err)
	}
	if !strings.Contains(err.Error(), `{"broken":`) {
		t.Fatalf("错误文本必须原样携带原始输入: %v", err)
	}
	if invoker.callCount() != 0 {
		t.Fatalf("非法请求不得派发")
	}
}

func TestRouterVerifiedReceiptReplaysWithoutRedispatch(t *testing.T) {
	invoker := &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{"n":1}`), Receipt: json.RawMessage(`"effect"`)}}
	router := newTestRouter(t, []plugincontract.ServiceDescriptor{
		serviceDescriptor("provider.only", "svc.chat", 10, plugincontract.ServicePlacementCore, ""),
	}, nil, invoker)
	router.trustedQuery = trustedAppliedQuery(json.RawMessage(`{"n":1}`))

	if _, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat")); err != nil {
		t.Fatalf("首次派发失败: %v", err)
	}
	if _, err := router.Verify(context.Background(), VerifyRequest{
		ScopeKey:       "space-a",
		IdempotencyKey: "key-1",
		Attempt:        1,
	}); err != nil {
		t.Fatalf("核验失败: %v", err)
	}

	replayed, err := router.Dispatch(context.Background(), dispatchRequest("svc.chat"))
	if err != nil {
		t.Fatalf("已核验的幂等键应直接复用回执: %v", err)
	}
	if replayed.Receipt.State != ReceiptVerified || string(replayed.Output) != `{"n":1}` {
		t.Fatalf("复用回执不正确: %+v", replayed)
	}
	if invoker.callCount() != 1 {
		t.Fatalf("已核验的幂等键不得重复派发，实际=%d", invoker.callCount())
	}
}

func TestRouterVerifyFailsClosedWithoutTrustedQuery(t *testing.T) {
	router := newTestRouter(t, nil, nil, &fakeInvoker{})
	if _, err := router.Verify(context.Background(), VerifyRequest{ScopeKey: "space-a", IdempotencyKey: "key-1", Attempt: 1}); !errors.Is(err, ErrUnknown) {
		t.Fatalf("缺少可信回执查询必须 fail-closed，实际=%v", err)
	}
}
