package enablement

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

func r08Log(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("r08-03 "+format, args...)
}

// supervisorSpawner 把 enablement 的激活动作接到真实 runtime_supervisor，用于验证
// 「安装/启用只留元数据、按需触发才产生宿主实例」。
type supervisorSpawner struct {
	supervisor *runtime_supervisor.DefaultSupervisor
	started    int
	stopped    int
}

type supervisorHandle struct {
	sup        *runtime_supervisor.DefaultSupervisor
	instanceID string
	once       sync.Once
}

func (h *supervisorHandle) ID() string {
	return h.instanceID
}

func (h *supervisorHandle) Workers() int {
	return 1
}

func (h *supervisorHandle) Close() error {
	h.once.Do(func() {
		snap, err := h.sup.GetInstance(context.Background(), h.instanceID)
		if err == nil && snap.Actual == runtime_supervisor.ActualStopped {
			return
		}
		_ = h.sup.Stop(context.Background(), h.instanceID, runtime_supervisor.StopReasonUninstall)
	})
	return nil
}

func (s *supervisorSpawner) Spawn(ctx context.Context, metadata Metadata) (RuntimeHandle, error) {
	spec := runtime_supervisor.InstanceSpec{
		DefinitionID: runtime_supervisor.DefinitionID(metadata.ID),
		ExtensionID:  domain.ExtensionID(metadata.ID),
		ModuleID:     "main",
		RuntimeType:  domain.RuntimeTypeBuiltin,
		Generation:   1,
		Strategy:     runtime_supervisor.StrategySingletonPerModule,
		Limits: runtime_supervisor.ResourceLimits{
			MaxMemoryBytes:     64 * 1024 * 1024,
			MaxConcurrentCalls: 2,
			MaxQueueDepth:      8,
		},
		MaxRestarts: 3,
	}
	result := s.supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: spec.DefinitionID,
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         spec,
	})
	if result.Error != nil {
		return nil, result.Error
	}
	s.started++
	return &supervisorHandle{sup: s.supervisor, instanceID: result.InstanceID}, nil
}

func newSupervisorBackedInstaller(t *testing.T) (*Installer, *runtime_supervisor.DefaultSupervisor, *runtime_supervisor.FakeRuntime, *supervisorSpawner) {
	t.Helper()
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	runtimeImpl := runtime_supervisor.NewFakeRuntime()
	if err := supervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeBuiltin, runtimeImpl)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	backend := &supervisorSpawner{supervisor: supervisor}
	installer := NewInstaller(backend)
	return installer, supervisor, runtimeImpl, backend
}

// r08ResolveInstance 从监督器公开快照中解析插件对应的存活实例，供 IdleReaper 排水。
func r08ResolveInstance(supervisor *runtime_supervisor.DefaultSupervisor) InstanceResolver {
	return func(pluginID string) (string, bool) {
		for _, snapshot := range supervisor.SnapshotByExtension(context.Background(), pluginID, "") {
			if snapshot.Actual != runtime_supervisor.ActualStopped && snapshot.InstanceID != "" {
				return snapshot.InstanceID, true
			}
		}
		return "", false
	}
}

func TestR08InstalledAndEnabledStayColdAtScale(t *testing.T) {
	const total = 1000
	spawner := &executeSpawner{}
	installer := NewInstaller(spawner)
	if _, err := installer.InstallBatch(context.Background(), baselineManifests(total, "cold")); err != nil {
		t.Fatalf("install: %v", err)
	}
	for index := 0; index < total; index++ {
		if err := installer.Enable(context.Background(), fmt.Sprintf("cold-%04d", index), 1); err != nil {
			t.Fatalf("enable %d: %v", index, err)
		}
	}
	snapshot := installer.Snapshot()
	if snapshot.Plugins != total || snapshot.Processes != 0 || snapshot.Workers != 0 || spawner.Calls() != 0 {
		t.Fatalf("enabled set spawned runtimes: %+v spawns=%d", snapshot, spawner.Calls())
	}
	for index := 0; index < 3; index++ {
		if _, err := installer.EnsureActivated(context.Background(), fmt.Sprintf("cold-%04d", index), TriggerEvent); err != nil {
			t.Fatalf("ensure %d: %v", index, err)
		}
	}
	snapshot = installer.Snapshot()
	if snapshot.Processes != 3 || spawner.Calls() != 3 {
		t.Fatalf("on-demand activation count wrong: %+v spawns=%d", snapshot, spawner.Calls())
	}
	r08Log(t, "scale enabled=%d processes_after_enable=0 triggered=3 processes=3", total)
}

func TestR08EnsureActivatedReusesHandleAndRecordsTrigger(t *testing.T) {
	spawner := &executeSpawner{}
	installer := executeInstaller(t, spawner, true)
	first, err := installer.EnsureActivated(context.Background(), "plugin-0000", TriggerEvent)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := installer.EnsureActivated(context.Background(), "plugin-0000", TriggerPage)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.ID() != second.ID() {
		t.Fatalf("handle changed across triggers: %s -> %s", first.ID(), second.ID())
	}
	if spawner.Calls() != 1 {
		t.Fatalf("spawns=%d want 1", spawner.Calls())
	}
	if got := installer.TriggerOf("plugin-0000"); got != TriggerEvent {
		t.Fatalf("trigger=%q want %q", got, TriggerEvent)
	}
	if state, _ := installer.State("plugin-0000"); state != LifecycleActivated {
		t.Fatalf("state=%s", state)
	}
	r08Log(t, "reuse=true spawns=1 trigger=event")
}

func TestR08EnsureActivatedRejectsInstalledOnly(t *testing.T) {
	spawner := &executeSpawner{}
	installer := executeInstaller(t, spawner, false)
	if _, err := installer.EnsureActivated(context.Background(), "plugin-0000", TriggerEvent); !errors.Is(err, ErrExecuteDenied) {
		t.Fatalf("err=%v want ErrExecuteDenied", err)
	}
	if _, err := installer.EnsureActivated(context.Background(), "plugin-0000", TriggerKind("bogus")); !errors.Is(err, ErrExecuteInvalid) {
		t.Fatalf("invalid trigger err=%v want ErrExecuteInvalid", err)
	}
	if spawner.Calls() != 0 || installer.Snapshot().Processes != 0 {
		t.Fatalf("denied trigger spawned a runtime: calls=%d snapshot=%+v", spawner.Calls(), installer.Snapshot())
	}
	r08Log(t, "installed_only denied=ErrExecuteDenied invalid_trigger=ErrExecuteInvalid spawns=0")
}

func TestR08SweeperReclaimsIdleAndKeepsExplicitResident(t *testing.T) {
	ctx := context.Background()
	installer, supervisor, fakeRuntime, _ := newSupervisorBackedInstaller(t)
	clock := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	reaper, err := NewIdleReaperWithClock(installer, IdlePolicy{TTL: time.Minute, DrainTimeout: time.Second}, supervisor, r08ResolveInstance(supervisor), func() time.Time { return clock })
	if err != nil {
		t.Fatalf("reaper: %v", err)
	}
	installer.WithActivity(reaper.Observe)
	reaper.WithResidentCheck(installer.Resident)

	if _, err := installer.InstallBatch(ctx, metadataManifests(2)); err != nil {
		t.Fatalf("install: %v", err)
	}
	for _, id := range []string{"plugin-0000", "plugin-0001"} {
		if err := installer.Enable(ctx, id, 1); err != nil {
			t.Fatalf("enable %s: %v", id, err)
		}
	}
	installer.SetResident("plugin-0001", true)
	if _, err := installer.EnsureActivated(ctx, "plugin-0000", TriggerEvent); err != nil {
		t.Fatalf("ensure idle candidate: %v", err)
	}
	if _, err := installer.EnsureActivated(ctx, "plugin-0001", TriggerTask); err != nil {
		t.Fatalf("ensure resident candidate: %v", err)
	}
	stats := supervisor.Stats()
	if stats.Instances != 2 {
		t.Fatalf("stats=%+v want 2 instances", stats)
	}

	clock = clock.Add(time.Minute + time.Second)
	report, err := reaper.Sweep(ctx)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(report.Released) != 1 || report.Released[0] != "plugin-0000" {
		t.Fatalf("released=%v want [plugin-0000]", report.Released)
	}
	residents := installer.ResidentIDs()
	if !installer.Resident("plugin-0001") || len(residents) != 1 || residents[0] != "plugin-0001" {
		t.Fatalf("resident config lost: %v", residents)
	}
	stats = supervisor.Stats()
	if stats.Instances != 1 || stats.Ready != 1 || fakeRuntime.StopCount() != 1 {
		t.Fatalf("stats=%+v stops=%d", stats, fakeRuntime.StopCount())
	}

	installer.SetResident("plugin-0001", false)
	clock = clock.Add(time.Minute + time.Second)
	if _, err := reaper.Sweep(ctx); err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if stats := supervisor.Stats(); stats.Instances != 0 || stats.Ready != 0 {
		t.Fatalf("after resident release stats=%+v", stats)
	}
	r08Log(t, "idle_reclaimed=1 resident_kept=1 resident_release_reclaimed=1")
}

func TestR08StartSweeperDrivesReclaim(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	installer, supervisor, _, _ := newSupervisorBackedInstaller(t)
	reaper, err := NewIdleReaper(installer, IdlePolicy{TTL: 20 * time.Millisecond, DrainTimeout: time.Second}, supervisor, r08ResolveInstance(supervisor))
	if err != nil {
		t.Fatalf("reaper: %v", err)
	}
	installer.WithActivity(reaper.Observe)
	if _, err := installer.InstallBatch(ctx, metadataManifests(1)); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := installer.Enable(ctx, "plugin-0000", 1); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := installer.EnsureActivated(ctx, "plugin-0000", TriggerPage); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	stop := reaper.StartSweeper(ctx, 5*time.Millisecond)
	defer stop()
	deadline := time.Now().Add(2 * time.Second)
	for supervisor.Stats().Ready != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("sweeper did not reclaim: %+v", supervisor.Stats())
		}
		time.Sleep(5 * time.Millisecond)
	}
	r08Log(t, "sweeper interval=5ms reclaimed_instances=1")
}

func TestR08UninstallAfterTriggeredReleaseRecycles(t *testing.T) {
	ctx := context.Background()
	installer, supervisor, fakeRuntime, _ := newSupervisorBackedInstaller(t)
	if _, err := installer.InstallBatch(ctx, metadataManifests(2)); err != nil {
		t.Fatalf("install: %v", err)
	}
	for _, id := range []string{"plugin-0000", "plugin-0001"} {
		if err := installer.Enable(ctx, id, 1); err != nil {
			t.Fatalf("enable %s: %v", id, err)
		}
	}
	if _, err := installer.EnsureActivated(ctx, "plugin-0000", TriggerEvent); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := installer.Uninstall(ctx, "plugin-0000", 100); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	stats := supervisor.Stats()
	if stats.Instances != 0 || fakeRuntime.StopCount() != 1 {
		t.Fatalf("stats=%+v stops=%d", stats, fakeRuntime.StopCount())
	}
	if installer.TriggerOf("plugin-0000") != "" || installer.Resident("plugin-0000") {
		t.Fatalf("uninstall left activation bookkeeping")
	}
	if snapshot := installer.Snapshot(); snapshot.Plugins != 1 {
		t.Fatalf("plugins=%d want 1", snapshot.Plugins)
	}
	r08Log(t, "uninstall_after_trigger entries=1 instances=0 stops=1")
}

func TestR08SupervisorStatsTrackEnabledMetadataSeparately(t *testing.T) {
	installer, supervisor, _, _ := newSupervisorBackedInstaller(t)
	const total = 200
	manifests := make([]Manifest, 0, total)
	for index := 0; index < total; index++ {
		manifests = append(manifests, Manifest{ID: fmt.Sprintf("meta-%04d", index), Version: "1.0.0"})
	}
	if _, err := installer.InstallBatch(context.Background(), manifests); err != nil {
		t.Fatalf("install: %v", err)
	}
	for index := 0; index < total; index++ {
		if err := installer.Enable(context.Background(), fmt.Sprintf("meta-%04d", index), 1); err != nil {
			t.Fatalf("enable: %v", err)
		}
	}
	before := supervisor.Stats()
	if before.Definitions != 0 || before.Instances != 0 || before.Ready != 0 {
		t.Fatalf("metadata-only state created host instances: %+v", before)
	}
	if installer.Snapshot().Plugins != total {
		t.Fatalf("plugins=%d want %d", installer.Snapshot().Plugins, total)
	}
	for index := 0; index < 5; index++ {
		if _, err := installer.EnsureActivated(context.Background(), fmt.Sprintf("meta-%04d", index), TriggerEvent); err != nil {
			t.Fatalf("ensure: %v", err)
		}
	}
	after := supervisor.Stats()
	if after.Definitions != 5 || after.Instances != 5 || after.Ready != 5 {
		t.Fatalf("stats=%+v want definitions=5 instances=5 ready=5", after)
	}
	r08Log(t, "metadata plugins=%d before=%+v after=%+v", total, before, after)
}
