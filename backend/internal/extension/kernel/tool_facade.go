package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/agentpermission"
	"github.com/u-ai/backend/internal/auth"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/agentcontext"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/hook"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/runtimeidentity"
	applog "github.com/u-ai/backend/log"
)

type ToolFacadeConfig struct {
	PreferKernel    bool
	FallbackOnError bool
}

func DefaultToolFacadeConfig() ToolFacadeConfig {
	return ToolFacadeConfig{
		PreferKernel:    true,
		FallbackOnError: false,
	}
}

const (
	contextProviderSlotsMetadataKey    = "amitia.context.provides"
	contextProviderPriorityMetadataKey = "amitia.context.priority"
	contextProviderKeyMetadataKey      = "amitia.context.key"
	messageOutputProviderKey           = "amitia.message.outputs"
	messageOutputProviderPriority      = "amitia.message.priority"
)

type ToolFacade struct {
	toolRegistry          *capability.ToolRegistry
	exposureManager       *capability.ToolExposureManager
	agentContext          *agentcontext.AgentContextBuilder
	executionKernel       *execution.ExecutionPipeline
	capabilityResolver    capability.CapabilityResolver
	hookService           *hook.Service
	agentSkillCatalog     *agent_skill.AgentSkillCatalog
	agentSkillRuntime     *AgentSkillRuntime
	runSkillScriptHandler RunSkillScriptHandler
	skillResourceHandler  SkillResourceHandler
	acquisitionBridge     *acquisition.AgentCapabilityBridge
	recoveryService       *acquisition.RecoveryService
	counters              *ToolFacadeCounters
	config                ToolFacadeConfig
	localDeviceID         runtimeidentity.DeviceID
	capabilityProviders   *capability.ProviderRegistry
	scopeManager          scope.ScopeManager
	mcpSyncMu             sync.Mutex
	gameHostGuard         GameHostExecutionGuard
	schemaStore           *capability.SchemaStore
	descriptorIndex       *capability.DescriptorIndex
	exactRouteIndex       *capability.ExactRouteIndex
	rankingPolicy         *capability.RankingPolicy
}

type GameHostExecutionGuard interface {
	AuthorizeGameHostExecution(ctx context.Context, spaceID, targetDeviceID, toolID string) error
}

func NewToolFacade(toolRegistry *capability.ToolRegistry, executionKernel *execution.ExecutionPipeline, args ...any) *ToolFacade {
	config := DefaultToolFacadeConfig()
	for _, arg := range args {
		if value, ok := arg.(ToolFacadeConfig); ok {
			config = value
		}
	}
	var exposureManager *capability.ToolExposureManager
	var agentCtx *agentcontext.AgentContextBuilder
	var schemaStore *capability.SchemaStore
	var descriptorIndex *capability.DescriptorIndex
	var exactRouteIndex *capability.ExactRouteIndex
	var rankingPolicy *capability.RankingPolicy
	if toolRegistry != nil {
		schemaStore = capability.NewSchemaStore(capability.DefaultSchemaTTL)
		exactRouteIndex = toolRegistry.ExactRoutes()
		descriptorIndex = toolRegistry.DescriptorIndex()
		rankingPolicy = capability.NewLexicalRankingPolicy()
		selector := capability.NewTaskSelector(toolRegistry, nil).WithExactRoutes(exactRouteIndex).WithDescriptorIndex(descriptorIndex).WithRanking(rankingPolicy)
		exposureManager = capability.NewToolExposureManager(toolRegistry, nil).
			WithTaskSelector(selector).
			WithSchemaSource(descriptorIndex, schemaStore).
			WithLiveSchema()
		if built, err := agentcontext.NewAgentContextBuilder(exposureManager); err == nil {
			agentCtx = built
		}
	}
	return &ToolFacade{
		toolRegistry:    toolRegistry,
		exposureManager: exposureManager,
		agentContext:    agentCtx,
		executionKernel: executionKernel,
		counters:        NewToolFacadeCounters(),
		config:          config,
		schemaStore:     schemaStore,
		descriptorIndex: descriptorIndex,
		exactRouteIndex: exactRouteIndex,
		rankingPolicy:   rankingPolicy,
	}
}

func (f *ToolFacade) RankingPolicy() *capability.RankingPolicy {
	if f == nil {
		return nil
	}
	return f.rankingPolicy
}

func (f *ToolFacade) EvaluateRankingCandidate(ctx context.Context, scope InvocationScope, query, version string, limit int) (capability.SelectionReport, error) {
	if f == nil || f.exposureManager == nil || f.exposureManager.TaskSelector() == nil {
		return capability.SelectionReport{}, fmt.Errorf("%w: tool selector unavailable", capability.ErrTaskSelectorInvalid)
	}
	query = strings.TrimSpace(query)
	return f.exposureManager.TaskSelector().EvaluateCandidate(ctx, buildToolInvocationContext(scope, query), query, version, limit)
}

func (f *ToolFacade) EvaluateRankingCandidateWeights(ctx context.Context, scope InvocationScope, query, version string, weights capability.RankingWeights, usage capability.UsageProvider, limit int) (capability.SelectionReport, error) {
	if f == nil || f.exposureManager == nil || f.exposureManager.TaskSelector() == nil {
		return capability.SelectionReport{}, fmt.Errorf("%w: tool selector unavailable", capability.ErrTaskSelectorInvalid)
	}
	query = strings.TrimSpace(query)
	return f.exposureManager.TaskSelector().EvaluateCandidateWeights(ctx, buildToolInvocationContext(scope, query), query, version, weights, usage, limit)
}

func (f *ToolFacade) RefreshSchemaIndex(ctx context.Context) error {
	if f == nil || f.toolRegistry == nil {
		return nil
	}
	tools := normalizeToolsForDescriptorIndex(f.toolRegistry.List(ctx, capability.ToolFilter{}))
	if f.schemaStore == nil {
		f.schemaStore = capability.NewSchemaStore(capability.DefaultSchemaTTL)
	}
	for _, tool := range tools {
		if _, err := f.descriptorIndex.RefreshEntry(ctx, f.schemaStore, tool); err != nil {
			return err
		}
	}
	return nil
}

func normalizeToolsForDescriptorIndex(tools []capability.ToolDefinition) []capability.ToolDefinition {
	out := make([]capability.ToolDefinition, len(tools))
	for i, item := range tools {
		if strings.TrimSpace(item.ModelName) == "" {
			if strings.TrimSpace(item.Name) != "" {
				item.ModelName = item.Name
			} else {
				item.ModelName = item.ID
			}
		}
		if len(item.InputSchema) == 0 || !json.Valid(item.InputSchema) {
			item.InputSchema = json.RawMessage(`{"type":"object"}`)
		}
		out[i] = item
	}
	return out
}

func (f *ToolFacade) Counters() *ToolFacadeCounters {
	return f.counters
}

func (f *ToolFacade) ListContextProviders(ctx context.Context, slot string) []capability.ToolDefinition {
	if f == nil || f.toolRegistry == nil {
		return nil
	}
	slot = strings.TrimSpace(slot)
	if slot == "" {
		return nil
	}
	definitions := f.toolRegistry.List(ctx, capability.ToolFilter{Enabled: boolPtr(true), IncludeInternal: true})
	result := make([]capability.ToolDefinition, 0)
	for _, definition := range definitions {
		if !contextProviderProvides(definition, slot) {
			continue
		}
		result = append(result, definition)
	}
	sort.SliceStable(result, func(i, j int) bool {
		leftPriority := ContextProviderPriority(result[i])
		rightPriority := ContextProviderPriority(result[j])
		if leftPriority != rightPriority {
			return leftPriority > rightPriority
		}
		leftSource := ContextProviderSource(result[i])
		rightSource := ContextProviderSource(result[j])
		if leftSource != rightSource {
			return leftSource < rightSource
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func ContextProviderPriority(definition capability.ToolDefinition) int {
	switch value := definition.Metadata[contextProviderPriorityMetadataKey].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case json.Number:
		parsed, _ := value.Int64()
		return int(parsed)
	}
	return 0
}

func ContextProviderSource(definition capability.ToolDefinition) string {
	key := strings.TrimSpace(metadataString(definition.Metadata[contextProviderKeyMetadataKey]))
	switch {
	case definition.ExtensionID != "" && key != "":
		return definition.ExtensionID + ":" + key
	case definition.ExtensionID != "":
		return definition.ExtensionID
	case key != "":
		return key
	default:
		return definition.ID
	}
}

func contextProviderProvides(definition capability.ToolDefinition, slot string) bool {
	switch value := definition.Metadata[contextProviderSlotsMetadataKey].(type) {
	case string:
		return strings.TrimSpace(value) == slot
	case []string:
		for _, candidate := range value {
			if strings.TrimSpace(candidate) == slot {
				return true
			}
		}
	case []any:
		for _, candidate := range value {
			if strings.TrimSpace(metadataString(candidate)) == slot {
				return true
			}
		}
	}
	return false
}

func metadataString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}

func (f *ToolFacade) ListMessageOutputProviders(ctx context.Context) []capability.ToolDefinition {
	if f == nil || f.toolRegistry == nil {
		return nil
	}
	definitions := f.toolRegistry.List(ctx, capability.ToolFilter{Enabled: boolPtr(true), IncludeInternal: true})
	result := make([]capability.ToolDefinition, 0)
	for _, definition := range definitions {
		if !messageOutputProviderEnabled(definition) {
			continue
		}
		result = append(result, definition)
	}
	sort.SliceStable(result, func(i, j int) bool {
		leftPriority := MessageOutputProviderPriority(result[i])
		rightPriority := MessageOutputProviderPriority(result[j])
		if leftPriority != rightPriority {
			return leftPriority > rightPriority
		}
		leftSource := ContextProviderSource(result[i])
		rightSource := ContextProviderSource(result[j])
		if leftSource != rightSource {
			return leftSource < rightSource
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func MessageOutputProviderPriority(definition capability.ToolDefinition) int {
	switch value := definition.Metadata[messageOutputProviderPriority].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	case json.Number:
		parsed, _ := value.Int64()
		return int(parsed)
	}
	return 0
}

func messageOutputProviderEnabled(definition capability.ToolDefinition) bool {
	switch value := definition.Metadata[messageOutputProviderKey].(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(strings.TrimSpace(value), "true")
	}
	return false
}

type MessageOutputProviderResult struct {
	Provider capability.ToolDefinition
	Result   ToolDispatchResult
}

func (f *ToolFacade) ExecuteMessageOutputProviders(ctx context.Context, scope InvocationScope, input json.RawMessage) []MessageOutputProviderResult {
	providers := f.ListMessageOutputProviders(ctx)
	results := make([]MessageOutputProviderResult, 0, len(providers))
	for _, provider := range providers {
		result, found := f.ExecuteTool(
			ctx,
			capability.CapabilityID(provider.ID),
			input,
			scope,
			fmt.Sprintf("message-output-%s-%s", provider.ID, scope.RequestID),
			fmt.Sprintf("message-output:%s:%s", provider.ID, scope.RequestID),
		)
		if !found {
			continue
		}
		results = append(results, MessageOutputProviderResult{Provider: provider, Result: result})
	}
	return results
}

func (f *ToolFacade) SetHookService(svc *hook.Service) {
	f.hookService = svc
}

func (f *ToolFacade) SetAgentSkillCatalog(catalog *agent_skill.AgentSkillCatalog) {
	f.agentSkillCatalog = catalog
}

func (f *ToolFacade) SetAgentSkillRuntime(runtime *AgentSkillRuntime) {
	f.agentSkillRuntime = runtime
}

func (f *ToolFacade) SetRunSkillScriptHandler(handler RunSkillScriptHandler) {
	f.runSkillScriptHandler = handler
}

func (f *ToolFacade) SetSkillResourceHandler(handler SkillResourceHandler) {
	f.skillResourceHandler = handler
}

func (f *ToolFacade) SetAcquisitionBridge(bridge *acquisition.AgentCapabilityBridge) {
	f.acquisitionBridge = bridge
}

func (f *ToolFacade) SetCapabilityResolver(resolver capability.CapabilityResolver) {
	f.capabilityResolver = resolver
}

func (f *ToolFacade) SetCapabilityProviders(registry *capability.ProviderRegistry) {
	f.capabilityProviders = registry
}

func (f *ToolFacade) SetScopeManager(manager scope.ScopeManager) {
	f.scopeManager = manager
}

func (f *ToolFacade) SetRecoveryService(svc *acquisition.RecoveryService) {
	f.recoveryService = svc
}

func (f *ToolFacade) TryRecoverMissingCapability(ctx context.Context, err error, invocation capability.ToolInvocationContext) (*acquisition.AcquisitionResult, error) {
	if f.recoveryService == nil {
		return nil, fmt.Errorf("recovery service not configured")
	}
	return f.recoveryService.RecoverFromError(ctx, err, invocation)
}

func (f *ToolFacade) PrepareAgentSkillPrompt(ctx context.Context, scope InvocationScope, message string) (string, []ActivatedSkill, []string) {
	f.counters.IncPrepareAgentSkillPrompt()
	if f.agentSkillRuntime != nil {
		return f.agentSkillRuntime.PreparePrompt(ctx, scope, message)
	}
	if f.agentSkillCatalog == nil {
		return "", nil, nil
	}
	return f.buildAgentSkillPrompt(ctx, scope, message)
}

func (f *ToolFacade) EndAgentSkillRound(scope InvocationScope) {
	f.counters.IncEndAgentSkillRound()
	if f.agentSkillRuntime != nil {
		f.agentSkillRuntime.EndRound(scope)
	}
}

func (f *ToolFacade) BeforePrompt(ctx context.Context, scope InvocationScope) []ContextContribution {
	f.counters.IncBeforePrompt()
	contributions := make([]ContextContribution, 0, 4)
	if workspaceContribution, ok := workspacePromptContribution(scope); ok {
		contributions = append(contributions, workspaceContribution)
	}
	if f.hookService != nil && f.hookService.Integrator != nil {
		hookCtx := f.buildHookContext(scope)
		payload := f.buildBeforePromptPayload(scope)
		result, blocked, err := f.hookService.Integrator.InvokePromptBeforeAssemble(ctx, payload, hookCtx)
		if err != nil {
			f.counters.IncPipelineFailure("before_prompt_hook")
		}
		if blocked {
			return nil
		}
		contributions = append(contributions, f.parseContextContributions(result)...)
	}
	return contributions
}

func workspacePromptContribution(scope InvocationScope) (ContextContribution, bool) {
	if scope.ExecContext == nil {
		return ContextContribution{}, false
	}
	bindings := append([]coreexec.WorkspaceBinding(nil), scope.ExecContext.WorkspaceBindings...)
	if len(bindings) == 0 && strings.TrimSpace(scope.ExecContext.WorkspaceID) != "" {
		binding := coreexec.WorkspaceBinding{ID: strings.TrimSpace(scope.ExecContext.WorkspaceID), RootURI: "amitia://workspace/@" + strings.TrimSpace(scope.ExecContext.WorkspaceID) + "/"}
		if metadata := scope.ExecContext.Metadata; metadata != nil {
			binding.RootURI = stringMetadata(metadata, "workspaceRootUri", binding.RootURI)
			binding.Name = stringMetadata(metadata, "workspaceName", "")
			binding.Kind = stringMetadata(metadata, "workspaceKind", "")
			binding.DeviceID = stringMetadata(metadata, "workspaceDeviceId", "")
		}
		bindings = append(bindings, binding)
	}
	if len(bindings) == 0 {
		if workingDirectory := invocationWorkingDirectoryFromMetadata(scope.ExecContext.Metadata); workingDirectory != "" {
			return ContextContribution{
				Source:     "conversation_workspace",
				Priority:   95,
				Content:    "The conversation working directory is " + workingDirectory + ". Projects and folders are defaults and organization, not access boundaries. Relative paths use this directory; explicit absolute paths are allowed subject to runtime permission.",
				TokenLimit: 260,
				Metadata: map[string]string{
					"workingDirectory": workingDirectory,
					"workspaceCount":   "0",
				},
			}, true
		}
		return ContextContribution{}, false
	}
	primaryID := strings.TrimSpace(scope.ExecContext.PrimaryWorkspaceID)
	if primaryID == "" {
		primaryID = strings.TrimSpace(scope.ExecContext.WorkspaceID)
	}
	if primaryID == "" {
		primaryID = bindings[0].ID
	}
	parts := make([]string, 0, len(bindings))
	var primary coreexec.WorkspaceBinding
	for _, binding := range bindings {
		if binding.ID == "" {
			continue
		}
		if binding.ID == primaryID {
			primary = binding
		}
		label := "workspaceId=" + binding.ID
		if binding.Name != "" {
			label += ", name=" + binding.Name
		}
		if binding.Kind != "" {
			label += ", kind=" + binding.Kind
		}
		if binding.RootURI != "" {
			label += ", rootUri=" + binding.RootURI
		}
		if binding.ReadOnly {
			label += ", readOnly=true"
		}
		parts = append(parts, label)
	}
	if len(parts) == 0 {
		return ContextContribution{}, false
	}
	if primary.ID == "" {
		primary = bindings[0]
		primaryID = primary.ID
	}
	content := fmt.Sprintf("The current project has %d simultaneously accessible workspaces. Primary workspaceId=%s.", len(parts), primaryID)
	if primary.Name != "" {
		content += " Primary name=" + primary.Name + "."
	}
	if primary.RootURI != "" {
		content += " Primary rootUri=" + primary.RootURI + "."
	}
	content += " Resolve relative paths and default writes against the primary workspace. Other listed project folders are available for context and operations; pass their workspaceId explicitly. Projects and folders are defaults and organization, not access boundaries, so explicit absolute paths requested by the user remain allowed subject to runtime permission."
	content += " Workspaces: " + strings.Join(parts, "; ") + "."
	return ContextContribution{
		Source:     "conversation_workspace",
		Priority:   95,
		Content:    content,
		TokenLimit: 700,
		Metadata: map[string]string{
			"workspaceId":        primaryID,
			"rootUri":            primary.RootURI,
			"name":               primary.Name,
			"kind":               primary.Kind,
			"deviceId":           primary.DeviceID,
			"workspaceCount":     fmt.Sprintf("%d", len(parts)),
			"workspacePrimaryId": primaryID,
		},
	}, true
}

func invocationWorkingDirectoryFromMetadata(metadata map[string]any) string {
	if metadata == nil {
		return ""
	}
	for _, key := range []string{"workingDirectory", "cwd"} {
		if value, ok := metadata[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func stringMetadata(metadata map[string]any, key, fallback string) string {
	if metadata == nil {
		return fallback
	}
	if value, ok := metadata[key].(string); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func (f *ToolFacade) ModelTools(ctx context.Context, scope InvocationScope) ([]tool.Tool, error) {
	f.counters.IncModelTools()
	if f.toolRegistry == nil {
		return nil, nil
	}
	defs := f.toolRegistry.List(ctx, capability.ToolFilter{Enabled: boolPtr(true)})
	return f.modelToolsFromKernelDefs(ctx, scope, defs), nil
}

func (f *ToolFacade) ModelToolsForTask(ctx context.Context, scope InvocationScope, query string, tokenBudget int, limit int) ([]tool.Tool, error) {
	f.counters.IncModelTools()
	if f.toolRegistry == nil {
		return nil, nil
	}
	trimmedQuery := strings.TrimSpace(query)
	visibleCount := f.toolRegistry.CountVisibleEnabled()
	if f.exposureManager != nil && f.agentContext != nil && trimmedQuery != "" && (limit > 0 || tokenBudget > 0 || visibleCount > 64) {
		if limit < 0 || tokenBudget < 0 {
			return nil, fmt.Errorf("%w: limit=%d token budget=%d", agentcontext.ErrAgentContextInvalid, limit, tokenBudget)
		}
		effectiveLimit := limit
		if effectiveLimit <= 0 && visibleCount > 64 {
			effectiveLimit = 12
		}
		effectiveBudget := tokenBudget
		if effectiveBudget == 0 {
			effectiveBudget = capability.DefaultSchemaTokenBudget
		}
		invocation := buildToolInvocationContext(scope, trimmedQuery)
		page, err := f.exposureManager.GetModelToolDetails(ctx, invocation, capability.DetailRequest{Query: trimmedQuery, Limit: effectiveLimit, Budget: effectiveBudget})
		if err != nil {
			return nil, err
		}
		visible := make([]capability.ToolDefinition, 0, len(page.Definitions))
		for index, def := range page.Definitions {
			current, ok := f.toolRegistry.Get(ctx, def.ID)
			if !ok || !reflect.DeepEqual(current, def) {
				return nil, fmt.Errorf("%w: tool %s changed during assembly", capability.ErrDescriptorInvalid, def.ID)
			}
			if !def.Enabled || def.Internal {
				return nil, fmt.Errorf("%w: tool %s is not model-visible", capability.ErrDescriptorInvalid, def.ID)
			}
			def.InputSchema = page.Views[index].InputSchema
			visible = append(visible, def)
		}
		return f.modelToolsFromOrderedKernelDefsWithBudget(ctx, scope, visible, effectiveBudget-page.UsedTokens, tokenBudget > 0), nil
	}
	defs := f.toolRegistry.List(ctx, capability.ToolFilter{Enabled: boolPtr(true)})
	if trimmedQuery != "" {
		filtered := make([]capability.ToolDefinition, 0, len(defs))
		for _, def := range defs {
			if !def.ModelExposure.ExposedByDefault && !definitionMatchesQuery(def, trimmedQuery) {
				continue
			}
			filtered = append(filtered, def)
		}
		return f.modelToolsFromKernelDefs(ctx, scope, filtered), nil
	}
	return f.modelToolsFromKernelDefs(ctx, scope, defs), nil
}

func (f *ToolFacade) ModelToolByName(ctx context.Context, scope InvocationScope, modelName string) (tool.Tool, bool) {
	if f == nil || f.toolRegistry == nil {
		return tool.Tool{}, false
	}
	def, ok := f.toolRegistry.GetByModelName(ctx, modelName)
	if !ok {
		return tool.Tool{}, false
	}
	tools := buildModelToolsFromDefinitions([]capability.ToolDefinition{def}, scope)
	if len(tools) == 0 {
		return tool.Tool{}, false
	}
	return tools[0], true
}

func (f *ToolFacade) DiscoverCapabilitiesForModel(ctx context.Context, execCtx tool.ToolExecutionContext, args map[string]interface{}) (map[string]interface{}, error) {
	if f == nil || f.agentContext == nil {
		return nil, fmt.Errorf("%w: agent context builder unavailable", agentcontext.ErrAgentContextInvalid)
	}
	query, _ := args["query"].(string)
	limit := capabilityDiscoverIntArg(args["limit"], 8)
	if limit < 1 || limit > capability.MaxDetailTopK {
		limit = capability.DefaultDetailTopK
	}
	candidateBudget := capabilityDiscoverIntArg(args["candidateBudget"], 64)
	if candidateBudget < 64 {
		candidateBudget = 64
	}
	if candidateBudget > 1024 {
		candidateBudget = 1024
	}
	tokenBudget := capabilityDiscoverIntArg(args["tokenBudget"], capability.DefaultSchemaTokenBudget)
	if tokenBudget <= 0 {
		tokenBudget = capability.DefaultSchemaTokenBudget
	}
	cursor, _ := args["cursor"].(string)
	scope := InvocationScope{
		SpaceID:        execCtx.SpaceID,
		CharacterID:    execCtx.CharacterID,
		ConversationID: execCtx.ConversationID,
		DeviceID:       f.localDeviceID.String(),
		RequestID:      execCtx.RequestID,
		ToolCallID:     execCtx.ToolCallID,
		Channel:        execCtx.Channel,
		PermissionMode: execCtx.PermissionMode,
	}
	built, err := f.DiscoverAgentContext(ctx, scope, query, tokenBudget, limit, candidateBudget, cursor)
	if err != nil {
		return nil, err
	}
	toolsOut := make([]map[string]interface{}, 0, len(built.Tools))
	for _, item := range built.Tools {
		var parsedSchema interface{}
		if len(item.InputSchema) > 0 && json.Unmarshal(item.InputSchema, &parsedSchema) == nil {
			toolsOut = append(toolsOut, map[string]interface{}{
				"name":         item.Name,
				"description":  item.Description,
				"capabilityId": item.CapabilityID,
				"inputSchema":  parsedSchema,
			})
		} else {
			toolsOut = append(toolsOut, map[string]interface{}{
				"name":         item.Name,
				"description":  item.Description,
				"capabilityId": item.CapabilityID,
			})
		}
	}
	strategyVersion := ""
	if f.rankingPolicy != nil {
		strategyVersion = f.rankingPolicy.Version()
	}
	return map[string]interface{}{
		"query":           strings.TrimSpace(query),
		"tools":           toolsOut,
		"hasMore":         built.HasMore,
		"nextCursor":      built.Cursor,
		"usedTokens":      built.Tokens,
		"budget":          tokenBudget,
		"candidateBudget": candidateBudget,
		"strategy":        strategyVersion,
	}, nil
}

func capabilityDiscoverIntArg(raw interface{}, fallback int) int {
	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		if parsed, err := v.Int64(); err == nil {
			return int(parsed)
		}
	}
	return fallback
}

func definitionMatchesQuery(def capability.ToolDefinition, query string) bool {
	lowered := strings.ToLower(strings.TrimSpace(query))
	if lowered == "" {
		return false
	}
	for _, cat := range def.ModelExposure.Categories {
		token := strings.ToLower(strings.TrimSpace(cat))
		if token != "" && strings.Contains(lowered, token) {
			return true
		}
	}
	for _, field := range []string{def.ModelName, def.Name} {
		token := strings.ToLower(strings.TrimSpace(field))
		if token != "" && strings.Contains(lowered, token) {
			return true
		}
	}
	return false
}

func (f *ToolFacade) BuildAgentContext(ctx context.Context, scope InvocationScope, query string, tokenBudget int, limit int, detail bool) (agentcontext.AgentContext, error) {
	if f == nil || f.agentContext == nil {
		return agentcontext.AgentContext{}, fmt.Errorf("%w: agent context builder unavailable", agentcontext.ErrAgentContextInvalid)
	}
	return f.agentContext.Build(ctx, agentcontext.AgentContextRequest{
		Session:     buildToolInvocationContext(scope, strings.TrimSpace(query)),
		Query:       strings.TrimSpace(query),
		Limit:       limit,
		TokenBudget: tokenBudget,
		Detail:      detail,
	})
}

func (f *ToolFacade) DiscoverAgentContext(ctx context.Context, scope InvocationScope, query string, tokenBudget, limit, candidateBudget int, cursor string) (agentcontext.AgentContext, error) {
	if f == nil || f.agentContext == nil {
		return agentcontext.AgentContext{}, fmt.Errorf("%w: agent context builder unavailable", agentcontext.ErrAgentContextInvalid)
	}
	return f.agentContext.Build(ctx, agentcontext.AgentContextRequest{
		Session: buildToolInvocationContext(scope, strings.TrimSpace(query)), Query: strings.TrimSpace(query),
		TokenBudget: tokenBudget, Limit: limit, Detail: true, CandidateBudget: candidateBudget, Cursor: cursor,
	})
}

type facadeToolExecutor struct {
	facade *ToolFacade
}

func (e facadeToolExecutor) Execute(ctx context.Context, toolDef capability.ToolDefinition, invocation capability.ToolInvocationContext, input json.RawMessage) capability.UnifiedToolResult {
	if e.facade == nil || e.facade.executionKernel == nil {
		return capability.UnifiedToolResult{
			InvocationID: invocation.InvocationID,
			Status:       capability.ToolResultStatusFailed,
			Error: &capability.ToolError{
				Code:    capability.ErrorCodeRuntimeUnavailable,
				Message: "canonical execution kernel unavailable",
			},
		}
	}
	return e.facade.executionKernel.Execute(ctx, execution.ToolExecutionRequest{
		ToolID:     capability.CapabilityID(toolDef.ID),
		Invocation: invocation,
		Input:      input,
	})
}

func (f *ToolFacade) AsToolExecutor() capability.ToolExecutor {
	return capability.NewDefaultToolExecutor(facadeToolExecutor{facade: f}, f.toolRegistry)
}

func buildToolInvocationContext(scope InvocationScope, userMessage string) capability.ToolInvocationContext {
	invocation := capability.NewToolInvocationContext(capability.ToolInvocationOptions{
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		UserMessage:    userMessage,
		Channel:        scope.Channel,
		SessionID:      scope.SessionID,
		ExecContext:    scope.ExecContext,
	})
	if scope.DeviceID != "" {
		invocation.ExecutionTarget.DeviceID = runtimeidentity.DeviceID(scope.DeviceID)
	}
	return invocation
}

func (f *ToolFacade) modelToolsFromKernelDefs(ctx context.Context, scope InvocationScope, defs []capability.ToolDefinition) []tool.Tool {
	sort.SliceStable(defs, func(i, j int) bool {
		if defs[i].ModelExposure.Priority != defs[j].ModelExposure.Priority {
			return defs[i].ModelExposure.Priority > defs[j].ModelExposure.Priority
		}
		return defs[i].ID < defs[j].ID
	})
	return f.modelToolsFromOrderedKernelDefs(ctx, scope, defs)
}

func (f *ToolFacade) modelToolsFromOrderedKernelDefs(ctx context.Context, scope InvocationScope, defs []capability.ToolDefinition) []tool.Tool {
	return f.modelToolsFromOrderedKernelDefsWithBudget(ctx, scope, defs, 0, false)
}

func estimateExtraToolTokens(item tool.Tool) int {
	raw, err := json.Marshal(item.Function.Parameters)
	if err != nil {
		return (len(item.Function.Name) + len(item.Function.Description)) / 4
	}
	return (len(item.Function.Name)+len(item.Function.Description)+len(raw)+3)/4
}

func (f *ToolFacade) modelToolsFromOrderedKernelDefsWithBudget(ctx context.Context, scope InvocationScope, defs []capability.ToolDefinition, remainingBudget int, enforceBudget bool) []tool.Tool {
	tools := buildModelToolsFromDefinitions(defs, scope)
	appendIfBudgetAllows := func(extra ...tool.Tool) {
		for _, item := range extra {
			if enforceBudget {
				cost := estimateExtraToolTokens(item)
				if remainingBudget < cost {
					continue
				}
				remainingBudget -= cost
			}
			tools = append(tools, item)
		}
	}
	if f.agentSkillRuntime != nil {
		names, namesErr := f.resolveVisibleSkillNames(ctx, scope)
		if namesErr == nil && len(names) > 0 {
			appendIfBudgetAllows(buildActivateSkillTool(names))
		}
	}
	if f.agentSkillRuntime != nil || f.acquisitionBridge != nil {
		appendIfBudgetAllows(buildUsePackageTool())
	}
	if f.runSkillScriptHandler != nil {
		scriptNames, scriptErr := f.resolveScriptCapableSkillNames(ctx, scope)
		if scriptErr == nil && len(scriptNames) > 0 {
			appendIfBudgetAllows(buildRunSkillScriptTool(scriptNames))
		}
	}
	if f.skillResourceHandler != nil {
		resourceNames, resourceErr := f.resolveResourceCapableSkillNames(ctx, scope)
		if resourceErr == nil && len(resourceNames) > 0 {
			appendIfBudgetAllows(buildListSkillResourcesTool(), buildReadSkillResourceTool(), buildMaterializeSkillResourceTool())
		}
	}
	return tools
}

type ResolvedToolReference struct {
	ID              capability.CapabilityID
	ModelName       string
	ExtensionID     string
	ModuleID        string
	RuntimeType     capability.RuntimeType
	RuntimeID       string
	AllowBackground bool
	ToolVersion     string
	Generation      int64
}

func (f *ToolFacade) ResolveModelTool(modelName string) (ResolvedToolReference, error) {
	if f.toolRegistry == nil {
		return ResolvedToolReference{}, fmt.Errorf("tool registry not configured")
	}
	def, ok := f.toolRegistry.GetByModelName(context.Background(), modelName)
	if !ok {
		return ResolvedToolReference{}, fmt.Errorf("tool not found: %s", modelName)
	}
	return ResolvedToolReference{
		ID:              capability.CapabilityID(def.ID),
		ModelName:       def.ModelName,
		ExtensionID:     def.ExtensionID,
		ModuleID:        def.ModuleID,
		RuntimeType:     def.Runtime.RuntimeType,
		RuntimeID:       def.Runtime.RuntimeID,
		AllowBackground: def.ExecutionPolicy.AllowBackground,
		ToolVersion:     def.Version,
		Generation:      0,
	}, nil
}

func (f *ToolFacade) IsModelToolParallelSafe(ctx context.Context, modelName string, scope InvocationScope) bool {
	if f == nil || f.toolRegistry == nil {
		return false
	}
	def, ok := f.toolRegistry.GetByModelName(ctx, modelName)
	if !ok {
		return false
	}
	if def.ExecutionPolicy.MaxConcurrency == 1 || !def.Idempotent {
		return false
	}
	switch def.SideEffect {
	case capability.SideEffectNone, capability.SideEffectReadOnly:
		return true
	default:
		return false
	}
}

func (f *ToolFacade) ExecuteTool(ctx context.Context, toolID capability.CapabilityID, input json.RawMessage, scope InvocationScope, externalCallID string, idempotencyKey string) (ToolDispatchResult, bool) {
	f.counters.IncExecuteModelTool()
	if f.toolRegistry == nil {
		return ToolDispatchResult{Status: "FAILED", VisibleText: "tool registry not configured", Error: &ToolDispatchError{Code: "TOOL_REGISTRY_UNAVAILABLE"}}, false
	}
	def, ok := f.toolRegistry.Get(ctx, string(toolID))
	if !ok {
		return ToolDispatchResult{Status: "FAILED", VisibleText: fmt.Sprintf("tool %s not found in kernel registry", toolID), Error: &ToolDispatchError{Code: "TOOL_NOT_FOUND", Message: string(toolID)}}, false
	}
	if !workflowToolAllowedForSpace(def, scope.SpaceID) {
		return ToolDispatchResult{Status: "FAILED", VisibleText: "workflow tool is not available for this Space", Error: &ToolDispatchError{Code: "TOOL_NOT_FOUND", Message: string(toolID)}}, false
	}
	if f.acquisitionBridge != nil {
		switch def.ID {
		case capability.BuildToolID(capability.ToolSourceAcquisition, "capability", "find"):
			return f.executeModelToolSpecial(ctx, acquisition.FindCapabilitiesToolID, input, scope)
		case capability.BuildToolID(capability.ToolSourceAcquisition, "capability", "acquire"):
			return f.executeModelToolSpecial(ctx, acquisition.AcquireCapabilityToolID, input, scope)
		}
	}
	f.counters.IncPipelineExecution()
	return f.executeResolvedTool(ctx, def, input, scope, externalCallID, idempotencyKey), true
}

func (f *ToolFacade) ExecuteModelTool(ctx context.Context, modelName string, input json.RawMessage, scope InvocationScope, idempotencyKey string) (ToolDispatchResult, bool) {
	f.counters.IncExecuteModelTool()
	if result, handled := f.executeModelToolSpecial(ctx, modelName, input, scope); handled {
		return result, true
	}
	if f.toolRegistry == nil {
		return ToolDispatchResult{Status: "FAILED", VisibleText: "tool registry not configured", Error: &ToolDispatchError{Code: "TOOL_REGISTRY_UNAVAILABLE"}}, false
	}
	def, ok := f.toolRegistry.GetByModelName(ctx, modelName)
	if !ok && strings.Contains(modelName, ".") {
		def, ok = f.toolRegistry.GetByModelName(ctx, strings.ReplaceAll(modelName, ".", "_"))
	}
	if !ok {
		return ToolDispatchResult{Status: "FAILED", VisibleText: fmt.Sprintf("tool %s not found in kernel registry", modelName), Error: &ToolDispatchError{Code: "TOOL_NOT_FOUND", Message: modelName}}, false
	}
	if !workflowToolAllowedForSpace(def, scope.SpaceID) {
		return ToolDispatchResult{Status: "FAILED", VisibleText: fmt.Sprintf("tool %s not found in kernel registry", modelName), Error: &ToolDispatchError{Code: "TOOL_NOT_FOUND", Message: modelName}}, false
	}
	f.counters.IncPipelineExecution()
	return f.executeResolvedTool(ctx, def, input, scope, scope.ToolCallID, idempotencyKey), true
}

func (f *ToolFacade) executeModelToolSpecial(ctx context.Context, modelName string, input json.RawMessage, scope InvocationScope) (ToolDispatchResult, bool) {
	if modelName == ActivateSkillToolName && f.agentSkillRuntime != nil {
		result, _ := f.handleActivateSkill(ctx, input, scope)
		return result, true
	}
	if modelName == UsePackageToolName && (f.agentSkillRuntime != nil || f.acquisitionBridge != nil) {
		result, _ := f.handleUsePackage(ctx, input, scope)
		return result, true
	}
	if modelName == RunSkillScriptToolName && f.runSkillScriptHandler != nil {
		result, _ := f.handleRunSkillScript(ctx, input, scope)
		return result, true
	}
	if modelName == ListSkillResourcesToolName && f.skillResourceHandler != nil {
		result, _ := f.handleListSkillResources(ctx, input, scope)
		return result, true
	}
	if modelName == ReadSkillResourceToolName && f.skillResourceHandler != nil {
		result, _ := f.handleReadSkillResource(ctx, input, scope)
		return result, true
	}
	if modelName == MaterializeSkillResourceToolName && f.skillResourceHandler != nil {
		result, _ := f.handleMaterializeSkillResource(ctx, input, scope)
		return result, true
	}
	if modelName == acquisition.FindCapabilitiesToolID && f.acquisitionBridge != nil {
		result, _ := f.handleFindCapability(ctx, input, scope)
		return result, true
	}
	if modelName == acquisition.AcquireCapabilityToolID && f.acquisitionBridge != nil {
		result, _ := f.handleAcquireCapability(ctx, input, scope)
		return result, true
	}
	return ToolDispatchResult{}, false
}

func (f *ToolFacade) AfterReply(scope InvocationScope, reply ReplyView) bool {
	return f.AfterReplyContext(context.Background(), scope, reply)
}

func (f *ToolFacade) AfterReplyContext(ctx context.Context, scope InvocationScope, reply ReplyView) bool {
	f.counters.IncAfterReply()
	if f.hookService != nil && f.hookService.Integrator != nil {
		hookCtx := f.buildHookContext(scope)
		payload := f.buildAfterReplyPayload(reply)
		_, blocked, err := f.hookService.Integrator.InvokePromptAfterAssemble(ctx, payload, hookCtx)
		if err != nil {
			f.counters.IncPipelineFailure("after_reply_hook")
		}
		return !blocked
	}
	return false
}

func (f *ToolFacade) handleFindCapability(ctx context.Context, input json.RawMessage, scope InvocationScope) (ToolDispatchResult, error) {
	var req acquisition.FindCapabilitiesInput
	if err := json.Unmarshal(input, &req); err != nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: fmt.Sprintf("invalid find_capability input: %v", err),
			Error:       &ToolDispatchError{Code: "INVALID_INPUT", Message: err.Error()},
		}, err
	}
	output, err := f.acquisitionBridge.FindCapabilities(ctx, req, scope.SpaceID)
	if err != nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: fmt.Sprintf("find_capability failed: %v", err),
			Error:       &ToolDispatchError{Code: "FIND_CAPABILITY_FAILED", Message: err.Error()},
		}, err
	}
	resultJSON, _ := json.Marshal(output)
	return ToolDispatchResult{
		Status:      "SUCCESS",
		Output:      resultJSON,
		VisibleText: fmt.Sprintf("Found %d candidate(s) for capability %s", output.TotalFound, req.CapabilityID),
	}, nil
}

func (f *ToolFacade) handleAcquireCapability(ctx context.Context, input json.RawMessage, scope InvocationScope) (ToolDispatchResult, error) {
	var req acquisition.AcquireInput
	if err := json.Unmarshal(input, &req); err != nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: fmt.Sprintf("invalid acquire_capability input: %v", err),
			Error:       &ToolDispatchError{Code: "INVALID_INPUT", Message: err.Error()},
		}, err
	}
	output, err := f.acquisitionBridge.AcquireCapability(ctx, req, scope.SpaceID, scope.ExecContext)
	if err != nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: fmt.Sprintf("acquire_capability failed: %v", err),
			Error:       &ToolDispatchError{Code: "ACQUIRE_CAPABILITY_FAILED", Message: err.Error()},
		}, err
	}
	resultJSON, _ := json.Marshal(output)
	visibleText := fmt.Sprintf("Capability acquisition state: %s", output.State)
	if output.Success {
		visibleText = fmt.Sprintf("Capability %s acquired successfully", output.CapabilityID)
	}
	return ToolDispatchResult{
		Status:      "SUCCESS",
		Output:      resultJSON,
		VisibleText: visibleText,
	}, nil
}

func (f *ToolFacade) buildHookContext(scope InvocationScope) hook.HookContextSnapshot {
	deviceID := strings.TrimSpace(scope.DeviceID)
	runtimeID := strings.TrimSpace(scope.RuntimeID)
	if scope.ExecContext != nil && scope.ExecContext.RuntimeTarget != nil {
		if deviceID == "" {
			deviceID = string(scope.ExecContext.RuntimeTarget.DeviceID)
		}
		if runtimeID == "" {
			runtimeID = string(scope.ExecContext.RuntimeTarget.RuntimeID)
		}
	}
	var charID *string
	if scope.CharacterID != "" {
		c := scope.CharacterID
		charID = &c
	}
	var convID *string
	if scope.ConversationID != "" {
		c := scope.ConversationID
		convID = &c
	}
	return hook.HookContextSnapshot{
		TraceID:        scope.TraceID,
		OperationID:    scope.RequestID,
		InvocationID:   scope.ToolCallID,
		SpaceID:        strings.TrimSpace(scope.SpaceID),
		DeviceID:       deviceID,
		RuntimeID:      runtimeID,
		PrincipalType:  strings.TrimSpace(scope.PrincipalType),
		CharacterID:    charID,
		ConversationID: convID,
		Platform:       scope.Channel,
		Timestamp:      time.Now().UTC(),
		Depth:          0,
	}
}

func (f *ToolFacade) buildBeforePromptPayload(scope InvocationScope) json.RawMessage {
	payload := map[string]interface{}{
		"sections": map[string]interface{}{},
		"context": map[string]interface{}{
			"spaceId":        scope.SpaceID,
			"characterId":    scope.CharacterID,
			"conversationId": scope.ConversationID,
			"channel":        scope.Channel,
			"sessionId":      scope.SessionID,
			"message":        scope.Message,
			"source":         scope.Source,
			"internal":       scope.IsInternal,
		},
	}
	b, _ := json.Marshal(payload)
	return b
}

func (f *ToolFacade) buildAfterReplyPayload(reply ReplyView) json.RawMessage {
	payload := map[string]interface{}{
		"response": map[string]interface{}{
			"content":      reply.Content,
			"finishReason": "stop",
		},
	}
	b, _ := json.Marshal(payload)
	return b
}

func (f *ToolFacade) parseContextContributions(result json.RawMessage) []ContextContribution {
	if len(result) == 0 {
		return nil
	}
	var parsed struct {
		Decision string                 `json:"decision"`
		Patch    []map[string]any       `json:"patch"`
		Sections map[string]interface{} `json:"sections"`
	}
	if err := json.Unmarshal(result, &parsed); err != nil {
		return nil
	}
	contributions := make([]ContextContribution, 0)
	if parsed.Sections != nil {
		if extCtx, ok := parsed.Sections["extension_context"].(map[string]interface{}); ok {
			for source, val := range extCtx {
				if content, ok := val.(string); ok {
					contributions = append(contributions, ContextContribution{
						Source:  source,
						Content: content,
					})
				} else if obj, ok := val.(map[string]interface{}); ok {
					if content, ok := obj["content"].(string); ok {
						priority := 0
						if p, ok := obj["priority"].(float64); ok {
							priority = int(p)
						}
						contributions = append(contributions, ContextContribution{
							Source:   source,
							Content:  content,
							Priority: priority,
						})
					}
				}
			}
		}
	}
	return contributions
}

func buildModelToolsFromDefinitions(defs []capability.ToolDefinition, scope InvocationScope) []tool.Tool {
	tools := make([]tool.Tool, 0, len(defs))
	for _, def := range defs {
		if !def.Enabled || def.Internal {
			continue
		}
		if !workflowToolAllowedForSpace(def, scope.SpaceID) {
			continue
		}
		if def.ModelName == "" {
			continue
		}
		params, err := tool.ParseParametersSchema(def.InputSchema)
		if err != nil {
			applog.Warn("model tool schema skipped", applog.Fields{
				"tool_id":    def.ID,
				"model_name": def.ModelName,
				"error":      err.Error(),
			})
			continue
		}
		tools = append(tools, tool.Tool{
			Type: "function",
			Function: tool.Function{
				Name:        def.ModelName,
				Description: def.Description,
				Parameters:  params,
			},
		})
	}
	return tools
}

type resolvedExecution struct {
	target              capability.InvocationExecutionTarget
	missingCapability   capability.CapabilityID
	resolutionCode      string
	resolutionDetail    string
	resolverUnavailable bool
}

func (f *ToolFacade) SetCapabilityService(svc *capability.CapabilityService) {
	if svc != nil {
		f.capabilityResolver = svc
	}
}

func (f *ToolFacade) SetLocalDeviceID(deviceID runtimeidentity.DeviceID) {
	if f != nil {
		f.localDeviceID = deviceID
	}
}

func (f *ToolFacade) SetGameHostExecutionGuard(guard GameHostExecutionGuard) {
	if f != nil {
		f.gameHostGuard = guard
	}
}

// WorkbenchOriginDeviceID reports the device that owns locally executed
// browser tools. It is set from the runtime identity, never from an LLM
// supplied argument. A missing identity must not be replaced by a guess.
func (f *ToolFacade) WorkbenchOriginDeviceID() string {
	if f == nil {
		return ""
	}
	return f.localDeviceID.String()
}

func (f *ToolFacade) resolveExecutionTarget(ctx context.Context, def capability.ToolDefinition, scope InvocationScope) resolvedExecution {
	owned := false
	if scope.ExecContext != nil {
		owned, _ = scope.ExecContext.Metadata["ownedDeviceTarget"].(bool)
	}
	if !owned && def.Runtime.RuntimeType == capability.RuntimeTypeGameHost {
		return resolvedExecution{}
	}
	if !owned && strings.TrimSpace(string(def.CapabilityID)) == "" && def.Runtime.RuntimeType != "" {
		return resolvedExecution{}
	}
	if f.capabilityResolver == nil {
		return resolvedExecution{resolverUnavailable: true}
	}
	capID := def.CapabilityID
	if capID == "" {
		capID = capability.CapabilityID(def.ID)
	}
	if def.CapabilityID == "" && def.Runtime.RuntimeType == capability.RuntimeTypeBuiltin {
		return resolvedExecution{}
	}
	targetDeviceID := runtimeidentity.DeviceID("")
	if scope.ExecContext != nil && scope.ExecContext.RuntimeTarget != nil {
		targetDeviceID = scope.ExecContext.RuntimeTarget.DeviceID
	}
	workspaceTarget := def.Runtime.RuntimeType == capability.RuntimeTypeWorkspace
	if workspaceTarget {
		if workspaceDeviceID := workspaceExecutionContextDeviceID(scope.ExecContext); workspaceDeviceID != "" {
			targetDeviceID = runtimeidentity.DeviceID(workspaceDeviceID)
		}
	}
	targetIsLocal := targetDeviceID != "" && f.localDeviceID != "" && targetDeviceID == f.localDeviceID
	req := capability.CapabilityResolutionRequest{
		SpaceID:            runtimeidentity.SpaceID(scope.SpaceID),
		CapabilityID:       capID,
		ExtensionID:        def.ExtensionID,
		ModuleID:           def.ModuleID,
		AllowCore:          true,
		AllowDevice:        true,
		PreferredPlacement: capability.ProviderPlacementCore,
	}
	if workspaceTarget && targetDeviceID != "" && !targetIsLocal {
		req.ModuleID = ""
	}
	if owned {
		placement, _ := def.Runtime.Metadata["modulePlacement"].(string)
		device := placement == "device"
		if placement == "" {
			switch def.Runtime.RuntimeType {
			case capability.RuntimeTypeAndroid_Native, capability.RuntimeTypeAndroidLinux, capability.RuntimeTypeIOS_Native, capability.RuntimeTypeDesktop_Extension, capability.RuntimeTypeWorkspace, capability.RuntimeTypeBrowser, capability.RuntimeTypeGameHost, capability.RuntimeTypePluginJS:
				device = true
			}
		}
		gameHostDeviceID := ""
		if def.Runtime.RuntimeType == capability.RuntimeTypeGameHost && scope.ExecContext.Metadata != nil {
			gameHostDeviceID, _ = scope.ExecContext.Metadata["gameHostDeviceId"].(string)
			gameHostDeviceID = strings.TrimSpace(gameHostDeviceID)
		}
		if gameHostDeviceID != "" {
			req.RequiredPlacement = capability.ProviderPlacementDevice
			req.PreferredPlacement = capability.ProviderPlacementDevice
			req.RequiredDeviceID = runtimeidentity.DeviceID(gameHostDeviceID)
			req.PreferredDeviceID = runtimeidentity.DeviceID(gameHostDeviceID)
			req.AllowCore = false
		} else if device {
			if scope.ExecContext.RuntimeTarget == nil || scope.ExecContext.RuntimeTarget.DeviceID == "" {
				return resolvedExecution{missingCapability: capID, resolutionCode: "CAPABILITY_DEVICE_TARGET_REQUIRED", resolutionDetail: "设备能力缺少明确的目标设备"}
			}
			if targetIsLocal {
				if def.Runtime.RuntimeType == capability.RuntimeTypeJavaScript || def.Runtime.RuntimeType == capability.RuntimeTypePluginJS {
					req.RequiredPlacement = capability.ProviderPlacementDevice
					req.PreferredPlacement = capability.ProviderPlacementDevice
					req.RequiredDeviceID = scope.ExecContext.RuntimeTarget.DeviceID
					req.PreferredDeviceID = scope.ExecContext.RuntimeTarget.DeviceID
					req.AllowCore = false
				} else {
					req.RequiredPlacement = capability.ProviderPlacementCore
					req.PreferredPlacement = capability.ProviderPlacementCore
					req.RequiredDeviceID = ""
					req.PreferredDeviceID = ""
					req.AllowDevice = false
				}
			} else {
				req.RequiredPlacement = capability.ProviderPlacementDevice
				req.PreferredPlacement = capability.ProviderPlacementDevice
				req.RequiredDeviceID = targetDeviceID
				req.PreferredDeviceID = targetDeviceID
				req.AllowCore = false
			}
		} else if placement == "cloud" {
			req.RequiredPlacement = capability.ProviderPlacementCore
			req.AllowDevice = false
		}
	}
	if def.RoutingMode == capability.RoutingModeProviderRequired || def.RoutingMode == capability.RoutingModeProviderPreferred {
		if def.ProviderID != "" {
			req.PreferredProviderID = capability.ProviderID(def.ProviderID)
		}
	}
	result, err := f.capabilityResolver.Resolve(req)
	if err != nil || !result.HasResult() {
		if !owned && (def.Runtime.RuntimeType == capability.RuntimeTypeJavaScript || def.Runtime.RuntimeType == capability.RuntimeTypePluginJS) {
			return resolvedExecution{}
		}
		code := "CAPABILITY_NO_AVAILABLE_PROVIDER"
		for _, reason := range result.ReasonCodes {
			if reason == string(capability.ResolutionFailureCapabilityNotRegistered) {
				code = "CAPABILITY_NOT_REGISTERED"
				break
			}
		}
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		if detail == "" && len(result.ReasonCodes) > 0 {
			detail = "capability resolution reasons: " + strings.Join(result.ReasonCodes, ", ")
		}
		if detail == "" {
			detail = fmt.Sprintf("capability %s has no executable provider", capID)
		}
		return resolvedExecution{missingCapability: capID, resolutionCode: code, resolutionDetail: detail}
	}
	if owned && ((req.RequiredPlacement != "" && result.ExecutionTarget.Placement != string(req.RequiredPlacement)) || (req.RequiredDeviceID != "" && result.ExecutionTarget.DeviceID != req.RequiredDeviceID) || (result.ExecutionTarget.SpaceID != "" && result.ExecutionTarget.SpaceID != req.SpaceID)) {
		return resolvedExecution{missingCapability: capID, resolutionCode: "CAPABILITY_TARGET_MISMATCH", resolutionDetail: "能力提供者与本次授权的设备或空间不一致"}
	}
	return resolvedExecution{target: result.ExecutionTarget}
}

func workspaceExecutionContextDeviceID(execCtx *coreexec.ExecutionContext) string {
	if execCtx == nil {
		return ""
	}
	primaryID := strings.TrimSpace(execCtx.PrimaryWorkspaceID)
	if primaryID == "" {
		primaryID = strings.TrimSpace(execCtx.WorkspaceID)
	}
	if len(execCtx.WorkspaceBindings) > 0 {
		binding := execCtx.WorkspaceBindings[0]
		for _, candidate := range execCtx.WorkspaceBindings {
			if primaryID != "" && candidate.ID == primaryID {
				binding = candidate
				break
			}
		}
		if deviceID := strings.TrimSpace(binding.DeviceID); deviceID != "" {
			return deviceID
		}
	}
	if execCtx.Metadata != nil {
		if deviceID, ok := execCtx.Metadata["workspaceDeviceId"].(string); ok {
			return strings.TrimSpace(deviceID)
		}
	}
	return ""
}

func (f *ToolFacade) executeResolvedTool(ctx context.Context, def capability.ToolDefinition, input json.RawMessage, scope InvocationScope, externalCallID string, idempotencyKey string) ToolDispatchResult {
	if f.executionKernel == nil {
		return ToolDispatchResult{Status: "FAILED", VisibleText: "execution kernel not configured", Error: &ToolDispatchError{Code: "EXECUTION_KERNEL_UNAVAILABLE"}}
	}
	ctx = withInvocationOriginActor(ctx, scope)
	isBackground := def.Runtime.RuntimeType == capability.RuntimeTypeTask && def.ExecutionPolicy.AllowBackground
	resolved := f.resolveExecutionTarget(ctx, def, scope)
	if err := f.authorizeGameHostExecution(ctx, def, scope, resolved); err != nil {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: err.Error(),
			Error: &ToolDispatchError{
				Code:    "GAME_MODE_EXECUTION_DENIED",
				Message: err.Error(),
			},
		}
	}
	if resolved.resolverUnavailable {
		return ToolDispatchResult{
			Status:      "FAILED",
			VisibleText: "capability resolver unavailable",
			Error: &ToolDispatchError{
				Code:    "CAPABILITY_RESOLVER_UNAVAILABLE",
				Message: string(def.ID),
			},
		}
	}

	if resolved.missingCapability != "" {
		if f.recoveryService != nil {
			metadata := map[string]any{
				"capabilityId": string(resolved.missingCapability),
			}
			invocation := capability.NewToolInvocationContext(capability.ToolInvocationOptions{
				ExternalCallID: externalCallID,
				SpaceID:        scope.SpaceID,
				CharacterID:    scope.CharacterID,
				ConversationID: scope.ConversationID,
				UserMessage:    scope.Message,
				Channel:        scope.Channel,
				SessionID:      scope.SessionID,
				ExtensionID:    def.ExtensionID,
				ModuleID:       def.ModuleID,
				Source:         capability.InvocationSourceModel,
				IdempotencyKey: idempotencyKey,
				TraceID:        scope.TraceID,
				OperationID:    scope.RequestID,
				IsBackground:   isBackground,
				ExecContext:    scope.ExecContext,
				Metadata:       metadata,
			})
			resolutionFailure := capability.ResolutionFailureCapabilityNotRegistered
			recoveryResult, recoverErr := f.recoveryService.RecoverFromResolution(ctx, resolutionFailure, invocation)
			if recoverErr != nil {
				if errors.Is(recoverErr, acquisition.ErrApprovalRequired) && recoveryResult != nil {
					payload, _ := json.Marshal(recoveryResult)
					return ToolDispatchResult{
						Status:      "WAITING_APPROVAL",
						Output:      payload,
						VisibleText: fmt.Sprintf("approval required to acquire capability %s", resolved.missingCapability),
						Error: &ToolDispatchError{
							Code:      "CAPABILITY_APPROVAL_REQUIRED",
							Message:   string(resolved.missingCapability),
							Detail:    recoveryResult.ResumeToken,
							Retryable: true,
						},
					}
				}
				return ToolDispatchResult{
					Status:      "FAILED",
					VisibleText: fmt.Sprintf("capability recovery failed: %s", recoverErr),
					Error: &ToolDispatchError{
						Code:    "CAPABILITY_RECOVERY_FAILED",
						Message: string(resolved.missingCapability),
						Detail:  recoverErr.Error(),
					},
				}
			}
			resolved = f.resolveExecutionTarget(ctx, def, scope)
		}

		if resolved.resolverUnavailable {
			return ToolDispatchResult{
				Status:      "FAILED",
				VisibleText: "capability resolver unavailable",
				Error:       &ToolDispatchError{Code: "CAPABILITY_RESOLVER_UNAVAILABLE", Message: string(def.ID)},
			}
		}
		if resolved.missingCapability != "" {
			return ToolDispatchResult{
				Status: "FAILED",
				Error: &ToolDispatchError{
					Code:    resolved.resolutionCode,
					Message: string(resolved.missingCapability),
					Detail:  resolved.resolutionDetail,
				},
				VisibleText: resolved.resolutionDetail,
			}
		}
	}

	metadata := map[string]any{
		"execution_mode":               "capability_resolved",
		tool.MetadataKeyPermissionMode: scope.PermissionMode,
	}
	approvalMode := capabilityApprovalMode(scope.PermissionMode)
	invocation := capability.NewToolInvocationContext(capability.ToolInvocationOptions{
		ExternalCallID:  externalCallID,
		SpaceID:         scope.SpaceID,
		CharacterID:     scope.CharacterID,
		ConversationID:  scope.ConversationID,
		UserMessage:     scope.Message,
		Channel:         scope.Channel,
		SessionID:       scope.SessionID,
		ExtensionID:     def.ExtensionID,
		ModuleID:        def.ModuleID,
		Source:          capability.InvocationSourceModel,
		ApprovalMode:    approvalMode,
		IdempotencyKey:  idempotencyKey,
		TraceID:         scope.TraceID,
		OperationID:     scope.RequestID,
		IsBackground:    isBackground,
		ExecContext:     scope.ExecContext,
		ExecutionTarget: resolved.target,
		Metadata:        metadata,
	})
	execToolID := capability.CapabilityID(def.ID)
	req := execution.ToolExecutionRequest{
		ToolID:     execToolID,
		Input:      input,
		Invocation: invocation,
	}
	result := f.executionKernel.Execute(ctx, req)
	return unifiedResultToDispatch(result)
}

func (f *ToolFacade) authorizeGameHostExecution(ctx context.Context, def capability.ToolDefinition, scope InvocationScope, resolved resolvedExecution) error {
	if f == nil || f.gameHostGuard == nil || def.Runtime.RuntimeType != capability.RuntimeTypeGameHost || scope.IsInternal {
		return nil
	}
	targetDeviceID := strings.TrimSpace(resolved.target.DeviceID.String())
	if targetDeviceID == "" {
		targetDeviceID = strings.TrimSpace(scope.DeviceID)
	}
	if targetDeviceID == "" {
		targetDeviceID = f.localDeviceID.String()
	}
	if targetDeviceID == "" {
		return errors.New("game host execution target device is missing")
	}
	if err := f.gameHostGuard.AuthorizeGameHostExecution(ctx, scope.SpaceID, targetDeviceID, string(def.ID)); err != nil {
		return fmt.Errorf("game host tool %s rejected by game mode authority: %w", def.ID, err)
	}
	return nil
}

func withInvocationOriginActor(ctx context.Context, scope InvocationScope) context.Context {
	if actor, ok := auth.FromContext(ctx); ok && actor != nil {
		return ctx
	}
	if scope.ExecContext == nil || scope.ExecContext.Metadata == nil {
		return ctx
	}
	metadata := scope.ExecContext.Metadata
	principalType, _ := metadata[coreexec.MetadataOriginPrincipalType].(string)
	deviceID, _ := metadata[coreexec.MetadataOriginDeviceID].(string)
	runtimeID, _ := metadata[coreexec.MetadataOriginRuntimeID].(string)
	sessionID, _ := metadata[coreexec.MetadataOriginSessionID].(string)
	runtimeSessionID, _ := metadata[coreexec.MetadataOriginRuntimeSessionID].(string)
	if strings.TrimSpace(principalType) == "" || strings.TrimSpace(deviceID) == "" ||
		(strings.TrimSpace(sessionID) == "" && strings.TrimSpace(runtimeSessionID) == "") {
		return ctx
	}
	actor := &auth.ActorContext{
		PrincipalType:    auth.PrincipalType(principalType),
		SpaceID:          runtimeidentity.SpaceID(scope.SpaceID),
		DeviceID:         runtimeidentity.DeviceID(deviceID),
		RuntimeID:        runtimeidentity.RuntimeID(runtimeID),
		SessionID:        sessionID,
		RuntimeSessionID: runtimeidentity.RuntimeSessionID(runtimeSessionID),
	}
	return auth.WithActor(ctx, actor)
}

func (f *ToolFacade) ExecuteModelToolStream(ctx context.Context, modelName string, input json.RawMessage, scope InvocationScope, idempotencyKey string, sink capability.ToolStreamSink) (ToolDispatchResult, bool, error) {
	if sink == nil {
		return ToolDispatchResult{Status: "FAILED", VisibleText: "stream sink is required", Error: &ToolDispatchError{Code: "STREAM_SINK_REQUIRED"}}, false, fmt.Errorf("stream sink is nil")
	}
	if result, handled := f.executeModelToolSpecial(ctx, modelName, input, scope); handled {
		return result, true, nil
	}
	if f.toolRegistry == nil {
		return ToolDispatchResult{Status: "FAILED", VisibleText: "tool registry not configured", Error: &ToolDispatchError{Code: "TOOL_REGISTRY_UNAVAILABLE"}}, false, nil
	}

	def, ok := f.toolRegistry.GetByModelName(ctx, modelName)
	if !ok && strings.Contains(modelName, ".") {
		def, ok = f.toolRegistry.GetByModelName(ctx, strings.ReplaceAll(modelName, ".", "_"))
	}
	if !ok {
		def, ok = f.toolRegistry.Get(ctx, modelName)
	}
	if !ok || !workflowToolAllowedForSpace(def, scope.SpaceID) {
		return ToolDispatchResult{Status: "FAILED", VisibleText: fmt.Sprintf("tool %s not found in kernel registry", modelName), Error: &ToolDispatchError{Code: "TOOL_NOT_FOUND", Message: modelName}}, false, nil
	}

	var kernelInterface interface{} = f.executionKernel
	streamingKernel, ok := kernelInterface.(execution.StreamingExecutionSecurityKernel)
	if !ok {
		result := f.executeResolvedTool(ctx, def, input, scope, scope.ToolCallID, idempotencyKey)
		return result, false, nil
	}

	isBackground := def.Runtime.RuntimeType == capability.RuntimeTypeTask && def.ExecutionPolicy.AllowBackground
	resolved := f.resolveExecutionTarget(ctx, def, scope)
	if resolved.resolverUnavailable {
		return ToolDispatchResult{Status: "FAILED", VisibleText: "capability resolver unavailable", Error: &ToolDispatchError{Code: "CAPABILITY_RESOLVER_UNAVAILABLE", Message: string(def.ID)}}, true, nil
	}
	if resolved.missingCapability != "" {
		return ToolDispatchResult{Status: "FAILED", VisibleText: resolved.resolutionDetail, Error: &ToolDispatchError{Code: resolved.resolutionCode, Message: string(resolved.missingCapability), Detail: resolved.resolutionDetail}}, true, nil
	}
	streamMetadata := map[string]any{
		"execution_mode":               "capability_resolved",
		tool.MetadataKeyPermissionMode: scope.PermissionMode,
	}
	approvalMode := capabilityApprovalMode(scope.PermissionMode)
	invocation := capability.NewToolInvocationContext(capability.ToolInvocationOptions{
		ExternalCallID:  scope.ToolCallID,
		SpaceID:         scope.SpaceID,
		CharacterID:     scope.CharacterID,
		ConversationID:  scope.ConversationID,
		UserMessage:     scope.Message,
		Channel:         scope.Channel,
		SessionID:       scope.SessionID,
		ExtensionID:     def.ExtensionID,
		ModuleID:        def.ModuleID,
		Source:          capability.InvocationSourceModel,
		ApprovalMode:    approvalMode,
		IdempotencyKey:  idempotencyKey,
		TraceID:         scope.TraceID,
		OperationID:     scope.RequestID,
		IsBackground:    isBackground,
		ExecContext:     scope.ExecContext,
		ExecutionTarget: resolved.target,
		Metadata:        streamMetadata,
	})
	execToolID := capability.CapabilityID(def.ID)
	req := execution.ToolExecutionRequest{
		ToolID:     execToolID,
		Input:      input,
		Invocation: invocation,
	}

	f.counters.IncPipelineExecution()
	result, err := streamingKernel.ExecuteStream(ctx, req, sink)
	dispatchResult := unifiedResultToDispatch(result)
	return dispatchResult, true, err
}

func capabilityApprovalMode(mode string) capability.ApprovalMode {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case string(capability.ApprovalModeAuto):
		return capability.ApprovalModeAuto
	case string(capability.ApprovalModeSession):
		return capability.ApprovalModeSession
	case string(capability.ApprovalModeFullControl):
		return capability.ApprovalModeFullControl
	case string(capability.ApprovalModeManual):
		return capability.ApprovalModeManual
	}
	switch agentpermission.Normalize(mode) {
	case agentpermission.FullAccess:
		return capability.ApprovalModeFullControl
	default:
		return capability.ApprovalModeManual
	}
}

func unifiedResultToDispatch(result capability.UnifiedToolResult) ToolDispatchResult {
	dispatch := ToolDispatchResult{
		RunID:      result.InvocationID,
		Status:     string(result.Status),
		Output:     result.Structured,
		DurationMS: result.DurationMS,
	}
	if len(result.Content) > 0 {
		text := ""
		for _, c := range result.Content {
			if c.Type == capability.ToolContentText && c.Text != "" {
				if text == "" {
					text = c.Text
				} else {
					text += "\n" + c.Text
				}
			}
		}
		dispatch.VisibleText = text
	}
	if result.Error != nil {
		detail := fmt.Sprintf("category=%s domainCode=%s details=%+v", result.Error.Category, result.Error.DomainCode, result.Error.Details)
		if result.Error.Cause != nil {
			detail += " cause=" + result.Error.Cause.Error()
		}
		dispatch.Error = &ToolDispatchError{
			Code:      result.Error.Code,
			Message:   result.Error.Message,
			Detail:    detail,
			Retryable: result.Error.Retryable,
		}
	}
	return dispatch
}

func ToolDispatchResultFromUnified(result capability.UnifiedToolResult) ToolDispatchResult {
	return unifiedResultToDispatch(result)
}

func boolPtr(v bool) *bool {
	return &v
}

func (f *ToolFacade) CancelInvocation(ctx context.Context, invocationID string) execution.CancellationResult {
	reason := capability.ToolCancellationReason{
		Code: capability.CancellationReasonUserRequested,
	}
	var kernelInterface interface{} = f.executionKernel
	if cancellable, ok := kernelInterface.(execution.CancellableExecutionSecurityKernel); ok {
		return cancellable.CancelInvocation(ctx, invocationID, reason)
	}
	return execution.CancellationResult{Requested: false, TargetInvocationID: invocationID}
}

func (f *ToolFacade) CancelModelTool(ctx context.Context, scope InvocationScope, toolCallID string) execution.CancellationResult {
	reason := capability.ToolCancellationReason{
		Code: capability.CancellationReasonUserRequested,
	}
	var kernelInterface interface{} = f.executionKernel
	if cancellable, ok := kernelInterface.(execution.CancellableExecutionSecurityKernel); ok {
		externalScope := capability.CancellationExternalScope{
			SpaceID:        scope.SpaceID,
			CharacterID:    scope.CharacterID,
			ConversationID: scope.ConversationID,
			SessionID:      scope.SessionID,
		}
		return cancellable.CancelExternalCall(ctx, externalScope, toolCallID, reason)
	}
	return execution.CancellationResult{Requested: false}
}
