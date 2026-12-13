package kernel

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"log"
	"strings"
)

type kernelProviderRouterInvoker struct {
	invocationService *capability.ProviderInvocationService
	inner             *KernelProviderInvoker
}

func (i kernelProviderRouterInvoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	if i.invocationService != nil {
		result, err := i.invocationService.Invoke(ctx, capability.ProviderInvocationRequest{
			CapabilityID:        capability.CapabilityID(req.ServiceID),
			Input:               req.Input,
			PreferredPlacement:  capability.ProviderPlacementCore,
			PreferredProviderID: capability.ProviderID(req.ProviderID),
			IdempotencyKey:      req.IdempotencyKey,
			AllowCore:           true,
			AllowDevice:         true,
		})
		if err != nil {
			return providerrouter.InvokeResult{}, err
		}
		output := result.Output
		if len(output) == 0 {
			output = []byte("{}")
		}
		return providerrouter.InvokeResult{Output: output}, nil
	}
	if i.inner == nil {
		return providerrouter.InvokeResult{}, fmt.Errorf("kernel: provider invoker is not configured")
	}
	response, err := i.inner.Invoke(ctx, ProviderInvokeRequest{Target: req.ServiceID, Payload: req.Input})
	if err != nil {
		return providerrouter.InvokeResult{}, err
	}
	if !response.Success {
		return providerrouter.InvokeResult{}, fmt.Errorf("kernel: provider %q returned an unsuccessful response for service %q", req.ProviderID, req.ServiceID)
	}
	return providerrouter.InvokeResult{Output: response.Result}, nil
}

// kernelProviderDirectCaller 把内核 ProviderInvoker 暴露为路由适配器的直连叶子：
// 只执行内部方法，绝不回到 BusinessCallerAdapter，从接线层排除 adapter 自身递归。

type kernelProviderDirectCaller struct {
	inner *KernelProviderInvoker
}

func (c kernelProviderDirectCaller) InvokeDirect(ctx context.Context, req providerrouter.BusinessCallerRequest) (providerrouter.BusinessCallerResponse, error) {
	if c.inner == nil {
		return providerrouter.BusinessCallerResponse{}, fmt.Errorf("kernel: provider invoker is not configured")
	}
	response, err := c.inner.Invoke(ctx, ProviderInvokeRequest{
		Target:  req.Target,
		Action:  req.Action,
		Payload: req.Payload,
	})
	if err != nil {
		return providerrouter.BusinessCallerResponse{}, err
	}
	return providerrouter.BusinessCallerResponse{
		Success: response.Success,
		Result:  response.Result,
	}, nil
}

// routedProviderInvokerBridge 实现 host_api.ProviderInvoker，把 host.provider.invoke
// 的真实业务直接调用接入 ProviderRouter：可替代服务走路由并按 generation 切换，
// 未声明服务仍由内核内部方法直接执行。

type routedProviderInvokerBridge struct {
	adaptor *providerrouter.BusinessCallerAdapter
}

func (b routedProviderInvokerBridge) Invoke(ctx context.Context, req ProviderInvokeRequest) (ProviderInvokeResponse, error) {
	if b.adaptor == nil {
		return ProviderInvokeResponse{Success: false}, fmt.Errorf("kernel: provider business caller adapter is not configured")
	}
	response, err := b.adaptor.Invoke(ctx, providerrouter.BusinessCallerRequest{
		Target:  req.Target,
		Action:  req.Action,
		Payload: req.Payload,
	})
	if err != nil {
		return ProviderInvokeResponse{Success: false}, err
	}
	return ProviderInvokeResponse{
		Success: response.Success,
		Result:  response.Result,
	}, nil
}

type kernelProviderTrustResolver struct {
	registry *capability.ProviderRegistry
}

func (r kernelProviderTrustResolver) TrustOf(providerID string) plugincontract.TrustLevel {
	trimmed := strings.TrimSpace(providerID)
	if trimmed == "" {
		return plugincontract.TrustUntrusted
	}
	if strings.HasPrefix(trimmed, "builtin.") {
		return plugincontract.TrustSystem
	}
	if r.registry == nil {
		return plugincontract.TrustUntrusted
	}
	def, ok := r.registry.GetByID(capability.ProviderID(trimmed))
	if !ok || def == nil {
		return plugincontract.TrustUntrusted
	}
	if def.Kind == capability.ProviderKindBuiltin || def.Kind == capability.ProviderKindInternal {
		return plugincontract.TrustSystem
	}
	if len(def.Metadata) > 0 {
		if raw, exists := def.Metadata["trustLevel"].(string); exists {
			level := plugincontract.TrustLevel(strings.TrimSpace(raw))
			if level.Valid() {
				return level
			}
		}
	}
	return plugincontract.TrustUntrusted
}

// kernelRuntimeHealthProber 是路由真实宿主健康门依赖的监督器能力；
// *runtime_supervisor.DefaultSupervisor 满足它。

func newKernelProviderRouterHealth(
	supervisor kernelRuntimeHealthProber,
	registry *capability.ProviderRegistry,
	prober capability.RuntimeHealthProber,
	instRepo domain.InstallationRepository,
) *kernelProviderRouterHealth {
	return &kernelProviderRouterHealth{
		supervisor: supervisor,
		registry:   registry,
		prober:     prober,
		instRepo:   instRepo,
	}
}

func (h *kernelProviderRouterHealth) Healthy(providerID string, module plugincontract.ModuleRef) bool {
	if h == nil {
		return true
	}
	pluginID := strings.TrimSpace(module.PluginID)
	moduleID := strings.TrimSpace(module.ModuleID)
	if h.registry != nil && pluginID != "" && moduleID != "" {
		defs := h.registry.ListByExtension(pluginID)
		matched := make([]capability.CapabilityProviderDefinition, 0, len(defs))
		for _, def := range defs {
			if def != nil && strings.TrimSpace(def.ModuleID) == moduleID {
				matched = append(matched, *def)
			}
		}
		if len(matched) > 0 {
			return h.healthMatched(providerID, matched)
		}
	}
	// 未映射到扩展能力定义的提供者（例如内置 core 服务占位）没有可验证证据，
	// 保持既有可用性；扩展插件若缺失定义则由激活/对账链路负责修复。
	return true
}

func (h *kernelProviderRouterHealth) healthMatched(providerID string, defs []capability.CapabilityProviderDefinition) bool {
	ctx := context.Background()
	anyHealthy := false
	for _, def := range defs {
		if !h.installedEnabled(def.ExtensionID) {
			continue
		}
		if h.prober != nil {
			status, ok := h.prober.ProbeRuntimeHealth(ctx, def.Runtime)
			if !ok || (status != capability.HealthReady && status != capability.HealthDegraded) {
				continue
			}
		}
		if h.supervisor != nil {
			hasSupervisorInstance := false
			supervisorHealthy := false
			for _, defID := range kernelSupervisorDefinitionIDs(def) {
				result := h.supervisor.Probe(ctx, defID)
				if result.Probed == 0 {
					continue
				}
				hasSupervisorInstance = true
				if result.Healthy {
					supervisorHealthy = true
					break
				}
			}
			if hasSupervisorInstance && !supervisorHealthy {
				continue
			}
		}
		anyHealthy = true
		break
	}
	return anyHealthy
}

func (h *kernelProviderRouterHealth) installedEnabled(extensionID string) bool {
	extensionID = strings.TrimSpace(extensionID)
	if extensionID == "" || h.instRepo == nil {
		return true
	}
	inst, err := h.instRepo.GetInstallation(context.Background(), domain.ExtensionID(extensionID))
	if err != nil {
		return false
	}
	return inst.InstallationState == domain.InstallationStateInstalled && inst.EnablementState == domain.EnablementEnabled
}

// kernelSupervisorDefinitionIDs 把能力层运行时类型映射回清单运行时类型，得到
// RuntimeSupervisor 真正使用的运行定义 ID。javascript/plugin_js 共享
// javascript 宿主；trusted_service/plugin_service 共享 service 宿主。

func kernelSupervisorDefinitionIDs(def capability.CapabilityProviderDefinition) []runtime_supervisor.DefinitionID {
	extensionID := strings.TrimSpace(def.ExtensionID)
	moduleID := strings.TrimSpace(def.ModuleID)
	if extensionID == "" || moduleID == "" {
		return nil
	}
	var types []domain.RuntimeType
	switch def.Runtime.RuntimeType {
	case capability.RuntimeTypeJavaScript, capability.RuntimeTypePluginJS:
		types = append(types, domain.RuntimeTypeJavaScript)
	case capability.RuntimeTypeWASM:
		types = append(types, domain.RuntimeTypeWASM)
	case capability.RuntimeTypeTrustedService, capability.RuntimeTypePluginService:
		types = append(types, domain.RuntimeTypeService)
	default:
		return nil
	}
	ids := make([]runtime_supervisor.DefinitionID, 0, len(types))
	for _, runtimeType := range types {
		ids = append(ids, runtime_supervisor.BuildRuntimeDefinitionID(extensionID, moduleID, runtimeType))
	}
	return ids
}

// kernelProviderHealthObserver 把真实探测结果增量同步到匹配扩展/模块的能力实例，
// 不重建定义、不影响其他 provider。

type kernelProviderHealthObserver struct {
	reconciler *capability.ExtensionProviderReconciler
}

func (o kernelProviderHealthObserver) RuntimeProbed(_ context.Context, result runtime_supervisor.ProbeResult) error {
	if o.reconciler == nil {
		return nil
	}
	seen := make(map[string]bool, len(result.Instances))
	for _, instance := range result.Instances {
		extensionID := strings.TrimSpace(instance.ExtensionID)
		moduleID := strings.TrimSpace(instance.ModuleID)
		if extensionID == "" || moduleID == "" {
			continue
		}
		key := extensionID + "\x1f" + moduleID
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := o.reconciler.ReconcileRuntimeHealth(extensionID, moduleID, kernelCapabilityHealthStatus(instance.Health)); err != nil {
			return fmt.Errorf("kernel: sync probed provider health for %s/%s: %w", extensionID, moduleID, err)
		}
	}
	return nil
}

// kernelActivationHealthBackfill 在按需激活成功后用真实探测结果回填 provider
// 实例健康。回填值只来自 Probe（真实宿主 Health），探测不健康时同步为
// unhealthy/degraded；同步失败原样记录，不影响已成功的激活。

type kernelActivationHealthBackfill struct {
	supervisor *runtime_supervisor.DefaultSupervisor
}

func (b kernelActivationHealthBackfill) RuntimeActivated(ctx context.Context, result runtime_supervisor.ReconcileResult) {
	if b.supervisor == nil || result.DefinitionID == "" {
		return
	}
	probeResult := b.supervisor.Probe(context.WithoutCancel(ctx), result.DefinitionID)
	if probeResult.SyncError != nil {
		log.Printf("[activation-health] %v", probeResult.SyncError)
	}
}

func kernelCapabilityHealthStatus(status runtime_supervisor.HealthStatus) capability.HealthStatus {
	switch status {
	case runtime_supervisor.HealthHealthy:
		return capability.HealthReady
	case runtime_supervisor.HealthDegraded:
		return capability.HealthDegraded
	case runtime_supervisor.HealthUnhealthy:
		return capability.HealthUnhealthy
	default:
		return capability.HealthUnknown
	}
}

type kernelProviderRouterHealth struct {
	supervisor kernelRuntimeHealthProber
	registry   *capability.ProviderRegistry
	prober     capability.RuntimeHealthProber
	instRepo   domain.InstallationRepository
}

type kernelRuntimeHealthProber interface {
	Probe(ctx context.Context, defID runtime_supervisor.DefinitionID) runtime_supervisor.ProbeResult
}

// kernelProviderRouterHealth 把服务图中的 provider/module 坐标解析为能力定义，
// 并以真实适配器健康、真实运行时探针（readiness/健康/熔断/稳定 generation）和
// 安装/启用状态共同判定可用性。注册记录只用于发现定义，不作为健康证据。
