package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

const fallbackServiceID = "memory.search"

func fallbackProvider(providerID string, priority int, placement plugincontract.ServicePlacement, scopes []plugincontract.ServiceScope) plugincontract.ServiceDescriptor {
	moduleID := providerID
	pluginID := providerID
	if isCoreProviderDescriptor(plugincontract.ServiceDescriptor{ProviderID: providerID}) {
		pluginID = plugincontract.CoreProviderPluginID
		moduleID = plugincontract.CoreProviderModuleID
	}
	return plugincontract.ServiceDescriptor{
		ServiceID:    fallbackServiceID,
		ProviderID:   providerID,
		Module:       plugincontract.ModuleRef{PluginID: pluginID, ModuleID: moduleID},
		Version:      "1.0.0",
		ContractHash: "h1",
		Scopes:       scopes,
		Placement:    placement,
		Priority:     priority,
	}
}

func fallbackChainGraph() plugincontract.ServiceGraphRequest {
	return plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		fallbackProvider("plugin.a", 90, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
		fallbackProvider("plugin.b", 50, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
		fallbackProvider("builtin.core/core/memory.search", 10, plugincontract.ServicePlacementCore, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
	}}
}

func fallbackTrust() TrustResolver {
	return TrustFunc(func(providerID string) plugincontract.TrustLevel {
		if providerID == "builtin.core/core/memory.search" {
			return plugincontract.TrustSystem
		}
		return plugincontract.TrustVerified
	})
}

// fallbackReadOnlyOf 模拟可信装配注入的只读声明：仅 memory.search 被声明为无副作用。
func fallbackReadOnlyOf() func(context.Context, string) bool {
	return readOnlyServices(fallbackServiceID)
}

func readOnlyServices(serviceIDs ...string) func(context.Context, string) bool {
	allowed := make(map[string]bool, len(serviceIDs))
	for _, serviceID := range serviceIDs {
		allowed[strings.TrimSpace(serviceID)] = true
	}
	return func(_ context.Context, serviceID string) bool {
		return allowed[strings.TrimSpace(serviceID)]
	}
}

func fallbackDispatchRequest(id string) DispatchRequest {
	return DispatchRequest{
		ServiceID:      fallbackServiceID,
		ScopeKey:       "s1",
		InvocationID:   id,
		IdempotencyKey: id,
		ContractHash:   "h1",
		ReadOnly:       true,
		ApprovalToken:  "approved-override",
	}
}

func markerOutput(providerID string) InvokeResult {
	return InvokeResult{
		Output:  json.RawMessage(`{"provider":"` + providerID + `"}`),
		Receipt: json.RawMessage(`{"ok":true}`),
	}
}

func TestFallbackChainHealthyAlternateServesBeforeCore(t *testing.T) {
	ctx := context.Background()
	primaryErr := errors.New("plugin a worker crashed")
	calls := make([]string, 0, 3)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		if req.ProviderID == "plugin.a" {
			return InvokeResult{}, primaryErr
		}
		return markerOutput(req.ProviderID), nil
	})

	router, err := NewRouter(RouterConfig{
		Graph:       fallbackChainGraph(),
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		ReadOnlyOf:  fallbackReadOnlyOf(),
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	res, err := router.Dispatch(ctx, fallbackDispatchRequest("fb-alt-1"))
	if err != nil {
		t.Fatalf("expected fallback to plugin.b, got err=%v", err)
	}
	if res.ProviderID != "plugin.b" || !res.Fallback || res.FallbackFrom != "plugin.a" {
		t.Fatalf("expected plugin.b fallback from plugin.a, got %+v", res)
	}
	if len(calls) != 2 || calls[0] != "plugin.a" || calls[1] != "plugin.b" {
		t.Fatalf("fallback must try plugin.b before core, calls=%v", calls)
	}
	if len(res.Attempts) != 1 || res.Attempts[0].ProviderID != "plugin.a" || !strings.Contains(res.Attempts[0].Error, "plugin a worker crashed") {
		t.Fatalf("primary failure must stay traceable, attempts=%+v", res.Attempts)
	}
	if string(res.Output) != `{"provider":"plugin.b"}` {
		t.Fatalf("fallback output must come from plugin.b, got %s", string(res.Output))
	}
}

func TestFallbackChainWithoutApprovalIsBlockedByTrustOrder(t *testing.T) {
	ctx := context.Background()
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		return InvokeResult{}, errors.New("plugin a down")
	})
	router, err := NewRouter(RouterConfig{
		Graph:       fallbackChainGraph(),
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		ReadOnlyOf:  fallbackReadOnlyOf(),
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	req := fallbackDispatchRequest("fb-trust-1")
	req.ApprovalToken = ""
	_, err = router.Dispatch(ctx, req)
	if !errors.Is(err, ErrTrustOrder) {
		t.Fatalf("plugin-first selection over system core requires approval, got %v", err)
	}
}

func TestFallbackChainAlternateUnavailableThenCore(t *testing.T) {
	ctx := context.Background()
	primaryErr := errors.New("plugin a connection lost")
	calls := make([]string, 0, 3)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		if req.ProviderID == "plugin.a" {
			return InvokeResult{}, primaryErr
		}
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:      fallbackChainGraph(),
		Invoker:    invoker,
		Trust:      fallbackTrust(),
		ReadOnlyOf: fallbackReadOnlyOf(),
		HealthCheck: func(providerID string) bool {
			return providerID != "plugin.b"
		},
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	res, err := router.Dispatch(ctx, fallbackDispatchRequest("fb-core-1"))
	if err != nil {
		t.Fatalf("expected core fallback after plugin.b filtered, got err=%v", err)
	}
	if res.ProviderID != "builtin.core/core/memory.search" || !res.Fallback || res.FallbackFrom != "plugin.a" {
		t.Fatalf("expected core fallback, got %+v", res)
	}
	if len(calls) != 2 || calls[0] != "plugin.a" || calls[1] != "builtin.core/core/memory.search" {
		t.Fatalf("unhealthy plugin.b must be skipped before core, calls=%v", calls)
	}
}

func TestFallbackChainNoCoreReturnsUnavailable(t *testing.T) {
	ctx := context.Background()
	errA := errors.New("plugin a exploded")
	errB := errors.New("plugin b exploded")
	calls := make([]string, 0, 2)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		if req.ProviderID == "plugin.a" {
			return InvokeResult{}, errA
		}
		return InvokeResult{}, errB
	})
	graph := plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		fallbackProvider("plugin.a", 90, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
		fallbackProvider("plugin.b", 50, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
	}}
	router, err := NewRouter(RouterConfig{
		Graph:       graph,
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		ReadOnlyOf:  fallbackReadOnlyOf(),
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	req := fallbackDispatchRequest("fb-none-1")
	req.ApprovalToken = ""
	_, dispatchErr := router.Dispatch(ctx, req)
	var typed *DispatchError
	if !errors.As(dispatchErr, &typed) {
		t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
	}
	if typed.Reason != ReasonUnavailable {
		t.Fatalf("expected unavailable when no candidate survives, reason=%q", typed.Reason)
	}
	if !errors.Is(dispatchErr, errA) || !errors.Is(dispatchErr, errB) {
		t.Fatalf("both candidate failures must stay in the cause chain, got %v", dispatchErr)
	}
	if len(calls) != 2 || calls[0] != "plugin.a" || calls[1] != "plugin.b" {
		t.Fatalf("expected plugin.a then plugin.b attempts, calls=%v", calls)
	}
	if len(typed.Attempts) != 2 || typed.Attempts[0].Error != errA.Error() || typed.Attempts[1].Error != errB.Error() {
		t.Fatalf("attempt evidence missing, attempts=%+v", typed.Attempts)
	}
}

func TestFallbackChainPermissionDenialNeverFallsBack(t *testing.T) {
	for _, code := range []string{capability.ErrorCodePermissionDenied, capability.ErrorCodeScopeDenied} {
		t.Run(code, func(t *testing.T) {
			ctx := context.Background()
			calls := 0
			denied := &capability.ToolError{Code: code, Message: "not authorized"}
			invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
				calls++
				return InvokeResult{}, denied
			})
			router, err := NewRouter(RouterConfig{
				Graph:       fallbackChainGraph(),
				Invoker:     invoker,
				Trust:       fallbackTrust(),
				ReadOnlyOf:  fallbackReadOnlyOf(),
				HealthCheck: func(string) bool { return true },
			})
			if err != nil {
				t.Fatalf("NewRouter failed: %v", err)
			}

			_, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("fb-perm-"+code))
			var typed *DispatchError
			if !errors.As(dispatchErr, &typed) {
				t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
			}
			if typed.Reason != ReasonRejected {
				t.Fatalf("permission denial reason=%q want %q", typed.Reason, ReasonRejected)
			}
			var toolErr *capability.ToolError
			if !errors.As(dispatchErr, &toolErr) || toolErr.Code != code {
				t.Fatalf("permission ToolError must be preserved, got %v", dispatchErr)
			}
			if calls != 1 {
				t.Fatalf("permission denial must not fall back: invoker calls=%d", calls)
			}
		})
	}
}

func TestFallbackChainBusinessRejectionNeverFallsBack(t *testing.T) {
	for _, code := range []string{capability.ErrorCodeInvalidInput, capability.ErrorCodeRateLimited, capability.ErrorCodeIdempotencyConflict} {
		t.Run(code, func(t *testing.T) {
			ctx := context.Background()
			calls := 0
			rejected := &capability.ToolError{Code: code, Message: "business rule rejected"}
			invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
				calls++
				return InvokeResult{}, rejected
			})
			router, err := NewRouter(RouterConfig{
				Graph:       fallbackChainGraph(),
				Invoker:     invoker,
				Trust:       fallbackTrust(),
				ReadOnlyOf:  fallbackReadOnlyOf(),
				HealthCheck: func(string) bool { return true },
			})
			if err != nil {
				t.Fatalf("NewRouter failed: %v", err)
			}

			_, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("fb-biz-"+code))
			var typed *DispatchError
			if !errors.As(dispatchErr, &typed) {
				t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
			}
			if typed.Reason == ReasonUnknown {
				t.Fatalf("business rejection must not be classified as unknown, reason=%q", typed.Reason)
			}
			if calls != 1 {
				t.Fatalf("business rejection must not be retried: invoker calls=%d", calls)
			}
		})
	}
}

func TestFallbackChainAmbiguousTimeoutNeverFallsBack(t *testing.T) {
	cases := map[string]error{
		"context_deadline": context.DeadlineExceeded,
		"tool_timeout":     &capability.ToolError{Code: capability.ErrorCodeTimeout, Message: "provider timed out"},
		"cancelled":        &capability.ToolError{Code: capability.ErrorCodeCancelled, Message: "provider cancelled"},
	}
	for name, invokeErr := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			calls := 0
			invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
				calls++
				return InvokeResult{}, invokeErr
			})
			router, err := NewRouter(RouterConfig{
				Graph:       fallbackChainGraph(),
				Invoker:     invoker,
				Trust:       fallbackTrust(),
				ReadOnlyOf:  fallbackReadOnlyOf(),
				HealthCheck: func(string) bool { return true },
			})
			if err != nil {
				t.Fatalf("NewRouter failed: %v", err)
			}

			_, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("fb-amb-"+name))
			var typed *DispatchError
			if !errors.As(dispatchErr, &typed) {
				t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
			}
			if typed.Reason != ReasonUnknown {
				t.Fatalf("ambiguous failure reason=%q want %q", typed.Reason, ReasonUnknown)
			}
			if calls != 1 {
				t.Fatalf("ambiguous failure must not fall back: invoker calls=%d", calls)
			}
		})
	}
}

func TestFallbackChainCandidatePermissionStopsChainBeforeCore(t *testing.T) {
	ctx := context.Background()
	primaryErr := errors.New("plugin a crashed")
	denied := &capability.ToolError{Code: capability.ErrorCodePermissionDenied, Message: "scope not granted"}
	calls := make([]string, 0, 3)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		switch req.ProviderID {
		case "plugin.a":
			return InvokeResult{}, primaryErr
		case "plugin.b":
			return InvokeResult{}, denied
		default:
			return markerOutput(req.ProviderID), nil
		}
	})
	router, err := NewRouter(RouterConfig{
		Graph:       fallbackChainGraph(),
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		ReadOnlyOf:  fallbackReadOnlyOf(),
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	_, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("fb-mid-perm-1"))
	var typed *DispatchError
	if !errors.As(dispatchErr, &typed) {
		t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
	}
	if typed.Reason != ReasonRejected {
		t.Fatalf("candidate permission denial must surface as rejected, reason=%q", typed.Reason)
	}
	var toolErr *capability.ToolError
	if !errors.As(dispatchErr, &toolErr) || toolErr.Code != capability.ErrorCodePermissionDenied {
		t.Fatalf("candidate permission ToolError must be preserved, got %v", dispatchErr)
	}
	if !errors.Is(dispatchErr, primaryErr) {
		t.Fatalf("first failure must stay in the cause chain, got %v", dispatchErr)
	}
	if len(calls) != 2 || calls[0] != "plugin.a" || calls[1] != "plugin.b" {
		t.Fatalf("permission denial at candidate must stop the chain before core, calls=%v", calls)
	}
}

func TestFallbackChainCandidateAmbiguousStopsChainBeforeCore(t *testing.T) {
	ctx := context.Background()
	primaryErr := errors.New("plugin a crashed")
	calls := make([]string, 0, 3)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		switch req.ProviderID {
		case "plugin.a":
			return InvokeResult{}, primaryErr
		case "plugin.b":
			return InvokeResult{}, context.DeadlineExceeded
		default:
			return markerOutput(req.ProviderID), nil
		}
	})
	router, err := NewRouter(RouterConfig{
		Graph:       fallbackChainGraph(),
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		ReadOnlyOf:  fallbackReadOnlyOf(),
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	_, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("fb-mid-amb-1"))
	var typed *DispatchError
	if !errors.As(dispatchErr, &typed) {
		t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
	}
	if typed.Reason != ReasonUnknown {
		t.Fatalf("candidate ambiguous failure must surface as unknown, reason=%q", typed.Reason)
	}
	if !errors.Is(dispatchErr, context.DeadlineExceeded) || !errors.Is(dispatchErr, primaryErr) {
		t.Fatalf("both first failure and ambiguous failure must be preserved, got %v", dispatchErr)
	}
	if len(calls) != 2 || calls[0] != "plugin.a" || calls[1] != "plugin.b" {
		t.Fatalf("ambiguous candidate must stop the chain before core, calls=%v", calls)
	}
}

func TestDispatchScopeGateFiltersCandidatesOnlyWhenRequested(t *testing.T) {
	ctx := context.Background()
	graph := plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		fallbackProvider("plugin.device", 90, plugincontract.ServicePlacementDevice, []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice}),
		fallbackProvider("plugin.global", 50, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
	}}
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:       graph,
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		ReadOnlyOf:  fallbackReadOnlyOf(),
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	scoped := fallbackDispatchRequest("scope-1")
	scoped.Scope = plugincontract.ServiceScopeConversation
	scoped.ApprovalToken = ""
	res, err := router.Dispatch(ctx, scoped)
	if err != nil {
		t.Fatalf("conversation-scoped dispatch should fall through to global plugin, got err=%v", err)
	}
	if res.ProviderID != "plugin.global" {
		t.Fatalf("device-only provider must be scope-filtered, got %s", res.ProviderID)
	}
	foundScopeGate := false
	for _, rejection := range res.Trace.Rejections {
		if rejection.Gate == GateScope && rejection.ProviderID == "plugin.device" {
			foundScopeGate = true
		}
	}
	if !foundScopeGate {
		t.Fatalf("scope gate rejection must be traced, rejections=%+v", res.Trace.Rejections)
	}

	unscoped := fallbackDispatchRequest("scope-2")
	unscoped.ApprovalToken = ""
	res, err = router.Dispatch(ctx, unscoped)
	if err != nil {
		t.Fatalf("unscoped dispatch failed: %v", err)
	}
	if res.ProviderID != "plugin.device" {
		t.Fatalf("without a requested scope the device provider stays eligible, got %s", res.ProviderID)
	}
}
