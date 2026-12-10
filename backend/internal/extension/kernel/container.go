package kernel

import (
	"context"
	"errors"
	"fmt"
	"time"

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
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/eventbridge"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	approvalexec "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/extension_center"
	"github.com/u-ai/backend/internal/extension/kernel/extension_detail"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/extension_slots"
	"github.com/u-ai/backend/internal/extension/kernel/hook"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/lifecycle_manager"
	"github.com/u-ai/backend/internal/extension/kernel/migration"
	"github.com/u-ai/backend/internal/extension/kernel/observability"
	"github.com/u-ai/backend/internal/extension/kernel/package_distribution"
	"github.com/u-ai/backend/internal/extension/kernel/package_security"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/resource"
	"github.com/u-ai/backend/internal/extension/kernel/retrievalcutover"
	"github.com/u-ai/backend/internal/extension/kernel/routecache"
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
	"github.com/u-ai/backend/internal/extension/runtimegate"
	"github.com/u-ai/backend/internal/gamehost"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/pkg/resourceuri"
	amitialog "log"
)

type MCPDuplicateDetail struct {
	ToolID     string `json:"toolId"`
	ServerID   string `json:"serverId"`
	Owner      string `json:"owner"`
	Generation int64  `json:"generation"`
	DetectedAt string `json:"detectedAt"`
}

type MCPDuplicateMetricProvider interface {
	CountUnresolved(ctx context.Context) (int64, error)
	ListUnresolved(ctx context.Context) ([]MCPDuplicateDetail, error)
}

type ChannelSandboxPolicy struct {
	Enabled      bool
	AllowNetwork bool
	Root         string
}

type ChannelSandboxPolicySource interface {
	ChannelSandboxPolicy(channelID string) (ChannelSandboxPolicy, bool)
}

type Container struct {
	ChannelSandbox         ChannelSandboxPolicySource
	Store                  *sqlite.Store
	TransactionManager     *sqlite.TransactionManager
	DefinitionRepository   domain.DefinitionRepository
	InstallationRepository domain.InstallationRepository
	ModuleRepository       sqlite.ModuleRepository
	ContributionRepository sqlite.ContributionRepository
	EnablementStore        enablement.StateStore
	RuntimeRepository      domain.RuntimeRepository
	ExtensionStateStore    *sqlite.ExtensionStateStoreRepository
	OperationRepository    sqlite.OperationRepository
	ScopeRepository        sqlite.ScopeRepository
	PermissionRepository   sqlite.PermissionRepository
	ResourceRepository     sqlite.ResourceRepository

	PackageSecurity           *package_security.PackageSecurityService
	ExtensionCenterService    *extension_center.CenterService
	ExtensionDetailService    *extension_detail.DetailService
	PackageRepository         *PackageRepository
	PackageArtifactStore      *PackageArtifactStore
	PackageGenerationStore    *PackageGenerationStore
	ArtifactMaintenance       *PackageArtifactMaintenance
	PackageTrustRepository    *PackageTrustRepository
	UserDataSnapshotStore     *UserDataSnapshotStore
	ResourceSnapshotStore     *ResourceSnapshotStore
	PackageSnapshotRepo       *PackageSnapshotRepository
	LifecycleManager          *lifecycle_manager.Manager
	ContributionRegistry      *contribution.ContributionRegistry
	ContributionInstaller     *TypedContributionInstaller
	DependencyResolver        dependency.Resolver
	RuntimeSupervisor         runtime_supervisor.Supervisor
	ExecutionKernel           *execution.ExecutionPipeline
	ApprovalBroker            *execution.ApprovalBroker
	SecretBroker              *secret.Broker
	HostAPIGateway            *host_api.DefaultGateway
	PermissionBroker          permission.PermissionBroker
	PermissionDefinitions     *permission.PermissionDefinitionRegistry
	ScopeManager              scope.ScopeManager
	AgentSkillCatalog         *agent_skill.AgentSkillCatalog
	AgentSkillRuntime         *AgentSkillRuntime
	AcquisitionSkillPort      *canonicalSkillInstallBridge
	WorkflowRegistry          *workflow.WorkflowRegistry
	WorkflowExecutor          *workflow.WorkflowExecutor
	WorkflowTriggerManager    *workflow.TriggerManager
	WorkflowDefRepo           *sqlite.WorkflowDefinitionRepository
	WorkflowInstallationRepo  *sqlite.WorkflowInstallationRepository
	WorkflowDeviceCatalogRepo *sqlite.WorkflowDeviceCatalogRepository
	WorkflowExecRepo          *sqlite.WorkflowExecutionRepository
	WorkflowModelGenerator    WorkshopModelGenerator
	EnablementService         *enablement.EnablementService
	EnablementResolver        enablement.EffectiveStateResolver
	PluginActivation          *PluginActivationCoordinator

	ToolRegistry           *capability.ToolRegistry
	AdapterRegistry        *capability.RuntimeAdapterRegistry
	PluginAdapters         *plugincontract.AdapterRegistry
	PluginServices         *plugincontract.ServiceCatalog
	PluginRoutes           *plugincontract.ContributionRouter
	PluginBroker           *PluginBroker
	AdapterProviderHandler *adapterprovider.SupervisorHandler
	RuntimeObservability   *RuntimeObservabilityBridge
	RuntimeMaintenance     *RuntimeMaintenanceBridge
	Workspace              *WorkspaceBridge
	ChatImport             *ChatImportBridge
	Storage                *StorageBridge
	ChatLogs               *ChatLogsBridge
	ToolFacade             *ToolFacade

	ExecutionService *coreexec.ExecutionService

	HostCommandRegistry *HostCommandRegistry

	TaskRepository     *sqlite.TaskRepository
	TaskRuntimeService *task_runtime.TaskRuntimeService
	TaskHandler        *task_runtime.TaskRuntimeHandler

	ScheduleService    *schedule.ScheduleService
	ScheduleRepository *sqlite.ScheduleRepository

	WASMRuntimeFactory *wasm_runtime.WASMRuntimeFactory
	WASMModuleManager  *wasm_runtime.ModuleManager
	WASMHostGateway    *wasm_runtime.HostGateway
	WASMDefinitionRepo *sqlite.WASMDefinitionRepository

	TrustedServiceSupervisor *trusted_service.ProcessSupervisor
	TrustedServiceFactory    *trusted_service.TrustedServiceFactory
	ServiceDefinitions       ServiceDefinitionRegistry
	NodeEnvironmentResolver  script_host.NodeEnvironmentResolver
	HostArtifactResolver     script_host.ArtifactResolver
	HookService              *hook.Service
	EventService             *event.Service
	EventRuntimeBridge       *event.RuntimeBridge
	HostEventEmitter         event.HostEventEmitter
	LifecycleEventEmitter    *event.LifecycleEventEmitter
	JSRuntimeFactory         *javascript_main.RuntimeFactory
	EventDeliveryAdapter     *javascript_main.EventDeliveryAdapter

	UIHost                         *ui_contribution.UIHost
	UIHostNotifier                 *SSEUIHostNotifier
	ClipboardHostBridge            *BridgeClipboardHost
	UIContributionRepo             *sqlite.SQLiteUIContributionRepository
	SlotRegistry                   *extension_slots.SlotRegistry
	PageHost                       *extension_page_host.PageHost
	SchemaValidator                *schema_ui.Validator
	SchemaCompilerCache            *schema_ui.CompilerCache
	SchemaRegistry                 *schema_ui.SchemaRegistry
	OrderingEngine                 *ui_ordering.OrderingEngine
	UIProviderRegistry             *ui_provider.Registry
	ExtRoot                        string
	ResourceLinks                  *ResourceLinkManager
	ContextualScopeSnapshotCreator func(context.Context, string, string, int64, string, string) (string, error)

	DesktopHost              *desktop.DesktopHost
	DesktopAPI               *desktop.DesktopAPI
	DesktopActionBridge      *DesktopActionBridge
	DesktopPetPluginBoundary *plugin_boundary.DesktopPetPluginBoundary
	PackageDistribution      *package_distribution.Service

	ObservabilityStore observability.StorageBackend

	DevConsoleService *developer_console.ConsoleService
	DevConsoleRepo    *developer_console.DiagnosticRepository
	DevConsoleHandler *developer_console.HTTPHandler
	TrustService      *trust.TrustService
	AmitiaxInstaller  *amitiax.Installer
	DevModeRegistry   *dev_mode.WorkspaceRegistry
	DevModePipeline   *dev_mode.RebuildPipeline
	DevModeReloader   *dev_mode.RuntimeReloader
	DevModeSessions   *dev_mode.SessionManager
	DevModeStore      *dev_mode.SQLiteWorkspaceStore

	UpdateRecoveryManager *update.RecoveryManager

	MigrationRepository    *migration.MigrationRepository
	MigrationExecutor      *migration.MigrationExecutor
	MigrationGraphResolver *migration.MigrationGraphResolver
	MigrationPlanner       *migration.MigrationPlanner
	MigrationSnapshotMgr   *migration.SnapshotManager
	MigrationCheckpointMgr *migration.CheckpointManager
	MigrationValidator     *migration.PreconditionValidator

	RollbackRepository  *update.RollbackRepository
	JournalManager      *update.JournalManager
	RollbackExecutorV2  *update.RollbackExecutorV2
	RollbackPlanner     *update.RollbackPlanner
	RollbackPointStore  *update.RollbackPointStore
	UpdateGenerationMgr *update.GenerationManager
	UpdateMigrationExec *update.MigrationExecutor

	CanaryRepository        *canary.CanaryRepository
	CanaryStageManager      *canary.StageManager
	CanaryGenerationRouter  *canary.GenerationRouter
	CanaryHealthCollector   *canary.HealthMetricsCollector
	CanaryHealthEvaluator   *canary.HealthEvaluator
	CanaryCohortResolver    *canary.CohortResolver
	CanaryShadowManager     *canary.ShadowManager
	CanaryOwnershipResolver *canary.BackgroundOwnershipResolver

	CandidateMgr *CandidateContributionManager
	CandidateNS  *CandidateNamespace

	MCPDuplicateProvider MCPDuplicateMetricProvider

	PageSessionRepository *sqlite.SQLitePageSessionRepository
	CandidateRepository   *CandidateRepository

	GameHost *gamehost.GameHostContainer

	RuntimeProfile              runtimeprofile.Profile
	RuntimePolicy               runtimeprofile.Policy
	RuntimeIdentity             runtimeidentity.Identity
	DeviceRegistry              *host_registry.Registry
	DeviceRuntimePresence       *host_registry.DeviceRuntimePresenceAdapter
	DeviceRuntimeSessions       *deviceruntime.Service
	CapabilityProviders         *capability.ProviderRegistry
	ProviderLifecycle           *capability.ProviderLifecycleService
	ProviderExecutionResolver   *capability.ProviderRuntimeExecutionResolver
	ExtensionProviderReconciler *capability.ExtensionProviderReconciler
	ProviderInstanceReconciler  capability.ProviderInstanceReconciler
	CapabilityService           *capability.CapabilityService

	BuiltinCatalog         *builtin.Catalog
	BuiltinBootstrapper    *builtin.Bootstrapper
	BuiltinHandlerRegistry *builtin.HandlerRegistry

	ProviderInvocationService *capability.ProviderInvocationService
	ProviderInvoker           *KernelProviderInvoker

	EventBridgePublisher *eventbridge.Publisher

	AndroidNativeProvider capability.AndroidProvider

	NativeBridgeRelay interface{}

	AcquisitionService *acquisition.AcquisitionService
	MCPBindings        MCPBindingService
	ResourceResolver   *resourceuri.PhysicalResolver

	BackgroundRemovalRegistry backgroundremoval.Registry
	ChannelResolver           delivery.ChannelResolver

	ToolExecutor        capability.ToolExecutor
	ProviderRouter      *providerrouter.Router
	RouteCache          *routecache.Cache
	RetrievalCutover    *retrievalcutover.Unit
	EnablementMetadata  *enablement.MetadataIndex
	ScopedEventRegistry *event.ScopedRegistry
	ResourceGovernor    *resource.Governor
	CreationChain       *acquisition.CreationChain
	CandidateCatalog    *acquisition.CandidateCatalog
	ReleaseRegistry     *acquisition.ReleaseRegistry

	AcquisitionProvisioner    *acquisition.ProvisionedInstaller
	PromotedProviderRegistrar capability.PromotedProviderRegistrar
}

func (c *Container) SetAcquisitionProvisioner(port acquisition.CandidateProvisioningPort) {
	if c == nil || c.AcquisitionProvisioner == nil {
		return
	}
	c.AcquisitionProvisioner.SetPort(port)
}

// EnsureAcquisitionAuthority assembles the single acquisition authority for a
// container that was built without the full kernel builder. It only wires the
// explicit-source discovery path plus the delegated provisioning installer, so
// hosts that drive capability acquisition through declared candidate specs get
// the same lifecycle as the full builder.
func EnsureAcquisitionAuthority(c *Container) error {
	if c == nil {
		return errors.New("kernel: container is required")
	}
	if c.ApprovalBroker == nil {
		c.ApprovalBroker = approvalexec.NewApprovalBroker()
	}
	if c.CapabilityProviders != nil && c.PromotedProviderRegistrar == nil {
		c.PromotedProviderRegistrar = capability.NewPromotedProviderRegistrar(nil, c.CapabilityProviders)
	}
	if c.AcquisitionService != nil {
		return nil
	}
	if c.CapabilityProviders == nil {
		return errors.New("kernel: provider registry is required to assemble acquisition authority")
	}
	installer := acquisition.NewProvisionedInstaller(nil)
	sourceRegistry := acquisition.NewSourceRegistry()
	sourceRegistry.Register(acquisition.NewExplicitSource())
	if c.CreationChain == nil {
		c.CreationChain = acquisition.NewCreationChain()
	}
	if c.CandidateCatalog == nil {
		c.CandidateCatalog = acquisition.NewCandidateCatalog()
	}
	service, err := acquisition.NewAcquisitionService(acquisition.AcquisitionDependencies{
		CapabilityService: capability.NewCapabilityService(c.CapabilityProviders),
		ProviderRegistry:  c.CapabilityProviders,
		SourceRegistry:    sourceRegistry,
		InstallerRegistry: acquisition.NewMinimalInstallerRegistry(installer),
		PolicyEngine:      acquisition.NewPolicyEngine(),
		DeploymentPlanner: acquisition.NewDeploymentPlanner(),
	})
	if err != nil {
		return fmt.Errorf("kernel: assemble acquisition authority: %w", err)
	}
	c.AcquisitionService = service
	c.AcquisitionProvisioner = installer
	if c.ApprovalBroker == nil {
		c.ApprovalBroker = approvalexec.NewApprovalBroker()
	}
	if c.PromotedProviderRegistrar == nil {
		c.PromotedProviderRegistrar = capability.NewPromotedProviderRegistrar(nil, c.CapabilityProviders)
	}
	return nil
}

func (c *Container) InvalidateRouteState() {
	if c == nil {
		return
	}
	if c.ProviderRouter != nil {
		c.ProviderRouter.InvalidateGeneration()
	}
	if c.RouteCache != nil {
		c.RouteCache.Reset()
	}
}

func (c *Container) Close() error {
	if c == nil {
		return nil
	}
	var firstErr error
	if c.PluginActivation != nil {
		c.PluginActivation.Stop()
	}
	if c.RuntimeSupervisor != nil {
		if stopper, ok := c.RuntimeSupervisor.(interface {
			StopAll(context.Context, runtime_supervisor.StopReason) error
		}); ok {
			if err := stopper.StopAll(context.Background(), runtime_supervisor.StopReasonManual); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	if c.JSRuntimeFactory != nil {
		if errs := c.JSRuntimeFactory.StopAll(context.Background(), "host_shutdown"); len(errs) > 0 && firstErr == nil {
			firstErr = errors.Join(errs...)
		}
	}
	if c.TrustedServiceSupervisor != nil {
		if err := c.TrustedServiceSupervisor.StopAll(context.Background(), "host_shutdown"); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if c.ArtifactMaintenance != nil {
		c.ArtifactMaintenance.Stop()
	}

	if c.ScheduleService != nil {
		c.ScheduleService.Shutdown(context.Background())
	}

	if c.EventService != nil {
		c.EventService.Stop()
	}

	if c.HookService != nil {
		if err := c.HookService.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if c.PermissionBroker != nil {
		if broker, ok := c.PermissionBroker.(*permission.DefaultPermissionBroker); ok {
			if err := broker.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}

	if c.ExecutionKernel != nil && c.ExecutionKernel.IdempotencyGuard != nil {
		c.ExecutionKernel.IdempotencyGuard.Close()
	}

	if c.ResourceGovernor != nil {
		if err := c.ResourceGovernor.CloseAll(context.Background()); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if c.Store != nil {
		if err := c.Store.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if c.GameHost != nil {
		if err := c.GameHost.Shutdown(context.Background()); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (c *Container) IsExtensionActive(extensionID string) bool {
	if c == nil || c.InstallationRepository == nil {
		return true
	}
	inst, err := c.InstallationRepository.GetInstallation(context.Background(), domain.ExtensionID(extensionID))
	if err != nil {
		return false
	}
	return inst.InstallationState == domain.InstallationStateInstalled &&
		inst.EnablementState == domain.EnablementEnabled
}

func (c *Container) Recover(ctx context.Context) error {
	var recoverErrs []error
	quarantined := make(map[domain.ExtensionID]bool)
	if c.CandidateMgr != nil {
		if _, err := c.CandidateMgr.RecoverOrphanCandidates(ctx); err != nil {
			var candidateErr *CandidateRecoveryError
			if ctx.Err() != nil || !errors.As(err, &candidateErr) {
				return fmt.Errorf("kernel: recover orphan candidates: %w", err)
			}
			for _, failure := range candidateErr.Failures {
				quarantined[failure.ExtensionID] = true
			}
			recoverErrs = append(recoverErrs, fmt.Errorf("kernel: recover orphan candidates: %w", err))
		}
	}

	if c.DevModeReloader != nil {
		if cleaned := c.DevModeReloader.RecoverStaleInstances(ctx); cleaned > 0 {
			fmt.Printf("kernel: recovered %d stale runtime instances from cleanup failures\n", cleaned)
		}
	}

	// RSI 候选晋升的产物在激活时写入权威 ContributionRepository；进程重启后在此
	// 重放，保证普通聊天仍能发现这些工具/Skill。已安装扩展仍走下方安装链路。
	if c.ContributionInstaller != nil {
		recovered, err := c.ContributionInstaller.RecoverPromotedContributions(ctx)
		if err != nil {
			recoverErrs = append(recoverErrs, fmt.Errorf("kernel: recover promoted contributions: %w", err))
		} else if len(recovered) > 0 {
			fmt.Printf("kernel: recovered %d promoted contribution set(s): %v\n", len(recovered), recovered)
		}
	}

	insts, err := c.InstallationRepository.ListInstallations(ctx)
	if err != nil {
		return errors.Join(errors.Join(recoverErrs...), fmt.Errorf("kernel: recover installations: %w", err))
	}
	for _, inst := range insts {
		if inst.InstallationState != domain.InstallationStateInstalled {
			continue
		}
		if quarantined[inst.ExtensionID] {
			runtimegate.Set(string(inst.ExtensionID), false)
			if inst.EnablementState != domain.EnablementRequiresRecovery {
				inst.EnablementState = domain.EnablementRequiresRecovery
				inst.UpdatedAt = time.Now().UTC()
				if err := c.InstallationRepository.PutInstallation(ctx, inst); err != nil {
					recoverErrs = append(recoverErrs, fmt.Errorf("kernel: quarantine extension %s: %w", inst.ExtensionID, err))
				}
			}
			continue
		}
		runtimegate.Set(string(inst.ExtensionID), inst.EnablementState == domain.EnablementEnabled || inst.EnablementState == domain.EnablementRequiresRecovery)
		var recoveredDefinition *domain.ExtensionDefinition
		if definition, definitionErr := c.DefinitionRepository.GetExtension(ctx, inst.ExtensionID, inst.InstalledVersion); definitionErr == nil {
			recoveredDefinition = &definition
			if c.ExtensionProviderReconciler != nil {
				if err := c.ExtensionProviderReconciler.ReconcileDefinitions(definition); err != nil {
					recoverErrs = append(recoverErrs, fmt.Errorf("kernel: reconcile providers for %s: %w", inst.ExtensionID, err))
					c.markRequiresRecovery(ctx, inst)
					continue
				}
			}
			if permissionErr := restorePackagePermissionsFromDefinition(ctx, c.PermissionRepository, inst.ExtensionID, definition); permissionErr != nil {
				recoverErrs = append(recoverErrs, fmt.Errorf("kernel: restore package permissions for %s: %w", inst.ExtensionID, permissionErr))
				c.markRequiresRecovery(ctx, inst)
				continue
			}
		}
		contribs, err := c.ContributionRepository.ListContributions(ctx, inst.ExtensionID)
		if err != nil {
			recoverErrs = append(recoverErrs, fmt.Errorf("kernel: list contributions for %s: %w", inst.ExtensionID, err))
			c.markRequiresRecovery(ctx, inst)
			continue
		}
		for _, cd := range contribs {
			bc := &contribution.BaseContribution{
				ID:        string(cd.ID),
				Type:      contribution.ContributionType(cd.Kind),
				Extension: string(cd.ExtensionID),
				Module:    string(cd.ModuleID),
				Enabled:   true,
			}
			if err := c.ContributionRegistry.Register(bc); err != nil {
				amitialog.Printf("[original-error] %v", err)
			}
		}
		extSubject := enablement.StateSubject{
			Kind: enablement.SubjectExtension,
			ID:   string(inst.ExtensionID),
		}
		if _, err := c.EnablementStore.Get(ctx, extSubject); err != nil {
			if inst.EnablementState == domain.EnablementEnabled {
				if err := c.EnablementStore.SetEnablement(ctx, extSubject, enablement.EnablementEnabled); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			} else {
				if err := c.EnablementStore.SetEnablement(ctx, extSubject, enablement.EnablementDisabled); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			}
		}
		if inst.EnablementState == domain.EnablementEnabled || inst.EnablementState == domain.EnablementRequiresRecovery {
			if inst.EnablementState == domain.EnablementRequiresRecovery {
				inst.EnablementState = domain.EnablementEnabled
				inst.UpdatedAt = time.Now().UTC()
				if err := c.InstallationRepository.PutInstallation(ctx, inst); err != nil {
					recoverErrs = append(recoverErrs, fmt.Errorf("kernel: reset recovery state for %s: %w", inst.ExtensionID, err))
					c.markRequiresRecovery(ctx, inst)
					continue
				}
			}
			modules, err := c.ModuleRepository.ListModules(ctx, inst.ExtensionID)
			if err != nil {
				recoverErrs = append(recoverErrs, fmt.Errorf("kernel: list modules for %s: %w", inst.ExtensionID, err))
				c.markRequiresRecovery(ctx, inst)
				continue
			}
			if err := c.registerServiceModuleDefinitions(ctx, inst.ExtensionID, inst.InstalledVersion, modules); err != nil {
				recoverErrs = append(recoverErrs, fmt.Errorf("kernel: restore service definitions for %s: %w", inst.ExtensionID, err))
				c.markRequiresRecovery(ctx, inst)
				continue
			}
			for _, mod := range modules {
				modSubject := enablement.StateSubject{
					Kind:     enablement.SubjectModule,
					ID:       string(mod.ID),
					ParentID: string(inst.ExtensionID),
				}
				if err := c.EnablementStore.SetEnablement(ctx, modSubject, enablement.EnablementEnabled); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			}

			gameHostOwned := make(map[domain.ModuleID]struct{})
			for _, cd := range contribs {
				if cd.EffectiveAdapter() != domain.ContributionAdapterGame {
					continue
				}
				moduleIDs, err := gameHostContributionRuntimeModules(cd)
				if err != nil {
					continue
				}
				for _, moduleID := range moduleIDs {
					gameHostOwned[moduleID] = struct{}{}
				}
			}

			c.ensureGameHostServicePermissionGrants(ctx, inst.ExtensionID, gameHostOwned, modules)

			runtimeFailed := false
			runtimeResults := make(map[domain.ModuleID]capability.RuntimeReadyResult)
			if c.RuntimeSupervisor != nil && (c.PluginActivation == nil || c.PluginActivation.Resident(string(inst.ExtensionID))) {
				for _, mod := range modules {
					if isGameHostOwnedRuntimeModule(gameHostOwned, mod.ID) {
						continue
					}
					if mod.Runtime != nil && mod.Runtime.Type != "" && mod.Runtime.Type != domain.RuntimeTypeBuiltin {
						spec := buildModuleInstanceSpec(inst.ExtensionID, mod.ID, mod.Runtime, inst.Generation)
						result := c.RuntimeSupervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
							DefinitionID: spec.DefinitionID,
							Desired:      runtime_supervisor.DesiredRunning,
							Spec:         spec,
						})
						if result.Error != nil || result.Actual != runtime_supervisor.ActualReady {
							c.recordReconcileFailure(ctx, inst.ExtensionID, result)
							if result.Error != nil {
								recoverErrs = append(recoverErrs, fmt.Errorf("kernel: runtime reconcile failed for %s module %s: actual=%s: %w", inst.ExtensionID, mod.ID, result.Actual, result.Error))
							} else {
								recoverErrs = append(recoverErrs, fmt.Errorf("kernel: runtime reconcile failed for %s module %s: actual=%s", inst.ExtensionID, mod.ID, result.Actual))
							}
							runtimeFailed = true
						} else {
							runtimeResults[mod.ID] = capability.RuntimeReadyResult{
								InstanceID: result.InstanceID,
								Health:     string(result.Health),
							}
						}
					}
				}
			}

			if runtimeFailed {
				c.markRequiresRecovery(ctx, inst)
				continue
			}

			if c.ContributionInstaller != nil {
				if err := c.ContributionInstaller.RecoverContributions(ctx, inst.ExtensionID); err != nil {
					recoverErrs = append(recoverErrs, fmt.Errorf("kernel: recover typed contributions for %s: %w", inst.ExtensionID, err))
					c.markRequiresRecovery(ctx, inst)
					continue
				}
			}
			if c.ProviderInstanceReconciler != nil && recoveredDefinition != nil {
				if _, err := c.ProviderInstanceReconciler.ActivateExtension(*recoveredDefinition, runtimeResults); err != nil {
					recoverErrs = append(recoverErrs, fmt.Errorf("kernel: restore provider instances for %s: %w", inst.ExtensionID, err))
					c.markRequiresRecovery(ctx, inst)
				}
			}
		}
	}
	if c.WorkflowExecutor != nil {
		if err := c.WorkflowExecutor.Recover(ctx, 100); err != nil {
			recoverErrs = append(recoverErrs, fmt.Errorf("kernel: recover workflow executions: %w", err))
		}
	}
	if len(recoverErrs) > 0 {
		return fmt.Errorf("kernel: recover encountered %d error(s): %w", len(recoverErrs), errors.Join(recoverErrs...))
	}
	c.assertNoDuplicateOwnerSource(ctx)
	return nil
}

func (c *Container) ReconcileProviderRuntimeState(ctx context.Context, runtimeType capability.RuntimeType) error {
	if c == nil || c.CapabilityProviders == nil || c.AdapterRegistry == nil || runtimeType == "" {
		return nil
	}
	var reconcileErrs []error
	for _, provider := range c.CapabilityProviders.SnapshotDefinitions() {
		if provider == nil || provider.Runtime.RuntimeType != runtimeType {
			continue
		}
		adapter, ok := c.AdapterRegistry.Resolve(provider.Runtime)
		if !ok || adapter == nil || !adapter.Supports(provider.Runtime) {
			reconcileErrs = append(reconcileErrs, fmt.Errorf("provider %s runtime adapter %s is unavailable", provider.ID, runtimeType))
			continue
		}
		health := adapter.Health(ctx, provider.Runtime)
		availability := capability.ProviderAvailabilityUnknown
		if health == capability.HealthReady || health == capability.HealthDegraded {
			availability = capability.ProviderAvailabilityAvailable
		}
		for _, instance := range c.CapabilityProviders.ListInstancesByProvider(provider.ID) {
			if instance == nil {
				continue
			}
			if instance.Health != health {
				if c.ProviderLifecycle != nil {
					if err := c.ProviderLifecycle.UpdateInstanceHealth(instance.ID, health); err != nil {
						reconcileErrs = append(reconcileErrs, fmt.Errorf("update provider instance %s health: %w", instance.ID, err))
					}
				} else if err := c.CapabilityProviders.UpdateInstanceHealth(instance.ID, health); err != nil {
					reconcileErrs = append(reconcileErrs, fmt.Errorf("update provider instance %s health: %w", instance.ID, err))
				}
			}
			if instance.Availability != availability {
				if c.ProviderLifecycle != nil {
					if err := c.ProviderLifecycle.UpdateInstanceAvailability(instance.ID, availability); err != nil {
						reconcileErrs = append(reconcileErrs, fmt.Errorf("update provider instance %s availability: %w", instance.ID, err))
					}
				} else if err := c.CapabilityProviders.UpdateInstanceAvailability(instance.ID, availability); err != nil {
					reconcileErrs = append(reconcileErrs, fmt.Errorf("update provider instance %s availability: %w", instance.ID, err))
				}
			}
		}
	}
	return errors.Join(reconcileErrs...)
}

func (c *Container) assertNoDuplicateOwnerSource(ctx context.Context) {
	if c.MCPDuplicateProvider != nil {
		if count, err := c.MCPDuplicateProvider.CountUnresolved(ctx); err == nil && count > 0 {
			if details, listErr := c.MCPDuplicateProvider.ListUnresolved(ctx); listErr == nil {
				for _, d := range details {
					fmt.Printf("[kernel-startup-assert] duplicate_mcp_tool_registration: toolID=%s serverID=%s owner=%s generation=%d detectedAt=%s\n", d.ToolID, d.ServerID, d.Owner, d.Generation, d.DetectedAt)
				}
			}
			fmt.Printf("[kernel-startup-assert] WARNING: %d unresolved duplicate MCP tool registration(s) detected\n", count)
		}
	}
}

func (c *Container) markRequiresRecovery(ctx context.Context, inst domain.ExtensionInstallation) {
	if c == nil || c.InstallationRepository == nil {
		return
	}
	inst.EnablementState = domain.EnablementRequiresRecovery
	inst.UpdatedAt = time.Now().UTC()
	if err := c.InstallationRepository.PutInstallation(ctx, inst); err != nil {
		amitialog.Printf("[original-error] %v", err)
	}
}
