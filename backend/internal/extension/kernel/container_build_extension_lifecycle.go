package kernel

import (
	"fmt"
	appconfig "github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/extension/kernel/amitiax"
	"github.com/u-ai/backend/internal/extension/kernel/canary"
	"github.com/u-ai/backend/internal/extension/kernel/desktop"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/developer_console"
	"github.com/u-ai/backend/internal/extension/kernel/extension_center"
	"github.com/u-ai/backend/internal/extension/kernel/extension_detail"
	"github.com/u-ai/backend/internal/extension/kernel/migration"
	"github.com/u-ai/backend/internal/extension/kernel/package_distribution"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"
)

func (s *kernelBuildState) buildExtensionCenterAndLifecycle() error {
	b := s.builder
	ctx := s.ctx
	db := s.db
	nodeResolver := s.nodeResolver
	defRepo := s.defRepo
	instRepo := s.instRepo
	moduleRepo := s.moduleRepo
	contribRepo := s.contribRepo
	runtimeRepo := s.runtimeRepo
	packageRepo := s.packageRepo
	packageTrustRepo := s.packageTrustRepo
	trustService := s.trustService
	permRepo := s.permRepo
	permDefRegistry := s.permDefRegistry
	permBroker := s.permBroker
	scopeManager := s.scopeManager
	executionKernel := s.executionKernel
	uiHostNotifier := s.uiHostNotifier
	extensionCenterCardProvider := s.extensionCenterCardProvider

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
		return fmt.Errorf("kernel: replay package trust mutations: %w", err)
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
		return fmt.Errorf("kernel: load extension generations: %w", err)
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

	s.desktopHost = desktopHost
	s.packageDistribution = packageDistribution
	s.extensionDetailService = extensionDetailService
	s.desktopActionBridge = desktopActionBridge
	s.desktopAPI = desktopAPI
	s.amitiaxInstaller = amitiaxInstaller
	s.devModeStore = devModeStore
	s.devModeRegistry = devModeRegistry
	s.devModePipeline = devModePipeline
	s.devModePreserver = devModePreserver
	s.devModeReloader = devModeReloader
	s.devModeSessions = devModeSessions
	s.devConsoleRepo = devConsoleRepo
	s.aggregators = aggregators
	s.devConsoleSvc = devConsoleSvc
	s.devConsoleHandler = devConsoleHandler
	s.rollbackRepo = rollbackRepo
	s.journalMgr = journalMgr
	s.rollbackPointStore = rollbackPointStore
	s.generationMgr = generationMgr
	s.sideEffectAssessor = sideEffectAssessor
	s.updateMigrationExecutor = updateMigrationExecutor
	s.rollbackPlanner = rollbackPlanner
	s.rollbackExecutorV2 = rollbackExecutorV2
	s.recoveryMgr = recoveryMgr
	s.migrationRepo = migrationRepo
	s.migrationGraphResolver = migrationGraphResolver
	s.migrationPlanner = migrationPlanner
	s.migrationSnapshotMgr = migrationSnapshotMgr
	s.migrationCheckpointMgr = migrationCheckpointMgr
	s.migrationValidator = migrationValidator
	s.migrationExecutor = migrationExecutor
	s.canaryRepo = canaryRepo
	s.canaryStageMgr = canaryStageMgr
	s.canaryRouter = canaryRouter
	s.canaryHealthCollector = canaryHealthCollector
	s.canaryHealthEvaluator = canaryHealthEvaluator
	s.canaryCohortResolver = canaryCohortResolver
	s.canaryShadowMgr = canaryShadowMgr
	s.canaryOwnershipResolver = canaryOwnershipResolver
	return nil
}
