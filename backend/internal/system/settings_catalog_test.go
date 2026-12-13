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

func TestSettingsCatalogClassifiesInternalMetadataAndManagedKeys(t *testing.T) {
	catalog := NewSettingsCatalog()
	if got := catalog.Classify("language"); got != SettingClassManaged {
		t.Fatalf("language class=%q", got)
	}
	if got := catalog.Classify("last_release_check"); got != SettingClassInternal {
		t.Fatalf("last_release_check class=%q", got)
	}
	if got := catalog.Classify("audit_enabled"); got != SettingClassGeneric {
		t.Fatalf("audit_enabled class=%q", got)
	}
	if got := catalog.Classify("rsi.package.snapshots.v1"); got != SettingClassInternal {
		t.Fatalf("package snapshot class=%q", got)
	}
}

func TestSettingsCatalogPruneInvalidConsumers(t *testing.T) {
	catalog := NewSettingsCatalog()
	if err := catalog.RegisterConsumer("stale.key", SettingConsumerFuncs{}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.RegisterConsumer("features.route-inventory", SettingConsumerFuncs{}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.RegisterConsumer("rsi.auto_reflect", SettingConsumerFuncs{
		ReadFn: func(context.Context, string) (string, bool, error) { return "true", true, nil },
	}); err != nil {
		t.Fatal(err)
	}
	pruned := catalog.PruneInvalidConsumers()
	if len(pruned) != 2 || pruned[0] != "features.route-inventory" || pruned[1] != "stale.key" {
		t.Fatalf("pruned=%v", pruned)
	}
	if catalog.HasConsumer("stale.key") || catalog.HasConsumer("features.route-inventory") {
		t.Fatal("invalid consumers still report wired")
	}
	if !catalog.HasConsumer("rsi.auto_reflect") {
		t.Fatal("valid consumer pruned")
	}
}

func TestSettingsCatalogDoesNotClaimTimezoneAsTimeSource(t *testing.T) {
	catalog := NewSettingsCatalog()
	desc, ok := catalog.Describe("timezone")
	if !ok {
		t.Fatal("timezone descriptor missing")
	}
	if desc.Consumer != "" || desc.RuntimeConsumed {
		t.Fatalf("timezone must not claim a runtime time consumer: %+v", desc)
	}
	if catalog.HasConsumer("timezone") {
		t.Fatal("timezone must not report a verified consumer")
	}
	if err := catalog.NotifyApplied(context.Background(), "timezone", "Asia/Tokyo"); err != nil {
		t.Fatalf("notify timezone: %v", err)
	}
}

func TestSettingsCatalogRuntimeConsumedKeysRequireLiveConsumer(t *testing.T) {
	catalog := NewSettingsCatalog()
	for _, key := range []string{"rsi.auto_reflect", "rsi.auto_evolve", "task_runtime_max_concurrent", "features.runtime-canary"} {
		desc, ok := catalog.Describe(key)
		if !ok || !desc.RuntimeConsumed {
			t.Fatalf("%s must be marked runtime consumed", key)
		}
		if catalog.HasConsumer(key) {
			t.Fatalf("%s unexpectedly wired in a fresh catalog", key)
		}
	}
}
