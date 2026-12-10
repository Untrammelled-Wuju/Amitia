package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"
)

// 任务在本地执行前必须按 TriggerTask 语义激活目标扩展宿主：已启用未常驻的
// 插件保持冷态，worker 首次运行任务时才启动宿主。
func TestR08TaskExecutionActivatesColdExtensionHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fakeRT := runtime_supervisor.NewFakeRuntime()
	rt, container := newR08WiringRuntime(t, ctx, fakeRT)
	defer container.Close()

	extID := "com.amitia.test/task-cold"
	setupR08WiringExtension(t, ctx, container, extID, domain.RuntimeTypeGo)
	if err := rt.Enable(ctx, extID); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	if stats := r08SupervisorStats(container); stats.Instances != 0 || fakeRT.StartCount() != 0 {
		t.Fatalf("enabled plugin must stay cold before task execution: %+v starts=%d", stats, fakeRT.StartCount())
	}

	def := &task_runtime.TaskDefinition{
		TaskID:         "task-cold-1",
		ExtensionID:    extID,
		ModuleID:       "main",
		RuntimeType:    "javascript",
		Entry:          "host.cjs",
		DefinitionHash: strings.Repeat("a", 64),
	}
	if err := container.TaskRuntimeService.PutTaskDefinition(ctx, def); err != nil {
		t.Fatalf("PutTaskDefinition: %v", err)
	}
	if _, err := container.TaskRuntimeService.Enqueue(ctx, task_runtime.EnqueueTaskRequest{
		TaskDefinitionID: def.TaskID,
		ExtensionID:      extID,
		ModuleID:         "main",
		Input:            json.RawMessage(`{}`),
	}, def); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	deadline := time.Now().Add(15 * time.Second)
	for r08SupervisorStats(container).Ready == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("task execution did not activate extension host: %+v starts=%d", r08SupervisorStats(container), fakeRT.StartCount())
		}
		time.Sleep(5 * time.Millisecond)
	}
	r08WiringLog(t, "task_trigger instances=%d ready=%d starts=%d", r08SupervisorStats(container).Instances, r08SupervisorStats(container).Ready, fakeRT.StartCount())
}
