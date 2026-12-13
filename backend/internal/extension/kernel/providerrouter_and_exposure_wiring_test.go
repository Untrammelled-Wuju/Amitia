package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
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
		TrustedReceiptQuery: providerrouter.TrustedReceiptQuery(func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) {
			return providerrouter.ReceiptVerdictApplied, nil, nil
		}),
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
		TrustedReceiptQuery: providerrouter.TrustedReceiptQuery(func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) {
			return providerrouter.ReceiptVerdictApplied, nil, nil
		}),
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
	empty, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "", 0, 0)
	if err != nil {
		t.Fatalf("ModelToolsForTask empty query: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty query must not inject the catalog, got %d tools", len(empty))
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

func TestToolFacadeDoesNotExposeToolMadeInternalAfterIndexSnapshot(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	definition := capability.ToolDefinition{ID: "cap.private", Name: "private", ModelName: "private", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"routes": []string{"private-route"}}}
	if err := registry.Register(ctx, definition); err != nil {
		t.Fatal(err)
	}
	facade := NewToolFacade(registry, nil)
	definition.Internal = true
	if err := registry.Replace(ctx, definition); err != nil {
		t.Fatal(err)
	}
	items, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "private-route", 1000, 5)
	if err != nil || len(items) != 0 {
		t.Fatalf("stale exact index must not expose internal tool: %+v %v", items, err)
	}
}

func TestToolFacadeDiscoversExactRouteRegisteredAfterStartup(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	facade := NewToolFacade(registry, nil)
	definition := capability.ToolDefinition{ID: "cap.late", Name: "late_tool", ModelName: "late_tool", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"routes": []string{"late-route"}}}
	if err := registry.Register(ctx, definition); err != nil {
		t.Fatal(err)
	}
	before := facade.exactRouteIndex.Hits()
	items, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "late-route", 1000, 5)
	if err != nil || len(items) != 1 || items[0].Function.Name != "late_tool" || facade.exactRouteIndex.Hits() != before+1 {
		t.Fatalf("new exact route must be discovered without refresh: %+v %v", items, err)
	}
	if err := registry.SetEnabled(ctx, definition.ID, false); err != nil {
		t.Fatal(err)
	}
	items, err = facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "late-route", 1000, 5)
	if err != nil || len(items) != 0 {
		t.Fatalf("disabled exact route must not be exposed: %+v %v", items, err)
	}
}

func TestToolFacadeLoadsCurrentSchemaAfterLifecycleChanges(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	facade := NewToolFacade(registry, nil)
	definition := capability.ToolDefinition{ID: "cap.dynamic", Name: "dynamic", ModelName: "dynamic", Enabled: true, InputSchema: json.RawMessage(`{"type":"object","properties":{"first":{"type":"string"}}}`), Metadata: map[string]any{"routes": []string{"dynamic-route"}}}
	if err := registry.Register(ctx, definition); err != nil {
		t.Fatal(err)
	}
	get := func() string {
		t.Helper()
		built, err := facade.BuildAgentContext(ctx, InvocationScope{SpaceID: "space-1"}, "dynamic-route", 1024, 1, true)
		if err != nil || len(built.Tools) != 1 {
			t.Fatalf("load current schema: %+v %v", built, err)
		}
		return string(built.Tools[0].InputSchema)
	}
	if got := get(); got != string(definition.InputSchema) {
		t.Fatalf("new tool schema: %s", got)
	}
	definition.InputSchema = json.RawMessage(`{"type":"object","properties":{"second":{"type":"number"}}}`)
	if err := registry.Replace(ctx, definition); err != nil {
		t.Fatal(err)
	}
	if got := get(); got != string(definition.InputSchema) {
		t.Fatalf("replaced tool schema: %s", got)
	}
	if err := registry.SetEnabled(ctx, definition.ID, false); err != nil {
		t.Fatal(err)
	}
	built, err := facade.BuildAgentContext(ctx, InvocationScope{SpaceID: "space-1"}, "dynamic-route", 1024, 1, true)
	if err != nil || len(built.Tools) != 0 {
		t.Fatalf("disabled tool must not expose schema: %+v %v", built, err)
	}
}

func TestToolFacadeModelToolsUseSelectedBudgetedSchema(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	facade := NewToolFacade(registry, nil)
	schema := fmt.Sprintf(`{"type":"object","properties":{"must":{"type":"string"},"optional":{"type":"string","description":%q}},"required":["must"]}`, strings.Repeat("x", 1000))
	definition := capability.ToolDefinition{ID: "cap.budgeted", Name: "budgeted", ModelName: "budgeted", Enabled: true, InputSchema: json.RawMessage(schema), Metadata: map[string]any{"routes": []string{"budgeted-route"}}}
	if err := registry.Register(ctx, definition); err != nil {
		t.Fatal(err)
	}
	before := facade.schemaStore.Reads()
	items, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "budgeted-route", 100, 1)
	if err != nil || len(items) != 1 || facade.schemaStore.Reads() != before+1 {
		t.Fatalf("selected schema must be loaded once: %+v %v", items, err)
	}
	params := items[0].Function.Parameters
	if _, ok := params.Properties["must"]; !ok || len(params.Required) != 1 || params.Required[0] != "must" {
		t.Fatalf("required input must remain: %+v", params)
	}
	if _, ok := params.Properties["optional"]; ok {
		t.Fatalf("optional input must be trimmed to fit budget: %+v", params)
	}
}

func TestToolFacadeExplicitDiscoveryCanExpandAndPage(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	for index := 0; index < 80; index++ {
		name := fmt.Sprintf("widget_%03d", index)
		definition := capability.ToolDefinition{ID: "cap." + name, Name: name, ModelName: name, Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"widget"}}}
		if err := registry.Register(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}
	facade := NewToolFacade(registry, nil)
	seen := make(map[string]bool)
	cursor := ""
	for {
		page, err := facade.DiscoverAgentContext(ctx, InvocationScope{SpaceID: "space-1"}, "widget", 32768, 12, 128, cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Tools {
			if seen[item.Name] {
				t.Fatalf("duplicate discovery result %s", item.Name)
			}
			seen[item.Name] = true
		}
		if !page.HasMore {
			break
		}
		cursor = page.Cursor
	}
	if len(seen) != 80 {
		t.Fatalf("explicit discovery returned %d tools, want 80", len(seen))
	}
}

func TestToolFacadeCandidateEvaluationUsesProductionSelector(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	for _, definition := range []capability.ToolDefinition{
		{ID: "tool-document", Name: "document_memory", ModelName: "document_memory", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"memory"}, "domains": []string{"document"}}},
		{ID: "tool-code", Name: "code_lookup", ModelName: "code_lookup", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"code"}, "domains": []string{"code"}}},
		{ID: "tool-disabled", Name: "disabled_code", ModelName: "disabled_code", Enabled: false, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"code"}, "domains": []string{"code"}}},
	} {
		if err := registry.Register(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}
	facade := NewToolFacade(registry, nil)
	policy := facade.RankingPolicy()
	if err := policy.RegisterCandidate(ctx, "candidate-code", capability.RankingWeights{Domain: 1}, nil); err != nil {
		t.Fatal(err)
	}
	result, err := facade.EvaluateRankingCandidate(ctx, InvocationScope{SpaceID: "space-1"}, "code memory", "candidate-code", 10)
	if err != nil || len(result.Selected) != 2 || result.Selected[0].Tool.ID != "tool-code" || result.Claimed("tool-disabled") {
		t.Fatalf("candidate evaluation did not use filtered production selection: %+v %v", result, err)
	}
	if policy.Version() != capability.RankingVersionLexical || policy.Rankings() != 0 {
		t.Fatalf("evaluation changed production policy: %+v rankings=%d", policy.Snapshot(), policy.Rankings())
	}
}

func TestToolFacadeProductionSelectionUsesRankingPolicy(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	for _, definition := range []capability.ToolDefinition{
		{ID: "tool-search", Name: "memory_search", ModelName: "memory_search", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"memory"}}},
		{ID: "tool-other", Name: "memory_note", ModelName: "memory_note", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`), Metadata: map[string]any{"keywords": []string{"note"}}},
	} {
		if err := registry.Register(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}
	facade := NewToolFacade(registry, nil)
	policy := facade.RankingPolicy()
	if policy == nil || policy.Snapshot().Version != capability.RankingVersionLexical || policy.Snapshot().Digest == "" {
		t.Fatalf("production ranking snapshot unavailable: %+v", policy)
	}
	before := policy.Rankings()
	items, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "search memory", 1024, 2)
	if err != nil || len(items) == 0 || items[0].Function.Name != "memory_search" || policy.Rankings() != before+1 {
		t.Fatalf("production selection did not use ranking policy: %+v %v", items, err)
	}
	if err := registry.SetEnabled(ctx, "tool-search", false); err != nil {
		t.Fatal(err)
	}
	items, err = facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "search memory", 1024, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Function.Name == "memory_search" {
			t.Fatal("disabled tool passed production ranking filter")
		}
	}
}
