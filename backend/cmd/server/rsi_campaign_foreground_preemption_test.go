package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

func TestRSICampaignPauseCarriesForegroundYieldReason(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	runner := orch.CampaignRunner()
	if runner == nil {
		t.Fatal("expected campaign runner initialized")
	}

	first, created, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID: "space-prod", Objective: "foreground yield probe one", Benefit: .8, Risk: .1, Cost: .1,
	})
	if err != nil || !created {
		t.Fatalf("enqueue first campaign: created=%t err=%v", created, err)
	}
	second, created, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID: "space-prod", Objective: "foreground yield probe two", Benefit: .7, Risk: .1, Cost: .1,
	})
	if err != nil || !created {
		t.Fatalf("enqueue second campaign: created=%t err=%v", created, err)
	}

	paused, err := runner.ControlCampaign(ctx, first.ID, first.SpaceID, "pause")
	if err != nil {
		t.Fatal(err)
	}
	if paused.Status != string(CampaignStatusPaused) {
		t.Fatalf("expected queued campaign to pause, got %+v", paused)
	}
	if paused.ForegroundReason != task_runtime.ForegroundReasonYields {
		t.Fatalf("expected foreground reason %q, got %q", task_runtime.ForegroundReasonYields, paused.ForegroundReason)
	}
	var persisted RSICampaignRecord
	if err := orch.db.Where("id = ?", first.ID).Take(&persisted).Error; err != nil {
		t.Fatal(err)
	}
	if persisted.ForegroundReason != "" {
		t.Fatalf("foreground reason must stay transient, got %+v", persisted)
	}

	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", second.ID).Update("status", string(CampaignStatusRunning)).Error; err != nil {
		t.Fatalf("prepare running campaign: %v", err)
	}
	unknown, err := runner.ControlCampaign(ctx, second.ID, second.SpaceID, "pause")
	if err != nil {
		t.Fatal(err)
	}
	if unknown.Status != string(CampaignStatusUnknown) {
		t.Fatalf("expected running campaign pause to stay unknown, got %+v", unknown)
	}
	if unknown.ForegroundReason != task_runtime.ForegroundReasonYields {
		t.Fatalf("expected running pause to carry foreground reason %q, got %q", task_runtime.ForegroundReasonYields, unknown.ForegroundReason)
	}

	third, created, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID: "space-prod", Objective: "foreground yield probe three", Benefit: .6, Risk: .1, Cost: .1,
	})
	if err != nil || !created {
		t.Fatalf("enqueue third campaign: created=%t err=%v", created, err)
	}
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/control", map[string]any{"campaignId": third.ID, "action": "pause"})
	if code != http.StatusOK {
		t.Fatalf("control endpoint status=%d body=%v", code, body)
	}
	campaign, _ := body["campaign"].(map[string]any)
	if campaign == nil || campaign["foregroundReason"] != task_runtime.ForegroundReasonYields {
		t.Fatalf("control response missing foreground reason: %v", body)
	}
	if campaign["status"] != string(CampaignStatusPaused) {
		t.Fatalf("control response status mismatch: %v", body)
	}
}
