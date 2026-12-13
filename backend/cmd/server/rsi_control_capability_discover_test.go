package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/u-ai/backend/internal/auth"
	"github.com/u-ai/backend/internal/chat"
	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/builtin"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	kernelsqlite "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/interaction"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"github.com/u-ai/backend/internal/runtimeidentity"
	"github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/workspace"
)

type stubInstallationRepository struct {
	installations []domain.ExtensionInstallation
}

func (s *stubInstallationRepository) PutInstallation(context.Context, domain.ExtensionInstallation) error {
	return nil
}

func (s *stubInstallationRepository) GetInstallation(_ context.Context, id domain.ExtensionID) (domain.ExtensionInstallation, error) {
	for _, item := range s.installations {
		if item.ExtensionID == id {
			return item, nil
		}
	}
	return domain.ExtensionInstallation{}, sql.ErrNoRows
}

func (s *stubInstallationRepository) ListInstallations(context.Context) ([]domain.ExtensionInstallation, error) {
	return append([]domain.ExtensionInstallation(nil), s.installations...), nil
}

func (s *stubInstallationRepository) DeleteInstallation(context.Context, domain.ExtensionID) error {
	return nil
}

func newRSICapabilitiesFixture(t *testing.T) (*serverRSIControlToolRunner, *rsiOrchestrator, *auth.ActorContext, context.Context, *extensionkernel.Container) {
	t.Helper()
	ctx := context.Background()
	db := openTestRSIDB(t, filepath.Join(t.TempDir(), "rsi-capabilities.db"))
	kernelDB, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open kernel db: %v", err)
	}
	t.Cleanup(func() { _ = kernelDB.Close() })
	if err := kernelsqlite.Migrate(ctx, kernelDB); err != nil {
		t.Fatalf("migrate kernel db: %v", err)
	}
	deviceRegistry := host_registry.NewRegistry(kernelDB)
	if _, err := deviceRegistry.EnsureDevice(ctx, host_registry.DeviceRecord{
		DeviceID:   runtimeidentity.DeviceID("device-b"),
		SpaceID:    runtimeidentity.SpaceID("space-g"),
		Platform:   runtimeidentity.Platform("android"),
		Label:      "Pixel Buddy",
		TrustState: host_registry.DeviceTrustTrusted,
	}); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	container := &extensionkernel.Container{
		DeviceRegistry:         deviceRegistry,
		InstallationRepository: &stubInstallationRepository{installations: []domain.ExtensionInstallation{{InstallationID: "inst-1", ExtensionID: "plugin.demo", InstalledVersion: domain.SemanticVersion{Major: 1, Minor: 2, Patch: 0}, InstallationState: domain.InstallationStateInstalled, EnablementState: domain.EnablementEnabled, Generation: 1}}},
	}
	container.PageHost = extension_page_host.NewPageHost(extension_page_host.NewPageRegistry(), extension_page_host.NewSessionManager())
	if err := container.PageHost.RegisterPage(ctx, extension_page_host.NewExtensionPageDefinition(extension_page_host.PageRegistrationInput{
		PageID:          "memory",
		ExtensionID:     "plugin.demo",
		ModuleID:        "module-memory",
		ContributionID:  "contrib-memory",
		Generation:      1,
		ContractVersion: 1,
		EntryKind:       extension_page_host.PageKindWeb,
		EntryPath:       "index.html",
		Title:           extension_page_host.LocalizedText{Default: "记忆页"},
		Description:     extension_page_host.LocalizedText{Default: "浏览记忆页面"},
	})); err != nil {
		t.Fatalf("register page: %v", err)
	}
	evoStore := interaction.NewEvolutionStore()
	wsSvc := workspace.NewService(nil, nil)
	if err := wsSvc.EnableUndoPersistence(db); err != nil {
		t.Fatalf("enable undo persistence: %v", err)
	}
	orch := newRSIOrchestrator(
		db,
		interaction.NewReflectionService(),
		evoStore,
		interaction.NewEvolutionBuildWorkspace(),
		promotionlifecycle.NewChampionTable(),
		promotionlifecycle.NewBreakerTable(),
		chat.NewMutationJournal(),
		nil,
		wsSvc,
		container,
	)
	if err := orch.WireRuntimeConsumers(); err != nil {
		t.Fatalf("wire consumers: %v", err)
	}
	services := &AppServices{EvolutionStore: evoStore, RSIRuntime: orch, KernelContainer: container}
	runner := newServerRSIControlToolRunner(services, "core")
	actor := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-g"),
		DeviceID:      "device-a",
		SessionID:     "session-a",
		Permissions:   auth.OwnerDevicePermissions(),
	}
	return runner, orch, actor, auth.WithActor(ctx, actor), container
}

func findRSIControlCapability(t *testing.T, discovery RSIControlCapabilityDiscovery, kind, id string) RSIControlCapability {
	t.Helper()
	for _, entry := range discovery.Capabilities {
		if entry.Kind == kind && entry.ID == id {
			return entry
		}
	}
	t.Fatalf("missing capability kind=%s id=%s in %+v", kind, id, discovery.Capabilities)
	return RSIControlCapability{}
}

func findRSIControlAction(t *testing.T, entry RSIControlCapability, name string) RSIControlCapabilityAction {
	t.Helper()
	for _, action := range entry.Actions {
		if action.Name == name {
			return action
		}
	}
	t.Fatalf("missing action %s in %+v", name, entry)
	return RSIControlCapabilityAction{}
}

func TestRSIControlCapabilitiesDiscoverSettingFixture(t *testing.T) {
	runner, _, actor, ctx, _ := newRSICapabilitiesFixture(t)

	discovery, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "auto_reflect", "dryRun": false})
	if err != nil {
		t.Fatalf("discover settings: %v", err)
	}
	entry := findRSIControlCapability(t, discovery, RSIControlCapabilityKindSetting, "rsi.auto_reflect")
	if entry.Owner != RSIControlCapabilityOwnerSetting {
		t.Fatalf("setting owner must be settings catalog: %+v", entry)
	}
	if findRSIControlAction(t, entry, "inspect").ReadOnly != true || findRSIControlAction(t, entry, "inspect").Executable != true {
		t.Fatalf("setting inspect must be read-only executable: %+v", entry)
	}
	update := findRSIControlAction(t, entry, "update")
	if !update.Executable || update.ReadOnly || update.SideEffect != RSIControlActionSideEffectWrite || update.Tool != "system.settings.update" {
		t.Fatalf("rsi.auto_reflect has a verified consumer and must be writable: %+v", update)
	}
	if reason := findRSIControlAction(t, entry, "undo").Reason; reason != "" {
		t.Fatalf("owner undo must stay executable: %+v", entry)
	}

	themeDiscovery, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "theme", "dryRun": false})
	if err != nil {
		t.Fatalf("discover theme: %v", err)
	}
	theme := findRSIControlCapability(t, themeDiscovery, RSIControlCapabilityKindSetting, "theme")
	themeUpdate := findRSIControlAction(t, theme, "update")
	if themeUpdate.Executable || themeUpdate.Reason == "" {
		t.Fatalf("theme has no verified consumer and must not report success: %+v", themeUpdate)
	}
}

func TestRSIControlCapabilitiesDiscoverPageFixture(t *testing.T) {
	runner, _, actor, ctx, _ := newRSICapabilitiesFixture(t)

	discovery, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "记忆页", "dryRun": false})
	if err != nil {
		t.Fatalf("discover pages: %v", err)
	}
	entry := findRSIControlCapability(t, discovery, RSIControlCapabilityKindPage, "plugin.demo/memory")
	if entry.Owner != RSIControlCapabilityOwnerPage || entry.PageKind != string(RSIIntroducePageKindWeb) {
		t.Fatalf("page contract must come from page host with introduced page kind: %+v", entry)
	}
	if entry.RouteKey != "plugin.demo/memory" {
		t.Fatalf("page route key must be exposed from the page registry: %+v", entry)
	}
	if entry.Route != "/extension/page/memory?extensionId=plugin.demo" {
		t.Fatalf("page route must map to the real extension page route: %+v", entry)
	}
	openAction := findRSIControlAction(t, entry, "open")
	if !openAction.Executable || openAction.Tool != builtin.UIAgentNavigationToolName || openAction.Reason != "" {
		t.Fatalf("effective page open must name the real navigation tool: %+v", openAction)
	}
}

func TestRSIControlCapabilitiesDiscoverFeatureFixture(t *testing.T) {
	runner, _, actor, ctx, _ := newRSICapabilitiesFixture(t)

	discovery, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "route-inventory", "dryRun": false})
	if err != nil {
		t.Fatalf("discover features: %v", err)
	}
	entry := findRSIControlCapability(t, discovery, RSIControlCapabilityKindFeature, "features.route-inventory")
	if entry.Owner != RSIControlCapabilityOwnerFeature {
		t.Fatalf("feature owner must be featuregate: %+v", entry)
	}
	if entry.State == "" {
		t.Fatalf("feature must expose real gate state: %+v", entry)
	}
	toggle := findRSIControlAction(t, entry, "toggle")
	if toggle.Executable || toggle.Reason == "" {
		t.Fatalf("route-inventory is restart-gated and must not be executable: %+v", toggle)
	}
	for _, other := range discovery.Capabilities {
		if other.ID == "features.route-inventory" && other.Kind != RSIControlCapabilityKindFeature {
			t.Fatalf("features.* must be owned by exactly one authority: %+v", other)
		}
	}
	canaryDiscovery, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "runtime-canary", "dryRun": false})
	if err != nil {
		t.Fatalf("discover canary: %v", err)
	}
	canary := findRSIControlCapability(t, canaryDiscovery, RSIControlCapabilityKindFeature, "features.runtime-canary")
	canaryToggle := findRSIControlAction(t, canary, "toggle")
	if canaryToggle.Executable || canaryToggle.Reason == "" {
		t.Fatalf("runtime-canary has no verified consumer and must not be executable: %+v", canaryToggle)
	}
}

func TestRSIControlCapabilitiesZeroResultDoesNotFabricate(t *testing.T) {
	runner, orch, actor, ctx, _ := newRSICapabilitiesFixture(t)
	before, _, err := orch.settingsStore.Get("theme")
	if err != nil {
		t.Fatalf("read theme: %v", err)
	}

	for _, dryRun := range []bool{true, false} {
		discovery, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "量子开关 definitely-missing-xyz", "dryRun": dryRun})
		if err != nil {
			t.Fatalf("zero-result discovery must not fail: %v", err)
		}
		if discovery.Count != 0 || len(discovery.Capabilities) != 0 || len(discovery.Suggestions) != 0 {
			t.Fatalf("zero-result discovery fabricated entries: %+v", discovery)
		}
		if discovery.Summary.Total != 0 || discovery.Summary.Executable != 0 {
			t.Fatalf("zero-result summary must be zero: %+v", discovery.Summary)
		}
	}
	after, revisionAfter, err := orch.settingsStore.Get("theme")
	if err != nil {
		t.Fatalf("read theme after: %v", err)
	}
	if before != after || revisionAfter != 0 {
		t.Fatalf("discovery must not write settings: before=%q after=%q revision=%d", before, after, revisionAfter)
	}
}

func TestRSIControlCapabilitiesNewDescriptorEntersCatalogAutomatically(t *testing.T) {
	runner, orch, actor, ctx, _ := newRSICapabilitiesFixture(t)

	before, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "custom.switch"})
	if err != nil {
		t.Fatalf("discover before registration: %v", err)
	}
	if before.Count != 0 {
		t.Fatalf("unknown setting must not be discoverable: %+v", before)
	}
	if err := orch.settingsCatalog.RegisterDescriptor(system.SettingDescriptor{
		Key:         "custom.switch",
		ValueType:   "boolean",
		Scope:       "global",
		Risk:        "medium",
		Writable:    true,
		Owner:       "test.fixture",
		Consumer:    "test.consumer",
		Description: "测试用动态注册开关",
	}); err != nil {
		t.Fatalf("register descriptor: %v", err)
	}
	after, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "custom.switch", "dryRun": false})
	if err != nil {
		t.Fatalf("discover after registration: %v", err)
	}
	entry := findRSIControlCapability(t, after, RSIControlCapabilityKindSetting, "custom.switch")
	if entry.Owner != RSIControlCapabilityOwnerSetting || entry.Description != "测试用动态注册开关" {
		t.Fatalf("dynamically registered descriptor must enter the live catalog: %+v", entry)
	}
	if update := findRSIControlAction(t, entry, "update"); update.Executable || update.Reason == "" {
		t.Fatalf("descriptor without verified consumer must not execute: %+v", update)
	}
}

func TestRSIControlCapabilitiesDryRunHidesSideEffectsAndApprovalGates(t *testing.T) {
	runner, _, actor, ctx, _ := newRSICapabilitiesFixture(t)

	dry, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "auto_evolve"})
	if err != nil {
		t.Fatalf("dry-run discover: %v", err)
	}
	if !dry.DryRun {
		t.Fatalf("dry-run must default to true")
	}
	entry := findRSIControlCapability(t, dry, RSIControlCapabilityKindSetting, "rsi.auto_evolve")
	if len(entry.Actions) != 1 || !entry.Actions[0].ReadOnly || entry.Actions[0].Name != "inspect" {
		t.Fatalf("dry-run must only expose browse actions: %+v", entry)
	}
	if !entry.ReadOnly {
		t.Fatalf("dry-run entry must read as read-only: %+v", entry)
	}

	full, err := runner.DiscoverRSIControlCapabilities(ctx, actor, map[string]any{"query": "auto_evolve", "dryRun": false})
	if err != nil {
		t.Fatalf("full discover: %v", err)
	}
	fullEntry := findRSIControlCapability(t, full, RSIControlCapabilityKindSetting, "rsi.auto_evolve")
	update := findRSIControlAction(t, fullEntry, "update")
	if !update.Executable || !update.RequiresApproval || update.SideEffect != RSIControlActionSideEffectWrite {
		t.Fatalf("high-risk setting must require approval and be write: %+v", update)
	}
	if fullEntry.ReadOnly {
		t.Fatalf("full discovery entry must expose its side-effect surface: %+v", fullEntry)
	}
}

func TestRSIControlCapabilitiesUnauthorizedActorCannotExecute(t *testing.T) {
	runner, _, _, ctx, _ := newRSICapabilitiesFixture(t)
	limited := &auth.ActorContext{
		PrincipalType: auth.PrincipalLocalUI,
		SpaceID:       runtimeidentity.SpaceID("space-g"),
		DeviceID:      "device-a",
		SessionID:     "session-a",
		Permissions:   auth.StandardPermissions(),
	}
	ctx = auth.WithActor(ctx, limited)

	discovery, err := runner.DiscoverRSIControlCapabilities(ctx, limited, map[string]any{"query": "auto_reflect plugin.demo device-b", "dryRun": false, "limit": 100})
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	setting := findRSIControlCapability(t, discovery, RSIControlCapabilityKindSetting, "rsi.auto_reflect")
	if inspect := findRSIControlAction(t, setting, "inspect"); inspect.Executable || inspect.Reason == "" {
		t.Fatalf("unauthorized setting inspect must not execute: %+v", inspect)
	}
	if update := findRSIControlAction(t, setting, "update"); update.Executable || update.Reason == "" {
		t.Fatalf("unauthorized setting update must not execute: %+v", update)
	}
	if undo := findRSIControlAction(t, setting, "undo"); undo.Executable || undo.Reason == "" {
		t.Fatalf("unauthorized undo must not execute: %+v", undo)
	}
	plugin := findRSIControlCapability(t, discovery, RSIControlCapabilityKindPlugin, "plugin.demo")
	if enable := findRSIControlAction(t, plugin, "enable"); enable.Executable || enable.Reason == "" {
		t.Fatalf("unauthorized plugin enable must not execute: %+v", enable)
	}
	device := findRSIControlCapability(t, discovery, RSIControlCapabilityKindDevice, "device-b")
	if device.Owner != RSIControlCapabilityOwnerDevice || findRSIControlAction(t, device, "view").Executable != true {
		t.Fatalf("device directory must remain browsable from the real registry: %+v", device)
	}
}

func TestRSICapabilitiesModelSchema(t *testing.T) {
	raw, err := json.Marshal(rsiControlCapabilitiesToolDefinition().Function.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required   []string
		Properties map[string]struct {
			Type  string
			Items struct{ Type string }
		}
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	kinds := schema.Properties["kinds"]
	if schema.Required == nil || len(schema.Required) != 0 || kinds.Type != "array" || kinds.Items.Type != "string" {
		t.Fatalf("invalid capabilities schema: %s", raw)
	}
}

func TestMeshOwnedToolsExposeRSICapabilities(t *testing.T) {
	p := setupMeshLocalDataPort(t)
	db := p.services.KernelContainer.DeviceRegistry.Database()
	if _, err := db.Exec(`INSERT INTO kernel_devices(device_id,space_id,trust_state,created_at,last_seen_at) VALUES(?,'core','trusted','now','now')`, p.ownerID); err != nil {
		t.Fatal(err)
	}
	service := coordination.NewService(db)
	ctx, scope, finish, err := service.Begin(t.Context(), "core", p.ownerID, p.ownerID, "core", "one", "request")
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	scope.RoleRevision = 3
	ctx = coordination.WithScope(ctx, scope)
	p.services.DeviceMesh = &devicemesh.Runtime{Coordination: service, LocalDeviceID: p.ownerID, CoreDataPort: p, LocalDeviceDataPort: p}

	registry := capability.NewToolRegistry()
	if err := registry.Register(context.Background(), capability.ToolDefinition{
		ID:           "cap.quiet",
		ModelName:    "quiet_tool",
		Source:       capability.ToolSourceBuiltin,
		Name:         "quiet_tool",
		Description:  "unrelated quiet tool",
		Enabled:      true,
		InputSchema:  json.RawMessage(`{"type":"object","properties":{}}`),
		CapabilityID: "cap.quiet",
	}); err != nil {
		t.Fatal(err)
	}
	p.services.KernelContainer.ToolRegistry = registry
	p.services.KernelContainer.ToolFacade = extensionkernel.NewToolFacade(registry, nil)

	definition := rsiControlCapabilitiesToolDefinition()
	if definition.Function.Name != RSIControlCapabilitiesToolName {
		t.Fatalf("unexpected capabilities tool definition: %+v", definition)
	}
	runtime := &meshOwnedToolRuntime{services: p.services}
	tools, err := runtime.Tools(ctx, business.Inference{Scope: scope, ConversationID: "conv-1", Message: "看看我能控制什么"})
	if err != nil {
		t.Fatalf("tools: %v", err)
	}
	found := false
	for _, item := range tools {
		if item.Function.Name == RSIControlCapabilitiesToolName {
			found = true
		}
	}
	if !found {
		t.Fatalf("normal chat tool surface must expose %s", RSIControlCapabilitiesToolName)
	}

	actor := &auth.ActorContext{PrincipalType: auth.PrincipalLocalUI, SpaceID: "core", DeviceID: runtimeidentity.DeviceID(p.ownerID), SessionID: "session-a", Permissions: auth.OwnerDevicePermissions()}
	result, err := runtime.executeRSICapabilities(auth.WithActor(ctx, actor), json.RawMessage(`{"query":"definitely-missing-xyz"}`))
	if err != nil {
		t.Fatalf("execute capabilities tool: %v", err)
	}
	if result.Status != "SUCCESS" {
		t.Fatalf("capabilities tool status: %+v", result)
	}
	var decoded RSIControlCapabilityDiscovery
	if err := json.Unmarshal(result.Output, &decoded); err != nil {
		t.Fatalf("decode capabilities output: %v", err)
	}
	if decoded.Count != 0 || len(decoded.Capabilities) != 0 || !decoded.DryRun {
		t.Fatalf("chat capabilities dry-run must stay empty: %+v", decoded)
	}
}
