package kernel

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/desktoppet/plugin_boundary"
	"github.com/u-ai/backend/internal/deviceruntime"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/adapterprovider"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/amitiax"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/canary"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/contribution"
	"github.com/u-ai/backend/internal/extension/kernel/dependency"
	"github.com/u-ai/backend/internal/extension/kernel/desktop"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/developer_console"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/eventbridge"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/extension_center"
	"github.com/u-ai/backend/internal/extension/kernel/extension_detail"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/extension_slots"
	"github.com/u-ai/backend/internal/extension/kernel/hook"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/lifecycle_manager"
	kernelmcp "github.com/u-ai/backend/internal/extension/kernel/mcp"
	"github.com/u-ai/backend/internal/extension/kernel/migration"
	"github.com/u-ai/backend/internal/extension/kernel/observability"
	"github.com/u-ai/backend/internal/extension/kernel/package_distribution"
	"github.com/u-ai/backend/internal/extension/kernel/package_security"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/schedule"
	"github.com/u-ai/backend/internal/extension/kernel/schema_ui"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/extension/kernel/secret"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/kernel/trust"
	"github.com/u-ai/backend/internal/extension/kernel/trusted_service"
	"github.com/u-ai/backend/internal/extension/kernel/ui_contribution"
	"github.com/u-ai/backend/internal/extension/kernel/ui_ordering"
	"github.com/u-ai/backend/internal/extension/kernel/ui_provider"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	"github.com/u-ai/backend/internal/extension/kernel/wasm_runtime"
	"github.com/u-ai/backend/internal/extension/kernel/workflow"
	"github.com/u-ai/backend/internal/gamehost"
	"github.com/u-ai/backend/internal/imageintelligence"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
	"github.com/u-ai/backend/internal/uiagent"
	"github.com/u-ai/backend/internal/uiagent/preview"
	"github.com/u-ai/backend/internal/uiagent/preview/adapters"
	"github.com/u-ai/backend/internal/uiagent/schema"
	"github.com/u-ai/backend/internal/workspace"
)

type kernelBuildState struct {
	ctx     context.Context
	builder *ContainerBuilder

	store                        *sqlite.Store
	db                           *sql.DB
	tm                           *sqlite.TransactionManager
	defRepo                      *sqlite.DefinitionRepository
	instRepo                     *sqlite.InstallationRepository
	runtimeRepo                  *sqlite.RuntimeRepository
	moduleRepo                   sqlite.ModuleRepository
	extensionStateStore          *sqlite.ExtensionStateStoreRepository
	contribRepo                  *sqlite.SQLiteContributionRepository
	opRepo                       sqlite.OperationRepository
	scopeRepo                    *sqlite.SQLiteScopeRepository
	permRepo                     *sqlite.SQLitePermissionRepository
	resourceRepo                 *sqlite.SQLiteResourceRepository
	stateStore                   *sqlite.StateStoreRepository
	enablementResolver           *enablement.DefaultResolver
	enablementService            *enablement.EnablementService
	permDefRegistry              *permission.PermissionDefinitionRegistry
	permSnapshotStore            *permission.SQLitePermissionSnapshotStore
	permBroker                   *permission.DefaultPermissionBroker
	scopeStore                   *scope.SQLiteScopeStore
	relationChecker              *repositoryScopeRelationChecker
	scopeEvaluator               *scope.DefaultScopeEvaluator
	scopeManager                 *scope.DefaultScopeManager
	candidateProvider            *containerCandidateProvider
	dependencyResolver           *dependency.DefaultResolver
	supervisor                   *runtime_supervisor.DefaultSupervisor
	wasmModuleMgr                *wasm_runtime.ModuleManager
	wasmFactory                  *wasm_runtime.WASMRuntimeFactory
	wasmHostGateway              *wasm_runtime.HostGateway
	wasmDefRepo                  *sqlite.WASMDefinitionRepository
	trustedSupervisor            *trusted_service.ProcessSupervisor
	defProvider                  *memoryDefinitionProvider
	trustedFactory               *trusted_service.TrustedServiceFactory
	pluginActivation             *PluginActivationCoordinator
	releaseRegistry              *acquisition.ReleaseRegistry
	nodeResolver                 script_host.NodeEnvironmentResolver
	artifactResolver             script_host.ArtifactResolver
	contribRegistry              *contribution.ContributionRegistry
	agentSkillCatalog            *agent_skill.AgentSkillCatalog
	workflowRegistry             *workflow.WorkflowRegistry
	workflowDefRepo              *sqlite.WorkflowDefinitionRepository
	workflowInstallationRepo     *sqlite.WorkflowInstallationRepository
	workflowDeviceCatalogRepo    *sqlite.WorkflowDeviceCatalogRepository
	workflowExecutor             *workflow.WorkflowExecutor
	workflowExecRepo             *sqlite.WorkflowExecutionRepository
	workflowTriggerManager       *workflow.TriggerManager
	packageSec                   *package_security.PackageSecurityService
	packageRepo                  *PackageRepository
	packageArtifactStore         *PackageArtifactStore
	packageArtifactStoreAdapter  *kernelArtifactStoreAdapter
	packageRepoAdapter           *kernelArtifactRegistryAdapter
	packageGenerationStore       *PackageGenerationStore
	packageTrustRepo             *PackageTrustRepository
	userDataSnapshotStore        *UserDataSnapshotStore
	resourceSnapshotStore        *ResourceSnapshotStore
	packageSnapshotRepo          *PackageSnapshotRepository
	trustService                 *trust.TrustService
	adapterRegistry              *capability.RuntimeAdapterRegistry
	pluginAdapters               *plugincontract.AdapterRegistry
	pluginServices               *plugincontract.ServiceCatalog
	pluginRoutes                 *plugincontract.ContributionRouter
	adapterProviderHandler       *adapterprovider.SupervisorHandler
	toolRegistry                 *capability.ToolRegistry
	kernelSecretBroker           *secret.Broker
	observabilityStore           *observability.SQLiteStorage
	observabilityWriter          *observability.DefaultRecordWriter
	observabilitySanitizer       *observability.RecordSanitizer
	executionAuditHook           *observability.ExecutionHook
	concurrencyCtrl              *execution.ConcurrencyController
	rateLimiter                  *execution.RateLimiter
	approvalBroker               *execution.ApprovalBroker
	executionKernel              *execution.ExecutionPipeline
	taskRepo                     *sqlite.TaskRepository
	taskRuntimeService           *task_runtime.TaskRuntimeService
	taskHandler                  *task_runtime.TaskRuntimeHandler
	scheduleRepo                 *sqlite.ScheduleRepository
	scheduleSvc                  *schedule.ScheduleService
	hookService                  *hook.Service
	eventSvc                     *event.Service
	eventBridge                  *event.RuntimeBridge
	hostEmitter                  event.HostEventEmitter
	lifecycleEmitter             *event.LifecycleEventEmitter
	eventBridgePublisher         *eventbridge.Publisher
	petPluginBoundary            *plugin_boundary.DesktopPetPluginBoundary
	jsFactory                    *javascript_main.RuntimeFactory
	eventDeliveryAdapter         *javascript_main.EventDeliveryAdapter
	hostAPIGateway               *host_api.DefaultGateway
	permIDValidator              *permission.PermissionIDValidator
	charReader                   CharacterReader
	convReader                   ConversationReader
	convSearcher                 ConversationSearcher
	memQuerySvc                  MemoryQueryService
	deviceRegistry               *host_registry.Registry
	uiHostNotifier               *SSEUIHostNotifier
	stateLoader                  *containerStateLoader
	preflightChecker             *containerPreflightChecker
	typedInstaller               *TypedContributionInstaller
	planExecutor                 *containerPlanExecutor
	lcAuditWriter                *containerAuditWriter
	lifecycleMgr                 *lifecycle_manager.Manager
	providerLifecycle            *capability.ProviderLifecycleService
	capabilityProviderRegistry   *capability.ProviderRegistry
	providerExecutionResolver    *capability.ProviderRuntimeExecutionResolver
	deviceRuntimePresence        *host_registry.DeviceRuntimePresenceAdapter
	sessionService               *deviceruntime.Service
	extensionProviderReconciler  *capability.ExtensionProviderReconciler
	providerInstanceReconciler   capability.ProviderInstanceReconciler
	capabilityResolver           *capability.Resolver
	capabilityService            *capability.CapabilityService
	builtinCatalog               *builtin.Catalog
	builtinHandlerRegistry       *builtin.HandlerRegistry
	builtinBootstrapper          *builtin.Bootstrapper
	bgRegistry                   backgroundremoval.Registry
	providerInvocationService    *capability.ProviderInvocationService
	kernelProviderInvoker        *KernelProviderInvoker
	receiptStore                 providerrouter.ReceiptStore
	providerRouter               *providerrouter.Router
	serviceFirstDispatcher       *providerrouter.ServiceFirstDispatcher
	businessCallerAdapter        *providerrouter.BusinessCallerAdapter
	routedProviderInvoker        routedProviderInvokerBridge
	pluginChannelProviders       *delivery.PluginChannelProviderRegistry
	capabilityChannelResolver    *delivery.CapabilityChannelResolver
	acquisitionSourceRegistry    *acquisition.SourceRegistry
	mcpLifecycle                 *kernelmcp.MCPLifecycle
	modelGatewayBridge           *ModelGatewayBridge
	workshopPort                 *acquisition.ModelWorkshopGenerator
	mcpInstallPort               acquisition.MCPInstallPort
	mcpToolSync                  acquisition.MCPToolSyncPort
	canonicalSkillPort           *canonicalSkillInstallBridge
	skillInstallPort             acquisition.SkillInstallPort
	acquisitionInstallerRegistry *acquisition.InstallerRegistry
	provisionedInstaller         *acquisition.ProvisionedInstaller
	acquisitionService           *acquisition.AcquisitionService
	acquisitionBridge            *acquisition.AgentCapabilityBridge
	builtContainer               *Container
	bridgeClipboardHost          *BridgeClipboardHost
	resourceLinks                *ResourceLinkManager
	toolFacade                   *ToolFacade
	agentSkillRuntime            *AgentSkillRuntime
	recoveryService              *acquisition.RecoveryService
	hostPluginPackages           HostPluginPackageManagerPort
	runtimeObservabilityBridge   *RuntimeObservabilityBridge
	runtimeMaintenanceBridge     *RuntimeMaintenanceBridge
	workspaceBridge              *WorkspaceBridge
	storageBridge                *StorageBridge
	chatLogsBridge               *ChatLogsBridge
	agentAdminTools              *agentAdminToolService
	builtinUtilityTools          *BuiltinUtilityService
	builtinDispatcher            func(ctx context.Context, handlerName string, input json.RawMessage, invocation capability.ToolInvocationContext) (capability.BuiltinDispatchResult, error)
	imageIntelligenceHandler     *imageintelligence.ToolHandler
	internalDispatcher           func(ctx context.Context, handlerName string, input json.RawMessage, invocation capability.ToolInvocationContext) (json.RawMessage, error)
	mediaCaller                  capability.MediaCallFunc
	mediaHealth                  capability.MediaHealthFunc
	workspaceCaller              capability.WorkspaceCallFunc
	workspaceHealth              capability.WorkspaceHealthFunc
	deviceRuntimePort            capability.DeviceRuntimeInvocationPort
	resumeRepo                   *coreexec.SQLiteResumeRepository
	execService                  *coreexec.ExecutionService
	preciseEditingSvc            workspace.PreciseEditingService
	llmSchemaCall                schema.LLMSchemaCallFunc
	schemaGenerator              *schema.AISchemaGenerator
	previewSessionMgr            preview.SessionManager
	previewValidator             schema.SchemaValidator
	flutterAnalyzer              adapters.FlutterAnalyzer
	webAnalyzer                  adapters.WebAnalyzer
	realDiagnosticRunner         preview.DiagnosticRunner
	previewObserver              preview.Observer
	patchGenerator               preview.PatchGenerator
	patchApplier                 preview.Applier
	previewRefiner               preview.AutoRefiner
	uiAgentExecutor              *uiagent.UIExecutor
	uiHost                       *ui_contribution.UIHost
	uiProviderRegistry           *ui_provider.Registry
	uiProviderProfileStore       *ui_provider.SQLiteProfileStore
	uiContribRepo                *sqlite.SQLiteUIContributionRepository
	slotRegistry                 *extension_slots.SlotRegistry
	pageRegistry                 extension_page_host.PageRegistry
	pageSessionMgr               *extension_page_host.SessionManager
	pageHost                     *extension_page_host.PageHost
	schemaValidator              *schema_ui.Validator
	schemaCache                  *schema_ui.CompilerCache
	schemaRegistry               *schema_ui.SchemaRegistry
	hostCmdRegistry              *HostCommandRegistry
	actionExecutor               *UIActionExecutor
	dataSourceProvider           *UIDataSourceProvider
	orderingEngine               *ui_ordering.OrderingEngine
	desktopHost                  *desktop.DesktopHost
	packageDistribution          *package_distribution.Service
	extensionCenterCardProvider  *extension_center.KernelCardProvider
	extensionCenterService       *extension_center.CenterService
	extensionDetailService       *extension_detail.DetailService
	desktopActionBridge          *DesktopActionBridge
	desktopAPI                   *desktop.DesktopAPI
	amitiaxInstaller             *amitiax.Installer
	devModeStore                 *dev_mode.SQLiteWorkspaceStore
	devModeRegistry              *dev_mode.WorkspaceRegistry
	devModePipeline              *dev_mode.RebuildPipeline
	devModePreserver             *dev_mode.StatePreserver
	devModeReloader              *dev_mode.RuntimeReloader
	devModeSessions              *dev_mode.SessionManager
	devConsoleRepo               *developer_console.DiagnosticRepository
	aggregators                  *developer_console.ConsoleAggregators
	devConsoleSvc                *developer_console.ConsoleService
	devConsoleHandler            *developer_console.HTTPHandler
	rollbackRepo                 *update.RollbackRepository
	journalMgr                   *update.JournalManager
	rollbackPointStore           *update.RollbackPointStore
	generationMgr                *update.GenerationManager
	sideEffectAssessor           *update.SideEffectAssessor
	updateMigrationExecutor      *update.MigrationExecutor
	rollbackPlanner              *update.RollbackPlanner
	rollbackExecutorV2           *update.RollbackExecutorV2
	recoveryMgr                  *update.RecoveryManager
	migrationRepo                *migration.MigrationRepository
	migrationGraphResolver       *migration.MigrationGraphResolver
	migrationPlanner             *migration.MigrationPlanner
	migrationSnapshotMgr         *migration.SnapshotManager
	migrationCheckpointMgr       *migration.CheckpointManager
	migrationValidator           *migration.PreconditionValidator
	migrationExecutor            *migration.MigrationExecutor
	canaryRepo                   *canary.CanaryRepository
	canaryStageMgr               *canary.StageManager
	canaryRouter                 *canary.GenerationRouter
	canaryHealthCollector        *canary.HealthMetricsCollector
	canaryHealthEvaluator        *canary.HealthEvaluator
	canaryCohortResolver         *canary.CohortResolver
	canaryShadowMgr              *canary.ShadowManager
	canaryOwnershipResolver      *canary.BackgroundOwnershipResolver
	initCtx                      context.Context
	initCancel                   context.CancelFunc
	container                    *Container
	candidateMgr                 *CandidateContributionManager
	gameHost                     *gamehost.GameHostContainer
	productionArchiveUpdater     *ProductionArchiveUpdater
}
