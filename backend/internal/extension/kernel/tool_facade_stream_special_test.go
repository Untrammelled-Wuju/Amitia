package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
)

type noopToolStreamSink struct{}

func (noopToolStreamSink) Emit(context.Context, capability.ToolStreamEvent) error {
	return nil
}

func TestAcquisitionToolsDispatchByIDAndModelName(t *testing.T) {
	ctx := context.Background()
	registry := capability.NewToolRegistry()
	if err := acquisition.RegisterAcquisitionTools(ctx, registry); err != nil {
		t.Fatal(err)
	}
	providers := capability.NewProviderRegistry()
	service, err := acquisition.NewAcquisitionService(acquisition.AcquisitionDependencies{
		CapabilityService: capability.NewCapabilityService(providers),
		ProviderRegistry:  providers,
		SourceRegistry:    acquisition.NewSourceRegistry(),
		InstallerRegistry: &acquisition.InstallerRegistry{},
		PolicyEngine:      acquisition.NewPolicyEngine(),
		DeploymentPlanner: acquisition.NewDeploymentPlanner(),
	})
	if err != nil {
		t.Fatal(err)
	}
	facade := NewToolFacade(registry, nil)
	facade.SetAcquisitionBridge(acquisition.NewAgentCapabilityBridge(service))

	for _, tc := range []struct {
		name, tool, input, status, errorCode, errorText string
	}{
		{"find", acquisition.FindCapabilitiesToolID, `{"capabilityId":"ui.theme"}`, "SUCCESS", "", ""},
		{"find invalid input", acquisition.FindCapabilitiesToolID, `{"capabilityId":`, "FAILED", "INVALID_INPUT", "unexpected end of JSON input"},
		{"find missing capability", acquisition.FindCapabilitiesToolID, `{}`, "FAILED", "FIND_CAPABILITY_FAILED", "capabilityId is required"},
		{"acquire approval", acquisition.AcquireCapabilityToolID, `{"capabilityId":"ui.theme","approval":true}`, "FAILED", "ACQUIRE_CAPABILITY_FAILED", "Model-supplied approval is not a user confirmation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def, ok := registry.GetByModelName(ctx, tc.tool)
			if !ok {
				t.Fatalf("tool %s not registered", tc.tool)
			}
			byName, foundName := facade.ExecuteModelTool(ctx, tc.tool, json.RawMessage(tc.input), InvocationScope{}, "")
			byID, foundID := facade.ExecuteTool(ctx, capability.CapabilityID(def.ID), json.RawMessage(tc.input), InvocationScope{}, "", "")
			for entry, result := range map[string]ToolDispatchResult{"name": byName, "id": byID} {
				if !foundName || !foundID || result.Status != tc.status {
					t.Fatalf("%s: foundName=%v foundID=%v result=%+v", entry, foundName, foundID, result)
				}
				if tc.errorCode != "" && (result.Error == nil || result.Error.Code != tc.errorCode || !strings.Contains(result.Error.Message, tc.errorText) || !strings.Contains(result.VisibleText, tc.errorText)) {
					t.Fatalf("%s: result=%+v error=%+v", entry, result, result.Error)
				}
			}
			if tc.status == "SUCCESS" && (!strings.Contains(string(byName.Output), `"candidates"`) || !strings.Contains(string(byID.Output), `"candidates"`)) {
				t.Fatalf("unexpected results: name=%s id=%s", byName.Output, byID.Output)
			}
		})
	}
}

func TestExecuteModelToolStreamDispatchesAcquisitionTools(t *testing.T) {
	facade := NewToolFacade(nil, nil)
	facade.SetAcquisitionBridge(&acquisition.AgentCapabilityBridge{})

	result, found, err := facade.ExecuteModelToolStream(
		context.Background(),
		acquisition.FindCapabilitiesToolID,
		json.RawMessage(`{"capabilityId":`),
		InvocationScope{},
		"",
		noopToolStreamSink{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("acquisition tool was not dispatched")
	}
	if result.Error == nil || result.Error.Code != "INVALID_INPUT" {
		t.Fatalf("error = %#v, want INVALID_INPUT", result.Error)
	}
}
