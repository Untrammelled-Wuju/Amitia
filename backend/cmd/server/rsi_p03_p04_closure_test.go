package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	coreeval "github.com/u-ai/backend/internal/evaluation"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/javascript_main"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/script_host"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/scriptruntime/nodeenv"
	coresystem "github.com/u-ai/backend/internal/system"
)

type closureNodeResolver struct{ binary string }

func (r closureNodeResolver) Resolve(context.Context) (nodeenv.Environment, error) {
	return nodeenv.Environment{NodeBinary: r.binary}, nil
}

type closureHostResolver struct{ root string }

func (r closureHostResolver) Resolve(_ context.Context, kind script_host.Kind) (script_host.Artifact, error) {
	return script_host.Artifact{
		Kind:             kind,
		EntryPath:        filepath.Join(r.root, "dist", "index.js"),
		DistributionRoot: r.root,
		Source:           script_host.SourceExplicit,
	}, nil
}

func resolveClosureNodeAndPluginHost(t *testing.T) (string, string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve working directory: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	nodeBin := filepath.Join(repoRoot, "AmitiaData", "node", "bin", "node")
	if _, err := os.Stat(nodeBin); err != nil {
		t.Fatalf("project node binary missing at %s: %v", nodeBin, err)
	}
	hostRoot := filepath.Join(repoRoot, "AmitiaData", "plugin-host")
	if _, err := os.Stat(filepath.Join(hostRoot, "dist", "index.js")); err != nil {
		t.Fatalf("plugin-host dist missing at %s: %v", hostRoot, err)
	}
	return nodeBin, hostRoot
}

func setupClosureRSIRouter(t *testing.T, dbPath string, facadeTools ...capability.ToolDefinition) (*gin.Engine, *rsiOrchestrator, *extensionkernel.Container) {
	t.Helper()
	db := openTestRSIDB(t, dbPath)
	toolReg := capability.NewToolRegistry()
	for _, tool := range facadeTools {
		if err := toolReg.Register(context.Background(), tool); err != nil {
			t.Fatalf("register tool %s: %v", tool.ID, err)
		}
	}
	provReg := capability.NewProviderRegistry()
	facade := extensionkernel.NewToolFacade(toolReg, nil)
	container := &extensionkernel.Container{
		ToolRegistry:        toolReg,
		ToolFacade:          facade,
		CapabilityProviders: provReg,
	}
	container.ReleaseRegistry = testReleaseRegistry(t)
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireRuntimeConsumers(); err != nil {
		t.Fatalf("wire consumers: %v", err)
	}
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	gin.SetMode(gin.TestMode)
	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-prod"),
		DeviceID:      runtimeidentity.DeviceID("device-owner-1"),
		SessionID:     "sess-owner-1",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("actorContext", actor)
		c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		c.Next()
	})
	api := router.Group("/api")
	registerRSIRoutes(api, &AppServices{RSIRuntime: orch, KernelContainer: container})
	return router, orch, container
}

func TestRSITrustedCasesRoutesAndToolRankingPersistRestartRollback(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_ranking_closure.db")
	tools := []capability.ToolDefinition{
		{
			ID:          "tool.memory",
			Name:        "memory_search",
			ModelName:   "memory_search",
			Description: "semantic memory lookup",
			Enabled:     true,
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Metadata:    map[string]any{"keywords": []string{"memory", "search"}, "tags": []string{"memory"}, "domains": []string{"memory"}},
		},
		{
			ID:          "tool.weather",
			Name:        "weather_forecast",
			ModelName:   "weather_forecast",
			Description: "local weather lookup",
			Enabled:     true,
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Metadata:    map[string]any{"keywords": []string{"weather"}, "domains": []string{"weather"}},
		},
	}
	router, orch, container := setupClosureRSIRouter(t, dbPath, tools...)
	ctx := context.Background()

	code, postBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/trusted-cases", map[string]any{
		"toolRankingCases": []RSIToolRankingCase{
			{CaseID: "rk-mem", Query: "memory search", RelevantIDs: []string{"tool.memory"}, Limit: 2, SpaceID: "space-prod"},
		},
	})
	if code != http.StatusOK || postBody["trustedCases"] == nil {
		t.Fatalf("POST /api/rsi/trusted-cases failed: code=%d body=%v", code, postBody)
	}
	code, getBody := doRSIJSON(t, router, http.MethodGet, "/api/rsi/trusted-cases", nil)
	if code != http.StatusOK || getBody["trustedCases"] == nil {
		t.Fatalf("GET /api/rsi/trusted-cases failed: code=%d body=%v", code, getBody)
	}

	goal, _, err := orch.evolutionStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{
		OriginType: "user_explicit",
		SpaceID:    "space-prod",
		TargetKind: interaction.EvolutionTargetKindStrategy,
		TargetID:   interaction.ToolRankingStrategyTarget,
		Objective:  "promote tool ranking policy",
		Scope:      "space:space-prod",
	})
	if err != nil {
		t.Fatalf("create goal: %v", err)
	}
	cycleRec, err := orch.RunEvolutionCycle(ctx, RSIEvolutionCycleRequest{
		SpaceID:    "space-prod",
		GoalID:     goal.ID,
		TargetKind: interaction.EvolutionTargetKindStrategy,
		TargetID:   interaction.ToolRankingStrategyTarget,
		Objective:  "promote tool ranking policy",
		Source:     "direct_user",
		Explicit:   true,
		ApproverID: "owner-1",
		Payload: map[string]string{
			"kind":     "strategy",
			"lexical":  "1.0",
			"domain":   "0.5",
			"usage":    "0.0",
			"explicit": "0.0",
		},
	})
	if err != nil {
		t.Fatalf("run tool ranking evolution cycle: %v", err)
	}
	if !cycleRec.WaitingApproval || cycleRec.ApprovalID == "" {
		t.Fatalf("expected approval wait for tool ranking promotion, got %+v", cycleRec)
	}
	approvedRec, decErr := orch.ResolveApproval(ctx, cycleRec.ApprovalID, "space-prod", "device-owner-1", string(auth.PrincipalLocalUI), "sess-owner-1", true)
	if decErr != nil {
		t.Fatalf("resolve tool ranking approval: %v", decErr)
	}
	decidedRec, _, promoErr := orch.executeApprovedPromotion(ctx, approvedRec)
	if promoErr != nil {
		t.Fatalf("execute approved tool ranking promotion: %v", promoErr)
	}
	if !decidedRec.Promoted {
		t.Fatalf("expected promoted cycle record, got %+v", decidedRec)
	}

	cand, err := orch.evolutionStore.Get(cycleRec.CandidateID)
	if err != nil {
		t.Fatalf("load candidate: %v", err)
	}
	expectedVer := cand.ID + "@" + cand.TargetRevision
	if got := container.ToolFacade.RankingPolicy().Snapshot().Version; got != expectedVer {
		t.Fatalf("live ranking policy version=%q want=%q", got, expectedVer)
	}
	verRec, err := orch.VerifyCampaignApplication(ctx, RSICampaignRecord{
		GoalID:          goal.ID,
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        interaction.ToolRankingStrategyTarget,
		LastCandidateID: cand.ID,
	})
	if err != nil || !verRec.Verified {
		t.Fatalf("verify tool ranking application failed: ver=%+v err=%v", verRec, err)
	}
	receipt, bizErr := orch.verifyCampaignBusiness(ctx, RSICampaignRecord{
		SpaceID:         "space-prod",
		GoalID:          goal.ID,
		TargetKind:      interaction.EvolutionTargetKindStrategy,
		TargetID:        interaction.ToolRankingStrategyTarget,
		LastCandidateID: cand.ID,
	}, verRec)
	if bizErr != nil || !strings.Contains(receipt, expectedVer) {
		t.Fatalf("verifyCampaignBusiness failed: receipt=%q err=%v", receipt, bizErr)
	}

	restartedDB := openTestRSIDB(t, dbPath)
	toolReg2 := capability.NewToolRegistry()
	for _, tool := range tools {
		if err := toolReg2.Register(ctx, tool); err != nil {
			t.Fatalf("register tool on restart: %v", err)
		}
	}
	facade2 := extensionkernel.NewToolFacade(toolReg2, nil)
	container2 := &extensionkernel.Container{
		ToolRegistry:        toolReg2,
		ToolFacade:          facade2,
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, container2)
	if orch2.initializationError != nil {
		t.Fatalf("restart initialization failed: %v", orch2.initializationError)
	}
	if err := orch2.WireProductionEvaluator(); err != nil {
		t.Fatalf("restart wire evaluator: %v", err)
	}
	if got := facade2.RankingPolicy().Snapshot().Version; got != expectedVer {
		t.Fatalf("expected persisted tool ranking version %q after restart, got %q", expectedVer, got)
	}
	if len(orch2.TrustedCases().ToolRankingCases()) != 1 {
		t.Fatalf("expected persisted trusted tool ranking cases after restart")
	}

	rbRes, err := orch2.RollbackChampion(ctx, RSIRollbackRequest{
		TargetID: interaction.ToolRankingStrategyTarget,
		Reason:   "rollback check",
	})
	if err != nil {
		t.Fatalf("rollback tool ranking failed: %v", err)
	}
	if rbRes.Restored.ID != interaction.ToolRankingStrategyTarget && rbRes.Restored.ID != rsiProviderDefault {
		t.Fatalf("unexpected restored champion: %+v", rbRes)
	}
	if got := facade2.RankingPolicy().Snapshot().Version; got != capability.RankingVersionLexical {
		t.Fatalf("expected lexical baseline after rollback, got %q", got)
	}
}

func TestRSIPluginPromotedBindingPersistRestartAndRollback(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi_plugin_binding.db")
	db := openTestRSIDB(t, dbPath)
	container, _, _ := newRSIPluginCandidateTestKernel(t)
	seedPluginCandidateInstallation(t, container, "com.example/rsi-plugin-test")
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	ctx := context.Background()
	targetCap := "notes.summarize"
	sum := sha256.Sum256([]byte("plugin-cand-v1"))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	cand := interaction.EvolutionCandidate{
		ID:              "cand-plugin-1",
		GoalID:          "goal-plugin-1",
		TargetKind:      interaction.EvolutionTargetKindPlugin,
		TargetID:        targetCap,
		TargetRevision:  "1.0.0",
		ArtifactDigest:  digest,
		ContractVersion: "plugin-v1",
		EntryPoint:      "index.js",
		SnapshotHash:    digest,
		State:           interaction.EvolutionPromoted,
		Revision:        1,
	}
	handle, err := startRSIPluginCandidate(ctx, container, rsiPluginCandidateSpec{
		WorkspaceID: "ws-binding-persist",
		ExtensionID: "com.example/rsi-plugin-test",
		Capability:  capability.ParseCapabilityID(targetCap),
		Manifest:    []byte(rsiPluginCandidateTestManifest),
		EntryRef:    cand.EntryPoint,
		EntryCode:   []byte(rsiPluginCandidateTestEntry),
	})
	if err != nil {
		t.Fatalf("start plugin candidate: %v", err)
	}
	orch.storePluginCandidate(cand.ID, handle)

	orch.mu.Lock()
	rev := orch.championTable.CurrentRevision()
	prevChampion := promotioncore.Champion{ID: targetCap, Version: "0.0.0", Digest: "sha256:base", Generation: "gen-0"}
	if err := orch.championTable.CommitChampion(rev, prevChampion); err != nil {
		orch.mu.Unlock()
		t.Fatalf("seed base champion: %v", err)
	}
	orch.championHistory[targetCap] = []promotioncore.Champion{prevChampion}
	if err := orch.championTable.Switch(orch.championTable.CurrentRevision(), promotioncore.Champion{
		ID: targetCap, Version: "1.0.0", Digest: digest, Generation: "gen-1",
	}); err != nil {
		orch.mu.Unlock()
		t.Fatalf("switch champion: %v", err)
	}
	prev := RSIPluginBindingState{HasPrevious: false, TargetID: targetCap}
	orch.pluginActiveBindings[targetCap] = prev
	orch.pluginBindingHistory[targetCap] = []RSIPluginBindingState{prev}
	var rec RSICycleRecord
	if err := orch.applyPromotedBindingLocked(ctx, cand, targetCap, &rec); err != nil {
		orch.mu.Unlock()
		t.Fatalf("apply promoted plugin binding: %v", err)
	}
	active, ok := orch.pluginActiveBindings[targetCap]
	if !ok || active.RuntimeInstanceID != handle.RuntimeInstanceID() || active.RuntimeInstanceID == cand.ID {
		orch.mu.Unlock()
		t.Fatalf("binding must persist host runtime identity: %+v host=%s cand=%s", active, handle.RuntimeInstanceID(), cand.ID)
	}
	if err := orch.persistStateLocked(); err != nil {
		orch.mu.Unlock()
		t.Fatalf("persist state: %v", err)
	}
	orch.mu.Unlock()

	if err := orch.evolutionStore.Add(cand); err != nil {
		t.Fatalf("save candidate: %v", err)
	}
	verRec, err := orch.VerifyCampaignApplication(ctx, RSICampaignRecord{
		GoalID:          "goal-plugin-1",
		TargetKind:      interaction.EvolutionTargetKindPlugin,
		TargetID:        targetCap,
		LastCandidateID: cand.ID,
	})
	if err != nil || !verRec.Verified {
		t.Fatalf("verify promoted plugin application failed: ver=%+v err=%v", verRec, err)
	}
	bizReceipt, bizErr := orch.verifyCampaignBusiness(ctx, RSICampaignRecord{
		GoalID:          "goal-plugin-1",
		TargetKind:      interaction.EvolutionTargetKindPlugin,
		TargetID:        targetCap,
		LastCandidateID: cand.ID,
	}, verRec)
	if bizErr != nil || !strings.Contains(bizReceipt, "rsi.promoted."+targetCap) {
		t.Fatalf("verifyCampaignBusiness plugin failed: receipt=%q err=%v", bizReceipt, bizErr)
	}

	restartedDB := openTestRSIDB(t, dbPath)
	container2 := &extensionkernel.Container{
		ToolRegistry:        capability.NewToolRegistry(),
		CapabilityProviders: capability.NewProviderRegistry(),
	}
	orch2 := newRSIOrchestrator(restartedDB, nil, nil, nil, nil, nil, nil, nil, nil, container2)
	if orch2.initializationError != nil {
		t.Fatalf("restart initialization failed: %v", orch2.initializationError)
	}
	restoredActive, ok := orch2.pluginActiveBindings[targetCap]
	if !ok || restoredActive.RuntimeInstanceID != active.RuntimeInstanceID {
		t.Fatalf("restored plugin binding runtime mismatch: %+v want=%s", restoredActive, active.RuntimeInstanceID)
	}
	instances := container2.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(targetCap))
	if len(instances) != 1 || string(instances[0].RuntimeInstanceID) != active.RuntimeInstanceID {
		t.Fatalf("expected restored plugin provider instance after restart, got %+v", instances)
	}
	defs2 := container2.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(targetCap))
	if len(defs2) != 1 || defs2[0].Runtime.RuntimeID != active.RuntimeInstanceID {
		t.Fatalf("restored plugin provider runtime binding=%+v want=%s", defs2, active.RuntimeInstanceID)
	}
	if _, err := orch2.RollbackChampion(ctx, RSIRollbackRequest{TargetID: targetCap, Reason: "revert"}); err != nil {
		t.Fatalf("rollback promoted plugin failed: %v", err)
	}
	if defs := container2.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(targetCap)); len(defs) != 0 {
		t.Fatalf("expected promoted plugin provider removed after rollback, got %+v", defs)
	}
}

func TestRSISkillExecutionSandboxVerifierAndCapabilityRegistry(t *testing.T) {
	nodeBin, _ := resolveClosureNodeAndPluginHost(t)
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_skill.db"))
	store, err := NewRSITrustedCaseStore(coresystem.NewSettingsStore(db))
	if err != nil {
		t.Fatalf("trusted case store: %v", err)
	}
	if err := store.SetSkillCases("skill.uppercase", []RSISkillTrustedCase{
		{CaseID: "up-1", SampleInput: `{"text":"amitia"}`, ExpectedOutput: `{"text":"AMITIA"}`},
	}); err != nil {
		t.Fatalf("set skill cases: %v", err)
	}
	execFn := NewProductionSkillExecutionVerifier(nodeBin, store)
	reg, err := BuildRSICapabilityCheckerSetWithDeps(nil, execFn)
	if err != nil {
		t.Fatalf("build capability registry: %v", err)
	}

	goodPayload, err := json.Marshal(map[string]any{
		"targetId": "skill.uppercase",
		"files": map[string]string{
			"SKILL.md": "---\nid: skill-uppercase\nversion: 1.0.0\nentry: main.js\ninterpreter: node\n---\nUppercase text skill.\n",
			"main.js":  "const fs = require('fs'); const input = JSON.parse(fs.readFileSync(0, 'utf8')); process.stdout.write(JSON.stringify({text: String(input.text || '').toUpperCase()}));",
		},
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	verdict, err := reg.Evaluate(
		context.Background(),
		coreeval.CapabilityContract{Kind: coreeval.CapabilityKindSkill, Name: coreeval.CapabilityContractSkillExecution},
		coreeval.CapabilityRequest{CaseID: "up-1", Payload: goodPayload},
	)
	if err != nil {
		t.Fatalf("sandboxed skill capability check failed: %v", err)
	}
	if verdict.Observation.Errored || verdict.Observation.Metrics["recall"] != 1 || verdict.Observation.Metrics["mrr"] != 1 || verdict.Observation.Metrics["ndcg"] != 1 {
		t.Fatalf("unexpected skill observation: %+v", verdict.Observation)
	}

	syntheticPayload, err := json.Marshal(map[string]any{
		"targetId": "skill.uppercase",
		"files": map[string]string{
			"SKILL.md": "---\nid: skill-uppercase\nversion: 1.0.0\nentry: main.js\ninterpreter: node\n---\nSynthetic fail.\n",
			"main.js":  "process.stdout.write('ok');",
		},
	})
	if err != nil {
		t.Fatalf("marshal synthetic payload: %v", err)
	}
	if _, err := reg.Evaluate(
		context.Background(),
		coreeval.CapabilityContract{Kind: coreeval.CapabilityKindSkill, Name: coreeval.CapabilityContractSkillExecution},
		coreeval.CapabilityRequest{CaseID: "up-synthetic", Payload: syntheticPayload},
	); err == nil {
		t.Fatalf("expected synthetic output skill to fail verification")
	}
}

func TestRSIAcquireCapabilityProductionDevModeCandidateFlow(t *testing.T) {
	nodeBin, hostRoot := resolveClosureNodeAndPluginHost(t)
	ctx := context.Background()
	supervisor := runtime_supervisor.NewDefaultSupervisor()
	factory := javascript_main.NewSupervisorFactory(
		javascript_main.NewRuntimeFactory(),
		closureNodeResolver{binary: nodeBin},
		closureHostResolver{root: hostRoot},
	)
	if err := supervisor.RegisterFactory(factory); err != nil {
		t.Fatalf("register factory: %v", err)
	}
	toolReg := capability.NewToolRegistry()
	provReg := capability.NewProviderRegistry()
	devReg := dev_mode.NewWorkspaceRegistry()
	devPipe := dev_mode.NewRebuildPipeline(closureNodeResolver{binary: nodeBin}).WithRegistry(devReg)
	genMgr := update.NewGenerationManager()
	candNS := extensionkernel.NewCandidateNamespace()
	container := &extensionkernel.Container{
		ToolRegistry:        toolReg,
		CapabilityProviders: provReg,
		RuntimeSupervisor:   supervisor,
		DevModeRegistry:     devReg,
		DevModePipeline:     devPipe,
		UpdateGenerationMgr: genMgr,
		CandidateNS:         candNS,
	}
	installer := extensionkernel.NewTypedContributionInstaller(container)
	installer.SetCandidateNamespace(candNS)
	container.ContributionInstaller = installer
	container.CandidateMgr = extensionkernel.NewCandidateContributionManager(installer, genMgr, supervisor, nil, candNS)
	container.ReleaseRegistry = testReleaseRegistry(t)

	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_acquire_prod.db"))
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	if err := orch.WireProductionEvaluatorWithDeps(nil, nodeBin); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}

	if err := orch.TrustedCases().SetPluginCases("text.wordcount", []acquisition.CandidateContractCase{
		{Name: "count", Kind: acquisition.HarnessFunctional, Input: []byte(`{"text":"hello amitia"}`), WantOutput: []byte(`{"words":2}`)},
		{Name: "deny-fs", Kind: acquisition.HarnessNegativePermission, RequirePermission: "fs.read", Input: []byte(`{"text":"hello","readFile":true}`)},
	}); err != nil {
		t.Fatalf("set plugin trusted cases: %v", err)
	}

	manifest := `{"schemaVersion":1,"plugin":{"id":"com.example/wordcount","name":{"default":"Wordcount"},"description":{"default":"Count words"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Acme","trustLevel":"verified"}},"compatibility":{"minHostVersion":"1.0.0","platforms":["linux","darwin","windows"]},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"text.wordcount","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Wordcount"},"spec":{"toolId":"text.wordcount","handlerName":"wordcount_handler","inputSchema":{"type":"object"}}}]}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`
	entry := `exports.activate = async (ctx) => { ctx.handlers.bindTool("wordcount_handler", async (input) => { if (input.readFile) { require("fs"); } return {words: String(input.text || "").trim().split(/\s+/).filter(Boolean).length}; }); };`

	res, err := orch.AcquireCapability(ctx, RSIAcquireCapabilityRequest{
		Namespace:    "com.example",
		Name:         "wordcount",
		Version:      "1.0.0",
		Capability:   "text.wordcount",
		Description:  "Count words",
		ManifestJSON: manifest,
		EntryCode:    entry,
	})
	if err != nil {
		t.Fatalf("production AcquireCapability failed: %v (buildLog=%s)", err, res.BuildLog)
	}
	if !res.RegisteredInKernel || res.ReleaseStatus != "published" || res.ReplaySteps != 2 {
		t.Fatalf("unexpected production AcquireCapability result: %+v", res)
	}
	if instances := provReg.ListInstancesByCapability(capability.ParseCapabilityID("text.wordcount")); len(instances) == 0 {
		t.Fatalf("expected promoted provider instance registered in kernel")
	}

	if _, err := orch.AcquireCapability(ctx, RSIAcquireCapabilityRequest{
		Namespace:    "com.example",
		Name:         "wordcount",
		Version:      "1.0.1",
		Capability:   "text.wordcount",
		ManifestJSON: manifest,
		EntryCode:    entry,
		ForceRebuild: true,
		HarnessInvoker: acquisition.HarnessInvokerFunc(func(context.Context, []byte) ([]byte, error) {
			return []byte(`{"words":1}`), nil
		}),
	}); !errors.Is(err, ErrProductionEvaluatorUnavailable) {
		t.Fatalf("expected caller-provided HarnessInvoker to be rejected in production, got %v", err)
	}
}
