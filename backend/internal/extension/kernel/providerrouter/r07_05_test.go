package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

const r0705ServiceID = "memory.search"

// r0705DirectCaller 模拟内核内置内部方法执行口：只记录调用并返回直连结果。
type r0705DirectCaller struct {
	mu    sync.Mutex
	calls []BusinessCallerRequest
}

func (c *r0705DirectCaller) InvokeDirect(_ context.Context, req BusinessCallerRequest) (BusinessCallerResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, req)
	return BusinessCallerResponse{Success: true, Result: json.RawMessage(`{"via":"direct-internal"}`)}, nil
}

func (c *r0705DirectCaller) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func r0705CatalogModule(pluginID string, priority int) plugincontract.CatalogModule {
	return plugincontract.CatalogModule{
		Module:  plugincontract.ModuleRef{PluginID: pluginID, ModuleID: "main"},
		Enabled: true,
		Services: plugincontract.ServiceDeclaration{
			Provides: []plugincontract.ServiceOffer{
				{
					ServiceID:    r0705ServiceID,
					Version:      "1.0.0",
					ContractHash: "hash-v1",
					Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:    plugincontract.ServicePlacementHybrid,
					Priority:     priority,
				},
			},
		},
	}
}

func r0705ProviderID(pluginID string) string {
	return pluginID + "/main/" + r0705ServiceID
}

func r0705Output(providerID string) InvokeResult {
	return InvokeResult{
		Output:  json.RawMessage(`{"provider":"` + providerID + `"}`),
		Receipt: json.RawMessage(`{"ok":true}`),
	}
}

// TestR0705StableBusinessPathParsesGraphOnceAndSwitchesOnRevision 证明 Owner 边界
// 适配器对可替代业务入口按快照路由：稳定路径多次调用只解析一次图，目录 revision
// 变化后同一入口立即切换到新 provider；未声明服务直接走内置内部方法。
func TestR0705StableBusinessPathParsesGraphOnceAndSwitchesOnRevision(t *testing.T) {
	ctx := context.Background()
	catalog := plugincontract.NewServiceCatalog()
	if err := catalog.Replace(r0705CatalogModule("plugin.alpha", 10)); err != nil {
		t.Fatal(err)
	}

	var graphLoads atomic.Int64
	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			graphLoads.Add(1)
			return catalog.GraphRequest(), nil
		},
		GraphRevision: func(context.Context) uint64 {
			return catalog.Revision()
		},
		Trust: TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustVerified
		}),
		Invoker: p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			return r0705Output(req.ProviderID), nil
		}),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	direct := &r0705DirectCaller{}
	adapter, err := NewBusinessCallerAdapter(router, direct)
	if err != nil {
		t.Fatalf("NewBusinessCallerAdapter: %v", err)
	}

	alphaProvider := r0705ProviderID("plugin.alpha")
	if !router.Routable(ctx, r0705ServiceID) {
		t.Fatal("图中已声明的可替代服务必须可路由")
	}

	for i := 0; i < 5; i++ {
		resp, invokeErr := adapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID, Payload: json.RawMessage(`{"q":1}`)})
		if invokeErr != nil {
			t.Fatalf("第 %d 次路由调用失败：%v", i, invokeErr)
		}
		if !resp.Success || string(resp.Result) != `{"provider":"`+alphaProvider+`"}` {
			t.Fatalf("第 %d 次应由 plugin.alpha 服务，实际=%+v", i, resp)
		}
	}
	if graphLoads.Load() != 1 {
		t.Fatalf("稳定路径不得重复解析图，graphLoads=%d", graphLoads.Load())
	}

	resp, invokeErr := adapter.Invoke(ctx, BusinessCallerRequest{Target: "svc.internal.only", Payload: json.RawMessage(`{}`)})
	if invokeErr != nil || !resp.Success || string(resp.Result) != `{"via":"direct-internal"}` {
		t.Fatalf("未声明服务必须直连内部方法，实际=%+v err=%v", resp, invokeErr)
	}
	if direct.callCount() != 1 {
		t.Fatalf("直连内部方法应恰好调用一次，实际=%d", direct.callCount())
	}
	if graphLoads.Load() != 1 {
		t.Fatalf("直连路径不得解析图，graphLoads=%d", graphLoads.Load())
	}

	betaProvider := r0705ProviderID("plugin.beta")
	if err := catalog.Replace(r0705CatalogModule("plugin.beta", 20)); err != nil {
		t.Fatal(err)
	}
	resp, invokeErr = adapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID, Payload: json.RawMessage(`{"q":2}`)})
	if invokeErr != nil || !resp.Success || string(resp.Result) != `{"provider":"`+betaProvider+`"}` {
		t.Fatalf("revision 变化后必须切到 plugin.beta，实际=%+v err=%v", resp, invokeErr)
	}
	if graphLoads.Load() != 2 {
		t.Fatalf("revision 变化后应恰好重新解析一次图，graphLoads=%d", graphLoads.Load())
	}
	if stats := adapter.CacheStats(); stats.Revision != catalog.Revision() || stats.Generation != 1 {
		t.Fatalf("缓存统计应反映最新 revision/generation：%+v revision=%d", stats, catalog.Revision())
	}

	generation := adapter.InvalidateGeneration()
	if generation != 2 {
		t.Fatalf("显式切换应推进 generation，实际=%d", generation)
	}
	resp, invokeErr = adapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID, Payload: json.RawMessage(`{"q":3}`)})
	if invokeErr != nil || string(resp.Result) != `{"provider":"`+betaProvider+`"}` {
		t.Fatalf("generation 切换后新调用必须仍可用，实际=%+v err=%v", resp, invokeErr)
	}
	if stats := adapter.CacheStats(); stats.Generation != generation {
		t.Fatalf("新调用必须使用新 generation：%+v", stats)
	}
}

// TestR0705BusinessCallerAuthorizationCheckedEveryCall 证明授权（信任顺序）在每次
// 派发时重新读取，绝不因快照缓存而跳过：第一次允许 plugin 胜出的信任配置，在第二
// 次调用前被改写后，第二次必须重新判定并拒绝。
func TestR0705BusinessCallerAuthorizationCheckedEveryCall(t *testing.T) {
	ctx := context.Background()
	providerA := "com.example/a/main/memory.search"
	providerB := "com.example/b/main/memory.search"
	graph := plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		fallbackProvider(providerA, 90, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
		fallbackProvider(providerB, 80, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
	}}
	var trustChecks atomic.Int64
	var mu sync.Mutex
	aUntrusted := false
	trustView := TrustFunc(func(providerID string) plugincontract.TrustLevel {
		trustChecks.Add(1)
		mu.Lock()
		defer mu.Unlock()
		if providerID == providerA && aUntrusted {
			return plugincontract.TrustUntrusted
		}
		return plugincontract.TrustVerified
	})
	var graphLoads atomic.Int64
	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			graphLoads.Add(1)
			return graph, nil
		},
		GraphRevision: func(context.Context) uint64 { return 1 },
		Trust:         trustView,
		Invoker: p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			return r0705Output(req.ProviderID), nil
		}),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	adapter, err := NewBusinessCallerAdapter(router, &r0705DirectCaller{})
	if err != nil {
		t.Fatalf("NewBusinessCallerAdapter: %v", err)
	}

	resp, invokeErr := adapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID})
	if invokeErr != nil || string(resp.Result) != `{"provider":"`+providerA+`"}` {
		t.Fatalf("首次应由 plugin A 服务，实际=%+v err=%v", resp, invokeErr)
	}
	checksAfterFirst := trustChecks.Load()
	if checksAfterFirst == 0 {
		t.Fatal("首次派发必须实际检查信任授权")
	}
	if graphLoads.Load() != 1 {
		t.Fatalf("稳定路径不得重复解析图，graphLoads=%d", graphLoads.Load())
	}

	mu.Lock()
	aUntrusted = true
	mu.Unlock()

	_, invokeErr = adapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID})
	if !errors.Is(invokeErr, ErrTrustOrder) {
		t.Fatalf("信任授权变更后第二次必须重新判定并拒绝低信任胜者，实际=%v", invokeErr)
	}
	if trustChecks.Load() <= checksAfterFirst {
		t.Fatalf("第二次派发必须重新检查授权：before=%d after=%d", checksAfterFirst, trustChecks.Load())
	}
	if graphLoads.Load() != 1 {
		t.Fatalf("授权检查不得触发重复图解析，graphLoads=%d", graphLoads.Load())
	}
}

// TestR0705BusinessCallerRecursionGuard 证明适配器结构上不能把自身当作直连叶子，
// 且运行时会拒绝任何经 direct 叶子回指适配器的重入，绝不无限递归。
func TestR0705BusinessCallerRecursionGuard(t *testing.T) {
	ctx := context.Background()
	router := newTestRouter(t, nil, nil, &fakeInvoker{result: InvokeResult{Output: json.RawMessage(`{}`)}})
	direct := &r0705DirectCaller{}
	adapter, err := NewBusinessCallerAdapter(router, direct)
	if err != nil {
		t.Fatalf("NewBusinessCallerAdapter: %v", err)
	}
	if _, implementsDirect := interface{}(adapter).(DirectCaller); implementsDirect {
		t.Fatal("BusinessCallerAdapter 不得实现 DirectCaller，否则可被当作直连叶子造成递归")
	}

	if _, err := NewBusinessCallerAdapter(nil, direct); err == nil {
		t.Fatal("缺少 Router 时必须拒绝构造")
	}
	if _, err := NewBusinessCallerAdapter(router, nil); err == nil {
		t.Fatal("缺少直连内部方法执行口时必须拒绝构造")
	}

	var reentries atomic.Int64
	malicious := r0705ReentrantCaller{adapter: adapter, reentries: &reentries}
	reentrantAdapter, err := NewBusinessCallerAdapter(router, malicious)
	if err != nil {
		t.Fatalf("NewBusinessCallerAdapter: %v", err)
	}
	_, invokeErr := reentrantAdapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID})
	if invokeErr == nil {
		t.Fatal("经直连叶子回指适配器时必须拒绝重入")
	}
	if !strings.Contains(invokeErr.Error(), "拒绝递归") {
		t.Fatalf("重入错误必须原样说明拒绝原因，实际=%v", invokeErr)
	}
	if reentries.Load() != 1 {
		t.Fatalf("直连叶子只应被调用一次，实际=%d", reentries.Load())
	}
}

type r0705ReentrantCaller struct {
	adapter   *BusinessCallerAdapter
	reentries *atomic.Int64
}

func (c r0705ReentrantCaller) InvokeDirect(ctx context.Context, _ BusinessCallerRequest) (BusinessCallerResponse, error) {
	c.reentries.Add(1)
	return c.adapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID})
}

// TestR0705ConcurrentSwitchUsesNewGenerationAndChecksAuthorization 并发切换
// provider/generation 时，每个调用仍逐次检查授权，结果只能来自当前快照选中的
// provider，且切换后的新调用使用新 generation。
func TestR0705ConcurrentSwitchUsesNewGenerationAndChecksAuthorization(t *testing.T) {
	ctx := context.Background()
	const workers = 8
	const iterations = 25

	var mu sync.Mutex
	currentPlugin := "plugin.alpha"
	graphRevision := uint64(1)
	var trustChecks atomic.Int64
	var graphLoads atomic.Int64

	providerOf := func() (string, uint64) {
		mu.Lock()
		defer mu.Unlock()
		return currentPlugin, graphRevision
	}
	switchTo := func(pluginID string) {
		mu.Lock()
		defer mu.Unlock()
		currentPlugin = pluginID
		graphRevision++
	}

	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			graphLoads.Add(1)
			pluginID, _ := providerOf()
			return plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
				{
					ServiceID:    r0705ServiceID,
					ProviderID:   r0705ProviderID(pluginID),
					Module:       plugincontract.ModuleRef{PluginID: pluginID, ModuleID: "main"},
					Version:      "1.0.0",
					ContractHash: "hash-v1",
					Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:    plugincontract.ServicePlacementCore,
					Priority:     10,
				},
			}}, nil
		},
		GraphRevision: func(context.Context) uint64 {
			_, revision := providerOf()
			return revision
		},
		Trust: TrustFunc(func(string) plugincontract.TrustLevel {
			trustChecks.Add(1)
			return plugincontract.TrustVerified
		}),
		Invoker: p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			return r0705Output(req.ProviderID), nil
		}),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	adapter, err := NewBusinessCallerAdapter(router, &r0705DirectCaller{})
	if err != nil {
		t.Fatalf("NewBusinessCallerAdapter: %v", err)
	}

	var workersWG sync.WaitGroup
	results := make([]string, 0, workers*iterations)
	var resultsMu sync.Mutex
	failures := make([]error, 0)
	for worker := 0; worker < workers; worker++ {
		workersWG.Add(1)
		go func(worker int) {
			defer workersWG.Done()
			for index := 0; index < iterations; index++ {
				resp, invokeErr := adapter.Invoke(ctx, BusinessCallerRequest{
					Target:  r0705ServiceID,
					Payload: json.RawMessage(`{"worker":` + strconv.Itoa(worker) + `}`),
				})
				if invokeErr != nil {
					resultsMu.Lock()
					failures = append(failures, invokeErr)
					resultsMu.Unlock()
					continue
				}
				resultsMu.Lock()
				results = append(results, string(resp.Result))
				resultsMu.Unlock()
			}
		}(worker)
	}

	stopSwitcher := make(chan struct{})
	var switcherWG sync.WaitGroup
	switcherWG.Add(1)
	go func() {
		defer switcherWG.Done()
		switches := uint64(0)
		for {
			select {
			case <-stopSwitcher:
				return
			default:
			}
			if switches%2 == 0 {
				switchTo("plugin.beta")
			} else {
				switchTo("plugin.alpha")
			}
			switches++
			adapter.InvalidateGeneration()
		}
	}()
	workersWG.Wait()
	close(stopSwitcher)
	switcherWG.Wait()

	if len(failures) != 0 {
		t.Fatalf("并发切换期间不得有调用失败，实际失败数=%d 首个=%v", len(failures), failures[0])
	}
	if len(results) != workers*iterations {
		t.Fatalf("成功调用数应为 %d，实际=%d", workers*iterations, len(results))
	}
	alphaProvider := r0705ProviderID("plugin.alpha")
	betaProvider := r0705ProviderID("plugin.beta")
	for _, raw := range results {
		if raw != `{"provider":"`+alphaProvider+`"}` && raw != `{"provider":"`+betaProvider+`"}` {
			t.Fatalf("并发结果必须来自当前快照选中的 provider，实际=%s", raw)
		}
	}
	if trustChecks.Load() < int64(len(results)) {
		t.Fatalf("每次派发都必须检查授权：checks=%d calls=%d", trustChecks.Load(), len(results))
	}

	lastGeneration := adapter.InvalidateGeneration()
	if lastGeneration <= 1 {
		t.Fatalf("并发切换必须推进 generation，实际=%d", lastGeneration)
	}
	resp, invokeErr := adapter.Invoke(ctx, BusinessCallerRequest{Target: r0705ServiceID})
	if invokeErr != nil || !resp.Success {
		t.Fatalf("切换结束后新调用必须成功，实际=%+v err=%v", resp, invokeErr)
	}
	if stats := adapter.CacheStats(); stats.Generation != lastGeneration {
		t.Fatalf("新调用必须使用新 generation：%+v", stats)
	}

	_, dispatchErr := router.Dispatch(ctx, DispatchRequest{
		ServiceID:          r0705ServiceID,
		ScopeKey:           "space-a",
		InvocationID:       "inv-stale-gen",
		IdempotencyKey:     "key-stale-gen",
		ExpectedGeneration: lastGeneration - 1,
	})
	if !errors.Is(dispatchErr, ErrUnavailable) {
		t.Fatalf("旧 generation 请求必须被拒绝，实际=%v", dispatchErr)
	}
}
