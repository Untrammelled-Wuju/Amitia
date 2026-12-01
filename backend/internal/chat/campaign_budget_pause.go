package chat

import (
	"errors"
	"fmt"
	"time"

	"github.com/u-ai/backend/internal/mindruntime"
)

const (
	BudgetPauseToolAutoAbandon  = 30 * time.Minute
	BudgetPauseModelAutoAbandon = 15 * time.Minute
)

const (
	BudgetPauseReasonToolExhausted   = "budget_paused_tool"
	BudgetPauseReasonModelExhausted  = "budget_paused_model"
	BudgetPauseReasonEffectUncertain = "not_paused_effect_uncertain"
	BudgetPauseReasonNotBudget       = "not_paused_non_budget_error"
	BudgetPauseReasonNoError         = "not_paused_no_error"
)

type PauseDecision struct {
	ShouldPause      bool
	Reason           string
	AutoAbandonAfter time.Duration
}

func (d PauseDecision) After(now time.Time) time.Time {
	if !d.ShouldPause || d.AutoAbandonAfter <= 0 {
		return time.Time{}
	}
	return now.UTC().Add(d.AutoAbandonAfter)
}

func (d PauseDecision) Validate() error {
	if !d.ShouldPause {
		if d.AutoAbandonAfter != 0 {
			return fmt.Errorf("预算暂停决策不一致: 未暂停却带自动放弃时限 %s", d.AutoAbandonAfter)
		}
		if d.Reason == "" {
			return errors.New("预算暂停决策缺少判定原因")
		}
		return nil
	}
	if d.AutoAbandonAfter <= 0 {
		return fmt.Errorf("预算暂停缺少自动放弃时限: %s", d.Reason)
	}
	if d.Reason == "" {
		return errors.New("预算暂停缺少判定原因")
	}
	return nil
}

func DecideBudgetPause(err error) PauseDecision {
	if err == nil {
		return PauseDecision{Reason: BudgetPauseReasonNoError}
	}
	if errors.Is(err, mindruntime.ErrOwnedToolEffectUncertain) {
		return PauseDecision{Reason: BudgetPauseReasonEffectUncertain}
	}
	if errors.Is(err, mindruntime.ErrOwnedToolBudgetExceeded) {
		return PauseDecision{ShouldPause: true, Reason: BudgetPauseReasonToolExhausted, AutoAbandonAfter: BudgetPauseToolAutoAbandon}
	}
	if errors.Is(err, mindruntime.ErrOwnedModelBudgetExceeded) {
		return PauseDecision{ShouldPause: true, Reason: BudgetPauseReasonModelExhausted, AutoAbandonAfter: BudgetPauseModelAutoAbandon}
	}
	return PauseDecision{Reason: BudgetPauseReasonNotBudget}
}

func BudgetPauseError(decision PauseDecision, cause error) error {
	if !decision.ShouldPause {
		return cause
	}
	return fmt.Errorf("chat: 预算暂停 %s（%s 后自动放弃）: %w", decision.Reason, decision.AutoAbandonAfter, cause)
}
