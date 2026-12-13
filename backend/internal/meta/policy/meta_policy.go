package policy

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

const (
	SectionSelection = "selection"
	SectionPriority  = "priority"
	SectionBudget    = "budget"
	SectionEarlyStop = "early_stop"
)

const (
	PolicyDigestPrefix = "meta-policy:"
	TraceDigestPrefix  = "meta-trace:"
	ReplayDigestPrefix = "meta-replay:"
	PlanDigestPrefix   = "meta-plan:"
)

var policySections = []string{SectionSelection, SectionPriority, SectionBudget, SectionEarlyStop}

var ForbiddenMetaPolicyFields = []string{
	"eval_gate",
	"permission",
	"approval",
	"budget_hard_cap",
	"hidden_set",
	"verdict",
}

type Bounds struct {
	Min     int
	Max     int
	HardCap int
}

func (b Bounds) Validate() error {
	switch {
	case b.HardCap <= 0:
		return fmt.Errorf("%w: 边界缺少正的硬上限", meta.ErrMetaInput)
	case b.Min < 0:
		return fmt.Errorf("%w: 边界最小值 %d 为负", meta.ErrMetaInput, b.Min)
	case b.Min > b.Max:
		return fmt.Errorf("%w: 边界最小值 %d 大于最大值 %d", meta.ErrMetaInput, b.Min, b.Max)
	case b.Max > b.HardCap:
		return fmt.Errorf("%w: 边界最大值 %d 超出硬上限 %d", meta.ErrMetaInput, b.Max, b.HardCap)
	}
	return nil
}

func (b Bounds) Accepts(value int) bool {
	return value >= b.Min && value <= b.Max
}

type PolicyGroup struct {
	Values map[string]int
	Bounds map[string]Bounds
}

func NewPolicyGroup(values map[string]int, bounds map[string]Bounds) PolicyGroup {
	group := PolicyGroup{
		Values: make(map[string]int, len(values)),
		Bounds: make(map[string]Bounds, len(bounds)),
	}
	for key, value := range values {
		group.Values[key] = value
	}
	for key, bound := range bounds {
		group.Bounds[key] = bound
	}
	return group
}

func (g PolicyGroup) Clone() PolicyGroup {
	return NewPolicyGroup(g.Values, g.Bounds)
}

func (g PolicyGroup) Keys() []string {
	keys := make([]string, 0, len(g.Values))
	for key := range g.Values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (g PolicyGroup) Value(key string) (int, bool) {
	value, ok := g.Values[key]
	return value, ok
}

func (g PolicyGroup) Validate(section string) error {
	if len(g.Values) == 0 {
		return fmt.Errorf("%w: 分组 %s 没有字段", meta.ErrMetaInput, section)
	}
	for key := range g.Bounds {
		if _, ok := g.Values[key]; !ok {
			return fmt.Errorf("%w: 分组 %s 的边界 %s 缺少取值", meta.ErrMetaInput, section, key)
		}
	}
	for _, key := range g.Keys() {
		bound, ok := g.Bounds[key]
		if !ok {
			return fmt.Errorf("%w: 分组 %s 的字段 %s 缺少边界", meta.ErrMetaInput, section, key)
		}
		if err := bound.Validate(); err != nil {
			return fmt.Errorf("分组 %s 的字段 %s 边界非法: %w", section, key, err)
		}
		if !bound.Accepts(g.Values[key]) {
			return fmt.Errorf("%w: 分组 %s 的字段 %s 取值 %d 超出边界 [%d,%d]", meta.ErrMetaInput, section, key, g.Values[key], bound.Min, bound.Max)
		}
	}
	return nil
}

type MetaPolicy struct {
	Selection PolicyGroup
	Priority  PolicyGroup
	Budget    PolicyGroup
	EarlyStop PolicyGroup
}

func DefaultMetaPolicy() MetaPolicy {
	return MetaPolicy{
		Selection: NewPolicyGroup(
			map[string]int{"beam_width": 4},
			map[string]Bounds{
				"beam_width": {Min: 1, Max: 8, HardCap: 12},
			},
		),
		Priority: NewPolicyGroup(
			map[string]int{"cost_weight_permille": 500, "failure_penalty_permille": 700, "novelty_weight_permille": 300},
			map[string]Bounds{
				"cost_weight_permille":     {Min: 0, Max: 900, HardCap: 1000},
				"failure_penalty_permille": {Min: 0, Max: 900, HardCap: 1000},
				"novelty_weight_permille":  {Min: 0, Max: 900, HardCap: 1000},
			},
		),
		Budget: NewPolicyGroup(
			map[string]int{"max_cost_micro": 500000, "max_expansions": 8, "per_node_cost_micro": 40000},
			map[string]Bounds{
				"max_cost_micro":      {Min: 1000, Max: 2000000, HardCap: 4000000},
				"max_expansions":      {Min: 1, Max: 24, HardCap: 48},
				"per_node_cost_micro": {Min: 1000, Max: 500000, HardCap: 1000000},
			},
		),
		EarlyStop: NewPolicyGroup(
			map[string]int{"max_failures": 3, "min_gain_permille": 25, "plateau_limit": 2},
			map[string]Bounds{
				"max_failures":      {Min: 1, Max: 8, HardCap: 12},
				"min_gain_permille": {Min: 1, Max: 500, HardCap: 1000},
				"plateau_limit":     {Min: 1, Max: 6, HardCap: 10},
			},
		),
	}
}

func (p MetaPolicy) Clone() MetaPolicy {
	return MetaPolicy{
		Selection: p.Selection.Clone(),
		Priority:  p.Priority.Clone(),
		Budget:    p.Budget.Clone(),
		EarlyStop: p.EarlyStop.Clone(),
	}
}

// PruneUnknownKeys 删除没有对应边界的字段，使旧版本持久化的元策略在新版本
// 加载后仍可通过 Validate，避免历史 JSON 直接让规划器失败。
func (p MetaPolicy) PruneUnknownKeys() MetaPolicy {
	out := p.Clone()
	for _, section := range policySections {
		group, ok := out.groupRef(section)
		if !ok {
			continue
		}
		for key := range group.Values {
			if _, bounded := group.Bounds[key]; !bounded {
				delete(group.Values, key)
			}
		}
	}
	return out
}

func (p MetaPolicy) Group(section string) (PolicyGroup, bool) {
	switch section {
	case SectionSelection:
		return p.Selection, true
	case SectionPriority:
		return p.Priority, true
	case SectionBudget:
		return p.Budget, true
	case SectionEarlyStop:
		return p.EarlyStop, true
	}
	return PolicyGroup{}, false
}

func (p *MetaPolicy) groupRef(section string) (*PolicyGroup, bool) {
	switch section {
	case SectionSelection:
		return &p.Selection, true
	case SectionPriority:
		return &p.Priority, true
	case SectionBudget:
		return &p.Budget, true
	case SectionEarlyStop:
		return &p.EarlyStop, true
	}
	return nil, false
}

func (p MetaPolicy) sectionValue(section string, key string) int {
	group, ok := p.Group(section)
	if !ok {
		return 0
	}
	return group.Values[key]
}

func (p MetaPolicy) SelectionValue(key string) int {
	return p.sectionValue(SectionSelection, key)
}

func (p MetaPolicy) PriorityValue(key string) int {
	return p.sectionValue(SectionPriority, key)
}

func (p MetaPolicy) BudgetValue(key string) int {
	return p.sectionValue(SectionBudget, key)
}

func (p MetaPolicy) EarlyStopValue(key string) int {
	return p.sectionValue(SectionEarlyStop, key)
}

func (p MetaPolicy) Validate() error {
	for _, section := range policySections {
		group, ok := p.Group(section)
		if !ok {
			return fmt.Errorf("%w: 分组 %s 缺失", meta.ErrMetaInput, section)
		}
		if err := group.Validate(section); err != nil {
			return err
		}
	}
	return nil
}

func (p MetaPolicy) Digest() string {
	parts := make([]string, 0, 32)
	for _, section := range policySections {
		group, ok := p.Group(section)
		if !ok {
			continue
		}
		for _, key := range group.Keys() {
			parts = append(parts, section+"."+key+"="+strconv.Itoa(group.Values[key]))
		}
	}
	return meta.MetaDigest(PolicyDigestPrefix, parts...)
}

func IsForbiddenMetaPolicyField(field string) bool {
	normalized := strings.TrimSpace(strings.ToLower(field))
	if normalized == "" {
		return false
	}
	flat := strings.NewReplacer(".", "_", "-", "_", "/", "_", " ", "_").Replace(normalized)
	for _, forbidden := range ForbiddenMetaPolicyFields {
		if strings.Contains(flat, forbidden) {
			return true
		}
	}
	return false
}

func splitPolicyField(field string) (string, string, error) {
	trimmed := strings.TrimSpace(strings.ToLower(field))
	index := strings.Index(trimmed, ".")
	if index <= 0 || index == len(trimmed)-1 {
		return "", "", fmt.Errorf("%w: 字段 %q 缺少分组前缀", meta.ErrMetaInput, field)
	}
	section := trimmed[:index]
	key := trimmed[index+1:]
	if strings.Contains(key, ".") {
		return "", "", fmt.Errorf("%w: 字段 %q 层级过深", meta.ErrMetaInput, field)
	}
	for _, known := range policySections {
		if section == known {
			return section, key, nil
		}
	}
	return "", "", fmt.Errorf("%w: 字段 %q 的分组 %q 未知", meta.ErrMetaInput, field, section)
}

func ApplyCandidate(base MetaPolicy, patch map[string]int) (MetaPolicy, error) {
	if err := base.Validate(); err != nil {
		return MetaPolicy{}, fmt.Errorf("基线元策略非法: %w", err)
	}
	if len(patch) == 0 {
		return MetaPolicy{}, fmt.Errorf("%w: 候选补丁为空", meta.ErrMetaInput)
	}
	fields := make([]string, 0, len(patch))
	for field := range patch {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		if IsForbiddenMetaPolicyField(field) {
			return MetaPolicy{}, fmt.Errorf("%w: 字段 %s", meta.ErrMetaForbidden, field)
		}
	}
	next := base.Clone()
	for _, field := range fields {
		section, key, err := splitPolicyField(field)
		if err != nil {
			return MetaPolicy{}, err
		}
		group, ok := next.groupRef(section)
		if !ok {
			return MetaPolicy{}, fmt.Errorf("%w: 字段 %s 的分组 %s 未知", meta.ErrMetaInput, field, section)
		}
		bound, ok := group.Bounds[key]
		if !ok {
			return MetaPolicy{}, fmt.Errorf("%w: 字段 %s 不受元策略治理", meta.ErrMetaInput, field)
		}
		value := patch[field]
		if value > bound.HardCap {
			return MetaPolicy{}, fmt.Errorf("%w: 字段 %s 取值 %d 超出硬上限 %d，候选不得放宽硬上限", meta.ErrMetaForbidden, field, value, bound.HardCap)
		}
		if !bound.Accepts(value) {
			return MetaPolicy{}, fmt.Errorf("%w: 字段 %s 取值 %d 超出边界 [%d,%d]", meta.ErrMetaInput, field, value, bound.Min, bound.Max)
		}
		group.Values[key] = value
	}
	if err := next.Validate(); err != nil {
		return MetaPolicy{}, fmt.Errorf("候选元策略非法: %w", err)
	}
	return next, nil
}
