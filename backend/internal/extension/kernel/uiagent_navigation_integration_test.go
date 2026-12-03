package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

func TestNavigationModelToolUsesAuthenticatedHostReceipt(t *testing.T) {
	fixture := newSSEUITestFixture(t)
	host, err := fixture.notifier.hostRegistry.GetEntry(fixture.ctx, fixture.clientID)
	if err != nil {
		t.Fatal(err)
	}
	host.Platform = runtimeidentity.PlatformAndroid
	if err := fixture.notifier.hostRegistry.RegisterHost(fixture.ctx, host); err != nil {
		t.Fatal(err)
	}
	builtin.SetUINavigationRunner(fixture.notifier)
	t.Cleanup(func() { builtin.SetUINavigationRunner(nil) })
	registry := capability.NewToolRegistry()
	if err := builtin.RegisterUIAgentNavigationTool(t.Context(), registry); err != nil {
		t.Fatal(err)
	}
	facade := NewToolFacade(registry, nil)
	available, err := facade.ModelToolsForTask(fixture.ctx, InvocationScope{SpaceID: fixture.spaceID, Message: "请打开记忆页面"}, "请打开记忆页面", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range available {
		if item.Function.Name == builtin.UIAgentNavigationToolName {
			found = true
		}
	}
	if !found {
		t.Fatalf("navigation tool not discoverable: %+v", available)
	}
	actor, _ := auth.FromContext(fixture.ctx)
	ctx := tool.ToolExecutionContext{Context: fixture.ctx, SpaceID: actor.SpaceID.String()}
	resultCh := make(chan tool.ToolCallResult, 1)
	go func() {
		result, ok := tool.ExecuteWithContextAndCancel(fixture.ctx, ctx, builtin.UIAgentNavigationToolName, `{"route":"/memory-hub"}`)
		if !ok {
			resultCh <- tool.ErrorResult("missing", "missing handler")
			return
		}
		resultCh <- result
	}()
	var event map[string]interface{}
	select {
	case message := <-fixture.client.Events:
		event = message["data"].(map[string]interface{})
	case <-time.After(time.Second):
		t.Fatal("navigation event not delivered")
	}
	select {
	case result := <-resultCh:
		t.Fatalf("returned without receipt: %+v", result)
	default:
	}
	if !fixture.notifier.ResolveNavigationWithHost(event["requestId"].(string), fixture.clientID, fixture.hostSession, "/memory-hub", "") {
		t.Fatal("receipt rejected")
	}
	var result tool.ToolCallResult
	select {
	case result = <-resultCh:
	case <-time.After(time.Second):
		t.Fatal("missing confirmed result")
	}
	dispatch, err := builtinCallResult(result)
	if err != nil {
		t.Fatal(err)
	}
	adapter := capability.NewBuiltinRuntimeAdapter(func(context.Context, string, json.RawMessage, capability.ToolInvocationContext) (capability.BuiltinDispatchResult, error) {
		return dispatch, nil
	})
	output := adapter.Execute(fixture.ctx, capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeBuiltin}, capability.ToolInvocationContext{}, nil)
	if output.Status != capability.ToolResultStatusSuccess {
		t.Fatalf("receipt not propagated: %+v", output)
	}
	var envelope tool.ToolCallResult
	if err := json.Unmarshal(output.Structured, &envelope); err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Route    string `json:"route"`
		DeviceID string `json:"deviceId"`
	}
	if err := json.Unmarshal([]byte(envelope.Content), &receipt); err != nil || receipt.Route != "/memory-hub" || receipt.DeviceID != actor.DeviceID.String() {
		t.Fatalf("invalid receipt: %+v err=%v", receipt, err)
	}
}

func TestNavigationModelToolDiscoverableInLargeCatalog(t *testing.T) {
	registry := capability.NewToolRegistry()
	if err := builtin.RegisterUIAgentNavigationTool(t.Context(), registry); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 120; i++ {
		name := fmt.Sprintf("misc_%03d", i)
		if err := registry.Register(t.Context(), capability.ToolDefinition{ID: name, ModelName: name, Source: capability.ToolSourceBuiltin, Name: name, Description: "miscellaneous unrelated utility", Enabled: true, InputSchema: json.RawMessage(`{"type":"object"}`)}); err != nil {
			t.Fatal(err)
		}
	}
	facade := NewToolFacade(registry, nil)
	for _, query := range []string{"请打开记忆页面", "打开插件页面"} {
		items, err := facade.ModelToolsForTask(t.Context(), InvocationScope{SpaceID: "space"}, query, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range items {
			if item.Function.Name == builtin.UIAgentNavigationToolName {
				found = true
			}
		}
		if !found {
			t.Fatalf("navigation missing for %q: %+v", query, items)
		}
	}
}
