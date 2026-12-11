package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/interaction"
	promptir "github.com/u-ai/backend/internal/prompt"
)

// rsiPromptAssemblyProbe 是真实 ownedPromptContext 生产组装入口的最小接口。
// chat.service 通过 AssembleOwnedPrompt 满足它；测试可注入等价闭包。
type rsiPromptAssemblyProbe interface {
	AssembleOwnedPrompt(ctx context.Context, inference business.Inference, knowledgeContext ...string) ([]map[string]interface{}, *promptir.PromptTrace, error)
}

// rsiPromptAssemblyConsumer 通过一次真实 prompt 组装调用消费 active
// context.prompt 策略，并只以该次调用的 StrategyVersion 回执作为生效证据。
type rsiPromptAssemblyConsumer struct {
	probe rsiPromptAssemblyProbe
}

func (c rsiPromptAssemblyConsumer) ConsumeStrategy(ctx context.Context, targetID, spaceID string) (RSIStrategyConsumptionEvidence, error) {
	if c.probe == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: prompt assembly consumer unavailable: probe missing")
	}
	inference := promptAssemblyProbeInference(spaceID)
	_, trace, err := c.probe.AssembleOwnedPrompt(ctx, inference)
	if err != nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: live prompt assembly call: %w", err)
	}
	if trace == nil || strings.TrimSpace(trace.StrategyTarget) != strings.TrimSpace(targetID) {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: target=%s is not the active prompt assembly strategy", ErrRSIStrategyNotConsumed, targetID)
	}
	version := strings.TrimSpace(trace.StrategyVersion)
	if version == "" {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: prompt assembly returned no strategy version receipt", ErrRSIStrategyNotConsumed)
	}
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     interaction.PromptAssemblyConsumerKey,
		ConsumedVersion: version,
		Result:          fmt.Sprintf("budgetMaxTokens=%d trimRecords=%d", trace.BudgetMaxTokens, len(trace.TrimRecords)),
		Receipt:         fmt.Sprintf("verified:business:%s:%s:prompt-trace-strategy-version=%s", targetID, version, version),
	}, nil
}

// promptAssemblyProbeInference 构造最小合法 Inference：作用域与快照归属一致，
// 角色档案可解析，保证探针走的是与生产完全相同的 ValidateSnapshot 前置链。
func promptAssemblyProbeInference(spaceID string) business.Inference {
	scope := coordination.ExecutionScope{
		SpaceID:         strings.TrimSpace(spaceID),
		RoleID:          "rsi-prompt-assembly",
		RoleRevision:    1,
		ResourceOwnerID: "rsi-prompt-assembly",
		RoleOwnerID:     "rsi-prompt-assembly",
		RequestID:       "rsi-prompt-assembly-probe",
	}
	profile, _ := json.Marshal(map[string]string{"characterId": scope.RoleID, "name": "rsi-prompt-assembly"})
	snapshot := coordination.DataSnapshot{
		OwnerID: scope.ResourceOwnerID,
		Role:    coordination.Role{ID: scope.RoleID, Revision: scope.RoleRevision, Profile: profile},
	}
	return business.Inference{
		Scope:          scope,
		Snapshot:       snapshot,
		ConversationID: "rsi-prompt-assembly",
		Message:        rsiPromptAssemblyConsumptionProbeMessage,
	}
}

const rsiPromptAssemblyConsumptionProbeMessage = "rsi application verify: consume active prompt assembly strategy"

// rsiStrategyConsumerVerifier 把「真实消费者是否注册」交给 orchestrator 判定。
// 检索类目标保持既有兼容语义；专属目标必须有显式注册的真实消费者。
type rsiStrategyConsumerVerifier struct{ o *rsiOrchestrator }

func (v rsiStrategyConsumerVerifier) HasVerifiedStrategyConsumer(target string) bool {
	target = strings.TrimSpace(target)
	if v.o == nil {
		return false
	}
	if schema, ok := interaction.LookupStrategyTargetSchema(target); ok && schema.Kind == interaction.StrategySchemaKindRetrieval {
		return true
	}
	return v.o.hasExplicitStrategyConsumer(target)
}

func (o *rsiOrchestrator) hasExplicitStrategyConsumer(target string) bool {
	if o == nil {
		return false
	}
	snapshot, _ := o.verifiedStrategyConsumers.Load().(map[string]struct{})
	_, ok := snapshot[strings.TrimSpace(target)]
	return ok
}

// activeStrategyBindingLocked 返回目标当前真实生效的版本与快照摘要，
// 兼容通用检索策略与专属（dedicated）策略两类存储。调用方持有 o.mu。
func (o *rsiOrchestrator) activeStrategyBindingLocked(targetID string) (string, string, bool) {
	if o == nil || o.strategyLoader == nil {
		return "", "", false
	}
	if cfg, ok := o.strategyLoader.Active(targetID); ok {
		return cfg.Version, cfg.SnapshotHash, true
	}
	if cfg, ok := o.strategyLoader.ActiveDedicated(targetID); ok {
		return cfg.Version, cfg.SnapshotHash, true
	}
	return "", "", false
}

// refreshStrategyConsumerVerification 在真实消费者装配完成后重核专属策略：
// 重启对账发生在消费者注册之前，会把「消费者尚未注册」记成待核实漂移；这里
// 仅收敛这类可重新证明的条目，其它漂移原样保留。
func (o *rsiOrchestrator) refreshStrategyConsumerVerification() {
	if o == nil || o.strategyLoader == nil {
		return
	}
	o.mu.Lock()
	loader := o.strategyLoader
	targets := make([]string, 0, len(o.recoveryDrifts))
	seen := make(map[string]struct{}, len(o.recoveryDrifts))
	for _, drift := range o.recoveryDrifts {
		if drift.Outcome != RSIRecoveryOutcomeUnverified ||
			!strings.Contains(drift.Reason, "strategy consumer re-check after restart failed") {
			continue
		}
		if _, dup := seen[drift.TargetID]; dup {
			continue
		}
		seen[drift.TargetID] = struct{}{}
		targets = append(targets, drift.TargetID)
	}
	o.mu.Unlock()

	resolved := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if err := loader.VerifyConsumer(target); err == nil {
			resolved[target] = struct{}{}
		}
	}
	if len(resolved) == 0 {
		return
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	kept := o.recoveryDrifts[:0]
	for _, drift := range o.recoveryDrifts {
		if _, ok := resolved[drift.TargetID]; ok {
			continue
		}
		kept = append(kept, drift)
	}
	o.recoveryDrifts = kept
}

// SetStrategyConsumerVerifier 注入或清除 loader 的消费者探针；清除后恢复
// 未注入时「检索放行、专属 fail-closed」的兼容行为。
func (o *rsiOrchestrator) SetStrategyConsumerVerifier(verifier interaction.StrategyConsumerVerifier) {
	if o == nil {
		return
	}
	o.mu.Lock()
	loader := o.strategyLoader
	if loader == nil {
		loader = interaction.NewStrategyCandidateLoader()
		o.strategyLoader = loader
	}
	o.mu.Unlock()
	loader.SetConsumerVerifier(verifier)
}
