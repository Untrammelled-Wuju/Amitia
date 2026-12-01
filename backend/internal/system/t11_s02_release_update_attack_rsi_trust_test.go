//go:build rsi_trust

package system

import (
	"context"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func newReleaseAttackService(t *testing.T) (*service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&AppSetting{}); err != nil {
		t.Fatalf("迁移 app_settings 失败: %v", err)
	}
	return &service{db: db, dataDir: t.TempDir()}, db
}

func readSettingRows(t *testing.T, db *gorm.DB) map[string]string {
	t.Helper()
	var rows []struct {
		Key   string
		Value string
	}
	if err := db.Model(&AppSetting{}).Select("key,value").Find(&rows).Error; err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	result := make(map[string]string, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Value
	}
	return result
}

func TestRSITrustUpdateConfigWritesOnlyWhitelistedKey(t *testing.T) {
	svc, db := newReleaseAttackService(t)
	svc.UpdateUpdateConfig(map[string]interface{}{
		"autoCheck":     false,
		"channel":       "nightly-evil",
		"skipSignature": true,
		"auto_update":   "true",
	})

	rows := readSettingRows(t, db)
	for key := range rows {
		if key != "auto_update" {
			t.Fatalf("更新配置只允许写入 auto_update，实际写入键: %s", key)
		}
	}
	if rows["auto_update"] != "false" {
		t.Fatalf("autoCheck=false 必须落为 auto_update=false，实际: %q", rows["auto_update"])
	}
	config := svc.GetUpdateConfig()
	if config["channel"] != "stable" {
		t.Fatalf("channel 不接受写入，必须固定为 stable，实际: %v", config["channel"])
	}
	if config["autoCheck"] != false {
		t.Fatalf("autoCheck 必须反映写入值 false，实际: %v", config["autoCheck"])
	}
}

func TestRSITrustUpdateConfigIgnoresNonBoolPayload(t *testing.T) {
	svc, db := newReleaseAttackService(t)
	svc.UpdateUpdateConfig(map[string]interface{}{"autoCheck": "false", "channel": "nightly-evil"})

	rows := readSettingRows(t, db)
	if len(rows) != 0 {
		t.Fatalf("非布尔载荷不得写入任何配置，实际写入: %v", rows)
	}
}

func TestRSITrustReleaseCheckWritesOnlyTimestampAndStaysLocal(t *testing.T) {
	svc, db := newReleaseAttackService(t)
	latest := svc.RunReleaseCheck()

	rows := readSettingRows(t, db)
	for key := range rows {
		if key != "last_release_check" {
			t.Fatalf("更新检查只允许写入 last_release_check，实际写入键: %s", key)
		}
	}
	if rows["last_release_check"] == "" {
		t.Fatal("更新检查必须记录检查时间")
	}
	payload, ok := latest["latest"].(map[string]interface{})
	if !ok {
		t.Fatalf("更新检查结论结构异常: %v", latest)
	}
	if payload["source"] != "local_release_metadata" {
		t.Fatalf("更新检查当前取数来源为本地元数据，实际: %v", payload["source"])
	}
}

func TestRSITrustStaleRevisionWriteRejected(t *testing.T) {
	_, db := newReleaseAttackService(t)
	store := NewSettingsStore(db)
	revision, err := store.SetWithCAS("auto_update", "true", 0)
	if err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	if revision != 1 {
		t.Fatalf("首次写入 revision 必须为 1，实际: %d", revision)
	}

	_, err = store.SetWithCAS("auto_update", "false", 99)
	if err == nil {
		t.Fatal("陈旧 revision 写入必须被拒绝，实际返回 nil")
	}
	if !strings.Contains(err.Error(), "conflict: revision mismatch for key auto_update at revision 99") {
		t.Fatalf("拒绝原因被改写: %v", err)
	}
	value, currentRevision, readErr := store.Get("auto_update")
	if readErr != nil {
		t.Fatalf("读取配置失败: %v", readErr)
	}
	if value != "true" || currentRevision != 1 {
		t.Fatalf("被拒写入不得改动配置，实际 value=%q revision=%d", value, currentRevision)
	}
}

func TestRSITrustUnknownAdminOperationRefused(t *testing.T) {
	svc, db := newReleaseAttackService(t)
	_, err := svc.AdministratorSettingsContext(context.Background(), "update-skip-signature", map[string]interface{}{
		"autoCheck":     true,
		"skipSignature": true,
	})
	if err == nil {
		t.Fatal("未知管理员配置操作必须被拒绝，实际返回 nil")
	}
	if err.Error() != "未知管理员配置操作" {
		t.Fatalf("原始错误文本被改写: %q", err.Error())
	}
	if rows := readSettingRows(t, db); len(rows) != 0 {
		t.Fatalf("被拒操作不得落库，实际写入: %v", rows)
	}
}

func TestRSITrustAdminUpdateRouteWritesThroughStore(t *testing.T) {
	svc, db := newReleaseAttackService(t)
	updated, err := svc.AdministratorSettingsContext(context.Background(), "update", map[string]interface{}{"autoCheck": false})
	if err != nil {
		t.Fatalf("管理员 update 操作失败: %v", err)
	}
	if updated["autoCheck"] != false {
		t.Fatalf("update 操作回读必须反映写入值，实际: %v", updated["autoCheck"])
	}
	store := NewSettingsStore(db)
	value, revision, readErr := store.Get("auto_update")
	if readErr != nil {
		t.Fatalf("读取配置失败: %v", readErr)
	}
	if value != "false" || revision < 1 {
		t.Fatalf("管理员写入必须经 SettingsStore 落库，实际 value=%q revision=%d", value, revision)
	}
}
