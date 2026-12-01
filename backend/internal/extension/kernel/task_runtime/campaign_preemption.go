//go:build rsi_experiment

package task_runtime

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var ErrIdlePreemptInput = errors.New("空闲抢占：输入非法")

type IdlePreemptAction string

const (
	IdlePreemptKeep  IdlePreemptAction = "keep"
	IdlePreemptPause IdlePreemptAction = "pause"
	IdlePreemptEvict IdlePreemptAction = "evict"
)

func (a IdlePreemptAction) Valid() bool {
	return a == IdlePreemptKeep || a == IdlePreemptPause || a == IdlePreemptEvict
}

type IdlePreemptClass string

const (
	IdlePreemptClassExperiment IdlePreemptClass = "experiment"
	IdlePreemptClassBackground IdlePreemptClass = "background"
)

func (c IdlePreemptClass) Valid() bool {
	return c == IdlePreemptClassExperiment || c == IdlePreemptClassBackground
}

func (c IdlePreemptClass) rank() int {
	if c == IdlePreemptClassExperiment {
		return 0
	}
	return 1
}

type IdlePreemptPressure string

const (
	IdlePreemptPressureLow      IdlePreemptPressure = "low"
	IdlePreemptPressureMedium   IdlePreemptPressure = "medium"
	IdlePreemptPressureHigh     IdlePreemptPressure = "high"
	IdlePreemptPressureCritical IdlePreemptPressure = "critical"
)

func (p IdlePreemptPressure) Valid() bool {
	switch p {
	case IdlePreemptPressureLow, IdlePreemptPressureMedium, IdlePreemptPressureHigh, IdlePreemptPressureCritical:
		return true
	}
	return false
}

func (p IdlePreemptPressure) rank() int {
	switch p {
	case IdlePreemptPressureLow:
		return 0
	case IdlePreemptPressureMedium:
		return 1
	case IdlePreemptPressureHigh:
		return 2
	case IdlePreemptPressureCritical:
		return 3
	}
	return -1
}

const (
	IdlePreemptReasonUserActive               = "user_active_yield"
	IdlePreemptReasonIdleNotReached           = "idle_threshold_not_reached"
	IdlePreemptReasonIdleWindowOpen           = "idle_window_open"
	IdlePreemptReasonHighPauseExperiment      = "pressure_high_pause_experiment"
	IdlePreemptReasonHighRejectExperiment     = "pressure_high_reject_experiment"
	IdlePreemptReasonCriticalPauseExperiment  = "pressure_critical_pause_experiment"
	IdlePreemptReasonCriticalRejectExperiment = "pressure_critical_reject_experiment"
	IdlePreemptReasonCriticalPauseBackground  = "pressure_critical_pause_background"
	IdlePreemptReasonCriticalRejectBackground = "pressure_critical_reject_background"
	IdlePreemptReasonReservedSlotOverflow     = "reserved_slot_overflow"
	IdlePreemptReasonWithinBudget             = "within_background_budget"
)

type IdleBackgroundCandidate struct {
	ID        string
	Class     IdlePreemptClass
	Running   bool
	StartedAt time.Time
	Slots     int
}

type IdlePreemptInput struct {
	Now              time.Time
	UserActive       bool
	LastUserActivity time.Time
	IdleThreshold    time.Duration
	Pressure         IdlePreemptPressure
	MaxSlots         int
	ReservedSlots    int
	Candidates       []IdleBackgroundCandidate
}

type IdlePreemptDecision struct {
	ID     string
	Class  IdlePreemptClass
	Action IdlePreemptAction
	Reason string
}

type IdlePreemptPlan struct {
	Decisions []IdlePreemptDecision
	Kept      int
	Paused    int
	Evicted   int
}

func DecideIdlePreemption(input IdlePreemptInput) (IdlePreemptPlan, error) {
	if err := validateIdlePreemptInput(input); err != nil {
		return IdlePreemptPlan{}, err
	}
	idleFor := idleDuration(input)
	plan := IdlePreemptPlan{Decisions: make([]IdlePreemptDecision, 0, len(input.Candidates))}
	for _, candidate := range input.Candidates {
		plan.Decisions = append(plan.Decisions, decideIdleCandidate(input, candidate, idleFor))
	}
	budget := input.MaxSlots - input.ReservedSlots
	order := make([]int, 0, len(plan.Decisions))
	for index := range plan.Decisions {
		if plan.Decisions[index].Action == IdlePreemptKeep {
			order = append(order, index)
		}
	}
	sort.SliceStable(order, func(left, right int) bool {
		return idlePreemptAllocationLess(input.Candidates[order[left]], input.Candidates[order[right]])
	})
	used := 0
	for _, index := range order {
		slots := idleCandidateSlots(input.Candidates[index])
		if used+slots <= budget {
			used += slots
			continue
		}
		plan.Decisions[index].Action = IdlePreemptEvict
		plan.Decisions[index].Reason = IdlePreemptReasonReservedSlotOverflow
	}
	for _, decision := range plan.Decisions {
		switch decision.Action {
		case IdlePreemptKeep:
			plan.Kept++
		case IdlePreemptPause:
			plan.Paused++
		case IdlePreemptEvict:
			plan.Evicted++
		}
	}
	return plan, nil
}

func decideIdleCandidate(input IdlePreemptInput, candidate IdleBackgroundCandidate, idleFor time.Duration) IdlePreemptDecision {
	decision := IdlePreemptDecision{ID: candidate.ID, Class: candidate.Class}
	if input.UserActive {
		decision.Action = IdlePreemptPause
		decision.Reason = IdlePreemptReasonUserActive
		return decision
	}
	pressure := input.Pressure.rank()
	if pressure >= IdlePreemptPressureHigh.rank() {
		if candidate.Class == IdlePreemptClassExperiment {
			if candidate.Running {
				decision.Action = IdlePreemptPause
				decision.Reason = IdlePreemptReasonHighPauseExperiment
				if pressure >= IdlePreemptPressureCritical.rank() {
					decision.Reason = IdlePreemptReasonCriticalPauseExperiment
				}
				return decision
			}
			decision.Action = IdlePreemptEvict
			decision.Reason = IdlePreemptReasonHighRejectExperiment
			if pressure >= IdlePreemptPressureCritical.rank() {
				decision.Reason = IdlePreemptReasonCriticalRejectExperiment
			}
			return decision
		}
		if pressure >= IdlePreemptPressureCritical.rank() {
			if candidate.Running {
				decision.Action = IdlePreemptPause
				decision.Reason = IdlePreemptReasonCriticalPauseBackground
				return decision
			}
			decision.Action = IdlePreemptEvict
			decision.Reason = IdlePreemptReasonCriticalRejectBackground
			return decision
		}
	}
	if candidate.Running {
		decision.Action = IdlePreemptKeep
		decision.Reason = IdlePreemptReasonWithinBudget
		return decision
	}
	if idleFor < input.IdleThreshold {
		decision.Action = IdlePreemptPause
		decision.Reason = IdlePreemptReasonIdleNotReached
		return decision
	}
	decision.Action = IdlePreemptKeep
	decision.Reason = IdlePreemptReasonIdleWindowOpen
	return decision
}

func idlePreemptAllocationLess(left, right IdleBackgroundCandidate) bool {
	if left.Class.rank() != right.Class.rank() {
		return left.Class.rank() < right.Class.rank()
	}
	if !left.StartedAt.Equal(right.StartedAt) {
		return left.StartedAt.Before(right.StartedAt)
	}
	return left.ID < right.ID
}

func idleDuration(input IdlePreemptInput) time.Duration {
	if input.LastUserActivity.IsZero() {
		return input.IdleThreshold
	}
	idle := input.Now.Sub(input.LastUserActivity)
	if idle < 0 {
		return 0
	}
	return idle
}

func idleCandidateSlots(candidate IdleBackgroundCandidate) int {
	if candidate.Slots <= 0 {
		return 1
	}
	return candidate.Slots
}

func validateIdlePreemptInput(input IdlePreemptInput) error {
	if input.Now.IsZero() {
		return fmt.Errorf("%w: 缺少当前时间", ErrIdlePreemptInput)
	}
	if input.IdleThreshold <= 0 {
		return fmt.Errorf("%w: idleThreshold=%s 必须为正", ErrIdlePreemptInput, input.IdleThreshold)
	}
	if input.MaxSlots <= 0 {
		return fmt.Errorf("%w: maxSlots=%d 必须为正", ErrIdlePreemptInput, input.MaxSlots)
	}
	if input.ReservedSlots < 0 || input.ReservedSlots >= input.MaxSlots {
		return fmt.Errorf("%w: reservedSlots=%d 必须落在 0..%d", ErrIdlePreemptInput, input.ReservedSlots, input.MaxSlots-1)
	}
	if !input.Pressure.Valid() {
		return fmt.Errorf("%w: pressure=%q", ErrIdlePreemptInput, input.Pressure)
	}
	seen := make(map[string]bool, len(input.Candidates))
	for _, candidate := range input.Candidates {
		id := strings.TrimSpace(candidate.ID)
		if id == "" {
			return fmt.Errorf("%w: 候选项缺少 ID", ErrIdlePreemptInput)
		}
		if seen[id] {
			return fmt.Errorf("%w: 候选项 ID 重复 %q", ErrIdlePreemptInput, id)
		}
		seen[id] = true
		if !candidate.Class.Valid() {
			return fmt.Errorf("%w: 候选项 %q 的类别 %q 非法", ErrIdlePreemptInput, id, candidate.Class)
		}
		if candidate.Slots < 0 {
			return fmt.Errorf("%w: 候选项 %q 的槽位 %d 非法", ErrIdlePreemptInput, id, candidate.Slots)
		}
	}
	return nil
}
