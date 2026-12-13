package system

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"github.com/u-ai/backend/internal/configwrite"
	"gorm.io/gorm"
)

func (s *service) applyAppSettings(ctx context.Context, settings map[string]string) (map[string]interface{}, error) {
	current, _, err := s.applyAppSettingsWithResults(ctx, settings, nil)
	return current, err
}

func (s *service) applyAppSettingsWithResults(ctx context.Context, settings map[string]string, expected map[string]int64) (map[string]interface{}, []SettingApplyResult, error) {
	normalized, err := validateAppSettings(settings)
	if err != nil {
		return nil, nil, err
	}
	keys := make([]string, 0, len(normalized))
	for key := range normalized {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]SettingBatchItem, 0, len(keys))
	for _, key := range keys {
		if s.settingsCatalog != nil {
			if desc, ok := s.settingsCatalog.Describe(key); ok {
				if !desc.Writable {
					return nil, nil, fmt.Errorf("%w: key=%q", ErrSettingNotWritable, key)
				}
				if desc.RuntimeConsumed && !s.settingsCatalog.HasConsumer(key) {
					return nil, nil, fmt.Errorf("%w: key=%q", ErrSettingNoConsumer, key)
				}
			}
		}
		item := SettingBatchItem{Key: key, Value: normalized[key]}
		if revision, ok := expected[key]; ok {
			base := revision
			item.ExpectedRevision = &base
		}
		items = append(items, item)
	}
	batch, err := s.commitSettingWrites(ctx, items)
	if err != nil {
		return nil, nil, err
	}
	current, err := s.currentAppSettings(ctx)
	if err != nil {
		return nil, batch.Items, err
	}
	results, consumeErr := s.consumeSettingWrites(ctx, batch.Items)
	for index := range results {
		results[index].Class = string(s.classifySettingKey(results[index].Key))
	}
	return current, results, consumeErr
}

func (s *service) commitSettingWrites(ctx context.Context, items []SettingBatchItem) (SettingBatchResult, error) {
	var batch SettingBatchResult
	err := configwrite.Transaction(s.db.WithContext(ctx), func(tx *gorm.DB) error {
		var applyErr error
		batch, applyErr = ApplySettingBatch(ctx, NewSettingsStore(tx), items)
		return applyErr
	})
	return batch, err
}

func (s *service) currentAppSettings(ctx context.Context) (map[string]interface{}, error) {
	var rows []struct {
		Key   string
		Value string
	}
	if err := s.db.WithContext(ctx).Model(&AppSetting{}).Select("key,value").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("system: read app settings: %w", err)
	}
	result := make(map[string]interface{}, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Value
	}
	return result, nil
}

func (s *service) consumeSettingWrites(ctx context.Context, results []SettingApplyResult) ([]SettingApplyResult, error) {
	if len(results) == 0 {
		return results, nil
	}
	hooks := SettingApplyHooks{}
	if s.settingsCatalog != nil {
		s.settingsCatalog.PruneInvalidConsumers()
		hooks.NotifyApplied = s.settingsCatalog.NotifyApplied
		hooks.ReadConsumerState = s.settingsCatalog.ReadConsumerState
		hooks.ConsumerRequired = func(_ context.Context, key string) bool {
			desc, ok := s.settingsCatalog.Describe(key)
			return ok && desc.RuntimeConsumed
		}
	}
	return ConsumeSettingBatch(ctx, results, hooks)
}

func (s *service) classifySettingKey(key string) SettingKeyClass {
	if s.settingsCatalog == nil {
		return SettingClassGeneric
	}
	return s.settingsCatalog.Classify(key)
}

func settingWriteStatus(results []SettingApplyResult) string {
	status := "verified"
	for _, result := range results {
		switch result.WriteStatus {
		case "unknown":
			return "unknown"
		case "applied_unverified":
			status = "applied_unverified"
		}
	}
	return status
}

func settingExpectedRevisions(body map[string]interface{}, keys []string) (map[string]int64, error) {
	expected := map[string]int64{}
	known := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		known[key] = struct{}{}
	}
	if raw, ok := body["expectedRevisions"]; ok {
		nested, ok := raw.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("配置块 expectedRevisions 的值类型无效，应为对象，实际为 %T", raw)
		}
		for key, value := range nested {
			if _, ok := known[key]; !ok {
				return nil, fmt.Errorf("配置块 expectedRevisions 包含未提交的配置项: %s", key)
			}
			revision, err := parseSettingRevision(value)
			if err != nil {
				return nil, fmt.Errorf("配置项 %s 的期望版本无效: %v", key, err)
			}
			expected[key] = revision
		}
	}
	if raw, ok := body["expectedRevision"]; ok {
		revision, err := parseSettingRevision(raw)
		if err != nil {
			return nil, fmt.Errorf("配置块 expectedRevision 的期望版本无效: %v", err)
		}
		for _, key := range keys {
			if _, exists := expected[key]; !exists {
				expected[key] = revision
			}
		}
	}
	return expected, nil
}

func parseSettingRevision(raw interface{}) (int64, error) {
	switch value := raw.(type) {
	case float64:
		if value < 0 || value != math.Trunc(value) {
			return 0, fmt.Errorf("期望版本必须是非负整数: %v", value)
		}
		return int64(value), nil
	case int:
		if value < 0 {
			return 0, fmt.Errorf("期望版本必须是非负整数: %d", value)
		}
		return int64(value), nil
	case int64:
		if value < 0 {
			return 0, fmt.Errorf("期望版本必须是非负整数: %d", value)
		}
		return value, nil
	case json.Number:
		parsed, err := value.Int64()
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf("期望版本必须是非负整数: %v", value)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("期望版本类型无效: %T", raw)
	}
}

func (s *service) UpdateAppConfigContext(ctx context.Context, body map[string]interface{}) (map[string]interface{}, error) {
	settings := map[string]string{}
	for _, key := range []string{"theme", "language", "timezone"} {
		raw, ok := body[key]
		if !ok {
			continue
		}
		value, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("配置项 %s 的值类型无效，应为字符串，实际为 %T", key, raw)
		}
		settings[key] = value
	}
	if raw, ok := body["settings"]; ok {
		nested, ok := raw.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("配置块 settings 的值类型无效，应为对象，实际为 %T", raw)
		}
		for key, value := range nested {
			text, ok := value.(string)
			if !ok {
				return nil, fmt.Errorf("配置项 %s 的值类型无效，应为字符串，实际为 %T", key, value)
			}
			settings[key] = text
		}
	}
	normalized, err := validateAppSettings(settings)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(normalized))
	for key := range normalized {
		keys = append(keys, key)
	}
	expected, err := settingExpectedRevisions(body, keys)
	if err != nil {
		return nil, err
	}
	current, results, err := s.applyAppSettingsWithResults(ctx, normalized, expected)
	if err != nil {
		return nil, err
	}
	language, _ := current["language"].(string)
	if language == "" {
		language = "zh-CN"
	}
	timezone, _ := current["timezone"].(string)
	if timezone == "" {
		timezone = "Asia/Shanghai"
	}
	theme, _ := current["theme"].(string)
	return map[string]interface{}{"theme": theme, "language": language, "timezone": timezone, "settings": current, "writeStatus": settingWriteStatus(results), "writes": results}, nil
}

func (s *service) UpdateThemeContext(ctx context.Context, body map[string]interface{}) (map[string]interface{}, error) {
	settings := map[string]string{}
	for _, key := range []string{"preset", "theme"} {
		raw, ok := body[key]
		if !ok {
			continue
		}
		value, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("配置项 %s 的值类型无效，应为字符串，实际为 %T", key, raw)
		}
		settings["theme"] = value
	}
	if raw, ok := body["accentColor"]; ok {
		value, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("配置项 accentColor 的值类型无效，应为字符串，实际为 %T", raw)
		}
		settings["theme_accent_color"] = value
	}
	if raw, ok := body["mode"]; ok {
		value, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("配置项 mode 的值类型无效，应为字符串，实际为 %T", raw)
		}
		settings["theme_mode"] = value
	}
	normalized, err := validateAppSettings(settings)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(normalized))
	for key := range normalized {
		keys = append(keys, key)
	}
	expected, err := settingExpectedRevisions(body, keys)
	if err != nil {
		return nil, err
	}
	current, results, err := s.applyAppSettingsWithResults(ctx, normalized, expected)
	if err != nil {
		return nil, err
	}
	theme, _ := current["theme"].(string)
	if theme == "" {
		theme = "dark"
	}
	mode, _ := current["theme_mode"].(string)
	if mode == "" {
		mode = "dark"
	}
	accent, _ := current["theme_accent_color"].(string)
	return map[string]interface{}{"preset": theme, "theme": theme, "mode": mode, "accentColor": accent, "writeStatus": settingWriteStatus(results), "writes": results}, nil
}
