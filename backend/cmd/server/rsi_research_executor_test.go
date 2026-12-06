package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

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
	if len(requests) != 1 || requests[0].Purpose != "rsi.campaign.research" || len(requests[0].Tools) != 0 || !strings.Contains(requests[0].Messages[0].Content, rec.Objective) {
		t.Fatalf("incorrect model request: %+v", requests)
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
