package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func r0704Graph(primaryPriority int) plugincontract.ServiceGraphRequest {
	return plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		{
			ServiceID:    fallbackServiceID,
			ProviderID:   "com.example/a/main/memory.search",
			Module:       plugincontract.ModuleRef{PluginID: "com.example/a", ModuleID: "main"},
			Version:      "1.0.0",
			ContractHash: "h1",
			Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
			Placement:    plugincontract.ServicePlacementHybrid,
			Priority:     primaryPriority,
		},
		{
			ServiceID:    fallbackServiceID,
			ProviderID:   "builtin.core/core/memory.search",
			Module:       plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID},
			Version:      "1.0.0",
			ContractHash: "h1",
			Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
			Placement:    plugincontract.ServicePlacementCore,
			Priority:     10,
		},
	}}
}

func r0704Trust() TrustResolver {
	return TrustFunc(func(providerID string) plugincontract.TrustLevel {
		if providerID == "builtin.core/core/memory.search" {
			return plugincontract.TrustSystem
		}
		return plugincontract.TrustVerified
	})
}

// TestR0704RealHostHealthFiltersBeforeSelection 证明路由候选过滤使用真实宿主
// 健康判定（带模块坐标），不健康的插件在选主前即被剔除，业务直接落到 Core。
func TestR0704RealHostHealthFiltersBeforeSelection(t *testing.T) {
	ctx := context.Background()
	seen := make([]plugincontract.ModuleRef, 0, 2)
	calls := make([]string, 0, 2)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:   r0704Graph(90),
		Invoker: invoker,
		Trust:   r0704Trust(),
		ReadOnlyOf: func(context.Context, string) bool {
			return true
		},
		HostHealth: func(providerID string, module plugincontract.ModuleRef) bool {
			seen = append(seen, module)
			return providerID == "builtin.core/core/memory.search"
		},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	req := fallbackDispatchRequest("r0704-host-filter")
	req.ApprovalToken = ""
	result, dispatchErr := router.Dispatch(ctx, req)
	if dispatchErr != nil {
		t.Fatalf("不健康插件应直接回落 Core：%+v err=%v", result, dispatchErr)
	}
	if result.ProviderID != "builtin.core/core/memory.search" {
		t.Fatalf("应由 Core 服务，实际=%s", result.ProviderID)
	}
	if len(calls) != 1 || calls[0] != "builtin.core/core/memory.search" {
		t.Fatalf("不健康插件不得被调用，calls=%v", calls)
	}
	foundHostGate := false
	for _, rejection := range result.Trace.Rejections {
		if rejection.Gate == GateHostHealth && rejection.ProviderID == "com.example/a/main/memory.search" {
			foundHostGate = true
		}
	}
	if !foundHostGate {
		t.Fatalf("真实宿主健康拒绝必须入 trace：%+v", result.Trace.Rejections)
	}
	if len(seen) == 0 || seen[0].PluginID != "com.example/a" || seen[0].ModuleID != "main" {
		t.Fatalf("HostHealth 必须收到真实模块坐标：%+v", seen)
	}
}

// TestR0704RealHostFailureFallsBackToCore 证明真实宿主门通过后的运行时故障仍沿
// 回退链落到 Core，且 Core 不受插件故障影响。
func TestR0704RealHostFailureFallsBackToCore(t *testing.T) {
	ctx := context.Background()
	crash := errors.New("real plugin host crashed")
	calls := make([]string, 0, 2)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		if req.ProviderID == "com.example/a/main/memory.search" {
			return InvokeResult{}, crash
		}
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:   r0704Graph(90),
		Invoker: invoker,
		Trust:   r0704Trust(),
		ReadOnlyOf: func(context.Context, string) bool {
			return true
		},
		HostHealth: func(providerID string, _ plugincontract.ModuleRef) bool {
			return providerID != "missing.provider"
		},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	req := fallbackDispatchRequest("r0704-host-crash")
	req.ApprovalToken = "approved-override"
	result, dispatchErr := router.Dispatch(ctx, req)
	if dispatchErr != nil || !result.Fallback || result.ProviderID != "builtin.core/core/memory.search" {
		t.Fatalf("真实插件崩溃应回落 Core：%+v err=%v", result, dispatchErr)
	}
	if len(calls) != 2 || calls[1] != "builtin.core/core/memory.search" {
		t.Fatalf("回退链必须落到 Core，calls=%v", calls)
	}
}

// TestR0704UntrustedPluginCannotSuppressCore 证明不可信插件优先级低于 Core 时
// 根本不会被选中；插件即使被高优先级选中并故障，Core 仍是独立可用的回退终点。
func TestR0704UntrustedPluginCannotSuppressCore(t *testing.T) {
	ctx := context.Background()

	t.Run("core_priority_wins_without_touching_plugin", func(t *testing.T) {
		calls := 0
		invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			calls++
			return markerOutput(req.ProviderID), nil
		})
		graph := r0704Graph(10)
		router, err := NewRouter(RouterConfig{
			Graph:   graph,
			Invoker: invoker,
			Trust: TrustFunc(func(providerID string) plugincontract.TrustLevel {
				if providerID == "builtin.core/core/memory.search" {
					return plugincontract.TrustSystem
				}
				return plugincontract.TrustUntrusted
			}),
			ReadOnlyOf: func(context.Context, string) bool { return true },
			HostHealth: func(string, plugincontract.ModuleRef) bool { return true },
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		result, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("r0704-isolation-1"))
		if dispatchErr != nil || result.ProviderID != "builtin.core/core/memory.search" {
			t.Fatalf("Core 优先时必须由 Core 服务：%+v err=%v", result, dispatchErr)
		}
		if calls != 1 {
			t.Fatalf("不得调用被压制的不可信插件：calls=%d", calls)
		}
	})

	t.Run("plugin_crash_still_falls_back_to_core", func(t *testing.T) {
		calls := make([]string, 0, 2)
		invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			calls = append(calls, req.ProviderID)
			if req.ProviderID == "com.example/a/main/memory.search" {
				return InvokeResult{}, errors.New("untrusted plugin exploded")
			}
			return markerOutput(req.ProviderID), nil
		})
		router, err := NewRouter(RouterConfig{
			Graph:   r0704Graph(90),
			Invoker: invoker,
			Trust: TrustFunc(func(providerID string) plugincontract.TrustLevel {
				if providerID == "builtin.core/core/memory.search" {
					return plugincontract.TrustSystem
				}
				return plugincontract.TrustUntrusted
			}),
			ReadOnlyOf: func(context.Context, string) bool { return true },
			HostHealth: func(string, plugincontract.ModuleRef) bool { return true },
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		req := fallbackDispatchRequest("r0704-isolation-2")
		req.ApprovalToken = "approved-override"
		result, dispatchErr := router.Dispatch(ctx, req)
		if dispatchErr != nil || result.ProviderID != "builtin.core/core/memory.search" {
			t.Fatalf("不可信插件崩溃不得拖垮 Core：%+v err=%v", result, dispatchErr)
		}
		if len(result.Attempts) != 1 || result.Attempts[0].ProviderID != "com.example/a/main/memory.search" {
			t.Fatalf("失败插件证据必须保留：%+v", result.Attempts)
		}
	})
}

// TestR0704FallbackChainRechecksRealHostHealth 证明回退链逐候选重新应用真实
// 宿主健康门：主插件故障后，健康门未通过的备用插件被跳过，最终由 Core 服务。
func TestR0704FallbackChainRechecksRealHostHealth(t *testing.T) {
	ctx := context.Background()
	graph := plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		fallbackProvider("plugin.a", 90, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
		fallbackProvider("plugin.b", 50, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
		fallbackProvider("builtin.core/core/memory.search", 10, plugincontract.ServicePlacementCore, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
	}}
	calls := make([]string, 0, 3)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		if req.ProviderID == "plugin.a" {
			return InvokeResult{}, errors.New("primary host lost")
		}
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:   graph,
		Invoker: invoker,
		Trust:   fallbackTrust(),
		ReadOnlyOf: func(context.Context, string) bool {
			return true
		},
		HostHealth: func(providerID string, _ plugincontract.ModuleRef) bool {
			return providerID != "plugin.b"
		},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	req := fallbackDispatchRequest("r0704-fallback-host-health")
	result, dispatchErr := router.Dispatch(ctx, req)
	if dispatchErr != nil || result.ProviderID != "builtin.core/core/memory.search" {
		t.Fatalf("应跳过备用插件并回落 Core：%+v err=%v", result, dispatchErr)
	}
	if len(calls) != 2 || calls[0] != "plugin.a" || calls[1] != "builtin.core/core/memory.search" {
		t.Fatalf("不健康备用插件不得被调用，calls=%v", calls)
	}
}

// TestR0704HostHealthOnlyApprovesStableCandidate 证明装配方只批准稳定 generation
// 对应的候选时，路由不会选择同服务的其他候选。
func TestR0704HostHealthOnlyApprovesStableCandidate(t *testing.T) {
	ctx := context.Background()
	graph := plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		{
			ServiceID:    fallbackServiceID,
			ProviderID:   "com.example/stable/main/memory.search",
			Module:       plugincontract.ModuleRef{PluginID: "com.example/stable", ModuleID: "main"},
			Version:      "1.0.0",
			ContractHash: "h1",
			Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
			Placement:    plugincontract.ServicePlacementHybrid,
			Priority:     80,
		},
		{
			ServiceID:    fallbackServiceID,
			ProviderID:   "com.example/inflight/main/memory.search",
			Module:       plugincontract.ModuleRef{PluginID: "com.example/inflight", ModuleID: "main"},
			Version:      "1.0.0",
			ContractHash: "h1",
			Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
			Placement:    plugincontract.ServicePlacementHybrid,
			Priority:     90,
		},
	}}
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		return InvokeResult{Output: json.RawMessage(`{"provider":"` + req.ProviderID + `"}`)}, nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:   graph,
		Invoker: invoker,
		Trust:   r0704Trust(),
		ReadOnlyOf: func(context.Context, string) bool {
			return true
		},
		HostHealth: func(providerID string, _ plugincontract.ModuleRef) bool {
			return providerID == "com.example/stable/main/memory.search"
		},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	result, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("r0704-stable-gen"))
	if dispatchErr != nil || result.ProviderID != "com.example/stable/main/memory.search" {
		t.Fatalf("只有稳定 generation 候选可服务：%+v err=%v", result, dispatchErr)
	}
}
