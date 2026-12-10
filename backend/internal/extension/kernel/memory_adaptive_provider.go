package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type AdaptiveMemorySearchFunc func(ctx context.Context, query json.RawMessage) (json.RawMessage, error)

type AdaptiveMemoryProvider struct {
	mu                sync.RWMutex
	router            *providerrouter.Router
	providers         map[string]AdaptiveMemorySearchFunc
	preferredProvider string
	serviceID         string
}

func NewAdaptiveMemoryProvider(coreSearch AdaptiveMemorySearchFunc) (*AdaptiveMemoryProvider, error) {
	if coreSearch == nil {
		return nil, fmt.Errorf("memory adaptive: core fallback search function is required")
	}
	serviceID := "memory.search"
	coreProviderID := plugincontract.CoreProviderPluginID + "/" + plugincontract.CoreProviderModuleID + "/memory.search"
	amp := &AdaptiveMemoryProvider{
		providers: map[string]AdaptiveMemorySearchFunc{
			coreProviderID: coreSearch,
		},
		serviceID: serviceID,
	}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			amp.mu.RLock()
			defer amp.mu.RUnlock()
			descriptors := make([]plugincontract.ServiceDescriptor, 0, len(amp.providers))
			for id := range amp.providers {
				placement := plugincontract.ServicePlacementHybrid
				priority := 80
				mod := plugincontract.ModuleRef{PluginID: id, ModuleID: "memory"}
				if id == coreProviderID {
					placement = plugincontract.ServicePlacementCore
					priority = 20
					mod = plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID}
				}
				descriptors = append(descriptors, plugincontract.ServiceDescriptor{
					ServiceID:    serviceID,
					ProviderID:   id,
					Module:       mod,
					Version:      "1.0.0",
					ContractHash: "sha256:memory-search-v1",
					Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:    placement,
					Priority:     priority,
				})
			}
			return plugincontract.ServiceGraphRequest{Providers: descriptors}, nil
		},
		Invoker: amp,
		Trust: providerrouter.TrustFunc(func(providerID string) plugincontract.TrustLevel {
			if providerID == coreProviderID {
				return plugincontract.TrustSystem
			}
			return plugincontract.TrustVerified
		}),
		PreferredProviderFn: func(_ context.Context, _, _ string) string {
			amp.mu.RLock()
			defer amp.mu.RUnlock()
			return amp.preferredProvider
		},
		// 只读声明只能来自可信装配：本 provider 注册的表面向搜索函数
		// （AdaptiveMemorySearchFunc），服务契约为 sha256:memory-search-v1。
		// 调用方传入的 DispatchRequest.ReadOnly 不能单独作为依据。
		ReadOnlyOf: func(_ context.Context, requestedServiceID string) bool {
			return strings.TrimSpace(requestedServiceID) == amp.serviceID
		},
	})
	if err != nil {
		return nil, err
	}
	amp.router = router
	return amp, nil
}

func (a *AdaptiveMemoryProvider) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	a.mu.RLock()
	fn := a.providers[req.ProviderID]
	a.mu.RUnlock()
	if fn == nil {
		return providerrouter.InvokeResult{}, fmt.Errorf("%w: memory provider %q not registered", providerrouter.ErrUnavailable, req.ProviderID)
	}
	out, err := fn(ctx, req.Input)
	if err != nil {
		return providerrouter.InvokeResult{}, err
	}
	return providerrouter.InvokeResult{Output: out}, nil
}

func (a *AdaptiveMemoryProvider) RegisterPluginProvider(providerID string, fn AdaptiveMemorySearchFunc) uint64 {
	a.mu.Lock()
	a.providers[strings.TrimSpace(providerID)] = fn
	a.mu.Unlock()
	return a.router.InvalidateGeneration()
}

func (a *AdaptiveMemoryProvider) SetPreferredProvider(providerID string) uint64 {
	a.mu.Lock()
	a.preferredProvider = strings.TrimSpace(providerID)
	a.mu.Unlock()
	return a.router.InvalidateGeneration()
}

func (a *AdaptiveMemoryProvider) CurrentGeneration() uint64 {
	return a.router.CurrentGeneration()
}

func (a *AdaptiveMemoryProvider) Search(ctx context.Context, scopeKey string, input json.RawMessage) (providerrouter.DispatchResult, error) {
	invID := "mem-" + uuid.NewString()[:12]
	return a.router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      a.serviceID,
		ContractHash:   "sha256:memory-search-v1",
		ScopeKey:       scopeKey,
		InvocationID:   invID,
		IdempotencyKey: invID,
		ApprovalToken:  "adaptive-memory-approved",
		ReadOnly:       true,
		Input:          input,
	})
}
