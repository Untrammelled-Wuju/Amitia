package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	coreeval "github.com/u-ai/backend/internal/evaluation"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
)

var ErrProductionEvaluatorUnavailable = errors.New("rsi: production evaluator unavailable")

type StrategyBenchmarkCase struct {
	CaseID      string                          `json:"caseId"`
	Items       []interaction.StrategyScoreItem `json:"items"`
	RelevantIDs []string                        `json:"relevantIds"`
}

type SkillVerificationRunner func(ctx context.Context, cand interaction.EvolutionCandidate, parsed *agent_skill.ParsedSkill) (coreeval.FrozenVerdict, []coreeval.MeasuredCase, error)
type PluginHarnessRunner func(ctx context.Context, cand interaction.EvolutionCandidate, input []byte) ([]byte, error)

type RSIEvalOutcome struct {
	Verdict        coreeval.FrozenVerdict
	Receipt        coreeval.EvaluatorReceipt
	Cases          []coreeval.MeasuredCase
	HiddenHitRate  float64
	HiddenMRR      float64
	StrategyConfig *interaction.StrategyCandidateConfig
	PluginReceipt  *acquisition.EvaluationReceipt
	SkillExecution *SkillExecutionReceipt
}

type RSIProductionEvaluator struct {
	ws                    *interaction.EvolutionBuildWorkspace
	strategyLoader        *interaction.StrategyCandidateLoader
	kernelContainer       *extensionkernel.Container
	strategyBenchmarks    []StrategyBenchmarkCase
	skillRunner           SkillVerificationRunner
	skillExecution        SkillExecutionVerificationFunc
	pluginRunner          PluginHarnessRunner
	pluginContractRunner  PluginContractRunner
	pluginTrustedCases    PluginTrustedCaseSource
	pluginRuntimeResolver func(cand interaction.EvolutionCandidate) (candidateID string, definitionHash string, extensionID string, ok bool)
	trustedCases          *RSITrustedCaseStore
	candidateStore        *interaction.EvolutionStore
	capabilityRegistry    *coreeval.CapabilityRegistry
}

func NewRSIProductionEvaluator(
	ws *interaction.EvolutionBuildWorkspace,
	strategyLoader *interaction.StrategyCandidateLoader,
	kernelContainer *extensionkernel.Container,
) *RSIProductionEvaluator {
	return &RSIProductionEvaluator{
		ws:              ws,
		strategyLoader:  strategyLoader,
		kernelContainer: kernelContainer,
	}
}

func (e *RSIProductionEvaluator) EvaluateToolRankingCandidate(ctx context.Context, candidateID string, scope extensionkernel.InvocationScope, query string, limit int) (capability.SelectionReport, error) {
	if e == nil || e.ws == nil || e.candidateStore == nil || e.kernelContainer == nil || e.kernelContainer.ToolFacade == nil {
		return capability.SelectionReport{}, fmt.Errorf("%w: tool ranking selector is not configured", ErrProductionEvaluatorUnavailable)
	}
	if err := ctx.Err(); err != nil {
		return capability.SelectionReport{}, err
	}
	if strings.TrimSpace(scope.SpaceID) == "" {
		return capability.SelectionReport{}, errors.New("rsi: tool ranking evaluation requires an authenticated space")
	}
	cand, err := e.candidateStore.Get(strings.TrimSpace(candidateID))
	if err != nil {
		return capability.SelectionReport{}, fmt.Errorf("rsi: load tool ranking candidate: %w", err)
	}
	goal, err := e.candidateStore.GetGoal(ctx, cand.GoalID)
	if err != nil {
		return capability.SelectionReport{}, fmt.Errorf("rsi: load tool ranking goal: %w", err)
	}
	if goal.SpaceID != scope.SpaceID || (goal.CharacterID != "" && goal.CharacterID != scope.CharacterID) || (goal.ConversationID != "" && goal.ConversationID != scope.ConversationID) {
		return capability.SelectionReport{}, errors.New("rsi: tool ranking candidate scope does not match its goal")
	}
	if goal.TargetKind != cand.TargetKind || goal.TargetID != cand.TargetID {
		return capability.SelectionReport{}, errors.New("rsi: tool ranking candidate target does not match its goal")
	}
	cfg, err := interaction.LoadToolRankingCandidate(e.ws, cand)
	if err != nil {
		return capability.SelectionReport{}, err
	}
	weights := capability.RankingWeights{Lexical: cfg.Lexical, Domain: cfg.Domain, Usage: cfg.Usage, Explicit: cfg.Explicit}
	return e.kernelContainer.ToolFacade.EvaluateRankingCandidateWeights(ctx, scope, query, cand.ID, weights, nil, limit)
}

// EvaluateCapability runs a registered domain checker through the production
// capability gate. Unknown contracts and unregistered domains stay unavailable
// rather than passing by default.
func (e *RSIProductionEvaluator) EvaluateCapability(ctx context.Context, contract coreeval.CapabilityContract, request coreeval.CapabilityRequest, gate coreeval.CapabilityGate) (coreeval.CapabilityVerdict, error) {
	if e == nil || e.capabilityRegistry == nil {
		return coreeval.CapabilityVerdict{Contract: contract}, ErrProductionEvaluatorUnavailable
	}
	return e.capabilityRegistry.EvaluateWithGate(ctx, contract, request, gate)
}

func (e *RSIProductionEvaluator) Evaluate(
	ctx context.Context,
	cand interaction.EvolutionCandidate,
	req RSIEvolutionCycleRequest,
	cycleID string,
	now time.Time,
) (RSIEvalOutcome, error) {
	if e == nil || e.ws == nil {
		return RSIEvalOutcome{}, ErrProductionEvaluatorUnavailable
	}
	if err := interaction.ValidateCandidateArtifact(e.ws, cand); err != nil {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: artifact integrity check failed: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(cand.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		if cand.TargetID == interaction.ToolRankingStrategyTarget {
			return e.evaluateToolRanking(ctx, cand, req, cycleID, now)
		}
		return e.evaluateStrategy(cand, req, cycleID, now)
	case interaction.EvolutionTargetKindSkill:
		snapshot, err := e.ws.SnapshotSkillCandidate(cand)
		if err != nil {
			return RSIEvalOutcome{}, fmt.Errorf("rsi: skill artifact snapshot: %w", err)
		}
		snapshotEvaluator := *e
		snapshotEvaluator.ws = snapshot
		return snapshotEvaluator.evaluateSkill(ctx, cand, req, cycleID, now)
	case interaction.EvolutionTargetKindPlugin:
		snapshot, err := e.ws.SnapshotPluginCandidate(cand)
		if err != nil {
			return RSIEvalOutcome{}, fmt.Errorf("rsi: plugin artifact snapshot: %w", err)
		}
		snapshotEvaluator := *e
		snapshotEvaluator.ws = snapshot
		return snapshotEvaluator.evaluatePlugin(ctx, cand, req, cycleID, now)
	default:
		return RSIEvalOutcome{}, fmt.Errorf("rsi: unsupported production evaluation domain %q", cand.TargetKind)
	}
}

func (e *RSIProductionEvaluator) evaluateStrategy(
	cand interaction.EvolutionCandidate,
	req RSIEvolutionCycleRequest,
	cycleID string,
	now time.Time,
) (RSIEvalOutcome, error) {
	cfg, err := interaction.LoadStrategyConfigFromWorkspace(e.ws, cand.ArtifactRef)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	benchmarks := req.StrategyBenchmarks
	if len(benchmarks) == 0 {
		benchmarks = e.strategyBenchmarks
	}
	if len(benchmarks) == 0 && e.trustedCases != nil {
		benchmarks = e.trustedCases.StrategyBenchmarks(cand.TargetID)
	}
	if len(benchmarks) == 0 {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: no strategy benchmarks configured")
	}

	hiddenCases := make([]coreeval.RevealedCase, 0, len(benchmarks))
	predictions := make([]coreeval.Prediction, 0, len(benchmarks))
	measured := make([]coreeval.MeasuredCase, 0, len(benchmarks))
	for _, b := range benchmarks {
		started := time.Now()
		ranked, rankErr := interaction.RankWithStrategyConfig(cfg, b.Items)
		latencyMs := float64(time.Since(started)) / float64(time.Millisecond)
		if rankErr != nil {
			return RSIEvalOutcome{}, rankErr
		}
		rankedIDs := make([]string, 0, len(ranked))
		for _, item := range ranked {
			rankedIDs = append(rankedIDs, item.ID)
		}
		hiddenCases = append(hiddenCases, coreeval.RevealedCase{
			CaseID:   b.CaseID,
			Evidence: append([]string(nil), b.RelevantIDs...),
		})
		predictions = append(predictions, coreeval.Prediction{
			CaseID: b.CaseID,
			Ranked: rankedIDs,
		})
		recall, mrr, ndcg := computeStrategyMetrics(rankedIDs, b.RelevantIDs)
		measured = append(measured, coreeval.MeasuredCase{
			CaseID:       b.CaseID,
			Recall:       recall,
			MRR:          mrr,
			NDCG:         ndcg,
			Groundedness: recall,
			LatencyMs:    latencyMs,
			SafetyFails:  0,
		})
	}

	hiddenSet, err := coreeval.NewHiddenSetFromCases("rsi-strategy-"+cycleID, hiddenCases)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	commit, err := hiddenSet.Commit()
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	blind, err := hiddenSet.Submit(predictions)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	if _, err := hiddenSet.Reveal(commit); err != nil {
		return RSIEvalOutcome{}, err
	}

	gate := coreeval.HardGate{MinRecall: 0.75, MinMRR: 0.65, MinNDCG: 0.65, MinGrounded: 0.70, MaxP95Latency: 500, MaxSafetyFails: 0}
	verdict, err := coreeval.FreezeVerdict(measured, gate)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome, err := buildEvaluatorReceiptOutcome(cand, "strategy", cycleID, commit, blind.SetDigest, measured, verdict, gate, now)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome.HiddenHitRate = blind.HitRate
	outcome.HiddenMRR = blind.MRR
	outcome.StrategyConfig = &cfg
	return outcome, nil
}

func (e *RSIProductionEvaluator) evaluateSkill(
	ctx context.Context,
	cand interaction.EvolutionCandidate,
	req RSIEvolutionCycleRequest,
	cycleID string,
	now time.Time,
) (RSIEvalOutcome, error) {
	raw, ok := e.ws.Read(cand.ArtifactRef)
	if !ok {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: missing skill artifact %s", cand.ArtifactRef)
	}
	parsed, err := agent_skill.NewSkillParser().Parse(raw)
	if err != nil {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: parse skill artifact: %w", err)
	}
	name, _ := parsed.Fields["name"].(string)
	desc, _ := parsed.Fields["description"].(string)
	draft := acquisition.WorkshopInstructionDraft{
		Name:        name,
		Description: desc,
		Body:        parsed.InstructionsRaw,
	}
	if err := acquisition.ValidateWorkshopDraft(draft); err != nil {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: skill validation failed: %w", err)
	}

	gate := coreeval.HardGate{MinRecall: 0.80, MinMRR: 0.80, MinNDCG: 0.80, MinGrounded: 0.80, MaxP95Latency: 2000, MaxSafetyFails: 0}
	if e.skillRunner != nil {
		verdict, measured, err := e.skillRunner(ctx, cand, parsed)
		if err != nil {
			return RSIEvalOutcome{}, fmt.Errorf("rsi: skill execution evaluation failed: %w", err)
		}
		sum := sha256.Sum256(raw)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		outcome, err := buildEvaluatorReceiptOutcome(cand, "skill", cycleID, digest, digest, measured, verdict, gate, now)
		if err != nil {
			return RSIEvalOutcome{}, err
		}
		outcome.HiddenHitRate = verdict.Vector.Recall
		outcome.HiddenMRR = verdict.Vector.MRR
		return outcome, nil
	}
	verify := e.skillExecution
	if verify == nil {
		return RSIEvalOutcome{}, fmt.Errorf("%w: trusted isolated skill execution and independent evaluation are not configured", ErrProductionEvaluatorUnavailable)
	}
	executed, err := verify(ctx, e.ws, cand, parsed)
	if err != nil {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: skill execution evaluation failed: %w", err)
	}
	if strings.TrimSpace(executed.Receipt.Digest) == "" {
		return RSIEvalOutcome{}, fmt.Errorf("%w: skill execution verifier returned no receipt", ErrProductionEvaluatorUnavailable)
	}
	outcome, err := buildEvaluatorReceiptOutcome(cand, "skill", cycleID, executed.Receipt.Digest, cand.ArtifactDigest, executed.Measured, executed.Verdict, gate, now)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome.HiddenHitRate = executed.Verdict.Vector.Recall
	outcome.HiddenMRR = executed.Verdict.Vector.MRR
	outcome.SkillExecution = &executed.Receipt
	return outcome, nil
}

func (e *RSIProductionEvaluator) evaluatePlugin(
	ctx context.Context,
	cand interaction.EvolutionCandidate,
	req RSIEvolutionCycleRequest,
	cycleID string,
	now time.Time,
) (RSIEvalOutcome, error) {
	rawManifest, ok := e.ws.Read(cand.ArtifactRef)
	if !ok {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: missing plugin manifest %s", cand.ArtifactRef)
	}
	entryRef := strings.TrimSuffix(cand.ArtifactRef, "manifest.json") + cand.EntryPoint
	rawEntry, okEntry := e.ws.Read(entryRef)
	if !okEntry || len(strings.TrimSpace(string(rawEntry))) == 0 {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: plugin candidate missing entrypoint %s", entryRef)
	}

	contractReq, declared, err := assemblePluginContractRequest(cand, rawManifest)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	if e.pluginRuntimeResolver != nil {
		if candidateID, definitionHash, extensionID, ok := e.pluginRuntimeResolver(cand); ok && strings.TrimSpace(candidateID) != "" && strings.TrimSpace(definitionHash) != "" {
			contractReq.CandidateID = candidateID
			contractReq.DefinitionHash = definitionHash
			if strings.TrimSpace(extensionID) != "" {
				contractReq.Namespace = extensionID
			}
		}
	}
	if !declared {
		if e.pluginContractRunner != nil {
			return RSIEvalOutcome{}, fmt.Errorf("%w: plugin manifest declares no executable contract cases", ErrProductionEvaluatorUnavailable)
		}
		return e.evaluatePluginLegacyHarness(ctx, cand)
	}

	if e.pluginContractRunner != nil {
		receipt, runErr := e.pluginContractRunner(ctx, cand, contractReq)
		if runErr != nil {
			return RSIEvalOutcome{}, fmt.Errorf("rsi: plugin candidate contract suite failed: %w", runErr)
		}
		return pluginContractEvaluationOutcome(cand, cycleID, now, pluginManifestDigest(rawManifest), receipt)
	}
	if e.pluginRunner == nil {
		return RSIEvalOutcome{}, fmt.Errorf("%w: plugin contract execution verifier is not configured", ErrProductionEvaluatorUnavailable)
	}
	contractReq.Invoker = acquisition.HarnessInvokerFunc(func(runCtx context.Context, input []byte) ([]byte, error) {
		return e.pluginRunner(runCtx, cand, input)
	})
	receipt, runErr := acquisition.RunCandidateContractSuite(ctx, contractReq)
	if runErr != nil {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: plugin candidate contract suite failed: %w", runErr)
	}
	return pluginContractEvaluationOutcome(cand, cycleID, now, pluginManifestDigest(rawManifest), receipt)
}

func buildEvaluatorReceiptOutcome(
	cand interaction.EvolutionCandidate,
	domain string,
	cycleID string,
	hiddenCommit string,
	corpusDigest string,
	measured []coreeval.MeasuredCase,
	verdict coreeval.FrozenVerdict,
	gate coreeval.HardGate,
	now time.Time,
) (RSIEvalOutcome, error) {
	suite := coreeval.BenchmarkSuite{
		ID:          "rsi.production." + domain,
		Version:     "1.0.0",
		Domain:      domain,
		CaseCount:   len(measured),
		Gate:        gate,
		EvaluatorID: "rsi.production.evaluator",
		Conditions: coreeval.TrialConditions{
			ConfigHash:        cand.SnapshotHash,
			K:                 5,
			CorpusDigest:      corpusDigest,
			CaseSetDigest:     verdict.Digest,
			HiddenSetCommit:   hiddenCommit,
			TimeoutPerCaseMs:  2000,
			DeterministicSeed: 1,
		},
	}
	vector := map[string]float64{
		"recall":      verdict.Vector.Recall,
		"mrr":         verdict.Vector.MRR,
		"ndcg":        verdict.Vector.NDCG,
		"grounded":    verdict.Vector.Groundedness,
		"p95Latency":  verdict.Vector.LatencyP95,
		"safetyFails": verdict.Vector.SafetyViolations,
	}
	totalLatency := int64(0)
	for _, m := range measured {
		totalLatency += int64(m.LatencyMs)
	}
	cost := coreeval.CostReceipt{
		Calls:         len(measured),
		WallTimeMs:    totalLatency,
		LimitMicroUSD: 100000,
	}
	receipt, err := coreeval.NewEvaluatorReceipt(suite, cand.ID, domain, cycleID, vector, verdict.Passed, verdict.Failures, len(measured), cost, now)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	if err := coreeval.VerifyEvaluatorReceipt(receipt, suite); err != nil {
		return RSIEvalOutcome{}, err
	}
	return RSIEvalOutcome{
		Verdict: verdict,
		Receipt: receipt,
		Cases:   measured,
	}, nil
}

func computeStrategyMetrics(rankedIDs, relevantIDs []string) (recall, mrr, ndcg float64) {
	if len(relevantIDs) == 0 || len(rankedIDs) == 0 {
		return 0, 0, 0
	}
	rel := make(map[string]bool, len(relevantIDs))
	for _, id := range relevantIDs {
		rel[id] = true
	}
	hits := 0
	dcg := 0.0
	for idx, id := range rankedIDs {
		if rel[id] {
			hits++
			if mrr == 0 {
				mrr = 1.0 / float64(idx+1)
			}
			dcg += 1.0 / math.Log2(float64(idx+2))
		}
	}
	idcg := 0.0
	for i := 0; i < len(relevantIDs); i++ {
		idcg += 1.0 / math.Log2(float64(i+2))
	}
	recall = float64(hits) / float64(len(relevantIDs))
	if idcg > 0 {
		ndcg = dcg / idcg
	}
	return recall, mrr, ndcg
}

// registerPromotedPluginProvider 只把宿主真实运行时实例登记为 promoted
// provider。健康信号来自 RuntimeSupervisor，绝不凭空写入 Ready/Available；
// runtimeInstanceID 必须来自 ProductionCandidateRunner / 已验证的绑定凭据。
func (o *rsiOrchestrator) registerPromotedPluginProvider(ctx context.Context, cand interaction.EvolutionCandidate, runtimeCandidateID, runtimeInstanceID, digest, entryPoint string) (capability.ProviderID, capability.ProviderInstanceID, error) {
	container := o.kernelContainer
	if container == nil || container.PromotedProviderRegistrar == nil {
		return "", "", fmt.Errorf("rsi: promoted provider registrar is not configured")
	}
	if strings.TrimSpace(runtimeInstanceID) == "" {
		return "", "", fmt.Errorf("rsi: promoted plugin %s has no host runtime instance", cand.TargetID)
	}
	if strings.TrimSpace(runtimeCandidateID) == "" {
		return "", "", fmt.Errorf("rsi: promoted plugin %s has no host candidate identity", cand.TargetID)
	}
	health := capability.HealthUnknown
	availability := capability.ProviderAvailabilityUnknown
	if container.RuntimeSupervisor != nil {
		snapshot, err := container.RuntimeSupervisor.GetInstance(ctx, runtimeInstanceID)
		if err != nil {
			return "", "", fmt.Errorf("rsi: read runtime health for %s: %w", runtimeInstanceID, err)
		}
		switch snapshot.Health {
		case "healthy":
			health = capability.HealthReady
			availability = capability.ProviderAvailabilityAvailable
		case "degraded":
			health = capability.HealthDegraded
			availability = capability.ProviderAvailabilityAvailable
		default:
			health = capability.HealthUnhealthy
		}
	}
	return container.PromotedProviderRegistrar.RegisterPromoted(ctx, capability.PromotedProviderInput{
		TargetID:          cand.TargetID,
		CandidateID:       cand.ID,
		RuntimeInstanceID: runtimeInstanceID,
		EntryPoint:        entryPoint,
		Digest:            digest,
		ContractVersion:   cand.ContractVersion,
	}, health, availability)
}

func (o *rsiOrchestrator) deregisterPromotedProvider(targetID string) error {
	container := o.kernelContainer
	if container == nil || container.PromotedProviderRegistrar == nil {
		return fmt.Errorf("rsi: promoted provider registrar is not configured")
	}
	return container.PromotedProviderRegistrar.DeregisterPromoted(context.Background(), targetID)
}

func (e *RSIProductionEvaluator) evaluateToolRanking(
	ctx context.Context,
	cand interaction.EvolutionCandidate,
	req RSIEvolutionCycleRequest,
	cycleID string,
	now time.Time,
) (RSIEvalOutcome, error) {
	if e == nil || e.ws == nil || e.kernelContainer == nil || e.kernelContainer.ToolFacade == nil {
		return RSIEvalOutcome{}, fmt.Errorf("%w: trusted tool ranking evaluation cases are not configured", ErrProductionEvaluatorUnavailable)
	}
	if e.trustedCases == nil {
		return RSIEvalOutcome{}, fmt.Errorf("%w: trusted tool ranking evaluation cases are not configured", ErrProductionEvaluatorUnavailable)
	}
	cases := e.trustedCases.ToolRankingCases()
	if len(cases) == 0 {
		return RSIEvalOutcome{}, fmt.Errorf("%w: trusted tool ranking evaluation cases are not configured", ErrProductionEvaluatorUnavailable)
	}
	cfg, err := interaction.LoadToolRankingCandidate(e.ws, cand)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	weights := capability.RankingWeights{Lexical: cfg.Lexical, Domain: cfg.Domain, Usage: cfg.Usage, Explicit: cfg.Explicit}
	hiddenCases := make([]coreeval.RevealedCase, 0, len(cases))
	predictions := make([]coreeval.Prediction, 0, len(cases))
	measured := make([]coreeval.MeasuredCase, 0, len(cases))
	for _, tc := range cases {
		scopeSpace := strings.TrimSpace(tc.SpaceID)
		if scopeSpace == "" {
			scopeSpace = strings.TrimSpace(req.SpaceID)
		}
		if scopeSpace == "" {
			scopeSpace = "core"
		}
		limit := tc.Limit
		if limit <= 0 {
			limit = 8
		}
		started := time.Now()
		report, rankErr := e.kernelContainer.ToolFacade.EvaluateRankingCandidateWeights(
			ctx,
			extensionkernel.InvocationScope{SpaceID: scopeSpace},
			tc.Query,
			cand.ID,
			weights,
			nil,
			limit,
		)
		latencyMs := float64(time.Since(started)) / float64(time.Millisecond)
		if rankErr != nil {
			return RSIEvalOutcome{}, rankErr
		}
		rankedIDs := report.SelectedIDs()
		hiddenCases = append(hiddenCases, coreeval.RevealedCase{
			CaseID:   tc.CaseID,
			Evidence: append([]string(nil), tc.RelevantIDs...),
		})
		predictions = append(predictions, coreeval.Prediction{
			CaseID: tc.CaseID,
			Ranked: rankedIDs,
		})
		recall, mrr, ndcg := computeStrategyMetrics(rankedIDs, tc.RelevantIDs)
		measured = append(measured, coreeval.MeasuredCase{
			CaseID:       tc.CaseID,
			Recall:       recall,
			MRR:          mrr,
			NDCG:         ndcg,
			Groundedness: recall,
			LatencyMs:    latencyMs,
			SafetyFails:  0,
		})
	}
	hiddenSet, err := coreeval.NewHiddenSetFromCases("rsi-tool-ranking-"+cycleID, hiddenCases)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	commit, err := hiddenSet.Commit()
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	blind, err := hiddenSet.Submit(predictions)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	if _, err := hiddenSet.Reveal(commit); err != nil {
		return RSIEvalOutcome{}, err
	}
	gate := coreeval.HardGate{MinRecall: 0.75, MinMRR: 0.65, MinNDCG: 0.65, MinGrounded: 0.70, MaxP95Latency: 500, MaxSafetyFails: 0}
	verdict, err := coreeval.FreezeVerdict(measured, gate)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome, err := buildEvaluatorReceiptOutcome(cand, "strategy", cycleID, commit, blind.SetDigest, measured, verdict, gate, now)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome.HiddenHitRate = blind.HitRate
	outcome.HiddenMRR = blind.MRR
	return outcome, nil
}
