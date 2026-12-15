package main

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/interaction"
)

func (p *meshLocalDataPort) ownedRuntimeContext(ctx context.Context, scope coordination.ExecutionScope, query coordination.DataQuery) (map[string]json.RawMessage, error) {
	if scope.ResourceOwnerID != p.ownerID || (scope.RoleOwnerID != p.ownerID && scope.RoleOwnerID != scope.CoreID) {
		return nil, coordination.ErrWrongOwner
	}
	interactionScope := interaction.InteractionScope{SpaceID: p.ownerID, CharacterID: scope.RoleID, ConversationID: query.ConversationID, Channel: "web", RequestID: scope.RequestID, TurnID: scope.TurnID}
	if query.ChatRuntime != nil {
		interactionScope.Channel, interactionScope.Source, interactionScope.PeerID = query.ChatRuntime.Channel, query.ChatRuntime.Source, query.ChatRuntime.PeerID
		interactionScope.Message, interactionScope.IsInternal = query.ChatRuntime.Message, query.ChatRuntime.IsInternal
	}
	loaders := []interaction.ContextLoader{interaction.NewUnresolvedThreadContextLoader(p.services.DB)}
	if p.services.Temporal != nil {
		loaders = append(loaders, interaction.NewTemporalContextLoader(p.services.Temporal))
	}
	if p.services.KernelContainer.ToolFacade != nil {
		provider := newKernelExtensionContextProvider(p.services.KernelContainer.ToolFacade, p.services.KernelContainer.PluginActivation)
		loaders = append(loaders, interaction.NewLifeContextLoader(provider), interaction.NewPromptExtensionContextLoader(provider))
	}
	result := map[string]json.RawMessage{}
	for _, loader := range loaders {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		loadContext, cancel := context.WithTimeout(ctx, loader.Timeout())
		value, err := loader.Load(loadContext, interactionScope, "owned-role-"+strconv.FormatInt(scope.RoleRevision, 10))
		cancel()
		if err != nil {
			value = interaction.FieldUnavailable[any](loader.Name())
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		result[loader.Name()] = raw
	}
	return result, coordination.ValidateCurrent(ctx)
}
