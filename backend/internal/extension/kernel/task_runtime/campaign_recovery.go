package task_runtime

import (
	"strconv"
	"strings"
	"time"
)

type ResumeDecision string

const (
	ResumeDecisionResume    ResumeDecision = "resume"
	ResumeDecisionReconcile ResumeDecision = "reconcile"
	ResumeDecisionReject    ResumeDecision = "reject"
)

func (d ResumeDecision) Valid() bool {
	switch d {
	case ResumeDecisionResume, ResumeDecisionReconcile, ResumeDecisionReject:
		return true
	}
	return false
}

func (d ResumeDecision) AllowsResume() bool {
	return d == ResumeDecisionResume
}

const (
	ResumeReasonSnapshotMissing        = "snapshot_missing"
	ResumeReasonCheckpointForeign      = "checkpoint_foreign"
	ResumeReasonTerminal               = "terminal"
	ResumeReasonLeaseExpiryMissing     = "lease_expiry_missing"
	ResumeReasonLeaseHolderUnknown     = "lease_holder_unknown"
	ResumeReasonLeaseHeld              = "lease_held"
	ResumeReasonLeaseExpired           = "lease_expired"
	ResumeReasonLeaseSelfTakeover      = "lease_self_takeover"
	ResumeReasonDeadlinePassed         = "deadline_passed"
	ResumeReasonBaselineInvalid        = "baseline_invalid"
	ResumeReasonFingerprintDrift       = "fingerprint_drift"
	ResumeReasonGenerationRegressed    = "generation_regressed"
	ResumeReasonGenerationAhead        = "generation_ahead"
	ResumeReasonCheckpointMissing      = "checkpoint_missing"
	ResumeReasonCheckpointPending      = "checkpoint_pending"
	ResumeReasonCheckpointVersionDrift = "checkpoint_version_drift"
	ResumeReasonCheckpointIDMismatch   = "checkpoint_id_mismatch"
	ResumeReasonCheckpointUnconfirmed  = "checkpoint_unconfirmed"
	ResumeReasonCheckpointResumed      = "checkpoint_resumed"
)

type ResumeBaseline struct {
	Generation            int64
	CheckpointVersion     int64
	DefinitionFingerprint string
}

func (b ResumeBaseline) Validate() error {
	if b.Generation < 0 || b.CheckpointVersion < 0 || strings.TrimSpace(b.DefinitionFingerprint) == "" {
		return NewTaskError(ErrTaskResumeIncompatible, "恢复基线缺少代次、检查点版本或定义指纹")
	}
	return nil
}

type ResumeSnapshot struct {
	TaskRunID             string
	Status                TaskRunStatus
	Generation            int64
	DefinitionFingerprint string
	CheckpointID          *string
	LeaseID               string
	LeaseExpiresAt        *time.Time
	LeaseHolder           string
	SelfIdentity          string
	DeadlineAt            *time.Time
}

func ResumeSnapshotOf(run *TaskRun, leaseHolder, selfIdentity string) ResumeSnapshot {
	if run == nil {
		return ResumeSnapshot{}
	}
	snapshot := ResumeSnapshot{
		TaskRunID:             run.TaskRunID,
		Status:                run.Status,
		Generation:            run.Generation,
		DefinitionFingerprint: run.DefinitionFingerprint,
		LeaseID:               run.LeaseID,
		LeaseExpiresAt:        run.LeaseExpiresAt,
		LeaseHolder:           strings.TrimSpace(leaseHolder),
		SelfIdentity:          strings.TrimSpace(selfIdentity),
		DeadlineAt:            run.DeadlineAt,
	}
	if run.CheckpointID != nil {
		id := *run.CheckpointID
		snapshot.CheckpointID = &id
	}
	return snapshot
}

type ResumeCheckpoint struct {
	CheckpointID string
	TaskRunID    string
	Version      int64
	Pending      bool
}

func ResumeCheckpointOf(cp *TaskCheckpoint, pending bool) *ResumeCheckpoint {
	if cp == nil {
		return nil
	}
	return &ResumeCheckpoint{CheckpointID: cp.CheckpointID, TaskRunID: cp.TaskRunID, Version: cp.Version, Pending: pending}
}

func resumeReason(code, detail string) string {
	if detail == "" {
		return code
	}
	return code + ": " + detail
}

func CheckResumeEligibility(snapshot ResumeSnapshot, checkpoint *ResumeCheckpoint, baseline ResumeBaseline, now time.Time) (ResumeDecision, string) {
	if strings.TrimSpace(snapshot.TaskRunID) == "" || snapshot.Generation < 1 {
		return ResumeDecisionReject, resumeReason(ResumeReasonSnapshotMissing, "任务快照缺少身份或执行代次")
	}
	if checkpoint != nil && checkpoint.TaskRunID != snapshot.TaskRunID {
		return ResumeDecisionReject, resumeReason(ResumeReasonCheckpointForeign, "检查点属于其他任务")
	}
	if snapshot.Status.IsTerminal() {
		return ResumeDecisionReject, resumeReason(ResumeReasonTerminal, "任务已终态 "+string(snapshot.Status))
	}
	leaseNote := ""
	if strings.TrimSpace(snapshot.LeaseID) != "" {
		if snapshot.LeaseExpiresAt == nil {
			return ResumeDecisionReject, resumeReason(ResumeReasonLeaseExpiryMissing, "租约缺少过期时间")
		}
		expiresAt := snapshot.LeaseExpiresAt.UTC()
		if now.UTC().Before(expiresAt) {
			holder := strings.TrimSpace(snapshot.LeaseHolder)
			if holder == "" {
				return ResumeDecisionReject, resumeReason(ResumeReasonLeaseHolderUnknown, "租约仍有效但持有者未知")
			}
			if holder != strings.TrimSpace(snapshot.SelfIdentity) {
				return ResumeDecisionReject, resumeReason(ResumeReasonLeaseHeld, "租约仍被 "+holder+" 持有")
			}
			leaseNote = resumeReason(ResumeReasonLeaseSelfTakeover, "接管自身旧租约 "+snapshot.LeaseID)
		} else {
			leaseNote = resumeReason(ResumeReasonLeaseExpired, "租约已过期 "+expiresAt.Format(time.RFC3339Nano))
		}
	}
	if snapshot.DeadlineAt != nil && !now.UTC().Before(snapshot.DeadlineAt.UTC()) {
		return ResumeDecisionReject, resumeReason(ResumeReasonDeadlinePassed, "已超过截止时间 "+snapshot.DeadlineAt.UTC().Format(time.RFC3339Nano))
	}
	if err := baseline.Validate(); err != nil {
		return ResumeDecisionReject, resumeReason(ResumeReasonBaselineInvalid, err.Error())
	}
	if baseline.DefinitionFingerprint != snapshot.DefinitionFingerprint {
		return ResumeDecisionReject, resumeReason(ResumeReasonFingerprintDrift, "定义指纹变化 "+baseline.DefinitionFingerprint+" → "+snapshot.DefinitionFingerprint)
	}
	if snapshot.Generation < baseline.Generation {
		return ResumeDecisionReject, resumeReason(ResumeReasonGenerationRegressed, "执行代次回退")
	}
	if snapshot.Generation > baseline.Generation {
		return ResumeDecisionReconcile, resumeReason(ResumeReasonGenerationAhead, "执行代次已前进，需人工确认恢复基线")
	}
	if checkpoint == nil {
		if snapshot.CheckpointID != nil && strings.TrimSpace(*snapshot.CheckpointID) != "" {
			return ResumeDecisionReject, resumeReason(ResumeReasonCheckpointMissing, "任务已确认检查点引用但检查点缺失")
		}
		return ResumeDecisionReconcile, resumeReason(ResumeReasonCheckpointMissing, "没有可继续的检查点，需要人工确认从头执行")
	}
	if checkpoint.Pending {
		return ResumeDecisionReconcile, resumeReason(ResumeReasonCheckpointPending, "存在未确认检查点 "+checkpoint.CheckpointID)
	}
	if checkpoint.Version != baseline.CheckpointVersion {
		return ResumeDecisionReconcile, resumeReason(ResumeReasonCheckpointVersionDrift, "检查点版本漂移")
	}
	if snapshot.CheckpointID == nil || strings.TrimSpace(*snapshot.CheckpointID) == "" {
		return ResumeDecisionReconcile, resumeReason(ResumeReasonCheckpointUnconfirmed, "任务缺少已确认的检查点引用")
	}
	if *snapshot.CheckpointID != checkpoint.CheckpointID {
		return ResumeDecisionReject, resumeReason(ResumeReasonCheckpointIDMismatch, "检查点不是任务当前已确认的检查点")
	}
	detail := "从检查点 v" + strconv.FormatInt(checkpoint.Version, 10) + " 继续"
	if leaseNote != "" {
		detail += "（" + leaseNote + "）"
	}
	return ResumeDecisionResume, resumeReason(ResumeReasonCheckpointResumed, detail)
}
