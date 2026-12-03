package capability

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/u-ai/backend/internal/runtimeidentity"
)

type ProviderOperation struct {
	CapabilityID CapabilityID
	Action       string
	Input        json.RawMessage
}

type ProviderOperationResult struct {
	CapabilityID       CapabilityID
	ProviderID         ProviderID
	ProviderInstanceID ProviderInstanceID
	Output             json.RawMessage
	ExecutionTarget    InvocationExecutionTarget
}

type ProviderInvocationService struct {
	capabilityService *CapabilityService
	adapterRegistry   *RuntimeAdapterRegistry
}

func NewProviderInvocationService(
	capabilityService *CapabilityService,
	adapterRegistry *RuntimeAdapterRegistry,
) *ProviderInvocationService {
	return &ProviderInvocationService{
		capabilityService: capabilityService,
		adapterRegistry:   adapterRegistry,
	}
}

func (s *ProviderInvocationService) Invoke(
	ctx context.Context,
	request ProviderInvocationRequest,
) (ProviderInvocationResult, error) {
	if s.capabilityService == nil {
		return ProviderInvocationResult{}, fmt.Errorf("provider invocation service: capability service not configured")
	}

	resolveReq := CapabilityResolutionRequest{
		CapabilityID:       request.CapabilityID,
		SpaceID:            request.SpaceID,
		PreferredPlacement: request.PreferredPlacement,
		RequiredPlacement:  request.RequiredPlacement,
		PreferredDeviceID:  request.PreferredDeviceID,
		RequiredDeviceID:   request.RequiredDeviceID,
		AllowCore:          request.AllowCore,
		AllowDevice:        request.AllowDevice,
	}

	resolution, err := s.capabilityService.Resolve(resolveReq)
	if err != nil {
		return ProviderInvocationResult{CapabilityID: request.CapabilityID}, fmt.Errorf("resolve capability %s: %w", request.CapabilityID, err)
	}

	result := ProviderInvocationResult{
		CapabilityID:       request.CapabilityID,
		ProviderID:         resolution.Provider.ID,
		ProviderInstanceID: resolution.ProviderInstance.ID,
		ExecutionTarget:    resolution.ExecutionTarget,
	}

	if !resolution.HasResult() {
		return result, fmt.Errorf("provider invocation: no executable provider for capability %s", request.CapabilityID)
	}

	if s.adapterRegistry == nil {
		return result, fmt.Errorf("provider invocation: runtime adapter registry unavailable for capability %s (provider %s, instance %s)",
			request.CapabilityID, resolution.Provider.ID, resolution.ProviderInstance.ID)
	}

	route := RuntimeExecutionRoute{
		Binding:                   resolution.Provider.Runtime,
		Placement:                 resolution.Provider.Placement,
		ProviderID:                resolution.Provider.ID,
		ProviderInstanceID:        resolution.ProviderInstance.ID,
		ProviderRuntimeInstanceID: resolution.ProviderInstance.RuntimeInstanceID,
		SpaceID:                   request.SpaceID,
		DeviceID:                  resolution.ProviderInstance.DeviceID,
		RuntimeID:                 resolution.ProviderInstance.RuntimeID,
	}

	adapter, ok := s.adapterRegistry.ResolveRoute(route)
	if !ok {
		return result, fmt.Errorf("provider invocation: no runtime adapter for provider %s (placement %s, binding %s, device %s, runtime %s)",
			resolution.Provider.ID, resolution.Provider.Placement, resolution.Provider.Runtime.RuntimeType,
			resolution.ProviderInstance.DeviceID, resolution.ProviderInstance.RuntimeID)
	}

	invocation := NewToolInvocationContext(ToolInvocationOptions{
		Source:          InvocationSourceUser,
		SpaceID:         string(request.SpaceID),
		ExecutionTarget: resolution.ExecutionTarget,
	})

	var execResult UnifiedToolResult
	if routedAdapter, ok := adapter.(RoutedRuntimeAdapter); ok {
		execResult = routedAdapter.ExecuteRoute(ctx, route, invocation, request.Input)
	} else {
		execResult = adapter.Execute(ctx, route.Binding, invocation, request.Input)
	}

	switch execResult.Status {
	case ToolResultStatusSuccess:
		result.Output = execResult.Structured
		return result, nil
	case ToolResultStatusFailed:
		return result, providerOperationResultError(request.CapabilityID, execResult.Status, execResult.Error)
	case ToolResultStatusCancelled:
		return result, providerOperationResultError(request.CapabilityID, execResult.Status, execResult.Error)
	case ToolResultStatusTimedOut:
		return result, providerOperationResultError(request.CapabilityID, execResult.Status, execResult.Error)
	case ToolResultStatusUnknown:
		return result, providerOperationResultError(request.CapabilityID, execResult.Status, execResult.Error)
	default:
		if execResult.Error != nil {
			return result, fmt.Errorf("provider invocation: execution error for capability %s: %s", request.CapabilityID, execResult.Error.Message)
		}
		return result, fmt.Errorf("provider invocation: invalid execution status %q for capability %s", execResult.Status, request.CapabilityID)
	}
}

func providerOperationResultError(id CapabilityID, status ToolResultStatus, cause *ToolError) error {
	if cause != nil {
		return fmt.Errorf("provider invocation: execution %s for capability %s: %w", status, id, cause)
	}
	return fmt.Errorf("provider invocation: execution %s for capability %s", status, id)
}

func (s *ProviderInvocationService) InvokeLocal(
	ctx context.Context,
	op ProviderOperation,
	spaceID runtimeidentity.SpaceID,
) (ProviderOperationResult, error) {
	req := ProviderInvocationRequest{
		CapabilityID:       op.CapabilityID,
		Input:              op.Input,
		SpaceID:            spaceID,
		PreferredPlacement: ProviderPlacementCore,
		AllowCore:          true,
	}

	result, err := s.Invoke(ctx, req)
	if err != nil {
		return ProviderOperationResult{CapabilityID: op.CapabilityID}, err
	}

	return ProviderOperationResult{
		CapabilityID:       result.CapabilityID,
		ProviderID:         result.ProviderID,
		ProviderInstanceID: result.ProviderInstanceID,
		Output:             result.Output,
		ExecutionTarget:    result.ExecutionTarget,
	}, nil
}
