package kernel_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

type crashFallbackInvokerFunc func(context.Context, providerrouter.InvokeRequest) (providerrouter.InvokeResult, error)

func (f crashFallbackInvokerFunc) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	return f(ctx, req)
}

func TestP10RealNodePluginCrashReadFallbackToCoreAndWriteNoDoubleExec(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve wd: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", "..", "..", ".."))
	nodeBin := filepath.Join(repoRoot, "AmitiaData", "node", "bin", "node")
	hostRoot := filepath.Join(repoRoot, "AmitiaData", "plugin-host")
	if _, err := os.Stat(nodeBin); err != nil {
		t.Fatalf("project node missing at %s: %v", nodeBin, err)
	}
	if _, err := os.Stat(filepath.Join(hostRoot, "dist", "index.js")); err != nil {
		t.Fatalf("plugin-host dist missing at %s: %v", hostRoot, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	workspace := t.TempDir()
	manifest := `{"schemaVersion":1,"plugin":{"id":"com.example/crashy","name":{"default":"Crashy"},"description":{"default":"Crash test"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example","trustLevel":"verified"}},"compatibility":{"minHostVersion":"1.0.0","platforms":["linux","darwin","windows"]},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"echo_op","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Echo"},"spec":{"toolId":"echo_op","handlerName":"echo_handler","inputSchema":{"type":"object"}}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`
	entry := `exports.activate = async (ctx) => { ctx.handlers.bindTool("echo_handler", async (input) => { if (input.crash) { process.exit(1); } return {ok: true}; }); };`
	if err := os.WriteFile(filepath.Join(workspace, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "index.js"), []byte(entry), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := dev_mode.NewWorkspaceRegistry()
	if _, err := registry.Register(ctx, dev_mode.RegisterWorkspaceInput{
		WorkspaceID:   "ws-crash",
		ExtensionID:   "com.example/crashy",
		PathReference: workspace,
		ManifestPath:  filepath.Join(workspace, "manifest.json"),
	}); err != nil {
		t.Fatal(err)
	}
	rev, err := dev_mode.NewRebuildPipeline(nil).WithRegistry(registry).BuildCandidate(ctx, "ws-crash", dev_mode.BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}

	supervisor := runtime_supervisor.NewDefaultSupervisor()
	if err := supervisor.RegisterFactory(javascript_main.NewSupervisorFactory(
		javascript_main.NewRuntimeFactory(),
		candidateTestNodeResolver{nodeBin},
		candidateTestHostResolver{hostRoot},
	)); err != nil {
		t.Fatal(err)
	}
	spec := runtime_supervisor.InstanceSpec{
		DefinitionID:   "def-com.example/crashy",
		ExtensionID:    "com.example/crashy",
		ModuleID:       "main",
		RuntimeType:    domain.RuntimeTypeJavaScript,
		Generation:     1,
		EntryPoint:     filepath.Join(rev.ArtifactPath, "index.js"),
		DefinitionHash: rev.ArtifactHash,
		Strategy:       runtime_supervisor.StrategySingletonPerModule,
	}
	started := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: spec.DefinitionID,
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         spec,
	})
	if started.Error != nil || started.InstanceID == "" {
		t.Fatalf("start crashy node host failed: %+v", started)
	}
	t.Cleanup(func() {
		_ = supervisor.Stop(context.Background(), started.InstanceID, runtime_supervisor.StopReasonDisable)
	})

	var pluginExecutions atomic.Int32
	var coreExecutions atomic.Int32
	invoker := crashFallbackInvokerFunc(func(callCtx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
		if req.ProviderID == "plugin.crashy" {
			pluginExecutions.Add(1)
			invRes := supervisor.Invoke(callCtx, runtime_supervisor.InvocationRequest{
				InstanceID:   started.InstanceID,
				InvocationID: req.InvocationID,
				Operation:    "echo_handler",
				Input:        req.Input,
				Generation:   1,
			})
			if invRes.Error != nil {
				return providerrouter.InvokeResult{}, invRes.Error
			}
			return providerrouter.InvokeResult{Output: invRes.Output}, nil
		}
		coreExecutions.Add(1)
		return providerrouter.InvokeResult{
			Output:  json.RawMessage(`{"provider":"core.fallback","ok":true}`),
			Receipt: json.RawMessage(`{"core":true}`),
		}, nil
	})

	graph := plugincontract.ServiceGraphRequest{
		Providers: []plugincontract.ServiceDescriptor{
			{
				ServiceID:    "service.echo",
				ProviderID:   "plugin.crashy",
				Module:       plugincontract.ModuleRef{PluginID: "com.example/crashy", ModuleID: "main"},
				Version:      "1.0.0",
				ContractHash: "hash-echo",
				Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
				Placement:    plugincontract.ServicePlacementHybrid,
				Priority:     90,
			},
			{
				ServiceID:    "service.echo",
				ProviderID:   "builtin.core/core/service.echo",
				Module:       plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID},
				Version:      "1.0.0",
				ContractHash: "hash-echo",
				Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
				Placement:    plugincontract.ServicePlacementCore,
				Priority:     10,
			},
		},
	}

	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:   graph,
		Invoker: invoker,
		Trust: providerrouter.TrustFunc(func(providerID string) plugincontract.TrustLevel {
			if providerID == "builtin.core/core/service.echo" {
				return plugincontract.TrustSystem
			}
			return plugincontract.TrustVerified
		}),
		// 只读声明必须由可信装配注入：service.echo 在该用例中按只读语义验证回退。
		ReadOnlyOf: func(_ context.Context, serviceID string) bool {
			return serviceID == "service.echo"
		},
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	readRes, readErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "service.echo",
		ContractHash:   "hash-echo",
		ScopeKey:       "space-test",
		InvocationID:   "inv-read-crash",
		IdempotencyKey: "idem-read-crash",
		Input:          json.RawMessage(`{"crash":true}`),
		ReadOnly:       true,
		ApprovalToken:  "approved-override",
	})
	if readErr != nil || !readRes.Fallback || readRes.ProviderID != "builtin.core/core/service.echo" {
		t.Fatalf("expected read fallback to core on real plugin crash, got res=%+v err=%v", readRes, readErr)
	}
	if pluginExecutions.Load() != 1 || coreExecutions.Load() != 1 {
		t.Fatalf("expected exactly 1 plugin attempt and 1 core fallback on read, got plugin=%d core=%d", pluginExecutions.Load(), coreExecutions.Load())
	}

	restarted := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: spec.DefinitionID,
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         spec,
	})
	if restarted.Error != nil {
		t.Fatalf("restart plugin host before write test failed: %+v", restarted)
	}

	pluginExecutions.Store(0)
	coreExecutions.Store(0)
	writeRes, writeErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
		ServiceID:      "service.echo",
		ContractHash:   "hash-echo",
		ScopeKey:       "space-test",
		InvocationID:   "inv-write-crash",
		IdempotencyKey: "idem-write-crash",
		Input:          json.RawMessage(`{"crash":true}`),
		ReadOnly:       false,
		ApprovalToken:  "approved-override",
	})
	if writeErr == nil {
		t.Fatalf("write call must fail closed when plugin host crashes, got res=%+v", writeRes)
	}
	var dispatchErr *providerrouter.DispatchError
	if !errors.As(writeErr, &dispatchErr) {
		t.Fatalf("expected DispatchError on write crash, got %v", writeErr)
	}
	if pluginExecutions.Load() != 1 || coreExecutions.Load() != 0 {
		t.Fatalf("write crash must execute at most once with zero fallback/retry, got plugin=%d core=%d", pluginExecutions.Load(), coreExecutions.Load())
	}
}
