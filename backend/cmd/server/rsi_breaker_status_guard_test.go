package main

import (
	"net/http"
	"path/filepath"
	"testing"

	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
)

func TestRSIStatusBreakersAndOpenCountPopulated(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-breaker-status.db")
	db := openTestRSIDB(t, dbPath)
	router, _ := newTestRSIRouter(db)

	statusCode, before := doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	if statusCode != http.StatusOK {
		t.Fatalf("expected status 200 before trip, got %d body=%v", statusCode, before)
	}
	if raw, present := before["openBreakerCount"]; !present || raw == nil {
		t.Fatalf("expected non-nil openBreakerCount before trip, got %v (present=%t)", raw, present)
	}
	if got := int(before["openBreakerCount"].(float64)); got != 0 {
		t.Fatalf("expected openBreakerCount=0 before trip, got %d", got)
	}
	rawBreakers, present := before["breakers"]
	if !present {
		t.Fatalf("expected breakers key present before trip, got keys=%v", before)
	}
	if arr, ok := rawBreakers.([]any); !ok || len(arr) != 0 {
		t.Fatalf("expected empty breakers slice before trip, got %#v", rawBreakers)
	}

	code, obsResp := doRSIJSON(t, router, http.MethodPost, "/api/rsi/observe", RSIObserveRequest{
		ProviderID: "core.strategy",
		Samples: []promotioncore.Observation{
			{ScopeKey: "global:strategy", Variant: promotioncore.VariantChampion, Success: false, Errored: true, Crashed: true, LatencyMs: 950},
			{ScopeKey: "global:strategy", Variant: promotioncore.VariantChampion, Success: false, Errored: true, Crashed: false, LatencyMs: 910},
			{ScopeKey: "global:strategy", Variant: promotioncore.VariantChampion, Success: false, Errored: true, Crashed: false, LatencyMs: 900},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("expected observe accepted, got code=%d body=%v", code, obsResp)
	}
	breakerState, ok := obsResp["breakerState"].(map[string]any)
	if !ok || breakerState["state"] != string(promotionlifecycle.BreakerOpen) {
		t.Fatalf("expected observe response breaker state=open, got code=%d body=%v", code, obsResp)
	}

	statusCode, after := doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	if statusCode != http.StatusOK {
		t.Fatalf("expected status 200 after trip, got %d body=%v", statusCode, after)
	}
	if raw, present := after["openBreakerCount"]; !present || raw == nil {
		t.Fatalf("expected non-nil openBreakerCount after trip, got %v (present=%t)", raw, present)
	}
	if got := int(after["openBreakerCount"].(float64)); got != 1 {
		t.Fatalf("expected openBreakerCount=1 after trip, got %d", got)
	}
	arr, ok := after["breakers"].([]any)
	if !ok || len(arr) != 1 {
		t.Fatalf("expected exactly one breaker record after trip, got %#v", after["breakers"])
	}
	record, ok := arr[0].(map[string]any)
	if !ok {
		t.Fatalf("breaker record is not an object: %#v", arr[0])
	}
	if record["state"] != string(promotionlifecycle.BreakerOpen) {
		t.Fatalf("expected persisted breaker state=open, got %#v", record)
	}
	if record["providerId"] != "core.strategy" {
		t.Fatalf("expected breaker providerId=core.strategy, got %#v", record)
	}

	restartedDB := openTestRSIDB(t, dbPath)
	restartRouter, restartOrch := newTestRSIRouter(restartedDB)
	if state, _ := restartOrch.breakerTable.State("global:strategy", "amitia.rsi", "core.strategy"); state != promotionlifecycle.BreakerOpen {
		t.Fatalf("expected open breaker recovered across restart, got %s", state)
	}
	statusCode, restarted := doRSIJSON(t, restartRouter, http.MethodGet, "/api/rsi/status", nil)
	if statusCode != http.StatusOK {
		t.Fatalf("expected restarted status 200, got %d body=%v", statusCode, restarted)
	}
	if raw, present := restarted["openBreakerCount"]; !present || raw == nil {
		t.Fatalf("expected non-nil openBreakerCount after restart, got %v (present=%t)", raw, present)
	}
	if got := int(restarted["openBreakerCount"].(float64)); got != 1 {
		t.Fatalf("expected openBreakerCount=1 after restart, got %d", got)
	}
	if arr, ok := restarted["breakers"].([]any); !ok || len(arr) != 1 {
		t.Fatalf("expected exactly one breaker record after restart, got %#v", restarted["breakers"])
	}
}
