//go:build rsi_replay && rsi_workflow

package acquisition

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func replaySkill(id string, effect WorkflowEffect) SkillNode {
	return SkillNode{
		Auth:   SkillAuth{SkillID: id, Scope: "workspace:sample", Permissions: []string{"file.read"}, Authorized: true},
		Effect: effect,
	}
}

func replayPlan(t *testing.T) WorkflowPlan {
	t.Helper()
	plan, err := ComposeSkills(context.Background(), replaySkill("collect", WorkflowRead), replaySkill("publish-note", WorkflowWrite))
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	return plan
}

func replayInvoker(failOn string, calls *[]string) NodeInvoker {
	return NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		*calls = append(*calls, node.ID)
		if node.ID == failOn {
			return "", errors.New("sub capability failed")
		}
		return "receipt-" + node.ID, nil
	})
}

func TestSkillReplayComposesTwoSkills(t *testing.T) {
	plan := replayPlan(t)
	if len(plan.Steps) != 2 || plan.Steps[1].Node.ID != "publish-note" {
		t.Fatalf("plan=%+v", plan)
	}
	if !reflect.DeepEqual(plan.Steps[1].Deps, []string{"collect"}) {
		t.Fatalf("deps=%v", plan.Steps[1].Deps)
	}
	t.Logf("m08-s11 compose steps=2 order=collect,publish-note")
}

func TestSkillReplayRejectsUnauthorizedSkill(t *testing.T) {
	second := replaySkill("publish-note", WorkflowWrite)
	second.Auth.Authorized = false
	if _, err := ComposeSkills(context.Background(), replaySkill("collect", WorkflowRead), second); !errors.Is(err, ErrReplayUnauthorized) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s11 unauthorized rejected=true")
}

func TestSkillReplayRejectsCrossScope(t *testing.T) {
	second := replaySkill("publish-note", WorkflowWrite)
	second.Auth.Scope = "workspace:other"
	if _, err := ComposeSkills(context.Background(), replaySkill("collect", WorkflowRead), second); !errors.Is(err, ErrReplayUnauthorized) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s11 cross_scope rejected=true")
}

func TestSkillReplayRejectsSameSkillTwice(t *testing.T) {
	if _, err := ComposeSkills(context.Background(), replaySkill("collect", WorkflowRead), replaySkill("collect", WorkflowWrite)); !errors.Is(err, ErrReplayInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s11 duplicate_skill rejected=true")
}

func TestSkillReplayRequiresPermissions(t *testing.T) {
	second := replaySkill("publish-note", WorkflowWrite)
	second.Auth.Permissions = nil
	if _, err := ComposeSkills(context.Background(), replaySkill("collect", WorkflowRead), second); !errors.Is(err, ErrReplayUnauthorized) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s11 no_permission rejected=true")
}

func TestSkillReplaySuccessRecordsReceipts(t *testing.T) {
	plan := replayPlan(t)
	calls := make([]string, 0, 2)
	transcript, err := Replay(context.Background(), NewReplayRegistry(), "req-1", plan, WorkflowCheckpoint{}, replayInvoker("", &calls))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !reflect.DeepEqual(transcript.Calls, []string{"collect", "publish-note"}) {
		t.Fatalf("calls=%v", transcript.Calls)
	}
	if transcript.Receipts["publish-note"] != "receipt-publish-note" {
		t.Fatalf("receipts=%v", transcript.Receipts)
	}
	t.Logf("m08-s11 replay calls=collect,publish-note receipts=2")
}

func TestSkillReplayStopsDependentWrite(t *testing.T) {
	plan := replayPlan(t)
	calls := make([]string, 0, 2)
	transcript, err := Replay(context.Background(), NewReplayRegistry(), "req-2", plan, WorkflowCheckpoint{}, replayInvoker("collect", &calls))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !reflect.DeepEqual(transcript.Calls, []string{"collect"}) {
		t.Fatalf("calls=%v", transcript.Calls)
	}
	if transcript.Executed("publish-note") {
		t.Fatalf("dependent write executed after read failure")
	}
	if !reflect.DeepEqual(transcript.Result.Blocked, []string{"publish-note"}) {
		t.Fatalf("blocked=%v", transcript.Result.Blocked)
	}
	t.Logf("m08-s11 read_failed write_executed=false")
}

func TestSkillReplayWriteFailureIsNotRetried(t *testing.T) {
	plan := replayPlan(t)
	calls := make([]string, 0, 2)
	transcript, err := Replay(context.Background(), NewReplayRegistry(), "req-3", plan, WorkflowCheckpoint{}, replayInvoker("publish-note", &calls))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !reflect.DeepEqual(calls, []string{"collect", "publish-note"}) {
		t.Fatalf("calls=%v", calls)
	}
	if transcript.Result.Failed != "publish-note" || transcript.Result.Attempts["publish-note"] != 1 {
		t.Fatalf("result=%+v", transcript.Result)
	}
	t.Logf("m08-s11 write_failed attempts=1 no_retry=true")
}

func TestSkillReplayRejectsDuplicateRequest(t *testing.T) {
	plan := replayPlan(t)
	registry := NewReplayRegistry()
	calls := make([]string, 0, 2)
	if _, err := Replay(context.Background(), registry, "req-4", plan, WorkflowCheckpoint{}, replayInvoker("", &calls)); err != nil {
		t.Fatalf("first: %v", err)
	}
	secondCalls := make([]string, 0, 2)
	if _, err := Replay(context.Background(), registry, "req-4", plan, WorkflowCheckpoint{}, replayInvoker("", &secondCalls)); !errors.Is(err, ErrReplayDuplicate) {
		t.Fatalf("err=%v", err)
	}
	if len(secondCalls) != 0 {
		t.Fatalf("duplicate replay executed: %v", secondCalls)
	}
	t.Logf("m08-s11 duplicate_request rejected=true calls=0")
}

func TestSkillReplayCanceledRunsNothing(t *testing.T) {
	plan := replayPlan(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := make([]string, 0, 2)
	transcript, err := Replay(ctx, NewReplayRegistry(), "req-5", plan, WorkflowCheckpoint{}, replayInvoker("", &calls))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if len(calls) != 0 || len(transcript.Calls) != 0 {
		t.Fatalf("canceled replay executed: %v", calls)
	}
	t.Logf("m08-s11 canceled calls=0")
}

func TestSkillReplaySkipsCompletedRead(t *testing.T) {
	plan := replayPlan(t)
	calls := make([]string, 0, 2)
	checkpoint := WorkflowCheckpoint{Completed: map[string]string{"collect": "receipt-collect"}}
	transcript, err := Replay(context.Background(), NewReplayRegistry(), "req-6", plan, checkpoint, replayInvoker("", &calls))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !reflect.DeepEqual(transcript.Calls, []string{"publish-note"}) {
		t.Fatalf("calls=%v", transcript.Calls)
	}
	t.Logf("m08-s11 resume calls=publish-note")
}

func TestSkillReplayRespectsFailedCheckpoint(t *testing.T) {
	plan := replayPlan(t)
	calls := make([]string, 0, 2)
	checkpoint := WorkflowCheckpoint{Failed: map[string]string{"publish-note": "ambiguous write"}}
	transcript, err := Replay(context.Background(), NewReplayRegistry(), "req-7", plan, checkpoint, replayInvoker("", &calls))
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if transcript.Executed("publish-note") || len(transcript.Calls) == 0 {
		t.Fatalf("calls=%v", transcript.Calls)
	}
	t.Logf("m08-s11 failed_checkpoint write_executed=false")
}

func TestSkillReplayEmptyReceiptBlocksWrite(t *testing.T) {
	plan := replayPlan(t)
	calls := make([]string, 0, 2)
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		calls = append(calls, node.ID)
		if node.ID == "collect" {
			return "", nil
		}
		return "receipt", nil
	})
	transcript, err := Replay(context.Background(), NewReplayRegistry(), "req-8", plan, WorkflowCheckpoint{}, invoker)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if transcript.Executed("publish-note") {
		t.Fatalf("write executed after empty receipt: %v", transcript.Calls)
	}
	if !errors.Is(transcript.Result.Err, ErrWorkflowReceiptMissing) {
		t.Fatalf("err=%v", transcript.Result.Err)
	}
	t.Logf("m08-s11 empty_receipt write_executed=false")
}

func TestSkillReplayRejectsInvalidInput(t *testing.T) {
	plan := replayPlan(t)
	calls := make([]string, 0, 2)
	if _, err := Replay(context.Background(), NewReplayRegistry(), " ", plan, WorkflowCheckpoint{}, replayInvoker("", &calls)); !errors.Is(err, ErrReplayInvalid) {
		t.Fatalf("empty id err=%v", err)
	}
	if _, err := Replay(context.Background(), nil, "req-9", plan, WorkflowCheckpoint{}, replayInvoker("", &calls)); !errors.Is(err, ErrReplayInvalid) {
		t.Fatalf("nil registry err=%v", err)
	}
	single, err := CompileWorkflow(WorkflowSpec{Name: "single", Nodes: []WorkflowNode{
		{ID: "collect", Tool: "skill.collect", Effect: WorkflowRead},
		{ID: "publish-note", Tool: "skill.publish", Effect: WorkflowWrite},
	}})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	single.Steps = single.Steps[:1]
	if _, err := Replay(context.Background(), NewReplayRegistry(), "req-10", single, WorkflowCheckpoint{}, replayInvoker("", &calls)); !errors.Is(err, ErrReplayInvalid) {
		t.Fatalf("short plan err=%v", err)
	}
	t.Logf("m08-s11 invalid rejected=3")
}
