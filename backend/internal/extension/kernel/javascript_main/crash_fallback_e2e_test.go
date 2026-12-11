package javascript_main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/runtime"
)

const crashE2EEnvGate = "AMITIA_JS_MAIN_CRASH_E2E"

func resolveCrashE2EArtifacts(t *testing.T) (string, string) {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve cwd: %v", err)
	}
	root := filepath.Clean(filepath.Join(cwd, "..", "..", "..", "..", ".."))
	nodePath := filepath.Join(root, "AmitiaData", "node", "bin", "node")
	pluginHostPath := filepath.Join(root, "AmitiaData", "plugin-host", "dist", "index.js")
	for _, artifact := range []struct {
		path string
		kind string
	}{
		{path: nodePath, kind: "local node binary"},
		{path: pluginHostPath, kind: "plugin-host distribution"},
	} {
		info, statErr := os.Stat(artifact.path)
		if statErr != nil || info.IsDir() {
			t.Fatalf("javascript_main: crash e2e requires real %s at %s (stat err: %v)", artifact.kind, artifact.path, statErr)
		}
	}
	return nodePath, pluginHostPath
}

func writeCrashE2EPluginPackage(t *testing.T, dir string) string {
	t.Helper()
	pkgDir := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatalf("create plugin package dir: %v", err)
	}
	writeTestFile(t, filepath.Join(pkgDir, "package.json"), `{"name":"crash-e2e-demo","version":"1.0.0","type":"commonjs"}`)
	entry := filepath.Join(pkgDir, "entry.cjs")
	content := `function activate(ctx) {
  ctx.handlers.bindTool("crash_tool", async function () {
    process.stderr.write("CRASH_TOOL_MARKER\n");
    process.exit(7);
  });
}
globalThis.defineExtension({ id: "com.example/crash-e2e", name: "crash-e2e-demo", activate: activate });
`
	writeTestFile(t, entry, content)
	return entry
}

func TestPluginHostRealSubprocessCrashFallback(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess crash/fallback e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	nodePath, pluginHostPath := resolveCrashE2EArtifacts(t)

	workDir := t.TempDir()
	entry := writeCrashE2EPluginPackage(t, workDir)

	host, err := NewPluginHost(PluginHostConfig{
		InstanceID:  "inst-crash-e2e",
		ExtensionID: "com.example/crash-e2e",
		ModuleID:    "main",
		BootstrapSpec: runtime.BootstrapSpec{
			InstanceID:     "inst-crash-e2e",
			ExtensionID:    "com.example/crash-e2e",
			ModuleID:       "main",
			Entry:          entry,
			HostAPIVersion: "1",
			SessionToken:   "token-crash-e2e",
			ResourceLimits: runtime.DefaultResourceLimits(),
		},
		ProcessBoundary:  runtime.DefaultProcessBoundary(),
		DefinitionHash:   "sha256:crash-e2e",
		HostAPIVersion:   "1",
		NodePath:         nodePath,
		PluginHostPath:   pluginHostPath,
		WorkingDirectory: workDir,
		AllowedContributions: []AllowedContribution{
			{ContributionID: "crash_tool", EntryType: "tool", EntryName: "crash_tool"},
		},
	})
	if err != nil {
		t.Fatalf("create host with real artifacts: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = host.Stop(stopCtx, "test cleanup")
		_ = host.cleanupProcess()
	}()

	if host.State() != HostStateCreated {
		t.Fatalf("expected created before start, got %s", host.State())
	}
	startResult := host.Start(ctx)
	if !startResult.Success {
		t.Fatalf("start with real node/plugin-host failed: reason=%s err=%v steps=%+v", startResult.Reason, startResult.Err, startResult.Steps)
	}
	if host.State() != HostStateReady {
		t.Fatalf("expected ready after start, got %s", host.State())
	}
	if host.Session() == nil || !host.Session().Ready {
		t.Fatal("expected ready runtime session after start")
	}

	firstCtx, firstCancel := context.WithTimeout(ctx, 20*time.Second)
	defer firstCancel()
	firstStart := time.Now()
	if _, invokeErr := host.Invoke(firstCtx, "crash_tool", map[string]string{}); invokeErr == nil {
		t.Fatal("expected first invoke to fail when the real plugin process dies")
	}
	if elapsed := time.Since(firstStart); elapsed > 15*time.Second {
		t.Fatalf("first invoke hung for %s after plugin crash", elapsed)
	}

	crashDeadline := time.Now().Add(15 * time.Second)
	for host.State() != HostStateCrashed {
		if time.Now().After(crashDeadline) {
			t.Fatalf("host never reached crashed state: state=%s lastError=%s crashCount=%d", host.State(), host.LastError(), host.CrashCount())
		}
		time.Sleep(25 * time.Millisecond)
	}
	if host.CrashCount() != 1 {
		t.Fatalf("expected crash count 1, got %d", host.CrashCount())
	}
	if lastErr := host.LastError(); !strings.Contains(lastErr, "exited unexpectedly") {
		t.Fatalf("expected unexpected-exit crash reason, got %q", lastErr)
	}

	secondCtx, secondCancel := context.WithTimeout(ctx, 10*time.Second)
	defer secondCancel()
	secondStart := time.Now()
	if _, invokeErr := host.Invoke(secondCtx, "crash_tool", map[string]string{}); invokeErr == nil {
		t.Fatal("expected second invoke on crashed host to fail")
	} else if !strings.Contains(invokeErr.Error(), "not ready") {
		t.Fatalf("expected not-ready failure for second invoke, got %v", invokeErr)
	}
	if elapsed := time.Since(secondStart); elapsed > 5*time.Second {
		t.Fatalf("second invoke on crashed host took %s", elapsed)
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	if stopErr := host.Stop(stopCtx, "after crash"); stopErr != nil {
		t.Fatalf("stop on crashed host should converge without error, got %v", stopErr)
	}
	if host.State() != HostStateCrashed {
		t.Fatalf("expected crashed state preserved after stop, got %s", host.State())
	}
	if cleanupErr := host.cleanupProcess(); cleanupErr != nil {
		t.Fatalf("cleanup after crash: %v", cleanupErr)
	}
	if pid := host.PID(); pid != 0 {
		t.Fatalf("expected pid cleared after cleanup, got %d", pid)
	}
}
