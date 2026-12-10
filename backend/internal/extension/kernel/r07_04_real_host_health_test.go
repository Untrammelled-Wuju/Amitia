package kernel

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/providerrouter"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/scriptruntime/nodeenv"
)

type r0704NodeResolver struct{ binary string }

func (r r0704NodeResolver) Resolve(context.Context) (nodeenv.Environment, error) {
	return nodeenv.Environment{NodeBinary: r.binary}, nil
}

type r0704HostResolver struct{ root string }

func (r r0704HostResolver) Resolve(_ context.Context, kind script_host.Kind) (script_host.Artifact, error) {
	return script_host.Artifact{Kind: kind, EntryPath: filepath.Join(r.root, "dist", "index.js"), DistributionRoot: r.root, Source: script_host.SourceExplicit}, nil
}

type r0704InvokerFunc func(context.Context, providerrouter.InvokeRequest) (providerrouter.InvokeResult, error)

func (f r0704InvokerFunc) Invoke(ctx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
	return f(ctx, req)
}

// TestR0704RealPluginHostKillFallsBackThenRecoversAfterProbe 在开发机用真实
// node plugin-host 验证：杀死插件宿主后普通业务回落 Core；宿主重建后必须重新
// 探测通过才恢复服务；Core 全程不被插件故障影响。
func TestR0704RealPluginHostKillFallsBackThenRecoversAfterProbe(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve wd: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", "..", "..", ".."))
	nodeBin := filepath.Join(repoRoot, "AmitiaData", "node", "bin", "node")
	hostRoot := filepath.Join(repoRoot, "AmitiaData", "plugin-host")
	if _, err := os.Stat(nodeBin); err != nil {
		t.Skipf("project node missing at %s: %v", nodeBin, err)
	}
	if _, err := os.Stat(filepath.Join(hostRoot, "dist", "index.js")); err != nil {
		t.Skipf("plugin-host dist missing at %s: %v", hostRoot, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const extensionID = "com.example/r0704host"
	const moduleID = "main"
	workspace := t.TempDir()
	manifest := `{"schemaVersion":1,"plugin":{"id":"com.example/r0704host","name":{"default":"R0704 Host"},"description":{"default":"real host health test"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example","trustLevel":"verified"}},"compatibility":{"minHostVersion":"1.0.0","platforms":["linux","darwin","windows"]},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"echo_op","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Echo"},"spec":{"toolId":"echo_op","handlerName":"echo_handler","inputSchema":{"type":"object"}}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`
	entry := `exports.activate = async (ctx) => { ctx.handlers.bindTool("echo_handler", async (input) => { if (input && input.crash) { process.exit(1); } return {ok: true, provider: "plugin"}; }); };`
	if err := os.WriteFile(filepath.Join(workspace, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "index.js"), []byte(entry), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := dev_mode.NewWorkspaceRegistry()
	if _, err := registry.Register(ctx, dev_mode.RegisterWorkspaceInput{
		WorkspaceID:   "ws-r0704",
		ExtensionID:   extensionID,
		PathReference: workspace,
		ManifestPath:  filepath.Join(workspace, "manifest.json"),
	}); err != nil {
		t.Fatal(err)
	}
	rev, err := dev_mode.NewRebuildPipeline(nil).WithRegistry(registry).BuildCandidate(ctx, "ws-r0704", dev_mode.BuildOptions{})
	if err != nil {
		t.Fatalf("build candidate: %v", err)
	}

	factory := javascript_main.NewRuntimeFactory()
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	if err := supervisor.RegisterFactory(javascript_main.NewSupervisorFactory(
		factory,
		r0704NodeResolver{nodeBin},
		r0704HostResolver{hostRoot},
	)); err != nil {
		t.Fatalf("register js factory: %v", err)
	}

	defID := runtime_supervisor.BuildRuntimeDefinitionID(extensionID, moduleID, domain.RuntimeTypeJavaScript)
	spec := runtime_supervisor.InstanceSpec{
		DefinitionID:   defID,
		ExtensionID:    extensionID,
		ModuleID:       moduleID,
		RuntimeType:    domain.RuntimeTypeJavaScript,
		Generation:     1,
		EntryPoint:     filepath.Join(rev.ArtifactPath, "index.js"),
		DefinitionHash: rev.ArtifactHash,
		Strategy:       runtime_supervisor.StrategySingletonPerModule,
	}
	started := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: defID,
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         spec,
	})
	if started.Error != nil || started.InstanceID == "" {
		t.Fatalf("start real plugin host failed: %+v", started)
	}
	t.Cleanup(func() {
		_ = supervisor.Stop(context.Background(), started.InstanceID, runtime_supervisor.StopReasonDisable)
	})

	providerRegistry := capability.NewProviderRegistry()
	providerDef := capability.CapabilityProviderDefinition{
		ID:           "provider_r0704_host",
		CapabilityID: "service.echo",
		Kind:         capability.ProviderKindExtension,
		Placement:    capability.ProviderPlacementCore,
		ExtensionID:  extensionID,
		ModuleID:     moduleID,
		Runtime: capability.RuntimeBinding{
			RuntimeType: capability.RuntimeTypeJavaScript,
			Metadata:    map[string]any{"extensionId": extensionID, "moduleId": moduleID},
		},
	}
	if err := providerRegistry.RegisterDefinition(providerDef); err != nil {
		t.Fatalf("register provider definition: %v", err)
	}
	if err := providerRegistry.RegisterInstance(capability.CapabilityProviderInstance{
		ID:                "instance_r0704_host",
		ProviderID:        providerDef.ID,
		CapabilityID:      providerDef.CapabilityID,
		Placement:         providerDef.Placement,
		Health:            capability.HealthReady,
		Availability:      capability.ProviderAvailabilityAvailable,
		ExtensionID:       extensionID,
		ModuleID:          moduleID,
		RuntimeInstanceID: started.InstanceID,
	}); err != nil {
		t.Fatalf("register provider instance: %v", err)
	}

	adapters := capability.NewRuntimeAdapterRegistry()
	adapters.Register(capability.RuntimeTypeJavaScript, capability.NewJavaScriptRuntimeAdapter(nil, func(_ context.Context, extID, modID string) capability.HealthStatus {
		if factory == nil {
			return capability.HealthUnknown
		}
		host, err := factory.GetByExtensionModule(extID, modID)
		if err != nil || host == nil {
			return capability.HealthUnhealthy
		}
		if host.State() != javascript_main.HostStateReady {
			return capability.HealthUnhealthy
		}
		return capability.HealthReady
	}))

	routerHealth := newKernelProviderRouterHealth(
		supervisor,
		providerRegistry,
		capability.NewRuntimeAdapterCatalogAdapter(adapters),
		nil,
	)

	currentInstance := started.InstanceID
	currentGeneration := int64(1)
	var pluginCalls, coreCalls int
	invoker := r0704InvokerFunc(func(callCtx context.Context, req providerrouter.InvokeRequest) (providerrouter.InvokeResult, error) {
		if req.ProviderID == "builtin.core/core/service.echo" {
			coreCalls++
			return providerrouter.InvokeResult{
				Output:  json.RawMessage(`{"provider":"core.fallback","ok":true}`),
				Receipt: json.RawMessage(`{"core":true}`),
			}, nil
		}
		pluginCalls++
		result := supervisor.Invoke(callCtx, runtime_supervisor.InvocationRequest{
			InstanceID:   currentInstance,
			InvocationID: req.InvocationID,
			Operation:    "echo_handler",
			Input:        req.Input,
			Generation:   currentGeneration,
		})
		if result.Error != nil {
			return providerrouter.InvokeResult{}, result.Error
		}
		return providerrouter.InvokeResult{Output: result.Output, Receipt: json.RawMessage(`{"ok":true}`)}, nil
	})

	graph := plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		{
			ServiceID:    "service.echo",
			ProviderID:   extensionID + "/" + moduleID + "/service.echo",
			Module:       plugincontract.ModuleRef{PluginID: extensionID, ModuleID: moduleID},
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
	}}
	router, err := providerrouter.NewRouter(providerrouter.RouterConfig{
		Graph:   graph,
		Invoker: invoker,
		Trust: providerrouter.TrustFunc(func(providerID string) plugincontract.TrustLevel {
			if providerID == "builtin.core/core/service.echo" {
				return plugincontract.TrustSystem
			}
			return plugincontract.TrustVerified
		}),
		ReadOnlyOf: func(_ context.Context, serviceID string) bool { return serviceID == "service.echo" },
		HostHealth: routerHealth.Healthy,
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}

	dispatch := func(id string) providerrouter.DispatchResult {
		result, dispatchErr := router.Dispatch(ctx, providerrouter.DispatchRequest{
			ServiceID:      "service.echo",
			ContractHash:   "hash-echo",
			ScopeKey:       "space-r0704",
			InvocationID:   "inv-" + id,
			IdempotencyKey: "idem-" + id,
			Input:          json.RawMessage(`{"q":"hello"}`),
			ReadOnly:       true,
			ApprovalToken:  "approved-override",
		})
		if dispatchErr != nil {
			t.Fatalf("dispatch %s failed: %v", id, dispatchErr)
		}
		return result
	}

	first := dispatch("before-crash")
	if first.ProviderID != extensionID+"/"+moduleID+"/service.echo" {
		t.Fatalf("故障前应由真实插件宿主服务，实际=%s", first.ProviderID)
	}
	if pluginCalls != 1 || coreCalls != 0 {
		t.Fatalf("故障前不得调用 Core：plugin=%d core=%d", pluginCalls, coreCalls)
	}

	// 开发机故障注入：直接杀死真实 node plugin-host 进程。
	crashResult := supervisor.Invoke(ctx, runtime_supervisor.InvocationRequest{
		InstanceID:   currentInstance,
		InvocationID: "inv-crash-inject",
		Operation:    "echo_handler",
		Input:        json.RawMessage(`{"crash":true}`),
		Generation:   1,
	})
	if crashResult.Error == nil {
		t.Logf("crash injection returned no invoke error; host may have exited asynchronously")
	}
	if !waitForProbe(t, ctx, supervisor, defID, false) {
		t.Fatal("杀死真实插件宿主后探针必须判定不健康")
	}

	duringOutage := dispatch("during-outage")
	if duringOutage.ProviderID != "builtin.core/core/service.echo" {
		t.Fatalf("插件宿主被杀死后业务应回落 Core，实际=%s", duringOutage.ProviderID)
	}
	if coreCalls != 1 {
		t.Fatalf("回退期应恰好调用一次 Core，实际=%d", coreCalls)
	}

	// 恢复：以新 generation 重建真实宿主；重建完成不等于可用，必须重新探测通过。
	spec.Generation = 2
	restarted := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{
		DefinitionID: defID,
		Desired:      runtime_supervisor.DesiredRunning,
		Spec:         spec,
	})
	if restarted.Error != nil || restarted.InstanceID == "" {
		t.Fatalf("reconcile recovery failed: %+v", restarted)
	}
	currentInstance = restarted.InstanceID
	currentGeneration = 2
	t.Cleanup(func() {
		_ = supervisor.Stop(context.Background(), restarted.InstanceID, runtime_supervisor.StopReasonDisable)
	})
	if !waitForProbe(t, ctx, supervisor, defID, true) {
		t.Fatal("真实宿主重建后必须经健康探测恢复")
	}

	recovered := dispatch("after-recovery")
	if recovered.ProviderID != extensionID+"/"+moduleID+"/service.echo" {
		t.Fatalf("健康探测通过后应重新启用插件，实际=%s", recovered.ProviderID)
	}
	if pluginCalls != 2 {
		t.Fatalf("恢复后应再次由插件服务：pluginCalls=%d", pluginCalls)
	}
	if coreCalls != 1 {
		t.Fatalf("Core 只应在故障期被调用一次，实际=%d", coreCalls)
	}
}

func waitForProbe(t *testing.T, ctx context.Context, supervisor *runtime_supervisor.DefaultSupervisor, defID runtime_supervisor.DefinitionID, want bool) bool {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if supervisor.Probe(ctx, defID).Healthy == want {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
	return false
}
