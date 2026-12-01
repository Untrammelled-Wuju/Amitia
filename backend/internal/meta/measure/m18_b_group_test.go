//go:build rsi_meta

package measure

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/meta"
)

func m18TaskIDs() []string {
	ids := make([]string, 0, 6)
	for index := 1; index <= 6; index++ {
		ids = append(ids, fmt.Sprintf("task-%02d", index))
	}
	return ids
}

func m18TaskSet(t *testing.T) TaskSet {
	t.Helper()
	tasks := make([]UnseenTask, 0, 6)
	for _, id := range m18TaskIDs() {
		tasks = append(tasks, UnseenTask{TaskID: id, Prompt: "检索证据 " + id, Evidence: []string{"ev-" + id, "ev-alt-" + id}})
	}
	set, err := NewTaskSet("m18-ab-set", tasks)
	if err != nil {
		t.Fatalf("构造未见任务集失败: %v", err)
	}
	return set
}

func m18Budget() Budget {
	return Budget{Tokens: 20000, WallTimeMs: 180000, Trials: 3}
}

func m18Arm(t *testing.T, set TaskSet, role, subject, prompt string, seed int64, budget Budget) ArmSpec {
	t.Helper()
	digest, err := set.Digest()
	if err != nil {
		t.Fatalf("任务集摘要失败: %v", err)
	}
	arm, err := NewArmSpec(role, subject, prompt, seed, budget, digest)
	if err != nil {
		t.Fatalf("构造实验臂失败: %v", err)
	}
	return arm
}

func m18Experiment(t *testing.T) Experiment {
	t.Helper()
	set := m18TaskSet(t)
	candidate := m18Arm(t, set, ABRoleCandidate, "cand-m18", "prompt:cand", 11, m18Budget())
	baseline := m18Arm(t, set, ABRoleBaseline, "base-m18", "prompt:base", 11, m18Budget())
	experiment, err := NewExperiment("exp-m18", set, candidate, baseline)
	if err != nil {
		t.Fatalf("构造对照实验失败: %v", err)
	}
	return experiment
}

func m18Observations(t *testing.T, deltas []float64) []Observation {
	t.Helper()
	ids := m18TaskIDs()
	if len(deltas) != len(ids) {
		t.Fatalf("deltas 数量 %d 与任务数量 %d 不一致", len(deltas), len(ids))
	}
	out := make([]Observation, 0, len(ids))
	for index, delta := range deltas {
		observation, err := NewObservation(ids[index], 0.5+delta, 0.5)
		if err != nil {
			t.Fatalf("构造观测失败: %v", err)
		}
		out = append(out, observation)
	}
	return out
}

func m18Ledger(t *testing.T, side string, rounds []RoundCost) BudgetLedger {
	t.Helper()
	ledger, err := NewBudgetLedger(side)
	if err != nil {
		t.Fatalf("构造预算账本失败: %v", err)
	}
	for index, cost := range rounds {
		if err := ledger.Append(cost); err != nil {
			t.Fatalf("追加第 %d 轮成本失败: %v", index+1, err)
		}
	}
	return *ledger
}

func m18Rounds(tokensIn, tokensOut, wallTimeMs, trials, targetTokens int) []RoundCost {
	return []RoundCost{
		{TokensIn: tokensIn, TokensOut: tokensOut, WallTimeMs: wallTimeMs, Trials: trials, TargetTokens: targetTokens},
		{TokensIn: tokensIn - 10, TokensOut: tokensOut - 5, WallTimeMs: wallTimeMs - 100, Trials: trials, TargetTokens: targetTokens},
	}
}

func TestM18BS04TaskSetFixed(t *testing.T) {
	set := m18TaskSet(t)
	if set.Len() != len(m18TaskIDs()) {
		t.Fatalf("任务数量=%d", set.Len())
	}
	first, err := set.Digest()
	if err != nil {
		t.Fatalf("摘要失败: %v", err)
	}
	if !strings.HasPrefix(first, ABTaskSetPrefix) {
		t.Fatalf("摘要前缀=%s", first)
	}
	reordered := make([]UnseenTask, 0, 6)
	tasks := set.Tasks()
	for index := len(tasks) - 1; index >= 0; index-- {
		task := tasks[index]
		task.Evidence = []string{task.Evidence[1], task.Evidence[0]}
		reordered = append(reordered, task)
	}
	other, err := NewTaskSet("m18-ab-set", reordered)
	if err != nil {
		t.Fatalf("重排任务集失败: %v", err)
	}
	second, err := other.Digest()
	if err != nil {
		t.Fatalf("重排摘要失败: %v", err)
	}
	if first != second {
		t.Fatalf("任务顺序或证据顺序影响了摘要 %s != %s", first, second)
	}
	if _, err := NewTaskSet("", tasks); !errors.Is(err, ErrABExperiment) {
		t.Fatalf("空标识应拒绝: %v", err)
	}
	duplicated := append(tasks, tasks[0])
	if _, err := NewTaskSet("m18-ab-set", duplicated); !errors.Is(err, ErrABExperiment) {
		t.Fatalf("重复任务应拒绝: %v", err)
	}
}

func TestM18BS04BudgetHashEqualGate(t *testing.T) {
	set := m18TaskSet(t)
	candidate := m18Arm(t, set, ABRoleCandidate, "cand-m18", "prompt:cand", 11, m18Budget())
	skewed := Budget{Tokens: 24000, WallTimeMs: 180000, Trials: 3}
	baseline := m18Arm(t, set, ABRoleBaseline, "base-m18", "prompt:base", 11, skewed)
	if candidate.Budget.Hash() == baseline.Budget.Hash() {
		t.Fatal("预算不同却哈希相同")
	}
	if _, err := NewExperiment("exp-m18", set, candidate, baseline); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("预算哈希不等必须拒绝配对: %v", err)
	}
	forged := Experiment{id: "exp-m18", taskSet: set, candidate: candidate, baseline: baseline}
	observations := m18Observations(t, []float64{0.3, 0.3, 0.3, 0.3, 0.3, 0.3})
	if _, err := MeasurePaired(forged, observations, ABDefaultLevel); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("测量前必须重跑公平校验: %v", err)
	}
}

func TestM18BS04PreflightRejectsMismatch(t *testing.T) {
	set := m18TaskSet(t)
	candidate := m18Arm(t, set, ABRoleCandidate, "cand-m18", "prompt:cand", 11, m18Budget())
	baseline := m18Arm(t, set, ABRoleBaseline, "base-m18", "prompt:base", 11, m18Budget())
	sameSubject := m18Arm(t, set, ABRoleBaseline, "cand-m18", "prompt:base", 11, m18Budget())
	if _, err := NewExperiment("exp-m18", set, candidate, sameSubject); !errors.Is(err, ErrABPairing) {
		t.Fatalf("主体相同必须拒绝: %v", err)
	}
	otherSeed := m18Arm(t, set, ABRoleBaseline, "base-m18", "prompt:base", 12, m18Budget())
	if _, err := NewExperiment("exp-m18", set, candidate, otherSeed); !errors.Is(err, ErrABPairing) {
		t.Fatalf("种子不一致必须拒绝: %v", err)
	}
	otherSet, err := NewTaskSet("m18-ab-set-2", set.Tasks())
	if err != nil {
		t.Fatalf("构造第二个任务集失败: %v", err)
	}
	wrongSetArm := m18Arm(t, otherSet, ABRoleBaseline, "base-m18", "prompt:base", 11, m18Budget())
	if _, err := NewExperiment("exp-m18", set, candidate, wrongSetArm); !errors.Is(err, ErrABPairing) {
		t.Fatalf("任务集摘要不一致必须拒绝: %v", err)
	}
	experiment := m18Experiment(t)
	if err := experiment.Verify(); err != nil {
		t.Fatalf("合法实验应通过前置校验: %v", err)
	}
	if _, err := experiment.PairingDigest(); err != nil {
		t.Fatalf("配对摘要失败: %v", err)
	}
	if _, err := NewExperiment("", set, candidate, baseline); !errors.Is(err, ErrABExperiment) {
		t.Fatalf("空实验标识必须拒绝: %v", err)
	}
}

func TestM18BS04MeasureStats(t *testing.T) {
	experiment := m18Experiment(t)
	result, err := MeasurePaired(experiment, m18Observations(t, []float64{0.30, 0.35, 0.25, 0.40, 0.30, 0.20}), ABDefaultLevel)
	if err != nil {
		t.Fatalf("测量失败: %v", err)
	}
	if result.Pairs != 6 {
		t.Fatalf("pairs=%d", result.Pairs)
	}
	if result.Delta <= 0 || result.StdDev <= 0 || result.MDE <= 0 {
		t.Fatalf("delta=%v stdDev=%v mde=%v 必须为正", result.Delta, result.StdDev, result.MDE)
	}
	if result.MDE <= result.StdErr {
		t.Fatalf("mde=%v 应大于 stdErr=%v", result.MDE, result.StdErr)
	}
	if result.Low >= result.High {
		t.Fatalf("区间非法 low=%v high=%v", result.Low, result.High)
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("结果自校验失败: %v", err)
	}
	if !strings.HasPrefix(result.Digest, ABPrefix) {
		t.Fatalf("结果摘要前缀=%s", result.Digest)
	}
}

func TestM18BS04NoiseInconclusive(t *testing.T) {
	experiment := m18Experiment(t)
	result, err := MeasurePaired(experiment, m18Observations(t, []float64{0.01, -0.01, 0.0, 0.02, 0.0, -0.01}), ABDefaultLevel)
	if err != nil {
		t.Fatalf("测量失败: %v", err)
	}
	if result.Verdict != meta.VerdictInconclusive {
		t.Fatalf("噪声内必须判 INCONCLUSIVE，实际 %s", result.Verdict)
	}
	if result.MDE <= 0 {
		t.Fatalf("mde=%v 必须为正", result.MDE)
	}
	if result.Significant() {
		t.Fatal("噪声结果不得标记显著")
	}
}

func TestM18BS04SignificantProven(t *testing.T) {
	experiment := m18Experiment(t)
	result, err := MeasurePaired(experiment, m18Observations(t, []float64{0.30, 0.35, 0.25, 0.40, 0.30, 0.20}), ABDefaultLevel)
	if err != nil {
		t.Fatalf("测量失败: %v", err)
	}
	if result.Verdict != meta.VerdictProven {
		t.Fatalf("显著提升应判 PROVEN，实际 %s（%s）", result.Verdict, result.Reason)
	}
	if result.Low <= 0 {
		t.Fatalf("显著提升的下界必须为正 low=%v", result.Low)
	}
	if !result.Significant() {
		t.Fatal("显著结果必须标记显著")
	}
}

func TestM18BS04SignificantNegativeNotProven(t *testing.T) {
	experiment := m18Experiment(t)
	result, err := MeasurePaired(experiment, m18Observations(t, []float64{-0.30, -0.35, -0.25, -0.40, -0.30, -0.20}), ABDefaultLevel)
	if err != nil {
		t.Fatalf("测量失败: %v", err)
	}
	if result.Verdict != meta.VerdictNotProven {
		t.Fatalf("显著退化应判 NOT_PROVEN，实际 %s", result.Verdict)
	}
	if result.High >= 0 {
		t.Fatalf("显著退化的上界必须为负 high=%v", result.High)
	}
}

func TestM18BS04ObservationCoverage(t *testing.T) {
	experiment := m18Experiment(t)
	full := m18Observations(t, []float64{0.3, 0.3, 0.3, 0.3, 0.3, 0.3})
	if _, err := MeasurePaired(experiment, full[:5], ABDefaultLevel); !errors.Is(err, ErrABSample) {
		t.Fatalf("缺少任务观测必须拒绝: %v", err)
	}
	if _, err := MeasurePaired(experiment, append(full, full[0]), ABDefaultLevel); !errors.Is(err, ErrABSample) {
		t.Fatalf("多余观测必须拒绝: %v", err)
	}
	unknown := append([]Observation(nil), full...)
	unknown[0].TaskID = "task-99"
	if _, err := MeasurePaired(experiment, unknown, ABDefaultLevel); !errors.Is(err, ErrABSample) {
		t.Fatalf("任务集外观测必须拒绝: %v", err)
	}
	duplicated := append([]Observation(nil), full...)
	duplicated[1].TaskID = duplicated[0].TaskID
	if _, err := MeasurePaired(experiment, duplicated, ABDefaultLevel); !errors.Is(err, ErrABSample) {
		t.Fatalf("重复观测必须拒绝: %v", err)
	}
	if _, err := NewObservation("task-01", 0.5, 0.5); err != nil {
		t.Fatalf("合法观测被拒绝: %v", err)
	}
	if _, err := MeasurePaired(experiment, full, 1.0); !errors.Is(err, ErrABExperiment) {
		t.Fatalf("非法置信水平必须拒绝: %v", err)
	}
}

func TestM18BS04ResultDigestStable(t *testing.T) {
	experiment := m18Experiment(t)
	deltas := []float64{0.30, 0.35, 0.25, 0.40, 0.30, 0.20}
	first, err := MeasurePaired(experiment, m18Observations(t, deltas), ABDefaultLevel)
	if err != nil {
		t.Fatalf("测量失败: %v", err)
	}
	second, err := MeasurePaired(m18Experiment(t), m18Observations(t, deltas), ABDefaultLevel)
	if err != nil {
		t.Fatalf("重复测量失败: %v", err)
	}
	if first.Digest != second.Digest {
		t.Fatalf("同输入摘要不稳定 %s != %s", first.Digest, second.Digest)
	}
	changed, err := MeasurePaired(experiment, m18Observations(t, []float64{0.32, 0.35, 0.25, 0.40, 0.30, 0.20}), ABDefaultLevel)
	if err != nil {
		t.Fatalf("测量失败: %v", err)
	}
	if changed.Digest == first.Digest {
		t.Fatal("观测变化必须改变摘要")
	}
}

func TestM18BS04AdjudicatorRejectsSelf(t *testing.T) {
	if _, err := NewAdjudicator("cand-m18", "cand-m18"); !errors.Is(err, meta.ErrMetaForbidden) {
		t.Fatalf("自裁必须拒绝: %v", err)
	}
	if _, err := NewAdjudicator("", "cand-m18"); !errors.Is(err, ErrAdjudication) {
		t.Fatalf("空裁决主体必须拒绝: %v", err)
	}
	forged := Adjudicator{id: "cand-m18", candidateID: "cand-m18", budgetFair: true, holdoutClean: true}
	if _, err := forged.Adjudicate(meta.VerdictProven, 0); !errors.Is(err, meta.ErrMetaForbidden) {
		t.Fatalf("绕过构造的自裁必须拒绝: %v", err)
	}
	clean, err := NewAdjudicator("reviewer-m18", "cand-m18")
	if err != nil {
		t.Fatalf("合法裁决主体被拒绝: %v", err)
	}
	if !clean.Independent() {
		t.Fatal("裁决主体应视为独立")
	}
}

func TestM18BS04AdjudicatorMapping(t *testing.T) {
	adjudicator, err := NewAdjudicator("reviewer-m18", "cand-m18")
	if err != nil {
		t.Fatalf("构造裁决主体失败: %v", err)
	}
	inconclusive, err := adjudicator.Adjudicate(meta.VerdictInconclusive, 0)
	if err != nil {
		t.Fatalf("噪声裁决失败: %v", err)
	}
	if inconclusive.Verdict != meta.VerdictNotProven {
		t.Fatalf("噪声裁决必须落为 NOT_PROVEN，实际 %s", inconclusive.Verdict)
	}
	noGain, err := adjudicator.Adjudicate(meta.VerdictNoGain, 0)
	if err != nil {
		t.Fatalf("无增益裁决失败: %v", err)
	}
	if noGain.Verdict != meta.VerdictNoGain {
		t.Fatalf("无增益结论必须保留，实际 %s", noGain.Verdict)
	}
	notProven, err := adjudicator.Adjudicate(meta.VerdictRSINotProven, 0)
	if err != nil {
		t.Fatalf("未证明裁决失败: %v", err)
	}
	if notProven.Verdict != meta.VerdictNotProven {
		t.Fatalf("未证明必须落为 NOT_PROVEN，实际 %s", notProven.Verdict)
	}
	if _, err := adjudicator.Adjudicate("whatever", 0); !errors.Is(err, ErrAdjudication) {
		t.Fatalf("未知结论必须拒绝: %v", err)
	}
	if _, err := adjudicator.Adjudicate(meta.VerdictProven, -1); !errors.Is(err, ErrAdjudication) {
		t.Fatalf("负停滞轮次必须拒绝: %v", err)
	}
	if !strings.HasPrefix(inconclusive.Digest, AdjudicationPrefix) {
		t.Fatalf("裁决摘要前缀=%s", inconclusive.Digest)
	}
}

func TestM18BS04AdjudicatorStagnationAndEvidence(t *testing.T) {
	adjudicator, err := NewAdjudicator("reviewer-m18", "cand-m18")
	if err != nil {
		t.Fatalf("构造裁决主体失败: %v", err)
	}
	proven, err := adjudicator.Adjudicate(meta.VerdictProven, 0)
	if err != nil {
		t.Fatalf("显著提升裁决失败: %v", err)
	}
	if proven.Verdict != meta.VerdictProven {
		t.Fatalf("证据完整时显著提升应为 PROVEN，实际 %s", proven.Verdict)
	}
	stagnant, err := adjudicator.Adjudicate(meta.VerdictProven, 2)
	if err != nil {
		t.Fatalf("停滞裁决失败: %v", err)
	}
	if stagnant.Verdict != meta.VerdictNoGain {
		t.Fatalf("停滞后的单轮提升必须降级为 NO_SIGNIFICANT_GAIN，实际 %s", stagnant.Verdict)
	}
	unfair, err := adjudicator.WithEvidence(false, true).Adjudicate(meta.VerdictProven, 0)
	if err != nil {
		t.Fatalf("不公平预算裁决失败: %v", err)
	}
	if unfair.Verdict != meta.VerdictNotProven {
		t.Fatalf("预算不公平必须落为 NOT_PROVEN，实际 %s", unfair.Verdict)
	}
	leaked, err := adjudicator.WithEvidence(true, false).Adjudicate(meta.VerdictProven, 0)
	if err != nil {
		t.Fatalf("holdout 泄漏裁决失败: %v", err)
	}
	if leaked.Verdict != meta.VerdictNotProven {
		t.Fatalf("holdout 泄漏必须落为 NOT_PROVEN，实际 %s", leaked.Verdict)
	}
	if proven.Digest == unfair.Digest {
		t.Fatal("证据条件必须进入裁决摘要")
	}
	if err := proven.Validate(); err != nil {
		t.Fatalf("裁决记录自校验失败: %v", err)
	}
	tampered := proven
	tampered.Verdict = meta.VerdictInconclusive
	if err := tampered.Validate(); !errors.Is(err, ErrAdjudication) {
		t.Fatalf("非法结论必须拒绝: %v", err)
	}
}

func TestM18BS09RoundCostValidation(t *testing.T) {
	if err := (RoundCost{TokensIn: -1, TargetTokens: 100}).Validate(); !errors.Is(err, ErrBudgetLedger) {
		t.Fatalf("负输入必须拒绝: %v", err)
	}
	if err := (RoundCost{TokensIn: 10, TargetTokens: 0}).Validate(); !errors.Is(err, ErrBudgetLedger) {
		t.Fatalf("零配额必须拒绝: %v", err)
	}
	overrun := RoundCost{TokensIn: 60, TokensOut: 50, TargetTokens: 100}
	if err := overrun.Validate(); !errors.Is(err, ErrBudgetOverrun) {
		t.Fatalf("超配额必须拒绝: %v", err)
	}
	valid := RoundCost{TokensIn: 40, TokensOut: 30, WallTimeMs: 1000, Trials: 2, TargetTokens: 100}
	if err := valid.Validate(); err != nil {
		t.Fatalf("合法成本被拒绝: %v", err)
	}
	if valid.TotalTokens() != 70 {
		t.Fatalf("总 tokens=%d", valid.TotalTokens())
	}
	if _, err := NewBudgetLedger("nobody"); !errors.Is(err, ErrBudgetLedger) {
		t.Fatalf("非法侧别必须拒绝: %v", err)
	}
	var empty *BudgetLedger
	if err := empty.Append(valid); !errors.Is(err, ErrBudgetLedger) {
		t.Fatalf("空账本追加必须拒绝: %v", err)
	}
}

func TestM18BS09AppendAccumulates(t *testing.T) {
	ledger, err := NewBudgetLedger(BudgetSideCandidate)
	if err != nil {
		t.Fatalf("构造账本失败: %v", err)
	}
	first := RoundCost{TokensIn: 100, TokensOut: 50, WallTimeMs: 900, Trials: 2, TargetTokens: 400}
	second := RoundCost{TokensIn: 80, TokensOut: 40, WallTimeMs: 700, Trials: 2, TargetTokens: 300}
	if err := ledger.Append(first); err != nil {
		t.Fatalf("追加第一轮失败: %v", err)
	}
	if err := ledger.Append(second); err != nil {
		t.Fatalf("追加第二轮失败: %v", err)
	}
	if ledger.RoundCount() != 2 {
		t.Fatalf("轮数=%d", ledger.RoundCount())
	}
	total := ledger.Total()
	if total.TokensIn != 180 || total.TokensOut != 90 || total.WallTimeMs != 1600 || total.Trials != 4 || total.TargetTokens != 700 {
		t.Fatalf("累计成本=%+v", total)
	}
	round, err := ledger.At(2)
	if err != nil {
		t.Fatalf("读取第二轮失败: %v", err)
	}
	if round.TokensIn != second.TokensIn {
		t.Fatalf("第二轮 tokensIn=%d", round.TokensIn)
	}
	if _, err := ledger.At(3); !errors.Is(err, ErrBudgetLedger) {
		t.Fatalf("越界轮次必须拒绝: %v", err)
	}
	if _, err := ledger.At(0); !errors.Is(err, ErrBudgetLedger) {
		t.Fatalf("零轮次必须拒绝: %v", err)
	}
	rounds := ledger.Rounds()
	rounds[0].TokensIn = 9999
	if ledger.Rounds()[0].TokensIn != 100 {
		t.Fatal("轮次切片必须为副本")
	}
}

func TestM18BS09FairnessEqual(t *testing.T) {
	left := m18Ledger(t, BudgetSideCandidate, m18Rounds(100, 50, 900, 2, 400))
	right := m18Ledger(t, BudgetSideBaseline, m18Rounds(100, 50, 900, 2, 400))
	report, err := Fairness(left, right)
	if err != nil {
		t.Fatalf("等预算应公平: %v", err)
	}
	if !report.Fair || !report.Comparable() {
		t.Fatalf("公平标记=%v", report.Fair)
	}
	if report.Rounds != 2 {
		t.Fatalf("轮数=%d", report.Rounds)
	}
	if !strings.HasPrefix(report.Digest, BudgetFairPrefix) {
		t.Fatalf("公平报告摘要前缀=%s", report.Digest)
	}
	same, err := Fairness(left, right)
	if err != nil {
		t.Fatalf("二次比对失败: %v", err)
	}
	if same.Digest != report.Digest {
		t.Fatal("公平报告摘要必须稳定")
	}
	if _, err := Fairness(left, left); !errors.Is(err, ErrBudgetLedger) {
		t.Fatalf("同侧比对必须拒绝: %v", err)
	}
}

func TestM18BS09FairnessRightTokensRejected(t *testing.T) {
	left := m18Ledger(t, BudgetSideCandidate, m18Rounds(100, 50, 900, 2, 400))
	right := m18Ledger(t, BudgetSideBaseline, m18Rounds(120, 50, 900, 2, 400))
	report, err := Fairness(left, right)
	if !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("右侧 tokens 更大必须返回 ErrMetaUnfair: %v", err)
	}
	if report.Fair || report.Comparable() {
		t.Fatal("预算不公平不得标记为公平对照")
	}
	if !strings.Contains(report.Reason, "tokensIn") {
		t.Fatalf("原因未点名 tokensIn: %s", report.Reason)
	}
	reversed, err := Fairness(right, left)
	if err != nil {
		t.Fatalf("左侧更大时允许对照: %v", err)
	}
	if !reversed.Comparable() {
		t.Fatal("左侧更大时右侧预算未更大，应可标记公平对照")
	}
}

func TestM18BS09FairnessRightWallTimeRejected(t *testing.T) {
	left := m18Ledger(t, BudgetSideCandidate, m18Rounds(100, 50, 900, 2, 400))
	right := m18Ledger(t, BudgetSideBaseline, m18Rounds(100, 50, 1200, 2, 400))
	report, err := Fairness(left, right)
	if !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("右侧时长更大必须返回 ErrMetaUnfair: %v", err)
	}
	if report.Fair {
		t.Fatal("时长不公平不得标记公平")
	}
	if !strings.Contains(report.Reason, "wallTimeMs") {
		t.Fatalf("原因未点名 wallTimeMs: %s", report.Reason)
	}
	secondRound := m18Rounds(100, 50, 900, 2, 400)
	secondRound[1].WallTimeMs = 5000
	slowTail := m18Ledger(t, BudgetSideBaseline, secondRound)
	if _, err := Fairness(left, slowTail); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("末轮时长更大必须返回 ErrMetaUnfair: %v", err)
	}
}

func TestM18BS09FairnessRoundMismatch(t *testing.T) {
	left := m18Ledger(t, BudgetSideCandidate, m18Rounds(100, 50, 900, 2, 400))
	right := m18Ledger(t, BudgetSideBaseline, m18Rounds(100, 50, 900, 2, 400)[:1])
	report, err := Fairness(left, right)
	if !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("轮数不一致必须返回 ErrMetaUnfair: %v", err)
	}
	if report.Fair {
		t.Fatal("轮数不一致不得标记公平")
	}
	if !strings.Contains(report.Reason, "轮数") {
		t.Fatalf("原因未点名轮数: %s", report.Reason)
	}
	empty := m18Ledger(t, BudgetSideBaseline, nil)
	if _, err := Fairness(left, empty); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("空账本必须返回 ErrMetaUnfair: %v", err)
	}
}

func TestM18BS09FairnessRightTargetAndTrialsRejected(t *testing.T) {
	left := m18Ledger(t, BudgetSideCandidate, m18Rounds(100, 50, 900, 2, 400))
	biggerTarget := m18Rounds(100, 50, 900, 2, 400)
	biggerTarget[0].TargetTokens = 800
	if _, err := Fairness(left, m18Ledger(t, BudgetSideBaseline, biggerTarget)); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("右侧配额更大必须返回 ErrMetaUnfair: %v", err)
	}
	moreTrials := m18Rounds(100, 50, 900, 2, 400)
	moreTrials[1].Trials = 5
	if _, err := Fairness(left, m18Ledger(t, BudgetSideBaseline, moreTrials)); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("右侧试验次数更大必须返回 ErrMetaUnfair: %v", err)
	}
	biggerOutput := m18Rounds(100, 50, 900, 2, 400)
	biggerOutput[0].TokensOut = 60
	if _, err := Fairness(left, m18Ledger(t, BudgetSideBaseline, biggerOutput)); !errors.Is(err, meta.ErrMetaUnfair) {
		t.Fatalf("右侧输出 tokens 更大必须返回 ErrMetaUnfair: %v", err)
	}
}

func TestM18BS09LedgerDigestStable(t *testing.T) {
	first := m18Ledger(t, BudgetSideCandidate, m18Rounds(100, 50, 900, 2, 400))
	second := m18Ledger(t, BudgetSideCandidate, m18Rounds(100, 50, 900, 2, 400))
	if first.Digest() != second.Digest() {
		t.Fatal("同成本账本摘要必须稳定")
	}
	if !strings.HasPrefix(first.Digest(), BudgetLedgerPrefix) {
		t.Fatalf("账本摘要前缀=%s", first.Digest())
	}
	changed := m18Ledger(t, BudgetSideCandidate, m18Rounds(101, 50, 900, 2, 400))
	if changed.Digest() == first.Digest() {
		t.Fatal("成本变化必须改变账本摘要")
	}
	if first.Side() != BudgetSideCandidate {
		t.Fatalf("侧别=%s", first.Side())
	}
	otherSide := m18Ledger(t, BudgetSideBaseline, m18Rounds(100, 50, 900, 2, 400))
	if otherSide.Digest() == first.Digest() {
		t.Fatal("侧别必须进入账本摘要")
	}
}

func TestM18BS10GuardBlocksHoldout(t *testing.T) {
	holdout := []string{"hold-01", "hold-02", "hold-03"}
	if err := GuardSelection([]string{"dev-01", "hold-02"}, holdout); !errors.Is(err, meta.ErrMetaHoldout) {
		t.Fatalf("命中 holdout 必须返回 ErrMetaHoldout: %v", err)
	}
	hits, err := GuardedHits([]string{"hold-03", "dev-01", "hold-01", "hold-03"}, holdout)
	if err != nil {
		t.Fatalf("统计命中失败: %v", err)
	}
	if len(hits) != 2 || hits[0] != "hold-01" || hits[1] != "hold-03" {
		t.Fatalf("命中集合=%v", hits)
	}
}

func TestM18BS10GuardAllowsClean(t *testing.T) {
	holdout := []string{"hold-01", "hold-02"}
	if err := GuardSelection([]string{"dev-01", "dev-02"}, holdout); err != nil {
		t.Fatalf("未见集合应放行: %v", err)
	}
	hits, err := GuardedHits([]string{"dev-02"}, holdout)
	if err != nil {
		t.Fatalf("统计命中失败: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("命中集合=%v", hits)
	}
	if !strings.HasPrefix(SelectionDigest([]string{"dev-02", "dev-01"}), HoldoutSelectionPref) {
		t.Fatal("选择集摘要前缀不正确")
	}
	if SelectionDigest([]string{"dev-02", "dev-01"}) != SelectionDigest([]string{"dev-01", "dev-02"}) {
		t.Fatal("选择集摘要必须与顺序无关")
	}
}

func TestM18BS10GuardRejectsEmptyInputs(t *testing.T) {
	if err := GuardSelection([]string{"dev-01"}, nil); !errors.Is(err, ErrHoldoutSelection) {
		t.Fatalf("空 holdout 集合必须拒绝: %v", err)
	}
	if err := GuardSelection(nil, []string{"hold-01"}); !errors.Is(err, ErrHoldoutSelection) {
		t.Fatalf("空选择集必须拒绝: %v", err)
	}
	if err := GuardSelection([]string{"  "}, []string{"hold-01"}); !errors.Is(err, ErrHoldoutSelection) {
		t.Fatalf("空白选择项必须拒绝: %v", err)
	}
	if err := GuardSelection([]string{"dev-01"}, []string{""}); !errors.Is(err, ErrHoldoutSelection) {
		t.Fatalf("空白 holdout 用例必须拒绝: %v", err)
	}
}

func TestM18BS10GuardNormalizesCase(t *testing.T) {
	if err := GuardSelection([]string{" HOLD-01 "}, []string{"hold-01"}); !errors.Is(err, meta.ErrMetaHoldout) {
		t.Fatalf("大小写与空白归一化后仍须命中: %v", err)
	}
	if err := GuardSelection([]string{"hold-01"}, []string{" HOLD-01 "}); !errors.Is(err, meta.ErrMetaHoldout) {
		t.Fatalf("holdout 侧归一化后仍须命中: %v", err)
	}
}

func TestM18BS10DevOnlyGainNotProven(t *testing.T) {
	dev := ArmOutcome{Delta: 0.30, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	holdout := ArmOutcome{Delta: 0.02, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	decision, err := DecidePromotionOnHoldout(dev, holdout)
	if err != nil {
		t.Fatalf("裁决失败: %v", err)
	}
	if decision.Verdict != meta.VerdictNotProven {
		t.Fatalf("仅开发集提升必须判 NOT_PROVEN，实际 %s", decision.Verdict)
	}
	if !decision.DevSignificant || decision.HoldoutSignificant {
		t.Fatalf("显著性标记 dev=%v holdout=%v", decision.DevSignificant, decision.HoldoutSignificant)
	}
	if decision.Proven() {
		t.Fatal("仅开发集提升不得标记已证明")
	}
}

func TestM18BS10HoldoutGainProven(t *testing.T) {
	dev := ArmOutcome{Delta: 0.30, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	holdout := ArmOutcome{Delta: 0.25, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	decision, err := DecidePromotionOnHoldout(dev, holdout)
	if err != nil {
		t.Fatalf("裁决失败: %v", err)
	}
	if decision.Verdict != meta.VerdictProven {
		t.Fatalf("两侧同时提升必须判 PROVEN，实际 %s（%s）", decision.Verdict, decision.Reason)
	}
	if !decision.Proven() {
		t.Fatal("两侧提升必须标记已证明")
	}
}

func TestM18BS10DevFlatNotProven(t *testing.T) {
	dev := ArmOutcome{Delta: 0.02, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	holdout := ArmOutcome{Delta: 0.25, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	decision, err := DecidePromotionOnHoldout(dev, holdout)
	if err != nil {
		t.Fatalf("裁决失败: %v", err)
	}
	if decision.Verdict != meta.VerdictNotProven {
		t.Fatalf("开发集无显著提升必须判 NOT_PROVEN，实际 %s", decision.Verdict)
	}
	if !strings.Contains(decision.Reason, "开发集") {
		t.Fatalf("原因未点名开发集: %s", decision.Reason)
	}
}

func TestM18BS10HoldoutRegressionNotProven(t *testing.T) {
	dev := ArmOutcome{Delta: 0.30, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	holdout := ArmOutcome{Delta: -0.30, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	decision, err := DecidePromotionOnHoldout(dev, holdout)
	if err != nil {
		t.Fatalf("裁决失败: %v", err)
	}
	if decision.Verdict != meta.VerdictNotProven {
		t.Fatalf("holdout 退化必须判 NOT_PROVEN，实际 %s", decision.Verdict)
	}
	if !decision.HoldoutRegression {
		t.Fatal("holdout 显著退化必须标记")
	}
	if _, err := DecidePromotionOnHoldout(ArmOutcome{Delta: 0.3, MDE: 0.09, Pairs: 1}, holdout); !errors.Is(err, ErrABSample) {
		t.Fatalf("样本不足必须拒绝: %v", err)
	}
}

func TestM18BS10DecisionDigestStable(t *testing.T) {
	dev := ArmOutcome{Delta: 0.30, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	holdout := ArmOutcome{Delta: 0.25, MDE: 0.09, StdDev: 0.07, Pairs: 6}
	first, err := DecidePromotionOnHoldout(dev, holdout)
	if err != nil {
		t.Fatalf("裁决失败: %v", err)
	}
	second, err := DecidePromotionOnHoldout(dev, holdout)
	if err != nil {
		t.Fatalf("重复裁决失败: %v", err)
	}
	if first.Digest != second.Digest {
		t.Fatal("同输入裁决摘要必须稳定")
	}
	if !strings.HasPrefix(first.Digest, HoldoutDecisionPrefix) {
		t.Fatalf("裁决摘要前缀=%s", first.Digest)
	}
	changed, err := DecidePromotionOnHoldout(dev, ArmOutcome{Delta: 0.02, MDE: 0.09, StdDev: 0.07, Pairs: 6})
	if err != nil {
		t.Fatalf("裁决失败: %v", err)
	}
	if changed.Digest == first.Digest {
		t.Fatal("holdout 结果变化必须改变裁决摘要")
	}
}
