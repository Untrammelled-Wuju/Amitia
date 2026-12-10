package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
	protocol "github.com/u-ai/backend/internal/deviceruntime/protocol"
)

func newCrossDeviceReceiptSigner(t *testing.T) (ed25519.PublicKey, func([]byte) (string, error)) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return public, func(data []byte) (string, error) {
		return base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, data)), nil
	}
}

func crossDeviceReceiptTestClient(sign func([]byte) (string, error)) *MeshClient {
	return &MeshClient{conf: MeshClientConfig{
		Identity:    &LocalIdentity{DeviceID: "dev_target", RuntimeID: "rt_target"},
		SignReceipt: sign,
	}}
}

func crossDeviceReceiptTestInvoke() protocol.RuntimeInvokePayload {
	return protocol.RuntimeInvokePayload{
		InvocationID:         "operation-1",
		RuntimeType:          coordination.CrossDeviceRuntimeType,
		Handler:              "ui.navigate",
		DeviceID:             "dev_target",
		RuntimeID:            "rt_target",
		RuntimeSessionID:     "session-target",
		ConnectionGeneration: 3,
	}
}

func decodeSignedReceiptProof(t *testing.T, proof string) []byte {
	t.Helper()
	raw := strings.TrimSpace(proof)
	if !strings.HasPrefix(raw, coordination.CrossDeviceSignaturePrefix) {
		t.Fatalf("回执签名缺少前缀: %q", proof)
	}
	signature, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, coordination.CrossDeviceSignaturePrefix))
	if err != nil {
		t.Fatal(err)
	}
	return signature
}

func TestCrossDeviceReceiptResultSignsSuccessOutcome(t *testing.T) {
	public, sign := newCrossDeviceReceiptSigner(t)
	client := crossDeviceReceiptTestClient(sign)
	invoke := crossDeviceReceiptTestInvoke()
	handlerResult := json.RawMessage(`{"route":"/page"}`)

	out := client.crossDeviceReceiptResult(invoke, &protocol.RuntimeResultPayload{Result: handlerResult}, nil, "", false)

	if out.InvocationID != invoke.InvocationID || out.Status != crossDeviceOutcomeStatusOK {
		t.Fatalf("成功信封元数据不符: %+v", out)
	}
	var envelope coordination.CrossDeviceResultEnvelope
	if err := json.Unmarshal(out.Result, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Status != crossDeviceOutcomeStatusOK || string(envelope.Result) != string(handlerResult) {
		t.Fatalf("成功信封内容不符: %+v", envelope)
	}
	if envelope.Error != nil {
		t.Fatalf("成功不得携带错误: %+v", envelope.Error)
	}
	receipt := envelope.Receipt
	if receipt == nil {
		t.Fatal("成功必须签发回执")
	}
	if receipt.DeviceID != "dev_target" || receipt.SessionID != "session-target" || receipt.ReceiptID == "" || receipt.Digest == "" {
		t.Fatalf("回执字段口径不符: %+v", receipt)
	}
	if receipt.Digest != crossDeviceOutcomeDigest(handlerResult, nil) {
		t.Fatalf("成功摘要口径不符: %s", receipt.Digest)
	}
	signature := decodeSignedReceiptProof(t, receipt.Proof)
	if !ed25519.Verify(public, []byte(receipt.ProofPayload(invoke.InvocationID)), signature) {
		t.Fatal("目标端成功回执验签失败")
	}
}

func TestCrossDeviceReceiptResultSignsFailureOutcomeWithOriginalError(t *testing.T) {
	public, sign := newCrossDeviceReceiptSigner(t)
	client := crossDeviceReceiptTestClient(sign)
	invoke := crossDeviceReceiptTestInvoke()
	original := errors.New("设备写入失败: disk full")

	out := client.crossDeviceReceiptResult(invoke, nil, original, "device.write_failed", false)

	var envelope coordination.CrossDeviceResultEnvelope
	if err := json.Unmarshal(out.Result, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Status != crossDeviceOutcomeStatusError {
		t.Fatalf("失败状态不符: %+v", envelope)
	}
	if envelope.Error == nil || envelope.Error.Message != original.Error() || envelope.Error.Code != "device.write_failed" {
		t.Fatalf("失败原文未透传: %+v", envelope.Error)
	}
	receipt := envelope.Receipt
	if receipt == nil {
		t.Fatal("失败也必须签发回执")
	}
	if receipt.Digest != crossDeviceOutcomeDigest(nil, original) {
		t.Fatalf("失败摘要口径不符: %s", receipt.Digest)
	}
	signature := decodeSignedReceiptProof(t, receipt.Proof)
	if !ed25519.Verify(public, []byte(receipt.ProofPayload(invoke.InvocationID)), signature) {
		t.Fatal("目标端失败回执验签失败")
	}
}

func TestCrossDeviceReceiptResultNeverForgesWithoutSigner(t *testing.T) {
	client := crossDeviceReceiptTestClient(nil)
	invoke := crossDeviceReceiptTestInvoke()

	out := client.crossDeviceReceiptResult(invoke, &protocol.RuntimeResultPayload{Result: json.RawMessage(`{}`)}, nil, "", false)

	var envelope coordination.CrossDeviceResultEnvelope
	if err := json.Unmarshal(out.Result, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Receipt != nil {
		t.Fatalf("缺少签名能力时不得伪造回执: %+v", envelope.Receipt)
	}
	if envelope.Status != crossDeviceOutcomeStatusOK {
		t.Fatalf("缺签名不得吞掉执行结果: %+v", envelope)
	}
}

func TestCrossDeviceRuntimeInvokeDetection(t *testing.T) {
	invoke := crossDeviceReceiptTestInvoke()
	if !isCrossDeviceRuntimeInvoke(invoke) {
		t.Fatal("跨设备运行时标记必须被识别")
	}
	invoke.RuntimeType = "internal"
	if isCrossDeviceRuntimeInvoke(invoke) {
		t.Fatal("普通内部调用不得被当作跨设备命令")
	}
}
