package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	scopepkg "github.com/u-ai/backend/internal/extension/kernel/scope"
)

type navigationPipelineResolver struct{}

func (navigationPipelineResolver) ResolveRuntimeExecution(_ context.Context, def capability.ToolDefinition, _ capability.ToolInvocationContext) (capability.RuntimeExecutionRoute, error) {
	return capability.RuntimeExecutionRoute{Binding: def.Runtime}, nil
}

type navigationPipelineSink struct{}

func (navigationPipelineSink) Emit(context.Context, capability.ToolStreamEvent) error { return nil }

func TestNavigationThroughModelExecutionPipeline(t *testing.T) {
	fixture := newSSEUITestFixture(t)
	builtin.SetUINavigationRunner(fixture.notifier)
	t.Cleanup(func() { builtin.SetUINavigationRunner(nil) })
	registry := capability.NewToolRegistry()
	if err := builtin.RegisterUIAgentNavigationTool(t.Context(), registry); err != nil {
		t.Fatal(err)
	}
	scopeStore := scopepkg.NewMemoryScopeStore()
	scopeManager := scopepkg.NewScopeManager(scopeStore, scopepkg.NewScopeEvaluator(scopeStore, nil))
	if err := ensureCoreToolScopeBindings(t.Context(), registry, scopeManager); err != nil {
		t.Fatal(err)
	}
	scopeGate := execution.NewScopeGate()
	scopeGate.ScopeManager = scopeManager
	permissionRegistry := permission.NewPermissionDefinitionRegistry()
	host_api.RegisterPermissionDefinitions(permissionRegistry)
	broker := permission.NewDefaultPermissionBroker(permissionRegistry, permission.NewMemoryPermissionStorage())
	defer broker.Close()
	gate := execution.NewPermissionGate()
	gate.Broker = broker
	adapters := capability.NewRuntimeAdapterRegistry()
	adapters.Register(capability.RuntimeTypeBuiltin, capability.NewBuiltinRuntimeAdapter(func(ctx context.Context, name string, input json.RawMessage, inv capability.ToolInvocationContext) (capability.BuiltinDispatchResult, error) {
		result, ok := tool.ExecuteWithContextAndCancel(ctx, builtinToolExecutionContext(ctx, inv), name, string(input))
		if !ok {
			return capability.BuiltinDispatchResult{}, fmt.Errorf("tool failed: %s", result.Content)
		}
		return builtinCallResult(result)
	}))
	pipeline := &execution.ExecutionPipeline{InputValidator: execution.NewInputValidator(), ScopeGate: scopeGate, ScopeStore: scopeStore, PermissionGate: gate, TimeoutCtrl: execution.NewTimeoutController(30 * time.Second), Dispatcher: execution.NewRuntimeDispatcher(adapters, navigationPipelineResolver{}), ResultValidator: execution.NewResultValidator(), ToolResolver: func(ctx context.Context, id string) (capability.ToolDefinition, error) {
		if def, ok := registry.Get(ctx, id); ok {
			return def, nil
		}
		return capability.ToolDefinition{}, fmt.Errorf("missing tool %s", id)
	}}
	facade := NewToolFacade(registry, pipeline)
	scope := InvocationScope{SpaceID: fixture.spaceID, CharacterID: "role", ConversationID: "chat", Message: "请打开记忆页面", RequestID: "request", ToolCallID: "call"}
	resultCh := make(chan ToolDispatchResult, 1)
	go func() {
		result, _, err := facade.ExecuteModelToolStream(fixture.ctx, builtin.UIAgentNavigationToolName, json.RawMessage(`{"route":"/memory"}`), scope, "", navigationPipelineSink{})
		if err != nil {
			result.Error = &ToolDispatchError{Message: err.Error()}
		}
		resultCh <- result
	}()
	var event map[string]interface{}
	select {
	case message := <-fixture.client.Events:
		event = message["data"].(map[string]interface{})
	case result := <-resultCh:
		t.Fatalf("pipeline failed before navigation: %+v", result)
	case <-time.After(2 * time.Second):
		t.Fatal("navigation event not delivered")
	}
	if !fixture.notifier.ResolveNavigationWithHost(event["requestId"].(string), fixture.clientID, fixture.hostSession, "/memory", "") {
		t.Fatal("receipt rejected")
	}
	select {
	case result := <-resultCh:
		if result.Error != nil || result.Status != "success" {
			t.Fatalf("pipeline failed: %+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pipeline failed to return receipt")
	}
	scope.ToolCallID = "call-unknown"
	go func() {
		result, _, err := facade.ExecuteModelToolStream(fixture.ctx, builtin.UIAgentNavigationToolName, json.RawMessage(`{"route":"/memory"}`), scope, "", navigationPipelineSink{})
		if err != nil {
			result.Error = &ToolDispatchError{Message: err.Error()}
		}
		resultCh <- result
	}()
	select {
	case message := <-fixture.client.Events:
		event = message["data"].(map[string]interface{})
	case result := <-resultCh:
		t.Fatalf("pipeline failed before uncertain receipt: %+v", result)
	case <-time.After(2 * time.Second):
		t.Fatal("second navigation event not delivered")
	}
	if !fixture.notifier.ResolveNavigationWithHost(event["requestId"].(string), fixture.clientID, fixture.hostSession, "", "original client navigation error") {
		t.Fatal("failure receipt rejected")
	}
	select {
	case result := <-resultCh:
		if result.Status != "unknown" || result.Error == nil || !strings.Contains(result.Error.Message, "original client navigation error") || result.Error.Retryable {
			t.Fatalf("uncertain result lost: %+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing uncertain pipeline result")
	}
	bindings, err := scopeManager.ListBindings(t.Context(), scopepkg.ScopeBindingFilter{SubjectType: scopepkg.SubjectTool, SubjectID: "builtin.uiagent.navigate"})
	if err != nil || len(bindings) != 1 {
		t.Fatalf("navigation scope binding: %+v %v", bindings, err)
	}
	if err := scopeManager.Unbind(t.Context(), bindings[0].BindingID); err != nil {
		t.Fatal(err)
	}
	scope.ToolCallID = "call-denied"
	denied, _, err := facade.ExecuteModelToolStream(fixture.ctx, builtin.UIAgentNavigationToolName, json.RawMessage(`{"route":"/memory"}`), scope, "", navigationPipelineSink{})
	if err != nil || denied.Status == "success" || denied.Error == nil || denied.Error.Code != capability.ErrorCodeScopeDenied {
		t.Fatalf("missing scope accepted: %+v %v", denied, err)
	}
	select {
	case event := <-fixture.client.Events:
		t.Fatalf("navigation dispatched without scope: %+v", event)
	default:
	}
}
