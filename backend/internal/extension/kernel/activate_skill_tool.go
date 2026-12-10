package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
)

const ActivateSkillToolName = "activate_skill"

// MaxActivateSkillEnumEntries bounds the activate_skill name enum. The enum is
// a suggestion subset only: candidates are ranked by task keyword match and
// then activation priority, and capped so a large installed-skill catalog
// cannot bloat the model tool schema (each entry costs roughly len(name)/4
// tokens). Explicit activation of any other installed skill stays available.
const MaxActivateSkillEnumEntries = 32

func buildActivateSkillTool(names []string) tool.Tool {
	return tool.Tool{
		Type: "function",
		Function: tool.Function{
			Name:        ActivateSkillToolName,
			Description: "Activate an Agent Skill by name. The enum lists task-relevant suggestions bounded to a small set; any other installed skill name may still be passed explicitly.",
			Parameters: tool.Parameters{
				Type: "object",
				Properties: map[string]tool.Property{
					"name": {
						Type:        "string",
						Description: "The name of the skill to activate.",
						Enum:        names,
					},
				},
				Required: []string{"name"},
			},
		},
	}
}

type activateSkillInput struct {
	Name string `json:"name"`
}

func (f *ToolFacade) handleActivateSkill(ctx context.Context, input json.RawMessage, scope InvocationScope) (ToolDispatchResult, error) {
	var req activateSkillInput
	if err := json.Unmarshal(input, &req); err != nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: fmt.Sprintf("invalid activate_skill input: %v", err),
			Error:       &ToolDispatchError{Code: "INVALID_INPUT", Message: err.Error()},
		}, err
	}

	if strings.TrimSpace(req.Name) == "" {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: "skill name is required",
			Error:       &ToolDispatchError{Code: "INVALID_INPUT", Message: "skill name is required"},
		}, fmt.Errorf("skill name is required")
	}

	if f.agentSkillRuntime == nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: "agent skill runtime unavailable",
			Error:       &ToolDispatchError{Code: "ACTIVATION_UNAVAILABLE", Message: "agent skill runtime unavailable"},
		}, fmt.Errorf("agent skill runtime unavailable")
	}
	result, err := f.agentSkillRuntime.Activate(ctx, scope, req.Name, true)
	if err != nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: fmt.Sprintf("failed to activate skill %q: %v", req.Name, err),
			Error:       &ToolDispatchError{Code: "ACTIVATION_FAILED", Message: err.Error()},
		}, err
	}

	output, _ := json.Marshal(map[string]interface{}{
		"activationId":        result.ActivationID,
		"extensionId":         result.ExtensionID,
		"name":                result.Name,
		"scope":               result.Scope,
		"compatibilityStatus": result.CompatibilityStatus,
		"tokens":              result.BodyTokens,
		"contentHash":         result.ContentHash,
		"explicit":            result.Explicit,
		"status":              "activated",
	})

	return ToolDispatchResult{
		RunID:       result.ActivationID,
		Status:      "SUCCESS",
		Output:      output,
		VisibleText: fmt.Sprintf("Agent Skill activated: %s", result.Name),
	}, nil
}

func (f *ToolFacade) resolveVisibleSkillNames(ctx context.Context, scope InvocationScope, query string) ([]string, error) {
	if f.agentSkillRuntime == nil {
		return nil, nil
	}
	items := f.agentSkillRuntime.Available(ctx, scope)
	trimmed := strings.TrimSpace(query)
	ranked := append([]agent_skill.AgentSkillDefinition(nil), items...)
	sort.SliceStable(ranked, func(i, j int) bool {
		return agentSkillKeywordMatch(ranked[i].Activation.Keywords, trimmed) && !agentSkillKeywordMatch(ranked[j].Activation.Keywords, trimmed)
	})
	if len(ranked) > MaxActivateSkillEnumEntries {
		ranked = ranked[:MaxActivateSkillEnumEntries]
	}
	names := make([]string, 0, len(ranked))
	seen := make(map[string]bool, len(ranked))
	for _, entry := range ranked {
		name := strings.TrimSpace(entry.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, nil
}
