package devicemesh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/glebarez/sqlite"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	"github.com/u-ai/backend/internal/devicemesh/server"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

const settleApprovalSchema = `CREATE TABLE IF NOT EXISTS kernel_device_pairing_approvals (
	request_id TEXT PRIMARY KEY, offer_id TEXT NOT NULL, space_id TEXT NOT NULL,
	device_id TEXT NOT NULL, runtime_id TEXT NOT NULL, platform TEXT NOT NULL, label TEXT NOT NULL,
	public_key TEXT NOT NULL, state TEXT NOT NULL, revision INTEGER NOT NULL,
	created_at TEXT NOT NULL, decided_at TEXT, UNIQUE(offer_id, device_id))`

type settleIdentities struct {
	target    ed25519.PrivateKey
	initiator ed25519.PrivateKey
}

func newSettleIdentities(t *testing.T) settleIdentities {
	t.Helper()
	_, target, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, initiator, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return settleIdentities{target: target, initiator: initiator}
}

func (i settleIdentities) encoded(public ed25519.PublicKey) string {
	return base64.RawURLEncoding.EncodeToString(public)
}

func newSettleGate(t *testing.T) (*CrossDeviceGate, *sql.DB, settleIdentities) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "settle.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := EnsureSchema(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), settleApprovalSchema); err != nil {
		t.Fatal(err)
	}
	identities := newSettleIdentities(t)
	targetPublic := identities.target.Public().(ed25519.PublicKey)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO kernel_device_pairing_approvals(request_id,offer_id,space_id,device_id,runtime_id,platform,label,public_key,state,revision,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		"request-b", "offer-b", "core", "device-b", "runtime-b", "test", "test", identities.encoded(targetPublic), "approved", 1, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{
		DB:                 db,
		Coordination:       coordination.NewService(db),
		Hub:                server.NewConnectionHub(),
		PendingInvocations: capability.NewPendingInvocationManager(),
		LocalDeviceID:      "core",
		CoreDeviceID:       "core",
		LocalSpaceID:       "core",
	}
	ack, err := coordination.NewAckStageJournal(t.Context(), db, "cross-device")
	if err != nil {
		t.Fatal(err)
	}
	gate, err := NewCrossDeviceGate(rt, ack)
	if err != nil {
		t.Fatal(err)
	}
	return gate, db, identities
}

func settleTestCommand(commandID string) coordination.RemoteCommand {
	return coordination.RemoteCommand{
		CommandID:      commandID,
		TargetDeviceID: "device-b",
		Revision:       7,
		Deadline:       time.Now().Add(time.Hour),
		Scope:          coordination.ExecutionScope{SpaceID: "core", CoreID: "core", TargetDeviceID: "device-b"},
	}
}

func signSettleReceipt(t *testing.T, private ed25519.PrivateKey, operationID string, receipt coordination.AckExecutionReceipt) coordination.AckExecutionReceipt {
	t.Helper()
	proof, err := receipt.SignReceiptProof(operationID, func(data []byte) (string, error) {
		return base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, data)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt.Proof = proof
	return receipt
}

func settleEnvelopeBytes(t *testing.T, envelope coordination.CrossDeviceResultEnvelope) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSettleReceiptAcceptsTargetSignedEnvelope(t *testing.T) {
	gate, _, identities := newSettleGate(t)
	command := settleTestCommand("op-settle-success")
	ctx := t.Context()
	if _, err := gate.Ack.Accept(ctx, coordination.AckRequest{OperationID: command.CommandID, SpaceID: "core", TargetDeviceID: "device-b", Revision: command.Revision}); err != nil {
		t.Fatal(err)
	}
	receipt := signSettleReceipt(t, identities.target, command.CommandID, coordination.AckExecutionReceipt{
		DeviceID: "device-b", SessionID: "session-target", ReceiptID: "receipt-success", Digest: "digest-success", Revision: 0,
	})
	result := capability.UnifiedToolResult{Structured: settleEnvelopeBytes(t, coordination.CrossDeviceResultEnvelope{
		Receipt: &receipt, Status: "ok", Result: json.RawMessage(`{"route":"/page"}`),
	})}

	out, err := gate.settleReceipt(ctx, command, "session-target", result, nil)
	if err != nil {
		t.Fatalf("目标端签名回执必须受理: %v", err)
	}
	if string(out.Structured) != string(result.Structured) {
		t.Fatalf("成功结果不得改写: %s", out.Structured)
	}
	record, err := gate.Ack.Record(ctx, command.CommandID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Stage != coordination.AckExecuted || record.ReceiptID != receipt.ReceiptID || record.ResultDigest != receipt.Digest {
		t.Fatalf("执行登记不符: %+v", record)
	}
	if record.Channel != "device-mesh" || record.CommandID != command.CommandID {
		t.Fatalf("传输确认未落账: %+v", record)
	}
}

func TestSettleReceiptReturnsOriginalFailureWithReceipt(t *testing.T) {
	gate, _, identities := newSettleGate(t)
	command := settleTestCommand("op-settle-failure")
	ctx := t.Context()
	if _, err := gate.Ack.Accept(ctx, coordination.AckRequest{OperationID: command.CommandID, SpaceID: "core", TargetDeviceID: "device-b", Revision: command.Revision}); err != nil {
		t.Fatal(err)
	}
	original := "设备写入失败: disk full"
	receipt := signSettleReceipt(t, identities.target, command.CommandID, coordination.AckExecutionReceipt{
		DeviceID: "device-b", SessionID: "session-target", ReceiptID: "receipt-failure", Digest: "digest-failure", Revision: 0,
	})
	result := capability.UnifiedToolResult{Structured: settleEnvelopeBytes(t, coordination.CrossDeviceResultEnvelope{
		Receipt: &receipt,
		Status:  "error",
		Error:   &coordination.CrossDeviceError{Code: "device.write_failed", Message: original, Retryable: false},
	})}

	_, err := gate.settleReceipt(ctx, command, "session-target", result, nil)
	var remote *CrossDeviceRemoteError
	if !errors.As(err, &remote) {
		t.Fatalf("目标端失败原文必须以跨设备错误返回: %v", err)
	}
	if remote.Message != original || remote.Code != "device.write_failed" {
		t.Fatalf("失败原文或编码被改写: %+v", remote)
	}
	record, recordErr := gate.Ack.Record(ctx, command.CommandID)
	if recordErr != nil {
		t.Fatal(recordErr)
	}
	if record.Stage != coordination.AckExecuted {
		t.Fatalf("已签发回执的失败也必须登记为 executed: %+v", record)
	}
}

func TestSettleReceiptRejectsForgedReceipt(t *testing.T) {
	gate, _, identities := newSettleGate(t)
	command := settleTestCommand("op-settle-forged")
	ctx := t.Context()
	if _, err := gate.Ack.Accept(ctx, coordination.AckRequest{OperationID: command.CommandID, SpaceID: "core", TargetDeviceID: "device-b", Revision: command.Revision}); err != nil {
		t.Fatal(err)
	}
	forged := signSettleReceipt(t, identities.initiator, command.CommandID, coordination.AckExecutionReceipt{
		DeviceID: "device-b", SessionID: "session-target", ReceiptID: "receipt-forged", Digest: "digest-forged", Revision: 0,
	})
	result := capability.UnifiedToolResult{Structured: settleEnvelopeBytes(t, coordination.CrossDeviceResultEnvelope{Receipt: &forged, Status: "ok"})}

	if _, err := gate.settleReceipt(ctx, command, "session-target", result, nil); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("非目标端签名回执必须拒绝: %v", err)
	}
	record, recordErr := gate.Ack.Record(ctx, command.CommandID)
	if recordErr != nil {
		t.Fatal(recordErr)
	}
	if record.Stage == coordination.AckExecuted {
		t.Fatalf("伪造回执不得登记执行: %+v", record)
	}
}

func TestSettleReceiptFailClosedMarksUnknown(t *testing.T) {
	gate, _, _ := newSettleGate(t)
	if !gate.RequireReceipt {
		t.Fatal("生产闸门必须默认要求目标端回执")
	}
	command := settleTestCommand("op-settle-missing")
	ctx := t.Context()
	if _, err := gate.Ack.Accept(ctx, coordination.AckRequest{OperationID: command.CommandID, SpaceID: "core", TargetDeviceID: "device-b", Revision: command.Revision}); err != nil {
		t.Fatal(err)
	}
	invokeErr := errors.New("设备调用已发起，但结果尚未确认")

	_, err := gate.settleReceipt(ctx, command, "session-target", capability.UnifiedToolResult{}, invokeErr)
	if !errors.Is(err, coordination.ErrAckEvidence) {
		t.Fatalf("缺回执必须按证据不足拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), invokeErr.Error()) {
		t.Fatalf("缺回执原因必须保留原始错误: %v", err)
	}
	record, recordErr := gate.Ack.Record(ctx, command.CommandID)
	if recordErr != nil {
		t.Fatal(recordErr)
	}
	if record.Stage != coordination.AckUnknown {
		t.Fatalf("缺回执必须落 unknown: %+v", record)
	}
	if !strings.Contains(record.UnknownReason, invokeErr.Error()) {
		t.Fatalf("unknown 原因必须记录阻塞原文: %+v", record)
	}
}

func TestSettleReceiptRejectsForeignSession(t *testing.T) {
	gate, _, identities := newSettleGate(t)
	command := settleTestCommand("op-settle-session")
	ctx := t.Context()
	if _, err := gate.Ack.Accept(ctx, coordination.AckRequest{OperationID: command.CommandID, SpaceID: "core", TargetDeviceID: "device-b", Revision: command.Revision}); err != nil {
		t.Fatal(err)
	}
	receipt := signSettleReceipt(t, identities.target, command.CommandID, coordination.AckExecutionReceipt{
		DeviceID: "device-b", SessionID: "session-forged", ReceiptID: "receipt-session", Digest: "digest-session", Revision: 0,
	})
	result := capability.UnifiedToolResult{Structured: settleEnvelopeBytes(t, coordination.CrossDeviceResultEnvelope{Receipt: &receipt, Status: "ok"})}

	if _, err := gate.settleReceipt(ctx, command, "session-target", result, nil); !errors.Is(err, coordination.ErrAckConflict) {
		t.Fatalf("回执会话与目标连接不一致必须拒绝: %v", err)
	}
	record, recordErr := gate.Ack.Record(ctx, command.CommandID)
	if recordErr != nil {
		t.Fatal(recordErr)
	}
	if record.Stage == coordination.AckExecuted {
		t.Fatalf("会话不符不得登记执行: %+v", record)
	}
}

func TestCrossDeviceOperationIDContextBinding(t *testing.T) {
	ctx := withCrossDeviceOperationID(context.Background(), "  op-context  ")
	if got := crossDeviceInvocationID(ctx, "fallback"); got != "op-context" {
		t.Fatalf("跨设备调用必须复用 ACK operationId: %q", got)
	}
	if got := crossDeviceInvocationID(context.Background(), "fallback"); got != "fallback" {
		t.Fatalf("缺少上下文时必须保留兜底 invocationId: %q", got)
	}
}
