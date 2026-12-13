package temporal

import (
	"errors"
	"net/http"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/requestidentity"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }
func (h *Handler) GetUserProfile(c *gin.Context) {
	profile, err := h.service.GetProfile(c.Request.Context(), OwnerSpace, apiSpaceID(c))
	h.respond(c, profile, err)
}

func (h *Handler) UpdateUserProfile(c *gin.Context) {
	var input ProfilePatch
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": err.Error()})
		return
	}
	profile, err := h.service.PatchProfile(c.Request.Context(), OwnerSpace, apiSpaceID(c), input)
	h.respond(c, profile, err)
}

func (h *Handler) GetSnapshot(c *gin.Context) {
	if !h.requireCharacterOwner(c, strings.TrimSpace(c.Query("characterId"))) {
		return
	}
	snapshot, err := h.service.ResolveSnapshot(c.Request.Context(), snapshotInput(c))
	h.respond(c, snapshot, err)
}

func (h *Handler) GetDiagnostics(c *gin.Context) {
	if !h.requireCharacterOwner(c, strings.TrimSpace(c.Query("characterId"))) {
		return
	}
	snapshot, err := h.service.ResolveSnapshot(c.Request.Context(), snapshotInput(c))
	if err != nil {
		h.respond(c, nil, err)
		return
	}
	h.respond(c, gin.H{"snapshot": snapshot, "core": gin.H{"featureFlags": h.service.FeatureFlags(), "clockSource": "system", "timezone": snapshot.UserTime.Timezone, "tzdb": "go-embedded-tzdata/" + runtime.Version()}, "relationshipTime": snapshot.RelationshipTime, "promptSections": []gin.H{{"type": "temporal_context", "content": h.service.RenderSnapshot(snapshot)}}, "commitEffects": []interface{}{}, "metrics": h.service.Metrics(), "diagnostics": []string{}, "snapshotVersion": SnapshotVersion}, nil)
}

func (h *Handler) requireCharacterOwner(c *gin.Context, characterID string) bool {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return true
	}
	owned, err := h.service.CharacterOwnedBy(characterID, apiSpaceID(c))
	if err != nil {
		h.respond(c, nil, err)
		return false
	}
	if !owned {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "角色不存在"})
		return false
	}
	return true
}

func (h *Handler) respond(c *gin.Context, data interface{}, err error) {
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"code": 200, "data": data, "msg": "操作成功"})
		return
	}
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrInvalidConfig):
		status = http.StatusBadRequest
	case errors.Is(err, ErrInvalidOwner):
		status = http.StatusBadRequest
	}
	c.JSON(status, gin.H{"code": status, "msg": err.Error()})
}

func apiSpaceID(c *gin.Context) string {
	return requestidentity.ResolveGin(c)
}

func snapshotInput(c *gin.Context) SnapshotInput {
	return SnapshotInput{SpaceID: apiSpaceID(c), CharacterID: strings.TrimSpace(c.Query("characterId")), Channel: strings.TrimSpace(c.Query("channel"))}
}
