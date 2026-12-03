package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

func setupTestRSIEvalRouter(t *testing.T) (*gin.Engine, *rsiOrchestrator, *extensionkernel.Container) {
	t.Helper()
	t.Chdir(t.TempDir())
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi_p04.db"))
	toolReg := capability.NewToolRegistry()
	provReg := capability.NewProviderRegistry()
	container := &extensionkernel.Container{
		ToolRegistry:        toolReg,
		CapabilityProviders: provReg,
	}
	orch := newRSIOrchestrator(db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	orch.WireRuntimeConsumers()
	orch.WireProductionEvaluator()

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
	registerRSIRoutes(router.Group("/api"), &AppServices{RSIRuntime: orch, KernelContainer: container})
	return router, orch, container
}

func TestRSIP04ProductionEvaluationTrustedApprovalAndRealBindingRollback(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)

	code, badBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "bad keyword heavy weights should fail benchmark",
		SourceRevision: "r0-bad",
		Payload: map[string]string{
			"vectorWeight":  "0.05",
			"keywordWeight": "0.90",
			"recencyWeight": "0.05",
			"topK":          "2",
		},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(badBody["error"]), "hard gate failed") {
		t.Fatalf("expected bad strategy weights to fail hard gate, got code=%d body=%v", code, badBody)
	}

	code, forgedBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind:     "strategy",
		TargetID:       "core.strategy",
		Objective:      "reject candidate self approval",
		SourceRevision: "r1",
		ApproverType:   "candidate",
		Payload: map[string]string{
			"vectorWeight":  "0.80",
			"keywordWeight": "0.10",
			"recencyWeight": "0.10",
			"topK":          "2",
		},
	})
	if code != http.StatusForbidden {
		t.Fatalf("expected candidate self-approve rejection 403, got %d %v", code, forgedBody)
	}

	for _, rev := range []struct {
		rev string
		vec string
	}{{"r1", "0.80"}, {"r2", "0.90"}} {
		code, waitBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
			TargetKind:     "strategy",
			TargetID:       "core.strategy",
			Objective:      "tune vector weight " + rev.rev,
			SourceRevision: rev.rev,
			Payload: map[string]string{
				"vectorWeight":  rev.vec,
				"keywordWeight": "0.05",
				"recencyWeight": "0.05",
				"topK":          "2",
			},
		})
		if code != http.StatusOK || waitBody["waitingApproval"] != true || waitBody["promoted"] == true {
			t.Fatalf("expected waitingApproval cycle for %s, got code=%d body=%v", rev.rev, code, waitBody)
		}
		approvalID, _ := waitBody["approvalId"].(string)
		if approvalID == "" {
			t.Fatalf("expected non-empty approvalId for %s", rev.rev)
		}

		code, decBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/approvals/"+approvalID+"/decision", map[string]any{"approved": true})
		if code != http.StatusOK {
			t.Fatalf("expected approval promote success for %s, got code=%d body=%v", rev.rev, code, decBody)
		}
		promoCycle, _ := decBody["promotedCycle"].(map[string]any)
		if promoCycle["promoted"] != true || promoCycle["strategyBound"] != true || promoCycle["strategyVersion"] != rev.rev {
			t.Fatalf("expected promoted and strategyBound=%s, got %v", rev.rev, promoCycle)
		}
	}

	activeCfg, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || activeCfg.Version != "r2" {
		t.Fatalf("expected active strategy loader bound to r2, got ok=%t cfg=%+v", ok, activeCfg)
	}

	obsResp, err := orch.RecordProductionSample(context.Background(), RSIObserveRequest{
		ProviderID: "core.strategy",
		Samples: []promotioncore.Observation{
			{Success: false, Errored: true, Crashed: true, LatencyMs: 900},
			{Success: false, Errored: true, Crashed: true, LatencyMs: 950},
		},
	})
	if err != nil {
		t.Fatalf("RecordProductionSample failed: %v", err)
	}
	if !obsResp.AutoRolledBack {
		t.Fatalf("expected crash regression to trigger auto rollback, got %+v", obsResp)
	}
	rolledCfg, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || rolledCfg.Version != "r1" {
		t.Fatalf("expected strategy loader auto-rolled back to r1, got ok=%t cfg=%+v", ok, rolledCfg)
	}
}

func TestRSIP03ProductionAcquireCapabilityWorkflowAndExistingReuse(t *testing.T) {
	router, orch, container := setupTestRSIEvalRouter(t)

	if err := container.ToolRegistry.Register(context.Background(), capability.ToolDefinition{
		ID:          "weather.existing",
		Name:        "weather.existing",
		Description: "Existing weather lookup tool",
	}); err != nil {
		t.Fatalf("register existing tool failed: %v", err)
	}

	code, reuseBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/capability/acquire", RSIAcquireCapabilityRequest{
		Name:       "weather_dup",
		Capability: "weather.existing",
	})
	if code != http.StatusOK || reuseBody["reusedExisting"] != true {
		t.Fatalf("expected existing capability reuse, got code=%d body=%v", code, reuseBody)
	}

	_, failWfErr := orch.AcquireCapability(context.Background(), RSIAcquireCapabilityRequest{
		Namespace:  "acme",
		Name:       "brokenwf",
		Version:    "1.0.0",
		Capability: "doc.pipe",
		EntryCode:  `export function run(input) { return JSON.stringify(input); }`,
		Workflow: []acquisition.WorkflowNode{
			{ID: "step1", Tool: "doc.pipe", Effect: acquisition.WorkflowRead},
			{ID: "step2", Tool: "doc.pipe", DependsOn: []string{"step1"}, Effect: acquisition.WorkflowRead},
		},
		WorkflowInvoker: acquisition.NodeInvokerFunc(func(_ context.Context, node acquisition.WorkflowNode) (string, error) {
			if node.ID == "step2" {
				return "", fmt.Errorf("downstream parser crashed on payload")
			}
			return `{"parsed":true}`, nil
		}),
	})
	if failWfErr == nil || !strings.Contains(failWfErr.Error(), "downstream parser crashed") {
		t.Fatalf("expected exact failing node error, got %v", failWfErr)
	}

	var observedUpstream string
	res, err := orch.AcquireCapability(context.Background(), RSIAcquireCapabilityRequest{
		Namespace:    "acme",
		Name:         "translator",
		Version:      "1.0.0",
		Capability:   "text.translate",
		Description:  "Translate text safely",
		ManifestJSON: `{"schemaVersion":1,"identity":{"namespace":"acme","name":"translator","version":"1.0.0"}}`,
		EntryCode:    `export function run(input) { return JSON.stringify({ok:true, input}); }`,
		Permissions:  []acquisition.CapabilityRequest{{Permission: "file.read", Scope: "candidate", Resource: "plugins-code/translator/glossary.json"}},
		Workflow: []acquisition.WorkflowNode{
			{ID: "extract", Tool: "text.translate", Effect: acquisition.WorkflowRead},
			{ID: "format", Tool: "text.translate", DependsOn: []string{"extract"}, Effect: acquisition.WorkflowRead},
		},
		HarnessInvoker: acquisition.HarnessInvokerFunc(func(_ context.Context, input []byte) ([]byte, error) {
			var payload map[string]any
			_ = json.Unmarshal(input, &payload)
			if node, _ := payload["node"].(string); node == "format" {
				up, _ := payload["upstream"].(map[string]any)
				observedUpstream, _ = up["extract"].(string)
			}
			return []byte(fmt.Sprintf(`{"echo":%q}`, string(input))), nil
		}),
	})
	if err != nil {
		t.Fatalf("expected production AcquireCapability + workflow to succeed, got %v", err)
	}
	if !res.RegisteredInKernel || res.ReplaySteps != 2 || observedUpstream == "" {
		t.Fatalf("expected registered kernel + upstream propagation across 2 steps, got res=%+v upstream=%q", res, observedUpstream)
	}
	if defs := container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID("text.translate")); len(defs) == 0 {
		t.Fatal("expected text.translate registered in CapabilityProviders")
	}
}
