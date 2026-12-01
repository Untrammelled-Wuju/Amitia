package continuity

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

var (
	ErrStageCheckpoint = errors.New("阶段 checkpoint 不合法")
	ErrStageLeaseRule  = errors.New("阶段租约迁移不合法")
	ErrStageSignalRule = errors.New("阶段信号不合法")
	ErrStageInput      = errors.New("阶段调度输入不合法")
)

const (
	StageStateCount    = 7
	RunStatusCount     = 15
	StageLeaseIDPrefix = "lse-"
)

type StageCheckpoint struct {
	StageIndex            int
	TaskRunID             string
	Generation            int64
	CheckpointVersion     int
	DefinitionFingerprint string
}

func (c StageCheckpoint) Validate() error {
	if c.StageIndex < 0 {
		return fmt.Errorf("%w: stageIndex=%d", ErrStageCheckpoint, c.StageIndex)
	}
	if !strings.HasPrefix(strings.TrimSpace(c.TaskRunID), CampaignStageIDPrefix) {
		return fmt.Errorf("%w: taskRunId=%q", ErrStageCheckpoint, c.TaskRunID)
	}
	if c.Generation < 0 || c.CheckpointVersion < 0 {
		return fmt.Errorf("%w: generation=%d checkpoint=%d", ErrStageCheckpoint, c.Generation, c.CheckpointVersion)
	}
	if strings.TrimSpace(c.DefinitionFingerprint) == "" {
		return fmt.Errorf("%w: fingerprint", ErrStageCheckpoint)
	}
	return nil
}

func (c StageCheckpoint) Baseline() BaselineRevision {
	return BaselineRevision{Generation: c.Generation, CheckpointVersion: c.CheckpointVersion, DefinitionFingerprint: c.DefinitionFingerprint}
}

func (c StageCheckpoint) CheckBaseline(baseline BaselineRevision) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := BaselineMatches(c.Baseline(), baseline); err != nil {
		return fmt.Errorf("%w: checkpoint 与基线不一致: %w", ErrStageCheckpoint, err)
	}
	return nil
}

func CheckpointAdvance(prev, next StageCheckpoint) error {
	if err := prev.Validate(); err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	if prev.StageIndex != next.StageIndex {
		return fmt.Errorf("%w: stageIndex %d → %d", ErrStageCheckpoint, prev.StageIndex, next.StageIndex)
	}
	if prev.TaskRunID != next.TaskRunID {
		return fmt.Errorf("%w: taskRunId %s → %s", ErrStageCheckpoint, prev.TaskRunID, next.TaskRunID)
	}
	if prev.DefinitionFingerprint != next.DefinitionFingerprint {
		return fmt.Errorf("%w: 定义指纹变化 %s → %s", ErrStageCheckpoint, prev.DefinitionFingerprint, next.DefinitionFingerprint)
	}
	if next.Generation < prev.Generation {
		return fmt.Errorf("%w: generation 回退 %d → %d", ErrStageCheckpoint, prev.Generation, next.Generation)
	}
	if next.CheckpointVersion != prev.CheckpointVersion+1 {
		return fmt.Errorf("%w: checkpoint 必须 +1，%d → %d", ErrStageCheckpoint, prev.CheckpointVersion, next.CheckpointVersion)
	}
	return nil
}

type StageLeaseState string

const (
	StageLeaseRunning   StageLeaseState = "running"
	StageLeaseExpired   StageLeaseState = "expired"
	StageLeaseUnknown   StageLeaseState = "unknown"
	StageLeaseConfirmed StageLeaseState = "confirmed"
)

type StageLease struct {
	LeaseID    string
	HolderID   string
	AcquiredAt time.Time
	ExpiresAt  time.Time
	State      StageLeaseState
}

func ValidStageLeaseState(state StageLeaseState) bool {
	switch state {
	case StageLeaseRunning, StageLeaseExpired, StageLeaseUnknown, StageLeaseConfirmed:
		return true
	}
	return false
}

func (l StageLease) Validate() error {
	if strings.TrimSpace(l.LeaseID) == "" || strings.TrimSpace(l.HolderID) == "" {
		return fmt.Errorf("%w: leaseId/holderId", ErrStageLeaseRule)
	}
	if !strings.HasPrefix(strings.TrimSpace(l.LeaseID), StageLeaseIDPrefix) {
		return fmt.Errorf("%w: leaseId=%q", ErrStageLeaseRule, l.LeaseID)
	}
	if l.AcquiredAt.IsZero() || l.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: acquiredAt/expiresAt", ErrStageLeaseRule)
	}
	if !l.ExpiresAt.After(l.AcquiredAt) {
		return fmt.Errorf("%w: expiresAt %s 不晚于 acquiredAt %s", ErrStageLeaseRule, l.ExpiresAt.UTC(), l.AcquiredAt.UTC())
	}
	if !ValidStageLeaseState(l.State) {
		return fmt.Errorf("%w: state=%q", ErrStageLeaseRule, l.State)
	}
	return nil
}

func StageLeaseIsExpired(l StageLease, now time.Time) bool {
	return !l.ExpiresAt.After(now)
}

func LeaseTransition(from StageLease, to StageLeaseState, now time.Time) error {
	if err := from.Validate(); err != nil {
		return err
	}
	if !ValidStageLeaseState(to) {
		return fmt.Errorf("%w: 目标状态 %q", ErrStageLeaseRule, to)
	}
	expired := StageLeaseIsExpired(from, now)
	switch from.State {
	case StageLeaseRunning:
		switch to {
		case StageLeaseRunning:
			return nil
		case StageLeaseExpired:
			if !expired {
				return fmt.Errorf("%w: 租约未到期不可标记过期 %s > %s", ErrStageLeaseRule, from.ExpiresAt.UTC(), now.UTC())
			}
			return nil
		case StageLeaseUnknown:
			return nil
		case StageLeaseConfirmed:
			return fmt.Errorf("%w: running → confirmed 必须先落 unknown 再人工确认", ErrStageLeaseRule)
		}
	case StageLeaseExpired:
		switch to {
		case StageLeaseExpired, StageLeaseUnknown:
			return nil
		default:
			return fmt.Errorf("%w: expired → %s 必须先落 unknown 再人工确认", ErrStageLeaseRule, to)
		}
	case StageLeaseUnknown:
		switch to {
		case StageLeaseUnknown, StageLeaseConfirmed:
			return nil
		default:
			return fmt.Errorf("%w: unknown → %s", ErrStageLeaseRule, to)
		}
	case StageLeaseConfirmed:
		if to == StageLeaseConfirmed {
			return nil
		}
		return fmt.Errorf("%w: confirmed → %s 已终态", ErrStageLeaseRule, to)
	}
	return fmt.Errorf("%w: from=%q to=%q", ErrStageLeaseRule, from.State, to)
}

func LeaseSubmittable(l StageLease, leaseID string, now time.Time) error {
	if err := l.Validate(); err != nil {
		return err
	}
	if l.State != StageLeaseRunning {
		return fmt.Errorf("%w: 仅 running 租约可提交 state=%q", ErrStageLeaseRule, l.State)
	}
	if err := LeaseUsable(l.LeaseID, leaseID, l.ExpiresAt, now); err != nil {
		return fmt.Errorf("%w: %w", ErrStageLeaseRule, err)
	}
	return nil
}

func LeaseOwnedBy(l StageLease, holderID string, now time.Time) error {
	if err := l.Validate(); err != nil {
		return err
	}
	holderID = strings.TrimSpace(holderID)
	if holderID == "" || holderID != strings.TrimSpace(l.HolderID) {
		return fmt.Errorf("%w: 持有者不匹配 %s != %s", ErrStageLeaseRule, holderID, l.HolderID)
	}
	return LeaseSubmittable(l, l.LeaseID, now)
}

func RenewStageLease(l StageLease, now time.Time, ttl time.Duration) (StageLease, error) {
	if err := l.Validate(); err != nil {
		return StageLease{}, err
	}
	if ttl <= 0 {
		return StageLease{}, fmt.Errorf("%w: ttl=%s", ErrStageLeaseRule, ttl)
	}
	if l.State != StageLeaseRunning || StageLeaseIsExpired(l, now) {
		return StageLease{}, fmt.Errorf("%w: 仅 running 未过期租约可续约 state=%q", ErrStageLeaseRule, l.State)
	}
	renewed := l
	renewed.ExpiresAt = now.Add(ttl)
	if !renewed.ExpiresAt.After(renewed.AcquiredAt) {
		return StageLease{}, fmt.Errorf("%w: 续约到期 %s 不晚于获取时间 %s", ErrStageLeaseRule, renewed.ExpiresAt.UTC(), renewed.AcquiredAt.UTC())
	}
	return renewed, nil
}

type StageSignalKind string

const (
	StageSignalCancel  StageSignalKind = "cancel"
	StageSignalPause   StageSignalKind = "pause"
	StageSignalResume  StageSignalKind = "resume"
	StageSignalUnknown StageSignalKind = "unknown"
)

type StageSignal struct {
	Kind       StageSignalKind
	CampaignID string
	StageIndex int
	Reason     string
	IssuedAt   time.Time
}

func ValidStageSignalKind(kind StageSignalKind) bool {
	switch kind {
	case StageSignalCancel, StageSignalPause, StageSignalResume, StageSignalUnknown:
		return true
	}
	return false
}

func (s StageSignal) Validate() error {
	if !ValidStageSignalKind(s.Kind) {
		return fmt.Errorf("%w: kind=%q", ErrStageSignalRule, s.Kind)
	}
	if !strings.HasPrefix(strings.TrimSpace(s.CampaignID), CampaignIDPrefix) {
		return fmt.Errorf("%w: campaignId=%q", ErrStageSignalRule, s.CampaignID)
	}
	if s.StageIndex < 0 {
		return fmt.Errorf("%w: stageIndex=%d", ErrStageSignalRule, s.StageIndex)
	}
	return nil
}

func ApplyStageSignal(state StageState, signal StageSignal) (StageState, bool, error) {
	if _, err := RunStatusForStage(state); err != nil {
		return state, false, err
	}
	if err := signal.Validate(); err != nil {
		return state, false, err
	}
	if StageTerminal(state) {
		return state, false, nil
	}
	switch signal.Kind {
	case StageSignalCancel:
		return StageCancelled, true, nil
	case StageSignalPause:
		switch state {
		case StageRunning, StageQueued, StagePaused:
			return StagePaused, state != StagePaused, nil
		}
	case StageSignalResume:
		switch state {
		case StagePaused:
			return StageQueued, true, nil
		case StageQueued, StageRunning:
			return state, false, nil
		}
	case StageSignalUnknown:
		switch state {
		case StageRunning:
			return StageNeedsReconciliation, true, nil
		case StageNeedsReconciliation:
			return state, false, nil
		}
	}
	return state, false, fmt.Errorf("%w: %s 不支持状态 %q", ErrStageSignalRule, signal.Kind, state)
}

func CancelPropagation(parent StageSignal, state StageState) (StageSignal, bool, error) {
	if parent.Kind != StageSignalCancel {
		return StageSignal{}, false, fmt.Errorf("%w: 仅取消信号可传播 kind=%q", ErrStageSignalRule, parent.Kind)
	}
	if err := parent.Validate(); err != nil {
		return StageSignal{}, false, err
	}
	if _, err := RunStatusForStage(state); err != nil {
		return StageSignal{}, false, err
	}
	if StageTerminal(state) {
		return StageSignal{}, false, nil
	}
	child := parent
	if strings.TrimSpace(child.Reason) == "" {
		child.Reason = "父级取消传播"
	}
	return child, true, nil
}

func StageStatusCoverage() (map[StageState][]task_runtime.TaskRunStatus, error) {
	statuses := []task_runtime.TaskRunStatus{
		task_runtime.RunStatusCreated,
		task_runtime.RunStatusQueued,
		task_runtime.RunStatusStarting,
		task_runtime.RunStatusRunning,
		task_runtime.RunStatusCheckpointing,
		task_runtime.RunStatusPausing,
		task_runtime.RunStatusPaused,
		task_runtime.RunStatusResuming,
		task_runtime.RunStatusCancelling,
		task_runtime.RunStatusCancelled,
		task_runtime.RunStatusSucceeded,
		task_runtime.RunStatusFailed,
		task_runtime.RunStatusTimedOut,
		task_runtime.RunStatusRecoveryRequired,
		task_runtime.RunStatusManualIntervention,
	}
	coverage := make(map[StageState][]task_runtime.TaskRunStatus, StageStateCount)
	for _, status := range statuses {
		stage, err := StageForRunStatus(status)
		if err != nil {
			return nil, err
		}
		coverage[stage] = append(coverage[stage], status)
	}
	return coverage, nil
}

type StageIntentKind string

const (
	StageIntentDispatch  StageIntentKind = "dispatch"
	StageIntentResume    StageIntentKind = "resume"
	StageIntentWait      StageIntentKind = "wait"
	StageIntentReconcile StageIntentKind = "reconcile"
	StageIntentNone      StageIntentKind = "none"
)

type StageTick struct {
	CampaignID string
	StageIndex int
	Attempt    int
	State      StageState
	Lease      *StageLease
}

type StageTickPlan struct {
	TaskRunID  string
	StageIndex int
	Attempt    int
	Kind       StageIntentKind
	Dispatched bool
}

type StageRecovery struct {
	TaskRunID  string
	StageIndex int
	Attempt    int
	Checkpoint StageCheckpoint
	Resumed    bool
	Rerun      bool
}

func StageLeaseID(campaignID string, stageIndex int, holderID string) (string, error) {
	campaignID, holderID = strings.TrimSpace(campaignID), strings.TrimSpace(holderID)
	if !strings.HasPrefix(campaignID, CampaignIDPrefix) || stageIndex < 0 || holderID == "" {
		return "", fmt.Errorf("%w: campaignId=%q stageIndex=%d holderId=%q", ErrStageLeaseRule, campaignID, stageIndex, holderID)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("lease\x00%s\x00%d\x00%s", campaignID, stageIndex, holderID)))
	return StageLeaseIDPrefix + hex.EncodeToString(sum[:])[:24], nil
}

type StageBoard struct {
	mu     sync.Mutex
	tasks  map[string]struct{}
	leases map[string]StageLease
}

func NewStageBoard() *StageBoard {
	return &StageBoard{tasks: make(map[string]struct{}), leases: make(map[string]StageLease)}
}

func stageBoardKey(campaignID string, stageIndex int) string {
	return fmt.Sprintf("%s\x00%d", campaignID, stageIndex)
}

func (b *StageBoard) Reserve(taskRunID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.tasks[taskRunID]; ok {
		return false
	}
	b.tasks[taskRunID] = struct{}{}
	return true
}

func (b *StageBoard) Reserved(taskRunID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.tasks[taskRunID]
	return ok
}

func (b *StageBoard) TaskCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.tasks)
}

func (b *StageBoard) Lease(campaignID string, stageIndex int) (StageLease, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	lease, ok := b.leases[stageBoardKey(campaignID, stageIndex)]
	return lease, ok
}

func (b *StageBoard) Claim(campaignID string, stageIndex int, holderID string, now time.Time, ttl time.Duration) (StageLease, error) {
	if ttl <= 0 {
		return StageLease{}, fmt.Errorf("%w: ttl=%s", ErrStageLeaseRule, ttl)
	}
	leaseID, err := StageLeaseID(campaignID, stageIndex, holderID)
	if err != nil {
		return StageLease{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := stageBoardKey(campaignID, stageIndex)
	if existing, ok := b.leases[key]; ok && existing.State != StageLeaseConfirmed {
		return StageLease{}, fmt.Errorf("%w: 阶段已有租约 %s state=%s", ErrStageLeaseRule, existing.LeaseID, existing.State)
	}
	lease := StageLease{LeaseID: leaseID, HolderID: strings.TrimSpace(holderID), AcquiredAt: now, ExpiresAt: now.Add(ttl), State: StageLeaseRunning}
	if err := lease.Validate(); err != nil {
		return StageLease{}, err
	}
	b.leases[key] = lease
	return lease, nil
}

func (b *StageBoard) Store(campaignID string, stageIndex int, lease StageLease) error {
	if err := lease.Validate(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.leases[stageBoardKey(campaignID, stageIndex)] = lease
	return nil
}

func (b *StageBoard) Commit(campaignID string, stageIndex int, leaseID string, holderID string, now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	lease, ok := b.leases[stageBoardKey(campaignID, stageIndex)]
	if !ok {
		return fmt.Errorf("%w: 阶段无租约", ErrStageLeaseRule)
	}
	if err := LeaseOwnedBy(lease, holderID, now); err != nil {
		return err
	}
	if err := LeaseSubmittable(lease, leaseID, now); err != nil {
		return err
	}
	return nil
}

func PlanStageTick(board *StageBoard, tick StageTick, now time.Time) (StageTickPlan, error) {
	if board == nil {
		return StageTickPlan{}, fmt.Errorf("%w: board 缺失", ErrStageInput)
	}
	taskRunID, err := CampaignStageTaskRunID(tick.CampaignID, tick.StageIndex, tick.Attempt)
	if err != nil {
		return StageTickPlan{}, err
	}
	if _, err := RunStatusForStage(tick.State); err != nil {
		return StageTickPlan{}, err
	}
	plan := StageTickPlan{TaskRunID: taskRunID, StageIndex: tick.StageIndex, Attempt: tick.Attempt, Kind: StageIntentNone}
	if StageTerminal(tick.State) {
		return plan, nil
	}
	switch tick.State {
	case StageQueued:
		if !board.Reserve(taskRunID) {
			return plan, nil
		}
		plan.Kind = StageIntentDispatch
		plan.Dispatched = true
		return plan, nil
	case StagePaused:
		plan.Kind = StageIntentWait
		return plan, nil
	case StageNeedsReconciliation:
		plan.Kind = StageIntentReconcile
		return plan, nil
	case StageRunning:
		if tick.Lease == nil {
			return StageTickPlan{}, fmt.Errorf("%w: running 阶段缺少租约", ErrStageLeaseRule)
		}
		if err := tick.Lease.Validate(); err != nil {
			return StageTickPlan{}, err
		}
		if StageLeaseIsExpired(*tick.Lease, now) {
			plan.Kind = StageIntentReconcile
			return plan, nil
		}
		return plan, nil
	}
	return StageTickPlan{}, fmt.Errorf("%w: state=%q", ErrStageInput, tick.State)
}

func PlanRecovery(campaignID string, checkpoint StageCheckpoint, attempt int, baseline BaselineRevision) (StageRecovery, error) {
	if err := checkpoint.Validate(); err != nil {
		return StageRecovery{}, err
	}
	if attempt < 1 {
		return StageRecovery{}, fmt.Errorf("%w: attempt=%d", ErrStageCheckpoint, attempt)
	}
	if err := checkpoint.CheckBaseline(baseline); err != nil {
		return StageRecovery{}, err
	}
	want, err := CampaignStageTaskRunID(campaignID, checkpoint.StageIndex, attempt)
	if err != nil {
		return StageRecovery{}, err
	}
	if want != checkpoint.TaskRunID {
		return StageRecovery{}, fmt.Errorf("%w: taskRunId %s 与确定性 ID %s 不一致", ErrStageCheckpoint, checkpoint.TaskRunID, want)
	}
	return StageRecovery{TaskRunID: want, StageIndex: checkpoint.StageIndex, Attempt: attempt, Checkpoint: checkpoint, Resumed: true, Rerun: false}, nil
}
