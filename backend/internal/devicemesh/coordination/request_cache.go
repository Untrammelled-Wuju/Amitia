package coordination

import (
	"context"
	"sync"
)

// requestCache 是单次请求内共享的临时索引容器，用于避免同一请求中重复装配
// 相同的会话活动数据。它不跨请求、不改变任何对外语义。
type requestCache struct {
	mu     sync.Mutex
	values map[string]any
}

type requestCacheKey struct{}

func WithRequestCache(ctx context.Context) context.Context {
	if _, ok := ctx.Value(requestCacheKey{}).(*requestCache); ok {
		return ctx
	}
	return context.WithValue(ctx, requestCacheKey{}, &requestCache{values: make(map[string]any)})
}

func RequestCacheGet(ctx context.Context, key string) (any, bool) {
	cache, _ := ctx.Value(requestCacheKey{}).(*requestCache)
	if cache == nil {
		return nil, false
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	value, ok := cache.values[key]
	return value, ok
}

func RequestCacheSet(ctx context.Context, key string, value any) {
	cache, _ := ctx.Value(requestCacheKey{}).(*requestCache)
	if cache == nil {
		return
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.values[key] = value
}
