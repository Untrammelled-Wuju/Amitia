package main

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/agentrun"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/chat"
	chatlocalmodel "github.com/u-ai/backend/internal/chat/localmodel"
	"github.com/u-ai/backend/internal/devicemesh/gamemode"
	"github.com/u-ai/backend/internal/extension"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/imagegen"
	"github.com/u-ai/backend/internal/imageintelligence"
	"github.com/u-ai/backend/internal/imageprovider/defaultregistry"
	"github.com/u-ai/backend/internal/knowledge"
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/internal/scriptruntime/commandenv"
	"github.com/u-ai/backend/internal/spaceidentity"
	syncpkg "github.com/u-ai/backend/internal/sync"
	"github.com/u-ai/backend/internal/temporal"
	"github.com/u-ai/backend/internal/vision"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/log"
	"github.com/u-ai/backend/pkg/resourceuri"
	"os"
	"path/filepath"
)

func (b *appServicesBuilder) buildCoreFoundation() error {
	var err error
	var usageErr error
	if config.AppCfg == nil {
		config.AppCfg = &config.Config{}
	}
	b.agentRunService, err = agentrun.NewService(b.ctx.DB)
	if err != nil {
		return err
	}
	b.gameModeService, err = gamemode.NewService(b.ctx.DB)
	if err != nil {
		return fmt.Errorf("initialize game mode service: %w", err)
	}
	b.temporalSvc = temporal.NewService(temporal.NewRepository(b.ctx.DB), temporal.SystemClock{})
	b.memoryConsumers = &ownedMemoryConsumers{profile: b.runtimeProfile}
	relTimeRepo := temporal.NewRelationshipTimeRepository(b.ctx.DB, temporal.SystemClock{})
	b.relTimeCoordinator = temporal.NewRelationshipTimeCoordinator(relTimeRepo, temporal.SystemClock{})
	b.knowledgeSvc = knowledge.NewService(b.ctx)
	tool.SetKnowledgeService(b.knowledgeSvc)
	visionRepo := vision.NewRepository(b.ctx.DB)
	b.visionSvc = vision.NewService(visionRepo)
	compressor := chat.NewCompressor(b.ctx.DB)
	b.syncApplier = syncpkg.NewBusinessApplier(b.ctx.DB)
	b.syncService = syncpkg.NewService(b.ctx.DB, b.syncApplier)
	b.usageStore, usageErr = mindruntime.NewModelUsageStore(b.ctx.DB, spaceidentity.DefaultSpaceID())
	if usageErr != nil {
		return fmt.Errorf("initialize model usage: %w", usageErr)
	}
	b.chatSvc = chat.NewService(chat.NewRepository(b.ctx), b.ctx, compressor, b.visionSvc, b.graphSvc, b.syncService.ChangeLog)
	b.chatSvc.SetUsageStore(b.usageStore)
	if binder, ok := b.chatSvc.(interface{ SetKnowledgePort(chat.KnowledgePort) }); ok {
		binder.SetKnowledgePort(b.knowledgeSvc)
	}
	b.extensionRuntime, err = extension.NewRuntime(context.Background(), b.ctx.DB, "1.0.0")
	if err != nil {
		log.Error("failed to initialize skill runtime:", err)
		panic("failed to initialize skill runtime")
	}
	b.kernelRoot = filepath.Join(os.TempDir(), "amitia-extension-kernel")
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		b.kernelRoot = filepath.Join(config.AppCfg.Storage.DataDir, "extensions-v2")
	}
	if err := b.extensionRuntime.AttachKernel(b.kernelRoot); err != nil {
		log.Error("failed to initialize extension kernel:", err)
		panic("failed to initialize extension kernel")
	}
	b.kernelDBPath = filepath.Join(b.kernelRoot, "kernel.db")
	b.charRepo = character.NewRepository(b.ctx)
	b.kernelCharReader = newKernelCharacterReader()
	b.kernelConvReader = newKernelConversationReader()
	b.kernelConversationCreator = newConversationCreatorAdapter()
	b.kernelProjectAdapter = newProjectAdapter()
	b.kernelTurnController = newConversationTurnControllerAdapter()
	b.kernelDirectory = newKernelDirectoryAdapter()
	b.kernelMemQuerySvc = newKernelMemoryQueryService()
	if b.bootstrap != nil {
		b.nodeResolver = b.bootstrap.NodeEnvironmentResolver()
		host := b.bootstrap.RuntimeHost()
		if host != nil {
			var resolverErr error
			b.artifactResolver, resolverErr = script_host.NewArtifactResolver(script_host.ResolveContext{
				Host: host,
			})
			if resolverErr != nil {
				log.Error("failed to create artifact resolver:", resolverErr)
			}
			b.commandResolver, resolverErr = commandenv.NewResolver(commandenv.ResolveContext{
				NodeResolver: b.bootstrap.NodeEnvironmentResolver(),
			})
			if resolverErr != nil {
				log.Error("failed to create command resolver:", resolverErr)
			}
		}
	}
	return nil
}

func (b *appServicesBuilder) buildImageAndWorkspaceServices() error {
	var artifactErr error
	var err error
	var registryErr error

	imagegenRepo := imagegen.NewRepository(b.ctx.DB)
	b.providerRegistry, registryErr = defaultregistry.New()
	if registryErr != nil {
		return fmt.Errorf("initialize image provider registry: %w", registryErr)
	}
	b.imagegenSvc = imagegen.NewService(imagegenRepo, b.providerRegistry)
	b.artifactRuntime, artifactErr = BuildArtifactRuntime(b.ctx.DB, "", nil)
	if artifactErr != nil {
		return fmt.Errorf("failed to build artifact runtime: %w", artifactErr)
	}
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		resolver, resolverErr := resourceuri.NewPhysicalResolver(resourceuri.PhysicalRoots{
			Data: config.AppCfg.Storage.DataDir,
		})
		if resolverErr != nil {
			log.Warn("failed to create resource resolver for image intelligence:", resolverErr)
		} else {
			b.resourceResolver = resolver
		}
	}

	if b.resourceResolver != nil {
		b.imageIntelligence = imageintelligence.NewImageIntelligenceFactory(b.visionSvc, b.imagegenSvc, b.providerRegistry, b.resourceResolver, b.artifactRuntime.Service).Build()
	}

	var workspaceSAF workspace.SAFBridge
	if b.bootstrap != nil && b.bootstrap.AndroidNativeBridge() != nil {
		workspaceSAF = newWorkspaceSAFBridge(b.bootstrap.AndroidNativeBridge())
	}
	if config.AppCfg != nil && config.AppCfg.Storage.DataDir != "" {
		b.workspaceRegistry, b.workspaceService, b.workspaceGitHandler, err = buildWorkspaceServices(config.AppCfg.Storage.DataDir, b.resourceResolver, b.ctx.DB, workspaceSAF, nil)
		if err != nil {
			return fmt.Errorf("initialize workspace services: %w", err)
		}
	}
	if b.bootstrap != nil {
		b.mediaService = buildMediaService(b.bootstrap.RuntimeHost(), config.AppCfg.Storage.DataDir, b.resourceResolver, b.workspaceService)
		chatlocalmodel.SetGlobalRuntimeHost(b.bootstrap.RuntimeHost())
		if b.mediaService != nil {
			chatlocalmodel.SetGlobalMediaMaterializer(b.mediaService.Materializer())
		}
	}

	if config.AppCfg != nil && config.AppCfg.Providers.Browser.Enabled {
		b.browserProvider, err = buildProductionBrowserProvider(config.AppCfg, b.bootstrap)
		if err != nil {
			return fmt.Errorf("browser provider init failed: %w", err)
		}
	} else {
		b.browserProvider = browser.NewDisabledProvider()
	}
	return nil
}
