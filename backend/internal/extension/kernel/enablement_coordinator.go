package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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

// residentWhitelistStorageKey 是常驻白名单在既有 versioned KV 存储中的键，
// 命名与 rsi.runtime.state.v1 的「版本化 JSON 单键」风格一致。
const residentWhitelistStorageKey = "rsi.plugin.resident.v1"

// residentWhitelistNamespace 是全局命名空间：常驻白名单不属于任何单个扩展，
// 复用 extension_kv_state 时用保留前缀避免与真实扩展 ID 冲突。
const residentWhitelistNamespace = "__kernel__"

// ResidentWhitelistStore 是常驻白名单的持久化端口，生产实现由既有
// sqlite.ExtensionStateStoreRepository（extension_kv_state）适配，不新造平行存储。
type ResidentWhitelistStore interface {
	Get(ctx context.Context, extensionID, moduleID, key string) (json.RawMessage, int64, bool, error)
	Set(ctx context.Context, extensionID, moduleID, key string, value json.RawMessage) (int64, error)
}

type residentWhitelistPayload struct {
	SchemaVersion int      `json:"schemaVersion"`
	ExtensionIDs  []string `json:"extensionIds"`
}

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
	residents     ResidentWhitelistStore
	idleTTL       time.Duration
	stopSweeper   func()
	sweepStarted  bool
}

func newPluginActivationCoordinator(ctx context.Context, installations domain.InstallationRepository, modules sqlite.ModuleRepository, supervisor runtime_supervisor.Supervisor, sweepInterval time.Duration, residents ResidentWhitelistStore) (*PluginActivationCoordinator, error) {
	return newPluginActivationCoordinatorWithTTL(ctx, installations, modules, supervisor, sweepInterval, defaultPluginIdleTTL, residents)
}

func newPluginActivationCoordinatorWithTTL(ctx context.Context, installations domain.InstallationRepository, modules sqlite.ModuleRepository, supervisor runtime_supervisor.Supervisor, sweepInterval time.Duration, idleTTL time.Duration, residents ResidentWhitelistStore) (*PluginActivationCoordinator, error) {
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
		residents:     residents,
		idleTTL:       idleTTL,
		stopSweeper:   func() {},
	}
	installer.WithActivity(reaper.Observe)
	reaper.WithResidentCheck(installer.Resident)
	if defender, ok := supervisor.(*runtime_supervisor.DefaultSupervisor); ok {
		defender.SetResidentGuard(func(extensionID domain.ExtensionID) bool {
			return installer.Resident(string(extensionID))
		})
	}
	if residents != nil {
		if err := coordinator.restoreResidents(ctx); err != nil {
			return nil, err
		}
	}
	reaper.WithTick(func(tickCtx context.Context) {
		coordinator.ReclaimIdleInstances(tickCtx, coordinator.idleTTL)
	})
	coordinator.stopSweeper = reaper.StartSweeper(ctx, sweepInterval)
	coordinator.sweepStarted = true
	return coordinator, nil
}

// restoreResidents 从持久化白名单恢复显式常驻登记；已卸载/未安装的条目直接
// 丢弃，避免卸载残留把常驻语义带回已经不存在的扩展。
func (c *PluginActivationCoordinator) restoreResidents(ctx context.Context) error {
	raw, _, found, err := c.residents.Get(ctx, residentWhitelistNamespace, "", residentWhitelistStorageKey)
	if err != nil {
		return fmt.Errorf("kernel: load resident whitelist: %w", err)
	}
	if !found || len(raw) == 0 {
		return nil
	}
	var payload residentWhitelistPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("kernel: decode resident whitelist: %w", err)
	}
	installed := make(map[string]struct{})
	insts, err := c.installations.ListInstallations(ctx)
	if err != nil {
		return fmt.Errorf("kernel: list installations for resident restore: %w", err)
	}
	for _, inst := range insts {
		if inst.InstallationState == domain.InstallationStateInstalled {
			installed[string(inst.ExtensionID)] = struct{}{}
		}
	}
	for _, id := range payload.ExtensionIDs {
		if _, ok := installed[id]; !ok {
			continue
		}
		c.installer.SetResident(id, true)
	}
	return nil
}

// persistResidents 把当前常驻集合写回既有 KV 存储；错误原样返回给调用方。
func (c *PluginActivationCoordinator) persistResidents(ctx context.Context) error {
	if c.residents == nil {
		return nil
	}
	ids := c.installer.ResidentIDs()
	if ids == nil {
		ids = []string{}
	}
	raw, err := json.Marshal(residentWhitelistPayload{SchemaVersion: 1, ExtensionIDs: ids})
	if err != nil {
		return fmt.Errorf("kernel: encode resident whitelist: %w", err)
	}
	if _, err := c.residents.Set(ctx, residentWhitelistNamespace, "", residentWhitelistStorageKey, raw); err != nil {
		return fmt.Errorf("kernel: save resident whitelist: %w", err)
	}
	return nil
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

// SetResident 显式登记/解除常驻插件，并把白名单落盘；错误原样返回。
func (c *PluginActivationCoordinator) SetResident(pluginID string, resident bool) error {
	if c == nil {
		return nil
	}
	if c.installer == nil {
		return errors.New("kernel: plugin activation coordinator is not ready")
	}
	c.installer.SetResident(pluginID, resident)
	return c.persistResidents(context.Background())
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

// ReclaimIdleInstances 是生产唯一回收入口：先由 IdleReaper 回收 enablement
// 状态机跟踪的插件实例（drain + 生命周期回退），确认这一阶段没有出错后，再让
// supervisor 级空闲回收处理其余宿主；常驻扩展在两阶段都被排除，且在途调用跳过。
// 两阶段同 tick 顺序执行，不会出现同一实例被两条链重复 Stop。
func (c *PluginActivationCoordinator) ReclaimIdleInstances(ctx context.Context, maxIdle time.Duration) []string {
	if c == nil {
		return nil
	}
	reported, err := c.reaper.Sweep(ctx)
	out := append([]string{}, reported.Released...)
	if err != nil || maxIdle <= 0 {
		sort.Strings(out)
		return out
	}
	defender, ok := c.supervisor.(*runtime_supervisor.DefaultSupervisor)
	if !ok {
		sort.Strings(out)
		return out
	}
	out = append(out, defender.ReclaimIdleInstances(ctx, time.Now().UTC(), maxIdle)...)
	sort.Strings(out)
	return out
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
