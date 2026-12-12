package plugincontract

import (
	"encoding/json"
	"testing"
)

func TestCoreChatImportSpecContractStable(t *testing.T) {
	spec := CoreChatImportSpec()
	if spec.ServiceID != "chat.import" {
		t.Fatalf("ServiceID 期望 chat.import，实际 %q", spec.ServiceID)
	}
	if spec.Version != CoreDescriptorVersion {
		t.Fatalf("Version 期望 %q，实际 %q", CoreDescriptorVersion, spec.Version)
	}
	if spec.Placement != ServicePlacementDevice {
		t.Fatalf("Placement 期望 device，实际 %q", spec.Placement)
	}
	if len(spec.Scopes) != 1 || spec.Scopes[0] != ServiceScopeDevice {
		t.Fatalf("Scopes 期望 [device]，实际 %v", spec.Scopes)
	}
	if len(spec.Permissions) != 1 || spec.Permissions[0].Capability != "conversation.import" || spec.Permissions[0].Risk != "high" {
		t.Fatalf("Permissions 期望 conversation.import/high，实际 %+v", spec.Permissions)
	}
	inputSchema, err := SchemaForGoValue(spec.Input)
	if err != nil {
		t.Fatalf("input schema: %v", err)
	}
	var inputProbe map[string]any
	if err := json.Unmarshal(inputSchema, &inputProbe); err != nil {
		t.Fatalf("input schema 不是对象：%v", err)
	}
	properties, _ := inputProbe["properties"].(map[string]any)
	if _, ok := properties["operation"]; !ok {
		t.Fatalf("input schema 缺少 operation 属性：%s", inputSchema)
	}
	if _, err := SchemaForGoValue(spec.Output); err != nil {
		t.Fatalf("output schema: %v", err)
	}
}

func TestDefaultCoreDescriptorCatalogContainsChatImport(t *testing.T) {
	catalog, err := DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatal(err)
	}
	entry, found := catalog.Find(CoreChatImportServiceID)
	if !found {
		t.Fatal("默认目录缺少 chat.import")
	}
	if entry.ProviderID != "builtin.core/core/chat.import" {
		t.Fatalf("ProviderID 期望 builtin.core/core/chat.import，实际 %q", entry.ProviderID)
	}
	if entry.CapabilityID != "builtin/core/chat.import" {
		t.Fatalf("CapabilityID 期望 builtin/core/chat.import，实际 %q", entry.CapabilityID)
	}
	if entry.Descriptor.Placement != ServicePlacementDevice {
		t.Fatalf("描述符 Placement 期望 device，实际 %q", entry.Descriptor.Placement)
	}
	if _, found := catalog.Find(CoreMemorySearchServiceID); !found {
		t.Fatal("默认目录不得丢失 memory.search")
	}
}

func TestChatImportEntryToCatalogModule(t *testing.T) {
	catalog, err := DefaultCoreDescriptorCatalog()
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := catalog.Find(CoreChatImportServiceID)
	module := entry.ToCatalogModule()
	if module.Module.PluginID != CoreProviderPluginID || module.Module.ModuleID != CoreProviderModuleID {
		t.Fatalf("模块坐标异常：%+v", module.Module)
	}
	if !module.Enabled || len(module.Services.Provides) != 1 {
		t.Fatalf("目录模块声明异常：%+v", module.Services)
	}
	offer := module.Services.Provides[0]
	if offer.ServiceID != CoreChatImportServiceID || offer.Placement != ServicePlacementDevice {
		t.Fatalf("offer 契约异常：%+v", offer)
	}
	if offer.ContractHash != entry.ContractHash || offer.Version != entry.Version {
		t.Fatalf("offer 哈希/版本与描述符不一致：%+v", offer)
	}

	serviceCatalog := NewServiceCatalog()
	if err := serviceCatalog.Replace(module); err != nil {
		t.Fatal(err)
	}
	graph := serviceCatalog.GraphRequest()
	if len(graph.Providers) != 1 || graph.Providers[0].ProviderID != "builtin.core/core/chat.import" {
		t.Fatalf("服务图未登记 chat.import：%+v", graph.Providers)
	}
}
