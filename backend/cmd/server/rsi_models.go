package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/chat"
	coreeval "github.com/u-ai/backend/internal/evaluation"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotiondecision "github.com/u-ai/backend/internal/promotion/decision"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	coresystem "github.com/u-ai/backend/internal/system"
	"strings"
)

type RSIReflectRequest struct {
	Scope       interaction.InteractionScope `json:"scope"`
	Summary     string                       `json:"summary"`
	ToolID      string                       `json:"toolId"`
	Outcome     string                       `json:"outcome"`
	Force       bool                         `json:"force"`
	Observation string                       `json:"observationId"`
}

type RSIReflectionRecord struct {
	ID            string   `json:"id"`
	ScopeKey      string   `json:"scopeKey"`
	Triggered     bool     `json:"triggered"`
	TriggerKinds  []string `json:"triggerKinds,omitempty"`
	Suppressed    bool     `json:"suppressed"`
	TriggerReason string   `json:"triggerReason,omitempty"`
	CandidateID   string   `json:"candidateId,omitempty"`
	Significant   bool     `json:"significant"`
	Approved      bool     `json:"approved"`
	Escalated     bool     `json:"escalated"`
	OutboxEventID string   `json:"outboxEventId,omitempty"`
	Error         string   `json:"error,omitempty"`
	RecordedAt    string   `json:"recordedAt"`
}

type RSIEvolutionCycleRequest struct {
	TargetKind         string                          `json:"targetKind"`
	TargetID           string                          `json:"targetId"`
	Objective          string                          `json:"objective"`
	StrategyKey        string                          `json:"strategyKey"`
	Source             string                          `json:"source"`
	SourceRevision     string                          `json:"sourceRevision"`
	Explicit           bool                            `json:"explicit"`
	Provenance         []chat.Provenance               `json:"provenance"`
	SpaceID            string                          `json:"-"`
	GoalID             string                          `json:"-"`
	ApprovalID         string                          `json:"approvalId,omitempty"`
	ApproverID         string                          `json:"approverId"`
	ApproverType       string                          `json:"approverType"`
	ExpectedRevision   *uint64                         `json:"expectedRevision,omitempty"`
	Spec               string                          `json:"spec"`
	Notes              string                          `json:"notes"`
	Payload            map[string]string               `json:"payload,omitempty"`
	BudgetLimit        int                             `json:"budgetLimit"`
	BudgetCostUnits    int                             `json:"budgetCostUnits,omitempty"`
	StopSignal         string                          `json:"stopSignal"`
	SideEffects        []capability.RecordedSideEffect `json:"sideEffects"`
	Predictions        []coreeval.Prediction           `json:"predictions"`
	MeasuredCases      []coreeval.MeasuredCase         `json:"measuredCases"`
	StrategyBenchmarks []StrategyBenchmarkCase         `json:"-"`
	SimulateEscape     string                          `json:"simulateWorkspaceEscape"`
	ConvertFromKind    string                          `json:"convertFromKind"`
	// NextRound 是 Meta 规划器给出的有序候选与决定摘要，由 campaign runner
	// 显式填充；用户 Payload 中的同名决策键会被剥离，不能伪造策略决策。
	NextRound *RSINextRoundExecution `json:"-"`
}

// RSINextRoundExecution 承载 PlanNextRoundCandidates 的真实决策输入。
type RSINextRoundExecution struct {
	CandidateIDs          []string
	DecisionDigest        string
	PolicyDigest          string
	StopReason            string
	TotalCostMicro        int64
	PerCandidateCostMicro int64
	MaxExpansions         int
}

var rsiReservedNextRoundPayloadKeys = []string{
	"nextroundcandidateids",
	"nextrounddecisiondigest",
	"nextroundstopreason",
	"nextroundpolicydigest",
	"nextroundselectedid",
	"nextroundselectedreuse",
	"nextroundqueue",
	"nextroundplanerror",
}

func stripReservedNextRoundPayload(payload map[string]string) {
	for key := range payload {
		cleaned := strings.ToLower(strings.TrimSpace(key))
		for _, reserved := range rsiReservedNextRoundPayloadKeys {
			if cleaned == reserved {
				delete(payload, key)
				break
			}
		}
	}
}

func applyNextRoundExecutionPayload(payload map[string]string, execution *RSINextRoundExecution, selection interaction.NextRoundSelection) {
	if execution == nil {
		return
	}
	if len(execution.CandidateIDs) > 0 {
		payload["nextRoundCandidateIds"] = strings.Join(execution.CandidateIDs, ",")
	}
	if digest := strings.TrimSpace(execution.DecisionDigest); digest != "" {
		payload["nextRoundDecisionDigest"] = digest
	}
	if digest := strings.TrimSpace(execution.PolicyDigest); digest != "" {
		payload["nextRoundPolicyDigest"] = digest
	}
	if reason := strings.TrimSpace(execution.StopReason); reason != "" {
		payload["nextRoundStopReason"] = reason
	}
	if ids := selection.QueueIDs(); len(ids) > 0 {
		payload["nextRoundQueue"] = strings.Join(ids, ",")
	}
	if selected := strings.TrimSpace(selection.SelectedID); selected != "" {
		payload["nextRoundSelectedId"] = selected
		payload["nextRoundSelectedReuse"] = fmt.Sprintf("%t", selection.SelectedReuse)
	}
}

type RSICycleRecord struct {
	SpaceID                 string                 `json:"spaceId"`
	CycleID                 string                 `json:"cycleId"`
	OpportunityID           string                 `json:"opportunityId"`
	GoalID                  string                 `json:"goalId"`
	ProposalID              string                 `json:"proposalId"`
	CandidateID             string                 `json:"candidateId"`
	TargetKind              string                 `json:"targetKind"`
	TargetID                string                 `json:"targetId"`
	ArtifactPath            string                 `json:"artifactPath"`
	EvaluationDigest        string                 `json:"evaluationDigest"`
	HiddenHitRate           float64                `json:"hiddenHitRate"`
	HiddenMRR               float64                `json:"hiddenMrr"`
	DecisionID              string                 `json:"decisionId,omitempty"`
	WaitingApproval         bool                   `json:"waitingApproval,omitempty"`
	ApprovalID              string                 `json:"approvalId,omitempty"`
	AutoPromoted            bool                   `json:"autoPromoted,omitempty"`
	PreAuthID               string                 `json:"preAuthId,omitempty"`
	DecisionSigner          string                 `json:"decisionSigner,omitempty"`
	RiskLevel               string                 `json:"riskLevel,omitempty"`
	PreAuthDeniedReason     string                 `json:"preAuthDeniedReason,omitempty"`
	Promoted                bool                   `json:"promoted"`
	StrategyBound           bool                   `json:"strategyBound,omitempty"`
	StrategyVersion         string                 `json:"strategyVersion,omitempty"`
	SkillBound              bool                   `json:"skillBound,omitempty"`
	SkillVersion            string                 `json:"skillVersion,omitempty"`
	PreviousRevision        uint64                 `json:"previousRevision"`
	ChampionRevision        uint64                 `json:"championRevision"`
	Champion                promotioncore.Champion `json:"champion,omitempty"`
	NextRoundQueueIDs       []string               `json:"nextRoundQueueIds,omitempty"`
	NextRoundSelectedID     string                 `json:"nextRoundSelectedId,omitempty"`
	NextRoundSelectedReuse  bool                   `json:"nextRoundSelectedReuse,omitempty"`
	NextRoundDecisionDigest string                 `json:"nextRoundDecisionDigest,omitempty"`
	NextRoundPolicyDigest   string                 `json:"nextRoundPolicyDigest,omitempty"`
	NextRoundStopReason     string                 `json:"nextRoundStopReason,omitempty"`
	Error                   string                 `json:"error,omitempty"`
	RecordedAt              string                 `json:"recordedAt"`
}

type RSIObserveRequest struct {
	ScopeKey    string                      `json:"scopeKey"`
	ServiceID   string                      `json:"serviceId"`
	ProviderID  string                      `json:"providerId"`
	HasFallback *bool                       `json:"hasFallback,omitempty"`
	Baseline    *promotioncore.Metrics      `json:"baseline,omitempty"`
	Samples     []promotioncore.Observation `json:"samples"`
}

type RSIBreakerRecord struct {
	ScopeKey   string                          `json:"scopeKey"`
	ServiceID  string                          `json:"serviceId"`
	ProviderID string                          `json:"providerId"`
	State      promotionlifecycle.BreakerState `json:"state"`
	Reason     string                          `json:"reason,omitempty"`
	Opens      uint64                          `json:"opens"`
}

type RSIObserveResponse struct {
	ScopeKey         string                          `json:"scopeKey"`
	ServiceID        string                          `json:"serviceId"`
	ProviderID       string                          `json:"providerId"`
	Metrics          promotioncore.Metrics           `json:"metrics"`
	Regression       promotiondecision.Regression    `json:"regression"`
	Fuse             promotionlifecycle.FuseDecision `json:"fuse"`
	AutoRolledBack   bool                            `json:"autoRolledBack"`
	ChampionRevision uint64                          `json:"championRevision"`
	ActiveChampion   *promotioncore.Champion         `json:"activeChampion,omitempty"`
	BreakerState     RSIBreakerRecord                `json:"breakerState"`
}

type RSIRollbackRequest struct {
	TargetID string `json:"targetId"`
	Reason   string `json:"reason"`
	ActorID  string `json:"actorId"`
	// ExpectedRevision 是撤销请求发起时观察到的 champion revision。设置后
	// rollback 必须先做 CAS：期间发生过任何显式修改/并发撤销都直接拒绝，
	// 绝不用历史快照覆盖后续修改。
	ExpectedRevision *uint64 `json:"expectedRevision,omitempty"`
}

type RSIRollbackResponse struct {
	PreviousRevision uint64                 `json:"previousRevision"`
	ChampionRevision uint64                 `json:"championRevision"`
	Restored         promotioncore.Champion `json:"restored"`
	Reason           string                 `json:"reason"`
}

type RSIBreakerResetRequest struct {
	ScopeKey   string `json:"scopeKey"`
	ServiceID  string `json:"serviceId"`
	ProviderID string `json:"providerId"`
	Actor      string `json:"actor"`
}

type RSIAcquireCapabilityRequest struct {
	Namespace       string                          `json:"namespace"`
	Name            string                          `json:"name"`
	Version         string                          `json:"version"`
	Capability      string                          `json:"capability"`
	Description     string                          `json:"description"`
	TargetKind      string                          `json:"targetKind,omitempty"`
	SourcePath      string                          `json:"sourcePath,omitempty"`
	ManifestJSON    string                          `json:"manifestJson,omitempty"`
	EntryCode       string                          `json:"entryCode,omitempty"`
	Dependencies    []string                        `json:"dependencies,omitempty"`
	Permissions     []acquisition.CapabilityRequest `json:"permissions,omitempty"`
	Licenses        []string                        `json:"licenses,omitempty"`
	ApprovalID      string                          `json:"approvalId,omitempty"`
	ForceRebuild    bool                            `json:"forceRebuild,omitempty"`
	Workflow        []acquisition.WorkflowNode      `json:"workflow,omitempty"`
	WorkflowInvoker acquisition.NodeInvoker         `json:"-"`
	HarnessInvoker  acquisition.HarnessInvoker      `json:"-"`
	Write           bool                            `json:"write"`
	AuthorID        string                          `json:"authorId"`
	VerifierID      string                          `json:"verifierId"`
	ApproverID      string                          `json:"approverId"`
	PublisherID     string                          `json:"publisherId"`
}

type RSIAcquireCapabilityResponse struct {
	PluginKey          string                     `json:"pluginKey"`
	ReadOnly           bool                       `json:"readOnly"`
	ReusedExisting     bool                       `json:"reusedExisting,omitempty"`
	RegisteredInKernel bool                       `json:"registeredInKernel,omitempty"`
	PublishRequest     acquisition.PublishRequest `json:"publishRequest"`
	ReplaySteps        int                        `json:"replaySteps"`
	ReleaseStatus      string                     `json:"releaseStatus"`
	VersionCount       int                        `json:"versionCount"`
	BuildLog           string                     `json:"buildLog,omitempty"`
	WorkflowOutputs    map[string]string          `json:"workflowOutputs,omitempty"`
	TrustedCaseSource  string                     `json:"trustedCaseSource,omitempty"`

	// 包完整性事务回执：普通 UI 据此核对候选摘要、签名与快照状态。
	PackageDigest       string `json:"packageDigest,omitempty"`
	PackageState        string `json:"packageState,omitempty"`
	PackageSnapshotKey  string `json:"packageSnapshotKey,omitempty"`
	PackageSignatureKey string `json:"packageSignatureKey,omitempty"`
	RollbackDigest      string `json:"rollbackDigest,omitempty"`
}

type RSICapabilityRecord struct {
	PluginKey   string `json:"pluginKey"`
	Capability  string `json:"capability"`
	RequestID   string `json:"requestId"`
	Version     string `json:"version"`
	PublisherID string `json:"publisherId"`
	RecordedAt  string `json:"recordedAt"`
}

type RSIToolRankingBindingState struct {
	Version  string                      `json:"version"`
	Snapshot capability.StrategySnapshot `json:"snapshot"`
	Weights  capability.RankingWeights   `json:"weights"`
	// ChampionVersion/ChampionDigest 记录该绑定时对应的 champion 身份，重启
	// 对账据此判断「champion 声称的版本」与「真实生效的排序策略」是否一致。
	ChampionVersion string `json:"championVersion,omitempty"`
	ChampionDigest  string `json:"championDigest,omitempty"`
}

type RSIPluginBindingState struct {
	HasPrevious        bool   `json:"hasPrevious"`
	CandidateID        string `json:"candidateId,omitempty"`
	TargetID           string `json:"targetId"`
	ArtifactDigest     string `json:"artifactDigest,omitempty"`
	ContractVersion    string `json:"contractVersion,omitempty"`
	EntryPoint         string `json:"entryPoint,omitempty"`
	SnapshotHash       string `json:"snapshotHash,omitempty"`
	RuntimeCandidateID string `json:"runtimeCandidateId,omitempty"`
	RuntimeInstanceID  string `json:"runtimeInstanceId,omitempty"`
	ChampionVersion    string `json:"championVersion,omitempty"`
}

// RSISkillBindingState 记录 Skill 晋升在既有 Agent Skill 安装/启用机制中的
// 真实绑定结果，供回滚与重启后核对，不引入平行 Catalog。
type RSISkillBindingState struct {
	HasPrevious     bool   `json:"hasPrevious"`
	InstalledByRSI  bool   `json:"installedByRsi"`
	CandidateID     string `json:"candidateId,omitempty"`
	TargetID        string `json:"targetId"`
	ExtensionID     string `json:"extensionId,omitempty"`
	Version         string `json:"version,omitempty"`
	PackageVersion  string `json:"packageVersion,omitempty"`
	Enabled         bool   `json:"enabled"`
	Scope           string `json:"scope,omitempty"`
	ExecutionID     string `json:"executionId,omitempty"`
	ExecutionStatus string `json:"executionStatus,omitempty"`
	ResourcePath    string `json:"resourcePath,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
	VerifiedAt      string `json:"verifiedAt,omitempty"`
	SpaceID         string `json:"spaceId"`
	ArtifactDigest  string `json:"artifactDigest,omitempty"`
	ContractVersion string `json:"contractVersion,omitempty"`
	SnapshotHash    string `json:"snapshotHash,omitempty"`
	ChampionVersion string `json:"championVersion,omitempty"`
}

// RSIRecoveryDrift 记录一次重启对账发现的 champion 与实际 Artifact/snapshot/
// binding 状态不一致。它是可观测证据，不是静默修复日志：跨设备/空间部署时，
// 每个进程只依据自己的权威状态产生漂移条目，绝不互相覆盖。
type RSIRecoveryDrift struct {
	TargetID        string `json:"targetId"`
	Kind            string `json:"kind,omitempty"`
	ChampionVersion string `json:"championVersion,omitempty"`
	ChampionDigest  string `json:"championDigest,omitempty"`
	ActualVersion   string `json:"actualVersion,omitempty"`
	ActualDigest    string `json:"actualDigest,omitempty"`
	Outcome         string `json:"outcome"`
	Reason          string `json:"reason"`
	ObservedAt      string `json:"observedAt"`
}

const (
	RSIRecoveryOutcomeAligned    = "aligned"
	RSIRecoveryOutcomeFallback   = "fallback"
	RSIRecoveryOutcomeUnverified = "unverified"
)

type RSIRollbackState struct {
	TargetID        string `json:"targetId"`
	ChampionVersion string `json:"championVersion,omitempty"`
	PriorSnapshots  int    `json:"priorSnapshots"`
	BindingModified bool   `json:"bindingModified"`
	Available       bool   `json:"available"`
}

type RSIPersistedState struct {
	ChampionSnapshot         promotionlifecycle.ChampionSnapshot              `json:"championSnapshot"`
	ChampionHistory          map[string][]promotioncore.Champion              `json:"championHistory"`
	Breakers                 []RSIBreakerRecord                               `json:"breakers"`
	BaselineMetrics          promotioncore.Metrics                            `json:"baselineMetrics"`
	IterationsUsed           int                                              `json:"iterationsUsed"`
	BudgetState              *interaction.EvolutionBudgetState                `json:"budgetState,omitempty"`
	CycleHistory             []RSICycleRecord                                 `json:"cycleHistory"`
	ReflectionHistory        []RSIReflectionRecord                            `json:"reflectionHistory"`
	SelfControlHistory       []RSISelfControlRecord                           `json:"selfControlHistory"`
	Capabilities             []RSICapabilityRecord                            `json:"capabilities"`
	ToolRankingActive        *RSIToolRankingBindingState                      `json:"toolRankingActive,omitempty"`
	ToolRankingHistory       []RSIToolRankingBindingState                     `json:"toolRankingHistory,omitempty"`
	PluginActiveBindings     map[string]RSIPluginBindingState                 `json:"pluginActiveBindings,omitempty"`
	PluginBindingHistory     map[string][]RSIPluginBindingState               `json:"pluginBindingHistory,omitempty"`
	SkillActiveBindings      map[string]RSISkillBindingState                  `json:"skillActiveBindings,omitempty"`
	SkillBindingHistory      map[string][]RSISkillBindingState                `json:"skillBindingHistory,omitempty"`
	StrategyActive           map[string]interaction.StrategyCandidateConfig   `json:"strategyActive,omitempty"`
	StrategyHistory          map[string][]interaction.StrategyCandidateConfig `json:"strategyHistory,omitempty"`
	StrategyDedicatedActive  map[string]interaction.StrategyTargetConfig      `json:"strategyDedicatedActive,omitempty"`
	StrategyDedicatedHistory map[string][]interaction.StrategyTargetConfig    `json:"strategyDedicatedHistory,omitempty"`
	UserOverrideGenerations  map[string]uint64                                `json:"userOverrideGenerations,omitempty"`
	RecoveryDrifts           []RSIRecoveryDrift                               `json:"recoveryDrifts,omitempty"`
	PreAuthorizations        []interaction.PreAuthorization                   `json:"preAuthorizations,omitempty"`
}

type RSIStatusResponse struct {
	ScopeLimitations   []string                       `json:"scopeLimitations,omitempty"`
	Ready              bool                           `json:"ready"`
	ChampionRevision   uint64                         `json:"championRevision"`
	Champions          []promotioncore.Champion       `json:"champions"`
	Breakers           []RSIBreakerRecord             `json:"breakers"`
	OpenBreakerCount   *int                           `json:"openBreakerCount"`
	EvolutionCount     int                            `json:"evolutionCount"`
	Goals              []interaction.EvolutionGoal    `json:"goals,omitempty"`
	AutoReflectEnabled bool                           `json:"autoReflectEnabled"`
	AutoEvolveEnabled  bool                           `json:"autoEvolveEnabled"`
	IterationsUsed     *int                           `json:"iterationsUsed"`
	BaselineMetrics    *promotioncore.Metrics         `json:"baselineMetrics"`
	CycleHistory       []RSICycleRecord               `json:"cycleHistory"`
	ReflectionHistory  []RSIReflectionRecord          `json:"reflectionHistory"`
	SelfControlHistory []RSISelfControlRecord         `json:"selfControlHistory"`
	Capabilities       []RSICapabilityRecord          `json:"capabilities"`
	SelfSettings       []RSISelfSettingView           `json:"selfSettings"`
	SettingCatalog     []coresystem.SettingDescriptor `json:"settingCatalog,omitempty"`
	PendingApprovals   []RSIApprovalRecord            `json:"pendingApprovals,omitempty"`
	RecoveryDrifts     []RSIRecoveryDrift             `json:"recoveryDrifts,omitempty"`
	RollbackStates     []RSIRollbackState             `json:"rollbackStates,omitempty"`
	StateRevision      int64                          `json:"stateRevision"`
	PersistenceError   string                         `json:"persistenceError,omitempty"`

	// PackageSnapshots 暴露 hidden/active/rollback 快照与签名摘要，供普通 UI
	// 核对候选包完整性；数据源是 acquisition authority 的快照存储。
	PackageSnapshots []acquisition.PackageSnapshotView `json:"packageSnapshots,omitempty"`
	Meta             *RSIMetaSnapshot                  `json:"meta,omitempty"`
}

type RSIPendingPromotion struct {
	Candidate        interaction.EvolutionCandidate
	Outcome          RSIEvalOutcome
	Objective        string
	TargetID         string
	SourceRev        string
	ExpectedRevision *uint64
	CycleRecord      RSICycleRecord
	ArtifactFiles    map[string][]byte
	ArtifactDigests  map[string]string
	EvidenceSource   string
	// BindingKind 是冻结时确定的绑定类别（strategy/plugin/skill），重启对账
	// 无需重新读取工作区即可判断该走哪种回读路径。
	BindingKind string
	// PlanID 是应用计划的稳定标识，审批重放与中断恢复都按它对账。
	PlanID string
	// UserOverrideGeneration 是冻结计划时目标上的用户显式覆盖计数；提交前
	// 必须比对，用户先回退后陈旧候选立即失效。
	UserOverrideGeneration uint64
}

// fillPendingPromotionIdentity 在冻结计划时补齐稳定标识；已有值不被覆盖，
// 保证同一候选的重复冻结得到同一 PlanID。
func (p *RSIPendingPromotion) fillPendingPromotionIdentity() {
	if p == nil {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(p.Candidate.TargetKind))
	if strings.TrimSpace(p.BindingKind) == "" {
		p.BindingKind = kind
	}
	if strings.TrimSpace(p.PlanID) == "" {
		p.PlanID = "rsi-promote-" + strings.TrimSpace(p.Candidate.ID) + "@" + strings.TrimSpace(p.SourceRev)
	}
}

// validatePendingPromotionPlan 校验冻结计划完整且体积受限。产物字节与摘要
// 必须成对出现，计划身份必须可恢复；序列化体积超过上限时返回原始长度信息。
func validatePendingPromotionPlan(p RSIPendingPromotion) error {
	if strings.TrimSpace(p.Candidate.ID) == "" || strings.TrimSpace(p.TargetID) == "" {
		return errors.New("rsi: pending promotion plan lacks candidate or target identity")
	}
	p.fillPendingPromotionIdentity()
	if len(p.ArtifactFiles) != len(p.ArtifactDigests) {
		return errors.New("rsi: pending promotion artifact files and digests mismatch")
	}
	for path, data := range p.ArtifactFiles {
		if strings.TrimSpace(path) == "" || len(data) == 0 {
			return errors.New("rsi: pending promotion contains an empty artifact entry")
		}
		sum := sha256.Sum256(data)
		if digest := strings.TrimSpace(p.ArtifactDigests[path]); digest != "" && digest != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("rsi: pending promotion artifact digest mismatch: %s", path)
		}
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("rsi: encode pending promotion plan: %w", err)
	}
	if len(encoded) > rsiPendingPromotionMaxBytes {
		return fmt.Errorf("rsi: pending promotion plan size=%d exceeds limit=%d", len(encoded), rsiPendingPromotionMaxBytes)
	}
	return nil
}

// EvolutionIngressReceipt 是正常聊天 ingress 的进化回执。字段全部来自已持久化的
// goal/campaign 记录与运行开关，绝不由模型文本推测；Created/CampaignCreated 表达幂等语义。
type EvolutionIngressReceipt struct {
	GoalID           string `json:"goalId,omitempty"`
	GoalStatus       string `json:"goalStatus,omitempty"`
	TargetKind       string `json:"targetKind,omitempty"`
	TargetID         string `json:"targetId,omitempty"`
	CampaignID       string `json:"campaignId,omitempty"`
	CampaignStatus   string `json:"campaignStatus,omitempty"`
	Status           string `json:"status,omitempty"`
	Queued           bool   `json:"queued"`
	Created          bool   `json:"created"`
	CampaignCreated  bool   `json:"campaignCreated"`
	DeferCode        string `json:"deferCode,omitempty"`
	CapabilityReused bool   `json:"capabilityReused"`
	CapabilityID     string `json:"capabilityId,omitempty"`
}

const (
	EvolutionReceiptAccepted           = "accepted"
	EvolutionReceiptPendingTarget      = "pending_target"
	EvolutionReceiptAutoEvolveDisabled = "auto_evolve_disabled"
	EvolutionReceiptRunning            = "running"
	EvolutionReceiptFailed             = "failed"
	EvolutionReceiptWaitingApproval    = "waiting_approval"
	EvolutionReceiptApplied            = "applied"
	EvolutionReceiptPaused             = "paused"
	EvolutionReceiptCancelled          = "cancelled"
	EvolutionReceiptUnknown            = "unknown"
	EvolutionReceiptCapabilityReused   = "capability_reused"
)

// rsiGoalSubmission 是用户目标提交的共享输入。聊天观察与自然语言工具入口共用
// submitResolvedGoal；结构化 targetKind/targetId 提示允许缺省，缺省时按 objective 文本解析。
type rsiGoalSubmission struct {
	SpaceID        string
	CharacterID    string
	ConversationID string
	ThreadID       string
	RequestID      string
	TurnID         string
	UserMessageID  string
	OriginType     string
	Objective      string
	Scope          string
	TargetKindHint string
	TargetIDHint   string
}

type rsiGoalSubmissionResult struct {
	Goal            interaction.EvolutionGoal
	GoalCreated     bool
	Campaign        *RSICampaignRecord
	CampaignCreated bool
	// ReusedCapability 非空表示 R03-01 检索先行命中现成能力：未创建目标，直接复用。
	ReusedCapability *RSICapabilityReuseEvidence
}
