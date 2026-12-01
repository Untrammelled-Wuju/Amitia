//go:build rsi_tristage

package execution

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func stageInvocation(id string) StageInvocation {
	return StageInvocation{ID: id, CapabilityID: "cap.demo", InputHash: "in-hash", SideEffect: "write", Attempt: 1}
}

func stageReceipt(id, outputHash string) StageReceipt {
	return StageReceipt{InvocationID: id, OutputHash: outputHash, Status: ReceiptSucceeded, SideEffectCount: 1}
}

func TestStageFullChain(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-1")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	output := []byte("hello")
	if _, err := ledger.RecordReceipt(context.Background(), stageReceipt("inv-1", hashBytes(output))); err != nil {
		t.Fatalf("receipt: %v", err)
	}
	verdict, err := ledger.Verify(context.Background(), "inv-1", output)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !verdict.Verified || !verdict.Match {
		t.Fatalf("verdict=%+v", verdict)
	}
	record, found := ledger.Stage("inv-1")
	if !found || record.State != "verified" {
		t.Fatalf("record=%+v", record)
	}
	t.Logf("m09-s05 chain invoked→receipted→verified=true")
}

func TestStageVerifyBeforeReceipt(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-2")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if _, err := ledger.Verify(context.Background(), "inv-2", nil); !errors.Is(err, ErrStageReceiptMissing) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s05 verify_before_receipt rejected=true")
}

func TestStageReceiptForUnknownInvocation(t *testing.T) {
	ledger := NewStageLedger()
	if _, err := ledger.RecordReceipt(context.Background(), stageReceipt("ghost", "h")); !errors.Is(err, ErrStageUnknownInvocation) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s05 unknown_invocation rejected=true")
}

func TestStageDuplicateReceipt(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-3")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if _, err := ledger.RecordReceipt(context.Background(), stageReceipt("inv-3", "h1")); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := ledger.RecordReceipt(context.Background(), stageReceipt("inv-3", "h2")); !errors.Is(err, ErrStageDuplicateReceipt) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s05 duplicate_receipt rejected=true")
}

func TestStageHashMismatch(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-4")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if _, err := ledger.RecordReceipt(context.Background(), stageReceipt("inv-4", hashBytes([]byte("expected")))); err != nil {
		t.Fatalf("receipt: %v", err)
	}
	verdict, err := ledger.Verify(context.Background(), "inv-4", []byte("tampered"))
	if !errors.Is(err, ErrStageVerifyMismatch) {
		t.Fatalf("err=%v", err)
	}
	if verdict.Verified || verdict.Match {
		t.Fatalf("verdict=%+v", verdict)
	}
	t.Logf("m09-s05 mismatch verified=false")
}

func TestStageFailedReceiptIsNotVerified(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-5")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	receipt := stageReceipt("inv-5", hashBytes(nil))
	receipt.Status = ReceiptFailed
	receipt.ErrorCode = "boom"
	if _, err := ledger.RecordReceipt(context.Background(), receipt); err != nil {
		t.Fatalf("receipt: %v", err)
	}
	verdict, err := ledger.Verify(context.Background(), "inv-5", nil)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict.Verified || !verdict.Match || verdict.Reason == "" {
		t.Fatalf("verdict=%+v", verdict)
	}
	t.Logf("m09-s05 failed_receipt verified=false match=true")
}

func TestStageDoubleVerifyRejected(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-6")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if _, err := ledger.RecordReceipt(context.Background(), stageReceipt("inv-6", hashBytes(nil))); err != nil {
		t.Fatalf("receipt: %v", err)
	}
	if _, err := ledger.Verify(context.Background(), "inv-6", nil); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if _, err := ledger.Verify(context.Background(), "inv-6", nil); !errors.Is(err, ErrStageAlreadyVerified) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s05 double_verify rejected=true")
}

func TestStageRejectsInvalidInvocation(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), StageInvocation{}); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("err=%v", err)
	}
	bad := stageInvocation("inv-7")
	bad.Attempt = -1
	if err := ledger.Invoke(context.Background(), bad); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("attempt err=%v", err)
	}
	t.Logf("m09-s05 invalid_invocation rejected=true")
}

func TestStageRejectsInvalidReceipt(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-8")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	bad := stageReceipt("inv-8", "h")
	bad.Status = "maybe"
	if _, err := ledger.RecordReceipt(context.Background(), bad); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("err=%v", err)
	}
	empty := stageReceipt("inv-8", " ")
	if _, err := ledger.RecordReceipt(context.Background(), empty); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("empty hash err=%v", err)
	}
	t.Logf("m09-s05 invalid_receipt rejected=true")
}

func TestStageDuplicateInvocation(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-9")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-9")); !errors.Is(err, ErrStageDuplicate) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s05 duplicate_invocation rejected=true")
}

func TestStageConcurrentReceiptsOnlyOneWins(t *testing.T) {
	ledger := NewStageLedger()
	if err := ledger.Invoke(context.Background(), stageInvocation("inv-10")); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	var successes int64
	var wg sync.WaitGroup
	for index := 0; index < 8; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := ledger.RecordReceipt(context.Background(), stageReceipt("inv-10", "h")); err == nil {
				atomic.AddInt64(&successes, 1)
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("successes=%d", successes)
	}
	t.Logf("m09-s05 concurrent_receipts successes=1")
}

func TestStageUnknownLookup(t *testing.T) {
	ledger := NewStageLedger()
	if _, found := ledger.Stage("ghost"); found {
		t.Fatalf("unknown invocation was found")
	}
	if _, err := ledger.Verify(context.Background(), "ghost", nil); !errors.Is(err, ErrStageUnknownInvocation) {
		t.Fatalf("err=%v", err)
	}
	t.Logf("m09-s05 unknown_lookup found=false")
}

func TestStageInvocationsSorted(t *testing.T) {
	ledger := NewStageLedger()
	for _, id := range []string{"b", "a", "c"} {
		if err := ledger.Invoke(context.Background(), stageInvocation(id)); err != nil {
			t.Fatalf("invoke %s: %v", id, err)
		}
	}
	if !reflect.DeepEqual(ledger.Invocations(), []string{"a", "b", "c"}) {
		t.Fatalf("invocations=%v", ledger.Invocations())
	}
	t.Logf("m09-s05 invocations sorted=a,b,c")
}
