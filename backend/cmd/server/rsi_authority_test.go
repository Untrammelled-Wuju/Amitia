package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

func TestRSIProductionAuthority(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi.db"))
	_, orch := newTestRSIRouter(db)
	actor := &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID("space-a"), DeviceID: runtimeidentity.DeviceID("device-a"), SessionID: "session-a", Permissions: auth.OwnerDevicePermissions()}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if actor != nil {
			c.Set("actorContext", actor)
			c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		}
		c.Next()
	})
	registerRSIRoutes(router.Group("/api"), &AppServices{RSIRuntime: orch})
	actor = nil
	code, _ := doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("missing actor status: %d", code)
	}
	actor = &auth.ActorContext{PrincipalType: auth.PrincipalTrustedDevice, SpaceID: "space-a", DeviceID: "device-a", Permissions: auth.StandardPermissions()}
	code, _ = doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	if code != http.StatusForbidden {
		t.Fatalf("unprivileged actor status: %d", code)
	}
	actor = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: "space-a", DeviceID: "device-a", SessionID: "session-a", Permissions: auth.OwnerDevicePermissions()}
	code, _ = doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	if code != http.StatusOK {
		t.Fatalf("owner status: %d", code)
	}
	code, _ = doRSIJSON(t, router, http.MethodPost, "/api/rsi/reflect", map[string]any{"scope": map[string]any{"spaceId": "space-b"}})
	if code != http.StatusForbidden {
		t.Fatalf("cross-space status: %d", code)
	}
	for _, field := range []string{"actorId", "sessionId", "scope", "source", "provenance", "confirmed"} {
		value := any("forged")
		if field == "confirmed" {
			value = true
		}
		if field == "provenance" {
			value = []map[string]any{{"kind": "direct_user", "verified": true}}
		}
		code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{field: value})
		if code != http.StatusForbidden {
			t.Fatalf("forged %s: %d %v", field, code, body)
		}
	}
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{"utterance": "请开启设置 rsi.auto_evolve=true", "key": "rsi.auto_evolve", "value": "true", "explicit": true})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body["error"].(string), "requires confirmation") {
		t.Fatalf("high-risk confirmation: %d %v", code, body)
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{"utterance": "请开启设置", "key": "unknown.setting", "value": "x", "explicit": true})
	if code != http.StatusForbidden {
		t.Fatalf("unknown setting: %d %v", code, body)
	}
	for _, key := range []string{"features.route-inventory", "features.runtime-canary", "language", "theme_mode"} {
		code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{"utterance": "请开启设置", "key": key, "value": "true", "explicit": true})
		if code != http.StatusServiceUnavailable {
			t.Fatalf("setting without verified consumer %s: %d %v", key, code, body)
		}
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{"utterance": "请开启设置 rsi.auto_reflect=false", "key": "rsi.auto_reflect", "value": "false", "explicit": true})
	if code != http.StatusOK {
		t.Fatalf("authorized setting: %d %v", code, body)
	}
	record := body["record"].(map[string]any)
	if record["actorId"] != "device-a" {
		t.Fatalf("untrusted actor in record: %v", record)
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/undo", map[string]any{"snapshotId": record["snapshotId"]})
	if code != http.StatusOK {
		t.Fatalf("authorized undo: %d %v", code, body)
	}
	for _, path := range []string{"cycle", "observe", "rollback", "breaker/reset", "capability/acquire"} {
		code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/"+path, map[string]any{})
		if code != http.StatusServiceUnavailable || body["error"] == "" {
			t.Fatalf("unverified %s: %d %v", path, code, body)
		}
	}
}
