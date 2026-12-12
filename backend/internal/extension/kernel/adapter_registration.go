package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/kernel/wasm_runtime"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
)

type AdapterRegistrationDeps struct {
	JSGlobalFactory        *javascript_main.RuntimeFactory
	WASMFactory            *wasm_runtime.WASMRuntimeFactory
	WASMModuleMgr          *wasm_runtime.ModuleManager
	Supervisor             runtime_supervisor.Supervisor
	TaskService            *task_runtime.TaskRuntimeService
	MCPCaller              capability.MCPCallFunc
	MCPHealth              capability.MCPHealthFunc
	WorkflowCaller         capability.WorkflowCallFunc
	WorkflowCancel         capability.WorkflowCancelFunc
	BuiltinDispatcher      capability.DispatchFunc
	DesktopProvider        capability.DesktopProvider
	AndroidLinuxProvider   interface{}
	AndroidNativeProvider  capability.AndroidProvider
	BrowserCaller          capability.BrowserCallFunc
	BrowserHealth          capability.BrowserHealthFunc
	InternalDispatcher     capability.InternalCallFunc
	MediaCaller            capability.MediaCallFunc
	MediaHealth            capability.MediaHealthFunc
	WorkspaceCaller        capability.WorkspaceCallFunc
	WorkspaceHealth        capability.WorkspaceHealthFunc
	DeviceRuntimePort      capability.DeviceRuntimeInvocationPort
	BackgroundRemoval      backgroundremoval.Registry
	ChannelStore           capability.ChannelStore
	BuiltinHandlerVerifier capability.HandlerVerifier
}

func RegisterProductionAdapters(registry *capability.RuntimeAdapterRegistry, deps AdapterRegistrationDeps) error {
	if registry == nil {
		return fmt.Errorf("adapter registry is nil")
	}
	if deps.BuiltinDispatcher == nil {
		return fmt.Errorf("builtin dispatcher must not be nil (no noop allowed)")
	}
	if deps.JSGlobalFactory == nil {
		return fmt.Errorf("javascript runtime factory must not be nil")
	}
	if deps.WASMFactory == nil {
		return fmt.Errorf("wasm runtime factory must not be nil")
	}
	if deps.WASMModuleMgr == nil {
		return fmt.Errorf("wasm module manager must not be nil")
	}
	if deps.Supervisor == nil {
		return fmt.Errorf("runtime supervisor must not be nil")
	}
	if deps.WorkflowCaller == nil {
		return fmt.Errorf("workflow caller must not be nil (no noop allowed)")
	}

	builtinAdapter := capability.NewBuiltinRuntimeAdapter(deps.BuiltinDispatcher)
	if deps.BuiltinHandlerVerifier != nil {
		builtinAdapter.SetHandlerVerifier(deps.BuiltinHandlerVerifier)
	}
	registry.Register(capability.RuntimeTypeBuiltin, builtinAdapter)

	jsAdapter := capability.NewJavaScriptRuntimeAdapter(
		makeJSCallFunc(deps.JSGlobalFactory, deps.Supervisor),
		makeJSHealthFunc(deps.JSGlobalFactory),
	)
	registry.Register(capability.RuntimeTypeJavaScript, jsAdapter)
	registry.Register(capability.RuntimeTypePluginJS, jsAdapter)

	wasmAdapter := capability.NewWASMRuntimeAdapter(
		makeWASMCallFunc(deps.WASMFactory, deps.WASMModuleMgr),
		makeWASMHealthFunc(deps.WASMModuleMgr),
	)
	registry.Register(capability.RuntimeTypeWASM, wasmAdapter)

	tsAdapter := capability.NewTrustedServiceRuntimeAdapter(
		makeTrustedServiceCallFunc(deps.Supervisor),
		makeTrustedServiceHealthFunc(deps.Supervisor),
	)
	registry.Register(capability.RuntimeTypeTrustedService, tsAdapter)
	registry.Register(capability.RuntimeTypePluginService, tsAdapter)

	if deps.TaskService != nil {
		taskAdapter := capability.NewTaskRuntimeAdapter(
			makeTaskEnqueueFunc(deps.TaskService),
			makeTaskStatusFunc(deps.TaskService),
		)
		registry.Register(capability.RuntimeTypeTask, taskAdapter)
	}

	if deps.MCPCaller != nil {
		mcpAdapter := capability.NewMCPRuntimeAdapter(deps.MCPCaller, deps.MCPHealth)
		registry.Register(capability.RuntimeTypeMCP, mcpAdapter)
	}

	wfAdapter := capability.NewWorkflowRuntimeAdapter(deps.WorkflowCaller, deps.WorkflowCancel)
	registry.Register(capability.RuntimeTypeWorkflow, wfAdapter)

	if deps.DesktopProvider != nil {
		desktopAdapter := capability.NewDesktopRuntimeAdapter(deps.DesktopProvider)
		registry.Register(capability.RuntimeTypeDesktop_Extension, desktopAdapter)
	}

	if deps.AndroidLinuxProvider != nil {
		registerAndroidLinuxAdapter(registry, deps.AndroidLinuxProvider)
	}

	if deps.AndroidNativeProvider != nil {
		registry.Register(
			capability.RuntimeTypeAndroid_Native,
			capability.NewAndroidRuntimeAdapter(deps.AndroidNativeProvider),
		)
	}

	if deps.BrowserCaller != nil {
		browserAdapter := capability.NewBrowserRuntimeAdapter(deps.BrowserCaller, deps.BrowserHealth)
		registry.Register(capability.RuntimeTypeBrowser, browserAdapter)
	}

	if deps.InternalDispatcher != nil {
		internalAdapter := capability.NewInternalRuntimeAdapter(deps.InternalDispatcher)
		registry.Register(capability.RuntimeTypeInternal, internalAdapter)
	}

	if deps.MediaCaller != nil {
		mediaAdapter := capability.NewMediaRuntimeAdapter(deps.MediaCaller, deps.MediaHealth)
		registry.Register(capability.RuntimeTypeMedia, mediaAdapter)
	}

	if deps.WorkspaceCaller != nil {
		workspaceAdapter := capability.NewWorkspaceRuntimeAdapter(deps.WorkspaceCaller, deps.WorkspaceHealth)
		registry.Register(capability.RuntimeTypeWorkspace, workspaceAdapter)
	}

	if deps.DeviceRuntimePort != nil {
		deviceAdapter := capability.NewDeviceRuntimeAdapter(deps.DeviceRuntimePort)
		registry.RegisterDeviceAdapter(deviceAdapter)
	}

	if deps.BackgroundRemoval != nil {
		bgAdapter := capability.NewBackgroundRemovalRuntimeAdapter(
			makeBackgroundRemovalCallFunc(deps.BackgroundRemoval),
			makeBackgroundRemovalHealthFunc(deps.BackgroundRemoval),
		)
		registry.Register(capability.RuntimeTypeBackgroundRemoval, bgAdapter)
	}

	if deps.ChannelStore != nil {
		channelAdapter := capability.NewChannelRuntimeAdapter(
			makeChannelCallFunc(deps.ChannelStore),
			makeChannelHealthFunc(deps.ChannelStore),
		)
		registry.Register(capability.RuntimeTypeChannel, channelAdapter)
	}

	return nil
}

func makeBackgroundRemovalCallFunc(reg backgroundremoval.Registry) capability.BackgroundRemovalCallFunc {
	return func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
		var req struct {
			Image    []byte `json:"image"`
			Width    int    `json:"width"`
			Height   int    `json:"height"`
			Mode     string `json:"mode"`
			Provider string `json:"provider"`
		}
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("invalid background removal input: %w", err)
		}

		bgPolicy := backgroundremoval.BackgroundPolicyConfig{
			ProviderName: req.Provider,
			Mode:         backgroundremoval.BackgroundMode(req.Mode),
		}
		inputDesc := backgroundremoval.ImageDescriptor{
			Width:  req.Width,
			Height: req.Height,
			MIME:   "image/png",
			Pixels: int64(req.Width) * int64(req.Height),
		}

		resolved, err := reg.Resolve(bgPolicy, inputDesc)
		if err != nil {
			return nil, fmt.Errorf("background removal resolve failed: %w", err)
		}
		if resolved.Provider == nil {
			return nil, fmt.Errorf("no background removal provider available")
		}

		v2, ok := resolved.Provider.(backgroundremoval.BackgroundRemovalProviderV2)
		if !ok {
			v1, ok := resolved.Provider.(backgroundremoval.BackgroundRemovalProvider)
			if !ok {
				return nil, fmt.Errorf("background removal provider does not support V1 or V2 API")
			}
			input := backgroundremoval.ImageInput{
				Image:  decodeNRGBA(req.Image, req.Width, req.Height),
				Width:  req.Width,
				Height: req.Height,
				Mode:   backgroundremoval.BackgroundMode(req.Mode),
			}
			output, err := v1.RemoveBackground(ctx, input)
			if err != nil {
				return nil, fmt.Errorf("background removal failed (v1): %w", err)
			}
			v1Output := struct {
				Image        []byte  `json:"image"`
				Mask         []byte  `json:"mask"`
				Width        int     `json:"width"`
				Height       int     `json:"height"`
				Provider     string  `json:"provider"`
				Degraded     bool    `json:"degraded"`
				RemovedRatio float64 `json:"removedRatio"`
			}{
				Width:        output.Width,
				Height:       output.Height,
				Provider:     output.Provider,
				Degraded:     output.Degraded,
				RemovedRatio: output.Measurements.RemovedRatio,
			}
			v1Output.Image = encodeNRGBA(output.Foreground)
			v1Output.Mask = encodeGray(output.Mask)
			return json.Marshal(v1Output)
		}

		bgReq := backgroundremoval.BackgroundRemovalRequest{
			RequestID: uuid.New().String(),
			Image:     decodeNRGBA(req.Image, req.Width, req.Height),
			Mode:      backgroundremoval.BackgroundMode(req.Mode),
		}
		result, err := v2.RemoveBackgroundV2(ctx, bgReq)
		if err != nil {
			return nil, fmt.Errorf("background removal failed: %w", err)
		}

		output := struct {
			Image        []byte  `json:"image"`
			Mask         []byte  `json:"mask"`
			Width        int     `json:"width"`
			Height       int     `json:"height"`
			Provider     string  `json:"provider"`
			Degraded     bool    `json:"degraded"`
			RemovedRatio float64 `json:"removedRatio"`
		}{
			Width:        result.Width,
			Height:       result.Height,
			Provider:     result.Provider,
			Degraded:     result.Degraded,
			RemovedRatio: result.Measurements.RemovedRatio,
		}
		output.Image = encodeNRGBA(result.Foreground)
		output.Mask = encodeGray(result.Mask)

		return json.Marshal(output)
	}
}

func makeBackgroundRemovalHealthFunc(reg backgroundremoval.Registry) func(ctx context.Context) capability.HealthStatus {
	return func(ctx context.Context) capability.HealthStatus {
		if reg == nil {
			return capability.HealthUnknown
		}
		providers := reg.List()
		if len(providers) == 0 {
			return capability.HealthUnknown
		}
		return capability.HealthReady
	}
}

func decodeNRGBA(data []byte, width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	if len(data) > 0 {
		copy(img.Pix, data)
	}
	return img
}

func encodeNRGBA(img *image.NRGBA) []byte {
	if img == nil {
		return nil
	}
	return img.Pix
}

func encodeGray(img *image.Gray) []byte {
	if img == nil {
		return nil
	}
	return img.Pix
}

func makeJSCallFunc(factory *javascript_main.RuntimeFactory, supervisor runtime_supervisor.Supervisor) capability.JavaScriptCallFunc {
	return func(ctx context.Context, extensionID string, moduleID string, handlerName string, input json.RawMessage, invocation capability.ToolInvocationContext) (json.RawMessage, error) {
		if factory == nil {
			return nil, fmt.Errorf("javascript runtime factory not configured")
		}
		if supervisor == nil {
			return nil, fmt.Errorf("javascript runtime supervisor not configured")
		}

		host, err := factory.GetByExtensionModule(extensionID, moduleID)
		if err != nil {
			return nil, fmt.Errorf("javascript runtime instance not found for %s/%s (no cross-extension search): %w", extensionID, moduleID, err)
		}
		if host == nil {
			return nil, fmt.Errorf("javascript runtime instance not found for %s/%s (no cross-extension search)", extensionID, moduleID)
		}
		var inputValue any
		if len(input) > 0 {
			if err := json.Unmarshal(input, &inputValue); err != nil {
				return nil, fmt.Errorf("decode javascript input: %w", err)
			}
		}

		request := jsExternalInvocationRequest(invocation, extensionID, moduleID, handlerName)
		result := supervisor.InvokeExternal(ctx, request, func(callCtx context.Context) runtime_supervisor.InvocationResult {
			output, err := host.InvokeWithContext(callCtx, handlerName, inputValue, invocation)
			if err != nil {
				return runtime_supervisor.InvocationResult{
					InvocationID: request.InvocationID,
					Status:       "failed",
					Error:        err,
				}
			}
			encoded, err := json.Marshal(output)
			if err != nil {
				return runtime_supervisor.InvocationResult{
					InvocationID: request.InvocationID,
					Status:       "failed",
					Error:        fmt.Errorf("encode javascript output: %w", err),
				}
			}
			return runtime_supervisor.InvocationResult{
				InvocationID: request.InvocationID,
				Status:       "success",
				Output:       encoded,
			}
		})
		return result.Output, result.Error
	}
}

// jsExternalInvocationRequest 把工具调用上下文映射为统一准入的外部调用请求。
// Foreground 取 !IsBackground：前台聊天/交互会话中的插件工具调用（未声明后台）
// 获得队列优先并在冷池紧张时让后台任务让行；显式后台任务（Task 运行时且
// AllowBackground）保持 false。Deadline 由 DeadlineDuration 折算为绝对时刻，
// 最终时限仍受实例与准入上限约束。
func jsExternalInvocationRequest(invocation capability.ToolInvocationContext, extensionID string, moduleID string, operation string) runtime_supervisor.ExternalInvocationRequest {
	invocationID := invocation.InvocationID
	if invocationID == "" {
		invocationID = invocation.ExternalCallID
	}
	request := runtime_supervisor.ExternalInvocationRequest{
		ExtensionID:  extensionID,
		ModuleID:     moduleID,
		InvocationID: invocationID,
		Operation:    operation,
		Generation:   invocation.Generation,
		Foreground:   !invocation.IsBackground,
	}
	if invocation.DeadlineDuration > 0 {
		request.Deadline = time.Now().UTC().Add(invocation.DeadlineDuration)
	}
	return request
}

func makeJSHealthFunc(factory *javascript_main.RuntimeFactory) capability.JavaScriptHealthFunc {
	return func(ctx context.Context, extensionID string, moduleID string) capability.HealthStatus {
		if factory == nil {
			return capability.HealthUnknown
		}
		host, err := factory.GetByExtensionModule(extensionID, moduleID)
		if err != nil || host == nil {
			return capability.HealthUnhealthy
		}
		if host.State() != javascript_main.HostStateReady {
			return capability.HealthUnhealthy
		}
		return capability.HealthReady
	}
}

func makeWASMCallFunc(factory *wasm_runtime.WASMRuntimeFactory, mgr *wasm_runtime.ModuleManager) capability.WASMCallFunc {
	return func(ctx context.Context, moduleHash string, exportName string, input json.RawMessage) (json.RawMessage, error) {
		if factory == nil || mgr == nil {
			return nil, fmt.Errorf("WASM runtime not configured")
		}
		_, ok := mgr.Get(moduleHash)
		if !ok {
			return nil, fmt.Errorf("WASM module not found: %s", moduleHash)
		}
		result, err := factory.Invoke(ctx, moduleHash, input)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return nil, fmt.Errorf("WASM invocation returned nil result")
		}
		return result.Output, nil
	}
}

func makeWASMHealthFunc(mgr *wasm_runtime.ModuleManager) capability.WASMHealthFunc {
	return func(ctx context.Context, moduleHash string) capability.HealthStatus {
		if mgr == nil {
			return capability.HealthUnknown
		}
		_, ok := mgr.Get(moduleHash)
		if !ok {
			return capability.HealthUnhealthy
		}
		return capability.HealthReady
	}
}

func makeTrustedServiceCallFunc(supervisor runtime_supervisor.Supervisor) capability.TrustedServiceCallFunc {
	return func(ctx context.Context, serviceID string, handlerName string, input json.RawMessage) (json.RawMessage, error) {
		if supervisor == nil {
			return nil, fmt.Errorf("trusted service supervisor not configured")
		}
		request := runtime_supervisor.InvocationRequest{
			InstanceID: serviceID,
			Operation:  handlerName,
			Input:      input,
		}
		result := supervisor.Invoke(ctx, request)
		if result.Status != "success" {
			return nil, fmt.Errorf("trusted service call failed: %s", result.Status)
		}
		return result.Output, nil
	}
}

func makeTrustedServiceHealthFunc(supervisor runtime_supervisor.Supervisor) capability.TrustedServiceHealthFunc {
	return func(ctx context.Context, serviceID string) capability.HealthStatus {
		if supervisor == nil {
			return capability.HealthUnknown
		}
		snapshot := supervisor.Snapshot(ctx, runtime_supervisor.DefinitionID(serviceID))
		for _, inst := range snapshot.Instances {
			if inst.InstanceID == serviceID {
				return capability.HealthStatus(inst.Health)
			}
		}
		return capability.HealthUnhealthy
	}
}

func makeTaskEnqueueFunc(svc *task_runtime.TaskRuntimeService) capability.TaskEnqueueFunc {
	return func(ctx context.Context, request capability.TaskAdapterEnqueueRequest) (string, error) {
		if svc == nil {
			return "", fmt.Errorf("task runtime service not configured")
		}
		defID := strings.TrimSpace(request.TaskDefinitionID)
		if defID == "" {
			return "", fmt.Errorf("task definition id is required")
		}
		def, err := svc.GetTaskDefinition(ctx, defID)
		if err != nil {
			return "", fmt.Errorf("get task definition %s: %w", defID, err)
		}
		if def == nil {
			return "", fmt.Errorf("task definition %s not found", defID)
		}

		placement := task_runtime.TaskExecutionPlacementLocal
		switch strings.ToLower(strings.TrimSpace(request.Invocation.ExecutionTarget.Placement)) {
		case "device":
			placement = task_runtime.TaskExecutionPlacementDevice
		case "cloud":
			placement = task_runtime.TaskExecutionPlacementCloud
		case "", "core", "local":
			// A core provider executes inside the current Core. TaskRuntime's
			// local placement means local to that Core, including Cloud Core.
			placement = task_runtime.TaskExecutionPlacementLocal
		default:
			return "", fmt.Errorf("unsupported task execution placement %q", request.Invocation.ExecutionTarget.Placement)
		}

		var trustedTarget *task_runtime.TrustedExecutionTargetRequest
		if placement == task_runtime.TaskExecutionPlacementDevice {
			target := request.Invocation.ExecutionTarget
			if target.ProviderID == "" || target.ProviderInstanceID == "" || target.SpaceID == "" || target.DeviceID == "" || target.RuntimeID == "" {
				return "", fmt.Errorf("device task execution target is incomplete")
			}
			trustedTarget = &task_runtime.TrustedExecutionTargetRequest{
				Placement: task_runtime.TaskExecutionPlacementDevice,
				Target: task_runtime.TaskExecutionTarget{
					ProviderID:         capability.ProviderID(target.ProviderID),
					ProviderInstanceID: capability.ProviderInstanceID(target.ProviderInstanceID),
					SpaceID:            target.SpaceID,
					DeviceID:           target.DeviceID,
					RuntimeID:          target.RuntimeID,
				},
				ResolvedBy: "workflow_execution_router",
			}
		}

		result, err := svc.Enqueue(ctx, task_runtime.EnqueueTaskRequest{
			TaskDefinitionID:       def.TaskID,
			ExtensionID:            def.ExtensionID,
			ModuleID:               def.ModuleID,
			Input:                  request.Input,
			ExecutionPlacement:     placement,
			TrustedExecutionTarget: trustedTarget,
			OperationID:            request.Invocation.OperationID,
			InvocationID:           request.Invocation.InvocationID,
			TraceID:                request.Invocation.TraceID,
			CorrelationID:          request.Invocation.CorrelationID,
			CausationID:            request.Invocation.CausationID,
			Source:                 string(request.Invocation.Source),
			ScopeSnapshotID:        request.Invocation.ScopeSnapshotID,
			PermissionSnapshotID:   request.Invocation.PermissionSnapshotID,
		}, def)
		if err != nil {
			return "", err
		}
		if result == nil || strings.TrimSpace(result.TaskRunID) == "" {
			return "", fmt.Errorf("task runtime returned an empty task run id")
		}
		return result.TaskRunID, nil
	}
}

func makeTaskStatusFunc(svc *task_runtime.TaskRuntimeService) capability.TaskStatusFunc {
	return func(ctx context.Context, taskRunID string) (capability.TaskRunStatus, error) {
		if svc == nil {
			return capability.TaskRunStatus{}, fmt.Errorf("task runtime service not configured")
		}
		run, err := svc.GetTaskRun(ctx, strings.TrimSpace(taskRunID))
		if err != nil {
			return capability.TaskRunStatus{}, err
		}
		if run == nil {
			return capability.TaskRunStatus{}, fmt.Errorf("task run %s not found", taskRunID)
		}

		status := capability.TaskRunStatus{
			State:    string(run.Status),
			Finished: run.Status.IsTerminal(),
		}
		if run.ErrorMessage != nil {
			status.Error = strings.TrimSpace(*run.ErrorMessage)
		}
		if run.Status == task_runtime.RunStatusSucceeded {
			result, resultErr := svc.GetTaskResult(ctx, run.TaskRunID)
			if resultErr != nil {
				return capability.TaskRunStatus{}, resultErr
			}
			if result != nil {
				if len(result.ResultJSON) > 0 {
					status.Output = result.ResultJSON
				} else if strings.TrimSpace(result.ArtifactID) != "" {
					status.Output, _ = json.Marshal(map[string]any{"artifactId": result.ArtifactID})
				}
			}
		}
		return status, nil
	}
}

func makeChannelCallFunc(store capability.ChannelStore) capability.ChannelCallFunc {
	return func(ctx context.Context, handlerName string, input json.RawMessage) (json.RawMessage, error) {
		if store == nil {
			return nil, fmt.Errorf("channel store not configured")
		}
		channel, peerID, contentType, payload, err := capability.DecodeChannelInput(input)
		if err != nil {
			return nil, err
		}
		if channel == "" {
			return nil, fmt.Errorf("channel is required")
		}
		if contentType == "" {
			contentType = "text"
		}
		intentID, err := store.CreateIntent(ctx, channel, peerID, contentType, payload)
		if err != nil {
			return nil, fmt.Errorf("channel delivery intent creation failed: %w", err)
		}
		return capability.EncodeChannelResult(intentID, "pending"), nil
	}
}

func makeChannelHealthFunc(store capability.ChannelStore) capability.ChannelHealthFunc {
	return func(ctx context.Context) capability.HealthStatus {
		if store == nil {
			return capability.HealthUnknown
		}
		return capability.HealthReady
	}
}
