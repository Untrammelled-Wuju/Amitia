package providerrouter

import (
	"fmt"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

// RegisterChatImportCoreService 把 chat.import 的 Core 占位登记到共享服务目录，
// 使 host.provider.invoke→BusinessCallerAdapter 能识别该 serviceId 并让 Router
// Routable=true；真实执行由 Builtin CapabilityProviderDefinition（HandlerName=chat.import）
// 接管，插件 Provider 仍以自身清单 offer 覆盖同名 serviceId。
// chat.import 不进入 CoreCapabilitySpec 描述符目录，避免 B 域「全仓仅一条 spec」门禁失配。
func RegisterChatImportCoreService(catalog *plugincontract.ServiceCatalog) error {
	if catalog == nil {
		return fmt.Errorf("providerrouter: chat.import Core 服务登记需要 ServiceCatalog")
	}
	module := plugincontract.ModuleRef{PluginID: plugincontract.CoreProviderPluginID, ModuleID: plugincontract.CoreProviderModuleID}
	return catalog.Replace(plugincontract.CatalogModule{
		Module: module,
		Services: plugincontract.ServiceDeclaration{Provides: []plugincontract.ServiceOffer{
			{
				ServiceID:    plugincontract.CoreChatImportServiceID,
				Version:      plugincontract.CoreDescriptorVersion,
				ContractHash: plugincontract.CoreChatImportContractHash,
				Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeDevice},
				Placement:    plugincontract.ServicePlacementDevice,
				Priority:     plugincontract.CoreServicePriority,
			},
		}},
		Enabled: true,
	})
}
