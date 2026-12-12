package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/runtimeobservability"
	"gorm.io/gorm"
)

const userObservabilityDefaultLimit = 20
const userObservabilityMaxLimit = 50

type userObservabilityInteraction struct {
	ID           string     `json:"id"`
	Status       string     `json:"status"`
	Priority     int        `json:"priority"`
	Path         string     `json:"path"`
	StateVersion int64      `json:"stateVersion"`
	CancelReason string     `json:"cancelReason,omitempty"`
	DeadlineAt   *time.Time `json:"deadlineAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

type userObservabilityDelivery struct {
	Channel       string `json:"channel"`
	LeaseState    string `json:"leaseState"`
	DeliveryState string `json:"deliveryState"`
	Attempt       int    `json:"attempt"`
	InteractionID string `json:"interactionId,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

type userObservabilityAuditEvent struct {
	ID            string `json:"id"`
	EventType     string `json:"eventType"`
	Severity      string `json:"severity"`
	Outcome       string `json:"outcome"`
	PrincipalType string `json:"principalType,omitempty"`
	ReasonCode    string `json:"reasonCode,omitempty"`
	OccurredAt    string `json:"occurredAt"`
}

func registerUserObservabilityRoutes(group *gin.RouterGroup, services *AppServices) {
	group.GET("/my/observability/overview", func(c *gin.Context) {
		spaceID, _, err := userObservabilityActor(c)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "msg": err.Error()})
			return
		}
		data := runtimeobservability.SnapshotScoped(c.Request.Context(), services.DB, nil, spaceID)
		c.JSON(http.StatusOK, gin.H{"code": http.StatusOK, "msg": "ok", "data": data})
	})
	group.GET("/my/observability/interactions", func(c *gin.Context) {
		spaceID, _, err := userObservabilityActor(c)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "msg": err.Error()})
			return
		}
		limit, ok := userObservabilityLimit(c)
		if !ok {
			return
		}
		page, ok := userObservabilityPage(c)
		if !ok {
			return
		}
		items, total, queryErr := listUserObservabilityInteractions(c.Request.Context(), services.DB, spaceID, page, limit)
		if queryErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": http.StatusInternalServerError, "msg": queryErr.Error()})
			return
		}
		data := gin.H{"items": items, "page": page, "limit": limit, "total": total, "hasMore": int64(page*limit) < total}
		if strings.EqualFold(strings.TrimSpace(c.Query("include")), "deliveries") {
			deliveries, deliveryErr := listUserObservabilityDeliveries(c.Request.Context(), services.DB, spaceID, limit)
			if deliveryErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"code": http.StatusInternalServerError, "msg": deliveryErr.Error()})
				return
			}
			data["deliveries"] = deliveries
		}
		c.JSON(http.StatusOK, gin.H{"code": http.StatusOK, "msg": "ok", "data": data})
	})
	group.GET("/my/observability/audit", func(c *gin.Context) {
		spaceID, _, err := userObservabilityActor(c)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"code": http.StatusUnauthorized, "msg": err.Error()})
			return
		}
		limit, ok := userObservabilityLimit(c)
		if !ok {
			return
		}
		page, ok := userObservabilityPage(c)
		if !ok {
			return
		}
		items, total, queryErr := listUserObservabilityAuditEvents(c.Request.Context(), services.DB, spaceID, page, limit)
		if queryErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"code": http.StatusInternalServerError, "msg": queryErr.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": http.StatusOK, "msg": "ok", "data": gin.H{"items": items, "page": page, "limit": limit, "total": total, "hasMore": int64(page*limit) < total}})
	})
}

func userObservabilityActor(c *gin.Context) (string, *auth.ActorContext, error) {
	actor, found := auth.FromContext(c.Request.Context())
	if !found || actor == nil {
		return "", nil, errUserObservabilityUnauthorized("unauthorized: missing actor context")
	}
	spaceID := strings.TrimSpace(actor.SpaceID.String())
	if spaceID == "" {
		return "", nil, errUserObservabilityUnauthorized("unauthorized: missing space identity")
	}
	return spaceID, actor, nil
}

type userObservabilityError string

func (e userObservabilityError) Error() string { return string(e) }

func errUserObservabilityUnauthorized(message string) error { return userObservabilityError(message) }

func userObservabilityLimit(c *gin.Context) (int, bool) {
	raw := strings.TrimSpace(c.Query("limit"))
	limit := userObservabilityDefaultLimit
	if raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			c.JSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "msg": "limit must be a positive integer"})
			return 0, false
		}
		limit = parsed
	}
	if limit > userObservabilityMaxLimit {
		limit = userObservabilityMaxLimit
	}
	return limit, true
}

func userObservabilityPage(c *gin.Context) (int, bool) {
	raw := strings.TrimSpace(c.Query("page"))
	if raw == "" {
		return 1, true
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "msg": "page must be a positive integer"})
		return 0, false
	}
	return page, true
}

func listUserObservabilityInteractions(ctx context.Context, db *gorm.DB, spaceID string, page, limit int) ([]userObservabilityInteraction, int64, error) {
	items := make([]userObservabilityInteraction, 0)
	if db == nil {
		return items, 0, nil
	}
	query := db.WithContext(ctx)
	if !query.Migrator().HasTable("interaction_records") {
		return items, 0, nil
	}
	var total int64
	if err := query.Table("interaction_records").Where("space_id = ?", spaceID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]struct {
		ID           string     `gorm:"column:id"`
		Status       string     `gorm:"column:status"`
		Priority     int        `gorm:"column:priority"`
		PathType     string     `gorm:"column:path_type"`
		StateVersion int64      `gorm:"column:status_version"`
		CancelReason string     `gorm:"column:cancel_reason"`
		DeadlineAt   *time.Time `gorm:"column:deadline_at"`
		CreatedAt    time.Time  `gorm:"column:created_at"`
		UpdatedAt    time.Time  `gorm:"column:updated_at"`
	}, 0)
	if err := query.Table("interaction_records").
		Select("id,status,priority,path_type,status_version,cancel_reason,deadline_at,created_at,updated_at").
		Where("space_id = ?", spaceID).
		Order("updated_at DESC, id DESC").
		Limit(limit).
		Offset((page - 1) * limit).
		Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	for _, row := range rows {
		item := userObservabilityInteraction{
			ID:           row.ID,
			Status:       row.Status,
			Priority:     row.Priority,
			Path:         row.PathType,
			StateVersion: row.StateVersion,
			CancelReason: strings.TrimSpace(row.CancelReason),
			DeadlineAt:   row.DeadlineAt,
			CreatedAt:    row.CreatedAt,
			UpdatedAt:    row.UpdatedAt,
		}
		items = append(items, item)
	}
	return items, total, nil
}

func listUserObservabilityDeliveries(ctx context.Context, db *gorm.DB, spaceID string, limit int) ([]userObservabilityDelivery, error) {
	deliveries := make([]userObservabilityDelivery, 0)
	if db == nil || !db.Migrator().HasTable("delivery_intents") || !db.Migrator().HasTable("interaction_records") {
		return deliveries, nil
	}
	rows := make([]struct {
		InteractionID string `gorm:"column:interaction_id"`
		Channel       string `gorm:"column:channel"`
		Status        string `gorm:"column:status"`
		RetryCount    int    `gorm:"column:retry_count"`
		LeaseOwner    string `gorm:"column:lease_owner"`
		CreatedAt     string `gorm:"column:created_at"`
		SentAt        string `gorm:"column:sent_at"`
		DeliveredAt   string `gorm:"column:delivered_at"`
	}, 0)
	err := db.WithContext(ctx).Table("delivery_intents").
		Select("interaction_id,channel,status,retry_count,lease_owner,created_at,sent_at,delivered_at").
		Where("interaction_id IN (?)", db.WithContext(ctx).Table("interaction_records").Select("id").Where("space_id = ?", spaceID)).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		leaseState := "free"
		if strings.TrimSpace(row.LeaseOwner) != "" {
			leaseState = "leased"
		}
		deliveries = append(deliveries, userObservabilityDelivery{
			Channel:       row.Channel,
			LeaseState:    leaseState,
			DeliveryState: row.Status,
			Attempt:       row.RetryCount + 1,
			InteractionID: row.InteractionID,
			UpdatedAt:     firstUserObservabilityTimestamp(row.DeliveredAt, row.SentAt, row.CreatedAt),
		})
	}
	return deliveries, nil
}

func listUserObservabilityAuditEvents(ctx context.Context, db *gorm.DB, spaceID string, page, limit int) ([]userObservabilityAuditEvent, int64, error) {
	items := make([]userObservabilityAuditEvent, 0)
	if db == nil || !db.Migrator().HasTable("security_audit_events") {
		return items, 0, nil
	}
	query := db.WithContext(ctx).Table("security_audit_events").Where("space_id = ?", spaceID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]struct {
		EventID       string `gorm:"column:event_id"`
		EventType     string `gorm:"column:event_type"`
		Severity      string `gorm:"column:severity"`
		Outcome       string `gorm:"column:outcome"`
		PrincipalType string `gorm:"column:principal_type"`
		ReasonCode    string `gorm:"column:reason_code"`
		OccurredAt    string `gorm:"column:occurred_at"`
	}, 0)
	if err := query.
		Select("event_id,event_type,severity,outcome,principal_type,reason_code,occurred_at").
		Order("occurred_at DESC, event_id DESC").
		Limit(limit).
		Offset((page - 1) * limit).
		Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	for _, row := range rows {
		items = append(items, userObservabilityAuditEvent{
			ID:            row.EventID,
			EventType:     row.EventType,
			Severity:      row.Severity,
			Outcome:       row.Outcome,
			PrincipalType: row.PrincipalType,
			ReasonCode:    row.ReasonCode,
			OccurredAt:    row.OccurredAt,
		})
	}
	return items, total, nil
}

func firstUserObservabilityTimestamp(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
