package main

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/middleware/security"
)

func registerRSIRoutes(apiGroup *gin.RouterGroup, services *AppServices) {
	if services == nil || services.RSIRuntime == nil {
		return
	}
	rsi := apiGroup.Group("/rsi")
	rsi.Use(func(c *gin.Context) {
		actor := security.GetActor(c)
		if actor == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized: missing actor context"})
			return
		}
		if !actor.HasPermission(auth.PermSystemAdmin) || actor.SpaceID == "" || actor.DeviceID == "" || (actor.PrincipalType != auth.PrincipalLocalUI && actor.PrincipalType != auth.PrincipalTrustedDevice) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "rsi: authenticated owner device and system.admin permission required"})
			return
		}
		c.Next()
	})

	rsi.GET("/status", func(c *gin.Context) {
		c.JSON(http.StatusOK, services.RSIRuntime.Status())
	})

	rsi.POST("/reflect", func(c *gin.Context) {
		var req RSIReflectRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		actor := security.GetActor(c)
		if req.Scope.SpaceID != "" && req.Scope.SpaceID != actor.SpaceID.String() {
			c.JSON(http.StatusForbidden, gin.H{"error": "rsi: requested space does not match authenticated space"})
			return
		}
		req.Scope.SpaceID = actor.SpaceID.String()
		res, err := services.RSIRuntime.TriggerReflection(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.POST("/cycle", func(c *gin.Context) {
		if !services.RSIRuntime.HasProductionEvaluator() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: evolution requires a real evaluator and trusted approval; production execution is unavailable"})
			return
		}
		var req RSIEvolutionCycleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.Objective) == "" && strings.TrimSpace(req.TargetID) == "" && len(req.Payload) == 0 {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: evolution requires concrete target or objective payload"})
			return
		}
		if len(req.Predictions) > 0 || len(req.MeasuredCases) > 0 || len(req.SideEffects) > 0 {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: client-supplied evaluation cases or predictions are not accepted in production"})
			return
		}
		if strings.EqualFold(strings.TrimSpace(req.ApproverType), "candidate") {
			c.JSON(http.StatusForbidden, gin.H{"error": "rsi: candidate cannot self-approve promotion"})
			return
		}
		actor := security.GetActor(c)
		req.SpaceID = actor.SpaceID.String()
		req.ApproverID = actor.DeviceID.String()
		req.ApproverType = "user"
		req.Explicit = true
		req.Provenance = []chat.Provenance{{Kind: chat.ProvDirectUser, SourceID: actor.DeviceID.String(), Verified: true}}
		res, err := services.RSIRuntime.RunEvolutionCycle(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.POST("/observe", func(c *gin.Context) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: client-supplied runtime observations cannot be used as production evidence"})
	})

	rsi.POST("/rollback", func(c *gin.Context) {
		if !services.RSIRuntime.HasProductionEvaluator() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: rollback requires a verified provider binding and trusted approval; production execution is unavailable"})
			return
		}
		var req RSIRollbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.TargetID) == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: rollback requires a targetId with verified provider history"})
			return
		}
		actor := security.GetActor(c)
		req.ActorID = actor.DeviceID.String()
		res, err := services.RSIRuntime.RollbackChampion(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.POST("/breaker/reset", func(c *gin.Context) {
		if !services.RSIRuntime.HasProductionEvaluator() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: breaker reset requires trusted approval; production execution is unavailable"})
			return
		}
		var req RSIBreakerResetRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.ProviderID) == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: breaker reset requires providerId"})
			return
		}
		actor := security.GetActor(c)
		req.Actor = actor.DeviceID.String()
		if err := services.RSIRuntime.ResetBreaker(c.Request.Context(), req); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"reset": true, "status": services.RSIRuntime.Status()})
	})

	rsi.POST("/capability/acquire", func(c *gin.Context) {
		if !services.RSIRuntime.HasProductionEvaluator() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: capability acquisition requires real execution, independent verification and trusted approval; production execution is unavailable"})
			return
		}
		var req RSIAcquireCapabilityRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if strings.TrimSpace(req.Capability) == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: capability acquisition requires capability specification"})
			return
		}
		actor := security.GetActor(c)
		req.ApproverID = actor.DeviceID.String()
		req.PublisherID = actor.DeviceID.String()
		res, err := services.RSIRuntime.AcquireCapability(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.GET("/self-control/inspect", func(c *gin.Context) {
		key := c.Query("key")
		settings, err := services.RSIRuntime.InspectSelfControl(c.Request.Context(), key)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"settings": settings})
	})

	rsi.POST("/self-control/execute", func(c *gin.Context) {
		var req RSISelfControlRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if req.ActorID != "" || req.SessionID != "" || req.Scope != "" || req.Source != "" || len(req.Provenance) != 0 || req.Confirmed {
			c.JSON(http.StatusForbidden, gin.H{"error": "rsi: client-supplied identity, scope, provenance or confirmation is not accepted"})
			return
		}
		if !services.RSIRuntime.IsCatalogSettingKnown(req.Key) {
			c.JSON(http.StatusForbidden, gin.H{"error": "rsi: setting is not available for self-control: " + req.Key})
			return
		}
		if !services.RSIRuntime.HasVerifiedSettingConsumer(req.Key) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "rsi: setting has no verified runtime consumer: " + req.Key})
			return
		}
		actor := security.GetActor(c)
		req.ActorID = actor.DeviceID.String()
		req.SessionID = rsiActorSession(actor)
		req.Scope = "global"
		req.SpaceID = actor.SpaceID.String()
		req.Source = string(chat.TrustDirectUser)
		req.Provenance = []chat.Provenance{{Kind: chat.ProvDirectUser, SourceID: req.ActorID, Verified: true}}
		res, err := services.RSIRuntime.ExecuteSelfControl(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.GET("/approvals", func(c *gin.Context) {
		actor := security.GetActor(c)
		items, err := services.RSIRuntime.ListApprovals(c.Request.Context(), actor.SpaceID.String())
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"approvals": items})
	})

	rsi.POST("/approvals/:id/decision", func(c *gin.Context) {
		var req struct {
			Approved bool `json:"approved"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		actor := security.GetActor(c)
		rec, err := services.RSIRuntime.ResolveApproval(c.Request.Context(), c.Param("id"), actor.SpaceID.String(), actor.DeviceID.String(), string(actor.PrincipalType), rsiActorSession(actor), req.Approved)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		payload := gin.H{"approval": rec}
		if req.Approved && rec.Action == "evolution.promote" {
			cycleRes, promoted, promoErr := services.RSIRuntime.finalizeApprovedEvolution(c.Request.Context(), rec)
			if promoErr != nil {
				c.JSON(http.StatusUnprocessableEntity, gin.H{"error": promoErr.Error(), "approval": rec})
				return
			}
			if promoted {
				payload["promotedCycle"] = cycleRes
			}
		}
		c.JSON(http.StatusOK, payload)
	})

	rsi.POST("/self-control/undo", func(c *gin.Context) {
		var req RSISelfUndoRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if req.ActorID != "" || req.SessionID != "" || req.Scope != "" {
			c.JSON(http.StatusForbidden, gin.H{"error": "rsi: client-supplied identity or scope is not accepted"})
			return
		}
		actor := security.GetActor(c)
		req.ActorID = actor.DeviceID.String()
		req.SessionID = rsiActorSession(actor)
		req.Scope = "global"
		res, err := services.RSIRuntime.UndoSelfControl(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.GET("/trials", func(c *gin.Context) {
		if services.RSIRuntime.evolutionStore == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "evolution store unavailable"})
			return
		}
		limit, _ := strconv.Atoi(c.DefaultQuery("limit", "40"))
		offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
		items, total, err := services.RSIRuntime.evolutionStore.ListTrialTraces(c.Request.Context(), c.Query("goalId"), limit, offset)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"trials": items, "total": total, "limit": limit, "offset": offset})
	})

	rsi.GET("/meta", func(c *gin.Context) {
		mc := services.RSIRuntime.MetaController()
		if mc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "meta controller unavailable"})
			return
		}
		c.JSON(http.StatusOK, mc.Snapshot())
	})

	rsi.POST("/campaigns/step", func(c *gin.Context) {
		cr := services.RSIRuntime.CampaignRunner()
		if cr == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "campaign runner unavailable"})
			return
		}
		var req struct {
			CampaignID     string            `json:"campaignId"`
			ForegroundBusy bool              `json:"foregroundBusy"`
			ApprovalID     string            `json:"approvalId"`
			Payload        map[string]string `json:"payload"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		res, err := cr.StepCampaign(c.Request.Context(), req.CampaignID, RSICampaignStepOptions{
			ForegroundBusy: req.ForegroundBusy,
			ApprovalID:     req.ApprovalID,
			Payload:        req.Payload,
		})
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})
}

func rsiActorSession(actor *auth.ActorContext) string {
	if session := strings.TrimSpace(actor.SessionID); session != "" {
		return session
	}
	return "device:" + actor.DeviceID.String()
}
