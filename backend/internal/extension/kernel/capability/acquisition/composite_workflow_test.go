//go:build rsi_workflow

package acquisition

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func wfNode(id string, deps []string, effect WorkflowEffect) WorkflowNode {
	return WorkflowNode{ID: id, Tool: "tool." + id, DependsOn: deps, Effect: effect}
}

func compileChain(t *testing.T) WorkflowPlan {
	t.Helper()
	plan, err := CompileWorkflow(WorkflowSpec{
		Name: "chain",
		Nodes: []WorkflowNode{
			wfNode("a", nil, WorkflowRead),
			wfNode("b", []string{"a"}, WorkflowWrite),
			wfNode("c", []string{"b"}, WorkflowIrreversible),
		},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return plan
}

func TestCompositeWorkflowCompilesChain(t *testing.T) {
	plan := compileChain(t)
	if len(plan.Steps) != 3 {
		t.Fatalf("steps=%d", len(plan.Steps))
	}
	if plan.Steps[0].Node.ID != "a" || plan.Steps[1].Node.ID != "b" || plan.Steps[2].Node.ID != "c" {
		t.Fatalf("order=%v", []string{plan.Steps[0].Node.ID, plan.Steps[1].Node.ID, plan.Steps[2].Node.ID})
	}
	if plan.Steps[0].Layer != 0 || plan.Steps[1].Layer != 1 || plan.Steps[2].Layer != 2 {
		t.Fatalf("layers=%d,%d,%d", plan.Steps[0].Layer, plan.Steps[1].Layer, plan.Steps[2].Layer)
	}
	t.Logf("m08-s06 chain steps=3 layers=0,1,2")
}

func TestCompositeWorkflowCompilesDiamond(t *testing.T) {
	plan, err := CompileWorkflow(WorkflowSpec{
		Name: "diamond",
		Nodes: []WorkflowNode{
			wfNode("a", nil, WorkflowRead),
			wfNode("b", []string{"a"}, WorkflowRead),
			wfNode("c", []string{"a"}, WorkflowWrite),
			wfNode("d", []string{"c", "b"}, WorkflowIrreversible),
		},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	order := make([]string, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		order = append(order, step.Node.ID)
	}
	if !reflect.DeepEqual(order, []string{"a", "b", "c", "d"}) {
		t.Fatalf("order=%v", order)
	}
	if plan.Steps[3].Layer != 2 || !reflect.DeepEqual(plan.Steps[3].Deps, []string{"b", "c"}) {
		t.Fatalf("deps=%v layer=%d", plan.Steps[3].Deps, plan.Steps[3].Layer)
	}
	t.Logf("m08-s06 diamond steps=4 order=a,b,c,d")
}

func TestCompositeWorkflowRejectsCycle(t *testing.T) {
	_, err := CompileWorkflow(WorkflowSpec{
		Name: "cycle",
		Nodes: []WorkflowNode{
			wfNode("a", []string{"b"}, WorkflowRead),
			wfNode("b", []string{"a"}, WorkflowWrite),
		},
	})
	if !errors.Is(err, ErrWorkflowCycle) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s06 cycle rejected=true")
}

func TestCompositeWorkflowRejectsSelfDependency(t *testing.T) {
	_, err := CompileWorkflow(WorkflowSpec{
		Name: "self",
		Nodes: []WorkflowNode{
			wfNode("a", []string{"a"}, WorkflowRead),
			wfNode("b", []string{"a"}, WorkflowRead),
		},
	})
	if !errors.Is(err, ErrWorkflowCycle) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s06 self_dependency rejected=true")
}

func TestCompositeWorkflowRejectsInvalidSpecs(t *testing.T) {
	tooFew, err := CompileWorkflow(WorkflowSpec{Name: "few", Nodes: []WorkflowNode{wfNode("a", nil, WorkflowRead)}})
	if !errors.Is(err, ErrWorkflowInvalid) || len(tooFew.Steps) != 0 {
		t.Fatalf("few err=%v", err)
	}
	tooMany, err := CompileWorkflow(WorkflowSpec{Name: "many", Nodes: []WorkflowNode{
		wfNode("a", nil, WorkflowRead),
		wfNode("b", []string{"a"}, WorkflowRead),
		wfNode("c", []string{"b"}, WorkflowRead),
		wfNode("d", []string{"c"}, WorkflowRead),
		wfNode("e", []string{"d"}, WorkflowRead),
	}})
	if !errors.Is(err, ErrWorkflowInvalid) || len(tooMany.Steps) != 0 {
		t.Fatalf("many err=%v", err)
	}
	cases := []WorkflowSpec{
		{Name: "dup", Nodes: []WorkflowNode{wfNode("a", nil, WorkflowRead), wfNode("a", nil, WorkflowRead)}},
		{Name: "unknown_dep", Nodes: []WorkflowNode{wfNode("a", nil, WorkflowRead), wfNode("b", []string{"z"}, WorkflowRead)}},
		{Name: "empty_tool", Nodes: []WorkflowNode{{ID: "a", Tool: "", Effect: WorkflowRead}, wfNode("b", []string{"a"}, WorkflowRead)}},
		{Name: "bad_effect", Nodes: []WorkflowNode{{ID: "a", Tool: "t", Effect: "unknown"}, wfNode("b", []string{"a"}, WorkflowRead)}},
		{Name: "", Nodes: []WorkflowNode{wfNode("a", nil, WorkflowRead), wfNode("b", []string{"a"}, WorkflowRead)}},
	}
	for _, spec := range cases {
		if _, err := CompileWorkflow(spec); !errors.Is(err, ErrWorkflowInvalid) {
			t.Fatalf("spec=%q err=%v", spec.Name, err)
		}
	}
	t.Logf("m08-s06 invalid rejected=7")
}

func TestCompositeWorkflowRunsInOrder(t *testing.T) {
	plan := compileChain(t)
	calls := make([]string, 0, len(plan.Steps))
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		calls = append(calls, node.ID)
		return "receipt-" + node.ID, nil
	})
	result := RunWorkflow(context.Background(), plan, WorkflowCheckpoint{}, invoker)
	if result.Err != nil || result.Failed != "" {
		t.Fatalf("err=%v failed=%q", result.Err, result.Failed)
	}
	if !reflect.DeepEqual(calls, []string{"a", "b", "c"}) {
		t.Fatalf("calls=%v", calls)
	}
	for _, id := range []string{"a", "b", "c"} {
		if result.Attempts[id] != 1 || result.Completed[id] != "receipt-"+id {
			t.Fatalf("node=%s attempts=%d receipt=%q", id, result.Attempts[id], result.Completed[id])
		}
	}
	t.Logf("m08-s06 run calls=a,b,c attempts=1,1,1")
}

func TestCompositeWorkflowBlocksAfterFailure(t *testing.T) {
	plan := compileChain(t)
	boom := errors.New("boom")
	calls := make([]string, 0, len(plan.Steps))
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		calls = append(calls, node.ID)
		if node.ID == "b" {
			return "", fmt.Errorf("node b failed: %w", boom)
		}
		return "receipt-" + node.ID, nil
	})
	result := RunWorkflow(context.Background(), plan, WorkflowCheckpoint{}, invoker)
	if !reflect.DeepEqual(calls, []string{"a", "b"}) {
		t.Fatalf("calls=%v", calls)
	}
	if result.Failed != "b" || result.Attempts["c"] != 0 {
		t.Fatalf("failed=%q attempts_c=%d", result.Failed, result.Attempts["c"])
	}
	if !errors.Is(result.Err, ErrWorkflowNodeFailed) || !errors.Is(result.Err, boom) {
		t.Fatalf("err=%v", result.Err)
	}
	if !reflect.DeepEqual(result.Blocked, []string{"c"}) {
		t.Fatalf("blocked=%v", result.Blocked)
	}
	t.Logf("m08-s06 failure calls=a,b blocked=c")
}

func TestCompositeWorkflowResumeSkipsIrreversible(t *testing.T) {
	plan := compileChain(t)
	calls := make([]string, 0, len(plan.Steps))
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		calls = append(calls, node.ID)
		return "receipt-" + node.ID, nil
	})
	checkpoint := WorkflowCheckpoint{Completed: map[string]string{"a": "receipt-a"}}
	result := RunWorkflow(context.Background(), plan, checkpoint, invoker)
	if !reflect.DeepEqual(calls, []string{"b", "c"}) {
		t.Fatalf("calls=%v", calls)
	}
	if result.Attempts["a"] != 0 || result.Completed["a"] != "receipt-a" {
		t.Fatalf("attempts_a=%d receipt=%q", result.Attempts["a"], result.Completed["a"])
	}
	t.Logf("m08-s06 resume calls=b,c attempts_a=0")
}

func TestCompositeWorkflowDoesNotRetryFailedNode(t *testing.T) {
	plan := compileChain(t)
	calls := 0
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		calls++
		if node.ID == "c" {
			return "", errors.New("ambiguous irreversible write")
		}
		return "receipt-" + node.ID, nil
	})
	checkpoint := WorkflowCheckpoint{Failed: map[string]string{"c": "ambiguous irreversible write"}}
	result := RunWorkflow(context.Background(), plan, checkpoint, invoker)
	if calls != 2 || result.Attempts["c"] != 0 {
		t.Fatalf("calls=%d attempts_c=%d", calls, result.Attempts["c"])
	}
	if !errors.Is(result.Err, ErrWorkflowNodeFailed) {
		t.Fatalf("err=%v", result.Err)
	}
	if !reflect.DeepEqual(result.Blocked, []string{"c"}) {
		t.Fatalf("blocked=%v", result.Blocked)
	}
	t.Logf("m08-s06 failed_checkpoint calls=2 blocked=c")
}

func TestCompositeWorkflowCancelBeforeStart(t *testing.T) {
	plan := compileChain(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		calls++
		return "receipt", nil
	})
	result := RunWorkflow(ctx, plan, WorkflowCheckpoint{}, invoker)
	if calls != 0 || !errors.Is(result.Err, ErrWorkflowCanceled) {
		t.Fatalf("calls=%d err=%v", calls, result.Err)
	}
	if len(result.Blocked) != 3 {
		t.Fatalf("blocked=%v", result.Blocked)
	}
	t.Logf("m08-s06 cancel_before calls=0 blocked=3")
}

func TestCompositeWorkflowCancelMidRun(t *testing.T) {
	plan := compileChain(t)
	ctx, cancel := context.WithCancel(context.Background())
	calls := make([]string, 0, len(plan.Steps))
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		calls = append(calls, node.ID)
		if node.ID == "a" {
			cancel()
		}
		return "receipt-" + node.ID, nil
	})
	result := RunWorkflow(ctx, plan, WorkflowCheckpoint{}, invoker)
	if !reflect.DeepEqual(calls, []string{"a"}) {
		t.Fatalf("calls=%v", calls)
	}
	if result.Completed["a"] != "receipt-a" || !errors.Is(result.Err, ErrWorkflowCanceled) {
		t.Fatalf("completed=%v err=%v", result.Completed, result.Err)
	}
	if !reflect.DeepEqual(result.Blocked, []string{"b", "c"}) {
		t.Fatalf("blocked=%v", result.Blocked)
	}
	t.Logf("m08-s06 cancel_mid calls=a blocked=b,c")
}

func TestCompositeWorkflowRequiresReceipt(t *testing.T) {
	plan := compileChain(t)
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		if node.ID == "b" {
			return "", nil
		}
		return "receipt-" + node.ID, nil
	})
	result := RunWorkflow(context.Background(), plan, WorkflowCheckpoint{}, invoker)
	if result.Failed != "b" || !errors.Is(result.Err, ErrWorkflowReceiptMissing) {
		t.Fatalf("failed=%q err=%v", result.Failed, result.Err)
	}
	if _, done := result.Completed["b"]; done {
		t.Fatalf("empty receipt must not complete b")
	}
	t.Logf("m08-s06 receipt missing=true failed=b")
}

func TestCompositeWorkflowRejectsUnknownCheckpoint(t *testing.T) {
	plan := compileChain(t)
	invoker := NodeInvokerFunc(func(ctx context.Context, node WorkflowNode) (string, error) {
		return "receipt", nil
	})
	unknownCompleted := RunWorkflow(context.Background(), plan, WorkflowCheckpoint{Completed: map[string]string{"z": "r"}}, invoker)
	if !errors.Is(unknownCompleted.Err, ErrWorkflowInvalid) {
		t.Fatalf("completed err=%v", unknownCompleted.Err)
	}
	unknownFailed := RunWorkflow(context.Background(), plan, WorkflowCheckpoint{Failed: map[string]string{"z": "r"}}, invoker)
	if !errors.Is(unknownFailed.Err, ErrWorkflowInvalid) {
		t.Fatalf("failed err=%v", unknownFailed.Err)
	}
	t.Logf("m08-s06 unknown_checkpoint rejected=2")
}

func TestCompositeWorkflowCompileIsDeterministic(t *testing.T) {
	first := compileChain(t)
	second := compileChain(t)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("compile is not deterministic")
	}
	if first.Name != "chain" {
		t.Fatalf("name=%q", first.Name)
	}
	t.Logf("m08-s06 deterministic=true steps=3")
}
