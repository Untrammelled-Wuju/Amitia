package interaction

import (
	"context"
	"testing"
)

func TestRSIR0403LoaderExposesAdaptingKnowledgeSnapshot(t *testing.T) {
	loader := NewStrategyCandidateLoader()
	if _, ok := loader.ActiveKnowledgeSearchStrategy(context.Background()); ok {
		t.Fatal("无 active 策略时不得暴露快照")
	}

	memoryCfg := StrategyCandidateConfig{Target: "memory.ranker", Version: "mem-r1", ContractVersion: "strategy-v1", VectorWeight: .8, KeywordWeight: .1, RecencyWeight: .1, TopK: 2}
	if err := loader.Activate(memoryCfg); err != nil {
		t.Fatalf("激活记忆排名策略: %v", err)
	}
	if _, ok := loader.ActiveKnowledgeSearchStrategy(context.Background()); ok {
		t.Fatal("记忆排名目标不得被知识检索消费者读取")
	}

	knowledgeCfg := StrategyCandidateConfig{Target: "core.strategy", Version: "know-r1", ContractVersion: "strategy-v1", SnapshotHash: "sha-know-r1", VectorWeight: .5, KeywordWeight: .3, RecencyWeight: .2, TopK: 2}
	if err := loader.Activate(knowledgeCfg); err != nil {
		t.Fatalf("激活知识检索策略: %v", err)
	}
	snapshot, ok := loader.ActiveKnowledgeSearchStrategy(context.Background())
	if !ok {
		t.Fatal("适配策略应暴露快照")
	}
	if snapshot.Target != "core.strategy" || snapshot.Version != "know-r1" || snapshot.ConsumerKey != "knowledge.search" || snapshot.SnapshotHash != "sha-know-r1" {
		t.Fatalf("快照身份映射异常: %+v", snapshot)
	}
	if snapshot.VectorWeight != .5 || snapshot.KeywordWeight != .3 || snapshot.RecencyWeight != .2 || snapshot.TopK != 2 {
		t.Fatalf("快照字段映射异常: %+v", snapshot)
	}

	updated := knowledgeCfg
	updated.Version = "know-r2"
	updated.SnapshotHash = "sha-know-r2"
	if err := loader.Activate(updated); err != nil {
		t.Fatalf("更新知识检索策略: %v", err)
	}
	if snapshot, ok := loader.ActiveKnowledgeSearchStrategy(context.Background()); !ok || snapshot.Version != "know-r2" {
		t.Fatalf("新版本未生效: %+v ok=%t", snapshot, ok)
	}

	rolled, err := loader.Rollback("core.strategy")
	if err != nil || rolled.Version != "know-r1" {
		t.Fatalf("回退异常: %+v %v", rolled, err)
	}
	if snapshot, ok := loader.ActiveKnowledgeSearchStrategy(context.Background()); !ok || snapshot.Version != "know-r1" {
		t.Fatalf("回退版本未恢复: %+v ok=%t", snapshot, ok)
	}
	if _, err := loader.Rollback("core.strategy"); err == nil {
		t.Fatal("无历史版本时回退必须报错")
	}
}
