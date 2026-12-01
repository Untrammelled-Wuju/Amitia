package system

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/pkg/app"
)

func TestLogsFileEndpointPreservesFilesystemFailure(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("AMITIA_LOG_DIR", directory)
	const contents = "test log\n"
	if err := os.WriteFile(filepath.Join(directory, "app.log"), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "empty.log"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(directory, "directory.log"), 0700); err != nil {
		t.Fatal(err)
	}
	_, missingError := os.Lstat(filepath.Join(directory, "missing.log"))
	svc := newSetupServiceTest(t)
	var actor *auth.ActorContext
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("actorContext", actor)
		c.Next()
	})
	RegisterSystemRouter(router.Group("/api"), &app.AppContext{DB: svc.db}, svc, nil, nil, nil, nil, nil, nil, nil, nil)
	get := func(name string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/logs/files/"+name, nil))
		return recorder
	}
	if got := get("missing.log"); got.Code != http.StatusForbidden || strings.Contains(got.Body.String(), directory) {
		t.Fatalf("unauthorized read: status=%d body=%s", got.Code, got.Body.String())
	}
	actor = &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, Permissions: []string{auth.PermSystemAdmin}, IsLocalTrusted: true}
	if got := get("app.log"); got.Code != http.StatusOK || got.Body.String() != contents {
		t.Fatalf("read: status=%d body=%s", got.Code, got.Body.String())
	}
	if got := get("empty.log"); got.Code != http.StatusOK || got.Body.Len() != 0 {
		t.Fatalf("empty file: status=%d body=%s", got.Code, got.Body.String())
	}
	for _, tc := range []struct {
		name string
		code int
		err  error
	}{
		{"missing.log", http.StatusNotFound, missingError},
		{"directory.log", http.StatusForbidden, os.ErrPermission},
		{"..%5Coutside.log", http.StatusBadRequest, errInvalidLogFileName},
	} {
		got := get(tc.name)
		var failure struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(got.Body.Bytes(), &failure); err != nil || got.Code != tc.code || failure.Error != tc.err.Error() {
			t.Errorf("%s: status=%d body=%s want=%v decode=%v", tc.name, got.Code, got.Body.String(), tc.err, err)
		}
	}
}

func TestLogServicesUseRuntimeDirectory(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "mounted-logs")
	t.Setenv("AMITIA_RUNTIME_ROOT", root)
	t.Setenv("AMITIA_LOG_DIR", directory)
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	content := "older message\nmodel error latest\n{\"stage\": \"prompt_trace\", \"request_id\": \"test-request\"}\n"
	if err := os.WriteFile(filepath.Join(directory, "app.log"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	s := &service{}
	files := s.GetLogsFiles()
	if files["directory"] != directory || len(files["files"].([]interface{})) != 1 {
		t.Fatalf("wrong log directory: %v", files)
	}
	logs := s.GetLogsRecent(2)["logs"].([]interface{})
	if len(logs) != 2 || !strings.Contains(logs[0].(map[string]interface{})["line"].(string), "prompt_trace") {
		t.Fatalf("newest entries missing: %v", logs)
	}
	if len(s.GetLogsRecentErrors(10)["errors"].([]interface{})) != 1 || len(s.GetLogsModelErrors()["errors"].([]interface{})) != 1 {
		t.Fatal("error views did not read runtime logs")
	}
	if len(s.GetLogsPromptTraces(10)["traces"].([]interface{})) != 1 {
		t.Fatal("spaced JSON prompt trace was lost")
	}
	if got, err := s.GetLogsFileContent("app.log"); err != nil || got != content {
		t.Fatalf("file content=%q err=%v", got, err)
	}
}

func TestLogRecentUsesModificationTimeAndReturnsArrays(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("AMITIA_LOG_DIR", directory)
	s := &service{}
	if s.GetLogsRecent(10)["logs"].([]interface{}) == nil || s.GetLogsFiles()["files"].([]interface{}) == nil {
		t.Fatal("empty log responses must contain arrays")
	}
	for _, name := range []string{"z-old.log", "a-new.log"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(directory, "z-old.log"), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	logs := s.GetLogsRecent(1)["logs"].([]interface{})
	if logs[0].(map[string]interface{})["file"] != "a-new.log" {
		t.Fatalf("wrong order: %v", logs)
	}
}

func TestLogFilePreviewReadsBoundedTailAndRejectsTraversal(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("AMITIA_LOG_DIR", directory)
	content := strings.Repeat("old entry\n", 20000) + "latest entry\n"
	if err := os.WriteFile(filepath.Join(directory, "large.log"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	s := &service{}
	preview, err := s.GetLogsFileContent("large.log")
	if err != nil || len(preview) > 50000 || !strings.HasSuffix(preview, "latest entry\n") {
		t.Fatalf("preview did not use bounded tail: size=%d err=%v", len(preview), err)
	}
	for _, name := range []string{"..", "../outside.log", `..\outside.log`, ""} {
		if _, err := s.GetLogsFileContent(name); !errors.Is(err, errInvalidLogFileName) {
			t.Fatalf("unsafe name %q: err=%v", name, err)
		}
	}
}

func TestLogServicesRecognizeSizeRotatedFiles(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("AMITIA_LOG_DIR", directory)
	if err := os.WriteFile(
		filepath.Join(directory, "app.20261101.log.1"),
		[]byte("rotated entry\n"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	s := &service{}
	logs := s.GetLogsRecent(10)["logs"].([]interface{})
	if len(logs) != 1 ||
		logs[0].(map[string]interface{})["file"] != "app.20261101.log.1" {
		t.Fatalf("rotated log was not discovered: %v", logs)
	}
	if !isLogFileName("app.20261101.log.12") ||
		isLogFileName("app.20261101.log.tmp") ||
		isLogFileName("app.20261101.log.") {
		t.Fatal("rotated log name validation is incorrect")
	}
}

func TestParseLogLimitDefaultsAndCapsAtTwoHundred(t *testing.T) {
	if limit, err := parseLogLimit("", recentLogLimit); err != nil || limit != 200 {
		t.Fatalf("default limit mismatch: limit=%d err=%v", limit, err)
	}
	if limit, err := parseLogLimit("120", recentLogLimit); err != nil || limit != 120 {
		t.Fatalf("explicit limit mismatch: limit=%d err=%v", limit, err)
	}
	if limit, err := parseLogLimit("500", recentLogLimit); err != nil || limit != 200 {
		t.Fatalf("maximum limit mismatch: limit=%d err=%v", limit, err)
	}
	if _, err := parseLogLimit("invalid", recentLogLimit); err == nil {
		t.Fatal("invalid limit must preserve parsing error")
	}
	if _, err := parseLogLimit("0", recentLogLimit); err == nil {
		t.Fatal("zero limit must be rejected")
	}
}
