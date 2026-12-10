package kernel_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	"github.com/u-ai/backend/internal/interaction"
)

// TestCandidatePromotedActivationRealNodeHostExecutesThroughProviderRoute 用真实
// node 插件宿主验证：候选晋升后工具贡献被激活（启用 + 扩展 scope 绑定），并且能
// 经 provider runtime 路由调用到真实运行时实例。缺 AMITIA_TEST_NODE_BIN /
// AMITIA_TEST_PLUGIN_HOST_ROOT 时跳过，绝不伪造真机结果。
func TestCandidatePromotedActivationRealNodeHostExecutesThroughProviderRoute(t *testing.T) {
	node := os.Getenv("AMITIA_TEST_NODE_BIN")
	hostRoot := os.Getenv("AMITIA_TEST_PLUGIN_HOST_ROOT")
	if node == "" || hostRoot == "" {
		t.Skip("project node and freshly built plugin host are not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	workspace := t.TempDir()
	manifest := `{"schemaVersion":1,"plugin":{"id":"com.example/rsi-promoted","name":{"default":"RSI promoted"},"description":{"default":"RSI promoted"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example","trustLevel":"verified"}},"compatibility":{"minHostVersion":"1.0.0","platforms":["linux","darwin","windows"]},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"count_lines","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Count lines"},"spec":{"toolId":"count_lines","handlerName":"line_handler","inputSchema":{"type":"object"}}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`
	entry := `exports.activate = async (ctx) => { ctx.handlers.bindTool("line_handler", async (input) => { if (input.fail) throw new Error("real host failure"); return {lines: input.text.split("\n").length}; }); };`
	rsiWorkspace := interaction.NewEvolutionBuildWorkspace()
	candidate, err := interaction.NewEvolutionPluginBuilder(rsiWorkspace).Build(interaction.EvolutionProposal{ID: "real-host-promoted", Kind: interaction.EvolutionTargetKindPlugin, Target: "com.example/rsi-promoted"}, interaction.CandidateSnapshot{Target: "com.example/rsi-promoted", Revision: "1.0.0", Payload: map[string]string{"kind": "plugin", "manifestJson": manifest, "entryCode": entry}})
	if err != nil {
		t.Fatalf("build RSI candidate: %v", err)
	}
	snapshot, err := rsiWorkspace.SnapshotPluginCandidate(candidate)
	if err != nil {
		t.Fatal(err)
	}
	for name, ref := range map[string]string{"manifest.json": candidate.ArtifactRef, "index.js": strings.TrimSuffix(candidate.ArtifactRef, "manifest.json") + candidate.EntryPoint} {
		content, ok := snapshot.Read(ref)
		if !ok {
			t.Fatalf("missing candidate artifact %s", ref)
		}
		if err := os.WriteFile(filepath.Join(workspace, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	registry := dev_mode.NewWorkspaceRegistry()
	if _, err := registry.Register(ctx, dev_mode.RegisterWorkspaceInput{WorkspaceID: "ws-promoted", ExtensionID: "com.example/rsi-promoted", PathReference: workspace, ManifestPath: filepath.Join(workspace, "manifest.json")}); err != nil {
		t.Fatal(err)
	}
	rev, err := dev_mode.NewRebuildPipeline(nil).WithRegistry(registry).BuildCandidate(ctx, "ws-promoted", dev_mode.BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}

	supervisor := runtime_supervisor.NewDefaultSupervisor()
	factory := javascript_main.NewSupervisorFactory(javascript_main.NewRuntimeFactory(), candidateTestNodeResolver{node}, candidateTestHostResolver{hostRoot})
	if err := supervisor.RegisterFactory(factory); err != nil {
		t.Fatal(err)
	}

	scopeStore := scope.NewMemoryScopeStore()
	container := &kernel.Container{
		ToolRegistry: capability.NewToolRegistry(),
		ScopeManager: scope.NewScopeManager(scopeStore, scope.NewScopeEvaluator(scopeStore, nil)),
	}
	installer := kernel.NewTypedContributionInstaller(container)
	namespace := kernel.NewCandidateNamespace()
	installer.SetCandidateNamespace(namespace)
	generations := update.NewGenerationManager()
	manager := kernel.NewCandidateContributionManager(installer, generations, supervisor, nil, namespace)
	runner := kernel.NewProductionCandidateRunner(supervisor, installer, generations, manager, t.TempDir())

	candidateID, err := runner.StartCandidate(ctx, "ws-promoted", rev)
	if err != nil {
		t.Fatalf("start real candidate: %v", err)
	}
	t.Cleanup(func() {
		if err := manager.DiscardCandidate(context.Background(), candidateID); err != nil {
			t.Errorf("discard candidate: %v", err)
		}
	})

	record, ok := manager.GetCandidate(candidateID)
	if !ok || record == nil || len(record.InstanceIDs) == 0 {
		t.Fatalf("real candidate record missing runtime instance: %+v", record)
	}
	runtimeInstanceID := record.InstanceIDs[0]

	if err := installer.ValidateCandidateContributions(ctx, candidateID); err != nil {
		t.Fatalf("validate real candidate contributions: %v", err)
	}

	providerRegistry := capability.NewProviderRegistry()
	if _, _, err := capability.NewPromotedProviderRegistrar(nil, providerRegistry).RegisterPromoted(ctx, capability.PromotedProviderInput{
		TargetID:          "count_lines",
		CandidateID:       candidateID,
		RuntimeInstanceID: runtimeInstanceID,
		EntryPoint:        "index.js",
		Digest:            rev.ArtifactHash,
		ContractVersion:   "plugin-v1",
	}, capability.HealthReady, capability.ProviderAvailabilityAvailable); err != nil {
		t.Fatalf("register promoted provider: %v", err)
	}

	if err := manager.PromoteCandidate(ctx, candidateID); err != nil {
		t.Fatalf("promote real candidate: %v", err)
	}

	def, ok := container.ToolRegistry.GetByModelName(ctx, "Count lines")
	if !ok {
		t.Fatal("promoted real tool missing from model registry")
	}
	if !def.Enabled || def.Internal {
		t.Fatalf("promoted real tool must be enabled: %+v", def)
	}
	decision := container.ScopeManager.Evaluate(ctx, scope.ScopeEvaluationRequest{
		SubjectType: scope.SubjectTool,
		SubjectID:   def.ID,
		ExtensionID: def.ExtensionID,
		ModuleID:    def.ModuleID,
	})
	if !decision.Allowed {
		t.Fatalf("promoted real tool must carry extension scope binding: %+v", decision.Reasons)
	}

	resolved, err := capability.NewResolver(capability.NewProviderCatalogAdapter(providerRegistry)).Resolve(capability.CapabilityResolutionRequest{CapabilityID: "count_lines", AllowCore: true})
	if err != nil || !resolved.HasResult() {
		t.Fatalf("resolve promoted real capability: %+v err=%v", resolved, err)
	}
	route, err := capability.NewProviderRuntimeExecutionResolver(&capability.ProviderRegistryExecutionLookup{Registry: providerRegistry}).ResolveRuntimeExecution(ctx, def, capability.NewToolInvocationContext(capability.ToolInvocationOptions{
		SpaceID:         "core",
		ExecutionTarget: resolved.ExecutionTarget,
	}))
	if err != nil {
		t.Fatalf("resolve promoted real route: %v", err)
	}
	if route.Binding.RuntimeID != runtimeInstanceID || route.Binding.HandlerName != "line_handler" {
		t.Fatalf("route binding must target the real runtime instance: %+v", route.Binding)
	}
	invoke := supervisor.Invoke(ctx, runtime_supervisor.InvocationRequest{
		InstanceID:   route.Binding.RuntimeID,
		InvocationID: "r0309-real-host",
		Operation:    route.Binding.HandlerName,
		Input:        []byte(`{"text":"a\nb\nc"}`),
	})
	if invoke.Error != nil || invoke.Status != "success" || strings.TrimSpace(string(invoke.Output)) != `{"lines":3}` {
		t.Fatalf("promoted real host invocation failed: %+v", invoke)
	}
	failed := supervisor.Invoke(ctx, runtime_supervisor.InvocationRequest{
		InstanceID:   route.Binding.RuntimeID,
		InvocationID: "r0309-real-host-failure",
		Operation:    route.Binding.HandlerName,
		Input:        []byte(`{"text":"a","fail":true}`),
	})
	if failed.Error == nil || !strings.Contains(failed.Error.Error(), "real host failure") {
		t.Fatalf("real host failure text must be preserved, got %+v", failed)
	}
}
