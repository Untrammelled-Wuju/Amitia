package coordination

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrReceiptUnknown    = errors.New("执行回执不存在")
	ErrReceiptDuplicate  = errors.New("操作编号不能重复受理")
	ErrReceiptTransition = errors.New("执行回执状态不能跳转")
	ErrReceiptIncomplete = errors.New("执行回执缺少结果摘要")
	ErrReceiptDigest     = errors.New("执行回执摘要不匹配")
	ErrReceiptCanceled   = errors.New("执行回执已取消")
)

type ExecutionState string

const (
	StateAccepted   ExecutionState = "ACCEPTED"
	StateDispatched ExecutionState = "DISPATCHED"
	StateExecuted   ExecutionState = "EXECUTED"
	StateVerified   ExecutionState = "VERIFIED"
	StateCanceled   ExecutionState = "CANCELED"
)

type ExecutionReceipt struct {
	OperationID  string
	CommandID    string
	DeviceID     string
	Revision     int64
	State        ExecutionState
	ResultDigest string
	Detail       string
	UpdatedAt    time.Time
}

func (r ExecutionReceipt) Verified(expectedDigest string) error {
	if r.State != StateVerified {
		return fmt.Errorf("%w: state=%s", ErrReceiptTransition, r.State)
	}
	if strings.TrimSpace(expectedDigest) == "" || r.ResultDigest != expectedDigest {
		return fmt.Errorf("%w: want=%s got=%s", ErrReceiptDigest, expectedDigest, r.ResultDigest)
	}
	return nil
}

type executionRecord struct {
	receipt ExecutionReceipt
	history []ExecutionState
}

type ExecutionReceiptLedger struct {
	mu      sync.Mutex
	records map[string]*executionRecord
	Now     func() time.Time
}

func (l *ExecutionReceiptLedger) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *ExecutionReceiptLedger) Accept(operationID, commandID, deviceID string, revision int64) (ExecutionReceipt, error) {
	if strings.TrimSpace(operationID) == "" || strings.TrimSpace(commandID) == "" || strings.TrimSpace(deviceID) == "" {
		return ExecutionReceipt{}, fmt.Errorf("%w: operationId/commandId/deviceId 必填", ErrReceiptUnknown)
	}
	if revision <= 0 {
		return ExecutionReceipt{}, fmt.Errorf("%w: revision=%d", ErrReceiptTransition, revision)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.records == nil {
		l.records = make(map[string]*executionRecord)
	}
	if _, exists := l.records[operationID]; exists {
		return ExecutionReceipt{}, fmt.Errorf("%w: %s", ErrReceiptDuplicate, operationID)
	}
	receipt := ExecutionReceipt{
		OperationID: operationID,
		CommandID:   commandID,
		DeviceID:    deviceID,
		Revision:    revision,
		State:       StateAccepted,
		UpdatedAt:   l.now(),
	}
	l.records[operationID] = &executionRecord{receipt: receipt, history: []ExecutionState{StateAccepted}}
	return receipt, nil
}

func (l *ExecutionReceiptLedger) next(operationID string) (*executionRecord, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, exists := l.records[operationID]
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrReceiptUnknown, operationID)
	}
	return record, nil
}

func (l *ExecutionReceiptLedger) Advance(operationID string, next ExecutionState, resultDigest string) (ExecutionReceipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, exists := l.records[operationID]
	if !exists {
		return ExecutionReceipt{}, fmt.Errorf("%w: %s", ErrReceiptUnknown, operationID)
	}
	current := record.receipt.State
	if current == StateVerified {
		return ExecutionReceipt{}, fmt.Errorf("%w: verified is terminal", ErrReceiptTransition)
	}
	if current == StateCanceled {
		return ExecutionReceipt{}, fmt.Errorf("%w: %s", ErrReceiptCanceled, operationID)
	}
	expected := map[ExecutionState]ExecutionState{
		StateAccepted:   StateDispatched,
		StateDispatched: StateExecuted,
		StateExecuted:   StateVerified,
	}
	if expected[current] != next {
		return ExecutionReceipt{}, fmt.Errorf("%w: %s -> %s", ErrReceiptTransition, current, next)
	}
	if next == StateExecuted && strings.TrimSpace(resultDigest) == "" {
		return ExecutionReceipt{}, fmt.Errorf("%w: %s", ErrReceiptIncomplete, operationID)
	}
	if next == StateVerified && strings.TrimSpace(resultDigest) == "" {
		return ExecutionReceipt{}, fmt.Errorf("%w: %s", ErrReceiptIncomplete, operationID)
	}
	record.receipt.State = next
	if next == StateExecuted || next == StateVerified {
		record.receipt.ResultDigest = resultDigest
	}
	record.receipt.UpdatedAt = l.now()
	record.history = append(record.history, next)
	return record.receipt, nil
}

func (l *ExecutionReceiptLedger) TransportSucceeded(operationID string) (ExecutionReceipt, error) {
	record, err := l.next(operationID)
	if err != nil {
		return ExecutionReceipt{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	record.receipt.Detail = "transport acknowledged; execution not confirmed"
	record.receipt.UpdatedAt = l.now()
	return record.receipt, nil
}

func (l *ExecutionReceiptLedger) Cancel(operationID, reason string) (ExecutionReceipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, exists := l.records[operationID]
	if !exists {
		return ExecutionReceipt{}, fmt.Errorf("%w: %s", ErrReceiptUnknown, operationID)
	}
	if record.receipt.State == StateVerified {
		return ExecutionReceipt{}, fmt.Errorf("%w: verified cannot be canceled", ErrReceiptTransition)
	}
	record.receipt.State = StateCanceled
	record.receipt.Detail = reason
	record.receipt.UpdatedAt = l.now()
	record.history = append(record.history, StateCanceled)
	return record.receipt, nil
}

func (l *ExecutionReceiptLedger) Receipt(operationID string) (ExecutionReceipt, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, exists := l.records[operationID]
	if !exists {
		return ExecutionReceipt{}, false
	}
	return record.receipt, true
}

func (l *ExecutionReceiptLedger) History(operationID string) ([]ExecutionState, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, exists := l.records[operationID]
	if !exists {
		return nil, false
	}
	history := make([]ExecutionState, len(record.history))
	copy(history, record.history)
	return history, true
}
