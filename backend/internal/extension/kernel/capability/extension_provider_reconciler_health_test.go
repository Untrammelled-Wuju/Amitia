package capability

import (
	"errors"
	"testing"
)

func healthReconcilerFixture() (*ProviderRegistry, *ExtensionProviderReconciler, ProviderID, ProviderInstanceID, ProviderID, ProviderInstanceID) {
	registry := NewProviderRegistry()
	providerA := CapabilityProviderDefinition{
		ID:           "provider_a",
		CapabilityID: "svc.a",
		Kind:         ProviderKindExtension,
		Placement:    ProviderPlacementCore,
		ExtensionID:  "com.example/a",
		ModuleID:     "main",
		Runtime:      RuntimeBinding{RuntimeType: RuntimeTypeJavaScript},
	}
	providerB := CapabilityProviderDefinition{
		ID:           "provider_b",
		CapabilityID: "svc.b",
		Kind:         ProviderKindExtension,
		Placement:    ProviderPlacementCore,
		ExtensionID:  "com.example/b",
		ModuleID:     "main",
		Runtime:      RuntimeBinding{RuntimeType: RuntimeTypeJavaScript},
	}
	if err := registry.RegisterDefinition(providerA); err != nil {
		panic(err)
	}
	if err := registry.RegisterDefinition(providerB); err != nil {
		panic(err)
	}
	instanceA := CapabilityProviderInstance{
		ID:           "instance_a",
		ProviderID:   providerA.ID,
		CapabilityID: providerA.CapabilityID,
		Placement:    providerA.Placement,
		Health:       HealthReady,
		Availability: ProviderAvailabilityAvailable,
		ExtensionID:  providerA.ExtensionID,
		ModuleID:     providerA.ModuleID,
	}
	instanceB := CapabilityProviderInstance{
		ID:           "instance_b",
		ProviderID:   providerB.ID,
		CapabilityID: providerB.CapabilityID,
		Placement:    providerB.Placement,
		Health:       HealthReady,
		Availability: ProviderAvailabilityAvailable,
		ExtensionID:  providerB.ExtensionID,
		ModuleID:     providerB.ModuleID,
	}
	if err := registry.RegisterInstance(instanceA); err != nil {
		panic(err)
	}
	if err := registry.RegisterInstance(instanceB); err != nil {
		panic(err)
	}
	return registry, NewExtensionProviderReconciler(nil, registry), providerA.ID, instanceA.ID, providerB.ID, instanceB.ID
}

// TestReconcileRuntimeHealthUpdatesOnlyTargetProvider 证明真实健康探测结果只
// 增量更新目标扩展/模块的实例，其他 provider 的健康与可用性不受影响，且不重建
// 定义。
func TestReconcileRuntimeHealthUpdatesOnlyTargetProvider(t *testing.T) {
	registry, reconciler, providerA, instanceA, providerB, instanceB := healthReconcilerFixture()

	if err := reconciler.ReconcileRuntimeHealth("com.example/a", "main", HealthUnhealthy); err != nil {
		t.Fatalf("ReconcileRuntimeHealth: %v", err)
	}
	updated, ok := registry.GetInstanceByID(instanceA)
	if !ok {
		t.Fatal("目标实例被删除")
	}
	if updated.Health != HealthUnhealthy || updated.Availability != ProviderAvailabilityUnavailable {
		t.Fatalf("目标实例应增量置为不健康/不可用：%+v", updated)
	}
	other, ok := registry.GetInstanceByID(instanceB)
	if !ok {
		t.Fatal("其他 provider 实例被删除")
	}
	if other.Health != HealthReady || other.Availability != ProviderAvailabilityAvailable {
		t.Fatalf("其他 provider 不得受影响：%+v", other)
	}
	if !registry.HasByID(providerA) || !registry.HasByID(providerB) {
		t.Fatal("增量健康更新不得重建或删除 provider 定义")
	}

	if err := reconciler.ReconcileRuntimeHealth("com.example/a", "main", HealthDegraded); err != nil {
		t.Fatalf("恢复健康: %v", err)
	}
	recovered, _ := registry.GetInstanceByID(instanceA)
	if recovered.Health != HealthDegraded || recovered.Availability != ProviderAvailabilityAvailable {
		t.Fatalf("重新探测恢复后应回到 degraded/available：%+v", recovered)
	}
}

// TestReconcileRuntimeHealthPropagatesError 证明底层存储失败原样透传（%w），
// 不吞异常、不伪造成功。
func TestReconcileRuntimeHealthPropagatesError(t *testing.T) {
	_, reconciler, _, _, _, _ := healthReconcilerFixture()
	err := reconciler.ReconcileRuntimeHealth("com.example/a", "main", HealthStatus("bogus-status"))
	if err == nil {
		t.Fatal("非法健康状态必须透传底层错误")
	}
	if !errors.Is(err, ErrProviderInstanceInvalid) {
		t.Fatalf("错误必须包裹原始 cause：%v", err)
	}
}
