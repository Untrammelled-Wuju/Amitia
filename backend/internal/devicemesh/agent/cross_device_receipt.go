package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/u-ai/backend/internal/devicemesh/coordination"
	protocol "github.com/u-ai/backend/internal/deviceruntime/protocol"
)

const (
	crossDeviceOutcomeStatusOK    = "ok"
	crossDeviceOutcomeStatusError = "error"
)

// isCrossDeviceRuntimeInvoke 判断该次网格调用是否由跨设备统筹闸门发起。
func isCrossDeviceRuntimeInvoke(invoke protocol.RuntimeInvokePayload) bool {
	return invoke.RuntimeType == coordination.CrossDeviceRuntimeType
}

// crossDeviceOutcomeDigest 计算执行结果摘要：失败时覆盖原始错误原文，成功时覆盖处理器原始输出。
func crossDeviceOutcomeDigest(result json.RawMessage, execErr error) string {
	hash := sha256.New()
	if execErr != nil {
		_, _ = hash.Write([]byte("error\x00"))
		_, _ = hash.Write([]byte(execErr.Error()))
	} else {
		_, _ = hash.Write(result)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// crossDeviceReceiptResult 把目标端执行结果（成功或失败）包装成带签名回执的统一信封。
// 签名不可用时不得伪造回执：省略 receipt 并记录原始原因，由发起端按缺回执 fail-closed。
func (c *MeshClient) crossDeviceReceiptResult(invoke protocol.RuntimeInvokePayload, result *protocol.RuntimeResultPayload, execErr error, code string, retryable bool) *protocol.RuntimeResultPayload {
	envelope := coordination.CrossDeviceResultEnvelope{Status: crossDeviceOutcomeStatusOK}
	if result != nil {
		envelope.Result = result.Result
	}
	if execErr != nil {
		envelope.Status = crossDeviceOutcomeStatusError
		envelope.Error = &coordination.CrossDeviceError{Code: code, Message: execErr.Error(), Retryable: retryable}
	}
	deviceID := ""
	if c.conf.Identity != nil {
		deviceID = c.conf.Identity.DeviceID.String()
	}
	receipt := coordination.AckExecutionReceipt{
		DeviceID:   deviceID,
		SessionID:  invoke.RuntimeSessionID.String(),
		ReceiptID:  uuid.NewString(),
		Digest:     crossDeviceOutcomeDigest(envelope.Result, execErr),
		ObservedAt: time.Now().UTC(),
	}
	if c.conf.SignReceipt == nil {
		log.Printf("devicemesh: agent: cross-device receipt signing unavailable invocation=%s device=%s", invoke.InvocationID, deviceID)
	} else {
		proof, err := receipt.SignReceiptProof(invoke.InvocationID, c.conf.SignReceipt)
		if err != nil {
			log.Printf("devicemesh: agent: cross-device receipt signing failed invocation=%s device=%s: %v", invoke.InvocationID, deviceID, err)
		} else {
			receipt.Proof = proof
			envelope.Receipt = &receipt
		}
	}
	payload, err := json.Marshal(envelope)
	if err != nil {
		log.Printf("devicemesh: agent: cross-device receipt envelope encode failed invocation=%s: %v", invoke.InvocationID, err)
		payload = json.RawMessage(`{"status":"error"}`)
	}
	return &protocol.RuntimeResultPayload{
		InvocationID:         invoke.InvocationID,
		RuntimeSessionID:     invoke.RuntimeSessionID,
		ConnectionGeneration: invoke.ConnectionGeneration,
		DeviceID:             invoke.DeviceID,
		RuntimeID:            invoke.RuntimeID,
		Status:               envelope.Status,
		IdempotencyKey:       invoke.IdempotencyKey,
		FencingToken:         invoke.FencingToken,
		Result:               payload,
		CompletedAt:          time.Now().UTC(),
	}
}
