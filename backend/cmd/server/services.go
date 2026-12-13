// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/agentpermission"
	"github.com/u-ai/backend/internal/agentplatform"
	"github.com/u-ai/backend/internal/agentrun"
	"github.com/u-ai/backend/internal/attention"
	"github.com/u-ai/backend/internal/browser"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/chat"
	_ "github.com/u-ai/backend/internal/chat/localmodel/mnn"
	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/desktoppet/behavior"
	"github.com/u-ai/backend/internal/desktoppet/behavior/adapters"
	"github.com/u-ai/backend/internal/desktoppet/behavior/events"
	"github.com/u-ai/backend/internal/desktoppet/installation"
	"github.com/u-ai/backend/internal/desktoppet/installation/coordinator"
	installationprojection "github.com/u-ai/backend/internal/desktoppet/installation/projection"
	installationrecovery "github.com/u-ai/backend/internal/desktoppet/installation/recovery"
	"github.com/u-ai/backend/internal/desktoppet/readiness"
	"github.com/u-ai/backend/internal/desktoppet/release"
	"github.com/u-ai/backend/internal/desktoppet/release/importer"
	releaseworker "github.com/u-ai/backend/internal/desktoppet/release/worker"
	"github.com/u-ai/backend/internal/desktoppet/runtime"
	runtimev1 "github.com/u-ai/backend/internal/desktoppet/runtime/protocol/v1"
	desktoppetsecurity "github.com/u-ai/backend/internal/desktoppet/security"
	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/gamemode"
	"github.com/u-ai/backend/internal/extension"
	"github.com/u-ai/backend/internal/extension/kernel"
	extensionmcp "github.com/u-ai/backend/internal/extension/kernel/mcp"
	mcpservice "github.com/u-ai/backend/internal/extension/mcpruntime/service"
	"github.com/u-ai/backend/internal/extensioncontext"
	"github.com/u-ai/backend/internal/gamehost/management"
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
	"github.com/u-ai/backend/internal/reminder"
	"github.com/u-ai/backend/internal/runtimeorchestrator"
	"github.com/u-ai/backend/internal/runtimeprofile"
	syncpkg "github.com/u-ai/backend/internal/sync"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/system/dataportability"
	"github.com/u-ai/backend/internal/temporal"
	"github.com/u-ai/backend/internal/vision"
	"github.com/u-ai/backend/internal/workspace"
	workspacegit "github.com/u-ai/backend/internal/workspace/git"
	"github.com/u-ai/backend/pkg/app"
	"gorm.io/gorm"
	"strings"
	"sync"
	"time"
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
	b := &appServicesBuilder{
		ctx:            ctx,
		graphSvc:       graphSvc,
		bootstrap:      bootstrap,
		runtimeProfile: runtimeProfile,
		policy:         policy,
	}
	if err := b.buildCoreFoundation(); err != nil {
		return nil, err
	}
	if err := b.buildImageAndWorkspaceServices(); err != nil {
		return nil, err
	}
	if err := b.buildMCPPreface(); err != nil {
		return nil, err
	}
	if err := b.buildKernelContainer(); err != nil {
		return nil, err
	}
	if err := b.finalizeKernelServices(); err != nil {
		return nil, err
	}
	if err := b.buildInteractionRuntime(); err != nil {
		return nil, err
	}
	if err := b.buildRSIAndUnifiedEntry(); err != nil {
		return nil, err
	}
	if err := b.buildRecoveryAndMCPBindings(); err != nil {
		return nil, err
	}
	if err := b.buildDesktopPetInstallationReleaseRecovery(); err != nil {
		return nil, err
	}
	if err := b.buildBehaviorAndSync(); err != nil {
		return nil, err
	}
	if err := b.buildNotificationAndAgentPlatform(); err != nil {
		return nil, err
	}
	services := b.assemble()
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
	if err := wireDeviceMeshAndStartup(services, b.ctx, config.AppCfg, b.extensionRuntime, b.kernelContainer, b.meshHub, b.pendingInvocationManager, b.pendingTaskManager, b.taskOwnershipBinding, b.agentAdminController, b.nativeMultiAgent, b.multiAgentCoordinator, b.codingAllocator, b.codingReviewer, b.ownedWorkerPort, b.kernelMemQuerySvc, b.kernelChatAppender, b.kernelConvReader, b.kernelConversationCreator, b.kernelProjectAdapter, b.kernelTurnController, b.kernelCharReader, b.rsiRuntime, b.tracker, b.entry, b.defaultCharProvider, b.chatSvc, b.artifactRuntime, b.memoryConsumers, b.workspaceService, b.behaviorMeshPublisher, b.bootstrapTicketRepo, b.runtimeV1Facade, b.kernelRecoveryErr, b.runtimeProfile, b.usageStore, b.reflectionMemoryAdapter); err != nil {
		return nil, err
	}
	return services, nil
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
