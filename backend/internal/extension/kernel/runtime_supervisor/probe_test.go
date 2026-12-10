package runtime_supervisor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func probeTestSpec(gen int64) InstanceSpec {
	spec := makeSpec(domain.RuntimeTypeJavaScript, gen)
	spec.DefinitionID = "rt-def-probe"
	spec.ExtensionID = "com.example/probe"
	spec.ModuleID = "main"
	return spec
}

func addProbeEntry(
	t *testing.T,
	s *DefaultSupervisor,
	instanceID string,
	gen int64,
	runtime ManagedRuntime,
	desired DesiredState,
	actual ActualState,
	health HealthStatus,
	circuit CircuitState,
) {
	t.Helper()
	now := time.Now().UTC()
	entry := &instanceEntry{
		identity: RuntimeIdentity{
			InstanceID:          instanceID,
			RuntimeDefinitionID: "rt-def-probe",
			ExtensionID:         "com.example/probe",
			ModuleID:            "main",
			RuntimeType:         domain.RuntimeTypeJavaScript,
			Generation:          gen,
		},
		runtime:    runtime,
		desired:    desired,
		actual:     actual,
		health:     health,
		circuit:    circuit,
		startedAt:  &now,
		definition: "rt-def-probe",
		generation: gen,
	}
	s.mu.Lock()
	s.instances[instanceID] = entry
	s.byDefinition["rt-def-probe"] = append(s.byDefinition["rt-def-probe"], instanceID)
	s.mu.Unlock()
}

// TestProbeUsesRealHostHealthNotRegistration 证明实例注册记录存在但宿主真实健康
// 为不健康时，探针结论必须为不可用；宿主恢复后必须重新探测才能回到可用。
func TestProbeUsesRealHostHealthNotRegistration(t *testing.T) {
	ctx := context.Background()
	s := NewDefaultSupervisor()
	runtime := NewFakeRuntime()
	if err := s.RegisterFactory(NewFakeFactory(domain.RuntimeTypeJavaScript, runtime)); err != nil {
		t.Fatalf("RegisterFactory: %v", err)
	}
	started := s.Reconcile(ctx, ReconcileRequest{
		DefinitionID: "rt-def-probe",
		Desired:      DesiredRunning,
		Spec:         probeTestSpec(1),
	})
	if started.Error != nil || started.InstanceID == "" {
		t.Fatalf("start failed: %+v", started)
	}

	first := s.Probe(ctx, "rt-def-probe")
	if !first.Healthy || !first.Ready || first.StableGeneration != 1 {
		t.Fatalf("初始真实健康应可用且稳定 generation=1：%+v", first)
	}
	if len(first.Instances) != 1 || first.Instances[0].Stable != true {
		t.Fatalf("唯一实例应被标记为稳定 generation：%+v", first.Instances)
	}

	runtime.SetHealth(HealthReport{Status: HealthUnhealthy, Reason: "host crashed"})
	unhealthy := s.Probe(ctx, "rt-def-probe")
	if unhealthy.Healthy || unhealthy.Ready || unhealthy.StableGeneration != 0 {
		t.Fatalf("宿主不健康时必须不可用且无稳定 generation：%+v", unhealthy)
	}
	if len(unhealthy.Instances) != 1 || unhealthy.Instances[0].Health != HealthUnhealthy {
		t.Fatalf("实例健康必须来自真实探测：%+v", unhealthy.Instances)
	}
	if unhealthy.Instances[0].Reason != "host crashed" {
		t.Fatalf("探测原因必须原样保留：%+v", unhealthy.Instances[0])
	}

	// 宿主自行恢复但尚未重新探测时，监督器不得凭旧记录翻回健康。
	runtime.SetHealth(HealthReport{Status: HealthHealthy})
	snap, err := s.GetInstance(ctx, started.InstanceID)
	if err != nil {
		t.Fatalf("GetInstance: %v", err)
	}
	if snap.Health == HealthHealthy {
		t.Fatalf("未重新探测不得把宿主恢复当成已知健康，实际=%s", snap.Health)
	}

	recovered := s.Probe(ctx, "rt-def-probe")
	if !recovered.Healthy || recovered.StableGeneration != 1 {
		t.Fatalf("重新探测通过后才应恢复：%+v", recovered)
	}
}

// TestProbeSelectsCurrentStableGeneration 证明稳定 generation 只取本次探测中
// 已验证 ready/健康/熔断关闭的最高 generation，未验证的新 generation 不会抢占。
func TestProbeSelectsCurrentStableGeneration(t *testing.T) {
	ctx := context.Background()
	s := NewDefaultSupervisor()

	oldHealthy := NewFakeRuntime()
	midUnknown := NewFakeRuntime()
	midUnknown.SetHealth(HealthReport{Status: HealthUnknown, Reason: "still starting"})
	newHealthy := NewFakeRuntime()

	addProbeEntry(t, s, "inst-gen1", 1, oldHealthy, DesiredRunning, ActualReady, HealthHealthy, CircuitClosed)
	addProbeEntry(t, s, "inst-gen2", 2, midUnknown, DesiredRunning, ActualReady, HealthUnknown, CircuitClosed)
	addProbeEntry(t, s, "inst-gen3", 3, newHealthy, DesiredRunning, ActualReady, HealthHealthy, CircuitClosed)

	result := s.Probe(ctx, "rt-def-probe")
	if result.StableGeneration != 3 || !result.Healthy {
		t.Fatalf("应选择已验证的最高 generation=3：%+v", result)
	}
	stableByGen := map[int64]bool{}
	for _, instance := range result.Instances {
		stableByGen[instance.Generation] = instance.Stable
	}
	if stableByGen[3] != true || stableByGen[1] != false || stableByGen[2] != false {
		t.Fatalf("只有当前稳定 generation 应标记 Stable：%+v", stableByGen)
	}

	newHealthy.SetHealth(HealthReport{Status: HealthUnhealthy, Reason: "new generation crashed"})
	fallback := s.Probe(ctx, "rt-def-probe")
	if fallback.StableGeneration != 1 || !fallback.Healthy {
		t.Fatalf("新 generation 失效后应回落到上一个已验证 generation=1：%+v", fallback)
	}
}

// TestProbeCircuitOpenAndRecovery 证明熔断打开时即使旧注册记录仍在也不可用；
// 只有真实健康探测再次通过才关闭熔断并恢复。
func TestProbeCircuitOpenAndRecovery(t *testing.T) {
	ctx := context.Background()
	s := NewDefaultSupervisor()
	s.SetCircuitConfig(CircuitConfig{FailureThreshold: 1, RecoveryAfter: time.Millisecond, HalfOpenAttempts: 1})

	runtime := NewFakeRuntime()
	runtime.SetHealth(HealthReport{Status: HealthUnhealthy, Reason: "invoke failed"})
	addProbeEntry(t, s, "inst-gen1", 1, runtime, DesiredRunning, ActualReady, HealthHealthy, CircuitClosed)

	opened := s.Probe(ctx, "rt-def-probe")
	if opened.CircuitOpen != true || opened.Healthy || opened.StableGeneration != 0 {
		t.Fatalf("连续失败必须打开熔断并拒绝：%+v", opened)
	}
	if len(opened.Instances) != 1 || opened.Instances[0].Circuit != CircuitOpen {
		t.Fatalf("实例熔断状态必须落实：%+v", opened.Instances)
	}

	runtime.SetHealth(HealthReport{Status: HealthHealthy})
	recovered := s.Probe(ctx, "rt-def-probe")
	if recovered.Healthy != true || recovered.StableGeneration != 1 || recovered.CircuitOpen {
		t.Fatalf("健康探测通过后才允许解除熔断：%+v", recovered)
	}
}

type recordingProbeObserver struct {
	results []ProbeResult
	err     error
}

func (o *recordingProbeObserver) RuntimeProbed(_ context.Context, result ProbeResult) error {
	o.results = append(o.results, result)
	return o.err
}

// TestProbeObserverReceivesIncrementalResults 证明每次真实探测都会把带扩展/
// 模块坐标的结果交给观察者，供能力注册表做增量同步。
func TestProbeObserverReceivesIncrementalResults(t *testing.T) {
	ctx := context.Background()
	s := NewDefaultSupervisor()
	observer := &recordingProbeObserver{}
	s.SetHealthObserver(observer)

	runtime := NewFakeRuntime()
	addProbeEntry(t, s, "inst-gen1", 1, runtime, DesiredRunning, ActualReady, HealthHealthy, CircuitClosed)
	s.Probe(ctx, "rt-def-probe")
	runtime.SetHealth(HealthReport{Status: HealthUnhealthy, Reason: "down"})
	s.Probe(ctx, "rt-def-probe")

	if len(observer.results) != 2 {
		t.Fatalf("观察者应收到两次探测结果，实际=%d", len(observer.results))
	}
	first := observer.results[0]
	if len(first.Instances) != 1 || first.Instances[0].ExtensionID != "com.example/probe" || first.Instances[0].ModuleID != "main" {
		t.Fatalf("探测结果必须携带增量同步所需的扩展/模块坐标：%+v", first.Instances)
	}
	if observer.results[1].Instances[0].Health != HealthUnhealthy {
		t.Fatalf("第二次探测应同步不健康：%+v", observer.results[1])
	}
}

// TestProbeObserverErrorIsPreserved 证明增量同步失败不会被吞掉，原始错误保留在
// ProbeResult.SyncError 中。
func TestProbeObserverErrorIsPreserved(t *testing.T) {
	ctx := context.Background()
	s := NewDefaultSupervisor()
	sentinel := errors.New("registry sync failed")
	s.SetHealthObserver(&recordingProbeObserver{err: sentinel})
	runtime := NewFakeRuntime()
	addProbeEntry(t, s, "inst-gen1", 1, runtime, DesiredRunning, ActualReady, HealthHealthy, CircuitClosed)

	result := s.Probe(ctx, "rt-def-probe")
	if result.SyncError == nil {
		t.Fatal("观察者错误必须保留")
	}
	if !errors.Is(result.SyncError, sentinel) {
		t.Fatalf("SyncError 必须包裹原始 cause：%v", result.SyncError)
	}
}
