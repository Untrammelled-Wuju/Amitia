package dev_mode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/script_host"
)

func TestCandidateBuildPreservesPathsAndExcludesEarlierOutputs(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"manifest.json":     `{"plugin":{"id":"example"}}`,
		"module-a/index.js": "export const value = 'a'",
		"module-b/index.js": "export const value = 'b'",
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	registry := NewWorkspaceRegistry()
	_, err := registry.Register(context.Background(), RegisterWorkspaceInput{WorkspaceID: "ws", ExtensionID: "example", PathReference: root, ManifestPath: filepath.Join(root, "manifest.json")})
	if err != nil {
		t.Fatal(err)
	}
	pipeline := NewRebuildPipeline(nil).WithRegistry(registry)
	first, err := pipeline.BuildCandidate(context.Background(), "ws", BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := pipeline.BuildCandidate(context.Background(), "ws", BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if first.SourceHash != second.SourceHash || first.ArtifactHash == "" || first.ArtifactHash != second.ArtifactHash || first.ArtifactPath == second.ArtifactPath {
		t.Fatalf("candidate source hash or isolation changed: first=%+v second=%+v", first, second)
	}
	for name, content := range files {
		data, err := os.ReadFile(filepath.Join(second.ArtifactPath, name))
		if err != nil || string(data) != content {
			t.Fatalf("candidate file %s: %q, %v", name, data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(second.ArtifactPath, filepath.Base(first.ArtifactPath))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("earlier output included in new candidate: %v", err)
	}
	failed, err := pipeline.Build(context.Background(), "ws", BuildOptions{OutDir: root})
	if !errors.Is(err, ErrBuildFailed) || failed == nil || failed.Status != RevisionStatusFailed {
		t.Fatalf("workspace output must fail: revision=%+v error=%v", failed, err)
	}
	link := filepath.Join(t.TempDir(), "workspace-link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	failed, err = pipeline.Build(context.Background(), "ws", BuildOptions{OutDir: link})
	if !errors.Is(err, ErrBuildFailed) || failed == nil || failed.Status != RevisionStatusFailed {
		t.Fatalf("linked workspace output must fail: revision=%+v error=%v", failed, err)
	}
	failed, err = pipeline.Build(context.Background(), "ws", BuildOptions{OutDir: filepath.Join(root, "module-a")})
	if !errors.Is(err, ErrBuildFailed) || failed == nil || failed.Status != RevisionStatusFailed {
		t.Fatalf("source directory output must fail: revision=%+v error=%v", failed, err)
	}
}

func TestBuildArtifactHashIncludesEveryFile(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "index.js")
	if err := os.WriteFile(entry, []byte("entry"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := HashBuildArtifact(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.js.map"), []byte("map"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := HashBuildArtifact(context.Background(), root)
	if err != nil || first == second {
		t.Fatalf("additional compiled file must change digest: %s %s %v", first, second, err)
	}
	if err := os.WriteFile(entry, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	third, err := HashBuildArtifact(context.Background(), root)
	if err != nil || second == third {
		t.Fatalf("changed entry must change digest: %s %s %v", second, third, err)
	}
}

func TestCandidateBuildPreservesCompilerEnvironmentError(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "manifest.json")
	for name, content := range map[string]string{"manifest.json": `{}`, "tsconfig.json": `{}`, "tool.js": ""} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	registry := NewWorkspaceRegistry()
	if _, err := registry.Register(context.Background(), RegisterWorkspaceInput{WorkspaceID: "ws", ExtensionID: "example", PathReference: root, ManifestPath: manifest}); err != nil {
		t.Fatal(err)
	}
	pipeline := NewRebuildPipeline(script_host.UnavailableNodeResolver()).WithRegistry(registry)
	pipeline.SetTscPath(filepath.Join(root, "tool.js"))
	rev, err := pipeline.BuildCandidate(context.Background(), "ws", BuildOptions{})
	if !errors.Is(err, ErrBuildFailed) || !errors.Is(err, script_host.ErrNodeResolverUnavailable) || rev == nil || rev.Status != RevisionStatusFailed {
		t.Fatalf("compiler resolver failure lost: revision=%+v error=%v", rev, err)
	}
}

func TestCandidateBuildRejectsLinkedSource(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "manifest.json")
	if err := os.WriteFile(manifest, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.js")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.js")); err != nil {
		t.Fatal(err)
	}
	registry := NewWorkspaceRegistry()
	if _, err := registry.Register(context.Background(), RegisterWorkspaceInput{WorkspaceID: "ws", ExtensionID: "example", PathReference: root, ManifestPath: manifest}); err != nil {
		t.Fatal(err)
	}
	rev, err := NewRebuildPipeline(nil).WithRegistry(registry).BuildCandidate(context.Background(), "ws", BuildOptions{})
	if !errors.Is(err, ErrBuildFailed) || !strings.Contains(err.Error(), "not a regular file") || rev == nil || rev.Status != RevisionStatusFailed {
		t.Fatalf("linked source was not rejected: revision=%+v error=%v", rev, err)
	}
}

func TestCandidateCopyPreservesFilesystemError(t *testing.T) {
	root := t.TempDir()
	err := copySourceToDist(root, filepath.Join(root, "missing.js"), t.TempDir())
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source error was lost: %v", err)
	}
}
