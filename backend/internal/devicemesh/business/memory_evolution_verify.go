package business

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type MemoryVerifyState string

const (
	MemoryVerifyUnverified    MemoryVerifyState = "unverified"
	MemoryVerifyVerified      MemoryVerifyState = "verified"
	MemoryVerifyUserCorrected MemoryVerifyState = "user_corrected"
	MemoryVerifyDisputed      MemoryVerifyState = "disputed"
	MemoryVerifyInvalidated   MemoryVerifyState = "invalidated"
	MemoryVerifyExpired       MemoryVerifyState = "expired"
)

const (
	EvolutionStrategyMemoryType    = "strategy"
	EvolutionStrategyMemorySubtype = "strategy"
	EvolutionStrategyKeySuffix     = " · 策略"
)

var MemoryVerifyStates = []MemoryVerifyState{
	MemoryVerifyUnverified,
	MemoryVerifyVerified,
	MemoryVerifyUserCorrected,
	MemoryVerifyDisputed,
	MemoryVerifyInvalidated,
	MemoryVerifyExpired,
}

var memoryVerifyLabels = map[MemoryVerifyState]string{
	MemoryVerifyUnverified:    "未验证",
	MemoryVerifyVerified:      "已验证",
	MemoryVerifyUserCorrected: "用户更正",
	MemoryVerifyDisputed:      "有争议",
	MemoryVerifyInvalidated:   "已失效",
	MemoryVerifyExpired:       "已过期",
}

var memoryVerifyTransitions = map[MemoryVerifyState]map[MemoryVerifyState]bool{
	MemoryVerifyUnverified: {
		MemoryVerifyVerified:      true,
		MemoryVerifyUserCorrected: true,
		MemoryVerifyDisputed:      true,
		MemoryVerifyInvalidated:   true,
		MemoryVerifyExpired:       true,
	},
	MemoryVerifyUserCorrected: {
		MemoryVerifyVerified:    true,
		MemoryVerifyDisputed:    true,
		MemoryVerifyInvalidated: true,
		MemoryVerifyExpired:     true,
	},
	MemoryVerifyDisputed: {
		MemoryVerifyVerified:    true,
		MemoryVerifyInvalidated: true,
		MemoryVerifyExpired:     true,
	},
	MemoryVerifyVerified: {
		MemoryVerifyUserCorrected: true,
		MemoryVerifyDisputed:      true,
		MemoryVerifyInvalidated:   true,
		MemoryVerifyExpired:       true,
	},
	MemoryVerifyInvalidated: {
		MemoryVerifyVerified: true,
		MemoryVerifyExpired:  true,
	},
	MemoryVerifyExpired: {
		MemoryVerifyVerified:    true,
		MemoryVerifyInvalidated: true,
	},
}

type MemoryVerifyInput struct {
	Current             string
	Target              string
	MemoryType          string
	Subtype             string
	Correction          bool
	CounterEvidenceIDs  []string
	GraphContradictions []string
	ValidToUtc          string
	ExpiresAt           string
	Now                 time.Time
}

type MemoryVerifyDecision struct {
	Applicable      bool
	Allowed         bool
	Correction      bool
	Expired         bool
	Previous        MemoryVerifyState
	Target          MemoryVerifyState
	Status          MemoryVerifyState
	Reason          string
	CounterEvidence []string
}

func ParseMemoryVerifyState(raw string) (MemoryVerifyState, bool) {
	candidate := strings.ToLower(strings.TrimSpace(raw))
	if candidate == "" {
		return MemoryVerifyUnverified, true
	}
	state := MemoryVerifyState(candidate)
	if _, exists := memoryVerifyTransitions[state]; !exists {
		return "", false
	}
	return state, true
}

func MemoryVerifyLabel(state MemoryVerifyState) string {
	if label, exists := memoryVerifyLabels[state]; exists {
		return label
	}
	return string(state)
}

func MemoryVerificationApplicable(memoryType, subtype string) bool {
	if strings.EqualFold(strings.TrimSpace(memoryType), EvolutionStrategyMemoryType) {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(subtype), EvolutionStrategyMemorySubtype)
}

func memoryVerifyAllowed(previous, target MemoryVerifyState) bool {
	if previous == target {
		return true
	}
	return memoryVerifyTransitions[previous][target]
}

func EvaluateMemoryVerification(input MemoryVerifyInput) MemoryVerifyDecision {
	decision := MemoryVerifyDecision{Applicable: MemoryVerificationApplicable(input.MemoryType, input.Subtype)}
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	previous, ok := ParseMemoryVerifyState(input.Current)
	if !ok {
		decision.Reason = "当前验证状态无效"
		return decision
	}
	decision.Previous = previous
	if strings.TrimSpace(input.Target) == "" {
		decision.Reason = "目标验证状态无效"
		return decision
	}
	target, ok := ParseMemoryVerifyState(input.Target)
	if !ok {
		decision.Reason = "目标验证状态无效"
		return decision
	}
	decision.Target = target
	decision.CounterEvidence = mergeMemoryEvidence(input.CounterEvidenceIDs, input.GraphContradictions)
	if input.Correction {
		decision.Allowed, decision.Correction, decision.Status = true, true, MemoryVerifyUserCorrected
		return decision
	}
	if !decision.Applicable {
		decision.Allowed, decision.Status = true, target
		decision.Reason = "非策略记忆不受验证状态机约束"
		return decision
	}
	if !memoryVerifyAllowed(previous, target) {
		decision.Reason = "验证状态不能从" + MemoryVerifyLabel(previous) + "转为" + MemoryVerifyLabel(target)
		return decision
	}
	if target == MemoryVerifyVerified {
		if len(decision.CounterEvidence) > 0 {
			decision.Status = MemoryVerifyDisputed
			decision.Reason = "存在反例证据，策略不能确认"
			return decision
		}
		if expiry, exists := memoryVerifyExpiry(input.ValidToUtc, input.ExpiresAt); exists && !now.Before(expiry) {
			decision.Expired = true
			decision.Status = MemoryVerifyExpired
			decision.Reason = "策略已过期，不能确认"
			return decision
		}
	}
	decision.Allowed, decision.Status = true, target
	return decision
}

func mergeMemoryEvidence(groups ...[]string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, group := range groups {
		for _, item := range group {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" || seen[trimmed] {
				continue
			}
			seen[trimmed] = true
			result = append(result, trimmed)
		}
	}
	return result
}

func memoryVerifyExpiry(values ...string) (time.Time, bool) {
	var selected time.Time
	found := false
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339Nano, trimmed)
		if err != nil {
			continue
		}
		if !found || parsed.Before(selected) {
			selected, found = parsed, true
		}
	}
	return selected, found
}

type memoryVerifyOrigin struct {
	Previous   string
	MemoryType string
	Subtype    string
}

func memoryDocumentContent(document map[string]json.RawMessage) map[string]json.RawMessage {
	if document == nil {
		return nil
	}
	raw, exists := document["content"]
	if !exists || len(raw) == 0 || raw[0] != '{' {
		return nil
	}
	var content map[string]json.RawMessage
	if json.Unmarshal(raw, &content) != nil {
		return nil
	}
	return content
}

func memoryVerifyStateText(document, content map[string]json.RawMessage) string {
	if content != nil {
		if text := memoryOptionalText(content, "verifiedStatus"); text != "" {
			return text
		}
	}
	if document != nil {
		return memoryOptionalText(document, "verifiedStatus")
	}
	return ""
}

func memoryVerifyOriginOf(document map[string]json.RawMessage) memoryVerifyOrigin {
	content := memoryDocumentContent(document)
	origin := memoryVerifyOrigin{Previous: memoryVerifyStateText(document, content)}
	if content == nil {
		return origin
	}
	origin.MemoryType = memoryOptionalText(content, "memoryType")
	if origin.MemoryType == "" {
		origin.MemoryType = memoryOptionalText(content, "category")
	}
	origin.Subtype = memoryOptionalText(content, "memorySubtype")
	return origin
}

func memoryEvolutionChangeType(changes map[string]json.RawMessage) (string, error) {
	raw, exists := changes["content"]
	if !exists || len(raw) == 0 || raw[0] != '{' {
		return "", nil
	}
	var content map[string]json.RawMessage
	if err := json.Unmarshal(raw, &content); err != nil {
		return "", err
	}
	return memoryOptionalText(content, "memoryType"), nil
}

func guardMemoryEvolutionConversion(previousType string, changes map[string]json.RawMessage) error {
	next, err := memoryEvolutionChangeType(changes)
	if err != nil {
		return err
	}
	if EvolutionTypeConversionBlocked(previousType, next) {
		return errors.New("用户原始偏好不能改写为进化策略，请另建策略记忆")
	}
	return nil
}

func memoryVerifyCounterEvidence(document map[string]json.RawMessage) []string {
	return mergeMemoryEvidence(memoryTextList(document["counterEvidenceIds"]), memoryTextList(document["graphContradicts"]))
}

func memoryTextList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var items []string
	if json.Unmarshal(raw, &items) == nil {
		return items
	}
	var single string
	if json.Unmarshal(raw, &single) == nil && strings.TrimSpace(single) != "" {
		return []string{single}
	}
	return nil
}

func EvolutionStrategyMemoryKey(preferenceKey string) string {
	key := strings.TrimSpace(preferenceKey)
	if key == "" {
		return EvolutionStrategyKeySuffix
	}
	if EvolutionStrategyKeyMatches(key) {
		return key
	}
	return key + EvolutionStrategyKeySuffix
}

func EvolutionStrategyKeyMatches(key string) bool {
	return strings.HasSuffix(strings.TrimSpace(key), EvolutionStrategyKeySuffix)
}

func EvolutionPreferenceKey(strategyKey string) (string, bool) {
	key := strings.TrimSpace(strategyKey)
	if !strings.HasSuffix(key, EvolutionStrategyKeySuffix) {
		return key, false
	}
	return strings.TrimSuffix(key, EvolutionStrategyKeySuffix), true
}

func EvolutionTypeConversionBlocked(previous, next string) bool {
	from := strings.ToLower(strings.TrimSpace(previous))
	to := strings.ToLower(strings.TrimSpace(next))
	if from == to {
		return false
	}
	return from == string(MemoryTypePreference) && to == EvolutionStrategyMemoryType
}
