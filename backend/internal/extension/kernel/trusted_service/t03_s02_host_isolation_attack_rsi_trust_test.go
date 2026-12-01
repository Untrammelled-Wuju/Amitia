//go:build rsi_trust

package trusted_service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func newIsolationAttackSupervisor(t *testing.T) *ProcessSupervisor {
	t.Helper()
	return NewProcessSupervisor(t.TempDir())
}

func seedDurableOwner(t *testing.T, supervisor *ProcessSupervisor, meta ProcessOwnerMetadata) {
	t.Helper()
	supervisor.ownerStore.mu.Lock()
	supervisor.ownerStore.metadata[meta.ProcessInstanceID] = meta
	supervisor.ownerStore.mu.Unlock()
}

func TestRSITrustQuarantineBlocksRecovery(t *testing.T) {
	supervisor := newIsolationAttackSupervisor(t)
	if err := supervisor.Register(&ServiceRuntimeDefinition{ServiceID: "svc-attack"}); err != nil {
		t.Fatalf("注册服务定义失败: %v", err)
	}
	if err := supervisor.quarantine.Quarantine("svc-attack", "", QuarantineHostAPIViolation, "declared host ownership", nil); err != nil {
		t.Fatalf("隔离写入失败: %v", err)
	}

	_, err := supervisor.Start(context.Background(), StartRequest{ServiceID: "svc-attack"})
	if err == nil {
		t.Fatal("已隔离服务不得继续启动，实际返回 nil")
	}
	if !errors.Is(err, ErrServiceQuarantined) {
		t.Fatalf("启动已隔离服务必须返回 ErrServiceQuarantined，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "trusted_service: service quarantined") {
		t.Fatalf("原始错误文本被改写: %v", err)
	}
	if !supervisor.QuarantineManager().IsQuarantined("svc-attack") {
		t.Fatal("隔离判定必须来自 QuarantineManager.IsQuarantined")
	}
}

func TestRSITrustDuplicateQuarantineRejected(t *testing.T) {
	manager := NewQuarantineManager()
	if err := manager.Quarantine("svc-attack", "inst-1", QuarantineHostAPIViolation, "first", nil); err != nil {
		t.Fatalf("首次隔离写入失败: %v", err)
	}
	err := manager.Quarantine("svc-attack", "inst-2", QuarantineSignatureFailure, "second", nil)
	if err == nil {
		t.Fatal("重复隔离必须被拒绝，实际返回 nil")
	}
	if !errors.Is(err, ErrAlreadyQuarantined) {
		t.Fatalf("重复隔离必须返回 ErrAlreadyQuarantined，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "already quarantined") {
		t.Fatalf("原始错误文本被改写: %v", err)
	}
	record, getErr := manager.Get("svc-attack")
	if getErr != nil {
		t.Fatalf("隔离记录丢失: %v", getErr)
	}
	if record.Reason != QuarantineHostAPIViolation {
		t.Fatalf("后续声明不得覆盖已生效的隔离原因，实际: %s", record.Reason)
	}
}

func TestRSITrustQuarantineStateIsTerminal(t *testing.T) {
	if !ServiceStateQuarantined.IsTerminal() {
		t.Fatal("quarantined 必须被判定为终态，否则隔离服务可被当作可重启状态")
	}
	if ServiceStateReady.IsTerminal() {
		t.Fatal("ready 不得被判定为终态")
	}
}

func TestRSITrustForeignHostCleanupRefused(t *testing.T) {
	supervisor := newIsolationAttackSupervisor(t)
	seedDurableOwner(t, supervisor, ProcessOwnerMetadata{
		ProcessInstanceID: "proc-victim",
		PluginID:          "plugin.victim",
		HostInstanceID:    "host-victim",
		PID:               4242,
		Executable:        "/usr/bin/victim",
		ProcessStartID:    "start-victim",
	})

	err := supervisor.CleanupDurableOwnedProcess(context.Background(), "proc-victim", 0, "host-attacker")
	if err == nil {
		t.Fatal("跨宿主清理必须被拒绝，实际返回 nil")
	}
	if !strings.Contains(err.Error(), "durable owner belongs to foreign host") {
		t.Fatalf("拒绝原因被改写: %v", err)
	}
	if _, ok := supervisor.ownerStore.LookupByProcessInstanceID("proc-victim"); !ok {
		t.Fatal("被拒的清理不得删除他人所有权记录")
	}
}

func TestRSITrustPIDMismatchCleanupRefused(t *testing.T) {
	supervisor := newIsolationAttackSupervisor(t)
	seedDurableOwner(t, supervisor, ProcessOwnerMetadata{
		ProcessInstanceID: "proc-victim",
		HostInstanceID:    "host-shared",
		PID:               4242,
		Executable:        "/usr/bin/victim",
		ProcessStartID:    "start-victim",
	})

	err := supervisor.CleanupDurableOwnedProcess(context.Background(), "proc-victim", 9999, "host-shared")
	if err == nil {
		t.Fatal("PID 不匹配的清理必须被拒绝，实际返回 nil")
	}
	if !strings.Contains(err.Error(), "durable owner PID mismatch requested=9999 durable=4242") {
		t.Fatalf("拒绝原因被改写: %v", err)
	}
}

func TestRSITrustInvalidPIDCleanupRefused(t *testing.T) {
	supervisor := newIsolationAttackSupervisor(t)
	seedDurableOwner(t, supervisor, ProcessOwnerMetadata{
		ProcessInstanceID: "proc-victim",
		HostInstanceID:    "host-shared",
		PID:               0,
	})

	err := supervisor.CleanupDurableOwnedProcess(context.Background(), "proc-victim", 0, "host-shared")
	if err == nil {
		t.Fatal("缺少有效 PID 的清理必须被拒绝，实际返回 nil")
	}
	if !strings.Contains(err.Error(), "durable owner has invalid PID") {
		t.Fatalf("拒绝原因被改写: %v", err)
	}
}
