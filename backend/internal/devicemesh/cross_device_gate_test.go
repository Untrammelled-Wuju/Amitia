package devicemesh_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/devicemesh"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/extension/kernel/host_registry"
	"github.com/u-ai/backend/internal/runtimeidentity"
)

type crossDeviceTestIdentity struct {
	public  ed25519.PublicKey
	private ed25519.PrivateKey
}

func newCrossDeviceTestIdentity(t *testing.T) crossDeviceTestIdentity {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return crossDeviceTestIdentity{public: public, private: private}
}

func (i crossDeviceTestIdentity) encodedPublicKey() string {
	return base64.RawURLEncoding.EncodeToString(i.public)
}

func (i crossDeviceTestIdentity) sign(t *testing.T, payload []byte) string {
	t.Helper()
	return devicemesh.CrossDeviceSignaturePrefix + base64.RawURLEncoding.EncodeToString(ed25519.Sign(i.private, payload))
}

const crossDeviceApprovalSchema = `CREATE TABLE IF NOT EXISTS kernel_device_pairing_approvals (
	request_id TEXT PRIMARY KEY, offer_id TEXT NOT NULL, space_id TEXT NOT NULL,
	device_id TEXT NOT NULL, runtime_id TEXT NOT NULL, platform TEXT NOT NULL, label TEXT NOT NULL,
	public_key TEXT NOT NULL, state TEXT NOT NULL, revision INTEGER NOT NULL,
	created_at TEXT NOT NULL, decided_at TEXT, UNIQUE(offer_id, device_id))`

func crossDeviceSetup(t *testing.T) (*devicemesh.Runtime, crossDeviceTestIdentity, crossDeviceTestIdentity, crossDeviceTestIdentity) {
	t.Helper()
	db := meshAuthorityDB(t)
	if _, err := db.ExecContext(t.Context(), crossDeviceApprovalSchema); err != nil {
		t.Fatal(err)
	}
	registry := host_registry.NewRegistry(db)
	for _, device := range []struct {
		id       string
		platform runtimeidentity.Platform
	}{{id: "core", platform: runtimeidentity.PlatformDarwin}, {id: "device-a", platform: runtimeidentity.PlatformAndroid}, {id: "device-b", platform: runtimeidentity.PlatformWindows}} {
		if _, err := registry.EnsureDevice(t.Context(), host_registry.DeviceRecord{SpaceID: "core", DeviceID: runtimeidentity.DeviceID(device.id), Platform: device.platform, TrustState: host_registry.DeviceTrustTrusted}); err != nil {
			t.Fatal(err)
		}
	}
	core := newCrossDeviceTestIdentity(t)
	initiator := newCrossDeviceTestIdentity(t)
	target := newCrossDeviceTestIdentity(t)
	for _, item := range []struct {
		device   string
		identity crossDeviceTestIdentity
	}{{device: "core", identity: core}, {device: "device-a", identity: initiator}, {device: "device-b", identity: target}} {
		if _, err := db.ExecContext(t.Context(), `INSERT INTO kernel_device_pairing_approvals(request_id,offer_id,space_id,device_id,runtime_id,platform,label,public_key,state,revision,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			"request-"+item.device, "offer-"+item.device, "core", item.device, "runtime-"+item.device, "test", "test", item.identity.encodedPublicKey(), "approved", 1, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			t.Fatal(err)
		}
	}
	rt := newCloudRuntimeForTest(t, db, registry)
	rt.LocalDeviceID = "core"
	rt.CoreDeviceID = "core"
	rt.LocalSpaceID = "core"
	if _, err := db.ExecContext(t.Context(), `CREATE TABLE kernel_host_registry (
		host_client_id TEXT PRIMARY KEY,
		host_session_id TEXT NOT NULL,
		space_id TEXT NOT NULL DEFAULT '',
		platform TEXT NOT NULL DEFAULT '',
		device_id TEXT NOT NULL DEFAULT '',
		runtime_id TEXT NOT NULL DEFAULT '',
		window_id TEXT NOT NULL DEFAULT '',
		capabilities TEXT NOT NULL DEFAULT '[]',
		entry_kind TEXT NOT NULL DEFAULT 'ui_host',
		authenticated_at TEXT NOT NULL,
		last_heartbeat TEXT NOT NULL,
		connection_state TEXT NOT NULL DEFAULT 'disconnected',
		session_token TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		expires_at TEXT,
		runtime_session_id TEXT NOT NULL DEFAULT '',
		connection_generation INTEGER NOT NULL DEFAULT 0,
		entry_id TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterHost(t.Context(), &host_registry.RuntimeEntry{
		EntryID: "host-b", Kind: host_registry.RegistryEntryKindUIHost, SpaceID: "core", DeviceID: "device-b",
		Platform: runtimeidentity.PlatformDarwin, Features: []host_registry.EndpointFeature{host_registry.EndpointFeatureUINavigate},
		PresenceState: host_registry.PresenceStateReady, HostClientID: "host-b", Revision: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return rt, initiator, target, core
}

func crossDeviceCommand(t *testing.T, rt *devicemesh.Runtime, identity crossDeviceTestIdentity, commandID, target, surface, protocol string, deadline time.Time) coordination.RemoteCommand {
	t.Helper()
	command := coordination.RemoteCommand{
		CommandID:       commandID,
		TargetDeviceID:  target,
		Surface:         surface,
		SessionID:       "session-target",
		ProtocolVersion: protocol,
		Revision:        7,
		Deadline:        deadline,
		Scope: coordination.ExecutionScope{
			SpaceID: "core", CoreID: "core", RoleID: "role", RoleRevision: 1,
			InitiatorDeviceID: "device-a", TargetDeviceID: target,
			ResourceOwnerID: target, RoleOwnerID: target, RequestID: "request-1",
		},
	}
	initiatorPolicy, err := rt.Coordination.Get(t.Context(), "core", "device-a")
	if err != nil {
		t.Fatal(err)
	}
	targetPolicy, err := rt.Coordination.Get(t.Context(), "core", target)
	if err != nil {
		t.Fatal(err)
	}
	owner := target
	if targetPolicy.Coordinated {
		owner = "core"
	}
	command.Scope.PermissionRevision = initiatorPolicy.PermissionRevision
	command.Scope.ProviderEpoch = initiatorPolicy.ProviderEpoch
	command.Scope.TargetPermissionRevision = targetPolicy.PermissionRevision
	command.Scope.TargetProviderEpoch = targetPolicy.ProviderEpoch
	command.Scope.ModeRevision = targetPolicy.ModeRevision
	command.Scope.Coordinated = targetPolicy.Coordinated
	command.Scope.ResourceOwnerID = owner
	command.Scope.RoleOwnerID = owner
	payload, err := command.CanonicalPayload()
	if err != nil {
		t.Fatal(err)
	}
	command.Signature = coordination.CommandSignature{KeyID: "device-a", Value: identity.sign(t, payload)}
	return command
}

func TestCrossDeviceGateProductionRejectsProtocolAndTTL(t *testing.T) {
	rt, initiator, _, _ := crossDeviceSetup(t)
	gate := rt.CrossDevice
	if gate == nil {
		t.Fatal("生产闸门未初始化")
	}
	mismatched := crossDeviceCommand(t, rt, initiator, "command-protocol", "device-b", string(coordination.SurfaceElectron), "9.9", time.Now().Add(time.Hour))
	_, err := gate.Dispatch(t.Context(), devicemesh.CrossDeviceInvocation{Command: mismatched, RuntimeType: "internal", Handler: "ui.navigate"})
	if !errors.Is(err, coordination.ErrRemoteCommandProtocol) {
		t.Fatalf("协议不符必须拒绝: %v", err)
	}
	expired := crossDeviceCommand(t, rt, initiator, "command-ttl", "device-b", string(coordination.SurfaceElectron), devicemesh.CrossDeviceProtocolVersion, time.Now().Add(-time.Minute))
	_, err = gate.Dispatch(t.Context(), devicemesh.CrossDeviceInvocation{Command: expired, RuntimeType: "internal", Handler: "ui.navigate"})
	if !errors.Is(err, coordination.ErrRemoteCommandDeadline) {
		t.Fatalf("TTL 过期必须拒绝: %v", err)
	}
}

func TestCrossDeviceGateProductionRejectsRevokedAuthorization(t *testing.T) {
	rt, initiator, _, _ := crossDeviceSetup(t)
	if _, err := rt.DB.ExecContext(t.Context(), `UPDATE kernel_devices SET trust_state='revoked' WHERE space_id='core' AND device_id='device-a'`); err != nil {
		t.Fatal(err)
	}
	command := crossDeviceCommand(t, rt, initiator, "command-revoked", "device-b", string(coordination.SurfaceElectron), devicemesh.CrossDeviceProtocolVersion, time.Now().Add(time.Hour))
	_, err := rt.CrossDevice.Dispatch(t.Context(), devicemesh.CrossDeviceInvocation{Command: command, RuntimeType: "internal", Handler: "ui.navigate"})
	if !errors.Is(err, coordination.ErrRemoteCommandUnauthorized) {
		t.Fatalf("授权回收必须拒绝: %v", err)
	}
}

func TestCrossDeviceGateOfflineWaitingUsesRealResume(t *testing.T) {
	rt, initiator, _, _ := crossDeviceSetup(t)
	gate := rt.CrossDevice
	command := crossDeviceCommand(t, rt, initiator, "command-offline", "device-b", string(coordination.SurfaceElectron), devicemesh.CrossDeviceProtocolVersion, time.Now().Add(time.Hour))
	_, err := gate.Dispatch(t.Context(), devicemesh.CrossDeviceInvocation{Command: command, RuntimeType: "internal", Handler: "ui.navigate"})
	if !errors.Is(err, devicemesh.ErrDeviceOffline) {
		t.Fatalf("离线目标必须进入等待: %v", err)
	}
	var waiting *devicemesh.CrossDeviceWaitingError
	if !errors.As(err, &waiting) || waiting.OperationID != "command-offline" {
		t.Fatalf("等待错误必须保留 operationId: %#v", err)
	}
	entry, ok := gate.Queue.Get("command-offline")
	if !ok || entry.State != coordination.OfflineWaiting || entry.ExpectedRevision != 7 {
		t.Fatalf("离线登记必须绑定 revision: %+v", entry)
	}
	if _, err := gate.Queue.Resume("command-offline", true, 6); !errors.Is(err, coordination.ErrWaitingRevision) {
		t.Fatalf("旧 revision 重连必须拒绝: %v", err)
	}
	entry, _ = gate.Queue.Get("command-offline")
	if entry.State != coordination.OfflineWaiting {
		t.Fatalf("拒绝后不得改为已恢复: %s", entry.State)
	}
	gate.ResumeDevice("device-b")
	entry, _ = gate.Queue.Get("command-offline")
	if entry.State != coordination.OfflineResumed {
		t.Fatalf("真实 Resume(device) 应按登记 revision 恢复: %+v", entry)
	}
}

func TestCrossDeviceGateReceiptMustComeFromTargetIdentity(t *testing.T) {
	rt, initiator, target, _ := crossDeviceSetup(t)
	gate := rt.CrossDevice
	ctx := t.Context()
	operationID := "command-receipt"
	if _, err := gate.Ack.Accept(ctx, coordination.AckRequest{OperationID: operationID, SpaceID: "core", TargetDeviceID: "device-b", Revision: 7}); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Ack.AcknowledgeTransport(ctx, operationID, "device-mesh", operationID); err != nil {
		t.Fatal(err)
	}
	receipt := coordination.AckExecutionReceipt{DeviceID: "device-b", SessionID: "session-target", ReceiptID: "receipt-1", Digest: "digest-1", Revision: 7}
	forged := receipt
	forged.Proof = devicemesh.CrossDeviceSignaturePrefix + base64.RawURLEncoding.EncodeToString(ed25519.Sign(initiator.private, []byte(receipt.ProofPayload(operationID))))
	if _, err := gate.Ack.MarkExecuted(ctx, operationID, forged); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("非目标端签名回执必须拒绝: %v", err)
	}
	requester := receipt
	requester.DeviceID = "device-a"
	requester.Proof = mustSignReceipt(t, initiator.private, operationID, requester)
	if _, err := gate.Ack.MarkExecuted(ctx, operationID, requester); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("请求方回执必须拒绝: %v", err)
	}
	valid := receipt
	valid.Proof = mustSignReceipt(t, target.private, operationID, valid)
	record, err := gate.Ack.MarkExecuted(ctx, operationID, valid)
	if err != nil {
		t.Fatalf("目标端签名回执必须受理: %v", err)
	}
	if record.Stage != coordination.AckExecuted {
		t.Fatalf("stage=%s", record.Stage)
	}
}

func mustSignReceipt(t *testing.T, private ed25519.PrivateKey, operationID string, receipt coordination.AckExecutionReceipt) string {
	t.Helper()
	proof, err := devicemesh.SignCrossDeviceReceiptProof(private, operationID, receipt)
	if err != nil {
		t.Fatal(err)
	}
	return proof
}

func TestCrossDeviceGateRejectsForeignSession(t *testing.T) {
	rt, initiator, _, _ := crossDeviceSetup(t)
	connection := server.NewMeshConnection(nil, "session-actual", 1, "core", "device-b", "runtime-b")
	if _, ok := rt.Hub.Attach("session-actual", connection); !ok {
		t.Fatal("附加连接失败")
	}
	command := crossDeviceCommand(t, rt, initiator, "command-session", "device-b", string(coordination.SurfaceElectron), devicemesh.CrossDeviceProtocolVersion, time.Now().Add(time.Hour))
	command.SessionID = "session-forged"
	payload, err := command.CanonicalPayload()
	if err != nil {
		t.Fatal(err)
	}
	command.Signature = coordination.CommandSignature{KeyID: "device-a", Value: initiator.sign(t, payload)}
	_, err = rt.CrossDevice.Dispatch(t.Context(), devicemesh.CrossDeviceInvocation{Command: command, RuntimeType: "internal", Handler: "ui.navigate"})
	if !errors.Is(err, devicemesh.ErrCrossDeviceSessionMismatch) {
		t.Fatalf("会话与目标连接不一致必须拒绝: %v", err)
	}
}

func TestCrossDeviceGateSurfaceOwnerFollowsPolicy(t *testing.T) {
	rt, initiator, _, _ := crossDeviceSetup(t)
	_, err := rt.Coordination.InitializeCoordinated(t.Context(), "core", "device-b", 1, "role")
	if err != nil {
		t.Fatal(err)
	}
	command := crossDeviceCommand(t, rt, initiator, "command-owner", "device-b", string(coordination.SurfaceElectron), devicemesh.CrossDeviceProtocolVersion, time.Now().Add(time.Hour))
	command.Scope.ResourceOwnerID = "device-b"
	command.Scope.RoleOwnerID = "device-b"
	payload, err := command.CanonicalPayload()
	if err != nil {
		t.Fatal(err)
	}
	command.Signature = coordination.CommandSignature{KeyID: "device-a", Value: initiator.sign(t, payload)}
	_, err = rt.CrossDevice.Dispatch(t.Context(), devicemesh.CrossDeviceInvocation{Command: command, RuntimeType: "internal", Handler: "ui.navigate"})
	if !errors.Is(err, coordination.ErrRemoteCommandUnauthorized) {
		t.Fatalf("统筹设备 Owner 变化后命令必须被授权拒绝: %v", err)
	}
}

func TestCrossDeviceGateSyncSurfacesRegistersProductionTargets(t *testing.T) {
	rt, _, _, _ := crossDeviceSetup(t)
	if err := rt.CrossDevice.SyncSurfaces(t.Context(), "core"); err != nil {
		t.Fatalf("生产 surface 同步失败: %v", err)
	}
	targets, err := rt.CrossDevice.Surfaces.List("device-b")
	if err != nil {
		t.Fatalf("生产 surface 注册失败: %v", err)
	}
	kinds := map[coordination.SurfaceKind]bool{}
	for _, target := range targets {
		kinds[target.Surface] = true
		if target.ProtocolVersion != devicemesh.CrossDeviceProtocolVersion {
			t.Fatalf("surface 协议版本不符: %+v", target)
		}
	}
	if !kinds[coordination.SurfaceElectron] || !kinds[coordination.SurfaceWeb] {
		t.Fatalf("桌面 OS 必须同时登记 Electron/Web 候选 surface: %+v", targets)
	}
}
