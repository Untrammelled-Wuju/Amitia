//go:build rsi_experiment

package task_runtime

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

const m14CampaignID = "cmp-0f1e2d3c4b5a69788796a5b4"

var m14Now = time.Date(2026, 5, 20, 8, 0, 0, 0, time.UTC)

type m14RecordingPort struct {
	calls    int
	requests []EnqueueTaskRequest
}

func (p *m14RecordingPort) Enqueue(ctx context.Context, req EnqueueTaskRequest, def *TaskDefinition) (*EnqueueTaskResult, error) {
	p.calls++
	p.requests = append(p.requests, req)
	return &EnqueueTaskResult{TaskRunID: req.TaskRunID, Status: RunStatusQueued, Queued: true}, nil
}

type m14FuncPort struct {
	calls int
	fn    func(req EnqueueTaskRequest) (*EnqueueTaskResult, error)
}

func (p *m14FuncPort) Enqueue(ctx context.Context, req EnqueueTaskRequest, def *TaskDefinition) (*EnqueueTaskResult, error) {
	p.calls++
	return p.fn(req)
}

func m14Stage(attempt int) CampaignStageRun {
	return CampaignStageRun{
		CampaignID:           m14CampaignID,
		StageIndex:           1,
		Attempt:              attempt,
		Priority:             2,
		Input:                json.RawMessage(`{"step":"draft","revision":3}`),
		InvocationID:         "inv-1",
		TraceID:              "trace-1",
		CorrelationID:        "corr-1",
		CausationID:          "cause-1",
		ScopeSnapshotID:      "scope-1",
		PermissionSnapshotID: "perm-1",
	}
}

func m14Definition() *TaskDefinition {
	return &TaskDefinition{
		TaskID:      "task-draft",
		ExtensionID: "ext-research",
		ModuleID:    "mod-plan",
		TimeoutPolicy: TaskTimeoutPolicy{
			DefaultTimeout: 90 * time.Second,
			MaxTimeout:     2 * time.Hour,
		},
	}
}

func m14Runner(t *testing.T, config StepRunnerConfig) *StepRunner {
	t.Helper()
	if config.Now == nil {
		config.Now = func() time.Time { return m14Now }
	}
	runner, err := NewStepRunner(config)
	if err != nil {
		t.Fatalf("构造阶段执行器失败: %v", err)
	}
	return runner
}

func TestM14BS03PlanIsDeterministic(t *testing.T) {
	runner := m14Runner(t, StepRunnerConfig{})
	first, err := runner.Plan(m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("第一次规划失败: %v", err)
	}
	second, err := m14Runner(t, StepRunnerConfig{}).Plan(m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("第二次规划失败: %v", err)
	}
	if first.TaskRunID != second.TaskRunID {
		t.Fatalf("同一阶段同一尝试的任务 ID 必须一致: %s != %s", first.TaskRunID, second.TaskRunID)
	}
	if !strings.HasPrefix(first.TaskRunID, StageTaskRunIDPrefix) {
		t.Fatalf("任务 ID 前缀错误: %s", first.TaskRunID)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("同一阶段两次规划结果不一致:\n%+v\n%+v", first, second)
	}
	if first.Request.TaskRunID != first.TaskRunID {
		t.Fatalf("请求内的任务 ID 与规划不一致: %s != %s", first.Request.TaskRunID, first.TaskRunID)
	}
}

func TestM14BS03PlanSeparatesAttempts(t *testing.T) {
	runner := m14Runner(t, StepRunnerConfig{})
	first, err := runner.Plan(m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("第一次尝试规划失败: %v", err)
	}
	retry, err := runner.Plan(m14Stage(2), m14Definition())
	if err != nil {
		t.Fatalf("第二次尝试规划失败: %v", err)
	}
	if first.TaskRunID == retry.TaskRunID {
		t.Fatalf("不同尝试必须得到不同任务 ID: %s", first.TaskRunID)
	}
	otherStage := m14Stage(1)
	otherStage.StageIndex = 2
	next, err := runner.Plan(otherStage, m14Definition())
	if err != nil {
		t.Fatalf("下一阶段规划失败: %v", err)
	}
	if next.TaskRunID == first.TaskRunID {
		t.Fatalf("不同阶段必须得到不同任务 ID: %s", next.TaskRunID)
	}
}

func TestM14BS03BudgetUsesDefinitionTimeout(t *testing.T) {
	plan, err := m14Runner(t, StepRunnerConfig{}).Plan(m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("规划失败: %v", err)
	}
	if plan.Budget != 90*time.Second {
		t.Fatalf("预算必须沿用定义超时，实际 %s", plan.Budget)
	}
	if !plan.DeadlineSet || !plan.Deadline.Equal(m14Now.Add(90*time.Second)) {
		t.Fatalf("截止时间错误: set=%v at=%s", plan.DeadlineSet, plan.Deadline)
	}
}

func TestM14BS03BudgetZeroLeavesRuntimeDefault(t *testing.T) {
	definition := m14Definition()
	definition.TimeoutPolicy.DefaultTimeout = 0
	plan, err := m14Runner(t, StepRunnerConfig{}).Plan(m14Stage(1), definition)
	if err != nil {
		t.Fatalf("规划失败: %v", err)
	}
	if plan.Budget != 0 || plan.DeadlineSet {
		t.Fatalf("定义未设超时时不得自造预算: budget=%s set=%v", plan.Budget, plan.DeadlineSet)
	}
}

func TestM14BS03DryRunIsDefault(t *testing.T) {
	runner := m14Runner(t, StepRunnerConfig{})
	if runner.Mode() != StepRunnerModeDryRun {
		t.Fatalf("零配置必须默认 dry-run，实际 %s", runner.Mode())
	}
	plan, outcome, err := runner.Run(context.Background(), m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("dry-run 不应报错: %v", err)
	}
	if outcome.Kind != StepOutcomeDryRun || outcome.Mode != StepRunnerModeDryRun {
		t.Fatalf("dry-run 结果错误: %+v", outcome)
	}
	if outcome.TaskRunID != plan.TaskRunID {
		t.Fatalf("dry-run 应回传规划出的任务 ID: %s != %s", outcome.TaskRunID, plan.TaskRunID)
	}
}

func TestM14BS03DryRunIgnoresPort(t *testing.T) {
	port := &m14RecordingPort{}
	runner := m14Runner(t, StepRunnerConfig{Mode: StepRunnerModeDryRun, Port: port})
	if _, _, err := runner.Run(context.Background(), m14Stage(1), m14Definition()); err != nil {
		t.Fatalf("dry-run 不应报错: %v", err)
	}
	if port.calls != 0 {
		t.Fatalf("dry-run 不得调用入队端口，实际调用 %d 次", port.calls)
	}
}

func TestM14BS03LiveRequiresPort(t *testing.T) {
	_, err := NewStepRunner(StepRunnerConfig{Mode: StepRunnerModeLive})
	if !errors.Is(err, ErrStepRunnerPortMissing) {
		t.Fatalf("实时模式缺少端口必须报错，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "缺少入队端口") {
		t.Fatalf("错误信息应为中文并点名原因，实际 %s", err.Error())
	}
	if _, err := NewStepRunner(StepRunnerConfig{Mode: "sometimes"}); !errors.Is(err, ErrStepRunnerModeInvalid) {
		t.Fatalf("非法模式必须报错，实际 %v", err)
	}
}

func TestM14BS03LiveEnqueuesOnce(t *testing.T) {
	port := &m14RecordingPort{}
	runner := m14Runner(t, StepRunnerConfig{Mode: StepRunnerModeLive, Port: port})
	plan, outcome, err := runner.Run(context.Background(), m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("实时入队失败: %v", err)
	}
	if port.calls != 1 {
		t.Fatalf("实时模式必须只入队一次，实际 %d 次", port.calls)
	}
	if outcome.Kind != StepOutcomeEnqueued || !outcome.Queued || outcome.Status != RunStatusQueued {
		t.Fatalf("入队结果错误: %+v", outcome)
	}
	if port.requests[0].TaskRunID != plan.TaskRunID || outcome.TaskRunID != plan.TaskRunID {
		t.Fatalf("入队请求必须携带确定性任务 ID: %s", port.requests[0].TaskRunID)
	}
}

func TestM14BS03DuplicateIsSameTask(t *testing.T) {
	port := &m14FuncPort{fn: func(req EnqueueTaskRequest) (*EnqueueTaskResult, error) {
		return &EnqueueTaskResult{TaskRunID: req.TaskRunID, Status: RunStatusRunning, Queued: false}, nil
	}}
	runner := m14Runner(t, StepRunnerConfig{Mode: StepRunnerModeLive, Port: port})
	plan, outcome, err := runner.Run(context.Background(), m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("重复提交不得报错: %v", err)
	}
	if outcome.Kind != StepOutcomeDuplicate {
		t.Fatalf("重复提交必须判为同一任务，实际 %s", outcome.Kind)
	}
	if outcome.TaskRunID != plan.TaskRunID || outcome.Status != RunStatusRunning {
		t.Fatalf("重复提交应复用既有任务: %+v", outcome)
	}
}

func TestM14BS03ConflictIsWrapped(t *testing.T) {
	conflict := &m14FuncPort{fn: func(req EnqueueTaskRequest) (*EnqueueTaskResult, error) {
		return nil, coordination.ErrRequestConflict
	}}
	runner := m14Runner(t, StepRunnerConfig{Mode: StepRunnerModeLive, Port: conflict})
	_, outcome, err := runner.Run(context.Background(), m14Stage(1), m14Definition())
	if !errors.Is(err, coordination.ErrRequestConflict) {
		t.Fatalf("冲突必须保留原始原因，实际 %v", err)
	}
	if outcome.Kind != StepOutcomeConflict {
		t.Fatalf("同 ID 不同内容必须判为冲突，实际 %s", outcome.Kind)
	}
	foreign := &m14FuncPort{fn: func(req EnqueueTaskRequest) (*EnqueueTaskResult, error) {
		return &EnqueueTaskResult{TaskRunID: "tr-foreign", Status: RunStatusQueued, Queued: true}, nil
	}}
	_, other, err := m14Runner(t, StepRunnerConfig{Mode: StepRunnerModeLive, Port: foreign}).Run(context.Background(), m14Stage(1), m14Definition())
	if !errors.Is(err, ErrStepRunnerOutcomeInvalid) || other.Kind != StepOutcomeConflict {
		t.Fatalf("返回其它任务 ID 必须判为冲突，实际 kind=%s err=%v", other.Kind, err)
	}
}

func TestM14BS03InvalidStageRejected(t *testing.T) {
	runner := m14Runner(t, StepRunnerConfig{})
	cases := []struct {
		name  string
		stage CampaignStageRun
	}{
		{"campaign 前缀非法", func() CampaignStageRun {
			value := m14Stage(1)
			value.CampaignID = "run-100"
			return value
		}()},
		{"attempt 为零", m14Stage(0)},
		{"stageIndex 为负", func() CampaignStageRun {
			value := m14Stage(1)
			value.StageIndex = -1
			return value
		}()},
		{"优先级越界", func() CampaignStageRun {
			value := m14Stage(1)
			value.Priority = 4
			return value
		}()},
		{"输入非法 JSON", func() CampaignStageRun {
			value := m14Stage(1)
			value.Input = json.RawMessage(`{"step":`)
			return value
		}()},
		{"缺少范围快照", func() CampaignStageRun {
			value := m14Stage(1)
			value.ScopeSnapshotID = ""
			return value
		}()},
		{"缺少权限快照", func() CampaignStageRun {
			value := m14Stage(1)
			value.PermissionSnapshotID = ""
			return value
		}()},
	}
	for _, item := range cases {
		if _, err := runner.Plan(item.stage, m14Definition()); !errors.Is(err, ErrStepRunnerStageInvalid) {
			t.Fatalf("%s 必须报错并包装原因，实际 %v", item.name, err)
		}
	}
	if _, err := runner.Plan(m14Stage(1), nil); !errors.Is(err, ErrStepRunnerDefinitionInvalid) {
		t.Fatalf("空定义必须报错，实际 %v", err)
	}
}

func TestM14BS03RequestMirrorsStage(t *testing.T) {
	stage := m14Stage(1)
	definition := m14Definition()
	plan, err := m14Runner(t, StepRunnerConfig{}).Plan(stage, definition)
	if err != nil {
		t.Fatalf("规划失败: %v", err)
	}
	request := plan.Request
	if request.TaskDefinitionID != definition.TaskID || request.ExtensionID != definition.ExtensionID || request.ModuleID != definition.ModuleID {
		t.Fatalf("请求未携带定义身份: %+v", request)
	}
	if request.Priority != stage.Priority || string(request.Input) != string(stage.Input) {
		t.Fatalf("请求未携带阶段优先级或输入: %+v", request)
	}
	if request.ScopeSnapshotID != stage.ScopeSnapshotID || request.PermissionSnapshotID != stage.PermissionSnapshotID {
		t.Fatalf("请求未携带范围/权限快照: %+v", request)
	}
	if request.InvocationID != stage.InvocationID || request.TraceID != stage.TraceID || request.CorrelationID != stage.CorrelationID || request.CausationID != stage.CausationID {
		t.Fatalf("请求未携带追踪链路: %+v", request)
	}
	if request.Source != CampaignStageRunSource {
		t.Fatalf("请求来源错误: %s", request.Source)
	}
	if plan.DefinitionFingerprint == "" || plan.DefinitionID != definition.TaskID {
		t.Fatalf("规划缺少定义指纹: %+v", plan)
	}
	submission := StageTaskRunForSubmission(plan)
	decision, err := DecideStageTaskSubmission(submission, nil)
	if err != nil {
		t.Fatalf("复用阶段提交判定失败: %v", err)
	}
	if decision.Decision != StageSubmissionCreate || decision.TaskRunID != plan.TaskRunID {
		t.Fatalf("首次提交应判为新建: %+v", decision)
	}
}

func TestM14BS03OperationIDDeterministic(t *testing.T) {
	runner := m14Runner(t, StepRunnerConfig{})
	first, err := runner.Plan(m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("规划失败: %v", err)
	}
	again, err := runner.Plan(m14Stage(1), m14Definition())
	if err != nil {
		t.Fatalf("再次规划失败: %v", err)
	}
	if first.OperationID == "" || first.OperationID != again.OperationID {
		t.Fatalf("默认操作编号必须确定: %q != %q", first.OperationID, again.OperationID)
	}
	retry, err := runner.Plan(m14Stage(2), m14Definition())
	if err != nil {
		t.Fatalf("重试规划失败: %v", err)
	}
	if retry.OperationID == first.OperationID {
		t.Fatalf("不同尝试必须得到不同操作编号: %s", retry.OperationID)
	}
	explicit := m14Stage(1)
	explicit.OperationID = "op-explicit"
	plan, err := runner.Plan(explicit, m14Definition())
	if err != nil {
		t.Fatalf("显式操作编号规划失败: %v", err)
	}
	if plan.OperationID != "op-explicit" || plan.Request.OperationID != "op-explicit" {
		t.Fatalf("显式操作编号必须生效: %+v", plan)
	}
}

func m14IdleInput() IdlePreemptInput {
	return IdlePreemptInput{
		Now:              m14Now,
		IdleThreshold:    5 * time.Minute,
		LastUserActivity: m14Now.Add(-30 * time.Second),
		Pressure:         IdlePreemptPressureLow,
		MaxSlots:         4,
		ReservedSlots:    1,
	}
}

func m14IdleCandidate(id string, class IdlePreemptClass, running bool, startedAgo time.Duration) IdleBackgroundCandidate {
	return IdleBackgroundCandidate{ID: id, Class: class, Running: running, StartedAt: m14Now.Add(-startedAgo), Slots: 1}
}

func m14DecideIdle(t *testing.T, input IdlePreemptInput) IdlePreemptPlan {
	t.Helper()
	plan, err := DecideIdlePreemption(input)
	if err != nil {
		t.Fatalf("空闲抢占判定失败: %v", err)
	}
	return plan
}

func m14DecisionOf(t *testing.T, plan IdlePreemptPlan, id string) IdlePreemptDecision {
	t.Helper()
	for _, decision := range plan.Decisions {
		if decision.ID == id {
			return decision
		}
	}
	t.Fatalf("缺少候选项 %s 的判定", id)
	return IdlePreemptDecision{}
}

func TestM14BS11UserActivePausesRunning(t *testing.T) {
	input := m14IdleInput()
	input.UserActive = true
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("exp-1", IdlePreemptClassExperiment, true, 10*time.Minute),
		m14IdleCandidate("bg-1", IdlePreemptClassBackground, true, 10*time.Minute),
	}
	plan := m14DecideIdle(t, input)
	for _, id := range []string{"exp-1", "bg-1"} {
		decision := m14DecisionOf(t, plan, id)
		if decision.Action != IdlePreemptPause || decision.Reason != IdlePreemptReasonUserActive {
			t.Fatalf("用户活跃时 %s 必须让位，实际 %+v", id, decision)
		}
	}
	if plan.Paused != 2 || plan.Kept != 0 {
		t.Fatalf("统计错误: %+v", plan)
	}
}

func TestM14BS11UserActiveHoldsPending(t *testing.T) {
	input := m14IdleInput()
	input.UserActive = true
	input.LastUserActivity = m14Now.Add(-2 * time.Hour)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("bg-pending", IdlePreemptClassBackground, false, 0),
	}
	decision := m14DecisionOf(t, m14DecideIdle(t, input), "bg-pending")
	if decision.Action != IdlePreemptPause || decision.Reason != IdlePreemptReasonUserActive {
		t.Fatalf("用户活跃时待启动的后台候选不得启动: %+v", decision)
	}
}

func TestM14BS11HighPressureRejectsPendingExperiment(t *testing.T) {
	input := m14IdleInput()
	input.Pressure = IdlePreemptPressureHigh
	input.LastUserActivity = m14Now.Add(-2 * time.Hour)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("exp-pending", IdlePreemptClassExperiment, false, 0),
		m14IdleCandidate("bg-pending", IdlePreemptClassBackground, false, 0),
	}
	plan := m14DecideIdle(t, input)
	experiment := m14DecisionOf(t, plan, "exp-pending")
	if experiment.Action != IdlePreemptEvict || experiment.Reason != IdlePreemptReasonHighRejectExperiment {
		t.Fatalf("压力 High 必须拒绝实验级，实际 %+v", experiment)
	}
	if background := m14DecisionOf(t, plan, "bg-pending"); background.Action != IdlePreemptKeep {
		t.Fatalf("压力 High 不应拒绝普通后台，实际 %+v", background)
	}
}

func TestM14BS11HighPressurePausesRunningExperiment(t *testing.T) {
	input := m14IdleInput()
	input.Pressure = IdlePreemptPressureHigh
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("exp-running", IdlePreemptClassExperiment, true, 10*time.Minute),
		m14IdleCandidate("bg-running", IdlePreemptClassBackground, true, 10*time.Minute),
	}
	plan := m14DecideIdle(t, input)
	experiment := m14DecisionOf(t, plan, "exp-running")
	if experiment.Action != IdlePreemptPause || experiment.Reason != IdlePreemptReasonHighPauseExperiment {
		t.Fatalf("压力 High 必须暂停运行中的实验级，实际 %+v", experiment)
	}
	if background := m14DecisionOf(t, plan, "bg-running"); background.Action != IdlePreemptKeep && background.Action != IdlePreemptEvict {
		t.Fatalf("普通后台判定必须可识别，实际 %+v", background)
	}
}

func TestM14BS11CriticalPressureEvictsPendingBackground(t *testing.T) {
	input := m14IdleInput()
	input.Pressure = IdlePreemptPressureCritical
	input.LastUserActivity = m14Now.Add(-2 * time.Hour)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("bg-pending", IdlePreemptClassBackground, false, 0),
	}
	decision := m14DecisionOf(t, m14DecideIdle(t, input), "bg-pending")
	if decision.Action != IdlePreemptEvict || decision.Reason != IdlePreemptReasonCriticalRejectBackground {
		t.Fatalf("压力 Critical 必须拒绝后台级，实际 %+v", decision)
	}
}

func TestM14BS11IdleThresholdBlocksPendingStart(t *testing.T) {
	input := m14IdleInput()
	input.LastUserActivity = m14Now.Add(-2 * time.Minute)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("bg-pending", IdlePreemptClassBackground, false, 0),
		m14IdleCandidate("exp-pending", IdlePreemptClassExperiment, false, 0),
	}
	plan := m14DecideIdle(t, input)
	for _, id := range []string{"bg-pending", "exp-pending"} {
		decision := m14DecisionOf(t, plan, id)
		if decision.Action != IdlePreemptPause || decision.Reason != IdlePreemptReasonIdleNotReached {
			t.Fatalf("空闲未达阈值时 %s 不得启动，实际 %+v", id, decision)
		}
	}
}

func TestM14BS11IdleWindowAllowsStart(t *testing.T) {
	input := m14IdleInput()
	input.LastUserActivity = m14Now.Add(-30 * time.Minute)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("bg-pending", IdlePreemptClassBackground, false, 0),
	}
	decision := m14DecisionOf(t, m14DecideIdle(t, input), "bg-pending")
	if decision.Action != IdlePreemptKeep || decision.Reason != IdlePreemptReasonIdleWindowOpen {
		t.Fatalf("空闲超过阈值应允许后台启动，实际 %+v", decision)
	}
}

func TestM14BS11ReservedSlotsNotFilledByBackground(t *testing.T) {
	input := m14IdleInput()
	input.MaxSlots = 4
	input.ReservedSlots = 2
	input.LastUserActivity = m14Now.Add(-2 * time.Hour)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("bg-1", IdlePreemptClassBackground, true, 10*time.Minute),
		m14IdleCandidate("bg-2", IdlePreemptClassBackground, true, 20*time.Minute),
		m14IdleCandidate("bg-3", IdlePreemptClassBackground, true, 30*time.Minute),
	}
	plan := m14DecideIdle(t, input)
	if plan.Kept != 2 || plan.Evicted != 1 {
		t.Fatalf("预留槽必须守住，实际 %+v", plan)
	}
	overflow := m14DecisionOf(t, plan, "bg-1")
	if overflow.Action != IdlePreemptEvict || overflow.Reason != IdlePreemptReasonReservedSlotOverflow {
		t.Fatalf("超出后台预算的候选项必须驱逐并给出原因，实际 %+v", overflow)
	}
}

func TestM14BS11OverflowIsDeterministic(t *testing.T) {
	input := m14IdleInput()
	input.MaxSlots = 4
	input.ReservedSlots = 3
	input.LastUserActivity = m14Now.Add(-2 * time.Hour)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("bg-1", IdlePreemptClassBackground, true, 10*time.Minute),
		m14IdleCandidate("bg-2", IdlePreemptClassBackground, true, 20*time.Minute),
		m14IdleCandidate("exp-1", IdlePreemptClassExperiment, true, 5*time.Minute),
	}
	first := m14DecideIdle(t, input)
	second := m14DecideIdle(t, input)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("相同输入必须得到相同判定:\n%+v\n%+v", first, second)
	}
	if kept := m14DecisionOf(t, first, "exp-1"); kept.Action != IdlePreemptKeep {
		t.Fatalf("实验级必须先占用预算，实际 %+v", kept)
	}
	for _, id := range []string{"bg-1", "bg-2"} {
		if decision := m14DecisionOf(t, first, id); decision.Action != IdlePreemptEvict || decision.Reason != IdlePreemptReasonReservedSlotOverflow {
			t.Fatalf("后台不得占满预留槽，%s 实际 %+v", id, decision)
		}
	}
	if first.Kept != 1 || first.Evicted != 2 {
		t.Fatalf("统计错误: %+v", first)
	}
}

func TestM14BS11DecisionsCarryReasonAndAction(t *testing.T) {
	input := m14IdleInput()
	input.Pressure = IdlePreemptPressureMedium
	input.LastUserActivity = m14Now.Add(-20 * time.Minute)
	input.Candidates = []IdleBackgroundCandidate{
		m14IdleCandidate("exp-1", IdlePreemptClassExperiment, false, 0),
		m14IdleCandidate("bg-1", IdlePreemptClassBackground, true, time.Minute),
		m14IdleCandidate("bg-2", IdlePreemptClassBackground, false, 0),
	}
	plan := m14DecideIdle(t, input)
	if len(plan.Decisions) != len(input.Candidates) {
		t.Fatalf("判定数量必须与候选项一致: %d != %d", len(plan.Decisions), len(input.Candidates))
	}
	for index, decision := range plan.Decisions {
		if decision.ID != input.Candidates[index].ID || decision.Class != input.Candidates[index].Class {
			t.Fatalf("判定顺序必须与输入一致: %+v", decision)
		}
		if !decision.Action.Valid() {
			t.Fatalf("候选项 %s 的判定不可识别: %s", decision.ID, decision.Action)
		}
		if decision.Reason == "" {
			t.Fatalf("候选项 %s 缺少原因码", decision.ID)
		}
	}
	if plan.Kept+plan.Paused+plan.Evicted != len(input.Candidates) {
		t.Fatalf("统计之和必须等于候选项数量: %+v", plan)
	}
}

func TestM14BS11InvalidInputRejected(t *testing.T) {
	cases := []struct {
		name  string
		input IdlePreemptInput
	}{
		{"缺少当前时间", func() IdlePreemptInput {
			value := m14IdleInput()
			value.Now = time.Time{}
			return value
		}()},
		{"空闲阈值非正", func() IdlePreemptInput {
			value := m14IdleInput()
			value.IdleThreshold = 0
			return value
		}()},
		{"总槽位非正", func() IdlePreemptInput {
			value := m14IdleInput()
			value.MaxSlots = 0
			return value
		}()},
		{"预留槽占满", func() IdlePreemptInput {
			value := m14IdleInput()
			value.ReservedSlots = value.MaxSlots
			return value
		}()},
		{"预留槽为负", func() IdlePreemptInput {
			value := m14IdleInput()
			value.ReservedSlots = -1
			return value
		}()},
		{"压力等级非法", func() IdlePreemptInput {
			value := m14IdleInput()
			value.Pressure = "storm"
			return value
		}()},
		{"候选类别非法", func() IdlePreemptInput {
			value := m14IdleInput()
			value.Candidates = []IdleBackgroundCandidate{{ID: "x", Class: "batch", Running: true}}
			return value
		}()},
		{"候选 ID 重复", func() IdlePreemptInput {
			value := m14IdleInput()
			value.Candidates = []IdleBackgroundCandidate{
				m14IdleCandidate("dup", IdlePreemptClassBackground, true, time.Minute),
				m14IdleCandidate("dup", IdlePreemptClassExperiment, true, time.Minute),
			}
			return value
		}()},
		{"槽位为负", func() IdlePreemptInput {
			value := m14IdleInput()
			value.Candidates = []IdleBackgroundCandidate{{ID: "x", Class: IdlePreemptClassBackground, Running: true, Slots: -1}}
			return value
		}()},
	}
	for _, item := range cases {
		if _, err := DecideIdlePreemption(item.input); !errors.Is(err, ErrIdlePreemptInput) {
			t.Fatalf("%s 必须报错并包装原因，实际 %v", item.name, err)
		}
	}
}
