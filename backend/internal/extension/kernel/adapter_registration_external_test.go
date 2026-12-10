package kernel

import (
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

// JS 主调用的前台信号必须来自真实的调用上下文：前台聊天工具调用（未声明
// 后台）标记 Foreground=true，显式后台任务保持 false；DeadlineDuration 折算
// 为绝对 Deadline，代际随调用上下文透传。
func TestJSExternalInvocationRequestForegroundSignal(t *testing.T) {
	before := time.Now().UTC()

	interactive := jsExternalInvocationRequest(capability.ToolInvocationContext{
		InvocationID:     "inv-chat-1",
		Generation:       7,
		IsBackground:     false,
		DeadlineDuration: 2 * time.Second,
	}, "ext-chat", "mod-chat", "search")
	if !interactive.Foreground {
		t.Fatal("interactive plugin tool call must be marked foreground")
	}
	if interactive.ExtensionID != "ext-chat" || interactive.ModuleID != "mod-chat" {
		t.Fatalf("routing fields lost: %+v", interactive)
	}
	if interactive.InvocationID != "inv-chat-1" || interactive.Operation != "search" {
		t.Fatalf("invocation identity lost: %+v", interactive)
	}
	if interactive.Generation != 7 {
		t.Fatalf("generation = %d want 7", interactive.Generation)
	}
	if interactive.Deadline.IsZero() {
		t.Fatal("DeadlineDuration must produce an absolute deadline")
	}
	lower := before.Add(2*time.Second - 5*time.Second)
	upper := time.Now().UTC().Add(2 * time.Second)
	if interactive.Deadline.Before(lower) || interactive.Deadline.After(upper) {
		t.Fatalf("deadline %s out of expected window [%s,%s]", interactive.Deadline, lower, upper)
	}

	background := jsExternalInvocationRequest(capability.ToolInvocationContext{
		Generation:   3,
		IsBackground: true,
	}, "ext-task", "mod-task", "run")
	if background.Foreground {
		t.Fatal("background task invocation must stay non-foreground so it yields to interactive work")
	}
	if !background.Deadline.IsZero() {
		t.Fatalf("zero DeadlineDuration must stay zero, got %s", background.Deadline)
	}
}
