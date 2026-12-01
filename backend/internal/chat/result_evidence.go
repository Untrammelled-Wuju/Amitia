//go:build rsi_echo

package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrEchoInvalid     = errors.New("chat: result echo invalid")
	ErrEchoHashMismatch = errors.New("chat: result echo output does not match the receipt")
	ErrEchoUnverified  = errors.New("chat: result echo has no verified receipt")
)

type EchoInvocation struct {
	ID           string
	CapabilityID string
	InputHash    string
}

type EchoReceipt struct {
	InvocationID string
	OutputHash   string
	Status       string
	RecordedAt   time.Time
}

type EchoVerify struct {
	ReceiptHash string
	OutputHash  string
	Match       bool
	Verified    bool
	CheckedAt   time.Time
}

type ResultEcho struct {
	Invocation EchoInvocation
	Receipt    EchoReceipt
	Verify     EchoVerify
	Output     []byte
}

func EchoHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func EchoReceiptHash(receipt EchoReceipt) string {
	parts := []string{receipt.InvocationID, receipt.OutputHash, receipt.Status, receipt.RecordedAt.UTC().Format(time.RFC3339Nano)}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

func NewResultEcho(ctx context.Context, invocation EchoInvocation, receipt EchoReceipt, output []byte, now time.Time) (ResultEcho, error) {
	echo := ResultEcho{Invocation: invocation, Receipt: receipt, Output: append([]byte(nil), output...)}
	if err := ctx.Err(); err != nil {
		return echo, err
	}
	if strings.TrimSpace(invocation.ID) == "" || strings.TrimSpace(invocation.CapabilityID) == "" || strings.TrimSpace(invocation.InputHash) == "" {
		return echo, fmt.Errorf("%w: invocation id, capability or input hash is empty", ErrEchoInvalid)
	}
	if strings.TrimSpace(receipt.InvocationID) == "" || strings.TrimSpace(receipt.OutputHash) == "" {
		return echo, fmt.Errorf("%w: receipt invocation id or output hash is empty", ErrEchoInvalid)
	}
	if receipt.Status != "succeeded" && receipt.Status != "failed" {
		return echo, fmt.Errorf("%w: receipt status=%q", ErrEchoInvalid, receipt.Status)
	}
	if receipt.InvocationID != invocation.ID {
		return echo, fmt.Errorf("%w: receipt invocation=%q invocation=%q", ErrEchoInvalid, receipt.InvocationID, invocation.ID)
	}
	if receipt.RecordedAt.IsZero() {
		receipt.RecordedAt = now.UTC()
		echo.Receipt = receipt
	}
	actual := EchoHash(output)
	echo.Verify = EchoVerify{
		ReceiptHash: EchoReceiptHash(receipt),
		OutputHash:  actual,
		CheckedAt:   now.UTC(),
	}
	if actual != receipt.OutputHash {
		echo.Verify.Match = false
		echo.Verify.Verified = false
		return echo, fmt.Errorf("%w: invocation=%q expected=%s actual=%s", ErrEchoHashMismatch, invocation.ID, receipt.OutputHash, actual)
	}
	echo.Verify.Match = true
	echo.Verify.Verified = receipt.Status == "succeeded"
	return echo, nil
}

func ValidateResultEcho(echo ResultEcho) error {
	if strings.TrimSpace(echo.Invocation.ID) == "" || strings.TrimSpace(echo.Invocation.CapabilityID) == "" {
		return fmt.Errorf("%w: invocation identity is incomplete", ErrEchoInvalid)
	}
	if strings.TrimSpace(echo.Receipt.OutputHash) == "" || strings.TrimSpace(echo.Verify.ReceiptHash) == "" {
		return fmt.Errorf("%w: receipt or verify hash is empty", ErrEchoInvalid)
	}
	if echo.Verify.CheckedAt.IsZero() {
		return fmt.Errorf("%w: verify was never checked", ErrEchoUnverified)
	}
	if EchoReceiptHash(echo.Receipt) != echo.Verify.ReceiptHash {
		return fmt.Errorf("%w: receipt hash mismatch", ErrEchoInvalid)
	}
	if !echo.Verify.Match || !echo.Verify.Verified {
		return fmt.Errorf("%w: match=%v verified=%v", ErrEchoUnverified, echo.Verify.Match, echo.Verify.Verified)
	}
	return nil
}

func EchoFields(echo ResultEcho) map[string]interface{} {
	return map[string]interface{}{
		"invocationId": echo.Invocation.ID,
		"capabilityId": echo.Invocation.CapabilityID,
		"inputHash":    echo.Invocation.InputHash,
		"outputHash":   echo.Receipt.OutputHash,
		"receiptHash":  echo.Verify.ReceiptHash,
		"verified":     echo.Verify.Verified,
		"checkedAt":    echo.Verify.CheckedAt,
	}
}

func EchoSettingRead(ctx context.Context, invocationID, key, value string, now time.Time) (ResultEcho, error) {
	if strings.TrimSpace(key) == "" {
		return ResultEcho{}, fmt.Errorf("%w: setting key is empty", ErrEchoInvalid)
	}
	output := []byte(key + "=" + value)
	invocation := EchoInvocation{ID: invocationID, CapabilityID: "setting.read", InputHash: EchoHash([]byte(key))}
	receipt := EchoReceipt{InvocationID: invocationID, OutputHash: EchoHash(output), Status: "succeeded", RecordedAt: now.UTC()}
	return NewResultEcho(ctx, invocation, receipt, output, now)
}
