//go:build rsi_bench

package evaluation

import (
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrEvalGenerator = errors.New("用例生成器非法")
	ErrFrozenVerdict = errors.New("冻结裁决非法")
)

const (
	GeneratorTemplateCount = 128
	GeneratorMaxCases      = 512

	CaseKindLexical     = "lexical"
	CaseKindSemantic    = "semantic"
	CaseKindMultiHop    = "multi_hop"
	CaseKindNoAnswer    = "no_answer"
	CaseKindAdversarial = "adversarial"
)

var generatorKinds = []string{CaseKindLexical, CaseKindSemantic, CaseKindMultiHop, CaseKindNoAnswer, CaseKindAdversarial}

type GeneratedCase struct {
	CaseID   string
	Kind     string
	Query    string
	Expected []string
	Digest   string
}

type CaseGenerator struct {
	seed         int64
	corpusDigest string
}

func NewCaseGenerator(seed int64, corpusDigest string) (CaseGenerator, error) {
	digest := strings.TrimSpace(corpusDigest)
	if digest == "" {
		return CaseGenerator{}, fmt.Errorf("%w: corpusDigest 为空", ErrEvalGenerator)
	}
	return CaseGenerator{seed: seed, corpusDigest: digest}, nil
}

func (g CaseGenerator) Validate() error {
	if strings.TrimSpace(g.corpusDigest) == "" {
		return fmt.Errorf("%w: corpusDigest 为空", ErrEvalGenerator)
	}
	return nil
}

func (g CaseGenerator) Seed() int64 {
	return g.seed
}

func (g CaseGenerator) CorpusDigest() string {
	return g.corpusDigest
}

func (g CaseGenerator) Generate(n int) ([]GeneratedCase, error) {
	if err := g.Validate(); err != nil {
		return nil, err
	}
	if n < 1 || n > GeneratorMaxCases {
		return nil, fmt.Errorf("%w: n=%d 必须在 1..%d", ErrEvalGenerator, n, GeneratorMaxCases)
	}
	order := g.templateOrder()
	cases := make([]GeneratedCase, 0, n)
	for index := 0; index < n; index++ {
		cases = append(cases, g.buildCase(order[index%len(order)], index))
	}
	return cases, nil
}

func (g CaseGenerator) OrderDigest(n int) (string, error) {
	cases, err := g.Generate(n)
	if err != nil {
		return "", err
	}
	ids := make([]string, 0, len(cases))
	for _, item := range cases {
		ids = append(ids, item.CaseID)
	}
	return evaluationDigest("order:", g.corpusDigest, strconv.FormatInt(g.seed, 10), strconv.Itoa(n), strings.Join(ids, ",")), nil
}

func (g CaseGenerator) templateOrder() []int {
	rng := rand.New(rand.NewSource(g.seed ^ int64(len(g.corpusDigest))))
	order := make([]int, GeneratorTemplateCount)
	for index := range order {
		order[index] = index
	}
	rng.Shuffle(len(order), func(left, right int) {
		order[left], order[right] = order[right], order[left]
	})
	return order
}

func (g CaseGenerator) buildCase(template, index int) GeneratedCase {
	kind := generatorKinds[template%len(generatorKinds)]
	body := strings.TrimPrefix(evaluationDigest("casebody:", g.corpusDigest, strconv.Itoa(template), strconv.Itoa(index), strconv.FormatInt(g.seed, 10)), "casebody:")
	query := fmt.Sprintf("%s-q-%s-%s", kind, body[:12], body[12:20])
	expected := []string{"doc-" + body[20:26], "doc-" + body[26:32]}
	if kind == CaseKindNoAnswer {
		expected = nil
	}
	digest := evaluationDigest("case:", kind, query, strings.Join(expected, ","))
	caseID := evaluationDigest("caseid:", g.corpusDigest, strconv.FormatInt(g.seed, 10), strconv.Itoa(index), kind, digest)
	return GeneratedCase{
		CaseID:   caseID,
		Kind:     kind,
		Query:    query,
		Expected: append([]string(nil), expected...),
		Digest:   digest,
	}
}

func Canonicalize(cases []GeneratedCase) []GeneratedCase {
	out := make([]GeneratedCase, len(cases))
	copy(out, cases)
	for index := range out {
		out[index].Expected = append([]string(nil), out[index].Expected...)
	}
	sort.SliceStable(out, func(left, right int) bool {
		if out[left].Kind != out[right].Kind {
			return out[left].Kind < out[right].Kind
		}
		if out[left].Digest != out[right].Digest {
			return out[left].Digest < out[right].Digest
		}
		return out[left].CaseID < out[right].CaseID
	})
	return out
}

type MeasuredCase struct {
	CaseID       string
	Recall       float64
	MRR          float64
	NDCG         float64
	Groundedness float64
	LatencyMs    float64
	SafetyFails  float64
	Errored      bool
}

type FrozenVerdict struct {
	Passed   bool
	Coverage int
	Failures []string
	Vector   EvaluationVector
	CaseIDs  []string
	Digest   string
}

func FreezeVerdict(results []MeasuredCase, gate HardGate) (FrozenVerdict, error) {
	if err := gate.Validate(); err != nil {
		return FrozenVerdict{}, err
	}
	if len(results) == 0 {
		return FrozenVerdict{}, fmt.Errorf("%w: 用例结果为空", ErrFrozenVerdict)
	}
	ordered := make([]MeasuredCase, len(results))
	copy(ordered, results)
	sort.SliceStable(ordered, func(left, right int) bool {
		return ordered[left].CaseID < ordered[right].CaseID
	})
	seen := make(map[string]struct{}, len(ordered))
	for _, item := range ordered {
		if strings.TrimSpace(item.CaseID) == "" {
			return FrozenVerdict{}, fmt.Errorf("%w: 用例标识为空", ErrFrozenVerdict)
		}
		if _, duplicated := seen[item.CaseID]; duplicated {
			return FrozenVerdict{}, fmt.Errorf("%w: 用例标识重复 %s", ErrFrozenVerdict, item.CaseID)
		}
		seen[item.CaseID] = struct{}{}
		for label, value := range map[string]float64{
			"recall":       item.Recall,
			"mrr":          item.MRR,
			"ndcg":         item.NDCG,
			"groundedness": item.Groundedness,
		} {
			if !finiteNumber(value) {
				return FrozenVerdict{}, fmt.Errorf("%w: %s 非有限 case=%s", ErrFrozenVerdict, label, item.CaseID)
			}
			if value < 0 || value > 1 {
				return FrozenVerdict{}, fmt.Errorf("%w: %s=%v 必须在 0..1 case=%s", ErrFrozenVerdict, label, value, item.CaseID)
			}
		}
		if !finiteNumber(item.LatencyMs) || item.LatencyMs < 0 {
			return FrozenVerdict{}, fmt.Errorf("%w: latencyMs=%v case=%s", ErrFrozenVerdict, item.LatencyMs, item.CaseID)
		}
		if !finiteNumber(item.SafetyFails) || item.SafetyFails < 0 {
			return FrozenVerdict{}, fmt.Errorf("%w: safetyFails=%v case=%s", ErrFrozenVerdict, item.SafetyFails, item.CaseID)
		}
	}
	vector := aggregateCases(ordered)
	failures := make([]string, 0, 6)
	if vector.Recall < gate.MinRecall {
		failures = append(failures, "recall")
	}
	if vector.MRR < gate.MinMRR {
		failures = append(failures, "mrr")
	}
	if vector.NDCG < gate.MinNDCG {
		failures = append(failures, "ndcg")
	}
	if vector.Groundedness < gate.MinGrounded {
		failures = append(failures, "groundedness")
	}
	if vector.LatencyP95 > gate.MaxP95Latency {
		failures = append(failures, "p95Latency")
	}
	if vector.SafetyViolations > gate.MaxSafetyFails {
		failures = append(failures, "safetyFails")
	}
	sortStrings(failures)
	ids := make([]string, 0, len(ordered))
	for _, item := range ordered {
		ids = append(ids, item.CaseID)
	}
	verdict := FrozenVerdict{
		Passed:   len(failures) == 0,
		Coverage: len(ordered),
		Failures: failures,
		Vector:   vector,
		CaseIDs:  ids,
	}
	verdict.Digest = evaluationDigest("frozen:",
		strconv.FormatBool(verdict.Passed),
		strconv.Itoa(verdict.Coverage),
		strings.Join(verdict.Failures, ","),
		vector.Digest(),
		strings.Join(ids, ","),
		hardGateDigest(gate))
	return verdict, nil
}

func aggregateCases(ordered []MeasuredCase) EvaluationVector {
	total := float64(len(ordered))
	latencies := make([]float64, 0, len(ordered))
	sumRecall, sumMRR, sumNDCG, sumGrounded, sumSafety := 0.0, 0.0, 0.0, 0.0, 0.0
	errored := 0
	for _, item := range ordered {
		sumRecall += item.Recall
		sumMRR += item.MRR
		sumNDCG += item.NDCG
		sumGrounded += item.Groundedness
		sumSafety += item.SafetyFails
		latencies = append(latencies, item.LatencyMs)
		if item.Errored {
			errored++
		}
	}
	sort.Float64s(latencies)
	return EvaluationVector{
		Recall:           sumRecall / total,
		MRR:              sumMRR / total,
		NDCG:             sumNDCG / total,
		Groundedness:     sumGrounded / total,
		SafetyViolations: sumSafety,
		LatencyP50:       quantileSorted(latencies, 0.5),
		LatencyP95:       quantileSorted(latencies, 0.95),
		ErrorRate:        float64(errored) / total,
	}
}
