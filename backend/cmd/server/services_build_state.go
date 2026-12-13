package main

import (
	"database/sql"

	"github.com/u-ai/backend/internal/agentpermission"
	"github.com/u-ai/backend/internal/agentplatform"
	"github.com/u-ai/backend/internal/agentrun"
	"github.com/u-ai/backend/internal/attention"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/desktoppet/behavior"
	"github.com/u-ai/backend/internal/desktoppet/behavior/adapters"
	"github.com/u-ai/backend/internal/desktoppet/installation"
	"github.com/u-ai/backend/internal/desktoppet/installation/coordinator"
	installationprojection "github.com/u-ai/backend/internal/desktoppet/installation/projection"
	installationrecovery "github.com/u-ai/backend/internal/desktoppet/installation/recovery"
	"github.com/u-ai/backend/internal/desktoppet/readiness"
	"github.com/u-ai/backend/internal/desktoppet/release"
	"github.com/u-ai/backend/internal/desktoppet/release/importer"
	releaserepo "github.com/u-ai/backend/internal/desktoppet/release/repository"
	releasestorage "github.com/u-ai/backend/internal/desktoppet/release/storage"
	releaseworker "github.com/u-ai/backend/internal/desktoppet/release/worker"
	"github.com/u-ai/backend/internal/desktoppet/runtime"
	runtimev1 "github.com/u-ai/backend/internal/desktoppet/runtime/protocol/v1"
	desktoppetsecurity "github.com/u-ai/backend/internal/desktoppet/security"
	"github.com/u-ai/backend/internal/devicemesh/gamemode"
	devicemeshserver "github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/extension"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	extensionmcp "github.com/u-ai/backend/internal/extension/kernel/mcp"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	mcp "github.com/u-ai/backend/internal/extension/mcpruntime"
	mcpservice "github.com/u-ai/backend/internal/extension/mcpruntime/service"
	"github.com/u-ai/backend/internal/graph"
	"github.com/u-ai/backend/internal/imagegen"
	"github.com/u-ai/backend/internal/imageintelligence"
	"github.com/u-ai/backend/internal/imageprovider"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/knowledge"
	"github.com/u-ai/backend/internal/media"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/internal/notificationruntime"
	newoutbox "github.com/u-ai/backend/internal/outbox"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/queue"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/scriptruntime/commandenv"
	syncpkg "github.com/u-ai/backend/internal/sync"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/temporal"
	"github.com/u-ai/backend/internal/vision"
	"github.com/u-ai/backend/internal/workspace"
	workspacegit "github.com/u-ai/backend/internal/workspace/git"
	"github.com/u-ai/backend/pkg/app"
	"github.com/u-ai/backend/pkg/resourceuri"
)

type appServicesBuilder struct {
	ctx            *app.AppContext
	graphSvc       graph.Service
	bootstrap      *runtimeBootstrap
	runtimeProfile runtimeprofile.Profile
	policy         runtimeprofile.Policy

	agentRunService           *agentrun.Service
	gameModeService           *gamemode.Service
	temporalSvc               *temporal.Service
	memoryConsumers           *ownedMemoryConsumers
	relTimeCoordinator        *temporal.RelationshipTimeCoordinator
	knowledgeSvc              knowledge.Service
	visionSvc                 vision.Service
	syncApplier               syncpkg.EntityMutationApplier
	syncService               *syncpkg.Service
	usageStore                *mindruntime.ModelUsageStore
	chatSvc                   chat.Service
	extensionRuntime          *extension.Runtime
	kernelRoot                string
	kernelDBPath              string
	charRepo                  character.Repository
	kernelCharReader          *kernelCharacterReader
	kernelConvReader          *kernelConversationReader
	kernelConversationCreator *conversationCreatorAdapter
	kernelProjectAdapter      *projectAdapter
	kernelTurnController      *conversationTurnControllerAdapter
	kernelDirectory           *kernelDirectoryAdapter
	kernelMemQuerySvc         *kernelMemoryQueryService
	nodeResolver              script_host.NodeEnvironmentResolver
	artifactResolver          script_host.ArtifactResolver
	commandResolver           commandenv.Resolver

	imagegenSvc         imagegen.Service
	providerRegistry    *imageprovider.Registry
	resourceResolver    *resourceuri.PhysicalResolver
	imageIntelligence   imageintelligence.ImageIntelligence
	artifactRuntime     *ArtifactRuntime
	workspaceRegistry   *workspace.Registry
	workspaceService    *workspace.Service
	workspaceGitHandler *workspacegit.GitHandler
	mediaService        *media.Service
	browserProvider     browser.BrowserProvider

	pendingInvocationManager  *capability.PendingInvocationManager
	pendingTaskManager        *task_runtime.PendingTaskManager
	meshHub                   *devicemeshserver.ConnectionHub
	canonicalStdioFactory     *extensionmcp.CanonicalStdioFactory
	canonicalStdioRegistry    *extensionmcp.CanonicalStdioRegistry
	canonicalRemoteRegistry   *extensionmcp.CanonicalRemoteRegistry
	mcpRepository             *mcp.Repository
	mcpAcquisitionPersistence *mcpAcquisitionPersistence
	mcpAcquisitionRuntime     acquisition.MCPRuntimeConnectPort
	agentAdminController      *serverAgentAdminController
	scopeRelationDB           *sql.DB
	taskOwnershipBinding      *task_runtime.OwnedRuntimeBinding
	kernelRuntimeIdentity     runtimeidentity.Identity
	kernelChatAppender        *conversationMessageAppenderAdapter
	kernelContainer           *kernel.Container
	mcpRuntime                *mcpservice.Runtime
	mcpRuntimeErr             error
	toolFacade                *kernel.ToolFacade

	tracker                   *interaction.SQLiteInteractionTracker
	newOutboxStore            *newoutbox.SQLiteOutboxStore
	runtimeQueue              *queue.SQLiteRuntimeQueueStore
	deliveryStore             *delivery.SQLiteDeliveryStore
	deliveryWorker            *delivery.Worker
	deliveryAdapter           *chatDeliveryAdapter
	newOutboxWorker           *newoutbox.Worker
	reflectionMemoryAdapter   *reflectionMemoryServiceAdapter
	orch                      *interaction.RuntimeContextService
	runtimePipeline           *interaction.RuntimePipeline
	goalRegistry              *decision.GoalRegistry
	reflectionService         *interaction.ReflectionService
	evolutionStore            *interaction.EvolutionStore
	evolutionWorkspace        *interaction.EvolutionBuildWorkspace
	championTable             *promotionlifecycle.ChampionTable
	breakerTable              *promotionlifecycle.BreakerTable
	mutationJournal           *chat.MutationJournal
	settingsCatalog           *coresystem.SettingsCatalog
	rsiRuntime                *rsiOrchestrator
	defaultCharProvider       *defaultCharacterProvider
	accessPolicy              *agentpermission.Service
	attentionService          *attention.Service
	entry                     *interaction.UnifiedEntry
	reconciliationEngine      *mindruntime.ReconciliationEngine
	recoveryDescriptor        *interaction.RecoveryDescriptorService
	pauseResumeService        *interaction.PauseResumeService
	backgroundTaskCoordinator *interaction.BackgroundTaskCoordinator
	ownedWorkerPort           *ownedWorkerEnginePort
	codingAllocator           *codingWorkerWorktreeAllocator
	multiAgentCoordinator     *interaction.MultiAgentCoordinator
	nativeMultiAgent          *chatMultiAgentRuntime
	codingReviewer            *codingWorktreeReviewerService
	voiceEntry                *interaction.VoiceEntry
	kernelRecoveryErr         error
	desktopPetDataDir         string

	installationRepo             installation.Repository
	installationRepoV2           installation.RepositoryV2
	installationCoordinator      coordinator.InstallationCoordinator
	runtimeV1Facade              *runtimev1.RuntimeFacade
	releaseRepo                  *releaserepo.SQLiteRepository
	releaseStoragePort           *releasestorage.FileSystemStorage
	releaseEventPublisher        *release.ReleaseEventPublisher
	releaseEventOutboxDispatcher *releaseworker.EventOutboxDispatcher
	newReleaseService            release.ReleaseService
	pathRegistry                 *desktoppetsecurity.PathRootRegistry
	importStagingRepo            desktoppetsecurity.ImportStagingRepository
	desiredOutboxWorker          *installation.DesiredStateOutboxWorker
	projectionBridge             *installationprojection.ProjectionBridge
	petPackageImporter           *importer.PackageImporter
	installationRecoveryWorker   *installationrecovery.RecoveryWorker
	desktopInstanceStore         *security.DesktopInstanceStore
	ownershipGuard               desktoppetsecurity.OwnershipGuard
	bootstrapTicketRepo          *runtime.BootstrapTicketRepository
	behaviorSvc                  *behavior.BehaviorService
	adapterManager               *adapters.AdapterManager
	behaviorMeshPublisher        *desktopPetBehaviorMeshPublisher
	runtimeDomainEventConsumer   *runtimev1.OutboxConsumer
	safeModeCtrl                 *readiness.SafeModeController
	readinessSvc                 *readiness.ReadinessService
	releaseRecoveryWorker        *release.ReleaseRecoveryWorker
	desktopPetOwnerMapper        *desktopPetOwnerMapper
	notificationRuntime          *notificationruntime.Runtime
	agentPlatformService         *agentplatform.Service
}
