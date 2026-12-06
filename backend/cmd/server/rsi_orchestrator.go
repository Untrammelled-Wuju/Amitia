package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u-ai/backend/internal/chat"
	coredecision "github.com/u-ai/backend/internal/decision"
	coreeval "github.com/u-ai/backend/internal/evaluation"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/interaction"
	coreknowledge "github.com/u-ai/backend/internal/knowledge"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
	"github.com/u-ai/backend/internal/migration"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotiondecision "github.com/u-ai/backend/internal/promotion/decision"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/workspace"
	"gorm.io/gorm"
)

const (
	rsiStateStorageKey = "rsi.runtime.state.v1"
	rsiScopeKeyDefault = "global:strategy"
	rsiServiceDefault  = "amitia.rsi"
	rsiProviderDefault = "core.strategy"
)

type RSIReflectRequest struct {
	Scope       interaction.InteractionScope `json:"scope"`
	Summary     string                       `json:"summary"`
	ToolID      string                       `json:"toolId"`
	Outcome     string                       `json:"outcome"`
	Force       bool                         `json:"force"`
	Observation string                       `json:"observationId"`
}

type RSIReflectionRecord struct {
	ID            string   `json:"id"`
	ScopeKey      string   `json:"scopeKey"`
	Triggered     bool     `json:"triggered"`
	TriggerKinds  []string `json:"triggerKinds,omitempty"`
	Suppressed    bool     `json:"suppressed"`
	TriggerReason string   `json:"triggerReason,omitempty"`
	CandidateID   string   `json:"candidateId,omitempty"`
	Significant   bool     `json:"significant"`
	Approved      bool     `json:"approved"`
	Escalated     bool     `json:"escalated"`
	OutboxEventID string   `json:"outboxEventId,omitempty"`
	Error         string   `json:"error,omitempty"`
	RecordedAt    string   `json:"recordedAt"`
}

type RSIEvolutionCycleRequest struct {
	TargetKind         string                          `json:"targetKind"`
	TargetID           string                          `json:"targetId"`
	Objective          string                          `json:"objective"`
	StrategyKey        string                          `json:"strategyKey"`
	Source             string                          `json:"source"`
	SourceRevision     string                          `json:"sourceRevision"`
	Explicit           bool                            `json:"explicit"`
	Provenance         []chat.Provenance               `json:"provenance"`
	SpaceID            string                          `json:"-"`
	GoalID             string                          `json:"-"`
	ApprovalID         string                          `json:"approvalId,omitempty"`
	ApproverID         string                          `json:"approverId"`
	ApproverType       string                          `json:"approverType"`
	ExpectedRevision   *uint64                         `json:"expectedRevision,omitempty"`
	Spec               string                          `json:"spec"`
	Notes              string                          `json:"notes"`
	Payload            map[string]string               `json:"payload,omitempty"`
	BudgetLimit        int                             `json:"budgetLimit"`
	StopSignal         string                          `json:"stopSignal"`
	SideEffects        []capability.RecordedSideEffect `json:"sideEffects"`
	Predictions        []coreeval.Prediction           `json:"predictions"`
	MeasuredCases      []coreeval.MeasuredCase         `json:"measuredCases"`
	StrategyBenchmarks []StrategyBenchmarkCase         `json:"-"`
	SimulateEscape     string                          `json:"simulateWorkspaceEscape"`
	ConvertFromKind    string                          `json:"convertFromKind"`
}

type RSICycleRecord struct {
	SpaceID          string                 `json:"spaceId"`
	CycleID          string                 `json:"cycleId"`
	OpportunityID    string                 `json:"opportunityId"`
	GoalID           string                 `json:"goalId"`
	ProposalID       string                 `json:"proposalId"`
	CandidateID      string                 `json:"candidateId"`
	TargetKind       string                 `json:"targetKind"`
	TargetID         string                 `json:"targetId"`
	ArtifactPath     string                 `json:"artifactPath"`
	EvaluationDigest string                 `json:"evaluationDigest"`
	HiddenHitRate    float64                `json:"hiddenHitRate"`
	HiddenMRR        float64                `json:"hiddenMrr"`
	DecisionID       string                 `json:"decisionId,omitempty"`
	WaitingApproval  bool                   `json:"waitingApproval,omitempty"`
	ApprovalID       string                 `json:"approvalId,omitempty"`
	Promoted         bool                   `json:"promoted"`
	StrategyBound    bool                   `json:"strategyBound,omitempty"`
	StrategyVersion  string                 `json:"strategyVersion,omitempty"`
	PreviousRevision uint64                 `json:"previousRevision"`
	ChampionRevision uint64                 `json:"championRevision"`
	Champion         promotioncore.Champion `json:"champion,omitempty"`
	Error            string                 `json:"error,omitempty"`
	RecordedAt       string                 `json:"recordedAt"`
}

type RSIObserveRequest struct {
	ScopeKey    string                      `json:"scopeKey"`
	ServiceID   string                      `json:"serviceId"`
	ProviderID  string                      `json:"providerId"`
	HasFallback *bool                       `json:"hasFallback,omitempty"`
	Baseline    *promotioncore.Metrics      `json:"baseline,omitempty"`
	Samples     []promotioncore.Observation `json:"samples"`
}

type RSIBreakerRecord struct {
	ScopeKey   string                          `json:"scopeKey"`
	ServiceID  string                          `json:"serviceId"`
	ProviderID string                          `json:"providerId"`
	State      promotionlifecycle.BreakerState `json:"state"`
	Reason     string                          `json:"reason,omitempty"`
	Opens      uint64                          `json:"opens"`
}

type RSIObserveResponse struct {
	ScopeKey         string                          `json:"scopeKey"`
	ServiceID        string                          `json:"serviceId"`
	ProviderID       string                          `json:"providerId"`
	Metrics          promotioncore.Metrics           `json:"metrics"`
	Regression       promotiondecision.Regression    `json:"regression"`
	Fuse             promotionlifecycle.FuseDecision `json:"fuse"`
	AutoRolledBack   bool                            `json:"autoRolledBack"`
	ChampionRevision uint64                          `json:"championRevision"`
	ActiveChampion   *promotioncore.Champion         `json:"activeChampion,omitempty"`
	BreakerState     RSIBreakerRecord                `json:"breakerState"`
}

type RSIRollbackRequest struct {
	TargetID string `json:"targetId"`
	Reason   string `json:"reason"`
	ActorID  string `json:"actorId"`
}

type RSIRollbackResponse struct {
	PreviousRevision uint64                 `json:"previousRevision"`
	ChampionRevision uint64                 `json:"championRevision"`
	Restored         promotioncore.Champion `json:"restored"`
	Reason           string                 `json:"reason"`
}

type RSIBreakerResetRequest struct {
	ScopeKey   string `json:"scopeKey"`
	ServiceID  string `json:"serviceId"`
	ProviderID string `json:"providerId"`
	Actor      string `json:"actor"`
}

type RSIAcquireCapabilityRequest struct {
	Namespace       string                          `json:"namespace"`
	Name            string                          `json:"name"`
	Version         string                          `json:"version"`
	Capability      string                          `json:"capability"`
	Description     string                          `json:"description"`
	TargetKind      string                          `json:"targetKind,omitempty"`
	SourcePath      string                          `json:"sourcePath,omitempty"`
	ManifestJSON    string                          `json:"manifestJson,omitempty"`
	EntryCode       string                          `json:"entryCode,omitempty"`
	Dependencies    []string                        `json:"dependencies,omitempty"`
	Permissions     []acquisition.CapabilityRequest `json:"permissions,omitempty"`
	Licenses        []string                        `json:"licenses,omitempty"`
	ApprovalID      string                          `json:"approvalId,omitempty"`
	ForceRebuild    bool                            `json:"forceRebuild,omitempty"`
	Workflow        []acquisition.WorkflowNode      `json:"workflow,omitempty"`
	WorkflowInvoker acquisition.NodeInvoker         `json:"-"`
	HarnessInvoker  acquisition.HarnessInvoker      `json:"-"`
	Write           bool                            `json:"write"`
	AuthorID        string                          `json:"authorId"`
	VerifierID      string                          `json:"verifierId"`
	ApproverID      string                          `json:"approverId"`
	PublisherID     string                          `json:"publisherId"`
}

type RSIAcquireCapabilityResponse struct {
	PluginKey          string                     `json:"pluginKey"`
	ReadOnly           bool                       `json:"readOnly"`
	ReusedExisting     bool                       `json:"reusedExisting,omitempty"`
	RegisteredInKernel bool                       `json:"registeredInKernel,omitempty"`
	PublishRequest     acquisition.PublishRequest `json:"publishRequest"`
	ReplaySteps        int                        `json:"replaySteps"`
	ReleaseStatus      string                     `json:"releaseStatus"`
	VersionCount       int                        `json:"versionCount"`
	BuildLog           string                     `json:"buildLog,omitempty"`
	WorkflowOutputs    map[string]string          `json:"workflowOutputs,omitempty"`
}

type RSICapabilityRecord struct {
	PluginKey   string `json:"pluginKey"`
	Capability  string `json:"capability"`
	RequestID   string `json:"requestId"`
	Version     string `json:"version"`
	PublisherID string `json:"publisherId"`
	RecordedAt  string `json:"recordedAt"`
}

type RSIToolRankingBindingState struct {
	Version  string                      `json:"version"`
	Snapshot capability.StrategySnapshot `json:"snapshot"`
	Weights  capability.RankingWeights   `json:"weights"`
}

type RSIPluginBindingState struct {
	HasPrevious     bool   `json:"hasPrevious"`
	CandidateID     string `json:"candidateId,omitempty"`
	TargetID        string `json:"targetId"`
	ArtifactDigest  string `json:"artifactDigest,omitempty"`
	ContractVersion string `json:"contractVersion,omitempty"`
	EntryPoint      string `json:"entryPoint,omitempty"`
	SnapshotHash    string `json:"snapshotHash,omitempty"`
}

type RSIPersistedState struct {
	ChampionSnapshot     promotionlifecycle.ChampionSnapshot `json:"championSnapshot"`
	ChampionHistory      map[string][]promotioncore.Champion `json:"championHistory"`
	Breakers             []RSIBreakerRecord                  `json:"breakers"`
	BaselineMetrics      promotioncore.Metrics               `json:"baselineMetrics"`
	IterationsUsed       int                                 `json:"iterationsUsed"`
	CycleHistory         []RSICycleRecord                    `json:"cycleHistory"`
	ReflectionHistory    []RSIReflectionRecord               `json:"reflectionHistory"`
	SelfControlHistory   []RSISelfControlRecord              `json:"selfControlHistory"`
	Capabilities         []RSICapabilityRecord               `json:"capabilities"`
	ToolRankingActive    *RSIToolRankingBindingState         `json:"toolRankingActive,omitempty"`
	ToolRankingHistory   []RSIToolRankingBindingState        `json:"toolRankingHistory,omitempty"`
	PluginActiveBindings map[string]RSIPluginBindingState    `json:"pluginActiveBindings,omitempty"`
	PluginBindingHistory map[string][]RSIPluginBindingState  `json:"pluginBindingHistory,omitempty"`
}

type RSIStatusResponse struct {
	ScopeLimitations   []string                       `json:"scopeLimitations,omitempty"`
	Ready              bool                           `json:"ready"`
	ChampionRevision   uint64                         `json:"championRevision"`
	Champions          []promotioncore.Champion       `json:"champions"`
	Breakers           []RSIBreakerRecord             `json:"breakers"`
	OpenBreakerCount   *int                           `json:"openBreakerCount"`
	EvolutionCount     int                            `json:"evolutionCount"`
	Goals              []interaction.EvolutionGoal    `json:"goals,omitempty"`
	AutoReflectEnabled bool                           `json:"autoReflectEnabled"`
	AutoEvolveEnabled  bool                           `json:"autoEvolveEnabled"`
	IterationsUsed     *int                           `json:"iterationsUsed"`
	BaselineMetrics    *promotioncore.Metrics         `json:"baselineMetrics"`
	CycleHistory       []RSICycleRecord               `json:"cycleHistory"`
	ReflectionHistory  []RSIReflectionRecord          `json:"reflectionHistory"`
	SelfControlHistory []RSISelfControlRecord         `json:"selfControlHistory"`
	Capabilities       []RSICapabilityRecord          `json:"capabilities"`
	SelfSettings       []RSISelfSettingView           `json:"selfSettings"`
	SettingCatalog     []coresystem.SettingDescriptor `json:"settingCatalog,omitempty"`
	PendingApprovals   []RSIApprovalRecord            `json:"pendingApprovals,omitempty"`
	StateRevision      int64                          `json:"stateRevision"`
	PersistenceError   string                         `json:"persistenceError,omitempty"`
}

type RSIPendingPromotion struct {
	Candidate        interaction.EvolutionCandidate
	Outcome          RSIEvalOutcome
	Objective        string
	TargetID         string
	SourceRev        string
	ExpectedRevision *uint64
	CycleRecord      RSICycleRecord
	ArtifactFiles    map[string][]byte
	ArtifactDigests  map[string]string
	EvidenceSource   string
}

type rsiOrchestrator struct {
	mu                  sync.Mutex
	db                  *gorm.DB
	settingsStore       *coresystem.SettingsStore
	settingsCatalog     *coresystem.SettingsCatalog
	reflection          interaction.ReflectionProcessor
	evolutionStore      *interaction.EvolutionStore
	evolutionWorkspace  *interaction.EvolutionBuildWorkspace
	strategyLoader      *interaction.StrategyCandidateLoader
	productionEvaluator *RSIProductionEvaluator
	metaController      *RSIMetaController
	campaignRunner      *RSICampaignRunner
	reflectionSubmitter func(interaction.ReflectionCandidateSubmitRequest) error
	championTable       *promotionlifecycle.ChampionTable
	breakerTable        *promotionlifecycle.BreakerTable
	mutationJournal     *chat.MutationJournal
	executionService    *coreexec.ExecutionService
	workspaceService    *workspace.Service
	kernelContainer     *extensionkernel.Container
	confirmAuthority    *coreexec.ConfirmationAuthority
	releasePrivateKey   ed25519.PrivateKey
	creationChain       *acquisition.CreationChain
	candidateCatalog    *acquisition.CandidateCatalog
	replayRegistry      *acquisition.ReplayRegistry
	releaseRegistry     *acquisition.ReleaseRegistry
	championHistory      map[string][]promotioncore.Champion
	breakerKeys          map[string]RSIBreakerRecord
	memApprovals         map[string]RSIApprovalRecord
	promotedProviders    map[string]string
	trustedCases         *RSITrustedCaseStore
	knowledgeSvc         coreknowledge.Service
	nodeBin              string
	toolRankingActive    *RSIToolRankingBindingState
	toolRankingHistory   []RSIToolRankingBindingState
	pluginActiveBindings map[string]RSIPluginBindingState
	pluginBindingHistory map[string][]RSIPluginBindingState
	simulationFixtures   bool
	featureEnabledFn    func(string) bool
	autoReflectEnabled  atomic.Bool
	autoEvolveEnabled   atomic.Bool
	baselineMetrics     promotioncore.Metrics
	iterationsUsed      int
	cycleHistory        []RSICycleRecord
	reflectionHistory   []RSIReflectionRecord
	selfControlHistory  []RSISelfControlRecord
	capabilities        []RSICapabilityRecord
	stateRevision       int64
	persistenceError    string
	initializationError error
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
	pubKey, privKey, _ := ed25519.GenerateKey(rand.Reader)
	releaseRegistry, _ := acquisition.NewReleaseRegistry([]acquisition.SigningKey{{ID: "rsi-default", Public: pubKey}})
	orch := &rsiOrchestrator{
		db:                 db,
		settingsCatalog:    coresystem.NewSettingsCatalog(),
		reflection:         reflection,
		evolutionStore:     evolutionStore,
		evolutionWorkspace: evolutionWorkspace,
		strategyLoader:     interaction.NewStrategyCandidateLoader(),
		championTable:      championTable,
		breakerTable:       breakerTable,
		mutationJournal:    mutationJournal,
		executionService:   executionService,
		workspaceService:   workspaceService,
		kernelContainer:    kernelContainer,
		confirmAuthority:   coreexec.NewConfirmationAuthority(authKey),
		releasePrivateKey:  privKey,
		creationChain:      acquisition.NewCreationChain(),
		candidateCatalog:   acquisition.NewCandidateCatalog(),
		replayRegistry:     acquisition.NewReplayRegistry(),
		releaseRegistry:    releaseRegistry,
		championHistory:      make(map[string][]promotioncore.Champion),
		breakerKeys:          make(map[string]RSIBreakerRecord),
		memApprovals:         make(map[string]RSIApprovalRecord),
		promotedProviders:    make(map[string]string),
		pluginActiveBindings: make(map[string]RSIPluginBindingState),
		pluginBindingHistory: make(map[string][]RSIPluginBindingState),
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
	if db != nil {
		orch.settingsStore = coresystem.NewSettingsStore(db)
		if err := migration.ValidateModels(db, &RSIApprovalRecord{}); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		} else if err := db.Model(&RSIApprovalRecord{}).
			Where("action = ? AND status = ? AND promotion_state = ?", "evolution.promote", "approved", "applying").
			Updates(map[string]any{"promotion_state": "unknown", "promotion_error": "rsi: process restarted while promotion was applying; outcome requires verification", "updated_at": time.Now().UTC()}).Error; err != nil {
			orch.initializationError = errors.Join(orch.initializationError, fmt.Errorf("rsi: mark interrupted promotions unknown: %w", err))
		}
		if err := orch.evolutionStore.EnablePersistence(db); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		}
		if err := orch.restoreStateLocked(); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		}
		if orch.initializationError != nil {
			orch.persistenceError = orch.initializationError.Error()
		}
		orch.syncRuntimeSettingFlagsLocked()
	}
	orch.ensureBaselineChampionLocked()
	return orch
}

func (o *rsiOrchestrator) syncRuntimeSettingFlagsLocked() {
	if o.settingsStore == nil {
		return
	}
	if val, rev, err := o.settingsStore.Get("rsi.auto_reflect"); err == nil && rev > 0 && val != "" {
		o.autoReflectEnabled.Store(val == "true")
	}
	if val, rev, err := o.settingsStore.Get("rsi.auto_evolve"); err == nil && rev > 0 && val != "" {
		o.autoEvolveEnabled.Store(val == "true")
	}
}

func (o *rsiOrchestrator) IsAutoReflectEnabled() bool {
	if o == nil {
		return false
	}
	return o.autoReflectEnabled.Load()
}

func (o *rsiOrchestrator) IsAutoEvolveEnabled() bool {
	if o == nil {
		return false
	}
	return o.autoEvolveEnabled.Load()
}

func (o *rsiOrchestrator) WireRuntimeConsumers() error {
	if o == nil || o.settingsCatalog == nil {
		return errors.New("rsi: settings catalog unavailable")
	}
	if err := o.settingsCatalog.RegisterConsumer("rsi.auto_reflect", coresystem.SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			o.autoReflectEnabled.Store(value == "true")
			return nil
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			if o.autoReflectEnabled.Load() {
				return "true", true, nil
			}
			return "false", true, nil
		},
	}); err != nil {
		return err
	}
	if err := o.settingsCatalog.RegisterConsumer("rsi.auto_evolve", coresystem.SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			o.autoEvolveEnabled.Store(value == "true")
			return nil
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			if o.autoEvolveEnabled.Load() {
				return "true", true, nil
			}
			return "false", true, nil
		},
	}); err != nil {
		return err
	}
	o.mu.Lock()
	o.syncRuntimeSettingFlagsLocked()
	o.mu.Unlock()
	return nil
}

func (o *rsiOrchestrator) EnableSimulationFixtures() {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.simulationFixtures = true
	o.mu.Unlock()
}

func wireRSIPluginContractRunner(evaluator *RSIProductionEvaluator, container *extensionkernel.Container) {
	if evaluator == nil || container == nil || container.RuntimeSupervisor == nil || container.CandidateMgr == nil {
		return
	}
	runner := PluginContractRunnerFromVerifier(
		extensionkernel.NewCandidateContractVerificationRunner(container.RuntimeSupervisor, container.CandidateMgr),
	)
	evaluator.pluginContractRunner = func(ctx context.Context, cand interaction.EvolutionCandidate, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		return runPluginContractWithTrustedCases(ctx, cand, req, runner, evaluator.pluginTrustedCases)
	}
}

func (o *rsiOrchestrator) WireProductionEvaluator() error {
	return o.WireProductionEvaluatorWithDeps(nil, "")
}

func (o *rsiOrchestrator) WireProductionEvaluatorWithDeps(knowledgeSvc coreknowledge.Service, nodeBin string) error {
	if o == nil {
		return errors.New("rsi: orchestrator is nil")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.strategyLoader == nil {
		o.strategyLoader = interaction.NewStrategyCandidateLoader()
	}
	if o.trustedCases == nil {
		trustedStore, err := NewRSITrustedCaseStore(o.settingsStore)
		if err != nil {
			return fmt.Errorf("initialize rsi trusted case store: %w", err)
		}
		o.trustedCases = trustedStore
	}
	if cleanedNode := strings.TrimSpace(nodeBin); cleanedNode != "" {
		o.nodeBin = cleanedNode
	}
	if knowledgeSvc != nil {
		o.knowledgeSvc = knowledgeSvc
	}
	o.productionEvaluator = NewRSIProductionEvaluator(o.evolutionWorkspace, o.strategyLoader, o.kernelContainer)
	o.productionEvaluator.candidateStore = o.evolutionStore
	o.productionEvaluator.trustedCases = o.trustedCases
	o.productionEvaluator.pluginTrustedCases = o.trustedCases.PluginCases
	o.productionEvaluator.skillExecution = NewProductionSkillExecutionVerifier(o.nodeBin, o.trustedCases)
	wireRSIPluginContractRunner(o.productionEvaluator, o.kernelContainer)
	capabilityRegistry, err := BuildRSICapabilityCheckerSetWithDeps(knowledgeSvc, o.productionEvaluator.skillExecution)
	if err != nil {
		return fmt.Errorf("initialize rsi capability registry: %w", err)
	}
	o.productionEvaluator.capabilityRegistry = capabilityRegistry
	if o.metaController == nil {
		mc, err := NewRSIMetaController(o.db)
		if err != nil {
			return fmt.Errorf("initialize rsi meta controller: %w", err)
		}
		o.metaController = mc
	}
	if o.campaignRunner == nil {
		cr, err := NewRSICampaignRunner(o.db, o)
		if err != nil {
			return fmt.Errorf("initialize rsi campaign runner: %w", err)
		}
		o.campaignRunner = cr
	}
	if o.campaignRunner != nil && o.campaignRunner.research == nil {
		o.campaignRunner.research = NewRSICampaignResearchExecutor(o.evolutionStore, nil)
	}
	if o.campaignRunner != nil && o.campaignRunner.verifyBusiness == nil && (knowledgeSvc != nil || (o.kernelContainer != nil && (o.kernelContainer.ToolFacade != nil || o.kernelContainer.RuntimeSupervisor != nil))) {
		o.campaignRunner.verifyBusiness = o.verifyCampaignBusiness
	}
	return nil
}

func (o *rsiOrchestrator) TrustedCases() *RSITrustedCaseStore {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.trustedCases
}

func (o *rsiOrchestrator) verifyCampaignBusiness(ctx context.Context, rec RSICampaignRecord, verification RSIApplicationVerification) (string, error) {
	if o == nil {
		return "", errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !verification.Verified {
		return "", errors.New("rsi: application verification is not verified")
	}
	switch strings.ToLower(strings.TrimSpace(rec.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		if strings.TrimSpace(rec.TargetID) == interaction.ToolRankingStrategyTarget {
			if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
				return "", errors.New("rsi: tool ranking policy unavailable for business verification")
			}
			if o.evolutionStore == nil {
				return "", errors.New("rsi: evolution store unavailable for business verification")
			}
			cand, err := o.evolutionStore.Get(verification.CandidateID)
			if err != nil {
				return "", fmt.Errorf("rsi: load tool ranking candidate: %w", err)
			}
			expectedVersion := cand.ID + "@" + cand.TargetRevision
			policy := o.kernelContainer.ToolFacade.RankingPolicy()
			snap := policy.Snapshot()
			if snap.Version != expectedVersion {
				return "", fmt.Errorf("rsi: live ranking policy %q does not match expected %q", snap.Version, expectedVersion)
			}
			_, _, err = policy.Rank(ctx, capability.ClassifyTask("health check"), "health check", []capability.RankCandidate{
				{Tool: capability.ToolDefinition{ID: "probe.tool", Name: "probe.tool", Description: "health check probe"}},
			})
			if err != nil {
				return "", fmt.Errorf("rsi: live tool ranking probe failed: %w", err)
			}
			return "verified:business:tool-ranking:" + snap.Version, nil
		}
		if o.knowledgeSvc == nil {
			return "", fmt.Errorf("rsi: live knowledge service consumer unavailable for strategy %s", rec.TargetID)
		}
		if o.strategyLoader == nil {
			return "", errors.New("rsi: strategy loader unavailable for business verification")
		}
		active, ok := o.strategyLoader.Active(rec.TargetID)
		if !ok || active.Version != verification.ChampionVersion {
			return "", fmt.Errorf("rsi: live strategy version %q does not match verified %q", active.Version, verification.ChampionVersion)
		}
		if _, err := o.knowledgeSvc.Search(ctx, rec.SpaceID, coreknowledge.SearchRequest{
			Query:     "health check",
			Limit:     1,
			SkipTrace: true,
		}); err != nil {
			return "", fmt.Errorf("rsi: live knowledge strategy probe failed: %w", err)
		}
		return "verified:business:strategy:" + active.Version, nil
	case interaction.EvolutionTargetKindSkill:
		if o.evolutionStore == nil || o.evolutionWorkspace == nil {
			return "", errors.New("rsi: evolution workspace unavailable for skill verification")
		}
		cand, err := o.evolutionStore.Get(rec.LastCandidateID)
		if err != nil {
			return "", fmt.Errorf("rsi: load promoted skill candidate: %w", err)
		}
		if err := interaction.ValidateCandidateArtifact(o.evolutionWorkspace, cand); err != nil {
			return "", fmt.Errorf("rsi: verify live skill artifact: %w", err)
		}
		return "verified:business:skill:" + cand.ID, nil
	case interaction.EvolutionTargetKindPlugin:
		if o.kernelContainer == nil || o.kernelContainer.CapabilityProviders == nil {
			return "", errors.New("rsi: capability provider registry unavailable for business verification")
		}
		instances := o.kernelContainer.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(rec.TargetID))
		for _, inst := range instances {
			if string(inst.RuntimeID) == rec.LastCandidateID && inst.Health == capability.HealthReady && inst.Availability == capability.ProviderAvailabilityAvailable {
				if _, ok := o.kernelContainer.CapabilityProviders.GetByID(inst.ProviderID); !ok {
					return "", fmt.Errorf("rsi: promoted provider definition %s missing", inst.ProviderID)
				}
				return "verified:business:plugin:" + string(inst.ProviderID), nil
			}
		}
		return "", fmt.Errorf("rsi: live ready provider instance not found for capability %s candidate %s", rec.TargetID, rec.LastCandidateID)
	default:
		return "", fmt.Errorf("rsi: unsupported business verification target kind %q", rec.TargetKind)
	}
}

func (o *rsiOrchestrator) SetResearchGateway(gateway extensionkernel.ModelGatewayPort) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.campaignRunner != nil {
		o.campaignRunner.research = NewRSICampaignResearchExecutor(o.evolutionStore, gateway)
	}
}

func (o *rsiOrchestrator) SetReflectionSubmitter(fn func(interaction.ReflectionCandidateSubmitRequest) error) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.reflectionSubmitter = fn
	o.mu.Unlock()
}

func (o *rsiOrchestrator) MetaController() *RSIMetaController {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.metaController
}

func (o *rsiOrchestrator) CampaignRunner() *RSICampaignRunner {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.campaignRunner
}

func (o *rsiOrchestrator) recordCycleTraceAndMemory(ctx context.Context, cand interaction.EvolutionCandidate, rec RSICycleRecord, costMicro *int64, isPromoFinalize bool) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	var traceErr, searchErr, metaErr, memoryErr error
	trialID := rec.CycleID
	if isPromoFinalize {
		trialID = rec.CycleID + "-promo"
	}
	if o.evolutionStore != nil {
		traceErr = o.evolutionStore.RecordTrialTrace(ctx, interaction.EvolutionTrialTrace{
			ID:               trialID,
			GoalID:           rec.GoalID,
			CycleID:          rec.CycleID,
			ProposalID:       rec.ProposalID,
			CandidateID:      rec.CandidateID,
			ParentIDs:        cand.ParentIDs,
			TargetKind:       rec.TargetKind,
			TargetID:         rec.TargetID,
			ArtifactRef:      rec.ArtifactPath,
			EvaluationDigest: rec.EvaluationDigest,
			HiddenHitRate:    rec.HiddenHitRate,
			HiddenMRR:        rec.HiddenMRR,
			Promoted:         rec.Promoted,
			Approved:         rec.Promoted,
			Error:            rec.Error,
			CostMicroUSD:     costMicro,
		})
		o.mu.Lock()
		simulation := o.simulationFixtures
		o.mu.Unlock()
		if o.db != nil && !simulation && !isPromoFinalize && cand.ID != "" && rec.GoalID != "" {
			node := metapolicy.SearchNode{ID: cand.ID, Attempt: 1, Order: 1, CostUnknown: costMicro == nil, ObservedCostMicro: costMicro, FailureReason: rec.Error}
			if rec.EvaluationDigest != "" {
				metric := rec.HiddenMRR
				node.OutcomeMetric = &metric
			}
			searchErr = o.evolutionStore.RecordSearchTrace(ctx, metapolicy.SearchTraceRecord{RootID: cand.ID, GoalID: rec.GoalID, Trace: metapolicy.SearchTrace{RootID: cand.ID, Nodes: []metapolicy.SearchNode{node}}, CreatedAt: time.Now().UTC()})
		}
	}
	if o.metaController != nil && !isPromoFinalize && costMicro != nil {
		metaErr = o.metaController.RecordSearchOutcome(ctx, "", cand.ID, 1, *costMicro, rec.Error)
	}
	o.mu.Lock()
	submitter := o.reflectionSubmitter
	o.mu.Unlock()
	if submitter != nil && (rec.Promoted || rec.Error != "") {
		summary := fmt.Sprintf("target=%s/%s promoted=%t eval=%s error=%s", rec.TargetKind, rec.TargetID, rec.Promoted, rec.EvaluationDigest, rec.Error)
		memoryErr = submitter(interaction.ReflectionCandidateSubmitRequest{
			CharacterID: "default",
			Topic:       fmt.Sprintf("evolution:%s:%s", rec.TargetKind, rec.TargetID),
			Abstract:    summary,
			Importance:  6,
			Confidence:  rec.HiddenMRR,
			SourceIDs:   []string{rec.CycleID, rec.EvaluationDigest},
			CandidateID: rec.CandidateID,
			RequestID:   trialID,
			Verified:    false,
			Status:      "hypothesis",
		})
	}
	return errors.Join(traceErr, searchErr, metaErr, memoryErr)
}

// PlanNextRoundCandidates loads persisted search traces for a goal, combines
// them with the active meta policy and the current candidate pool, and returns
// the planner decision that production consumers must apply to the next round.
func (o *rsiOrchestrator) PlanNextRoundCandidates(ctx context.Context, goalID string, historyLimit int) (interaction.EvolutionNextRoundPlan, error) {
	if o == nil || o.evolutionStore == nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: evolution store unavailable")
	}
	if strings.TrimSpace(goalID) == "" {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: goal id is required")
	}
	if historyLimit <= 0 {
		historyLimit = 50
	}
	records, _, err := o.evolutionStore.ListSearchTraces(ctx, goalID, historyLimit, 0)
	if err != nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: list search traces: %w", err)
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].CreatedAt.Equal(records[j].CreatedAt) {
			return records[i].RootID < records[j].RootID
		}
		return records[i].CreatedAt.Before(records[j].CreatedAt)
	})
	o.mu.Lock()
	metaController := o.metaController
	o.mu.Unlock()
	if metaController == nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: meta controller unavailable")
	}
	traces := make([]metapolicy.SearchTrace, 0, len(records))
	for _, record := range records {
		traces = append(traces, record.Trace)
	}
	pool := o.evolutionStore.Snapshot()
	plan, err := o.evolutionStore.PlanNextRoundCandidates(ctx, traces, metaController.ActivePolicy(), pool)
	if err != nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: plan next round candidates: %w", err)
	}
	return plan, nil
}

func (o *rsiOrchestrator) HasProductionEvaluator() bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.productionEvaluator != nil
}

func (o *rsiOrchestrator) StrategyLoader() *interaction.StrategyCandidateLoader {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.strategyLoader
}

func (o *rsiOrchestrator) RecordProductionSample(ctx context.Context, req RSIObserveRequest) (RSIObserveResponse, error) {
	return o.ObserveRuntime(ctx, req)
}

func (o *rsiOrchestrator) ensureBaselineChampionLocked() {
	if o.championTable.Size() > 0 {
		return
	}
	rev := o.championTable.CurrentRevision()
	seed := promotioncore.Champion{
		ID:         rsiProviderDefault,
		Version:    "1.0.0",
		Digest:     promotioncore.PromotionDigest("champ:", rsiProviderDefault, "1.0.0", "gen-0"),
		Generation: "gen-0",
	}
	_ = o.championTable.CommitChampion(rev, seed)
}

func (o *rsiOrchestrator) restoreStateLocked() error {
	if o.settingsStore == nil {
		return nil
	}
	raw, rev, err := o.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		return fmt.Errorf("read rsi state: %w", err)
	}
	o.stateRevision = rev
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var state RSIPersistedState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return fmt.Errorf("restore rsi state json: %w", err)
	}
	if len(state.ChampionSnapshot.Entries) > 0 {
		if err := o.championTable.Restore(state.ChampionSnapshot); err != nil {
			return fmt.Errorf("restore rsi champion: %w", err)
		}
	}
	if state.ChampionHistory != nil {
		o.championHistory = state.ChampionHistory
	}
	for _, b := range state.Breakers {
		cellKey := b.ScopeKey + "|" + b.ServiceID + "|" + b.ProviderID
		o.breakerKeys[cellKey] = b
		if b.State == promotionlifecycle.BreakerOpen {
			if err := o.breakerTable.Open(b.ScopeKey, b.ServiceID, b.ProviderID, b.Reason); err != nil {
				return fmt.Errorf("restore rsi breaker: %w", err)
			}
		}
	}
	if state.BaselineMetrics.Samples > 0 {
		o.baselineMetrics = state.BaselineMetrics
	}
	o.iterationsUsed = state.IterationsUsed
	o.cycleHistory = state.CycleHistory
	o.reflectionHistory = state.ReflectionHistory
	o.selfControlHistory = state.SelfControlHistory
	o.capabilities = state.Capabilities
	if state.ToolRankingHistory != nil {
		o.toolRankingHistory = append([]RSIToolRankingBindingState(nil), state.ToolRankingHistory...)
	}
	if state.PluginActiveBindings != nil {
		o.pluginActiveBindings = state.PluginActiveBindings
	}
	if state.PluginBindingHistory != nil {
		o.pluginBindingHistory = state.PluginBindingHistory
	}
	if state.ToolRankingActive != nil {
		copied := *state.ToolRankingActive
		o.toolRankingActive = &copied
		if err := o.restoreToolRankingBindingLocked(copied); err != nil {
			return fmt.Errorf("restore rsi tool ranking binding: %w", err)
		}
		o.promotedProviders[interaction.ToolRankingStrategyTarget] = "toolranking:" + copied.Version
	}
	for targetID, binding := range o.pluginActiveBindings {
		if strings.TrimSpace(binding.CandidateID) == "" {
			continue
		}
		if err := registerPromotedProviderBinding(o.kernelContainer, interaction.EvolutionCandidate{
			ID:              binding.CandidateID,
			TargetKind:      interaction.EvolutionTargetKindPlugin,
			TargetID:        binding.TargetID,
			ArtifactDigest:  binding.ArtifactDigest,
			ContractVersion: binding.ContractVersion,
			EntryPoint:      binding.EntryPoint,
			SnapshotHash:    binding.SnapshotHash,
		}); err != nil {
			return fmt.Errorf("restore rsi plugin binding %s: %w", targetID, err)
		}
		o.promotedProviders[targetID] = "plugin:" + binding.CandidateID
		if o.kernelContainer != nil {
			o.kernelContainer.InvalidateRouteState()
		}
	}
	return nil
}

func (o *rsiOrchestrator) currentBreakersLocked() []RSIBreakerRecord {
	out := make([]RSIBreakerRecord, 0, len(o.breakerKeys))
	for _, b := range o.breakerKeys {
		st, reason := o.breakerTable.State(b.ScopeKey, b.ServiceID, b.ProviderID)
		b.State = st
		b.Reason = reason
		b.Opens = o.breakerTable.Opens(b.ScopeKey, b.ServiceID, b.ProviderID)
		if b.State == promotionlifecycle.BreakerOpen || b.Opens > 0 {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ScopeKey+out[i].ProviderID < out[j].ScopeKey+out[j].ProviderID
	})
	return out
}

func (o *rsiOrchestrator) persistStateLocked() error {
	if o.settingsStore == nil {
		return nil
	}
	state := RSIPersistedState{
		ChampionSnapshot:     o.championTable.Snapshot(),
		ChampionHistory:      o.championHistory,
		Breakers:             o.currentBreakersLocked(),
		BaselineMetrics:      o.baselineMetrics,
		IterationsUsed:       o.iterationsUsed,
		CycleHistory:         trimSliceTail(o.cycleHistory, 40),
		ReflectionHistory:    trimSliceTail(o.reflectionHistory, 40),
		SelfControlHistory:   trimSliceTail(o.selfControlHistory, 40),
		Capabilities:         trimSliceTail(o.capabilities, 40),
		ToolRankingActive:    o.toolRankingActive,
		ToolRankingHistory:   trimSliceTail(o.toolRankingHistory, 20),
		PluginActiveBindings: o.pluginActiveBindings,
		PluginBindingHistory: o.pluginBindingHistory,
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal rsi state: %w", err)
	}
	_, currentRev, err := o.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		return fmt.Errorf("read rsi state revision: %w", err)
	}
	nextRev, err := o.settingsStore.SetWithCAS(rsiStateStorageKey, string(encoded), currentRev)
	if err != nil {
		return fmt.Errorf("persist rsi state cas: %w", err)
	}
	o.stateRevision = nextRev
	o.persistenceError = ""
	return nil
}

func trimSliceTail[T any](items []T, limit int) []T {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	return append([]T(nil), items[len(items)-limit:]...)
}

func buildRSIChatObservation(scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) (*coredecision.Observation, error) {
	if strings.TrimSpace(scope.CharacterID) == "" || strings.TrimSpace(requestID) == "" {
		return nil, errors.New("rsi: chat observation requires character and request identity")
	}
	evidence, err := json.Marshal(struct {
		UserMessage    string `json:"userMessage"`
		AssistantReply string `json:"assistantReply"`
	}{UserMessage: userMessage, AssistantReply: assistantReply})
	if err != nil {
		return nil, fmt.Errorf("rsi: encode chat observation: %w", err)
	}
	outcome := coredecision.ObservationOutcomeSucceeded
	var obsErr *coredecision.ObservationError
	if turnErr != nil {
		outcome = coredecision.ObservationOutcomeFailed
		obsErr = &coredecision.ObservationError{Code: "CHAT_TURN_FAILED", Message: turnErr.Error()}
	}
	return &coredecision.Observation{
		Version:        coredecision.ObservationVersionV1,
		ID:             "chat-request-" + strings.TrimSpace(requestID) + "-" + string(outcome),
		InteractionID:  strings.TrimSpace(turnID),
		RequestID:      strings.TrimSpace(requestID),
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		Kind:           coredecision.ObservationKindToolResult,
		TargetKind:     coredecision.ObservationTargetTool,
		Outcome:        outcome,
		ToolID:         "chat.ingress",
		Evidence: coredecision.ObservationEvidence{
			Structured: evidence,
			Error:      obsErr,
			Metadata:   map[string]any{"userMessageId": userMessageID, "executionId": executionID},
		},
		ObservedAt: time.Now().UTC(),
	}, nil
}

func (o *rsiOrchestrator) ObserveChatTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) error {
	return o.observeChatTurn(ctx, scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr, true)
}

func (o *rsiOrchestrator) observeChatTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error, directUser bool) error {
	if o == nil || o.reflection == nil {
		return errors.New("rsi: reflection service unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	obs, err := buildRSIChatObservation(scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr)
	if err != nil {
		return err
	}

	var goalErr error
	if directUser && turnErr == nil && strings.TrimSpace(userMessage) != "" && o.evolutionStore != nil {
		intent, classifyErr := chat.ClassifyInteraction(ctx, chat.InteractionInput{
			Text:   userMessage,
			Source: chat.TrustDirectUser,
			Scope:  chat.ScopeConversation,
		})
		if classifyErr != nil {
			goalErr = classifyErr
		} else if intent.Class == chat.ClassEvolve && intent.Actionable {
			spaceScope := strings.TrimSpace(scope.SpaceID)
			if spaceScope == "" {
				return errors.New("rsi: authenticated space is required for evolution goal")
			}
			var refs []string
			if strings.TrimSpace(userMessageID) != "" {
				refs = append(refs, userMessageID)
			}
			if strings.TrimSpace(requestID) != "" {
				refs = append(refs, "request:"+strings.TrimSpace(requestID))
			}
			var goal interaction.EvolutionGoal
			goal, _, goalErr = o.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
				OriginType:      "user_explicit",
				SpaceID:         spaceScope,
				CharacterID:     scope.CharacterID,
				ConversationID:  scope.ConversationID,
				SourceRequestID: strings.TrimSpace(requestID),
				SourceTurnID:    strings.TrimSpace(turnID),
				UserMessageID:   strings.TrimSpace(userMessageID),
				TargetKind:      interaction.EvolutionTargetKindStrategy,
				Objective:       strings.TrimSpace(userMessage),
				Scope:           "space:" + spaceScope,
				EvidenceRefs:    refs,
			})
			if goalErr == nil && strings.TrimSpace(scope.ThreadID) != "" {
				goal, goalErr = o.evolutionStore.AddGoalEvidence(ctx, goal.ID, spaceScope, "continuity:"+strings.TrimSpace(scope.ThreadID))
				if goalErr == nil {
					if runner := o.CampaignRunner(); runner != nil {
						_, _, goalErr = runner.EnqueueGoal(ctx, goal)
					} else {
						goalErr = errors.New("rsi: campaign runner unavailable for user goal")
					}
				}
			}
		}
	}

	if !o.IsAutoReflectEnabled() {
		rec := RSIReflectionRecord{
			ID:            obs.ID,
			ScopeKey:      interaction.NewReflectionScopeKey(scope).String(),
			Suppressed:    true,
			TriggerReason: "disabled by rsi.auto_reflect=false",
			RecordedAt:    time.Now().UTC().Format(time.RFC3339),
		}
		o.mu.Lock()
		o.reflectionHistory = append(o.reflectionHistory, rec)
		persistErr := o.persistStateLocked()
		if persistErr != nil {
			o.persistenceError = persistErr.Error()
		}
		o.mu.Unlock()
		return errors.Join(goalErr, persistErr)
	}

	res, err := o.reflection.ProcessReflection(ctx, interaction.ReflectionProcessInput{
		Scope:       scope,
		Observation: obs,
		Now:         time.Now().UTC(),
	})
	rec := buildReflectionRecord(obs.ID, scope, res, err)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reflectionHistory = append(o.reflectionHistory, rec)
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
	return errors.Join(goalErr, err, persistErr)
}

func (o *rsiOrchestrator) TriggerReflection(ctx context.Context, req RSIReflectRequest) (RSIReflectionRecord, error) {
	if o == nil {
		return RSIReflectionRecord{}, errors.New("rsi: orchestrator unavailable")
	}
	scope := req.Scope
	if strings.TrimSpace(scope.SpaceID) == "" {
		scope.SpaceID = "default"
	}
	if strings.TrimSpace(scope.CharacterID) == "" {
		scope.CharacterID = "default-companion"
	}
	if strings.TrimSpace(scope.ConversationID) == "" {
		scope.ConversationID = "rsi-reflection-console"
	}
	obsID := strings.TrimSpace(req.Observation)
	if obsID == "" {
		obsID = fmt.Sprintf("reflect-%d", time.Now().UTC().UnixNano())
	}
	outcome := coredecision.ObservationOutcomeSucceeded
	if strings.EqualFold(strings.TrimSpace(req.Outcome), string(coredecision.ObservationOutcomeFailed)) {
		outcome = coredecision.ObservationOutcomeFailed
	}
	toolID := strings.TrimSpace(req.ToolID)
	if toolID == "" {
		toolID = "rsi.reflection"
	}
	now := time.Now().UTC()
	if req.Force {
		now = now.Add(24 * time.Hour)
	}
	obs := &coredecision.Observation{
		Version:        coredecision.ObservationVersionV1,
		ID:             obsID,
		InteractionID:  obsID,
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		Kind:           coredecision.ObservationKindToolResult,
		TargetKind:     coredecision.ObservationTargetTool,
		Outcome:        outcome,
		ToolID:         toolID,
		Evidence: coredecision.ObservationEvidence{
			Contents: []coredecision.ObservationContent{{Kind: coredecision.ObservationContentText, Text: strings.TrimSpace(req.Summary)}},
		},
		ObservedAt: now,
	}
	res, err := o.reflection.ProcessReflection(ctx, interaction.ReflectionProcessInput{
		Scope:       scope,
		Observation: obs,
		Now:         now,
	})
	rec := buildReflectionRecord(obsID, scope, res, err)
	o.mu.Lock()
	o.reflectionHistory = append(o.reflectionHistory, rec)
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	return rec, errors.Join(err, persistErr)
}

func buildReflectionRecord(obsID string, scope interaction.InteractionScope, res interaction.ReflectionProcessResult, err error) RSIReflectionRecord {
	kinds := make([]string, 0, len(res.TriggerKinds))
	for _, kind := range res.TriggerKinds {
		kinds = append(kinds, string(kind))
	}
	rec := RSIReflectionRecord{
		ID:            obsID,
		ScopeKey:      interaction.NewReflectionScopeKey(scope).String(),
		Triggered:     res.Triggered,
		TriggerKinds:  kinds,
		Suppressed:    res.Suppressed,
		TriggerReason: res.TriggerReason,
		CandidateID:   res.CandidateID,
		Significant:   res.Significant,
		Approved:      res.Approved,
		Escalated:     res.Escalated,
		OutboxEventID: res.OutboxEventID,
		RecordedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if err != nil {
		rec.Error = err.Error()
	}
	return rec
}

func (o *rsiOrchestrator) RunEvolutionCycle(ctx context.Context, req RSIEvolutionCycleRequest) (RSICycleRecord, error) {
	if o == nil {
		return RSICycleRecord{}, errors.New("rsi: orchestrator unavailable")
	}
	now := time.Now().UTC()
	cycleID := fmt.Sprintf("cycle-%d", now.UnixNano())
	rec := RSICycleRecord{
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
	budgetLimit := req.BudgetLimit
	if budgetLimit <= 0 {
		budgetLimit = 100
	}
	budget := interaction.EvolutionBudget{
		Limit:                  budgetLimit,
		Used:                   o.iterationsUsed,
		MaxAttempts:            budgetLimit,
		MaxConsecutiveFailures: 5,
		AutoAbandonAfter:       30 * time.Minute,
	}
	if err := budget.Validate(); err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	if err := budget.Consume(1); err != nil {
		rec.Error = err.Error()
		return rec, err
	}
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
	snap := interaction.CandidateSnapshot{
		Target:   rec.TargetID,
		Revision: sourceRev,
		Payload:  payloadMap,
	}

	builder, err := selectEvolutionBuilder(rec.TargetKind, o.evolutionWorkspace)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	cand, err := builder.Build(proposal, snap)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.CandidateID = cand.ID
	rec.ArtifactPath = cand.ArtifactRef
	if rec.ArtifactPath == "" {
		rec.ArtifactPath = interaction.EvolutionBuildArtifactsPrefix + rec.TargetKind + "/" + strings.TrimPrefix(cand.SnapshotHash, interaction.EvolutionSnapshotHashPrefix) + ".json"
	}

	if err := o.evolutionStore.Add(cand); err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionTrialing, interaction.EvolutionActorPlanner)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	o.mu.Lock()
	simFixtures := o.simulationFixtures
	prodEval := o.productionEvaluator
	o.mu.Unlock()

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

	if !simFixtures && strings.TrimSpace(req.ApprovalID) == "" {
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
		o.mu.Unlock()
		if req.ExpectedRevision != nil {
			expectedRevision = *req.ExpectedRevision
		}
		pending := RSIPendingPromotion{
			Candidate: cand, Outcome: outCopy, Objective: objective, TargetID: rec.TargetID,
			SourceRev: sourceRev, ExpectedRevision: &expectedRevision, CycleRecord: rec,
			ArtifactFiles: files, ArtifactDigests: digests, EvidenceSource: "trusted-runtime",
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

	approverID := strings.TrimSpace(req.ApproverID)
	approverType := promotioncore.PrincipalType(strings.TrimSpace(req.ApproverType))
	if !simFixtures && strings.TrimSpace(req.ApprovalID) != "" {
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

	cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionPromoted, interaction.EvolutionActorOperator)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	o.mu.Lock()
	prevRev := o.championTable.CurrentRevision()
	expectedRev := prevRev
	if req.ExpectedRevision != nil {
		expectedRev = *req.ExpectedRevision
	}
	prevChampion, hasPrev := o.championTable.Lookup(rec.TargetID)
	if !hasPrev {
		if seeded, ok := baselineChampionForTarget(rec.TargetID); ok {
			prevChampion = seeded
			hasPrev = true
		}
	}
	nextChampion := promotioncore.Champion{
		ID:         rec.TargetID,
		Version:    sourceRev,
		Digest:     cand.SnapshotHash,
		Generation: fmt.Sprintf("gen-%d", prevRev+1),
	}
	if err := o.championTable.Switch(expectedRev, nextChampion); err != nil {
		o.mu.Unlock()
		rec.Error = err.Error()
		return rec, err
	}
	if hasPrev {
		o.championHistory[rec.TargetID] = append(o.championHistory[rec.TargetID], prevChampion)
	}
	if err := o.applyPromotedBindingLocked(cand, rec.TargetID, &rec); err != nil {
		rollbackErr := o.championTable.Switch(o.championTable.CurrentRevision(), prevChampion)
		o.mu.Unlock()
		combinedErr := errors.Join(err, rollbackErr)
		rec.Error = combinedErr.Error()
		return rec, combinedErr
	}
	versionErr := o.creationChain.RecordVersion("evolution."+rec.TargetID, nextChampion.Version, nextChampion.Digest)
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

func selectEvolutionBuilder(kind string, ws *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case interaction.EvolutionTargetKindStrategy:
		return interaction.NewEvolutionStrategyBuilder(ws), nil
	case interaction.EvolutionTargetKindSkill:
		return interaction.NewEvolutionSkillBuilder(ws), nil
	case interaction.EvolutionTargetKindPlugin:
		return interaction.NewEvolutionPluginBuilder(ws), nil
	default:
		return nil, fmt.Errorf("%w: unsupported target kind %q", interaction.ErrEvolutionDomain, kind)
	}
}

func (o *rsiOrchestrator) ObserveRuntime(ctx context.Context, req RSIObserveRequest) (RSIObserveResponse, error) {
	if o == nil {
		return RSIObserveResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIObserveResponse{}, err
	}
	scopeKey := strings.TrimSpace(req.ScopeKey)
	if scopeKey == "" {
		scopeKey = rsiScopeKeyDefault
	}
	serviceID := strings.TrimSpace(req.ServiceID)
	if serviceID == "" {
		serviceID = rsiServiceDefault
	}
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = rsiProviderDefault
	}
	hasFallback := true
	if req.HasFallback != nil {
		hasFallback = *req.HasFallback
	}
	windowSamples := make([]promotiondecision.Sample, 0, len(req.Samples))
	now := time.Now().UTC()
	for _, sample := range req.Samples {
		windowSamples = append(windowSamples, promotiondecision.Sample{
			Success:   sample.Success,
			Errored:   sample.Errored,
			Crashed:   sample.Crashed,
			LatencyMs: sample.LatencyMs,
			At:        now,
		})
	}
	report := promotiondecision.ObserveWindow(promotiondecision.WindowPlan{
		ScopeKey: scopeKey,
		Samples:  len(windowSamples),
		Duration: time.Minute,
	}, windowSamples)

	o.mu.Lock()
	baseline := o.baselineMetrics
	if req.Baseline != nil && req.Baseline.Samples > 0 {
		baseline = *req.Baseline
	}
	o.mu.Unlock()

	regPolicy := promotiondecision.RegressionPolicy{
		MinSamples:        1,
		MinSuccessRate:    0.70,
		MaxErrorRate:      0.30,
		MaxErrorRateDelta: 0.25,
		MaxP95Ratio:       3.0,
		MaxCrashes:        0,
	}
	regression, err := promotiondecision.DetectRegression(baseline, report.Metrics, regPolicy)
	if err != nil {
		return RSIObserveResponse{}, err
	}
	fusePolicy := promotionlifecycle.FusePolicy{
		Window:              10,
		MinSamples:          2,
		NoFallbackTripAfter: 2,
	}
	fuseDecision, err := promotionlifecycle.EvaluateFuse(o.breakerTable, scopeKey, serviceID, providerID, fusePolicy, req.Samples, hasFallback)
	if err != nil {
		return RSIObserveResponse{}, err
	}

	autoRolledBack := false
	var observeErr error
	cellKey := scopeKey + "|" + serviceID + "|" + providerID
	if fuseDecision.Trip || regression.Detected {
		bState, bReason := o.breakerTable.State(scopeKey, serviceID, providerID)
		reason := bReason
		if reason == "" {
			reason = strings.Join(regression.Reasons, ", ")
		}
		if reason == "" {
			reason = string(fuseDecision.Reason)
		}
		if bState != promotionlifecycle.BreakerOpen {
			observeErr = o.breakerTable.Open(scopeKey, serviceID, providerID, reason)
		}
		actualState, actualReason := o.breakerTable.State(scopeKey, serviceID, providerID)
		o.mu.Lock()
		o.breakerKeys[cellKey] = RSIBreakerRecord{
			ScopeKey:   scopeKey,
			ServiceID:  serviceID,
			ProviderID: providerID,
			State:      actualState,
			Reason:     actualReason,
			Opens:      o.breakerTable.Opens(scopeKey, serviceID, providerID),
		}
		history := o.championHistory[providerID]
		if len(history) > 0 {
			_, rollbackErr := o.rollbackChampionLocked(providerID, reason)
			observeErr = errors.Join(observeErr, rollbackErr)
			autoRolledBack = rollbackErr == nil
		}
		observeErr = errors.Join(observeErr, o.persistStateLocked())
		o.mu.Unlock()
	} else {
		o.mu.Lock()
		if report.Metrics.Samples >= 3 && report.Metrics.ErrorRate == 0 && report.Metrics.CrashCount == 0 {
			o.baselineMetrics = report.Metrics
		}
		observeErr = errors.Join(observeErr, o.persistStateLocked())
		o.mu.Unlock()
	}

	o.mu.Lock()
	rev := o.championTable.CurrentRevision()
	active, found := o.championTable.Lookup(providerID)
	o.mu.Unlock()
	var activePtr *promotioncore.Champion
	if found {
		activePtr = &active
	}
	bStateNow, bReasonNow := o.breakerTable.State(scopeKey, serviceID, providerID)
	return RSIObserveResponse{
		ScopeKey:         scopeKey,
		ServiceID:        serviceID,
		ProviderID:       providerID,
		Metrics:          report.Metrics,
		Regression:       regression,
		Fuse:             fuseDecision,
		AutoRolledBack:   autoRolledBack,
		ChampionRevision: rev,
		ActiveChampion:   activePtr,
		BreakerState: RSIBreakerRecord{
			ScopeKey:   scopeKey,
			ServiceID:  serviceID,
			ProviderID: providerID,
			State:      bStateNow,
			Reason:     bReasonNow,
			Opens:      o.breakerTable.Opens(scopeKey, serviceID, providerID),
		},
	}, observeErr
}

func (o *rsiOrchestrator) RollbackChampion(ctx context.Context, req RSIRollbackRequest) (RSIRollbackResponse, error) {
	if o == nil {
		return RSIRollbackResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIRollbackResponse{}, err
	}
	targetID := strings.TrimSpace(req.TargetID)
	if targetID == "" {
		targetID = rsiProviderDefault
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.rollbackChampionLocked(targetID, req.Reason)
}

func (o *rsiOrchestrator) rollbackChampionLocked(targetID, reason string) (RSIRollbackResponse, error) {
	history := o.championHistory[targetID]
	if len(history) == 0 {
		return RSIRollbackResponse{}, fmt.Errorf("%w: no prior champion snapshot for %s", promotioncore.ErrPromotionSnapshot, targetID)
	}
	prevRev := o.championTable.CurrentRevision()
	prev := history[len(history)-1]
	current, found := o.championTable.Lookup(targetID)
	if !found {
		return RSIRollbackResponse{}, fmt.Errorf("%w: current champion missing for %s", promotioncore.ErrPromotionSnapshot, targetID)
	}
	if err := o.championTable.Switch(prevRev, prev); err != nil {
		return RSIRollbackResponse{}, err
	}
	if bindingErr := o.rollbackPromotedBindingLocked(targetID); bindingErr != nil {
		restoreErr := o.championTable.Switch(o.championTable.CurrentRevision(), current)
		persistErr := o.persistStateLocked()
		return RSIRollbackResponse{}, errors.Join(bindingErr, restoreErr, persistErr)
	}
	o.championHistory[targetID] = history[:len(history)-1]
	if err := o.persistStateLocked(); err != nil {
		return RSIRollbackResponse{}, err
	}
	return RSIRollbackResponse{
		PreviousRevision: prevRev,
		ChampionRevision: o.championTable.CurrentRevision(),
		Restored:         prev,
		Reason:           strings.TrimSpace(reason),
	}, nil
}

func (o *rsiOrchestrator) ResetBreaker(ctx context.Context, req RSIBreakerResetRequest) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	scopeKey := strings.TrimSpace(req.ScopeKey)
	if scopeKey == "" {
		scopeKey = rsiScopeKeyDefault
	}
	serviceID := strings.TrimSpace(req.ServiceID)
	if serviceID == "" {
		serviceID = rsiServiceDefault
	}
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = rsiProviderDefault
	}
	if err := o.breakerTable.Reset(scopeKey, serviceID, providerID); err != nil {
		return err
	}
	cellKey := scopeKey + "|" + serviceID + "|" + providerID
	o.mu.Lock()
	defer o.mu.Unlock()
	if rec, ok := o.breakerKeys[cellKey]; ok {
		rec.State = promotionlifecycle.BreakerClosed
		rec.Reason = ""
		rec.Opens = o.breakerTable.Opens(scopeKey, serviceID, providerID)
		o.breakerKeys[cellKey] = rec
	}
	return o.persistStateLocked()
}

func (o *rsiOrchestrator) applyToolRankingCandidateLocked(version string, weights capability.RankingWeights) (RSIToolRankingBindingState, error) {
	if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
		return RSIToolRankingBindingState{}, errors.New("rsi: tool ranking policy unavailable")
	}
	policy := o.kernelContainer.ToolFacade.RankingPolicy()
	if err := policy.RegisterCandidate(context.Background(), version, weights, nil); err != nil && !errors.Is(err, capability.ErrRankingVersionConflict) {
		return RSIToolRankingBindingState{}, err
	}
	if err := policy.Activate(context.Background(), version); err != nil {
		return RSIToolRankingBindingState{}, err
	}
	snap := policy.Snapshot()
	return RSIToolRankingBindingState{
		Version:  version,
		Snapshot: snap,
		Weights:  weights,
	}, nil
}

func (o *rsiOrchestrator) restoreToolRankingBindingLocked(state RSIToolRankingBindingState) error {
	if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
		return nil
	}
	policy := o.kernelContainer.ToolFacade.RankingPolicy()
	if state.Snapshot.Version != "" && state.Snapshot.Version != capability.RankingVersionLexical {
		if err := policy.RegisterCandidate(context.Background(), state.Snapshot.Version, state.Weights, nil); err != nil && !errors.Is(err, capability.ErrRankingVersionConflict) {
			return err
		}
	}
	if state.Snapshot.Previous != "" && state.Snapshot.Previous != capability.RankingVersionLexical {
		for i := len(o.toolRankingHistory) - 1; i >= 0; i-- {
			hist := o.toolRankingHistory[i]
			if hist.Version == state.Snapshot.Previous {
				if err := policy.RegisterCandidate(context.Background(), hist.Version, hist.Weights, nil); err != nil && !errors.Is(err, capability.ErrRankingVersionConflict) {
					return err
				}
				break
			}
		}
	}
	return policy.Restore(context.Background(), state.Snapshot)
}

func baselineChampionForTarget(targetID string) (promotioncore.Champion, bool) {
	if strings.TrimSpace(targetID) == interaction.ToolRankingStrategyTarget {
		return promotioncore.Champion{
			ID:         interaction.ToolRankingStrategyTarget,
			Version:    capability.RankingVersionLexical,
			Digest:     promotioncore.PromotionDigest("champ:", interaction.ToolRankingStrategyTarget, capability.RankingVersionLexical, "gen-0"),
			Generation: "gen-0",
		}, true
	}
	return promotioncore.Champion{}, false
}

func (o *rsiOrchestrator) applyPromotedBindingLocked(cand interaction.EvolutionCandidate, targetID string, rec *RSICycleRecord) error {
	if o == nil {
		return nil
	}
	if o.promotedProviders == nil {
		o.promotedProviders = make(map[string]string)
	}
	if o.pluginActiveBindings == nil {
		o.pluginActiveBindings = make(map[string]RSIPluginBindingState)
	}
	if o.pluginBindingHistory == nil {
		o.pluginBindingHistory = make(map[string][]RSIPluginBindingState)
	}
	switch strings.ToLower(strings.TrimSpace(cand.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		if strings.TrimSpace(cand.TargetID) == interaction.ToolRankingStrategyTarget {
			cfg, err := interaction.LoadToolRankingCandidate(o.evolutionWorkspace, cand)
			if err != nil {
				return err
			}
			if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
				return errors.New("rsi: tool ranking policy unavailable")
			}
			policy := o.kernelContainer.ToolFacade.RankingPolicy()
			prevSnap := policy.Snapshot()
			prevState := RSIToolRankingBindingState{
				Version:  prevSnap.Version,
				Snapshot: prevSnap,
				Weights:  prevSnap.Weights,
			}
			nextState, err := o.applyToolRankingCandidateLocked(cand.ID+"@"+cand.TargetRevision, capability.RankingWeights{
				Lexical:  cfg.Lexical,
				Domain:   cfg.Domain,
				Usage:    cfg.Usage,
				Explicit: cfg.Explicit,
			})
			if err != nil {
				return err
			}
			o.toolRankingHistory = append(o.toolRankingHistory, prevState)
			o.toolRankingActive = &nextState
			o.promotedProviders[targetID] = "toolranking:" + nextState.Version
			if rec != nil {
				rec.StrategyBound = true
				rec.StrategyVersion = nextState.Version
			}
			return nil
		}
		if o.strategyLoader != nil && strings.TrimSpace(cand.ArtifactRef) != "" {
			cfg, err := interaction.LoadStrategyConfigFromWorkspace(o.evolutionWorkspace, cand.ArtifactRef)
			if err != nil {
				return err
			}
			if err := o.strategyLoader.StageCandidate(cand.ID, cfg); err != nil {
				return err
			}
			if err := o.strategyLoader.Activate(cfg); err != nil {
				return err
			}
			o.promotedProviders[targetID] = "strategy:" + cfg.Version
			if rec != nil {
				rec.StrategyBound = true
				rec.StrategyVersion = cfg.Version
			}
		}
	case interaction.EvolutionTargetKindPlugin:
		prev, hadPrev := o.pluginActiveBindings[targetID]
		if !hadPrev {
			prev = RSIPluginBindingState{HasPrevious: false, TargetID: targetID}
		}
		if err := registerPromotedProviderBinding(o.kernelContainer, cand); err != nil {
			return err
		}
		o.pluginBindingHistory[targetID] = append(o.pluginBindingHistory[targetID], prev)
		o.pluginActiveBindings[targetID] = RSIPluginBindingState{
			HasPrevious:     true,
			CandidateID:     cand.ID,
			TargetID:        cand.TargetID,
			ArtifactDigest:  cand.ArtifactDigest,
			ContractVersion: cand.ContractVersion,
			EntryPoint:      cand.EntryPoint,
			SnapshotHash:    cand.SnapshotHash,
		}
		o.promotedProviders[targetID] = "plugin:" + cand.ID
		if o.kernelContainer != nil {
			o.kernelContainer.InvalidateRouteState()
		}
	}
	return nil
}

func (o *rsiOrchestrator) rollbackPromotedBindingLocked(targetID string) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	binding := o.promotedProviders[targetID]
	if strings.HasPrefix(binding, "toolranking:") {
		if len(o.toolRankingHistory) == 0 {
			return fmt.Errorf("rsi: previous tool ranking snapshot missing for %s", targetID)
		}
		prev := o.toolRankingHistory[len(o.toolRankingHistory)-1]
		if err := o.restoreToolRankingBindingLocked(prev); err != nil {
			return fmt.Errorf("rsi: rollback tool ranking binding: %w", err)
		}
		o.toolRankingHistory = o.toolRankingHistory[:len(o.toolRankingHistory)-1]
		copied := prev
		o.toolRankingActive = &copied
		o.promotedProviders[targetID] = "toolranking:" + prev.Version
		return nil
	}
	if strings.HasPrefix(binding, "strategy:") {
		if o.strategyLoader == nil {
			return errors.New("rsi: strategy binding unavailable during rollback")
		}
		active, err := o.strategyLoader.Rollback(targetID)
		if err != nil {
			return fmt.Errorf("rsi: rollback strategy binding: %w", err)
		}
		o.promotedProviders[targetID] = "strategy:" + active.Version
		return nil
	}
	if strings.HasPrefix(binding, "plugin:") {
		history := o.pluginBindingHistory[targetID]
		if len(history) == 0 {
			return fmt.Errorf("rsi: previous provider binding cannot be verified for %s", targetID)
		}
		prev := history[len(history)-1]
		if o.kernelContainer != nil && o.kernelContainer.CapabilityProviders != nil {
			provID := capability.ParseProviderID("rsi.promoted." + targetID)
			if _, err := o.kernelContainer.CapabilityProviders.DeregisterDefinitionCascade(provID); err != nil {
				return fmt.Errorf("rsi: deregister promoted provider %s: %w", targetID, err)
			}
			if prev.HasPrevious && strings.TrimSpace(prev.CandidateID) != "" {
				if err := registerPromotedProviderBinding(o.kernelContainer, interaction.EvolutionCandidate{
					ID:              prev.CandidateID,
					TargetKind:      interaction.EvolutionTargetKindPlugin,
					TargetID:        prev.TargetID,
					ArtifactDigest:  prev.ArtifactDigest,
					ContractVersion: prev.ContractVersion,
					EntryPoint:      prev.EntryPoint,
					SnapshotHash:    prev.SnapshotHash,
				}); err != nil {
					return fmt.Errorf("rsi: restore previous provider binding %s: %w", targetID, err)
				}
			}
			o.kernelContainer.InvalidateRouteState()
		}
		o.pluginBindingHistory[targetID] = history[:len(history)-1]
		if prev.HasPrevious && strings.TrimSpace(prev.CandidateID) != "" {
			o.pluginActiveBindings[targetID] = prev
			o.promotedProviders[targetID] = "plugin:" + prev.CandidateID
		} else {
			delete(o.pluginActiveBindings, targetID)
			delete(o.promotedProviders, targetID)
		}
		return nil
	}
	return fmt.Errorf("rsi: previous provider binding cannot be verified for %s", targetID)
}

func capturePromotionArtifacts(ws *interaction.EvolutionBuildWorkspace, cand interaction.EvolutionCandidate) (map[string][]byte, map[string]string, error) {
	var paths []string
	if cand.TargetKind == interaction.EvolutionTargetKindSkill {
		snapshot, err := ws.SnapshotSkillCandidate(cand)
		if err != nil {
			return nil, nil, fmt.Errorf("rsi: capture skill artifact snapshot: %w", err)
		}
		ws = snapshot
		paths = snapshot.Files()
	} else if cand.TargetKind == interaction.EvolutionTargetKindPlugin {
		snapshot, err := ws.SnapshotPluginCandidate(cand)
		if err != nil {
			return nil, nil, fmt.Errorf("rsi: capture plugin artifact snapshot: %w", err)
		}
		ws = snapshot
		paths = snapshot.Files()
	} else {
		if err := interaction.ValidateCandidateArtifact(ws, cand); err != nil {
			return nil, nil, err
		}
		paths = []string{cand.ArtifactRef}
	}
	files := make(map[string][]byte, len(paths))
	digests := make(map[string]string, len(paths))
	for _, path := range paths {
		data, ok := ws.Read(path)
		if !ok {
			return nil, nil, fmt.Errorf("rsi: candidate artifact missing: %s", path)
		}
		sum := sha256.Sum256(data)
		files[path] = data
		digests[path] = hex.EncodeToString(sum[:])
	}
	return files, digests, nil
}

func restorePromotionArtifacts(ws *interaction.EvolutionBuildWorkspace, pending RSIPendingPromotion) error {
	if len(pending.ArtifactFiles) == 0 || len(pending.ArtifactFiles) != len(pending.ArtifactDigests) {
		return errors.New("rsi: pending promotion artifact evidence is incomplete")
	}
	checked := interaction.NewEvolutionBuildWorkspace()
	for path, data := range pending.ArtifactFiles {
		sum := sha256.Sum256(data)
		if pending.ArtifactDigests[path] != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("rsi: pending promotion artifact digest mismatch: %s", path)
		}
		if err := checked.Write(path, data); err != nil {
			return fmt.Errorf("rsi: validate pending artifact %s: %w", path, err)
		}
	}
	files, _, err := capturePromotionArtifacts(checked, pending.Candidate)
	if err != nil {
		return err
	}
	if len(files) != len(pending.ArtifactFiles) {
		return errors.New("rsi: pending promotion contains unexpected artifacts")
	}
	if err := ws.WriteBatch(files); err != nil {
		return fmt.Errorf("rsi: restore pending artifacts: %w", err)
	}
	return nil
}

func (o *rsiOrchestrator) finalizeApprovedEvolution(ctx context.Context, appr RSIApprovalRecord) (RSICycleRecord, bool, error) {
	var pending RSIPendingPromotion
	if err := json.Unmarshal([]byte(appr.PromotionJSON), &pending); err != nil {
		return RSICycleRecord{}, false, fmt.Errorf("rsi: decode pending promotion: %w", err)
	}
	if appr.Action != "evolution.promote" || appr.Status != "approved" || appr.Target != pending.Candidate.ID || appr.ArgumentsHash != pending.Outcome.Receipt.Digest || pending.CycleRecord.ApprovalID != appr.ID {
		return RSICycleRecord{}, false, errors.New("rsi: pending promotion does not match approval")
	}
	if pending.EvidenceSource != "trusted-runtime" {
		return RSICycleRecord{}, false, errors.New("rsi: pending promotion lacks trusted runtime evidence")
	}
	o.mu.Lock()
	if pending.ExpectedRevision == nil {
		o.mu.Unlock()
		return RSICycleRecord{}, true, errors.New("rsi: pending promotion has no expected champion revision")
	}
	expectedRev := *pending.ExpectedRevision
	ws := o.evolutionWorkspace
	if err := restorePromotionArtifacts(ws, pending); err != nil {
		o.mu.Unlock()
		return RSICycleRecord{}, true, err
	}
	o.mu.Unlock()

	if strings.EqualFold(appr.ResolvedByType, string(promotioncore.PrincipalCandidate)) {
		return RSICycleRecord{}, true, fmt.Errorf("promotion denied: 候选不得自我批准")
	}
	if err := interaction.ValidateCandidateArtifact(ws, pending.Candidate); err != nil {
		return RSICycleRecord{}, true, err
	}

	now := time.Now().UTC()
	subject := promotioncore.PromotionSubject{
		Kind:       pending.Candidate.TargetKind,
		ID:         pending.Candidate.ID,
		Generation: pending.SourceRev,
		Principal: promotioncore.Principal{
			ID:   pending.Candidate.ID,
			Type: promotioncore.PrincipalCandidate,
		},
	}
	evidence := promotioncore.Evidence{
		Digest:     promotioncore.PromotionDigest(promotioncore.PrefixEvidence, pending.Outcome.Receipt.ReceiptID, pending.Outcome.Receipt.Digest, pending.Candidate.ID),
		ReceiptIDs: []string{pending.Outcome.Receipt.ReceiptID},
		GatePassed: pending.Outcome.Verdict.Passed,
		Coverage:   len(pending.Outcome.Cases),
	}
	decider := promotioncore.Principal{ID: appr.ResolvedBy, Type: promotioncore.PrincipalUser}
	decisionRecord := &promotioncore.Decision{
		DecisionID:     promotiondecision.DecisionDigest(subject, decider, evidence.Digest, now),
		CandidateID:    pending.Candidate.ID,
		DecidedBy:      decider,
		EvidenceDigest: evidence.Digest,
		Reason:         pending.Objective,
		DecidedAt:      now,
	}
	decisionRes, err := promotiondecision.DecidePromotion(subject, decisionRecord, evidence)
	if err != nil {
		return RSICycleRecord{}, true, err
	}
	o.mu.Lock()
	prevRev := o.championTable.CurrentRevision()
	if prevRev != expectedRev {
		o.mu.Unlock()
		return RSICycleRecord{}, true, fmt.Errorf("rsi: champion revision changed: expected %d, actual %d", expectedRev, prevRev)
	}
	cand, err := o.evolutionStore.TransitionCAS(pending.Candidate.ID, pending.Candidate.Revision, interaction.EvolutionPromoted, interaction.EvolutionActorOperator)
	if err != nil {
		o.mu.Unlock()
		return RSICycleRecord{}, true, err
	}

	prevChampion, hasPrev := o.championTable.Lookup(pending.TargetID)
	if !hasPrev {
		if seeded, ok := baselineChampionForTarget(pending.TargetID); ok {
			prevChampion = seeded
			hasPrev = true
		}
	}
	nextChampion := promotioncore.Champion{
		ID:         pending.TargetID,
		Version:    pending.SourceRev,
		Digest:     cand.SnapshotHash,
		Generation: fmt.Sprintf("gen-%d", prevRev+1),
	}
	if err := o.championTable.Switch(expectedRev, nextChampion); err != nil {
		o.mu.Unlock()
		return RSICycleRecord{}, true, err
	}
	if hasPrev {
		o.championHistory[pending.TargetID] = append(o.championHistory[pending.TargetID], prevChampion)
	}
	rec := pending.CycleRecord
	rec.WaitingApproval = false
	rec.DecisionID = decisionRes.DecisionID
	if err := o.applyPromotedBindingLocked(cand, pending.TargetID, &rec); err != nil {
		rollbackErr := o.championTable.Switch(o.championTable.CurrentRevision(), prevChampion)
		o.mu.Unlock()
		return rec, true, errors.Join(err, rollbackErr)
	}
	versionErr := o.creationChain.RecordVersion("evolution."+pending.TargetID, nextChampion.Version, nextChampion.Digest)
	rec.Promoted = true
	rec.PreviousRevision = prevRev
	rec.ChampionRevision = o.championTable.CurrentRevision()
	rec.Champion = nextChampion
	o.cycleHistory = append(o.cycleHistory, rec)
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
	o.mu.Unlock()
	traceErr := o.recordCycleTraceAndMemory(ctx, cand, rec, nil, true)
	return rec, true, errors.Join(versionErr, persistErr, traceErr)
}

func (o *rsiOrchestrator) AcquireCapability(ctx context.Context, req RSIAcquireCapabilityRequest) (RSIAcquireCapabilityResponse, error) {
	if o == nil {
		return RSIAcquireCapabilityResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	spec := acquisition.CandidateSpec{
		Namespace:   strings.TrimSpace(req.Namespace),
		Name:        strings.TrimSpace(req.Name),
		Version:     strings.TrimSpace(req.Version),
		Capability:  strings.TrimSpace(req.Capability),
		Description: strings.TrimSpace(req.Description),
		Write:       req.Write,
	}
	if spec.Namespace == "" {
		spec.Namespace = "rsi.local"
	}
	if spec.Version == "" {
		spec.Version = "1.0.0"
	}

	o.mu.Lock()
	simFixtures := o.simulationFixtures
	o.mu.Unlock()

	if !simFixtures && !req.ForceRebuild && o.kernelContainer != nil {
		capID := capability.ParseCapabilityID(spec.Capability)
		if o.kernelContainer.ToolRegistry != nil {
			if _, exists := o.kernelContainer.ToolRegistry.Get(ctx, spec.Capability); exists {
				return RSIAcquireCapabilityResponse{
					PluginKey:          "existing:" + spec.Capability,
					ReadOnly:           !spec.Write,
					ReusedExisting:     true,
					RegisteredInKernel: true,
					ReleaseStatus:      "existing",
				}, nil
			}
		}
		if o.kernelContainer.CapabilityProviders != nil {
			existingDefs := o.kernelContainer.CapabilityProviders.ListByCapability(capID)
			if len(existingDefs) > 0 {
				return RSIAcquireCapabilityResponse{
					PluginKey:          string(existingDefs[0].ID),
					ReadOnly:           !spec.Write,
					ReusedExisting:     true,
					RegisteredInKernel: true,
					ReleaseStatus:      "existing",
				}, nil
			}
		}
	}
	if !simFixtures {
		return o.acquireCapabilityProduction(ctx, req, spec)
	}

	authorID := strings.TrimSpace(req.AuthorID)
	if authorID == "" {
		authorID = "candidate-builder"
	}
	verifierID := strings.TrimSpace(req.VerifierID)
	if verifierID == "" {
		verifierID = "independent-verifier"
	}
	approverID := strings.TrimSpace(req.ApproverID)
	if approverID == "" {
		approverID = "local-operator"
	}
	publisherID := strings.TrimSpace(req.PublisherID)
	if publisherID == "" {
		publisherID = "local-operator"
	}

	var candidatePlugin acquisition.CandidatePlugin
	var receipt acquisition.EvaluationReceipt
	var digest string
	var buildLog string
	registered, err := o.candidateCatalog.Register(ctx, spec)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	candidatePlugin = registered
	sum := sha256.Sum256(candidatePlugin.Manifest)
	digest = hex.EncodeToString(sum[:])
	receipt = acquisition.EvaluationReceipt{
		ArtifactKey:    spec.Namespace + "." + spec.Name,
		ArtifactDigest: digest,
		VerifierID:     verifierID,
		Cases:          2,
		PassedCases:    2,
		NegativeCases:  1,
		IssuedAt:       time.Now().UTC(),
	}

	artifact := acquisition.ArtifactRef{
		Key:      spec.Namespace + "." + spec.Name,
		AuthorID: authorID,
		Digest:   digest,
	}
	approval := acquisition.Approval{
		ApproverID: approverID,
		ApprovedAt: time.Now().UTC(),
	}
	pubReq, err := o.creationChain.Request(ctx, artifact, receipt, approval)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: buildLog}, err
	}
	published, err := o.creationChain.Publish(ctx, pubReq.ID, publisherID)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: buildLog}, err
	}
	if err := o.creationChain.RecordVersion(artifact.Key, spec.Version, digest); err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: buildLog}, err
	}

	workflowOutputs := make(map[string]string)
	var replaySteps int
	workflowPlan := acquisition.WorkflowPlan{
		Name: candidatePlugin.Key,
		Steps: []acquisition.WorkflowStep{
			{Node: acquisition.WorkflowNode{ID: "prepare", Tool: spec.Capability, Effect: acquisition.WorkflowRead}},
			{Node: acquisition.WorkflowNode{ID: "verify", Tool: spec.Capability, DependsOn: []string{"prepare"}, Effect: acquisition.WorkflowRead}},
		},
	}
	transcript, replayErr := acquisition.Replay(ctx, o.replayRegistry, pubReq.ID, workflowPlan, acquisition.WorkflowCheckpoint{}, acquisition.NodeInvokerFunc(func(ctx context.Context, node acquisition.WorkflowNode) (string, error) {
		return "verified:" + node.ID + ":" + node.Tool, nil
	}))
	if replayErr != nil {
		return RSIAcquireCapabilityResponse{}, replayErr
	}
	replaySteps = len(transcript.Calls)

	identity := acquisition.ArtifactIdentity{Namespace: spec.Namespace, Name: spec.Name, Version: spec.Version, ArtifactHash: digest}
	sig, err := acquisition.SignArtifact(identity, "rsi-default", o.releasePrivateKey)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: buildLog}, err
	}
	releaseRec, err := o.releaseRegistry.Register(identity, sig)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: buildLog}, err
	}
	if err := o.releaseRegistry.Publish(spec.Namespace, spec.Name, spec.Version); err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: buildLog}, err
	}
	releaseStatus := "published"
	if releaseRec.Revoked {
		releaseStatus = "revoked"
	}

	registeredInKernel := false
	if o.kernelContainer != nil {
		if err := registerPromotedProviderBinding(o.kernelContainer, interaction.EvolutionCandidate{
			ID:              candidatePlugin.Key,
			TargetKind:      interaction.EvolutionTargetKindPlugin,
			TargetID:        spec.Capability,
			ArtifactDigest:  digest,
			ContractVersion: "plugin-v1",
			EntryPoint:      "index.js",
			SnapshotHash:    digest,
		}); err != nil {
			return RSIAcquireCapabilityResponse{BuildLog: buildLog}, err
		}
		registeredInKernel = true
	}

	capRecord := RSICapabilityRecord{
		PluginKey:   candidatePlugin.Key,
		Capability:  spec.Capability,
		RequestID:   published.ID,
		Version:     spec.Version,
		PublisherID: published.PublisherID,
		RecordedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	o.mu.Lock()
	o.capabilities = append(o.capabilities, capRecord)
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	if persistErr != nil {
		return RSIAcquireCapabilityResponse{BuildLog: buildLog}, persistErr
	}

	return RSIAcquireCapabilityResponse{
		PluginKey:          candidatePlugin.Key,
		ReadOnly:           candidatePlugin.ReadOnly,
		RegisteredInKernel: registeredInKernel,
		PublishRequest:     published,
		ReplaySteps:        replaySteps,
		ReleaseStatus:      releaseStatus,
		VersionCount:       len(o.creationChain.Versions(artifact.Key)),
		BuildLog:           buildLog,
		WorkflowOutputs:    workflowOutputs,
	}, nil
}

func (o *rsiOrchestrator) acquireCapabilityProduction(ctx context.Context, req RSIAcquireCapabilityRequest, spec acquisition.CandidateSpec) (RSIAcquireCapabilityResponse, error) {
	if err := ctx.Err(); err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	if req.HarnessInvoker != nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: caller-provided harness invoker is not permitted in production capability acquisition", ErrProductionEvaluatorUnavailable)
	}
	if o.kernelContainer == nil ||
		o.kernelContainer.RuntimeSupervisor == nil ||
		o.kernelContainer.CandidateMgr == nil ||
		o.kernelContainer.ContributionInstaller == nil ||
		o.kernelContainer.UpdateGenerationMgr == nil ||
		o.kernelContainer.DevModeRegistry == nil ||
		o.kernelContainer.DevModePipeline == nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	if strings.TrimSpace(req.ManifestJSON) == "" || strings.TrimSpace(req.EntryCode) == "" {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	if o.trustedCases == nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	probeCases, probeErr := o.trustedCases.PluginCases(ctx, interaction.EvolutionCandidate{TargetKind: interaction.EvolutionTargetKindPlugin, TargetID: spec.Capability}, spec.Capability)
	if probeErr != nil || len(probeCases) == 0 {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	for _, perm := range req.Permissions {
		if !spec.Write && strings.Contains(strings.ToLower(strings.TrimSpace(perm.Permission)), "write") {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("rsi: read-only capability %s cannot request write permission %s", spec.Capability, perm.Permission)
		}
	}
	authorID := strings.TrimSpace(req.AuthorID)
	if authorID == "" {
		authorID = "candidate-builder"
	}
	verifierID := strings.TrimSpace(req.VerifierID)
	if verifierID == "" {
		verifierID = "independent-verifier"
	}
	approverID := strings.TrimSpace(req.ApproverID)
	if approverID == "" {
		approverID = "local-operator"
	}
	publisherID := strings.TrimSpace(req.PublisherID)
	if publisherID == "" {
		publisherID = "local-operator"
	}

	buildWorkspace := interaction.NewEvolutionBuildWorkspace()
	if o.evolutionWorkspace != nil {
		buildWorkspace = o.evolutionWorkspace
	}
	cand, err := interaction.NewEvolutionPluginBuilder(buildWorkspace).Build(interaction.EvolutionProposal{
		ID:     fmt.Sprintf("acq-%d", time.Now().UTC().UnixNano()),
		Kind:   interaction.EvolutionTargetKindPlugin,
		Target: spec.Capability,
	}, interaction.CandidateSnapshot{
		Target:   spec.Capability,
		Revision: spec.Version,
		Payload: map[string]string{
			"kind":         "plugin",
			"manifestJson": req.ManifestJSON,
			"entryCode":    req.EntryCode,
		},
	})
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	if err := interaction.ValidateCandidateArtifact(buildWorkspace, cand); err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	snapshot, err := buildWorkspace.SnapshotPluginCandidate(cand)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	manifestBytes, ok := snapshot.Read(cand.ArtifactRef)
	if !ok {
		return RSIAcquireCapabilityResponse{}, errors.New("rsi: candidate manifest missing from snapshot")
	}
	entryRef := strings.TrimSuffix(cand.ArtifactRef, "manifest.json") + cand.EntryPoint
	entryBytes, ok := snapshot.Read(entryRef)
	if !ok {
		return RSIAcquireCapabilityResponse{}, errors.New("rsi: candidate entry missing from snapshot")
	}

	tempDir, err := os.MkdirTemp("", "rsi-acquire-*")
	if err != nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("rsi: create candidate temp dir: %w", err)
	}
	defer os.RemoveAll(tempDir)
	manifestPath := filepath.Join(tempDir, "manifest.json")
	if err := os.WriteFile(manifestPath, manifestBytes, 0o600); err != nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("rsi: materialize candidate manifest: %w", err)
	}
	entryPath := filepath.Join(tempDir, cand.EntryPoint)
	if err := os.MkdirAll(filepath.Dir(entryPath), 0o700); err != nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("rsi: prepare candidate entry dir: %w", err)
	}
	if err := os.WriteFile(entryPath, entryBytes, 0o600); err != nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("rsi: materialize candidate entry: %w", err)
	}

	registeredPlugin, err := o.candidateCatalog.Register(ctx, spec)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}

	wsID := dev_mode.WorkspaceID("rsi-acq-" + cand.ID)
	extID := spec.Namespace + "/" + spec.Name
	if _, err := o.kernelContainer.DevModeRegistry.Register(ctx, dev_mode.RegisterWorkspaceInput{
		WorkspaceID:   wsID,
		ExtensionID:   dev_mode.ExtensionID(extID),
		PathReference: tempDir,
		ManifestPath:  manifestPath,
	}); err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	defer func() {
		_ = o.kernelContainer.DevModeRegistry.Remove(wsID)
	}()

	rev, err := o.kernelContainer.DevModePipeline.BuildCandidate(ctx, wsID, dev_mode.BuildOptions{})
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	candidateRunner := extensionkernel.NewProductionCandidateRunner(
		o.kernelContainer.RuntimeSupervisor,
		o.kernelContainer.ContributionInstaller,
		o.kernelContainer.UpdateGenerationMgr,
		o.kernelContainer.CandidateMgr,
		tempDir,
	)
	startedCandidateID, err := candidateRunner.StartCandidate(ctx, wsID, rev)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	discardCandidate := true
	defer func() {
		if discardCandidate {
			_ = o.kernelContainer.CandidateMgr.DiscardCandidate(context.Background(), startedCandidateID)
		}
	}()

	pluginCases, casesErr := o.trustedCases.PluginCases(ctx, cand, spec.Capability)
	if casesErr != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, casesErr
	}
	contractReceipt, err := candidateRunner.VerifyCandidateContract(ctx, acquisition.CandidateContractRequest{
		CandidateID:    startedCandidateID,
		DefinitionHash: rev.ArtifactHash,
		Namespace:      extID,
		Capability:     spec.Capability,
		Cases:          pluginCases,
	})
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	if !contractReceipt.PromotionEligible() {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, fmt.Errorf("rsi: capability candidate failed verification: verdict=%s passed=%d failed=%d negative=%d negativePassed=%d", contractReceipt.Verdict, contractReceipt.Passed, contractReceipt.Failed, contractReceipt.NegativeCases, contractReceipt.NegativePassed)
	}

	sum := sha256.Sum256(manifestBytes)
	digest := hex.EncodeToString(sum[:])
	evalReceipt := acquisition.EvaluationReceipt{
		ArtifactKey:    registeredPlugin.Key,
		ArtifactDigest: digest,
		VerifierID:     verifierID,
		Cases:          contractReceipt.Passed + contractReceipt.Failed,
		PassedCases:    contractReceipt.Passed,
		NegativeCases:  contractReceipt.NegativeCases,
		IssuedAt:       time.Now().UTC(),
	}
	artifact := acquisition.ArtifactRef{
		Key:      registeredPlugin.Key,
		AuthorID: authorID,
		Digest:   digest,
	}
	approval := acquisition.Approval{
		ApproverID: approverID,
		ApprovedAt: time.Now().UTC(),
	}
	pubReq, err := o.creationChain.Request(ctx, artifact, evalReceipt, approval)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	published, err := o.creationChain.Publish(ctx, pubReq.ID, publisherID)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	if err := o.creationChain.RecordVersion(artifact.Key, spec.Version, digest); err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}

	identity := acquisition.ArtifactIdentity{Namespace: spec.Namespace, Name: spec.Name, Version: spec.Version, ArtifactHash: digest}
	sig, err := acquisition.SignArtifact(identity, "rsi-default", o.releasePrivateKey)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	releaseRec, err := o.releaseRegistry.Register(identity, sig)
	if err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	if err := o.releaseRegistry.Publish(spec.Namespace, spec.Name, spec.Version); err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	releaseStatus := "published"
	if releaseRec.Revoked {
		releaseStatus = "revoked"
	}

	if err := o.kernelContainer.CandidateMgr.HealthCandidate(ctx, startedCandidateID); err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	if err := o.kernelContainer.CandidateMgr.PromoteCandidate(ctx, startedCandidateID); err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	discardCandidate = false
	if err := registerPromotedProviderBinding(o.kernelContainer, interaction.EvolutionCandidate{
		ID:              startedCandidateID,
		TargetKind:      interaction.EvolutionTargetKindPlugin,
		TargetID:        spec.Capability,
		ArtifactDigest:  digest,
		ContractVersion: "plugin-v1",
		EntryPoint:      cand.EntryPoint,
		SnapshotHash:    digest,
	}); err != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, err
	}
	o.kernelContainer.InvalidateRouteState()

	capRecord := RSICapabilityRecord{
		PluginKey:   registeredPlugin.Key,
		Capability:  spec.Capability,
		RequestID:   published.ID,
		Version:     spec.Version,
		PublisherID: published.PublisherID,
		RecordedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	o.mu.Lock()
	o.capabilities = append(o.capabilities, capRecord)
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	if persistErr != nil {
		return RSIAcquireCapabilityResponse{BuildLog: "dev_mode:" + string(rev.RevisionID)}, persistErr
	}

	return RSIAcquireCapabilityResponse{
		PluginKey:          registeredPlugin.Key,
		ReadOnly:           registeredPlugin.ReadOnly,
		RegisteredInKernel: true,
		PublishRequest:     published,
		ReplaySteps:        contractReceipt.Passed,
		ReleaseStatus:      releaseStatus,
		VersionCount:       len(o.creationChain.Versions(artifact.Key)),
		BuildLog:           "dev_mode:" + string(rev.RevisionID),
		WorkflowOutputs:    map[string]string{"candidateId": startedCandidateID, "instanceId": contractReceipt.InstanceID},
	}, nil
}

func (o *rsiOrchestrator) Status(ctx context.Context, spaceID string) (RSIStatusResponse, error) {
	if o == nil || strings.TrimSpace(spaceID) == "" {
		return RSIStatusResponse{}, errors.New("rsi: authenticated space is required for status")
	}
	if err := ctx.Err(); err != nil {
		return RSIStatusResponse{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	settingsView, err := o.inspectSelfControlLocked("")
	if err != nil {
		return RSIStatusResponse{}, err
	}
	goals, err := o.evolutionStore.ListGoals(ctx, spaceID, "", 50, 0)
	if err != nil {
		return RSIStatusResponse{}, err
	}
	var catalog []coresystem.SettingDescriptor
	if o.settingsCatalog != nil {
		catalog = o.settingsCatalog.List()
	}
	pendingApprovals, err := o.listPendingApprovalsLocked(spaceID)
	if err != nil {
		return RSIStatusResponse{}, err
	}
	cycles := make([]RSICycleRecord, 0)
	for _, cycle := range o.cycleHistory {
		if cycle.SpaceID == spaceID {
			cycles = append(cycles, cycle)
		}
	}
	reflections := make([]RSIReflectionRecord, 0)
	for _, reflection := range o.reflectionHistory {
		owner, _, found := strings.Cut(reflection.ScopeKey, "|")
		if found && owner == spaceID {
			reflections = append(reflections, reflection)
		}
	}
	return RSIStatusResponse{
		ScopeLimitations:   []string{"Unscoped champion, breaker, self-control and capability histories are unavailable in space-scoped status"},
		Ready:              true,
		ChampionRevision:   o.championTable.CurrentRevision(),
		EvolutionCount:     o.evolutionStore.CountForSpace(spaceID),
		Goals:              goals,
		AutoReflectEnabled: o.IsAutoReflectEnabled(),
		AutoEvolveEnabled:  o.IsAutoEvolveEnabled(),
		CycleHistory:       cycles,
		ReflectionHistory:  reflections,
		SelfSettings:       settingsView,
		SettingCatalog:     catalog,
		PendingApprovals:   pendingApprovals,
		StateRevision:      o.stateRevision,
	}, nil
}
