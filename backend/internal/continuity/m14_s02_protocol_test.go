package continuity

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

func m14CampaignID(t *testing.T) string {
	t.Helper()
	id, err := CampaignID("space-1", "char-1", "req-1")
	if err != nil {
		t.Fatalf("campaign id: %v", err)
	}
	return id
}

func m14Checkpoint(t *testing.T, campaignID string, stageIndex, attempt, version int) StageCheckpoint {
	t.Helper()
	taskRunID, err := CampaignStageTaskRunID(campaignID, stageIndex, attempt)
	if err != nil {
		t.Fatalf("stage task run id: %v", err)
	}
	return StageCheckpoint{StageIndex: stageIndex, TaskRunID: taskRunID, Generation: int64(attempt), CheckpointVersion: version, DefinitionFingerprint: "fp-1"}
}

func m14Lease(t *testing.T, now time.Time, state StageLeaseState, ttl time.Duration) StageLease {
	t.Helper()
	return StageLease{LeaseID: StageLeaseIDPrefix + "000000000000000000000001", HolderID: "device-local", AcquiredAt: now.Add(-time.Hour), ExpiresAt: now.Add(ttl), State: state}
}

func TestM14AS02StatusCoverage(t *testing.T) {
	coverage, err := StageStatusCoverage()
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if len(coverage) != StageStateCount {
		t.Fatalf("stage states=%d want %d", len(coverage), StageStateCount)
	}
	total := 0
	for stage, statuses := range coverage {
		if len(statuses) == 0 {
			t.Fatalf("stage %s 无映射状态", stage)
		}
		for _, status := range statuses {
			back, err := StageForRunStatus(status)
			if err != nil {
				t.Fatalf("status %s: %v", status, err)
			}
			if back != stage {
				t.Fatalf("status %s → %s want %s", status, back, stage)
			}
		}
		canonical, err := RunStatusForStage(stage)
		if err != nil {
			t.Fatalf("stage %s: %v", stage, err)
		}
		found := false
		for _, status := range statuses {
			if status == canonical {
				found = true
			}
		}
		if !found {
			t.Fatalf("stage %s 缺少 canonical 状态 %s", stage, canonical)
		}
		total += len(statuses)
	}
	if total != RunStatusCount {
		t.Fatalf("run statuses=%d want %d", total, RunStatusCount)
	}
}

func TestM14AS02StatusRoundTrip(t *testing.T) {
	statuses := []task_runtime.TaskRunStatus{
		task_runtime.RunStatusCreated, task_runtime.RunStatusQueued, task_runtime.RunStatusStarting,
		task_runtime.RunStatusRunning, task_runtime.RunStatusCheckpointing, task_runtime.RunStatusPausing,
		task_runtime.RunStatusPaused, task_runtime.RunStatusResuming, task_runtime.RunStatusCancelling,
		task_runtime.RunStatusCancelled, task_runtime.RunStatusSucceeded, task_runtime.RunStatusFailed,
		task_runtime.RunStatusTimedOut, task_runtime.RunStatusRecoveryRequired, task_runtime.RunStatusManualIntervention,
	}
	if len(statuses) != RunStatusCount {
		t.Fatalf("statuses=%d", len(statuses))
	}
	for _, status := range statuses {
		stage, err := StageForRunStatus(status)
		if err != nil {
			t.Fatalf("status %s: %v", status, err)
		}
		back, err := RunStatusForStage(stage)
		if err != nil {
			t.Fatalf("stage %s: %v", stage, err)
		}
		again, err := StageForRunStatus(back)
		if err != nil {
			t.Fatalf("canonical %s: %v", back, err)
		}
		if again != stage {
			t.Fatalf("status %s 往返不一致 %s != %s", status, again, stage)
		}
	}
	if _, err := StageForRunStatus(task_runtime.TaskRunStatus("mystery")); !errors.Is(err, ErrCampaignStage) {
		t.Fatalf("unknown status: %v", err)
	}
}

func TestM14AS02CheckpointAdvance(t *testing.T) {
	campaign := m14CampaignID(t)
	base := m14Checkpoint(t, campaign, 1, 1, 3)
	next := base
	next.CheckpointVersion = 4
	if err := CheckpointAdvance(base, next); err != nil {
		t.Fatalf("合法推进: %v", err)
	}
	cases := []struct {
		name string
		next StageCheckpoint
	}{
		{name: "版本未推进", next: func() StageCheckpoint { c := base; c.CheckpointVersion = 3; return c }()},
		{name: "版本跳号", next: func() StageCheckpoint { c := base; c.CheckpointVersion = 5; return c }()},
		{name: "版本回退", next: func() StageCheckpoint { c := base; c.CheckpointVersion = 2; return c }()},
		{name: "任务 ID 漂移", next: func() StageCheckpoint {
			c := next
			c.TaskRunID = CampaignStageIDPrefix + "000000000000000000000fff"
			return c
		}()},
		{name: "阶段漂移", next: func() StageCheckpoint { c := next; c.StageIndex = 2; return c }()},
		{name: "generation 回退", next: func() StageCheckpoint { c := next; c.Generation = 0; return c }()},
	}
	for _, tc := range cases {
		if err := CheckpointAdvance(base, tc.next); !errors.Is(err, ErrStageCheckpoint) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
}

func TestM14AS02CheckpointFingerprint(t *testing.T) {
	campaign := m14CampaignID(t)
	base := m14Checkpoint(t, campaign, 2, 1, 1)
	drifted := base
	drifted.CheckpointVersion = 2
	drifted.DefinitionFingerprint = "fp-2"
	err := CheckpointAdvance(base, drifted)
	if !errors.Is(err, ErrStageCheckpoint) {
		t.Fatalf("指纹变化必须拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), "指纹") {
		t.Fatalf("错误未点名指纹: %v", err)
	}
	empty := base
	empty.CheckpointVersion = 2
	empty.DefinitionFingerprint = " "
	if err := CheckpointAdvance(base, empty); !errors.Is(err, ErrStageCheckpoint) {
		t.Fatalf("空指纹: %v", err)
	}
}

func TestM14AS02CheckpointRegression(t *testing.T) {
	campaign := m14CampaignID(t)
	advanced := m14Checkpoint(t, campaign, 0, 1, 6)
	stale := m14Checkpoint(t, campaign, 0, 1, 2)
	if err := CheckpointAdvance(advanced, stale); !errors.Is(err, ErrStageCheckpoint) {
		t.Fatalf("回放旧 checkpoint: %v", err)
	}
	same := advanced
	if err := CheckpointAdvance(advanced, same); !errors.Is(err, ErrStageCheckpoint) {
		t.Fatalf("重复 checkpoint: %v", err)
	}
	bad := StageCheckpoint{StageIndex: -1, TaskRunID: CampaignStageIDPrefix + "000000000000000000000001", DefinitionFingerprint: "fp-1"}
	if err := CheckpointAdvance(bad, advanced); !errors.Is(err, ErrStageCheckpoint) {
		t.Fatalf("非法前置: %v", err)
	}
	if _, err := CampaignStageTaskRunID(campaign, 0, 0); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("非法 attempt 必须拒绝: %v", err)
	}
}

func TestM14AS02CheckpointBaseline(t *testing.T) {
	campaign := m14CampaignID(t)
	checkpoint := m14Checkpoint(t, campaign, 3, 2, 9)
	if err := checkpoint.CheckBaseline(checkpoint.Baseline()); err != nil {
		t.Fatalf("基线一致: %v", err)
	}
	for _, baseline := range []BaselineRevision{
		{Generation: 1, CheckpointVersion: 9, DefinitionFingerprint: "fp-1"},
		{Generation: 2, CheckpointVersion: 8, DefinitionFingerprint: "fp-1"},
		{Generation: 2, CheckpointVersion: 9, DefinitionFingerprint: "fp-9"},
	} {
		if err := checkpoint.CheckBaseline(baseline); !errors.Is(err, ErrStageCheckpoint) {
			t.Fatalf("基线漂移未拒绝 %+v: %v", baseline, err)
		}
	}
	broken := BaselineRevision{Generation: 2, CheckpointVersion: 9}
	if err := checkpoint.CheckBaseline(broken); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("非法基线: %v", err)
	}
}

func TestM14AS02LeaseTransition(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	fresh := m14Lease(t, now, StageLeaseRunning, time.Minute)
	expired := m14Lease(t, now, StageLeaseRunning, -time.Second)
	unknown := m14Lease(t, now, StageLeaseUnknown, time.Minute)
	confirmed := m14Lease(t, now, StageLeaseConfirmed, time.Minute)
	expiredState := expired
	expiredState.State = StageLeaseExpired
	legal := []struct {
		name string
		from StageLease
		to   StageLeaseState
	}{
		{name: "running 续约", from: fresh, to: StageLeaseRunning},
		{name: "running 到期", from: expired, to: StageLeaseExpired},
		{name: "running 落 unknown", from: fresh, to: StageLeaseUnknown},
		{name: "running 过期落 unknown", from: expired, to: StageLeaseUnknown},
		{name: "expired 落 unknown", from: expiredState, to: StageLeaseUnknown},
		{name: "expired 保持", from: expiredState, to: StageLeaseExpired},
		{name: "unknown 人工确认", from: unknown, to: StageLeaseConfirmed},
		{name: "confirmed 幂等", from: confirmed, to: StageLeaseConfirmed},
	}
	for _, tc := range legal {
		if err := LeaseTransition(tc.from, tc.to, now); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	illegal := []struct {
		name string
		from StageLease
		to   StageLeaseState
	}{
		{name: "未到期不能标记过期", from: fresh, to: StageLeaseExpired},
		{name: "running 直接确认", from: expired, to: StageLeaseConfirmed},
		{name: "expired 直接确认", from: expiredState, to: StageLeaseConfirmed},
		{name: "expired 重新 running", from: expiredState, to: StageLeaseRunning},
		{name: "unknown 重新 running", from: unknown, to: StageLeaseRunning},
		{name: "unknown 标记过期", from: unknown, to: StageLeaseExpired},
		{name: "confirmed 回 running", from: confirmed, to: StageLeaseRunning},
		{name: "confirmed 落 unknown", from: confirmed, to: StageLeaseUnknown},
	}
	for _, tc := range illegal {
		if err := LeaseTransition(tc.from, tc.to, now); !errors.Is(err, ErrStageLeaseRule) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	if err := LeaseTransition(fresh, StageLeaseState("bogus"), now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("未知目标状态: %v", err)
	}
}

func TestM14AS02LeaseExpiry(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	lease := m14Lease(t, now, StageLeaseRunning, -time.Second)
	if err := LeaseSubmittable(lease, lease.LeaseID, now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("过期租约不得提交: %v", err)
	}
	if !StageLeaseIsExpired(lease, now) {
		t.Fatal("过期判定失效")
	}
	if err := LeaseTransition(lease, StageLeaseConfirmed, now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("过期租约不得直接确认: %v", err)
	}
	if err := LeaseTransition(lease, StageLeaseExpired, now); err != nil {
		t.Fatalf("落 expired: %v", err)
	}
	expired := lease
	expired.State = StageLeaseExpired
	if err := LeaseTransition(expired, StageLeaseConfirmed, now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("expired 必须先落 unknown: %v", err)
	}
	if err := LeaseTransition(expired, StageLeaseUnknown, now); err != nil {
		t.Fatalf("expired 落 unknown: %v", err)
	}
	unknown := expired
	unknown.State = StageLeaseUnknown
	if err := LeaseTransition(unknown, StageLeaseConfirmed, now); err != nil {
		t.Fatalf("unknown 人工确认: %v", err)
	}
	confirmed := unknown
	confirmed.State = StageLeaseConfirmed
	if err := LeaseTransition(confirmed, StageLeaseConfirmed, now); err != nil {
		t.Fatalf("confirmed 幂等: %v", err)
	}
	if err := LeaseTransition(confirmed, StageLeaseUnknown, now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("confirmed 不得改写: %v", err)
	}
}

func TestM14AS02LeaseSubmit(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	lease := m14Lease(t, now, StageLeaseRunning, time.Minute)
	if err := LeaseSubmittable(lease, lease.LeaseID, now); err != nil {
		t.Fatalf("running 未过期: %v", err)
	}
	if err := LeaseSubmittable(lease, StageLeaseIDPrefix+"ffffffffffffffffffffffff", now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("租约不匹配: %v", err)
	}
	paused := lease
	paused.State = StageLeaseUnknown
	if err := LeaseSubmittable(paused, paused.LeaseID, now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("unknown 不得提交: %v", err)
	}
	if err := LeaseOwnedBy(lease, "device-remote", now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("旧持有者写入必须拒绝: %v", err)
	}
	if err := LeaseOwnedBy(lease, "device-local", now); err != nil {
		t.Fatalf("持有者写入: %v", err)
	}
	renewed, err := RenewStageLease(lease, now, 2*time.Minute)
	if err != nil {
		t.Fatalf("续约: %v", err)
	}
	if !renewed.ExpiresAt.Equal(now.Add(2 * time.Minute)) {
		t.Fatalf("续约到期=%s", renewed.ExpiresAt)
	}
	if _, err := RenewStageLease(lease, now, 0); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("零 ttl: %v", err)
	}
	expired := m14Lease(t, now, StageLeaseRunning, -time.Minute)
	if _, err := RenewStageLease(expired, now, time.Minute); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("过期续约: %v", err)
	}
	if err := LeaseSubmittable(StageLease{LeaseID: lease.LeaseID, HolderID: "x", AcquiredAt: now, ExpiresAt: now, State: StageLeaseRunning}, lease.LeaseID, now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("非法租约: %v", err)
	}
}

func TestM14AS02CancelPropagation(t *testing.T) {
	campaign := m14CampaignID(t)
	parent := StageSignal{Kind: StageSignalCancel, CampaignID: campaign, StageIndex: 0, Reason: "父任务取消"}
	for _, state := range []StageState{StageQueued, StageRunning, StagePaused, StageNeedsReconciliation} {
		child, applied, err := CancelPropagation(parent, state)
		if err != nil {
			t.Fatalf("state %s: %v", state, err)
		}
		if !applied || child.Kind != StageSignalCancel {
			t.Fatalf("state %s 未传播 applied=%v child=%+v", state, applied, child)
		}
		if child.Reason != parent.Reason {
			t.Fatalf("state %s 传播丢失原因 %q", state, child.Reason)
		}
	}
	for _, state := range []StageState{StageSucceeded, StageFailed, StageCancelled} {
		child, applied, err := CancelPropagation(parent, state)
		if err != nil {
			t.Fatalf("terminal %s: %v", state, err)
		}
		if applied || child.Kind != "" {
			t.Fatalf("terminal %s 必须跳过 applied=%v child=%+v", state, applied, child)
		}
	}
	pause := StageSignal{Kind: StageSignalPause, CampaignID: campaign, StageIndex: 1}
	if _, _, err := CancelPropagation(pause, StageRunning); !errors.Is(err, ErrStageSignalRule) {
		t.Fatalf("非取消信号: %v", err)
	}
	broken := parent
	broken.CampaignID = "not-a-campaign"
	if _, _, err := CancelPropagation(broken, StageRunning); !errors.Is(err, ErrStageSignalRule) {
		t.Fatalf("非法 campaign: %v", err)
	}
	if _, _, err := CancelPropagation(parent, StageState("bogus")); !errors.Is(err, ErrCampaignStage) {
		t.Fatalf("非法状态: %v", err)
	}
}

func TestM14AS02TerminalIdempotent(t *testing.T) {
	campaign := m14CampaignID(t)
	kinds := []StageSignalKind{StageSignalCancel, StageSignalPause, StageSignalResume, StageSignalUnknown}
	for _, state := range []StageState{StageSucceeded, StageFailed, StageCancelled} {
		for _, kind := range kinds {
			next, changed, err := ApplyStageSignal(state, StageSignal{Kind: kind, CampaignID: campaign, StageIndex: 4})
			if err != nil {
				t.Fatalf("%s + %s: %v", state, kind, err)
			}
			if changed || next != state {
				t.Fatalf("%s + %s 被改写为 %s changed=%v", state, kind, next, changed)
			}
		}
	}
	next, changed, err := ApplyStageSignal(StageCancelled, StageSignal{Kind: StageSignalCancel, CampaignID: campaign, StageIndex: 4})
	if err != nil || changed || next != StageCancelled {
		t.Fatalf("重复取消必须幂等 next=%s changed=%v err=%v", next, changed, err)
	}
}

func TestM14AS02SignalStates(t *testing.T) {
	campaign := m14CampaignID(t)
	signal := func(kind StageSignalKind) StageSignal {
		return StageSignal{Kind: kind, CampaignID: campaign, StageIndex: 2}
	}
	cases := []struct {
		name    string
		state   StageState
		kind    StageSignalKind
		want    StageState
		changed bool
		wantErr bool
	}{
		{name: "queued 暂停", state: StageQueued, kind: StageSignalPause, want: StagePaused, changed: true},
		{name: "running 暂停", state: StageRunning, kind: StageSignalPause, want: StagePaused, changed: true},
		{name: "paused 再暂停", state: StagePaused, kind: StageSignalPause, want: StagePaused},
		{name: "paused 恢复", state: StagePaused, kind: StageSignalResume, want: StageQueued, changed: true},
		{name: "running 恢复", state: StageRunning, kind: StageSignalResume, want: StageRunning},
		{name: "queued 恢复", state: StageQueued, kind: StageSignalResume, want: StageQueued},
		{name: "running 落 unknown", state: StageRunning, kind: StageSignalUnknown, want: StageNeedsReconciliation, changed: true},
		{name: "needs 再次 unknown", state: StageNeedsReconciliation, kind: StageSignalUnknown, want: StageNeedsReconciliation},
		{name: "queued unknown 非法", state: StageQueued, kind: StageSignalUnknown, want: StageQueued, wantErr: true},
		{name: "needs 恢复非法", state: StageNeedsReconciliation, kind: StageSignalResume, want: StageNeedsReconciliation, wantErr: true},
		{name: "needs 暂停非法", state: StageNeedsReconciliation, kind: StageSignalPause, want: StageNeedsReconciliation, wantErr: true},
		{name: "needs 取消", state: StageNeedsReconciliation, kind: StageSignalCancel, want: StageCancelled, changed: true},
	}
	for _, tc := range cases {
		next, changed, err := ApplyStageSignal(tc.state, signal(tc.kind))
		if tc.wantErr {
			if !errors.Is(err, ErrStageSignalRule) {
				t.Fatalf("%s: %v", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if next != tc.want || changed != tc.changed {
			t.Fatalf("%s: got %s changed=%v want %s changed=%v", tc.name, next, changed, tc.want, tc.changed)
		}
	}
	if _, _, err := ApplyStageSignal(StageRunning, StageSignal{Kind: StageSignalKind("explode"), CampaignID: campaign, StageIndex: 0}); !errors.Is(err, ErrStageSignalRule) {
		t.Fatalf("未知信号: %v", err)
	}
	if _, _, err := ApplyStageSignal(StageRunning, StageSignal{Kind: StageSignalCancel, CampaignID: campaign, StageIndex: -1}); !errors.Is(err, ErrStageSignalRule) {
		t.Fatalf("非法阶段序号: %v", err)
	}
}
