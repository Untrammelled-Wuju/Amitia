package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func TestCapabilityDiscoverBuiltinToolAndSetEnabledIndexSync(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	if err := builtin.RegisterCapabilityDiscoverTool(ctx, registry); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 80; i++ {
		name := fmt.Sprintf("alpha_widget_%03d", i)
		if err := registry.Register(ctx, capability.ToolDefinition{
			ID:          "cap." + name,
			Name:        name,
			ModelName:   name,
			Description: "Alpha widget capability",
			Enabled:     true,
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`),
			Metadata:    map[string]any{"keywords": []string{"alpha_widget"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	facade := NewToolFacade(registry, nil)
	builtin.SetCapabilityDiscoveryRunner(facade)
	t.Cleanup(func() { builtin.SetCapabilityDiscoveryRunner(nil) })

	if err := registry.SetEnabled(ctx, "cap.alpha_widget_000", false); err != nil {
		t.Fatal(err)
	}
	for _, id := range registry.DescriptorIndex().SearchCandidates("alpha_widget_000", 64) {
		if id == "cap.alpha_widget_000" {
			t.Fatal("disabled tool remained in descriptor search index")
		}
	}
	if err := registry.SetEnabled(ctx, "cap.alpha_widget_000", true); err != nil {
		t.Fatal(err)
	}
	foundAfterEnable := false
	for _, id := range registry.DescriptorIndex().SearchCandidates("alpha_widget_000", 64) {
		if id == "cap.alpha_widget_000" {
			foundAfterEnable = true
			break
		}
	}
	if !foundAfterEnable {
		t.Fatal("re-enabled tool was not restored in descriptor search index")
	}

	first, err := facade.DiscoverCapabilitiesForModel(ctx, tool.ToolExecutionContext{SpaceID: "space-1"}, map[string]any{
		"query":           "alpha_widget",
		"limit":           5,
		"candidateBudget": 128,
		"tokenBudget":     4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if first["hasMore"] != true || first["nextCursor"] == "" {
		t.Fatalf("expected paginated discovery result, got %+v", first)
	}
	toolsPage, ok := first["tools"].([]map[string]any)
	if !ok || len(toolsPage) != 5 {
		t.Fatalf("expected 5 discovered tools, got %+v", first["tools"])
	}
	cursor, _ := first["nextCursor"].(string)
	second, err := facade.DiscoverCapabilitiesForModel(ctx, tool.ToolExecutionContext{SpaceID: "space-1"}, map[string]any{
		"query":           "alpha_widget",
		"limit":           5,
		"candidateBudget": 128,
		"tokenBudget":     4096,
		"cursor":          cursor,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondPage, ok := second["tools"].([]map[string]any)
	if !ok || len(secondPage) != 5 || secondPage[0]["name"] == toolsPage[0]["name"] {
		t.Fatalf("expected distinct second discovery page, got %+v", secondPage)
	}
}
