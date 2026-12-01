package business

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

const MemoryEvolutionContentKey = "evolution"

const (
	memoryEvolutionGoalLimit            = 4096
	memoryEvolutionTriggerLimit         = 4096
	memoryEvolutionFailureLimit         = 4096
	memoryEvolutionCounterExampleLimit  = 1024
	memoryEvolutionCounterExampleCount  = 16
	memoryEvolutionValidWindowFieldFrom = "validFrom"
	memoryEvolutionValidWindowFieldTo   = "validTo"
)

type MemoryVerificationState = MemoryVerifyState

const (
	MemoryVerificationUnverified  = MemoryVerifyUnverified
	MemoryVerificationVerified    = MemoryVerifyVerified
	MemoryVerificationCorrected   = MemoryVerifyUserCorrected
	MemoryVerificationDisputed    = MemoryVerifyDisputed
	MemoryVerificationInvalidated = MemoryVerifyInvalidated
	MemoryVerificationExpired     = MemoryVerifyExpired
)

var memoryVerificationStates = func() map[MemoryVerificationState]bool {
	states := make(map[MemoryVerificationState]bool, len(MemoryVerifyStates))
	for _, state := range MemoryVerifyStates {
		states[state] = true
	}
	return states
}()

var memoryEvolutionFieldKeys = []string{
	"goal",
	"trigger",
	"counterExamples",
	memoryEvolutionValidWindowFieldFrom,
	memoryEvolutionValidWindowFieldTo,
	"verificationState",
	"failureSignature",
}

type MemoryEvolutionMeta struct {
	Goal              string   `json:"goal,omitempty"`
	Trigger           string   `json:"trigger,omitempty"`
	CounterExamples   []string `json:"counterExamples,omitempty"`
	ValidFrom         string   `json:"validFrom,omitempty"`
	ValidTo           string   `json:"validTo,omitempty"`
	VerificationState string   `json:"verificationState,omitempty"`
	FailureSignature  string   `json:"failureSignature,omitempty"`
}

func MemoryEvolutionKeys() []string {
	return append([]string(nil), memoryEvolutionFieldKeys...)
}

func (m MemoryEvolutionMeta) Empty() bool {
	return m.Goal == "" && m.Trigger == "" && len(m.CounterExamples) == 0 && m.ValidFrom == "" && m.ValidTo == "" && m.VerificationState == "" && m.FailureSignature == ""
}

func (m MemoryEvolutionMeta) Validate() error {
	if utf8.RuneCountInString(m.Goal) > memoryEvolutionGoalLimit {
		return fmt.Errorf("记忆演进目标超过 %d 字符", memoryEvolutionGoalLimit)
	}
	if utf8.RuneCountInString(m.Trigger) > memoryEvolutionTriggerLimit {
		return fmt.Errorf("记忆演进触发条件超过 %d 字符", memoryEvolutionTriggerLimit)
	}
	if utf8.RuneCountInString(m.FailureSignature) > memoryEvolutionFailureLimit {
		return fmt.Errorf("记忆演进失败特征超过 %d 字符", memoryEvolutionFailureLimit)
	}
	if len(m.CounterExamples) > memoryEvolutionCounterExampleCount {
		return fmt.Errorf("记忆演进反例超过 %d 条", memoryEvolutionCounterExampleCount)
	}
	for index, example := range m.CounterExamples {
		if utf8.RuneCountInString(example) > memoryEvolutionCounterExampleLimit {
			return fmt.Errorf("记忆演进第 %d 条反例超过 %d 字符", index+1, memoryEvolutionCounterExampleLimit)
		}
	}
	if m.VerificationState != "" && !memoryVerificationStates[MemoryVerificationState(m.VerificationState)] {
		return fmt.Errorf("记忆演进校验状态无效: %q", m.VerificationState)
	}
	var from, to time.Time
	if m.ValidFrom != "" {
		parsed, err := parseMemoryPolicyTime(m.ValidFrom)
		if err != nil {
			return fmt.Errorf("记忆演进生效时间无效 %q: %w", m.ValidFrom, err)
		}
		from = parsed
	}
	if m.ValidTo != "" {
		parsed, err := parseMemoryPolicyTime(m.ValidTo)
		if err != nil {
			return fmt.Errorf("记忆演进失效时间无效 %q: %w", m.ValidTo, err)
		}
		to = parsed
	}
	if !from.IsZero() && !to.IsZero() && to.Before(from) {
		return errors.New("记忆演进失效时间早于生效时间")
	}
	return nil
}

func ReadMemoryEvolution(content map[string]json.RawMessage) (MemoryEvolutionMeta, error) {
	if content == nil {
		return MemoryEvolutionMeta{}, nil
	}
	raw, exists := content[MemoryEvolutionContentKey]
	if !exists || len(raw) == 0 || string(raw) == "null" {
		return MemoryEvolutionMeta{}, nil
	}
	var meta MemoryEvolutionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return MemoryEvolutionMeta{}, fmt.Errorf("读取记忆演进元数据失败: %w", err)
	}
	return meta, nil
}

func WriteMemoryEvolution(content map[string]json.RawMessage, meta MemoryEvolutionMeta) error {
	if content == nil {
		return errors.New("记忆正文不可为空")
	}
	if err := meta.Validate(); err != nil {
		return fmt.Errorf("记忆演进元数据无效: %w", err)
	}
	fields := map[string]json.RawMessage{}
	if raw, exists := content[MemoryEvolutionContentKey]; exists && len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &fields); err != nil {
			return fmt.Errorf("解析已有记忆演进元数据失败: %w", err)
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	for _, key := range memoryEvolutionFieldKeys {
		delete(fields, key)
	}
	if meta.Empty() && len(fields) == 0 {
		delete(content, MemoryEvolutionContentKey)
		return nil
	}
	values := map[string]any{
		"goal":              meta.Goal,
		"trigger":           meta.Trigger,
		"counterExamples":   meta.CounterExamples,
		"validFrom":         meta.ValidFrom,
		"validTo":           meta.ValidTo,
		"verificationState": meta.VerificationState,
		"failureSignature":  meta.FailureSignature,
	}
	for _, key := range memoryEvolutionFieldKeys {
		if memoryEvolutionOmitted(values[key]) {
			continue
		}
		encoded, err := json.Marshal(values[key])
		if err != nil {
			return fmt.Errorf("编码记忆演进字段 %s 失败: %w", key, err)
		}
		fields[key] = encoded
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("编码记忆演进元数据失败: %w", err)
	}
	content[MemoryEvolutionContentKey] = encoded
	return nil
}

func memoryEvolutionOmitted(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == ""
	case []string:
		return len(typed) == 0
	default:
		return value == nil
	}
}

func ReadMemoryEvolutionDocument(document map[string]json.RawMessage) (MemoryEvolutionMeta, error) {
	content, err := memoryEvolutionContentOf(document)
	if err != nil {
		return MemoryEvolutionMeta{}, err
	}
	return ReadMemoryEvolution(content)
}

func WriteMemoryEvolutionDocument(document map[string]json.RawMessage, meta MemoryEvolutionMeta) error {
	content, err := memoryEvolutionContentOf(document)
	if err != nil {
		return err
	}
	if content == nil {
		return errors.New("记忆正文不可为空")
	}
	if err := WriteMemoryEvolution(content, meta); err != nil {
		return err
	}
	encoded, err := json.Marshal(content)
	if err != nil {
		return fmt.Errorf("编码记忆正文失败: %w", err)
	}
	document["content"] = encoded
	return nil
}

func ReadMemoryEvolutionEntry(entry MemoryConsumerEntry) (MemoryEvolutionMeta, error) {
	_, content, err := MemoryContent(entry)
	if err != nil {
		return MemoryEvolutionMeta{}, fmt.Errorf("读取记忆正文失败: %w", err)
	}
	return ReadMemoryEvolution(content)
}

func memoryEvolutionContentOf(document map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	if document == nil {
		return nil, nil
	}
	raw, exists := document["content"]
	if !exists || len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var content map[string]json.RawMessage
	if err := json.Unmarshal(raw, &content); err != nil {
		return nil, fmt.Errorf("记忆正文不是对象: %w", err)
	}
	return content, nil
}
