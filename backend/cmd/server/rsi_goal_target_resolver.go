package main

import (
	"context"
	"strings"

	"github.com/u-ai/backend/internal/interaction"
)

const (
	RSIGoalTargetContractStrategy = "strategy-v1"
	RSIGoalTargetContractSkill    = "skill-v1"
	RSIGoalTargetContractPlugin   = "plugin-v1"

	RSIResolutionReasonEmptyObjective = "empty_objective"
	RSIResolutionReasonUnresolved     = "unresolved_target"
	RSIResolutionReasonCapabilityMiss = "capability_research_miss"

	RSIEvolutionTargetMemoryRanker = "memory.ranker"
	RSIEvolutionTargetCoding       = "coding"
	RSIEvolutionTargetNewAbility   = "new-capability"
)

// RSIGoalCatalogSource 是实时能力目录源：按 scope 返回当前已安装且可用的能力条目。
type RSIGoalCatalogSource func(ctx context.Context, scope string) []RSIGoalCapabilityCatalogEntry

type RSIGoalTargetResolution struct {
	Resolved   bool
	TargetKind string
	TargetID   string
	Scope      string
	Contract   string
	Existing   bool
	Reason     string
}

type RSIGoalCapabilityCatalogEntry struct {
	Kind     string
	ID       string
	Keywords []string
	Contract string
	// Existing 标记条目来自真实运行态目录（已安装且可用）；
	// R03-01 命中这类条目时不创建研究目标，直接复用。
	Existing bool
}

type RSIGoalTargetResolver struct {
	catalog []RSIGoalCapabilityCatalogEntry
	source  RSIGoalCatalogSource
}

func NewRSIGoalTargetResolver(catalog []RSIGoalCapabilityCatalogEntry) *RSIGoalTargetResolver {
	return &RSIGoalTargetResolver{catalog: append([]RSIGoalCapabilityCatalogEntry(nil), catalog...)}
}

// NewRSIGoalTargetResolverFromSource 构造带实时目录源的 resolver；静态目录优先于实时源。
func NewRSIGoalTargetResolverFromSource(source RSIGoalCatalogSource) *RSIGoalTargetResolver {
	return &RSIGoalTargetResolver{source: source}
}

// SetCatalogSource 注入或替换实时目录源。
func (r *RSIGoalTargetResolver) SetCatalogSource(source RSIGoalCatalogSource) {
	if r == nil {
		return
	}
	r.source = source
}

// Resolve 保持既有纯文本解析口径，内部走 ResolveContext。
func (r *RSIGoalTargetResolver) Resolve(objective, scope string) RSIGoalTargetResolution {
	return r.ResolveContext(context.Background(), objective, scope)
}

func (r *RSIGoalTargetResolver) ResolveContext(ctx context.Context, objective, scope string) RSIGoalTargetResolution {
	objective = strings.TrimSpace(objective)
	scope = strings.TrimSpace(scope)
	if objective == "" {
		return RSIGoalTargetResolution{Scope: scope, Reason: RSIResolutionReasonEmptyObjective}
	}
	catalog := r.catalog
	if r.source != nil {
		catalog = append(append([]RSIGoalCapabilityCatalogEntry(nil), r.catalog...), r.source(ctx, scope)...)
	}
	lowered := strings.ToLower(objective)
	for _, entry := range catalog {
		kind := strings.ToLower(strings.TrimSpace(entry.Kind))
		id := strings.TrimSpace(entry.ID)
		if id == "" || !interaction.EvolvableTargetKindKnown(kind) {
			continue
		}
		for _, keyword := range entry.Keywords {
			keyword = strings.ToLower(strings.TrimSpace(keyword))
			if keyword == "" || !strings.Contains(lowered, keyword) {
				continue
			}
			contract := strings.TrimSpace(entry.Contract)
			if contract == "" {
				contract = goalTargetContract(kind)
			}
			return RSIGoalTargetResolution{Resolved: true, TargetKind: kind, TargetID: id, Scope: scope, Contract: contract, Existing: entry.Existing}
		}
	}
	if kind, id, contract, ok := matchBuiltinGoalTarget(lowered); ok {
		return RSIGoalTargetResolution{Resolved: true, TargetKind: kind, TargetID: id, Scope: scope, Contract: contract}
	}
	return RSIGoalTargetResolution{Scope: scope, Reason: RSIResolutionReasonUnresolved}
}

func goalTargetContract(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case interaction.EvolutionTargetKindSkill:
		return RSIGoalTargetContractSkill
	case interaction.EvolutionTargetKindPlugin:
		return RSIGoalTargetContractPlugin
	default:
		return RSIGoalTargetContractStrategy
	}
}

func matchBuiltinGoalTarget(lowered string) (string, string, string, bool) {
	switch {
	case rsiContainsAny(lowered, "优化记忆", "改进记忆", "提升记忆", "改善记忆", "增强记忆", "记忆"):
		return interaction.EvolutionTargetKindStrategy, RSIEvolutionTargetMemoryRanker, RSIGoalTargetContractStrategy, true
	case rsiContainsAny(lowered, "工具选择", "选择工具", "工具排序", "检索排序", "tool selection", "tool ranking"):
		return interaction.EvolutionTargetKindStrategy, interaction.ToolRankingStrategyTarget, RSIGoalTargetContractStrategy, true
	case rsiContainsAny(lowered, "编程", "写代码", "代码能力", "coding", "programming"):
		return interaction.EvolutionTargetKindSkill, RSIEvolutionTargetCoding, RSIGoalTargetContractSkill, true
	case rsiContainsAny(lowered, "创造新能力", "创造能力", "创建新能力", "新建能力", "新能力"):
		return interaction.EvolutionTargetKindPlugin, RSIEvolutionTargetNewAbility, RSIGoalTargetContractPlugin, true
	}
	return "", "", "", false
}

func rsiContainsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
