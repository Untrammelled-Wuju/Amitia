// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package character

import (
	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/sync"
	"github.com/u-ai/backend/pkg/app"
)

func RegisterCharacterRouter(r *gin.RouterGroup, ctx *app.AppContext, chatTester ChatTester) {
	RegisterCharacterRouterWithRecorder(r, ctx, chatTester, nil)
}

func RegisterCharacterRouterWithRecorder(r *gin.RouterGroup, ctx *app.AppContext, chatTester ChatTester, recorder sync.ChangeRecorder) {
	RegisterCharacterRouterWithLifecycle(r, ctx, chatTester, recorder, nil)
}

func RegisterCharacterRouterWithLifecycle(r *gin.RouterGroup, ctx *app.AppContext, chatTester ChatTester, recorder sync.ChangeRecorder, lifecycle AgentRoleLifecycle) {
	repo := NewRepository(ctx)
	svc := NewService(repo, ctx, recorder)
	if concrete, ok := svc.(*service); ok {
		concrete.SetAgentRoleLifecycle(lifecycle)
	}
	handler := NewHandler(svc)
	handler.chatTester = chatTester
	admin := security.SharedCoreDataWriteOnly()
	intent := handler.guardRoleAuthority()

	r.GET("/characters", handler.List)
	r.GET("/characters/authority", handler.Authority)
	r.GET("/characters/:id", handler.Get)
	r.POST("/characters", admin, intent, handler.Create)
	r.PUT("/characters/:id", admin, intent, handler.Update)
	r.DELETE("/characters/:id", admin, intent, handler.Delete)
	r.POST("/characters/:id/active", admin, intent, handler.SetActive)
	r.POST("/characters/:id/test", handler.Test)
	r.POST("/characters/:id/avatar", admin, intent, handler.UploadAvatar)
	r.GET("/characters/:id/avatar", handler.GetAvatar)
}
