package temporal

import (
	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/middleware/security"
)

func RegisterRouter(group *gin.RouterGroup, service *Service) {
	handler := NewHandler(service)
	write := security.SharedCoreDataWriteOnly()
	temporal := group.Group("/temporal")
	{
		temporal.GET("/profile", handler.GetUserProfile)
		temporal.PUT("/profile", write, handler.UpdateUserProfile)
		temporal.GET("/snapshot", handler.GetSnapshot)
		temporal.GET("/diagnostics", security.SharedCoreAdminOnly(), handler.GetDiagnostics)
	}
}
