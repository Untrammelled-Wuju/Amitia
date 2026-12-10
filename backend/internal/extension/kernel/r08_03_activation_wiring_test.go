package kernel

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

func r08WiringLog(t *testing.T, format string, args ...any) {
	t.Helper()
	t.Logf("r08-03 "+format, args...)
}

func setupR08WiringExtension(t *testing.T, ctx context.Context, container *Container, extID string, runtimeType domain.RuntimeType) {
	t.Helper()
	version := domain.SemanticVersion{Major: 1, Minor: 0, Patch: 0}
	now := time.Now().UTC()
	inst := domain.ExtensionInstallation{
		InstallationID:    "inst-" + extID,
		ExtensionID:       domain.ExtensionID(extID),
		InstalledVersion:  version,
		PackageID:         "pkg-" + extID,
		InstallationState: domain.InstallationStateInstalled,
		EnablementState:   domain.EnablementDisabled,
		InstalledAt:       now,
		UpdatedAt:         now,
		Generation:        0,
	}
	if err := container.InstallationRepository.PutInstallation(ctx, inst); err != nil {
		t.Fatalf("PutInstallation: %v", err)
	}
	mod := domain.ModuleDefinition{
		ID:          "main",
		ExtensionID: domain.ExtensionID(extID),
		Name:        domain.LocalizedText{Default: "main"},
		Type:        domain.ModuleTypeService,
		Runtime:     &domain.RuntimeDefinition{Type: runtimeType},
	}
	if err := container.ModuleRepository.PutModule(ctx, mod); err != nil {
		t.Fatalf("PutModule: %v", err)
	}
	def := domain.ExtensionDefinition{
		ID:              domain.ExtensionID(extID),
		Name:            domain.LocalizedText{Default: extID},
		Version:         version,
		ManifestVersion: 1,
		Domain:          domain.ExtensionDomainGeneral,
		Modules:         []domain.ModuleDefinition{mod},
	}
	if err := container.DefinitionRepository.PutExtension(ctx, def); err != nil {
		t.Fatalf("PutExtension: %v", err)
	}
	extSubject := enablement.StateSubject{Kind: enablement.SubjectExtension, ID: extID}
	if err := container.EnablementStore.SetEnablement(ctx, extSubject, enablement.EnablementDisabled); err != nil {
		t.Fatalf("SetEnablement ext: %v", err)
	}
	if err := container.EnablementStore.SetDesiredRuntime(ctx, extSubject, enablement.DesiredRuntimeStopped); err != nil {
		t.Fatalf("SetDesiredRuntime ext: %v", err)
	}
	modSubject := enablement.StateSubject{Kind: enablement.SubjectModule, ID: "main", ParentID: extID}
	if err := container.EnablementStore.SetEnablement(ctx, modSubject, enablement.EnablementDisabled); err != nil {
		t.Fatalf("SetEnablement mod: %v", err)
	}
	if err := container.EnablementStore.SetDesiredRuntime(ctx, modSubject, enablement.DesiredRuntimeStopped); err != nil {
		t.Fatalf("SetDesiredRuntime mod: %v", err)
	}
}

func newR08WiringRuntime(t *testing.T, ctx context.Context, fakeRT *runtime_supervisor.FakeRuntime) (*Runtime, *Container) {
	t.Helper()
	tempDir := t.TempDir()
	container, err := NewContainerBuilder().
		WithDBPath(filepath.Join(tempDir, "kernel.db")).
		WithExtensionRoot(filepath.Join(tempDir, "extensions")).
		Build(ctx)
	if err != nil {
		t.Fatalf("ContainerBuilder.Build: %v", err)
	}
	rt, err := NewRuntime(filepath.Join(tempDir, "extensions"))
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	rt.SetContainer(container)
	defaultSupervisor, ok := container.RuntimeSupervisor.(*runtime_supervisor.DefaultSupervisor)
	if !ok {
		t.Fatalf("expected *DefaultSupervisor, got %T", container.RuntimeSupervisor)
	}
	if err := defaultSupervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeGo, fakeRT)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	return rt, container
}

func r08SupervisorStats(container *Container) runtime_supervisor.Stats {
	supervisor, ok := container.RuntimeSupervisor.(*runtime_supervisor.DefaultSupervisor)
	if !ok {
		return runtime_supervisor.Stats{}
	}
	return supervisor.Stats()
}

func TestR08KernelEnabledPluginsStayColdAtScale(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	const total = 12
	for index := 0; index < total; index++ {
		extID := fmt.Sprintf("com.amitia.test/cold-%02d", index)
		setupR08WiringExtension(t, ctx, container, extID, domain.RuntimeTypeGo)
		if err := rt.Enable(ctx, extID); err != nil {
			t.Fatalf("Enable %s: %v", extID, err)
		}
	}
	stats := r08SupervisorStats(container)
	if stats.Instances != 0 || stats.Ready != 0 {
		t.Fatalf("enabled=%d produced instances: %+v", total, stats)
	}
	if fakeRT.StartCount() != 0 {
		t.Fatalf("enabled=%d spawned runtimes: starts=%d", total, fakeRT.StartCount())
	}
	for index := 0; index < 3; index++ {
		extID := fmt.Sprintf("com.amitia.test/cold-%02d", index)
		if _, err := container.PluginActivation.EnsureActivated(ctx, extID, enablement.TriggerEvent); err != nil {
			t.Fatalf("EnsureActivated %s: %v", extID, err)
		}
	}
	stats = r08SupervisorStats(container)
	if stats.Instances != 3 || stats.Ready != 3 || fakeRT.StartCount() != 3 {
		t.Fatalf("on-demand activation wrong: %+v starts=%d", stats, fakeRT.StartCount())
	}
	r08WiringLog(t, "enabled=%d processes_after_enable=0 triggered=3 instances=3", total)
}

func TestR08KernelResidentConfigStartsEagerAndReusesHandle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	extID := "com.amitia.test/resident-eager"
	setupR08WiringExtension(t, ctx, container, extID, domain.RuntimeTypeGo)
	container.PluginActivation.SetResident(extID, true)
	if !container.PluginActivation.Resident(extID) {
		t.Fatal("resident config not recorded")
	}

	if err := rt.Enable(ctx, extID); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	stats := r08SupervisorStats(container)
	if stats.Instances != 1 || stats.Ready != 1 {
		t.Fatalf("resident enable did not start eagerly: %+v", stats)
	}

	handle, err := container.PluginActivation.EnsureActivated(ctx, extID, enablement.TriggerTask)
	if err != nil {
		t.Fatalf("EnsureActivated after resident enable: %v", err)
	}
	if fakeRT.StartCount() != 1 {
		t.Fatalf("resident handle was not reused: starts=%d", fakeRT.StartCount())
	}
	if handle.ID() == "" {
		t.Fatal("empty runtime handle")
	}
	r08WiringLog(t, "resident_eager_instances=1 trigger_reuse_starts=1")
}

func TestR08KernelDisableUninstallDetachAndStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	extID := "com.amitia.test/disable-detach"
	setupR08WiringExtension(t, ctx, container, extID, domain.RuntimeTypeGo)
	container.PluginActivation.SetResident(extID, true)
	if err := rt.Enable(ctx, extID); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if _, err := container.PluginActivation.EnsureActivated(ctx, extID, enablement.TriggerExplicit); err != nil {
		t.Fatalf("EnsureActivated: %v", err)
	}
	if stats := r08SupervisorStats(container); stats.Instances != 1 {
		t.Fatalf("pre-disable stats=%+v", stats)
	}

	if err := rt.Disable(ctx, extID); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if stats := r08SupervisorStats(container); stats.Instances != 0 {
		t.Fatalf("disable left instances: %+v", stats)
	}
	if _, err := container.PluginActivation.EnsureActivated(ctx, extID, enablement.TriggerEvent); !errors.Is(err, enablement.ErrExecuteDenied) {
		t.Fatalf("disabled plugin activation err=%v want ErrExecuteDenied", err)
	}

	secondID := "com.amitia.test/uninstall-detach"
	setupR08WiringExtension(t, ctx, container, secondID, domain.RuntimeTypeGo)
	container.PluginActivation.SetResident(secondID, true)
	if err := rt.Enable(ctx, secondID); err != nil {
		t.Fatalf("Enable second: %v", err)
	}
	if _, err := container.PluginActivation.EnsureActivated(ctx, secondID, enablement.TriggerPage); err != nil {
		t.Fatalf("EnsureActivated second: %v", err)
	}
	if err := rt.Uninstall(ctx, secondID); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if stats := r08SupervisorStats(container); stats.Instances != 0 {
		t.Fatalf("uninstall left instances: %+v", stats)
	}
	r08WiringLog(t, "disable_instances=0 uninstall_instances=0 denied_after_disable=true")
}

func TestR08KernelIdleSweeperReclaimsTriggeredHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	reaper, err := newPluginActivationCoordinatorWithTTL(ctx, container.InstallationRepository, container.ModuleRepository, container.RuntimeSupervisor, 5*time.Millisecond, 20*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("coordinator: %v", err)
	}
	defer reaper.Stop()

	extID := "com.amitia.test/idle-sweep"
	setupR08WiringExtension(t, ctx, container, extID, domain.RuntimeTypeGo)
	if err := rt.Enable(ctx, extID); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if _, err := reaper.EnsureActivated(ctx, extID, enablement.TriggerPage); err != nil {
		t.Fatalf("EnsureActivated: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for r08SupervisorStats(container).Ready != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("sweeper did not reclaim: %+v", r08SupervisorStats(container))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if fakeRT.StopCount() == 0 {
		t.Fatal("sweeper released host without stopping the runtime")
	}
	r08WiringLog(t, "sweeper interval=5ms reclaimed=1 stops=%d", fakeRT.StopCount())
}

func TestR08KernelActivationTriggerMapping(t *testing.T) {
	pairs := []struct {
		in   event.ActivationTrigger
		want enablement.TriggerKind
	}{
		{event.ActivationTriggerEvent, enablement.TriggerEvent},
		{event.ActivationTriggerTask, enablement.TriggerTask},
		{event.ActivationTriggerPage, enablement.TriggerPage},
	}
	for _, pair := range pairs {
		got, ok := kernelActivationTrigger(pair.in)
		if !ok || got != pair.want {
			t.Fatalf("trigger %q -> %q,%v want %q,true", pair.in, got, ok, pair.want)
		}
	}
	if _, ok := kernelActivationTrigger(event.ActivationTrigger("bogus")); ok {
		t.Fatal("unknown trigger must not map")
	}
}

func TestR08KernelPageOpenTriggersOnDemandActivation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	extID := "com.amitia.test/page-open"
	setupR08WiringExtension(t, ctx, container, extID, domain.RuntimeTypeGo)
	if err := rt.Enable(ctx, extID); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if stats := r08SupervisorStats(container); stats.Instances != 0 || fakeRT.StartCount() != 0 {
		t.Fatalf("enabled plugin must stay cold before page open: %+v starts=%d", stats, fakeRT.StartCount())
	}

	def := extension_page_host.NewExtensionPageDefinition(extension_page_host.PageRegistrationInput{
		PageID:          "page",
		ExtensionID:     extension_page_host.ExtensionID(extID),
		ModuleID:        "main",
		ContributionID:  "page",
		Generation:      7,
		ContractVersion: 1,
		EntryKind:       extension_page_host.PageKindWeb,
		EntryPath:       "index.html",
		Title:           extension_page_host.LocalizedText{Default: "Page"},
		Description:     extension_page_host.LocalizedText{Default: "Page"},
	})
	if err := container.PageHost.RegisterPage(ctx, def); err != nil {
		t.Fatalf("RegisterPage: %v", err)
	}
	result, err := container.PageHost.OpenPage(ctx, extension_page_host.OpenPageRequest{
		ExtensionID: extension_page_host.ExtensionID(extID),
		PageID:      "page",
	})
	if err != nil {
		t.Fatalf("OpenPage: %v", err)
	}
	if result.SessionID == "" {
		t.Fatal("OpenPage did not create a session")
	}
	stats := r08SupervisorStats(container)
	if stats.Instances != 1 || stats.Ready != 1 || fakeRT.StartCount() != 1 {
		t.Fatalf("page open did not activate host: %+v starts=%d", stats, fakeRT.StartCount())
	}
	r08WiringLog(t, "page_open instances=1 ready=1 starts=1")
}
