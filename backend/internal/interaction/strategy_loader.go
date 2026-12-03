package interaction

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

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
	var cfg StrategyCandidateConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: 解析策略产物失败: %v", ErrEvolutionDomain, err)
	}
	if err := cfg.Validate(); err != nil {
		return StrategyCandidateConfig{}, fmt.Errorf("%w: %v", ErrEvolutionDomain, err)
	}
	return cfg, nil
}

type StrategyCandidateLoader struct {
	mu      sync.RWMutex
	active  map[string]StrategyCandidateConfig
	history map[string][]StrategyCandidateConfig
	staged  map[string]StrategyCandidateConfig
}

func NewStrategyCandidateLoader() *StrategyCandidateLoader {
	return &StrategyCandidateLoader{
		active:  make(map[string]StrategyCandidateConfig),
		history: make(map[string][]StrategyCandidateConfig),
		staged:  make(map[string]StrategyCandidateConfig),
	}
}

func (l *StrategyCandidateLoader) StageCandidate(candidateID string, cfg StrategyCandidateConfig) error {
	if err := cfg.Validate(); err != nil {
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
