package interaction

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

// 策略目标族决定候选产物由哪条加载/消费路径处理。
type StrategySchemaKind string

const (
	StrategySchemaKindRetrieval   StrategySchemaKind = "retrieval"
	StrategySchemaKindToolRanking StrategySchemaKind = "tool_ranking"
	StrategySchemaKindDedicated   StrategySchemaKind = "dedicated"
)

type StrategySchemaFieldType string

const (
	StrategyFieldTypeNumber  StrategySchemaFieldType = "number"
	StrategyFieldTypeInteger StrategySchemaFieldType = "integer"
	StrategyFieldTypeString  StrategySchemaFieldType = "string"
	StrategyFieldTypeBoolean StrategySchemaFieldType = "boolean"
	StrategyFieldTypeEnum    StrategySchemaFieldType = "enum"
)

// StrategySchemaField 描述策略配置字段的类型与范围。
type StrategySchemaField struct {
	Name     string
	Type     StrategySchemaFieldType
	Required bool
	Min      *float64
	Max      *float64
	Enum     []string
	Default  string
}

// StrategyConsumerContract 声明策略目标的运行时消费者契约。
type StrategyConsumerContract struct {
	Key        string
	MinVersion string
}

// StrategyTargetSchema 是策略目标的完整契约：字段、契约版本与消费者。
type StrategyTargetSchema struct {
	Target          string
	Kind            StrategySchemaKind
	ContractVersion string
	Fields          []StrategySchemaField
	Consumer        StrategyConsumerContract
	Validate        func(map[string]string) error
}

// StrategyTargetConfig 是专属策略候选产物的加载结果。
type StrategyTargetConfig struct {
	Target          string
	Version         string
	ContractVersion string
	SnapshotHash    string
	Fields          map[string]string
}

func floatPtr(v float64) *float64 { return &v }

var strategyTargetSchemas = map[string]StrategyTargetSchema{
	ToolRankingStrategyTarget: {
		Target:          ToolRankingStrategyTarget,
		Kind:            StrategySchemaKindToolRanking,
		ContractVersion: ToolRankingContractVersion,
		Fields: []StrategySchemaField{
			{Name: "lexical", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0)},
			{Name: "domain", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0)},
			{Name: "usage", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0)},
			{Name: "explicit", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0)},
		},
		Consumer: StrategyConsumerContract{Key: "capability.tool_ranking", MinVersion: capability.RankingVersionLexical},
	},
	"core.strategy":    retrievalStrategySchema("core.strategy"),
	"memory.ranker":    retrievalStrategySchema("memory.ranker"),
	"semantic.ranking": retrievalStrategySchema("semantic.ranking"),
	"context.prompt": {
		Target:          "context.prompt",
		Kind:            StrategySchemaKindDedicated,
		ContractVersion: "context-prompt-v1",
		Fields: []StrategySchemaField{
			{Name: "maxTotalTokens", Type: StrategyFieldTypeInteger, Required: true, Min: floatPtr(1)},
			{Name: "defaultSensitivity", Type: StrategyFieldTypeEnum, Required: true, Enum: []string{"safety", "critical", "intent", "current", "high", "authority", "low", "background"}},
			{Name: "trimmableByDefault", Type: StrategyFieldTypeBoolean, Required: true},
		},
		Consumer: StrategyConsumerContract{Key: "chat.prompt_assembly", MinVersion: "token-budget-v1"},
	},
	"scheduler.policy": {
		Target:          "scheduler.policy",
		Kind:            StrategySchemaKindDedicated,
		ContractVersion: "scheduler-policy-v1",
		Fields: []StrategySchemaField{
			{Name: "warningThreshold", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0), Max: floatPtr(1)},
			{Name: "criticalThreshold", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0), Max: floatPtr(1)},
			{Name: "sheddingThreshold", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0), Max: floatPtr(1)},
			{Name: "windowSize", Type: StrategyFieldTypeInteger, Required: true, Min: floatPtr(1)},
			{Name: "cooldownSeconds", Type: StrategyFieldTypeInteger, Required: true, Min: floatPtr(0)},
		},
		Consumer: StrategyConsumerContract{Key: "scheduler.backpressure", MinVersion: "backpressure-v1"},
		Validate: validateSchedulerPolicyThresholds,
	},
	"orchestration.plan": {
		Target:          "orchestration.plan",
		Kind:            StrategySchemaKindDedicated,
		ContractVersion: "orchestration-plan-v1",
		Fields: []StrategySchemaField{
			{Name: "maxSteps", Type: StrategyFieldTypeInteger, Required: true, Min: floatPtr(1)},
			{Name: "maxConcurrency", Type: StrategyFieldTypeInteger, Required: true, Min: floatPtr(1)},
			{Name: "maxExecutionDurationMs", Type: StrategyFieldTypeInteger, Required: true, Min: floatPtr(1)},
		},
		Consumer: StrategyConsumerContract{Key: "workflow.engine", MinVersion: "workflow-limits-v1"},
	},
}

func retrievalStrategySchema(target string) StrategyTargetSchema {
	return StrategyTargetSchema{
		Target:          target,
		Kind:            StrategySchemaKindRetrieval,
		ContractVersion: "strategy-v1",
		Fields: []StrategySchemaField{
			{Name: "vectorWeight", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0), Default: "0.5"},
			{Name: "keywordWeight", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0), Default: "0.35"},
			{Name: "recencyWeight", Type: StrategyFieldTypeNumber, Required: true, Min: floatPtr(0), Default: "0.15"},
			{Name: "topK", Type: StrategyFieldTypeInteger, Required: true, Min: floatPtr(1), Max: floatPtr(200), Default: "8"},
		},
		Consumer: StrategyConsumerContract{Key: "knowledge.search", MinVersion: "strategy-v1"},
	}
}

// strategyTargetPrefixes 是已登记目标的前缀族白名单（例如 core.strategy 的派生实例）。
var strategyTargetPrefixes = []string{"core.strategy."}

func validateSchedulerPolicyThresholds(fields map[string]string) error {
	ordering := []string{"warningThreshold", "criticalThreshold", "sheddingThreshold"}
	values := make([]float64, 0, len(ordering))
	for _, key := range ordering {
		value, err := strconv.ParseFloat(strings.TrimSpace(fields[key]), 64)
		if err != nil {
			return fmt.Errorf("%w: parse %s: %v", ErrEvolutionDomain, key, err)
		}
		values = append(values, value)
	}
	for i := 1; i < len(values); i++ {
		if values[i] < values[i-1] {
			return fmt.Errorf("%w: 调度阈值必须满足 warning<=critical<=shedding，实际 %v", ErrEvolutionDomain, values)
		}
	}
	return nil
}

// LookupStrategyTargetSchema 返回目标契约的副本；未登记的目标返回 false。
func LookupStrategyTargetSchema(target string) (StrategyTargetSchema, bool) {
	cleaned := strings.TrimSpace(target)
	if schema, ok := strategyTargetSchemas[cleaned]; ok {
		schema.Fields = append([]StrategySchemaField(nil), schema.Fields...)
		return schema, true
	}
	for _, prefix := range strategyTargetPrefixes {
		base := strings.TrimSuffix(prefix, ".")
		schema, ok := strategyTargetSchemas[base]
		if !ok || !strings.HasPrefix(cleaned, prefix) {
			continue
		}
		schema.Target = cleaned
		schema.Fields = append([]StrategySchemaField(nil), schema.Fields...)
		return schema, true
	}
	return StrategyTargetSchema{}, false
}

// StrategyTargetSupported 报告目标是否已登记专属 schema。
func StrategyTargetSupported(target string) bool {
	_, ok := LookupStrategyTargetSchema(target)
	return ok
}

// SupportedStrategyTargets 返回全部已登记策略目标，按字典序。
func SupportedStrategyTargets() []string {
	targets := make([]string, 0, len(strategyTargetSchemas))
	for target := range strategyTargetSchemas {
		targets = append(targets, target)
	}
	sort.Strings(targets)
	return targets
}

// StrategyTargetContractDocument 输出目标的契约文档，供研究执行器告知模型合法字段。
func StrategyTargetContractDocument(target string) (map[string]any, bool) {
	schema, ok := LookupStrategyTargetSchema(target)
	if !ok {
		return nil, false
	}
	fields := make(map[string]any, len(schema.Fields))
	for _, field := range schema.Fields {
		entry := map[string]any{"type": string(field.Type), "required": field.Required}
		if field.Min != nil {
			entry["min"] = *field.Min
		}
		if field.Max != nil {
			entry["max"] = *field.Max
		}
		if len(field.Enum) > 0 {
			entry["enum"] = append([]string(nil), field.Enum...)
		}
		fields[field.Name] = entry
	}
	return map[string]any{
		"target":          schema.Target,
		"kind":            string(schema.Kind),
		"contractVersion": schema.ContractVersion,
		"fields":          fields,
		"consumer":        map[string]any{"key": schema.Consumer.Key, "minVersion": schema.Consumer.MinVersion},
	}, true
}

// NormalizeStrategyPayload 按目标契约规范化 payload：剔除未知字段、拒绝空值、
// 补足带契约默认值的缺失字段，并执行类型/范围/枚举与跨字段校验。
func NormalizeStrategyPayload(schema StrategyTargetSchema, payload map[string]string) (map[string]string, error) {
	normalized := make(map[string]string, len(payload))
	for key, value := range payload {
		cleaned := strings.TrimSpace(key)
		if cleaned == "" {
			return nil, fmt.Errorf("%w: 策略字段名不能为空", ErrEvolutionDomain)
		}
		normalized[cleaned] = strings.TrimSpace(value)
	}
	allowed := make(map[string]StrategySchemaField, len(schema.Fields))
	for _, field := range schema.Fields {
		allowed[field.Name] = field
	}
	for key, value := range normalized {
		field, ok := allowed[key]
		if !ok {
			return nil, fmt.Errorf("%w: 策略目标 %s 不接受字段 %q", ErrEvolutionDomain, schema.Target, key)
		}
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%w: 策略字段 %s 不能为空", ErrEvolutionDomain, key)
		}
		if err := validateStrategySchemaField(schema.Target, field, value); err != nil {
			return nil, err
		}
	}
	for _, field := range schema.Fields {
		if _, ok := normalized[field.Name]; ok {
			continue
		}
		if field.Default != "" {
			if err := validateStrategySchemaField(schema.Target, field, field.Default); err != nil {
				return nil, err
			}
			normalized[field.Name] = field.Default
			continue
		}
		if field.Required {
			return nil, fmt.Errorf("%w: 策略目标 %s 缺少必填字段 %s", ErrEvolutionDomain, schema.Target, field.Name)
		}
	}
	if schema.Validate != nil {
		if err := schema.Validate(normalized); err != nil {
			return nil, err
		}
	}
	return normalized, nil
}

// ValidateStrategyPayloadAgainstSchema 按目标契约校验 payload。
func ValidateStrategyPayloadAgainstSchema(schema StrategyTargetSchema, payload map[string]string) error {
	_, err := NormalizeStrategyPayload(schema, payload)
	return err
}

func validateStrategySchemaField(target string, field StrategySchemaField, value string) error {
	switch field.Type {
	case StrategyFieldTypeNumber:
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return fmt.Errorf("%w: 策略字段 %s 解析失败: %v", ErrEvolutionDomain, field.Name, err)
		}
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return fmt.Errorf("%w: 策略字段 %s 必须有限: %s", ErrEvolutionDomain, field.Name, value)
		}
		return validateStrategySchemaRange(target, field, number)
	case StrategyFieldTypeInteger:
		number, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return fmt.Errorf("%w: 策略字段 %s 不是整数: %v", ErrEvolutionDomain, field.Name, err)
		}
		return validateStrategySchemaRange(target, field, float64(number))
	case StrategyFieldTypeBoolean:
		cleaned := strings.ToLower(value)
		if cleaned != "true" && cleaned != "false" {
			return fmt.Errorf("%w: 策略字段 %s 必须为 true/false: %s", ErrEvolutionDomain, field.Name, value)
		}
		return nil
	case StrategyFieldTypeEnum:
		for _, allowed := range field.Enum {
			if value == allowed {
				return nil
			}
		}
		return fmt.Errorf("%w: 策略字段 %s 取值 %q 不在允许集合 %v 内", ErrEvolutionDomain, field.Name, value, field.Enum)
	case StrategyFieldTypeString:
		return nil
	default:
		return fmt.Errorf("%w: 策略字段 %s 类型 %q 未受支持", ErrEvolutionDomain, field.Name, field.Type)
	}
}

func validateStrategySchemaRange(target string, field StrategySchemaField, number float64) error {
	if field.Min != nil && number < *field.Min {
		return fmt.Errorf("%w: 策略字段 %s=%v 小于下限 %v", ErrEvolutionDomain, field.Name, number, *field.Min)
	}
	if field.Max != nil && number > *field.Max {
		return fmt.Errorf("%w: 策略字段 %s=%v 超过上限 %v", ErrEvolutionDomain, field.Name, number, *field.Max)
	}
	return nil
}

type strategyTargetArtifactEnvelope struct {
	Target          string            `json:"target"`
	Version         string            `json:"version"`
	ContractVersion string            `json:"contractVersion"`
	SnapshotHash    string            `json:"snapshotHash"`
	Config          map[string]string `json:"config"`
}

// strategyPayloadWithoutMeta 剔除快照元数据字段（kind/spec/notes），只保留业务配置字段。
func strategyPayloadWithoutMeta(payload map[string]string) map[string]string {
	fields := make(map[string]string, len(payload))
	for key, value := range payload {
		cleaned := strings.TrimSpace(key)
		switch cleaned {
		case "kind", "spec", "notes":
			continue
		}
		fields[cleaned] = strings.TrimSpace(value)
	}
	return fields
}

// BuildStrategyTargetArtifact 按目标契约生成专属策略产物。
func BuildStrategyTargetArtifact(schema StrategyTargetSchema, snapshot CandidateSnapshot, hash string) ([]byte, error) {
	fields, err := NormalizeStrategyPayload(schema, strategyPayloadWithoutMeta(snapshot.Payload))
	if err != nil {
		return nil, err
	}
	envelope := strategyTargetArtifactEnvelope{
		Target:          schema.Target,
		Version:         snapshot.Revision,
		ContractVersion: schema.ContractVersion,
		SnapshotHash:    hash,
		Config:          fields,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("%w: encode strategy target artifact: %v", ErrEvolutionDomain, err)
	}
	return append(raw, '\n'), nil
}

// LoadStrategyTargetConfig 读取并校验专属策略产物，不做候选身份比对。
func LoadStrategyTargetConfig(ws *EvolutionBuildWorkspace, artifactRef string) (StrategyTargetConfig, error) {
	if ws == nil {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	raw, ok := ws.Read(artifactRef)
	if !ok {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 策略产物 %s 不存在", ErrEvolutionDomain, artifactRef)
	}
	var envelope strategyTargetArtifactEnvelope
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return StrategyTargetConfig{}, fmt.Errorf("%w: decode strategy target artifact: %v", ErrEvolutionDomain, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return StrategyTargetConfig{}, fmt.Errorf("%w: trailing strategy target data", ErrEvolutionDomain)
		}
		return StrategyTargetConfig{}, fmt.Errorf("%w: decode trailing strategy target data: %v", ErrEvolutionDomain, err)
	}
	schema, ok := LookupStrategyTargetSchema(envelope.Target)
	if !ok {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 策略目标 %q 未登记专属 schema", ErrEvolutionDomain, envelope.Target)
	}
	if envelope.ContractVersion != schema.ContractVersion {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 策略目标 %s 契约版本 got=%s want=%s", ErrEvolutionDomain, envelope.Target, envelope.ContractVersion, schema.ContractVersion)
	}
	if err := ValidateStrategyPayloadAgainstSchema(schema, envelope.Config); err != nil {
		return StrategyTargetConfig{}, err
	}
	return StrategyTargetConfig{
		Target:          envelope.Target,
		Version:         envelope.Version,
		ContractVersion: envelope.ContractVersion,
		SnapshotHash:    envelope.SnapshotHash,
		Fields:          envelope.Config,
	}, nil
}

// LoadStrategyTargetConfigForCandidate 在产物摘要校验之外比对候选身份，防止张冠李戴。
func LoadStrategyTargetConfigForCandidate(ws *EvolutionBuildWorkspace, cand EvolutionCandidate) (StrategyTargetConfig, error) {
	if cand.TargetKind != EvolutionTargetKindStrategy {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 候选 %s 不是策略候选", ErrEvolutionDomain, cand.ID)
	}
	schema, ok := LookupStrategyTargetSchema(cand.TargetID)
	if !ok {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 策略目标 %q 未登记专属 schema", ErrEvolutionDomain, cand.TargetID)
	}
	if schema.Kind != StrategySchemaKindDedicated {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 策略目标 %s 不属于专属 schema，请使用对应加载器", ErrEvolutionDomain, cand.TargetID)
	}
	if cand.ContractVersion != schema.ContractVersion {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 策略候选 %s 契约版本 got=%s want=%s", ErrEvolutionDomain, cand.ID, cand.ContractVersion, schema.ContractVersion)
	}
	if err := ValidateCandidateArtifact(ws, cand); err != nil {
		return StrategyTargetConfig{}, err
	}
	cfg, err := LoadStrategyTargetConfig(ws, cand.ArtifactRef)
	if err != nil {
		return StrategyTargetConfig{}, err
	}
	if cfg.Target != cand.TargetID || cfg.Version != cand.TargetRevision || cfg.SnapshotHash != cand.SnapshotHash {
		return StrategyTargetConfig{}, fmt.Errorf("%w: 策略候选 %s 身份不匹配", ErrEvolutionDomain, cand.ID)
	}
	return cfg, nil
}
