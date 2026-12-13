package system

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// SettingApplyHooks carries the runtime-consumer side effects of a successful
// setting write. They are injected so the store-level plan stays free of
// consumer wiring while every production caller funnels through one path.
type SettingApplyHooks struct {
	NotifyApplied     func(ctx context.Context, key, value string) error
	ReadConsumerState func(ctx context.Context, key string) (string, bool, error)
	ConsumerRequired  func(ctx context.Context, key string) bool
}

// ApplySettingPlanAndConsume is the single authoritative setting write path:
// CAS write + store readback (ApplySettingPlan) followed by consumer
// notification and consumer-state reconciliation. A failed or inconsistent
// consumer state degrades the result to "unknown" and returns the original
// error instead of claiming success.
func ApplySettingPlanAndConsume(ctx context.Context, store SettingCASStore, plan SettingPlan, hooks SettingApplyHooks) (SettingApplyResult, error) {
	result, err := ApplySettingPlan(ctx, store, plan)
	if err != nil || !result.Changed {
		return result, err
	}
	results, consumeErr := ConsumeSettingBatch(ctx, []SettingApplyResult{result}, hooks)
	return results[0], consumeErr
}

type SettingBatchItem struct {
	Key              string
	Value            string
	ExpectedRevision *int64
}

type SettingBatchResult struct {
	Items       []SettingApplyResult `json:"items"`
	WriteStatus string               `json:"writeStatus"`
}

func ApplySettingBatch(ctx context.Context, store SettingCASStore, items []SettingBatchItem) (SettingBatchResult, error) {
	result := SettingBatchResult{}
	if store == nil {
		return result, fmt.Errorf("%w: store is nil", ErrSettingPlanInvalid)
	}
	if len(items) == 0 {
		result.WriteStatus = "verified"
		return result, nil
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			return result, fmt.Errorf("%w: key is empty", ErrSettingPlanInvalid)
		}
		if _, duplicate := seen[key]; duplicate {
			return result, fmt.Errorf("%w: duplicate key %q", ErrSettingPlanInvalid, key)
		}
		seen[key] = struct{}{}
		if item.ExpectedRevision != nil && *item.ExpectedRevision < 0 {
			return result, fmt.Errorf("%w: expected revision=%d", ErrSettingPlanInvalid, *item.ExpectedRevision)
		}
	}
	for _, item := range items {
		plan := SettingPlan{Key: strings.TrimSpace(item.Key), TargetValue: item.Value}
		if item.ExpectedRevision != nil {
			plan.ExpectedRevision = *item.ExpectedRevision
		} else {
			_, currentRevision, err := store.Get(plan.Key)
			if err != nil {
				result.WriteStatus = "not_applied"
				return result, fmt.Errorf("system: read setting %q: %w", plan.Key, err)
			}
			plan.ExpectedRevision = currentRevision
		}
		applied, err := applySettingPlan(ctx, store, plan, true)
		result.Items = append(result.Items, applied)
		if err != nil {
			result.WriteStatus = "not_applied"
			return result, err
		}
	}
	result.WriteStatus = batchWriteStatus(result.Items)
	return result, nil
}

func ConsumeSettingBatch(ctx context.Context, results []SettingApplyResult, hooks SettingApplyHooks) ([]SettingApplyResult, error) {
	out := append([]SettingApplyResult(nil), results...)
	var joined error
	for index := range out {
		item := &out[index]
		if !item.Changed {
			continue
		}
		if hooks.NotifyApplied == nil && hooks.ReadConsumerState == nil && hooks.ConsumerRequired == nil {
			continue
		}
		required := hooks.ConsumerRequired != nil && hooks.ConsumerRequired(ctx, item.Key)
		if required && hooks.ReadConsumerState == nil {
			item.WriteStatus = "unknown"
			joined = errors.Join(joined, fmt.Errorf("%w: key=%q", ErrSettingNoConsumer, item.Key))
			continue
		}
		item.WriteStatus = "unknown"
		if hooks.NotifyApplied != nil {
			if err := hooks.NotifyApplied(ctx, item.Key, item.Value); err != nil {
				joined = errors.Join(joined, fmt.Errorf("system: notify consumers after setting %q: %w", item.Key, err))
				continue
			}
		}
		if hooks.ReadConsumerState != nil {
			state, hasState, err := hooks.ReadConsumerState(ctx, item.Key)
			if err != nil {
				joined = errors.Join(joined, fmt.Errorf("system: read consumer state for %q: %w", item.Key, err))
				continue
			}
			if required && !hasState {
				joined = errors.Join(joined, fmt.Errorf("%w: key=%q", ErrSettingNoConsumer, item.Key))
				continue
			}
			if hasState && state != item.Value {
				joined = errors.Join(joined, fmt.Errorf("%w: key=%q consumer state=%q store value=%q", ErrSettingVerifyFailed, item.Key, state, item.Value))
				continue
			}
		}
		item.WriteStatus = "verified"
	}
	return out, joined
}

func batchWriteStatus(items []SettingApplyResult) string {
	status := "verified"
	for _, item := range items {
		if !item.Changed {
			continue
		}
		switch item.WriteStatus {
		case "unknown":
			return "unknown"
		case "applied_unverified":
			status = "applied_unverified"
		}
	}
	return status
}
