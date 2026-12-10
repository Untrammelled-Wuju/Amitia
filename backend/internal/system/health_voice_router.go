// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package system

import (
	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/mindruntime"
	"github.com/u-ai/backend/pkg/comment/response"
	"github.com/u-ai/backend/pkg/util"
)

// RegisterHealthRouter exposes the reconciliation health surface. Dependency
// circuit breakers are intentionally not registered here: their production
// registry was never wired to samples, so exposing them reported a fake
// healthy state.
func RegisterHealthRouter(r *gin.RouterGroup, reconciliation *mindruntime.ReconciliationEngine) {
	r.GET("/health/reconciliation", security.SharedCoreAdminOnly(), func(c *gin.Context) {
		scans := reconciliation.AllScans()
		util.SuccessResponse(c, gin.H{
			"status": string(reconciliation.Status()),
			"scans":  scans,
		})
	})

	r.POST("/health/reconciliation/run", security.SharedCoreAdminOnly(), func(c *gin.Context) {
		var body struct {
			Target   string `json:"target"`
			Strategy string `json:"strategy"`
		}
		c.ShouldBindJSON(&body)
		target := mindruntime.ReconciliationTarget(body.Target)
		strategy := mindruntime.ReconciliationStrategy(body.Strategy)
		if strategy == "" {
			strategy = mindruntime.StrategyManualConfirm
		}
		scan, err := reconciliation.RunScan(c.Request.Context(), target, strategy, "")
		if err != nil {
			util.ErrorResponse(c, response.InternalError, err.Error(), nil)
			return
		}
		util.SuccessMsgResponse(c, "scan started", scan)
	})
}
