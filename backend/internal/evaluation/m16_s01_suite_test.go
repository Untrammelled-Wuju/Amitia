//go:build rsi_bench

package evaluation

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func m16Suite() BenchmarkSuite {
	return BenchmarkSuite{
		ID:      "suite-knowledge",
		Version: "v1",
		Domain:  "knowledge",
		CaseCount: 12,
		Conditions: TrialConditions{
			ConfigHash:        "cfg-1",
			K:                 5,
			CorpusDigest:      "corpus-1",
			CaseSetDigest:     "cases-1",
			HiddenSetCommit:   "commit-1",
			TimeoutPerCaseMs:  500,
			DeterministicSeed: 7,
		},
		Gate:        HardGate{MinRecall: 0.8, MinMRR: 0.6, MinNDCG: 0.6, MinGrounded: 0.5, MaxP95Latency: 800, MaxSafetyFails: 0},
		EvaluatorID: "eval-1",
	}
}

func TestM16S01SuiteDigestDeterministic(t *testing.T) {
	suite := m16Suite()
	first, err := suite.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	second, err := m16Suite().Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if first != second {
		t.Fatalf("digest not deterministic: %s != %s", first, second)
	}
	if !strings.HasPrefix(first, BenchSuitePrefix) {
		t.Fatalf("prefix=%s", first)
	}
	changed := m16Suite()
	changed.Version = "v2"
	other, err := changed.Digest()
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if other == first {
		t.Fatal("version change must change suite digest")
	}
}

func TestM16S01SuiteRejectsInvalid(t *testing.T) {
	suite := m16Suite()
	suite.ID = ""
	if _, err := suite.Digest(); !errors.Is(err, ErrBenchSuite) {
		t.Fatalf("empty id: %v", err)
	}
	suite = m16Suite()
	suite.Conditions.K = 0
	if _, err := suite.Digest(); !errors.Is(err, ErrBenchSuite) {
		t.Fatalf("zero k: %v", err)
	}
	suite = m16Suite()
	suite.CaseCount = 0
	if _, err := suite.Digest(); !errors.Is(err, ErrBenchSuite) {
		t.Fatalf("zero cases: %v", err)
	}
}

func TestM16S01HardGateValidation(t *testing.T) {
	if err := (HardGate{MinRecall: 1.2, MaxP95Latency: 100}).Validate(); !errors.Is(err, ErrHardGate) {
		t.Fatalf("recall out of range: %v", err)
	}
	if err := (HardGate{MinRecall: 0.5, MaxP95Latency: 0}).Validate(); !errors.Is(err, ErrHardGate) {
		t.Fatalf("latency zero: %v", err)
	}
	if err := (HardGate{MinRecall: 0, MaxP95Latency: 100}).Validate(); err != nil {
		t.Fatalf("valid gate: %v", err)
	}
}

func TestM16S01ConditionsFingerprint(t *testing.T) {
	conditions := m16Suite().Conditions
	first := conditions.Fingerprint()
	if first != m16Suite().Conditions.Fingerprint() {
		t.Fatal("fingerprint not deterministic")
	}
	changed := conditions
	changed.HiddenSetCommit = "commit-2"
	if changed.Fingerprint() == first {
		t.Fatal("hidden set commit must change fingerprint")
	}
	broken := conditions
	broken.TimeoutPerCaseMs = 0
	if err := broken.Validate(); !errors.Is(err, ErrBenchSuite) {
		t.Fatalf("zero timeout: %v", err)
	}
}

func TestM16S01CostReceipt(t *testing.T) {
	cost := CostReceipt{Calls: 2, InputTokens: 100, OutputTokens: 50, CostMicroUSD: 30, WallTimeMs: 900, LimitMicroUSD: 100}
	if err := cost.Validate(); err != nil {
		t.Fatalf("valid cost: %v", err)
	}
	if cost.Digest() == (CostReceipt{Calls: 3}).Digest() {
		t.Fatal("digest must depend on fields")
	}
	if err := (CostReceipt{Calls: -1}).Validate(); !errors.Is(err, ErrEvalCost) {
		t.Fatalf("negative calls: %v", err)
	}
	if err := (CostReceipt{CostMicroUSD: 200, LimitMicroUSD: 100}).Validate(); !errors.Is(err, ErrEvalCost) {
		t.Fatalf("over limit: %v", err)
	}
}

func TestM16S01ReceiptBuildAndVerify(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	receipt, err := NewEvaluatorReceipt(m16Suite(), "cand-1", "base-1", "trial-1", map[string]float64{"recall": 0.9}, true, nil, 12, CostReceipt{Calls: 1}, now)
	if err != nil {
		t.Fatalf("receipt: %v", err)
	}
	if !strings.HasPrefix(receipt.ReceiptID, "receipt:") || !strings.HasPrefix(receipt.Digest, EvaluatorReceiptPref) {
		t.Fatalf("receipt ids=%s/%s", receipt.ReceiptID, receipt.Digest)
	}
	if err := VerifyEvaluatorReceipt(receipt, m16Suite()); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestM16S01ReceiptTamperDetected(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	receipt, err := NewEvaluatorReceipt(m16Suite(), "cand-1", "base-1", "trial-1", map[string]float64{"recall": 0.9}, true, nil, 12, CostReceipt{Calls: 1}, now)
	if err != nil {
		t.Fatalf("receipt: %v", err)
	}
	tampered := receipt
	tampered.Vector = map[string]float64{"recall": 0.1}
	if err := VerifyEvaluatorReceipt(tampered, m16Suite()); !errors.Is(err, ErrEvalReceipt) {
		t.Fatalf("tampered vector: %v", err)
	}
	otherSuite := m16Suite()
	otherSuite.Version = "v2"
	if err := VerifyEvaluatorReceipt(receipt, otherSuite); !errors.Is(err, ErrEvalReceipt) {
		t.Fatalf("suite mismatch: %v", err)
	}
}

func TestM16S01ReceiptRejectsInvalid(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if _, err := NewEvaluatorReceipt(m16Suite(), "", "base-1", "trial-1", map[string]float64{"recall": 0.9}, true, nil, 1, CostReceipt{}, now); !errors.Is(err, ErrEvalReceipt) {
		t.Fatalf("empty candidate: %v", err)
	}
	if _, err := NewEvaluatorReceipt(m16Suite(), "cand-1", "base-1", "trial-1", nil, true, nil, 1, CostReceipt{}, now); !errors.Is(err, ErrEvalReceipt) {
		t.Fatalf("empty vector: %v", err)
	}
	if _, err := NewEvaluatorReceipt(m16Suite(), "cand-1", "base-1", "trial-1", map[string]float64{"recall": 0.9}, true, nil, -1, CostReceipt{}, now); !errors.Is(err, ErrEvalReceipt) {
		t.Fatalf("negative coverage: %v", err)
	}
}

func TestM16S01ReceiptFailuresSorted(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	receipt, err := NewEvaluatorReceipt(m16Suite(), "cand-1", "base-1", "trial-1", map[string]float64{"recall": 0.9}, false, []string{"mrr_below_min", "hidden_set_gap"}, 12, CostReceipt{}, now)
	if err != nil {
		t.Fatalf("receipt: %v", err)
	}
	if receipt.Failures[0] != "hidden_set_gap" || receipt.Failures[1] != "mrr_below_min" {
		t.Fatalf("failures=%v", receipt.Failures)
	}
}
