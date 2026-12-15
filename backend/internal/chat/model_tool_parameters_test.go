package chat

import (
	"encoding/json"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
)

func TestModelToolParametersNormalizesRequiredArray(t *testing.T) {
	parsedNullRequired, err := tool.ParseParametersSchema(json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"nested":{"type":"object","properties":{},"required":null}},"required":null}`))
	if err != nil {
		t.Fatalf("parse schema: %v", err)
	}

	cases := []struct {
		name   string
		params tool.Parameters
	}{
		{
			name:   "nil required on struct",
			params: tool.Parameters{Type: "object", Properties: map[string]tool.Property{"query": {Type: "string"}}},
		},
		{
			name:   "explicit null required in raw schema",
			params: parsedNullRequired,
		},
		{
			name:   "empty parameters fallback",
			params: tool.Parameters{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(modelToolParameters(tc.params))
			if err != nil {
				t.Fatalf("marshal modelToolParameters: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatalf("unmarshal encoded schema: %v", err)
			}
			required, ok := decoded["required"].([]any)
			if !ok || required == nil {
				t.Fatalf("expected non-nil required array, got %s", encoded)
			}
			if props, ok := decoded["properties"].(map[string]any); ok {
				if nested, ok := props["nested"].(map[string]any); ok {
					nestedReq, ok := nested["required"].([]any)
					if !ok || nestedReq == nil {
						t.Fatalf("expected non-nil nested required array, got %s", encoded)
					}
				}
			}
		})
	}
}
