package continuity

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

var (
	ErrCampaignInput   = errors.New("Campaign 输入不完整")
	ErrCampaignStage   = errors.New("Campaign 阶段状态非法")
	ErrCampaignLease   = errors.New("Campaign 租约不可用")
	ErrCampaignWindow  = errors.New("Campaign 时间窗口不可用")
	ErrCampaignBinding = errors.New("Campaign 绑定角色非法")
)

type StageState string

const (
	StageQueued              StageState = "queued"
	StageRunning             StageState = "running"
	StagePaused              StageState = "paused"
	StageNeedsReconciliation StageState = "needs_reconciliation"
	StageCancelled           StageState = "cancelled"
	StageSucceeded           StageState = "succeeded"
	StageFailed              StageState = "failed"
)

const (
	CampaignIDPrefix        = "cmp-"
	CampaignStageIDPrefix   = "tr-cmp-"
	CampaignBindingTaskRun  = "task_run"
	CampaignBindingRoleExec = "execution"
)

func CampaignID(spaceID, characterID, requestID string) (string, error) {
	spaceID, characterID, requestID = strings.TrimSpace(spaceID), strings.TrimSpace(characterID), strings.TrimSpace(requestID)
	if spaceID == "" || characterID == "" || requestID == "" {
		return "", fmt.Errorf("%w: spaceId/characterId/requestId", ErrCampaignInput)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{"campaign", spaceID, characterID, requestID}, "\x00")))
	return CampaignIDPrefix + hex.EncodeToString(sum[:])[:24], nil
}

func CampaignStageTaskRunID(campaignID string, stageIndex, attempt int) (string, error) {
	campaignID = strings.TrimSpace(campaignID)
	if !strings.HasPrefix(campaignID, CampaignIDPrefix) {
		return "", fmt.Errorf("%w: campaignId=%q", ErrCampaignInput, campaignID)
	}
	if stageIndex < 0 || attempt < 1 {
		return "", fmt.Errorf("%w: stageIndex=%d attempt=%d", ErrCampaignInput, stageIndex, attempt)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("stage\x00%s\x00%d\x00%d", campaignID, stageIndex, attempt)))
	return CampaignStageIDPrefix + hex.EncodeToString(sum[:])[:24], nil
}

var campaignStatusByStage = map[StageState]task_runtime.TaskRunStatus{
	StageQueued:              task_runtime.RunStatusQueued,
	StageRunning:             task_runtime.RunStatusRunning,
	StagePaused:              task_runtime.RunStatusPaused,
	StageNeedsReconciliation: task_runtime.RunStatusRecoveryRequired,
	StageCancelled:           task_runtime.RunStatusCancelled,
	StageSucceeded:           task_runtime.RunStatusSucceeded,
	StageFailed:              task_runtime.RunStatusFailed,
}

func RunStatusForStage(state StageState) (task_runtime.TaskRunStatus, error) {
	status, ok := campaignStatusByStage[state]
	if !ok {
		return "", fmt.Errorf("%w: state=%q", ErrCampaignStage, state)
	}
	return status, nil
}

func StageForRunStatus(status task_runtime.TaskRunStatus) (StageState, error) {
	switch status {
	case task_runtime.RunStatusCreated, task_runtime.RunStatusQueued:
		return StageQueued, nil
	case task_runtime.RunStatusStarting, task_runtime.RunStatusRunning, task_runtime.RunStatusResuming:
		return StageRunning, nil
	case task_runtime.RunStatusCheckpointing, task_runtime.RunStatusPausing, task_runtime.RunStatusPaused:
		return StagePaused, nil
	case task_runtime.RunStatusRecoveryRequired, task_runtime.RunStatusManualIntervention:
		return StageNeedsReconciliation, nil
	case task_runtime.RunStatusCancelling, task_runtime.RunStatusCancelled:
		return StageCancelled, nil
	case task_runtime.RunStatusSucceeded:
		return StageSucceeded, nil
	case task_runtime.RunStatusFailed, task_runtime.RunStatusTimedOut:
		return StageFailed, nil
	}
	return "", fmt.Errorf("%w: status=%q", ErrCampaignStage, status)
}

func StageTerminal(state StageState) bool {
	return state == StageCancelled || state == StageSucceeded || state == StageFailed
}

func StageNeedsHuman(state StageState) bool {
	return state == StageNeedsReconciliation
}

type BaselineRevision struct {
	Generation            int64
	CheckpointVersion     int
	DefinitionFingerprint string
}

func (b BaselineRevision) Validate() error {
	if b.Generation < 0 || b.CheckpointVersion < 0 || strings.TrimSpace(b.DefinitionFingerprint) == "" {
		return fmt.Errorf("%w: generation=%d checkpoint=%d fingerprint=%q", ErrCampaignInput, b.Generation, b.CheckpointVersion, b.DefinitionFingerprint)
	}
	return nil
}

func BaselineMatches(current BaselineRevision, baseline BaselineRevision) error {
	if err := baseline.Validate(); err != nil {
		return err
	}
	if err := current.Validate(); err != nil {
		return err
	}
	if current.DefinitionFingerprint != baseline.DefinitionFingerprint {
		return fmt.Errorf("%w: 定义指纹变化 %s → %s", ErrCampaignStage, baseline.DefinitionFingerprint, current.DefinitionFingerprint)
	}
	if current.Generation != baseline.Generation {
		return fmt.Errorf("%w: generation %d → %d", ErrCampaignStage, baseline.Generation, current.Generation)
	}
	if current.CheckpointVersion != baseline.CheckpointVersion {
		return fmt.Errorf("%w: checkpoint %d → %d", ErrCampaignStage, baseline.CheckpointVersion, current.CheckpointVersion)
	}
	return nil
}

type Window struct {
	StartAt time.Time
	EndAt   time.Time
}

func (w Window) Validate() error {
	if w.StartAt.IsZero() || w.EndAt.IsZero() {
		return fmt.Errorf("%w: start/end", ErrCampaignWindow)
	}
	if !w.EndAt.After(w.StartAt) {
		return fmt.Errorf("%w: end %s 不晚于 start %s", ErrCampaignWindow, w.EndAt, w.StartAt)
	}
	return nil
}

func (w Window) Within(now time.Time) error {
	if err := w.Validate(); err != nil {
		return err
	}
	if now.Before(w.StartAt) {
		return fmt.Errorf("%w: 尚未开始 %s < %s", ErrCampaignWindow, now.UTC(), w.StartAt.UTC())
	}
	if now.After(w.EndAt) {
		return fmt.Errorf("%w: 已结束 %s > %s", ErrCampaignWindow, now.UTC(), w.EndAt.UTC())
	}
	return nil
}

func LeaseUsable(leaseID string, expectedLeaseID string, expiresAt time.Time, now time.Time) error {
	if strings.TrimSpace(leaseID) == "" || strings.TrimSpace(expectedLeaseID) == "" {
		return fmt.Errorf("%w: leaseId", ErrCampaignLease)
	}
	if leaseID != expectedLeaseID {
		return fmt.Errorf("%w: 租约不匹配 %s != %s", ErrCampaignLease, expectedLeaseID, leaseID)
	}
	if !expiresAt.After(now) {
		return fmt.Errorf("%w: 租约已过期 %s <= %s", ErrCampaignLease, expiresAt.UTC(), now.UTC())
	}
	return nil
}

func ValidateStageBinding(bindingType, role string) error {
	if strings.TrimSpace(bindingType) != CampaignBindingTaskRun || strings.TrimSpace(role) != CampaignBindingRoleExec {
		return fmt.Errorf("%w: bindingType=%q role=%q", ErrCampaignBinding, bindingType, role)
	}
	return nil
}
