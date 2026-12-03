package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
)

type navigationIntentTestRuntime struct{ calls int }

func (r *navigationIntentTestRuntime) Tools(context.Context, business.Inference) ([]tool.Tool, error) {
	return []tool.Tool{{Type: "function", Function: tool.Function{Name: builtin.UIAgentNavigationToolName, Parameters: tool.Parameters{Type: "object"}}}}, nil
}

func TestOwnedNavigationIntentUsesConfiguredModelStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Tools []json.RawMessage `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if len(request.Messages) != 2 || request.Messages[0].Role != "system" || !strings.Contains(request.Messages[1].Content, "请打开记忆") || len(request.Tools) != 0 {
			t.Errorf("incorrect intent request: %+v", request)
		}
		content, err := json.Marshal(`{"decision":"execute","reason":"direct request"}`)
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", content)
	}))
	defer server.Close()
	svc := setupScopedChatService(t)
	cfg := &ModelConfig{APIType: "openai", Protocol: string(ProtocolOpenAIChat), BaseURL: server.URL, ModelName: "test-model", TimeoutSeconds: 5}
	verdict, _, err := svc.verifyOwnedNavigationIntent(t.Context(), cfg, "请打开记忆", json.RawMessage(`{"route":"/memory"}`))
	if err != nil || verdict.Decision != "execute" {
		t.Fatalf("intent=%+v error=%v", verdict, err)
	}
}
func (r *navigationIntentTestRuntime) Execute(context.Context, business.Inference, string, string, json.RawMessage) (ToolResult, error) {
	r.calls++
	return ToolResult{Status: "SUCCESS", Output: json.RawMessage(`{"route":"/memory"}`)}, nil
}

func TestOwnedNavigationIntentControlsExecution(t *testing.T) {
	cases := []struct {
		name, message, decision string
		wantCalls               int
	}{
		{"direct", "请打开记忆页面", "execute", 1},
		{"quoted", "请解释这句话：‘打开记忆页面’", "discuss", 0},
		{"plugin discussion", "创建插件的指令是什么意思？", "discuss", 0},
		{"ambiguous", "也许可以打开记忆页面？", "uncertain", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runtime := &navigationIntentTestRuntime{}
			svc := &service{ownedToolRuntime: runtime}
			rounds := 0
			verifications := 0
			svc.llmWithTools = func(_ context.Context, _ *ModelConfig, messages []map[string]interface{}, tools []tool.Tool) (string, string, []map[string]interface{}, int, error) {
				if len(tools) == 0 {
					verifications++
					if len(messages) != 2 || messages[0]["role"] != "system" || !strings.Contains(messages[1]["content"].(string), tc.message) || !strings.Contains(messages[1]["content"].(string), "/memory") {
						t.Fatalf("incorrect verifier context: %#v", messages)
					}
					return fmt.Sprintf(`{"decision":%q,"reason":"test evidence"}`, tc.decision), "", nil, 2, nil
				}
				rounds++
				if rounds == 1 {
					return "", "", []map[string]interface{}{{"id": "nav", "type": "function", "function": map[string]interface{}{"name": builtin.UIAgentNavigationToolName, "arguments": `{"route":"/memory"}`}}}, 1, nil
				}
				if tc.wantCalls == 0 && (len(messages) == 0 || !strings.Contains(fmt.Sprint(messages[len(messages)-1]["content"]), "导航未执行")) {
					t.Fatalf("rejection not reported: %#v", messages)
				}
				return "处理完成", "", nil, 1, nil
			}
			inference := business.Inference{Message: tc.message}
			result, err := svc.generateOwnedWithTools(t.Context(), inference, &ModelConfig{}, []map[string]interface{}{{"role": "user", "content": tc.message}}, &ownedReplySink{inference: inference})
			if err != nil || result.Partial || runtime.calls != tc.wantCalls || verifications != 1 || result.Tokens != 4 {
				t.Fatalf("result=%+v err=%v calls=%d verifications=%d", result, err, runtime.calls, verifications)
			}
		})
	}
}

func TestOwnedNavigationIntentFailsClosedAndPreservesErrors(t *testing.T) {
	cause := errors.New("provider original verification error")
	for _, tc := range []struct {
		name, text string
		failure    error
	}{
		{name: "provider failure", failure: cause},
		{name: "invalid json", text: "not-json exact original"},
		{name: "extra fields", text: `{"decision":"execute","reason":"ok","device":"other"}`},
		{name: "missing reason", text: `{"decision":"execute","reason":""}`},
		{name: "unknown decision", text: `{"decision":"yes","reason":"ok"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &service{llmWithTools: func(context.Context, *ModelConfig, []map[string]interface{}, []tool.Tool) (string, string, []map[string]interface{}, int, error) {
				return tc.text, "", nil, 3, tc.failure
			}}
			_, tokens, err := svc.verifyOwnedNavigationIntent(t.Context(), &ModelConfig{}, "打开记忆", json.RawMessage(`{"route":"/memory"}`))
			if err == nil || tokens != 3 {
				t.Fatalf("invalid verifier output accepted: %v tokens=%d", err, tokens)
			}
			if tc.failure != nil && !errors.Is(err, cause) {
				t.Fatalf("original error lost: %v", err)
			}
			if tc.text != "" && !strings.Contains(err.Error(), tc.text) {
				t.Fatalf("original response lost: %v", err)
			}
		})
	}
}

type actionIntentTestRuntime struct {
	toolName string
	calls    int
}

func (r *actionIntentTestRuntime) Tools(context.Context, business.Inference) ([]tool.Tool, error) {
	return []tool.Tool{{Type: "function", Function: tool.Function{Name: r.toolName, Parameters: tool.Parameters{Type: "object"}}}}, nil
}

func (r *actionIntentTestRuntime) Execute(context.Context, business.Inference, string, string, json.RawMessage) (ToolResult, error) {
	r.calls++
	return ToolResult{Status: "SUCCESS", Output: json.RawMessage(`{"ok":true}`)}, nil
}

func TestOwnedActionIntentControlsMutatingTools(t *testing.T) {
	cases := []struct {
		name, toolName, message, args, decision string
		wantCalls                               int
	}{
		{"direct setting", "system.settings.update", "把语言改成英文", `{"key":"language","value":"en-US"}`, "execute", 1},
		{"quoted setting", "system.settings.update", "他刚才说‘把语言改成英文’", `{"key":"language","value":"en-US"}`, "discuss", 0},
		{"plugin discussion", "extension.manage", "插件启用怎么工作？", `{"action":"enable","extensionId":"demo"}`, "discuss", 0},
		{"direct goal", "rsi.goal.create", "以后持续研究如何提高编程能力", `{"objective":"提高编程能力"}`, "execute", 1},
		{"uncertain goal", "rsi.goal.create", "或许以后研究下编程能力？", `{"objective":"提高编程能力"}`, "uncertain", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runtime := &actionIntentTestRuntime{toolName: tc.toolName}
			svc := &service{ownedToolRuntime: runtime}
			rounds := 0
			verifications := 0
			svc.llmWithTools = func(_ context.Context, _ *ModelConfig, messages []map[string]interface{}, tools []tool.Tool) (string, string, []map[string]interface{}, int, error) {
				if len(tools) == 0 {
					verifications++
					if len(messages) != 2 || messages[0]["role"] != "system" || !strings.Contains(messages[1]["content"].(string), tc.message) || !strings.Contains(messages[1]["content"].(string), tc.toolName) {
						t.Fatalf("incorrect verifier context: %#v", messages)
					}
					return fmt.Sprintf(`{"decision":%q,"reason":"test action decision"}`, tc.decision), "", nil, 2, nil
				}
				rounds++
				if rounds == 1 {
					return "", "", []map[string]interface{}{{"id": "act-1", "type": "function", "function": map[string]interface{}{"name": tc.toolName, "arguments": tc.args}}}, 1, nil
				}
				if tc.wantCalls == 0 && (len(messages) == 0 || !strings.Contains(fmt.Sprint(messages[len(messages)-1]["content"]), "操作未执行")) {
					t.Fatalf("rejection not reported: %#v", messages)
				}
				return "已处理", "", nil, 1, nil
			}
			inference := business.Inference{Message: tc.message}
			result, err := svc.generateOwnedWithTools(t.Context(), inference, &ModelConfig{}, []map[string]interface{}{{"role": "user", "content": tc.message}}, &ownedReplySink{inference: inference})
			if err != nil || result.Partial || runtime.calls != tc.wantCalls || verifications != 1 || result.Tokens != 4 {
				t.Fatalf("result=%+v err=%v calls=%d verifications=%d", result, err, runtime.calls, verifications)
			}
		})
	}
}
