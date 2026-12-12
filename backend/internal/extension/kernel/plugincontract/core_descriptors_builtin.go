package plugincontract

import (
	"github.com/u-ai/backend/internal/devicemesh/business"
)

const CoreMemorySearchServiceID = "memory.search"

// CoreServicePriority 是 Core 占位 Provider 在共享服务图中的稳定优先级。
const CoreServicePriority = 10

func CoreMemorySearchSpec() CoreCapabilitySpec {
	return CoreCapabilitySpec{
		ServiceID: CoreMemorySearchServiceID,
		Version:   CoreDescriptorVersion,
		Summary:   "Search memories owned by the current owner scope",
		Tags:      []string{"memory", "read", "search"},
		Scopes:    []ServiceScope{ServiceScopeDevice, ServiceScopeConversation},
		Permissions: []DescriptorPermission{
			{Capability: "memory.read", Risk: "low"},
		},
		Placement: ServicePlacementDevice,
		Input:     business.MemoryManagementQuery{},
		Output:    business.MemoryManagementResponse{},
	}
}

func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error) {
	return BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec()})
}
