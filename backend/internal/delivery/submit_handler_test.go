package delivery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/securityaudit"
	"gorm.io/gorm"
)

type submitStubAdapter struct{ name string }

func (a submitStubAdapter) Deliver(DeliveryIntent) error { return nil }
func (a submitStubAdapter) Name() string                { return a.name }
func (a submitStubAdapter) ProviderInstanceID() string  { return "test." + a.name }

func newSubmitActorEngine(store *SQLiteDeliveryStore, actor *auth.ActorContext, opts ...SubmitRouterOption) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		if actor != nil {
			c.Set("actorContext", actor)
		}
		c.Next()
	})
	RegisterSubmitRouter(engine.Group("/api"), store, opts...)
	return engine
}

func ordinarySubmitActor() *auth.ActorContext {
	return &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-submit"),
		DeviceID:      "device-ordinary",
		AuthMethod:    security.AuthMethodDesktopSession,
	}
}

func postSubmit(engine *gin.Engine, body string) (int, map[string]interface{}) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/delivery/submit", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, request)
	var payload map[string]interface{}
	_ = json.Unmarshal(recorder.Body.Bytes(), &payload)
	code, _ := payload["code"].(float64)
	return int(code), payload
}

func submitBody(channel, peer, text, interaction, message string) string {
	payload := map[string]string{"channel": channel, "peerId": peer, "text": text}
	if interaction != "" {
		payload["interactionId"] = interaction
	}
	if message != "" {
		payload["messageId"] = message
	}
	encoded, _ := json.Marshal(payload)
	return string(encoded)
}

func TestSubmitRejectsUnauthenticatedActor(t *testing.T) {
	store := newTestStore(t)
	engine := newSubmitActorEngine(store, nil)
	code, payload := postSubmit(engine, submitBody("web", "peer-1", "hello", "inter-auth", "m-auth"))
	if code != 401 {
		t.Fatalf("未认证提交期望 401，实际 %d（%v）", code, payload)
	}
}

func TestSubmitAllowsAuthenticatedActorWithoutAdminPermission(t *testing.T) {
	store := newTestStore(t)
	actor := ordinarySubmitActor()
	actor.Permissions = nil
	engine := newSubmitActorEngine(store, actor)
	code, payload := postSubmit(engine, submitBody("web", "peer-1", "hello", "inter-open", "m-open"))
	if code != 200 {
		t.Fatalf("普通已认证 actor 期望 200，实际 %d（%v）", code, payload)
	}
	data, _ := payload["data"].(map[string]interface{})
	if data["inserted"] != true {
		t.Fatalf("首次提交期望 inserted=true，实际 %v", data["inserted"])
	}
	pending, err := store.ListPending(10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("提交后应有 1 条待投递意图，实际 %+v（%v）", pending, err)
	}
}

func TestSubmitRejectsUnknownChannelWithOriginalError(t *testing.T) {
	store := newTestStore(t)
	engine := newSubmitActorEngine(store, ordinarySubmitActor())
	code, payload := postSubmit(engine, submitBody("im.none", "peer-1", "hello", "inter-unknown", "m-unknown"))
	if code != 400 {
		t.Fatalf("未知渠道期望 400，实际 %d（%v）", code, payload)
	}
	if payload["msg"] != "channel im.none not available" {
		t.Fatalf("未知渠道错误未原样透传：%v", payload["msg"])
	}
	pending, _ := store.ListPending(10)
	if len(pending) != 0 {
		t.Fatalf("未知渠道不得写入意图，实际 %+v", pending)
	}
}

func TestSubmitEnforcesTextLimitBoundary(t *testing.T) {
	store := newTestStore(t)
	engine := newSubmitActorEngine(store, ordinarySubmitActor())
	oversized := submitBody("web", "peer-1", strings.Repeat("a", MaxSubmitTextBytes+1), "inter-long", "m-long")
	code, payload := postSubmit(engine, oversized)
	if code != 400 {
		t.Fatalf("超长文本期望 400，实际 %d（%v）", code, payload)
	}
	if !strings.Contains(payload["msg"].(string), "超过") {
		t.Fatalf("超长文本错误应说明上限：%v", payload["msg"])
	}
	limitBody := submitBody("web", "peer-2", strings.Repeat("a", MaxSubmitTextBytes), "inter-limit", "m-limit")
	code, payload = postSubmit(engine, limitBody)
	if code != 200 {
		t.Fatalf("恰好上限文本期望 200，实际 %d（%v）", code, payload)
	}
	pending, _ := store.ListPending(10)
	if len(pending) != 1 {
		t.Fatalf("上限文本应只写入 1 条意图，实际 %+v", pending)
	}
}

func TestSubmitIsIdempotentByInteractionID(t *testing.T) {
	store := newTestStore(t)
	engine := newSubmitActorEngine(store, ordinarySubmitActor())
	firstCode, firstPayload := postSubmit(engine, submitBody("web", "peer-1", "hello", "inter-same", "m-first"))
	if firstCode != 200 {
		t.Fatalf("首次提交期望 200，实际 %d（%v）", firstCode, firstPayload)
	}
	secondCode, secondPayload := postSubmit(engine, submitBody("web", "peer-1", "hello again", "inter-same", "m-second"))
	if secondCode != 200 {
		t.Fatalf("重复提交期望幂等 200，实际 %d（%v）", secondCode, secondPayload)
	}
	firstData, _ := firstPayload["data"].(map[string]interface{})
	secondData, _ := secondPayload["data"].(map[string]interface{})
	if secondData["inserted"] != false {
		t.Fatalf("重复提交期望 inserted=false，实际 %v", secondData["inserted"])
	}
	if firstData["id"] != secondData["id"] {
		t.Fatalf("重复提交应返回同一意图 ID：%v vs %v", firstData["id"], secondData["id"])
	}
	pending, _ := store.ListPending(10)
	if len(pending) != 1 {
		t.Fatalf("重复提交不得产生第二条意图，实际 %+v", pending)
	}
}

func TestSubmitRateLimitsPerSpaceChannelAndRejectsWrite(t *testing.T) {
	store := newTestStore(t)
	resolver := NewMapChannelResolverWith([]ChannelAdapter{submitStubAdapter{name: "web"}, submitStubAdapter{name: "sms"}})
	limiter := NewSpaceChannelRateLimiter(2, time.Minute)
	engine := newSubmitActorEngine(store, ordinarySubmitActor(), WithChannelResolver(resolver), WithSubmitRateLimiter(limiter))
	for index, interaction := range []string{"inter-rate-1", "inter-rate-2"} {
		code, payload := postSubmit(engine, submitBody("web", "peer-1", "hello", interaction, "m-rate-"+interaction))
		if code != 200 {
			t.Fatalf("第 %d 条提交期望 200，实际 %d（%v）", index+1, code, payload)
		}
	}
	code, payload := postSubmit(engine, submitBody("web", "peer-1", "hello", "inter-rate-3", "m-rate-3"))
	if code != 429 {
		t.Fatalf("超限提交期望 429，实际 %d（%v）", code, payload)
	}
	otherCode, _ := postSubmit(engine, submitBody("sms", "peer-1", "hello", "inter-rate-sms", "m-rate-sms"))
	if otherCode != 200 {
		t.Fatalf("限流应按 space+channel 隔离，sms 期望 200，实际 %d", otherCode)
	}
	pending, _ := store.ListPending(10)
	if len(pending) != 3 {
		t.Fatalf("被拒请求不得写入，期望 3 条意图，实际 %+v", pending)
	}
}

func TestSubmitAuditEventsAreQueryable(t *testing.T) {
	store := newTestStore(t)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open audit sqlite: %v", err)
	}
	repo := securityaudit.NewRepository(db)
	if err := repo.EnsureTable(); err != nil {
		t.Fatalf("ensure audit table: %v", err)
	}
	limiter := NewSpaceChannelRateLimiter(1, time.Minute)
	engine := newSubmitActorEngine(store, ordinarySubmitActor(),
		WithChannelResolver(NewMapChannelResolverWith([]ChannelAdapter{submitStubAdapter{name: "web"}})),
		WithSubmitRateLimiter(limiter),
		WithSubmitAuditSink(NewSecurityAuditSubmitSink(repo)))

	successCode, _ := postSubmit(engine, submitBody("web", "peer-audit", "hello", "inter-audit-1", "m-audit-1"))
	if successCode != 200 {
		t.Fatalf("审计用成功提交期望 200，实际 %d", successCode)
	}
	duplicateCode, _ := postSubmit(engine, submitBody("web", "peer-audit", "hello", "inter-audit-1", "m-audit-1"))
	if duplicateCode != 200 {
		t.Fatalf("审计用重复提交期望 200，实际 %d", duplicateCode)
	}
	unknownCode, _ := postSubmit(engine, submitBody("im.none", "peer-audit", "hello", "inter-audit-2", "m-audit-2"))
	if unknownCode != 400 {
		t.Fatalf("审计用未知渠道期望 400，实际 %d", unknownCode)
	}
	rateCode, _ := postSubmit(engine, submitBody("web", "peer-audit", "hello", "inter-audit-3", "m-audit-3"))
	if rateCode != 429 {
		t.Fatalf("审计用限流期望 429，实际 %d", rateCode)
	}

	events, err := repo.ListSpaceEventsByType("space-submit", "channel.submit", 20)
	if err != nil {
		t.Fatalf("查询审计事件失败：%v", err)
	}
	if len(events) != 4 {
		t.Fatalf("期望 4 条审计事件，实际 %d", len(events))
	}
	reasons := map[string]SubmitAuditEvent{}
	for _, event := range events {
		if event.Outcome != "success" && event.Outcome != "denied" {
			t.Fatalf("审计结果非法：%s", event.Outcome)
		}
		var details SubmitAuditEvent
		if err := json.Unmarshal([]byte(event.DetailsJSON), &details); err != nil {
			t.Fatalf("审计明细解析失败：%v", err)
		}
		if details.Channel != "web" && details.Channel != "im.none" {
			t.Fatalf("审计明细渠道异常：%s", details.Channel)
		}
		reasons[event.ReasonCode] = details
	}
	for _, reason := range []string{"inserted", "duplicate", "unknown_channel", "rate_limited"} {
		if _, ok := reasons[reason]; !ok {
			t.Fatalf("审计缺少 %s 事件，实际 %+v", reason, reasons)
		}
	}
	inserted := reasons["inserted"]
	if inserted.SpaceID != "space-submit" || inserted.DeviceID != "device-ordinary" || inserted.InteractionID != "inter-audit-1" {
		t.Fatalf("审计 actor/空间/交互字段不完整：%+v", inserted)
	}
}

func TestSpaceChannelRateLimiterRefillsAndIsolatesKeys(t *testing.T) {
	limiter := NewSpaceChannelRateLimiter(2, time.Minute)
	start := time.Unix(1764547200, 0).UTC()
	if !limiter.AllowAt("space-a", "web", start) || !limiter.AllowAt("space-a", "web", start) {
		t.Fatal("令牌桶前两次必须放行")
	}
	if limiter.AllowAt("space-a", "web", start) {
		t.Fatal("令牌桶第三次必须拒绝")
	}
	if !limiter.AllowAt("space-b", "web", start) {
		t.Fatal("限流键必须按 space 隔离")
	}
	if !limiter.AllowAt("space-a", "sms", start) {
		t.Fatal("限流键必须按 channel 隔离")
	}
	if limiter.AllowAt("space-a", "web", start.Add(29*time.Second)) {
		t.Fatal("29 秒回填不足 1 个令牌，仍应拒绝")
	}
	if !limiter.AllowAt("space-a", "web", start.Add(30*time.Second)) {
		t.Fatal("半窗口应恰好回填 1 个令牌并放行")
	}
}
