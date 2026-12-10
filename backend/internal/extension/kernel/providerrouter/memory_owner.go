package providerrouter

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

// 记忆图谱/时间线只读服务的契约哈希与核心占位 Provider 标识。
// Core 占位只用于服务图登记与健康可见性；真实默认路径由 business.Engine 内部实现保底。
const (
	MemoryGraphContractHash    = "sha256:memory-graph-v1"
	MemoryTimelineContractHash = "sha256:memory-timeline-v1"
)

// MemoryReadOnlyServiceIDs 返回 B05 记忆图谱/时间线两个只读服务的稳定 serviceId。
func MemoryReadOnlyServiceIDs() []string {
	return []string{business.MemoryGraphServiceID, business.MemoryTimelineServiceID}
}

// HasReplaceableProvider 报告服务在当前图快照下是否存在非内置（可替换）Provider。
// 与 Routable 的区别：仅含 Core 占位时返回 false，供 Owner 边界判断是否让业务
// 直接调用进入路由，避免 Core 占位被误当成可执行提供者。
func (r *Router) HasReplaceableProvider(ctx context.Context, serviceID string) bool {
	if r == nil {
		return false
	}
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" {
		return false
	}
	candidates, err := r.candidatesFor(ctx, serviceID, "")
	if err != nil {
		return false
	}
	for _, candidate := range candidates {
		if !isCoreProviderDescriptor(candidate) {
			return true
		}
	}
	return false
}

// RegisterMemoryCoreServices 把 memory.graph / memory.timeline 的 Core 占位登记到
// 共享服务目录，使 host.provider.invoke→BusinessCallerAdapter 能识别并派发这两个目标；
// 插件 Provider 仍以自身清单 offer 覆盖同名 serviceId，优先级高于 Core 占位。
func RegisterMemoryCoreServices(catalog *plugincontract.ServiceCatalog) error {
	if catalog == nil {
		return fmt.Errorf("providerrouter: 记忆 Core 服务登记需要 ServiceCatalog")
	}
	module := plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID}
	return catalog.Replace(plugincontract.CatalogModule{
		Module: module,
		Services: plugincontract.ServiceDeclaration{Provides: []plugincontract.ServiceOffer{
			{
				ServiceID:    business.MemoryGraphServiceID,
				Version:      plugincontract.CoreDescriptorVersion,
				ContractHash: MemoryGraphContractHash,
				Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
				Placement:    plugincontract.ServicePlacementCore,
				Priority:     10,
			},
			{
				ServiceID:    business.MemoryTimelineServiceID,
				Version:      plugincontract.CoreDescriptorVersion,
				ContractHash: MemoryTimelineContractHash,
				Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
				Placement:    plugincontract.ServicePlacementCore,
				Priority:     10,
			},
		}},
		Enabled: true,
	})
}

// MemoryOwnerDispatcher 把业务侧的只读记忆调用接到共享 ProviderRouter：
// 有可替换 Provider 时经 Router.Dispatch 选主并落地回执，否则返回
// business.ErrMemoryProviderUnavailable，由 Core Owner 走既有内部实现。
type MemoryOwnerDispatcher struct {
	router *Router
}

// NewMemoryOwnerDispatcher 构造记忆只读 Provider 派发器。
func NewMemoryOwnerDispatcher(router *Router) (*MemoryOwnerDispatcher, error) {
	if router == nil {
		return nil, fmt.Errorf("providerrouter: 记忆 Owner 派发器必须提供 Router")
	}
	return &MemoryOwnerDispatcher{router: router}, nil
}

// DispatchMemoryProvider 实现 business.MemoryProviderDispatcher。
// 只接受 memory.graph / memory.timeline；错误原样上抛，不吞 cause。
func (d *MemoryOwnerDispatcher) DispatchMemoryProvider(ctx context.Context, serviceID string, payload json.RawMessage) (business.MemoryProviderDispatchResult, error) {
	if d == nil || d.router == nil {
		return business.MemoryProviderDispatchResult{}, fmt.Errorf("%w: 记忆 Owner 派发器未初始化", business.ErrMemoryProviderUnavailable)
	}
	serviceID = strings.TrimSpace(serviceID)
	if serviceID != business.MemoryGraphServiceID && serviceID != business.MemoryTimelineServiceID {
		return business.MemoryProviderDispatchResult{}, fmt.Errorf("%w: 不支持的记忆服务 %q", business.ErrMemoryProviderUnavailable, serviceID)
	}
	if !d.router.HasReplaceableProvider(ctx, serviceID) {
		return business.MemoryProviderDispatchResult{}, business.ErrMemoryProviderUnavailable
	}
	invocationID := "mem-" + uuid.NewString()
	result, err := d.router.Dispatch(ctx, DispatchRequest{
		ServiceID:      serviceID,
		ScopeKey:       "global",
		InvocationID:   invocationID,
		IdempotencyKey: invocationID,
		ReadOnly:       true,
		Input:          payload,
	})
	if err != nil {
		return business.MemoryProviderDispatchResult{}, err
	}
	return business.MemoryProviderDispatchResult{ProviderID: result.ProviderID, Payload: result.Output}, nil
}
