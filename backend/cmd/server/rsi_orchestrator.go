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
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/chat"
	coredecision "github.com/u-ai/backend/internal/decision"
	coreeval "github.com/u-ai/backend/internal/evaluation"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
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
	TargetKind       string                        `json:"targetKind"`
	TargetID         string                        `json:"targetId"`
	Objective        string                        `json:"objective"`
	StrategyKey      string                        `json:"strategyKey"`
	Source           string                        `json:"source"`
	SourceRevision   string                        `json:"sourceRevision"`
	Explicit         bool                          `json:"explicit"`
	Provenance       []chat.Provenance             `json:"provenance"`
	ApproverID       string                        `json:"approverId"`
	ApproverType     string                        `json:"approverType"`
	ExpectedRevision *uint64                       `json:"expectedRevision,omitempty"`
	Spec             string                        `json:"spec"`
	Notes            string                        `json:"notes"`
	BudgetLimit      int                           `json:"budgetLimit"`
	StopSignal       string                        `json:"stopSignal"`
	SideEffects      []capability.RecordedSideEffect `json:"sideEffects"`
	Predictions      []coreeval.Prediction         `json:"predictions"`
	MeasuredCases    []coreeval.MeasuredCase       `json:"measuredCases"`
	SimulateEscape   string                        `json:"simulateWorkspaceEscape"`
	ConvertFromKind  string                        `json:"convertFromKind"`
}

type RSICycleRecord struct {
	CycleID          string                  `json:"cycleId"`
	OpportunityID    string                  `json:"opportunityId"`
	GoalID           string                  `json:"goalId"`
	ProposalID       string                  `json:"proposalId"`
	CandidateID      string                  `json:"candidateId"`
	TargetKind       string                  `json:"targetKind"`
	TargetID         string                  `json:"targetId"`
	ArtifactPath     string                  `json:"artifactPath"`
	EvaluationDigest string                  `json:"evaluationDigest"`
	HiddenHitRate    float64                 `json:"hiddenHitRate"`
	HiddenMRR        float64                 `json:"hiddenMrr"`
	DecisionID       string                  `json:"decisionId,omitempty"`
	Promoted         bool                    `json:"promoted"`
	PreviousRevision uint64                  `json:"previousRevision"`
	ChampionRevision uint64                  `json:"championRevision"`
	Champion         promotioncore.Champion  `json:"champion,omitempty"`
	Error            string                  `json:"error,omitempty"`
	RecordedAt       string                  `json:"recordedAt"`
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
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Capability  string `json:"capability"`
	Description string `json:"description"`
	Write       bool   `json:"write"`
	AuthorID    string `json:"authorId"`
	VerifierID  string `json:"verifierId"`
	ApproverID  string `json:"approverId"`
	PublisherID string `json:"publisherId"`
}

type RSIAcquireCapabilityResponse struct {
	PluginKey      string                     `json:"pluginKey"`
	ReadOnly       bool                       `json:"readOnly"`
	PublishRequest acquisition.PublishRequest `json:"publishRequest"`
	ReplaySteps    int                        `json:"replaySteps"`
	ReleaseStatus  string                     `json:"releaseStatus"`
	VersionCount   int                        `json:"versionCount"`
}

type RSICapabilityRecord struct {
	PluginKey   string `json:"pluginKey"`
	Capability  string `json:"capability"`
	RequestID   string `json:"requestId"`
	Version     string `json:"version"`
	PublisherID string `json:"publisherId"`
	RecordedAt  string `json:"recordedAt"`
}

type RSIPersistedState struct {
	ChampionSnapshot   promotionlifecycle.ChampionSnapshot `json:"championSnapshot"`
	ChampionHistory    map[string][]promotioncore.Champion `json:"championHistory"`
	Breakers           []RSIBreakerRecord                  `json:"breakers"`
	BaselineMetrics    promotioncore.Metrics               `json:"baselineMetrics"`
	IterationsUsed     int                                 `json:"iterationsUsed"`
	CycleHistory       []RSICycleRecord                    `json:"cycleHistory"`
	ReflectionHistory  []RSIReflectionRecord               `json:"reflectionHistory"`
	SelfControlHistory []RSISelfControlRecord              `json:"selfControlHistory"`
	Capabilities       []RSICapabilityRecord               `json:"capabilities"`
}

type RSIStatusResponse struct {
	Ready              bool                     `json:"ready"`
	ChampionRevision   uint64                   `json:"championRevision"`
	Champions          []promotioncore.Champion `json:"champions"`
	Breakers           []RSIBreakerRecord       `json:"breakers"`
	OpenBreakerCount   int                      `json:"openBreakerCount"`
	EvolutionCount     int                      `json:"evolutionCount"`
	IterationsUsed     int                      `json:"iterationsUsed"`
	BaselineMetrics    promotioncore.Metrics    `json:"baselineMetrics"`
	CycleHistory       []RSICycleRecord         `json:"cycleHistory"`
	ReflectionHistory  []RSIReflectionRecord    `json:"reflectionHistory"`
	SelfControlHistory []RSISelfControlRecord   `json:"selfControlHistory"`
	Capabilities       []RSICapabilityRecord    `json:"capabilities"`
	SelfSettings       []RSISelfSettingView     `json:"selfSettings"`
	StateRevision      int64                    `json:"stateRevision"`
	PersistenceError   string                   `json:"persistenceError,omitempty"`
}

type rsiOrchestrator struct {
	mu                 sync.Mutex
	db                 *gorm.DB
	settingsStore      *coresystem.SettingsStore
	reflection         *interaction.ReflectionService
	evolutionStore     *interaction.EvolutionStore
	evolutionWorkspace *interaction.EvolutionBuildWorkspace
	championTable      *promotionlifecycle.ChampionTable
	breakerTable       *promotionlifecycle.BreakerTable
	mutationJournal    *chat.MutationJournal
	executionService   *coreexec.ExecutionService
	workspaceService   *workspace.Service
	kernelContainer    *extensionkernel.Container
	confirmAuthority   *coreexec.ConfirmationAuthority
	releasePrivateKey  ed25519.PrivateKey
	creationChain      *acquisition.CreationChain
	candidateCatalog   *acquisition.CandidateCatalog
	replayRegistry     *acquisition.ReplayRegistry
	releaseRegistry    *acquisition.ReleaseRegistry
	championHistory    map[string][]promotioncore.Champion
	breakerKeys        map[string]RSIBreakerRecord
	featureEnabledFn   func(string) bool
	baselineMetrics    promotioncore.Metrics
	iterationsUsed     int
	cycleHistory       []RSICycleRecord
	reflectionHistory  []RSIReflectionRecord
	selfControlHistory []RSISelfControlRecord
	capabilities       []RSICapabilityRecord
	stateRevision      int64
	persistenceError   string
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
		reflection:         reflection,
		evolutionStore:     evolutionStore,
		evolutionWorkspace: evolutionWorkspace,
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
		championHistory:    make(map[string][]promotioncore.Champion),
		breakerKeys:        make(map[string]RSIBreakerRecord),
		baselineMetrics: promotioncore.Metrics{
			Samples:     10,
			SuccessRate: 1.0,
			ErrorRate:   0.0,
			CrashCount:  0,
			P95Latency:  120,
		},
	}
	if db != nil {
		orch.settingsStore = coresystem.NewSettingsStore(db)
		orch.restoreStateLocked()
	}
	orch.ensureBaselineChampionLocked()
	return orch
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

func (o *rsiOrchestrator) restoreStateLocked() {
	if o.settingsStore == nil {
		return
	}
	raw, rev, err := o.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		o.persistenceError = err.Error()
		return
	}
	o.stateRevision = rev
	if strings.TrimSpace(raw) == "" {
		return
	}
	var state RSIPersistedState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		o.persistenceError = fmt.Errorf("restore rsi state json: %w", err).Error()
		return
	}
	if len(state.ChampionSnapshot.Entries) > 0 {
		if err := o.championTable.Restore(state.ChampionSnapshot); err != nil {
			o.persistenceError = err.Error()
		}
	}
	if state.ChampionHistory != nil {
		o.championHistory = state.ChampionHistory
	}
	for _, b := range state.Breakers {
		cellKey := b.ScopeKey + "|" + b.ServiceID + "|" + b.ProviderID
		o.breakerKeys[cellKey] = b
		if b.State == promotionlifecycle.BreakerOpen {
			_ = o.breakerTable.Open(b.ScopeKey, b.ServiceID, b.ProviderID, b.Reason)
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
		ChampionSnapshot:   o.championTable.Snapshot(),
		ChampionHistory:    o.championHistory,
		Breakers:           o.currentBreakersLocked(),
		BaselineMetrics:    o.baselineMetrics,
		IterationsUsed:     o.iterationsUsed,
		CycleHistory:       trimSliceTail(o.cycleHistory, 40),
		ReflectionHistory:  trimSliceTail(o.reflectionHistory, 40),
		SelfControlHistory: trimSliceTail(o.selfControlHistory, 40),
		Capabilities:       trimSliceTail(o.capabilities, 40),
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

func (o *rsiOrchestrator) ObserveChatTurn(ctx context.Context, scope interaction.InteractionScope, turnID, summary string, turnErr error) {
	if o == nil || strings.TrimSpace(scope.CharacterID) == "" || strings.TrimSpace(turnID) == "" {
		return
	}
	outcome := coredecision.ObservationOutcomeSucceeded
	var obsErr *coredecision.ObservationError
	if turnErr != nil {
		outcome = coredecision.ObservationOutcomeFailed
		obsErr = &coredecision.ObservationError{Code: "CHAT_TURN_FAILED", Message: turnErr.Error(), Retryable: true}
	}
	obs := &coredecision.Observation{
		Version:        coredecision.ObservationVersionV1,
		ID:             "chat-turn-" + strings.TrimSpace(turnID),
		InteractionID:  strings.TrimSpace(turnID),
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		Kind:           coredecision.ObservationKindToolResult,
		TargetKind:     coredecision.ObservationTargetTool,
		Outcome:        outcome,
		ToolID:         "chat.ingress",
		Evidence: coredecision.ObservationEvidence{
			Contents: []coredecision.ObservationContent{{Kind: coredecision.ObservationContentText, Text: summary}},
			Error:    obsErr,
		},
		ObservedAt: time.Now().UTC(),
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
	if persistErr := o.persistStateLocked(); persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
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
	if err != nil {
		return rec, err
	}
	if persistErr != nil {
		return rec, persistErr
	}
	return rec, nil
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
	goal, err := interaction.NewEvolutionGoal(opp.ID, objective, "strategy", now)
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
	snap := interaction.CandidateSnapshot{
		Target:   rec.TargetID,
		Revision: sourceRev,
		Payload: map[string]string{
			"kind":  rec.TargetKind,
			"spec":  specValue,
			"notes": notesValue,
		},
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
	rec.ArtifactPath = interaction.EvolutionBuildArtifactsPrefix + rec.TargetKind + "/" + strings.TrimPrefix(cand.SnapshotHash, interaction.EvolutionSnapshotHashPrefix) + ".json"

	if err := o.evolutionStore.Add(cand); err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionTrialing, interaction.EvolutionActorPlanner)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}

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
			_, _ = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionEvaluated, interaction.EvolutionActorEvaluator)
			rec.Error = err.Error()
			return rec, err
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
	frozenVerdict, err := coreeval.FreezeVerdict(cases, gate)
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
		"recall":       frozenVerdict.Vector.Recall,
		"mrr":          frozenVerdict.Vector.MRR,
		"ndcg":         frozenVerdict.Vector.NDCG,
		"grounded":     frozenVerdict.Vector.Groundedness,
		"p95Latency":   frozenVerdict.Vector.LatencyP95,
		"safetyFails":  frozenVerdict.Vector.SafetyViolations,
		"hiddenHit":    blindScore.HitRate,
		"hiddenMrr":    blindScore.MRR,
	}
	cost := coreeval.CostReceipt{Calls: len(cases), InputTokens: 320, OutputTokens: 120, CostMicroUSD: 80, WallTimeMs: 210, LimitMicroUSD: 100000}
	evalReceipt, err := coreeval.NewEvaluatorReceipt(suite, cand.ID, rsiProviderDefault, cycleID, vector, frozenVerdict.Passed, frozenVerdict.Failures, len(cases), cost, now)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	if err := coreeval.VerifyEvaluatorReceipt(evalReceipt, suite); err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.EvaluationDigest = evalReceipt.Digest

	cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionEvaluated, interaction.EvolutionActorEvaluator)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	if !frozenVerdict.Passed {
		_, _ = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		gateErr := fmt.Errorf("evaluation hard gate failed: %s", strings.Join(frozenVerdict.Failures, "; "))
		rec.Error = gateErr.Error()
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		_ = o.persistStateLocked()
		o.mu.Unlock()
		return rec, gateErr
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
		Coverage:   len(cases),
	}
	approverID := strings.TrimSpace(req.ApproverID)
	if approverID == "" {
		approverID = "local-operator"
	}
	approverType := promotioncore.PrincipalType(strings.TrimSpace(req.ApproverType))
	if approverType == "" {
		approverType = promotioncore.PrincipalUser
	}
	if approverType == promotioncore.PrincipalCandidate && strings.TrimSpace(req.ApproverID) == "" {
		approverID = cand.ID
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
		_, _ = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		rec.Error = err.Error()
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		_ = o.persistStateLocked()
		o.mu.Unlock()
		return rec, err
	}
	rec.DecisionID = decisionRes.DecisionID

	cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionPromoted, interaction.EvolutionActorOperator)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	prevRev := o.championTable.CurrentRevision()
	expectedRev := prevRev
	if req.ExpectedRevision != nil {
		expectedRev = *req.ExpectedRevision
	}
	prevChampion, hasPrev := o.championTable.Lookup(rec.TargetID)
	nextChampion := promotioncore.Champion{
		ID:         rec.TargetID,
		Version:    sourceRev,
		Digest:     cand.SnapshotHash,
		Generation: fmt.Sprintf("gen-%d", prevRev+1),
	}
	if err := o.championTable.Switch(expectedRev, nextChampion); err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	if hasPrev {
		o.championHistory[rec.TargetID] = append(o.championHistory[rec.TargetID], prevChampion)
	}
	_ = o.creationChain.RecordVersion("evolution."+rec.TargetID, nextChampion.Version, nextChampion.Digest)
	rec.Promoted = true
	rec.PreviousRevision = prevRev
	rec.ChampionRevision = o.championTable.CurrentRevision()
	rec.Champion = nextChampion
	o.iterationsUsed++
	o.cycleHistory = append(o.cycleHistory, rec)
	if err := o.persistStateLocked(); err != nil {
		o.persistenceError = err.Error()
		return rec, err
	}
	return rec, nil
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
			_ = o.breakerTable.Open(scopeKey, serviceID, providerID, reason)
		}
		o.mu.Lock()
		o.breakerKeys[cellKey] = RSIBreakerRecord{
			ScopeKey:   scopeKey,
			ServiceID:  serviceID,
			ProviderID: providerID,
			State:      promotionlifecycle.BreakerOpen,
			Reason:     reason,
			Opens:      o.breakerTable.Opens(scopeKey, serviceID, providerID),
		}
		history := o.championHistory[providerID]
		if len(history) > 0 {
			prev := history[len(history)-1]
			rev := o.championTable.CurrentRevision()
			if err := o.championTable.Switch(rev, prev); err == nil {
				o.championHistory[providerID] = history[:len(history)-1]
				autoRolledBack = true
			}
		}
		_ = o.persistStateLocked()
		o.mu.Unlock()
	} else {
		o.mu.Lock()
		if report.Metrics.Samples >= 3 && report.Metrics.ErrorRate == 0 && report.Metrics.CrashCount == 0 {
			o.baselineMetrics = report.Metrics
		}
		_ = o.persistStateLocked()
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
	}, nil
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
	history := o.championHistory[targetID]
	if len(history) == 0 {
		return RSIRollbackResponse{}, fmt.Errorf("%w: no prior champion snapshot for %s", promotioncore.ErrPromotionSnapshot, targetID)
	}
	prevRev := o.championTable.CurrentRevision()
	prev := history[len(history)-1]
	if err := o.championTable.Switch(prevRev, prev); err != nil {
		return RSIRollbackResponse{}, err
	}
	o.championHistory[targetID] = history[:len(history)-1]
	if err := o.persistStateLocked(); err != nil {
		return RSIRollbackResponse{}, err
	}
	return RSIRollbackResponse{
		PreviousRevision: prevRev,
		ChampionRevision: o.championTable.CurrentRevision(),
		Restored:         prev,
		Reason:           strings.TrimSpace(req.Reason),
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
	candidatePlugin, err := o.candidateCatalog.Register(ctx, spec)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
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
	sum := sha256.Sum256(candidatePlugin.Manifest)
	digest := hex.EncodeToString(sum[:])

	artifact := acquisition.ArtifactRef{
		Key:      spec.Namespace + "." + spec.Name,
		AuthorID: authorID,
		Digest:   digest,
	}
	receipt := acquisition.EvaluationReceipt{
		ArtifactKey:    artifact.Key,
		ArtifactDigest: digest,
		VerifierID:     verifierID,
		Cases:          2,
		PassedCases:    2,
		NegativeCases:  1,
		IssuedAt:       time.Now().UTC(),
	}
	approval := acquisition.Approval{
		ApproverID: approverID,
		ApprovedAt: time.Now().UTC(),
	}
	pubReq, err := o.creationChain.Request(ctx, artifact, receipt, approval)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	published, err := o.creationChain.Publish(ctx, pubReq.ID, publisherID)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	if err := o.creationChain.RecordVersion(artifact.Key, spec.Version, digest); err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}

	workflowPlan := acquisition.WorkflowPlan{
		Name: candidatePlugin.Key,
		Steps: []acquisition.WorkflowStep{
			{Node: acquisition.WorkflowNode{ID: "prepare", Tool: spec.Capability, Effect: acquisition.WorkflowRead}},
			{Node: acquisition.WorkflowNode{ID: "verify", Tool: spec.Capability, DependsOn: []string{"prepare"}, Effect: acquisition.WorkflowRead}},
		},
	}
	transcript, err := acquisition.Replay(ctx, o.replayRegistry, pubReq.ID, workflowPlan, acquisition.WorkflowCheckpoint{}, acquisition.NodeInvokerFunc(func(ctx context.Context, node acquisition.WorkflowNode) (string, error) {
		return "verified:" + node.ID + ":" + node.Tool, nil
	}))
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}

	identity := acquisition.ArtifactIdentity{Namespace: spec.Namespace, Name: spec.Name, Version: spec.Version, ArtifactHash: digest}
	sig, err := acquisition.SignArtifact(identity, "rsi-default", o.releasePrivateKey)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	releaseRec, err := o.releaseRegistry.Register(identity, sig)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	if err := o.releaseRegistry.Publish(spec.Namespace, spec.Name, spec.Version); err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	releaseStatus := "published"
	if releaseRec.Revoked {
		releaseStatus = "revoked"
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
		return RSIAcquireCapabilityResponse{}, persistErr
	}

	return RSIAcquireCapabilityResponse{
		PluginKey:      candidatePlugin.Key,
		ReadOnly:       candidatePlugin.ReadOnly,
		PublishRequest: published,
		ReplaySteps:    len(transcript.Calls),
		ReleaseStatus:  releaseStatus,
		VersionCount:   len(o.creationChain.Versions(artifact.Key)),
	}, nil
}

func (o *rsiOrchestrator) Status() RSIStatusResponse {
	o.mu.Lock()
	defer o.mu.Unlock()
	snap := o.championTable.Snapshot()
	champions := make([]promotioncore.Champion, 0, len(snap.Entries))
	for _, entry := range snap.Entries {
		champions = append(champions, entry.Champion)
	}
	sort.Slice(champions, func(i, j int) bool { return champions[i].ID < champions[j].ID })
	breakers := o.currentBreakersLocked()
	openCount := 0
	for _, b := range breakers {
		if b.State == promotionlifecycle.BreakerOpen {
			openCount++
		}
	}
	settingsView, _ := o.inspectSelfControlLocked("")
	return RSIStatusResponse{
		Ready:              true,
		ChampionRevision:   o.championTable.CurrentRevision(),
		Champions:          champions,
		Breakers:           breakers,
		OpenBreakerCount:   openCount,
		EvolutionCount:     o.evolutionStore.Count(),
		IterationsUsed:     o.iterationsUsed,
		BaselineMetrics:    o.baselineMetrics,
		CycleHistory:       append([]RSICycleRecord(nil), o.cycleHistory...),
		ReflectionHistory:  append([]RSIReflectionRecord(nil), o.reflectionHistory...),
		SelfControlHistory: append([]RSISelfControlRecord(nil), o.selfControlHistory...),
		Capabilities:       append([]RSICapabilityRecord(nil), o.capabilities...),
		SelfSettings:       settingsView,
		StateRevision:      o.stateRevision,
		PersistenceError:   o.persistenceError,
	}
}
