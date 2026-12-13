package kernel

import (
	"context"
	"fmt"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/extension_center"
	kernelmcp "github.com/u-ai/backend/internal/extension/kernel/mcp"
	kernelmcpinstaller "github.com/u-ai/backend/internal/extension/kernel/mcp/installer"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/scriptruntime/commandenv"
	"github.com/u-ai/backend/pkg/util"
	"os"
	"path/filepath"
	"strings"
)

func (s *kernelBuildState) buildProviderRouterAndAcquisition() error {
	b := s.builder
	db := s.db
	supervisor := s.supervisor
	capabilityProviderRegistry := s.capabilityProviderRegistry
	capabilityService := s.capabilityService
	adapterRegistry := s.adapterRegistry
	instRepo := s.instRepo
	defRepo := s.defRepo
	enablementService := s.enablementService
	agentSkillCatalog := s.agentSkillCatalog
	lifecycleMgr := s.lifecycleMgr
	packageArtifactStoreAdapter := s.packageArtifactStoreAdapter
	packageRepoAdapter := s.packageRepoAdapter
	providerInstanceReconciler := s.providerInstanceReconciler
	toolRegistry := s.toolRegistry
	nodeResolver := s.nodeResolver
	executionKernel := s.executionKernel
	pluginServices := s.pluginServices
	initCtx := s.initCtx
	var err error

	providerInvocationService := capability.NewProviderInvocationService(capabilityService, adapterRegistry)
	kernelProviderInvoker := NewKernelProviderInvoker(providerInvocationService)

	var receiptStore providerrouter.ReceiptStore
	if db != nil {
		receiptStore, err = providerrouter.NewSQLiteReceiptStore(db)
		if err != nil {
			return fmt.Errorf("kernel: build provider receipt store: %w", err)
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
		return fmt.Errorf("kernel: build provider router: %w", err)
	}
	serviceFirstDispatcher := providerrouter.NewServiceFirstDispatcher(execution.NewRuntimeDispatchDelegate(executionKernel.Dispatcher), providerRouter)
	executionKernel.Dispatcher.SetServiceFirstDispatcher(serviceFirstDispatcher)

	businessCallerAdapter, err := providerrouter.NewBusinessCallerAdapter(
		providerRouter,
		kernelProviderDirectCaller{inner: kernelProviderInvoker},
	)
	if err != nil {
		return fmt.Errorf("kernel: build provider business caller adapter: %w", err)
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

	canonicalPackageInstaller := newAcquisitionPackageInstaller(func() *Container { return s.builtContainer })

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
		return err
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
		return fmt.Errorf("kernel: create installer registry: %w", err)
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
		ProviderLifecycle: s.providerLifecycle,
	})
	if err != nil {
		return fmt.Errorf("kernel: create acquisition service: %w", err)
	}
	acquisitionBridge := acquisition.NewAgentCapabilityBridge(acquisitionService)
	if err := acquisition.RegisterAcquisitionTools(initCtx, toolRegistry); err != nil {
		return fmt.Errorf("kernel: register acquisition tools: %w", err)
	}

	s.providerInvocationService = providerInvocationService
	s.kernelProviderInvoker = kernelProviderInvoker
	s.receiptStore = receiptStore
	s.providerRouter = providerRouter
	s.serviceFirstDispatcher = serviceFirstDispatcher
	s.businessCallerAdapter = businessCallerAdapter
	s.routedProviderInvoker = routedProviderInvoker
	s.pluginChannelProviders = pluginChannelProviders
	s.capabilityChannelResolver = capabilityChannelResolver
	s.acquisitionSourceRegistry = acquisitionSourceRegistry
	s.mcpLifecycle = mcpLifecycle
	s.modelGatewayBridge = modelGatewayBridge
	s.workshopPort = workshopPort
	s.mcpInstallPort = mcpInstallPort
	s.mcpToolSync = mcpToolSync
	s.canonicalSkillPort = canonicalSkillPort
	s.skillInstallPort = skillInstallPort
	s.acquisitionInstallerRegistry = acquisitionInstallerRegistry
	s.provisionedInstaller = provisionedInstaller
	s.acquisitionService = acquisitionService
	s.acquisitionBridge = acquisitionBridge
	s.extensionCenterCardProvider = extensionCenterCardProvider
	s.extensionCenterService = extensionCenterService
	return nil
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

type kernelArtifactStoreAdapter struct {
	store *PackageArtifactStore
}

type kernelArtifactRegistryAdapter struct {
	repo *PackageRepository
}
