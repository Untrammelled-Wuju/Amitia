package main

// R10-01 关键普通用户场景闭环：所有断言都从真实生产入口进入——
// 网页/客户端聊天走 POST /api/device-mesh/v1/business/messages（registerMeshBusinessRouter），
// 控制面走 registerRSIRoutes 与 builtin 工具执行链（services.go 中 SetRSIControlToolRunner 的同一注册）。
// 模型为确定性 Mock；业务消费者是真实 OwnedBusiness 引擎、RSI 编排器与持久化存储。

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/workspace"
	"gorm.io/gorm"
)

type r10ScenarioModel struct {
	continuityTestModel
	reply string
}

func (m *r10ScenarioModel) GenerateOwnedReply(context.Context, business.Inference) (business.Generation, error) {
	return business.Generation{Text: m.reply, Tokens: 1}, nil
}

type r10ScenarioHarness struct {
	router  *gin.Engine
	orch    *rsiOrchestrator
	store   *interaction.EvolutionStore
	port    *meshLocalDataPort
	engine  *business.Engine
	model   *r10ScenarioModel
	actor   *auth.ActorContext
	dbValue string
}

func newR10ScenarioHarness(t *testing.T) *r10ScenarioHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	port := setupMeshLocalDataPort(t)
	db := port.services.KernelContainer.DeviceRegistry.Database()
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES('device-a','core','trusted','now','now')`); err != nil {
		t.Fatal(err)
	}
	service := coordination.NewService(db)
	model := &r10ScenarioModel{reply: "已收到你的目标"}
	engine := business.NewEngine(service, port, model)
	dbValue := filepath.Join(t.TempDir(), "r10-rsi.db")
	rsiDB := openTestRSIDB(t, dbValue)
	store := interaction.NewEvolutionStore()
	wsSvc := workspace.NewService(nil, nil)
	if err := wsSvc.EnableUndoPersistence(rsiDB); err != nil {
		t.Fatalf("enable undo persistence: %v", err)
	}
	orch := newR10ScenarioOrchestrator(t, rsiDB, store, wsSvc)
	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       "core",
		DeviceID:      "device-a",
		SessionID:     "session-r10",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	services := &AppServices{
		DB:             rsiDB,
		DeviceMesh:     &devicemesh.Runtime{Coordination: service},
		OwnedBusiness:  engine,
		EvolutionStore: store,
		RSIRuntime:     orch,
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("actorContext", actor)
		c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		c.Next()
	})
	registerMeshBusinessRouter(router.Group("/api"), services, "core")
	registerRSIRoutes(router.Group("/api"), services)
	builtin.SetRSIControlToolRunner(newServerRSIControlToolRunner(services, "core"))
	t.Cleanup(func() { builtin.SetRSIControlToolRunner(nil) })
	return &r10ScenarioHarness{router: router, orch: orch, store: store, port: port, engine: engine, model: model, actor: actor, dbValue: dbValue}
}

func newR10ScenarioOrchestrator(t *testing.T, rsiDB *gorm.DB, store *interaction.EvolutionStore, wsSvc *workspace.Service) *rsiOrchestrator {
	t.Helper()
	orch := newRSIOrchestrator(
		rsiDB,
		interaction.NewReflectionService(),
		store,
		interaction.NewEvolutionBuildWorkspace(),
		promotionlifecycle.NewChampionTable(),
		promotionlifecycle.NewBreakerTable(),
		chat.NewMutationJournal(),
		coreexec.NewExecutionService(),
		wsSvc,
		nil,
	)
	if err := orch.WireRuntimeConsumers(); err != nil {
		t.Fatalf("wire consumers: %v", err)
	}
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	orch.SetResearchGateway(testResearchGateway{})
	return orch
}

func (h *r10ScenarioHarness) postChat(t *testing.T, conversationID, message string) (int, map[string]any) {
	t.Helper()
	payload := map[string]any{"characterId": "one", "message": message}
	if conversationID != "" {
		payload["conversationId"] = conversationID
	}
	return doRSIJSON(t, h.router, http.MethodPost, "/api/device-mesh/v1/business/messages", payload)
}

func (h *r10ScenarioHarness) postChatWithRequestID(t *testing.T, conversationID, requestID, message string) (int, map[string]any) {
	t.Helper()
	return doRSIJSON(t, h.router, http.MethodPost, "/api/device-mesh/v1/business/messages", map[string]any{
		"characterId":    "one",
		"conversationId": conversationID,
		"requestId":      requestID,
		"message":        message,
	})
}

func (h *r10ScenarioHarness) executeTool(t *testing.T, execCtx tool.ToolExecutionContext, name, argsJSON string) map[string]any {
	t.Helper()
	execCtx.Context = auth.WithActor(context.Background(), h.actor)
	result, ok := tool.ExecuteWithContextAndCancel(execCtx.Context, execCtx, name, argsJSON)
	if !ok {
		t.Fatalf("tool %s 未在生产工具表中注册", name)
	}
	if result.Status != tool.ToolStatusSuccess {
		t.Fatalf("tool %s 执行失败: status=%s content=%s", name, result.Status, result.Content)
	}
	var content map[string]any
	if err := json.Unmarshal([]byte(result.Content), &content); err != nil {
		t.Fatalf("解析 %s 结果 %q: %v", name, result.Content, err)
	}
	return content
}

func (h *r10ScenarioHarness) restartOrchestrator(t *testing.T) *rsiOrchestrator {
	t.Helper()
	rsiDB := openTestRSIDB(t, h.dbValue)
	wsSvc := workspace.NewService(nil, nil)
	if err := wsSvc.EnableUndoPersistence(rsiDB); err != nil {
		t.Fatalf("restart undo persistence: %v", err)
	}
	return newR10ScenarioOrchestrator(t, rsiDB, interaction.NewEvolutionStore(), wsSvc)
}

func r10Receipt(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	extensions, ok := body["extensions"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 extensions: %v", body)
	}
	receipt, ok := extensions["evolutionReceipt"].(map[string]any)
	if !ok || receipt["goalId"] == "" {
		t.Fatalf("响应缺少 evolutionReceipt.goalId: %v", extensions)
	}
	return receipt
}

func r10ConversationID(t *testing.T, body map[string]any) string {
	t.Helper()
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 data: %v", body)
	}
	id, _ := data["conversationId"].(string)
	if id == "" {
		t.Fatalf("响应缺少 conversationId: %v", data)
	}
	return id
}

// TestR1001U01U02ChatIngressCreatesRealGoalAndSchedulerConsumes 覆盖 U01/U02 的聊天入口闭环：
// 普通聊天 -> 真实 ingress 路由 -> 真实业务引擎回复 -> RSI 回执 -> 生产查询路由 -> 重启恢复。
func TestR1001U01U02ChatIngressCreatesRealGoalAndSchedulerConsumes(t *testing.T) {
	h := newR10ScenarioHarness(t)

	code, body := h.postChat(t, "", "以后要自我进化，优化你的记忆能力")
	if code != http.StatusOK {
		t.Fatalf("聊天入口返回 %d: %v", code, body)
	}
	data, _ := body["data"].(map[string]any)
	if data == nil || data["reply"] != "已收到你的目标" || data["saved"] != true {
		t.Fatalf("确定性业务引擎回复未落库: %v", body)
	}
	receipt := r10Receipt(t, body)
	if receipt["targetKind"] != "strategy" || receipt["targetId"] != RSIEvolutionTargetMemoryRanker {
		t.Fatalf("记忆目标解析不是真实 strategy/memory.ranker: %v", receipt)
	}
	goalID, _ := receipt["goalId"].(string)
	conversationID := r10ConversationID(t, body)

	code, campaignsBody := doRSIJSON(t, h.router, http.MethodGet, "/api/rsi/campaigns?limit=20", nil)
	if code != http.StatusOK {
		t.Fatalf("进化任务查询路由返回 %d: %v", code, campaignsBody)
	}
	campaigns, _ := campaignsBody["campaigns"].([]any)
	if len(campaigns) != 1 {
		t.Fatalf("目标未进入真实调度队列: %v", campaignsBody)
	}
	campaign, _ := campaigns[0].(map[string]any)
	if campaign["goalId"] != goalID {
		t.Fatalf("任务与目标未绑定: %v", campaign)
	}
	if status, _ := campaign["status"].(string); status != string(CampaignStatusPaused) && status != string(CampaignStatusQueued) {
		t.Fatalf("任务状态异常: %v", campaign)
	}

	if _, err := h.store.GetGoal(t.Context(), goalID); err != nil {
		t.Fatalf("目标未持久化: %v", err)
	}
	if _, err := h.engine.Query(t.Context(), business.Request{SpaceID: "core", DeviceID: "device-a", CoreID: "core", RoleID: "one", ConversationID: conversationID}, coordination.DataQuery{ConversationID: conversationID}); err != nil {
		t.Fatalf("会话消息不可查询: %v", err)
	}

	restarted := h.restartOrchestrator(t)
	goals, err := restarted.evolutionStore.ListGoals(t.Context(), "core", "", 20, 0)
	if err != nil || len(goals) != 1 || goals[0].ID != goalID {
		t.Fatalf("重启后目标未恢复: goals=%+v err=%v", goals, err)
	}
}

// TestR1001U02U11U13SchedulerGateDedupeAndHistoryQuery 覆盖 U02/U11/U13：
// 关闭自动进化时生产调度入口明确让路；开启后真实消费目标推进轮次；重复聊天不复制目标；历史可经生产路由查询。
func TestR1001U02U11U13SchedulerGateDedupeAndHistoryQuery(t *testing.T) {
	h := newR10ScenarioHarness(t)
	execCtx := tool.ToolExecutionContext{SpaceID: "core", CharacterID: "one", ConversationID: "conv-r10-sched", RequestID: "req-r10-sched"}

	code, body := h.postChat(t, "", "以后要自我进化，优化你的记忆能力")
	if code != http.StatusOK {
		t.Fatalf("首次聊天返回 %d: %v", code, body)
	}
	data, _ := body["data"].(map[string]any)
	if data == nil {
		t.Fatalf("响应缺少 data: %v", body)
	}
	receipt := r10Receipt(t, body)
	goalID, _ := receipt["goalId"].(string)
	campaignID, _ := receipt["campaignId"].(string)
	if campaignID == "" {
		t.Fatalf("回执缺少 campaignId: %v", receipt)
	}
	if receipt["deferCode"] != "auto_evolve_disabled" || receipt["queued"] != true {
		t.Fatalf("默认关闭自动进化时应明确让路: %v", receipt)
	}
	requestID, _ := data["requestId"].(string)
	if requestID == "" {
		t.Fatalf("响应缺少 requestId: %v", data)
	}
	conversationID := r10ConversationID(t, body)

	code, repeated := h.postChatWithRequestID(t, conversationID, requestID, "以后要自我进化，优化你的记忆能力")
	if code != http.StatusOK {
		t.Fatalf("同请求编号重放返回 %d: %v", code, repeated)
	}
	goals, err := h.store.ListGoals(t.Context(), "core", "", 20, 0)
	if err != nil || len(goals) != 1 || goals[0].ID != goalID {
		t.Fatalf("重复输入复制了目标: %+v %v", goals, err)
	}

	code, gated := doRSIJSON(t, h.router, http.MethodPost, "/api/rsi/campaigns/step", map[string]any{"campaignId": campaignID})
	if code != http.StatusOK {
		t.Fatalf("调度入口返回 %d: %v", code, gated)
	}
	if gated["deferred"] != true || gated["deferCode"] != "auto_evolve_disabled" {
		t.Fatalf("关闭自动进化仍发起实验: %v", gated)
	}
	attemptBefore, _ := gated["campaign"].(map[string]any)["attempt"].(float64)

	update := h.executeTool(t, execCtx, builtin.SettingsUpdateToolName, `{"key":"rsi.auto_evolve","value":"true","utterance":"请开启设置 rsi.auto_evolve=true"}`)
	snapshotID, _ := update["snapshotId"].(string)
	if snapshotID == "" || !h.orch.IsAutoEvolveEnabled() {
		t.Fatalf("自动进化开关未生效: %v", update)
	}

	code, stepped := doRSIJSON(t, h.router, http.MethodPost, "/api/rsi/campaigns/step", map[string]any{"campaignId": campaignID})
	if code != http.StatusOK {
		t.Fatalf("开启后调度入口返回 %d: %v", code, stepped)
	}
	stepCampaign, _ := stepped["campaign"].(map[string]any)
	if stepCampaign == nil {
		t.Fatalf("调度结果缺少 campaign: %v", stepped)
	}
	attemptAfter, _ := stepCampaign["attempt"].(float64)
	if attemptAfter <= attemptBefore {
		t.Fatalf("真实调度器未消费已启用目标: before=%v after=%v body=%v", attemptBefore, attemptAfter, stepped)
	}

	code, trialsBody := doRSIJSON(t, h.router, http.MethodGet, "/api/rsi/trials?goalId="+goalID+"&limit=20", nil)
	if code != http.StatusOK {
		t.Fatalf("进化历史查询路由返回 %d: %v", code, trialsBody)
	}
	if _, ok := trialsBody["trials"]; !ok {
		t.Fatalf("历史查询响应结构异常: %v", trialsBody)
	}

	undo := h.executeTool(t, execCtx, builtin.SettingsUndoToolName, `{"snapshotId":"`+snapshotID+`"}`)
	if undo["writeStatus"] != "verified" || h.orch.IsAutoEvolveEnabled() {
		t.Fatalf("撤销自动进化开关失败: %v enabled=%t", undo, h.orch.IsAutoEvolveEnabled())
	}
	code, regated := doRSIJSON(t, h.router, http.MethodPost, "/api/rsi/campaigns/step", map[string]any{"campaignId": campaignID, "foregroundBusy": true})
	if code != http.StatusOK {
		t.Fatalf("撤销后调度入口返回 %d: %v", code, regated)
	}
	if regated["deferred"] != true {
		t.Fatalf("撤销后调度仍未让路: %v", regated)
	}
}

// 用生产 builtin 工具链修改权威设置，验证真实消费者状态、生产查询路由与撤销快照回滚。
func TestR1001U06U11SettingConsumerEffectiveQueryableUndoable(t *testing.T) {
	h := newR10ScenarioHarness(t)
	execCtx := tool.ToolExecutionContext{SpaceID: "core", CharacterID: "one", ConversationID: "conv-r10-setting", RequestID: "req-r10-setting"}

	if h.orch.IsAutoEvolveEnabled() {
		t.Fatal("初始 auto_evolve 必须为 false")
	}
	update := h.executeTool(t, execCtx, builtin.SettingsUpdateToolName, `{"key":"rsi.auto_evolve","value":"true","utterance":"请开启设置 rsi.auto_evolve=true"}`)
	if update["consumerState"] != "true" || update["echoVerified"] != true || update["stageVerified"] != true {
		t.Fatalf("设置写入未验证消费者: %v", update)
	}
	snapshotID, _ := update["snapshotId"].(string)
	if snapshotID == "" || !h.orch.IsAutoEvolveEnabled() {
		t.Fatalf("真实调度消费者未生效: snapshot=%q enabled=%t", snapshotID, h.orch.IsAutoEvolveEnabled())
	}

	code, inspectBody := doRSIJSON(t, h.router, http.MethodGet, "/api/rsi/self-control/inspect?key=rsi.auto_evolve", nil)
	if code != http.StatusOK {
		t.Fatalf("inspect 返回 %d: %v", code, inspectBody)
	}
	settings, _ := inspectBody["settings"].([]any)
	if len(settings) != 1 {
		t.Fatalf("inspect 结果异常: %v", inspectBody)
	}
	setting, _ := settings[0].(map[string]any)
	if setting["value"] != "true" || setting["consumerState"] != "true" {
		t.Fatalf("生产查询路由看不到已生效值: %v", setting)
	}

	undo := h.executeTool(t, execCtx, builtin.SettingsUndoToolName, `{"snapshotId":"`+snapshotID+`"}`)
	if undo["writeStatus"] != "verified" || h.orch.IsAutoEvolveEnabled() {
		t.Fatalf("撤销未恢复消费者: %v enabled=%t", undo, h.orch.IsAutoEvolveEnabled())
	}

	code, afterUndo := doRSIJSON(t, h.router, http.MethodGet, "/api/rsi/self-control/inspect?key=rsi.auto_evolve", nil)
	if code != http.StatusOK {
		t.Fatalf("撤销后 inspect 返回 %d: %v", code, afterUndo)
	}
	after, _ := afterUndo["settings"].([]any)
	afterSetting, _ := after[0].(map[string]any)
	if afterSetting["consumerState"] != "false" {
		t.Fatalf("撤销后真实消费者未回滚: %v", afterSetting)
	}
}
