package javascript_main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/event"
	"github.com/u-ai/backend/internal/extension/kernel/runtime"
)

const eventFallbackE2EGate = "AMITIA_JS_MAIN_EVENT_E2E"

func TestEventDeliveryFallsBackToRuntimeTool(t *testing.T) {
	if os.Getenv(eventFallbackE2EGate) != "1" {
		t.Skip("javascript_main: real subprocess event fallback e2e disabled; set AMITIA_JS_MAIN_EVENT_E2E=1 to run")
	}
	nodePath, pluginHostPath := resolveCrashE2EArtifacts(t)

	workDir := t.TempDir()
	entry := filepath.Join(workDir, "entry.cjs")
	content := `function activate(ctx) {
  ctx.handlers.bindTool("evaluate", async function (input) {
    throw new Error("EVENT_RECEIVED:" + input.eventId + ":" + input.eventTypeId + ":" + input.payload.title);
  });
}
globalThis.defineExtension({ id: "com.example/event-fallback", name: "event-fallback", activate: activate });
`
	writeTestFile(t, entry, content)

	factory := NewRuntimeFactory()
	host, err := factory.Create(context.Background(), CreateHostRequest{
		ExtensionID:      "com.example/event-fallback",
		ModuleID:        "main",
		Entry:            entry,
		NodePath:         nodePath,
		PluginHostPath:   pluginHostPath,
		WorkingDirectory: workDir,
		AllowedContributions: []AllowedContribution{
			{ContributionID: "evaluate", EntryType: "tool", EntryName: "evaluate"},
		},
		ResourceLimits: runtime.DefaultResourceLimits(),
	})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = host.Stop(stopCtx, "test cleanup")
		_ = host.cleanupProcess()
	}()

	startResult := host.Start(ctx)
	if !startResult.Success {
		t.Fatalf("start host failed: reason=%s err=%v steps=%+v", startResult.Reason, startResult.Err, startResult.Steps)
	}
	if host.State() != HostStateReady {
		t.Fatalf("expected ready host, got %s", host.State())
	}

	adapter := NewEventDeliveryAdapter(factory)
	sub := &event.ResolvedSubscription{
		Definition: event.EventSubscriptionDefinition{
			ContributionID: "sub-1",
			ExtensionID:    "com.example/event-fallback",
			ModuleID:       "main",
			EventTypeID:    "workflow.completed",
			Entry:          "evaluate",
			Timeout:        5 * time.Second,
		},
		Effective: event.SubscriptionEffectiveState{Enabled: true, PermissionGranted: true, ScopeValid: true, DependenciesReady: true, RuntimeAvailable: true},
	}
	delivery := event.Delivery{
		DeliveryID:     "delivery-1",
		EventID:        "event-1",
		SubscriptionID: "sub-1",
		ExtensionID:    "com.example/event-fallback",
		ModuleID:       "main",
		Attempt:        1,
	}
	envelope := event.EventEnvelope{
		EventID:      "event-1",
		EventTypeID:  "workflow.completed",
		EventVersion: 1,
		Payload:      json.RawMessage(`{"title":"任务完成"}`),
		OccurredAt:   time.Now().UTC(),
		PublishedAt:  time.Now().UTC(),
	}
	deliveryErr := adapter.HandleDelivery(ctx, delivery, envelope, sub)
	if deliveryErr == nil {
		t.Fatal("expected runtime entry error to propagate through event fallback")
	}
	if !strings.Contains(deliveryErr.Error(), "EVENT_RECEIVED:event-1:workflow.completed:任务完成") {
		t.Fatalf("unexpected event fallback error: %v", deliveryErr)
	}
}
