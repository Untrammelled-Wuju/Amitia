package knowledge

import (
	"context"
	"math"
	"strings"
)

// 知识检索消费者契约常量与 interaction 的策略目标登记保持一致。
// knowledge 包不反向依赖 evolution/interaction 域，因此以本地只读副本固化契约标识。
const (
	// KnowledgeSearchConsumerKey 是唯一允许被知识检索消费的策略消费者键。
	KnowledgeSearchConsumerKey = "knowledge.search"
	// RetrievalStrategyContractVersion 是检索类策略必须声明的契约版本。
	RetrievalStrategyContractVersion = "strategy-v1"
	// RetrievalStrategyTargetSemantic 是语义排序策略目标。
	RetrievalStrategyTargetSemantic = "semantic.ranking"
	// RetrievalStrategyTargetCore 是核心检索策略目标。
	RetrievalStrategyTargetCore = "core.strategy"
)

// KnowledgeSearchStrategy 是注入知识检索的策略稳定快照。
// 字段与 interaction.StrategyCandidateConfig 同构；ConsumerKey 由权威登记提供，本地再次校验以防越界消费。
type KnowledgeSearchStrategy struct {
	Target          string  `json:"target"`
	Version         string  `json:"version"`
	ContractVersion string  `json:"contractVersion"`
	ConsumerKey     string  `json:"consumerKey,omitempty"`
	SnapshotHash    string  `json:"snapshotHash,omitempty"`
	VectorWeight    float64 `json:"vectorWeight"`
	KeywordWeight   float64 `json:"keywordWeight"`
	RecencyWeight   float64 `json:"recencyWeight"`
	TopK            int     `json:"topK"`
}

// KnowledgeSearchStrategySource 是 active 策略快照提供者；由 R03-04 的 StrategyCandidateLoader 适配实现。
type KnowledgeSearchStrategySource interface {
	ActiveKnowledgeSearchStrategy(ctx context.Context) (KnowledgeSearchStrategy, bool)
}

// AdaptsToKnowledgeSearch 校验快照是否真正适配知识检索契约：
// 目标必须属于检索族且未登记给其他消费者，消费者键与契约版本必须匹配，字段范围必须合法。
func (s KnowledgeSearchStrategy) AdaptsToKnowledgeSearch() bool {
	target := strings.TrimSpace(s.Target)
	if target != RetrievalStrategyTargetCore && target != RetrievalStrategyTargetSemantic && !strings.HasPrefix(target, RetrievalStrategyTargetCore+".") {
		return false
	}
	if strings.TrimSpace(s.ConsumerKey) != KnowledgeSearchConsumerKey {
		return false
	}
	if strings.TrimSpace(s.ContractVersion) != RetrievalStrategyContractVersion {
		return false
	}
	if math.IsNaN(s.VectorWeight) || math.IsInf(s.VectorWeight, 0) || math.IsNaN(s.KeywordWeight) || math.IsInf(s.KeywordWeight, 0) || math.IsNaN(s.RecencyWeight) || math.IsInf(s.RecencyWeight, 0) {
		return false
	}
	if s.VectorWeight < 0 || s.KeywordWeight < 0 || s.RecencyWeight < 0 || s.VectorWeight+s.KeywordWeight+s.RecencyWeight <= 0 {
		return false
	}
	if s.TopK <= 0 || s.TopK > 200 {
		return false
	}
	return true
}

// ResolveKnowledgeSearchStrategy 将主动注入的策略映射到本次检索的确定性参数：
// vectorWeight→DenseWeight、keywordWeight→SparseWeight、topK→结果上限。
// 不适配的策略一律忽略并返回原请求，绝不部分生效；返回策略版本供业务回执核查。
func ResolveKnowledgeSearchStrategy(req SearchRequest, limit int, strategy KnowledgeSearchStrategy, active bool) (SearchRequest, int, string) {
	if !active || !strategy.AdaptsToKnowledgeSearch() {
		return req, limit, ""
	}
	req.DenseWeight = strategy.VectorWeight
	req.SparseWeight = strategy.KeywordWeight
	if strategy.TopK > 0 && strategy.TopK < limit {
		limit = strategy.TopK
	}
	return req, limit, strings.TrimSpace(strategy.Version)
}

func clampStrategyWeight(value float64) float64 {
	if value < 0.1 {
		return 0.1
	}
	if value > 3 {
		return 3
	}
	return value
}

// applyStrategyRecency 仅在显式策略声明 recencyWeight 时启用时效通道：
// 在融合相关性上按候选有效时间做 min-max 归一后加权混合，默认路径（无策略）完全不受影响。
func applyStrategyRecency(candidates []evidenceCandidate, weight float64) {
	if weight <= 0 || len(candidates) < 2 {
		return
	}
	oldest, newest := int64(math.MaxInt64), int64(math.MinInt64)
	for i := range candidates {
		effective := candidateEffectiveTime(candidates[i])
		if effective < oldest {
			oldest = effective
		}
		if effective > newest {
			newest = effective
		}
	}
	if newest <= oldest {
		return
	}
	for i := range candidates {
		ratio := float64(candidateEffectiveTime(candidates[i])-oldest) / float64(newest-oldest)
		candidates[i].relevance = (1-weight)*candidates[i].relevance + weight*ratio
	}
}
