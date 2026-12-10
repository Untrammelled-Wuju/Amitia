package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/gamehost/resource"
	"github.com/u-ai/backend/internal/gamehost/rpc"
)

func TestGameHostResourcePolicyHostAPIExposedByProductionContainer(t *testing.T) {
	root := t.TempDir()
	container, err := kernel.NewContainerBuilder().
		WithDBPath(filepath.Join(root, "kernel.db")).
		WithExtensionRoot(filepath.Join(root, "extensions")).
		Build(t.Context())
	if err != nil {
		t.Fatalf("build kernel container: %v", err)
	}
	t.Cleanup(func() { _ = container.Close() })

	if container.GameHost == nil || container.GameHost.ResourceViewer == nil {
		t.Fatal("expected local profile to compose GameHost with ResourceViewer")
	}

	ctx := t.Context()
	route, ok := container.HostAPIGateway.QueryCapability(ctx, host_api.MethodRuntimeResourcePolicy)
	if !ok {
		t.Fatal("host.runtime.resource_policy not registered on production gateway")
	}
	if route.Version != 1 {
		t.Errorf("expected route version 1, got %d", route.Version)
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
	for _, method := range container.HostAPIGateway.ListMethods(ctx) {
		if method == host_api.MethodRuntimeResourcePolicy {
			found = true
		}
	}
	if !found {
		t.Error("expected host.runtime.resource_policy in gateway ListMethods")
	}
	if _, err := container.GameHost.HostHandlerRegistry.Resolve(rpc.Method(host_api.MethodRuntimeResourcePolicy)); err != nil {
		t.Fatalf("host.runtime.resource_policy RPC handler not registered: %v", err)
	}

	result, err := route.Handler(ctx, host_api.CallRequest{
		CallID: "call-resource-policy-production",
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{
			InstanceID:  "rt-policy-production",
			ExtensionID: "com.example/policy-prod",
			ModuleID:    "main",
			Generation:  1,
		},
		Method:  host_api.MethodRuntimeResourcePolicy,
		Version: 1,
		Input:   json.RawMessage(`{"serviceId":"svc-policy-production"}`),
	})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if result.Status != host_api.StatusSuccess {
		t.Fatalf("expected success, got %s: %+v", result.Status, result.Error)
	}
	var view resource.ResourcePolicyView
	if err := json.Unmarshal(result.Output, &view); err != nil {
		t.Fatalf("decode ResourcePolicyView: %v", err)
	}
	if view.RuntimeID != "rt-policy-production" || view.ServiceID != "svc-policy-production" {
		t.Fatalf("unexpected identity echo: %+v", view)
	}
	if len(view.Limits) != 9 {
		t.Fatalf("expected 9 limit dimensions, got %d", len(view.Limits))
	}
	if view.GeneratedAt <= 0 {
		t.Errorf("expected non-zero GeneratedAt from production viewer, got %d", view.GeneratedAt)
	}

	missing, err := route.Handler(ctx, host_api.CallRequest{
		RuntimeIdentity: runtime_supervisor.RuntimeIdentity{InstanceID: "rt-policy-production"},
		Input:           json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("missing-serviceId handler returned error: %v", err)
	}
	if missing.Status != host_api.StatusFailed || missing.Error == nil || missing.Error.Code != host_api.ErrorCodeInputInvalid {
		t.Fatalf("expected input_invalid for missing serviceId, got status=%s error=%+v", missing.Status, missing.Error)
	}
}
