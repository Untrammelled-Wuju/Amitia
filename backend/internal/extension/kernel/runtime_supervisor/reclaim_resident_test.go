package runtime_supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func residentReclaimSpec(extensionID, definition string) InstanceSpec {
	return InstanceSpec{
		DefinitionID: DefinitionID(definition),
		ExtensionID:  domain.ExtensionID(extensionID),
		ModuleID:     "main",
		RuntimeType:  domain.RuntimeTypeBuiltin,
		Generation:   1,
		Strategy:     StrategySingletonPerModule,
		Limits: ResourceLimits{
			MaxMemoryBytes:     64 * 1024 * 1024,
			MaxConcurrentCalls: 2,
			MaxQueueDepth:      8,
		},
		MaxRestarts:   3,
		RestartWindow: 0,
	}
}

func residentReclaimInstance(t *testing.T, supervisor *DefaultSupervisor, extensionID, definition string) InstanceSnapshot {
	t.Helper()
	result := supervisor.Reconcile(context.Background(), ReconcileRequest{
		DefinitionID: DefinitionID(definition),
		Desired:      DesiredRunning,
		Spec:         residentReclaimSpec(extensionID, definition),
	})
	if result.Error != nil {
		t.Fatalf("Reconcile %s: %v", definition, result.Error)
	}
	snapshot, err := supervisor.GetInstance(context.Background(), result.InstanceID)
	if err != nil {
		t.Fatalf("GetInstance %s: %v", definition, err)
	}
	return snapshot
}

// 常驻扩展即使空闲超时也不得被 supervisor 级回收；同池非驻留空闲必须被回收。
func TestR08ReclaimIdleExcludesResidentExtension(t *testing.T) {
	ctx := context.Background()
	supervisor, runtimeImpl := r08SupervisorWithRuntime(t)
	resident := residentReclaimInstance(t, supervisor, "com.example/resident", "def-resident")
	idle := residentReclaimInstance(t, supervisor, "com.example/idle", "def-idle")

	supervisor.SetResidentGuard(func(extensionID domain.ExtensionID) bool {
		return extensionID == "com.example/resident"
	})

	time.Sleep(5 * time.Millisecond)
	stopped := supervisor.ReclaimIdleInstances(ctx, time.Now(), time.Millisecond)
	for _, instanceID := range stopped {
		if instanceID == resident.InstanceID {
			t.Fatalf("resident instance reclaimed: %v", stopped)
		}
	}
	foundIdle := false
	for _, instanceID := range stopped {
		if instanceID == idle.InstanceID {
			foundIdle = true
		}
	}
	if !foundIdle {
		t.Fatalf("non-resident idle instance not reclaimed: %v", stopped)
	}
	if runtimeImpl.StopCount() != 1 {
		t.Fatalf("stop count=%d want 1", runtimeImpl.StopCount())
	}
	hostLog(t, "resident_kept=true idle_reclaimed=1 stops=1")
}

// 常驻排除与在途调用跳过同时生效：常驻实例不回收，非驻留但在途的实例也不回收。
func TestR08ReclaimIdleGuardAndInFlightCombined(t *testing.T) {
	ctx := context.Background()
	supervisor, runtimeImpl := r08SupervisorWithRuntime(t)
	resident := residentReclaimInstance(t, supervisor, "com.example/resident", "def-resident-busy")
	busy := residentReclaimInstance(t, supervisor, "com.example/busy", "def-busy")

	supervisor.SetResidentGuard(func(extensionID domain.ExtensionID) bool {
		return extensionID == "com.example/resident"
	})
	release, ok := supervisor.TrackExternalCall(ctx, string(busy.Identity.ExtensionID), string(busy.Identity.ModuleID))
	if !ok {
		t.Fatal("external call was not tracked")
	}

	time.Sleep(5 * time.Millisecond)
	stopped := supervisor.ReclaimIdleInstances(ctx, time.Now(), time.Nanosecond)
	if len(stopped) != 0 {
		t.Fatalf("guard or in-flight skip failed, reclaimed: %v", stopped)
	}
	release()

	time.Sleep(5 * time.Millisecond)
	stopped = supervisor.ReclaimIdleInstances(ctx, time.Now(), time.Millisecond)
	if len(stopped) != 1 || stopped[0] != busy.InstanceID {
		t.Fatalf("after release stopped=%v want only busy instance", stopped)
	}
	stillResident, err := supervisor.GetInstance(ctx, resident.InstanceID)
	if err != nil {
		t.Fatalf("resident instance vanished: %v", err)
	}
	if stillResident.Actual != ActualReady {
		t.Fatalf("resident actual=%s want ready", stillResident.Actual)
	}
	if runtimeImpl.StopCount() != 1 {
		t.Fatalf("stop count=%d want 1", runtimeImpl.StopCount())
	}
	hostLog(t, "guard_and_inflight_kept=2 after_release_reclaimed=1")
}
