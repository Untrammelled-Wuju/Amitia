//go:build rsi_experiment

package task_runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

var (
	ErrStepRunnerStageInvalid      = errors.New("阶段执行器：阶段描述非法")
	ErrStepRunnerDefinitionInvalid = errors.New("阶段执行器：任务定义非法")
	ErrStepRunnerModeInvalid       = errors.New("阶段执行器：运行模式非法")
	ErrStepRunnerPortMissing       = errors.New("阶段执行器：实时模式缺少入队端口")
	ErrStepRunnerOutcomeInvalid    = errors.New("阶段执行器：入队结果非法")
)

const (
	StageTaskRunIDPrefix    = "tr-cmp-"
	CampaignRunIDPrefix     = "cmp-"
	CampaignStageRunSource  = "campaign_stage_runner"
	campaignStagePriorityLo = 0
	campaignStagePriorityHi = 3
)

type StepRunnerPort interface {
	Enqueue(ctx context.Context, req EnqueueTaskRequest, def *TaskDefinition) (*EnqueueTaskResult, error)
}

type StepRunnerMode string

const (
	StepRunnerModeDryRun StepRunnerMode = "dry_run"
	StepRunnerModeLive   StepRunnerMode = "live"
)

func (m StepRunnerMode) Valid() bool {
	return m == StepRunnerModeDryRun || m == StepRunnerModeLive
}

type StepOutcomeKind string

const (
	StepOutcomeDryRun    StepOutcomeKind = "dry_run"
	StepOutcomeEnqueued  StepOutcomeKind = "enqueued"
	StepOutcomeDuplicate StepOutcomeKind = "duplicate"
	StepOutcomeConflict  StepOutcomeKind = "conflict"
	StepOutcomeFailed    StepOutcomeKind = "failed"
)

func (k StepOutcomeKind) Valid() bool {
	switch k {
	case StepOutcomeDryRun, StepOutcomeEnqueued, StepOutcomeDuplicate, StepOutcomeConflict, StepOutcomeFailed:
		return true
	}
	return false
}

type CampaignStageRun struct {
	CampaignID           string
	StageIndex           int
	Attempt              int
	Priority             int
	Input                json.RawMessage
	OperationID          string
	InvocationID         string
	TraceID              string
	CorrelationID        string
	CausationID          string
	ScopeSnapshotID      string
	PermissionSnapshotID string
}

type StageRunIDFunc func(campaignID string, stageIndex, attempt int) (string, error)

type StepRunnerConfig struct {
	Mode       StepRunnerMode
	Port       StepRunnerPort
	StageRunID StageRunIDFunc
	Now        func() time.Time
}

type StepPlan struct {
	CampaignID            string
	StageIndex            int
	Attempt               int
	TaskRunID             string
	OperationID           string
	DefinitionID          string
	DefinitionFingerprint string
	Budget                time.Duration
	Deadline              time.Time
	DeadlineSet           bool
	Mode                  StepRunnerMode
	Request               EnqueueTaskRequest
}

type StepOutcome struct {
	Kind      StepOutcomeKind
	TaskRunID string
	Status    TaskRunStatus
	Queued    bool
	Mode      StepRunnerMode
}

type StepRunner struct {
	mode       StepRunnerMode
	port       StepRunnerPort
	stageRunID StageRunIDFunc
	now        func() time.Time
}

func DefaultCampaignStageTaskRunID(campaignID string, stageIndex, attempt int) (string, error) {
	campaignID = strings.TrimSpace(campaignID)
	if !strings.HasPrefix(campaignID, CampaignRunIDPrefix) {
		return "", fmt.Errorf("%w: campaignId=%q", ErrStepRunnerStageInvalid, campaignID)
	}
	if stageIndex < 0 || attempt < 1 {
		return "", fmt.Errorf("%w: stageIndex=%d attempt=%d", ErrStepRunnerStageInvalid, stageIndex, attempt)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("stage\x00%s\x00%d\x00%d", campaignID, stageIndex, attempt)))
	return StageTaskRunIDPrefix + hex.EncodeToString(sum[:])[:24], nil
}

func NewStepRunner(config StepRunnerConfig) (*StepRunner, error) {
	mode := config.Mode
	if mode == "" {
		mode = StepRunnerModeDryRun
	}
	if !mode.Valid() {
		return nil, fmt.Errorf("%w: mode=%q", ErrStepRunnerModeInvalid, mode)
	}
	if mode == StepRunnerModeLive && config.Port == nil {
		return nil, fmt.Errorf("%w: mode=%q", ErrStepRunnerPortMissing, mode)
	}
	stageRunID := config.StageRunID
	if stageRunID == nil {
		stageRunID = DefaultCampaignStageTaskRunID
	}
	now := config.Now
	if now == nil {
		now = time.Now
	}
	return &StepRunner{mode: mode, port: config.Port, stageRunID: stageRunID, now: now}, nil
}

func (r *StepRunner) Mode() StepRunnerMode {
	if r == nil {
		return StepRunnerModeDryRun
	}
	return r.mode
}

func (r *StepRunner) Plan(stage CampaignStageRun, def *TaskDefinition) (StepPlan, error) {
	if r == nil {
		return StepPlan{}, fmt.Errorf("%w: 阶段执行器未初始化", ErrStepRunnerModeInvalid)
	}
	if err := validateCampaignStageRun(stage); err != nil {
		return StepPlan{}, err
	}
	if def == nil {
		return StepPlan{}, fmt.Errorf("%w: 任务定义为空", ErrStepRunnerDefinitionInvalid)
	}
	definitionID := strings.TrimSpace(def.TaskID)
	extensionID := strings.TrimSpace(def.ExtensionID)
	moduleID := strings.TrimSpace(def.ModuleID)
	if definitionID == "" || extensionID == "" || moduleID == "" {
		return StepPlan{}, fmt.Errorf("%w: taskId=%q extensionId=%q moduleId=%q", ErrStepRunnerDefinitionInvalid, definitionID, extensionID, moduleID)
	}
	fingerprint, err := taskDefinitionFingerprint(def)
	if err != nil {
		return StepPlan{}, fmt.Errorf("%w: %v", ErrStepRunnerDefinitionInvalid, err)
	}
	campaignID := strings.TrimSpace(stage.CampaignID)
	taskRunID, err := r.stageRunID(campaignID, stage.StageIndex, stage.Attempt)
	if err != nil {
		return StepPlan{}, fmt.Errorf("阶段执行器：无法推导阶段任务 ID: %w", err)
	}
	operationID := strings.TrimSpace(stage.OperationID)
	if operationID == "" {
		operationID = campaignStageOperationID(campaignID, stage.StageIndex, stage.Attempt)
	}
	budget := def.TimeoutPolicy.DefaultTimeout
	now := r.now().UTC()
	plan := StepPlan{
		CampaignID:            campaignID,
		StageIndex:            stage.StageIndex,
		Attempt:               stage.Attempt,
		TaskRunID:             taskRunID,
		OperationID:           operationID,
		DefinitionID:          definitionID,
		DefinitionFingerprint: fingerprint,
		Budget:                budget,
		Mode:                  r.mode,
		Request: EnqueueTaskRequest{
			TaskRunID:            taskRunID,
			TaskDefinitionID:     definitionID,
			ExtensionID:          extensionID,
			ModuleID:             moduleID,
			Input:                stage.Input,
			Priority:             stage.Priority,
			OperationID:          operationID,
			InvocationID:         strings.TrimSpace(stage.InvocationID),
			TraceID:              strings.TrimSpace(stage.TraceID),
			CorrelationID:        strings.TrimSpace(stage.CorrelationID),
			CausationID:          strings.TrimSpace(stage.CausationID),
			Source:               CampaignStageRunSource,
			ScopeSnapshotID:      strings.TrimSpace(stage.ScopeSnapshotID),
			PermissionSnapshotID: strings.TrimSpace(stage.PermissionSnapshotID),
		},
	}
	if budget > 0 {
		plan.Deadline = now.Add(budget)
		plan.DeadlineSet = true
	}
	return plan, nil
}

func (r *StepRunner) Run(ctx context.Context, stage CampaignStageRun, def *TaskDefinition) (StepPlan, StepOutcome, error) {
	plan, err := r.Plan(stage, def)
	if err != nil {
		return StepPlan{}, StepOutcome{}, err
	}
	if r.mode != StepRunnerModeLive {
		return plan, StepOutcome{Kind: StepOutcomeDryRun, TaskRunID: plan.TaskRunID, Mode: r.mode}, nil
	}
	if err := ctx.Err(); err != nil {
		return plan, StepOutcome{Kind: StepOutcomeFailed, TaskRunID: plan.TaskRunID, Mode: r.mode}, fmt.Errorf("阶段执行器：上下文已取消: %w", err)
	}
	result, err := r.port.Enqueue(ctx, plan.Request, def)
	if err != nil {
		if errors.Is(err, coordination.ErrRequestConflict) {
			return plan, StepOutcome{Kind: StepOutcomeConflict, TaskRunID: plan.TaskRunID, Mode: r.mode}, fmt.Errorf("阶段执行器：确定性阶段任务已存在但内容不一致: %w", err)
		}
		return plan, StepOutcome{Kind: StepOutcomeFailed, TaskRunID: plan.TaskRunID, Mode: r.mode}, fmt.Errorf("阶段执行器：阶段入队失败: %w", err)
	}
	if result == nil {
		return plan, StepOutcome{Kind: StepOutcomeFailed, TaskRunID: plan.TaskRunID, Mode: r.mode}, fmt.Errorf("%w: 端口未返回结果", ErrStepRunnerOutcomeInvalid)
	}
	if result.TaskRunID != "" && result.TaskRunID != plan.TaskRunID {
		return plan, StepOutcome{Kind: StepOutcomeConflict, TaskRunID: result.TaskRunID, Status: result.Status, Mode: r.mode},
			fmt.Errorf("%w: 入队返回 %q 与确定性阶段任务 %q 不一致", ErrStepRunnerOutcomeInvalid, result.TaskRunID, plan.TaskRunID)
	}
	kind := StepOutcomeEnqueued
	if !result.Queued {
		kind = StepOutcomeDuplicate
	}
	return plan, StepOutcome{Kind: kind, TaskRunID: plan.TaskRunID, Status: result.Status, Queued: result.Queued, Mode: r.mode}, nil
}

func campaignStageOperationID(campaignID string, stageIndex, attempt int) string {
	return "cmp-stage:" + campaignID + ":" + strconv.Itoa(stageIndex) + ":" + strconv.Itoa(attempt)
}

func validateCampaignStageRun(stage CampaignStageRun) error {
	campaignID := strings.TrimSpace(stage.CampaignID)
	if campaignID == "" {
		return fmt.Errorf("%w: campaignId 为空", ErrStepRunnerStageInvalid)
	}
	if stage.StageIndex < 0 {
		return fmt.Errorf("%w: stageIndex=%d", ErrStepRunnerStageInvalid, stage.StageIndex)
	}
	if stage.Attempt < 1 {
		return fmt.Errorf("%w: attempt=%d", ErrStepRunnerStageInvalid, stage.Attempt)
	}
	if stage.Priority < campaignStagePriorityLo || stage.Priority > campaignStagePriorityHi {
		return fmt.Errorf("%w: priority=%d 超出 %d..%d", ErrStepRunnerStageInvalid, stage.Priority, campaignStagePriorityLo, campaignStagePriorityHi)
	}
	if len(stage.Input) > 0 && !json.Valid(stage.Input) {
		return fmt.Errorf("%w: input 不是合法 JSON", ErrStepRunnerStageInvalid)
	}
	if strings.TrimSpace(stage.ScopeSnapshotID) == "" {
		return fmt.Errorf("%w: 缺少 scopeSnapshotId", ErrStepRunnerStageInvalid)
	}
	if strings.TrimSpace(stage.PermissionSnapshotID) == "" {
		return fmt.Errorf("%w: 缺少 permissionSnapshotId", ErrStepRunnerStageInvalid)
	}
	return nil
}

func StageTaskRunForSubmission(plan StepPlan) StageSubmission {
	return StageSubmission{TaskRunID: plan.TaskRunID, OperationID: plan.OperationID, DefinitionFingerprint: plan.DefinitionFingerprint}
}
