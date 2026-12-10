package runtime_supervisor

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

type FakeRuntime struct {
	mu          sync.Mutex
	started     bool
	startErr    error
	stopErr     error
	invokeErr   error
	health      HealthReport
	calls       []InvocationRequest
	results     map[string][]byte
	stopCount   int
	startCount  int
	invokeCount int
	// invokeHook 在每次 Invoke 内执行，供故障注入测试观察并发与阻塞；
	// 钩子内不要回调本 FakeRuntime 的方法（避免与内部锁互等）。
	invokeHook func(context.Context) error
}

func NewFakeRuntime() *FakeRuntime {
	return &FakeRuntime{
		health:  HealthReport{Status: HealthHealthy},
		results: make(map[string][]byte),
	}
}

func (f *FakeRuntime) Start(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCount++
	if f.startErr != nil {
		return f.startErr
	}
	f.started = true
	return nil
}

func (f *FakeRuntime) Invoke(ctx context.Context, request InvocationRequest) InvocationResult {
	f.mu.Lock()
	f.invokeCount++
	f.calls = append(f.calls, request)
	hook := f.invokeHook
	if f.invokeErr != nil {
		f.mu.Unlock()
		return InvocationResult{
			InvocationID: request.InvocationID,
			Status:       "failed",
			Error:        f.invokeErr,
			Duration:     time.Millisecond,
		}
	}
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx); err != nil {
			return InvocationResult{
				InvocationID: request.InvocationID,
				Status:       "failed",
				Error:        err,
				Duration:     time.Millisecond,
			}
		}
	}
	f.mu.Lock()
	out, ok := f.results[request.Operation]
	f.mu.Unlock()
	if !ok {
		out = []byte(`{"ok":true}`)
	}
	return InvocationResult{
		InvocationID: request.InvocationID,
		Status:       "success",
		Output:       out,
		Duration:     time.Millisecond,
	}
}

func (f *FakeRuntime) Health(_ context.Context) HealthReport {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.health.Status == "" {
		f.health.Status = HealthHealthy
	}
	return f.health
}

func (f *FakeRuntime) Stop(_ context.Context, _ StopReason) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCount++
	f.started = false
	return f.stopErr
}

func (f *FakeRuntime) SetStartErr(err error)    { f.startErr = err }
func (f *FakeRuntime) SetStopErr(err error)     { f.stopErr = err }
func (f *FakeRuntime) SetInvokeErr(err error)   { f.invokeErr = err }
func (f *FakeRuntime) SetHealth(h HealthReport) { f.health = h }
func (f *FakeRuntime) SetInvokeHook(fn func(context.Context) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invokeHook = fn
}

func (f *FakeRuntime) StartCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.startCount
}

func (f *FakeRuntime) StopCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopCount
}

func (f *FakeRuntime) InvokeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.invokeCount
}

func (f *FakeRuntime) IsStarted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started
}

type FakeFactory struct {
	mu          sync.Mutex
	runtime     *FakeRuntime
	createErr   error
	validateErr error
	type_       domain.RuntimeType
	created     int
	seq         []*FakeRuntime
}

func NewFakeFactory(t domain.RuntimeType, runtime *FakeRuntime) *FakeFactory {
	return &FakeFactory{type_: t, runtime: runtime}
}

// SetSequence 让每次 Create 返回序列中的不同 FakeRuntime，用于多宿主场景。
func (f *FakeFactory) SetSequence(runtimes ...*FakeRuntime) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq = append([](*FakeRuntime)(nil), runtimes...)
}

func (f *FakeFactory) Type() domain.RuntimeType { return f.type_ }

func (f *FakeFactory) Validate(_ InstanceSpec) error {
	return f.validateErr
}

func (f *FakeFactory) Create(_ context.Context, _ InstanceSpec) (ManagedRuntime, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created++
	if f.createErr != nil {
		return nil, f.createErr
	}
	if len(f.seq) > 0 {
		rt := f.seq[0]
		f.seq = f.seq[1:]
		return rt, nil
	}
	return f.runtime, nil
}

func (f *FakeFactory) SetCreateErr(err error)   { f.createErr = err }
func (f *FakeFactory) SetValidateErr(err error) { f.validateErr = err }

var (
	ErrFakeStart  = errors.New("fake start error")
	ErrFakeStop   = errors.New("fake stop error")
	ErrFakeInvoke = errors.New("fake invoke error")
	ErrFakeCreate = errors.New("fake create error")
)
