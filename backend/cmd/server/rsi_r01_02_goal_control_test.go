package main

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/u-ai/backend/internal/workspace"
)

func newR0102GoalControlFixture(t *testing.T, dbName string) (*AppServices, *serverRSIControlToolRunner, *auth.ActorContext, tool.ToolExecutionContext) {
	t.Helper()
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), dbName))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	orch.SetResearchGateway(resolutionAwareResearchGateway{})
	services := &AppServices{EvolutionStore: evoStore, RSIRuntime: orch}
	runner := newServerRSIControlToolRunner(services, "core")
	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       "core",
		DeviceID:      "device-a",
		SessionID:     "session-a",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	ownerCtx := auth.WithActor(ctx, actor)
	execCtx := tool.ToolExecutionContext{Context: ownerCtx, SpaceID: "core", CharacterID: "char-r0102", ConversationID: "conv-r0102", RequestID: "req-goal-control"}
	return services, runner, actor, execCtx
}

func TestRSIR0102GoalLevelControlWithoutThreadID(t *testing.T) {
	ctx := context.Background()
	_, runner, _, execCtx := newR0102GoalControlFixture(t, "rsi-r0102-goal-level.db")
	services := runner.services
	orch := services.RSIRuntime

	scope := interaction.InteractionScope{SpaceID: "core", CharacterID: "char-r0102", ConversationID: "conv-r0102"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"
	if err := orch.ObserveChatTurn(ctx, scope, "req-gc-1", "turn-gc-1", "msg-gc-1", "exec-gc-1", objective, "我已记下这个目标", nil); err != nil {
		t.Fatalf("observe without thread: %v", err)
	}
	goals, err := services.EvolutionStore.ListGoals(ctx, "core", "", 20, 0)
	if err != nil || len(goals) != 1 {
		t.Fatalf("expected exactly one goal: %+v %v", goals, err)
	}
	goal := goals[0]
	for _, ref := range goal.EvidenceRefs {
		if strings.HasPrefix(ref, "continuity:") {
			t.Fatalf("no-thread observation must not attach continuity: %+v", goal.EvidenceRefs)
		}
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "core", 20, 0)
	if err != nil || total != 1 || campaigns[0].Status != string(CampaignStatusQueued) {
		t.Fatalf("no-thread goal must enqueue exactly one queued campaign: %+v total=%d err=%v", campaigns, total, err)
	}

	for _, step := range []struct {
		action        string
		goalState     interaction.EvolutionState
		campaignState string
	}{
		{"pause", interaction.EvolutionGoalPaused, string(CampaignStatusPaused)},
		{"resume", interaction.EvolutionProposed, string(CampaignStatusQueued)},
		{"cancel", interaction.EvolutionAbandoned, string(CampaignStatusCancelled)},
	} {
		res, err := runner.ExecuteRSIControlTool(execCtx.Context, execCtx, builtin.RSIGoalControlToolName, map[string]interface{}{"action": step.action, "goalId": goal.ID})
		if err != nil {
			t.Fatalf("goal-level %s failed: %v", step.action, err)
		}
		updated, ok := res["goal"].(interaction.EvolutionGoal)
		if !ok || updated.Status != step.goalState {
			t.Fatalf("goal-level %s persisted wrong state: %+v", step.action, res)
		}
		if _, fabricated := res["continuity"]; fabricated {
			t.Fatalf("goal-level %s must not fabricate a continuity result: %+v", step.action, res)
		}
		controlled, ok := res["campaigns"].([]RSICampaignRecord)
		if !ok || len(controlled) != 1 || controlled[0].Status != step.campaignState {
			t.Fatalf("goal-level %s did not drive its own campaign: %+v", step.action, res)
		}
		var live RSICampaignRecord
		if err := orch.db.WithContext(ctx).Where("id = ?", controlled[0].ID).Take(&live).Error; err != nil {
			t.Fatalf("read back campaign after %s: %v", step.action, err)
		}
		if live.Status != step.campaignState || live.Revision != controlled[0].Revision {
			t.Fatalf("campaign readback mismatch after %s: %+v vs %+v", step.action, live, controlled[0])
		}
	}

	if _, err := runner.ExecuteRSIControlTool(execCtx.Context, execCtx, builtin.RSIGoalControlToolName, map[string]interface{}{"action": "pause", "goalId": goal.ID}); err == nil || !strings.Contains(err.Error(), "cannot pause goal in state abandoned") {
		t.Fatalf("terminal goal must keep rejecting control: %v", err)
	}
	listRes, err := runner.ExecuteRSIControlTool(execCtx.Context, execCtx, builtin.RSIGoalControlToolName, map[string]interface{}{"action": "list"})
	if err != nil || listRes["count"].(int) != 1 {
		t.Fatalf("goal list must expose the goal-level goal: %+v %v", listRes, err)
	}
}

func TestRSIR0102GoalLevelControlKeepsSpaceRevisionAndIdentityGuards(t *testing.T) {
	ctx := context.Background()
	_, runner, actor, execCtx := newR0102GoalControlFixture(t, "rsi-r0102-goal-guards.db")
	services := runner.services
	orch := services.RSIRuntime

	goal, _, err := services.EvolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "core", CharacterID: "char-r0102", Objective: "无连续性目标守卫", Scope: "space:core"})
	if err != nil {
		t.Fatalf("seed goal: %v", err)
	}
	if _, _, err := orch.CampaignRunner().EnqueueGoal(ctx, goal); err != nil {
		t.Fatalf("enqueue goal: %v", err)
	}

	otherCtx := auth.WithActor(ctx, &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: "space-other", DeviceID: "device-z", SessionID: "session-z", Permissions: auth.OwnerDevicePermissions()})
	if _, err := runner.ExecuteRSIControlTool(otherCtx, tool.ToolExecutionContext{Context: otherCtx, SpaceID: "space-other"}, builtin.RSIGoalControlToolName, map[string]interface{}{"action": "pause", "goalId": goal.ID}); err == nil || !strings.Contains(err.Error(), "does not belong to authenticated space") {
		t.Fatalf("cross-space goal control must be rejected: %v", err)
	}

	stale := map[string]interface{}{"action": "pause", "goalId": goal.ID, "expectedRevision": goal.Revision + 1}
	_, err = runner.ExecuteRSIControlTool(execCtx.Context, execCtx, builtin.RSIGoalControlToolName, stale)
	if err == nil || !errors.Is(err, interaction.ErrEvolutionVersion) || !strings.Contains(err.Error(), "goal revision expected") {
		t.Fatalf("stale goal revision must be rejected with the original conflict cause: %v", err)
	}

	builtin.SetRSIControlToolRunner(runner)
	t.Cleanup(func() { builtin.SetRSIControlToolRunner(nil) })
	argsJSON := fmt.Sprintf(`{"action":"pause","goalId":%q}`, goal.ID)
	deniedCtx := auth.WithActor(ctx, &auth.ActorContext{PrincipalType: auth.PrincipalTrustedDevice, SpaceID: "core", DeviceID: "device-b", Permissions: auth.StandardPermissions()})
	denied, _ := tool.ExecuteWithContextAndCancel(deniedCtx, tool.ToolExecutionContext{Context: deniedCtx, SpaceID: "core"}, builtin.RSIGoalControlToolName, argsJSON)
	if denied.Status == tool.ToolStatusSuccess || denied.ErrorCode != "rsi_permission_denied" {
		t.Fatalf("non-owner identity must be denied by the builtin gate: %+v", denied)
	}
	spoofCtx := auth.WithActor(ctx, actor)
	spoofed, _ := tool.ExecuteWithContextAndCancel(spoofCtx, tool.ToolExecutionContext{Context: spoofCtx, SpaceID: "space-spoof"}, builtin.RSIGoalControlToolName, argsJSON)
	if spoofed.Status == tool.ToolStatusSuccess || spoofed.ErrorCode != "rsi_origin_mismatch" {
		t.Fatalf("forged originating space must be rejected: %+v", spoofed)
	}

	control, err := runner.ExecuteRSIControlTool(execCtx.Context, execCtx, builtin.RSIGoalControlToolName, map[string]interface{}{"action": "pause", "goalId": goal.ID})
	if err != nil || control["goal"].(interaction.EvolutionGoal).Status != interaction.EvolutionGoalPaused {
		t.Fatalf("owner pause must still succeed after rejected attempts: %+v %v", control, err)
	}
}
