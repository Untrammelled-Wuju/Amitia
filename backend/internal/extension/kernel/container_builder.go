package kernel

import (
	"context"
	"database/sql"
	"github.com/u-ai/backend/internal/artifact"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/desktoppet/integration"
	"github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/authority"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/observability"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/mcpruntime"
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

func (b *ContainerBuilder) Build(ctx context.Context) (*Container, error) {
	s := &kernelBuildState{ctx: ctx, builder: b}
	if err := s.buildReleaseAndResolvers(); err != nil {
		return nil, err
	}
	if err := s.buildStorageFoundation(); err != nil {
		return nil, err
	}
	if err := s.buildWorkflowPackageCapabilityFoundation(); err != nil {
		return nil, err
	}
	if err := s.buildObservabilityExecutionCore(); err != nil {
		return nil, err
	}
	if err := s.buildTaskScheduleEventFoundation(); err != nil {
		return nil, err
	}
	if err := s.buildLifecycleAndProviderCore(); err != nil {
		return nil, err
	}
	defer func() {
		if s.initCancel != nil {
			s.initCancel()
		}
	}()
	if err := s.buildProviderRouterAndAcquisition(); err != nil {
		return nil, err
	}
	if err := s.buildRecoveryFacadesAndRoutes(); err != nil {
		return nil, err
	}
	if err := s.buildDispatchersToolsAndResume(); err != nil {
		return nil, err
	}
	if err := s.buildUIContributions(); err != nil {
		return nil, err
	}
	if err := s.buildExtensionCenterAndLifecycle(); err != nil {
		return nil, err
	}
	return s.assembleContainer()
}
