package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/interaction"
)

// syncDurableHistoryLocked 把内存中的五类历史追加到既有持久化账本
// （rsi_evolution_history）。状态快照仍只做 UI 摘要并保留 40/20 裁剪；
// 分页查询、谱系定位、授权核实与回退指针均以该账本为准。调用方持有 o.mu。
func (o *rsiOrchestrator) syncDurableHistoryLocked() error {
	if o == nil || o.evolutionStore == nil || o.simulationFixtures {
		return nil
	}
	store := o.evolutionStore.HistoryStore()
	if store == nil {
		return nil
	}
	ctx := context.Background()
	entries := make([]interaction.EvolutionHistoryEntry, 0, len(o.cycleHistory)+len(o.reflectionHistory)+len(o.selfControlHistory)+len(o.capabilities)+len(o.toolRankingHistory)+1)

	for _, rec := range o.cycleHistory {
		refID := strings.TrimSpace(rec.CycleID)
		if refID == "" {
			continue
		}
		var parents []string
		if cand, err := o.evolutionStore.Get(rec.CandidateID); err == nil {
			parents = cand.ParentIDs
		}
		payload, err := json.Marshal(rec)
		if err != nil {
			return fmt.Errorf("encode cycle history %s: %w", refID, err)
		}
		entries = append(entries, interaction.EvolutionHistoryEntry{
			Kind:            interaction.EvolutionHistoryKindCycle,
			SpaceID:         rec.SpaceID,
			GoalID:          rec.GoalID,
			TargetID:        rec.TargetID,
			RefID:           refID,
			ParentIDs:       parents,
			ApprovalID:      rec.ApprovalID,
			PreAuthID:       rec.PreAuthID,
			ActorID:         rec.DecisionSigner,
			ChampionVersion: rec.Champion.Version,
			ChampionDigest:  rec.Champion.Digest,
			PayloadJSON:     string(payload),
			CreatedAt:       recordedTimeOrNow(rec.RecordedAt),
		})
	}

	for _, rec := range o.reflectionHistory {
		refID := strings.TrimSpace(rec.ID)
		if refID == "" {
			refID = "reflection:" + strings.TrimSpace(rec.ScopeKey) + "@" + strings.TrimSpace(rec.RecordedAt)
		}
		spaceID, _, _ := strings.Cut(rec.ScopeKey, "|")
		payload, err := json.Marshal(rec)
		if err != nil {
			return fmt.Errorf("encode reflection history %s: %w", refID, err)
		}
		entries = append(entries, interaction.EvolutionHistoryEntry{
			Kind:        interaction.EvolutionHistoryKindReflection,
			SpaceID:     spaceID,
			RefID:       refID,
			PayloadJSON: string(payload),
			CreatedAt:   recordedTimeOrNow(rec.RecordedAt),
		})
	}

	for _, rec := range o.selfControlHistory {
		refID := strings.TrimSpace(rec.InvocationID)
		if refID == "" {
			refID = "self-control:" + strings.TrimSpace(rec.Key) + "@" + strings.TrimSpace(rec.RecordedAt)
		}
		payload, err := json.Marshal(rec)
		if err != nil {
			return fmt.Errorf("encode self-control history %s: %w", refID, err)
		}
		entries = append(entries, interaction.EvolutionHistoryEntry{
			Kind:        interaction.EvolutionHistoryKindSelfControl,
			RefID:       refID,
			ActorID:     rec.ActorID,
			PayloadJSON: string(payload),
			CreatedAt:   recordedTimeOrNow(rec.RecordedAt),
		})
	}

	for _, rec := range o.capabilities {
		refID := strings.TrimSpace(rec.RequestID)
		if refID == "" {
			refID = strings.TrimSpace(rec.PluginKey) + "@" + strings.TrimSpace(rec.Version)
		}
		payload, err := json.Marshal(rec)
		if err != nil {
			return fmt.Errorf("encode capability history %s: %w", refID, err)
		}
		entries = append(entries, interaction.EvolutionHistoryEntry{
			Kind:        interaction.EvolutionHistoryKindCapability,
			TargetID:    rec.Capability,
			RefID:       refID,
			ActorID:     rec.PublisherID,
			PayloadJSON: string(payload),
			CreatedAt:   recordedTimeOrNow(rec.RecordedAt),
		})
	}

	for i := range o.toolRankingHistory {
		state := o.toolRankingHistory[i]
		version := strings.TrimSpace(state.Version)
		if version == "" {
			continue
		}
		payload, err := json.Marshal(state)
		if err != nil {
			return fmt.Errorf("encode tool ranking history %s: %w", version, err)
		}
		entries = append(entries, interaction.EvolutionHistoryEntry{
			Kind:            interaction.EvolutionHistoryKindToolRanking,
			TargetID:        interaction.ToolRankingStrategyTarget,
			RefID:           version,
			ChampionVersion: state.ChampionVersion,
			ChampionDigest:  state.ChampionDigest,
			PayloadJSON:     string(payload),
			CreatedAt:       time.Now().UTC(),
		})
	}
	if active := o.toolRankingActive; active != nil {
		version := strings.TrimSpace(active.Version)
		if version != "" {
			payload, err := json.Marshal(*active)
			if err != nil {
				return fmt.Errorf("encode tool ranking active %s: %w", version, err)
			}
			entries = append(entries, interaction.EvolutionHistoryEntry{
				Kind:            interaction.EvolutionHistoryKindToolRanking,
				TargetID:        interaction.ToolRankingStrategyTarget,
				RefID:           version,
				ChampionVersion: active.ChampionVersion,
				ChampionDigest:  active.ChampionDigest,
				PayloadJSON:     string(payload),
				CreatedAt:       time.Now().UTC(),
			})
		}
	}

	var errs []error
	for _, entry := range entries {
		if err := store.Append(ctx, entry); err != nil {
			errs = append(errs, err)
		}
	}
	for _, kind := range []string{
		interaction.EvolutionHistoryKindCycle,
		interaction.EvolutionHistoryKindReflection,
		interaction.EvolutionHistoryKindSelfControl,
		interaction.EvolutionHistoryKindCapability,
		interaction.EvolutionHistoryKindToolRanking,
	} {
		if _, err := store.Prune(ctx, kind, interaction.EvolutionHistoryRetainLimit(kind), o.durableHistoryProtectedRefsLocked(kind)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// durableHistoryProtectedRefsLocked 返回裁剪时必须保留的记录：各类最新一条，
// toolRanking 额外保住当前生效版本、其 Previous 回退指针与 champion 身份。
func (o *rsiOrchestrator) durableHistoryProtectedRefsLocked(kind string) []string {
	switch kind {
	case interaction.EvolutionHistoryKindCycle:
		protected := make([]string, 0, 4)
		if n := len(o.cycleHistory); n > 0 {
			protected = append(protected, o.cycleHistory[n-1].CycleID)
		}
		activeCandidates := o.durableActiveCandidateRefsLocked()
		for _, rec := range o.cycleHistory {
			if _, ok := activeCandidates[strings.TrimSpace(rec.CandidateID)]; ok {
				protected = append(protected, strings.TrimSpace(rec.CycleID))
			}
		}
		return dedupeNonEmpty(protected)
	case interaction.EvolutionHistoryKindReflection:
		if n := len(o.reflectionHistory); n > 0 {
			return []string{reflectionHistoryRefID(o.reflectionHistory[n-1])}
		}
	case interaction.EvolutionHistoryKindSelfControl:
		if n := len(o.selfControlHistory); n > 0 {
			return []string{selfControlHistoryRefID(o.selfControlHistory[n-1])}
		}
	case interaction.EvolutionHistoryKindCapability:
		if n := len(o.capabilities); n > 0 {
			return []string{capabilityHistoryRefID(o.capabilities[n-1])}
		}
	case interaction.EvolutionHistoryKindToolRanking:
		protected := make([]string, 0, 3)
		if active := o.toolRankingActive; active != nil {
			protected = append(protected, active.Version, active.Snapshot.Previous, active.ChampionVersion)
		}
		if n := len(o.toolRankingHistory); n > 0 {
			protected = append(protected, o.toolRankingHistory[n-1].Version)
		}
		return dedupeNonEmpty(protected)
	}
	return nil
}

func reflectionHistoryRefID(rec RSIReflectionRecord) string {
	if id := strings.TrimSpace(rec.ID); id != "" {
		return id
	}
	return "reflection:" + strings.TrimSpace(rec.ScopeKey) + "@" + strings.TrimSpace(rec.RecordedAt)
}

func selfControlHistoryRefID(rec RSISelfControlRecord) string {
	if id := strings.TrimSpace(rec.InvocationID); id != "" {
		return id
	}
	return "self-control:" + strings.TrimSpace(rec.Key) + "@" + strings.TrimSpace(rec.RecordedAt)
}

func capabilityHistoryRefID(rec RSICapabilityRecord) string {
	if id := strings.TrimSpace(rec.RequestID); id != "" {
		return id
	}
	return strings.TrimSpace(rec.PluginKey) + "@" + strings.TrimSpace(rec.Version)
}

func (o *rsiOrchestrator) durableActiveCandidateRefsLocked() map[string]struct{} {
	refs := make(map[string]struct{})
	add := func(raw string) {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			refs[trimmed] = struct{}{}
		}
	}
	for _, binding := range o.pluginActiveBindings {
		add(binding.CandidateID)
		add(binding.RuntimeCandidateID)
		add(binding.ChampionVersion)
	}
	for _, binding := range o.skillActiveBindings {
		add(binding.CandidateID)
		add(binding.ChampionVersion)
	}
	return refs
}

func dedupeNonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func recordedTimeOrNow(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Now().UTC()
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC()
		}
	}
	return time.Now().UTC()
}

// resolveDurableToolRankingState 供重启后的绑定恢复按版本取回历史快照；
// 内存历史被快照裁剪到 20 条后，这是唯一能找回更早回退源的路径。
func (o *rsiOrchestrator) resolveDurableToolRankingState(ctx context.Context, version string) (RSIToolRankingBindingState, bool, error) {
	if o == nil || o.evolutionStore == nil {
		return RSIToolRankingBindingState{}, false, nil
	}
	store := o.evolutionStore.HistoryStore()
	if store == nil {
		return RSIToolRankingBindingState{}, false, nil
	}
	payload, _, _, found, err := store.ResolvePayload(ctx, interaction.EvolutionHistoryKindToolRanking, version)
	if err != nil {
		return RSIToolRankingBindingState{}, false, err
	}
	if !found {
		return RSIToolRankingBindingState{}, false, nil
	}
	var state RSIToolRankingBindingState
	if err := json.Unmarshal([]byte(payload), &state); err != nil {
		return RSIToolRankingBindingState{}, false, fmt.Errorf("decode durable tool ranking %s: %w", version, err)
	}
	return state, true, nil
}

func (o *rsiOrchestrator) toolRankingHistoryStateLocked(version string) (RSIToolRankingBindingState, bool) {
	for i := len(o.toolRankingHistory) - 1; i >= 0; i-- {
		if strings.TrimSpace(o.toolRankingHistory[i].Version) == version {
			return o.toolRankingHistory[i], true
		}
	}
	return RSIToolRankingBindingState{}, false
}
