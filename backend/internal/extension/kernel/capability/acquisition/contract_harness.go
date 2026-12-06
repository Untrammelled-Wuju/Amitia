package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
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
	ErrHarnessStubOutput        = errors.New("acquisition: harness fixed stub output rejected")
	ErrHarnessConstantOutput    = errors.New("acquisition: harness constant output across distinct inputs")
	ErrHarnessContractMismatch  = errors.New("acquisition: harness output contract mismatch")
	ErrHarnessCapabilityUnbound = errors.New("acquisition: harness case capability is not declared by the candidate manifest")
	ErrHarnessNoFunctionalCase  = errors.New("acquisition: harness requires at least one functional or boundary case")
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
	Output  []byte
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
			result.Output = append([]byte(nil), out...)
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
	if err == nil {
		result.Output = append([]byte(nil), out...)
	}
	if testCase.Kind == HarnessTimeout {
		if !timedOut {
			return fail(fmt.Errorf("%w: case=%q returned before timeout err=%v", ErrHarnessCaseInvalid, testCase.Name, err))
		}
		result.Status = HarnessPass
		return result
	}
	if timedOut {
		return fail(fmt.Errorf("%w: case=%q elapsed=%s: %w", ErrHarnessTimeout, testCase.Name, time.Since(started), runCtx.Err()))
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

type OutputContract struct {
	Type     string
	Required []string
	Expected map[string]string
}

type CandidateContractCase struct {
	Name              string
	Kind              HarnessKind
	Capability        string
	Input             []byte
	WantOutput        []byte
	Output            *OutputContract
	RequirePermission string
	Timeout           time.Duration
	MaxOutputBytes    int
}

type CandidateContractRequest struct {
	CandidateID          string
	DefinitionHash       string
	Namespace            string
	Capability           string
	ManifestCapabilities []string
	Cases                []CandidateContractCase
	Policy               HarnessPolicy
	Invoker              HarnessInvoker
}

type CandidateExecutionCaseResult struct {
	Name    string
	Kind    HarnessKind
	Status  HarnessStatus
	Calls   int
	Output  []byte
	Err     error
	Elapsed time.Duration
}

type CandidateExecutionReceipt struct {
	CandidateID    string
	Namespace      string
	Capability     string
	DefinitionHash string
	Generation     int64
	InstanceID     string
	VerifierID     string
	Cases          []CandidateExecutionCaseResult
	Passed         int
	Failed         int
	Calls          int
	NegativeCases  int
	NegativePassed int
	Verdict        HarnessStatus
	ExecutedAt     time.Time
}

func (r CandidateExecutionReceipt) PromotionEligible() bool {
	return r.Verdict == HarnessPass && r.Failed == 0 && r.NegativeCases > 0 && r.NegativePassed == r.NegativeCases
}

func (r CandidateExecutionReceipt) ExecutionErrors() []error {
	var errs []error
	for _, result := range r.Cases {
		if result.Err != nil {
			errs = append(errs, result.Err)
		}
	}
	return errs
}

var harnessStubOutputTokens = map[string]bool{
	"verified": true,
	"ok":       true,
	"success":  true,
	"pass":     true,
	"true":     true,
	"yes":      true,
	"done":     true,
}

type candidateContractMeta struct {
	kind     HarnessKind
	input    []byte
	contract *OutputContract
}

type candidatePassedCase struct {
	resultIndex int
	input       []byte
	output      []byte
}

func RunCandidateContractSuite(ctx context.Context, req CandidateContractRequest) (CandidateExecutionReceipt, error) {
	receipt := CandidateExecutionReceipt{
		CandidateID: strings.TrimSpace(req.CandidateID),
		Namespace:   strings.TrimSpace(req.Namespace),
		Capability:  strings.TrimSpace(req.Capability),
		VerifierID:  "acquisition.candidate-contract-suite",
		Verdict:     HarnessFail,
		ExecutedAt:  time.Now().UTC(),
	}
	cases, meta, err := translateCandidateContractCases(&req)
	if err != nil {
		return receipt, err
	}
	report := RunContractSuite(ctx, req.Policy, cases, req.Invoker)
	report = applyCandidateContractChecks(report, meta)
	receipt.Cases = make([]CandidateExecutionCaseResult, 0, len(report.Results))
	var caseErrors []error
	for _, result := range report.Results {
		receipt.Cases = append(receipt.Cases, CandidateExecutionCaseResult{
			Name:    result.Name,
			Kind:    result.Kind,
			Status:  result.Status,
			Calls:   result.Calls,
			Output:  append([]byte(nil), result.Output...),
			Err:     result.Err,
			Elapsed: result.Elapsed,
		})
		if result.Err != nil {
			caseErrors = append(caseErrors, result.Err)
		}
		if result.Kind == HarnessNegativePermission {
			receipt.NegativeCases++
			if result.Status == HarnessPass {
				receipt.NegativePassed++
			}
		}
	}
	receipt.Passed = report.Passed
	receipt.Failed = report.Failed
	receipt.Calls = report.Calls
	receipt.Verdict = report.Verdict
	if len(caseErrors) > 0 {
		return receipt, fmt.Errorf("acquisition: candidate contract suite failed cases=%v: %w", report.Failures(), errors.Join(caseErrors...))
	}
	return receipt, nil
}

func translateCandidateContractCases(req *CandidateContractRequest) ([]ContractCase, map[string]candidateContractMeta, error) {
	capability := strings.TrimSpace(req.Capability)
	if capability == "" {
		return nil, nil, fmt.Errorf("%w: capability is required", ErrHarnessCaseInvalid)
	}
	if len(req.ManifestCapabilities) > 0 && !containsHarnessCapability(req.ManifestCapabilities, capability) {
		return nil, nil, fmt.Errorf("%w: capability=%q manifest=%v", ErrHarnessCapabilityUnbound, capability, req.ManifestCapabilities)
	}
	if len(req.Cases) == 0 {
		return nil, nil, fmt.Errorf("%w: at least one case is required", ErrHarnessCaseInvalid)
	}
	cases := make([]ContractCase, 0, len(req.Cases))
	meta := make(map[string]candidateContractMeta, len(req.Cases))
	functional := 0
	var violations []error
	for _, testCase := range req.Cases {
		kind := testCase.Kind
		if kind == "" {
			kind = HarnessFunctional
		}
		caseCapability := strings.TrimSpace(testCase.Capability)
		if caseCapability == "" {
			caseCapability = capability
		}
		if caseCapability != capability {
			violations = append(violations, fmt.Errorf("%w: case=%q capability=%q suite=%q", ErrHarnessCapabilityUnbound, testCase.Name, caseCapability, capability))
		}
		if kind == HarnessFunctional || kind == HarnessBoundary {
			functional++
			if testCase.WantOutput == nil && testCase.Output == nil {
				violations = append(violations, fmt.Errorf("%w: case=%q functional case requires WantOutput or Output contract", ErrHarnessCaseInvalid, testCase.Name))
			}
		}
		cases = append(cases, ContractCase{
			Name:              testCase.Name,
			Kind:              kind,
			Input:             testCase.Input,
			WantOutput:        testCase.WantOutput,
			RequirePermission: testCase.RequirePermission,
			Timeout:           testCase.Timeout,
			MaxOutputBytes:    testCase.MaxOutputBytes,
		})
		meta[testCase.Name] = candidateContractMeta{kind: kind, input: testCase.Input, contract: testCase.Output}
	}
	if functional == 0 {
		violations = append(violations, fmt.Errorf("%w: cases=%d", ErrHarnessNoFunctionalCase, len(req.Cases)))
	}
	if len(violations) > 0 {
		return nil, nil, errors.Join(violations...)
	}
	return cases, meta, nil
}

func containsHarnessCapability(capabilities []string, capability string) bool {
	for _, item := range capabilities {
		if strings.TrimSpace(item) == capability {
			return true
		}
	}
	return false
}

func applyCandidateContractChecks(report HarnessReport, meta map[string]candidateContractMeta) HarnessReport {
	passed := make([]candidatePassedCase, 0, len(report.Results))
	for index := range report.Results {
		result := &report.Results[index]
		caseMeta, ok := meta[result.Name]
		if !ok || (caseMeta.kind != HarnessFunctional && caseMeta.kind != HarnessBoundary) {
			continue
		}
		if result.Status == HarnessPass && caseMeta.contract != nil {
			if err := validateHarnessOutputContract(result.Name, result.Output, caseMeta.contract); err != nil {
				result.Status = HarnessFail
				result.Err = err
			}
		}
		if result.Status != HarnessPass {
			continue
		}
		if harnessStubOutputTokens[normalizeHarnessOutputToken(result.Output)] {
			result.Status = HarnessFail
			result.Err = fmt.Errorf("%w: case=%q output=%q", ErrHarnessStubOutput, result.Name, string(result.Output))
			continue
		}
		passed = append(passed, candidatePassedCase{
			resultIndex: index,
			input:       append([]byte(nil), caseMeta.input...),
			output:      append([]byte(nil), result.Output...),
		})
	}
	grouped := make(map[string][]int)
	for index, item := range passed {
		key := string(item.output)
		grouped[key] = append(grouped[key], index)
	}
	for _, indexes := range grouped {
		if len(indexes) < 2 {
			continue
		}
		distinctInputs := make(map[string]bool, len(indexes))
		for _, index := range indexes {
			distinctInputs[string(passed[index].input)] = true
		}
		if len(distinctInputs) <= 1 {
			continue
		}
		for _, index := range indexes {
			result := &report.Results[passed[index].resultIndex]
			result.Status = HarnessFail
			result.Err = fmt.Errorf("%w: case=%q identical output across %d distinct inputs", ErrHarnessConstantOutput, result.Name, len(distinctInputs))
		}
	}
	report.Passed = 0
	report.Failed = 0
	for _, result := range report.Results {
		if result.Status == HarnessPass {
			report.Passed++
		} else {
			report.Failed++
		}
	}
	if len(report.Results) > 0 && report.Failed == 0 {
		report.Verdict = HarnessPass
	} else {
		report.Verdict = HarnessFail
	}
	return report
}

func normalizeHarnessOutputToken(out []byte) string {
	token := strings.TrimSpace(string(out))
	if len(token) >= 2 && strings.HasPrefix(token, `"`) && strings.HasSuffix(token, `"`) {
		var decoded string
		if err := json.Unmarshal([]byte(token), &decoded); err == nil {
			token = decoded
		}
	}
	return strings.ToLower(strings.TrimSpace(token))
}

func harnessJSONTypeName(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

func harnessOutputPath(root any, path string) (any, bool) {
	current := root
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func harnessScalarString(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprintf("%v", typed)
		}
		return string(encoded)
	}
}

func validateHarnessOutputContract(caseName string, out []byte, contract *OutputContract) error {
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 {
		return fmt.Errorf("%w: case=%q output is empty", ErrHarnessContractMismatch, caseName)
	}
	var decoded any
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return fmt.Errorf("%w: case=%q output is not valid JSON: %w", ErrHarnessContractMismatch, caseName, err)
	}
	actualType := harnessJSONTypeName(decoded)
	if contract.Type != "" && !strings.EqualFold(contract.Type, actualType) {
		return fmt.Errorf("%w: case=%q type got=%s want=%s", ErrHarnessContractMismatch, caseName, actualType, contract.Type)
	}
	if object, ok := decoded.(map[string]any); ok {
		for _, field := range contract.Required {
			if _, exists := object[field]; !exists {
				return fmt.Errorf("%w: case=%q missing required field=%q", ErrHarnessContractMismatch, caseName, field)
			}
		}
	}
	for field, want := range contract.Expected {
		got, exists := harnessOutputPath(decoded, field)
		if !exists {
			return fmt.Errorf("%w: case=%q expected field=%q missing", ErrHarnessContractMismatch, caseName, field)
		}
		gotValue := harnessScalarString(got)
		if gotValue != want {
			return fmt.Errorf("%w: case=%q field=%q got=%q want=%q", ErrHarnessContractMismatch, caseName, field, gotValue, want)
		}
	}
	return nil
}
