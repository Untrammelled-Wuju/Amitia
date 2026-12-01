//go:build rsi_evolve

package interaction

import (
	"errors"
	"fmt"
	"time"
)

var ErrEvolutionEffectUncertain = errors.New("进化效果不确定，禁止自动重试")

const (
	EvolutionBudgetReasonOK                  = "budget_ok"
	EvolutionBudgetReasonEffectUncertain     = "effect_uncertain"
	EvolutionBudgetReasonStopSignal          = "stop_signal"
	EvolutionBudgetReasonExhausted           = "budget_exhausted"
	EvolutionBudgetReasonAttemptsExhausted   = "attempts_exhausted"
	EvolutionBudgetReasonConsecutiveFailures = "consecutive_failures"
	EvolutionBudgetReasonTransient           = "transient_retry"
	EvolutionBudgetReasonInvalid             = "budget_invalid"
	EvolutionBudgetAbandonHorizon            = 30 * time.Minute
)

type EvolutionBudget struct {
	Limit                  int
	Used                   int
	MaxAttempts            int
	MaxConsecutiveFailures int
	AutoAbandonAfter       time.Duration
	attempts               int
	consecutiveFailures    int
}

func (b EvolutionBudget) Validate() error {
	if b.Limit <= 0 {
		return fmt.Errorf("%w: limit=%d 必须为正", ErrEvolutionBudget, b.Limit)
	}
	if b.Used < 0 || b.Used > b.Limit {
		return fmt.Errorf("%w: used=%d 越界 limit=%d", ErrEvolutionBudget, b.Used, b.Limit)
	}
	if b.MaxAttempts <= 0 {
		return fmt.Errorf("%w: maxAttempts=%d 必须为正", ErrEvolutionBudget, b.MaxAttempts)
	}
	if b.MaxConsecutiveFailures <= 0 {
		return fmt.Errorf("%w: maxConsecutiveFailures=%d 必须为正", ErrEvolutionBudget, b.MaxConsecutiveFailures)
	}
	if b.AutoAbandonAfter <= 0 {
		return fmt.Errorf("%w: autoAbandonAfter=%s 必须为正", ErrEvolutionBudget, b.AutoAbandonAfter)
	}
	if b.attempts < 0 || b.attempts > b.MaxAttempts {
		return fmt.Errorf("%w: attempts=%d 越界 maxAttempts=%d", ErrEvolutionBudget, b.attempts, b.MaxAttempts)
	}
	if b.consecutiveFailures < 0 {
		return fmt.Errorf("%w: consecutiveFailures=%d 必须非负", ErrEvolutionBudget, b.consecutiveFailures)
	}
	return nil
}

func (b EvolutionBudget) Remaining() int {
	if b.Used >= b.Limit {
		return 0
	}
	return b.Limit - b.Used
}

func (b EvolutionBudget) Exhausted() bool {
	return b.Used >= b.Limit
}

func (b EvolutionBudget) AttemptsLeft() int {
	if b.attempts >= b.MaxAttempts {
		return 0
	}
	return b.MaxAttempts - b.attempts
}

func (b EvolutionBudget) AttemptsExhausted() bool {
	return b.attempts >= b.MaxAttempts
}

func (b EvolutionBudget) Attempts() int {
	return b.attempts
}

func (b EvolutionBudget) ConsecutiveFailures() int {
	return b.consecutiveFailures
}

func (b *EvolutionBudget) Consume(n int) error {
	if err := b.Validate(); err != nil {
		return err
	}
	if n <= 0 {
		return fmt.Errorf("%w: consume n=%d 必须为正", ErrEvolutionBudget, n)
	}
	if b.Used+n > b.Limit {
		return fmt.Errorf("%w: 消耗 n=%d 超出剩余 remaining=%d", ErrEvolutionBudget, n, b.Remaining())
	}
	b.Used += n
	return nil
}

func (b *EvolutionBudget) BeginAttempt() error {
	if err := b.Validate(); err != nil {
		return err
	}
	if b.AttemptsExhausted() {
		return fmt.Errorf("%w: 尝试次数已用尽 attempts=%d maxAttempts=%d", ErrEvolutionBudget, b.attempts, b.MaxAttempts)
	}
	b.attempts++
	return nil
}

func (b *EvolutionBudget) RecordSuccess() error {
	if err := b.Validate(); err != nil {
		return err
	}
	b.consecutiveFailures = 0
	return nil
}

func (b *EvolutionBudget) RecordFailure() error {
	if err := b.Validate(); err != nil {
		return err
	}
	b.consecutiveFailures++
	return nil
}

type StopDecision struct {
	Stop      bool
	Retryable bool
	Reason    string
	Deadline  time.Duration
}

func (d StopDecision) DeadlineAt(now time.Time) time.Time {
	if !d.Stop || d.Deadline <= 0 {
		return time.Time{}
	}
	return now.UTC().Add(d.Deadline)
}

func (d StopDecision) Validate() error {
	if d.Reason == "" {
		return fmt.Errorf("%w: 停止决策缺少判定原因", ErrEvolutionBudget)
	}
	if !d.Stop {
		if d.Deadline != 0 {
			return fmt.Errorf("%w: 未停止却带期限 %s reason=%s", ErrEvolutionBudget, d.Deadline, d.Reason)
		}
		return nil
	}
	if d.Deadline <= 0 {
		return fmt.Errorf("%w: 停止必须带期限 reason=%s", ErrEvolutionBudget, d.Reason)
	}
	if d.Retryable {
		return fmt.Errorf("%w: 停止不得同时可重试 reason=%s", ErrEvolutionBudget, d.Reason)
	}
	return nil
}

func evolutionBudgetHorizon(state EvolutionBudget) time.Duration {
	if state.AutoAbandonAfter > 0 {
		return state.AutoAbandonAfter
	}
	return EvolutionBudgetAbandonHorizon
}

func DecideEvolutionBudgetStop(err error, state EvolutionBudget) StopDecision {
	horizon := evolutionBudgetHorizon(state)
	if state.Validate() != nil {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonInvalid, Deadline: horizon}
	}
	if err != nil && errors.Is(err, ErrEvolutionBudget) {
		if state.AttemptsExhausted() && !state.Exhausted() {
			return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonAttemptsExhausted, Deadline: horizon}
		}
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonExhausted, Deadline: horizon}
	}
	if state.Exhausted() {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonExhausted, Deadline: horizon}
	}
	if state.AttemptsExhausted() {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonAttemptsExhausted, Deadline: horizon}
	}
	if state.ConsecutiveFailures() >= state.MaxConsecutiveFailures {
		return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonConsecutiveFailures, Deadline: horizon}
	}
	if err != nil {
		if errors.Is(err, ErrEvolutionEffectUncertain) {
			return StopDecision{Stop: false, Retryable: false, Reason: EvolutionBudgetReasonEffectUncertain}
		}
		if errors.Is(err, ErrEvolutionStopSignal) {
			return StopDecision{Stop: true, Retryable: false, Reason: EvolutionBudgetReasonStopSignal, Deadline: horizon}
		}
		return StopDecision{Stop: false, Retryable: true, Reason: EvolutionBudgetReasonTransient}
	}
	return StopDecision{Stop: false, Retryable: false, Reason: EvolutionBudgetReasonOK}
}
