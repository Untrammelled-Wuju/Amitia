package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promptir "github.com/u-ai/backend/internal/prompt"
)

type staticPromptAssemblyProbe struct {
	source interaction.PromptAssemblyPolicySource
}

func (p staticPromptAssemblyProbe) AssembleOwnedPrompt(ctx context.Context, inference business.Inference, knowledgeContext ...string) ([]map[string]interface{}, *promptir.PromptTrace, error) {
	return chat.AssembleOwnedPromptWithPolicy(ctx, inference, p.source, knowledgeContext...)
}

type staticPromptAssemblySource struct {
	version string
	active  bool
}

func (s staticPromptAssemblySource) ActivePromptAssemblyStrategy(context.Context) (interaction.PromptAssemblyStrategy, bool) {
	if !s.active {
		return interaction.PromptAssemblyStrategy{}, false
	}
	return interaction.PromptAssemblyStrategy{
		Target:             interaction.ContextPromptStrategyTarget,
		Version:            s.version,
		ContractVersion:    "context-prompt-v1",
		ConsumerKey:        interaction.PromptAssemblyConsumerKey,
		SnapshotHash:       "sha256:" + s.version,
		MaxTotalTokens:     4096,
		DefaultSensitivity: "current",
		TrimmableByDefault: true,
	}, true
}

func newPromptAssemblyTestOrchestrator(t *testing.T) *rsiOrchestrator {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-prompt-assembly.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if orch.initializationError != nil {
		t.Fatalf("initialize orchestrator: %v", orch.initializationError)
	}
	orch.SetStrategyConsumerVerifier(rsiStrategyConsumerVerifier{o: orch})
	return orch
}

func TestRSIPromptAssemblyRealConsumerReceipt(t *testing.T) {
	orch := newPromptAssemblyTestOrchestrator(t)
	const version = "cp-r1"
	const hash = "sha256:rsi-prompt-assembly"
	orch.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{
		probe: staticPromptAssemblyProbe{source: staticPromptAssemblySource{version: version, active: true}},
	})
	cand := seedR0404StrategyPromotion(t, orch, interaction.ContextPromptStrategyTarget, version, hash)
	rec := RSICampaignRecord{
		GoalID:          "goal-" + interaction.ContextPromptStrategyTarget,
		SpaceID:         "space-prod",
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        interaction.ContextPromptStrategyTarget,
		LastCandidateID: cand.ID,
	}
	res := r0404Verify(t, orch, rec)
	if !res.Verified || res.Strategy == nil {
		t.Fatalf("真实 prompt 组装消费者必须核验通过：%+v", res)
	}
	if res.Strategy.ConsumerKey != interaction.PromptAssemblyConsumerKey || res.Strategy.ConsumedVersion != version {
		t.Fatalf("回执身份异常：%+v", res.Strategy)
	}
	if !strings.Contains(res.Strategy.Receipt, version) || !strings.Contains(res.Strategy.Result, "budgetMaxTokens=") {
		t.Fatalf("回执必须携带消费版本与调用结果：%+v", res.Strategy)
	}
}

func TestRSIPromptAssemblyNegativeCases(t *testing.T) {
	const version = "cp-neg"
	const hash = "sha256:rsi-prompt-assembly-neg"
	cases := []struct {
		name    string
		prepare func(orch *rsiOrchestrator)
		reason  string
	}{
		{
			name:    "未注册消费者",
			prepare: func(orch *rsiOrchestrator) {},
			reason:  "no verified business consumer",
		},
		{
			name: "策略未激活",
			prepare: func(orch *rsiOrchestrator) {
				orch.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{
					probe: staticPromptAssemblyProbe{source: staticPromptAssemblySource{active: false}},
				})
			},
			reason: "not consumed",
		},
		{
			name: "消费旧版本",
			prepare: func(orch *rsiOrchestrator) {
				orch.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{
					probe: staticPromptAssemblyProbe{source: staticPromptAssemblySource{version: "cp-older", active: true}},
				})
			},
			reason: "not consumed",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			orch := newPromptAssemblyTestOrchestrator(t)
			item.prepare(orch)
			cand := seedR0404StrategyPromotion(t, orch, interaction.ContextPromptStrategyTarget, version, hash)
			res := r0404Verify(t, orch, RSICampaignRecord{
				GoalID:          "goal-" + interaction.ContextPromptStrategyTarget,
				SpaceID:         "space-prod",
				TargetKind:      interaction.EvolutionTargetKindStrategy,
				TargetID:        interaction.ContextPromptStrategyTarget,
				LastCandidateID: cand.ID,
			})
			if res.Verified || !strings.Contains(res.Reason, item.reason) {
				t.Fatalf("负例必须未生效且原因含 %q：%+v", item.reason, res)
			}
		})
	}
}

func TestRSIPromptAssemblyDedicatedApplyAndRollback(t *testing.T) {
	orch := newPromptAssemblyTestOrchestrator(t)
	orch.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{
		probe: staticPromptAssemblyProbe{source: staticPromptAssemblySource{version: "cp-apply", active: true}},
	})
	first := interaction.StrategyTargetConfig{
		Target:          interaction.ContextPromptStrategyTarget,
		Version:         "cp-apply",
		ContractVersion: "context-prompt-v1",
		SnapshotHash:    "sha256:apply",
		Fields:          map[string]string{"maxTotalTokens": "4096", "defaultSensitivity": "current", "trimmableByDefault": "true"},
	}
	if err := orch.StrategyLoader().ActivateDedicated(first); err != nil {
		t.Fatalf("激活专属策略：%v", err)
	}
	if _, ok := orch.StrategyLoader().ActivePromptAssemblyStrategy(context.Background()); !ok {
		t.Fatal("active 专属策略必须可被 prompt 组装消费")
	}
	if err := orch.promotionKindLocked(interaction.ContextPromptStrategyTarget); err != "strategy" {
		t.Fatalf("promotionKind 必须识别 dedicated 为 strategy，实际 %q", err)
	}
	second := first
	second.Version = "cp-apply-2"
	second.SnapshotHash = "sha256:apply-2"
	if err := orch.StrategyLoader().ActivateDedicated(second); err != nil {
		t.Fatalf("更新专属策略：%v", err)
	}
	rolled, err := orch.StrategyLoader().RollbackDedicated(interaction.ContextPromptStrategyTarget)
	if err != nil || rolled.Version != "cp-apply" {
		t.Fatalf("dedicated 回退异常：%+v %v", rolled, err)
	}
}

func TestRSIPromptAssemblyRestoreWithoutConsumerIsNotEffective(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-prompt-assembly-restore.db")
	db := openTestRSIDB(t, dbPath)
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if orch.initializationError != nil {
		t.Fatalf("initialize orchestrator: %v", orch.initializationError)
	}
	orch.SetStrategyConsumerVerifier(rsiStrategyConsumerVerifier{o: orch})
	orch.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{
		probe: staticPromptAssemblyProbe{source: staticPromptAssemblySource{version: "cp-restore", active: true}},
	})
	if err := orch.StrategyLoader().ActivateDedicated(interaction.StrategyTargetConfig{
		Target:          interaction.ContextPromptStrategyTarget,
		Version:         "cp-restore",
		ContractVersion: "context-prompt-v1",
		SnapshotHash:    "sha256:restore",
		Fields:          map[string]string{"maxTotalTokens": "4096", "defaultSensitivity": "current", "trimmableByDefault": "true"},
	}); err != nil {
		t.Fatalf("激活专属策略：%v", err)
	}
	orch.mu.Lock()
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: interaction.ContextPromptStrategyTarget, Version: "cp-restore", Digest: "sha256:restore", Generation: "gen-1",
	}); err != nil {
		orch.mu.Unlock()
		t.Fatalf("切换 champion：%v", err)
	}
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("持久化专属策略：%v", err)
	}
	orch.mu.Unlock()

	restartedDB := openTestRSIDB(t, dbPath)
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if orch2.initializationError != nil {
		t.Fatalf("重启初始化：%v", orch2.initializationError)
	}
	restored, ok := orch2.StrategyLoader().ActiveDedicated(interaction.ContextPromptStrategyTarget)
	if !ok || restored.Version != "cp-restore" {
		t.Fatalf("重启必须恢复 active 专属策略：%+v ok=%t", restored, ok)
	}
	orch2.SetStrategyConsumerVerifier(rsiStrategyConsumerVerifier{o: orch2})
	if err := orch2.StrategyLoader().VerifyConsumer(interaction.ContextPromptStrategyTarget); err == nil {
		t.Fatal("恢复后未接消费者必须判未生效")
	}
	drifted := false
	for _, drift := range orch2.recoveryDrifts {
		if drift.TargetID == interaction.ContextPromptStrategyTarget && drift.Outcome == RSIRecoveryOutcomeUnverified {
			drifted = true
		}
	}
	if !drifted {
		t.Fatalf("重启对账必须留下待核实漂移：%+v", orch2.recoveryDrifts)
	}
	orch2.SetStrategyBusinessConsumer(interaction.ContextPromptStrategyTarget, rsiPromptAssemblyConsumer{
		probe: staticPromptAssemblyProbe{source: staticPromptAssemblySource{version: "cp-restore", active: true}},
	})
	if err := orch2.StrategyLoader().VerifyConsumer(interaction.ContextPromptStrategyTarget); err != nil {
		t.Fatalf("接入真实消费者后必须核验通过：%v", err)
	}
	orch2.refreshStrategyConsumerVerification()
	for _, drift := range orch2.recoveryDrifts {
		if drift.TargetID == interaction.ContextPromptStrategyTarget && drift.Outcome == RSIRecoveryOutcomeUnverified {
			t.Fatalf("消费者接入后可重证的漂移必须收敛：%+v", orch2.recoveryDrifts)
		}
	}
}
