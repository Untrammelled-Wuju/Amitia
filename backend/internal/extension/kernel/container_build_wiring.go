package kernel

import (
	"fmt"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/schedule"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/pkg/sse"
	"log"
	"net/http"
	"time"
)

func (s *kernelBuildState) buildRecoveryFacadesAndRoutes() error {
	b := s.builder
	ctx := s.ctx
	store := s.store
	toolRegistry := s.toolRegistry
	executionKernel := s.executionKernel
	agentSkillCatalog := s.agentSkillCatalog
	observabilityStore := s.observabilityStore
	capabilityResolver := s.capabilityResolver
	capabilityService := s.capabilityService
	capabilityProviderRegistry := s.capabilityProviderRegistry
	scopeManager := s.scopeManager
	acquisitionBridge := s.acquisitionBridge
	hookService := s.hookService
	acquisitionService := s.acquisitionService
	sessionService := s.sessionService
	deviceRegistry := s.deviceRegistry
	hostAPIGateway := s.hostAPIGateway
	extensionStateStore := s.extensionStateStore
	charReader := s.charReader
	convReader := s.convReader
	memQuerySvc := s.memQuerySvc
	uiHostNotifier := s.uiHostNotifier
	supervisor := s.supervisor
	eventSvc := s.eventSvc
	scheduleSvc := s.scheduleSvc
	scopeStore := s.scopeStore
	opRepo := s.opRepo
	routedProviderInvoker := s.routedProviderInvoker
	modelGatewayBridge := s.modelGatewayBridge
	approvalBroker := s.approvalBroker
	convSearcher := s.convSearcher
	jsFactory := s.jsFactory
	nodeResolver := s.nodeResolver
	artifactResolver := s.artifactResolver
	var err error

	startupAt := time.Now().UTC()
	if sessionService != nil {
		if err := sessionService.RecoverStartup(ctx, startupAt); err != nil {
			return fmt.Errorf("kernel: session startup recovery: %w", err)
		}
	}
	if err := deviceRegistry.MarkRuntimeEntriesDisconnectedOnStartup(ctx, startupAt); err != nil {
		return fmt.Errorf("kernel: registry startup recovery: %w", err)
	}

	bridgeClipboardHost := NewBridgeClipboardHostWithRegistry(sse.Global, deviceRegistry)
	resourceLinks, err := NewResourceLinkManager(b.extRoot)
	if err != nil {
		return fmt.Errorf("kernel: initialize resource links: %w", err)
	}
	toolFacade := NewToolFacade(toolRegistry, executionKernel, DefaultToolFacadeConfig())
	toolFacade.SetLocalDeviceID(b.runtimeIdentity.DeviceID)
	agentSkillRuntime := NewAgentSkillRuntime(agentSkillCatalog, observabilityStore, b.extRoot)
	toolFacade.SetAgentSkillRuntime(agentSkillRuntime)
	toolFacade.SetCapabilityResolver(capabilityResolver)
	toolFacade.SetCapabilityService(capabilityService)
	toolFacade.SetCapabilityProviders(capabilityProviderRegistry)
	toolFacade.SetScopeManager(scopeManager)
	toolFacade.SetAcquisitionBridge(acquisitionBridge)
	capabilityService.SetToolRegistry(toolRegistry)
	if hookService != nil {
		toolFacade.SetHookService(hookService)
	}
	recoveryService := acquisition.NewRecoveryService(acquisitionService)
	toolFacade.SetRecoveryService(recoveryService)
	var hostPluginPackages HostPluginPackageManagerPort
	if b.kernelRuntime != nil {
		hostPluginPackages = NewHostPluginPackageManager(b.kernelRuntime, b.runtimeProfile)
	}
	runtimeObservabilityBridge := NewRuntimeObservabilityBridge(nil)
	runtimeMaintenanceBridge := NewRuntimeMaintenanceBridge()
	workspaceBridge := NewWorkspaceBridge(b.workspaceService)
	workspaceBridge.SetConversationWorkspaceResolver(b.conversationWorkspace)
	storageBridge := NewStorageBridge()
	chatLogsBridge := NewChatLogsBridge()
	deviceMeshControl := &DeviceMeshControlHolder{}
	agentWakeup := &AgentWakeupHolder{}
	if err := setupDefaultHostAPIRoutes(hostAPIGateway, HostAPIRouteDeps{
		StateStore:              extensionStateStore,
		DeviceStateStore:        s.extensionDeviceStateStore,
		LeaseStore:              s.extensionDeviceLeaseStore,
		AgentWakeup:             agentWakeup,
		DeviceMeshControl:       deviceMeshControl,
		LocalDeviceID:           b.runtimeIdentity.DeviceID.String(),
		CharacterReader:         charReader,
		CharacterRevisionReader: b.characterRevisionReader,
		CharacterLister:         characterListerFromReader(charReader),
		CharacterManager:        b.characterManager,
		ConversationReader:      convReader,
		MemoryQueryService:      memQuerySvc,
		UIHostNotifier:          uiHostNotifier,
		ClipboardHost:           bridgeClipboardHost,
		RuntimeSupervisor:       supervisor,
		EventService:            eventSvc,
		ScheduleService:         scheduleSvc,
		ScopeSnapshotWriter:     scopeStore,
		ScopeSnapshotDeleter:    scopeStore,
		Coordination:            coordination.NewService(store.DB()),
		UIExecutionIdentity: func(sessionID string) (string, string) {
			if s.uiHost == nil || s.uiHost.Bridge() == nil {
				return "", ""
			}
			return s.uiHost.Bridge().SessionExecutionIdentity(sessionID)
		},
		ToolFacade:                  toolFacade,
		PluginPackages:              hostPluginPackages,
		ExecutionKernel:             executionKernel,
		ToolRegistry:                toolRegistry,
		OperationRepository:         opRepo,
		ExtensionRoot:               b.extRoot,
		ScopeSnapshotStore:          host_api.NewSnapshotStoreAdapter(scopeStore),
		SecretStore:                 nil,
		ProviderInvoker:             routedProviderInvoker,
		ModelGateway:                modelGatewayBridge,
		ApprovalBroker:              approvalBroker,
		ConversationCreator:         b.conversationCreator,
		ConversationLister:          b.conversationLister,
		ConversationSearcher:        convSearcher,
		ConversationDeleter:         b.conversationDeleter,
		ConversationMessageSender:   b.conversationMessageSender,
		ConversationMessageAppender: b.conversationMessageAppender,
		ConversationTurnController:  b.conversationTurnController,
		ConversationArchiver:        b.conversationArchiver,
		ConversationReorderer:       b.conversationReorderer,
		ConversationTurns:           b.conversationTurns,
		ConversationUpdater:         b.conversationUpdater,
		ConversationPinner:          b.conversationPinner,
		ConversationForker:          b.conversationForker,
		ModelDefaults:               b.modelDefaultsProvider,
		DirectoryLister:             b.directoryLister,
		DirectoryCreator:            b.directoryCreator,
		SkillCatalog:                b.skillCatalog,
		ProjectLister:               b.projectLister,
		ProjectCreator:              b.projectCreator,
		ProjectUpdater:              b.projectUpdater,
		ProjectReorderer:            b.projectReorderer,
		ProjectDeleter:              b.projectDeleter,
		ExtensionDataSources:        b.extensionDataSources,
		ResourceLinks:               resourceLinks,
		VectorStore:                 b.vectorStore,
		NetworkClient:               &http.Client{Timeout: 2 * time.Minute},
		NetworkAllowPrivate:         b.runtimeProfile != runtimeprofile.ProfileCloudCore,
		RuntimeObservability:        runtimeObservabilityBridge,
		RuntimeMaintenance:          runtimeMaintenanceBridge,
		Workspace:                   workspaceBridge,
		Storage:                     storageBridge,
		ChatLogs:                    chatLogsBridge,
	}); err != nil {
		return fmt.Errorf("kernel: setup host api routes: %w", err)
	}
	if err := setupMigrationSandboxRoutes(hostAPIGateway, MigrationSandboxDeps{
		DB: store.DB(),
	}); err != nil {
		return fmt.Errorf("kernel: setup migration sandbox routes: %w", err)
	}
	if scheduleSvc != nil {
		scheduleSvc.GetExecutor().RegisterTargetAdapter(schedule.NewToolTargetAdapter(NewKernelToolExecutorAdapter(executionKernel)))
		if b.conversationMessageAppender != nil {
			scheduleSvc.GetExecutor().RegisterTargetAdapter(schedule.NewSessionPromptTargetAdapter(
				NewScheduleSessionPromptInvokeFunc(b.conversationMessageAppender, b.conversationCreator),
			))
		}
	}
	jsFactory.SetHostAPI(hostAPIGateway)

	jsSupervisorFactory := javascript_main.NewSupervisorFactory(jsFactory, nodeResolver, artifactResolver)
	jsSupervisorFactory.SetExtensionRoot(b.extRoot)
	if err := supervisor.RegisterFactory(jsSupervisorFactory); err != nil {
		log.Printf("[original-error] %v", err)
	}

	s.bridgeClipboardHost = bridgeClipboardHost
	s.resourceLinks = resourceLinks
	s.toolFacade = toolFacade
	s.agentSkillRuntime = agentSkillRuntime
	s.recoveryService = recoveryService
	s.hostPluginPackages = hostPluginPackages
	s.runtimeObservabilityBridge = runtimeObservabilityBridge
	s.runtimeMaintenanceBridge = runtimeMaintenanceBridge
	s.workspaceBridge = workspaceBridge
	s.storageBridge = storageBridge
	s.chatLogsBridge = chatLogsBridge
	s.agentWakeup = agentWakeup
	s.deviceMeshControl = deviceMeshControl
	return nil
}
