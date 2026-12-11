package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/interaction"
	promptir "github.com/u-ai/backend/internal/prompt"
)

type staticPromptAssemblyPolicySource struct {
	strategy interaction.PromptAssemblyStrategy
	active   bool
}

func (s staticPromptAssemblyPolicySource) ActivePromptAssemblyStrategy(context.Context) (interaction.PromptAssemblyStrategy, bool) {
	if !s.active {
		return interaction.PromptAssemblyStrategy{}, false
	}
	return s.strategy, true
}

func TestMapGwSectionTypeToSectionType(t *testing.T) {
	cases := map[promptir.GwSectionType]promptir.SectionType{
		promptir.GwSectionPlatformPolicy:      promptir.SectionTypeSystem,
		promptir.GwSectionCharacterContract:   promptir.SectionTypeIdentity,
		promptir.GwSectionRuntimePlan:         promptir.SectionTypeBehaviorPlan,
		promptir.GwSectionExpressionPlan:      promptir.SectionTypePsyche,
		promptir.GwSectionMemoryContext:       promptir.SectionTypeMemory,
		promptir.GwSectionConversationHistory: promptir.SectionTypeHistory,
		promptir.GwSectionCurrentUserMessage:  promptir.SectionTypeCurrentInput,
		promptir.GwSectionTraceOnly:           promptir.SectionTypeTraceOnly,
	}
	for gwType, want := range cases {
		got, ok := mapGwSectionTypeToSectionType(gwType)
		if !ok || got != want {
			t.Fatalf("映射 %s 期望 %s，实际 %s ok=%t", gwType, want, got, ok)
		}
	}
	if _, ok := mapGwSectionTypeToSectionType(promptir.GwSectionType("unregistered")); ok {
		t.Fatal("未登记 GwSectionType 不得映射")
	}
}

func TestOwnedPromptSectionProfilePriorityAndTrimmable(t *testing.T) {
	strategy := interaction.PromptAssemblyStrategy{TrimmableByDefault: true}
	contracts := []promptir.GwSectionType{
		promptir.GwSectionPlatformPolicy,
		promptir.GwSectionAppContract,
		promptir.GwSectionChatDeliveryContract,
		promptir.GwSectionRuntimePlan,
		promptir.GwSectionCurrentUserMessage,
	}
	for _, gwType := range contracts {
		priority, trimmable := ownedPromptSectionProfile(gwType, strategy)
		if trimmable {
			t.Fatalf("可信契约 %s 必须不可裁剪", gwType)
		}
		if priority < 900 {
			t.Fatalf("可信契约 %s 优先级过低：%d", gwType, priority)
		}
	}
	if priority, trimmable := ownedPromptSectionProfile(promptir.GwSectionConversationHistory, strategy); !trimmable || priority >= 900 {
		t.Fatalf("历史分段必须是低优先可裁剪：priority=%d trimmable=%t", priority, trimmable)
	}
	if _, trimmable := ownedPromptSectionProfile(promptir.GwSectionMemoryContext, strategy); !trimmable {
		t.Fatal("策略声明可裁剪时记忆上下文必须可裁剪")
	}
	strict := interaction.PromptAssemblyStrategy{TrimmableByDefault: false}
	if _, trimmable := ownedPromptSectionProfile(promptir.GwSectionMemoryContext, strict); trimmable {
		t.Fatal("策略声明不可裁剪时记忆上下文不得裁剪")
	}
}

func TestApplyPromptAssemblyBudgetInactiveIsByteIdentical(t *testing.T) {
	ctx, inference, _ := cachePromptFixture(t, "budget-inactive", 0)
	baseline, err := ownedPromptContext(ctx, inference)
	if err != nil {
		t.Fatal(err)
	}
	encodedBaseline, _ := json.Marshal(baseline)

	withoutSource, trace, err := assembleOwnedPrompt(ctx, inference)
	if err != nil {
		t.Fatal(err)
	}
	if trace != nil {
		t.Fatal("缺少策略源时不得产生回执")
	}
	encoded, _ := json.Marshal(withoutSource)
	if string(encoded) != string(encodedBaseline) {
		t.Fatal("缺少策略源时消息必须字节级不变")
	}

	inactive := staticPromptAssemblyPolicySource{}
	inactiveMessages, trace, err := AssembleOwnedPromptWithPolicy(ctx, inference, inactive)
	if err != nil {
		t.Fatal(err)
	}
	if trace != nil {
		t.Fatal("策略未激活时不得产生回执")
	}
	encoded, _ = json.Marshal(inactiveMessages)
	if string(encoded) != string(encodedBaseline) {
		t.Fatal("策略未激活时消息必须字节级不变")
	}
}

func TestAssembleOwnedPromptAppliesActiveBudget(t *testing.T) {
	ctx, inference, _ := cachePromptFixture(t, "budget-active", 0)
	baseline, err := ownedPromptContext(ctx, inference)
	if err != nil {
		t.Fatal(err)
	}
	const maxTotal = 1800
	source := staticPromptAssemblyPolicySource{
		active: true,
		strategy: interaction.PromptAssemblyStrategy{
			Target:             interaction.ContextPromptStrategyTarget,
			Version:            "r1",
			ContractVersion:    "context-prompt-v1",
			ConsumerKey:        interaction.PromptAssemblyConsumerKey,
			SnapshotHash:       "sha256:r1",
			MaxTotalTokens:     maxTotal,
			DefaultSensitivity: "current",
			TrimmableByDefault: true,
		},
	}
	messages, trace, err := AssembleOwnedPromptWithPolicy(ctx, inference, source)
	if err != nil {
		t.Fatal(err)
	}
	if trace == nil {
		t.Fatal("active 策略必须产生回执")
	}
	if trace.StrategyTarget != interaction.ContextPromptStrategyTarget || trace.StrategyVersion != "r1" || trace.BudgetMaxTokens != maxTotal {
		t.Fatalf("回执策略身份异常：%+v", trace)
	}
	if len(trace.TrimRecords) == 0 {
		t.Fatal("超长输入必须产生裁剪记录")
	}
	historyTrimmed := false
	for _, record := range trace.TrimRecords {
		if record.SectionType == promptir.SectionTypeHistory && record.AfterTokens < record.BeforeTokens {
			historyTrimmed = true
		}
	}
	if !historyTrimmed {
		t.Fatalf("低优先历史段必须被裁剪：%+v", trace.TrimRecords)
	}
	total := 0
	for _, message := range messages {
		content, _ := message["content"].(string)
		total += promptir.EstimateTokens(content)
	}
	if total > maxTotal {
		t.Fatalf("裁剪后总量 %d 超过预算 %d", total, maxTotal)
	}
	if len(messages) >= len(baseline) {
		t.Fatalf("超长历史必须被裁剪：before=%d after=%d", len(baseline), len(messages))
	}
	if messages[0]["role"] != "system" || !strings.Contains(messages[0]["content"].(string), "负责项目资料整理的中文助手") {
		t.Fatal("系统可信前缀必须保留且位于首位")
	}
	if messages[len(messages)-1]["role"] != "user" || messages[len(messages)-1]["content"] != inference.Message {
		t.Fatal("当前用户输入必须保留在最后")
	}
	assertNoCrossRoleReorder(t, baseline, messages)
}

func TestServicePromptAssemblyPolicySourceInjection(t *testing.T) {
	ctx, inference, _ := cachePromptFixture(t, "budget-service", 0)
	svc := &service{}
	svc.SetPromptAssemblyPolicySource(staticPromptAssemblyPolicySource{
		active: true,
		strategy: interaction.PromptAssemblyStrategy{
			Target:             interaction.ContextPromptStrategyTarget,
			Version:            "svc-r1",
			ContractVersion:    "context-prompt-v1",
			ConsumerKey:        interaction.PromptAssemblyConsumerKey,
			MaxTotalTokens:     2000,
			DefaultSensitivity: "high",
			TrimmableByDefault: true,
		},
	})
	messages, trace, err := svc.AssembleOwnedPrompt(ctx, inference)
	if err != nil {
		t.Fatal(err)
	}
	if trace == nil || trace.StrategyVersion != "svc-r1" {
		t.Fatalf("服务注入策略源后必须产生版本回执：%+v", trace)
	}
	total := 0
	for _, message := range messages {
		content, _ := message["content"].(string)
		total += promptir.EstimateTokens(content)
	}
	if total > 2000 {
		t.Fatalf("服务路径总量 %d 超过预算 2000", total)
	}
}

// assertNoCrossRoleReorder 允许裁剪丢弃与裁剪改写，但仍在原消息中逐字保留的
// 消息必须保持原始相对顺序，绝不跨角色重排。
func assertNoCrossRoleReorder(t *testing.T, before, after []map[string]interface{}) {
	t.Helper()
	used := make([]bool, len(before))
	lastIndex := -1
	for _, message := range after {
		role, _ := message["role"].(string)
		content, _ := message["content"].(string)
		matched := -1
		for index, original := range before {
			if used[index] {
				continue
			}
			originalRole, _ := original["role"].(string)
			originalContent, _ := original["content"].(string)
			if originalRole == role && originalContent == content {
				matched = index
				break
			}
		}
		if matched < 0 {
			continue
		}
		used[matched] = true
		if matched <= lastIndex {
			t.Fatalf("保留消息被跨角色重排：before index=%d 出现在更早位置之后", matched)
		}
		lastIndex = matched
	}
}
