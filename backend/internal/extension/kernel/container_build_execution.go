package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/u-ai/backend/internal/conversationstream"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/observability"
	"github.com/u-ai/backend/internal/platform/process"
	"log"
	"strings"
	"time"
)

func (s *kernelBuildState) buildObservabilityExecutionCore() error {
	db := s.db
	adapterRegistry := s.adapterRegistry
	toolRegistry := s.toolRegistry
	scopeStore := s.scopeStore
	scopeManager := s.scopeManager
	permBroker := s.permBroker
	permSnapshotStore := s.permSnapshotStore
	kernelSecretBroker := s.kernelSecretBroker
	supervisor := s.supervisor

	observabilityStore := observability.NewSQLiteStorage(db)
	observabilityWriter := observability.NewRecordWriter(observabilityStore, observability.DefaultWriterConfig())
	observabilitySanitizer := observability.NewRecordSanitizer()
	observabilitySanitizer.SetRedactor(kernelSecretBroker.Redactor())
	executionAuditHook := observability.NewExecutionHook(observabilityWriter, observabilitySanitizer)
	concurrencyCtrl, err := execution.NewConcurrencyController(execution.ConcurrencyPolicy{
		GlobalLimit:          100,
		PerToolLimit:         0,
		PerExtensionLimit:    0,
		PerCharacterLimit:    0,
		PerConversationLimit: 0,
	})
	if err != nil {
		return fmt.Errorf("kernel: create concurrency controller: %w", err)
	}
	execution.SetConcurrencyObservabilityHooks(func(permits []execution.ConcurrencyPermit) {
		dims := make([]string, 0, len(permits))
		for _, p := range permits {
			dims = append(dims, string(p.Key.Dimension))
		}
		if err := executionAuditHook.OnConcurrencyAcquired(context.Background(), dims); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}, func(permits []execution.ConcurrencyPermit, waitDuration time.Duration) {
		dims := make([]string, 0, len(permits))
		for _, p := range permits {
			dims = append(dims, string(p.Key.Dimension))
		}
		if err := executionAuditHook.OnConcurrencyReleased(context.Background(), dims, waitDuration.Milliseconds()); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}, func(permits []execution.ConcurrencyPermit, waitDuration time.Duration) {
		dims := make([]string, 0, len(permits))
		for _, p := range permits {
			dims = append(dims, string(p.Key.Dimension))
		}
		if err := executionAuditHook.OnConcurrencyWait(context.Background(), dims, waitDuration.Milliseconds()); err != nil {
			log.Printf("[original-error] %v", err)
		}
	})
	rateLimitPolicy := execution.RateLimitPolicy{Enabled: false}
	rateLimiter, err := execution.NewRateLimiter(rateLimitPolicy)
	if err != nil {
		return fmt.Errorf("kernel: create rate limiter: %w", err)
	}
	execution.SetRateLimitObservabilityHooks(func(dimensions []string) {
		if err := executionAuditHook.OnRateLimitAdmitted(context.Background(), dimensions); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}, func(dimensions []string, reason string, retryAfterMs int64) {
		if err := executionAuditHook.OnRateLimitRejected(context.Background(), dimensions, reason, retryAfterMs); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}, func(dimensions []string, reason string, retryAfterMs int64) {
		if err := executionAuditHook.OnBackpressureRejected(context.Background(), dimensions, reason, retryAfterMs); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}, func(dimensions []string, waitMs int64) {
		if err := executionAuditHook.OnRateLimitWait(context.Background(), dimensions, waitMs); err != nil {
			log.Printf("[original-error] %v", err)
		}
	})

	capabilityProviderRegistry := capability.NewProviderRegistry()
	providerExecutionResolver := capability.NewProviderRuntimeExecutionResolver(&capability.ProviderRegistryExecutionLookup{Registry: capabilityProviderRegistry})

	approvalBroker := execution.NewApprovalBroker()
	approvalBroker.SetObservers(func(request execution.ApprovalRequest) error {
		runtimeKey, manager := approvalRuntimeTarget(request)
		runtime := manager.RuntimeSnapshot(runtimeKey)
		event := conversationstream.AgentUIEvent{ConversationID: runtimeKey, RequestID: request.RequestID, TurnID: request.TurnID, Type: "approval.requested", Status: "waiting_approval", CallID: request.ToolCallID, Payload: map[string]any{"approvalId": request.ID, "tool": request.ToolName, "operation": request.ToolName, "risk": request.RiskLevel, "arguments": request.Arguments, "expiresAt": request.ExpiresAt}}
		if runtime.ActiveTurn != nil {
			event.TurnID = runtime.ActiveTurn.TurnID
			event.TurnSequence = runtime.ActiveTurn.TurnSequence
			event.ExecutionID = runtime.ActiveTurn.ExecutionID
			if event.RequestID == "" {
				event.RequestID = runtime.ActiveTurn.RequestID
			}
		}
		_, err := manager.Publish(context.Background(), event, request.RuntimeKey == "")
		return err
	}, func(request execution.ApprovalRequest) error {
		runtimeKey, manager := approvalRuntimeTarget(request)
		runtime := manager.RuntimeSnapshot(runtimeKey)
		eventType := "approval.denied"
		switch request.Status {
		case execution.ApprovalStatusApproved:
			eventType = "approval.approved"
		case execution.ApprovalStatusCancelled:
			eventType = "approval.cancelled"
		case execution.ApprovalStatusExpired:
			eventType = "approval.expired"
		}
		event := conversationstream.AgentUIEvent{ConversationID: runtimeKey, RequestID: request.RequestID, TurnID: request.TurnID, Type: eventType, Status: "running", CallID: request.ToolCallID, Payload: map[string]any{"approvalId": request.ID, "approved": request.Status == execution.ApprovalStatusApproved, "status": request.Status}}
		if runtime.ActiveTurn != nil {
			event.TurnID = runtime.ActiveTurn.TurnID
			event.TurnSequence = runtime.ActiveTurn.TurnSequence
			event.ExecutionID = runtime.ActiveTurn.ExecutionID
			if event.RequestID == "" {
				event.RequestID = runtime.ActiveTurn.RequestID
			}
		}
		_, err := manager.Publish(context.Background(), event, request.RuntimeKey == "")
		if err != nil {
			return err
		}
		return observabilityStore.SaveAuditEvent(context.Background(), observability.AuditEvent{
			AuditID:     observability.NewAuditID(),
			ActorType:   approvalAuditActorType(request.ResolvedByType),
			ActorID:     request.ResolvedBy,
			SubjectType: observability.SubjectTool,
			SubjectID:   request.ToolName,
			Action:      "approval.decide",
			Decision:    string(request.Status),
			RiskLevel:   request.RiskLevel,
			Result:      "resolved",
			ApprovalID:  request.ID,
			TargetType:  "approval",
			TargetID:    request.ID,
			CreatedAt:   time.Now().UTC(),
			Metadata: map[string]any{
				"requestId": request.RequestID, "turnId": request.TurnID, "toolCallId": request.ToolCallID,
				"principalType": request.ResolvedByType, "authMethod": request.AuthMethod, "sessionId": request.SessionID,
				"resolvedAt": request.ResolvedAt, "spaceId": request.SpaceID, "conversationId": request.ConversationID,
			},
		})
	})
	approvalGate := execution.NewApprovalGate()
	approvalGate.OnEvaluate = func(ctx context.Context, tool capability.ToolDefinition, inv capability.ToolInvocationContext, decision execution.PermissionDecision, input json.RawMessage) (bool, error) {
		if inv.ApprovalMode == capability.ApprovalModeAuto || inv.ApprovalMode == capability.ApprovalModeSession {
			return true, nil
		}
		if inv.ConversationID == "" || inv.IsBackground {
			return false, nil
		}
		toolName := strings.TrimSpace(tool.ModelName)
		if toolName == "" {
			toolName = strings.TrimSpace(tool.Name)
		}
		runtimeKey := ""
		resourceOwnerID := ""
		manager := conversationstream.DefaultManager()
		if scope, ok := coordination.FromContext(ctx); ok {
			if err := coordination.ValidateCurrent(ctx); err != nil {
				return false, err
			}
			runtimeKey, manager = business.RuntimeKey(scope, inv.ConversationID), business.RuntimeManager()
			resourceOwnerID = scope.ResourceOwnerID
		}
		key := inv.ConversationID
		if runtimeKey != "" {
			key = runtimeKey
		}
		runtime := manager.RuntimeSnapshot(key)
		turnID := ""
		if runtime.ActiveTurn != nil {
			turnID = runtime.ActiveTurn.TurnID
		}
		return approvalBroker.Await(ctx, execution.ApprovalRequest{
			RuntimeKey:      runtimeKey,
			SpaceID:         inv.SpaceID,
			ResourceOwnerID: resourceOwnerID,
			CharacterID:     inv.CharacterID,
			ConversationID:  inv.ConversationID,
			TurnID:          turnID,
			RequestID:       inv.OperationID,
			ToolCallID:      inv.ExternalCallID,
			ToolName:        toolName,
			Arguments:       string(input),
			RiskLevel:       string(tool.RiskLevel),
		}, 5*time.Minute)
	}
	executionKernel := &execution.ExecutionPipeline{
		InvocationValidator: execution.NewInvocationValidator(),
		InputValidator:      execution.NewInputValidator(),
		AvailabilityGate:    execution.NewAvailabilityGate(nil),
		ScopeGate:           execution.NewScopeGate(),
		PermissionGate:      execution.NewPermissionGate(),
		ApprovalGate:        approvalGate,
		ConcurrencyCtrl:     concurrencyCtrl,
		RateLimiter:         rateLimiter,
		IdempotencyGuard:    execution.NewIdempotencyGuard(execution.NewExecutionIdempotencyStorage(db)),
		RetryCtrl:           execution.NewRetryController(),
		TimeoutCtrl:         execution.NewTimeoutController(30 * time.Second),
		CancellationCtrl:    execution.NewCancellationController(),
		DepthGuard:          execution.NewDepthGuard(),
		Dispatcher:          execution.NewRuntimeDispatcher(adapterRegistry, providerExecutionResolver),
		ResultValidator:     execution.NewResultValidator(),
		Sanitizer:           execution.NewSanitizer(),
		SideEffectRec:       execution.NewSideEffectRecorder(),
		AuditSink:           executionAuditHook,
		MetricsRec:          execution.NewMetricsRecorder(),
		CircuitBreaker:      execution.NewCircuitBreakerCoordinator(),
		SecretBroker:        kernelSecretBroker,
	}

	executionKernel.CircuitBreaker.SetEventHook(func(snapshot execution.CircuitSnapshot, from, to execution.CircuitState, reason string) {
		if err := executionAuditHook.OnCircuitStateChange(context.Background(), snapshot.Key, string(from), string(to), reason, snapshot.ConsecutiveFailures, string(snapshot.State)); err != nil {
			log.Printf("[original-error] %v", err)
		}
	})
	executionKernel.ScopeGate.ScopeManager = scopeManager
	executionKernel.PermissionGate.Broker = permBroker
	executionKernel.ScopeStore = scopeStore
	executionKernel.PermissionSnapshotStore = permSnapshotStore

	platformProcessMgr := process.NewDefaultProcessManager()
	runtimeCapAdapter := execution.NewRuntimeCapabilityAdapter(execution.DefaultRuntimeCapabilities)
	platformIsoAdapter := execution.NewPlatformIsolationAdapter(platformProcessMgr.IsolationReport)
	resourceLimitResolver := execution.NewDefaultResourceLimitResolver(runtimeCapAdapter, platformIsoAdapter)
	resourceLimitResolver.SetHostLimitsProvider(hostLimitsFromSupervisor{supervisor: supervisor})
	executionKernel.ResourceQuotaCtrl = execution.NewResourceQuotaController(resourceLimitResolver)

	executionKernel.ToolResolver = func(ctx context.Context, toolID string) (capability.ToolDefinition, error) {
		def, ok := toolRegistry.Get(ctx, toolID)
		if !ok {
			if alt, altOK := toolRegistry.GetByModelName(ctx, toolID); altOK {
				return alt, nil
			}
			return capability.ToolDefinition{}, fmt.Errorf("tool %s not registered in kernel tool registry", toolID)
		}
		return def, nil
	}

	if err := validateExecutionWiring(executionKernel, adapterRegistry, toolRegistry); err != nil {
		return fmt.Errorf("kernel: validate execution wiring: %w", err)
	}

	s.observabilityStore = observabilityStore
	s.observabilityWriter = observabilityWriter
	s.observabilitySanitizer = observabilitySanitizer
	s.executionAuditHook = executionAuditHook
	s.concurrencyCtrl = concurrencyCtrl
	s.rateLimiter = rateLimiter
	s.approvalBroker = approvalBroker
	s.executionKernel = executionKernel
	s.capabilityProviderRegistry = capabilityProviderRegistry
	s.providerExecutionResolver = providerExecutionResolver
	return nil
}

func validateExecutionWiring(kernel *execution.ExecutionPipeline, adapters *capability.RuntimeAdapterRegistry, tools *capability.ToolRegistry) error {
	if kernel == nil {
		return fmt.Errorf("execution pipeline is nil")
	}
	if kernel.InvocationValidator == nil || kernel.InputValidator == nil ||
		kernel.AvailabilityGate == nil ||
		kernel.ScopeGate == nil || kernel.PermissionGate == nil ||
		kernel.ApprovalGate == nil ||
		kernel.ConcurrencyCtrl == nil || kernel.RateLimiter == nil ||
		kernel.IdempotencyGuard == nil || kernel.RetryCtrl == nil ||
		kernel.TimeoutCtrl == nil || kernel.CancellationCtrl == nil ||
		kernel.DepthGuard == nil || kernel.Dispatcher == nil ||
		kernel.ResultValidator == nil || kernel.Sanitizer == nil ||
		kernel.CircuitBreaker == nil || kernel.ResourceQuotaCtrl == nil ||
		kernel.AuditSink == nil || kernel.ToolResolver == nil ||
		kernel.ScopeStore == nil || kernel.PermissionSnapshotStore == nil {
		return fmt.Errorf("one or more critical execution controllers is nil")
	}
	if adapters == nil {
		return fmt.Errorf("runtime adapter registry is nil")
	}
	if tools == nil {
		return fmt.Errorf("tool registry is nil")
	}
	return nil
}

// kernelArtifactStoreAdapter adapts PackageArtifactStore to the acquisition RemoteArtifactStorer interface.
