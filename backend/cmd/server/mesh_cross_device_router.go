package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/middleware/security"
)

type crossDeviceCommandRequest struct {
	coordination.RemoteCommand
	Operation string          `json:"operation"`
	Input     json.RawMessage `json:"input"`
}

func registerMeshCrossDeviceRouter(group *gin.RouterGroup, services *AppServices, coreID string) {
	group.POST("/cross-device/commands", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.DeviceID == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		if services.DeviceMesh == nil || services.DeviceMesh.CrossDevice == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"message": "跨设备派发闸门不可用"})
			return
		}
		var request crossDeviceCommandRequest
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
			return
		}
		operation := strings.TrimSpace(request.Operation)
		target := strings.TrimSpace(request.TargetDeviceID)
		if operation == "" || target == "" {
			c.JSON(http.StatusBadRequest, gin.H{"message": "operation 与 targetDeviceId 必填"})
			return
		}
		command := request.RemoteCommand
		command.TargetDeviceID = target
		command.Scope.SpaceID = actor.SpaceID.String()
		command.Scope.CoreID = coreID
		command.Scope.InitiatorDeviceID = actor.DeviceID.String()
		policy, err := services.DeviceMesh.Coordination.Get(c.Request.Context(), command.Scope.SpaceID, target)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"message": err.Error()})
			return
		}
		owner := target
		if policy.Coordinated {
			owner = coreID
		}
		command.Scope.Coordinated = policy.Coordinated
		command.Scope.ModeRevision = policy.ModeRevision
		command.Scope.PermissionRevision = policy.PermissionRevision
		command.Scope.TargetPermissionRevision = policy.PermissionRevision
		command.Scope.RoleOwnerID = owner
		command.Scope.ResourceOwnerID = owner
		if command.Deadline.IsZero() {
			command.Deadline = time.Now().Add(5 * time.Minute)
		}
		result, err := services.DeviceMesh.CrossDevice.Dispatch(c.Request.Context(), devicemesh.CrossDeviceInvocation{
			Command:     command,
			RuntimeType: capability.RuntimeTypeInternal,
			Handler:     operation,
			Input:       request.Input,
		})
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, coordination.ErrRemoteCommandUnauthorized), errors.Is(err, coordination.ErrSurfaceOwnerMismatch):
				status = http.StatusForbidden
			case errors.Is(err, devicemesh.ErrDeviceOffline), errors.Is(err, coordination.ErrAckConflict), errors.Is(err, coordination.ErrAckEvidence):
				status = http.StatusServiceUnavailable
			}
			c.JSON(status, gin.H{"message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"structured": result.Structured})
	})
}
