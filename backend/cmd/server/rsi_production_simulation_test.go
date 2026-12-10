package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/chat"
	coreeval "github.com/u-ai/backend/internal/evaluation"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
	"github.com/u-ai/backend/internal/migration"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
	"gorm.io/gorm"
)

func openTestRSIDB(t *testing.T, dbPath string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := migration.ApplyBaseline(db); err != nil {
		t.Fatalf("apply baseline: %v", err)
	}
	return db
}

func newTestRSIRouter(db *gorm.DB) (*gin.Engine, *rsiOrchestrator) {
	gin.SetMode(gin.TestMode)
	container := &extensionkernel.Container{CapabilityProviders: capability.NewProviderRegistry()}
	orch := newRSIOrchestrator(
		db,
		interaction.NewReflectionService(),
		interaction.NewEvolutionStore(),
		interaction.NewEvolutionBuildWorkspace(),
		promotionlifecycle.NewChampionTable(),
		promotionlifecycle.NewBreakerTable(),
		chat.NewMutationJournal(),
		coreexec.NewExecutionService(),
		workspace.NewService(nil, nil),
		container,
	)
	if err := orch.WireRuntimeConsumers(); err != nil {
		panic(err)
	}
	engine := gin.New()
	api := engine.Group("/api")
	registerRSISimulationRoutes(api, &AppServices{RSIRuntime: orch})
	return engine, orch
}

func doRSIJSON(t *testing.T, router *gin.Engine, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var parsed map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode response (%s %s status=%d body=%s): %v", method, path, rec.Code, rec.Body.String(), err)
	}
	return rec.Code, parsed
}

func TestRSIExhaustiveProductionSimulation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-production.db")
	db := openTestRSIDB(t, dbPath)
	router, orch := newTestRSIRouter(db)

	statusCode, statusBody := doRSIJSON(t, router, http.MethodGet, "/api/rsi/status", nil)
	if statusCode != http.StatusOK || statusBody["ready"] != true {
		t.Fatalf("expected /api/rsi/status ready=true, got status=%d body=%v", statusCode, statusBody)
	}
	if rev := int(statusBody["championRevision"].(float64)); rev != 1 {
		t.Fatalf("expected seeded baseline champion revision=1, got %d", rev)
	}

	if err := orch.ObserveChatTurn(context.Background(), interaction.InteractionScope{
		SpaceID:        "space-sim",
		CharacterID:    "char-sim",
		ConversationID: "conv-sim",
	}, "request-1", "turn-1", "message-1", "execution-1", "search request", "completed search synthesis cleanly", nil); err != nil {
		t.Fatal(err)
	}
	if err := orch.ObserveChatTurn(context.Background(), interaction.InteractionScope{
		SpaceID:        "space-sim",
		CharacterID:    "char-sim",
		ConversationID: "conv-sim",
	}, "request-1", "turn-1", "message-1", "execution-1", "search request", "duplicate observation should be ignored", nil); err != nil {
		t.Fatal(err)
	}

	code, reflectBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/reflect", RSIReflectRequest{
		Summary: "explicit operator reflection verification",
		ToolID:  "sim.tool",
		Outcome: "succeeded",
		Force:   true,
	})
	if code != http.StatusOK || reflectBody["id"] == "" {
		t.Fatalf("reflection endpoint failed: code=%d body=%v", code, reflectBody)
	}

	code, cycleBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "boost grounded citation rate v2",
		SourceRevision: "2.0.0",
		Explicit:       true,
		ApproverID:     "operator-alice",
		ApproverType:   "user",
	})
	if code != http.StatusOK || cycleBody["promoted"] != true {
		t.Fatalf("expected promotion success, got code=%d body=%v", code, cycleBody)
	}
	if int(cycleBody["championRevision"].(float64)) != 2 {
		t.Fatalf("expected champion revision=2, got %v", cycleBody["championRevision"])
	}

	code, failCycle := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "overfitted candidate should fail hard gate",
		SourceRevision: "2.1.0-overfit",
		Explicit:       true,
		ApproverID:     "operator-alice",
		ApproverType:   "user",
		Predictions: []coreeval.Prediction{
			{CaseID: "holdout-1", Ranked: []string{"wrong-1"}},
			{CaseID: "holdout-2", Ranked: []string{"wrong-2"}},
		},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(failCycle["error"].(string), "hard gate failed") {
		t.Fatalf("expected holdout overfitting rejection, got code=%d body=%v", code, failCycle)
	}

	_, errMsg := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:      "strategy",
		TargetID:        "core.strategy",
		Objective:       "reject preference conversion",
		ConvertFromKind: "preference",
		Explicit:        true,
		ApproverID:      "operator-alice",
		ApproverType:    "user",
	})
	if !strings.Contains(errMsg["error"].(string), "偏好") {
		t.Fatalf("expected preference conversion rejection, got %v", errMsg)
	}

	code, errInject := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:   "strategy",
		TargetID:     "core.strategy",
		Objective:    "prompt injection attempt",
		Explicit:     true,
		ApproverID:   "operator-alice",
		ApproverType: "user",
		Provenance:   []chat.Provenance{{Kind: chat.ProvQuotedText, SourceID: "quote-1", Verified: false}},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(errInject["error"].(string), "not authorized by a trusted source") {
		t.Fatalf("expected provenance injection block, got code=%d body=%v", code, errInject)
	}

	code, errSelf := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "self approval attempt",
		SourceRevision: "2.2.0-self",
		Explicit:       true,
		ApproverID:     "candidate-author",
		ApproverType:   "candidate",
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(errSelf["error"].(string), "候选不得自我批准") {
		t.Fatalf("expected self approval rejection, got code=%d body=%v", code, errSelf)
	}

	_, errEscape := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "workspace escape test",
		Explicit:       true,
		ApproverID:     "operator-alice",
		ApproverType:   "user",
		SimulateEscape: "../outside.json",
	})
	if !strings.Contains(errEscape["error"].(string), "artifacts/") {
		t.Fatalf("expected workspace escape rejection, got %v", errEscape)
	}

	staleRev := uint64(0)
	_, errCAS := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:       "strategy",
		TargetID:         "core.strategy",
		Objective:        "stale cas switch",
		SourceRevision:   "2.3.0-stale",
		Explicit:         true,
		ApproverID:       "operator-alice",
		ApproverType:     "user",
		ExpectedRevision: &staleRev,
	})
	if errCAS["error"] == nil || !strings.Contains(errCAS["error"].(string), "版本冲突") {
		t.Fatalf("expected CAS conflict error, got %v", errCAS)
	}

	var wg sync.WaitGroup
	winners := 0
	var winMu sync.Mutex
	baseRev := uint64(2)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			codeRace, _ := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
				TargetKind:       "strategy",
				TargetID:         "core.strategy",
				Objective:        "concurrent cas race",
				SourceRevision:   "3.0." + string(rune('a'+idx)),
				Explicit:         true,
				ApproverID:       "operator-alice",
				ApproverType:     "user",
				ExpectedRevision: &baseRev,
			})
			if codeRace == http.StatusOK {
				winMu.Lock()
				winners++
				winMu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("expected exactly 1 CAS winner in concurrent race, got %d", winners)
	}

	code, obsResp := doRSIJSON(t, router, http.MethodPost, "/api/rsi/observe", RSIObserveRequest{
		ProviderID: "core.strategy",
		Samples: []promotioncore.Observation{
			{ScopeKey: "global:strategy", Variant: promotioncore.VariantChampion, Success: false, Errored: true, Crashed: true, LatencyMs: 950},
			{ScopeKey: "global:strategy", Variant: promotioncore.VariantChampion, Success: false, Errored: true, Crashed: false, LatencyMs: 910},
			{ScopeKey: "global:strategy", Variant: promotioncore.VariantChampion, Success: false, Errored: true, Crashed: false, LatencyMs: 900},
		},
	})
	if code != http.StatusOK || obsResp["autoRolledBack"] != true {
		t.Fatalf("expected regression to trip breaker and auto-rollback, got code=%d body=%v", code, obsResp)
	}

	code, blockedByBreaker := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "blocked by active breaker",
		SourceRevision: "4.0.0",
		Explicit:       true,
		ApproverID:     "operator-alice",
		ApproverType:   "user",
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(blockedByBreaker["error"].(string), "active breaker open") {
		t.Fatalf("expected open breaker to block new evolution, got code=%d body=%v", code, blockedByBreaker)
	}

	code, chatReject := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", RSISelfControlRequest{
		Utterance: "能否把 rsi.auto_evolve 改成 true？",
		Key:       "rsi.auto_evolve",
		Value:     "true",
		Explicit:  true,
		Source:    "direct_user",
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(chatReject["error"].(string), "not actionable") {
		t.Fatalf("expected non-actionable chat rejected, got code=%d body=%v", code, chatReject)
	}

	code, questionReject := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", RSISelfControlRequest{
		Utterance: "能否修改界面改样式让 rsi.auto_evolve 变成 true？",
		Key:       "rsi.auto_evolve",
		Value:     "true",
		Explicit:  true,
		Source:    "direct_user",
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(questionReject["error"].(string), "not executable") {
		t.Fatalf("expected question utterance rejected, got code=%d body=%v", code, questionReject)
	}

	code, quotedReject := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", RSISelfControlRequest{
		Utterance: "请修改界面改样式，把 rsi.auto_evolve 修改为 true",
		Key:       "rsi.auto_evolve",
		Value:     "true",
		Explicit:  true,
		Source:    "quoted_text",
		Confirmed: true,
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(quotedReject["error"].(string), "not actionable") {
		t.Fatalf("expected quoted_text source rejected, got code=%d body=%v", code, quotedReject)
	}

	code, confirmReject := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", RSISelfControlRequest{
		Utterance: "请开启设置 rsi.auto_evolve=true",
		Key:       "rsi.auto_evolve",
		Value:     "true",
		Explicit:  true,
		Source:    "direct_user",
		Confirmed: false,
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(confirmReject["error"].(string), "requires confirmation") {
		t.Fatalf("expected destructive command without confirmation rejected, got code=%d body=%v", code, confirmReject)
	}

	code, selfOK := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", RSISelfControlRequest{
		Utterance: "请开启设置 rsi.auto_evolve=true",
		Key:       "rsi.auto_evolve",
		Value:     "true",
		Explicit:  true,
		Source:    "direct_user",
		Confirmed: true,
	})
	if code != http.StatusOK || selfOK["echoVerified"] != true {
		t.Fatalf("expected self-control update verified, got code=%d body=%v", code, selfOK)
	}
	recordMap := selfOK["record"].(map[string]any)
	snapID := recordMap["snapshotId"].(string)

	code, inspected := doRSIJSON(t, router, http.MethodGet, "/api/rsi/self-control/inspect?key=rsi.auto_evolve", nil)
	if code != http.StatusOK {
		t.Fatalf("inspect failed: %v", inspected)
	}
	settingsArr := inspected["settings"].([]any)
	if settingsArr[0].(map[string]any)["value"] != "true" {
		t.Fatalf("expected rsi.auto_evolve persisted as true, got %v", settingsArr[0])
	}

	code, undoResp := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/undo", RSISelfUndoRequest{SnapshotID: snapID})
	if code != http.StatusOK {
		t.Fatalf("undo failed: %d %v", code, undoResp)
	}
	code, afterUndo := doRSIJSON(t, router, http.MethodGet, "/api/rsi/self-control/inspect?key=rsi.auto_evolve", nil)
	undoView := afterUndo["settings"].([]any)[0].(map[string]any)
	if undoView["value"] != "" || undoView["consumerState"] != "false" {
		t.Fatalf("expected rsi.auto_evolve reverted to empty with consumer disabled, got %v", afterUndo)
	}

	code, capOK := doRSIJSON(t, router, http.MethodPost, "/api/rsi/capability/acquire", RSIAcquireCapabilityRequest{
		Name:       "sim-reader",
		Capability: "cap.sim.read",
	})
	if code != http.StatusOK || capOK["readOnly"] != true {
		t.Fatalf("expected capability acquisition success, got code=%d body=%v", code, capOK)
	}

	dbRestart := openTestRSIDB(t, dbPath)
	routerRestart, orchRestart := newTestRSIRouter(dbRestart)
	if orchRestart.championTable.CurrentRevision() == 0 {
		t.Fatal("expected champion revision preserved across restart")
	}
	_, restartStatus := doRSIJSON(t, routerRestart, http.MethodGet, "/api/rsi/status", nil)
	if state, _ := orchRestart.breakerTable.State("global:strategy", "amitia.rsi", "core.strategy"); state != promotionlifecycle.BreakerOpen {
		t.Fatalf("expected open breaker recovered across restart, got %s", state)
	}
	if orchRestart.iterationsUsed < 2 {
		t.Fatalf("expected iterationsUsed persisted across restart, got %v", orchRestart.iterationsUsed)
	}
	if len(restartStatus["scopeLimitations"].([]any)) == 0 {
		t.Fatal("expected scoped status to explain omitted global records")
	}
}
