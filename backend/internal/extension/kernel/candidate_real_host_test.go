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
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/scriptruntime/nodeenv"
)

type candidateTestNodeResolver struct{ binary string }

func (r candidateTestNodeResolver) Resolve(context.Context) (nodeenv.Environment, error) {
	return nodeenv.Environment{NodeBinary: r.binary}, nil
}

type candidateTestHostResolver struct{ root string }

func (r candidateTestHostResolver) Resolve(_ context.Context, kind script_host.Kind) (script_host.Artifact, error) {
	return script_host.Artifact{Kind: kind, EntryPath: filepath.Join(r.root, "dist", "index.js"), DistributionRoot: r.root, Source: script_host.SourceExplicit}, nil
}

func TestCandidateRealNodeHostExecutesBuiltArtifact(t *testing.T) {
	node := os.Getenv("AMITIA_TEST_NODE_BIN")
	host := os.Getenv("AMITIA_TEST_PLUGIN_HOST_ROOT")
	if node == "" || host == "" {
		t.Skip("project node and freshly built plugin host are not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	workspace := t.TempDir()
	manifest := `{"schemaVersion":1,"plugin":{"id":"com.example/rsi-test","name":{"default":"RSI test"},"description":{"default":"RSI test"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example","trustLevel":"verified"}},"compatibility":{"minHostVersion":"1.0.0","platforms":["linux","darwin","windows"]},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"count_lines","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Count lines"},"spec":{"toolId":"count_lines","handlerName":"line_handler","inputSchema":{"type":"object"}}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`
	entry := `exports.activate = async (ctx) => { ctx.handlers.bindTool("line_handler", async (input) => { if (input.readFile) require("fs"); if (input.fail) throw new Error("outer failure", {cause: new Error("inner failure")}); return {lines: input.text.split("\n").length}; }); };`
	rsiWorkspace := interaction.NewEvolutionBuildWorkspace()
	candidate, err := interaction.NewEvolutionPluginBuilder(rsiWorkspace).Build(interaction.EvolutionProposal{ID: "real-host", Kind: interaction.EvolutionTargetKindPlugin, Target: "com.example/rsi-test"}, interaction.CandidateSnapshot{Target: "com.example/rsi-test", Revision: "1.0.0", Payload: map[string]string{"kind": "plugin", "manifestJson": manifest, "entryCode": entry}})
	if err != nil {
		t.Fatalf("build RSI candidate: %v", err)
	}
	if err := interaction.ValidateCandidateArtifact(rsiWorkspace, candidate); err != nil {
		t.Fatal(err)
	}
	snapshot, err := rsiWorkspace.SnapshotPluginCandidate(candidate)
	if err != nil {
		t.Fatal(err)
	}
	entryRef := strings.TrimSuffix(candidate.ArtifactRef, "manifest.json") + candidate.EntryPoint
	if err := rsiWorkspace.Write(entryRef, []byte("modified after snapshot")); err != nil {
		t.Fatal(err)
	}
	if err := interaction.ValidateCandidateArtifact(rsiWorkspace, candidate); err == nil {
		t.Fatal("workspace mutation must invalidate the original candidate")
	}
	if err := snapshot.Write(entryRef, []byte("modified snapshot")); err == nil {
		t.Fatal("candidate snapshot must be read-only")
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
	if _, err := registry.Register(ctx, dev_mode.RegisterWorkspaceInput{WorkspaceID: "ws", ExtensionID: "com.example/rsi-test", PathReference: workspace, ManifestPath: filepath.Join(workspace, "manifest.json")}); err != nil {
		t.Fatal(err)
	}
	rev, err := dev_mode.NewRebuildPipeline(nil).WithRegistry(registry).BuildCandidate(ctx, "ws", dev_mode.BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	factory := javascript_main.NewSupervisorFactory(javascript_main.NewRuntimeFactory(), candidateTestNodeResolver{node}, candidateTestHostResolver{host})
	if err := supervisor.RegisterFactory(factory); err != nil {
		t.Fatal(err)
	}
	container := &kernel.Container{ToolRegistry: capability.NewToolRegistry()}
	installer := kernel.NewTypedContributionInstaller(container)
	namespace := kernel.NewCandidateNamespace()
	installer.SetCandidateNamespace(namespace)
	generations := update.NewGenerationManager()
	manager := kernel.NewCandidateContributionManager(installer, generations, supervisor, nil, namespace)
	runner := kernel.NewProductionCandidateRunner(supervisor, installer, generations, manager, t.TempDir())
	id, err := runner.StartCandidate(ctx, "ws", rev)
	if err != nil {
		t.Fatalf("start real candidate: %v", err)
	}
	t.Cleanup(func() {
		if err := manager.DiscardCandidate(context.Background(), id); err != nil {
			t.Errorf("discard candidate: %v", err)
		}
	})
	receipt, err := runner.VerifyCandidateContract(ctx, acquisition.CandidateContractRequest{CandidateID: id, DefinitionHash: rev.ArtifactHash, Capability: "count_lines", Cases: []acquisition.CandidateContractCase{
		{Name: "one", Kind: acquisition.HarnessFunctional, Input: []byte(`{"text":"a"}`), WantOutput: []byte(`{"lines":1}`)},
		{Name: "two", Kind: acquisition.HarnessFunctional, Input: []byte(`{"text":"a\nb"}`), WantOutput: []byte(`{"lines":2}`)},
	}})
	if err != nil || receipt.Passed != 2 || receipt.PromotionEligible() || receipt.DefinitionHash != rev.ArtifactHash || receipt.Generation <= 0 || receipt.InstanceID == "" {
		t.Fatalf("real candidate result: receipt=%+v error=%v", receipt, err)
	}
	denied, err := runner.VerifyCandidateContract(ctx, acquisition.CandidateContractRequest{CandidateID: id, DefinitionHash: rev.ArtifactHash, Capability: "count_lines", Cases: []acquisition.CandidateContractCase{
		{Name: "denied", Kind: acquisition.HarnessFunctional, Input: []byte(`{"text":"a","readFile":true}`), WantOutput: []byte(`{"lines":1}`)},
	}})
	if err == nil || !strings.Contains(err.Error(), "Error: Forbidden module in extension sandbox: fs") || !strings.Contains(err.Error(), "index.js") || denied.PromotionEligible() || denied.DefinitionHash != receipt.DefinitionHash || denied.Generation != receipt.Generation || denied.InstanceID != receipt.InstanceID {
		t.Fatalf("filesystem denial or original stack missing: receipt=%+v error=%v", denied, err)
	}
	_, err = runner.VerifyCandidateContract(ctx, acquisition.CandidateContractRequest{CandidateID: id, DefinitionHash: rev.ArtifactHash, Capability: "count_lines", Cases: []acquisition.CandidateContractCase{
		{Name: "failure", Kind: acquisition.HarnessFunctional, Input: []byte(`{"text":"a","fail":true}`), WantOutput: []byte(`{"lines":1}`)},
	}})
	if err == nil || !strings.Contains(err.Error(), "outer failure") || !strings.Contains(err.Error(), "inner failure") || !strings.Contains(err.Error(), "index.js") {
		t.Fatalf("nested plugin error chain lost: %v", err)
	}
}
