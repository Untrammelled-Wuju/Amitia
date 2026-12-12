package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeobservability"
	"github.com/u-ai/backend/internal/securityaudit"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type userObservabilityDeliveryModel struct {
	ID            string `gorm:"column:id;primaryKey"`
	InteractionID string `gorm:"column:interaction_id"`
	Channel       string `gorm:"column:channel"`
	Status        string `gorm:"column:status"`
	RetryCount    int    `gorm:"column:retry_count"`
	LeaseOwner    string `gorm:"column:lease_owner"`
	LeaseToken    string `gorm:"column:lease_token"`
	PeerID        string `gorm:"column:peer_id"`
	CreatedAt     string `gorm:"column:created_at"`
	SentAt        string `gorm:"column:sent_at"`
	DeliveredAt   string `gorm:"column:delivered_at"`
}

func (userObservabilityDeliveryModel) TableName() string { return "delivery_intents" }

func openUserObservabilityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "observability.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&interaction.InteractionRecordModel{}, &securityaudit.AuditEvent{}, &userObservabilityDeliveryModel{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedUserObservabilityInteraction(t *testing.T, db *gorm.DB, id, spaceID string, updatedAt time.Time) {
	t.Helper()
	record := interaction.InteractionRecordModel{
		ID: id, SpaceID: spaceID, CharacterID: "role-" + spaceID, ConversationID: "conversation-" + id,
		Source: "chat", RequestID: "request-" + id, Priority: 5, PathType: "interaction",
		Status: string(interaction.InteractionStatusQueued), StatusVersion: 2, CancelReason: "",
		DeadlineAt: updatedAt.Add(time.Hour), CreatedAt: updatedAt.Add(-time.Minute), UpdatedAt: updatedAt,
	}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
}

func seedUserObservabilityAuditEvent(t *testing.T, db *gorm.DB, eventID, spaceID, ipAddress, details string, occurredAt time.Time) {
	t.Helper()
	event := securityaudit.AuditEvent{
		EventID: eventID, EventType: "auth.login", Severity: "info", Outcome: "success",
		SpaceID: spaceID, DeviceID: "device-" + spaceID, SessionID: "session-secret-" + spaceID,
		PrincipalType: "local_ui", IPAddress: ipAddress, UserAgent: "agent-secret", ReasonCode: "ok",
		DetailsJSON: details, OccurredAt: occurredAt.UTC().Format(time.RFC3339Nano),
	}
	if err := db.Create(&event).Error; err != nil {
		t.Fatal(err)
	}
}

func newUserObservabilityTestRouter(db *gorm.DB) (*gin.Engine, **auth.ActorContext) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	actorSlot := new(*auth.ActorContext)
	router.Use(func(c *gin.Context) {
		if actor := *actorSlot; actor != nil {
			c.Set("actorContext", actor)
			c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		}
		c.Next()
	})
	registerUserObservabilityRoutes(router.Group("/api"), &AppServices{DB: db})
	router.GET("/api/runtime/debug/snapshot", security.SharedCoreAdminOnly(), func(c *gin.Context) {
		spaceID, _ := c.Get("spaceId")
		data := runtimeobservability.Snapshot(c.Request.Context(), db, nil)
		c.JSON(http.StatusOK, gin.H{"code": http.StatusOK, "msg": "ok", "data": data, "spaceId": spaceID})
	})
	return router, actorSlot
}

func doUserObservabilityRequest(router *gin.Engine, method, path string) (int, map[string]any, string) {
	request := httptest.NewRequest(method, path, nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	body := recorder.Body.String()
	var payload map[string]any
	_ = json.Unmarshal([]byte(body), &payload)
	return recorder.Code, payload, body
}

func userObservabilityData(t *testing.T, payload map[string]any) map[string]any {
	t.Helper()
	data, ok := payload["data"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 data：%v", payload)
	}
	return data
}

func TestUserObservabilitySpaceIsolation(t *testing.T) {
	db := openUserObservabilityTestDB(t)
	now := time.Now().UTC()
	seedUserObservabilityInteraction(t, db, "ia-1", "space-a", now.Add(-time.Minute))
	seedUserObservabilityInteraction(t, db, "ia-2", "space-a", now.Add(-2*time.Minute))
	seedUserObservabilityInteraction(t, db, "ib-1", "space-b", now.Add(-3*time.Minute))
	if err := db.Create(&userObservabilityDeliveryModel{
		ID: "d-a", InteractionID: "ia-1", Channel: "websocket", Status: "sent", RetryCount: 0,
		LeaseOwner: "owner-secret", LeaseToken: "token-secret", PeerID: "peer-secret", CreatedAt: now.Format(time.RFC3339Nano),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&userObservabilityDeliveryModel{
		ID: "d-b", InteractionID: "ib-1", Channel: "push", Status: "pending", RetryCount: 1,
		LeaseOwner: "", LeaseToken: "", PeerID: "peer-b", CreatedAt: now.Add(-time.Second).Format(time.RFC3339Nano),
	}).Error; err != nil {
		t.Fatal(err)
	}
	seedUserObservabilityAuditEvent(t, db, "audit-a", "space-a", "203.0.113.7", `{"secret":"detail-a"}`, now)
	seedUserObservabilityAuditEvent(t, db, "audit-b", "space-b", "198.51.100.9", `{"secret":"detail-b"}`, now.Add(-time.Second))

	router, actorSlot := newUserObservabilityTestRouter(db)
	*actorSlot = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("space-b"), DeviceID: runtimeidentity.DeviceID("device-b"), Permissions: auth.StandardPermissions()}

	code, payload, body := doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/interactions?include=deliveries&limit=50")
	if code != http.StatusOK {
		t.Fatalf("interactions status=%d body=%s", code, body)
	}
	data := userObservabilityData(t, payload)
	items := data["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "ib-1" {
		t.Fatalf("space-b 交互条目越界：%v", items)
	}
	deliveries := data["deliveries"].([]any)
	if len(deliveries) != 1 || deliveries[0].(map[string]any)["interactionId"] != "ib-1" {
		t.Fatalf("space-b 投递条目越界：%v", deliveries)
	}
	if strings.Contains(body, "ia-1") || strings.Contains(body, "ia-2") || strings.Contains(body, "space-a") {
		t.Fatalf("space-b 响应泄漏 space-a 数据：%s", body)
	}

	code, payload, body = doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/audit")
	if code != http.StatusOK {
		t.Fatalf("audit status=%d body=%s", code, body)
	}
	auditItems := userObservabilityData(t, payload)["items"].([]any)
	if len(auditItems) != 1 || auditItems[0].(map[string]any)["id"] != "audit-b" {
		t.Fatalf("space-b 审计条目越界：%v", auditItems)
	}
	if strings.Contains(body, "audit-a") {
		t.Fatalf("space-b 审计响应泄漏 space-a 事件：%s", body)
	}

	code, payload, body = doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/overview")
	if code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", code, body)
	}
	overview := userObservabilityData(t, payload)
	summary := overview["summary"].(map[string]any)
	if summary["interactions"].(float64) != 1 || summary["deliveries"].(float64) != 1 {
		t.Fatalf("space-b overview 计数越界：%v", summary)
	}
	meta := overview["meta"].(map[string]any)
	if meta["spaceId"] != "space-b" {
		t.Fatalf("overview 未标注 space：%v", meta)
	}
	for _, forbidden := range []string{"budgets", "tools", "circuits", "reconciliation", "metrics", "leaseOwner", "leaseToken", "peerId", "payload", "detailsJson", "ipAddress", "metadata", "inputSummary", "outputSummary", "recoveryDescriptor", "commitToken"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("overview 出现敏感/全局字段 %s：%s", forbidden, body)
		}
	}
}

func TestUserObservabilityRequiresAuth(t *testing.T) {
	db := openUserObservabilityTestDB(t)
	router, actorSlot := newUserObservabilityTestRouter(db)
	*actorSlot = nil
	for _, path := range []string{"/api/my/observability/overview", "/api/my/observability/interactions", "/api/my/observability/audit"} {
		code, _, body := doUserObservabilityRequest(router, http.MethodGet, path)
		if code != http.StatusUnauthorized {
			t.Fatalf("%s 未认证状态=%d body=%s", path, code, body)
		}
	}
	*actorSlot = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, DeviceID: runtimeidentity.DeviceID("device-x"), Permissions: auth.StandardPermissions()}
	code, _, body := doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/overview")
	if code != http.StatusUnauthorized {
		t.Fatalf("缺失 space 身份状态=%d body=%s", code, body)
	}
}

func TestUserObservabilityNonAdminCannotReadGlobalSnapshot(t *testing.T) {
	db := openUserObservabilityTestDB(t)
	seedUserObservabilityInteraction(t, db, "ia-1", "space-a", time.Now().UTC())
	router, actorSlot := newUserObservabilityTestRouter(db)
	*actorSlot = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-a"), Permissions: auth.StandardPermissions()}

	code, _, body := doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/overview")
	if code != http.StatusOK {
		t.Fatalf("普通用户 overview 状态=%d body=%s", code, body)
	}
	code, _, body = doUserObservabilityRequest(router, http.MethodGet, "/api/runtime/debug/snapshot")
	if code != http.StatusForbidden {
		t.Fatalf("非管理员全局快照状态=%d body=%s", code, body)
	}
}

func TestUserObservabilityRedactsSensitiveFields(t *testing.T) {
	db := openUserObservabilityTestDB(t)
	now := time.Now().UTC()
	seedUserObservabilityInteraction(t, db, "ia-1", "space-a", now)
	seedUserObservabilityAuditEvent(t, db, "audit-a", "space-a", "203.0.113.7", `{"secret":"detail-a"}`, now)
	if err := db.Create(&userObservabilityDeliveryModel{
		ID: "d-a", InteractionID: "ia-1", Channel: "websocket", Status: "sent", RetryCount: 0,
		LeaseOwner: "owner-secret", LeaseToken: "token-secret", PeerID: "peer-secret", CreatedAt: now.Format(time.RFC3339Nano),
	}).Error; err != nil {
		t.Fatal(err)
	}
	router, actorSlot := newUserObservabilityTestRouter(db)
	*actorSlot = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-a"), Permissions: auth.StandardPermissions()}

	for _, path := range []string{"/api/my/observability/overview", "/api/my/observability/interactions?include=deliveries", "/api/my/observability/audit"} {
		code, _, body := doUserObservabilityRequest(router, http.MethodGet, path)
		if code != http.StatusOK {
			t.Fatalf("%s 状态=%d body=%s", path, code, body)
		}
		for _, secret := range []string{"203.0.113.7", "detail-a", "owner-secret", "token-secret", "peer-secret", "agent-secret", "session-secret"} {
			if strings.Contains(body, secret) {
				t.Fatalf("%s 泄漏敏感原值 %q：%s", path, secret, body)
			}
		}
		for _, forbidden := range []string{"leaseOwner", "leaseToken", "peerId", "payload", "detailsJson", "ipAddress", "metadata", "inputSummary", "outputSummary", "recoveryDescriptor", "commitToken"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("%s 出现敏感字段名 %s：%s", path, forbidden, body)
			}
		}
	}
}

func TestUserObservabilityLimitClampedAndPagingStable(t *testing.T) {
	db := openUserObservabilityTestDB(t)
	now := time.Now().UTC()
	for index := 0; index < 60; index += 1 {
		seedUserObservabilityInteraction(t, db, fmt.Sprintf("row-%03d", index), "space-a", now.Add(-time.Duration(index)*time.Minute))
	}
	router, actorSlot := newUserObservabilityTestRouter(db)
	*actorSlot = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-a"), Permissions: auth.StandardPermissions()}

	code, payload, body := doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/interactions?limit=999")
	if code != http.StatusOK {
		t.Fatalf("limit clamp 状态=%d body=%s", code, body)
	}
	data := userObservabilityData(t, payload)
	if data["limit"].(float64) != 50 {
		t.Fatalf("limit 未夹取到 50：%v", data["limit"])
	}
	if len(data["items"].([]any)) != 50 || data["hasMore"] != true || data["total"].(float64) != 60 {
		t.Fatalf("limit clamp 分页异常：len=%d hasMore=%v total=%v", len(data["items"].([]any)), data["hasMore"], data["total"])
	}

	_, firstPayload, _ := doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/interactions?page=1&limit=20")
	_, repeatPayload, _ := doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/interactions?page=1&limit=20")
	firstIDs := userObservabilityInteractionIDs(t, userObservabilityData(t, firstPayload))
	repeatIDs := userObservabilityInteractionIDs(t, userObservabilityData(t, repeatPayload))
	if strings.Join(firstIDs, ",") != strings.Join(repeatIDs, ",") {
		t.Fatalf("同页重复请求不稳定：%v vs %v", firstIDs, repeatIDs)
	}
	if len(firstIDs) != 20 || firstIDs[0] != "row-000" || firstIDs[19] != "row-019" {
		t.Fatalf("第一页顺序异常：%v", firstIDs)
	}
	_, secondPayload, _ := doUserObservabilityRequest(router, http.MethodGet, "/api/my/observability/interactions?page=2&limit=20")
	secondIDs := userObservabilityInteractionIDs(t, userObservabilityData(t, secondPayload))
	if len(secondIDs) != 20 || secondIDs[0] != "row-020" || secondIDs[19] != "row-039" {
		t.Fatalf("第二页顺序异常：%v", secondIDs)
	}
	for _, id := range secondIDs {
		if strings.Contains(strings.Join(firstIDs, ","), id) {
			t.Fatalf("分页重叠：%v / %v", firstIDs, secondIDs)
		}
	}
}

func userObservabilityInteractionIDs(t *testing.T, data map[string]any) []string {
	t.Helper()
	raw := data["items"].([]any)
	ids := make([]string, 0, len(raw))
	for _, item := range raw {
		ids = append(ids, item.(map[string]any)["id"].(string))
	}
	return ids
}

func TestSnapshotScopedFiltersSpaceAndDropsGlobalSections(t *testing.T) {
	db := openUserObservabilityTestDB(t)
	now := time.Now().UTC()
	seedUserObservabilityInteraction(t, db, "ia-1", "space-a", now)
	seedUserObservabilityInteraction(t, db, "ib-1", "space-b", now.Add(-time.Minute))

	scoped := runtimeobservability.SnapshotScoped(context.Background(), db, nil, "space-a")
	for _, key := range []string{"budgets", "tools", "circuits", "reconciliation", "metrics"} {
		if _, exists := scoped[key]; exists {
			t.Fatalf("scoped 快照包含全局段 %s", key)
		}
	}
	raw, err := json.Marshal(scoped)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "ib-1") || strings.Contains(text, "space-b") {
		t.Fatalf("scoped 快照泄漏其他 space：%s", text)
	}
	if !strings.Contains(text, "ia-1") && !strings.Contains(text, "space-a") {
		t.Fatalf("scoped 快照缺少本 space 数据：%s", text)
	}
	full := runtimeobservability.Snapshot(context.Background(), db, nil)
	for _, key := range []string{"budgets", "tools", "circuits", "reconciliation", "metrics"} {
		if _, exists := full[key]; !exists {
			t.Fatalf("全量快照缺少既有段 %s", key)
		}
	}
}
