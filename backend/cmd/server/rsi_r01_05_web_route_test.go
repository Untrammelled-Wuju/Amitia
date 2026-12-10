package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/workspace"
)

type webRouteRSIFixture struct {
	port    *meshLocalDataPort
	orch    *rsiOrchestrator
	store   *interaction.EvolutionStore
	router  *gin.Engine
	spaceID string
	device  string
}

func newWebRouteRSIFixture(t *testing.T) *webRouteRSIFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	p := setupMeshLocalDataPort(t)
	db := p.services.KernelContainer.DeviceRegistry.Database()
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES(?,?,'trusted','now','now')`, p.ownerID, p.spaceID); err != nil {
		t.Fatal(err)
	}
	service := coordination.NewService(db)
	engine := business.NewEngine(service, p, continuityTestModel{})
	rsiDB := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-web-route.db"))
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(rsiDB, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)
	if err := orch.WireProductionEvaluator(); err != nil {
		t.Fatalf("wire evaluator: %v", err)
	}
	orch.SetResearchGateway(resolutionAwareResearchGateway{})
	services := &AppServices{DeviceMesh: &devicemesh.Runtime{Coordination: service}, OwnedBusiness: engine, EvolutionStore: evoStore, RSIRuntime: orch}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		actor := &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: runtimeidentity.SpaceID(p.spaceID), DeviceID: runtimeidentity.DeviceID(p.ownerID), Permissions: auth.OwnerDevicePermissions()}
		c.Set("actorContext", actor)
		c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
	})
	registerMeshBusinessRouter(router.Group("/api"), services, p.spaceID)
	return &webRouteRSIFixture{port: p, orch: orch, store: evoStore, router: router, spaceID: p.spaceID, device: p.ownerID}
}

func (f *webRouteRSIFixture) send(t *testing.T, requestID, message string) (business.Response, map[string]any) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"requestId": requestID, "characterId": "one", "message": message})
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	f.router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/device-mesh/v1/business/messages", bytes.NewReader(payload)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("send %q status=%d body=%s", requestID, recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Code       int               `json:"code"`
		Data       business.Response `json:"data"`
		Extensions map[string]any    `json:"extensions"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	if envelope.Code != 200 {
		t.Fatalf("send %q code=%d body=%s", requestID, envelope.Code, recorder.Body.String())
	}
	return envelope.Data, envelope.Extensions
}

func decodeWebRouteReceipt(t *testing.T, extensions map[string]any) EvolutionIngressReceipt {
	t.Helper()
	if len(extensions) == 0 {
		t.Fatal("响应缺少 extensions 字段")
	}
	raw, err := json.Marshal(extensions["evolutionReceipt"])
	if err != nil {
		t.Fatal(err)
	}
	var receipt EvolutionIngressReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatalf("解码回执失败: %v extensions=%v", err, extensions)
	}
	return receipt
}

func TestRSIR0105WebRouteEvolveTextPersistsGoalAndReturnsReceipt(t *testing.T) {
	ctx := t.Context()
	f := newWebRouteRSIFixture(t)
	f.orch.autoEvolveEnabled.Store(true)
	objective := "以后持续研究如何提高编程能力，开启自我进化"

	response, extensions := f.send(t, "web-route-evolve", objective)
	if !response.Saved {
		t.Fatalf("回复未保存: %+v", response)
	}
	receipt := decodeWebRouteReceipt(t, extensions)
	if receipt.Status != EvolutionReceiptAccepted || !receipt.Queued || !receipt.Created || !receipt.CampaignCreated {
		t.Fatalf("首次回执必须为已接受且已入队: %+v", receipt)
	}
	if receipt.GoalID == "" || receipt.CampaignID == "" || receipt.TargetKind != interaction.EvolutionTargetKindSkill || receipt.TargetID != RSIEvolutionTargetCoding {
		t.Fatalf("回执必须引用真实目标: %+v", receipt)
	}

	goals, err := f.store.ListGoals(ctx, f.spaceID, "", 20, 0)
	if err != nil || len(goals) != 1 || goals[0].ID != receipt.GoalID || goals[0].Status != interaction.EvolutionProposed {
		t.Fatalf("回执目标必须与持久化目标一致: %+v err=%v", goals, err)
	}
	queued, err := f.orch.CampaignRunner().ListQueuedCampaigns(ctx, 20)
	if err != nil || len(queued) != 1 || queued[0].ID != receipt.CampaignID || queued[0].GoalID != receipt.GoalID {
		t.Fatalf("回执活动必须与队列出队一致: %+v err=%v", queued, err)
	}

	_, repeatExtensions := f.send(t, "web-route-evolve", objective)
	repeat := decodeWebRouteReceipt(t, repeatExtensions)
	if repeat.Created || repeat.CampaignCreated {
		t.Fatalf("重复消息不得再次创建目标或活动: %+v", repeat)
	}
	if repeat.GoalID != receipt.GoalID || repeat.CampaignID != receipt.CampaignID || repeat.Status != EvolutionReceiptAccepted || !repeat.Queued {
		t.Fatalf("重复消息必须复用同一目标与活动: first=%+v repeat=%+v", receipt, repeat)
	}
	queued, err = f.orch.CampaignRunner().ListQueuedCampaigns(ctx, 20)
	if err != nil || len(queued) != 1 {
		t.Fatalf("重复消息不得重复入队: %+v err=%v", queued, err)
	}

	_, plainExtensions := f.send(t, "web-route-plain", "你好")
	if len(plainExtensions) != 0 {
		t.Fatalf("普通聊天不得新增扩展字段: %v", plainExtensions)
	}
}

func TestRSIR0105WebRouteAutoEvolveDisabledStillQueuesAndReports(t *testing.T) {
	ctx := t.Context()
	f := newWebRouteRSIFixture(t)
	if f.orch.IsAutoEvolveEnabled() {
		t.Fatal("夹具必须默认关闭自动进化")
	}
	objective := "以后持续研究如何提高编程能力，开启自我进化"

	response, extensions := f.send(t, "web-route-disabled", objective)
	if !response.Saved {
		t.Fatalf("回复未保存: %+v", response)
	}
	receipt := decodeWebRouteReceipt(t, extensions)
	if receipt.Status != EvolutionReceiptAutoEvolveDisabled || receipt.DeferCode != "auto_evolve_disabled" {
		t.Fatalf("关闭自动进化时回执必须报告 auto_evolve_disabled: %+v", receipt)
	}
	if !receipt.Queued || receipt.CampaignID == "" || receipt.CampaignStatus != string(CampaignStatusQueued) {
		t.Fatalf("关闭自动进化时仍须有真实排队活动: %+v", receipt)
	}
	queued, err := f.orch.CampaignRunner().ListQueuedCampaigns(ctx, 20)
	if err != nil || len(queued) != 1 || queued[0].ID != receipt.CampaignID {
		t.Fatalf("关闭自动进化时活动必须保持排队: %+v err=%v", queued, err)
	}
	stored, err := f.store.GetGoal(ctx, receipt.GoalID)
	if err != nil || stored.Status != interaction.EvolutionProposed {
		t.Fatalf("关闭自动进化时目标必须保持持久化: %+v err=%v", stored, err)
	}
}
