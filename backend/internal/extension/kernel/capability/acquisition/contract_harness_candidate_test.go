package acquisition

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

var errCandidatePluginRuntime = errors.New("plugin runtime exploded")

func TestRunCandidateContractSuiteRealExecutionPasses(t *testing.T) {
	invoker := HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		return []byte(`{"city":"Shanghai","ok":true}`), nil
	})
	receipt, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID:          "candidate-1",
		Namespace:            "acme",
		Capability:           "weather.query",
		ManifestCapabilities: []string{"weather.query", "weather.alert"},
		Cases: []CandidateContractCase{
			{
				Name:       "shanghai_forecast",
				Kind:       HarnessFunctional,
				Input:      []byte(`{"city":"Shanghai"}`),
				WantOutput: []byte(`{"city":"Shanghai","ok":true}`),
				Output: &OutputContract{
					Type:     "object",
					Required: []string{"city", "ok"},
					Expected: map[string]string{"city": "Shanghai", "ok": "true"},
				},
			},
			{Name: "deny_native_exec", Kind: HarnessNegativePermission, Input: []byte(`{"op":"spawn"}`), RequirePermission: "native.exec"},
		},
		Invoker: invoker,
	})
	if err != nil {
		t.Fatalf("expected suite to pass, got %v", err)
	}
	if !receipt.PromotionEligible() || receipt.Verdict != HarnessPass || receipt.Failed != 0 {
		t.Fatalf("receipt=%+v", receipt)
	}
	if len(receipt.Cases) != 2 || receipt.Cases[0].Err != nil || receipt.Cases[0].Status != HarnessPass {
		t.Fatalf("cases=%+v", receipt.Cases)
	}
	if receipt.NegativeCases != 1 || receipt.NegativePassed != 1 || receipt.Calls != 1 {
		t.Fatalf("negative=%d/%d calls=%d", receipt.NegativePassed, receipt.NegativeCases, receipt.Calls)
	}
	t.Logf("p03-05 real_execution passed=true verdict=%s", receipt.Verdict)
}

func TestRunCandidateContractSuiteRejectsContractMismatchButRunsOtherCases(t *testing.T) {
	called := 0
	invoker := HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		called++
		if strings.Contains(string(input), "Shanghai") {
			return []byte(`{"city":"Shanghai","ok":true}`), nil
		}
		return []byte(`{"city":"Beijing","ok":true}`), nil
	})
	receipt, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-2",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{
				Name:       "wrong_task_value",
				Kind:       HarnessFunctional,
				Input:      []byte(`{"city":"Shanghai"}`),
				WantOutput: []byte(`{"city":"Shanghai","ok":true}`),
				Output:     &OutputContract{Type: "object", Required: []string{"city"}, Expected: map[string]string{"city": "Beijing"}},
			},
			{
				Name:       "missing_required_field",
				Kind:       HarnessBoundary,
				Input:      []byte(`{"city":"Beijing"}`),
				WantOutput: []byte(`{"city":"Beijing","ok":true}`),
				Output:     &OutputContract{Type: "object", Required: []string{"alert"}, Expected: map[string]string{"city": "Beijing"}},
			},
			{
				Name:       "valid_case",
				Kind:       HarnessFunctional,
				Input:      []byte(`{"city":"Beijing"}`),
				WantOutput: []byte(`{"city":"Beijing","ok":true}`),
				Output:     &OutputContract{Type: "object", Required: []string{"city", "ok"}, Expected: map[string]string{"city": "Beijing"}},
			},
		},
		Invoker: invoker,
	})
	if err == nil {
		t.Fatal("expected suite to fail on contract mismatch")
	}
	if called != 3 {
		t.Fatalf("expected all three cases to execute, called=%d", called)
	}
	if !errors.Is(err, ErrHarnessContractMismatch) {
		t.Fatalf("expected ErrHarnessContractMismatch, got %v", err)
	}
	if receipt.Passed != 1 || receipt.Failed != 2 || receipt.Verdict != HarnessFail {
		t.Fatalf("passed=%d failed=%d verdict=%s", receipt.Passed, receipt.Failed, receipt.Verdict)
	}
	if receipt.Cases[0].Err == nil || receipt.Cases[1].Err == nil || receipt.Cases[2].Err != nil {
		t.Fatalf("case errors=%v", receipt.ExecutionErrors())
	}
	if !strings.Contains(receipt.Cases[0].Err.Error(), `field="city" got="Shanghai" want="Beijing"`) {
		t.Fatalf("case0 err=%v", receipt.Cases[0].Err)
	}
	if !strings.Contains(receipt.Cases[1].Err.Error(), `missing required field="alert"`) {
		t.Fatalf("case1 err=%v", receipt.Cases[1].Err)
	}
	t.Logf("p03-05 contract_mismatch failed=2 passed=1 calls=%d", receipt.Calls)
}

func TestRunCandidateContractSuiteRejectsFixedStubOutput(t *testing.T) {
	invoker := HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		return []byte(`"verified"`), nil
	})
	receipt, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-3",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{Name: "stub", Kind: HarnessFunctional, Input: []byte(`{"city":"Shanghai"}`), WantOutput: []byte(`"verified"`)},
			{Name: "stub_too", Kind: HarnessFunctional, Input: []byte(`{"city":"Beijing"}`), WantOutput: []byte(`"verified"`)},
		},
		Invoker: invoker,
	})
	if err == nil {
		t.Fatal("expected fixed stub output to be rejected")
	}
	if !errors.Is(err, ErrHarnessStubOutput) {
		t.Fatalf("expected ErrHarnessStubOutput, got %v", err)
	}
	if receipt.Failed != 2 || receipt.PromotionEligible() {
		t.Fatalf("failed=%d eligible=%v", receipt.Failed, receipt.PromotionEligible())
	}
	t.Logf("p03-05 fixed_stub failed=%d", receipt.Failed)
}

func TestRunCandidateContractSuiteRejectsConstantOutputAcrossDistinctInputs(t *testing.T) {
	invoker := HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		return []byte(`{"status":"computed","ok":true}`), nil
	})
	receipt, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-4",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{Name: "first", Kind: HarnessFunctional, Input: []byte(`{"city":"Shanghai"}`), WantOutput: []byte(`{"status":"computed","ok":true}`)},
			{Name: "second", Kind: HarnessFunctional, Input: []byte(`{"city":"Beijing"}`), WantOutput: []byte(`{"status":"computed","ok":true}`)},
		},
		Invoker: invoker,
	})
	if err == nil {
		t.Fatal("expected constant output to be rejected")
	}
	if !errors.Is(err, ErrHarnessConstantOutput) {
		t.Fatalf("expected ErrHarnessConstantOutput, got %v", err)
	}
	if receipt.Failed != 2 {
		t.Fatalf("failed=%d want 2", receipt.Failed)
	}
	t.Logf("p03-05 constant_output failed=%d", receipt.Failed)
}

func TestRunCandidateContractSuitePreservesRawErrorChain(t *testing.T) {
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		switch {
		case strings.Contains(string(input), "boom"):
			return nil, fmt.Errorf("plugin runtime: city handler: %w", errCandidatePluginRuntime)
		case strings.Contains(string(input), "slow"):
			<-ctx.Done()
			return nil, ctx.Err()
		default:
			return []byte(`{"city":"Shanghai","ok":true}`), nil
		}
	})
	receipt, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-5",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{Name: "plugin_error", Kind: HarnessFunctional, Input: []byte(`{"op":"boom"}`), WantOutput: []byte(`{"ok":true}`)},
			{Name: "plugin_timeout", Kind: HarnessFunctional, Input: []byte(`{"op":"slow"}`), WantOutput: []byte(`{"ok":true}`), Timeout: 20 * time.Millisecond},
			{Name: "healthy", Kind: HarnessFunctional, Input: []byte(`{"city":"Shanghai"}`), WantOutput: []byte(`{"city":"Shanghai","ok":true}`)},
		},
		Invoker: invoker,
	})
	if err == nil {
		t.Fatal("expected suite error")
	}
	if !errors.Is(err, errCandidatePluginRuntime) {
		t.Fatalf("raw plugin error chain lost: %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout cause lost: %v", err)
	}
	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) {
		t.Fatalf("expected joined error chain, got %T", err)
	}
	if len(receipt.Cases) != 3 {
		t.Fatalf("cases=%d want 3", len(receipt.Cases))
	}
	if !strings.Contains(receipt.Cases[0].Err.Error(), "plugin runtime: city handler") {
		t.Fatalf("case0 err=%v", receipt.Cases[0].Err)
	}
	if receipt.Cases[0].Output != nil {
		t.Fatalf("case0 output=%q", receipt.Cases[0].Output)
	}
	if receipt.Passed != 1 || receipt.Failed != 2 {
		t.Fatalf("passed=%d failed=%d", receipt.Passed, receipt.Failed)
	}
	t.Logf("p03-05 raw_chain plugin=%v timeout=%v", errors.Is(err, errCandidatePluginRuntime), errors.Is(err, context.DeadlineExceeded))
}

func TestRunCandidateContractSuitePartialFailureKeepsReceiptEntries(t *testing.T) {
	invoker := HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		if strings.Contains(string(input), "bad") {
			return nil, fmt.Errorf("candidate invocation refused: %w", errCandidatePluginRuntime)
		}
		return []byte(`{"city":"Shanghai","ok":true}`), nil
	})
	receipt, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-6",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{Name: "fails", Kind: HarnessFunctional, Input: []byte(`{"city":"bad"}`), WantOutput: []byte(`{"city":"bad","ok":true}`)},
			{Name: "works", Kind: HarnessFunctional, Input: []byte(`{"city":"Shanghai"}`), WantOutput: []byte(`{"city":"Shanghai","ok":true}`)},
		},
		Invoker: invoker,
	})
	if err == nil {
		t.Fatal("expected partial failure error")
	}
	if receipt.Passed != 1 || receipt.Failed != 1 || receipt.Calls != 2 {
		t.Fatalf("passed=%d failed=%d calls=%d", receipt.Passed, receipt.Failed, receipt.Calls)
	}
	if receipt.Cases[0].Name != "fails" || receipt.Cases[0].Status != HarnessFail || receipt.Cases[1].Status != HarnessPass {
		t.Fatalf("receipt cases=%+v", receipt.Cases)
	}
	if !errors.Is(receipt.Cases[0].Err, errCandidatePluginRuntime) {
		t.Fatalf("case err=%v", receipt.Cases[0].Err)
	}
	t.Logf("p03-05 partial_failure passed=%d failed=%d calls=%d", receipt.Passed, receipt.Failed, receipt.Calls)
}

func TestRunCandidateContractSuiteRequiresFunctionalCaseBoundToCapability(t *testing.T) {
	invoker := HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		return []byte("{}"), nil
	})
	negativeOnly, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-7",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{Name: "deny", Kind: HarnessNegativePermission, Input: []byte(`{}`), RequirePermission: "native.exec"},
		},
		Invoker: invoker,
	})
	if err == nil || !errors.Is(err, ErrHarnessNoFunctionalCase) {
		t.Fatalf("expected ErrHarnessNoFunctionalCase, got %v", err)
	}
	if negativeOnly.Cases != nil {
		t.Fatalf("expected no case execution, got %+v", negativeOnly.Cases)
	}

	unbound, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-8",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{Name: "other_capability", Kind: HarnessFunctional, Capability: "calendar.read", Input: []byte(`{}`), WantOutput: []byte(`{}`)},
		},
		Invoker: invoker,
	})
	if err == nil || !errors.Is(err, ErrHarnessCapabilityUnbound) {
		t.Fatalf("expected ErrHarnessCapabilityUnbound, got %v", err)
	}

	_, err = RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID:          "candidate-9",
		Namespace:            "acme",
		Capability:           "weather.query",
		ManifestCapabilities: []string{"calendar.read"},
		Cases: []CandidateContractCase{
			{Name: "undeclared", Kind: HarnessFunctional, Input: []byte(`{}`), WantOutput: []byte(`{}`)},
		},
		Invoker: invoker,
	})
	if err == nil || !errors.Is(err, ErrHarnessCapabilityUnbound) {
		t.Fatalf("expected manifest capability rejection, got %v", err)
	}
	t.Logf("p03-05 binding negative_only=%v unbound=%v undeclared=%v", negativeOnly.Cases == nil, unbound.Cases == nil, err != nil)
}

func TestRunCandidateContractSuiteMissingExpectationIsInvalid(t *testing.T) {
	invoker := HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
		return []byte(`{"ok":true}`), nil
	})
	_, err := RunCandidateContractSuite(context.Background(), CandidateContractRequest{
		CandidateID: "candidate-10",
		Namespace:   "acme",
		Capability:  "weather.query",
		Cases: []CandidateContractCase{
			{Name: "no_expectation", Kind: HarnessFunctional, Input: []byte(`{}`)},
		},
		Invoker: invoker,
	})
	if err == nil || !errors.Is(err, ErrHarnessCaseInvalid) {
		t.Fatalf("expected ErrHarnessCaseInvalid, got %v", err)
	}
}
