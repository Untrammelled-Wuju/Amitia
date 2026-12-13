package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	"strings"
)

func (o *rsiOrchestrator) RollbackChampion(ctx context.Context, req RSIRollbackRequest) (RSIRollbackResponse, error) {
	if o == nil {
		return RSIRollbackResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIRollbackResponse{}, err
	}
	targetID := strings.TrimSpace(req.TargetID)
	if targetID == "" {
		targetID = rsiProviderDefault
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.rollbackChampionLocked(targetID, req.Reason, req.ExpectedRevision, true)
}

// rollbackChampionLocked 是策略/Skill/插件/排序策略共用回退入口。expectedRev
// 非空时先做 champion revision CAS；bindingRecorded 与当前 champion 不一致
// 说明用户在此之后又显式改过绑定，回退必须拒绝而不是用陈旧历史覆盖它。
// explicit=true 仅由用户发起的撤销/恢复默认置位，用于递增用户覆盖计数。
func (o *rsiOrchestrator) rollbackChampionLocked(targetID, reason string, expectedRev *uint64, explicit bool) (RSIRollbackResponse, error) {
	history := o.championHistory[targetID]
	if len(history) == 0 {
		return RSIRollbackResponse{}, fmt.Errorf("%w: no prior champion snapshot for %s", promotioncore.ErrPromotionSnapshot, targetID)
	}
	prevRev := o.championTable.CurrentRevision()
	if expectedRev != nil && prevRev != *expectedRev {
		return RSIRollbackResponse{}, fmt.Errorf("%w: champion revision changed: expected %d, actual %d", interaction.ErrEvolutionVersion, *expectedRev, prevRev)
	}
	prev := history[len(history)-1]
	current, found := o.championTable.Lookup(targetID)
	if !found {
		return RSIRollbackResponse{}, fmt.Errorf("%w: current champion missing for %s", promotioncore.ErrPromotionSnapshot, targetID)
	}
	if recorded, comparable := o.promotedBindingChampionLocked(targetID, current); comparable && recorded != current.Version {
		return RSIRollbackResponse{}, fmt.Errorf("%w: 目标 %s 的活跃绑定已被显式修改（champion=%s，绑定=%s），拒绝回退以避免覆盖后续修改", interaction.ErrEvolutionVersion, targetID, current.Version, recorded)
	}
	if err := o.championTable.Switch(prevRev, prev); err != nil {
		return RSIRollbackResponse{}, err
	}
	if bindingErr := o.rollbackPromotedBindingLocked(targetID); bindingErr != nil {
		restoreErr := o.championTable.Switch(o.championTable.CurrentRevision(), current)
		persistErr := o.persistStateLocked()
		return RSIRollbackResponse{}, errors.Join(bindingErr, restoreErr, persistErr)
	}
	o.championHistory[targetID] = history[:len(history)-1]
	if explicit {
		o.userOverrideGeneration[targetID]++
	}
	if err := o.persistStateLocked(); err != nil {
		return RSIRollbackResponse{}, err
	}
	return RSIRollbackResponse{
		PreviousRevision: prevRev,
		ChampionRevision: o.championTable.CurrentRevision(),
		Restored:         prev,
		Reason:           strings.TrimSpace(reason),
	}, nil
}

// promotedBindingChampionLocked 回读目标上真实生效的绑定所记录的 champion
// 身份。comparable=false 表示该绑定没有记录 champion 身份（旧数据或直接应用
// 路径），此时无法核实漂移，按既有兼容语义放行；一旦记录过身份则必须一致。
func (o *rsiOrchestrator) promotedBindingChampionLocked(targetID string, champ promotioncore.Champion) (string, bool) {
	if o == nil {
		return "", false
	}
	switch o.promotionKindLocked(targetID) {
	case "toolranking":
		if o.toolRankingActive == nil {
			return "", false
		}
		return o.toolRankingActive.ChampionVersion, o.toolRankingActive.ChampionVersion != ""
	case "strategy":
		if o.strategyLoader == nil {
			return "", false
		}
		if cfg, ok := o.strategyLoader.Active(targetID); ok {
			return cfg.Version, cfg.Version != ""
		}
		if cfg, ok := o.strategyLoader.ActiveDedicated(targetID); ok {
			return cfg.Version, cfg.Version != ""
		}
		return "", false
	case "plugin":
		binding, ok := o.pluginActiveBindings[targetID]
		if !ok {
			return "", false
		}
		return binding.ChampionVersion, binding.ChampionVersion != ""
	case "skill":
		binding, ok := o.skillActiveBindings[targetID]
		if !ok {
			return "", false
		}
		return binding.ChampionVersion, binding.ChampionVersion != ""
	default:
		return "", false
	}
}

func (o *rsiOrchestrator) ResetBreaker(ctx context.Context, req RSIBreakerResetRequest) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	scopeKey := strings.TrimSpace(req.ScopeKey)
	if scopeKey == "" {
		scopeKey = rsiScopeKeyDefault
	}
	serviceID := strings.TrimSpace(req.ServiceID)
	if serviceID == "" {
		serviceID = rsiServiceDefault
	}
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = rsiProviderDefault
	}
	if err := o.breakerTable.Reset(scopeKey, serviceID, providerID); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.persistStateLocked()
}
