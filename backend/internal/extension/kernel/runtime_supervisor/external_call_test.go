package runtime_supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func newTrackedSupervisor(t *testing.T) (*DefaultSupervisor, string) {
	t.Helper()
	s := NewDefaultSupervisor()
	if err := s.RegisterFactory(NewFakeFactory(domain.RuntimeTypeBuiltin, NewFakeRuntime())); err != nil {
		t.Fatal(err)
	}
	result := s.Reconcile(context.Background(), ReconcileRequest{
		DefinitionID: "rt-def-1",
		Desired:      DesiredRunning,
		Spec:         makeSpec(domain.RuntimeTypeBuiltin, 1),
	})
	if result.Error != nil || result.Actual != ActualReady {
		t.Fatalf("reconcile=%+v", result)
	}
	return s, result.InstanceID
}

func TestDrainWaitsForTrackedExternalCalls(t *testing.T) {
	s, instanceID := newTrackedSupervisor(t)
	release, ok := s.TrackExternalCall(context.Background(), "com.example/test", "")
	if !ok {
		t.Fatal("running instance must be trackable")
	}
	started := time.Now()
	_ = s.Drain(context.Background(), instanceID, 120*time.Millisecond)
	if elapsed := time.Since(started); elapsed < 100*time.Millisecond {
		t.Fatalf("drain returned after %s without waiting for the in-flight call", elapsed)
	}
	release()
}

func TestDrainSucceedsAfterExternalCallRelease(t *testing.T) {
	s, instanceID := newTrackedSupervisor(t)
	release, ok := s.TrackExternalCall(context.Background(), "com.example/test", "")
	if !ok {
		t.Fatal("running instance must be trackable")
	}
	release()
	if err := s.Drain(context.Background(), instanceID, time.Second); err != nil {
		t.Fatalf("drain after release: %v", err)
	}
}

func TestTrackExternalCallIgnoresUnknownExtension(t *testing.T) {
	s := NewDefaultSupervisor()
	if _, ok := s.TrackExternalCall(context.Background(), "missing/ext", ""); ok {
		t.Fatal("unknown extension must not be trackable")
	}
}

func TestTrackExternalCallIgnoresStoppedInstance(t *testing.T) {
	s, instanceID := newTrackedSupervisor(t)
	if err := s.Stop(context.Background(), instanceID, StopReasonManual); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if _, ok := s.TrackExternalCall(context.Background(), "com.example/test", ""); ok {
		t.Fatal("stopped instance must not accept external call tracking")
	}
}
