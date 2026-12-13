package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func healthAwareCacheRouter(t *testing.T, healthy *atomic.Bool, graphLoads *atomic.Int64) *Router {
	t.Helper()
	catalog := plugincontract.NewServiceCatalog()
	if err := catalog.Replace(plugincontract.CatalogModule{
		Module:  plugincontract.ModuleRef{PluginID: "plugin.alpha", ModuleID: "main"},
		Enabled: true,
		Services: plugincontract.ServiceDeclaration{
			Provides: []plugincontract.ServiceOffer{{
				ServiceID:    "memory.search",
				Version:      "1.0.0",
				ContractHash: "hash-v1",
				Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
				Placement:    plugincontract.ServicePlacementHybrid,
				Priority:     90,
			}},
		},
	}); err != nil {
		t.Fatalf("catalog replace: %v", err)
	}
	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			graphLoads.Add(1)
			return catalog.GraphRequest(), nil
		},
		GraphRevision: func(context.Context) uint64 { return catalog.Revision() },
		Trust: TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustVerified
		}),
		Invoker: p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			return markerOutput(req.ProviderID), nil
		}),
		HostHealth: func(string, plugincontract.ModuleRef) bool { return healthy.Load() },
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	return router
}

// TestRouterCachedGraphStillEvaluatesRealHostHealth 证明图快照缓存命中后，宿主
// 健康仍按次真实判定：崩溃后即使命中缓存也不会误路由，恢复后立即重新可服务。
func TestRouterCachedGraphStillEvaluatesRealHostHealth(t *testing.T) {
	ctx := context.Background()
	var healthy atomic.Bool
	healthy.Store(true)
	var graphLoads atomic.Int64
	router := healthAwareCacheRouter(t, &healthy, &graphLoads)

	first, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ContractHash: "hash-v1", ScopeKey: "space:core",
		IdempotencyKey: "k-health-1", InvocationID: "inv-health-1",
	})
	if err != nil || first.ProviderID != "plugin.alpha/main/memory.search" {
		t.Fatalf("健康时应服务：%+v err=%v", first, err)
	}
	if graphLoads.Load() != 1 {
		t.Fatalf("首次派发应加载一次图，实际=%d", graphLoads.Load())
	}

	healthy.Store(false)
	second, dispatchErr := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ContractHash: "hash-v1", ScopeKey: "space:core",
		IdempotencyKey: "k-health-2", InvocationID: "inv-health-2",
	})
	if !errors.Is(dispatchErr, ErrUnavailable) {
		t.Fatalf("宿主崩溃必须拒绝路由，实际=%+v err=%v", second, dispatchErr)
	}
	foundGate := false
	for _, rejection := range second.Trace.Rejections {
		if rejection.Gate == GateHostHealth && rejection.ProviderID == "plugin.alpha/main/memory.search" {
			foundGate = true
		}
	}
	if !foundGate {
		t.Fatalf("真实健康拒绝必须入 trace：%+v", second.Trace.Rejections)
	}
	if graphLoads.Load() != 1 {
		t.Fatalf("健康判定不得绕过图缓存，实际加载=%d", graphLoads.Load())
	}

	healthy.Store(true)
	third, retryErr := router.Dispatch(ctx, DispatchRequest{
		ServiceID: "memory.search", ContractHash: "hash-v1", ScopeKey: "space:core",
		IdempotencyKey: "k-health-3", InvocationID: "inv-health-3",
	})
	if retryErr != nil || third.ProviderID != "plugin.alpha/main/memory.search" {
		t.Fatalf("宿主恢复后必须立即重新可服务：%+v err=%v", third, retryErr)
	}
	if graphLoads.Load() != 1 {
		t.Fatalf("恢复判定不得重复加载图，实际=%d", graphLoads.Load())
	}
}

func TestDispatchFailureClassification(t *testing.T) {
	validation := &capability.ToolError{Code: capability.ErrorCodeInvalidInput, Category: capability.ToolErrorCategoryValidation, Message: "bad input"}
	cases := []struct {
		name   string
		err    error
		want   dispatchFailureClass
		reason Reason
	}{
		{name: "plain_infrastructure", err: errors.New("worker crashed"), want: dispatchFailureInfrastructure, reason: ReasonUnavailable},
		{name: "timeout_is_ambiguous", err: &capability.ToolError{Code: capability.ErrorCodeTimeout, Message: "timeout"}, want: dispatchFailureAmbiguous, reason: ReasonUnknown},
		{name: "cancel_is_ambiguous", err: &capability.ToolError{Code: capability.ErrorCodeCancelled, Message: "cancel"}, want: dispatchFailureAmbiguous, reason: ReasonUnknown},
		{name: "idempotency_indeterminate_is_ambiguous", err: &capability.ToolError{Code: capability.ErrorCodeIdempotencyIndeterminate, Message: "indeterminate"}, want: dispatchFailureAmbiguous, reason: ReasonUnknown},
		{name: "deadline_is_ambiguous", err: context.DeadlineExceeded, want: dispatchFailureAmbiguous, reason: ReasonUnknown},
		{name: "permission_is_rejected", err: &capability.ToolError{Code: capability.ErrorCodePermissionDenied, Message: "denied"}, want: dispatchFailurePermission, reason: ReasonRejected},
		{name: "scope_denied_is_rejected", err: &capability.ToolError{Code: capability.ErrorCodeScopeDenied, Message: "scope denied"}, want: dispatchFailurePermission, reason: ReasonRejected},
		{name: "validation_is_business", err: validation, want: dispatchFailureBusiness, reason: ReasonRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyDispatchFailure(tc.err); got != tc.want {
				t.Fatalf("故障分类错误：got=%v want=%v", got, tc.want)
			}
			if got := dispatchFailureReason(tc.want); got != tc.reason {
				t.Fatalf("故障 reason 错误：got=%q want=%q", got, tc.reason)
			}
		})
	}
	if classifyDispatchFailure(nil) != dispatchFailureInfrastructure {
		t.Fatal("nil 故障不得归类为歧义")
	}
	encoded, err := json.Marshal(cases[0].err.Error())
	if err != nil || len(encoded) == 0 {
		t.Fatalf("故障样本必须可编码供观察：%v", err)
	}
}
