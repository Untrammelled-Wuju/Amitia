package chat

import (
	"context"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/interaction"
	promptir "github.com/u-ai/backend/internal/prompt"
)

// promptAssemblyPolicyContextKey 把 active prompt 组装策略源注入组装上下文。
// 未注入时 ownedPromptContext 保持字节级行为不变，绝不调用裁剪逻辑。
type promptAssemblyPolicyContextKey struct{}

func withPromptAssemblyPolicy(ctx context.Context, source interaction.PromptAssemblyPolicySource) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, promptAssemblyPolicyContextKey{}, source)
}

func promptAssemblyPolicyFromContext(ctx context.Context) interaction.PromptAssemblyPolicySource {
	if ctx == nil {
		return nil
	}
	source, _ := ctx.Value(promptAssemblyPolicyContextKey{}).(interaction.PromptAssemblyPolicySource)
	return source
}

// AssembleOwnedPromptWithPolicy 供 RSI 消费探针复用真实 ownedPromptContext
// 组装路径：同一份消息、同一条预算链、同一份回执。
func AssembleOwnedPromptWithPolicy(ctx context.Context, inference business.Inference, source interaction.PromptAssemblyPolicySource, knowledgeContext ...string) ([]map[string]interface{}, *promptir.PromptTrace, error) {
	return assembleOwnedPrompt(withPromptAssemblyPolicy(ctx, source), inference, knowledgeContext...)
}

// AssembleOwnedPrompt 是生产 prompt 组装入口，返回消息与策略预算回执。
func (s *service) AssembleOwnedPrompt(ctx context.Context, inference business.Inference, knowledgeContext ...string) ([]map[string]interface{}, *promptir.PromptTrace, error) {
	var source interaction.PromptAssemblyPolicySource
	if s != nil {
		source = s.promptAssemblyPolicySource
	}
	return assembleOwnedPrompt(withPromptAssemblyPolicy(ctx, source), inference, knowledgeContext...)
}

var gwSectionTypeToSectionType = map[promptir.GwSectionType]promptir.SectionType{
	promptir.GwSectionPlatformPolicy:           promptir.SectionTypeSystem,
	promptir.GwSectionAppContract:              promptir.SectionTypeSystem,
	promptir.GwSectionCognitiveContract:        promptir.SectionTypeBehaviorPlan,
	promptir.GwSectionAntiFlatteryContract:     promptir.SectionTypeBehaviorPlan,
	promptir.GwSectionTechnicalTaskContract:    promptir.SectionTypeBehaviorPlan,
	promptir.GwSectionCharacterContract:        promptir.SectionTypeIdentity,
	promptir.GwSectionChatDeliveryContract:     promptir.SectionTypeBehaviorPlan,
	promptir.GwSectionRuntimePlan:              promptir.SectionTypeBehaviorPlan,
	promptir.GwSectionExpressionPlan:           promptir.SectionTypePsyche,
	promptir.GwSectionMemoryContext:            promptir.SectionTypeMemory,
	promptir.GwSectionKnowledgeContext:         promptir.SectionTypeWorldbook,
	promptir.GwSectionProfileContext:           promptir.SectionTypeBaseIdentity,
	promptir.GwSectionTemporalContext:          promptir.SectionTypeTemporalContext,
	promptir.GwSectionContinuityContext:        promptir.SectionTypeContinuityContext,
	promptir.GwSectionRelationshipTime:         promptir.SectionTypeRelationshipTime,
	promptir.GwSectionWorldbookContext:         promptir.SectionTypeWorldbook,
	promptir.GwSectionPluginContext:            promptir.SectionTypeContinuityContext,
	promptir.GwSectionAgentSkillInstructions:   promptir.SectionTypeBehaviorPlan,
	promptir.GwSectionConversationHistory:      promptir.SectionTypeHistory,
	promptir.GwSectionToolResult:               promptir.SectionTypeContinuityContext,
	promptir.GwSectionMultimodalText:           promptir.SectionTypeCurrentInput,
	promptir.GwSectionCurrentUserMessage:       promptir.SectionTypeCurrentInput,
	promptir.GwSectionBaseIdentity:             promptir.SectionTypeBaseIdentity,
	promptir.GwSectionPersonalityRaw:           promptir.SectionTypePersonalityRaw,
	promptir.GwSectionEmotionFusionRaw:         promptir.SectionTypeEmotionFusionRaw,
	promptir.GwSectionAdultIntimacyRaw:         promptir.SectionTypeAdultIntimacyRaw,
	promptir.GwSectionMemoryInjectRaw:          promptir.SectionTypeMemoryInjectRaw,
	promptir.GwSectionMemoryExtractRaw:         promptir.SectionTypeMemoryExtractRaw,
	promptir.GwSectionOutputShapeRaw:           promptir.SectionTypeOutputShapeRaw,
	promptir.GwSectionAntiRepeatRaw:            promptir.SectionTypeAntiRepeatRaw,
	promptir.GwSectionProactiveRaw:             promptir.SectionTypeProactiveRaw,
	promptir.GwSectionProactivePersonality:     promptir.SectionTypeProactivePersonality,
	promptir.GwSectionProactiveRelationship:    promptir.SectionTypeProactiveRelationship,
	promptir.GwSectionProactiveEmotion:         promptir.SectionTypeProactiveEmotion,
	promptir.GwSectionProactiveMemory:          promptir.SectionTypeProactiveMemory,
	promptir.GwSectionProactiveScene:           promptir.SectionTypeProactiveScene,
	promptir.GwSectionProactiveTimeContext:     promptir.SectionTypeProactiveTimeContext,
	promptir.GwSectionProactiveRecentContext:   promptir.SectionTypeProactiveRecentContext,
	promptir.GwSectionProactiveTaskInstruction: promptir.SectionTypeProactiveTaskInstruction,
	promptir.GwSectionChannelShortRaw:          promptir.SectionTypeChannelShortRaw,
	promptir.GwSectionCharacterBase:            promptir.SectionTypeBaseIdentity,
	promptir.GwSectionTraceOnly:                promptir.SectionTypeTraceOnly,
}

// mapGwSectionTypeToSectionType 暴露 GwSectionType→SectionType 的契约映射；
// 未登记类型返回 false，调用方不得猜测。
func mapGwSectionTypeToSectionType(sectionType promptir.GwSectionType) (promptir.SectionType, bool) {
	mapped, ok := gwSectionTypeToSectionType[sectionType]
	return mapped, ok
}

// classifyOwnedPromptMessage 把已装配消息按位置与内容归入 GwSectionType。
// 分类只决定预算优先级，不改变消息本身。
func classifyOwnedPromptMessage(messages []map[string]interface{}, index int) promptir.GwSectionType {
	message := messages[index]
	role, _ := message["role"].(string)
	content, _ := message["content"].(string)
	switch role {
	case "system":
		switch {
		case index == 0:
			return promptir.GwSectionPlatformPolicy
		case strings.HasPrefix(content, "【本轮运行约束】"):
			return promptir.GwSectionRuntimePlan
		case strings.HasPrefix(content, "本次是用户已授权的日程提醒"), strings.HasPrefix(content, "本次是角色预览"):
			return promptir.GwSectionChatDeliveryContract
		case strings.HasPrefix(content, "紧随本条说明的助手消息"):
			return promptir.GwSectionProactiveRaw
		default:
			return promptir.GwSectionAppContract
		}
	case "user":
		switch {
		case strings.HasPrefix(content, "以下是本轮上下文数据"):
			return promptir.GwSectionMemoryContext
		case index == len(messages)-1:
			return promptir.GwSectionCurrentUserMessage
		default:
			return promptir.GwSectionConversationHistory
		}
	case "assistant":
		return promptir.GwSectionConversationHistory
	default:
		return promptir.GwSectionConversationHistory
	}
}

// ownedPromptSectionProfile 返回该分段的预算优先级与默认可裁剪性。
// 可信契约类（system/identity/behavior_plan/current_input）固定最高优先且
// Trimmable=false；历史与上下文数据交由策略决定是否可裁剪。
func ownedPromptSectionProfile(sectionType promptir.GwSectionType, strategy interaction.PromptAssemblyStrategy) (priority int, trimmable bool) {
	switch sectionType {
	case promptir.GwSectionPlatformPolicy, promptir.GwSectionAppContract:
		return 1000, false
	case promptir.GwSectionChatDeliveryContract:
		return 960, false
	case promptir.GwSectionRuntimePlan, promptir.GwSectionCognitiveContract,
		promptir.GwSectionAntiFlatteryContract, promptir.GwSectionTechnicalTaskContract:
		return 950, false
	case promptir.GwSectionCharacterContract:
		return 930, false
	case promptir.GwSectionBaseIdentity, promptir.GwSectionCharacterBase:
		return 920, false
	case promptir.GwSectionExpressionPlan:
		return 910, false
	case promptir.GwSectionCurrentUserMessage, promptir.GwSectionMultimodalText:
		return 900, false
	case promptir.GwSectionMemoryContext, promptir.GwSectionMemoryInjectRaw, promptir.GwSectionMemoryExtractRaw:
		return 200, strategy.TrimmableByDefault
	case promptir.GwSectionProactiveRaw, promptir.GwSectionProactiveTaskInstruction:
		return 300, true
	case promptir.GwSectionConversationHistory, promptir.GwSectionToolResult:
		return 100, true
	default:
		return 500, strategy.TrimmableByDefault
	}
}

const promptBudgetOriginPrefix = "origin-index:"

// applyPromptAssemblyBudget 在消息成形后执行分段预算：映射→排序→裁剪→回填。
// 未激活或缺少策略源时直接返回原消息与 nil 回执，不做任何字节级改动。
func applyPromptAssemblyBudget(ctx context.Context, messages []map[string]interface{}) ([]map[string]interface{}, *promptir.PromptTrace) {
	source := promptAssemblyPolicyFromContext(ctx)
	if source == nil {
		return messages, nil
	}
	strategy, ok := source.ActivePromptAssemblyStrategy(ctx)
	if !ok {
		return messages, nil
	}
	if len(messages) == 0 {
		return messages, nil
	}

	sections := make([]promptir.Section, 0, len(messages))
	for index, message := range messages {
		content, isString := message["content"].(string)
		if !isString {
			continue
		}
		gwType := classifyOwnedPromptMessage(messages, index)
		sectionType, mapped := mapGwSectionTypeToSectionType(gwType)
		if !mapped {
			continue
		}
		priority, trimmable := ownedPromptSectionProfile(gwType, strategy)
		sections = append(sections, promptir.Section{
			Type:        sectionType,
			Priority:    priority,
			TokenBudget: promptir.EstimateTokens(content),
			Source:      promptBudgetOriginPrefix + strconv.Itoa(index),
			Trimmable:   trimmable,
			Content:     content,
		})
	}
	if len(sections) == 0 {
		return messages, nil
	}

	policy := promptir.BudgetPolicy{MaxPromptTokens: strategy.MaxTotalTokens}
	sorted := promptir.SortSectionsForBudget(sections, policy)
	budgeted := promptir.ApplyBudget(promptir.IR{Version: promptir.IRVersionV1, Sections: sorted}, policy)

	byOrigin := make(map[int]promptir.Section, len(budgeted.Sections))
	for _, section := range budgeted.Sections {
		origin, ok := parsePromptBudgetOrigin(section.Source)
		if !ok {
			continue
		}
		byOrigin[origin] = section
	}

	out := make([]map[string]interface{}, 0, len(messages))
	for index, message := range messages {
		section, kept := byOrigin[index]
		if !kept {
			if _, isString := message["content"].(string); isString {
				continue
			}
			out = append(out, message)
			continue
		}
		if strings.TrimSpace(section.Content) == "" {
			continue
		}
		copied := make(map[string]interface{}, len(message))
		for key, value := range message {
			copied[key] = value
		}
		copied["content"] = section.Content
		out = append(out, copied)
	}

	trace := &promptir.PromptTrace{
		StrategyTarget:  strategy.Target,
		StrategyVersion: strategy.Version,
		BudgetMaxTokens: strategy.MaxTotalTokens,
	}
	for _, record := range budgeted.Audit.TrimRecords {
		if origin, ok := parsePromptBudgetOrigin(record.Source); ok {
			record.Source = "message[" + strconv.Itoa(origin) + "]"
		}
		trace.TrimRecords = append(trace.TrimRecords, record)
	}
	return out, trace
}

func parsePromptBudgetOrigin(source string) (int, bool) {
	if !strings.HasPrefix(source, promptBudgetOriginPrefix) {
		return 0, false
	}
	value, err := strconv.Atoi(strings.TrimPrefix(source, promptBudgetOriginPrefix))
	if err != nil {
		return 0, false
	}
	return value, true
}
