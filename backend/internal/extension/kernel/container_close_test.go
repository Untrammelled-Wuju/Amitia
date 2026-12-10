package kernel

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

func TestContainerCloseStopsSupervisorRuntimes(t *testing.T) {
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	rt := runtime_supervisor.NewFakeRuntime()
	if err := supervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeJavaScript, rt)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}

	ctx := context.Background()
	result := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: "close-def",
		Desired:      runtime_supervisor.DesiredRunning,
		Spec: runtime_supervisor.InstanceSpec{
			DefinitionID: "close-def",
			ExtensionID:  "ext-close",
			ModuleID:     "mod-close",
			RuntimeType:  domain.RuntimeTypeJavaScript,
		},
	})
	if result.Actual != runtime_supervisor.ActualReady {
		t.Fatalf("activate: %+v", result)
	}

	container := &Container{
		RuntimeSupervisor: supervisor,
		JSRuntimeFactory:  javascript_main.NewRuntimeFactory(),
	}
	if err := container.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := rt.StopCount(); got != 1 {
		t.Fatalf("fake runtime stop count = %d want 1", got)
	}
	if got := supervisor.Stats().Instances; got != 0 {
		t.Fatalf("active instances after Close = %d want 0", got)
	}
	if errs := container.JSRuntimeFactory.StopAll(ctx, "verify"); len(errs) != 0 {
		t.Fatalf("JS factory residual stop errors: %v", errs)
	}
}

func TestContainerCloseWithoutSupervisorIsSafe(t *testing.T) {
	container := &Container{}
	if err := container.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
