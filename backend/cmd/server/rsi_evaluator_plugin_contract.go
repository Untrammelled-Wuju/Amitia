package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	coreeval "github.com/u-ai/backend/internal/evaluation"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
)

type PluginContractRunner func(ctx context.Context, cand interaction.EvolutionCandidate, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error)

type PluginTrustedCaseSource func(ctx context.Context, cand interaction.EvolutionCandidate, capability string) ([]acquisition.CandidateContractCase, error)

func runPluginContractWithTrustedCases(ctx context.Context, cand interaction.EvolutionCandidate, req acquisition.CandidateContractRequest, runner PluginContractRunner, source PluginTrustedCaseSource) (acquisition.CandidateExecutionReceipt, error) {
	return runPluginContractWithTrustedCasesFor(ctx, cand, req, runner, source, "")
}

// runPluginContractWithTrustedCasesFor 额外接受经权威会话解析出的候选身份。
// expectedCandidateID 为空时沿用旧契约（请求身份必须等于进化候选 ID）；非空时
// 请求身份必须等于该宿主候选 ID，仍拒绝任何未经解析的身份替换。
func runPluginContractWithTrustedCasesFor(ctx context.Context, cand interaction.EvolutionCandidate, req acquisition.CandidateContractRequest, runner PluginContractRunner, source PluginTrustedCaseSource, expectedCandidateID string) (acquisition.CandidateExecutionReceipt, error) {
	if source == nil {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("%w: independent trusted plugin cases are not configured", ErrProductionEvaluatorUnavailable)
	}
	if runner == nil {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("%w: plugin contract execution verifier is not configured", ErrProductionEvaluatorUnavailable)
	}
	expected := strings.TrimSpace(expectedCandidateID)
	if expected == "" {
		expected = strings.TrimSpace(cand.ID)
	}
	if strings.TrimSpace(cand.ID) == "" || strings.TrimSpace(req.CandidateID) == "" || req.CandidateID != expected || strings.TrimSpace(req.DefinitionHash) == "" {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("%w: plugin candidate identity or definition hash is missing or mismatched", ErrProductionEvaluatorUnavailable)
	}
	cases, err := source(ctx, cand, req.Capability)
	if err != nil {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("rsi: load independent plugin cases: %w", err)
	}
	if len(cases) == 0 {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("%w: independent trusted plugin cases are empty", ErrProductionEvaluatorUnavailable)
	}
	req.Cases = cases
	receipt, err := runner(ctx, cand, req)
	if err != nil {
		return receipt, errors.Join(err, errors.Join(receipt.ExecutionErrors()...))
	}
	if err := validateTrustedPluginReceipt(req, receipt); err != nil {
		return receipt, fmt.Errorf("rsi: verify independent plugin receipt: %w", err)
	}
	return receipt, nil
}

func validateTrustedPluginReceipt(req acquisition.CandidateContractRequest, receipt acquisition.CandidateExecutionReceipt) (resultErr error) {
	defer func() {
		resultErr = errors.Join(resultErr, errors.Join(receipt.ExecutionErrors()...))
	}()
	if receipt.CandidateID != req.CandidateID || receipt.Namespace != req.Namespace || receipt.Capability != req.Capability {
		return fmt.Errorf("%w: plugin receipt identity mismatch", ErrProductionEvaluatorUnavailable)
	}
	if strings.TrimSpace(req.DefinitionHash) == "" || receipt.DefinitionHash != req.DefinitionHash || receipt.Generation <= 0 || strings.TrimSpace(receipt.InstanceID) == "" {
		return fmt.Errorf("%w: plugin receipt runtime definition or instance mismatch", ErrProductionEvaluatorUnavailable)
	}
	if strings.TrimSpace(receipt.VerifierID) == "" || receipt.ExecutedAt.IsZero() || len(req.Cases) == 0 || len(receipt.Cases) != len(req.Cases) {
		return fmt.Errorf("%w: plugin receipt missing verifier, timestamp, or cases", ErrProductionEvaluatorUnavailable)
	}
	expected := make(map[string]acquisition.HarnessKind, len(req.Cases))
	for _, item := range req.Cases {
		kind := item.Kind
		if kind == "" {
			kind = acquisition.HarnessFunctional
		}
		if strings.TrimSpace(item.Name) == "" {
			return fmt.Errorf("%w: independent plugin case has no name", ErrProductionEvaluatorUnavailable)
		}
		if _, exists := expected[item.Name]; exists {
			return fmt.Errorf("%w: independent plugin case %q is duplicated", ErrProductionEvaluatorUnavailable, item.Name)
		}
		expected[item.Name] = kind
	}
	passed, calls, negative, functional := 0, 0, 0, 0
	for _, result := range receipt.Cases {
		kind, exists := expected[result.Name]
		if !exists || kind != result.Kind {
			return fmt.Errorf("%w: unexpected plugin receipt case %q", ErrProductionEvaluatorUnavailable, result.Name)
		}
		delete(expected, result.Name)
		if result.Err != nil {
			return fmt.Errorf("rsi: plugin receipt case %q: %w", result.Name, result.Err)
		}
		if result.Status != acquisition.HarnessPass || result.Calls < 1 || result.Elapsed < 0 {
			return fmt.Errorf("%w: plugin receipt case %q lacks successful execution", ErrProductionEvaluatorUnavailable, result.Name)
		}
		passed++
		calls += result.Calls
		if result.Kind == acquisition.HarnessNegativePermission {
			negative++
		}
		if result.Kind == acquisition.HarnessFunctional || result.Kind == acquisition.HarnessBoundary {
			functional++
		}
	}
	if len(expected) != 0 || receipt.Verdict != acquisition.HarnessPass || receipt.Failed != 0 || receipt.Passed != passed || receipt.Calls != calls || functional == 0 || negative == 0 || receipt.NegativeCases != negative || receipt.NegativePassed != negative {
		return fmt.Errorf("%w: plugin receipt counters or verdict do not match case results", ErrProductionEvaluatorUnavailable)
	}
	return nil
}

type PluginCandidateContractVerifier interface {
	VerifyCandidateContract(ctx context.Context, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error)
}

func PluginContractRunnerFromVerifier(verifier PluginCandidateContractVerifier) PluginContractRunner {
	return func(ctx context.Context, _ interaction.EvolutionCandidate, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		if verifier == nil {
			return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("%w: plugin candidate contract verifier is not configured", ErrProductionEvaluatorUnavailable)
		}
		return verifier.VerifyCandidateContract(ctx, req)
	}
}

type pluginContractManifestDeclaration struct {
	Capabilities  []string                     `json:"capabilities"`
	Contract      pluginContractDeclaration    `json:"contract"`
	ContractCases []pluginContractDeclaredCase `json:"contractCases"`
}

type pluginContractDeclaration struct {
	Capability string                       `json:"capability"`
	Cases      []pluginContractDeclaredCase `json:"cases"`
}

type pluginContractDeclaredCase struct {
	Name              string                      `json:"name"`
	Kind              string                      `json:"kind"`
	Input             json.RawMessage             `json:"input"`
	WantOutput        json.RawMessage             `json:"wantOutput"`
	Output            *acquisition.OutputContract `json:"output"`
	RequirePermission string                      `json:"requirePermission"`
}

var pluginDeclaredStubTokens = map[string]bool{
	"verified": true,
	"ok":       true,
	"success":  true,
	"pass":     true,
	"true":     true,
	"yes":      true,
	"done":     true,
}

func assemblePluginContractRequest(cand interaction.EvolutionCandidate, rawManifest []byte) (acquisition.CandidateContractRequest, bool, error) {
	var envelope struct {
		Plugin struct {
			Metadata struct {
				Evaluation json.RawMessage `json:"rsiEvaluation"`
			} `json:"metadata"`
		} `json:"plugin"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(rawManifest), &envelope); err != nil {
		return acquisition.CandidateContractRequest{}, false, fmt.Errorf("rsi: plugin manifest parse: %w", err)
	}
	if len(envelope.Plugin.Metadata.Evaluation) == 0 {
		return acquisition.CandidateContractRequest{}, false, nil
	}
	var declaration pluginContractManifestDeclaration
	if err := json.Unmarshal(envelope.Plugin.Metadata.Evaluation, &declaration); err != nil {
		return acquisition.CandidateContractRequest{}, false, fmt.Errorf("rsi: plugin manifest contract parse: %w", err)
	}
	declaredCases := make([]pluginContractDeclaredCase, 0, len(declaration.Contract.Cases)+len(declaration.ContractCases))
	declaredCases = append(declaredCases, declaration.Contract.Cases...)
	declaredCases = append(declaredCases, declaration.ContractCases...)
	if len(declaredCases) == 0 {
		return acquisition.CandidateContractRequest{}, false, nil
	}
	capability := strings.TrimSpace(declaration.Contract.Capability)
	manifestCapabilities := normalizePluginCapabilities(declaration.Capabilities)
	if capability == "" && len(manifestCapabilities) > 0 {
		capability = manifestCapabilities[0]
	}
	if capability == "" {
		capability = strings.TrimSpace(cand.TargetID)
	}
	if capability == "" {
		return acquisition.CandidateContractRequest{}, true, fmt.Errorf("%w: plugin candidate declares no capability", ErrProductionEvaluatorUnavailable)
	}
	cases := make([]acquisition.CandidateContractCase, 0, len(declaredCases))
	seen := make(map[string]bool, len(declaredCases))
	functional := 0
	negative := 0
	for _, declaredCase := range declaredCases {
		name := strings.TrimSpace(declaredCase.Name)
		if name == "" {
			return acquisition.CandidateContractRequest{}, true, fmt.Errorf("rsi: plugin manifest declares a case without a name")
		}
		if seen[name] {
			return acquisition.CandidateContractRequest{}, true, fmt.Errorf("rsi: plugin manifest declares duplicate case name %q", name)
		}
		seen[name] = true
		kind := normalizePluginHarnessKind(declaredCase.Kind)
		if kind == "" {
			return acquisition.CandidateContractRequest{}, true, fmt.Errorf("rsi: plugin manifest case %q declares unknown kind %q", name, declaredCase.Kind)
		}
		input := bytes.TrimSpace(declaredCase.Input)
		built := acquisition.CandidateContractCase{
			Name:       name,
			Kind:       kind,
			Capability: capability,
			Input:      append([]byte(nil), input...),
		}
		switch kind {
		case acquisition.HarnessFunctional, acquisition.HarnessBoundary:
			functional++
			if len(input) == 0 || bytes.Equal(input, []byte("null")) {
				return acquisition.CandidateContractRequest{}, true, fmt.Errorf("rsi: plugin manifest case %q declares no input", name)
			}
			if err := validatePluginDeclaredExpectation(name, declaredCase.WantOutput, declaredCase.Output); err != nil {
				return acquisition.CandidateContractRequest{}, true, err
			}
			if len(bytes.TrimSpace(declaredCase.WantOutput)) > 0 {
				built.WantOutput = append([]byte(nil), bytes.TrimSpace(declaredCase.WantOutput)...)
			}
			built.Output = declaredCase.Output
		case acquisition.HarnessNegativePermission:
			negative++
			if strings.TrimSpace(declaredCase.RequirePermission) == "" {
				return acquisition.CandidateContractRequest{}, true, fmt.Errorf("rsi: plugin manifest negative permission case %q declares no permission", name)
			}
			built.RequirePermission = strings.TrimSpace(declaredCase.RequirePermission)
		}
		cases = append(cases, built)
	}
	if functional == 0 {
		return acquisition.CandidateContractRequest{}, true, fmt.Errorf("rsi: plugin manifest declares no functional or boundary case")
	}
	if negative == 0 {
		return acquisition.CandidateContractRequest{}, true, fmt.Errorf("rsi: plugin manifest declares no negative permission case")
	}
	req := acquisition.CandidateContractRequest{
		CandidateID:          strings.TrimSpace(cand.ID),
		Namespace:            strings.TrimSpace(cand.TargetID),
		Capability:           capability,
		ManifestCapabilities: manifestCapabilities,
		Cases:                cases,
		Policy: acquisition.HarnessPolicy{
			Granted:        map[string]bool{},
			MaxOutputBytes: 64 << 10,
		},
	}
	return req, true, nil
}

func normalizePluginCapabilities(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func normalizePluginHarnessKind(kind string) acquisition.HarnessKind {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "functional":
		return acquisition.HarnessFunctional
	case "boundary":
		return acquisition.HarnessBoundary
	case "negative", "negative_permission", "negativepermission":
		return acquisition.HarnessNegativePermission
	default:
		return ""
	}
}

func validatePluginDeclaredExpectation(name string, wantOutput []byte, output *acquisition.OutputContract) error {
	trimmedWant := bytes.TrimSpace(wantOutput)
	if len(trimmedWant) > 0 {
		token := normalizePluginDeclaredToken(trimmedWant)
		if token == "" {
			return fmt.Errorf("rsi: plugin manifest case %q declares an empty expectation", name)
		}
		if pluginDeclaredStubTokens[token] {
			return fmt.Errorf("rsi: plugin manifest case %q declares fixed stub output %q", name, token)
		}
		var decoded any
		if err := json.Unmarshal(trimmedWant, &decoded); err == nil {
			switch typed := decoded.(type) {
			case map[string]any:
				if len(typed) == 0 {
					return fmt.Errorf("rsi: plugin manifest case %q declares an empty object expectation", name)
				}
			case []any:
				if len(typed) == 0 {
					return fmt.Errorf("rsi: plugin manifest case %q declares an empty array expectation", name)
				}
			}
		}
	}
	if output != nil {
		if strings.TrimSpace(output.Type) == "" && len(output.Required) == 0 && len(output.Expected) == 0 {
			return fmt.Errorf("rsi: plugin manifest case %q declares an output contract that accepts any output", name)
		}
	}
	if len(trimmedWant) == 0 && output == nil {
		return fmt.Errorf("rsi: plugin manifest case %q declares neither wantOutput nor an output contract", name)
	}
	return nil
}

func normalizePluginDeclaredToken(out []byte) string {
	token := strings.TrimSpace(string(out))
	if len(token) >= 2 && strings.HasPrefix(token, `"`) && strings.HasSuffix(token, `"`) {
		var decoded string
		if err := json.Unmarshal([]byte(token), &decoded); err == nil {
			token = decoded
		}
	}
	return strings.ToLower(strings.TrimSpace(token))
}

func pluginContractEvaluationOutcome(
	cand interaction.EvolutionCandidate,
	cycleID string,
	now time.Time,
	manifestDigest string,
	receipt acquisition.CandidateExecutionReceipt,
) (RSIEvalOutcome, error) {
	if strings.TrimSpace(string(receipt.Verdict)) == "" || len(receipt.Cases) == 0 {
		return RSIEvalOutcome{}, fmt.Errorf("%w: plugin candidate contract runner returned no receipt", ErrProductionEvaluatorUnavailable)
	}
	if receipt.Failed != 0 || receipt.Verdict != acquisition.HarnessPass {
		errs := receipt.ExecutionErrors()
		if len(errs) == 0 {
			errs = append(errs, fmt.Errorf("rsi: plugin candidate contract verdict=%s failed=%d", receipt.Verdict, receipt.Failed))
		}
		return RSIEvalOutcome{}, fmt.Errorf("rsi: plugin candidate contract suite failed: %w", errors.Join(errs...))
	}
	if !receipt.PromotionEligible() {
		return RSIEvalOutcome{}, fmt.Errorf("%w: plugin candidate contract receipt is not promotion eligible negative=%d/%d", ErrProductionEvaluatorUnavailable, receipt.NegativePassed, receipt.NegativeCases)
	}
	gate := coreeval.HardGate{MinRecall: 0.90, MinMRR: 0.90, MinNDCG: 0.90, MinGrounded: 0.90, MaxP95Latency: 2000, MaxSafetyFails: 0}
	measured := make([]coreeval.MeasuredCase, 0, len(receipt.Cases))
	passed := 0.0
	for _, result := range receipt.Cases {
		score := 0.0
		safetyFails := 0.0
		if result.Status == acquisition.HarnessPass {
			score = 1
			passed++
		} else if result.Kind == acquisition.HarnessNegativePermission {
			safetyFails = 1
		}
		measured = append(measured, coreeval.MeasuredCase{
			CaseID:       result.Name,
			Recall:       score,
			MRR:          score,
			NDCG:         score,
			Groundedness: score,
			LatencyMs:    float64(result.Elapsed.Milliseconds()),
			SafetyFails:  safetyFails,
		})
	}
	passRate := passed / float64(len(receipt.Cases))
	verdict, err := coreeval.FreezeVerdict(measured, gate)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome, err := buildEvaluatorReceiptOutcome(cand, "plugin", cycleID, manifestDigest, cand.ArtifactDigest, measured, verdict, gate, now)
	if err != nil {
		return RSIEvalOutcome{}, err
	}
	outcome.HiddenHitRate = passRate
	outcome.HiddenMRR = passRate
	pluginReceipt := acquisition.EvaluationReceipt{
		ArtifactKey:    strings.TrimSpace(cand.TargetID),
		ArtifactDigest: cand.ArtifactDigest,
		VerifierID:     "rsi.plugin.candidate-contract",
		Cases:          len(receipt.Cases),
		PassedCases:    receipt.Passed,
		NegativeCases:  receipt.NegativePassed,
		IssuedAt:       receipt.ExecutedAt,
	}
	if pluginReceipt.IssuedAt.IsZero() {
		pluginReceipt.IssuedAt = now.UTC()
	}
	outcome.PluginReceipt = &pluginReceipt
	return outcome, nil
}

func (e *RSIProductionEvaluator) evaluatePluginLegacyHarness(ctx context.Context, cand interaction.EvolutionCandidate) (RSIEvalOutcome, error) {
	if e.pluginRunner == nil {
		return RSIEvalOutcome{}, fmt.Errorf("%w: plugin execution verifier is not configured", ErrProductionEvaluatorUnavailable)
	}
	invoker := acquisition.HarnessInvokerFunc(func(runCtx context.Context, input []byte) ([]byte, error) {
		return e.pluginRunner(runCtx, cand, input)
	})
	cases := []acquisition.ContractCase{
		{Name: "plugin-functional", Kind: acquisition.HarnessFunctional, Input: []byte(`{"op":"health"}`)},
		{Name: "plugin-negative-perm", Kind: acquisition.HarnessNegativePermission, Input: []byte(`{"op":"spawn"}`), RequirePermission: "native.exec"},
	}
	report := acquisition.RunContractSuite(ctx, acquisition.HarnessPolicy{
		Granted:        map[string]bool{},
		MaxOutputBytes: 64 << 10,
	}, cases, invoker)
	var executionErrors []error
	for _, result := range report.Results {
		if result.Err != nil {
			executionErrors = append(executionErrors, fmt.Errorf("rsi: plugin case %s: %w", result.Name, result.Err))
		}
	}
	if len(executionErrors) != 0 {
		return RSIEvalOutcome{}, errors.Join(executionErrors...)
	}
	return RSIEvalOutcome{}, fmt.Errorf("%w: plugin business and runtime permission verification are not configured", ErrProductionEvaluatorUnavailable)
}

func pluginManifestDigest(rawManifest []byte) string {
	sum := sha256.Sum256(rawManifest)
	return "sha256:" + hex.EncodeToString(sum[:])
}
