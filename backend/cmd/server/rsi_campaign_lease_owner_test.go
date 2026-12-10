package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRSICampaignLeaseOwnerIsRunnerSpecific(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	if !strings.HasPrefix(runner.leaseOwner, "rsi-") || strings.TrimSpace(runner.leaseOwner) == "" {
		t.Fatalf("lease owner must identify the runner process: %q", runner.leaseOwner)
	}
	if runner.leaseDuration <= 0 {
		t.Fatalf("lease duration must be positive: %s", runner.leaseDuration)
	}
}

func TestRSICampaignLeaseHeartbeatRenewsLongSteps(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	runner.leaseDuration = 200 * time.Millisecond

	release := make(chan struct{})
	runner.research = func(_ context.Context, rec RSICampaignRecord) (RSICampaignResearchResult, error) {
		select {
		case <-release:
		case <-time.After(3 * time.Second):
		}
		return testResearchResult(rec)
	}
	rec := newSchedulerTestCampaign(t, runner, "space-lease-heartbeat", "long research")

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = runner.StepCampaign(context.Background(), rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	}()

	var initial time.Time
	renewed := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		stored := loadSchedulerCampaign(t, orch, rec.ID)
		if stored.Status != string(CampaignStatusRunning) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if stored.LeaseOwner != runner.leaseOwner {
			t.Fatalf("lease owner mismatch: %q want %q", stored.LeaseOwner, runner.leaseOwner)
		}
		if initial.IsZero() {
			initial = stored.LeaseExpiresAt
		} else if stored.LeaseExpiresAt.After(initial.Add(80 * time.Millisecond)) {
			renewed = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(release)
	wg.Wait()
	if !renewed {
		t.Fatal("long running step must renew its lease while running")
	}
}
