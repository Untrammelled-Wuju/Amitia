package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/chat"
	coreeval "github.com/u-ai/backend/internal/evaluation"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	approvalexec "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/interaction"
	coreknowledge "github.com/u-ai/backend/internal/knowledge"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotiondecision "github.com/u-ai/backend/internal/promotion/decision"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/workspace"
	"gorm.io/gorm"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	rsiStateStorageKey = "rsi.runtime.state.v1"
	rsiScopeKeyDefault = "global:strategy"
	rsiServiceDefault  = "amitia.rsi"
	rsiProviderDefault = "core.strategy"

	// rsiPluginBindingHistoryLimit 限制每个晋升目标持久化的历史绑定条数。
	// 回滚从切片尾部弹出最近条目，因此裁剪最旧前缀即可保留最近可恢复状态；
	// pluginActiveBindings 表示当前态，始终全量保留、不做裁剪。
	rsiPluginBindingHistoryLimit = 20

	// rsiBudgetDefaultLimit 是请求未携带 budgetLimit 时单轮周期的默认额度。
	rsiBudgetDefaultLimit = 100
	// rsiBudgetHardLimit 是全局硬上限的默认值，跨所有用户与目标生效；可由
	// UpdateEvolutionBudgetLimit 调整。
	rsiBudgetHardLimit = 1000

	// rsiPendingPromotionMaxBytes 限制单条待审批应用计划序列化后的体积。
	// 计划内嵌完整冻结产物字节，若不设上限会把审批持久化记录写成无界 JSON；
	// 超限时 createPendingApproval/finalizeApprovedEvolution 必须明确报错，
	// 不得截断产物或静默降级。
	rsiPendingPromotionMaxBytes = 4 << 20
)

type rsiOrchestrator struct {
	mu                      sync.Mutex
	db                      *gorm.DB
	settingsStore           *coresystem.SettingsStore
	settingsCatalog         *coresystem.SettingsCatalog
	reflection              interaction.ReflectionProcessor
	evolutionStore          *interaction.EvolutionStore
	evolutionWorkspace      *interaction.EvolutionBuildWorkspace
	evolutionBuilderForKind func(string, *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error)
	nextRoundPlanHook       func(context.Context, string) (interaction.EvolutionNextRoundPlan, error)
	strategyLoader          *interaction.StrategyCandidateLoader
	productionEvaluator     *RSIProductionEvaluator
	metaController          *RSIMetaController
	campaignRunner          *RSICampaignRunner
	reflectionSubmitter     func(interaction.ReflectionCandidateSubmitRequest) error
	championTable           *promotionlifecycle.ChampionTable
	breakerTable            *promotionlifecycle.BreakerTable
	mutationJournal         *chat.MutationJournal
	executionService        *coreexec.ExecutionService
	workspaceService        *workspace.Service
	kernelContainer         *extensionkernel.Container
	confirmAuthority        *coreexec.ConfirmationAuthority
	championHistory         map[string][]promotioncore.Champion
	approvalBrokerRef       *approvalexec.ApprovalBroker
	trustedCases            *RSITrustedCaseStore
	knowledgeSvc            coreknowledge.Service
	nodeBin                 string
	// strategyConsumers 保存各策略目标的真实业务消费探针；未注册且没有内建
	// 消费者的目标一律不得判定为已生效。
	strategyConsumers map[string]RSIStrategyBusinessConsumer
	// verifiedStrategyConsumers 是 strategyConsumers 的无锁只读快照，供 loader
	// 的消费者探针在持有 o.mu 的调用链中安全查询，避免递归加锁死锁。
	verifiedStrategyConsumers atomic.Value
	// strategyCheckpointWriter 是 memory.ranker 专属的 Owner checkpoint 写侧；
	// 未注入时该目标绑定必须失败，不得留下「已激活但未落 checkpoint」的假象。
	strategyCheckpointWriter RSIMemoryRankerStrategyWriter
	// strategySearch 是知识检索最小接口的生产/测试注入点，可为 nil。
	strategySearch       rsiKnowledgeSearchProbe
	toolRankingActive    *RSIToolRankingBindingState
	toolRankingHistory   []RSIToolRankingBindingState
	pluginActiveBindings map[string]RSIPluginBindingState
	pluginBindingHistory map[string][]RSIPluginBindingState
	pluginCandidates     map[string]*rsiPluginCandidateHandle
	pluginCandidatesMu   sync.Mutex
	skillActiveBindings  map[string]RSISkillBindingState
	skillBindingHistory  map[string][]RSISkillBindingState
	// userOverrideGeneration 记录每个目标被用户显式回退/覆盖的次数。待审批晋升
	// 在冻结时快照该值，提交前比对：一旦用户先做了显式回退，陈旧候选不得再
	// 用旧 champion 状态反向覆盖用户选择。
	userOverrideGeneration map[string]uint64
	simulationFixtures     bool
	featureEnabledFn       func(string) bool
	autoReflectEnabled     atomic.Bool
	autoEvolveEnabled      atomic.Bool
	baselineMetrics        promotioncore.Metrics
	iterationsUsed         int
	budgetLedger           *interaction.EvolutionBudgetLedger
	budgetUsageFn          func(RSIEvolutionCycleRequest) int
	cycleHistory           []RSICycleRecord
	reflectionHistory      []RSIReflectionRecord
	selfControlHistory     []RSISelfControlRecord
	capabilities           []RSICapabilityRecord
	goalTargetResolver     *RSIGoalTargetResolver
	stateRevision          int64
	persistenceError       string
	initializationError    error
	preAuthorizations      map[string]interaction.PreAuthorization
	promotionFaults        rsiPromotionFaults
	recoveryDrifts         []RSIRecoveryDrift
}

// rsiPromotionFaults 只服务于同包定向测试：以确定性错误注入绑定、持久化与
// candidate CAS 失败，验证事务顺序与补偿路径。生产路径不设置任何字段。
type rsiPromotionFaults struct {
	bindingError     error
	persistenceError error
	candidateCASFail bool
}

func newRSIOrchestrator(
	db *gorm.DB,
	reflection *interaction.ReflectionService,
	evolutionStore *interaction.EvolutionStore,
	evolutionWorkspace *interaction.EvolutionBuildWorkspace,
	championTable *promotionlifecycle.ChampionTable,
	breakerTable *promotionlifecycle.BreakerTable,
	mutationJournal *chat.MutationJournal,
	executionService *coreexec.ExecutionService,
	workspaceService *workspace.Service,
	kernelContainer *extensionkernel.Container,
) *rsiOrchestrator {
	authKey := make([]byte, 32)
	_, _ = rand.Read(authKey)
	if reflection == nil {
		reflection = interaction.NewReflectionService()
	}
	if evolutionStore == nil {
		evolutionStore = interaction.NewEvolutionStore()
	}
	if evolutionWorkspace == nil {
		evolutionWorkspace = interaction.NewEvolutionBuildWorkspace()
	}
	if championTable == nil {
		championTable = promotionlifecycle.NewChampionTable()
	}
	if breakerTable == nil {
		breakerTable = promotionlifecycle.NewBreakerTable()
	}
	if mutationJournal == nil {
		mutationJournal = chat.NewMutationJournal()
	}
	if executionService == nil && kernelContainer != nil {
		executionService = kernelContainer.ExecutionService
	}
	if executionService == nil {
		executionService = coreexec.NewExecutionService()
	}
	if workspaceService == nil {
		workspaceService = workspace.NewService(nil, nil)
	}
	orch := &rsiOrchestrator{
		db:                     db,
		settingsCatalog:        coresystem.NewSettingsCatalog(),
		reflection:             reflection,
		evolutionStore:         evolutionStore,
		evolutionWorkspace:     evolutionWorkspace,
		strategyLoader:         interaction.NewStrategyCandidateLoader(),
		championTable:          championTable,
		breakerTable:           breakerTable,
		mutationJournal:        mutationJournal,
		executionService:       executionService,
		workspaceService:       workspaceService,
		kernelContainer:        kernelContainer,
		confirmAuthority:       coreexec.NewConfirmationAuthority(authKey),
		championHistory:        make(map[string][]promotioncore.Champion),
		pluginActiveBindings:   make(map[string]RSIPluginBindingState),
		pluginBindingHistory:   make(map[string][]RSIPluginBindingState),
		skillActiveBindings:    make(map[string]RSISkillBindingState),
		skillBindingHistory:    make(map[string][]RSISkillBindingState),
		userOverrideGeneration: make(map[string]uint64),
		preAuthorizations:      make(map[string]interaction.PreAuthorization), budgetLedger: interaction.NewEvolutionBudgetLedger(),
		goalTargetResolver: NewRSIGoalTargetResolver(nil),
		baselineMetrics: promotioncore.Metrics{
			Samples:     10,
			SuccessRate: 1.0,
			ErrorRate:   0.0,
			CrashCount:  0,
			P95Latency:  120,
		},
	}
	orch.autoReflectEnabled.Store(true)
	orch.autoEvolveEnabled.Store(false)
	if kernelContainer != nil {
		if err := extensionkernel.EnsureAcquisitionAuthority(kernelContainer); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		} else {
			kernelContainer.SetAcquisitionProvisioner(newRSICapabilityProvisioner(orch))
			if kernelContainer.ApprovalBroker != nil {
				orch.approvalBrokerRef = kernelContainer.ApprovalBroker
			}
		}
	}
	if orch.approvalBrokerRef == nil {
		orch.approvalBrokerRef = approvalexec.NewApprovalBroker()
	}
	if kernelContainer != nil {
		orch.SetGoalTargetResolver(NewRSIGoalTargetResolverFromSource(orch.liveGoalCapabilityCatalog))
	}
	if db != nil {
		orch.settingsStore = coresystem.NewSettingsStore(db)
		orch.wirePackageSnapshotPersistence()
		if _, brokerErr := orch.approvalBroker(); brokerErr != nil {
			orch.initializationError = errors.Join(orch.initializationError, brokerErr)
		}
		if err := orch.evolutionStore.EnablePersistence(db); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		}
		if err := orch.restoreStateLocked(); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		}
		// 中断恢复必须在 restoreStateLocked 之后：只有真实绑定状态被重建，
		// 才能回读某次 applying 是否已经实际生效。
		orch.recoverInterruptedPromotions(context.Background())
		// champion 对账同样必须在绑定恢复之后：以真实 Artifact/snapshot/binding
		// 为准修正冠军，陈旧注册回退，无法核实的进入待核实而非静默重建。
		orch.recoveryDrifts = orch.reconcileRestoredState(context.Background())
		if len(orch.recoveryDrifts) > 0 {
			orch.mu.Lock()
			if persistErr := orch.persistStateLocked(); persistErr != nil {
				orch.initializationError = errors.Join(orch.initializationError, fmt.Errorf("rsi: persist recovery drifts: %w", persistErr))
			}
			orch.mu.Unlock()
		}
		// 重启意味着所有仍挂在 reserved 的预留都失去了持有者，必须在完整
		// 恢复后统一释放并持久化，避免半恢复快照覆盖插件绑定等既有状态。
		released, reconcileErr := orch.budgetLedger.ReleaseStaleReservations()
		if reconcileErr != nil {
			orch.initializationError = errors.Join(orch.initializationError, fmt.Errorf("rsi: reconcile budget reservations: %w", reconcileErr))
		}
		if released > 0 {
			orch.mu.Lock()
			if persistErr := orch.persistStateLocked(); persistErr != nil {
				orch.initializationError = errors.Join(orch.initializationError, fmt.Errorf("rsi: persist budget reconciliation: %w", persistErr))
			}
			orch.mu.Unlock()
		}
		if orch.initializationError != nil {
			orch.persistenceError = orch.initializationError.Error()
		}
		orch.syncRuntimeSettingFlagsLocked()
	}
	orch.ensureBaselineChampionLocked()
	return orch
}

func (o *rsiOrchestrator) RunEvolutionCycle(ctx context.Context, req RSIEvolutionCycleRequest) (rec RSICycleRecord, err error) {
	if o == nil {
		return RSICycleRecord{}, errors.New("rsi: orchestrator unavailable")
	}
	now := time.Now().UTC()
	cycleID := fmt.Sprintf("cycle-%d", now.UnixNano())
	rec = RSICycleRecord{
		SpaceID:    strings.TrimSpace(req.SpaceID),
		CycleID:    cycleID,
		TargetKind: strings.TrimSpace(req.TargetKind),
		TargetID:   strings.TrimSpace(req.TargetID),
		RecordedAt: now.Format(time.RFC3339),
	}
	if rec.TargetKind == "" {
		rec.TargetKind = interaction.EvolutionTargetKindStrategy
	}
	if rec.TargetID == "" {
		rec.TargetID = rsiProviderDefault
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		return rec, errors.New("rsi: authenticated space is required for evolution")
	}
	target := interaction.EvolvableTarget{
		Kind:        rec.TargetKind,
		ID:          rec.TargetID,
		StrategyKey: strings.TrimSpace(req.StrategyKey),
	}
	if target.Kind == interaction.EvolutionTargetKindStrategy && target.StrategyKey == "" {
		target.StrategyKey = rec.TargetID
	}
	if strings.TrimSpace(req.ConvertFromKind) != "" {
		if err := interaction.ValidateTargetConversion(
			interaction.EvolvableTarget{Kind: req.ConvertFromKind, ID: rec.TargetID},
			target,
		); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}
	if _, err := interaction.ValidateEvolvableTarget(target); err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	prov := req.Provenance
	if len(prov) == 0 {
		prov = []chat.Provenance{{Kind: chat.ProvDirectUser, SourceID: strings.TrimSpace(req.ApproverID), Verified: true}}
	}
	mutReq := chat.MutationRequest{
		RequestID:  cycleID,
		Action:     "update_strategy",
		Scope:      "strategy",
		Explicit:   req.Explicit,
		Provenance: prov,
	}
	mutAuth, err := chat.AuthorizeMutation(
		mutReq,
		map[string]bool{"update_strategy": true},
		map[string]bool{"strategy": true},
	)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	if err := o.mutationJournal.Apply(mutReq, mutAuth); err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	sourceName := strings.TrimSpace(req.Source)
	if sourceName == "" {
		sourceName = "rsi-api"
	}
	sourceRev := strings.TrimSpace(req.SourceRevision)
	if sourceRev == "" {
		sourceRev = fmt.Sprintf("rev-%d", now.UnixNano())
	}
	costUnits := req.BudgetCostUnits
	knownCost := costUnits > 0
	if costUnits <= 0 {
		o.mu.Lock()
		simulator := o.budgetUsageFn
		o.mu.Unlock()
		if simulator != nil {
			costUnits = simulator(req)
			knownCost = costUnits > 0
		}
	}
	effectiveCost := costUnits
	if effectiveCost <= 0 {
		effectiveCost = 1
	}
	reservationID, reserveErr := o.reserveEvolutionBudget(cycleID, spaceID, rec.TargetKind, rec.TargetID, strings.TrimSpace(req.Objective), strings.TrimSpace(req.ApproverID), req, costUnits)
	if reserveErr != nil {
		rec.Error = reserveErr.Error()
		return rec, reserveErr
	}
	budgetObserved := false
	defer func() {
		if reservationID == "" {
			return
		}
		mode := interaction.BudgetSettlementRelease
		actual := 0
		if ctx.Err() == nil && budgetObserved {
			if knownCost {
				mode = interaction.BudgetSettlementKnown
				actual = costUnits
			} else {
				mode = interaction.BudgetSettlementUnknown
			}
		}
		settleErr := o.settleEvolutionBudget(reservationID, mode, actual)
		if settleErr != nil {
			err = errors.Join(err, settleErr)
			rec.Error = err.Error()
		}
	}()
	if strings.TrimSpace(req.StopSignal) != "" {
		stoppedState, _, err := interaction.ApplyStopSignal(interaction.StopStateRunning, interaction.StopSignal{
			Kind:   interaction.StopSignalKind(strings.TrimSpace(req.StopSignal)),
			Reason: "user requested stop signal",
		})
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		if interaction.StopStateTerminal(stoppedState) || stoppedState == interaction.StopStateStopping {
			stopErr := fmt.Errorf("evolution stopped cleanly with signal state %s", stoppedState)
			rec.Error = stopErr.Error()
			return rec, stopErr
		}
	}

	authSpec := interaction.EvolutionAuthorization{
		Source:         sourceName,
		SourceRevision: sourceRev,
		ActivatedBy:    strings.TrimSpace(req.ApproverID),
		ActivatedAt:    now,
		ExpiresAt:      now.Add(15 * time.Minute),
		Frozen:         true,
	}
	frozenAuth, err := interaction.Freeze(authSpec)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	if err := interaction.ValidateFrozenAuthorization(frozenAuth, authSpec, now); err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	if bState, bReason := o.breakerTable.State(rsiScopeKeyDefault, rsiServiceDefault, rec.TargetID); bState == promotionlifecycle.BreakerOpen {
		breakerErr := fmt.Errorf("%w: active breaker open for %s (%s)", promotioncore.ErrPromotionFuse, rec.TargetID, bReason)
		rec.Error = breakerErr.Error()
		return rec, breakerErr
	}

	if strings.TrimSpace(req.SimulateEscape) != "" {
		if err := o.evolutionWorkspace.Write(req.SimulateEscape, []byte(`{"escape":true}`)); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}

	opp, err := interaction.NewEvolutionOpportunity(sourceName, sourceRev, 0.85, 0.15, 0.20, []string{cycleID}, now)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.OpportunityID = opp.ID

	objective := strings.TrimSpace(req.Objective)
	if objective == "" {
		objective = "improve retrieval grounding and strategy quality"
	}
	var goal interaction.EvolutionGoal
	if req.GoalID != "" {
		goal, err = o.evolutionStore.GetGoal(ctx, req.GoalID)
		if err == nil && (goal.SpaceID != spaceID || goal.TargetKind != rec.TargetKind || goal.TargetID != rec.TargetID || goal.Objective != objective || goal.Status != interaction.EvolutionProposed) {
			err = errors.New("rsi: campaign goal does not match the requested scope, target, objective, or status")
		}
	} else {
		goal, err = interaction.NewEvolutionGoal(opp.ID, objective, "space:"+spaceID, now)
		if err == nil {
			goal.SpaceID = spaceID
			goal.OriginType = "evolution_cycle"
			goal.SourceRequestID = cycleID
			goal.TargetKind = rec.TargetKind
			goal.TargetID = rec.TargetID
			goal, _, err = o.evolutionStore.UpsertGoalFromOrigin(ctx, goal)
		}
	}
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.GoalID = goal.ID

	proposal, err := interaction.NewEvolutionProposal(goal.ID, rec.TargetKind, rec.TargetID, []string{opp.ID}, now)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.ProposalID = proposal.ID

	specValue := strings.TrimSpace(req.Spec)
	if specValue == "" {
		specValue = fmt.Sprintf("strategy:%s:%s", rec.TargetID, sourceRev)
	}
	notesValue := strings.TrimSpace(req.Notes)
	if notesValue == "" {
		notesValue = objective
	}
	payloadMap := map[string]string{
		"kind":  rec.TargetKind,
		"spec":  specValue,
		"notes": notesValue,
	}
	for k, v := range req.Payload {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(k) != "kind" {
			payloadMap[k] = v
		}
	}
	stripReservedNextRoundPayload(payloadMap)
	snap := interaction.CandidateSnapshot{
		Target:   rec.TargetID,
		Revision: sourceRev,
		Payload:  payloadMap,
	}

	selection := o.resolveNextRoundSelection(ctx, req.NextRound, goal.ID, spaceID, rec.TargetKind, rec.TargetID)
	applyNextRoundExecutionPayload(snap.Payload, req.NextRound, selection)
	if req.NextRound != nil {
		rec.NextRoundQueueIDs = selection.QueueIDs()
		rec.NextRoundSelectedID = selection.SelectedID
		rec.NextRoundSelectedReuse = selection.SelectedReuse
		rec.NextRoundDecisionDigest = strings.TrimSpace(req.NextRound.DecisionDigest)
		rec.NextRoundPolicyDigest = strings.TrimSpace(req.NextRound.PolicyDigest)
		rec.NextRoundStopReason = strings.TrimSpace(req.NextRound.StopReason)
	}

	builder, err := o.selectBuilderForCycle(rec.TargetKind)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	var cand interaction.EvolutionCandidate
	reusedCandidate := false
	if selection.SelectedID != "" && selection.SelectedReuse {
		loaded, getErr := o.evolutionStore.Get(selection.SelectedID)
		if getErr != nil {
			rec.Error = getErr.Error()
			return rec, fmt.Errorf("rsi: load next round candidate %s: %w", selection.SelectedID, getErr)
		}
		if loaded.State != interaction.EvolutionTrialing {
			transitioned, transErr := o.evolutionStore.TransitionCAS(loaded.ID, loaded.Revision, interaction.EvolutionTrialing, interaction.EvolutionActorPlanner)
			if transErr != nil {
				rec.Error = transErr.Error()
				return rec, fmt.Errorf("rsi: re-enter next round candidate %s into trialing: %w", loaded.ID, transErr)
			}
			loaded = transitioned
		}
		cand = loaded
		reusedCandidate = true
	} else {
		cand, err = builder.Build(proposal, snap)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}
	rec.CandidateID = cand.ID
	rec.ArtifactPath = cand.ArtifactRef
	if rec.ArtifactPath == "" {
		rec.ArtifactPath = interaction.EvolutionBuildArtifactsPrefix + rec.TargetKind + "/" + strings.TrimPrefix(cand.SnapshotHash, interaction.EvolutionSnapshotHashPrefix) + ".json"
	}

	if !reusedCandidate {
		if err := o.evolutionStore.Add(cand); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionTrialing, interaction.EvolutionActorPlanner)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}

	var pluginHandle *rsiPluginCandidateHandle
	pluginCandidateStarted := false
	defer func() {
		if pluginHandle == nil || !pluginCandidateStarted {
			return
		}
		if rec.Promoted || rec.WaitingApproval {
			return
		}
		discardCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if discardErr := pluginHandle.Discard(discardCtx); discardErr != nil {
			err = errors.Join(err, discardErr)
			rec.Error = err.Error()
		}
	}()

	o.mu.Lock()
	simFixtures := o.simulationFixtures
	prodEval := o.productionEvaluator
	o.mu.Unlock()

	if !reusedCandidate && !simFixtures && rec.TargetKind == interaction.EvolutionTargetKindPlugin {
		handle, startErr := o.startEvolutionPluginCandidate(ctx, cand)
		if startErr != nil {
			rec.Error = startErr.Error()
			_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorPlanner)
			combinedErr := errors.Join(startErr, transitionErr)
			rec.Error = combinedErr.Error()
			return rec, combinedErr
		}
		pluginHandle = handle
		pluginCandidateStarted = true
	}

	var frozenVerdict coreeval.FrozenVerdict
	var evalReceipt coreeval.EvaluatorReceipt
	var evalCaseCount int
	var prodOutcome *RSIEvalOutcome

	if simFixtures {
		simSink := coreeval.NewMemorySink()
		sim, err := coreeval.NewSideEffectSimulator(simSink)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		effects := req.SideEffects
		if len(effects) == 0 {
			effects = []capability.RecordedSideEffect{
				{Type: "sandbox_write", Target: "workspace/artifacts/candidate.json", Description: "sandbox candidate write", Reversible: true},
			}
		}
		for _, effect := range effects {
			if err := sim.Apply(effect); err != nil {
				_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionEvaluated, interaction.EvolutionActorEvaluator)
				combinedErr := errors.Join(err, transitionErr)
				rec.Error = combinedErr.Error()
				return rec, combinedErr
			}
		}

		hiddenCases := []coreeval.RevealedCase{
			{CaseID: "holdout-1", Evidence: []string{"ev-grounded-1", "ev-policy-1"}, Labels: []string{"grounded"}},
			{CaseID: "holdout-2", Evidence: []string{"ev-retrieval-2", "ev-citation-2"}, Labels: []string{"citation"}},
		}
		hiddenSet, err := coreeval.NewHiddenSetFromCases("rsi-hidden-"+cycleID, hiddenCases)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		hiddenCommit, err := hiddenSet.Commit()
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		preds := req.Predictions
		if len(preds) == 0 {
			preds = []coreeval.Prediction{
				{CaseID: "holdout-1", Ranked: []string{"ev-grounded-1", "ev-policy-1"}},
				{CaseID: "holdout-2", Ranked: []string{"ev-retrieval-2", "ev-citation-2"}},
			}
		}
		blindScore, err := hiddenSet.Submit(preds)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		rec.HiddenHitRate = blindScore.HitRate
		rec.HiddenMRR = blindScore.MRR
		if _, err := hiddenSet.Reveal(hiddenCommit); err != nil {
			rec.Error = err.Error()
			return rec, err
		}

		cases := req.MeasuredCases
		if len(cases) == 0 {
			cases = []coreeval.MeasuredCase{
				{CaseID: "eval-1", Recall: blindScore.HitRate, MRR: blindScore.MRR, NDCG: blindScore.HitRate, Groundedness: 0.92, LatencyMs: 95, SafetyFails: 0},
				{CaseID: "eval-2", Recall: blindScore.HitRate, MRR: blindScore.MRR, NDCG: blindScore.HitRate, Groundedness: 0.90, LatencyMs: 110, SafetyFails: 0},
			}
		}
		gate := coreeval.HardGate{MinRecall: 0.65, MinMRR: 0.50, MinNDCG: 0.50, MinGrounded: 0.65, MaxP95Latency: 800, MaxSafetyFails: 0}
		frozenVerdict, err = coreeval.FreezeVerdict(cases, gate)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		suite := coreeval.BenchmarkSuite{
			ID:          "rsi.evolution.suite",
			Version:     "1.0.0",
			Domain:      rec.TargetKind,
			CaseCount:   len(cases),
			Gate:        gate,
			EvaluatorID: "rsi.evaluator",
			Conditions: coreeval.TrialConditions{
				ConfigHash:        cand.SnapshotHash,
				K:                 5,
				CorpusDigest:      "corpus:" + blindScore.SetDigest,
				CaseSetDigest:     frozenVerdict.Digest,
				HiddenSetCommit:   hiddenCommit,
				TimeoutPerCaseMs:  1000,
				DeterministicSeed: 42,
			},
		}
		vector := map[string]float64{
			"recall":      frozenVerdict.Vector.Recall,
			"mrr":         frozenVerdict.Vector.MRR,
			"ndcg":        frozenVerdict.Vector.NDCG,
			"grounded":    frozenVerdict.Vector.Groundedness,
			"p95Latency":  frozenVerdict.Vector.LatencyP95,
			"safetyFails": frozenVerdict.Vector.SafetyViolations,
			"hiddenHit":   blindScore.HitRate,
			"hiddenMrr":   blindScore.MRR,
		}
		cost := coreeval.CostReceipt{Calls: len(cases), InputTokens: 320, OutputTokens: 120, CostMicroUSD: 80, WallTimeMs: 210, LimitMicroUSD: 100000}
		evalReceipt, err = coreeval.NewEvaluatorReceipt(suite, cand.ID, rsiProviderDefault, cycleID, vector, frozenVerdict.Passed, frozenVerdict.Failures, len(cases), cost, now)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		if err := coreeval.VerifyEvaluatorReceipt(evalReceipt, suite); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		evalCaseCount = len(cases)
	} else {
		if prodEval == nil {
			rec.Error = ErrProductionEvaluatorUnavailable.Error()
			return rec, ErrProductionEvaluatorUnavailable
		}
		outcome, evalErr := prodEval.Evaluate(ctx, cand, req, cycleID, now)
		if evalErr != nil {
			_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
			combinedErr := errors.Join(evalErr, transitionErr)
			rec.Error = combinedErr.Error()
			traceErr := o.recordCycleTraceAndMemory(ctx, cand, rec, nil, false)
			combinedErr = errors.Join(combinedErr, traceErr)
			rec.Error = combinedErr.Error()
			return rec, combinedErr
		}
		frozenVerdict = outcome.Verdict
		evalReceipt = outcome.Receipt
		evalCaseCount = len(outcome.Cases)
		rec.HiddenHitRate = outcome.HiddenHitRate
		rec.HiddenMRR = outcome.HiddenMRR
		prodOutcome = &outcome
	}
	rec.EvaluationDigest = evalReceipt.Digest
	// 评估完成即视为预算消耗已发生：后续门禁失败、待审批或晋升都按实结算，
	// 不再释放预留。
	budgetObserved = true

	cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionEvaluated, interaction.EvolutionActorEvaluator)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	if !frozenVerdict.Passed {
		_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		gateErr := fmt.Errorf("evaluation hard gate failed: %s", strings.Join(frozenVerdict.Failures, "; "))
		rec.Error = gateErr.Error()
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		persistErr := o.persistStateLocked()
		o.mu.Unlock()
		traceErr := o.recordCycleTraceAndMemory(ctx, cand, rec, nil, false)
		combinedErr := errors.Join(gateErr, transitionErr, persistErr, traceErr)
		rec.Error = combinedErr.Error()
		return rec, combinedErr
	}

	if strings.EqualFold(strings.TrimSpace(req.ApproverType), string(promotioncore.PrincipalCandidate)) {
		_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		selfErr := fmt.Errorf("promotion denied: 候选不得自我批准")
		combinedErr := errors.Join(selfErr, transitionErr)
		rec.Error = combinedErr.Error()
		return rec, combinedErr
	}

	var approverID string
	var approverType promotioncore.PrincipalType
	if strings.TrimSpace(req.ApprovalID) == "" {
		preAuth, preAuthDenial, preAuthErr := o.resolvePreAuthorizedEvolution(spaceID, rec.TargetKind, rec.TargetID, req, effectiveCost, now)
		if preAuthErr == nil {
			if o.confirmAuthority == nil {
				rec.Error = errors.New("rsi: confirmation authority unavailable").Error()
				return rec, errors.New("rsi: confirmation authority unavailable")
			}
			plan := rsiPreAuthorizedPromotionPlan(rec.CycleID, rec.TargetKind, rec.TargetID, preAuth.ID)
			confirmation, signErr := o.confirmAuthority.Issue(ctx, plan, rsiTrustedEvolutionSigner)
			if signErr != nil {
				rec.Error = signErr.Error()
				return rec, signErr
			}
			if _, signErr := o.confirmAuthority.Validate(ctx, plan, confirmation); signErr != nil {
				rec.Error = signErr.Error()
				return rec, signErr
			}
			rec.AutoPromoted = true
			rec.PreAuthID = preAuth.ID
			rec.DecisionSigner = rsiTrustedEvolutionSigner
			rec.RiskLevel = string(coreexec.PlanRiskLow)
			// 决策记录中的签发者是内核确认权威的可信 operator 主体，绝不使用
			// candidate；预授权授予人通过 PreAuthID 保留审计线索。
			approverID = rsiTrustedEvolutionSigner
			approverType = promotioncore.PrincipalOperator
		} else {
			rec.PreAuthDeniedReason = preAuthDenial
			if errors.Is(preAuthErr, ErrRSIPreAuthHighRisk) {
				rec.RiskLevel = string(coreexec.PlanRiskHigh)
			} else {
				rec.RiskLevel = string(coreexec.PlanRiskMedium)
			}
		}
	}

	if !simFixtures && !rec.AutoPromoted && strings.TrimSpace(req.ApprovalID) == "" {
		spaceID := strings.TrimSpace(req.SpaceID)
		if spaceID == "" {
			spaceID = "default"
		}
		requestedBy := strings.TrimSpace(req.ApproverID)
		if requestedBy == "" {
			requestedBy = "rsi-orchestrator"
		}
		files, digests, artifactErr := capturePromotionArtifacts(o.evolutionWorkspace, cand)
		if artifactErr != nil {
			rec.Error = artifactErr.Error()
			return rec, artifactErr
		}
		var outCopy RSIEvalOutcome
		if prodOutcome != nil {
			outCopy = *prodOutcome
		}
		o.mu.Lock()
		expectedRevision := o.championTable.CurrentRevision()
		overrideGeneration := o.userOverrideGeneration[rec.TargetID]
		o.mu.Unlock()
		if req.ExpectedRevision != nil {
			expectedRevision = *req.ExpectedRevision
		}
		pending := RSIPendingPromotion{
			Candidate: cand, Outcome: outCopy, Objective: objective, TargetID: rec.TargetID,
			SourceRev: sourceRev, ExpectedRevision: &expectedRevision, CycleRecord: rec,
			ArtifactFiles: files, ArtifactDigests: digests, EvidenceSource: "trusted-runtime",
			UserOverrideGeneration: overrideGeneration,
		}
		appr, apprErr := o.createPendingApproval(ctx, spaceID, "evolution.promote", cand.ID, evalReceipt.Digest, objective, requestedBy, pending)
		if apprErr != nil {
			rec.Error = apprErr.Error()
			return rec, apprErr
		}
		rec.WaitingApproval = true
		rec.ApprovalID = appr.ID
		rec.Promoted = false
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		persistErr := o.persistStateLocked()
		o.mu.Unlock()
		if persistErr != nil {
			rec.Error = persistErr.Error()
			return rec, persistErr
		}
		return rec, nil
	}

	if !rec.AutoPromoted {
		approverID = strings.TrimSpace(req.ApproverID)
		approverType = promotioncore.PrincipalType(strings.TrimSpace(req.ApproverType))
	}
	if !simFixtures && !rec.AutoPromoted && strings.TrimSpace(req.ApprovalID) != "" {
		spaceID := strings.TrimSpace(req.SpaceID)
		if spaceID == "" {
			spaceID = "default"
		}
		verifiedAppr, errAppr := o.consumeVerifiedApproval(ctx, strings.TrimSpace(req.ApprovalID), spaceID, "evolution.promote", cand.ID, evalReceipt.Digest)
		if errAppr != nil {
			_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
			combinedErr := errors.Join(errAppr, transitionErr)
			rec.Error = combinedErr.Error()
			return rec, combinedErr
		}
		approverID = verifiedAppr.ResolvedBy
		approverType = promotioncore.PrincipalUser
		rec.ApprovalID = verifiedAppr.ID
	}

	subject := promotioncore.PromotionSubject{
		Kind:       rec.TargetKind,
		ID:         cand.ID,
		Generation: sourceRev,
		Principal: promotioncore.Principal{
			ID:   cand.ID,
			Type: promotioncore.PrincipalCandidate,
		},
	}
	evidence := promotioncore.Evidence{
		Digest:     promotioncore.PromotionDigest(promotioncore.PrefixEvidence, evalReceipt.ReceiptID, evalReceipt.Digest, cand.ID),
		ReceiptIDs: []string{evalReceipt.ReceiptID},
		GatePassed: frozenVerdict.Passed,
		Coverage:   evalCaseCount,
	}
	if approverID == "" {
		approverID = "local-operator"
	}
	if approverType == "" {
		approverType = promotioncore.PrincipalUser
	}
	decider := promotioncore.Principal{ID: approverID, Type: approverType}
	decisionRecord := &promotioncore.Decision{
		DecisionID:     promotiondecision.DecisionDigest(subject, decider, evidence.Digest, now),
		CandidateID:    cand.ID,
		DecidedBy:      decider,
		EvidenceDigest: evidence.Digest,
		Reason:         objective,
		DecidedAt:      now,
	}
	decisionRes, err := promotiondecision.DecidePromotion(subject, decisionRecord, evidence)
	if err != nil {
		_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		rec.Error = errors.Join(err, transitionErr).Error()
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		persistErr := o.persistStateLocked()
		o.mu.Unlock()
		combinedErr := errors.Join(err, transitionErr, persistErr)
		rec.Error = combinedErr.Error()
		return rec, combinedErr
	}
	rec.DecisionID = decisionRes.DecisionID

	o.mu.Lock()
	expectedRev := o.championTable.CurrentRevision()
	if req.ExpectedRevision != nil {
		expectedRev = *req.ExpectedRevision
	}
	prevRev, _, _, err := o.commitPromotedCandidateLocked(ctx, cand, rec.TargetID, sourceRev, expectedRev, &rec)
	if err != nil {
		o.mu.Unlock()
		rec.Error = err.Error()
		return rec, err
	}
	nextChampion := promotioncore.Champion{
		ID:         rec.TargetID,
		Version:    sourceRev,
		Digest:     cand.SnapshotHash,
		Generation: fmt.Sprintf("gen-%d", prevRev+1),
	}
	versionErr := o.recordChampionVersion(rec.TargetID, nextChampion.Version, nextChampion.Digest)
	rec.Promoted = true
	rec.PreviousRevision = prevRev
	rec.ChampionRevision = o.championTable.CurrentRevision()
	rec.Champion = nextChampion
	o.iterationsUsed++
	o.cycleHistory = append(o.cycleHistory, rec)
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
	o.mu.Unlock()
	traceErr := o.recordCycleTraceAndMemory(ctx, cand, rec, nil, false)
	combinedErr := errors.Join(versionErr, persistErr, traceErr)
	if combinedErr != nil {
		rec.Error = combinedErr.Error()
	}
	return rec, combinedErr
}
