package system

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
)

func setupShadowTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("actorContext", &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, Permissions: []string{auth.PermSystemAdmin}, IsLocalTrusted: true})
		c.Next()
	})
	handler := &Handler{}
	shadowGroup := r.Group("/api")
	RegisterShadowRouter(shadowGroup, handler)
	return r
}

func TestShadowModeStatus(t *testing.T) {
	r := setupShadowTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/api/shadow/status", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestShadowModeStart(t *testing.T) {
	r := setupShadowTestRouter()
	req := httptest.NewRequest(http.MethodPost, "/api/shadow/start", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestShadowModeStop(t *testing.T) {
	r := setupShadowTestRouter()
	req := httptest.NewRequest(http.MethodPost, "/api/shadow/stop", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestShadowModeThresholds(t *testing.T) {
	r := setupShadowTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/api/shadow/thresholds", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestShadowModeCompare(t *testing.T) {
	r := setupShadowTestRouter()
	payload, err := json.Marshal(map[string]any{
		"oldMetrics": map[string]any{},
		"newMetrics": map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/shadow/compare", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestShadowModeLoadSim(t *testing.T) {
	r := setupShadowTestRouter()
	for _, body := range []string{"", `{"profile":"burst","durationSeconds":1}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/shadow/load-sim", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var result struct {
			Result struct {
				Profile string `json:"profile"`
			} `json:"result"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK || result.Result.Profile == "" || (body != "" && result.Result.Profile != "burst") {
			t.Errorf("request=%q status=%d profile=%q decode=%v", body, w.Code, result.Result.Profile, err)
		}
	}
}

func TestShadowModeRejectsMalformedActionBodies(t *testing.T) {
	router := setupShadowTestRouter()
	for _, tc := range []struct {
		path string
		body string
		want string
	}{
		{"start", `{"phase":`, "unexpected end of JSON input"},
		{"load-sim", `{"durationSeconds":"fast"}`, "cannot unmarshal string"},
		{"load-sim", `{} {}`, "after top-level value"},
		{"load-sim", `null`, "shadow request body must be a JSON object"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/shadow/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		var failure struct {
			Error  string          `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil || recorder.Code != http.StatusBadRequest || !strings.Contains(failure.Error, tc.want) || len(failure.Result) != 0 {
			t.Errorf("%s: status=%d error=%q result_present=%t decode=%v", tc.path, recorder.Code, failure.Error, len(failure.Result) != 0, err)
		}
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/shadow/status", nil))
	var state struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &state); err != nil || state.Status != "" {
		t.Fatalf("invalid start changed Shadow state: %s, decode=%v", recorder.Body.String(), err)
	}
}
