package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/spaceidentity"
)

func resolveHostRequestSpaceID(ctx context.Context, req host_api.CallRequest) string {
	if s := strings.TrimSpace(req.SpaceID); s != "" {
		return s
	}
	if actor, ok := auth.FromContext(ctx); ok && actor != nil && actor.SpaceID != "" {
		return actor.SpaceID.String()
	}
	return spaceidentity.DefaultSpaceID()
}

func resolveHostRequestDeviceID(ctx context.Context, req host_api.CallRequest, fallbackDeviceID string) string {
	if actor, ok := auth.FromContext(ctx); ok && actor != nil && actor.DeviceID != "" {
		return actor.DeviceID.String()
	}
	if s := strings.TrimSpace(fallbackDeviceID); s != "" {
		return s
	}
	return strings.TrimSpace(req.ExecutionContext.DeviceID.String())
}

func overlayHostRoute(
	method host_api.Method,
	operation string,
	risk host_api.RiskLevel,
	sideEffect host_api.SideEffectLevel,
	deps HostAPIRouteDeps,
) routeDef {
	return routeDef{
		method:          method,
		riskLevel:       risk,
		sideEffectLevel: sideEffect,
		timeout:         overlayResponseTimeout + 5*time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			if deps.UIHostNotifier == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeUIHostUnavailable, Message: ErrOverlayHostUnavailable.Error()},
				}, nil
			}
			payload := map[string]interface{}{}
			if len(req.Input) > 0 {
				if err := json.Unmarshal(req.Input, &payload); err != nil {
					return host_api.CallResult{
						Status: host_api.StatusFailed,
						Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
					}, nil
				}
			}
			overlayID, _ := payload["overlayId"].(string)
			if (operation == "open" || operation == "update" || operation == "close") && strings.TrimSpace(overlayID) == "" {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: "overlayId is required"},
				}, nil
			}
			extID := string(req.RuntimeIdentity.ExtensionID)
			out, err := deps.UIHostNotifier.Overlay(ctx, extID, operation, payload)
			if err != nil {
				code := host_api.ErrorCodeInternal
				if errors.Is(err, ErrOverlayHostUnavailable) {
					code = host_api.ErrorCodeUIHostUnavailable
				}
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: code, Message: err.Error()},
				}, nil
			}
			if len(out) == 0 {
				out = json.RawMessage(`{}`)
			}
			return host_api.CallResult{Status: host_api.StatusSuccess, Output: out}, nil
		},
	}
}

func deviceListHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodDeviceList,
		riskLevel:       host_api.RiskLow,
		sideEffectLevel: host_api.SideEffectReadOnly,
		timeout:         10 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			control := deps.DeviceMeshControl.Get()
			if control == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "device mesh control plane is unavailable"},
				}, nil
			}
			spaceID := resolveHostRequestSpaceID(ctx, req)
			devices, err := control.ListDevices(ctx, spaceID)
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			output, err := json.Marshal(map[string]any{"devices": devices})
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			return host_api.CallResult{Status: host_api.StatusSuccess, Output: output}, nil
		},
	}
}

func devicePluginInvokeHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodDevicePluginInvoke,
		riskLevel:       host_api.RiskHigh,
		sideEffectLevel: host_api.SideEffectExternal,
		timeout:         45 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			control := deps.DeviceMeshControl.Get()
			if control == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "device mesh control plane is unavailable"},
				}, nil
			}
			var p struct {
				TargetDeviceID string          `json:"targetDeviceId"`
				ToolID         string          `json:"toolId"`
				Input          json.RawMessage `json:"input"`
			}
			if err := json.Unmarshal(req.Input, &p); err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
				}, nil
			}
			if strings.TrimSpace(p.TargetDeviceID) == "" || strings.TrimSpace(p.ToolID) == "" {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: "targetDeviceId and toolId are required"},
				}, nil
			}
			spaceID := resolveHostRequestSpaceID(ctx, req)
			extID := string(req.RuntimeIdentity.ExtensionID)
			raw, err := control.InvokePlugin(ctx, spaceID, strings.TrimSpace(p.TargetDeviceID), extID, strings.TrimSpace(p.ToolID), p.Input)
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeUpstream, Message: err.Error()},
				}, nil
			}
			if len(raw) == 0 {
				raw = json.RawMessage(`{}`)
			}
			return host_api.CallResult{Status: host_api.StatusSuccess, Output: raw}, nil
		},
	}
}

func deviceStateGetHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodDeviceStateGet,
		riskLevel:       host_api.RiskLow,
		sideEffectLevel: host_api.SideEffectReadOnly,
		timeout:         5 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			if deps.DeviceStateStore == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "extension device state store unavailable"},
				}, nil
			}
			var p struct {
				StateKey string `json:"stateKey"`
				DeviceID string `json:"deviceId"`
			}
			if err := json.Unmarshal(req.Input, &p); err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
				}, nil
			}
			if strings.TrimSpace(p.StateKey) == "" {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: "stateKey is required"},
				}, nil
			}
			deviceID := strings.TrimSpace(p.DeviceID)
			if deviceID == "" {
				deviceID = resolveHostRequestDeviceID(ctx, req, deps.LocalDeviceID)
			}
			rec, found, err := deps.DeviceStateStore.Get(ctx, resolveHostRequestSpaceID(ctx, req), string(req.RuntimeIdentity.ExtensionID), deviceID, p.StateKey)
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			if !found {
				return host_api.CallResult{Status: host_api.StatusSuccess, Output: json.RawMessage(`null`)}, nil
			}
			output, err := json.Marshal(rec)
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			return host_api.CallResult{Status: host_api.StatusSuccess, Output: output}, nil
		},
	}
}

func deviceStateSetHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodDeviceStateSet,
		riskLevel:       host_api.RiskMedium,
		sideEffectLevel: host_api.SideEffectWrite,
		timeout:         5 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			if deps.DeviceStateStore == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "extension device state store unavailable"},
				}, nil
			}
			var p struct {
				StateKey string          `json:"stateKey"`
				DeviceID string          `json:"deviceId"`
				Value    json.RawMessage `json:"value"`
			}
			if err := json.Unmarshal(req.Input, &p); err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
				}, nil
			}
			if strings.TrimSpace(p.StateKey) == "" {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: "stateKey is required"},
				}, nil
			}
			deviceID := strings.TrimSpace(p.DeviceID)
			if deviceID == "" {
				deviceID = resolveHostRequestDeviceID(ctx, req, deps.LocalDeviceID)
			}
			rec, err := deps.DeviceStateStore.Set(ctx, resolveHostRequestSpaceID(ctx, req), string(req.RuntimeIdentity.ExtensionID), deviceID, p.StateKey, p.Value)
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			output, err := json.Marshal(rec)
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			return host_api.CallResult{Status: host_api.StatusSuccess, Output: output}, nil
		},
	}
}

func deviceStateListHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodDeviceStateList,
		riskLevel:       host_api.RiskLow,
		sideEffectLevel: host_api.SideEffectReadOnly,
		timeout:         5 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			if deps.DeviceStateStore == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "extension device state store unavailable"},
				}, nil
			}
			var p struct {
				DeviceID string `json:"deviceId"`
			}
			if len(req.Input) > 0 {
				if err := json.Unmarshal(req.Input, &p); err != nil {
					return host_api.CallResult{
						Status: host_api.StatusFailed,
						Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
					}, nil
				}
			}
			items, err := deps.DeviceStateStore.List(ctx, resolveHostRequestSpaceID(ctx, req), string(req.RuntimeIdentity.ExtensionID), p.DeviceID)
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			output, err := json.Marshal(map[string]any{"items": items})
			if err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
				}, nil
			}
			return host_api.CallResult{Status: host_api.StatusSuccess, Output: output}, nil
		},
	}
}
