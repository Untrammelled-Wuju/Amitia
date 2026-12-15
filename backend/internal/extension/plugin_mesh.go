package extension

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	protocol "github.com/u-ai/backend/internal/deviceruntime/protocol"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/middleware/security"
)

const PluginMeshInvoke = "extension.plugin.invoke"

type pluginMeshInvokeRequest struct {
	ExtensionID string          `json:"extensionId"`
	ToolID      string          `json:"toolId"`
	Input       json.RawMessage `json:"input,omitempty"`
}

func RegisterDevicePluginMeshHandlers(dispatcher WorkflowDeviceRuntimeDispatcher, runtime *Runtime) {
	if dispatcher == nil || runtime == nil {
		return
	}
	dispatcher.RegisterCancellable(PluginMeshInvoke, func(ctx context.Context, invoke protocol.RuntimeInvokePayload) (*protocol.RuntimeResultPayload, error) {
		if runtime == nil || runtime.Kernel == nil || runtime.Kernel.Container() == nil || runtime.Kernel.Container().ToolFacade == nil {
			return nil, errors.New("extension tool facade unavailable")
		}
		var req pluginMeshInvokeRequest
		if len(invoke.Input) > 0 {
			if err := json.Unmarshal(invoke.Input, &req); err != nil {
				return nil, err
			}
		}
		req.ExtensionID = strings.TrimSpace(req.ExtensionID)
		req.ToolID = strings.TrimSpace(req.ToolID)
		if req.ExtensionID == "" || req.ToolID == "" {
			return nil, errors.New("extensionId and toolId are required")
		}
		container := runtime.Kernel.Container()
		if container.ToolRegistry == nil {
			return nil, errors.New("extension tool registry unavailable")
		}
		def, ok := container.ToolRegistry.Get(ctx, req.ToolID)
		if !ok {
			return nil, errors.New("tool not found: " + req.ToolID)
		}
		if def.ExtensionID != "" && def.ExtensionID != req.ExtensionID {
			return nil, errors.New("tool " + req.ToolID + " does not belong to extension " + req.ExtensionID)
		}
		if len(req.Input) == 0 {
			req.Input = json.RawMessage(`{}`)
		}
		result, _ := container.ToolFacade.ExecuteTool(ctx, capability.CapabilityID(req.ToolID), req.Input, kernel.InvocationScope{
			SpaceID:   invoke.SpaceID.String(),
			DeviceID:  invoke.DeviceID.String(),
			RequestID: uuid.NewString(),
		}, uuid.NewString(), "")
		if result.Error != nil {
			msg := result.Error.Message
			if msg == "" {
				msg = result.Error.Code
			}
			if msg == "" {
				msg = result.VisibleText
			}
			return nil, errors.New(msg)
		}
		out := result.Output
		if len(out) == 0 {
			out = json.RawMessage(`{}`)
		}
		return meshResult(invoke, out)
	})
}

type PluginMeshAPI struct {
	runtime *Runtime
}

func NewPluginMeshAPI(runtime *Runtime) *PluginMeshAPI {
	return &PluginMeshAPI{runtime: runtime}
}

func (api *PluginMeshAPI) RegisterRoutes(group *gin.RouterGroup) {
	if group == nil {
		return
	}
	group.GET("/packages/:extensionId/devices", api.listExtensionDevices)
	group.POST("/packages/:extensionId/devices/:deviceId/invoke", api.invokeDevicePluginTool)
	group.GET("/packages/:extensionId/device-state", api.listDeviceStates)
	group.PUT("/packages/:extensionId/device-state", api.setDeviceState)
	group.GET("/packages/:extensionId/lease", api.getDeviceLeases)
	group.POST("/packages/:extensionId/lease/acquire", api.acquireDeviceLease)
	group.POST("/packages/:extensionId/lease/release", api.releaseDeviceLease)
}

func (api *PluginMeshAPI) listExtensionDevices(c *gin.Context) {
	if api == nil || api.runtime == nil || api.runtime.WorkflowDeviceControl == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "device mesh control plane unavailable"})
		return
	}
	devices, err := api.runtime.WorkflowDeviceControl.ListDevices(c.Request.Context(), authenticatedSpaceID(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"devices": devices})
}

func (api *PluginMeshAPI) invokeDevicePluginTool(c *gin.Context) {
	if api == nil || api.runtime == nil || api.runtime.WorkflowDeviceControl == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "device mesh control plane unavailable"})
		return
	}
	extID := strings.TrimSpace(c.Param("extensionId"))
	deviceID := strings.TrimSpace(c.Param("deviceId"))
	var body struct {
		ToolID string          `json:"toolId" binding:"required"`
		Input  json.RawMessage `json:"input"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	payload, err := json.Marshal(pluginMeshInvokeRequest{
		ExtensionID: extID,
		ToolID:      strings.TrimSpace(body.ToolID),
		Input:       body.Input,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	out, err := api.runtime.WorkflowDeviceControl.Invoke(c.Request.Context(), authenticatedSpaceID(c), deviceID, PluginMeshInvoke, payload)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	var decoded any
	if len(out) > 0 && json.Unmarshal(out, &decoded) == nil {
		c.JSON(http.StatusOK, gin.H{"result": decoded})
		return
	}
	c.JSON(http.StatusOK, gin.H{"result": string(out)})
}

func (api *PluginMeshAPI) listDeviceStates(c *gin.Context) {
	if api == nil || api.runtime == nil || api.runtime.Kernel == nil || api.runtime.Kernel.Container() == nil || api.runtime.Kernel.Container().ExtensionDeviceStateStore == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "extension device state store unavailable"})
		return
	}
	extID := strings.TrimSpace(c.Param("extensionId"))
	deviceID := strings.TrimSpace(c.Query("deviceId"))
	stateKey := strings.TrimSpace(c.Query("stateKey"))
	spaceID := authenticatedSpaceID(c)
	store := api.runtime.Kernel.Container().ExtensionDeviceStateStore
	if stateKey != "" && deviceID != "" {
		rec, found, err := store.Get(c.Request.Context(), spaceID, extID, deviceID, stateKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if !found {
			c.JSON(http.StatusOK, gin.H{"item": nil})
			return
		}
		c.JSON(http.StatusOK, gin.H{"item": rec})
		return
	}
	items, err := store.List(c.Request.Context(), spaceID, extID, deviceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (api *PluginMeshAPI) setDeviceState(c *gin.Context) {
	if api == nil || api.runtime == nil || api.runtime.Kernel == nil || api.runtime.Kernel.Container() == nil || api.runtime.Kernel.Container().ExtensionDeviceStateStore == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "extension device state store unavailable"})
		return
	}
	extID := strings.TrimSpace(c.Param("extensionId"))
	var body struct {
		DeviceID string          `json:"deviceId"`
		StateKey string          `json:"stateKey" binding:"required"`
		Value    json.RawMessage `json:"value"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	deviceID := strings.TrimSpace(body.DeviceID)
	if deviceID == "" {
		if actor := security.GetActor(c); actor != nil {
			deviceID = actor.DeviceID.String()
		}
	}
	rec, err := api.runtime.Kernel.Container().ExtensionDeviceStateStore.Set(c.Request.Context(), authenticatedSpaceID(c), extID, deviceID, body.StateKey, body.Value)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"item": rec})
}

func (api *PluginMeshAPI) getDeviceLeases(c *gin.Context) {
	if api == nil || api.runtime == nil || api.runtime.Kernel == nil || api.runtime.Kernel.Container() == nil || api.runtime.Kernel.Container().ExtensionDeviceLeaseStore == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "extension device lease store unavailable"})
		return
	}
	extID := strings.TrimSpace(c.Param("extensionId"))
	leaseKey := strings.TrimSpace(c.Query("leaseKey"))
	spaceID := authenticatedSpaceID(c)
	store := api.runtime.Kernel.Container().ExtensionDeviceLeaseStore
	if leaseKey != "" {
		rec, found, err := store.Get(c.Request.Context(), spaceID, extID, leaseKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if !found {
			c.JSON(http.StatusOK, gin.H{"item": nil})
			return
		}
		c.JSON(http.StatusOK, gin.H{"item": rec})
		return
	}
	items, err := store.ListByExtension(c.Request.Context(), spaceID, extID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (api *PluginMeshAPI) acquireDeviceLease(c *gin.Context) {
	if api == nil || api.runtime == nil || api.runtime.Kernel == nil || api.runtime.Kernel.Container() == nil || api.runtime.Kernel.Container().ExtensionDeviceLeaseStore == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "extension device lease store unavailable"})
		return
	}
	extID := strings.TrimSpace(c.Param("extensionId"))
	var body struct {
		LeaseKey         string          `json:"leaseKey"`
		DeviceID         string          `json:"deviceId"`
		SessionID        string          `json:"sessionId"`
		Metadata         json.RawMessage `json:"metadata"`
		TTLSeconds       int             `json:"ttlSeconds"`
		ExpectedRevision *int64          `json:"expectedRevision"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	deviceID := strings.TrimSpace(body.DeviceID)
	if deviceID == "" {
		if actor := security.GetActor(c); actor != nil {
			deviceID = actor.DeviceID.String()
		}
	}
	rec, err := api.runtime.Kernel.Container().ExtensionDeviceLeaseStore.Acquire(
		c.Request.Context(),
		authenticatedSpaceID(c),
		extID,
		body.LeaseKey,
		deviceID,
		strings.TrimSpace(body.SessionID),
		body.Metadata,
		body.TTLSeconds,
		body.ExpectedRevision,
	)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, sqlite.ErrLeaseOccupied) || errors.Is(err, sqlite.ErrLeaseRevisionConflict) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"item": rec})
}

func (api *PluginMeshAPI) releaseDeviceLease(c *gin.Context) {
	if api == nil || api.runtime == nil || api.runtime.Kernel == nil || api.runtime.Kernel.Container() == nil || api.runtime.Kernel.Container().ExtensionDeviceLeaseStore == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "extension device lease store unavailable"})
		return
	}
	extID := strings.TrimSpace(c.Param("extensionId"))
	var body struct {
		LeaseKey         string `json:"leaseKey"`
		DeviceID         string `json:"deviceId"`
		ExpectedRevision *int64 `json:"expectedRevision"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	deviceID := strings.TrimSpace(body.DeviceID)
	if deviceID == "" {
		if actor := security.GetActor(c); actor != nil {
			deviceID = actor.DeviceID.String()
		}
	}
	rec, err := api.runtime.Kernel.Container().ExtensionDeviceLeaseStore.Release(
		c.Request.Context(),
		authenticatedSpaceID(c),
		extID,
		body.LeaseKey,
		deviceID,
		body.ExpectedRevision,
	)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, sqlite.ErrLeaseNotOwner) {
			status = http.StatusForbidden
		} else if errors.Is(err, sqlite.ErrLeaseRevisionConflict) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"item": rec})
}
