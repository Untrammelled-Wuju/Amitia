package main

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/workspace"
)

func newR0105Fixture(t *testing.T) (*interaction.EvolutionStore, *rsiOrchestrator) {
	t.Helper()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-r0105.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	orch.SetResearchGateway(resolutionAwareResearchGateway{})
	return evoStore, orch
}

func r0105Router(orch *rsiOrchestrator) (*gin.Engine, *auth.ActorContext) {
	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-r0105"),
		DeviceID:      runtimeidentity.DeviceID("device-r0105"),
		SessionID:     "session-r0105",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("actorContext", actor)
		c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		c.Next()
	})
	registerRSIRoutes(router.Group("/api"), &AppServices{RSIRuntime: orch})
	return router, actor
}

func TestRSIR0105IngressReceiptAcceptedIdempotentAndStatusReflectsSameGoal(t *testing.T) {
	ctx := context.Background()
	evoStore, orch := newR0105Fixture(t)
	orch.autoEvolveEnabled.Store(true)
	scope := interaction.InteractionScope{SpaceID: "space-r0105", CharacterID: "char-r0105", ConversationID: "conv-r0105"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"

	receipt, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0105-ok", "turn-r0105-ok", "msg-r0105-ok", "exec-r0105-ok", objective, "我已记下这个目标", nil)
	if err != nil {
		t.Fatalf("observe with receipt: %v", err)
	}
	if receipt.Status != EvolutionReceiptAccepted || !receipt.Queued || !receipt.Created || !receipt.CampaignCreated {
		t.Fatalf("first accepted receipt must be created and queued: %+v", receipt)
	}
	if receipt.GoalID == "" || receipt.CampaignID == "" || receipt.GoalStatus != string(interaction.EvolutionProposed) || receipt.CampaignStatus != string(CampaignStatusQueued) {
		t.Fatalf("accepted receipt must reference persisted goal/campaign: %+v", receipt)
	}
	if receipt.TargetKind != interaction.EvolutionTargetKindSkill || receipt.TargetID != RSIEvolutionTargetCoding {
		t.Fatalf("accepted receipt must carry resolved target: %+v", receipt)
	}

	goals, err := evoStore.ListGoals(ctx, "space-r0105", "", 20, 0)
	if err != nil || len(goals) != 1 || goals[0].ID != receipt.GoalID || goals[0].Status != interaction.EvolutionProposed {
		t.Fatalf("receipt goal must match persisted proposed goal: %+v err=%v", goals, err)
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(ctx, "space-r0105", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].ID != receipt.CampaignID || campaigns[0].GoalID != receipt.GoalID {
		t.Fatalf("receipt campaign must match the single queued campaign: %+v total=%d err=%v", campaigns, total, err)
	}

	repeat, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0105-ok", "turn-r0105-ok", "msg-r0105-ok", "exec-r0105-ok", objective, "重复观察", nil)
	if err != nil {
		t.Fatalf("repeat observe with receipt: %v", err)
	}
	if repeat.Created || repeat.CampaignCreated {
		t.Fatalf("duplicate message must not create a second receipt payload: %+v", repeat)
	}
	if repeat.GoalID != receipt.GoalID || repeat.CampaignID != receipt.CampaignID || repeat.Status != EvolutionReceiptAccepted || !repeat.Queued {
		t.Fatalf("duplicate message must reuse the same goal/campaign: first=%+v repeat=%+v", receipt, repeat)
	}
	_, total, err = orch.CampaignRunner().ListCampaigns(ctx, "space-r0105", 20, 0)
	if err != nil || total != 1 {
		t.Fatalf("duplicate message must not enqueue a second campaign: total=%d err=%v", total, err)
	}

	status, err := orch.Status(ctx, "space-r0105")
	if err != nil {
		t.Fatalf("status query: %v", err)
	}
	foundGoal := false
	for _, goal := range status.Goals {
		if goal.ID == receipt.GoalID && goal.Status == interaction.EvolutionProposed {
			foundGoal = true
		}
	}
	if !foundGoal {
		t.Fatalf("rsi.status must expose the receipt goal: goals=%+v receipt=%+v", status.Goals, receipt)
	}

	router, _ := r0105Router(orch)
	code, body := doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/rsi/status code=%d body=%v", code, body)
	}
	statusGoals, _ := body["goals"].([]any)
	foundHTTPGoal := false
	for _, raw := range statusGoals {
		goal, _ := raw.(map[string]any)
		if goal["id"] == receipt.GoalID && goal["status"] == string(interaction.EvolutionProposed) {
			foundHTTPGoal = true
		}
	}
	if !foundHTTPGoal {
		t.Fatalf("HTTP rsi.status must reflect the same goal id: %v receipt=%+v", body, receipt)
	}
	code, body = doRSIJSON(t, router, http.MethodGet, "/api/rsi/campaigns?limit=20&offset=0", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/rsi/campaigns code=%d body=%v", code, body)
	}
	httpCampaigns, _ := body["campaigns"].([]any)
	foundHTTPCampaign := false
	for _, raw := range httpCampaigns {
		campaign, _ := raw.(map[string]any)
		if campaign["id"] == receipt.CampaignID && campaign["goalId"] == receipt.GoalID && campaign["status"] == string(CampaignStatusQueued) {
			foundHTTPCampaign = true
		}
	}
	if !foundHTTPCampaign {
		t.Fatalf("HTTP campaigns must reflect the same campaign: %v receipt=%+v", body, receipt)
	}

	result := &interaction.OrchestrationResult{Outcome: interaction.OutcomeCompleted}
	applyOwnedIngressEvolutionReceipt(result, receipt)
	extensions, ok := result.Extensions["evolutionReceipt"].(EvolutionIngressReceipt)
	if !ok || extensions.GoalID != receipt.GoalID || extensions.CampaignID != receipt.CampaignID || extensions.Status != EvolutionReceiptAccepted {
		t.Fatalf("ingress extension must carry the typed receipt: %+v", result.Extensions)
	}
	plain := &interaction.OrchestrationResult{Outcome: interaction.OutcomeCompleted}
	applyOwnedIngressEvolutionReceipt(plain, EvolutionIngressReceipt{Status: EvolutionReceiptPendingTarget})
	if len(plain.Extensions) != 0 {
		t.Fatalf("receipt without a real goal must not extend the response: %+v", plain.Extensions)
	}
	applyOwnedIngressEvolutionReceipt(nil, receipt)
}

func TestRSIR0105IngressReceiptAutoEvolveDisabledStillQueuedAndPendingTarget(t *testing.T) {
	ctx := context.Background()
	evoStore, orch := newR0105Fixture(t)
	if orch.IsAutoEvolveEnabled() {
		t.Fatal("fixture must start with auto evolve disabled")
	}
	scope := interaction.InteractionScope{SpaceID: "space-r0105", CharacterID: "char-r0105", ConversationID: "conv-r0105"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"

	receipt, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0105-disabled", "turn-r0105-disabled", "msg-r0105-disabled", "exec-r0105-disabled", objective, "我已记下这个目标", nil)
	if err != nil {
		t.Fatalf("observe disabled: %v", err)
	}
	if receipt.Status != EvolutionReceiptAutoEvolveDisabled || receipt.DeferCode != "auto_evolve_disabled" {
		t.Fatalf("disabled receipt must report auto_evolve_disabled defer code: %+v", receipt)
	}
	if !receipt.Queued || receipt.CampaignID == "" || receipt.CampaignStatus != string(CampaignStatusQueued) {
		t.Fatalf("disabled receipt must still reflect a real queued campaign: %+v", receipt)
	}
	queued, err := orch.CampaignRunner().ListQueuedCampaigns(ctx, 20)
	if err != nil || len(queued) != 1 || queued[0].ID != receipt.CampaignID {
		t.Fatalf("campaign must remain queued while auto evolve is disabled: %+v err=%v", queued, err)
	}
	step, err := orch.CampaignRunner().StepCampaign(ctx, receipt.CampaignID, "space-r0105", RSICampaignStepOptions{})
	if err != nil || !step.Deferred || step.DeferCode != "auto_evolve_disabled" || step.Campaign.Attempt != 0 {
		t.Fatalf("disabled campaign must defer with auto_evolve_disabled and stay untouched: step=%+v err=%v", step, err)
	}
	stored, err := evoStore.GetGoal(ctx, receipt.GoalID)
	if err != nil || stored.Status != interaction.EvolutionProposed {
		t.Fatalf("disabled goal must stay persisted and proposed: %+v err=%v", stored, err)
	}

	pending, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0105-pending", "turn-r0105-pending", "msg-r0105-pending", "exec-r0105-pending", "我想改进一些难以名状的东西，开启自我进化", "好的", nil)
	if err != nil {
		t.Fatalf("observe pending: %v", err)
	}
	if pending.Status != EvolutionReceiptPendingTarget || pending.CampaignID != "" || pending.Queued || pending.GoalStatus != string(interaction.EvolutionPendingTarget) {
		t.Fatalf("unresolved objective must be reported as pending_target without campaign: %+v", pending)
	}
	if _, total, listErr := orch.CampaignRunner().ListCampaigns(ctx, "space-r0105", 20, 0); listErr != nil || total != 1 {
		t.Fatalf("pending_target must not enqueue research: total=%d err=%v", total, listErr)
	}
	goals, err := evoStore.ListGoals(ctx, "space-r0105", "", 20, 0)
	if err != nil || len(goals) != 2 {
		t.Fatalf("expected one resolved and one pending goal: %+v err=%v", goals, err)
	}

	orch.autoEvolveEnabled.Store(true)
	enabledStep, err := orch.CampaignRunner().StepCampaign(ctx, receipt.CampaignID, "space-r0105", RSICampaignStepOptions{})
	if err != nil {
		t.Fatalf("enabled step: %v", err)
	}
	if enabledStep.DeferCode == "auto_evolve_disabled" {
		t.Fatalf("enabled auto evolve must not defer with auto_evolve_disabled: %+v", enabledStep)
	}
}

func TestRSIR0105ReceiptStatusMappingCoversLifecycle(t *testing.T) {
	cases := []struct {
		campaignStatus  string
		autoEvolveOn    bool
		expectedReceipt string
	}{
		{string(CampaignStatusQueued), true, EvolutionReceiptAccepted},
		{string(CampaignStatusQueued), false, EvolutionReceiptAutoEvolveDisabled},
		{string(CampaignStatusRunning), true, EvolutionReceiptRunning},
		{string(CampaignStatusFailed), true, EvolutionReceiptFailed},
		{string(CampaignStatusWaitingApproval), true, EvolutionReceiptWaitingApproval},
		{string(CampaignStatusCompleted), true, EvolutionReceiptApplied},
		{string(CampaignStatusAppliedUnverified), true, EvolutionReceiptApplied},
		{string(CampaignStatusPaused), true, EvolutionReceiptPaused},
		{string(CampaignStatusCancelled), true, EvolutionReceiptCancelled},
		{string(CampaignStatusUnknown), true, EvolutionReceiptUnknown},
	}
	for _, tc := range cases {
		if got := evolutionReceiptCampaignStatus(tc.campaignStatus, tc.autoEvolveOn); got != tc.expectedReceipt {
			t.Fatalf("campaign status %s autoEvolve=%t mapped to %q, want %q", tc.campaignStatus, tc.autoEvolveOn, got, tc.expectedReceipt)
		}
	}
}

func TestRSIR0105ClientDisconnectDoesNotCancelPersistedCampaign(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	evoStore, orch := newR0105Fixture(t)
	scope := interaction.InteractionScope{SpaceID: "space-r0105", CharacterID: "char-r0105", ConversationID: "conv-r0105"}
	objective := "以后持续研究如何提高编程能力，开启自我进化"

	receipt, err := orch.ObserveChatTurnWithReceipt(ctx, scope, "req-r0105-disconnect", "turn-r0105-disconnect", "msg-r0105-disconnect", "exec-r0105-disconnect", objective, "我已记下这个目标", nil)
	if err != nil {
		t.Fatalf("observe before disconnect: %v", err)
	}
	cancel()

	queued, err := orch.CampaignRunner().ListQueuedCampaigns(context.Background(), 20)
	if err != nil || len(queued) != 1 || queued[0].ID != receipt.CampaignID || queued[0].GoalID != receipt.GoalID {
		t.Fatalf("client disconnect must not remove the persisted campaign: %+v err=%v", queued, err)
	}
	goals, err := evoStore.ListGoals(context.Background(), "space-r0105", "", 20, 0)
	if err != nil || len(goals) != 1 || goals[0].ID != receipt.GoalID || goals[0].Status != interaction.EvolutionProposed {
		t.Fatalf("client disconnect must not roll back the persisted goal: %+v err=%v", goals, err)
	}
	reconciled, err := orch.CampaignRunner().ReconcileOrphanGoals(context.Background(), 20)
	if err != nil || reconciled != 0 {
		t.Fatalf("persisted campaign must not need orphan reconciliation after disconnect: reconciled=%d err=%v", reconciled, err)
	}

	lostResponse, err := orch.ObserveChatTurnWithReceipt(context.Background(), scope, "req-r0105-disconnect", "turn-r0105-disconnect", "msg-r0105-disconnect", "exec-r0105-disconnect", objective, "回复丢失", nil)
	if err != nil {
		t.Fatalf("observe after lost response: %v", err)
	}
	if lostResponse.GoalID != receipt.GoalID || lostResponse.CampaignID != receipt.CampaignID {
		t.Fatalf("lost response must not duplicate goal/campaign: first=%+v second=%+v", receipt, lostResponse)
	}
	if lostResponse.Status == "" {
		t.Fatalf("receipt status must never be invented: %+v", lostResponse)
	}
}
