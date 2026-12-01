package continuity

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

func TestCampaignIDDeterministic(t *testing.T) {
	first, err := CampaignID("space-1", "char-1", "req-1")
	if err != nil {
		t.Fatalf("campaign id: %v", err)
	}
	second, err := CampaignID("space-1", "char-1", "req-1")
	if err != nil {
		t.Fatalf("campaign id: %v", err)
	}
	if first != second {
		t.Fatalf("campaign id not deterministic: %s != %s", first, second)
	}
	if !strings.HasPrefix(first, CampaignIDPrefix) || len(first) != len(CampaignIDPrefix)+24 {
		t.Fatalf("campaign id shape=%s", first)
	}
	other, err := CampaignID("space-1", "char-1", "req-2")
	if err != nil {
		t.Fatalf("campaign id: %v", err)
	}
	if other == first {
		t.Fatal("different request must yield different campaign id")
	}
}

func TestCampaignIDRejectsIncompleteInput(t *testing.T) {
	if _, err := CampaignID("", "char-1", "req-1"); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("empty space: %v", err)
	}
	if _, err := CampaignID("space-1", " ", "req-1"); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("empty character: %v", err)
	}
	if _, err := CampaignID("space-1", "char-1", ""); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("empty request: %v", err)
	}
}

func TestCampaignStageTaskRunIDDeterministic(t *testing.T) {
	campaign, err := CampaignID("space-1", "char-1", "req-1")
	if err != nil {
		t.Fatal(err)
	}
	first, err := CampaignStageTaskRunID(campaign, 2, 1)
	if err != nil {
		t.Fatalf("stage id: %v", err)
	}
	second, err := CampaignStageTaskRunID(campaign, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("stage id not deterministic: %s != %s", first, second)
	}
	if !strings.HasPrefix(first, CampaignStageIDPrefix) {
		t.Fatalf("stage id prefix=%s", first)
	}
	retry, err := CampaignStageTaskRunID(campaign, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if retry == first {
		t.Fatal("attempt must change stage task run id")
	}
	nextStage, err := CampaignStageTaskRunID(campaign, 3, 1)
	if err != nil {
		t.Fatal(err)
	}
	if nextStage == first {
		t.Fatal("stage index must change stage task run id")
	}
}

func TestCampaignStageTaskRunIDRejectsInvalidInput(t *testing.T) {
	if _, err := CampaignStageTaskRunID("not-a-campaign", 0, 1); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("bad campaign: %v", err)
	}
	campaign, _ := CampaignID("space-1", "char-1", "req-1")
	if _, err := CampaignStageTaskRunID(campaign, -1, 1); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("negative stage: %v", err)
	}
	if _, err := CampaignStageTaskRunID(campaign, 0, 0); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("zero attempt: %v", err)
	}
}

func TestCampaignStageStateMapsToRunStatus(t *testing.T) {
	cases := map[StageState]task_runtime.TaskRunStatus{
		StageQueued:              task_runtime.RunStatusQueued,
		StageRunning:             task_runtime.RunStatusRunning,
		StagePaused:              task_runtime.RunStatusPaused,
		StageNeedsReconciliation: task_runtime.RunStatusRecoveryRequired,
		StageCancelled:           task_runtime.RunStatusCancelled,
		StageSucceeded:           task_runtime.RunStatusSucceeded,
		StageFailed:              task_runtime.RunStatusFailed,
	}
	for state, want := range cases {
		got, err := RunStatusForStage(state)
		if err != nil {
			t.Fatalf("state %s: %v", state, err)
		}
		if got != want {
			t.Fatalf("state %s → %s want %s", state, got, want)
		}
	}
	if _, err := RunStatusForStage(StageState("unknown")); !errors.Is(err, ErrCampaignStage) {
		t.Fatalf("unknown stage: %v", err)
	}
}

func TestCampaignStageForRunStatusCoversEveryStatus(t *testing.T) {
	cases := map[task_runtime.TaskRunStatus]StageState{
		task_runtime.RunStatusCreated:            StageQueued,
		task_runtime.RunStatusQueued:             StageQueued,
		task_runtime.RunStatusStarting:           StageRunning,
		task_runtime.RunStatusRunning:            StageRunning,
		task_runtime.RunStatusResuming:           StageRunning,
		task_runtime.RunStatusCheckpointing:      StagePaused,
		task_runtime.RunStatusPausing:            StagePaused,
		task_runtime.RunStatusPaused:             StagePaused,
		task_runtime.RunStatusRecoveryRequired:   StageNeedsReconciliation,
		task_runtime.RunStatusManualIntervention: StageNeedsReconciliation,
		task_runtime.RunStatusCancelling:         StageCancelled,
		task_runtime.RunStatusCancelled:          StageCancelled,
		task_runtime.RunStatusSucceeded:          StageSucceeded,
		task_runtime.RunStatusFailed:             StageFailed,
		task_runtime.RunStatusTimedOut:           StageFailed,
	}
	for status, want := range cases {
		got, err := StageForRunStatus(status)
		if err != nil {
			t.Fatalf("status %s: %v", status, err)
		}
		if got != want {
			t.Fatalf("status %s → %s want %s", status, got, want)
		}
	}
	if _, err := StageForRunStatus(task_runtime.TaskRunStatus("unknown")); !errors.Is(err, ErrCampaignStage) {
		t.Fatalf("unknown status: %v", err)
	}
}

func TestCampaignStageTerminalAndHuman(t *testing.T) {
	for _, state := range []StageState{StageCancelled, StageSucceeded, StageFailed} {
		if !StageTerminal(state) {
			t.Fatalf("%s must be terminal", state)
		}
	}
	for _, state := range []StageState{StageQueued, StageRunning, StagePaused, StageNeedsReconciliation} {
		if StageTerminal(state) {
			t.Fatalf("%s must not be terminal", state)
		}
	}
	if !StageNeedsHuman(StageNeedsReconciliation) {
		t.Fatal("needs_reconciliation must require human")
	}
	if StageNeedsHuman(StageFailed) {
		t.Fatal("failed must not require human")
	}
}

func TestCampaignBaselineValidateAndMatch(t *testing.T) {
	if err := (BaselineRevision{}).Validate(); !errors.Is(err, ErrCampaignInput) {
		t.Fatalf("empty baseline: %v", err)
	}
	baseline := BaselineRevision{Generation: 3, CheckpointVersion: 7, DefinitionFingerprint: "fp-1"}
	current := BaselineRevision{Generation: 3, CheckpointVersion: 7, DefinitionFingerprint: "fp-1"}
	if err := BaselineMatches(current, baseline); err != nil {
		t.Fatalf("match: %v", err)
	}
	if err := BaselineMatches(BaselineRevision{Generation: 4, CheckpointVersion: 7, DefinitionFingerprint: "fp-1"}, baseline); !errors.Is(err, ErrCampaignStage) {
		t.Fatalf("generation drift: %v", err)
	}
	if err := BaselineMatches(BaselineRevision{Generation: 3, CheckpointVersion: 8, DefinitionFingerprint: "fp-1"}, baseline); !errors.Is(err, ErrCampaignStage) {
		t.Fatalf("checkpoint drift: %v", err)
	}
	if err := BaselineMatches(BaselineRevision{Generation: 3, CheckpointVersion: 7, DefinitionFingerprint: "fp-2"}, baseline); !errors.Is(err, ErrCampaignStage) {
		t.Fatalf("fingerprint drift: %v", err)
	}
}

func TestCampaignWindowValidateAndWithin(t *testing.T) {
	if err := (Window{}).Validate(); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("zero window: %v", err)
	}
	start := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	if err := (Window{StartAt: start, EndAt: start}).Validate(); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("inverted window: %v", err)
	}
	w := Window{StartAt: start, EndAt: start.Add(2 * time.Hour)}
	if err := w.Within(start.Add(-time.Minute)); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("before window: %v", err)
	}
	if err := w.Within(start.Add(time.Hour)); err != nil {
		t.Fatalf("inside window: %v", err)
	}
	if err := w.Within(start.Add(3 * time.Hour)); !errors.Is(err, ErrCampaignWindow) {
		t.Fatalf("after window: %v", err)
	}
}

func TestCampaignLeaseUsable(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	if err := LeaseUsable("lease-1", "lease-1", now.Add(time.Minute), now); err != nil {
		t.Fatalf("usable lease: %v", err)
	}
	if err := LeaseUsable("lease-2", "lease-1", now.Add(time.Minute), now); !errors.Is(err, ErrCampaignLease) {
		t.Fatalf("mismatched lease: %v", err)
	}
	if err := LeaseUsable("lease-1", "lease-1", now.Add(-time.Second), now); !errors.Is(err, ErrCampaignLease) {
		t.Fatalf("expired lease: %v", err)
	}
	if err := LeaseUsable("", "lease-1", now.Add(time.Minute), now); !errors.Is(err, ErrCampaignLease) {
		t.Fatalf("empty lease: %v", err)
	}
	if err := LeaseUsable("lease-1", "lease-1", now, now); !errors.Is(err, ErrCampaignLease) {
		t.Fatalf("lease expiring now: %v", err)
	}
}

func TestCampaignStageBindingValidation(t *testing.T) {
	if err := ValidateStageBinding(CampaignBindingTaskRun, CampaignBindingRoleExec); err != nil {
		t.Fatalf("valid binding: %v", err)
	}
	if err := ValidateStageBinding("request", CampaignBindingRoleExec); !errors.Is(err, ErrCampaignBinding) {
		t.Fatalf("wrong binding type: %v", err)
	}
	if err := ValidateStageBinding(CampaignBindingTaskRun, "parent"); !errors.Is(err, ErrCampaignBinding) {
		t.Fatalf("wrong role: %v", err)
	}
}
