package business

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

func c13AuthorizedRequest(t *testing.T, engine *Engine) Request {
	t.Helper()
	request := Request{SpaceID: "core", DeviceID: "a", CoreID: "core", RoleID: "role", RequestID: "m13-scope"}
	view, err := engine.Query(t.Context(), request, coordination.DataQuery{Management: true, ResourceKind: "memory"})
	if err != nil {
		t.Fatalf("读取管理范围失败: %v", err)
	}
	request.ExpectedScope = &view.Scope
	return request
}

func c13CreateMemory(t *testing.T, engine *Engine, request Request, requestID, key, value, memoryType string) coordination.Resource {
	t.Helper()
	request.RequestID = requestID
	response, err := engine.ManageOwnedMemory(t.Context(), request, MemoryManagementInput{Action: "create", Key: key, Value: value, MemoryType: memoryType, Importance: 7, RetentionLevel: 3})
	if err != nil {
		t.Fatalf("创建记忆失败: %v", err)
	}
	if len(response.Resources) == 0 {
		t.Fatal("创建的记忆为空")
	}
	for _, resource := range response.Resources {
		if resource.Kind == "memory" {
			return resource
		}
	}
	t.Fatalf("创建结果缺少记忆资源: %+v", response.Resources)
	return coordination.Resource{}
}

func c13EditMemory(t *testing.T, engine *Engine, request Request, requestID, id string, revision int64, changes map[string]json.RawMessage) error {
	t.Helper()
	request.RequestID = requestID
	_, err := engine.Edit(t.Context(), request, EditRequest{RequestID: requestID, Kind: "memory", ID: id, ExpectedRevision: revision, ExpectedScope: request.ExpectedScope, RoleID: "role", Changes: changes})
	return err
}

func c13Memory(t *testing.T, db *sql.DB, id string) (coordination.Resource, map[string]json.RawMessage) {
	t.Helper()
	resource, err := coordination.NewOwnershipStore(db, "a").Get(t.Context(), "memory", id)
	if err != nil {
		t.Fatalf("读取记忆失败: %v", err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(resource.Body, &document); err != nil {
		t.Fatalf("解析记忆失败: %v", err)
	}
	return *resource, document
}

func c13MemoryContent(t *testing.T, document map[string]json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var content map[string]json.RawMessage
	if err := json.Unmarshal(document["content"], &content); err != nil {
		t.Fatalf("解析记忆内容失败: %v", err)
	}
	return content
}

func TestM13S04StateTableCoversAllStates(t *testing.T) {
	if len(MemoryVerifyStates) != 6 {
		t.Fatalf("验证状态数量=%d", len(MemoryVerifyStates))
	}
	for _, state := range MemoryVerifyStates {
		if MemoryVerifyLabel(state) == "" || MemoryVerifyLabel(state) == string(state) {
			t.Fatalf("状态缺少中文标签: %s", state)
		}
		if _, ok := memoryVerifyTransitions[state]; !ok {
			t.Fatalf("状态缺少转移表: %s", state)
		}
	}
	allowed, rejected := 0, 0
	for _, previous := range MemoryVerifyStates {
		for _, target := range MemoryVerifyStates {
			decision := EvaluateMemoryVerification(MemoryVerifyInput{Current: string(previous), Target: string(target), MemoryType: EvolutionStrategyMemoryType, Now: time.Now()})
			if decision.Previous != previous {
				t.Fatalf("原状态解析错误: %s %+v", previous, decision)
			}
			if decision.Allowed {
				allowed++
				if decision.Status != target {
					t.Fatalf("放行后状态错误: %s -> %s 得到 %s", previous, target, decision.Status)
				}
				continue
			}
			rejected++
			if !strings.Contains(decision.Reason, "验证状态不能从") {
				t.Fatalf("拒绝原因不是状态转移说明: %s -> %s %q", previous, target, decision.Reason)
			}
		}
	}
	if allowed < 6 || rejected < 6 {
		t.Fatalf("转移表判定失衡 allowed=%d rejected=%d", allowed, rejected)
	}
}

func TestM13S04UnverifiedToVerifiedAllowed(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s04-verify-create", "学习方式", "先做最小闭环", EvolutionStrategyMemoryType)
	if err := c13EditMemory(t, engine, request, "m13-s04-verify", row.ID, row.Revision, map[string]json.RawMessage{"verifiedStatus": body("verified")}); err != nil {
		t.Fatalf("未验证转已验证被拒绝: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 2 {
		t.Fatalf("版本未推进: %d", resource.Revision)
	}
	content := c13MemoryContent(t, document)
	if MemoryText(document, "verifiedStatus") != "verified" || MemoryText(content, "verifiedStatus") != "verified" {
		t.Fatalf("状态未落库: %+v", document)
	}
	if !strings.Contains(string(document["allowContextUse"]), "true") {
		t.Fatalf("已验证策略未放行上下文使用: %s", document["allowContextUse"])
	}
}

func TestM13S04IllegalTransitionRejectedNoWrite(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s04-illegal-create", "复盘节奏", "每周复盘一次", EvolutionStrategyMemoryType)
	if err := c13EditMemory(t, engine, request, "m13-s04-illegal-verify", row.ID, 1, map[string]json.RawMessage{"verifiedStatus": body("verified")}); err != nil {
		t.Fatal(err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s04-illegal-invalidate", row.ID, 2, map[string]json.RawMessage{"verifiedStatus": body("invalidated"), "correctionReason": body("用户撤销该策略")}); err != nil {
		t.Fatal(err)
	}
	err := c13EditMemory(t, engine, request, "m13-s04-illegal-dispute", row.ID, 3, map[string]json.RawMessage{"verifiedStatus": body("disputed")})
	if err == nil {
		t.Fatal("已失效转有争议被接受")
	}
	if !strings.Contains(err.Error(), "验证状态不能从已失效转为有争议") {
		t.Fatalf("拒绝原因不符合预期: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 3 {
		t.Fatalf("非法转移落库: revision=%d", resource.Revision)
	}
	if MemoryText(document, "verifiedStatus") != "invalidated" {
		t.Fatalf("非法转移改写状态: %s", MemoryText(document, "verifiedStatus"))
	}
}

func TestM13S04CounterEvidenceRejectsVerified(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s04-counter-create", "沟通风格", "先共情再给建议", EvolutionStrategyMemoryType)
	err := c13EditMemory(t, engine, request, "m13-s04-counter", row.ID, 1, map[string]json.RawMessage{"verifiedStatus": body("verified"), "counterEvidenceIds": body([]string{"memory/反例-1"})})
	if err == nil {
		t.Fatal("存在反例证据仍确认策略")
	}
	if !strings.Contains(err.Error(), "存在反例证据") {
		t.Fatalf("拒绝原因不符合预期: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 1 || MemoryText(document, "verifiedStatus") != "" {
		t.Fatalf("反例拒绝仍然落库: revision=%d document=%+v", resource.Revision, document)
	}
	decision := EvaluateMemoryVerification(MemoryVerifyInput{Current: "unverified", Target: "verified", MemoryType: EvolutionStrategyMemoryType, CounterEvidenceIDs: []string{"memory/反例-1", "memory/反例-1"}, Now: time.Now()})
	if decision.Allowed || decision.Status != MemoryVerifyDisputed || len(decision.CounterEvidence) != 1 {
		t.Fatalf("反例判定错误: %+v", decision)
	}
}

func TestM13S04GraphContradictsRejectsVerified(t *testing.T) {
	decision := c13VerifyDecision("verified", "verified", []string{"graph/contradicts-7"})
	if decision.Allowed {
		t.Fatal("图谱反例仍然放行确认")
	}
	if decision.Status != MemoryVerifyDisputed || len(decision.CounterEvidence) != 1 || decision.CounterEvidence[0] != "graph/contradicts-7" {
		t.Fatalf("图谱反例未记录: %+v", decision)
	}
	if !strings.Contains(decision.Reason, "反例") {
		t.Fatalf("图谱反例原因不符合预期: %s", decision.Reason)
	}
}

func c13VerifyDecision(current, target string, contradictions []string) MemoryVerifyDecision {
	return EvaluateMemoryVerification(MemoryVerifyInput{Current: current, Target: target, MemoryType: EvolutionStrategyMemoryType, GraphContradictions: contradictions, Now: time.Now()})
}

func TestM13S04ExpiredStrategyCannotVerify(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s04-expire-create", "运动计划", "每周三次力量训练", EvolutionStrategyMemoryType)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	if err := c13EditMemory(t, engine, request, "m13-s04-expire-set", row.ID, 1, map[string]json.RawMessage{"expiresAt": body(past)}); err != nil {
		t.Fatal(err)
	}
	err := c13EditMemory(t, engine, request, "m13-s04-expire-verify", row.ID, 2, map[string]json.RawMessage{"verifiedStatus": body("verified")})
	if err == nil {
		t.Fatal("过期策略仍被确认")
	}
	if !strings.Contains(err.Error(), "已过期") {
		t.Fatalf("拒绝原因不符合预期: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 2 || MemoryText(document, "verifiedStatus") != "" {
		t.Fatalf("过期拒绝仍然落库: revision=%d document=%+v", resource.Revision, document)
	}
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	decision := EvaluateMemoryVerification(MemoryVerifyInput{Current: "unverified", Target: "verified", MemoryType: EvolutionStrategyMemoryType, ValidToUtc: future, Now: time.Now()})
	if !decision.Allowed {
		t.Fatalf("未过期策略被拒绝: %+v", decision)
	}
}

func TestM13S04CorrectionDisputeVerifyChain(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s04-chain-create", "作息", "十二点前睡", EvolutionStrategyMemoryType)
	if err := c13EditMemory(t, engine, request, "m13-s04-chain-correct", row.ID, 1, map[string]json.RawMessage{"content": body(map[string]any{"value": "十一点前睡", "memoryType": EvolutionStrategyMemoryType, "importance": 8}), "correctionReason": body("用户更正作息")}); err != nil {
		t.Fatalf("更正被拒绝: %v", err)
	}
	if _, document := c13Memory(t, db, row.ID); MemoryText(document, "verifiedStatus") != "user_corrected" {
		t.Fatalf("更正后状态=%s", MemoryText(document, "verifiedStatus"))
	}
	if err := c13EditMemory(t, engine, request, "m13-s04-chain-dispute", row.ID, 2, map[string]json.RawMessage{"verifiedStatus": body("disputed"), "correctionReason": body("用户质疑该策略")}); err != nil {
		t.Fatalf("用户更正转有争议被拒绝: %v", err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s04-chain-verify", row.ID, 3, map[string]json.RawMessage{"verifiedStatus": body("verified")}); err != nil {
		t.Fatalf("有争议转已验证被拒绝: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 4 || MemoryText(document, "verifiedStatus") != "verified" {
		t.Fatalf("链式转移失败: revision=%d status=%s", resource.Revision, MemoryText(document, "verifiedStatus"))
	}
}

func TestM13S04PreferenceUnaffectedByStateMachine(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s04-preference-create", "饮品", "喜欢乌龙茶", string(MemoryTypePreference))
	if err := c13EditMemory(t, engine, request, "m13-s04-preference-verify", row.ID, 1, map[string]json.RawMessage{"verifiedStatus": body("verified")}); err != nil {
		t.Fatal(err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s04-preference-invalidate", row.ID, 2, map[string]json.RawMessage{"verifiedStatus": body("invalidated")}); err != nil {
		t.Fatal(err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s04-preference-dispute", row.ID, 3, map[string]json.RawMessage{"verifiedStatus": body("disputed")}); err != nil {
		t.Fatalf("普通偏好被状态机拒绝: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 4 || MemoryText(document, "verifiedStatus") != "disputed" {
		t.Fatalf("普通偏好状态异常: revision=%d status=%s", resource.Revision, MemoryText(document, "verifiedStatus"))
	}
	decision := EvaluateMemoryVerification(MemoryVerifyInput{Current: "invalidated", Target: "disputed", MemoryType: string(MemoryTypePreference), Now: time.Now()})
	if !decision.Allowed || decision.Applicable {
		t.Fatalf("普通偏好适用条件判定错误: %+v", decision)
	}
	if !MemoryVerificationApplicable(EvolutionStrategyMemoryType, "") || MemoryVerificationApplicable(string(MemoryTypePreference), "") {
		t.Fatal("策略适用条件判定错误")
	}
}

func TestM13S10EnumAcceptsInvalidated(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s10-invalidated-create", "咖啡", "每天早上喝咖啡", string(MemoryTypePreference))
	if err := c13EditMemory(t, engine, request, "m13-s10-invalidated-verify", row.ID, 1, map[string]json.RawMessage{"verifiedStatus": body("verified")}); err != nil {
		t.Fatal(err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s10-invalidated", row.ID, 2, map[string]json.RawMessage{"verifiedStatus": body("invalidated"), "correctionReason": body("用户表示已戒咖啡")}); err != nil {
		t.Fatalf("已失效状态被拒绝: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 3 || MemoryText(document, "verifiedStatus") != "invalidated" {
		t.Fatalf("已失效未落库: revision=%d status=%s", resource.Revision, MemoryText(document, "verifiedStatus"))
	}
	if !strings.Contains(string(document["allowContextUse"]), "false") || MemoryText(document, "invalidatedAt") == "" {
		t.Fatalf("已失效未关闭上下文使用: %+v", document)
	}
}

func TestM13S10EnumAcceptsExpired(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s10-expired-create", "通勤", "坐地铁上班", string(MemoryTypePreference))
	if err := c13EditMemory(t, engine, request, "m13-s10-expired-verify", row.ID, 1, map[string]json.RawMessage{"verifiedStatus": body("verified")}); err != nil {
		t.Fatal(err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s10-expired", row.ID, 2, map[string]json.RawMessage{"verifiedStatus": body("expired")}); err != nil {
		t.Fatalf("已过期状态被拒绝: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 3 || MemoryText(document, "verifiedStatus") != "expired" {
		t.Fatalf("已过期未落库: revision=%d status=%s", resource.Revision, MemoryText(document, "verifiedStatus"))
	}
	if !strings.Contains(string(document["allowContextUse"]), "false") || MemoryText(document, "expiredAt") == "" {
		t.Fatalf("已过期未关闭上下文使用: %+v", document)
	}
}

func TestM13S10UnknownStatusRejected(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s10-unknown-create", "车牌", "沪A12345", string(MemoryTypePreference))
	err := c13EditMemory(t, engine, request, "m13-s10-unknown", row.ID, 1, map[string]json.RawMessage{"verifiedStatus": body("archived")})
	if err == nil {
		t.Fatal("未知验证状态被接受")
	}
	if !strings.Contains(err.Error(), "记忆确认状态必须为") {
		t.Fatalf("错误信息不符合预期: %v", err)
	}
	if resource, _ := c13Memory(t, db, row.ID); resource.Revision != 1 {
		t.Fatalf("未知状态落库: revision=%d", resource.Revision)
	}
}

func TestM13S10InvalidatedNotScoredUsable(t *testing.T) {
	engine, _, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s10-score-create", "夜宵", "偶尔吃夜宵", string(MemoryTypePreference))
	if err := c13EditMemory(t, engine, request, "m13-s10-score-invalidate", row.ID, 1, map[string]json.RawMessage{"verifiedStatus": body("invalidated")}); err != nil {
		t.Fatal(err)
	}
	request.RequestID = "m13-s10-score-query"
	result, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Query: "夜宵", Mode: "keyword"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, resource := range result.Resources {
		if resource.ID != row.ID {
			continue
		}
		found = true
		details, exists := result.ScoreDetails[row.ID]
		if !exists || details.Verification != 0 {
			t.Fatalf("已失效记忆仍然可信: %+v", details)
		}
		if result.Scores[row.ID] <= 0 {
			t.Fatalf("召回打分缺少结果: %v", result.Scores[row.ID])
		}
	}
	if !found {
		t.Fatal("管理检索丢失已失效记忆，无法恢复")
	}
	request.RequestID = "m13-s10-score-context"
	usable, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{Query: "夜宵", Mode: "keyword", ContextUsable: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range usable.Resources {
		if resource.ID == row.ID {
			t.Fatal("已失效记忆仍被上下文检索召回")
		}
	}
}

func TestM13S10FalsificationRollback(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s10-rollback-create", "健身", "每周游泳两次", string(MemoryTypePreference))
	if err := c13EditMemory(t, engine, request, "m13-s10-rollback-correct", row.ID, 1, map[string]json.RawMessage{"content": body(map[string]any{"value": "每周游泳四次", "memoryType": string(MemoryTypePreference), "importance": 8}), "correctionReason": body("用户更正频次")}); err != nil {
		t.Fatal(err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s10-rollback-dispute", row.ID, 2, map[string]json.RawMessage{"verifiedStatus": body("disputed"), "counterEvidenceIds": body([]string{"memory/反例-2"}), "correctionReason": body("存在反例证据")}); err != nil {
		t.Fatal(err)
	}
	_, disputed := c13Memory(t, db, row.ID)
	if MemoryText(disputed, "verifiedStatus") != "disputed" || !strings.Contains(string(disputed["counterEvidenceIds"]), "反例-2") {
		t.Fatalf("反证未闭环: %+v", disputed)
	}
	if err := c13EditMemory(t, engine, request, "m13-s10-rollback-invalidate", row.ID, 3, map[string]json.RawMessage{"verifiedStatus": body("invalidated")}); err != nil {
		t.Fatal(err)
	}
	if err := c13EditMemory(t, engine, request, "m13-s10-rollback-restore", row.ID, 4, map[string]json.RawMessage{"restoreHistoryRevision": body(1)}); err != nil {
		t.Fatalf("回滚历史版本失败: %v", err)
	}
	_, restored := c13Memory(t, db, row.ID)
	if value := MemoryValue(c13MemoryContent(t, restored)); value != "每周游泳两次" {
		t.Fatalf("回滚后内容=%q", value)
	}
	request.RequestID = "m13-s10-rollback-history"
	history, _, err := engine.OwnedMemoryHistory(t.Context(), request, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Versions) < 4 || history.Versions[0].Revision != 1 {
		t.Fatalf("历史版本不完整: %+v", history.Versions)
	}
}

func TestM13S11StrategyKeyDerivationStable(t *testing.T) {
	preferenceKey := "晚餐口味"
	strategyKey := EvolutionStrategyMemoryKey(preferenceKey)
	if strategyKey == preferenceKey || !EvolutionStrategyKeyMatches(strategyKey) {
		t.Fatalf("策略键未分离: %q", strategyKey)
	}
	if EvolutionStrategyMemoryKey(strategyKey) != strategyKey {
		t.Fatal("策略键不幂等")
	}
	base, ok := EvolutionPreferenceKey(strategyKey)
	if !ok || base != preferenceKey {
		t.Fatalf("策略键无法还原偏好键: %q %v", base, ok)
	}
	if _, ok := EvolutionPreferenceKey(preferenceKey); ok {
		t.Fatal("偏好键被识别为策略键")
	}
	if !EvolutionTypeConversionBlocked(string(MemoryTypePreference), EvolutionStrategyMemoryType) {
		t.Fatal("偏好改写策略未被阻断")
	}
	if EvolutionTypeConversionBlocked(string(MemoryTypePreference), string(MemoryTypeFact)) || EvolutionTypeConversionBlocked(EvolutionStrategyMemoryType, string(MemoryTypePreference)) {
		t.Fatal("阻断范围过宽")
	}
}

func TestM13S11PreferenceAndStrategyCoexist(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	preference := c13CreateMemory(t, engine, request, "m13-s11-coexist-preference", "晚餐口味", "偏清淡", string(MemoryTypePreference))
	strategy := c13CreateMemory(t, engine, request, "m13-s11-coexist-strategy", EvolutionStrategyMemoryKey("晚餐口味"), "先问口味再点菜", EvolutionStrategyMemoryType)
	if preference.ID == strategy.ID {
		t.Fatal("偏好与策略复用同一记忆标识")
	}
	_, document := c13Memory(t, db, preference.ID)
	if value := MemoryValue(c13MemoryContent(t, document)); value != "偏清淡" {
		t.Fatalf("原始偏好被改写: %q", value)
	}
	_, strategyDocument := c13Memory(t, db, strategy.ID)
	content := c13MemoryContent(t, strategyDocument)
	if MemoryText(content, "memoryType") != EvolutionStrategyMemoryType {
		t.Fatalf("策略类型未落库: %+v", content)
	}
	base, ok := EvolutionPreferenceKey(MemoryText(strategyDocument, "key"))
	if !ok || base != MemoryText(document, "key") {
		t.Fatalf("同一键下未并存: preference=%q strategy=%q", MemoryText(document, "key"), MemoryText(strategyDocument, "key"))
	}
}

func TestM13S11QuerySeparatesPreferenceAndStrategy(t *testing.T) {
	engine, _, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	c13CreateMemory(t, engine, request, "m13-s11-query-preference", "周末安排", "喜欢逛书店", string(MemoryTypePreference))
	c13CreateMemory(t, engine, request, "m13-s11-query-strategy", EvolutionStrategyMemoryKey("周末安排"), "先确认是否想出门", EvolutionStrategyMemoryType)
	request.RequestID = "m13-s11-query-preference-read"
	preferences, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{MemoryType: string(MemoryTypePreference)})
	if err != nil {
		t.Fatal(err)
	}
	if len(preferences.Resources) != 1 || !strings.Contains(string(preferences.Resources[0].Body), "喜欢逛书店") {
		t.Fatalf("偏好查询混入策略: %+v", preferences.Resources)
	}
	request.RequestID = "m13-s11-query-strategy-read"
	strategies, err := engine.SearchOwnedMemories(t.Context(), request, MemoryManagementQuery{MemoryType: EvolutionStrategyMemoryType})
	if err != nil {
		t.Fatal(err)
	}
	if len(strategies.Resources) != 1 || !strings.Contains(string(strategies.Resources[0].Body), "先确认是否想出门") {
		t.Fatalf("策略查询混入偏好: %+v", strategies.Resources)
	}
}

func TestM13S11HistoryKeepsOriginalPreference(t *testing.T) {
	engine, _, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	preference := c13CreateMemory(t, engine, request, "m13-s11-history-preference", "旅行偏好", "喜欢安静的海边", string(MemoryTypePreference))
	if err := c13EditMemory(t, engine, request, "m13-s11-history-pin", preference.ID, 1, map[string]json.RawMessage{"pinned": body(true)}); err != nil {
		t.Fatal(err)
	}
	c13CreateMemory(t, engine, request, "m13-s11-history-strategy", EvolutionStrategyMemoryKey("旅行偏好"), "先问预算再定目的地", EvolutionStrategyMemoryType)
	request.RequestID = "m13-s11-history-read"
	history, _, err := engine.OwnedMemoryHistory(t.Context(), request, preference.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Versions) != 1 || history.Versions[0].Revision != 1 {
		t.Fatalf("原始偏好未保留在首版: %+v", history.Versions)
	}
	if value := MemoryValue(c13MemoryContent(t, c13HistoryDocument(t, history.Versions[0].Body))); value != "喜欢安静的海边" {
		t.Fatalf("首版内容=%q", value)
	}
}

func c13HistoryDocument(t *testing.T, raw json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("解析历史版本失败: %v", err)
	}
	return document
}

func TestM13S11PreferenceCannotBeConvertedToStrategy(t *testing.T) {
	engine, db, _, _ := engineHarness(t)
	request := c13AuthorizedRequest(t, engine)
	row := c13CreateMemory(t, engine, request, "m13-s11-convert-create", "点菜", "喜欢微辣", string(MemoryTypePreference))
	err := c13EditMemory(t, engine, request, "m13-s11-convert", row.ID, 1, map[string]json.RawMessage{"content": body(map[string]any{"value": "先问口味", "memoryType": EvolutionStrategyMemoryType, "importance": 8})})
	if err == nil {
		t.Fatal("原始偏好被改写为进化策略")
	}
	if !strings.Contains(err.Error(), "进化策略") {
		t.Fatalf("拒绝原因不符合预期: %v", err)
	}
	resource, document := c13Memory(t, db, row.ID)
	if resource.Revision != 1 {
		t.Fatalf("改写仍然落库: revision=%d", resource.Revision)
	}
	content := c13MemoryContent(t, document)
	if MemoryText(content, "memoryType") != string(MemoryTypePreference) || MemoryValue(content) != "喜欢微辣" {
		t.Fatalf("原始偏好被破坏: %+v", content)
	}
}
