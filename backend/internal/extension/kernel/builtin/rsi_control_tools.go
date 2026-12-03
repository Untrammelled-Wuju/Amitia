package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

const (
	SettingsInspectToolName  = "system.settings.inspect"
	SettingsUpdateToolName   = "system.settings.update"
	SettingsUndoToolName     = "system.settings.undo"
	ExtensionManageToolName  = "extension.manage"
	ContinuityManageToolName = "continuity.manage"
	RSIStatusToolName        = "rsi.status"
	RSIGoalCreateToolName    = "rsi.goal.create"
	RSIGoalControlToolName   = "rsi.goal.control"
	RSIRollbackToolName      = "rsi.rollback"
)

type RSIControlToolRunner interface {
	ExecuteRSIControlTool(ctx context.Context, execCtx tool.ToolExecutionContext, toolName string, args map[string]interface{}) (map[string]interface{}, error)
}

var (
	rsiControlMu     sync.RWMutex
	rsiControlRunner RSIControlToolRunner
)

func SetRSIControlToolRunner(runner RSIControlToolRunner) {
	rsiControlMu.Lock()
	rsiControlRunner = runner
	rsiControlMu.Unlock()
}

func getRSIControlToolRunner() RSIControlToolRunner {
	rsiControlMu.RLock()
	r := rsiControlRunner
	rsiControlMu.RUnlock()
	return r
}

type rsiControlToolSpec struct {
	id          string
	modelName   string
	name        string
	description string
	input       string
	permissions []capability.PermissionRequirement
	risk        capability.RiskLevel
	side        capability.SideEffectLevel
	approval    bool
	idempotent  bool
	background  bool
	categories  []string
}

func rsiControlToolSpecs() []rsiControlToolSpec {
	return []rsiControlToolSpec{
		{
			id: "builtin.system.settings.inspect", modelName: SettingsInspectToolName, name: "Inspect Settings",
			description: "List discoverable application settings, types, scopes, live consumers, values and CAS revisions. 查看设置、功能开关、主题或语言配置。",
			input:       `{"type":"object","additionalProperties":false,"properties":{"key":{"type":"string"}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "settings.read", Risk: "low"}},
			risk: capability.RiskLow, side: capability.SideEffectReadOnly, idempotent: true, background: true,
			categories: []string{"system", "settings", "设置", "开关", "配置", "language", "theme"},
		},
		{
			id: "builtin.system.settings.update", modelName: SettingsUpdateToolName, name: "Update Setting",
			description: "Modify a writable setting using CAS expectedRevision, read back the persisted value and verify runtime consumer state. 修改设置、开启或关闭功能开关。",
			input:       `{"type":"object","required":["key","value"],"additionalProperties":false,"properties":{"key":{"type":"string"},"value":{"type":"string"},"expectedRevision":{"type":"integer","minimum":0},"utterance":{"type":"string"}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "settings.write", Risk: "medium"}},
			risk: capability.RiskMedium, side: capability.SideEffectWrite, approval: true, idempotent: false,
			categories: []string{"system", "settings", "设置", "开关", "配置", "主动消息", "自主进化", "反思"},
		},
		{
			id: "builtin.system.settings.undo", modelName: SettingsUndoToolName, name: "Undo Setting",
			description: "Revert a previous setting change using its snapshotId with revision conflict protection. 撤销刚才的设置修改。",
			input:       `{"type":"object","required":["snapshotId"],"additionalProperties":false,"properties":{"snapshotId":{"type":"string"}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "settings.write", Risk: "medium"}},
			risk: capability.RiskMedium, side: capability.SideEffectWrite, approval: true, idempotent: false,
			categories: []string{"system", "settings", "undo", "撤销", "恢复"},
		},
		{
			id: "builtin.extension.manage", modelName: ExtensionManageToolName, name: "Manage Extensions",
			description: "List, inspect, install, enable, disable, update, or uninstall extensions through the kernel lifecycle with state readback. 管理插件、安装、启用、停用、更新或卸载。",
			input:       `{"type":"object","required":["action"],"additionalProperties":false,"properties":{"action":{"type":"string","enum":["list","inspect","install","enable","disable","update","uninstall"]},"extensionId":{"type":"string"},"packagePath":{"type":"string"}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "extensions.manage", Risk: "high"}},
			risk: capability.RiskHigh, side: capability.SideEffectSystem, approval: true, idempotent: false,
			categories: []string{"extension", "plugin", "插件", "扩展", "安装", "启用", "停用", "卸载", "更新"},
		},
		{
			id: "builtin.continuity.manage", modelName: ContinuityManageToolName, name: "Manage Continuity",
			description: "List, create, read, pause, resume, or cancel long-running continuity tasks and research matters. 管理持续事项、长期任务、暂停、继续或取消。",
			input:       `{"type":"object","required":["action"],"additionalProperties":false,"properties":{"action":{"type":"string","enum":["list","read","create","pause","resume","cancel"]},"id":{"type":"string"},"title":{"type":"string"},"goal":{"type":"string"},"nextAction":{"type":"string"},"expectedRevision":{"type":"integer","minimum":0}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "continuity.manage", Risk: "medium"}},
			risk: capability.RiskMedium, side: capability.SideEffectWrite, approval: false, idempotent: false,
			categories: []string{"continuity", "task", "持续事项", "长期任务", "研究", "暂停", "继续", "取消"},
		},
		{
			id: "builtin.rsi.status", modelName: RSIStatusToolName, name: "RSI Status",
			description: "Inspect self-improvement runtime status, active goals, candidates, champion bindings, circuit breakers and auto-evolve settings. 查看自主进化状态与目标。",
			input:       `{"type":"object","additionalProperties":false,"properties":{}}`,
			permissions: []capability.PermissionRequirement{{Capability: "rsi.read", Risk: "low"}},
			risk: capability.RiskLow, side: capability.SideEffectReadOnly, idempotent: true, background: true,
			categories: []string{"rsi", "evolution", "进化", "自我提升", "状态", "目标"},
		},
		{
			id: "builtin.rsi.goal.create", modelName: RSIGoalCreateToolName, name: "Create RSI Goal",
			description: "Create and persist a deduplicated self-improvement goal linked to the current user turn and evidence. 创建长期进化或优化目标。",
			input:       `{"type":"object","required":["objective"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"targetKind":{"type":"string"},"targetId":{"type":"string"},"scope":{"type":"string"}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "rsi.control", Risk: "medium"}},
			risk: capability.RiskMedium, side: capability.SideEffectWrite, approval: false, idempotent: true,
			categories: []string{"rsi", "evolution", "goal", "进化", "优化", "提高", "准确", "目标"},
		},
		{
			id: "builtin.rsi.goal.control", modelName: RSIGoalControlToolName, name: "Control RSI Goal",
			description: "List, pause, resume, cancel, or inspect persisted self-improvement goals and candidates. 控制进化目标暂停、继续或取消。",
			input:       `{"type":"object","required":["action"],"additionalProperties":false,"properties":{"action":{"type":"string","enum":["list","inspect","pause","resume","cancel"]},"goalId":{"type":"string"},"expectedRevision":{"type":"integer","minimum":0}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "rsi.control", Risk: "medium"}},
			risk: capability.RiskMedium, side: capability.SideEffectWrite, approval: false, idempotent: false,
			categories: []string{"rsi", "evolution", "goal", "进化", "暂停", "继续", "取消"},
		},
		{
			id: "builtin.rsi.rollback", modelName: RSIRollbackToolName, name: "Rollback RSI Champion",
			description: "Rollback an active promoted provider or strategy champion to its previous stable revision. 回退进化版本或绑定。",
			input:       `{"type":"object","additionalProperties":false,"properties":{"targetId":{"type":"string"},"reason":{"type":"string"}}}`,
			permissions: []capability.PermissionRequirement{{Capability: "rsi.control", Risk: "high"}},
			risk: capability.RiskHigh, side: capability.SideEffectSystem, approval: true, idempotent: false,
			categories: []string{"rsi", "rollback", "回退", "撤销", "恢复"},
		},
	}
}

func buildRSIModelTool(spec rsiControlToolSpec) tool.Tool {
	var params tool.Parameters
	_ = json.Unmarshal([]byte(spec.input), &params)
	return tool.Tool{
		Type: "function",
		Function: tool.Function{
			Name:        spec.modelName,
			Description: spec.description,
			Parameters:  params,
		},
	}
}

func RegisterRSIControlTools(ctx context.Context, registry *capability.ToolRegistry) error {
	if registry == nil {
		return fmt.Errorf("rsi control tool registry is nil")
	}
	for _, spec := range rsiControlToolSpecs() {
		if _, exists := registry.GetByModelName(ctx, spec.modelName); exists {
			continue
		}
		def := capability.ToolDefinition{
			ID:           spec.id,
			ModelName:    spec.modelName,
			Source:       capability.ToolSourceBuiltin,
			Name:         spec.name,
			Description:  spec.description,
			InputSchema:  json.RawMessage(spec.input),
			OutputSchema: json.RawMessage(`{"type":"object","additionalProperties":true}`),
			Permissions:  spec.permissions,
			RiskLevel:    spec.risk,
			SideEffect:   spec.side,
			HasSideEffects: spec.side != capability.SideEffectReadOnly && spec.side != capability.SideEffectNone,
			Idempotent:   spec.idempotent,
			Retryable:    spec.side == capability.SideEffectReadOnly,
			TimeoutMS:    30000,
			Enabled:      true,
			Compatible:   true,
			ToolVersion:  capability.ToolVersion{SchemaVersion: 1, Revision: "rsi-control-v1"},
			ModelExposure: capability.ModelExposureRule{
				ExposedByDefault: false,
				Categories:       spec.categories,
				Priority:         72,
			},
			ExecutionPolicy: capability.ToolExecutionPolicy{
				Timeout:          30 * time.Second,
				MaxConcurrency:   1,
				Idempotent:       spec.idempotent,
				ApprovalRequired: spec.approval,
				AllowBackground:  spec.background,
			},
			ResultPolicy: capability.ToolResultPolicy{
				SanitizeError:  false,
				MaxOutputBytes: 262144,
			},
			Runtime: capability.RuntimeBinding{
				RuntimeType: capability.RuntimeTypeBuiltin,
				RuntimeID:   "builtin",
				HandlerName: spec.modelName,
			},
			Metadata: map[string]interface{}{
				"deviceMeshOwnershipAware": true,
			},
		}
		if err := registry.Register(ctx, def); err != nil {
			return fmt.Errorf("register rsi control tool %s: %w", spec.modelName, err)
		}
	}
	return nil
}

func init() {
	for _, spec := range rsiControlToolSpecs() {
		captured := spec
		tool.Register(buildRSIModelTool(captured), func(ctx context.Context, execCtx tool.ToolExecutionContext, args map[string]interface{}) tool.ToolCallResult {
			return executeRSIControlBuiltin(ctx, execCtx, captured.modelName, args)
		})
	}
}

func executeRSIControlBuiltin(ctx context.Context, execCtx tool.ToolExecutionContext, toolName string, args map[string]interface{}) tool.ToolCallResult {
	runner := getRSIControlToolRunner()
	if runner == nil {
		return tool.ErrorResult("rsi_control_unavailable", "RSI control runtime is not configured")
	}
	if execCtx.Context == nil || strings.TrimSpace(execCtx.SpaceID) == "" {
		return tool.ErrorResult("rsi_origin_missing", "trusted originating space context is unavailable")
	}
	actor, ok := auth.FromContext(execCtx.Context)
	if !ok || actor == nil || actor.SpaceID.String() != execCtx.SpaceID {
		return tool.ErrorResult("rsi_origin_mismatch", "authenticated origin does not match execution scope")
	}
	if !actor.HasPermission(auth.PermSystemAdmin) {
		return tool.ErrorResult("rsi_permission_denied", "owner system.admin permission is required")
	}
	result, err := runner.ExecuteRSIControlTool(execCtx.Context, execCtx, toolName, args)
	if err != nil {
		var uncertain interface{ OutcomeUnknown() bool }
		if errors.As(err, &uncertain) && uncertain.OutcomeUnknown() {
			return tool.UnknownResult("rsi_outcome_unknown", err.Error())
		}
		return tool.ErrorResult("rsi_control_failed", err.Error())
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return tool.ErrorResult("rsi_result_invalid", err.Error())
	}
	return tool.ToolCallResult{
		Status:      tool.ToolStatusSuccess,
		Content:     string(raw),
		VisibleText: string(raw),
		Confidence:  1,
	}
}
