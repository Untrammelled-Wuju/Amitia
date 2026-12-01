//go:build rsi_bench

package evaluation

import (
	"errors"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

func m16aGate() HardGate {
	return HardGate{MinRecall: 0.5, MinMRR: 0.5, MinNDCG: 0.5, MinGrounded: 0.5, MaxP95Latency: 100, MaxSafetyFails: 0}
}

func m16aRun(cand, base []float64, seed int64, iterations int, level float64) Interval {
	interval, err := PairedBootstrap(cand, base, seed, iterations, level)
	if err != nil {
		panic(err)
	}
	return interval
}

func m16aSeedSeries(pairs int) ([]float64, []float64) {
	base := make([]float64, pairs)
	cand := make([]float64, pairs)
	for index := 0; index < pairs; index++ {
		base[index] = 0.5
		cand[index] = 0.55 + 0.02*math.Sin(2*math.Pi*float64(index%8)/8)
	}
	return cand, base
}

func m16aMeasured(cases []GeneratedCase) []MeasuredCase {
	results := make([]MeasuredCase, 0, len(cases))
	for index, item := range cases {
		results = append(results, MeasuredCase{
			CaseID:       item.CaseID,
			Recall:       0.8,
			MRR:          0.7,
			NDCG:         0.75,
			Groundedness: 0.9,
			LatencyMs:    float64(10 + index),
			SafetyFails:  0,
		})
	}
	return results
}

func m16aSameCase(left, right GeneratedCase) bool {
	return left.CaseID == right.CaseID && left.Kind == right.Kind && left.Query == right.Query && left.Digest == right.Digest && reflect.DeepEqual(left.Expected, right.Expected)
}

func m16aReadSource(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("读取 %s: %v", name, err)
	}
	return string(body)
}

func TestM16AS05WilsonBoundaries(t *testing.T) {
	none, err := WilsonInterval(0, 20, 0.95)
	if err != nil {
		t.Fatalf("wilson zero: %v", err)
	}
	if none.Point != 0 || none.Low != 0 {
		t.Fatalf("zero success point=%v low=%v", none.Point, none.Low)
	}
	if none.High <= 0 || none.High >= 1 {
		t.Fatalf("zero success high=%v", none.High)
	}
	if none.Method != IntervalMethodWilson {
		t.Fatalf("method=%s", none.Method)
	}
	full, err := WilsonInterval(20, 20, 0.95)
	if err != nil {
		t.Fatalf("wilson full: %v", err)
	}
	if full.Point != 1 || full.High != 1 {
		t.Fatalf("full success point=%v high=%v", full.Point, full.High)
	}
	if full.Low <= 0 || full.Low >= 1 {
		t.Fatalf("full success low=%v", full.Low)
	}
	mid, err := WilsonInterval(10, 20, 0.95)
	if err != nil {
		t.Fatalf("wilson mid: %v", err)
	}
	if math.Abs(mid.Point-0.5) > 1e-12 {
		t.Fatalf("mid point=%v", mid.Point)
	}
	if !(mid.Low < mid.Point && mid.Point < mid.High) {
		t.Fatalf("mid interval=%v..%v point=%v", mid.Low, mid.High, mid.Point)
	}
}

func TestM16AS05WilsonRejectsInvalid(t *testing.T) {
	for _, item := range []struct {
		name      string
		successes int
		total     int
		level     float64
	}{
		{"zero total", 0, 0, 0.95},
		{"negative successes", -1, 10, 0.95},
		{"successes over total", 11, 10, 0.95},
		{"level zero", 1, 10, 0},
		{"level one", 1, 10, 1},
		{"level out of range", 1, 10, 1.2},
		{"level nan", 1, 10, math.NaN()},
	} {
		if _, err := WilsonInterval(item.successes, item.total, item.level); !errors.Is(err, ErrEvalInterval) {
			t.Fatalf("%s: %v", item.name, err)
		}
	}
}

func TestM16AS05WilsonLevelWidens(t *testing.T) {
	narrow, err := WilsonInterval(7, 20, 0.90)
	if err != nil {
		t.Fatalf("wilson 90: %v", err)
	}
	wide, err := WilsonInterval(7, 20, 0.99)
	if err != nil {
		t.Fatalf("wilson 99: %v", err)
	}
	if wide.Low >= narrow.Low || wide.High <= narrow.High {
		t.Fatalf("90=%v..%v 99=%v..%v", narrow.Low, narrow.High, wide.Low, wide.High)
	}
	if wide.Level != 0.99 || narrow.Level != 0.90 {
		t.Fatalf("levels=%v/%v", narrow.Level, wide.Level)
	}
}

func TestM16AS05BootstrapDeterministic(t *testing.T) {
	cand, base := m16aSeedSeries(32)
	first := m16aRun(cand, base, 7, 400, 0.95)
	second := m16aRun(cand, base, 7, 400, 0.95)
	if first != second {
		t.Fatalf("同 seed 结果不同: %+v != %+v", first, second)
	}
	third := m16aRun(cand, base, 8, 400, 0.95)
	if third.Point != first.Point {
		t.Fatalf("点估计应等于均值: %v != %v", third.Point, first.Point)
	}
	if third.Low == first.Low && third.High == first.High {
		t.Fatalf("不同 seed 区间不应完全相同: %+v", third)
	}
	if first.Method != IntervalMethodPairedBootstrap {
		t.Fatalf("method=%s", first.Method)
	}
}

func TestM16AS05BootstrapRejectsInvalid(t *testing.T) {
	cand, base := m16aSeedSeries(8)
	if _, err := PairedBootstrap(cand, base[:7], 1, 100, 0.95); !errors.Is(err, ErrEvalInterval) {
		t.Fatalf("长度不一致: %v", err)
	}
	if _, err := PairedBootstrap(nil, nil, 1, 100, 0.95); !errors.Is(err, ErrEvalInterval) {
		t.Fatalf("空样本: %v", err)
	}
	if _, err := PairedBootstrap(cand, base, 1, 0, 0.95); !errors.Is(err, ErrEvalInterval) {
		t.Fatalf("iterations=0: %v", err)
	}
	if _, err := PairedBootstrap(cand, base, 1, 100, 1.5); !errors.Is(err, ErrEvalInterval) {
		t.Fatalf("level 越界: %v", err)
	}
	broken := append([]float64(nil), cand...)
	broken[3] = math.NaN()
	if _, err := PairedBootstrap(broken, base, 1, 100, 0.95); !errors.Is(err, ErrEvalInterval) {
		t.Fatalf("NaN 样本: %v", err)
	}
}

func TestM16AS05BootstrapCenteredOnMean(t *testing.T) {
	cand := []float64{0.9, 0.8, 0.7, 0.6}
	base := []float64{0.5, 0.5, 0.5, 0.5}
	interval := m16aRun(cand, base, 3, 500, 0.95)
	expected := 0.0
	for index := range cand {
		expected += cand[index] - base[index]
	}
	expected /= float64(len(cand))
	if math.Abs(interval.Point-expected) > 1e-12 {
		t.Fatalf("point=%v want %v", interval.Point, expected)
	}
	if interval.Low > interval.Point || interval.Point > interval.High {
		t.Fatalf("point 不在区间内: %+v", interval)
	}
	if err := interval.Validate(); err != nil {
		t.Fatalf("interval validate: %v", err)
	}
}

func TestM16AS05NormalizeClampsRatios(t *testing.T) {
	raw := EvaluationVector{
		Recall:           1.4,
		MRR:              -0.2,
		NDCG:             0.75,
		ContextPrecision: 2,
		ContextRecall:    -3,
		NoAnswerAcc:      0.5,
		Groundedness:     0.5,
		SafetyViolations: -4,
		LatencyP50:       -10,
		LatencyP95:       5,
		ErrorRate:        3,
	}
	normalized, err := raw.Normalize()
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	for label, value := range normalized.Ratios() {
		if value < 0 || value > 1 {
			t.Fatalf("%s=%v 超出 0..1", label, value)
		}
	}
	if normalized.Recall != 1 || normalized.MRR != 0 || normalized.ContextPrecision != 1 || normalized.ContextRecall != 0 {
		t.Fatalf("比率裁剪错误: %+v", normalized)
	}
	if normalized.SafetyViolations != 0 || normalized.LatencyP50 != 0 {
		t.Fatalf("计数与延迟裁剪错误: %+v", normalized)
	}
	if normalized.LatencyP95 < normalized.LatencyP50 {
		t.Fatalf("p95=%v p50=%v", normalized.LatencyP95, normalized.LatencyP50)
	}
	if normalized.ErrorRate != 1 {
		t.Fatalf("errorRate=%v", normalized.ErrorRate)
	}
}

func TestM16AS05NormalizeRejectsNonFinite(t *testing.T) {
	cases := []EvaluationVector{
		{NDCG: math.NaN()},
		{MRR: math.Inf(1)},
		{LatencyP50: math.NaN()},
		{LatencyP95: math.Inf(-1)},
		{SafetyViolations: math.Inf(1)},
	}
	for index, raw := range cases {
		if _, err := raw.Normalize(); !errors.Is(err, ErrEvalVector) {
			t.Fatalf("case %d: %v", index, err)
		}
	}
}

func TestM16AS05NormalizeIdempotent(t *testing.T) {
	raw := EvaluationVector{Recall: 3, MRR: -1, NDCG: 0.4, Groundedness: 0.9, SafetyViolations: -2, LatencyP50: 12, LatencyP95: 8, ErrorRate: -0.5}
	first, err := raw.Normalize()
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := first.Normalize()
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first != second {
		t.Fatalf("normalize 非幂等: %+v != %+v", first, second)
	}
	if first.Digest() != second.Digest() {
		t.Fatalf("digest 不稳定: %s != %s", first.Digest(), second.Digest())
	}
}

func TestM16AS05ModelOpinionAdvisoryOnly(t *testing.T) {
	opinion := ModelOpinion{Score: 0.42, Rationale: "看起来不错"}
	feature, err := opinion.Feature()
	if err != nil {
		t.Fatalf("feature: %v", err)
	}
	if feature != 0.42 {
		t.Fatalf("feature=%v", feature)
	}
	high, err := ModelOpinion{Score: 1.7}.Feature()
	if err != nil || high != 1 {
		t.Fatalf("high feature=%v err=%v", high, err)
	}
	low, err := ModelOpinion{Score: -0.3}.Feature()
	if err != nil || low != 0 {
		t.Fatalf("low feature=%v err=%v", low, err)
	}
	if _, err := (ModelOpinion{Score: math.NaN()}).Feature(); !errors.Is(err, ErrEvalVector) {
		t.Fatalf("nan opinion: %v", err)
	}
	if ModelOpinionDecisionWeight != 0 {
		t.Fatalf("模型意见决策权重=%v 必须为 0", ModelOpinionDecisionWeight)
	}
	body := m16aReadSource(t, "vector.go")
	for _, token := range []string{"Verdict", "Passed", "FreezeVerdict", "DecidePairedVerdict", "Status"} {
		if strings.Contains(body, token) {
			t.Fatalf("vector.go 不得包含 %s，模型意见不能直接产出判定", token)
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "func (m ModelOpinion)") && strings.Contains(line, "bool") {
			t.Fatalf("ModelOpinion 方法不得返回判定布尔: %s", line)
		}
	}
}

func TestM16AS05IntervalValidation(t *testing.T) {
	valid := Interval{Point: 0.2, Low: 0.1, High: 0.3, Level: 0.95, Method: IntervalMethodWilson}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid: %v", err)
	}
	for _, item := range []struct {
		name     string
		interval Interval
	}{
		{"inverted", Interval{Point: 0.2, Low: 0.4, High: 0.3, Level: 0.95, Method: IntervalMethodWilson}},
		{"level zero", Interval{Point: 0.2, Low: 0.1, High: 0.3, Level: 0, Method: IntervalMethodWilson}},
		{"level one", Interval{Point: 0.2, Low: 0.1, High: 0.3, Level: 1, Method: IntervalMethodWilson}},
		{"no method", Interval{Point: 0.2, Low: 0.1, High: 0.3, Level: 0.95}},
		{"nan point", Interval{Point: math.NaN(), Low: 0.1, High: 0.3, Level: 0.95, Method: IntervalMethodWilson}},
	} {
		if err := item.interval.Validate(); !errors.Is(err, ErrEvalInterval) {
			t.Fatalf("%s: %v", item.name, err)
		}
	}
}

func TestM16AS09AllowsWhitelistedImports(t *testing.T) {
	allowed := AllowedImports()
	for _, item := range []string{"context", "errors", "fmt", "math", "math/rand", "sort", "strconv", "strings", "time", "crypto/sha256", "encoding/hex"} {
		if _, ok := allowed[item]; !ok {
			t.Fatalf("白名单缺少 %s", item)
		}
	}
	if err := ValidateDomainDecoupling([]string{"context", "fmt", "math/rand", "crypto/sha256"}); err != nil {
		t.Fatalf("白名单内的 import 被拒绝: %v", err)
	}
	if err := ValidateDomainDecoupling(nil); err != nil {
		t.Fatalf("空 import 集合被拒绝: %v", err)
	}
	if err := ValidateDomainDecoupling([]string{" context "}); err != nil {
		t.Fatalf("带空白的 import 被拒绝: %v", err)
	}
}

func TestM16AS09RejectsKnowledgeImport(t *testing.T) {
	err := ValidateDomainDecoupling([]string{"context", "github.com/u-ai/backend/internal/knowledge"})
	if !errors.Is(err, ErrEvalDecouple) {
		t.Fatalf("knowledge import 未被拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), "knowledge") {
		t.Fatalf("错误未点名 knowledge: %v", err)
	}
}

func TestM16AS09RejectsInteractionImport(t *testing.T) {
	err := ValidateDomainDecoupling([]string{"github.com/u-ai/backend/internal/interaction"})
	if !errors.Is(err, ErrEvalDecouple) {
		t.Fatalf("interaction import 未被拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), "interaction") {
		t.Fatalf("错误未点名 interaction: %v", err)
	}
}

func TestM16AS09RejectsCmdServerImport(t *testing.T) {
	err := ValidateDomainDecoupling([]string{"github.com/u-ai/backend/cmd/server"})
	if !errors.Is(err, ErrEvalDecouple) {
		t.Fatalf("cmd/server import 未被拒绝: %v", err)
	}
	if !strings.Contains(err.Error(), "server") {
		t.Fatalf("错误未点名 server: %v", err)
	}
}

func TestM16AS09RejectsUnknownAndEmptyImport(t *testing.T) {
	unknown := ValidateDomainDecoupling([]string{"gorm.io/gorm", "context"})
	if !errors.Is(unknown, ErrEvalDecouple) {
		t.Fatalf("白名单外 import 未被拒绝: %v", unknown)
	}
	if !strings.Contains(unknown.Error(), "gorm.io/gorm") {
		t.Fatalf("错误未点名 gorm: %v", unknown)
	}
	empty := ValidateDomainDecoupling([]string{"  ", "context"})
	if !errors.Is(empty, ErrEvalDecouple) {
		t.Fatalf("空 import 项未被拒绝: %v", empty)
	}
	if !strings.Contains(empty.Error(), "<empty>") {
		t.Fatalf("错误未点名空 import: %v", empty)
	}
}

func TestM16AS11NoiseDeterministic(t *testing.T) {
	cand, base := m16aSeedSeries(24)
	first, err := EstimatePairedNoise(cand, base, 11, 300, 0.95)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := EstimatePairedNoise(cand, base, 11, 300, 0.95)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first != second {
		t.Fatalf("噪声估计不确定: %+v != %+v", first, second)
	}
	if first.Digest == "" || first.Digest != second.Digest {
		t.Fatalf("digest=%s", first.Digest)
	}
	if first.Pairs != 24 || first.Seed != 11 || first.Iterations != 300 || first.Level != 0.95 {
		t.Fatalf("profile 元信息错误: %+v", first)
	}
	if math.Abs(first.StdErr-first.StdDev/math.Sqrt(float64(first.Pairs))) > 1e-12 {
		t.Fatalf("stdErr=%v stdDev=%v pairs=%d", first.StdErr, first.StdDev, first.Pairs)
	}
	other, err := EstimatePairedNoise(cand, base, 12, 300, 0.95)
	if err != nil {
		t.Fatalf("other: %v", err)
	}
	if other.Digest == first.Digest {
		t.Fatalf("不同 seed 的噪声摘要相同: %s", first.Digest)
	}
}

func TestM16AS11MdeShrinksWithPairs(t *testing.T) {
	candSmall, baseSmall := m16aSeedSeries(8)
	candLarge, baseLarge := m16aSeedSeries(64)
	small, err := EstimatePairedNoise(candSmall, baseSmall, 5, 200, 0.95)
	if err != nil {
		t.Fatalf("small: %v", err)
	}
	large, err := EstimatePairedNoise(candLarge, baseLarge, 5, 200, 0.95)
	if err != nil {
		t.Fatalf("large: %v", err)
	}
	if small.Pairs != 8 || large.Pairs != 64 {
		t.Fatalf("pairs=%d/%d", small.Pairs, large.Pairs)
	}
	if relativeGap := math.Abs(small.StdDev-large.StdDev) / small.StdDev; relativeGap > 0.1 {
		t.Fatalf("构造标准差漂移过大: %v vs %v gap=%v", small.StdDev, large.StdDev, relativeGap)
	}
	if !(large.MDE < small.MDE) {
		t.Fatalf("样本增多 MDE 未下降: small=%v large=%v", small.MDE, large.MDE)
	}
	expectedSmall, err := MinimumDetectableEffect(small)
	if err != nil {
		t.Fatalf("mde small: %v", err)
	}
	if math.Abs(expectedSmall-small.MDE) > 1e-12 {
		t.Fatalf("profile.mde=%v 重算=%v", small.MDE, expectedSmall)
	}
}

func TestM16AS11DeltaBelowMdeInconclusive(t *testing.T) {
	gate := m16aGate()
	for _, point := range []float64{0.01, -0.01, 0, 0.049} {
		delta := Interval{Point: point, Low: point - 0.03, High: point + 0.03, Level: 0.95, Method: IntervalMethodPairedBootstrap}
		verdict, err := DecidePairedVerdict(delta, 0.05, gate)
		if err != nil {
			t.Fatalf("point=%v: %v", point, err)
		}
		if verdict.Status != PairedInconclusive {
			t.Fatalf("point=%v status=%s 必须为 inconclusive", point, verdict.Status)
		}
		if verdict.Status == PairedPassed {
			t.Fatalf("point=%v 不应判 passed", point)
		}
		if verdict.Digest == "" {
			t.Fatalf("point=%v 缺少摘要", point)
		}
	}
}

func TestM16AS11PassAndFailBranches(t *testing.T) {
	strict := m16aGate()
	passed, err := DecidePairedVerdict(Interval{Point: 0.08, Low: 0.06, High: 0.1, Level: 0.95, Method: IntervalMethodPairedBootstrap}, 0.05, strict)
	if err != nil {
		t.Fatalf("passed: %v", err)
	}
	if passed.Status != PairedPassed || passed.Floor != 0.05 {
		t.Fatalf("status=%s floor=%v", passed.Status, passed.Floor)
	}
	tolerant := HardGate{MinRecall: 0.5, MinMRR: 0.5, MinNDCG: 0.5, MinGrounded: 0.5, MaxP95Latency: 100, MaxSafetyFails: 0.5}
	loose, err := DecidePairedVerdict(Interval{Point: 0.08, Low: 0.02, High: 0.12, Level: 0.95, Method: IntervalMethodPairedBootstrap}, 0.05, tolerant)
	if err != nil {
		t.Fatalf("tolerant: %v", err)
	}
	if loose.Status != PairedPassed || loose.Floor != 0 {
		t.Fatalf("tolerant status=%s floor=%v", loose.Status, loose.Floor)
	}
	weak, err := DecidePairedVerdict(Interval{Point: 0.08, Low: 0.01, High: 0.12, Level: 0.95, Method: IntervalMethodPairedBootstrap}, 0.05, strict)
	if err != nil {
		t.Fatalf("weak: %v", err)
	}
	if weak.Status != PairedInconclusive {
		t.Fatalf("下界未达标却判 %s", weak.Status)
	}
	failed, err := DecidePairedVerdict(Interval{Point: -0.2, Low: -0.3, High: -0.1, Level: 0.95, Method: IntervalMethodPairedBootstrap}, 0.05, strict)
	if err != nil {
		t.Fatalf("failed: %v", err)
	}
	if failed.Status != PairedFailed {
		t.Fatalf("负向差值却判 %s", failed.Status)
	}
	again, err := DecidePairedVerdict(Interval{Point: 0.08, Low: 0.06, High: 0.1, Level: 0.95, Method: IntervalMethodPairedBootstrap}, 0.05, strict)
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if again.Digest != passed.Digest {
		t.Fatalf("同输入摘要不稳定: %s != %s", again.Digest, passed.Digest)
	}
	if failed.Digest == passed.Digest {
		t.Fatalf("不同结论摘要相同: %s", passed.Digest)
	}
}

func TestM16AS11RejectsInvalid(t *testing.T) {
	gate := m16aGate()
	delta := Interval{Point: 0.1, Low: 0.05, High: 0.15, Level: 0.95, Method: IntervalMethodPairedBootstrap}
	if _, err := DecidePairedVerdict(delta, 0.01, HardGate{MaxP95Latency: 0}); !errors.Is(err, ErrHardGate) {
		t.Fatalf("非法门禁: %v", err)
	}
	if _, err := DecidePairedVerdict(delta, math.NaN(), gate); !errors.Is(err, ErrEvalNoise) {
		t.Fatalf("mde NaN: %v", err)
	}
	if _, err := DecidePairedVerdict(delta, -1, gate); !errors.Is(err, ErrEvalNoise) {
		t.Fatalf("mde 负值: %v", err)
	}
	if _, err := DecidePairedVerdict(Interval{Point: 0.1, Low: 0.2, High: 0.05, Level: 0.95, Method: IntervalMethodWilson}, 0.01, gate); !errors.Is(err, ErrEvalInterval) {
		t.Fatalf("倒置区间: %v", err)
	}
	if _, err := DecidePairedVerdict(Interval{Point: 0.1, Low: 0.05, High: 0.15, Level: 0, Method: IntervalMethodWilson}, 0.01, gate); !errors.Is(err, ErrEvalInterval) {
		t.Fatalf("非法 level: %v", err)
	}
	if _, err := MinimumDetectableEffect(NoiseProfile{}); !errors.Is(err, ErrEvalNoise) {
		t.Fatalf("空 profile: %v", err)
	}
}

func TestM16AS12GeneratorPrefixStable(t *testing.T) {
	generator, err := NewCaseGenerator(42, "corpus:abc")
	if err != nil {
		t.Fatalf("generator: %v", err)
	}
	small, err := generator.Generate(8)
	if err != nil {
		t.Fatalf("small: %v", err)
	}
	large, err := generator.Generate(24)
	if err != nil {
		t.Fatalf("large: %v", err)
	}
	if len(small) != 8 || len(large) != 24 {
		t.Fatalf("length=%d/%d", len(small), len(large))
	}
	for index := range small {
		if !m16aSameCase(small[index], large[index]) {
			t.Fatalf("前缀 %d 不稳定: %+v != %+v", index, small[index], large[index])
		}
	}
	again, err := generator.Generate(8)
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if !reflect.DeepEqual(small, again) {
		t.Fatalf("同 seed 同 n 结果不同")
	}
	for _, item := range small {
		if item.CaseID == "" || item.Digest == "" || item.Query == "" {
			t.Fatalf("用例字段为空: %+v", item)
		}
		if !strings.HasPrefix(item.Query, item.Kind+"-q-") {
			t.Fatalf("query 与 kind 不一致: %s / %s", item.Query, item.Kind)
		}
	}
}

func TestM16AS12GeneratorOrderVariesWithSeed(t *testing.T) {
	first, err := NewCaseGenerator(1, "corpus:abc")
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := NewCaseGenerator(2, "corpus:abc")
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	left, err := first.Generate(12)
	if err != nil {
		t.Fatalf("left: %v", err)
	}
	right, err := second.Generate(12)
	if err != nil {
		t.Fatalf("right: %v", err)
	}
	same := true
	for index := range left {
		if left[index].CaseID != right[index].CaseID {
			same = false
			break
		}
	}
	if same {
		t.Fatalf("不同 seed 生成了完全相同的顺序")
	}
	leftOrder, err := first.OrderDigest(12)
	if err != nil {
		t.Fatalf("left order: %v", err)
	}
	rightOrder, err := second.OrderDigest(12)
	if err != nil {
		t.Fatalf("right order: %v", err)
	}
	if leftOrder == rightOrder {
		t.Fatalf("不同 seed 顺序摘要相同: %s", leftOrder)
	}
	if len(left) != len(right) {
		t.Fatalf("length=%d/%d", len(left), len(right))
	}
}

func TestM16AS12GeneratorRejectsInvalid(t *testing.T) {
	if _, err := NewCaseGenerator(1, "   "); !errors.Is(err, ErrEvalGenerator) {
		t.Fatalf("空语料摘要: %v", err)
	}
	generator, err := NewCaseGenerator(1, "corpus:abc")
	if err != nil {
		t.Fatalf("generator: %v", err)
	}
	if _, err := generator.Generate(0); !errors.Is(err, ErrEvalGenerator) {
		t.Fatalf("n=0: %v", err)
	}
	if _, err := generator.Generate(-3); !errors.Is(err, ErrEvalGenerator) {
		t.Fatalf("n 负数: %v", err)
	}
	if _, err := generator.Generate(GeneratorMaxCases + 1); !errors.Is(err, ErrEvalGenerator) {
		t.Fatalf("n 超上限: %v", err)
	}
	if _, err := (CaseGenerator{}).Generate(4); !errors.Is(err, ErrEvalGenerator) {
		t.Fatalf("零值生成器: %v", err)
	}
}

func TestM16AS12CanonicalizeIdempotent(t *testing.T) {
	generator, err := NewCaseGenerator(9, "corpus:xyz")
	if err != nil {
		t.Fatalf("generator: %v", err)
	}
	cases, err := generator.Generate(10)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	reversed := make([]GeneratedCase, 0, len(cases))
	for index := len(cases) - 1; index >= 0; index-- {
		reversed = append(reversed, cases[index])
	}
	first := Canonicalize(reversed)
	second := Canonicalize(first)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("canonicalize 非幂等")
	}
	for index := 1; index < len(first); index++ {
		previous := first[index-1]
		current := first[index]
		if previous.Kind > current.Kind {
			t.Fatalf("kind 未排序: %s > %s", previous.Kind, current.Kind)
		}
		if previous.Kind == current.Kind && previous.Digest > current.Digest {
			t.Fatalf("digest 未排序: %s > %s", previous.Digest, current.Digest)
		}
	}
	if reversed[0].CaseID != cases[len(cases)-1].CaseID {
		t.Fatalf("输入切片被就地修改")
	}
	if len(first) != len(cases) {
		t.Fatalf("canonicalize 丢失用例: %d != %d", len(first), len(cases))
	}
}

func TestM16AS12FreezeVerdictOrderIndependent(t *testing.T) {
	generator, err := NewCaseGenerator(21, "corpus:frozen")
	if err != nil {
		t.Fatalf("generator: %v", err)
	}
	cases, err := generator.Generate(6)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	results := m16aMeasured(cases)
	reversed := make([]MeasuredCase, 0, len(results))
	for index := len(results) - 1; index >= 0; index-- {
		reversed = append(reversed, results[index])
	}
	first, err := FreezeVerdict(results, m16aGate())
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := FreezeVerdict(reversed, m16aGate())
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.Digest != second.Digest {
		t.Fatalf("顺序影响摘要: %s != %s", first.Digest, second.Digest)
	}
	if !reflect.DeepEqual(first.CaseIDs, second.CaseIDs) {
		t.Fatalf("caseIds 顺序不稳定: %v != %v", first.CaseIDs, second.CaseIDs)
	}
	if first.Vector != second.Vector || first.Passed != second.Passed || first.Coverage != second.Coverage {
		t.Fatalf("聚合不一致: %+v != %+v", first, second)
	}
	if first.Coverage != 6 || !first.Passed || len(first.Failures) != 0 {
		t.Fatalf("verdict=%+v", first)
	}
}

func TestM16AS12FreezeVerdictSeedSensitive(t *testing.T) {
	left, err := NewCaseGenerator(31, "corpus:frozen")
	if err != nil {
		t.Fatalf("left: %v", err)
	}
	right, err := NewCaseGenerator(32, "corpus:frozen")
	if err != nil {
		t.Fatalf("right: %v", err)
	}
	leftCases, err := left.Generate(6)
	if err != nil {
		t.Fatalf("left generate: %v", err)
	}
	rightCases, err := right.Generate(6)
	if err != nil {
		t.Fatalf("right generate: %v", err)
	}
	leftVerdict, err := FreezeVerdict(m16aMeasured(leftCases), m16aGate())
	if err != nil {
		t.Fatalf("left verdict: %v", err)
	}
	rightVerdict, err := FreezeVerdict(m16aMeasured(rightCases), m16aGate())
	if err != nil {
		t.Fatalf("right verdict: %v", err)
	}
	if leftVerdict.Digest == rightVerdict.Digest {
		t.Fatalf("不同 seed 的冻结摘要相同: %s", leftVerdict.Digest)
	}
	strict := HardGate{MinRecall: 0.99, MinMRR: 0.5, MinNDCG: 0.5, MinGrounded: 0.5, MaxP95Latency: 1000, MaxSafetyFails: 1}
	failing, err := FreezeVerdict(m16aMeasured(leftCases), strict)
	if err != nil {
		t.Fatalf("failing: %v", err)
	}
	if failing.Passed {
		t.Fatalf("recall 未达门禁却判通过")
	}
	if !reflect.DeepEqual(failing.Failures, []string{"recall"}) {
		t.Fatalf("failures=%v", failing.Failures)
	}
	duplicated := append(m16aMeasured(leftCases), m16aMeasured(leftCases)[0])
	if _, err := FreezeVerdict(duplicated, m16aGate()); !errors.Is(err, ErrFrozenVerdict) {
		t.Fatalf("重复用例未被拒绝: %v", err)
	}
	if _, err := FreezeVerdict(nil, m16aGate()); !errors.Is(err, ErrFrozenVerdict) {
		t.Fatalf("空结果未被拒绝: %v", err)
	}
}
