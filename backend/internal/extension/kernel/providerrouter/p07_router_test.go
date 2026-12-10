package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

type p07InvokerFunc func(ctx context.Context, req InvokeRequest) (InvokeResult, error)

func (f p07InvokerFunc) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	return f(ctx, req)
}

func TestP07HealthFilterReadFallbackPreferenceAndHotSwapGeneration(t *testing.T) {
	ctx := context.Background()
	unhealthyPlugin := false
	failInvoke := false

	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		if req.ProviderID == "plugin.broken" && failInvoke {
			return InvokeResult{}, errors.New("plugin worker crashed")
		}
		return InvokeResult{
			Output:  json.RawMessage(`{"provider":"` + req.ProviderID + `"}`),
			Receipt: json.RawMessage(`{"ok":true}`),
		}, nil
	})

	graph := plugincontract.ServiceGraphRequest{
		Providers: []plugincontract.ServiceDescriptor{
			{ServiceID: "memory.search", ProviderID: "plugin.broken", Module: plugincontract.ModuleRef{PluginID: "plugin.broken", ModuleID: "mod"}, Version: "1.0.0", ContractHash: "h1", Scopes: []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}, Placement: plugincontract.ServicePlacementHybrid, Priority: 90},
			{ServiceID: "memory.search", ProviderID: "plugin.alt", Module: plugincontract.ModuleRef{PluginID: "plugin.alt", ModuleID: "mod"}, Version: "1.0.0", ContractHash: "h1", Scopes: []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}, Placement: plugincontract.ServicePlacementHybrid, Priority: 50},
			{ServiceID: "memory.search", ProviderID: "builtin.core/core/memory.search", Module: plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID}, Version: "1.0.0", ContractHash: "h1", Scopes: []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}, Placement: plugincontract.ServicePlacementCore, Priority: 10},
		},
	}

	router, err := NewRouter(RouterConfig{
		Graph:   graph,
		Invoker: invoker,
		Trust: TrustFunc(func(providerID string) plugincontract.TrustLevel {
			if providerID == "builtin.core/core/memory.search" {
				return plugincontract.TrustSystem
			}
			return plugincontract.TrustVerified
		}),
		HealthCheck: func(providerID string) bool {
			if unhealthyPlugin && providerID == "plugin.broken" {
				return false
			}
			return true
		},
		ReadOnlyOf: readOnlyServices("memory.search"),
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	unhealthyPlugin = true
	_, trustErr := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ScopeKey: "s1", InvocationID: "inv-0", IdempotencyKey: "k0", ContractHash: "h1", ReadOnly: true,
	})
	if !errors.Is(trustErr, ErrTrustOrder) {
		t.Fatalf("expected ErrTrustOrder when lower-trust plugin overrides core without approval, got %v", trustErr)
	}

	resHealthy, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ScopeKey: "s1", InvocationID: "inv-1", IdempotencyKey: "k1", ContractHash: "h1", ReadOnly: true, ApprovalToken: "approved-override",
	})
	if err != nil || resHealthy.ProviderID != "plugin.alt" {
		t.Fatalf("expected unhealthy plugin.broken filtered to plugin.alt, got %+v err=%v", resHealthy, err)
	}

	prefRes, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ScopeKey: "s1", InvocationID: "inv-2", IdempotencyKey: "k2", ContractHash: "h1", ReadOnly: true,
		PreferredProviderID: "builtin.core/core/memory.search", ApprovalToken: "user-pref",
	})
	if err != nil || prefRes.ProviderID != "builtin.core/core/memory.search" {
		t.Fatalf("expected user preferred core provider selected, got %+v err=%v", prefRes, err)
	}

	unhealthyPlugin = false
	failInvoke = true
	fbRes, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ScopeKey: "s1", InvocationID: "inv-3", IdempotencyKey: "k3", ContractHash: "h1", ReadOnly: true, ApprovalToken: "approved-override",
	})
	if err != nil || !fbRes.Fallback || fbRes.ProviderID != "plugin.alt" {
		t.Fatalf("expected read-only failure to fall back to healthy plugin.alt before core, got %+v err=%v", fbRes, err)
	}
	if fbRes.FallbackFrom != "plugin.broken" || len(fbRes.Attempts) == 0 || fbRes.Attempts[0].ProviderID != "plugin.broken" {
		t.Fatalf("fallback must trace the failed primary candidate, got %+v", fbRes.Attempts)
	}

	_, err = router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ScopeKey: "s1", InvocationID: "inv-4", IdempotencyKey: "k4", ContractHash: "h1", ReadOnly: false, ApprovalToken: "approved-override",
	})
	if err == nil {
		t.Fatal("expected side-effect mutating failure NOT to fall back")
	}

	staleGen := router.CurrentGeneration()
	newGen := router.InvalidateGeneration()
	if newGen != staleGen+1 {
		t.Fatalf("expected generation increment %d -> %d", staleGen, newGen)
	}
	_, err = router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ScopeKey: "s1", InvocationID: "inv-5", IdempotencyKey: "k5", ContractHash: "h1", ExpectedGeneration: staleGen,
	})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected stale hot-swap generation rejected with ErrUnavailable, got %v", err)
	}
}
