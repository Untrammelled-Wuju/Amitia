package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/extension_page_host"
	"github.com/u-ai/backend/internal/extension/kernel/extension_slots"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
	"github.com/u-ai/backend/internal/extension/kernel/schema_ui"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	"github.com/u-ai/backend/internal/extension/kernel/ui_contribution"
	"github.com/u-ai/backend/internal/extension/kernel/ui_ordering"
	"github.com/u-ai/backend/internal/extension/kernel/ui_provider"
	"log"
	"strings"
	"time"
)

func (s *kernelBuildState) buildUIContributions() error {
	b := s.builder
	ctx := s.ctx
	db := s.db
	store := s.store
	scopeStore := s.scopeStore
	scopeManager := s.scopeManager
	permSnapshotStore := s.permSnapshotStore
	permIDValidator := s.permIDValidator
	builtinCatalog := s.builtinCatalog
	instRepo := s.instRepo
	pluginActivation := s.pluginActivation
	relationChecker := s.relationChecker
	hostAPIGateway := s.hostAPIGateway
	workflowExecutor := s.workflowExecutor
	workflowExecRepo := s.workflowExecRepo
	opRepo := s.opRepo
	toolRegistry := s.toolRegistry
	pluginChannelProviders := s.pluginChannelProviders
	var err error

	uiHost := ui_contribution.NewUIHost()
	uiProviderRegistry := ui_provider.NewRegistryWithBuiltins()
	uiProviderProfileStore := ui_provider.NewSQLiteProfileStore(db)
	if err := uiProviderProfileStore.Init(ctx); err != nil {
		return fmt.Errorf("kernel: init UI provider profile store: %w", err)
	}
	if err := uiProviderRegistry.AttachStore(ctx, uiProviderProfileStore); err != nil {
		return fmt.Errorf("kernel: load UI provider profile: %w", err)
	}
	uiHost.Bridge().SetScopeSnapshotFactory(func(extensionID, moduleID string, generation int64, characterID, conversationID, spaceID, deviceID string) (string, error) {
		invocationID := fmt.Sprintf("ui-sess-%d", time.Now().UnixNano())
		scopes := []scope.ScopeRef{
			scope.NewExtensionScope(extensionID),
			scope.NewModuleScope(extensionID, moduleID),
			scope.NewInvocationScope(invocationID),
			scope.NewSessionScope(invocationID),
		}
		if characterID != "" {
			scopes = append(scopes, scope.NewCharacterScope(characterID))
		}
		if conversationID != "" {
			scopes = append(scopes, scope.NewConversationScope(conversationID))
		}
		ownerSpaceID := strings.TrimSpace(spaceID)
		if ownerSpaceID == "" {
			ownerSpaceID = resolveSnapshotOwner(db, conversationID, characterID)
		}
		snapshot := scope.CreateSnapshotWithOwner(invocationID, scopes, ownerSpaceID, characterID, conversationID, extensionID, moduleID, generation)
		if ownerSpaceID != "" && strings.TrimSpace(deviceID) != "" && characterID != "" && conversationID != "" {
			coordinationService := coordination.NewService(db)
			_, owned, finish, err := coordinationService.Begin(context.Background(), ownerSpaceID, strings.TrimSpace(deviceID), strings.TrimSpace(deviceID), ownerSpaceID, characterID, invocationID)
			if err != nil {
				return "", fmt.Errorf("ui_contribution: resolve owner execution scope: %w", err)
			}
			if b.characterRevisionReader != nil {
				owned.RoleRevision, err = b.characterRevisionReader(context.Background(), characterID)
				if err != nil {
					finish()
					return "", fmt.Errorf("ui_contribution: resolve owner role revision: %w", err)
				}
			}
			if err := coordination.ResolveMemoryScope(&owned, ""); err != nil {
				finish()
				return "", fmt.Errorf("ui_contribution: resolve owner memory scope: %w", err)
			}
			encoded, err := json.Marshal(owned)
			finish()
			if err != nil {
				return "", fmt.Errorf("ui_contribution: encode owner execution scope: %w", err)
			}
			snapshot.OwnedExecutionScope = encoded
		}
		if err := scopeStore.SaveSnapshot(context.Background(), snapshot); err != nil {
			return "", err
		}
		return snapshot.SnapshotID, nil
	})
	uiHost.Bridge().SetPermissionSnapshotFactory(func(sessionID, extensionID, moduleID string, generation int64, characterID, conversationID string, grantedPerms []string, expiresAt time.Time) (string, error) {
		snap := permission.NewPermissionSnapshot(permission.PermissionSnapshotRequest{
			SessionID:      sessionID,
			ExtensionID:    extensionID,
			ModuleID:       moduleID,
			Generation:     generation,
			CharacterID:    characterID,
			ConversationID: conversationID,
			GrantedPerms:   grantedPerms,
			Lifetime:       time.Until(expiresAt),
		})
		if err := snap.ValidateGrantedPerms(permIDValidator); err != nil {
			return "", err
		}
		if err := permSnapshotStore.SaveSnapshot(context.Background(), snap); err != nil {
			return "", err
		}
		return snap.SnapshotID, nil
	})
	uiHost.Bridge().SetSnapshotReleaser(func(scopeSnapshotID, permissionSnapshotID string) error {
		ctx := context.Background()
		if scopeSnapshotID != "" {
			if err := scopeStore.DeleteSnapshot(ctx, scopeSnapshotID); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
		if permissionSnapshotID != "" {
			if err := permSnapshotStore.DeleteSnapshot(ctx, permissionSnapshotID); err != nil {
				log.Printf("[original-error] %v", err)
			}
		}
		return nil
	})
	uiContribRepo := sqlite.NewSQLiteUIContributionRepository(store.DB())
	if err := reconcileBuiltinUIContributions(ctx, builtinCatalog, uiContribRepo); err != nil {
		return fmt.Errorf("kernel: reconcile builtin ui contributions: %w", err)
	}
	savedContribs, err := uiContribRepo.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("kernel: list UI contributions: %w", err)
	}
	uiInstallations, err := instRepo.ListInstallations(ctx)
	if err != nil {
		return fmt.Errorf("kernel: list UI installations: %w", err)
	}
	disabledUI := make(map[ui_contribution.ExtensionID]bool)
	for _, inst := range uiInstallations {
		disabledUI[ui_contribution.ExtensionID(inst.ExtensionID)] = inst.InstallationState != domain.InstallationStateInstalled || inst.EnablementState != domain.EnablementEnabled
	}
	slotRegistry := extension_slots.DefaultSlotRegistry()
	pageRegistry := extension_page_host.NewPageRegistry()
	pageSessionMgr := extension_page_host.NewSessionManager()
	relationChecker.sessions = pageSessionMgr
	uiPermValidator := permission.NewUIPermissionValidator()
	pageHost := extension_page_host.NewPageHostWithValidator(pageRegistry, pageSessionMgr, uiPermValidator)
	pageHost.SetExtensionActivator(pageActivationAdapter{coordinator: pluginActivation})
	schemaValidator := schema_ui.NewValidator()
	schemaCache := schema_ui.NewCompilerCache()
	schemaRegistry := schema_ui.NewSchemaRegistry(schemaValidator, schemaCache)
	for _, def := range savedContribs {
		if disabledUI[def.ExtensionID] {
			continue
		}
		if def.Entry.SchemaPath != "" || def.Sandbox.Type == ui_contribution.SandboxSchemaRenderer {
			if len(def.Schema) > 0 {
				if err := schemaRegistry.LoadFromBytesWithContext(string(def.ExtensionID), string(def.ContributionID), def.Integrity.Generation, "", "", def.Schema); err != nil {
					continue
				}
			} else {
				basePath := resolveExtensionBundlePath(b.extRoot, string(def.ExtensionID))
				if basePath == "" || schemaRegistry.LoadFromPathWithContext(string(def.ExtensionID), string(def.ContributionID), def.Integrity.Generation, "", "", basePath, def.Entry.SchemaPath) != nil {
					continue
				}
			}
		}
		if err := uiHost.RegisterContribution(def); err != nil {
			log.Printf("[original-error] %v", err)
		}
	}
	hostCmdRegistry := NewHostCommandRegistry()
	if err := SetupDefaultHostCommands(hostCmdRegistry, hostAPIGateway); err != nil {
		return fmt.Errorf("kernel: setup host commands: %w", err)
	}
	if err := SetupChannelHostCommands(hostCmdRegistry, pluginChannelProviders); err != nil {
		return fmt.Errorf("kernel: setup channel host commands: %w", err)
	}
	actionExecutor := NewUIActionExecutor(hostAPIGateway, workflowExecutor, workflowExecRepo, hostCmdRegistry, opRepo, toolRegistry, scopeManager, newUIActionSnapshotDeriver(scopeStore, permSnapshotStore, permIDValidator))
	dataSourceProvider := NewUIDataSourceProvider(hostAPIGateway)
	uiHost.Bridge().SetHandlers(
		func(ctx context.Context, session *ui_contribution.BridgeSession, action *ui_contribution.UIActionDefinition, invocation ui_contribution.UIActionInvocation) (json.RawMessage, error) {
			return actionExecutor.Execute(ctx, UIActionExecContext{
				SessionID:            session.SessionID,
				ContributionID:       session.ContributionID,
				ExtensionID:          session.ExtensionID,
				ModuleID:             session.ModuleID,
				Generation:           session.Generation,
				ScopeSnapshotID:      session.ScopeSnapshotID,
				PermissionSnapshotID: session.PermissionSnapshotID,
				CharacterID:          session.CharacterID,
				ConversationID:       session.ConversationID,
				SpaceID:              session.SpaceID,
				DeviceID:             session.DeviceID,
				Meta:                 invocation.Meta,
			}, action, invocation.Input)
		},
		func(ctx context.Context, session *ui_contribution.BridgeSession, sourceID string, params json.RawMessage) (json.RawMessage, error) {
			return dataSourceProvider.Query(ctx, session.SessionID, session.ExtensionID, session.ModuleID, sourceID, session.ScopeSnapshotID, session.PermissionSnapshotID, params)
		},
	)
	orderingEngine := ui_ordering.NewOrderingEngine()

	s.uiHost = uiHost
	s.uiProviderRegistry = uiProviderRegistry
	s.uiProviderProfileStore = uiProviderProfileStore
	s.uiContribRepo = uiContribRepo
	s.slotRegistry = slotRegistry
	s.pageRegistry = pageRegistry
	s.pageSessionMgr = pageSessionMgr
	s.pageHost = pageHost
	s.schemaValidator = schemaValidator
	s.schemaCache = schemaCache
	s.schemaRegistry = schemaRegistry
	s.hostCmdRegistry = hostCmdRegistry
	s.actionExecutor = actionExecutor
	s.dataSourceProvider = dataSourceProvider
	s.orderingEngine = orderingEngine
	return nil
}
