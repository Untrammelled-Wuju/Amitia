package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/interaction"
)

type rsiWiringSupervisor struct {
	runtime_supervisor.Supervisor
}

type rsiRecordingContractVerifier struct {
	calls   int
	req     acquisition.CandidateContractRequest
	receipt acquisition.CandidateExecutionReceipt
	err     error
}

func (v *rsiRecordingContractVerifier) VerifyCandidateContract(_ context.Context, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
	v.calls++
	v.req = req
	return v.receipt, v.err
}

func TestWireRSIPluginContractRunnerInjectsKernelPorts(t *testing.T) {
	evaluator := NewRSIProductionEvaluator(interaction.NewEvolutionBuildWorkspace(), nil, nil)
	wireRSIPluginContractRunner(evaluator, nil)
	if evaluator.pluginContractRunner != nil {
		t.Fatalf("nil container must not inject a runner")
	}
	wireRSIPluginContractRunner(evaluator, &kernel.Container{CandidateMgr: &kernel.CandidateContributionManager{}})
	if evaluator.pluginContractRunner != nil {
		t.Fatalf("container without supervisor must not inject a runner")
	}

	container := &kernel.Container{
		RuntimeSupervisor: rsiWiringSupervisor{},
		CandidateMgr:      &kernel.CandidateContributionManager{},
	}
	wireRSIPluginContractRunner(evaluator, container)
	if evaluator.pluginContractRunner == nil {
		t.Fatalf("expected live kernel ports to inject a plugin contract runner")
	}
	_, err := evaluator.pluginContractRunner(context.Background(), interaction.EvolutionCandidate{ID: "candidate"}, acquisition.CandidateContractRequest{Capability: "tool"})
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) {
		t.Fatalf("production runner must require independent cases: %v", err)
	}
}

func TestRSIPluginProductionRequiresIndependentCases(t *testing.T) {
	ctx := context.Background()
	cand := interaction.EvolutionCandidate{ID: "candidate", TargetID: "plugin", GoalID: "goal"}
	request := acquisition.CandidateContractRequest{CandidateID: cand.ID, DefinitionHash: "build-hash", Namespace: cand.TargetID, Capability: "tool", Cases: []acquisition.CandidateContractCase{{Name: "candidate-controlled"}}}
	calls := 0
	runner := func(_ context.Context, _ interaction.EvolutionCandidate, actual acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		calls++
		if actual.CandidateID != cand.ID || actual.Namespace != cand.TargetID || actual.Capability != "tool" || len(actual.Cases) != 2 || actual.Cases[0].Name != "trusted-case" {
			t.Fatalf("runner received incorrect trusted request: %+v", actual)
		}
		return acquisition.CandidateExecutionReceipt{CandidateID: cand.ID, DefinitionHash: "build-hash", Generation: 2, InstanceID: "instance", Namespace: cand.TargetID, Capability: "tool", VerifierID: "test-verifier", ExecutedAt: time.Now(), Verdict: acquisition.HarnessPass, Passed: 2, Calls: 2, NegativeCases: 1, NegativePassed: 1, Cases: []acquisition.CandidateExecutionCaseResult{{Name: "trusted-case", Kind: acquisition.HarnessFunctional, Status: acquisition.HarnessPass, Calls: 1}, {Name: "permission", Kind: acquisition.HarnessNegativePermission, Status: acquisition.HarnessPass, Calls: 1}}}, nil
	}
	_, err := runPluginContractWithTrustedCases(ctx, cand, request, runner, nil)
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) || calls != 0 {
		t.Fatalf("missing independent cases must stop execution: calls=%d err=%v", calls, err)
	}
	original := errors.New("trusted case storage unavailable")
	_, err = runPluginContractWithTrustedCases(ctx, cand, request, runner, func(context.Context, interaction.EvolutionCandidate, string) ([]acquisition.CandidateContractCase, error) {
		return nil, original
	})
	if !errors.Is(err, original) || calls != 0 {
		t.Fatalf("source error lost or runner invoked: calls=%d err=%v", calls, err)
	}
	_, err = runPluginContractWithTrustedCases(ctx, cand, request, runner, func(_ context.Context, actual interaction.EvolutionCandidate, capability string) ([]acquisition.CandidateContractCase, error) {
		if actual.ID != cand.ID || actual.GoalID != cand.GoalID || capability != "tool" {
			t.Fatalf("incorrect independent case scope: %+v %q", actual, capability)
		}
		return []acquisition.CandidateContractCase{{Name: "trusted-case", Kind: acquisition.HarnessFunctional}, {Name: "permission", Kind: acquisition.HarnessNegativePermission}}, nil
	})
	if err != nil || calls != 1 || request.Cases[0].Name != "candidate-controlled" {
		t.Fatalf("independent cases were not used correctly: calls=%d err=%v", calls, err)
	}
}

func TestRSIPluginReceiptRejectsUnboundOrUnexecutedEvidence(t *testing.T) {
	req := acquisition.CandidateContractRequest{CandidateID: "candidate", DefinitionHash: "build-hash", Namespace: "plugin", Capability: "tool", Cases: []acquisition.CandidateContractCase{{Name: "functional", Kind: acquisition.HarnessFunctional}, {Name: "permission", Kind: acquisition.HarnessNegativePermission}}}
	original := errors.New("original candidate execution failure")
	for _, tc := range []struct {
		name string
		edit func(*acquisition.CandidateExecutionReceipt)
	}{
		{"wrong candidate", func(r *acquisition.CandidateExecutionReceipt) { r.CandidateID = "other" }},
		{"wrong capability", func(r *acquisition.CandidateExecutionReceipt) { r.Capability = "other" }},
		{"wrong definition", func(r *acquisition.CandidateExecutionReceipt) { r.DefinitionHash = "other" }},
		{"missing generation", func(r *acquisition.CandidateExecutionReceipt) { r.Generation = 0 }},
		{"missing instance", func(r *acquisition.CandidateExecutionReceipt) { r.InstanceID = "" }},
		{"missing verifier", func(r *acquisition.CandidateExecutionReceipt) { r.VerifierID = "" }},
		{"wrong case", func(r *acquisition.CandidateExecutionReceipt) { r.Cases[0].Name = "other" }},
		{"duplicate case", func(r *acquisition.CandidateExecutionReceipt) { r.Cases[1] = r.Cases[0] }},
		{"unexecuted permission", func(r *acquisition.CandidateExecutionReceipt) { r.Cases[1].Calls = 0 }},
		{"wrong counters", func(r *acquisition.CandidateExecutionReceipt) { r.Passed = 99 }},
		{"case error", func(r *acquisition.CandidateExecutionReceipt) { r.Cases[0].Err = original }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			receipt := acquisition.CandidateExecutionReceipt{CandidateID: "candidate", DefinitionHash: "build-hash", Generation: 2, InstanceID: "instance", Namespace: "plugin", Capability: "tool", VerifierID: "verifier", ExecutedAt: time.Now(), Verdict: acquisition.HarnessPass, Passed: 2, Calls: 2, NegativeCases: 1, NegativePassed: 1, Cases: []acquisition.CandidateExecutionCaseResult{{Name: "functional", Kind: acquisition.HarnessFunctional, Status: acquisition.HarnessPass, Calls: 1}, {Name: "permission", Kind: acquisition.HarnessNegativePermission, Status: acquisition.HarnessPass, Calls: 1}}}
			if err := validateTrustedPluginReceipt(req, receipt); err != nil {
				t.Fatalf("valid receipt rejected: %v", err)
			}
			tc.edit(&receipt)
			err := validateTrustedPluginReceipt(req, receipt)
			if err == nil {
				t.Fatal("invalid receipt accepted")
			}
			if tc.name == "case error" && !errors.Is(err, original) {
				t.Fatalf("original case error lost: %v", err)
			}
		})
	}
}

func TestPluginContractRunnerFromVerifierConsumesRealReceipt(t *testing.T) {
	ctx := context.Background()
	ws := interaction.NewEvolutionBuildWorkspace()
	cand := buildRSIPluginContractCandidate(t, ws, "test.plugin.adapter", rsiPluginContractManifest)
	receipt := acquisition.CandidateExecutionReceipt{
		CandidateID:    cand.ID,
		Namespace:      "test.plugin.adapter",
		Capability:     "weather.query",
		Verdict:        acquisition.HarnessPass,
		Passed:         3,
		Calls:          3,
		NegativeCases:  1,
		NegativePassed: 1,
		ExecutedAt:     time.Now(),
		Cases: []acquisition.CandidateExecutionCaseResult{
			{Name: "shanghai_forecast", Kind: acquisition.HarnessFunctional, Status: acquisition.HarnessPass, Calls: 1},
			{Name: "beijing_forecast", Kind: acquisition.HarnessFunctional, Status: acquisition.HarnessPass, Calls: 1},
			{Name: "deny_native_exec", Kind: acquisition.HarnessNegativePermission, Status: acquisition.HarnessPass, Calls: 1},
		},
	}
	verifier := &rsiRecordingContractVerifier{receipt: receipt}
	runner := PluginContractRunnerFromVerifier(verifier)
	got, err := runner(ctx, cand, acquisition.CandidateContractRequest{CandidateID: cand.ID})
	if err != nil {
		t.Fatalf("adapter returned error: %v", err)
	}
	if verifier.calls != 1 || verifier.req.CandidateID != cand.ID {
		t.Fatalf("adapter did not delegate to verifier: calls=%d req=%+v", verifier.calls, verifier.req)
	}
	if got.CandidateID != receipt.CandidateID || got.Verdict != receipt.Verdict || len(got.Cases) != 3 {
		t.Fatalf("adapter did not return the real receipt: %+v", got)
	}

	evaluator := NewRSIProductionEvaluator(ws, nil, nil)
	evaluator.pluginContractRunner = PluginContractRunnerFromVerifier(verifier)
	outcome, err := evaluator.Evaluate(ctx, cand, RSIEvolutionCycleRequest{}, "cycle-plugin-adapter", time.Now())
	if err != nil || outcome.Receipt.Digest == "" {
		t.Fatalf("declared contract must consume the real receipt: outcome=%+v err=%v", outcome, err)
	}
	if outcome.PluginReceipt == nil || !outcome.PluginReceipt.Passed() || outcome.PluginReceipt.Cases != 3 {
		t.Fatalf("plugin receipt not propagated: %+v", outcome.PluginReceipt)
	}

	undeclaredManifest := strings.Replace(rsiPluginContractManifest, `"contract": {`, `"contractDisabled": {`, 1)
	undeclaredCand := buildRSIPluginContractCandidate(t, ws, "test.plugin.undeclared", undeclaredManifest)
	compat := NewRSIProductionEvaluator(ws, nil, nil)
	compat.pluginContractRunner = PluginContractRunnerFromVerifier(&rsiRecordingContractVerifier{})
	callsBefore := verifier.calls
	outcome, err = compat.Evaluate(ctx, undeclaredCand, RSIEvolutionCycleRequest{}, "cycle-plugin-undeclared-adapter", time.Now())
	if !errors.Is(err, ErrProductionEvaluatorUnavailable) || outcome.Receipt.Digest != "" || verifier.calls != callsBefore {
		t.Fatalf("undeclared contract must keep compatibility branch: outcome=%+v err=%v calls=%d->%d", outcome, err, callsBefore, verifier.calls)
	}
}
