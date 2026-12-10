package runtime_supervisor

import (
	"context"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

type DefinitionID string

type DesiredState string

const (
	DesiredRunning      DesiredState = "running"
	DesiredStopped      DesiredState = "stopped"
	DesiredConnected    DesiredState = "connected"
	DesiredDisconnected DesiredState = "disconnected"
	DesiredPaused       DesiredState = "paused"
)

type ActualState string

const (
	ActualCreated     ActualState = "created"
	ActualStarting    ActualState = "starting"
	ActualReady       ActualState = "ready"
	ActualDegraded    ActualState = "degraded"
	ActualDraining    ActualState = "draining"
	ActualStopping    ActualState = "stopping"
	ActualStopped     ActualState = "stopped"
	ActualCrashed     ActualState = "crashed"
	ActualFailed      ActualState = "failed"
	ActualQuarantined ActualState = "quarantined"
)

type HealthStatus string

const (
	HealthHealthy   HealthStatus = "healthy"
	HealthDegraded  HealthStatus = "degraded"
	HealthUnhealthy HealthStatus = "unhealthy"
	HealthUnknown   HealthStatus = "unknown"
)

type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitOpen     CircuitState = "open"
	CircuitHalfOpen CircuitState = "half_open"
)

type StopReason string

const (
	StopReasonManual     StopReason = "manual"
	StopReasonDrain      StopReason = "drain"
	StopReasonCrash      StopReason = "crash"
	StopReasonUpdate     StopReason = "update"
	StopReasonRollback   StopReason = "rollback"
	StopReasonDisable    StopReason = "disable"
	StopReasonUninstall  StopReason = "uninstall"
	StopReasonQuarantine StopReason = "quarantine"
	StopReasonDependency StopReason = "dependency_lost"
	StopReasonResource   StopReason = "resource_limit"
	StopReasonCircuit    StopReason = "circuit_open"
)

type InstanceStrategy string

const (
	StrategySingletonPerModule    InstanceStrategy = "singleton_per_module"
	StrategySingletonPerExtension InstanceStrategy = "singleton_per_extension"
	StrategySingletonGlobal       InstanceStrategy = "singleton_global"
	StrategyPerCharacter          InstanceStrategy = "per_character"
	StrategyPerConversation       InstanceStrategy = "per_conversation"
	StrategyPerInvocation         InstanceStrategy = "per_invocation"
	StrategyPool                  InstanceStrategy = "pool"
)

type RestartPolicy string

const (
	RestartNever              RestartPolicy = "never"
	RestartOnCrash            RestartPolicy = "on_crash"
	RestartOnTransientFailure RestartPolicy = "on_transient_failure"
	RestartAlwaysWithLimit    RestartPolicy = "always_with_limit"
	RestartManual             RestartPolicy = "manual"
)

type ResourceLimits struct {
	MaxMemoryBytes     int64
	MaxCPUPercent      float64
	MaxProcesses       int
	MaxConnections     int
	MaxOpenFiles       int
	MaxQueueDepth      int
	MaxConcurrentCalls int
	MaxExecutionTime   time.Duration
	MaxEventsPerSecond float64
	MaxEventBurst      int
}

type RuntimeIdentity struct {
	InstanceID          string
	RuntimeDefinitionID DefinitionID
	ExtensionID         domain.ExtensionID
	ModuleID            domain.ModuleID
	RuntimeType         domain.RuntimeType
	Generation          int64
	DefinitionHash      string
	SessionNonce        string
}

type InstanceSpec struct {
	DefinitionID     DefinitionID
	ExtensionID      domain.ExtensionID
	ModuleID         domain.ModuleID
	RuntimeType      domain.RuntimeType
	Generation       int64
	Strategy         InstanceStrategy
	Limits           ResourceLimits
	DefinitionHash   string
	DependencySnapID string
	EntryPoint       string
	WorkerCount      int
	Env              map[string]string
	Permissions      []string
	Capabilities     map[string]bool
	HostAccess       domain.RuntimeHostAccess
	Restart          RestartPolicy
	MaxRestarts      int
	RestartWindow    time.Duration
}

type InvocationRequest struct {
	InstanceID   string
	TraceID      string
	InvocationID string
	ParentID     string
	Deadline     time.Time
	Operation    string
	Input        []byte
	Generation   int64
	// Foreground 标记该调用来自前台聊天/实时语音等交互路径；准入排队时
	// 前台调用优先，后台调用在前台占用期间让行。
	Foreground bool
}

type InvocationResult struct {
	InvocationID string
	Status       string
	Output       []byte
	Error        error
	Duration     time.Duration
}

// ExternalInvocationRequest 描述一次由适配器直连运行时宿主执行的外部调用
// （当前为 JavaScript/PluginJS 工具主调用路径）。它必须经过与 Invoke 相同的
// 统一准入链：有界队列、事件速率、实例并发闸门、熔断、代际校验与执行时限；
// 匹配不到受管实例时按 fail-closed 拒绝，不再无准入直通。
type ExternalInvocationRequest struct {
	DefinitionID DefinitionID
	ExtensionID  string
	ModuleID     string
	InvocationID string
	Operation    string
	Generation   int64
	Deadline     time.Time
	// Foreground 标记该调用来自前台聊天/交互会话；队列优先级与后台让行按它生效。
	Foreground bool
}

// ExternalInvocationFunc 在准入通过后执行真实调用；收到的 ctx 已带执行期限
// 与取消语义，返回值按 InvocationResult 记账（失败会计入熔断）。
type ExternalInvocationFunc func(ctx context.Context) InvocationResult

type HealthReport struct {
	Status    HealthStatus
	Reason    string
	CheckedAt time.Time
	Metrics   map[string]any
}

type ReconcileRequest struct {
	DefinitionID DefinitionID
	Desired      DesiredState
	Spec         InstanceSpec
	// Foreground 标记该激活来自前台交互路径，用于 reserveHost 的有界宽限。
	// 当前生产装配中没有可靠的“用户此刻正在交互”信号源（插件激活发生在
	// enablement/container 装配链，调用方拿不到会话前台状态），因此本字段在
	// 非测试代码中保持 false；默认行为不变（无宽限、池满即拒绝），属于
	// fail-safe。后续若接入会话前台状态，应只在真实交互激活处置 true。
	Foreground bool
}

type ReconcileResult struct {
	InstanceID   string
	DefinitionID DefinitionID
	Desired      DesiredState
	Actual       ActualState
	Health       HealthStatus
	Circuit      CircuitState
	Action       string
	Error        error
}

type StateSnapshot struct {
	DefinitionID DefinitionID
	Instances    []InstanceSnapshot
	Generation   int64
	CapturedAt   time.Time
}

type InstanceSnapshot struct {
	InstanceID string
	Identity   RuntimeIdentity
	Desired    DesiredState
	Actual     ActualState
	Health     HealthStatus
	Circuit    CircuitState
	StartedAt  *time.Time
	StoppedAt  *time.Time
	Restarts   int
	Limits     ResourceLimits
}

type RuntimeHealthSnapshot struct {
	InstanceID  string
	Generation  int64
	Health      HealthStatus
	Circuit     CircuitState
	Actual      ActualState
	Quarantined bool
	ActiveCalls int32
	Limits      ResourceLimits
}

type ManagedRuntime interface {
	Start(ctx context.Context) error
	Invoke(ctx context.Context, request InvocationRequest) InvocationResult
	Health(ctx context.Context) HealthReport
	Stop(ctx context.Context, reason StopReason) error
}

type RuntimeFactory interface {
	Type() domain.RuntimeType
	Validate(spec InstanceSpec) error
	Create(ctx context.Context, spec InstanceSpec) (ManagedRuntime, error)
}

type CrashObserver interface {
	RuntimeCrashed(ctx context.Context, extensionID, moduleID string, generation int64, reason string) error
}

type Supervisor interface {
	RegisterFactory(factory RuntimeFactory) error
	Reconcile(ctx context.Context, request ReconcileRequest) ReconcileResult
	Invoke(ctx context.Context, request InvocationRequest) InvocationResult
	Stop(ctx context.Context, instanceID string, reason StopReason) error
	Drain(ctx context.Context, instanceID string, timeout time.Duration) error
	Restart(ctx context.Context, instanceID string) error
	Snapshot(ctx context.Context, defID DefinitionID) StateSnapshot
	GetInstance(ctx context.Context, instanceID string) (InstanceSnapshot, error)
	TrackExternalCall(ctx context.Context, extensionID string, moduleID string) (release func(), ok bool)
	// InvokeExternal 让直连运行时宿主的外部调用（JavaScript/PluginJS 主调用）
	// 复用统一三级准入；未匹配到受管实例或准入拒绝时返回失败结果，不直通。
	InvokeExternal(ctx context.Context, request ExternalInvocationRequest, invoke ExternalInvocationFunc) InvocationResult
}

type instanceEntry struct {
	identity    RuntimeIdentity
	runtime     ManagedRuntime
	desired     DesiredState
	actual      ActualState
	health      HealthStatus
	circuit     CircuitState
	startedAt   *time.Time
	stoppedAt   *time.Time
	lastActive  *time.Time
	restarts    int
	limits      ResourceLimits
	spec        InstanceSpec
	definition  DefinitionID
	generation  int64
	lastError   string
	consecFails int
	activeCalls int32
	// gate 是该实例的并发调用闸门；nil 表示未配置并发上限。
	gate chan struct{}
}

// Stats 中 Instances 只计未停止宿主，Registered 含已停止的可诊断条目。
type Stats struct {
	Definitions int
	Instances   int
	Registered  int
	Ready       int
	ActiveCalls int32
}
