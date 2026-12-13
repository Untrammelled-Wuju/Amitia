package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"sort"
	"strings"
	"time"
)

func (o *rsiOrchestrator) restoreStateLocked() error {
	if o.settingsStore == nil {
		return nil
	}
	raw, rev, err := o.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		return fmt.Errorf("read rsi state: %w", err)
	}
	o.stateRevision = rev
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var state RSIPersistedState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return fmt.Errorf("restore rsi state json: %w", err)
	}
	if len(state.ChampionSnapshot.Entries) > 0 {
		if err := o.championTable.Restore(state.ChampionSnapshot); err != nil {
			return fmt.Errorf("restore rsi champion: %w", err)
		}
	}
	if state.ChampionHistory != nil {
		o.championHistory = state.ChampionHistory
	}
	if len(state.Breakers) > 0 {
		cells := make([]promotionlifecycle.FuseCell, 0, len(state.Breakers))
		for _, b := range state.Breakers {
			cells = append(cells, promotionlifecycle.FuseCell{
				ScopeKey:   b.ScopeKey,
				ServiceID:  b.ServiceID,
				ProviderID: b.ProviderID,
				State:      b.State,
				Reason:     b.Reason,
				Opens:      b.Opens,
			})
		}
		if err := o.breakerTable.Restore(cells); err != nil {
			return fmt.Errorf("restore rsi breakers: %w", err)
		}
	}
	if state.BaselineMetrics.Samples > 0 {
		o.baselineMetrics = state.BaselineMetrics
	}
	o.iterationsUsed = state.IterationsUsed
	if state.BudgetState != nil {
		ledger, err := interaction.RestoreEvolutionBudgetLedger(*state.BudgetState)
		if err != nil {
			return fmt.Errorf("restore rsi budget ledger: %w", err)
		}
		o.budgetLedger = ledger
	} else if o.budgetLedger == nil {
		o.budgetLedger = interaction.NewEvolutionBudgetLedger()
	}
	o.cycleHistory = state.CycleHistory
	o.reflectionHistory = state.ReflectionHistory
	o.selfControlHistory = state.SelfControlHistory
	o.capabilities = state.Capabilities
	if state.ToolRankingHistory != nil {
		o.toolRankingHistory = append([]RSIToolRankingBindingState(nil), state.ToolRankingHistory...)
	}
	if state.PluginActiveBindings != nil {
		o.pluginActiveBindings = state.PluginActiveBindings
	}
	if state.PluginBindingHistory != nil {
		o.pluginBindingHistory = state.PluginBindingHistory
	}
	if state.SkillActiveBindings != nil {
		o.skillActiveBindings = state.SkillActiveBindings
	}
	if state.SkillBindingHistory != nil {
		o.skillBindingHistory = state.SkillBindingHistory
	}
	if o.skillActiveBindings == nil {
		o.skillActiveBindings = make(map[string]RSISkillBindingState)
	}
	if o.skillBindingHistory == nil {
		o.skillBindingHistory = make(map[string][]RSISkillBindingState)
	}
	if state.UserOverrideGenerations != nil {
		o.userOverrideGeneration = state.UserOverrideGenerations
	}
	if o.userOverrideGeneration == nil {
		o.userOverrideGeneration = make(map[string]uint64)
	}
	if state.RecoveryDrifts != nil {
		o.recoveryDrifts = append([]RSIRecoveryDrift(nil), state.RecoveryDrifts...)
	}
	if state.StrategyActive != nil || state.StrategyHistory != nil {
		if o.strategyLoader == nil {
			return errors.New("rsi: strategy loader unavailable for persisted strategy bindings")
		}
		if err := o.strategyLoader.Restore(state.StrategyActive, state.StrategyHistory); err != nil {
			return fmt.Errorf("restore rsi strategy bindings: %w", err)
		}
	}
	if state.StrategyDedicatedActive != nil || state.StrategyDedicatedHistory != nil {
		if o.strategyLoader == nil {
			return errors.New("rsi: strategy loader unavailable for persisted dedicated strategy bindings")
		}
		if err := o.strategyLoader.RestoreDedicated(state.StrategyDedicatedActive, state.StrategyDedicatedHistory); err != nil {
			return fmt.Errorf("restore rsi dedicated strategy bindings: %w", err)
		}
	}
	if len(state.PreAuthorizations) > 0 {
		if o.preAuthorizations == nil {
			o.preAuthorizations = make(map[string]interaction.PreAuthorization, len(state.PreAuthorizations))
		}
		for _, item := range state.PreAuthorizations {
			if err := item.Valid(); err != nil {
				// 持久化内容不可信时直接丢弃该条预授权：撤销等价于不再可用，
				// 绝不让被篡改的授权重新获得自动晋升能力。
				continue
			}
			o.preAuthorizations[item.ID] = item
		}
	}
	if state.ToolRankingActive != nil {
		copied := *state.ToolRankingActive
		o.toolRankingActive = &copied
		if err := o.restoreToolRankingBindingLocked(copied); err != nil {
			return fmt.Errorf("restore rsi tool ranking binding: %w", err)
		}
	}
	for targetID, binding := range o.pluginActiveBindings {
		if strings.TrimSpace(binding.CandidateID) == "" {
			continue
		}
		if strings.TrimSpace(binding.RuntimeCandidateID) == "" || strings.TrimSpace(binding.RuntimeInstanceID) == "" {
			o.recoveryDrifts = append(o.recoveryDrifts, RSIRecoveryDrift{
				TargetID: targetID, Kind: "plugin", ChampionVersion: binding.ChampionVersion,
				ActualDigest: binding.SnapshotHash, Outcome: RSIRecoveryOutcomeUnverified,
				Reason:     "persisted plugin binding has no host runtime identity",
				ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
			})
			delete(o.pluginActiveBindings, targetID)
			continue
		}
		if _, _, err := o.registerPromotedPluginProvider(context.Background(), interaction.EvolutionCandidate{
			ID:              binding.CandidateID,
			TargetKind:      interaction.EvolutionTargetKindPlugin,
			TargetID:        binding.TargetID,
			ArtifactDigest:  binding.ArtifactDigest,
			ContractVersion: binding.ContractVersion,
			EntryPoint:      binding.EntryPoint,
			SnapshotHash:    binding.SnapshotHash,
		}, binding.RuntimeCandidateID, binding.RuntimeInstanceID, binding.SnapshotHash, binding.EntryPoint); err != nil {
			// 宿主未启动/产物丢失时不得留下「已绑定」残影：该条注册判为待核实，
			// 从活跃镜像中移除并保留原始错误链，后续由对账与 Status 暴露。
			o.recoveryDrifts = append(o.recoveryDrifts, RSIRecoveryDrift{
				TargetID: targetID, Kind: "plugin", ChampionVersion: binding.ChampionVersion,
				ActualDigest: binding.SnapshotHash, Outcome: RSIRecoveryOutcomeUnverified,
				Reason:     fmt.Sprintf("plugin host runtime unavailable after restart: %v", err),
				ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
			})
			delete(o.pluginActiveBindings, targetID)
			continue
		}
		if o.kernelContainer != nil {
			o.kernelContainer.InvalidateRouteState()
		}
	}
	return nil
}

func (o *rsiOrchestrator) currentBreakersLocked() []RSIBreakerRecord {
	cells := o.breakerTable.Cells()
	out := make([]RSIBreakerRecord, 0, len(cells))
	for _, cell := range cells {
		if cell.State != promotionlifecycle.BreakerOpen && cell.Opens == 0 {
			continue
		}
		out = append(out, RSIBreakerRecord{
			ScopeKey:   cell.ScopeKey,
			ServiceID:  cell.ServiceID,
			ProviderID: cell.ProviderID,
			State:      cell.State,
			Reason:     cell.Reason,
			Opens:      cell.Opens,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ScopeKey+out[i].ProviderID < out[j].ScopeKey+out[j].ProviderID
	})
	return out
}

func (o *rsiOrchestrator) persistStateLocked() error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	if err := o.promotionFaults.persistenceError; err != nil {
		return err
	}
	if o.settingsStore == nil {
		return nil
	}
	budgetState := o.budgetLedger.State()
	var activeStrategies map[string]interaction.StrategyCandidateConfig
	var historyStrategies map[string][]interaction.StrategyCandidateConfig
	var dedicatedActiveStrategies map[string]interaction.StrategyTargetConfig
	var dedicatedHistoryStrategies map[string][]interaction.StrategyTargetConfig
	if o.strategyLoader != nil {
		activeStrategies, historyStrategies = o.strategyLoader.Snapshot()
		dedicatedActiveStrategies, dedicatedHistoryStrategies = o.strategyLoader.DedicatedSnapshot()
	}
	state := RSIPersistedState{
		ChampionSnapshot:         o.championTable.Snapshot(),
		ChampionHistory:          o.championHistory,
		Breakers:                 o.currentBreakersLocked(),
		BaselineMetrics:          o.baselineMetrics,
		IterationsUsed:           o.iterationsUsed,
		BudgetState:              &budgetState,
		CycleHistory:             trimSliceTail(o.cycleHistory, 40),
		ReflectionHistory:        trimSliceTail(o.reflectionHistory, 40),
		SelfControlHistory:       trimSliceTail(o.selfControlHistory, 40),
		Capabilities:             trimSliceTail(o.capabilities, 40),
		ToolRankingActive:        o.toolRankingActive,
		ToolRankingHistory:       trimSliceTail(o.toolRankingHistory, 20),
		PluginActiveBindings:     o.pluginActiveBindings,
		PluginBindingHistory:     trimPluginBindingHistory(o.pluginBindingHistory),
		SkillActiveBindings:      o.skillActiveBindings,
		SkillBindingHistory:      trimSkillBindingHistory(o.skillBindingHistory),
		StrategyActive:           activeStrategies,
		StrategyHistory:          trimStrategyBindingHistory(historyStrategies),
		StrategyDedicatedActive:  dedicatedActiveStrategies,
		StrategyDedicatedHistory: trimDedicatedStrategyBindingHistory(dedicatedHistoryStrategies),
		UserOverrideGenerations:  o.userOverrideGeneration,
		RecoveryDrifts:           trimSliceTail(o.recoveryDrifts, 40),
		PreAuthorizations:        preAuthorizationSliceLocked(o.preAuthorizations),
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal rsi state: %w", err)
	}
	_, currentRev, err := o.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		return fmt.Errorf("read rsi state revision: %w", err)
	}
	nextRev, err := o.settingsStore.SetWithCAS(rsiStateStorageKey, string(encoded), currentRev)
	if err != nil {
		return fmt.Errorf("persist rsi state cas: %w", err)
	}
	o.stateRevision = nextRev
	// 快照只服务 UI 摘要（上方 40/20 裁剪保留不变）；长期历史与回退源以
	// 持久化账本为准，在此同步追加，失败按原始错误链上报。
	if syncErr := o.syncDurableHistoryLocked(); syncErr != nil {
		return fmt.Errorf("sync rsi durable history: %w", syncErr)
	}
	o.persistenceError = ""
	return nil
}

func trimSliceTail[T any](items []T, limit int) []T {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	return append([]T(nil), items[len(items)-limit:]...)
}

func trimStrategyBindingHistory(history map[string][]interaction.StrategyCandidateConfig) map[string][]interaction.StrategyCandidateConfig {
	if len(history) == 0 {
		return history
	}
	trimmed := make(map[string][]interaction.StrategyCandidateConfig, len(history))
	for targetID, entries := range history {
		trimmed[targetID] = trimSliceTail(entries, rsiPluginBindingHistoryLimit)
	}
	return trimmed
}

func trimDedicatedStrategyBindingHistory(history map[string][]interaction.StrategyTargetConfig) map[string][]interaction.StrategyTargetConfig {
	if len(history) == 0 {
		return history
	}
	trimmed := make(map[string][]interaction.StrategyTargetConfig, len(history))
	for targetID, entries := range history {
		trimmed[targetID] = trimSliceTail(entries, rsiPluginBindingHistoryLimit)
	}
	return trimmed
}

func trimPluginBindingHistory(history map[string][]RSIPluginBindingState) map[string][]RSIPluginBindingState {
	if len(history) == 0 {
		return history
	}
	trimmed := make(map[string][]RSIPluginBindingState, len(history))
	for targetID, entries := range history {
		trimmed[targetID] = trimSliceTail(entries, rsiPluginBindingHistoryLimit)
	}
	return trimmed
}
