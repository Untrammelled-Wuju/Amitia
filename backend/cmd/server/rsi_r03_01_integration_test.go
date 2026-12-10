package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
)

func setupR03ChatChain(t *testing.T, register func(ctx context.Context, container *extensionkernel.Container)) (*rsiOrchestrator, *interaction.EvolutionStore) {
	t.Helper()
	t.Chdir(t.TempDir())
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_r03.db"))
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	if register != nil {
		register(context.Background(), container)
	}
	store := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), store, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), container)
	orch.WireProductionEvaluator()
	orch.SetResearchGateway(testResearchGateway{})
	return orch, store
}

// TestRSIR03CapabilityRequestClassifiedAsEvolve 守住完成条件：仅说一句开放式能力请求即可启动流程。
func TestRSIR03CapabilityRequestClassifiedAsEvolve(t *testing.T) {
	intent, err := chat.ClassifyInteraction(context.Background(), chat.InteractionInput{
		Text:   "给自己增加统计文件行数的能力",
		Source: chat.TrustDirectUser,
		Scope:  chat.ScopeConversation,
	})
	if err != nil {
		t.Fatal(err)
	}
	if intent.Class != chat.ClassEvolve || !intent.Actionable {
		t.Fatalf("open capability request must classify as actionable evolve: %+v", intent)
	}
}

// TestRSIR03ChatCapabilityRequestReusesExistingTool 覆盖“已有工具命中”链路：
// 命中现成能力 -> 断言已安装可用并复用，不创建研究目标。
func TestRSIR03ChatCapabilityRequestReusesExistingTool(t *testing.T) {
	orch, store := setupR03ChatChain(t, func(ctx context.Context, container *extensionkernel.Container) {
		if err := container.ToolRegistry.Register(ctx, capability.ToolDefinition{
			ID:          "plugin.file.line_count",
			Name:        "统计文件行数",
			ModelName:   "file_line_count",
			Description: "统计指定文件的行数并返回计数结果",
			Source:      capability.ToolSourcePlugin,
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
			Enabled:     true,
		}); err != nil {
			t.Fatalf("register existing capability tool: %v", err)
		}
	})
	ctx := context.Background()
	scope := interaction.InteractionScope{SpaceID: "space-r03", CharacterID: "char-r03", ConversationID: "conv-r03", ThreadID: "continuity/thread-r03"}
	receipt, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r03-hit", "turn-r03-hit", "msg-r03-hit", "exec-r03-hit", "给自己增加统计文件行数的能力", "", nil)
	if err != nil {
		t.Fatalf("observe chat turn: %v", err)
	}
	if !receipt.CapabilityReused || receipt.Status != EvolutionReceiptCapabilityReused {
		t.Fatalf("expected capability reuse receipt: %+v", receipt)
	}
	if receipt.CapabilityID != "plugin.file.line_count" {
		t.Fatalf("reuse evidence must name the matched capability: %+v", receipt)
	}
	goals, err := store.ListGoals(ctx, "space-r03", "", 20, 0)
	if err != nil || len(goals) != 0 {
		t.Fatalf("existing capability must not create research goal: %+v %v", goals, err)
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-r03", 20, 0)
	if err != nil || total != 0 || len(campaigns) != 0 {
		t.Fatalf("existing capability must not enqueue campaign: %+v %d %v", campaigns, total, err)
	}
}

// TestRSIR03ChatCapabilityRequestCreatesResearchGoalOnMiss 覆盖“未安装能力”链路：
// 检索未命中 -> 建立 plugin:new-capability 受控研究目标，并把六要素结构化需求落到 campaign。
func TestRSIR03ChatCapabilityRequestCreatesResearchGoalOnMiss(t *testing.T) {
	orch, store := setupR03ChatChain(t, nil)
	ctx := context.Background()
	scope := interaction.InteractionScope{SpaceID: "space-r03", CharacterID: "char-r03", ConversationID: "conv-r03", ThreadID: "continuity/thread-r03"}
	receipt, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r03-miss", "turn-r03-miss", "msg-r03-miss", "exec-r03-miss", "给自己增加统计文件行数的能力", "", nil)
	if err != nil {
		t.Fatalf("observe chat turn: %v", err)
	}
	if receipt.GoalID == "" || receipt.CapabilityReused {
		t.Fatalf("miss must produce a research goal, got receipt %+v", receipt)
	}
	goals, err := store.ListGoals(ctx, "space-r03", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("expected exactly one research goal: %+v %v", goals, err)
	}
	goal := goals[0]
	if goal.Status != interaction.EvolutionProposed || goal.TargetKind != interaction.EvolutionTargetKindPlugin || goal.TargetID != RSIEvolutionTargetNewAbility {
		t.Fatalf("miss must resolve to plugin:new-capability proposed goal: %+v", goal)
	}
	if goal.BudgetRef != RSICapabilityRequirementContract {
		t.Fatalf("research goal must carry capability requirement budget ref: %+v", goal)
	}
	refs := strings.Join(goal.EvidenceRefs, ",")
	if !strings.Contains(refs, "capreq:") {
		t.Fatalf("research goal must carry requirement trace ref: %+v", goal.EvidenceRefs)
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-r03", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].GoalID != goal.ID {
		t.Fatalf("research goal must enqueue exactly one campaign: %+v %d %v", campaigns, total, err)
	}
	checkpoint := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(campaigns[0].CheckpointJSON), &checkpoint); err != nil {
		t.Fatalf("decode campaign checkpoint: %v", err)
	}
	raw, ok := checkpoint["capabilityRequirements"]
	if !ok {
		t.Fatalf("campaign checkpoint missing capabilityRequirements: %s", campaigns[0].CheckpointJSON)
	}
	var req RSICapabilityRequirement
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatalf("decode capability requirement payload: %v", err)
	}
	if req.Objective != "给自己增加统计文件行数的能力" ||
		len(req.Inputs) == 0 || len(req.Outputs) == 0 || len(req.Permissions) == 0 ||
		len(req.Examples) == 0 || strings.TrimSpace(req.TargetEndpoint) == "" ||
		req.Budget.MaxAttempts <= 0 || strings.TrimSpace(req.Budget.CostPolicy) == "" {
		t.Fatalf("capability requirement payload incomplete: %+v", req)
	}
}

// TestRSIGoalTargetResolutionMarksLiveCatalogEntriesExisting 守住目录源语义：
// 实时目录命中标记 Existing，内置映射不标记。
func TestRSIGoalTargetResolutionMarksLiveCatalogEntriesExisting(t *testing.T) {
	resolver := NewRSIGoalTargetResolverFromSource(func(_ context.Context, _ string) []RSIGoalCapabilityCatalogEntry {
		return []RSIGoalCapabilityCatalogEntry{{
			Kind:     interaction.EvolutionTargetKindPlugin,
			ID:       "file.line.count",
			Keywords: []string{"统计", "行数"},
			Contract: RSIGoalTargetContractPlugin,
			Existing: true,
		}}
	})
	got := resolver.Resolve("给我增加统计文件行数的能力", "space:space-a")
	if !got.Resolved || !got.Existing || got.TargetKind != interaction.EvolutionTargetKindPlugin || got.TargetID != "file.line.count" {
		t.Fatalf("live catalog hit must resolve as existing capability: %+v", got)
	}
	builtin := resolver.Resolve("优化记忆", "space:space-a")
	if !builtin.Resolved || builtin.Existing || builtin.TargetID != RSIEvolutionTargetMemoryRanker {
		t.Fatalf("builtin mapping must stay non-existing research target: %+v", builtin)
	}
}
