package coordination_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	_ "github.com/u-ai/backend/internal/extension/kernel/persistence/sqlite"
)

type r0906PolicySource struct {
	policies map[string]coordination.Policy
}

func (s r0906PolicySource) Policy(_, device string) (coordination.Policy, error) {
	policy, ok := s.policies[device]
	if !ok {
		return coordination.Policy{}, errors.New("设备策略不存在")
	}
	policy.DeviceID = device
	return policy, nil
}

type r0906OwnerResolver struct {
	owners map[string]string
}

func (r r0906OwnerResolver) ResolveOwner(device string) (string, error) {
	owner, ok := r.owners[device]
	if !ok {
		return "", errors.New("设备未登记 Owner")
	}
	return owner, nil
}

func r0906SurfaceRegistry(t *testing.T) *coordination.SurfaceRegistry {
	t.Helper()
	registry := coordination.NewSurfaceRegistry()
	registry.Protocols = []string{"1.0"}
	registry.Owner = r0906OwnerResolver{owners: map[string]string{"device-b": "device-b", "core": "core"}}
	_, err := registry.Register(coordination.SurfaceTarget{
		DeviceID:        "device-b",
		Surface:         coordination.SurfaceElectron,
		InstanceID:      "proc-1",
		ProtocolVersion: "1.0",
		Revision:        1,
	})
	if err != nil {
		t.Fatalf("注册目标端 surface 失败: %v", err)
	}
	return registry
}

func r0906Command() coordination.RemoteCommand {
	command := coordination.RemoteCommand{
		CommandID:       "command-1",
		TargetDeviceID:  "device-b",
		Surface:         string(coordination.SurfaceElectron),
		SessionID:       "session-1",
		ProtocolVersion: "1.0",
		Revision:        7,
		Deadline:        time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		Scope: coordination.ExecutionScope{
			SpaceID:           "space",
			CoreID:            "core",
			RoleID:            "role",
			RoleRevision:      7,
			InitiatorDeviceID: "device-a",
			TargetDeviceID:    "device-b",
			ResourceOwnerID:   "device-b",
			RoleOwnerID:       "device-b",
			RequestID:         "request-1",
		},
		Signature: coordination.CommandSignature{KeyID: "key", Value: "sig-ok"},
	}
	return command
}

func r0906Verifier(registry *coordination.SurfaceRegistry, authorize func(coordination.RemoteCommand) error) coordination.RemoteCommandVerifier {
	return coordination.RemoteCommandVerifier{
		Now:         func() time.Time { return time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC) },
		MaxDeadline: 30 * 24 * time.Hour,
		Verify: func(_ []byte, signature coordination.CommandSignature) error {
			if signature.Value != "sig-ok" {
				return errors.New("signature mismatch")
			}
			return nil
		},
		Protocols: []string{"1.0"},
		Surfaces:  registry,
		Authorize: authorize,
	}
}

func TestR0906UniqueOwnerFollowsCoordinationPolicy(t *testing.T) {
	source := r0906PolicySource{policies: map[string]coordination.Policy{
		"device-local": {DeviceID: "device-local"},
		"device-core":  {DeviceID: "device-core", Coordinated: true},
	}}
	local, err := coordination.ResolveUniqueOwner(source, "space", "core", "device-local")
	if err != nil || local != "device-local" {
		t.Fatalf("本机设备 Owner 必须是自己: %q %v", local, err)
	}
	coordinated, err := coordination.ResolveUniqueOwner(source, "space", "core", "device-core")
	if err != nil || coordinated != "core" {
		t.Fatalf("统筹设备 Owner 必须是中心: %q %v", coordinated, err)
	}
	if _, err := coordination.ResolveUniqueOwner(source, "space", "core", "missing"); !errors.Is(err, coordination.ErrCoordinationOwnerUnavailable) {
		t.Fatalf("未知设备不得解析出 Owner: %v", err)
	}
}

func TestR0906SurfaceRegistryRejectsForeignOwnerAndProtocol(t *testing.T) {
	registry := r0906SurfaceRegistry(t)
	if _, err := registry.Register(coordination.SurfaceTarget{
		DeviceID: "device-b", Surface: coordination.SurfaceWeb, InstanceID: "proc-2",
		OwnerID: "attacker", ProtocolVersion: "1.0", Revision: 1,
	}); !errors.Is(err, coordination.ErrSurfaceOwnerMismatch) {
		t.Fatalf("非唯一 Owner 注册必须拒绝: %v", err)
	}
	if _, err := registry.Register(coordination.SurfaceTarget{
		DeviceID: "device-b", Surface: coordination.SurfaceFlutter, InstanceID: "proc-3",
		ProtocolVersion: "9.9", Revision: 1,
	}); !errors.Is(err, coordination.ErrSurfaceProtocol) {
		t.Fatalf("不兼容协议版本必须拒绝: %v", err)
	}
}

func TestR0906CommandRejectsProtocolSurfaceTTLAndAuthorization(t *testing.T) {
	ctx := context.Background()
	registry := r0906SurfaceRegistry(t)
	gate := &coordination.RemoteCommandGate{}

	protocol := r0906Command()
	protocol.ProtocolVersion = "2.0"
	if err := gate.Check(ctx, r0906Verifier(registry, nil), protocol); !errors.Is(err, coordination.ErrRemoteCommandProtocol) {
		t.Fatalf("协议版本不符必须拒绝: %v", err)
	}

	surface := r0906Command()
	surface.Surface = string(coordination.SurfaceWeb)
	if err := gate.Check(ctx, r0906Verifier(registry, nil), surface); !errors.Is(err, coordination.ErrSurfaceNotFound) {
		t.Fatalf("未注册 surface 必须拒绝: %v", err)
	}

	expired := r0906Command()
	expired.Deadline = time.Date(2029, 12, 30, 0, 0, 0, 0, time.UTC)
	if err := gate.Check(ctx, r0906Verifier(registry, nil), expired); !errors.Is(err, coordination.ErrRemoteCommandDeadline) {
		t.Fatalf("TTL 过期必须拒绝: %v", err)
	}

	unauthorized := r0906Command()
	verifier := r0906Verifier(registry, func(coordination.RemoteCommand) error { return errors.New("权限已回收") })
	if err := gate.Check(ctx, verifier, unauthorized); !errors.Is(err, coordination.ErrRemoteCommandUnauthorized) {
		t.Fatalf("授权变化必须拒绝: %v", err)
	}
}

func TestR0906UnboundSurfaceDoesNotReplay(t *testing.T) {
	ctx := context.Background()
	registry := r0906SurfaceRegistry(t)
	gate := &coordination.RemoteCommandGate{}
	if _, err := registry.Unregister(coordination.TargetSelector{DeviceID: "device-b", Surface: coordination.SurfaceElectron, InstanceID: "proc-1"}); err != nil {
		t.Fatalf("解绑失败: %v", err)
	}
	err := gate.Check(ctx, r0906Verifier(registry, nil), r0906Command())
	if !errors.Is(err, coordination.ErrSurfaceNotFound) {
		t.Fatalf("解绑后不得重放指令: %v", err)
	}
}

func openR0906Journal(t *testing.T) (*sql.DB, *coordination.AckStageJournal) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "ack.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	journal, err := coordination.NewAckStageJournal(t.Context(), db, "owner-r0906")
	if err != nil {
		t.Fatal(err)
	}
	return db, journal
}

func r0906ProofPayload(operationID string, receipt coordination.AckExecutionReceipt) string {
	return strings.Join([]string{
		operationID,
		receipt.DeviceID,
		receipt.SessionID,
		receipt.ReceiptID,
		strconv.FormatInt(receipt.Revision, 10),
		receipt.Digest,
	}, "\x00")
}

func r0906Receipt(operationID string, revision int64, proof string) coordination.AckExecutionReceipt {
	receipt := coordination.AckExecutionReceipt{
		DeviceID:   "device-b",
		SessionID:  "session-target",
		ReceiptID:  "receipt-1",
		Digest:     "digest-1",
		Revision:   revision,
		ObservedAt: time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC),
	}
	if proof == "" {
		proof = "signed:" + r0906ProofPayload(operationID, receipt)
	}
	receipt.Proof = proof
	return receipt
}

func TestR0906ReceiptMustComeFromTargetEnd(t *testing.T) {
	ctx := context.Background()
	db, journal := openR0906Journal(t)
	defer db.Close()
	journal.SetReceiptProofVerifier(func(operationID string, receipt coordination.AckExecutionReceipt) error {
		if receipt.Proof != "signed:"+r0906ProofPayload(operationID, receipt) {
			return errors.New("回执签名与目标端证据不一致")
		}
		return nil
	})
	if _, err := journal.Accept(ctx, coordination.AckRequest{OperationID: "op-origin", SpaceID: "space", TargetDeviceID: "device-b", Revision: 7}); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.AcknowledgeTransport(ctx, "op-origin", "ws", "command-1"); err != nil {
		t.Fatal(err)
	}
	forged := r0906Receipt("op-origin", 7, "signed:request-forged")
	if _, err := journal.MarkExecuted(ctx, "op-origin", forged); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("伪造回执必须拒绝: %v", err)
	}
	requester := r0906Receipt("op-origin", 7, "")
	requester.DeviceID = "device-a"
	requester.SessionID = "session-request"
	requester.Proof = "signed:" + r0906ProofPayload("op-origin", requester)
	if _, err := journal.MarkExecuted(ctx, "op-origin", requester); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("请求方回执必须拒绝: %v", err)
	}
	missing := r0906Receipt("op-origin", 7, "")
	missing.Proof = ""
	if _, err := journal.MarkExecuted(ctx, "op-origin", missing); !errors.Is(err, coordination.ErrAckEvidence) {
		t.Fatalf("缺少来源证明必须拒绝: %v", err)
	}
	record, err := journal.MarkExecuted(ctx, "op-origin", r0906Receipt("op-origin", 7, ""))
	if err != nil {
		t.Fatalf("目标端真实回执必须受理: %v", err)
	}
	if record.Stage != coordination.AckExecuted {
		t.Fatalf("stage=%s", record.Stage)
	}
}

func TestR0906StaleRevisionReceiptRejected(t *testing.T) {
	ctx := context.Background()
	db, journal := openR0906Journal(t)
	defer db.Close()
	if _, err := journal.Accept(ctx, coordination.AckRequest{OperationID: "op-stale", SpaceID: "space", TargetDeviceID: "device-b", Revision: 7}); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.AcknowledgeTransport(ctx, "op-stale", "ws", "command-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.MarkExecuted(ctx, "op-stale", r0906Receipt("op-stale", 6, "")); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("旧 revision 回执必须拒绝: %v", err)
	}
	if _, err := journal.MarkVerified(ctx, "op-stale", coordination.AckVisibility{Surface: "electron", RenderDigest: "render", Revision: 6, Visible: true}); !errors.Is(err, coordination.ErrAckStageSkipped) && !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("旧 revision 可见性证明必须拒绝: %v", err)
	}
}

func r0906WaitingQueue() *coordination.WaitingDeviceQueue {
	return &coordination.WaitingDeviceQueue{Now: func() time.Time { return time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC) }}
}

func TestR0906ReconnectRequiresMatchingRevision(t *testing.T) {
	queue := r0906WaitingQueue()
	if _, err := queue.Enqueue("op-offline", "device-b", "space", true, 7); err != nil {
		t.Fatal(err)
	}
	entry, err := queue.Resume("op-offline", true, 6)
	if !errors.Is(err, coordination.ErrWaitingRevision) {
		t.Fatalf("旧 revision 重连必须拒绝: %v", err)
	}
	if entry.State != coordination.OfflineWaiting {
		t.Fatalf("拒绝后不得改为已恢复: %s", entry.State)
	}
	entry, err = queue.Resume("op-offline", true, 7)
	if err != nil || entry.State != coordination.OfflineResumed {
		t.Fatalf("匹配 revision 重连应恢复: %+v %v", entry, err)
	}
}

func TestR0906UnauthorizedOfflineTaskNeverReplays(t *testing.T) {
	queue := r0906WaitingQueue()
	entry, err := queue.Enqueue("op-unauthorized", "device-b", "space", false, 7)
	if err != nil {
		t.Fatal(err)
	}
	if entry.State != coordination.OfflineFailed {
		t.Fatalf("未授权离线任务必须直接失败: %s", entry.State)
	}
	if _, err := queue.Resume("op-unauthorized", true, 7); !errors.Is(err, coordination.ErrWaitingTerminal) {
		t.Fatalf("未授权离线任务不得在重连后重放: %v", err)
	}
}
