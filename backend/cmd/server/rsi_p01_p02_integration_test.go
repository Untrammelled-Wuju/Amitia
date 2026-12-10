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
	"github.com/u-ai/backend/internal/continuity"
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
	orch.WireProductionEvaluator()
	orch.SetResearchGateway(resolutionAwareResearchGateway{})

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
	if _, err := orch.observeChatTurn(context.Background(), scope, "req-internal-1", "turn-internal", "msg-internal", "exec-internal", "以后持续自我进化", "内部任务回复", nil, false); err != nil {
		t.Fatal(err)
	}
	if err := orch.ObserveChatTurn(context.Background(), scope, "req-goal-1", "turn-4", "msg-4", "exec-4", "以后持续研究如何提高编程能力，开启自我进化", "我已记下这个目标", nil); err != nil {
		t.Fatal(err)
	}
	scope.ThreadID = "continuity/thread-1"
	if err := orch.ObserveChatTurn(context.Background(), scope, "req-goal-1", "turn-4", "msg-4", "exec-4", "以后持续研究如何提高编程能力，开启自我进化", "重复观察", nil); err != nil {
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
	if strings.Count(strings.Join(goals[0].EvidenceRefs, ","), "continuity:continuity/thread-1") != 1 || goals[0].Revision != 2 {
		t.Fatalf("expected one durable continuity reference: %+v", goals[0])
	}
	campaigns, total, err := orch.CampaignRunner().ListCampaigns(context.Background(), "space-g", 20, 0)
	if err != nil || total != 1 || len(campaigns) != 1 || campaigns[0].GoalID != goals[0].ID || campaigns[0].Status != string(CampaignStatusQueued) {
		t.Fatalf("expected one campaign linked to the existing goal: %+v %d %v", campaigns, total, err)
	}
	step, err := orch.CampaignRunner().StepCampaign(context.Background(), campaigns[0].ID, "space-g", RSICampaignStepOptions{})
	if err != nil || step.DeferCode != "auto_evolve_disabled" || step.Campaign.Attempt != 0 {
		t.Fatalf("disabled automatic evolution must not start work: %+v %v", step, err)
	}
	orch.autoEvolveEnabled.Store(true)
	step, err = orch.CampaignRunner().StepCampaign(context.Background(), campaigns[0].ID, "space-g", RSICampaignStepOptions{})
	if err != nil || step.Campaign.Attempt != 1 || step.Campaign.Phase != string(CampaignPhaseBuild) {
		t.Fatalf("resolved user goal must advance past target resolution into build: %+v %v", step, err)
	}
	restarted, err := interaction.NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatal(err)
	}
	got, err := restarted.GetGoal(context.Background(), goals[0].ID)
	if err != nil || strings.Count(strings.Join(got.EvidenceRefs, ","), "continuity:continuity/thread-1") != 1 || got.Revision != 2 {
		t.Fatalf("expected continuity reference after restart: %+v %v", got, err)
	}
	if _, err := restarted.AddGoalEvidence(context.Background(), got.ID, "other-space", "continuity:foreign"); err == nil {
		t.Fatal("foreign space must not modify goal evidence")
	}
	if _, err := restarted.UpdateGoalStatusCAS(context.Background(), got.ID, got.Revision, interaction.EvolutionGoalPaused); err != nil {
		t.Fatal(err)
	}
	step, err = orch.CampaignRunner().StepCampaign(context.Background(), campaigns[0].ID, "space-g", RSICampaignStepOptions{})
	if err != nil || step.DeferCode != "goal_status_paused" || step.Campaign.LeaseID != "" {
		t.Fatalf("paused goal must prevent task execution after store restart: %+v %v", step, err)
	}
	if _, created, err := orch.CampaignRunner().EnqueueGoal(context.Background(), got); err != nil || created {
		t.Fatalf("repeat observation must not create another task for paused goal: created=%t err=%v", created, err)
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
	orch.WireProductionEvaluator()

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
	startsAfterFirstEnable := fakeRT.StartCount()
	enableAgain, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ExtensionManageToolName, map[string]any{"action": "enable", "extensionId": extID})
	if err != nil || enableAgain["alreadyEnabled"] != true || fakeRT.StartCount() != startsAfterFirstEnable {
		t.Fatalf("repeat enable should be idempotent without duplicate instance: res=%v startsBefore=%d startsAfter=%d err=%v", enableAgain, startsAfterFirstEnable, fakeRT.StartCount(), err)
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
	goal, _, err := evoStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "core", CharacterID: "one", ConversationID: "conv-1", Objective: "持续研究如何提高编程能力", Scope: "space:core", Status: interaction.EvolutionGoalPaused, EvidenceRefs: []string{"continuity:" + threadID}})
	if err != nil {
		t.Fatal(err)
	}
	shared, _, err := evoStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "core", CharacterID: "one", Objective: "another active goal", Scope: "space:core", EvidenceRefs: []string{"continuity:" + threadID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": "resume", "goalId": goal.ID}); err == nil || !strings.Contains(err.Error(), "shared with another active goal") {
		t.Fatalf("shared continuity must not be modified silently: %v", err)
	}
	if _, err := evoStore.UpdateGoalStatusCAS(ctx, shared.ID, shared.Revision, interaction.EvolutionAbandoned); err != nil {
		t.Fatal(err)
	}
	var linkedCampaignID string
	for _, step := range []struct {
		action      string
		goalState   interaction.EvolutionState
		threadState string
	}{{"resume", interaction.EvolutionProposed, "active"}, {"pause", interaction.EvolutionGoalPaused, "paused"}, {"resume", interaction.EvolutionProposed, "active"}, {"pause", interaction.EvolutionGoalPaused, "paused"}, {"cancel", interaction.EvolutionAbandoned, "cancelled"}} {
		res, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": step.action, "goalId": goal.ID})
		if err != nil {
			t.Fatalf("goal %s failed: %v", step.action, err)
		}
		updated, ok := res["goal"].(interaction.EvolutionGoal)
		continuityResult, resultOK := res["continuity"].(map[string]interface{})
		if !ok || !resultOK || updated.Status != step.goalState || continuityResult["status"] != step.threadState {
			t.Fatalf("goal and continuity status mismatch after %s: %v", step.action, res)
		}
		if step.action == "resume" && linkedCampaignID == "" {
			campaign, created, err := orch.CampaignRunner().EnqueueGoal(ctx, updated)
			if err != nil || !created {
				t.Fatalf("queue linked goal: %+v %t %v", campaign, created, err)
			}
			linkedCampaignID = campaign.ID
		} else {
			var campaign RSICampaignRecord
			if err := db.Where("id = ?", linkedCampaignID).Take(&campaign).Error; err != nil {
				t.Fatal(err)
			}
			want := string(CampaignStatusPaused)
			if step.action == "cancel" {
				want = string(CampaignStatusCancelled)
			} else if step.action == "resume" {
				want = string(CampaignStatusQueued)
			}
			if campaign.Status != want {
				t.Fatalf("goal %s did not update task: %+v", step.action, campaign)
			}
		}
		read, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "read", "id": threadID})
		if err != nil || string(read["thread"].(continuity.Thread).Status) != step.threadState {
			t.Fatalf("continuity readback after %s: %v %v", step.action, read, err)
		}
	}
	unbound, _, err := evoStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "core", CharacterID: "one", Objective: "unbound goal", Scope: "space:core"})
	if err != nil {
		t.Fatal(err)
	}
	unboundPause, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": "pause", "goalId": unbound.ID})
	if err != nil {
		t.Fatalf("goal without continuity must still accept goal-level pause: %v", err)
	}
	unboundGoal, ok := unboundPause["goal"].(interaction.EvolutionGoal)
	if !ok || unboundGoal.Status != interaction.EvolutionGoalPaused {
		t.Fatalf("goal-level pause must persist paused state: %+v", unboundPause)
	}
	if campaigns, ok := unboundPause["campaigns"].([]RSICampaignRecord); !ok || len(campaigns) != 0 {
		t.Fatalf("goal-level pause without a campaign must not invent campaign records: %+v", unboundPause)
	}
	listGoals, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": "list"})
	if err != nil || listGoals["count"].(int) == 0 {
		t.Fatalf("goal list must include goal-level goals: res=%v err=%v", listGoals, err)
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
	partialThread, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "create", "title": "测试部分成功"})
	if err != nil {
		t.Fatal(err)
	}
	partialID := partialThread["id"].(string)
	partialGoal, _, err := evoStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "core", CharacterID: "one", Objective: "partial goal", Scope: "space:core", EvidenceRefs: []string{"continuity:" + partialID}})
	if err != nil {
		t.Fatal(err)
	}
	partialCampaign, _, err := orch.CampaignRunner().EnqueueGoal(ctx, partialGoal)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER fail_goal_update BEFORE UPDATE ON rsi_evolution_goals BEGIN SELECT RAISE(FAIL, 'injected original failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	_, err = runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": "pause", "goalId": partialGoal.ID})
	var uncertain unknownControlOutcomeError
	if !errors.As(err, &uncertain) || !strings.Contains(err.Error(), "injected original failure") {
		t.Fatalf("expected unknown outcome and original database error: %v", err)
	}
	var pausedCampaign RSICampaignRecord
	if err := db.Where("id = ?", partialCampaign.ID).Take(&pausedCampaign).Error; err != nil || pausedCampaign.Status != string(CampaignStatusPaused) {
		t.Fatalf("campaign must remain paused after partial failure: %+v %v", pausedCampaign, err)
	}
	read, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "read", "id": partialID})
	if err != nil || string(read["thread"].(continuity.Thread).Status) != "paused" {
		t.Fatalf("expected actual continuity pause despite failed goal update: %v %v", read, err)
	}
	revision := read["thread"].(continuity.Thread).Revision
	if err := db.Exec("DROP TRIGGER fail_goal_update").Error; err != nil {
		t.Fatal(err)
	}
	restartedStore, err := interaction.NewPersistentEvolutionStore(db)
	if err != nil {
		t.Fatal(err)
	}
	services.EvolutionStore = restartedStore
	services.OwnedBusiness = business.NewEngine(coordination.NewService(sqlDB), p, continuityTestModel{})
	recovered, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": "pause", "goalId": partialGoal.ID})
	if err != nil || recovered["goal"].(interaction.EvolutionGoal).Status != interaction.EvolutionGoalPaused || recovered["continuity"].(map[string]interface{})["reconciled"] != true {
		t.Fatalf("expected event-based recovery: %v %v", recovered, err)
	}
	var reconciledCampaign RSICampaignRecord
	if err := db.Where("id = ?", partialCampaign.ID).Take(&reconciledCampaign).Error; err != nil || reconciledCampaign.Revision != pausedCampaign.Revision {
		t.Fatalf("retry must not repeat campaign control: %+v %v", reconciledCampaign, err)
	}
	read, err = runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "read", "id": partialID})
	if err != nil || read["thread"].(continuity.Thread).Revision != revision {
		t.Fatalf("recovery must not repeat continuity mutation: %v %v", read, err)
	}
	changedThread, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "create", "title": "测试并发变更"})
	if err != nil {
		t.Fatal(err)
	}
	changedID := changedThread["id"].(string)
	changedGoal, _, err := restartedStore.UpsertGoalFromOrigin(ctx, interaction.EvolutionGoal{SpaceID: "core", CharacterID: "one", Objective: "changed goal", Scope: "space:core", EvidenceRefs: []string{"continuity:" + changedID}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER fail_goal_update BEFORE UPDATE ON rsi_evolution_goals BEGIN SELECT RAISE(FAIL, 'injected original failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": "pause", "goalId": changedGoal.ID}); err == nil {
		t.Fatal("expected injected goal update failure")
	}
	if err := db.Exec("DROP TRIGGER fail_goal_update").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "resume", "id": changedID}); err != nil {
		t.Fatal(err)
	}
	_, err = runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.RSIGoalControlToolName, map[string]any{"action": "pause", "goalId": changedGoal.ID})
	if !errors.As(err, &uncertain) || !strings.Contains(err.Error(), "followed by another event") {
		t.Fatalf("later continuity change must block replay: %v", err)
	}
	read, err = runner.ExecuteRSIControlTool(ownerCtx, execCtx, builtin.ContinuityManageToolName, map[string]any{"action": "read", "id": changedID})
	if err != nil || string(read["thread"].(continuity.Thread).Status) != "active" {
		t.Fatalf("later continuity change must be preserved: %v %v", read, err)
	}
}
