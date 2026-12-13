package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/desktoppet/behavior"
	"github.com/u-ai/backend/internal/desktoppet/behavior/adapters"
	"github.com/u-ai/backend/internal/desktoppet/behavior/wiring"
	"github.com/u-ai/backend/internal/desktoppet/installation"
	"github.com/u-ai/backend/internal/desktoppet/installation/coordinator"
	installationprojection "github.com/u-ai/backend/internal/desktoppet/installation/projection"
	installationrecovery "github.com/u-ai/backend/internal/desktoppet/installation/recovery"
	desktoppetintegration "github.com/u-ai/backend/internal/desktoppet/integration"
	petpluginboundary "github.com/u-ai/backend/internal/desktoppet/plugin_boundary"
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
	devicemeshagent "github.com/u-ai/backend/internal/devicemesh/agent"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/spaceidentity"
	"github.com/u-ai/backend/log"
	"time"
)

func (b *appServicesBuilder) buildDesktopPetInstallationReleaseRecovery() error {
	var err error
	var ok bool
	b.installationRepo = installation.NewRepository(b.ctx.DB, b.ctx)
	b.installationRepoV2, ok = b.installationRepo.(installation.RepositoryV2)
	if !ok {
		return errors.New("desktop pet installation repository does not implement RepositoryV2")
	}

	runtimeConfig := runtime.DefaultRuntimeConfig()
	runtimeConfig.Enabled = config.AppCfg.DesktopPetRuntime.Enabled && b.policy.DesktopPet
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

	if b.policy.DesktopPet && b.kernelContainer.DeviceRuntimeSessions == nil {
		return errors.New("desktop pet runtime requires kernel DeviceRuntimeSessions authority")
	}
	b.runtimeV1Facade = runtimev1.NewRuntimeFacadeWithDeviceRuntime(b.ctx.DB, &runtimev1.FacadeConfig{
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
	}, b.kernelContainer.DeviceRuntimeSessions)

	runtimeSinkHolder := &runtimeEventSinkHolder{}
	runtimeOutboxSink := runtime.NewOutboxRuntimeEventSink(
		runtime.NewActualStateEventOutbox(b.runtimeV1Facade.StateService().AppendDomainEvent),
	)
	runtimeSinkHolder.Set(runtimeOutboxSink)

	runtimeNotifier := runtimev1.NewRuntimeNotifier(b.runtimeV1Facade.StateService(), b.runtimeV1Facade.Events())
	_ = runtimeNotifier

	b.releaseRepo = releaserepo.NewSQLiteRepository(b.ctx.DB)
	b.releaseStoragePort = releasestorage.NewFileSystemStorage(b.desktopPetDataDir)

	if err := b.releaseStoragePort.Validate(); err != nil {
		return fmt.Errorf("initialize release storage: %w", err)
	}

	b.releaseEventPublisher = release.NewReleaseEventPublisher(b.releaseRepo)
	b.releaseEventOutboxDispatcher = releaseworker.NewEventOutboxDispatcher(
		b.releaseRepo,
		newDesktopPetReleaseEventSink(b.kernelContainer.EventService),
	)
	b.newReleaseService = release.NewReleaseService(b.releaseRepo, b.releaseStoragePort, b.releaseEventPublisher)

	b.pathRegistry = desktoppetsecurity.NewPathRootRegistry()
	if err := desktoppetsecurity.EnsureAllRequiredRoots(b.pathRegistry, config.AppCfg.Storage.DataDir); err != nil {
		return fmt.Errorf("initialize required storage roots: %w", err)
	}
	b.importStagingRepo = desktoppetsecurity.NewImportStagingRepository(b.ctx.DB)

	coordRepo := installation.NewCoordinatorRepoAdapter(b.installationRepoV2)
	coordValidator := &coordinatorReleaseValidator{releases: b.releaseRepo}
	coordStager := installation.NewReleaseStager(b.ctx.DB, b.pathRegistry)
	coordPublisher := &coordinatorRuntimePublisher{facade: b.runtimeV1Facade, installations: coordRepo}
	b.desiredOutboxWorker = installation.NewDesiredStateOutboxWorker(b.installationRepoV2, coordPublisher)
	projectionService := installationprojection.NewService(b.ctx.DB)
	coordProjection := installationprojection.NewCoordinatorAdapter(projectionService)
	b.projectionBridge = installationprojection.NewProjectionBridge(b.ctx.DB, projectionService)
	b.installationCoordinator, err = coordinator.NewCoordinator(coordRepo, coordValidator, coordStager, coordPublisher, coordProjection)
	if err != nil {
		return fmt.Errorf("initialize installation coordinator: %w", err)
	}
	b.petPackageImporter = importer.NewPackageImporterWithJournal(
		b.releaseRepo,
		b.releaseStoragePort,
		importer.NewDefaultPackageValidator(b.pathRegistry, b.importStagingRepo),
		b.pathRegistry,
		b.importStagingRepo,
		releasebuild.NewPublishJournalManager(b.releaseRepo),
	)
	petxReleaseBridge := newPetxAssetReleaseBridge(
		b.kernelContainer.InstallationRepository,
		b.installationRepo,
		b.releaseRepo,
		b.releaseStoragePort,
		b.installationCoordinator,
		string(b.kernelRuntimeIdentity.SpaceID),
		b.kernelRuntimeIdentity.DeviceID.String(),
	)
	petxInstallationCleanupCapability := newPetxInstallationCleanup(
		b.installationRepo,
		b.releaseRepo,
		b.installationCoordinator,
		string(b.kernelRuntimeIdentity.SpaceID),
	)
	petCapabilities := desktoppetintegration.NewProductionCapabilities(desktoppetintegration.ProductionCapabilitiesOptions{
		InstallationRepo:    b.installationRepo,
		ReleaseService:      petxReleaseBridge,
		RuntimeFacade:       desktoppetintegration.NewExistingActionCorrelationPort(),
		RuntimePort:         desktoppetintegration.NewExistingRuntimeCorrelationPort(),
		FloatingWindow:      desktoppetintegration.NewExistingWindowCorrelationPort(),
		InstallationCleanup: petxInstallationCleanupCapability,
	})
	petBoundary, err := petpluginboundary.NewProductionBoundary(
		petpluginboundary.NewContainerSource(b.kernelContainer.ContributionRepository, b.kernelContainer.InstallationRepository),
		petCapabilities,
	)
	if err != nil {
		return fmt.Errorf("initialize desktop pet plugin boundary: %w", err)
	}
	b.kernelContainer.DesktopPetPluginBoundary = petBoundary
	if err := b.extensionRuntime.Kernel.RecoverPackageOperations(context.Background()); err != nil {
		log.Error("package operation recovery failed: ", err)
		log.Warn("Core continuing with package operations quarantined for recovery")
	}
	b.kernelRecoveryErr = b.kernelContainer.Recover(context.Background())

	recoveryRepo := installationrecovery.NewInstallRepoAdapter(b.ctx.DB)
	b.installationRecoveryWorker = installationrecovery.NewRecoveryWorker(recoveryRepo)
	stagingRecoveryPort := installationrecovery.NewProductionStagingRepo(b.ctx.DB, coordStager, b.pathRegistry)
	dbRecoveryPort := installationrecovery.NewProductionDBRepo(b.ctx.DB, b.installationRepoV2)
	runtimeRecoveryPort := installationrecovery.NewProductionRuntimeRepo(b.ctx.DB, b.runtimeV1Facade)
	runtimeFinalizer := installationrecovery.NewProductionRuntimeFinalizer(b.ctx.DB, b.installationRepoV2, b.pathRegistry)
	stagingRecovery := installationrecovery.NewStagingRecovery(b.installationRecoveryWorker, recoveryRepo, stagingRecoveryPort)
	dbRecovery := installationrecovery.NewDBRecovery(b.installationRecoveryWorker, recoveryRepo, dbRecoveryPort)
	runtimeRecovery := installationrecovery.NewRuntimeRecovery(b.installationRecoveryWorker, recoveryRepo, runtimeRecoveryPort, runtimeFinalizer)
	switchRecovery := installationrecovery.NewSwitchRecovery(b.installationRecoveryWorker, recoveryRepo, installationrecovery.NewProductionSwitchRepo(runtimeRecoveryPort))
	b.installationRecoveryWorker.ConfigureRecoveries(stagingRecovery, dbRecovery, runtimeRecovery, switchRecovery, runtimeFinalizer)
	return nil
}

func (b *appServicesBuilder) buildBehaviorAndSync() error {
	var err error
	if config.AppCfg.Security.Mode == "local_single_user" {
		b.desktopInstanceStore, err = security.NewDesktopInstanceStore(config.AppCfg.Storage.DataDir)
		if err != nil {
			return fmt.Errorf("initialize desktop instance store: %w", err)
		}
	}

	b.ownershipGuard = desktoppetsecurity.NewSQLiteOwnershipGuard(b.ctx.DB)

	b.bootstrapTicketRepo = runtime.NewBootstrapTicketRepository(b.ctx.DB)

	v1BehaviorRuntimePort := wiring.NewV1RuntimeActionAdapter(b.runtimeV1Facade)
	v1ActivePetPort := wiring.NewV1ActivePetAdapter(b.installationRepo, b.runtimeV1Facade, b.desktopPetDataDir)
	runtimeStateOwners := make([]string, 0, 2)
	if behaviorSpace, behaviorSpaceErr := spaceidentity.Open(mcpDataDirectory(b.ctx)); behaviorSpaceErr == nil {
		runtimeStateOwners = append(runtimeStateOwners, behaviorSpace.SpaceID())
	}
	if behaviorIdentity, behaviorIdentityErr := devicemeshagent.NewIdentityStore(mcpDataDirectory(b.ctx)).Load(); behaviorIdentityErr == nil {
		runtimeStateOwners = append(runtimeStateOwners, behaviorIdentity.DeviceID.String())
	}
	var runtimeStateDB *sql.DB
	if b.kernelContainer != nil && b.kernelContainer.DeviceRegistry != nil {
		runtimeStateDB = b.kernelContainer.DeviceRegistry.Database()
	}

	behaviorAssembled, assembleErr := wiring.AssembleBehavior(wiring.AssemblyDeps{
		DB:                 b.ctx.DB,
		ActivePetPort:      v1ActivePetPort,
		RuntimeActionPort:  v1BehaviorRuntimePort,
		InstallRepo:        b.installationRepo,
		RuntimeStateDB:     runtimeStateDB,
		RuntimeStateOwners: runtimeStateOwners,
		DataDir:            b.desktopPetDataDir,
		ShadowMode:         false,
		RuntimeCmdOn:       true,
	})
	if assembleErr != nil {
		log.Error("failed to assemble behavior engine: ", assembleErr)
	} else {
		b.behaviorSvc = behaviorAssembled.Service
	}

	var behaviorRuntimeSink *BehaviorRuntimeEventSink
	if behaviorAssembled != nil && behaviorAssembled.Engine != nil {
		behaviorRuntimeSink = NewBehaviorRuntimeEventSink(b.installationRepo, behaviorAssembled.Engine)
		b.runtimeDomainEventConsumer = runtimev1.NewOutboxConsumer(b.ctx.DB, func(eventCtx context.Context, event runtimev1.DomainEventOutbox) error {
			domainEvent, err := runtime.DecodeV1OutboxEvent(event)
			if err != nil {
				return err
			}
			return behaviorRuntimeSink.OnRuntimeEvent(eventCtx, domainEvent)
		})
	}

	b.safeModeCtrl = readiness.NewSafeModeController()

	leaseManager := releasebuild.NewLeaseManager()
	journalManager := releasebuild.NewPublishJournalManager(b.releaseRepo)
	b.releaseRecoveryWorker = release.NewReleaseRecoveryWorker(b.releaseRepo, b.importStagingRepo, leaseManager, journalManager, b.releaseStoragePort, b.releaseEventPublisher)
	_ = b.releaseRecoveryWorker
	_ = b.newReleaseService
	_ = journalManager

	if behaviorAssembled != nil && behaviorAssembled.Engine != nil {
		var behaviorPublisher behavior.BehaviorEventPublisher = adapters.NewEnginePublisher(behaviorAssembled.Engine)
		if b.runtimeProfile == runtimeprofile.ProfileCloudCore {
			b.behaviorMeshPublisher, err = newDesktopPetBehaviorMeshPublisher(b.ctx.DB)
			if err != nil {
				return fmt.Errorf("initialize desktop pet behavior mesh: %w", err)
			}
			behaviorPublisher = b.behaviorMeshPublisher
		}
		b.adapterManager = adapters.NewAdapterManager(
			behaviorPublisher,
			adapters.AdapterManagerOptions{
				Clock: behavior.NewRealClock(),
			},
		)
		if b.behaviorSvc != nil {
			b.behaviorSvc.SetAdapterManager(b.adapterManager)
		}
	}

	b.artifactRuntime.SetEventPublisher(b.kernelContainer.EventService)
	b.chatSvc.SetArtifactResolver(&chatArtifactAdapter{resolver: b.artifactRuntime.Resolver})
	b.chatSvc.SetArtifactImporter(b.artifactRuntime.Service)
	chat.SetGlobalArtifactResolver(&chatArtifactAdapter{resolver: b.artifactRuntime.Resolver})
	return nil
}
