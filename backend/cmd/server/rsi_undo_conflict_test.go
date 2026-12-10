package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
)

func TestRSIUndoRejectsInterveningUserChange(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "settings.db"))
	_, orch := newTestRSIRouter(db)
	actor := &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: "space-a", DeviceID: "device-a", SessionID: "session-a", Permissions: auth.OwnerDevicePermissions()}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("actorContext", actor)
		c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		c.Next()
	})
	registerRSIRoutes(router.Group("/api"), &AppServices{RSIRuntime: orch})
	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{"utterance": "请开启设置 rsi.auto_reflect=false", "key": "rsi.auto_reflect", "value": "false", "explicit": true})
	if code != http.StatusOK {
		t.Fatalf("setup failed %d %v", code, body)
	}
	snapshot := body["record"].(map[string]any)["snapshotId"]
	if _, err := orch.settingsStore.Upsert("rsi.auto_reflect", "true"); err != nil {
		t.Fatal(err)
	}
	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/undo", map[string]any{"snapshotId": snapshot})
	value, revision, err := orch.settingsStore.Get("rsi.auto_reflect")
	if err != nil {
		t.Fatal(err)
	}
	if code != http.StatusUnprocessableEntity || value != "true" || !strings.Contains(body["error"].(string), "revision conflict") || body["result"].(map[string]any)["writeStatus"] != "not_applied" {
		t.Fatalf("intervening change lost: undo_status=%d response=%v current_value=%q revision=%d", code, body, value, revision)
	}
}

func TestRSIUndoRestoresPresentEmptyAndRejectsABA(t *testing.T) {
	for _, aba := range []bool{false, true} {
		t.Run(map[bool]string{false: "present-baseline", true: "same-value-new-revision"}[aba], func(t *testing.T) {
			db := openTestRSIDB(t, filepath.Join(t.TempDir(), "settings.db"))
			_, orch := newTestRSIRouter(db)
			if _, err := orch.settingsStore.Upsert("rsi.auto_reflect", "true"); err != nil {
				t.Fatal(err)
			}
			actor := &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: "space-a", DeviceID: "device-a", SessionID: "session-a", Permissions: auth.OwnerDevicePermissions()}
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set("actorContext", actor)
				c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
				c.Next()
			})
			registerRSIRoutes(router.Group("/api"), &AppServices{RSIRuntime: orch})
			code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{"utterance": "请开启设置 rsi.auto_reflect=false", "key": "rsi.auto_reflect", "value": "false", "explicit": true})
			if code != http.StatusOK {
				t.Fatalf("execute: %d %v", code, body)
			}
			if aba {
				if _, err := orch.settingsStore.Upsert("rsi.auto_reflect", "true"); err != nil {
					t.Fatal(err)
				}
				if _, err := orch.settingsStore.Upsert("rsi.auto_reflect", "false"); err != nil {
					t.Fatal(err)
				}
			}
			code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/undo", map[string]any{"snapshotId": body["record"].(map[string]any)["snapshotId"]})
			value, revision, err := orch.settingsStore.Get("rsi.auto_reflect")
			if err != nil {
				t.Fatal(err)
			}
			if aba && (code != http.StatusUnprocessableEntity || value != "false") {
				t.Fatalf("ABA undo: %d %v %q", code, body, value)
			}
			if !aba && (code != http.StatusOK || value != "true" || revision == 0) {
				t.Fatalf("baseline restore: %d %v value=%q revision=%d", code, body, value, revision)
			}
		})
	}
}
