// SPDX-FileCopyrightText: 2026 彭旭
// SPDX-License-Identifier: AGPL-3.0-only
package system

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func newAppConfigTestService(t *testing.T) *service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "app.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AppSetting{}); err != nil {
		t.Fatal(err)
	}
	return &service{db: db}
}

func TestUpdateAppConfigValidatesAndPersistsSettings(t *testing.T) {
	svc := newAppConfigTestService(t)
	ctx := context.Background()
	result, err := svc.UpdateAppConfigContext(ctx, map[string]interface{}{
		"theme":    "midnight",
		"language": "en-US",
		"timezone": "Asia/Tokyo",
		"settings": map[string]interface{}{
			"task_runtime_max_concurrent": "8",
			"theme_mode":                  "light",
			"custom_pref":                 "abc",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["theme"] != "midnight" || result["language"] != "en-US" || result["timezone"] != "Asia/Tokyo" {
		t.Fatalf("unexpected result: %v", result)
	}
	settings, _ := result["settings"].(map[string]interface{})
	if settings["task_runtime_max_concurrent"] != "8" || settings["theme_mode"] != "light" || settings["custom_pref"] != "abc" {
		t.Fatalf("unexpected settings: %v", settings)
	}
}

func TestUpdateAppConfigRejectsInvalidSettings(t *testing.T) {
	cases := []struct {
		name string
		body map[string]interface{}
		want string
	}{
		{
			name: "invalid timezone",
			body: map[string]interface{}{"timezone": "Mars/Olympus"},
			want: "配置项 timezone 的值不是合法时区",
		},
		{
			name: "invalid language",
			body: map[string]interface{}{"language": "中文"},
			want: "配置项 language 的值不是合法的语言标记",
		},
		{
			name: "invalid setting key",
			body: map[string]interface{}{"settings": map[string]interface{}{"QA_Key": "1"}},
			want: "配置项名称不合法",
		},
		{
			name: "non string top level",
			body: map[string]interface{}{"theme": 42.0},
			want: "配置项 theme 的值类型无效",
		},
		{
			name: "non string nested",
			body: map[string]interface{}{"settings": map[string]interface{}{"task_runtime_max_concurrent": 4.0}},
			want: "配置项 task_runtime_max_concurrent 的值类型无效",
		},
		{
			name: "settings not object",
			body: map[string]interface{}{"settings": []interface{}{"a"}},
			want: "配置块 settings 的值类型无效",
		},
		{
			name: "value too long",
			body: map[string]interface{}{"settings": map[string]interface{}{"theme": strings.Repeat("x", maxAppSettingValueLength+1)}},
			want: "的值过长",
		},
		{
			name: "concurrency out of range",
			body: map[string]interface{}{"settings": map[string]interface{}{"task_runtime_max_concurrent": "0"}},
			want: "超出范围 1-64",
		},
		{
			name: "invalid theme mode",
			body: map[string]interface{}{"settings": map[string]interface{}{"theme_mode": "neon"}},
			want: "配置项 theme_mode 的值不受支持",
		},
		{
			name: "invalid accent color",
			body: map[string]interface{}{"settings": map[string]interface{}{"theme_accent_color": "red"}},
			want: "不是合法的 #RRGGBB 颜色",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			svc := newAppConfigTestService(t)
			ctx := context.Background()
			if _, err := svc.UpdateAppConfigContext(ctx, map[string]interface{}{"language": "zh-CN", "timezone": "Asia/Shanghai"}); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.UpdateAppConfigContext(ctx, testCase.body); err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("err=%v, want contains %q", err, testCase.want)
			}
			if svc.getAppSetting("language") != "zh-CN" || svc.getAppSetting("timezone") != "Asia/Shanghai" {
				t.Fatal("rejected update must not persist any setting")
			}
		})
	}
}

func TestUpdateThemeRejectsInvalidValues(t *testing.T) {
	svc := newAppConfigTestService(t)
	ctx := context.Background()
	if _, err := svc.UpdateThemeContext(ctx, map[string]interface{}{"preset": "midnight", "mode": "dark", "accentColor": "#AABBCC"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateThemeContext(ctx, map[string]interface{}{"accentColor": "#12345"}); err == nil || !strings.Contains(err.Error(), "#RRGGBB") {
		t.Fatalf("err=%v", err)
	}
	if _, err := svc.UpdateThemeContext(ctx, map[string]interface{}{"mode": "neon"}); err == nil || !strings.Contains(err.Error(), "theme_mode") {
		t.Fatalf("err=%v", err)
	}
	if svc.getAppSetting("theme") != "midnight" || svc.getAppSetting("theme_accent_color") != "#AABBCC" {
		t.Fatal("rejected theme update must not persist")
	}
}

func TestUpdateAppConfigExpectedRevisionConflictDoesNotOverwrite(t *testing.T) {
	svc := newAppConfigTestService(t)
	ctx := context.Background()
	if _, err := svc.UpdateAppConfigContext(ctx, map[string]interface{}{"language": "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.UpdateAppConfigContext(ctx, map[string]interface{}{"language": "en-US", "expectedRevision": 2.0})
	if err == nil || !strings.Contains(err.Error(), "revision conflict") {
		t.Fatalf("err=%v", err)
	}
	if svc.getAppSetting("language") != "zh-CN" {
		t.Fatalf("stale write overwrote value: %q", svc.getAppSetting("language"))
	}
}

func TestUpdateAppConfigEmptyValuePersists(t *testing.T) {
	svc := newAppConfigTestService(t)
	result, err := svc.UpdateAppConfigContext(context.Background(), map[string]interface{}{
		"settings": map[string]interface{}{"setup_step": ""},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if result["writeStatus"] != "verified" {
		t.Fatalf("writeStatus=%v", result["writeStatus"])
	}
	if svc.getAppSetting("setup_step") != "" {
		t.Fatalf("empty setup_step not persisted")
	}
}

func TestUpdateAppConfigBatchConflictRollsBackEveryKey(t *testing.T) {
	svc := newAppConfigTestService(t)
	ctx := context.Background()
	if _, err := svc.UpdateAppConfigContext(ctx, map[string]interface{}{"language": "zh-CN", "theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.UpdateAppConfigContext(ctx, map[string]interface{}{
		"language": "en-US",
		"theme":    "light",
		"expectedRevisions": map[string]interface{}{
			"theme": 99.0,
		},
	})
	if err == nil || !strings.Contains(err.Error(), "revision conflict") {
		t.Fatalf("err=%v", err)
	}
	if svc.getAppSetting("language") != "zh-CN" || svc.getAppSetting("theme") != "dark" {
		t.Fatalf("partial batch persisted: language=%q theme=%q", svc.getAppSetting("language"), svc.getAppSetting("theme"))
	}
}

func TestUpdateAppConfigRejectsUnconsumedRuntimeSetting(t *testing.T) {
	svc := newAppConfigTestService(t)
	svc.AttachSettingsCatalog(NewSettingsCatalog())
	_, err := svc.UpdateAppConfigContext(context.Background(), map[string]interface{}{
		"settings": map[string]interface{}{"rsi.auto_evolve": "true"},
	})
	if err == nil || !errors.Is(err, ErrSettingNoConsumer) {
		t.Fatalf("err=%v want ErrSettingNoConsumer", err)
	}
	if value, revision, _ := NewSettingsStore(svc.db).Get("rsi.auto_evolve"); value != "" || revision != 0 {
		t.Fatalf("unconsumed runtime setting persisted: value=%q revision=%d", value, revision)
	}
}

func TestUpdateAppConfigNotifiesRegisteredConsumerAndVerifies(t *testing.T) {
	svc := newAppConfigTestService(t)
	catalog := NewSettingsCatalog()
	svc.AttachSettingsCatalog(catalog)
	applied := ""
	if err := catalog.RegisterConsumer("rsi.auto_reflect", SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error { applied = value; return nil },
		ReadFn:  func(_ context.Context, _ string) (string, bool, error) { return applied, applied != "", nil },
	}); err != nil {
		t.Fatal(err)
	}
	result, err := svc.UpdateAppConfigContext(context.Background(), map[string]interface{}{
		"settings": map[string]interface{}{"rsi.auto_reflect": "false"},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if applied != "false" {
		t.Fatalf("consumer applied=%q", applied)
	}
	if result["writeStatus"] != "verified" {
		t.Fatalf("writeStatus=%v writes=%v", result["writeStatus"], result["writes"])
	}
}

func TestUpdateThemeExpectedRevisionConflictKeepsTheme(t *testing.T) {
	svc := newAppConfigTestService(t)
	ctx := context.Background()
	if _, err := svc.UpdateThemeContext(ctx, map[string]interface{}{"preset": "midnight"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.UpdateThemeContext(ctx, map[string]interface{}{"preset": "azure", "expectedRevision": 3.0})
	if err == nil || !strings.Contains(err.Error(), "revision conflict") {
		t.Fatalf("err=%v", err)
	}
	if svc.getAppSetting("theme") != "midnight" {
		t.Fatalf("theme overwritten: %q", svc.getAppSetting("theme"))
	}
}

func TestUpdateAppConfigSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&AppSetting{}); err != nil {
		t.Fatal(err)
	}
	svc := &service{db: db}
	if _, err := svc.UpdateAppConfigContext(context.Background(), map[string]interface{}{"language": "en-US", "theme": "navy"}); err != nil {
		t.Fatal(err)
	}
	reopened, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	fresh := &service{db: reopened}
	if fresh.getAppSetting("language") != "en-US" || fresh.getAppSetting("theme") != "navy" {
		t.Fatalf("restart lost settings: language=%q theme=%q", fresh.getAppSetting("language"), fresh.getAppSetting("theme"))
	}
}

func TestUpdateAppConfigRejectsUnknownExpectedRevisionKey(t *testing.T) {
	svc := newAppConfigTestService(t)
	_, err := svc.UpdateAppConfigContext(context.Background(), map[string]interface{}{
		"language":          "en-US",
		"expectedRevisions": map[string]interface{}{"theme_mode": 1.0},
	})
	if err == nil || !strings.Contains(err.Error(), "未提交的配置项") {
		t.Fatalf("err=%v", err)
	}
}

func TestUpdateAppConfigRejectsInvalidExpectedRevisionType(t *testing.T) {
	svc := newAppConfigTestService(t)
	_, err := svc.UpdateAppConfigContext(context.Background(), map[string]interface{}{
		"language":         "en-US",
		"expectedRevision": "stale",
	})
	if err == nil || !strings.Contains(err.Error(), "期望版本类型无效") {
		t.Fatalf("err=%v", err)
	}
}

func TestUpdateAppConfigRejectsNonWritableCatalogKey(t *testing.T) {
	svc := newAppConfigTestService(t)
	svc.AttachSettingsCatalog(NewSettingsCatalog())
	_, err := svc.UpdateAppConfigContext(context.Background(), map[string]interface{}{
		"settings": map[string]interface{}{"features.route-inventory": "true"},
	})
	if err == nil || !errors.Is(err, ErrSettingNotWritable) {
		t.Fatalf("err=%v want ErrSettingNotWritable", err)
	}
}

func TestSetAppSettingGoesThroughUnifiedCASPath(t *testing.T) {
	svc := newAppConfigTestService(t)
	svc.setAppSetting("audit_enabled", "true")
	store := NewSettingsStore(svc.db)
	value, revision, err := store.Get("audit_enabled")
	if err != nil || value != "true" || revision != 1 {
		t.Fatalf("first write value=%q revision=%d err=%v", value, revision, err)
	}
	svc.setAppSetting("audit_enabled", "false")
	value, revision, err = store.Get("audit_enabled")
	if err != nil || value != "false" || revision != 2 {
		t.Fatalf("second write value=%q revision=%d err=%v", value, revision, err)
	}
}
