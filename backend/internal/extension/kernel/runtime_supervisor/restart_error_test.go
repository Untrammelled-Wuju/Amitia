package runtime_supervisor

import (
	"context"
	"errors"
	"testing"
)

type failingCrashObserver struct{ err error }

func (o failingCrashObserver) RuntimeCrashed(_ context.Context, _, _ string, _ int64, _ string) error {
	return o.err
}

func TestRestartInstancePropagatesStopAndObserverErrors(t *testing.T) {
	ctx := context.Background()
	supervisor := NewDefaultSupervisor()
	stopSentinel := errors.New("stop crash sentinel")
	obsSentinel := errors.New("observer crash sentinel")
	supervisor.SetCrashObserver(failingCrashObserver{err: obsSentinel})

	rt := NewFakeRuntime()
	if err := supervisor.RegisterFactory(NewFakeFactory("javascript", rt)); err != nil {
		t.Fatalf("register factory: %v", err)
	}
	spec := InstanceSpec{
		DefinitionID: "def-restart-err",
		ExtensionID:  "com.example/restart-err",
		ModuleID:     "main",
		RuntimeType:  "javascript",
		Generation:   1,
		Strategy:     StrategySingletonPerModule,
		MaxRestarts:  3,
	}
	started := supervisor.Reconcile(ctx, ReconcileRequest{
		DefinitionID: spec.DefinitionID,
		Desired:      DesiredRunning,
		Spec:         spec,
	})
	if started.Error != nil {
		t.Fatalf("initial start failed: %v", started.Error)
	}

	rt.SetStopErr(stopSentinel)
	rt.SetStartErr(errors.New("start failed sentinel"))
	restarted := supervisor.restartInstance(ctx, started.InstanceID, ReconcileRequest{
		DefinitionID: spec.DefinitionID,
		Desired:      DesiredRunning,
		Spec:         spec,
	})
	if !errors.Is(restarted.Error, stopSentinel) {
		t.Fatalf("expected stop error preserved in restart result, got %v", restarted.Error)
	}
	if !errors.Is(restarted.Error, obsSentinel) {
		t.Fatalf("expected observer error preserved in restart result, got %v", restarted.Error)
	}
}
