package runtime_supervisor

import (
	"context"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func TestReconcileStartFailureStopsCreatedRuntime(t *testing.T) {
	s := NewDefaultSupervisor()
	rt := NewFakeRuntime()
	rt.SetStartErr(ErrFakeStart)
	if err := s.RegisterFactory(NewFakeFactory(domain.RuntimeTypeBuiltin, rt)); err != nil {
		t.Fatal(err)
	}
	result := s.Reconcile(context.Background(), ReconcileRequest{
		DefinitionID: "rt-def-1",
		Desired:      DesiredRunning,
		Spec:         makeSpec(domain.RuntimeTypeBuiltin, 1),
	})
	if result.Error == nil || !errors.Is(result.Error, ErrFakeStart) {
		t.Fatalf("error=%v want original start error preserved", result.Error)
	}
	if result.Actual != ActualFailed {
		t.Fatalf("actual=%s want failed", result.Actual)
	}
	if rt.StopCount() != 1 {
		t.Fatalf("cleanup stop count=%d want 1", rt.StopCount())
	}
}

func TestReconcileStartFailureSurfacesCleanupError(t *testing.T) {
	s := NewDefaultSupervisor()
	rt := NewFakeRuntime()
	rt.SetStartErr(ErrFakeStart)
	rt.SetStopErr(ErrFakeStop)
	if err := s.RegisterFactory(NewFakeFactory(domain.RuntimeTypeBuiltin, rt)); err != nil {
		t.Fatal(err)
	}
	result := s.Reconcile(context.Background(), ReconcileRequest{
		DefinitionID: "rt-def-1",
		Desired:      DesiredRunning,
		Spec:         makeSpec(domain.RuntimeTypeBuiltin, 1),
	})
	if result.Error == nil || !errors.Is(result.Error, ErrFakeStart) {
		t.Fatalf("original error must remain inspectable: %v", result.Error)
	}
	if !errors.Is(result.Error, ErrFakeStop) {
		t.Fatalf("cleanup error must be joined: %v", result.Error)
	}
}
