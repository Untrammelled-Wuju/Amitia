package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/u-ai/backend/config"
	channelsandbox "github.com/u-ai/backend/internal/channel/sandbox"
	devicemeshagent "github.com/u-ai/backend/internal/devicemesh/agent"
	"github.com/u-ai/backend/internal/devicemesh/business"
	devicemeshserver "github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	extensionmcp "github.com/u-ai/backend/internal/extension/kernel/mcp"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
	"github.com/u-ai/backend/internal/extension/mcpruntime"
	mcpservice "github.com/u-ai/backend/internal/extension/mcpruntime/service"
	"github.com/u-ai/backend/internal/imageprovider/backgroundremoval"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/spaceidentity"
	"github.com/u-ai/backend/log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (b *appServicesBuilder) buildMCPPreface() error {
	var err error

	b.pendingInvocationManager = capability.NewPendingInvocationManager()
	b.pendingTaskManager = task_runtime.NewPendingTaskManager()

	b.meshHub = devicemeshserver.NewConnectionHub()

	b.canonicalStdioFactory = extensionmcp.NewCanonicalStdioFactory(b.commandResolver)
	b.canonicalStdioRegistry = extensionmcp.NewCanonicalStdioRegistry(b.canonicalStdioFactory)
	canonicalRemoteFactory := extensionmcp.NewCanonicalRemoteFactory()
	b.canonicalRemoteRegistry = extensionmcp.NewCanonicalRemoteRegistry(canonicalRemoteFactory)
	b.mcpRepository = mcp.NewRepository(b.ctx.DB)
	b.mcpAcquisitionPersistence, err = newMCPAcquisitionPersistence(b.mcpRepository, mcpDataDirectory(b.ctx))
	if err != nil {
		return fmt.Errorf("initialize MCP acquisition persistence: %w", err)
	}
	b.mcpAcquisitionRuntime = newMCPAcquisitionRuntime(b.canonicalStdioRegistry, b.canonicalRemoteRegistry, func() *mcpservice.Runtime { return b.mcpRuntime })
	b.agentAdminController = newServerAgentAdminController(b.chatSvc, b.charRepo, b.ctx.DB, b.graphSvc, b.extensionRuntime.Kernel, b.mcpRepository)
	b.agentAdminController.memory = b.memoryConsumers
	if setter, ok := b.chatSvc.(interface {
		SetMemoryConsumers(business.MemoryConsumerPort)
	}); ok {
		setter.SetMemoryConsumers(b.memoryConsumers)
	}
	b.scopeRelationDB, err = b.ctx.DB.DB()
	if err != nil {
		return fmt.Errorf("scope relation database unavailable: %w", err)
	}
	return nil
}

func (b *appServicesBuilder) buildKernelContainer() error {
	var err error
	b.taskOwnershipBinding = &task_runtime.OwnedRuntimeBinding{}
	b.kernelRuntimeIdentity = runtimeidentity.Identity{}
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" &&
		(b.runtimeProfile == runtimeprofile.ProfileLocal || b.runtimeProfile == runtimeprofile.ProfileDeviceAgent) {
		localIdentity, identityErr := devicemeshagent.NewIdentityStore(config.AppCfg.Storage.DataDir).Load()
		if identityErr != nil {
			return fmt.Errorf("load kernel runtime identity: %w", identityErr)
		}
		b.kernelRuntimeIdentity = runtimeidentity.Identity{
			SpaceID:   runtimeidentity.ParseSpaceID(spaceidentity.DefaultSpaceID()),
			DeviceID:  localIdentity.DeviceID,
			RuntimeID: localIdentity.RuntimeID,
		}
	}
	b.kernelChatAppender = newConversationMessageAppenderAdapter()
	b.kernelChatAppender.artifacts = b.artifactRuntime
	kernelBuilder := kernel.NewContainerBuilder().
		WithKernelRuntime(b.extensionRuntime.Kernel).
		WithTaskOwnershipBinding(b.taskOwnershipBinding).
		WithRuntimeIdentity(b.kernelRuntimeIdentity).
		WithWorkshopModelGenerator(b.chatSvc).
		WithModelGateway(newModelGatewayAdapter(b.chatSvc)).
		WithModelDefaultsProvider(newModelGatewayAdapter(b.chatSvc)).
		WithConversationForker(b.kernelConversationCreator).
		WithDBPath(b.kernelDBPath).
		WithScopeRelationDB(b.scopeRelationDB).
		WithExtensionRoot(b.kernelRoot).
		WithCharacterReader(b.kernelCharReader).
		WithCharacterRevisionReader(func(readCtx context.Context, characterID string) (int64, error) {
			var revision int64
			if err := b.ctx.DB.WithContext(readCtx).Raw("SELECT revision FROM characters WHERE id = ?", characterID).Row().Scan(&revision); err != nil {
				return 0, err
			}
			return revision, nil
		}).
		WithConversationReader(b.kernelConvReader).
		WithMemoryQueryService(b.kernelMemQuerySvc).
		WithAgentAdminController(b.agentAdminController).
		WithConversationMessageSender(newConversationMessageSenderAdapter(b.kernelChatAppender)).
		WithConversationMessageAppender(b.kernelChatAppender).
		WithConversationCreator(b.kernelConversationCreator).
		WithConversationLister(b.kernelConversationCreator).
		WithConversationDeleter(b.kernelConversationCreator).
		WithConversationWorkspaceResolver(b.kernelConversationCreator).
		WithConversationTurnController(b.kernelTurnController).
		WithConversationArchiver(b.kernelConversationCreator).
		WithConversationReorderer(b.kernelConversationCreator).
		WithConversationTurns(b.kernelConvReader).
		WithConversationUpdater(b.kernelConvReader).
		WithConversationPinner(b.kernelConversationCreator).
		WithDirectoryLister(b.kernelDirectory).
		WithDirectoryCreator(b.kernelDirectory).
		WithProjectLister(b.kernelProjectAdapter).
		WithProjectCreator(b.kernelProjectAdapter).
		WithProjectUpdater(b.kernelProjectAdapter).
		WithProjectReorderer(b.kernelProjectAdapter).
		WithProjectDeleter(b.kernelProjectAdapter).
		WithVectorStore(newKernelVectorStoreAdapter(b.ctx.DB)).
		WithNodeEnvironmentResolver(b.nodeResolver).
		WithHostArtifactResolver(b.artifactResolver).
		WithVisionService(b.visionSvc).
		WithImageGenService(b.imagegenSvc).
		WithImageProviderRegistry(b.providerRegistry).
		WithArtifactService(b.artifactRuntime.Service).
		WithResourceResolver(b.resourceResolver).
		WithMediaService(b.mediaService).
		WithWorkspaceService(b.workspaceService).
		WithBrowserProvider(b.browserProvider).
		WithRuntimeProfile(b.runtimeProfile).
		WithPendingInvocationManager(b.pendingInvocationManager).
		WithPendingTaskManager(b.pendingTaskManager).
		WithMeshHub(b.meshHub).
		WithMCPRepository(b.mcpRepository).
		WithMCPRuntimeConnectPort(b.mcpAcquisitionRuntime).
		WithBackgroundBootstrapFunc(func() (backgroundremoval.Registry, error) {
			// The kernel builder owns canonical provider registration. Returning an
			// empty registry here avoids a second local-provider registration while
			// still allowing the server to inject the shared registry instance.
			return backgroundremoval.NewRegistry(), nil
		})

	if b.bootstrap != nil {
		kernelBuilder.WithRuntimeHost(b.bootstrap.RuntimeHost())
		kernelBuilder = applyAndroidLinuxProvider(kernelBuilder, b.bootstrap.RuntimeHost())
		kernelBuilder = applyIOSNativeProvider(kernelBuilder, b.bootstrap.IOSNativeProvider())
		kernelBuilder, err = applyAndroidNativeProvider(kernelBuilder, b.bootstrap, b.imageIntelligence, b.resourceResolver, config.AppCfg.Storage.DataDir)
		if err != nil {
			return fmt.Errorf("initialize android native provider: %w", err)
		}
	}

	kernelBuilder.WithMCPAcquisitionPersistence(b.mcpAcquisitionPersistence)
	kernelBuilder.WithMCPExistingConnector(&mcpExistingConnector{repository: b.mcpRepository, runtime: func() *mcpservice.Runtime { return b.mcpRuntime }})
	releaseSigningKeys, releaseKeyErr := kernel.LoadReleaseSigningKeysFromEnv()
	if releaseKeyErr != nil {
		return fmt.Errorf("load release signing keys: %w", releaseKeyErr)
	}
	kernelBuilder.WithReleaseSigningKeys(releaseSigningKeys).WithReleasePersistencePath(filepath.Join(b.kernelRoot, "releases.json"))
	b.kernelContainer, err = kernelBuilder.Build(context.Background())
	if err != nil {
		log.Error("failed to initialize kernel container:", err)
		panic("failed to initialize kernel container")
	}
	return nil
}

func (b *appServicesBuilder) finalizeKernelServices() error {
	if b.kernelContainer.Workspace != nil {
		b.kernelContainer.Workspace.SetGitHandler(b.workspaceGitHandler)
	}
	b.kernelContainer.ChannelSandbox = newChannelSandboxPolicySource(channelsandbox.NewService(b.ctx.DB, channelSandboxDataDir()))
	b.kernelChatAppender.resourceLinks = b.kernelContainer.ResourceLinks
	b.extensionRuntime.Kernel.SetContainer(b.kernelContainer)
	bundledPluginsDir := strings.TrimSpace(os.Getenv("AMITIA_BUNDLED_PLUGINS_DIR"))
	if bundledPluginsDir == "" && config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		bundledPluginsDir = filepath.Join(config.AppCfg.Storage.DataDir, "bundled-plugins")
		if _, statErr := os.Stat(bundledPluginsDir); errors.Is(statErr, os.ErrNotExist) {
			if runtimeRoot := strings.TrimSpace(os.Getenv("AMITIA_RUNTIME_ROOT")); runtimeRoot != "" {
				bundledPluginsDir = filepath.Join(runtimeRoot, "bundled-plugins")
			}
		}
	}
	bundledPluginIssues, err := kernel.ProvisionBundledPlugins(context.Background(), b.extensionRuntime.Kernel, bundledPluginsDir, spaceidentity.DefaultSpaceID())
	if err != nil {
		return fmt.Errorf("provision bundled plugins: %w", err)
	}
	for _, issue := range bundledPluginIssues {
		log.Warn("bundled plugin skipped: ", issue.Path, ": ", issue.Error)
	}
	wireConversationEventDurableStore(b.kernelContainer.EventService)
	b.mcpRuntime, b.mcpRuntimeErr = mcpservice.NewRuntime(
		b.ctx.DB,
		b.mcpRepository,
		b.canonicalStdioRegistry,
		b.canonicalRemoteRegistry,
		b.commandResolver,
		b.kernelContainer.ToolFacade,
		b.chatSvc,
		mcpDataDirectory(b.ctx),
		b.runtimeProfile,
		b.mcpAcquisitionPersistence.secrets,
	)
	if b.mcpRuntimeErr != nil {
		return fmt.Errorf("initialize MCP runtime: %w", b.mcpRuntimeErr)
	}
	b.kernelContainer.MCPBindings = b.mcpRuntime
	b.agentAdminController.SetMCPConnections(b.mcpRuntime.Connections)
	if b.kernelContainer.WorkflowExecutor != nil {
		if _, err := b.kernelContainer.WorkflowExecutor.ReapStuck(context.Background(), 90*time.Second, 24*time.Hour, 100); err != nil {
			log.Warn("workflow stuck-run reaper warning: ", err)
		}
		reaperCtx := context.Background()
		if b.ctx != nil && b.ctx.Context != nil {
			reaperCtx = b.ctx.Context
		}
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-reaperCtx.Done():
					return
				case <-ticker.C:
					if _, err := b.kernelContainer.WorkflowExecutor.ReapStuck(reaperCtx, 90*time.Second, 24*time.Hour, 100); err != nil {
						log.Warn("workflow stuck-run reaper warning: ", err)
					}
				}
			}
		}()
	}
	if b.kernelContainer.WorkflowExecRepo != nil {
		if _, err := b.kernelContainer.WorkflowExecRepo.CollectGarbageDefault(context.Background(), time.Now().UTC()); err != nil {
			log.Warn("workflow retention/gc warning: ", err)
		}
		gcCtx := context.Background()
		if b.ctx != nil && b.ctx.Context != nil {
			gcCtx = b.ctx.Context
		}
		go func() {
			ticker := time.NewTicker(6 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-gcCtx.Done():
					return
				case now := <-ticker.C:
					if _, err := b.kernelContainer.WorkflowExecRepo.CollectGarbageDefault(gcCtx, now.UTC()); err != nil {
						log.Warn("workflow retention/gc warning: ", err)
					}
				}
			}
		}()
	}
	if b.kernelContainer.GameHost != nil {
		if err := b.kernelContainer.GameHost.Start(context.Background()); err != nil {
			log.Error("gamehost start failed: ", err)
			panic("failed to start gamehost")
		}
		if err := b.kernelContainer.ReconcileProviderRuntimeState(context.Background(), capability.RuntimeTypeGameHost); err != nil {
			log.Error("gamehost provider reconciliation failed: ", err)
			panic("failed to reconcile gamehost providers")
		}
	}
	artifactMaintenance, err := kernel.NewPackageArtifactMaintenanceForStore(b.kernelContainer.PackageRepository, b.kernelContainer.PackageArtifactStore, kernel.DefaultPackageArtifactMaintenanceConfig())
	if err != nil {
		log.Error("failed to initialize package artifact maintenance: ", err)
		panic("failed to initialize package artifact maintenance")
	}
	b.kernelContainer.ArtifactMaintenance = artifactMaintenance
	b.toolFacade = b.kernelContainer.ToolFacade
	return nil
}
