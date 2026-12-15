package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel"
)

func TestExtensionWakeupRequestIDDeterministic(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	req := kernel.AgentWakeRequest{
		ExtensionID:    "com.example/ext",
		ModuleID:       "main",
		SpaceID:        "space-1",
		EventType:      "world.tick",
		IdempotencyKey: "evt-42",
	}
	a := extensionWakeupRequestID(req, now)
	b := extensionWakeupRequestID(req, now.Add(time.Minute))
	if a != b || !strings.HasPrefix(a, "ext-wake:") {
		t.Fatalf("unexpected deterministic wakeup request id: a=%s b=%s", a, b)
	}

	raw := json.RawMessage(`{"x":1}`)
	if len(raw) == 0 {
		t.Fatal("unexpected empty raw json")
	}
}
