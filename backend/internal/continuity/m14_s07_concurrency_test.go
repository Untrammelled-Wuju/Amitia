package continuity

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestM14AS07RepeatedTick(t *testing.T) {
	campaign := m14CampaignID(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	board := NewStageBoard()
	tick := StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageQueued}
	first, err := PlanStageTick(board, tick, now)
	if err != nil {
		t.Fatalf("首次 tick: %v", err)
	}
	if !first.Dispatched || first.Kind != StageIntentDispatch {
		t.Fatalf("首次 tick 未派发: %+v", first)
	}
	for index := 0; index < 5; index++ {
		again, err := PlanStageTick(board, tick, now)
		if err != nil {
			t.Fatalf("重复 tick %d: %v", index, err)
		}
		if again.Dispatched || again.Kind != StageIntentNone {
			t.Fatalf("重复 tick %d 重复派发: %+v", index, again)
		}
		if again.TaskRunID != first.TaskRunID {
			t.Fatalf("重复 tick 任务 ID 漂移 %s != %s", again.TaskRunID, first.TaskRunID)
		}
	}
	if board.TaskCount() != 1 {
		t.Fatalf("阶段任务数=%d want 1", board.TaskCount())
	}
	nextAttempt := tick
	nextAttempt.Attempt = 2
	retry, err := PlanStageTick(board, nextAttempt, now)
	if err != nil {
		t.Fatalf("重试 tick: %v", err)
	}
	if !retry.Dispatched || retry.TaskRunID == first.TaskRunID {
		t.Fatalf("重试必须新建任务: %+v", retry)
	}
	if board.TaskCount() != 2 {
		t.Fatalf("阶段任务数=%d want 2", board.TaskCount())
	}
}

func TestM14AS07DeterministicID(t *testing.T) {
	campaign := m14CampaignID(t)
	board := NewStageBoard()
	for index := 0; index < 3; index++ {
		id, err := CampaignStageTaskRunID(campaign, 2, 1)
		if err != nil {
			t.Fatalf("确定性 ID: %v", err)
		}
		if !board.Reserve(id) && index == 0 {
			t.Fatal("首次预留必须成功")
		}
		if index > 0 && board.Reserve(id) {
			t.Fatal("同一确定性 ID 不得重复预留")
		}
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	tick := StageTick{CampaignID: campaign, StageIndex: 2, Attempt: 1, State: StageQueued}
	plan, err := PlanStageTick(board, tick, now)
	if err != nil {
		t.Fatalf("已预留 tick: %v", err)
	}
	if plan.Dispatched {
		t.Fatalf("已预留阶段不得再派发: %+v", plan)
	}
	other, err := CampaignStageTaskRunID(campaign, 3, 1)
	if err != nil {
		t.Fatalf("阶段 3 ID: %v", err)
	}
	if board.Reserved(other) {
		t.Fatal("不同阶段不得共享任务")
	}
}

func TestM14AS07CrashRecovery(t *testing.T) {
	campaign := m14CampaignID(t)
	checkpoint := m14Checkpoint(t, campaign, 2, 1, 5)
	recovery, err := PlanRecovery(campaign, checkpoint, 1, checkpoint.Baseline())
	if err != nil {
		t.Fatalf("崩溃恢复: %v", err)
	}
	if !recovery.Resumed || recovery.Rerun {
		t.Fatalf("恢复必须续跑而非重跑: %+v", recovery)
	}
	if recovery.TaskRunID != checkpoint.TaskRunID {
		t.Fatalf("恢复任务 ID=%s want %s", recovery.TaskRunID, checkpoint.TaskRunID)
	}
	if recovery.Checkpoint.CheckpointVersion != 5 {
		t.Fatalf("恢复必须保留 checkpoint 版本，当前 %d", recovery.Checkpoint.CheckpointVersion)
	}
	if recovery.StageIndex != 2 || recovery.Attempt != 1 {
		t.Fatalf("恢复位置=%d/%d", recovery.StageIndex, recovery.Attempt)
	}
	advanced := checkpoint
	advanced.CheckpointVersion = 6
	advanced.Generation = 2
	recovered, err := PlanRecovery(campaign, advanced, 1, advanced.Baseline())
	if err != nil {
		t.Fatalf("推进后恢复: %v", err)
	}
	if recovered.Checkpoint.CheckpointVersion != 6 || recovered.TaskRunID != checkpoint.TaskRunID {
		t.Fatalf("推进后恢复=%+v", recovered)
	}
}

func TestM14AS07RecoveryBaselineDrift(t *testing.T) {
	campaign := m14CampaignID(t)
	checkpoint := m14Checkpoint(t, campaign, 1, 1, 4)
	baseline := checkpoint.Baseline()
	for _, drifted := range []BaselineRevision{
		{Generation: baseline.Generation + 1, CheckpointVersion: baseline.CheckpointVersion, DefinitionFingerprint: baseline.DefinitionFingerprint},
		{Generation: baseline.Generation, CheckpointVersion: baseline.CheckpointVersion - 1, DefinitionFingerprint: baseline.DefinitionFingerprint},
		{Generation: baseline.Generation, CheckpointVersion: baseline.CheckpointVersion, DefinitionFingerprint: "fp-other"},
	} {
		if _, err := PlanRecovery(campaign, checkpoint, 1, drifted); !errors.Is(err, ErrStageCheckpoint) {
			t.Fatalf("基线漂移未拒绝 %+v: %v", drifted, err)
		}
	}
	wrongAttempt := checkpoint
	wrongAttempt.TaskRunID = CampaignStageIDPrefix + "00000000000000000000000a"
	if _, err := PlanRecovery(campaign, wrongAttempt, 1, baseline); !errors.Is(err, ErrStageCheckpoint) {
		t.Fatalf("任务 ID 被篡改: %v", err)
	}
	if _, err := PlanRecovery(campaign, checkpoint, 0, baseline); !errors.Is(err, ErrStageCheckpoint) {
		t.Fatalf("非法 attempt: %v", err)
	}
}

func TestM14AS07ScopeSwitchLease(t *testing.T) {
	campaign := m14CampaignID(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	board := NewStageBoard()
	local, err := board.Claim(campaign, 0, "device-local", now, time.Minute)
	if err != nil {
		t.Fatalf("本机 claim: %v", err)
	}
	if err := board.Commit(campaign, 0, local.LeaseID, "device-local", now); err != nil {
		t.Fatalf("本机提交: %v", err)
	}
	if _, err := board.Claim(campaign, 0, "device-remote", now, time.Minute); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("远端抢占必须拒绝: %v", err)
	}
	if err := board.Commit(campaign, 0, local.LeaseID, "device-remote", now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("远端旧租约写入必须拒绝: %v", err)
	}
	if err := board.Commit(campaign, 0, StageLeaseIDPrefix+"ffffffffffffffffffffffff", "device-local", now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("错误 leaseId 必须拒绝: %v", err)
	}
	unknown := local
	unknown.State = StageLeaseUnknown
	if err := board.Store(campaign, 0, unknown); err != nil {
		t.Fatalf("落 unknown: %v", err)
	}
	if _, err := board.Claim(campaign, 0, "device-remote", now, time.Minute); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("unknown 未确认前不得抢占: %v", err)
	}
	confirmed := unknown
	confirmed.State = StageLeaseConfirmed
	if err := board.Store(campaign, 0, confirmed); err != nil {
		t.Fatalf("人工确认: %v", err)
	}
	if err := board.Commit(campaign, 0, local.LeaseID, "device-local", now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("确认后旧租约必须失效: %v", err)
	}
	remote, err := board.Claim(campaign, 0, "device-remote", now, time.Minute)
	if err != nil {
		t.Fatalf("切换后远端 claim: %v", err)
	}
	if remote.HolderID != "device-remote" {
		t.Fatalf("新租约持有者=%s", remote.HolderID)
	}
	later := now.Add(2 * time.Minute)
	if err := board.Commit(campaign, 0, remote.LeaseID, "device-remote", later); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("过期租约写入必须拒绝: %v", err)
	}
}

func TestM14AS07ConcurrentClaim(t *testing.T) {
	campaign := m14CampaignID(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	board := NewStageBoard()
	const workers = 32
	var wait sync.WaitGroup
	var lock sync.Mutex
	winners := make([]StageLease, 0, workers)
	rejected := 0
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			holder := "device-" + string(rune('a'+index%26)) + string(rune('0'+index/26))
			lease, err := board.Claim(campaign, 3, holder, now, time.Minute)
			lock.Lock()
			defer lock.Unlock()
			if err != nil {
				if !errors.Is(err, ErrStageLeaseRule) {
					t.Errorf("并发 claim 错误类型: %v", err)
				}
				rejected++
				return
			}
			winners = append(winners, lease)
		}(index)
	}
	wait.Wait()
	if len(winners) != 1 {
		t.Fatalf("并发 claim 成功数=%d want 1", len(winners))
	}
	if rejected != workers-1 {
		t.Fatalf("拒绝数=%d want %d", rejected, workers-1)
	}
	stored, ok := board.Lease(campaign, 3)
	if !ok || stored.LeaseID != winners[0].LeaseID {
		t.Fatalf("存储租约=%+v ok=%v", stored, ok)
	}
}

func TestM14AS07ConcurrentTick(t *testing.T) {
	campaign := m14CampaignID(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	board := NewStageBoard()
	tick := StageTick{CampaignID: campaign, StageIndex: 1, Attempt: 1, State: StageQueued}
	const workers = 32
	var wait sync.WaitGroup
	var lock sync.Mutex
	dispatched := 0
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			plan, err := PlanStageTick(board, tick, now)
			if err != nil {
				t.Errorf("并发 tick: %v", err)
				return
			}
			if plan.Dispatched {
				lock.Lock()
				dispatched++
				lock.Unlock()
			}
		}()
	}
	wait.Wait()
	if dispatched != 1 {
		t.Fatalf("并发 tick 派发数=%d want 1", dispatched)
	}
	if board.TaskCount() != 1 {
		t.Fatalf("并发 tick 任务数=%d want 1", board.TaskCount())
	}
}

func TestM14AS07NoDispatchStates(t *testing.T) {
	campaign := m14CampaignID(t)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	fresh := m14Lease(t, now, StageLeaseRunning, time.Minute)
	expired := m14Lease(t, now, StageLeaseRunning, -time.Minute)
	cases := []struct {
		name  string
		tick  StageTick
		want  StageIntentKind
		leaks bool
	}{
		{name: "succeeded", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageSucceeded}, want: StageIntentNone},
		{name: "failed", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageFailed}, want: StageIntentNone},
		{name: "cancelled", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageCancelled}, want: StageIntentNone},
		{name: "paused", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StagePaused}, want: StageIntentWait},
		{name: "needs", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageNeedsReconciliation}, want: StageIntentReconcile},
		{name: "running fresh", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageRunning, Lease: &fresh}, want: StageIntentNone},
		{name: "running expired", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageRunning, Lease: &expired}, want: StageIntentReconcile},
		{name: "queued", tick: StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageQueued}, want: StageIntentDispatch, leaks: true},
	}
	for _, tc := range cases {
		board := NewStageBoard()
		plan, err := PlanStageTick(board, tc.tick, now)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if plan.Kind != tc.want {
			t.Fatalf("%s: kind=%s want %s", tc.name, plan.Kind, tc.want)
		}
		if plan.Dispatched != tc.leaks {
			t.Fatalf("%s: dispatched=%v want %v", tc.name, plan.Dispatched, tc.leaks)
		}
		if !tc.leaks && board.TaskCount() != 0 {
			t.Fatalf("%s 产生了阶段任务", tc.name)
		}
	}
	board := NewStageBoard()
	if _, err := PlanStageTick(board, StageTick{CampaignID: campaign, StageIndex: 0, Attempt: 1, State: StageRunning}, now); !errors.Is(err, ErrStageLeaseRule) {
		t.Fatalf("running 缺租约: %v", err)
	}
	if _, err := PlanStageTick(nil, StageTick{CampaignID: campaign}, now); !errors.Is(err, ErrStageInput) {
		t.Fatalf("缺 board: %v", err)
	}
	if _, err := PlanStageTick(board, StageTick{CampaignID: campaign, StageIndex: -1, Attempt: 1, State: StageQueued}, now); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("非法阶段: %v", err)
	}
}
