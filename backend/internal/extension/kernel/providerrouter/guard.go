package providerrouter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

// dispatchRequestFingerprint 计算一次派发请求的确定性指纹：service、契约哈希、
// 作用域键、声明范围与规范化后的 input 任一不同，指纹就不同。指纹是幂等键冲突
// 校验的唯一依据，必须由 Router 计算，不接受调用方传入。
func dispatchRequestFingerprint(req DispatchRequest, serviceID string) (string, error) {
	input := append(json.RawMessage(nil), req.Input...)
	if len(strings.TrimSpace(string(input))) == 0 {
		input = json.RawMessage(`null`)
	}
	canonical, err := plugincontract.CanonicalizeJSONValue(input)
	if err != nil {
		return "", fmt.Errorf("providerrouter: 规范化派发输入失败: %w", err)
	}
	payload := struct {
		ServiceID    string `json:"serviceId"`
		ContractHash string `json:"contractHash"`
		ScopeKey     string `json:"scopeKey"`
		Scope        string `json:"scope"`
		InputDigest  string `json:"inputDigest"`
	}{
		ServiceID:    strings.TrimSpace(serviceID),
		ContractHash: strings.TrimSpace(req.ContractHash),
		ScopeKey:     strings.TrimSpace(req.ScopeKey),
		Scope:        strings.TrimSpace(string(req.Scope)),
		InputDigest:  sha256Hex(canonical),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("providerrouter: 编码派发请求指纹失败: %w", err)
	}
	return sha256Hex(encoded), nil
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// effectiveReadOnly 只收紧不放宽：调用方声称只读还不够，必须存在可信装配注入的
// 只读声明才能启用只读语义。没有任何可信声明时一律按有副作用处理（fail-closed）。
func (r *Router) effectiveReadOnly(ctx context.Context, req DispatchRequest, serviceID string) bool {
	if !req.ReadOnly {
		return false
	}
	if r == nil || r.readOnlyOf == nil {
		return false
	}
	return r.readOnlyOf(ctx, serviceID)
}

// fingerprintConflict 比较既有回执与新请求指纹，返回空串表示一致；否则返回可读的
// 冲突原因。缺失指纹的历史行无法自证同一调用，同样按冲突拒绝。
func fingerprintConflict(latest Receipt, serviceID, fingerprint string) string {
	if strings.TrimSpace(latest.InputDigest) == "" {
		return "既有回执缺少请求指纹，无法证明与本次调用是同一请求"
	}
	if latest.InputDigest != fingerprint {
		return fmt.Sprintf("请求指纹不一致 stored=%s incoming=%s", latest.InputDigest, fingerprint)
	}
	if latest.ServiceID != serviceID {
		return fmt.Sprintf("服务不一致 stored=%q incoming=%q", latest.ServiceID, serviceID)
	}
	return ""
}
