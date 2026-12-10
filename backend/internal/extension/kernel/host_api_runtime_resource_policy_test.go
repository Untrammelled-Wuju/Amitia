package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/gamehost/resource"
)

type stubResourceResolver struct {
	samples map[resource.UsageDimension]resource.UsageSample
}

func (s stubResourceResolver) ResolveUsage(_, _ string) map[resource.UsageDimension]resource.UsageSample {
	return s.samples
}

func newResourcePolicyTestViewer() *resource.ResourcePolicyViewer {
	return resource.NewResourcePolicyViewerWithClock(stubResourceResolver{samples: map[resource.UsageDimension]resource.UsageSample{
		resource.UsageMemoryBytes: {Used: 128, Limit: 512, Available: true, Enforced: true},
	}}, func() int64 { return 0 })
}

func TestGameHostResourcePolicyRouteDiscoveryAndMetadata(t *testing.T) {
	gw := makeHealthTestGateway()
	if err := registerGameHostResourcePolicyRoutes(gw, newResourcePolicyTestViewer()); err != nil {
		t.Fatalf("registerGameHostResourcePolicyRoutes: %v", err)
	}
	route, ok := gw.QueryCapability(context.Background(), host_api.MethodRuntimeResourcePolicy)
	if !ok {
		t.Fatal("expected host.runtime.resource_policy to be registered")
	}
	if route.Version != 1 {
		t.Errorf("expected version 1, got %d", route.Version)
	}
	if route.RiskLevel != host_api.RiskLow {
		t.Errorf("expected risk low, got %s", route.RiskLevel)
	}
	if route.SideEffectLevel != host_api.SideEffectReadOnly {
		t.Errorf("expected read_only side effect, got %s", route.SideEffectLevel)
	}
	if route.Timeout <= 0 || route.Timeout > 5*time.Second {
		t.Errorf("expected timeout within 5s guardrail, got %s", route.Timeout)
	}
	if len(route.Permission) != 1 || route.Permission[0].Name != "runtime.health.read" || route.Permission[0].Resource != "runtime" {
		t.Fatalf("unexpected permission requirements: %+v", route.Permission)
	}
	if !route.ScopePolicy.Namespaced {
		t.Error("expected namespaced scope policy")
	}
	found := false
	for _, method := range gw.ListMethods(context.Background()) {
		if method == host_api.MethodRuntimeResourcePolicy {
			found = true
		}
	}
	if !found {
		t.Error("expected method in gateway ListMethods")
	}
}

func TestGameHostResourcePolicyRouteReturnsStructuredView(t *testing.T) {
	gw := makeHealthTestGateway()
	if err := registerGameHostResourcePolicyRoutes(gw, newResourcePolicyTestViewer()); err != nil {
		t.Fatalf("registerGameHostResourcePolicyRoutes: %v", err)
	}
	result := gw.Call(context.Background(), host_api.CallRequest{
		CallID: "call-resource-policy-1",
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{
			InstanceID:  "rt-policy-1",
			ExtensionID: "com.example/policy-test",
			ModuleID:    "main",
			Generation:  1,
		},
		Method:   host_api.MethodRuntimeResourcePolicy,
		Version:  1,
		Input:    json.RawMessage(`{"serviceId":"svc-policy-1"}`),
		Deadline: time.Now().Add(5 * time.Second),
	})
	if result.Status != host_api.StatusSuccess {
		t.Fatalf("expected success, got %s: %+v", result.Status, result.Error)
	}
	var view resource.ResourcePolicyView
	if err := json.Unmarshal(result.Output, &view); err != nil {
		t.Fatalf("decode ResourcePolicyView: %v", err)
	}
	if view.RuntimeID != "rt-policy-1" || view.ServiceID != "svc-policy-1" {
		t.Fatalf("unexpected identity echo: %+v", view)
	}
	if len(view.Limits) != 9 {
		t.Fatalf("expected 9 limit dimensions, got %d", len(view.Limits))
	}
	if view.GeneratedAt != 0 {
		t.Errorf("expected GeneratedAt to remain 0 this round, got %d", view.GeneratedAt)
	}
	byDimension := make(map[resource.UsageDimension]resource.ResourceLimitView, len(view.Limits))
	for _, limit := range view.Limits {
		byDimension[limit.Dimension] = limit
	}
	memory, ok := byDimension[resource.UsageMemoryBytes]
	if !ok || memory.Used != 128 || memory.Limit != 512 || !memory.Available || !memory.Enforced {
		t.Fatalf("unexpected memory limit view: %+v", memory)
	}
}

func TestGameHostResourcePolicyRouteRequiresServiceID(t *testing.T) {
	gw := makeHealthTestGateway()
	if err := registerGameHostResourcePolicyRoutes(gw, newResourcePolicyTestViewer()); err != nil {
		t.Fatalf("registerGameHostResourcePolicyRoutes: %v", err)
	}
	request := host_api.CallRequest{
		CallID: "call-resource-policy-missing",
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{
			InstanceID:  "rt-policy-2",
			ExtensionID: "com.example/policy-test",
			ModuleID:    "main",
			Generation:  1,
		},
		Method:   host_api.MethodRuntimeResourcePolicy,
		Version:  1,
		Deadline: time.Now().Add(5 * time.Second),
	}
	for _, input := range []json.RawMessage{nil, json.RawMessage(`{}`), json.RawMessage(`{"serviceId":"  "}`)} {
		request.Input = input
		result := gw.Call(context.Background(), request)
		if result.Status != host_api.StatusFailed || result.Error == nil || result.Error.Code != host_api.ErrorCodeInputInvalid {
			t.Fatalf("input %s: expected input_invalid failure, got status=%s error=%+v", input, result.Status, result.Error)
		}
	}
	request.Input = json.RawMessage(`{`)
	result := gw.Call(context.Background(), request)
	if result.Status != host_api.StatusFailed || result.Error == nil || result.Error.Code != host_api.ErrorCodeInputInvalid {
		t.Fatalf("malformed input: expected input_invalid failure, got status=%s error=%+v", result.Status, result.Error)
	}
}

func TestGameHostResourcePolicyRouteMapsCancelledContext(t *testing.T) {
	gw := makeHealthTestGateway()
	if err := registerGameHostResourcePolicyRoutes(gw, newResourcePolicyTestViewer()); err != nil {
		t.Fatalf("registerGameHostResourcePolicyRoutes: %v", err)
	}
	route, ok := gw.QueryCapability(context.Background(), host_api.MethodRuntimeResourcePolicy)
	if !ok {
		t.Fatal("expected route to be registered")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := route.Handler(ctx, host_api.CallRequest{
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{InstanceID: "rt-policy-3"},
		Input:           json.RawMessage(`{"serviceId":"svc-policy-3"}`),
	})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if result.Status != host_api.StatusCancelled || result.Error == nil || result.Error.Code != host_api.ErrorCodeCancelled {
		t.Fatalf("expected cancelled mapping, got status=%s error=%+v", result.Status, result.Error)
	}
}

func TestRuntimeResourcePolicyRegistrationConsistency(t *testing.T) {
	method := host_api.MethodRuntimeResourcePolicy
	perm := host_api.RoutePermissionForMethod(method)
	if perm == nil || len(perm) != 1 || perm[0].Name != "runtime.health.read" || perm[0].Resource != "runtime" {
		t.Fatalf("inconsistent permission mapping: %+v", perm)
	}
	policy := host_api.RouteScopeForMethod(method)
	if !policy.Namespaced {
		t.Error("expected namespaced scope policy")
	}
	if !host_api.IsDataRouteMethod(method) {
		t.Error("expected data route classification")
	}
	if got := host_api.RouteSideEffectForMethod(method); got != host_api.SideEffectReadOnly {
		t.Errorf("expected canonical read_only side effect, got %s", got)
	}

	registered := make(map[string]bool, len(host_api.AllRegisteredMethods()))
	for _, name := range host_api.AllRegisteredMethods() {
		registered[name] = true
	}
	if !registered[string(method)] {
		t.Errorf("method %s missing from AllRegisteredMethods", method)
	}
	for _, name := range host_api.AllRegisteredMethods() {
		if host_api.RoutePermissionForMethod(host_api.Method(name)) == nil {
			t.Fatalf("registered method %s has no permission mapping", name)
		}
	}

	matrixFound := false
	for _, entry := range host_api.CapabilityMatrix {
		if entry.Route == string(method) {
			matrixFound = true
			if entry.Resolution != host_api.ResolutionNewMinimal {
				t.Errorf("unexpected resolution for %s: %s", method, entry.Resolution)
			}
			continue
		}
		if entry.Route == "(composed)" {
			continue
		}
		for _, token := range strings.Split(entry.Route, "/") {
			if !strings.HasPrefix(token, "host.runtime.") || registered[token] {
				continue
			}
			t.Errorf("runtime capability matrix route token %q is not in AllRegisteredMethods", token)
		}
	}
	if !matrixFound {
		t.Errorf("method %s missing from CapabilityMatrix", method)
	}
}
