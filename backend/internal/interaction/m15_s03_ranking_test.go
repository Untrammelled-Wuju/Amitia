//go:build rsi_evolve

package interaction

import (
	"errors"
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func evolutionGoalForRank(id, opportunityID, objective string) EvolutionGoal {
	return EvolutionGoal{
		ID:            id,
		OpportunityID: opportunityID,
		Objective:     objective,
		Scope:         "workspace:u-ai",
		Status:        EvolutionProposed,
		Revision:      1,
		CreatedAt:     evolutionTestNow(),
	}
}

func evolutionRankingFixture() ([]EvolutionGoal, map[string]EvolutionGoalMetrics) {
	goals := []EvolutionGoal{
		evolutionGoalForRank("evo-goal-1", "evo-opp-1", "压缩上下文"),
		evolutionGoalForRank("evo-goal-2", "evo-opp-2", "补齐门禁"),
		evolutionGoalForRank("evo-goal-3", "evo-opp-3", "缩短首响"),
		evolutionGoalForRank("evo-goal-4", "evo-opp-4", "清理死代码"),
	}
	metrics := map[string]EvolutionGoalMetrics{
		"evo-opp-1": {Benefit: 0.9, Risk: 0.1, Cost: 0.2},
		"evo-opp-2": {Benefit: 0.7, Risk: 0.3, Cost: 0.1},
		"evo-opp-3": {Benefit: 0.7, Risk: 0.1, Cost: 0.3},
		"evo-opp-4": {Benefit: 0.5, Risk: 0.5, Cost: 0.5},
	}
	return goals, metrics
}

func TestM15AS03RankingDeterministic(t *testing.T) {
	goals, metrics := evolutionRankingFixture()
	cfg := EvolutionWeightConfig{Benefit: 1, Risk: 1, Cost: 1}
	baseline, err := RankEvolutionGoals(goals, metrics, cfg)
	if err != nil {
		t.Fatalf("首次排序: %v", err)
	}
	again, err := RankEvolutionGoals(goals, metrics, cfg)
	if err != nil {
		t.Fatalf("再次排序: %v", err)
	}
	if !reflect.DeepEqual(baseline, again) {
		t.Fatalf("同输入两次排序不一致")
	}
	for shift := 0; shift < len(goals); shift++ {
		rotated := append(append([]EvolutionGoal{}, goals[shift:]...), goals[:shift]...)
		ranked, err := RankEvolutionGoals(rotated, metrics, cfg)
		if err != nil {
			t.Fatalf("轮转 %d 排序: %v", shift, err)
		}
		if !reflect.DeepEqual(baseline, ranked) {
			t.Fatalf("轮转 %d 排序结果不稳定: %v vs %v", shift, baseline, ranked)
		}
	}
	if len(baseline) != len(goals) {
		t.Fatalf("排序丢失目标 %d/%d", len(baseline), len(goals))
	}
	if baseline[0].ID != "evo-goal-1" || baseline[3].ID != "evo-goal-4" {
		t.Fatalf("排序首尾=%s/%s", baseline[0].ID, baseline[3].ID)
	}
}

func TestM15AS03RankingComparatorOrder(t *testing.T) {
	goals := []EvolutionGoal{
		evolutionGoalForRank("evo-goal-b", "evo-opp-b", "同分高风险"),
		evolutionGoalForRank("evo-goal-a", "evo-opp-a", "同分低风险"),
		evolutionGoalForRank("evo-goal-c", "evo-opp-c", "低分"),
	}
	metrics := map[string]EvolutionGoalMetrics{
		"evo-opp-a": {Benefit: 0.8, Risk: 0.1, Cost: 0.2},
		"evo-opp-b": {Benefit: 0.8, Risk: 0.2, Cost: 0.1},
		"evo-opp-c": {Benefit: 0.9, Risk: 0.3, Cost: 0.3},
	}
	ranked, err := RankEvolutionGoals(goals, metrics, EvolutionWeightConfig{Benefit: 1, Risk: 1, Cost: 1})
	if err != nil {
		t.Fatalf("排序: %v", err)
	}
	if ranked[0].ID != "evo-goal-a" || ranked[1].ID != "evo-goal-b" || ranked[2].ID != "evo-goal-c" {
		t.Fatalf("risk 兜底顺序错误: %s,%s,%s", ranked[0].ID, ranked[1].ID, ranked[2].ID)
	}
	higher := ScoredEvolutionGoal{Goal: evolutionGoalForRank("evo-goal-c", "evo-opp-c", "低分"), Score: EvolutionScore{Composite: 0.4, Risk: 0.1, Cost: 0.1}}
	lower := ScoredEvolutionGoal{Goal: evolutionGoalForRank("evo-goal-a", "evo-opp-a", "高分"), Score: EvolutionScore{Composite: 0.9, Risk: 0.9, Cost: 0.9}}
	if evolutionCompareScored(lower, higher) >= 0 {
		t.Fatalf("Composite 降序失效")
	}
	costCheap := ScoredEvolutionGoal{Goal: evolutionGoalForRank("evo-goal-z", "evo-opp-z", "低成本"), Score: EvolutionScore{Composite: 0.5, Risk: 0.2, Cost: 0.1}}
	costDear := ScoredEvolutionGoal{Goal: evolutionGoalForRank("evo-goal-y", "evo-opp-y", "高成本"), Score: EvolutionScore{Composite: 0.5, Risk: 0.2, Cost: 0.4}}
	if evolutionCompareScored(costCheap, costDear) >= 0 {
		t.Fatalf("Cost 升序兜底失效")
	}
	lowRisk := ScoredEvolutionGoal{Goal: evolutionGoalForRank("evo-goal-x", "evo-opp-x", "低风险"), Score: EvolutionScore{Composite: 0.5, Risk: 0.1, Cost: 0.4}}
	equalComposite := ScoredEvolutionGoal{Goal: evolutionGoalForRank("evo-goal-x", "evo-opp-x", "低风险"), Score: EvolutionScore{Composite: 0.5, Risk: 0.1, Cost: 0.4}}
	if evolutionCompareScored(lowRisk, costDear) >= 0 {
		t.Fatalf("Risk 升序兜底失效")
	}
	if evolutionCompareScored(equalComposite, lowRisk) != 0 {
		t.Fatalf("完全同分应判等")
	}
	if evolutionCompareScored(lowRisk, lowRisk) != 0 {
		t.Fatalf("自反比较应为 0")
	}
}

func TestM15AS03RankingIDTiebreak(t *testing.T) {
	goals := []EvolutionGoal{
		evolutionGoalForRank("evo-goal-c", "evo-opp-1", "同名"),
		evolutionGoalForRank("evo-goal-a", "evo-opp-1", "同名"),
		evolutionGoalForRank("evo-goal-b", "evo-opp-1", "同名"),
	}
	metrics := map[string]EvolutionGoalMetrics{"evo-opp-1": {Benefit: 0.6, Risk: 0.2, Cost: 0.2}}
	ranked, err := RankEvolutionGoals(goals, metrics, EvolutionWeightConfig{Benefit: 2, Risk: 1, Cost: 1})
	if err != nil {
		t.Fatalf("排序: %v", err)
	}
	ids := []string{ranked[0].ID, ranked[1].ID, ranked[2].ID}
	if !reflect.DeepEqual(ids, []string{"evo-goal-a", "evo-goal-b", "evo-goal-c"}) {
		t.Fatalf("ID 兜底顺序=%v", ids)
	}
	scored, err := RankEvolutionGoalsScored(goals, metrics, EvolutionWeightConfig{Benefit: 2, Risk: 1, Cost: 1})
	if err != nil {
		t.Fatalf("带分排序: %v", err)
	}
	if scored[0].Score.Composite != scored[2].Score.Composite {
		t.Fatalf("同指标目标应同分")
	}
}

func TestM15AS03CompositeUnitRangeNormalized(t *testing.T) {
	cfg := EvolutionWeightConfig{Benefit: 3, Risk: 1, Cost: 2}
	top, err := EvolutionCompositeScore(EvolutionGoalMetrics{Benefit: 1, Risk: 0, Cost: 0}, cfg)
	if err != nil {
		t.Fatalf("满分打分: %v", err)
	}
	if math.Abs(top.Composite-0.5) > 1e-9 {
		t.Fatalf("归一化权重错误 composite=%v 期望 0.5", top.Composite)
	}
	grid := []float64{0, 0.5, 1}
	previous := 1.0
	for _, risk := range grid {
		for _, cost := range grid {
			score, err := EvolutionCompositeScore(EvolutionGoalMetrics{Benefit: 1, Risk: risk, Cost: cost}, cfg)
			if err != nil {
				t.Fatalf("网格打分: %v", err)
			}
			if score.Composite < 0 || score.Composite > 1 {
				t.Fatalf("composite=%v 超出 0..1", score.Composite)
			}
			if risk == 1 && cost == 1 && math.Abs(score.Composite) > 1e-9 {
				t.Fatalf("满分风险成本应压到 0，实际 %v", score.Composite)
			}
		}
	}
	for _, risk := range []float64{0.2, 0.4, 0.8, 1} {
		score, err := EvolutionCompositeScore(EvolutionGoalMetrics{Benefit: 0.7, Risk: risk, Cost: 0.2}, cfg)
		if err != nil {
			t.Fatalf("风险单调打分: %v", err)
		}
		if score.Composite > previous {
			t.Fatalf("风险上升后 composite 上升: %v > %v", score.Composite, previous)
		}
		previous = score.Composite
	}
}

func TestM15AS03RejectsInvalidWeights(t *testing.T) {
	metrics := EvolutionGoalMetrics{Benefit: 0.5, Risk: 0.5, Cost: 0.5}
	cases := []struct {
		name string
		cfg  EvolutionWeightConfig
	}{
		{"负权重", EvolutionWeightConfig{Benefit: -1, Risk: 1, Cost: 1}},
		{"全零权重", EvolutionWeightConfig{}},
		{"NaN 权重", EvolutionWeightConfig{Benefit: math.NaN(), Risk: 1, Cost: 1}},
		{"无穷权重", EvolutionWeightConfig{Benefit: math.Inf(1), Risk: 1, Cost: 1}},
	}
	for _, item := range cases {
		if _, err := EvolutionCompositeScore(metrics, item.cfg); !errors.Is(err, ErrEvolutionDomain) {
			t.Fatalf("%s 应报域错误: %v", item.name, err)
		} else if !strings.Contains(err.Error(), "权重") {
			t.Fatalf("%s 错误文案缺少权重: %v", item.name, err)
		}
	}
	if _, err := EvolutionCompositeScore(EvolutionGoalMetrics{Benefit: 1.5}, EvolutionWeightConfig{Benefit: 1}); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("越界指标应报域错误: %v", err)
	}
	if _, err := EvolutionCompositeScore(EvolutionGoalMetrics{Risk: math.NaN()}, EvolutionWeightConfig{Benefit: 1}); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("NaN 指标应报域错误: %v", err)
	}
	goals := []EvolutionGoal{evolutionGoalForRank("evo-goal-miss", "evo-opp-miss", "缺指标")}
	if _, err := RankEvolutionGoals(goals, map[string]EvolutionGoalMetrics{}, EvolutionWeightConfig{Benefit: 1}); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("缺指标应报域错误: %v", err)
	}
}

func TestM15AS03MergeDuplicateKeepsSmallestID(t *testing.T) {
	stamp := evolutionTestNow()
	goals := []EvolutionGoal{
		{ID: "evo-goal-c", OpportunityID: "evo-opp-1", Objective: "压缩上下文", Scope: "workspace:u-ai", Status: EvolutionProposed, Revision: 1, CreatedAt: stamp},
		{ID: "evo-goal-a", OpportunityID: "evo-opp-1", Objective: "压缩上下文", Scope: "workspace:u-ai", Status: EvolutionProposed, Revision: 3, CreatedAt: stamp},
		{ID: "evo-goal-b", OpportunityID: "evo-opp-1", Objective: "压缩上下文", Scope: "workspace:u-ai", Status: EvolutionProposed, Revision: 2, CreatedAt: stamp},
		{ID: "evo-goal-d", OpportunityID: "evo-opp-2", Objective: "补齐门禁", Scope: "workspace:u-ai", Status: EvolutionProposed, Revision: 1, CreatedAt: stamp},
	}
	refs := map[string][]string{
		"evo-goal-a": {"memory:m2", "memory:m1"},
		"evo-goal-b": {"memory:m1", "memory:m2"},
		"evo-goal-c": {"memory:m2", "memory:m1"},
		"evo-goal-d": {"memory:m9"},
	}
	merged := MergeDuplicateGoals(goals, refs)
	if len(merged) != 2 {
		t.Fatalf("合并结果=%d 期望 2: %v", len(merged), merged)
	}
	if merged[0].ID != "evo-goal-a" || merged[1].ID != "evo-goal-d" {
		t.Fatalf("合并保留 ID=%s/%s 期望 evo-goal-a/evo-goal-d", merged[0].ID, merged[1].ID)
	}
	if merged[0].Revision != 3 {
		t.Fatalf("合并应保留最小 ID 记录的字段，revision=%d", merged[0].Revision)
	}
	again := MergeDuplicateGoals(goals, refs)
	if !reflect.DeepEqual(merged, again) {
		t.Fatalf("合并结果不确定")
	}
	withoutRefs := MergeDuplicateGoals(goals, nil)
	if len(withoutRefs) != 2 {
		t.Fatalf("缺 refs 合并结果=%d 期望 2", len(withoutRefs))
	}
}

func TestM15AS03DedupeKeyStableAndDistinguishing(t *testing.T) {
	base := EvolutionGoalDedupeKey("workspace:u-ai", "压缩上下文", []string{"memory:m2", "memory:m1"})
	reordered := EvolutionGoalDedupeKey("workspace:u-ai", "压缩上下文", []string{"memory:m1", "memory:m2", "memory:m1"})
	if base != reordered {
		t.Fatalf("refs 顺序或重复影响 dedupeKey")
	}
	if len(base) != 64 {
		t.Fatalf("dedupeKey 长度=%d 期望 64", len(base))
	}
	for _, char := range base {
		if !strings.ContainsRune("0123456789abcdef", char) {
			t.Fatalf("dedupeKey 含非十六进制字符 %q", char)
		}
	}
	variants := []string{
		EvolutionGoalDedupeKey("workspace:other", "压缩上下文", []string{"memory:m1", "memory:m2"}),
		EvolutionGoalDedupeKey("workspace:u-ai", "补齐门禁", []string{"memory:m1", "memory:m2"}),
		EvolutionGoalDedupeKey("workspace:u-ai", "压缩上下文", []string{"memory:m3"}),
		EvolutionGoalDedupeKey("workspace:u-ai", "压缩上下文", nil),
	}
	seen := map[string]bool{base: true}
	for index, key := range variants {
		if seen[key] {
			t.Fatalf("变体 %d 与基准 dedupeKey 相同", index)
		}
		seen[key] = true
	}
	goals := []EvolutionGoal{
		{ID: "evo-goal-2", OpportunityID: "evo-opp-1", Objective: "压缩上下文", Scope: "workspace:u-ai", Status: EvolutionProposed, Revision: 1},
		{ID: "evo-goal-1", OpportunityID: "evo-opp-1", Objective: "压缩上下文", Scope: "workspace:u-ai", Status: EvolutionProposed, Revision: 1},
	}
	merged := MergeDuplicateGoals(goals, nil)
	if len(merged) != 1 || merged[0].ID != "evo-goal-1" {
		t.Fatalf("最小 ID 保留失败: %v", merged)
	}
	if !sort.SliceIsSorted(merged, func(i, j int) bool { return merged[i].ID < merged[j].ID }) {
		t.Fatalf("合并输出未按 ID 排序")
	}
}
