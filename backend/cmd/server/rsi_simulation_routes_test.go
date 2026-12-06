package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func registerRSISimulationRoutes(apiGroup *gin.RouterGroup, services *AppServices) {
	if services != nil && services.RSIRuntime != nil {
		services.RSIRuntime.EnableSimulationFixtures()
	}
	rsi := apiGroup.Group("/rsi")
	rsi.GET("/status", func(c *gin.Context) {
		status, err := services.RSIRuntime.Status(c.Request.Context(), "test-space")
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, status)
	})
	rsi.POST("/reflect", func(c *gin.Context) {
		var req RSIReflectRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		res, err := services.RSIRuntime.TriggerReflection(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})
	rsi.POST("/cycle", func(c *gin.Context) {
		var req RSIEvolutionCycleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		req.SpaceID = "test-space"
		res, err := services.RSIRuntime.RunEvolutionCycle(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.POST("/observe", func(c *gin.Context) {
		var req RSIObserveRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		res, err := services.RSIRuntime.ObserveRuntime(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.POST("/rollback", func(c *gin.Context) {
		var req RSIRollbackRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		res, err := services.RSIRuntime.RollbackChampion(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.POST("/breaker/reset", func(c *gin.Context) {
		var req RSIBreakerResetRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err := services.RSIRuntime.ResetBreaker(c.Request.Context(), req); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		status, err := services.RSIRuntime.Status(c.Request.Context(), "test-space")
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"reset": true, "status": status})
	})

	rsi.POST("/capability/acquire", func(c *gin.Context) {
		var req RSIAcquireCapabilityRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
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
		res, err := services.RSIRuntime.ExecuteSelfControl(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})

	rsi.POST("/self-control/undo", func(c *gin.Context) {
		var req RSISelfUndoRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		res, err := services.RSIRuntime.UndoSelfControl(c.Request.Context(), req)
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "result": res})
			return
		}
		c.JSON(http.StatusOK, res)
	})
}
