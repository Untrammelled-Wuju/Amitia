package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

const UIAgentNavigationToolName = "uiagent.navigate"

type UINavigationRunner interface {
	NavigateOriginatingUI(context.Context, string) (map[string]interface{}, error)
}

var uiNavigationRunner UINavigationRunner

func SetUINavigationRunner(runner UINavigationRunner) { uiNavigationRunner = runner }

func buildUIAgentNavigationTool() tool.Tool {
	return tool.Tool{Type: "function", Function: tool.Function{Name: UIAgentNavigationToolName, Description: "Open an application page on the authenticated device that initiated this conversation only when the user asks to navigate. 打开应用页面、记忆、插件、设置或任务。 Do not navigate when a request is quoted or merely discussed. Use an internal route such as /memory, /extensions, /settings or /tasks. Success requires the actual page receipt.", Parameters: tool.Parameters{Type: "object", Properties: map[string]tool.Property{"route": {Type: "string", Description: "Absolute internal application route, without device identifiers or external URL."}}, Required: []string{"route"}}}}
}

func UIAgentNavigationToolDefinition() (capability.ToolDefinition, error) {
	model := buildUIAgentNavigationTool()
	schema, err := json.Marshal(model.Function.Parameters)
	if err != nil {
		return capability.ToolDefinition{}, err
	}
	return capability.ToolDefinition{
		ID: "builtin.uiagent.navigate", ModelName: UIAgentNavigationToolName, Source: capability.ToolSourceBuiltin,
		Name: "Navigate application", Description: model.Function.Description, InputSchema: schema, OutputSchema: json.RawMessage(`{"type":"object","additionalProperties":true}`),
		Permissions: []capability.PermissionRequirement{{Capability: "ui.navigate", Risk: "low"}}, RiskLevel: capability.RiskLow,
		SideEffect: capability.SideEffectWrite, HasSideEffects: true, Idempotent: false, Retryable: false, TimeoutMS: 30000, Enabled: true, Compatible: true,
		ToolVersion:     capability.ToolVersion{SchemaVersion: 1, Revision: "ui-navigation-v1"},
		ModelExposure:   capability.ModelExposureRule{ExposedByDefault: true, Categories: []string{"ui", "navigation", "页面", "记忆", "插件", "设置", "任务"}, Priority: 78},
		ExecutionPolicy: capability.ToolExecutionPolicy{Timeout: 30 * time.Second, MaxConcurrency: 1, Idempotent: false, ApprovalRequired: false, AllowBackground: false},
		ResultPolicy:    capability.ToolResultPolicy{SanitizeError: false, MaxOutputBytes: 65536}, Runtime: capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeBuiltin, RuntimeID: "builtin", HandlerName: UIAgentNavigationToolName},
	}, nil
}

func RegisterUIAgentNavigationTool(ctx context.Context, registry *capability.ToolRegistry) error {
	if registry == nil {
		return fmt.Errorf("navigation tool registry is nil")
	}
	if _, exists := registry.GetByModelName(ctx, UIAgentNavigationToolName); exists {
		return fmt.Errorf("navigation tool name %q is already registered", UIAgentNavigationToolName)
	}
	definition, err := UIAgentNavigationToolDefinition()
	if err != nil {
		return err
	}
	return registry.Register(ctx, definition)
}

func init() { tool.Register(buildUIAgentNavigationTool(), uiNavigationToolHandler) }

func uiNavigationToolHandler(ctx context.Context, execCtx tool.ToolExecutionContext, args map[string]interface{}) tool.ToolCallResult {
	if uiNavigationRunner == nil {
		return tool.ErrorResult("ui_navigation_unavailable", "UI navigation runtime is not configured")
	}
	if execCtx.Context == nil || strings.TrimSpace(execCtx.SpaceID) == "" {
		return tool.ErrorResult("ui_navigation_origin_missing", "trusted originating device session is unavailable")
	}
	actor, ok := auth.FromContext(execCtx.Context)
	if !ok || actor == nil || actor.SpaceID.String() != execCtx.SpaceID {
		return tool.ErrorResult("ui_navigation_origin_mismatch", "authenticated origin does not match execution scope")
	}
	if len(args) != 1 {
		return tool.ErrorResult("invalid_input", "exactly one route is required")
	}
	route, ok := args["route"].(string)
	if !ok || route == "" || strings.TrimSpace(route) != route || !strings.HasPrefix(route, "/") || strings.HasPrefix(route, "//") || strings.ContainsAny(route, "\\\r\n") {
		return tool.ErrorResult("invalid_input", "route must be an internal application path")
	}
	parsed, err := url.Parse(route)
	if err != nil {
		return tool.ErrorResult("invalid_input", err.Error())
	}
	if parsed.IsAbs() || parsed.Host != "" {
		return tool.ErrorResult("invalid_input", "external navigation is forbidden")
	}
	result, err := uiNavigationRunner.NavigateOriginatingUI(execCtx.Context, route)
	if err != nil {
		var uncertain interface{ NavigationOutcomeUnknown() bool }
		if errors.As(err, &uncertain) && uncertain.NavigationOutcomeUnknown() {
			return tool.UnknownResult("ui_navigation_outcome_unknown", err.Error())
		}
		return tool.ErrorResult("ui_navigation_failed", err.Error())
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return tool.ErrorResult("ui_navigation_result_invalid", err.Error())
	}
	return tool.ToolCallResult{Status: tool.ToolStatusSuccess, Content: string(raw), VisibleText: fmt.Sprintf("Navigation confirmed on the originating device: %s", route), Confidence: 1}
}
