package providerrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// BusinessCallerRequest 是 Owner 边界（内核 ProviderInvoker / host.provider.invoke）
// 发起的业务直接调用请求。Target 为服务标识，Action 为可选动作名，Payload 为原始
// JSON 输入；三者均按原样透传，不做裁剪或改写。
type BusinessCallerRequest struct {
	Target  string
	Action  string
	Payload json.RawMessage
}

// BusinessCallerResponse 与内核 ProviderInvokeResponse 同形：Success 表示本次调用
// 是否成功，Result 为原始 JSON 输出。失败时错误原样返回，不吞 cause。
type BusinessCallerResponse struct {
	Success bool
	Result  json.RawMessage
}

// DirectCaller 是内置实现的内部方法执行口：只允许执行内部方法，不允许再回到路由
// 适配器。BusinessCallerAdapter 刻意不实现本接口，因此无法把自身当作直连叶子注入，
// 从类型系统层面排除 adapter→自身递归。
type DirectCaller interface {
	InvokeDirect(ctx context.Context, req BusinessCallerRequest) (BusinessCallerResponse, error)
}

type businessCallerContextKey struct{}

// BusinessCallerAdapter 是 Owner 边界的真实路由适配器：
//   - 目标在服务图中可替代时，经 Router.Dispatch 选主并落地回执；
//   - 目标不在图中（内置实现/未声明服务）时，直接执行内部方法，保持既有语义；
//   - 每次路由都重新做信任/授权检查与 generation 校验，快照缓存只缓存图本身。
//
// 每次业务调用生成独立的 invocationId/idempotencyKey，因此同一目标的新调用不会
// 复用旧 provider 的回执，切换后新调用必然使用新 generation。
type BusinessCallerAdapter struct {
	router *Router
	direct DirectCaller
}

func NewBusinessCallerAdapter(router *Router, direct DirectCaller) (*BusinessCallerAdapter, error) {
	if router == nil {
		return nil, errors.New("providerrouter: 业务调用适配器必须提供 Router")
	}
	if direct == nil {
		return nil, errors.New("providerrouter: 业务调用适配器必须提供直连内部方法执行口")
	}
	return &BusinessCallerAdapter{router: router, direct: direct}, nil
}

func (a *BusinessCallerAdapter) Invoke(ctx context.Context, req BusinessCallerRequest) (BusinessCallerResponse, error) {
	if a == nil {
		return BusinessCallerResponse{}, errors.New("providerrouter: 业务调用适配器未初始化")
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		return BusinessCallerResponse{}, errors.New("providerrouter: 业务调用目标不能为空")
	}
	if _, reentrant := ctx.Value(businessCallerContextKey{}).(bool); reentrant {
		return BusinessCallerResponse{}, fmt.Errorf("providerrouter: 业务调用适配器重入自身，拒绝递归：target=%q", target)
	}
	ctx = context.WithValue(ctx, businessCallerContextKey{}, true)

	if !a.router.Routable(ctx, target) {
		return a.direct.InvokeDirect(ctx, req)
	}

	invocationID := "biz-" + uuid.NewString()
	result, err := a.router.Dispatch(ctx, DispatchRequest{
		ServiceID:      target,
		ScopeKey:       "global",
		InvocationID:   invocationID,
		IdempotencyKey: invocationID,
		Input:          req.Payload,
	})
	if err != nil {
		return BusinessCallerResponse{}, err
	}
	return BusinessCallerResponse{Success: true, Result: result.Output}, nil
}

// InvalidateGeneration 供业务属主在切换 provider/策略后显式失效快照与 generation；
// 返回新的 generation。
func (a *BusinessCallerAdapter) InvalidateGeneration() uint64 {
	if a == nil || a.router == nil {
		return 0
	}
	return a.router.InvalidateGeneration()
}

func (a *BusinessCallerAdapter) CacheStats() RouterCacheStats {
	if a == nil || a.router == nil {
		return RouterCacheStats{}
	}
	return a.router.CacheStats()
}
