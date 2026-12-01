//go:build rsi_evolve

package interaction

import (
	"fmt"
	"strings"
)

const StopStateCount = 5

type StopState string

const (
	StopStateRunning       StopState = "running"
	StopStateStopping      StopState = "stopping"
	StopStateStopped       StopState = "stopped"
	StopStateBudgetLimited StopState = "budget_limited"
	StopStateCancelled     StopState = "cancelled"
)

type StopSignalKind string

const (
	StopSignalKindCancel StopSignalKind = "cancel"
	StopSignalKindStop   StopSignalKind = "stop"
	StopSignalKindBudget StopSignalKind = "budget"
)

type StopSignal struct {
	Kind   StopSignalKind
	Reason string
}

func StopStateKnown(state StopState) bool {
	switch state {
	case StopStateRunning, StopStateStopping, StopStateStopped, StopStateBudgetLimited, StopStateCancelled:
		return true
	}
	return false
}

func StopStateTerminal(state StopState) bool {
	switch state {
	case StopStateStopped, StopStateBudgetLimited, StopStateCancelled:
		return true
	}
	return false
}

func StopSignalKnown(kind StopSignalKind) bool {
	switch kind {
	case StopSignalKindCancel, StopSignalKindStop, StopSignalKindBudget:
		return true
	}
	return false
}

func (s StopSignal) Validate() error {
	if strings.TrimSpace(s.Reason) == "" {
		return fmt.Errorf("%w: 停止信号缺少原因", ErrEvolutionStopSignal)
	}
	if !StopSignalKnown(s.Kind) {
		return fmt.Errorf("%w: 未知信号类型 %q", ErrEvolutionStopSignal, s.Kind)
	}
	return nil
}

func ApplyStopSignal(state StopState, signal StopSignal) (StopState, bool, error) {
	if !StopStateKnown(state) {
		return state, false, fmt.Errorf("%w: 未知停止状态 %q", ErrEvolutionStopSignal, state)
	}
	if err := signal.Validate(); err != nil {
		return state, false, err
	}
	if StopStateTerminal(state) {
		return state, false, nil
	}
	switch signal.Kind {
	case StopSignalKindCancel:
		return StopStateCancelled, true, nil
	case StopSignalKindBudget:
		return StopStateBudgetLimited, true, nil
	case StopSignalKindStop:
		if state == StopStateRunning {
			return StopStateStopping, true, nil
		}
		if state == StopStateStopping {
			return state, false, nil
		}
	}
	return state, false, fmt.Errorf("%w: 信号 %q 不支持状态 %q", ErrEvolutionStopSignal, signal.Kind, state)
}
