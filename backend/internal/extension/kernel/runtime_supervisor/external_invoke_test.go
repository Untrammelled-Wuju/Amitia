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

func externalInvokeConfig() AdmissionConfig {
	cfg := DefaultAdmissionConfig()
	cfg.IdleTimeout = time.Hour
	cfg.EventsPerSecond = 1_000_000
	cfg.EventBurst = 2_000_000
	return cfg
}

func externalInvokeSupervisor(t *testing.T, cfg AdmissionConfig, rt *FakeRuntime) *DefaultSupervisor {
	t.Helper()
	s := NewDefaultSupervisor()
	s.SetAdmissionConfig(cfg)
	if err := s.RegisterFactory(NewFakeFactory(domain.RuntimeTypeJavaScript, rt)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	started := s.Reconcile(context.Background(), ReconcileRequest{
		DefinitionID: DefinitionID("mainjs"),
		Desired:      DesiredRunning,
		Spec:         r0804Spec("mainjs", DefinitionID("mainjs")),
	})
	if started.Actual != ActualReady {
		t.Fatalf("activate: %+v", started)
	}
	return s
}

func externalInvokeCall(s *DefaultSupervisor, ctx context.Context, invocationID string, foreground bool, deadline time.Time, run func(context.Context) InvocationResult) InvocationResult {
	request := ExternalInvocationRequest{
		ExtensionID:  "mainjs",
		ModuleID:     "r0804",
		InvocationID: invocationID,
		Operation:    "tool.ping",
		Foreground:   foreground,
	}
	if !deadline.IsZero() {
		request.Deadline = deadline
	}
	if run == nil {
		run = func(callCtx context.Context) InvocationResult {
			return InvocationResult{InvocationID: invocationID, Status: "success", Output: []byte(`{"ok":true}`)}
		}
	}
	return s.InvokeExternal(ctx, request, run)
}

// JS 主调用并入统一准入后必须受实例并发闸门约束：闸门满时按 ctx 期限退出，
// 不再无准入直通宿主。
func TestInvokeExternalUsesUnifiedConcurrencyGate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := externalInvokeConfig()
	cfg.DefaultMaxConcurrentCalls = 1
	rt := NewFakeRuntime()
	s := externalInvokeSupervisor(t, cfg, rt)

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	rt.SetInvokeHook(func(context.Context) error {
		once.Do(func() { close(entered) })
		<-release
		return nil
	})

	callA := make(chan InvocationResult, 1)
	go func() {
		callA <- externalInvokeCall(s, ctx, "ext-fg-a", true, time.Time{}, func(callCtx context.Context) InvocationResult {
			return rt.Invoke(callCtx, InvocationRequest{InvocationID: "ext-fg-a", Operation: "tool.ping"})
		})
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first external call never reached the host")
	}

	waitCtx, waitCancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer waitCancel()
	resultB := externalInvokeCall(s, waitCtx, "ext-bg-b", false, time.Time{}, func(callCtx context.Context) InvocationResult {
		return rt.Invoke(callCtx, InvocationRequest{InvocationID: "ext-bg-b", Operation: "tool.ping"})
	})
	if resultB.Status != "queued" {
		t.Fatalf("blocked background status = %q want queued (%+v)", resultB.Status, resultB)
	}
	if !errors.Is(resultB.Error, ErrQueueFull) || !errors.Is(resultB.Error, context.DeadlineExceeded) {
		t.Fatalf("blocked background error = %v want ErrQueueFull+DeadlineExceeded", resultB.Error)
	}

	close(release)
	if resultA := <-callA; resultA.Status != "success" {
		t.Fatalf("foreground external call: %+v", resultA)
	}
	if got := rt.InvokeCount(); got != 1 {
		t.Fatalf("host invoked %d times, blocked call must not bypass the gate", got)
	}
}

// 前台外部调用占用队列期间，后台外部调用让行；前台仍可立即获得准入。
func TestInvokeExternalForegroundPriorityAndBackgroundYield(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cfg := externalInvokeConfig()
	cfg.MaxQueueDepth = 2
	cfg.MaxQueuePerExtension = 2
	rt := NewFakeRuntime()
	s := externalInvokeSupervisor(t, cfg, rt)

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var inflight int32
	rt.SetInvokeHook(func(context.Context) error {
		if atomic.AddInt32(&inflight, 1) == 1 {
			once.Do(func() { close(entered) })
			<-release
		}
		return nil
	})

	callA := make(chan InvocationResult, 1)
	go func() {
		callA <- externalInvokeCall(s, ctx, "ext-fg-holder", true, time.Time{}, func(callCtx context.Context) InvocationResult {
			return rt.Invoke(callCtx, InvocationRequest{InvocationID: "ext-fg-holder", Operation: "tool.ping"})
		})
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("foreground holder never reached the host")
	}

	bgCtx, bgCancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer bgCancel()
	bgStart := time.Now()
	bgResult := externalInvokeCall(s, bgCtx, "ext-bg-yield", false, time.Time{}, func(callCtx context.Context) InvocationResult {
		return rt.Invoke(callCtx, InvocationRequest{InvocationID: "ext-bg-yield", Operation: "tool.ping"})
	})
	bgElapsed := time.Since(bgStart)
	if !errors.Is(bgResult.Error, ErrBackgroundDeferred) {
		t.Fatalf("background error = %v want ErrBackgroundDeferred chain", bgResult.Error)
	}
	if !errors.Is(bgResult.Error, ErrQueueFull) || !errors.Is(bgResult.Error, context.DeadlineExceeded) {
		t.Fatalf("background error chain incomplete: %v", bgResult.Error)
	}

	fgStart := time.Now()
	fgResult := externalInvokeCall(s, ctx, "ext-fg-now", true, time.Time{}, func(callCtx context.Context) InvocationResult {
		return rt.Invoke(callCtx, InvocationRequest{InvocationID: "ext-fg-now", Operation: "tool.ping"})
	})
	fgElapsed := time.Since(fgStart)
	if fgResult.Status != "success" {
		t.Fatalf("foreground result: %+v", fgResult)
	}
	if fgElapsed >= bgElapsed {
		t.Fatalf("foreground latency %s should beat background yield %s", fgElapsed, bgElapsed)
	}

	close(release)
	if resultA := <-callA; resultA.Status != "success" {
		t.Fatalf("foreground holder: %+v", resultA)
	}
}

// 请求 Deadline 必须传入真实调用：执行时限取请求与实例上限中最紧的一个。
func TestInvokeExternalEnforcesRequestDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	rt := NewFakeRuntime()
	s := externalInvokeSupervisor(t, externalInvokeConfig(), rt)

	deadline := time.Now().Add(40 * time.Millisecond)
	startedAt := time.Now()
	result := externalInvokeCall(s, ctx, "ext-deadline", false, deadline, func(callCtx context.Context) InvocationResult {
		if _, ok := callCtx.Deadline(); !ok {
			return InvocationResult{InvocationID: "ext-deadline", Status: "failed", Error: errors.New("missing call deadline")}
		}
		<-callCtx.Done()
		return InvocationResult{InvocationID: "ext-deadline", Status: "failed", Error: callCtx.Err()}
	})
	elapsed := time.Since(startedAt)
	if result.Status != "failed" || !errors.Is(result.Error, context.DeadlineExceeded) {
		t.Fatalf("result = %+v want failed DeadlineExceeded", result)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("deadline not enforced promptly: %s", elapsed)
	}
}

// 事件速率上限对外部调用同样生效：超速调用被拒绝且计入 ErrRateLimited。
func TestInvokeExternalEnforcesEventRate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cfg := externalInvokeConfig()
	cfg.EventsPerSecond = 5
	cfg.EventBurst = 5
	rt := NewFakeRuntime()
	s := externalInvokeSupervisor(t, cfg, rt)

	success, rejected := 0, 0
	var lastErr error
	for i := 0; i < 12; i++ {
		callCtx, callCancel := context.WithTimeout(ctx, 20*time.Millisecond)
		result := externalInvokeCall(s, callCtx, fmt.Sprintf("ext-rate-%d", i), false, time.Time{}, nil)
		callCancel()
		switch result.Status {
		case "success":
			success++
		case "rejected":
			rejected++
			lastErr = result.Error
		}
	}
	if rejected == 0 {
		t.Fatalf("rate limit never rejected external calls (success=%d)", success)
	}
	if !errors.Is(lastErr, ErrRateLimited) {
		t.Fatalf("last rejection = %v want ErrRateLimited", lastErr)
	}
	if success > 5 {
		t.Fatalf("success = %d exceeds burst 5", success)
	}
}

// 外部调用失败计入熔断：连续失败后熔断打开，后续调用在准入层被拒绝。
func TestInvokeExternalFailureTripsCircuitBreaker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	s := externalInvokeSupervisor(t, externalInvokeConfig(), NewFakeRuntime())
	s.SetCircuitConfig(CircuitConfig{FailureThreshold: 2, RecoveryAfter: time.Hour, HalfOpenAttempts: 1})

	rt := s.instances[s.mustInstanceID(t)].runtime.(*FakeRuntime)
	rt.SetInvokeErr(errors.New("external boom"))

	run := func(id string) InvocationResult {
		return externalInvokeCall(s, ctx, id, false, time.Time{}, func(callCtx context.Context) InvocationResult {
			return rt.Invoke(callCtx, InvocationRequest{InvocationID: id, Operation: "tool.ping"})
		})
	}
	first := run("ext-cb-1")
	second := run("ext-cb-2")
	if first.Status != "failed" || second.Status != "failed" {
		t.Fatalf("failure results = %+v %+v", first, second)
	}
	third := run("ext-cb-3")
	if third.Status != "rejected" || !errors.Is(third.Error, ErrCircuitOpen) {
		t.Fatalf("circuit open result = %+v want rejected ErrCircuitOpen", third)
	}
	if got := rt.InvokeCount(); got != 2 {
		t.Fatalf("host invoked %d times after circuit open, want 2", got)
	}
}

// 匹配不到受管实例时 fail-closed：既不执行回调也不静默放行。
func TestInvokeExternalFailsClosedWithoutSupervisedInstance(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	s := externalInvokeSupervisor(t, externalInvokeConfig(), NewFakeRuntime())

	called := false
	missing := s.InvokeExternal(ctx, ExternalInvocationRequest{
		ExtensionID:  "unsupervised",
		ModuleID:     "nope",
		InvocationID: "ext-missing",
		Operation:    "tool.ping",
	}, func(callCtx context.Context) InvocationResult {
		called = true
		return InvocationResult{InvocationID: "ext-missing", Status: "success"}
	})
	if missing.Status != "failed" || missing.Error == nil {
		t.Fatalf("missing instance result = %+v want failed", missing)
	}
	if called {
		t.Fatal("callback executed without a supervised instance")
	}
}

// 代际不匹配的外部调用被拒绝，防止旧版工具继续打到已换代宿主。
func TestInvokeExternalRejectsGenerationMismatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rt := NewFakeRuntime()
	s := externalInvokeSupervisor(t, externalInvokeConfig(), rt)

	called := false
	result := s.InvokeExternal(ctx, ExternalInvocationRequest{
		ExtensionID:  "mainjs",
		ModuleID:     "r0804",
		InvocationID: "ext-gen",
		Operation:    "tool.ping",
		Generation:   999,
	}, func(callCtx context.Context) InvocationResult {
		called = true
		return InvocationResult{InvocationID: "ext-gen", Status: "success"}
	})
	if result.Status != "failed" || !errors.Is(result.Error, ErrGenerationMismatch) {
		t.Fatalf("generation mismatch result = %+v want ErrGenerationMismatch", result)
	}
	if called {
		t.Fatal("callback executed despite generation mismatch")
	}
	if rt.InvokeCount() != 0 {
		t.Fatalf("host invoked %d times, want 0", rt.InvokeCount())
	}
}

func (s *DefaultSupervisor) mustInstanceID(t *testing.T) string {
	t.Helper()
	s.mu.RLock()
	defer s.mu.RUnlock()
	for id := range s.instances {
		return id
	}
	t.Fatal("no instance registered")
	return ""
}
