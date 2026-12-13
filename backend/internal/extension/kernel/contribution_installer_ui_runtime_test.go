package kernel

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/schema_ui"
	"github.com/u-ai/backend/internal/extension/kernel/ui_contribution"
	"github.com/u-ai/backend/internal/extension/kernel/ui_provider"
)

func TestBuildUIContributionOpAllowsWebSandboxRuntimeBinding(t *testing.T) {
	definition := ui_contribution.UIContributionDefinition{
		ContributionID:  "minecraft-dashboard",
		ExtensionID:     "com.amitiax/minecraft",
		ModuleID:        "minecraft-runtime",
		Kind:            ui_contribution.UIContributionWebPage,
		ContractVersion: 1,
		Entry: ui_contribution.UIEntryDefinition{
			Type:        ui_contribution.SandboxClientModule,
			Path:        "assets/ui/minecraft-dashboard.html",
			RuntimeID:   "minecraft-runtime",
			ContentHash: "sha256:test",
		},
		Sandbox: ui_contribution.UISandboxPolicy{Type: ui_contribution.SandboxClientModule},
		Integrity: ui_contribution.ContributionIntegrity{
			DefinitionHash: "sha256:test",
		},
	}
	definitionData, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	definitionMap := map[string]any{}
	if err := json.Unmarshal(definitionData, &definitionMap); err != nil {
		t.Fatal(err)
	}
	installer := &TypedContributionInstaller{container: &Container{UIHost: ui_contribution.NewUIHost()}}
	contribution := domain.ContributionDefinition{
		ID:          "minecraft-dashboard",
		ExtensionID: "com.amitiax/minecraft",
		ModuleID:    "minecraft-runtime",
		Kind:        domain.ContributionKind("com.example.market/page"),
		Adapter:     domain.ContributionAdapterUI,
		Definition:  definitionMap,
	}
	op, err := installer.buildInstallOp(context.Background(), contribution, 1)
	if err != nil {
		t.Fatal(err)
	}
	if op.kind != contribution.Kind || op.doInstall == nil {
		t.Fatalf("unexpected install op: %+v", op)
	}
}

func TestBuildUIContributionOpAllowsMobileWebRuntimeSlot(t *testing.T) {
	definition := ui_contribution.UIContributionDefinition{
		ContributionID:  "mobile-chat-sidebar",
		ExtensionID:     "com.example/mobile-slot",
		ModuleID:        "mobile-slot-ui",
		Kind:            ui_contribution.UIContributionPanel,
		Slot:            ui_contribution.UISlotReference{SlotID: "chat.sidebar.panel", ContractVersion: 1},
		ContractVersion: 1,
		Entry: ui_contribution.UIEntryDefinition{
			Type:        ui_contribution.SandboxMobileWebRuntime,
			Path:        "modules/mobile/index.mjs",
			StylePath:   "modules/mobile/index.css",
			ContentHash: "sha256-module",
			StyleHash:   "sha256-style",
		},
		Sandbox:   ui_contribution.UISandboxPolicy{Type: ui_contribution.SandboxMobileWebRuntime},
		Integrity: ui_contribution.ContributionIntegrity{DefinitionHash: "sha256-definition"},
	}
	definitionData, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	definitionMap := map[string]any{}
	if err := json.Unmarshal(definitionData, &definitionMap); err != nil {
		t.Fatal(err)
	}
	host := ui_contribution.NewUIHost()
	installer := &TypedContributionInstaller{container: &Container{UIHost: host}}
	contribution := domain.ContributionDefinition{
		ID:          "mobile-chat-sidebar",
		ExtensionID: "com.example/mobile-slot",
		ModuleID:    "mobile-slot-ui",
		Kind:        domain.ContributionKindUIPage,
		Adapter:     domain.ContributionAdapterUI,
		Definition:  definitionMap,
	}
	op, err := installer.buildInstallOp(context.Background(), contribution, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := op.doInstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	stored, err := host.GetContribution("mobile-chat-sidebar")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Entry.Type != ui_contribution.SandboxMobileWebRuntime ||
		stored.Entry.StylePath != "modules/mobile/index.css" ||
		stored.Entry.StyleHash != "sha256-style" {
		t.Fatalf("unexpected stored mobile contribution: %+v", stored.Entry)
	}
}

func TestBuildUIContributionOpKeepsHostRuntimeGate(t *testing.T) {
	definition := ui_contribution.UIContributionDefinition{
		ContributionID:  "host-runtime-page",
		ExtensionID:     "com.example/host-runtime",
		ModuleID:        "runtime",
		Kind:            ui_contribution.UIContributionSchemaPage,
		ContractVersion: 1,
		Entry: ui_contribution.UIEntryDefinition{
			Type:        ui_contribution.SandboxHostNative,
			Path:        "builtin://host-runtime",
			RuntimeID:   "minecraft-runtime",
			ContentHash: "builtin",
		},
		Sandbox: ui_contribution.UISandboxPolicy{Type: ui_contribution.SandboxHostNative},
		Integrity: ui_contribution.ContributionIntegrity{
			DefinitionHash: "builtin",
		},
	}
	defData, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	installer := &TypedContributionInstaller{container: &Container{UIHost: ui_contribution.NewUIHost()}}
	_, err = installer.buildUIContributionOp(context.Background(), domain.ContributionDefinition{
		ID:          "host-runtime-page",
		ExtensionID: "com.example/host-runtime",
		ModuleID:    "runtime",
		Kind:        domain.ContributionKindUIPage,
	}, defData, 1)
	if err == nil || !strings.Contains(err.Error(), "is not registered") {
		t.Fatalf("host runtime allowlist must stay enforced, got %v", err)
	}
}

func TestBuildUIContributionOpAllowsInlineSchema(t *testing.T) {
	definition := ui_contribution.UIContributionDefinition{
		ContributionID: "inline-page", ExtensionID: "com.example/inline", ModuleID: "inline-ui",
		Kind: ui_contribution.UIContributionSchemaPage, ContractVersion: 1,
		Entry: ui_contribution.UIEntryDefinition{
			Type: ui_contribution.SandboxSchemaRenderer, ContentHash: "inline-v1",
		},
		Schema:  json.RawMessage(`{"schemaVersion":"schema-ui/1","type":"document","children":[{"id":"page","type":"page","children":[{"id":"title","type":"text","props":{"text":"Inline"}}]}]}`),
		Sandbox: ui_contribution.UISandboxPolicy{Type: ui_contribution.SandboxSchemaRenderer},
		Integrity: ui_contribution.ContributionIntegrity{
			DefinitionHash: "inline-v1",
		},
	}
	data, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	installer := &TypedContributionInstaller{container: &Container{
		UIHost: ui_contribution.NewUIHost(), SchemaValidator: schema_ui.NewValidator(),
		SchemaRegistry: schema_ui.NewSchemaRegistry(schema_ui.NewValidator(), nil),
	}}
	op, err := installer.buildUIContributionOp(context.Background(), domain.ContributionDefinition{
		ID: "inline-page", ExtensionID: "com.example/inline", ModuleID: "inline-ui",
		Kind: domain.ContributionKind("com.example/inline-page"), Adapter: domain.ContributionAdapterUI,
	}, data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if op.kind != domain.ContributionKind("com.example/inline-page") || op.doInstall == nil {
		t.Fatalf("unexpected inline schema operation: %+v", op)
	}
}

func TestBuildUIContributionOpIsIdempotentForIdenticalRegistration(t *testing.T) {
	definition := ui_contribution.UIContributionDefinition{
		ContributionID: "stable-panel", ExtensionID: "com.example/stable", ModuleID: "stable-ui",
		Kind: ui_contribution.UIContributionPanel, ContractVersion: 1,
		Slot:      ui_contribution.UISlotReference{SlotID: "provider.test.panel", ContractVersion: 1},
		Entry:     ui_contribution.UIEntryDefinition{Type: ui_contribution.SandboxSchemaRenderer, ContentHash: "inline-v1"},
		Schema:    json.RawMessage(`{"schemaVersion":"schema-ui/1","type":"document","children":[{"id":"title","type":"text","props":{"text":"Stable"}}]}`),
		Sandbox:   ui_contribution.UISandboxPolicy{Type: ui_contribution.SandboxSchemaRenderer},
		Integrity: ui_contribution.ContributionIntegrity{DefinitionHash: "inline-v1"},
	}
	data, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	host := ui_contribution.NewUIHost()
	if err := host.RegisterContribution(&definition); err != nil {
		t.Fatal(err)
	}
	installer := &TypedContributionInstaller{container: &Container{
		UIHost: host, SchemaValidator: schema_ui.NewValidator(),
		SchemaRegistry: schema_ui.NewSchemaRegistry(schema_ui.NewValidator(), nil),
	}}
	op, err := installer.buildUIContributionOp(context.Background(), domain.ContributionDefinition{
		ID: "stable-panel", ExtensionID: "com.example/stable", ModuleID: "stable-ui",
		Kind: domain.ContributionKindUIPage, Adapter: domain.ContributionAdapterUI,
	}, data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := op.doInstall(context.Background()); err != nil {
		t.Fatalf("identical registration must be idempotent: %v", err)
	}
}

func TestActivateUIProviderReplacesExistingDefinition(t *testing.T) {
	registry := ui_provider.NewRegistry()
	providerID := "weekday-page-provider"
	extensionID := domain.ExtensionID("com.example/weekday")
	initial := ui_provider.ProviderDefinition{
		ProviderID:  providerID,
		ExtensionID: string(extensionID),
		ModuleID:    "weekday-ui",
		Capability:  ui_provider.CapabilityPageProvider,
		Mode:        ui_provider.ModeReplace,
		Placement:   ui_provider.PlacementDevice,
		TrustLevel:  "user_trusted",
		Enabled:     true,
		Entries: map[string]ui_provider.Entry{
			"electron_macos": {
				ContributionID: "weekday-page",
				Type:           ui_provider.EntryWebModule,
				Path:           "modules/weekday-ui/index.mjs",
				ContentHash:    "sha256:old",
			},
		},
	}
	if err := registry.Register(initial); err != nil {
		t.Fatal(err)
	}
	installer := &TypedContributionInstaller{container: &Container{UIProviderRegistry: registry}}
	err := installer.activateUIProvider(context.Background(), domain.ContributionDefinition{
		ID:          domain.ContributionID(providerID),
		ExtensionID: extensionID,
		ModuleID:    domain.ModuleID("weekday-ui"),
		Kind:        domain.ContributionKindUIProvider,
		Definition: map[string]any{
			"providerId":  providerID,
			"extensionId": string(extensionID),
			"moduleId":    "weekday-ui",
			"capability":  "page.provider",
			"mode":        "replace",
			"placement":   "device",
			"trustLevel":  "user_trusted",
			"entries": map[string]any{
				"electron_macos": map[string]any{
					"contributionId": "weekday-page",
					"type":           "web_module",
					"path":           "modules/weekday-ui/index.mjs",
					"contentHash":    "sha256:new",
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, ok := registry.Get(providerID)
	if !ok {
		t.Fatal("provider was not registered")
	}
	if got := updated.Entries["electron_macos"].ContentHash; got != "sha256:new" {
		t.Fatalf("provider definition was not replaced, got %q", got)
	}
}

func TestUninstallContributionsRemovesExtensionUIProviders(t *testing.T) {
	registry := ui_provider.NewRegistry()
	register := func(providerID, extensionID string) {
		t.Helper()
		if err := registry.Register(ui_provider.ProviderDefinition{
			ProviderID:  providerID,
			ExtensionID: extensionID,
			ModuleID:    "main",
			Capability:  ui_provider.CapabilityPageProvider,
			Mode:        ui_provider.ModeReplace,
			Placement:   ui_provider.PlacementDevice,
			TrustLevel:  "official",
			Enabled:     true,
			Entries: map[string]ui_provider.Entry{
				"*": {ContributionID: providerID, Type: ui_provider.EntrySchemaRenderer},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	register("removed-page-provider", "com.example/removed")
	register("retained-page-provider", "com.example/retained")

	installer := &TypedContributionInstaller{container: &Container{
		UIProviderRegistry:     registry,
		InstallationRepository: domain.NewInMemoryInstallationRepository(),
	}}
	if err := installer.UninstallContributions(context.Background(), "com.example/removed"); err != nil {
		t.Fatal(err)
	}
	if _, ok := registry.Get("removed-page-provider"); ok {
		t.Fatal("uninstalled extension UI provider remained registered")
	}
	if _, ok := registry.Get("retained-page-provider"); !ok {
		t.Fatal("unrelated extension UI provider was removed")
	}
}

func TestProactiveInitiativeSchemaPagesInstallIntoUIHost(t *testing.T) {
	data, err := os.ReadFile("../../../../plugins-code/proactive-initiative/amitia-extension.json")
	if err != nil {
		t.Fatalf("read proactive-initiative manifest: %v", err)
	}
	manifest, err := plugincontract.Parse(data)
	if err != nil {
		t.Fatalf("parse proactive-initiative manifest: %v", err)
	}
	extRoot := t.TempDir()
	safeID := strings.NewReplacer("/", "__", "\\", "__", ":", "_", "..", "_").Replace(manifest.Plugin.ID)
	generationRoot := filepath.Join(extRoot, "installations", safeID, "generations", "gen-1")
	for _, schema := range []struct{ platform, source string }{
		{platform: "desktop", source: "../../../../plugins-code/proactive-initiative/ui/schema/desktop.json"},
		{platform: "mobile", source: "../../../../plugins-code/proactive-initiative/ui/schema/mobile.json"},
	} {
		content, err := os.ReadFile(schema.source)
		if err != nil {
			t.Fatalf("read %s schema: %v", schema.platform, err)
		}
		target := filepath.Join(generationRoot, "modules", "proactive-initiative-ui", schema.platform, "schema.json")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatalf("mkdir schema dir: %v", err)
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			t.Fatalf("write %s schema: %v", schema.platform, err)
		}
	}
	writeTestBundleMetadata(t, filepath.Join(extRoot, "installations", safeID), generationRoot, manifest.Plugin.ID)

	host := ui_contribution.NewUIHost()
	pageHost := extension_page_host.NewPageHost(extension_page_host.NewPageRegistry(), extension_page_host.NewSessionManager())
	installer := &TypedContributionInstaller{container: &Container{
		ExtRoot:         extRoot,
		UIHost:          host,
		PageHost:        pageHost,
		SchemaValidator: schema_ui.NewValidator(),
		SchemaRegistry:  schema_ui.NewSchemaRegistry(schema_ui.NewValidator(), nil),
	}}
	installed := 0
	for _, mod := range manifest.Modules {
		for _, contribution := range mod.Contributions {
			if contribution.Kind != "ui_page" {
				continue
			}
			defData, err := json.Marshal(contribution.Spec)
			if err != nil {
				t.Fatalf("marshal %s: %v", contribution.ID, err)
			}
			op, err := installer.buildUIContributionOp(context.Background(), domain.ContributionDefinition{
				ID:          domain.ContributionID(contribution.ID),
				ExtensionID: domain.ExtensionID(manifest.Plugin.ID),
				ModuleID:    domain.ModuleID(mod.ID),
				Kind:        domain.ContributionKindUIPage,
			}, defData, 1)
			if err != nil {
				t.Fatalf("build ui op %s: %v", contribution.ID, err)
			}
			if err := op.doInstall(context.Background()); err != nil {
				t.Fatalf("install ui op %s: %v", contribution.ID, err)
			}
			stored, err := host.GetContribution(ui_contribution.ContributionID(contribution.ID))
			if err != nil {
				t.Fatalf("stored contribution %s: %v", contribution.ID, err)
			}
			if stored.Entry.Type != ui_contribution.SandboxSchemaRenderer || stored.Entry.SchemaPath == "" {
				t.Fatalf("unexpected stored ui entry for %s: %+v", contribution.ID, stored.Entry)
			}
			installed++
		}
	}
	if installed != 2 {
		t.Fatalf("expected 2 installed schema pages, got %d", installed)
	}
}

func writeTestBundleMetadata(t *testing.T, installationsRoot, generationRoot, extensionID string) {
	t.Helper()
	if err := os.MkdirAll(generationRoot, 0o755); err != nil {
		t.Fatalf("mkdir generation root: %v", err)
	}
	current, err := json.Marshal(map[string]string{"generationID": "gen-1"})
	if err != nil {
		t.Fatalf("marshal current pointer: %v", err)
	}
	if err := os.WriteFile(filepath.Join(installationsRoot, "current.json"), current, 0o644); err != nil {
		t.Fatalf("write current pointer: %v", err)
	}
	manifest, err := json.Marshal(map[string]any{"extension": map[string]any{"id": extensionID}})
	if err != nil {
		t.Fatalf("marshal bundle manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(generationRoot, "manifest.json"), manifest, 0o644); err != nil {
		t.Fatalf("write bundle manifest: %v", err)
	}
}
