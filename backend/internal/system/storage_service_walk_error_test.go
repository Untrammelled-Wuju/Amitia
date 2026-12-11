package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorageInfoExposesMissingDataDirWalkError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	svc := &service{dataDir: missing, memoryConsumer: storageStatsTestPort{}}
	result := svc.GetStorageInfo()
	errText, ok := result["dataSizeError"].(string)
	if !ok || strings.TrimSpace(errText) == "" {
		t.Fatalf("expected non-empty dataSizeError for missing data dir, got %#v", result["dataSizeError"])
	}
}

func TestStorageInfoExposesUnreadableSubdirWalkError(t *testing.T) {
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(blocked, 0o755) }()

	svc := &service{dataDir: root, memoryConsumer: storageStatsTestPort{}}
	result := svc.GetStorageInfo()
	errText, ok := result["dataSizeError"].(string)
	if !ok || strings.TrimSpace(errText) == "" {
		if os.Geteuid() == 0 {
			t.Skipf("running as root: chmod 000 does not block directory reads, walk error not reproducible")
		}
		t.Fatalf("expected non-empty dataSizeError for unreadable subdir, got %#v", result["dataSizeError"])
	}
}

func TestStorageInfoHasNoDataSizeErrorOnSuccess(t *testing.T) {
	svc := &service{dataDir: t.TempDir(), memoryConsumer: storageStatsTestPort{}}
	result := svc.GetStorageInfo()
	if _, exists := result["dataSizeError"]; exists {
		t.Fatalf("unexpected dataSizeError on healthy data dir: %#v", result["dataSizeError"])
	}
}
