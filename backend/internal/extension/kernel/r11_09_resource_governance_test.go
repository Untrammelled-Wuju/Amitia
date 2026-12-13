package kernel

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

func TestR1109HostLimitsComeFromSupervisorMetering(t *testing.T) {
	ctx := context.Background()
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	if err := supervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeBuiltin, runtime_supervisor.NewFakeRuntime())); err != nil {
		t.Fatal(err)
	}
	spec := runtime_supervisor.InstanceSpec{
		DefinitionID: "def-r1109",
		ExtensionID:  "com.example/r1109",
		ModuleID:     "main",
		RuntimeType:  domain.RuntimeTypeBuiltin,
		Generation:   1,
		Strategy:     runtime_supervisor.StrategySingletonPerModule,
		Limits: runtime_supervisor.ResourceLimits{
			MaxMemoryBytes:     128 << 20,
			MaxCPUPercent:      25,
			MaxConcurrentCalls: 3,
			MaxQueueDepth:      8,
		},
	}
	result := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: "def-r1109",
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         spec,
	})
	if result.Error != nil || result.Actual != runtime_supervisor.ActualReady {
		t.Fatalf("reconcile=%+v", result)
	}
	snapshots := supervisor.SnapshotByExtension(ctx, "com.example/r1109", "")
	if len(snapshots) != 1 {
		t.Fatalf("snapshots=%d want 1", len(snapshots))
	}
	if snapshots[0].ActiveCalls != 0 {
		t.Fatalf("idle active calls=%d want 0", snapshots[0].ActiveCalls)
	}
	adapter := hostLimitsFromSupervisor{supervisor: supervisor}
	limits, ok := adapter.HostLimitsFor(ctx, "com.example/r1109", "")
	if !ok {
		t.Fatal("host limits not resolved from supervisor metering")
	}
	if limits.MaxMemoryBytes != spec.Limits.MaxMemoryBytes || limits.MaxCPUPercent != spec.Limits.MaxCPUPercent {
		t.Fatalf("host limits=%+v want memory=%d cpu=%v", limits, spec.Limits.MaxMemoryBytes, spec.Limits.MaxCPUPercent)
	}
	if _, ok := adapter.HostLimitsFor(ctx, "missing.extension", ""); ok {
		t.Fatal("unknown extension must not resolve host limits")
	}
}
