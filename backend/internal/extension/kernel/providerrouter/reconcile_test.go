package providerrouter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func reopenableReceiptStores(t *testing.T) (ReceiptStore, ReceiptStore) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel-reconcile-restart.db"))
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	first, err := NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("构造首个 SQLite 回执存储失败: %v", err)
	}
	second, err := NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("构造第二个 SQLite 回执存储失败: %v", err)
	}
	return first, second
}

func trustedAppliedQuery(output json.RawMessage) TrustedReceiptQuery {
	return func(context.Context, Receipt) (ReceiptVerdict, json.RawMessage, error) {
		return ReceiptVerdictApplied, output, nil
	}
}

func ambiguousTimeoutInvoker(sideEffects *int) p07InvokerFunc {
	return func(_ context.Context, _ InvokeRequest) (InvokeResult, error) {
		*sideEffects++
		return InvokeResult{}, &capability.ToolError{Code: capability.ErrorCodeTimeout, Message: "provider timed out"}
	}
}

func TestReconcileWithoutTrustedQueryFailsClosed(t *testing.T) {
	ctx := context.Background()
	sideEffects := 0
	router, err := NewRouter(RouterConfig{
		Graph:      fallbackChainGraph(),
		Invoker:    ambiguousTimeoutInvoker(&sideEffects),
		Trust:      fallbackTrust(),
		Receipts:   fallbackReceiptMemoryStore(t),
		ReadOnlyOf: fallbackReadOnlyOf(),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	req := fallbackDispatchRequest("r11-07-no-query")
	if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrUnknown) {
		t.Fatalf("超时丢响应应为 unknown，实际=%v", dispatchErr)
	}
	result, reconcileErr := router.Reconcile(ctx, ReconcileRequest{
		ScopeKey:       req.ScopeKey,
		IdempotencyKey: req.IdempotencyKey,
		Attempt:        1,
	})
	if !errors.Is(reconcileErr, ErrUnknown) || result.Verdict != ReceiptVerdictUnverifiable {
		t.Fatalf("缺少可信查询必须 fail-closed：result=%+v err=%v", result, reconcileErr)
	}
	row, found, err := router.Receipts().Get(ctx, req.ScopeKey, req.IdempotencyKey, 1)
	if err != nil || !found || row.State != ReceiptInvoked {
		t.Fatalf("fail-closed 不得推进回执状态：found=%v row=%+v err=%v", found, row, err)
	}
	if _, retryErr := router.Dispatch(ctx, req); !errors.Is(retryErr, ErrUnknown) {
		t.Fatalf("无可信证据时同键重试必须仍被拒绝，实际=%v", retryErr)
	}
	if sideEffects != 1 {
		t.Fatalf("fail-closed 不得触发额外副作用，实际=%d", sideEffects)
	}
}

func TestReconcileThreeStatesWithSQLiteStore(t *testing.T) {
	ctx := context.Background()

	t.Run("applied_replays_original_result_without_side_effect", func(t *testing.T) {
		sideEffects := 0
		store := fallbackReceiptSQLiteStore(t)
		router, err := NewRouter(RouterConfig{
			Graph:               fallbackChainGraph(),
			Invoker:             ambiguousTimeoutInvoker(&sideEffects),
			Trust:               fallbackTrust(),
			Receipts:            store,
			ReadOnlyOf:          fallbackReadOnlyOf(),
			TrustedReceiptQuery: trustedAppliedQuery(json.RawMessage(`{"recovered":true}`)),
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		req := fallbackDispatchRequest("r11-07-applied")
		if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrUnknown) {
			t.Fatalf("首次派发应为 unknown，实际=%v", dispatchErr)
		}
		result, reconcileErr := router.Reconcile(ctx, ReconcileRequest{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: 1})
		if reconcileErr != nil || result.Verdict != ReceiptVerdictApplied {
			t.Fatalf("已生效对账失败：result=%+v err=%v", result, reconcileErr)
		}
		if string(result.Output) != `{"recovered":true}` || result.Receipt.State != ReceiptVerified {
			t.Fatalf("已生效结论与状态不正确：%+v", result)
		}
		replayed, retryErr := router.Dispatch(ctx, req)
		if retryErr != nil || string(replayed.Output) != `{"recovered":true}` || replayed.Receipt.State != ReceiptVerified {
			t.Fatalf("已生效应回放原结果且不重复执行：%+v err=%v", replayed, retryErr)
		}
		if sideEffects != 1 {
			t.Fatalf("已生效回放不得重复副作用，实际=%d", sideEffects)
		}
	})

	t.Run("not_applied_allows_single_bounded_retry", func(t *testing.T) {
		sideEffects := 0
		invoker := p07InvokerFunc(func(_ context.Context, _ InvokeRequest) (InvokeResult, error) {
			sideEffects++
			if sideEffects == 1 {
				return InvokeResult{}, &capability.ToolError{Code: capability.ErrorCodeTimeout, Message: "provider timed out"}
			}
			return markerOutput("plugin.a"), nil
		})
		store := fallbackReceiptSQLiteStore(t)
		router, err := NewRouter(RouterConfig{
			Graph:      fallbackChainGraph(),
			Invoker:    invoker,
			Trust:      fallbackTrust(),
			Receipts:   store,
			ReadOnlyOf: fallbackReadOnlyOf(),
			TrustedReceiptQuery: func(context.Context, Receipt) (ReceiptVerdict, json.RawMessage, error) {
				return ReceiptVerdictNotApplied, nil, nil
			},
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		req := fallbackDispatchRequest("r11-07-not-applied")
		if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrUnknown) {
			t.Fatalf("首次派发应为 unknown，实际=%v", dispatchErr)
		}
		result, reconcileErr := router.Reconcile(ctx, ReconcileRequest{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: 1})
		if reconcileErr != nil || result.Verdict != ReceiptVerdictNotApplied || !result.RetryAllowed {
			t.Fatalf("未生效对账必须允许重试：result=%+v err=%v", result, reconcileErr)
		}
		retried, retryErr := router.Dispatch(ctx, req)
		if retryErr != nil || retried.Receipt.Attempt != 2 {
			t.Fatalf("未生效后应开新 attempt 重试一次：%+v err=%v", retried, retryErr)
		}
		if sideEffects != 2 {
			t.Fatalf("重试只应再执行一次，实际=%d", sideEffects)
		}
		if _, againErr := router.Dispatch(ctx, req); !errors.Is(againErr, ErrUnknown) {
			t.Fatalf("重试成功后同键不得无限重放，实际=%v", againErr)
		}
		if sideEffects != 2 {
			t.Fatalf("重放不得继续产生副作用，实际=%d", sideEffects)
		}
	})

	t.Run("unverifiable_keeps_unknown_and_blocks", func(t *testing.T) {
		sideEffects := 0
		store := fallbackReceiptSQLiteStore(t)
		router, err := NewRouter(RouterConfig{
			Graph:      fallbackChainGraph(),
			Invoker:    ambiguousTimeoutInvoker(&sideEffects),
			Trust:      fallbackTrust(),
			Receipts:   store,
			ReadOnlyOf: fallbackReadOnlyOf(),
			TrustedReceiptQuery: func(context.Context, Receipt) (ReceiptVerdict, json.RawMessage, error) {
				return ReceiptVerdictUnverifiable, nil, nil
			},
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		req := fallbackDispatchRequest("r11-07-unverifiable")
		if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrUnknown) {
			t.Fatalf("首次派发应为 unknown，实际=%v", dispatchErr)
		}
		result, reconcileErr := router.Reconcile(ctx, ReconcileRequest{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: 1})
		if !errors.Is(reconcileErr, ErrUnknown) || result.Verdict != ReceiptVerdictUnverifiable || result.RetryAllowed {
			t.Fatalf("无法核实必须明确 unknown 且不允许重试：result=%+v err=%v", result, reconcileErr)
		}
		if _, retryErr := router.Dispatch(ctx, req); !errors.Is(retryErr, ErrUnknown) {
			t.Fatalf("无法核实不得重试，实际=%v", retryErr)
		}
		if sideEffects != 1 {
			t.Fatalf("无法核实不得产生额外副作用，实际=%d", sideEffects)
		}
	})

	t.Run("query_error_fails_closed", func(t *testing.T) {
		sideEffects := 0
		router, err := NewRouter(RouterConfig{
			Graph:      fallbackChainGraph(),
			Invoker:    ambiguousTimeoutInvoker(&sideEffects),
			Trust:      fallbackTrust(),
			Receipts:   fallbackReceiptSQLiteStore(t),
			ReadOnlyOf: fallbackReadOnlyOf(),
			TrustedReceiptQuery: func(context.Context, Receipt) (ReceiptVerdict, json.RawMessage, error) {
				return "", nil, errors.New("authority unavailable")
			},
		})
		if err != nil {
			t.Fatalf("NewRouter: %v", err)
		}
		req := fallbackDispatchRequest("r11-07-query-error")
		if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrUnknown) {
			t.Fatalf("首次派发应为 unknown，实际=%v", dispatchErr)
		}
		if _, reconcileErr := router.Reconcile(ctx, ReconcileRequest{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: 1}); !errors.Is(reconcileErr, ErrUnknown) {
			t.Fatalf("查询出错必须 fail-closed，实际=%v", reconcileErr)
		}
		if sideEffects != 1 {
			t.Fatalf("查询出错不得产生额外副作用，实际=%d", sideEffects)
		}
	})
}

func TestReconcileAppliedSurvivesRouterRestart(t *testing.T) {
	ctx := context.Background()
	sideEffects := 0
	firstStore, secondStore := reopenableReceiptStores(t)
	first, err := NewRouter(RouterConfig{
		Graph:      fallbackChainGraph(),
		Invoker:    ambiguousTimeoutInvoker(&sideEffects),
		Trust:      fallbackTrust(),
		Receipts:   firstStore,
		ReadOnlyOf: fallbackReadOnlyOf(),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	req := fallbackDispatchRequest("r11-07-restart")
	if _, dispatchErr := first.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrUnknown) {
		t.Fatalf("首次派发应为 unknown，实际=%v", dispatchErr)
	}

	second, err := NewRouter(RouterConfig{
		Graph:               fallbackChainGraph(),
		Invoker:             ambiguousTimeoutInvoker(&sideEffects),
		Trust:               fallbackTrust(),
		Receipts:            secondStore,
		ReadOnlyOf:          fallbackReadOnlyOf(),
		TrustedReceiptQuery: trustedAppliedQuery(json.RawMessage(`{"recovered":true}`)),
	})
	if err != nil {
		t.Fatalf("NewRouter(second): %v", err)
	}
	if _, verifyErr := second.Verify(ctx, VerifyRequest{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: 1}); verifyErr != nil {
		t.Fatalf("跨 Router 实例核验必须可读到持久化回执：%v", verifyErr)
	}
	replayed, replayErr := second.Dispatch(ctx, req)
	if replayErr != nil || string(replayed.Output) != `{"recovered":true}` {
		t.Fatalf("跨重启应回放已核验结果：%+v err=%v", replayed, replayErr)
	}
	if sideEffects != 1 {
		t.Fatalf("跨重启回放不得重复副作用，实际=%d", sideEffects)
	}
}

func TestReconcileRefusesReceiptWithoutFingerprint(t *testing.T) {
	ctx := context.Background()
	store := fallbackReceiptMemoryStore(t)
	legacy := receiptFixture(1)
	legacy.ServiceID = fallbackServiceID
	legacy.InputDigest = ""
	if err := store.Put(ctx, legacy); err != nil {
		t.Fatalf("写入历史回执失败: %v", err)
	}
	router, err := NewRouter(RouterConfig{
		Graph:               fallbackChainGraph(),
		Invoker:             p07InvokerFunc(func(_ context.Context, _ InvokeRequest) (InvokeResult, error) { return markerOutput("plugin.a"), nil }),
		Trust:               fallbackTrust(),
		Receipts:            store,
		ReadOnlyOf:          fallbackReadOnlyOf(),
		TrustedReceiptQuery: trustedAppliedQuery(nil),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	result, reconcileErr := router.Reconcile(ctx, ReconcileRequest{ScopeKey: legacy.ScopeKey, IdempotencyKey: legacy.IdempotencyKey, Attempt: 1})
	if !errors.Is(reconcileErr, ErrUnknown) || result.Verdict != ReceiptVerdictUnverifiable {
		t.Fatalf("缺少指纹的回执必须 fail-closed：result=%+v err=%v", result, reconcileErr)
	}
}

func TestReconcilePermissionDenialRemainsRejected(t *testing.T) {
	ctx := context.Background()
	denied := &capability.ToolError{Code: capability.ErrorCodePermissionDenied, Message: "not authorized"}
	sideEffects := 0
	router, err := NewRouter(RouterConfig{
		Graph: fallbackChainGraph(),
		Invoker: p07InvokerFunc(func(_ context.Context, _ InvokeRequest) (InvokeResult, error) {
			sideEffects++
			return InvokeResult{}, denied
		}),
		Trust:      fallbackTrust(),
		Receipts:   fallbackReceiptMemoryStore(t),
		ReadOnlyOf: fallbackReadOnlyOf(),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	req := fallbackDispatchRequest("r11-07-permission-reconcile")
	if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrRejected) {
		t.Fatalf("权限拒绝必须保持 rejected，实际=%v", dispatchErr)
	}
	if _, reconcileErr := router.Reconcile(ctx, ReconcileRequest{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: 1}); !errors.Is(reconcileErr, ErrUnknown) {
		t.Fatalf("无可信查询时权限拒绝对账必须 fail-closed，实际=%v", reconcileErr)
	}
	if sideEffects != 1 {
		t.Fatalf("权限拒绝不得因对账重试，实际=%d", sideEffects)
	}
}

func TestVerifyRejectsNotAppliedVerdict(t *testing.T) {
	ctx := context.Background()
	sideEffects := 0
	router, err := NewRouter(RouterConfig{
		Graph:      fallbackChainGraph(),
		Invoker:    ambiguousTimeoutInvoker(&sideEffects),
		Trust:      fallbackTrust(),
		Receipts:   fallbackReceiptMemoryStore(t),
		ReadOnlyOf: fallbackReadOnlyOf(),
		TrustedReceiptQuery: func(context.Context, Receipt) (ReceiptVerdict, json.RawMessage, error) {
			return ReceiptVerdictNotApplied, nil, nil
		},
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	req := fallbackDispatchRequest("r11-07-verify-not-applied")
	if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrUnknown) {
		t.Fatalf("首次派发应为 unknown，实际=%v", dispatchErr)
	}
	if _, verifyErr := router.Verify(ctx, VerifyRequest{ScopeKey: req.ScopeKey, IdempotencyKey: req.IdempotencyKey, Attempt: 1}); !errors.Is(verifyErr, ErrUnknown) {
		t.Fatalf("未生效结论不得通过核验，实际=%v", verifyErr)
	}
	row, found, err := router.Receipts().Get(ctx, req.ScopeKey, req.IdempotencyKey, 1)
	if err != nil || !found || row.State != ReceiptReceipted {
		t.Fatalf("未生效核验不得把回执推进为 verified：found=%v row=%+v err=%v", found, row, err)
	}
}

func TestDispatchEmptyScopeStillRequiresScopeKey(t *testing.T) {
	ctx := context.Background()
	router, err := NewRouter(RouterConfig{
		Graph:    fallbackChainGraph(),
		Invoker:  p07InvokerFunc(func(_ context.Context, _ InvokeRequest) (InvokeResult, error) { return markerOutput("plugin.a"), nil }),
		Trust:    fallbackTrust(),
		Receipts: fallbackReceiptMemoryStore(t),
	})
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	req := fallbackDispatchRequest("r11-07-empty-scope")
	req.Scope = ""
	if _, dispatchErr := router.Dispatch(ctx, req); dispatchErr != nil {
		t.Fatalf("生产业务调用 scope 为空但 scopeKey 存在时必须允许：%v", dispatchErr)
	}
	req.ScopeKey = "  "
	if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrRejected) {
		t.Fatalf("scopeKey 为空必须拒绝，实际=%v", dispatchErr)
	}
}
