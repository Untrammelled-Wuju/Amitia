package plugincontract

import (
	"encoding/json"

	"github.com/u-ai/backend/internal/devicemesh/business"
)

const CoreMemorySearchServiceID = "memory.search"
const CoreChatImportServiceID = "chat.import"

// CoreServicePriority 是 Core 占位 Provider 在共享服务图中的稳定优先级。
const CoreServicePriority = 10

type ChatImportCommand struct {
	Operation string          `json:"operation"`
	Input     json.RawMessage `json:"input,omitempty"`
}

type ChatImportResult struct {
	Operation string         `json:"operation,omitempty"`
	Output    map[string]any `json:"output,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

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

func CoreChatImportSpec() CoreCapabilitySpec {
	return CoreCapabilitySpec{
		ServiceID: CoreChatImportServiceID,
		Version:   CoreDescriptorVersion,
		Summary:   "Parse, confirm and promote chat history import batches inside the device scope",
		Tags:      []string{"conversation", "import", "write"},
		Scopes:    []ServiceScope{ServiceScopeDevice},
		Permissions: []DescriptorPermission{
			{Capability: "conversation.import", Risk: "high"},
		},
		Placement: ServicePlacementDevice,
		Input:     ChatImportCommand{},
		Output:    ChatImportResult{},
	}
}

func DefaultCoreDescriptorCatalog() (CoreDescriptorCatalog, error) {
	return BuildCoreDescriptorCatalog([]CoreCapabilitySpec{CoreMemorySearchSpec(), CoreChatImportSpec()})
}
