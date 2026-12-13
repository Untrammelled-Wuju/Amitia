package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/deviceruntime"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/eventbridge"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	"github.com/u-ai/backend/internal/extension/kernel/lifecycle_manager"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval/local"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeorchestrator"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/pkg/sse"
	"log"
	"time"
)

func (s *kernelBuildState) buildLifecycleAndProviderCore() error {
	b := s.builder
	ctx := s.ctx
	db := s.db
	instRepo := s.instRepo
	defRepo := s.defRepo
	moduleRepo := s.moduleRepo
	contribRepo := s.contribRepo
	runtimeRepo := s.runtimeRepo
	stateStore := s.stateStore
	permRepo := s.permRepo
	opRepo := s.opRepo
	packageRepo := s.packageRepo
	packageArtifactStore := s.packageArtifactStore
	packageGenerationStore := s.packageGenerationStore
	packageSec := s.packageSec
	dependencyResolver := s.dependencyResolver
	eventBridgePublisher := s.eventBridgePublisher
	capabilityProviderRegistry := s.capabilityProviderRegistry
	providerExecutionResolver := s.providerExecutionResolver
	adapterRegistry := s.adapterRegistry
	taskRuntimeService := s.taskRuntimeService
	eventSvc := s.eventSvc
	var err error

	deviceRegistry := host_registry.NewRegistry(db)
	if err := deviceRegistry.LoadFromStore(ctx); err != nil {
		return fmt.Errorf("kernel: load device registry: %w", err)
	}

	uiHostNotifier := NewSSEUIHostNotifier(sse.Global, deviceRegistry)
	uiHostNotifier.SetClientRuntimeDatabase(db)
	tool.SetExecutionEventSink(func(eventCtx context.Context, execCtx tool.ToolExecutionContext, name string, result tool.ToolCallResult) {
		payload, err := json.Marshal(map[string]interface{}{
			"type":           "tool.invocation_completed",
			"conversationId": execCtx.ConversationID,
			"characterId":    execCtx.CharacterID,
			"channel":        execCtx.Channel,
			"requestId":      execCtx.RequestID,
			"toolCallId":     execCtx.ToolCallID,
			"toolName":       name,
			"status":         string(result.Status),
			"errorCode":      result.ErrorCode,
		})
		if err != nil {
			return
		}
		_, _, _ = eventSvc.PublishConversationUIEvent(eventCtx, execCtx.ConversationID, payload, execCtx.RequestID)
	})
	stateLoader := newContainerStateLoader(instRepo, defRepo, moduleRepo, contribRepo, runtimeRepo, stateStore)
	preflightChecker := newContainerPreflightChecker(dependencyResolver)
	typedInstaller := NewTypedContributionInstaller(nil)
	planExecutor := newContainerPlanExecutor(instRepo, defRepo, moduleRepo, contribRepo, permRepo, stateStore, typedInstaller, packageRepo, packageArtifactStore, packageGenerationStore, packageSec, uiHostNotifier)
	lcAuditWriter := newContainerAuditWriter(opRepo)
	lifecycleMgr := lifecycle_manager.NewManager(stateLoader, preflightChecker, planExecutor, lcAuditWriter)

	var providerEventSink capability.ProviderEventSink
	if b.runtimePolicy.DurableEvents {
		providerEventSink = eventbridge.NewProviderEventEmitter(eventBridgePublisher)
	}
	providerLifecycle := capability.NewProviderLifecycleService(capabilityProviderRegistry, providerEventSink)

	deviceRuntimePresence := host_registry.NewDeviceRuntimePresenceAdapterWithCallback(deviceRegistry, func(spaceID runtimeidentity.SpaceID, deviceID runtimeidentity.DeviceID, runtimeID runtimeidentity.RuntimeID) {
		allInstances := capabilityProviderRegistry.SnapshotInstances()
		for _, inst := range allInstances {
			if inst == nil {
				continue
			}
			if inst.Availability != capability.ProviderAvailabilityAvailable {
				continue
			}
			if spaceID != "" && inst.SpaceID != spaceID {
				continue
			}
			if deviceID != "" && inst.DeviceID != deviceID {
				continue
			}
			if runtimeID != "" && inst.RuntimeID != runtimeID {
				continue
			}
			if err := providerLifecycle.UpdateInstanceAvailability(inst.ID, capability.ProviderAvailabilityUnavailable); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
	})
	providerExecutionResolver.SetSessionResolver(capability.NewHostRegistryDeviceSessionResolver(deviceRegistry))

	var sessionStore *deviceruntime.SQLiteSessionStore
	var sessionService *deviceruntime.Service
	if b.runtimeProfile == runtimeprofile.ProfileLocal || b.runtimeProfile == runtimeprofile.ProfileCloudCore || b.runtimeProfile == runtimeprofile.ProfileDeviceAgent {
		sessionStore = deviceruntime.NewSQLiteSessionStore(db)
		if err := sessionStore.EnsureSchema(ctx); err != nil {
			return fmt.Errorf("kernel: ensure session store schema: %w", err)
		}
		sessionEvents := eventbridge.NewRuntimeSessionEventPublisher(eventBridgePublisher)
		sessionService, err = deviceruntime.NewService(sessionStore, deviceruntime.ServiceOptions{
			PresencePort: deviceRuntimePresence,
			Events:       sessionEvents,
		})
		if err != nil {
			return fmt.Errorf("kernel: create device runtime session service: %w", err)
		}
	}

	if b.meshHub != nil && taskRuntimeService != nil {
		executor := task_runtime.NewMeshRemoteTaskExecutor(b.meshHub, sessionService)
		if b.pendingInvocationManager != nil {
			executor.SetInspectionPort(capability.NewMeshDeviceRuntimeInvocationPort(&capability.MeshRuntimePorts{
				Hub: b.meshHub, SessionLookup: sessionService, PendingInvocations: b.pendingInvocationManager,
			}))
		}
		executor.SetProgressHandler(taskRuntimeService)
		executor.SetCheckpointHandler(taskRuntimeService)
		executor.SetCompletionHandler(taskRuntimeService)
		taskRuntimeService.SetRemoteExecutor(executor)
	}
	extensionProviderReconciler := capability.NewExtensionProviderReconciler(providerLifecycle, capabilityProviderRegistry)
	providerInstanceReconciler := capability.NewProviderInstanceReconcilerWithAdapters(providerLifecycle, capabilityProviderRegistry, b.runtimeIdentity, adapterRegistry)
	capabilityResolver := capability.NewResolver(capability.NewProviderCatalogAdapter(capabilityProviderRegistry))
	capabilityResolver.SetRuntimeCatalog(capability.NewRuntimeAdapterCatalogAdapter(adapterRegistry))

	var runtimeStateService *runtimeorchestrator.RuntimeStateService
	if sessionService != nil {
		runtimeStateAdapter := NewRuntimeStateServiceBridge(sessionService, deviceRegistry)
		instanceAdapter := NewProviderInstanceBridge(capabilityProviderRegistry)
		runtimeStateService = runtimeorchestrator.NewRuntimeStateService(runtimeStateAdapter, instanceAdapter)
	} else {
		runtimeStateService = runtimeorchestrator.NewRuntimeStateService(nil, nil)
	}
	runtimeAvailabilityAdapter := capability.NewRuntimeAvailabilityAdapter(runtimeStateService)
	capabilityResolver.SetAvailability(runtimeAvailabilityAdapter)

	capabilityService := capability.NewCapabilityService(capabilityProviderRegistry)
	capabilityService.SetResolver(capabilityResolver)

	builtinCatalog := builtin.NewCatalog()
	builtinHandlerRegistry := builtin.NewHandlerRegistry()
	builtinBootstrapper := builtin.NewBootstrapper(builtinCatalog, defRepo, instRepo)
	builtinBootstrapper.SetModuleRepository(moduleRepo)
	builtinBootstrapper.SetContributionRepository(contribRepo)
	builtinBootstrapper.SetProviderReconciler(extensionProviderReconciler)
	builtinBootstrapper.SetEnableFunc(func(ctx context.Context, extID domain.ExtensionID) error {
		inst, err := instRepo.GetInstallation(ctx, extID)
		if err != nil {
			return fmt.Errorf("enable builtin %s: get installation: %w", extID, err)
		}
		inst.EnablementState = domain.EnablementEnabled
		inst.UpdatedAt = time.Now().UTC()
		if err := instRepo.PutInstallation(ctx, inst); err != nil {
			return fmt.Errorf("enable builtin %s: persist installation: %w", extID, err)
		}
		return nil
	})

	if err := builtin.ApplyBuiltinRegistrations(builtinCatalog); err != nil {
		return fmt.Errorf("register builtin extensions: %w", err)
	}

	initCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	if err := builtinBootstrapper.RetireRemoved(initCtx); err != nil {
		cancel()
		return fmt.Errorf("retire removed builtin extensions: %w", err)
	}
	if err := builtinBootstrapper.Reconcile(initCtx); err != nil {
		cancel()
		return fmt.Errorf("builtin reconcile failed: %w", err)
	}

	var bgRegistry backgroundremoval.Registry
	if b.backgroundBootstrapFunc != nil {
		bgRegistry, err = b.backgroundBootstrapFunc()
		if err != nil {
			cancel()
			return fmt.Errorf("background removal bootstrap failed: %w", err)
		}
	}
	if bgRegistry == nil {
		bgRegistry = backgroundremoval.NewRegistry()
	}
	if err := bgRegistry.Register(local.NewLocalProvider(), local.LocalCapabilities()); err != nil {
		cancel()
		return fmt.Errorf("background removal register local provider failed: %w", err)
	}

	s.deviceRegistry = deviceRegistry
	s.uiHostNotifier = uiHostNotifier
	s.stateLoader = stateLoader
	s.preflightChecker = preflightChecker
	s.typedInstaller = typedInstaller
	s.planExecutor = planExecutor
	s.lcAuditWriter = lcAuditWriter
	s.lifecycleMgr = lifecycleMgr
	s.providerLifecycle = providerLifecycle
	s.deviceRuntimePresence = deviceRuntimePresence
	s.sessionService = sessionService
	s.extensionProviderReconciler = extensionProviderReconciler
	s.providerInstanceReconciler = providerInstanceReconciler
	s.capabilityResolver = capabilityResolver
	s.capabilityService = capabilityService
	s.builtinCatalog = builtinCatalog
	s.builtinHandlerRegistry = builtinHandlerRegistry
	s.builtinBootstrapper = builtinBootstrapper
	s.bgRegistry = bgRegistry
	s.initCtx = initCtx
	s.initCancel = cancel
	return nil
}
