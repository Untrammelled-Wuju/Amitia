package interaction

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// context.prompt 是专属（dedicated）策略目标：它不参与检索排序，而是作为
// chat.prompt_assembly 消费者的分段预算策略。常量与 strategy_target_schema.go
// 中的登记字面值保持一致，供加载器、消费者与装配处共用。
const (
	ContextPromptStrategyTarget = "context.prompt"
	PromptAssemblyConsumerKey   = "chat.prompt_assembly"
)

// PromptAssemblyStrategy 是 active context.prompt 策略的稳定快照。
// 字段直接来自策略契约；未激活时不得用默认裁剪值填充。
type PromptAssemblyStrategy struct {
	Target             string
	Version            string
	ContractVersion    string
	ConsumerKey        string
	SnapshotHash       string
	MaxTotalTokens     int
	DefaultSensitivity string
	TrimmableByDefault bool
}

// AdaptsToPromptAssembly 校验快照是否真正适配 prompt 组装预算契约：
// 目标与消费者键必须匹配，预算上限必须为正，灵敏度必须属于契约枚举。
func (s PromptAssemblyStrategy) AdaptsToPromptAssembly() bool {
	if strings.TrimSpace(s.Target) != ContextPromptStrategyTarget {
		return false
	}
	if strings.TrimSpace(s.ConsumerKey) != PromptAssemblyConsumerKey {
		return false
	}
	if strings.TrimSpace(s.ContractVersion) == "" || strings.TrimSpace(s.Version) == "" {
		return false
	}
	if s.MaxTotalTokens <= 0 {
		return false
	}
	return validPromptSensitivity(s.DefaultSensitivity)
}

func validPromptSensitivity(value string) bool {
	switch strings.TrimSpace(value) {
	case "safety", "critical", "intent", "current", "high", "authority", "low", "background":
		return true
	default:
		return false
	}
}

// PromptAssemblyPolicySource 是 active prompt 组装策略的提供者；由
// StrategyCandidateLoader 适配实现，chat 侧只依赖该接口。
type PromptAssemblyPolicySource interface {
	ActivePromptAssemblyStrategy(ctx context.Context) (PromptAssemblyStrategy, bool)
}

// ActivateDedicated 激活一个专属 schema 目标的策略配置。它执行与通用检索
// 策略相同的消费者探针校验，缺消费者时 fail-closed。
func (l *StrategyCandidateLoader) ActivateDedicated(cfg StrategyTargetConfig) error {
	schema, ok := LookupStrategyTargetSchema(cfg.Target)
	if !ok {
		return fmt.Errorf("%w: target=%s 未登记专属 schema", ErrStrategyConsumerMissing, strings.TrimSpace(cfg.Target))
	}
	if schema.Kind != StrategySchemaKindDedicated {
		return fmt.Errorf("strategy target %s 不是专属 schema，请使用对应加载器", schema.Target)
	}
	if strings.TrimSpace(cfg.ContractVersion) != schema.ContractVersion {
		return fmt.Errorf("strategy target %s 契约版本 got=%s want=%s", schema.Target, cfg.ContractVersion, schema.ContractVersion)
	}
	if err := l.verifyStrategyConsumer(cfg.Target); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dedicatedActive == nil {
		l.dedicatedActive = make(map[string]StrategyTargetConfig)
	}
	if l.dedicatedHistory == nil {
		l.dedicatedHistory = make(map[string][]StrategyTargetConfig)
	}
	target := strings.TrimSpace(cfg.Target)
	if prev, ok := l.dedicatedActive[target]; ok {
		l.dedicatedHistory[target] = append(l.dedicatedHistory[target], prev)
	}
	l.dedicatedActive[target] = cfg
	return nil
}

// ActiveDedicated 返回目标的 active 专属策略配置。
func (l *StrategyCandidateLoader) ActiveDedicated(target string) (StrategyTargetConfig, bool) {
	if l == nil {
		return StrategyTargetConfig{}, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	cfg, ok := l.dedicatedActive[strings.TrimSpace(target)]
	return cfg, ok
}

// RollbackDedicated 回退到最近一次专属策略历史；没有历史时报错。
func (l *StrategyCandidateLoader) RollbackDedicated(target string) (StrategyTargetConfig, error) {
	if l == nil {
		return StrategyTargetConfig{}, ErrStrategyNotActive
	}
	target = strings.TrimSpace(target)
	l.mu.Lock()
	defer l.mu.Unlock()
	history := l.dedicatedHistory[target]
	if len(history) == 0 {
		return StrategyTargetConfig{}, fmt.Errorf("strategy loader: no prior dedicated strategy for %s", target)
	}
	prev := history[len(history)-1]
	l.dedicatedHistory[target] = history[:len(history)-1]
	l.dedicatedActive[target] = prev
	return prev, nil
}

// DeactivateDedicated 显式停用专属目标的 active 策略。
func (l *StrategyCandidateLoader) DeactivateDedicated(target string) error {
	if l == nil {
		return ErrStrategyNotActive
	}
	target = strings.TrimSpace(target)
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.dedicatedActive[target]; !ok {
		return fmt.Errorf("%w: %s", ErrStrategyNotActive, target)
	}
	delete(l.dedicatedActive, target)
	return nil
}

// DedicatedSnapshot 返回专属 active 与 history 的只读副本。
func (l *StrategyCandidateLoader) DedicatedSnapshot() (map[string]StrategyTargetConfig, map[string][]StrategyTargetConfig) {
	if l == nil {
		return nil, nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	active := make(map[string]StrategyTargetConfig, len(l.dedicatedActive))
	for target, cfg := range l.dedicatedActive {
		active[target] = cfg
	}
	history := make(map[string][]StrategyTargetConfig, len(l.dedicatedHistory))
	for target, entries := range l.dedicatedHistory {
		history[target] = append([]StrategyTargetConfig(nil), entries...)
	}
	return active, history
}

// RestoreDedicated 从持久化快照恢复专属 active 与 history，不执行消费者验证。
func (l *StrategyCandidateLoader) RestoreDedicated(active map[string]StrategyTargetConfig, history map[string][]StrategyTargetConfig) error {
	if l == nil {
		return ErrStrategyNotActive
	}
	cleanActive := make(map[string]StrategyTargetConfig, len(active))
	for target, cfg := range active {
		target = strings.TrimSpace(target)
		if target == "" {
			return fmt.Errorf("%w: empty dedicated strategy target", ErrEvolutionDomain)
		}
		schema, ok := LookupStrategyTargetSchema(target)
		if !ok || schema.Kind != StrategySchemaKindDedicated {
			return fmt.Errorf("%w: restore dedicated strategy %s 目标不属于专属 schema", ErrEvolutionDomain, target)
		}
		if cfg.Target != target {
			return fmt.Errorf("%w: restore dedicated strategy target mismatch: key=%s config=%s", ErrEvolutionDomain, target, cfg.Target)
		}
		cleanActive[target] = cfg
	}
	cleanHistory := make(map[string][]StrategyTargetConfig, len(history))
	for target, entries := range history {
		target = strings.TrimSpace(target)
		if target == "" {
			return fmt.Errorf("%w: empty dedicated strategy history target", ErrEvolutionDomain)
		}
		copied := make([]StrategyTargetConfig, 0, len(entries))
		for _, cfg := range entries {
			if cfg.Target != target {
				return fmt.Errorf("%w: restore dedicated strategy history target mismatch: key=%s config=%s", ErrEvolutionDomain, target, cfg.Target)
			}
			copied = append(copied, cfg)
		}
		cleanHistory[target] = copied
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dedicatedActive == nil {
		l.dedicatedActive = make(map[string]StrategyTargetConfig, len(cleanActive))
	}
	if l.dedicatedHistory == nil {
		l.dedicatedHistory = make(map[string][]StrategyTargetConfig, len(cleanHistory))
	}
	for target, cfg := range cleanActive {
		l.dedicatedActive[target] = cfg
	}
	for target, entries := range cleanHistory {
		l.dedicatedHistory[target] = append(l.dedicatedHistory[target], entries...)
	}
	return nil
}

// ActivePromptAssemblyStrategy 把 active 专属策略转换为 prompt 组装消费者快照。
// 未激活或契约不适配时返回 false，绝不填充默认裁剪值。
func (l *StrategyCandidateLoader) ActivePromptAssemblyStrategy(_ context.Context) (PromptAssemblyStrategy, bool) {
	cfg, ok := l.ActiveDedicated(ContextPromptStrategyTarget)
	if !ok {
		return PromptAssemblyStrategy{}, false
	}
	schema, known := LookupStrategyTargetSchema(cfg.Target)
	if !known || schema.Kind != StrategySchemaKindDedicated {
		return PromptAssemblyStrategy{}, false
	}
	if schema.Consumer.Key != PromptAssemblyConsumerKey {
		return PromptAssemblyStrategy{}, false
	}
	if err := ValidateStrategyPayloadAgainstSchema(schema, cfg.Fields); err != nil {
		return PromptAssemblyStrategy{}, false
	}
	maxTotal, err := strconv.Atoi(strings.TrimSpace(cfg.Fields["maxTotalTokens"]))
	if err != nil || maxTotal <= 0 {
		return PromptAssemblyStrategy{}, false
	}
	trimmable := strings.EqualFold(strings.TrimSpace(cfg.Fields["trimmableByDefault"]), "true")
	snapshot := PromptAssemblyStrategy{
		Target:             cfg.Target,
		Version:            cfg.Version,
		ContractVersion:    cfg.ContractVersion,
		ConsumerKey:        schema.Consumer.Key,
		SnapshotHash:       cfg.SnapshotHash,
		MaxTotalTokens:     maxTotal,
		DefaultSensitivity: strings.TrimSpace(cfg.Fields["defaultSensitivity"]),
		TrimmableByDefault: trimmable,
	}
	if !snapshot.AdaptsToPromptAssembly() {
		return PromptAssemblyStrategy{}, false
	}
	return snapshot, true
}
