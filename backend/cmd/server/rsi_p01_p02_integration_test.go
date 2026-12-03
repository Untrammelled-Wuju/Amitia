package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	coreexec "github.com/u-ai/backend/internal/execution"
	"github.com/u-ai/backend/internal/extension"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/workspace"
)

func TestRSIP01TrustedApprovalAndDynamicSettingConsumers(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-p01-p02.db")
	db := openTestRSIDB(t, dbPath)
	wsSvc := workspace.NewService(nil, nil)
	if err := wsSvc.EnableUndoPersistence(db); err != nil {
		t.Fatalf("enable undo persistence: %v", err)
	}
	orch := newRSIOrchestrator(
		db,
		interaction.NewReflectionService(),
		interaction.NewEvolutionStore(),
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
	if !orch.IsAutoReflectEnabled() || orch.IsAutoEvolveEnabled() {
		t.Fatalf("unexpected defaults reflect=%t evolve=%t", orch.IsAutoReflectEnabled(), orch.IsAutoEvolveEnabled())
	}

	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-a"),
		DeviceID:      runtimeidentity.DeviceID("device-a"),
		SessionID:     "session-a",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if actor != nil {
			c.Set("actorContext", actor)
			c.Request = c.Request.WithContext(auth.WithActor(c.Request.Context(), actor))
		}
		c.Next()
	})
	registerRSIRoutes(router.Group("/api"), &AppServices{RSIRuntime: orch})

	code, inspectBody := doRSIJSON(t, router, http.MethodGet, "/api/rsi/self-control/inspect", nil)
	if code != http.StatusOK {
		t.Fatalf("inspect status=%d body=%v", code, inspectBody)
	}
	settingsList, ok := inspectBody["settings"].([]any)
	if !ok || len(settingsList) < 12 {
		t.Fatalf("expected dynamic catalog settings, got %v", inspectBody)
	}

	code, body := doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{
		"utterance": "请开启设置 rsi.auto_reflect=false",
		"key":       "rsi.auto_reflect",
		"value":     "false",
		"explicit":  true,
	})
	if code != http.StatusOK || body["consumerState"] != "false" || orch.IsAutoReflectEnabled() {
		t.Fatalf("expected rsi.auto_reflect=false applied to consumer, code=%d body=%v reflect=%t", code, body, orch.IsAutoReflectEnabled())
	}
	reflectSnapID := body["record"].(map[string]any)["snapshotId"].(string)

	processor := &recordingRSIReflection{}
	orch.reflection = processor
	if err := orch.ObserveChatTurn(context.Background(), interaction.InteractionScope{SpaceID: "space-a", CharacterID: "char-1"}, "req-suppressed", "turn-1", "msg-1", "exec-1", "普通问题", "回复", nil); err != nil {
		t.Fatalf("observe suppressed: %v", err)
	}
	if len(processor.inputs) != 0 {
		t.Fatalf("expected suppressed reflection when auto_reflect=false, got %d calls", len(processor.inputs))
	}

	wsSvc2 := workspace.NewService(nil, nil)
	if err := wsSvc2.EnableUndoPersistence(db); err != nil {
		t.Fatalf("reopen undo persistence: %v", err)
	}
	orch2 := newRSIOrchestrator(db, interaction.NewReflectionService(), interaction.NewEvolutionStore(), interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), wsSvc2, nil)
	orch2.reflection = processor
	if err := orch2.WireRuntimeConsumers(); err != nil {
		t.Fatalf("wire consumers after restart: %v", err)
	}
	if orch2.IsAutoReflectEnabled() {
		t.Fatal("expected persisted rsi.auto_reflect=false across restart")
	}
	undoRes, err := orch2.UndoSelfControl(context.Background(), RSISelfUndoRequest{
		SnapshotID: reflectSnapID,
		ActorID:    actor.DeviceID.String(),
		SessionID:  "session-a",
		Scope:      "global",
	})
	if err != nil || undoRes.WriteStatus != "verified" || !orch2.IsAutoReflectEnabled() {
		t.Fatalf("undo across restart failed: res=%+v err=%v reflect=%t", undoRes, err, orch2.IsAutoReflectEnabled())
	}

	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{
		"utterance": "请开启设置 rsi.auto_evolve=true",
		"key":       "rsi.auto_evolve",
		"value":     "true",
		"explicit":  true,
	})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("expected waiting_approval 422, got %d %v", code, body)
	}
	resObj := body["result"].(map[string]any)
	approvalID, _ := resObj["approvalId"].(string)
	if approvalID == "" || resObj["writeStatus"] != "waiting_approval" {
		t.Fatalf("expected approvalId in result: %v", resObj)
	}

	actor.SpaceID = "space-other"
	code, _ = doRSIJSON(t, router, http.MethodPost, "/api/rsi/approvals/"+approvalID+"/decision", map[string]any{"approved": true})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("expected cross-space approval rejection, got %d", code)
	}

	actor.SpaceID = "space-a"
	code, decBody := doRSIJSON(t, router, http.MethodPost, "/api/rsi/approvals/"+approvalID+"/decision", map[string]any{"approved": true})
	if code != http.StatusOK || decBody["approval"].(map[string]any)["status"] != "approved" {
		t.Fatalf("owner approval failed: %d %v", code, decBody)
	}

	code, body = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{
		"utterance":  "请开启设置 rsi.auto_evolve=true",
		"key":        "rsi.auto_evolve",
		"value":      "true",
		"approvalId": approvalID,
		"explicit":   true,
	})
	if code != http.StatusOK || !orch.IsAutoEvolveEnabled() {
		t.Fatalf("approved high-risk execution failed: %d %v evolve=%t", code, body, orch.IsAutoEvolveEnabled())
	}

	code, _ = doRSIJSON(t, router, http.MethodPost, "/api/rsi/self-control/execute", map[string]any{
		"utterance":  "请开启设置 rsi.auto_evolve=true",
		"key":        "rsi.auto_evolve",
		"value":      "true",
		"approvalId": approvalID,
		"explicit":   true,
	})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("expected consumed approvalId replay rejection, got %d", code)
	}
}

func TestRSIP01ChatGoalCreationAndDeduplication(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rsi-goal.db")
	db := openTestRSIDB(t, dbPath)
	evoStore := interaction.NewEvolutionStore()
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), workspace.NewService(nil, nil), nil)

	scope := interaction.InteractionScope{SpaceID: "space-g", CharacterID: "char-g", ConversationID: "conv-g"}
	if err := orch.ObserveChatTurn(context.Background(), scope, "req-chat-1", "turn-1", "msg-1", "exec-1", "今天天气怎么样", "今天晴朗", nil); err != nil {
		t.Fatal(err)
	}
	if err := orch.ObserveChatTurn(context.Background(), scope, "req-quoted-1", "turn-2", "msg-2", "exec-2", "请解释‘自我进化’是什么意思", "它指系统改进自己", nil); err != nil {
		t.Fatal(err)
	}
	if err := orch.ObserveChatTurn(context.Background(), scope, "req-failed-1", "", "", "", "以后持续自我进化", "", errors.New("turn failed")); err != nil {
		t.Fatal(err)
	}
	if err := orch.ObserveChatTurn(context.Background(), scope, "req-goal-1", "turn-4", "msg-4", "exec-4", "以后持续研究如何提高编程能力，开启自我进化", "我已记下这个目标", nil); err != nil {
		t.Fatal(err)
	}
	if err := orch.ObserveChatTurn(context.Background(), scope, "req-goal-1", "turn-4", "msg-4", "exec-4", "以后持续研究如何提高编程能力，开启自我进化", "重复观察", nil); err != nil {
		t.Fatal(err)
	}

	goals, err := evoStore.ListGoals(context.Background(), "space-g", "", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(goals) != 1 || goals[0].UserMessageID != "msg-4" || goals[0].SourceRequestID != "req-goal-1" {
		t.Fatalf("expected 1 deduplicated user goal from msg-4, got %+v", goals)
	}
}

func TestRSIP01P02ToolDiscoveryPluginAndContinuity(t *testing.T) {
	ctx := t.Context()
	p := setupMeshLocalDataPort(t)
	sqlDB := p.services.KernelContainer.DeviceRegistry.Database()
	if _, err := sqlDB.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES('device-a','core','trusted','now','now')`); err != nil {
		t.Fatal(err)
	}
	engine := business.NewEngine(coordination.NewService(sqlDB), p, continuityTestModel{})

	extRoot := filepath.Join(t.TempDir(), "extensions")
	container, err := extensionkernel.NewContainerBuilder().
		WithDBPath(filepath.Join(t.TempDir(), "kernel-tools.db")).
		WithExtensionRoot(extRoot).
		Build(ctx)
	if err != nil {
		t.Fatalf("build container: %v", err)
	}
	extRT, err := extensionkernel.NewRuntime(extRoot)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	extRT.SetContainer(container)
	fakeRT := runtime_supervisor.NewFakeRuntime()
	defaultSup := container.RuntimeSupervisor.(*runtime_supervisor.DefaultSupervisor)
	if err := defaultSup.RegisterFactory(runtime_supervisor.NewFakeFactory(domain.RuntimeTypeGo, fakeRT)); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	extID := "com.example.tiny"
	if err := container.InstallationRepository.PutInstallation(ctx, domain.ExtensionInstallation{
		InstallationID:    "inst-" + extID,
		ExtensionID:       domain.ExtensionID(extID),
		InstalledVersion:  domain.SemanticVersion{Major: 1, Minor: 0, Patch: 0},
		PackageID:         "pkg-" + extID,
		InstallationState: domain.InstallationStateInstalled,
		EnablementState:   domain.EnablementDisabled,
		InstalledAt:       now,
		UpdatedAt:         now,
	}); err != nil {
		t.Fatal(err)
	}
	mod := domain.ModuleDefinition{
		ID:          "main",
		ExtensionID: domain.ExtensionID(extID),
		Name:        domain.LocalizedText{Default: "main"},
		Type:        domain.ModuleTypeService,
		Runtime:     &domain.RuntimeDefinition{Type: domain.RuntimeTypeGo},
	}
	if err := container.ModuleRepository.PutModule(ctx, mod); err != nil {
		t.Fatal(err)
	}
	if err := container.DefinitionRepository.PutExtension(ctx, domain.ExtensionDefinition{
		ID:              domain.ExtensionID(extID),
		Name:            domain.LocalizedText{Default: "tiny"},
		Version:         domain.SemanticVersion{Major: 1, Minor: 0, Patch: 0},
		ManifestVersion: 1,
		Domain:          domain.ExtensionDomainGeneral,
		Modules:         []domain.ModuleDefinition{mod},
	}); err != nil {
		t.Fatal(err)
	}

	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-tools.db"))
	evoStore := interaction.NewEvolutionStore()
	wsSvc := workspace.NewService(nil, nil)
	_ = wsSvc.EnableUndoPersistence(db)
	orch := newRSIOrchestrator(db, interaction.NewReflectionService(), evoStore, interaction.NewEvolutionBuildWorkspace(), promotionlifecycle.NewChampionTable(), promotionlifecycle.NewBreakerTable(), chat.NewMutationJournal(), coreexec.NewExecutionService(), wsSvc, container)
	_ = orch.WireRuntimeConsumers()

	services := &AppServices{
		Extension:      &extension.Runtime{Kernel: extRT},
		OwnedBusiness:  engine,
		EvolutionStore: evoStore,
		RSIRuntime:     orch,
	}
	runner := newServerRSIControlToolRunner(services, "core")
	builtin.SetRSIControlToolRunner(runner)
	t.Cleanup(func() { builtin.SetRSIControlToolRunner(nil) })

	casualTools, err := container.ToolFacade.ModelToolsForTask(ctx, extensionkernel.InvocationScope{SpaceID: "core", CharacterID: "one", ConversationID: "conv-1"}, "今天天气怎么样", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range casualTools {
		if strings.HasPrefix(item.Function.Name, "rsi.") || item.Function.Name == builtin.ExtensionManageToolName {
			t.Fatalf("unexpected RSI/admin tool %s in casual chat prompt", item.Function.Name)
		}
	}

	rsiTools, err := container.ToolFacade.ModelToolsForTask(ctx, extensionkernel.InvocationScope{SpaceID: "core", CharacterID: "one", ConversationID: "conv-1"}, "查看进化状态和设置", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundRSI := false
	for _, item := range rsiTools {
		if item.Function.Name == builtin.RSIStatusToolName {
			foundRSI = true
		}
	}
	if !foundRSI {
		t.Fatalf("expected rsi.status discovered for evolution query, got %+v", rsiTools)
	}

	ownerActor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       "core",
		DeviceID:      "device-a",
		SessionID:     "session-a",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	ownerCtx := auth.WithActor(ctx, ownerActor)
	execCtx := tool.ToolExecutionContext{
		Context:        ownerCtx,
		SpaceID:        "core",
		CharacterID:    "one",
		ConversationID: "conv-1",
		RequestID:      "req-tool-1",
	}

	enableRes, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ExtensionManageToolName, map[string]any{"action": "enable", "extensionId": extID})
	if err != nil || enableRes["enabled"] != true || enableRes["alreadyEnabled"] != false {
		t.Fatalf("first enable failed: res=%v err=%v", enableRes, err)
	}
	enableAgain, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ExtensionManageToolName, map[string]any{"action": "enable", "extensionId": extID})
	if err != nil || enableAgain["alreadyEnabled"] != true || fakeRT.StartCount() != 1 {
		t.Fatalf("repeat enable should be idempotent without duplicate instance: res=%v starts=%d err=%v", enableAgain, fakeRT.StartCount(), err)
	}

	createCont, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{
		"action": "create",
		"title":  "长期研究编程优化",
		"goal":   "持续研究如何提高编程能力",
	})
	if err != nil || createCont["id"] == "" {
		t.Fatalf("create continuity failed: res=%v err=%v", createCont, err)
	}
	threadID := createCont["id"].(string)
	pauseCont, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{
		"action": "pause",
		"id":     threadID,
	})
	if err != nil || pauseCont["status"] != "paused" {
		t.Fatalf("pause continuity failed: res=%v err=%v", pauseCont, err)
	}
	listCont, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "list"})
	if err != nil || listCont["count"].(int) == 0 {
		t.Fatalf("list continuity failed: res=%v err=%v", listCont, err)
	}

	deniedCtx := auth.WithActor(ctx, &auth.ActorContext{
		PrincipalType: auth.PrincipalTrustedDevice,
		SpaceID:       "core",
		DeviceID:      "device-b",
		Permissions:   auth.StandardPermissions(),
	})
	deniedExec := execCtx
	deniedExec.Context = deniedCtx
	if res, ok := tool.ExecuteWithContextAndCancel(deniedCtx, deniedExec, builtin.RSIStatusToolName, `{}`); !ok || res.Status != tool.ToolStatusFailed {
		t.Fatalf("expected unprivileged actor denied, got ok=%t res=%+v", ok, res)
	}
}
