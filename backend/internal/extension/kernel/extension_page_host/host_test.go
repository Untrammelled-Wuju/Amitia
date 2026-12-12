package extension_page_host

import (
	"context"
	"errors"
	"testing"
)

type fakeActivationCall struct {
	pluginID string
	trigger  ActivationTrigger
}

type fakePageActivator struct {
	calls []fakeActivationCall
	err   error
}

func (f *fakePageActivator) EnsureActivated(_ context.Context, pluginID string, trigger ActivationTrigger) error {
	f.calls = append(f.calls, fakeActivationCall{pluginID: pluginID, trigger: trigger})
	return f.err
}

func TestOpenPageReturnsContributionGeneration(t *testing.T) {
	registry := NewPageRegistry()
	def := NewExtensionPageDefinition(PageRegistrationInput{
		PageID:          "page",
		ExtensionID:     "com.example/extension",
		ModuleID:        "module",
		ContributionID:  "page",
		Generation:      7,
		ContractVersion: 1,
		EntryKind:       PageKindWeb,
		EntryPath:       "index.html",
		Title:           LocalizedText{Default: "Page"},
		Description:     LocalizedText{Default: "Page"},
	})
	if err := registry.Register(context.Background(), def); err != nil {
		t.Fatal(err)
	}
	host := NewPageHost(registry, NewSessionManager())
	result, err := host.OpenPage(context.Background(), OpenPageRequest{
		ExtensionID: "com.example/extension",
		PageID:      "page",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Generation != 7 {
		t.Fatalf("generation = %d, want 7", result.Generation)
	}
}

func TestEnsurePageIsIdempotentAndRejectsDifferentRegistration(t *testing.T) {
	host := NewPageHost(NewPageRegistry(), NewSessionManager())
	def := NewExtensionPageDefinition(PageRegistrationInput{
		PageID: "page", ExtensionID: "com.example/extension", ModuleID: "module",
		ContributionID: "page", Generation: 7, ContractVersion: 1,
		EntryKind: PageKindWeb, EntryPath: "index.html",
		Title: LocalizedText{Default: "Page"}, Description: LocalizedText{Default: "Page"},
	})
	if err := host.EnsurePage(context.Background(), def); err != nil {
		t.Fatal(err)
	}
	if err := host.EnsurePage(context.Background(), def); err != nil {
		t.Fatalf("identical page must be idempotent: %v", err)
	}
	changed := NewExtensionPageDefinition(PageRegistrationInput{
		PageID: "page", ExtensionID: "com.example/extension", ModuleID: "module",
		ContributionID: "page", Generation: 8, ContractVersion: 1,
		EntryKind: PageKindWeb, EntryPath: "changed.html",
		Title: LocalizedText{Default: "Page"}, Description: LocalizedText{Default: "Page"},
	})
	if err := host.EnsurePage(context.Background(), changed); !errors.Is(err, ErrPageExists) {
		t.Fatalf("different page registration error=%v, want ErrPageExists", err)
	}
}

func TestOpenPageTriggersOnDemandActivation(t *testing.T) {
	registry := NewPageRegistry()
	def := NewExtensionPageDefinition(PageRegistrationInput{
		PageID: "page", ExtensionID: "com.example/extension", ModuleID: "module",
		ContributionID: "page", Generation: 7, ContractVersion: 1,
		EntryKind: PageKindWeb, EntryPath: "index.html",
		Title: LocalizedText{Default: "Page"}, Description: LocalizedText{Default: "Page"},
	})
	if err := registry.Register(context.Background(), def); err != nil {
		t.Fatal(err)
	}
	activator := &fakePageActivator{}
	host := NewPageHost(registry, NewSessionManager())
	host.SetExtensionActivator(activator)

	result, err := host.OpenPage(context.Background(), OpenPageRequest{
		ExtensionID: "com.example/extension",
		PageID:      "page",
	})
	if err != nil {
		t.Fatalf("OpenPage: %v", err)
	}
	if result.SessionID == "" {
		t.Fatal("OpenPage did not create a session")
	}
	if len(activator.calls) != 1 {
		t.Fatalf("activation calls = %d, want 1", len(activator.calls))
	}
	call := activator.calls[0]
	if call.pluginID != "com.example/extension" {
		t.Fatalf("activated pluginID = %q, want com.example/extension", call.pluginID)
	}
	if call.trigger != TriggerPage {
		t.Fatalf("activation trigger = %q, want %q", call.trigger, TriggerPage)
	}
}

func TestOpenPagePropagatesActivationFailure(t *testing.T) {
	registry := NewPageRegistry()
	def := NewExtensionPageDefinition(PageRegistrationInput{
		PageID: "page", ExtensionID: "com.example/extension", ModuleID: "module",
		ContributionID: "page", Generation: 7, ContractVersion: 1,
		EntryKind: PageKindWeb, EntryPath: "index.html",
		Title: LocalizedText{Default: "Page"}, Description: LocalizedText{Default: "Page"},
	})
	if err := registry.Register(context.Background(), def); err != nil {
		t.Fatal(err)
	}
	activatorErr := errors.New("spawn failed")
	activator := &fakePageActivator{err: activatorErr}
	host := NewPageHost(registry, NewSessionManager())
	host.SetExtensionActivator(activator)

	result, err := host.OpenPage(context.Background(), OpenPageRequest{
		ExtensionID: "com.example/extension",
		PageID:      "page",
	})
	if !errors.Is(err, activatorErr) {
		t.Fatalf("OpenPage error = %v, want %v", err, activatorErr)
	}
	if result != nil {
		t.Fatalf("OpenPage result = %+v, want nil on activation failure", result)
	}
	if len(activator.calls) != 1 {
		t.Fatalf("activation calls = %d, want 1", len(activator.calls))
	}
}

func TestOpenPageSkipsActivationBeforePluginLocated(t *testing.T) {
	registry := NewPageRegistry()
	def := NewExtensionPageDefinition(PageRegistrationInput{
		PageID: "page", ExtensionID: "com.example/extension", ModuleID: "module",
		ContributionID: "page", Generation: 7, ContractVersion: 1,
		EntryKind: PageKindWeb, EntryPath: "index.html",
		Title: LocalizedText{Default: "Page"}, Description: LocalizedText{Default: "Page"},
	})
	def.enabled = false
	if err := registry.Register(context.Background(), def); err != nil {
		t.Fatal(err)
	}
	activator := &fakePageActivator{}
	host := NewPageHost(registry, NewSessionManager())
	host.SetExtensionActivator(activator)

	result, err := host.OpenPage(context.Background(), OpenPageRequest{
		ExtensionID: "com.example/extension",
		PageID:      "page",
	})
	if err != nil {
		t.Fatalf("OpenPage: %v", err)
	}
	if result.State != PageStateDisabled {
		t.Fatalf("state = %q, want %q", result.State, PageStateDisabled)
	}
	if len(activator.calls) != 0 {
		t.Fatalf("activation calls = %d, want 0 for disabled plugin", len(activator.calls))
	}

	missing, err := host.OpenPage(context.Background(), OpenPageRequest{
		ExtensionID: "com.example/extension",
		PageID:      "absent",
	})
	if err != nil {
		t.Fatalf("OpenPage missing page: %v", err)
	}
	if missing.State != PageStateNotInstalled {
		t.Fatalf("state = %q, want %q", missing.State, PageStateNotInstalled)
	}
	if len(activator.calls) != 0 {
		t.Fatalf("activation calls = %d, want 0 for unresolved page", len(activator.calls))
	}
}

func TestEnsureExtensionDelegatesToActivator(t *testing.T) {
	activator := &fakePageActivator{}
	host := NewPageHost(NewPageRegistry(), NewSessionManager())
	host.SetExtensionActivator(activator)
	if err := host.EnsureExtension(context.Background(), "com.example/extension"); err != nil {
		t.Fatalf("EnsureExtension: %v", err)
	}
	if len(activator.calls) != 1 {
		t.Fatalf("activation calls = %d, want 1", len(activator.calls))
	}
	call := activator.calls[0]
	if call.pluginID != "com.example/extension" || call.trigger != TriggerPage {
		t.Fatalf("activation call = %+v, want plugin com.example/extension trigger page", call)
	}
}

func TestEnsureExtensionPropagatesActivationFailure(t *testing.T) {
	activatorErr := errors.New("spawn failed")
	host := NewPageHost(NewPageRegistry(), NewSessionManager())
	host.SetExtensionActivator(&fakePageActivator{err: activatorErr})
	if err := host.EnsureExtension(context.Background(), "com.example/extension"); !errors.Is(err, activatorErr) {
		t.Fatalf("EnsureExtension error = %v, want %v", err, activatorErr)
	}
}

func TestEnsureExtensionWithoutActivatorOrIDIsNoop(t *testing.T) {
	host := NewPageHost(NewPageRegistry(), NewSessionManager())
	if err := host.EnsureExtension(context.Background(), "com.example/extension"); err != nil {
		t.Fatalf("EnsureExtension without activator: %v", err)
	}
	activator := &fakePageActivator{}
	host.SetExtensionActivator(activator)
	if err := host.EnsureExtension(context.Background(), "   "); err != nil {
		t.Fatalf("EnsureExtension blank id: %v", err)
	}
	if len(activator.calls) != 0 {
		t.Fatalf("activation calls = %d, want 0 for blank id", len(activator.calls))
	}
}
