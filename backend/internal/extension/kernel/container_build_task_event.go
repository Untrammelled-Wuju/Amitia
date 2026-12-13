package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/u-ai/backend/internal/desktoppet/integration"
	"github.com/u-ai/backend/internal/desktoppet/plugin_boundary"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/eventbridge"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/hook"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/schedule"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/kernel/workflow"
	"log"
)

func (s *kernelBuildState) buildTaskScheduleEventFoundation() error {
	b := s.builder
	ctx := s.ctx
	db := s.db
	nodeResolver := s.nodeResolver
	artifactResolver := s.artifactResolver
	instRepo := s.instRepo
	scopeStore := s.scopeStore
	scopeManager := s.scopeManager
	permDefRegistry := s.permDefRegistry
	permSnapshotStore := s.permSnapshotStore
	permBroker := s.permBroker
	dependencyResolver := s.dependencyResolver
	workflowExecutor := s.workflowExecutor
	packageGenerationStore := s.packageGenerationStore
	pluginActivation := s.pluginActivation
	supervisor := s.supervisor
	contribRepo := s.contribRepo
	enablementResolver := s.enablementResolver
	approvalBroker := s.approvalBroker
	var err error

	taskRepo := sqlite.NewTaskRepository(db)
	var taskRuntimeService *task_runtime.TaskRuntimeService
	var taskHandler *task_runtime.TaskRuntimeHandler
	if b.runtimePolicy.TaskRuntime {
		taskCfg := task_runtime.DefaultTaskRuntimeConfig()
		taskCfg.AuthoritySnapshots = scopeStore
		taskCfg.SourcePermissionGuard = task_runtime.NewSourceTaskPermissionGuard(permBroker)
		taskCfg.SourceApprovalRecorder = permBroker
		if b.taskOwnershipBinding != nil {
			b.taskOwnershipBinding.Apply(&taskCfg)
		}
		taskCfg.WorkspaceRoot = b.extRoot
		taskCfg.NodeEnvironmentResolver = nodeResolver
		taskCfg.HostArtifactResolver = artifactResolver
		taskCfg.InstalledDefinitionValidator = func(ctx context.Context, definition *task_runtime.TaskDefinition) error {
			if definition == nil {
				return fmt.Errorf("任务定义不存在")
			}
			if definition.InstalledGeneration > 0 {
				installation, err := instRepo.GetInstallation(ctx, domain.ExtensionID(definition.ExtensionID))
				if err != nil || installation.Generation != definition.InstalledGeneration || installation.InstallationState != domain.InstallationStateInstalled || installation.EnablementState != domain.EnablementEnabled {
					return fmt.Errorf("任务安装版本已变化，请确认后重新创建任务")
				}
			}
			return nil
		}
		taskCfg.EntryResolver = func(ctx context.Context, definition *task_runtime.TaskDefinition) (string, error) {
			if err := taskCfg.InstalledDefinitionValidator(ctx, definition); err != nil {
				return "", err
			}
			return task_runtime.ResolveTaskEntry(ctx, resolveExtensionBundlePath(b.extRoot, definition.ExtensionID), definition)
		}
		taskCfg.InstalledExecutionLease = func(ctx context.Context, definition *task_runtime.TaskDefinition) (string, func(), error) {
			if definition == nil || definition.InstalledGeneration < 1 || definition.BundleHash == "" {
				return "", nil, fmt.Errorf("设备任务缺少固定插件文件树，请重新安装插件")
			}
			if err := taskCfg.InstalledDefinitionValidator(ctx, definition); err != nil {
				return "", nil, err
			}
			installation, err := instRepo.GetInstallation(ctx, domain.ExtensionID(definition.ExtensionID))
			if err != nil {
				return "", nil, err
			}
			generationID, _ := installation.Metadata["generationId"].(string)
			root, release, err := packageGenerationStore.AcquireCurrentExecution(ctx, definition.ExtensionID, generationID, definition.BundleHash)
			if err != nil {
				return "", nil, err
			}
			if err := taskCfg.InstalledDefinitionValidator(ctx, definition); err != nil {
				release()
				return "", nil, err
			}
			return root, release, nil
		}
		taskCfg.PluginActivator = NewTaskPluginActivator(pluginActivation)
		taskRuntimeService = task_runtime.NewTaskRuntimeService(taskRepo, taskCfg)
		taskHandler = task_runtime.NewTaskRuntimeHandler(taskRuntimeService)
	}

	scheduleRepo := sqlite.NewScheduleRepository(db)
	var scheduleSvc *schedule.ScheduleService
	if b.runtimePolicy.TaskRuntime {
		scheduleSvc, err = schedule.NewScheduleService(schedule.ScheduleDeps{
			Store:             scheduleRepo,
			PermissionChecker: schedule.NewBrokerPermissionChecker(permBroker, scheduleRepo),
			ScopeChecker:      schedule.NewManagerScopeChecker(scopeManager, scheduleRepo, scopeStore),
			DependencyChecker: schedule.NewResolverDependencyChecker(dependencyResolver),
			WorkflowExecutor: NewKernelWorkflowFacadeAdapter(workflowExecutor, func(ctx context.Context, extensionID string) (int64, error) {
				installation, err := instRepo.GetInstallation(ctx, domain.ExtensionID(extensionID))
				if err != nil {
					return 0, err
				}
				return installation.Generation, nil
			}),
			TaskEnqueueFn:    BuildScheduleTaskEnqueueFunc(taskRuntimeService),
			RuntimeHandlerFn: BuildScheduleRuntimeHandlerFn(supervisor),
		})
		if err != nil {
			return fmt.Errorf("kernel: create schedule service: %w", err)
		}
	}

	hookService, err := hook.NewService(hook.ServiceConfig{
		DB:                 db,
		Supervisor:         supervisor,
		PermissionBroker:   permBroker,
		ScopeManager:       scopeManager,
		DependencyResolver: dependencyResolver,
		UseSQLite:          true,
	})
	if err != nil {
		return fmt.Errorf("kernel: create hook service: %w", err)
	}

	var eventSvc *event.Service
	var eventBridge *event.RuntimeBridge
	var hostEmitter event.HostEventEmitter
	var lifecycleEmitter *event.LifecycleEventEmitter
	var eventBridgePublisher *eventbridge.Publisher

	if b.runtimePolicy.DurableEvents {
		eventSvc, err = event.NewService(event.DefaultServiceConfig().WithDB(db))
		if err != nil {
			return fmt.Errorf("kernel: create event service: %w", err)
		}
		if err := eventSvc.RegisterDefaultEventTypes(ctx); err != nil {
			return fmt.Errorf("kernel: register default event types: %w", err)
		}
		workflowExecutor.SetRunLifecycleSink(func(eventCtx context.Context, lifecycle workflow.WorkflowRunLifecycleEvent) {
			typeID := event.EventTypeID("workflow.run.updated")
			switch lifecycle.Type {
			case "started":
				typeID = "workflow.run.started"
			case "finished":
				typeID = "workflow.run.finished"
			}
			payload, marshalErr := json.Marshal(map[string]any{
				"workflowId":     lifecycle.WorkflowID,
				"executionId":    lifecycle.ExecutionID,
				"installationId": lifecycle.InstallationID,
				"deviceId":       lifecycle.DeviceID,
				"status":         lifecycle.Status,
				"generation":     lifecycle.Generation,
				"error":          lifecycle.Error,
				"timestamp":      lifecycle.Timestamp,
			})
			if marshalErr != nil {
				return
			}
			if _, err := eventSvc.Publish(eventCtx, typeID, 1, payload, event.PublishOptions{
				ProducerID:    "host",
				ProducerType:  event.EventProducerTypeSystem,
				Domain:        event.EventDomainSync,
				AggregateType: "workflow_run",
				AggregateID:   lifecycle.ExecutionID,
				PartitionKey:  lifecycle.SpaceID,
				OrderingKey:   lifecycle.SpaceID,
			}); err != nil {
				log.Printf("[original-error] %v", err)
			}
		})
		eventResolver := BuildEventEffectiveResolver(permBroker, scopeManager, dependencyResolver, supervisor, eventSvc.GetDispatcher(), enablementResolver, instRepo)
		if err := eventSvc.SetEffectiveResolver(eventResolver); err != nil {
			return fmt.Errorf("kernel: set event effective resolver: %w", err)
		}
		genResolver := NewEventGenerationResolverAdapter(instRepo)
		eventSvc.SetGenerationResolver(genResolver)
		eventSvc.GetDispatcher().SetGenerationResolver(genResolver)

		eventBridge = event.NewRuntimeBridge(eventSvc)
		eventBridge.Attach()
		hostEmitter = event.NewHostEventEmitter(eventSvc)
		lifecycleEmitter = event.NewLifecycleEventEmitter(hostEmitter)
	}

	var petPluginSource plugin_boundary.KernelContributionSource
	if contribRepo != nil && instRepo != nil {
		petPluginSource = plugin_boundary.NewContainerSource(contribRepo, instRepo)
	}
	if b.desktopPetPluginCapabilities == nil {
		caps := integration.NewFixtureCapabilities()
		b.desktopPetPluginCapabilities = &caps
	}
	var petPluginBoundary *plugin_boundary.DesktopPetPluginBoundary
	if petPluginSource != nil && b.desktopPetPluginCapabilities != nil {
		boundary, err := plugin_boundary.NewProductionBoundary(petPluginSource, *b.desktopPetPluginCapabilities)
		if err != nil {
			return fmt.Errorf("kernel: create production pet plugin boundary: %w", err)
		}
		petPluginBoundary = boundary
	}

	jsFactory := javascript_main.NewRuntimeFactory()
	eventDeliveryAdapter := javascript_main.NewEventDeliveryAdapter(jsFactory)
	if eventBridge != nil {
		deliveryCallback := event.RuntimeDeliveryCallback(eventDeliveryAdapter.HandleDelivery)
		if pluginActivation != nil {
			deliveryCallback = event.NewDeliveryActivationInterceptor(deliveryCallback, func(ctx context.Context, extensionID string, trigger event.ActivationTrigger) error {
				kind, ok := kernelActivationTrigger(trigger)
				if !ok {
					return fmt.Errorf("kernel: unknown activation trigger %q", trigger)
				}
				if _, err := pluginActivation.EnsureActivated(ctx, extensionID, kind); err != nil {
					return err
				}
				return nil
			}).HandleDelivery
		}
		eventBridge.SetDeliveryCallback(deliveryCallback)
	}

	if b.runtimePolicy.DurableEvents {
		eventBridgePublisher, err = eventbridge.NewPublisher(eventSvc)
		if err != nil {
			return fmt.Errorf("kernel: create eventbridge publisher: %w", err)
		}
	}

	if b.runtimePolicy.DurableEvents && taskRuntimeService != nil {
		taskEventPublisher := eventbridge.NewTaskEventPublisher(eventBridgePublisher)
		taskRuntimeService.SetEventSink(taskEventPublisher)
	}

	if b.runtimePolicy.DurableEvents && approvalBroker != nil {
		approvalEventPublisher := eventbridge.NewApprovalEventPublisher(eventBridgePublisher)
		approvalBroker.AddObservers(
			func(request execution.ApprovalRequest) error {
				return approvalEventPublisher.Requested(context.Background(), request)
			},
			func(request execution.ApprovalRequest) error {
				return approvalEventPublisher.Resolved(context.Background(), request)
			},
		)
	}

	hostAPIGateway := host_api.NewDefaultGateway()
	host_api.RegisterPermissionDefinitions(permDefRegistry)
	permIDValidator := permission.NewPermissionIDValidator(permDefRegistry)
	if permSnapshotStore != nil {
		if _, err := permSnapshotStore.RevokeInvalidSnapshots(ctx, permIDValidator, func(extensionID, moduleID string, generation int64) bool {
			installation, err := instRepo.GetInstallation(ctx, domain.ExtensionID(extensionID))
			if err != nil {
				return false
			}
			return installation.Generation == generation
		}); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}
	hostAPIGateway.SetPermissionChecker(host_api.NewBrokerPermissionChecker(permBroker))
	hostAPIGateway.SetScopeChecker(host_api.NewManagerScopeChecker(scopeManager, host_api.NewSnapshotStoreAdapter(scopeStore)))
	hostAPIGateway.SetPermissionSnapshotChecker(host_api.NewBrokerPermissionSnapshotChecker(host_api.NewPermissionSnapshotStoreAdapter(permSnapshotStore)).WithValidator(permIDValidator))
	hostAPIGateway.SetAuditWriter(newHostAPIAuditWriter(sqlite.NewHostAPIAuditRepository(db)))
	charReader := b.characterReader
	if charReader == nil {
		charReader = NewDefaultCharacterReader()
	}
	convReader := b.conversationReader
	if convReader == nil {
		convReader = NewDefaultConversationReader()
	}
	convSearcher, _ := convReader.(ConversationSearcher)
	memQuerySvc := b.memoryQueryService
	if memQuerySvc == nil {
		memQuerySvc = NewDefaultMemoryQueryService()
	}

	if b.runtimePolicy.DurableEvents {
		if err := eventbridge.RegisterCloudFoundationEventTypes(ctx, eventSvc.EventTypeRegistry()); err != nil {
			return fmt.Errorf("kernel: register cloud foundation event types: %w", err)
		}
	}

	s.taskRepo = taskRepo
	s.taskRuntimeService = taskRuntimeService
	s.taskHandler = taskHandler
	s.scheduleRepo = scheduleRepo
	s.scheduleSvc = scheduleSvc
	s.hookService = hookService
	s.eventSvc = eventSvc
	s.eventBridge = eventBridge
	s.hostEmitter = hostEmitter
	s.lifecycleEmitter = lifecycleEmitter
	s.eventBridgePublisher = eventBridgePublisher
	s.petPluginBoundary = petPluginBoundary
	s.jsFactory = jsFactory
	s.eventDeliveryAdapter = eventDeliveryAdapter
	s.hostAPIGateway = hostAPIGateway
	s.permIDValidator = permIDValidator
	s.charReader = charReader
	s.convReader = convReader
	s.convSearcher = convSearcher
	s.memQuerySvc = memQuerySvc
	return nil
}
