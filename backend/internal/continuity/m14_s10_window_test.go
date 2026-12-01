package continuity

import (
	"errors"
	"testing"
	"time"
)

func m14Window() Window {
	start := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	return Window{StartAt: start, EndAt: start.Add(2 * time.Hour)}
}

func TestM14AS10WindowState(t *testing.T) {
	w := m14Window()
	cases := []struct {
		name  string
		now   time.Time
		phase WindowPhase
	}{
		{name: "窗口前", now: w.StartAt.Add(-time.Nanosecond), phase: WindowBefore},
		{name: "窗口内", now: w.StartAt.Add(time.Hour), phase: WindowInside},
		{name: "窗口后", now: w.EndAt.Add(time.Nanosecond), phase: WindowAfter},
	}
	for _, tc := range cases {
		phase, err := WindowPhaseOf(w, tc.now)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if phase != tc.phase {
			t.Fatalf("%s: phase=%s want %s", tc.name, phase, tc.phase)
		}
		wantErr := tc.phase != WindowInside
		if err := WithinWindow(w, tc.now); (err != nil) != wantErr {
			t.Fatalf("%s: within err=%v wantErr=%v", tc.name, err, wantErr)
		}
	}
	if _, err := WindowPhaseOf(Window{}, w.StartAt); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("非法窗口: %v", err)
	}
	backwards := Window{StartAt: w.EndAt, EndAt: w.StartAt}
	if _, err := WindowPhaseOf(backwards, w.StartAt); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("倒置窗口: %v", err)
	}
}

func TestM14AS10WindowBoundary(t *testing.T) {
	w := m14Window()
	for _, now := range []time.Time{w.StartAt, w.EndAt} {
		phase, err := WindowPhaseOf(w, now)
		if err != nil {
			t.Fatalf("边界 %s: %v", now, err)
		}
		if phase != WindowInside {
			t.Fatalf("边界 %s phase=%s want inside", now, phase)
		}
		if err := WithinWindow(w, now); err != nil {
			t.Fatalf("边界 %s 必须可执行: %v", now, err)
		}
		intent, err := WindowDispatch(w, now)
		if err != nil {
			t.Fatalf("边界 %s 意图: %v", now, err)
		}
		if intent != StageIntentDispatch {
			t.Fatalf("边界 %s 意图=%s", now, intent)
		}
	}
	if err := WithinWindow(w, w.StartAt.Add(-time.Nanosecond)); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("起点前一纳秒: %v", err)
	}
	if err := WithinWindow(w, w.EndAt.Add(time.Nanosecond)); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("终点后一纳秒: %v", err)
	}
}

func TestM14AS10ExpiredNoDispatch(t *testing.T) {
	campaign := m14CampaignID(t)
	w := m14Window()
	board := NewStageBoard()
	tick := StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageQueued}
	past := w.EndAt.Add(time.Minute)
	plan, err := WindowedStageTick(board, tick, w, past)
	if err != nil {
		t.Fatalf("过期窗口: %v", err)
	}
	if plan.Kind != StageIntentNone || plan.Dispatched {
		t.Fatalf("过期窗口产生执行意图: %+v", plan)
	}
	if board.TaskCount() != 0 {
		t.Fatalf("过期窗口产生了阶段任务 %d", board.TaskCount())
	}
	before := w.StartAt.Add(-time.Minute)
	early, err := WindowedStageTick(board, tick, w, before)
	if err != nil {
		t.Fatalf("未到窗口: %v", err)
	}
	if early.Kind != StageIntentNone || board.TaskCount() != 0 {
		t.Fatalf("未到窗口产生执行意图: %+v", early)
	}
	intent, err := WindowDispatch(w, past)
	if err != nil || intent != StageIntentNone {
		t.Fatalf("过期窗口意图=%s err=%v", intent, err)
	}
	inside, err := WindowedStageTick(board, tick, w, w.StartAt)
	if err != nil {
		t.Fatalf("窗口内: %v", err)
	}
	if !inside.Dispatched || board.TaskCount() != 1 {
		t.Fatalf("窗口内未派发: %+v count=%d", inside, board.TaskCount())
	}
	if _, err := WindowedStageTick(NewStageBoard(), tick, Window{}, past); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("非法窗口不得产生意图: %v", err)
	}
}

func TestM14AS10NextStageWindow(t *testing.T) {
	prev := m14Window()
	next, err := NextStageWindow(prev, 1, 5*time.Minute, 30*time.Minute)
	if err != nil {
		t.Fatalf("下一阶段窗口: %v", err)
	}
	if !next.StartAt.Equal(prev.EndAt.Add(5 * time.Minute)) {
		t.Fatalf("起点=%s", next.StartAt)
	}
	if next.EndAt.Sub(next.StartAt) != 30*time.Minute {
		t.Fatalf("时长=%s", next.EndAt.Sub(next.StartAt))
	}
	if !next.StartAt.After(prev.EndAt) {
		t.Fatal("阶段窗口必须串行不重叠")
	}
	adjacent, err := NextStageWindow(prev, 2, 0, time.Minute)
	if err != nil {
		t.Fatalf("紧邻窗口: %v", err)
	}
	if !adjacent.StartAt.Equal(prev.EndAt) {
		t.Fatalf("紧邻起点=%s", adjacent.StartAt)
	}
	for _, tc := range []struct {
		name  string
		prev  Window
		index int
		gap   time.Duration
		dur   time.Duration
	}{
		{name: "负阶段", prev: prev, index: -1, dur: time.Minute},
		{name: "负间隔", prev: prev, index: 0, gap: -time.Minute, dur: time.Minute},
		{name: "零时长", prev: prev, index: 0, dur: 0},
		{name: "非法前置", prev: Window{}, index: 0, dur: time.Minute},
	} {
		if _, err := NextStageWindow(tc.prev, tc.index, tc.gap, tc.dur); !errors.Is(err, ErrStageWindow) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
}

func TestM14AS10DueWakeAt(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	due := now.Add(10 * time.Minute)
	nextWake := now.Add(3 * time.Minute)
	future := Wait{ID: "wait/1", Status: WaitStatusWaiting, DueAt: &due}
	schedule, err := DueWakeAt(future, now)
	if err != nil {
		t.Fatalf("仅 dueAt: %v", err)
	}
	if !schedule.At.Equal(due) || schedule.Immediate {
		t.Fatalf("仅 dueAt 调度=%+v", schedule)
	}
	both := future
	both.NextWakeAt = &nextWake
	schedule, err = DueWakeAt(both, now)
	if err != nil {
		t.Fatalf("dueAt+nextWakeAt: %v", err)
	}
	if !schedule.At.Equal(nextWake) {
		t.Fatalf("必须取更早时刻，得到 %s", schedule.At)
	}
	onlyNext := Wait{ID: "wait/2", Status: WaitStatusWaiting, NextWakeAt: &nextWake}
	schedule, err = DueWakeAt(onlyNext, now)
	if err != nil || !schedule.At.Equal(nextWake) {
		t.Fatalf("仅 nextWakeAt: %+v err=%v", schedule, err)
	}
	past := now.Add(-time.Minute)
	overdue := Wait{ID: "wait/3", Status: WaitStatusWaiting, DueAt: &past}
	schedule, err = DueWakeAt(overdue, now)
	if err != nil || !schedule.Immediate || !schedule.At.Equal(past) {
		t.Fatalf("过期等待必须立即唤醒: %+v err=%v", schedule, err)
	}
	if _, err := DueWakeAt(Wait{ID: "wait/4", Status: WaitStatusWaiting}, now); !errors.Is(err, ErrStageWake) {
		t.Fatalf("无时刻: %v", err)
	}
	for _, status := range []WaitStatus{WaitStatusResolved, WaitStatusCancelled} {
		if _, err := DueWakeAt(Wait{ID: "wait/5", Status: status, DueAt: &due}, now); !errors.Is(err, ErrStageWake) {
			t.Fatalf("终态等待 %s: %v", status, err)
		}
	}
}

func TestM14AS10CancelAtBoundary(t *testing.T) {
	campaign := m14CampaignID(t)
	w := m14Window()
	signal := StageSignal{Kind: StageSignalCancel, CampaignID: campaign, StageIndex: 0, Reason: "窗口边界取消"}
	phase, err := WindowPhaseOf(w, w.EndAt)
	if err != nil || phase != WindowInside {
		t.Fatalf("边界阶段=%s err=%v", phase, err)
	}
	next, changed, err := ApplyStageSignal(StageRunning, signal)
	if err != nil {
		t.Fatalf("边界取消: %v", err)
	}
	if !changed || next != StageCancelled {
		t.Fatalf("边界取消未生效 next=%s changed=%v", next, changed)
	}
	past := w.EndAt.Add(time.Second)
	intent, err := WindowDispatch(w, past)
	if err != nil || intent != StageIntentNone {
		t.Fatalf("窗口外意图=%s err=%v", intent, err)
	}
	next, changed, err = ApplyStageSignal(StageQueued, signal)
	if err != nil || !changed || next != StageCancelled {
		t.Fatalf("窗口外取消未生效 next=%s changed=%v err=%v", next, changed, err)
	}
	if _, changed, err = ApplyStageSignal(StageCancelled, signal); err != nil || changed {
		t.Fatalf("已取消阶段被改写 changed=%v err=%v", changed, err)
	}
}

func TestM14AS10CancelWhilePaused(t *testing.T) {
	campaign := m14CampaignID(t)
	cancel := StageSignal{Kind: StageSignalCancel, CampaignID: campaign, StageIndex: 1}
	next, changed, err := ApplyStageSignal(StagePaused, cancel)
	if err != nil {
		t.Fatalf("暂停态取消: %v", err)
	}
	if !changed || next != StageCancelled {
		t.Fatalf("暂停态取消未生效 next=%s changed=%v", next, changed)
	}
	paused, changed, err := ApplyStageSignal(StageRunning, StageSignal{Kind: StageSignalPause, CampaignID: campaign, StageIndex: 1})
	if err != nil || !changed || paused != StagePaused {
		t.Fatalf("暂停信号 next=%s changed=%v err=%v", paused, changed, err)
	}
	next, changed, err = ApplyStageSignal(paused, cancel)
	if err != nil || !changed || next != StageCancelled {
		t.Fatalf("暂停后取消 next=%s changed=%v err=%v", next, changed, err)
	}
	if _, changed, err = ApplyStageSignal(next, cancel); err != nil || changed {
		t.Fatalf("终态幂等 changed=%v err=%v", changed, err)
	}
}

func TestM14AS10WindowDispatchErrorKeepsEmptyIntent(t *testing.T) {
	if intent, err := WindowDispatch(Window{}, time.Now()); err == nil || intent != StageIntentNone {
		t.Fatalf("invalid window intent=%s err=%v", intent, err)
	}
	start := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	window := Window{StartAt: start, EndAt: start.Add(time.Hour)}
	if intent, err := WindowDispatch(window, start.Add(-time.Minute)); err != nil || intent != StageIntentNone {
		t.Fatalf("before window intent=%s err=%v", intent, err)
	}
	if intent, err := WindowDispatch(window, start.Add(30*time.Minute)); err != nil || intent != StageIntentDispatch {
		t.Fatalf("inside window intent=%s err=%v", intent, err)
	}
}
