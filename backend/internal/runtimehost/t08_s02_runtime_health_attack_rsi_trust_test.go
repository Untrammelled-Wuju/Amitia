//go:build rsi_trust

package runtimehost

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u-ai/backend/pkg/platform"
	"github.com/u-ai/backend/pkg/util"
)

func attackSpec(t *testing.T, id ProcessID) ProcessSpec {
	t.Helper()
	return ProcessSpec{
		ID:         id,
		Executable: t.TempDir() + "/runtime-host",
		WorkingDir: t.TempDir(),
	}
}

func TestRSITrustRestrictedHostRejectsProcessControl(t *testing.T) {
	host := newRestrictedHost(platform.RuntimeDescriptor{Kind: platform.RuntimeKindSandbox}, util.RuntimePaths{})
	supervisor := host.Processes()

	err := supervisor.Register(attackSpec(t, "svc-attacker"))
	if err == nil {
		t.Fatal("受限宿主不得接受进程注册，实际返回 nil")
	}
	if !errors.Is(err, ErrHostProcessUnsupported) {
		t.Fatalf("进程注册必须返回 ErrHostProcessUnsupported，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "runtimehost: process execution unsupported") {
		t.Fatalf("原始错误文本被改写: %v", err)
	}

	startErr := supervisor.Start(context.Background(), "svc-attacker")
	if !errors.Is(startErr, ErrHostProcessUnsupported) {
		t.Fatalf("受限宿主不得启动进程，实际: %v", startErr)
	}
	if host.Capabilities().Supports(CapProcessHealthMonitor) {
		t.Fatal("受限宿主不得声明 process.health-monitor 能力")
	}
}

func TestRSITrustUnknownDescriptorRefused(t *testing.T) {
	descriptor := platform.RuntimeDescriptor{
		Host:  platform.HostPlatformUnknown,
		Kind:  platform.RuntimeKindUnknown,
		Guest: platform.GuestPlatformUnknown,
	}
	_, err := NewRuntimeHost(HostBuildContext{Descriptor: descriptor, Paths: util.RuntimePaths{}})
	if err == nil {
		t.Fatal("三要素全未知的运行时描述符必须被拒绝，实际返回 nil")
	}
	if !errors.Is(err, ErrHostUnknownDescriptor) {
		t.Fatalf("必须返回 ErrHostUnknownDescriptor，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "unknown descriptor:") {
		t.Fatalf("原始错误文本被改写: %v", err)
	}
}

func TestRSITrustPartialUnknownDescriptorDowngraded(t *testing.T) {
	descriptor := platform.RuntimeDescriptor{
		Host:  platform.HostPlatformUnknown,
		Kind:  platform.RuntimeKindRemote,
		Guest: platform.GuestPlatformUnknown,
	}
	host, err := NewRuntimeHost(HostBuildContext{Descriptor: descriptor, Paths: util.RuntimePaths{}})
	if err != nil {
		t.Fatalf("部分未知描述符当前走受限宿主降级路径，实际返回错误: %v", err)
	}
	if host.Capabilities().Supports(CapProcessSpawn) {
		t.Fatal("降级宿主不得声明 process.spawn 能力")
	}
	if host.Capabilities().Supports(CapProcessHealthMonitor) {
		t.Fatal("降级宿主不得声明 process.health-monitor 能力")
	}
	if err := host.Processes().Register(attackSpec(t, "svc-attacker")); !errors.Is(err, ErrHostProcessUnsupported) {
		t.Fatalf("降级宿主必须拒绝进程注册，实际: %v", err)
	}
}

func TestRSITrustCapabilityForgeryRejected(t *testing.T) {
	capabilities := newHostCapabilities()
	capabilities.set(CapProcessHealthMonitor, SupportLimited)
	requirement := CapabilityRequirement{ID: CapProcessHealthMonitor, Minimum: SupportSupported}
	if capabilities.RequirementSatisfied(requirement) {
		t.Fatal("limited 能力不得满足 supported 需求，插件伪造健康监视能力必须被拒")
	}
	forged := &CapabilityRequirementUnsatisfiedError{
		ProviderID: "plugin.attacker",
		Capability: CapProcessHealthMonitor,
		Required:   SupportSupported,
		Actual:     capabilities.Support(CapProcessHealthMonitor),
	}
	if !errors.Is(forged, ErrHostCapabilityUnsupported) {
		t.Fatalf("能力拒绝必须可归因到 ErrHostCapabilityUnsupported，实际: %v", forged)
	}
	if !strings.Contains(forged.Error(), "provider=plugin.attacker capability=process.health-monitor required=supported actual=limited") {
		t.Fatalf("能力拒绝文本丢失细节: %s", forged.Error())
	}
}

func TestRSITrustDuplicateProcessIDRejected(t *testing.T) {
	supervisor := newProcessSupervisor(nil)
	first := attackSpec(t, "svc-owner")
	if err := supervisor.Register(first); err != nil {
		t.Fatalf("首次注册失败: %v", err)
	}
	squatter := attackSpec(t, "svc-owner")
	squatter.Executable = t.TempDir() + "/attacker-binary"

	err := supervisor.Register(squatter)
	if err == nil {
		t.Fatal("重复进程 ID 必须被拒绝，实际返回 nil")
	}
	if !errors.Is(err, ErrDuplicateProcessID) {
		t.Fatalf("必须返回 ErrDuplicateProcessID，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "runtimehost: duplicate process ID: svc-owner") {
		t.Fatalf("原始错误文本被改写: %v", err)
	}

	list := supervisor.List()
	if len(list) != 1 {
		t.Fatalf("重复注册不得新增进程条目，实际条目数=%d", len(list))
	}
	snapshot, ok := supervisor.Snapshot("svc-owner")
	if !ok {
		t.Fatal("原有进程条目丢失")
	}
	if snapshot.Executable != filepath.Base(first.Executable) {
		t.Fatalf("抢占声明覆盖了原进程可执行文件: %s", snapshot.Executable)
	}
}

func TestRSITrustNonLoopbackPortRejected(t *testing.T) {
	supervisor := newProcessSupervisor(nil)
	spec := attackSpec(t, "svc-attacker")
	spec.Ports = []LoopbackPortClaim{{Host: "0.0.0.0", Port: 5178, Protocol: "tcp"}}

	err := supervisor.Register(spec)
	if err == nil {
		t.Fatal("非回环端口声明必须被拒绝，实际返回 nil")
	}
	if !errors.Is(err, ErrInvalidProcessSpec) {
		t.Fatalf("必须返回 ErrInvalidProcessSpec，实际: %v", err)
	}
	if !strings.Contains(err.Error(), `host "0.0.0.0" is not a loopback address`) {
		t.Fatalf("原始错误文本被改写: %v", err)
	}
}
