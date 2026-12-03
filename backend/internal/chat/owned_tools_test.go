package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

type ownedToolTestRuntime struct {
	execute func(context.Context, business.Inference, string, string, json.RawMessage) (ToolResult, error)
	calls   int
}

func (r *ownedToolTestRuntime) Tools(context.Context, business.Inference) ([]tool.Tool, error) {
	return []tool.Tool{{Type: "function", Function: tool.Function{Name: "device_action", Parameters: tool.Parameters{Type: "object"}}}}, nil
}

func (r *ownedToolTestRuntime) Execute(ctx context.Context, inference business.Inference, id, name string, input json.RawMessage) (ToolResult, error) {
	r.calls++
	if r.execute != nil {
		return r.execute(ctx, inference, id, name, input)
	}
	return ToolResult{Status: "SUCCESS", Output: json.RawMessage(`{"done":true}`)}, nil
}

func ownedToolCall(name string) []map[string]interface{} {
	return []map[string]interface{}{{"id": "call-one", "type": "function", "function": map[string]interface{}{"name": name, "arguments": "{}"}}}
}

func ownedToolCallWithID(id, name string) []map[string]interface{} {
	return []map[string]interface{}{{"id": id, "type": "function", "function": map[string]interface{}{"name": name, "arguments": "{}"}}}
}

func TestOwnedToolLoopUsesCoreModelAndKeepsAuthoritativeTargetScope(t *testing.T) {
	inference := business.Inference{Scope: coordination.ExecutionScope{CoreID: "core-c", InitiatorDeviceID: "device-a", TargetDeviceID: "device-b", RoleID: "b-role", ResourceOwnerID: "device-b", ExecutionID: "execution"}}
	runtime := &ownedToolTestRuntime{execute: func(_ context.Context, current business.Inference, id, name string, input json.RawMessage) (ToolResult, error) {
		if current.Scope != inference.Scope || id != "call-one" || name != "device_action" || string(input) != "{}" {
			t.Fatal("tool invocation lost its authoritative scope")
		}
		return ToolResult{Status: "SUCCESS", Output: json.RawMessage(`{"done":true}`)}, nil
	}}
	s := &service{ownedToolRuntime: runtime}
	var rounds int
	s.llmWithTools = func(_ context.Context, cfg *ModelConfig, messages []map[string]interface{}, definitions []tool.Tool) (string, string, []map[string]interface{}, int, error) {
		if cfg.ID != 42 || len(definitions) != 1 {
			t.Fatal("device model or unapproved catalog selected")
		}
		rounds++
		if rounds == 1 {
			return "", "", ownedToolCall("device_action"), 2, nil
		}
		if len(messages) != 3 || messages[2]["role"] != "tool" || messages[2]["content"] != `{"done":true}` {
			t.Fatal("tool result was not returned to Core model")
		}
		return "动作完成", "", nil, 3, nil
	}
	result, err := s.generateOwnedWithTools(t.Context(), inference, &ModelConfig{ID: 42}, []map[string]interface{}{{"role": "user", "content": "执行"}}, &ownedReplySink{inference: inference})
	if err != nil || result.Text != "动作完成" || result.Tokens != 5 || runtime.calls != 1 {
		t.Fatalf("owned tool execution failed: %+v %v", result, err)
	}
}

func TestOwnedToolLoopRejectsDuplicateUnknownAndCancelledActions(t *testing.T) {
	for _, scenario := range []string{"unauthorized", "duplicate", "unknown", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			runtime := &ownedToolTestRuntime{}
			if scenario == "unknown" {
				runtime.execute = func(context.Context, business.Inference, string, string, json.RawMessage) (ToolResult, error) {
					return ToolResult{Status: "UNKNOWN", Error: &ToolError{Code: "outcome_unknown", Message: "original navigation failure"}}, nil
				}
			}
			if scenario == "cancelled" {
				runtime.execute = func(context.Context, business.Inference, string, string, json.RawMessage) (ToolResult, error) {
					cancel()
					return ToolResult{Status: "SUCCESS"}, nil
				}
			}
			s := &service{ownedToolRuntime: runtime}
			var rounds int
			s.llmWithTools = func(context.Context, *ModelConfig, []map[string]interface{}, []tool.Tool) (string, string, []map[string]interface{}, int, error) {
				rounds++
				name := "device_action"
				if scenario == "unauthorized" {
					name = "unlisted_action"
				}
				return "", "", ownedToolCall(name), 1, nil
			}
			result, err := s.generateOwnedWithTools(ctx, business.Inference{}, &ModelConfig{}, nil, &ownedReplySink{})
			if err == nil || !result.Partial || runtime.calls > 1 {
				t.Fatalf("unsafe action accepted or repeated: %+v %v calls=%d", result, err, runtime.calls)
			}
			if scenario == "unauthorized" && runtime.calls != 0 {
				t.Fatal("unlisted action executed")
			}
			if scenario == "unknown" && (!errors.Is(err, business.ErrUncertainExecution) || !strings.Contains(err.Error(), "original navigation failure")) {
				t.Fatal("unknown action result retried")
			}
			if scenario == "cancelled" && (rounds != 1 || !errors.Is(err, context.Canceled)) {
				t.Fatal("cancelled provider continued model loop")
			}
		})
	}
}

func TestOwnedToolExecutionErrorReturnsToModel(t *testing.T) {
	runtime := &ownedToolTestRuntime{execute: func(context.Context, business.Inference, string, string, json.RawMessage) (ToolResult, error) {
		return ToolResult{}, errors.New("permission denied")
	}}
	s := &service{ownedToolRuntime: runtime}
	var rounds int
	s.llmWithTools = func(_ context.Context, _ *ModelConfig, messages []map[string]interface{}, _ []tool.Tool) (string, string, []map[string]interface{}, int, error) {
		rounds++
		if rounds == 1 {
			return "", "", ownedToolCall("device_action"), 1, nil
		}
		if len(messages) != 2 || messages[1]["role"] != "tool" || messages[1]["content"] != "工具执行失败：TOOL_EXECUTION_FAILED: permission denied" {
			t.Fatalf("tool error was not returned to model: %+v", messages)
		}
		return "工具没有权限，但对话可以继续", "", nil, 2, nil
	}
	result, err := s.generateOwnedWithTools(t.Context(), business.Inference{}, &ModelConfig{}, nil, &ownedReplySink{})
	if err != nil || result.Text != "工具没有权限，但对话可以继续" || runtime.calls != 1 {
		t.Fatalf("result=%+v err=%v calls=%d", result, err, runtime.calls)
	}
}

func TestWorkspaceAgentStreamsToolRoundTextAsVisibleProgress(t *testing.T) {
	runtime := &ownedToolTestRuntime{}
	s := &service{ownedToolRuntime: runtime}
	var rounds int
	s.llmWithTools = func(_ context.Context, _ *ModelConfig, _ []map[string]interface{}, _ []tool.Tool) (string, string, []map[string]interface{}, int, error) {
		rounds++
		if rounds == 1 {
			return "先检查当前设备环境。", "", ownedToolCall("device_action"), 1, nil
		}
		return "任务处理完成。", "", nil, 1, nil
	}
	var events []business.Event
	inference := business.Inference{
		Workspaces: []business.ProjectWorkspace{{ID: "workspace", Name: "Workspace", RootURI: "amitia://workspace"}},
		Emit: func(event business.Event) error {
			events = append(events, event)
			return nil
		},
	}
	result, err := s.generateOwnedWithTools(t.Context(), inference, &ModelConfig{}, []map[string]interface{}{{"role": "user", "content": "执行"}}, &ownedReplySink{inference: inference})
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "任务处理完成。" {
		t.Fatalf("final text = %q", result.Text)
	}
	var progress strings.Builder
	for _, event := range events {
		if event.Type == "delta" && !event.Reasoning {
			progress.WriteString(event.Text)
		}
	}
	if progress.String() != "先检查当前设备环境。\n\n任务处理完成。" {
		t.Fatalf("visible progress = %q", progress.String())
	}
}

func TestOwnedToolLoopDoesNotInjectCounterProgress(t *testing.T) {
	runtime := &ownedToolTestRuntime{}
	s := &service{ownedToolRuntime: runtime}
	rounds := 0
	s.llmWithTools = func(_ context.Context, _ *ModelConfig, _ []map[string]interface{}, _ []tool.Tool) (string, string, []map[string]interface{}, int, error) {
		rounds++
		if rounds <= 16 {
			return "", "", ownedToolCallWithID(fmt.Sprintf("call-%d", rounds), "device_action"), 1, nil
		}
		return "处理完成", "", nil, 1, nil
	}
	var events []business.Event
	inference := business.Inference{Emit: func(event business.Event) error {
		events = append(events, event)
		return nil
	}}
	result, err := s.generateOwnedWithTools(t.Context(), inference, &ModelConfig{}, []map[string]interface{}{{"role": "user", "content": "执行"}}, &ownedReplySink{inference: inference})
	if err != nil || result.Text != "处理完成" || runtime.calls != 16 {
		t.Fatalf("result=%+v err=%v calls=%d", result, err, runtime.calls)
	}
	var visible strings.Builder
	for _, event := range events {
		if event.Type == "delta" && !event.Reasoning {
			visible.WriteString(event.Text)
		}
	}
	if strings.Contains(visible.String(), "已执行") || strings.Contains(visible.String(), "正在核对结果") {
		t.Fatalf("synthetic counter progress leaked into chat: %q", visible.String())
	}
}
