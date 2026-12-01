package continuity

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrStageWake   = errors.New("阶段唤醒时刻不可推导")
	ErrStageWindow = errors.New("阶段窗口调度不合法")
)

type WindowPhase string

const (
	WindowBefore WindowPhase = "before"
	WindowInside WindowPhase = "inside"
	WindowAfter  WindowPhase = "after"
)

type WakeSchedule struct {
	At        time.Time
	Immediate bool
}

func NextStageWindow(prev Window, stageIndex int, gap, duration time.Duration) (Window, error) {
	if stageIndex < 0 {
		return Window{}, fmt.Errorf("%w: stageIndex=%d", ErrStageWindow, stageIndex)
	}
	if gap < 0 {
		return Window{}, fmt.Errorf("%w: gap=%s", ErrStageWindow, gap)
	}
	if duration <= 0 {
		return Window{}, fmt.Errorf("%w: duration=%s", ErrStageWindow, duration)
	}
	if err := prev.Validate(); err != nil {
		return Window{}, fmt.Errorf("%w: 前置窗口不可用: %w", ErrStageWindow, err)
	}
	start := prev.EndAt.Add(gap)
	return Window{StartAt: start, EndAt: start.Add(duration)}, nil
}

func WithinWindow(w Window, now time.Time) error {
	return w.Within(now)
}

func WindowPhaseOf(w Window, now time.Time) (WindowPhase, error) {
	if err := w.Validate(); err != nil {
		return "", err
	}
	switch {
	case now.Before(w.StartAt):
		return WindowBefore, nil
	case now.After(w.EndAt):
		return WindowAfter, nil
	default:
		return WindowInside, nil
	}
}

func WindowDispatch(w Window, now time.Time) (StageIntentKind, error) {
	phase, err := WindowPhaseOf(w, now)
	if err != nil {
		return StageIntentNone, err
	}
	if phase != WindowInside {
		return StageIntentNone, nil
	}
	if err := WithinWindow(w, now); err != nil {
		return StageIntentNone, err
	}
	return StageIntentDispatch, nil
}

func WindowedStageTick(board *StageBoard, tick StageTick, w Window, now time.Time) (StageTickPlan, error) {
	intent, err := WindowDispatch(w, now)
	if err != nil {
		return StageTickPlan{}, err
	}
	if intent != StageIntentDispatch {
		taskRunID, idErr := CampaignStageTaskRunID(tick.CampaignID, tick.StageIndex, tick.Attempt)
		if idErr != nil {
			return StageTickPlan{}, idErr
		}
		return StageTickPlan{TaskRunID: taskRunID, StageIndex: tick.StageIndex, Attempt: tick.Attempt, Kind: StageIntentNone}, nil
	}
	return PlanStageTick(board, tick, now)
}

func DueWakeAt(wait Wait, now time.Time) (WakeSchedule, error) {
	if wait.Status != WaitStatusWaiting {
		return WakeSchedule{}, fmt.Errorf("%w: wait status=%q", ErrStageWake, wait.Status)
	}
	if wait.DueAt == nil && wait.NextWakeAt == nil {
		return WakeSchedule{}, fmt.Errorf("%w: waitId=%q 缺少 dueAt/nextWakeAt", ErrStageWake, wait.ID)
	}
	at := time.Time{}
	if wait.DueAt != nil {
		at = wait.DueAt.UTC()
	}
	if wait.NextWakeAt != nil {
		next := wait.NextWakeAt.UTC()
		if at.IsZero() || next.Before(at) {
			at = next
		}
	}
	return WakeSchedule{At: at, Immediate: !at.After(now)}, nil
}
