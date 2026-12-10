package business

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

const (
	// MemoryGraphServiceID 是记忆图谱只读检索的稳定服务标识。
	MemoryGraphServiceID = "memory.graph"
	// MemoryTimelineServiceID 是记忆时间线重排的稳定服务标识。
	MemoryTimelineServiceID = "memory.timeline"
)

// ErrMemoryProviderUnavailable 表示当前作用域内没有可替换的记忆只读 Provider，
// 调用方必须回退到 Core Owner 的默认实现，而不是把它当成一次真实失败。
var ErrMemoryProviderUnavailable = errors.New("记忆只读 Provider 不可用")

// MemoryProviderDispatchResult 携带 Provider 派发结果与真实来源标识。
// ProviderID 由路由层填写，业务层不得采信 Provider 自带的来源声明。
type MemoryProviderDispatchResult struct {
	ProviderID string
	Payload    json.RawMessage
}

// MemoryProviderDispatcher 是记忆图谱/时间线只读 Provider 的统一派发口。
// 共享路由面（providerrouter）实现本接口；未注入或目标无候选时返回
// ErrMemoryProviderUnavailable，由 Core Owner 走既有内部实现。
type MemoryProviderDispatcher interface {
	DispatchMemoryProvider(ctx context.Context, serviceID string, payload json.RawMessage) (MemoryProviderDispatchResult, error)
}

// MemoryGraphQueryRequest 是图谱只读 Provider 的窄输入契约。
type MemoryGraphQueryRequest struct {
	MemoryID string `json:"memoryId"`
	Depth    int    `json:"depth"`
}

// MemoryGraphProviderPayload 是图谱只读 Provider 的窄输出契约。
type MemoryGraphProviderPayload struct {
	Resources []coordination.Resource `json:"resources"`
}

// MemoryTimelineRerankRequest 是时间线重排 Provider 的窄输入契约。
type MemoryTimelineRerankRequest struct {
	Query      string                            `json:"query"`
	Candidates []MemoryScoreCandidate            `json:"candidates"`
	Metadata   map[string]MemoryTemporalMetadata `json:"metadata"`
	Now        time.Time                         `json:"now"`
}

// MemoryTimelineProviderPayload 是时间线重排 Provider 的窄输出契约。
type MemoryTimelineProviderPayload struct {
	Scores map[string]MemoryScoreResult `json:"scores"`
}

// SetMemoryProviderDispatcher 注入记忆只读 Provider 派发器。
// 传入 nil 等价于恢复「无 Provider」的 Core 默认路径。
func (e *Engine) SetMemoryProviderDispatcher(dispatcher MemoryProviderDispatcher) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.memoryProviderDispatcher = dispatcher
	e.mu.Unlock()
}

func (e *Engine) currentMemoryProviderDispatcher() MemoryProviderDispatcher {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.memoryProviderDispatcher
}

// dispatchOwnedMemoryGraph 尝试经 Provider 接缝读取图谱；handled=false 表示
// 当前无可接管 Provider，调用方必须继续 Core 默认实现。
func (e *Engine) dispatchOwnedMemoryGraph(ctx context.Context, scope coordination.ExecutionScope, id string, depth int) ([]coordination.Resource, bool, error) {
	dispatcher := e.currentMemoryProviderDispatcher()
	if dispatcher == nil {
		return nil, false, nil
	}
	payload, err := json.Marshal(MemoryGraphQueryRequest{MemoryID: id, Depth: depth})
	if err != nil {
		return nil, false, err
	}
	result, err := dispatcher.DispatchMemoryProvider(ctx, MemoryGraphServiceID, payload)
	if errors.Is(err, ErrMemoryProviderUnavailable) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var decoded MemoryGraphProviderPayload
	if err := json.Unmarshal(result.Payload, &decoded); err != nil {
		return nil, false, err
	}
	return filterOwnedGraphResources(decoded.Resources, scope), true, nil
}

// filterOwnedGraphResources 丢弃越权或不可用的图谱记录：Owner 归属必须与当前
// ExecutionScope 一致，且记录未删除、仍在有效期内。跨 space/设备的结果一律不返回。
func filterOwnedGraphResources(resources []coordination.Resource, scope coordination.ExecutionScope) []coordination.Resource {
	selected := []coordination.Resource{}
	now := time.Now()
	roleID := coordination.StorageRole(scope, "graph")
	for _, resource := range resources {
		if resource.Deleted || resource.OwnerID != scope.ResourceOwnerID || resource.RoleID != roleID || !coordination.ResourceUsable(resource.Body, now) {
			continue
		}
		selected = append(selected, resource)
	}
	return selected
}

// rerankOwnedMemoryScores 是时间线重排的统一入口：存在可接管 Provider 时经接缝
// 派发并只保留本次候选集合内的分数，否则逐字复用 Core 的 RerankMemoryScores。
func (e *Engine) rerankOwnedMemoryScores(ctx context.Context, scope coordination.ExecutionScope, query string, candidates []MemoryScoreCandidate, metadata map[string]MemoryTemporalMetadata, now time.Time) (map[string]MemoryScoreResult, error) {
	dispatcher := e.currentMemoryProviderDispatcher()
	if dispatcher != nil {
		payload, err := json.Marshal(MemoryTimelineRerankRequest{Query: query, Candidates: candidates, Metadata: metadata, Now: now})
		if err != nil {
			return nil, err
		}
		result, err := dispatcher.DispatchMemoryProvider(ctx, MemoryTimelineServiceID, payload)
		if errors.Is(err, ErrMemoryProviderUnavailable) {
			return RerankMemoryScores(ctx, query, candidates, metadata, now)
		}
		if err != nil {
			return nil, err
		}
		var decoded MemoryTimelineProviderPayload
		if err := json.Unmarshal(result.Payload, &decoded); err != nil {
			return nil, err
		}
		return filterOwnedTimelineScores(decoded.Scores, candidates), nil
	}
	return RerankMemoryScores(ctx, query, candidates, metadata, now)
}

// filterOwnedTimelineScores 只保留本次已授权候选集合的分数，Provider 多报的
// 任何 memoryId 一律丢弃，避免越权记忆经重排结果侧泄漏。
func filterOwnedTimelineScores(scores map[string]MemoryScoreResult, candidates []MemoryScoreCandidate) map[string]MemoryScoreResult {
	allowed := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		allowed[strings.TrimSpace(candidate.MemoryID)] = true
	}
	filtered := make(map[string]MemoryScoreResult, len(scores))
	for id, score := range scores {
		if allowed[strings.TrimSpace(id)] {
			filtered[id] = score
		}
	}
	return filtered
}
