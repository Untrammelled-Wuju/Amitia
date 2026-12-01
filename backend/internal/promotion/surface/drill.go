//go:build rsi_promote

package surface

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/promotion/core"
)

type Stage string

const (
	StageDecision Stage = "decision"
	StageShadow   Stage = "shadow"
	StageCanary10 Stage = "canary-10"
	StageCanary50 Stage = "canary-50"
	StageFull     Stage = "full"
	StageObserve  Stage = "observe"
	StageRegress  Stage = "regress"
	StageDemote   Stage = "demote"
	StageRollback Stage = "rollback"
	StageVerify   Stage = "verify"
)

const (
	VerdictPassed     = "passed"
	VerdictRolledBack = "rolled_back"
	VerdictFailed     = "failed"
)

const (
	drillMinSuccessRate  = 0.95
	drillMaxErrorRate    = 0.05
	drillMaxCrashCount   = 0
	drillMaxP95Latency   = 800.0
	drillCanaryTolerance = 15
	drillDefaultEntities = 100
	drillDefaultRevision = 1
)

var drillStageOrder = []Stage{
	StageDecision,
	StageShadow,
	StageCanary10,
	StageCanary50,
	StageFull,
	StageObserve,
	StageRegress,
	StageDemote,
	StageRollback,
	StageVerify,
}

func DrillStageOrder() []Stage {
	return append([]Stage(nil), drillStageOrder...)
}

type DrillScript struct {
	Scope            core.ScopeRule
	Champion         core.Champion
	Candidate        core.Champion
	Revision         uint64
	Entities         []string
	Observations     []core.Observation
	Stages           []Stage
	InjectRegression bool
}

type DrillDeps struct {
	Resolver core.Resolver
	Switcher core.Switcher
	Fuser    core.Fuser
}

type DrillMetrics struct {
	Samples     int     `json:"samples"`
	SuccessRate float64 `json:"successRate"`
	ErrorRate   float64 `json:"errorRate"`
	CrashCount  int     `json:"crashCount"`
	P95Latency  float64 `json:"p95Latency"`
}

type StepResult struct {
	Index      int    `json:"index"`
	Stage      Stage  `json:"stage"`
	OK         bool   `json:"ok"`
	Percentage int    `json:"percentage"`
	Samples    int    `json:"samples"`
	Candidate  int    `json:"candidate"`
	Detail     string `json:"detail"`
	Failure    string `json:"failure,omitempty"`
}

type DrillReport struct {
	ScriptDigest     string       `json:"scriptDigest"`
	Verdict          string       `json:"verdict"`
	RolledBack       bool         `json:"rolledBack"`
	RollbackVerified bool         `json:"rollbackVerified"`
	Regression       bool         `json:"regression"`
	FailureStage     string       `json:"failureStage,omitempty"`
	FailureReason    string       `json:"failureReason,omitempty"`
	StageCount       int          `json:"stageCount"`
	Metrics          DrillMetrics `json:"metrics"`
	Steps            []StepResult `json:"steps"`
}

func DefaultDrillScript() DrillScript {
	return DrillScript{
		Scope: core.ScopeRule{
			ScopeKey:   "local",
			ServiceID:  "svc.promotion",
			ProviderID: "provider.promotion",
			Dimension:  "release",
		},
		Champion: core.Champion{
			ID:         "champion",
			Version:    "1.0.0",
			Digest:     "sha256:champion",
			Generation: "gen-champion",
		},
		Candidate: core.Champion{
			ID:         "candidate",
			Version:    "1.1.0",
			Digest:     "sha256:candidate",
			Generation: "gen-candidate",
		},
		Revision: drillDefaultRevision,
		Stages:   DrillStageOrder(),
	}
}

func sameStages(left, right []Stage) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (s DrillScript) Validate() error {
	if err := s.Scope.Validate(); err != nil {
		return err
	}
	if err := s.Champion.Validate(); err != nil {
		return err
	}
	if err := s.Candidate.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(s.Candidate.Digest) == strings.TrimSpace(s.Champion.Digest) {
		return fmt.Errorf("%w: 候选与冠军摘要相同", core.ErrPromotionInput)
	}
	if s.Revision == 0 {
		return fmt.Errorf("%w: 演练必须给出非零版本", core.ErrPromotionInput)
	}
	if !sameStages(s.Stages, drillStageOrder) {
		return fmt.Errorf("%w: 演练阶段必须为十阶段固定序列", core.ErrPromotionInput)
	}
	seen := make(map[string]struct{}, len(s.Entities))
	for _, entity := range s.Entities {
		trimmed := strings.TrimSpace(entity)
		if trimmed == "" {
			return fmt.Errorf("%w: 演练实体为空", core.ErrPromotionInput)
		}
		if _, ok := seen[trimmed]; ok {
			return fmt.Errorf("%w: 演练实体重复 %s", core.ErrPromotionInput, trimmed)
		}
		seen[trimmed] = struct{}{}
	}
	for index, observation := range s.Observations {
		switch observation.Variant {
		case core.VariantCandidate, core.VariantChampion, core.VariantShadow:
		default:
			return fmt.Errorf("%w: 第 %d 条观测变体非法 %q", core.ErrPromotionInput, index+1, observation.Variant)
		}
		if observation.LatencyMs < 0 {
			return fmt.Errorf("%w: 第 %d 条观测时延为负", core.ErrPromotionInput, index+1)
		}
	}
	return nil
}

func (s DrillScript) entities() []string {
	if len(s.Entities) > 0 {
		return append([]string(nil), s.Entities...)
	}
	out := make([]string, 0, drillDefaultEntities)
	for index := 0; index < drillDefaultEntities; index++ {
		out = append(out, fmt.Sprintf("entity-%03d", index))
	}
	return out
}

func computeMetrics(observations []core.Observation) DrillMetrics {
	if len(observations) == 0 {
		return DrillMetrics{}
	}
	candidates := make([]core.Observation, 0, len(observations))
	for _, observation := range observations {
		if observation.Variant == core.VariantCandidate {
			candidates = append(candidates, observation)
		}
	}
	if len(candidates) == 0 {
		candidates = observations
	}
	metrics := DrillMetrics{Samples: len(candidates)}
	latencies := make([]float64, 0, len(candidates))
	success := 0
	errored := 0
	for _, observation := range candidates {
		if observation.Success {
			success++
		}
		if observation.Errored {
			errored++
		}
		if observation.Crashed {
			metrics.CrashCount++
		}
		latencies = append(latencies, observation.LatencyMs)
	}
	metrics.SuccessRate = float64(success) / float64(metrics.Samples)
	metrics.ErrorRate = float64(errored) / float64(metrics.Samples)
	sort.Float64s(latencies)
	index := int(math.Ceil(0.95*float64(len(latencies)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(latencies) {
		index = len(latencies) - 1
	}
	metrics.P95Latency = latencies[index]
	return metrics
}

func (m DrillMetrics) regressed() bool {
	if m.Samples == 0 {
		return true
	}
	return m.SuccessRate < drillMinSuccessRate || m.ErrorRate > drillMaxErrorRate || m.CrashCount > drillMaxCrashCount || m.P95Latency > drillMaxP95Latency
}

func (m DrillMetrics) detail() string {
	return fmt.Sprintf("samples=%d success=%.4f error=%.4f crash=%d p95=%.2f", m.Samples, m.SuccessRate, m.ErrorRate, m.CrashCount, m.P95Latency)
}

func (s DrillScript) digest() string {
	stages := make([]string, 0, len(s.Stages))
	for _, stage := range s.Stages {
		stages = append(stages, string(stage))
	}
	return core.PromotionDigest("drill:",
		s.Scope.ScopeKey,
		s.Scope.ServiceID,
		s.Scope.ProviderID,
		s.Champion.ID,
		s.Champion.Digest,
		s.Candidate.ID,
		s.Candidate.Digest,
		strconv.FormatUint(s.Revision, 10),
		strings.Join(stages, ">"),
	)
}

func (r DrillReport) JSON() ([]byte, error) {
	encoded, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("演练报告序列化失败: %w", err)
	}
	return encoded, nil
}

type drillRun struct {
	script     DrillScript
	deps       DrillDeps
	entities   []string
	report     DrillReport
	metrics    DrillMetrics
	regression bool
	fused      bool
}

func (run *drillRun) append(stage Stage, ok bool, percentage, samples, candidate int, detail string, failure error) {
	step := StepResult{
		Index:      len(run.report.Steps),
		Stage:      stage,
		OK:         ok,
		Percentage: percentage,
		Samples:    samples,
		Candidate:  candidate,
		Detail:     detail,
	}
	if failure != nil {
		step.Failure = failure.Error()
	}
	run.report.Steps = append(run.report.Steps, step)
}

func (run *drillRun) sample(percentage int, shadowOnly bool) (int, int, error) {
	rule := run.script.Scope
	rule.Percentage = percentage
	rule.ShadowOnly = shadowOnly
	candidate := 0
	total := 0
	for _, entity := range run.entities {
		variant, err := run.deps.Resolver.Resolve(rule, entity)
		if err != nil {
			return candidate, total, fmt.Errorf("解析 %s 失败: %w", entity, err)
		}
		if variant == core.VariantCandidate {
			candidate++
		}
		total++
	}
	return candidate, total, nil
}

func (run *drillRun) shadowRatio() (int, error) {
	rule := run.script.Scope
	rule.Percentage = 0
	rule.ShadowOnly = true
	for _, entity := range run.entities {
		variant, err := run.deps.Resolver.Resolve(rule, entity)
		if err != nil {
			return 0, fmt.Errorf("影子解析 %s 失败: %w", entity, err)
		}
		if variant != core.VariantShadow {
			return 0, fmt.Errorf("%w: 实体 %s 影子阶段返回 %s", core.ErrPromotionState, entity, variant)
		}
	}
	return len(run.entities), nil
}

func (run *drillRun) withinTolerance(expected, candidate, total int) bool {
	if total == 0 {
		return false
	}
	observed := float64(candidate) * 100 / float64(total)
	return math.Abs(observed-float64(expected)) <= drillCanaryTolerance
}

func (run *drillRun) switchChampion() error {
	if err := run.deps.Switcher.Switch(run.script.Revision, run.script.Champion); err != nil {
		return fmt.Errorf("切回冠军失败: %w", err)
	}
	return nil
}

func (run *drillRun) verifyChampion() error {
	candidate, total, err := run.sample(100, false)
	if err != nil {
		return err
	}
	if total == 0 {
		return fmt.Errorf("%w: 回滚校验没有样本", core.ErrPromotionState)
	}
	if candidate != 0 {
		return fmt.Errorf("%w: 回滚后仍有 %d/%d 命中候选", core.ErrPromotionState, candidate, total)
	}
	return nil
}

func (run *drillRun) stageDecision() error {
	principal := core.Principal{ID: "drill-operator", Type: core.PrincipalOperator}
	if err := principal.Validate(); err != nil {
		return fmt.Errorf("%w: 决策主体非法", core.ErrPromotionInput)
	}
	decision := core.Decision{
		DecisionID:     core.PromotionDigest(core.PrefixDecision, run.script.Candidate.ID, run.script.Candidate.Digest, run.script.Scope.ScopeKey),
		CandidateID:    run.script.Candidate.ID,
		DecidedBy:      principal,
		EvidenceDigest: run.script.Candidate.Digest,
		Reason:         "drill",
	}
	run.append(StageDecision, true, 0, 0, 0, decision.DecisionID, nil)
	return nil
}

func (run *drillRun) stageShadow() error {
	total, err := run.shadowRatio()
	if err != nil {
		return err
	}
	run.append(StageShadow, true, 0, total, 0, "影子流量全部命中影子变体", nil)
	return nil
}

func (run *drillRun) stagePercentage(stage Stage, percentage int) error {
	candidate, total, err := run.sample(percentage, false)
	if err != nil {
		return err
	}
	if !run.withinTolerance(percentage, candidate, total) {
		return fmt.Errorf("%w: %s 期望 %d%% 实际 %d/%d", core.ErrPromotionState, stage, percentage, candidate, total)
	}
	run.append(stage, true, percentage, total, candidate, fmt.Sprintf("%d%% 抽样命中候选", percentage), nil)
	return nil
}

func (run *drillRun) stageFull() error {
	candidate, total, err := run.sample(100, false)
	if err != nil {
		return err
	}
	if candidate != total {
		return fmt.Errorf("%w: 全量阶段仅 %d/%d 命中候选", core.ErrPromotionState, candidate, total)
	}
	run.append(StageFull, true, 100, total, candidate, "全量命中候选", nil)
	return nil
}

func (run *drillRun) stageObserve() error {
	run.metrics = computeMetrics(run.script.Observations)
	if run.metrics.Samples == 0 {
		return fmt.Errorf("%w: 观测阶段缺少样本", core.ErrPromotionEvidence)
	}
	if run.metrics.regressed() {
		run.regression = true
	}
	run.append(StageObserve, true, 0, run.metrics.Samples, 0, run.metrics.detail(), nil)
	return nil
}

func (run *drillRun) stageRegress() error {
	if run.script.InjectRegression {
		run.regression = true
	}
	detail := "未检出回归"
	if run.regression {
		detail = "检出回归，执行降级与回滚"
	}
	run.append(StageRegress, true, 0, run.metrics.Samples, 0, detail, nil)
	return nil
}

func (run *drillRun) stageDemote() error {
	reason := "drill-rehearsal"
	if run.regression {
		reason = "drill-regression"
	}
	if err := run.deps.Fuser.Open(run.script.Scope.ScopeKey, run.script.Scope.ServiceID, run.script.Scope.ProviderID, reason); err != nil {
		return fmt.Errorf("熔断打开失败: %w", err)
	}
	run.fused = true
	candidate, total, err := run.sample(0, false)
	if err != nil {
		return err
	}
	if candidate != 0 {
		return fmt.Errorf("%w: 降级后仍有 %d/%d 命中候选", core.ErrPromotionState, candidate, total)
	}
	run.append(StageDemote, true, 0, total, candidate, reason, nil)
	return nil
}

func (run *drillRun) stageRollback() error {
	if err := run.switchChampion(); err != nil {
		return err
	}
	run.report.RolledBack = true
	run.append(StageRollback, true, 0, 0, 0, run.script.Champion.Generation, nil)
	return nil
}

func (run *drillRun) stageVerify() error {
	if err := run.verifyChampion(); err != nil {
		return err
	}
	if !run.fused {
		return fmt.Errorf("%w: 回滚校验缺少熔断记录", core.ErrPromotionFuse)
	}
	run.report.RollbackVerified = true
	run.append(StageVerify, true, 0, len(run.entities), 0, "回滚后全部命中冠军", nil)
	return nil
}

func (run *drillRun) runStage(stage Stage) error {
	switch stage {
	case StageDecision:
		return run.stageDecision()
	case StageShadow:
		return run.stageShadow()
	case StageCanary10:
		return run.stagePercentage(StageCanary10, 10)
	case StageCanary50:
		return run.stagePercentage(StageCanary50, 50)
	case StageFull:
		return run.stageFull()
	case StageObserve:
		return run.stageObserve()
	case StageRegress:
		return run.stageRegress()
	case StageDemote:
		return run.stageDemote()
	case StageRollback:
		return run.stageRollback()
	case StageVerify:
		return run.stageVerify()
	}
	return fmt.Errorf("%w: 未知演练阶段 %q", core.ErrPromotionInput, stage)
}

func (run *drillRun) abort(stage Stage, failure error) {
	run.report.Verdict = VerdictFailed
	run.report.FailureStage = string(stage)
	run.report.FailureReason = failure.Error()
	run.report.Regression = run.regression || run.script.InjectRegression
	run.append(stage, false, 0, 0, 0, "阶段失败", failure)
	if err := run.switchChampion(); err != nil {
		run.append(StageRollback, false, 0, 0, 0, "回滚失败", err)
		run.report.FailureReason = fmt.Sprintf("%s；回滚失败: %v", failure, err)
		return
	}
	run.report.RolledBack = true
	run.append(StageRollback, true, 0, 0, 0, run.script.Champion.Generation, nil)
	if err := run.verifyChampion(); err != nil {
		run.append(StageVerify, false, 0, 0, 0, "回滚校验失败", err)
		run.report.FailureReason = fmt.Sprintf("%s；回滚校验失败: %v", failure, err)
		return
	}
	run.report.RollbackVerified = true
	run.append(StageVerify, true, 0, len(run.entities), 0, "回滚后全部命中冠军", nil)
}

func RunDrill(script DrillScript, deps DrillDeps) (DrillReport, error) {
	if err := script.Validate(); err != nil {
		return DrillReport{}, err
	}
	if deps.Resolver == nil {
		return DrillReport{}, fmt.Errorf("%w: 演练缺少 Resolver", core.ErrPromotionInput)
	}
	if deps.Switcher == nil {
		return DrillReport{}, fmt.Errorf("%w: 演练缺少 Switcher", core.ErrPromotionInput)
	}
	if deps.Fuser == nil {
		return DrillReport{}, fmt.Errorf("%w: 演练缺少 Fuser", core.ErrPromotionInput)
	}
	run := &drillRun{
		script:   script,
		deps:     deps,
		entities: script.entities(),
	}
	run.report = DrillReport{
		ScriptDigest: script.digest(),
		StageCount:   len(script.Stages),
		Steps:        make([]StepResult, 0, len(script.Stages)),
	}
	for _, stage := range script.Stages {
		if err := run.runStage(stage); err != nil {
			run.abort(stage, err)
			run.report.Metrics = run.metrics
			return run.report, nil
		}
	}
	run.report.Metrics = run.metrics
	run.report.Regression = run.regression
	if run.report.RollbackVerified {
		if run.regression {
			run.report.Verdict = VerdictRolledBack
		} else {
			run.report.Verdict = VerdictPassed
		}
		return run.report, nil
	}
	run.report.Verdict = VerdictFailed
	if run.report.FailureReason == "" {
		run.report.FailureReason = "回滚校验未完成"
	}
	return run.report, nil
}
