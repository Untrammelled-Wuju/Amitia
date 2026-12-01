package task_runtime

import "strings"

type StageSubmissionDecision string

const (
	StageSubmissionCreate   StageSubmissionDecision = "create"
	StageSubmissionReuse    StageSubmissionDecision = "reuse"
	StageSubmissionConflict StageSubmissionDecision = "conflict"
)

func (d StageSubmissionDecision) Valid() bool {
	switch d {
	case StageSubmissionCreate, StageSubmissionReuse, StageSubmissionConflict:
		return true
	}
	return false
}

const (
	StageSubmissionReasonAbsent             = "stage_run_absent"
	StageSubmissionReasonIdentical          = "stage_run_identical"
	StageSubmissionReasonIdentityMismatch   = "stage_run_identity_mismatch"
	StageSubmissionReasonOperationChanged   = "stage_operation_changed"
	StageSubmissionReasonFingerprintChanged = "stage_fingerprint_changed"
)

type StageSubmission struct {
	TaskRunID             string
	OperationID           string
	DefinitionFingerprint string
}

type StageSubmissionResult struct {
	Decision  StageSubmissionDecision
	TaskRunID string
	Status    TaskRunStatus
	Queued    bool
	Reason    string
}

func (r StageSubmissionResult) Conflicts() bool {
	return r.Decision == StageSubmissionConflict
}

func DecideStageTaskSubmission(expected StageSubmission, existing *TaskRun) (StageSubmissionResult, error) {
	if strings.TrimSpace(expected.TaskRunID) == "" || strings.TrimSpace(expected.DefinitionFingerprint) == "" {
		return StageSubmissionResult{}, NewTaskError(ErrTaskInputInvalid, "阶段任务提交缺少确定性身份或定义指纹")
	}
	if existing == nil {
		return StageSubmissionResult{
			Decision:  StageSubmissionCreate,
			TaskRunID: expected.TaskRunID,
			Status:    RunStatusQueued,
			Queued:    true,
			Reason:    StageSubmissionReasonAbsent,
		}, nil
	}
	if existing.TaskRunID != expected.TaskRunID {
		return StageSubmissionResult{
			Decision:  StageSubmissionConflict,
			TaskRunID: existing.TaskRunID,
			Status:    existing.Status,
			Reason:    StageSubmissionReasonIdentityMismatch,
		}, nil
	}
	if existing.OperationID != expected.OperationID {
		return StageSubmissionResult{
			Decision:  StageSubmissionConflict,
			TaskRunID: existing.TaskRunID,
			Status:    existing.Status,
			Reason:    StageSubmissionReasonOperationChanged,
		}, nil
	}
	if existing.DefinitionFingerprint != expected.DefinitionFingerprint {
		return StageSubmissionResult{
			Decision:  StageSubmissionConflict,
			TaskRunID: existing.TaskRunID,
			Status:    existing.Status,
			Reason:    StageSubmissionReasonFingerprintChanged,
		}, nil
	}
	return StageSubmissionResult{
		Decision:  StageSubmissionReuse,
		TaskRunID: existing.TaskRunID,
		Status:    existing.Status,
		Queued:    existing.Status == RunStatusQueued,
		Reason:    StageSubmissionReasonIdentical,
	}, nil
}
