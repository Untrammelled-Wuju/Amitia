package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/agentpermission"
	"github.com/u-ai/backend/internal/attention"
	"github.com/u-ai/backend/internal/belief"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/delivery"
	kernelexecution "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/skill"
	"github.com/u-ai/backend/internal/extension/mcpruntime"
	"github.com/u-ai/backend/internal/extensioncontext"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/migration"
	"github.com/u-ai/backend/internal/mindruntime"
	newoutbox "github.com/u-ai/backend/internal/outbox"
	"github.com/u-ai/backend/internal/personality"
	"github.com/u-ai/backend/internal/pipelinecheckpoint"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/psyche/appraisal"
	"github.com/u-ai/backend/internal/psyche/budget"
	"github.com/u-ai/backend/internal/queue"
	"github.com/u-ai/backend/internal/safety"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/temporal"
	"github.com/u-ai/backend/log"
)

func (b *appServicesBuilder) buildInteractionRuntime() error {
	if b.toolFacade == nil {
		panic("kernel container did not construct ToolFacade")
	}
	if agentSkills := b.kernelContainer.AgentSkillRuntime; agentSkills != nil {
		b.toolFacade.SetSkillResourceHandler(agentSkills)
	}
	if b.kernelContainer.AgentSkillRuntime != nil && b.bootstrap != nil {
		if host := b.bootstrap.RuntimeHost(); host != nil {
			nodeEnvResolver := b.bootstrap.NodeEnvironmentResolver()
			interpResolver, interpErr := skill.NewScriptInterpreterResolver(skill.InterpreterResolveContext{
				NodeResolver:    nodeEnvResolver,
				CommandResolver: b.commandResolver,
			})
			if interpErr == nil {
				scriptRuntime := skill.NewScriptRuntime(skill.ScriptRuntimeDeps{
					InterpreterResolver: interpResolver,
					ProcessSupervisor:   host.Processes(),
				})
				b.kernelContainer.AgentSkillRuntime.SetScriptRuntime(scriptRuntime)
				b.toolFacade.SetRunSkillScriptHandler(b.kernelContainer.AgentSkillRuntime)
			} else {
				log.Warn("failed to create skill script interpreter resolver: ", interpErr)
			}
		}
	}
	extensionContextProvider := newKernelExtensionContextProvider(b.toolFacade)
	if setter, ok := interface{}(b.chatSvc).(interface {
		SetExtensionContextProvider(extensioncontext.Provider)
	}); ok {
		setter.SetExtensionContextProvider(extensionContextProvider)
	}
	actionMaterializer := interaction.NewActionMaterializer(b.toolFacade)
	actionDispatcher := interaction.NewActionDispatcher(b.toolFacade)
	observationBuilder := interaction.NewObservationBuilder()
	b.chatSvc.SetActionMaterializer(&actionMaterializer)
	b.chatSvc.SetActionDispatcher(actionDispatcher)
	b.chatSvc.SetObservationBuilder(observationBuilder)
	b.goalRegistry = decision.NewGoalRegistry()
	goalProgressService := interaction.NewGoalProgressService(b.goalRegistry)
	continuationService := interaction.NewContinuationService(b.goalRegistry)
	b.chatSvc.SetGoalProgressService(goalProgressService)
	b.chatSvc.SetContinuationService(continuationService)
	if b.kernelContainer.DevConsoleService != nil {
		b.kernelContainer.DevConsoleService.SetToolFacadeProvider(b.toolFacade.Counters())
	}
	if b.kernelContainer.HookService != nil {
		b.toolFacade.SetHookService(b.kernelContainer.HookService)
		b.chatSvc.SetHookInvoker(chat.NewHookAdapter(b.kernelContainer.HookService))
	}
	parallelTurns := 16
	if config.AppCfg.Chat.AgentMaxParallelTurns > 0 {
		parallelTurns = config.AppCfg.Chat.AgentMaxParallelTurns
	}
	b.tracker = interaction.NewSQLiteInteractionTracker(b.ctx.DB)
	if err := b.tracker.InitSchema(); err != nil {
		log.Error("failed to init interaction tracker schema:", err)
		panic("failed to init interaction tracker schema")
	}
	b.newOutboxStore = newoutbox.NewSQLiteOutboxStore(b.ctx.DB, newoutbox.DefaultOutboxStoreConfig())
	if err := b.ctx.DB.AutoMigrate(&newoutbox.OutboxRecordModel{}, &newoutbox.DeadLetterRecordModel{}); err != nil {
		log.Error("failed to init outbox store schema:", err)
		panic("failed to init outbox store schema")
	}
	b.runtimeQueue = queue.NewSQLiteRuntimeQueueStore(b.ctx.DB)
	b.deliveryStore = delivery.NewSQLiteDeliveryStore(b.ctx.DB)
	if b.kernelContainer.ChannelResolver == nil {
		log.Error("kernel capability channel resolver is not configured")
		panic("kernel capability channel resolver is not configured")
	}
	b.deliveryWorker = delivery.NewWorker(b.deliveryStore, b.kernelContainer.ChannelResolver, delivery.DefaultWorkerConfig())
	b.deliveryAdapter = &chatDeliveryAdapter{store: b.deliveryStore}
	b.chatSvc.SetDeliveryStore(b.deliveryAdapter)
	if err := b.runtimeQueue.InitSchema(); err != nil {
		log.Error("failed to init runtime queue schema:", err)
		panic("failed to init runtime queue schema")
	}

	dispatchedPublisher := newoutbox.NewDispatchedPublisher(newoutbox.LogOnlyPublisher())

	b.newOutboxWorker = newoutbox.NewWorker(b.newOutboxStore, dispatchedPublisher, newoutbox.DefaultWorkerConfig())

	interactionPublisher := &noopPublisher{}
	dispatchedPublisher.Register("interaction.completed", interactionPublisher)
	dispatchedPublisher.Register("interaction.state_changed", interactionPublisher)
	dispatchedPublisher.Register("interaction.runtime_assembled", interactionPublisher)

	b.reflectionMemoryAdapter = &reflectionMemoryServiceAdapter{}
	reflectionPublisher := interaction.NewReflectionMemoryPublisher(b.reflectionMemoryAdapter, nil)
	dispatchedPublisher.Register(interaction.ReflectionCandidateApprovedEventType, reflectionPublisher)
	dispatchedPublisher.Register(interaction.ReflectionMemoryAbstractionEventType, reflectionPublisher)
	b.orch = interaction.NewRuntimeContextService(b.tracker, parallelTurns)
	if b.temporalSvc.FeatureFlags().RelationshipTimeEnabled {
	}
	runtimeRegistry := newRuntimeContextLoaderRegistry(b.ctx, b.charRepo, extensionContextProvider, b.memoryConsumers.Beliefs, b.temporalSvc)
	b.runtimePipeline = interaction.NewRuntimePipeline(runtimeRegistry, interaction.NewPathClassifier(), interaction.NewTokenBudgetManager(2400))
	b.runtimePipeline.SetPersonalityCompiler(personality.NewCompiler(personality.DefaultCompilerConfig()))
	return nil
}

func (b *appServicesBuilder) buildRSIAndUnifiedEntry() error {
	var err error
	safetyRepository := safety.NewRepository(b.ctx.DB)
	b.runtimePipeline.SetSafetyPolicyReader(safetyRepository)
	b.runtimePipeline.SetSafetyIncidentRecorder(safetyRepository)
	b.runtimePipeline.SetBeliefResolver(belief.ResolveBelief)
	b.runtimePipeline.SetAppraisalEngine(appraisal.NewEngine(appraisal.DefaultAppraisalConfig()))
	b.runtimePipeline.SetBudgetController(budget.NewBudgetController(0.5))
	b.runtimePipeline.SetGoalRegistry(b.goalRegistry)
	b.runtimePipeline.SetDecisionLayer(decision.DefaultCandidateRegistry(), decision.DefaultArbitrationLayer())
	b.orch.SetRuntimePipeline(b.runtimePipeline)

	reflectionOutboxAdapter := &reflectionOutboxServiceAdapter{store: b.newOutboxStore}
	reflectionRunConfig := mindruntime.DefaultReflectionRunConfig()
	reflectionRunConfig.EnableImprovementProposals = true
	b.reflectionService = interaction.NewReflectionService(
		interaction.WithReflectionTriggerConfig(mindruntime.DefaultReflectionTriggerConfig()),
		interaction.WithReflectionRunConfig(reflectionRunConfig),
		interaction.WithReflectionApprovalConfig(mindruntime.DefaultReflectionApprovalConfig()),
		interaction.WithReflectionSupervisorConfig(mindruntime.DefaultSupervisorConfig()),
		interaction.WithReflectionOutbox(reflectionOutboxAdapter),
		interaction.WithReflectionEvidenceReader(interaction.NewTaskExperienceEvidenceReader(&trackerTaskExperienceSource{tracker: b.tracker})),
	)
	b.chatSvc.SetReflectionProcessor(b.reflectionService)
	if err := migration.ValidateModels(b.ctx.DB, &RSICampaignRecord{}, &RSIMetaStateRecord{}, &interaction.EvolutionGoalRecord{}, &interaction.EvolutionCandidateRecord{}, &interaction.EvolutionTrialRecord{}, &interaction.EvolutionSearchTraceRecord{}); err != nil {
		return fmt.Errorf("initialize rsi database schema: %w", err)
	}
	b.evolutionStore = interaction.NewEvolutionStore()
	b.evolutionWorkspace, err = interaction.NewPersistentEvolutionBuildWorkspace(b.ctx.DB)
	if err != nil {
		return fmt.Errorf("initialize rsi artifact workspace: %w", err)
	}
	b.championTable = promotionlifecycle.NewChampionTable()
	b.breakerTable = promotionlifecycle.NewBreakerTable()
	b.mutationJournal = chat.NewMutationJournal()
	b.settingsCatalog = coresystem.NewSettingsCatalog()
	b.rsiRuntime = newRSIOrchestrator(b.ctx.DB, b.reflectionService, b.evolutionStore, b.evolutionWorkspace, b.championTable, b.breakerTable, b.mutationJournal, nil, b.workspaceService, b.kernelContainer)
	b.rsiRuntime.SetSettingsCatalog(b.settingsCatalog)
	if b.rsiRuntime.initializationError != nil {
		return fmt.Errorf("initialize rsi orchestrator: %w", b.rsiRuntime.initializationError)
	}
	if err := b.rsiRuntime.WireRuntimeConsumers(); err != nil {
		return fmt.Errorf("wire rsi setting consumers: %w", err)
	}
	var rsiNodeBin string
	if b.nodeResolver != nil {
		if env, resolveErr := b.nodeResolver.Resolve(context.Background()); resolveErr == nil {
			rsiNodeBin = env.NodeBinary
		}
	}
	if err := b.rsiRuntime.WireProductionEvaluatorWithDeps(b.knowledgeSvc, rsiNodeBin); err != nil {
		return fmt.Errorf("wire rsi production evaluator: %w", err)
	}
	// 知识检索与 RSI 共享同一个 StrategyCandidateLoader：晋升绑定写入的 active
	// 策略立即成为知识检索稳定快照来源，不再各自持有互不相干的 loader。
	b.knowledgeSvc.SetKnowledgeSearchStrategySource(b.rsiRuntime.StrategyLoader())
	// context.prompt 与知识检索共用同一权威 StrategyCandidateLoader：晋升绑定
	// 写入的 active 专属策略立即成为生产 prompt 组装的预算来源。消费者探针在
	// 下方真实 chat 服务装配处注册，未注册前 loader 对专属目标 fail-closed。
	if setter, ok := interface{}(b.chatSvc).(interface {
		SetPromptAssemblyPolicySource(interaction.PromptAssemblyPolicySource)
	}); ok {
		setter.SetPromptAssemblyPolicySource(b.rsiRuntime.StrategyLoader())
	}
	b.rsiRuntime.SetStrategyConsumerVerifier(rsiStrategyConsumerVerifier{o: b.rsiRuntime})
	b.rsiRuntime.SetResearchGateway(newModelGatewayAdapter(b.chatSvc))
	b.rsiRuntime.SetReflectionSubmitter(b.reflectionMemoryAdapter.SubmitReflectionCandidate)
	b.reflectionService.SetImprovementProposalEnqueuer(&reflectionOpportunityBridge{runner: b.rsiRuntime.CampaignRunner()})

	b.defaultCharProvider = &defaultCharacterProvider{repo: b.charRepo}
	resolver := interaction.NewScopeResolverWithDefaultChar(interaction.NewConversationScopeBindingLookup(b.ctx.DB), b.defaultCharProvider)
	b.accessPolicy = agentpermission.NewService(b.ctx.DB)
	b.attentionService = attention.NewService(b.ctx.DB)
	if b.kernelContainer != nil && b.kernelContainer.ApprovalBroker != nil {
		b.kernelContainer.ApprovalBroker.AddObservers(func(request kernelexecution.ApprovalRequest) error {
			payload, err := json.Marshal(map[string]any{"toolName": request.ToolName, "riskLevel": request.RiskLevel, "conversationId": request.ConversationID})
			if err != nil {
				return err
			}
			_, err = b.attentionService.Check(context.Background(), attention.CheckInput{
				SpaceID: request.SpaceID, ConversationID: request.ConversationID,
				SourceKind: "approval", SourceID: request.ID, EventKind: "confirmation",
				IdempotencyKey: "approval:" + request.ID, PayloadJSON: string(payload),
			})
			return err
		}, nil)
	}
	b.entry = interaction.NewUnifiedEntry(b.orch, resolver, temporal.SystemClock{})
	return nil
}

func (b *appServicesBuilder) buildRecoveryAndMCPBindings() error {
	b.entry.SetAccessService(b.accessPolicy)
	if b.kernelContainer != nil && b.kernelContainer.GameHost != nil {
		b.kernelContainer.GameHost.SetAgentWakeupPort(&gameHostAgentWakeupAdapter{entry: b.entry, defaultCharacterProvider: b.defaultCharProvider})
	}
	if b.kernelContainer != nil && b.kernelContainer.ExecutionService != nil {
		b.entry.SetExecutionService(b.kernelContainer.ExecutionService)
	}
	b.reconciliationEngine = mindruntime.NewReconciliationEngine(mindruntime.DefaultReconciliationConfig())
	if b.kernelContainer != nil && b.kernelContainer.RuntimeObservability != nil {
		b.kernelContainer.RuntimeObservability.SetDB(b.ctx.DB)
		b.kernelContainer.RuntimeObservability.SetReconciliation(b.reconciliationEngine)
	}
	if err := mindruntime.RegisterRuntimeReconciliationCheckers(b.reconciliationEngine, b.ctx.DB); err != nil {
		log.Warn("reconciliation checkers registration warning: ", err)
	}
	pipelineMgr := pipelinecheckpoint.New(b.ctx.DB)
	goalReader := interaction.NewGoalRecoveryReaderAdapter(b.goalRegistry)
	taskReader := interaction.NewTaskRecoveryReaderAdapter(b.kernelContainer.TaskRuntimeService)
	wfReader := interaction.NewWorkflowRecoveryReaderAdapter(b.kernelContainer.WorkflowExecutor)
	invReader := interaction.NewInvocationRecoveryReaderAdapter(b.kernelContainer.ObservabilityStore)
	pipeReader := interaction.NewPipelineRecoveryReaderAdapter(pipelineMgr)
	recoveryValidator := interaction.NewRecoveryDescriptorValidator(goalReader, taskReader, wfReader, invReader, pipeReader)
	recoveryBuilder := interaction.NewRecoveryDescriptorBuilder(goalReader, taskReader, wfReader, invReader, pipeReader)
	b.recoveryDescriptor = interaction.NewRecoveryDescriptorService(b.tracker, recoveryBuilder, recoveryValidator)
	b.pauseResumeService = interaction.NewPauseResumeService(b.tracker)
	b.backgroundTaskCoordinator = interaction.NewBackgroundTaskCoordinator(b.tracker, b.recoveryDescriptor, b.kernelContainer.TaskRuntimeService)
	_ = b.backgroundTaskCoordinator
	_ = b.pauseResumeService
	b.ownedWorkerPort = &ownedWorkerEnginePort{}
	b.codingAllocator = &codingWorkerWorktreeAllocator{git: b.workspaceGitHandler, localDeviceID: b.kernelRuntimeIdentity.DeviceID.String()}
	ownedWorkerRunner := newOwnedMultiAgentWorkerRunner(b.ownedWorkerPort, b.tracker)
	ownedWorkerRunner.agentRuns = b.agentRunService
	ownedWorkerRunner.usageStore = b.usageStore
	b.multiAgentCoordinator = interaction.NewMultiAgentCoordinator(b.tracker, b.goalRegistry, b.recoveryDescriptor, interaction.NewCodingWorktreeWorkerRunner(ownedWorkerRunner, b.codingAllocator), b.pauseResumeService, interaction.DefaultMultiAgentPolicy())
	b.nativeMultiAgent = &chatMultiAgentRuntime{coordinator: b.multiAgentCoordinator, tracker: b.tracker, goals: b.goalRegistry, agentRuns: b.agentRunService}
	b.codingReviewer = &codingWorktreeReviewerService{git: b.workspaceGitHandler, localDeviceID: b.kernelRuntimeIdentity.DeviceID.String()}
	b.nativeMultiAgent.worktreeReviewer = b.codingReviewer
	b.nativeMultiAgent.terminalReader = newCodingTaskTerminalReader()
	registerAgentReconciliation(b.reconciliationEngine, b.goalRegistry, b.kernelContainer, b.recoveryDescriptor)
	b.voiceEntry = interaction.NewVoiceEntry(b.entry)
	if err := b.deliveryStore.InitSchema(); err != nil {
		log.Error("failed to init delivery store schema:", err)
		panic("failed to init delivery store schema")
	}
	mcpDuplicateStore := mcp.NewDuplicateStore(b.ctx.DB)
	b.kernelContainer.MCPDuplicateProvider = &mcpDuplicateMetricAdapter{store: mcpDuplicateStore}
	canonicalMCPCaller := NewCanonicalMCPCaller(b.canonicalStdioRegistry, b.canonicalRemoteRegistry)
	b.kernelContainer.WireMCPAdapter(makeKernelMCPCaller(canonicalMCPCaller), makeKernelMCPHealth(canonicalMCPCaller), nil)
	b.desktopPetDataDir = mcpDataDirectory(b.ctx)
	return nil
}
