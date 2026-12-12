package kernel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	appconfig "github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/artifact"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/conversationstream"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/desktoppet/integration"
	"github.com/u-ai/backend/internal/desktoppet/plugin_boundary"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/deviceruntime"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/adapterprovider"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/amitiax"
	"github.com/u-ai/backend/internal/extension/kernel/authority"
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
	kernelmcpinstaller "github.com/u-ai/backend/internal/extension/kernel/mcp/installer"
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
	"github.com/u-ai/backend/internal/extension/mcpruntime"
	"github.com/u-ai/backend/internal/gamehost"
	"github.com/u-ai/backend/internal/gamehost/hostapi"
	"github.com/u-ai/backend/internal/gamehost/integration/service_definition"
	"github.com/u-ai/backend/internal/gamehost/upgrade"
	"github.com/u-ai/backend/internal/imagegen"
	"github.com/u-ai/backend/internal/imageintelligence"
	"github.com/u-ai/backend/internal/imageprovider"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval/local"
	"github.com/u-ai/backend/internal/media"
	"github.com/u-ai/backend/internal/nativebridge"
	"github.com/u-ai/backend/internal/platform/process"
	"github.com/u-ai/backend/internal/runtimehost"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeorchestrator"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/scriptruntime/commandenv"
	"github.com/u-ai/backend/internal/uiagent"
	"github.com/u-ai/backend/internal/uiagent/preview"
	"github.com/u-ai/backend/internal/uiagent/preview/adapters"
	"github.com/u-ai/backend/internal/uiagent/schema"
	"github.com/u-ai/backend/internal/uiagent/source"
	"github.com/u-ai/backend/internal/vision"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/pkg/resourceuri"
	"github.com/u-ai/backend/pkg/sse"
	"github.com/u-ai/backend/pkg/util"
)

func approvalAuditActorType(principalType string) observability.ActorType {
	switch strings.TrimSpace(principalType) {
	case "local_ui", "trusted_device":
		return observability.ActorUser
	case "extension":
		return observability.ActorExtension
	default:
		return observability.ActorSystem
	}
}

type ContainerBuilder struct {
	dbPath                       string
	extRoot                      string
	db                           *sql.DB
	scopeRelationDB              *sql.DB
	characterReader              CharacterReader
	characterRevisionReader      CharacterRevisionReader
	conversationReader           ConversationReader
	extensionDataSources         ExtensionDataSource
	memoryQueryService           MemoryQueryService
	nodeEnvironmentResolver      script_host.NodeEnvironmentResolver
	hostArtifactResolver         script_host.ArtifactResolver
	androidLinuxProvider         interface{}
	androidNativeProvider        capability.AndroidProvider
	iosNativeProvider            capability.IOSProvider
	host                         runtimehost.RuntimeHost
	visionSvc                    vision.Service
	imagegenSvc                  imagegen.Service
	imageProviderRegistry        *imageprovider.Registry
	resourceResolver             *resourceuri.PhysicalResolver
	gameHostArchiveUpdater       GameHostArchiveUpdater
	mediaService                 *media.Service
	artifactService              *artifact.Service
	workspaceService             *workspace.Service
	browserProvider              browser.BrowserProvider
	desktopPetPluginCapabilities *integration.DesktopPetPluginCapabilities
	runtimeProfile               runtimeprofile.Profile
	runtimePolicy                runtimeprofile.Policy
	runtimeIdentity              runtimeidentity.Identity
	kernelRuntime                *Runtime
	releaseSigningKeys           []acquisition.SigningKey
	releaseRegistryErr           error
	releaseStorePath             string

	mcpRepository          *mcp.Repository
	mcpRuntimeConnectPort  acquisition.MCPRuntimeConnectPort
	mcpPersistence         acquisition.MCPPersistencePort
	mcpExisting            acquisition.MCPExistingConnectPort
	acquisitionSkillPort   acquisition.SkillInstallPort
	acquisitionSkillSource acquisition.Source

	meshHub                  *server.ConnectionHub
	pendingInvocationManager *capability.PendingInvocationManager
	pendingTaskManager       *task_runtime.PendingTaskManager
	taskOwnershipBinding     *task_runtime.OwnedRuntimeBinding

	nativeBridgeRelay *nativebridge.RelayHandler

	backgroundBootstrapFunc func() (backgroundremoval.Registry, error)

	workshopModelGenerator WorkshopModelGenerator
	modelGateway           ModelGatewayPort

	channelStore                capability.ChannelStore
	agentAdminController        AgentAdminToolController
	conversationMessageSender   ConversationMessageSender
	conversationMessageAppender ConversationMessageAppender
	conversationCreator         ConversationCreator
	conversationLister          ConversationLister
	conversationDeleter         ConversationDeleter
	conversationWorkspace       ConversationWorkspaceResolver
	conversationTurnController  ConversationTurnController
	conversationArchiver        ConversationArchiver
	conversationReorderer       ConversationReorderer
	conversationTurns           ConversationTurnsReader
	conversationUpdater         ConversationUpdater
	conversationPinner          ConversationPinner
	conversationForker          ConversationForker
	modelDefaultsProvider       ModelDefaultsProvider
	directoryLister             DirectoryLister
	directoryCreator            DirectoryCreator
	skillCatalog                *agent_skill.AgentSkillCatalog
	projectLister               ProjectLister
	projectCreator              ProjectCreator
	projectUpdater              ProjectUpdater
	projectReorderer            ProjectReorderer
	projectDeleter              ProjectDeleter
	vectorStore                 ExtensionVectorStore
}

type WorkshopModelGenerator interface {
	GenerateWorkshopJSON(ctx context.Context, systemPrompt string, userPrompt string) (string, string, string, error)
}

func NewContainerBuilder() *ContainerBuilder {
	authority.MustValidate()
	return &ContainerBuilder{
		runtimeProfile: runtimeprofile.ProfileLocal,
		runtimePolicy:  runtimeprofile.PolicyFor(runtimeprofile.ProfileLocal),
	}
}

func (b *ContainerBuilder) WithDBPath(path string) *ContainerBuilder {
	b.dbPath = path
	return b
}

func (b *ContainerBuilder) WithExtensionRoot(root string) *ContainerBuilder {
	b.extRoot = root
	return b
}

func (b *ContainerBuilder) WithDB(db *sql.DB) *ContainerBuilder {
	b.db = db
	return b
}

func (b *ContainerBuilder) WithScopeRelationDB(db *sql.DB) *ContainerBuilder {
	b.scopeRelationDB = db
	return b
}

func (b *ContainerBuilder) WithDesktopPetPluginCapabilities(caps integration.DesktopPetPluginCapabilities) *ContainerBuilder {
	b.desktopPetPluginCapabilities = &caps
	return b
}

func (b *ContainerBuilder) WithCharacterReader(r CharacterReader) *ContainerBuilder {
	b.characterReader = r
	return b
}

func (b *ContainerBuilder) WithCharacterRevisionReader(r CharacterRevisionReader) *ContainerBuilder {
	b.characterRevisionReader = r
	return b
}

func (b *ContainerBuilder) WithConversationReader(r ConversationReader) *ContainerBuilder {
	b.conversationReader = r
	return b
}

func (b *ContainerBuilder) WithExtensionDataSources(sources ExtensionDataSource) *ContainerBuilder {
	b.extensionDataSources = sources
	return b
}

func (b *ContainerBuilder) WithMemoryQueryService(s MemoryQueryService) *ContainerBuilder {
	b.memoryQueryService = s
	return b
}

func (b *ContainerBuilder) WithMeshHub(hub *server.ConnectionHub) *ContainerBuilder {
	b.meshHub = hub
	return b
}

func (b *ContainerBuilder) WithPendingInvocationManager(mgr *capability.PendingInvocationManager) *ContainerBuilder {
	b.pendingInvocationManager = mgr
	return b
}

func (b *ContainerBuilder) WithNodeEnvironmentResolver(
	resolver script_host.NodeEnvironmentResolver,
) *ContainerBuilder {
	b.nodeEnvironmentResolver = resolver
	return b
}

func (b *ContainerBuilder) WithHostArtifactResolver(
	resolver script_host.ArtifactResolver,
) *ContainerBuilder {
	b.hostArtifactResolver = resolver
	return b
}

func (b *ContainerBuilder) WithNativeBridgeRelay(relay *nativebridge.RelayHandler) *ContainerBuilder {
	b.nativeBridgeRelay = relay
	return b
}

func (b *ContainerBuilder) WithRuntimeHost(
	host runtimehost.RuntimeHost,
) *ContainerBuilder {
	b.host = host
	return b
}

func (b *ContainerBuilder) WithRuntimeIdentity(identity runtimeidentity.Identity) *ContainerBuilder {
	b.runtimeIdentity = identity
	return b
}

func (b *ContainerBuilder) WithKernelRuntime(runtime *Runtime) *ContainerBuilder {
	b.kernelRuntime = runtime
	return b
}

func (b *ContainerBuilder) WithWorkshopModelGenerator(model WorkshopModelGenerator) *ContainerBuilder {
	b.workshopModelGenerator = model
	return b
}

func (b *ContainerBuilder) WithModelGateway(port ModelGatewayPort) *ContainerBuilder {
	b.modelGateway = port
	return b
}

func (b *ContainerBuilder) WithVisionService(svc vision.Service) *ContainerBuilder {
	b.visionSvc = svc
	return b
}

func (b *ContainerBuilder) WithImageGenService(svc imagegen.Service) *ContainerBuilder {
	b.imagegenSvc = svc
	return b
}

func (b *ContainerBuilder) WithImageProviderRegistry(reg *imageprovider.Registry) *ContainerBuilder {
	b.imageProviderRegistry = reg
	return b
}

func (b *ContainerBuilder) WithResourceResolver(resolver *resourceuri.PhysicalResolver) *ContainerBuilder {
	b.resourceResolver = resolver
	return b
}

func (b *ContainerBuilder) WithAndroidNativeProvider(provider capability.AndroidProvider) *ContainerBuilder {
	b.androidNativeProvider = provider
	return b
}

func (b *ContainerBuilder) WithIOSNativeProvider(provider capability.IOSProvider) *ContainerBuilder {
	b.iosNativeProvider = provider
	return b
}

type GameHostArchiveUpdater interface {
	UpdateArchive(ctx context.Context, extensionID string, archivePath string) (*gamehostKernelUpdateResult, error)
	GetPreviousArchivePath(ctx context.Context, extensionID string) (string, error)
}

type gamehostKernelUpdateResult = upgrade.KernelUpdateResult

func (b *ContainerBuilder) WithGameHostArchiveUpdater(updater GameHostArchiveUpdater) *ContainerBuilder {
	b.gameHostArchiveUpdater = updater
	return b
}

func (b *ContainerBuilder) WithMediaService(svc *media.Service) *ContainerBuilder {
	b.mediaService = svc
	return b
}

func (b *ContainerBuilder) WithArtifactService(svc *artifact.Service) *ContainerBuilder {
	b.artifactService = svc
	return b
}

func (b *ContainerBuilder) WithWorkspaceService(svc *workspace.Service) *ContainerBuilder {
	b.workspaceService = svc
	return b
}

func (b *ContainerBuilder) WithBrowserProvider(provider browser.BrowserProvider) *ContainerBuilder {
	b.browserProvider = provider
	return b
}

func (b *ContainerBuilder) WithRuntimeProfile(profile runtimeprofile.Profile) *ContainerBuilder {
	b.runtimeProfile = profile
	b.runtimePolicy = runtimeprofile.PolicyFor(profile)
	return b
}

func (b *ContainerBuilder) WithBackgroundBootstrapFunc(fn func() (backgroundremoval.Registry, error)) *ContainerBuilder {
	b.backgroundBootstrapFunc = fn
	return b
}

func (b *ContainerBuilder) WithChannelStore(store capability.ChannelStore) *ContainerBuilder {
	b.channelStore = store
	return b
}

func (b *ContainerBuilder) WithAgentAdminController(controller AgentAdminToolController) *ContainerBuilder {
	b.agentAdminController = controller
	return b
}

func (b *ContainerBuilder) WithConversationMessageSender(sender ConversationMessageSender) *ContainerBuilder {
	b.conversationMessageSender = sender
	return b
}

func (b *ContainerBuilder) WithConversationMessageAppender(appender ConversationMessageAppender) *ContainerBuilder {
	b.conversationMessageAppender = appender
	return b
}

func (b *ContainerBuilder) WithConversationCreator(creator ConversationCreator) *ContainerBuilder {
	b.conversationCreator = creator
	return b
}

func (b *ContainerBuilder) WithConversationLister(lister ConversationLister) *ContainerBuilder {
	b.conversationLister = lister
	return b
}

func (b *ContainerBuilder) WithConversationDeleter(deleter ConversationDeleter) *ContainerBuilder {
	b.conversationDeleter = deleter
	return b
}

func (b *ContainerBuilder) WithConversationWorkspaceResolver(resolver ConversationWorkspaceResolver) *ContainerBuilder {
	b.conversationWorkspace = resolver
	return b
}

func (b *ContainerBuilder) WithConversationTurnController(controller ConversationTurnController) *ContainerBuilder {
	b.conversationTurnController = controller
	return b
}

func (b *ContainerBuilder) WithConversationArchiver(archiver ConversationArchiver) *ContainerBuilder {
	b.conversationArchiver = archiver
	return b
}

func (b *ContainerBuilder) WithConversationReorderer(reorderer ConversationReorderer) *ContainerBuilder {
	b.conversationReorderer = reorderer
	return b
}

func (b *ContainerBuilder) WithConversationTurns(reader ConversationTurnsReader) *ContainerBuilder {
	b.conversationTurns = reader
	return b
}

func (b *ContainerBuilder) WithConversationUpdater(updater ConversationUpdater) *ContainerBuilder {
	b.conversationUpdater = updater
	return b
}

func (b *ContainerBuilder) WithConversationPinner(pinner ConversationPinner) *ContainerBuilder {
	b.conversationPinner = pinner
	return b
}

func (b *ContainerBuilder) WithConversationForker(forker ConversationForker) *ContainerBuilder {
	b.conversationForker = forker
	return b
}

func (b *ContainerBuilder) WithModelDefaultsProvider(provider ModelDefaultsProvider) *ContainerBuilder {
	b.modelDefaultsProvider = provider
	return b
}

func (b *ContainerBuilder) WithDirectoryLister(lister DirectoryLister) *ContainerBuilder {
	b.directoryLister = lister
	return b
}

func (b *ContainerBuilder) WithDirectoryCreator(creator DirectoryCreator) *ContainerBuilder {
	b.directoryCreator = creator
	return b
}

func (b *ContainerBuilder) WithProjectLister(lister ProjectLister) *ContainerBuilder {
	b.projectLister = lister
	return b
}

func (b *ContainerBuilder) WithProjectCreator(creator ProjectCreator) *ContainerBuilder {
	b.projectCreator = creator
	return b
}

func (b *ContainerBuilder) WithProjectUpdater(updater ProjectUpdater) *ContainerBuilder {
	b.projectUpdater = updater
	return b
}

func (b *ContainerBuilder) WithProjectReorderer(reorderer ProjectReorderer) *ContainerBuilder {
	b.projectReorderer = reorderer
	return b
}

func (b *ContainerBuilder) WithProjectDeleter(deleter ProjectDeleter) *ContainerBuilder {
	b.projectDeleter = deleter
	return b
}

func (b *ContainerBuilder) WithVectorStore(store ExtensionVectorStore) *ContainerBuilder {
	b.vectorStore = store
	return b
}

func (b *ContainerBuilder) WithMCPRepository(repo *mcp.Repository) *ContainerBuilder {
	b.mcpRepository = repo
	return b
}

// WithReleaseSigningKeys configures the trusted signing keys owned by the
// plugin kernel. Signing key material must be provisioned by the host; the
// builder never generates ad-hoc trust roots. When no keys are configured the
// container runs without a release authority and publication fails closed.
func (b *ContainerBuilder) WithReleaseSigningKeys(keys []acquisition.SigningKey) *ContainerBuilder {
	b.releaseSigningKeys = append([]acquisition.SigningKey(nil), keys...)
	return b
}

// WithReleasePersistencePath enables durable release records at the given file
// path. Existing records are rebound to the configured trusted keys on startup;
// a snapshot without trusted keys fails the build instead of being ignored.
func (b *ContainerBuilder) WithReleasePersistencePath(path string) *ContainerBuilder {
	b.releaseStorePath = strings.TrimSpace(path)
	return b
}

func (b *ContainerBuilder) restoreReleaseRecords(ctx context.Context, registry *acquisition.ReleaseRegistry) error {
	if strings.TrimSpace(b.releaseStorePath) == "" {
		return nil
	}
	store := NewReleaseFileStore(b.releaseStorePath)
	snapshot, err := store.Load(ctx)
	if err != nil {
		if errors.Is(err, acquisition.ErrNoReleaseSnapshot) {
			return nil
		}
		return fmt.Errorf("kernel: load release records: %w", err)
	}
	if registry == nil {
		return fmt.Errorf("kernel: release records exist but no trusted signing keys are configured: %s", b.releaseStorePath)
	}
	registry.SetPersistence(store)
	if err := registry.Restore(snapshot); err != nil {
		return fmt.Errorf("kernel: restore release records: %w", err)
	}
	return nil
}

func (b *ContainerBuilder) buildReleaseRegistry() *acquisition.ReleaseRegistry {
	if len(b.releaseSigningKeys) == 0 {
		return nil
	}
	registry, err := acquisition.NewReleaseRegistry(b.releaseSigningKeys)
	if err != nil {
		b.releaseRegistryErr = err
		return nil
	}
	return registry
}

func (b *ContainerBuilder) WithMCPRuntimeConnectPort(port acquisition.MCPRuntimeConnectPort) *ContainerBuilder {
	b.mcpRuntimeConnectPort = port
	return b
}

func (b *ContainerBuilder) WithAcquisitionSkills(port acquisition.SkillInstallPort, source acquisition.Source) *ContainerBuilder {
	b.acquisitionSkillPort = port
	b.acquisitionSkillSource = source
	return b
}

func (b *ContainerBuilder) WithMCPAcquisitionPersistence(port acquisition.MCPPersistencePort) *ContainerBuilder {
	b.mcpPersistence = port
	return b
}

func (b *ContainerBuilder) WithMCPExistingConnector(port acquisition.MCPExistingConnectPort) *ContainerBuilder {
	b.mcpExisting = port
	return b
}

func (b *ContainerBuilder) WithPendingTaskManager(mgr *task_runtime.PendingTaskManager) *ContainerBuilder {
	b.pendingTaskManager = mgr
	return b
}

func (b *ContainerBuilder) WithTaskOwnershipBinding(binding *task_runtime.OwnedRuntimeBinding) *ContainerBuilder {
	b.taskOwnershipBinding = binding
	return b
}

func (b *ContainerBuilder) Build(ctx context.Context) (*Container, error) {
	releaseRegistry := b.buildReleaseRegistry()
	if b.releaseRegistryErr != nil {
		return nil, fmt.Errorf("kernel: configure release signing keys: %w", b.releaseRegistryErr)
	}
	if err := b.restoreReleaseRecords(ctx, releaseRegistry); err != nil {
		return nil, err
	}
	nodeResolver := b.nodeEnvironmentResolver
	if nodeResolver == nil {
		nodeResolver = script_host.UnavailableNodeResolver()
	}
	tool.SetSandboxNodePathResolver(func(resolveCtx context.Context) (string, error) {
		environment, err := nodeResolver.Resolve(resolveCtx)
		if err != nil {
			return "", err
		}
		if environment.NodeBinary == "" {
			return "", fmt.Errorf("managed Node.js runtime is unavailable")
		}
		return environment.NodeBinary, nil
	})
	artifactResolver := b.hostArtifactResolver
	if artifactResolver == nil {
		artifactResolver = script_host.UnavailableArtifactResolver()
	}

	store, err := b.buildStore(ctx)
	if err != nil {
		return nil, err
	}

	db := store.DB()

	tm := sqlite.NewTransactionManager(db)

	defRepo := sqlite.NewDefinitionRepository(db)
	instRepo := sqlite.NewInstallationRepository(db)
	runtimeRepo := sqlite.NewRuntimeRepository(db)
	moduleRepo := sqlite.NewModuleRepository(db)
	extensionStateStore := sqlite.NewExtensionStateStore(db)
	contribRepo := sqlite.NewContributionRepository(db)
	opRepo := sqlite.NewOperationRepository(db)
	scopeRepo := sqlite.NewScopeRepository(db)
	permRepo := sqlite.NewPermissionRepository(db)
	resourceRepo := sqlite.NewResourceRepository(db)
	stateStore := sqlite.NewStateStore(db)

	enablementResolver := enablement.NewDefaultResolver(stateStore)
	enablementService := enablement.NewEnablementService(stateStore, enablementResolver)

	permDefRegistry := permission.NewPermissionDefinitionRegistry()
	permStorage := permission.NewSQLitePermissionStorage(db)
	permSnapshotStore := permission.NewSQLitePermissionSnapshotStore(db)
	permBroker := permission.NewDefaultPermissionBroker(permDefRegistry, permStorage)
	permBroker.SetSnapshotStore(permSnapshotStore)
	permBroker.InstallationPolicy = newInstallationPermissionPolicy(permRepo, instRepo, defRepo)
	permBroker.PersistentOverride = map[string]struct{}{
		permission.PermissionServiceRuntimeExecute: {},
		permission.PermissionServiceNetworkRequest: {},
	}

	scopeStore := scope.NewSQLiteScopeStore(db)
	relationChecker := newRepositoryScopeRelationChecker(db, b.scopeRelationDB, resourceRepo, opRepo)
	scopeEvaluator := scope.NewScopeEvaluator(scopeStore, relationChecker)
	scopeManager := scope.NewScopeManager(scopeStore, scopeEvaluator)

	candidateProvider := newContainerCandidateProvider(instRepo, defRepo)
	dependencyResolver := dependency.NewDefaultResolver(candidateProvider)

	supervisor := runtime_supervisor.NewDefaultSupervisor()

	wasmModuleMgr := wasm_runtime.NewModuleManager(b.extRoot)
	wasmFactory := wasm_runtime.NewWASMRuntimeFactory(nil, wasmModuleMgr)
	wasmHostGateway := wasm_runtime.NewHostGateway(nil)
	wasmFactory.SetHostGateway(wasmHostGateway)
	wasmDefRepo := sqlite.NewWASMDefinitionRepository(db)
	if err := supervisor.RegisterFactory(wasmFactory); err != nil {
		log.Printf("[original-error] %v", err)
	}

	trustedSvcRoot := filepath.Join(b.extRoot, "trusted-services")
	trustedSupervisor := trusted_service.NewProcessSupervisorWithVerifier(
		trustedSvcRoot,
		trusted_service.NewBinaryVerifierWithManagedNode(newManagedNodeChecker(nodeResolver)),
	)
	trustedSupervisor.SetLogger(func(level, msg string, fields map[string]any) {
		log.Printf("[trusted-service] level=%s service=%v instance=%v source=%v msg=%s", level, fields["service"], fields["instance"], fields["source"], msg)
	})
	if appconfig.AppCfg != nil && appconfig.AppCfg.Server.Port > 0 {
		trustedSupervisor.SetCoreURL(fmt.Sprintf("http://127.0.0.1:%d", appconfig.AppCfg.Server.Port))
	}
	defProvider := newMemoryDefinitionProvider()
	trustedFactory := trusted_service.NewTrustedServiceFactory(trustedSupervisor, defProvider, b.extRoot)
	if err := supervisor.RegisterFactory(trustedFactory); err != nil {
		log.Printf("[original-error] %v", err)
	}

	pluginActivation, err := newPluginActivationCoordinator(ctx, instRepo, moduleRepo, supervisor, defaultPluginSweepInterval, extensionStateStore)
	if err != nil {
		return nil, err
	}

	contribRegistry := contribution.NewContributionRegistry()

	agentSkillCatalog := agent_skill.NewAgentSkillCatalog()
	b.skillCatalog = agentSkillCatalog

	workflowRegistry := workflow.NewWorkflowRegistry()
	workflowDefRepo := sqlite.NewWorkflowDefinitionRepository(db)
	workflowInstallationRepo := sqlite.NewWorkflowInstallationRepository(db)
	workflowDeviceCatalogRepo := sqlite.NewWorkflowDeviceCatalogRepository(db)
	workflowRegistry.SetDefinitionStore(workflowDefRepo)
	if err := workflowRegistry.LoadFromStore(ctx); err != nil {
		log.Printf("[original-error] %v", err)
	}
	workflowExecutor := workflow.NewWorkflowExecutor(workflowRegistry)
	workflowExecutor.SetRevisionBinder(func(ctx context.Context, ownerSpaceID string, def workflow.WorkflowDefinition) (string, error) {
		ownerSpaceID = strings.TrimSpace(ownerSpaceID)
		if ownerSpaceID == "" {
			// System/internal workflows can legitimately have no user owner. Their
			// immutable definition snapshot/hash is still persisted on the run, but
			// there is no user-scoped revision row to bind.
			return "", nil
		}
		revision, err := workflowDefRepo.EnsurePublishedRevision(ctx, ownerSpaceID, def, "执行时自动绑定")
		if err != nil {
			return "", err
		}
		return revision.RevisionID, nil
	})
	workflowExecutor.SetCheckpointStore(sqlite.NewSQLiteCheckpointStore(db))
	workflowExecRepo := sqlite.NewWorkflowExecutionRepository(db)
	workflowExecutor.SetRunStore(workflowExecRepo)
	workflowTriggerManager := workflow.NewTriggerManager(workflowExecutor)
	workflowTriggerManager.SetStore(workflowDefRepo)
	workflowExecutor.SetStepGuard(&workflow.SecurityGuard{
		PermissionCheck: func(ctx context.Context, extensionID, moduleID string, permissionsRequired []string, background bool) error {
			subject := permission.SubjectForExtension(extensionID)
			if moduleID != "" {
				subject = permission.PermissionSubject{Type: permission.SubjectModule, ID: moduleID, ExtensionID: extensionID, ModuleID: moduleID}
			}
			requirements := make([]permission.PermissionRequirement, 0, len(permissionsRequired))
			for _, permissionID := range permissionsRequired {
				requirements = append(requirements, permission.PermissionRequirement{PermissionID: permissionID, Scope: permission.ScopeForExtension(extensionID)})
			}
			decision := permBroker.Evaluate(ctx, permission.PermissionEvaluationRequest{Subject: subject, Requirements: requirements, IsBackground: background})
			if decision.Decision != permission.DecisionAllow && decision.Decision != permission.DecisionAllowPersistent && decision.Decision != permission.DecisionAllowOnce && decision.Decision != permission.DecisionAllowSession {
				return fmt.Errorf("permission decision %s", decision.Decision)
			}
			return nil
		},
		ScopeCheck: func(ctx context.Context, extensionID, moduleID, scopeName string, executionContext workflow.ExecutionContext) error {
			subjectType := scope.SubjectExtension
			subjectID := extensionID
			if moduleID != "" {
				subjectType = scope.SubjectModule
				subjectID = moduleID
			}
			decision := scopeManager.Evaluate(ctx, scope.ScopeEvaluationRequest{SubjectType: subjectType, SubjectID: subjectID, CharacterID: executionContext.CharacterID, ConversationID: executionContext.ConversationID, ExtensionID: extensionID, ModuleID: moduleID, InvocationID: executionContext.InvocationID, Generation: executionContext.Generation})
			if !decision.Allowed {
				return fmt.Errorf("scope %s denied", scopeName)
			}
			return nil
		},
		GenerationCheck: func(ctx context.Context, extensionID string, generation int64) error {
			installation, err := instRepo.GetInstallation(ctx, domain.ExtensionID(extensionID))
			if err != nil {
				return err
			}
			if installation.Generation != generation {
				return fmt.Errorf("expected generation %d, got %d", installation.Generation, generation)
			}
			return nil
		},
	})

	packageSec := package_security.NewPackageSecurityServiceAtRoot(package_security.DefaultArchivePolicy(), package_security.NewSQLiteAuditWriter(db), b.extRoot)
	packageRepo := NewPackageRepository(db)
	packageArtifactStore := NewPackageArtifactStore(b.extRoot)
	permBroker.SetTrustLevelChecker(newRepositoryPermissionTrustChecker(instRepo, defRepo).
		withBundledProvenance(newBundledInstallationProvenance(packageRepo)))
	packageArtifactStoreAdapter := &kernelArtifactStoreAdapter{store: packageArtifactStore}
	packageRepoAdapter := &kernelArtifactRegistryAdapter{repo: packageRepo}
	packageGenerationStore := NewPackageGenerationStore(b.extRoot)
	packageTrustRepo := NewPackageTrustRepository(db)
	userDataSnapshotStore := NewUserDataSnapshotStore(db)
	resourceSnapshotStore := NewResourceSnapshotStore(db, b.extRoot)
	if err := resourceSnapshotStore.EnsureSchema(ctx); err != nil {
		return nil, fmt.Errorf("kernel: ensure resource snapshot schema: %w", err)
	}
	packageSnapshotRepo := NewPackageSnapshotRepository(db)
	trustService := trust.NewTrustService(trust.TrustServiceConfig{})
	if err := packageTrustRepo.Restore(ctx, trustService); err != nil {
		return nil, fmt.Errorf("kernel: restore package trust: %w", err)
	}
	if err := ensureOfficialPublisherTrust(ctx, trustService); err != nil {
		return nil, fmt.Errorf("kernel: initialize official publisher trust: %w", err)
	}

	adapterRegistry := capability.NewRuntimeAdapterRegistry()
	pluginAdapters, err := plugincontract.NewBuiltinAdapterRegistry()
	if err != nil {
		return nil, fmt.Errorf("kernel: register plugin adapters: %w", err)
	}
	pluginServices := plugincontract.NewServiceCatalog()
	// B05：登记 memory.graph / memory.timeline 的 Core 占位，使共享路由面与
	// host.provider.invoke→BusinessCallerAdapter 能识别这两个只读目标；
	// 插件 Provider 以更高优先级覆盖同名 serviceId，未接管时业务侧回退 Core Owner。
	if err := providerrouter.RegisterMemoryCoreServices(pluginServices); err != nil {
		return nil, fmt.Errorf("kernel: register memory read-only core services: %w", err)
	}
	// B45：chat.import 不进入 Core 描述符目录，改为直接登记 builtin core offer，
	// 使 ProviderRouter 对该 serviceId Routable=true；真实执行由 Builtin
	// CapabilityProviderDefinition（HandlerName=chat.import）接管，插件 Provider
	// 仍可按更高优先级覆盖。
	if err := providerrouter.RegisterChatImportCoreService(pluginServices); err != nil {
		return nil, fmt.Errorf("kernel: register chat import core service: %w", err)
	}
	pluginRoutes := plugincontract.NewContributionRouter(pluginAdapters)
	adapterProviderHandler := adapterprovider.NewSupervisorHandler(pluginAdapters, pluginRoutes)
	if err := trustedSupervisor.RegisterStdioProtocolHandler("adapter-provider", adapterProviderHandler); err != nil {
		return nil, fmt.Errorf("kernel: register adapter provider protocol: %w", err)
	}
	toolRegistry := capability.NewToolRegistry()

	kernelSecretBroker, err := buildKernelSecretBroker(b.extRoot)
	if err != nil {
		return nil, fmt.Errorf("kernel: build secret broker: %w", err)
	}
	if err := purgeRetiredSecretRefs(ctx, b.scopeRelationDB, kernelSecretBroker); err != nil {
		return nil, fmt.Errorf("kernel: purge retired secret refs: %w", err)
	}
	workflowTriggerManager.SetSecretResolver(func(ctx context.Context, rawRef string, event workflow.WorkflowTriggerEvent, binding workflow.TriggerBinding) ([]byte, error) {
		if !workflow.TriggerSecretRefOwnedBySpace(rawRef, event.OwnerSpaceID) {
			return nil, fmt.Errorf("workflow trigger secret does not belong to event owner")
		}
		ref, err := secret.ParseRef(rawRef)
		if err != nil {
			return nil, err
		}
		invocationID := "device-event/" + event.EventID + "/" + binding.BindingID
		const runtimeInstanceID = "workflow-trigger-manager"
		lease, err := kernelSecretBroker.Issue(ctx, secret.LeaseRequest{
			Ref: ref, Purpose: "workflow-trigger-match", InvocationID: invocationID, RuntimeInstanceID: runtimeInstanceID,
			SpaceID: event.OwnerSpaceID, Generation: binding.Generation, TTL: 30 * time.Second, MaxUses: 1,
		})
		if err != nil {
			return nil, err
		}
		return kernelSecretBroker.Consume(ctx, lease.ID, secret.LeaseUseContext{
			InvocationID: invocationID, RuntimeInstanceID: runtimeInstanceID, Generation: binding.Generation,
		})
	})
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
		return nil, fmt.Errorf("kernel: create concurrency controller: %w", err)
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
		return nil, fmt.Errorf("kernel: create rate limiter: %w", err)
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
	if err := registerChatImportCapabilityProvider(capabilityProviderRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register chat import capability provider: %w", err)
	}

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
		return nil, fmt.Errorf("kernel: validate execution wiring: %w", err)
	}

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
			return nil, fmt.Errorf("kernel: create schedule service: %w", err)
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
		return nil, fmt.Errorf("kernel: create hook service: %w", err)
	}

	var eventSvc *event.Service
	var eventBridge *event.RuntimeBridge
	var hostEmitter event.HostEventEmitter
	var lifecycleEmitter *event.LifecycleEventEmitter
	var eventBridgePublisher *eventbridge.Publisher

	if b.runtimePolicy.DurableEvents {
		eventSvc, err = event.NewService(event.DefaultServiceConfig().WithDB(db))
		if err != nil {
			return nil, fmt.Errorf("kernel: create event service: %w", err)
		}
		if err := eventSvc.RegisterDefaultEventTypes(ctx); err != nil {
			return nil, fmt.Errorf("kernel: register default event types: %w", err)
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
			return nil, fmt.Errorf("kernel: set event effective resolver: %w", err)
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
			return nil, fmt.Errorf("kernel: create production pet plugin boundary: %w", err)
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
			return nil, fmt.Errorf("kernel: create eventbridge publisher: %w", err)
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
			return nil, fmt.Errorf("kernel: register cloud foundation event types: %w", err)
		}
	}

	deviceRegistry := host_registry.NewRegistry(db)
	if err := deviceRegistry.LoadFromStore(ctx); err != nil {
		return nil, fmt.Errorf("kernel: load device registry: %w", err)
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
			return nil, fmt.Errorf("kernel: ensure session store schema: %w", err)
		}
		sessionEvents := eventbridge.NewRuntimeSessionEventPublisher(eventBridgePublisher)
		sessionService, err = deviceruntime.NewService(sessionStore, deviceruntime.ServiceOptions{
			PresencePort: deviceRuntimePresence,
			Events:       sessionEvents,
		})
		if err != nil {
			return nil, fmt.Errorf("kernel: create device runtime session service: %w", err)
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
		return nil, fmt.Errorf("register builtin extensions: %w", err)
	}

	initCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := builtinBootstrapper.RetireRemoved(initCtx); err != nil {
		return nil, fmt.Errorf("retire removed builtin extensions: %w", err)
	}
	if err := builtinBootstrapper.Reconcile(initCtx); err != nil {
		return nil, fmt.Errorf("builtin reconcile failed: %w", err)
	}

	var bgRegistry backgroundremoval.Registry
	if b.backgroundBootstrapFunc != nil {
		bgRegistry, err = b.backgroundBootstrapFunc()
		if err != nil {
			return nil, fmt.Errorf("background removal bootstrap failed: %w", err)
		}
	}
	if bgRegistry == nil {
		bgRegistry = backgroundremoval.NewRegistry()
	}
	if err := bgRegistry.Register(local.NewLocalProvider(), local.LocalCapabilities()); err != nil {
		return nil, fmt.Errorf("background removal register local provider failed: %w", err)
	}

	providerInvocationService := capability.NewProviderInvocationService(capabilityService, adapterRegistry)
	kernelProviderInvoker := NewKernelProviderInvoker(providerInvocationService)

	var receiptStore providerrouter.ReceiptStore
	if db != nil {
		receiptStore, err = providerrouter.NewSQLiteReceiptStore(db)
		if err != nil {
			return nil, fmt.Errorf("kernel: build provider receipt store: %w", err)
		}
	} else {
		receiptStore = providerrouter.NewMemoryReceiptStore()
	}

	providerRouter, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		GraphProvider: func(context.Context) (plugincontract.ServiceGraphRequest, error) {
			if pluginServices == nil {
				return plugincontract.ServiceGraphRequest{}, fmt.Errorf("kernel: 服务目录未初始化，无法解析服务图")
			}
			return pluginServices.GraphRequest(), nil
		},
		GraphRevision: func(context.Context) uint64 {
			if pluginServices == nil {
				return 0
			}
			return pluginServices.Revision()
		},
		Invoker:  kernelProviderRouterInvoker{invocationService: providerInvocationService, inner: kernelProviderInvoker},
		Receipts: receiptStore,
		Trust:    kernelProviderTrustResolver{registry: capabilityProviderRegistry},
		// 真实健康来源：适配器探针 + RuntimeSupervisor.Probe（readiness/健康/
		// 熔断/稳定 generation）+ 安装启用状态。注册记录只用于发现定义。
		HostHealth: newKernelProviderRouterHealth(
			supervisor,
			capabilityProviderRegistry,
			capability.NewRuntimeAdapterCatalogAdapter(adapterRegistry),
			instRepo,
		).Healthy,
	})
	if err != nil {
		return nil, fmt.Errorf("kernel: build provider router: %w", err)
	}
	serviceFirstDispatcher := providerrouter.NewServiceFirstDispatcher(execution.NewRuntimeDispatchDelegate(executionKernel.Dispatcher), providerRouter)
	executionKernel.Dispatcher.SetServiceFirstDispatcher(serviceFirstDispatcher)

	businessCallerAdapter, err := providerrouter.NewBusinessCallerAdapter(
		providerRouter,
		kernelProviderDirectCaller{inner: kernelProviderInvoker},
	)
	if err != nil {
		return nil, fmt.Errorf("kernel: build provider business caller adapter: %w", err)
	}
	routedProviderInvoker := routedProviderInvokerBridge{adaptor: businessCallerAdapter}

	pluginChannelProviders := delivery.NewPluginChannelProviderRegistry(capabilityProviderRegistry)
	builtinChannelResolver := delivery.BuildBuiltinChannelResolver()
	capabilityChannelResolver := delivery.NewCapabilityChannelResolver(pluginChannelProviders, builtinChannelResolver)
	if b.channelStore == nil {
		b.channelStore = delivery.NewResolverChannelStore(capabilityChannelResolver)
	}

	acquisitionSourceRegistry := acquisition.NewSourceRegistry()
	acquisitionSourceRegistry.Register(acquisition.NewExplicitSource())
	acquisitionSourceRegistry.Register(acquisition.NewPublicMCPSource("https://registry.modelcontextprotocol.io/v0.1/servers"))
	acquisitionSourceRegistry.Register(acquisition.NewPublicSkillSource())
	acquisitionSourceRegistry.Register(acquisition.NewPublicPackageSource())
	localSkillRoots := []string{filepath.Join(util.RuntimeRoot(), "skills"), filepath.Join(b.extRoot, "skills")}
	if roots := os.Getenv("AMITIA_SKILL_DIRS"); roots != "" {
		localSkillRoots = append(localSkillRoots, filepath.SplitList(roots)...)
	}
	acquisitionSourceRegistry.Register(acquisition.NewLocalSkillSource(localSkillRoots...))
	localPackageRoots := []string{filepath.Join(util.RuntimeRoot(), "plugin"), filepath.Join(filepath.Dir(util.RuntimeRoot()), "plugin")}
	if roots := os.Getenv("AMITIA_PACKAGE_DIRS"); roots != "" {
		localPackageRoots = append(localPackageRoots, filepath.SplitList(roots)...)
	}
	acquisitionSourceRegistry.Register(acquisition.NewLocalPackageSource(localPackageRoots...))

	var builtContainer *Container
	canonicalPackageInstaller := newAcquisitionPackageInstaller(func() *Container { return builtContainer })

	acquisitionSourceRegistry.Register(acquisition.NewInstalledSource(capabilityService, capabilityProviderRegistry))
	acquisitionSourceRegistry.Register(acquisition.NewAgentSkillSource(agentSkillCatalog))
	acquisitionSourceRegistry.Register(acquisition.NewGeneratedSkillSource(true))
	if uri := os.Getenv("AMITIA_SKILL_CATALOG_URL"); uri != "" {
		acquisitionSourceRegistry.Register(acquisition.NewNewSkillSource(acquisition.NewRemoteSkillCatalog(uri)))
	}
	if b.acquisitionSkillSource != nil {
		acquisitionSourceRegistry.Register(b.acquisitionSkillSource)
	}

	extensionCenterCardProvider := extension_center.NewKernelCardProvider(defRepo, instRepo)
	extensionCenterService := extension_center.NewCenterService(extensionCenterCardProvider)
	extensionCenterService.SetTargetMode(b.runtimeProfile.String())
	acquisitionSourceRegistry.Register(acquisition.NewExtensionCatalogSource(extensionCenterService))
	for _, uri := range extensionCatalogURLs() {
		acquisitionSourceRegistry.Register(acquisition.NewRemoteCatalogSource(uri))
	}

	if b.mcpRepository != nil {
		mcpAdapter := acquisition.NewMCPRepositoryAdapter(b.mcpRepository)
		acquisitionSourceRegistry.Register(acquisition.NewMCPPackageSource(mcpAdapter))
	}
	if uri := os.Getenv("AMITIA_MCP_CATALOG_URL"); uri != "" {
		acquisitionSourceRegistry.Register(acquisition.NewRemoteMCPCatalogSource(uri))
	}

	mcpProvisioner := kernelmcpinstaller.NewDefaultProvisioner()
	mcpCommandResolver, err := commandenv.NewResolver(commandenv.ResolveContext{NodeResolver: nodeResolver})
	if err != nil {
		return nil, err
	}
	mcpInstaller := kernelmcpinstaller.NewDefaultInstaller(mcpCommandResolver)
	mcpLifecycle := kernelmcp.NewMCPLifecycle(mcpProvisioner, mcpInstaller)
	modelGatewayBridge := NewModelGatewayBridge(b.modelGateway)
	workshopPort := acquisition.NewModelWorkshop(func(callCtx context.Context, systemPrompt, userPrompt string) (string, error) {
		res, invokeErr := modelGatewayBridge.Invoke(callCtx, ModelInvokeRequest{
			System: systemPrompt,
			Messages: []ModelInvokeMessage{
				{Role: "user", Content: userPrompt},
			},
			MaxOutputTokens: 2048,
			Purpose:         "skill.workshop.generate",
		})
		if invokeErr != nil {
			return "", invokeErr
		}
		return res.Text, nil
	})

	var mcpInstallPort acquisition.MCPInstallPort
	if b.mcpRepository != nil {
		mcpInstallPort = acquisition.NewMCPRepositoryBridge(b.mcpRepository)
	} else {
		mcpInstallPort = acquisition.NewMCPPortBridge(mcpLifecycle)
	}
	mcpToolSync := NewAcquisitionMCPToolSync(toolRegistry)
	if b.mcpRuntimeConnectPort != nil {
		mcpInstallPort = acquisition.NewPersistentMCPPortBridge(mcpLifecycle, b.mcpRuntimeConnectPort, mcpToolSync, b.mcpPersistence)
	}
	canonicalSkillPort := newCanonicalSkillInstallBridge()
	skillInstallPort := b.acquisitionSkillPort
	if skillInstallPort == nil {
		skillInstallPort = canonicalSkillPort
	}

	acquisitionInstallerRegistry, err := acquisition.NewInstallerRegistry(&acquisition.InstallerRegistryOpts{
		EnableExistingPort: acquisition.NewEnableExistingPortBridgeWithDeps(acquisition.EnableExistingDeps{
			MCPExisting:        b.mcpExisting,
			EnablementSvc:      enablementService,
			InstallRepo:        instRepo,
			DefinitionRepo:     defRepo,
			InstanceReconciler: providerInstanceReconciler,
			MCPRepository:      b.mcpRepository,
			MCPLifecycle:       mcpLifecycle,
			AgentSkillCatalog:  agentSkillCatalog,
			ProviderRegistry:   capabilityProviderRegistry,
		}),
		PackageInstallPort: acquisition.NewPackagePortBridgeWithCanonicalResolver(lifecycleMgr, packageArtifactStoreAdapter, packageRepoAdapter, canonicalPackageInstaller),
		MCPInstallPort:     mcpInstallPort,
		SkillInstallPort:   skillInstallPort,
		WorkshopPort:       workshopPort,
	})
	if err != nil {
		return nil, fmt.Errorf("kernel: create installer registry: %w", err)
	}
	provisionedInstaller := acquisition.NewProvisionedInstaller(nil)
	acquisitionInstallerRegistry.Register(acquisition.InstallProvisioned, provisionedInstaller)
	acquisitionService, err := acquisition.NewAcquisitionService(acquisition.AcquisitionDependencies{
		CapabilityService: capabilityService,
		ProviderRegistry:  capabilityProviderRegistry,
		SourceRegistry:    acquisitionSourceRegistry,
		InstallerRegistry: acquisitionInstallerRegistry,
		PolicyEngine:      acquisition.NewPolicyEngine(),
		DeploymentPlanner: acquisition.NewDeploymentPlanner(),
		ProviderLifecycle: providerLifecycle,
	})
	if err != nil {
		return nil, fmt.Errorf("kernel: create acquisition service: %w", err)
	}
	acquisitionBridge := acquisition.NewAgentCapabilityBridge(acquisitionService)
	if err := acquisition.RegisterAcquisitionTools(initCtx, toolRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register acquisition tools: %w", err)
	}

	startupAt := time.Now().UTC()
	if sessionService != nil {
		if err := sessionService.RecoverStartup(ctx, startupAt); err != nil {
			return nil, fmt.Errorf("kernel: session startup recovery: %w", err)
		}
	}
	if err := deviceRegistry.MarkRuntimeEntriesDisconnectedOnStartup(ctx, startupAt); err != nil {
		return nil, fmt.Errorf("kernel: registry startup recovery: %w", err)
	}

	bridgeClipboardHost := NewBridgeClipboardHostWithRegistry(sse.Global, deviceRegistry)
	resourceLinks, err := NewResourceLinkManager(b.extRoot)
	if err != nil {
		return nil, fmt.Errorf("kernel: initialize resource links: %w", err)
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
	chatImportBridge := NewChatImportBridge()
	storageBridge := NewStorageBridge()
	chatLogsBridge := NewChatLogsBridge()
	var uiHost *ui_contribution.UIHost
	if err := setupDefaultHostAPIRoutes(hostAPIGateway, HostAPIRouteDeps{
		StateStore:              extensionStateStore,
		CharacterReader:         charReader,
		CharacterRevisionReader: b.characterRevisionReader,
		CharacterLister:         characterListerFromReader(charReader),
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
			if uiHost == nil || uiHost.Bridge() == nil {
				return "", ""
			}
			return uiHost.Bridge().SessionExecutionIdentity(sessionID)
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
		ChatImport:                  chatImportBridge,
		Storage:                     storageBridge,
		ChatLogs:                    chatLogsBridge,
	}); err != nil {
		return nil, fmt.Errorf("kernel: setup host api routes: %w", err)
	}
	if err := setupMigrationSandboxRoutes(hostAPIGateway, MigrationSandboxDeps{
		DB: store.DB(),
	}); err != nil {
		return nil, fmt.Errorf("kernel: setup migration sandbox routes: %w", err)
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

	agentAdminTools := newAgentAdminToolService(b.agentAdminController, workflowRegistry, workflowExecutor, toolRegistry)
	builtinUtilityTools := NewBuiltinUtilityService(BuiltinUtilityDeps{
		Workspace:    b.workspaceService,
		Artifact:     b.artifactService,
		Browser:      b.browserProvider,
		Android:      b.androidNativeProvider,
		AndroidLinux: b.androidLinuxProvider,
	})

	builtinDispatcher := func(ctx context.Context, handlerName string, input json.RawMessage, invocation capability.ToolInvocationContext) (capability.BuiltinDispatchResult, error) {
		if handlerName == ChatImportHandlerName {
			return dispatchChatImportViaBridge(ctx, chatImportBridge, input)
		}
		if handler, ok := builtinHandlerRegistry.Resolve(handlerName, invocation.ExtensionID, invocation.ModuleID); ok {
			result := handler.Execute(ctx, invocation, input)
			if len(result.Structured) > 0 {
				return capability.BuiltinDispatchResult{Output: result.Structured, Status: result.Status, Error: result.Error}, nil
			}
			parts := make([]string, 0, len(result.Content))
			for _, content := range result.Content {
				if strings.TrimSpace(content.Text) != "" {
					parts = append(parts, content.Text)
				}
			}
			if len(parts) > 0 {
				payload, err := json.Marshal(strings.Join(parts, "\n"))
				return capability.BuiltinDispatchResult{Output: payload, Status: result.Status, Error: result.Error}, err
			}
			return capability.BuiltinDispatchResult{Output: json.RawMessage(`{}`), Status: result.Status, Error: result.Error}, nil
		}
		if agentAdminTools.CanHandle(handlerName) {
			output, err := agentAdminTools.Dispatch(ctx, handlerName, input, invocation)
			return capability.BuiltinDispatchResult{Output: output, Status: capability.ToolResultStatusSuccess}, err
		}
		if builtinUtilityTools.CanHandle(handlerName) {
			output, err := builtinUtilityTools.Dispatch(ctx, handlerName, input, invocation)
			return capability.BuiltinDispatchResult{Output: output, Status: capability.ToolResultStatusSuccess}, err
		}
		execCtx := builtinToolExecutionContext(ctx, invocation)
		if mode, ok := invocation.Metadata[tool.MetadataKeyPermissionMode].(string); ok {
			execCtx.PermissionMode = mode
		}
		result, ok := tool.ExecuteWithContextAndCancel(ctx, execCtx, handlerName, string(input))
		if !ok && !tool.HasHandler(handlerName) {
			return capability.BuiltinDispatchResult{}, fmt.Errorf("builtin handler %s not found: %s", handlerName, result.Content)
		}
		return builtinCallResult(result)
	}

	var imageIntelligenceHandler *imageintelligence.ToolHandler
	if b.visionSvc != nil || b.imagegenSvc != nil {
		imgIntFactory := imageintelligence.NewImageIntelligenceFactory(b.visionSvc, b.imagegenSvc, b.imageProviderRegistry, b.resourceResolver, b.artifactService)
		imgIntFacade := imgIntFactory.Build()
		imageIntelligenceHandler = imageintelligence.NewToolHandler(imgIntFacade)
	}

	internalDispatcher := func(ctx context.Context, handlerName string, input json.RawMessage, invocation capability.ToolInvocationContext) (json.RawMessage, error) {
		if imageIntelligenceHandler == nil {
			return nil, fmt.Errorf("image intelligence not configured")
		}
		return imageIntelligenceHandler.Dispatch(ctx, handlerName, input, imageintelligence.ToolScope{OwnerSpaceID: invocation.SpaceID})
	}

	mediaCaller := makeMediaCallFunc(b.mediaService)
	mediaHealth := makeMediaHealthFunc(b.mediaService)
	workspaceCaller := makeWorkspaceCallFunc(b.workspaceService)
	workspaceHealth := makeWorkspaceHealthFunc(b.workspaceService)

	var deviceRuntimePort capability.DeviceRuntimeInvocationPort
	if b.meshHub != nil && sessionService != nil {
		meshPorts := &capability.MeshRuntimePorts{
			Hub:                b.meshHub,
			SessionLookup:      sessionService,
			PendingInvocations: b.pendingInvocationManager,
		}
		deviceRuntimePort = capability.NewMeshDeviceRuntimeInvocationPort(meshPorts)
	}

	if err := RegisterProductionAdapters(adapterRegistry, AdapterRegistrationDeps{
		JSGlobalFactory:   jsFactory,
		WASMFactory:       wasmFactory,
		WASMModuleMgr:     wasmModuleMgr,
		Supervisor:        supervisor,
		TaskService:       taskRuntimeService,
		WorkflowCaller:    makeWorkflowCallFunc(workflowExecutor),
		WorkflowCancel:    makeWorkflowCancelFunc(workflowExecutor),
		BuiltinDispatcher: builtinDispatcher,
		BuiltinHandlerVerifier: func(name string) bool {
			return name == ChatImportHandlerName || builtinHandlerRegistry.HasName(name) || tool.HasHandler(name) || agentAdminTools.CanHandle(name) || builtinUtilityTools.CanHandle(name)
		},
		AndroidLinuxProvider:  b.androidLinuxProvider,
		AndroidNativeProvider: b.androidNativeProvider,
		InternalDispatcher:    internalDispatcher,
		MediaCaller:           mediaCaller,
		MediaHealth:           mediaHealth,
		WorkspaceCaller:       workspaceCaller,
		WorkspaceHealth:       workspaceHealth,
		BrowserCaller:         makeBrowserCallFunc(b.browserProvider),
		BrowserHealth:         makeBrowserHealthFunc(b.browserProvider),
		DeviceRuntimePort:     deviceRuntimePort,
		BackgroundRemoval:     bgRegistry,
		ChannelStore:          b.channelStore,
	}); err != nil {
		return nil, fmt.Errorf("kernel: register production adapters: %w", err)
	}

	if err := registerIOSToolsIfPresent(toolRegistry, b.iosNativeProvider); err != nil {
		return nil, fmt.Errorf("kernel: register ios native tools: %w", err)
	}
	if err := registerAndroidNativeToolsIfPresent(ctx, toolRegistry, capabilityProviderRegistry, b.androidNativeProvider); err != nil {
		return nil, fmt.Errorf("kernel: register android native tools: %w", err)
	}
	if taskRuntimeService != nil && b.taskOwnershipBinding != nil {
		bridge := &sourceTaskHostBridge{pipeline: executionKernel, tools: toolRegistry, events: eventBridge, owner: b.taskOwnershipBinding, providers: capabilityProviderRegistry}
		var publish func(context.Context, *task_runtime.TaskRun, *task_runtime.TaskDefinition, string, task_runtime.TaskHostNativeCall) (json.RawMessage, error)
		if eventBridge != nil {
			publish = bridge.publish
		}
		if err := taskRuntimeService.BindNativeHost(b.taskOwnershipBinding, bridge, task_runtime.NewSourceTaskHostPermissionGuard(permBroker, bridge.toolRequirements), publish, bridge.eventContracts); err != nil {
			return nil, fmt.Errorf("kernel: bind scoped task native host: %w", err)
		}
	}
	if err := registerAndroidUIAgentTool(ctx, toolRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register android ui agent tool: %w", err)
	}
	if err := registerBrowserAgentTool(ctx, toolRegistry, b.browserProvider); err != nil {
		return nil, fmt.Errorf("kernel: register browser agent tool: %w", err)
	}
	if err := registerAgentAdminTools(ctx, toolRegistry, agentAdminTools); err != nil {
		return nil, fmt.Errorf("kernel: register agent admin tools: %w", err)
	}
	if err := registerBuiltinMemorySandboxTools(ctx, toolRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register builtin memory/sandbox tools: %w", err)
	}
	if err := RegisterBuiltinUtilityTools(ctx, toolRegistry, builtinUtilityTools); err != nil {
		return nil, fmt.Errorf("kernel: register builtin utility tools: %w", err)
	}
	if err := builtin.RegisterUIAgentAppearanceTool(ctx, toolRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register ui appearance tool: %w", err)
	}
	if err := builtin.RegisterUIAgentNavigationTool(ctx, toolRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register ui navigation tool: %w", err)
	}
	if err := builtin.RegisterRSIControlTools(ctx, toolRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register rsi control tools: %w", err)
	}
	if err := builtin.RegisterCapabilityDiscoverTool(ctx, toolRegistry); err != nil {
		return nil, fmt.Errorf("kernel: register capability discover tool: %w", err)
	}
	builtin.SetCapabilityDiscoveryRunner(toolFacade)
	if err := reconcileEnabledBuiltinProviderInstances(ctx, defRepo, instRepo, providerInstanceReconciler); err != nil {
		return nil, fmt.Errorf("kernel: reconcile enabled builtin provider instances: %w", err)
	}
	registerWorkflowStepHandlers(workflowExecutor, executionKernel, adapterRegistry, NewWorkflowExecutionRouter(capabilityService, toolRegistry, taskRuntimeService, sessionService))

	if b.host != nil && b.androidLinuxProvider != nil {
		if err := registerTerminalTools(b.host, b.androidLinuxProvider, toolRegistry); err != nil {
			return nil, err
		}
	}

	// Restore user workflow tools only after core/native/acquisition tools have
	// claimed their stable model names. User-defined aliases must never rename
	// a built-in tool merely because they were restored earlier at startup.
	for _, definition := range workflowRegistry.List(workflow.WorkflowFilter{}) {
		if err := SyncUserWorkflowAgentTool(ctx, toolRegistry, definition); err != nil {
			return nil, fmt.Errorf("kernel: restore user workflow agent tool %s: %w", definition.ID, err)
		}
	}
	if err := ensureCoreToolScopeBindings(ctx, toolRegistry, scopeManager); err != nil {
		return nil, fmt.Errorf("kernel: ensure core tool scope bindings: %w", err)
	}

	builtin.SetUIAgentInspector(source.NewSourceInspectorWithWorkspace(b.workspaceService))
	preciseEditingSvc := workspace.NewDefaultPreciseEditingService(b.workspaceService)
	builtin.SetUIAgentPreciseService(preciseEditingSvc)
	var llmSchemaCall schema.LLMSchemaCallFunc
	if b.workshopModelGenerator != nil {
		llmSchemaCall = func(_ interface{}, promptJSON []byte) ([]byte, error) {
			raw, _, _, err := b.workshopModelGenerator.GenerateWorkshopJSON(context.Background(), "You are a SchemaUI generator. Return valid SchemaUIDocument JSON.", string(promptJSON))
			if err != nil {
				return nil, err
			}
			return []byte(raw), nil
		}
	}
	schemaGenerator := schema.NewAISchemaGenerator(schema.DefaultCatalog, llmSchemaCall)
	builtin.SetUIAgentAISchemaGenerator(schemaGenerator)
	previewSessionMgr := preview.NewSessionManager()
	previewValidator := schema.NewSchemaValidator(schema.DefaultCatalog)

	flutterAnalyzer := adapters.NewFlutterAnalyzer(b.workspaceService)
	webAnalyzer := adapters.NewWebAnalyzer(b.workspaceService)
	realDiagnosticRunner := adapters.NewRealDiagnosticRunner(flutterAnalyzer, webAnalyzer)

	previewObserver := preview.NewObserver(previewSessionMgr, previewValidator, preview.WithDiagnosticRunner(realDiagnosticRunner))
	patchGenerator := preview.NewDefaultPatchGeneratorWithCatalog(previewValidator, schema.DefaultCatalog)
	patchApplier := preview.NewDefaultApplierWithCatalog(previewSessionMgr, schema.DefaultCatalog)
	previewRefiner := preview.NewAutoRefinerWithPatch(previewSessionMgr, previewObserver, patchGenerator, patchApplier)
	builtin.SetUIAgentPreviewManager(previewSessionMgr)
	builtin.SetUIAgentObserver(previewObserver)
	builtin.SetUIAgentRefiner(previewRefiner)
	builtin.SetUIAgentDiagnosticRunner(realDiagnosticRunner)
	uiAgentExecutor := uiagent.NewUIExecutor(
		uiagent.WithPolicy(uiagent.DefaultPolicy()),
		uiagent.WithSchemaGenerator(schemaGenerator),
		uiagent.WithSourceEditor(source.NewSourceEditor(preciseEditingSvc)),
		uiagent.WithPreviewManager(previewSessionMgr),
		uiagent.WithObserver(previewObserver),
		uiagent.WithAutoRefiner(previewRefiner),
	)
	builtin.SetUIAgentExecutor(uiAgentExecutor)

	resumeRepo := coreexec.NewSQLiteResumeRepository(db)
	if err := resumeRepo.InitTable(ctx); err != nil {
		return nil, fmt.Errorf("kernel: init execution_resumes table: %w", err)
	}
	execService := coreexec.NewExecutionServiceWithRepository(resumeRepo)
	execService.RegisterResumeHandler(NewUISourceResumeHandler())
	execService.RegisterResumeHandler(NewUISchemaResumeHandler())
	execService.RegisterResumeHandler(NewApprovalResumeHandler())
	execService.RegisterResumeHandler(NewCapabilityAcquisitionResumeHandler(acquisitionService))
	if err := execService.LoadPendingResumes(ctx); err != nil {
		return nil, fmt.Errorf("kernel: load pending resumes: %w", err)
	}

	acquisitionService.SetExecution(acquisition.NewExecutionPort(execService))
	acquisitionService.SetResumeRepo(resumeRepo)

	uiHost = ui_contribution.NewUIHost()
	uiProviderRegistry := ui_provider.NewRegistryWithBuiltins()
	uiProviderProfileStore := ui_provider.NewSQLiteProfileStore(db)
	if err := uiProviderProfileStore.Init(ctx); err != nil {
		return nil, fmt.Errorf("kernel: init UI provider profile store: %w", err)
	}
	if err := uiProviderRegistry.AttachStore(ctx, uiProviderProfileStore); err != nil {
		return nil, fmt.Errorf("kernel: load UI provider profile: %w", err)
	}
	uiHost.Bridge().SetScopeSnapshotFactory(func(extensionID, moduleID string, generation int64, characterID, conversationID, spaceID, deviceID string) (string, error) {
		invocationID := fmt.Sprintf("ui-sess-%d", time.Now().UnixNano())
		scopes := []scope.ScopeRef{
			scope.NewExtensionScope(extensionID),
			scope.NewModuleScope(extensionID, moduleID),
			scope.NewInvocationScope(invocationID),
			scope.NewSessionScope(invocationID),
		}
		if characterID != "" {
			scopes = append(scopes, scope.NewCharacterScope(characterID))
		}
		if conversationID != "" {
			scopes = append(scopes, scope.NewConversationScope(conversationID))
		}
		ownerSpaceID := strings.TrimSpace(spaceID)
		if ownerSpaceID == "" {
			ownerSpaceID = resolveSnapshotOwner(db, conversationID, characterID)
		}
		snapshot := scope.CreateSnapshotWithOwner(invocationID, scopes, ownerSpaceID, characterID, conversationID, extensionID, moduleID, generation)
		if ownerSpaceID != "" && strings.TrimSpace(deviceID) != "" && characterID != "" && conversationID != "" {
			coordinationService := coordination.NewService(db)
			_, owned, finish, err := coordinationService.Begin(context.Background(), ownerSpaceID, strings.TrimSpace(deviceID), strings.TrimSpace(deviceID), ownerSpaceID, characterID, invocationID)
			if err != nil {
				return "", fmt.Errorf("ui_contribution: resolve owner execution scope: %w", err)
			}
			if b.characterRevisionReader != nil {
				owned.RoleRevision, err = b.characterRevisionReader(context.Background(), characterID)
				if err != nil {
					finish()
					return "", fmt.Errorf("ui_contribution: resolve owner role revision: %w", err)
				}
			}
			if err := coordination.ResolveMemoryScope(&owned, ""); err != nil {
				finish()
				return "", fmt.Errorf("ui_contribution: resolve owner memory scope: %w", err)
			}
			encoded, err := json.Marshal(owned)
			finish()
			if err != nil {
				return "", fmt.Errorf("ui_contribution: encode owner execution scope: %w", err)
			}
			snapshot.OwnedExecutionScope = encoded
		}
		if err := scopeStore.SaveSnapshot(context.Background(), snapshot); err != nil {
			return "", err
		}
		return snapshot.SnapshotID, nil
	})
	uiHost.Bridge().SetPermissionSnapshotFactory(func(sessionID, extensionID, moduleID string, generation int64, characterID, conversationID string, grantedPerms []string, expiresAt time.Time) (string, error) {
		snap := permission.NewPermissionSnapshot(permission.PermissionSnapshotRequest{
			SessionID:      sessionID,
			ExtensionID:    extensionID,
			ModuleID:       moduleID,
			Generation:     generation,
			CharacterID:    characterID,
			ConversationID: conversationID,
			GrantedPerms:   grantedPerms,
			Lifetime:       time.Until(expiresAt),
		})
		if err := snap.ValidateGrantedPerms(permIDValidator); err != nil {
			return "", err
		}
		if err := permSnapshotStore.SaveSnapshot(context.Background(), snap); err != nil {
			return "", err
		}
		return snap.SnapshotID, nil
	})
	uiHost.Bridge().SetSnapshotReleaser(func(scopeSnapshotID, permissionSnapshotID string) error {
		ctx := context.Background()
		if scopeSnapshotID != "" {
			if err := scopeStore.DeleteSnapshot(ctx, scopeSnapshotID); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
		if permissionSnapshotID != "" {
			if err := permSnapshotStore.DeleteSnapshot(ctx, permissionSnapshotID); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
		return nil
	})
	uiContribRepo := sqlite.NewSQLiteUIContributionRepository(store.DB())
	if err := reconcileBuiltinUIContributions(ctx, builtinCatalog, uiContribRepo); err != nil {
		return nil, fmt.Errorf("kernel: reconcile builtin ui contributions: %w", err)
	}
	savedContribs, err := uiContribRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("kernel: list UI contributions: %w", err)
	}
	uiInstallations, err := instRepo.ListInstallations(ctx)
	if err != nil {
		return nil, fmt.Errorf("kernel: list UI installations: %w", err)
	}
	disabledUI := make(map[ui_contribution.ExtensionID]bool)
	for _, inst := range uiInstallations {
		disabledUI[ui_contribution.ExtensionID(inst.ExtensionID)] = inst.InstallationState != domain.InstallationStateInstalled || inst.EnablementState != domain.EnablementEnabled
	}
	slotRegistry := extension_slots.DefaultSlotRegistry()
	pageRegistry := extension_page_host.NewPageRegistry()
	pageSessionMgr := extension_page_host.NewSessionManager()
	relationChecker.sessions = pageSessionMgr
	uiPermValidator := permission.NewUIPermissionValidator()
	pageHost := extension_page_host.NewPageHostWithValidator(pageRegistry, pageSessionMgr, uiPermValidator)
	pageHost.SetExtensionActivator(pageActivationAdapter{coordinator: pluginActivation})
	schemaValidator := schema_ui.NewValidator()
	schemaCache := schema_ui.NewCompilerCache()
	schemaRegistry := schema_ui.NewSchemaRegistry(schemaValidator, schemaCache)
	for _, def := range savedContribs {
		if disabledUI[def.ExtensionID] {
			continue
		}
		if def.Entry.SchemaPath != "" || def.Sandbox.Type == ui_contribution.SandboxSchemaRenderer {
			if len(def.Schema) > 0 {
				if err := schemaRegistry.LoadFromBytesWithContext(string(def.ExtensionID), string(def.ContributionID), def.Integrity.Generation, "", "", def.Schema); err != nil {
					continue
				}
			} else {
				basePath := resolveExtensionBundlePath(b.extRoot, string(def.ExtensionID))
				if basePath == "" || schemaRegistry.LoadFromPathWithContext(string(def.ExtensionID), string(def.ContributionID), def.Integrity.Generation, "", "", basePath, def.Entry.SchemaPath) != nil {
					continue
				}
			}
		}
		if err := uiHost.RegisterContribution(def); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}
	hostCmdRegistry := NewHostCommandRegistry()
	if err := SetupDefaultHostCommands(hostCmdRegistry, hostAPIGateway); err != nil {
		return nil, fmt.Errorf("kernel: setup host commands: %w", err)
	}
	if err := SetupChannelHostCommands(hostCmdRegistry, pluginChannelProviders); err != nil {
		return nil, fmt.Errorf("kernel: setup channel host commands: %w", err)
	}
	actionExecutor := NewUIActionExecutor(hostAPIGateway, workflowExecutor, workflowExecRepo, hostCmdRegistry, opRepo, toolRegistry, scopeManager, newUIActionSnapshotDeriver(scopeStore, permSnapshotStore, permIDValidator))
	dataSourceProvider := NewUIDataSourceProvider(hostAPIGateway)
	uiHost.Bridge().SetHandlers(
		func(ctx context.Context, session *ui_contribution.BridgeSession, action *ui_contribution.UIActionDefinition, invocation ui_contribution.UIActionInvocation) (json.RawMessage, error) {
			return actionExecutor.Execute(ctx, UIActionExecContext{
				SessionID:            session.SessionID,
				ContributionID:       session.ContributionID,
				ExtensionID:          session.ExtensionID,
				ModuleID:             session.ModuleID,
				Generation:           session.Generation,
				ScopeSnapshotID:      session.ScopeSnapshotID,
				PermissionSnapshotID: session.PermissionSnapshotID,
				CharacterID:          session.CharacterID,
				ConversationID:       session.ConversationID,
				SpaceID:              session.SpaceID,
				DeviceID:             session.DeviceID,
				Meta:                 invocation.Meta,
			}, action, invocation.Input)
		},
		func(ctx context.Context, session *ui_contribution.BridgeSession, sourceID string, params json.RawMessage) (json.RawMessage, error) {
			return dataSourceProvider.Query(ctx, session.SessionID, session.ExtensionID, session.ModuleID, sourceID, session.ScopeSnapshotID, session.PermissionSnapshotID, params)
		},
	)
	orderingEngine := ui_ordering.NewOrderingEngine()

	desktopHost := desktop.NewDesktopHost()
	updateBaseDir := filepath.Join(b.extRoot, "package-distribution")
	if b.extRoot == "" {
		updateBaseDir = filepath.Join(os.TempDir(), "amitia-package-distribution")
	}
	registryURL := strings.TrimSpace(os.Getenv("AMITIA_EXTENSION_UPDATE_REGISTRY_URL"))
	registryPublicKey := strings.TrimSpace(os.Getenv("AMITIA_REGISTRY_PUBLIC_KEY"))
	if registryPublicKey == "" {
		registryPublicKey = package_distribution.DefaultRegistryPublicKey
	}
	allowPrivateDownloads, _ := strconv.ParseBool(strings.TrimSpace(os.Getenv("AMITIA_EXTENSION_UPDATE_ALLOW_PRIVATE")))
	packageDistribution := package_distribution.NewService(package_distribution.Config{
		RegistryURL:           registryURL,
		RegistryPublicKey:     registryPublicKey,
		DataDir:               updateBaseDir,
		HostVersion:           appconfig.AppVersion(),
		RuntimeProfile:        b.runtimeProfile.String(),
		Platform:              goruntime.GOOS,
		Architecture:          goruntime.GOARCH,
		AllowPrivateDownloads: allowPrivateDownloads,
	})
	extensionCenterCardProvider.SetDependencies(extension_center.CardProviderDependencies{
		Updates:               packageDistribution,
		Versions:              packageVersionDetailReader{repository: packageRepo},
		Permissions:           permRepo,
		PermissionDefinitions: permDefRegistry,
	})
	extensionDetailService := extension_detail.NewDetailService(&extension_detail.KernelDetailProvider{
		Definitions:           defRepo,
		Installations:         instRepo,
		Modules:               moduleRepo,
		Contributions:         contribRepo,
		Permissions:           permRepo,
		PermissionDefinitions: permDefRegistry,
		Runtimes:              runtimeRepo,
		Versions:              packageVersionDetailReader{repository: packageRepo},
		Updates:               packageDistribution,
	})
	desktopActionBridge := NewDesktopActionBridge(permBroker, scopeManager, executionKernel)
	desktopHost.SetPermissionChecker(desktopActionBridge)
	desktopHost.SetScopeChecker(desktopActionBridge)
	desktopHost.SetActionExecutor(desktopActionBridge)
	desktopAPI := desktop.NewDesktopAPI(desktopHost)

	amitiaxInstaller := amitiax.NewInstaller()

	devModeStore := dev_mode.NewSQLiteWorkspaceStore(db)
	devModeRegistry := dev_mode.NewWorkspaceRegistry()
	devModePipeline := dev_mode.NewRebuildPipeline(nodeResolver).WithRegistry(devModeRegistry)
	devModePreserver := dev_mode.NewStatePreserver()
	devModeReloader := dev_mode.NewRuntimeReloader(devModeRegistry, devModePipeline, devModePreserver)
	devModeSessions := dev_mode.NewSessionManager(8 * time.Hour)
	if err := restorePackageTrustMutations(ctx, packageTrustRepo, trustService, packageRepo, devModeSessions); err != nil {
		return nil, fmt.Errorf("kernel: replay package trust mutations: %w", err)
	}

	devConsoleRepo := developer_console.NewDiagnosticRepository(2000)
	aggregators := &developer_console.ConsoleAggregators{
		ExtensionProvider:  newContainerExtensionSummaryProvider(instRepo, moduleRepo),
		InvocationProvider: newContainerInvocationSummaryProvider(devConsoleRepo),
		EventProvider:      newContainerEventSummaryProvider(devConsoleRepo),
		StorageProvider:    newContainerStorageSummaryProvider(db),
		PermissionProvider: newContainerPermissionSummaryProvider(db),
		LifecycleProvider:  newContainerLifecycleSummaryProvider(devConsoleRepo),
	}
	devConsoleSvc := developer_console.NewConsoleService(aggregators)
	devConsoleHandler := developer_console.NewHTTPHandler(devConsoleSvc, devConsoleRepo)
	devConsoleHandler.SetHostAPIAuditQuery(newContainerHostAPIAuditQuery(sqlite.NewHostAPIAuditRepository(db)))

	rollbackRepo := update.NewRollbackRepository(db)
	journalMgr := update.NewJournalManager(rollbackRepo)
	rollbackPointStore := update.NewRollbackPointStore()
	generationMgr := update.NewGenerationManagerWithRepo(update.NewGenerationStateRepository(db))
	if err := generationMgr.LoadFromStore(ctx); err != nil {
		return nil, fmt.Errorf("kernel: load extension generations: %w", err)
	}
	sideEffectAssessor := update.NewSideEffectAssessor()
	updateMigrationExecutor := update.NewMigrationExecutor()
	rollbackPlanner := update.NewRollbackPlanner(rollbackPointStore, sideEffectAssessor, generationMgr)
	rollbackExecutorV2 := update.NewRollbackExecutorV2(
		rollbackPointStore, updateMigrationExecutor, generationMgr,
		journalMgr, rollbackRepo, rollbackPlanner,
	)
	rollbackExecutorV2.SetCompletionCallback(func(extensionID string, success bool, generation int64) {
		if uiHostNotifier != nil {
			if success {
				extra := map[string]interface{}{"status": "completed"}
				if generation > 0 {
					extra["generation"] = generation
				}
				uiHostNotifier.BroadcastExtensionChange("extension_rolled_back", extensionID, extra)
				uiHostNotifier.BroadcastExtensionChange("extension_generation_changed", extensionID, map[string]interface{}{"generation": generation})
			} else {
				uiHostNotifier.BroadcastExtensionChange("extension_rollback_failed", extensionID, map[string]interface{}{"status": "failed"})
			}
		}
	})
	recoveryMgr := update.NewRecoveryManager(journalMgr, rollbackExecutorV2, rollbackPlanner, rollbackRepo)

	migrationRepo := migration.NewMigrationRepository(db)
	migrationGraphResolver := migration.NewMigrationGraphResolver()
	migrationPlanner := migration.NewMigrationPlanner(migrationGraphResolver)
	snapshotBaseDir := filepath.Join(b.extRoot, "migration-snapshots")
	if b.extRoot == "" {
		snapshotBaseDir = filepath.Join(os.TempDir(), "amitia-migration-snapshots")
	}
	migrationSnapshotMgr := migration.NewSnapshotManager(snapshotBaseDir, db)
	migrationCheckpointMgr := migration.NewCheckpointManager(db)
	migrationValidator := migration.NewPreconditionValidator()
	migrationExecutor := migration.NewMigrationExecutor(
		migrationPlanner, migrationSnapshotMgr, migrationCheckpointMgr,
		migrationValidator, migrationRepo, migrationGraphResolver,
	)

	canaryRepo := canary.NewCanaryRepository(db)
	canaryStageMgr := canary.NewStageManager(canaryRepo)
	canaryRouter := canary.NewGenerationRouter(canaryRepo)
	canaryHealthCollector := canary.NewHealthMetricsCollector()
	canaryHealthEvaluator := canary.NewHealthEvaluator()
	canaryCohortResolver := canary.NewCohortResolver()
	canaryShadowMgr := canary.NewShadowManager()
	canaryOwnershipResolver := canary.NewBackgroundOwnershipResolver()

	container := &Container{
		Store:                  store,
		TransactionManager:     tm,
		DefinitionRepository:   defRepo,
		InstallationRepository: instRepo,
		ModuleRepository:       moduleRepo,
		ContributionRepository: contribRepo,
		EnablementStore:        stateStore,
		RuntimeRepository:      runtimeRepo,
		ExtensionStateStore:    extensionStateStore,
		OperationRepository:    opRepo,
		ScopeRepository:        scopeRepo,
		PermissionRepository:   permRepo,
		ResourceRepository:     resourceRepo,

		PackageSecurity:           packageSec,
		PackageRepository:         packageRepo,
		PackageArtifactStore:      packageArtifactStore,
		PackageGenerationStore:    packageGenerationStore,
		PackageTrustRepository:    packageTrustRepo,
		UserDataSnapshotStore:     userDataSnapshotStore,
		ResourceSnapshotStore:     resourceSnapshotStore,
		PackageSnapshotRepo:       packageSnapshotRepo,
		LifecycleManager:          lifecycleMgr,
		ContributionRegistry:      contribRegistry,
		ContributionInstaller:     typedInstaller,
		DependencyResolver:        dependencyResolver,
		RuntimeSupervisor:         supervisor,
		ExecutionKernel:           executionKernel,
		ApprovalBroker:            approvalBroker,
		SecretBroker:              kernelSecretBroker,
		HostAPIGateway:            hostAPIGateway,
		PermissionBroker:          permBroker,
		PermissionDefinitions:     permDefRegistry,
		ScopeManager:              scopeManager,
		AgentSkillCatalog:         agentSkillCatalog,
		AgentSkillRuntime:         agentSkillRuntime,
		AcquisitionSkillPort:      canonicalSkillPort,
		WorkflowRegistry:          workflowRegistry,
		WorkflowExecutor:          workflowExecutor,
		WorkflowTriggerManager:    workflowTriggerManager,
		WorkflowDefRepo:           workflowDefRepo,
		WorkflowInstallationRepo:  workflowInstallationRepo,
		WorkflowDeviceCatalogRepo: workflowDeviceCatalogRepo,
		WorkflowExecRepo:          workflowExecRepo,
		WorkflowModelGenerator:    b.workshopModelGenerator,
		AndroidNativeProvider:     b.androidNativeProvider,
		EnablementService:         enablementService,
		EnablementResolver:        enablementResolver,
		PluginActivation:          pluginActivation,

		ToolRegistry:           toolRegistry,
		AdapterRegistry:        adapterRegistry,
		PluginAdapters:         pluginAdapters,
		PluginServices:         pluginServices,
		PluginRoutes:           pluginRoutes,
		AdapterProviderHandler: adapterProviderHandler,
		RuntimeObservability:   runtimeObservabilityBridge,
		RuntimeMaintenance:     runtimeMaintenanceBridge,
		Workspace:              workspaceBridge,
		ChatImport:             chatImportBridge,
		Storage:                storageBridge,
		ChatLogs:               chatLogsBridge,
		ToolFacade:             toolFacade,

		ExecutionService: execService,

		HostCommandRegistry: hostCmdRegistry,

		TaskRepository:     taskRepo,
		TaskRuntimeService: taskRuntimeService,
		TaskHandler:        taskHandler,

		ScheduleService:    scheduleSvc,
		ScheduleRepository: scheduleRepo,

		WASMRuntimeFactory: wasmFactory,
		WASMModuleManager:  wasmModuleMgr,
		WASMHostGateway:    wasmHostGateway,
		WASMDefinitionRepo: wasmDefRepo,

		TrustedServiceSupervisor: trustedSupervisor,
		TrustedServiceFactory:    trustedFactory,
		ServiceDefinitions:       defProvider,
		NodeEnvironmentResolver:  nodeResolver,
		HostArtifactResolver:     artifactResolver,
		HookService:              hookService,
		EventService:             eventSvc,
		EventRuntimeBridge:       eventBridge,
		HostEventEmitter:         hostEmitter,
		LifecycleEventEmitter:    lifecycleEmitter,
		JSRuntimeFactory:         jsFactory,
		EventDeliveryAdapter:     eventDeliveryAdapter,

		NativeBridgeRelay: b.nativeBridgeRelay,

		UIHost:              uiHost,
		UIHostNotifier:      uiHostNotifier,
		ClipboardHostBridge: bridgeClipboardHost,
		UIContributionRepo:  uiContribRepo,
		SlotRegistry:        slotRegistry,
		PageHost:            pageHost,
		SchemaValidator:     schemaValidator,
		SchemaCompilerCache: schemaCache,
		SchemaRegistry:      schemaRegistry,
		OrderingEngine:      orderingEngine,
		UIProviderRegistry:  uiProviderRegistry,
		ExtRoot:             b.extRoot,
		ResourceLinks:       resourceLinks,

		DesktopHost:              desktopHost,
		DesktopAPI:               desktopAPI,
		DesktopActionBridge:      desktopActionBridge,
		DesktopPetPluginBoundary: petPluginBoundary,
		PackageDistribution:      packageDistribution,
		ExtensionCenterService:   extensionCenterService,
		ExtensionDetailService:   extensionDetailService,

		ObservabilityStore: observabilityStore,

		DevConsoleService: devConsoleSvc,
		DevConsoleRepo:    devConsoleRepo,
		DevConsoleHandler: devConsoleHandler,
		TrustService:      trustService,
		AmitiaxInstaller:  amitiaxInstaller,
		DevModeRegistry:   devModeRegistry,
		DevModePipeline:   devModePipeline,
		DevModeReloader:   devModeReloader,
		DevModeSessions:   devModeSessions,
		DevModeStore:      devModeStore,

		UpdateRecoveryManager: recoveryMgr,

		MigrationRepository:    migrationRepo,
		MigrationExecutor:      migrationExecutor,
		MigrationGraphResolver: migrationGraphResolver,
		MigrationPlanner:       migrationPlanner,
		MigrationSnapshotMgr:   migrationSnapshotMgr,
		MigrationCheckpointMgr: migrationCheckpointMgr,
		MigrationValidator:     migrationValidator,

		RollbackRepository:  rollbackRepo,
		JournalManager:      journalMgr,
		RollbackExecutorV2:  rollbackExecutorV2,
		RollbackPlanner:     rollbackPlanner,
		RollbackPointStore:  rollbackPointStore,
		UpdateGenerationMgr: generationMgr,
		UpdateMigrationExec: updateMigrationExecutor,

		CanaryRepository:        canaryRepo,
		CanaryStageManager:      canaryStageMgr,
		CanaryGenerationRouter:  canaryRouter,
		CanaryHealthCollector:   canaryHealthCollector,
		CanaryHealthEvaluator:   canaryHealthEvaluator,
		CanaryCohortResolver:    canaryCohortResolver,
		CanaryShadowManager:     canaryShadowMgr,
		CanaryOwnershipResolver: canaryOwnershipResolver,

		RuntimeProfile:              b.runtimeProfile,
		RuntimePolicy:               b.runtimePolicy,
		RuntimeIdentity:             b.runtimeIdentity,
		DeviceRegistry:              deviceRegistry,
		DeviceRuntimePresence:       deviceRuntimePresence,
		DeviceRuntimeSessions:       sessionService,
		CapabilityProviders:         capabilityProviderRegistry,
		ProviderLifecycle:           providerLifecycle,
		ProviderExecutionResolver:   providerExecutionResolver,
		ExtensionProviderReconciler: extensionProviderReconciler,
		ProviderInstanceReconciler:  providerInstanceReconciler,
		PromotedProviderRegistrar:   capability.NewPromotedProviderRegistrar(providerLifecycle, capabilityProviderRegistry),
		CapabilityService:           capabilityService,

		BuiltinCatalog:         builtinCatalog,
		BuiltinBootstrapper:    builtinBootstrapper,
		BuiltinHandlerRegistry: builtinHandlerRegistry,

		ProviderInvocationService: providerInvocationService,
		ProviderInvoker:           kernelProviderInvoker,

		AcquisitionService: acquisitionService,
		ResourceResolver:   b.resourceResolver,

		BackgroundRemovalRegistry: bgRegistry,

		ChannelResolver: capabilityChannelResolver,

		EventBridgePublisher: eventBridgePublisher,

		ToolExecutor:   toolFacade.AsToolExecutor(),
		ProviderRouter: providerRouter,
		RouteCache: routecache.New(func() (plugincontract.ServiceGraphResolution, error) {
			if pluginServices == nil {
				return plugincontract.ServiceGraphResolution{}, nil
			}
			return plugincontract.ServiceGraphResolver{}.Resolve(pluginServices.GraphRequest()), nil
		}),
		RetrievalCutover: func() *retrievalcutover.Unit {
			unit, _ := retrievalcutover.NewUnit(retrievalcutover.DefaultThresholds())
			return unit
		}(),
		EnablementMetadata:     enablement.NewMetadataIndex(),
		ScopedEventRegistry:    event.NewScopedRegistry(),
		ResourceGovernor:       resource.NewGovernor(),
		CreationChain:          acquisition.NewCreationChain(),
		CandidateCatalog:       acquisition.NewCandidateCatalog(),
		ReleaseRegistry:        releaseRegistry,
		AcquisitionProvisioner: provisionedInstaller,
	}
	agentSkillRuntime.BindContainer(container)

	builtin.SetUIAgentPublisher(newUIAgentPublisher(b.extRoot, schemaRegistry, uiContribRepo, uiHost))
	builtin.SetUIAgentClientRuntime(uiHostNotifier)
	builtin.SetUIAppearanceRunner(uiHostNotifier)
	builtin.SetUINavigationRunner(uiHostNotifier)
	pluginChannelProviders.SetExtensionActiveChecker(container.IsExtensionActive)
	builtContainer = container

	if b.iosNativeProvider != nil {
		container.WireIOSPlatformAdapter(b.iosNativeProvider)
	}

	typedInstaller.SetContainer(container)
	if err := registerBuiltinContributionRoutes(container, typedInstaller); err != nil {
		return nil, fmt.Errorf("kernel: register builtin contribution routes: %w", err)
	}
	container.PluginBroker = NewPluginBroker(container)
	supervisor.SetCrashObserver(container.PluginBroker)
	// Provider 失效/恢复经真实探测后增量同步到能力注册表，避免用注册记录当健康。
	supervisor.SetHealthObserver(kernelProviderHealthObserver{reconciler: extensionProviderReconciler})
	// 按需激活成功后立即用真实探测健康回填 provider 实例，修复非 builtin
	// provider 启用/恢复后长期停留在 unknown 的展示问题。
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
			TrustedSupervisor:  trustedSupervisor,
			NodeResolver:       nodeResolver,
			GenerationResolver: newGameHostInstalledGenerationResolver(packageGenerationStore),
			EventService:       eventSvc,
			HostAPIGateway:     hostAPIGateway,
			SecretBroker:       kernelSecretBroker,
			PermissionBroker:   permBroker,
			ArchiveUpdater:     archiveUpdater,
			StrictProduction:   true,

			KernelPermissionBroker:        permBroker,
			KernelPermissionSnapshotStore: permSnapshotStore,
			KernelScopeManager:            scopeManager,

			DefinitionReconcile: newGameHostDefinitionReconcile(instRepo, defRepo, contribRepo, typedInstaller),
			KernelLifecycle:     newGameHostKernelLifecycle(lifecycleMgr),
		})
		if err != nil {
			return nil, fmt.Errorf("kernel: compose gamehost: %w", err)
		}
		container.GameHost = gameHost
		if gameHost.AgentBridge != nil {
			if err := adapterRegistry.RegisterAdapter(capability.RuntimeTypeGameHost, gameHost.AgentBridge); err != nil {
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

	permBroker.OnPermissionRevoked = func(extensionID, runtimeID string) {
		if gameHost != nil && gameHost.SecretSubscriptions != nil {
			gameHost.SecretSubscriptions.OnPermissionRevoked(extensionID, runtimeID)
		}
	}

	return container, nil
}

func activateBuiltinUIContributions(
	ctx context.Context,
	installer *TypedContributionInstaller,
	instRepo domain.InstallationRepository,
	defRepo domain.DefinitionRepository,
	contribRepo sqlite.ContributionRepository,
) error {
	if installer == nil || instRepo == nil || defRepo == nil || contribRepo == nil {
		return nil
	}
	installations, err := instRepo.ListInstallations(ctx)
	if err != nil {
		return fmt.Errorf("kernel: list builtin installations: %w", err)
	}
	for _, inst := range installations {
		if !extensionInstallationIsSystemManaged(ctx, defRepo, inst) || inst.EnablementState != domain.EnablementEnabled {
			continue
		}
		contributions, err := contribRepo.ListContributions(ctx, inst.ExtensionID)
		if err != nil {
			return fmt.Errorf("kernel: list builtin contributions %s: %w", inst.ExtensionID, err)
		}
		for _, contrib := range contributions {
			if contrib.EffectiveAdapter() == domain.ContributionAdapterUI {
				if err := installer.activateUI(ctx, contrib, inst.Generation); err != nil {
					return fmt.Errorf("kernel: activate builtin ui contribution %s: %w", contrib.ID, err)
				}
			}
		}
	}
	return nil
}

func reconcileEnabledBuiltinProviderInstances(
	ctx context.Context,
	defs domain.DefinitionRepository,
	installations domain.InstallationRepository,
	reconciler capability.ProviderInstanceReconciler,
) error {
	if defs == nil || installations == nil || reconciler == nil {
		return nil
	}
	items, err := installations.ListInstallations(ctx)
	if err != nil {
		return err
	}
	for _, inst := range items {
		if inst.InstallationState != domain.InstallationStateInstalled ||
			inst.EnablementState != domain.EnablementEnabled {
			continue
		}
		definition, err := defs.GetExtension(ctx, inst.ExtensionID, inst.InstalledVersion)
		if err != nil {
			continue
		}
		if !extensionDefinitionIsSystemManaged(definition) {
			continue
		}
		if instances, err := reconciler.ActivateExtension(definition, nil); err != nil {
			return fmt.Errorf("activate provider instances for %s: %w", inst.ExtensionID, err)
		} else {
			log.Printf("[builtin-provider] %s activated %d provider instances", inst.ExtensionID, len(instances))
		}
	}
	return nil
}

func extensionDefinitionIsSystemManaged(definition domain.ExtensionDefinition) bool {
	managed, _ := definition.Metadata["system.managed"].(bool)
	return managed
}

type gameHostDefinitionReconcile struct {
	instRepo    domain.InstallationRepository
	defRepo     domain.DefinitionRepository
	contribRepo sqlite.ContributionRepository
	installer   *TypedContributionInstaller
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

type gameHostKernelLifecycle struct {
	manager *lifecycle_manager.Manager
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

func (b *ContainerBuilder) buildStore(ctx context.Context) (*sqlite.Store, error) {
	if b.db != nil {
		store := sqlite.NewStoreFromDB(b.db)
		return store, nil
	}
	if b.dbPath == "" {
		return nil, fmt.Errorf("kernel: db path or *sql.DB is required")
	}
	store, err := sqlite.NewStore(b.dbPath)
	if err != nil {
		return nil, fmt.Errorf("kernel: create store: %w", err)
	}
	if err := store.Migrate(ctx); err != nil {
		store.Close()
		return nil, fmt.Errorf("kernel: migrate store: %w", err)
	}
	return store, nil
}

func buildKernelSecretBroker(extRoot string) (*secret.Broker, error) {
	secretsPath := filepath.Join(extRoot, "kernel-secrets.json")
	keyPath := filepath.Join(extRoot, "kernel-secrets.key")
	store, err := secret.NewEncryptedFileStore(secretsPath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("create encrypted file store: %w", err)
	}
	broker, err := secret.NewBroker(secret.BrokerConfig{Store: store})
	if err != nil {
		return nil, fmt.Errorf("create secret broker: %w", err)
	}
	return broker, nil
}

func characterListerFromReader(reader CharacterReader) CharacterLister {
	if lister, ok := reader.(CharacterLister); ok {
		return lister
	}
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
type kernelArtifactStoreAdapter struct {
	store *PackageArtifactStore
}

func (a *kernelArtifactStoreAdapter) PutArchiveFromURI(ctx context.Context, uri string, metadata acquisition.ArtifactStoreMetadata) (acquisition.StoredArtifact, error) {
	kernelMeta := ArtifactMetadata{
		ExtensionID:  metadata.ExtensionID,
		Version:      metadata.Version,
		SourceURI:    metadata.SourceURI,
		ExpectedHash: metadata.ExpectedHash,
	}
	result, err := a.store.PutArchiveFromURI(ctx, uri, kernelMeta)
	if err != nil {
		return acquisition.StoredArtifact{}, err
	}
	return acquisition.StoredArtifact{
		ArtifactID:   result.ArtifactID,
		ArchiveHash:  result.ArchiveHash,
		ArchivePath:  result.ArchivePath,
		ManifestHash: result.ManifestHash,
	}, nil
}

func (a *kernelArtifactStoreAdapter) HasArtifactAtHash(expectedHash string) (string, error) {
	return a.store.HasArtifactAtHash(expectedHash)
}

func (a *kernelArtifactStoreAdapter) ArtifactIDFromHash(hash string) string {
	return a.store.ArtifactIDFromHash(hash)
}

func extensionCatalogURLs() []string {
	values := []string{os.Getenv("AMITIA_EXTENSION_CATALOG_URL"), os.Getenv("AMITIA_EXTENSION_CATALOG_URLS")}
	seen := map[string]bool{}
	urls := make([]string, 0)
	for _, value := range values {
		for _, item := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r'
		}) {
			item = strings.TrimSpace(item)
			if item == "" || seen[item] {
				continue
			}
			seen[item] = true
			urls = append(urls, item)
		}
	}
	return urls
}

// kernelArtifactRegistryAdapter adapts PackageRepository to the acquisition RemoteArtifactRegistry interface.
type kernelArtifactRegistryAdapter struct {
	repo *PackageRepository
}

func (a *kernelArtifactRegistryAdapter) PutArtifact(ctx context.Context, artifact acquisition.ArtifactRecord) error {
	return a.repo.PutArtifact(ctx, PackageArtifact{
		ArtifactID:   artifact.ArtifactID,
		ExtensionID:  artifact.ExtensionID,
		Version:      artifact.Version,
		ArchiveHash:  artifact.ArchiveHash,
		ArchivePath:  artifact.ArchivePath,
		ManifestHash: artifact.ManifestHash,
	})
}

func (a *kernelArtifactRegistryAdapter) GetArtifactByArchivePath(ctx context.Context, archivePath string) (*acquisition.ArtifactRecord, error) {
	result, err := a.repo.GetArtifactByArchivePath(ctx, archivePath)
	if err != nil {
		return nil, err
	}
	return &acquisition.ArtifactRecord{
		ArtifactID:   result.ArtifactID,
		ExtensionID:  result.ExtensionID,
		Version:      result.Version,
		ArchiveHash:  result.ArchiveHash,
		ArchivePath:  result.ArchivePath,
		ManifestHash: result.ManifestHash,
	}, nil
}

func builtinToolExecutionContext(ctx context.Context, invocation capability.ToolInvocationContext) tool.ToolExecutionContext {
	return tool.ToolExecutionContext{
		Context:        ctx,
		ConversationID: invocation.ConversationID,
		CharacterID:    invocation.CharacterID,
		UserMessage:    invocation.UserMessage,
		SpaceID:        invocation.SpaceID,
		Path:           "kernel.builtin",
		RequestID:      invocation.OperationID,
		CorrelationID:  invocation.CorrelationID,
		CausationID:    invocation.CausationID,
		ToolCallID:     invocation.InvocationID,
		IdempotencyKey: invocation.IdempotencyKey,
	}
}

func builtinCallResult(result tool.ToolCallResult) (capability.BuiltinDispatchResult, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return capability.BuiltinDispatchResult{}, err
	}
	dispatch := capability.BuiltinDispatchResult{Output: encoded}
	switch result.Status {
	case tool.ToolStatusSuccess:
		if result.ErrorCode == "" {
			dispatch.Status = capability.ToolResultStatusSuccess
			return dispatch, nil
		}
		dispatch.Status = capability.ToolResultStatusFailed
	case tool.ToolStatusFailed:
		dispatch.Status = capability.ToolResultStatusFailed
	case tool.ToolStatusCancelled:
		dispatch.Status = capability.ToolResultStatusCancelled
	case tool.ToolStatusUnknown, tool.ToolStatusPartialSuccess:
		dispatch.Status = capability.ToolResultStatusUnknown
	default:
		dispatch.Status = capability.ToolResultStatusUnknown
	}
	code := result.ErrorCode
	if code == "" {
		code = capability.ErrorCodeInvalidResult
	}
	dispatch.Error = &capability.ToolError{Code: code, Message: string(encoded), Retryable: false, UserVisible: true}
	return dispatch, nil
}

type kernelProviderRouterInvoker struct {
	invocationService *capability.ProviderInvocationService
	inner             *KernelProviderInvoker
}

func (i kernelProviderRouterInvoker) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	if i.invocationService != nil {
		result, err := i.invocationService.Invoke(ctx, capability.ProviderInvocationRequest{
			CapabilityID:        capability.CapabilityID(req.ServiceID),
			Input:               req.Input,
			PreferredPlacement:  capability.ProviderPlacementCore,
			PreferredProviderID: capability.ProviderID(req.ProviderID),
			IdempotencyKey:      req.IdempotencyKey,
			AllowCore:           true,
			AllowDevice:         true,
		})
		if err != nil {
			return providerrouter.InvokeResult{}, err
		}
		output := result.Output
		if len(output) == 0 {
			output = []byte("{}")
		}
		return providerrouter.InvokeResult{Output: output}, nil
	}
	if i.inner == nil {
		return providerrouter.InvokeResult{}, fmt.Errorf("kernel: provider invoker is not configured")
	}
	response, err := i.inner.Invoke(ctx, ProviderInvokeRequest{Target: req.ServiceID, Payload: req.Input})
	if err != nil {
		return providerrouter.InvokeResult{}, err
	}
	if !response.Success {
		return providerrouter.InvokeResult{}, fmt.Errorf("kernel: provider %q returned an unsuccessful response for service %q", req.ProviderID, req.ServiceID)
	}
	return providerrouter.InvokeResult{Output: response.Result}, nil
}

// kernelProviderDirectCaller 把内核 ProviderInvoker 暴露为路由适配器的直连叶子：
// 只执行内部方法，绝不回到 BusinessCallerAdapter，从接线层排除 adapter 自身递归。
type kernelProviderDirectCaller struct {
	inner *KernelProviderInvoker
}

func (c kernelProviderDirectCaller) InvokeDirect(ctx context.Context, req providerrouter.BusinessCallerRequest) (providerrouter.BusinessCallerResponse, error) {
	if c.inner == nil {
		return providerrouter.BusinessCallerResponse{}, fmt.Errorf("kernel: provider invoker is not configured")
	}
	response, err := c.inner.Invoke(ctx, ProviderInvokeRequest{
		Target:  req.Target,
		Action:  req.Action,
		Payload: req.Payload,
	})
	if err != nil {
		return providerrouter.BusinessCallerResponse{}, err
	}
	return providerrouter.BusinessCallerResponse{
		Success: response.Success,
		Result:  response.Result,
	}, nil
}

// routedProviderInvokerBridge 实现 host_api.ProviderInvoker，把 host.provider.invoke
// 的真实业务直接调用接入 ProviderRouter：可替代服务走路由并按 generation 切换，
// 未声明服务仍由内核内部方法直接执行。
type routedProviderInvokerBridge struct {
	adaptor *providerrouter.BusinessCallerAdapter
}

func (b routedProviderInvokerBridge) Invoke(ctx context.Context, req ProviderInvokeRequest) (ProviderInvokeResponse, error) {
	if b.adaptor == nil {
		return ProviderInvokeResponse{Success: false}, fmt.Errorf("kernel: provider business caller adapter is not configured")
	}
	response, err := b.adaptor.Invoke(ctx, providerrouter.BusinessCallerRequest{
		Target:  req.Target,
		Action:  req.Action,
		Payload: req.Payload,
	})
	if err != nil {
		return ProviderInvokeResponse{Success: false}, err
	}
	return ProviderInvokeResponse{
		Success: response.Success,
		Result:  response.Result,
	}, nil
}

type kernelProviderTrustResolver struct {
	registry *capability.ProviderRegistry
}

func (r kernelProviderTrustResolver) TrustOf(providerID string) plugincontract.TrustLevel {
	trimmed := strings.TrimSpace(providerID)
	if trimmed == "" {
		return plugincontract.TrustUntrusted
	}
	if strings.HasPrefix(trimmed, "builtin.") {
		return plugincontract.TrustSystem
	}
	if r.registry == nil {
		return plugincontract.TrustUntrusted
	}
	def, ok := r.registry.GetByID(capability.ProviderID(trimmed))
	if !ok || def == nil {
		return plugincontract.TrustUntrusted
	}
	if def.Kind == capability.ProviderKindBuiltin || def.Kind == capability.ProviderKindInternal {
		return plugincontract.TrustSystem
	}
	if len(def.Metadata) > 0 {
		if raw, exists := def.Metadata["trustLevel"].(string); exists {
			level := plugincontract.TrustLevel(strings.TrimSpace(raw))
			if level.Valid() {
				return level
			}
		}
	}
	return plugincontract.TrustUntrusted
}

// kernelRuntimeHealthProber 是路由真实宿主健康门依赖的监督器能力；
// *runtime_supervisor.DefaultSupervisor 满足它。
type kernelRuntimeHealthProber interface {
	Probe(ctx context.Context, defID runtime_supervisor.DefinitionID) runtime_supervisor.ProbeResult
}

// kernelProviderRouterHealth 把服务图中的 provider/module 坐标解析为能力定义，
// 并以真实适配器健康、真实运行时探针（readiness/健康/熔断/稳定 generation）和
// 安装/启用状态共同判定可用性。注册记录只用于发现定义，不作为健康证据。
type kernelProviderRouterHealth struct {
	supervisor kernelRuntimeHealthProber
	registry   *capability.ProviderRegistry
	prober     capability.RuntimeHealthProber
	instRepo   domain.InstallationRepository
}

func newKernelProviderRouterHealth(
	supervisor kernelRuntimeHealthProber,
	registry *capability.ProviderRegistry,
	prober capability.RuntimeHealthProber,
	instRepo domain.InstallationRepository,
) *kernelProviderRouterHealth {
	return &kernelProviderRouterHealth{
		supervisor: supervisor,
		registry:   registry,
		prober:     prober,
		instRepo:   instRepo,
	}
}

func (h *kernelProviderRouterHealth) Healthy(providerID string, module plugincontract.ModuleRef) bool {
	if h == nil {
		return true
	}
	pluginID := strings.TrimSpace(module.PluginID)
	moduleID := strings.TrimSpace(module.ModuleID)
	if h.registry != nil && pluginID != "" && moduleID != "" {
		defs := h.registry.ListByExtension(pluginID)
		matched := make([]capability.CapabilityProviderDefinition, 0, len(defs))
		for _, def := range defs {
			if def != nil && strings.TrimSpace(def.ModuleID) == moduleID {
				matched = append(matched, *def)
			}
		}
		if len(matched) > 0 {
			return h.healthMatched(providerID, matched)
		}
	}
	// 未映射到扩展能力定义的提供者（例如内置 core 服务占位）没有可验证证据，
	// 保持既有可用性；扩展插件若缺失定义则由激活/对账链路负责修复。
	return true
}

func (h *kernelProviderRouterHealth) healthMatched(providerID string, defs []capability.CapabilityProviderDefinition) bool {
	ctx := context.Background()
	anyHealthy := false
	for _, def := range defs {
		if !h.installedEnabled(def.ExtensionID) {
			continue
		}
		if h.prober != nil {
			status, ok := h.prober.ProbeRuntimeHealth(ctx, def.Runtime)
			if !ok || (status != capability.HealthReady && status != capability.HealthDegraded) {
				continue
			}
		}
		if h.supervisor != nil {
			hasSupervisorInstance := false
			supervisorHealthy := false
			for _, defID := range kernelSupervisorDefinitionIDs(def) {
				result := h.supervisor.Probe(ctx, defID)
				if result.Probed == 0 {
					continue
				}
				hasSupervisorInstance = true
				if result.Healthy {
					supervisorHealthy = true
					break
				}
			}
			if hasSupervisorInstance && !supervisorHealthy {
				continue
			}
		}
		anyHealthy = true
		break
	}
	return anyHealthy
}

func (h *kernelProviderRouterHealth) installedEnabled(extensionID string) bool {
	extensionID = strings.TrimSpace(extensionID)
	if extensionID == "" || h.instRepo == nil {
		return true
	}
	inst, err := h.instRepo.GetInstallation(context.Background(), domain.ExtensionID(extensionID))
	if err != nil {
		return false
	}
	return inst.InstallationState == domain.InstallationStateInstalled && inst.EnablementState == domain.EnablementEnabled
}

// kernelSupervisorDefinitionIDs 把能力层运行时类型映射回清单运行时类型，得到
// RuntimeSupervisor 真正使用的运行定义 ID。javascript/plugin_js 共享
// javascript 宿主；trusted_service/plugin_service 共享 service 宿主。
func kernelSupervisorDefinitionIDs(def capability.CapabilityProviderDefinition) []runtime_supervisor.DefinitionID {
	extensionID := strings.TrimSpace(def.ExtensionID)
	moduleID := strings.TrimSpace(def.ModuleID)
	if extensionID == "" || moduleID == "" {
		return nil
	}
	var types []domain.RuntimeType
	switch def.Runtime.RuntimeType {
	case capability.RuntimeTypeJavaScript, capability.RuntimeTypePluginJS:
		types = append(types, domain.RuntimeTypeJavaScript)
	case capability.RuntimeTypeWASM:
		types = append(types, domain.RuntimeTypeWASM)
	case capability.RuntimeTypeTrustedService, capability.RuntimeTypePluginService:
		types = append(types, domain.RuntimeTypeService)
	default:
		return nil
	}
	ids := make([]runtime_supervisor.DefinitionID, 0, len(types))
	for _, runtimeType := range types {
		ids = append(ids, runtime_supervisor.BuildRuntimeDefinitionID(extensionID, moduleID, runtimeType))
	}
	return ids
}

// kernelProviderHealthObserver 把真实探测结果增量同步到匹配扩展/模块的能力实例，
// 不重建定义、不影响其他 provider。
type kernelProviderHealthObserver struct {
	reconciler *capability.ExtensionProviderReconciler
}

func (o kernelProviderHealthObserver) RuntimeProbed(_ context.Context, result runtime_supervisor.ProbeResult) error {
	if o.reconciler == nil {
		return nil
	}
	seen := make(map[string]bool, len(result.Instances))
	for _, instance := range result.Instances {
		extensionID := strings.TrimSpace(instance.ExtensionID)
		moduleID := strings.TrimSpace(instance.ModuleID)
		if extensionID == "" || moduleID == "" {
			continue
		}
		key := extensionID + "\x1f" + moduleID
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := o.reconciler.ReconcileRuntimeHealth(extensionID, moduleID, kernelCapabilityHealthStatus(instance.Health)); err != nil {
			return fmt.Errorf("kernel: sync probed provider health for %s/%s: %w", extensionID, moduleID, err)
		}
	}
	return nil
}

// kernelActivationHealthBackfill 在按需激活成功后用真实探测结果回填 provider
// 实例健康。回填值只来自 Probe（真实宿主 Health），探测不健康时同步为
// unhealthy/degraded；同步失败原样记录，不影响已成功的激活。
type kernelActivationHealthBackfill struct {
	supervisor *runtime_supervisor.DefaultSupervisor
}

func (b kernelActivationHealthBackfill) RuntimeActivated(ctx context.Context, result runtime_supervisor.ReconcileResult) {
	if b.supervisor == nil || result.DefinitionID == "" {
		return
	}
	probeResult := b.supervisor.Probe(context.WithoutCancel(ctx), result.DefinitionID)
	if probeResult.SyncError != nil {
		log.Printf("[activation-health] %v", probeResult.SyncError)
	}
}

func kernelCapabilityHealthStatus(status runtime_supervisor.HealthStatus) capability.HealthStatus {
	switch status {
	case runtime_supervisor.HealthHealthy:
		return capability.HealthReady
	case runtime_supervisor.HealthDegraded:
		return capability.HealthDegraded
	case runtime_supervisor.HealthUnhealthy:
		return capability.HealthUnhealthy
	default:
		return capability.HealthUnknown
	}
}
