package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
)

type b45MockChatImportRouter struct {
	requests []providerrouter.DispatchRequest
	output   json.RawMessage
	err      error
}

func (m *b45MockChatImportRouter) Dispatch(_ context.Context, req providerrouter.DispatchRequest) (providerrouter.DispatchResult, error) {
	m.requests = append(m.requests, req)
	if m.err != nil {
		return providerrouter.DispatchResult{}, m.err
	}
	output := m.output
	if len(output) == 0 {
		output = json.RawMessage(`{"operation":"parse","parsed":true}`)
	}
	return providerrouter.DispatchResult{
		ProviderID: "builtin.core/core/chat.import",
		Output:     output,
		Trace:      providerrouter.NewTrace("trace-b45", "root-b45", req.InvocationID, req.ParentID, "", plugincontract.CoreChatImportServiceID),
		Receipt:    providerrouter.Receipt{State: providerrouter.ReceiptReceipted, Attempt: 1},
	}, nil
}

func TestB45DispatchChatImportRoutedDispatchesEveryOperation(t *testing.T) {
	ctx := context.Background()
	for _, operation := range []string{"parse", "confirm", "promote"} {
		router := &b45MockChatImportRouter{}
		input := json.RawMessage(`{"batchId":"b-1","roleId":"r-1"}`)
		out, err := DispatchChatImportRouted(ctx, router, host_api.CallRequest{SpaceID: "space-b45", InvocationID: "inv-b45"}, operation, input)
		if err != nil {
			t.Fatalf("%s: %v", operation, err)
		}
		if len(router.requests) != 1 {
			t.Fatalf("%s: dispatch 次数=%d", operation, len(router.requests))
		}
		req := router.requests[0]
		if req.ServiceID != plugincontract.CoreChatImportServiceID || req.ScopeKey != "space-b45" {
			t.Fatalf("%s: 派发请求异常 %+v", operation, req)
		}
		if req.IdempotencyKey != "inv-b45" || req.InvocationID != "inv-b45" {
			t.Fatalf("%s: 幂等键/调用号异常 %+v", operation, req)
		}
		var envelope struct {
			Operation string          `json:"operation"`
			Input     json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(req.Input, &envelope); err != nil {
			t.Fatalf("%s: 信封不可解析：%v", operation, err)
		}
		if envelope.Operation != operation || string(envelope.Input) != string(input) {
			t.Fatalf("%s: 信封内容异常 %+v", operation, envelope)
		}
		outputMap, ok := out.Output.(map[string]any)
		if !ok || outputMap["parsed"] != true {
			t.Fatalf("%s: 输出与直连语义不一致：%+v", operation, out.Output)
		}
		if out.Metadata["receiptState"] != "receipted" || out.Metadata["receiptAttempt"] != 1 {
			t.Fatalf("%s: 回执元数据异常 %+v", operation, out.Metadata)
		}
		if out.Metadata["serviceId"] != plugincontract.CoreChatImportServiceID {
			t.Fatalf("%s: serviceId 元数据异常 %+v", operation, out.Metadata)
		}
	}
}

func TestB45DispatchChatImportRoutedPreservesRouterError(t *testing.T) {
	ctx := context.Background()
	cause := errors.New("服务 chat.import 在契约哈希 \"\" 下没有任何可用提供者")
	router := &b45MockChatImportRouter{err: &providerrouter.DispatchError{Reason: providerrouter.ReasonNoBuiltin, ServiceID: plugincontract.CoreChatImportServiceID, Cause: cause}}
	out, err := DispatchChatImportRouted(ctx, router, host_api.CallRequest{}, "parse", json.RawMessage(`{}`))
	if err == nil || out != nil {
		t.Fatal("无候选必须返回错误且无输出")
	}
	if !errors.Is(err, providerrouter.ErrNoBuiltin) {
		t.Fatalf("必须保留 ErrNoBuiltin，实际 %v", err)
	}
	if providerrouter.ReasonOf(err) != providerrouter.ReasonNoBuiltin {
		t.Fatalf("reason=%q", providerrouter.ReasonOf(err))
	}
}

func TestB45BridgeExecuteRoutedRequiresRoutedProvider(t *testing.T) {
	direct := &b45DirectChatImportProvider{}
	bridge := NewChatImportBridge()
	bridge.SetProvider(direct)
	if _, err := bridge.ExecuteRouted(context.Background(), host_api.CallRequest{}, "parse", json.RawMessage(`{}`)); err == nil {
		t.Fatal("未实现路由面的提供者必须显式报错，不得静默直连")
	}
}

type b45DirectChatImportProvider struct{}

func (p *b45DirectChatImportProvider) ExecuteChatImport(_ context.Context, _ host_api.CallRequest, operation string, input json.RawMessage) (any, error) {
	return map[string]any{"operation": operation}, nil
}

func TestB45BridgeExecuteRoutedDelegatesToProvider(t *testing.T) {
	provider := &b45RoutedChatImportProvider{}
	bridge := NewChatImportBridge()
	bridge.SetProvider(provider)
	out, err := bridge.ExecuteRouted(context.Background(), host_api.CallRequest{SpaceID: "space-b45"}, "parse", json.RawMessage(`{"rawText":"甲：你好"}`))
	if err != nil {
		t.Fatal(err)
	}
	if provider.operation != "parse" {
		t.Fatalf("operation=%q", provider.operation)
	}
	if out.Metadata["receiptState"] != "receipted" {
		t.Fatalf("metadata=%+v", out.Metadata)
	}
}

type b45RoutedChatImportProvider struct {
	operation string
}

func (p *b45RoutedChatImportProvider) ExecuteChatImport(_ context.Context, _ host_api.CallRequest, operation string, input json.RawMessage) (any, error) {
	p.operation = operation
	return map[string]any{"operation": operation}, nil
}

func (p *b45RoutedChatImportProvider) ExecuteRouted(_ context.Context, _ host_api.CallRequest, operation string, input json.RawMessage) (*ChatImportRoutedOutput, error) {
	p.operation = operation
	return &ChatImportRoutedOutput{Output: map[string]any{"operation": operation}, Metadata: map[string]any{"receiptState": "receipted", "receiptAttempt": 1}}, nil
}
