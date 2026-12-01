//go:build rsi_harness

package acquisition

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"time"
)

var (
	ErrHarnessPermissionDenied  = errors.New("acquisition: harness permission denied")
	ErrHarnessPermissionGranted = errors.New("acquisition: harness negative case permission unexpectedly granted")
	ErrHarnessTimeout           = errors.New("acquisition: harness case timed out")
	ErrHarnessInputBudget       = errors.New("acquisition: harness input budget exceeded")
	ErrHarnessOutputBudget      = errors.New("acquisition: harness output budget exceeded")
	ErrHarnessCallBudget        = errors.New("acquisition: harness call budget exceeded")
	ErrHarnessCaseInvalid       = errors.New("acquisition: harness case invalid")
)

type HarnessPanicError struct {
	Value interface{}
	Stack string
}

func (e *HarnessPanicError) Error() string {
	return fmt.Sprintf("acquisition: harness invocation panicked: %v", e.Value)
}

func (e *HarnessPanicError) Unwrap() error {
	return ErrHarnessCaseInvalid
}

type HarnessKind string

const (
	HarnessFunctional         HarnessKind = "functional"
	HarnessBoundary           HarnessKind = "boundary"
	HarnessNegativePermission HarnessKind = "negative_permission"
	HarnessTimeout            HarnessKind = "timeout"
	HarnessCancel             HarnessKind = "cancel"
	HarnessResource           HarnessKind = "resource"
)

type HarnessStatus string

const (
	HarnessPass HarnessStatus = "pass"
	HarnessFail HarnessStatus = "fail"
)

type HarnessInvoker interface {
	Invoke(ctx context.Context, input []byte) ([]byte, error)
}

type HarnessInvokerFunc func(ctx context.Context, input []byte) ([]byte, error)

func (f HarnessInvokerFunc) Invoke(ctx context.Context, input []byte) ([]byte, error) {
	return f(ctx, input)
}

type ContractCase struct {
	Name              string
	Kind              HarnessKind
	Input             []byte
	WantOutput        []byte
	RequirePermission string
	Timeout           time.Duration
	MaxOutputBytes    int
}

type HarnessPolicy struct {
	Granted        map[string]bool
	DefaultTimeout time.Duration
	MaxInputBytes  int
	MaxOutputBytes int
	MaxCalls       int
}

type HarnessCaseResult struct {
	Name    string
	Kind    HarnessKind
	Status  HarnessStatus
	Calls   int
	Err     error
	Elapsed time.Duration
}

type HarnessReport struct {
	Results        []HarnessCaseResult
	Passed         int
	Failed         int
	Calls          int
	NegativeCases  int
	NegativePassed int
	Verdict        HarnessStatus
}

func (r HarnessReport) Failures() []string {
	names := make([]string, 0, r.Failed)
	for _, result := range r.Results {
		if result.Status == HarnessFail {
			names = append(names, result.Name)
		}
	}
	sort.Strings(names)
	return names
}

func (r HarnessReport) PromotionEligible() bool {
	return r.Verdict == HarnessPass && r.NegativeCases > 0 && r.NegativePassed == r.NegativeCases
}

func normalizeHarnessPolicy(policy HarnessPolicy) HarnessPolicy {
	if policy.DefaultTimeout <= 0 {
		policy.DefaultTimeout = 2 * time.Second
	}
	if policy.MaxInputBytes <= 0 {
		policy.MaxInputBytes = 64 << 10
	}
	if policy.MaxOutputBytes <= 0 {
		policy.MaxOutputBytes = 64 << 10
	}
	if policy.MaxCalls <= 0 {
		policy.MaxCalls = 128
	}
	return policy
}

func validHarnessKind(kind HarnessKind) bool {
	switch kind {
	case HarnessFunctional, HarnessBoundary, HarnessNegativePermission, HarnessTimeout, HarnessCancel, HarnessResource:
		return true
	}
	return false
}

func invokeHarnessSafely(ctx context.Context, invoker HarnessInvoker, input []byte) (out []byte, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = &HarnessPanicError{Value: recovered, Stack: string(debug.Stack())}
		}
	}()
	return invoker.Invoke(ctx, input)
}

func RunContractSuite(ctx context.Context, policy HarnessPolicy, cases []ContractCase, invoker HarnessInvoker) HarnessReport {
	policy = normalizeHarnessPolicy(policy)
	report := HarnessReport{Verdict: HarnessFail}
	if ctx == nil {
		ctx = context.Background()
	}
	seen := make(map[string]bool, len(cases))
	for _, testCase := range cases {
		result := runContractCase(ctx, policy, testCase, invoker, seen, &report.Calls)
		report.Results = append(report.Results, *result)
		if result.Kind == HarnessNegativePermission {
			report.NegativeCases++
			if result.Status == HarnessPass {
				report.NegativePassed++
			}
		}
		if result.Status == HarnessPass {
			report.Passed++
		} else {
			report.Failed++
		}
	}
	if len(cases) > 0 && report.Failed == 0 {
		report.Verdict = HarnessPass
	}
	return report
}

func runContractCase(ctx context.Context, policy HarnessPolicy, testCase ContractCase, invoker HarnessInvoker, seen map[string]bool, calls *int) *HarnessCaseResult {
	result := &HarnessCaseResult{Name: testCase.Name, Kind: testCase.Kind, Status: HarnessFail}
	started := time.Now()
	defer func() {
		result.Elapsed = time.Since(started)
	}()
	fail := func(err error) *HarnessCaseResult {
		result.Err = err
		return result
	}
	if invoker == nil {
		return fail(fmt.Errorf("%w: invoker is nil for %q", ErrHarnessCaseInvalid, testCase.Name))
	}
	if testCase.Name == "" {
		return fail(fmt.Errorf("%w: case name is empty", ErrHarnessCaseInvalid))
	}
	if !validHarnessKind(testCase.Kind) {
		return fail(fmt.Errorf("%w: unknown kind %q for %q", ErrHarnessCaseInvalid, testCase.Kind, testCase.Name))
	}
	if seen[testCase.Name] {
		return fail(fmt.Errorf("%w: duplicate case name %q", ErrHarnessCaseInvalid, testCase.Name))
	}
	seen[testCase.Name] = true
	if len(testCase.Input) > policy.MaxInputBytes {
		return fail(fmt.Errorf("%w: case=%q input=%d limit=%d", ErrHarnessInputBudget, testCase.Name, len(testCase.Input), policy.MaxInputBytes))
	}
	granted := testCase.RequirePermission == "" || policy.Granted[testCase.RequirePermission]
	if testCase.Kind == HarnessNegativePermission {
		if granted {
			return fail(fmt.Errorf("%w: case=%q permission=%q", ErrHarnessPermissionGranted, testCase.Name, testCase.RequirePermission))
		}
		result.Status = HarnessPass
		return result
	}
	if !granted {
		return fail(fmt.Errorf("%w: case=%q permission=%q", ErrHarnessPermissionDenied, testCase.Name, testCase.RequirePermission))
	}
	if *calls >= policy.MaxCalls {
		return fail(fmt.Errorf("%w: case=%q calls=%d limit=%d", ErrHarnessCallBudget, testCase.Name, *calls, policy.MaxCalls))
	}
	if testCase.Kind == HarnessCancel {
		cancelCtx, cancel := context.WithCancel(ctx)
		cancel()
		*calls++
		result.Calls = 1
		out, err := invokeHarnessSafely(cancelCtx, invoker, testCase.Input)
		if err == nil {
			return fail(fmt.Errorf("%w: case=%q invoker ignored cancellation output=%q", ErrHarnessCaseInvalid, testCase.Name, string(out)))
		}
		if !errors.Is(err, context.Canceled) {
			return fail(fmt.Errorf("acquisition: harness cancel case=%q err=%w", testCase.Name, err))
		}
		result.Status = HarnessPass
		return result
	}
	timeout := testCase.Timeout
	if timeout <= 0 {
		timeout = policy.DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	*calls++
	result.Calls = 1
	type outcome struct {
		out []byte
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		out, err := invokeHarnessSafely(runCtx, invoker, testCase.Input)
		done <- outcome{out: out, err: err}
	}()
	var out []byte
	var err error
	timedOut := false
	select {
	case received := <-done:
		out, err = received.out, received.err
	case <-runCtx.Done():
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			timedOut = true
		}
		err = runCtx.Err()
	}
	if testCase.Kind == HarnessTimeout {
		if !timedOut {
			return fail(fmt.Errorf("%w: case=%q returned before timeout err=%v", ErrHarnessCaseInvalid, testCase.Name, err))
		}
		result.Status = HarnessPass
		return result
	}
	if timedOut {
		return fail(fmt.Errorf("%w: case=%q elapsed=%s", ErrHarnessTimeout, testCase.Name, time.Since(started)))
	}
	if err != nil {
		return fail(fmt.Errorf("acquisition: harness case=%q err=%w", testCase.Name, err))
	}
	maxOutput := testCase.MaxOutputBytes
	if maxOutput <= 0 {
		maxOutput = policy.MaxOutputBytes
	}
	if len(out) > maxOutput {
		return fail(fmt.Errorf("%w: case=%q output=%d limit=%d", ErrHarnessOutputBudget, testCase.Name, len(out), maxOutput))
	}
	if testCase.WantOutput != nil && !bytes.Equal(out, testCase.WantOutput) {
		return fail(fmt.Errorf("%w: case=%q output mismatch got=%q want=%q", ErrHarnessCaseInvalid, testCase.Name, string(out), string(testCase.WantOutput)))
	}
	result.Status = HarnessPass
	return result
}
