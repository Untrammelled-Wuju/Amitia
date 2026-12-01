//go:build rsi_genwhitelist && rsi_workspace

package acquisition

import (
	"context"
	"errors"
	"testing"
)

type fakeGenerationFS struct {
	files map[string][]byte
}

func newFakeGenerationFS() *fakeGenerationFS {
	return &fakeGenerationFS{files: make(map[string][]byte)}
}

func (f *fakeGenerationFS) Exists(path string) (bool, error) {
	_, found := f.files[path]
	return found, nil
}

func (f *fakeGenerationFS) WriteFile(path string, data []byte) error {
	f.files[path] = append([]byte(nil), data...)
	return nil
}

func generationPolicy() GenerationPolicy {
	return GenerationPolicy{}
}

func TestGenerationWritesIntoPluginCode(t *testing.T) {
	fs := newFakeGenerationFS()
	target, err := WriteGeneratedFile(context.Background(), generationPolicy(), fs, "demo", "plugins-code/index.js", []byte("export default 1"))
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if target != "AmitiaData/workspaces/generated/plugins-code/demo/index.js" {
		t.Fatalf("target=%s", target)
	}
	if string(fs.files[target]) != "export default 1" {
		t.Fatalf("content=%s", fs.files[target])
	}
	t.Logf("m08-s09 write target=plugins-code/demo/index.js")
}

func TestGenerationRejectsAbsolutePath(t *testing.T) {
	fs := newFakeGenerationFS()
	if _, err := WriteGeneratedFile(context.Background(), generationPolicy(), fs, "demo", "/etc/passwd", nil); !errors.Is(err, ErrGenerationDenied) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s09 absolute rejected=true")
}

func TestGenerationRejectsTraversal(t *testing.T) {
	fs := newFakeGenerationFS()
	if _, err := WriteGeneratedFile(context.Background(), generationPolicy(), fs, "demo", "plugins-code/../../backend/x.go", nil); !errors.Is(err, ErrGenerationDenied) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s09 traversal rejected=true")
}

func TestGenerationRejectsBackslash(t *testing.T) {
	fs := newFakeGenerationFS()
	if _, err := WriteGeneratedFile(context.Background(), generationPolicy(), fs, "demo", `plugins-code\index.js`, nil); !errors.Is(err, ErrGenerationDenied) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s09 backslash rejected=true")
}

func TestGenerationRejectsInvalidPlugin(t *testing.T) {
	fs := newFakeGenerationFS()
	for _, plugin := range []string{"", "Demo", "../demo", "de mo"} {
		if _, err := WriteGeneratedFile(context.Background(), generationPolicy(), fs, plugin, "plugins-code/index.js", nil); !errors.Is(err, ErrGenerationInvalid) {
			t.Fatalf("plugin=%q err=%v", plugin, err)
		}
	}
	t.Logf("m08-s09 invalid_plugin rejected=4")
}

func TestGenerationRejectsUnknownSubdir(t *testing.T) {
	fs := newFakeGenerationFS()
	if _, err := WriteGeneratedFile(context.Background(), generationPolicy(), fs, "demo", "src/index.js", nil); !errors.Is(err, ErrGenerationDenied) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s09 unknown_subdir rejected=true")
}

func TestGenerationRejectsRootOutsideWorkspace(t *testing.T) {
	fs := newFakeGenerationFS()
	for _, root := range []string{"backend", ".", "plugins-code"} {
		policy := GenerationPolicy{Root: root}
		if _, err := WriteGeneratedFile(context.Background(), policy, fs, "demo", "plugins-code/index.js", nil); !errors.Is(err, ErrGenerationDenied) {
			t.Fatalf("root=%q err=%v", root, err)
		}
	}
	t.Logf("m08-s09 outside_root rejected=3")
}

func TestGenerationCorePathIsProtected(t *testing.T) {
	cases := map[string]bool{
		"backend/internal/core.go":                  true,
		"frontend/src/App.vue":                      true,
		"AmitiaCore/main.go":                        true,
		"scripts/rsi/m01-audit.mjs":                 true,
		"plugins/trusted/index.js":                  true,
		"AmitiaData/amitia.db":                      true,
		"AmitiaData/workspaces/generated/demo/a.js": false,
		"plugins-code/demo/index.js":                false,
	}
	for path, want := range cases {
		if got := IsTrustedCorePath(path); got != want {
			t.Fatalf("path=%s got=%v want=%v", path, got, want)
		}
	}
	t.Logf("m08-s09 core_paths checked=8")
}

func TestGenerationRefusesExistingTarget(t *testing.T) {
	fs := newFakeGenerationFS()
	policy := generationPolicy()
	if _, err := WriteGeneratedFile(context.Background(), policy, fs, "demo", "plugins-code/index.js", []byte("v1")); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := WriteGeneratedFile(context.Background(), policy, fs, "demo", "plugins-code/index.js", []byte("v2")); !errors.Is(err, ErrGenerationExists) {
		t.Fatalf("err=%v", err)
	}
	policy.AllowOverwrite = true
	if _, err := WriteGeneratedFile(context.Background(), policy, fs, "demo", "plugins-code/index.js", []byte("v2")); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	t.Logf("m08-s09 existing rejected=true overwrite=allowed")
}

func TestGenerationRejectsOversizeContent(t *testing.T) {
	fs := newFakeGenerationFS()
	policy := generationPolicy()
	policy.MaxBytes = 8
	if _, err := WriteGeneratedFile(context.Background(), policy, fs, "demo", "plugins-code/index.js", []byte("0123456789")); !errors.Is(err, ErrGenerationTooLarge) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s09 oversize rejected=true")
}

func TestGenerationCanceledWritesNothing(t *testing.T) {
	fs := newFakeGenerationFS()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := WriteGeneratedFile(ctx, generationPolicy(), fs, "demo", "plugins-code/index.js", []byte("x")); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if len(fs.files) != 0 {
		t.Fatalf("canceled write mutated fs: %v", fs.files)
	}
	t.Logf("m08-s09 canceled writes=0")
}

func TestGenerationRejectsNilFS(t *testing.T) {
	if _, err := WriteGeneratedFile(context.Background(), generationPolicy(), nil, "demo", "plugins-code/index.js", nil); !errors.Is(err, ErrGenerationInvalid) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m08-s09 nil_fs rejected=true")
}

func TestGenerationTargetStaysUnderPluginDir(t *testing.T) {
	target, err := ResolveGenerationTarget(generationPolicy(), "demo", "plugins-code/sub/dir/index.js")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if target != "AmitiaData/workspaces/generated/plugins-code/demo/sub/dir/index.js" {
		t.Fatalf("target=%s", target)
	}
	t.Logf("m08-s09 nested target=plugins-code/demo/sub/dir/index.js")
}
