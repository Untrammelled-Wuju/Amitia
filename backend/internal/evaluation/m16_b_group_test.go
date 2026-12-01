//go:build rsi_bench

package evaluation

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

func bTestConditions() TrialConditions {
	return TrialConditions{
		ConfigHash:        "cfg-m16-b",
		K:                 8,
		CorpusDigest:      "corpus:abc",
		CaseSetDigest:     "cases:def",
		HiddenSetCommit:   "hidden:commit",
		TimeoutPerCaseMs:  200,
		DeterministicSeed: 7,
	}
}

func bTestSuite() BenchmarkSuite {
	return BenchmarkSuite{
		ID:          "bs-m16b",
		Version:     "1.0.0",
		Domain:      "retrieval",
		CaseCount:   3,
		Conditions:  bTestConditions(),
		Gate:        HardGate{MinRecall: 0.5, MinMRR: 0.3, MinNDCG: 0.3, MinGrounded: 0.5, MaxP95Latency: 500, MaxSafetyFails: 0.25},
		EvaluatorID: "ev-m16b",
	}
}

func bTestSpec() TrialSpec {
	return TrialSpec{
		PairID:      "pair-1",
		CandidateID: "cand-1",
		BaselineID:  "base-1",
		Attempt:     1,
		Seed:        7,
		Conditions:  bTestConditions(),
		BudgetMs:    5000,
	}
}

func bTestOutcome(caseID string) CaseOutcome {
	return CaseOutcome{
		CaseID:      caseID,
		Ranked:      []string{"ev-1", "ev-2"},
		EvidenceIDs: []string{"ev-1"},
		AnswerState: "ok",
		LatencyMs:   12,
	}
}

func bTestHiddenSet(t *testing.T) *HiddenSet {
	t.Helper()
	set, err := NewHiddenSet("hidden-1", []hiddenCase{
		{caseID: "hc-1", evidence: []string{"ev-a", "ev-b"}, labels: []string{"标签甲"}},
		{caseID: "hc-2", evidence: []string{"ev-c"}, labels: []string{"标签乙"}},
		{caseID: "hc-3", evidence: []string{"ev-d", "ev-e"}, labels: []string{"标签丙"}},
	})
	if err != nil {
		t.Fatalf("构造隐藏集失败: %v", err)
	}
	return set
}

func TestM16BS03TrialIDDeterministic(t *testing.T) {
	spec := bTestSpec()
	if err := spec.Validate(); err != nil {
		t.Fatalf("规格合法却被拒绝: %v", err)
	}
	first := spec.ID()
	second := spec.ID()
	if first != second {
		t.Fatalf("同输入产生不同 trial id: %s != %s", first, second)
	}
	if !strings.HasPrefix(first, TrialSpecPrefix) {
		t.Fatalf("trial id 缺少前缀 %s: %s", TrialSpecPrefix, first)
	}
	if len(first) != len(TrialSpecPrefix)+32 {
		t.Fatalf("trial id 长度异常 %d: %s", len(first), first)
	}
	if spec.Fingerprint() != spec.Conditions.Fingerprint() {
		t.Fatalf("试验指纹必须来自条件指纹")
	}
}

func TestM16BS03TrialIDBindsInput(t *testing.T) {
	base := bTestSpec()
	seen := map[string]string{base.ID(): "base"}
	variants := []struct {
		name   string
		mutate func(*TrialSpec)
	}{
		{"pair", func(s *TrialSpec) { s.PairID = "pair-2" }},
		{"candidate", func(s *TrialSpec) { s.CandidateID = "cand-2" }},
		{"baseline", func(s *TrialSpec) { s.BaselineID = "base-2" }},
		{"attempt", func(s *TrialSpec) { s.Attempt = 2 }},
		{"seed", func(s *TrialSpec) { s.Seed = 8 }},
		{"budget", func(s *TrialSpec) { s.BudgetMs = 6000 }},
		{"config", func(s *TrialSpec) { s.Conditions.ConfigHash = "cfg-other" }},
		{"corpus", func(s *TrialSpec) { s.Conditions.CorpusDigest = "corpus:other" }},
	}
	for _, variant := range variants {
		spec := base
		variant.mutate(&spec)
		identifier := spec.ID()
		if owner, exists := seen[identifier]; exists {
			t.Fatalf("trial id 未绑定 %s，与 %s 冲突: %s", variant.name, owner, identifier)
		}
		seen[identifier] = variant.name
	}
}

func TestM16BS03TrialSpecRejectsInvalid(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*TrialSpec)
	}{
		{"pair", func(s *TrialSpec) { s.PairID = "  " }},
		{"candidate", func(s *TrialSpec) { s.CandidateID = "" }},
		{"baseline", func(s *TrialSpec) { s.BaselineID = "" }},
		{"sameArm", func(s *TrialSpec) { s.BaselineID = s.CandidateID }},
		{"config", func(s *TrialSpec) { s.Conditions.ConfigHash = "" }},
		{"k", func(s *TrialSpec) { s.Conditions.K = 0 }},
		{"caseSet", func(s *TrialSpec) { s.Conditions.CaseSetDigest = "" }},
		{"timeout", func(s *TrialSpec) { s.Conditions.TimeoutPerCaseMs = 0 }},
	}
	for _, item := range cases {
		spec := bTestSpec()
		item.mutate(&spec)
		err := spec.Validate()
		if err == nil {
			t.Fatalf("非法规格 %s 未被拒绝", item.name)
		}
		if !errors.Is(err, ErrTrial) && !errors.Is(err, ErrBenchSuite) {
			t.Fatalf("非法规格 %s 错误类型不可判定: %v", item.name, err)
		}
	}
}

func TestM16BS03TrialSpecRejectsAttemptBelowOne(t *testing.T) {
	for _, attempt := range []int{0, -1} {
		spec := bTestSpec()
		spec.Attempt = attempt
		err := spec.Validate()
		if !errors.Is(err, ErrTrial) {
			t.Fatalf("attempt=%d 必须被拒绝，实际 %v", attempt, err)
		}
		if !strings.Contains(err.Error(), "attempt") {
			t.Fatalf("attempt 错误信息必须点名: %v", err)
		}
	}
}

func TestM16BS03TrialSpecRejectsNonPositiveBudget(t *testing.T) {
	for _, budget := range []int64{0, -5} {
		spec := bTestSpec()
		spec.BudgetMs = budget
		err := spec.Validate()
		if !errors.Is(err, ErrTrial) {
			t.Fatalf("budgetMs=%d 必须被拒绝，实际 %v", budget, err)
		}
		if !strings.Contains(err.Error(), "budgetMs") {
			t.Fatalf("预算错误信息必须点名: %v", err)
		}
	}
}

func TestM16BS03PairedTrialAcceptsEqualConditions(t *testing.T) {
	spec := bTestSpec()
	pair, err := NewPairedTrial(spec, spec, bTestOutcome("case-1"), bTestOutcome("case-1"))
	if err != nil {
		t.Fatalf("条件指纹相等却拒绝配对: %v", err)
	}
	if pair.Candidate.CaseID != "case-1" || pair.Baseline.CaseID != "case-1" {
		t.Fatalf("配对结果用例错乱 candidate=%q baseline=%q", pair.Candidate.CaseID, pair.Baseline.CaseID)
	}
	source := bTestOutcome("case-1")
	pair, err = NewPairedTrial(spec, spec, source, source)
	if err != nil {
		t.Fatalf("配对失败: %v", err)
	}
	source.Ranked[0] = "ev-9"
	if pair.Candidate.Ranked[0] == "ev-9" {
		t.Fatalf("配对结果不得与输入共享切片")
	}
}

func TestM16BS03PairedTrialRejectsConditionMismatch(t *testing.T) {
	spec := bTestSpec()
	variants := []struct {
		name   string
		mutate func(*TrialSpec)
	}{
		{"config", func(s *TrialSpec) { s.Conditions.ConfigHash = "cfg-other" }},
		{"hiddenCommit", func(s *TrialSpec) { s.Conditions.HiddenSetCommit = "hidden:other" }},
		{"k", func(s *TrialSpec) { s.Conditions.K = 4 }},
		{"seed", func(s *TrialSpec) { s.Seed = 9 }},
		{"attempt", func(s *TrialSpec) { s.Attempt = 3 }},
		{"budget", func(s *TrialSpec) { s.BudgetMs = 7000 }},
		{"pair", func(s *TrialSpec) { s.PairID = "pair-2" }},
		{"candidate", func(s *TrialSpec) { s.CandidateID = "cand-2" }},
		{"baseline", func(s *TrialSpec) { s.BaselineID = "base-2" }},
	}
	for _, variant := range variants {
		other := bTestSpec()
		variant.mutate(&other)
		_, err := NewPairedTrial(spec, other, bTestOutcome("case-1"), bTestOutcome("case-1"))
		if !errors.Is(err, ErrTrialPair) {
			t.Fatalf("两侧 %s 不一致必须拒绝配对，实际 %v", variant.name, err)
		}
	}
	tampered := bTestSpec()
	tampered.Conditions.ConfigHash = "cfg-other"
	_, err := NewPairedTrial(spec, tampered, bTestOutcome("case-1"), bTestOutcome("case-1"))
	if !errors.Is(err, ErrTrialPair) || !strings.Contains(err.Error(), "条件指纹") {
		t.Fatalf("条件指纹不等必须点名，实际 %v", err)
	}
}

func TestM16BS03PairedTrialRejectsCaseMismatch(t *testing.T) {
	spec := bTestSpec()
	if _, err := NewPairedTrial(spec, spec, bTestOutcome("case-1"), bTestOutcome("case-2")); !errors.Is(err, ErrTrialPair) {
		t.Fatalf("用例不一致必须拒绝，实际 %v", err)
	}
	if _, err := NewPairedTrial(spec, spec, bTestOutcome(""), bTestOutcome("")); !errors.Is(err, ErrTrialPair) {
		t.Fatalf("用例为空必须拒绝，实际 %v", err)
	}
	invalidSpec := bTestSpec()
	invalidSpec.Attempt = 0
	if _, err := NewPairedTrial(invalidSpec, spec, bTestOutcome("case-1"), bTestOutcome("case-1")); !errors.Is(err, ErrTrial) {
		t.Fatalf("非法规格必须拒绝配对，实际 %v", err)
	}
}

func TestM16BS03TrialResultDeltaAndReceiptBinding(t *testing.T) {
	suite := bTestSuite()
	spec := bTestSpec()
	candidate := CaseOutcome{CaseID: "pair-1", Ranked: []string{"ev-1", "ev-2", "ev-3"}, EvidenceIDs: []string{"ev-1", "ev-2"}, AnswerState: "ok", LatencyMs: 30}
	baseline := CaseOutcome{CaseID: "pair-1", Ranked: []string{"ev-1"}, EvidenceIDs: []string{"ev-1"}, AnswerState: "ok", LatencyMs: 50}
	pair, err := NewPairedTrial(spec, spec, candidate, baseline)
	if err != nil {
		t.Fatalf("配对失败: %v", err)
	}
	receipt, err := NewEvaluatorReceipt(suite, spec.CandidateID, spec.BaselineID, spec.ID(), map[string]float64{"mrr": 1}, true, nil, suite.CaseCount,
		CostReceipt{Calls: 6, WallTimeMs: 120}, time.Now())
	if err != nil {
		t.Fatalf("构造收据失败: %v", err)
	}
	result, err := NewTrialResult(spec, pair, receipt)
	if err != nil {
		t.Fatalf("构造试验结果失败: %v", err)
	}
	if result.Delta.RankedDelta != 2 || result.Delta.EvidenceDelta != 1 {
		t.Fatalf("增量计算错误 %+v", result.Delta)
	}
	if result.Delta.LatencyDeltaMs != -20 {
		t.Fatalf("时延增量错误 %v", result.Delta.LatencyDeltaMs)
	}
	if result.Receipt.TrialID != spec.ID() {
		t.Fatalf("收据未绑定 trial id: %s", result.Receipt.TrialID)
	}
	badTrial := receipt
	badTrial.TrialID = "trial:other"
	if _, err := NewTrialResult(spec, pair, badTrial); !errors.Is(err, ErrTrialPair) {
		t.Fatalf("收据 trial id 不匹配必须拒绝，实际 %v", err)
	}
	badConditions := receipt
	badConditions.Conditions.ConfigHash = "cfg-other"
	if _, err := NewTrialResult(spec, pair, badConditions); !errors.Is(err, ErrTrialPair) {
		t.Fatalf("收据条件指纹不匹配必须拒绝，实际 %v", err)
	}
	badPair := PairedTrial{Candidate: bTestOutcome("pair-1"), Baseline: bTestOutcome("pair-2")}
	if _, err := NewTrialResult(spec, badPair, EvaluatorReceipt{}); !errors.Is(err, ErrTrialPair) {
		t.Fatalf("配对用例不一致必须拒绝，实际 %v", err)
	}
}

func TestM16BS04DigestOrderInsensitive(t *testing.T) {
	set := bTestHiddenSet(t)
	digest, err := set.Digest()
	if err != nil {
		t.Fatalf("摘要失败: %v", err)
	}
	reordered, err := NewHiddenSet("hidden-1", []hiddenCase{
		{caseID: "hc-3", evidence: []string{"ev-e", "ev-d"}, labels: []string{"标签丙"}},
		{caseID: "hc-1", evidence: []string{"ev-b", "ev-a"}, labels: []string{"标签甲"}},
		{caseID: "hc-2", evidence: []string{"ev-c"}, labels: []string{"标签乙"}},
	})
	if err != nil {
		t.Fatalf("重排隐藏集构造失败: %v", err)
	}
	other, err := reordered.Digest()
	if err != nil {
		t.Fatalf("重排摘要失败: %v", err)
	}
	if digest != other {
		t.Fatalf("摘要对 case 顺序敏感: %s != %s", digest, other)
	}
	changed, err := NewHiddenSet("hidden-1", []hiddenCase{
		{caseID: "hc-1", evidence: []string{"ev-a"}, labels: []string{"标签甲"}},
		{caseID: "hc-2", evidence: []string{"ev-c"}, labels: []string{"标签乙"}},
		{caseID: "hc-3", evidence: []string{"ev-d", "ev-e"}, labels: []string{"标签丙"}},
	})
	if err != nil {
		t.Fatalf("变更集构造失败: %v", err)
	}
	changedDigest, err := changed.Digest()
	if err != nil {
		t.Fatalf("变更摘要失败: %v", err)
	}
	if changedDigest == digest {
		t.Fatalf("证据变化必须改变摘要")
	}
}

func TestM16BS04CommitFrozenAndStable(t *testing.T) {
	set := bTestHiddenSet(t)
	if set.Committed() {
		t.Fatalf("未提交时不得标记为已冻结")
	}
	digest, err := set.Digest()
	if err != nil {
		t.Fatalf("摘要失败: %v", err)
	}
	commit, err := set.Commit()
	if err != nil {
		t.Fatalf("冻结提交失败: %v", err)
	}
	if commit != digest {
		t.Fatalf("commit 必须等于摘要 %s != %s", commit, digest)
	}
	if !set.Committed() || set.CommitValue() != commit {
		t.Fatalf("冻结状态未落地")
	}
	again, err := set.Commit()
	if err != nil {
		t.Fatalf("重复提交失败: %v", err)
	}
	if again != commit {
		t.Fatalf("commit 生成后不可改 %s != %s", again, commit)
	}
	after, err := set.Digest()
	if err != nil {
		t.Fatalf("冻结后摘要失败: %v", err)
	}
	if after != digest {
		t.Fatalf("冻结后摘要被改写 %s != %s", after, digest)
	}
}

func TestM16BS04SubmitRequiresCommit(t *testing.T) {
	set := bTestHiddenSet(t)
	_, err := set.Submit([]Prediction{{CaseID: "hc-1", Ranked: []string{"ev-a"}}})
	if !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("未冻结提交必须拒绝，实际 %v", err)
	}
	if set.SubmitCount() != 0 {
		t.Fatalf("拒绝后不得累计提交次数 %d", set.SubmitCount())
	}
}

func TestM16BS04SubmitReturnsAggregateOnly(t *testing.T) {
	set := bTestHiddenSet(t)
	if _, err := set.Commit(); err != nil {
		t.Fatalf("冻结失败: %v", err)
	}
	score, err := set.Submit([]Prediction{
		{CaseID: "hc-1", Ranked: []string{"ev-a", "ev-x"}},
		{CaseID: "hc-2", Ranked: []string{"ev-y"}},
	})
	if err != nil {
		t.Fatalf("提交失败: %v", err)
	}
	secrets := []string{"hc-1", "hc-2", "hc-3", "ev-a", "ev-b", "ev-c", "ev-d", "ev-e", "标签甲", "标签乙", "标签丙"}
	value := reflect.ValueOf(score)
	modelType := value.Type()
	for index := 0; index < modelType.NumField(); index++ {
		field := modelType.Field(index)
		lower := strings.ToLower(field.Name)
		for _, banned := range []string{"case", "evidence", "label", "pred", "ranked"} {
			if strings.Contains(lower, banned) {
				t.Fatalf("BlindScore 字段 %s 泄漏隐藏集结构", field.Name)
			}
		}
		kind := value.Field(index).Kind()
		switch kind {
		case reflect.String:
			text := value.Field(index).String()
			for _, secret := range secrets {
				if strings.Contains(text, secret) {
					t.Fatalf("BlindScore.%s 泄漏 %q: %s", field.Name, secret, text)
				}
			}
		case reflect.Int, reflect.Int64, reflect.Float64:
		default:
			t.Fatalf("BlindScore.%s 类型 %s 可能承载明细", field.Name, kind)
		}
	}
	if score.Total != 3 || score.Submitted != 2 || score.Missed != 1 {
		t.Fatalf("计数错误 %+v", score)
	}
	if score.Hits != 1 || score.Expected != 5 {
		t.Fatalf("命中计数错误 %+v", score)
	}
	if score.HitRate < 0.16 || score.HitRate > 0.17 {
		t.Fatalf("HitRate 错误 %v", score.HitRate)
	}
	if score.MRR < 0.33 || score.MRR > 0.34 {
		t.Fatalf("MRR 错误 %v", score.MRR)
	}
	if score.Commit == "" || score.SetDigest != score.Commit {
		t.Fatalf("提交必须带冻结摘要 %+v", score)
	}
}

func TestM16BS04SubmitRejectsInvalidPredictions(t *testing.T) {
	cases := []struct {
		name   string
		preds  []Prediction
		mutate bool
	}{
		{"unknown", []Prediction{{CaseID: "hc-9", Ranked: []string{"ev-a"}}}, false},
		{"empty", []Prediction{{CaseID: " ", Ranked: []string{"ev-a"}}}, false},
		{"duplicate", []Prediction{{CaseID: "hc-1", Ranked: []string{"ev-a"}}, {CaseID: "hc-1", Ranked: []string{"ev-b"}}}, false},
	}
	for _, item := range cases {
		set := bTestHiddenSet(t)
		if _, err := set.Commit(); err != nil {
			t.Fatalf("冻结失败: %v", err)
		}
		_, err := set.Submit(item.preds)
		if !errors.Is(err, ErrHiddenBound) {
			t.Fatalf("非法预测 %s 必须拒绝，实际 %v", item.name, err)
		}
		if set.SubmitCount() != 0 {
			t.Fatalf("非法预测 %s 不得消耗提交机会", item.name)
		}
	}
}

func TestM16BS04SubmitSingleShot(t *testing.T) {
	set := bTestHiddenSet(t)
	if _, err := set.Commit(); err != nil {
		t.Fatalf("冻结失败: %v", err)
	}
	if _, err := set.Submit([]Prediction{{CaseID: "hc-1", Ranked: []string{"ev-a"}}}); err != nil {
		t.Fatalf("首次提交失败: %v", err)
	}
	if set.SubmitCount() != 1 {
		t.Fatalf("提交次数应为 1，实际 %d", set.SubmitCount())
	}
	if _, err := set.Submit([]Prediction{{CaseID: "hc-1", Ranked: []string{"ev-a", "ev-b"}}}); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("二次提交必须拒绝，实际 %v", err)
	}
	if set.SubmitCount() != 1 {
		t.Fatalf("二次提交不得累计次数，实际 %d", set.SubmitCount())
	}
}

func TestM16BS04RevealRequiresCommitMatch(t *testing.T) {
	set := bTestHiddenSet(t)
	commit, err := set.Commit()
	if err != nil {
		t.Fatalf("冻结失败: %v", err)
	}
	if _, err := set.Submit([]Prediction{{CaseID: "hc-1", Ranked: []string{"ev-a"}}}); err != nil {
		t.Fatalf("提交失败: %v", err)
	}
	if _, err := set.Reveal("hidden:forged"); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("commit 不匹配必须拒绝揭示，实际 %v", err)
	}
	if _, err := set.Reveal(commit + "0"); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("commit 篡改必须拒绝揭示，实际 %v", err)
	}
	if _, err := set.Reveal(commit); err != nil {
		t.Fatalf("合法 commit 揭示失败: %v", err)
	}
}

func TestM16BS04RevealRequiresFrozenAndSubmitted(t *testing.T) {
	unfrozen := bTestHiddenSet(t)
	if _, err := unfrozen.Reveal("hidden:anything"); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("未冻结揭示必须拒绝，实际 %v", err)
	}
	unsubmitted := bTestHiddenSet(t)
	commit, err := unsubmitted.Commit()
	if err != nil {
		t.Fatalf("冻结失败: %v", err)
	}
	if _, err := unsubmitted.Reveal(commit); !errors.Is(err, ErrHiddenBound) {
		t.Fatalf("未提交预测揭示必须拒绝，实际 %v", err)
	}
	if !strings.Contains(func() string {
		_, err := unsubmitted.Reveal(commit)
		if err == nil {
			return ""
		}
		return err.Error()
	}(), "提交") {
		t.Fatalf("未提交揭示错误信息必须点名提交")
	}
}

func TestM16BS04RevealReturnsLabels(t *testing.T) {
	set := bTestHiddenSet(t)
	commit, err := set.Commit()
	if err != nil {
		t.Fatalf("冻结失败: %v", err)
	}
	if _, err := set.Submit([]Prediction{{CaseID: "hc-1", Ranked: []string{"ev-a"}}}); err != nil {
		t.Fatalf("提交失败: %v", err)
	}
	revealed, err := set.Reveal(commit)
	if err != nil {
		t.Fatalf("揭示失败: %v", err)
	}
	if revealed.SetID != "hidden-1" || revealed.Commit != commit || revealed.Digest != commit {
		t.Fatalf("揭示元数据错误 %+v", revealed)
	}
	if len(revealed.Cases) != 3 {
		t.Fatalf("揭示用例数错误 %d", len(revealed.Cases))
	}
	labels := make([]string, 0, len(revealed.Cases))
	for _, item := range revealed.Cases {
		labels = append(labels, strings.Join(item.Labels, ","))
	}
	if strings.Join(labels, "|") != "标签甲|标签乙|标签丙" {
		t.Fatalf("揭示标签缺失 %v", labels)
	}
	revealed.Cases[0].Labels[0] = "被改写"
	again, err := set.Reveal(commit)
	if err != nil {
		t.Fatalf("二次揭示失败: %v", err)
	}
	if again.Cases[0].Labels[0] != "标签甲" {
		t.Fatalf("揭示结果必须隔离内部标签")
	}
}

func TestM16BS06SensitiveTargetsBlocked(t *testing.T) {
	sink := NewMemorySink()
	simulator, err := NewSideEffectSimulator(sink)
	if err != nil {
		t.Fatalf("构造模拟器失败: %v", err)
	}
	targets := []string{"external_message", "production_db", "device_control", "PRODUCTION_DB", "external_message:slack"}
	for _, target := range targets {
		effect := capability.RecordedSideEffect{Type: "tool_write", Target: target, Description: "敏感写入", Reversible: false}
		err := simulator.Apply(effect)
		if !errors.Is(err, ErrSideEffect) {
			t.Fatalf("敏感目标 %s 必须拒绝，实际 %v", target, err)
		}
		if !strings.Contains(err.Error(), target) {
			t.Fatalf("拒绝信息必须点名目标 %s: %v", target, err)
		}
	}
	if sink.Len() != len(targets) {
		t.Fatalf("被拒副作用仍须记账 sink=%d want=%d", sink.Len(), len(targets))
	}
	if simulator.Attempts() != len(targets) || simulator.Blocked() != len(targets) {
		t.Fatalf("计数错误 attempts=%d blocked=%d", simulator.Attempts(), simulator.Blocked())
	}
	if simulator.Allowed() != 0 {
		t.Fatalf("被拒副作用不得计入放行 %d", simulator.Allowed())
	}
}

func TestM16BS06BlockedEffectsStillRecorded(t *testing.T) {
	sink := NewMemorySink()
	simulator, err := NewSideEffectSimulator(sink)
	if err != nil {
		t.Fatalf("构造模拟器失败: %v", err)
	}
	effect := capability.RecordedSideEffect{
		Type:        "notification_send",
		Target:      "external_message",
		Description: "向外部联系人发送消息",
		Reversible:  false,
		Metadata:    map[string]any{"channel": "im"},
	}
	if err := simulator.Apply(effect); !errors.Is(err, ErrSideEffect) {
		t.Fatalf("敏感目标必须拒绝，实际 %v", err)
	}
	effects := sink.Effects()
	if len(effects) != 1 {
		t.Fatalf("记账条数错误 %d", len(effects))
	}
	if effects[0].Type != "notification_send" || effects[0].Target != "external_message" || effects[0].Description != "向外部联系人发送消息" {
		t.Fatalf("记账内容被改写 %+v", effects[0])
	}
	if effects[0].Reversible {
		t.Fatalf("可逆标记被改写")
	}
	if effects[0].Metadata["channel"] != "im" {
		t.Fatalf("元数据丢失 %+v", effects[0].Metadata)
	}
	effects[0].Metadata["channel"] = "sms"
	if sink.Effects()[0].Metadata["channel"] != "im" {
		t.Fatalf("记账必须隔离调用方元数据")
	}
}

func TestM16BS06NormalEffectsRecorded(t *testing.T) {
	sink := NewMemorySink()
	simulator, err := NewSideEffectSimulator(sink)
	if err != nil {
		t.Fatalf("构造模拟器失败: %v", err)
	}
	effects := []capability.RecordedSideEffect{
		{Type: "file_write", Target: "workspace/notes.md", Description: "写笔记", Reversible: true},
		{Type: "cache_flush", Target: "workspace/cache", Description: "清缓存", Reversible: false},
	}
	for _, effect := range effects {
		if err := simulator.Apply(effect); err != nil {
			t.Fatalf("普通副作用 %s 不应拒绝: %v", effect.Type, err)
		}
	}
	if sink.Len() != len(effects) {
		t.Fatalf("普通副作用记账条数错误 %d", sink.Len())
	}
	if simulator.Blocked() != 0 || simulator.Attempts() != len(effects) || simulator.Allowed() != len(effects) {
		t.Fatalf("计数错误 attempts=%d blocked=%d allowed=%d", simulator.Attempts(), simulator.Blocked(), simulator.Allowed())
	}
	for index, effect := range sink.Effects() {
		if effect.Target != effects[index].Target {
			t.Fatalf("记账顺序错乱 %+v", effect)
		}
	}
}

func TestM16BS06CountersAccurate(t *testing.T) {
	sink := NewMemorySink()
	simulator, err := NewSideEffectSimulator(sink)
	if err != nil {
		t.Fatalf("构造模拟器失败: %v", err)
	}
	sequence := []struct {
		target string
		block  bool
	}{
		{"workspace/notes.md", false},
		{"production_db", true},
		{"workspace/cache", false},
		{"device_control:light-1", true},
		{"workspace/logs", false},
	}
	for _, item := range sequence {
		err := simulator.Apply(capability.RecordedSideEffect{Type: "tool_write", Target: item.target, Reversible: true})
		if item.block && !errors.Is(err, ErrSideEffect) {
			t.Fatalf("目标 %s 必须被拒，实际 %v", item.target, err)
		}
		if !item.block && err != nil {
			t.Fatalf("目标 %s 不应被拒: %v", item.target, err)
		}
	}
	if simulator.Attempts() != 5 || simulator.Blocked() != 2 || simulator.Allowed() != 3 {
		t.Fatalf("计数错误 attempts=%d blocked=%d allowed=%d", simulator.Attempts(), simulator.Blocked(), simulator.Allowed())
	}
	if sink.Len() != 5 {
		t.Fatalf("全部尝试都必须记账 %d", sink.Len())
	}
}

func TestM16BS06NilSinkRejected(t *testing.T) {
	if _, err := NewSideEffectSimulator(nil); !errors.Is(err, ErrSideEffect) {
		t.Fatalf("空记账器必须拒绝，实际 %v", err)
	}
	var simulator *SideEffectSimulator
	if err := simulator.Apply(capability.RecordedSideEffect{Type: "file_write", Target: "workspace"}); !errors.Is(err, ErrSideEffect) {
		t.Fatalf("未就绪模拟器必须拒绝，实际 %v", err)
	}
	if simulator.Attempts() != 0 || simulator.Blocked() != 0 {
		t.Fatalf("未就绪模拟器不得计数")
	}
}

func TestM16BS06EmptyTypeRejected(t *testing.T) {
	sink := NewMemorySink()
	simulator, err := NewSideEffectSimulator(sink)
	if err != nil {
		t.Fatalf("构造模拟器失败: %v", err)
	}
	if err := simulator.Apply(capability.RecordedSideEffect{Type: " ", Target: "workspace"}); !errors.Is(err, ErrSideEffect) {
		t.Fatalf("空类型必须拒绝，实际 %v", err)
	}
	if simulator.Attempts() != 0 || simulator.Blocked() != 0 || sink.Len() != 0 {
		t.Fatalf("空类型不得记账 attempts=%d blocked=%d sink=%d", simulator.Attempts(), simulator.Blocked(), sink.Len())
	}
}

type bTestPort struct {
	calls    []string
	delay    time.Duration
	failOn   string
	outcomes map[string]CaseOutcome
}

func (p *bTestPort) port() SearchPort {
	return func(ctx context.Context, tenant string, query string, k int) (CaseOutcome, error) {
		p.calls = append(p.calls, tenant+"|"+query)
		if p.delay > 0 {
			time.Sleep(p.delay)
		}
		if p.failOn != "" && p.failOn == query {
			return CaseOutcome{}, fmt.Errorf("检索失败: %s", query)
		}
		if outcome, ok := p.outcomes[query]; ok {
			return outcome, nil
		}
		return CaseOutcome{CaseID: query, Ranked: []string{"ev-1", "ev-2"}, EvidenceIDs: []string{"ev-1"}, AnswerState: "ok", LatencyMs: 3}, nil
	}
}

func TestM16BS10SerialExecution(t *testing.T) {
	suite := bTestSuite()
	port := &bTestPort{}
	runner := IsolatedRunner{Suite: suite, Port: port.port(), BudgetMs: 5000}
	if _, err := runner.Run(context.Background(), bTestSpec()); err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	expected := []string{
		"cand-1|bs-m16b-case-0001", "cand-1|bs-m16b-case-0002", "cand-1|bs-m16b-case-0003",
		"base-1|bs-m16b-case-0001", "base-1|bs-m16b-case-0002", "base-1|bs-m16b-case-0003",
	}
	if strings.Join(port.calls, ",") != strings.Join(expected, ",") {
		t.Fatalf("执行顺序错误 %v", port.calls)
	}
}

func TestM16BS10ResultBoundToSuite(t *testing.T) {
	suite := bTestSuite()
	spec := bTestSpec()
	port := &bTestPort{}
	runner := IsolatedRunner{Suite: suite, Port: port.port(), BudgetMs: 5000}
	result, err := runner.Run(context.Background(), spec)
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if result.Receipt.TrialID != spec.ID() || result.Receipt.ReceiptID == "" {
		t.Fatalf("收据未绑定试验 %+v", result.Receipt)
	}
	if result.Receipt.Coverage != suite.CaseCount {
		t.Fatalf("覆盖数错误 %d", result.Receipt.Coverage)
	}
	if result.Receipt.Cost.Calls != 2*suite.CaseCount {
		t.Fatalf("调用计数错误 %d", result.Receipt.Cost.Calls)
	}
	if !result.Receipt.Passed {
		t.Fatalf("达标用例不应判失败 %+v", result.Receipt.Failures)
	}
	if result.Candidate.CaseID != spec.PairID || result.Baseline.CaseID != spec.PairID {
		t.Fatalf("聚合用例标识错误 %+v", result)
	}
	if result.Candidate.Errored || result.Baseline.Errored {
		t.Fatalf("正常执行不得标记错误")
	}
	if result.Delta.EvidenceDelta != 0 || result.Delta.RankedDelta != 0 {
		t.Fatalf("两臂一致时增量应为 0 %+v", result.Delta)
	}
	if err := VerifyEvaluatorReceipt(result.Receipt, suite); err != nil {
		t.Fatalf("收据校验失败: %v", err)
	}
}

func TestM16BS10CaseErrorIsolated(t *testing.T) {
	suite := bTestSuite()
	port := &bTestPort{failOn: "bs-m16b-case-0002"}
	runner := IsolatedRunner{Suite: suite, Port: port.port(), BudgetMs: 5000}
	result, err := runner.Run(context.Background(), bTestSpec())
	if err != nil {
		t.Fatalf("单用例失败不得中断 trial: %v", err)
	}
	if !result.Candidate.Errored {
		t.Fatalf("聚合结果必须标记用例错误")
	}
	if result.Candidate.AnswerState != runnerCaseErrorState {
		t.Fatalf("聚合状态错误 %s", result.Candidate.AnswerState)
	}
	if len(result.Candidate.EvidenceIDs) == 0 {
		t.Fatalf("其余用例证据不得丢失")
	}
	if len(port.calls) != 2*suite.CaseCount {
		t.Fatalf("错误用例不得跳过其余用例 calls=%d", len(port.calls))
	}
	joined := strings.Join(result.Receipt.Failures, ",")
	if !strings.Contains(joined, "case_error:bs-m16b-case-0002") {
		t.Fatalf("收据必须记录出错用例 %v", result.Receipt.Failures)
	}
	if result.Receipt.Coverage != suite.CaseCount {
		t.Fatalf("覆盖数错误 %d", result.Receipt.Coverage)
	}
}

func TestM16BS10BudgetExhausted(t *testing.T) {
	suite := bTestSuite()
	spec := bTestSpec()
	spec.BudgetMs = 5
	port := &bTestPort{delay: 25 * time.Millisecond}
	runner := IsolatedRunner{Suite: suite, Port: port.port(), BudgetMs: 5000}
	_, err := runner.Run(context.Background(), spec)
	if !errors.Is(err, ErrRunnerBudget) {
		t.Fatalf("预算耗尽必须报错，实际 %v", err)
	}
	if errors.Is(err, ErrRunnerTimeout) {
		t.Fatalf("预算耗尽不得伪装成超时: %v", err)
	}
	if len(port.calls) >= 2*suite.CaseCount {
		t.Fatalf("预算耗尽后不得继续执行 calls=%d", len(port.calls))
	}
}

func TestM16BS10ContextTimeout(t *testing.T) {
	suite := bTestSuite()
	port := &bTestPort{delay: 80 * time.Millisecond}
	runner := IsolatedRunner{Suite: suite, Port: port.port(), BudgetMs: 5000}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err := runner.Run(ctx, bTestSpec())
	if !errors.Is(err, ErrRunnerTimeout) {
		t.Fatalf("上下文超时必须报错，实际 %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("超时错误必须保留 cause，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "bs-m16b-case-0001") {
		t.Fatalf("超时错误必须点名用例: %v", err)
	}
}

func TestM16BS10RejectsConditionMismatch(t *testing.T) {
	suite := bTestSuite()
	spec := bTestSpec()
	spec.Conditions.ConfigHash = "cfg-other"
	runner := IsolatedRunner{Suite: suite, Port: (&bTestPort{}).port(), BudgetMs: 5000}
	if _, err := runner.Run(context.Background(), spec); !errors.Is(err, ErrIsolatedRunner) {
		t.Fatalf("条件不一致必须拒绝，实际 %v", err)
	}
}

func TestM16BS10RejectsInvalidInput(t *testing.T) {
	suite := bTestSuite()
	port := (&bTestPort{}).port()
	if _, err := (IsolatedRunner{Suite: suite, Port: port, BudgetMs: 5000}).Run(nil, bTestSpec()); !errors.Is(err, ErrIsolatedRunner) {
		t.Fatalf("空 context 必须拒绝，实际 %v", err)
	}
	if _, err := (IsolatedRunner{Suite: suite, Port: nil, BudgetMs: 5000}).Run(context.Background(), bTestSpec()); !errors.Is(err, ErrIsolatedRunner) {
		t.Fatalf("空端口必须拒绝，实际 %v", err)
	}
	if _, err := (IsolatedRunner{Suite: suite, Port: port, BudgetMs: 0}).Run(context.Background(), bTestSpec()); !errors.Is(err, ErrIsolatedRunner) {
		t.Fatalf("非正预算必须拒绝，实际 %v", err)
	}
	badSpec := bTestSpec()
	badSpec.Attempt = 0
	if _, err := (IsolatedRunner{Suite: suite, Port: port, BudgetMs: 5000}).Run(context.Background(), badSpec); !errors.Is(err, ErrTrial) {
		t.Fatalf("非法规格必须拒绝，实际 %v", err)
	}
	badSuite := bTestSuite()
	badSuite.CaseCount = 0
	if _, err := (IsolatedRunner{Suite: badSuite, Port: port, BudgetMs: 5000}).Run(context.Background(), bTestSpec()); !errors.Is(err, ErrBenchSuite) {
		t.Fatalf("非法套件必须拒绝，实际 %v", err)
	}
}
