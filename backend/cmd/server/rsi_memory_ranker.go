package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/devicemesh/business"
)

// RSIMemoryRankerStrategyWriter 把已批准的 memory.ranker 快照写入 Owner 作用域
// active checkpoint。生产由 services.go 用真实业务引擎注入；未注入时该目标不得判定生效。
type RSIMemoryRankerStrategyWriter interface {
	WriteMemoryRankerStrategy(ctx context.Context, spaceID string, snapshot business.MemoryRankerStrategySnapshot) error
}

// rsiMemoryRankerStrategyWriter 通过真实业务引擎解析与召回一致的 Owner/角色作用域，
// 再以 ExpectedRevision CAS 落 checkpoint，保证「写进去的」就是「读得出来的」。
type rsiMemoryRankerStrategyWriter struct {
	engine *business.Engine
	base   business.Request
}

func (w *rsiMemoryRankerStrategyWriter) WriteMemoryRankerStrategy(ctx context.Context, spaceID string, snapshot business.MemoryRankerStrategySnapshot) error {
	if w == nil || w.engine == nil {
		return fmt.Errorf("rsi: memory ranker checkpoint writer unavailable")
	}
	request := w.base
	request.SpaceID = strings.TrimSpace(spaceID)
	request.RequestID = "rsi-memory-ranker-checkpoint/" + strings.TrimSpace(snapshot.Version)
	return w.engine.WriteMemoryRankerStrategy(ctx, request, snapshot)
}

// rsiMemoryRankerConsumer 通过真实 Engine.SearchOwnedMemories 消费 checkpoint
// active-strategy/memory.ranker，并从 ScoreDetails 读取 strategyVersion 回执。
type rsiMemoryRankerConsumer struct {
	engine *business.Engine
	base   business.Request
}

func (c rsiMemoryRankerConsumer) ConsumeStrategy(ctx context.Context, targetID, spaceID string) (RSIStrategyConsumptionEvidence, error) {
	if c.engine == nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: memory ranker consumer unavailable: engine missing")
	}
	request := c.base
	request.SpaceID = strings.TrimSpace(spaceID)
	request.RequestID = "rsi-memory-ranker-probe/" + strings.TrimSpace(targetID)
	// 空关键词匹配全部记忆，保证探针只依赖「存在可召回记忆」，不被具体措辞影响。
	page, err := c.engine.SearchOwnedMemories(ctx, request, business.MemoryManagementQuery{Mode: "keyword", Limit: 1})
	if err != nil {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("rsi: live memory ranker call: %w", err)
	}
	version := ""
	for _, detail := range page.ScoreDetails {
		if value := strings.TrimSpace(detail.StrategyVersion); value != "" {
			version = value
			break
		}
	}
	if version == "" {
		return RSIStrategyConsumptionEvidence{}, fmt.Errorf("%w: memory search returned no strategy version receipt", ErrRSIStrategyNotConsumed)
	}
	return RSIStrategyConsumptionEvidence{
		Target:          targetID,
		ConsumerKey:     "chat.memory_recall",
		ConsumedVersion: version,
		Result:          fmt.Sprintf("resources=%d", len(page.Resources)),
		Receipt:         fmt.Sprintf("verified:business:%s:%s:score-details-strategy-version=%s", targetID, version, version),
	}, nil
}
