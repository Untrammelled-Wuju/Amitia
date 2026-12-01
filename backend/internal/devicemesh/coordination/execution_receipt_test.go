package coordination

import (
	"errors"
	"testing"
	"time"
)

func receiptLedger() *ExecutionReceiptLedger {
	return &ExecutionReceiptLedger{Now: func() time.Time { return time.Date(2029, 12, 31, 0, 0, 0, 0, time.UTC) }}
}

func acceptOne(t *testing.T, ledger *ExecutionReceiptLedger) ExecutionReceipt {
	t.Helper()
	receipt, err := ledger.Accept("op-1", "command-1", "device-b", 4)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestExecutionReceiptAccept(t *testing.T) {
	receipt := acceptOne(t, receiptLedger())
	if receipt.State != StateAccepted || receipt.OperationID != "op-1" || receipt.DeviceID != "device-b" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
}

func TestExecutionReceiptDuplicateRejected(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	_, err := ledger.Accept("op-1", "command-2", "device-c", 5)
	if !errors.Is(err, ErrReceiptDuplicate) {
		t.Fatalf("want duplicate, got %v", err)
	}
}

func TestExecutionReceiptMissingFields(t *testing.T) {
	ledger := receiptLedger()
	if _, err := ledger.Accept(" ", "command-1", "device-b", 1); !errors.Is(err, ErrReceiptUnknown) {
		t.Fatalf("want unknown/invalid, got %v", err)
	}
	if _, err := ledger.Accept("op-1", "command-1", "device-b", 0); !errors.Is(err, ErrReceiptTransition) {
		t.Fatalf("want transition error, got %v", err)
	}
}

func TestExecutionReceiptForwardTransitions(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	if receipt, err := ledger.Advance("op-1", StateDispatched, ""); err != nil || receipt.State != StateDispatched {
		t.Fatalf("dispatch failed: %+v %v", receipt, err)
	}
	if receipt, err := ledger.Advance("op-1", StateExecuted, "digest-result"); err != nil || receipt.State != StateExecuted {
		t.Fatalf("execute failed: %+v %v", receipt, err)
	}
	if receipt, err := ledger.Advance("op-1", StateVerified, "digest-result"); err != nil || receipt.State != StateVerified {
		t.Fatalf("verify failed: %+v %v", receipt, err)
	}
}

func TestExecutionReceiptSkipRejected(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	if _, err := ledger.Advance("op-1", StateExecuted, "digest"); !errors.Is(err, ErrReceiptTransition) {
		t.Fatalf("want transition error, got %v", err)
	}
}

func TestExecutionReceiptExecutedNeedsDigest(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	if _, err := ledger.Advance("op-1", StateDispatched, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Advance("op-1", StateExecuted, " "); !errors.Is(err, ErrReceiptIncomplete) {
		t.Fatalf("want incomplete, got %v", err)
	}
}

func TestExecutionReceiptVerifiedNeedsDigest(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	if _, err := ledger.Advance("op-1", StateDispatched, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Advance("op-1", StateExecuted, "digest"); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Advance("op-1", StateVerified, ""); !errors.Is(err, ErrReceiptIncomplete) {
		t.Fatalf("want incomplete, got %v", err)
	}
}

func TestExecutionReceiptVerifiedDigestCheck(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	ledger.Advance("op-1", StateDispatched, "")
	ledger.Advance("op-1", StateExecuted, "digest-a")
	receipt, err := ledger.Advance("op-1", StateVerified, "digest-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := receipt.Verified("digest-a"); err != nil {
		t.Fatalf("valid digest rejected: %v", err)
	}
	if err := receipt.Verified("digest-b"); !errors.Is(err, ErrReceiptDigest) {
		t.Fatalf("want digest error, got %v", err)
	}
}

func TestExecutionReceiptVerifyBeforeExecuted(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	if _, err := ledger.Advance("op-1", StateDispatched, ""); err != nil {
		t.Fatal(err)
	}
	receipt, _ := ledger.Receipt("op-1")
	if err := receipt.Verified("digest"); !errors.Is(err, ErrReceiptTransition) {
		t.Fatalf("want transition error, got %v", err)
	}
}

func TestExecutionReceiptVerifiedIsTerminal(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	ledger.Advance("op-1", StateDispatched, "")
	ledger.Advance("op-1", StateExecuted, "digest")
	ledger.Advance("op-1", StateVerified, "digest")
	if _, err := ledger.Advance("op-1", StateVerified, "digest"); !errors.Is(err, ErrReceiptTransition) {
		t.Fatalf("want terminal error, got %v", err)
	}
	if _, err := ledger.Cancel("op-1", "late"); !errors.Is(err, ErrReceiptTransition) {
		t.Fatalf("verified should not cancel, got %v", err)
	}
}

func TestExecutionReceiptTransportSuccessIsNotCompletion(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	ledger.Advance("op-1", StateDispatched, "")
	receipt, err := ledger.TransportSucceeded("op-1")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != StateDispatched {
		t.Fatalf("transport ack changed state: %s", receipt.State)
	}
	if receipt.Detail == "" {
		t.Fatal("transport ack detail missing")
	}
}

func TestExecutionReceiptCancelBlocksAdvance(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	if _, err := ledger.Cancel("op-1", "user canceled"); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Advance("op-1", StateDispatched, ""); !errors.Is(err, ErrReceiptCanceled) {
		t.Fatalf("want canceled, got %v", err)
	}
}

func TestExecutionReceiptUnknownAndHistory(t *testing.T) {
	ledger := receiptLedger()
	if _, err := ledger.Advance("missing", StateDispatched, ""); !errors.Is(err, ErrReceiptUnknown) {
		t.Fatalf("want unknown, got %v", err)
	}
	acceptOne(t, ledger)
	ledger.Advance("op-1", StateDispatched, "")
	history, ok := ledger.History("op-1")
	if !ok || len(history) != 2 || history[1] != StateDispatched {
		t.Fatalf("unexpected history: %v %v", history, ok)
	}
}

func TestExecutionReceiptCancelKeepsReason(t *testing.T) {
	ledger := receiptLedger()
	acceptOne(t, ledger)
	receipt, err := ledger.Cancel("op-1", "target offline")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != StateCanceled || receipt.Detail != "target offline" {
		t.Fatalf("unexpected canceled receipt: %+v", receipt)
	}
}
