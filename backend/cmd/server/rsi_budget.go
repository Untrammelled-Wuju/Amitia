package main

import (
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/interaction"
	"strings"
)

// SetBudgetUsageSimulator 注入模拟模型用量：返回值即单次周期占用的预算单位。
// 生产默认每次周期预留 1 单位；测试可用它模拟真实 token/调用成本。
func (o *rsiOrchestrator) SetBudgetUsageSimulator(fn func(RSIEvolutionCycleRequest) int) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.budgetUsageFn = fn
	o.mu.Unlock()
}

// UpdateEvolutionBudgetLimit 调整某个层级（用户/目标/轮次/全局硬上限）的限额。
// 提高限额后，此前因预算耗尽被暂停的周期可恢复；降低限额不得低于已提交用量。
func (o *rsiOrchestrator) UpdateEvolutionBudgetLimit(scope interaction.BudgetScope, limit int) (interaction.EvolutionBudgetAccount, error) {
	if o == nil || o.budgetLedger == nil {
		return interaction.EvolutionBudgetAccount{}, errors.New("rsi: budget ledger unavailable")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	account, err := o.budgetLedger.SetLimit(scope, limit)
	if err != nil {
		return interaction.EvolutionBudgetAccount{}, err
	}
	if err := o.persistStateLocked(); err != nil {
		return interaction.EvolutionBudgetAccount{}, err
	}
	return account, nil
}

// EvolutionBudgetAccount 返回指定层级的累计预算账户，供状态展示与审计。
func (o *rsiOrchestrator) EvolutionBudgetAccount(scope interaction.BudgetScope) (interaction.EvolutionBudgetAccount, bool) {
	if o == nil || o.budgetLedger == nil {
		return interaction.EvolutionBudgetAccount{}, false
	}
	return o.budgetLedger.Account(scope)
}

func rsiBudgetScopes(spaceID, targetKind, targetID, objective, approverID string) (user, target, round, global interaction.BudgetScope) {
	cleanSpace := strings.TrimSpace(spaceID)
	cleanApprover := strings.TrimSpace(approverID)
	if cleanApprover == "" {
		cleanApprover = "anonymous"
	}
	user = interaction.BudgetScope{Kind: interaction.BudgetScopeUser, Key: cleanSpace + "\x00" + cleanApprover}
	target = interaction.BudgetScope{Kind: interaction.BudgetScopeTarget, Key: strings.TrimSpace(targetKind) + "\x00" + strings.TrimSpace(targetID)}
	round = interaction.BudgetScope{Kind: interaction.BudgetScopeRound, Key: target.Key + "\x00" + strings.TrimSpace(objective)}
	global = interaction.BudgetScope{Kind: interaction.BudgetScopeGlobal, Key: "rsi"}
	return user, target, round, global
}

// reserveEvolutionBudget 在周期真正开始前跨四个层级原子预留。用户层级默认
// 不设上限（limit=0），目标与轮次沿用本次请求额度，全局使用硬上限。
func (o *rsiOrchestrator) reserveEvolutionBudget(cycleID, spaceID, targetKind, targetID, objective, approverID string, req RSIEvolutionCycleRequest, cost int) (string, error) {
	if o == nil || o.budgetLedger == nil {
		return "", errors.New("rsi: budget ledger unavailable")
	}
	if cost <= 0 {
		cost = 1
	}
	limit := req.BudgetLimit
	if limit <= 0 {
		limit = rsiBudgetDefaultLimit
	}
	user, target, round, global := rsiBudgetScopes(spaceID, targetKind, targetID, objective, approverID)
	reservationID := "budget:" + cycleID
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, err := o.budgetLedger.EnsureAccount(user, 0); err != nil {
		return "", fmt.Errorf("rsi: register user budget: %w", err)
	}
	if _, err := o.budgetLedger.EnsureAccount(target, limit); err != nil {
		return "", fmt.Errorf("rsi: register target budget: %w", err)
	}
	if _, err := o.budgetLedger.EnsureAccount(round, limit); err != nil {
		return "", fmt.Errorf("rsi: register round budget: %w", err)
	}
	if _, err := o.budgetLedger.EnsureAccount(global, rsiBudgetHardLimit); err != nil {
		return "", fmt.Errorf("rsi: register global budget: %w", err)
	}
	entries := []interaction.BudgetReservationEntry{
		{Scope: user, Amount: cost},
		{Scope: target, Amount: cost},
		{Scope: round, Amount: cost},
		{Scope: global, Amount: cost},
	}
	if err := o.budgetLedger.Reserve(reservationID, entries); err != nil {
		return "", err
	}
	if err := o.persistStateLocked(); err != nil {
		// 预留已落账本但快照未持久化：回滚内存预留，避免重启后永久占用。
		_ = o.budgetLedger.Settle(reservationID, interaction.BudgetSettlementRelease, 0)
		return "", fmt.Errorf("rsi: persist budget reservation: %w", err)
	}
	return reservationID, nil
}

// settleEvolutionBudget 结束预留并持久化。结算失败只回报错误，不回滚账本：
// 账本已反映真实占用，回滚反而会制造超额可用。
func (o *rsiOrchestrator) settleEvolutionBudget(reservationID string, mode interaction.BudgetSettlementMode, actual int) error {
	if o == nil || o.budgetLedger == nil {
		return errors.New("rsi: budget ledger unavailable")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.budgetLedger.Settle(reservationID, mode, actual); err != nil {
		return err
	}
	if err := o.persistStateLocked(); err != nil {
		return fmt.Errorf("rsi: persist budget settlement: %w", err)
	}
	return nil
}
