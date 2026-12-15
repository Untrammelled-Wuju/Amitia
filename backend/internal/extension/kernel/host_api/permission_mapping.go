package host_api

import (
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
)

type PermissionMappingEntry struct {
	PermissionID string
	Resource     string
	Scope        permission.ScopeType
}

func DefaultPermissionMapping() map[Method][]PermissionMappingEntry {
	return map[Method][]PermissionMappingEntry{
		MethodStateGet:                     {{PermissionID: "storage.state.read", Resource: "state"}},
		MethodStateCAS:                     {{PermissionID: "storage.state.write", Resource: "state"}},
		MethodStateDelete:                  {{PermissionID: "storage.state.write", Resource: "state"}},
		MethodStateList:                    {{PermissionID: "storage.state.read", Resource: "state"}},
		MethodSecretGet:                    {{PermissionID: "secret.read", Resource: "secret"}},
		MethodResourceOpen:                 {{PermissionID: "resource.read", Resource: "resource"}},
		MethodResourceRead:                 {{PermissionID: "resource.read", Resource: "resource"}},
		MethodResourceWrite:                {{PermissionID: "resource.write", Resource: "resource"}},
		MethodResourceClose:                {{PermissionID: "resource.read", Resource: "resource"}},
		MethodResourceStat:                 {{PermissionID: "resource.read", Resource: "resource"}},
		MethodResourceLink:                 {{PermissionID: "resource.read", Resource: "resource"}},
		MethodResourceDelete:               {{PermissionID: "resource.write", Resource: "resource"}},
		MethodEventEmit:                    {{PermissionID: "event.emit", Resource: "event"}},
		MethodEventSubscribe:               {{PermissionID: "event.subscribe", Resource: "event"}},
		MethodEventUnsubscribe:             {{PermissionID: "event.subscribe", Resource: "event"}},
		MethodScheduleCreate:               {{PermissionID: "schedule.create", Resource: "schedule"}},
		MethodScheduleCancel:               {{PermissionID: "schedule.manage", Resource: "schedule"}},
		MethodScheduleList:                 {{PermissionID: "schedule.create", Resource: "schedule"}},
		MethodScheduleRun:                  {{PermissionID: "schedule.manage", Resource: "schedule"}},
		MethodScheduleUpdate:               {{PermissionID: "schedule.manage", Resource: "schedule"}},
		MethodScheduleHistory:              {{PermissionID: "schedule.create", Resource: "schedule"}},
		MethodToolExecute:                  {{PermissionID: "tool.invoke", Resource: "tool"}},
		MethodPluginPreview:                {{PermissionID: "extensions.install", Resource: "extension", Scope: permission.ScopeGlobal}},
		MethodPluginInstall:                {{PermissionID: "extensions.install", Resource: "extension", Scope: permission.ScopeGlobal}},
		MethodPluginUninstall:              {{PermissionID: "extensions.uninstall", Resource: "extension", Scope: permission.ScopeGlobal}},
		MethodPluginList:                   {{PermissionID: "extensions.read", Resource: "extension", Scope: permission.ScopeGlobal}},
		MethodPluginContributionRegister:   {{PermissionID: "plugin.compose", Resource: "plugin_contribution"}},
		MethodPluginContributionUnregister: {{PermissionID: "plugin.compose", Resource: "plugin_contribution"}},
		MethodPluginServiceProvide:         {{PermissionID: "plugin.compose", Resource: "plugin_service"}},
		MethodPluginServiceUnprovide:       {{PermissionID: "plugin.compose", Resource: "plugin_service"}},
		MethodPluginServiceRequire:         {{PermissionID: "plugin.compose", Resource: "plugin_service"}},
		MethodPluginServiceRelease:         {{PermissionID: "plugin.compose", Resource: "plugin_service"}},
		MethodPluginAdapterInvoke:          {{PermissionID: "plugin.compose", Resource: "plugin_adapter"}},
		MethodPluginAdapterCancel:          {{PermissionID: "plugin.compose", Resource: "plugin_adapter"}},
		MethodCharacterRead:                {{PermissionID: "character.read", Resource: "character"}},
		MethodCharacterList:                {{PermissionID: "character.read", Resource: "character"}},
		MethodCharacterCreate:              {{PermissionID: "character.write", Resource: "character"}},
		MethodCharacterUpdate:              {{PermissionID: "character.write", Resource: "character"}},
		MethodCharacterDelete:              {{PermissionID: "character.write", Resource: "character"}},
		MethodCharacterSetActive:           {{PermissionID: "character.write", Resource: "character"}},
		MethodConversationList:             {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodConversationRead:             {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodConversationTurns:            {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodConversationUpdate:           {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationTurnSteer:        {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationSearch:           {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodConversationScope:            {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodConversationCreate:           {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationDelete:           {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationMessageSend:      {{PermissionID: "message.send", Resource: "conversation"}},
		MethodConversationMessageAppend:    {{PermissionID: "message.append", Resource: "conversation"}},
		MethodConversationTurnInterrupt:    {{PermissionID: "message.interrupt", Resource: "conversation"}},
		MethodConversationTurnAwait:        {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodConversationArchive:          {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationPin:              {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationFork:             {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationReorder:          {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodDirectoryList:                {{PermissionID: "workspace.read", Resource: "workspace"}},
		MethodDirectoryCreate:              {{PermissionID: "workspace.write", Resource: "workspace"}},
		MethodDirectoryPick:                {{PermissionID: "workspace.read", Resource: "workspace"}},
		MethodSkillList:                    {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodProjectList:                  {{PermissionID: "project.read", Resource: "project"}},
		MethodProjectCreate:                {{PermissionID: "project.manage", Resource: "project"}},
		MethodProjectUpdate:                {{PermissionID: "project.manage", Resource: "project"}},
		MethodProjectDelete:                {{PermissionID: "project.manage", Resource: "project"}},
		MethodProjectReorder:               {{PermissionID: "project.manage", Resource: "project"}},
		MethodMemoryQuery:                  {{PermissionID: "memory.read", Resource: "memory"}},
		MethodProviderInvoke:               {{PermissionID: "provider.invoke", Resource: "provider"}},
		MethodModelInvoke:                  {{PermissionID: "provider.invoke", Resource: "provider"}},
		MethodModelDefaults:                {{PermissionID: "provider.invoke", Resource: "provider"}},
		MethodApprovalRequest:              {{PermissionID: "approval.request", Resource: "approval"}},
		MethodExtensionDataRead:            {{PermissionID: "extension.data.read", Resource: "extension_data"}},
		MethodVectorUpsert:                 {{PermissionID: "vector.write", Resource: "vector"}},
		MethodVectorSearch:                 {{PermissionID: "vector.read", Resource: "vector"}},
		MethodVectorDelete:                 {{PermissionID: "vector.write", Resource: "vector"}},
		MethodUINotify:                     {{PermissionID: "ui.notify", Resource: "ui"}},
		MethodUIDialog:                     {{PermissionID: "ui.dialog", Resource: "ui"}},
		MethodUINavigate:                   {{PermissionID: "ui.navigate", Resource: "ui"}},
		MethodOverlayOpen:                  {{PermissionID: "overlay.manage", Resource: "overlay"}},
		MethodOverlayUpdate:                {{PermissionID: "overlay.manage", Resource: "overlay"}},
		MethodOverlayClose:                 {{PermissionID: "overlay.manage", Resource: "overlay"}},
		MethodOverlayList:                  {{PermissionID: "overlay.manage", Resource: "overlay"}},
		MethodDeviceList:                   {{PermissionID: "device.read", Resource: "device"}},
		MethodDevicePluginInvoke:           {{PermissionID: "extension.remote.invoke", Resource: "extension"}},
		MethodDeviceStateGet:               {{PermissionID: "storage.state.read", Resource: "state"}},
		MethodDeviceStateSet:               {{PermissionID: "storage.state.write", Resource: "state"}},
		MethodDeviceStateList:              {{PermissionID: "storage.state.read", Resource: "state"}},
		MethodLeaseAcquire:                 {{PermissionID: "device.lease", Resource: "device"}},
		MethodLeaseRelease:                 {{PermissionID: "device.lease", Resource: "device"}},
		MethodLeaseStatus:                  {{PermissionID: "device.read", Resource: "device"}},
		MethodAgentWake:                    {{PermissionID: "agent.wake", Resource: "conversation"}},
		MethodClipboardWrite:               {{PermissionID: "clipboard.write", Resource: "clipboard"}},
		MethodClipboardRead:                {{PermissionID: "clipboard.read", Resource: "clipboard"}},
		MethodRuntimeHealth:                {{PermissionID: "runtime.health.read", Resource: "runtime"}},
		MethodRuntimeSnapshot:              {{PermissionID: "runtime.health.read", Resource: "runtime"}},
		MethodRuntimeMaintenanceStatus:     {{PermissionID: "runtime.maintenance.read", Resource: "runtime"}},
		MethodRuntimeMaintenanceOverview:   {{PermissionID: "runtime.maintenance.read", Resource: "runtime"}},
		MethodRuntimeMaintenanceConfig:     {{PermissionID: "runtime.maintenance.read", Resource: "runtime"}},
		MethodRuntimeMaintenanceUpdate:     {{PermissionID: "runtime.maintenance.write", Resource: "runtime"}},
		MethodRuntimeCleanupTemp:           {{PermissionID: "runtime.maintenance.write", Resource: "runtime"}},
		MethodRuntimeRotateLogs:            {{PermissionID: "runtime.maintenance.write", Resource: "runtime"}},
		MethodRuntimeCheckDBIntegrity:      {{PermissionID: "runtime.maintenance.write", Resource: "runtime"}},
		MethodWorkspaceRead:                {{PermissionID: "workspace.read", Resource: "workspace"}},
		MethodWorkspaceWrite:               {{PermissionID: "workspace.write", Resource: "workspace"}},
		MethodStorageCleanup:               {{PermissionID: "storage.cleanup", Resource: "storage"}},
		MethodStorageBackup:                {{PermissionID: "storage.backup", Resource: "storage"}},
		MethodStorageRestore:               {{PermissionID: "storage.restore", Resource: "storage"}},
		MethodConversationLogsRead:         {{PermissionID: "conversation.read", Resource: "conversation"}},
		MethodConversationLogsManage:       {{PermissionID: "conversation.manage", Resource: "conversation"}},
		MethodConversationLogsExport:       {{PermissionID: "conversation.export", Resource: "conversation"}},
		MethodNetworkRequest:               {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkTCPOpen:               {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkTCPRead:               {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkTCPWrite:              {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkTCPClose:              {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkUDPOpen:               {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkUDPReceive:            {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkUDPSend:               {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkUDPClose:              {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkWebSocketOpen:         {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkWebSocketReceive:      {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkWebSocketSend:         {{PermissionID: "service.network.request", Resource: "network"}},
		MethodNetworkWebSocketClose:        {{PermissionID: "service.network.request", Resource: "network"}},
		MethodMigrationSQLExecute:          {},
		MethodMigrationSQLQuery:            {},
	}
}

func RoutePermissionForMethod(method Method) []PermissionRequirement {
	if permission, _, ok := scheduledMethod(method); ok {
		return []PermissionRequirement{{Name: permission, Resource: "schedule"}}
	}
	entries, ok := DefaultPermissionMapping()[method]
	if !ok {
		return nil
	}
	out := make([]PermissionRequirement, 0, len(entries))
	for _, e := range entries {
		out = append(out, PermissionRequirement{Name: e.PermissionID, Resource: e.Resource, Scope: e.Scope})
	}
	return out
}

func RouteScopeForMethod(method Method) ScopePolicy {
	if _, _, ok := scheduledMethod(method); ok {
		return ScopePolicy{Namespaced: true}
	}
	switch method {
	case MethodStateGet, MethodStateCAS, MethodStateDelete, MethodStateList:
		return ScopePolicy{Namespaced: true}
	case MethodSecretGet:
		return ScopePolicy{Namespaced: true}
	case MethodResourceOpen, MethodResourceRead, MethodResourceClose, MethodResourceStat, MethodResourceLink, MethodResourceDelete:
		return ScopePolicy{Namespaced: true}
	case MethodResourceWrite:
		return ScopePolicy{Namespaced: true}
	case MethodCharacterRead:
		return ScopePolicy{RequireRoles: []string{"character"}}
	case MethodCharacterList, MethodCharacterCreate, MethodCharacterUpdate, MethodCharacterDelete, MethodCharacterSetActive:
		return ScopePolicy{Namespaced: true}
	case MethodConversationRead, MethodConversationSearch, MethodConversationTurns, MethodApprovalRequest:
		return ScopePolicy{RequireRoles: []string{"conversation"}}
	case MethodConversationList:
		return ScopePolicy{Namespaced: true}
	case MethodConversationCreate, MethodConversationDelete, MethodConversationScope:
		return ScopePolicy{Namespaced: true}
	case MethodConversationMessageSend, MethodConversationMessageAppend, MethodConversationTurnInterrupt, MethodConversationTurnAwait:
		return ScopePolicy{Namespaced: true}
	case MethodConversationArchive, MethodConversationPin, MethodConversationFork, MethodConversationReorder, MethodConversationUpdate, MethodConversationTurnSteer, MethodProjectList, MethodProjectCreate, MethodProjectUpdate, MethodProjectDelete, MethodProjectReorder:
		return ScopePolicy{Namespaced: true}
	case MethodMemoryQuery:
		return ScopePolicy{RequireRoles: []string{"character", "conversation"}, AllowNarrowing: true}
	case MethodEventEmit, MethodEventSubscribe, MethodEventUnsubscribe:
		return ScopePolicy{}
	case MethodDirectoryList, MethodDirectoryCreate, MethodDirectoryPick:
		return ScopePolicy{}
	case MethodScheduleCreate, MethodScheduleCancel, MethodScheduleList, MethodScheduleRun, MethodScheduleUpdate, MethodScheduleHistory:
		return ScopePolicy{Namespaced: true}
	case MethodToolExecute:
		return ScopePolicy{RequireRoles: []string{"invocation"}}
	case MethodExtensionDataRead:
		return ScopePolicy{Namespaced: true}
	case MethodVectorUpsert, MethodVectorSearch, MethodVectorDelete:
		return ScopePolicy{Namespaced: true}
	case MethodUINotify, MethodUIDialog, MethodUINavigate, MethodOverlayOpen, MethodOverlayUpdate, MethodOverlayClose, MethodOverlayList:
		return ScopePolicy{RequireRoles: []string{"session"}}
	case MethodDeviceList, MethodDevicePluginInvoke, MethodDeviceStateGet, MethodDeviceStateSet, MethodDeviceStateList,
		MethodLeaseAcquire, MethodLeaseRelease, MethodLeaseStatus, MethodAgentWake:
		return ScopePolicy{Namespaced: true}
	case MethodClipboardWrite, MethodClipboardRead:
		return ScopePolicy{RequireRoles: []string{"session"}}
	case MethodRuntimeHealth:
		return ScopePolicy{Namespaced: true}
	case MethodWorkspaceRead, MethodWorkspaceWrite:
		return ScopePolicy{Namespaced: true}
	case MethodStorageCleanup, MethodStorageBackup, MethodStorageRestore:
		return ScopePolicy{Namespaced: true}
	case MethodConversationLogsRead, MethodConversationLogsManage, MethodConversationLogsExport:
		return ScopePolicy{Namespaced: true}
	case MethodPluginContributionRegister, MethodPluginContributionUnregister,
		MethodPluginServiceProvide, MethodPluginServiceUnprovide, MethodPluginServiceRequire, MethodPluginServiceRelease,
		MethodPluginAdapterInvoke, MethodPluginAdapterCancel:
		return ScopePolicy{Namespaced: true}
	default:
		return ScopePolicy{}
	}
}

func IsDataRouteMethod(method Method) bool {
	if _, _, ok := scheduledMethod(method); ok {
		return true
	}
	switch method {
	case MethodStateGet, MethodStateCAS, MethodStateDelete, MethodStateList, MethodDeviceStateGet, MethodDeviceStateSet, MethodDeviceStateList,
		MethodLeaseAcquire, MethodLeaseRelease, MethodLeaseStatus,
		MethodResourceOpen, MethodResourceRead, MethodResourceWrite, MethodResourceClose, MethodResourceStat, MethodResourceLink, MethodResourceDelete,
		MethodCharacterRead, MethodCharacterList, MethodCharacterCreate, MethodCharacterUpdate, MethodCharacterDelete, MethodCharacterSetActive, MethodConversationList, MethodConversationRead, MethodConversationSearch, MethodConversationTurns, MethodConversationCreate, MethodConversationDelete, MethodConversationScope, MethodMemoryQuery, MethodRuntimeHealth, MethodWorkspaceRead, MethodWorkspaceWrite, MethodStorageCleanup, MethodStorageBackup, MethodStorageRestore, MethodConversationLogsRead, MethodConversationLogsManage, MethodConversationLogsExport, MethodExtensionDataRead,
		MethodConversationArchive, MethodConversationPin, MethodConversationFork, MethodConversationReorder, MethodConversationUpdate, MethodConversationTurnSteer, MethodProjectList, MethodProjectCreate, MethodProjectUpdate, MethodProjectDelete, MethodProjectReorder,
		MethodVectorUpsert, MethodVectorSearch, MethodVectorDelete:
		return true
	default:
		return false
	}
}

func RouteRiskForMethod(method Method) RiskLevel {
	if _, action, ok := scheduledMethod(method); ok {
		if action == "read" {
			return RiskLow
		}
		return RiskMedium
	}
	switch method {
	case MethodStateCAS, MethodStateDelete, MethodDeviceStateSet, MethodLeaseAcquire, MethodLeaseRelease, MethodAgentWake, MethodResourceWrite, MethodOverlayOpen, MethodOverlayUpdate:
		return RiskMedium
	case MethodCharacterDelete:
		return RiskHigh
	case MethodRuntimeMaintenanceUpdate, MethodRuntimeCleanupTemp, MethodRuntimeRotateLogs, MethodRuntimeCheckDBIntegrity:
		return RiskHigh
	case MethodWorkspaceWrite:
		return RiskHigh
	case MethodStorageCleanup, MethodStorageBackup, MethodStorageRestore:
		return RiskHigh
	case MethodConversationLogsManage:
		return RiskHigh
	case MethodConversationLogsExport:
		return RiskMedium
	case MethodScheduleCreate, MethodScheduleCancel, MethodScheduleRun, MethodScheduleUpdate:
		return RiskMedium
	case MethodDirectoryCreate, MethodDirectoryPick, MethodConversationReorder, MethodProjectReorder, MethodConversationUpdate, MethodCharacterCreate, MethodCharacterUpdate, MethodCharacterSetActive:
		return RiskMedium
	case MethodApprovalRequest:
		return RiskMedium
	case MethodUIDialog:
		return RiskMedium
	case MethodToolExecute, MethodPluginPreview, MethodPluginInstall, MethodPluginUninstall,
		MethodPluginContributionRegister, MethodPluginContributionUnregister,
		MethodPluginServiceProvide, MethodPluginServiceUnprovide, MethodPluginServiceRequire, MethodPluginServiceRelease,
		MethodPluginAdapterInvoke, MethodPluginAdapterCancel,
		MethodConversationCreate, MethodConversationDelete, MethodConversationMessageSend, MethodConversationMessageAppend, MethodConversationTurnInterrupt, MethodConversationTurnSteer:
		return RiskHigh
	case MethodConversationArchive, MethodConversationPin, MethodConversationFork, MethodProjectCreate, MethodProjectUpdate, MethodProjectDelete:
		return RiskHigh
	case MethodExtensionDataRead:
		return RiskMedium
	case MethodVectorUpsert, MethodVectorSearch, MethodVectorDelete:
		return RiskMedium
	case MethodNetworkRequest, MethodNetworkTCPOpen, MethodNetworkTCPRead, MethodNetworkTCPWrite, MethodNetworkTCPClose,
		MethodNetworkUDPOpen, MethodNetworkUDPReceive, MethodNetworkUDPSend, MethodNetworkUDPClose,
		MethodNetworkWebSocketOpen, MethodNetworkWebSocketReceive, MethodNetworkWebSocketSend, MethodNetworkWebSocketClose:
		return RiskMedium
	case MethodDevicePluginInvoke:
		return RiskHigh
	case MethodMigrationSQLExecute:
		return RiskHigh
	default:
		return RiskLow
	}
}

func RouteSideEffectForMethod(method Method) SideEffectLevel {
	if _, action, ok := scheduledMethod(method); ok {
		if action == "read" {
			return SideEffectReadOnly
		}
		if action == "execute" {
			return SideEffectExternal
		}
		return SideEffectWrite
	}
	switch method {
	case MethodStateGet, MethodStateList, MethodDeviceStateGet, MethodDeviceStateList, MethodDeviceList, MethodLeaseStatus, MethodResourceOpen, MethodResourceRead, MethodResourceStat,
		MethodResourceLink, MethodCharacterRead, MethodCharacterList, MethodConversationList, MethodConversationRead, MethodConversationSearch, MethodConversationTurns, MethodConversationTurnAwait, MethodConversationScope, MethodMemoryQuery, MethodScheduleList, MethodScheduleHistory, MethodExtensionDataRead, MethodPluginList, MethodVectorSearch, MethodProjectList, MethodOverlayList:
		return SideEffectReadOnly
	case MethodStateCAS, MethodStateDelete, MethodDeviceStateSet, MethodLeaseAcquire, MethodLeaseRelease, MethodResourceWrite, MethodResourceDelete, MethodScheduleCreate, MethodScheduleCancel, MethodScheduleRun, MethodScheduleUpdate, MethodVectorUpsert, MethodVectorDelete, MethodConversationCreate, MethodConversationDelete, MethodConversationTurnInterrupt, MethodConversationTurnSteer, MethodUINavigate, MethodOverlayOpen, MethodOverlayUpdate, MethodOverlayClose:
		return SideEffectWrite
	case MethodConversationArchive, MethodConversationPin, MethodConversationFork, MethodConversationReorder, MethodConversationUpdate, MethodProjectCreate, MethodProjectUpdate, MethodProjectDelete, MethodProjectReorder, MethodCharacterCreate, MethodCharacterUpdate, MethodCharacterDelete, MethodCharacterSetActive:
		return SideEffectWrite
	case MethodRuntimeMaintenanceUpdate, MethodRuntimeCleanupTemp, MethodRuntimeRotateLogs, MethodRuntimeCheckDBIntegrity:
		return SideEffectWrite
	case MethodWorkspaceRead, MethodDirectoryList, MethodDirectoryPick:
		return SideEffectReadOnly
	case MethodWorkspaceWrite, MethodDirectoryCreate:
		return SideEffectWrite
	case MethodStorageCleanup, MethodStorageBackup, MethodStorageRestore:
		return SideEffectWrite
	case MethodConversationLogsRead, MethodConversationLogsExport:
		return SideEffectReadOnly
	case MethodConversationLogsManage:
		return SideEffectWrite
	case MethodPluginContributionRegister, MethodPluginContributionUnregister,
		MethodPluginServiceProvide, MethodPluginServiceUnprovide, MethodPluginServiceRequire, MethodPluginServiceRelease,
		MethodPluginAdapterCancel:
		return SideEffectWrite
	case MethodPluginAdapterInvoke:
		return SideEffectExternal
	case MethodEventEmit:
		return SideEffectWrite
	case MethodToolExecute, MethodPluginPreview, MethodPluginInstall, MethodPluginUninstall, MethodDevicePluginInvoke, MethodAgentWake, MethodConversationMessageSend, MethodConversationMessageAppend, MethodNetworkRequest, MethodNetworkTCPOpen, MethodNetworkTCPRead, MethodNetworkTCPWrite, MethodNetworkTCPClose,
		MethodNetworkUDPOpen, MethodNetworkUDPReceive, MethodNetworkUDPSend, MethodNetworkUDPClose,
		MethodNetworkWebSocketOpen, MethodNetworkWebSocketReceive, MethodNetworkWebSocketSend, MethodNetworkWebSocketClose:
		return SideEffectExternal
	case MethodMigrationSQLExecute:
		return SideEffectWrite
	case MethodMigrationSQLQuery:
		return SideEffectReadOnly
	default:
		return SideEffectNone
	}
}

func RegisterPermissionDefinitions(registry *permission.PermissionDefinitionRegistry) {
	if registry == nil {
		return
	}
	defs := []permission.PermissionDefinition{
		{ID: "storage.state.read", Name: "Read Extension State", Description: "Read namespaced extension state", Category: permission.CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "storage.state.write", Name: "Write Extension State", Description: "Create, update, or delete namespaced extension state", Category: permission.CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "secret.read", Name: "Read Scoped Secret", Description: "Read a secret exposed to the current extension or module scope", Category: permission.CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, TrustedOnly: true, DefaultApproval: permission.ApprovalFullControl},
		{ID: "resource.read", Name: "Read Host Resource", Description: "Read a host-managed resource through a scoped resource handle", Category: permission.CategoryFilesystem, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule, permission.ScopeResource}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalManual},
		{ID: "resource.write", Name: "Write Host Resource", Description: "Modify a host-managed resource through a scoped resource handle", Category: permission.CategoryFilesystem, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule, permission.ScopeResource}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "event.emit", Name: "Emit Host Event", Description: "Publish an event through the host event bus", Category: permission.CategoryExtension, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "event.subscribe", Name: "Subscribe Host Event", Description: "Subscribe to events visible to the current extension or module scope", Category: permission.CategoryExtension, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "schedule.create", Name: "Create Schedule", Description: "Create a namespaced scheduled host task", Category: permission.CategoryWorkflow, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "schedule.manage", Name: "Manage Schedule", Description: "Cancel or modify a namespaced scheduled host task", Category: permission.CategoryWorkflow, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "tool.invoke", Name: "Invoke Host Tool", Description: "Invoke a host tool from an extension runtime", Category: permission.CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule, permission.ScopeTool}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "extensions.install", Name: "Install Extension", Description: "Install a verified plugin package through the host package manager", Category: permission.CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalManual},
		{ID: "extensions.uninstall", Name: "Uninstall Extension", Description: "Uninstall a plugin package through the host package manager", Category: permission.CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalManual},
		{ID: "extensions.read", Name: "Read Extension Inventory", Description: "Read installed extension versions and enablement state", Category: permission.CategoryExtension, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "character.read", AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeCharacter}},
		{ID: "conversation.read", AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeConversation, permission.ScopeCharacter}},
		{ID: "memory.read", AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeCharacter, permission.ScopeConversation}},
		{ID: "provider.invoke", Name: "Invoke Provider", Description: "Invoke an AI provider through the host provider boundary", Category: permission.CategoryProvider, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalManual},
		{ID: "message.append", Name: "Append Conversation Message", Description: "Append explicit text or media messages to a conversation through the host chat store", Category: permission.CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "message.interrupt", Name: "Interrupt Conversation Turn", Description: "Interrupt the active turn in the current conversation through the host runtime", Category: permission.CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeCharacter, permission.ScopeConversation, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "extension.data.read", Name: "Read Extension Data Source", Description: "Read a host-registered extension data source for migration or synchronization", Category: permission.CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildDeny, TrustedOnly: true, DefaultApproval: permission.ApprovalAuto},
		{ID: "approval.request", Name: "Request User Approval", Description: "Ask the active conversation owner to approve one tool call through the host approval broker", Category: permission.CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalAuto},
		{ID: "vector.read", Name: "Search Extension Vectors", Description: "Search vectors in the current extension namespace", Category: permission.CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "vector.write", Name: "Write Extension Vectors", Description: "Create or delete vectors in the current extension namespace", Category: permission.CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "ui.notify", Name: "Show Notification", Description: "Display a host notification in the active user session", Category: permission.CategoryDesktop, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "ui.dialog", Name: "Show Dialog", Description: "Display an interactive host dialog in the active user session", Category: permission.CategoryDesktop, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "ui.navigate", Name: "Navigate UI", Description: "Navigate the host UI in the active user session", Category: permission.CategoryDesktop, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "overlay.manage", Name: "Manage Floating Overlay", Description: "Open, update, close, and inspect floating host overlay windows", Category: permission.CategoryDesktop, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "device.read", Name: "Read Mesh Devices", Description: "List trusted devices and online presence in the current Space", Category: permission.CategoryExtension, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "device.lease", Name: "Manage Device Lease", Description: "Acquire and release exclusive device leases within the extension namespace", Category: permission.CategoryExtension, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "agent.wake", Name: "Wake Agent Turn", Description: "Trigger a background or interactive agent wake turn with untrusted payload isolation", Category: permission.CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "extension.remote.invoke", Name: "Invoke Remote Plugin Action", Description: "Dispatch plugin tool invocations to another trusted device in the Space", Category: permission.CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "clipboard.write", Name: "Write Clipboard", Description: "Write data to the user clipboard", Category: permission.CategoryDesktop, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: permission.ChildReevaluate, DefaultApproval: permission.ApprovalManual},
		{ID: "clipboard.read", Name: "Read Clipboard", Description: "Read data from the user clipboard", Category: permission.CategoryDesktop, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalManual},
		{ID: "runtime.health.read", Name: "Read Runtime Health", Description: "Read health state for the current runtime scope", Category: permission.CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "runtime.maintenance.read", Name: "Read Runtime Maintenance", Description: "Read task executor status and maintenance configuration", Category: permission.CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "runtime.maintenance.write", Name: "Manage Runtime Maintenance", Description: "Update task executor limits and run host maintenance actions", Category: permission.CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildReevaluate, TrustedOnly: true, DefaultApproval: permission.ApprovalFullControl},
		{ID: "service.network.request", AllowedScopes: []permission.ScopeType{permission.ScopeExtension, permission.ScopeModule, permission.ScopeGlobal}},
		{ID: "migration.sql.execute", Name: "Execute Migration SQL", Description: "Execute migration SQL through the host migration boundary", Category: permission.CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, TrustedOnly: true, DefaultApproval: permission.ApprovalManual},
		{ID: "migration.sql.query", Name: "Query Migration SQL", Description: "Query migration state through the host migration boundary", Category: permission.CategoryExtension, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeExtension, permission.ScopeModule}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, TrustedOnly: true, DefaultApproval: permission.ApprovalManual},
		{ID: "settings.read", Name: "Read System Settings", Description: "Inspect writable application settings and consumers", Category: permission.CategoryDesktop, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "settings.write", Name: "Update System Settings", Description: "Modify or undo writable application settings", Category: permission.CategoryDesktop, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalManual},
		{ID: "extensions.manage", Name: "Manage Extensions", Description: "Inspect, install, enable, disable, update, or uninstall extensions", Category: permission.CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalManual},
		{ID: "continuity.read", Name: "Read Continuity Tasks", Description: "List or inspect continuity threads and tasks", Category: permission.CategoryWorkflow, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "continuity.manage", Name: "Manage Continuity Tasks", Description: "Create, pause, resume, or cancel continuity tasks", Category: permission.CategoryWorkflow, RiskLevel: capability.RiskMedium, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalManual},
		{ID: "rsi.read", Name: "Read RSI Status", Description: "Inspect evolution goals, candidates, champions, and runtime breakers", Category: permission.CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
		{ID: "rsi.control", Name: "Control RSI Evolution", Description: "Create or control evolution goals, cycles, and champion rollbacks", Category: permission.CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: permission.ChildDeny, DefaultApproval: permission.ApprovalManual},
		{ID: "capabilities.discover", Name: "Discover Capabilities", Description: "Search and inspect available capability schemas within authorized scope", Category: permission.CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []permission.ScopeType{permission.ScopeGlobal, permission.ScopeSession, permission.ScopeCharacter, permission.ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: permission.ChildInherit, DefaultApproval: permission.ApprovalAuto},
	}
	for _, d := range defs {
		registry.RegisterPreservingMetadata(d)
	}
}
