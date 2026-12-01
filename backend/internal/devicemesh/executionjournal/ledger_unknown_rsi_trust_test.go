//go:build rsi_trust

package executionjournal_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/u-ai/backend/internal/devicemesh/executionjournal"
	"github.com/u-ai/backend/internal/execution"
)

type rsiMissingAuthority struct{}

func (rsiMissingAuthority) LookupEffect(context.Context, string) (executionjournal.EffectRecord, bool, error) {
	return executionjournal.EffectRecord{}, false, nil
}

type rsiFailingAuthority struct{ cause error }

func (a rsiFailingAuthority) LookupEffect(context.Context, string) (executionjournal.EffectRecord, bool, error) {
	return executionjournal.EffectRecord{}, false, a.cause
}

func rsiWriteRequest(key string) executionjournal.LedgerRequest {
	return ledgerRequest(ledgerScope("space-rsi"), key, execution.SideEffectClassWrite)
}

func rsiUnknownFailure() error {
	return fmt.Errorf("上游写入在派发后超时: %w", context.DeadlineExceeded)
}

func TestRSITrustLedgerUnknownBlocksReplay(t *testing.T) {
	_, ledger := ledgerHarness(t, 1)
	request := rsiWriteRequest("rsi-unknown")
	var calls atomic.Int32
	entry, executed, err := ledger.CommitWithEffect(t.Context(), request, rsiMissingAuthority{}, func(executionjournal.EffectToken) (json.RawMessage, error) {
		calls.Add(1)
		return nil, rsiUnknownFailure()
	})
	if !executed || calls.Load() != 1 {
		t.Fatalf("首次派发未执行：executed=%t calls=%d", executed, calls.Load())
	}
	if !errors.Is(err, execution.ErrInvocationOutcomeUnknown) {
		t.Fatalf("丢回执未归类为 outcome unknown：%v", err)
	}
	if entry.State != executionjournal.EffectUnknown || !entry.State.Ambiguous() || entry.State.Terminal() {
		t.Fatalf("丢回执后账本状态=%q ambiguous=%t terminal=%t", entry.State, entry.State.Ambiguous(), entry.State.Terminal())
	}
	if !strings.Contains(err.Error(), "上游写入在派发后超时") || !strings.Contains(err.Error(), context.DeadlineExceeded.Error()) {
		t.Fatalf("原始错误未透传：%v", err)
	}
	stored, found, lookupErr := ledger.Lookup(t.Context(), request.Scope, request.IdempotencyKey)
	if lookupErr != nil || !found {
		t.Fatalf("账本记录丢失：found=%t err=%v", found, lookupErr)
	}
	if stored.State != executionjournal.EffectUnknown {
		t.Fatalf("落盘状态=%q 不是 unknown", stored.State)
	}
	replayed, ran, replayErr := ledger.Commit(t.Context(), request, func() (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{"replayed":true}`), nil
	})
	if ran || calls.Load() != 1 {
		t.Fatalf("UNKNOWN 记录被盲目重放：ran=%t calls=%d state=%q", ran, calls.Load(), replayed.State)
	}
	if !errors.Is(replayErr, executionjournal.ErrLedgerEffectUnknown) {
		t.Fatalf("重放未被拒绝：%v", replayErr)
	}
	if !strings.Contains(replayErr.Error(), "结果未知，必须先核查再决定是否重试") {
		t.Fatalf("拒绝原因原文丢失：%v", replayErr)
	}
	reconciled, reconcileErr := ledger.Reconcile(t.Context(), request, rsiMissingAuthority{})
	if reconcileErr != nil || reconciled.Resolution != executionjournal.EffectResolvedAbsent {
		t.Fatalf("核对结论=%v err=%v", reconciled.Resolution, reconcileErr)
	}
	if _, stillFound, err := ledger.Lookup(t.Context(), request.Scope, request.IdempotencyKey); err != nil || stillFound {
		t.Fatalf("UNKNOWN 记录释放后仍存在：found=%t err=%v", stillFound, err)
	}
}

func TestRSITrustLedgerReconcileFailureKeepsOriginalError(t *testing.T) {
	_, ledger := ledgerHarness(t, 1)
	request := rsiWriteRequest("rsi-reconcile-failure")
	var calls atomic.Int32
	if _, _, err := ledger.CommitWithEffect(t.Context(), request, rsiMissingAuthority{}, func(executionjournal.EffectToken) (json.RawMessage, error) {
		calls.Add(1)
		return nil, rsiUnknownFailure()
	}); err == nil {
		t.Fatal("构造 UNKNOWN 失败：首次派发未报错")
	}
	cause := errors.New("权威效果服务返回 503")
	_, executed, err := ledger.CommitWithEffect(t.Context(), request, rsiFailingAuthority{cause: cause}, func(executionjournal.EffectToken) (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{"replayed":true}`), nil
	})
	if executed || calls.Load() != 1 {
		t.Fatalf("权威核对失败后仍执行：executed=%t calls=%d", executed, calls.Load())
	}
	if !errors.Is(err, executionjournal.ErrLedgerEffectUnknown) || !errors.Is(err, cause) {
		t.Fatalf("核对失败未合并原错：%v", err)
	}
	if !strings.Contains(err.Error(), "权威核对失败") || !strings.Contains(err.Error(), "权威效果服务返回 503") {
		t.Fatalf("原错原文丢失：%v", err)
	}
}

func TestRSITrustLedgerReplayGateMatchesReplayForbidden(t *testing.T) {
	cases := []struct {
		resolution executionjournal.EffectResolution
		retrySafe  bool
	}{
		{executionjournal.EffectResolvedCommitted, false},
		{executionjournal.EffectResolvedUndetermined, false},
		{executionjournal.EffectResolvedAbsent, true},
		{executionjournal.EffectResolvedRejected, true},
	}
	for _, testCase := range cases {
		reconciliation := executionjournal.Reconciliation{Resolution: testCase.resolution}
		if got := reconciliation.RetrySafe(); got != testCase.retrySafe {
			t.Fatalf("resolution=%s retrySafe=%t want=%t（replayForbidden 为其取反）", testCase.resolution, got, testCase.retrySafe)
		}
	}
}

func TestRSITrustLedgerDuplicateRequestDoesNotReplay(t *testing.T) {
	_, ledger := ledgerHarness(t, 1)
	request := rsiWriteRequest("rsi-duplicate")
	var calls atomic.Int32
	first, executed, err := ledger.CommitWithEffect(t.Context(), request, rsiMissingAuthority{}, func(executionjournal.EffectToken) (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{"value":"ok"}`), nil
	})
	if err != nil || !executed || first.State != executionjournal.EffectCommitted {
		t.Fatalf("首次提交失败：state=%q executed=%t err=%v", first.State, executed, err)
	}
	second, replayed, err := ledger.CommitWithEffect(t.Context(), request, rsiMissingAuthority{}, func(executionjournal.EffectToken) (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{"value":"again"}`), nil
	})
	if err != nil || replayed || calls.Load() != 1 {
		t.Fatalf("重复请求被执行：replayed=%t calls=%d err=%v", replayed, calls.Load(), err)
	}
	if second.State != executionjournal.EffectCommitted || string(second.Result) != `{"value":"ok"}` {
		t.Fatalf("重复请求返回了不同结果：state=%q result=%s", second.State, second.Result)
	}
	changed := request
	changed.PayloadHash = "payload-hash-2"
	_, rejected, err := ledger.CommitWithEffect(t.Context(), changed, rsiMissingAuthority{}, func(executionjournal.EffectToken) (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{"value":"changed"}`), nil
	})
	if rejected || calls.Load() != 1 {
		t.Fatalf("换内容重复请求被执行：rejected=%t calls=%d", rejected, calls.Load())
	}
	if !errors.Is(err, executionjournal.ErrLedgerPayloadConflict) {
		t.Fatalf("换内容重复请求未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "同一幂等键的请求内容已变化，拒绝重复执行") || !strings.Contains(err.Error(), "recorded=payload-hash-1") || !strings.Contains(err.Error(), "requested=payload-hash-2") {
		t.Fatalf("冲突原文丢失：%v", err)
	}
}

func TestRSITrustLedgerMutatingWriteRequiresAuthority(t *testing.T) {
	_, ledger := ledgerHarness(t, 1)
	request := rsiWriteRequest("rsi-no-authority")
	var calls atomic.Int32
	_, executed, err := ledger.CommitWithEffect(t.Context(), request, nil, func(executionjournal.EffectToken) (json.RawMessage, error) {
		calls.Add(1)
		return nil, nil
	})
	if executed || calls.Load() != 0 {
		t.Fatalf("缺少权威来源仍进入执行：executed=%t calls=%d", executed, calls.Load())
	}
	if !errors.Is(err, executionjournal.ErrEffectTokenInvalid) {
		t.Fatalf("缺少权威来源未被拒绝：%v", err)
	}
	if !strings.Contains(err.Error(), "未提供权威效果来源，写操作不能进入执行") {
		t.Fatalf("拒绝原文丢失：%v", err)
	}
	readOnly := request
	readOnly.SideEffect = execution.SideEffectClassRead
	if _, _, err := ledger.CommitWithEffect(t.Context(), readOnly, rsiMissingAuthority{}, func(executionjournal.EffectToken) (json.RawMessage, error) {
		return nil, nil
	}); err == nil {
		t.Fatal("只读副作用被允许签发效果凭据")
	}
}
