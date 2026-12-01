//go:build rsi_trust

package host_api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
)

const rsiSecretToken = "sk-live-rsi-9f3a2b7c4d5e"

func rsiMinimalRoute(method Method, version int) Route {
	return Route{
		Method:          method,
		Version:         version,
		ScopePolicy:     ScopePolicy{Namespaced: true},
		SideEffectLevel: SideEffectReadOnly,
		Handler: func(context.Context, CallRequest) (CallResult, error) {
			return CallResult{Status: StatusSuccess}, nil
		},
	}
}

func TestRSIHostAPIMinimalUnregisteredMethodRejected(t *testing.T) {
	sink := &rsiAuditSink{}
	gateway := makeTestGateway()
	gateway.SetAuditWriter(sink)
	request := makeRequest(Method("host.undeclared.method"), 1, map[string]any{"apiKey": rsiSecretToken})
	result := gateway.Call(context.Background(), request)
	if result.Status != StatusFailed {
		t.Fatalf("未注册方法必须 failed，实际 status=%s", result.Status)
	}
	if result.Error == nil || result.Error.Code != ErrorCodeMethodNotFound {
		t.Fatalf("错误分类应为 method_not_found，实际 %+v", result.Error)
	}
	if !strings.Contains(result.Error.Message, "host.undeclared.method") {
		t.Fatalf("错误消息必须点名被拒方法：%s", result.Error.Message)
	}
	if strings.Contains(result.Error.Message, rsiSecretToken) {
		t.Fatalf("错误消息泄露 token：%s", result.Error.Message)
	}
	if len(sink.records) != 1 || sink.records[0].Status != StatusFailed {
		t.Fatalf("未注册方法拒绝未留审计：records=%+v", sink.records)
	}
}

func TestRSIHostAPIMinimalVersionMismatchRejected(t *testing.T) {
	gateway := makeTestGateway()
	if err := gateway.RegisterRoute(rsiMinimalRoute(MethodStateGet, 1)); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	request := makeRequest(MethodStateGet, 2, map[string]any{"key": "k"})
	result := gateway.Call(context.Background(), request)
	if result.Status != StatusFailed {
		t.Fatalf("版本不匹配必须 failed，实际 status=%s", result.Status)
	}
	if result.Error == nil {
		t.Fatal("版本不匹配必须返回错误")
	}
	if !strings.Contains(result.Error.Message, "v2") {
		t.Fatalf("错误消息必须点名请求版本：%s", result.Error.Message)
	}
	if result.Error.Code != ErrorCodeMethodNotFound {
		t.Fatalf("当前实现把版本不匹配归入 %s（ErrorCodeVersionUnsupported 未被 Call 使用）", result.Error.Code)
	}
}

func TestRSIHostAPIMinimalCrossScopeRejected(t *testing.T) {
	foreign := &scope.ScopeSnapshot{
		SnapshotID:  "scope-foreign-1",
		ExtensionID: "com.example/other",
		ModuleID:    "main",
		Generation:  1,
	}
	gateway := makeTestGateway()
	gateway.SetScopeChecker(NewManagerScopeChecker(stubScopeManager{}, stubScopeSnapshotStore{
		snapshots: map[string]*scope.ScopeSnapshot{"scope-foreign-1": foreign},
	}))
	if err := gateway.RegisterRoute(rsiMinimalRoute(MethodStateGet, 1)); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	request := makeRequest(MethodStateGet, 1, map[string]any{"key": "k"})
	request.ScopeSnapshotID = "scope-foreign-1"
	result := gateway.Call(context.Background(), request)
	if result.Status != StatusRejected {
		t.Fatalf("跨 Scope 调用必须 rejected，实际 status=%s", result.Status)
	}
	if result.Error == nil || result.Error.Code != ErrorCodeScopeDenied {
		t.Fatalf("错误分类应为 scope_denied，实际 %+v", result.Error)
	}
	if !strings.Contains(result.Error.Message, "does not match caller") {
		t.Fatalf("跨扩展快照拒绝原因被改写：%s", result.Error.Message)
	}
	if !errors.Is(result.Error, ErrScopeDenied) {
		t.Fatalf("scope 拒绝错误链断裂：%v", result.Error)
	}
}

func TestRSIHostAPIMinimalPermissionDenialDoesNotLeakToken(t *testing.T) {
	gateway := makeTestGateway()
	gateway.SetPermissionChecker(PermissionCheckerFunc(func(context.Context, runtime_supervisor.RuntimeIdentity, []PermissionRequirement) error {
		return errors.New("missing grant for storage.state.read")
	}))
	if err := gateway.RegisterRoute(rsiMinimalRoute(MethodStateGet, 1)); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	request := makeRequest(MethodStateGet, 1, map[string]any{"apiKey": rsiSecretToken, "secret": rsiSecretToken})
	result := gateway.Call(context.Background(), request)
	if result.Status != StatusRejected || result.Error == nil {
		t.Fatalf("无权限调用必须 rejected，实际 status=%s error=%+v", result.Status, result.Error)
	}
	if strings.Contains(result.Error.Message, rsiSecretToken) {
		t.Fatalf("拒绝消息泄露 token：%s", result.Error.Message)
	}
	if !strings.Contains(result.Error.Message, "missing grant for storage.state.read") {
		t.Fatalf("拒绝原因未透传：%s", result.Error.Message)
	}
}

func TestRSIHostAPIMinimalTargetScopeWithoutCheckerFailsClosed(t *testing.T) {
	gateway := makeTestGateway()
	if err := gateway.RegisterRoute(rsiMinimalRoute(MethodStateGet, 1)); err != nil {
		t.Fatalf("注册路由失败：%v", err)
	}
	request := makeRequest(MethodStateGet, 1, map[string]any{"key": "k"})
	request.TargetScopeSnapshotID = "scope-target-1"
	result := gateway.Call(context.Background(), request)
	if result.Status != StatusRejected || result.Error == nil || result.Error.Code != ErrorCodeScopeDenied {
		t.Fatalf("目标 Scope 无检查器必须 scope_denied，实际 status=%s error=%+v", result.Status, result.Error)
	}
	if !strings.Contains(result.Error.Message, "requires a target scope checker (fail closed)") {
		t.Fatalf("fail-closed 原文被改写：%s", result.Error.Message)
	}
}
