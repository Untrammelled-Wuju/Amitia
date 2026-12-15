package kernel

import (
	"context"
	"fmt"
	appconfig "github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/extension/kernel/dependency"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/extension/kernel/secret"
	"github.com/u-ai/backend/internal/extension/kernel/trusted_service"
	"github.com/u-ai/backend/internal/extension/kernel/wasm_runtime"
	"log"
	"path/filepath"
)

func (s *kernelBuildState) buildStorageFoundation() error {
	b := s.builder
	ctx := s.ctx
	nodeResolver := s.nodeResolver

	store, err := b.buildStore(ctx)
	if err != nil {
		return err
	}

	db := store.DB()

	tm := sqlite.NewTransactionManager(db)

	defRepo := sqlite.NewDefinitionRepository(db)
	instRepo := sqlite.NewInstallationRepository(db)
	runtimeRepo := sqlite.NewRuntimeRepository(db)
	moduleRepo := sqlite.NewModuleRepository(db)
	extensionStateStore := sqlite.NewExtensionStateStore(db)
	extensionDeviceStateStore := sqlite.NewExtensionDeviceStateStore(db)
	extensionDeviceLeaseStore := sqlite.NewExtensionDeviceLeaseStore(db)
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
		return err
	}

	s.store = store
	s.db = db
	s.tm = tm
	s.defRepo = defRepo
	s.instRepo = instRepo
	s.runtimeRepo = runtimeRepo
	s.moduleRepo = moduleRepo
	s.extensionStateStore = extensionStateStore
	s.extensionDeviceStateStore = extensionDeviceStateStore
	s.extensionDeviceLeaseStore = extensionDeviceLeaseStore
	s.contribRepo = contribRepo
	s.opRepo = opRepo
	s.scopeRepo = scopeRepo
	s.permRepo = permRepo
	s.resourceRepo = resourceRepo
	s.stateStore = stateStore
	s.enablementResolver = enablementResolver
	s.enablementService = enablementService
	s.permDefRegistry = permDefRegistry
	s.permSnapshotStore = permSnapshotStore
	s.permBroker = permBroker
	s.scopeStore = scopeStore
	s.relationChecker = relationChecker
	s.scopeEvaluator = scopeEvaluator
	s.scopeManager = scopeManager
	s.candidateProvider = candidateProvider
	s.dependencyResolver = dependencyResolver
	s.supervisor = supervisor
	s.wasmModuleMgr = wasmModuleMgr
	s.wasmFactory = wasmFactory
	s.wasmHostGateway = wasmHostGateway
	s.wasmDefRepo = wasmDefRepo
	s.trustedSupervisor = trustedSupervisor
	s.defProvider = defProvider
	s.trustedFactory = trustedFactory
	s.pluginActivation = pluginActivation
	return nil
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
