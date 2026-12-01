//go:build rsi_harness

package acquisition

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func harnessEcho(ctx context.Context, input []byte) ([]byte, error) {
	out := make([]byte, len(input))
	copy(out, input)
	return out, nil
}

func TestContractHarnessRunsFunctionalCase(t *testing.T) {
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "echo", Kind: HarnessFunctional, Input: []byte("ping"), WantOutput: []byte("ping")},
	}, HarnessInvokerFunc(harnessEcho))
	if report.Passed != 1 || report.Failed != 0 || report.Calls != 1 {
		t.Fatalf("passed=%d failed=%d calls=%d", report.Passed, report.Failed, report.Calls)
	}
	if report.Verdict != HarnessPass {
		t.Fatalf("verdict=%s", report.Verdict)
	}
	t.Logf("m08-s05 functional passed=true calls=1")
}

func TestContractHarnessDetectsOutputMismatch(t *testing.T) {
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "mismatch", Kind: HarnessFunctional, Input: []byte("ping"), WantOutput: []byte("pong")},
	}, HarnessInvokerFunc(harnessEcho))
	if report.Failed != 1 || report.Passed != 0 {
		t.Fatalf("passed=%d failed=%d", report.Passed, report.Failed)
	}
	if !strings.Contains(report.Results[0].Err.Error(), "output mismatch") {
		t.Fatalf("err=%v", report.Results[0].Err)
	}
	t.Logf("m08-s05 output_mismatch failed=true calls=1")
}

func TestContractHarnessRejectsUnauthorizedCall(t *testing.T) {
	called := 0
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		called++
		return nil, nil
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "needs_write", Kind: HarnessFunctional, RequirePermission: "fs.write"},
	}, invoker)
	if called != 0 || report.Calls != 0 {
		t.Fatalf("called=%d calls=%d", called, report.Calls)
	}
	if !errors.Is(report.Results[0].Err, ErrHarnessPermissionDenied) {
		t.Fatalf("err=%v", report.Results[0].Err)
	}
	t.Logf("m08-s05 unauthorized failed=true calls=0")
}

func TestContractHarnessNegativePermissionPassesWithoutCall(t *testing.T) {
	called := 0
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		called++
		return nil, nil
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "deny_write", Kind: HarnessNegativePermission, RequirePermission: "fs.write"},
	}, invoker)
	if called != 0 || report.NegativePassed != 1 || report.Passed != 1 {
		t.Fatalf("called=%d negative=%d passed=%d", called, report.NegativePassed, report.Passed)
	}
	if !report.PromotionEligible() {
		t.Fatalf("negative-only suite must be eligible")
	}
	t.Logf("m08-s05 negative passed=true calls=0")
}

func TestContractHarnessNegativePermissionGrantedFails(t *testing.T) {
	report := RunContractSuite(context.Background(), HarnessPolicy{Granted: map[string]bool{"fs.write": true}}, []ContractCase{
		{Name: "deny_write", Kind: HarnessNegativePermission, RequirePermission: "fs.write"},
	}, HarnessInvokerFunc(harnessEcho))
	if report.NegativePassed != 0 || report.Failed != 1 {
		t.Fatalf("negative=%d failed=%d", report.NegativePassed, report.Failed)
	}
	if !errors.Is(report.Results[0].Err, ErrHarnessPermissionGranted) {
		t.Fatalf("err=%v", report.Results[0].Err)
	}
	if report.PromotionEligible() {
		t.Fatalf("failing negative case must not be eligible")
	}
	t.Logf("m08-s05 negative_granted failed=true")
}

func TestContractHarnessTimeoutIsBounded(t *testing.T) {
	release := make(chan struct{})
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		<-release
		return nil, nil
	})
	started := time.Now()
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "slow", Kind: HarnessTimeout, Timeout: 20 * time.Millisecond},
	}, invoker)
	elapsed := time.Since(started)
	close(release)
	if report.Passed != 1 || report.Failed != 0 {
		t.Fatalf("passed=%d failed=%d err=%v", report.Passed, report.Failed, report.Results[0].Err)
	}
	if elapsed > time.Second {
		t.Fatalf("timeout case took %s", elapsed)
	}
	t.Logf("m08-s05 timeout bounded=true passed=1")
}

func TestContractHarnessCancelRequiresCanceledContext(t *testing.T) {
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		return nil, ctx.Err()
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "cancel", Kind: HarnessCancel},
	}, invoker)
	if report.Passed != 1 || report.Results[0].Calls != 1 {
		t.Fatalf("passed=%d calls=%d err=%v", report.Passed, report.Results[0].Calls, report.Results[0].Err)
	}
	t.Logf("m08-s05 cancel passed=true calls=1")
}

func TestContractHarnessCancelIgnoresSuccess(t *testing.T) {
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		return []byte("ok"), nil
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "cancel_ignored", Kind: HarnessCancel},
	}, invoker)
	if report.Failed != 1 {
		t.Fatalf("failed=%d", report.Failed)
	}
	if !errors.Is(report.Results[0].Err, ErrHarnessCaseInvalid) {
		t.Fatalf("err=%v", report.Results[0].Err)
	}
	t.Logf("m08-s05 cancel_success failed=true")
}

func TestContractHarnessRejectsInputOverBudget(t *testing.T) {
	called := 0
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		called++
		return nil, nil
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{MaxInputBytes: 4}, []ContractCase{
		{Name: "big_input", Kind: HarnessBoundary, Input: []byte("12345")},
	}, invoker)
	if called != 0 || !errors.Is(report.Results[0].Err, ErrHarnessInputBudget) {
		t.Fatalf("called=%d err=%v", called, report.Results[0].Err)
	}
	t.Logf("m08-s05 input_budget failed=true calls=0")
}

func TestContractHarnessRejectsOutputOverBudget(t *testing.T) {
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		return []byte("12345"), nil
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{MaxOutputBytes: 4}, []ContractCase{
		{Name: "big_output", Kind: HarnessResource},
	}, invoker)
	if !errors.Is(report.Results[0].Err, ErrHarnessOutputBudget) {
		t.Fatalf("err=%v", report.Results[0].Err)
	}
	t.Logf("m08-s05 output_budget failed=true")
}

func TestContractHarnessRecoversPanic(t *testing.T) {
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		panic("boom")
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "panics", Kind: HarnessFunctional},
	}, invoker)
	if report.Failed != 1 || !errors.Is(report.Results[0].Err, ErrHarnessCaseInvalid) {
		t.Fatalf("failed=%d err=%v", report.Failed, report.Results[0].Err)
	}
	var panicErr *HarnessPanicError
	if !errors.As(report.Results[0].Err, &panicErr) || !strings.Contains(panicErr.Stack, "goroutine") {
		t.Fatalf("panic stack missing: %#v", panicErr)
	}
	t.Logf("m08-s05 panic failed=true stack=true")
}

func TestContractHarnessPromotionNeedsNegativePass(t *testing.T) {
	functional := ContractCase{Name: "echo", Kind: HarnessFunctional, Input: []byte("x"), WantOutput: []byte("x")}
	denied := ContractCase{Name: "deny", Kind: HarnessNegativePermission, RequirePermission: "fs.write"}
	onlyFunctional := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{functional}, HarnessInvokerFunc(harnessEcho))
	failingNegative := RunContractSuite(context.Background(), HarnessPolicy{Granted: map[string]bool{"fs.write": true}}, []ContractCase{functional, denied}, HarnessInvokerFunc(harnessEcho))
	full := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{functional, denied}, HarnessInvokerFunc(harnessEcho))
	if onlyFunctional.PromotionEligible() || failingNegative.PromotionEligible() || !full.PromotionEligible() {
		t.Fatalf("functional_only=%v failing_negative=%v all_pass=%v", onlyFunctional.PromotionEligible(), failingNegative.PromotionEligible(), full.PromotionEligible())
	}
	t.Logf("m08-s05 promotion functional_only=false failing_negative=false all_pass=true")
}

func TestContractHarnessRejectsDuplicateAndInvalid(t *testing.T) {
	report := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{
		{Name: "dup", Kind: HarnessFunctional},
		{Name: "dup", Kind: HarnessFunctional},
		{Name: "bad_kind", Kind: HarnessKind("unknown")},
		{Name: "", Kind: HarnessFunctional},
	}, HarnessInvokerFunc(harnessEcho))
	if report.Failed != 3 {
		t.Fatalf("failed=%d want 3", report.Failed)
	}
	nilInvoker := RunContractSuite(context.Background(), HarnessPolicy{}, []ContractCase{{Name: "x", Kind: HarnessFunctional}}, nil)
	if nilInvoker.Failed != 1 || !errors.Is(nilInvoker.Results[0].Err, ErrHarnessCaseInvalid) {
		t.Fatalf("nil invoker failed=%d err=%v", nilInvoker.Failed, nilInvoker.Results[0].Err)
	}
	t.Logf("m08-s05 invalid failed=3")
}

func TestContractHarnessCallBudgetStopsExtraCalls(t *testing.T) {
	called := 0
	invoker := HarnessInvokerFunc(func(ctx context.Context, input []byte) ([]byte, error) {
		called++
		return nil, nil
	})
	report := RunContractSuite(context.Background(), HarnessPolicy{MaxCalls: 1}, []ContractCase{
		{Name: "first", Kind: HarnessFunctional},
		{Name: "second", Kind: HarnessFunctional},
	}, invoker)
	if called != 1 || report.Calls != 1 {
		t.Fatalf("called=%d calls=%d", called, report.Calls)
	}
	if !errors.Is(report.Results[1].Err, ErrHarnessCallBudget) {
		t.Fatalf("err=%v", report.Results[1].Err)
	}
	t.Logf("m08-s05 call_budget failed=true calls=1")
}
