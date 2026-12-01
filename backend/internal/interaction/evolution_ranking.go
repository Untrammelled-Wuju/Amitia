//go:build rsi_evolve

package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
)

type EvolutionWeightConfig struct {
	Benefit float64
	Risk    float64
	Cost    float64
}

type EvolutionScore struct {
	Benefit   float64
	Risk      float64
	Cost      float64
	Composite float64
}

type EvolutionGoalMetrics struct {
	Benefit float64
	Risk    float64
	Cost    float64
}

type ScoredEvolutionGoal struct {
	Goal  EvolutionGoal
	Score EvolutionScore
}

func evolutionNormalizeWeights(cfg EvolutionWeightConfig) (float64, float64, float64, error) {
	values := []struct {
		name  string
		value float64
	}{
		{"benefit", cfg.Benefit},
		{"risk", cfg.Risk},
		{"cost", cfg.Cost},
	}
	sum := 0.0
	for _, item := range values {
		if math.IsNaN(item.value) || math.IsInf(item.value, 0) {
			return 0, 0, 0, fmt.Errorf("%w: 权重 %s=%v 必须是有限值", ErrEvolutionDomain, item.name, item.value)
		}
		if item.value < 0 {
			return 0, 0, 0, fmt.Errorf("%w: 权重 %s=%v 不得为负", ErrEvolutionDomain, item.name, item.value)
		}
		sum += item.value
	}
	if sum <= 0 {
		return 0, 0, 0, fmt.Errorf("%w: 权重之和必须为正，当前 %v", ErrEvolutionDomain, sum)
	}
	return cfg.Benefit / sum, cfg.Risk / sum, cfg.Cost / sum, nil
}

func evolutionClampUnit(value float64) float64 {
	if math.IsNaN(value) {
		return 0
	}
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func EvolutionCompositeScore(metrics EvolutionGoalMetrics, cfg EvolutionWeightConfig) (EvolutionScore, error) {
	weights := []struct {
		name  string
		value float64
	}{
		{"benefit", metrics.Benefit},
		{"risk", metrics.Risk},
		{"cost", metrics.Cost},
	}
	for _, item := range weights {
		if math.IsNaN(item.value) || item.value < 0 || item.value > 1 {
			return EvolutionScore{}, fmt.Errorf("%w: 指标 %s=%v 必须在 0..1", ErrEvolutionDomain, item.name, item.value)
		}
	}
	benefitWeight, riskWeight, costWeight, err := evolutionNormalizeWeights(cfg)
	if err != nil {
		return EvolutionScore{}, err
	}
	raw := benefitWeight*metrics.Benefit - riskWeight*metrics.Risk - costWeight*metrics.Cost
	return EvolutionScore{
		Benefit:   metrics.Benefit,
		Risk:      metrics.Risk,
		Cost:      metrics.Cost,
		Composite: evolutionClampUnit(raw),
	}, nil
}

func evolutionCompareScored(left, right ScoredEvolutionGoal) int {
	if left.Score.Composite != right.Score.Composite {
		if left.Score.Composite > right.Score.Composite {
			return -1
		}
		return 1
	}
	if left.Score.Risk != right.Score.Risk {
		if left.Score.Risk < right.Score.Risk {
			return -1
		}
		return 1
	}
	if left.Score.Cost != right.Score.Cost {
		if left.Score.Cost < right.Score.Cost {
			return -1
		}
		return 1
	}
	switch {
	case left.Goal.ID < right.Goal.ID:
		return -1
	case left.Goal.ID > right.Goal.ID:
		return 1
	}
	return 0
}

func RankEvolutionGoalsScored(goals []EvolutionGoal, metrics map[string]EvolutionGoalMetrics, cfg EvolutionWeightConfig) ([]ScoredEvolutionGoal, error) {
	scored := make([]ScoredEvolutionGoal, 0, len(goals))
	for _, goal := range goals {
		metric, ok := metrics[goal.OpportunityID]
		if !ok {
			return nil, fmt.Errorf("%w: 目标 %s 缺少机会 %s 的指标", ErrEvolutionDomain, goal.ID, goal.OpportunityID)
		}
		score, err := EvolutionCompositeScore(metric, cfg)
		if err != nil {
			return nil, fmt.Errorf("目标 %s 打分失败: %w", goal.ID, err)
		}
		scored = append(scored, ScoredEvolutionGoal{Goal: goal, Score: score})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		return evolutionCompareScored(scored[i], scored[j]) < 0
	})
	return scored, nil
}

func RankEvolutionGoals(goals []EvolutionGoal, metrics map[string]EvolutionGoalMetrics, cfg EvolutionWeightConfig) ([]EvolutionGoal, error) {
	scored, err := RankEvolutionGoalsScored(goals, metrics, cfg)
	if err != nil {
		return nil, err
	}
	out := make([]EvolutionGoal, 0, len(scored))
	for _, item := range scored {
		out = append(out, item.Goal)
	}
	return out, nil
}

func EvolutionGoalDedupeKey(scope, objective string, signalRefs []string) string {
	parts := []string{
		strings.TrimSpace(scope),
		strings.TrimSpace(objective),
		strings.Join(SortedEvolutionRefs(signalRefs), "\x00"),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func MergeDuplicateGoals(goals []EvolutionGoal, signalRefs map[string][]string) []EvolutionGoal {
	merged := make(map[string]EvolutionGoal, len(goals))
	for _, goal := range goals {
		key := EvolutionGoalDedupeKey(goal.Scope, goal.Objective, signalRefs[goal.ID])
		kept, ok := merged[key]
		if !ok {
			merged[key] = goal
			continue
		}
		if goal.ID < kept.ID {
			merged[key] = goal
		}
	}
	out := make([]EvolutionGoal, 0, len(merged))
	for _, goal := range merged {
		out = append(out, goal)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
