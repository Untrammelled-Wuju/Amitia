package main

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/character"
	_ "github.com/u-ai/backend/internal/chat/localmodel/mnn"
	"github.com/u-ai/backend/internal/desktoppet/behavior"
	"github.com/u-ai/backend/internal/desktoppet/installation"
	"github.com/u-ai/backend/internal/desktoppet/readiness"
	"github.com/u-ai/backend/internal/desktoppet/release"
	desktoppetruntime "github.com/u-ai/backend/internal/desktoppet/runtime"
	runtimev1 "github.com/u-ai/backend/internal/desktoppet/runtime/protocol/v1"
	agent "github.com/u-ai/backend/internal/devicemesh/agent"
	"github.com/u-ai/backend/internal/extension"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	mcpapi "github.com/u-ai/backend/internal/extension/mcpruntime/api"
	"github.com/u-ai/backend/internal/middleware"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/notificationruntime"
	"github.com/u-ai/backend/internal/reminder"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/spaceidentity"
	"github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/timeoutpolicy"
	"github.com/u-ai/backend/internal/workbenchterminal"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/pkg/app"
	"github.com/u-ai/backend/pkg/sse"
	"github.com/u-ai/backend/pkg/util"
	"net/http"
	"strings"
	"time"
)

var localMeshHandler *agent.LocalHandler

func setupDeviceAgentRouter(ctx *app.AppContext, services *AppServices) (*gin.Engine, error) {
	gin.SetMode(gin.ReleaseMode)
	r := withRequestContextFallback(gin.New())
	r.Use(gin.Recovery())
	r.Use(middleware.TraceMiddleware())
	r.Use(timeoutpolicy.Headers())
	r.Use(security.CorsMiddleware(security.CorsConfig{
		AllowedOrigins: config.AppCfg.Security.AllowedOrigins,
	}))

	r.GET("/livez", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "alive"})
	})

	r.GET("/readyz", func(c *gin.Context) {
		if services == nil || services.RuntimeOrchestrator == nil {
			c.JSON(503, gin.H{"code": 503, "msg": "not_ready", "data": gin.H{"status": "not_ready", "reason": "orchestrator not initialized"}})
			return
		}
		if localMeshHandler == nil {
			c.JSON(503, gin.H{"code": 503, "msg": "not_ready", "data": gin.H{"status": "not_ready", "reason": "local mesh handler not initialized"}})
			return
		}
		if !localMeshHandler.TaskWorkerSet() {
			c.JSON(503, gin.H{"code": 503, "msg": "not_ready", "data": gin.H{"status": "not_ready", "reason": "task worker not set"}})
			return
		}
		if config.AppCfg.DesktopPetRuntime.Enabled {
			if err := deviceAgentDesktopPetReady(services); err != nil {
				c.JSON(503, gin.H{"code": 503, "msg": err.Error(), "data": gin.H{"status": "not_ready", "reason": err.Error()}})
				return
			}
		}
		c.JSON(200, gin.H{
			"code": 200,
			"msg":  "ready",
			"data": gin.H{"status": "ready"},
		})
	})

	tokenPath := configuredLocalCredentialPath(config.AppCfg.Storage.DataDir)
	localStore, err := security.NewLocalCredentialStore(tokenPath)
	if err != nil {
		return nil, fmt.Errorf("initialize device-agent local credentials: %w", err)
	}

	localAuth := security.LocalRuntimeControlMiddleware(localStore, config.AppCfg.Server.Host)

	if services != nil && services.NativeBridgeRelay != nil {
		localNativeBridge := r.Group("/api")
		localNativeBridge.Use(localAuth)
		setupNativeBridgeRelayBackendActionHandler(services.NativeBridgeRelay, services)
		setupNativeBridgeRelayRoutes(services.NativeBridgeRelay, localNativeBridge)
		setupNativeBridgeBackendActionRoutes(services, localNativeBridge)
	}
	if err := registerDeviceAgentDesktopPetRoutes(r, ctx, services, localStore); err != nil {
		return nil, err
	}

	return r, nil
}

// registerDeviceAgentDesktopPetRoutes exposes only the local desktop-pet body
// and the credentials required by that body. It deliberately does not enable
// FullHTTPAPI: cloud business/chat/memory traffic stays on CloudCore while pet
// packages, installation state, renderer commands and Runtime v1 stay local.
func registerDeviceAgentDesktopPetRoutes(
	r *gin.Engine,
	ctx *app.AppContext,
	services *AppServices,
	localStore *security.LocalCredentialStore,
) error {
	if services == nil {
		return fmt.Errorf("device-agent services are nil")
	}
	if services.DesktopInstanceStore == nil {
		return fmt.Errorf("device-agent desktop instance store is required")
	}

	sessionSvc, err := security.NewDesktopSessionService(
		ctx.DB,
		config.AppCfg.Storage.DataDir,
		localStore,
	)
	if err != nil {
		return fmt.Errorf("initialize device-agent desktop session service: %w", err)
	}
	if err := sessionSvc.RecoverRotationJournals(context.Background()); err != nil {
		return fmt.Errorf("recover device-agent desktop session rotation: %w", err)
	}

	authConfig := security.AuthConfig{
		Mode:             config.AppCfg.Security.Mode,
		LocalCredentials: localStore,
		SpaceID:          spaceidentity.DefaultSpaceID(),
		LocalDeviceID:    runtimeidentity.DeviceID(services.LocalDeviceID),
		ListenAddress:    config.AppCfg.Server.Host,
		AllowedOrigins:   config.AppCfg.Security.AllowedOrigins,
		SessionService:   sessionSvc,
	}
	if localMeshHandler != nil {
		middlewares := deviceAgentLocalMeshMiddlewares(
			security.AuthenticationMiddleware(authConfig),
			security.LocalRuntimeControlMiddleware(localStore, config.AppCfg.Server.Host),
		)
		localMeshHandler.RegisterRoutes(r, middlewares[0], middlewares[1:]...)
	}
	deviceRoles := r.Group("/api")
	deviceRoles.Use(security.AuthenticationMiddleware(authConfig))
	deviceRoles.Use(security.RequireAuthMethod(security.AuthMethodDesktopSession, security.AuthMethodLocalToken))
	character.RegisterCharacterRouter(deviceRoles, ctx, nil)

	// Bootstrap a short-lived renderer/main-process Desktop Session from the
	// root local token. This is the same trust boundary used by local profile.
	localSession := r.Group("/api/local")
	localSession.Use(security.AuthenticationMiddleware(security.AuthConfig{
		Mode:             config.AppCfg.Security.Mode,
		LocalCredentials: localStore,
		SpaceID:          spaceidentity.DefaultSpaceID(),
		ListenAddress:    config.AppCfg.Server.Host,
		AllowedOrigins:   config.AppCfg.Security.AllowedOrigins,
	}))
	localSession.Use(security.RequireAuthMethod(security.AuthMethodLocalToken))
	localSession.POST("/sessions", sessionSvc.CreateSession)

	// Physical backup/export belongs to the retained device Runtime even
	// when business traffic is connected to Cloud Core. Expose the canonical
	// /api/storage surface only behind device-local credentials.
	deviceStorage := r.Group("/api")
	deviceStorage.Use(security.AuthenticationMiddleware(authConfig))
	deviceStorage.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	system.RegisterDeviceDataPortabilityRoutes(deviceStorage, ctx, services.DataPortability)
	if services.Artifact != nil && services.Artifact.Handler != nil {
		services.Artifact.Handler.Register(deviceStorage)
		services.Artifact.Handler.RegisterPublicMedia(r)
	}

	bootstrapTicketRepo := desktoppetruntime.NewBootstrapTicketRepository(ctx.DB)

	// Runtime v1 bootstrap requires a device ownership record. Electron uses a
	// short-lived Desktop Session; the trusted Android/iOS embedded host uses the
	// root loopback local token. Both credentials are device-local authorities.
	localDesktop := r.Group("/api/local")
	localDesktop.Use(security.AuthenticationMiddleware(authConfig))
	localDesktop.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	if services.WorkspaceService != nil {
		// Workspace operations use the canonical /api/workspaces namespace. In
		// cloud mode clients classify that namespace as device-local, so the
		// Device Agent must expose the same API surface instead of letting those
		// calls fall through to Cloud Core's filesystem.
		deviceWorkspace := r.Group("/api")
		deviceWorkspace.Use(security.AuthenticationMiddleware(authConfig))
		deviceWorkspace.Use(security.RequireAuthMethod(
			security.AuthMethodDesktopSession,
			security.AuthMethodLocalToken,
		))
		workspace.NewHandler(services.WorkspaceService).RegisterRoutes(deviceWorkspace)
		terminalHandler := workbenchterminal.NewHandler(services.WorkspaceService, workbenchTerminalTaskVerifier(services.WorkspaceGitHandler))
		terminalHandler.RegisterRoutes(deviceWorkspace)
		terminalHandler.RegisterStreamRoute(r)
		if services.WorkspaceGitHandler != nil {
			services.WorkspaceGitHandler.RegisterRoutes(deviceWorkspace)
		}
	}
	localDesktop.POST("/devices/register", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.SpaceID == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "unauthorized"})
			return
		}
		var request struct {
			DeviceID          string `json:"deviceId" binding:"required"`
			DesktopInstanceID string `json:"desktopInstanceId"`
			Platform          string `json:"platform"`
			AppVersion        string `json:"appVersion"`
		}
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
			return
		}
		request.DeviceID = strings.TrimSpace(request.DeviceID)
		request.DesktopInstanceID = strings.TrimSpace(request.DesktopInstanceID)
		if request.DeviceID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "deviceId is required"})
			return
		}
		switch actor.AuthMethod {
		case security.AuthMethodDesktopSession:
			headerInstanceID := strings.TrimSpace(c.GetHeader("X-Amitia-Desktop-Instance"))
			if headerInstanceID == "" || request.DesktopInstanceID == "" || request.DesktopInstanceID != headerInstanceID {
				c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "desktopInstanceId mismatch"})
				return
			}
		case security.AuthMethodLocalToken:
			// Native mobile runtimes do not have an Electron desktop-instance id.
			// Bind ownership to a deterministic synthetic instance scoped to the
			// already authenticated loopback device instead of accepting caller
			// supplied desktop authority metadata.
			request.DesktopInstanceID = "mobile-native:" + request.DeviceID
		default:
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "msg": "unsupported local auth method"})
			return
		}
		if _, err := services.KernelContainer.DeviceRegistry.EnsureDevice(c.Request.Context(), host_registry.DeviceRecord{
			SpaceID:    actor.SpaceID,
			DeviceID:   runtimeidentity.DeviceID(strings.TrimSpace(request.DeviceID)),
			Platform:   runtimeidentity.Platform(strings.TrimSpace(request.Platform)),
			TrustState: host_registry.DeviceTrustTrusted,
		}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 200, "msg": "ok"})
	})
	localDesktop.POST("/devices/:deviceId/runtime-bootstrap-tickets", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.SpaceID == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "unauthorized"})
			return
		}
		deviceID := strings.TrimSpace(c.Param("deviceId"))
		if deviceID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "deviceId is required"})
			return
		}
		var request struct {
			RuntimeID string `json:"runtimeId"`
		}
		if err := c.ShouldBindJSON(&request); err != nil || strings.TrimSpace(request.RuntimeID) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": util.OriginalErrorMessage(err, "runtimeId is required")})
			return
		}
		if err := services.KernelContainer.DeviceRegistry.RequireTrustedDevice(c.Request.Context(), actor.SpaceID, runtimeidentity.ParseDeviceID(deviceID)); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": err.Error()})
			return
		}
		rawTicket, ticket, err := bootstrapTicketRepo.Create(
			c.Request.Context(),
			string(actor.SpaceID),
			deviceID,
			strings.TrimSpace(request.RuntimeID),
			10*time.Minute,
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"code": 200,
			"msg":  "ok",
			"data": gin.H{
				"ticketId":   ticket.ID,
				"ticket":     rawTicket,
				"spaceId":    ticket.SpaceID,
				"deviceId":   ticket.DeviceID,
				"runtimeId":  ticket.RuntimeID,
				"expiresAt":  ticket.ExpiresAt,
				"ttlSeconds": 600,
			},
		})
	})

	// CoreManager uses this local-admin endpoint for orderly process shutdown in
	// both local and device-agent profiles. Keeping it here avoids force-killing
	// the device-agent while desktop-pet journals/runtime state are being flushed.
	localAdmin := r.Group("/api/local/admin")
	localAdmin.Use(security.LocalAdminAuthenticationMiddleware(security.AuthConfig{
		Mode:                     config.AppCfg.Security.Mode,
		LocalCredentials:         localStore,
		SpaceID:                  spaceidentity.DefaultSpaceID(),
		ListenAddress:            config.AppCfg.Server.Host,
		AllowedOrigins:           config.AppCfg.Security.AllowedOrigins,
		DesktopInstanceValidator: services.DesktopInstanceStore.Validate,
	}))
	localAdmin.Use(security.RequirePermission("system.shutdown"))
	localAdmin.POST("/shutdown", func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil || actor.AuthMethod != security.AuthMethodLocalAdminToken || !actor.IsLocalTrusted {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "msg": "local admin credential required"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{
			"code":                202,
			"msg":                 "shutting down",
			"shutdownOperationId": generateShutdownOpID(),
		})
		go func() {
			time.Sleep(300 * time.Millisecond)
			if triggerShutdown != nil {
				triggerShutdown()
			}
		}()
	})

	// The device-agent HTTP surface is intentionally limited to the desktop-pet
	// namespace. Renderer traffic uses a short-lived Desktop Session; trusted
	// native mobile hosts may use the root local token returned by the runtime bridge.
	// Game packages are device execution artifacts. In cloud mode the desktop
	// uploads them directly to the loopback Device Agent using its Desktop
	// Session; only lightweight runtime control traverses Cloud Core/Device Mesh.
	deviceCenter := r.Group("/api")
	deviceCenter.Use(security.AuthenticationMiddleware(authConfig))
	deviceCenter.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	extension.RegisterExtensionCenterRoutes(deviceCenter, services.Extension)
	if services.Reminders != nil {
		reminderDeviceID := ""
		if services.DeviceMesh != nil {
			reminderDeviceID = services.DeviceMesh.LocalDeviceID
		}
		reminder.RegisterRouter(deviceCenter, services.Reminders, reminderDeviceID)
	}
	if services.NotificationRuntime != nil {
		notificationruntime.RegisterRoutes(deviceCenter, services.NotificationRuntime)
	}
	if services.MCPRuntime != nil {
		mcpapi.RegisterRouter(deviceCenter, ctx, services.MCPRuntime.API)
		mcpapi.RegisterOAuthCallback(r, services.MCPRuntime.API)
	}

	deviceEvents := r.Group("/api")
	deviceEvents.Use(security.AuthenticationMiddleware(authConfig))
	deviceEvents.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	deviceEvents.GET("/proactive-sse", sse.SSEHandler)

	deviceExtensions := r.Group("/api/extensions")
	deviceExtensions.Use(security.AuthenticationMiddleware(authConfig))
	deviceExtensions.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	deviceExtensions.Use(readiness.RejectWritesWhenSafeMode(services.SafeMode))
	extension.RegisterDeviceExecutionPackageRoutes(deviceExtensions, services.Extension)
	extension.RegisterDeviceAgentSkillRoutes(deviceExtensions, services.Extension)
	deviceUIParent := r.Group("/api")
	deviceUIParent.Use(security.AuthenticationMiddleware(authConfig))
	deviceUIParent.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	extension.RegisterDeviceUIRoutes(deviceExtensions, deviceUIParent, services.Extension)

	localWorkflows := r.Group("/api/local")
	localWorkflows.Use(security.AuthenticationMiddleware(authConfig))
	localWorkflows.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	localWorkflows.Use(readiness.RejectWritesWhenSafeMode(services.SafeMode))
	extension.RegisterDeviceExecutionWorkflowRoutes(localWorkflows, services.Extension)

	petAPI := r.Group("/api")
	petAPI.Use(security.AuthenticationMiddleware(authConfig))
	petAPI.Use(security.RequireAuthMethod(
		security.AuthMethodDesktopSession,
		security.AuthMethodLocalToken,
	))
	petAPI.Use(readiness.RejectWritesWhenSafeMode(services.SafeMode))
	{
		extension.NewPetPluginAPI(services.Extension).RegisterRoutes(petAPI.Group("/extensions"))
		installation.RegisterRoutes(petAPI, services.InstallationCoordinator, services.InstallationRepo, services.OwnershipGuard)
		release.RegisterRoutes(petAPI, services.NewReleaseService, services.OwnershipGuard)
		registerImportStagingRoutes(petAPI, services.PathRegistry, services.ImportStagingRepo, services.OwnershipGuard, services.PackageImporter)
		behavior.RegisterRoutes(petAPI, services.BehaviorService)
		runtimev1.RegisterUserRoutes(petAPI, services.DesktopPetRuntimeV1)
	}

	// Runtime v1 WebSocket is local and ticket-authenticated. It is not exposed
	// on the cloud core and does not accept cloud bearer credentials.
	runtimev1.RegisterInternalRoutes(
		r,
		services.DesktopPetRuntimeV1,
		services.SafeMode,
		func(ctx context.Context, rawTicket string, runtimeID runtimeidentity.RuntimeID, deviceID runtimeidentity.DeviceID) (runtimeidentity.SpaceID, error) {
			ticket, err := bootstrapTicketRepo.ConsumeWithValidation(ctx, rawTicket, string(runtimeID), string(deviceID))
			if err != nil {
				return "", err
			}
			return runtimeidentity.SpaceID(ticket.SpaceID), nil
		},
	)

	return nil
}

func deviceAgentLocalMeshMiddlewares(
	authenticate gin.HandlerFunc,
	localControl gin.HandlerFunc,
) []gin.HandlerFunc {
	return []gin.HandlerFunc{authenticate, localControl}
}

func deviceAgentDesktopPetReady(services *AppServices) error {
	if services == nil {
		return fmt.Errorf("desktop pet services not initialized")
	}
	if services.InstallationProjectionBridge == nil || !services.InstallationProjectionBridge.IsRunning() {
		return fmt.Errorf("desktop pet installation projection bridge not running")
	}
	if services.InstallationDesiredOutbox == nil || !services.InstallationDesiredOutbox.IsRunning() {
		return fmt.Errorf("desktop pet installation desired outbox worker not running")
	}
	if services.InstallationRecoveryWorker == nil || !services.InstallationRecoveryWorker.IsRunning() {
		return fmt.Errorf("desktop pet installation recovery worker not running")
	}
	if services.ReleaseRecoveryWorker == nil || !services.ReleaseRecoveryWorker.IsRunning() {
		return fmt.Errorf("desktop pet release recovery worker not running")
	}
	if services.ReleaseEventOutboxDispatcher == nil || !services.ReleaseEventOutboxDispatcher.IsRunning() {
		return fmt.Errorf("desktop pet release event outbox dispatcher not running")
	}
	if services.BehaviorService == nil || !services.BehaviorService.IsRunning() {
		return fmt.Errorf("desktop pet behavior service not running")
	}
	if services.DesktopPetRuntimeV1 == nil || !services.DesktopPetRuntimeV1.IsStarted() {
		return fmt.Errorf("desktop pet runtime v1 not running")
	}
	if services.RuntimeDomainEventConsumer == nil || !services.RuntimeDomainEventConsumer.IsRunning() {
		return fmt.Errorf("desktop pet runtime domain event consumer not running")
	}
	return nil
}

func setLocalMeshHandler(h *agent.LocalHandler) {
	localMeshHandler = h
}

func deviceAgentProviderCore(profile runtimeprofile.Profile, localCore string, credential *agent.StoredCredential) string {
	if profile.IsCore() || credential == nil {
		return localCore
	}
	return credential.SpaceID.String()
}

func platformFromGOOS(goos string) runtimeidentity.Platform {
	switch strings.ToLower(strings.TrimSpace(goos)) {
	case "android":
		return runtimeidentity.PlatformAndroid
	case "ios":
		return runtimeidentity.PlatformIOS
	case "windows":
		return runtimeidentity.PlatformWindows
	case "darwin":
		return runtimeidentity.PlatformDarwin
	case "linux":
		return runtimeidentity.PlatformLinux
	default:
		return runtimeidentity.PlatformUnknown
	}
}
