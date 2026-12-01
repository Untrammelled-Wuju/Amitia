//go:build rsi_trust

package host_api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
)

type rsiAuditSink struct {
	startErr error
	starts   int
	records  []CallResult
}

func (s *rsiAuditSink) RecordCallStart(context.Context, CallRequest) error {
	s.starts++
	return s.startErr
}

func (s *rsiAuditSink) RecordCall(_ context.Context, _ CallRequest, result CallResult) {
	s.records = append(s.records, result)
}

func rsiRoute(method Method, level SideEffectLevel) Route {
	return Route{
		Method:          method,
		Version:         1,
		SideEffectLevel: level,
		Handler: func(context.Context, CallRequest) (CallResult, error) {
			return CallResult{Status: StatusSuccess}, nil
		},
	}
}

func rsiAllowPermission(context.Context, runtime_supervisor.RuntimeIdentity, []PermissionRequirement) error {
	return nil
}

func TestRSIAuditChainWriteSideEffectFailsClosed(t *testing.T) {
	sinkErr := errors.New("audit sink: database is locked (replica lag 17s)")
	sink := &rsiAuditSink{startErr: sinkErr}
	gateway := NewDefaultGateway()
	gateway.SetAuditWriter(sink)
	if err := gateway.RegisterRoute(rsiRoute(MethodStateCAS, SideEffectWrite)); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	result := gateway.Call(context.Background(), makeRequest(MethodStateCAS, 1, map[string]any{"value": 1}))
	if result.Status != StatusRejected {
		t.Fatalf("写副作用路由审计失败必须 Rejected，实际 status=%s", result.Status)
	}
	if result.Error == nil || result.Error.Code != ErrorCodeHostUnavailable {
		t.Fatalf("错误分类应为 host_unavailable，实际 %+v", result.Error)
	}
	if !strings.Contains(result.Error.Message, sinkErr.Error()) {
		t.Fatalf("审计 sink 原始错误未逐字透传：%s", result.Error.Message)
	}
	if sink.starts != 1 {
		t.Fatalf("审计开始写入必须被尝试一次，实际 %d", sink.starts)
	}
	if len(sink.records) != 1 || sink.records[0].Status != StatusRejected {
		t.Fatalf("拒绝结论未落审计：records=%+v", sink.records)
	}
}

func TestRSIAuditChainPermissionNotWiredRejected(t *testing.T) {
	sink := &rsiAuditSink{}
	gateway := NewDefaultGateway()
	gateway.SetAuditWriter(sink)
	if err := gateway.RegisterRoute(rsiRoute(MethodStateGet, SideEffectReadOnly)); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	result := gateway.Call(context.Background(), makeRequest(MethodStateGet, 1, map[string]any{"key": "k"}))
	if result.Status != StatusRejected {
		t.Fatalf("权限检查未接必须 Rejected，实际 status=%s", result.Status)
	}
	if result.Error == nil || result.Error.Code != ErrorCodePermissionDenied {
		t.Fatalf("错误分类应为 permission_denied，实际 %+v", result.Error)
	}
	if !strings.Contains(result.Error.Message, "permission checker not wired (fail closed)") {
		t.Fatalf("fail-closed 原文被改写：%s", result.Error.Message)
	}
	if sink.starts != 1 {
		t.Fatalf("审计开始写入必须被尝试一次，实际 %d", sink.starts)
	}
	if len(sink.records) != 1 || sink.records[0].Status != StatusRejected {
		t.Fatalf("拒绝结论未落审计：records=%+v", sink.records)
	}
}

func TestRSIAuditChainScopeDeniedStillAudited(t *testing.T) {
	sink := &rsiAuditSink{}
	gateway := NewDefaultGateway()
	gateway.SetAuditWriter(sink)
	gateway.SetPermissionChecker(PermissionCheckerFunc(rsiAllowPermission))
	gateway.SetScopeChecker(ScopeCheckerFunc(func(context.Context, runtime_supervisor.RuntimeIdentity, string, ScopePolicy) error {
		return ErrScopeDenied
	}))
	route := rsiRoute(MethodStateGet, SideEffectReadOnly)
	route.ScopePolicy = ScopePolicy{Namespaced: true}
	if err := gateway.RegisterRoute(route); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	result := gateway.Call(context.Background(), makeRequest(MethodStateGet, 1, map[string]any{"key": "k"}))
	if result.Status != StatusRejected || result.Error == nil || result.Error.Code != ErrorCodeScopeDenied {
		t.Fatalf("跨 Scope 必须 scope_denied/Rejected，实际 status=%s error=%+v", result.Status, result.Error)
	}
	if len(sink.records) != 1 || sink.records[0].Status != StatusRejected {
		t.Fatalf("scope 拒绝未落审计：records=%+v", sink.records)
	}
	if !errors.Is(result.Error, ErrScopeDenied) {
		t.Fatalf("scope 拒绝错误链断裂：%v", result.Error)
	}
}

func TestRSIAuditChainMissingSinkSkipsAuditKnownGap(t *testing.T) {
	gateway := makeTestGateway()
	if err := gateway.RegisterRoute(rsiRoute(MethodStateGet, SideEffectReadOnly)); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	result := gateway.Call(context.Background(), makeRequest(MethodStateGet, 1, map[string]any{"key": "k"}))
	if result.Status != StatusSuccess {
		t.Fatalf("未装配 AuditWriter 时网关不拦截，实际 status=%s", result.Status)
	}
	if gateway.audit != nil {
		t.Fatalf("未装配时应保持 nil，实际 %+v", gateway.audit)
	}
}
