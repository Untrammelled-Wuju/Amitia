package hook

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

// SupervisorRuntimeBridge 生产必须注入实例解析器：宿主未运行时不就绪，
// 宿主激活后能解析到实例并就绪。
func TestSupervisorRuntimeBridgeResolvesActiveInstance(t *testing.T) {
	ctx := context.Background()
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	fakeRuntime := runtime_supervisor.NewFakeRuntime()
	if err := supervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeGo, fakeRuntime)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}

	contrib := HookContributionDefinition{ContributionID: "hook-1", ExtensionID: "com.amitia.test/bridge", ModuleID: "main"}
	bridge := NewSupervisorRuntimeBridge(supervisor)
	if bridge.InstanceResolver == nil {
		t.Fatal("production supervisor bridge must configure an instance resolver")
	}
	if bridge.IsReady(ctx, contrib) {
		t.Fatal("bridge reported ready without a running host")
	}

	spec := runtime_supervisor.InstanceSpec{
		DefinitionID: "def-hook-1",
		ExtensionID:  domain.ExtensionID(contrib.ExtensionID),
		ModuleID:     domain.ModuleID(contrib.ModuleID),
		RuntimeType:  domain.RuntimeTypeGo,
		Generation:   1,
		Strategy:     runtime_supervisor.StrategySingletonPerModule,
	}
	result := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: spec.DefinitionID,
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         spec,
	})
	if result.Error != nil || result.Actual != runtime_supervisor.ActualReady || result.InstanceID == "" {
		t.Fatalf("reconcile fake host: %+v", result)
	}
	if !bridge.IsReady(ctx, contrib) {
		t.Fatal("bridge did not resolve the active host instance")
	}
}
