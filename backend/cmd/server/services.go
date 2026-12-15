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
	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/extension"
	"github.com/u-ai/backend/internal/extension/kernel"
	extensionmcp "github.com/u-ai/backend/internal/extension/kernel/mcp"
	mcpservice "github.com/u-ai/backend/internal/extension/mcpruntime/service"
	"github.com/u-ai/backend/internal/extensioncontext"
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
	Reconciliation               *mindruntime.ReconciliationEngine
	VoiceEntry                   *interaction.VoiceEntry
	Extension                    *extension.Runtime
	KernelContainer              *kernel.Container
	KernelRecoveryError          error
	Temporal                     *temporal.Service
	CanonicalStdioFactory        *extensionmcp.CanonicalStdioFactory
	CanonicalStdioRegistry       *extensionmcp.CanonicalStdioRegistry
	CanonicalRemoteRegistry      *extensionmcp.CanonicalRemoteRegistry
	CanonicalStdioCaller         *CanonicalStdioCaller
	MCPRuntime                   *mcpservice.Runtime
	DesktopInstanceStore         *security.DesktopInstanceStore
	RuntimeOrchestrator          RuntimeOrchestrator
	RecoveryDescriptor           *interaction.RecoveryDescriptorService
	PauseResumeService           *interaction.PauseResumeService
	BackgroundTaskCoordinator    *interaction.BackgroundTaskCoordinator
	MultiAgentCoordinator        *interaction.MultiAgentCoordinator
	WorkbenchTaskTracker         interaction.InteractionTracker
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
	if err := b.buildDesktopInstanceAndRecovery(); err != nil {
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
	if err := wireDeviceMeshAndStartup(services, b.ctx, config.AppCfg, b.extensionRuntime, b.kernelContainer, b.meshHub, b.pendingInvocationManager, b.pendingTaskManager, b.taskOwnershipBinding, b.agentAdminController, b.nativeMultiAgent, b.multiAgentCoordinator, b.codingAllocator, b.codingReviewer, b.ownedWorkerPort, b.kernelMemQuerySvc, b.kernelChatAppender, b.kernelConvReader, b.kernelConversationCreator, b.kernelProjectAdapter, b.kernelTurnController, b.kernelCharReader, b.rsiRuntime, b.tracker, b.entry, b.defaultCharProvider, b.chatSvc, b.artifactRuntime, b.memoryConsumers, b.workspaceService, b.kernelRecoveryErr, b.runtimeProfile, b.usageStore, b.reflectionMemoryAdapter); err != nil {
		return nil, err
	}
	return services, nil
}

func (b *appServicesBuilder) buildDesktopInstanceAndRecovery() error {
	if config.AppCfg != nil && strings.TrimSpace(config.AppCfg.Storage.DataDir) != "" && (config.AppCfg.Security.Mode == "local_single_user" || b.runtimeProfile.IsDeviceAgent()) {
		store, err := security.NewDesktopInstanceStore(config.AppCfg.Storage.DataDir)
		if err != nil {
			return fmt.Errorf("initialize desktop instance store: %w", err)
		}
		b.desktopInstanceStore = store
	}
	if b.extensionRuntime != nil && b.extensionRuntime.Kernel != nil {
		if err := b.extensionRuntime.Kernel.RecoverPackageOperations(context.Background()); err != nil {
			b.kernelRecoveryErr = err
		}
	}
	if b.kernelContainer != nil {
		if err := b.kernelContainer.Recover(context.Background()); err != nil {
			b.kernelRecoveryErr = errors.Join(b.kernelRecoveryErr, err)
		}
	}
	if b.artifactRuntime != nil && b.kernelContainer != nil && b.kernelContainer.EventService != nil {
		b.artifactRuntime.SetEventPublisher(b.kernelContainer.EventService)
	}
	if b.chatSvc != nil && b.artifactRuntime != nil {
		resolver := &chatArtifactAdapter{resolver: b.artifactRuntime.Resolver}
		b.chatSvc.SetArtifactResolver(resolver)
		chat.SetGlobalArtifactResolver(resolver)
		if b.artifactRuntime.Service != nil {
			b.chatSvc.SetArtifactImporter(b.artifactRuntime.Service)
		}
	}
	return nil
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
