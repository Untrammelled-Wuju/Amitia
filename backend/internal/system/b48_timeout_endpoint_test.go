package system

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/timeoutpolicy"
	"github.com/u-ai/backend/pkg/app"
)

func TestB48TimeoutEndpoint(t *testing.T) {
	restore := timeoutpolicy.Configure(timeoutpolicy.Default())
	defer restore()
	svc := newSetupServiceTest(t)
	var actor *auth.ActorContext
	var expectedCore string
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if actor != nil {
			c.Set("actorContext", actor)
		}
		c.Next()
	})
	RegisterSystemRouter(router.Group("/api"), &app.AppContext{DB: svc.db}, svc, nil, nil, nil, nil, nil, nil, nil, nil)
	request := func(method, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/runtime/timeout/config", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if expectedCore != "" {
			req.Header.Set("X-Amitia-Expected-Core-ID", expectedCore)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != want {
			t.Fatalf("%s status=%d want=%d body=%s", method, response.Code, want, response.Body.String())
		}
		return response
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		request(method, `{"disabled":true,"seconds":300}`, http.StatusForbidden)
	}
	actor = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("b48-audit")}
	request(http.MethodPut, `{"disabled":true,"seconds":300}`, http.StatusForbidden)
	actor = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("b48-audit"), IsLocalTrusted: true, Permissions: auth.OwnerDevicePermissions()}
	expectedCore = "other-core"
	request(http.MethodPut, `{"disabled":true,"seconds":300}`, http.StatusConflict)
	expectedCore = "b48-audit"
	request(http.MethodPut, `{"disabled":false,"seconds":`, http.StatusBadRequest)
	request(http.MethodPut, `{"disabled":false,"seconds":31}`, http.StatusBadRequest)
	current, _ := timeoutpolicy.Current()
	if current != timeoutpolicy.Default() {
		t.Fatalf("rejected request changed runtime: %+v", current)
	}
	var count int64
	if err := svc.db.Table("app_settings").Where("key = ?", timeoutSettingsKey).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rejected requests persisted settings: count=%d", count)
	}
	want := timeoutpolicy.Settings{Disabled: true, Seconds: 300}
	response := request(http.MethodPut, `{"disabled":true,"seconds":300}`, http.StatusOK)
	if response.Header().Get("X-Amitia-Timeout-Seconds") != "300" || response.Header().Get("X-Amitia-Timeout-Disabled") != "true" {
		t.Fatalf("missing policy headers: %v", response.Header())
	}
	raw, _, err := NewSettingsStore(svc.db).Get(timeoutSettingsKey)
	if err != nil {
		t.Fatal(err)
	}
	var persisted timeoutpolicy.Settings
	if err := json.Unmarshal([]byte(raw), &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted != want {
		t.Fatalf("persisted=%+v want=%+v", persisted, want)
	}
	timeoutpolicy.Configure(timeoutpolicy.Default())
	(&service{db: svc.db}).loadTimeoutSettings()
	response = request(http.MethodGet, "", http.StatusOK)
	var result struct {
		Data timeoutpolicy.Settings `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data != want {
		t.Fatalf("reloaded=%+v want=%+v body=%s", result.Data, want, response.Body.String())
	}
}
