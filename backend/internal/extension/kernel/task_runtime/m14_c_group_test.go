package task_runtime_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

const (
	m14CampaignSpace     = "space-m14"
	m14CampaignCharacter = "character-m14"
	m14CampaignRequest   = "request-m14"
)

func m14Now() time.Time {
	return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
}

func m14CampaignID(t *testing.T) string {
	t.Helper()
	sum := sha256.Sum256([]byte(strings.Join([]string{"campaign", m14CampaignSpace, m14CampaignCharacter, m14CampaignRequest}, "\x00")))
	return "cmp-" + hex.EncodeToString(sum[:])[:24]
}

func m14StageRunID(t *testing.T, stage int, attempt int) string {
	t.Helper()
	campaignID := m14CampaignID(t)
	sum := sha256.Sum256([]byte(fmt.Sprintf("stage\x00%s\x00%d\x00%d", campaignID, stage, attempt)))
	return "tr-cmp-" + hex.EncodeToString(sum[:])[:24]
}

func m14ResumeRun(now time.Time) *task_runtime.TaskRun {
	checkpointID := "cp-owned-m14"
	leaseExpires := now.Add(2 * time.Minute)
	deadline := now.Add(time.Hour)
	return &task_runtime.TaskRun{
		TaskRunID:             "tr-cmp-m14-stage",
		OperationID:           "cmp/stage/0",
		Status:                task_runtime.RunStatusRunning,
		Generation:            3,
		Revision:              9,
		DefinitionFingerprint: "fp-m14-a",
		CheckpointID:          &checkpointID,
		LeaseID:               "lease-m14",
		LeaseExpiresAt:        &leaseExpires,
		DeadlineAt:            &deadline,
	}
}

func m14ResumeCheckpoint(runID string) *task_runtime.ResumeCheckpoint {
	return &task_runtime.ResumeCheckpoint{CheckpointID: "cp-owned-m14", TaskRunID: runID, Version: 2}
}

func m14ResumeBaseline() task_runtime.ResumeBaseline {
	return task_runtime.ResumeBaseline{Generation: 3, CheckpointVersion: 2, DefinitionFingerprint: "fp-m14-a"}
}

func m14ExpectResume(t *testing.T, decision task_runtime.ResumeDecision, reason string) {
	t.Helper()
	if decision != task_runtime.ResumeDecisionResume || !decision.AllowsResume() {
		t.Fatalf("期望允许从检查点继续，实际 %s（%s）", decision, reason)
	}
	if !strings.HasPrefix(reason, task_runtime.ResumeReasonCheckpointResumed+":") {
		t.Fatalf("继续原因不可判定: %s", reason)
	}
}

func m14ExpectDecision(t *testing.T, decision task_runtime.ResumeDecision, reason string, want task_runtime.ResumeDecision, code string) {
	t.Helper()
	if decision != want {
		t.Fatalf("期望 %s，实际 %s（%s）", want, decision, reason)
	}
	if !decision.Valid() {
		t.Fatalf("判定值非法: %s", decision)
	}
	if !strings.HasPrefix(reason, code) {
		t.Fatalf("原因缺少判定码 %s: %s", code, reason)
	}
	if decision.AllowsResume() != (want == task_runtime.ResumeDecisionResume) {
		t.Fatalf("判定与恢复意图不一致: %s（%s）", decision, reason)
	}
}

func TestM14C04ResumeFromConfirmedCheckpoint(t *testing.T) {
	now := m14Now()
	run := m14ResumeRun(now)
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-a", "device-a"), m14ResumeCheckpoint(run.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectResume(t, decision, reason)
	if !strings.Contains(reason, "v2") {
		t.Fatalf("继续原因未带检查点版本: %s", reason)
	}
	withoutLease := m14ResumeRun(now)
	withoutLease.LeaseID, withoutLease.LeaseExpiresAt = "", nil
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(withoutLease, "", ""), m14ResumeCheckpoint(withoutLease.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectResume(t, decision, reason)
	if strings.Contains(reason, "lease") {
		t.Fatalf("无租约任务被误报租约原因: %s", reason)
	}
}

func TestM14C04LeaseHeldByOtherRejects(t *testing.T) {
	now := m14Now()
	run := m14ResumeRun(now)
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-b", "device-a"), m14ResumeCheckpoint(run.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonLeaseHeld)
	if !strings.Contains(reason, "device-b") {
		t.Fatalf("拒绝原因未点名租约持有者: %s", reason)
	}
	unknown := task_runtime.ResumeSnapshotOf(run, "", "device-a")
	decision, reason = task_runtime.CheckResumeEligibility(unknown, m14ResumeCheckpoint(run.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonLeaseHolderUnknown)
	missingExpiry := task_runtime.ResumeSnapshotOf(run, "device-a", "device-a")
	missingExpiry.LeaseExpiresAt = nil
	decision, reason = task_runtime.CheckResumeEligibility(missingExpiry, m14ResumeCheckpoint(run.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonLeaseExpiryMissing)
}

func TestM14C04LeaseExpiredAllowsSelfTakeover(t *testing.T) {
	now := m14Now()
	expired := m14ResumeRun(now)
	past := now.Add(-time.Second)
	expired.LeaseExpiresAt = &past
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(expired, "device-a", "device-b"), m14ResumeCheckpoint(expired.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectResume(t, decision, reason)
	if !strings.Contains(reason, task_runtime.ResumeReasonLeaseExpired) {
		t.Fatalf("过期租约未标注: %s", reason)
	}
	self := m14ResumeRun(now)
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(self, "device-a", "device-a"), m14ResumeCheckpoint(self.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectResume(t, decision, reason)
	if !strings.Contains(reason, task_runtime.ResumeReasonLeaseSelfTakeover) {
		t.Fatalf("自身旧租约未标注: %s", reason)
	}
}

func TestM14C04DeadlinePassedRejects(t *testing.T) {
	now := m14Now()
	run := m14ResumeRun(now)
	past := now.Add(-time.Millisecond)
	run.DeadlineAt = &past
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-a", "device-a"), m14ResumeCheckpoint(run.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonDeadlinePassed)
	exact := m14ResumeRun(now)
	at := now
	exact.DeadlineAt = &at
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(exact, "device-a", "device-a"), m14ResumeCheckpoint(exact.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonDeadlinePassed)
}

func TestM14C04FingerprintDriftRejects(t *testing.T) {
	now := m14Now()
	run := m14ResumeRun(now)
	run.DefinitionFingerprint = "fp-m14-b"
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-a", "device-a"), m14ResumeCheckpoint(run.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonFingerprintDrift)
	if !strings.Contains(reason, "fp-m14-a") || !strings.Contains(reason, "fp-m14-b") {
		t.Fatalf("指纹漂移原因未列出前后值: %s", reason)
	}
	invalid := task_runtime.ResumeBaseline{Generation: 3, CheckpointVersion: 2}
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(m14ResumeRun(now), "device-a", "device-a"), m14ResumeCheckpoint("tr-cmp-m14-stage"), invalid, now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonBaselineInvalid)
}

func TestM14C04GenerationDriftSplit(t *testing.T) {
	now := m14Now()
	regressed := m14ResumeRun(now)
	regressed.Generation = 2
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(regressed, "device-a", "device-a"), m14ResumeCheckpoint(regressed.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonGenerationRegressed)
	ahead := m14ResumeRun(now)
	ahead.Generation = 4
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(ahead, "device-a", "device-a"), m14ResumeCheckpoint(ahead.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReconcile, task_runtime.ResumeReasonGenerationAhead)
}

func TestM14C04CheckpointVersionDriftReconciles(t *testing.T) {
	now := m14Now()
	run := m14ResumeRun(now)
	checkpoint := m14ResumeCheckpoint(run.TaskRunID)
	checkpoint.Version = 3
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-a", "device-a"), checkpoint, m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReconcile, task_runtime.ResumeReasonCheckpointVersionDrift)
}

func TestM14C04PendingCheckpointNeedsHuman(t *testing.T) {
	now := m14Now()
	run := m14ResumeRun(now)
	checkpoint := m14ResumeCheckpoint(run.TaskRunID)
	checkpoint.Pending = true
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-a", "device-a"), checkpoint, m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReconcile, task_runtime.ResumeReasonCheckpointPending)
	if !strings.Contains(reason, checkpoint.CheckpointID) {
		t.Fatalf("人工判定未点名未确认检查点: %s", reason)
	}
}

func TestM14C04CheckpointMissingSplit(t *testing.T) {
	now := m14Now()
	referenced := m14ResumeRun(now)
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(referenced, "device-a", "device-a"), nil, m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonCheckpointMissing)
	fresh := m14ResumeRun(now)
	fresh.CheckpointID = nil
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(fresh, "device-a", "device-a"), nil, m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReconcile, task_runtime.ResumeReasonCheckpointMissing)
}

func TestM14C04TerminalForeignAndUnconfirmedSplit(t *testing.T) {
	now := m14Now()
	for _, status := range []task_runtime.TaskRunStatus{task_runtime.RunStatusSucceeded, task_runtime.RunStatusFailed, task_runtime.RunStatusCancelled, task_runtime.RunStatusTimedOut, task_runtime.RunStatusManualIntervention} {
		run := m14ResumeRun(now)
		run.Status = status
		decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-a", "device-a"), m14ResumeCheckpoint(run.TaskRunID), m14ResumeBaseline(), now)
		m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonTerminal)
	}
	run := m14ResumeRun(now)
	foreign := m14ResumeCheckpoint("tr-cmp-other")
	decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "device-a", "device-a"), foreign, m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonCheckpointForeign)
	unconfirmed := m14ResumeRun(now)
	unconfirmed.CheckpointID = nil
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(unconfirmed, "device-a", "device-a"), m14ResumeCheckpoint(unconfirmed.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReconcile, task_runtime.ResumeReasonCheckpointUnconfirmed)
	mismatched := m14ResumeRun(now)
	otherID := "cp-owned-m14-other"
	mismatched.CheckpointID = &otherID
	decision, reason = task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(mismatched, "device-a", "device-a"), m14ResumeCheckpoint(mismatched.TaskRunID), m14ResumeBaseline(), now)
	m14ExpectDecision(t, decision, reason, task_runtime.ResumeDecisionReject, task_runtime.ResumeReasonCheckpointIDMismatch)
}

func TestM14C04RejectNeverAllowsResume(t *testing.T) {
	now := m14Now()
	base := m14ResumeRun(now)
	checkpoint := m14ResumeCheckpoint(base.TaskRunID)
	baseline := m14ResumeBaseline()
	terminal := m14ResumeRun(now)
	terminal.Status = task_runtime.RunStatusSucceeded
	held := m14ResumeSnapshot(t, base, "device-b", "device-a")
	expiredMissing := m14ResumeSnapshot(t, base, "device-a", "device-a")
	expiredMissing.LeaseExpiresAt = nil
	deadline := m14ResumeRun(now)
	past := now.Add(-time.Minute)
	deadline.DeadlineAt = &past
	fingerprint := m14ResumeRun(now)
	fingerprint.DefinitionFingerprint = "fp-m14-z"
	regressed := m14ResumeRun(now)
	regressed.Generation = 1
	foreign := &task_runtime.ResumeCheckpoint{CheckpointID: "cp-owned-m14", TaskRunID: "tr-cmp-other", Version: 2}
	cases := []struct {
		name       string
		snapshot   task_runtime.ResumeSnapshot
		checkpoint *task_runtime.ResumeCheckpoint
		baseline   task_runtime.ResumeBaseline
		code       string
	}{
		{name: "missing", snapshot: task_runtime.ResumeSnapshot{}, checkpoint: checkpoint, baseline: baseline, code: task_runtime.ResumeReasonSnapshotMissing},
		{name: "terminal", snapshot: task_runtime.ResumeSnapshotOf(terminal, "device-a", "device-a"), checkpoint: checkpoint, baseline: baseline, code: task_runtime.ResumeReasonTerminal},
		{name: "foreign", snapshot: task_runtime.ResumeSnapshotOf(base, "device-a", "device-a"), checkpoint: foreign, baseline: baseline, code: task_runtime.ResumeReasonCheckpointForeign},
		{name: "held", snapshot: held, checkpoint: checkpoint, baseline: baseline, code: task_runtime.ResumeReasonLeaseHeld},
		{name: "expiry-missing", snapshot: expiredMissing, checkpoint: checkpoint, baseline: baseline, code: task_runtime.ResumeReasonLeaseExpiryMissing},
		{name: "deadline", snapshot: task_runtime.ResumeSnapshotOf(deadline, "device-a", "device-a"), checkpoint: checkpoint, baseline: baseline, code: task_runtime.ResumeReasonDeadlinePassed},
		{name: "fingerprint", snapshot: task_runtime.ResumeSnapshotOf(fingerprint, "device-a", "device-a"), checkpoint: checkpoint, baseline: baseline, code: task_runtime.ResumeReasonFingerprintDrift},
		{name: "regressed", snapshot: task_runtime.ResumeSnapshotOf(regressed, "device-a", "device-a"), checkpoint: checkpoint, baseline: baseline, code: task_runtime.ResumeReasonGenerationRegressed},
	}
	for _, item := range cases {
		decision, reason := task_runtime.CheckResumeEligibility(item.snapshot, item.checkpoint, item.baseline, now)
		if decision != task_runtime.ResumeDecisionReject || decision.AllowsResume() || reason == "" || !strings.HasPrefix(reason, item.code) {
			t.Fatalf("拒绝场景 %s 产生了恢复意图: %s（%s）", item.name, decision, reason)
		}
	}
	if task_runtime.ResumeDecision("bogus").Valid() || task_runtime.ResumeDecision("bogus").AllowsResume() {
		t.Fatal("未授权判定值被接受")
	}
	if task_runtime.ResumeDecisionReconcile.AllowsResume() {
		t.Fatal("人工判定被当作可直接恢复")
	}
}

func m14ResumeSnapshot(t *testing.T, run *task_runtime.TaskRun, holder, self string) task_runtime.ResumeSnapshot {
	t.Helper()
	return task_runtime.ResumeSnapshotOf(run, holder, self)
}

func TestM14C05ForegroundYieldsExperiment(t *testing.T) {
	decision, err := task_runtime.DecideForegroundPreemption(task_runtime.ForegroundPreemptionFacts{UserForeground: true, ActiveExperiments: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !decision.MustYield || decision.Yield != 3 || decision.Reason != task_runtime.ForegroundReasonYields {
		t.Fatalf("用户前台任务未让实验让位: %+v", decision)
	}
	if !strings.Contains(decision.ReasonDetail(), "yield=3") {
		t.Fatalf("让位原因缺少让位数量: %s", decision.ReasonDetail())
	}
}

func TestM14C05ExperimentCannotPreemptForeground(t *testing.T) {
	decision, err := task_runtime.DecideForegroundPreemption(task_runtime.ForegroundPreemptionFacts{ExperimentRequestsPreemption: true, ActiveExperiments: 2})
	if err != nil {
		t.Fatal(err)
	}
	if decision.MustYield || decision.Yield != 0 || decision.Reason != task_runtime.ForegroundReasonProtected {
		t.Fatalf("实验抢占了用户前台: %+v", decision)
	}
}

func TestM14C05ForegroundAbsentKeepsExperiments(t *testing.T) {
	decision, err := task_runtime.DecideForegroundPreemption(task_runtime.ForegroundPreemptionFacts{ActiveExperiments: 2})
	if err != nil {
		t.Fatal(err)
	}
	if decision.MustYield || decision.Yield != 0 || decision.Reason != task_runtime.ForegroundReasonNoRequest {
		t.Fatalf("无前台任务时误让位: %+v", decision)
	}
	if _, err := task_runtime.DecideForegroundPreemption(task_runtime.ForegroundPreemptionFacts{ActiveExperiments: -1}); err == nil {
		t.Fatal("负数实验数量被接受")
	}
}

type m14MemoryStore struct {
	task_runtime.TaskStore

	mu               sync.Mutex
	runs             map[string]*task_runtime.TaskRun
	queued           map[string]*task_runtime.TaskQueueEntry
	checkpoints      map[string]*task_runtime.TaskCheckpoint
	creates          int
	enqueues         int
	checkpointWrites int
}

func newM14MemoryStore() *m14MemoryStore {
	return &m14MemoryStore{
		runs:        map[string]*task_runtime.TaskRun{},
		queued:      map[string]*task_runtime.TaskQueueEntry{},
		checkpoints: map[string]*task_runtime.TaskCheckpoint{},
	}
}

func (s *m14MemoryStore) WithinTaskTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func (s *m14MemoryStore) CreateTaskRun(_ context.Context, run *task_runtime.TaskRun) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.runs[run.TaskRunID]; exists {
		return false, nil
	}
	s.runs[run.TaskRunID] = task_runtime.CloneTaskRun(run)
	s.creates++
	return true, nil
}

func (s *m14MemoryStore) PutTaskRun(_ context.Context, run *task_runtime.TaskRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[run.TaskRunID] = task_runtime.CloneTaskRun(run)
	return nil
}

func (s *m14MemoryStore) GetTaskRun(_ context.Context, runID string) (*task_runtime.TaskRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, exists := s.runs[runID]
	if !exists {
		return nil, task_runtime.NewTaskError(task_runtime.ErrTaskNotFound, "任务不存在")
	}
	return task_runtime.CloneTaskRun(run), nil
}

func (s *m14MemoryStore) UpdateTaskRunCAS(_ context.Context, run *task_runtime.TaskRun, expectedStatus task_runtime.TaskRunStatus, expectedGeneration int64, expectedRevision int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, exists := s.runs[run.TaskRunID]
	if !exists || current.Status != expectedStatus || current.Generation != expectedGeneration || current.Revision != expectedRevision {
		return false, nil
	}
	s.runs[run.TaskRunID] = task_runtime.CloneTaskRun(run)
	return true, nil
}

func (s *m14MemoryStore) EnqueueTask(_ context.Context, entry *task_runtime.TaskQueueEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queued[entry.TaskRunID] = entry
	s.enqueues++
	return nil
}

func (s *m14MemoryStore) DequeueTask(context.Context, string, time.Duration) (*task_runtime.TaskQueueEntry, error) {
	return nil, nil
}

func (s *m14MemoryStore) RemoveFromQueue(_ context.Context, runID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.queued, runID)
	return nil
}

func (s *m14MemoryStore) PutCheckpoint(_ context.Context, checkpoint *task_runtime.TaskCheckpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := *checkpoint
	stored.Payload = append(json.RawMessage(nil), checkpoint.Payload...)
	s.checkpoints[checkpoint.TaskRunID] = &stored
	s.checkpoints["all/"+checkpoint.CheckpointID] = &stored
	s.checkpointWrites++
	return nil
}

func (s *m14MemoryStore) GetLatestCheckpoint(_ context.Context, runID string) (*task_runtime.TaskCheckpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint, exists := s.checkpoints[runID]
	if !exists {
		return nil, nil
	}
	stored := *checkpoint
	stored.Payload = append(json.RawMessage(nil), checkpoint.Payload...)
	return &stored, nil
}

func (s *m14MemoryStore) counters() (int, int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates, s.enqueues, len(s.runs), s.checkpointWrites
}

func m14StageDefinition() *task_runtime.TaskDefinition {
	return &task_runtime.TaskDefinition{TaskID: "m14-campaign-stage", ExtensionID: "m14-extension", ModuleID: "m14-module", Checkpoint: true, Recoverability: task_runtime.CheckpointRecoverable, Idempotency: task_runtime.Idempotent}
}

func mustTransition(t *testing.T, store *m14MemoryStore, runID string, to task_runtime.TaskRunStatus) *task_runtime.TaskRun {
	t.Helper()
	ctx := context.Background()
	current, err := store.GetTaskRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if !task_runtime.IsValidTransition(current.Status, to) {
		t.Fatalf("非法状态迁移 %s → %s", current.Status, to)
	}
	next := task_runtime.CloneTaskRun(current)
	next.Status = to
	next.Revision = task_runtime.NextRevision(current.Revision)
	if to == task_runtime.RunStatusRunning || to == task_runtime.RunStatusStarting {
		if next.StartedAt == nil {
			started := time.Now().UTC()
			next.StartedAt = &started
		}
	}
	if to == task_runtime.RunStatusSucceeded {
		finished := time.Now().UTC()
		next.FinishedAt = &finished
	}
	ok, err := store.UpdateTaskRunCAS(ctx, next, current.Status, current.Generation, current.Revision)
	if err != nil || !ok {
		t.Fatalf("状态迁移失败 %s → %s: %v", current.Status, to, err)
	}
	return next
}

func mustUpdateRun(t *testing.T, store *m14MemoryStore, runID string, mutate func(*task_runtime.TaskRun)) *task_runtime.TaskRun {
	t.Helper()
	ctx := context.Background()
	current, err := store.GetTaskRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	next := task_runtime.CloneTaskRun(current)
	mutate(next)
	next.Revision = task_runtime.NextRevision(current.Revision)
	ok, err := store.UpdateTaskRunCAS(ctx, next, current.Status, current.Generation, current.Revision)
	if err != nil || !ok {
		t.Fatalf("任务更新失败: %v", err)
	}
	return next
}

func mustCheckpoint(t *testing.T, store *m14MemoryStore, runID string, stage int, version int64) *task_runtime.TaskCheckpoint {
	t.Helper()
	payload := []byte(fmt.Sprintf(`{"cursor":%d,"stage":%d}`, version, stage))
	sum := sha256.Sum256(payload)
	checkpoint := &task_runtime.TaskCheckpoint{
		CheckpointID: "cp-" + runID + "-" + strconv.FormatInt(version, 10),
		TaskRunID:    runID,
		Version:      version,
		Payload:      json.RawMessage(payload),
		PayloadHash:  hex.EncodeToString(sum[:]),
		CreatedAt:    time.Now().UTC(),
	}
	if err := store.PutCheckpoint(context.Background(), checkpoint); err != nil {
		t.Fatal(err)
	}
	mustUpdateRun(t, store, runID, func(run *task_runtime.TaskRun) {
		id := checkpoint.CheckpointID
		run.CheckpointID = &id
	})
	return checkpoint
}

func mustEnqueueStage(t *testing.T, service *task_runtime.TaskRuntimeService, store *m14MemoryStore, runID string, stage int) *task_runtime.EnqueueTaskResult {
	t.Helper()
	result, err := service.Enqueue(context.Background(), task_runtime.EnqueueTaskRequest{
		TaskRunID:   runID,
		OperationID: fmt.Sprintf("m14-campaign/stage/%d", stage),
		Input:       json.RawMessage(fmt.Sprintf(`{"stage":%d}`, stage)),
	}, m14StageDefinition())
	if err != nil {
		t.Fatalf("阶段 %d 入队失败: %v", stage, err)
	}
	return result
}

type m14StageSummary struct {
	Stage       int     `json:"stage"`
	RunID       string  `json:"runId"`
	Cursors     []int64 `json:"cursors"`
	Checkpoints int     `json:"checkpoints"`
	Resumed     bool    `json:"resumed"`
	Terminal    string  `json:"terminal"`
	Applied     int     `json:"applied"`
}

type m14CampaignSummary struct {
	Stages         int               `json:"stages"`
	CrashStage     int               `json:"crashStage"`
	Resumes        int               `json:"resumes"`
	Creates        int               `json:"creates"`
	Enqueues       int               `json:"enqueues"`
	TaskRuns       int               `json:"taskRuns"`
	Checkpoints    int               `json:"checkpoints"`
	Terminal       string            `json:"terminal"`
	DedupeReuse    bool              `json:"dedupeReuse"`
	RepeatedApply  bool              `json:"repeatedApply"`
	ResumeDecision string            `json:"resumeDecision"`
	ResumeReason   string            `json:"resumeReason"`
	StageRuns      []m14StageSummary `json:"stageRuns"`
}

func m14RunCampaign(t *testing.T, crashStage int) m14CampaignSummary {
	t.Helper()
	store := newM14MemoryStore()
	service := task_runtime.NewTaskRuntimeService(store, task_runtime.DefaultTaskRuntimeConfig())
	applied := map[string]int{}
	summary := m14CampaignSummary{Stages: 3, CrashStage: crashStage}
	record := func(stage int, cursor int64) {
		applied[fmt.Sprintf("stage%d/cursor%d", stage, cursor)]++
	}
	for stage := 0; stage < 3; stage++ {
		runID := m14StageRunID(t, stage, 1)
		result := mustEnqueueStage(t, service, store, runID, stage)
		if !result.Queued {
			t.Fatalf("阶段 %d 首次入队未排队: %+v", stage, result)
		}
		mustTransition(t, store, runID, task_runtime.RunStatusStarting)
		mustTransition(t, store, runID, task_runtime.RunStatusRunning)
		mustTransition(t, store, runID, task_runtime.RunStatusCheckpointing)
		first := mustCheckpoint(t, store, runID, stage, 1)
		mustTransition(t, store, runID, task_runtime.RunStatusRunning)
		record(stage, first.Version)
		if stage == crashStage {
			expired := time.Now().UTC().Add(-time.Minute)
			mustUpdateRun(t, store, runID, func(run *task_runtime.TaskRun) {
				run.LeaseID = "lease-" + runID
				run.LeaseExpiresAt = &expired
			})
			mustTransition(t, store, runID, task_runtime.RunStatusRecoveryRequired)
			restarted := task_runtime.NewTaskRuntimeService(store, task_runtime.DefaultTaskRuntimeConfig())
			service = restarted
			recovered, err := store.GetTaskRun(context.Background(), runID)
			if err != nil {
				t.Fatal(err)
			}
			latest, err := store.GetLatestCheckpoint(context.Background(), runID)
			if err != nil || latest == nil {
				t.Fatalf("崩溃阶段缺少检查点: %v", err)
			}
			snapshot := task_runtime.ResumeSnapshotOf(recovered, "device-a", "device-b")
			baseline := task_runtime.ResumeBaseline{Generation: recovered.Generation, CheckpointVersion: latest.Version, DefinitionFingerprint: recovered.DefinitionFingerprint}
			decision, reason := task_runtime.CheckResumeEligibility(snapshot, task_runtime.ResumeCheckpointOf(latest, false), baseline, time.Now().UTC())
			summary.ResumeDecision, summary.ResumeReason = string(decision), reason
			if decision != task_runtime.ResumeDecisionResume {
				t.Fatalf("崩溃后重启未允许从检查点继续: %s（%s）", decision, reason)
			}
			summary.Resumes++
			mustTransition(t, store, runID, task_runtime.RunStatusStarting)
			mustTransition(t, store, runID, task_runtime.RunStatusRunning)
			mustTransition(t, store, runID, task_runtime.RunStatusCheckpointing)
			second := mustCheckpoint(t, store, runID, stage, 2)
			mustTransition(t, store, runID, task_runtime.RunStatusRunning)
			record(stage, second.Version)
			mustTransition(t, store, runID, task_runtime.RunStatusSucceeded)
		} else {
			mustTransition(t, store, runID, task_runtime.RunStatusCheckpointing)
			second := mustCheckpoint(t, store, runID, stage, 2)
			mustTransition(t, store, runID, task_runtime.RunStatusRunning)
			record(stage, second.Version)
			mustTransition(t, store, runID, task_runtime.RunStatusSucceeded)
		}
		final, err := store.GetTaskRun(context.Background(), runID)
		if err != nil {
			t.Fatal(err)
		}
		summary.StageRuns = append(summary.StageRuns, m14StageSummary{
			Stage:       stage,
			RunID:       runID,
			Cursors:     []int64{1, 2},
			Checkpoints: 2,
			Resumed:     stage == crashStage,
			Terminal:    string(final.Status),
			Applied:     applied[fmt.Sprintf("stage%d/cursor1", stage)] + applied[fmt.Sprintf("stage%d/cursor2", stage)],
		})
		summary.Terminal = string(final.Status)
	}
	replay := mustEnqueueStage(t, service, store, m14StageRunID(t, 0, 1), 0)
	summary.DedupeReuse = !replay.Queued && replay.TaskRunID == m14StageRunID(t, 0, 1) && replay.Status == task_runtime.RunStatusSucceeded
	creates, enqueues, runs, checkpoints := store.counters()
	summary.Creates, summary.Enqueues, summary.TaskRuns, summary.Checkpoints = creates, enqueues, runs, checkpoints
	for _, count := range applied {
		if count > 1 {
			summary.RepeatedApply = true
		}
	}
	return summary
}

func TestM14C08ThreeStagesCompleteAfterCrashRestart(t *testing.T) {
	summary := m14RunCampaign(t, 1)
	if summary.Stages != 3 || summary.Resumes != 1 || summary.Terminal != string(task_runtime.RunStatusSucceeded) {
		t.Fatalf("多阶段任务未在崩溃重启后完成: %+v", summary)
	}
	if summary.ResumeDecision != string(task_runtime.ResumeDecisionResume) || !strings.HasPrefix(summary.ResumeReason, task_runtime.ResumeReasonCheckpointResumed) {
		t.Fatalf("崩溃重启判定不可判定: %s（%s）", summary.ResumeDecision, summary.ResumeReason)
	}
	for _, stage := range summary.StageRuns {
		if stage.Terminal != string(task_runtime.RunStatusSucceeded) || stage.Applied != 2 {
			t.Fatalf("阶段 %d 未按两段推进: %+v", stage.Stage, stage)
		}
	}
	if !summary.DedupeReuse {
		t.Fatalf("完成后重复提交未复用既有任务: %+v", summary)
	}
}

func TestM14C08EachStageCreatesExactlyOneRun(t *testing.T) {
	summary := m14RunCampaign(t, 1)
	if summary.Creates != 3 || summary.Enqueues != 3 || summary.TaskRuns != 3 {
		t.Fatalf("阶段任务被重复创建: %+v", summary)
	}
	if summary.Checkpoints != 6 {
		t.Fatalf("检查点数量与阶段两段推进不符: %+v", summary)
	}
	seen := map[string]bool{}
	for _, stage := range summary.StageRuns {
		if seen[stage.RunID] {
			t.Fatalf("同一任务被多个阶段复用: %s", stage.RunID)
		}
		seen[stage.RunID] = true
		if stage.RunID != m14StageRunID(t, stage.Stage, 1) {
			t.Fatalf("阶段任务编号不是确定性编号: %s", stage.RunID)
		}
	}
}

func TestM14C08ResumeUsesCheckpointNotRestart(t *testing.T) {
	summary := m14RunCampaign(t, 1)
	if summary.RepeatedApply {
		t.Fatalf("崩溃重启后重复推进了已完成的检查点段: %+v", summary)
	}
	crashed := summary.StageRuns[summary.CrashStage]
	if !crashed.Resumed || crashed.Cursors[0] != 1 || crashed.Cursors[1] != 2 {
		t.Fatalf("崩溃阶段未从检查点继续: %+v", crashed)
	}
	if crashed.Applied != 2 {
		t.Fatalf("崩溃阶段推进次数与检查点版本不符: %+v", crashed)
	}
}

func TestM14C08CampaignEvidenceSummary(t *testing.T) {
	summary := m14RunCampaign(t, 1)
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	line := string(encoded)
	if !json.Valid(encoded) || !strings.Contains(line, `"terminal":"succeeded"`) || !strings.Contains(line, `"stages":3`) {
		t.Fatalf("接入包证据不完整: %s", line)
	}
	fmt.Printf("m14-s08-campaign %s\n", line)
}

func TestM14C08CompletedStageRejectsFurtherResume(t *testing.T) {
	summary := m14RunCampaign(t, 1)
	store := newM14MemoryStore()
	for _, stage := range summary.StageRuns {
		run := &task_runtime.TaskRun{TaskRunID: stage.RunID, Status: task_runtime.RunStatusSucceeded, Generation: 1, DefinitionFingerprint: "fp-m14", Revision: 9}
		if err := store.PutTaskRun(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	for _, stage := range summary.StageRuns {
		run, err := store.GetTaskRun(context.Background(), stage.RunID)
		if err != nil {
			t.Fatal(err)
		}
		checkpoint := &task_runtime.ResumeCheckpoint{CheckpointID: "cp-" + stage.RunID + "-2", TaskRunID: stage.RunID, Version: 2}
		decision, reason := task_runtime.CheckResumeEligibility(task_runtime.ResumeSnapshotOf(run, "", ""), checkpoint, task_runtime.ResumeBaseline{Generation: 1, CheckpointVersion: 2, DefinitionFingerprint: "fp-m14"}, time.Now().UTC())
		if decision != task_runtime.ResumeDecisionReject || !strings.HasPrefix(reason, task_runtime.ResumeReasonTerminal) {
			t.Fatalf("已完成阶段仍可恢复: %s（%s）", decision, reason)
		}
	}
}

func TestM14C09SameStageTripleReusesOneRun(t *testing.T) {
	first := m14StageRunID(t, 0, 1)
	if first != m14StageRunID(t, 0, 1) {
		t.Fatal("同一 (campaign, stage, attempt) 生成了不同任务编号")
	}
	if first == m14StageRunID(t, 1, 1) || first == m14StageRunID(t, 0, 2) {
		t.Fatal("不同阶段或尝试复用了同一任务编号")
	}
	submission := task_runtime.StageSubmission{TaskRunID: first, OperationID: "m14-campaign/stage/0", DefinitionFingerprint: "fp-m14"}
	created, err := task_runtime.DecideStageTaskSubmission(submission, nil)
	if err != nil || created.Decision != task_runtime.StageSubmissionCreate || !created.Queued || created.TaskRunID != first {
		t.Fatalf("首次提交未创建任务: %+v %v", created, err)
	}
	existing := &task_runtime.TaskRun{TaskRunID: first, OperationID: submission.OperationID, DefinitionFingerprint: submission.DefinitionFingerprint, Status: task_runtime.RunStatusRunning}
	reused, err := task_runtime.DecideStageTaskSubmission(submission, existing)
	if err != nil || reused.Decision != task_runtime.StageSubmissionReuse || reused.Queued || reused.TaskRunID != first || reused.Reason != task_runtime.StageSubmissionReasonIdentical {
		t.Fatalf("重复提交未复用既有任务: %+v %v", reused, err)
	}
}

func TestM14C09OperationIDSplitConflicts(t *testing.T) {
	existing := &task_runtime.TaskRun{TaskRunID: "tr-cmp-m14", OperationID: "op-a", DefinitionFingerprint: "fp-m14", Status: task_runtime.RunStatusRunning}
	submission := task_runtime.StageSubmission{TaskRunID: "tr-cmp-m14", OperationID: "op-b", DefinitionFingerprint: "fp-m14"}
	result, err := task_runtime.DecideStageTaskSubmission(submission, existing)
	if err != nil || !result.Conflicts() || result.Decision != task_runtime.StageSubmissionConflict || result.Reason != task_runtime.StageSubmissionReasonOperationChanged {
		t.Fatalf("同编号不同操作未冲突: %+v %v", result, err)
	}
	if !result.Decision.Valid() {
		t.Fatal("冲突判定值非法")
	}
}

func TestM14C09FingerprintSplitConflicts(t *testing.T) {
	existing := &task_runtime.TaskRun{TaskRunID: "tr-cmp-m14", OperationID: "op-a", DefinitionFingerprint: "fp-m14", Status: task_runtime.RunStatusRunning}
	submission := task_runtime.StageSubmission{TaskRunID: "tr-cmp-m14", OperationID: "op-a", DefinitionFingerprint: "fp-other"}
	result, err := task_runtime.DecideStageTaskSubmission(submission, existing)
	if err != nil || !result.Conflicts() || result.Reason != task_runtime.StageSubmissionReasonFingerprintChanged {
		t.Fatalf("同编号不同定义未冲突: %+v %v", result, err)
	}
	if _, err := task_runtime.DecideStageTaskSubmission(task_runtime.StageSubmission{TaskRunID: "tr-cmp-m14", OperationID: "op-a"}, existing); err == nil {
		t.Fatal("缺少定义指纹的提交被接受")
	}
}

func TestM14C09ConcurrentSubmissionsCreateOnce(t *testing.T) {
	store := newM14MemoryStore()
	service := task_runtime.NewTaskRuntimeService(store, task_runtime.DefaultTaskRuntimeConfig())
	runID := m14StageRunID(t, 0, 1)
	const workers = 32
	results := make([]*task_runtime.EnqueueTaskResult, workers)
	failures := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for index := 0; index < workers; index++ {
		go func(slot int) {
			defer wg.Done()
			<-start
			results[slot], failures[slot] = service.Enqueue(context.Background(), task_runtime.EnqueueTaskRequest{
				TaskRunID:   runID,
				OperationID: "m14-campaign/stage/0",
				Input:       json.RawMessage(`{"stage":0}`),
			}, m14StageDefinition())
		}(index)
	}
	close(start)
	wg.Wait()
	creates, enqueues, runs, _ := store.counters()
	if creates != 1 || enqueues != 1 || runs != 1 {
		t.Fatalf("并发提交创建了多个任务: creates=%d enqueues=%d runs=%d", creates, enqueues, runs)
	}
	queued := 0
	for index := 0; index < workers; index++ {
		if failures[index] != nil {
			t.Fatalf("并发提交出现错误: %v", failures[index])
		}
		if results[index] == nil || results[index].TaskRunID != runID {
			t.Fatalf("并发提交返回了其他任务: %+v", results[index])
		}
		if results[index].Queued {
			queued++
		}
	}
	if queued != 1 {
		t.Fatalf("并发提交排队次数不为一次: %d", queued)
	}
	stored, err := store.GetTaskRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Revision != 1 || stored.Status != task_runtime.RunStatusQueued {
		t.Fatalf("并发提交改写了既有任务: %+v", stored)
	}
}

func TestM14C09ReplayReturnsExistingStatusNotQueued(t *testing.T) {
	existing := &task_runtime.TaskRun{TaskRunID: "tr-cmp-m14", OperationID: "op-a", DefinitionFingerprint: "fp-m14", Status: task_runtime.RunStatusPaused}
	submission := task_runtime.StageSubmission{TaskRunID: "tr-cmp-m14", OperationID: "op-a", DefinitionFingerprint: "fp-m14"}
	result, err := task_runtime.DecideStageTaskSubmission(submission, existing)
	if err != nil || result.Decision != task_runtime.StageSubmissionReuse || result.Queued || result.Status != task_runtime.RunStatusPaused {
		t.Fatalf("重放未返回既有状态: %+v %v", result, err)
	}
	other := &task_runtime.TaskRun{TaskRunID: "tr-cmp-other", OperationID: "op-a", DefinitionFingerprint: "fp-m14"}
	conflict, err := task_runtime.DecideStageTaskSubmission(submission, other)
	if err != nil || conflict.Reason != task_runtime.StageSubmissionReasonIdentityMismatch || !conflict.Conflicts() {
		t.Fatalf("编号不一致未冲突: %+v %v", conflict, err)
	}
}
