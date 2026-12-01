package coordination_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

func surfaceRegistryAt(now *time.Time) *coordination.SurfaceRegistry {
	registry := coordination.NewSurfaceRegistry()
	registry.Now = func() time.Time { return *now }
	return registry
}

func seedSurface(t *testing.T, registry *coordination.SurfaceRegistry, kind coordination.SurfaceKind, deviceID, instanceID string, expiresAt time.Time) coordination.SurfaceTarget {
	t.Helper()
	target, err := registry.Register(coordination.SurfaceTarget{
		DeviceID:   deviceID,
		Surface:    kind,
		InstanceID: instanceID,
		Revision:   1,
		ExpiresAt:  expiresAt,
	})
	if err != nil {
		t.Fatalf("注册 %s/%s/%s 失败：%v", deviceID, kind, instanceID, err)
	}
	return target
}

func TestSurfaceElectronAndWebAreDistinct(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	electron := seedSurface(t, registry, coordination.SurfaceElectron, "device-1", "proc-1", time.Time{})
	web := seedSurface(t, registry, coordination.SurfaceWeb, "device-1", "tab-9", time.Time{})

	if electron.Address() == web.Address() {
		t.Fatalf("electron 与 web 不能共用投递地址：%s", electron.Address())
	}
	if electron.DeviceID != web.DeviceID {
		t.Fatalf("两台 surface 必须归属同一台设备：%s %s", electron.DeviceID, web.DeviceID)
	}
	listed, err := registry.List("device-1")
	if err != nil {
		t.Fatalf("列出设备 surface 失败：%v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("同一设备应有两个 surface，实际 %d", len(listed))
	}
	resolvedElectron, err := registry.Resolve(coordination.TargetSelector{DeviceID: "device-1", Surface: coordination.SurfaceElectron})
	if err != nil {
		t.Fatalf("解析 electron 失败：%v", err)
	}
	if resolvedElectron.InstanceID != "proc-1" {
		t.Fatalf("electron 实例错误：%s", resolvedElectron.InstanceID)
	}
	resolvedWeb, err := registry.Resolve(coordination.TargetSelector{DeviceID: "device-1", Surface: coordination.SurfaceWeb})
	if err != nil {
		t.Fatalf("解析 web 失败：%v", err)
	}
	if resolvedWeb.InstanceID != "tab-9" {
		t.Fatalf("web 实例错误：%s", resolvedWeb.InstanceID)
	}
}

func TestSurfaceDeviceOnlySelectorIsAmbiguous(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	seedSurface(t, registry, coordination.SurfaceElectron, "device-1", "proc-1", time.Time{})
	seedSurface(t, registry, coordination.SurfaceWeb, "device-1", "tab-9", time.Time{})

	target, err := registry.Resolve(coordination.TargetSelector{DeviceID: "device-1"})
	if !errors.Is(err, coordination.ErrSurfaceAmbiguous) {
		t.Fatalf("只给 deviceId 必须歧义报错，实际 err=%v target=%v", err, target)
	}
	if target.DeviceID != "" || target.Surface != "" {
		t.Fatalf("歧义时不得任选一个目标：%+v", target)
	}
	if !strings.Contains(err.Error(), "2") {
		t.Fatalf("歧义错误必须点名候选数量：%v", err)
	}
	_, err = registry.PlanSingle(coordination.TargetSelector{DeviceID: "device-1"})
	if !errors.Is(err, coordination.ErrSurfaceAmbiguous) {
		t.Fatalf("单目标计划也必须在歧义时拒绝：%v", err)
	}
	_, err = registry.PlanBatch([]coordination.TargetSelector{{DeviceID: "device-1"}})
	if !errors.Is(err, coordination.ErrSurfaceAmbiguous) {
		t.Fatalf("批量计划也必须在歧义时拒绝：%v", err)
	}
}

func TestSurfaceDeviceOnlySingleSurfaceResolves(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	seedSurface(t, registry, coordination.SurfaceWeb, "device-2", "tab-1", time.Time{})

	target, err := registry.Resolve(coordination.TargetSelector{DeviceID: "device-2"})
	if err != nil {
		t.Fatalf("单一 surface 设备应可解析：%v", err)
	}
	if target.Surface != coordination.SurfaceWeb || target.InstanceID != "tab-1" {
		t.Fatalf("解析结果错误：%+v", target)
	}
}

func TestSurfaceResolveReturnsSingleAddress(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	electron := seedSurface(t, registry, coordination.SurfaceElectron, "device-3", "proc-7", time.Time{})
	seedSurface(t, registry, coordination.SurfaceElectron, "device-3", "proc-8", time.Time{})

	target, err := registry.Resolve(coordination.TargetSelector{DeviceID: "device-3", Surface: coordination.SurfaceElectron, InstanceID: "proc-7"})
	if err != nil {
		t.Fatalf("精确选择器应解析成功：%v", err)
	}
	if target.Address() != electron.Address() {
		t.Fatalf("解析地址错误：%s want %s", target.Address(), electron.Address())
	}
	plan, err := registry.PlanSingle(coordination.TargetSelector{DeviceID: "device-3", Surface: coordination.SurfaceElectron, InstanceID: "proc-7"})
	if err != nil {
		t.Fatalf("单目标计划失败：%v", err)
	}
	if plan.Mode != coordination.DeliverySingle {
		t.Fatalf("模式错误：%s", plan.Mode)
	}
	if len(plan.Addresses) != 1 || plan.Addresses[0] != electron.Address() {
		t.Fatalf("单目标计划必须只有一个地址：%v", plan.Addresses)
	}
	_, err = registry.Resolve(coordination.TargetSelector{DeviceID: "device-3", Surface: coordination.SurfaceElectron})
	if !errors.Is(err, coordination.ErrSurfaceAmbiguous) {
		t.Fatalf("同一 surface 多实例必须歧义报错：%v", err)
	}
}

func TestSurfaceSinglePlanExcludesOtherSurface(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	electron := seedSurface(t, registry, coordination.SurfaceElectron, "device-4", "proc-1", time.Time{})
	web := seedSurface(t, registry, coordination.SurfaceWeb, "device-4", "tab-1", time.Time{})

	plan, err := registry.PlanSingle(coordination.TargetSelector{DeviceID: "device-4", Surface: coordination.SurfaceElectron})
	if err != nil {
		t.Fatalf("指定 electron 计划失败：%v", err)
	}
	if !plan.Contains(electron.Address()) {
		t.Fatalf("计划缺少 electron：%v", plan.Addresses)
	}
	if plan.Contains(web.Address()) {
		t.Fatalf("指定 electron 时 web 不得出现在计划内：%v", plan.Addresses)
	}
	for _, target := range plan.Targets {
		if target.Surface != coordination.SurfaceElectron {
			t.Fatalf("计划混入其他 surface：%+v", target)
		}
	}
	broadcastPlan, err := registry.PlanBroadcast("device-4")
	if err != nil {
		t.Fatalf("广播计划失败：%v", err)
	}
	if len(broadcastPlan.Addresses) != 2 {
		t.Fatalf("广播必须显式覆盖两个 surface：%v", broadcastPlan.Addresses)
	}
}

func TestSurfaceDuplicateRegistrationIsIdempotent(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	first := seedSurface(t, registry, coordination.SurfaceWeb, "device-5", "tab-1", time.Time{})
	now = now.Add(5 * time.Minute)

	second, err := registry.Register(coordination.SurfaceTarget{
		DeviceID:   "device-5",
		Surface:    coordination.SurfaceWeb,
		InstanceID: "tab-1",
		Revision:   1,
	})
	if err != nil {
		t.Fatalf("重复注册必须幂等：%v", err)
	}
	if !second.RegisteredAt.Equal(first.RegisteredAt) {
		t.Fatalf("重复注册不得刷新注册时间：%s -> %s", first.RegisteredAt, second.RegisteredAt)
	}
	listed, err := registry.List("device-5")
	if err != nil {
		t.Fatalf("列出失败：%v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("重复注册不得产生第二个目标：%d", len(listed))
	}
}

func TestSurfaceDuplicateRegistrationConflictRejected(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	seedSurface(t, registry, coordination.SurfaceWeb, "device-6", "tab-1", time.Time{})

	_, err := registry.Register(coordination.SurfaceTarget{DeviceID: "device-6", Surface: coordination.SurfaceWeb, InstanceID: "tab-1", Revision: 2})
	if !errors.Is(err, coordination.ErrSurfaceConflict) {
		t.Fatalf("revision 不同必须报冲突：%v", err)
	}
	_, err = registry.Register(coordination.SurfaceTarget{
		DeviceID:   "device-6",
		Surface:    coordination.SurfaceWeb,
		InstanceID: "tab-1",
		Revision:   1,
		ExpiresAt:  now.Add(time.Hour),
	})
	if !errors.Is(err, coordination.ErrSurfaceConflict) {
		t.Fatalf("过期时间不同必须报冲突：%v", err)
	}
}

func TestSurfaceUnknownSurfaceRejected(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)

	_, err := registry.Register(coordination.SurfaceTarget{DeviceID: "device-7", Surface: coordination.SurfaceKind("browser"), InstanceID: "tab-1", Revision: 1})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("未知 surface 必须报输入错误：%v", err)
	}
	_, err = registry.Register(coordination.SurfaceTarget{DeviceID: "device-7", InstanceID: "tab-1", Revision: 1})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("空 surface 必须报输入错误：%v", err)
	}
	_, err = registry.Resolve(coordination.TargetSelector{DeviceID: "device-7", Surface: coordination.SurfaceKind("browser")})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("解析未知 surface 必须报输入错误：%v", err)
	}
}

func TestSurfaceEmptyDeviceRejected(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)

	_, err := registry.Register(coordination.SurfaceTarget{DeviceID: "   ", Surface: coordination.SurfaceWeb, InstanceID: "tab-1", Revision: 1})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("空 deviceId 必须报输入错误：%v", err)
	}
	_, err = registry.Resolve(coordination.TargetSelector{Surface: coordination.SurfaceWeb})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("解析空 deviceId 必须报输入错误：%v", err)
	}
	_, err = registry.List("")
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("列出空 deviceId 必须报输入错误：%v", err)
	}
	_, err = registry.Broadcast("")
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("广播空 deviceId 必须报输入错误：%v", err)
	}
	_, err = registry.PlanBatch(nil)
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("空批量计划必须报输入错误：%v", err)
	}
}

func TestSurfaceMissingInstanceRejected(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)

	_, err := registry.Register(coordination.SurfaceTarget{DeviceID: "device-8", Surface: coordination.SurfaceWeb, Revision: 1})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("缺少 instanceId 必须报输入错误：%v", err)
	}
	_, err = registry.Register(coordination.SurfaceTarget{DeviceID: "device-8", Surface: coordination.SurfaceElectron, InstanceID: " ", Revision: 1})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("空白 instanceId 必须报输入错误：%v", err)
	}
	_, err = registry.Unregister(coordination.TargetSelector{DeviceID: "device-8", Surface: coordination.SurfaceWeb})
	if !errors.Is(err, coordination.ErrSurfaceInvalid) {
		t.Fatalf("撤销缺少 instanceId 必须报输入错误：%v", err)
	}
}

func TestSurfaceNonPositiveRevisionRejected(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)

	for _, revision := range []int64{0, -3} {
		_, err := registry.Register(coordination.SurfaceTarget{DeviceID: "device-9", Surface: coordination.SurfaceFlutter, InstanceID: "app-1", Revision: revision})
		if !errors.Is(err, coordination.ErrSurfaceInvalid) {
			t.Fatalf("revision=%d 必须报输入错误：%v", revision, err)
		}
	}
	listed, err := registry.List("device-9")
	if !errors.Is(err, coordination.ErrSurfaceNotFound) {
		t.Fatalf("非法注册不得留下目标：%v %v", listed, err)
	}
}

func TestSurfaceRevokedTargetUnresolvable(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	seedSurface(t, registry, coordination.SurfaceElectron, "device-10", "proc-1", time.Time{})
	seedSurface(t, registry, coordination.SurfaceWeb, "device-10", "tab-1", time.Time{})

	revoked, err := registry.Unregister(coordination.TargetSelector{DeviceID: "device-10", Surface: coordination.SurfaceWeb, InstanceID: "tab-1"})
	if err != nil {
		t.Fatalf("撤销失败：%v", err)
	}
	if !revoked.Revoked() {
		t.Fatal("撤销后必须标记 revoked")
	}
	_, err = registry.Resolve(coordination.TargetSelector{DeviceID: "device-10", Surface: coordination.SurfaceWeb})
	if !errors.Is(err, coordination.ErrSurfaceNotFound) {
		t.Fatalf("已撤销实例必须解析失败：%v", err)
	}
	listed, err := registry.List("device-10")
	if err != nil {
		t.Fatalf("列出失败：%v", err)
	}
	if len(listed) != 1 || listed[0].Surface != coordination.SurfaceElectron {
		t.Fatalf("已撤销实例不得出现在列表：%+v", listed)
	}
	again, err := registry.Unregister(coordination.TargetSelector{DeviceID: "device-10", Surface: coordination.SurfaceWeb, InstanceID: "tab-1"})
	if err != nil || !again.Revoked() {
		t.Fatalf("重复撤销必须幂等：%v %+v", err, again)
	}
	_, err = registry.Register(coordination.SurfaceTarget{DeviceID: "device-10", Surface: coordination.SurfaceWeb, InstanceID: "tab-1", Revision: 2})
	if !errors.Is(err, coordination.ErrSurfaceConflict) {
		t.Fatalf("已撤销实例不得静默复活：%v", err)
	}
}

func TestSurfaceExpiredTargetUnresolvable(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	seedSurface(t, registry, coordination.SurfaceWeb, "device-11", "tab-1", now.Add(time.Minute))
	target, err := registry.Resolve(coordination.TargetSelector{DeviceID: "device-11"})
	if err != nil {
		t.Fatalf("过期前应可解析：%v", err)
	}
	if target.Expired(now) {
		t.Fatal("过期前不得判定过期")
	}
	now = now.Add(2 * time.Minute)
	_, err = registry.Resolve(coordination.TargetSelector{DeviceID: "device-11"})
	if !errors.Is(err, coordination.ErrSurfaceNotFound) {
		t.Fatalf("已过期实例必须解析失败：%v", err)
	}
	_, err = registry.Broadcast("device-11")
	if !errors.Is(err, coordination.ErrSurfaceNotFound) {
		t.Fatalf("已过期实例不得进入广播：%v", err)
	}
}

func TestSurfaceBroadcastSkipsInactive(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	seedSurface(t, registry, coordination.SurfaceElectron, "device-12", "proc-1", time.Time{})
	seedSurface(t, registry, coordination.SurfaceWeb, "device-12", "tab-1", time.Time{})
	seedSurface(t, registry, coordination.SurfaceFlutter, "device-12", "app-1", now.Add(time.Minute))
	if _, err := registry.Unregister(coordination.TargetSelector{DeviceID: "device-12", Surface: coordination.SurfaceWeb, InstanceID: "tab-1"}); err != nil {
		t.Fatalf("撤销失败：%v", err)
	}
	now = now.Add(2 * time.Minute)

	targets, err := registry.Broadcast("device-12")
	if err != nil {
		t.Fatalf("广播失败：%v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("广播只能发给活跃 surface：%+v", targets)
	}
	if targets[0].Surface != coordination.SurfaceElectron || targets[0].InstanceID != "proc-1" {
		t.Fatalf("广播命中了错误目标：%+v", targets[0])
	}
}

func TestSurfaceDeliveryPlanDeduplicates(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)
	electron := seedSurface(t, registry, coordination.SurfaceElectron, "device-13", "proc-1", time.Time{})
	web := seedSurface(t, registry, coordination.SurfaceWeb, "device-13", "tab-1", time.Time{})

	plan, err := registry.PlanBatch([]coordination.TargetSelector{
		{DeviceID: "device-13", Surface: coordination.SurfaceElectron},
		{DeviceID: "device-13", Surface: coordination.SurfaceElectron, InstanceID: "proc-1"},
		{DeviceID: "device-13", Surface: coordination.SurfaceWeb},
	})
	if err != nil {
		t.Fatalf("批量计划失败：%v", err)
	}
	if plan.Mode != coordination.DeliveryBatch {
		t.Fatalf("模式错误：%s", plan.Mode)
	}
	if len(plan.Addresses) != 2 {
		t.Fatalf("重复选择器必须去重：%v", plan.Addresses)
	}
	if len(plan.Targets) != len(plan.Addresses) {
		t.Fatalf("地址与目标数量必须一致：%d %d", len(plan.Targets), len(plan.Addresses))
	}
	if plan.Addresses[0] != electron.Address() || plan.Addresses[1] != web.Address() {
		t.Fatalf("去重后顺序不稳定：%v", plan.Addresses)
	}
	single, err := registry.PlanSingle(coordination.TargetSelector{DeviceID: "device-13", Surface: coordination.SurfaceWeb})
	if err != nil {
		t.Fatalf("单目标计划失败：%v", err)
	}
	if len(single.Addresses) != 1 || single.Contains(electron.Address()) {
		t.Fatalf("单目标计划混入了 electron：%v", single.Addresses)
	}
	broadcast, err := registry.PlanBroadcast("device-13")
	if err != nil {
		t.Fatalf("广播计划失败：%v", err)
	}
	if len(broadcast.Addresses) != len(plan.Addresses) {
		t.Fatalf("广播与批量地址集合必须一致：%v %v", broadcast.Addresses, plan.Addresses)
	}
}

func TestSurfaceConcurrentRegistrationIsSingle(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	registry := surfaceRegistryAt(&now)

	var wait sync.WaitGroup
	errs := make([]error, 8)
	for index := 0; index < 8; index++ {
		wait.Add(1)
		go func(slot int) {
			defer wait.Done()
			_, err := registry.Register(coordination.SurfaceTarget{DeviceID: "device-14", Surface: coordination.SurfaceElectron, InstanceID: "proc-1", Revision: 1})
			errs[slot] = err
		}(index)
	}
	wait.Wait()

	for index, err := range errs {
		if err != nil {
			t.Fatalf("并发重复注册第 %d 个请求失败：%v", index, err)
		}
	}
	listed, err := registry.List("device-14")
	if err != nil {
		t.Fatalf("列出失败：%v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("并发重复注册必须收敛为单目标：%d", len(listed))
	}
	_, err = registry.Register(coordination.SurfaceTarget{DeviceID: "device-14", Surface: coordination.SurfaceElectron, InstanceID: "proc-1", Revision: 4})
	if !errors.Is(err, coordination.ErrSurfaceConflict) {
		t.Fatalf("并发后的冲突注册仍必须报错：%v", err)
	}
}
