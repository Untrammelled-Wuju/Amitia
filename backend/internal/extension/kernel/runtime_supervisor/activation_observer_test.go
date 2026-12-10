package runtime_supervisor

import (
	"context"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

type recordingActivationObserver struct {
	results []ReconcileResult
}

func (o *recordingActivationObserver) RuntimeActivated(_ context.Context, result ReconcileResult) {
	o.results = append(o.results, result)
}

func activationTestRequest(defID string, desired DesiredState, spec InstanceSpec) ReconcileRequest {
	return ReconcileRequest{DefinitionID: DefinitionID(defID), Desired: desired, Spec: spec}
}

// TestActivationObserverOnlyFiresForUsableRunningInstances 证明观察者只在实例
// 处于可用运行态时收到通知；失败、暂停与停止不得触发回填。
func TestActivationObserverOnlyFiresForUsableRunningInstances(t *testing.T) {
	ctx := context.Background()
	s := NewDefaultSupervisor()
	fake := NewFakeRuntime()
	if err := s.RegisterFactory(NewFakeFactory(domain.RuntimeTypeJavaScript, fake)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	observer := &recordingActivationObserver{}
	s.SetActivationObserver(observer)

	spec := makeSpec(domain.RuntimeTypeJavaScript, 1)
	spec.DefinitionID = "rt-def-activation"
	spec.ExtensionID = "com.example/activation"
	spec.ModuleID = "main"

	started := s.Reconcile(ctx, activationTestRequest("rt-def-activation", DesiredRunning, spec))
	if started.Error != nil || started.InstanceID == "" {
		t.Fatalf("start failed: %+v", started)
	}
	if len(observer.results) != 1 {
		t.Fatalf("启动成功应通知一次，实际 %d", len(observer.results))
	}
	first := observer.results[0]
	if first.InstanceID != started.InstanceID || first.Actual != ActualReady || first.Desired != DesiredRunning {
		t.Fatalf("通知内容不符：%+v", first)
	}

	paused := s.Reconcile(ctx, activationTestRequest("rt-def-activation", DesiredPaused, spec))
	if paused.Error != nil {
		t.Fatalf("pause failed: %+v", paused)
	}
	if len(observer.results) != 1 {
		t.Fatalf("暂停不得触发观察者，实际 %d", len(observer.results))
	}

	stopped := s.Reconcile(ctx, activationTestRequest("rt-def-activation", DesiredStopped, spec))
	if stopped.Error != nil {
		t.Fatalf("stop failed: %+v", stopped)
	}
	if len(observer.results) != 1 {
		t.Fatalf("停止不得触发观察者，实际 %d", len(observer.results))
	}

	factory := &FakeFactory{type_: domain.RuntimeTypeJavaScript}
	factory.SetCreateErr(ErrFakeCreate)
	other := NewDefaultSupervisor()
	if err := other.RegisterFactory(factory); err != nil {
		t.Fatalf("RegisterFactory other: %v", err)
	}
	other.SetActivationObserver(observer)
	failed := other.Reconcile(ctx, activationTestRequest("rt-def-activation-fail", DesiredRunning, spec))
	if failed.Error == nil {
		t.Fatalf("create error must propagate: %+v", failed)
	}
	if len(observer.results) != 1 {
		t.Fatalf("启动失败不得触发观察者，实际 %d", len(observer.results))
	}
}
