package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	agenttool "github.com/u-ai/backend/internal/agent/tool"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/host_api"
	kernelsqlite "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/schedule"
	"github.com/u-ai/backend/internal/middleware/security"
	"github.com/u-ai/backend/internal/reminder"
	"github.com/u-ai/backend/internal/requestidentity"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/runtimeprofile"
	"github.com/u-ai/backend/internal/spaceidentity"
)

type reminderRuntimeFixture struct {
	provider *threeCoreFixture
	client   *threeCoreFixture
	clock    *schedule.FakeClock
	scanner  *schedule.ScheduleScanner
	item     reminder.Reminder
}

func newReminderRuntimeFixture(t *testing.T, coordinated bool) *reminderRuntimeFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	if canonical := requestidentity.CanonicalSpaceID(); canonical == "" || !strings.HasPrefix(canonical, "space_") {
		if _, err := spaceidentity.InitializeDefault(t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	core := requestidentity.CanonicalSpaceID()
	schemas := newThreeCoreSchemas(t)
	provider := newThreeCoreFixture(t, core, schemas)
	if err := provider.services.DB.Model(&character.Character{}).Where("id = ?", "one").Update("is_default", 1).Error; err != nil {
		t.Fatal(err)
	}
	client := newThreeCoreFixture(t, "reminder-source", schemas)
	pairThreeCoreFixtures(t, client, provider)
	policy, err := provider.services.DeviceMesh.Coordination.Get(t.Context(), core, client.device.DeviceID.String())
	if err != nil {
		t.Fatal(err)
	}
	if coordinated {
		if _, err := provider.services.DeviceMesh.Coordination.InitializeCoordinated(t.Context(), core, client.device.DeviceID.String(), policy.ModeRevision, "one"); err != nil {
			t.Fatal(err)
		}
	}
	db := provider.services.KernelContainer.DeviceRegistry.Database()
	repo := kernelsqlite.NewScheduleRepository(db)
	clock := schedule.NewFakeClock(time.Now().UTC())
	configuration := schedule.DefaultScheduleConfig()
	scheduler, err := schedule.NewScheduleService(schedule.ScheduleDeps{Store: repo, Clock: clock, Config: configuration})
	if err != nil {
		t.Fatal(err)
	}
	provider.services.KernelContainer.ScheduleService = scheduler
	provider.services.KernelContainer.HostAPIGateway = host_api.NewDefaultGateway()
	provider.services.RuntimeProfile = runtimeprofile.ProfileCloudCore
	if err := wireReminderService(provider.services); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { agenttool.SetScheduleCreator(nil) })
	rt := provider.services.DeviceMesh
	authMW := security.AuthenticationMiddleware(security.AuthConfig{Mode: "network", SpaceID: core, DeviceCredentials: rt.CredentialSvc, DeviceRegistry: rt.DeviceReg, Coordination: rt.Coordination})
	reminder.RegisterRouter(provider.router.Group("/api", authMW), provider.services.Reminders, "")
	encoded := provider.request(t, client, http.MethodPost, "/api/reminders", map[string]any{"requestId": "runtime-reminder", "title": "喝水", "content": "到期喝水", "characterId": "two", "remindAt": clock.Now().Add(time.Minute).Format(time.RFC3339Nano), "timezone": "UTC", "recurrence": map[string]any{"type": "daily"}, "systemNotification": false}, http.StatusOK)
	var response struct {
		Data reminder.Reminder `json:"data"`
	}
	if err := json.Unmarshal(encoded, &response); err != nil {
		t.Fatal(err)
	}
	if !response.Data.Saved || response.Data.OwnerID != core || response.Data.ExecutionMode != "cloud-core" || response.Data.ConversationID != "" {
		t.Fatalf("真实创建回执无效：%s", encoded)
	}
	calculator := schedule.NewScheduleCalculator(clock)
	planner := schedule.NewTriggerPlanner(repo, clock, configuration, calculator, schedule.NewMisfireService(repo, clock))
	scanner := schedule.NewScheduleScanner(repo, clock, configuration, calculator, planner)
	return &reminderRuntimeFixture{provider: provider, client: client, clock: clock, scanner: scanner, item: response.Data}
}

func (f *reminderRuntimeFixture) disconnectClient(t *testing.T) {
	t.Helper()
	f.client.local.Stop()
	f.provider.services.DeviceMesh.Hub.CloseDevice(runtimeidentity.SpaceID(f.provider.core), f.client.device.DeviceID)
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, connected := f.provider.services.DeviceMesh.Hub.GetByDevice(runtimeidentity.SpaceID(f.provider.core), f.client.device.DeviceID)
		if !connected {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("客户端连接未真实断开")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *reminderRuntimeFixture) executeDue(t *testing.T) *schedule.ExecuteResult {
	t.Helper()
	f.clock.Advance(2 * time.Minute)
	if _, err := f.scanner.ScanOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	scheduler := f.provider.services.KernelContainer.ScheduleService
	triggers, err := scheduler.GetTriggers(t.Context(), f.item.ID, 10)
	if err != nil || len(triggers) != 1 || triggers[0].Manual {
		t.Fatalf("到期任务没有由真实 Kernel 扫描创建：%+v %v", triggers, err)
	}
	result, err := scheduler.GetExecutor().Execute(t.Context(), triggers[0])
	if err != nil {
		t.Fatalf("调度执行失败：%+v %v", result, err)
	}
	return result
}

func (f *reminderRuntimeFixture) ownedMessages(t *testing.T, owner string) []coordination.Resource {
	t.Helper()
	rows, err := coordination.NewOwnershipStore(f.provider.services.KernelContainer.DeviceRegistry.Database(), owner).List(context.Background(), "message", "one", false)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestReminderRuntimeCloudCoreExecutesAfterActualClientDisconnect(t *testing.T) {
	f := newReminderRuntimeFixture(t, true)
	f.disconnectClient(t)
	result := f.executeDue(t)
	if result.Status != schedule.RunStatusCompleted || f.provider.model.calls.Load() != 1 {
		t.Fatalf("云核心依赖离线客户端或虚报完成：%+v", result)
	}
	rows := f.ownedMessages(t, f.provider.core)
	if len(rows) != 1 || len(f.ownedMessages(t, f.client.device.DeviceID.String())) != 0 {
		t.Fatalf("消息没有只写入云核心真实 OwnershipStore：%+v", rows)
	}
	conversations, err := coordination.NewOwnershipStore(f.provider.services.KernelContainer.DeviceRegistry.Database(), f.provider.core).List(t.Context(), "conversation", "one", false)
	if err != nil || len(conversations) != 1 {
		t.Fatalf("未创建提醒对话：%+v %v", conversations, err)
	}
	var message map[string]any
	if json.Unmarshal(rows[0].Body, &message) != nil || message["role"] != "assistant" || message["conversationId"] != conversations[0].ID {
		t.Fatalf("角色对话消息未实际保存：%s", rows[0].Body)
	}
	caller := reminder.Caller{SpaceID: f.provider.core, DeviceID: f.client.device.DeviceID.String()}
	history, total, err := f.provider.services.Reminders.History(t.Context(), caller, reminder.UserReminder, f.item.ID, 1, 20, "")
	if err != nil || total != 1 || len(history) != 1 || history[0].State != "completed" || history[0].Result == nil {
		t.Fatalf("真实执行历史缺失保存确认：%+v %d %v", history, total, err)
	}
	var delivery reminder.DeliveryResult
	if json.Unmarshal(history[0].Result, &delivery) != nil || !delivery.MessageSaved || delivery.MessageID != rows[0].ID || delivery.ConversationID != message["conversationId"] {
		t.Fatalf("执行历史伪造保存回执：%s", history[0].Result)
	}
}

func TestReminderRuntimeDeviceMeshOfflineSourceIsBlockedWithoutCoreCopy(t *testing.T) {
	f := newReminderRuntimeFixture(t, false)
	f.disconnectClient(t)
	result := f.executeDue(t)
	if (result.Status != schedule.RunStatusBlocked && result.Status != schedule.RunStatusFailed) || result.ErrorCode != schedule.ErrCodeScopeDenied || f.provider.model.calls.Load() != 0 {
		t.Fatalf("离线设备私有任务被虚报成功：%+v", result)
	}
	if len(f.ownedMessages(t, f.provider.core)) != 0 || len(f.ownedMessages(t, f.client.device.DeviceID.String())) != 0 {
		t.Fatal("Core 保存了设备私有消息副本")
	}
	clientRows, err := coordination.NewOwnershipStore(f.client.services.KernelContainer.DeviceRegistry.Database(), f.client.device.DeviceID.String()).List(t.Context(), "message", "one", false)
	if err != nil || len(clientRows) != 0 {
		t.Fatalf("离线源设备发生了未经确认的消息写入：%+v %v", clientRows, err)
	}
}

func TestReminderRuntimeSendsAsTrustedDefaultRoleNotInSource(t *testing.T) {
	f := newReminderRuntimeFixture(t, true)
	result := f.executeDue(t)
	if result.Status != schedule.RunStatusCompleted {
		t.Fatalf("默认角色发送执行失败：%+v", result)
	}
	rows := f.ownedMessages(t, f.provider.core)
	if len(rows) != 1 {
		t.Fatalf("默认角色消息缺失：%+v", rows)
	}
	var document map[string]any
	if err := json.Unmarshal(rows[0].Body, &document); err != nil || document["characterId"] != "one" {
		t.Fatalf("发送者未解析为可信默认角色：%s", rows[0].Body)
	}
}

func TestReminderRuntimeProactivePluginTaskUsesCandidateRoleAsSender(t *testing.T) {
	f := newReminderRuntimeFixture(t, true)
	caller := reminder.Caller{SpaceID: f.provider.core, DeviceID: f.client.device.DeviceID.String()}
	created, err := f.provider.services.Reminders.Create(t.Context(), caller, reminder.CreateReminderRequest{
		RequestID:          "runtime-proactive-plugin",
		Title:              "插件主动消息",
		Content:            "候选角色发送",
		Kind:               reminder.ProactiveTask,
		CharacterID:        "two",
		RemindAt:           f.clock.Now().Add(24 * time.Hour).Format(time.RFC3339Nano),
		Timezone:           "UTC",
		Recurrence:         reminder.Recurrence{Type: "none"},
		Policy:             &reminder.ProactivePolicy{Enabled: true, RuleType: "none"},
		SystemNotification: boolPointer(false),
	}, "plugin")
	if err != nil {
		t.Fatal(err)
	}
	if !created.Saved || created.Source != "plugin" || created.CharacterID != "two" {
		t.Fatalf("插件主动任务创建回执无效：%+v", created)
	}
	trigger, err := f.provider.services.Reminders.TriggerNow(t.Context(), caller, created.ID, created.Generation)
	if err != nil {
		t.Fatal(err)
	}
	result, err := f.provider.services.KernelContainer.ScheduleService.GetExecutor().Execute(t.Context(), trigger)
	if err != nil || result.Status != schedule.RunStatusCompleted {
		t.Fatalf("插件主动任务执行失败：%+v %v", result, err)
	}
	messages, err := coordination.NewOwnershipStore(f.provider.services.KernelContainer.DeviceRegistry.Database(), f.provider.core).List(t.Context(), "message", "two", false)
	if err != nil || len(messages) != 1 {
		t.Fatalf("候选角色消息缺失：%+v %v", messages, err)
	}
	var document map[string]any
	if err := json.Unmarshal(messages[0].Body, &document); err != nil || document["characterId"] != "two" {
		t.Fatalf("真实发送者不是插件候选角色：%s", messages[0].Body)
	}
	if rows := f.ownedMessages(t, f.provider.core); len(rows) != 0 {
		t.Fatalf("候选角色之外发生了默认角色发送：%+v", rows)
	}
}

func boolPointer(value bool) *bool {
	return &value
}

func TestReminderRuntimeFreezesSenderPerTriggerAndSwitchesDefaultForNext(t *testing.T) {
	f := newReminderRuntimeFixture(t, true)
	first := f.executeDue(t)
	if first.Status != schedule.RunStatusCompleted {
		t.Fatalf("首次触发失败：%+v", first)
	}
	engine := f.provider.services.OwnedBusiness
	triggers, err := f.provider.services.KernelContainer.ScheduleService.GetTriggers(t.Context(), f.item.ID, 10)
	if err != nil || len(triggers) != 1 {
		t.Fatalf("首次触发记录缺失：%+v %v", triggers, err)
	}
	rows := f.ownedMessages(t, f.provider.core)
	if len(rows) != 1 {
		t.Fatalf("首次消息缺失：%+v", rows)
	}
	replayBefore := f.provider.model.calls.Load()
	replay, err := engine.SendScheduledMessage(t.Context(), business.Request{SpaceID: f.provider.core, DeviceID: f.client.device.DeviceID.String(), CoreID: f.provider.core, RequestID: "reminder:" + triggers[0].TriggerID, Message: "提醒"}, f.item.Binding, "提醒", "reminder")
	if err != nil || replay.MessageID != rows[0].ID || replay.Scope.RoleID != "one" {
		t.Fatalf("同一触发重放未复用回执：%+v %v", replay, err)
	}
	if f.provider.model.calls.Load() != replayBefore {
		t.Fatal("同一触发重放重复生成")
	}
	if err := f.provider.services.DB.Model(&character.Character{}).Where("id = ?", "one").Update("is_default", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.provider.services.DB.Model(&character.Character{}).Where("id = ?", "two").Update("is_default", 1).Error; err != nil {
		t.Fatal(err)
	}
	switchReplay, err := engine.SendScheduledMessage(t.Context(), business.Request{SpaceID: f.provider.core, DeviceID: f.client.device.DeviceID.String(), CoreID: f.provider.core, RequestID: "reminder:" + triggers[0].TriggerID, Message: "提醒"}, f.item.Binding, "提醒", "reminder")
	if err != nil || switchReplay.MessageID != rows[0].ID || switchReplay.Scope.RoleID != "one" {
		t.Fatalf("默认切换后仍复用旧触发回执：%+v %v", switchReplay, err)
	}
	caller := reminder.Caller{SpaceID: f.provider.core, DeviceID: f.client.device.DeviceID.String()}
	current, err := f.provider.services.Reminders.Find(t.Context(), caller, f.item.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondTrigger, err := f.provider.services.Reminders.TriggerNow(t.Context(), caller, current.ID, current.Generation)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.provider.services.KernelContainer.ScheduleService.GetExecutor().Execute(t.Context(), secondTrigger)
	if err != nil || second.Status != schedule.RunStatusCompleted {
		t.Fatalf("默认切换后的新触发未执行：%+v %v", second, err)
	}
	messages, err := coordination.NewOwnershipStore(f.provider.services.KernelContainer.DeviceRegistry.Database(), f.provider.core).List(t.Context(), "message", "two", false)
	if err != nil || len(messages) != 1 {
		t.Fatalf("新触发消息缺失：%+v %v", messages, err)
	}
	var document map[string]any
	if err := json.Unmarshal(messages[0].Body, &document); err != nil || document["characterId"] != "two" {
		t.Fatalf("新触发未使用届时默认角色：%s", messages[0].Body)
	}
}

func TestReminderRuntimeFailsExplicitlyWhenDefaultRoleMissingOrAmbiguous(t *testing.T) {
	for _, test := range []struct {
		name     string
		defaults map[string]int
		want     string
	}{{"missing", map[string]int{"one": 0, "two": 0}, "未配置有效默认角色"}, {"ambiguous", map[string]int{"one": 1, "two": 1}, "默认角色不唯一"}} {
		t.Run(test.name, func(t *testing.T) {
			f := newReminderRuntimeFixture(t, true)
			for id, value := range test.defaults {
				if err := f.provider.services.DB.Model(&character.Character{}).Where("id = ?", id).Update("is_default", value).Error; err != nil {
					t.Fatal(err)
				}
			}
			caller := reminder.Caller{SpaceID: f.provider.core, DeviceID: f.client.device.DeviceID.String()}
			current, err := f.provider.services.Reminders.Find(t.Context(), caller, f.item.ID)
			if err != nil {
				t.Fatal(err)
			}
			trigger, err := f.provider.services.Reminders.TriggerNow(t.Context(), caller, current.ID, current.Generation)
			if err != nil {
				t.Fatal(err)
			}
			calls := f.provider.model.calls.Load()
			result, execErr := f.provider.services.KernelContainer.ScheduleService.GetExecutor().Execute(t.Context(), trigger)
			detail := ""
			if execErr != nil {
				detail = execErr.Error()
			}
			if result != nil {
				detail += result.ErrorMessage
			}
			if !strings.Contains(detail, test.want) {
				t.Fatalf("默认角色解析未明确失败：status=%v err=%q detail=%q", result.Status, execErr, detail)
			}
			if f.provider.model.calls.Load() != calls {
				t.Fatal("默认角色缺失时仍调用了模型")
			}
		})
	}
}

func TestReminderRuntimeDoesNotTransferAfterProviderChanges(t *testing.T) {
	for _, change := range []string{"provider"} {
		t.Run(change, func(t *testing.T) {
			f := newReminderRuntimeFixture(t, true)
			service := f.provider.services.DeviceMesh.Coordination
			if change == "owner" {
				policy, err := service.Get(t.Context(), f.provider.core, f.client.device.DeviceID.String())
				if err != nil {
					t.Fatal(err)
				}
				if _, err := service.GrantAdministrator(t.Context(), f.provider.core, f.client.device.DeviceID.String(), policy.PermissionRevision, true); err != nil {
					t.Fatal(err)
				}
			} else if _, _, err := service.BindProvider(t.Context(), "successor-core"); err != nil {
				t.Fatal(err)
			}
			result := f.executeDue(t)
			if (result.Status != schedule.RunStatusBlocked && result.Status != schedule.RunStatusFailed) || result.ErrorCode != schedule.ErrCodeScopeDenied || f.provider.model.calls.Load() != 0 {
				t.Fatalf("旧任务跟随 Owner/provider 转移执行：%+v", result)
			}
			for _, owner := range []string{f.provider.core, f.client.device.DeviceID.String(), "successor-core"} {
				if len(f.ownedMessages(t, owner)) != 0 {
					t.Fatalf("消息迁移至 %s", owner)
				}
			}
			item, err := f.provider.services.Reminders.Find(t.Context(), reminder.Caller{SpaceID: f.provider.core, DeviceID: f.client.device.DeviceID.String()}, f.item.ID)
			if err != nil || item.OwnerID != f.item.OwnerID {
				t.Fatalf("持久化任务 Owner 被自动迁移：%+v %v", item, err)
			}
		})
	}
}
