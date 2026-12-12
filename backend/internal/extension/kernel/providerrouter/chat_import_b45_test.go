package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type b45ChatImportInvoker struct {
	calls int
}

func (i *b45ChatImportInvoker) Invoke(_ context.Context, _ InvokeRequest) (InvokeResult, error) {
	i.calls++
	return InvokeResult{Output: json.RawMessage(`{"imported":true}`)}, nil
}

func b45ChatImportRouter(t *testing.T, catalog *plugincontract.ServiceCatalog, invoker ProviderInvoker) *Router {
	t.Helper()
	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			return catalog.GraphRequest(), nil
		},
		GraphRevision: func(context.Context) uint64 { return catalog.Revision() },
		Invoker:       invoker,
		Trust:         TrustFunc(func(string) plugincontract.TrustLevel { return plugincontract.TrustSystem }),
		NewTraceID:    func() string { return "trace-b45" },
	})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

func b45ChatImportCatalog(t *testing.T) *plugincontract.ServiceCatalog {
	t.Helper()
	catalog := plugincontract.NewServiceCatalog()
	if err := RegisterChatImportCoreService(catalog); err != nil {
		t.Fatal(err)
	}
	return catalog
}

func TestB45ChatImportOfferRegistration(t *testing.T) {
	catalog := b45ChatImportCatalog(t)
	module, found := catalog.Get(plugincontract.ModuleRef{
		PluginID: plugincontract.CoreProviderPluginID,
		ModuleID: plugincontract.CoreProviderModuleID,
	})
	if !found {
		t.Fatal("builtin.core/core 模块未登记")
	}
	if !module.Enabled || len(module.Services.Provides) != 1 {
		t.Fatalf("offer 声明异常：%+v", module.Services)
	}
	offer := module.Services.Provides[0]
	if offer.ServiceID != plugincontract.CoreChatImportServiceID ||
		offer.Version != plugincontract.CoreDescriptorVersion ||
		offer.ContractHash != plugincontract.CoreChatImportContractHash ||
		offer.Placement != plugincontract.ServicePlacementDevice ||
		offer.Priority != plugincontract.CoreServicePriority {
		t.Fatalf("offer 契约异常：%+v", offer)
	}
	if len(offer.Scopes) != 1 || offer.Scopes[0] != plugincontract.ServiceScopeDevice {
		t.Fatalf("offer scopes 异常：%+v", offer.Scopes)
	}
	graph := catalog.GraphRequest()
	if len(graph.Providers) != 1 || graph.Providers[0].ProviderID != "builtin.core/core/chat.import" {
		t.Fatalf("服务图未登记 chat.import：%+v", graph.Providers)
	}
}

func TestB45ChatImportRoutableAndReceiptChain(t *testing.T) {
	ctx := context.Background()
	catalog := b45ChatImportCatalog(t)
	invoker := &b45ChatImportInvoker{}
	router := b45ChatImportRouter(t, catalog, invoker)

	if !router.Routable(ctx, plugincontract.CoreChatImportServiceID) {
		t.Fatal("chat.import 必须 Routable=true")
	}

	result, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID:      plugincontract.CoreChatImportServiceID,
		ScopeKey:       "space-b45",
		InvocationID:   "inv-b45-1",
		IdempotencyKey: "idem-b45-1",
		Input:          json.RawMessage(`{"operation":"parse"}`),
	})
	if err != nil {
		t.Fatalf("Dispatch 失败：%v", err)
	}
	if result.ProviderID != "builtin.core/core/chat.import" {
		t.Fatalf("ProviderID=%q", result.ProviderID)
	}
	if got := string(result.Output); got != `{"imported":true}` {
		t.Fatalf("Output=%s", got)
	}
	if result.Receipt.Attempt != 1 || result.Receipt.State != ReceiptReceipted {
		t.Fatalf("回执 attempt/state 异常：%+v", result.Receipt)
	}
	receipt, found, err := router.Receipt(ctx, "space-b45", "idem-b45-1", 1)
	if err != nil || !found {
		t.Fatalf("回执不可读：found=%t err=%v", found, err)
	}
	if receipt.State != ReceiptReceipted {
		t.Fatalf("落盘回执状态=%q", receipt.State)
	}
	verified, err := router.Verify(ctx, VerifyRequest{
		ScopeKey:       "space-b45",
		IdempotencyKey: "idem-b45-1",
		Attempt:        1,
		Evidence:       json.RawMessage(`{"provider":"builtin.core/core/chat.import"}`),
	})
	if err != nil {
		t.Fatalf("Verify 失败：%v", err)
	}
	if verified.State != ReceiptVerified {
		t.Fatalf("核验后状态=%q", verified.State)
	}
	if invoker.calls != 1 {
		t.Fatalf("invoker 调用次数=%d", invoker.calls)
	}
}

func TestB45ChatImportIdempotencyConflictOnDifferentInput(t *testing.T) {
	ctx := context.Background()
	catalog := b45ChatImportCatalog(t)
	invoker := &b45ChatImportInvoker{}
	router := b45ChatImportRouter(t, catalog, invoker)

	base := DispatchRequest{
		ServiceID:      plugincontract.CoreChatImportServiceID,
		ScopeKey:       "space-b45",
		InvocationID:   "inv-b45-conflict",
		IdempotencyKey: "idem-b45-conflict",
		Input:          json.RawMessage(`{"operation":"parse"}`),
	}
	if _, err := router.Dispatch(ctx, base); err != nil {
		t.Fatalf("首次派发失败：%v", err)
	}
	changed := base
	changed.Input = json.RawMessage(`{"operation":"promote","input":{"batchId":"b-2"}}`)
	_, err := router.Dispatch(ctx, changed)
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("同 key 异输入必须幂等拒绝，实际 %v", err)
	}
	if invoker.calls != 1 {
		t.Fatalf("幂等冲突不得再次调用 invoker，实际 %d", invoker.calls)
	}
}

func TestB45ChatImportFailClosedWithoutCandidate(t *testing.T) {
	ctx := context.Background()
	catalog := plugincontract.NewServiceCatalog()
	invoker := &b45ChatImportInvoker{}
	router := b45ChatImportRouter(t, catalog, invoker)

	if router.Routable(ctx, plugincontract.CoreChatImportServiceID) {
		t.Fatal("空图下 chat.import 必须 Routable=false")
	}
	_, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID:      plugincontract.CoreChatImportServiceID,
		ScopeKey:       "space-b45",
		InvocationID:   "inv-b45-empty",
		IdempotencyKey: "idem-b45-empty",
		Input:          json.RawMessage(`{}`),
	})
	if !errors.Is(err, ErrNoBuiltin) {
		t.Fatalf("无候选必须 fail-closed ErrNoBuiltin，实际 %v", err)
	}
	if ReasonOf(err) != ReasonNoBuiltin {
		t.Fatalf("reason=%q", ReasonOf(err))
	}
	if invoker.calls != 0 {
		t.Fatalf("无候选不得调用 invoker，实际 %d", invoker.calls)
	}
}
