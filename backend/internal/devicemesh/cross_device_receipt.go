package devicemesh

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

var ErrCrossDeviceIdentityUnavailable = errors.New("跨设备对端身份公钥不可用")

const CrossDeviceSignaturePrefix = coordination.CrossDeviceSignaturePrefix

type deviceIdentityKeySource interface {
	DevicePublicKey(ctx context.Context, device string) (string, error)
}

type sqlDeviceIdentityKeys struct {
	db *sql.DB
}

func (s sqlDeviceIdentityKeys) DevicePublicKey(ctx context.Context, device string) (string, error) {
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT public_key FROM kernel_device_pairing_approvals WHERE device_id=? AND state IN ('approved','completed') ORDER BY created_at DESC LIMIT 1`, device).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: device=%s 没有已批准的设备身份", ErrCrossDeviceIdentityUnavailable, device)
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("%w: device=%s 公钥为空", ErrCrossDeviceIdentityUnavailable, device)
	}
	return key, nil
}

func decodeCrossDeviceSignature(value string) ([]byte, error) {
	raw := strings.TrimSpace(value)
	if !strings.HasPrefix(raw, CrossDeviceSignaturePrefix) {
		return nil, fmt.Errorf("跨设备签名缺少 %q 前缀", CrossDeviceSignaturePrefix)
	}
	signature, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, CrossDeviceSignaturePrefix))
	if err != nil {
		return nil, err
	}
	return signature, nil
}

// SignCrossDeviceReceiptProof 用目标端设备私钥签发回执来源证明。
func SignCrossDeviceReceiptProof(privateKey ed25519.PrivateKey, operationID string, receipt coordination.AckExecutionReceipt) (string, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return "", errors.New("跨设备回执私钥长度非法")
	}
	signature, err := receipt.SignReceiptProof(operationID, func(data []byte) (string, error) {
		return base64.RawURLEncoding.EncodeToString(ed25519.Sign(privateKey, data)), nil
	})
	if err != nil {
		return "", err
	}
	return signature, nil
}

// VerifyCrossDeviceReceiptProof 校验回执确由目标设备身份签发。
func VerifyCrossDeviceReceiptProof(keys deviceIdentityKeySource, operationID string, receipt coordination.AckExecutionReceipt) error {
	if keys == nil {
		return fmt.Errorf("%w: 未配置身份密钥源", ErrCrossDeviceIdentityUnavailable)
	}
	signature, err := decodeCrossDeviceSignature(receipt.Proof)
	if err != nil {
		return err
	}
	publicKeyRaw, err := keys.DevicePublicKey(context.Background(), receipt.DeviceID)
	if err != nil {
		return err
	}
	publicKey, err := base64.RawURLEncoding.DecodeString(publicKeyRaw)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: 公钥编码非法 device=%s", ErrCrossDeviceIdentityUnavailable, receipt.DeviceID)
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(receipt.ProofPayload(operationID)), signature) {
		return fmt.Errorf("跨设备回执签名与目标端证据不一致 device=%s", receipt.DeviceID)
	}
	return nil
}

// NewCrossDeviceReceiptVerifier 返回可注入 AckStageJournal 的来源校验器。
func NewCrossDeviceReceiptVerifier(keys deviceIdentityKeySource) func(operationID string, receipt coordination.AckExecutionReceipt) error {
	return func(operationID string, receipt coordination.AckExecutionReceipt) error {
		return VerifyCrossDeviceReceiptProof(keys, operationID, receipt)
	}
}

// VerifyCrossDeviceCommandSignature 校验跨设备命令由发起设备身份签发。
func VerifyCrossDeviceCommandSignature(keys deviceIdentityKeySource, command coordination.RemoteCommand) error {
	if keys == nil {
		return fmt.Errorf("%w: 未配置身份密钥源", ErrCrossDeviceIdentityUnavailable)
	}
	signature, err := decodeCrossDeviceSignature(command.Signature.Value)
	if err != nil {
		return err
	}
	payload, err := command.CanonicalPayload()
	if err != nil {
		return err
	}
	publicKeyRaw, err := keys.DevicePublicKey(context.Background(), command.Scope.InitiatorDeviceID)
	if err != nil {
		return err
	}
	publicKey, err := base64.RawURLEncoding.DecodeString(publicKeyRaw)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: 公钥编码非法 device=%s", ErrCrossDeviceIdentityUnavailable, command.Scope.InitiatorDeviceID)
	}
	if !ed25519.Verify(ed25519.PublicKey(publicKey), payload, signature) {
		return errors.New("跨设备命令签名与发起端证据不一致")
	}
	return nil
}
