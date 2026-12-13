package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/attention"
	"github.com/u-ai/backend/internal/character"
	"github.com/u-ai/backend/internal/reminder"
	"github.com/u-ai/backend/internal/temporal"
	"github.com/u-ai/backend/pkg/app"
	"gorm.io/gorm"
)

func newReminderPolicyFixture(t *testing.T) (*AppServices, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "policy.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&attention.BudgetPolicy{}, &attention.Event{}, &temporal.Profile{}); err != nil {
		t.Fatal(err)
	}
	return &AppServices{DB: db, Attention: attention.NewService(db), Temporal: temporal.NewService(temporal.NewRepository(db), temporal.SystemClock{})}, db
}

func proactivePolicyItem(space string) *reminder.Reminder {
	return &reminder.Reminder{Kind: reminder.ProactiveTask, Caller: reminder.Caller{SpaceID: space}, Timezone: "Local", Policy: &reminder.ProactivePolicy{Enabled: true}}
}

func TestProactivePolicyIgnoresAttentionBudgetAndHistory(t *testing.T) {
	services, db := newReminderPolicyFixture(t)
	policy := attention.DefaultPolicy("space")
	policy.ShadowMode = false
	policy.MaxInterruptionsPerDay = 1
	if _, err := services.Attention.PutPolicy(t.Context(), policy); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&attention.Event{SpaceID: "space", SourceKind: "proactive", EventKind: "proactive", DeliveryState: "sent", CreatedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	result, err := services.Attention.Check(t.Context(), attention.CheckInput{SpaceID: "space", SourceKind: "proactive", SourceID: "exhausted", IdempotencyKey: "exhausted"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Allowed {
		t.Fatal("注意力预算未按测试配置耗尽")
	}
	reason, err := checkProactivePolicy(t.Context(), services, proactivePolicyItem("space"))
	if err != nil {
		t.Fatal(err)
	}
	if reason != "" {
		t.Fatalf("主动任务仍被注意力预算阻断：%s", reason)
	}
}

func TestProactivePolicyQuietWindowFollowsSystemTime(t *testing.T) {
	for _, test := range []struct {
		name   string
		window string
		want   string
	}{{"quiet", `{"enabled":true,"start":"00:00","end":"23:59"}`, "免打扰时段"}, {"off", `{"enabled":false}`, ""}} {
		t.Run(test.name, func(t *testing.T) {
			services, _ := newReminderPolicyFixture(t)
			if _, err := services.Temporal.SaveProfile(t.Context(), temporal.OwnerSpace, "space", temporal.Profile{Locale: "zh-CN", CalendarSystem: "gregorian", Hemisphere: "north", QuietHoursJSON: test.window, Enabled: true}); err != nil {
				t.Fatal(err)
			}
			reason, err := checkProactivePolicy(t.Context(), services, proactivePolicyItem("space"))
			if err != nil {
				t.Fatal(err)
			}
			if reason != test.want {
				t.Fatalf("安静策略判断错误：%q want %q", reason, test.want)
			}
		})
	}
}

func TestDefaultCharacterResolutionRequiresUniqueEnabledDefault(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "character.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&character.Character{}); err != nil {
		t.Fatal(err)
	}
	repo := character.NewRepository(app.NewAppContext(db, nil))
	if _, err := repo.GetRuntimeProfile(""); err == nil {
		t.Fatal("无默认角色时发生了兜底")
	}
	for _, id := range []string{"role-a", "role-b"} {
		if err := repo.Create(&character.Character{ID: id, Name: id, SpaceID: "space", Status: "enabled", IsDefault: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.GetRuntimeProfile(""); err == nil {
		t.Fatal("默认角色冲突时未明确失败")
	}
	if err := db.Model(&character.Character{}).Where("id = ?", "role-b").Update("is_default", 0).Error; err != nil {
		t.Fatal(err)
	}
	profile, err := repo.GetRuntimeProfile("")
	if err != nil || profile.CharacterID != "role-a" {
		t.Fatalf("唯一默认角色解析失败：%+v %v", profile, err)
	}
	spaceRepo, ok := repo.(interface {
		GetRuntimeProfileForSpace(string, string) (*character.RoleRuntimeProfile, error)
	})
	if !ok {
		t.Fatal("角色仓库未暴露空间默认角色查询")
	}
	if _, err := spaceRepo.GetRuntimeProfileForSpace("", "other-space"); err == nil {
		t.Fatal("跨 Space 默认角色发生串用")
	}
}

func TestProactivePolicyDisabledStillSkips(t *testing.T) {
	services, _ := newReminderPolicyFixture(t)
	item := proactivePolicyItem("space")
	item.Policy.Enabled = false
	reason, err := checkProactivePolicy(t.Context(), services, item)
	if err != nil || reason == "" {
		t.Fatalf("停用策略未跳过：%q %v", reason, err)
	}
}
