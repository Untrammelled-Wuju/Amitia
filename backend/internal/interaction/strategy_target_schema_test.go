package interaction

import (
	"errors"
	"strings"
	"testing"
)

type staticStrategyConsumerVerifier struct {
	verified map[string]bool
}

func (v staticStrategyConsumerVerifier) HasVerifiedStrategyConsumer(target string) bool {
	return v.verified[strings.TrimSpace(target)]
}

func TestR0304StrategyTargetRegistryCoverage(t *testing.T) {
	supported := SupportedStrategyTargets()
	if len(supported) < 7 {
		t.Fatalf("已登记策略目标过少: %v", supported)
	}
	want := []string{
		"core.strategy",
		"context.prompt",
		"memory.ranker",
		"orchestration.plan",
		"scheduler.policy",
		"semantic.ranking",
		ToolRankingStrategyTarget,
	}
	for _, target := range want {
		if !StrategyTargetSupported(target) {
			t.Fatalf("策略目标 %s 未登记", target)
		}
		schema, ok := LookupStrategyTargetSchema(target)
		if !ok || len(schema.Fields) == 0 || strings.TrimSpace(schema.Consumer.Key) == "" {
			t.Fatalf("策略目标 %s 契约不完整: %+v", target, schema)
		}
		if _, ok := StrategyTargetContractDocument(target); !ok {
			t.Fatalf("策略目标 %s 契约文档缺失", target)
		}
	}
}

func TestR0304ToolRankingKeepsDedicatedSchema(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	cand, err := NewEvolutionStrategyBuilder(ws).Build(
		EvolutionProposal{ID: "prop-ranking-r0304", Kind: EvolutionTargetKindStrategy, Target: ToolRankingStrategyTarget},
		CandidateSnapshot{Target: ToolRankingStrategyTarget, Revision: "r1", Payload: map[string]string{"kind": "strategy", "lexical": "1", "domain": "0.5", "usage": "0.2", "explicit": "0.1"}},
	)
	if err != nil {
		t.Fatalf("tool ranking build 失败: %v", err)
	}
	if cand.ContractVersion != ToolRankingContractVersion {
		t.Fatalf("契约版本=%s want=%s", cand.ContractVersion, ToolRankingContractVersion)
	}
	if err := ValidateCandidateArtifact(ws, cand); err != nil {
		t.Fatalf("tool ranking 产物校验失败: %v", err)
	}
	if _, err := LoadToolRankingCandidate(ws, cand); err != nil {
		t.Fatalf("tool ranking 加载失败: %v", err)
	}
	if _, err := LoadStrategyConfigFromWorkspace(ws, cand.ArtifactRef); err == nil || !strings.Contains(err.Error(), "专属契约") {
		t.Fatalf("tools.ranking 不得按通用检索 schema 加载: %v", err)
	}
}

func TestR0304ContextPromptBuildsDedicatedSchema(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	cand, err := NewEvolutionStrategyBuilder(ws).Build(
		EvolutionProposal{ID: "prop-context-r0304", Kind: EvolutionTargetKindStrategy, Target: "context.prompt"},
		CandidateSnapshot{Target: "context.prompt", Revision: "r1", Payload: map[string]string{"kind": "strategy", "maxTotalTokens": "4096", "defaultSensitivity": "safety", "trimmableByDefault": "true"}},
	)
	if err != nil {
		t.Fatalf("context.prompt build 失败: %v", err)
	}
	if cand.ContractVersion != "context-prompt-v1" {
		t.Fatalf("契约版本=%s", cand.ContractVersion)
	}
	if err := ValidateCandidateArtifact(ws, cand); err != nil {
		t.Fatalf("context.prompt 产物校验失败: %v", err)
	}
	cfg, err := LoadStrategyTargetConfigForCandidate(ws, cand)
	if err != nil {
		t.Fatalf("context.prompt 加载失败: %v", err)
	}
	if cfg.Fields["maxTotalTokens"] != "4096" || cfg.Fields["defaultSensitivity"] != "safety" || cfg.Fields["trimmableByDefault"] != "true" {
		t.Fatalf("context.prompt 字段回读异常: %+v", cfg.Fields)
	}
	if _, err := LoadStrategyConfigFromWorkspace(ws, cand.ArtifactRef); err == nil || !strings.Contains(err.Error(), "专属契约") {
		t.Fatalf("context.prompt 不得回落通用检索 schema: %v", err)
	}
}

func TestR0304SchedulerPolicyBuildsAndValidatesRange(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	cand, err := NewEvolutionStrategyBuilder(ws).Build(
		EvolutionProposal{ID: "prop-scheduler-r0304", Kind: EvolutionTargetKindStrategy, Target: "scheduler.policy"},
		CandidateSnapshot{Target: "scheduler.policy", Revision: "r1", Payload: map[string]string{"kind": "strategy", "warningThreshold": "0.6", "criticalThreshold": "0.8", "sheddingThreshold": "0.95", "windowSize": "20", "cooldownSeconds": "30"}},
	)
	if err != nil {
		t.Fatalf("scheduler.policy build 失败: %v", err)
	}
	if cand.ContractVersion != "scheduler-policy-v1" {
		t.Fatalf("契约版本=%s", cand.ContractVersion)
	}
	if err := ValidateCandidateArtifact(ws, cand); err != nil {
		t.Fatalf("scheduler.policy 产物校验失败: %v", err)
	}
	if _, err := LoadStrategyTargetConfigForCandidate(ws, cand); err != nil {
		t.Fatalf("scheduler.policy 加载失败: %v", err)
	}

	for _, tc := range []struct {
		name    string
		payload map[string]string
		want    string
	}{
		{"阈值逆序", map[string]string{"warningThreshold": "0.9", "criticalThreshold": "0.5", "sheddingThreshold": "0.95", "windowSize": "20", "cooldownSeconds": "30"}, "warning<=critical<=shedding"},
		{"范围越界", map[string]string{"warningThreshold": "-0.1", "criticalThreshold": "0.8", "sheddingThreshold": "0.95", "windowSize": "20", "cooldownSeconds": "30"}, "小于下限"},
		{"窗口非法", map[string]string{"warningThreshold": "0.6", "criticalThreshold": "0.8", "sheddingThreshold": "0.95", "windowSize": "0", "cooldownSeconds": "30"}, "小于下限"},
	} {
		_, err := NewEvolutionStrategyBuilder(ws).Build(
			EvolutionProposal{ID: "prop-scheduler-bad-" + tc.name, Kind: EvolutionTargetKindStrategy, Target: "scheduler.policy"},
			CandidateSnapshot{Target: "scheduler.policy", Revision: "r1", Payload: tc.payload},
		)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s 应被拒并含 %q: %v", tc.name, tc.want, err)
		}
	}
}

func TestR0304OrchestrationPlanBuildsDedicatedSchema(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	cand, err := NewEvolutionStrategyBuilder(ws).Build(
		EvolutionProposal{ID: "prop-orchestration-r0304", Kind: EvolutionTargetKindStrategy, Target: "orchestration.plan"},
		CandidateSnapshot{Target: "orchestration.plan", Revision: "r1", Payload: map[string]string{"kind": "strategy", "maxSteps": "12", "maxConcurrency": "4", "maxExecutionDurationMs": "60000"}},
	)
	if err != nil {
		t.Fatalf("orchestration.plan build 失败: %v", err)
	}
	if cand.ContractVersion != "orchestration-plan-v1" {
		t.Fatalf("契约版本=%s", cand.ContractVersion)
	}
	if err := ValidateCandidateArtifact(ws, cand); err != nil {
		t.Fatalf("orchestration.plan 产物校验失败: %v", err)
	}
	if _, err := LoadStrategyTargetConfigForCandidate(ws, cand); err != nil {
		t.Fatalf("orchestration.plan 加载失败: %v", err)
	}
}

func TestR0304UnknownTargetRejectedWithoutArtifact(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	cand, err := NewEvolutionStrategyBuilder(ws).Build(
		EvolutionProposal{ID: "prop-unknown-r0304", Kind: EvolutionTargetKindStrategy, Target: "future.strategy"},
		CandidateSnapshot{Target: "future.strategy", Revision: "r1", Payload: map[string]string{"kind": "strategy", "vectorWeight": "0.8", "keywordWeight": "0.1", "recencyWeight": "0.1", "topK": "2"}},
	)
	if !errors.Is(err, ErrEvolutionDomain) || !strings.Contains(err.Error(), "未登记专属 schema") {
		t.Fatalf("未知 target 必须显式拒绝: %v", err)
	}
	if cand.ID != "" {
		t.Fatalf("被拒候选不得返回 ID: %+v", cand)
	}
	if len(ws.Files()) != 0 {
		t.Fatalf("未知 target 不得留下产物: %v", ws.Files())
	}
}

func TestR0304InvalidFieldsRejectedPerSchema(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	for _, tc := range []struct {
		name    string
		target  string
		payload map[string]string
		want    string
	}{
		{"上下文策略混入检索字段", "context.prompt", map[string]string{"maxTotalTokens": "4096", "defaultSensitivity": "safety", "trimmableByDefault": "true", "vectorWeight": "0.8"}, "不接受字段"},
		{"上下文策略缺必填字段", "context.prompt", map[string]string{"defaultSensitivity": "safety", "trimmableByDefault": "true"}, "缺少必填字段"},
		{"上下文策略枚举非法", "context.prompt", map[string]string{"maxTotalTokens": "4096", "defaultSensitivity": "urgent", "trimmableByDefault": "true"}, "不在允许集合"},
		{"上下文策略整数非法", "context.prompt", map[string]string{"maxTotalTokens": "abc", "defaultSensitivity": "safety", "trimmableByDefault": "true"}, "不是整数"},
		{"调度阈值非有限", "scheduler.policy", map[string]string{"warningThreshold": "NaN", "criticalThreshold": "0.8", "sheddingThreshold": "0.95", "windowSize": "20", "cooldownSeconds": "30"}, "必须有限"},
		{"编排策略缺必填字段", "orchestration.plan", map[string]string{"maxSteps": "12", "maxConcurrency": "4"}, "缺少必填字段"},
		{"检索策略 topK 越界", "memory.ranker", map[string]string{"vectorWeight": "0.8", "keywordWeight": "0.1", "recencyWeight": "0.1", "topK": "500"}, "超过上限"},
		{"工具排序混入检索字段", ToolRankingStrategyTarget, map[string]string{"lexical": "1", "domain": "0", "usage": "0", "explicit": "0", "vectorWeight": "0.8"}, "不接受字段"},
	} {
		_, err := NewEvolutionStrategyBuilder(ws).Build(
			EvolutionProposal{ID: "prop-invalid-" + tc.name, Kind: EvolutionTargetKindStrategy, Target: tc.target},
			CandidateSnapshot{Target: tc.target, Revision: "r1", Payload: tc.payload},
		)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s 应被拒并含 %q: %v", tc.name, tc.want, err)
		}
	}
	if len(ws.Files()) != 0 {
		t.Fatalf("非法字段候选不得落盘: %v", ws.Files())
	}
}

func TestR0304SnapshotHashCoversDedicatedSchemaFields(t *testing.T) {
	base := CandidateSnapshot{Target: "context.prompt", Revision: "r1", Payload: map[string]string{"kind": "strategy", "maxTotalTokens": "4096", "defaultSensitivity": "safety", "trimmableByDefault": "true"}}
	changed := CandidateSnapshot{Target: "context.prompt", Revision: "r1", Payload: map[string]string{"kind": "strategy", "maxTotalTokens": "8192", "defaultSensitivity": "safety", "trimmableByDefault": "true"}}
	if base.ComputeSnapshotHash() == changed.ComputeSnapshotHash() {
		t.Fatal("专属 schema 字段变化必须改变快照哈希")
	}
	rankingA := CandidateSnapshot{Target: ToolRankingStrategyTarget, Revision: "r1", Payload: map[string]string{"kind": "strategy", "lexical": "1", "domain": "0", "usage": "0", "explicit": "0"}}
	rankingB := CandidateSnapshot{Target: ToolRankingStrategyTarget, Revision: "r1", Payload: map[string]string{"kind": "strategy", "lexical": "0", "domain": "1", "usage": "0", "explicit": "0"}}
	if rankingA.ComputeSnapshotHash() == rankingB.ComputeSnapshotHash() {
		t.Fatal("工具排序权重变化必须改变快照哈希")
	}
}

func TestR0304LoaderRejectsActivationWithoutVerifiedConsumer(t *testing.T) {
	cfg := StrategyCandidateConfig{Target: "memory.ranker", Version: "r1", ContractVersion: "strategy-v1", VectorWeight: 0.8, KeywordWeight: 0.1, RecencyWeight: 0.1, TopK: 2}
	loader := NewStrategyCandidateLoader(WithStrategyConsumerVerifier(staticStrategyConsumerVerifier{verified: map[string]bool{}}))
	if err := loader.StageCandidate("cand-r0304-1", cfg); !errors.Is(err, ErrStrategyConsumerMissing) || !strings.Contains(err.Error(), "knowledge.search") {
		t.Fatalf("无消费者时暂存必须拒绝: %v", err)
	}
	if err := loader.Activate(cfg); !errors.Is(err, ErrStrategyConsumerMissing) {
		t.Fatalf("无消费者时生效必须拒绝: %v", err)
	}
	if _, ok := loader.Active("memory.ranker"); ok {
		t.Fatal("被拒配置不得进入 active")
	}

	loader.SetConsumerVerifier(staticStrategyConsumerVerifier{verified: map[string]bool{"memory.ranker": true}})
	if err := loader.StageCandidate("cand-r0304-2", cfg); err != nil {
		t.Fatalf("有消费者时暂存应放行: %v", err)
	}
	if err := loader.Activate(cfg); err != nil {
		t.Fatalf("有消费者时生效应放行: %v", err)
	}
	active, ok := loader.Active("memory.ranker")
	if !ok || active.Version != "r1" {
		t.Fatalf("生效结果异常: %+v", active)
	}

	loader.SetConsumerVerifier(nil)
	if err := loader.Activate(cfg); err != nil {
		t.Fatalf("清除探针后检索策略应恢复兼容放行: %v", err)
	}

	dedicated := StrategyCandidateConfig{Target: "context.prompt", Version: "r1", ContractVersion: "context-prompt-v1", VectorWeight: 1, TopK: 1}
	if err := loader.StageCandidate("cand-r0304-dedicated", dedicated); !errors.Is(err, ErrStrategyConsumerMissing) || !strings.Contains(err.Error(), "未接入已验证消费者探针") {
		t.Fatalf("专属 schema 缺少消费者探针时必须默认拒绝: %v", err)
	}
	if err := loader.Activate(dedicated); !errors.Is(err, ErrStrategyConsumerMissing) {
		t.Fatalf("专属 schema 无探针不得生效: %v", err)
	}
	loader.SetConsumerVerifier(staticStrategyConsumerVerifier{verified: map[string]bool{"context.prompt": true}})
	if err := loader.Activate(dedicated); err != nil {
		t.Fatalf("专属 schema 有已验证消费者时应放行: %v", err)
	}

	unknown := StrategyCandidateConfig{Target: "future.strategy", Version: "r1", VectorWeight: 1, TopK: 1}
	if err := loader.Activate(unknown); !errors.Is(err, ErrStrategyConsumerMissing) || !strings.Contains(err.Error(), "未登记专属 schema") {
		t.Fatalf("未登记 target 不得生效: %v", err)
	}
}

func TestR0304RetrievalSchemaAppliesContractDefaultsAndPrefixFamily(t *testing.T) {
	schema, ok := LookupStrategyTargetSchema("core.strategy.a")
	if !ok || schema.Kind != StrategySchemaKindRetrieval || schema.Target != "core.strategy.a" {
		t.Fatalf("core.strategy 前缀族应命中检索契约: %+v ok=%t", schema, ok)
	}
	normalized, err := NormalizeStrategyPayload(schema, map[string]string{})
	if err != nil {
		t.Fatalf("检索策略缺省字段应按契约补默认值: %v", err)
	}
	if normalized["vectorWeight"] != "0.5" || normalized["keywordWeight"] != "0.35" || normalized["recencyWeight"] != "0.15" || normalized["topK"] != "8" {
		t.Fatalf("契约默认值异常: %+v", normalized)
	}

	ws := NewEvolutionBuildWorkspace()
	cand, err := NewEvolutionStrategyBuilder(ws).Build(
		EvolutionProposal{ID: "prop-prefix-r0304", Kind: EvolutionTargetKindStrategy, Target: "core.strategy.a"},
		CandidateSnapshot{Target: "core.strategy.a", Revision: "r1", Payload: map[string]string{"kind": "strategy"}},
	)
	if err != nil {
		t.Fatalf("core.strategy.a 构建失败: %v", err)
	}
	cfg, err := LoadStrategyConfigFromWorkspace(ws, cand.ArtifactRef)
	if err != nil {
		t.Fatalf("core.strategy.a 加载失败: %v", err)
	}
	if cfg.VectorWeight != 0.5 || cfg.TopK != 8 {
		t.Fatalf("默认值未落入产物: %+v", cfg)
	}

	if StrategyTargetSupported("memory.ranker.dup") {
		t.Fatal("未登记前缀不得命中契约")
	}
}

func TestR0304RetrievalBuildStillProduceDistinctOutputs(t *testing.T) {
	ws := NewEvolutionBuildWorkspace()
	builder := NewEvolutionStrategyBuilder(ws)
	first, err := builder.Build(
		EvolutionProposal{ID: "prop-r0304-vec", Kind: EvolutionTargetKindStrategy, Target: "core.strategy"},
		CandidateSnapshot{Target: "core.strategy", Revision: "r1", Payload: map[string]string{"kind": "strategy", "vectorWeight": "0.8", "keywordWeight": "0.1", "recencyWeight": "0.1", "topK": "2"}},
	)
	if err != nil {
		t.Fatalf("core.strategy 构建失败: %v", err)
	}
	second, err := builder.Build(
		EvolutionProposal{ID: "prop-r0304-kw", Kind: EvolutionTargetKindStrategy, Target: "core.strategy"},
		CandidateSnapshot{Target: "core.strategy", Revision: "r2", Payload: map[string]string{"kind": "strategy", "vectorWeight": "0.1", "keywordWeight": "0.8", "recencyWeight": "0.1", "topK": "2"}},
	)
	if err != nil {
		t.Fatalf("core.strategy 二次构建失败: %v", err)
	}
	if first.SnapshotHash == second.SnapshotHash {
		t.Fatal("不同权重的候选必须具有不同快照哈希")
	}
	if _, err := LoadStrategyConfigFromWorkspace(ws, first.ArtifactRef); err != nil {
		t.Fatalf("core.strategy 加载失败: %v", err)
	}
}
