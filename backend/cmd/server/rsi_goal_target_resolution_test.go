package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
)

type resolutionAwareResearchGateway struct {
	testResearchGateway
}

func (g resolutionAwareResearchGateway) InvokeModelGateway(_ context.Context, request extensionkernel.ModelInvokeRequest) (*extensionkernel.ModelInvokeResult, error) {
	if strings.Contains(request.Messages[0].Content, `"targetKind":"skill"`) {
		return &extensionkernel.ModelInvokeResult{
			Provider: "test-provider",
			Model:    "test-model",
			Text:     `{"summary":"Add a coding skill","payload":{"skillMarkdown":"---\nname: coding\ndescription: coding ability\n---\n\nHelp with coding.","skillFiles":"{}"}}`,
		}, nil
	}
	return g.testResearchGateway.InvokeModelGateway(context.Background(), request)
}

func TestRSIGoalTargetResolutionMapsOpenEndedObjectives(t *testing.T) {
	resolver := NewRSIGoalTargetResolver(nil)
	cases := []struct {
		objective string
		kind      string
		id        string
	}{
		{"提高编程能力", interaction.EvolutionTargetKindSkill, RSIEvolutionTargetCoding},
		{"优化记忆", interaction.EvolutionTargetKindStrategy, RSIEvolutionTargetMemoryRanker},
		{"创造新能力", interaction.EvolutionTargetKindPlugin, RSIEvolutionTargetNewAbility},
	}
	for _, tc := range cases {
		got := resolver.Resolve(tc.objective, "space:space-a")
		if !got.Resolved || got.TargetKind != tc.kind || got.TargetID != tc.id || got.Scope != "space:space-a" {
			t.Fatalf("resolve %q: %+v", tc.objective, got)
		}
		if got.TargetKind == "knowledge" || strings.TrimSpace(got.TargetID) == "" {
			t.Fatalf("resolve %q must not fall back to knowledge or empty target: %+v", tc.objective, got)
		}
	}
	unknown := resolver.Resolve("我想改进一些难以名状的东西", "space:space-a")
	if unknown.Resolved || strings.TrimSpace(unknown.TargetID) != "" || unknown.Reason != RSIResolutionReasonUnresolved {
		t.Fatalf("unknown objective must stay unresolved: %+v", unknown)
	}
	empty := resolver.Resolve("   ", "space:space-a")
	if empty.Resolved || empty.Reason != RSIResolutionReasonEmptyObjective {
		t.Fatalf("empty objective must report empty reason: %+v", empty)
	}
}

func TestRSIGoalTargetResolutionCatalogPrecedesBuiltins(t *testing.T) {
	resolver := NewRSIGoalTargetResolver([]RSIGoalCapabilityCatalogEntry{
		{Kind: interaction.EvolutionTargetKindSkill, ID: "coding-pro", Keywords: []string{"编程"}, Contract: "custom-v1"},
	})
	got := resolver.Resolve("提高编程能力", "space:space-a")
	if !got.Resolved || got.TargetID != "coding-pro" || got.Contract != "custom-v1" {
		t.Fatalf("catalog entry must win over builtin mapping: %+v", got)
	}
	blocked := NewRSIGoalTargetResolver([]RSIGoalCapabilityCatalogEntry{
		{Kind: "knowledge", ID: "memory", Keywords: []string{"记忆"}},
	})
	fallback := blocked.Resolve("优化记忆", "space:space-a")
	if fallback.TargetKind == "knowledge" || fallback.TargetID == "memory" {
		t.Fatalf("catalog must not bypass evolvable target kinds: %+v", fallback)
	}
	if !fallback.Resolved || fallback.TargetKind != interaction.EvolutionTargetKindStrategy {
		t.Fatalf("invalid catalog entry must be ignored: %+v", fallback)
	}
}

func TestRSIP01ChatGoalPendingTargetResolvesBeforeResearch(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-pending.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	orch.WireProductionEvaluator()
	orch.SetResearchGateway(resolutionAwareResearchGateway{})

	scope := interaction.InteractionScope{SpaceID: "space-p", CharacterID: "char-p", ConversationID: "conv-p", ThreadID: "continuity/thread-p"}
	if err := orch.ObserveChatTurn(ctx, scope, "req-pending-1", "turn-p1", "msg-p1", "exec-p1", "我想改进一些难以名状的东西，开启自我进化", "好的", nil); err != nil {
		t.Fatal(err)
	}
	goals, err := evoStore.ListGoals(ctx, "space-p", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("expected one pending goal: %+v %v", goals, err)
	}
	if goals[0].Status != interaction.EvolutionPendingTarget || strings.TrimSpace(goals[0].TargetID) != "" {
		t.Fatalf("unknown user goal must persist as pending target: %+v", goals[0])
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-p", 20, 0)
	if err != nil || total != 0 || len(campaigns) != 0 {
		t.Fatalf("pending goal must not enqueue research: %+v %d %v", campaigns, total, err)
	}

	orch.SetGoalTargetResolver(NewRSIGoalTargetResolver([]RSIGoalCapabilityCatalogEntry{
		{Kind: interaction.EvolutionTargetKindSkill, ID: "craft", Keywords: []string{"难以名状"}},
	}))
	if err := orch.ObserveChatTurn(ctx, scope, "req-pending-1", "turn-p1", "msg-p1", "exec-p1", "我想改进一些难以名状的东西，开启自我进化", "好的", nil); err != nil {
		t.Fatal(err)
	}
	resolved, err := evoStore.GetGoal(ctx, goals[0].ID)
	if err != nil || resolved.Status != interaction.EvolutionProposed || resolved.TargetKind != interaction.EvolutionTargetKindSkill || resolved.TargetID != "craft" {
		t.Fatalf("pending goal must resolve with CAS before research: %+v %v", resolved, err)
	}
	if resolved.Revision != 3 {
		t.Fatalf("expected create+evidence+resolve revisions, got %d: %+v", resolved.Revision, resolved)
	}
	campaigns, total, err = orch.CampaignRunner().ListCampaigns(ctx, "space-p", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].GoalID != resolved.ID || campaigns[0].TargetID != "craft" {
		t.Fatalf("resolved goal must enqueue exactly one campaign: %+v %d %v", campaigns, total, err)
	}
}

func TestRSIP01ChatGoalResolutionStaysInAuthenticatedScope(t *testing.T) {
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-scope.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	orch.WireProductionEvaluator()

	scope := interaction.InteractionScope{SpaceID: "space-a", CharacterID: "char-a", ConversationID: "conv-a"}
	if err := orch.ObserveChatTurn(ctx, scope, "req-scope-1", "turn-s1", "msg-s1", "exec-s1", "为 space-b 优化记忆，开启自我进化", "好的", nil); err != nil {
		t.Fatal(err)
	}
	goals, err := evoStore.ListGoals(ctx, "space-a", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("expected one goal in authenticated space: %+v %v", goals, err)
	}
	if goals[0].SpaceID != "space-a" || goals[0].Scope != "space:space-a" {
		t.Fatalf("goal scope must stay in authenticated space: %+v", goals[0])
	}
	if _, err := evoStore.ResolveGoalTarget(ctx, goals[0].ID, "space-b", goals[0].Revision, interaction.EvolvableTarget{Kind: interaction.EvolutionTargetKindStrategy, ID: RSIEvolutionTargetMemoryRanker}, "space:space-b"); err == nil {
		t.Fatal("cross-space goal resolution must be rejected")
	}
	if _, err := evoStore.ResolveGoalTarget(ctx, goals[0].ID, "space-a", goals[0].Revision, interaction.EvolvableTarget{Kind: "knowledge", ID: "memory"}, "space:space-a"); err == nil {
		t.Fatal("non-evolvable target kind must be rejected")
	}
}
