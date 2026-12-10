package system

import (
	"context"
	"fmt"
)

// SettingApplyHooks carries the runtime-consumer side effects of a successful
// setting write. They are injected so the store-level plan stays free of
// consumer wiring while every production caller funnels through one path.
type SettingApplyHooks struct {
	NotifyApplied     func(ctx context.Context, key, value string) error
	ReadConsumerState func(ctx context.Context, key string) (string, bool, error)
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
	if hooks.NotifyApplied == nil && hooks.ReadConsumerState == nil {
		return result, nil
	}
	result.WriteStatus = "unknown"
	if hooks.NotifyApplied != nil {
		if err := hooks.NotifyApplied(ctx, result.Key, result.Value); err != nil {
			return result, fmt.Errorf("system: notify consumers after setting %q: %w", result.Key, err)
		}
	}
	if hooks.ReadConsumerState != nil {
		state, hasState, err := hooks.ReadConsumerState(ctx, result.Key)
		if err != nil {
			return result, fmt.Errorf("system: read consumer state for %q: %w", result.Key, err)
		}
		if hasState && state != result.Value {
			return result, fmt.Errorf("%w: key=%q consumer state=%q store value=%q", ErrSettingVerifyFailed, result.Key, state, result.Value)
		}
	}
	result.WriteStatus = "verified"
	return result, nil
}
