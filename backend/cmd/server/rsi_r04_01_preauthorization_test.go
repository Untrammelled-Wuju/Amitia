package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
)

func grantRSIPreAuthorizationForTarget(t *testing.T, orch *rsiOrchestrator, target string, maxBudget int, ttl time.Duration) interaction.PreAuthorization {
	t.Helper()
	preAuth, err := orch.GrantPreAuthorization(context.Background(), RSIPreAuthorizationRequest{
		SpaceID:     "space-prod",
		TargetKind:  "strategy",
		Target:      target,
		Permissions: []string{"strategy.tune"},
		MaxBudget:   maxBudget,
		Scope:       "strategy",
		ExpiresAt:   time.Now().UTC().Add(ttl),
	}, "device-owner-1", "user", "sess-r04-01")
	if err != nil {
		t.Fatalf("授予预授权失败: %v", err)
	}
	return preAuth
}

func r0401StrategyPayload() map[string]string {
	return map[string]string{
		"vectorWeight":  "0.80",
		"keywordWeight": "0.10",
		"recencyWeight": "0.10",
		"topK":          "2",
	}
}

func TestRSIR0401LowRiskPreAuthorizedPromotionAutoApplies(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	preAuth := grantRSIPreAuthorizationForTarget(t, orch, "core.strategy", 100, time.Hour)

	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "preauthorized low risk promotion",
		SourceRevision: "preauth-r1", Payload: r0401StrategyPayload(),
	})
	if code != http.StatusOK {
		t.Fatalf("低风险预授权晋升应成功: code=%d body=%v", code, body)
	}
	if body["promoted"] != true || body["autoPromoted"] != true {
		t.Fatalf("预期自动晋升生效: %v", body)
	}
	if approvalID, _ := body["approvalId"].(string); approvalID != "" || body["waitingApproval"] == true {
		t.Fatalf("自动晋升不得再生成待审批: %v", body)
	}
	if body["preAuthId"] != preAuth.ID {
		t.Fatalf("周期记录必须带预授权 id: %v", body)
	}
	if body["riskLevel"] != "low" || body["decisionSigner"] != rsiTrustedEvolutionSigner {
		t.Fatalf("风险等级与签发主体不正确: %v", body)
	}
	if body["strategyBound"] != true || body["strategyVersion"] != "preauth-r1" {
		t.Fatalf("策略绑定未自动生效: %v", body)
	}
	active, ok := orch.StrategyLoader().Active("core.strategy")
	if !ok || active.Version != "preauth-r1" {
		t.Fatalf("自动晋升后运行时应绑定新版本: ok=%t cfg=%+v", ok, active)
	}
	approvals, err := orch.ListApprovals(context.Background(), "space-prod")
	if err != nil {
		t.Fatal(err)
	}
	if len(approvals) != 0 {
		t.Fatalf("自动晋升不得产生人工审批记录: %+v", approvals)
	}
	list, err := orch.ListPreAuthorizations(context.Background(), "space-prod")
	if err != nil || len(list) != 1 || list[0].ID != preAuth.ID || list[0].Revoked {
		t.Fatalf("预授权台账不正确: %+v %v", list, err)
	}
}

func TestRSIR0401RevokedPreAuthorizationBlocksNewPromotion(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	preAuth := grantRSIPreAuthorizationForTarget(t, orch, "core.strategy", 100, time.Hour)
	if _, err := orch.RevokePreAuthorization(context.Background(), preAuth.ID, "space-prod", "device-owner-1", "user", "用户主动撤销"); err != nil {
		t.Fatalf("撤销预授权失败: %v", err)
	}

	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "revoked preauth must not auto promote",
		SourceRevision: "revoked-r1", Payload: r0401StrategyPayload(),
	})
	if code != http.StatusOK {
		t.Fatalf("撤销后周期应正常返回人工审批入口: code=%d body=%v", code, body)
	}
	if body["promoted"] == true || body["autoPromoted"] == true {
		t.Fatalf("撤销后不得自动晋升: %v", body)
	}
	if body["waitingApproval"] != true || body["approvalId"] == "" {
		t.Fatalf("撤销后必须回落到人工审批: %v", body)
	}
	denial, _ := body["preAuthDeniedReason"].(string)
	if !strings.Contains(denial, "撤销") {
		t.Fatalf("拒绝原因必须说明撤销: %q", denial)
	}
	if active, ok := orch.StrategyLoader().Active("core.strategy"); ok && active.Version == "revoked-r1" {
		t.Fatal("撤销后的候选不得绑定到运行时")
	}
}

func TestRSIR0401ExpiredPreAuthorizationBlocksNewPromotion(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	grantRSIPreAuthorizationForTarget(t, orch, "core.strategy", 100, 20*time.Millisecond)
	time.Sleep(200 * time.Millisecond)

	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "expired preauth must not auto promote",
		SourceRevision: "expired-r1", Payload: r0401StrategyPayload(),
	})
	if code != http.StatusOK {
		t.Fatalf("过期后周期应正常返回人工审批入口: code=%d body=%v", code, body)
	}
	if body["promoted"] == true || body["autoPromoted"] == true || body["waitingApproval"] != true {
		t.Fatalf("过期预授权不得自动晋升: %v", body)
	}
	denial, _ := body["preAuthDeniedReason"].(string)
	if !strings.Contains(denial, "过期") {
		t.Fatalf("拒绝原因必须说明过期: %q", denial)
	}
}

func TestRSIR0401BudgetExceededPreAuthorizationBlocksNewPromotion(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	grantRSIPreAuthorizationForTarget(t, orch, "core.strategy", 1, time.Hour)

	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "budget exceeded preauth",
		SourceRevision: "budget-r1", BudgetCostUnits: 5, Payload: r0401StrategyPayload(),
	})
	if code != http.StatusOK {
		t.Fatalf("超预算周期应正常返回人工审批入口: code=%d body=%v", code, body)
	}
	if body["promoted"] == true || body["autoPromoted"] == true || body["waitingApproval"] != true {
		t.Fatalf("超预算预授权不得自动晋升: %v", body)
	}
	denial, _ := body["preAuthDeniedReason"].(string)
	if !strings.Contains(denial, "预算超限") {
		t.Fatalf("拒绝原因必须说明预算超限: %q", denial)
	}
}

func TestRSIR0401WrongTargetPreAuthorizationBlocksNewPromotion(t *testing.T) {
	router, orch, _ := setupTestRSIEvalRouter(t)
	grantRSIPreAuthorizationForTarget(t, orch, "core.other", 100, time.Hour)

	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/cycle", RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "wrong target preauth",
		SourceRevision: "target-r1", Payload: r0401StrategyPayload(),
	})
	if code != http.StatusOK {
		t.Fatalf("target 不匹配周期应正常返回人工审批入口: code=%d body=%v", code, body)
	}
	if body["promoted"] == true || body["autoPromoted"] == true || body["waitingApproval"] != true {
		t.Fatalf("target 不匹配不得自动晋升: %v", body)
	}
	denial, _ := body["preAuthDeniedReason"].(string)
	if !strings.Contains(denial, "目标不匹配") {
		t.Fatalf("拒绝原因必须说明目标不匹配: %q", denial)
	}
}

func TestRSIR0401WildcardPreAuthorizationUnknownTargetIsHighRisk(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	preAuth := grantRSIPreAuthorizationForTarget(t, orch, interaction.PreAuthorizationWildcard, 100, time.Hour)
	now := time.Now().UTC()
	req := RSIEvolutionCycleRequest{TargetKind: "strategy", TargetID: "unknown.target", Payload: r0401StrategyPayload()}

	_, denial, err := orch.resolvePreAuthorizedEvolution("space-prod", "strategy", "unknown.target", req, 1, now)
	if !errors.Is(err, ErrRSIPreAuthHighRisk) || !strings.Contains(denial, "未知目标") {
		t.Fatalf("通配预授权下未知目标必须判为高风险: denial=%q err=%v", denial, err)
	}
	matched, denial, err := orch.resolvePreAuthorizedEvolution("space-prod", "strategy", "core.strategy", req, 1, now)
	if err != nil || matched.ID != preAuth.ID || denial != "" {
		t.Fatalf("通配预授权对已知目标应命中: matched=%+v denial=%q err=%v", matched, denial, err)
	}
}

func TestRSIR0401IrreversibleHighRiskRequiresApproval(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	grantRSIPreAuthorizationForTarget(t, orch, "core.strategy", 100, time.Hour)

	rec, err := orch.RunEvolutionCycle(context.Background(), RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "irreversible high risk",
		SourceRevision: "high-r1", Explicit: true, SpaceID: "space-prod",
		ApproverID: "device-owner-1", ApproverType: "user",
		Payload:     r0401StrategyPayload(),
		SideEffects: []capability.RecordedSideEffect{{Type: "sandbox_write", Target: "workspace/persistent", Reversible: false}},
	})
	if err != nil {
		t.Fatalf("高风险晋升应返回待审批而非错误: %v", err)
	}
	if rec.Promoted || rec.AutoPromoted || !rec.WaitingApproval {
		t.Fatalf("不可逆副作用不得自动晋升: %+v", rec)
	}
	if rec.RiskLevel != "high" || !strings.Contains(rec.PreAuthDeniedReason, "不可逆") {
		t.Fatalf("风险分类或拒绝原因不正确: level=%s reason=%s", rec.RiskLevel, rec.PreAuthDeniedReason)
	}
	if rec.ApprovalID == "" {
		t.Fatal("高风险晋升必须生成人工审批 id")
	}
}

func TestRSIR0401CandidateCannotGrantPreAuthorization(t *testing.T) {
	_, orch, _ := setupTestRSIEvalRouter(t)
	_, err := orch.GrantPreAuthorization(context.Background(), RSIPreAuthorizationRequest{
		SpaceID: "space-prod", TargetKind: "strategy", Target: "core.strategy",
		Permissions: []string{"strategy.tune"}, MaxBudget: 100, Scope: "strategy",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}, "candidate-1", "candidate", "sess-candidate")
	if !errors.Is(err, ErrRSIPreAuthGrantForbidden) {
		t.Fatalf("候选主体不得授予预授权: %v", err)
	}
	list, listErr := orch.ListPreAuthorizations(context.Background(), "space-prod")
	if listErr != nil || len(list) != 0 {
		t.Fatalf("候选自授权不得留下任何预授权: %+v %v", list, listErr)
	}
	_, revokeErr := orch.RevokePreAuthorization(context.Background(), "missing", "space-prod", "candidate-1", "candidate", "try")
	if !errors.Is(revokeErr, ErrRSIPreAuthGrantForbidden) {
		t.Fatalf("候选主体不得撤销预授权: %v", revokeErr)
	}

	_, cycleErr := orch.RunEvolutionCycle(context.Background(), RSIEvolutionCycleRequest{
		TargetKind: "strategy", TargetID: "core.strategy", Objective: "candidate self approve",
		SourceRevision: "self-r1", Explicit: true, SpaceID: "space-prod",
		ApproverID: "candidate-1", ApproverType: "candidate", Payload: r0401StrategyPayload(),
	})
	if cycleErr == nil || !strings.Contains(cycleErr.Error(), "候选不得自我批准") {
		t.Fatalf("候选自批准晋升必须被拒绝: %v", cycleErr)
	}
}

func TestRSIR0401PreAuthorizationSurvivesRestart(t *testing.T) {
	_, orch, container := setupTestRSIEvalRouter(t)
	preAuth := grantRSIPreAuthorizationForTarget(t, orch, "core.strategy", 100, time.Hour)

	restarted := newRSIOrchestrator(orch.db, nil, nil, nil, nil, nil, nil, nil, nil, container)
	restarted.WireProductionEvaluator()
	list, err := restarted.ListPreAuthorizations(context.Background(), "space-prod")
	if err != nil || len(list) != 1 || list[0].ID != preAuth.ID || list[0].Digest != preAuth.Digest {
		t.Fatalf("预授权未随状态持久化恢复: %+v %v", list, err)
	}
}
