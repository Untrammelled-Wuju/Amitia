package main

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/internal/interaction"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
	"sort"
	"strings"
)

// PlanNextRoundCandidates loads persisted search traces for a goal, combines
// them with the active meta policy and the current candidate pool, and returns
// the planner decision that production consumers must apply to the next round.
func (o *rsiOrchestrator) PlanNextRoundCandidates(ctx context.Context, goalID string, historyLimit int) (interaction.EvolutionNextRoundPlan, error) {
	if o == nil || o.evolutionStore == nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: evolution store unavailable")
	}
	if strings.TrimSpace(goalID) == "" {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: goal id is required")
	}
	if historyLimit <= 0 {
		historyLimit = 50
	}
	o.mu.Lock()
	planHook := o.nextRoundPlanHook
	o.mu.Unlock()
	if planHook != nil {
		plan, err := planHook(ctx, goalID)
		if err != nil {
			return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: plan next round candidates: %w", err)
		}
		return plan, nil
	}
	records, _, err := o.evolutionStore.ListSearchTraces(ctx, goalID, historyLimit, 0)
	if err != nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: list search traces: %w", err)
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].CreatedAt.Equal(records[j].CreatedAt) {
			return records[i].RootID < records[j].RootID
		}
		return records[i].CreatedAt.Before(records[j].CreatedAt)
	})
	o.mu.Lock()
	metaController := o.metaController
	o.mu.Unlock()
	if metaController == nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: meta controller unavailable")
	}
	traces := make([]metapolicy.SearchTrace, 0, len(records))
	for _, record := range records {
		traces = append(traces, record.Trace)
	}
	pool := o.evolutionStore.Snapshot()
	plan, err := o.evolutionStore.PlanNextRoundCandidates(ctx, traces, metaController.ActivePolicy(), pool)
	if err != nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: plan next round candidates: %w", err)
	}
	return plan, nil
}

func selectEvolutionBuilder(kind string, ws *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case interaction.EvolutionTargetKindStrategy:
		return interaction.NewEvolutionStrategyBuilder(ws), nil
	case interaction.EvolutionTargetKindSkill:
		return interaction.NewEvolutionSkillBuilder(ws), nil
	case interaction.EvolutionTargetKindPlugin:
		return interaction.NewEvolutionPluginBuilder(ws), nil
	default:
		return nil, fmt.Errorf("%w: unsupported target kind %q", interaction.ErrEvolutionDomain, kind)
	}
}

// selectBuilderForCycle 返回真实构建器；测试可通过 evolutionBuilderForKind
// 注入记录型构建器以断言实际 builder 输入与调用顺序。
func (o *rsiOrchestrator) selectBuilderForCycle(kind string) (interaction.EvolutionBuilder, error) {
	if o == nil {
		return nil, fmt.Errorf("rsi: orchestrator unavailable")
	}
	o.mu.Lock()
	hook := o.evolutionBuilderForKind
	ws := o.evolutionWorkspace
	o.mu.Unlock()
	if hook != nil {
		return hook(kind, ws)
	}
	return selectEvolutionBuilder(kind, ws)
}

// resolveNextRoundSelection 在构建前消费 Meta 的有序候选与预算，产出实际执行
// 选择。Goals 提供候选目标的 space 归属，用于同 scope 判定。
func (o *rsiOrchestrator) resolveNextRoundSelection(ctx context.Context, execution *RSINextRoundExecution, goalID, spaceID, targetKind, targetID string) interaction.NextRoundSelection {
	if o == nil || o.evolutionStore == nil || execution == nil {
		return interaction.NextRoundSelection{}
	}
	goals := make(map[string]interaction.EvolutionGoal)
	if goal, err := o.evolutionStore.GetGoal(ctx, goalID); err == nil {
		goals[goal.ID] = goal
	}
	if listed, err := o.evolutionStore.ListGoals(ctx, spaceID, "", 200, 0); err == nil {
		for _, goal := range listed {
			goals[goal.ID] = goal
		}
	}
	return interaction.SelectNextRoundCandidates(
		execution.CandidateIDs,
		interaction.NextRoundBudget{
			TotalMicro:        execution.TotalCostMicro,
			PerCandidateMicro: execution.PerCandidateCostMicro,
			MaxExpansions:     execution.MaxExpansions,
		},
		o.evolutionStore.Snapshot(),
		goals,
		interaction.NextRoundScope{GoalID: goalID, SpaceID: spaceID, TargetKind: targetKind, TargetID: targetID},
	)
}
