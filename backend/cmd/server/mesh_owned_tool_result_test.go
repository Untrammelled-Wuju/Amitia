package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/u-ai/backend/internal/conversationstream"
	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func TestOwnedToolResultIsAcknowledgedInPhysicalDeviceStore(t *testing.T) {
	p := setupMeshLocalDataPort(t)
	db := p.services.KernelContainer.DeviceRegistry.Database()
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES(?,'core','trusted','now','now')`, p.ownerID); err != nil {
		t.Fatal(err)
	}
	service := coordination.NewService(db)
	ctx, scope, finish, err := service.Begin(t.Context(), "core", p.ownerID, p.ownerID, "core", "one", "request")
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	scope.RoleRevision = 3
	ctx = coordination.WithScope(ctx, scope)
	runtime := &devicemesh.Runtime{Coordination: service, LocalDeviceID: p.ownerID, CoreDataPort: p, LocalDeviceDataPort: p}
	p.services.DeviceMesh = runtime
	r := &meshOwnedToolRuntime{services: p.services}
	result := capability.NewToolSuccessResult("invoke", "tool")
	result.Structured = json.RawMessage(`{"text":"device-private"}`)
	reference, err := r.saveOwnedToolResult(ctx, scope, "owned/action", "fingerprint", result)
	if err != nil || reference.OwnerID != p.ownerID || !reference.OwnedToolResult {
		t.Fatalf("owner acknowledgement missing: %+v %v", reference, err)
	}
	resource, err := p.Resource(ctx, scope, "tool-result", "owned/action")
	if err != nil || resource == nil || resource.OwnerID != p.ownerID || resource.Revision != 1 {
		t.Fatalf("device result missing: %+v %v", resource, err)
	}
	var saved ownedToolResultDocument
	if err := json.Unmarshal(resource.Body, &saved); err != nil || saved.Scope != scope || saved.Fingerprint != "fingerprint" || string(saved.Result.Structured) != string(result.Structured) {
		t.Fatalf("owner document incomplete: %+v %v", saved, err)
	}
	if _, err := r.saveOwnedToolResult(ctx, scope, "owned/action", "fingerprint", result); err != nil {
		t.Fatalf("confirmed result replay failed: %v", err)
	}
	result.Structured = json.RawMessage(`{"text":"different"}`)
	if _, err := r.saveOwnedToolResult(ctx, scope, "owned/action", "fingerprint", result); err == nil {
		t.Fatal("same action overwrote confirmed output")
	}
	var otherOwnerCount int
	if err := db.QueryRow(`SELECT count(*) FROM kernel_device_owned_resources WHERE kind='tool-result' AND owner_id<>?`, p.ownerID).Scan(&otherOwnerCount); err != nil || otherOwnerCount != 0 {
		t.Fatalf("result mirrored to Core: %d %v", otherOwnerCount, err)
	}
}

func TestOwnedToolsPinsCoreAndSessionActiveToolsAcrossLargeCatalog(t *testing.T) {
	p := setupMeshLocalDataPort(t)
	db := p.services.KernelContainer.DeviceRegistry.Database()
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES(?,'core','trusted','now','now')`, p.ownerID); err != nil {
		t.Fatal(err)
	}
	service := coordination.NewService(db)
	ctx, scope, finish, err := service.Begin(t.Context(), "core", p.ownerID, p.ownerID, "core", "one", "request")
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	scope.RoleRevision = 3
	ctx = coordination.WithScope(ctx, scope)
	runtime := &devicemesh.Runtime{Coordination: service, LocalDeviceID: p.ownerID, CoreDataPort: p, LocalDeviceDataPort: p}
	p.services.DeviceMesh = runtime

	registry := capability.NewToolRegistry()
	if err := builtin.RegisterCapabilityDiscoverTool(context.Background(), registry); err != nil {
		t.Fatal(err)
	}
	if err := builtin.RegisterUIAgentAppearanceTool(context.Background(), registry); err != nil {
		t.Fatal(err)
	}
	if err := builtin.RegisterUIAgentNavigationTool(context.Background(), registry); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 80; i++ {
		if err := registry.Register(context.Background(), capability.ToolDefinition{
			ID:           fmt.Sprintf("cap.noise.%03d", i),
			ModelName:    fmt.Sprintf("noise_tool_%03d", i),
			Source:       capability.ToolSourceBuiltin,
			Name:         fmt.Sprintf("noise_tool_%03d", i),
			Description:  "查询天气 工具 状态 说明",
			Enabled:      true,
			InputSchema:  json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
			CapabilityID: capability.CapabilityID(fmt.Sprintf("cap.noise.%03d", i)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := registry.Register(context.Background(), capability.ToolDefinition{
		ID:           "cap.session.special",
		ModelName:    "session_special_tool",
		Source:       capability.ToolSourceBuiltin,
		Name:         "session_special_tool",
		Description:  "Completely unrelated description",
		Enabled:      true,
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`),
		CapabilityID: "cap.session.special",
	}); err != nil {
		t.Fatal(err)
	}
	p.services.KernelContainer.ToolRegistry = registry
	p.services.KernelContainer.ToolFacade = kernel.NewToolFacade(registry, nil)

	checkpointBody, err := json.Marshal(map[string]any{
		"status":         "completed",
		"conversationId": "conv-1",
		"runtime": conversationstream.ActiveTurnState{
			TurnID:    "turn-prev",
			RequestID: "req-prev",
			Blocks: []conversationstream.BlockState{
				{
					BlockID:       "turn-prev/tool/call-1",
					BlockSequence: 1,
					Type:          "tool_call",
					Status:        "completed",
					CallID:        "call-1",
					Payload: map[string]any{
						"toolName":  "session_special_tool",
						"arguments": `{}`,
						"result":    `{"ok":true}`,
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &meshOwnedToolRuntime{services: p.services}
	tools, err := r.Tools(ctx, business.Inference{
		Scope:          scope,
		ConversationID: "conv-1",
		Message:        "你刚才到底有没有调用工具？",
		Snapshot: coordination.DataSnapshot{
			Resources: []coordination.Resource{
				{Kind: "checkpoint", ID: "turn/req-prev", UpdatedAt: "2026-12-06T23:34:10Z", Body: checkpointBody},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool, len(tools))
	for _, item := range tools {
		names[item.Function.Name] = true
	}
	for _, want := range []string{builtin.CapabilityDiscoverToolName, builtin.UIAgentAppearanceToolName, builtin.UIAgentNavigationToolName, "session_special_tool"} {
		if !names[want] {
			t.Fatalf("expected tool %q to remain exposed, got=%v", want, names)
		}
	}
}
