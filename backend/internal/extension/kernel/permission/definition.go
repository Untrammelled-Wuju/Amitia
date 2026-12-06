package permission

import "github.com/u-ai/backend/internal/extension/kernel/capability"

type PermissionCategory string

const (
	CategoryHostData   PermissionCategory = "host_data"
	CategoryFilesystem PermissionCategory = "filesystem"
	CategoryNetwork    PermissionCategory = "network"
	CategoryDesktop    PermissionCategory = "desktop"
	CategoryExtension  PermissionCategory = "extension"
	CategoryMCP        PermissionCategory = "mcp"
	CategoryWorkflow   PermissionCategory = "workflow"
	CategoryProvider   PermissionCategory = "provider"
	CategoryService    PermissionCategory = "service"
	CategoryGameHost   PermissionCategory = "gamehost"
	CategoryMedia      PermissionCategory = "media"
	CategoryAndroid    PermissionCategory = "android"
	CategoryIOS        PermissionCategory = "ios"
	CategoryBrowser    PermissionCategory = "browser"
)

type ApprovalMode string

const (
	ApprovalAuto        ApprovalMode = "auto"
	ApprovalManual      ApprovalMode = "manual"
	ApprovalDeny        ApprovalMode = "deny"
	ApprovalFullControl ApprovalMode = "full_control"
)

type ChildInvocationPolicy string

const (
	ChildInherit    ChildInvocationPolicy = "inherit"
	ChildReevaluate ChildInvocationPolicy = "reevaluate"
	ChildDeny       ChildInvocationPolicy = "deny"
)

type RemoteExecutionPolicy string

const (
	RemoteExecutionInherit         RemoteExecutionPolicy = "inherit"
	RemoteExecutionRequireApproval RemoteExecutionPolicy = "require_approval"
	RemoteExecutionDeny            RemoteExecutionPolicy = "deny"
)

type PermissionDefinition struct {
	ID                  string                `json:"id"`
	Name                string                `json:"name"`
	Description         string                `json:"description"`
	Category            PermissionCategory    `json:"category"`
	RiskLevel           capability.RiskLevel  `json:"riskLevel"`
	AllowedScopes       []ScopeType           `json:"allowedScopes"`
	PersistentGrantable bool                  `json:"persistentGrantable"`
	RequiresPerUse      bool                  `json:"requiresPerUse"`
	BackgroundAllowed   bool                  `json:"backgroundAllowed"`
	ChildInvocation     ChildInvocationPolicy `json:"childInvocation"`
	TrustedOnly         bool                  `json:"trustedOnly"`
	DefaultApproval     ApprovalMode          `json:"defaultApproval"`
	RemoteExecution     RemoteExecutionPolicy `json:"remoteExecution,omitempty"`
}

type PermissionDefinitionRegistry struct {
	definitions map[string]PermissionDefinition
}

func NewPermissionDefinitionRegistry() *PermissionDefinitionRegistry {
	r := &PermissionDefinitionRegistry{
		definitions: make(map[string]PermissionDefinition),
	}
	r.registerBuiltin()
	return r
}

func (r *PermissionDefinitionRegistry) Register(def PermissionDefinition) {
	r.definitions[def.ID] = def
}

// RegisterPreservingMetadata registers a subsystem definition only when the ID
// is not already canonical. A subsystem must never broaden scopes or replace
// risk/approval/trust metadata owned by the central permission registry.
func (r *PermissionDefinitionRegistry) RegisterPreservingMetadata(def PermissionDefinition) {
	if _, ok := r.definitions[def.ID]; ok {
		return
	}
	r.definitions[def.ID] = def
}

func (r *PermissionDefinitionRegistry) Get(id string) (PermissionDefinition, bool) {
	def, ok := r.definitions[id]
	return def, ok
}

func (r *PermissionDefinitionRegistry) Known(id string) bool {
	_, ok := r.definitions[id]
	return ok
}

func (r *PermissionDefinitionRegistry) List() []PermissionDefinition {
	result := make([]PermissionDefinition, 0, len(r.definitions))
	for _, def := range r.definitions {
		result = append(result, def)
	}
	return result
}

func (r *PermissionDefinitionRegistry) ValidateAll(ids []string) []string {
	unknown := make([]string, 0)
	for _, id := range ids {
		if _, ok := r.definitions[id]; !ok {
			unknown = append(unknown, id)
		}
	}
	return unknown
}

func (r *PermissionDefinitionRegistry) ListByCategory(cat PermissionCategory) []PermissionDefinition {
	result := make([]PermissionDefinition, 0)
	for _, def := range r.definitions {
		if def.Category == cat {
			result = append(result, def)
		}
	}
	return result
}

func (r *PermissionDefinitionRegistry) registerBuiltin() {
	builtins := []PermissionDefinition{
		{ID: "ui.appearance.write", Name: "Modify UI Appearance", Description: "Change the originating device UI appearance", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "character.read", Name: "Read Character", Description: "Read character profile and settings", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "character.write", Name: "Write Character", Description: "Modify character profile and settings", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "conversation.read", Name: "Read Conversation", Description: "Read conversation messages", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "conversation.manage", Name: "Manage Conversation", Description: "Restore, permanently delete and summarize owner conversations", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "conversation.export", Name: "Export Conversation", Description: "Export owner conversation content", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "conversation.import", Name: "Import Conversation", Description: "Parse and persist imported conversations, then promote staged batches into device-owned sessions", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "project.read", Name: "Read Project", Description: "List owner projects together with their workspace mounts", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "project.manage", Name: "Manage Project", Description: "Create, rename, pin, hide and delete owner projects", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "storage.cleanup", Name: "Clean Storage", Description: "Preview and execute device-owned chat cleanup with mandatory backup and VACUUM maintenance", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalFullControl},
		{ID: "storage.backup", Name: "Manage Backups", Description: "Create, list and delete complete device backups", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "storage.restore", Name: "Restore Backup", Description: "Preview and execute complete device data restoration", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalFullControl},
		{ID: "conversation.write", Name: "Write Conversation", Description: "Insert messages into conversation", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "message.send", Name: "Send Message", Description: "Send message to user", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "schedule.create", Name: "创建日程提醒", Description: "在统一调度账本中创建用户明确要求的提醒", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "reminder.read", Name: "读取日程提醒", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "reminder.create", Name: "创建日程提醒", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "reminder.manage", Name: "管理日程提醒", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "reminder.execute", Name: "立即执行日程提醒", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "proactive_task.read", Name: "读取主动任务", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "proactive_task.create", Name: "创建主动任务", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "proactive_task.manage", Name: "管理主动任务", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "proactive_task.execute", Name: "立即执行主动任务", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "active_task.read", Name: "读取主动任务", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "active_task.create", Name: "创建主动任务", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "active_task.manage", Name: "管理主动任务", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "active_task.execute", Name: "立即执行主动任务", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "message.append", Name: "Append Message", Description: "Append explicit text or media messages to a conversation", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "message.interrupt", Name: "Interrupt Conversation Turn", Description: "Interrupt the active turn in the current conversation through the host runtime", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "vector.read", Name: "Search Vectors", Description: "Search vectors in the current extension namespace", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "vector.write", Name: "Write Vectors", Description: "Create or delete vectors in the current extension namespace", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "knowledge.read", Name: "Read Knowledge", Description: "Read tenant-owned canonical knowledge evidence and units; never read memory, worldbook, or arbitrary filesystem paths", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "memory.read", Name: "Read Memory", Description: "Read character memories", Category: CategoryHostData, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "memory.write", Name: "Write Memory", Description: "Create or update memories", Category: CategoryHostData, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "memory.delete", Name: "Delete Memory", Description: "Delete memories", Category: CategoryHostData, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "files.read", Name: "Read Files", Description: "Read files on disk", Category: CategoryFilesystem, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "files.write", Name: "Write Files", Description: "Write or create files", Category: CategoryFilesystem, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeResource}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "files.delete", Name: "Delete Files", Description: "Delete files", Category: CategoryFilesystem, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeResource}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "network.request", Name: "Network Request", Description: "Make HTTP requests", Category: CategoryNetwork, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "desktop.capture", Name: "Desktop Capture", Description: "Capture screen content", Category: CategoryDesktop, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "desktop.input", Name: "Desktop Input", Description: "Control keyboard and mouse", Category: CategoryDesktop, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalFullControl},
		{ID: "desktop.notification", Name: "Desktop Notification", Description: "Show desktop notifications", Category: CategoryDesktop, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "extensions.install", Name: "Install Extension", Description: "Install extensions", Category: CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "extensions.uninstall", Name: "Uninstall Extension", Description: "Uninstall extensions", Category: CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "extensions.read", Name: "Read Extension Inventory", Description: "Read installed extensions", Category: CategoryExtension, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "extensions.enable", Name: "Enable Extension", Description: "Enable or disable extensions", Category: CategoryExtension, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "extensions.invoke", Name: "Invoke Extension", Description: "Invoke extension tools", Category: CategoryExtension, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "mcp.server.connect", Name: "Connect MCP Server", Description: "Connect to MCP servers", Category: CategoryMCP, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "mcp.tools.invoke", Name: "Invoke MCP Tools", Description: "Call MCP server tools", Category: CategoryMCP, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "workflow.execute", Name: "Execute Workflow", Description: "Execute automated workflows", Category: CategoryWorkflow, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, DefaultApproval: ApprovalManual},
		{ID: "provider.use", Name: "Use Provider", Description: "Use AI provider", Category: CategoryProvider, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "provider.configure", Name: "Configure Provider", Description: "Configure provider settings", Category: CategoryProvider, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "secrets.read", Name: "Read Secrets", Description: "Read stored secrets and credentials", Category: CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalFullControl},
		{ID: "secrets.write", Name: "Write Secrets", Description: "Store secrets and credentials", Category: CategoryExtension, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalFullControl},
		{ID: "ui.contribute", Name: "UI Contribution", Description: "Register UI components", Category: CategoryExtension, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalAuto},
		{ID: "scheduler.create", Name: "Create Schedule", Description: "Create scheduled tasks", Category: CategoryExtension, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "process.spawn", Name: "Spawn Process", Description: "Start external processes", Category: CategoryFilesystem, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalFullControl},
		{ID: "service.runtime.execute", Name: "Execute Service Runtime", Description: "Execute code in the trusted service runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "service.process.spawn", Name: "Spawn Service Process", Description: "Spawn child processes from the trusted service runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "service.network.listen_loopback", Name: "Listen on Loopback", Description: "Listen for inbound connections on loopback interface from the service runtime", Category: CategoryService, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: ChildReevaluate, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "service.network.request", Name: "Service Network Request", Description: "Make outbound network requests from the trusted service runtime", Category: CategoryService, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "service.files.package_read", Name: "Read Package Files", Description: "Read files bundled within the extension package", Category: CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, TrustedOnly: true, DefaultApproval: ApprovalAuto},
		{ID: "service.files.extension_data", Name: "Read Extension Data", Description: "Read extension-managed data files from the service runtime", Category: CategoryService, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, TrustedOnly: true, DefaultApproval: ApprovalAuto},
		{ID: "service.files.space_resource", Name: "Access Space Resource", Description: "Access space-owned resources through the service runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "service.secret.use", Name: "Use Secret", Description: "Use stored secrets and credentials within the service runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "service.provider.register", Name: "Register Service Provider", Description: "Register capability providers from the service runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: false, BackgroundAllowed: false, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "plugin.compose", Name: "Compose Plugin Contributions", Description: "Register declared contributions and services through the plugin broker", Category: CategoryExtension, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "service.tool.execute", Name: "Execute Service Tool", Description: "Execute registered tools through the service runtime", Category: CategoryService, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildReevaluate, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: "service.background.run", Name: "Run Background Task", Description: "Run long-lived background tasks within the service runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeExtension, ScopeModule, ScopeGlobal}, PersistentGrantable: false, BackgroundAllowed: true, ChildInvocation: ChildDeny, TrustedOnly: true, DefaultApproval: ApprovalManual},
		{ID: PermissionGameHostControl, Name: "GameHost Control Output", Description: "Allow the plugin to participate in GameHost-managed control output flow", Category: CategoryGameHost, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeModule, ScopeResource}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: PermissionGameHostChannelUse, Name: "GameHost Channel Use", Description: "Allow the runtime to use declared GameHost runtime channels (IPC streams)", Category: CategoryGameHost, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: PermissionGameHostAPIInvoke, Name: "GameHost Host API Invoke", Description: "Allow entering the GameHost Host API gateway; still requires route-specific permissions", Category: CategoryGameHost, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeModule}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: PermissionGameHostArtifactDeploy, Name: "GameHost Artifact Deployment", Description: "Allow a game plugin runtime to deploy or remove its declared artifacts under an explicitly supplied target root", Category: CategoryGameHost, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeModule}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "media.image.read", Name: "Read Image", Description: "Read and analyze images, including OCR and visual understanding", Category: CategoryMedia, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "media.image.generate", Name: "Generate Image", Description: "Generate images using AI providers", Category: CategoryMedia, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "media.send", Name: "Send Media Attachment", Description: "Attach managed artifacts or imported public files to assistant replies", Category: CategoryMedia, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "media.metadata", Name: "Read Media Metadata", Description: "Extract metadata from audio and video files via ResourceURI", Category: CategoryMedia, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "media.convert", Name: "Convert Media", Description: "Convert audio and video files between formats via ResourceURI", Category: CategoryMedia, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: true, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "media.ffmpeg.execute", Name: "Advanced FFmpeg Execution", Description: "Run advanced FFmpeg arguments against one explicit ResourceURI input and output", Category: CategoryMedia, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation, ScopeResource}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual, RemoteExecution: RemoteExecutionRequireApproval},
		{ID: "workspace.read", Name: "Read Workspace", Description: "Read files from explicit local paths or project folders (local/remote/SAF/isolated)", Category: CategoryFilesystem, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "workspace.write", Name: "Write Workspace", Description: "Write or create files at explicit local paths or in project folders", Category: CategoryFilesystem, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeExtension, ScopeCharacter, ScopeConversation, ScopeResource}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "workspace.manage", Name: "Manage Workspace", Description: "Register, update and remove workspace mounts and backends", Category: CategoryFilesystem, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "runtime.host.command.execute", Name: "Execute Host Command", Description: "Run an approved command on the local desktop host", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual, RemoteExecution: RemoteExecutionRequireApproval},
		{ID: "runtime.linux.shell.execute", Name: "Execute Linux Shell", Description: "Execute a one-shot shell command in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.terminal.control", Name: "Control Linux Terminal", Description: "Control an interactive terminal session in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.terminal.read", Name: "Read Linux Terminal", Description: "Read output from an interactive terminal session in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "runtime.linux.file.read", Name: "Read Linux Files", Description: "Read files from the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "runtime.linux.file.write", Name: "Write Linux Files", Description: "Write or create files in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.file.control", Name: "Control Linux Files", Description: "Move, delete, copy or change permissions in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.archive.read", Name: "Read Linux Archives", Description: "Inspect archives in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "runtime.linux.archive.write", Name: "Write Linux Archives", Description: "Create or extract archives in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.network.inspect", Name: "Inspect Linux Network", Description: "Inspect network state from the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "runtime.linux.network.public", Name: "Use Linux Network", Description: "Make public network requests from the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.network.download", Name: "Download Linux Network Content", Description: "Download files from the network in the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.ssh.read", Name: "Read Linux SSH", Description: "Inspect configured SSH targets from the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "runtime.linux.ssh.exec", Name: "Execute Linux SSH", Description: "Execute commands through a configured SSH target from the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "runtime.linux.chroot.read", Name: "Read Linux Chroot", Description: "Inspect configured chroot targets from the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalAuto},
		{ID: "runtime.linux.chroot.exec", Name: "Execute Linux Chroot", Description: "Execute commands in configured chroot targets from the Android Linux guest runtime", Category: CategoryService, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.health.read", Name: "Read Health Data", Description: "Read HealthKit health and fitness data", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.health.write", Name: "Write Health Data", Description: "Write data to HealthKit", Category: CategoryIOS, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.calendar.read", Name: "Read Calendar", Description: "Read calendar events and calendars", Category: CategoryIOS, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.calendar.write", Name: "Write Calendar", Description: "Create or modify calendar events", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.reminders.read", Name: "Read Reminders", Description: "Read reminders from EventKit", Category: CategoryIOS, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.reminders.write", Name: "Write Reminders", Description: "Create or modify reminders", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.contacts.read", Name: "Read Contacts", Description: "Read contacts from the address book", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.contacts.write", Name: "Write Contacts", Description: "Create or modify contacts", Category: CategoryIOS, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.bluetooth.scan", Name: "Scan Bluetooth", Description: "Scan for Bluetooth peripherals", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.bluetooth.connect", Name: "Connect Bluetooth", Description: "Connect to a Bluetooth peripheral", Category: CategoryIOS, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.homekit.read", Name: "Read HomeKit", Description: "Read HomeKit home and accessory state", Category: CategoryIOS, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.homekit.write", Name: "Write HomeKit", Description: "Control HomeKit accessories", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.clipboard.read", Name: "Read Clipboard", Description: "Read iOS pasteboard content", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.clipboard.write", Name: "Write Clipboard", Description: "Write to iOS pasteboard", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.media.photos", Name: "Access Photos", Description: "Access photo library", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.media.camera", Name: "Use Camera", Description: "Capture photos using the camera", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.alarms.read", Name: "Read Alarms", Description: "Read alarm information", Category: CategoryIOS, RiskLevel: capability.RiskLow, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "ios.alarms.write", Name: "Write Alarms", Description: "Create or modify alarms", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.share.send", Name: "Send Share", Description: "Send share content via share sheet", Category: CategoryIOS, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.shortcuts.execute", Name: "Execute Shortcut", Description: "Run shortcut actions", Category: CategoryIOS, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "ios.background.run", Name: "Run Background Task", Description: "Run background tasks", Category: CategoryIOS, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: true, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "browser.runtime", Name: "Browser Runtime", Description: "Start and manage the browser runtime", Category: CategoryBrowser, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "browser.session.create", Name: "Create Browser Session", Description: "Create new browser sessions", Category: CategoryBrowser, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "browser.session.manage", Name: "Manage Browser Session", Description: "Close and inspect browser sessions", Category: CategoryBrowser, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "browser.tab.manage", Name: "Manage Browser Tab", Description: "Create, close, list and activate browser tabs", Category: CategoryBrowser, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "browser.navigate", Name: "Browser Navigation", Description: "Navigate pages and control page loading", Category: CategoryBrowser, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "browser.dom.read", Name: "Read Browser DOM", Description: "Read page DOM snapshots", Category: CategoryBrowser, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "browser.dom.query", Name: "Query Browser DOM", Description: "Find elements and scroll within pages", Category: CategoryBrowser, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "browser.interact", Name: "Browser Interaction", Description: "Click, input, select, hover and scroll on page elements", Category: CategoryBrowser, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
		{ID: "browser.resources.download", Name: "Browser Download", Description: "Download resources through the browser", Category: CategoryBrowser, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "browser.resources.upload", Name: "Browser Upload", Description: "Upload resources through the browser", Category: CategoryBrowser, RiskLevel: capability.RiskHigh, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: false, RequiresPerUse: true, BackgroundAllowed: false, ChildInvocation: ChildDeny, DefaultApproval: ApprovalManual},
		{ID: "browser.resources.screenshot", Name: "Browser Screenshot", Description: "Take page screenshots", Category: CategoryBrowser, RiskLevel: capability.RiskMedium, AllowedScopes: []ScopeType{ScopeGlobal, ScopeCharacter, ScopeConversation}, PersistentGrantable: true, BackgroundAllowed: false, ChildInvocation: ChildInherit, DefaultApproval: ApprovalManual},
	}
	builtins = append(builtins, builtinAndroidPermissionDefinitions()...)
	for _, def := range builtins {
		r.Register(def)
	}
}
