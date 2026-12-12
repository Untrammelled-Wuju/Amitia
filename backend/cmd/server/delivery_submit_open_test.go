package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/delivery"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"gorm.io/gorm"
)

func repoFile(t *testing.T, candidates ...string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for index := 0; index < 8; index++ {
		for _, candidate := range candidates {
			absolute := filepath.Join(dir, candidate)
			if info, statErr := os.Stat(absolute); statErr == nil && !info.IsDir() {
				return absolute
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("仓库文件未找到：%v", candidates)
	return ""
}

func TestDeliverySubmitRouteIsOpenToAuthenticatedNonAdminActor(t *testing.T) {
	source, err := os.ReadFile(repoFile(t, "backend/internal/delivery/submit_handler.go", "internal/delivery/submit_handler.go"))
	if err != nil {
		t.Fatalf("read submit handler: %v", err)
	}
	text := string(source)
	if strings.Contains(text, "SharedCoreAdminOnly") {
		t.Fatal("提交入口仍挂 SharedCoreAdminOnly，普通用户无法提交")
	}
	if !strings.Contains(text, `r.POST("/delivery/submit", handler.Submit)`) {
		t.Fatal("提交路由注册形态已变化，需同步本门禁断言")
	}

	routerSource, err := os.ReadFile(repoFile(t, "backend/cmd/server/router.go", "router.go"))
	if err != nil {
		t.Fatalf("read router: %v", err)
	}
	routerText := string(routerSource)
	for _, fragment := range []string{"delivery.WithChannelResolver(", "delivery.WithSubmitRateLimiter(", "delivery.WithSubmitAuditSink("} {
		if !strings.Contains(routerText, fragment) {
			t.Fatalf("生产装配缺少护栏选项：%s", fragment)
		}
	}
}

func TestDeliverySubmitRouterAcceptsOrdinaryAuthenticatedActor(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	store := delivery.NewSQLiteDeliveryStore(db)
	if err := store.InitSchema(); err != nil {
		t.Fatalf("init schema: %v", err)
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	authenticated := false
	engine.Use(func(c *gin.Context) {
		if authenticated {
			c.Set("actorContext", &auth.ActorContext{
				PrincipalType: auth.PrincipalLocalUI,
				SpaceID:       runtimeidentity.SpaceID("space-b26-cmd"),
				DeviceID:      "device-ordinary",
				AuthMethod:    "desktop_session",
			})
		}
		c.Next()
	})
	delivery.RegisterSubmitRouter(engine.Group("/api"), store)

	post := func(body string) map[string]interface{} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/delivery/submit", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(recorder, request)
		var payload map[string]interface{}
		_ = json.Unmarshal(recorder.Body.Bytes(), &payload)
		return payload
	}

	unauthenticated := post(`{"channel":"web","peerId":"peer-1","text":"hello","interactionId":"inter-cmd-1","messageId":"m-cmd-1"}`)
	if code, _ := unauthenticated["code"].(float64); int(code) != 401 {
		t.Fatalf("未认证提交期望 401，实际 %v", unauthenticated)
	}

	authenticated = true
	allowed := post(`{"channel":"web","peerId":"peer-1","text":"hello","interactionId":"inter-cmd-2","messageId":"m-cmd-2"}`)
	if code, _ := allowed["code"].(float64); int(code) != 200 {
		t.Fatalf("普通已认证 actor 期望 200，实际 %v", allowed)
	}
	data, _ := allowed["data"].(map[string]interface{})
	if data["inserted"] != true {
		t.Fatalf("首次提交期望 inserted=true，实际 %v", data["inserted"])
	}

	rejected := post(`{"channel":"im.none","peerId":"peer-1","text":"hello","interactionId":"inter-cmd-3","messageId":"m-cmd-3"}`)
	if code, _ := rejected["code"].(float64); int(code) != 400 {
		t.Fatalf("未知渠道期望 400，实际 %v", rejected)
	}
	if rejected["msg"] != "channel im.none not available" {
		t.Fatalf("未知渠道错误未原样透传：%v", rejected["msg"])
	}
}
