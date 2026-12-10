package kernel

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

func kernelActivationTrigger(trigger event.ActivationTrigger) (enablement.TriggerKind, bool) {
	switch trigger {
	case event.ActivationTriggerEvent:
		return enablement.TriggerEvent, true
	case event.ActivationTriggerTask:
		return enablement.TriggerTask, true
	case event.ActivationTriggerPage:
		return enablement.TriggerPage, true
	default:
		return "", false
	}
}

// pageActivationAdapter 把内核 coordinator 适配到页面宿主的窄激活端口，
// 使 extension_page_host 无需反向依赖 enablement（permission 已依赖该包）。
type pageActivationAdapter struct {
	coordinator *PluginActivationCoordinator
}

func (a pageActivationAdapter) EnsureActivated(ctx context.Context, pluginID string, trigger extension_page_host.ActivationTrigger) error {
	if a.coordinator == nil {
		return errors.New("kernel: plugin activation coordinator is not ready")
	}
	if trigger != extension_page_host.TriggerPage {
		return fmt.Errorf("kernel: unsupported page activation trigger %q", trigger)
	}
	_, err := a.coordinator.EnsureActivated(ctx, pluginID, enablement.TriggerPage)
	return err
}

const (
	defaultPluginSweepInterval = time.Minute
	defaultPluginIdleTTL       = 5 * time.Minute
)

// pluginRuntimeHandle 是对监督器实例的轻量句柄，Close 只在实例仍存活时停止它。
type pluginRuntimeHandle struct {
	supervisor runtime_supervisor.Supervisor
	instanceID string
}

func (h *pluginRuntimeHandle) ID() string {
	if h == nil {
		return ""
	}
	return h.instanceID
}

func (h *pluginRuntimeHandle) Workers() int {
	return 1
}

func (h *pluginRuntimeHandle) Close() error {
	if h == nil || h.supervisor == nil || h.instanceID == "" {
		return nil
	}
	snap, err := h.supervisor.GetInstance(context.Background(), h.instanceID)
	if err == nil && snap.Actual == runtime_supervisor.ActualStopped {
		return nil
	}
	return h.supervisor.Stop(context.Background(), h.instanceID, runtime_supervisor.StopReasonUninstall)
}

// pluginRuntimeSpawner 把 enablement 的按需激活接到真实 RuntimeSupervisor：
// 解析扩展的第一个可运行模块并复用 buildModuleInstanceSpec 的定义 ID。
type pluginRuntimeSpawner struct {
	installations domain.InstallationRepository
	modules       sqlite.ModuleRepository
	supervisor    runtime_supervisor.Supervisor
}

func (s *pluginRuntimeSpawner) Spawn(ctx context.Context, metadata enablement.Metadata) (enablement.RuntimeHandle, error) {
	if s == nil || s.supervisor == nil {
		return nil, fmt.Errorf("kernel: plugin runtime spawner is not configured")
	}
	extID := domain.ExtensionID(metadata.ID)
	inst, err := s.installations.GetInstallation(ctx, extID)
	if err != nil {
		return nil, fmt.Errorf("kernel: plugin spawn %s: get installation: %w", metadata.ID, err)
	}
	modules, err := s.modules.ListModules(ctx, extID)
	if err != nil {
		return nil, fmt.Errorf("kernel: plugin spawn %s: list modules: %w", metadata.ID, err)
	}
	for _, mod := range modules {
		if mod.Runtime == nil || mod.Runtime.Type == "" || mod.Runtime.Type == domain.RuntimeTypeBuiltin {
			continue
		}
		spec := buildModuleInstanceSpec(extID, mod.ID, mod.Runtime, inst.Generation)
		result := s.supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
			DefinitionID: spec.DefinitionID,
			Desired:      runtime_supervisor.DesiredRunning,
			Spec:         spec,
		})
		if result.Error != nil {
			return nil, runtime_supervisor.ClassifyReconcileError(result)
		}
		if result.InstanceID == "" {
			return nil, runtime_supervisor.NewRuntimeError(
				runtime_supervisor.CodeRuntimeReconcileFailed,
				fmt.Sprintf("extension=%s module=%s actual=%s", metadata.ID, mod.ID, result.Actual),
				nil,
			)
		}
		return &pluginRuntimeHandle{supervisor: s.supervisor, instanceID: result.InstanceID}, nil
	}
	return nil, fmt.Errorf("kernel: plugin spawn %s: no runnable module", metadata.ID)
}

// PluginActivationCoordinator 是内核侧「安装/启用只留元数据、按需激活」的装配点。
// 默认启用不启动宿主；显式登记为常驻的插件才在启用时 eager 启动并跳过空闲回收。
type PluginActivationCoordinator struct {
	installations domain.InstallationRepository
	modules       sqlite.ModuleRepository
	supervisor    runtime_supervisor.Supervisor
	installer     *enablement.Installer
	reaper        *enablement.IdleReaper
	stopSweeper   func()
	sweepStarted  bool
}

func newPluginActivationCoordinator(ctx context.Context, installations domain.InstallationRepository, modules sqlite.ModuleRepository, supervisor runtime_supervisor.Supervisor, sweepInterval time.Duration) (*PluginActivationCoordinator, error) {
	return newPluginActivationCoordinatorWithTTL(ctx, installations, modules, supervisor, sweepInterval, defaultPluginIdleTTL)
}

func newPluginActivationCoordinatorWithTTL(ctx context.Context, installations domain.InstallationRepository, modules sqlite.ModuleRepository, supervisor runtime_supervisor.Supervisor, sweepInterval time.Duration, idleTTL time.Duration) (*PluginActivationCoordinator, error) {
	if supervisor == nil {
		return nil, errors.New("kernel: plugin activation coordinator requires a runtime supervisor")
	}
	if sweepInterval <= 0 {
		sweepInterval = defaultPluginSweepInterval
	}
	if idleTTL <= 0 {
		idleTTL = defaultPluginIdleTTL
	}
	spawner := &pluginRuntimeSpawner{installations: installations, modules: modules, supervisor: supervisor}
	installer := enablement.NewInstaller(spawner)
	policy := enablement.IdlePolicy{TTL: idleTTL, DrainTimeout: 5 * time.Second}
	reaper, err := enablement.NewIdleReaper(installer, policy, supervisor, resolvePluginInstance(supervisor))
	if err != nil {
		return nil, fmt.Errorf("kernel: assemble plugin idle reaper: %w", err)
	}
	coordinator := &PluginActivationCoordinator{
		installations: installations,
		modules:       modules,
		supervisor:    supervisor,
		installer:     installer,
		reaper:        reaper,
		stopSweeper:   func() {},
	}
	installer.WithActivity(reaper.Observe)
	reaper.WithResidentCheck(installer.Resident)
	coordinator.stopSweeper = reaper.StartSweeper(ctx, sweepInterval)
	coordinator.sweepStarted = true
	return coordinator, nil
}

func resolvePluginInstance(supervisor runtime_supervisor.Supervisor) enablement.InstanceResolver {
	return func(pluginID string) (string, bool) {
		lister, ok := supervisor.(interface {
			SnapshotByExtension(context.Context, string, string) []runtime_supervisor.RuntimeHealthSnapshot
		})
		if !ok || supervisor == nil {
			return "", false
		}
		for _, snapshot := range lister.SnapshotByExtension(context.Background(), pluginID, "") {
			if snapshot.InstanceID != "" && snapshot.Actual != runtime_supervisor.ActualStopped {
				return snapshot.InstanceID, true
			}
		}
		return "", false
	}
}

func (c *PluginActivationCoordinator) syncMetadata(ctx context.Context, pluginID string) error {
	if c == nil || c.installer == nil {
		return fmt.Errorf("kernel: plugin activation coordinator is not ready")
	}
	if _, known := c.installer.State(pluginID); known {
		return nil
	}
	inst, err := c.installations.GetInstallation(ctx, domain.ExtensionID(pluginID))
	if err != nil {
		return fmt.Errorf("kernel: plugin activation metadata %s: get installation: %w", pluginID, err)
	}
	if inst.InstallationState != domain.InstallationStateInstalled {
		return fmt.Errorf("kernel: plugin activation metadata %s: installation state is %s", pluginID, inst.InstallationState)
	}
	if _, err := c.installer.InstallBatch(ctx, []enablement.Manifest{{ID: pluginID, Version: inst.InstalledVersion.String()}}); err != nil {
		return fmt.Errorf("kernel: plugin activation metadata %s: install batch: %w", pluginID, err)
	}
	if inst.EnablementState == domain.EnablementEnabled {
		if err := c.installer.Enable(ctx, pluginID, 1); err != nil {
			return fmt.Errorf("kernel: plugin activation metadata %s: enable: %w", pluginID, err)
		}
	}
	return nil
}

// EnsureActivated 按触发来源确保插件宿主就绪，是事件/任务/页面/显式调用的唯一入口。
func (c *PluginActivationCoordinator) EnsureActivated(ctx context.Context, pluginID string, trigger enablement.TriggerKind) (enablement.RuntimeHandle, error) {
	if c == nil {
		return nil, errors.New("kernel: plugin activation coordinator is not ready")
	}
	if err := c.syncMetadata(ctx, pluginID); err != nil {
		return nil, err
	}
	handle, err := c.installer.EnsureActivated(ctx, pluginID, trigger)
	if err != nil {
		return nil, err
	}
	c.reaper.Observe(pluginID)
	return handle, nil
}

// SetEnabled 在内核提交启用/禁用后同步 coordinator 的 installed/enabled 元数据。
func (c *PluginActivationCoordinator) SetEnabled(ctx context.Context, pluginID string, enabled bool) error {
	if c == nil {
		return nil
	}
	if !enabled {
		if err := c.installer.DetachRuntime(pluginID); err != nil {
			if errors.Is(err, enablement.ErrInstallerState) {
				return nil
			}
			return err
		}
		return nil
	}
	if err := c.syncMetadata(ctx, pluginID); err != nil {
		return err
	}
	state, known := c.installer.State(pluginID)
	if !known {
		return fmt.Errorf("kernel: plugin activation metadata %s vanished", pluginID)
	}
	if state == enablement.LifecycleInstalled {
		if err := c.installer.Enable(ctx, pluginID, 1); err != nil {
			return fmt.Errorf("kernel: plugin activation enable %s: %w", pluginID, err)
		}
	}
	return nil
}

// ActivateResidentOnEnable 只对显式常驻插件在启用时启动宿主，普通启用保持冷元数据。
func (c *PluginActivationCoordinator) ActivateResidentOnEnable(ctx context.Context, extID string, modules []domain.ModuleDefinition, gameHostOwned map[domain.ModuleID]struct{}, generation int64) ([]string, error) {
	if c == nil || !c.Resident(extID) {
		return nil, nil
	}
	var started []string
	for _, mod := range modules {
		if isGameHostOwnedRuntimeModule(gameHostOwned, mod.ID) {
			continue
		}
		if mod.Runtime == nil || mod.Runtime.Type == "" || mod.Runtime.Type == domain.RuntimeTypeBuiltin {
			continue
		}
		spec := buildModuleInstanceSpec(domain.ExtensionID(extID), mod.ID, mod.Runtime, generation)
		result := c.supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
			DefinitionID: spec.DefinitionID,
			Desired:      runtime_supervisor.DesiredRunning,
			Spec:         spec,
		})
		if result.Error != nil || result.Actual != runtime_supervisor.ActualReady {
			rtErr := runtime_supervisor.ClassifyReconcileError(result)
			if rtErr == nil {
				rtErr = runtime_supervisor.NewRuntimeError(
					runtime_supervisor.CodeRuntimeReconcileFailed,
					fmt.Sprintf("extension=%s module=%s actual=%s", extID, mod.ID, result.Actual),
					result.Error,
				)
			}
			if len(started) > 0 {
				_ = c.stopInstances(ctx, started)
			}
			return nil, rtErr
		}
		if result.InstanceID != "" {
			started = append(started, result.InstanceID)
		}
	}
	return started, nil
}

func (c *PluginActivationCoordinator) stopInstances(ctx context.Context, instanceIDs []string) error {
	var errs []error
	for _, sid := range instanceIDs {
		if err := c.supervisor.Stop(ctx, sid, runtime_supervisor.StopReasonRollback); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *PluginActivationCoordinator) SetResident(pluginID string, resident bool) {
	if c == nil || c.installer == nil {
		return
	}
	c.installer.SetResident(pluginID, resident)
}

func (c *PluginActivationCoordinator) Resident(pluginID string) bool {
	if c == nil || c.installer == nil {
		return false
	}
	return c.installer.Resident(pluginID)
}

func (c *PluginActivationCoordinator) ResidentIDs() []string {
	if c == nil || c.installer == nil {
		return nil
	}
	return c.installer.ResidentIDs()
}

func (c *PluginActivationCoordinator) ReclaimIdleInstances(ctx context.Context, maxIdle time.Duration) []string {
	if c == nil {
		return nil
	}
	supervisor, ok := c.supervisor.(*runtime_supervisor.DefaultSupervisor)
	if !ok {
		return nil
	}
	return supervisor.ReclaimIdleInstances(ctx, time.Now().UTC(), maxIdle)
}

func (c *PluginActivationCoordinator) Stop() {
	if c == nil {
		return
	}
	if c.sweepStarted {
		c.stopSweeper()
		c.sweepStarted = false
	}
}
