package business

import (
	"context"
	"errors"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

func (e *Engine) CharacterCatalog(ctx context.Context, request Request, includeDisabled bool) ([]coordination.Role, error) {
	if request.SpaceID == "" || request.DeviceID == "" || request.DeviceID != request.TargetDeviceID || request.RequestID == "" {
		return nil, coordination.ErrWrongOwner
	}
	catalog, ok := e.data.(coordination.RoleCatalogPort)
	if !ok {
		return nil, errors.New("character catalog unavailable")
	}
	current, scope, finish, err := e.beginRequest(ctx, request, "", request.RequestID)
	if err != nil {
		return nil, err
	}
	defer finish()
	if err := e.coordination.RequireCapability(current, scope.SpaceID, scope.InitiatorDeviceID, scope.TargetDeviceID, "ai.chat"); err != nil {
		return nil, err
	}
	roles, err := catalog.ListOwnedRoleCatalog(current, scope, includeDisabled)
	if err != nil {
		return nil, err
	}
	return roles, e.coordination.Validate(current, scope)
}
