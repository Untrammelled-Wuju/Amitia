package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrWorkshopModelUnavailable = errors.New("acquisition: skill workshop model completion is unavailable")
	ErrWorkshopDraftInvalid     = errors.New("acquisition: generated skill draft failed schema validation")
)

type WorkshopCompletionFunc func(ctx context.Context, systemPrompt, userPrompt string) (string, error)

type ModelWorkshopGenerator struct {
	complete WorkshopCompletionFunc
}

func NewModelWorkshop(complete WorkshopCompletionFunc) *ModelWorkshopGenerator {
	return &ModelWorkshopGenerator{complete: complete}
}

func (g *ModelWorkshopGenerator) GenerateInstruction(ctx context.Context, requirement string) (WorkshopInstructionDraft, error) {
	trimmedReq := strings.TrimSpace(requirement)
	if trimmedReq == "" {
		return WorkshopInstructionDraft{}, fmt.Errorf("%w: empty requirement", ErrWorkshopDraftInvalid)
	}
	if g == nil || g.complete == nil {
		return WorkshopInstructionDraft{}, ErrWorkshopModelUnavailable
	}
	systemPrompt := "You generate production-ready Amitia Agent SKILL.md definitions as strict JSON with keys: name, description, displayName, shortDescription, body, references, assets. Do not output placeholder or stub text."
	userPrompt := fmt.Sprintf("Generate a complete, concrete operational skill for requirement:\n%s", trimmedReq)
	raw, err := g.complete(ctx, systemPrompt, userPrompt)
	if err != nil {
		return WorkshopInstructionDraft{}, fmt.Errorf("acquisition: workshop model invocation failed: %w", err)
	}
	draft, err := ParseWorkshopDraftOutput(raw, trimmedReq)
	if err != nil {
		return WorkshopInstructionDraft{}, err
	}
	if err := ValidateWorkshopDraft(draft); err != nil {
		return WorkshopInstructionDraft{}, err
	}
	return draft, nil
}

func ParseWorkshopDraftOutput(raw string, fallbackReq string) (WorkshopInstructionDraft, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return WorkshopInstructionDraft{}, fmt.Errorf("%w: empty model response", ErrWorkshopDraftInvalid)
	}
	jsonPayload := extractFencedBlock(trimmed, "json")
	if jsonPayload == "" && strings.HasPrefix(trimmed, "{") {
		jsonPayload = trimmed
	}
	if jsonPayload != "" {
		var draft WorkshopInstructionDraft
		if err := json.Unmarshal([]byte(jsonPayload), &draft); err != nil {
			return WorkshopInstructionDraft{}, fmt.Errorf("%w: invalid json draft: %w", ErrWorkshopDraftInvalid, err)
		}
		if strings.TrimSpace(draft.Name) == "" {
			draft.Name = sanitizeSkillName(fallbackReq)
		}
		if strings.TrimSpace(draft.Description) == "" {
			draft.Description = strings.TrimSpace(fallbackReq)
		}
		if strings.TrimSpace(draft.DisplayName) == "" {
			draft.DisplayName = draft.Name
		}
		if draft.References == nil {
			draft.References = map[string]string{}
		}
		if draft.Assets == nil {
			draft.Assets = map[string]string{}
		}
		return draft, nil
	}
	return parseMarkdownSkillDraft(trimmed, fallbackReq)
}

func parseMarkdownSkillDraft(raw string, fallbackReq string) (WorkshopInstructionDraft, error) {
	if !strings.HasPrefix(raw, "---") {
		return WorkshopInstructionDraft{}, fmt.Errorf("%w: markdown skill missing YAML frontmatter", ErrWorkshopDraftInvalid)
	}
	rest := strings.TrimPrefix(raw, "---")
	rest = strings.TrimPrefix(rest, "\r\n")
	rest = strings.TrimPrefix(rest, "\n")
	endIdx := strings.Index(rest, "\n---")
	if endIdx < 0 {
		return WorkshopInstructionDraft{}, fmt.Errorf("%w: markdown skill frontmatter unclosed", ErrWorkshopDraftInvalid)
	}
	front := rest[:endIdx]
	body := strings.TrimSpace(rest[endIdx+4:])
	draft := WorkshopInstructionDraft{
		Name:        sanitizeSkillName(fallbackReq),
		Description: strings.TrimSpace(fallbackReq),
		Body:        body,
		References:  map[string]string{},
		Assets:      map[string]string{},
	}
	for _, line := range strings.Split(front, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		switch key {
		case "name":
			if val != "" {
				draft.Name = val
			}
		case "description":
			if val != "" {
				draft.Description = val
			}
		case "displayname":
			if val != "" {
				draft.DisplayName = val
			}
		case "shortdescription":
			if val != "" {
				draft.ShortDescription = val
			}
		}
	}
	if draft.DisplayName == "" {
		draft.DisplayName = draft.Name
	}
	return draft, nil
}

func ValidateWorkshopDraft(draft WorkshopInstructionDraft) error {
	if strings.TrimSpace(draft.Name) == "" {
		return fmt.Errorf("%w: missing skill name", ErrWorkshopDraftInvalid)
	}
	if strings.TrimSpace(draft.Description) == "" {
		return fmt.Errorf("%w: missing skill description", ErrWorkshopDraftInvalid)
	}
	body := strings.TrimSpace(draft.Body)
	if len(body) < 24 {
		return fmt.Errorf("%w: skill body too short (%d bytes)", ErrWorkshopDraftInvalid, len(body))
	}
	lowered := strings.ToLower(body)
	boilerplate := []string{
		"this skill was generated to fulfill the requirement:",
		"review the skill content",
		"customize as needed",
		"placeholder instruction",
		"todo: implement",
	}
	for _, marker := range boilerplate {
		if strings.Contains(lowered, marker) {
			return fmt.Errorf("%w: boilerplate placeholder detected (%q)", ErrWorkshopDraftInvalid, marker)
		}
	}
	return nil
}

func extractFencedBlock(raw, lang string) string {
	marker := "```" + lang
	start := strings.Index(raw, marker)
	if start < 0 {
		return ""
	}
	after := raw[start+len(marker):]
	if newline := strings.IndexByte(after, '\n'); newline >= 0 {
		after = after[newline+1:]
	}
	end := strings.Index(after, "```")
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(after[:end])
}
