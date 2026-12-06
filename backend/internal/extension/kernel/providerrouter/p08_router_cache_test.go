package providerrouter

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func TestRouterGraphCacheHitsAndInvalidatesOnCatalogOrGenerationChange(t *testing.T) {
	ctx := context.Background()
	catalog := plugincontract.NewServiceCatalog()
	err := catalog.Replace(plugincontract.CatalogModule{
		Module:  plugincontract.ModuleRef{PluginID: "plugin.alpha", ModuleID: "main"},
		Enabled: true,
		Services: plugincontract.ServiceDeclaration{
			Provides: []plugincontract.ServiceOffer{
				{
					ServiceID:    "memory.search",
					Version:      "1.0.0",
					ContractHash: "hash-v1",
					Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:    plugincontract.ServicePlacementCore,
					Priority:     10,
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var graphLoads atomic.Int64
	router, err := NewRouter(RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			graphLoads.Add(1)
			return catalog.GraphRequest(), nil
		},
		GraphRevision: func(context.Context) uint64 {
			return catalog.Revision()
		},
		Trust: TrustFunc(func(string) plugincontract.TrustLevel {
			return plugincontract.TrustVerified
		}),
		Invoker: p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			return InvokeResult{Output: json.RawMessage(`{"provider":"` + req.ProviderID + `"}`)}, nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 5; i++ {
		res, err := router.Dispatch(ctx, DispatchRequest{
			ServiceID:      "memory.search",
			ContractHash:   "hash-v1",
			ScopeKey:       "space:core",
			IdempotencyKey: "k-hit-" + string(rune('a'+i)),
			InvocationID:   "inv-hit-" + string(rune('a'+i)),
		})
		if err != nil || res.ProviderID != "plugin.alpha/main/memory.search" {
			t.Fatalf("dispatch %d: res=%+v err=%v", i, res, err)
		}
	}
	stats := router.CacheStats()
	if graphLoads.Load() != 1 || stats.GraphMisses != 1 || stats.GraphHits != 4 {
		t.Fatalf("expected 1 miss and 4 hits, loads=%d stats=%+v", graphLoads.Load(), stats)
	}

	if err := catalog.Replace(plugincontract.CatalogModule{
		Module:  plugincontract.ModuleRef{PluginID: "plugin.beta", ModuleID: "main"},
		Enabled: true,
		Services: plugincontract.ServiceDeclaration{
			Provides: []plugincontract.ServiceOffer{
				{
					ServiceID:    "memory.search",
					Version:      "1.0.0",
					ContractHash: "hash-v1",
					Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:    plugincontract.ServicePlacementCore,
					Priority:     20,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	res, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   "hash-v1",
		ScopeKey:       "space:core",
		IdempotencyKey: "k-new-binding",
		InvocationID:   "inv-new-binding",
	})
	if err != nil || res.ProviderID != "plugin.beta/main/memory.search" {
		t.Fatalf("expected updated binding after catalog change: res=%+v err=%v", res, err)
	}
	stats = router.CacheStats()
	if graphLoads.Load() != 2 || stats.GraphMisses != 2 {
		t.Fatalf("expected cache reload after catalog revision change, loads=%d stats=%+v", graphLoads.Load(), stats)
	}

	router.InvalidateGeneration()
	if _, err := router.Dispatch(ctx, DispatchRequest{
		ServiceID:      "memory.search",
		ContractHash:   "hash-v1",
		ScopeKey:       "space:core",
		IdempotencyKey: "k-gen-inv",
		InvocationID:   "inv-gen-inv",
	}); err != nil {
		t.Fatal(err)
	}
	if graphLoads.Load() != 3 {
		t.Fatalf("expected cache reload after InvalidateGeneration, loads=%d", graphLoads.Load())
	}
}
