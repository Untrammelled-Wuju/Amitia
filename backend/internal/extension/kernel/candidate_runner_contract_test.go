package kernel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/update"
)

var errCandidatePluginRuntimeChain = errors.New("plugin process exited: segmentation fault")

func TestCandidateRuntimeEntryStaysInBuiltArtifact(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "index.js")
	if err := os.WriteFile(entry, []byte("export const value = 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := candidateRuntimeEntry(root, "index.js")
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(entry)
	if err != nil || got != want {
		t.Fatalf("resolved entry %q, want %q: %v", got, want, err)
	}
	outside := filepath.Join(t.TempDir(), "outside.js")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.js")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", outside, "../outside.js", "link.js", "."} {
		if _, err := candidateRuntimeEntry(root, bad); err == nil {
			t.Fatalf("unsafe entry accepted: %q", bad)
		}
	}
	if _, err := candidateRuntimeEntry(root, "missing.js"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing entry must retain original error: %v", err)
	}
}

func TestCandidateStartRejectsChangedArtifact(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "index.js")
	if err := os.WriteFile(entry, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest, err := dev_mode.HashBuildArtifact(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = (&ProductionCandidateRunner{}).StartCandidate(context.Background(), "ws", &dev_mode.Revision{RevisionID: "revision", WorkspaceID: "ws", ArtifactPath: root, ArtifactHash: digest, Status: dev_mode.RevisionStatusSucceeded})
	if err == nil || !strings.Contains(err.Error(), "artifact hash mismatch") {
		t.Fatalf("changed artifact accepted: %v", err)
	}
}

func TestCandidateRuntimeDefinitionIsIsolated(t *testing.T) {
	stable := runtime_supervisor.BuildRuntimeDefinitionID("acme/weather", "main", domain.RuntimeTypeJavaScript)
	first := candidateRuntimeDefinitionID("acme/weather", "main", domain.RuntimeTypeJavaScript, "revision-a")
	second := candidateRuntimeDefinitionID("acme/weather", "main", domain.RuntimeTypeJavaScript, "revision-b")
	if first == stable || first == second {
		t.Fatalf("candidate definitions are not isolated: stable=%s first=%s second=%s", stable, first, second)
	}
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	if err := supervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeJavaScript, runtime_supervisor.NewFakeRuntime())); err != nil {
		t.Fatal(err)
	}
	spec := runtime_supervisor.InstanceSpec{DefinitionID: stable, ExtensionID: "acme/weather", ModuleID: "main", RuntimeType: domain.RuntimeTypeJavaScript, Generation: 1, Strategy: runtime_supervisor.StrategySingletonPerModule}
	active := supervisor.Reconcile(context.Background(), runtime_supervisor.ReconcileRequest{DefinitionID: stable, Desired: runtime_supervisor.DesiredRunning, Spec: spec})
	if active.Error != nil {
		t.Fatal(active.Error)
	}
	spec.DefinitionID, spec.Generation = first, 2
	candidate := supervisor.Reconcile(context.Background(), runtime_supervisor.ReconcileRequest{DefinitionID: first, Desired: runtime_supervisor.DesiredRunning, Spec: spec})
	if candidate.Error != nil {
		t.Fatal(candidate.Error)
	}
	state, err := supervisor.GetInstance(context.Background(), active.InstanceID)
	if err != nil || state.Actual != runtime_supervisor.ActualReady || active.InstanceID == candidate.InstanceID {
		t.Fatalf("candidate affected stable runtime: stable=%+v candidate=%+v err=%v", state, candidate, err)
	}
}

func candidateContractFixture(t *testing.T) (*ProductionCandidateRunner, *runtime_supervisor.FakeRuntime, acquisition.CandidateContractRequest) {
	t.Helper()
	ctx := context.Background()
	artifactRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(artifactRoot, "index.js"), []byte("candidate"), 0o600); err != nil {
		t.Fatal(err)
	}
	artifactHash, err := dev_mode.HashBuildArtifact(ctx, artifactRoot)
	if err != nil {
		t.Fatal(err)
	}
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	runtime := runtime_supervisor.NewFakeRuntime()
	if err := supervisor.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeJavaScript, runtime)); err != nil {
		t.Fatal(err)
	}
	spec := runtime_supervisor.InstanceSpec{DefinitionID: "candidate-definition", ExtensionID: "acme/weather", ModuleID: "main", RuntimeType: domain.RuntimeTypeJavaScript, Generation: 7, DefinitionHash: artifactHash, Strategy: runtime_supervisor.StrategySingletonPerModule}
	started := supervisor.Reconcile(ctx, runtime_supervisor.ReconcileRequest{DefinitionID: spec.DefinitionID, Desired: runtime_supervisor.DesiredRunning, Spec: spec})
	if started.Error != nil {
		t.Fatal(started.Error)
	}
	mgr := NewCandidateContributionManager(nil, nil, supervisor, nil, nil)
	mgr.candidates["candidate-x"] = &CandidateRecord{CandidateID: "candidate-x", ExtensionID: "acme/weather", CandidateGeneration: 7, DefinitionHash: artifactHash, ArtifactPath: artifactRoot, Status: CandidateStatusRegistered, InstanceIDs: []string{started.InstanceID}, Contribs: []domain.ContributionDefinition{{ID: "weather-handler", ExtensionID: "acme/weather", ModuleID: "main", Kind: domain.ContributionKindTool, Definition: map[string]any{"toolId": "weather.query"}}}}
	req := acquisition.CandidateContractRequest{CandidateID: "candidate-x", DefinitionHash: artifactHash, Capability: "weather.query", Cases: []acquisition.CandidateContractCase{{Name: "happy", Kind: acquisition.HarnessFunctional, Input: []byte(`{"city":"Shanghai"}`), WantOutput: []byte(`{"ok":true}`)}}}
	return &ProductionCandidateRunner{candidateMgr: mgr, supervisor: supervisor}, runtime, req
}

func TestProductionCandidateRunnerVerifyCandidateContractBindsPersistedIdentity(t *testing.T) {
	runner, runtime, req := candidateContractFixture(t)
	receipt, err := runner.VerifyCandidateContract(context.Background(), req)
	if err != nil {
		t.Fatalf("candidate runtime invocation failed: %v", err)
	}
	if receipt.Namespace != "acme/weather" || receipt.CandidateID != "candidate-x" || receipt.Capability != "weather.query" || receipt.DefinitionHash != req.DefinitionHash || receipt.Generation != 7 || receipt.InstanceID == "" || runtime.InvokeCount() != 1 {
		t.Fatalf("wrong runtime receipt: %+v calls=%d", receipt, runtime.InvokeCount())
	}
	if receipt.PromotionEligible() {
		t.Fatal("functional evidence alone cannot authorize promotion")
	}
}

func TestProductionCandidateRunnerVerifyCandidateContractPropagatesRawFailure(t *testing.T) {
	runner, runtime, req := candidateContractFixture(t)
	runtime.SetInvokeErr(errCandidatePluginRuntimeChain)
	receipt, err := runner.VerifyCandidateContract(context.Background(), req)
	if !errors.Is(err, errCandidatePluginRuntimeChain) || len(receipt.Cases) != 1 || !errors.Is(receipt.Cases[0].Err, errCandidatePluginRuntimeChain) {
		t.Fatalf("runtime failure or receipt lost: receipt=%+v error=%v", receipt, err)
	}
}

func TestProductionCandidateRunnerRejectsModifiedArtifact(t *testing.T) {
	runner, runtime, req := candidateContractFixture(t)
	record := runner.candidateMgr.candidates[req.CandidateID]
	if err := os.WriteFile(filepath.Join(record.ArtifactPath, "index.js"), []byte("modified"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := runner.VerifyCandidateContract(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "artifact hash mismatch") || runtime.InvokeCount() != 0 {
		t.Fatalf("modified artifact reached runtime: error=%v calls=%d", err, runtime.InvokeCount())
	}
}

func TestProductionCandidateRunnerVerifyCandidateContractRejectsUnknownCandidate(t *testing.T) {
	runner, runtime, req := candidateContractFixture(t)
	for _, mutate := range []func(*acquisition.CandidateContractRequest){
		func(r *acquisition.CandidateContractRequest) { r.CandidateID = "unknown" },
		func(r *acquisition.CandidateContractRequest) { r.DefinitionHash = "other" },
		func(r *acquisition.CandidateContractRequest) { r.Namespace = "other" },
		func(r *acquisition.CandidateContractRequest) { r.Capability = "unknown" },
		func(r *acquisition.CandidateContractRequest) {
			r.Cases = append(r.Cases, acquisition.CandidateContractCase{Name: "denied", Kind: acquisition.HarnessNegativePermission, RequirePermission: "native.exec"})
		},
		func(r *acquisition.CandidateContractRequest) {
			r.Invoker = acquisition.HarnessInvokerFunc(func(context.Context, []byte) ([]byte, error) { t.Fatal("untrusted invoker executed"); return nil, nil })
		},
	} {
		bad := req
		mutate(&bad)
		if _, err := runner.VerifyCandidateContract(context.Background(), bad); err == nil {
			t.Fatalf("invalid request accepted: %+v", bad)
		}
	}
	if runtime.InvokeCount() != 0 {
		t.Fatalf("invalid requests reached runtime: %d", runtime.InvokeCount())
	}
	if _, err := (&ProductionCandidateRunner{}).VerifyCandidateContract(context.Background(), req); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("expected uninitialized error: %v", err)
	}
}

func TestProductionCandidateRunnerRejectsMismatchedInstanceIdentity(t *testing.T) {
	for _, mutate := range []func(*CandidateRecord, *acquisition.CandidateContractRequest){
		func(record *CandidateRecord, req *acquisition.CandidateContractRequest) {
			record.DefinitionHash = "other"
			req.DefinitionHash = "other"
		},
		func(record *CandidateRecord, _ *acquisition.CandidateContractRequest) { record.CandidateGeneration++ },
		func(record *CandidateRecord, _ *acquisition.CandidateContractRequest) {
			record.Contribs[0].ModuleID = "other"
		},
	} {
		runner, runtime, req := candidateContractFixture(t)
		mutate(runner.candidateMgr.candidates[req.CandidateID], &req)
		if _, err := runner.VerifyCandidateContract(context.Background(), req); err == nil {
			t.Fatal("mismatched runtime identity accepted")
		}
		if runtime.InvokeCount() != 0 {
			t.Fatal("mismatched runtime was invoked")
		}
	}
}

func TestDiscardCandidatePreservesFailedStopForRecovery(t *testing.T) {
	runner, runtime, req := candidateContractFixture(t)
	manager := runner.candidateMgr
	namespace := NewCandidateNamespace()
	installer := NewTypedContributionInstaller(&Container{})
	installer.SetCandidateNamespace(namespace)
	manager.installer = installer
	manager.generationMgr = update.NewGenerationManager()
	gen, prepareErr := manager.generationMgr.Prepare(context.Background(), "acme/weather", "1.0.0", req.DefinitionHash)
	if prepareErr != nil {
		t.Fatal(prepareErr)
	}
	for _, state := range []update.GenerationState{update.GenerationStateValidated, update.GenerationStateRuntimeReady} {
		if err := manager.generationMgr.Transition(context.Background(), "acme/weather", gen.GenerationID, state); err != nil {
			t.Fatal(err)
		}
	}
	record := manager.candidates[req.CandidateID]
	record.GenerationID = gen.GenerationID
	if err := namespace.Store(&CandidateNamespaceEntry{CandidateID: req.CandidateID, ExtensionID: record.ExtensionID}); err != nil {
		t.Fatal(err)
	}
	original := errors.New("candidate stop failed")
	runtime.SetStopErr(original)
	if err := manager.DiscardCandidate(context.Background(), req.CandidateID); !errors.Is(err, original) {
		t.Fatalf("stop failure was lost: %v", err)
	}
	got, ok := manager.GetCandidate(req.CandidateID)
	if !ok || got.Status != CandidateStatusRequiresRecovery || !namespace.HasCandidate(req.CandidateID) {
		t.Fatalf("failed candidate state was discarded: record=%+v registered=%t", got, namespace.HasCandidate(req.CandidateID))
	}
	if _, err := manager.generationMgr.Get(context.Background(), "acme/weather", gen.GenerationID); err != nil {
		t.Fatalf("failed candidate generation was removed: %v", err)
	}
	if err := manager.DiscardCandidate(context.Background(), req.CandidateID); err == nil || !strings.Contains(err.Error(), "requires recovery") {
		t.Fatalf("unknown outcome was retried: %v", err)
	}
	if err := manager.PromoteCandidate(context.Background(), req.CandidateID); err == nil || !strings.Contains(err.Error(), "cannot be promoted") {
		t.Fatalf("recovery candidate was promoted: %v", err)
	}
}

func TestCandidateRecoveryRecordSurvivesRestart(t *testing.T) {
	db := setupSameIDTestDB(t)
	repo := NewCandidateRepository(db)
	record := &CandidateRecord{CandidateID: "requires-recovery", ExtensionID: "acme/weather", Status: CandidateStatusRequiresRecovery}
	if err := repo.Save(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	namespace := NewCandidateNamespace()
	if err := namespace.Store(&CandidateNamespaceEntry{CandidateID: record.CandidateID, ExtensionID: record.ExtensionID}); err != nil {
		t.Fatal(err)
	}
	installer := NewTypedContributionInstaller(&Container{})
	installer.SetCandidateNamespace(namespace)
	manager := NewCandidateContributionManager(installer, update.NewGenerationManager(), nil, repo, namespace)
	if _, err := manager.RecoverOrphanCandidates(context.Background()); err == nil || !strings.Contains(err.Error(), "requires recovery") {
		t.Fatalf("recovery state was silently cleared: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM kernel_candidate_contributions WHERE candidate_id = ?", record.CandidateID).Scan(&count); err != nil || count != 1 || !namespace.HasCandidate(record.CandidateID) {
		t.Fatalf("recovery evidence lost: count=%d namespace=%t error=%v", count, namespace.HasCandidate(record.CandidateID), err)
	}
}
