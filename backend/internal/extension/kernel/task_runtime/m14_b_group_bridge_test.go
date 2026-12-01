//go:build rsi_experiment

package task_runtime_test

import (
	"testing"

	"github.com/u-ai/backend/internal/continuity"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

func TestM14BS03CampaignContractParity(t *testing.T) {
	cases := []struct {
		campaignID string
		stageIndex int
		attempt    int
	}{
		{"cmp-0f1e2d3c4b5a69788796a5b4", 0, 1},
		{"cmp-0f1e2d3c4b5a69788796a5b4", 4, 2},
		{"cmp-ffffffffffffffffffffffff", 17, 9},
	}
	for _, item := range cases {
		want, wantErr := continuity.CampaignStageTaskRunID(item.campaignID, item.stageIndex, item.attempt)
		got, gotErr := task_runtime.DefaultCampaignStageTaskRunID(item.campaignID, item.stageIndex, item.attempt)
		if (wantErr != nil) != (gotErr != nil) {
			t.Fatalf("阶段任务 ID 的错误行为与 continuity 不一致: want=%v got=%v", wantErr, gotErr)
		}
		if wantErr != nil {
			continue
		}
		if want != got {
			t.Fatalf("阶段任务 ID 与 continuity 不一致: %s != %s", got, want)
		}
	}
	invalid := []struct {
		campaignID string
		stageIndex int
		attempt    int
	}{
		{"run-100", 0, 1},
		{"", 0, 1},
		{"cmp-0f1e2d3c4b5a69788796a5b4", -1, 1},
		{"cmp-0f1e2d3c4b5a69788796a5b4", 0, 0},
	}
	for _, item := range invalid {
		if _, err := task_runtime.DefaultCampaignStageTaskRunID(item.campaignID, item.stageIndex, item.attempt); err == nil {
			t.Fatalf("非法输入 %+v 必须报错", item)
		}
		if _, err := continuity.CampaignStageTaskRunID(item.campaignID, item.stageIndex, item.attempt); err == nil {
			t.Fatalf("非法输入 %+v 在 continuity 侧也应报错", item)
		}
	}
	if task_runtime.StageTaskRunIDPrefix != continuity.CampaignStageIDPrefix {
		t.Fatalf("阶段任务 ID 前缀漂移: %s != %s", task_runtime.StageTaskRunIDPrefix, continuity.CampaignStageIDPrefix)
	}
	if task_runtime.CampaignRunIDPrefix != continuity.CampaignIDPrefix {
		t.Fatalf("Campaign 前缀漂移: %s != %s", task_runtime.CampaignRunIDPrefix, continuity.CampaignIDPrefix)
	}
	states := map[task_runtime.CampaignStageState]continuity.StageState{
		task_runtime.CampaignStageQueued:              continuity.StageQueued,
		task_runtime.CampaignStageRunning:             continuity.StageRunning,
		task_runtime.CampaignStagePaused:              continuity.StagePaused,
		task_runtime.CampaignStageNeedsReconciliation: continuity.StageNeedsReconciliation,
		task_runtime.CampaignStageCancelled:           continuity.StageCancelled,
		task_runtime.CampaignStageSucceeded:           continuity.StageSucceeded,
		task_runtime.CampaignStageFailed:              continuity.StageFailed,
	}
	for local, remote := range states {
		if string(local) != string(remote) {
			t.Fatalf("阶段状态与 continuity 漂移: %s != %s", local, remote)
		}
		if local.Terminal() != continuity.StageTerminal(remote) {
			t.Fatalf("阶段终态语义与 continuity 漂移: %s", local)
		}
		if local.NeedsHuman() != continuity.StageNeedsHuman(remote) {
			t.Fatalf("阶段人工语义与 continuity 漂移: %s", local)
		}
	}
	status, err := continuity.RunStatusForStage(continuity.StageNeedsReconciliation)
	if err != nil {
		t.Fatalf("continuity 阶段映射失败: %v", err)
	}
	if status != task_runtime.RunStatusRecoveryRequired {
		t.Fatalf("needs_reconciliation 必须映射到 recovery_required，实际 %s", status)
	}
	decision, err := task_runtime.DecideCampaignReconciliation(task_runtime.CampaignReconcileEvidence{State: task_runtime.CampaignReconcileAmbiguous})
	if err != nil {
		t.Fatalf("核对判定失败: %v", err)
	}
	if string(decision.Stage) != string(continuity.StageNeedsReconciliation) || decision.RunStatus != status {
		t.Fatalf("核对判定与 continuity 契约不一致: %+v", decision)
	}
}
