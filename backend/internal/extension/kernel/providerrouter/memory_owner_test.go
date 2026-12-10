package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type memoryOwnerInvoker struct {
	calls  int
	output json.RawMessage
	err    error
}

func (i *memoryOwnerInvoker) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	i.calls++
	if i.err != nil {
		return InvokeResult{}, i.err
	}
	output := i.output
	if len(output) == 0 {
		output = json.RawMessage(`{"resources":[]}`)
	}
	return InvokeResult{Output: output}, nil
}

func newMemoryOwnerTestRouter(t *testing.T, providers []plugincontract.ServiceDescriptor, invoker ProviderInvoker) *Router {
	t.Helper()
	router, err := NewRouter(RouterConfig{
		Graph:      plugincontract.ServiceGraphRequest{Providers: providers},
		Invoker:    invoker,
		Receipts:   NewMemoryReceiptStore(),
		Trust:      TrustFunc(func(providerID string) plugincontract.TrustLevel { return plugincontract.TrustUserTrusted }),
		NewTraceID: func() string { return "trace-memory-owner" },
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	return router
}

func memoryPluginProvider(serviceID, providerID string, priority int) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID: providerID,
		Module:     plugincontract.ModuleRef{PluginID: "com.example.memory", ModuleID: "graph"},
		ServiceID:  serviceID,
		Version:    "1.0.0",
		Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
		Placement:  plugincontract.ServicePlacementDevice,
		Priority:   priority,
	}
}

// 登记后 Core 占位使目标可识别，但 HasReplaceableProvider 必须区分 Core 与可替换 Provider。
func TestRegisterMemoryCoreServicesMarksTargetsWithoutFakeReplaceability(t *testing.T) {
	catalog := plugincontract.NewServiceCatalog()
	if err := RegisterMemoryCoreServices(catalog); err != nil {
		t.Fatal(err)
	}
	graph := catalog.GraphRequest()
	if len(graph.Providers) != 2 {
		t.Fatalf("registered providers=%+v", graph.Providers)
	}
	ids := map[string]bool{}
	for _, provider := range graph.Providers {
		ids[provider.ServiceID] = true
	}
	for _, want := range MemoryReadOnlyServiceIDs() {
		if !ids[want] {
			t.Fatalf("service %q not registered: %+v", want, graph.Providers)
		}
	}
	router := newMemoryOwnerTestRouter(t, graph.Providers, &memoryOwnerInvoker{})
	if !router.Routable(t.Context(), business.MemoryGraphServiceID) {
		t.Fatal("core placeholder should make target routable")
	}
	if router.HasReplaceableProvider(t.Context(), business.MemoryGraphServiceID) {
		t.Fatal("core placeholder must not count as replaceable provider")
	}
	dispatcher, err := NewMemoryOwnerDispatcher(router)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dispatcher.DispatchMemoryProvider(t.Context(), business.MemoryGraphServiceID, json.RawMessage(`{}`)); !errors.Is(err, business.ErrMemoryProviderUnavailable) {
		t.Fatalf("core-only dispatch err=%v", err)
	}
}

// 插件 Provider 接管：dispatcher 经共享路由面派发并带回真实来源；失败原样上抛。
func TestMemoryOwnerDispatcherRoutesToPluginProvider(t *testing.T) {
	plugin := memoryPluginProvider(business.MemoryGraphServiceID, "com.example.memory/graph/memory.graph", 50)
	invoker := &memoryOwnerInvoker{}
	router := newMemoryOwnerTestRouter(t, []plugincontract.ServiceDescriptor{plugin}, invoker)
	if !router.HasReplaceableProvider(t.Context(), business.MemoryGraphServiceID) {
		t.Fatal("plugin provider not detected")
	}
	dispatcher, err := NewMemoryOwnerDispatcher(router)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dispatcher.DispatchMemoryProvider(t.Context(), business.MemoryTimelineServiceID, json.RawMessage(`{}`)); !errors.Is(err, business.ErrMemoryProviderUnavailable) {
		t.Fatalf("unregistered service err=%v", err)
	}
	result, err := dispatcher.DispatchMemoryProvider(t.Context(), business.MemoryGraphServiceID, json.RawMessage(`{"memoryId":"m1","depth":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.ProviderID != plugin.ProviderID || !strings.Contains(string(result.Payload), "resources") {
		t.Fatalf("dispatch result=%+v", result)
	}
	if invoker.calls != 1 {
		t.Fatalf("invoker calls=%d", invoker.calls)
	}

	boom := errors.New("plugin failed")
	failing := newMemoryOwnerTestRouter(t, []plugincontract.ServiceDescriptor{plugin}, &memoryOwnerInvoker{err: boom})
	failingDispatcher, err := NewMemoryOwnerDispatcher(failing)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failingDispatcher.DispatchMemoryProvider(t.Context(), business.MemoryGraphServiceID, json.RawMessage(`{}`)); !errors.Is(err, boom) {
		t.Fatalf("plugin error not passed through: %v", err)
	}
}
