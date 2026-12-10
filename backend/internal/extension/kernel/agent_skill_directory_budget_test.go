package kernel

import (
	"context"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
)

func TestSelectAgentSkillDirectoryBoundsEntriesAndBudget(t *testing.T) {
	items := make([]agent_skill.AgentSkillDefinition, 0, 20)
	for i := 0; i < 20; i++ {
		name := "skill-" + string(rune('a'+i))
		items = append(items, agent_skill.AgentSkillDefinition{
			Name:        name,
			Description: strings.Repeat("d", 80),
			Activation:  agent_skill.ActivationRule{Mode: agent_skill.ActivationAuto, Keywords: []string{name}, Priority: i},
		})
	}
	selected := selectAgentSkillDirectoryItems(items, []ActivatedSkill{{Name: "skill-b", Explicit: true}}, map[string]bool{"skill-c": true})
	if len(selected) != agentSkillMaxDirectoryEntries {
		t.Fatalf("selected=%d want cap %d", len(selected), agentSkillMaxDirectoryEntries)
	}
	if selected[0].Name != "skill-b" || selected[1].Name != "skill-c" {
		t.Fatalf("explicit/keyword skills must rank first: %+v", selected[:2])
	}
}

func TestSelectAgentSkillDirectoryStaysWithinTokenBudget(t *testing.T) {
	items := make([]agent_skill.AgentSkillDefinition, 0, 4)
	for i := 0; i < 4; i++ {
		items = append(items, agent_skill.AgentSkillDefinition{
			Name:        "heavy-skill",
			Description: strings.Repeat("x", 4096),
			Activation:  agent_skill.ActivationRule{Mode: agent_skill.ActivationManual},
		})
	}
	selected := selectAgentSkillDirectoryItems(items, nil, nil)
	if len(selected) != 1 {
		t.Fatalf("oversized descriptions must be trimmed by the token budget, selected=%d", len(selected))
	}
}

func TestPrepareAgentSkillPromptFailsClosedWithoutRuntime(t *testing.T) {
	facade := &ToolFacade{counters: NewToolFacadeCounters()}
	catalog, activated, errs := facade.PrepareAgentSkillPrompt(context.Background(), InvocationScope{}, "hello")
	if catalog != "" || activated != nil || len(errs) != 1 || !strings.Contains(errs[0], "runtime unavailable") {
		t.Fatalf("catalog=%q activated=%v errs=%v", catalog, activated, errs)
	}
}
