package main

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	coresystem "github.com/u-ai/backend/internal/system"
)

func (o *rsiOrchestrator) Status(ctx context.Context, spaceID string) (RSIStatusResponse, error) {
	if o == nil || strings.TrimSpace(spaceID) == "" {
		return RSIStatusResponse{}, errors.New("rsi: authenticated space is required for status")
	}
	if err := ctx.Err(); err != nil {
		return RSIStatusResponse{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	settingsView, err := o.inspectSelfControlLocked("")
	if err != nil {
		return RSIStatusResponse{}, err
	}
	goals, err := o.evolutionStore.ListGoals(ctx, spaceID, "", 50, 0)
	if err != nil {
		return RSIStatusResponse{}, err
	}
	var catalog []coresystem.SettingDescriptor
	if o.settingsCatalog != nil {
		catalog = o.settingsCatalog.List()
	}
	pendingApprovals, err := o.listPendingApprovalsLocked(spaceID)
	if err != nil {
		return RSIStatusResponse{}, err
	}
	cycles := make([]RSICycleRecord, 0)
	for _, cycle := range o.cycleHistory {
		if cycle.SpaceID == spaceID {
			cycles = append(cycles, cycle)
		}
	}
	reflections := make([]RSIReflectionRecord, 0)
	for _, reflection := range o.reflectionHistory {
		owner, _, found := strings.Cut(reflection.ScopeKey, "|")
		if found && owner == spaceID {
			reflections = append(reflections, reflection)
		}
	}
	breakers := o.currentBreakersLocked()
	openBreakers := 0
	for _, breaker := range breakers {
		if breaker.State == promotionlifecycle.BreakerOpen {
			openBreakers++
		}
	}
	openBreakerCount := openBreakers
	var packageSnapshots []acquisition.PackageSnapshotView
	if o.kernelContainer != nil && o.kernelContainer.AcquisitionProvisioner != nil {
		if store := o.kernelContainer.AcquisitionProvisioner.PackageSnapshots(); store != nil {
			packageSnapshots = store.AllViews()
		}
	}
	var metaSnapshot *RSIMetaSnapshot
	if o.metaController != nil {
		snapshot := o.metaController.Snapshot()
		metaSnapshot = &snapshot
	}
	return RSIStatusResponse{
		ScopeLimitations:   []string{"Unscoped champion, breaker, self-control and capability histories are unavailable in space-scoped status"},
		Breakers:           breakers,
		OpenBreakerCount:   &openBreakerCount,
		Ready:              true,
		ChampionRevision:   o.championTable.CurrentRevision(),
		EvolutionCount:     o.evolutionStore.CountForSpace(spaceID),
		Goals:              goals,
		AutoReflectEnabled: o.IsAutoReflectEnabled(),
		AutoEvolveEnabled:  o.IsAutoEvolveEnabled(),
		CycleHistory:       cycles,
		ReflectionHistory:  reflections,
		SelfSettings:       settingsView,
		SettingCatalog:     catalog,
		PendingApprovals:   pendingApprovals,
		RecoveryDrifts:     append([]RSIRecoveryDrift(nil), o.recoveryDrifts...),
		RollbackStates:     o.rollbackStatesLocked(),
		StateRevision:      o.stateRevision,
		PackageSnapshots:   packageSnapshots,
		Meta:               metaSnapshot,
	}, nil
}

func (o *rsiOrchestrator) rollbackStatesLocked() []RSIRollbackState {
	if o == nil {
		return nil
	}
	targets := make(map[string]struct{})
	for targetID := range o.championHistory {
		targets[targetID] = struct{}{}
	}
	for targetID := range o.pluginActiveBindings {
		targets[targetID] = struct{}{}
	}
	for targetID := range o.skillActiveBindings {
		targets[targetID] = struct{}{}
	}
	if o.toolRankingActive != nil {
		targets[interaction.ToolRankingStrategyTarget] = struct{}{}
	}
	if o.strategyLoader != nil {
		active, _ := o.strategyLoader.Snapshot()
		for targetID := range active {
			targets[targetID] = struct{}{}
		}
		dedicatedActive, _ := o.strategyLoader.DedicatedSnapshot()
		for targetID := range dedicatedActive {
			targets[targetID] = struct{}{}
		}
	}
	ids := make([]string, 0, len(targets))
	for targetID := range targets {
		ids = append(ids, targetID)
	}
	sort.Strings(ids)
	out := make([]RSIRollbackState, 0, len(ids))
	for _, targetID := range ids {
		champ, found := o.championTable.Lookup(targetID)
		recorded, comparable := o.promotedBindingChampionLocked(targetID, champ)
		prior := len(o.championHistory[targetID])
		state := RSIRollbackState{
			TargetID:        targetID,
			PriorSnapshots:  prior,
			BindingModified: found && comparable && recorded != champ.Version,
		}
		if found {
			state.ChampionVersion = champ.Version
		}
		state.Available = found && prior > 0 && !state.BindingModified
		out = append(out, state)
	}
	return out
}
