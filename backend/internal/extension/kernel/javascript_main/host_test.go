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

func makeTestHost(t *testing.T) *PluginHost {
	t.Helper()
	tmpDir := t.TempDir()
	nodeBin := filepath.Join(tmpDir, "node")
	pluginEntry := filepath.Join(tmpDir, "plugin-host.js")
	writeTestFile(t, nodeBin, "")
	writeTestFile(t, pluginEntry, "")
	host, err := NewPluginHost(PluginHostConfig{
		InstanceID:  "inst-1",
		ExtensionID: "com.example/weather",
		ModuleID:    "main",
		BootstrapSpec: runtime.BootstrapSpec{
			InstanceID:     "inst-1",
			ExtensionID:    "com.example/weather",
			ModuleID:       "main",
			Entry:          "modules/main/dist/index.js",
			HostAPIVersion: "1",
			SessionToken:   "token-1",
			ResourceLimits: runtime.DefaultResourceLimits(),
		},
		ProcessBoundary:  runtime.DefaultProcessBoundary(),
		DefinitionHash:   "sha256:abc",
		HostAPIVersion:   "1",
		NodePath:         nodeBin,
		PluginHostPath:   pluginEntry,
		WorkingDirectory: tmpDir,
		AllowedContributions: []AllowedContribution{
			{ContributionID: "get_weather", EntryType: "tool", EntryName: "get_weather"},
			{ContributionID: "filter_msg", EntryType: "hook", EntryName: "filter_msg"},
		},
	})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	return host
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write test file %s: %v", path, err)
	}
}

func TestPluginHostStart(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("ping_tool", async function () { return { ok: true }; });
}
globalThis.defineExtension({ id: "com.example/host-start-e2e", name: "host-start-e2e", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	host := newCrashE2EScenarioHost(t, "inst-host-start-e2e", "com.example/host-start-e2e", entry, []string{"ping_tool"}, runtime.DefaultResourceLimits())

	if host.State() != HostStateCreated {
		t.Fatalf("expected created, got %s", host.State())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result := host.Start(ctx)
	if !result.Success {
		t.Fatalf("expected success, got %s: %s", result.Reason, result.Steps)
	}
	if host.State() != HostStateReady {
		t.Fatalf("expected ready, got %s", host.State())
	}
	if host.Session() == nil {
		t.Fatal("expected session")
	}
	if !host.Session().Ready {
		t.Fatal("expected session ready")
	}
	if host.PID() == 0 {
		t.Fatal("expected live subprocess pid while ready")
	}
	if !host.Watchdog().IsRunning() {
		t.Fatal("expected watchdog running while ready")
	}
}

func TestPluginHostStartRejectsMissingSessionToken(t *testing.T) {
	tmpDir := t.TempDir()
	nodeBin := filepath.Join(tmpDir, "node")
	pluginEntry := filepath.Join(tmpDir, "plugin-host.js")
	writeTestFile(t, nodeBin, "")
	writeTestFile(t, pluginEntry, "")
	_, err := NewPluginHost(PluginHostConfig{
		InstanceID:  "inst-1",
		ExtensionID: "com.example",
		ModuleID:    "main",
		BootstrapSpec: runtime.BootstrapSpec{
			InstanceID: "inst-1",
			Entry:      "entry.js",
		},
		DefinitionHash:   "sha256:abc",
		HostAPIVersion:   "1",
		NodePath:         nodeBin,
		PluginHostPath:   pluginEntry,
		WorkingDirectory: tmpDir,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
}

func TestPluginHostNetworkDisabledEnvironment(t *testing.T) {
	t.Setenv("AMITIA_RUNTIME_MODE", "android-proot")

	host := makeTestHost(t)
	host.networkDisabled = true
	host.expectedNonce = "test-nonce"
	host.rpcVersion = "1"
	host.definitionHash = "sha256:abc"

	values := map[string]string{}
	for _, entry := range host.buildProcessEnvironment() {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) == 2 {
			values[parts[0]] = parts[1]
		}
	}
	if values["AMITIA_NETWORK_DISABLED"] != "1" {
		t.Fatalf("expected AMITIA_NETWORK_DISABLED=1, got %q", values["AMITIA_NETWORK_DISABLED"])
	}
	if _, ok := values["NODE_OPTIONS"]; ok {
		t.Fatalf("expected NODE_OPTIONS to be unset, got %q", values["NODE_OPTIONS"])
	}
	if value, ok := values["UV_USE_IO_URING"]; ok {
		t.Fatalf("expected UV_USE_IO_URING to be unset, got %q", value)
	}
}

func TestPluginHostStop(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("ping_tool", async function () { return { ok: true }; });
}
globalThis.defineExtension({ id: "com.example/host-stop-e2e", name: "host-stop-e2e", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	host := newCrashE2EScenarioHost(t, "inst-host-stop-e2e", "com.example/host-stop-e2e", entry, []string{"ping_tool"}, runtime.DefaultResourceLimits())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	startCrashE2EReadyHost(t, host, ctx)

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopCancel()
	if err := host.Stop(stopCtx, "test stop"); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if host.State() != HostStateStopped {
		t.Fatalf("expected stopped, got %s", host.State())
	}
	if host.PID() != 0 {
		t.Fatalf("expected pid cleared after stop, got %d", host.PID())
	}
	if host.Watchdog().IsRunning() {
		t.Fatal("expected watchdog stopped after stop")
	}

	restartStart := time.Now()
	restartResult := host.Start(context.Background())
	if restartResult.Success {
		t.Fatal("expected start after stop to be rejected instead of silently restarting")
	}
	if elapsed := time.Since(restartStart); elapsed > 2*time.Second {
		t.Fatalf("start after stop hung for %s", elapsed)
	}
	if !strings.Contains(restartResult.Reason, "expected created") {
		t.Fatalf("expected created-state guard reason, got %q", restartResult.Reason)
	}
}

func TestPluginHostCannotStopFromCreated(t *testing.T) {
	host := makeTestHost(t)
	err := host.Stop(context.Background(), "test stop")
	if err == nil {
		t.Fatal("expected error stopping from created state")
	}
}

type failingHostInput struct {
	closed int
	err    error
}

func (f *failingHostInput) Write(data []byte) (int, error) { return len(data), nil }
func (f *failingHostInput) Close() error {
	f.closed++
	return f.err
}

func TestPluginHostCleanupPreservesCloseError(t *testing.T) {
	original := errors.New("stdin close failure")
	input := &failingHostInput{err: original}
	host := &PluginHost{stdin: input, done: make(chan struct{})}
	if err := host.cleanupProcess(); !errors.Is(err, original) || input.closed != 1 {
		t.Fatalf("close error lost: closed=%d error=%v", input.closed, err)
	}
}

func TestPluginHostCleanupClosesOpenStdinExactlyOnce(t *testing.T) {
	input := &failingHostInput{}
	host := &PluginHost{stdin: input, done: make(chan struct{})}
	if err := host.cleanupProcess(); err != nil {
		t.Fatalf("cleanup open stdin: %v", err)
	}
	if input.closed != 1 {
		t.Fatalf("expected stdin closed once, got %d", input.closed)
	}
	if err := host.cleanupProcess(); err != nil || input.closed != 1 {
		t.Fatalf("repeated cleanup must be idempotent: closed=%d error=%v", input.closed, err)
	}
}

func TestPluginHostCleanupDoesNotRecloseExitedProcessPipe(t *testing.T) {
	input := &failingHostInput{err: errors.New("already closed")}
	done := make(chan struct{})
	close(done)
	host := &PluginHost{stdin: input, done: done}
	if err := host.cleanupProcess(); err != nil || input.closed != 0 {
		t.Fatalf("exited process pipe was closed again: closed=%d error=%v", input.closed, err)
	}
}

func TestPluginHostMarkCrashed(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `globalThis.defineExtension({ id: "com.example/mark-crashed-e2e", name: "mark-crashed-e2e", activate: function () {} });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	host := newCrashE2EScenarioHost(t, "inst-mark-crashed-e2e", "com.example/mark-crashed-e2e", entry, nil, runtime.DefaultResourceLimits())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	startCrashE2EReadyHost(t, host, ctx)

	host.MarkCrashed("panic in handler")
	if host.State() != HostStateCrashed {
		t.Fatalf("expected crashed, got %s", host.State())
	}
	if host.CrashCount() != 1 {
		t.Fatalf("expected crash count 1, got %d", host.CrashCount())
	}
	if host.LastError() != "panic in handler" {
		t.Fatalf("expected error message, got %s", host.LastError())
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	if err := host.Stop(stopCtx, "after manual crash"); err != nil {
		t.Fatalf("stop on manually crashed host should converge without error, got %v", err)
	}
	if host.State() != HostStateCrashed {
		t.Fatalf("expected crashed state preserved after stop, got %s", host.State())
	}
}

func TestHandlerRegistryBindAllowed(t *testing.T) {
	registry := NewHandlerRegistry([]AllowedContribution{
		{ContributionID: "get_weather", EntryType: "tool", EntryName: "get_weather"},
	})
	err := registry.Bind(HandlerTypeTool, "get_weather", func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return map[string]string{"status": "ok"}, nil
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if !registry.IsBound(HandlerTypeTool, "get_weather") {
		t.Fatal("expected bound")
	}
	if registry.BoundCount() != 1 {
		t.Fatalf("expected bound count 1, got %d", registry.BoundCount())
	}
}

func TestHandlerRegistryRejectsUndeclared(t *testing.T) {
	registry := NewHandlerRegistry([]AllowedContribution{
		{ContributionID: "get_weather", EntryType: "tool", EntryName: "get_weather"},
	})
	err := registry.Bind(HandlerTypeTool, "undeclared_tool", func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return nil, nil
	})
	if err == nil {
		t.Fatal("expected entry_not_declared error")
	}
}

func TestHandlerRegistryRejectsDuplicate(t *testing.T) {
	registry := NewHandlerRegistry([]AllowedContribution{
		{ContributionID: "get_weather", EntryType: "tool", EntryName: "get_weather"},
	})
	registry.Bind(HandlerTypeTool, "get_weather", func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return nil, nil
	})
	err := registry.Bind(HandlerTypeTool, "get_weather", func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return nil, nil
	})
	if err == nil {
		t.Fatal("expected duplicate error")
	}
}

func TestHandlerRegistryVerifyCompleteness(t *testing.T) {
	registry := NewHandlerRegistry([]AllowedContribution{
		{ContributionID: "get_weather", EntryType: "tool", EntryName: "get_weather"},
		{ContributionID: "filter_msg", EntryType: "hook", EntryName: "filter_msg"},
	})
	registry.Bind(HandlerTypeTool, "get_weather", func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return nil, nil
	})
	missing := registry.VerifyCompleteness()
	if len(missing) != 1 {
		t.Fatalf("expected 1 missing, got %d", len(missing))
	}
}

func TestInvocationDispatcherSucceeded(t *testing.T) {
	dispatcher := NewInvocationDispatcher(runtime.DefaultResourceLimits())
	deadline := time.Now().Add(10 * time.Second)
	result := dispatcher.Dispatch(context.Background(), HandlerTypeTool, "test", "input", "inv-1", deadline, func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return map[string]string{"result": "ok"}, nil
	})
	if result.Status != InvocationStatusSucceeded {
		t.Fatalf("expected succeeded, got %s: %s", result.Status, result.Error)
	}
}

func TestInvocationDispatcherFailed(t *testing.T) {
	dispatcher := NewInvocationDispatcher(runtime.DefaultResourceLimits())
	deadline := time.Now().Add(10 * time.Second)
	result := dispatcher.Dispatch(context.Background(), HandlerTypeTool, "test", "input", "inv-1", deadline, func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return nil, errors.New("handler error")
	})
	if result.Status != InvocationStatusFailed {
		t.Fatalf("expected failed, got %s", result.Status)
	}
	if result.Error != "handler error" {
		t.Fatalf("expected error message, got %s", result.Error)
	}
}

func TestInvocationDispatcherCancelled(t *testing.T) {
	dispatcher := NewInvocationDispatcher(runtime.DefaultResourceLimits())
	deadline := time.Now().Add(10 * time.Second)
	done := make(chan struct{})
	go func() {
		result := dispatcher.Dispatch(context.Background(), HandlerTypeTool, "test", "input", "inv-1", deadline, func(input interface{}, ctx InvocationContext) (interface{}, error) {
			select {
			case <-ctx.CancelSignal.Done():
				return nil, errors.New("cancelled")
			case <-time.After(5 * time.Second):
				return nil, nil
			}
		})
		if result.Status != InvocationStatusCancelled {
			t.Errorf("expected cancelled, got %s", result.Status)
		}
		close(done)
	}()
	time.Sleep(100 * time.Millisecond)
	dispatcher.Cancel("inv-1", "user requested")
	<-done
}

func TestInvocationDispatcherTimedOut(t *testing.T) {
	dispatcher := NewInvocationDispatcher(runtime.DefaultResourceLimits())
	deadline := time.Now().Add(200 * time.Millisecond)
	result := dispatcher.Dispatch(context.Background(), HandlerTypeTool, "test", "input", "inv-1", deadline, func(input interface{}, ctx InvocationContext) (interface{}, error) {
		time.Sleep(2 * time.Second)
		return nil, nil
	})
	if result.Status != InvocationStatusTimedOut {
		t.Fatalf("expected timed_out, got %s", result.Status)
	}
}

func TestInvocationDispatcherRejectsAfterShutdown(t *testing.T) {
	dispatcher := NewInvocationDispatcher(runtime.DefaultResourceLimits())
	dispatcher.RejectNewInvocations()
	deadline := time.Now().Add(10 * time.Second)
	result := dispatcher.Dispatch(context.Background(), HandlerTypeTool, "test", "input", "inv-1", deadline, func(input interface{}, ctx InvocationContext) (interface{}, error) {
		return nil, nil
	})
	if result.Status != InvocationStatusFailed {
		t.Fatalf("expected failed, got %s", result.Status)
	}
}

func TestRuntimeFactoryCreate(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("ping_tool", async function () { return { ok: true }; });
}
globalThis.defineExtension({ id: "com.example/factory-create-e2e", name: "factory-create-e2e", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	nodePath, pluginHostPath := resolveCrashE2EArtifacts(t)

	factory := NewRuntimeFactory()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	host, err := factory.Create(ctx, CreateHostRequest{
		ExtensionID:    "com.example/factory-create-e2e",
		ModuleID:       "main",
		Entry:          entry,
		DefinitionHash: "sha256:factory-create-e2e",
		HostAPIVersion: "1",
		SessionToken:   "token-factory-create-e2e",
		AllowedContributions: []AllowedContribution{
			{ContributionID: "ping_tool", EntryType: "tool", EntryName: "ping_tool"},
		},
		ResourceLimits:   runtime.DefaultResourceLimits(),
		NodePath:         nodePath,
		PluginHostPath:   pluginHostPath,
		WorkingDirectory: workDir,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer stopCancel()
		_ = host.Stop(stopCtx, "test cleanup")
		_ = factory.Remove(host.InstanceID())
	})
	if host.State() != HostStateCreated {
		t.Fatalf("expected created, got %s", host.State())
	}
	startResult := host.Start(ctx)
	if !startResult.Success {
		t.Fatalf("expected start success, got %s: %s", startResult.Reason, startResult.Steps)
	}
	if factory.ActiveCount() != 1 {
		t.Fatalf("expected 1 active, got %d", factory.ActiveCount())
	}
	got, err := factory.Get(host.InstanceID())
	if err != nil || got != host {
		t.Fatalf("expected factory to track the started host, got=%p want=%p err=%v", got, host, err)
	}
}

func TestRuntimeFactoryStopAll(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("ping_tool", async function () { return { ok: true }; });
}
globalThis.defineExtension({ id: "com.example/factory-stop-all-e2e", name: "factory-stop-all-e2e", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	nodePath, pluginHostPath := resolveCrashE2EArtifacts(t)

	newRequest := func(extensionID, token string) CreateHostRequest {
		return CreateHostRequest{
			ExtensionID:    extensionID,
			ModuleID:       "main",
			Entry:          entry,
			DefinitionHash: "sha256:" + token,
			HostAPIVersion: "1",
			SessionToken:   token,
			AllowedContributions: []AllowedContribution{
				{ContributionID: "ping_tool", EntryType: "tool", EntryName: "ping_tool"},
			},
			ResourceLimits:   runtime.DefaultResourceLimits(),
			NodePath:         nodePath,
			PluginHostPath:   pluginHostPath,
			WorkingDirectory: workDir,
		}
	}

	factory := NewRuntimeFactory()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	host1, err := factory.Create(ctx, newRequest("com.example/factory-stop-all-e2e-1", "token-stop-all-1"))
	if err != nil {
		t.Fatalf("create host1: %v", err)
	}
	host2, err := factory.Create(ctx, newRequest("com.example/factory-stop-all-e2e-2", "token-stop-all-2"))
	if err != nil {
		t.Fatalf("create host2: %v", err)
	}
	t.Cleanup(func() {
		_ = factory.Remove(host1.InstanceID())
		_ = factory.Remove(host2.InstanceID())
	})

	for i, host := range []*PluginHost{host1, host2} {
		if result := host.Start(ctx); !result.Success {
			t.Fatalf("start host%d failed: reason=%s err=%v steps=%+v", i+1, result.Reason, result.Err, result.Steps)
		}
	}
	if factory.ActiveCount() != 2 {
		t.Fatalf("expected 2 active hosts, got %d", factory.ActiveCount())
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()
	errs := factory.StopAll(stopCtx, "shutdown")
	if len(errs) != 0 {
		t.Fatalf("expected no errors, got %d: %v", len(errs), errs)
	}
	if host1.State() != HostStateStopped {
		t.Fatalf("expected host1 stopped, got %s", host1.State())
	}
	if host2.State() != HostStateStopped {
		t.Fatalf("expected host2 stopped, got %s", host2.State())
	}
	if factory.ActiveCount() != 0 {
		t.Fatalf("expected 0 active after StopAll, got %d", factory.ActiveCount())
	}
}

func TestWatchdogReport(t *testing.T) {
	w := NewWatchdog("inst-1")
	report := w.Report()
	if !report.Healthy {
		t.Fatal("expected healthy by default")
	}
}

func TestHealthReport(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	entryBody := `function activate(ctx) {
  ctx.handlers.bindTool("ping_tool", async function () { return { ok: true }; });
}
globalThis.defineExtension({ id: "com.example/health-e2e", name: "health-e2e", activate: activate });
`
	workDir := t.TempDir()
	entry := writeCrashE2EScenarioPackage(t, workDir, entryBody)
	nodePath, pluginHostPath := resolveCrashE2EArtifacts(t)

	host, err := NewPluginHost(PluginHostConfig{
		InstanceID:  "inst-health-e2e",
		ExtensionID: "com.example/health-e2e",
		ModuleID:    "main",
		BootstrapSpec: runtime.BootstrapSpec{
			InstanceID:     "inst-health-e2e",
			ExtensionID:    "com.example/health-e2e",
			ModuleID:       "main",
			Entry:          entry,
			HostAPIVersion: "1",
			SessionToken:   "token-health-e2e",
			ResourceLimits: runtime.DefaultResourceLimits(),
		},
		ProcessBoundary:  runtime.DefaultProcessBoundary(),
		DefinitionHash:   "sha256:health-e2e",
		HostAPIVersion:   "1",
		NodePath:         nodePath,
		PluginHostPath:   pluginHostPath,
		WorkingDirectory: workDir,
		AllowedContributions: []AllowedContribution{
			{ContributionID: "ping_tool", EntryType: "tool", EntryName: "ping_tool"},
		},
	})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer stopCancel()
		_ = host.Stop(stopCtx, "test cleanup")
		_ = host.cleanupProcess()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	startCrashE2EReadyHost(t, host, ctx)

	report := host.Health()
	if report.InstanceID != "inst-health-e2e" {
		t.Fatalf("expected inst-health-e2e, got %s", report.InstanceID)
	}
	if report.State != HostStateReady {
		t.Fatalf("expected ready, got %s", report.State)
	}
	if report.CrashCount != 0 {
		t.Fatalf("expected zero crash count, got %d", report.CrashCount)
	}
	if !report.Watchdog.Healthy {
		t.Fatalf("expected healthy watchdog, got %+v", report.Watchdog)
	}
	if report.ActiveInvocations != 0 || report.QueuedInvocations != 0 {
		t.Fatalf("expected idle dispatcher, got active=%d queued=%d", report.ActiveInvocations, report.QueuedInvocations)
	}
}

func TestPluginHostStartTimeoutDoesNotHang(t *testing.T) {
	if os.Getenv(crashE2EEnvGate) != "1" {
		t.Skip("javascript_main: real subprocess e2e disabled; set AMITIA_JS_MAIN_CRASH_E2E=1 to run")
	}
	_, pluginHostPath := resolveCrashE2EArtifacts(t)

	workDir := t.TempDir()
	fakeNode := filepath.Join(workDir, "node")
	writeTestFile(t, fakeNode, "#!/bin/sh\nexec sleep 30\n")
	if err := os.Chmod(fakeNode, 0o755); err != nil {
		t.Fatalf("chmod fake node: %v", err)
	}
	entry := filepath.Join(workDir, "entry.cjs")
	writeTestFile(t, entry, `globalThis.defineExtension({ id: "com.example/never-hello-e2e", name: "never-hello-e2e", activate: function () {} });`)

	host, err := NewPluginHost(PluginHostConfig{
		InstanceID:  "inst-start-timeout-e2e",
		ExtensionID: "com.example/never-hello-e2e",
		ModuleID:    "main",
		BootstrapSpec: runtime.BootstrapSpec{
			InstanceID:     "inst-start-timeout-e2e",
			ExtensionID:    "com.example/never-hello-e2e",
			ModuleID:       "main",
			Entry:          entry,
			HostAPIVersion: "1",
			SessionToken:   "token-start-timeout-e2e",
			ResourceLimits: runtime.DefaultResourceLimits(),
		},
		ProcessBoundary:  runtime.DefaultProcessBoundary(),
		DefinitionHash:   "sha256:start-timeout-e2e",
		HostAPIVersion:   "1",
		NodePath:         fakeNode,
		PluginHostPath:   pluginHostPath,
		WorkingDirectory: workDir,
	})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	defer func() {
		_ = host.cleanupProcess()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	result := host.Start(ctx)
	elapsed := time.Since(start)
	if result.Success {
		t.Fatal("expected start to fail when the runtime never sends hello")
	}
	if result.Err == nil || result.Reason == "" {
		t.Fatalf("expected observable start failure, got err=%v reason=%q steps=%+v", result.Err, result.Reason, result.Steps)
	}
	if !strings.Contains(result.Err.Error(), "timeout waiting for runtime.hello") {
		t.Fatalf("expected hello timeout detail, got %v", result.Err)
	}
	if elapsed < 8*time.Second {
		t.Fatalf("start returned before internal hello timeout: %s", elapsed)
	}
	if elapsed > 16*time.Second {
		t.Fatalf("start hung beyond internal hello timeout: %s", elapsed)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		state := host.State()
		if state == HostStateFailed || state == HostStateCrashed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("start timeout never converged to a terminal state: state=%s lastError=%s", state, host.LastError())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if session := host.Session(); session != nil && session.Ready {
		t.Fatalf("session must not be ready after start timeout: %+v", session)
	}
	if host.PID() != 0 {
		t.Fatalf("expected pid cleared after failed start, got %d", host.PID())
	}
}
