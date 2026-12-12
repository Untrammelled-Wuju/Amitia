// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	goruntime "runtime"
	runtimedebug "runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/config"
	"github.com/u-ai/backend/internal/agent"
	"github.com/u-ai/backend/internal/agentplatform"
	"github.com/u-ai/backend/internal/agentrun"
	"github.com/u-ai/backend/internal/asr"
	channelinbound "github.com/u-ai/backend/internal/channel/inbound"
	channelsandbox "github.com/u-ai/backend/internal/channel/sandbox"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/desktoppet/behavior"
	"github.com/u-ai/backend/internal/desktoppet/doctor"
	"github.com/u-ai/backend/internal/desktoppet/installation"
	"github.com/u-ai/backend/internal/desktoppet/readiness"
	"github.com/u-ai/backend/internal/desktoppet/release"
	"github.com/u-ai/backend/internal/desktoppet/release/importer"
	"github.com/u-ai/backend/internal/desktoppet/runtime"
	runtimev1 "github.com/u-ai/backend/internal/desktoppet/runtime/protocol/v1"
	desktoppetsecurity "github.com/u-ai/backend/internal/desktoppet/security"
	devicemeshagent "github.com/u-ai/backend/internal/devicemesh/agent"
	devicemeshlan "github.com/u-ai/backend/internal/devicemesh/lan"
	devicemeshpairing "github.com/u-ai/backend/internal/devicemesh/pairing"
	devicemeshserver "github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/deviceruntime/protocol"
	"github.com/u-ai/backend/internal/embedding_config"
	"github.com/u-ai/backend/internal/extension"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	"github.com/u-ai/backend/internal/extension/kernel/wasm_runtime"
	"github.com/u-ai/backend/internal/extension/mcpruntime/api"
	"github.com/u-ai/backend/internal/gamehost/control"
	"github.com/u-ai/backend/internal/gamehost/domain"
	"github.com/u-ai/backend/internal/gamehost/management"
	"github.com/u-ai/backend/internal/imagegen"
	"github.com/u-ai/backend/internal/imageintelligence"
	iosnativebackground "github.com/u-ai/backend/internal/iosnative/background"
	"github.com/u-ai/backend/internal/knowledge"
	"github.com/u-ai/backend/internal/middleware"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/nativebridge"
	"github.com/u-ai/backend/internal/notificationruntime"
	"github.com/u-ai/backend/internal/reminder"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeorchestrator"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/safety"
	"github.com/u-ai/backend/internal/securityaudit"
	"github.com/u-ai/backend/internal/spaceidentity"
	"github.com/u-ai/backend/internal/sync"
	"github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/temporal"
	"github.com/u-ai/backend/internal/timeoutpolicy"
	"github.com/u-ai/backend/internal/tts"
	"github.com/u-ai/backend/internal/userfeedback"
	"github.com/u-ai/backend/internal/vision"
	"github.com/u-ai/backend/internal/workbenchbrowser"
	"github.com/u-ai/backend/internal/workbenchtasks"
	"github.com/u-ai/backend/internal/workbenchterminal"
	"github.com/u-ai/backend/internal/workspace"
	"github.com/u-ai/backend/log"
	"github.com/u-ai/backend/pkg/app"
	"github.com/u-ai/backend/pkg/util"
	amitialog "log"
)

func publicRuntimeCapabilities(services *AppServices) gin.H {
	if services == nil {
		return gin.H{
			"runtimeProfile": "unknown",
			"capabilities": gin.H{
				"gameMode":             false,
				"devicePluginRuntime":  false,
				"deviceExecutionPlane": false,
				"localUIEndpoints":     false,
			},
		}
	}

	policy := services.RuntimePolicy
	profileConsistent := services.RuntimeProfile.IsValid() && policy.Profile == services.RuntimeProfile
	if !profileConsistent {
		return gin.H{
			"runtimeProfile": "unknown",
			"capabilities": gin.H{
				"gameMode":             false,
				"devicePluginRuntime":  false,
				"deviceExecutionPlane": false,
				"localUIEndpoints":     false,
			},
		}
	}

	gameHostAvailable := services.KernelContainer != nil && services.KernelContainer.GameHost != nil
	localGameModeAvailable := services.RuntimeProfile == runtimeprofile.ProfileLocal &&
		policy.FullHTTPAPI && policy.LocalUIEndpoints && policy.DevicePluginRuntime && gameHostAvailable
	remoteGameModeAvailable := services.RuntimeProfile == runtimeprofile.ProfileCloudCore &&
		policy.FullHTTPAPI && services.DeviceMesh != nil && services.DeviceMesh.Hub != nil && services.DeviceMesh.PendingInvocations != nil
	gameModeAvailable := localGameModeAvailable || remoteGameModeAvailable
	return gin.H{
		"runtimeProfile": services.RuntimeProfile.String(),
		"capabilities": gin.H{
			"gameMode":             gameModeAvailable,
			"devicePluginRuntime":  policy.DevicePluginRuntime,
			"deviceExecutionPlane": policy.DeviceExecutionPlane,
			"localUIEndpoints":     policy.LocalUIEndpoints,
		},
	}
}

type runtimeReadinessSource interface {
	Snapshot() runtimeorchestrator.RuntimeSnapshot
}

func writeRuntimeReadiness(c *gin.Context, orchestrator runtimeReadinessSource) {
	if orchestrator == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code": http.StatusServiceUnavailable,
			"msg":  "blocked",
			"data": gin.H{"status": "blocked", "reason": "orchestrator not initialized"},
		})
		return
	}
	snapshot := orchestrator.Snapshot()
	if live, ok := orchestrator.(interface {
		RefreshHealth(context.Context) runtimeorchestrator.RuntimeSnapshot
	}); ok {
		snapshot = live.RefreshHealth(c.Request.Context())
	}
	overallStatus := "ready"
	if snapshot.IsBlocked() {
		overallStatus = "blocked"
	} else if snapshot.State == runtimeorchestrator.OrchestratorDegraded || snapshot.DegradedCount > 0 {
		overallStatus = "degraded"
	}
	failingComponents := make([]gin.H, 0)
	for id, component := range snapshot.Components {
		if component.State != runtimeorchestrator.StateDegraded && component.State != runtimeorchestrator.StateFailed {
			continue
		}
		failingComponents = append(failingComponents, gin.H{
			"id":       id,
			"state":    component.State,
			"required": component.Required,
			"error":    component.LastError,
		})
	}
	result := gin.H{
		"status":        overallStatus,
		"state":         snapshot.State,
		"blockingCount": snapshot.BlockingCount,
		"degradedCount": snapshot.DegradedCount,
		"readyCount":    snapshot.ReadyCount,
		"failedCount":   snapshot.FailedCount,
		"components":    failingComponents,
		"timestamp":     snapshot.Timestamp,
	}
	httpStatus := http.StatusOK
	if snapshot.IsBlocked() {
		httpStatus = http.StatusServiceUnavailable
	}
	c.JSON(httpStatus, gin.H{"code": httpStatus, "msg": overallStatus, "data": result})
}

func setupRouter(ctx *app.AppContext, services *AppServices, bootstrap *runtimeBootstrap) (*gin.Engine, error) {
	if config.AppCfg.Server.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := withRequestContextFallback(gin.New())
	r.Use(requestCredentialRedaction(), gin.Logger(), requestPanicRecovery())
	r.Use(middleware.TraceMiddleware())
	r.Use(timeoutpolicy.Headers())
	r.Use(security.CorsMiddleware(security.CorsConfig{
		AllowedOrigins: config.AppCfg.Security.AllowedOrigins,
	}))

	bootstrapTicketRepo := runtime.NewBootstrapTicketRepository(ctx.DB)

	tokenPath := configuredLocalCredentialPath(config.AppCfg.Storage.DataDir)
	localCredentialStore, err := security.NewLocalCredentialStore(tokenPath)
	if err != nil {
		return nil, fmt.Errorf("initialize local credential store: %w", err)
	}

	r.GET("/livez", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "alive"})
	})

	r.GET("/readyz", func(c *gin.Context) {
		writeRuntimeReadiness(c, services.RuntimeOrchestrator)
	})

	systemSvc := system.NewService(ctx, services.RuntimeProfile)
	if services.SettingsCatalog != nil {
		systemSvc.AttachSettingsCatalog(services.SettingsCatalog)
	}
	if services.KernelContainer != nil && services.KernelContainer.RuntimeMaintenance != nil {
		services.KernelContainer.RuntimeMaintenance.SetProvider(kernelRuntimeMaintenanceAdapter{service: systemSvc})
	}
	if services.KernelContainer != nil {
		if err := systemSvc.AttachTaskRuntime(services.KernelContainer.TaskRuntimeService); err != nil {
			return nil, fmt.Errorf("initialize task maintenance policy: %w", err)
		}
	}
	systemHandler := system.NewHandler(systemSvc, ctx.DB, services.Chat, services.UnifiedEntry, services.Reconciliation, services.MemoryConsumers)
	if services.KernelContainer != nil {
		systemHandler.SetApprovalBroker(services.KernelContainer.ApprovalBroker)
	}

	spaceStore := spaceidentity.DefaultStore()
	if spaceStore == nil {
		spaceStore, err = spaceidentity.InitializeDefault(config.AppCfg.Storage.DataDir)
		if err != nil {
			return nil, fmt.Errorf("initialize canonical space identity: %w", err)
		}
	}
	spaceID := spaceStore.SpaceID()
	if services.KernelContainer != nil && services.KernelContainer.ChatImport != nil {
		services.KernelContainer.ChatImport.SetProvider(chatImportHostAdapter{
			handler:  systemHandler,
			services: services,
			coreID:   spaceID,
		})
	}
	if services.KernelContainer != nil && services.KernelContainer.Storage != nil {
		services.KernelContainer.Storage.SetProvider(storageHostAdapter{
			service:  systemSvc,
			services: services,
			coreID:   spaceID,
		})
	}
	if services.KernelContainer != nil && services.KernelContainer.ChatLogs != nil {
		services.KernelContainer.ChatLogs.SetProvider(chatLogsHostAdapter{
			services: services,
			coreID:   spaceID,
		})
	}
	agentPlatformOwnerID := ""
	if services.AgentPlatform != nil {
		if err := services.AgentPlatform.SeedAgentTemplates(context.Background()); err != nil {
			return nil, fmt.Errorf("initialize agent templates: %w", err)
		}
		owner, ownerErr := services.AgentPlatform.EnsureLocalOwner(context.Background(), spaceID, "本地用户")
		if ownerErr != nil {
			return nil, fmt.Errorf("initialize agent platform owner: %w", ownerErr)
		}
		agentPlatformOwnerID = owner.ID
	}

	var webAccessSvc *security.WebAccessService
	if services.RuntimeProfile == runtimeprofile.ProfileCloudCore {
		webAccessSvc, err = security.NewWebAccessService(config.AppCfg.Storage.DataDir)
		if err != nil {
			return nil, fmt.Errorf("initialize cloud web access service: %w", err)
		}
	}

	public := r.Group("/api/public")
	if webAccessSvc != nil {
		public.Use(security.RequireWebAccessForDeclaredBrowser(webAccessSvc))
		security.RegisterWebAccessPublicRoutes(public, webAccessSvc)
	}
	public.GET("/core/info", func(c *gin.Context) {
		identity := spaceStore.Identity()
		c.JSON(http.StatusOK, gin.H{"code": 200, "msg": "ok", "data": gin.H{
			"cloudId": identity.InstanceID, "instanceId": identity.InstanceID, "spaceId": identity.SpaceID,
			"runtimeProfile": services.RuntimeProfile.String(), "pairingRequired": services.RuntimeProfile == runtimeprofile.ProfileCloudCore,
		}})
	})

	public.GET("/onboarding/status", systemHandler.OnboardingStatus)
	public.GET("/health", systemHandler.Health)
	public.GET("/runtime/capabilities", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"code": 200,
			"msg":  "操作成功",
			"data": publicRuntimeCapabilities(services),
		})
	})

	sessionSvc, err := security.NewDesktopSessionService(ctx.DB, config.AppCfg.Storage.DataDir, localCredentialStore)
	if err != nil {
		return nil, fmt.Errorf("initialize desktop session service: %w", err)
	}

	if err := sessionSvc.RecoverRotationJournals(context.Background()); err != nil {
		return nil, fmt.Errorf("recover local token rotation: %w", err)
	}

	var localMeshIdentity *devicemeshagent.LocalIdentity
	var localCoreDeviceID runtimeidentity.DeviceID
	if services.RuntimeProfile.IsCore() {
		localMeshIdentity, err = devicemeshagent.NewIdentityStore(config.AppCfg.Storage.DataDir).Load()
		if err != nil {
			return nil, fmt.Errorf("initialize local mesh identity: %w", err)
		}
		localCoreDeviceID = localMeshIdentity.DeviceID
		if services.DeviceMesh == nil || services.DeviceMesh.DeviceReg == nil {
			return nil, fmt.Errorf("local mesh identity requires device registry")
		}
		platform, err := runtimeidentity.ParsePlatform(goruntime.GOOS)
		if err != nil {
			return nil, fmt.Errorf("initialize local mesh platform: %w", err)
		}
		if _, err := services.DeviceMesh.DeviceReg.EnsureDevice(context.Background(), host_registry.DeviceRecord{
			SpaceID: runtimeidentity.ParseSpaceID(spaceID), DeviceID: localMeshIdentity.DeviceID,
			Platform: platform, TrustState: host_registry.DeviceTrustTrusted,
		}); err != nil {
			return nil, fmt.Errorf("register local mesh identity: %w", err)
		}
		if err := services.DeviceMesh.Coordination.InitializeCoreConsole(context.Background(), spaceID, localMeshIdentity.DeviceID.String(), true); err != nil {
			return nil, fmt.Errorf("initialize Core console ownership: %w", err)
		}
		if err := services.DeviceMesh.Coordination.CoordinateTrustedDevices(context.Background(), spaceID, localMeshIdentity.DeviceID.String()); err != nil {
			amitialog.Printf("[original-error] coordinate trusted center devices: %v", err)
		}
		if err := services.DeviceMesh.BindLocalCapabilityExposure(context.Background(), spaceID); err != nil {
			return nil, fmt.Errorf("bind local capability exposure: %w", err)
		}
	}
	newAuthConfig := func(mode string) security.AuthConfig {
		cfg := security.AuthConfig{
			Mode: mode, LocalCredentials: localCredentialStore, SpaceID: spaceID,
			ListenAddress: config.AppCfg.Server.Host, AllowedOrigins: config.AppCfg.Security.AllowedOrigins,
			SessionService: sessionSvc,
		}
		if localMeshIdentity != nil {
			cfg.LocalDeviceID = localMeshIdentity.DeviceID
			cfg.LocalRuntimeID = localMeshIdentity.RuntimeID
		}
		if services.DeviceMesh != nil {
			cfg.DeviceCredentials = services.DeviceMesh.CredentialSvc
			cfg.DeviceRegistry = services.DeviceMesh.DeviceReg
			cfg.Coordination = services.DeviceMesh.Coordination
		}
		return cfg
	}

	if webAccessSvc != nil {
		if services.DeviceMesh == nil || services.DeviceMesh.DeviceReg == nil {
			return nil, fmt.Errorf("cloud web access requires device registry")
		}
		webAccessSetup := r.Group("/api")
		webAccessSetup.Use(security.AuthenticationMiddleware(newAuthConfig(config.AppCfg.Security.Mode)))
		security.RegisterWebAccessSetupRoutes(webAccessSetup, webAccessSvc, services.DeviceMesh.DeviceReg)
	}

	if services.DesktopInstanceStore == nil && config.AppCfg.Security.Mode == "local_single_user" {
		return nil, fmt.Errorf("desktop instance store is required in local_single_user mode")
	}

	if services.DesktopInstanceStore != nil {
		localRoot :=
			r.Group("/api/local")

		localRoot.Use(
			security.AuthenticationMiddleware(
				newAuthConfig(config.AppCfg.Security.Mode),
			),
		)

		localRoot.Use(
			security.RequireAuthMethod(
				security.AuthMethodLocalToken,
			),
		)
		{
			localRoot.POST(
				"/sessions",
				sessionSvc.CreateSession,
			)
		}
	}

	if services.DesktopInstanceStore != nil {
		localDesktop :=
			r.Group("/api/local")

		localDesktop.Use(
			security.AuthenticationMiddleware(
				newAuthConfig(config.AppCfg.Security.Mode),
			),
		)

		localDesktop.Use(
			security.RequireAuthMethod(
				security.AuthMethodDesktopSession,
			),
		)
		{
			localDesktop.POST("/devices/register", func(c *gin.Context) {
				actor := security.GetActor(c)
				if actor == nil || actor.SpaceID == "" {
					c.JSON(401, gin.H{"code": 401, "msg": "unauthorized"})
					return
				}
				var request struct {
					DeviceID          string `json:"deviceId" binding:"required"`
					DesktopInstanceID string `json:"desktopInstanceId"`
					Platform          string `json:"platform"`
					AppVersion        string `json:"appVersion"`
				}
				if err := c.ShouldBindJSON(&request); err != nil {
					c.JSON(400, gin.H{"code": 400, "msg": err.Error()})
					return
				}
				headerInstanceID :=
					strings.TrimSpace(
						c.GetHeader(
							"X-Amitia-Desktop-Instance",
						),
					)
				request.DesktopInstanceID =
					strings.TrimSpace(
						request.DesktopInstanceID,
					)
				if headerInstanceID == "" ||
					request.DesktopInstanceID == "" ||
					request.DesktopInstanceID !=
						headerInstanceID {
					c.JSON(
						http.StatusBadRequest,
						gin.H{
							"code": 400,
							"msg":  "desktopInstanceId mismatch",
						},
					)
					return
				}
				_, err := services.KernelContainer.DeviceRegistry.EnsureDevice(c.Request.Context(), host_registry.DeviceRecord{
					SpaceID:    actor.SpaceID,
					DeviceID:   runtimeidentity.DeviceID(request.DeviceID),
					Platform:   runtimeidentity.Platform(request.Platform),
					TrustState: host_registry.DeviceTrustTrusted,
				})
				if err != nil {
					log.Error("failed to register device identity", "error", err)
					c.JSON(500, gin.H{"code": 500, "msg": err.Error()})
					return
				}
				c.JSON(200, gin.H{"code": 200, "msg": "ok"})
			})
			localDesktop.POST("/devices/:deviceId/runtime-bootstrap-tickets", func(c *gin.Context) {
				actor := security.GetActor(c)
				if actor == nil || actor.SpaceID == "" {
					c.JSON(401, gin.H{"code": 401, "msg": "unauthorized"})
					return
				}
				deviceID := c.Param("deviceId")
				if deviceID == "" {
					c.JSON(400, gin.H{"code": 400, "msg": "deviceId is required"})
					return
				}
				var request struct {
					RuntimeID string `json:"runtimeId"`
				}
				if err := c.ShouldBindJSON(&request); err != nil || strings.TrimSpace(request.RuntimeID) == "" {
					c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": util.OriginalErrorMessage(err, "runtimeId is required")})
					return
				}
				runtimeID := strings.TrimSpace(request.RuntimeID)
				if err := services.KernelContainer.DeviceRegistry.RequireTrustedDevice(c.Request.Context(), actor.SpaceID, runtimeidentity.ParseDeviceID(deviceID)); err != nil {
					c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": err.Error()})
					return
				}
				rawTicket, ticket, err := bootstrapTicketRepo.Create(c.Request.Context(), string(actor.SpaceID), deviceID, runtimeID, 10*time.Minute)
				if err != nil {
					log.Error("failed to create bootstrap ticket", "error", err)
					c.JSON(500, gin.H{"code": 500, "msg": err.Error()})
					return
				}
				c.JSON(200, gin.H{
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
			localDesktop.DELETE("/devices/:deviceId/runtime-bootstrap-tickets", func(c *gin.Context) {
				actor := security.GetActor(c)
				if actor == nil || actor.SpaceID == "" {
					c.JSON(401, gin.H{"code": 401, "msg": "unauthorized"})
					return
				}
				deviceID := c.Param("deviceId")
				if deviceID == "" {
					c.JSON(400, gin.H{"code": 400, "msg": "deviceId is required"})
					return
				}
				affected, err := bootstrapTicketRepo.RevokeDeviceTickets(c.Request.Context(), string(actor.SpaceID), deviceID)
				if err != nil {
					log.Error("failed to revoke device bootstrap tickets", "error", err)
					c.JSON(500, gin.H{"code": 500, "msg": err.Error()})
					return
				}
				c.JSON(200, gin.H{"code": 200, "msg": "ok", "data": gin.H{"revoked": affected}})
			})
		}
	}

	if services.DesktopInstanceStore != nil {
		// Workflow device ingress must accept the trusted root local token used by
		// Android RuntimeService, while CRUD/Builder remains Desktop Session only.
		// RegisterDeviceExecutionWorkflowRoutes applies the per-endpoint method
		// restrictions after this shared authentication layer.
		localWorkflows := r.Group("/api/local")
		localWorkflows.Use(
			security.AuthenticationMiddleware(
				newAuthConfig(config.AppCfg.Security.Mode),
			),
		)
		extension.RegisterDeviceExecutionWorkflowRoutes(localWorkflows, services.Extension)
	}

	if services.DesktopInstanceStore != nil {
		localAdmin := r.Group("/api/local/admin")
		localAdmin.Use(security.LocalAdminAuthenticationMiddleware(func() security.AuthConfig {
			cfg := newAuthConfig(config.AppCfg.Security.Mode)
			cfg.DesktopInstanceValidator = services.DesktopInstanceStore.Validate
			return cfg
		}()))
		localAdmin.Use(security.RequirePermission("system.shutdown"))
		localAdmin.POST("/token/rotate", sessionSvc.RotateToken)
		localAdmin.POST("/shutdown", func(c *gin.Context) {
			actor := security.GetActor(c)
			if actor == nil || actor.AuthMethod != security.AuthMethodLocalAdminToken || !actor.IsLocalTrusted {
				c.JSON(403, gin.H{"code": 403, "msg": "local admin credential required"})
				return
			}
			log.Info("system.shutdown.requested", "actor", actor.SpaceID, "method", actor.AuthMethod)
			if services.KernelContainer != nil && services.KernelContainer.TrustedServiceSupervisor != nil {
				stopCtx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
				err := services.KernelContainer.TrustedServiceSupervisor.StopAll(stopCtx, "host_shutdown")
				cancel()
				if err != nil {
					log.Error("插件服务关闭失败:", err)
					c.JSON(503, gin.H{"code": 503, "msg": err.Error()})
					return
				}
			}
			c.JSON(202, gin.H{"code": 202, "msg": "shutting down", "shutdownOperationId": generateShutdownOpID()})
			go func() {
				time.Sleep(300 * time.Millisecond)
				log.Info("system.shutdown.completed")
				if triggerShutdown != nil {
					triggerShutdown()
				}
			}()
		})
	}

	if services.MCPRuntime != nil {
		mcpapi.RegisterOAuthCallback(r, services.MCPRuntime.API)
	}

	// ASR providers such as Volcengine fetch audio by URL. Expose only the
	// short-lived unguessable provider payload route outside authenticated /api.
	asr.RegisterPublicAsrRouter(r)
	if services.Artifact != nil && services.Artifact.Handler != nil {
		services.Artifact.Handler.RegisterPublicMedia(r)
	}
	if services.DeviceMesh != nil && services.OwnedBusiness != nil && services.ChatAttachmentTickets == nil {
		signer, signerErr := newChatAttachmentMediaTicketSigner()
		if signerErr != nil {
			return nil, signerErr
		}
		services.ChatAttachmentTickets = signer
	}
	registerChatAttachmentPublicMedia(r, services, spaceID)
	var channelProviders channelinbound.ProviderDefinitionSource
	if services.KernelContainer != nil {
		channelProviders = services.KernelContainer.CapabilityProviders
	}
	var channelSandbox *channelsandbox.Service
	if ctx != nil && ctx.DB != nil {
		channelSandbox = channelsandbox.NewService(ctx.DB, channelSandboxDataDir())
	}
	if services.OwnedIngress != nil {
		if channelSandbox != nil {
			channelinbound.RegisterInboundRouterWithSandbox(r, channelProviders, services.UnifiedEntry, channelinbound.SandboxResolver(func(spaceID, channelID string) (string, string, bool, bool) {
				policy, err := channelSandbox.Get(spaceID, channelID)
				if err != nil || !policy.Enabled {
					return "", "", false, false
				}
				root, err := policy.RootOrDefault()
				if err != nil {
					return "", "", false, false
				}
				return policy.WorkspaceID, root, policy.AllowNetwork, true
			}), services.OwnedIngress.channelOwnerResolver)
		} else {
			channelinbound.RegisterInboundRouter(r, channelProviders, services.UnifiedEntry, services.OwnedIngress.channelOwnerResolver)
		}
	}
	if services.KernelContainer != nil && services.KernelContainer.ResourceLinks != nil {
		channelinbound.RegisterMediaRouter(r, channelProviders, services.KernelContainer.ResourceLinks)
	}
	if channelProviders != nil && ctx != nil && ctx.DB != nil {
		channelTTS := tts.NewService(tts.NewRepository(ctx.DB))
		channelinbound.RegisterTTSRouter(r, channelProviders, channelinbound.SynthesizeFunc(func(callCtx context.Context, text string) (string, error) {
			result, err := channelTTS.SynthesizePreview(&tts.SynthesizePreviewRequest{Text: text})
			if err != nil {
				return "", err
			}
			return result.AudioURL, nil
		}))
	}

	apiGroup := r.Group("/api")
	if services.DeviceMesh != nil && services.DeviceMesh.LocalHandler != nil {
		localAuthMiddleware := security.AuthenticationMiddleware(newAuthConfig("local_single_user"))
		localControlMiddleware := security.LocalRuntimeControlMiddleware(localCredentialStore, config.AppCfg.Server.Host)
		services.DeviceMesh.LocalHandler.RegisterRoutes(r, localAuthMiddleware, localControlMiddleware)
		registerLocalSourceTaskApprovalRouter(r.Group("/internal/device-mesh", localAuthMiddleware, localControlMiddleware), services)
	}
	apiGroup.Use(security.AuthenticationMiddleware(newAuthConfig(config.AppCfg.Security.Mode)))
	registerFeatureGateRSIRoutes(apiGroup, r, services)
	if channelSandbox != nil {
		channelsandbox.RegisterRoutes(apiGroup, channelSandbox)
	}
	if services.DeviceMesh != nil && services.DeviceMesh.BusinessCoordinationReady {
		apiGroup.Use(security.DeviceExecutionAuthority(services.DeviceMesh.Coordination, spaceID))
	}
	if webAccessSvc != nil && services.DeviceMesh != nil && services.DeviceMesh.DeviceReg != nil {
		apiGroup.Use(security.RequireWebAccessForWebDevice(webAccessSvc, services.DeviceMesh.DeviceReg))
	}
	registerMeshBusinessRouter(apiGroup, services, spaceID)
	{
		apiGroup.GET("/space", func(c *gin.Context) {
			identity := spaceStore.Identity()
			profileData, profileErr := spaceStore.ReadProfile()
			if profileErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": profileErr.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"code": 200, "msg": "ok", "data": gin.H{"identity": identity, "profile": profileData}})
		})
		apiGroup.GET("/space/profile", func(c *gin.Context) {
			profileData, profileErr := spaceStore.ReadProfile()
			if profileErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": profileErr.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"code": 200, "msg": "ok", "data": profileData})
		})
		apiGroup.PUT("/space/profile", security.SharedCoreDataWriteOnly(), func(c *gin.Context) {
			var profileData spaceidentity.Profile
			if err := c.ShouldBindJSON(&profileData); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
				return
			}
			if err := spaceStore.WriteProfile(profileData); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
				return
			}
			updated, _ := spaceStore.ReadProfile()
			c.JSON(http.StatusOK, gin.H{"code": 200, "msg": "ok", "data": updated})
		})
		registerAndroidAutomationStatusRoute(apiGroup, services)
		if services.MCPRuntime != nil {
			mcpapi.RegisterRouter(apiGroup, ctx, services.MCPRuntime.API)
		}
		if err := character.EnsureRolePurgeJobsSchema(services.DB); err != nil {
			return nil, err
		}
		if services.Sync != nil && services.Sync.ChangeLog != nil {
			character.RegisterCharacterRouterWithLifecycle(apiGroup, ctx, ownedCharacterPreview{services: services}, services.Sync.ChangeLog, characterAgentLifecycle{platform: services.AgentPlatform})
		} else {
			character.RegisterCharacterRouter(apiGroup, ctx, ownedCharacterPreview{services: services})
		}
		chat.RegisterModelRouter(apiGroup, services.Chat)
		if services.NotificationRuntime != nil {
			notificationruntime.RegisterRoutes(apiGroup, services.NotificationRuntime)
		}
		if services.AccessPolicy != nil && services.KernelContainer != nil && services.KernelContainer.ChannelResolver != nil {
			if err := services.AccessPolicy.EnsureCompatiblePolicies(context.Background(), spaceID, services.KernelContainer.ChannelResolver.Channels()); err != nil {
				return nil, fmt.Errorf("initialize source access policies: %w", err)
			}
		}
		var agentToolFacade *extensionkernel.ToolFacade
		if services.KernelContainer != nil {
			agentToolFacade = services.KernelContainer.ToolFacade
		}
		knowledge.RegisterKnowledgeRouter(apiGroup, services.Knowledge)
		userfeedback.RegisterRouter(apiGroup, ctx)
		reminderDeviceID := ""
		if services.DeviceMesh != nil {
			reminderDeviceID = services.DeviceMesh.LocalDeviceID
		}
		reminder.RegisterRouter(apiGroup, services.Reminders, reminderDeviceID)
		registerAttentionControlRoutes(apiGroup, services, spaceID)
		registerUserObservabilityRoutes(apiGroup, services)
		if services.AgentPlatform != nil {
			agentplatform.RegisterRoutes(apiGroup, services.AgentPlatform, spaceID, agentPlatformOwnerID)
		}
		agentrun.RegisterRoutes(apiGroup, services.AgentRuns, spaceID)
		agent.RegisterAgentRuntimeRunners(ctx, agentToolFacade)
		channelAccess := system.ChannelAvailabilityFunc(func(channelID string) bool {
			if services.KernelContainer == nil || services.KernelContainer.ChannelResolver == nil {
				return false
			}
			return services.KernelContainer.ChannelResolver.Has(channelID)
		})
		var systemRouterOptions []system.SystemRouterOption
		systemRouterOptions = append(systemRouterOptions, system.WithCanonicalMemory(services.OwnedBusiness, spaceID), system.WithModelUsage(services.ModelUsage), system.WithRuntimeReadiness(services.RuntimeOrchestrator))
		systemRouterOptions = append(systemRouterOptions, system.WithMemoryConsumers(services.MemoryConsumers))
		if services.KernelContainer != nil {
			systemRouterOptions = append(systemRouterOptions, system.WithApprovalBroker(services.KernelContainer.ApprovalBroker))
		}
		if services.DeviceMesh != nil {
			systemRouterOptions = append(systemRouterOptions, system.WithSafetyCoordination(services.DeviceMesh.Coordination))
		}
		system.RegisterSystemRouter(apiGroup, ctx, systemSvc, services.Chat, services.UnifiedEntry, services.Reconciliation, services.MemoryConsumers, services.Temporal, services.DataPortability, services.Artifact.Service, channelAccess, systemRouterOptions...)
		if services.Reconciliation != nil {
			system.RegisterHealthRouter(apiGroup, services.Reconciliation)
		}
		tts.RegisterTtsRouter(apiGroup, ctx)
		asr.RegisterAsrRouter(apiGroup, ctx)
		registerMeshRealtimePublicRoutes(r, services)
		vision.RegisterVisionRouter(apiGroup, ctx)
		embedding_config.RegisterEmbeddingConfigRouter(apiGroup, ctx)
		imagegen.RegisterImageGenRouter(apiGroup, services.ImageGen)
		imageintelligence.RegisterRouter(apiGroup, services.ImageIntelligence)
		doctor.RegisterRouter(apiGroup, ctx.DB, services.Extension)
		readiness.RegisterRouter(apiGroup, services.Readiness)
		if services.DeviceMesh != nil {
			safety.RegisterSafetyRouter(apiGroup, ctx.DB, services.DeviceMesh.Coordination)
		} else {
			safety.RegisterSafetyRouter(apiGroup, ctx.DB)
		}
		submitOpts := []delivery.SubmitRouterOption{
			delivery.WithSubmitRateLimiter(delivery.NewSpaceChannelRateLimiter(delivery.DefaultSubmitRateLimit, delivery.DefaultSubmitRateWindow)),
		}
		if services.KernelContainer != nil && services.KernelContainer.ChannelResolver != nil {
			submitOpts = append(submitOpts, delivery.WithChannelResolver(services.KernelContainer.ChannelResolver))
		}
		if ctx.DB != nil {
			submitOpts = append(submitOpts, delivery.WithSubmitAuditSink(delivery.NewSecurityAuditSubmitSink(securityaudit.NewRepository(ctx.DB))))
		}
		delivery.RegisterSubmitRouter(apiGroup, services.DeliveryStore, submitOpts...)
		extension.RegisterRouter(apiGroup, ctx, services.Extension)
		extension.RegisterPublicUIModuleRouter(r.Group("/api/public/extensions"), services.Extension)
		if services.Artifact != nil && services.Artifact.Handler != nil {
			services.Artifact.Handler.Register(apiGroup)
		}
		if services.Browser != nil && services.RuntimeProfile != runtimeprofile.ProfileCloudCore {
			workbenchbrowser.NewHandler(services.Browser).RegisterRoutes(apiGroup)
		}
		if services.WorkbenchTaskTracker != nil {
			workbenchtasks.NewHandler(services.WorkbenchTaskTracker, services.MultiAgentCoordinator).WithBudgetInspection(services.ModelUsage).WithConversationAccess(workbenchConversationAccess(services, spaceID)).RegisterRoutes(apiGroup)
		}
		if services.WorkspaceService != nil {
			workspace.NewHandler(services.WorkspaceService).RegisterRoutes(apiGroup)
			if services.RuntimeProfile != runtimeprofile.ProfileCloudCore {
				terminalHandler := workbenchterminal.NewHandler(services.WorkspaceService, workbenchTerminalTaskVerifier(services.WorkspaceGitHandler))
				terminalHandler.RegisterRoutes(apiGroup)
				terminalHandler.RegisterStreamRoute(r)
			}
		}
		if services.WorkspaceGitHandler != nil {
			services.WorkspaceGitHandler.RegisterRoutes(apiGroup)
			registerCodingWorktreeCheckpointQueryRoutes(apiGroup, services)
		}
		extension.RegisterExtensionCenterRoutes(apiGroup, services.Extension)
		if services.KernelContainer != nil && services.KernelContainer.WASMRuntimeFactory != nil {
			wasmService := wasm_runtime.NewAPIService(services.KernelContainer.WASMRuntimeFactory, services.KernelContainer.WASMDefinitionRepo)
			wasmHandler := wasm_runtime.NewHTTPHandler(wasmService)
			wasmMux := http.NewServeMux()
			wasmHandler.Register(wasmMux)
			apiGroup.Any("/wasm/*wasmPath", gin.WrapH(wasmMux))
		}
		registerCloudGameCenterGateway(apiGroup, services)
		registerCloudWorkbenchBrowserGateway(apiGroup, services)
		registerCloudImageGenerationGateway(apiGroup, services)
		registerGameModeRoutes(apiGroup, services)
		if services.KernelContainer != nil && services.KernelContainer.GameHost != nil {
			log.Info("[GameCenter] GameHost detected, registering game-center routes")
			kernelReader := management.NewKernelReaderWithContributions(services.KernelContainer.DefinitionRepository, services.KernelContainer.InstallationRepository, services.KernelContainer.ContributionRepository)
			gameCenterSvc := management.NewProductionService(services.KernelContainer.GameHost, kernelReader)
			management.RegisterGameCenterRouter(apiGroup, gameCenterSvc)
			if services.KernelContainer.GameHost.ArtifactManager != nil {
				management.RegisterGameCenterArtifactRouter(apiGroup, management.NewArtifactHandler(services.KernelContainer.GameHost.ArtifactManager))
			}

			if services.Extension != nil {
				kernelMutation := management.NewKernelMutationFromFuncs(management.KernelMutationOptions{
					EnableFn: func(ctx context.Context, extensionID string) error {
						return services.Extension.Kernel.Enable(ctx, extensionID)
					},
					DisableFn: func(ctx context.Context, extensionID string) error {
						return services.Extension.Kernel.Disable(ctx, extensionID)
					},
				})
				var upgradeCoordinator management.PackageUpgradeCoordinator = nil
				if services.KernelContainer.GameHost != nil && services.KernelContainer.GameHost.UpgradeCoordinator != nil {
					upgradeCoordinator = &management.GameHostUpgradeCoordinatorAdapter{UC: services.KernelContainer.GameHost.UpgradeCoordinator}
				}
				packageSvc := management.NewProductionPackageMutationServiceFromKernelReader(kernelReader, management.NewGameHostPluginRegistryFromContainer(services.KernelContainer.GameHost), kernelMutation, upgradeCoordinator)
				runtimeSvc := management.NewProductionRuntimeMutationService(services.KernelContainer.GameHost)
				gameCenterMutationHandler := management.NewMutationHandler(packageSvc, runtimeSvc)
				management.RegisterGameCenterMutationRouter(apiGroup, gameCenterMutationHandler)

				if services.KernelContainer.GameHost != nil && services.KernelContainer.GameHost.TakeoverService != nil {
					controlHandler := management.NewControlHandlerFromFuncs(management.ControlServiceOptions{
						SupportsControlFn: func(ctx context.Context, runtimeID string) (bool, error) {
							runtimeRef, err := services.KernelContainer.GameHost.RuntimeManager.GetRuntime(domain.RuntimeInstanceID(runtimeID))
							if err != nil {
								return false, err
							}
							plugin, err := services.KernelContainer.GameHost.PluginRegistry.Get(ctx, runtimeRef.PluginID)
							if err != nil {
								return false, err
							}
							for _, feature := range plugin.Capabilities {
								if feature == domain.HostFeatureRealtimeControl {
									return true, nil
								}
							}
							return false, nil
						},
						TakeoverFn: func(ctx context.Context, runtimeID string) (management.TakeoverResult, error) {
							_, err := services.KernelContainer.GameHost.TakeoverService.Takeover(ctx, control.TakeoverRequest{
								RuntimeID: domain.RuntimeInstanceID(runtimeID),
								Actor:     "game_center_user",
							})
							if err != nil {
								return management.TakeoverResult{}, err
							}
							return management.TakeoverResult{Success: true}, nil
						},
						ReleaseFn: func(ctx context.Context, runtimeID string, targetMode string, expectedEpoch uint64) (management.ReleaseResult, error) {
							_, err := services.KernelContainer.GameHost.TakeoverService.Release(ctx, control.ReleaseRequest{
								RuntimeID:     domain.RuntimeInstanceID(runtimeID),
								TargetMode:    domain.ControlMode(targetMode),
								Actor:         "game_center_user",
								ExpectedEpoch: expectedEpoch,
								UseExpected:   expectedEpoch > 0,
							})
							if err != nil {
								return management.ReleaseResult{}, err
							}
							return management.ReleaseResult{Success: true}, nil
						},
						EmergencyStopFn: func(ctx context.Context, runtimeID string) (control.EmergencyStopResult, error) {
							return services.KernelContainer.GameHost.EmergencyStopService.Execute(ctx, domain.RuntimeInstanceID(runtimeID))
						},
						RearmFn: func(ctx context.Context, runtimeID string) error {
							return services.KernelContainer.GameHost.EmergencyStopService.ClearEmergencyLatch(ctx, domain.RuntimeInstanceID(runtimeID), "game_center_user")
						},
					})
					management.RegisterGameCenterControlRouter(apiGroup, controlHandler)
				}

				if services.KernelContainer.GameHost != nil && services.KernelContainer.GameHost.ControlPlane != nil {
					rpcInvoker := management.NewControlPlaneRPCInvoker(
						services.KernelContainer.GameHost.ControlPlane,
						management.NewGameHostTopologyStore(services.KernelContainer.GameHost.RuntimeTopologyStore),
						management.NewGameHostPluginRegistry(services.KernelContainer.GameHost.PluginRegistry),
						services.KernelContainer.GameHost.RuntimeManager,
					)
					rpcHandler := management.NewRPCHandler(rpcInvoker)
					management.RegisterRPCRouter(apiGroup, rpcHandler)
					behaviorService := management.NewGameBehaviorService(
						management.NewGameHostPluginRegistry(services.KernelContainer.GameHost.PluginRegistry),
						management.NewGameHostRuntimeManagerAdapter(services.KernelContainer.GameHost.RuntimeManager),
						rpcInvoker,
						gameHostBehaviorAuthorizer(services),
					)
					management.RegisterGameBehaviorRouter(apiGroup, behaviorService)

					debugHandler := management.NewDebugHandler(services.KernelContainer.GameHost, func(ctx context.Context, toolID string, input json.RawMessage, scope management.DebugToolScope) (any, bool) {
						if services.KernelContainer.ToolFacade == nil {
							return nil, false
						}
						result, ok := services.KernelContainer.ToolFacade.ExecuteTool(ctx, capability.CapabilityID(toolID), input, extensionkernel.InvocationScope{
							SpaceID: scope.SpaceID, CharacterID: scope.CharacterID, ConversationID: scope.ConversationID, Channel: scope.Channel, SessionID: scope.SessionID,
							RequestID: scope.RequestID, ToolCallID: scope.ToolCallID,
						}, scope.ToolCallID, scope.RequestID)
						return result, ok
					})
					management.RegisterDebugRouter(apiGroup, debugHandler)
				}
			}
		}
		temporal.RegisterRouter(apiGroup, services.Temporal)
		if services.Sync != nil {
			if services.KernelContainer == nil || services.KernelContainer.DeviceRegistry == nil {
				return nil, fmt.Errorf("sync: kernel device registry is required")
			}
			if services.DeviceMesh == nil || services.DeviceMesh.Coordination == nil {
				return nil, fmt.Errorf("sync: authoritative device coordination is required")
			}
			syncHandler := sync.NewHandler(services.Sync, services.KernelContainer.DeviceRegistry, services.DeviceMesh.Coordination)
			syncHandler.RegisterRoutes(apiGroup)
		}

		if services.DeviceMesh == nil || services.DeviceMesh.BootstrapSvc == nil || services.DeviceMesh.CredentialSvc == nil || services.DeviceMesh.Hub == nil || services.DeviceMesh.Handler == nil {
			return nil, fmt.Errorf("device mesh: required cloud runtime dependencies are not initialized")
		}
		{
			deviceMeshAuthMW := security.AuthenticationMiddleware(newAuthConfig(config.AppCfg.Security.Mode))
			var deviceMeshWebAccessMW gin.HandlerFunc
			if webAccessSvc != nil && services.DeviceMesh.DeviceReg != nil {
				deviceMeshWebAccessMW = security.RequireWebAccessForWebDevice(webAccessSvc, services.DeviceMesh.DeviceReg)
			}
			deviceMeshPublicWebAccessMW := security.RequireWebAccessForDeclaredBrowser(webAccessSvc)
			meshSQLDB := services.DeviceMesh.DB
			if meshSQLDB == nil {
				return nil, fmt.Errorf("device mesh: authoritative sql db is required")
			}
			pairingSvc, pairingErr := devicemeshpairing.NewService(meshSQLDB, config.AppCfg.Storage.DataDir, runtimeidentity.ParseSpaceID(spaceID), services.DeviceMesh.DeviceReg, services.DeviceMesh.BootstrapSvc)
			if pairingErr != nil {
				return nil, fmt.Errorf("device mesh: initialize pairing service: %w", pairingErr)
			}
			if err := devicemeshserver.RegisterCloudRoutes(r, deviceMeshAuthMW, deviceMeshWebAccessMW, deviceMeshPublicWebAccessMW, &devicemeshserver.RouterDeps{
				DB:                        meshSQLDB,
				LocalCoreDeviceID:         localCoreDeviceID,
				Sessions:                  services.DeviceMesh.GetSessions(),
				BootstrapSvc:              services.DeviceMesh.BootstrapSvc,
				CredentialSvc:             services.DeviceMesh.CredentialSvc,
				Hub:                       services.DeviceMesh.Hub,
				Handler:                   services.DeviceMesh.Handler,
				Probe:                     services.DeviceMesh.Probe,
				DeviceReg:                 services.DeviceMesh.DeviceReg,
				PairingSvc:                pairingSvc,
				Coordination:              services.DeviceMesh.Coordination,
				BusinessCoordinationReady: services.DeviceMesh.BusinessCoordinationReady,
				Coordinated:               services.RuntimeProfile.IsCore(),
				ProviderPath:              services.DeviceMesh.LocalHandler.ProviderPath,
				Successor: func(ctx context.Context, device string) (any, error) {
					result, err := services.DeviceMesh.LocalHandler.PrepareSuccessor(ctx, device)
					if result == nil {
						return nil, err
					}
					return result, err
				},
				LANEndpoints: func() []devicemeshlan.Endpoint {
					if services.DeviceMesh.LocalHandler == nil {
						return nil
					}
					return services.DeviceMesh.LocalHandler.LANEndpoints()
				},
				GetSpaceID: func(c *gin.Context) (runtimeidentity.SpaceID, bool) {
					actor := security.GetActor(c)
					if actor == nil || actor.SpaceID == "" {
						return "", false
					}
					return runtimeidentity.SpaceID(actor.SpaceID), true
				},
				GetDeviceID: func(c *gin.Context) (runtimeidentity.DeviceID, bool) {
					actor := security.GetActor(c)
					if actor == nil || actor.DeviceID == "" {
						return "", false
					}
					return actor.DeviceID, true
				},
				DeviceRevokedHandler: devicemeshserver.DeviceRevokedHandler(func(
					ctx context.Context,
					revokedSpaceID runtimeidentity.SpaceID,
					revokedDeviceID runtimeidentity.DeviceID,
				) error {
					if services.NotificationRuntime == nil || services.NotificationRuntime.Repository() == nil {
						return nil
					}
					return services.NotificationRuntime.Repository().RevokeDevice(
						ctx,
						revokedSpaceID.String(),
						revokedDeviceID.String(),
					)
				}),
				InvocationResultHandler: devicemeshserver.InvocationResultHandler(func(result protocol.RuntimeResultPayload) {
					if services.DeviceMesh.PendingInvocations == nil {
						return
					}
					unifiedResult := capability.NewToolSuccessResult(result.InvocationID, "")
					unifiedResult.RuntimeSessionID = string(result.RuntimeSessionID)
					unifiedResult.DeviceID = string(result.DeviceID)
					unifiedResult.RuntimeID = string(result.RuntimeID)
					unifiedResult.Generation = result.ConnectionGeneration
					unifiedResult.Structured = result.Result
					unifiedResult.Metadata = map[string]any{
						"idempotencyKey": result.IdempotencyKey,
						"fencingToken":   result.FencingToken,
					}
					services.DeviceMesh.PendingInvocations.Complete(result.InvocationID, unifiedResult)
				}),
				InvocationErrorHandler: devicemeshserver.InvocationErrorHandler(func(errResult protocol.RuntimeErrorPayload) {
					if services.DeviceMesh.PendingInvocations == nil {
						return
					}
					unifiedResult := capability.NewToolFailureResult(errResult.InvocationID, "", &capability.ToolError{
						Code:      errResult.ErrorCode,
						Message:   errResult.Message,
						Retryable: errResult.Retryable,
					})
					unifiedResult.RuntimeSessionID = string(errResult.RuntimeSessionID)
					unifiedResult.DeviceID = string(errResult.DeviceID)
					unifiedResult.RuntimeID = string(errResult.RuntimeID)
					unifiedResult.Generation = errResult.ConnectionGeneration
					unifiedResult.Metadata = map[string]any{
						"idempotencyKey": errResult.IdempotencyKey,
						"fencingToken":   errResult.FencingToken,
					}
					services.DeviceMesh.PendingInvocations.Fail(errResult.InvocationID, unifiedResult)
				}),
				TaskClaimPayloadHandler: devicemeshserver.TaskClaimPayloadAdapter(func(claim protocol.TaskClaimPayload) bool {
					if services.DeviceMesh.PendingTasks == nil || services.KernelContainer == nil || services.KernelContainer.TaskRuntimeService == nil {
						return false
					}
					if !services.DeviceMesh.PendingTasks.ValidateBound(claim.TaskRunID, claim.AttemptID, claim.LeaseID, claim.RuntimeSessionID.String(), claim.ConnectionGeneration) {
						return false
					}
					leaseDuration := time.Duration(claim.LeaseDurationMs) * time.Millisecond
					if leaseDuration <= 0 {
						leaseDuration = 5 * time.Minute
					}
					if err := services.KernelContainer.TaskRuntimeService.HandleRemoteClaim(context.Background(), claim.TaskRunID, claim.AttemptID, claim.LeaseID, time.Now().UTC().Add(leaseDuration)); err != nil {
						return false
					}
					return services.DeviceMesh.PendingTasks.ClaimBound(
						claim.TaskRunID, claim.AttemptID, claim.LeaseID, claim.RuntimeSessionID.String(),
						claim.ConnectionGeneration, claim.WorkerID, leaseDuration,
					)
				}),
				TaskHeartbeatPayloadHandler: devicemeshserver.TaskHeartbeatPayloadAdapter(func(heartbeat protocol.TaskHeartbeatPayload) bool {
					if services.DeviceMesh.PendingTasks == nil || services.KernelContainer == nil || services.KernelContainer.TaskRuntimeService == nil {
						return false
					}
					const leaseExtension = 5 * time.Minute
					if !services.DeviceMesh.PendingTasks.HeartbeatBound(heartbeat.TaskRunID, heartbeat.AttemptID, heartbeat.LeaseID, heartbeat.RuntimeSessionID.String(), heartbeat.ConnectionGeneration, heartbeat.Sequence, leaseExtension) {
						return false
					}
					if err := services.KernelContainer.TaskRuntimeService.HeartbeatRemoteTask(context.Background(), heartbeat.TaskRunID, heartbeat.AttemptID, heartbeat.LeaseID, leaseExtension); err != nil {
						services.DeviceMesh.PendingTasks.Cancel(heartbeat.TaskRunID, "task runtime heartbeat persist failed")
						log.Error("device mesh task heartbeat persist failed", "taskRunId", heartbeat.TaskRunID, "error", err)
						return false
					}
					return true
				}),
				TaskProgressPayloadHandler: devicemeshserver.TaskProgressPayloadAdapter(func(progress protocol.TaskProgressPayload) {
					if services.DeviceMesh.PendingTasks == nil || services.KernelContainer == nil || services.KernelContainer.TaskRuntimeService == nil {
						return
					}
					if !services.DeviceMesh.PendingTasks.ValidateBound(progress.TaskRunID, progress.AttemptID, progress.LeaseID, progress.RuntimeSessionID.String(), progress.ConnectionGeneration) {
						return
					}
					if err := services.KernelContainer.TaskRuntimeService.HandleProgress(context.Background(), progress.TaskRunID, progress.AttemptID, progress.LeaseID, progress.Sequence, progress.Current, progress.Total, progress.Percentage, progress.Stage, progress.Message); err != nil {
						log.Error("device mesh task progress persist failed", "taskRunId", progress.TaskRunID, "error", err)
					}
				}),
				TaskCheckpointPayloadHandler: devicemeshserver.TaskCheckpointPayloadAdapter(func(checkpoint protocol.TaskCheckpointPayload) {
					if services.DeviceMesh.PendingTasks == nil || services.KernelContainer == nil || services.KernelContainer.TaskRuntimeService == nil {
						return
					}
					if !services.DeviceMesh.PendingTasks.ValidateBound(checkpoint.TaskRunID, checkpoint.AttemptID, checkpoint.LeaseID, checkpoint.RuntimeSessionID.String(), checkpoint.ConnectionGeneration) {
						return
					}
					if err := services.KernelContainer.TaskRuntimeService.HandleCheckpoint(context.Background(), checkpoint.TaskRunID, checkpoint.AttemptID, checkpoint.LeaseID, checkpoint.CheckpointID, checkpoint.Version, checkpoint.Payload, checkpoint.PayloadHash); err != nil {
						log.Error("device mesh task checkpoint persist failed", "taskRunId", checkpoint.TaskRunID, "error", err)
					}
				}),
				TaskCompletePayloadHandler: devicemeshserver.TaskCompletePayloadAdapter(func(complete protocol.TaskCompletePayload) {
					if services.DeviceMesh.PendingTasks == nil || services.KernelContainer == nil || services.KernelContainer.TaskRuntimeService == nil {
						return
					}
					if !services.DeviceMesh.PendingTasks.ValidateBound(complete.TaskRunID, complete.AttemptID, complete.LeaseID, complete.RuntimeSessionID.String(), complete.ConnectionGeneration) {
						return
					}
					if complete.PausedCheckpointVersion != 0 {
						if complete.PausedCheckpointVersion < 1 || complete.OutcomeUnknown || complete.Success || len(complete.Result) != 0 || complete.ResultArtifactID != "" || complete.Error != "" {
							return
						}
						if err := services.KernelContainer.TaskRuntimeService.HandleRemotePaused(context.Background(), complete.TaskRunID, complete.AttemptID, complete.LeaseID, complete.PausedCheckpointVersion); err == nil {
							services.DeviceMesh.PendingTasks.CompleteBound(complete.TaskRunID, complete.AttemptID, complete.LeaseID, complete.RuntimeSessionID.String(), complete.ConnectionGeneration, false, "任务已确认暂停")
						}
						return
					}
					if complete.OutcomeUnknown {
						if complete.Success || len(complete.Result) != 0 || complete.ResultArtifactID != "" {
							return
						}
						if err := services.KernelContainer.TaskRuntimeService.HandleRemoteUnconfirmed(context.Background(), complete.TaskRunID, complete.AttemptID, complete.LeaseID); err == nil {
							services.DeviceMesh.PendingTasks.Cancel(complete.TaskRunID, "设备任务结果尚未确认")
						}
						return
					}
					artifacts := []string{}
					if complete.ResultArtifactID != "" {
						artifacts = append(artifacts, complete.ResultArtifactID)
					}
					if err := services.KernelContainer.TaskRuntimeService.HandleCompletionArtifact(context.Background(), complete.TaskRunID, complete.AttemptID, complete.LeaseID, complete.Success, complete.Result, complete.Error, artifacts...); err != nil {
						log.Error("device mesh task completion persist failed", "taskRunId", complete.TaskRunID, "error", err)
						return
					}
					services.DeviceMesh.PendingTasks.CompleteBound(complete.TaskRunID, complete.AttemptID, complete.LeaseID, complete.RuntimeSessionID.String(), complete.ConnectionGeneration, complete.Success, complete.Error)
				}),
				DisconnectHandler: devicemeshserver.DisconnectHandler(func(sessionID string, generation int64) {
					if services.DeviceMesh.PendingInvocations != nil {
						services.DeviceMesh.PendingInvocations.CancelAll(sessionID, "device connection closed")
					}
					if services.DeviceMesh.PendingTasks != nil {
						services.DeviceMesh.PendingTasks.CancelAll(sessionID, "device connection closed")
					}
					if err := markGameModeUnknownAfterDisconnect(context.Background(), services, sessionID); err != nil {
						log.Warn("game mode presence update failed", "sessionId", sessionID, "generation", generation, "error", err)
					}
				}),
			}); err != nil {
				return nil, fmt.Errorf("register device mesh routes: %w", err)
			}
		}

		if services.NativeBridgeRelay != nil && bootstrap != nil {
			tryRegisterAndroidBridge(services.NativeBridgeRelay, bootstrap)
			tryRegisterIOSBridge(services.NativeBridgeRelay, bootstrap)
			// Native relay is device-local authority. Cloud Core must not accept a
			// platform-global relay session because multiple devices of the same
			// platform would contend for one bridge/session. Mobile clients connect
			// their relay to the local Device Agent instead.
			if services.RuntimeProfile != runtimeprofile.ProfileCloudCore {
				setupNativeBridgeRelayBackendActionHandler(services.NativeBridgeRelay, services)
				setupNativeBridgeRelayRoutes(services.NativeBridgeRelay, apiGroup)
				setupNativeBridgeBackendActionRoutes(services, apiGroup)
			}

			if services.KernelContainer != nil && services.KernelContainer.TaskRuntimeService != nil {
				eventSinkRouter := iosnativebackground.NewTaskRuntimeEventSinkRouter(services.KernelContainer.TaskRuntimeService)
				evtSink := nativebridge.NewNativeEventSinkAdapterWithRouter(services.KernelContainer.EventService, eventSinkRouter)
				services.NativeBridgeRelay.Handler().SetEventSink("android", evtSink)
				services.NativeBridgeRelay.Handler().SetEventSink("ios", evtSink)
			}
		}
	}

	// Desktop-pet entity mutations and Runtime v1 are device-local authority.
	// CloudCore exposes catalog/control-plane reads and mesh gateways only; the
	// desktop routes these writes to the loopback Device Agent.
	if services.RuntimePolicy.DesktopPet {
		desktopPetWriteGroup := r.Group("/api")
		desktopPetWriteGroup.Use(security.AuthenticationMiddleware(newAuthConfig(config.AppCfg.Security.Mode)))
		desktopPetWriteGroup.Use(readiness.RejectWritesWhenSafeMode(services.SafeMode))
		installation.RegisterRoutes(desktopPetWriteGroup, services.InstallationCoordinator, services.InstallationRepo, services.OwnershipGuard)
		release.RegisterRoutes(desktopPetWriteGroup, services.NewReleaseService, services.OwnershipGuard)
		registerImportStagingRoutes(desktopPetWriteGroup, services.PathRegistry, services.ImportStagingRepo, services.OwnershipGuard, services.PackageImporter)
		behavior.RegisterRoutes(desktopPetWriteGroup, services.BehaviorService)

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
		runtimev1.RegisterUserRoutes(apiGroup, services.DesktopPetRuntimeV1)
	}

	return r, nil
}

func requestPanicRecovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if _, err := fmt.Fprintf(gin.DefaultErrorWriter, "\n[Recovery] panic on %s: %v\n%s", c.Request.URL.Path, recovered, runtimedebug.Stack()); err != nil {
					amitialog.Printf("[original-error] %v", err)
				}
				c.AbortWithStatus(http.StatusInternalServerError)
			}
		}()
		c.Next()
	}
}

func requestCredentialRedaction() gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.Contains(c.Request.URL.Path, "/ui/provider-module/") {
			query := c.Request.URL.Query()
			if token := strings.TrimSpace(query.Get("accessToken")); token != "" {
				query.Del("accessToken")
				c.Request.URL.RawQuery = query.Encode()
				c.Request.Header.Set("X-Amitia-Module-Access", token)
			}
		}
		c.Next()
	}
}

type packageImportAdapter struct {
	imp *importer.PackageImporter
}

func (a *packageImportAdapter) ImportPackage(ctx context.Context, req map[string]string) (string, string, string, error) {
	expectedRevision := int64(0)
	if revStr := req["expectedStagingRevision"]; revStr != "" {
		fmt.Sscanf(revStr, "%d", &expectedRevision)
	}
	result, err := a.imp.ImportPackage(ctx, &importer.ImportPackageRequest{
		SpaceID:                 req["spaceId"],
		ImportStagingID:         req["importStagingId"],
		SourceFilePath:          req["sourceFilePath"],
		IdempotencyKey:          req["idempotencyKey"],
		ExpectedStagingRevision: expectedRevision,
	})
	if err != nil {
		return "", "", "", err
	}
	return result.PetID, result.ReleaseID, result.OperationID, nil
}

func registerImportStagingRoutes(r *gin.RouterGroup, reg *desktoppetsecurity.PathRootRegistry, repo desktoppetsecurity.ImportStagingRepository, guard desktoppetsecurity.OwnershipGuard, packageImporter *importer.PackageImporter) {
	inspector := importer.NewImportInspector(reg, repo)
	handler := release.NewImportStagingHandler(reg, repo, guard, inspector, &packageImportAdapter{imp: packageImporter})
	g := r.Group("/import-stagings")
	{
		g.POST("/upload", handler.Upload)
		g.GET("/", handler.List)
		g.GET("/:stagingId", handler.Inspect)
		g.POST("/consume", handler.Consume)
		g.POST("/:stagingId/reject", handler.Reject)
	}
}

func generateShutdownOpID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "shutdown_fallback"
	}
	return "sd_" + base64.RawURLEncoding.EncodeToString(b)
}

func channelSandboxDataDir() string {
	if value := strings.TrimSpace(os.Getenv(util.DataDirEnv)); value != "" {
		return value
	}
	return util.RuntimeRoot()
}
