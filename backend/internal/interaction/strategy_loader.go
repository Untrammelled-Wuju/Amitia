package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/u-ai/backend/internal/knowledge"
)

// ErrStrategyConsumerMissing 表示策略目标没有已验证的运行时消费者，不得批准生效。
var ErrStrategyConsumerMissing = errors.New("策略目标缺少已验证消费者")

// StrategyConsumerVerifier 是运行时消费者探针，语义对齐 internal/system.SettingsCatalog
// 的 HasConsumer 口径：只有真实注册并可用的消费者才算已验证。
type StrategyConsumerVerifier interface {
	HasVerifiedStrategyConsumer(target string) bool
}

// StrategyCandidateLoaderOption 配置策略候选加载器。
type StrategyCandidateLoaderOption func(*StrategyCandidateLoader)

// WithStrategyConsumerVerifier 注入消费者探针；未注入时专属 schema 目标一律拒绝生效，
// 检索类目标保持既有兼容放行。
func WithStrategyConsumerVerifier(verifier StrategyConsumerVerifier) StrategyCandidateLoaderOption {
	return func(loader *StrategyCandidateLoader) {
		loader.consumerVerifier = verifier
	}
}

type StrategyCandidateConfig struct {
	Target          string  `json:"target"`
	Version         string  `json:"version"`
	ContractVersion string  `json:"contractVersion"`
	VectorWeight    float64 `json:"vectorWeight"`
	KeywordWeight   float64 `json:"keywordWeight"`
	RecencyWeight   float64 `json:"recencyWeight"`
	TopK            int     `json:"topK"`
	Spec            string  `json:"spec,omitempty"`
	SnapshotHash    string  `json:"snapshotHash,omitempty"`
}

func (c StrategyCandidateConfig) Validate() error {
	if strings.TrimSpace(c.Target) == "" || strings.TrimSpace(c.Version) == "" {
		return fmt.Errorf("strategy target and version are required")
	}
	if c.VectorWeight < 0 || c.KeywordWeight < 0 || c.RecencyWeight < 0 {
		return fmt.Errorf("strategy weights must be non-negative")
	}
	if c.VectorWeight+c.KeywordWeight+c.RecencyWeight <= 0 {
		return fmt.Errorf("strategy total weight must be positive")
	}
	if c.TopK <= 0 || c.TopK > 200 {
		return fmt.Errorf("strategy topK=%d out of range 1..200", c.TopK)
	}
	return nil
}

type StrategyScoreItem struct {
	ID           string  `json:"id"`
	VectorScore  float64 `json:"vectorScore"`
	KeywordScore float64 `json:"keywordScore"`
	RecencyScore float64 `json:"recencyScore"`
}

type StrategyRankedItem struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

func RankWithStrategyConfig(cfg StrategyCandidateConfig, items []StrategyScoreItem) ([]StrategyRankedItem, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	totalW := cfg.VectorWeight + cfg.KeywordWeight + cfg.RecencyWeight
	ranked := make([]StrategyRankedItem, 0, len(items))
	for _, item := range items {
		score := (item.VectorScore*cfg.VectorWeight + item.KeywordScore*cfg.KeywordWeight + item.RecencyScore*cfg.RecencyWeight) / totalW
		score = math.Round(score*1e6) / 1e6
		ranked = append(ranked, StrategyRankedItem{ID: item.ID, Score: score})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return ranked[i].ID < ranked[j].ID
	})
	if cfg.TopK > 0 && len(ranked) > cfg.TopK {
		ranked = ranked[:cfg.TopK]
	}
	return ranked, nil
}

func LoadStrategyConfigFromWorkspace(ws *EvolutionBuildWorkspace, artifactRef string) (StrategyCandidateConfig, error) {
	if ws == nil {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 构建工作区为空", ErrEvolutionDomain)
	}
	raw, ok := ws.Read(artifactRef)
	if !ok {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 策略产物 %s 不存在", ErrEvolutionDomain, artifactRef)
	}
	var probe struct {
		Target string `json:"target"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 解析策略产物失败: %v", ErrEvolutionDomain, err)
	}
	schema, known := LookupStrategyTargetSchema(probe.Target)
	if !known {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 策略目标 %q 未登记专属 schema，不得按通用检索策略加载", ErrEvolutionDomain, probe.Target)
	}
	if schema.Kind != StrategySchemaKindRetrieval {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 策略目标 %s 使用专属契约 %s，请改用对应加载器", ErrEvolutionDomain, schema.Target, schema.ContractVersion)
	}
	var cfg StrategyCandidateConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 解析策略产物失败: %v", ErrEvolutionDomain, err)
	}
	if err := cfg.Validate(); err != nil {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: %v", ErrEvolutionDomain, err)
	}
	if cfg.Target != schema.Target {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 策略产物目标 %q 与契约目标 %q 不一致", ErrEvolutionDomain, cfg.Target, schema.Target)
	}
	return cfg, nil
}

type StrategyCandidateLoader struct {
	mu               sync.RWMutex
	active           map[string]StrategyCandidateConfig
	history          map[string][]StrategyCandidateConfig
	staged           map[string]StrategyCandidateConfig
	dedicatedActive  map[string]StrategyTargetConfig
	dedicatedHistory map[string][]StrategyTargetConfig
	consumerVerifier StrategyConsumerVerifier
}

func NewStrategyCandidateLoader(opts ...StrategyCandidateLoaderOption) *StrategyCandidateLoader {
	loader := &StrategyCandidateLoader{
		active:           make(map[string]StrategyCandidateConfig),
		history:          make(map[string][]StrategyCandidateConfig),
		staged:           make(map[string]StrategyCandidateConfig),
		dedicatedActive:  make(map[string]StrategyTargetConfig),
		dedicatedHistory: make(map[string][]StrategyTargetConfig),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(loader)
		}
	}
	return loader
}

// SetConsumerVerifier 注入或清除消费者探针；清除后恢复为不拦截的兼容行为。
func (l *StrategyCandidateLoader) SetConsumerVerifier(verifier StrategyConsumerVerifier) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.consumerVerifier = verifier
}

// ConsumerVerifier 返回当前消费者探针，便于生产接线核查。
func (l *StrategyCandidateLoader) ConsumerVerifier() StrategyConsumerVerifier {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.consumerVerifier
}

func (l *StrategyCandidateLoader) verifyStrategyConsumer(target string) error {
	schema, known := LookupStrategyTargetSchema(target)
	if !known {
		return fmt.Errorf("%w: target=%s 未登记专属 schema", ErrStrategyConsumerMissing, strings.TrimSpace(target))
	}
	if l == nil {
		return fmt.Errorf("%w: target=%s consumer=%s", ErrStrategyConsumerMissing, schema.Target, schema.Consumer.Key)
	}
	l.mu.RLock()
	verifier := l.consumerVerifier
	l.mu.RUnlock()
	if verifier == nil {
		if schema.Kind == StrategySchemaKindDedicated {
			return fmt.Errorf("%w: target=%s consumer=%s 未接入已验证消费者探针", ErrStrategyConsumerMissing, schema.Target, schema.Consumer.Key)
		}
		return nil
	}
	if !verifier.HasVerifiedStrategyConsumer(schema.Target) {
		return fmt.Errorf("%w: target=%s consumer=%s", ErrStrategyConsumerMissing, schema.Target, schema.Consumer.Key)
	}
	return nil
}

func (l *StrategyCandidateLoader) StageCandidate(candidateID string, cfg StrategyCandidateConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := l.verifyStrategyConsumer(cfg.Target); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.staged[candidateID] = cfg
	return nil
}

func (l *StrategyCandidateLoader) Activate(cfg StrategyCandidateConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := l.verifyStrategyConsumer(cfg.Target); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if prev, ok := l.active[cfg.Target]; ok {
		l.history[cfg.Target] = append(l.history[cfg.Target], prev)
	}
	l.active[cfg.Target] = cfg
	return nil
}

func (l *StrategyCandidateLoader) Active(target string) (StrategyCandidateConfig, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	cfg, ok := l.active[target]
	return cfg, ok
}

// ActiveKnowledgeSearchStrategy 把 active 检索策略转换为知识检索消费者快照。
// 只有目标与 knowledge.search 契约适配时才返回，避免知识检索越界消费记忆排名等其它目标；
// 多个适配目标同时 active 时按目标字典序确定性选择。
func (l *StrategyCandidateLoader) ActiveKnowledgeSearchStrategy(_ context.Context) (knowledge.KnowledgeSearchStrategy, bool) {
	if l == nil {
		return knowledge.KnowledgeSearchStrategy{}, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	targets := make([]string, 0, len(l.active))
	for target := range l.active {
		targets = append(targets, target)
	}
	sort.Strings(targets)
	for _, target := range targets {
		cfg := l.active[target]
		schema, ok := LookupStrategyTargetSchema(cfg.Target)
		if !ok {
			continue
		}
		snapshot := knowledge.KnowledgeSearchStrategy{
			Target:          cfg.Target,
			Version:         cfg.Version,
			ContractVersion: cfg.ContractVersion,
			ConsumerKey:     schema.Consumer.Key,
			SnapshotHash:    cfg.SnapshotHash,
			VectorWeight:    cfg.VectorWeight,
			KeywordWeight:   cfg.KeywordWeight,
			RecencyWeight:   cfg.RecencyWeight,
			TopK:            cfg.TopK,
		}
		if snapshot.AdaptsToKnowledgeSearch() {
			return snapshot, true
		}
	}
	return knowledge.KnowledgeSearchStrategy{}, false
}

func (l *StrategyCandidateLoader) Rollback(target string) (StrategyCandidateConfig, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	hist := l.history[target]
	if len(hist) == 0 {
		return StrategyCandidateConfig{}, fmt.Errorf("strategy loader: no prior strategy for %s", target)
	}
	prev := hist[len(hist)-1]
	l.history[target] = hist[:len(hist)-1]
	l.active[target] = prev
	return prev, nil
}

// ErrStrategyNotActive 表示目标当前没有 active 策略，撤销幂等场景据此区分
// 「从未生效」与「状态损坏」。
var ErrStrategyNotActive = errors.New("strategy loader: target has no active strategy")

// VerifyConsumer 重新核验某个 active 目标的消费者探针。重启恢复绕过了 Activate
// 的消费者校验，必须由对账阶段调用它来确认该策略仍被真实业务消费；未接入探针
// 的专属 schema 目标会如实报错，不得判定为已生效。
func (l *StrategyCandidateLoader) VerifyConsumer(target string) error {
	return l.verifyStrategyConsumer(strings.TrimSpace(target))
}

// Deactivate 显式停用目标的 active 策略。首次绑定后的补偿回退没有历史可恢复
// 时，必须用它把新增的 active 条目摘掉，而不是让 Rollback 直接报错留下孤儿
// active。目标本就不存在 active 时返回 ErrStrategyNotActive，由调用方按原始
// 错误链一并上报。
func (l *StrategyCandidateLoader) Deactivate(target string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.active[strings.TrimSpace(target)]; !ok {
		return fmt.Errorf("%w: %s", ErrStrategyNotActive, strings.TrimSpace(target))
	}
	delete(l.active, strings.TrimSpace(target))
	return nil
}

// Snapshot 返回 active 与 history 的只读副本，供持久化层保存重启恢复所需的
// 权威版本与回退指针。
func (l *StrategyCandidateLoader) Snapshot() (map[string]StrategyCandidateConfig, map[string][]StrategyCandidateConfig) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	active := make(map[string]StrategyCandidateConfig, len(l.active))
	for target, cfg := range l.active {
		active[target] = cfg
	}
	history := make(map[string][]StrategyCandidateConfig, len(l.history))
	for target, entries := range l.history {
		history[target] = append([]StrategyCandidateConfig(nil), entries...)
	}
	return active, history
}

// Restore 从持久化快照恢复 active 与 history。它只校验配置完整性，不执行消费
// 者验证：重启时消费者探针可能尚未注入，恢复后必须由调用方重新核验生效情况。
// 传入的 history 视为回退指针栈，原样保留顺序（栈顶为最近一次替换）。
func (l *StrategyCandidateLoader) Restore(active map[string]StrategyCandidateConfig, history map[string][]StrategyCandidateConfig) error {
	if l == nil {
		return ErrStrategyNotActive
	}
	cleanActive := make(map[string]StrategyCandidateConfig, len(active))
	for target, cfg := range active {
		target = strings.TrimSpace(target)
		if target == "" {
			return fmt.Errorf("%w: empty strategy target", ErrEvolutionDomain)
		}
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("%w: restore strategy %s: %v", ErrEvolutionDomain, target, err)
		}
		if cfg.Target != target {
			return fmt.Errorf("%w: restore strategy target mismatch: key=%s config=%s", ErrEvolutionDomain, target, cfg.Target)
		}
		cleanActive[target] = cfg
	}
	cleanHistory := make(map[string][]StrategyCandidateConfig, len(history))
	for target, entries := range history {
		target = strings.TrimSpace(target)
		if target == "" {
			return fmt.Errorf("%w: empty strategy history target", ErrEvolutionDomain)
		}
		copied := make([]StrategyCandidateConfig, 0, len(entries))
		for _, cfg := range entries {
			if err := cfg.Validate(); err != nil {
				return fmt.Errorf("%w: restore strategy history %s: %v", ErrEvolutionDomain, target, err)
			}
			if cfg.Target != target {
				return fmt.Errorf("%w: restore strategy history target mismatch: key=%s config=%s", ErrEvolutionDomain, target, cfg.Target)
			}
			copied = append(copied, cfg)
		}
		cleanHistory[target] = copied
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		l.active = make(map[string]StrategyCandidateConfig, len(cleanActive))
	}
	if l.history == nil {
		l.history = make(map[string][]StrategyCandidateConfig, len(cleanHistory))
	}
	for target, cfg := range cleanActive {
		l.active[target] = cfg
	}
	for target, entries := range cleanHistory {
		l.history[target] = append(l.history[target], entries...)
	}
	return nil
}
