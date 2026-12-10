package system

import (
	"context"
	"errors"
	"testing"
)

func TestApplySettingPlanAndConsumeUnifiesNotificationAndReadback(t *testing.T) {
	newStore := func() *fakeSettingStore {
		store := newFakeSettingStore()
		store.values["mode"] = "dark"
		store.revisions["mode"] = 1
		return store
	}

	t.Run("verified when store readback matches", func(t *testing.T) {
		result, err := ApplySettingPlanAndConsume(context.Background(), newStore(), SettingPlan{Key: "mode", ExpectedRevision: 1, TargetValue: "light"}, SettingApplyHooks{})
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if result.WriteStatus != "verified" || !result.Changed {
			t.Fatalf("result=%+v", result)
		}
	})

	t.Run("unknown and error when consumer notify fails", func(t *testing.T) {
		notifyErr := errors.New("consumer unavailable")
		result, err := ApplySettingPlanAndConsume(context.Background(), newStore(), SettingPlan{Key: "mode", ExpectedRevision: 1, TargetValue: "system"}, SettingApplyHooks{
			NotifyApplied: func(ctx context.Context, key, value string) error { return notifyErr },
		})
		if !errors.Is(err, notifyErr) {
			t.Fatalf("err=%v want original consumer error", err)
		}
		if result.WriteStatus != "unknown" {
			t.Fatalf("writeStatus=%q want unknown", result.WriteStatus)
		}
	})

	t.Run("unknown and error when consumer state diverges", func(t *testing.T) {
		result, err := ApplySettingPlanAndConsume(context.Background(), newStore(), SettingPlan{Key: "mode", ExpectedRevision: 1, TargetValue: "auto"}, SettingApplyHooks{
			NotifyApplied:     func(ctx context.Context, key, value string) error { return nil },
			ReadConsumerState: func(ctx context.Context, key string) (string, bool, error) { return "light", true, nil },
		})
		if !errors.Is(err, ErrSettingVerifyFailed) {
			t.Fatalf("err=%v want ErrSettingVerifyFailed", err)
		}
		if result.WriteStatus != "unknown" {
			t.Fatalf("writeStatus=%q want unknown", result.WriteStatus)
		}
	})

	t.Run("no notification for no-op writes", func(t *testing.T) {
		called := false
		result, err := ApplySettingPlanAndConsume(context.Background(), newStore(), SettingPlan{Key: "mode", ExpectedRevision: 1, TargetValue: "dark"}, SettingApplyHooks{
			NotifyApplied: func(ctx context.Context, key, value string) error { called = true; return nil },
		})
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if result.Changed || called {
			t.Fatalf("no-op must not notify: changed=%t called=%t", result.Changed, called)
		}
	})
}
