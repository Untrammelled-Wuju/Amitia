//go:build rsi_tristage

package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrStageInvalid           = errors.New("execution: invocation stage input invalid")
	ErrStageDuplicate         = errors.New("execution: invocation already recorded")
	ErrStageUnknownInvocation = errors.New("execution: invocation is not known")
	ErrStageReceiptMissing    = errors.New("execution: receipt has not been recorded")
	ErrStageDuplicateReceipt  = errors.New("execution: receipt already recorded")
	ErrStageAlreadyVerified   = errors.New("execution: invocation already verified")
	ErrStageVerifyMismatch    = errors.New("execution: verified output does not match the receipt")
)

type ReceiptStatus string

const (
	ReceiptSucceeded ReceiptStatus = "succeeded"
	ReceiptFailed    ReceiptStatus = "failed"
)

func validReceiptStatus(status ReceiptStatus) bool {
	return status == ReceiptSucceeded || status == ReceiptFailed
}

type StageInvocation struct {
	ID           string
	CapabilityID string
	InputHash    string
	SideEffect   string
	Attempt      int
}

type StageReceipt struct {
	InvocationID    string
	OutputHash      string
	Status          ReceiptStatus
	ErrorCode       string
	SideEffectCount int
	RecordedAt      time.Time
}

func ReceiptHash(receipt StageReceipt) string {
	parts := []string{
		receipt.InvocationID,
		receipt.OutputHash,
		string(receipt.Status),
		receipt.ErrorCode,
		fmt.Sprintf("%d", receipt.SideEffectCount),
		receipt.RecordedAt.UTC().Format(time.RFC3339Nano),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

type StageVerify struct {
	InvocationID string
	ReceiptHash  string
	OutputHash   string
	Match        bool
	Verified     bool
	Reason       string
	CheckedAt    time.Time
}

type StageRecord struct {
	Invocation StageInvocation
	Receipt    StageReceipt
	Verify     StageVerify
	State      string
}

type StageLedger struct {
	mu      sync.Mutex
	records map[string]*StageRecord
	now     func() time.Time
}

func NewStageLedger() *StageLedger {
	return &StageLedger{records: make(map[string]*StageRecord), now: time.Now}
}

func hashBytes(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func (l *StageLedger) Invoke(ctx context.Context, invocation StageInvocation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(invocation.ID) == "" || strings.TrimSpace(invocation.CapabilityID) == "" || strings.TrimSpace(invocation.InputHash) == "" {
		return fmt.Errorf("%w: id, capability or input hash is empty", ErrStageInvalid)
	}
	if invocation.Attempt < 0 {
		return fmt.Errorf("%w: attempt=%d", ErrStageInvalid, invocation.Attempt)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.records[invocation.ID]; exists {
		return fmt.Errorf("%w: id=%s", ErrStageDuplicate, invocation.ID)
	}
	l.records[invocation.ID] = &StageRecord{Invocation: invocation, State: "invoked"}
	return nil
}

func (l *StageLedger) RecordReceipt(ctx context.Context, receipt StageReceipt) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.TrimSpace(receipt.InvocationID) == "" || strings.TrimSpace(receipt.OutputHash) == "" {
		return "", fmt.Errorf("%w: invocation id or output hash is empty", ErrStageInvalid)
	}
	if !validReceiptStatus(receipt.Status) {
		return "", fmt.Errorf("%w: status=%q", ErrStageInvalid, receipt.Status)
	}
	if receipt.SideEffectCount < 0 {
		return "", fmt.Errorf("%w: side effect count=%d", ErrStageInvalid, receipt.SideEffectCount)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	record, found := l.records[receipt.InvocationID]
	if !found {
		return "", fmt.Errorf("%w: id=%s", ErrStageUnknownInvocation, receipt.InvocationID)
	}
	if record.State != "invoked" {
		return "", fmt.Errorf("%w: id=%s state=%s", ErrStageDuplicateReceipt, receipt.InvocationID, record.State)
	}
	if receipt.RecordedAt.IsZero() {
		receipt.RecordedAt = l.now().UTC()
	}
	record.Receipt = receipt
	record.State = "receipted"
	return ReceiptHash(receipt), nil
}

func (l *StageLedger) Verify(ctx context.Context, invocationID string, output []byte) (StageVerify, error) {
	verdict := StageVerify{InvocationID: invocationID}
	if err := ctx.Err(); err != nil {
		return verdict, err
	}
	if strings.TrimSpace(invocationID) == "" {
		return verdict, fmt.Errorf("%w: invocation id is empty", ErrStageInvalid)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	record, found := l.records[invocationID]
	if !found {
		return verdict, fmt.Errorf("%w: id=%s", ErrStageUnknownInvocation, invocationID)
	}
	if record.State == "invoked" {
		return verdict, fmt.Errorf("%w: id=%s", ErrStageReceiptMissing, invocationID)
	}
	if record.State == "verified" {
		return verdict, fmt.Errorf("%w: id=%s", ErrStageAlreadyVerified, invocationID)
	}
	actual := hashBytes(output)
	verdict.ReceiptHash = ReceiptHash(record.Receipt)
	verdict.OutputHash = actual
	verdict.Match = actual == record.Receipt.OutputHash
	verdict.CheckedAt = l.now().UTC()
	if !verdict.Match {
		verdict.Verified = false
		verdict.Reason = "output hash does not match the receipt"
		return verdict, fmt.Errorf("%w: id=%s expected=%s actual=%s", ErrStageVerifyMismatch, invocationID, record.Receipt.OutputHash, actual)
	}
	if record.Receipt.Status != ReceiptSucceeded {
		verdict.Verified = false
		verdict.Reason = "receipt reports " + string(record.Receipt.Status)
	} else {
		verdict.Verified = true
		verdict.Reason = "output matches a succeeded receipt"
	}
	record.Verify = verdict
	record.State = "verified"
	return verdict, nil
}

func (l *StageLedger) Stage(invocationID string) (StageRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, found := l.records[invocationID]
	if !found {
		return StageRecord{}, false
	}
	return *record, true
}

func (l *StageLedger) Invocations() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	ids := make([]string, 0, len(l.records))
	for id := range l.records {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
