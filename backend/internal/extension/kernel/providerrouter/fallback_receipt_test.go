package providerrouter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

const fallbackReceiptCoreProviderID = "builtin.core/core/memory.search"

func fallbackReceiptMemoryStore(*testing.T) ReceiptStore {
	return NewMemoryReceiptStore()
}

func fallbackReceiptSQLiteStore(t *testing.T) ReceiptStore {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel-fallback-receipt.db"))
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("构造 SQLite 回执存储失败: %v", err)
	}
	return store
}

type fallbackReceiptStoreCase struct {
	name          string
	newStore      func(*testing.T) ReceiptStore
	target        string
	skipAlternate bool
	wantCalls     []string
}

func TestFallbackReceiptPersistsActualProviderAttemptAndReplay(t *testing.T) {
	cases := []fallbackReceiptStoreCase{
		{
			name:      "memory_alternate_serves",
			newStore:  fallbackReceiptMemoryStore,
			target:    "plugin.b",
			wantCalls: []string{"plugin.a", "plugin.b"},
		},
		{
			name:      "sqlite_alternate_serves",
			newStore:  fallbackReceiptSQLiteStore,
			target:    "plugin.b",
			wantCalls: []string{"plugin.a", "plugin.b"},
		},
		{
			name:          "memory_core_serves",
			newStore:      fallbackReceiptMemoryStore,
			target:        fallbackReceiptCoreProviderID,
			skipAlternate: true,
			wantCalls:     []string{"plugin.a", fallbackReceiptCoreProviderID},
		},
		{
			name:          "sqlite_core_serves",
			newStore:      fallbackReceiptSQLiteStore,
			target:        fallbackReceiptCoreProviderID,
			skipAlternate: true,
			wantCalls:     []string{"plugin.a", fallbackReceiptCoreProviderID},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runFallbackReceiptAssertion(t, tc)
		})
	}
}

func runFallbackReceiptAssertion(t *testing.T, tc fallbackReceiptStoreCase) {
	t.Helper()
	ctx := context.Background()
	primaryErr := errors.New("plugin a worker crashed")
	calls := make([]string, 0, 3)
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls = append(calls, req.ProviderID)
		if req.ProviderID == "plugin.a" {
			return InvokeResult{}, primaryErr
		}
		return markerOutput(req.ProviderID), nil
	})

	store := tc.newStore(t)
	router, err := NewRouter(RouterConfig{
		Graph:      fallbackChainGraph(),
		Invoker:    invoker,
		Trust:      fallbackTrust(),
		ReadOnlyOf: fallbackReadOnlyOf(),
		Receipts:   store,
		TrustedReceiptQuery: func(context.Context, Receipt) (ReceiptVerdict, json.RawMessage, error) {
			return ReceiptVerdictApplied, nil, nil
		},
		HealthCheck: func(providerID string) bool {
			if tc.skipAlternate && providerID == "plugin.b" {
				return false
			}
			return true
		},
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	req := fallbackDispatchRequest("fb-receipt-" + tc.name)
	res, err := router.Dispatch(ctx, req)
	if err != nil {
		t.Fatalf("expected fallback to %s, got err=%v", tc.target, err)
	}
	if res.ProviderID != tc.target || !res.Fallback || res.FallbackFrom != "plugin.a" {
		t.Fatalf("expected %s fallback from plugin.a, got %+v", tc.target, res)
	}
	if res.Receipt.ProviderID != tc.target {
		t.Fatalf("返回回执必须记录实际执行者，got receipt=%+v", res.Receipt)
	}
	if res.Receipt.Attempt != 2 {
		t.Fatalf("回退的实际调用必须占用独立 attempt=2，got %d", res.Receipt.Attempt)
	}
	if res.Receipt.State != ReceiptReceipted {
		t.Fatalf("回退成功回执应为 receipted，got %q", res.Receipt.State)
	}
	if len(res.Attempts) != 1 || res.Attempts[0].ProviderID != "plugin.a" || !strings.Contains(res.Attempts[0].Error, primaryErr.Error()) {
		t.Fatalf("DispatchResult 失败链应保留 winner 原始失败，attempts=%+v", res.Attempts)
	}
	if strings.Join(calls, ",") != strings.Join(tc.wantCalls, ",") {
		t.Fatalf("实际调用序列不符：got %v want %v", calls, tc.wantCalls)
	}

	winnerRow, found, err := store.Get(ctx, "s1", req.IdempotencyKey, 1)
	if err != nil || !found {
		t.Fatalf("winner 的 invoked 行必须持久化：found=%v err=%v", found, err)
	}
	if winnerRow.ProviderID != "plugin.a" || winnerRow.State != ReceiptInvoked {
		t.Fatalf("winner 行必须保持 invoked 且记录真实 provider：%+v", winnerRow)
	}

	finalRow, found, err := store.Get(ctx, "s1", req.IdempotencyKey, 2)
	if err != nil || !found {
		t.Fatalf("回退成功行必须持久化：found=%v err=%v", found, err)
	}
	if finalRow.ProviderID != tc.target || finalRow.State != ReceiptReceipted {
		t.Fatalf("最终回执必须记录实际 provider 与 receipted 状态：%+v", finalRow)
	}
	if string(finalRow.Output) != `{"provider":"`+tc.target+`"}` {
		t.Fatalf("最终输出应来自实际执行者，got %s", string(finalRow.Output))
	}

	var evidence ReceiptEvidence
	if err := json.Unmarshal(finalRow.Receipt, &evidence); err != nil {
		t.Fatalf("最终回执 evidence 必须是可解析账本：%v blob=%s", err, string(finalRow.Receipt))
	}
	if !evidence.Fallback || evidence.FallbackFrom != "plugin.a" {
		t.Fatalf("evidence 缺少 fallbackFrom：%+v", evidence)
	}
	if string(evidence.ProviderReceipt) != `{"ok":true}` {
		t.Fatalf("evidence 必须保留实际服务者的原始回执：%s", string(evidence.ProviderReceipt))
	}
	if len(evidence.Attempts) != 2 {
		t.Fatalf("evidence 应记录完整调用链（winner + 实际服务者），attempts=%+v", evidence.Attempts)
	}
	if evidence.Attempts[0].ProviderID != "plugin.a" || !strings.Contains(evidence.Attempts[0].Error, primaryErr.Error()) {
		t.Fatalf("evidence 首个尝试必须携带 winner 原始失败：%+v", evidence.Attempts[0])
	}
	if evidence.Attempts[1].ProviderID != tc.target || evidence.Attempts[1].Error != "" {
		t.Fatalf("evidence 末个尝试应为实际服务者且无错误：%+v", evidence.Attempts[1])
	}

	if _, err := router.Dispatch(ctx, req); !errors.Is(err, ErrUnknown) {
		t.Fatalf("未核验的最终回执不得重放，实际 err=%v", err)
	}

	if _, err := router.Verify(ctx, VerifyRequest{
		ScopeKey:       "s1",
		IdempotencyKey: req.IdempotencyKey,
		Attempt:        res.Receipt.Attempt,
	}); err != nil {
		t.Fatalf("按返回回执的 attempt 核验失败：%v", err)
	}

	before := len(calls)
	replayed, err := router.Dispatch(ctx, req)
	if err != nil {
		t.Fatalf("已核验幂等键应直接回放：%v", err)
	}
	if replayed.ProviderID != tc.target || replayed.Receipt.ProviderID != tc.target {
		t.Fatalf("回放 provider 必须与最终一致：result=%s receipt=%s", replayed.ProviderID, replayed.Receipt.ProviderID)
	}
	if replayed.Receipt.Attempt != res.Receipt.Attempt || replayed.Receipt.State != ReceiptVerified {
		t.Fatalf("回放应命中最终 attempt 且为 verified：%+v", replayed.Receipt)
	}
	if replayed.Trace.ProviderID != tc.target {
		t.Fatalf("回放 trace provider 必须与最终一致：%+v", replayed.Trace)
	}
	if replayed.Fallback {
		t.Fatalf("回放结果不应再标记为回退")
	}
	if len(calls) != before {
		t.Fatalf("回放不得重复外部副作用：before=%d after=%d", before, len(calls))
	}
}

type failingPutReceiptStore struct {
	ReceiptStore
	failOnProvider string
	err            error
}

func (s *failingPutReceiptStore) Put(ctx context.Context, receipt Receipt) error {
	if receipt.ProviderID == s.failOnProvider {
		return s.err
	}
	return s.ReceiptStore.Put(ctx, receipt)
}

func TestFallbackReceiptWriteFailureIsFailClosed(t *testing.T) {
	cases := []struct {
		name     string
		newStore func(*testing.T) ReceiptStore
	}{
		{name: "memory", newStore: fallbackReceiptMemoryStore},
		{name: "sqlite", newStore: fallbackReceiptSQLiteStore},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			sentinel := errors.New("receipt ledger disk full")
			base := tc.newStore(t)
			store := &failingPutReceiptStore{ReceiptStore: base, failOnProvider: "plugin.b", err: sentinel}
			primaryErr := errors.New("plugin a worker crashed")
			calls := make([]string, 0, 3)
			invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
				calls = append(calls, req.ProviderID)
				if req.ProviderID == "plugin.a" {
					return InvokeResult{}, primaryErr
				}
				return markerOutput(req.ProviderID), nil
			})
			router, err := NewRouter(RouterConfig{
				Graph:       fallbackChainGraph(),
				Invoker:     invoker,
				Trust:       fallbackTrust(),
				ReadOnlyOf:  fallbackReadOnlyOf(),
				Receipts:    store,
				HealthCheck: func(string) bool { return true },
			})
			if err != nil {
				t.Fatalf("NewRouter failed: %v", err)
			}

			req := fallbackDispatchRequest("fb-put-fail-" + tc.name)
			_, dispatchErr := router.Dispatch(ctx, req)
			var typed *DispatchError
			if !errors.As(dispatchErr, &typed) {
				t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
			}
			if typed.Reason != ReasonUnknown {
				t.Fatalf("候选回执写入失败必须归类 unknown，got %q", typed.Reason)
			}
			if !errors.Is(dispatchErr, sentinel) {
				t.Fatalf("必须原样透传写入失败原因，got %v", dispatchErr)
			}
			if !errors.Is(dispatchErr, primaryErr) {
				t.Fatalf("winner 原始失败必须保留在 cause 链，got %v", dispatchErr)
			}
			if len(calls) != 1 || calls[0] != "plugin.a" {
				t.Fatalf("候选回执写入失败必须 fail-closed，不得调用候选或 core：calls=%v", calls)
			}
			if _, found, err := base.Get(ctx, "s1", req.IdempotencyKey, 1); err != nil || !found {
				t.Fatalf("winner invoked 行应存在：found=%v err=%v", found, err)
			}
			if _, found, err := base.Get(ctx, "s1", req.IdempotencyKey, 2); err != nil || found {
				t.Fatalf("写入失败不得留下候选行：found=%v err=%v", found, err)
			}
		})
	}
}

func TestFallbackReceiptWinnerWriteFailureNeverInvokes(t *testing.T) {
	ctx := context.Background()
	sentinel := errors.New("receipt ledger read-only")
	base := fallbackReceiptMemoryStore(t)
	store := &failingPutReceiptStore{ReceiptStore: base, failOnProvider: "plugin.a", err: sentinel}
	calls := 0
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		calls++
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:       fallbackChainGraph(),
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		ReadOnlyOf:  fallbackReadOnlyOf(),
		Receipts:    store,
		HealthCheck: func(string) bool { return true },
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}

	_, dispatchErr := router.Dispatch(ctx, fallbackDispatchRequest("fb-winner-put-fail"))
	var typed *DispatchError
	if !errors.As(dispatchErr, &typed) {
		t.Fatalf("expected *DispatchError, got %T: %v", dispatchErr, dispatchErr)
	}
	if typed.Reason != ReasonUnavailable {
		t.Fatalf("winner 回执写入失败应归类 unavailable，got %q", typed.Reason)
	}
	if !errors.Is(dispatchErr, sentinel) {
		t.Fatalf("必须原样透传写入失败原因，got %v", dispatchErr)
	}
	if calls != 0 {
		t.Fatalf("winner 回执写入失败不得触发任何外部调用：calls=%d", calls)
	}
}
