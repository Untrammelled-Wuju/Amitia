package reminder

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/schedule"
	"github.com/u-ai/backend/internal/system/dataportability"
)

func TestReminderListReturnsMixedKindsAndIsolatesOwners(t *testing.T) {
	service, _, _, _ := newReminderTestService(t)
	caller := Caller{SpaceID: "space", DeviceID: "device"}
	userRequest := newReminderRequest()
	userRequest.RequestID = "mixed-user"
	if _, err := service.Create(t.Context(), caller, userRequest, "manual"); err != nil {
		t.Fatal(err)
	}
	proactiveRequest := newReminderRequest()
	proactiveRequest.RequestID = "mixed-proactive"
	proactiveRequest.Kind = ProactiveTask
	proactiveRequest.Policy = &ProactivePolicy{Enabled: true}
	if _, err := service.Create(t.Context(), caller, proactiveRequest, "manual"); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(t.Context(), caller, "")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, item := range items {
		kinds[item.Kind] = true
	}
	if len(items) != 2 || !kinds[UserReminder] || !kinds[ProactiveTask] {
		t.Fatalf("混合类型列表不完整：%+v", items)
	}
	other := Caller{SpaceID: "space", DeviceID: "device-other"}
	visible, err := service.List(t.Context(), other, "")
	if err != nil || len(visible) != 0 {
		t.Fatalf("owner 隔离失效：%+v %v", visible, err)
	}
	onlyUser, err := service.List(t.Context(), caller, UserReminder)
	if err != nil || len(onlyUser) != 1 || onlyUser[0].Kind != UserReminder {
		t.Fatalf("按类型过滤失效：%+v %v", onlyUser, err)
	}
	status, err := service.Status(t.Context(), caller, "")
	if err != nil || status["total"] != 2 || status["enabled"] != 2 {
		t.Fatalf("混合类型状态汇总错误：%+v %v", status, err)
	}
	otherStatus, err := service.Status(t.Context(), other, "")
	if err != nil || otherStatus["total"] != 0 {
		t.Fatalf("状态汇总 owner 隔离失效：%+v %v", otherStatus, err)
	}
}

func TestReminderDefaultsToSystemTimezoneButKeepsExplicitAnchor(t *testing.T) {
	t.Setenv("TZ", "America/New_York")
	service, _, _, _ := newReminderTestService(t)
	caller := Caller{SpaceID: "space", DeviceID: "device"}
	request := newReminderRequest()
	request.RequestID = "system-tz"
	request.Timezone = ""
	item, err := service.Create(t.Context(), caller, request, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if item.Timezone != "America/New_York" {
		t.Fatalf("默认时区未取系统本地：%s", item.Timezone)
	}
	explicit := newReminderRequest()
	explicit.RequestID = "explicit-tz"
	explicit.Timezone = "Asia/Tokyo"
	explicitItem, err := service.Create(t.Context(), caller, explicit, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if explicitItem.Timezone != "Asia/Tokyo" {
		t.Fatalf("显式时区被覆盖：%s", explicitItem.Timezone)
	}
}

func TestReminderCreateWithoutSenderCharacterIsAllowed(t *testing.T) {
	service, _, _, _ := newReminderTestService(t)
	caller := Caller{SpaceID: "space", DeviceID: "device"}
	request := newReminderRequest()
	request.RequestID = "no-sender"
	request.CharacterID = ""
	request.ConversationID = ""
	item, err := service.Create(t.Context(), caller, request, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if item.CharacterID != "" {
		t.Fatalf("来源角色被强制回填：%s", item.CharacterID)
	}
}

func TestConsecutiveProactiveTriggersAreNotRejectedByHistoryOrInterval(t *testing.T) {
	service, scheduler, _, _ := newReminderTestService(t)
	service.deps.CheckPolicy = func(_ context.Context, _ *Reminder) (string, error) { return "", nil }
	caller := Caller{SpaceID: "space", DeviceID: "device"}
	items := []*Reminder{}
	for _, requestID := range []string{"consecutive-a", "consecutive-b"} {
		request := newReminderRequest()
		request.RequestID = requestID
		request.Kind = ProactiveTask
		request.Policy = &ProactivePolicy{Enabled: true}
		item, err := service.Create(t.Context(), caller, request, "manual")
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	for _, item := range items {
		trigger, err := service.TriggerNow(t.Context(), caller, item.ID, item.Generation)
		if err != nil {
			t.Fatal(err)
		}
		result, err := scheduler.GetExecutor().Execute(t.Context(), trigger)
		if err != nil || result.Status != schedule.RunStatusCompleted {
			t.Fatalf("连续触发被拒绝：%+v %v", result, err)
		}
	}
}

func TestReminderArchiveToleratesLegacyFrequencyFieldsWithoutAutoEnable(t *testing.T) {
	service, _, _, _ := newReminderTestService(t)
	caller := Caller{SpaceID: "space", DeviceID: "device"}
	request := newReminderRequest()
	request.RequestID = "legacy-archive"
	request.Kind = ProactiveTask
	request.Policy = &ProactivePolicy{Enabled: true}
	if _, err := service.Create(t.Context(), caller, request, "manual"); err != nil {
		t.Fatal(err)
	}
	archive, err := service.ExportTaskArchive(t.Context(), caller, "")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(archive.Tasks[0].Configuration)
	if err != nil {
		t.Fatal(err)
	}
	var configuration map[string]any
	if err := json.Unmarshal(encoded, &configuration); err != nil {
		t.Fatal(err)
	}
	configuration["policy"] = map[string]any{"enabled": false, "activeLevel": 0, "minInterval": 60, "maxPerDay": 3, "ruleMaxPerDay": 2, "maxDailyCalls": 4, "unrepliedSlowdownEnabled": true, "unrepliedSlowdownAfter": 2, "unrepliedCooldownMultiplier": 2, "unrepliedRecoveryOnReply": true, "quietStart": "23:00", "quietEnd": "07:00", "ruleQuietStart": "22:00", "ruleQuietEnd": "08:00"}
	encoded, err = json.Marshal(configuration)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &archive.Tasks[0].Configuration); err != nil {
		t.Fatal(err)
	}
	target, _, _, _ := newReminderTestService(t)
	if err := target.RestoreTaskArchive(t.Context(), caller, dataportability.ImportRequest{CharacterPolicy: dataportability.CollisionReplace}, archive); err != nil {
		t.Fatal(err)
	}
	items, err := target.List(t.Context(), caller, ProactiveTask)
	if err != nil || len(items) != 1 {
		t.Fatalf("旧备份未恢复：%+v %v", items, err)
	}
	if items[0].Enabled != 0 || !items[0].Paused {
		t.Fatal("旧备份恢复被自动启用")
	}
}

func TestReminderExecuteNoLongerScansHistoryForProactiveFrequency(t *testing.T) {
	service, scheduler, _, _ := newReminderTestService(t)
	service.deps.Settings = reminderCleanupSettings{}
	called := false
	service.deps.CheckPolicy = func(_ context.Context, item *Reminder) (string, error) {
		called = true
		if item.Kind != ProactiveTask {
			t.Fatalf("策略回调收到错误任务类型：%s", item.Kind)
		}
		return "", nil
	}
	caller := Caller{SpaceID: "space", DeviceID: "device"}
	request := newReminderRequest()
	request.RequestID = "proactive-execute"
	request.Kind = ProactiveTask
	request.Policy = &ProactivePolicy{Enabled: true}
	item, err := service.Create(t.Context(), caller, request, "manual")
	if err != nil {
		t.Fatal(err)
	}
	trigger, err := service.TriggerNow(t.Context(), caller, item.ID, item.Generation)
	if err != nil {
		t.Fatal(err)
	}
	result, err := scheduler.GetExecutor().Execute(t.Context(), trigger)
	if err != nil || result.Status != schedule.RunStatusCompleted {
		t.Fatalf("主动任务执行失败：%+v %v", result, err)
	}
	if !called {
		t.Fatal("策略回调未执行")
	}
}
