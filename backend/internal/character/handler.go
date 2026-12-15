// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package character

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/requestidentity"
	"github.com/u-ai/backend/pkg/comment/response"
	"github.com/u-ai/backend/pkg/util"
)

type readScopedCharacterService interface {
	ListForSpace(includeDisabled bool, spaceID string) ([]Character, error)
	GetByIDForSpace(id, spaceID string) (*Character, error)
}

type syncScopedCharacterService interface {
	CreateForSpace(req *CreateCharacterRequest, spaceID string) (*Character, error)
	UpdateForSpace(id string, req *UpdateCharacterRequest, spaceID string) (*Character, error)
	DeleteForSpace(id string, spaceID string) error
	SetActiveForSpace(id string, spaceID string) (*Character, error)
	UpdateAvatarForSpace(id string, avatarURL string, spaceID string) error
}

type ChatTester interface {
	TestChat(ctx context.Context, characterID string, userMessage string) (string, error)
}

type Handler struct {
	service    Service
	chatTester ChatTester
}

func NewHandler(srv Service) *Handler {
	return &Handler{service: srv}
}

func (h *Handler) List(c *gin.Context) {
	includeDisabled := c.Query("includeDisabled") == "true"
	var chars []Character
	var err error
	if scoped, ok := h.service.(readScopedCharacterService); ok {
		chars, err = scoped.ListForSpace(includeDisabled, requestidentity.ResolveGin(c))
	} else {
		chars, err = h.service.List(includeDisabled)
	}
	if err != nil {
		util.ErrorResponse(c, response.InternalError, err.Error(), nil)
		return
	}
	h.stampRoleAuthority(c, chars)
	util.SuccessResponse(c, chars)
}

func (h *Handler) Get(c *gin.Context) {
	id := c.Param("id")
	var char *Character
	var err error
	if scoped, ok := h.service.(readScopedCharacterService); ok {
		char, err = scoped.GetByIDForSpace(id, requestidentity.ResolveGin(c))
	} else {
		char, err = h.service.GetByID(id)
	}
	if err != nil {
		util.ErrorResponse(c, response.NotFound, err.Error(), nil)
		return
	}
	h.stampRoleAuthority(c, char)
	util.SuccessResponse(c, char)
}

func (h *Handler) Create(c *gin.Context) {
	var req CreateCharacterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.ErrorResponse(c, response.InvalidParams, err.Error(), nil)
		return
	}
	var char *Character
	var err error
	if scoped, ok := h.service.(syncScopedCharacterService); ok {
		char, err = scoped.CreateForSpace(&req, requestidentity.ResolveGin(c))
	} else {
		char, err = h.service.Create(&req)
	}
	if err != nil {
		util.ErrorResponse(c, response.InternalError, err.Error(), nil)
		return
	}
	h.stampRoleAuthority(c, char)
	util.SuccessMsgResponse(c, "角色创建成功", char)
}

func (h *Handler) Update(c *gin.Context) {
	id := c.Param("id")
	var req UpdateCharacterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.ErrorResponse(c, response.InvalidParams, err.Error(), nil)
		return
	}
	var char *Character
	var err error
	if scoped, ok := h.service.(syncScopedCharacterService); ok {
		char, err = scoped.UpdateForSpace(id, &req, requestidentity.ResolveGin(c))
	} else {
		char, err = h.service.Update(id, &req)
	}
	if err != nil {
		util.ErrorResponse(c, response.OperationFailed, err.Error(), nil)
		return
	}
	h.stampRoleAuthority(c, char)
	util.SuccessMsgResponse(c, "角色更新成功", char)
}

func (h *Handler) Delete(c *gin.Context) {
	id := c.Param("id")
	var err error
	if scoped, ok := h.service.(syncScopedCharacterService); ok {
		err = scoped.DeleteForSpace(id, requestidentity.ResolveGin(c))
	} else {
		err = h.service.Delete(id)
	}
	if err != nil {
		util.ErrorResponse(c, response.NotFound, err.Error(), nil)
		return
	}
	util.SuccessMsgResponse(c, "角色已删除", nil)
}

func (h *Handler) SetActive(c *gin.Context) {
	id := c.Param("id")
	var char *Character
	var err error
	if scoped, ok := h.service.(syncScopedCharacterService); ok {
		char, err = scoped.SetActiveForSpace(id, requestidentity.ResolveGin(c))
	} else {
		char, err = h.service.SetActive(id)
	}
	if err != nil {
		util.ErrorResponse(c, response.OperationFailed, err.Error(), nil)
		return
	}
	h.stampRoleAuthority(c, char)
	util.SuccessMsgResponse(c, "已切换活跃角色", char)
}

func (h *Handler) Test(c *gin.Context) {
	id := c.Param("id")
	if scoped, ok := h.service.(readScopedCharacterService); ok {
		if _, err := scoped.GetByIDForSpace(id, requestidentity.ResolveGin(c)); err != nil {
			util.ErrorResponse(c, response.NotFound, err.Error(), nil)
			return
		}
	}
	var req struct {
		Message string `json:"message"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Message == "" {
		util.ErrorResponse(c, response.InvalidParams, util.OriginalErrorMessage(err, "message is required"), nil)
		return
	}
	if h.chatTester == nil {
		util.ErrorResponse(c, response.InternalError, "测试功能不可用", nil)
		return
	}
	reply, err := h.chatTester.TestChat(c.Request.Context(), id, req.Message)
	if err != nil {
		util.ErrorResponse(c, response.OperationFailed, err.Error(), nil)
		return
	}
	util.SuccessResponse(c, gin.H{"characterId": id, "reply": reply})
}

func (h *Handler) GetAvatar(c *gin.Context) {
	var character *Character
	var err error
	if scoped, ok := h.service.(readScopedCharacterService); ok {
		character, err = scoped.GetByIDForSpace(c.Param("id"), requestidentity.ResolveGin(c))
	} else {
		character, err = h.service.GetByID(c.Param("id"))
	}
	if err != nil || character == nil {
		c.Status(http.StatusNotFound)
		return
	}
	if version := c.Query("v"); version != "" && version != character.Avatar {
		c.Status(http.StatusNotFound)
		return
	}
	name := strings.TrimPrefix(character.Avatar, "/avatars/")
	if name == character.Avatar || name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		c.Status(http.StatusNotFound)
		return
	}
	path := filepath.Join("data", "avatars", name)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "private, no-cache")
	c.File(path)
}

func (h *Handler) UploadAvatar(c *gin.Context) {
	id := c.Param("id")
	file, header, err := c.Request.FormFile("avatar")
	if err != nil {
		util.ErrorResponse(c, response.InvalidParams, err.Error(), nil)
		return
	}
	defer file.Close()

	avatarDir := filepath.Join("data", "avatars")
	if err := os.MkdirAll(avatarDir, 0755); err != nil {
		util.ErrorResponse(c, response.InternalError, err.Error(), nil)
		return
	}

	ext := filepath.Ext(header.Filename)
	if ext == "" {
		ext = ".png"
	}
	filename := uuid.New().String() + ext
	savePath := filepath.Join(avatarDir, filename)

	dst, err := os.Create(savePath)
	if err != nil {
		util.ErrorResponse(c, response.InternalError, err.Error(), nil)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		util.ErrorResponse(c, response.InternalError, err.Error(), nil)
		return
	}

	avatarUrl := "/avatars/" + filename
	if scoped, ok := h.service.(syncScopedCharacterService); ok {
		err = scoped.UpdateAvatarForSpace(id, avatarUrl, requestidentity.ResolveGin(c))
	} else {
		err = h.service.UpdateAvatar(id, avatarUrl)
	}
	if err != nil {
		util.ErrorResponse(c, response.OperationFailed, err.Error(), nil)
		return
	}

	util.SuccessResponse(c, gin.H{"avatarUrl": avatarUrl})
}
