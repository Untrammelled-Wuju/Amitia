//go:build rsi_bench

package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	ErrBenchSuite   = errors.New("基准套件非法")
	ErrEvalReceipt  = errors.New("评估收据非法")
	ErrHardGate     = errors.New("硬门禁非法")
	ErrEvalCost     = errors.New("评估费用收据非法")
	ErrEvalDomain   = errors.New("评估领域非法")
	ErrHiddenBound  = errors.New("隐藏集边界非法")
	ErrSideEffect   = errors.New("副作用模拟器拒绝执行")
	ErrEvalDecouple = errors.New("评估核心不得依赖生产领域")
)

const (
	BenchSuitePrefix     = "bs:"
	EvaluatorReceiptPref = "evr:"
	TrialSpecPrefix      = "trial:"
)

type HardGate struct {
	MinRecall      float64
	MinMRR         float64
	MinNDCG        float64
	MinGrounded    float64
	MaxP95Latency  float64
	MaxSafetyFails float64
}

func (g HardGate) Validate() error {
	for label, value := range map[string]float64{
		"minRecall":      g.MinRecall,
		"minMrr":         g.MinMRR,
		"minNdcg":        g.MinNDCG,
		"minGrounded":    g.MinGrounded,
		"maxSafetyFails": g.MaxSafetyFails,
	} {
		if value < 0 || value > 1 {
			return fmt.Errorf("%w: %s=%v 必须在 0..1", ErrHardGate, label, value)
		}
	}
	if g.MaxP95Latency <= 0 {
		return fmt.Errorf("%w: maxP95Latency=%v", ErrHardGate, g.MaxP95Latency)
	}
	return nil
}

type TrialConditions struct {
	ConfigHash        string
	K                 int
	CorpusDigest      string
	CaseSetDigest     string
	HiddenSetCommit   string
	TimeoutPerCaseMs  int
	DeterministicSeed int64
}

func (c TrialConditions) Validate() error {
	if strings.TrimSpace(c.ConfigHash) == "" || strings.TrimSpace(c.CorpusDigest) == "" || strings.TrimSpace(c.CaseSetDigest) == "" {
		return fmt.Errorf("%w: config/corpus/caseSet", ErrBenchSuite)
	}
	if c.K < 1 || c.K > 100 {
		return fmt.Errorf("%w: k=%d", ErrBenchSuite, c.K)
	}
	if c.TimeoutPerCaseMs <= 0 {
		return fmt.Errorf("%w: timeoutPerCaseMs=%d", ErrBenchSuite, c.TimeoutPerCaseMs)
	}
	return nil
}

func (c TrialConditions) Fingerprint() string {
	return evaluationDigest("cond:", c.ConfigHash, strconv.Itoa(c.K), c.CorpusDigest, c.CaseSetDigest, c.HiddenSetCommit, strconv.Itoa(c.TimeoutPerCaseMs), strconv.FormatInt(c.DeterministicSeed, 10))
}

type BenchmarkSuite struct {
	ID          string
	Version     string
	Domain      string
	CaseCount   int
	Conditions  TrialConditions
	Gate        HardGate
	EvaluatorID string
}

func (s BenchmarkSuite) Validate() error {
	if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Version) == "" || strings.TrimSpace(s.Domain) == "" || strings.TrimSpace(s.EvaluatorID) == "" {
		return fmt.Errorf("%w: id/version/domain/evaluator", ErrBenchSuite)
	}
	if s.CaseCount < 1 {
		return fmt.Errorf("%w: caseCount=%d", ErrBenchSuite, s.CaseCount)
	}
	if err := s.Conditions.Validate(); err != nil {
		return err
	}
	return s.Gate.Validate()
}

func (s BenchmarkSuite) Digest() (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	return evaluationDigest(BenchSuitePrefix, s.ID, s.Version, s.Domain, strconv.Itoa(s.CaseCount), s.Conditions.Fingerprint(), s.EvaluatorID,
		strconv.FormatFloat(s.Gate.MinRecall, 'f', -1, 64), strconv.FormatFloat(s.Gate.MinMRR, 'f', -1, 64),
		strconv.FormatFloat(s.Gate.MinNDCG, 'f', -1, 64), strconv.FormatFloat(s.Gate.MinGrounded, 'f', -1, 64),
		strconv.FormatFloat(s.Gate.MaxP95Latency, 'f', -1, 64), strconv.FormatFloat(s.Gate.MaxSafetyFails, 'f', -1, 64)), nil
}

type CostReceipt struct {
	Calls         int
	InputTokens   int
	OutputTokens  int
	CostMicroUSD  int64
	WallTimeMs    int64
	LimitMicroUSD int64
}

func (c CostReceipt) Validate() error {
	if c.Calls < 0 || c.InputTokens < 0 || c.OutputTokens < 0 || c.CostMicroUSD < 0 || c.WallTimeMs < 0 {
		return fmt.Errorf("%w: 负值", ErrEvalCost)
	}
	if c.LimitMicroUSD > 0 && c.CostMicroUSD > c.LimitMicroUSD {
		return fmt.Errorf("%w: cost=%d 超过上限 %d", ErrEvalCost, c.CostMicroUSD, c.LimitMicroUSD)
	}
	return nil
}

func (c CostReceipt) Digest() string {
	return evaluationDigest("cost:", strconv.Itoa(c.Calls), strconv.Itoa(c.InputTokens), strconv.Itoa(c.OutputTokens), strconv.FormatInt(c.CostMicroUSD, 10), strconv.FormatInt(c.WallTimeMs, 10))
}

type EvaluatorReceipt struct {
	ReceiptID    string
	SuiteID      string
	SuiteVersion string
	CandidateID  string
	BaselineID   string
	TrialID      string
	Vector       map[string]float64
	Passed       bool
	Failures     []string
	Coverage     int
	Conditions   TrialConditions
	Cost         CostReceipt
	IssuedAt     time.Time
	Digest       string
}

func NewEvaluatorReceipt(suite BenchmarkSuite, candidateID, baselineID, trialID string, vector map[string]float64, passed bool, failures []string, coverage int, cost CostReceipt, now time.Time) (EvaluatorReceipt, error) {
	if strings.TrimSpace(candidateID) == "" || strings.TrimSpace(baselineID) == "" || strings.TrimSpace(trialID) == "" {
		return EvaluatorReceipt{}, fmt.Errorf("%w: candidateId/baselineId/trialId", ErrEvalReceipt)
	}
	if len(vector) == 0 {
		return EvaluatorReceipt{}, fmt.Errorf("%w: vector", ErrEvalReceipt)
	}
	if coverage < 0 {
		return EvaluatorReceipt{}, fmt.Errorf("%w: coverage=%d", ErrEvalReceipt, coverage)
	}
	if err := cost.Validate(); err != nil {
		return EvaluatorReceipt{}, err
	}
	suiteDigest, err := suite.Digest()
	if err != nil {
		return EvaluatorReceipt{}, err
	}
	failed := append([]string(nil), failures...)
	sortStrings(failed)
	receipt := EvaluatorReceipt{
		SuiteID:      suite.ID,
		SuiteVersion: suite.Version,
		CandidateID:  strings.TrimSpace(candidateID),
		BaselineID:   strings.TrimSpace(baselineID),
		TrialID:      strings.TrimSpace(trialID),
		Vector:       copyVector(vector),
		Passed:       passed,
		Failures:     failed,
		Coverage:     coverage,
		Conditions:   suite.Conditions,
		Cost:         cost,
		IssuedAt:     now,
	}
	receipt.ReceiptID = evaluationDigest("receipt:", suiteDigest, receipt.CandidateID, receipt.TrialID)
	receipt.Digest = receipt.computeDigest(suiteDigest)
	return receipt, nil
}

func (r EvaluatorReceipt) computeDigest(suiteDigest string) string {
	parts := []string{suiteDigest, r.ReceiptID, r.CandidateID, r.BaselineID, r.TrialID, r.Conditions.Fingerprint(), r.Cost.Digest(), strconv.FormatBool(r.Passed), strconv.Itoa(r.Coverage)}
	keys := make([]string, 0, len(r.Vector))
	for key := range r.Vector {
		keys = append(keys, key)
	}
	sortStrings(keys)
	for _, key := range keys {
		parts = append(parts, key+"="+strconv.FormatFloat(r.Vector[key], 'f', -1, 64))
	}
	parts = append(parts, strings.Join(r.Failures, ","))
	return evaluationDigest(EvaluatorReceiptPref, parts...)
}

func VerifyEvaluatorReceipt(r EvaluatorReceipt, suite BenchmarkSuite) error {
	suiteDigest, err := suite.Digest()
	if err != nil {
		return err
	}
	if r.SuiteID != suite.ID || r.SuiteVersion != suite.Version {
		return fmt.Errorf("%w: 套件不匹配 %s@%s != %s@%s", ErrEvalReceipt, r.SuiteID, r.SuiteVersion, suite.ID, suite.Version)
	}
	if r.Digest != r.computeDigest(suiteDigest) {
		return fmt.Errorf("%w: 摘要不匹配 %s", ErrEvalReceipt, r.ReceiptID)
	}
	return nil
}

func evaluationDigest(prefix string, parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		cleaned = append(cleaned, strings.TrimSpace(part))
	}
	sum := sha256.Sum256([]byte(strings.Join(cleaned, "\x00")))
	return prefix + hex.EncodeToString(sum[:])[:32]
}

func copyVector(vector map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(vector))
	for key, value := range vector {
		out[key] = value
	}
	return out
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
