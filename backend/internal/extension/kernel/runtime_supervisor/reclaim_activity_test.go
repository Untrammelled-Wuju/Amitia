package runtime_supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func r08SupervisorWithRuntime(t *testing.T) (*DefaultSupervisor, *FakeRuntime) {
	t.Helper()
	supervisor := NewDefaultSupervisor()
	runtimeImpl := NewFakeRuntime()
	if err := supervisor.RegisterFactory(NewFakeFactory(domain.RuntimeTypeBuiltin, runtimeImpl)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	return supervisor, runtimeImpl
}

func TestR08ReclaimIdleUsesLastActivity(t *testing.T) {
	ctx := context.Background()
	supervisor, runtimeImpl := r08SupervisorWithRuntime(t)
	instance := hostReconcile(t, supervisor, "def-reclaim-activity", domain.RuntimeTypeBuiltin)
	if result := supervisor.Invoke(ctx, InvocationRequest{
		InstanceID:   instance.InstanceID,
		InvocationID: "inv-activity",
		Operation:    "echo",
		Input:        []byte("x"),
	}); result.Error != nil {
		t.Fatalf("invoke: %v", result.Error)
	}
	if stopped := supervisor.ReclaimIdleInstances(ctx, time.Now(), time.Hour); len(stopped) != 0 {
		t.Fatalf("recently active instance reclaimed: %v", stopped)
	}
	if runtimeImpl.StopCount() != 0 {
		t.Fatalf("stops=%d want 0", runtimeImpl.StopCount())
	}
	time.Sleep(5 * time.Millisecond)
	stopped := supervisor.ReclaimIdleInstances(ctx, time.Now(), time.Millisecond)
	if len(stopped) != 1 || stopped[0] != instance.InstanceID {
		t.Fatalf("idle instance not reclaimed: %v", stopped)
	}
	hostLog(t, "reclaim idle uses_last_activity=true stops=1")
}

func TestR08ReclaimIdleSkipsInFlightExternalCall(t *testing.T) {
	ctx := context.Background()
	supervisor, runtimeImpl := r08SupervisorWithRuntime(t)
	instance := hostReconcile(t, supervisor, "def-reclaim-busy", domain.RuntimeTypeBuiltin)
	release, ok := supervisor.TrackExternalCall(ctx, string(instance.Identity.ExtensionID), string(instance.Identity.ModuleID))
	if !ok {
		t.Fatal("external call was not tracked")
	}
	if stopped := supervisor.ReclaimIdleInstances(ctx, time.Now(), time.Nanosecond); len(stopped) != 0 {
		t.Fatalf("in-flight instance reclaimed: %v", stopped)
	}
	release()
	time.Sleep(5 * time.Millisecond)
	stopped := supervisor.ReclaimIdleInstances(ctx, time.Now(), time.Millisecond)
	if len(stopped) != 1 || stopped[0] != instance.InstanceID {
		t.Fatalf("idle instance after release not reclaimed: %v", stopped)
	}
	if runtimeImpl.StopCount() != 1 {
		t.Fatalf("stops=%d want 1", runtimeImpl.StopCount())
	}
	hostLog(t, "reclaim skips_active_calls=true released_reclaimed=1")
}

func TestR08StatsSeparatesDefinitionsInstancesAndReady(t *testing.T) {
	ctx := context.Background()
	supervisor, _ := r08SupervisorWithRuntime(t)
	definitions := []string{"def-stats-1", "def-stats-2", "def-stats-3"}
	for _, definition := range definitions {
		hostReconcile(t, supervisor, definition, domain.RuntimeTypeBuiltin)
	}
	stats := supervisor.Stats()
	if stats.Definitions != 3 || stats.Instances != 3 || stats.Ready != 3 || stats.Registered != 3 {
		t.Fatalf("stats=%+v", stats)
	}
	if err := supervisor.Stop(ctx, mustInstanceID(t, supervisor, "def-stats-1"), StopReasonDrain); err != nil {
		t.Fatalf("stop: %v", err)
	}
	stats = supervisor.Stats()
	if stats.Definitions != 3 || stats.Instances != 2 || stats.Ready != 2 || stats.Registered != 3 {
		t.Fatalf("stats=%+v", stats)
	}
	hostLog(t, "stats definitions=3 alive=2 ready=2 registered=3")
}

func mustInstanceID(t *testing.T, supervisor *DefaultSupervisor, definition string) string {
	t.Helper()
	snapshot := supervisor.Snapshot(context.Background(), DefinitionID(definition))
	if len(snapshot.Instances) == 0 {
		t.Fatalf("no instances for %s", definition)
	}
	return snapshot.Instances[0].InstanceID
}
