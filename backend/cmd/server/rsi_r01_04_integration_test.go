package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
)

func newR0104TestOrchestrator(t *testing.T) (*rsiOrchestrator, *interaction.EvolutionStore) {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0104.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	return orch, evoStore
}

func r0104GoalCounts(t *testing.T, orch *rsiOrchestrator, store *interaction.EvolutionStore, spaceID string) (int, int64) {
	t.Helper()
	ctx := context.Background()
	goals, err := store.ListGoals(ctx, spaceID, "", 50, 0)
	if err != nil {
		t.Fatalf("list goals: %v", err)
	}
	_, total, err := orch.CampaignRunner().ListCampaigns(ctx, spaceID, 50, 0)
	if err != nil {
		t.Fatalf("list campaigns: %v", err)
	}
	return len(goals), total
}

func TestRSIExternalReferenceTextDoesNotCreateGoal(t *testing.T) {
	orch, store := newR0104TestOrchestrator(t)
	ctx := context.Background()
	scope := interaction.InteractionScope{SpaceID: "space-r0104", CharacterID: "char-r0104", ConversationID: "conv-r0104"}
	references := []string{
		"请解释“自我进化”是什么意思",
		"“以后持续研究如何提高编程能力，开启自我进化”",
		"客户反馈：‘提高编程能力’，请据此改进",
		`"improve your coding skills and evolve yourself"`,
	}
	for index, text := range references {
		if err := orch.ObserveChatTurn(ctx, scope, fmt.Sprintf("req-r0104-ref-%d", index), fmt.Sprintf("turn-ref-%d", index), fmt.Sprintf("msg-ref-%d", index), fmt.Sprintf("exec-ref-%d", index), text, "回复", nil); err != nil {
			t.Fatalf("observe reference %d: %v", index, err)
		}
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 0 || campaigns != 0 {
		t.Fatalf("quoted or third-party reference text must not create goals or campaigns: goals=%d campaigns=%d", goals, campaigns)
	}

	direct := "以后持续研究如何提高编程能力，开启自我进化"
	receipt, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0104-direct", "turn-direct", "msg-direct", "exec-direct", direct, "我已记下这个目标", nil)
	if err != nil {
		t.Fatalf("direct user goal: %v", err)
	}
	if receipt.Created != true || receipt.CampaignCreated != true || receipt.CampaignStatus != string(CampaignStatusQueued) {
		t.Fatalf("direct user request must be accepted and queued: %+v", receipt)
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 1 || campaigns != 1 {
		t.Fatalf("direct user request must create exactly one goal and campaign: goals=%d campaigns=%d", goals, campaigns)
	}

	repeated, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0104-direct", "turn-direct", "msg-direct", "exec-direct", direct, "重复提交", nil)
	if err != nil {
		t.Fatalf("repeat direct goal: %v", err)
	}
	if repeated.Created != false || repeated.CampaignCreated != false || repeated.GoalID != receipt.GoalID || repeated.CampaignID != receipt.CampaignID {
		t.Fatalf("repeat request must stay idempotent: %+v", repeated)
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 1 || campaigns != 1 {
		t.Fatalf("repeat request must not duplicate goal or campaign: goals=%d campaigns=%d", goals, campaigns)
	}
}

func TestRSIChannelPeerTextDoesNotCreateGoal(t *testing.T) {
	orch, store := newR0104TestOrchestrator(t)
	ctx := context.Background()
	scope := interaction.InteractionScope{SpaceID: "space-r0104-channel", CharacterID: "char-r0104", ConversationID: "conv-r0104"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"

	channelReq := &interaction.UnifiedEntryRequest{SourceTrust: string(interaction.EntryTrustPeerText)}
	trust := ownedIngressSourceTrust(channelReq)
	if trust.DirectUser() {
		t.Fatalf("channel peer ingress must not be graded direct user: %q", trust)
	}
	if ownedIngressObservesDirectUser(channelReq, true) {
		t.Fatal("saved channel peer turn must not be treated as direct user")
	}
	if ownedIngressObservesDirectUser(channelReq, false) {
		t.Fatal("unsaved channel peer turn must not be treated as direct user")
	}
	observeScope := interaction.InteractionScope{SpaceID: scope.SpaceID, CharacterID: scope.CharacterID, ConversationID: scope.ConversationID, Source: string(trust)}
	receipt, err := orch.ObserveChatTurnWithReceipt(ctx, observeScope, "req-r0104-peer", "turn-peer", "msg-peer", "exec-peer", objective, "我已记下这个目标", nil)
	if err != nil {
		t.Fatalf("observe channel peer turn: %v", err)
	}
	if receipt.Created || receipt.GoalID != "" || receipt.CampaignCreated {
		t.Fatalf("channel peer text must not create goal or campaign: %+v", receipt)
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 0 || campaigns != 0 {
		t.Fatalf("channel peer text left goals=%d campaigns=%d", goals, campaigns)
	}

	directReq := &interaction.UnifiedEntryRequest{SourceTrust: string(interaction.EntryTrustDirectUser)}
	directTrust := ownedIngressSourceTrust(directReq)
	if !directTrust.DirectUser() || !ownedIngressObservesDirectUser(directReq, true) {
		t.Fatalf("trusted device/local UI ingress must stay direct user: trust=%q", directTrust)
	}
	directScope := interaction.InteractionScope{SpaceID: scope.SpaceID, CharacterID: scope.CharacterID, ConversationID: scope.ConversationID, Source: string(directTrust)}
	directReceipt, err := orch.ObserveChatTurnWithReceipt(ctx, directScope, "req-r0104-direct-trust", "turn-direct-trust", "msg-direct-trust", "exec-direct-trust", objective, "我已记下这个目标", nil)
	if err != nil {
		t.Fatalf("observe trusted direct turn: %v", err)
	}
	if !directReceipt.Created || !directReceipt.CampaignCreated {
		t.Fatalf("trusted direct user must still create goal and campaign: %+v", directReceipt)
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 1 || campaigns != 1 {
		t.Fatalf("trusted direct user counts: goals=%d campaigns=%d", goals, campaigns)
	}
}

func TestRSISourceTrustFromScopeMapping(t *testing.T) {
	cases := map[string]chat.SourceTrust{
		"":              chat.TrustDirectUser,
		"direct_user":   chat.TrustDirectUser,
		"DIRECT_USER":   chat.TrustDirectUser,
		"quoted_text":   chat.TrustQuotedText,
		"channel":       chat.TrustQuotedText,
		"peer_text":     chat.TrustQuotedText,
		"tool_output":   chat.TrustToolOutput,
		"plugin_output": chat.TrustPlugin,
		"system":        chat.TrustSystem,
	}
	for source, expected := range cases {
		if got := sourceTrustFromScope(source); got != expected {
			t.Fatalf("sourceTrustFromScope(%q)=%q want %q", source, got, expected)
		}
	}
}

func TestRSICancelledGoalDoesNotRecreateFromSameMessage(t *testing.T) {
	orch, store := newR0104TestOrchestrator(t)
	ctx := context.Background()
	scope := interaction.InteractionScope{SpaceID: "space-r0104-cancel", CharacterID: "char-r0104", ConversationID: "conv-r0104"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"
	messageID := "msg-r0104-cancel"

	first, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0104-cancel-1", "turn-cancel-1", messageID, "exec-cancel-1", objective, "我已记下这个目标", nil)
	if err != nil {
		t.Fatalf("create goal: %v", err)
	}
	if !first.Created || !first.CampaignCreated || first.CampaignStatus != string(CampaignStatusQueued) {
		t.Fatalf("initial user goal must be queued: %+v", first)
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 1 || campaigns != 1 {
		t.Fatalf("expected one goal and one campaign: goals=%d campaigns=%d", goals, campaigns)
	}

	cancelled, err := orch.CampaignRunner().ControlCampaign(ctx, first.CampaignID, scope.SpaceID, "cancel")
	if err != nil {
		t.Fatalf("user cancel campaign: %v", err)
	}
	if cancelled.Status != string(CampaignStatusCancelled) {
		t.Fatalf("campaign must be cancelled: %+v", cancelled)
	}

	replay, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0104-cancel-replay-1", "turn-cancel-2", messageID, "exec-cancel-2", objective, "重复观察", nil)
	if err != nil {
		t.Fatalf("replay after campaign cancel: %v", err)
	}
	if replay.Created != false || replay.CampaignCreated != false || replay.GoalID != first.GoalID {
		t.Fatalf("replay after cancel must reuse the cancelled target: %+v", replay)
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 1 || campaigns != 1 {
		t.Fatalf("replay after cancel must not create goals or campaigns: goals=%d campaigns=%d", goals, campaigns)
	}
	reconciled, err := orch.CampaignRunner().ReconcileOrphanGoals(ctx, 20)
	if err != nil || reconciled != 0 {
		t.Fatalf("reconcile after cancel must not recreate work: reconciled=%d err=%v", reconciled, err)
	}

	goal, err := store.GetGoal(ctx, first.GoalID)
	if err != nil {
		t.Fatalf("load goal: %v", err)
	}
	if _, err := store.UpdateGoalStatusCAS(ctx, goal.ID, goal.Revision, interaction.EvolutionAbandoned); err != nil {
		t.Fatalf("cancel goal: %v", err)
	}
	replayAfterGoalCancel, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0104-cancel-replay-2", "turn-cancel-3", messageID, "exec-cancel-3", objective, "取消后重复观察", nil)
	if err != nil {
		t.Fatalf("replay after goal cancel: %v", err)
	}
	if replayAfterGoalCancel.Created != false || replayAfterGoalCancel.CampaignCreated != false || replayAfterGoalCancel.GoalID != first.GoalID || replayAfterGoalCancel.GoalStatus != string(interaction.EvolutionAbandoned) {
		t.Fatalf("replay after goal cancel must not resurrect the target: %+v", replayAfterGoalCancel)
	}
	if goals, campaigns := r0104GoalCounts(t, orch, store, scope.SpaceID); goals != 1 || campaigns != 1 {
		t.Fatalf("replay after goal cancel must not create goals or campaigns: goals=%d campaigns=%d", goals, campaigns)
	}

	restartedStore, err := interaction.NewPersistentEvolutionStore(orch.db)
	if err != nil {
		t.Fatalf("reopen persistent store: %v", err)
	}
	orch2 := newRSIOrchestrator(orch.db, interaction.NewReflectionService(), restartedStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch2.WireProductionEvaluator(); err != nil {
		t.Fatalf("rewire evaluator: %v", err)
	}
	replayAfterRestart, err := orch2.ObserveChatTurnWithReceipt(ctx, scope, "req-r0104-cancel-replay-3", "turn-cancel-4", messageID, "exec-cancel-4", objective, "重启后重复观察", nil)
	if err != nil {
		t.Fatalf("replay after restart: %v", err)
	}
	if replayAfterRestart.Created != false || replayAfterRestart.CampaignCreated != false || replayAfterRestart.GoalID != first.GoalID {
		t.Fatalf("replay after restart must reuse the cancelled target: %+v", replayAfterRestart)
	}
	if goals, campaigns := r0104GoalCounts(t, orch2, restartedStore, scope.SpaceID); goals != 1 || campaigns != 1 {
		t.Fatalf("replay after restart must not create goals or campaigns: goals=%d campaigns=%d", goals, campaigns)
	}
}
