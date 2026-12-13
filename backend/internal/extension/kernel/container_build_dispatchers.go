package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/u-ai/backend/internal/agent/tool"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/kernel/workflow"
	"github.com/u-ai/backend/internal/imageintelligence"
	"github.com/u-ai/backend/internal/uiagent"
	"github.com/u-ai/backend/internal/uiagent/preview"
	"github.com/u-ai/backend/internal/uiagent/preview/adapters"
	"github.com/u-ai/backend/internal/uiagent/schema"
	"github.com/u-ai/backend/internal/uiagent/source"
	"github.com/u-ai/backend/internal/workspace"
	"strings"
)

func (s *kernelBuildState) buildDispatchersToolsAndResume() error {
	b := s.builder
	ctx := s.ctx
	db := s.db
	toolRegistry := s.toolRegistry
	adapterRegistry := s.adapterRegistry
	jsFactory := s.jsFactory
	wasmFactory := s.wasmFactory
	wasmModuleMgr := s.wasmModuleMgr
	supervisor := s.supervisor
	taskRuntimeService := s.taskRuntimeService
	workflowRegistry := s.workflowRegistry
	workflowExecutor := s.workflowExecutor
	eventBridge := s.eventBridge
	permBroker := s.permBroker
	capabilityProviderRegistry := s.capabilityProviderRegistry
	capabilityService := s.capabilityService
	sessionService := s.sessionService
	defRepo := s.defRepo
	instRepo := s.instRepo
	providerInstanceReconciler := s.providerInstanceReconciler
	executionKernel := s.executionKernel
	scopeManager := s.scopeManager
	acquisitionService := s.acquisitionService
	builtinHandlerRegistry := s.builtinHandlerRegistry

	agentAdminTools := newAgentAdminToolService(b.agentAdminController, workflowRegistry, workflowExecutor, toolRegistry)
	builtinUtilityTools := NewBuiltinUtilityService(BuiltinUtilityDeps{
		Workspace:    b.workspaceService,
		Artifact:     b.artifactService,
		Browser:      b.browserProvider,
		Android:      b.androidNativeProvider,
		AndroidLinux: b.androidLinuxProvider,
	})

	builtinDispatcher := func(ctx context.Context, handlerName string, input json.RawMessage, invocation capability.ToolInvocationContext) (capability.BuiltinDispatchResult, error) {
		if handler, ok := builtinHandlerRegistry.Resolve(handlerName, invocation.ExtensionID, invocation.ModuleID); ok {
			result := handler.Execute(ctx, invocation, input)
			if len(result.Structured) > 0 {
				return capability.BuiltinDispatchResult{Output: result.Structured, Status: result.Status, Error: result.Error}, nil
			}
			parts := make([]string, 0, len(result.Content))
			for _, content := range result.Content {
				if strings.TrimSpace(content.Text) != "" {
					parts = append(parts, content.Text)
				}
			}
			if len(parts) > 0 {
				payload, err := json.Marshal(strings.Join(parts, "\n"))
				return capability.BuiltinDispatchResult{Output: payload, Status: result.Status, Error: result.Error}, err
			}
			return capability.BuiltinDispatchResult{Output: json.RawMessage(`{}`), Status: result.Status, Error: result.Error}, nil
		}
		if agentAdminTools.CanHandle(handlerName) {
			output, err := agentAdminTools.Dispatch(ctx, handlerName, input, invocation)
			return capability.BuiltinDispatchResult{Output: output, Status: capability.ToolResultStatusSuccess}, err
		}
		if builtinUtilityTools.CanHandle(handlerName) {
			output, err := builtinUtilityTools.Dispatch(ctx, handlerName, input, invocation)
			return capability.BuiltinDispatchResult{Output: output, Status: capability.ToolResultStatusSuccess}, err
		}
		execCtx := builtinToolExecutionContext(ctx, invocation)
		if mode, ok := invocation.Metadata[tool.MetadataKeyPermissionMode].(string); ok {
			execCtx.PermissionMode = mode
		}
		result, ok := tool.ExecuteWithContextAndCancel(ctx, execCtx, handlerName, string(input))
		if !ok && !tool.HasHandler(handlerName) {
			return capability.BuiltinDispatchResult{}, fmt.Errorf("builtin handler %s not found: %s", handlerName, result.Content)
		}
		return builtinCallResult(result)
	}

	var imageIntelligenceHandler *imageintelligence.ToolHandler
	if b.visionSvc != nil || b.imagegenSvc != nil {
		imgIntFactory := imageintelligence.NewImageIntelligenceFactory(b.visionSvc, b.imagegenSvc, b.imageProviderRegistry, b.resourceResolver, b.artifactService)
		imgIntFacade := imgIntFactory.Build()
		imageIntelligenceHandler = imageintelligence.NewToolHandler(imgIntFacade)
	}

	internalDispatcher := func(ctx context.Context, handlerName string, input json.RawMessage, invocation capability.ToolInvocationContext) (json.RawMessage, error) {
		if imageIntelligenceHandler == nil {
			return nil, fmt.Errorf("image intelligence not configured")
		}
		return imageIntelligenceHandler.Dispatch(ctx, handlerName, input, imageintelligence.ToolScope{OwnerSpaceID: invocation.SpaceID})
	}

	mediaCaller := makeMediaCallFunc(b.mediaService)
	mediaHealth := makeMediaHealthFunc(b.mediaService)
	workspaceCaller := makeWorkspaceCallFunc(b.workspaceService)
	workspaceHealth := makeWorkspaceHealthFunc(b.workspaceService)

	var deviceRuntimePort capability.DeviceRuntimeInvocationPort
	if b.meshHub != nil && sessionService != nil {
		meshPorts := &capability.MeshRuntimePorts{
			Hub:                b.meshHub,
			SessionLookup:      sessionService,
			PendingInvocations: b.pendingInvocationManager,
		}
		deviceRuntimePort = capability.NewMeshDeviceRuntimeInvocationPort(meshPorts)
	}

	if err := RegisterProductionAdapters(adapterRegistry, AdapterRegistrationDeps{
		JSGlobalFactory:   jsFactory,
		WASMFactory:       wasmFactory,
		WASMModuleMgr:     wasmModuleMgr,
		Supervisor:        supervisor,
		TaskService:       taskRuntimeService,
		WorkflowCaller:    makeWorkflowCallFunc(workflowExecutor),
		WorkflowCancel:    makeWorkflowCancelFunc(workflowExecutor),
		BuiltinDispatcher: builtinDispatcher,
		BuiltinHandlerVerifier: func(name string) bool {
			return builtinHandlerRegistry.HasName(name) || tool.HasHandler(name) || agentAdminTools.CanHandle(name) || builtinUtilityTools.CanHandle(name)
		},
		AndroidLinuxProvider:  b.androidLinuxProvider,
		AndroidNativeProvider: b.androidNativeProvider,
		InternalDispatcher:    internalDispatcher,
		MediaCaller:           mediaCaller,
		MediaHealth:           mediaHealth,
		WorkspaceCaller:       workspaceCaller,
		WorkspaceHealth:       workspaceHealth,
		BrowserCaller:         makeBrowserCallFunc(b.browserProvider),
		BrowserHealth:         makeBrowserHealthFunc(b.browserProvider),
		DeviceRuntimePort:     deviceRuntimePort,
		BackgroundRemoval:     s.bgRegistry,
		ChannelStore:          b.channelStore,
	}); err != nil {
		return fmt.Errorf("kernel: register production adapters: %w", err)
	}

	if err := registerIOSToolsIfPresent(toolRegistry, b.iosNativeProvider); err != nil {
		return fmt.Errorf("kernel: register ios native tools: %w", err)
	}
	if err := registerAndroidNativeToolsIfPresent(ctx, toolRegistry, capabilityProviderRegistry, b.androidNativeProvider); err != nil {
		return fmt.Errorf("kernel: register android native tools: %w", err)
	}
	if taskRuntimeService != nil && b.taskOwnershipBinding != nil {
		bridge := &sourceTaskHostBridge{pipeline: executionKernel, tools: toolRegistry, events: eventBridge, owner: b.taskOwnershipBinding, providers: capabilityProviderRegistry}
		var publish func(context.Context, *task_runtime.TaskRun, *task_runtime.TaskDefinition, string, task_runtime.TaskHostNativeCall) (json.RawMessage, error)
		if eventBridge != nil {
			publish = bridge.publish
		}
		if err := taskRuntimeService.BindNativeHost(b.taskOwnershipBinding, bridge, task_runtime.NewSourceTaskHostPermissionGuard(permBroker, bridge.toolRequirements), publish, bridge.eventContracts); err != nil {
			return fmt.Errorf("kernel: bind scoped task native host: %w", err)
		}
	}
	if err := registerAndroidUIAgentTool(ctx, toolRegistry); err != nil {
		return fmt.Errorf("kernel: register android ui agent tool: %w", err)
	}
	if err := registerBrowserAgentTool(ctx, toolRegistry, b.browserProvider); err != nil {
		return fmt.Errorf("kernel: register browser agent tool: %w", err)
	}
	if err := registerAgentAdminTools(ctx, toolRegistry, agentAdminTools); err != nil {
		return fmt.Errorf("kernel: register agent admin tools: %w", err)
	}
	if err := registerBuiltinMemorySandboxTools(ctx, toolRegistry); err != nil {
		return fmt.Errorf("kernel: register builtin memory/sandbox tools: %w", err)
	}
	if err := RegisterBuiltinUtilityTools(ctx, toolRegistry, builtinUtilityTools); err != nil {
		return fmt.Errorf("kernel: register builtin utility tools: %w", err)
	}
	if err := builtin.RegisterUIAgentAppearanceTool(ctx, toolRegistry); err != nil {
		return fmt.Errorf("kernel: register ui appearance tool: %w", err)
	}
	if err := builtin.RegisterUIAgentNavigationTool(ctx, toolRegistry); err != nil {
		return fmt.Errorf("kernel: register ui navigation tool: %w", err)
	}
	if err := builtin.RegisterRSIControlTools(ctx, toolRegistry); err != nil {
		return fmt.Errorf("kernel: register rsi control tools: %w", err)
	}
	if err := builtin.RegisterCapabilityDiscoverTool(ctx, toolRegistry); err != nil {
		return fmt.Errorf("kernel: register capability discover tool: %w", err)
	}
	builtin.SetCapabilityDiscoveryRunner(s.toolFacade)
	if err := reconcileEnabledBuiltinProviderInstances(ctx, defRepo, instRepo, providerInstanceReconciler); err != nil {
		return fmt.Errorf("kernel: reconcile enabled builtin provider instances: %w", err)
	}
	registerWorkflowStepHandlers(workflowExecutor, executionKernel, adapterRegistry, NewWorkflowExecutionRouter(capabilityService, toolRegistry, taskRuntimeService, sessionService))

	if b.host != nil && b.androidLinuxProvider != nil {
		if err := registerTerminalTools(b.host, b.androidLinuxProvider, toolRegistry); err != nil {
			return err
		}
	}

	// Restore user workflow tools only after core/native/acquisition tools have
	// claimed their stable model names. User-defined aliases must never rename
	// a built-in tool merely because they were restored earlier at startup.
	for _, definition := range workflowRegistry.List(workflow.WorkflowFilter{}) {
		if err := SyncUserWorkflowAgentTool(ctx, toolRegistry, definition); err != nil {
			return fmt.Errorf("kernel: restore user workflow agent tool %s: %w", definition.ID, err)
		}
	}
	if err := ensureCoreToolScopeBindings(ctx, toolRegistry, scopeManager); err != nil {
		return fmt.Errorf("kernel: ensure core tool scope bindings: %w", err)
	}

	builtin.SetUIAgentInspector(source.NewSourceInspectorWithWorkspace(b.workspaceService))
	preciseEditingSvc := workspace.NewDefaultPreciseEditingService(b.workspaceService)
	builtin.SetUIAgentPreciseService(preciseEditingSvc)
	var llmSchemaCall schema.LLMSchemaCallFunc
	if b.workshopModelGenerator != nil {
		llmSchemaCall = func(_ interface{}, promptJSON []byte) ([]byte, error) {
			raw, _, _, err := b.workshopModelGenerator.GenerateWorkshopJSON(context.Background(), "You are a SchemaUI generator. Return valid SchemaUIDocument JSON.", string(promptJSON))
			if err != nil {
				return nil, err
			}
			return []byte(raw), nil
		}
	}
	schemaGenerator := schema.NewAISchemaGenerator(schema.DefaultCatalog, llmSchemaCall)
	builtin.SetUIAgentAISchemaGenerator(schemaGenerator)
	previewSessionMgr := preview.NewSessionManager()
	previewValidator := schema.NewSchemaValidator(schema.DefaultCatalog)

	flutterAnalyzer := adapters.NewFlutterAnalyzer(b.workspaceService)
	webAnalyzer := adapters.NewWebAnalyzer(b.workspaceService)
	realDiagnosticRunner := adapters.NewRealDiagnosticRunner(flutterAnalyzer, webAnalyzer)

	previewObserver := preview.NewObserver(previewSessionMgr, previewValidator, preview.WithDiagnosticRunner(realDiagnosticRunner))
	patchGenerator := preview.NewDefaultPatchGeneratorWithCatalog(previewValidator, schema.DefaultCatalog)
	patchApplier := preview.NewDefaultApplierWithCatalog(previewSessionMgr, schema.DefaultCatalog)
	previewRefiner := preview.NewAutoRefinerWithPatch(previewSessionMgr, previewObserver, patchGenerator, patchApplier)
	builtin.SetUIAgentPreviewManager(previewSessionMgr)
	builtin.SetUIAgentObserver(previewObserver)
	builtin.SetUIAgentRefiner(previewRefiner)
	builtin.SetUIAgentDiagnosticRunner(realDiagnosticRunner)
	uiAgentExecutor := uiagent.NewUIExecutor(
		uiagent.WithPolicy(uiagent.DefaultPolicy()),
		uiagent.WithSchemaGenerator(schemaGenerator),
		uiagent.WithSourceEditor(source.NewSourceEditor(preciseEditingSvc)),
		uiagent.WithPreviewManager(previewSessionMgr),
		uiagent.WithObserver(previewObserver),
		uiagent.WithAutoRefiner(previewRefiner),
	)
	builtin.SetUIAgentExecutor(uiAgentExecutor)

	resumeRepo := coreexec.NewSQLiteResumeRepository(db)
	if err := resumeRepo.InitTable(ctx); err != nil {
		return fmt.Errorf("kernel: init execution_resumes table: %w", err)
	}
	execService := coreexec.NewExecutionServiceWithRepository(resumeRepo)
	execService.RegisterResumeHandler(NewUISourceResumeHandler())
	execService.RegisterResumeHandler(NewUISchemaResumeHandler())
	execService.RegisterResumeHandler(NewApprovalResumeHandler())
	execService.RegisterResumeHandler(NewCapabilityAcquisitionResumeHandler(acquisitionService))
	if err := execService.LoadPendingResumes(ctx); err != nil {
		return fmt.Errorf("kernel: load pending resumes: %w", err)
	}

	acquisitionService.SetExecution(acquisition.NewExecutionPort(execService))
	acquisitionService.SetResumeRepo(resumeRepo)

	s.agentAdminTools = agentAdminTools
	s.builtinUtilityTools = builtinUtilityTools
	s.builtinDispatcher = builtinDispatcher
	s.imageIntelligenceHandler = imageIntelligenceHandler
	s.internalDispatcher = internalDispatcher
	s.mediaCaller = mediaCaller
	s.mediaHealth = mediaHealth
	s.workspaceCaller = workspaceCaller
	s.workspaceHealth = workspaceHealth
	s.deviceRuntimePort = deviceRuntimePort
	s.preciseEditingSvc = preciseEditingSvc
	s.llmSchemaCall = llmSchemaCall
	s.schemaGenerator = schemaGenerator
	s.previewSessionMgr = previewSessionMgr
	s.previewValidator = previewValidator
	s.flutterAnalyzer = flutterAnalyzer
	s.webAnalyzer = webAnalyzer
	s.realDiagnosticRunner = realDiagnosticRunner
	s.previewObserver = previewObserver
	s.patchGenerator = patchGenerator
	s.patchApplier = patchApplier
	s.previewRefiner = previewRefiner
	s.uiAgentExecutor = uiAgentExecutor
	s.resumeRepo = resumeRepo
	s.execService = execService
	return nil
}

func builtinToolExecutionContext(ctx context.Context, invocation capability.ToolInvocationContext) tool.ToolExecutionContext {
	return tool.ToolExecutionContext{
		Context:        ctx,
		ConversationID: invocation.ConversationID,
		CharacterID:    invocation.CharacterID,
		UserMessage:    invocation.UserMessage,
		SpaceID:        invocation.SpaceID,
		Path:           "kernel.builtin",
		RequestID:      invocation.OperationID,
		CorrelationID:  invocation.CorrelationID,
		CausationID:    invocation.CausationID,
		ToolCallID:     invocation.InvocationID,
		IdempotencyKey: invocation.IdempotencyKey,
	}
}

func builtinCallResult(result tool.ToolCallResult) (capability.BuiltinDispatchResult, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return capability.BuiltinDispatchResult{}, err
	}
	dispatch := capability.BuiltinDispatchResult{Output: encoded}
	switch result.Status {
	case tool.ToolStatusSuccess:
		if result.ErrorCode == "" {
			dispatch.Status = capability.ToolResultStatusSuccess
			return dispatch, nil
		}
		dispatch.Status = capability.ToolResultStatusFailed
	case tool.ToolStatusFailed:
		dispatch.Status = capability.ToolResultStatusFailed
	case tool.ToolStatusCancelled:
		dispatch.Status = capability.ToolResultStatusCancelled
	case tool.ToolStatusUnknown, tool.ToolStatusPartialSuccess:
		dispatch.Status = capability.ToolResultStatusUnknown
	default:
		dispatch.Status = capability.ToolResultStatusUnknown
	}
	code := result.ErrorCode
	if code == "" {
		code = capability.ErrorCodeInvalidResult
	}
	dispatch.Error = &capability.ToolError{Code: code, Message: string(encoded), Retryable: false, UserVisible: true}
	return dispatch, nil
}
