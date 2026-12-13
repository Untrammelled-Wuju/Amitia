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

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
)

func r0703Descriptor(providerID, serviceID, contractHash string, priority int) plugincontract.ServiceDescriptor {
	return plugincontract.ServiceDescriptor{
		ProviderID:   providerID,
		Module:       plugincontract.ModuleRef{PluginID: providerID, ModuleID: "mod"},
		ServiceID:    serviceID,
		Version:      "1.0.0",
		ContractHash: contractHash,
		Scopes:       []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal},
		Placement:    plugincontract.ServicePlacementHybrid,
		Priority:     priority,
	}
}

func r0703ConflictGraph() plugincontract.ServiceGraphRequest {
	return plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
		r0703Descriptor("provider.read.h1", "svc.read", "h1", 90),
		r0703Descriptor("provider.read.h2", "svc.read", "h2", 80),
		r0703Descriptor("provider.other", "svc.other", "h1", 70),
	}}
}

func r0703BaseRequest(key string) DispatchRequest {
	return DispatchRequest{
		ServiceID:      "svc.read",
		ContractHash:   "h1",
		ScopeKey:       "s-r0703",
		InvocationID:   "inv-r0703-" + key,
		IdempotencyKey: key,
		Input:          json.RawMessage(`{"q":"a"}`),
		ReadOnly:       true,
	}
}

// TestR0703ReadOnlyRequiresTrustedDeclaration 证明只读语义只能由可信装配声明开启：
// 调用方单方面声称 ReadOnly 不得触发回退，声明缺失或不匹配时一律 fail-closed。
func TestR0703ReadOnlyRequiresTrustedDeclaration(t *testing.T) {
	ctx := context.Background()
	infraErr := errors.New("provider worker crashed")

	cases := []struct {
		name       string
		readOnlyOf func(context.Context, string) bool
		claimed    bool
		wantFalls  bool
	}{
		{name: "no_declaration_blocks_fallback", readOnlyOf: nil, claimed: true, wantFalls: false},
		{name: "declaration_enables_fallback", readOnlyOf: readOnlyServices(fallbackServiceID), claimed: true, wantFalls: true},
		{name: "declaration_false_blocks_fallback", readOnlyOf: func(context.Context, string) bool { return false }, claimed: true, wantFalls: false},
		{name: "caller_cannot_loosen_declaration", readOnlyOf: readOnlyServices(fallbackServiceID), claimed: false, wantFalls: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := make([]string, 0, 2)
			invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
				calls = append(calls, req.ProviderID)
				if req.ProviderID == "plugin.a" {
					return InvokeResult{}, infraErr
				}
				return markerOutput(req.ProviderID), nil
			})
			router, err := NewRouter(RouterConfig{
				Graph:       fallbackChainGraph(),
				Invoker:     invoker,
				Trust:       fallbackTrust(),
				HealthCheck: func(string) bool { return true },
				ReadOnlyOf:  tc.readOnlyOf,
			})
			if err != nil {
				t.Fatalf("NewRouter failed: %v", err)
			}

			req := fallbackDispatchRequest("r0703-ro-" + tc.name)
			req.ReadOnly = tc.claimed
			result, dispatchErr := router.Dispatch(ctx, req)
			if tc.wantFalls {
				if dispatchErr != nil || !result.Fallback || result.ProviderID != "plugin.b" {
					t.Fatalf("expected read-only fallback to plugin.b, got %+v err=%v", result, dispatchErr)
				}
				if len(calls) != 2 {
					t.Fatalf("fallback must invoke two providers, calls=%v", calls)
				}
				return
			}
			if dispatchErr == nil {
				t.Fatalf("unproven read-only must never fall back, got %+v", result)
			}
			if len(calls) != 1 || calls[0] != "plugin.a" {
				t.Fatalf("blocked fallback must not invoke alternate, calls=%v", calls)
			}
			foundReadOnlyGate := false
			for _, rejection := range result.Trace.Rejections {
				if rejection.Gate == GateReadOnly {
					foundReadOnlyGate = true
				}
			}
			if tc.claimed && !foundReadOnlyGate {
				t.Fatalf("readonly tightening must be traced, rejections=%+v", result.Trace.Rejections)
			}
			if !tc.claimed && foundReadOnlyGate {
				t.Fatalf("no readonly claim must not emit readOnly gate, rejections=%+v", result.Trace.Rejections)
			}
		})
	}
}

// TestR0703IdempotencyFingerprintConflict 证明同一 scopeKey+idempotencyKey 下，
// service/contractHash/scope/input 任一不同都必须拒绝，且拿不到旧结果。
func TestR0703IdempotencyFingerprintConflict(t *testing.T) {
	stores := map[string]func(*testing.T) ReceiptStore{
		"memory": fallbackReceiptMemoryStore,
		"sqlite": fallbackReceiptSQLiteStore,
	}
	mutations := map[string]func(*DispatchRequest){
		"input": func(req *DispatchRequest) {
			req.Input = json.RawMessage(`{"q":"b"}`)
		},
		"service": func(req *DispatchRequest) {
			req.ServiceID = "svc.other"
		},
		"contract_hash": func(req *DispatchRequest) {
			req.ContractHash = "h2"
		},
		"scope": func(req *DispatchRequest) {
			req.Scope = plugincontract.ServiceScopeConversation
		},
	}
	for storeName, newStore := range stores {
		for mutationName, mutate := range mutations {
			t.Run(storeName+"/"+mutationName, func(t *testing.T) {
				ctx := context.Background()
				store := newStore(t)
				calls := 0
				invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
					calls++
					return markerOutput(req.ProviderID), nil
				})
				router, err := NewRouter(RouterConfig{
					Graph:               r0703ConflictGraph(),
					Invoker:             invoker,
					Trust:               fallbackTrust(),
					Receipts:            store,
					ReadOnlyOf:          readOnlyServices("svc.read", "svc.other"),
					TrustedReceiptQuery: trustedAppliedQuery(nil),
				})
				if err != nil {
					t.Fatalf("NewRouter failed: %v", err)
				}

				base := r0703BaseRequest("key-r0703-conflict")
				first, dispatchErr := router.Dispatch(ctx, base)
				if dispatchErr != nil {
					t.Fatalf("首次派发失败: %v", dispatchErr)
				}
				if first.ProviderID != "provider.read.h1" || calls != 1 {
					t.Fatalf("首次派发应命中 provider.read.h1，实际 provider=%s calls=%d", first.ProviderID, calls)
				}
				originalOutput := string(first.Output)

				second := r0703BaseRequest("key-r0703-conflict")
				second.InvocationID = "inv-r0703-conflict-2"
				mutate(&second)
				conflictResult, conflictErr := router.Dispatch(ctx, second)
				if conflictErr == nil {
					t.Fatalf("同 key 不同请求必须被拒绝，实际返回 %+v", conflictResult)
				}
				if !errors.Is(conflictErr, ErrIdempotencyConflict) {
					t.Fatalf("冲突必须归类为 ErrIdempotencyConflict，实际=%v", conflictErr)
				}
				var typed *DispatchError
				if !errors.As(conflictErr, &typed) || typed.Reason != ReasonRejected {
					t.Fatalf("冲突 reason 应为 rejected，实际=%+v", conflictErr)
				}
				if len(conflictResult.Output) != 0 {
					t.Fatalf("冲突时绝不能返回旧结果，实际 output=%s", string(conflictResult.Output))
				}
				if calls != 1 {
					t.Fatalf("冲突不得触发外部调用，calls=%d", calls)
				}

				if _, err := router.Verify(ctx, VerifyRequest{
					ScopeKey:       base.ScopeKey,
					IdempotencyKey: base.IdempotencyKey,
					Attempt:        first.Receipt.Attempt,
				}); err != nil {
					t.Fatalf("核验失败: %v", err)
				}
				replayed, replayErr := router.Dispatch(ctx, second)
				if replayErr == nil || len(replayed.Output) != 0 {
					t.Fatalf("已核验回执同样不得被异请求复用：result=%+v err=%v", replayed, replayErr)
				}
				if !errors.Is(replayErr, ErrIdempotencyConflict) {
					t.Fatalf("已核验后冲突仍须拒绝，实际=%v", replayErr)
				}
				if calls != 1 {
					t.Fatalf("核验后冲突不得触发外部调用，calls=%d", calls)
				}

				same, sameErr := router.Dispatch(ctx, base)
				if sameErr != nil || string(same.Output) != originalOutput {
					t.Fatalf("同 key 同请求应正常回放：output=%s err=%v", string(same.Output), sameErr)
				}
				if calls != 1 {
					t.Fatalf("回放不得重复副作用，calls=%d", calls)
				}
			})
		}
	}
}

// TestR0703FingerprintCanonicalization 证明指纹对 JSON 键序与空白不敏感，
// 只对真实输入差异敏感。
func TestR0703FingerprintCanonicalization(t *testing.T) {
	left, err := dispatchRequestFingerprint(DispatchRequest{
		ServiceID: "svc.read", ContractHash: "h1", ScopeKey: "s", Input: json.RawMessage(`{ "q" : "a", "n": 1 }`),
	}, "svc.read")
	if err != nil {
		t.Fatalf("计算指纹失败: %v", err)
	}
	right, err := dispatchRequestFingerprint(DispatchRequest{
		ServiceID: "svc.read", ContractHash: "h1", ScopeKey: "s", Input: json.RawMessage(`{"n":1,"q":"a"}`),
	}, "svc.read")
	if err != nil {
		t.Fatalf("计算指纹失败: %v", err)
	}
	if left != right {
		t.Fatalf("等价 JSON 的指纹必须一致：%s != %s", left, right)
	}
	if left == "" || len(left) != 64 {
		t.Fatalf("指纹应为 64 位 sha256 hex，实际=%q", left)
	}
	different, err := dispatchRequestFingerprint(DispatchRequest{
		ServiceID: "svc.read", ContractHash: "h1", ScopeKey: "s", Input: json.RawMessage(`{"n":2,"q":"a"}`),
	}, "svc.read")
	if err != nil {
		t.Fatalf("计算指纹失败: %v", err)
	}
	if different == left {
		t.Fatal("输入不同指纹必须不同")
	}
	empty, err := dispatchRequestFingerprint(DispatchRequest{ServiceID: "svc.read", ContractHash: "h1", ScopeKey: "s"}, "svc.read")
	if err != nil {
		t.Fatalf("空输入指纹失败: %v", err)
	}
	null, err := dispatchRequestFingerprint(DispatchRequest{ServiceID: "svc.read", ContractHash: "h1", ScopeKey: "s", Input: json.RawMessage(`null`)}, "svc.read")
	if err != nil {
		t.Fatalf("null 输入指纹失败: %v", err)
	}
	if empty != null {
		t.Fatalf("空输入与 null 必须等价：%s != %s", empty, null)
	}
}

// TestR0703AmbiguousFailureEntersVerificationWithoutResend 证明超时丢响应后进入
// 核实语义：原幂等键不变、绝不自动重发，核验后才允许回放。
func TestR0703AmbiguousFailureEntersVerificationWithoutResend(t *testing.T) {
	stores := map[string]func(*testing.T) ReceiptStore{
		"memory": fallbackReceiptMemoryStore,
		"sqlite": fallbackReceiptSQLiteStore,
	}
	for name, newStore := range stores {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			timeoutErr := &capability.ToolError{Code: capability.ErrorCodeTimeout, Message: "provider timed out"}
			sideEffects := 0
			invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
				sideEffects++
				return InvokeResult{}, timeoutErr
			})
			store := newStore(t)
			router, err := NewRouter(RouterConfig{
				Graph:               fallbackChainGraph(),
				Invoker:             invoker,
				Trust:               fallbackTrust(),
				Receipts:            store,
				ReadOnlyOf:          fallbackReadOnlyOf(),
				TrustedReceiptQuery: trustedAppliedQuery(nil),
			})
			if err != nil {
				t.Fatalf("NewRouter failed: %v", err)
			}

			req := fallbackDispatchRequest("r0703-ambiguous")
			first, dispatchErr := router.Dispatch(ctx, req)
			if !errors.Is(dispatchErr, ErrUnknown) {
				t.Fatalf("超时丢响应必须归类 unknown，实际=%v", dispatchErr)
			}
			if !errors.Is(dispatchErr, timeoutErr) {
				t.Fatalf("必须原样透传超时 cause，实际=%v", dispatchErr)
			}
			if sideEffects != 1 {
				t.Fatalf("首次调用只能产生一次副作用，实际=%d", sideEffects)
			}
			if len(first.Output) != 0 {
				t.Fatalf("未知结果不得伪造输出：%s", string(first.Output))
			}

			receipt, found, err := store.Get(ctx, req.ScopeKey, req.IdempotencyKey, 1)
			if err != nil || !found {
				t.Fatalf("invoked 行必须存在：found=%v err=%v", found, err)
			}
			if receipt.State != ReceiptInvoked || receipt.InputDigest == "" {
				t.Fatalf("invoked 行必须保持 invoked 且带指纹：%+v", receipt)
			}

			replayReq := fallbackDispatchRequest("r0703-ambiguous")
			replayReq.InvocationID = "inv-r0703-ambiguous-2"
			if _, replayErr := router.Dispatch(ctx, replayReq); !errors.Is(replayErr, ErrUnknown) {
				t.Fatalf("同键重放必须仍被拒绝为 unknown，实际=%v", replayErr)
			}
			if sideEffects != 1 {
				t.Fatalf("unknown 结果绝不能重发消息，实际副作用=%d", sideEffects)
			}

			// invoked 行不能直接跳到 verified（状态机只允许 invoked→receipted→verified）：
			// 由对账/恢复流程先补收据据，再走 Router.Verify 完成核实。
			if _, err := store.Advance(ctx, req.ScopeKey, req.IdempotencyKey, 1, ReceiptReceipted, nil, json.RawMessage(`{"delivered":true}`)); err != nil {
				t.Fatalf("补收证据失败: %v", err)
			}
			if _, err := router.Verify(ctx, VerifyRequest{
				ScopeKey:       req.ScopeKey,
				IdempotencyKey: req.IdempotencyKey,
				Attempt:        1,
			}); err != nil {
				t.Fatalf("核实必须放行已补证的 invoked 行：%v", err)
			}
			verified, verifyErr := router.Dispatch(ctx, replayReq)
			if verifyErr != nil {
				t.Fatalf("核验后同键重放应成功：%v", verifyErr)
			}
			if verified.Receipt.State != ReceiptVerified || verified.Receipt.Attempt != 1 {
				t.Fatalf("核验后应回放已核实行：%+v", verified.Receipt)
			}
			if sideEffects != 1 {
				t.Fatalf("核验回放不得重复副作用，实际=%d", sideEffects)
			}
		})
	}
}

type r0703FailOncePutStore struct {
	ReceiptStore
	failures map[string]int
}

func (s *r0703FailOncePutStore) Put(ctx context.Context, receipt Receipt) error {
	providerID := receipt.ProviderID
	if remaining := s.failures[providerID]; remaining > 0 {
		s.failures[providerID] = remaining - 1
		return errors.New("receipt ledger temporarily unavailable")
	}
	return s.ReceiptStore.Put(ctx, receipt)
}

// TestR0703RetryOnlyWhenNothingProvedExecuted 证明只有确证未执行（无 invoked 行）
// 才允许重试；一旦 openAttempt 落地就必须转核实语义。
func TestR0703RetryOnlyWhenNothingProvedExecuted(t *testing.T) {
	ctx := context.Background()
	t.Run("put_failure_allows_retry", func(t *testing.T) {
		base := fallbackReceiptMemoryStore(t)
		store := &r0703FailOncePutStore{ReceiptStore: base, failures: map[string]int{"plugin.a": 1}}
		sideEffects := 0
		invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			sideEffects++
			return markerOutput(req.ProviderID), nil
		})
		router, err := NewRouter(RouterConfig{
			Graph:       fallbackChainGraph(),
			Invoker:     invoker,
			Trust:       fallbackTrust(),
			Receipts:    store,
			HealthCheck: func(string) bool { return true },
			ReadOnlyOf:  fallbackReadOnlyOf(),
		})
		if err != nil {
			t.Fatalf("NewRouter failed: %v", err)
		}
		req := fallbackDispatchRequest("r0703-retry-put")
		if _, dispatchErr := router.Dispatch(ctx, req); dispatchErr == nil {
			t.Fatal("回执写入失败必须报错")
		}
		if _, found, err := base.Latest(ctx, req.ScopeKey, req.IdempotencyKey); err != nil || found {
			t.Fatalf("写入失败不得留下 invoked 行：found=%v err=%v", found, err)
		}
		if sideEffects != 0 {
			t.Fatalf("未写出 invoked 行不得触发外部调用，实际=%d", sideEffects)
		}

		retried, retryErr := router.Dispatch(ctx, req)
		if retryErr != nil || retried.ProviderID != "plugin.a" {
			t.Fatalf("确证未执行时应允许重试：%+v err=%v", retried, retryErr)
		}
		if sideEffects != 1 || retried.Receipt.Attempt != 1 {
			t.Fatalf("重试应重新从 attempt=1 开始且不重复副作用：receipt=%+v sideEffects=%d", retried.Receipt, sideEffects)
		}
	})

	t.Run("invoked_row_forces_verification_semantics", func(t *testing.T) {
		sideEffects := 0
		invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
			sideEffects++
			return InvokeResult{}, errors.New("provider connection reset")
		})
		router, err := NewRouter(RouterConfig{
			Graph:       fallbackChainGraph(),
			Invoker:     invoker,
			Trust:       fallbackTrust(),
			Receipts:    fallbackReceiptMemoryStore(t),
			HealthCheck: func(string) bool { return true },
		})
		if err != nil {
			t.Fatalf("NewRouter failed: %v", err)
		}
		req := fallbackDispatchRequest("r0703-retry-invoked")
		req.ReadOnly = false
		if _, dispatchErr := router.Dispatch(ctx, req); dispatchErr == nil {
			t.Fatal("确定性失败应报错")
		}
		if _, found, err := router.Receipts().Latest(ctx, req.ScopeKey, req.IdempotencyKey); err != nil || !found {
			t.Fatalf("失败调用必须留下 invoked 行：found=%v err=%v", found, err)
		}
		if sideEffects != 1 {
			t.Fatalf("失败调用只能执行一次，实际=%d", sideEffects)
		}
		if _, retryErr := router.Dispatch(ctx, req); !errors.Is(retryErr, ErrUnknown) {
			t.Fatalf("已落地 invoked 行后必须走核实语义，实际=%v", retryErr)
		}
		if sideEffects != 1 {
			t.Fatalf("核实语义下不得自动重发，实际=%d", sideEffects)
		}
	})
}

// TestR0703PermissionDenialIsRejectedAndNeverReplayed 证明权限拒绝不可回退、
// 不可重试；同键再来只能得到 unknown 核实结论。
func TestR0703PermissionDenialIsRejectedAndNeverReplayed(t *testing.T) {
	ctx := context.Background()
	denied := &capability.ToolError{Code: capability.ErrorCodePermissionDenied, Message: "not authorized"}
	sideEffects := 0
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		sideEffects++
		return InvokeResult{}, denied
	})
	router, err := NewRouter(RouterConfig{
		Graph:       fallbackChainGraph(),
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		Receipts:    fallbackReceiptMemoryStore(t),
		HealthCheck: func(string) bool { return true },
		ReadOnlyOf:  fallbackReadOnlyOf(),
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}
	req := fallbackDispatchRequest("r0703-permission")
	_, dispatchErr := router.Dispatch(ctx, req)
	if dispatchErr == nil {
		t.Fatal("权限拒绝必须报错")
	}
	var typed *DispatchError
	if !errors.As(dispatchErr, &typed) || typed.Reason != ReasonRejected {
		t.Fatalf("权限拒绝 reason 应为 rejected，实际=%+v", dispatchErr)
	}
	var toolErr *capability.ToolError
	if !errors.As(dispatchErr, &toolErr) || toolErr.Code != capability.ErrorCodePermissionDenied {
		t.Fatalf("必须原样保留权限 ToolError：%v", dispatchErr)
	}
	if sideEffects != 1 {
		t.Fatalf("权限拒绝不得回退，实际副作用=%d", sideEffects)
	}
	second, retryErr := router.Dispatch(ctx, req)
	if retryErr == nil || len(second.Output) != 0 {
		t.Fatalf("权限拒绝同键不得复用旧结果：result=%+v err=%v", second, retryErr)
	}
	if !errors.Is(retryErr, ErrUnknown) {
		t.Fatalf("权限拒绝同键应落入核实语义 unknown，实际=%v", retryErr)
	}
	if sideEffects != 1 {
		t.Fatalf("权限拒绝同键不得重试，实际副作用=%d", sideEffects)
	}
}

// TestR0703LegacyReceiptWithoutFingerprintIsRejected 证明缺少指纹的历史回执
// 无法自证同一调用，按冲突 fail-closed，避免误用旧结果。
func TestR0703LegacyReceiptWithoutFingerprintIsRejected(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kernel-legacy.db"))
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := NewSQLiteReceiptStore(db)
	if err != nil {
		t.Fatalf("构造存储失败: %v", err)
	}
	legacy := receiptFixture(1)
	legacy.ServiceID = fallbackServiceID
	if err := store.Put(ctx, legacy); err != nil {
		t.Fatalf("写入历史回执失败: %v", err)
	}
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph:      fallbackChainGraph(),
		Invoker:    invoker,
		Trust:      fallbackTrust(),
		Receipts:   store,
		ReadOnlyOf: fallbackReadOnlyOf(),
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}
	req := fallbackDispatchRequest("key-1")
	req.InvocationID = "inv-legacy"
	req.ScopeKey = legacy.ScopeKey
	if _, dispatchErr := router.Dispatch(ctx, req); !errors.Is(dispatchErr, ErrIdempotencyConflict) {
		t.Fatalf("缺指纹的历史行必须拒绝复用，实际=%v", dispatchErr)
	}
}

// TestR0703ServiceFirstDispatcherNeverClaimsReadOnly 证明服务优先派发器不会
// 代替调用方伪造只读声称，未装配可信声明的链路不享受回退。
func TestR0703ServiceFirstDispatcherNeverClaimsReadOnly(t *testing.T) {
	ctx := context.Background()
	built := serviceDispatchRequest(serviceInvocation(), json.RawMessage(`{"q":1}`), fallbackServiceID)
	if built.ReadOnly {
		t.Fatal("serviceDispatchRequest 不得声称只读")
	}

	sideEffects := 0
	invoker := p07InvokerFunc(func(_ context.Context, req InvokeRequest) (InvokeResult, error) {
		sideEffects++
		if req.ProviderID == "plugin.a" {
			return InvokeResult{}, errors.New("plugin a worker crashed")
		}
		return markerOutput(req.ProviderID), nil
	})
	router, err := NewRouter(RouterConfig{
		Graph: plugincontract.ServiceGraphRequest{Providers: []plugincontract.ServiceDescriptor{
			fallbackProvider("plugin.a", 90, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
			fallbackProvider("plugin.b", 50, plugincontract.ServicePlacementHybrid, []plugincontract.ServiceScope{plugincontract.ServiceScopeGlobal}),
		}},
		Invoker:     invoker,
		Trust:       fallbackTrust(),
		Receipts:    fallbackReceiptMemoryStore(t),
		HealthCheck: func(string) bool { return true },
		ReadOnlyOf:  fallbackReadOnlyOf(),
	})
	if err != nil {
		t.Fatalf("NewRouter failed: %v", err)
	}
	next := &recordingDispatcher{result: successResult()}
	dispatcher := NewServiceFirstDispatcher(next, router)
	tool := serviceTool(map[string]any{"serviceId": fallbackServiceID})
	result := dispatcher.Dispatch(ctx, tool, serviceInvocation(), json.RawMessage(`{"q":1}`))
	if result.Status != capability.ToolResultStatusFailed {
		t.Fatalf("派发应失败，实际=%+v", result)
	}
	if next.dispatchCount() != 0 {
		t.Fatalf("失败不得委托下层，实际=%d", next.dispatchCount())
	}
	if sideEffects != 1 {
		t.Fatalf("未获可信只读声明时不得回退，实际副作用=%d", sideEffects)
	}
	if result.Error == nil || !strings.Contains(result.Error.Message, "plugin a worker crashed") {
		t.Fatalf("错误必须原样透传：%+v", result.Error)
	}
}
