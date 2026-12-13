package kernel

import (
	"context"
	"database/sql"
	"github.com/u-ai/backend/internal/artifact"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/desktoppet/integration"
	"github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/mcpruntime"
	"github.com/u-ai/backend/internal/gamehost/upgrade"
	"github.com/u-ai/backend/internal/imagegen"
	"github.com/u-ai/backend/internal/imageprovider"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
	"github.com/u-ai/backend/internal/media"
	"github.com/u-ai/backend/internal/nativebridge"
	"github.com/u-ai/backend/internal/runtimehost"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/vision"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/pkg/resourceuri"
	"strings"
)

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
