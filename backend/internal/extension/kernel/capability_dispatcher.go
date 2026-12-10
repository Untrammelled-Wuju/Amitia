package kernel

import (
	"encoding/json"
	"time"

	coreexec "github.com/u-ai/backend/internal/execution"
)

type InvocationScope struct {
	SpaceID        string
	DeviceID       string
	RuntimeID      string
	PrincipalType  string
	CharacterID    string
	ConversationID string
	Channel        string
	SessionID      string
	Message        string
	Source         string
	IsInternal     bool
	Trigger        string
	TraceID        string
	RequestID      string
	ToolCallID     string
	CorrelationID  string
	CausationID    string
	PermissionMode string
	ExecContext    *coreexec.ExecutionContext
}

type ContextContribution struct {
	Source     string
	Priority   int
	Content    string
	TokenLimit int
	ExpiresAt  *time.Time
	Metadata   map[string]string
}

type ReplyView struct {
	MessageID      string
	CharacterID    string
	ConversationID string
	Channel        string
	Content        string
	CreatedAt      time.Time
}

type ToolDispatchError struct {
	Code      string
	Message   string
	Detail    string
	Retryable bool
}

type ToolDispatchResult struct {
	RunID       string
	Status      string
	Output      json.RawMessage
	Error       *ToolDispatchError
	DurationMS  int64
	VisibleText string
	ForceVoice  bool
}

type ActivatedSkill struct {
	ActivationID        string
	ExtensionID         string
	Name                string
	Source              string
	Scope               string
	CompatibilityStatus string
	Prompt              string
	BodyTokens          int
	ContentHash         string
	Explicit            bool
	ToolMappings        []map[string]any
}
