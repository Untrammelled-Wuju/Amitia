package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
)

const rsiPluginCandidateTestManifest = `{
  "schemaVersion": 1,
  "plugin": {
    "id": "com.example/rsi-plugin-test",
    "name": {"default": "RSI plugin test"},
    "description": {"default": "RSI candidate tx test"},
    "version": "1.0.0",
    "publisher": {"id": "com.example", "displayName": "Example", "trustLevel": "verified"},
    "metadata": {
      "rsiEvaluation": {
        "capabilities": ["text.wordcount"],
        "contract": {
          "capability": "text.wordcount",
          "cases": [
            {"name": "count", "kind": "functional", "input": {"text": "a b"}, "wantOutput": {"words": 2}},
            {"name": "deny-fs", "kind": "negative_permission", "input": {"text": "a", "readFile": true}, "requirePermission": "fs.read"}
          ]
        }
      }
    }
  },
  "compatibility": {"minHostVersion": "1.0.0", "platforms": ["darwin"]},
  "modules": [{"id": "main", "name": {"default": "Main"}, "runtime": {"adapter": "amitia.javascript", "entry": "index.js"}, "contributions": [{"id": "text.wordcount", "kind": "tool", "adapter": "tool", "contractVersion": 1, "name": {"default": "Wordcount"}, "spec": {"toolId": "text.wordcount", "handlerName": "wordcount_handler", "inputSchema": {"type": "object"}}}]}],
  "integrity": {"algorithm": "sha256", "contentTreeHash": "test"}
}`

const rsiPluginCandidateTestEntry = `exports.activate = async (ctx) => {};`

type rsiPluginTestHostRuntime struct {
	spec        runtime_supervisor.InstanceSpec
	mu          sync.Mutex
	invocations []runtime_supervisor.InvocationRequest
}

func (h *rsiPluginTestHostRuntime) Start(context.Context) error { return nil }

func (h *rsiPluginTestHostRuntime) Invoke(_ context.Context, request runtime_supervisor.InvocationRequest) runtime_supervisor.InvocationResult {
	h.mu.Lock()
	h.invocations = append(h.invocations, request)
	h.mu.Unlock()
	var input struct {
		Text     string `json:"text"`
		ReadFile bool   `json:"readFile"`
	}
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return runtime_supervisor.InvocationResult{InvocationID: request.InvocationID, Status: "error", Error: err}
	}
	if input.ReadFile {
		return runtime_supervisor.InvocationResult{InvocationID: request.InvocationID, Status: "error", Error: errors.New("Error: Forbidden module in extension sandbox: fs")}
	}
	words := len(strings.Fields(input.Text))
	output, _ := json.Marshal(map[string]any{"words": words})
	return runtime_supervisor.InvocationResult{InvocationID: request.InvocationID, Status: "success", Output: output}
}

func (h *rsiPluginTestHostRuntime) Health(context.Context) runtime_supervisor.HealthReport {
	return runtime_supervisor.HealthReport{Status: runtime_supervisor.HealthHealthy}
}

func (h *rsiPluginTestHostRuntime) Stop(context.Context, runtime_supervisor.StopReason) error {
	return nil
}

func (h *rsiPluginTestHostRuntime) invocationCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.invocations)
}

type rsiPluginTestFactory struct {
	startErr error
	hosts    []*rsiPluginTestHostRuntime
}

func (f *rsiPluginTestFactory) Type() domain.RuntimeType { return domain.RuntimeTypeJavaScript }

func (f *rsiPluginTestFactory) Validate(runtime_supervisor.InstanceSpec) error { return nil }

func (f *rsiPluginTestFactory) Create(_ context.Context, spec runtime_supervisor.InstanceSpec) (runtime_supervisor.ManagedRuntime, error) {
	if f.startErr != nil {
		return nil, f.startErr
	}
	host := &rsiPluginTestHostRuntime{spec: spec}
	f.hosts = append(f.hosts, host)
	return host, nil
}

func newRSIPluginCandidateTestKernel(t *testing.T) (*extensionkernel.Container, *rsiPluginTestFactory, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel.db"))
	if err != nil {
		t.Fatalf("open kernel db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := sqlite.Migrate(ctx, db); err != nil {
		t.Fatalf("migrate kernel db: %v", err)
	}
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	factory := &rsiPluginTestFactory{}
	if err := supervisor.RegisterFactory(factory); err != nil {
		t.Fatalf("register test factory: %v", err)
	}
	candNS := extensionkernel.NewCandidateNamespace()
	genMgr := update.NewGenerationManager()
	container := &extensionkernel.Container{
		ToolRegistry:           capability.NewToolRegistry(),
		CapabilityProviders:    capability.NewProviderRegistry(),
		ContributionRepository: sqlite.NewContributionRepository(db),
		InstallationRepository: sqlite.NewInstallationRepository(db),
		RuntimeSupervisor:      supervisor,
		DevModeRegistry:        dev_mode.NewWorkspaceRegistry(),
		UpdateGenerationMgr:    genMgr,
		CandidateNS:            candNS,
	}
	container.DevModePipeline = dev_mode.NewRebuildPipeline(nil).WithRegistry(container.DevModeRegistry)
	installer := extensionkernel.NewTypedContributionInstaller(container)
	installer.SetCandidateNamespace(candNS)
	container.ContributionInstaller = installer
	container.CandidateMgr = extensionkernel.NewCandidateContributionManager(installer, genMgr, supervisor, nil, candNS)
	return container, factory, db
}

func rsiPluginCandidateTestCases() []acquisition.CandidateContractCase {
	return []acquisition.CandidateContractCase{
		{Name: "count", Kind: acquisition.HarnessFunctional, Input: []byte(`{"text":"hello amitia"}`), WantOutput: []byte(`{"words":2}`)},
		{Name: "deny-fs", Kind: acquisition.HarnessNegativePermission, RequirePermission: "fs.read", Input: []byte(`{"text":"hello","readFile":true}`)},
	}
}

func seedPluginCandidateInstallation(t *testing.T, container *extensionkernel.Container, extID string) {
	t.Helper()
	installation := domain.ExtensionInstallation{
		InstallationID:   "inst-" + extID,
		ExtensionID:      domain.ExtensionID(extID),
		InstalledVersion: domain.SemanticVersion{Major: 1, Minor: 0, Patch: 0},
		Generation:       1,
		EnablementState:  domain.EnablementEnabled,
		InstalledAt:      time.Now().UTC(),
	}
	if err := container.InstallationRepository.PutInstallation(context.Background(), installation); err != nil {
		t.Fatalf("seed plugin installation %s: %v", extID, err)
	}
}

func TestRSIPluginCandidateStartupFailureLeavesNoHealthyInstance(t *testing.T) {
	container, factory, _ := newRSIPluginCandidateTestKernel(t)
	sentinel := errors.New("injected host startup failure")
	factory.startErr = sentinel

	handle, err := startRSIPluginCandidate(context.Background(), container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-start-failure",
		ExtensionID: "com.example/rsi-plugin-test",
		Capability:  capability.ParseCapabilityID("text.wordcount"),
		Manifest:    []byte(rsiPluginCandidateTestManifest),
		EntryRef:    "index.js",
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	})
	if err == nil {
		t.Fatal("injected startup failure was swallowed")
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("original startup cause lost: %v", err)
	}
	if handle != nil {
		t.Fatalf("failed transaction returned a handle: %+v", handle)
	}
	if record, ok := container.CandidateMgr.GetCandidate(""); ok && record != nil {
		t.Fatalf("unexpected candidate record: %+v", record)
	}
	for _, inst := range container.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID("text.wordcount")) {
		t.Fatalf("registry must stay clean after startup failure, got instance %+v", inst)
	}
	if defs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID("text.wordcount")); len(defs) != 0 {
		t.Fatalf("registry must stay clean after startup failure, got definitions %+v", defs)
	}
	if ws, getErr := container.DevModeRegistry.Get(dev_mode.WorkspaceID("ws-start-failure")); getErr == nil && ws != nil {
		t.Fatalf("failed transaction left dev workspace behind: %+v", ws)
	}
}

func TestRSIPluginCandidateVerifiedHostExecutesAndBinds(t *testing.T) {
	ctx := context.Background()
	container, factory, _ := newRSIPluginCandidateTestKernel(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_plugin_tx.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")

	cand := interaction.EvolutionCandidate{
		ID:              "cand-evolution-entry",
		GoalID:          "goal-plugin-tx",
		TargetKind:      interaction.EvolutionTargetKindPlugin,
		TargetID:        "text.wordcount",
		TargetRevision:  "1.0.0",
		ArtifactDigest:  "sha256:artifact",
		ContractVersion: "plugin-v1",
		EntryPoint:      "index.js",
		SnapshotHash:    "sha256:snapshot",
		State:           interaction.EvolutionPromoted,
		Revision:        1,
	}
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-verified-host",
		ExtensionID: "com.example/rsi-plugin-test",
		Capability:  capability.ParseCapabilityID("text.wordcount"),
		Manifest:    []byte(rsiPluginCandidateTestManifest),
		EntryRef:    "index.js",
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start plugin candidate: %v", err)
	}
	defer func() { _ = handle.Discard(context.Background()) }()
	orch.storePluginCandidate(cand.ID, handle)

	receipt, err := handle.Verify(ctx, rsiPluginCandidateTestCases())
	if err != nil {
		t.Fatalf("verify candidate contract: %v", err)
	}
	if !receipt.PromotionEligible() || receipt.InstanceID != handle.RuntimeInstanceID() {
		t.Fatalf("receipt not bound to host instance: %+v handle=%s", receipt, handle.RuntimeInstanceID())
	}
	host := factory.hosts[len(factory.hosts)-1]
	if host.invocationCount() == 0 {
		t.Fatal("verification did not execute the started host")
	}

	var rec RSICycleRecord
	if err := orch.applyPromotedBindingLocked(ctx, cand, cand.TargetID, &rec); err != nil {
		t.Fatalf("apply promoted binding: %v", err)
	}
	binding, ok := orch.pluginActiveBindings[cand.TargetID]
	if !ok {
		t.Fatal("promoted plugin binding missing")
	}
	if binding.RuntimeInstanceID != handle.RuntimeInstanceID() || binding.RuntimeInstanceID == cand.ID {
		t.Fatalf("binding must use host runtime identity, got candidate=%s runtime=%s host=%s", binding.CandidateID, binding.RuntimeInstanceID, handle.RuntimeInstanceID())
	}
	instances := container.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(cand.TargetID))
	if len(instances) != 1 {
		t.Fatalf("expected exactly one promoted provider instance, got %+v", instances)
	}
	if string(instances[0].RuntimeInstanceID) != handle.RuntimeInstanceID() {
		t.Fatalf("provider runtime instance id=%q want host instance %q", instances[0].RuntimeInstanceID, handle.RuntimeInstanceID())
	}
	if instances[0].RuntimeID != "" {
		t.Fatalf("core placement promoted instance must not carry a device runtime id: %q", instances[0].RuntimeID)
	}
	defs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(cand.TargetID))
	if len(defs) != 1 || defs[0].Runtime.RuntimeID != handle.RuntimeInstanceID() {
		t.Fatalf("promoted provider runtime binding must point at the real supervisor instance: %+v", defs)
	}
	if instances[0].Health != capability.HealthReady || instances[0].Availability != capability.ProviderAvailabilityAvailable {
		t.Fatalf("promoted provider health is not authoritative: %+v", instances[0])
	}

	invoke := container.RuntimeSupervisor.Invoke(ctx, runtime_supervisor.InvocationRequest{
		InstanceID:   handle.RuntimeInstanceID(),
		InvocationID: "post-promote",
		Operation:    "wordcount_handler",
		Input:        []byte(`{"text":"one two three"}`),
	})
	if invoke.Error != nil || invoke.Status != "success" {
		t.Fatalf("post-promotion tool call failed: %+v", invoke)
	}
	if strings.TrimSpace(string(invoke.Output)) != `{"words":3}` {
		t.Fatalf("post-promotion tool call returned unexpected output: %s", invoke.Output)
	}
	if host.invocationCount() < 3 {
		t.Fatalf("expected verification and post-promotion calls on the same host, got %d invocations", host.invocationCount())
	}
}

func TestRSIPluginCandidateRejectedApprovalIsDiscarded(t *testing.T) {
	ctx := context.Background()
	container, _, _ := newRSIPluginCandidateTestKernel(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_plugin_reject.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)

	candidateID := "cand-rejected-plugin"
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-rejected-approval",
		ExtensionID: "com.example/rsi-plugin-test",
		Capability:  capability.ParseCapabilityID("text.wordcount"),
		Manifest:    []byte(rsiPluginCandidateTestManifest),
		EntryRef:    "index.js",
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start plugin candidate: %v", err)
	}
	orch.storePluginCandidate(candidateID, handle)

	payload, err := json.Marshal(RSIPendingPromotion{CycleRecord: RSICycleRecord{CandidateID: candidateID}})
	if err != nil {
		t.Fatalf("marshal pending promotion: %v", err)
	}
	if err := orch.discardPluginCandidateForRejectedApproval(ctx, RSIApprovalRecord{Action: "evolution.promote", PromotionJSON: string(payload)}); err != nil {
		t.Fatalf("discard rejected plugin candidate: %v", err)
	}
	if _, ok := orch.peekPluginCandidate(candidateID); ok {
		t.Fatal("rejected plugin candidate session still tracked")
	}
	if _, ok := container.CandidateMgr.GetCandidate(handle.CandidateID()); ok {
		t.Fatal("rejected plugin candidate record still present in candidate manager")
	}
	snapshot, instErr := container.RuntimeSupervisor.GetInstance(ctx, handle.RuntimeInstanceID())
	if instErr == nil && snapshot.Desired == runtime_supervisor.DesiredRunning && snapshot.Actual == runtime_supervisor.ActualReady {
		t.Fatalf("rejected plugin candidate runtime instance still running: %+v", snapshot)
	}
}

func TestRSIPluginEvolutionEntryUsesSameCandidateTransaction(t *testing.T) {
	ctx := context.Background()
	container, factory, _ := newRSIPluginCandidateTestKernel(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_plugin_evolution.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")
	if err := orch.WireProductionEvaluatorWithDeps(nil, ""); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	if err := orch.TrustedCases().SetPluginCases("text.wordcount", rsiPluginCandidateTestCases()); err != nil {
		t.Fatalf("set trusted plugin cases: %v", err)
	}

	rec, err := orch.RunEvolutionCycle(ctx, RSIEvolutionCycleRequest{
		SpaceID:        "space-plugin-tx",
		TargetKind:     interaction.EvolutionTargetKindPlugin,
		TargetID:       "text.wordcount",
		Objective:      "promote verified plugin candidate",
		SourceRevision: "1.0.0",
		Source:         "direct_user",
		Explicit:       true,
		ApproverID:     "owner-1",
		Payload: map[string]string{
			"kind":         "plugin",
			"manifestJson": rsiPluginCandidateTestManifest,
			"entryCode":    rsiPluginCandidateTestEntry,
		},
	})
	if err != nil {
		t.Fatalf("run plugin evolution cycle: %v", err)
	}
	if !rec.WaitingApproval || rec.ApprovalID == "" {
		t.Fatalf("expected plugin evolution to wait for approval, got %+v", rec)
	}
	approved, err := orch.ResolveApproval(ctx, rec.ApprovalID, rec.SpaceID, "device-owner-1", string(promotioncore.PrincipalOperator), "sess-owner-1", true)
	if err != nil {
		t.Fatalf("resolve plugin promotion approval: %v", err)
	}
	final, _, err := orch.executeApprovedPromotion(ctx, approved)
	if err != nil {
		t.Fatalf("execute approved plugin promotion: %v", err)
	}
	if !final.Promoted {
		t.Fatalf("expected promoted plugin cycle, got %+v", final)
	}

	binding, ok := orch.pluginActiveBindings["text.wordcount"]
	if !ok || binding.RuntimeInstanceID == "" {
		t.Fatalf("promoted plugin binding missing host runtime identity: %+v", binding)
	}
	if binding.RuntimeInstanceID == final.CandidateID || binding.RuntimeCandidateID == final.CandidateID {
		t.Fatalf("plugin evolution must not use the evolution candidate id as runtime identity: %+v candidate=%s", binding, final.CandidateID)
	}
	instances := container.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID("text.wordcount"))
	if len(instances) != 1 || string(instances[0].RuntimeInstanceID) != binding.RuntimeInstanceID {
		t.Fatalf("promoted plugin provider instances=%+v binding=%+v", instances, binding)
	}
	defs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID("text.wordcount"))
	if len(defs) != 1 || defs[0].Runtime.RuntimeID != binding.RuntimeInstanceID {
		t.Fatalf("promoted plugin provider runtime binding=%+v binding=%+v", defs, binding)
	}
	if len(factory.hosts) == 0 || factory.hosts[len(factory.hosts)-1].invocationCount() == 0 {
		t.Fatal("plugin evolution did not execute the started candidate host")
	}
}

const rsiPluginMultiModuleManifest = `{
  "schemaVersion": 1,
  "plugin": {
    "id": "com.example/rsi-multimodule-test",
    "name": {"default": "RSI multimodule test"},
    "description": {"default": "RSI multimodule candidate tx test"},
    "version": "1.0.0",
    "publisher": {"id": "com.example", "displayName": "Example", "trustLevel": "verified"},
    "metadata": {
      "rsiEvaluation": {
        "capabilities": ["text.wordcount"],
        "contract": {
          "capability": "text.wordcount",
          "cases": [
            {"name": "count", "kind": "functional", "input": {"text": "a b"}, "wantOutput": {"words": 2}}
          ]
        }
      }
    }
  },
  "compatibility": {"minHostVersion": "1.0.0", "platforms": ["darwin"]},
  "modules": [
    {"id": "main", "name": {"default": "Main"}, "runtime": {"adapter": "amitia.javascript", "entry": "index.js"}, "contributions": [{"id": "text.wordcount", "kind": "tool", "adapter": "tool", "contractVersion": 1, "name": {"default": "Wordcount"}, "spec": {"toolId": "text.wordcount", "handlerName": "wordcount_handler", "inputSchema": {"type": "object"}}}]},
    {"id": "extra", "name": {"default": "Extra"}, "runtime": {"adapter": "amitia.javascript", "entry": "index.js"}, "contributions": [{"id": "text.charcount", "kind": "tool", "adapter": "tool", "contractVersion": 1, "name": {"default": "Charcount"}, "spec": {"toolId": "text.charcount", "handlerName": "charcount_handler", "inputSchema": {"type": "object"}}}]}
  ],
  "integrity": {"algorithm": "sha256", "contentTreeHash": "test"}
}`

func TestRSIPluginCandidateMultiModuleBindsCapabilityInstance(t *testing.T) {
	ctx := context.Background()
	container, factory, _ := newRSIPluginCandidateTestKernel(t)
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-multimodule",
		ExtensionID: "com.example/rsi-multimodule-test",
		Capability:  capability.ParseCapabilityID("text.wordcount"),
		Manifest:    []byte(rsiPluginMultiModuleManifest),
		EntryRef:    "index.js",
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start multimodule candidate: %v", err)
	}
	defer func() { _ = handle.Discard(context.Background()) }()
	receipt, err := handle.Verify(ctx, []acquisition.CandidateContractCase{
		{Name: "count", Kind: acquisition.HarnessFunctional, Input: []byte(`{"text":"hello amitia"}`), WantOutput: []byte(`{"words":2}`)},
	})
	if err != nil {
		t.Fatalf("verify multimodule candidate: %v", err)
	}
	if len(handle.instanceIDs) != 2 || len(factory.hosts) != 2 {
		t.Fatalf("expected two runtime instances, got instances=%d hosts=%d", len(handle.instanceIDs), len(factory.hosts))
	}
	if handle.instanceIDs[0] == handle.instanceIDs[1] {
		t.Fatalf("module instances must be distinct: %#v", handle.instanceIDs)
	}
	if receipt.InstanceID != handle.instanceIDs[0] {
		t.Fatalf("capability receipt instance=%s want module main instance=%s", receipt.InstanceID, handle.instanceIDs[0])
	}
	if handle.RuntimeInstanceID() != receipt.InstanceID {
		t.Fatalf("RuntimeInstanceID=%s must resolve to verified capability instance=%s", handle.RuntimeInstanceID(), receipt.InstanceID)
	}
	snapshot, err := container.RuntimeSupervisor.GetInstance(ctx, handle.RuntimeInstanceID())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Identity.ModuleID != "main" {
		t.Fatalf("bound instance module=%s want main", snapshot.Identity.ModuleID)
	}
}

func TestRSIPluginCandidateDiscardAfterPromotedStopsHost(t *testing.T) {
	ctx := context.Background()
	container, _, _ := newRSIPluginCandidateTestKernel(t)
	seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-discard-promoted",
		ExtensionID: "com.example/rsi-plugin-test",
		Capability:  capability.ParseCapabilityID("text.wordcount"),
		Manifest:    []byte(rsiPluginCandidateTestManifest),
		EntryRef:    "index.js",
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start candidate: %v", err)
	}
	if err := handle.Promote(ctx); err != nil {
		t.Fatalf("promote candidate: %v", err)
	}
	record, ok := container.CandidateMgr.GetCandidate(handle.CandidateID())
	if !ok || record.Status != extensionkernel.CandidateStatusPromoted {
		t.Fatalf("candidate not promoted: %+v ok=%t", record, ok)
	}
	instanceID := handle.RuntimeInstanceID()
	if err := handle.Discard(ctx); err != nil {
		t.Fatalf("discard promoted candidate: %v", err)
	}
	if _, ok := container.CandidateMgr.GetCandidate(handle.CandidateID()); ok {
		t.Fatal("promoted candidate record survived discard")
	}
	snapshot, err := container.RuntimeSupervisor.GetInstance(ctx, instanceID)
	if err == nil && snapshot.Desired == runtime_supervisor.DesiredRunning && snapshot.Actual == runtime_supervisor.ActualReady {
		t.Fatalf("promoted candidate instance still running: %+v", snapshot)
	}
	if _, err := container.DevModeRegistry.Get("ws-discard-promoted"); err == nil {
		t.Fatal("promoted candidate workspace survived discard")
	}
}
