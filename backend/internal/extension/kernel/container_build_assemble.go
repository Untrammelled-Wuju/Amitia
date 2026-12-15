package kernel

import (
	"fmt"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/retrievalcutover"
)

func (s *kernelBuildState) assembleContainer() (*Container, error) {
	b := s.builder
	ctx := s.ctx
	store := s.store
	db := s.db
	tm := s.tm
	defRepo := s.defRepo
	instRepo := s.instRepo
	moduleRepo := s.moduleRepo
	contribRepo := s.contribRepo
	opRepo := s.opRepo
	permRepo := s.permRepo
	packageRepo := s.packageRepo
	typedInstaller := s.typedInstaller
	supervisor := s.supervisor
	uiHostNotifier := s.uiHostNotifier
	toolRegistry := s.toolRegistry
	hostAPIGateway := s.hostAPIGateway
	scopeManager := s.scopeManager
	workflowExecutor := s.workflowExecutor
	execService := s.execService
	acquisitionService := s.acquisitionService
	devModeReloader := s.devModeReloader
	devModeSessions := s.devModeSessions
	generationMgr := s.generationMgr
	extensionProviderReconciler := s.extensionProviderReconciler
	providerInstanceReconciler := s.providerInstanceReconciler
	providerLifecycle := s.providerLifecycle
	capabilityProviderRegistry := s.capabilityProviderRegistry
	uiHost := s.uiHost
	schemaRegistry := s.schemaRegistry
	uiContribRepo := s.uiContribRepo
	pluginChannelProviders := s.pluginChannelProviders
	builtinCatalog := s.builtinCatalog

	container := &Container{
		Store:                  store,
		TransactionManager:     tm,
		DefinitionRepository:   defRepo,
		InstallationRepository: instRepo,
		ModuleRepository:       moduleRepo,
		ContributionRepository: contribRepo,
		EnablementStore:        s.stateStore,
		RuntimeRepository:      s.runtimeRepo,
		ExtensionStateStore:       s.extensionStateStore,
		ExtensionDeviceStateStore: s.extensionDeviceStateStore,
		ExtensionDeviceLeaseStore: s.extensionDeviceLeaseStore,
		AgentWakeup:               s.agentWakeup,
		DeviceMeshControl:         s.deviceMeshControl,
		OperationRepository:       opRepo,
		ScopeRepository:        s.scopeRepo,
		PermissionRepository:   permRepo,
		ResourceRepository:     s.resourceRepo,

		PackageSecurity:           s.packageSec,
		PackageRepository:         packageRepo,
		PackageArtifactStore:      s.packageArtifactStore,
		PackageGenerationStore:    s.packageGenerationStore,
		PackageTrustRepository:    s.packageTrustRepo,
		UserDataSnapshotStore:     s.userDataSnapshotStore,
		ResourceSnapshotStore:     s.resourceSnapshotStore,
		PackageSnapshotRepo:       s.packageSnapshotRepo,
		LifecycleManager:          s.lifecycleMgr,
		ContributionRegistry:      s.contribRegistry,
		ContributionInstaller:     typedInstaller,
		DependencyResolver:        s.dependencyResolver,
		RuntimeSupervisor:         supervisor,
		ExecutionKernel:           s.executionKernel,
		ApprovalBroker:            s.approvalBroker,
		SecretBroker:              s.kernelSecretBroker,
		HostAPIGateway:            hostAPIGateway,
		PermissionBroker:          s.permBroker,
		PermissionDefinitions:     s.permDefRegistry,
		ScopeManager:              scopeManager,
		AgentSkillCatalog:         s.agentSkillCatalog,
		AgentSkillRuntime:         s.agentSkillRuntime,
		AcquisitionSkillPort:      s.canonicalSkillPort,
		WorkflowRegistry:          s.workflowRegistry,
		WorkflowExecutor:          workflowExecutor,
		WorkflowTriggerManager:    s.workflowTriggerManager,
		WorkflowDefRepo:           s.workflowDefRepo,
		WorkflowInstallationRepo:  s.workflowInstallationRepo,
		WorkflowDeviceCatalogRepo: s.workflowDeviceCatalogRepo,
		WorkflowExecRepo:          s.workflowExecRepo,
		WorkflowModelGenerator:    b.workshopModelGenerator,
		AndroidNativeProvider:     b.androidNativeProvider,
		EnablementService:         s.enablementService,
		EnablementResolver:        s.enablementResolver,
		PluginActivation:          s.pluginActivation,

		ToolRegistry:           toolRegistry,
		AdapterRegistry:        s.adapterRegistry,
		PluginAdapters:         s.pluginAdapters,
		PluginServices:         s.pluginServices,
		PluginRoutes:           s.pluginRoutes,
		AdapterProviderHandler: s.adapterProviderHandler,
		RuntimeObservability:   s.runtimeObservabilityBridge,
		RuntimeMaintenance:     s.runtimeMaintenanceBridge,
		Workspace:              s.workspaceBridge,
		Storage:                s.storageBridge,
		ChatLogs:               s.chatLogsBridge,
		ToolFacade:             s.toolFacade,

		ExecutionService: execService,

		HostCommandRegistry: s.hostCmdRegistry,

		TaskRepository:     s.taskRepo,
		TaskRuntimeService: s.taskRuntimeService,
		TaskHandler:        s.taskHandler,

		ScheduleService:    s.scheduleSvc,
		ScheduleRepository: s.scheduleRepo,

		WASMRuntimeFactory: s.wasmFactory,
		WASMModuleManager:  s.wasmModuleMgr,
		WASMHostGateway:    s.wasmHostGateway,
		WASMDefinitionRepo: s.wasmDefRepo,

		TrustedServiceSupervisor: s.trustedSupervisor,
		TrustedServiceFactory:    s.trustedFactory,
		ServiceDefinitions:       s.defProvider,
		NodeEnvironmentResolver:  s.nodeResolver,
		HostArtifactResolver:     s.artifactResolver,
		HookService:              s.hookService,
		EventService:             s.eventSvc,
		EventRuntimeBridge:       s.eventBridge,
		HostEventEmitter:         s.hostEmitter,
		LifecycleEventEmitter:    s.lifecycleEmitter,
		JSRuntimeFactory:         s.jsFactory,
		EventDeliveryAdapter:     s.eventDeliveryAdapter,

		NativeBridgeRelay: b.nativeBridgeRelay,

		UIHost:              uiHost,
		UIHostNotifier:      uiHostNotifier,
		ClipboardHostBridge: s.bridgeClipboardHost,
		UIContributionRepo:  uiContribRepo,
		SlotRegistry:        s.slotRegistry,
		PageHost:            s.pageHost,
		SchemaValidator:     s.schemaValidator,
		SchemaCompilerCache: s.schemaCache,
		SchemaRegistry:      schemaRegistry,
		OrderingEngine:      s.orderingEngine,
		UIProviderRegistry:  s.uiProviderRegistry,
		ExtRoot:             b.extRoot,
		ResourceLinks:       s.resourceLinks,

		DesktopHost:              s.desktopHost,
		DesktopAPI:               s.desktopAPI,
		DesktopActionBridge:      s.desktopActionBridge,
		PackageDistribution:      s.packageDistribution,
		ExtensionCenterService:   s.extensionCenterService,
		ExtensionDetailService:   s.extensionDetailService,

		ObservabilityStore: s.observabilityStore,

		DevConsoleService: s.devConsoleSvc,
		DevConsoleRepo:    s.devConsoleRepo,
		DevConsoleHandler: s.devConsoleHandler,
		TrustService:      s.trustService,
		AmitiaxInstaller:  s.amitiaxInstaller,
		DevModeRegistry:   s.devModeRegistry,
		DevModePipeline:   s.devModePipeline,
		DevModeReloader:   devModeReloader,
		DevModeSessions:   devModeSessions,
		DevModeStore:      s.devModeStore,

		UpdateRecoveryManager: s.recoveryMgr,

		MigrationRepository:    s.migrationRepo,
		MigrationExecutor:      s.migrationExecutor,
		MigrationGraphResolver: s.migrationGraphResolver,
		MigrationPlanner:       s.migrationPlanner,
		MigrationSnapshotMgr:   s.migrationSnapshotMgr,
		MigrationCheckpointMgr: s.migrationCheckpointMgr,
		MigrationValidator:     s.migrationValidator,

		RollbackRepository:  s.rollbackRepo,
		JournalManager:      s.journalMgr,
		RollbackExecutorV2:  s.rollbackExecutorV2,
		RollbackPlanner:     s.rollbackPlanner,
		RollbackPointStore:  s.rollbackPointStore,
		UpdateGenerationMgr: s.generationMgr,
		UpdateMigrationExec: s.updateMigrationExecutor,

		CanaryRepository:        s.canaryRepo,
		CanaryStageManager:      s.canaryStageMgr,
		CanaryGenerationRouter:  s.canaryRouter,
		CanaryHealthCollector:   s.canaryHealthCollector,
		CanaryHealthEvaluator:   s.canaryHealthEvaluator,
		CanaryCohortResolver:    s.canaryCohortResolver,
		CanaryShadowManager:     s.canaryShadowMgr,
		CanaryOwnershipResolver: s.canaryOwnershipResolver,

		RuntimeProfile:              b.runtimeProfile,
		RuntimePolicy:               b.runtimePolicy,
		RuntimeIdentity:             b.runtimeIdentity,
		DeviceRegistry:              s.deviceRegistry,
		DeviceRuntimePresence:       s.deviceRuntimePresence,
		DeviceRuntimeSessions:       s.sessionService,
		CapabilityProviders:         capabilityProviderRegistry,
		ProviderLifecycle:           providerLifecycle,
		ProviderExecutionResolver:   s.providerExecutionResolver,
		ExtensionProviderReconciler: extensionProviderReconciler,
		ProviderInstanceReconciler:  providerInstanceReconciler,
		PromotedProviderRegistrar:   capability.NewPromotedProviderRegistrar(providerLifecycle, capabilityProviderRegistry),
		CapabilityService:           s.capabilityService,

		BuiltinCatalog:         builtinCatalog,
		BuiltinBootstrapper:    s.builtinBootstrapper,
		BuiltinHandlerRegistry: s.builtinHandlerRegistry,

		ProviderInvocationService: s.providerInvocationService,
		ProviderInvoker:           s.kernelProviderInvoker,

		AcquisitionService: acquisitionService,
		ResourceResolver:   b.resourceResolver,

		BackgroundRemovalRegistry: s.bgRegistry,

		ChannelResolver: s.capabilityChannelResolver,

		EventBridgePublisher: s.eventBridgePublisher,

		ToolExecutor:   s.toolFacade.AsToolExecutor(),
		ProviderRouter: s.providerRouter,
		RetrievalCutover: func() *retrievalcutover.Unit {
			unit, _ := retrievalcutover.NewUnit(retrievalcutover.DefaultThresholds())
			return unit
		}(),
		EnablementMetadata:     enablement.NewMetadataIndex(),
		ScopedEventRegistry:    event.NewScopedRegistry(),
		CreationChain:          acquisition.NewCreationChain(),
		CandidateCatalog:       acquisition.NewCandidateCatalog(),
		ReleaseRegistry:        s.releaseRegistry,
		AcquisitionProvisioner: s.provisionedInstaller,
	}
	agentSkillRuntime := s.agentSkillRuntime
	agentSkillRuntime.BindContainer(container)

	builtin.SetUIAgentPublisher(newUIAgentPublisher(b.extRoot, schemaRegistry, uiContribRepo, uiHost))
	builtin.SetUIAgentClientRuntime(uiHostNotifier)
	builtin.SetUIAppearanceRunner(uiHostNotifier)
	builtin.SetUINavigationRunner(uiHostNotifier)
	pluginChannelProviders.SetExtensionActiveChecker(container.IsExtensionActive)
	s.builtContainer = container

	if b.iosNativeProvider != nil {
		container.WireIOSPlatformAdapter(b.iosNativeProvider)
	}

	typedInstaller.SetContainer(container)
	if err := registerBuiltinContributionRoutes(container, typedInstaller); err != nil {
		return nil, fmt.Errorf("kernel: register builtin contribution routes: %w", err)
	}
	container.PluginBroker = NewPluginBroker(container)
	supervisor.SetCrashObserver(container.PluginBroker)
	supervisor.SetHealthObserver(kernelProviderHealthObserver{reconciler: extensionProviderReconciler})
	supervisor.SetActivationObserver(kernelActivationHealthBackfill{supervisor: supervisor})
	if err := registerPluginBrokerRoutes(hostAPIGateway, container.PluginBroker); err != nil {
		return nil, fmt.Errorf("kernel: register plugin broker routes: %w", err)
	}
	if err := activateBuiltinUIContributions(ctx, typedInstaller, instRepo, defRepo, contribRepo); err != nil {
		return nil, err
	}

	candidateNS := NewCandidateNamespace()
	typedInstaller.SetCandidateNamespace(candidateNS)

	candidateRepo := NewCandidateRepository(store.DB())
	candidateMgr := NewCandidateContributionManager(typedInstaller, generationMgr, supervisor, candidateRepo, candidateNS)
	container.CandidateMgr = candidateMgr
	container.CandidateNS = candidateNS
	container.CandidateRepository = candidateRepo
	container.PageSessionRepository = sqlite.NewSQLitePageSessionRepository(store.DB())

	candidateRunner := NewProductionCandidateRunner(
		supervisor,
		typedInstaller,
		generationMgr,
		candidateMgr,
		b.extRoot,
	).WithCleanupRepo(NewRuntimeCleanupRepository(db))
	devModeReloader.SetCandidateRunner(candidateRunner)
	devModeReloader.SetSessionManager(devModeSessions)
	devModeReloader.SetCleanupFailureStore(NewSQLiteCleanupFailureStore(db))

	s.container = container
	return container, nil
}
