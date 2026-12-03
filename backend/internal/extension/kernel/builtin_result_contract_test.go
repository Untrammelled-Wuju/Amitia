package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func TestBuiltinResultContractPropagatesStatusAndOriginalError(t *testing.T) {
	cases := []struct {
		input  tool.ToolCallResult
		status capability.ToolResultStatus
	}{
		{tool.ToolCallResult{Status: tool.ToolStatusSuccess, Content: "done"}, capability.ToolResultStatusSuccess},
		{tool.ErrorResult("failure", "original failure detail"), capability.ToolResultStatusFailed},
		{tool.CancelledResult("original cancel detail"), capability.ToolResultStatusCancelled},
		{tool.UnknownResult("unknown", "original unknown detail"), capability.ToolResultStatusUnknown},
		{tool.ToolCallResult{Status: tool.ToolStatusPartialSuccess, Content: "partial original detail"}, capability.ToolResultStatusUnknown},
	}
	for _, tc := range cases {
		dispatch, err := builtinCallResult(tc.input)
		if err != nil {
			t.Fatal(err)
		}
		adapter := capability.NewBuiltinRuntimeAdapter(func(context.Context, string, json.RawMessage, capability.ToolInvocationContext) (capability.BuiltinDispatchResult, error) {
			return dispatch, nil
		})
		got := adapter.Execute(context.Background(), capability.RuntimeBinding{RuntimeType: capability.RuntimeTypeBuiltin}, capability.ToolInvocationContext{}, nil)
		if got.Status != tc.status || !strings.Contains(string(got.Structured), tc.input.Content) {
			t.Fatalf("input=%+v got=%+v", tc.input, got)
		}
		if tc.status != capability.ToolResultStatusSuccess && (got.Error == nil || !strings.Contains(got.Error.Message, tc.input.Content) || got.Error.Retryable) {
			t.Fatalf("lost original error: %+v", got)
		}
	}
}
