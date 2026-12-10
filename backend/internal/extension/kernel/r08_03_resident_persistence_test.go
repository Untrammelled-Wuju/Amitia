package kernel

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

// 常驻白名单必须落盘并在新容器恢复后继续生效（重启默认全冷的残余收口）。
func TestR08ResidentWhitelistPersistsAcrossRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "kernel.db")
	extRoot := filepath.Join(tempDir, "extensions")

	buildContainer := func(t *testing.T, fakeRT *runtime_supervisor.FakeRuntime) *Container {
		t.Helper()
		container, err := NewContainerBuilder().WithDBPath(dbPath).WithExtensionRoot(extRoot).Build(ctx)
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		defaultSupervisor, ok := container.RuntimeSupervisor.(*runtime_supervisor.DefaultSupervisor)
		if !ok {
			t.Fatalf("expected *DefaultSupervisor, got %T", container.RuntimeSupervisor)
		}
		if err := defaultSupervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeGo, fakeRT)); err != nil {
			t.Fatalf("RegisterFactory: %v", err)
		}
		return container
	}

	first := buildContainer(t, runtime_supervisor.NewFakeRuntime())
	extID := "com.amitia.test/resident-persist"
	setupR08WiringExtension(t, ctx, first, extID, domain.RuntimeTypeGo)
	if err := first.PluginActivation.SetResident(extID, true); err != nil {
		t.Fatalf("SetResident: %v", err)
	}
	if !first.PluginActivation.Resident(extID) {
		t.Fatal("resident config not recorded before restart")
	}

	raw, _, found, err := first.ExtensionStateStore.Get(ctx, residentWhitelistNamespace, "", residentWhitelistStorageKey)
	if err != nil {
		t.Fatalf("read whitelist: %v", err)
	}
	if !found {
		t.Fatal("resident whitelist was not persisted")
	}
	var payload residentWhitelistPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode whitelist: %v", err)
	}
	if len(payload.ExtensionIDs) != 1 || payload.ExtensionIDs[0] != extID {
		t.Fatalf("persisted whitelist=%+v want [%s]", payload.ExtensionIDs, extID)
	}
	r08WiringLog(t, "persisted_whitelist=%v schema=%d", payload.ExtensionIDs, payload.SchemaVersion)

	if err := first.Close(); err != nil {
		t.Fatalf("close first container: %v", err)
	}

	second := buildContainer(t, runtime_supervisor.NewFakeRuntime())
	defer second.Close()
	if !second.PluginActivation.Resident(extID) {
		t.Fatal("resident whitelist did not survive restart")
	}

	rt, err := NewRuntime(extRoot)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	rt.SetContainer(second)
	if err := rt.Enable(ctx, extID); err != nil {
		t.Fatalf("Enable after restart: %v", err)
	}
	if stats := r08SupervisorStats(second); stats.Instances != 1 || stats.Ready != 1 {
		t.Fatalf("restored resident did not start eagerly: %+v", stats)
	}
	r08WiringLog(t, "restart_resident_kept=true eager_instances=1")
}

// 现有 sweeper/tick 必须真实驱动 supervisor 级回收：未被 enablement 状态机跟踪的
// 宿主实例由同一 tick 的 supervisor 阶段回收，证明生产链已接线且只有一条 tick。
func TestR08SweeperTickDrivesSupervisorReclaim(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	_, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	reaper, err := newPluginActivationCoordinatorWithTTL(ctx, container.InstallationRepository, container.ModuleRepository, container.RuntimeSupervisor, 5*time.Millisecond, 20*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	defer reaper.Stop()

	started := container.RuntimeSupervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: "def-untracked-idle",
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         untrackedIdleSpec(),
	})
	if started.Actual != runtime_supervisor.ActualReady {
		t.Fatalf("untracked instance not ready: %+v", started)
	}

	deadline := time.Now().Add(3 * time.Second)
	for r08SupervisorStats(container).Ready != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("tick did not drive supervisor reclaim: %+v", r08SupervisorStats(container))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if fakeRT.StopCount() == 0 {
		t.Fatal("supervisor reclaim did not stop the runtime")
	}
	r08WiringLog(t, "tick_drives_supervisor_reclaim=true stops=%d", fakeRT.StopCount())
}

func untrackedIdleSpec() runtime_supervisor.InstanceSpec {
	return runtime_supervisor.InstanceSpec{
		DefinitionID: "def-untracked-idle",
		ExtensionID:  "com.amitia.test/untracked",
		ModuleID:     "main",
		RuntimeType:  domain.RuntimeTypeGo,
		Generation:   1,
		Strategy:     runtime_supervisor.StrategySingletonPerModule,
	}
}

// 生产唯一回收入口：常驻实例豁免，非驻留空闲实例被回收，且回收后常驻宿主仍在。
func TestR08CoordinatorReclaimExemptsResident(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	reaper, err := newPluginActivationCoordinatorWithTTL(ctx, container.InstallationRepository, container.ModuleRepository, container.RuntimeSupervisor, time.Hour, 20*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	defer reaper.Stop()

	residentID := "com.amitia.test/reclaim-resident"
	idleID := "com.amitia.test/reclaim-idle"
	setupR08WiringExtension(t, ctx, container, residentID, domain.RuntimeTypeGo)
	setupR08WiringExtension(t, ctx, container, idleID, domain.RuntimeTypeGo)
	if err := reaper.SetResident(residentID, true); err != nil {
		t.Fatalf("SetResident: %v", err)
	}
	for _, id := range []string{residentID, idleID} {
		if err := rt.Enable(ctx, id); err != nil {
			t.Fatalf("Enable %s: %v", id, err)
		}
		if _, err := reaper.EnsureActivated(ctx, id, enablement.TriggerEvent); err != nil {
			t.Fatalf("EnsureActivated %s: %v", id, err)
		}
	}
	if stats := r08SupervisorStats(container); stats.Ready != 2 {
		t.Fatalf("pre-reclaim stats=%+v want 2 ready", stats)
	}

	time.Sleep(40 * time.Millisecond)
	reclaimed := reaper.ReclaimIdleInstances(ctx, 20*time.Millisecond)
	foundIdle := false
	for _, id := range reclaimed {
		if id == idleID {
			foundIdle = true
		}
		if id == residentID {
			t.Fatalf("resident plugin reclaimed: %v", reclaimed)
		}
	}
	if !foundIdle {
		t.Fatalf("idle plugin not reclaimed: %v", reclaimed)
	}

	deadline := time.Now().Add(3 * time.Second)
	for r08SupervisorStats(container).Ready != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("resident host was reclaimed: %+v", r08SupervisorStats(container))
		}
		time.Sleep(5 * time.Millisecond)
	}
	handle, err := reaper.EnsureActivated(ctx, residentID, enablement.TriggerTask)
	if err != nil {
		t.Fatalf("resident activation after reclaim: %v", err)
	}
	if handle.ID() == "" {
		t.Fatal("resident handle lost after reclaim")
	}
	r08WiringLog(t, "reclaim idle_reclaimed=1 resident_kept=1 resident_handle_reused=true")
}
