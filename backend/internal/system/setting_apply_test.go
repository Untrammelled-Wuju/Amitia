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

func TestApplySettingBatchWritesEveryKeyWithCAS(t *testing.T) {
	store := newFakeSettingStore()
	store.values["mode"] = "dark"
	store.revisions["mode"] = 2
	store.values["setup_step"] = "done"
	store.revisions["setup_step"] = 1
	result, err := ApplySettingBatch(context.Background(), store, []SettingBatchItem{
		{Key: "mode", Value: "light"},
		{Key: "setup_step", Value: ""},
	})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if result.WriteStatus != "verified" || len(result.Items) != 2 {
		t.Fatalf("result=%+v", result)
	}
	if store.values["mode"] != "light" || store.revisions["mode"] != 3 {
		t.Fatalf("mode=%q rev=%d", store.values["mode"], store.revisions["mode"])
	}
	if store.values["setup_step"] != "" || store.revisions["setup_step"] != 2 {
		t.Fatalf("empty value not persisted: %+v", store)
	}
}

func TestApplySettingBatchStopsAtConflictAndKeepsOrder(t *testing.T) {
	store := newFakeSettingStore()
	store.values["mode"] = "dark"
	store.revisions["mode"] = 1
	result, err := ApplySettingBatch(context.Background(), store, []SettingBatchItem{
		{Key: "mode", Value: "light"},
		{Key: "flag", Value: "true", ExpectedRevision: int64Ptr(9)},
	})
	if !errors.Is(err, ErrSettingRevisionConflict) {
		t.Fatalf("err=%v want revision conflict", err)
	}
	if len(result.Items) != 2 || !result.Items[0].Changed || result.Items[1].Changed {
		t.Fatalf("partial items=%+v", result.Items)
	}
	if result.Items[1].WriteStatus != "not_applied" {
		t.Fatalf("failed item status=%q", result.Items[1].WriteStatus)
	}
	if result.WriteStatus == "verified" {
		t.Fatalf("failed batch must not claim verified: %+v", result)
	}
}

func TestApplySettingBatchRejectsDuplicateKeys(t *testing.T) {
	store := newFakeSettingStore()
	_, err := ApplySettingBatch(context.Background(), store, []SettingBatchItem{
		{Key: "mode", Value: "dark"},
		{Key: "mode", Value: "light"},
	})
	if !errors.Is(err, ErrSettingPlanInvalid) {
		t.Fatalf("err=%v", err)
	}
	if store.sets != 0 {
		t.Fatalf("duplicate batch wrote: sets=%d", store.sets)
	}
}

func TestConsumeSettingBatchMarksMissingRequiredConsumerUnknown(t *testing.T) {
	results := []SettingApplyResult{{Key: "rsi.auto_evolve", Value: "true", Changed: true, WriteStatus: "applied_unverified"}}
	out, err := ConsumeSettingBatch(context.Background(), results, SettingApplyHooks{
		NotifyApplied:     func(context.Context, string, string) error { return nil },
		ReadConsumerState: func(context.Context, string) (string, bool, error) { return "", false, nil },
		ConsumerRequired:  func(context.Context, string) bool { return true },
	})
	if !errors.Is(err, ErrSettingNoConsumer) {
		t.Fatalf("err=%v want no consumer", err)
	}
	if out[0].WriteStatus != "unknown" {
		t.Fatalf("writeStatus=%q want unknown", out[0].WriteStatus)
	}
}

func TestConsumeSettingBatchVerifiedWhenRequiredConsumerMatches(t *testing.T) {
	results := []SettingApplyResult{{Key: "rsi.auto_reflect", Value: "false", Changed: true, WriteStatus: "applied_unverified"}}
	out, err := ConsumeSettingBatch(context.Background(), results, SettingApplyHooks{
		NotifyApplied:     func(context.Context, string, string) error { return nil },
		ReadConsumerState: func(_ context.Context, _ string) (string, bool, error) { return "false", true, nil },
		ConsumerRequired:  func(context.Context, string) bool { return true },
	})
	if err != nil {
		t.Fatalf("consume: %v", err)
	}
	if out[0].WriteStatus != "verified" {
		t.Fatalf("writeStatus=%q", out[0].WriteStatus)
	}
}

func TestApplySettingBatchReadbackFailureDegradesToUnknown(t *testing.T) {
	cause := errors.New("original storage failure")
	store := &failingReadbackSettingStore{fakeSettingStore: newFakeSettingStore(), cause: cause}
	store.revisions["language"] = 1
	result, err := ApplySettingBatch(context.Background(), store, []SettingBatchItem{{Key: "language", Value: "zh-CN"}})
	if !errors.Is(err, cause) {
		t.Fatalf("err=%v want original cause", err)
	}
	if result.WriteStatus != "not_applied" || len(result.Items) != 1 || result.Items[0].WriteStatus != "applied_unverified" {
		t.Fatalf("result=%+v", result)
	}
}

func int64Ptr(v int64) *int64 { return &v }
