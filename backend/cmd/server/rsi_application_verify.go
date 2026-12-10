package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
	coreknowledge "github.com/u-ai/backend/internal/knowledge"
)

type RSIApplicationVerification struct {
	CandidateID     string
	TargetKind      string
	ChampionVersion string
	ChampionDigest  string
	CandidateDigest string
	ChampionMatches bool
	Skill           *RSISkillVerificationEvidence
	Strategy        *RSIStrategyConsumptionEvidence
	Verified        bool
	Reason          string
}

// RSISkillVerificationEvidence 是 Skill 生效核验的真实凭据，与
// RSISkillBindingState 中的持久字段一一对应。
type RSISkillVerificationEvidence struct {
	PackageVersion  string `json:"packageVersion,omitempty"`
	Enabled         bool   `json:"enabled"`
	Scope           string `json:"scope,omitempty"`
	ExecutionID     string `json:"executionId,omitempty"`
	ExecutionStatus string `json:"executionStatus,omitempty"`
	ResourcePath    string `json:"resourcePath,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
	VerifiedAt      string `json:"verifiedAt,omitempty"`
}

// RSIStrategyConsumptionEvidence 是一次真实业务调用消费策略后的三要素回执：
// 被消费的版本、实际调用结果与可核查 receipt。只有真实业务入口返回该版本时
// 才能作为生效证据，读取配置或 active version 不构成消费证明。
type RSIStrategyConsumptionEvidence struct {
	Target          string `json:"target"`
	ConsumerKey     string `json:"consumerKey"`
	ConsumedVersion string `json:"consumedVersion"`
	Result          string `json:"result,omitempty"`
	Receipt         string `json:"receipt,omitempty"`
}

// RSIStrategyBusinessConsumer 是策略目标的真实业务消费探针。
// ConsumeStrategy 必须发起一次真实业务调用，并只以该次调用的回执作为证据。
type RSIStrategyBusinessConsumer interface {
	ConsumeStrategy(ctx context.Context, targetID, spaceID string) (RSIStrategyConsumptionEvidence, error)
}

// ErrRSIStrategyNotConsumed 表示绑定/配置存在，但真实业务调用没有消费该版本，
// 或消费了旧版本。调用方必须据此判定未生效，不得显示 verified。
var ErrRSIStrategyNotConsumed = errors.New("rsi: promoted strategy is not consumed by live business")

const (
	rsiRankingConsumptionProbeQuery   = "rsi application verify: consume active ranking policy"
	rsiKnowledgeConsumptionProbeQuery = "rsi application verify: consume active knowledge strategy"
)

func skillVerificationEvidenceFromState(state RSISkillBindingState) RSISkillVerificationEvidence {
	return RSISkillVerificationEvidence{
		PackageVersion:  state.PackageVersion,
		Enabled:         state.Enabled,
		Scope:           state.Scope,
		ExecutionID:     state.ExecutionID,
		ExecutionStatus: state.ExecutionStatus,
		ResourcePath:    state.ResourcePath,
		ResourceVersion: state.ResourceVersion,
		VerifiedAt:      state.VerifiedAt,
	}
}

func (v RSIApplicationVerification) withReason(reason string) RSIApplicationVerification {
	v.Verified = false
	v.Reason = reason
	return v
}

// rsiKnowledgeSearchProbe 是知识检索消费者的最小接口；knowledge.Service 与
// RetrievalRuntime 均满足该接口，生产由 orchestrator 的 knowledgeSvc 断言得到，
// 测试可直接注入真实 RetrievalRuntime。
type rsiKnowledgeSearchProbe interface {
	Search(ctx context.Context, tenantID string, req coreknowledge.SearchRequest) (coreknowledge.SearchResponse, error)
}

// rsiToolRankingConsumer 通过 ToolFacade.ModelToolsForTask 的普通 selector
// 链路核实 active RankingPolicy 是否被真实调用，而不是人工 probe rank。
type rsiToolRankingConsumer struct{ o *rsiOrchestrator }

func (c rsiToolRankingConsumer) ConsumeStrategy(ctx context.Context, targetID, spaceID string) (RSIStrategyConsumptionEvidence, error) {
	o := c.o
	if o == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: tool ranking consumer unavailable: orchestrator missing")
	}
	if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: tool ranking consumer unavailable: kernel tool facade missing")
	}
	policy := o.kernelContainer.ToolFacade.RankingPolicy()
	if policy == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: tool ranking consumer unavailable: ranking policy missing")
	}
	before := policy.Snapshot()
	beforeRankings := policy.Rankings()
	tools, err := o.kernelContainer.ToolFacade.ModelToolsForTask(ctx, extensionkernel.InvocationScope{SpaceID: spaceID}, rsiRankingConsumptionProbeQuery, 0, 1)
	if err != nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: ordinary selector call for tool ranking: %w", err)
	}
	after := policy.Snapshot()
	invocations := policy.Rankings() - beforeRankings
	if invocations <= 0 {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: ordinary selector did not invoke the active ranking policy", ErrRSIStrategyNotConsumed)
	}
	if after.Version != before.Version {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: ranking policy changed during verification: before=%q after=%q", ErrRSIStrategyNotConsumed, before.Version, after.Version)
	}
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     "capability.tool_ranking",
		ConsumedVersion: after.Version,
		Result:          fmt.Sprintf("selectorInvocations=%d selectedTools=%d", invocations, len(tools)),
		Receipt:         fmt.Sprintf("verified:business:%s:%s:selector-invocations=%d:selected-tools=%d", targetID, after.Version, invocations, len(tools)),
	}, nil
}

// rsiKnowledgeSearchConsumer 通过 knowledge.search 的真实 Search 调用核对
// TraceStrategyVersion；策略已保存但检索未消费、或被其他目标顶替时回执为空。
type rsiKnowledgeSearchConsumer struct{ o *rsiOrchestrator }

func (c rsiKnowledgeSearchConsumer) ConsumeStrategy(ctx context.Context, targetID, spaceID string) (RSIStrategyConsumptionEvidence, error) {
	o := c.o
	if o == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: knowledge search consumer unavailable: orchestrator missing")
	}
	probe := o.knowledgeStrategyProbe()
	if probe == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: knowledge search consumer unavailable: no live search service")
	}
	if o.strategyLoader == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: knowledge search consumer unavailable: strategy loader missing")
	}
	snapshot, ok := o.strategyLoader.ActiveKnowledgeSearchStrategy(ctx)
	if !ok || strings.TrimSpace(snapshot.Target) != strings.TrimSpace(targetID) {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: target=%s is not the active knowledge search strategy", ErrRSIStrategyNotConsumed, targetID)
	}
	resp, err := probe.Search(ctx, spaceID, coreknowledge.SearchRequest{
		Query:     rsiKnowledgeConsumptionProbeQuery,
		Limit:     1,
		SkipTrace: true,
	})
	if err != nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: live knowledge search call: %w", err)
	}
	if strings.TrimSpace(resp.TraceStrategyVersion) == "" {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: knowledge search returned no strategy version receipt", ErrRSIStrategyNotConsumed)
	}
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     coreknowledge.KnowledgeSearchConsumerKey,
		ConsumedVersion: resp.TraceStrategyVersion,
		Result:          fmt.Sprintf("evidence=%d", len(resp.Evidence)),
		Receipt:         fmt.Sprintf("verified:business:%s:%s:search-trace-strategy-version=%s", targetID, resp.TraceStrategyVersion, resp.TraceStrategyVersion),
	}, nil
}

func (o *rsiOrchestrator) knowledgeStrategyProbe() rsiKnowledgeSearchProbe {
	if o == nil {
		return nil
	}
	if o.strategySearch != nil {
		return o.strategySearch
	}
	if o.knowledgeSvc == nil {
		return nil
	}
	probe, _ := o.knowledgeSvc.(rsiKnowledgeSearchProbe)
	return probe
}

func (o *rsiOrchestrator) knowledgeConsumesTarget(ctx context.Context, targetID string) bool {
	if o == nil || o.strategyLoader == nil {
		return false
	}
	snapshot, ok := o.strategyLoader.ActiveKnowledgeSearchStrategy(ctx)
	return ok && strings.TrimSpace(snapshot.Target) == strings.TrimSpace(targetID)
}

// strategyBusinessConsumer 按优先级解析目标的真实业务消费者：显式注册的探针
// （生产接线或测试注入）优先，其次是已接线的 tools.ranking 与 knowledge.search
// 内建适配器；没有真实消费者的目标返回 nil，验证必须失败而不得显示 verified。
func (o *rsiOrchestrator) strategyBusinessConsumer(ctx context.Context, targetID string) RSIStrategyBusinessConsumer {
	if o == nil {
		return nil
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return nil
	}
	o.mu.Lock()
	consumer := o.strategyConsumers[targetID]
	o.mu.Unlock()
	if consumer != nil {
		return consumer
	}
	if targetID == interaction.ToolRankingStrategyTarget {
		return rsiToolRankingConsumer{o: o}
	}
	if o.knowledgeStrategyProbe() != nil && o.knowledgeConsumesTarget(ctx, targetID) {
		return rsiKnowledgeSearchConsumer{o: o}
	}
	return nil
}

// verifyStrategyConsumption 执行一次真实业务消费并按预期版本核对回执。
// ErrRSIStrategyNotConsumed 表示业务未消费/消费旧版，属于未生效；其余错误表示
// 消费者基础设施不可用或调用失败，原样透传。
func (o *rsiOrchestrator) verifyStrategyConsumption(ctx context.Context, targetID, spaceID, expectedVersion string) (RSIStrategyConsumptionEvidence, error) {
	consumer := o.strategyBusinessConsumer(ctx, targetID)
	if consumer == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: target=%s has no verified business consumer", ErrRSIStrategyNotConsumed, targetID)
	}
	evidence, err := consumer.ConsumeStrategy(ctx, targetID, spaceID)
	if err != nil {
		return RSIStrategyConsumptionEvidence{}, err
	}
	if strings.TrimSpace(evidence.ConsumedVersion) != strings.TrimSpace(expectedVersion) {
		return evidence, fmt.Errorf("%w: target=%s consumer=%s consumed=%q want=%q", ErrRSIStrategyNotConsumed, targetID, evidence.ConsumerKey, evidence.ConsumedVersion, expectedVersion)
	}
	return evidence, nil
}

func (o *rsiOrchestrator) VerifyCampaignApplication(ctx context.Context, rec RSICampaignRecord) (RSIApplicationVerification, error) {
	if o == nil {
		return RSIApplicationVerification{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIApplicationVerification{}, err
	}
	result := RSIApplicationVerification{CandidateID: strings.TrimSpace(rec.LastCandidateID), TargetKind: rec.TargetKind}
	if result.CandidateID == "" {
		return result.withReason("missing promotion candidate evidence"), errors.New("rsi campaign: missing promotion candidate evidence")
	}
	cand, err := o.evolutionStore.Get(result.CandidateID)
	if err != nil {
		return result.withReason("promoted candidate unreadable"), fmt.Errorf("rsi campaign: load promoted candidate %s: %w", result.CandidateID, err)
	}
	if cand.TargetID != rec.TargetID || cand.TargetKind != rec.TargetKind || rec.GoalID != "" && cand.GoalID != rec.GoalID {
		return result.withReason("candidate ownership or target does not match campaign"), fmt.Errorf("rsi campaign: candidate %s does not match campaign goal or target", cand.ID)
	}
	if cand.State != interaction.EvolutionPromoted {
		return result.withReason(fmt.Sprintf("candidate state=%s not promoted", cand.State)), fmt.Errorf("rsi campaign: candidate %s state=%s not promoted", cand.ID, cand.State)
	}
	result.CandidateDigest = cand.SnapshotHash

	o.mu.Lock()
	champion, found := o.championTable.Lookup(rec.TargetID)
	o.mu.Unlock()
	result.ChampionDigest = champion.Digest
	result.ChampionVersion = champion.Version
	if !found || champion.Digest != cand.SnapshotHash {
		return result.withReason("live champion digest does not match promoted candidate"), nil
	}
	result.ChampionMatches = true

	switch strings.ToLower(strings.TrimSpace(cand.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		expectedVersion := strings.TrimSpace(champion.Version)
		if strings.TrimSpace(rec.TargetID) == interaction.ToolRankingStrategyTarget {
			expectedVersion = cand.ID + "@" + cand.TargetRevision
		} else if strings.TrimSpace(cand.TargetRevision) != "" && strings.TrimSpace(cand.TargetRevision) != expectedVersion {
			return result.withReason(fmt.Sprintf("candidate revision=%q does not match champion version=%q", cand.TargetRevision, expectedVersion)), nil
		}
		evidence, consumeErr := o.verifyStrategyConsumption(ctx, rec.TargetID, rec.SpaceID, expectedVersion)
		if consumeErr != nil {
			if errors.Is(consumeErr, ErrRSIStrategyNotConsumed) {
				return result.withReason(fmt.Sprintf("live strategy consumption: %v", consumeErr)), nil
			}
			return result.withReason("live strategy consumer unavailable"), fmt.Errorf("rsi campaign: verify live strategy consumption: %w", consumeErr)
		}
		result.Strategy = &evidence
	case interaction.EvolutionTargetKindPlugin:
		if o.kernelContainer == nil {
			return result.withReason("kernel container unavailable"), errors.New("rsi campaign: kernel container unavailable")
		}
		registry := o.kernelContainer.CapabilityProviders
		if registry == nil {
			return result.withReason("capability provider registry unavailable"), errors.New("rsi campaign: capability provider registry unavailable")
		}
		expectedRuntimeID := cand.ID
		o.mu.Lock()
		if binding, ok := o.pluginActiveBindings[rec.TargetID]; ok && strings.TrimSpace(binding.RuntimeInstanceID) != "" {
			expectedRuntimeID = binding.RuntimeInstanceID
		}
		o.mu.Unlock()
		instanceID := capability.ParseProviderInstanceID("rsi.promoted." + rec.TargetID + "@" + cand.SnapshotHash)
		inst, ok := registry.GetInstanceByID(instanceID)
		if !ok || string(inst.RuntimeInstanceID) != expectedRuntimeID {
			return result.withReason("promoted plugin provider instance missing or runtime mismatch"), nil
		}
		if inst.Health != capability.HealthReady && inst.Health != capability.HealthDegraded && inst.Health != capability.HealthUnhealthy && inst.Health != capability.HealthUnknown {
			return result.withReason(fmt.Sprintf("promoted plugin provider health is not an authoritative signal: %s", inst.Health)), nil
		}
	case interaction.EvolutionTargetKindSkill:
		state, applied, err := o.verifyPromotedSkillEffectiveness(ctx, rec.TargetID, cand)
		if err != nil {
			return result.withReason(fmt.Sprintf("skill effectiveness verification failed: %v", err)), err
		}
		if !applied {
			return result.withReason("promoted skill binding does not match candidate"), nil
		}
		evidence := skillVerificationEvidenceFromState(state)
		result.Skill = &evidence
	default:
		return result.withReason(fmt.Sprintf("unsupported target kind %q", cand.TargetKind)), nil
	}
	result.Verified = true
	return result, nil
}
