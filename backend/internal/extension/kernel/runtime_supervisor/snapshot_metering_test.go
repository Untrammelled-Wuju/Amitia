package runtime_supervisor

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func TestSnapshotByExtensionExposesMeteringAndLimits(t *testing.T) {
	s := NewDefaultSupervisor()
	if err := s.RegisterFactory(NewFakeFactory(domain.RuntimeTypeBuiltin, NewFakeRuntime())); err != nil {
		t.Fatal(err)
	}
	spec := makeSpec(domain.RuntimeTypeBuiltin, 1)
	result := s.Reconcile(context.Background(), ReconcileRequest{
		DefinitionID: "rt-def-1",
		Desired:      DesiredRunning,
		Spec:         spec,
	})
	if result.Error != nil || result.Actual != ActualReady {
		t.Fatalf("reconcile=%+v", result)
	}
	snapshots := s.SnapshotByExtension(context.Background(), "com.example/test", "")
	if len(snapshots) != 1 {
		t.Fatalf("snapshots=%d want 1", len(snapshots))
	}
	snap := snapshots[0]
	if snap.Limits.MaxMemoryBytes != spec.Limits.MaxMemoryBytes || snap.Limits.MaxConcurrentCalls != spec.Limits.MaxConcurrentCalls {
		t.Fatalf("limits not exposed: %+v", snap.Limits)
	}
	if snap.ActiveCalls != 0 {
		t.Fatalf("idle instance must report zero active calls: %d", snap.ActiveCalls)
	}
	if got := s.SnapshotByExtension(context.Background(), "missing.extension", ""); len(got) != 0 {
		t.Fatalf("unknown extension must return no instances: %d", len(got))
	}
}
