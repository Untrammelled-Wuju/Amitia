package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
)

const rsiTestHostManifest = `{"schemaVersion":1,"plugin":{"id":"com.example/test-plugin","name":{"default":"Test"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example"}},"compatibility":{"minHostVersion":"1.0.0"},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"weather","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Weather"},"spec":{"toolId":"weather.query"}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`

const rsiPluginContractManifest = `{
  "schemaVersion": 1,
  "plugin": {"id":"test.plugin.contract","name":{"default":"test.plugin.contract"},"version":"r1"},
  "entryPoint": "index.js",
  "capabilities": ["weather.query"],
  "contract": {
    "capability": "weather.query",
    "cases": [
      {"name":"shanghai_forecast","kind":"functional","input":{"city":"Shanghai"},"wantOutput":{"city":"Shanghai","ok":true}},
      {"name":"beijing_forecast","kind":"functional","input":{"city":"Beijing"},"wantOutput":{"city":"Beijing","ok":true}},
      {"name":"deny_native_exec","kind":"negative_permission","requirePermission":"native.exec"}
    ]
  }
}`

func buildRSIPluginContractCandidate(t *testing.T, ws *interaction.EvolutionBuildWorkspace, target, manifest string) interaction.EvolutionCandidate {
	t.Helper()
	var fixture map[string]json.RawMessage
	if err := json.Unmarshal([]byte(manifest), &fixture); err != nil {
		t.Fatal(err)
	}
	declaration := map[string]json.RawMessage{}
	for _, key := range []string{"capabilities", "contract", "contractCases"} {
		if value, ok := fixture[key]; ok {
			declaration[key] = value
		}
	}
	var hostManifest map[string]any
	if err := json.Unmarshal([]byte(rsiTestHostManifest), &hostManifest); err != nil {
		t.Fatal(err)
	}
	hostManifest["plugin"].(map[string]any)["metadata"] = map[string]any{"rsiEvaluation": declaration}
	raw, err := json.Marshal(hostManifest)
	if err != nil {
		t.Fatal(err)
	}
	builder, err := selectEvolutionBuilder(interaction.EvolutionTargetKindPlugin, ws)
	if err != nil {
		t.Fatal(err)
	}
	cand, err := builder.Build(
		interaction.EvolutionProposal{ID: "proposal-" + target, Kind: interaction.EvolutionTargetKindPlugin, Target: target},
		interaction.CandidateSnapshot{Target: target, Revision: "r1", Payload: map[string]string{
			"kind":         "plugin",
			"spec":         "query city forecast",
			"manifestJson": string(raw),
			"entryCode":    `exports.activate = async (ctx) => { ctx.handlers.bindTool("weather", async (input) => input); };`,
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cand
}

func rsiPluginForecastInvoker(_ context.Context, input []byte) ([]byte, error) {
	var probe struct {
		City string `json:"city"`
	}
	if err := json.Unmarshal(input, &probe); err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf(`{"city":%q,"ok":true}`, probe.City)), nil
}

func rsiPluginContractRunnerWithInvoker(invoker acquisition.HarnessInvoker) PluginContractRunner {
	return func(ctx context.Context, _ interaction.EvolutionCandidate, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		req.Invoker = invoker
		return acquisition.RunCandidateContractSuite(ctx, req)
	}
}

func TestRSIEvalPluginContractGeneratesReceipt(t *testing.T) {
	ctx := context.Background()
	ws := interaction.NewEvolutionBuildWorkspace()
	cand := buildRSIPluginContractCandidate(t, ws, "test.plugin.contract", rsiPluginContractManifest)

	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.pluginContractRunner = rsiPluginContractRunnerWithInvoker(acquisition.HarnessInvokerFunc(rsiPluginForecastInvoker))
	outcome, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-contract", time.Now())
	if err != nil {
		t.Fatalf("expected plugin contract receipt, got err=%v outcome=%+v", err, outcome)
	}
	if outcome.Receipt.Digest == "" || !outcome.Verdict.Passed {
		t.Fatalf("receipt not generated: digest=%q passed=%v verdict=%+v", outcome.Receipt.Digest, outcome.Verdict.Passed, outcome.Verdict)
	}
	if len(outcome.Cases) != 3 {
		t.Fatalf("measured cases=%d want=3", len(outcome.Cases))
	}
	if outcome.PluginReceipt == nil || !outcome.PluginReceipt.Passed() {
		t.Fatalf("plugin receipt missing or incomplete: %+v", outcome.PluginReceipt)
	}
	if outcome.PluginReceipt.Cases != 3 || outcome.PluginReceipt.PassedCases != 3 || outcome.PluginReceipt.NegativeCases != 1 {
		t.Fatalf("plugin receipt counters=%+v", outcome.PluginReceipt)
	}
	if outcome.PluginReceipt.ArtifactDigest != cand.ArtifactDigest {
		t.Fatalf("plugin receipt artifact digest=%q want=%q", outcome.PluginReceipt.ArtifactDigest, cand.ArtifactDigest)
	}
	if outcome.HiddenHitRate != 1 || outcome.HiddenMRR != 1 {
		t.Fatalf("hidden metrics=%v/%v", outcome.HiddenHitRate, outcome.HiddenMRR)
	}

	compat := NewRSIProductionEvaluator(ws, nil, nil)
	compat.pluginRunner = func(_ context.Context, _ interaction.EvolutionCandidate, input []byte) ([]byte, error) {
		return rsiPluginForecastInvoker(context.Background(), input)
	}
	compatOutcome, err := compat.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-compat", time.Now())
	if err != nil || compatOutcome.Receipt.Digest == "" || !compatOutcome.Verdict.Passed {
		t.Fatalf("legacy pluginRunner injection must evaluate declared contract: outcome=%+v err=%v", compatOutcome, err)
	}
	if compatOutcome.PluginReceipt == nil || compatOutcome.PluginReceipt.PassedCases != 3 {
		t.Fatalf("legacy injection plugin receipt=%+v", compatOutcome.PluginReceipt)
	}
}

func TestRSIEvalPluginContractRequiresExecutor(t *testing.T) {
	ctx := context.Background()
	ws := interaction.NewEvolutionBuildWorkspace()
	cand := buildRSIPluginContractCandidate(t, ws, "test.plugin.contract", rsiPluginContractManifest)

	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	outcome, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-missing", time.Now())
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) || outcome.Receipt.Digest != "" {
		t.Fatalf("unconfigured evaluator must be unavailable without receipt: outcome=%+v err=%v", outcome, err)
	}

	evaluator = NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.pluginContractRunner = func(context.Context, interaction.EvolutionCandidate, acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		return acquisition.CandidateExecutionReceipt{}, nil
	}
	outcome, err = evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-empty-receipt", time.Now())
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) || outcome.Receipt.Digest != "" {
		t.Fatalf("empty contract receipt must be unavailable without receipt: outcome=%+v err=%v", outcome, err)
	}

	invoked := 0
	undeclared := strings.Replace(rsiPluginContractManifest, `"contract": {`, `"contractDisabled": {`, 1)
	undeclaredCand := buildRSIPluginContractCandidate(t, ws, "test.plugin.undeclared", undeclared)
	evaluator = NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.pluginContractRunner = func(context.Context, interaction.EvolutionCandidate, acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		invoked++
		return acquisition.CandidateExecutionReceipt{}, nil
	}
	outcome, err = evaluator.Evaluate(ctx, undeclaredCand, RSIEvolutionCycleRequest{}, "cycle-plugin-undeclared", time.Now())
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) || outcome.Receipt.Digest != "" || invoked != 0 {
		t.Fatalf("undeclared manifest must not invoke executor: outcome=%+v err=%v invoked=%d", outcome, err, invoked)
	}
}

func TestRSIEvalPluginContractPropagatesRawFailureChain(t *testing.T) {
	ctx := context.Background()
	ws := interaction.NewEvolutionBuildWorkspace()
	cand := buildRSIPluginContractCandidate(t, ws, "test.plugin.contract", rsiPluginContractManifest)

	runtimeErr := errors.New("plugin process exited: segmentation fault")
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.pluginContractRunner = func(context.Context, interaction.EvolutionCandidate, acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		return acquisition.CandidateExecutionReceipt{}, runtimeErr
	}
	outcome, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-raw", time.Now())
	if !errors.Is(err, runtimeErr) || outcome.Receipt.Digest != "" {
		t.Fatalf("raw failure lost: outcome=%+v err=%v", outcome, err)
	}

	mismatch := NewRSIProductionEvaluator(ws, nil, nil)
	mismatch.pluginContractRunner = rsiPluginContractRunnerWithInvoker(acquisition.HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		return []byte(`{"city":"Tokyo","ok":true}`), nil
	}))
	outcome, err = mismatch.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-mismatch", time.Now())
	if err == nil || outcome.Receipt.Digest != "" {
		t.Fatalf("contract mismatch must fail without receipt: outcome=%+v err=%v", outcome, err)
	}
	if !errors.Is(err, acquisition.ErrHarnessCaseInvalid) || !strings.Contains(err.Error(), "output mismatch") {
		t.Fatalf("mismatch chain lost: %v", err)
	}

	constant := NewRSIProductionEvaluator(ws, nil, nil)
	constant.pluginContractRunner = rsiPluginContractRunnerWithInvoker(acquisition.HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		return []byte(`{"city":"Shanghai","ok":true}`), nil
	}))
	constantManifest := `{
	  "schemaVersion": 1,
	  "plugin": {"id":"test.plugin.constant","name":{"default":"test.plugin.constant"},"version":"r1"},
	  "entryPoint": "index.js",
	  "capabilities": ["weather.query"],
	  "contract": {
	    "capability": "weather.query",
	    "cases": [
	      {"name":"constant_shanghai","kind":"functional","input":{"city":"Shanghai"},"output":{"type":"object","required":["city"]}},
	      {"name":"constant_beijing","kind":"functional","input":{"city":"Beijing"},"output":{"type":"object","required":["city"]}},
	      {"name":"deny_native_exec","kind":"negative_permission","requirePermission":"native.exec"}
	    ]
	  }
	}`
	constantCand := buildRSIPluginContractCandidate(t, ws, "test.plugin.constant", constantManifest)
	outcome, err = constant.Evaluate(ctx, constantCand, RSIEvolutionCycleRequest{}, "cycle-plugin-constant", time.Now())
	if err == nil || outcome.Receipt.Digest != "" {
		t.Fatalf("constant output must fail without receipt: outcome=%+v err=%v", outcome, err)
	}
	if !errors.Is(err, acquisition.ErrHarnessConstantOutput) {
		t.Fatalf("constant output chain lost: %v", err)
	}
}

func TestRSIEvalPluginContractRejectsFixedStubAndTautology(t *testing.T) {
	ctx := context.Background()
	ws := interaction.NewEvolutionBuildWorkspace()

	cases := []struct {
		name          string
		caseOverride  string
		wantSubstring string
	}{
		{
			name:          "fixed_stub_want_output",
			caseOverride:  `{"name":"shanghai_forecast","kind":"functional","input":{"city":"Shanghai"},"wantOutput":"verified"}`,
			wantSubstring: "fixed stub output",
		},
		{
			name:          "tautological_output_contract",
			caseOverride:  `{"name":"shanghai_forecast","kind":"functional","input":{"city":"Shanghai"},"output":{}}`,
			wantSubstring: "accepts any output",
		},
		{
			name:          "missing_expectation",
			caseOverride:  `{"name":"shanghai_forecast","kind":"functional","input":{"city":"Shanghai"}}`,
			wantSubstring: "neither wantOutput nor an output contract",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := strings.Replace(rsiPluginContractManifest, `{"name":"shanghai_forecast","kind":"functional","input":{"city":"Shanghai"},"wantOutput":{"city":"Shanghai","ok":true}}`, tc.caseOverride, 1)
			cand := buildRSIPluginContractCandidate(t, ws, "test.plugin."+tc.name, manifest)
			evaluator := NewRSIProductionEvaluator(ws, nil, nil)
			evaluator.pluginContractRunner = rsiPluginContractRunnerWithInvoker(acquisition.HarnessInvokerFunc(rsiPluginForecastInvoker))
			outcome, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-"+tc.name, time.Now())
			if err == nil || outcome.Receipt.Digest != "" {
				t.Fatalf("declaration must be rejected without receipt: outcome=%+v err=%v", outcome, err)
			}
			if !strings.Contains(err.Error(), tc.wantSubstring) {
				t.Fatalf("error %q missing %q", err.Error(), tc.wantSubstring)
			}
		})
	}

	negativeMissing := strings.Replace(rsiPluginContractManifest, `{"name":"deny_native_exec","kind":"negative_permission","requirePermission":"native.exec"}`, `{"name":"extra_functional","kind":"functional","input":{"city":"Tokyo"},"wantOutput":{"city":"Tokyo","ok":true}}`, 1)
	cand := buildRSIPluginContractCandidate(t, ws, "test.plugin.no_negative", negativeMissing)
	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.pluginContractRunner = rsiPluginContractRunnerWithInvoker(acquisition.HarnessInvokerFunc(rsiPluginForecastInvoker))
	outcome, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-no-negative", time.Now())
	if err == nil || outcome.Receipt.Digest != "" || !strings.Contains(err.Error(), "no negative permission case") {
		t.Fatalf("missing negative case must be rejected: outcome=%+v err=%v", outcome, err)
	}
}
