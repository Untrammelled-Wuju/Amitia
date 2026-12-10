package providerrouter

import (
	"context"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func TestPermissionDenialIsNotTreatedAsBypassableFault(t *testing.T) {
	ctx := context.Background()
	calls := 0
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls++
		return InvokeResult{}, &capability.ToolError{Code: capability.ErrorCodePermissionDenied, Message: "not authorized"}
	})

	graph := plugincontract.ServiceGraphRequest{
		Providers: []plugincontract.ServiceDescriptor{
			{ServiceID: "memory.search", ProviderID: "plugin.deny", Module: plugincontract.ModuleRef{PluginID: "plugin.deny", ModuleID: "mod"}, Version: "1.0.0", ContractHash: "h1", Scopes: []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}, Placement: plugincontract.ServicePlacementHybrid, Priority: 90},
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
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	_, dispatchErr := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ScopeKey: "s1", InvocationID: "perm-1", IdempotencyKey: "pk-perm-1", ContractHash: "h1", ReadOnly: true, ApprovalToken: "approved-override",
	})
	if dispatchErr == nil {
		t.Fatal("permission denial must surface as an error")
	}
	var typed *DispatchError
	if !errors.As(dispatchErr, &typed) {
		t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
	}
	if typed.Reason != ReasonRejected {
		t.Fatalf("permission denial reason=%q want %q", typed.Reason, ReasonRejected)
	}
	if calls != 1 {
		t.Fatalf("core fallback must not retry a permission denial: invoker calls=%d", calls)
	}
}
