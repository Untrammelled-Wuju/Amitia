// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/config"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/agentpermission"
	"github.com/u-ai/backend/internal/agentplatform"
	"github.com/u-ai/backend/internal/agentrun"
	"github.com/u-ai/backend/internal/attention"
	"github.com/u-ai/backend/internal/belief"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/chat"
	chatlocalmodel "github.com/u-ai/backend/internal/chat/localmodel"
	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/desktoppet/behavior"
	"github.com/u-ai/backend/internal/desktoppet/behavior/adapters"
	"github.com/u-ai/backend/internal/desktoppet/behavior/events"
	"github.com/u-ai/backend/internal/desktoppet/behavior/wiring"
	"github.com/u-ai/backend/internal/desktoppet/installation"
	"github.com/u-ai/backend/internal/desktoppet/installation/coordinator"
	installationprojection "github.com/u-ai/backend/internal/desktoppet/installation/projection"
	installationrecovery "github.com/u-ai/backend/internal/desktoppet/installation/recovery"
	desktoppetintegration "github.com/u-ai/backend/internal/desktoppet/integration"
	petpluginboundary "github.com/u-ai/backend/internal/desktoppet/plugin_boundary"
	"github.com/u-ai/backend/internal/reminder"
	"github.com/u-ai/backend/internal/runtimeidentity"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/pkg/platform"

	channelsandbox "github.com/u-ai/backend/internal/channel/sandbox"
	"github.com/u-ai/backend/internal/desktoppet/readiness"
	"github.com/u-ai/backend/internal/desktoppet/release"
	releasebuild "github.com/u-ai/backend/internal/desktoppet/release/build"
	"github.com/u-ai/backend/internal/desktoppet/release/importer"
	releaserepo "github.com/u-ai/backend/internal/desktoppet/release/repository"
	releasestorage "github.com/u-ai/backend/internal/desktoppet/release/storage"
	releaseworker "github.com/u-ai/backend/internal/desktoppet/release/worker"
	"github.com/u-ai/backend/internal/desktoppet/runtime"
	runtimev1 "github.com/u-ai/backend/internal/desktoppet/runtime/protocol/v1"
	desktoppetsecurity "github.com/u-ai/backend/internal/desktoppet/security"
	"github.com/u-ai/backend/internal/devicemesh"
	devicemeshagent "github.com/u-ai/backend/internal/devicemesh/agent"
	meshaudit "github.com/u-ai/backend/internal/devicemesh/audit"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/devicemesh/gamemode"
	devicemeshserver "github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/embedding"
	"github.com/u-ai/backend/internal/extension"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	kernelexecution "github.com/u-ai/backend/internal/extension/kernel/execution"
	extensionmcp "github.com/u-ai/backend/internal/extension/kernel/mcp"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/extension/kernel/skill"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/mcpruntime"
	mcpservice "github.com/u-ai/backend/internal/extension/mcpruntime/service"
	"github.com/u-ai/backend/internal/extensioncontext"
	"github.com/u-ai/backend/internal/gamehost/management"
	"github.com/u-ai/backend/internal/graph"
	"github.com/u-ai/backend/internal/imagegen"
	"github.com/u-ai/backend/internal/imageintelligence"
	"github.com/u-ai/backend/internal/imageprovider"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
	"github.com/u-ai/backend/internal/imageprovider/defaultregistry"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/knowledge"
	"github.com/u-ai/backend/internal/media"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/migration"
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/internal/nativebridge"
	"github.com/u-ai/backend/internal/notificationruntime"
	newoutbox "github.com/u-ai/backend/internal/outbox"
	"github.com/u-ai/backend/internal/personality"
	"github.com/u-ai/backend/internal/pipelinecheckpoint"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/psyche/appraisal"
	"github.com/u-ai/backend/internal/psyche/budget"
	"github.com/u-ai/backend/internal/queue"
	"github.com/u-ai/backend/internal/runtimeorchestrator"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/safety"
	"github.com/u-ai/backend/internal/scriptruntime/commandenv"
	"github.com/u-ai/backend/internal/spaceidentity"
	syncpkg "github.com/u-ai/backend/internal/sync"
	"github.com/u-ai/backend/internal/system/dataportability"
	"github.com/u-ai/backend/internal/temporal"
	"github.com/u-ai/backend/internal/vision"
	"github.com/u-ai/backend/internal/workspace"
	workspacegit "github.com/u-ai/backend/internal/workspace/git"
	"github.com/u-ai/backend/log"
	"github.com/u-ai/backend/pkg/app"
	"github.com/u-ai/backend/pkg/resourceuri"
	"gorm.io/gorm"
	amitialog "log"
)

type AppServices struct {
	LocalSpaceID                 string
	LocalDeviceID                string
	ModelUsage                   *mindruntime.ModelUsageStore
	RuntimeProfile               runtimeprofile.Profile
	RuntimePolicy                runtimeprofile.Policy
	DB                           *gorm.DB
	DeviceMesh                   *devicemesh.Runtime
	OwnedBusiness                *business.Engine
	Reminders                    *reminder.Service
	DeliveryStore                *delivery.SQLiteDeliveryStore
	ChatDeliveryAdapter          chat.DeliveryStore
	DeliveryWorker               *delivery.Worker
	Browser                      browser.BrowserProvider
	Graph                        graph.Service
	MemoryConsumers              *ownedMemoryConsumers
	Knowledge                    knowledge.Service
	Vision                       vision.Service
	ImageGen                     imagegen.Service
	ImageProviders               *imageprovider.Registry
	ImageIntelligence            imageintelligence.ImageIntelligence
	Chat                         chat.Service
	UnifiedEntry                 *interaction.UnifiedEntry
	ChatRuntime                  *interaction.RuntimeContextService
	OwnedIngress                 *ownedChatIngress
	ContinuityOwner              *ownedContinuityRuntime
	RuntimeQueue                 *queue.SQLiteRuntimeQueueStore
	NewOutbox                    *newoutbox.SQLiteOutboxStore
	OutboxWorker                 *newoutbox.Worker
	InstallationCoordinator      coordinator.InstallationCoordinator
	InstallationRepo             installation.RepositoryV2
	InstallationRecoveryWorker   *installationrecovery.RecoveryWorker
	InstallationProjectionBridge *installationprojection.ProjectionBridge
	InstallationDesiredOutbox    *installation.DesiredStateOutboxWorker
	NewReleaseService            release.ReleaseService
	ReleaseRecoveryWorker        *release.ReleaseRecoveryWorker
	ReleaseEventPublisher        *release.ReleaseEventPublisher
	ReleaseEventOutboxDispatcher *releaseworker.EventOutboxDispatcher
	DesktopPetRuntimeV1          *runtimev1.RuntimeFacade
	BehaviorService              *behavior.BehaviorService
	AdapterManager               *adapters.AdapterManager
	DesktopPetBehaviorMesh       *desktopPetBehaviorMeshPublisher
	DesktopPetOwnerMapper        *desktopPetOwnerMapper
	Reconciliation               *mindruntime.ReconciliationEngine
	VoiceEntry                   *interaction.VoiceEntry
	Extension                    *extension.Runtime
	KernelContainer              *kernel.Container
	Temporal                     *temporal.Service
	RelTimeCoordinator           *temporal.RelationshipTimeCoordinator
	OwnershipGuard               desktoppetsecurity.OwnershipGuard
	PathRegistry                 *desktoppetsecurity.PathRootRegistry
	ImportStagingRepo            desktoppetsecurity.ImportStagingRepository
	PackageImporter              *importer.PackageImporter
	Readiness                    *readiness.ReadinessService
	SafeMode                     *readiness.SafeModeController
	CanonicalStdioFactory        *extensionmcp.CanonicalStdioFactory
	CanonicalStdioRegistry       *extensionmcp.CanonicalStdioRegistry
	CanonicalRemoteRegistry      *extensionmcp.CanonicalRemoteRegistry
	CanonicalStdioCaller         *CanonicalStdioCaller
	MCPRuntime                   *mcpservice.Runtime
	DesktopInstanceStore         *security.DesktopInstanceStore
	RuntimeOrchestrator          RuntimeOrchestrator
	RuntimeDomainEventConsumer   *runtimev1.OutboxConsumer
	RecoveryDescriptor           *interaction.RecoveryDescriptorService
	PauseResumeService           *interaction.PauseResumeService
	BackgroundTaskCoordinator    *interaction.BackgroundTaskCoordinator
	MultiAgentCoordinator        *interaction.MultiAgentCoordinator
	WorkbenchTaskTracker         interaction.InteractionTracker
	GameCenterService            *management.GameCenterManagementService
	GameMode                     *gamemode.Service
	MediaService                 *media.Service
	WorkspaceRegistry            *workspace.Registry
	WorkspaceService             *workspace.Service
	WorkspaceGitHandler          *workspacegit.GitHandler
	DataPortability              *dataportability.Coordinator
	Artifact                     *ArtifactRuntime
	ChatAttachmentTickets        *chatAttachmentMediaTicketSigner
	Sync                         *syncpkg.Service
	NativeBridgeRelay            *nativeBridgeRelay
	NotificationRuntime          *notificationruntime.Runtime
	AccessPolicy                 *agentpermission.Service
	Attention                    *attention.Service
	AgentPlatform                *agentplatform.Service
	AgentRuns                    *agentrun.Service
	ReflectionService            *interaction.ReflectionService
	EvolutionStore               *interaction.EvolutionStore
	EvolutionWorkspace           *interaction.EvolutionBuildWorkspace
	ChampionTable                *promotionlifecycle.ChampionTable
	BreakerTable                 *promotionlifecycle.BreakerTable
	MutationJournal              *chat.MutationJournal
	RSIRuntime                   *rsiOrchestrator
	SettingsCatalog              *coresystem.SettingsCatalog
}

type trackerTaskExperienceSource struct {
	tracker *interaction.SQLiteInteractionTracker
}

func (s *trackerTaskExperienceSource) ListInteractionRecords(ctx context.Context, scope interaction.ReflectionScopeKey, cutoff time.Time, limit int) ([]*interaction.InteractionRecord, error) {
	if s == nil || s.tracker == nil {
		return nil, errors.New("reflection: interaction tracker unavailable")
	}
	records, err := s.tracker.ListByScope(ctx, interaction.InteractionScope{
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
	})
	if err != nil {
		return nil, err
	}
	filtered := make([]*interaction.InteractionRecord, 0, len(records))
	for _, record := range records {
		if record == nil {
			continue
		}
		if !cutoff.IsZero() && record.UpdatedAt.Before(cutoff) {
			continue
		}
		filtered = append(filtered, record)
		if limit > 0 && len(filtered) >= limit {
			break
		}
	}
	return filtered, nil
}

type RuntimeOrchestrator interface {
	StartPhase(ctx context.Context, phase runtimeorchestrator.ComponentPhase) error
	StopAll(ctx context.Context) error
	Snapshot() runtimeorchestrator.RuntimeSnapshot
	RefreshHealth(ctx context.Context) runtimeorchestrator.RuntimeSnapshot
	GraphService() graph.Service
	SetGraphService(svc graph.Service)
}

type defaultCharacterProvider struct {
	repo character.Repository
}

func (p *defaultCharacterProvider) GetDefaultCharacterID(ctx context.Context) (string, error) {
	profile, err := p.repo.GetRuntimeProfile("")
	if err != nil {
		return "", err
	}
	return profile.CharacterID, nil
}

type reflectionMemoryServiceAdapter struct {
	runtime *canonicalChatMemoryRuntime
}

func (a reflectionMemoryServiceAdapter) SubmitReflectionCandidate(req interaction.ReflectionCandidateSubmitRequest) error {
	if a.runtime == nil {
		return fmt.Errorf("当前记忆业务尚未就绪")
	}
	ctx, finish, err := a.runtime.begin(context.Background())
	if err != nil {
		return err
	}
	defer finish()
	request, err := a.runtime.request(a.runtime.spaceID, req.CharacterID)
	if err != nil {
		return err
	}
	request.RequestID = "reflection-" + memorySubmissionFingerprint(req.RequestID, req.CandidateID, req.Topic)
	request.ConversationID = req.ConversationID
	kind := strings.TrimSpace(req.SuggestedMemoryType)
	if _, ok := business.NormalizeMemoryType(kind); !ok {
		kind = string(business.MemoryTypeFact)
	}
	statusTag := strings.TrimSpace(req.Status)
	if statusTag == "" {
		if req.Verified {
			statusTag = "verified"
		} else {
			statusTag = "hypothesis"
		}
	}
	memKey := "reflection:" + statusTag + ":" + strings.TrimSpace(req.CandidateID) + ":" + req.Topic
	result, err := a.runtime.engine.SubmitMemoryCandidate(ctx, request, business.MemoryCandidateInput{Key: memKey, Value: req.Abstract, MemoryType: kind, Importance: req.Importance, Pinned: req.Verified})
	if err != nil {
		return err
	}
	if !result.Saved || result.Acknowledgement.OwnerID != result.Scope.ResourceOwnerID {
		return fmt.Errorf("反思候选尚未获得所有者保存确认")
	}
	return nil
}

func NewAppServices(ctx *app.AppContext, graphSvc graph.Service, bootstrap *runtimeBootstrap, runtimeProfile runtimeprofile.Profile, policy runtimeprofile.Policy) (*AppServices, error) {
	if config.AppCfg == nil {
		config.AppCfg = &config.Config{}
	}
	agentRunService, err := agentrun.NewService(ctx.DB)
	if err != nil {
		return nil, err
	}
	gameModeService, err := gamemode.NewService(ctx.DB)
	if err != nil {
		return nil, fmt.Errorf("initialize game mode service: %w", err)
	}
	temporalSvc := temporal.NewService(temporal.NewRepository(ctx.DB), temporal.SystemClock{})
	memoryConsumers := &ownedMemoryConsumers{profile: runtimeProfile}
	relTimeRepo := temporal.NewRelationshipTimeRepository(ctx.DB, temporal.SystemClock{})
	relTimeCoordinator := temporal.NewRelationshipTimeCoordinator(relTimeRepo, temporal.SystemClock{})
	knowledgeSvc := knowledge.NewService(ctx)
	tool.SetKnowledgeService(knowledgeSvc)
	visionRepo := vision.NewRepository(ctx.DB)
	visionSvc := vision.NewService(visionRepo)
	compressor := chat.NewCompressor(ctx.DB)
	syncApplier := syncpkg.NewBusinessApplier(ctx.DB)
	syncService := syncpkg.NewService(ctx.DB, syncApplier)
	usageStore, usageErr := mindruntime.NewModelUsageStore(ctx.DB, spaceidentity.DefaultSpaceID())
	if usageErr != nil {
		return nil, fmt.Errorf("initialize model usage: %w", usageErr)
	}
	chatSvc := chat.NewService(chat.NewRepository(ctx), ctx, compressor, visionSvc, graphSvc, syncService.ChangeLog)
	chatSvc.SetUsageStore(usageStore)
	if binder, ok := chatSvc.(interface{ SetKnowledgePort(chat.KnowledgePort) }); ok {
		binder.SetKnowledgePort(knowledgeSvc)
	}
	extensionRuntime, err := extension.NewRuntime(context.Background(), ctx.DB, "1.0.0")
	if err != nil {
		log.Error("failed to initialize skill runtime:", err)
		panic("failed to initialize skill runtime")
	}
	kernelRoot := filepath.Join(os.TempDir(), "amitia-extension-kernel")
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		kernelRoot = filepath.Join(config.AppCfg.Storage.DataDir, "extensions-v2")
	}
	if err := extensionRuntime.AttachKernel(kernelRoot); err != nil {
		log.Error("failed to initialize extension kernel:", err)
		panic("failed to initialize extension kernel")
	}
	kernelDBPath := filepath.Join(kernelRoot, "kernel.db")
	charRepo := character.NewRepository(ctx)
	kernelCharReader := newKernelCharacterReader()
	kernelConvReader := newKernelConversationReader()
	kernelConversationCreator := newConversationCreatorAdapter()
	kernelProjectAdapter := newProjectAdapter()
	kernelTurnController := newConversationTurnControllerAdapter()
	kernelDirectory := newKernelDirectoryAdapter()
	kernelMemQuerySvc := newKernelMemoryQueryService()
	var nodeResolver script_host.NodeEnvironmentResolver
	var artifactResolver script_host.ArtifactResolver
	var commandResolver commandenv.Resolver
	if bootstrap != nil {
		nodeResolver = bootstrap.NodeEnvironmentResolver()
		host := bootstrap.RuntimeHost()
		if host != nil {
			var resolverErr error
			artifactResolver, resolverErr = script_host.NewArtifactResolver(script_host.ResolveContext{
				Host: host,
			})
			if resolverErr != nil {
				log.Error("failed to create artifact resolver:", resolverErr)
			}
			commandResolver, resolverErr = commandenv.NewResolver(commandenv.ResolveContext{
				NodeResolver: bootstrap.NodeEnvironmentResolver(),
			})
			if resolverErr != nil {
				log.Error("failed to create command resolver:", resolverErr)
			}
		}
	}

	imagegenRepo := imagegen.NewRepository(ctx.DB)
	providerRegistry, registryErr := defaultregistry.New()
	if registryErr != nil {
		return nil, fmt.Errorf("initialize image provider registry: %w", registryErr)
	}
	imagegenSvc := imagegen.NewService(imagegenRepo, providerRegistry)
	artifactRuntime, artifactErr := BuildArtifactRuntime(ctx.DB, "", nil)
	if artifactErr != nil {
		return nil, fmt.Errorf("failed to build artifact runtime: %w", artifactErr)
	}
	var resourceResolver *resourceuri.PhysicalResolver
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		resolver, resolverErr := resourceuri.NewPhysicalResolver(resourceuri.PhysicalRoots{
			Data: config.AppCfg.Storage.DataDir,
		})
		if resolverErr != nil {
			log.Warn("failed to create resource resolver for image intelligence:", resolverErr)
		} else {
			resourceResolver = resolver
		}
	}

	var imageIntelligence imageintelligence.ImageIntelligence
	if resourceResolver != nil {
		imageIntelligence = imageintelligence.NewImageIntelligenceFactory(visionSvc, imagegenSvc, providerRegistry, resourceResolver, artifactRuntime.Service).Build()
	}

	var workspaceRegistry *workspace.Registry
	var workspaceService *workspace.Service
	var workspaceGitHandler *workspacegit.GitHandler
	var workspaceSAF workspace.SAFBridge
	if bootstrap != nil && bootstrap.AndroidNativeBridge() != nil {
		workspaceSAF = newWorkspaceSAFBridge(bootstrap.AndroidNativeBridge())
	}
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		workspaceRegistry, workspaceService, workspaceGitHandler, err = buildWorkspaceServices(config.AppCfg.Storage.DataDir, resourceResolver, ctx.DB, workspaceSAF, nil)
		if err != nil {
			return nil, fmt.Errorf("initialize workspace services: %w", err)
		}
	}
	var mediaService *media.Service
	if bootstrap != nil {
		mediaService = buildMediaService(bootstrap.RuntimeHost(), config.AppCfg.Storage.DataDir, resourceResolver, workspaceService)
		chatlocalmodel.SetGlobalRuntimeHost(bootstrap.RuntimeHost())
		if mediaService != nil {
			chatlocalmodel.SetGlobalMediaMaterializer(mediaService.Materializer())
		}
	}

	var browserProvider browser.BrowserProvider
	if config.AppCfg != nil && config.AppCfg.Providers.Browser.Enabled {
		browserProvider, err = buildProductionBrowserProvider(config.AppCfg, bootstrap)
		if err != nil {
			return nil, fmt.Errorf("browser provider init failed: %w", err)
		}
	} else {
		browserProvider = browser.NewDisabledProvider()
	}

	pendingInvocationManager := capability.NewPendingInvocationManager()
	pendingTaskManager := task_runtime.NewPendingTaskManager()

	meshHub := devicemeshserver.NewConnectionHub()

	canonicalStdioFactory := extensionmcp.NewCanonicalStdioFactory(commandResolver)
	canonicalStdioRegistry := extensionmcp.NewCanonicalStdioRegistry(canonicalStdioFactory)
	canonicalRemoteFactory := extensionmcp.NewCanonicalRemoteFactory()
	canonicalRemoteRegistry := extensionmcp.NewCanonicalRemoteRegistry(canonicalRemoteFactory)
	mcpRepository := mcp.NewRepository(ctx.DB)
	var mcpRuntime *mcpservice.Runtime
	var mcpRuntimeErr error
	mcpAcquisitionPersistence, err := newMCPAcquisitionPersistence(mcpRepository, mcpDataDirectory(ctx))
	if err != nil {
		return nil, fmt.Errorf("initialize MCP acquisition persistence: %w", err)
	}
	mcpAcquisitionRuntime := newMCPAcquisitionRuntime(canonicalStdioRegistry, canonicalRemoteRegistry, func() *mcpservice.Runtime { return mcpRuntime })
	agentAdminController := newServerAgentAdminController(chatSvc, charRepo, ctx.DB, graphSvc, extensionRuntime.Kernel, mcpRepository)
	agentAdminController.memory = memoryConsumers
	if setter, ok := chatSvc.(interface {
		SetMemoryConsumers(business.MemoryConsumerPort)
	}); ok {
		setter.SetMemoryConsumers(memoryConsumers)
	}
	scopeRelationDB, err := ctx.DB.DB()
	if err != nil {
		return nil, fmt.Errorf("scope relation database unavailable: %w", err)
	}

	taskOwnershipBinding := &task_runtime.OwnedRuntimeBinding{}
	kernelRuntimeIdentity := runtimeidentity.Identity{}
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" &&
		(runtimeProfile == runtimeprofile.ProfileLocal || runtimeProfile == runtimeprofile.ProfileDeviceAgent) {
		localIdentity, identityErr := devicemeshagent.NewIdentityStore(config.AppCfg.Storage.DataDir).Load()
		if identityErr != nil {
			return nil, fmt.Errorf("load kernel runtime identity: %w", identityErr)
		}
		kernelRuntimeIdentity = runtimeidentity.Identity{
			SpaceID:   runtimeidentity.ParseSpaceID(spaceidentity.DefaultSpaceID()),
			DeviceID:  localIdentity.DeviceID,
			RuntimeID: localIdentity.RuntimeID,
		}
	}
	kernelChatAppender := newConversationMessageAppenderAdapter()
	kernelChatAppender.artifacts = artifactRuntime
	kernelBuilder := kernel.NewContainerBuilder().
		WithKernelRuntime(extensionRuntime.Kernel).
		WithTaskOwnershipBinding(taskOwnershipBinding).
		WithRuntimeIdentity(kernelRuntimeIdentity).
		WithWorkshopModelGenerator(chatSvc).
		WithModelGateway(newModelGatewayAdapter(chatSvc)).
		WithModelDefaultsProvider(newModelGatewayAdapter(chatSvc)).
		WithConversationForker(kernelConversationCreator).
		WithDBPath(kernelDBPath).
		WithScopeRelationDB(scopeRelationDB).
		WithExtensionRoot(kernelRoot).
		WithCharacterReader(kernelCharReader).
		WithCharacterRevisionReader(func(readCtx context.Context, characterID string) (int64, error) {
			var revision int64
			if err := ctx.DB.WithContext(readCtx).Raw("SELECT revision FROM characters WHERE id = ?", characterID).Row().Scan(&revision); err != nil {
				return 0, err
			}
			return revision, nil
		}).
		WithConversationReader(kernelConvReader).
		WithMemoryQueryService(kernelMemQuerySvc).
		WithAgentAdminController(agentAdminController).
		WithConversationMessageSender(newConversationMessageSenderAdapter(kernelChatAppender)).
		WithConversationMessageAppender(kernelChatAppender).
		WithConversationCreator(kernelConversationCreator).
		WithConversationLister(kernelConversationCreator).
		WithConversationDeleter(kernelConversationCreator).
		WithConversationWorkspaceResolver(kernelConversationCreator).
		WithConversationTurnController(kernelTurnController).
		WithConversationArchiver(kernelConversationCreator).
		WithConversationReorderer(kernelConversationCreator).
		WithConversationTurns(kernelConvReader).
		WithConversationUpdater(kernelConvReader).
		WithConversationPinner(kernelConversationCreator).
		WithDirectoryLister(kernelDirectory).
		WithDirectoryCreator(kernelDirectory).
		WithProjectLister(kernelProjectAdapter).
		WithProjectCreator(kernelProjectAdapter).
		WithProjectUpdater(kernelProjectAdapter).
		WithProjectReorderer(kernelProjectAdapter).
		WithProjectDeleter(kernelProjectAdapter).
		WithVectorStore(newKernelVectorStoreAdapter(ctx.DB)).
		WithNodeEnvironmentResolver(nodeResolver).
		WithHostArtifactResolver(artifactResolver).
		WithVisionService(visionSvc).
		WithImageGenService(imagegenSvc).
		WithImageProviderRegistry(providerRegistry).
		WithArtifactService(artifactRuntime.Service).
		WithResourceResolver(resourceResolver).
		WithMediaService(mediaService).
		WithWorkspaceService(workspaceService).
		WithBrowserProvider(browserProvider).
		WithRuntimeProfile(runtimeProfile).
		WithPendingInvocationManager(pendingInvocationManager).
		WithPendingTaskManager(pendingTaskManager).
		WithMeshHub(meshHub).
		WithMCPRepository(mcpRepository).
		WithMCPRuntimeConnectPort(mcpAcquisitionRuntime).
		WithBackgroundBootstrapFunc(func() (backgroundremoval.Registry, error) {
			// The kernel builder owns canonical provider registration. Returning an
			// empty registry here avoids a second local-provider registration while
			// still allowing the server to inject the shared registry instance.
			return backgroundremoval.NewRegistry(), nil
		})

	if bootstrap != nil {
		kernelBuilder.WithRuntimeHost(bootstrap.RuntimeHost())
		kernelBuilder = applyAndroidLinuxProvider(kernelBuilder, bootstrap.RuntimeHost())
		kernelBuilder = applyIOSNativeProvider(kernelBuilder, bootstrap.IOSNativeProvider())
		kernelBuilder, err = applyAndroidNativeProvider(kernelBuilder, bootstrap, imageIntelligence, resourceResolver, config.AppCfg.Storage.DataDir)
		if err != nil {
			return nil, fmt.Errorf("initialize android native provider: %w", err)
		}
	}

	kernelBuilder.WithMCPAcquisitionPersistence(mcpAcquisitionPersistence)
	kernelBuilder.WithMCPExistingConnector(&mcpExistingConnector{repository: mcpRepository, runtime: func() *mcpservice.Runtime { return mcpRuntime }})
	releaseSigningKeys, releaseKeyErr := kernel.LoadReleaseSigningKeysFromEnv()
	if releaseKeyErr != nil {
		return nil, fmt.Errorf("load release signing keys: %w", releaseKeyErr)
	}
	kernelBuilder.WithReleaseSigningKeys(releaseSigningKeys).WithReleasePersistencePath(filepath.Join(kernelRoot, "releases.json"))
	kernelContainer, err := kernelBuilder.Build(context.Background())
	if err != nil {
		log.Error("failed to initialize kernel container:", err)
		panic("failed to initialize kernel container")
	}
	if kernelContainer.Workspace != nil {
		kernelContainer.Workspace.SetGitHandler(workspaceGitHandler)
	}
	kernelContainer.ChannelSandbox = newChannelSandboxPolicySource(channelsandbox.NewService(ctx.DB, channelSandboxDataDir()))
	kernelChatAppender.resourceLinks = kernelContainer.ResourceLinks
	extensionRuntime.Kernel.SetContainer(kernelContainer)
	bundledPluginsDir := strings.TrimSpace(os.Getenv("AMITIA_BUNDLED_PLUGINS_DIR"))
	if bundledPluginsDir == "" && config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		bundledPluginsDir = filepath.Join(config.AppCfg.Storage.DataDir, "bundled-plugins")
		if _, statErr := os.Stat(bundledPluginsDir); errors.Is(statErr, os.ErrNotExist) {
			if runtimeRoot := strings.TrimSpace(os.Getenv("AMITIA_RUNTIME_ROOT")); runtimeRoot != "" {
				bundledPluginsDir = filepath.Join(runtimeRoot, "bundled-plugins")
			}
		}
	}
	bundledPluginIssues, err := kernel.ProvisionBundledPlugins(context.Background(), extensionRuntime.Kernel, bundledPluginsDir, spaceidentity.DefaultSpaceID())
	if err != nil {
		return nil, fmt.Errorf("provision bundled plugins: %w", err)
	}
	for _, issue := range bundledPluginIssues {
		log.Warn("bundled plugin skipped: ", issue.Path, ": ", issue.Error)
	}
	wireConversationEventDurableStore(kernelContainer.EventService)
	mcpRuntime, mcpRuntimeErr = mcpservice.NewRuntime(
		ctx.DB,
		mcpRepository,
		canonicalStdioRegistry,
		canonicalRemoteRegistry,
		commandResolver,
		kernelContainer.ToolFacade,
		chatSvc,
		mcpDataDirectory(ctx),
		runtimeProfile,
		mcpAcquisitionPersistence.secrets,
	)
	if mcpRuntimeErr != nil {
		return nil, fmt.Errorf("initialize MCP runtime: %w", mcpRuntimeErr)
	}
	kernelContainer.MCPBindings = mcpRuntime
	agentAdminController.SetMCPConnections(mcpRuntime.Connections)
	if kernelContainer.WorkflowExecutor != nil {
		if _, err := kernelContainer.WorkflowExecutor.ReapStuck(context.Background(), 90*time.Second, 24*time.Hour, 100); err != nil {
			log.Warn("workflow stuck-run reaper warning: ", err)
		}
		reaperCtx := context.Background()
		if ctx != nil && ctx.Context != nil {
			reaperCtx = ctx.Context
		}
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-reaperCtx.Done():
					return
				case <-ticker.C:
					if _, err := kernelContainer.WorkflowExecutor.ReapStuck(reaperCtx, 90*time.Second, 24*time.Hour, 100); err != nil {
						log.Warn("workflow stuck-run reaper warning: ", err)
					}
				}
			}
		}()
	}
	if kernelContainer.WorkflowExecRepo != nil {
		if _, err := kernelContainer.WorkflowExecRepo.CollectGarbageDefault(context.Background(), time.Now().UTC()); err != nil {
			log.Warn("workflow retention/gc warning: ", err)
		}
		gcCtx := context.Background()
		if ctx != nil && ctx.Context != nil {
			gcCtx = ctx.Context
		}
		go func() {
			ticker := time.NewTicker(6 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-gcCtx.Done():
					return
				case now := <-ticker.C:
					if _, err := kernelContainer.WorkflowExecRepo.CollectGarbageDefault(gcCtx, now.UTC()); err != nil {
						log.Warn("workflow retention/gc warning: ", err)
					}
				}
			}
		}()
	}
	if kernelContainer.GameHost != nil {
		if err := kernelContainer.GameHost.Start(context.Background()); err != nil {
			log.Error("gamehost start failed: ", err)
			panic("failed to start gamehost")
		}
		if err := kernelContainer.ReconcileProviderRuntimeState(context.Background(), capability.RuntimeTypeGameHost); err != nil {
			log.Error("gamehost provider reconciliation failed: ", err)
			panic("failed to reconcile gamehost providers")
		}
	}
	artifactMaintenance, err := kernel.NewPackageArtifactMaintenanceForStore(kernelContainer.PackageRepository, kernelContainer.PackageArtifactStore, kernel.DefaultPackageArtifactMaintenanceConfig())
	if err != nil {
		log.Error("failed to initialize package artifact maintenance: ", err)
		panic("failed to initialize package artifact maintenance")
	}
	kernelContainer.ArtifactMaintenance = artifactMaintenance
	toolFacade := kernelContainer.ToolFacade
	if toolFacade == nil {
		panic("kernel container did not construct ToolFacade")
	}
	if agentSkills := kernelContainer.AgentSkillRuntime; agentSkills != nil {
		toolFacade.SetSkillResourceHandler(agentSkills)
	}
	if kernelContainer.AgentSkillRuntime != nil && bootstrap != nil {
		if host := bootstrap.RuntimeHost(); host != nil {
			nodeEnvResolver := bootstrap.NodeEnvironmentResolver()
			interpResolver, interpErr := skill.NewScriptInterpreterResolver(skill.InterpreterResolveContext{
				NodeResolver:    nodeEnvResolver,
				CommandResolver: commandResolver,
			})
			if interpErr == nil {
				scriptRuntime := skill.NewScriptRuntime(skill.ScriptRuntimeDeps{
					InterpreterResolver: interpResolver,
					ProcessSupervisor:   host.Processes(),
				})
				kernelContainer.AgentSkillRuntime.SetScriptRuntime(scriptRuntime)
				toolFacade.SetRunSkillScriptHandler(kernelContainer.AgentSkillRuntime)
			} else {
				log.Warn("failed to create skill script interpreter resolver: ", interpErr)
			}
		}
	}
	extensionContextProvider := newKernelExtensionContextProvider(toolFacade)
	if setter, ok := interface{}(chatSvc).(interface {
		SetExtensionContextProvider(extensioncontext.Provider)
	}); ok {
		setter.SetExtensionContextProvider(extensionContextProvider)
	}
	actionMaterializer := interaction.NewActionMaterializer(toolFacade)
	actionDispatcher := interaction.NewActionDispatcher(toolFacade)
	observationBuilder := interaction.NewObservationBuilder()
	chatSvc.SetActionMaterializer(&actionMaterializer)
	chatSvc.SetActionDispatcher(actionDispatcher)
	chatSvc.SetObservationBuilder(observationBuilder)
	goalRegistry := decision.NewGoalRegistry()
	goalProgressService := interaction.NewGoalProgressService(goalRegistry)
	continuationService := interaction.NewContinuationService(goalRegistry)
	chatSvc.SetGoalProgressService(goalProgressService)
	chatSvc.SetContinuationService(continuationService)
	if kernelContainer.DevConsoleService != nil {
		kernelContainer.DevConsoleService.SetToolFacadeProvider(toolFacade.Counters())
	}
	if kernelContainer.HookService != nil {
		toolFacade.SetHookService(kernelContainer.HookService)
		chatSvc.SetHookInvoker(chat.NewHookAdapter(kernelContainer.HookService))
	}
	parallelTurns := 16
	if config.AppCfg.Chat.AgentMaxParallelTurns > 0 {
		parallelTurns = config.AppCfg.Chat.AgentMaxParallelTurns
	}
	tracker := interaction.NewSQLiteInteractionTracker(ctx.DB)
	if err := tracker.InitSchema(); err != nil {
		log.Error("failed to init interaction tracker schema:", err)
		panic("failed to init interaction tracker schema")
	}
	newOutboxStore := newoutbox.NewSQLiteOutboxStore(ctx.DB, newoutbox.DefaultOutboxStoreConfig())
	if err := ctx.DB.AutoMigrate(&newoutbox.OutboxRecordModel{}, &newoutbox.DeadLetterRecordModel{}); err != nil {
		log.Error("failed to init outbox store schema:", err)
		panic("failed to init outbox store schema")
	}
	runtimeQueue := queue.NewSQLiteRuntimeQueueStore(ctx.DB)
	deliveryStore := delivery.NewSQLiteDeliveryStore(ctx.DB)
	if kernelContainer.ChannelResolver == nil {
		log.Error("kernel capability channel resolver is not configured")
		panic("kernel capability channel resolver is not configured")
	}
	deliveryWorker := delivery.NewWorker(deliveryStore, kernelContainer.ChannelResolver, delivery.DefaultWorkerConfig())
	deliveryAdapter := &chatDeliveryAdapter{store: deliveryStore}
	chatSvc.SetDeliveryStore(deliveryAdapter)
	if err := runtimeQueue.InitSchema(); err != nil {
		log.Error("failed to init runtime queue schema:", err)
		panic("failed to init runtime queue schema")
	}

	dispatchedPublisher := newoutbox.NewDispatchedPublisher(newoutbox.LogOnlyPublisher())

	newOutboxWorker := newoutbox.NewWorker(newOutboxStore, dispatchedPublisher, newoutbox.DefaultWorkerConfig())

	interactionPublisher := &noopPublisher{}
	dispatchedPublisher.Register("interaction.completed", interactionPublisher)
	dispatchedPublisher.Register("interaction.state_changed", interactionPublisher)
	dispatchedPublisher.Register("interaction.runtime_assembled", interactionPublisher)

	reflectionMemoryAdapter := &reflectionMemoryServiceAdapter{}
	reflectionPublisher := interaction.NewReflectionMemoryPublisher(reflectionMemoryAdapter, nil)
	dispatchedPublisher.Register(interaction.ReflectionCandidateApprovedEventType, reflectionPublisher)
	dispatchedPublisher.Register(interaction.ReflectionMemoryAbstractionEventType, reflectionPublisher)
	orch := interaction.NewRuntimeContextService(tracker, parallelTurns)
	if temporalSvc.FeatureFlags().RelationshipTimeEnabled {
	}
	runtimeRegistry := newRuntimeContextLoaderRegistry(ctx, charRepo, extensionContextProvider, memoryConsumers.Beliefs, temporalSvc)
	runtimePipeline := interaction.NewRuntimePipeline(runtimeRegistry, interaction.NewPathClassifier(), interaction.NewTokenBudgetManager(2400))
	runtimePipeline.SetPersonalityCompiler(personality.NewCompiler(personality.DefaultCompilerConfig()))
	safetyRepository := safety.NewRepository(ctx.DB)
	runtimePipeline.SetSafetyPolicyReader(safetyRepository)
	runtimePipeline.SetSafetyIncidentRecorder(safetyRepository)
	runtimePipeline.SetBeliefResolver(belief.ResolveBelief)
	runtimePipeline.SetAppraisalEngine(appraisal.NewEngine(appraisal.DefaultAppraisalConfig()))
	runtimePipeline.SetBudgetController(budget.NewBudgetController(0.5))
	runtimePipeline.SetGoalRegistry(goalRegistry)
	runtimePipeline.SetDecisionLayer(decision.DefaultCandidateRegistry(), decision.DefaultArbitrationLayer())
	orch.SetRuntimePipeline(runtimePipeline)

	reflectionOutboxAdapter := &reflectionOutboxServiceAdapter{store: newOutboxStore}
	reflectionRunConfig := mindruntime.DefaultReflectionRunConfig()
	reflectionRunConfig.EnableImprovementProposals = true
	reflectionService := interaction.NewReflectionService(
		interaction.WithReflectionTriggerConfig(mindruntime.DefaultReflectionTriggerConfig()),
		interaction.WithReflectionRunConfig(reflectionRunConfig),
		interaction.WithReflectionApprovalConfig(mindruntime.DefaultReflectionApprovalConfig()),
		interaction.WithReflectionSupervisorConfig(mindruntime.DefaultSupervisorConfig()),
		interaction.WithReflectionOutbox(reflectionOutboxAdapter),
		interaction.WithReflectionEvidenceReader(interaction.NewTaskExperienceEvidenceReader(&trackerTaskExperienceSource{tracker: tracker})),
	)
	chatSvc.SetReflectionProcessor(reflectionService)
	if err := migration.ValidateModels(ctx.DB, &RSICampaignRecord{}, &RSIMetaStateRecord{}, &interaction.EvolutionGoalRecord{}, &interaction.EvolutionCandidateRecord{}, &interaction.EvolutionTrialRecord{}, &interaction.EvolutionSearchTraceRecord{}); err != nil {
		return nil, fmt.Errorf("initialize rsi database schema: %w", err)
	}
	evolutionStore := interaction.NewEvolutionStore()
	evolutionWorkspace, err := interaction.NewPersistentEvolutionBuildWorkspace(ctx.DB)
	if err != nil {
		return nil, fmt.Errorf("initialize rsi artifact workspace: %w", err)
	}
	championTable := promotionlifecycle.NewChampionTable()
	breakerTable := promotionlifecycle.NewBreakerTable()
	mutationJournal := chat.NewMutationJournal()
	settingsCatalog := coresystem.NewSettingsCatalog()
	rsiRuntime := newRSIOrchestrator(ctx.DB, reflectionService, evolutionStore, evolutionWorkspace, championTable, breakerTable, mutationJournal, nil, workspaceService, kernelContainer)
	rsiRuntime.SetSettingsCatalog(settingsCatalog)
	if rsiRuntime.initializationError != nil {
		return nil, fmt.Errorf("initialize rsi orchestrator: %w", rsiRuntime.initializationError)
	}
	if err := rsiRuntime.WireRuntimeConsumers(); err != nil {
		return nil, fmt.Errorf("wire rsi setting consumers: %w", err)
	}
	var rsiNodeBin string
	if nodeResolver != nil {
		if env, resolveErr := nodeResolver.Resolve(context.Background()); resolveErr == nil {
			rsiNodeBin = env.NodeBinary
		}
	}
	if err := rsiRuntime.WireProductionEvaluatorWithDeps(knowledgeSvc, rsiNodeBin); err != nil {
		return nil, fmt.Errorf("wire rsi production evaluator: %w", err)
	}
	// 知识检索与 RSI 共享同一个 StrategyCandidateLoader：晋升绑定写入的 active
	// 策略立即成为知识检索稳定快照来源，不再各自持有互不相干的 loader。
	knowledgeSvc.SetKnowledgeSearchStrategySource(rsiRuntime.StrategyLoader())
	// context.prompt 与知识检索共用同一权威 StrategyCandidateLoader：晋升绑定
	// 写入的 active 专属策略立即成为生产 prompt 组装的预算来源。消费者探针在
	// 下方真实 chat 服务装配处注册，未注册前 loader 对专属目标 fail-closed。
	if setter, ok := interface{}(chatSvc).(interface {
		SetPromptAssemblyPolicySource(interaction.PromptAssemblyPolicySource)
	}); ok {
		setter.SetPromptAssemblyPolicySource(rsiRuntime.StrategyLoader())
	}
	rsiRuntime.SetStrategyConsumerVerifier(rsiStrategyConsumerVerifier{o: rsiRuntime})
	rsiRuntime.SetResearchGateway(newModelGatewayAdapter(chatSvc))
	rsiRuntime.SetReflectionSubmitter(reflectionMemoryAdapter.SubmitReflectionCandidate)
	reflectionService.SetImprovementProposalEnqueuer(&reflectionOpportunityBridge{runner: rsiRuntime.CampaignRunner()})

	defaultCharProvider := &defaultCharacterProvider{repo: charRepo}
	resolver := interaction.NewScopeResolverWithDefaultChar(interaction.NewConversationScopeBindingLookup(ctx.DB), defaultCharProvider)
	accessPolicy := agentpermission.NewService(ctx.DB)
	attentionService := attention.NewService(ctx.DB)
	if kernelContainer != nil && kernelContainer.ApprovalBroker != nil {
		kernelContainer.ApprovalBroker.AddObservers(func(request kernelexecution.ApprovalRequest) error {
			payload, err := json.Marshal(map[string]any{"toolName": request.ToolName, "riskLevel": request.RiskLevel, "conversationId": request.ConversationID})
			if err != nil {
				return err
			}
			_, err = attentionService.Check(context.Background(), attention.CheckInput{
				SpaceID: request.SpaceID, ConversationID: request.ConversationID,
				SourceKind: "approval", SourceID: request.ID, EventKind: "confirmation",
				IdempotencyKey: "approval:" + request.ID, PayloadJSON: string(payload),
			})
			return err
		}, nil)
	}
	entry := interaction.NewUnifiedEntry(orch, resolver, temporal.SystemClock{})
	entry.SetAccessService(accessPolicy)
	if kernelContainer != nil && kernelContainer.GameHost != nil {
		kernelContainer.GameHost.SetAgentWakeupPort(&gameHostAgentWakeupAdapter{entry: entry, defaultCharacterProvider: defaultCharProvider})
	}
	if kernelContainer != nil && kernelContainer.ExecutionService != nil {
		entry.SetExecutionService(kernelContainer.ExecutionService)
	}
	reconciliationEngine := mindruntime.NewReconciliationEngine(mindruntime.DefaultReconciliationConfig())
	if kernelContainer != nil && kernelContainer.RuntimeObservability != nil {
		kernelContainer.RuntimeObservability.SetDB(ctx.DB)
		kernelContainer.RuntimeObservability.SetReconciliation(reconciliationEngine)
	}
	if err := mindruntime.RegisterRuntimeReconciliationCheckers(reconciliationEngine, ctx.DB); err != nil {
		log.Warn("reconciliation checkers registration warning: ", err)
	}
	pipelineMgr := pipelinecheckpoint.New(ctx.DB)
	goalReader := interaction.NewGoalRecoveryReaderAdapter(goalRegistry)
	taskReader := interaction.NewTaskRecoveryReaderAdapter(kernelContainer.TaskRuntimeService)
	wfReader := interaction.NewWorkflowRecoveryReaderAdapter(kernelContainer.WorkflowExecutor)
	invReader := interaction.NewInvocationRecoveryReaderAdapter(kernelContainer.ObservabilityStore)
	pipeReader := interaction.NewPipelineRecoveryReaderAdapter(pipelineMgr)
	recoveryValidator := interaction.NewRecoveryDescriptorValidator(goalReader, taskReader, wfReader, invReader, pipeReader)
	recoveryBuilder := interaction.NewRecoveryDescriptorBuilder(goalReader, taskReader, wfReader, invReader, pipeReader)
	recoveryDescriptor := interaction.NewRecoveryDescriptorService(tracker, recoveryBuilder, recoveryValidator)
	pauseResumeService := interaction.NewPauseResumeService(tracker)
	backgroundTaskCoordinator := interaction.NewBackgroundTaskCoordinator(tracker, recoveryDescriptor, kernelContainer.TaskRuntimeService)
	_ = backgroundTaskCoordinator
	_ = pauseResumeService
	ownedWorkerPort := &ownedWorkerEnginePort{}
	codingAllocator := &codingWorkerWorktreeAllocator{git: workspaceGitHandler, localDeviceID: kernelRuntimeIdentity.DeviceID.String()}
	ownedWorkerRunner := newOwnedMultiAgentWorkerRunner(ownedWorkerPort, tracker)
	ownedWorkerRunner.agentRuns = agentRunService
	ownedWorkerRunner.usageStore = usageStore
	multiAgentCoordinator := interaction.NewMultiAgentCoordinator(tracker, goalRegistry, recoveryDescriptor, interaction.NewCodingWorktreeWorkerRunner(ownedWorkerRunner, codingAllocator), pauseResumeService, interaction.DefaultMultiAgentPolicy())
	nativeMultiAgent := &chatMultiAgentRuntime{coordinator: multiAgentCoordinator, tracker: tracker, goals: goalRegistry, agentRuns: agentRunService}
	codingReviewer := &codingWorktreeReviewerService{git: workspaceGitHandler, localDeviceID: kernelRuntimeIdentity.DeviceID.String()}
	nativeMultiAgent.worktreeReviewer = codingReviewer
	nativeMultiAgent.terminalReader = newCodingTaskTerminalReader()
	registerAgentReconciliation(reconciliationEngine, goalRegistry, kernelContainer, recoveryDescriptor)
	voiceEntry := interaction.NewVoiceEntry(entry)
	if err := deliveryStore.InitSchema(); err != nil {
		log.Error("failed to init delivery store schema:", err)
		panic("failed to init delivery store schema")
	}
	mcpDuplicateStore := mcp.NewDuplicateStore(ctx.DB)
	kernelContainer.MCPDuplicateProvider = &mcpDuplicateMetricAdapter{store: mcpDuplicateStore}
	canonicalMCPCaller := NewCanonicalMCPCaller(canonicalStdioRegistry, canonicalRemoteRegistry)
	kernelContainer.WireMCPAdapter(makeKernelMCPCaller(canonicalMCPCaller), makeKernelMCPHealth(canonicalMCPCaller), nil)
	desktopPetDataDir := mcpDataDirectory(ctx)

	installationRepo := installation.NewRepository(ctx.DB, ctx)
	installationRepoV2, ok := installationRepo.(installation.RepositoryV2)
	if !ok {
		return nil, errors.New("desktop pet installation repository does not implement RepositoryV2")
	}
	var installationCoordinator coordinator.InstallationCoordinator

	runtimeConfig := runtime.DefaultRuntimeConfig()
	runtimeConfig.Enabled = config.AppCfg.DesktopPetRuntime.Enabled && policy.DesktopPet
	runtimeConfig.LoopbackOnly = config.AppCfg.DesktopPetRuntime.LoopbackOnly
	runtimeConfig.HeartbeatIntervalMs = config.AppCfg.DesktopPetRuntime.HeartbeatIntervalMs
	runtimeConfig.HeartbeatTimeoutMs = config.AppCfg.DesktopPetRuntime.HeartbeatTimeoutMs
	runtimeConfig.MaxMessageBytes = config.AppCfg.DesktopPetRuntime.MaxMessageBytes
	runtimeConfig.RegisterTimeoutSec = config.AppCfg.DesktopPetRuntime.RegisterTimeoutSec
	runtimeConfig.SendQueueSize = config.AppCfg.DesktopPetRuntime.SendQueueSize
	runtimeConfig.CommandTimeoutSec = config.AppCfg.DesktopPetRuntime.CommandTimeoutSec
	runtimeConfig.MaxRetryAttempts = config.AppCfg.DesktopPetRuntime.MaxRetryAttempts
	runtimeConfig.RetryBaseDelayMs = config.AppCfg.DesktopPetRuntime.RetryBaseDelayMs
	runtimeConfig.RetryMaxDelayMs = config.AppCfg.DesktopPetRuntime.RetryMaxDelayMs
	runtimeConfig.CommandRetentionHours = config.AppCfg.DesktopPetRuntime.CommandRetentionHours

	if policy.DesktopPet && kernelContainer.DeviceRuntimeSessions == nil {
		return nil, errors.New("desktop pet runtime requires kernel DeviceRuntimeSessions authority")
	}
	runtimeV1Facade := runtimev1.NewRuntimeFacadeWithDeviceRuntime(ctx.DB, &runtimev1.FacadeConfig{
		Enabled:            runtimeConfig.Enabled,
		Path:               runtimeConfig.Path,
		LoopbackOnly:       runtimeConfig.LoopbackOnly,
		HeartbeatInterval:  time.Duration(runtimeConfig.HeartbeatIntervalMs) * time.Millisecond,
		HeartbeatTimeout:   time.Duration(runtimeConfig.HeartbeatTimeoutMs) * time.Millisecond,
		RegisterTimeout:    time.Duration(runtimeConfig.RegisterTimeoutSec) * time.Second,
		MaxMessageBytes:    int64(runtimeConfig.MaxMessageBytes),
		SendQueueSize:      runtimeConfig.SendQueueSize,
		CommandTimeoutSec:  int64(runtimeConfig.CommandTimeoutSec),
		CommandRetentionHr: int64(runtimeConfig.CommandRetentionHours),
	}, kernelContainer.DeviceRuntimeSessions)

	runtimeSinkHolder := &runtimeEventSinkHolder{}
	runtimeOutboxSink := runtime.NewOutboxRuntimeEventSink(
		runtime.NewActualStateEventOutbox(runtimeV1Facade.StateService().AppendDomainEvent),
	)
	runtimeSinkHolder.Set(runtimeOutboxSink)

	runtimeNotifier := runtimev1.NewRuntimeNotifier(runtimeV1Facade.StateService(), runtimeV1Facade.Events())
	_ = runtimeNotifier

	releaseRepo := releaserepo.NewSQLiteRepository(ctx.DB)
	releaseStoragePort := releasestorage.NewFileSystemStorage(desktopPetDataDir)

	if err := releaseStoragePort.Validate(); err != nil {
		return nil, fmt.Errorf("initialize release storage: %w", err)
	}

	releaseEventPublisher := release.NewReleaseEventPublisher(releaseRepo)
	releaseEventOutboxDispatcher := releaseworker.NewEventOutboxDispatcher(
		releaseRepo,
		newDesktopPetReleaseEventSink(kernelContainer.EventService),
	)
	newReleaseService := release.NewReleaseService(releaseRepo, releaseStoragePort, releaseEventPublisher)

	pathRegistry := desktoppetsecurity.NewPathRootRegistry()
	if err := desktoppetsecurity.EnsureAllRequiredRoots(pathRegistry, config.AppCfg.Storage.DataDir); err != nil {
		return nil, fmt.Errorf("initialize required storage roots: %w", err)
	}
	importStagingRepo := desktoppetsecurity.NewImportStagingRepository(ctx.DB)

	coordRepo := installation.NewCoordinatorRepoAdapter(installationRepoV2)
	coordValidator := &coordinatorReleaseValidator{releases: releaseRepo}
	coordStager := installation.NewReleaseStager(ctx.DB, pathRegistry)
	coordPublisher := &coordinatorRuntimePublisher{facade: runtimeV1Facade, installations: coordRepo}
	desiredOutboxWorker := installation.NewDesiredStateOutboxWorker(installationRepoV2, coordPublisher)
	projectionService := installationprojection.NewService(ctx.DB)
	coordProjection := installationprojection.NewCoordinatorAdapter(projectionService)
	projectionBridge := installationprojection.NewProjectionBridge(ctx.DB, projectionService)
	installationCoordinator, err = coordinator.NewCoordinator(coordRepo, coordValidator, coordStager, coordPublisher, coordProjection)
	if err != nil {
		return nil, fmt.Errorf("initialize installation coordinator: %w", err)
	}
	petPackageImporter := importer.NewPackageImporterWithJournal(
		releaseRepo,
		releaseStoragePort,
		importer.NewDefaultPackageValidator(pathRegistry, importStagingRepo),
		pathRegistry,
		importStagingRepo,
		releasebuild.NewPublishJournalManager(releaseRepo),
	)
	petxReleaseBridge := newPetxAssetReleaseBridge(
		kernelContainer.InstallationRepository,
		installationRepo,
		releaseRepo,
		releaseStoragePort,
		installationCoordinator,
		string(kernelRuntimeIdentity.SpaceID),
		kernelRuntimeIdentity.DeviceID.String(),
	)
	petxInstallationCleanupCapability := newPetxInstallationCleanup(
		installationRepo,
		releaseRepo,
		installationCoordinator,
		string(kernelRuntimeIdentity.SpaceID),
	)
	petCapabilities := desktoppetintegration.NewProductionCapabilities(desktoppetintegration.ProductionCapabilitiesOptions{
		InstallationRepo:    installationRepo,
		ReleaseService:      petxReleaseBridge,
		RuntimeFacade:       desktoppetintegration.NewExistingActionCorrelationPort(),
		RuntimePort:         desktoppetintegration.NewExistingRuntimeCorrelationPort(),
		FloatingWindow:      desktoppetintegration.NewExistingWindowCorrelationPort(),
		InstallationCleanup: petxInstallationCleanupCapability,
	})
	petBoundary, err := petpluginboundary.NewProductionBoundary(
		petpluginboundary.NewContainerSource(kernelContainer.ContributionRepository, kernelContainer.InstallationRepository),
		petCapabilities,
	)
	if err != nil {
		return nil, fmt.Errorf("initialize desktop pet plugin boundary: %w", err)
	}
	kernelContainer.DesktopPetPluginBoundary = petBoundary
	if err := extensionRuntime.Kernel.RecoverPackageOperations(context.Background()); err != nil {
		log.Error("package operation recovery failed: ", err)
		log.Warn("Core continuing with package operations quarantined for recovery")
	}
	kernelRecoveryErr := kernelContainer.Recover(context.Background())

	recoveryRepo := installationrecovery.NewInstallRepoAdapter(ctx.DB)
	installationRecoveryWorker := installationrecovery.NewRecoveryWorker(recoveryRepo)
	stagingRecoveryPort := installationrecovery.NewProductionStagingRepo(ctx.DB, coordStager, pathRegistry)
	dbRecoveryPort := installationrecovery.NewProductionDBRepo(ctx.DB, installationRepoV2)
	runtimeRecoveryPort := installationrecovery.NewProductionRuntimeRepo(ctx.DB, runtimeV1Facade)
	runtimeFinalizer := installationrecovery.NewProductionRuntimeFinalizer(ctx.DB, installationRepoV2, pathRegistry)
	stagingRecovery := installationrecovery.NewStagingRecovery(installationRecoveryWorker, recoveryRepo, stagingRecoveryPort)
	dbRecovery := installationrecovery.NewDBRecovery(installationRecoveryWorker, recoveryRepo, dbRecoveryPort)
	runtimeRecovery := installationrecovery.NewRuntimeRecovery(installationRecoveryWorker, recoveryRepo, runtimeRecoveryPort, runtimeFinalizer)
	switchRecovery := installationrecovery.NewSwitchRecovery(installationRecoveryWorker, recoveryRepo, installationrecovery.NewProductionSwitchRepo(runtimeRecoveryPort))
	installationRecoveryWorker.ConfigureRecoveries(stagingRecovery, dbRecovery, runtimeRecovery, switchRecovery, runtimeFinalizer)

	var desktopInstanceStore *security.DesktopInstanceStore
	if config.AppCfg.Security.Mode == "local_single_user" {
		desktopInstanceStore, err = security.NewDesktopInstanceStore(config.AppCfg.Storage.DataDir)
		if err != nil {
			return nil, fmt.Errorf("initialize desktop instance store: %w", err)
		}
	}

	ownershipGuard := desktoppetsecurity.NewSQLiteOwnershipGuard(ctx.DB)

	bootstrapTicketRepo := runtime.NewBootstrapTicketRepository(ctx.DB)

	v1BehaviorRuntimePort := wiring.NewV1RuntimeActionAdapter(runtimeV1Facade)
	v1ActivePetPort := wiring.NewV1ActivePetAdapter(installationRepo, runtimeV1Facade, desktopPetDataDir)
	runtimeStateOwners := make([]string, 0, 2)
	if behaviorSpace, behaviorSpaceErr := spaceidentity.Open(mcpDataDirectory(ctx)); behaviorSpaceErr == nil {
		runtimeStateOwners = append(runtimeStateOwners, behaviorSpace.SpaceID())
	}
	if behaviorIdentity, behaviorIdentityErr := devicemeshagent.NewIdentityStore(mcpDataDirectory(ctx)).Load(); behaviorIdentityErr == nil {
		runtimeStateOwners = append(runtimeStateOwners, behaviorIdentity.DeviceID.String())
	}
	var runtimeStateDB *sql.DB
	if kernelContainer != nil && kernelContainer.DeviceRegistry != nil {
		runtimeStateDB = kernelContainer.DeviceRegistry.Database()
	}

	behaviorAssembled, assembleErr := wiring.AssembleBehavior(wiring.AssemblyDeps{
		DB:                 ctx.DB,
		ActivePetPort:      v1ActivePetPort,
		RuntimeActionPort:  v1BehaviorRuntimePort,
		InstallRepo:        installationRepo,
		RuntimeStateDB:     runtimeStateDB,
		RuntimeStateOwners: runtimeStateOwners,
		DataDir:            desktopPetDataDir,
		ShadowMode:         false,
		RuntimeCmdOn:       true,
	})
	var behaviorSvc *behavior.BehaviorService
	if assembleErr != nil {
		log.Error("failed to assemble behavior engine: ", assembleErr)
	} else {
		behaviorSvc = behaviorAssembled.Service
	}

	var behaviorRuntimeSink *BehaviorRuntimeEventSink
	var runtimeDomainEventConsumer *runtimev1.OutboxConsumer
	if behaviorAssembled != nil && behaviorAssembled.Engine != nil {
		behaviorRuntimeSink = NewBehaviorRuntimeEventSink(installationRepo, behaviorAssembled.Engine)
		runtimeDomainEventConsumer = runtimev1.NewOutboxConsumer(ctx.DB, func(eventCtx context.Context, event runtimev1.DomainEventOutbox) error {
			domainEvent, err := runtime.DecodeV1OutboxEvent(event)
			if err != nil {
				return err
			}
			return behaviorRuntimeSink.OnRuntimeEvent(eventCtx, domainEvent)
		})
	}

	safeModeCtrl := readiness.NewSafeModeController()
	var readinessSvc *readiness.ReadinessService

	leaseManager := releasebuild.NewLeaseManager()
	journalManager := releasebuild.NewPublishJournalManager(releaseRepo)
	releaseRecoveryWorker := release.NewReleaseRecoveryWorker(releaseRepo, importStagingRepo, leaseManager, journalManager, releaseStoragePort, releaseEventPublisher)
	_ = releaseRecoveryWorker
	_ = newReleaseService
	_ = journalManager

	var adapterManager *adapters.AdapterManager
	var behaviorMeshPublisher *desktopPetBehaviorMeshPublisher
	if behaviorAssembled != nil && behaviorAssembled.Engine != nil {
		var behaviorPublisher behavior.BehaviorEventPublisher = adapters.NewEnginePublisher(behaviorAssembled.Engine)
		if runtimeProfile == runtimeprofile.ProfileCloudCore {
			behaviorMeshPublisher, err = newDesktopPetBehaviorMeshPublisher(ctx.DB)
			if err != nil {
				return nil, fmt.Errorf("initialize desktop pet behavior mesh: %w", err)
			}
			behaviorPublisher = behaviorMeshPublisher
		}
		adapterManager = adapters.NewAdapterManager(
			behaviorPublisher,
			adapters.AdapterManagerOptions{
				Clock: behavior.NewRealClock(),
			},
		)
		if behaviorSvc != nil {
			behaviorSvc.SetAdapterManager(adapterManager)
		}
	}

	artifactRuntime.SetEventPublisher(kernelContainer.EventService)
	chatSvc.SetArtifactResolver(&chatArtifactAdapter{resolver: artifactRuntime.Resolver})
	chatSvc.SetArtifactImporter(artifactRuntime.Service)
	chat.SetGlobalArtifactResolver(&chatArtifactAdapter{resolver: artifactRuntime.Resolver})

	syncApplier = syncpkg.NewBusinessApplier(ctx.DB)
	syncService = syncpkg.NewService(ctx.DB, syncApplier)

	var notificationRuntime *notificationruntime.Runtime
	if !runtimeProfile.IsDeviceAgent() {
		var notificationBridge nativebridge.Bridge
		preferNativeNotification := false
		if runtimeProfile == runtimeprofile.ProfileLocal && bootstrap != nil {
			if bridge := bootstrap.IOSNativeBridge(); bridge != nil {
				notificationBridge = bridge
			} else if bridge := bootstrap.AndroidNativeBridge(); bridge != nil {
				notificationBridge = bridge
			}
			preferNativeNotification = notificationBridge != nil
		}
		notificationRuntime = notificationruntime.NewRuntime(ctx.DB, notificationBridge, preferNativeNotification)
		if notificationRuntime.Repository() == nil {
			return nil, fmt.Errorf("initialize notification runtime: repository unavailable")
		}
		if schemaErr := notificationRuntime.Repository().InitSchema(); schemaErr != nil {
			return nil, fmt.Errorf("initialize notification runtime schema: %w", schemaErr)
		}
		notificationRuntime.RegisterManager(business.RuntimeManager())
		notificationContext := context.Background()
		if ctx != nil && ctx.Context != nil {
			notificationContext = ctx.Context
		}
		notificationRuntime.Start(notificationContext)
	}

	var desktopPetOwnerMapper *desktopPetOwnerMapper
	if runtimeProfile.IsDeviceAgent() {
		desktopPetOwnerMapper, err = newDesktopPetOwnerMapper(ctx.DB)
		if err != nil {
			return nil, fmt.Errorf("initialize desktop pet owner mapper: %w", err)
		}
	}
	agentPlatformService, err := agentplatform.NewService(ctx.DB, agentplatform.ServiceConfig{
		DataDir: config.AppCfg.Storage.DataDir,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize agent platform: %w", err)
	}
	if err := agentPlatformService.ReconcileRoleAgents(context.Background()); err != nil {
		return nil, fmt.Errorf("reconcile role agents: %w", err)
	}
	usageStore.SetFinishObserver(func(current context.Context, usage mindruntime.ModelUsageRecord) error {
		return agentPlatformService.RecordModelUsageActivity(current, usage.SpaceID, agentplatform.ModelUsageActivityInput{
			UsageID: usage.ID, CharacterID: usage.RoleID, Model: usage.Model, Provider: usage.Provider,
			Status: usage.Status, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
			TotalTokens: usage.TotalTokens, UsageReported: usage.UsageReported,
			ReservedTokens: usage.ReservedTokens, InputRate: usage.BudgetInputRate,
			OutputRate: usage.BudgetOutputRate, ReservedCost: usage.ReservedCostMicroUSD,
		})
	})

	services := &AppServices{
		RuntimeProfile:               runtimeProfile,
		RuntimePolicy:                policy,
		Graph:                        graphSvc,
		ChatDeliveryAdapter:          deliveryAdapter,
		MemoryConsumers:              memoryConsumers,
		Knowledge:                    knowledgeSvc,
		Vision:                       visionSvc,
		ImageGen:                     imagegenSvc,
		ImageProviders:               providerRegistry,
		ImageIntelligence:            imageIntelligence,
		Chat:                         chatSvc,
		UnifiedEntry:                 entry,
		ChatRuntime:                  orch,
		RuntimeQueue:                 runtimeQueue,
		NewOutbox:                    newOutboxStore,
		DeliveryStore:                deliveryStore,
		DeliveryWorker:               deliveryWorker,
		OutboxWorker:                 newOutboxWorker,
		InstallationCoordinator:      installationCoordinator,
		InstallationRepo:             installationRepoV2,
		InstallationRecoveryWorker:   installationRecoveryWorker,
		InstallationProjectionBridge: projectionBridge,
		InstallationDesiredOutbox:    desiredOutboxWorker,
		NewReleaseService:            newReleaseService,
		ReleaseRecoveryWorker:        releaseRecoveryWorker,
		ReleaseEventPublisher:        releaseEventPublisher,
		ReleaseEventOutboxDispatcher: releaseEventOutboxDispatcher,
		DesktopPetRuntimeV1:          runtimeV1Facade,
		BehaviorService:              behaviorSvc,
		AdapterManager:               adapterManager,
		DesktopPetBehaviorMesh:       behaviorMeshPublisher,
		DesktopPetOwnerMapper:        desktopPetOwnerMapper,
		Reconciliation:               reconciliationEngine,
		VoiceEntry:                   voiceEntry,
		Extension:                    extensionRuntime,
		KernelContainer:              kernelContainer,
		Temporal:                     temporalSvc,
		RelTimeCoordinator:           relTimeCoordinator,
		ModelUsage:                   usageStore,
		OwnershipGuard:               ownershipGuard,
		PathRegistry:                 pathRegistry,
		ImportStagingRepo:            importStagingRepo,
		PackageImporter:              petPackageImporter,
		Readiness:                    readinessSvc,
		SafeMode:                     safeModeCtrl,
		CanonicalStdioFactory:        canonicalStdioFactory,
		CanonicalStdioRegistry:       canonicalStdioRegistry,
		CanonicalRemoteRegistry:      canonicalRemoteRegistry,
		CanonicalStdioCaller:         NewCanonicalStdioCaller(canonicalStdioRegistry),
		MCPRuntime:                   mcpRuntime,
		DesktopInstanceStore:         desktopInstanceStore,
		RuntimeDomainEventConsumer:   runtimeDomainEventConsumer,
		RecoveryDescriptor:           recoveryDescriptor,
		PauseResumeService:           pauseResumeService,
		BackgroundTaskCoordinator:    backgroundTaskCoordinator,
		MultiAgentCoordinator:        multiAgentCoordinator,
		WorkbenchTaskTracker:         tracker,
		Browser:                      browserProvider,
		MediaService:                 mediaService,
		WorkspaceRegistry:            workspaceRegistry,
		WorkspaceService:             workspaceService,
		WorkspaceGitHandler:          workspaceGitHandler,
		Artifact:                     artifactRuntime,
		Sync:                         syncService,
		DB:                           ctx.DB,
		NativeBridgeRelay:            newNativeBridgeRelay(),
		NotificationRuntime:          notificationRuntime,
		AccessPolicy:                 accessPolicy,
		Attention:                    attentionService,
		AgentPlatform:                agentPlatformService,
		AgentRuns:                    agentRunService,
		ReflectionService:            reflectionService,
		EvolutionStore:               evolutionStore,
		EvolutionWorkspace:           evolutionWorkspace,
		ChampionTable:                championTable,
		BreakerTable:                 breakerTable,
		MutationJournal:              mutationJournal,
		RSIRuntime:                   rsiRuntime,
		SettingsCatalog:              settingsCatalog,
		GameMode:                     gameModeService,
	}
	if services.AgentPlatform != nil && services.KernelContainer != nil {
		runtimeBridge := newAgentPlatformRuntimeBridge(services.AgentPlatform, services.WorkspaceService, services.UnifiedEntry, services.KernelContainer.ApprovalBroker)
		services.KernelContainer.ApprovalBroker.SetPersistence(services.AgentPlatform)
		services.AgentPlatform.SetApprovalBroker(services.KernelContainer.ApprovalBroker)
		services.AgentPlatform.SetWorkspaceRegistrar(agentPlatformWorkspaceRegistrar{workspace: services.WorkspaceService})
		if services.UnifiedEntry != nil {
			services.UnifiedEntry.SetAgentRuntimeProvider(runtimeBridge)
		}
		if services.KernelContainer.ExecutionKernel != nil {
			services.KernelContainer.ExecutionKernel.AgentObserver = runtimeBridge
		}
	}
	if services.KernelContainer != nil && services.KernelContainer.ToolFacade != nil && services.GameMode != nil {
		services.KernelContainer.ToolFacade.SetGameHostExecutionGuard(&gameModeExecutionGuard{service: services.GameMode})
	}
	dataPortability, dataPortabilityErr := buildDataPortabilityCoordinator(dataPortabilityDeps{
		DataDir:       config.AppCfg.Storage.DataDir,
		DB:            ctx.DB,
		KernelDB:      kernelContainer.DeviceRegistry.Database(),
		Memory:        memoryConsumers,
		ExtSvc:        extensionRuntime,
		Workspace:     workspaceService,
		RoleLifecycle: characterAgentLifecycle{platform: services.AgentPlatform},
	})
	if dataPortabilityErr != nil {
		return nil, fmt.Errorf("initialize data portability: %w", dataPortabilityErr)
	}
	services.DataPortability = dataPortability

	sqlDB, err := ctx.DB.DB()
	if err != nil {
		return nil, fmt.Errorf("failed to get sql.DB from gorm: %w", err)
	}
	dispatcher := devicemesh.NewCloudRuntimeDispatcher(kernelContainer.AdapterRegistry)
	{
		if kernelContainer.DeviceRuntimeSessions == nil {
			return nil, fmt.Errorf("cloud/local device mesh requires kernel DeviceRuntimeSessions authority")
		}
		if kernelContainer.DeviceRegistry == nil || kernelContainer.DeviceRegistry.Database() == nil {
			return nil, fmt.Errorf("cloud/local device mesh requires kernel device registry database")
		}
		meshDB := kernelContainer.DeviceRegistry.Database()
		deviceMeshRuntime, meshErr := devicemesh.NewCloudRuntimeWithHubAndSessions(
			meshDB, kernelContainer.DeviceRegistry, meshHub, kernelContainer.DeviceRuntimeSessions,
		)
		if meshErr != nil {
			return nil, fmt.Errorf("failed to construct device mesh runtime: %w", meshErr)
		}
		deviceMeshRuntime.SetPendingInvocations(pendingInvocationManager)
		deviceMeshRuntime.SetPendingTasks(pendingTaskManager)
		deviceMeshRuntime.SetDispatcher(dispatcher)
		if kernelContainer.TaskRuntimeService != nil {
			deviceMeshRuntime.SetTaskRuntime(NewTaskRuntimeExecutor(kernelContainer.TaskRuntimeService))
		}
		services.DeviceMesh = deviceMeshRuntime
		services.Extension.AttachWorkflowDeviceControl(newWorkflowDeviceControlPlane(deviceMeshRuntime))
		localSpace, spaceErr := spaceidentity.Open(mcpDataDirectory(ctx))
		if spaceErr != nil {
			return nil, spaceErr
		}
		coreData, coreDataErr := newMeshLocalDataPort(services, mcpDataDirectory(ctx), localSpace.SpaceID())
		if coreDataErr != nil {
			return nil, coreDataErr
		}
		deviceMeshRuntime.CoreDataPort = coreData
		physicalIdentity, physicalErr := devicemeshagent.NewIdentityStore(mcpDataDirectory(ctx)).Load()
		if physicalErr != nil {
			return nil, physicalErr
		}
		deviceData, deviceDataErr := newMeshLocalDataPort(services, mcpDataDirectory(ctx), physicalIdentity.DeviceID.String())
		if deviceDataErr != nil {
			return nil, deviceDataErr
		}
		deviceMeshRuntime.LocalDeviceID = physicalIdentity.DeviceID.String()
		deviceMeshRuntime.CoreDeviceID = physicalIdentity.DeviceID.String()
		deviceMeshRuntime.LocalSpaceID = localSpace.SpaceID()
		if err := artifactRuntime.Service.SetStorageDeviceID(deviceMeshRuntime.LocalDeviceID); err != nil {
			return nil, err
		}
		deviceMeshRuntime.LocalDeviceDataPort = deviceData
		if err := bindCoreOwnedTaskRuntime(taskOwnershipBinding, deviceMeshRuntime, localSpace.SpaceID()); err != nil {
			return nil, fmt.Errorf("initialize owned task runtime: %w", err)
		}
		ownedModel, modelReady := services.Chat.(business.Model)
		if !modelReady {
			return nil, fmt.Errorf("Core 缺少设备归属计算端口")
		}
		services.OwnedBusiness = business.NewEngine(deviceMeshRuntime.Coordination, deviceMeshRuntime, ownedModel)
		// B05：把共享 ProviderRouter 的可替换 Provider 派发口接到记忆图谱/时间线只读接缝；
		// 无候选时 dispatcher 返回 unavailable，Engine 逐字回退 Core Owner 默认实现。
		memoryOwnerDispatcher, err := providerrouter.NewMemoryOwnerDispatcher(kernelContainer.ProviderRouter)
		if err != nil {
			return nil, fmt.Errorf("wire memory owner dispatcher: %w", err)
		}
		services.OwnedBusiness.SetMemoryProviderDispatcher(memoryOwnerDispatcher)
		services.ContinuityOwner = newOwnedContinuityRuntime(services.OwnedBusiness, chatSvc, embedding.NewService(ctx.DB), localSpace.SpaceID(), deviceMeshRuntime.LocalDeviceID, localSpace.SpaceID())
		multiAgentCoordinator.SetDurableProgressObserver(func(current context.Context, parentID string, ref interaction.MultiAgentRecoveryRef) error {
			if services.AgentRuns != nil {
				assignments := make([]agentrun.Assignment, 0, len(ref.AssignmentRefs))
				for _, assignment := range ref.AssignmentRefs {
					assignments = append(assignments, agentrun.Assignment{
						AssignmentID: assignment.AssignmentID, ChildInteraction: assignment.ChildInteractionID,
						CharacterID: assignment.CharacterID, WorkerRole: assignment.Role,
						Objective: assignment.Objective, Status: assignment.Status,
					})
				}
				if err := services.AgentRuns.SyncCoordination(current, agentrun.Coordination{
					SpaceID: ref.ParentGoalSpaceID, ConversationID: ref.ParentGoalConversationID,
					CoordinationID: ref.CoordinationID, ParentInteractionID: parentID,
					ParentCharacterID: ref.ParentGoalCharacterID, Status: ref.Status,
					Depth: ref.Depth, Assignments: assignments,
				}); err != nil {
					return err
				}
			}
			parent, found, err := tracker.Get(current, parentID)
			if err != nil || !found {
				return err
			}
			return services.ContinuityOwner.ApplyMultiAgentProgress(current, parent, ref)
		})
		usageStore.SetCoreOwnerBudgetReview(func(current context.Context, scope coordination.ExecutionScope) error {
			policy, err := deviceMeshRuntime.Coordination.Get(current, scope.SpaceID, scope.InitiatorDeviceID)
			if err != nil {
				return err
			}
			if !policy.Coordinated || !policy.Administrator || policy.PermissionRevision != scope.PermissionRevision || policy.ProviderEpoch != scope.ProviderEpoch {
				return mindruntime.ErrOwnedBudgetReviewForbidden
			}
			return nil
		})
		wireOwnedContinuityKernelObservers(kernelContainer, services.ContinuityOwner)
		agentAdminController.owned = services.OwnedBusiness
		agentAdminController.ownedData = deviceMeshRuntime
		services.OwnedIngress = newOwnedChatIngress(services, localSpace.SpaceID())
		entry.SetEntryExecutor(services.OwnedIngress)
		builtin.SetRSIControlToolRunner(newServerRSIControlToolRunner(services, localSpace.SpaceID()))
		if kernelContainer != nil && kernelContainer.GameHost != nil {
			kernelContainer.GameHost.SetAgentWakeupPort(&gameHostAgentWakeupAdapter{entry: entry, defaultCharacterProvider: defaultCharProvider, bindLocal: services.OwnedIngress.bindLocalSource, withOwner: services.OwnedBusiness.WithExecutionScope})
		}
		ownedWorkerPort.engine = services.OwnedBusiness
		codingAllocator.services = services
		codingReviewer.services = services
		multiAgentCoordinator.SetOwnedExecution(services.OwnedBusiness.WithExecutionScope)
		kernelMemQuerySvc.engine = services.OwnedBusiness
		kernelChatAppender.engine, kernelChatAppender.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelChatAppender.channelDelivery = deviceMeshRuntime
		kernelConvReader.engine, kernelConvReader.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelConversationCreator.engine, kernelConversationCreator.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelConversationCreator.workspaceService = services.WorkspaceService
		kernelProjectAdapter.engine, kernelProjectAdapter.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelProjectAdapter.workspaces = services.WorkspaceService
		kernelTurnController.engine, kernelTurnController.coreID = services.OwnedBusiness, localSpace.SpaceID()
		kernelCharReader.engine, kernelCharReader.catalog, kernelCharReader.coreID = services.OwnedBusiness, deviceMeshRuntime, localSpace.SpaceID()
		var inferenceAuthority chat.InferenceAuthority
		if deviceMeshRuntime.LocalHandler != nil {
			inferenceAuthority = deviceMeshRuntime.LocalHandler.LocalInferenceContext
		}
		memoryRuntime := &canonicalChatMemoryRuntime{engine: services.OwnedBusiness, spaceID: localSpace.SpaceID(), deviceID: deviceMeshRuntime.LocalDeviceID, begin: inferenceAuthority}
		services.LocalSpaceID, services.LocalDeviceID = localSpace.SpaceID(), deviceMeshRuntime.LocalDeviceID
		// memory.ranker 写侧与消费探针共用同一套 Owner/角色作用域语义：写侧在晋升绑定
		// 成功后落 active-strategy/memory.ranker，探针用真实 SearchOwnedMemories 回执
		// 证明该 checkpoint 已被生产召回消费。未接线时该目标 fail-closed。
		rsiRuntime.SetStrategyCheckpointWriter(&rsiMemoryRankerStrategyWriter{
			engine: services.OwnedBusiness,
			base:   business.Request{SpaceID: localSpace.SpaceID(), DeviceID: deviceMeshRuntime.LocalDeviceID, CoreID: deviceMeshRuntime.CoreDeviceID},
		})
		rsiRuntime.SetStrategyBusinessConsumer(business.MemoryRankerStrategyTarget, rsiMemoryRankerConsumer{
			engine: services.OwnedBusiness,
			base:   business.Request{SpaceID: localSpace.SpaceID(), DeviceID: deviceMeshRuntime.LocalDeviceID, CoreID: deviceMeshRuntime.CoreDeviceID},
		})
		// context.prompt 的真实消费者是 chat 生产组装入口本身：只有真实
		// ownedPromptContext 调用回执携带 active StrategyVersion 才算生效。
		if probe, ok := services.Chat.(rsiPromptAssemblyProbe); ok {
			rsiRuntime.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{probe: probe})
		}
		rsiRuntime.refreshStrategyConsumerVerification()
		memoryConsumers.runtime, reflectionMemoryAdapter.runtime = memoryRuntime, memoryRuntime
		memoryConsumers.storage = services.KernelContainer.DeviceRegistry.Database()
		if setter, ok := services.Chat.(interface{ SetOwnedToolRuntime(chat.OwnedToolRuntime) }); ok {
			setter.SetOwnedToolRuntime(&meshOwnedToolRuntime{services: services, native: nativeMultiAgent})
		}
		localRuntimeDispatcher := devicemeshagent.NewRuntimeDispatcher()
		ownedDataHandler, ownedDataErr := newDeviceOwnedDataHandler(services, mcpDataDirectory(ctx))
		if ownedDataErr != nil {
			return nil, ownedDataErr
		}
		localRuntimeDispatcher.RegisterCancellable("coordination.data", ownedDataHandler)
		registerSourceTaskHostEventDispatcher(localRuntimeDispatcher, services)
		registerDeviceWorkbenchBrowserHandler(localRuntimeDispatcher, services)
		registerDeviceCodingWorktreeHandler(localRuntimeDispatcher, services)
		extension.RegisterDeviceWorkflowMeshHandlers(localRuntimeDispatcher, services.Extension)
		localRuntimeDispatcher.RegisterCancellable(desktopPetBehaviorMeshResolveHandler, newDesktopPetBehaviorMeshResolveHandler(services))
		localRuntimeDispatcher.RegisterCancellable(desktopPetBehaviorMeshHandler, newDesktopPetBehaviorMeshInvokeHandler(services))
		if kernelContainer.GameHost != nil {
			localRuntimeDispatcher.RegisterCancellable(gameHostManagementInvokeHandler, newGameHostManagementInvokeHandler(services))
		}
		deviceDispatcher := devicemeshagent.NewChainedRuntimeDispatcher(localRuntimeDispatcher, dispatcher)
		if err := deviceMeshRuntime.AttachDeviceAgent(mcpDataDirectory(ctx), devicePlatformFromDescriptor(platform.Get().Descriptor(), goruntime.GOOS), deviceDispatcher, runtimeProfile.IsDeviceAgent(), func(cred *devicemeshagent.StoredCredential) error {
			auditContext := meshaudit.WithActor(context.Background(), meshaudit.Actor{SpaceID: localSpace.SpaceID(), DeviceID: physicalIdentity.DeviceID.String(), PrincipalType: "device_runtime", AuthMethod: "local_provider_authority", Realm: "local"})
			providerCore := deviceAgentProviderCore(runtimeProfile, localSpace.SpaceID(), cred)
			if _, _, err := deviceMeshRuntime.Coordination.BindProvider(auditContext, providerCore); err != nil {
				return err
			}
			if !runtimeProfile.IsDeviceAgent() {
				return nil
			}
			return syncDesktopPetOwnerFromCredential(context.Background(), services, cred)
		}); err != nil {
			return nil, fmt.Errorf("initialize hybrid device Agent: %w", err)
		}
		deviceMeshRuntime.LocalHandler.SetLocalCoreID(localSpace.SpaceID())
		if err := deviceMeshRuntime.StartSecurityAudit(sqlDB, localSpace.SpaceID()); err != nil {
			return nil, fmt.Errorf("initialize durable device security audit: %w", err)
		}
		if setter, ok := services.Chat.(interface{ SetInferenceAuthority(chat.InferenceAuthority) }); ok {
			setter.SetInferenceAuthority(deviceMeshRuntime.LocalHandler.LocalInferenceContext)
		}
		if err := embedding.SetInferenceAuthority(services.DB, deviceMeshRuntime.LocalHandler.LocalInferenceContext); err != nil {
			return nil, err
		}
		if deviceMeshRuntime.Handler != nil && kernelContainer != nil && kernelContainer.WorkflowExecutor != nil {
			deviceMeshRuntime.Handler.SetOnReady(func(spaceID runtimeidentity.SpaceID, deviceID runtimeidentity.DeviceID) {
				go func() {
					if err := deviceMeshRuntime.ResumeDeviceData(context.Background(), deviceID.String()); err != nil {
						log.Warn(fmt.Sprintf("device data pending delivery: %v", err))
					}
				}()
				go func() {
					if _, resumeErr := kernelContainer.WorkflowExecutor.ResumeWaitingDevice(context.Background(), spaceID.String(), deviceID.String()); resumeErr != nil {
						log.Warn(fmt.Sprintf("workflow waiting-device resume failed: spaceId=%s deviceId=%s err=%v", spaceID, deviceID, resumeErr))
					}
				}()
				services.Extension.StartWorkflowDeviceSync(spaceID.String(), deviceID.String())
			})
		}
		if deviceMeshRuntime.Handler != nil && services.ContinuityOwner != nil {
			deviceMeshRuntime.Handler.AddOnReady(func(spaceID runtimeidentity.SpaceID, deviceID runtimeidentity.DeviceID) {
				if err := services.ContinuityOwner.ApplyDeviceReady(context.Background(), spaceID.String(), deviceID.String()); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			})
		}
		if deviceMeshRuntime.Handler != nil && services.GameMode != nil {
			deviceMeshRuntime.Handler.AddOnReady(func(spaceID runtimeidentity.SpaceID, deviceID runtimeidentity.DeviceID) {
				if err := reconcileGameModeAfterDeviceReady(context.Background(), services, spaceID, deviceID); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
			})
		}
		if behaviorMeshPublisher != nil {
			behaviorMeshPublisher.SetRuntime(deviceMeshRuntime)
		}
	}

	if runtimeV1Facade != nil {
		readinessSvc, err = readiness.NewFullStartupReadinessService(readiness.StartupReadinessDeps{
			DB:        ctx.DB,
			Extension: extensionRuntime,
			DesktopSessionReady: func() error {
				sqlDB, err := ctx.DB.DB()
				if err != nil {
					return fmt.Errorf("get underlying db: %w", err)
				}
				return sqlDB.PingContext(context.Background())
			},
			OwnershipReady: func() error {
				if services.OwnershipGuard == nil {
					return fmt.Errorf("ownership guard is nil")
				}
				return nil
			},
			RuntimeTicketReady: func() error {
				return bootstrapTicketRepo.ReadinessCheck(context.Background())
			},
			RuntimeGatewayReady: func() error {
				if services.DesktopPetRuntimeV1 == nil {
					return fmt.Errorf("runtime v1 facade is nil")
				}
				return nil
			},
			PathGuardReady: func() error {
				if services.PathRegistry == nil {
					return fmt.Errorf("path registry is nil")
				}
				return services.PathRegistry.Validate()
			},
			InstallationWorkerReady: func() error {
				if services.InstallationCoordinator == nil {
					return fmt.Errorf("installation coordinator is nil")
				}
				return nil
			},
			BehaviorWorkerReady: func() error {
				if services.BehaviorService == nil {
					return fmt.Errorf("behavior service is nil")
				}
				return nil
			},
			MeshReady: func() error {
				return checkDesktopPetMeshReadiness(services)
			},
		})
		if err != nil {
			return nil, fmt.Errorf("initialize readiness service: %w", err)
		}
		if err := registerKernelRecoveryReadiness(readinessSvc, kernelRecoveryErr); err != nil {
			return nil, fmt.Errorf("register kernel recovery readiness: %w", err)
		}
		services.Readiness = readinessSvc
	} else if kernelRecoveryErr != nil {
		return nil, fmt.Errorf("kernel recovery: %w", kernelRecoveryErr)
	}

	if err := runCanonicalBuildAssertions(services); err != nil {
		return nil, fmt.Errorf("canonical build assertion failed: %w", err)
	}
	if err := validateMeshBusinessWiring(services); err != nil {
		return nil, fmt.Errorf("device coordination wiring failed: %w", err)
	}
	if services.RuntimeProfile.IsCore() {
		services.DeviceMesh.BusinessCoordinationReady = true
	}
	if err := wireReminderService(services); err != nil {
		return nil, err
	}
	if err := registerReminderDataPortability(services, mcpDataDirectory(ctx)); err != nil {
		return nil, fmt.Errorf("register unified reminder backup: %w", err)
	}
	if err := registerSafetyDataPortability(services); err != nil {
		return nil, fmt.Errorf("register safety governance backup: %w", err)
	}
	return services, nil
}

func registerKernelRecoveryReadiness(svc *readiness.ReadinessService, recoveryErr error) error {
	return svc.Register(readiness.NewComponentChecker("kernel_recovery", false, func() (readiness.SystemStatus, string) {
		if recoveryErr != nil {
			return readiness.StatusDegraded, recoveryErr.Error()
		}
		return readiness.StatusReady, "kernel recovery completed"
	}))
}

func deviceAgentProviderCore(profile runtimeprofile.Profile, localCore string, credential *devicemeshagent.StoredCredential) string {
	if profile.IsCore() || credential == nil {
		return localCore
	}
	return credential.SpaceID.String()
}

func checkDesktopPetMeshReadiness(services *AppServices) error {
	if services == nil || services.DeviceMesh == nil {
		return fmt.Errorf("device mesh runtime is nil")
	}
	mesh := services.DeviceMesh
	if services.RuntimeProfile.IsDeviceAgent() {
		if mesh.LocalHandler == nil {
			return fmt.Errorf("device-agent mesh local handler is nil")
		}
		if mesh.GetDispatcher() == nil {
			return fmt.Errorf("device-agent mesh dispatcher is nil")
		}
		if mesh.GetTaskRuntime() == nil {
			return fmt.Errorf("device-agent mesh task runtime is nil")
		}
		return nil
	}
	if mesh.DB == nil {
		return fmt.Errorf("cloud/local mesh database is nil")
	}
	if mesh.BootstrapSvc == nil || mesh.CredentialSvc == nil {
		return fmt.Errorf("cloud/local mesh bootstrap or credential service is nil")
	}
	if mesh.Hub == nil || mesh.Handler == nil || mesh.Probe == nil {
		return fmt.Errorf("cloud/local mesh transport wiring is incomplete")
	}
	if mesh.DeviceReg == nil || mesh.GetSessions() == nil {
		return fmt.Errorf("cloud/local mesh device registry or session service is nil")
	}
	if mesh.GetDispatcher() == nil {
		return fmt.Errorf("cloud/local mesh dispatcher is nil")
	}
	return nil
}

func platformFromGOOS(goos string) runtimeidentity.Platform {
	switch strings.ToLower(strings.TrimSpace(goos)) {
	case "android":
		return runtimeidentity.PlatformAndroid
	case "ios":
		return runtimeidentity.PlatformIOS
	case "windows":
		return runtimeidentity.PlatformWindows
	case "darwin":
		return runtimeidentity.PlatformDarwin
	case "linux":
		return runtimeidentity.PlatformLinux
	default:
		return runtimeidentity.PlatformUnknown
	}
}

func mcpDataDirectory(ctx *app.AppContext) string {
	if config.AppCfg != nil && strings.TrimSpace(config.AppCfg.Storage.DataDir) != "" {
		return config.AppCfg.Storage.DataDir
	}
	var databases []struct {
		Name string `gorm:"column:name"`
		File string `gorm:"column:file"`
	}
	if ctx != nil && ctx.DB != nil && ctx.DB.Raw("PRAGMA database_list").Scan(&databases).Error == nil {
		for _, database := range databases {
			if database.Name == "main" && strings.TrimSpace(database.File) != "" {
				return filepath.Dir(database.File)
			}
		}
	}
	return filepath.Join(".", "data")
}

type characterOwnerPort struct {
	installRepo installation.Repository
}

func (p *characterOwnerPort) ResolveSpaceID(ctx context.Context, characterID string) string {
	return ""
}

type petInfoPort struct {
	installRepo installation.Repository
}

func (p *petInfoPort) ResolvePetInfo(ctx context.Context, petInstanceID string) (string, string) {
	if p.installRepo == nil {
		return "", ""
	}
	if inst, err := p.installRepo.GetInstallation(petInstanceID); err == nil && inst != nil {
		return inst.SpaceID, ""
	}
	return "", ""
}

func newRuntimeContextLoaderRegistry(ctx *app.AppContext, charRepo character.Repository, extensionContext extensioncontext.Provider, memoryReader business.MemoryConsumerReader, temporalServices ...*temporal.Service) *interaction.ContextLoaderRegistry {
	runtimeRegistry := interaction.NewContextLoaderRegistry()
	runtimeRegistry.Register(interaction.NewRoleRuntimeProfileContextLoader(charRepo))
	runtimeRegistry.Register(interaction.NewChannelContextLoader())
	runtimeRegistry.Register(interaction.NewConversationContextLoader(ctx.DB))
	runtimeRegistry.Register(interaction.NewBeliefContextLoader(memoryReader))
	runtimeRegistry.Register(interaction.NewLifeContextLoader(extensionContext))
	runtimeRegistry.Register(interaction.NewPromptExtensionContextLoader(extensionContext))
	runtimeRegistry.Register(interaction.NewUnresolvedThreadContextLoader(ctx.DB))
	if len(temporalServices) > 0 && temporalServices[0] != nil {
		runtimeRegistry.Register(interaction.NewTemporalContextLoader(temporalServices[0]))
	}
	return runtimeRegistry
}

type chatDeliveryAdapter struct {
	store *delivery.SQLiteDeliveryStore
}

func (a *chatDeliveryAdapter) CreateDeliveryIntent(interactionID, channel, peerID, contentType string, payload []byte) error {
	intent := delivery.NewDeliveryIntent(interactionID, channel, peerID, contentType, payload)
	var metadata struct {
		DeliveryGroupID  string `json:"deliveryGroupId"`
		DeliverySequence int    `json:"deliverySequence"`
	}
	if err := json.Unmarshal(payload, &metadata); err == nil {
		intent.DeliveryGroupID = metadata.DeliveryGroupID
		intent.DeliverySequence = metadata.DeliverySequence
	}
	return a.store.CreateIntent(intent)
}

func (a *chatDeliveryAdapter) CreateOutputLease(interactionID, characterID, spaceID, channel string) error {
	lease := delivery.NewOutputLease(interactionID, characterID, spaceID, channel)
	return a.store.CreateLease(lease)
}

func (a *chatDeliveryAdapter) AcquireOutputLease(interactionID, characterID, spaceID, channel string) (string, string, error) {
	lease := delivery.NewOutputLease(interactionID, characterID, spaceID, channel)
	if err := a.store.CreateLease(lease); err != nil {
		return "", "", err
	}
	return lease.ID, lease.OwnerToken, nil
}

func (a *chatDeliveryAdapter) ReleaseOutputLease(leaseID, ownerToken string) error {
	return a.store.ReleaseLease(leaseID, ownerToken)
}

func (a *chatDeliveryAdapter) PreemptActiveOutputLeases(characterID string) error {
	_, err := a.store.PreemptActiveLeasesByCharacter(characterID)
	return err
}

type reflectionOutboxServiceAdapter struct {
	store *newoutbox.SQLiteOutboxStore
}

func (a *reflectionOutboxServiceAdapter) Append(record newoutbox.OutboxRecord) error {
	return a.store.Append(record)
}

func registerAgentReconciliation(engine *mindruntime.ReconciliationEngine, goalRegistry *decision.GoalRegistry, kernelContainer *kernel.Container, recoveryDescriptor *interaction.RecoveryDescriptorService) {
	if engine == nil || goalRegistry == nil {
		return
	}
	goals := interaction.NewGoalReaderAdapter(goalRegistry)
	var tasks interaction.TaskReconciliationReader
	if kernelContainer != nil && kernelContainer.TaskRuntimeService != nil {
		tasks = interaction.NewTaskReaderAdapter(kernelContainer.TaskRuntimeService)
	}
	var workflows interaction.WorkflowReconciliationReader
	if kernelContainer != nil && kernelContainer.WorkflowExecutor != nil {
		workflows = interaction.NewWorkflowReaderAdapter(kernelContainer.WorkflowExecutor)
	}
	var invocations interaction.InvocationReconciliationReader
	if kernelContainer != nil && kernelContainer.ObservabilityStore != nil {
		invocations = interaction.NewInvocationReaderAdapter(kernelContainer.ObservabilityStore)
	} else {
		invocations = interaction.NewNoopInvocationReader()
	}
	processor := interaction.NewAgentReconciliationProcessor(goals, interaction.NewNoopAgentObservationReader(), tasks, workflows, invocations)
	settleDelay := mindruntime.DefaultAgentFactSettleDelay()
	engine.RegisterChecker(mindruntime.ReconciliationAgentGoalAction, interaction.NewGoalActionChecker(processor, settleDelay))
	engine.RegisterChecker(mindruntime.ReconciliationAgentActionObservation, interaction.NewActionObservationChecker(processor, settleDelay))
	engine.RegisterChecker(mindruntime.ReconciliationAgentObservationGoal, interaction.NewObservationGoalChecker(processor, settleDelay))
	engine.RegisterChecker(mindruntime.ReconciliationAgentTask, interaction.NewTaskConsistencyChecker(processor, settleDelay))
	engine.RegisterChecker(mindruntime.ReconciliationAgentWorkflow, interaction.NewWorkflowConsistencyChecker(processor, settleDelay))
	engine.RegisterChecker(mindruntime.ReconciliationAgentRuntime, interaction.NewInvocationConsistencyChecker(processor, settleDelay))
	if recoveryDescriptor != nil {
		engine.RegisterChecker(mindruntime.ReconciliationAgentDescriptorRefStale, interaction.NewDescriptorRefStaleChecker(recoveryDescriptor, settleDelay))
		engine.RegisterChecker(mindruntime.ReconciliationAgentDescriptorSchema, interaction.NewDescriptorRefStaleChecker(recoveryDescriptor, settleDelay))
	}
}

type noopPublisher struct{}

func (p *noopPublisher) Publish(record newoutbox.OutboxRecord) error {
	return nil
}

type runtimeEventSinkHolder struct {
	mu   sync.Mutex
	sink runtime.RuntimeEventSink
}

func (h *runtimeEventSinkHolder) OnRuntimeEvent(ctx context.Context, event runtime.RuntimeDomainEvent) error {
	h.mu.Lock()
	sink := h.sink
	h.mu.Unlock()
	if sink == nil {
		return errors.New("runtime event sink is not configured")
	}
	return sink.OnRuntimeEvent(ctx, event)
}

func (h *runtimeEventSinkHolder) Set(sink runtime.RuntimeEventSink) {
	h.mu.Lock()
	h.sink = sink
	h.mu.Unlock()
}

type BehaviorRuntimeEventSink struct {
	installRepo installation.Repository
	engine      *behavior.BehaviorEngine
}

func NewBehaviorRuntimeEventSink(installRepo installation.Repository, engine *behavior.BehaviorEngine) *BehaviorRuntimeEventSink {
	return &BehaviorRuntimeEventSink{installRepo: installRepo, engine: engine}
}

func (s *BehaviorRuntimeEventSink) OnRuntimeEvent(ctx context.Context, event runtime.RuntimeDomainEvent) error {
	if s.engine == nil {
		return nil
	}
	characterID, petInstanceID := s.resolveCharacterAndPet(event)
	now := time.Now()

	canonicalEventType := event.EventType
	switch event.EventType {
	case "clicked":
		canonicalEventType = "runtime.pointer.clicked"
	case "dragged":
		canonicalEventType = "runtime.drag.completed"
	case "playback_completed":
		canonicalEventType = "runtime.playback.action_completed"
	case "playback_interrupted":
		canonicalEventType = "runtime.playback.action_interrupted"
	}

	switch canonicalEventType {
	case "runtime.pointer.clicked", "runtime.pointer.double_clicked", "runtime.pointer.hovered",
		"runtime.drag.started", "runtime.drag.moved", "runtime.drag.completed", "runtime.drag.cancelled",
		"runtime.pet.fall.started", "runtime.pet.edge.reached", "runtime.pet.interacted":
		dedupOrdinal := event.Timestamp.Format(time.RFC3339Nano)
		if event.Sequence > 0 {
			dedupOrdinal = fmt.Sprintf("s%d", event.Sequence)
		}
		builder := events.NewEnvelope(canonicalEventType, behavior.OriginDesktop).
			SpaceID(event.SpaceID).
			CharacterID(characterID).
			SessionID(event.SessionID).
			PetInstanceID(petInstanceID).
			InstallationID(event.InstallationID).
			Sequence(event.Sequence).
			OccurredAt(event.Timestamp).
			DedupKey(events.BuildDedupKey(petInstanceID, canonicalEventType, dedupOrdinal))
		if len(event.Payload) > 0 {
			builder.PayloadRaw(event.Payload)
		}
		return s.engine.SubmitEvent(ctx, builder.Build(now))

	case "runtime.playback.action_started", "runtime.playback.action_completed",
		"runtime.playback.action_interrupted", "runtime.playback.action_failed":
		return s.submitPlaybackEvent(ctx, event, characterID, petInstanceID, canonicalEventType, now)
	}

	return nil
}

func (s *BehaviorRuntimeEventSink) submitPlaybackEvent(ctx context.Context, event runtime.RuntimeDomainEvent, characterID, petInstanceID, eventType string, now time.Time) error {
	commandID := ""
	decisionID := ""
	actionKey := ""
	errorClass := ""
	if len(event.Payload) > 0 {
		var payload map[string]interface{}
		if json.Unmarshal(event.Payload, &payload) == nil {
			if v, ok := payload["commandId"].(string); ok {
				commandID = v
			}
			if v, ok := payload["decisionId"].(string); ok {
				decisionID = v
			}
			if v, ok := payload["actionKey"].(string); ok {
				actionKey = v
			}
			if v, ok := payload["errorClass"].(string); ok {
				errorClass = v
			} else if v, ok := payload["errorCode"].(string); ok {
				errorClass = v
			}
		}
	}

	dedupOrdinal := event.Timestamp.Format(time.RFC3339Nano)
	if event.Sequence > 0 {
		dedupOrdinal = fmt.Sprintf("s%d", event.Sequence)
	}
	builder := events.NewEnvelope(eventType, behavior.OriginPlayback).
		SpaceID(event.SpaceID).
		CharacterID(characterID).
		SessionID(event.SessionID).
		PetInstanceID(petInstanceID).
		InstallationID(event.InstallationID).
		Sequence(event.Sequence).
		OccurredAt(event.Timestamp).
		DedupKey(events.BuildDedupKey(commandID, eventType, dedupOrdinal))

	if commandID != "" {
		builder.PayloadField("commandId", commandID)
	}
	if decisionID != "" {
		builder.PayloadField("decisionId", decisionID)
	}
	if actionKey != "" && (eventType == "runtime.playback.action_started" || eventType == "runtime.playback.action_completed") {
		builder.PayloadField("actionKey", actionKey)
	}
	if errorClass != "" && eventType == "runtime.playback.action_failed" {
		builder.PayloadField("errorClass", errorClass)
	}

	return s.engine.SubmitEvent(ctx, builder.Build(now))
}

func (s *BehaviorRuntimeEventSink) resolveCharacterAndPet(event runtime.RuntimeDomainEvent) (string, string) {
	characterID := ""
	petInstanceID := ""

	if len(event.Payload) > 0 {
		var payload map[string]interface{}
		if json.Unmarshal(event.Payload, &payload) == nil {
			if v, ok := payload["petInstanceId"].(string); ok && v != "" {
				petInstanceID = v
			}
		}
	}

	if petInstanceID == "" {
		petInstanceID = event.RuntimeID
	}

	return characterID, petInstanceID
}

var _ runtime.RuntimeEventSink = (*runtimeEventSinkHolder)(nil)
var _ runtime.RuntimeEventSink = (*BehaviorRuntimeEventSink)(nil)
