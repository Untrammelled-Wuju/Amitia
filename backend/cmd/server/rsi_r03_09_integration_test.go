package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/interaction"
)

func r0309ScopeManager() *scope.DefaultScopeManager {
	store := scope.NewMemoryScopeStore()
	return scope.NewScopeManager(store, scope.NewScopeEvaluator(store, nil))
}

func promoteR0309MockCandidate(t *testing.T, container *kernel.Container, orch *rsiOrchestrator, targetID string) *rsiPluginCandidateHandle {
	t.Helper()
	ctx := context.Background()
	cand := interaction.EvolutionCandidate{
		ID:              "cand-r0309-" + targetID,
		GoalID:          "goal-r0309",
		TargetKind:      interaction.EvolutionTargetKindPlugin,
		TargetID:        targetID,
		TargetRevision:  "1.0.0",
		ArtifactDigest:  "sha256:artifact",
		ContractVersion: "plugin-v1",
		EntryPoint:      "index.js",
		SnapshotHash:    "sha256:snapshot",
		State:           interaction.EvolutionPromoted,
		Revision:        1,
	}
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: dev_mode.WorkspaceID("ws-r0309-" + targetID),
		ExtensionID: "com.example/rsi-plugin-test",
		Capability:  capability.ParseCapabilityID(targetID),
		Manifest:    []byte(rsiPluginCandidateTestManifest),
		EntryRef:    "index.js",
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start plugin candidate: %v", err)
	}
	orch.storePluginCandidate(cand.ID, handle)
	var rec RSICycleRecord
	if err := orch.applyPromotedBindingLocked(ctx, cand, cand.TargetID, &rec); err != nil {
		_ = handle.Discard(context.Background())
		t.Fatalf("apply promoted binding: %v", err)
	}
	return handle
}

func wireR0309NormalChat(t *testing.T, container *kernel.Container) (*meshOwnedToolRuntime, context.Context, coordination.ExecutionScope, func()) {
	t.Helper()
	p := setupMeshLocalDataPort(t)
	kernelDB := p.services.KernelContainer.DeviceRegistry.Database()
	if _, err := kernelDB.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES(?,'core','trusted','now','now')`, p.ownerID); err != nil {
		t.Fatal(err)
	}
	service := coordination.NewService(kernelDB)
	ctx, chatScope, finish, err := service.Begin(t.Context(), "core", p.ownerID, p.ownerID, "core", "one", "request-r0309")
	if err != nil {
		t.Fatal(err)
	}
	chatScope.RoleRevision = 3
	ctx = coordination.WithScope(ctx, chatScope)
	p.services.DeviceMesh = &devicemesh.Runtime{Coordination: service, LocalDeviceID: p.ownerID, CoreDataPort: p, LocalDeviceDataPort: p}
	p.services.KernelContainer.ToolRegistry = container.ToolRegistry
	p.services.KernelContainer.ToolFacade = kernel.NewToolFacade(container.ToolRegistry, nil)
	p.services.KernelContainer.CapabilityProviders = container.CapabilityProviders
	p.services.KernelContainer.ScopeManager = container.ScopeManager
	return &meshOwnedToolRuntime{services: p.services}, ctx, chatScope, finish
}

func r0309DiscoveryNames(tools []tool.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, item := range tools {
		names = append(names, item.Function.Name)
	}
	return names
}

func TestRSIPromotedPluginToolReachesNormalChatDiscoveryAndRuntime(t *testing.T) {
	ctx := context.Background()
	container, factory, _ := newRSIPluginCandidateTestKernel(t)
	container.ScopeManager = r0309ScopeManager()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "r0309.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")

	handle := promoteR0309MockCandidate(t, container, orch, "text.wordcount")
	defer func() { _ = handle.Discard(context.Background()) }()

	def, ok := container.ToolRegistry.GetByModelName(ctx, "Wordcount")
	if !ok {
		t.Fatal("promoted plugin tool missing from model registry")
	}
	if !def.Enabled || def.Internal {
		t.Fatalf("promoted plugin tool must be enabled for model calls: %+v", def)
	}
	if def.Runtime.HandlerName != "wordcount_handler" {
		t.Fatalf("promoted tool handler=%q want wordcount_handler", def.Runtime.HandlerName)
	}
	decision := container.ScopeManager.Evaluate(ctx, scope.ScopeEvaluationRequest{
		SubjectType: scope.SubjectTool,
		SubjectID:   def.ID,
		ExtensionID: def.ExtensionID,
		ModuleID:    def.ModuleID,
	})
	if !decision.Allowed {
		t.Fatalf("promoted tool must carry an extension scope binding: %+v", decision.Reasons)
	}

	instances := container.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID("text.wordcount"))
	if len(instances) != 1 {
		t.Fatalf("promoted provider instance count=%d", len(instances))
	}
	if instances[0].RuntimeInstanceID != handle.RuntimeInstanceID() {
		t.Fatalf("instance runtime id=%q want host %q", instances[0].RuntimeInstanceID, handle.RuntimeInstanceID())
	}
	if instances[0].RuntimeID != "" {
		t.Fatalf("core placement instance must not claim a device runtime id: %q", instances[0].RuntimeID)
	}
	providerDefs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID("text.wordcount"))
	if len(providerDefs) != 1 || providerDefs[0].Runtime.RuntimeID != handle.RuntimeInstanceID() {
		t.Fatalf("provider runtime binding must point at the real supervisor instance: %+v", providerDefs)
	}
	if providerDefs[0].Runtime.RuntimeType != capability.RuntimeTypePluginService {
		t.Fatalf("provider runtime type=%q", providerDefs[0].Runtime.RuntimeType)
	}

	resolved, err := capability.NewResolver(capability.NewProviderCatalogAdapter(container.CapabilityProviders)).Resolve(capability.CapabilityResolutionRequest{
		CapabilityID: "text.wordcount",
		AllowCore:    true,
		AllowDevice:  false,
	})
	if err != nil || !resolved.HasResult() {
		t.Fatalf("resolve promoted capability: %+v err=%v", resolved, err)
	}
	route, err := capability.NewProviderRuntimeExecutionResolver(&capability.ProviderRegistryExecutionLookup{Registry: container.CapabilityProviders}).ResolveRuntimeExecution(ctx, def, capability.NewToolInvocationContext(capability.ToolInvocationOptions{
		SpaceID:         "core",
		ExecutionTarget: resolved.ExecutionTarget,
	}))
	if err != nil {
		t.Fatalf("resolve promoted runtime route: %v", err)
	}
	if route.Binding.RuntimeID != handle.RuntimeInstanceID() || route.Binding.HandlerName != "wordcount_handler" {
		t.Fatalf("route binding must target the promoted runtime instance: %+v", route.Binding)
	}
	invoke := container.RuntimeSupervisor.Invoke(ctx, runtime_supervisor.InvocationRequest{
		InstanceID:   route.Binding.RuntimeID,
		InvocationID: "r0309-normal-chat",
		Operation:    route.Binding.HandlerName,
		Input:        []byte(`{"text":"one two three"}`),
	})
	if invoke.Error != nil || invoke.Status != "success" || strings.TrimSpace(string(invoke.Output)) != `{"words":3}` {
		t.Fatalf("promoted runtime invocation failed: %+v", invoke)
	}
	host := factory.hosts[len(factory.hosts)-1]
	if host.invocationCount() == 0 {
		t.Fatal("mock host was never invoked")
	}

	runtime, chatCtx, chatScope, finish := wireR0309NormalChat(t, container)
	defer finish()
	tools, err := runtime.Tools(chatCtx, business.Inference{
		Scope:          chatScope,
		ConversationID: "conv-r0309",
		Message:        "用 Wordcount 统计这段文本的词数",
	})
	if err != nil {
		t.Fatalf("normal chat tool discovery: %v", err)
	}
	found := false
	for _, item := range tools {
		if item.Function.Name == "Wordcount" {
			found = true
			if item.Function.Parameters.Type != "object" {
				t.Fatalf("discovered promoted tool must carry its input schema: %+v", item.Function)
			}
		}
	}
	if !found {
		t.Fatalf("normal chat discovery omitted promoted tool; got %v", r0309DiscoveryNames(tools))
	}
}

func TestRSIPromotedPluginToolRejectsScopeMismatchAndMissingProvider(t *testing.T) {
	t.Run("scope mismatch rejects with original reasons", func(t *testing.T) {
		container, _, _ := newRSIPluginCandidateTestKernel(t)
		db := openTestRSIDB(t, filepath.Join(t.TempDir(), "r0309-scope.db"))
		orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
		seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")
		handle := promoteR0309MockCandidate(t, container, orch, "text.wordcount")
		defer func() { _ = handle.Discard(context.Background()) }()

		container.ScopeManager = r0309ScopeManager()
		runtime, chatCtx, chatScope, finish := wireR0309NormalChat(t, container)
		defer finish()
		_, err := runtime.definition(chatCtx, business.Inference{Scope: chatScope, ConversationID: "conv-r0309-scope"}, "Wordcount")
		if err == nil || !strings.Contains(err.Error(), "未通过 scope 授权") {
			t.Fatalf("scope mismatch must reject with explainable error, got %v", err)
		}
		if !strings.Contains(err.Error(), scope.ReasonNoBinding) {
			t.Fatalf("rejection must preserve the scope reason, got %v", err)
		}
		if _, execErr := runtime.Execute(chatCtx, business.Inference{Scope: chatScope, ConversationID: "conv-r0309-scope"}, "call-scope", "Wordcount", json.RawMessage(`{"text":"a"}`)); execErr == nil || !strings.Contains(execErr.Error(), "未通过 scope 授权") {
			t.Fatalf("normal chat execution must surface the scope rejection, got %v", execErr)
		}
	})

	t.Run("missing executable provider rejects and disappears from discovery", func(t *testing.T) {
		container, _, _ := newRSIPluginCandidateTestKernel(t)
		container.ScopeManager = r0309ScopeManager()
		db := openTestRSIDB(t, filepath.Join(t.TempDir(), "r0309-provider.db"))
		orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
		seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")
		handle := promoteR0309MockCandidate(t, container, orch, "text.wordcount")
		defer func() { _ = handle.Discard(context.Background()) }()

		runtime, chatCtx, chatScope, finish := wireR0309NormalChat(t, container)
		defer finish()
		tools, err := runtime.Tools(chatCtx, business.Inference{Scope: chatScope, ConversationID: "conv-r0309-provider", Message: "用 Wordcount 统计词数"})
		if err != nil {
			t.Fatalf("discovery before uninstall: %v", err)
		}
		if !containsR0309Name(r0309DiscoveryNames(tools), "Wordcount") {
			t.Fatalf("promoted tool must be discoverable before uninstall, got %v", r0309DiscoveryNames(tools))
		}

		if err := orch.deregisterPromotedProvider("text.wordcount"); err != nil {
			t.Fatalf("deregister promoted provider: %v", err)
		}
		_, err = runtime.definition(chatCtx, business.Inference{Scope: chatScope, ConversationID: "conv-r0309-provider"}, "Wordcount")
		if err == nil || !strings.Contains(err.Error(), "无已注册且可执行的提供者") {
			t.Fatalf("uninstalled promoted tool must be rejected, got %v", err)
		}
		if _, execErr := runtime.Execute(chatCtx, business.Inference{Scope: chatScope, ConversationID: "conv-r0309-provider"}, "call-provider", "Wordcount", json.RawMessage(`{"text":"a"}`)); execErr == nil || !strings.Contains(execErr.Error(), "无已注册且可执行的提供者") {
			t.Fatalf("normal chat execution must surface the provider rejection, got %v", execErr)
		}
		tools, err = runtime.Tools(chatCtx, business.Inference{Scope: chatScope, ConversationID: "conv-r0309-provider", Message: "用 Wordcount 统计词数"})
		if err != nil {
			t.Fatalf("discovery after uninstall: %v", err)
		}
		if containsR0309Name(r0309DiscoveryNames(tools), "Wordcount") {
			t.Fatalf("uninstalled promoted tool must disappear from normal chat discovery, got %v", r0309DiscoveryNames(tools))
		}
	})
}

func containsR0309Name(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}
