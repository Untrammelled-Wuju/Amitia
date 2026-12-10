package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/workspace"
)

func newRSIGoalCreateToolFixture(t *testing.T) (*serverRSIControlToolRunner, *interaction.EvolutionStore, *rsiOrchestrator, context.Context, tool.ToolExecutionContext) {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-goal-create-tool.db"))
	evoStore := interaction.NewEvolutionStore()
	wsSvc := workspace.NewService(nil, nil)
	if err := wsSvc.EnableUndoPersistence(db); err != nil {
		t.Fatalf("enable undo persistence: %v", err)
	}
	orch := newRSIOrchestrator(
		db,
		interaction.NewReflectionService(),
		evoStore,
		interaction.NewEvolutionBuildWorkspace(),
		promotionlifecycle.NewChampionTable(),
		promotionlifecycle.NewBreakerTable(),
		chat.NewMutationJournal(),
		coreexec.NewExecutionService(),
		wsSvc,
		nil,
	)
	if err := orch.WireRuntimeConsumers(); err != nil {
		t.Fatalf("wire consumers: %v", err)
	}
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire production evaluator: %v", err)
	}
	services := &AppServices{EvolutionStore: evoStore, RSIRuntime: orch}
	runner := newServerRSIControlToolRunner(services, "core")
	builtin.SetRSIControlToolRunner(runner)
	t.Cleanup(func() { builtin.SetRSIControlToolRunner(nil) })

	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-g"),
		DeviceID:      "device-a",
		SessionID:     "session-a",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	ctx := auth.WithActor(context.Background(), actor)
	execCtx := tool.ToolExecutionContext{
		Context:        ctx,
		SpaceID:        "space-g",
		CharacterID:    "char-g",
		ConversationID: "conv-g",
	}
	return runner, evoStore, orch, ctx, execCtx
}

func TestRSIGoalCreateToolResolvedGoalQueuesCampaign(t *testing.T) {
	runner, evoStore, orch, ctx, execCtx := newRSIGoalCreateToolFixture(t)
	execCtx.RequestID = "req-goal-tool-resolved"

	res, err := runner.ExecuteRSIControlTool(ctx, execCtx, builtin.RSIGoalCreateToolName, map[string]any{"objective": "提高编程能力"})
	if err != nil {
		t.Fatalf("goal.create resolved: %v", err)
	}
	goal, ok := res["goal"].(interaction.EvolutionGoal)
	if !ok {
		t.Fatalf("expected evolution goal payload, got %T", res["goal"])
	}
	if res["status"] != string(interaction.EvolutionProposed) || goal.Status != interaction.EvolutionProposed {
		t.Fatalf("resolved goal must be proposed: %+v", res)
	}
	if goal.TargetKind != interaction.EvolutionTargetKindSkill || goal.TargetID != RSIEvolutionTargetCoding {
		t.Fatalf("text objective must resolve to builtin coding skill target: %+v", goal)
	}
	if res["created"] != true || res["queued"] != true || res["campaignCreated"] != true {
		t.Fatalf("first submit must create goal and queue campaign: %+v", res)
	}
	campaignID, _ := res["campaignId"].(string)
	if campaignID == "" || res["campaignStatus"] != string(CampaignStatusQueued) {
		t.Fatalf("expected queued campaign id in tool result: %+v", res)
	}

	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-g", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 {
		t.Fatalf("expected exactly one queued campaign: total=%d campaigns=%+v err=%v", total, campaigns, err)
	}
	if campaigns[0].ID != campaignID || campaigns[0].GoalID != goal.ID || campaigns[0].TargetKind != interaction.EvolutionTargetKindSkill || campaigns[0].TargetID != RSIEvolutionTargetCoding {
		t.Fatalf("campaign must be linked to the submitted goal: %+v goal=%s", campaigns[0], goal.ID)
	}
	step, err := orch.CampaignRunner().StepCampaign(ctx, campaignID, "space-g", RSICampaignStepOptions{})
	if err != nil || step.DeferCode != "auto_evolve_disabled" || step.Campaign.Attempt != 0 {
		t.Fatalf("queued campaign must be schedulable but gated by auto evolve: step=%+v err=%v", step, err)
	}

	goals, err := evoStore.ListGoals(ctx, "space-g", "", 20, 0)
	if err != nil || len(goals) != 1 || goals[0].ID != goal.ID {
		t.Fatalf("expected exactly one persisted goal: %+v err=%v", goals, err)
	}
}

func TestRSIGoalCreateToolUnresolvedGoalStaysPendingWithoutCampaign(t *testing.T) {
	runner, evoStore, orch, ctx, execCtx := newRSIGoalCreateToolFixture(t)
	execCtx.RequestID = "req-goal-tool-pending"

	res, err := runner.ExecuteRSIControlTool(ctx, execCtx, builtin.RSIGoalCreateToolName, map[string]any{"objective": "我想改进一些难以名状的东西"})
	if err != nil {
		t.Fatalf("goal.create unresolved: %v", err)
	}
	goal, ok := res["goal"].(interaction.EvolutionGoal)
	if !ok {
		t.Fatalf("expected evolution goal payload, got %T", res["goal"])
	}
	if res["status"] != string(interaction.EvolutionPendingTarget) || goal.Status != interaction.EvolutionPendingTarget {
		t.Fatalf("unknown objective must stay pending_target: %+v", res)
	}
	if strings.TrimSpace(goal.TargetID) != "" || strings.TrimSpace(goal.TargetKind) != "" {
		t.Fatalf("pending goal must not receive a silent default target: %+v", goal)
	}
	if res["queued"] != false {
		t.Fatalf("pending goal must not enqueue research: %+v", res)
	}
	if _, exists := res["campaignId"]; exists {
		t.Fatalf("pending goal result must not carry a campaign id: %+v", res)
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-g", 20, 0)
	if err != nil || total != 0 || len(campaigns) != 0 {
		t.Fatalf("pending goal must not create any campaign: total=%d campaigns=%+v err=%v", total, campaigns, err)
	}

	_, err = runner.ExecuteRSIControlTool(ctx, execCtx, builtin.RSIGoalCreateToolName, map[string]any{"objective": "提高编程能力", "scope": "space-other"})
	if err == nil || !strings.Contains(err.Error(), "authenticated space") {
		t.Fatalf("cross-space scope must be rejected: %v", err)
	}
	goals, err := evoStore.ListGoals(ctx, "space-g", "", 20, 0)
	if err != nil || len(goals) != 1 || goals[0].ID != goal.ID {
		t.Fatalf("rejected scope call must not create another goal: %+v err=%v", goals, err)
	}
}

func TestRSIGoalCreateToolRepeatRequestIsIdempotent(t *testing.T) {
	runner, evoStore, orch, ctx, execCtx := newRSIGoalCreateToolFixture(t)
	execCtx.RequestID = "req-goal-tool-idempotent"
	args := map[string]any{"objective": "提高编程能力"}

	first, err := runner.ExecuteRSIControlTool(ctx, execCtx, builtin.RSIGoalCreateToolName, args)
	if err != nil {
		t.Fatalf("first goal.create: %v", err)
	}
	second, err := runner.ExecuteRSIControlTool(ctx, execCtx, builtin.RSIGoalCreateToolName, args)
	if err != nil {
		t.Fatalf("repeat goal.create: %v", err)
	}
	if second["created"] != false || second["campaignCreated"] != false {
		t.Fatalf("repeat request must be idempotent: %+v", second)
	}
	if second["queued"] != true || second["campaignId"] != first["campaignId"] {
		t.Fatalf("repeat request must keep the same queued campaign: first=%+v second=%+v", first, second)
	}
	firstGoal := first["goal"].(interaction.EvolutionGoal)
	secondGoal := second["goal"].(interaction.EvolutionGoal)
	if firstGoal.ID != secondGoal.ID || firstGoal.Revision != secondGoal.Revision {
		t.Fatalf("repeat request must not mutate goal revision: first=%+v second=%+v", firstGoal, secondGoal)
	}

	goals, err := evoStore.ListGoals(ctx, "space-g", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("repeat request must not duplicate the goal: %+v err=%v", goals, err)
	}
	_, directCreated, err := orch.CampaignRunner().EnqueueGoal(ctx, secondGoal)
	if err != nil || directCreated {
		t.Fatalf("EnqueueGoal must report created=false for an already queued goal: created=%t err=%v", directCreated, err)
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-g", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].ID != first["campaignId"] {
		t.Fatalf("repeat request must not duplicate the campaign: total=%d campaigns=%+v err=%v", total, campaigns, err)
	}
}

func TestRSIGoalCreateToolTargetHintAndKnowledgeGuard(t *testing.T) {
	runner, evoStore, orch, ctx, execCtx := newRSIGoalCreateToolFixture(t)

	execCtx.RequestID = "req-goal-tool-hint"
	hinted, err := runner.ExecuteRSIControlTool(ctx, execCtx, builtin.RSIGoalCreateToolName, map[string]any{
		"objective":  "持续研究一个自定义方向",
		"targetKind": interaction.EvolutionTargetKindSkill,
		"targetId":   "craft",
	})
	if err != nil {
		t.Fatalf("hinted goal.create: %v", err)
	}
	hintedGoal := hinted["goal"].(interaction.EvolutionGoal)
	if hinted["status"] != string(interaction.EvolutionProposed) || hintedGoal.TargetKind != interaction.EvolutionTargetKindSkill || hintedGoal.TargetID != "craft" || hinted["queued"] != true {
		t.Fatalf("valid structured hint must resolve and queue: %+v", hinted)
	}

	execCtx.RequestID = "req-goal-tool-knowledge-guard"
	guarded, err := runner.ExecuteRSIControlTool(ctx, execCtx, builtin.RSIGoalCreateToolName, map[string]any{
		"objective":  "优化记忆",
		"targetKind": "knowledge",
		"targetId":   "memory",
	})
	if err != nil {
		t.Fatalf("guarded goal.create: %v", err)
	}
	guardedGoal := guarded["goal"].(interaction.EvolutionGoal)
	if guardedGoal.TargetKind == "knowledge" || guardedGoal.TargetID == "memory" {
		t.Fatalf("knowledge hint must never be persisted as a goal target: %+v", guardedGoal)
	}
	if guardedGoal.TargetKind != interaction.EvolutionTargetKindStrategy || guardedGoal.TargetID != RSIEvolutionTargetMemoryRanker {
		t.Fatalf("invalid hint must fall back to R01-01 parsing: %+v", guardedGoal)
	}

	goals, err := evoStore.ListGoals(ctx, "space-g", "", 20, 0)
	if err != nil || len(goals) != 2 {
		t.Fatalf("expected two distinct goals: %+v err=%v", goals, err)
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-g", 20, 0)
	if err != nil || total != 2 {
		t.Fatalf("both resolved goals must be queued: total=%d campaigns=%+v err=%v", total, campaigns, err)
	}
}

func TestRSIGoalCreateToolRejectsUnauthorizedActorAtBuiltinLayer(t *testing.T) {
	_, evoStore, _, ctx, execCtx := newRSIGoalCreateToolFixture(t)

	deniedCtx := auth.WithActor(ctx, &auth.ActorContext{
		PrincipalType: auth.PrincipalTrustedDevice,
		SpaceID:       "space-g",
		DeviceID:      "device-b",
		SessionID:     "session-b",
		Permissions:   auth.StandardPermissions(),
	})
	deniedExec := execCtx
	deniedExec.Context = deniedCtx
	deniedExec.RequestID = "req-goal-tool-denied"

	result, ok := tool.ExecuteWithContextAndCancel(deniedCtx, deniedExec, builtin.RSIGoalCreateToolName, `{"objective":"提高编程能力"}`)
	if !ok || result.Status != tool.ToolStatusFailed {
		t.Fatalf("unprivileged actor must be denied, got ok=%t result=%+v", ok, result)
	}
	if result.ErrorCode != "rsi_permission_denied" {
		t.Fatalf("expected builtin permission denial code, got %q content=%q", result.ErrorCode, result.Content)
	}
	goals, err := evoStore.ListGoals(context.Background(), "space-g", "", 20, 0)
	if err != nil || len(goals) != 0 {
		t.Fatalf("denied tool call must not persist a goal: %+v err=%v", goals, err)
	}
}
