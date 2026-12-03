package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func TestP07AdaptiveMemoryProviderSwitchingFallbackAndGeneration(t *testing.T) {
	ctx := context.Background()
	amp, err := NewAdaptiveMemoryProvider(func(_ context.Context, query json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"source":"core","items":["fact-1"]}`), nil
	})
	if err != nil {
		t.Fatalf("NewAdaptiveMemoryProvider failed: %v", err)
	}

	coreRes, err := amp.Search(ctx, "space-1", json.RawMessage(`{"q":"hello"}`))
	if err != nil || string(coreRes.Output) != `{"source":"core","items":["fact-1"]}` {
		t.Fatalf("expected core baseline search, got %+v err=%v", coreRes, err)
	}

	genBefore := amp.CurrentGeneration()
	pluginBroken := false
	genAfter := amp.RegisterPluginProvider("plugin.mem.vector", func(_ context.Context, query json.RawMessage) (json.RawMessage, error) {
		if pluginBroken {
			return nil, errors.New("qdrant vector plugin unavailable")
		}
		return json.RawMessage(`{"source":"plugin.mem.vector","items":["vec-1"]}`), nil
	})
	if genAfter <= genBefore {
		t.Fatalf("expected generation increment on hot-swap %d -> %d", genBefore, genAfter)
	}

	pluginRes, err := amp.Search(ctx, "space-1", json.RawMessage(`{"q":"hello"}`))
	if err != nil || pluginRes.ProviderID != "plugin.mem.vector" {
		t.Fatalf("expected switched plugin provider, got %+v err=%v", pluginRes, err)
	}

	pluginBroken = true
	fbRes, err := amp.Search(ctx, "space-1", json.RawMessage(`{"q":"hello"}`))
	if err != nil || !fbRes.Fallback || !json.Valid(fbRes.Output) {
		t.Fatalf("expected read-only core fallback on plugin failure, got %+v err=%v", fbRes, err)
	}

	amp.SetPreferredProvider("builtin.core/core/memory.search")
	prefRes, err := amp.Search(ctx, "space-1", json.RawMessage(`{"q":"hello"}`))
	if err != nil || prefRes.ProviderID != "builtin.core/core/memory.search" {
		t.Fatalf("expected user preferred core provider, got %+v err=%v", prefRes, err)
	}
}

func TestP08ToolFacadeWiresDescriptorIndexExactRouteAndRefresh(t *testing.T) {
	ctx := context.Background()
	reg := capability.NewToolRegistry()
	defs := make([]capability.ToolDefinition, 0, 250)
	for i := 0; i < 250; i++ {
		defs = append(defs, capability.ToolDefinition{
			ID:               fmt.Sprintf("plugin.t%04d", i),
			Name:             fmt.Sprintf("tool_%04d", i),
			ModelName:        fmt.Sprintf("tool_%04d", i),
			Description:      fmt.Sprintf("Lookup domain data %04d", i),
			Enabled:     true,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
		})
	}
	if err := reg.BatchRegister(ctx, defs); err != nil {
		t.Fatalf("BatchRegister failed: %v", err)
	}

	facade := NewToolFacade(reg, nil)
	if facade.schemaStore == nil || facade.descriptorIndex == nil || facade.exactRouteIndex == nil {
		t.Fatal("expected NewToolFacade to wire SchemaStore, DescriptorIndex and ExactRouteIndex")
	}
	tools, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "tool_0123", 4000, 5)
	if err != nil || len(tools) == 0 || len(tools) > 5 {
		t.Fatalf("expected <=5 bounded tools for query tool_0123, got %d err=%v", len(tools), err)
	}
	foundExact := false
	for _, item := range tools {
		if item.Function.Name == "tool_0123" {
			foundExact = true
			break
		}
	}
	if !foundExact {
		t.Fatalf("expected tool_0123 inside bounded selection, got %+v", tools)
	}

	if err := reg.Register(ctx, capability.ToolDefinition{
		ID:          "plugin.fresh",
		Name:        "fresh_added_tool",
		ModelName:   "fresh_added_tool",
		Description: "Newly hot-swapped tool",
		Enabled:     true,
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}); err != nil {
		t.Fatalf("register fresh tool failed: %v", err)
	}
	if err := facade.RefreshSchemaIndex(ctx); err != nil {
		t.Fatalf("RefreshSchemaIndex failed: %v", err)
	}
	freshTools, err := facade.ModelToolsForTask(ctx, InvocationScope{SpaceID: "space-1"}, "fresh_added_tool", 4000, 5)
	if err != nil || len(freshTools) == 0 {
		t.Fatalf("expected fresh_added_tool discoverable after RefreshSchemaIndex, got %+v err=%v", freshTools, err)
	}
	foundFresh := false
	for _, item := range freshTools {
		if item.Function.Name == "fresh_added_tool" {
			foundFresh = true
			break
		}
	}
	if !foundFresh {
		t.Fatalf("expected fresh_added_tool inside bounded selection after refresh, got %+v", freshTools)
	}
}
