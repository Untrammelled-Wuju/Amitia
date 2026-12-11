package interaction

import (
	"context"
	"testing"
)

func promptAssemblyTargetConfig(version string, fields map[string]string) StrategyTargetConfig {
	return StrategyTargetConfig{
		Target:          ContextPromptStrategyTarget,
		Version:         version,
		ContractVersion: "context-prompt-v1",
		SnapshotHash:    "sha256:" + version,
		Fields:          fields,
	}
}

func TestContextPromptStrategyTargetConstants(t *testing.T) {
	schema, ok := LookupStrategyTargetSchema(ContextPromptStrategyTarget)
	if !ok {
		t.Fatal("context.prompt 必须已登记专属 schema")
	}
	if schema.Kind != StrategySchemaKindDedicated {
		t.Fatalf("context.prompt 必须是 dedicated，实际 %s", schema.Kind)
	}
	if schema.Consumer.Key != PromptAssemblyConsumerKey {
		t.Fatalf("消费者键应为 %s，实际 %s", PromptAssemblyConsumerKey, schema.Consumer.Key)
	}
}

func TestPromptAssemblyLoaderInactiveSemantics(t *testing.T) {
	loader := NewStrategyCandidateLoader()
	snapshot, ok := loader.ActivePromptAssemblyStrategy(context.Background())
	if ok {
		t.Fatal("无 active 策略时不得暴露快照")
	}
	if snapshot.Target != "" || snapshot.Version != "" || snapshot.MaxTotalTokens != 0 {
		t.Fatalf("未激活快照必须为零值，不得填充默认裁剪值：%+v", snapshot)
	}
	if _, ok := loader.ActiveDedicated(ContextPromptStrategyTarget); ok {
		t.Fatal("未激活时 ActiveDedicated 必须为 false")
	}
}

func TestPromptAssemblyLoaderFailClosedWithoutVerifier(t *testing.T) {
	loader := NewStrategyCandidateLoader()
	cfg := promptAssemblyTargetConfig("r1", map[string]string{
		"maxTotalTokens": "1024", "defaultSensitivity": "current", "trimmableByDefault": "true",
	})
	if err := loader.ActivateDedicated(cfg); err == nil {
		t.Fatal("未接入已验证消费者探针时专属策略必须 fail-closed")
	}
}

func TestPromptAssemblyLoaderActivateAndParse(t *testing.T) {
	loader := NewStrategyCandidateLoader(WithStrategyConsumerVerifier(staticStrategyConsumerVerifier{
		verified: map[string]bool{ContextPromptStrategyTarget: true},
	}))
	cfg := promptAssemblyTargetConfig("r1", map[string]string{
		"maxTotalTokens": "2048", "defaultSensitivity": "high", "trimmableByDefault": "true",
	})
	if err := loader.ActivateDedicated(cfg); err != nil {
		t.Fatalf("激活 context.prompt：%v", err)
	}
	snapshot, ok := loader.ActivePromptAssemblyStrategy(context.Background())
	if !ok {
		t.Fatal("active 策略应暴露快照")
	}
	if snapshot.Target != ContextPromptStrategyTarget || snapshot.Version != "r1" ||
		snapshot.ConsumerKey != PromptAssemblyConsumerKey || snapshot.SnapshotHash != "sha256:r1" ||
		snapshot.MaxTotalTokens != 2048 || snapshot.DefaultSensitivity != "high" || !snapshot.TrimmableByDefault {
		t.Fatalf("快照字段映射异常：%+v", snapshot)
	}
	if !snapshot.AdaptsToPromptAssembly() {
		t.Fatal("合法快照必须适配 prompt 组装")
	}

	updated := cfg
	updated.Version = "r2"
	updated.SnapshotHash = "sha256:r2"
	updated.Fields = map[string]string{"maxTotalTokens": "512", "defaultSensitivity": "low", "trimmableByDefault": "false"}
	if err := loader.ActivateDedicated(updated); err != nil {
		t.Fatalf("更新 context.prompt：%v", err)
	}
	snapshot, _ = loader.ActivePromptAssemblyStrategy(context.Background())
	if snapshot.Version != "r2" || snapshot.MaxTotalTokens != 512 || snapshot.TrimmableByDefault {
		t.Fatalf("更新未生效：%+v", snapshot)
	}
	rolled, err := loader.RollbackDedicated(ContextPromptStrategyTarget)
	if err != nil || rolled.Version != "r1" {
		t.Fatalf("回退异常：%+v %v", rolled, err)
	}
	if snapshot, _ := loader.ActivePromptAssemblyStrategy(context.Background()); snapshot.Version != "r1" {
		t.Fatalf("回退版本未恢复：%+v", snapshot)
	}
}

func TestPromptAssemblyLoaderRejectsInvalidFields(t *testing.T) {
	loader := NewStrategyCandidateLoader(WithStrategyConsumerVerifier(staticStrategyConsumerVerifier{
		verified: map[string]bool{ContextPromptStrategyTarget: true},
	}))
	bad := promptAssemblyTargetConfig("bad-sensitivity", map[string]string{
		"maxTotalTokens": "2048", "defaultSensitivity": "not-a-level", "trimmableByDefault": "true",
	})
	if err := loader.ActivateDedicated(bad); err != nil {
		t.Fatalf("激活专属策略：%v", err)
	}
	if snapshot, ok := loader.ActivePromptAssemblyStrategy(context.Background()); ok {
		t.Fatalf("非法灵敏度不得被消费，且不得回落默认值：%+v", snapshot)
	}

	invalidBudget := promptAssemblyTargetConfig("bad-budget", map[string]string{
		"maxTotalTokens": "0", "defaultSensitivity": "current", "trimmableByDefault": "true",
	})
	if err := loader.ActivateDedicated(invalidBudget); err != nil {
		t.Fatalf("激活专属策略：%v", err)
	}
	if snapshot, ok := loader.ActivePromptAssemblyStrategy(context.Background()); ok {
		t.Fatalf("非法预算上限不得被消费：%+v", snapshot)
	}
}

func TestPromptAssemblyDedicatedSnapshotRestore(t *testing.T) {
	loader := NewStrategyCandidateLoader(WithStrategyConsumerVerifier(staticStrategyConsumerVerifier{
		verified: map[string]bool{ContextPromptStrategyTarget: true},
	}))
	first := promptAssemblyTargetConfig("s1", map[string]string{
		"maxTotalTokens": "100", "defaultSensitivity": "current", "trimmableByDefault": "true",
	})
	second := promptAssemblyTargetConfig("s2", map[string]string{
		"maxTotalTokens": "200", "defaultSensitivity": "critical", "trimmableByDefault": "false",
	})
	if err := loader.ActivateDedicated(first); err != nil {
		t.Fatal(err)
	}
	if err := loader.ActivateDedicated(second); err != nil {
		t.Fatal(err)
	}
	active, history := loader.DedicatedSnapshot()
	restored := NewStrategyCandidateLoader()
	if err := restored.RestoreDedicated(active, history); err != nil {
		t.Fatalf("恢复专属策略：%v", err)
	}
	snapshot, ok := restored.ActivePromptAssemblyStrategy(context.Background())
	if !ok || snapshot.Version != "s2" || snapshot.MaxTotalTokens != 200 {
		t.Fatalf("恢复后 active 不一致：%+v ok=%t", snapshot, ok)
	}
	rolled, err := restored.RollbackDedicated(ContextPromptStrategyTarget)
	if err != nil || rolled.Version != "s1" {
		t.Fatalf("恢复后回退指针不可用：%+v %v", rolled, err)
	}
	if err := restored.RestoreDedicated(map[string]StrategyTargetConfig{"core.strategy": first}, nil); err == nil {
		t.Fatal("非专属目标不得进入 dedicated 恢复")
	}
}
