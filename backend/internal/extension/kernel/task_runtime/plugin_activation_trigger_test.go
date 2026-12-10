package task_runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

type recordingPluginActivator struct {
	calls atomic.Int32
	last  string
	err   error
}

func (a *recordingPluginActivator) Activate(_ context.Context, extensionID string) error {
	a.calls.Add(1)
	a.last = extensionID
	return a.err
}

func newActivationTestService(t *testing.T, store *pauseStore, activator PluginActivationPort) *TaskRuntimeService {
	t.Helper()
	config := DefaultTaskRuntimeConfig()
	config.WorkspaceRoot = t.TempDir()
	config.EntryResolver = func(context.Context, *TaskDefinition) (string, error) { return "/nonexistent/task-entry.js", nil }
	config.PluginActivator = activator
	return NewTaskRuntimeService(store, config)
}

func newActivationTestStore(run *TaskRun, def *TaskDefinition) *pauseStore {
	return &pauseStore{run: run, def: def, progress: &TaskRunProgress{Sequence: 1}}
}

func TestTaskExecutionActivatesTargetExtensionHostBeforeStart(t *testing.T) {
	activator := &recordingPluginActivator{}
	store := newActivationTestStore(
		&TaskRun{TaskRunID: "run-activate", TaskDefinitionID: "task-activate", ExtensionID: "com.amitia.test/trigger", ModuleID: "main", Status: RunStatusQueued, Generation: 1, Revision: 1, Input: json.RawMessage(`{}`), InputHash: "input", Attempt: 1, MaxAttempts: 1},
		&TaskDefinition{TaskID: "task-activate", ExtensionID: "com.amitia.test/trigger", ModuleID: "main", RuntimeType: "javascript", Entry: "host.cjs", DefinitionHash: "hash"},
	)
	svc := newActivationTestService(t, store, activator)
	atomic.StoreInt32(&svc.dispatching, 1)

	svc.executeTaskRun(t.Context(), CloneTaskRun(store.run))

	if activator.calls.Load() != 1 || activator.last != "com.amitia.test/trigger" {
		t.Fatalf("activation not triggered exactly once for target extension: calls=%d last=%q", activator.calls.Load(), activator.last)
	}
	if store.run.Status != RunStatusFailed {
		t.Fatalf("run without usable node should fail after activation: %+v", store.run)
	}
	if store.run.ErrorMessage == nil || !strings.Contains(*store.run.ErrorMessage, "node unavailable") {
		t.Fatalf("process-start failure was not preserved: %+v", store.run.ErrorMessage)
	}
}

func TestTaskExecutionActivationFailureFailsRunWithOriginalError(t *testing.T) {
	activator := &recordingPluginActivator{err: errors.New("plugin execute: plugin is not enabled")}
	store := newActivationTestStore(
		&TaskRun{TaskRunID: "run-activate-fail", TaskDefinitionID: "task-activate-fail", ExtensionID: "com.amitia.test/denied", ModuleID: "main", Status: RunStatusQueued, Generation: 1, Revision: 1, Input: json.RawMessage(`{}`), InputHash: "input", Attempt: 1, MaxAttempts: 1},
		&TaskDefinition{TaskID: "task-activate-fail", ExtensionID: "com.amitia.test/denied", ModuleID: "main", RuntimeType: "javascript", Entry: "host.cjs", DefinitionHash: "hash"},
	)
	svc := newActivationTestService(t, store, activator)
	atomic.StoreInt32(&svc.dispatching, 1)

	svc.executeTaskRun(t.Context(), CloneTaskRun(store.run))

	if store.run.Status != RunStatusFailed {
		t.Fatalf("activation failure must fail the run: %+v", store.run)
	}
	if store.run.ErrorCode == nil || *store.run.ErrorCode != string(ErrTaskRuntimeStartFailed) {
		t.Fatalf("activation failure code not preserved: %+v", store.run.ErrorCode)
	}
	if store.run.ErrorMessage == nil || !strings.Contains(*store.run.ErrorMessage, "plugin execute: plugin is not enabled") {
		t.Fatalf("activation error was swallowed or rewritten: %+v", store.run.ErrorMessage)
	}
}
