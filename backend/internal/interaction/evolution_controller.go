//go:build rsi_evolve

package interaction

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrEvolutionController = errors.New("进化控制器状态非法")

const EvolutionControllerStateCount = 6

const (
	EvolutionControllerReasonTerminal      = "terminal"
	EvolutionControllerReasonDuplicateTick = "duplicate_tick"
	EvolutionControllerReasonLeaseExpired  = "lease_expired"
	EvolutionControllerReasonStarted       = "started"
	EvolutionControllerReasonProgress      = "progress"
	EvolutionControllerReasonPaused        = "paused"
	EvolutionControllerReasonStopping      = "stopping"
	EvolutionControllerReasonNeedsRecovery = "needs_recovery"
	EvolutionControllerReasonRecovered     = "recovered"
)

type EvolutionControllerState string

const (
	EvolutionControllerIdle          EvolutionControllerState = "idle"
	EvolutionControllerRunning       EvolutionControllerState = "running"
	EvolutionControllerPaused        EvolutionControllerState = "paused"
	EvolutionControllerStopping      EvolutionControllerState = "stopping"
	EvolutionControllerStopped       EvolutionControllerState = "stopped"
	EvolutionControllerNeedsRecovery EvolutionControllerState = "needs_recovery"
)

type EvolutionController struct {
	State          EvolutionControllerState
	Revision       int64
	LeaseExpiresAt time.Time
	LastTickID     string
	LastTickAt     time.Time
}

type ControllerSnapshot struct {
	State          EvolutionControllerState
	Revision       int64
	LeaseExpiresAt time.Time
	LastTickAt     time.Time
}

type EvolutionTick struct {
	TickID   string
	LeaseTTL time.Duration
	Recover  bool
}

type TickPlan struct {
	State          EvolutionControllerState
	Revision       int64
	TickID         string
	Advanced       bool
	Recovered      bool
	Reason         string
	LeaseExpiresAt time.Time
}

func EvolutionControllerStateKnown(state EvolutionControllerState) bool {
	switch state {
	case EvolutionControllerIdle, EvolutionControllerRunning, EvolutionControllerPaused,
		EvolutionControllerStopping, EvolutionControllerStopped, EvolutionControllerNeedsRecovery:
		return true
	}
	return false
}

func EvolutionControllerTerminal(state EvolutionControllerState) bool {
	return state == EvolutionControllerStopped
}

func EvolutionControllerHoldsLease(state EvolutionControllerState) bool {
	return state == EvolutionControllerRunning || state == EvolutionControllerStopping
}

func (c EvolutionController) Validate() error {
	if !EvolutionControllerStateKnown(c.State) {
		return fmt.Errorf("%w: 未知控制状态 %q", ErrEvolutionController, c.State)
	}
	if c.Revision < 0 {
		return fmt.Errorf("%w: revision=%d 必须非负", ErrEvolutionController, c.Revision)
	}
	if EvolutionControllerHoldsLease(c.State) && c.LeaseExpiresAt.IsZero() {
		return fmt.Errorf("%w: 状态 %q 缺少租约期限", ErrEvolutionController, c.State)
	}
	return nil
}

func (c EvolutionController) Snapshot() ControllerSnapshot {
	return ControllerSnapshot{State: c.State, Revision: c.Revision, LeaseExpiresAt: c.LeaseExpiresAt, LastTickAt: c.LastTickAt}
}

func (t EvolutionTick) Validate() error {
	if strings.TrimSpace(t.TickID) == "" {
		return fmt.Errorf("%w: tickId 不能为空", ErrEvolutionController)
	}
	if t.LeaseTTL < 0 {
		return fmt.Errorf("%w: leaseTTL=%s 必须非负", ErrEvolutionController, t.LeaseTTL)
	}
	return nil
}

func (p TickPlan) Validate() error {
	if !EvolutionControllerStateKnown(p.State) {
		return fmt.Errorf("%w: 计划状态 %q 非法", ErrEvolutionController, p.State)
	}
	if p.Revision < 0 {
		return fmt.Errorf("%w: 计划 revision=%d 必须非负", ErrEvolutionController, p.Revision)
	}
	if p.Reason == "" {
		return fmt.Errorf("%w: 计划缺少原因", ErrEvolutionController)
	}
	if p.Advanced && EvolutionControllerHoldsLease(p.State) && p.LeaseExpiresAt.IsZero() {
		return fmt.Errorf("%w: 推进到 %q 缺少租约期限", ErrEvolutionController, p.State)
	}
	return nil
}

func PlanEvolutionTick(controller EvolutionController, tick EvolutionTick, now time.Time) (TickPlan, error) {
	if now.IsZero() {
		return TickPlan{}, fmt.Errorf("%w: now 不能为零值", ErrEvolutionController)
	}
	if err := controller.Validate(); err != nil {
		return TickPlan{}, err
	}
	if err := tick.Validate(); err != nil {
		return TickPlan{}, err
	}
	plan := TickPlan{
		State:          controller.State,
		Revision:       controller.Revision,
		TickID:         tick.TickID,
		LeaseExpiresAt: controller.LeaseExpiresAt,
	}
	if EvolutionControllerTerminal(controller.State) {
		plan.TickID = controller.LastTickID
		plan.Reason = EvolutionControllerReasonTerminal
		return plan, nil
	}
	if controller.LastTickID != "" && controller.LastTickID == tick.TickID {
		plan.Reason = EvolutionControllerReasonDuplicateTick
		return plan, nil
	}
	switch controller.State {
	case EvolutionControllerIdle:
		if tick.LeaseTTL <= 0 {
			return TickPlan{}, fmt.Errorf("%w: idle 推进需要 leaseTTL>0", ErrEvolutionController)
		}
		plan.State = EvolutionControllerRunning
		plan.Revision = controller.Revision + 1
		plan.Advanced = true
		plan.Reason = EvolutionControllerReasonStarted
		plan.LeaseExpiresAt = now.UTC().Add(tick.LeaseTTL)
		return plan, nil
	case EvolutionControllerRunning:
		if !controller.LeaseExpiresAt.After(now) {
			plan.State = EvolutionControllerNeedsRecovery
			plan.Revision = controller.Revision + 1
			plan.Advanced = true
			plan.Recovered = true
			plan.Reason = EvolutionControllerReasonLeaseExpired
			plan.LeaseExpiresAt = time.Time{}
			return plan, nil
		}
		if tick.LeaseTTL <= 0 {
			return TickPlan{}, fmt.Errorf("%w: running 续租需要 leaseTTL>0", ErrEvolutionController)
		}
		plan.Revision = controller.Revision + 1
		plan.Advanced = true
		plan.Reason = EvolutionControllerReasonProgress
		plan.LeaseExpiresAt = now.UTC().Add(tick.LeaseTTL)
		return plan, nil
	case EvolutionControllerStopping:
		if !controller.LeaseExpiresAt.After(now) {
			plan.State = EvolutionControllerNeedsRecovery
			plan.Revision = controller.Revision + 1
			plan.Advanced = true
			plan.Recovered = true
			plan.Reason = EvolutionControllerReasonLeaseExpired
			plan.LeaseExpiresAt = time.Time{}
			return plan, nil
		}
		plan.Reason = EvolutionControllerReasonStopping
		return plan, nil
	case EvolutionControllerNeedsRecovery:
		if tick.Recover {
			if tick.LeaseTTL <= 0 {
				return TickPlan{}, fmt.Errorf("%w: 恢复推进需要 leaseTTL>0", ErrEvolutionController)
			}
			plan.State = EvolutionControllerRunning
			plan.Revision = controller.Revision + 1
			plan.Advanced = true
			plan.Recovered = true
			plan.Reason = EvolutionControllerReasonRecovered
			plan.LeaseExpiresAt = now.UTC().Add(tick.LeaseTTL)
			return plan, nil
		}
		plan.Reason = EvolutionControllerReasonNeedsRecovery
		return plan, nil
	case EvolutionControllerPaused:
		plan.Reason = EvolutionControllerReasonPaused
		return plan, nil
	}
	return TickPlan{}, fmt.Errorf("%w: 状态 %q 无 tick 计划", ErrEvolutionController, controller.State)
}

func RecoverControllerState(snapshot ControllerSnapshot, now time.Time) (ControllerSnapshot, bool, error) {
	if now.IsZero() {
		return snapshot, false, fmt.Errorf("%w: now 不能为零值", ErrEvolutionController)
	}
	if !EvolutionControllerStateKnown(snapshot.State) {
		return snapshot, false, fmt.Errorf("%w: 未知控制状态 %q", ErrEvolutionController, snapshot.State)
	}
	if snapshot.Revision < 0 {
		return snapshot, false, fmt.Errorf("%w: revision=%d 必须非负", ErrEvolutionController, snapshot.Revision)
	}
	if !EvolutionControllerHoldsLease(snapshot.State) {
		return snapshot, false, nil
	}
	if snapshot.LeaseExpiresAt.IsZero() {
		return snapshot, false, fmt.Errorf("%w: 状态 %q 缺少租约期限", ErrEvolutionController, snapshot.State)
	}
	if snapshot.LeaseExpiresAt.After(now) {
		return snapshot, false, nil
	}
	recovered := snapshot
	recovered.State = EvolutionControllerNeedsRecovery
	recovered.Revision = snapshot.Revision + 1
	recovered.LeaseExpiresAt = time.Time{}
	return recovered, true, nil
}

func ApplyTickPlan(controller EvolutionController, plan TickPlan, now time.Time) (EvolutionController, error) {
	if err := plan.Validate(); err != nil {
		return controller, err
	}
	next := controller
	next.State = plan.State
	next.Revision = plan.Revision
	next.LeaseExpiresAt = plan.LeaseExpiresAt
	next.LastTickID = plan.TickID
	if plan.Advanced {
		next.LastTickAt = now
	}
	return next, nil
}
