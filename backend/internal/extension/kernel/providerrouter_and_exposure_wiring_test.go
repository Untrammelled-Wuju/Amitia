package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

func TestKernelProviderRouterDurableReceiptsAndTrust(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "kernel-router.db")
	store, err := sqlite.NewStore(dbPath)
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	db := store.DB()
	defer func() { _ = store.Close() }()

	receipts, err := providerrouter.NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("new sqlite receipt store: %v", err)
	}

	reg := capability.NewProviderRegistry()
	if err := reg.RegisterDefinition(capability.CapabilityProviderDefinition{
		ID:           "builtin.memory.search",
		CapabilityID: "memory.search",
		Kind:         capability.ProviderKindBuiltin,
		Placement:    capability.ProviderPlacementCore,
		Runtime:      capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeBuiltin, HandlerName: "memory.search"},
	}); err != nil {
		t.Fatalf("register builtin provider: %v", err)
	}
	if err := reg.RegisterDefinition(capability.CapabilityProviderDefinition{
		ID:           "plugin.untrusted.search",
		CapabilityID: "memory.search",
		Kind:         capability.ProviderKindExtension,
		Placement:    capability.ProviderPlacementCore,
		ExtensionID:  "com.third/search",
		ModuleID:     "search",
		Runtime:      capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeJavaScript, HandlerName: "search"},
	}); err != nil {
		t.Fatalf("register untrusted provider: %v", err)
	}

	trust := kernelProviderTrustResolver{registry: reg}
	if got := trust.TrustOf("builtin.memory.search"); got != plugincontract.TrustSystem {
		t.Fatalf("expected builtin TrustSystem, got %s", got)
	}
	if got := trust.TrustOf("plugin.untrusted.search"); got != plugincontract.TrustUntrusted {
		t.Fatalf("expected plugin TrustUntrusted, got %s", got)
	}

	calls := 0
	invoker := providerInvokerFunc(func(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
		calls++
		return providerrouter.InvokeResult{
			Output:  json.RawMessage(`{"hits":1}`),
			Receipt: json.RawMessage(`{"ok":true}`),
		}, nil
	})

	blockedRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph: plugincontract.ServiceGraphRequest{
			Providers: []plugincontract.ServiceDescriptor{
				{
					ProviderID: "builtin.memory.search",
					Module:     plugincontract.ModuleRef{PluginID: "builtin.core", ModuleID: "core"},
					ServiceID:  "memory.search",
					Version:    "1.0.0",
					Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:  plugincontract.ServicePlacementCore,
					Priority:   10,
				},
				{
					ProviderID: "plugin.untrusted.search",
					Module:     plugincontract.ModuleRef{PluginID: "com.third/search", ModuleID: "search"},
					ServiceID:  "memory.search",
					Version:    "1.0.0",
					Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:  plugincontract.ServicePlacementCore,
					Priority:   99,
				},
			},
		},
		Invoker:  invoker,
		Receipts: receipts,
		Trust:    trust,
	})
	if err != nil {
		t.Fatalf("new blocked router: %v", err)
	}
	_, err = blockedRouter.Dispatch(context.Background(), providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ScopeKey:       "space-1",
		InvocationID:   "inv-trust-1",
		IdempotencyKey: "idem-trust-1",
		Input:          json.RawMessage(`{"q":"hello"}`),
	})
	if !errors.Is(err, providerrouter.ErrTrustOrder) {
		t.Fatalf("expected ErrTrustOrder when untrusted overrides builtin, got %v", err)
	}
	if calls != 0 {
		t.Fatalf("expected 0 invoker calls on trust rejection, got %d", calls)
	}

	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph: plugincontract.ServiceGraphRequest{
			Providers: []plugincontract.ServiceDescriptor{
				{
					ProviderID: "builtin.memory.search",
					Module:     plugincontract.ModuleRef{PluginID: "builtin.core", ModuleID: "core"},
					ServiceID:  "memory.search",
					Version:    "1.0.0",
					Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:  plugincontract.ServicePlacementCore,
					Priority:   50,
				},
			},
		},
		Invoker:  invoker,
		Receipts: receipts,
		Trust:    trust,
	})
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	first, err := router.Dispatch(context.Background(), providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ScopeKey:       "space-1",
		InvocationID:   "inv-ok-1",
		IdempotencyKey: "idem-ok-1",
		Input:          json.RawMessage(`{"q":"hello"}`),
	})
	if err != nil {
		t.Fatalf("dispatch failed: %v", err)
	}
	if _, err := router.Verify(context.Background(), providerrouter.VerifyRequest{
		ScopeKey:       first.Receipt.ScopeKey,
		IdempotencyKey: first.Receipt.IdempotencyKey,
		Attempt:        first.Receipt.Attempt,
		Evidence:       json.RawMessage(`{"verified":true}`),
	}); err != nil {
		t.Fatalf("verify receipt failed: %v", err)
	}

	reopenedReceipts, err := providerrouter.NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("reopen sqlite receipt store: %v", err)
	}
	reopenedRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph: plugincontract.ServiceGraphRequest{
			Providers: []plugincontract.ServiceDescriptor{
				{
					ProviderID: "builtin.memory.search",
					Module:     plugincontract.ModuleRef{PluginID: "builtin.core", ModuleID: "core"},
					ServiceID:  "memory.search",
					Version:    "1.0.0",
					Scopes:     []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
					Placement:  plugincontract.ServicePlacementCore,
					Priority:   50,
				},
			},
		},
		Invoker:  invoker,
		Receipts: reopenedReceipts,
		Trust:    trust,
	})
	if err != nil {
		t.Fatalf("new reopened router: %v", err)
	}
	replay, err := reopenedRouter.Dispatch(context.Background(), providerrouter.DispatchRequest{
		ServiceID:      "memory.search",
		ScopeKey:       "space-1",
		InvocationID:   "inv-ok-1",
		IdempotencyKey: "idem-ok-1",
		Input:          json.RawMessage(`{"q":"hello"}`),
	})
	if err != nil {
		t.Fatalf("replay after reopen failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected verified receipt replay with 1 total invocation, got %d", calls)
	}
	if string(replay.Output) != `{"hits":1}` {
		t.Fatalf("unexpected replay output %s", string(replay.Output))
	}
}

type providerInvokerFunc func(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error)

func (f providerInvokerFunc) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	return f(ctx, req)
}

func TestToolFacadeModelToolsForTaskBoundsLargeCatalog(t *testing.T) {
	ctx := context.Background()
	reg := capability.NewToolRegistry()
	for i := 0; i < 120; i++ {
		name := fmt.Sprintf("tool_misc_%03d", i)
		desc := fmt.Sprintf("Miscellaneous utility tool %d", i)
		if i == 77 {
			name = "search_memory_records"
			desc = "Search and query memory documents in the workspace"
		}
		if err := reg.Register(ctx, capability.ToolDefinition{
			ID:           fmt.Sprintf("cap.misc.%03d", i),
			ModelName:    name,
			Source:       capability.ToolSourceBuiltin,
			Name:         name,
			Description:  desc,
			Enabled:      true,
			InputSchema:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`),
			CapabilityID: capability.CapabilityID(fmt.Sprintf("cap.misc.%03d", i)),
		}); err != nil {
			t.Fatalf("register tool %d: %v", i, err)
		}
	}

	facade := NewToolFacade(reg, nil)
	all, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "", 0, 0)
	if err != nil {
		t.Fatalf("ModelToolsForTask empty query: %v", err)
	}
	if len(all) != 120 {
		t.Fatalf("expected all 120 tools on empty query, got %d", len(all))
	}

	bounded, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "搜索记忆 query memory", 0, 0)
	if err != nil {
		t.Fatalf("ModelToolsForTask query: %v", err)
	}
	if len(bounded) == 0 || len(bounded) > 12 {
		t.Fatalf("expected bounded Top-K <= 12 tools for 120-tool catalog, got %d", len(bounded))
	}
	found := false
	for _, item := range bounded {
		if item.Function.Name == "search_memory_records" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected search_memory_records in bounded Top-K results, got %+v", bounded)
	}
}
