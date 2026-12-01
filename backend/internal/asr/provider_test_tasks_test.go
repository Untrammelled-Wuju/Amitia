package asr

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/pkg/app"
	"gorm.io/gorm"
)

func TestASRTestTaskUsesSubmittedProviderAndDevice(t *testing.T) {
	var originalQueries, replacementQueries atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var payload map[string]any
		switch r.URL.Path {
		case "/original/rest/v1/auc/submit":
			payload = map[string]any{"task_id": "upstream-fixed"}
		case "/original/rest/v1/auc/query":
			attempt := originalQueries.Add(1)
			if r.Header.Get("X-NLS-Token") != "original-fixture" || r.URL.Query().Get("task_id") != "upstream-fixed" {
				http.Error(w, "unexpected provider identity", http.StatusUnauthorized)
				return
			}
			payload = map[string]any{"status": 0}
			if attempt == 2 {
				payload = map[string]any{"status": 1, "result": "original transcript"}
			}
		case "/replacement/rest/v1/auc/query":
			replacementQueries.Add(1)
			http.Error(w, "unexpected provider routing", http.StatusConflict)
			return
		default:
			http.NotFound(w, r)
			return
		}
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Errorf("encode provider response: %v", err)
		}
	}))
	defer provider.Close()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "asr.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AsrConfig{}); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	for _, config := range []*AsrConfig{
		{Name: "original", ApiType: "aliyun", BaseURL: provider.URL + "/original", ApiKey: "original-fixture", IsActive: 1},
		{Name: "replacement", ApiType: "aliyun", BaseURL: provider.URL + "/replacement", ApiKey: "replacement-fixture"},
	} {
		if err := repo.Create(config); err != nil {
			t.Fatal(err)
		}
	}
	currentService := asrService
	t.Cleanup(func() { asrService = currentService })
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("actorContext", &auth.ActorContext{SpaceID: "fixture-space", DeviceID: runtimeidentity.DeviceID(c.GetHeader("X-Test-Device")), Permissions: []string{auth.PermSystemAdmin}, IsLocalTrusted: true})
		c.Next()
	})
	RegisterAsrRouter(router.Group("/api"), &app.AppContext{DB: db})
	type result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			TaskID string `json:"taskId"`
			Status string `json:"status"`
			Text   string `json:"result"`
		} `json:"data"`
	}
	request := func(method, path, device, body string) result {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Test-Device", device)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		var decoded result
		if err := json.Unmarshal(res.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("response=%s decode=%v", res.Body.String(), err)
		}
		return decoded
	}
	submitted := request(http.MethodPost, "/api/asr/submit", "device-one", url.Values{"audioUrl": {"https://audio.example.test/sample.wav"}}.Encode())
	if submitted.Code != 200 || submitted.Data.TaskID == "" || submitted.Data.TaskID == "upstream-fixed" {
		t.Fatalf("submit=%+v", submitted)
	}
	if err := repo.Activate(2); err != nil {
		t.Fatal(err)
	}
	taskQuery := "/api/asr/query?taskId=" + url.QueryEscape(submitted.Data.TaskID)
	rejected := request(http.MethodGet, taskQuery, "device-two", "")
	if rejected.Code == 200 || originalQueries.Load() != 0 || replacementQueries.Load() != 0 {
		t.Fatalf("another device reached provider: %+v", rejected)
	}
	queried := request(http.MethodGet, taskQuery, "device-one", "")
	if queried.Code != 200 || queried.Data.Status != "processing" || originalQueries.Load() != 1 || replacementQueries.Load() != 0 {
		t.Fatalf("pending query=%+v original=%d replacement=%d", queried, originalQueries.Load(), replacementQueries.Load())
	}
	queried = request(http.MethodGet, taskQuery, "device-one", "")
	if queried.Code != 200 || queried.Data.Status != "success" || queried.Data.Text != "original transcript" || originalQueries.Load() != 2 || replacementQueries.Load() != 0 {
		t.Fatalf("query=%+v original=%d replacement=%d", queried, originalQueries.Load(), replacementQueries.Load())
	}
	rejected = request(http.MethodGet, taskQuery, "device-one", "")
	if rejected.Code == 200 || originalQueries.Load() != 2 || replacementQueries.Load() != 0 {
		t.Fatalf("finished query was sent upstream: %+v", rejected)
	}
}

func TestASRTestTaskSerializesQueriesAndReleasesSynchronousResult(t *testing.T) {
	var tasks providerTestTasks
	owner := providerTestOwner{space: "test-space", device: "test-device"}
	id, err := tasks.reserve(owner, AsrConfig{ApiType: "openai", ApiKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tasks.remove(id) })
	upstreamID := "sync:" + id
	syncResults.Store(upstreamID, "one-time result")
	tasks.publish(id, upstreamID)
	cfg, queriedID, err := tasks.beginQuery(id, owner)
	if err != nil || cfg.ApiKey != "fixture" || queriedID != upstreamID {
		t.Fatalf("begin: task=%q err=%v", queriedID, err)
	}
	if _, _, err := tasks.beginQuery(id, owner); err == nil {
		t.Fatal("concurrent query accepted")
	}
	tasks.endQuery(id)
	if _, _, err := tasks.beginQuery(id, owner); err != nil {
		t.Fatal(err)
	}
	tasks.remove(id)
	if _, exists := syncResults.Load(upstreamID); exists {
		t.Fatal("removed task retained its one-time result")
	}
}
