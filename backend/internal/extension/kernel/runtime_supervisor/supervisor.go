package runtime_supervisor

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

const (
	foregroundAdmissionGrace        = 2 * time.Second
	foregroundAdmissionPollInterval = 10 * time.Millisecond
)

var (
	ErrFactoryExists       = errors.New("runtime_supervisor: factory already registered")
	ErrFactoryNotFound     = errors.New("runtime_supervisor: factory not found for type")
	ErrInstanceNotFound    = errors.New("runtime_supervisor: instance not found")
	ErrInstanceExists      = errors.New("runtime_supervisor: instance already exists")
	ErrInvalidSpec         = errors.New("runtime_supervisor: invalid spec")
	ErrCircuitOpen         = errors.New("runtime_supervisor: circuit open")
	ErrQueueFull           = errors.New("runtime_supervisor: queue full")
	ErrGenerationMismatch  = errors.New("runtime_supervisor: generation mismatch")
	ErrDependencyMissing   = errors.New("runtime_supervisor: dependency snapshot missing")
	ErrMaxRestartsExceeded = errors.New("runtime_supervisor: max restarts exceeded")
	ErrInstanceDraining    = errors.New("runtime_supervisor: instance draining")
	ErrResourceQuota       = errors.New("runtime_supervisor: host resource quota exhausted")
)

type DefaultSupervisor struct {
	mu             sync.RWMutex
	factories      map[domain.RuntimeType]RuntimeFactory
	instances      map[string]*instanceEntry
	byDefinition   map[DefinitionID][]string
	circuitConfig  CircuitConfig
	crashObserver  CrashObserver
	healthObserver HealthObserver
	// activationObserver 只在实例按需启动/复用成功后收到通知，用于触发真实
	// 探测回填；nil 表示不启用（默认）。
	activationObserver ActivationObserver
	admission          AdmissionConfig
	governor           *ColdPoolManager
	rateLimiter        *EventRateLimiter
	residentGuard      func(domain.ExtensionID) bool
}

// SetResidentGuard 注入常驻扩展判定：空闲回收必须跳过这些扩展的宿主，
// 否则显式常驻会被当成普通空闲实例回收。guard 为 nil 时恢复默认（不豁免）。
func (s *DefaultSupervisor) SetResidentGuard(guard func(domain.ExtensionID) bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.residentGuard = guard
	s.mu.Unlock()
}

type CircuitConfig struct {
	FailureThreshold int
	RecoveryAfter    time.Duration
	HalfOpenAttempts int
}

func NewDefaultSupervisor() *DefaultSupervisor {
	admission := DefaultAdmissionConfig()
	return &DefaultSupervisor{
		factories:    make(map[domain.RuntimeType]RuntimeFactory),
		instances:    make(map[string]*instanceEntry),
		byDefinition: make(map[DefinitionID][]string),
		circuitConfig: CircuitConfig{
			FailureThreshold: 5,
			RecoveryAfter:    30 * time.Second,
			HalfOpenAttempts: 1,
		},
		admission:   admission,
		governor:    NewColdPoolManager(admission.coldPoolConfig()),
		rateLimiter: NewEventRateLimiter(admission.EventsPerSecond, admission.EventBurst),
	}
}

// SetAdmissionConfig 重设宿主/调用准入上限。仅在装配或运维变更时调用；
// 运行中重设不会迁移已占用的池账目，随后的新激活与调用按新配置执行。
func (s *DefaultSupervisor) SetAdmissionConfig(config AdmissionConfig) {
	if s == nil {
		return
	}
	config = config.withDefaults()
	s.mu.Lock()
	s.admission = config
	s.governor = NewColdPoolManager(config.coldPoolConfig())
	s.rateLimiter = NewEventRateLimiter(config.EventsPerSecond, config.EventBurst)
	s.mu.Unlock()
}

// SetCircuitConfig 设置熔断阈值与恢复窗口。
func (s *DefaultSupervisor) SetCircuitConfig(config CircuitConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.circuitConfig = config
}

func (s *DefaultSupervisor) SetCrashObserver(observer CrashObserver) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.crashObserver = observer
}

func (s *DefaultSupervisor) RegisterFactory(factory RuntimeFactory) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := factory.Type()
	if _, exists := s.factories[t]; exists {
		return fmt.Errorf("%w: %s", ErrFactoryExists, t)
	}
	s.factories[t] = factory
	return nil
}

func (s *DefaultSupervisor) Reconcile(ctx context.Context, request ReconcileRequest) ReconcileResult {
	result := s.reconcile(ctx, request)
	s.notifyActivation(ctx, result)
	return result
}

// notifyActivation 只在本次调用确实让实例处于可用状态时通知观察者；失败、停止
// 或隔离结果不触发回填。观察者复用真实 Probe，失败不会被当作 healthy。
func (s *DefaultSupervisor) notifyActivation(ctx context.Context, result ReconcileResult) {
	if s == nil || result.Error != nil || result.InstanceID == "" {
		return
	}
	if result.Actual != ActualReady && result.Actual != ActualDegraded {
		return
	}
	if result.Desired != DesiredRunning && result.Desired != DesiredConnected {
		return
	}
	s.mu.RLock()
	observer := s.activationObserver
	s.mu.RUnlock()
	if observer == nil {
		return
	}
	observer.RuntimeActivated(ctx, result)
}

func (s *DefaultSupervisor) reconcile(ctx context.Context, request ReconcileRequest) ReconcileResult {
	if err := ctx.Err(); err != nil {
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        err,
		}
	}
	s.mu.Lock()
	factory, ok := s.factories[request.Spec.RuntimeType]
	s.mu.Unlock()
	if !ok {
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        fmt.Errorf("%w: %s", ErrFactoryNotFound, request.Spec.RuntimeType),
		}
	}
	if err := factory.Validate(request.Spec); err != nil {
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        fmt.Errorf("%w: %w", ErrInvalidSpec, err),
		}
	}
	instanceID := s.findInstance(request.DefinitionID, request.Spec.Strategy, request.Spec.Generation)
	switch request.Desired {
	case DesiredRunning, DesiredConnected:
		if instanceID == "" {
			return s.startInstance(ctx, factory, request)
		}
		return s.verifyRunning(ctx, instanceID, request)
	case DesiredStopped, DesiredDisconnected:
		if instanceID == "" {
			return ReconcileResult{
				DefinitionID: request.DefinitionID,
				Desired:      request.Desired,
				Actual:       ActualStopped,
			}
		}
		return s.stopReconcile(ctx, instanceID, request)
	case DesiredPaused:
		if instanceID == "" {
			return ReconcileResult{
				DefinitionID: request.DefinitionID,
				Desired:      request.Desired,
				Actual:       ActualStopped,
				Error:        ErrInstanceNotFound,
			}
		}
		return s.pauseInstance(ctx, instanceID, request)
	}
	return ReconcileResult{
		DefinitionID: request.DefinitionID,
		Desired:      request.Desired,
		Actual:       ActualFailed,
		Error:        fmt.Errorf("runtime_supervisor: unknown desired state %s", request.Desired),
	}
}

func (s *DefaultSupervisor) startInstance(ctx context.Context, factory RuntimeFactory, request ReconcileRequest) ReconcileResult {
	instanceID := newInstanceID(request.Spec)
	if err := s.reserveHost(ctx, request.Spec.ExtensionID, instanceID, request.Foreground); err != nil {
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        fmt.Errorf("%w: extension=%s instance=%s: %w", ErrResourceQuota, request.Spec.ExtensionID, instanceID, err),
		}
	}
	managed, err := factory.Create(ctx, request.Spec)
	if err != nil {
		s.releaseHost(request.Spec.ExtensionID, instanceID)
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        err,
		}
	}
	if err := managed.Start(ctx); err != nil {
		cleanupErr := managed.Stop(context.WithoutCancel(ctx), StopReasonCrash)
		s.releaseHost(request.Spec.ExtensionID, instanceID)
		startErr := err
		if cleanupErr != nil {
			startErr = fmt.Errorf("%w; cleanup failed: %w", err, cleanupErr)
		}
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        startErr,
		}
	}
	now := time.Now().UTC()
	identity := RuntimeIdentity{
		InstanceID:          instanceID,
		RuntimeDefinitionID: request.DefinitionID,
		ExtensionID:         request.Spec.ExtensionID,
		ModuleID:            request.Spec.ModuleID,
		RuntimeType:         request.Spec.RuntimeType,
		Generation:          request.Spec.Generation,
		DefinitionHash:      request.Spec.DefinitionHash,
		SessionNonce:        uuid.NewString(),
	}
	entry := &instanceEntry{
		identity:   identity,
		runtime:    managed,
		desired:    request.Desired,
		actual:     ActualReady,
		health:     HealthHealthy,
		circuit:    CircuitClosed,
		startedAt:  &now,
		lastActive: &now,
		limits:     request.Spec.Limits,
		spec:       request.Spec,
		definition: request.DefinitionID,
		generation: request.Spec.Generation,
		gate:       s.callGate(request.Spec),
	}
	s.mu.Lock()
	s.instances[instanceID] = entry
	s.byDefinition[request.DefinitionID] = append(s.byDefinition[request.DefinitionID], instanceID)
	s.mu.Unlock()
	return ReconcileResult{
		InstanceID:   instanceID,
		DefinitionID: request.DefinitionID,
		Desired:      request.Desired,
		Actual:       ActualReady,
		Health:       HealthHealthy,
		Circuit:      CircuitClosed,
		Action:       "started",
	}
}

func (s *DefaultSupervisor) verifyRunning(ctx context.Context, instanceID string, request ReconcileRequest) ReconcileResult {
	s.mu.RLock()
	entry, ok := s.instances[instanceID]
	s.mu.RUnlock()
	if !ok {
		return s.startInstance(ctx, nil, request)
	}
	if entry.generation != request.Spec.Generation {
		if err := s.stopLocked(ctx, instanceID, StopReasonUpdate); err != nil {
			return ReconcileResult{
				InstanceID:   instanceID,
				DefinitionID: request.DefinitionID,
				Desired:      request.Desired,
				Actual:       entry.actual,
				Error:        err,
			}
		}
		return s.startInstance(ctx, mustFactory(s, request.Spec.RuntimeType), request)
	}
	if entry.actual == ActualCrashed || entry.actual == ActualFailed {
		return s.restartInstance(ctx, instanceID, request)
	}
	return ReconcileResult{
		InstanceID:   instanceID,
		DefinitionID: request.DefinitionID,
		Desired:      request.Desired,
		Actual:       entry.actual,
		Health:       entry.health,
		Circuit:      entry.circuit,
		Action:       "noop",
	}
}

func (s *DefaultSupervisor) stopReconcile(ctx context.Context, instanceID string, request ReconcileRequest) ReconcileResult {
	if err := s.stopLocked(ctx, instanceID, StopReasonManual); err != nil {
		return ReconcileResult{
			InstanceID:   instanceID,
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        err,
		}
	}
	return ReconcileResult{
		InstanceID:   instanceID,
		DefinitionID: request.DefinitionID,
		Desired:      request.Desired,
		Actual:       ActualStopped,
		Action:       "stopped",
	}
}

func (s *DefaultSupervisor) pauseInstance(ctx context.Context, instanceID string, request ReconcileRequest) ReconcileResult {
	s.mu.Lock()
	entry, ok := s.instances[instanceID]
	if !ok {
		s.mu.Unlock()
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        ErrInstanceNotFound,
		}
	}
	entry.desired = DesiredPaused
	entry.actual = ActualDegraded
	s.mu.Unlock()
	return ReconcileResult{
		InstanceID:   instanceID,
		DefinitionID: request.DefinitionID,
		Desired:      DesiredPaused,
		Actual:       ActualDegraded,
		Health:       HealthDegraded,
		Action:       "paused",
	}
}

func (s *DefaultSupervisor) restartInstance(ctx context.Context, instanceID string, request ReconcileRequest) ReconcileResult {
	s.mu.Lock()
	entry, ok := s.instances[instanceID]
	if !ok {
		s.mu.Unlock()
		return ReconcileResult{
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualFailed,
			Error:        ErrInstanceNotFound,
		}
	}
	if entry.restarts >= request.Spec.MaxRestarts && request.Spec.MaxRestarts > 0 {
		entry.actual = ActualQuarantined
		entry.health = HealthUnhealthy
		observer := s.crashObserver
		extensionID := entry.identity.ExtensionID
		moduleID := entry.identity.ModuleID
		generation := entry.generation
		s.mu.Unlock()
		var obsErr error
		if observer != nil {
			if err := observer.RuntimeCrashed(ctx, string(extensionID), string(moduleID), generation, ErrMaxRestartsExceeded.Error()); err != nil {
				obsErr = fmt.Errorf("runtime-supervisor crash observer for %s/%s: %w", extensionID, moduleID, err)
			}
		}
		return ReconcileResult{
			InstanceID:   instanceID,
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualQuarantined,
			Health:       HealthUnhealthy,
			Error:        errors.Join(ErrMaxRestartsExceeded, obsErr),
		}
	}
	entry.restarts++
	runtime := entry.runtime
	s.mu.Unlock()
	var stopErr error
	if runtime != nil {
		if err := runtime.Stop(ctx, StopReasonCrash); err != nil {
			stopErr = fmt.Errorf("stop runtime before restart %s: %w", instanceID, err)
		}
	}
	if err := runtime.Start(ctx); err != nil {
		s.mu.Lock()
		entry.actual = ActualCrashed
		entry.health = HealthUnhealthy
		entry.consecFails++
		s.evaluateCircuitLocked(entry)
		observer := s.crashObserver
		extensionID := entry.identity.ExtensionID
		moduleID := entry.identity.ModuleID
		generation := entry.generation
		s.mu.Unlock()
		var obsErr error
		if observer != nil {
			if obsCallErr := observer.RuntimeCrashed(ctx, string(extensionID), string(moduleID), generation, err.Error()); obsCallErr != nil {
				obsErr = fmt.Errorf("runtime-supervisor crash observer for %s/%s: %w", extensionID, moduleID, obsCallErr)
			}
		}
		return ReconcileResult{
			InstanceID:   instanceID,
			DefinitionID: request.DefinitionID,
			Desired:      request.Desired,
			Actual:       ActualCrashed,
			Health:       HealthUnhealthy,
			Error:        errors.Join(err, stopErr, obsErr),
		}
	}
	s.mu.Lock()
	entry.actual = ActualReady
	entry.health = HealthHealthy
	entry.consecFails = 0
	entry.circuit = CircuitClosed
	now := time.Now().UTC()
	entry.startedAt = &now
	s.mu.Unlock()
	return ReconcileResult{
		InstanceID:   instanceID,
		DefinitionID: request.DefinitionID,
		Desired:      request.Desired,
		Actual:       ActualReady,
		Health:       HealthHealthy,
		Circuit:      CircuitClosed,
		Action:       "restarted",
		Error:        stopErr,
	}
}

func (s *DefaultSupervisor) Invoke(ctx context.Context, request InvocationRequest) InvocationResult {
	s.mu.Lock()
	entry, ok := s.instances[request.InstanceID]
	if !ok {
		s.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        ErrInstanceNotFound,
		}
	}
	if entry.circuit == CircuitOpen {
		s.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "rejected",
			Error:        ErrCircuitOpen,
		}
	}
	if entry.actual == ActualDraining {
		s.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "rejected",
			Error:        ErrInstanceDraining,
		}
	}
	if entry.generation != request.Generation && request.Generation != 0 {
		gen := entry.generation
		s.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        fmt.Errorf("%w: instance=%d request=%d", ErrGenerationMismatch, gen, request.Generation),
		}
	}
	if entry.actual != ActualReady && entry.actual != ActualDegraded {
		actual := entry.actual
		s.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        fmt.Errorf("runtime_supervisor: instance not ready (state=%s)", actual),
		}
	}
	foreground := request.Foreground
	runtime := entry.runtime
	s.mu.Unlock()
	return s.admitAndRun(ctx, entry, request, foreground, func(callCtx context.Context) InvocationResult {
		return runtime.Invoke(callCtx, request)
	})
}

// admitAndRun 是统一准入链的唯一执行体：有界队列、事件速率、实例并发闸门、
// 执行时限，并在调用后维护 activeCalls/最近活动与熔断账目。Invoke 与
// InvokeExternal 都必须经过这里，直连宿主的外部调用因此无法绕过任一级准入。
func (s *DefaultSupervisor) admitAndRun(
	ctx context.Context,
	entry *instanceEntry,
	request InvocationRequest,
	foreground bool,
	run func(context.Context) InvocationResult,
) InvocationResult {
	if entry == nil || run == nil {
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        ErrInstanceNotFound,
		}
	}
	extensionID := string(entry.identity.ExtensionID)
	gate := entry.gate

	releaseQueue, err := s.acquireQueue(ctx, extensionID, foreground)
	if err != nil {
		status := "rejected"
		if ctx.Err() != nil {
			status = "queued"
		}
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       status,
			Error:        fmt.Errorf("%w: %w", ErrQueueFull, err),
		}
	}
	if err := s.waitForRate(ctx, extensionID); err != nil {
		releaseQueue()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "rejected",
			Error:        err,
		}
	}
	if gate != nil {
		select {
		case gate <- struct{}{}:
		case <-ctx.Done():
			releaseQueue()
			return InvocationResult{
				InvocationID: request.InvocationID,
				Status:       "queued",
				Error:        fmt.Errorf("%w: %w", ErrQueueFull, ctx.Err()),
			}
		}
	}

	s.mu.Lock()
	atomic.AddInt32(&entry.activeCalls, 1)
	s.touchActivityLocked(entry)
	limits := entry.limits
	s.mu.Unlock()

	callCtx, cancel := invocationContext(ctx, request.Deadline, effectiveExecutionLimit(limits, s.admissionConfig()))
	result := run(callCtx)
	cancel()

	s.mu.Lock()
	atomic.AddInt32(&entry.activeCalls, -1)
	if atomic.LoadInt32(&entry.activeCalls) < 0 {
		atomic.StoreInt32(&entry.activeCalls, 0)
	}
	if result.Error != nil {
		entry.consecFails++
		s.evaluateCircuitLocked(entry)
	} else {
		entry.consecFails = 0
		entry.circuit = CircuitClosed
	}
	s.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		default:
		}
	}
	releaseQueue()
	return result
}

// InvokeExternal 让适配器直连运行时宿主的调用（JavaScript/PluginJS 工具主调用）
// 复用 Invoke 的完整准入：队列、速率、闸门、熔断、代际校验与执行时限。
// 匹配不到就绪的受管实例时按 fail-closed 返回失败，调用方不得再自行放行。
func (s *DefaultSupervisor) InvokeExternal(ctx context.Context, request ExternalInvocationRequest, invoke ExternalInvocationFunc) InvocationResult {
	if s == nil {
		return InvocationResult{InvocationID: request.InvocationID, Status: "failed", Error: ErrInstanceNotFound}
	}
	if invoke == nil {
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        fmt.Errorf("runtime_supervisor: external invocation callback is required"),
		}
	}
	entry := s.matchExternalInstance(request.ExtensionID, request.ModuleID, request.DefinitionID, request.Generation)
	if entry == nil {
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error: fmt.Errorf(
				"runtime_supervisor: external call has no supervised instance: extension=%s module=%s definition=%s generation=%d",
				request.ExtensionID, request.ModuleID, request.DefinitionID, request.Generation,
			),
		}
	}

	s.mu.Lock()
	if entry.circuit == CircuitOpen {
		s.mu.Unlock()
		return InvocationResult{InvocationID: request.InvocationID, Status: "rejected", Error: ErrCircuitOpen}
	}
	if entry.actual == ActualDraining {
		s.mu.Unlock()
		return InvocationResult{InvocationID: request.InvocationID, Status: "rejected", Error: ErrInstanceDraining}
	}
	if entry.desired != DesiredRunning || entry.actual != ActualReady {
		actual := entry.actual
		s.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        fmt.Errorf("runtime_supervisor: instance not ready (state=%s)", actual),
		}
	}
	if request.Generation != 0 && entry.generation != request.Generation {
		gen := entry.generation
		s.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        fmt.Errorf("%w: instance=%d request=%d", ErrGenerationMismatch, gen, request.Generation),
		}
	}
	foreground := request.Foreground
	s.mu.Unlock()

	invocationRequest := InvocationRequest{
		InstanceID:   entry.identity.InstanceID,
		InvocationID: request.InvocationID,
		Operation:    string(request.Operation),
		Deadline:     request.Deadline,
		Foreground:   foreground,
	}
	return s.admitAndRun(ctx, entry, invocationRequest, foreground, func(callCtx context.Context) InvocationResult {
		return invoke(callCtx)
	})
}

// matchExternalInstance 按扩展/模块（可选定义与代际）匹配一个就绪受管实例。
// 无匹配或存在多个同类匹配时返回先到的就绪实例，与 TrackExternalCall 既有
// 语义一致；显式给出 definition/generation 时会优先精确命中。
func (s *DefaultSupervisor) matchExternalInstance(extensionID string, moduleID string, definitionID DefinitionID, generation int64) *instanceEntry {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var fallback *instanceEntry
	for _, entry := range s.instances {
		if string(entry.identity.ExtensionID) != extensionID {
			continue
		}
		if moduleID != "" && string(entry.identity.ModuleID) != moduleID {
			continue
		}
		if entry.desired != DesiredRunning || entry.actual != ActualReady {
			continue
		}
		if definitionID != "" && entry.definition == definitionID && (generation == 0 || entry.generation == generation) {
			return entry
		}
		if fallback == nil {
			fallback = entry
		}
	}
	return fallback
}

func (s *DefaultSupervisor) Stop(ctx context.Context, instanceID string, reason StopReason) error {
	return s.stopLocked(ctx, instanceID, reason)
}

// StopAll 停止本监督器持有的全部未终止实例，用于宿主关闭链收口。
// 已处于 stopped/crashed/failed 的实例跳过，保证重复调用不产生二次停止。
func (s *DefaultSupervisor) StopAll(ctx context.Context, reason StopReason) error {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	ids := make([]string, 0, len(s.instances))
	for id, entry := range s.instances {
		if entry.actual == ActualStopped || entry.actual == ActualCrashed || entry.actual == ActualFailed {
			continue
		}
		ids = append(ids, id)
	}
	s.mu.RUnlock()
	sort.Strings(ids)
	var errs []error
	for _, id := range ids {
		if err := s.Stop(ctx, id, reason); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// TrackExternalCall registers an in-flight call made outside Supervisor.Invoke
// (direct JavaScript host invocations) so Drain waits for it and metering stays
// accurate. The returned release must be called when the call finishes.
// 该路径同样经过有界队列、实例并发闸门与事件速率上限；ctx 到期时返回
// ok=false，由调用方自行决定是否继续（不占用准入账目）。
func (s *DefaultSupervisor) TrackExternalCall(ctx context.Context, extensionID string, moduleID string) (func(), bool) {
	if s == nil {
		return nil, false
	}
	matched := s.matchExternalInstance(extensionID, moduleID, "", 0)
	if matched == nil {
		return nil, false
	}
	releaseQueue, err := s.acquireQueue(ctx, extensionID, false)
	if err != nil {
		return nil, false
	}
	if err := s.waitForRate(ctx, extensionID); err != nil {
		releaseQueue()
		return nil, false
	}
	if matched.gate != nil {
		select {
		case matched.gate <- struct{}{}:
		case <-ctx.Done():
			releaseQueue()
			return nil, false
		}
	}
	s.mu.Lock()
	atomic.AddInt32(&matched.activeCalls, 1)
	s.touchActivityLocked(matched)
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			atomic.AddInt32(&matched.activeCalls, -1)
			s.mu.Unlock()
			if matched.gate != nil {
				select {
				case <-matched.gate:
				default:
				}
			}
			releaseQueue()
		})
	}, true
}

func (s *DefaultSupervisor) Drain(ctx context.Context, instanceID string, timeout time.Duration) error {
	s.mu.Lock()
	entry, ok := s.instances[instanceID]
	if !ok {
		s.mu.Unlock()
		return ErrInstanceNotFound
	}
	entry.actual = ActualDraining
	s.mu.Unlock()

	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.mu.RLock()
		active := entry.activeCalls
		s.mu.RUnlock()
		if active <= 0 {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return s.stopLocked(ctx, instanceID, StopReasonDrain)
}

func (s *DefaultSupervisor) stopLocked(ctx context.Context, instanceID string, reason StopReason) error {
	s.mu.Lock()
	entry, ok := s.instances[instanceID]
	if !ok {
		s.mu.Unlock()
		return ErrInstanceNotFound
	}
	runtime := entry.runtime
	extensionID := entry.identity.ExtensionID
	s.mu.Unlock()
	var stopErr error
	if runtime != nil {
		stopErr = runtime.Stop(ctx, reason)
	}
	s.releaseHost(extensionID, instanceID)
	s.mu.Lock()
	now := time.Now().UTC()
	entry.stoppedAt = &now
	entry.desired = DesiredStopped
	if stopErr != nil {
		entry.actual = ActualFailed
		entry.health = HealthUnhealthy
		entry.lastError = stopErr.Error()
	} else {
		entry.actual = ActualStopped
		entry.health = HealthUnknown
	}
	s.mu.Unlock()
	return stopErr
}

func (s *DefaultSupervisor) Restart(ctx context.Context, instanceID string) error {
	s.mu.RLock()
	entry, ok := s.instances[instanceID]
	if !ok {
		s.mu.RUnlock()
		return ErrInstanceNotFound
	}
	spec := entry.spec
	defID := entry.definition
	s.mu.RUnlock()
	result := s.restartInstance(ctx, instanceID, ReconcileRequest{
		DefinitionID: defID,
		Desired:      DesiredRunning,
		Spec:         spec,
	})
	return result.Error
}

func (s *DefaultSupervisor) Snapshot(_ context.Context, defID DefinitionID) StateSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var instances []InstanceSnapshot
	for _, id := range s.byDefinition[defID] {
		entry, ok := s.instances[id]
		if !ok {
			continue
		}
		instances = append(instances, InstanceSnapshot{
			InstanceID: entry.identity.InstanceID,
			Identity:   entry.identity,
			Desired:    entry.desired,
			Actual:     entry.actual,
			Health:     entry.health,
			Circuit:    entry.circuit,
			StartedAt:  entry.startedAt,
			StoppedAt:  entry.stoppedAt,
			Restarts:   entry.restarts,
			Limits:     entry.limits,
		})
	}
	return StateSnapshot{
		DefinitionID: defID,
		Instances:    instances,
		Generation:   s.maxGeneration(defID),
		CapturedAt:   time.Now().UTC(),
	}
}

func (s *DefaultSupervisor) GetInstance(_ context.Context, instanceID string) (InstanceSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.instances[instanceID]
	if !ok {
		return InstanceSnapshot{}, ErrInstanceNotFound
	}
	return InstanceSnapshot{
		InstanceID: entry.identity.InstanceID,
		Identity:   entry.identity,
		Desired:    entry.desired,
		Actual:     entry.actual,
		Health:     entry.health,
		Circuit:    entry.circuit,
		StartedAt:  entry.startedAt,
		StoppedAt:  entry.stoppedAt,
		Restarts:   entry.restarts,
		Limits:     entry.limits,
	}, nil
}

func (s *DefaultSupervisor) SnapshotByExtension(_ context.Context, extensionID string, moduleID string) []RuntimeHealthSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var results []RuntimeHealthSnapshot
	for _, entry := range s.instances {
		if string(entry.identity.ExtensionID) != extensionID {
			continue
		}
		if moduleID != "" && string(entry.identity.ModuleID) != moduleID {
			continue
		}
		results = append(results, RuntimeHealthSnapshot{
			InstanceID:  entry.identity.InstanceID,
			Generation:  entry.generation,
			Health:      entry.health,
			Circuit:     entry.circuit,
			Actual:      entry.actual,
			Quarantined: entry.actual == ActualQuarantined,
			ActiveCalls: atomic.LoadInt32(&entry.activeCalls),
			Limits:      entry.limits,
		})
	}
	return results
}

func (s *DefaultSupervisor) findInstance(defID DefinitionID, strategy InstanceStrategy, generation int64) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.byDefinition[defID]
	if len(ids) == 0 {
		return ""
	}
	switch strategy {
	case StrategySingletonPerModule, StrategySingletonPerExtension, StrategySingletonGlobal:
		for _, id := range ids {
			if entry, ok := s.instances[id]; ok && entry.generation == generation && entry.actual != ActualStopped {
				return id
			}
		}
		for _, id := range ids {
			if entry, ok := s.instances[id]; ok && entry.generation == generation && entry.actual == ActualCrashed {
				return id
			}
		}
	default:
		for _, id := range ids {
			if entry, ok := s.instances[id]; ok && entry.actual != ActualStopped {
				return id
			}
		}
	}
	return ""
}

// touchActivityLocked 记录最近一次真实使用时刻。
func (s *DefaultSupervisor) touchActivityLocked(entry *instanceEntry) {
	if entry == nil {
		return
	}
	now := time.Now().UTC()
	entry.lastActive = &now
}

// Stats 汇总定义数与存活宿主数，用于区分元数据规模与真实激活规模。
func (s *DefaultSupervisor) Stats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stats := Stats{Definitions: len(s.byDefinition), Registered: len(s.instances)}
	for _, entry := range s.instances {
		if entry.actual != ActualStopped {
			stats.Instances++
		}
		if entry.actual == ActualReady || entry.actual == ActualDegraded {
			stats.Ready++
		}
		stats.ActiveCalls += atomic.LoadInt32(&entry.activeCalls)
	}
	return stats
}

func (s *DefaultSupervisor) evaluateCircuitLocked(entry *instanceEntry) {
	cfg := s.circuitConfig
	if entry.consecFails >= cfg.FailureThreshold {
		entry.circuit = CircuitOpen
	}
}

func (s *DefaultSupervisor) maxGeneration(defID DefinitionID) int64 {
	var max int64
	for _, id := range s.byDefinition[defID] {
		entry, ok := s.instances[id]
		if !ok {
			continue
		}
		if entry.generation > max {
			max = entry.generation
		}
	}
	return max
}

func newInstanceID(spec InstanceSpec) string {
	return fmt.Sprintf("rt-%s-%s", spec.DefinitionID, uuid.NewString())
}

func mustFactory(s *DefaultSupervisor, t domain.RuntimeType) RuntimeFactory {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.factories[t]
}

// reserveHost 在创建进程前占用活跃宿主配额。池满时先回收空闲宿主再重试；
// 前台激活额外获得一段有界宽限（foregroundAdmissionGrace），仍不足则拒绝，
// 绝不为新宿主静默挤掉已就绪的宿主。
func (s *DefaultSupervisor) reserveHost(ctx context.Context, extensionID domain.ExtensionID, instanceID string, foreground bool) error {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	governor := s.governor
	idleTimeout := s.admission.IdleTimeout
	s.mu.RUnlock()
	if governor == nil {
		return nil
	}
	deadline := time.Time{}
	if foreground {
		deadline = time.Now().Add(foregroundAdmissionGrace)
	}
	for {
		err := governor.ReserveActive(string(extensionID), instanceID, time.Now().UTC())
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrQuotaExceeded) {
			return err
		}
		s.ReclaimIdleInstances(ctx, time.Now().UTC(), idleTimeout)
		if err = governor.ReserveActive(string(extensionID), instanceID, time.Now().UTC()); err == nil {
			return nil
		} else if !errors.Is(err, ErrQuotaExceeded) {
			return err
		}
		if deadline.IsZero() || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(foregroundAdmissionPollInterval):
		}
	}
}

func (s *DefaultSupervisor) releaseHost(extensionID domain.ExtensionID, instanceID string) {
	if s == nil {
		return
	}
	s.mu.RLock()
	governor := s.governor
	s.mu.RUnlock()
	if governor != nil {
		governor.ReleaseInstance(string(extensionID), instanceID)
	}
}

// callGate 返回实例级并发调用闸门：spec 未声明时回落到准入默认上限。
func (s *DefaultSupervisor) callGate(spec InstanceSpec) chan struct{} {
	s.mu.RLock()
	admission := s.admission
	s.mu.RUnlock()
	limit := spec.Limits.MaxConcurrentCalls
	if limit <= 0 {
		limit = admission.DefaultMaxConcurrentCalls
	}
	if limit <= 0 {
		return nil
	}
	return make(chan struct{}, limit)
}

func (s *DefaultSupervisor) admissionConfig() AdmissionConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.admission
}

func (s *DefaultSupervisor) acquireQueue(ctx context.Context, extensionID string, foreground bool) (func(), error) {
	s.mu.RLock()
	governor := s.governor
	s.mu.RUnlock()
	if governor == nil {
		return func() {}, nil
	}
	return governor.AcquireQueueWait(ctx, extensionID, foreground)
}

func (s *DefaultSupervisor) waitForRate(ctx context.Context, key string) error {
	s.mu.RLock()
	limiter := s.rateLimiter
	s.mu.RUnlock()
	if limiter == nil {
		return nil
	}
	return limiter.Wait(ctx, key)
}

func effectiveExecutionLimit(limits ResourceLimits, admission AdmissionConfig) time.Duration {
	if limits.MaxExecutionTime > 0 {
		return limits.MaxExecutionTime
	}
	return admission.MaxExecutionTime
}

// invocationContext 取请求 Deadline、实例/默认执行时限中最紧的一个作为硬上限。
func invocationContext(ctx context.Context, deadline time.Time, limit time.Duration) (context.Context, context.CancelFunc) {
	noop := context.CancelFunc(func() {})
	if !deadline.IsZero() && deadline.After(time.Now()) {
		remaining := time.Until(deadline)
		if limit <= 0 || remaining < limit {
			limit = remaining
		}
	}
	if limit <= 0 {
		return ctx, noop
	}
	return context.WithTimeout(ctx, limit)
}

var _ Supervisor = (*DefaultSupervisor)(nil)
