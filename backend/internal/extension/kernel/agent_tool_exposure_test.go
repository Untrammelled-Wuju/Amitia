package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func TestAgentModelToolsNeverExposeInternalKernelTool(t *testing.T) {
	definitions := []capability.ToolDefinition{
		{ID: "internal-tool", ModelName: "kernel_internal", Internal: true, Enabled: true, InputSchema: []byte(`{"type":"object","properties":{}}`)},
		{ID: "public-tool", ModelName: "kernel_public", Enabled: true, InputSchema: []byte(`{"type":"object","properties":{}}`)},
	}
	visible := buildModelToolsFromDefinitions(definitions, InvocationScope{})
	if len(visible) != 1 || visible[0].Function.Name != "kernel_public" {
		t.Fatalf("internal kernel tools must never be exposed to a model, got %#v", visible)
	}
}

func enumTestSkill(extensionID, name, keyword string, priority int) agent_skill.AgentSkillDefinition {
	return agent_skill.AgentSkillDefinition{
		ID:          "skill-" + name,
		ExtensionID: extensionID,
		Name:        name,
		Description: "skill " + name,
		Enabled:     true,
		Activation: agent_skill.ActivationRule{
			Mode:     agent_skill.ActivationManual,
			Keywords: []string{keyword},
			Priority: priority,
		},
	}
}

func enumTestFacade(t *testing.T, items ...agent_skill.AgentSkillDefinition) *ToolFacade {
	t.Helper()
	catalog := agent_skill.NewAgentSkillCatalog()
	for _, item := range items {
		if err := catalog.Register(item); err != nil {
			t.Fatalf("register %s: %v", item.Name, err)
		}
	}
	facade := NewToolFacade(capability.NewToolRegistry(), nil)
	facade.SetAgentSkillRuntime(NewAgentSkillRuntime(catalog, nil, ""))
	return facade
}

func activateSkillTool(t *testing.T, facade *ToolFacade, scope InvocationScope, query string) tool.Tool {
	t.Helper()
	built := facade.modelToolsFromOrderedKernelDefsWithBudget(context.Background(), scope, query, nil, 0, false)
	for _, item := range built {
		if item.Function.Name == ActivateSkillToolName {
			return item
		}
	}
	t.Fatalf("activate_skill missing from model tools: %#v", built)
	return tool.Tool{}
}

func TestActivateSkillEnumIsBoundedAndTaskRanked(t *testing.T) {
	items := make([]agent_skill.AgentSkillDefinition, 0, MaxActivateSkillEnumEntries+8)
	for i := 0; i < MaxActivateSkillEnumEntries+8; i++ {
		name := fmt.Sprintf("skill-%02d", i)
		keyword := "report"
		if i == 37 {
			keyword = "unrelated"
		}
		items = append(items, enumTestSkill("ext-"+name, name, keyword, i))
	}
	facade := enumTestFacade(t, items...)
	scope := InvocationScope{SpaceID: "space-enum"}

	built := activateSkillTool(t, facade, scope, "monthly report")
	prop, ok := built.Function.Parameters.Properties["name"]
	if !ok {
		t.Fatalf("activate_skill name property missing: %#v", built.Function.Parameters)
	}
	if len(prop.Enum) == 0 || len(prop.Enum) > MaxActivateSkillEnumEntries {
		t.Fatalf("enum size=%d want 1..%d", len(prop.Enum), MaxActivateSkillEnumEntries)
	}
	if prop.Enum[0] != "skill-39" {
		t.Fatalf("task keyword must outrank raw priority, got %#v", prop.Enum[:5])
	}
	for _, name := range prop.Enum {
		if name == "skill-37" {
			t.Fatalf("non-matching skill leaked into bounded enum: %#v", prop.Enum)
		}
	}
}

func TestActivateSkillExplicitActivationWorksBeyondEnum(t *testing.T) {
	items := make([]agent_skill.AgentSkillDefinition, 0, MaxActivateSkillEnumEntries+8)
	for i := 0; i < MaxActivateSkillEnumEntries+8; i++ {
		name := fmt.Sprintf("skill-%02d", i)
		items = append(items, enumTestSkill("ext-"+name, name, "report", i))
	}
	facade := enumTestFacade(t, items...)
	scope := InvocationScope{SpaceID: "space-enum"}

	built := activateSkillTool(t, facade, scope, "")
	prop := built.Function.Parameters.Properties["name"]
	listed := map[string]bool{}
	for _, name := range prop.Enum {
		listed[name] = true
	}
	if listed["skill-00"] {
		t.Fatalf("skill-00 should fall outside the %d-entry suggestion enum", MaxActivateSkillEnumEntries)
	}

	result, err := facade.handleActivateSkill(context.Background(), json.RawMessage(`{"name":"skill-00"}`), scope)
	if err != nil {
		t.Fatalf("explicit activation of unlisted skill: %v", err)
	}
	if result.Status != "SUCCESS" || result.Error != nil {
		t.Fatalf("explicit activation status=%s error=%+v", result.Status, result.Error)
	}
}
