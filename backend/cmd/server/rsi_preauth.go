package main

import (
	"errors"
	"fmt"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
	"sort"
	"strings"
	"time"
)

const (
	// rsiTrustedEvolutionSigner 是内核确认权威签发自动晋升决策时使用的可信主体。
	// 它不是候选主体，候选永远不能成为签发者。
	rsiTrustedEvolutionSigner = "amitia.rsi.trusted-evolution"
	// rsiPromotionScopeKey 是进化周期写操作使用的授权 scope 键。
	rsiPromotionScopeKey = "strategy"
)

// rsiHighRiskMarkers 命中任意一个即把晋升判为高风险，必须走人工审批。
// 注意不使用裸 "core"（会误伤 score），只匹配带分隔符或明确语义的标记。
var rsiHighRiskMarkers = []string{
	"sensitive",
	"credential",
	"secret",
	"private_key",
	"private-key",
	"privkey",
	"irreversible",
	"permission",
	"core.update",
	"core_change",
	"core-change",
	"core/",
	"/core",
	"core:",
	"core.",
	"core_",
	"data.export",
	"data_export",
	"export_data",
	"bulk.delete",
	"hard_delete",
	"destructive",
	"delete.all",
}

type rsiPromotionRisk struct {
	Level   string
	Reasons []string
}

func preAuthorizationSliceLocked(items map[string]interaction.PreAuthorization) []interaction.PreAuthorization {
	if len(items) == 0 {
		return nil
	}
	out := make([]interaction.PreAuthorization, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func scanRSIHighRiskMarkers(field, value string, reasons *[]string) {
	lower := strings.ToLower(value)
	for _, marker := range rsiHighRiskMarkers {
		if strings.Contains(lower, marker) {
			*reasons = append(*reasons, fmt.Sprintf("%s 命中高风险标记 %q", field, marker))
			return
		}
	}
}

// classifyRSIPromotionRisk 只基于客观信号判断低/高风险：目标类别、目标是否已知、
// 副作用可逆性，以及 payload/副作用文本中的敏感、权限与 Core 变更标记。
func classifyRSIPromotionRisk(targetKind, targetID string, sideEffects []capability.RecordedSideEffect, payload map[string]string, knownTarget bool) rsiPromotionRisk {
	reasons := make([]string, 0)
	if !strings.EqualFold(strings.TrimSpace(targetKind), interaction.EvolutionTargetKindStrategy) {
		reasons = append(reasons, fmt.Sprintf("非策略类目标 %q 不属于低风险自动晋升", targetKind))
	}
	if !knownTarget {
		reasons = append(reasons, fmt.Sprintf("未知目标 %q 需要人工审批", targetID))
	}
	for _, effect := range sideEffects {
		if !effect.Reversible {
			reasons = append(reasons, fmt.Sprintf("存在不可逆副作用 type=%s target=%s", effect.Type, effect.Target))
		}
		scanRSIHighRiskMarkers("sideEffect.type", effect.Type, &reasons)
		scanRSIHighRiskMarkers("sideEffect.target", effect.Target, &reasons)
		scanRSIHighRiskMarkers("sideEffect.description", effect.Description, &reasons)
		for key, value := range effect.Metadata {
			scanRSIHighRiskMarkers("sideEffect.metadata.key", key, &reasons)
			scanRSIHighRiskMarkers("sideEffect.metadata.value", fmt.Sprint(value), &reasons)
		}
	}
	for key, value := range payload {
		scanRSIHighRiskMarkers("payload.key", key, &reasons)
		scanRSIHighRiskMarkers("payload.value", value, &reasons)
	}
	level := string(coreexec.PlanRiskLow)
	if len(reasons) > 0 {
		level = string(coreexec.PlanRiskHigh)
	}
	return rsiPromotionRisk{Level: level, Reasons: reasons}
}

// extractRequestedPromotionPermissions 从 payload 与副作用元数据中提取本次晋升
// 请求的权限集合，供预授权范围做子集校验。
func extractRequestedPromotionPermissions(req RSIEvolutionCycleRequest) []string {
	set := make(map[string]bool)
	add := func(raw string) {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == ' ' || r == ';' || r == '|'
		}) {
			cleaned := strings.ToLower(strings.TrimSpace(part))
			if cleaned != "" {
				set[cleaned] = true
			}
		}
	}
	for key, value := range req.Payload {
		lowerKey := strings.ToLower(strings.TrimSpace(key))
		if lowerKey == "permissions" || lowerKey == "permission" || strings.HasSuffix(lowerKey, ".permissions") {
			add(value)
		}
	}
	for _, effect := range req.SideEffects {
		for key, value := range effect.Metadata {
			lowerKey := strings.ToLower(strings.TrimSpace(key))
			if lowerKey == "permissions" || lowerKey == "permission" || strings.HasSuffix(lowerKey, ".permissions") {
				add(fmt.Sprint(value))
			}
		}
	}
	out := make([]string, 0, len(set))
	for item := range set {
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

// isKnownEvolutionTargetLocked 判断目标是否已有可验证的绑定记录。通配预授权下，
// 未知目标一律视为高风险，避免预授权被用来打开全新能力面。
func (o *rsiOrchestrator) isKnownEvolutionTargetLocked(targetID string) bool {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return false
	}
	if _, ok := o.championTable.Lookup(targetID); ok {
		return true
	}
	if _, ok := baselineChampionForTarget(targetID); ok {
		return true
	}
	if _, ok := o.pluginActiveBindings[targetID]; ok {
		return true
	}
	return false
}

// resolvePreAuthorizedEvolution 在低风险且存在有效预授权时返回该预授权。
// 返回的 denial 文本始终非空（命中时为空），用于写入周期记录与审计。
func (o *rsiOrchestrator) resolvePreAuthorizedEvolution(spaceID, targetKind, targetID string, req RSIEvolutionCycleRequest, cost int, now time.Time) (interaction.PreAuthorization, string, error) {
	if o == nil {
		return interaction.PreAuthorization{}, "编排器不可用", errors.New("rsi: orchestrator unavailable")
	}
	o.mu.Lock()
	knownTarget := o.isKnownEvolutionTargetLocked(targetID)
	candidates := make([]interaction.PreAuthorization, 0)
	for _, item := range o.preAuthorizations {
		if item.SpaceID == spaceID {
			candidates = append(candidates, item)
		}
	}
	o.mu.Unlock()
	// 显式 target 的预授权本身就是用户划定的目标范围，可用于新目标；通配预授权
	// 则要求目标已经存在可验证绑定，避免借预授权打开全新能力面。
	effectiveKnownTarget := knownTarget
	if !effectiveKnownTarget {
		for _, item := range candidates {
			if strings.EqualFold(item.Target, targetID) {
				effectiveKnownTarget = true
				break
			}
		}
	}
	risk := classifyRSIPromotionRisk(targetKind, targetID, req.SideEffects, req.Payload, effectiveKnownTarget)
	if risk.Level != string(coreexec.PlanRiskLow) {
		denial := strings.Join(risk.Reasons, "; ")
		return interaction.PreAuthorization{}, denial, fmt.Errorf("%w: %s", ErrRSIPreAuthHighRisk, denial)
	}
	permissions := extractRequestedPromotionPermissions(req)
	denials := make([]string, 0, len(candidates)+1)
	for _, item := range candidates {
		if err := item.Allows(targetKind, targetID, rsiPromotionScopeKey, permissions, cost, now); err != nil {
			denials = append(denials, fmt.Sprintf("%s: %v", item.ID, err))
			continue
		}
		return item, "", nil
	}
	if len(denials) == 0 {
		denials = append(denials, "无匹配的预授权")
	}
	denial := strings.Join(denials, "; ")
	return interaction.PreAuthorization{}, denial, fmt.Errorf("%w: %s", ErrRSIPreAuthUnavailable, denial)
}

func rsiPreAuthorizedPromotionPlan(cycleID, targetKind, targetID, preAuthID string) coreexec.CallPlan {
	return coreexec.CallPlan{
		PlanID: "plan-" + cycleID,
		Calls: []coreexec.PlannedCall{
			{
				CallID:       "call-promote-preauthorized",
				Tool:         "system.evolution.promote_preauthorized",
				Risk:         coreexec.PlanRiskLow,
				Args:         map[string]interface{}{"targetKind": targetKind, "targetId": targetID, "preAuthId": preAuthID},
				RequiredArgs: []string{"targetKind", "targetId", "preAuthId"},
				Permitted:    true,
			},
		},
	}
}
