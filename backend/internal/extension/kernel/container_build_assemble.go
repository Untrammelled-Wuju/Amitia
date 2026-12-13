package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/lifecycle_manager"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/retrievalcutover"
	"github.com/u-ai/backend/internal/gamehost"
	"github.com/u-ai/backend/internal/gamehost/hostapi"
	"github.com/u-ai/backend/internal/gamehost/integration/service_definition"
	"github.com/u-ai/backend/internal/gamehost/upgrade"
	"log"
	"strings"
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
	var err error

	container := &Container{
		Store:                  store,
		TransactionManager:     tm,
		DefinitionRepository:   defRepo,
		InstallationRepository: instRepo,
		ModuleRepository:       moduleRepo,
		ContributionRepository: contribRepo,
		EnablementStore:        s.stateStore,
		RuntimeRepository:      s.runtimeRepo,
		ExtensionStateStore:    s.extensionStateStore,
		OperationRepository:    opRepo,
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
		DesktopPetPluginBoundary: s.petPluginBoundary,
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

	// GameHost is a device execution plane. Cloud Core keeps the extension
	// metadata and package state, but must never compose or start a local game
	// plugin runtime. Enforce the runtime-profile policy at the composition
	// boundary so downstream services cannot accidentally expose a half-wired
	// GameHost on cloud deployments.
	var gameHost *gamehost.GameHostContainer
	var productionArchiveUpdater *ProductionArchiveUpdater
	if b.runtimePolicy.DevicePluginRuntime {
		kernelSource := gamehost.NewKernelContributionSource(instRepo, defRepo, contribRepo)

		var archiveUpdater upgrade.KernelArchiveUpdater
		if b.gameHostArchiveUpdater != nil {
			archiveUpdater = upgrade.NewKernelArchiveUpdaterAdapterWithArchivePath(b.gameHostArchiveUpdater.GetPreviousArchivePath, b.gameHostArchiveUpdater.UpdateArchive)
		} else {
			productionArchiveUpdater = NewProductionArchiveUpdater()
			archiveUpdater = upgrade.NewKernelArchiveUpdaterAdapterWithArchivePath(productionArchiveUpdater.GetPreviousArchivePath, productionArchiveUpdater.UpdateArchive)
		}

		gameHost, err = gamehost.ComposeGameHost(gamehost.GameHostComposeOptions{
			DataRoot:           b.extRoot,
			KernelSource:       kernelSource,
			TrustedSupervisor:  s.trustedSupervisor,
			NodeResolver:       s.nodeResolver,
			GenerationResolver: newGameHostInstalledGenerationResolver(s.packageGenerationStore),
			EventService:       s.eventSvc,
			HostAPIGateway:     hostAPIGateway,
			SecretBroker:       s.kernelSecretBroker,
			PermissionBroker:   s.permBroker,
			ArchiveUpdater:     archiveUpdater,
			StrictProduction:   true,

			KernelPermissionBroker:        s.permBroker,
			KernelPermissionSnapshotStore: s.permSnapshotStore,
			KernelScopeManager:            scopeManager,

			DefinitionReconcile: newGameHostDefinitionReconcile(instRepo, defRepo, contribRepo, typedInstaller),
			KernelLifecycle:     newGameHostKernelLifecycle(s.lifecycleMgr),
		})
		if err != nil {
			return nil, fmt.Errorf("kernel: compose gamehost: %w", err)
		}
		container.GameHost = gameHost
		if gameHost.AgentBridge != nil {
			if err := s.adapterRegistry.RegisterAdapter(capability.RuntimeTypeGameHost, gameHost.AgentBridge); err != nil {
				return nil, fmt.Errorf("kernel: register game host runtime adapter: %w", err)
			}
		}
		if gameHost.ResourceViewer != nil {
			if err := registerGameHostResourcePolicyRoutes(hostAPIGateway, gameHost.ResourceViewer); err != nil {
				return nil, fmt.Errorf("kernel: register gamehost resource policy route: %w", err)
			}
			if gameHost.HostAPIAdapter != nil && gameHost.HostHandlerRegistry != nil {
				if err := hostapi.RegisterHostAPIMethods(gameHost.HostAPIAdapter, gameHost.HostHandlerRegistry, []host_api.Method{host_api.MethodRuntimeResourcePolicy}); err != nil {
					return nil, fmt.Errorf("kernel: register gamehost resource policy RPC handler: %w", err)
				}
			}
		}
	}

	if productionArchiveUpdater != nil {
		productionArchiveUpdater.SetContainer(container)
	}

	s.permBroker.OnPermissionRevoked = func(extensionID, runtimeID string) {
		if gameHost != nil && gameHost.SecretSubscriptions != nil {
			gameHost.SecretSubscriptions.OnPermissionRevoked(extensionID, runtimeID)
		}
	}
	s.container = container
	s.gameHost = gameHost
	s.productionArchiveUpdater = productionArchiveUpdater
	return container, nil
}

func newGameHostDefinitionReconcile(instRepo domain.InstallationRepository, defRepo domain.DefinitionRepository, contribRepo sqlite.ContributionRepository, installer *TypedContributionInstaller) upgrade.DefinitionReconciler {
	return &gameHostDefinitionReconcile{instRepo: instRepo, defRepo: defRepo, contribRepo: contribRepo, installer: installer}
}

func (r *gameHostDefinitionReconcile) ReconcileExtension(extensionID string) *service_definition.ReconcileReport {
	report := &service_definition.ReconcileReport{ExtensionID: extensionID, DefinitionErrors: make(map[string]error)}
	ctx := context.Background()
	extID := domain.ExtensionID(extensionID)
	if r.instRepo == nil || r.defRepo == nil || r.contribRepo == nil || r.installer == nil {
		report.Errors = append(report.Errors, fmt.Errorf("gamehost definition reconcile: required repository or installer is unavailable"))
		return report
	}
	inst, err := r.instRepo.GetInstallation(ctx, extID)
	if err != nil {
		report.Errors = append(report.Errors, fmt.Errorf("get installation: %w", err))
		return report
	}
	def, err := r.defRepo.GetExtension(ctx, extID, inst.InstalledVersion)
	if err != nil {
		report.Errors = append(report.Errors, fmt.Errorf("get installed extension definition: %w", err))
		return report
	}
	desired := def.AllContributions()
	current, err := r.contribRepo.ListContributions(ctx, extID)
	if err != nil {
		report.Errors = append(report.Errors, fmt.Errorf("list persisted contributions: %w", err))
		return report
	}

	currentByID := make(map[domain.ContributionID]domain.ContributionDefinition, len(current))
	for _, item := range current {
		currentByID[item.ID] = item
	}
	desiredByID := make(map[domain.ContributionID]domain.ContributionDefinition, len(desired))
	for _, item := range desired {
		item.ExtensionID = extID
		desiredByID[item.ID] = item
		if before, ok := currentByID[item.ID]; !ok {
			report.Added++
		} else {
			beforeJSON, _ := json.Marshal(before)
			afterJSON, _ := json.Marshal(item)
			if string(beforeJSON) == string(afterJSON) {
				report.Skipped++
			} else {
				report.Updated++
			}
		}
	}
	for id := range currentByID {
		if _, ok := desiredByID[id]; !ok {
			report.Removed++
		}
	}
	if report.Added == 0 && report.Updated == 0 && report.Removed == 0 {
		return report
	}

	// Unregister the old runtime contributions first, then atomically rebuild the
	// persisted contribution view. If any stage fails, restore the previous view
	// and registrations so upgrade does not report a false successful reconcile.
	if err := r.installer.UninstallContributions(ctx, extID); err != nil {
		report.Errors = append(report.Errors, fmt.Errorf("uninstall previous contributions: %w", err))
		return report
	}
	restore := func(cause error) {
		if err := r.installer.UninstallContributions(ctx, extID); err != nil {
			report.Errors = append(report.Errors, fmt.Errorf("rollback uninstall partial contributions: %w", err))
		}
		if err := r.contribRepo.DeleteContributions(ctx, extID); err != nil {
			log.Printf("[original-error] %v", err)
		}
		for _, item := range current {
			if err := r.contribRepo.PutContribution(ctx, item); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
		if err := r.installer.InstallContributions(ctx, current, inst.Generation); err != nil {
			report.Errors = append(report.Errors, fmt.Errorf("rollback contribution registrations: %w", err))
		} else if inst.EnablementState == domain.EnablementEnabled {
			if err := r.installer.ActivateContributions(ctx, extID); err != nil {
				report.Errors = append(report.Errors, fmt.Errorf("rollback contribution activation: %w", err))
			}
		}
		report.Errors = append(report.Errors, cause)
	}
	if err := r.contribRepo.DeleteContributions(ctx, extID); err != nil {
		restore(fmt.Errorf("replace contribution records: %w", err))
		return report
	}
	for _, item := range desired {
		item.ExtensionID = extID
		if err := r.contribRepo.PutContribution(ctx, item); err != nil {
			restore(fmt.Errorf("persist contribution %s: %w", item.ID, err))
			return report
		}
	}
	if err := r.installer.InstallContributions(ctx, desired, inst.Generation); err != nil {
		restore(fmt.Errorf("install reconciled contributions: %w", err))
		return report
	}
	if inst.EnablementState == domain.EnablementEnabled {
		if err := r.installer.ActivateContributions(ctx, extID); err != nil {
			restore(fmt.Errorf("activate reconciled contributions: %w", err))
			return report
		}
	}
	return report
}

func newGameHostKernelLifecycle(manager *lifecycle_manager.Manager) upgrade.KernelExtensionLifecycle {
	return &gameHostKernelLifecycle{manager: manager}
}

func (k *gameHostKernelLifecycle) ExecuteUpdate(ctx context.Context, extensionID string, targetVersion string, operationID upgrade.UpgradeOperationID) (*upgrade.KernelUpdateResult, error) {
	if k.manager == nil {
		return nil, fmt.Errorf("kernel lifecycle manager not available")
	}
	version, err := domain.ParseVersion(strings.TrimSpace(targetVersion))
	if err != nil {
		return &upgrade.KernelUpdateResult{Success: false, Reason: err.Error()}, fmt.Errorf("parse target version %q: %w", targetVersion, err)
	}
	result, err := k.manager.Execute(ctx, lifecycle_manager.LifecycleCommand{
		Kind: lifecycle_manager.CmdUpdate, ExtensionID: domain.ExtensionID(extensionID), TargetVersion: version, RequestID: string(operationID),
	})
	if err != nil {
		return &upgrade.KernelUpdateResult{Success: false, Reason: err.Error()}, err
	}
	if result.Status != "completed" {
		err := fmt.Errorf("kernel update did not complete: status=%s reason=%s", result.Status, result.Error)
		return &upgrade.KernelUpdateResult{Success: false, Reason: err.Error()}, err
	}
	if result.FinalState.Installation == nil {
		err := fmt.Errorf("kernel update completed without installation state")
		return &upgrade.KernelUpdateResult{Success: false, Reason: err.Error()}, err
	}
	newVersion := strings.TrimSpace(result.FinalState.Installation.InstalledVersion.String())
	if newVersion == "" || newVersion != version.String() {
		err := fmt.Errorf("kernel update version mismatch: expected %s, got %q", version.String(), newVersion)
		return &upgrade.KernelUpdateResult{Success: false, NewVersion: newVersion, Reason: err.Error()}, err
	}
	return &upgrade.KernelUpdateResult{Success: true, NewVersion: newVersion}, nil
}

type gameHostDefinitionReconcile struct {
	instRepo    domain.InstallationRepository
	defRepo     domain.DefinitionRepository
	contribRepo sqlite.ContributionRepository
	installer   *TypedContributionInstaller
}

type gameHostKernelLifecycle struct {
	manager *lifecycle_manager.Manager
}
