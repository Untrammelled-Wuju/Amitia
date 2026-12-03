package builtin

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

type testNavigationRunner struct {
	calls   int
	failure error
}

func (r *testNavigationRunner) NavigateOriginatingUI(_ context.Context, route string) (map[string]interface{}, error) {
	r.calls++
	if r.failure != nil {
		return nil, r.failure
	}
	return map[string]interface{}{"route": route, "requestId": "r", "deviceId": "d", "hostSessionId": "s", "hostClientId": "c"}, nil
}

type testUncertainNavigation struct{ error }

func (testUncertainNavigation) NavigationOutcomeUnknown() bool { return true }

func TestUIAgentNavigationContract(t *testing.T) {
	old := uiNavigationRunner
	runner := &testNavigationRunner{}
	SetUINavigationRunner(runner)
	t.Cleanup(func() { SetUINavigationRunner(old) })
	registry := capability.NewToolRegistry()
	if err := RegisterUIAgentNavigationTool(t.Context(), registry); err != nil {
		t.Fatal(err)
	}
	definition, ok := registry.GetByModelName(t.Context(), UIAgentNavigationToolName)
	if !ok || !tool.HasHandler(definition.Runtime.HandlerName) || definition.Retryable || !definition.HasSideEffects {
		t.Fatalf("invalid definition: %+v", definition)
	}
	actor := &auth.ActorContext{PrincipalType: auth.PrincipalTrustedDevice, SpaceID: "space", DeviceID: "device"}
	ctx := tool.ToolExecutionContext{Context: auth.WithActor(t.Context(), actor), SpaceID: "space"}
	for _, args := range []map[string]interface{}{{"route": "https://example.com"}, {"route": "//example.com"}, {"route": "/memory", "deviceId": "other"}} {
		got := uiNavigationToolHandler(t.Context(), ctx, args)
		if got.Status != tool.ToolStatusFailed || runner.calls != 0 {
			t.Fatalf("invalid input executed: %+v", got)
		}
	}
	wrong := ctx
	wrong.SpaceID = "other"
	if got := uiNavigationToolHandler(t.Context(), wrong, map[string]interface{}{"route": "/memory"}); got.Status != tool.ToolStatusFailed || runner.calls != 0 {
		t.Fatalf("cross space executed: %+v", got)
	}
	got := uiNavigationToolHandler(t.Context(), ctx, map[string]interface{}{"route": "/memory"})
	if got.Status != tool.ToolStatusSuccess || !strings.Contains(got.Content, "/memory") || runner.calls != 1 {
		t.Fatalf("success missing receipt: %+v", got)
	}
	runner.failure = testUncertainNavigation{errors.New("original lost receipt")}
	got = uiNavigationToolHandler(t.Context(), ctx, map[string]interface{}{"route": "/memory"})
	if got.Status != tool.ToolStatusUnknown || !strings.Contains(got.Content, "original lost receipt") {
		t.Fatalf("unknown outcome lost: %+v", got)
	}
}
