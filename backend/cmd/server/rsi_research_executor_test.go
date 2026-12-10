package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/agent/tool"
	kernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/interaction"
)

type testResearchGateway struct {
	result   *kernel.ModelInvokeResult
	err      error
	requests *[]kernel.ModelInvokeRequest
}

func (g testResearchGateway) InvokeModelGateway(_ context.Context, request kernel.ModelInvokeRequest) (*kernel.ModelInvokeResult, error) {
	if g.requests != nil {
		*g.requests = append(*g.requests, request)
	}
	if g.err != nil {
		return nil, g.err
	}
	if g.result != nil {
		return g.result, nil
	}
	return &kernel.ModelInvokeResult{Provider: "test-provider", Model: "test-model", ProviderResponseID: "test-response", Text: `{"summary":"Improve retrieval weighting","payload":{"vectorWeight":"0.80","keywordWeight":"0.10","recencyWeight":"0.10","topK":"2"}}`}, nil
}

func testResearchResult(rec RSICampaignRecord) (RSICampaignResearchResult, error) {
	result := RSICampaignResearchResult{CampaignID: rec.ID, GoalID: rec.GoalID, SpaceID: rec.SpaceID, TargetKind: rec.TargetKind, TargetID: rec.TargetID, Objective: rec.Objective, Summary: "test research", Provider: "test", Model: "test", Payload: map[string]string{"vectorWeight": "0.80", "keywordWeight": "0.10", "recencyWeight": "0.10", "topK": "2"}, RawResponse: "test fixture", TrialIDs: []string{}}
	if rec.TargetID == interaction.ToolRankingStrategyTarget {
		result.Payload = map[string]string{"lexical": "1", "domain": "0", "usage": "0", "explicit": "0"}
	}
	var err error
	result.Digest, err = researchResultDigest(result)
	return result, err
}

func TestRSIMetaStartupPreservesCorruptStateError(t *testing.T) {
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "meta.db"))
	row := RSIMetaStateRecord{ID: "default", ActivePolicyJSON: "{", BaselinePolicyJSON: "{}", SearchTraceJSON: "{}", LastAdjudicationJSON: "null", Revision: 1}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	err := (&rsiOrchestrator{db: db}).WireProductionEvaluator()
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &syntaxErr) || !strings.Contains(err.Error(), "unexpected end of JSON input") {
		t.Fatalf("original JSON error lost: %v", err)
	}
}

func TestRSIResearchAcceptsSkillSourceFiles(t *testing.T) {
	payload := map[string]string{"skillMarkdown": "---\nname: demo\ndescription: demo\nentry: run.sh\n---\n\nRun the script.", "skillFiles": `{"run.sh":"printf output"}`}
	if err := validateResearchPayload(interaction.EvolutionTargetKindSkill, "demo", payload); err != nil {
		t.Fatal(err)
	}
	ws := interaction.NewEvolutionBuildWorkspace()
	_, err := interaction.NewEvolutionSkillBuilder(ws).Build(interaction.EvolutionProposal{ID: "p", Kind: interaction.EvolutionTargetKindSkill, Target: "demo"}, interaction.CandidateSnapshot{Target: "demo", Revision: "v1", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRSIResearchUsesModelAndCarriesCandidateIntoCycle(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	var requests []kernel.ModelInvokeRequest
	orch.SetResearchGateway(testResearchGateway{requests: &requests})
	runner := orch.CampaignRunner()
	rec := newSchedulerTestCampaign(t, runner, "space-prod", "improve semantic ranking")
	orch.autoEvolveEnabled.Store(true)
	step, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil || step.Campaign.Phase != string(CampaignPhaseBuild) {
		t.Fatalf("research did not complete: %+v %v", step, err)
	}
	if len(requests) != 1 || requests[0].Purpose != "rsi.campaign.research" || len(requests[0].Tools) == 0 || !strings.Contains(requests[0].Messages[0].Content, rec.Objective) {
		t.Fatalf("incorrect model request: %+v", requests)
	}
	if requests[0].MaxOutputTokens <= 2048 {
		t.Fatalf("research output budget must be raised above the old 2048 ceiling: %+v", requests[0])
	}
	toolNames := make(map[string]bool, len(requests[0].Tools))
	for _, definition := range requests[0].Tools {
		toolNames[definition.Name] = true
	}
	for _, required := range []string{"rsi.target_contract", "rsi.memory_experience", "rsi.draft_write", "rsi.validate_draft"} {
		if !toolNames[required] {
			t.Fatalf("bounded research tool surface missing %q: %+v", required, requests[0].Tools)
		}
	}
	var checkpoint struct {
		Research RSICampaignResearchResult `json:"research"`
	}
	if err := json.Unmarshal([]byte(step.Campaign.CheckpointJSON), &checkpoint); err != nil {
		t.Fatal(err)
	}
	if err := validateResearchResult(rec, checkpoint.Research); err != nil || checkpoint.Research.Model != "test-model" {
		t.Fatalf("research receipt invalid: %+v %v", checkpoint.Research, err)
	}
	second, err := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
	if err != nil || second.Cycle == nil {
		t.Fatalf("candidate cycle failed: %+v %v", second, err)
	}
	if len(requests) != 1 {
		t.Fatalf("building unexpectedly repeated model research: %d", len(requests))
	}
	if second.Cycle.GoalID != rec.GoalID {
		t.Fatalf("cycle changed goal: %+v", second.Cycle)
	}
	candidate, err := orch.evolutionStore.Get(second.Cycle.CandidateID)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := interaction.LoadStrategyConfigFromWorkspace(orch.evolutionWorkspace, candidate.ArtifactRef)
	if err != nil || cfg.VectorWeight != 0.8 || cfg.TopK != 2 {
		t.Fatalf("model candidate was not used: %+v %v", cfg, err)
	}
}

func TestRSIResearchPreservesScopeAndModelErrors(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "scope test")
	original := errors.New("model provider original error")
	if _, err := NewRSICampaignResearchExecutor(orch.evolutionStore, testResearchGateway{err: original})(ctx, rec); !errors.Is(err, original) {
		t.Fatalf("model error lost: %v", err)
	}
	if _, err := NewRSICampaignResearchExecutor(orch.evolutionStore, nil)(ctx, rec); !errors.Is(err, ErrRSICampaignResearchUnavailable) {
		t.Fatalf("missing gateway accepted: %v", err)
	}
	foreign := rec
	foreign.SpaceID = "other-space"
	if _, err := NewRSICampaignResearchExecutor(orch.evolutionStore, testResearchGateway{})(ctx, foreign); !errors.Is(err, ErrRSICampaignResearchUnavailable) {
		t.Fatalf("foreign scope accepted: %v", err)
	}
	bad := testResearchGateway{result: &kernel.ModelInvokeResult{Provider: "test", Model: "test", Text: "{bad"}}
	var syntaxErr *json.SyntaxError
	if _, err := NewRSICampaignResearchExecutor(orch.evolutionStore, bad)(ctx, rec); !errors.As(err, &syntaxErr) || !strings.Contains(err.Error(), "{bad") {
		t.Fatalf("raw model parse error lost: %v", err)
	}
}

func TestRSIResearchSeesOnlyOwningGoalHistory(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "history test")
	other := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-other", "private history")
	for _, trial := range []interaction.EvolutionTrialTrace{{ID: "owned-trial", GoalID: rec.GoalID, CandidateID: "owned-candidate"}, {ID: "foreign-trial", GoalID: other.GoalID, CandidateID: "foreign-candidate"}} {
		if err := orch.evolutionStore.RecordTrialTrace(ctx, trial); err != nil {
			t.Fatal(err)
		}
	}
	var requests []kernel.ModelInvokeRequest
	result, err := NewRSICampaignResearchExecutor(orch.evolutionStore, testResearchGateway{requests: &requests})(ctx, rec)
	if err != nil || len(result.TrialIDs) != 1 || result.TrialIDs[0] != "owned-trial" {
		t.Fatalf("incorrect history: %+v %v", result, err)
	}
	content := requests[0].Messages[0].Content
	if !strings.Contains(content, "owned-trial") || strings.Contains(content, "foreign-trial") {
		t.Fatalf("history scope leaked: %s", content)
	}
}

func TestRSIResearchRejectsTamperedCheckpoint(t *testing.T) {
	rec := RSICampaignRecord{ID: "campaign", GoalID: "goal", SpaceID: "space", TargetKind: "strategy", TargetID: "core.strategy", Objective: "improve"}
	result, err := testResearchResult(rec)
	if err != nil {
		t.Fatal(err)
	}
	result.Payload["topK"] = "99"
	if err := validateResearchResult(rec, result); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("tampered research accepted: %v", err)
	}
}

func TestRSIResearchRejectsRefusalAndInvalidPayload(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "validation")
	for _, tc := range []struct {
		result kernel.ModelInvokeResult
		want   string
	}{
		{kernel.ModelInvokeResult{Refusal: "provider refusal detail"}, "provider refusal detail"},
		{kernel.ModelInvokeResult{Provider: "p", Model: "m", Text: `{"summary":"x","payload":{"vectorWeight":"0.8","keywordWeight":"0.1","recencyWeight":"0.1","topK":"2","write":"true"}}`}, "write"},
		{kernel.ModelInvokeResult{Provider: "p", Model: "m", Text: `{"summary":"x","payload":{"vectorWeight":"0.8"}}`}, "incomplete"},
		{kernel.ModelInvokeResult{Provider: "p", Model: "m", Text: `{"summary":"x","payload":{"vectorWeight":"not-a-number","keywordWeight":"0.1","recencyWeight":"0.1","topK":"2"}}`}, "invalid syntax"},
		{kernel.ModelInvokeResult{Provider: "p", Model: "m", Text: `{"summary":"x","payload":{"vectorWeight":"NaN","keywordWeight":"0.1","recencyWeight":"0.1","topK":"2"}}`}, "must be finite"},
	} {
		_, err := NewRSICampaignResearchExecutor(orch.evolutionStore, testResearchGateway{result: &tc.result})(ctx, rec)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("invalid model result accepted or lost: %v", err)
		}
	}
}

func TestRSIResearchCorruptCheckpointReleasesLease(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "checkpoint error")
	if err := orch.db.Model(&RSICampaignRecord{}).Where("id = ?", rec.ID).Update("checkpoint_json", "{broken").Error; err != nil {
		t.Fatal(err)
	}
	_, err := orch.CampaignRunner().StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{BypassAutoEvolve: true})
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) {
		t.Fatalf("original JSON error was lost: %v", err)
	}
	got := loadSchedulerCampaign(t, orch, rec.ID)
	if got.Status != string(CampaignStatusUnknown) || got.LeaseID != "" || !strings.Contains(got.LastError, "invalid character") {
		t.Fatalf("corrupt checkpoint left lease running: %+v", got)
	}
}

type scriptedResearchGateway struct {
	steps    []*kernel.ModelInvokeResult
	requests *[]kernel.ModelInvokeRequest
	index    int
	err      error
}

func (g *scriptedResearchGateway) InvokeModelGateway(_ context.Context, request kernel.ModelInvokeRequest) (*kernel.ModelInvokeResult, error) {
	if g.requests != nil {
		*g.requests = append(*g.requests, request)
	}
	if g.err != nil {
		return nil, g.err
	}
	if g.index >= len(g.steps) {
		return nil, fmt.Errorf("unexpected research invocation %d", g.index+1)
	}
	step := g.steps[g.index]
	g.index++
	return step, nil
}

type stickyResearchGateway struct {
	result   *kernel.ModelInvokeResult
	requests *[]kernel.ModelInvokeRequest
	calls    int
}

func (g *stickyResearchGateway) InvokeModelGateway(_ context.Context, request kernel.ModelInvokeRequest) (*kernel.ModelInvokeResult, error) {
	if g.requests != nil {
		*g.requests = append(*g.requests, request)
	}
	g.calls++
	return g.result, nil
}

func researchToolCall(id, name, arguments string) kernel.ModelInvokeToolCall {
	return kernel.ModelInvokeToolCall{ID: id, Name: name, Arguments: arguments}
}

func researchCallsResult(calls ...kernel.ModelInvokeToolCall) *kernel.ModelInvokeResult {
	return &kernel.ModelInvokeResult{Provider: "scripted-provider", Model: "scripted-model", ToolCalls: calls}
}

func researchTextResult(text string) *kernel.ModelInvokeResult {
	return &kernel.ModelInvokeResult{Provider: "scripted-provider", Model: "scripted-model", Text: text}
}

func researchToolArguments(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

const r03PluginManifest = `{"schemaVersion":1,"plugin":{"id":"com.example/linecount","name":{"default":"Line Count"},"version":"1.0.0","publisher":{"id":"com.example","displayName":"Example"}},"compatibility":{"minHostVersion":"1.0.0"},"modules":[{"id":"main","name":{"default":"Main"},"runtime":{"adapter":"amitia.javascript","entry":"index.js"},"contributions":[{"id":"count","kind":"tool","adapter":"tool","contractVersion":1,"name":{"default":"Count"},"spec":{"toolId":"file.line.count"}}]},{"id":"util","name":{"default":"Util"},"runtime":{"adapter":"amitia.javascript","entry":"src/util.js"}}],"integrity":{"algorithm":"sha256","contentTreeHash":"test"}}`

// TestRSIResearchBoundedToolLoopBuildsPluginWorkspaceArtifacts 覆盖定向验收：
// Mock 模型多阶段计划 -> 工具查询 -> 草稿产物 -> 结构校验修复，最终产出真实多文件插件工作区产物。
func TestRSIResearchBoundedToolLoopBuildsPluginWorkspaceArtifacts(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	runner := orch.CampaignRunner()
	rec, created, err := runner.EnqueueOpportunitySignal(ctx, RSIOpportunitySignal{
		SpaceID:     "space-r03-plugin",
		TargetKind:  interaction.EvolutionTargetKindPlugin,
		TargetID:    "file.line.count",
		Objective:   "统计文件行数",
		SignalRefs:  []string{"r03-02-pluginloop"},
		Benefit:     0.9,
		Risk:        0.1,
		Cost:        0.2,
		MaxAttempts: 3,
	})
	if err != nil || !created {
		t.Fatalf("enqueue plugin campaign: created=%t err=%v", created, err)
	}
	entry := `exports.activate = async (ctx) => { const { countLines } = require("./src/util.js"); ctx.handlers.bindTool("count", async (input) => ({ count: countLines(input.text) })); };`
	util := `exports.countLines = function countLines(text) { return String(text).split("\n").length; };`
	steps := []*kernel.ModelInvokeResult{
		researchCallsResult(
			researchToolCall("c1", "rsi.target_contract", `{}`),
			researchToolCall("c2", "rsi.memory_experience", `{}`),
		),
		researchCallsResult(
			researchToolCall("c3", "rsi.draft_write", researchToolArguments(t, map[string]string{"path": "manifest.json", "content": r03PluginManifest})),
			researchToolCall("c4", "rsi.draft_write", researchToolArguments(t, map[string]string{"path": "index.js", "content": entry})),
		),
		researchCallsResult(researchToolCall("c5", "rsi.validate_draft", `{}`)),
		researchCallsResult(researchToolCall("c6", "rsi.draft_write", researchToolArguments(t, map[string]string{"path": "src/util.js", "content": util}))),
		researchCallsResult(researchToolCall("c7", "rsi.validate_draft", `{}`)),
		researchTextResult(`{"summary":"新增多文件行数统计插件","plan":["检查契约与历史经验","起草 manifest 与入口","校验发现缺失模块","补齐 src/util.js 并复验"],"payload":{}}`),
	}
	var requests []kernel.ModelInvokeRequest
	gateway := &scriptedResearchGateway{steps: steps, requests: &requests}
	result, err := NewRSICampaignResearchExecutor(orch.evolutionStore, gateway, WithRSIResearchMaxRounds(len(steps)))(ctx, rec)
	if err != nil {
		t.Fatalf("bounded tool loop failed: %v", err)
	}
	if len(requests) != len(steps) {
		t.Fatalf("unexpected invocation count: got %d want %d", len(requests), len(steps))
	}
	callIDs := make(map[string]bool)
	for _, request := range requests {
		for _, message := range request.Messages {
			if message.Role == "tool" && !strings.Contains(message.Content, "budget exhausted") {
				callIDs[message.ToolCallID] = true
			}
		}
	}
	if len(callIDs) != 7 {
		t.Fatalf("tool call accounting mismatch: unique calls=%d want 7", len(callIDs))
	}
	if len(result.Plan) != 4 || !strings.Contains(result.Plan[2], "缺失模块") {
		t.Fatalf("multi-stage plan was not carried into receipt: %+v", result.Plan)
	}
	if strings.TrimSpace(result.Payload["manifestJson"]) == "" || strings.TrimSpace(result.Payload["entryCode"]) == "" || strings.TrimSpace(result.Payload["pluginFiles"]) == "" {
		t.Fatalf("draft artifacts did not merge into payload: %+v", result.Payload)
	}
	extra, err := interaction.ParsePluginCandidateFiles(result.Payload["pluginFiles"])
	if err != nil {
		t.Fatalf("pluginFiles payload invalid: %v", err)
	}
	if string(extra["src/util.js"]) != util {
		t.Fatalf("draft source lost: %q", extra["src/util.js"])
	}
	ws := interaction.NewEvolutionBuildWorkspace()
	proposal := interaction.EvolutionProposal{ID: "prop-r03-02", Kind: interaction.EvolutionTargetKindPlugin, Target: rec.TargetID}
	candidate, err := interaction.NewEvolutionPluginBuilder(ws).Build(proposal, interaction.CandidateSnapshot{Target: rec.TargetID, Revision: "r03-02", Payload: result.Payload})
	if err != nil {
		t.Fatalf("build plugin workspace artifacts: %v", err)
	}
	for _, name := range []string{candidate.ArtifactRef, strings.TrimSuffix(candidate.ArtifactRef, "manifest.json") + "index.js", strings.TrimSuffix(candidate.ArtifactRef, "manifest.json") + "src/util.js"} {
		if data, ok := ws.Read(name); !ok || len(data) == 0 {
			t.Fatalf("workspace artifact missing or empty: %q", name)
		}
	}
	if err := interaction.ValidateCandidateArtifact(ws, candidate); err != nil {
		t.Fatalf("multi-file plugin artifact failed integrity validation: %v", err)
	}
	if snapshot, err := ws.SnapshotPluginCandidate(candidate); err != nil || len(snapshot.Files()) != 3 {
		t.Fatalf("plugin snapshot must bind all three files: files=%v err=%v", snapshot.Files(), err)
	}
	if orch.evolutionStore.Count() != 0 {
		t.Fatalf("research phase must not write candidates into Core store: %d", orch.evolutionStore.Count())
	}
	if len(orch.evolutionWorkspace.Files()) != 0 {
		t.Fatalf("research draft must stay out of the shared build workspace: %v", orch.evolutionWorkspace.Files())
	}
	for _, request := range requests {
		for _, definition := range request.Tools {
			if strings.Contains(definition.Name, "write_settings") || strings.Contains(definition.Name, "delete") {
				t.Fatalf("write-class tool leaked into model surface: %+v", definition)
			}
		}
	}
}

// TestRSIResearchRejectsWriteClassToolsAndUnknownCalls 守住权限边界：
// 自定义写类工具在构造期被拒；运行期未知工具调用被拒绝并作为纠错反馈返回。
func TestRSIResearchRejectsWriteClassToolsAndUnknownCalls(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "permission boundary")
	writeTool := rsiResearchFuncTool{
		name:        "core.write_settings",
		description: "attempted write tool",
		parameters:  map[string]any{},
		class:       RSIResearchToolClass("write"),
		execute: func(context.Context, json.RawMessage) (string, error) {
			return `{"ok":true}`, nil
		},
	}
	if _, err := NewRSICampaignResearchExecutor(orch.evolutionStore, testResearchGateway{}, WithRSIResearchTools(writeTool))(ctx, rec); !errors.Is(err, ErrRSICampaignResearchToolDenied) {
		t.Fatalf("custom write-class tool must be rejected at construction: %v", err)
	}
	var requests []kernel.ModelInvokeRequest
	gateway := &scriptedResearchGateway{steps: []*kernel.ModelInvokeResult{
		researchCallsResult(researchToolCall("x1", "core.delete_everything", `{}`)),
		researchTextResult(`{"summary":"ok","payload":{"vectorWeight":"0.8","keywordWeight":"0.1","recencyWeight":"0.1","topK":"2"}}`),
	}, requests: &requests}
	result, err := NewRSICampaignResearchExecutor(orch.evolutionStore, gateway)(ctx, rec)
	if err != nil {
		t.Fatalf("model recovered from denied tool call but executor failed: %v", err)
	}
	if result.Summary != "ok" {
		t.Fatalf("unexpected recovery result: %+v", result)
	}
	denied := false
	for _, message := range requests[1].Messages {
		if message.Role == "tool" && strings.Contains(message.Content, "unknown tool") {
			denied = true
		}
	}
	if !denied {
		t.Fatalf("denied unknown tool did not reach the model as feedback: %+v", requests[1].Messages)
	}
}

// TestRSIResearchInvalidOutputIsBounded 验证失败修正有界：无效输出不会无限重试。
func TestRSIResearchInvalidOutputIsBounded(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "bounded invalid output")
	var requests []kernel.ModelInvokeRequest
	gateway := &stickyResearchGateway{result: researchTextResult("{bad"), requests: &requests}
	_, err := NewRSICampaignResearchExecutor(orch.evolutionStore, gateway)(ctx, rec)
	if err == nil || !errors.Is(err, ErrRSICampaignResearchOutputInvalid) {
		t.Fatalf("invalid output must terminate with bounded failure: %v", err)
	}
	var syntax *json.SyntaxError
	if !errors.As(err, &syntax) || !strings.Contains(err.Error(), "{bad") {
		t.Fatalf("original JSON syntax error lost: %v", err)
	}
	if len(requests) != rsiResearchDefaultMaxRepairAttempts {
		t.Fatalf("repair attempts must be bounded: got %d want %d", len(requests), rsiResearchDefaultMaxRepairAttempts)
	}
}

// TestRSIResearchToolCallBudgetIsBounded 验证工具调用次数有界，超限落入明确失败态。
func TestRSIResearchToolCallBudgetIsBounded(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "bounded tool budget")
	var requests []kernel.ModelInvokeRequest
	gateway := &stickyResearchGateway{result: researchCallsResult(researchToolCall("loop", "rsi.draft_list", `{}`)), requests: &requests}
	executor := NewRSICampaignResearchExecutor(orch.evolutionStore, gateway,
		WithRSIResearchMaxRounds(8), WithRSIResearchMaxToolCalls(2))
	_, err := executor(ctx, rec)
	if err == nil || !errors.Is(err, ErrRSICampaignResearchBudget) {
		t.Fatalf("tool budget exhaustion must terminate with bounded failure: %v", err)
	}
	if len(requests) > 8 {
		t.Fatalf("rounds escaped their ceiling: %d", len(requests))
	}
	executed := 0
	for _, message := range requests[len(requests)-1].Messages {
		if message.Role == "tool" && !strings.Contains(message.Content, "budget exhausted") {
			executed++
		}
	}
	if executed != 2 {
		t.Fatalf("executed tool calls must respect maxToolCalls: got %d", executed)
	}
}

type fakeResearchAvailableTools struct {
	calls      int
	lastLimit  int
	lastBudget int
	lastQuery  string
	lastSpace  string
}

func (f *fakeResearchAvailableTools) ModelToolsForTask(_ context.Context, scope kernel.InvocationScope, query string, tokenBudget int, limit int) ([]tool.Tool, error) {
	f.calls++
	f.lastLimit = limit
	f.lastBudget = tokenBudget
	f.lastQuery = query
	f.lastSpace = scope.SpaceID
	return []tool.Tool{{Type: "function", Function: tool.Function{Name: "file_line_count", Description: "统计文件行数"}}}, nil
}

// TestRSIResearchAvailableToolsUsesBoundedProvider 验证复用 TaskFacade 的有界检索面，
// limit/token 预算由执行器收敛，且工具目录只在该提供者注入时暴露。
func TestRSIResearchAvailableToolsUsesBoundedProvider(t *testing.T) {
	ctx := context.Background()
	_, orch, _ := setupTestRSIEvalRouter(t)
	rec := newSchedulerTestCampaign(t, orch.CampaignRunner(), "space-prod", "available tools budget")
	provider := &fakeResearchAvailableTools{}
	var requests []kernel.ModelInvokeRequest
	gateway := &scriptedResearchGateway{steps: []*kernel.ModelInvokeResult{
		researchCallsResult(researchToolCall("a1", "rsi.available_tools", researchToolArguments(t, map[string]any{"query": "统计文件行数", "limit": 50}))),
		researchTextResult(`{"summary":"ok","payload":{"vectorWeight":"0.8","keywordWeight":"0.1","recencyWeight":"0.1","topK":"2"}}`),
	}, requests: &requests}
	if _, err := NewRSIResearchExecutorWithAvailableTools(orch.evolutionStore, gateway, provider)(ctx, rec); err != nil {
		t.Fatalf("available tools research failed: %v", err)
	}
	if provider.calls != 1 || provider.lastLimit != 12 || provider.lastBudget != 2048 || provider.lastQuery != "统计文件行数" || provider.lastSpace != rec.SpaceID {
		t.Fatalf("provider budget/scope not bounded correctly: %+v", provider)
	}
	definitions := make(map[string]bool)
	for _, definition := range requests[0].Tools {
		definitions[definition.Name] = true
	}
	if !definitions["rsi.available_tools"] {
		t.Fatalf("available tools tool missing from model surface: %+v", requests[0].Tools)
	}
	visible := false
	for _, message := range requests[1].Messages {
		if message.Role == "tool" && strings.Contains(message.Content, "file_line_count") {
			visible = true
		}
	}
	if !visible {
		t.Fatalf("provider catalog did not reach the model: %+v", requests[1].Messages)
	}
	plain := NewRSICampaignResearchExecutor(orch.evolutionStore, testResearchGateway{})
	plainRequests := make([]kernel.ModelInvokeRequest, 0, 1)
	recorded := &recordingResearchGateway{inner: testResearchGateway{requests: &plainRequests}}
	if _, err := plain(ctx, rec); err != nil {
		t.Fatal(err)
	}
	for _, definition := range recorded.lastRequest.Tools {
		if definition.Name == "rsi.available_tools" {
			t.Fatalf("available tools must not appear without a provider: %+v", definition)
		}
	}
}

type recordingResearchGateway struct {
	inner       testResearchGateway
	lastRequest kernel.ModelInvokeRequest
}

func (g *recordingResearchGateway) InvokeModelGateway(_ context.Context, request kernel.ModelInvokeRequest) (*kernel.ModelInvokeResult, error) {
	g.lastRequest = request
	return g.inner.InvokeModelGateway(context.Background(), request)
}

// NewRSIResearchExecutorWithAvailableTools 是测试辅助构造器，避免与 SetResearchGateway 的默认执行器混淆。
func NewRSIResearchExecutorWithAvailableTools(store *interaction.EvolutionStore, gateway kernel.ModelGatewayPort, provider RSIResearchAvailableTools) RSICampaignResearchFunc {
	return NewRSICampaignResearchExecutor(store, gateway, WithRSIResearchAvailableTools(provider))
}
