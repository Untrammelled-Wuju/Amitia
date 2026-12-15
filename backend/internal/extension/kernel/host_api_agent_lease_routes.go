package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
)

var ErrAgentWakeRateLimited = errors.New("agent wake rate limited")

func agentWakeHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodAgentWake,
		riskLevel:       host_api.RiskMedium,
		sideEffectLevel: host_api.SideEffectExternal,
		timeout:         30 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			port := deps.AgentWakeup.Get()
			if port == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "agent wakeup port unavailable"},
				}, nil
			}
			var p struct {
				EventType      string          `json:"eventType"`
				Payload        json.RawMessage `json:"payload"`
				CharacterID    string          `json:"characterId"`
				ConversationID string          `json:"conversationId"`
				Channel        string          `json:"channel"`
				IdempotencyKey string          `json:"idempotencyKey"`
				SourceDeviceID string          `json:"sourceDeviceId"`
			}
			if err := json.Unmarshal(req.Input, &p); err != nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
				}, nil
			}
			eventType := strings.TrimSpace(p.EventType)
			if eventType == "" {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: "eventType is required"},
				}, nil
			}
			charID := strings.TrimSpace(p.CharacterID)
			if charID == "" {
				charID = strings.TrimSpace(req.CharacterID)
			}
			convID := strings.TrimSpace(p.ConversationID)
			if convID == "" {
				convID = strings.TrimSpace(req.ConversationID)
			}
			channel := strings.TrimSpace(p.Channel)
			if channel == "" {
				channel = strings.TrimSpace(req.Channel)
			}
			sourceDeviceID := strings.TrimSpace(p.SourceDeviceID)
			if sourceDeviceID == "" {
				sourceDeviceID = resolveHostRequestDeviceID(ctx, req, deps.LocalDeviceID)
			}
			payload := p.Payload
			if len(payload) == 0 {
				payload = json.RawMessage(`{}`)
			}
			res, err := port.WakeExtensionAgent(ctx, AgentWakeRequest{
				ExtensionID:    string(req.RuntimeIdentity.ExtensionID),
				ModuleID:       string(req.RuntimeIdentity.ModuleID),
				SpaceID:        resolveHostRequestSpaceID(ctx, req),
				CharacterID:    charID,
				ConversationID: convID,
				Channel:        channel,
				SourceDeviceID: sourceDeviceID,
				EventType:      eventType,
				Payload:        payload,
				IdempotencyKey: strings.TrimSpace(p.IdempotencyKey),
				HostSessionID:  strings.TrimSpace(req.InvocationID),
			})
			if err != nil {
				code := host_api.ErrorCodeInternal
				if errors.Is(err, ErrAgentWakeRateLimited) {
					code = host_api.ErrorCodeRateLimited
				}
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: code, Message: err.Error()},
				}, nil
			}
			output, err := json.Marshal(res)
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

func leaseAcquireHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodLeaseAcquire,
		riskLevel:       host_api.RiskMedium,
		sideEffectLevel: host_api.SideEffectWrite,
		timeout:         5 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			if deps.LeaseStore == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "extension device lease store unavailable"},
				}, nil
			}
			var p struct {
				LeaseKey         string          `json:"leaseKey"`
				DeviceID         string          `json:"deviceId"`
				SessionID        string          `json:"sessionId"`
				Metadata         json.RawMessage `json:"metadata"`
				TTLSeconds       int             `json:"ttlSeconds"`
				ExpectedRevision *int64          `json:"expectedRevision"`
			}
			if len(req.Input) > 0 {
				if err := json.Unmarshal(req.Input, &p); err != nil {
					return host_api.CallResult{
						Status: host_api.StatusFailed,
						Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
					}, nil
				}
			}
			deviceID := strings.TrimSpace(p.DeviceID)
			if deviceID == "" {
				deviceID = resolveHostRequestDeviceID(ctx, req, deps.LocalDeviceID)
			}
			sessionID := strings.TrimSpace(p.SessionID)
			rec, err := deps.LeaseStore.Acquire(
				ctx,
				resolveHostRequestSpaceID(ctx, req),
				string(req.RuntimeIdentity.ExtensionID),
				p.LeaseKey,
				deviceID,
				sessionID,
				p.Metadata,
				p.TTLSeconds,
				p.ExpectedRevision,
			)
			if err != nil {
				code := host_api.ErrorCodeInternal
				if errors.Is(err, sqlite.ErrLeaseOccupied) || errors.Is(err, sqlite.ErrLeaseRevisionConflict) {
					code = host_api.ErrorCodeStateConflict
				}
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: code, Message: err.Error()},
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

func leaseReleaseHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodLeaseRelease,
		riskLevel:       host_api.RiskMedium,
		sideEffectLevel: host_api.SideEffectWrite,
		timeout:         5 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			if deps.LeaseStore == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "extension device lease store unavailable"},
				}, nil
			}
			var p struct {
				LeaseKey         string `json:"leaseKey"`
				DeviceID         string `json:"deviceId"`
				ExpectedRevision *int64 `json:"expectedRevision"`
			}
			if len(req.Input) > 0 {
				if err := json.Unmarshal(req.Input, &p); err != nil {
					return host_api.CallResult{
						Status: host_api.StatusFailed,
						Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
					}, nil
				}
			}
			deviceID := strings.TrimSpace(p.DeviceID)
			if deviceID == "" {
				deviceID = resolveHostRequestDeviceID(ctx, req, deps.LocalDeviceID)
			}
			rec, err := deps.LeaseStore.Release(
				ctx,
				resolveHostRequestSpaceID(ctx, req),
				string(req.RuntimeIdentity.ExtensionID),
				p.LeaseKey,
				deviceID,
				p.ExpectedRevision,
			)
			if err != nil {
				code := host_api.ErrorCodeInternal
				if errors.Is(err, sqlite.ErrLeaseNotOwner) {
					code = host_api.ErrorCodePermissionDenied
				} else if errors.Is(err, sqlite.ErrLeaseRevisionConflict) {
					code = host_api.ErrorCodeStateConflict
				}
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: code, Message: err.Error()},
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

func leaseStatusHostRoute(deps HostAPIRouteDeps) routeDef {
	return routeDef{
		method:          host_api.MethodLeaseStatus,
		riskLevel:       host_api.RiskLow,
		sideEffectLevel: host_api.SideEffectReadOnly,
		timeout:         5 * time.Second,
		handler: func(ctx context.Context, req host_api.CallRequest) (host_api.CallResult, error) {
			if deps.LeaseStore == nil {
				return host_api.CallResult{
					Status: host_api.StatusFailed,
					Error:  &host_api.Error{Code: host_api.ErrorCodeHostUnavailable, Message: "extension device lease store unavailable"},
				}, nil
			}
			var p struct {
				LeaseKey string `json:"leaseKey"`
			}
			if len(req.Input) > 0 {
				if err := json.Unmarshal(req.Input, &p); err != nil {
					return host_api.CallResult{
						Status: host_api.StatusFailed,
						Error:  &host_api.Error{Code: host_api.ErrorCodeInputInvalid, Message: err.Error()},
					}, nil
				}
			}
			spaceID := resolveHostRequestSpaceID(ctx, req)
			extID := string(req.RuntimeIdentity.ExtensionID)
			if strings.TrimSpace(p.LeaseKey) != "" {
				rec, found, err := deps.LeaseStore.Get(ctx, spaceID, extID, p.LeaseKey)
				if err != nil {
					return host_api.CallResult{
						Status: host_api.StatusFailed,
						Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
					}, nil
				}
				var item any
				if found {
					item = rec
				}
				output, err := json.Marshal(map[string]any{"item": item})
				if err != nil {
					return host_api.CallResult{
						Status: host_api.StatusFailed,
						Error:  &host_api.Error{Code: host_api.ErrorCodeInternal, Message: err.Error()},
					}, nil
				}
				return host_api.CallResult{Status: host_api.StatusSuccess, Output: output}, nil
			}
			items, err := deps.LeaseStore.ListByExtension(ctx, spaceID, extID)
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
