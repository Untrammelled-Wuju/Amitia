package system

import (
	"context"
	"errors"
	"testing"
)

func TestSettingsCatalogAndConsumers(t *testing.T) {
	catalog := NewSettingsCatalog()
	items := catalog.List()
	if len(items) < 12 {
		t.Fatalf("expected dynamic settings catalog items, got %d", len(items))
	}
	if _, ok := catalog.Describe("unknown.key"); ok {
		t.Fatal("unexpected unknown key in catalog")
	}
	if catalog.HasConsumer("rsi.auto_reflect") {
		t.Fatal("expected rsi.auto_reflect without wired consumer to report false")
	}
	if catalog.HasConsumer("features.route-inventory") {
		t.Fatal("expected restart-only feature gate not live writable")
	}

	applied := ""
	if err := catalog.RegisterConsumer("rsi.auto_reflect", SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			applied = value
			return nil
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			return applied, applied != "", nil
		},
	}); err != nil {
		t.Fatalf("register consumer: %v", err)
	}
	if !catalog.HasConsumer("rsi.auto_reflect") {
		t.Fatal("expected wired consumer to report true")
	}
	if err := catalog.NotifyApplied(context.Background(), "rsi.auto_reflect", "true"); err != nil {
		t.Fatalf("notify applied: %v", err)
	}
	state, ok, err := catalog.ReadConsumerState(context.Background(), "rsi.auto_reflect")
	if err != nil || !ok || state != "true" {
		t.Fatalf("unexpected consumer state: state=%q ok=%t err=%v", state, ok, err)
	}

	rawErr := errors.New("consumer sync failed")
	if err := catalog.RegisterConsumer("rsi.auto_evolve", SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, _ string) error { return rawErr },
	}); err != nil {
		t.Fatalf("register failing consumer: %v", err)
	}
	err = catalog.NotifyApplied(context.Background(), "rsi.auto_evolve", "true")
	if !errors.Is(err, rawErr) {
		t.Fatalf("expected raw consumer error preserved, got %v", err)
	}
}
