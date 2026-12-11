package javascript_main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/runtime"
)

const crashE2EScenarioInvokeTimeout = 2 * time.Second

func writeCrashE2EScenarioPackage(t *testing.T, dir, entryBody string) string {
	t.Helper()
	pkgDir := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatalf("create scenario package dir: %v", err)
	}
	writeTestFile(t, filepath.Join(pkgDir, "package.json"), `{"name":"crash-e2e-scenario","version":"1.0.0","type":"commonjs"}`)
	entry := filepath.Join(pkgDir, "entry.cjs")
	writeTestFile(t, entry, entryBody)
	return entry
}

func newCrashE2EScenarioHost(t *testing.T, instanceID, extensionID, entry string, toolNames []string, limits runtime.ResourceLimits) *PluginHost {
	t.Helper()
	nodePath, pluginHostPath := resolveCrashE2EArtifacts(t)
	contributions := make([]AllowedContribution, 0, len(toolNames))
	for _, name := range toolNames {
		contributions = append(contributions, AllowedContribution{ContributionID: name, EntryType: "tool", EntryName: name})
	}
	host, err := NewPluginHost(PluginHostConfig{
		InstanceID:  instanceID,
		ExtensionID: extensionID,
		ModuleID:    "main",
		BootstrapSpec: runtime.BootstrapSpec{
			InstanceID:     instanceID,
			ExtensionID:    extensionID,
			ModuleID:       "main",
			Entry:          entry,
			HostAPIVersion: "1",
			SessionToken:   "token-" + instanceID,
			ResourceLimits: limits,
		},
		ProcessBoundary:      runtime.DefaultProcessBoundary(),
		DefinitionHash:       "sha256:" + instanceID,
		HostAPIVersion:       "1",
		NodePath:             nodePath,
		PluginHostPath:       pluginHostPath,
		WorkingDirectory:     filepath.Dir(filepath.Dir(entry)),
		AllowedContributions: contributions,
	})
	if err != nil {
		t.Fatalf("create scenario host: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer stopCancel()
		_ = host.Stop(stopCtx, "test cleanup")
		_ = host.cleanupProcess()
	})
	return host
}

func startCrashE2EReadyHost(t *testing.T, host *PluginHost, ctx context.Context) {
	t.Helper()
	result := host.Start(ctx)
	if !result.Success {
		t.Fatalf("start real subprocess failed: reason=%s err=%v steps=%+v", result.Reason, result.Err, result.Steps)
	}
	if host.State() != HostStateReady {
		t.Fatalf("expected ready after start, got %s", host.State())
	}
	if host.Session() == nil || !host.Session().Ready {
		t.Fatal("expected ready runtime session after start")
	}
}

func TestPluginHostRealSubprocessToolSuccess(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess crash/fallback e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("echo_tool", async function (input) {
    var text = input && typeof input.text === "string" ? input.text : "";
    return { ok: true, echo: text };
  });
}
globalThis.defineExtension({ id: "com.example/crash-e2e-success", name: "crash-e2e-success", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	host := newCrashE2EScenarioHost(t, "inst-crash-e2e-success", "com.example/crash-e2e-success", entry, []string{"echo_tool"}, runtime.DefaultResourceLimits())

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	startCrashE2EReadyHost(t, host, ctx)

	firstResult, err := host.Invoke(ctx, "echo_tool", map[string]string{"text": "hello-amitia"})
	if err != nil {
		t.Fatalf("first invoke should succeed, got %v", err)
	}
	firstMap, ok := firstResult.(map[string]interface{})
	if !ok {
		t.Fatalf("expected object result, got %T (%v)", firstResult, firstResult)
	}
	if firstMap["echo"] != "hello-amitia" {
		t.Fatalf("expected echoed payload, got %#v", firstMap)
	}
	if firstMap["ok"] != true {
		t.Fatalf("expected ok flag, got %#v", firstMap)
	}

	secondResult, err := host.Invoke(ctx, "echo_tool", map[string]string{"text": "second-call"})
	if err != nil {
		t.Fatalf("second invoke should succeed, got %v", err)
	}
	secondMap, ok := secondResult.(map[string]interface{})
	if !ok || secondMap["echo"] != "second-call" {
		t.Fatalf("unexpected second result: %#v", secondResult)
	}

	if host.State() != HostStateReady {
		t.Fatalf("host should stay ready after successful invokes, got %s", host.State())
	}
	if host.CrashCount() != 0 || host.LastError() != "" {
		t.Fatalf("expected zero crashes and empty last error, got count=%d lastError=%q", host.CrashCount(), host.LastError())
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopCancel()
	if stopErr := host.Stop(stopCtx, "after success"); stopErr != nil {
		t.Fatalf("stop after success: %v", stopErr)
	}
	if host.State() != HostStateStopped {
		t.Fatalf("expected stopped, got %s", host.State())
	}
}

func TestPluginHostRealSubprocessToolErrorIsolation(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess crash/fallback e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("fail_tool", async function () {
    throw new Error("boom tool failure");
  });
  ctx.handlers.bindTool("shaped_tool", async function () {
    return { ok: false, error: { message: "shaped failure" } };
  });
  ctx.handlers.bindTool("ok_tool", async function (input) {
    return { ok: true, seen: input && input.text ? input.text : "" };
  });
}
globalThis.defineExtension({ id: "com.example/crash-e2e-error", name: "crash-e2e-error", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	host := newCrashE2EScenarioHost(t, "inst-crash-e2e-error", "com.example/crash-e2e-error", entry, []string{"fail_tool", "shaped_tool", "ok_tool"}, runtime.DefaultResourceLimits())

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	startCrashE2EReadyHost(t, host, ctx)

	_, failErr := host.Invoke(ctx, "fail_tool", map[string]string{})
	if failErr == nil {
		t.Fatal("expected thrown tool handler to fail the invoke")
	}
	if !strings.Contains(failErr.Error(), "invoke error") {
		t.Fatalf("expected invoke error wrapper, got %v", failErr)
	}
	if !strings.Contains(failErr.Error(), "boom tool failure") {
		t.Fatalf("expected original tool failure text, got %v", failErr)
	}
	if host.State() != HostStateReady {
		t.Fatalf("tool failure must not crash host, got state %s lastError=%q", host.State(), host.LastError())
	}
	if host.CrashCount() != 0 {
		t.Fatalf("tool failure must not increment crash count, got %d", host.CrashCount())
	}
	if host.Session() == nil || !host.Session().Ready {
		t.Fatal("session should remain ready after tool failure")
	}

	okResult, err := host.Invoke(ctx, "ok_tool", map[string]string{"text": "still-alive"})
	if err != nil {
		t.Fatalf("invoke after tool failure should succeed, got %v", err)
	}
	okMap, ok := okResult.(map[string]interface{})
	if !ok || okMap["seen"] != "still-alive" {
		t.Fatalf("unexpected post-failure result: %#v", okResult)
	}

	shapedResult, err := host.Invoke(ctx, "shaped_tool", map[string]string{})
	if err != nil {
		t.Fatalf("returned error structure is passed through as a result, got invoke error %v", err)
	}
	shapedMap, ok := shapedResult.(map[string]interface{})
	if !ok {
		t.Fatalf("expected object result for shaped error, got %T (%v)", shapedResult, shapedResult)
	}
	if shapedMap["ok"] != false {
		t.Fatalf("expected ok=false passthrough, got %#v", shapedMap)
	}
	errDetail, ok := shapedMap["error"].(map[string]interface{})
	if !ok || errDetail["message"] != "shaped failure" {
		t.Fatalf("expected nested error detail passthrough, got %#v", shapedMap)
	}
	if host.State() != HostStateReady || host.CrashCount() != 0 {
		t.Fatalf("shaped error passthrough must not affect host, state=%s crashCount=%d", host.State(), host.CrashCount())
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopCancel()
	if stopErr := host.Stop(stopCtx, "after tool errors"); stopErr != nil {
		t.Fatalf("stop after tool errors: %v", stopErr)
	}
	if host.State() != HostStateStopped {
		t.Fatalf("expected stopped, got %s", host.State())
	}
}

func TestPluginHostRealSubprocessStartupCrash(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess crash/fallback e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `process.stderr.write("STARTUP_CRASH_MARKER\n");
process.exit(9);
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	host := newCrashE2EScenarioHost(t, "inst-crash-e2e-startup", "com.example/crash-e2e-startup", entry, nil, runtime.DefaultResourceLimits())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	startStart := time.Now()
	result := host.Start(ctx)
	elapsed := time.Since(startStart)
	if result.Success {
		t.Fatal("expected start to fail when entry exits during activation")
	}
	if result.Err == nil || result.Reason == "" {
		t.Fatalf("expected observable start failure, got err=%v reason=%q steps=%+v", result.Err, result.Reason, result.Steps)
	}
	if !strings.Contains(result.Err.Error(), "process exited") {
		t.Fatalf("expected process-exited failure detail, got %v", result.Err)
	}
	if !strings.Contains(result.Err.Error(), "exit status 9") {
		t.Fatalf("expected exit status 9 in failure detail, got %v", result.Err)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("startup crash hung for %s", elapsed)
	}
	failedStep := false
	for _, step := range result.Steps {
		if step.Name == "initialize_sdk" && step.Status == "failed" {
			failedStep = true
		}
	}
	if !failedStep {
		t.Fatalf("expected failed initialize_sdk bootstrap step, got %+v", result.Steps)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		state := host.State()
		if state == HostStateFailed || state == HostStateCrashed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("startup crash never converged to a terminal state: state=%s lastError=%s", state, host.LastError())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if session := host.Session(); session != nil && session.Ready {
		t.Fatalf("session must not be ready after startup crash: %+v", session)
	}
	if host.PID() != 0 {
		t.Fatalf("expected pid cleared after failed start, got %d", host.PID())
	}
}

func TestPluginHostRealSubprocessInvokeTimeout(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess crash/fallback e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("slow_tool", async function () {
    await new Promise(function () {});
    return { ok: true };
  });
  ctx.handlers.bindTool("fast_tool", async function () {
    return { ok: true, quick: true };
  });
}
globalThis.defineExtension({ id: "com.example/crash-e2e-timeout", name: "crash-e2e-timeout", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	limits := runtime.DefaultResourceLimits()
	limits.SingleCallTimeout = crashE2EScenarioInvokeTimeout.String()
	host := newCrashE2EScenarioHost(t, "inst-crash-e2e-timeout", "com.example/crash-e2e-timeout", entry, []string{"slow_tool", "fast_tool"}, limits)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	startCrashE2EReadyHost(t, host, ctx)

	invokeCtx, invokeCancel := context.WithTimeout(ctx, 15*time.Second)
	defer invokeCancel()
	start := time.Now()
	_, invokeErr := host.Invoke(invokeCtx, "slow_tool", map[string]string{})
	elapsed := time.Since(start)
	if invokeErr == nil {
		t.Fatal("expected invoke to fail when tool handler never returns")
	}
	if !errors.Is(invokeErr, context.DeadlineExceeded) {
		t.Fatalf("expected context deadline exceeded from SingleCallTimeout policy, got %v", invokeErr)
	}
	if elapsed < crashE2EScenarioInvokeTimeout-500*time.Millisecond {
		t.Fatalf("invoke returned before configured single-call timeout: %s", elapsed)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("single-call timeout did not bound invoke: %s", elapsed)
	}
	if host.State() != HostStateReady {
		t.Fatalf("timeout must not crash host, got state %s lastError=%q", host.State(), host.LastError())
	}
	if host.CrashCount() != 0 {
		t.Fatalf("timeout must not increment crash count, got %d", host.CrashCount())
	}
	if host.Session() == nil || !host.Session().Ready {
		t.Fatal("session should remain ready after invoke timeout")
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopCancel()
	stopStart := time.Now()
	if stopErr := host.Stop(stopCtx, "after timeout"); stopErr != nil {
		t.Fatalf("stop after timeout should converge, got %v", stopErr)
	}
	if stopElapsed := time.Since(stopStart); stopElapsed > 6*time.Second {
		t.Fatalf("stop after pending-timeout invoke took %s", stopElapsed)
	}
	if host.State() != HostStateStopped {
		t.Fatalf("expected stopped, got %s", host.State())
	}
	if host.PID() != 0 {
		t.Fatalf("expected pid cleared after stop, got %d", host.PID())
	}
}
