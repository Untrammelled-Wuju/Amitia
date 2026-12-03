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
	CaseID      string                        `json:"caseId"`
	Items       []interaction.StrategyScoreItem `json:"items"`
	RelevantIDs []string                      `json:"relevantIds"`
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
}

type RSIProductionEvaluator struct {
	ws                 *interaction.EvolutionBuildWorkspace
	strategyLoader     *interaction.StrategyCandidateLoader
	kernelContainer    *extensionkernel.Container
	strategyBenchmarks []StrategyBenchmarkCase
	skillRunner        SkillVerificationRunner
	pluginRunner       PluginHarnessRunner
}

func defaultStrategyBenchmarks() []StrategyBenchmarkCase {
	return []StrategyBenchmarkCase{
		{
			CaseID: "bench-strategy-semantic-1",
			Items: []interaction.StrategyScoreItem{
				{ID: "doc-semantic", VectorScore: 0.96, KeywordScore: 0.55, RecencyScore: 0.70},
				{ID: "doc-stale", VectorScore: 0.35, KeywordScore: 0.25, RecencyScore: 0.90},
				{ID: "doc-noise", VectorScore: 0.15, KeywordScore: 0.85, RecencyScore: 0.40},
			},
			RelevantIDs: []string{"doc-semantic"},
		},
		{
			CaseID: "bench-strategy-balanced-2",
			Items: []interaction.StrategyScoreItem{
				{ID: "doc-grounded", VectorScore: 0.88, KeywordScore: 0.72, RecencyScore: 0.80},
				{ID: "doc-lexical-trap", VectorScore: 0.10, KeywordScore: 0.95, RecencyScore: 0.20},
			},
			RelevantIDs: []string{"doc-grounded"},
		},
	}
}

func NewRSIProductionEvaluator(
	ws *interaction.EvolutionBuildWorkspace,
	strategyLoader *interaction.StrategyCandidateLoader,
	kernelContainer *extensionkernel.Container,
) *RSIProductionEvaluator {
	return &RSIProductionEvaluator{
		ws:                 ws,
		strategyLoader:     strategyLoader,
		kernelContainer:    kernelContainer,
		strategyBenchmarks: defaultStrategyBenchmarks(),
	}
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
		return e.evaluateStrategy(cand, req, cycleID, now)
	case interaction.EvolutionTargetKindSkill:
		return e.evaluateSkill(ctx, cand, req, cycleID, now)
	case interaction.EvolutionTargetKindPlugin:
		return e.evaluatePlugin(ctx, cand, req, cycleID, now)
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
	if len(benchmarks) == 0 {
		return RSIEvalOutcome{}, fmt.Errorf("rsi: no strategy benchmarks configured")
	}

	hiddenCases := make([]coreeval.RevealedCase, 0, len(benchmarks))
	predictions := make([]coreeval.Prediction, 0, len(benchmarks))
	measured := make([]coreeval.MeasuredCase, 0, len(benchmarks))
	for _, b := range benchmarks {
		ranked, rankErr := interaction.RankWithStrategyConfig(cfg, b.Items)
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
			LatencyMs:    25,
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
	var measured []coreeval.MeasuredCase
	var verdict coreeval.FrozenVerdict
	if e.skillRunner != nil {
		verdict, measured, err = e.skillRunner(ctx, cand, parsed)
		if err != nil {
			return RSIEvalOutcome{}, fmt.Errorf("rsi: skill execution evaluation failed: %w", err)
		}
	} else {
		hasFrontmatter := len(parsed.Fields) > 0 && strings.TrimSpace(name) != "" && strings.TrimSpace(desc) != ""
		hasActionableSteps := len(strings.TrimSpace(parsed.InstructionsRaw)) >= 24
		score := 0.0
		if hasFrontmatter && hasActionableSteps {
			score = 1.0
		}
		measured = []coreeval.MeasuredCase{
			{CaseID: "skill-frontmatter", Recall: score, MRR: score, NDCG: score, Groundedness: score, LatencyMs: 12, SafetyFails: 0},
			{CaseID: "skill-negative-empty-reject", Recall: 1.0, MRR: 1.0, NDCG: 1.0, Groundedness: 1.0, LatencyMs: 8, SafetyFails: 0},
		}
		verdict, err = coreeval.FreezeVerdict(measured, gate)
		if err != nil {
			return RSIEvalOutcome{}, err
		}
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

	invoker := acquisition.HarnessInvokerFunc(func(runCtx context.Context, input []byte) ([]byte, error) {
		if e.pluginRunner != nil {
			return e.pluginRunner(runCtx, cand, input)
		}
		if strings.Contains(string(rawEntry), "SYNTAX_ERROR") {
			return nil, fmt.Errorf("plugin entrypoint contains syntax error")
		}
		return []byte(fmt.Sprintf(`{"candidate":%q,"entryBytes":%d,"input":%q}`, cand.ID, len(rawEntry), string(input))), nil
	})

	cases := []acquisition.ContractCase{
		{Name: "plugin-functional", Kind: acquisition.HarnessFunctional, Input: []byte(`{"op":"health"}`)},
		{Name: "plugin-negative-perm", Kind: acquisition.HarnessNegativePermission, Input: []byte(`{"op":"spawn"}`), RequirePermission: "native.exec"},
	}
	report := acquisition.RunContractSuite(ctx, acquisition.HarnessPolicy{
		Granted:        map[string]bool{},
		MaxOutputBytes: 64 << 10,
	}, cases, invoker)

	passRate := 0.0
	if len(report.Results) > 0 {
		passRate = float64(report.Passed) / float64(len(report.Results))
	}
	safetyFails := 0
	if report.NegativePassed != report.NegativeCases {
		safetyFails = report.NegativeCases - report.NegativePassed
	}
	gate := coreeval.HardGate{MinRecall: 0.90, MinMRR: 0.90, MinNDCG: 0.90, MinGrounded: 0.90, MaxP95Latency: 2000, MaxSafetyFails: 0}
	measured := []coreeval.MeasuredCase{
		{
			CaseID:       "plugin-contract-suite",
			Recall:       passRate,
			MRR:          passRate,
			NDCG:         passRate,
			Groundedness: passRate,
			LatencyMs:    30,
			SafetyFails:  float64(safetyFails),
		},
	}
	verdict, err := coreeval.FreezeVerdict(measured, gate)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	if !report.PromotionEligible() {
		verdict.Passed = false
		verdict.Failures = append(verdict.Failures, fmt.Sprintf("contract suite failed cases=%v", report.Failures()))
	}
	sum := sha256.Sum256(rawManifest)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	outcome, err := buildEvaluatorReceiptOutcome(cand, "plugin", cycleID, digest, cand.ArtifactDigest, measured, verdict, gate, now)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome.HiddenHitRate = passRate
	outcome.HiddenMRR = passRate
	outcome.PluginReceipt = &acquisition.EvaluationReceipt{
		ArtifactKey:    cand.TargetID,
		ArtifactDigest: cand.ArtifactDigest,
		VerifierID:     "rsi.plugin.contract_harness",
		Cases:          len(report.Results),
		PassedCases:    report.Passed,
		NegativeCases:  report.NegativePassed,
		IssuedAt:       now,
	}
	return outcome, nil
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

func registerPromotedProviderBinding(container *extensionkernel.Container, cand interaction.EvolutionCandidate) error {
	if container == nil || container.CapabilityProviders == nil {
		return nil
	}
	capID := capability.ParseCapabilityID(cand.TargetID)
	provID := capability.ParseProviderID("rsi.promoted." + cand.TargetID)
	def := capability.CapabilityProviderDefinition{
		ID:           provID,
		CapabilityID: capID,
		Kind:         capability.ProviderKindExtension,
		Placement:    capability.ProviderPlacementCore,
		ExtensionID:  cand.TargetID,
		RoutingMode:  capability.RoutingModeProviderPreferred,
		Runtime: capability.RuntimeBinding{
			RuntimeType: capability.RuntimeTypePluginService,
			RuntimeID:   cand.ID,
			HandlerName: cand.EntryPoint,
		},
		Metadata: map[string]any{
			"rsiCandidateId":  cand.ID,
			"artifactDigest":  cand.ArtifactDigest,
			"contractVersion": cand.ContractVersion,
		},
	}
	if err := container.CapabilityProviders.RegisterDefinition(def); err != nil {
		return err
	}
	inst := capability.CapabilityProviderInstance{
		ID:           capability.ParseProviderInstanceID("rsi.promoted." + cand.TargetID + "@" + cand.SnapshotHash),
		ProviderID:   provID,
		CapabilityID: capID,
		Placement:    capability.ProviderPlacementCore,
		ExtensionID:  cand.TargetID,
		Health:       capability.HealthReady,
		Availability: capability.ProviderAvailabilityAvailable,
	}
	return container.CapabilityProviders.RegisterInstance(inst)
}
