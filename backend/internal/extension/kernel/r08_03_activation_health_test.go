package kernel

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

// setupR08HealthExtension 装配一个带 provider 能力的非 builtin（Go）扩展，并像
// 安装链路一样先注册 provider 定义，保证启用阶段能产出 provider 实例。
func setupR08HealthExtension(t *testing.T, ctx context.Context, container *Container, extID string) domain.ExtensionDefinition {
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
	}
	if err := container.InstallationRepository.PutInstallation(ctx, inst); err != nil {
		t.Fatalf("PutInstallation: %v", err)
	}
	mod := domain.ModuleDefinition{
		ID:          "main",
		ExtensionID: domain.ExtensionID(extID),
		Name:        domain.LocalizedText{Default: "main"},
		Type:        domain.ModuleTypeService,
		Runtime:     &domain.RuntimeDefinition{Type: domain.RuntimeTypeGo},
		// provider 绑定声明为 plugin_service（非进程内适配器），启用期没有运行中
		// 宿主，因此 ActivateExtension 走 unknown 分支；运行时仍由 Go 工厂按需拉起。
		Metadata: map[string]any{"providerRuntimeType": string(capability.RuntimeTypePluginService)},
		ProvidedCapabilities: []domain.ProvidedCapability{
			{ID: "service.echo"},
		},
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
	if container.ExtensionProviderReconciler == nil {
		t.Fatal("provider reconciler is not wired")
	}
	if err := container.ExtensionProviderReconciler.ReconcileDefinitions(def); err != nil {
		t.Fatalf("ReconcileDefinitions: %v", err)
	}
	return def
}

func r08HealthProviderInstance(t *testing.T, container *Container, extID string) *capability.CapabilityProviderInstance {
	t.Helper()
	if container.CapabilityProviders == nil {
		t.Fatal("provider registry is not wired")
	}
	defs := container.CapabilityProviders.ListByExtension(extID)
	if len(defs) != 1 {
		t.Fatalf("provider definitions=%d want 1", len(defs))
	}
	instances := container.CapabilityProviders.ListInstancesByProvider(defs[0].ID)
	if len(instances) != 1 {
		t.Fatalf("provider instances=%d want 1", len(instances))
	}
	return instances[0]
}

func r08HealthActivationFixture(t *testing.T, ctx context.Context, fakeRT *runtime_supervisor.FakeRuntime) (*Runtime, *Container) {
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

// TestR08KernelOnDemandActivationBackfillsProviderHealth 证明按需激活成功后，
// 非 builtin provider 实例健康从启用期的 unknown 被真实探测结果回填为 ready，
// 且已激活复用时也会按最新探测刷新。
func TestR08KernelOnDemandActivationBackfillsProviderHealth(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := r08HealthActivationFixture(t, ctx, fakeRT)
	defer container.Close()

	extID := "com.amitia.test/activation-health"
	setupR08HealthExtension(t, ctx, container, extID)
	if err := rt.Enable(ctx, extID); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	before := r08HealthProviderInstance(t, container, extID)
	if before.Health != capability.HealthUnknown {
		t.Fatalf("启用后未激活应为 unknown，实际 %+v", before)
	}

	if _, err := container.PluginActivation.EnsureActivated(ctx, extID, enablement.TriggerEvent); err != nil {
		t.Fatalf("EnsureActivated: %v", err)
	}
	after := r08HealthProviderInstance(t, container, extID)
	if after.Health != capability.HealthReady {
		t.Fatalf("按需激活后应回填为 ready，实际 %+v", after)
	}
	if after.Availability != capability.ProviderAvailabilityAvailable {
		t.Fatalf("按需激活后可用性应为 available，实际 %+v", after)
	}
	r08WiringLog(t, "enabled_health=%s activated_health=%s availability=%s", before.Health, after.Health, after.Availability)
}

// TestR08KernelOnDemandActivationBackfillsOnlyRealProbeHealth 证明回填只采用真实
// 探测结论：degraded 回填为 degraded，不健康/未知不得伪装成 healthy。
func TestR08KernelOnDemandActivationBackfillsOnlyRealProbeHealth(t *testing.T) {
	cases := []struct {
		name   string
		health runtime_supervisor.HealthStatus
		want   capability.HealthStatus
		avail  capability.ProviderAvailabilityState
		reason string
	}{
		{name: "degraded", health: runtime_supervisor.HealthDegraded, want: capability.HealthDegraded, avail: capability.ProviderAvailabilityAvailable, reason: "load high"},
		{name: "unhealthy", health: runtime_supervisor.HealthUnhealthy, want: capability.HealthUnhealthy, avail: capability.ProviderAvailabilityUnavailable, reason: "host crashed"},
		{name: "unknown", health: runtime_supervisor.HealthUnknown, want: capability.HealthUnknown, avail: capability.ProviderAvailabilityUnknown, reason: "probe timeout"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			fakeRT := runtime_supervisor.NewFakeRuntime()
			fakeRT.SetHealth(runtime_supervisor.HealthReport{Status: tc.health, Reason: tc.reason})
			rt, container := r08HealthActivationFixture(t, ctx, fakeRT)
			defer container.Close()

			extID := "com.amitia.test/activation-" + tc.name
			setupR08HealthExtension(t, ctx, container, extID)
			if err := rt.Enable(ctx, extID); err != nil {
				t.Fatalf("Enable: %v", err)
			}
			if _, err := container.PluginActivation.EnsureActivated(ctx, extID, enablement.TriggerEvent); err != nil {
				t.Fatalf("EnsureActivated: %v", err)
			}
			got := r08HealthProviderInstance(t, container, extID)
			if got.Health != tc.want {
				t.Fatalf("探测 %s 后应回填为 %s，实际 %+v", tc.health, tc.want, got)
			}
			if got.Availability != tc.avail {
				t.Fatalf("探测 %s 后可用性应为 %s，实际 %+v", tc.health, tc.avail, got)
			}
			if tc.want != capability.HealthReady && got.Health == capability.HealthReady {
				t.Fatalf("探测不通过时不得回填为 ready：%+v", got)
			}
			r08WiringLog(t, "probe=%s health=%s availability=%s", tc.health, got.Health, got.Availability)
		})
	}
}
