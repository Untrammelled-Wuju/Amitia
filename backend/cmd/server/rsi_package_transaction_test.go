package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/update"
)

func newPackageTransactionContainer(t *testing.T) *extensionkernel.Container {
	t.Helper()
	nodeBin, hostRoot := resolveClosureNodeAndPluginHost(t)
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	factory := javascript_main.NewSupervisorFactory(
		javascript_main.NewRuntimeFactory(),
		closureNodeResolver{binary: nodeBin},
		closureHostResolver{root: hostRoot},
	)
	if err := supervisor.RegisterFactory(factory); err != nil {
		t.Fatalf("register factory: %v", err)
	}
	devReg := dev_mode.NewWorkspaceRegistry()
	container := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
		RuntimeSupervisor:   supervisor,
		DevModeRegistry:     devReg,
		DevModePipeline:     dev_mode.NewRebuildPipeline(closureNodeResolver{binary: nodeBin}).WithRegistry(devReg),
		UpdateGenerationMgr: update.NewGenerationManager(),
		CandidateNS:         extensionkernel.NewCandidateNamespace(),
	}
	installer := extensionkernel.NewTypedContributionInstaller(container)
	installer.SetCandidateNamespace(container.CandidateNS)
	container.ContributionInstaller = installer
	container.CandidateMgr = extensionkernel.NewCandidateContributionManager(installer, container.UpdateGenerationMgr, supervisor, nil, container.CandidateNS)
	container.ReleaseRegistry = testReleaseRegistry(t)
	return container
}

func packageTransactionManifest(toolID string) string {
	return `{"schemaVersion":1,"plugin":{"id":"com.example/pkgtx","name":{"default":"PkgTx"},"description":{"default":"Package transaction"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Acme","trustLevel":"verified"}},"compatibility":{"minHostVersion":"1.0.0","platforms":["linux","darwin","windows"]},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"` + toolID + `","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"PkgTx"},"spec":{"toolId":"` + toolID + `","handlerName":"pkgtx_handler","inputSchema":{"type":"object"}}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`
}

func packageTransactionEntry(code string) string {
	return `exports.activate = async (ctx) => { ctx.handlers.bindTool("pkgtx_handler", async (input) => { if (input.readFile) { require("fs"); } return {echo: ` + code + `}; }); };`
}

func TestRSIAcquireCapabilityExposesHiddenActiveRollbackAndSignature(t *testing.T) {
	container := newPackageTransactionContainer(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_pkgtx.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireProductionEvaluatorWithDeps(nil, resolveClosureNodeAndPluginHostMust(t)); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	if err := orch.TrustedCases().SetPluginCases("text.pkgtx", []acquisition.CandidateContractCase{
		{Name: "echo", Kind: acquisition.HarnessFunctional, Input: []byte(`{"code":"v1"}`), WantOutput: []byte(`{"echo":"v1"}`)},
		{Name: "deny-fs", Kind: acquisition.HarnessNegativePermission, RequirePermission: "fs.read", Input: []byte(`{"code":"v1","readFile":true}`)},
	}); err != nil {
		t.Fatalf("trusted cases: %v", err)
	}
	ctx := context.Background()

	first, err := orch.AcquireCapability(ctx, RSIAcquireCapabilityRequest{
		Namespace:    "com.example",
		Name:         "pkgtx",
		Version:      "1.0.0",
		Capability:   "text.pkgtx",
		Description:  "package transaction",
		ManifestJSON: packageTransactionManifest("text.pkgtx"),
		EntryCode:    packageTransactionEntry(`"v1"`),
	})
	if err != nil {
		t.Fatalf("first acquire: %v (buildLog=%s)", err, first.BuildLog)
	}
	if first.PackageState != string(acquisition.PackageSnapshotStateActive) || first.PackageDigest == "" || first.PackageSnapshotKey == "" || first.PackageSignatureKey != "test-release" {
		t.Fatalf("first acquire missing package receipt: %+v", first)
	}
	store := container.AcquisitionProvisioner.PackageSnapshots()
	active, ok := store.Active("com.example", "pkgtx")
	if !ok || active.Digest != first.PackageDigest {
		t.Fatalf("active snapshot=%+v ok=%v responseDigest=%q", active, ok, first.PackageDigest)
	}
	if string(active.Files["index.js"]) != packageTransactionEntry(`"v1"`) {
		t.Fatalf("active snapshot must keep the real staged files: %q", active.Files["index.js"])
	}

	status, err := orch.Status(ctx, "space-pkgtx")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	found := false
	for _, view := range status.PackageSnapshots {
		if view.Key != active.Key {
			continue
		}
		found = true
		if view.State != acquisition.PackageSnapshotStateActive || view.SignatureKeyID != "test-release" || view.Digest != active.Digest || view.FileCount == 0 {
			t.Fatalf("status snapshot view=%+v", view)
		}
	}
	if !found {
		t.Fatalf("ordinary status surface is missing the package snapshot: %+v", status.PackageSnapshots)
	}

	// 同包名第二个版本需要释放上一版本保留的 DevMode 工作区（R03-07 残余⑤的
	// 生命周期边界）；这里在测试内显式清理，模拟真实卸载/换版流程。
	for _, workspace := range container.DevModeRegistry.List() {
		if workspace.ExtensionID == dev_mode.ExtensionID("com.example/pkgtx") {
			if err := container.DevModeRegistry.Remove(workspace.WorkspaceID); err != nil {
				t.Fatalf("remove stale dev workspace %s: %v", workspace.WorkspaceID, err)
			}
		}
	}

	if err := orch.TrustedCases().SetPluginCases("text.pkgtx2", []acquisition.CandidateContractCase{
		{Name: "echo", Kind: acquisition.HarnessFunctional, Input: []byte(`{"code":"v2"}`), WantOutput: []byte(`{"echo":"v2"}`)},
		{Name: "deny-fs", Kind: acquisition.HarnessNegativePermission, RequirePermission: "fs.read", Input: []byte(`{"code":"v2","readFile":true}`)},
	}); err != nil {
		t.Fatalf("trusted cases v2: %v", err)
	}
	second, err := orch.AcquireCapability(ctx, RSIAcquireCapabilityRequest{
		Namespace:    "com.example",
		Name:         "pkgtx",
		Version:      "1.0.1",
		Capability:   "text.pkgtx2",
		Description:  "package transaction v2",
		ManifestJSON: packageTransactionManifest("text.pkgtx2"),
		EntryCode:    packageTransactionEntry(`"v2"`),
		ForceRebuild: true,
	})
	if err != nil {
		t.Fatalf("second acquire: %v (buildLog=%s)", err, second.BuildLog)
	}
	if second.PackageState != string(acquisition.PackageSnapshotStateActive) || second.RollbackDigest == "" {
		t.Fatalf("second acquire must expose rollback digest: %+v", second)
	}
	activeAfter, _ := store.Active("com.example", "pkgtx")
	if activeAfter.Digest != second.PackageDigest {
		t.Fatalf("active after second acquire=%+v want digest=%s", activeAfter, second.PackageDigest)
	}
	rollbackPoint, ok := store.RollbackSnapshot("com.example", "pkgtx")
	if !ok || rollbackPoint.Digest != first.PackageDigest {
		t.Fatalf("rollback snapshot=%+v ok=%v", rollbackPoint, ok)
	}

	restored, err := store.Rollback(ctx, "com.example", "pkgtx")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if restored.Digest != first.PackageDigest || string(restored.Files["index.js"]) != packageTransactionEntry(`"v1"`) {
		t.Fatalf("rollback must restore real v1 snapshot content: %+v", restored)
	}
	if current, _ := store.Active("com.example", "pkgtx"); current.Digest != first.PackageDigest {
		t.Fatalf("consumer active after rollback=%+v", current)
	}
}

func TestRSIAcquireCapabilityTamperedPackageKeepsConsumerSelection(t *testing.T) {
	container := newPackageTransactionContainer(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_pkgtx_tamper.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireProductionEvaluatorWithDeps(nil, resolveClosureNodeAndPluginHostMust(t)); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	entry := packageTransactionEntry(`"v1"`)
	if err := orch.TrustedCases().SetPluginCases("text.pkgtx", []acquisition.CandidateContractCase{
		{Name: "echo", Kind: acquisition.HarnessFunctional, Input: []byte(`{"code":"v1"}`), WantOutput: []byte(`{"echo":"v1"}`)},
		{Name: "deny-fs", Kind: acquisition.HarnessNegativePermission, RequirePermission: "fs.read", Input: []byte(`{"code":"v1","readFile":true}`)},
	}); err != nil {
		t.Fatalf("trusted cases: %v", err)
	}
	ctx := context.Background()
	if _, err := orch.AcquireCapability(ctx, RSIAcquireCapabilityRequest{
		Namespace:    "com.example",
		Name:         "pkgtx",
		Version:      "1.0.0",
		Capability:   "text.pkgtx",
		ManifestJSON: packageTransactionManifest("text.pkgtx"),
		EntryCode:    entry,
	}); err != nil {
		t.Fatalf("seed acquire: %v", err)
	}
	store := container.AcquisitionProvisioner.PackageSnapshots()
	before, _ := store.Active("com.example", "pkgtx")

	if _, err := orch.AcquireCapability(ctx, RSIAcquireCapabilityRequest{
		Namespace:    "com.example",
		Name:         "pkgtx",
		Version:      "1.0.0",
		Capability:   "text.pkgtx",
		ManifestJSON: packageTransactionManifest("text.pkgtx"),
		EntryCode:    packageTransactionEntry(`"tampered"`),
		ForceRebuild: true,
	}); err == nil {
		t.Fatal("same version with different entry must be rejected")
	}
	after, _ := store.Active("com.example", "pkgtx")
	if after.Digest != before.Digest || after.Revision != before.Revision {
		t.Fatalf("consumer selection changed after tamper: before=%+v after=%+v", before, after)
	}
	if _, hidden := store.Hidden("com.example", "pkgtx"); hidden {
		t.Fatal("tampered staging must not remain visible")
	}
}

func TestRSICapabilityAbortStageKeepsActiveAndRevokesRelease(t *testing.T) {
	container := newPackageTransactionContainer(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_pkgtx_abort.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	registry := container.ReleaseRegistry
	provisioner := newRSICapabilityProvisioner(orch)
	store := container.AcquisitionProvisioner.PackageSnapshots()
	ctx := context.Background()

	pkg, err := acquisition.NewCandidatePackage("com.example", "pkgtx-abort", "1.0.0", capability.ParseCapabilityID("text.pkgtx"),
		[]byte(`{"name":"pkgtx-abort"}`), map[string][]byte{"index.js": []byte("entry-v1")}, "index.js", nil)
	if err != nil {
		t.Fatalf("package: %v", err)
	}
	pkgDigest, err := pkg.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	sig, err := acquisition.SignCandidatePackage(pkg, registry, "test-release")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	staged, err := store.Stage(ctx, pkg, sig, registry.VerifyRelease)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if _, err := registry.Register(ctx, acquisition.ArtifactIdentity{Namespace: pkg.Namespace, Name: pkg.Name, Version: pkg.Version, ArtifactHash: pkgDigest}, sig); err != nil {
		t.Fatalf("register: %v", err)
	}

	cause := errors.New("rsi: simulated bind failure")
	err = provisioner.abortPackageStage(ctx, store, staged, registry, cause)
	if !errors.Is(err, cause) {
		t.Fatalf("original cause must be preserved, got %v", err)
	}
	if _, ok := store.Hidden("com.example", "pkgtx-abort"); ok {
		t.Fatal("hidden stage must be aborted")
	}
	record, found := registry.Lookup("com.example", "pkgtx-abort", "1.0.0")
	if !found || !record.Revoked {
		t.Fatalf("registered-but-unbound release record must be revoked: %+v found=%v", record, found)
	}
	if err := registry.Publish("com.example", "pkgtx-abort", "1.0.0"); !errors.Is(err, acquisition.ErrReleaseRevoked) {
		t.Fatalf("revoked publish err=%v", err)
	}
}

func resolveClosureNodeAndPluginHostMust(t *testing.T) string {
	t.Helper()
	nodeBin, _ := resolveClosureNodeAndPluginHost(t)
	return nodeBin
}

func TestRSIPackageSnapshotsRestoreAfterRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_pkgtx_restart.db")
	container := newPackageTransactionContainer(t)
	db := openTestRSIDB(t, dbPath)
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireProductionEvaluatorWithDeps(nil, resolveClosureNodeAndPluginHostMust(t)); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	if err := orch.TrustedCases().SetPluginCases("text.pkgtx", []acquisition.CandidateContractCase{
		{Name: "echo", Kind: acquisition.HarnessFunctional, Input: []byte(`{"code":"v1"}`), WantOutput: []byte(`{"echo":"v1"}`)},
		{Name: "deny-fs", Kind: acquisition.HarnessNegativePermission, RequirePermission: "fs.read", Input: []byte(`{"code":"v1","readFile":true}`)},
	}); err != nil {
		t.Fatalf("trusted cases: %v", err)
	}
	first, err := orch.AcquireCapability(context.Background(), RSIAcquireCapabilityRequest{
		Namespace:    "com.example",
		Name:         "pkgtx",
		Version:      "1.0.0",
		Capability:   "text.pkgtx",
		ManifestJSON: packageTransactionManifest("text.pkgtx"),
		EntryCode:    packageTransactionEntry(`"v1"`),
	})
	if err != nil {
		t.Fatalf("seed acquire: %v", err)
	}

	restartedContainer := newPackageTransactionContainer(t)
	restarted := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, restartedContainer)
	status, err := restarted.Status(context.Background(), "space-pkgtx")
	if err != nil {
		t.Fatalf("status after restart: %v", err)
	}
	found := false
	for _, view := range status.PackageSnapshots {
		if view.Digest == first.PackageDigest && view.State == acquisition.PackageSnapshotStateActive {
			found = true
		}
	}
	if !found {
		t.Fatalf("restart did not reconcile the persisted active snapshot: %+v", status.PackageSnapshots)
	}

	if err := db.Exec("UPDATE app_settings SET value = ? WHERE key = ?", `{"version":1,"savedAt":"2026-12-08T00:00:00Z","snapshots":{"tampered/pkgtx@1.0.0":{"key":"tampered/pkgtx@1.0.0","namespace":"tampered","name":"pkgtx","version":"1.0.0","state":"active","digest":"deadbeef","files":{"index.js":"eA=="}}}`, "rsi.package.snapshots.v1").Error; err != nil {
		t.Fatalf("tamper persisted snapshots: %v", err)
	}
	tamperedContainer := newPackageTransactionContainer(t)
	tampered := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, tamperedContainer)
	if tampered.persistenceError == "" || !strings.Contains(tampered.persistenceError, "package snapshots") {
		t.Fatalf("tampered snapshot persistence must fail reconciliation, got persistenceError=%q", tampered.persistenceError)
	}
}
