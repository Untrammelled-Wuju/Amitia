package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func enqueueRetryTestCampaign(t *testing.T, runner *RSICampaignRunner, objective string) RSICampaignRecord {
	t.Helper()
	rec, created, err := runner.EnqueueOpportunitySignal(context.Background(), RSIOpportunitySignal{
		SpaceID:   "space-prod",
		Objective: objective,
		Benefit:   0.5,
		Risk:      0.1,
		Cost:      0.1,
	})
	if err != nil || !created {
		t.Fatalf("enqueue retry test campaign %q: created=%t err=%v", objective, created, err)
	}
	return rec
}

func TestRSICampaignRetryResetsFailedAndUnknownCampaigns(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	runner := orch.CampaignRunner()
	rec := enqueueRetryTestCampaign(t, runner, "retry failed and unknown campaigns")

	for _, status := range []RSICampaignStatus{CampaignStatusFailed, CampaignStatusUnknown} {
		t.Run(string(status), func(t *testing.T) {
			if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{
				"status":               string(status),
				"phase":                string(CampaignPhaseBuild),
				"attempt":              5,
				"consecutive_failures": 3,
				"lease_id":             "lease-stale",
				"lease_owner":          "continuity-worker",
				"last_error":           "original failure text",
			}).Error; err != nil {
				t.Fatalf("seed %s campaign: %v", status, err)
			}
			retried, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
			if err != nil {
				t.Fatalf("retry %s campaign: %v", status, err)
			}
			if retried.Status != string(CampaignStatusQueued) || retried.Attempt != 0 || retried.ConsecutiveFailures != 0 {
				t.Fatalf("retry must reset counters: %+v", retried)
			}
			if retried.LeaseID != "" || retried.LeaseOwner != "" || retried.LastError != "" {
				t.Fatalf("retry must clear lease and error: %+v", retried)
			}
			if retried.Phase != string(CampaignPhaseBuild) {
				t.Fatalf("retry must preserve the interrupted phase: %+v", retried)
			}
			var stored RSICampaignRecord
			if err := orch.db.Where("id = ?", rec.ID).Take(&stored).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Status != string(CampaignStatusQueued) || stored.Attempt != 0 || stored.ConsecutiveFailures != 0 {
				t.Fatalf("retry counters were not persisted: %+v", stored)
			}
			if stored.LeaseID != "" || stored.LeaseOwner != "" || stored.LastError != "" {
				t.Fatalf("retry lease/error were not persisted: %+v", stored)
			}
			if stored.Revision != retried.Revision {
				t.Fatalf("returned revision %d does not match stored %d", retried.Revision, stored.Revision)
			}
		})
	}
}

func TestRSICampaignRetryQueuedIsIdempotent(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	runner := orch.CampaignRunner()
	rec := enqueueRetryTestCampaign(t, runner, "retry queued campaign twice")

	before, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
	if err != nil {
		t.Fatalf("first retry of queued campaign: %v", err)
	}
	if before.Status != string(CampaignStatusQueued) || before.Revision != rec.Revision {
		t.Fatalf("queued retry must not change state or revision: got=%+v wantRevision=%d", before, rec.Revision)
	}
	after, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
	if err != nil {
		t.Fatalf("second retry of queued campaign: %v", err)
	}
	if after.Revision != before.Revision || after.UpdatedAt != before.UpdatedAt {
		t.Fatalf("queued retry is not idempotent: before=%+v after=%+v", before, after)
	}
	var stored RSICampaignRecord
	if err := orch.db.Where("id = ?", rec.ID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Revision != rec.Revision || stored.UpdatedAt != rec.UpdatedAt {
		t.Fatalf("idempotent retry wrote to storage: stored=%+v original=%+v", stored, rec)
	}
}

func TestRSICampaignRetryRejectsNonRetryableStatuses(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	ctx := context.Background()
	runner := orch.CampaignRunner()

	statuses := []RSICampaignStatus{
		CampaignStatusRunning,
		CampaignStatusWaitingApproval,
		CampaignStatusCompleted,
		CampaignStatusCancelled,
		CampaignStatusAppliedUnverified,
		CampaignStatusPaused,
	}
	for index, status := range statuses {
		t.Run(string(status), func(t *testing.T) {
			rec := enqueueRetryTestCampaign(t, runner, fmt.Sprintf("reject retry status %s %d", status, index))
			if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Update("status", string(status)).Error; err != nil {
				t.Fatalf("seed %s campaign: %v", status, err)
			}
			_, err := runner.ControlCampaign(ctx, rec.ID, rec.SpaceID, "retry")
			if err == nil || !strings.Contains(err.Error(), "rsi campaign: cannot retry status "+string(status)) {
				t.Fatalf("expected retry rejection for %s, got %v", status, err)
			}
			var stored RSICampaignRecord
			if err := orch.db.Where("id = ?", rec.ID).Take(&stored).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Status != string(status) || stored.Revision != rec.Revision {
				t.Fatalf("rejected retry must not mutate campaign: stored=%+v original=%+v", stored, rec)
			}
		})
	}
}

func TestRSICampaignRetryControlEndpointContract(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	rec := enqueueRetryTestCampaign(t, runner, "retry endpoint contract")
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{
		"status":               string(CampaignStatusFailed),
		"attempt":              5,
		"consecutive_failures": 3,
		"lease_id":             "lease-stale",
		"last_error":           "promotion binding rejected",
	}).Error; err != nil {
		t.Fatal(err)
	}

	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/control", map[string]any{"campaignId": rec.ID, "action": "retry"})
	if code != http.StatusOK {
		t.Fatalf("retry endpoint status=%d body=%v", code, body)
	}
	campaign, ok := body["campaign"].(map[string]any)
	if !ok || campaign["status"] != string(CampaignStatusQueued) {
		t.Fatalf("retry endpoint response missing requeued campaign: %v", body)
	}
	if campaign["attempt"] != float64(0) || campaign["consecutiveFailures"] != float64(0) {
		t.Fatalf("retry endpoint response counters were not reset: %v", campaign)
	}
	if leaseID, present := campaign["leaseId"]; present && leaseID != "" {
		t.Fatalf("retry endpoint response lease was not cleared: %v", campaign)
	}
	firstRevision := int64(campaign["revision"].(float64))

	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/control", map[string]any{"campaignId": rec.ID, "action": "retry"})
	if code != http.StatusOK {
		t.Fatalf("idempotent retry endpoint status=%d body=%v", code, body)
	}
	campaign, ok = body["campaign"].(map[string]any)
	if !ok || int64(campaign["revision"].(float64)) != firstRevision {
		t.Fatalf("idempotent retry changed revision: %v", body)
	}

	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Update("status", string(CampaignStatusRunning)).Error; err != nil {
		t.Fatal(err)
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/campaigns/control", map[string]any{"campaignId": rec.ID, "action": "retry"})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["error"]), "rsi campaign: cannot retry status "+string(CampaignStatusRunning)) {
		t.Fatalf("illegal retry must return raw rejection: code=%d body=%v", code, body)
	}
}
