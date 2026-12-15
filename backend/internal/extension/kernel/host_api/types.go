package host_api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/permission"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

type Method string

const (
	MethodToolExecute                  Method = "host.tool.execute"
	MethodPluginPreview                Method = "host.plugin.preview"
	MethodPluginInstall                Method = "host.plugin.install"
	MethodPluginUninstall              Method = "host.plugin.uninstall"
	MethodPluginList                   Method = "host.plugin.list"
	MethodPluginContributionRegister   Method = "plugin.contribution.register"
	MethodPluginContributionUnregister Method = "plugin.contribution.unregister"
	MethodPluginServiceProvide         Method = "plugin.service.provide"
	MethodPluginServiceUnprovide       Method = "plugin.service.unprovide"
	MethodPluginServiceRequire         Method = "plugin.service.require"
	MethodPluginServiceRelease         Method = "plugin.service.release"
	MethodPluginAdapterInvoke          Method = "plugin.adapter.invoke"
	MethodPluginAdapterCancel          Method = "plugin.adapter.cancel"
	MethodStateGet                     Method = "host.state.get"
	MethodStateCAS                     Method = "host.state.cas"
	MethodStateDelete                  Method = "host.state.delete"
	MethodStateList                    Method = "host.state.list"
	MethodSecretGet                    Method = "host.secret.get"
	MethodResourceOpen                 Method = "host.resource.open"
	MethodResourceRead                 Method = "host.resource.read"
	MethodResourceWrite                Method = "host.resource.write"
	MethodResourceClose                Method = "host.resource.close"
	MethodResourceStat                 Method = "host.resource.stat"
	MethodResourceLink                 Method = "host.resource.link"
	MethodResourceDelete               Method = "host.resource.delete"
	MethodEventEmit                    Method = "host.event.emit"
	MethodEventSubscribe               Method = "host.event.subscribe"
	MethodEventUnsubscribe             Method = "host.event.unsubscribe"
	MethodScheduleCreate               Method = "host.schedule.create"
	MethodScheduleCancel               Method = "host.schedule.cancel"
	MethodScheduleList                 Method = "host.schedule.list"
	MethodScheduleRun                  Method = "host.schedule.run"
	MethodScheduleUpdate               Method = "host.schedule.update"
	MethodScheduleHistory              Method = "host.schedule.history"
	MethodUINotify                     Method = "host.ui.notify"
	MethodUIDialog                     Method = "host.ui.dialog"
	MethodUINavigate                   Method = "host.ui.navigate"
	MethodOverlayOpen                  Method = "host.overlay.open"
	MethodOverlayUpdate                Method = "host.overlay.update"
	MethodOverlayClose                 Method = "host.overlay.close"
	MethodOverlayList                  Method = "host.overlay.list"
	MethodDeviceList                   Method = "host.device.list"
	MethodDevicePluginInvoke           Method = "host.device.plugin.invoke"
	MethodDeviceStateGet               Method = "host.device.state.get"
	MethodDeviceStateSet               Method = "host.device.state.set"
	MethodDeviceStateList              Method = "host.device.state.list"
	MethodLeaseAcquire                 Method = "host.lease.acquire"
	MethodLeaseRelease                 Method = "host.lease.release"
	MethodLeaseStatus                  Method = "host.lease.status"
	MethodAgentWake                    Method = "host.agent.wake"
	MethodClipboardWrite               Method = "host.clipboard.write"
	MethodClipboardRead                Method = "host.clipboard.read"
	MethodCharacterRead                Method = "host.character.read"
	MethodCharacterList                Method = "host.character.list"
	MethodCharacterCreate              Method = "host.character.create"
	MethodCharacterUpdate              Method = "host.character.update"
	MethodCharacterDelete              Method = "host.character.delete"
	MethodCharacterSetActive           Method = "host.character.set_active"
	MethodConversationList             Method = "host.conversation.list"
	MethodConversationRead             Method = "host.conversation.read"
	MethodConversationSearch           Method = "host.conversation.search"
	MethodConversationCreate           Method = "host.conversation.create"
	MethodConversationScope            Method = "host.conversation.scope"
	MethodConversationDelete           Method = "host.conversation.delete"
	MethodConversationMessageSend      Method = "host.conversation.message.send"
	MethodConversationMessageAppend    Method = "host.conversation.message.append"
	MethodConversationTurnInterrupt    Method = "host.conversation.turn.interrupt"
	MethodConversationTurnAwait        Method = "host.conversation.turn.await"
	MethodConversationArchive          Method = "host.conversation.archive"
	MethodConversationPin              Method = "host.conversation.pin"
	MethodConversationFork             Method = "host.conversation.fork"
	MethodConversationReorder          Method = "host.conversation.reorder"
	MethodConversationTurns            Method = "host.conversation.turns"
	MethodConversationUpdate           Method = "host.conversation.update"
	MethodConversationTurnSteer        Method = "host.conversation.turn.steer"
	MethodDirectoryList                Method = "host.directory.list"
	MethodDirectoryCreate              Method = "host.directory.create"
	MethodDirectoryPick                Method = "host.directory.pick"
	MethodSkillList                    Method = "host.skill.list"
	MethodProjectList                  Method = "host.project.list"
	MethodProjectCreate                Method = "host.project.create"
	MethodProjectUpdate                Method = "host.project.update"
	MethodProjectDelete                Method = "host.project.delete"
	MethodProjectReorder               Method = "host.project.reorder"
	MethodMemoryQuery                  Method = "host.memory.query"
	MethodProviderInvoke               Method = "host.provider.invoke"
	MethodModelDefaults                Method = "host.model.defaults"
	MethodModelInvoke                  Method = "host.model.invoke"
	MethodApprovalRequest              Method = "host.approval.request"
	MethodExtensionDataRead            Method = "host.extension.data.read"
	MethodVectorUpsert                 Method = "host.vector.upsert"
	MethodVectorSearch                 Method = "host.vector.search"
	MethodVectorDelete                 Method = "host.vector.delete"
	MethodRuntimeHealth                Method = "host.runtime.health"
	MethodRuntimeSnapshot              Method = "host.runtime.snapshot"
	MethodRuntimeMaintenanceStatus     Method = "host.runtime.maintenance.status"
	MethodRuntimeMaintenanceOverview   Method = "host.runtime.maintenance.overview"
	MethodRuntimeMaintenanceConfig     Method = "host.runtime.maintenance.config"
	MethodRuntimeMaintenanceUpdate     Method = "host.runtime.maintenance.update"
	MethodRuntimeCleanupTemp           Method = "host.runtime.cleanup_temp"
	MethodRuntimeRotateLogs            Method = "host.runtime.rotate_logs"
	MethodRuntimeCheckDBIntegrity      Method = "host.runtime.check_db_integrity"
	MethodWorkspaceRead                Method = "host.workspace.read"
	MethodWorkspaceWrite               Method = "host.workspace.write"
	MethodStorageCleanup               Method = "host.storage.cleanup"
	MethodStorageBackup                Method = "host.storage.backup"
	MethodStorageRestore               Method = "host.storage.restore"
	MethodConversationLogsRead         Method = "host.conversation_logs.read"
	MethodConversationLogsManage       Method = "host.conversation_logs.manage"
	MethodConversationLogsExport       Method = "host.conversation_logs.export"
	MethodNetworkRequest               Method = "host.network.request"
	MethodNetworkTCPOpen               Method = "host.network.tcp.open"
	MethodNetworkTCPRead               Method = "host.network.tcp.read"
	MethodNetworkTCPWrite              Method = "host.network.tcp.write"
	MethodNetworkTCPClose              Method = "host.network.tcp.close"
	MethodNetworkUDPOpen               Method = "host.network.udp.open"
	MethodNetworkUDPReceive            Method = "host.network.udp.receive"
	MethodNetworkUDPSend               Method = "host.network.udp.send"
	MethodNetworkUDPClose              Method = "host.network.udp.close"
	MethodNetworkWebSocketOpen         Method = "host.network.websocket.open"
	MethodNetworkWebSocketReceive      Method = "host.network.websocket.receive"
	MethodNetworkWebSocketSend         Method = "host.network.websocket.send"
	MethodNetworkWebSocketClose        Method = "host.network.websocket.close"

	MethodMigrationSQLExecute Method = "migration.sql.execute"
	MethodMigrationSQLQuery   Method = "migration.sql.query"
)

type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

type SideEffectLevel string

const (
	SideEffectNone     SideEffectLevel = "none"
	SideEffectReadOnly SideEffectLevel = "read_only"
	SideEffectWrite    SideEffectLevel = "write"
	SideEffectExternal SideEffectLevel = "external"
)

type ScopePolicy struct {
	RequireRoles   []string
	AllowNarrowing bool
	Namespaced     bool
}

type RateLimit struct {
	MaxPerSecond int
	MaxPerMinute int
	Burst        int
}

type PermissionRequirement struct {
	Name     string
	Resource string
	Scope    permission.ScopeType
}

type CallRequest struct {
	CallID                string
	RuntimeIdentity       runtime_supervisor.RuntimeIdentity
	Method                Method
	Version               int
	Input                 json.RawMessage
	ScopeSnapshotID       string
	TargetScopeSnapshotID string
	PermissionSnapshotID  string
	TraceID               string
	RootExecutionID       string
	InvocationID          string
	IdempotencyKey        string
	ApprovalRecordID      string
	ExecutionContext      permission.PermissionExecutionContext
	ParentID              string
	Deadline              time.Time
	UserInitiated         bool
	SpaceID               string
	CharacterID           string
	ConversationID        string
	Channel               string
}

type CallResult struct {
	Status       string
	Output       json.RawMessage
	Error        *Error
	ResourceRefs []ResourceReference
	SideEffects  []RecordedSideEffect
	Metadata     map[string]any
}

type ResourceReference struct {
	HandleID  string
	Type      string
	Namespace string
	OwnerID   string
	ExpiresAt *time.Time
}

type RecordedSideEffect struct {
	Kind   string
	Target string
	Detail string
}

type Error struct {
	Code    string
	Message string
	Detail  string
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

func (e *Error) ErrorCode() string {
	if e == nil {
		return ""
	}
	return e.Code
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.Code {
	case ErrorCodeTimeout:
		return ErrTimeout
	case ErrorCodeCancelled:
		return ErrCancelled
	case ErrorCodePermissionDenied:
		return ErrPermissionDenied
	case ErrorCodeScopeDenied:
		return ErrScopeDenied
	case ErrorCodeUpstream:
		return ErrUpstream
	}
	return nil
}

type Route struct {
	Method          Method
	Version         int
	InputSchema     json.RawMessage
	OutputSchema    json.RawMessage
	Permission      []PermissionRequirement
	ScopePolicy     ScopePolicy
	RiskLevel       RiskLevel
	SideEffectLevel SideEffectLevel
	RateLimit       RateLimit
	Timeout         time.Duration
	Handler         Handler
}

type Handler func(ctx context.Context, request CallRequest) (CallResult, error)

type Session struct {
	SessionID       string
	RuntimeIdentity runtime_supervisor.RuntimeIdentity
	Generation      int64
	AllowedVersions map[Method]int
	CreatedAt       time.Time
	ExpiresAt       *time.Time
	Active          bool
}

type Gateway interface {
	RegisterRoute(route Route) error
	OpenSession(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, allowedVersions map[Method]int) (Session, error)
	CloseSession(ctx context.Context, sessionID string) error
	Call(ctx context.Context, request CallRequest) CallResult
	QueryCapability(ctx context.Context, method Method) (Route, bool)
	ListMethods(ctx context.Context) []Method
}

var (
	ErrRouteExists        = errors.New("host_api: route already registered")
	ErrRouteNotFound      = errors.New("host_api: route not found")
	ErrSessionNotFound    = errors.New("host_api: session not found")
	ErrSessionExpired     = errors.New("host_api: session expired")
	ErrIdentityInvalid    = errors.New("host_api: runtime identity invalid")
	ErrGenerationStale    = errors.New("host_api: generation stale")
	ErrPermissionDenied   = errors.New("host_api: permission denied")
	ErrScopeDenied        = errors.New("host_api: scope denied")
	ErrInputInvalid       = errors.New("host_api: input invalid")
	ErrOutputInvalid      = errors.New("host_api: output invalid")
	ErrRateLimited        = errors.New("host_api: rate limited")
	ErrTimeout            = errors.New("host_api: timeout")
	ErrCancelled          = errors.New("host_api: cancelled")
	ErrUpstream           = errors.New("host_api: upstream error")
	ErrMethodNotFound     = errors.New("host_api: method not found")
	ErrVersionUnsupported = errors.New("host_api: version unsupported")
	ErrHostUnavailable    = errors.New("host_api: host unavailable")
)

const (
	StatusSuccess   = "success"
	StatusFailed    = "failed"
	StatusRejected  = "rejected"
	StatusTimeout   = "timeout"
	StatusCancelled = "cancelled"
	StatusRateLimit = "rate_limited"
)

const (
	ErrorCodeMethodNotFound            = "method_not_found"
	ErrorCodeVersionUnsupported        = "version_unsupported"
	ErrorCodeIdentityInvalid           = "identity_invalid"
	ErrorCodeGenerationStale           = "generation_stale"
	ErrorCodePermissionDenied          = "permission_denied"
	ErrorCodeScopeDenied               = "scope_denied"
	ErrorCodeApprovalRequired          = "approval_required"
	ErrorCodeInputInvalid              = "input_invalid"
	ErrorCodeOutputInvalid             = "output_invalid"
	ErrorCodeRateLimited               = "rate_limited"
	ErrorCodeTimeout                   = "timeout"
	ErrorCodeCancelled                 = "cancelled"
	ErrorCodeUpstream                  = "upstream_error"
	ErrorCodeResourceNotFound          = "resource_not_found"
	ErrorCodeStateConflict             = "state_conflict"
	ErrorCodeQuotaExceeded             = "quota_exceeded"
	ErrorCodeHostUnavailable           = "host_unavailable"
	ErrorCodeUIHostUnavailable         = "ui_host_unavailable"
	ErrorCodeDialogHostUnavailable     = "dialog_host_unavailable"
	ErrorCodeNavigationHostUnavailable = "navigation_host_unavailable"
	ErrorCodeInternal                  = "internal_error"
)

type PermissionChecker interface {
	Check(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, requirements []PermissionRequirement) error
}

type PermissionSnapshotStore interface {
	Get(ctx context.Context, snapshotID string) (*permission.PermissionSnapshot, error)
}

type PermissionSnapshotReader interface {
	GetSnapshot(ctx context.Context, snapshotID string) (permission.PermissionSnapshot, error)
}

type PermissionSnapshotChecker interface {
	Check(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, permissionSnapshotID string, requirements []PermissionRequirement) error
}

type ScopeChecker interface {
	Check(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, scopeSnapshotID string, policy ScopePolicy) error
}

type TargetScopeChecker interface {
	CheckTarget(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, request CallRequest, policy ScopePolicy) error
}

type AuditWriter interface {
	RecordCallStart(ctx context.Context, request CallRequest) error
	RecordCall(ctx context.Context, request CallRequest, result CallResult)
}

type PermissionCheckerFunc func(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, requirements []PermissionRequirement) error
type ScopeCheckerFunc func(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, scopeSnapshotID string, policy ScopePolicy) error
type PermissionSnapshotCheckerFunc func(ctx context.Context, identity runtime_supervisor.RuntimeIdentity, permissionSnapshotID string, requirements []PermissionRequirement) error

func (f PermissionCheckerFunc) Check(ctx context.Context, id runtime_supervisor.RuntimeIdentity, req []PermissionRequirement) error {
	return f(ctx, id, req)
}

func (f ScopeCheckerFunc) Check(ctx context.Context, id runtime_supervisor.RuntimeIdentity, sid string, p ScopePolicy) error {
	return f(ctx, id, sid, p)
}

func (f PermissionSnapshotCheckerFunc) Check(ctx context.Context, id runtime_supervisor.RuntimeIdentity, sid string, req []PermissionRequirement) error {
	return f(ctx, id, sid, req)
}

var _ domain.ExtensionID
