package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/enablement"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/interaction"
)

func (r *meshOwnedToolRuntime) roleStateProvider(ctx context.Context) (capability.ToolDefinition, bool) {
	container := r.services.KernelContainer
	if container == nil || container.ToolFacade == nil || container.PermissionBroker == nil {
		return capability.ToolDefinition{}, false
	}
	for _, provider := range container.ToolFacade.ListContextProviders(ctx, "chat.role.state") {
		if provider.Internal && provider.Source == capability.ToolSourcePlugin && provider.ExtensionID != "" {
			result := container.PermissionBroker.Evaluate(ctx, permission.PermissionEvaluationRequest{
				Subject:      permission.SubjectForExtension(provider.ExtensionID),
				Requirements: []permission.PermissionRequirement{{PermissionID: "character.read", Scope: permission.ScopeGlobalOnly()}},
			})
			switch result.Decision {
			case permission.DecisionAllow, permission.DecisionAllowPersistent, permission.DecisionAllowSession, permission.DecisionAllowOnce:
				return provider, true
			}
		}
	}
	return capability.ToolDefinition{}, false
}

func (r *meshOwnedToolRuntime) callRoleState(ctx context.Context, inference business.Inference, provider capability.ToolDefinition, phase string, data map[string]any) (json.RawMessage, error) {
	container := r.services.KernelContainer
	if err := coordination.ValidateCurrent(ctx); err != nil {
		return nil, err
	}
	input, err := json.Marshal(map[string]any{"phase": phase, "characterId": inference.Scope.RoleID, "data": data})
	if err != nil {
		return nil, err
	}
	if _, err := container.PluginActivation.EnsureActivated(ctx, provider.ExtensionID, enablement.TriggerExplicit); err != nil {
		return nil, err
	}
	call := "role-state/" + phase + "/" + inference.Scope.RequestID
	scope := ownedToolScope(inference, call)
	scope.Message = ""
	result, found := container.ToolFacade.ExecuteTool(ctx, capability.CapabilityID(provider.ID), input, scope, call, call+"/"+inference.Scope.RoleID)
	if !found || result.Error != nil || !strings.EqualFold(result.Status, "success") {
		return nil, fmt.Errorf("role state provider %s %s: %s %+v %s %s", provider.ID, phase, result.Status, result.Error, result.VisibleText, result.Output)
	}
	return result.Output, nil
}

func (r *meshOwnedToolRuntime) roleStateSnapshot(ctx context.Context, inference business.Inference) (coordination.DataSnapshot, error) {
	snapshot := inference.Snapshot
	snapshot.RuntimeContext = maps.Clone(snapshot.RuntimeContext)
	delete(snapshot.RuntimeContext, "psyche")
	provider, ok := r.roleStateProvider(ctx)
	if !ok {
		return snapshot, nil
	}
	raw, err := r.callRoleState(ctx, inference, provider, "read", map[string]any{})
	if err != nil {
		return snapshot, err
	}
	var response struct {
		Enabled *bool                    `json:"enabled"`
		State   *interaction.PsycheState `json:"state"`
		Epoch   string                   `json:"epoch"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return snapshot, fmt.Errorf("decode %s: %w", provider.ID, err)
	}
	if response.Enabled == nil {
		return snapshot, fmt.Errorf("%s: missing enabled in %s", provider.ID, raw)
	}
	if !*response.Enabled {
		return snapshot, nil
	}
	if response.State == nil || response.Epoch == "" {
		return snapshot, fmt.Errorf("%s: missing state or epoch in %s", provider.ID, raw)
	}
	field, err := json.Marshal(interaction.FieldReady(*response.State, provider.ID, response.Epoch))
	if err != nil {
		return snapshot, err
	}
	if snapshot.RuntimeContext == nil {
		snapshot.RuntimeContext = map[string]json.RawMessage{}
	}
	snapshot.RuntimeContext["psyche"] = field
	return snapshot, nil
}

func (r *meshOwnedToolRuntime) commitRoleState(ctx context.Context, inference business.Inference, generation business.Generation, messageID string) error {
	if len(generation.StateEffects) == 0 || generation.Partial || generation.Suppressed || inference.Preview {
		return nil
	}
	provider, ok := r.roleStateProvider(ctx)
	if !ok {
		return nil
	}
	var runtime interaction.RuntimeAssembly
	if err := json.Unmarshal(generation.StateEffects, &runtime); err != nil {
		return err
	}
	field := runtime.Context.Psyche
	if field.Status != interaction.LoadStatusReady || field.Source != provider.ID {
		return nil
	}
	data := map[string]any{"epoch": field.Version, "messageId": messageID, "appraisal": runtime.Appraisal, "at": runtime.AssembledAt}
	if runtime.Context.Relationship.Status == interaction.LoadStatusReady {
		data["relationship"] = runtime.Context.Relationship.Value
	}
	if runtime.Context.Needs.Status == interaction.LoadStatusReady {
		data["needs"] = runtime.Context.Needs.Value.Needs
	}
	if runtime.Context.Beliefs.Status == interaction.LoadStatusReady {
		data["beliefs"] = runtime.Context.Beliefs.Value.Beliefs
	}
	_, err := r.callRoleState(ctx, inference, provider, "commit", data)
	return err
}
