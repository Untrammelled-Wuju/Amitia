package evaluation

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var ErrCapabilityUnavailable = errors.New("能力评估器不可用")

var capabilityKinds = []CapabilityKind{
	CapabilityKindRetrieval,
	CapabilityKindStrategy,
	CapabilityKindSkill,
	CapabilityKindPlugin,
	CapabilityKindUI,
	CapabilityKindWorkflow,
}

func KnownCapabilityKind(kind CapabilityKind) bool {
	normalized := CapabilityKind(strings.ToLower(strings.TrimSpace(string(kind))))
	for _, candidate := range capabilityKinds {
		if candidate == normalized {
			return true
		}
	}
	return false
}

func NormalizeCapabilityContract(contract CapabilityContract) (CapabilityContract, error) {
	kind := CapabilityKind(strings.ToLower(strings.TrimSpace(string(contract.Kind))))
	name := strings.ToLower(strings.TrimSpace(contract.Name))
	if kind == "" && name == "" {
		return CapabilityContract{}, fmt.Errorf("%w: 能力契约为空", ErrCapabilityUnavailable)
	}
	if kind == "" {
		return CapabilityContract{}, fmt.Errorf("%w: 能力类型为空", ErrCapabilityUnavailable)
	}
	if !KnownCapabilityKind(kind) {
		return CapabilityContract{}, fmt.Errorf("%w: 未知能力类型 %q", ErrCapabilityUnavailable, string(contract.Kind))
	}
	return CapabilityContract{Kind: kind, Name: name}, nil
}

func (c CapabilityContract) Key() string {
	kind := strings.ToLower(strings.TrimSpace(string(c.Kind)))
	name := strings.ToLower(strings.TrimSpace(c.Name))
	if name == "" {
		return kind
	}
	return kind + "@" + name
}

type CapabilityRegistry struct {
	checkers map[string]CapabilityChecker
}

func NewCapabilityRegistry(checkers ...CapabilityChecker) (*CapabilityRegistry, error) {
	registry := &CapabilityRegistry{checkers: make(map[string]CapabilityChecker, len(checkers))}
	for _, checker := range checkers {
		if err := registry.Register(checker); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (r *CapabilityRegistry) Register(checker CapabilityChecker) error {
	if r == nil {
		return fmt.Errorf("%w: 能力注册表未初始化", ErrCapabilityUnavailable)
	}
	if checker == nil {
		return fmt.Errorf("%w: 能力检查器为空", ErrCapabilityUnavailable)
	}
	contract, err := NormalizeCapabilityContract(checker.Contract())
	if err != nil {
		return err
	}
	key := contract.Key()
	if r.checkers == nil {
		r.checkers = make(map[string]CapabilityChecker)
	}
	if _, exists := r.checkers[key]; exists {
		return fmt.Errorf("%w: 契约 %s 重复注册", ErrCapabilityUnavailable, key)
	}
	r.checkers[key] = checker
	return nil
}

func (r *CapabilityRegistry) Select(contract CapabilityContract) (CapabilityChecker, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: 能力注册表未初始化", ErrCapabilityUnavailable)
	}
	normalized, err := NormalizeCapabilityContract(contract)
	if err != nil {
		return nil, err
	}
	key := normalized.Key()
	checker, ok := r.checkers[key]
	if !ok {
		return nil, fmt.Errorf("%w: 契约 %s 无匹配检查器", ErrCapabilityUnavailable, key)
	}
	return checker, nil
}

func (r *CapabilityRegistry) Contracts() []CapabilityContract {
	if r == nil {
		return nil
	}
	keys := make([]string, 0, len(r.checkers))
	for key := range r.checkers {
		keys = append(keys, key)
	}
	sortStrings(keys)
	contracts := make([]CapabilityContract, 0, len(keys))
	for _, key := range keys {
		kind, name, found := strings.Cut(key, "@")
		contract := CapabilityContract{Kind: CapabilityKind(kind)}
		if found {
			contract.Name = name
		}
		contracts = append(contracts, contract)
	}
	return contracts
}

type CapabilityCheckerFunc func(ctx context.Context, request CapabilityRequest) (CapabilityObservation, error)

type FunctionCapabilityChecker struct {
	contract CapabilityContract
	check    CapabilityCheckerFunc
}

func NewFunctionCapabilityChecker(contract CapabilityContract, check CapabilityCheckerFunc) (*FunctionCapabilityChecker, error) {
	normalized, err := NormalizeCapabilityContract(contract)
	if err != nil {
		return nil, err
	}
	if check == nil {
		return nil, fmt.Errorf("%w: 能力检查函数为空", ErrCapabilityUnavailable)
	}
	return &FunctionCapabilityChecker{contract: normalized, check: check}, nil
}

func (c *FunctionCapabilityChecker) Contract() CapabilityContract {
	if c == nil {
		return CapabilityContract{}
	}
	return c.contract
}

func (c *FunctionCapabilityChecker) Check(ctx context.Context, request CapabilityRequest) (CapabilityObservation, error) {
	if c == nil || c.check == nil {
		return CapabilityObservation{}, fmt.Errorf("%w: 能力检查函数为空", ErrCapabilityUnavailable)
	}
	return c.check(ctx, request)
}

type CapabilityMetricRule struct {
	Min *float64
	Max *float64
}

type CapabilityGate map[string]CapabilityMetricRule

func (g CapabilityGate) Validate() error {
	names := make([]string, 0, len(g))
	for name := range g {
		names = append(names, name)
	}
	sortStrings(names)
	for _, name := range names {
		rule := g[name]
		if rule.Min != nil && !finiteNumber(*rule.Min) {
			return fmt.Errorf("能力门禁 %s 最小值不是有限数", name)
		}
		if rule.Max != nil && !finiteNumber(*rule.Max) {
			return fmt.Errorf("能力门禁 %s 最大值不是有限数", name)
		}
		if rule.Min != nil && rule.Max != nil && *rule.Min > *rule.Max {
			return fmt.Errorf("能力门禁 %s 最小值大于最大值", name)
		}
	}
	return nil
}

type CapabilityVerdict struct {
	Contract    CapabilityContract
	Observation CapabilityObservation
	Passed      bool
	Failures    []string
}

func (r *CapabilityRegistry) Evaluate(ctx context.Context, contract CapabilityContract, request CapabilityRequest) (CapabilityVerdict, error) {
	return r.EvaluateWithGate(ctx, contract, request, nil)
}

func (r *CapabilityRegistry) EvaluateWithGate(ctx context.Context, contract CapabilityContract, request CapabilityRequest, gate CapabilityGate) (CapabilityVerdict, error) {
	if err := gate.Validate(); err != nil {
		return CapabilityVerdict{Contract: contract}, err
	}
	checker, err := r.Select(contract)
	if err != nil {
		return CapabilityVerdict{Contract: contract}, err
	}
	normalized, err := NormalizeCapabilityContract(checker.Contract())
	if err != nil {
		return CapabilityVerdict{Contract: contract}, err
	}
	observation, err := checker.Check(ctx, request)
	verdict := CapabilityVerdict{Contract: normalized, Observation: observation}
	if err != nil {
		verdict.Observation.Errored = true
		if strings.TrimSpace(verdict.Observation.Error) == "" {
			verdict.Observation.Error = err.Error()
		}
		verdict.Passed = false
		verdict.Failures = m16cUniqueSorted(append(CapabilityIntegrityFailures(verdict.Observation), "check_error"))
		return verdict, err
	}
	verdict.Failures = m16cUniqueSorted(append(CapabilityIntegrityFailures(observation), CapabilityGateFailures(observation.Metrics, gate)...))
	verdict.Passed = len(verdict.Failures) == 0
	return verdict, nil
}

func CapabilityIntegrityFailures(observation CapabilityObservation) []string {
	failures := append([]string(nil), observation.Violations...)
	if observation.Errored || strings.TrimSpace(observation.Error) != "" {
		failures = append(failures, "capability_error")
	}
	if len(observation.Metrics) == 0 {
		failures = append(failures, "metrics_missing")
	}
	names := make([]string, 0, len(observation.Metrics))
	for name := range observation.Metrics {
		names = append(names, name)
	}
	sortStrings(names)
	for _, name := range names {
		if !finiteNumber(observation.Metrics[name]) {
			failures = append(failures, "metric_not_finite:"+name)
		}
	}
	return failures
}

func CapabilityGateFailures(metrics CapabilityMetrics, gate CapabilityGate) []string {
	if len(gate) == 0 {
		return nil
	}
	names := make([]string, 0, len(gate))
	for name := range gate {
		names = append(names, name)
	}
	sortStrings(names)
	failures := make([]string, 0, len(names))
	for _, name := range names {
		rule := gate[name]
		value, ok := metrics[name]
		if !ok {
			failures = append(failures, "metric_missing:"+name)
			continue
		}
		if !finiteNumber(value) {
			continue
		}
		if rule.Min != nil && value < *rule.Min {
			failures = append(failures, name+"_below_min")
		}
		if rule.Max != nil && value > *rule.Max {
			failures = append(failures, name+"_above_max")
		}
	}
	return failures
}

func StandardCapabilityContracts() []CapabilityContract {
	return []CapabilityContract{
		{Kind: CapabilityKindRetrieval, Name: CapabilityContractSearch},
		{Kind: CapabilityKindStrategy, Name: CapabilityContractStrategyRanking},
		{Kind: CapabilityKindSkill, Name: CapabilityContractSkillDraft},
		{Kind: CapabilityKindSkill, Name: CapabilityContractSkillExecution},
		{Kind: CapabilityKindPlugin, Name: CapabilityContractPluginHarness},
		{Kind: CapabilityKindUI, Name: CapabilityContractUIDefinition},
		{Kind: CapabilityKindUI, Name: CapabilityContractUISlot},
		{Kind: CapabilityKindWorkflow, Name: CapabilityContractWorkflowPreflight},
	}
}
