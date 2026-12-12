package delivery

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/pkg/comment/response"
	"github.com/u-ai/backend/pkg/util"
)

type SubmitIntentRequest struct {
	Channel       string `json:"channel"`
	PeerID        string `json:"peerId"`
	Text          string `json:"text"`
	InteractionID string `json:"interactionId"`
	MessageID     string `json:"messageId"`
}

type SubmitHandler struct {
	store        *SQLiteDeliveryStore
	resolver     ChannelResolver
	limiter      *SpaceChannelRateLimiter
	audit        SubmitAuditSink
	maxTextBytes int
}

type SubmitRouterOption func(*SubmitHandler)

func WithChannelResolver(resolver ChannelResolver) SubmitRouterOption {
	return func(h *SubmitHandler) {
		if resolver != nil {
			h.resolver = resolver
		}
	}
}

func WithSubmitRateLimiter(limiter *SpaceChannelRateLimiter) SubmitRouterOption {
	return func(h *SubmitHandler) {
		if limiter != nil {
			h.limiter = limiter
		}
	}
}

func WithSubmitAuditSink(sink SubmitAuditSink) SubmitRouterOption {
	return func(h *SubmitHandler) {
		if sink != nil {
			h.audit = sink
		}
	}
}

func WithMaxSubmitTextBytes(limit int) SubmitRouterOption {
	return func(h *SubmitHandler) {
		if limit > 0 {
			h.maxTextBytes = limit
		}
	}
}

func NewSubmitHandler(store *SQLiteDeliveryStore) *SubmitHandler {
	return &SubmitHandler{
		store:        store,
		resolver:     BuildBuiltinChannelResolver(),
		limiter:      NewSpaceChannelRateLimiter(DefaultSubmitRateLimit, DefaultSubmitRateWindow),
		audit:        NewLogSubmitAuditSink(),
		maxTextBytes: MaxSubmitTextBytes,
	}
}

func (h *SubmitHandler) Submit(c *gin.Context) {
	actor := security.GetActor(c)
	if actor == nil {
		util.ErrorResponse(c, response.Unauthorized, "未认证", nil)
		return
	}
	var req SubmitIntentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.ErrorResponse(c, response.InvalidParams, err.Error(), nil)
		return
	}
	record := func(outcome, reasonCode string, inserted bool) {
		event := SubmitAuditEvent{
			SpaceID:       actor.SpaceID.String(),
			DeviceID:      actor.DeviceID.String(),
			PrincipalType: string(actor.PrincipalType),
			AuthMethod:    actor.AuthMethod,
			Channel:       req.Channel,
			PeerID:        req.PeerID,
			InteractionID: req.InteractionID,
			MessageID:     req.MessageID,
			Outcome:       outcome,
			ReasonCode:    reasonCode,
			Inserted:      inserted,
		}
		auditFailure(h.audit.RecordChannelSubmit(event))
	}
	if req.Channel == "" || req.PeerID == "" || req.Text == "" {
		record("denied", "invalid_params", false)
		util.ErrorResponse(c, response.InvalidParams, "channel, peerId, text 不能为空", nil)
		return
	}
	if len(req.Text) > h.maxTextBytes {
		record("denied", "text_too_long", false)
		util.ErrorResponse(c, response.InvalidParams, fmt.Sprintf("text 超过 %d 字节上限", h.maxTextBytes), nil)
		return
	}
	if !h.resolver.Has(req.Channel) {
		record("denied", "unknown_channel", false)
		util.ErrorResponse(c, response.InvalidParams, fmt.Sprintf("channel %s not available", req.Channel), nil)
		return
	}
	interactionID := req.InteractionID
	if interactionID == "" {
		interactionID = "channel-" + req.MessageID
	}
	existing, err := h.store.GetIntentByInteraction(interactionID)
	if err != nil {
		record("error", "idempotency_lookup_failed", false)
		util.ErrorResponse(c, response.InternalError, "提交失败: "+err.Error(), nil)
		return
	}
	if existing != nil {
		record("success", "duplicate", false)
		util.SuccessResponse(c, gin.H{
			"inserted":   false,
			"id":         existing.ID,
			"status":     string(existing.Status),
			"maxRetries": existing.MaxRetries,
			"createdAt":  existing.CreatedAt.Format(time.RFC3339),
		})
		return
	}
	if !h.limiter.Allow(actor.SpaceID.String(), req.Channel) {
		record("denied", "rate_limited", false)
		util.ErrorResponse(c, response.TooManyRequests, "提交过于频繁，请稍后再试", nil)
		return
	}
	payload, _ := json.Marshal(map[string]interface{}{
		"messageId": req.MessageID,
		"content":   req.Text,
	})
	intent := NewDeliveryIntent(interactionID, req.Channel, req.PeerID, "text", payload)
	inserted, err := h.store.SubmitIntent(intent)
	if err != nil {
		record("error", "submit_failed", false)
		util.ErrorResponse(c, response.InternalError, "提交失败: "+err.Error(), nil)
		return
	}
	record("success", "inserted", inserted)
	util.SuccessResponse(c, gin.H{
		"inserted":   inserted,
		"id":         intent.ID,
		"status":     string(intent.Status),
		"maxRetries": intent.MaxRetries,
		"createdAt":  intent.CreatedAt.Format(time.RFC3339),
	})
}

func RegisterSubmitRouter(r *gin.RouterGroup, store *SQLiteDeliveryStore, opts ...SubmitRouterOption) {
	handler := NewSubmitHandler(store)
	for _, opt := range opts {
		opt(handler)
	}
	r.POST("/delivery/submit", handler.Submit)
}
