package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

const CapabilityDiscoverToolName = "capability.discover"

type CapabilityDiscoveryRunner interface {
	DiscoverCapabilitiesForModel(ctx context.Context, execCtx tool.ToolExecutionContext, args map[string]interface{}) (map[string]interface{}, error)
}

var (
	capabilityDiscoveryMu     sync.RWMutex
	capabilityDiscoveryRunner CapabilityDiscoveryRunner
)

func SetCapabilityDiscoveryRunner(runner CapabilityDiscoveryRunner) {
	capabilityDiscoveryMu.Lock()
	capabilityDiscoveryRunner = runner
	capabilityDiscoveryMu.Unlock()
}

func getCapabilityDiscoveryRunner() CapabilityDiscoveryRunner {
	capabilityDiscoveryMu.RLock()
	runner := capabilityDiscoveryRunner
	capabilityDiscoveryMu.RUnlock()
	return runner
}

func buildCapabilityDiscoverTool() tool.Tool {
	return tool.Tool{
		Type: "function",
		Function: tool.Function{
			Name:        CapabilityDiscoverToolName,
			Description: "Discover additional installed tools or plugin capabilities by query with candidate budget (64-1024), token budget, and pagination cursor. 二次发现更多可用工具或插件能力。",
			Parameters: tool.Parameters{
				Type: "object",
				Properties: map[string]tool.Property{
					"query":           {Type: "string", Description: "Search keywords or capability intent."},
					"limit":           {Type: "integer", Description: "Max tools per page (1-12)."},
					"candidateBudget": {Type: "integer", Description: "Candidate search budget (64-1024)."},
					"tokenBudget":     {Type: "integer", Description: "Schema token budget."},
					"cursor":          {Type: "string", Description: "Pagination cursor from previous page."},
				},
				Required: []string{"query"},
			},
		},
	}
}

func CapabilityDiscoverToolDefinition() (capability.ToolDefinition, error) {
	model := buildCapabilityDiscoverTool()
	schema, err := json.Marshal(model.Function.Parameters)
	if err != nil {
		return capability.ToolDefinition{}, err
	}
	return capability.ToolDefinition{
		ID:              "builtin.capability.discover",
		ModelName:       CapabilityDiscoverToolName,
		Source:          capability.ToolSourceBuiltin,
		Name:            "Discover Capabilities",
		Description:     model.Function.Description,
		InputSchema:     schema,
		OutputSchema:    json.RawMessage(`{"type":"object","additionalProperties":true}`),
		Permissions:     []capability.PermissionRequirement{{Capability: "capabilities.discover", Risk: "low"}},
		RiskLevel:       capability.RiskLow,
		SideEffect:      capability.SideEffectReadOnly,
		HasSideEffects:  false,
		Idempotent:      true,
		Retryable:       true,
		TimeoutMS:       15000,
		Enabled:         true,
		Compatible:      true,
		ToolVersion:     capability.ToolVersion{SchemaVersion: 1, Revision: "capability-discover-v1"},
		ModelExposure:   capability.ModelExposureRule{ExposedByDefault: true, Categories: []string{"capability", "discover", "tools", "plugin", "发现", "工具", "插件", "能力"}, Priority: 85},
		ExecutionPolicy: capability.ToolExecutionPolicy{Timeout: 15 * time.Second, MaxConcurrency: 4, Idempotent: true, ApprovalRequired: false, AllowBackground: true},
		ResultPolicy:    capability.ToolResultPolicy{SanitizeError: false, MaxOutputBytes: 131072},
		Runtime:         capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeBuiltin, RuntimeID: "builtin", HandlerName: CapabilityDiscoverToolName},
		Metadata:        map[string]interface{}{"deviceMeshOwnershipAware": true},
	}, nil
}

func RegisterCapabilityDiscoverTool(ctx context.Context, registry *capability.ToolRegistry) error {
	if registry == nil {
		return fmt.Errorf("capability discover tool registry is nil")
	}
	if _, exists := registry.GetByModelName(ctx, CapabilityDiscoverToolName); exists {
		return nil
	}
	definition, err := CapabilityDiscoverToolDefinition()
	if err != nil {
		return err
	}
	return registry.Register(ctx, definition)
}

func init() {
	tool.Register(buildCapabilityDiscoverTool(), executeCapabilityDiscoverBuiltin)
}

func executeCapabilityDiscoverBuiltin(ctx context.Context, execCtx tool.ToolExecutionContext, args map[string]interface{}) tool.ToolCallResult {
	runner := getCapabilityDiscoveryRunner()
	if runner == nil {
		return tool.ErrorResult("capability_discover_unavailable", "capability discovery runner is not configured")
	}
	query, _ := args["query"].(string)
	if strings.TrimSpace(query) == "" {
		return tool.ErrorResult("invalid_input", "query is required")
	}
	runCtx := execCtx.Context
	if runCtx == nil {
		runCtx = ctx
	}
	result, err := runner.DiscoverCapabilitiesForModel(runCtx, execCtx, args)
	if err != nil {
		return tool.ErrorResult("capability_discover_failed", err.Error())
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return tool.ErrorResult("capability_discover_result_invalid", err.Error())
	}
	return tool.ToolCallResult{
		Status:      tool.ToolStatusSuccess,
		Content:     string(raw),
		VisibleText: fmt.Sprintf("Discovered capabilities for %q", strings.TrimSpace(query)),
		Confidence:  1,
	}
}
