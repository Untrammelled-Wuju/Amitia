package runtime_supervisor

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func r0804Spec(extensionID domain.ExtensionID, definition DefinitionID) InstanceSpec {
	return InstanceSpec{
		DefinitionID: definition,
		ExtensionID:  extensionID,
		ModuleID:     "r0804",
		RuntimeType:  domain.RuntimeTypeJavaScript,
		Generation:   1,
		EntryPoint:   "index.js",
	}
}

func r0804Config() AdmissionConfig {
	cfg := DefaultAdmissionConfig()
	cfg.IdleTimeout = time.Hour
	cfg.EventsPerSecond = 1_000_000
	cfg.EventBurst = 2_000_000
	return cfg
}

func r0804Invoke(ctx context.Context, s *DefaultSupervisor, instanceID, invocationID string, foreground bool) InvocationResult {
	return s.Invoke(ctx, InvocationRequest{
		InstanceID:   instanceID,
		TraceID:      "trace-r0804",
		InvocationID: invocationID,
		Operation:    "ping",
		Input:        []byte(`{}`),
		Foreground:   foreground,
	})
}

// 活跃宿主池必须受全局与单扩展上限约束：超限拒绝而非无限spawn，且被拒绝的
// 噪声扩展不影响其他扩展的宿主继续服务（隔离）。
func TestR0804HostAdmissionBoundedAndIsolated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := r0804Config()
	cfg.MaxActiveInstances = 3
	cfg.MaxInstancesPerExtension = 2
	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(cfg)

	rts := []*FakeRuntime{NewFakeRuntime(), NewFakeRuntime(), NewFakeRuntime(), NewFakeRuntime()}
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, nil)
	factory.SetSequence(rts...)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}

	start := func(extensionID domain.ExtensionID, definition DefinitionID) ReconcileResult {
		return s.Reconcile(ctx, ReconcileRequest{
			DefinitionID: definition,
			Desired:      DesiredRunning,
			Spec:         r0804Spec(extensionID, definition),
		})
	}
	extA := domain.ExtensionID("noise")
	extB := domain.ExtensionID("stable")

	a1 := start(extA, DefinitionID("a-1"))
	if a1.Actual != ActualReady {
		t.Fatalf("activate a-1: %+v", a1)
	}
	a2 := start(extA, DefinitionID("a-2"))
	if a2.Actual != ActualReady {
		t.Fatalf("activate a-2: %+v", a2)
	}
	b1 := start(extB, DefinitionID("b-1"))
	if b1.Actual != ActualReady {
		t.Fatalf("activate b-1: %+v", b1)
	}
	overPerExt := start(extA, DefinitionID("a-3"))
	if overPerExt.Actual != ActualFailed || !errors.Is(overPerExt.Error, ErrResourceQuota) {
		t.Fatalf("per-extension cap: got %+v want ErrResourceQuota", overPerExt)
	}
	overGlobal := start(extB, DefinitionID("b-2"))
	if overGlobal.Actual != ActualFailed || !errors.Is(overGlobal.Error, ErrResourceQuota) {
		t.Fatalf("global cap: got %+v want ErrResourceQuota", overGlobal)
	}

	result := r0804Invoke(ctx, s, b1.InstanceID, "stable-call", false)
	if result.Status != "success" {
		t.Fatalf("stable extension degraded by noisy neighbour: %+v", result)
	}

	if err := s.Stop(ctx, a1.InstanceID, StopReasonResource); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if got := start(extA, DefinitionID("a-3")); got.Actual != ActualReady {
		t.Fatalf("admission after release: %+v", got)
	}
}

// 前台调用优先：后台调用在前台占用期间让行（排队至 ctx 到期），前台调用仍可
// 立即获得准入，保证交互路径延迟有界。
func TestR0804ForegroundPriorityAndBackgroundYield(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cfg := r0804Config()
	cfg.MaxQueueDepth = 2
	cfg.MaxQueuePerExtension = 2
	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(cfg)

	rt := NewFakeRuntime()
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, rt)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	started := s.Reconcile(ctx, ReconcileRequest{
		DefinitionID: DefinitionID("fg"),
		Desired:      DesiredRunning,
		Spec:         r0804Spec("fg", DefinitionID("fg")),
	})
	if started.Actual != ActualReady {
		t.Fatalf("activate: %+v", started)
	}

	// 模拟一个前台调用正在占用队列（Invoke 的准入路径即 TryAcquireQueue）。
	releaseForegroundSlot, err := s.governor.TryAcquireQueue("fg", true)
	if err != nil {
		t.Fatalf("foreground slot: %v", err)
	}

	bgCtx, bgCancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer bgCancel()
	bgStart := time.Now()
	bgResult := r0804Invoke(bgCtx, s, started.InstanceID, "bg-yield", false)
	bgElapsed := time.Since(bgStart)
	if bgResult.Status != "queued" {
		t.Fatalf("background status = %q want queued (%+v)", bgResult.Status, bgResult)
	}
	if !errors.Is(bgResult.Error, ErrQueueFull) || !errors.Is(bgResult.Error, context.DeadlineExceeded) {
		t.Fatalf("background error = %v want ErrQueueFull+DeadlineExceeded", bgResult.Error)
	}

	fgStart := time.Now()
	fgResult := r0804Invoke(ctx, s, started.InstanceID, "fg-now", true)
	fgElapsed := time.Since(fgStart)
	if fgResult.Status != "success" {
		t.Fatalf("foreground result: %+v", fgResult)
	}
	if fgElapsed >= bgElapsed {
		t.Fatalf("foreground latency %s should beat background wait %s", fgElapsed, bgElapsed)
	}
	releaseForegroundSlot()
}

// 实例级并发上限必须是硬闸门：超出的调用排队而非并行，观测到的并发不超过
// 声明值。
func TestR0804ConcurrencyGateQueuesNotParallel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(r0804Config())
	rt := NewFakeRuntime()
	var inflight int32
	var maxInflight int32
	rt.SetInvokeHook(func(_ context.Context) error {
		current := atomic.AddInt32(&inflight, 1)
		for {
			previous := atomic.LoadInt32(&maxInflight)
			if current <= previous || atomic.CompareAndSwapInt32(&maxInflight, previous, current) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		atomic.AddInt32(&inflight, -1)
		return nil
	})
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, rt)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	spec := r0804Spec("gate", DefinitionID("gate"))
	spec.Limits.MaxConcurrentCalls = 2
	started := s.Reconcile(ctx, ReconcileRequest{DefinitionID: spec.DefinitionID, Desired: DesiredRunning, Spec: spec})
	if started.Actual != ActualReady {
		t.Fatalf("activate: %+v", started)
	}

	var wg sync.WaitGroup
	results := make([]InvocationResult, 8)
	for i := range results {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			results[index] = r0804Invoke(ctx, s, started.InstanceID, fmt.Sprintf("call-%d", index), false)
		}(i)
	}
	wg.Wait()

	for i, result := range results {
		if result.Status != "success" {
			t.Fatalf("call %d: %+v", i, result)
		}
	}
	if got := atomic.LoadInt32(&maxInflight); got > 2 {
		t.Fatalf("observed concurrency %d exceeds limit 2", got)
	}
	if rt.InvokeCount() != 8 {
		t.Fatalf("invoke count = %d want 8", rt.InvokeCount())
	}
}

// 执行时限是真实硬上限：超时后调用被取消，宿主进程树随之终止。
func TestR0804ExecutionTimeLimitEnforced(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(r0804Config())
	rt := NewFakeRuntime()
	rt.SetInvokeHook(func(hookCtx context.Context) error {
		<-hookCtx.Done()
		return hookCtx.Err()
	})
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, rt)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	spec := r0804Spec("slow", DefinitionID("slow"))
	spec.Limits.MaxExecutionTime = 50 * time.Millisecond
	started := s.Reconcile(ctx, ReconcileRequest{DefinitionID: spec.DefinitionID, Desired: DesiredRunning, Spec: spec})
	if started.Actual != ActualReady {
		t.Fatalf("activate: %+v", started)
	}

	startedAt := time.Now()
	result := r0804Invoke(ctx, s, started.InstanceID, "slow-call", false)
	elapsed := time.Since(startedAt)
	if result.Status != "failed" {
		t.Fatalf("status = %q want failed (%+v)", result.Status, result)
	}
	if !errors.Is(result.Error, context.DeadlineExceeded) {
		t.Fatalf("error = %v want DeadlineExceeded", result.Error)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("execution limit not enforced: elapsed %s", elapsed)
	}
}

// 事件速率上限按扩展强制：超过速率的调用在短期限内被拒绝（ErrRateLimited）。
func TestR0804EventRateRejection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cfg := r0804Config()
	cfg.EventsPerSecond = 20
	cfg.EventBurst = 20
	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(cfg)
	rt := NewFakeRuntime()
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, rt)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	started := s.Reconcile(ctx, ReconcileRequest{DefinitionID: DefinitionID("rate"), Desired: DesiredRunning, Spec: r0804Spec("rate", DefinitionID("rate"))})
	if started.Actual != ActualReady {
		t.Fatalf("activate: %+v", started)
	}

	rejected := 0
	var lastErr error
	for i := 0; i < 40; i++ {
		callCtx, callCancel := context.WithTimeout(ctx, 20*time.Millisecond)
		result := r0804Invoke(callCtx, s, started.InstanceID, fmt.Sprintf("rate-%d", i), false)
		callCancel()
		if result.Status == "rejected" {
			rejected++
			lastErr = result.Error
		}
	}
	if rejected == 0 {
		t.Fatalf("rate limit never rejected any call")
	}
	if !errors.Is(lastErr, ErrRateLimited) {
		t.Fatalf("last rejection error = %v want ErrRateLimited", lastErr)
	}
	rate, burst := s.rateLimiter.config()
	if rate != 20 || burst != 20 {
		t.Fatalf("limiter config = %v/%v want 20/20", rate, burst)
	}
}

// 主 JS 调用路径同样经过并发闸门与速率上限：闸门满时按 ctx 期限退出而不
// 静默并发放行。
func TestR0804ExternalCallGateRespected(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := r0804Config()
	cfg.DefaultMaxConcurrentCalls = 1
	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(cfg)
	rt := NewFakeRuntime()
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, rt)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	spec := r0804Spec("external", DefinitionID("external"))
	started := s.Reconcile(ctx, ReconcileRequest{DefinitionID: spec.DefinitionID, Desired: DesiredRunning, Spec: spec})
	if started.Actual != ActualReady {
		t.Fatalf("activate: %+v", started)
	}

	release, ok := s.TrackExternalCall(ctx, "external", "")
	if !ok {
		t.Fatalf("first external call not tracked")
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer waitCancel()
	if _, ok := s.TrackExternalCall(waitCtx, "external", ""); ok {
		t.Fatalf("second external call bypassed the concurrency gate")
	}
	release()
	releaseAgain, ok := s.TrackExternalCall(ctx, "external", "")
	if !ok {
		t.Fatalf("external call after release not tracked")
	}
	releaseAgain()

	stats := s.Stats()
	if stats.ActiveCalls != 0 {
		t.Fatalf("active calls = %d want 0", stats.ActiveCalls)
	}
}

// 前台激活在池满时获得有界宽限：等待空闲释放后成功，而不是立刻失败或无限阻塞。
func TestR0804ForegroundActivationGrace(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cfg := r0804Config()
	cfg.MaxActiveInstances = 1
	cfg.IdleTimeout = time.Hour
	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(cfg)

	background := NewFakeRuntime()
	foreground := NewFakeRuntime()
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, nil)
	factory.SetSequence(background, foreground)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	first := s.Reconcile(ctx, ReconcileRequest{DefinitionID: DefinitionID("bg"), Desired: DesiredRunning, Spec: r0804Spec("pooled", DefinitionID("bg"))})
	if first.Actual != ActualReady {
		t.Fatalf("first activation: %+v", first)
	}

	type result struct {
		reconcile ReconcileResult
		elapsed   time.Duration
	}
	done := make(chan result, 1)
	go func() {
		startedAt := time.Now()
		reconciled := s.Reconcile(ctx, ReconcileRequest{
			DefinitionID: DefinitionID("fg"),
			Desired:      DesiredRunning,
			Spec:         r0804Spec("pooled", DefinitionID("fg")),
			Foreground:   true,
		})
		done <- result{reconcile: reconciled, elapsed: time.Since(startedAt)}
	}()

	time.Sleep(150 * time.Millisecond)
	if err := s.Stop(ctx, first.InstanceID, StopReasonResource); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	select {
	case got := <-done:
		if got.reconcile.Actual != ActualReady {
			t.Fatalf("foreground activation: %+v", got.reconcile)
		}
		if got.elapsed >= foregroundAdmissionGrace {
			t.Fatalf("foreground activation waited %s, expected earlier admission", got.elapsed)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("foreground activation did not complete after capacity release")
	}
}

// 单个插件崩溃不得占用 Core 崩溃域：崩溃实例立即释放配额，Core 与其他
// 宿主继续服务，实际活跃宿主数保持准确。
func TestR0804PluginCrashDoesNotLeakHostQuota(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := r0804Config()
	cfg.MaxActiveInstances = 4
	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(cfg)

	crashed := NewFakeRuntime()
	crashed.SetStartErr(errors.New("plugin host crash injected"))
	healthy := NewFakeRuntime()
	factory := NewFakeFactory(domain.RuntimeTypeJavaScript, nil)
	factory.SetSequence(crashed, healthy)
	if err := s.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}

	failed := s.Reconcile(ctx, ReconcileRequest{DefinitionID: DefinitionID("crash"), Desired: DesiredRunning, Spec: r0804Spec("crash", DefinitionID("crash"))})
	if failed.Actual != ActualFailed {
		t.Fatalf("crashing activation should fail: %+v", failed)
	}
	ok := s.Reconcile(ctx, ReconcileRequest{DefinitionID: DefinitionID("healthy"), Desired: DesiredRunning, Spec: r0804Spec("healthy", DefinitionID("healthy"))})
	if ok.Actual != ActualReady {
		t.Fatalf("healthy activation: %+v", ok)
	}
	if got := s.Stats().Instances; got != 1 {
		t.Fatalf("active hosts = %d want 1 (crashed host must release quota)", got)
	}
	result := r0804Invoke(ctx, s, ok.InstanceID, "after-crash", false)
	if result.Status != "success" {
		t.Fatalf("core service after plugin crash: %+v", result)
	}
}
