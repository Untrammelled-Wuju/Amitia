package business

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/coordination"
)

const (
	// MemoryRankerStrategyTarget 是记忆排名策略目标的稳定标识，与 interaction 的策略契约登记一致。
	MemoryRankerStrategyTarget = "memory.ranker"
	// MemoryRankerStrategyContractVersion 是记忆排名策略必须声明的契约版本。
	MemoryRankerStrategyContractVersion = "strategy-v1"
)

// MemoryRankerStrategySnapshot 是显式批准的记忆排名策略稳定快照。
// 字段与 interaction.StrategyCandidateConfig 完全同构，同一份策略产物可直接作为 Owner 作用域 checkpoint 注入。
type MemoryRankerStrategySnapshot struct {
	Target          string  `json:"target"`
	Version         string  `json:"version"`
	ContractVersion string  `json:"contractVersion"`
	SnapshotHash    string  `json:"snapshotHash,omitempty"`
	VectorWeight    float64 `json:"vectorWeight"`
	KeywordWeight   float64 `json:"keywordWeight"`
	RecencyWeight   float64 `json:"recencyWeight"`
	TopK            int     `json:"topK"`
}

type memoryRankingWeights struct {
	Semantic      float64 `json:"semantic"`
	Keyword       float64 `json:"keyword"`
	Importance    float64 `json:"importance"`
	Confidence    float64 `json:"confidence"`
	Strength      float64 `json:"strength"`
	Recency       float64 `json:"recency"`
	Verification  float64 `json:"verification"`
	Reinforcement float64 `json:"reinforcement"`
	Utility       float64 `json:"utility"`
	Validity      float64 `json:"validity"`
}

type memoryRankingProfile struct {
	Weights     memoryRankingWeights `json:"weights"`
	SampleCount int                  `json:"sampleCount"`
	UpdatedAt   string               `json:"updatedAt"`
	// StrategyVersion/StrategyTopK 记录当前实际生效的显式策略快照版本，便于业务调用核查。
	StrategyVersion string `json:"strategyVersion,omitempty"`
	StrategyTopK    int    `json:"strategyTopK,omitempty"`
}

type memoryRetrievalFeatures struct {
	Semantic      float64 `json:"semantic"`
	Keyword       float64 `json:"keyword"`
	Importance    float64 `json:"importance"`
	Confidence    float64 `json:"confidence"`
	Strength      float64 `json:"strength"`
	Recency       float64 `json:"recency"`
	Verification  float64 `json:"verification"`
	Reinforcement float64 `json:"reinforcement"`
	Utility       float64 `json:"utility"`
	Validity      float64 `json:"validity"`
}

func defaultMemoryRankingWeights() memoryRankingWeights {
	return memoryRankingWeights{Semantic: .44, Keyword: .16, Importance: .10, Confidence: .06, Strength: .08, Recency: .04, Verification: .04, Reinforcement: .02, Utility: .03, Validity: .03}
}

func (w memoryRankingWeights) normalize() memoryRankingWeights {
	values := []*float64{&w.Semantic, &w.Keyword, &w.Importance, &w.Confidence, &w.Strength, &w.Recency, &w.Verification, &w.Reinforcement, &w.Utility, &w.Validity}
	sum := 0.0
	for _, value := range values {
		*value = math.Max(.005, math.Min(.5, *value))
		sum += *value
	}
	if sum <= 0 {
		return defaultMemoryRankingWeights()
	}
	for _, value := range values {
		*value /= sum
	}
	return w
}

func (w memoryRankingWeights) vector() []float64 {
	return []float64{w.Semantic, w.Keyword, w.Importance, w.Confidence, w.Strength, w.Recency, w.Verification, w.Reinforcement, w.Utility, w.Validity}
}

func (f memoryRetrievalFeatures) vector() []float64 {
	return []float64{f.Semantic, f.Keyword, f.Importance, f.Confidence, f.Strength, f.Recency, f.Verification, f.Reinforcement, f.Utility, f.Validity}
}

func (e *Engine) memoryRankingProfile(ctx context.Context, scope coordination.ExecutionScope) (memoryRankingProfile, *coordination.Resource, error) {
	profile, resource, err := e.learnedMemoryRankingProfile(ctx, scope)
	if err != nil {
		return profile, resource, err
	}
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return profile, resource, nil
	}
	// 显式已批准策略优先于反馈学习：只覆盖策略声明的三个维度，其余维度继续沿用学习结果。
	strategyResource, err := port.Resource(ctx, scope, "checkpoint", MemoryRankerStrategyResourceID(MemoryRankerStrategyTarget))
	if err != nil {
		return profile, resource, err
	}
	if strategyResource == nil || strategyResource.Deleted {
		return profile, resource, nil
	}
	snapshot, err := parseMemoryRankerStrategy(strategyResource.Body)
	if err != nil {
		return memoryRankingProfile{}, resource, err
	}
	profile.Weights = applyMemoryRankerStrategyWeights(profile.Weights, snapshot)
	profile.StrategyVersion = snapshot.Version
	profile.StrategyTopK = snapshot.TopK
	return profile, resource, nil
}

// learnedMemoryRankingProfile 只读取反馈学习得到的权重档案，不叠加显式策略。
// 反馈写入必须以学习档案为基准，避免把显式策略权重误当成学习结果持久化。
func (e *Engine) learnedMemoryRankingProfile(ctx context.Context, scope coordination.ExecutionScope) (memoryRankingProfile, *coordination.Resource, error) {
	profile := memoryRankingProfile{Weights: defaultMemoryRankingWeights()}
	port, ok := e.data.(coordination.ResourcePort)
	if !ok {
		return profile, nil, nil
	}
	resource, err := port.Resource(ctx, scope, "checkpoint", "memory-ranking-profile/"+scope.RoleID)
	if err != nil {
		return profile, resource, err
	}
	if resource == nil || resource.Deleted {
		return profile, resource, nil
	}
	if err := json.Unmarshal(resource.Body, &profile); err != nil {
		return memoryRankingProfile{}, resource, err
	}
	profile.Weights = profile.Weights.normalize()
	return profile, resource, nil
}

// MemoryRankerStrategyResourceID 返回 Owner 作用域内承载 active 策略快照的 checkpoint 资源 ID。
func MemoryRankerStrategyResourceID(target string) string {
	return "active-strategy/" + strings.TrimSpace(target)
}

// parseMemoryRankerStrategy 校验策略快照的契约身份与字段范围；不合规即拒绝，不得静默降级。
func parseMemoryRankerStrategy(raw json.RawMessage) (MemoryRankerStrategySnapshot, error) {
	var snapshot MemoryRankerStrategySnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return MemoryRankerStrategySnapshot{}, err
	}
	if strings.TrimSpace(snapshot.Target) != MemoryRankerStrategyTarget {
		return MemoryRankerStrategySnapshot{}, fmt.Errorf("记忆排名策略目标不匹配: got=%s want=%s", snapshot.Target, MemoryRankerStrategyTarget)
	}
	if strings.TrimSpace(snapshot.ContractVersion) != MemoryRankerStrategyContractVersion {
		return MemoryRankerStrategySnapshot{}, fmt.Errorf("记忆排名策略契约版本不匹配: got=%s want=%s", snapshot.ContractVersion, MemoryRankerStrategyContractVersion)
	}
	if math.IsNaN(snapshot.VectorWeight) || math.IsInf(snapshot.VectorWeight, 0) || math.IsNaN(snapshot.KeywordWeight) || math.IsInf(snapshot.KeywordWeight, 0) || math.IsNaN(snapshot.RecencyWeight) || math.IsInf(snapshot.RecencyWeight, 0) {
		return MemoryRankerStrategySnapshot{}, fmt.Errorf("记忆排名策略权重必须有限: %+v", snapshot)
	}
	if snapshot.VectorWeight < 0 || snapshot.KeywordWeight < 0 || snapshot.RecencyWeight < 0 || snapshot.VectorWeight+snapshot.KeywordWeight+snapshot.RecencyWeight <= 0 {
		return MemoryRankerStrategySnapshot{}, fmt.Errorf("记忆排名策略权重非法: %+v", snapshot)
	}
	if snapshot.TopK <= 0 || snapshot.TopK > 200 {
		return MemoryRankerStrategySnapshot{}, fmt.Errorf("记忆排名策略 topK=%d 越界 1..200", snapshot.TopK)
	}
	return snapshot, nil
}

// applyMemoryRankerStrategyWeights 把显式策略的 vectorWeight/keywordWeight/recencyWeight
// 映射到现有十维特征的 Semantic/Keyword/Recency 维度，其余维度保留反馈学习结果。
func applyMemoryRankerStrategyWeights(base memoryRankingWeights, snapshot MemoryRankerStrategySnapshot) memoryRankingWeights {
	base.Semantic = snapshot.VectorWeight
	base.Keyword = snapshot.KeywordWeight
	base.Recency = snapshot.RecencyWeight
	return base.normalize()
}

func (e *Engine) memoryRankingProfileMutation(ctx context.Context, scope coordination.ExecutionScope, memoryDocument map[string]json.RawMessage, feedback string, now time.Time) (*coordination.Mutation, error) {
	profile, resource, err := e.learnedMemoryRankingProfile(ctx, scope)
	if err != nil {
		return nil, err
	}
	features := memoryRetrievalFeatures{Semantic: .5, Keyword: .5}
	if raw, exists := memoryDocument["lastRetrievalFeatures"]; exists {
		if err := json.Unmarshal(raw, &features); err != nil {
			return nil, err
		}
	}
	weights, featureValues := profile.Weights.vector(), features.vector()
	predicted := .5
	for index := range weights {
		predicted += weights[index] * (featureValues[index] - .5)
	}
	predicted = math.Max(0, math.Min(1, predicted))
	label := 1.0
	if feedback == "not_helpful" {
		label = 0
	}
	rate := .08
	for index := range weights {
		weights[index] += rate * (label - predicted) * (featureValues[index] - .5)
	}
	profile.SampleCount++
	profile.UpdatedAt = now.UTC().Format(time.RFC3339Nano)
	profile.Weights = memoryRankingWeights{
		Semantic: weights[0], Keyword: weights[1], Importance: weights[2], Confidence: weights[3], Strength: weights[4],
		Recency: weights[5], Verification: weights[6], Reinforcement: weights[7], Utility: weights[8], Validity: weights[9],
	}.normalize()
	revision := int64(0)
	if resource != nil && !resource.Deleted {
		revision = resource.Revision
	}
	mutation := coordination.Mutation{Kind: "checkpoint", ID: "memory-ranking-profile/" + scope.RoleID, RoleID: scope.RoleID, ExpectedRevision: revision, Body: body(profile)}
	return &mutation, nil
}

// StrategyCheckpointPort 是写入 active 策略 checkpoint 所需的最小端口：
// 读取当前 revision 并提交带 ExpectedRevision 的 mutation。
type StrategyCheckpointPort interface {
	coordination.ResourcePort
	Commit(context.Context, coordination.Commit) (coordination.Acknowledgement, error)
}

// WriteMemoryRankerStrategyCheckpoint 在给定 Owner 作用域内以 ExpectedRevision CAS
// 写入已校验的 active 策略快照。快照先经 parseMemoryRankerStrategy 复核，非法产物绝不落盘；
// 与现有 checkpoint 内容完全一致时幂等返回，不制造无意义的 revision 增长。
func WriteMemoryRankerStrategyCheckpoint(ctx context.Context, port StrategyCheckpointPort, scope coordination.ExecutionScope, snapshot MemoryRankerStrategySnapshot) error {
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	if _, err := parseMemoryRankerStrategy(encoded); err != nil {
		return err
	}
	resource, err := port.Resource(ctx, scope, "checkpoint", MemoryRankerStrategyResourceID(snapshot.Target))
	if err != nil {
		return err
	}
	if resource != nil && !resource.Deleted && bytes.Equal(resource.Body, encoded) {
		return nil
	}
	revision := int64(0)
	if resource != nil {
		revision = resource.Revision
	}
	_, err = port.Commit(ctx, coordination.Commit{Scope: scope, Mutations: []coordination.Mutation{{
		Kind: "checkpoint", ID: MemoryRankerStrategyResourceID(snapshot.Target), RoleID: scope.RoleID,
		ExpectedRevision: revision, Body: encoded,
	}}})
	return err
}

// WriteMemoryRankerStrategy 用与记忆召回一致的 Owner 作用域解析，把已批准策略快照落到
// active-strategy/memory.ranker checkpoint。RoleID 为空时按设备当前选中的角色解析，与
// SearchOwnedMemories 的默认角色语义保持一致；写失败原样上抛，不静默降级。
func (e *Engine) WriteMemoryRankerStrategy(ctx context.Context, request Request, snapshot MemoryRankerStrategySnapshot) error {
	if e == nil {
		return errors.New("设备归属业务不可用")
	}
	ctx, scope, finish, err := e.memoryManagementScope(ctx, request, false)
	if err != nil {
		return err
	}
	defer finish()
	port, ok := e.data.(StrategyCheckpointPort)
	if !ok {
		return errors.New("设备数据来源不支持策略 checkpoint 写入")
	}
	return WriteMemoryRankerStrategyCheckpoint(ctx, port, scope, snapshot)
}
