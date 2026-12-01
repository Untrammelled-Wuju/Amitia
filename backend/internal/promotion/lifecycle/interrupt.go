//go:build rsi_promote

package lifecycle

import (
	"fmt"
	"strconv"

	"github.com/u-ai/backend/internal/promotion/core"
)

type EventKind string

const (
	EventPublishInterrupted EventKind = "publish_interrupted"
	EventPluginCrash        EventKind = "plugin_crash"
	EventVersionConflict    EventKind = "version_conflict"
	EventUnknownSideEffect  EventKind = "unknown_side_effect"
	EventUndoDuringCommit   EventKind = "undo_during_commit"
)

type Action string

const (
	ActionResume   Action = "resume"
	ActionRollback Action = "rollback"
	ActionManual   Action = "manual"
)

const (
	ReasonPublishResumed         = "publish_interrupted_resume"
	ReasonAbortingManual         = "aborting_requires_manual_resume"
	ReasonPluginCrash            = "plugin_crash_rollback"
	ReasonVersionConflict        = "version_conflict_requires_manual_reconcile"
	ReasonUnknownSideEffect      = "unknown_side_effect_without_compensation"
	ReasonCompensatedRollback    = "unknown_side_effect_compensated"
	ReasonUndoDuringCommit       = "undo_during_commit_rollback"
	ReasonTerminalIdempotent     = "terminal_idempotent_replay"
	ReasonResumeTargetRegression = "resume_target_regressed"
)

type Event struct {
	Kind        EventKind
	Desired     core.State
	Compensated bool
	AutoRetry   bool
	Note        string
}

type Step struct {
	Index     int
	Kind      EventKind
	From      core.State
	To        core.State
	Action    Action
	Retryable bool
	Reason    string
}

type InterruptPlan struct {
	Start    core.State
	Steps    []Step
	Final    core.State
	Evidence core.Evidence
}

func stateRank(state core.State) int {
	switch state {
	case core.StateProposed:
		return 0
	case core.StateShadow:
		return 1
	case core.StateCanary:
		return 2
	case core.StateLimited:
		return 3
	case core.StateExpanded:
		return 4
	case core.StateFull:
		return 5
	}
	return -1
}

func stateCommitting(state core.State) bool {
	return stateRank(state) >= stateRank(core.StateCanary)
}

func eventKindKnown(kind EventKind) bool {
	switch kind {
	case EventPublishInterrupted, EventPluginCrash, EventVersionConflict, EventUnknownSideEffect, EventUndoDuringCommit:
		return true
	}
	return false
}

func applyEvent(state core.State, event Event, index int) (Step, core.State, error) {
	step := Step{Index: index, Kind: event.Kind, From: state, To: state}
	if !eventKindKnown(event.Kind) {
		step.Action = ActionManual
		return step, state, fmt.Errorf("%w: 未知事件类型 %q 索引 %d", ErrLifecycleEvent, event.Kind, index)
	}
	if !core.StateKnown(state) {
		step.Action = ActionManual
		return step, state, fmt.Errorf("%w: 状态 %q 未知 索引 %d", core.ErrPromotionInput, state, index)
	}
	terminal := core.StateTerminal(state)
	switch event.Kind {
	case EventPublishInterrupted:
		if terminal {
			step.Action = ActionManual
			return step, state, fmt.Errorf("%w: 终态 %q 不接受发布中断 索引 %d", core.ErrPromotionState, state, index)
		}
		if state == core.StateAborting {
			step.Action = ActionManual
			step.Reason = ReasonAbortingManual
			return step, state, nil
		}
		target := state
		if event.Desired != "" {
			if !core.StateKnown(event.Desired) || core.StateTerminal(event.Desired) || stateRank(event.Desired) < 0 {
				step.Action = ActionManual
				return step, state, fmt.Errorf("%w: 恢复目标 %q 非法 索引 %d", core.ErrPromotionState, event.Desired, index)
			}
			if stateRank(event.Desired) < stateRank(state) {
				step.Action = ActionManual
				step.Reason = ReasonResumeTargetRegression
				return step, state, fmt.Errorf("%w: 恢复目标 %q 早于当前 %q 索引 %d", core.ErrPromotionState, event.Desired, state, index)
			}
			target = event.Desired
		}
		step.Action = ActionResume
		step.Retryable = true
		step.Reason = ReasonPublishResumed
		step.To = target
		return step, target, nil
	case EventPluginCrash:
		step.Action = ActionRollback
		step.Retryable = true
		step.Reason = ReasonPluginCrash
		if terminal {
			step.Reason = ReasonTerminalIdempotent
			step.To = state
			return step, state, nil
		}
		step.To = core.StateRolledBack
		return step, core.StateRolledBack, nil
	case EventVersionConflict:
		if terminal {
			step.Action = ActionManual
			step.Reason = ReasonVersionConflict
			return step, state, fmt.Errorf("%w: 终态 %q 不接受版本冲突 索引 %d", core.ErrPromotionState, state, index)
		}
		step.Action = ActionManual
		step.Reason = ReasonVersionConflict
		step.To = core.StateAborting
		if event.AutoRetry {
			return step, core.StateAborting, fmt.Errorf("%w: 版本冲突需人工对账 索引 %d", ErrLifecycleRetry, index)
		}
		return step, core.StateAborting, nil
	case EventUnknownSideEffect:
		if !event.Compensated {
			step.Action = ActionManual
			step.Reason = ReasonUnknownSideEffect
			step.To = core.StateAborting
			if terminal {
				step.To = state
			}
			return step, step.To, fmt.Errorf("%w: 索引 %d 缺少补偿记录", ErrLifecycleSideEffect, index)
		}
		step.Action = ActionRollback
		step.Retryable = true
		step.Reason = ReasonCompensatedRollback
		if terminal {
			step.Reason = ReasonTerminalIdempotent
			step.To = state
			return step, state, nil
		}
		step.To = core.StateRolledBack
		return step, core.StateRolledBack, nil
	case EventUndoDuringCommit:
		if terminal {
			step.Reason = ReasonTerminalIdempotent
			step.Action = ActionRollback
			step.Retryable = true
			step.To = state
			return step, state, nil
		}
		if !stateCommitting(state) {
			step.Action = ActionManual
			return step, state, fmt.Errorf("%w: 撤销要求已进入提交阶段 当前 %q 索引 %d", core.ErrPromotionState, state, index)
		}
		step.Action = ActionRollback
		step.Retryable = true
		step.Reason = ReasonUndoDuringCommit
		step.To = core.StateRolledBack
		return step, core.StateRolledBack, nil
	}
	step.Action = ActionManual
	return step, state, fmt.Errorf("%w: 事件 %q 无处理分支 索引 %d", ErrLifecycleEvent, event.Kind, index)
}

func PlanInterrupt(script []Event, start core.State) (InterruptPlan, error) {
	plan := InterruptPlan{Start: start, Final: start}
	if !core.StateKnown(start) {
		return plan, fmt.Errorf("%w: 起始状态 %q", core.ErrPromotionInput, start)
	}
	if len(script) == 0 {
		return plan, fmt.Errorf("%w: 恢复脚本为空", ErrLifecycleEvent)
	}
	state := start
	var failure error
	for index, event := range script {
		step, next, err := applyEvent(state, event, index)
		plan.Steps = append(plan.Steps, step)
		state = next
		if err != nil {
			failure = err
			break
		}
	}
	plan.Final = state
	plan.Evidence = buildInterruptEvidence(plan)
	if failure != nil {
		return plan, failure
	}
	return plan, nil
}

func buildInterruptEvidence(plan InterruptPlan) core.Evidence {
	receipts := make([]string, 0, len(plan.Steps))
	parts := []string{"start=" + string(plan.Start), "final=" + string(plan.Final)}
	gatePassed := len(plan.Steps) > 0
	for _, step := range plan.Steps {
		receipt := core.PromotionDigest(
			core.PrefixEvidence,
			strconv.Itoa(step.Index),
			string(step.Kind),
			string(step.From),
			string(step.To),
			string(step.Action),
			step.Reason,
		)
		receipts = append(receipts, receipt)
		parts = append(parts, receipt)
		if !step.Retryable {
			gatePassed = false
		}
	}
	return core.Evidence{
		Digest:     core.PromotionDigest(core.PrefixEvidence, parts...),
		ReceiptIDs: receipts,
		GatePassed: gatePassed,
		Coverage:   len(plan.Steps),
	}
}

func ReplayInterrupt(script []Event, start core.State) (core.State, core.Evidence, error) {
	plan, err := PlanInterrupt(script, start)
	return plan.Final, plan.Evidence, err
}

func RecoveryAction(state core.State, lastEvent Event) (Action, error) {
	if !core.StateKnown(state) {
		return ActionManual, fmt.Errorf("%w: 状态 %q 未知", core.ErrPromotionInput, state)
	}
	step, _, err := applyEvent(state, lastEvent, 0)
	return step.Action, err
}

func Retryable(action Action) bool {
	return action == ActionResume || action == ActionRollback
}
