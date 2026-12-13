package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/interaction"
	coresystem "github.com/u-ai/backend/internal/system"
)

const rsiBudgetGlobalLimitSettingKey = "rsi.budget.global_limit"

var errRSIBudgetLimitInvalid = errors.New("rsi: budget limit must be a non-negative integer")

func rsiGlobalBudgetScope() interaction.BudgetScope {
	return interaction.BudgetScope{Kind: interaction.BudgetScopeGlobal, Key: "rsi"}
}

func (o *rsiOrchestrator) registerBudgetSettingConsumer() error {
	if o == nil || o.settingsCatalog == nil {
		return errors.New("rsi: settings catalog unavailable")
	}
	if err := o.settingsCatalog.RegisterDescriptor(coresystem.SettingDescriptor{
		Key:             rsiBudgetGlobalLimitSettingKey,
		ValueType:       "integer",
		Scope:           "global",
		Risk:            "high",
		Writable:        true,
		Owner:           "rsi.runtime",
		Consumer:        "rsi.budget_hard_limit",
		Description:     "Global hard limit for RSI evolution experiment budget units",
		RuntimeConsumed: true,
	}); err != nil {
		return err
	}
	return o.settingsCatalog.RegisterConsumer(rsiBudgetGlobalLimitSettingKey, coresystem.SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			limit, err := parseRSIBudgetLimit(value)
			if err != nil {
				return err
			}
			_, err = o.UpdateEvolutionBudgetLimit(rsiGlobalBudgetScope(), limit)
			return err
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			account, ok := o.EvolutionBudgetAccount(rsiGlobalBudgetScope())
			if !ok {
				return strconv.Itoa(rsiBudgetHardLimit), true, nil
			}
			return strconv.Itoa(account.Limit), true, nil
		},
	})
}

func parseRSIBudgetLimit(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	limit, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", errRSIBudgetLimitInvalid, raw)
	}
	if limit < 0 {
		return 0, fmt.Errorf("%w: %d", errRSIBudgetLimitInvalid, limit)
	}
	return limit, nil
}

type RSIBudgetSettingResult struct {
	WriteStatus string                             `json:"writeStatus"`
	Account     interaction.EvolutionBudgetAccount `json:"account"`
	Applied     coresystem.SettingApplyResult      `json:"applied"`
}

func (o *rsiOrchestrator) UpdateGlobalBudgetLimitSetting(ctx context.Context, limit int, expectedRevision *int64) (RSIBudgetSettingResult, error) {
	if o == nil || o.settingsStore == nil {
		return RSIBudgetSettingResult{}, errors.New("rsi: settings store unavailable")
	}
	if limit < 0 {
		return RSIBudgetSettingResult{}, fmt.Errorf("%w: %d", errRSIBudgetLimitInvalid, limit)
	}
	value := strconv.Itoa(limit)
	plan := coresystem.SettingPlan{Key: rsiBudgetGlobalLimitSettingKey, TargetValue: value}
	if expectedRevision != nil {
		plan.ExpectedRevision = *expectedRevision
	} else {
		snapshot, err := coresystem.InspectSetting(o.settingsStore, rsiBudgetGlobalLimitSettingKey)
		if err != nil {
			return RSIBudgetSettingResult{}, err
		}
		plan.ExpectedRevision = snapshot.Revision
	}
	var hooks coresystem.SettingApplyHooks
	if o.settingsCatalog != nil {
		hooks = coresystem.SettingApplyHooks{
			NotifyApplied:     o.settingsCatalog.NotifyApplied,
			ReadConsumerState: o.settingsCatalog.ReadConsumerState,
		}
	}
	applied, err := coresystem.ApplySettingPlanAndConsume(ctx, o.settingsStore, plan, hooks)
	result := RSIBudgetSettingResult{WriteStatus: applied.WriteStatus, Applied: applied}
	if err != nil {
		return result, err
	}
	account, _ := o.EvolutionBudgetAccount(rsiGlobalBudgetScope())
	result.Account = account
	return result, nil
}

type RSIBudgetScopeView struct {
	Scope     interaction.BudgetScope `json:"scope"`
	Limit     int                     `json:"limit"`
	Used      int                     `json:"used"`
	Reserved  int                     `json:"reserved"`
	Remaining int                     `json:"remaining"`
	Revision  int64                   `json:"revision"`
	Defaulted bool                    `json:"defaulted,omitempty"`
}

type RSIBudgetSnapshot struct {
	Global       RSIBudgetScopeView        `json:"global"`
	User         *RSIBudgetScopeView       `json:"user,omitempty"`
	Target       *RSIBudgetScopeView       `json:"target,omitempty"`
	Round        *RSIBudgetScopeView       `json:"round,omitempty"`
	Scopes       []interaction.BudgetScope `json:"scopes"`
	SettingKey   string                    `json:"settingKey,omitempty"`
	SettingValue string                    `json:"settingValue,omitempty"`
}

func (o *rsiOrchestrator) BudgetSnapshot(ctx context.Context, spaceID, targetKind, targetID, objective, approverID string) (RSIBudgetSnapshot, error) {
	if o == nil || o.budgetLedger == nil {
		return RSIBudgetSnapshot{}, errors.New("rsi: budget ledger unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIBudgetSnapshot{}, err
	}
	user, target, round, global := rsiBudgetScopes(spaceID, targetKind, targetID, objective, approverID)
	snapshot := RSIBudgetSnapshot{Scopes: []interaction.BudgetScope{user, target, round, global}}
	if account, ok := o.budgetLedger.Account(global); ok {
		snapshot.Global = rsiBudgetScopeView(global, account, false)
	} else {
		snapshot.Global = RSIBudgetScopeView{Scope: global, Limit: rsiBudgetHardLimit, Defaulted: true}
	}
	if account, ok := o.budgetLedger.Account(user); ok {
		snapshot.User = budgetScopeViewPtr(user, account, false)
	}
	if account, ok := o.budgetLedger.Account(target); ok {
		snapshot.Target = budgetScopeViewPtr(target, account, false)
	}
	if account, ok := o.budgetLedger.Account(round); ok {
		snapshot.Round = budgetScopeViewPtr(round, account, false)
	}
	if o.settingsStore != nil {
		if value, rev, err := o.settingsStore.Get(rsiBudgetGlobalLimitSettingKey); err == nil && rev > 0 {
			snapshot.SettingKey = rsiBudgetGlobalLimitSettingKey
			snapshot.SettingValue = value
		}
	}
	return snapshot, nil
}

func rsiBudgetScopeView(scope interaction.BudgetScope, account interaction.EvolutionBudgetAccount, defaulted bool) RSIBudgetScopeView {
	remaining := account.Available()
	return RSIBudgetScopeView{
		Scope:     scope,
		Limit:     account.Limit,
		Used:      account.Used,
		Reserved:  account.Reserved,
		Remaining: remaining,
		Revision:  account.Revision,
		Defaulted: defaulted,
	}
}

func budgetScopeViewPtr(scope interaction.BudgetScope, account interaction.EvolutionBudgetAccount, defaulted bool) *RSIBudgetScopeView {
	view := rsiBudgetScopeView(scope, account, defaulted)
	return &view
}

type RSIHistoryRecordView struct {
	Seq             uint64          `json:"seq"`
	Kind            string          `json:"kind"`
	SpaceID         string          `json:"spaceId"`
	GoalID          string          `json:"goalId,omitempty"`
	TargetID        string          `json:"targetId,omitempty"`
	RefID           string          `json:"refId"`
	ParentIDs       []string        `json:"parentIds,omitempty"`
	ApprovalID      string          `json:"approvalId,omitempty"`
	PreAuthID       string          `json:"preAuthId,omitempty"`
	ActorID         string          `json:"actorId,omitempty"`
	ChampionVersion string          `json:"championVersion,omitempty"`
	ChampionDigest  string          `json:"championDigest,omitempty"`
	Payload         json.RawMessage `json:"payload"`
	CreatedAt       string          `json:"createdAt"`
}

type RSIHistoryQuery struct {
	Kind     string
	SpaceID  string
	GoalID   string
	TargetID string
	RefID    string
	Limit    int
	Offset   int
}

func (o *rsiOrchestrator) ListEvolutionHistory(ctx context.Context, query RSIHistoryQuery) ([]RSIHistoryRecordView, int, error) {
	if o == nil || o.evolutionStore == nil {
		return nil, 0, errors.New("rsi: evolution store unavailable")
	}
	store := o.evolutionStore.HistoryStore()
	if store == nil {
		return nil, 0, errors.New("rsi: evolution history unavailable")
	}
	rows, total, err := store.List(ctx, interaction.EvolutionHistoryFilter{
		Kind:     query.Kind,
		SpaceID:  strings.TrimSpace(query.SpaceID),
		GoalID:   strings.TrimSpace(query.GoalID),
		TargetID: strings.TrimSpace(query.TargetID),
		RefID:    strings.TrimSpace(query.RefID),
	}, query.Limit, query.Offset)
	if err != nil {
		return nil, 0, err
	}
	views := make([]RSIHistoryRecordView, 0, len(rows))
	for _, row := range rows {
		parents := make([]string, 0)
		if strings.TrimSpace(row.ParentIDsJSON) != "" {
			if err := json.Unmarshal([]byte(row.ParentIDsJSON), &parents); err != nil {
				return nil, 0, fmt.Errorf("evolution: decode history parents %s/%s: %w", row.Kind, row.RefID, err)
			}
		}
		views = append(views, RSIHistoryRecordView{
			Seq:             row.Seq,
			Kind:            row.Kind,
			SpaceID:         row.SpaceID,
			GoalID:          row.GoalID,
			TargetID:        row.TargetID,
			RefID:           row.RefID,
			ParentIDs:       parents,
			ApprovalID:      row.ApprovalID,
			PreAuthID:       row.PreAuthID,
			ActorID:         row.ActorID,
			ChampionVersion: row.ChampionVersion,
			ChampionDigest:  row.ChampionDigest,
			Payload:         json.RawMessage(row.PayloadJSON),
			CreatedAt:       row.CreatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return views, total, nil
}
