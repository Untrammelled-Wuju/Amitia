package kernel

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

type stubRuntimeProber struct {
	status capability.HealthStatus
	ok     bool
}

func (s stubRuntimeProber) ProbeRuntimeHealth(context.Context, capability.RuntimeBinding) (capability.HealthStatus, bool) {
	return s.status, s.ok
}

type stubSupervisorProber struct {
	results map[runtime_supervisor.DefinitionID]runtime_supervisor.ProbeResult
	probed  []runtime_supervisor.DefinitionID
}

func (s *stubSupervisorProber) Probe(_ context.Context, defID runtime_supervisor.DefinitionID) runtime_supervisor.ProbeResult {
	s.probed = append(s.probed, defID)
	return s.results[defID]
}

type stubInstallationRepository struct {
	installations map[string]domain.ExtensionInstallation
}

func (r stubInstallationRepository) PutInstallation(context.Context, domain.ExtensionInstallation) error {
	return nil
}

func (r stubInstallationRepository) GetInstallation(_ context.Context, id domain.ExtensionID) (domain.ExtensionInstallation, error) {
	inst, ok := r.installations[string(id)]
	if !ok {
		return domain.ExtensionInstallation{}, domain.ErrInvalidExtensionID
	}
	return inst, nil
}

func (r stubInstallationRepository) ListInstallations(context.Context) ([]domain.ExtensionInstallation, error) {
	return nil, nil
}

func (r stubInstallationRepository) DeleteInstallation(context.Context, domain.ExtensionID) error {
	return nil
}

func r0704HealthFixture(t *testing.T, prober capability.RuntimeHealthProber, supervisor kernelRuntimeHealthProber, instRepo domain.InstallationRepository) (*kernelProviderRouterHealth, *capability.ProviderRegistry) {
	t.Helper()
	registry := capability.NewProviderRegistry()
	def := capability.CapabilityProviderDefinition{
		ID:           "provider_r0704",
		CapabilityID: "service.echo",
		Kind:         capability.ProviderKindExtension,
		Placement:    capability.ProviderPlacementCore,
		ExtensionID:  "com.example/r0704",
		ModuleID:     "main",
		Runtime: capability.RuntimeBinding{
			RuntimeType: capability.RuntimeTypeJavaScript,
			Metadata:    map[string]any{"extensionId": "com.example/r0704", "moduleId": "main"},
		},
	}
	if err := registry.RegisterDefinition(def); err != nil {
		t.Fatalf("RegisterDefinition: %v", err)
	}
	if err := registry.RegisterInstance(capability.CapabilityProviderInstance{
		ID:                "instance_r0704",
		ProviderID:        def.ID,
		CapabilityID:      def.CapabilityID,
		Placement:         def.Placement,
		Health:            capability.HealthReady,
		Availability:      capability.ProviderAvailabilityAvailable,
		ExtensionID:       def.ExtensionID,
		ModuleID:          def.ModuleID,
		RuntimeInstanceID: "rt-instance-1",
	}); err != nil {
		t.Fatalf("RegisterInstance: %v", err)
	}
	return newKernelProviderRouterHealth(supervisor, registry, prober, instRepo), registry
}

func r0704Module() plugincontract.ModuleRef {
	return plugincontract.ModuleRef{PluginID: "com.example/r0704", ModuleID: "main"}
}

func r0704HealthySupervisor() *stubSupervisorProber {
	return &stubSupervisorProber{results: map[runtime_supervisor.DefinitionID]runtime_supervisor.ProbeResult{
		runtime_supervisor.BuildRuntimeDefinitionID("com.example/r0704", "main", domain.RuntimeTypeJavaScript): {
			Healthy:          true,
			Ready:            true,
			StableGeneration: 3,
		},
	}}
}

// TestKernelProviderRouterHealthUsesRealProbeNotRegistration 证明已注册且健康
// 的实例记录不能替代真实探针：探针不健康时路由必须判为不可用。
func TestKernelProviderRouterHealthUsesRealProbeNotRegistration(t *testing.T) {
	unhealthy := r0704HealthySupervisor()
	unhealthy.results[runtime_supervisor.BuildRuntimeDefinitionID("com.example/r0704", "main", domain.RuntimeTypeJavaScript)] = runtime_supervisor.ProbeResult{
		Healthy: false,
		Ready:   false,
		Probed:  1,
		Instances: []runtime_supervisor.ProbeInstance{{
			InstanceID: "rt-instance-1",
			Health:     runtime_supervisor.HealthUnhealthy,
			Actual:     runtime_supervisor.ActualCrashed,
			Reason:     "host crashed",
		}},
	}
	health, registry := r0704HealthFixture(t, stubRuntimeProber{status: capability.HealthReady, ok: true}, unhealthy, nil)
	if health.Healthy("com.example/r0704/main/service.echo", r0704Module()) {
		t.Fatal("真实探针不健康时必须判为不可用，注册记录不得代替健康")
	}
	inst, ok := registry.GetInstanceByID("instance_r0704")
	if !ok || inst.Health != capability.HealthReady {
		t.Fatalf("注册实例仍应保持原状供发现使用：%+v", inst)
	}

	recovered := r0704HealthySupervisor()
	health, _ = r0704HealthFixture(t, stubRuntimeProber{status: capability.HealthReady, ok: true}, recovered, nil)
	if !health.Healthy("com.example/r0704/main/service.echo", r0704Module()) {
		t.Fatal("真实探针恢复后才应可用")
	}
	if len(recovered.probed) == 0 {
		t.Fatal("必须真实调用宿主探针")
	}
}

// TestKernelProviderRouterHealthRequiresAdapterEvidence 证明仅有 supervisor
// 结论而适配器不支持/未知时不得放行；未映射模块（内置 core 占位）保持兼容。
func TestKernelProviderRouterHealthRequiresAdapterEvidence(t *testing.T) {
	health, _ := r0704HealthFixture(t, stubRuntimeProber{status: capability.HealthUnknown, ok: false}, r0704HealthySupervisor(), nil)
	if health.Healthy("com.example/r0704/main/service.echo", r0704Module()) {
		t.Fatal("适配器未知时必须拒绝")
	}

	health, _ = r0704HealthFixture(t, nil, r0704HealthySupervisor(), nil)
	if !health.Healthy("com.example/r0704/main/service.echo", r0704Module()) {
		t.Fatal("未提供适配器探针时应仅依赖真实宿主探针")
	}

	if !health.Healthy("builtin.core/core/memory.search", plugincontract.ModuleRef{PluginID: "builtin.core", ModuleID: "core"}) {
		t.Fatal("未映射到扩展定义的内置服务保持既有可用性")
	}
}

// TestKernelProviderRouterHealthChecksInstallationState 证明安装/启用状态是
// 真实健康门的组成部分：未安装或未启用一律不可用。
func TestKernelProviderRouterHealthChecksInstallationState(t *testing.T) {
	cases := map[string]domain.ExtensionInstallation{
		"not_installed": {InstallationState: domain.InstallationStateNotInstalled, EnablementState: domain.EnablementEnabled},
		"disabled":      {InstallationState: domain.InstallationStateInstalled, EnablementState: domain.EnablementDisabled},
	}
	for name, inst := range cases {
		t.Run(name, func(t *testing.T) {
			repo := stubInstallationRepository{installations: map[string]domain.ExtensionInstallation{"com.example/r0704": inst}}
			health, _ := r0704HealthFixture(t, stubRuntimeProber{status: capability.HealthReady, ok: true}, r0704HealthySupervisor(), repo)
			if health.Healthy("com.example/r0704/main/service.echo", r0704Module()) {
				t.Fatalf("%s 时必须不可用", name)
			}
		})
	}

	enabled := stubInstallationRepository{installations: map[string]domain.ExtensionInstallation{
		"com.example/r0704": {InstallationState: domain.InstallationStateInstalled, EnablementState: domain.EnablementEnabled},
	}}
	health, _ := r0704HealthFixture(t, stubRuntimeProber{status: capability.HealthReady, ok: true}, r0704HealthySupervisor(), enabled)
	if !health.Healthy("com.example/r0704/main/service.echo", r0704Module()) {
		t.Fatal("已安装且启用时应按真实探针判定")
	}
}

// TestKernelProviderHealthObserverUpdatesOnlyTargetModule 证明探测观察者只
// 增量更新目标扩展/模块实例，其他模块不受影响。
func TestKernelProviderHealthObserverUpdatesOnlyTargetModule(t *testing.T) {
	registry := capability.NewProviderRegistry()
	reconciler := capability.NewExtensionProviderReconciler(nil, registry)
	observer := kernelProviderHealthObserver{reconciler: reconciler}

	mk := func(id capability.ProviderID, moduleID string) {
		def := capability.CapabilityProviderDefinition{
			ID: id, CapabilityID: capability.CapabilityID("svc." + moduleID), Kind: capability.ProviderKindExtension,
			Placement: capability.ProviderPlacementCore, ExtensionID: "com.example/r0704", ModuleID: moduleID,
			Runtime: capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeJavaScript},
		}
		if err := registry.RegisterDefinition(def); err != nil {
			t.Fatal(err)
		}
		if err := registry.RegisterInstance(capability.CapabilityProviderInstance{
			ID:           capability.ProviderInstanceID("inst_" + moduleID),
			ProviderID:   id,
			CapabilityID: def.CapabilityID,
			Placement:    def.Placement,
			Health:       capability.HealthReady,
			Availability: capability.ProviderAvailabilityAvailable,
		}); err != nil {
			t.Fatal(err)
		}
	}
	mk("provider_main", "main")
	mk("provider_other", "other")

	observer.RuntimeProbed(context.Background(), runtime_supervisor.ProbeResult{
		Instances: []runtime_supervisor.ProbeInstance{{
			InstanceID:  "rt-main",
			ExtensionID: "com.example/r0704",
			ModuleID:    "main",
			Health:      runtime_supervisor.HealthUnhealthy,
		}},
	})

	mainInst, _ := registry.GetInstanceByID("inst_main")
	if mainInst.Health != capability.HealthUnhealthy || mainInst.Availability != capability.ProviderAvailabilityUnavailable {
		t.Fatalf("目标实例应增量置为不健康：%+v", mainInst)
	}
	otherInst, _ := registry.GetInstanceByID("inst_other")
	if otherInst.Health != capability.HealthReady || otherInst.Availability != capability.ProviderAvailabilityAvailable {
		t.Fatalf("其他模块不得受影响：%+v", otherInst)
	}
}
