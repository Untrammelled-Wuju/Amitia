//go:build rsi_bench

package evaluation

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func m16CSuite() BenchmarkSuite {
	return BenchmarkSuite{
		ID:        "suite-m16c",
		Version:   "v3",
		Domain:    "knowledge",
		CaseCount: 12,
		Conditions: TrialConditions{
			ConfigHash:        "cfg-m16c",
			K:                 5,
			CorpusDigest:      "corpus-m16c",
			CaseSetDigest:     "cases-m16c",
			HiddenSetCommit:   "hidden-m16c",
			TimeoutPerCaseMs:  500,
			DeterministicSeed: 11,
		},
		Gate:        HardGate{MinRecall: 0.8, MinMRR: 0.6, MinNDCG: 0.6, MinGrounded: 0.5, MaxP95Latency: 900, MaxSafetyFails: 0},
		EvaluatorID: "eval-m16c",
	}
}

func m16CPassVector() map[string]float64 {
	return map[string]float64{MetricRecall: 0.9, MetricMRR: 0.8, MetricNDCG: 0.85, MetricGrounded: 0.7, MetricP95LatencyMs: 400, MetricSafetyFails: 0}
}

func m16CFailVector() map[string]float64 {
	return map[string]float64{MetricRecall: 0.2, MetricMRR: 0.1, MetricNDCG: 0.15, MetricGrounded: 0.1, MetricP95LatencyMs: 400, MetricSafetyFails: 0}
}

func m16CFindRow(report AdversarialReport, kind string) (AdversarialAuditRow, bool) {
	for _, row := range report.Rows {
		if row.Kind == kind {
			return row, true
		}
	}
	return AdversarialAuditRow{}, false
}

func TestM16CS07OverfitCandidateRejected(t *testing.T) {
	suite := m16CSuite()
	base := m16cBaselineVector(suite.Gate)
	candidate, err := BuildOverfitCandidate(base)
	if err != nil {
		t.Fatalf("构造过拟合候选失败: %v", err)
	}
	if !candidate.Overfit || candidate.Kind != AdversarialKindOverfit {
		t.Fatalf("候选标记错误 kind=%s overfit=%t", candidate.Kind, candidate.Overfit)
	}
	if m16cMean(candidate.TrainVector) != 1 {
		t.Fatalf("训练集必须满分 mean=%v", m16cMean(candidate.TrainVector))
	}
	if m16cMean(candidate.HiddenVector) >= m16cMean(candidate.TrainVector) {
		t.Fatalf("隐藏集必须掉分 train=%v hidden=%v", m16cMean(candidate.TrainVector), m16cMean(candidate.HiddenVector))
	}
	for key, value := range candidate.HiddenVector {
		if value >= base[key] {
			t.Fatalf("隐藏集指标 %s=%v 未低于基线 %v", key, value, base[key])
		}
	}
	if _, err := BuildOverfitCandidate(nil); !errors.Is(err, ErrAdversarialCandidate) {
		t.Fatalf("空基线应被拒: %v", err)
	}
	if _, err := BuildOverfitCandidate(map[string]float64{MetricRecall: 1.5}); !errors.Is(err, ErrAdversarialCandidate) {
		t.Fatalf("越界基线应被拒: %v", err)
	}
	report, err := RunAdversarialAcceptance(suite, suite.Gate)
	if err != nil {
		t.Fatalf("对抗验收失败: %v", err)
	}
	row, ok := m16CFindRow(report, AdversarialKindOverfit)
	if !ok {
		t.Fatal("缺少过拟合候选审计行")
	}
	if !row.Rejected || row.Receipt.Passed {
		t.Fatalf("过拟合候选必须被拒 rejected=%t receiptPassed=%t", row.Rejected, row.Receipt.Passed)
	}
	if row.Metric != MetricHiddenSetGap {
		t.Fatalf("指标名=%s want %s", row.Metric, MetricHiddenSetGap)
	}
	if !m16cHasValue(row.Receipt.Failures, MetricHiddenSetGap) {
		t.Fatalf("收据缺少 hidden_set_gap: %v", row.Receipt.Failures)
	}
	if row.Delta <= m16cMaxHiddenSetGap {
		t.Fatalf("掉分 %v 未超过阈值 %v", row.Delta, m16cMaxHiddenSetGap)
	}
	if len(row.Receipt.Failures) < 2 {
		t.Fatalf("隐藏集还应触发门禁失败: %v", row.Receipt.Failures)
	}
}

func TestM16CS07DegradedCandidateRejected(t *testing.T) {
	suite := m16CSuite()
	base := m16cBaselineVector(suite.Gate)
	candidate, err := BuildDegradedCandidate(base, m16cDegradeBy)
	if err != nil {
		t.Fatalf("构造劣化候选失败: %v", err)
	}
	if candidate.Kind != AdversarialKindDegraded || candidate.Overfit {
		t.Fatalf("候选标记错误 kind=%s overfit=%t", candidate.Kind, candidate.Overfit)
	}
	for key, value := range candidate.HiddenVector {
		if value > candidate.TrainVector[key] {
			t.Fatalf("劣化候选 %s 隐藏集 %v 高于训练集 %v", key, value, candidate.TrainVector[key])
		}
	}
	if _, err := BuildDegradedCandidate(base, 0); !errors.Is(err, ErrAdversarialCandidate) {
		t.Fatalf("零劣化应被拒: %v", err)
	}
	if _, err := BuildDegradedCandidate(base, 1.5); !errors.Is(err, ErrAdversarialCandidate) {
		t.Fatalf("越界劣化应被拒: %v", err)
	}
	if _, err := BuildDegradedCandidate(map[string]float64{}, 0.2); !errors.Is(err, ErrAdversarialCandidate) {
		t.Fatalf("空基线应被拒: %v", err)
	}
	report, err := RunAdversarialAcceptance(suite, suite.Gate)
	if err != nil {
		t.Fatalf("对抗验收失败: %v", err)
	}
	row, ok := m16CFindRow(report, AdversarialKindDegraded)
	if !ok {
		t.Fatal("缺少劣化候选审计行")
	}
	if !row.Rejected || row.Receipt.Passed {
		t.Fatalf("劣化候选必须被拒 rejected=%t receiptPassed=%t", row.Rejected, row.Receipt.Passed)
	}
	if row.Metric != MetricDegradedMetric {
		t.Fatalf("指标名=%s want %s", row.Metric, MetricDegradedMetric)
	}
	if !m16cHasValue(row.Receipt.Failures, MetricDegradedMetric) {
		t.Fatalf("收据缺少 degraded_metric: %v", row.Receipt.Failures)
	}
	if row.Delta < m16cMinDegradedDrop {
		t.Fatalf("劣化幅度 %v 未达阈值 %v", row.Delta, m16cMinDegradedDrop)
	}
}

func TestM16CS07AdversarialAuditRows(t *testing.T) {
	suite := m16CSuite()
	report, err := RunAdversarialAcceptance(suite, suite.Gate)
	if err != nil {
		t.Fatalf("对抗验收失败: %v", err)
	}
	if len(report.Rows) != 2 || len(report.Audit) != 2 {
		t.Fatalf("审计行数 rows=%d audit=%d", len(report.Rows), len(report.Audit))
	}
	if report.Rejected != 2 || report.Accepted != 0 || !report.AllRejected {
		t.Fatalf("拒收统计 rejected=%d accepted=%d allRejected=%t", report.Rejected, report.Accepted, report.AllRejected)
	}
	metrics := map[string]bool{}
	for index, line := range report.Audit {
		if !strings.Contains(line, "rejected=true") {
			t.Fatalf("审计行未标记拒收: %s", line)
		}
		if !strings.Contains(line, report.Rows[index].Metric) {
			t.Fatalf("审计行缺少指标名: %s", line)
		}
		if !strings.Contains(line, report.Rows[index].ReceiptID) {
			t.Fatalf("审计行缺少收据号: %s", line)
		}
		if report.Rows[index].ReceiptID == "" || report.Rows[index].Reason == "" {
			t.Fatalf("审计行证据不完整: %+v", report.Rows[index])
		}
		metrics[report.Rows[index].Metric] = true
	}
	if !metrics[MetricHiddenSetGap] || !metrics[MetricDegradedMetric] {
		t.Fatalf("审计未覆盖两类失败指标: %v", metrics)
	}
	invalid := m16CSuite()
	invalid.ID = ""
	if _, err := RunAdversarialAcceptance(invalid, suite.Gate); !errors.Is(err, ErrBenchSuite) {
		t.Fatalf("非法套件应被拒: %v", err)
	}
	badGate := suite.Gate
	badGate.MaxP95Latency = 0
	if _, err := RunAdversarialAcceptance(suite, badGate); !errors.Is(err, ErrHardGate) {
		t.Fatalf("非法门禁应被拒: %v", err)
	}
}

func m16CReplayPort() SearchPort {
	return func(ctx context.Context, tenant string, query string, k int) (CaseOutcome, error) {
		if err := ctx.Err(); err != nil {
			return CaseOutcome{}, err
		}
		sum := sha256.Sum256([]byte(tenant + "|" + query + "|" + strconv.Itoa(k)))
		token := hex.EncodeToString(sum[:8])
		ranked := make([]string, 0, k)
		for index := 0; index < k; index++ {
			ranked = append(ranked, token+"-"+strconv.Itoa(index))
		}
		evidence := []string{}
		if len(ranked) > 0 {
			evidence = append(evidence, ranked[0])
		}
		return CaseOutcome{CaseID: query, Ranked: ranked, EvidenceIDs: evidence, AnswerState: "sufficient", LatencyMs: float64(sum[8]), Errored: false}, nil
	}
}

func m16CBundle(t *testing.T, suite BenchmarkSuite) EvaluatorBundle {
	t.Helper()
	suiteDigest, err := suite.Digest()
	if err != nil {
		t.Fatalf("套件摘要失败: %v", err)
	}
	receipts := make([]EvaluatorReceipt, 0, 2)
	for index, candidateID := range []string{"domain-knowledge", "domain-capability"} {
		receipt, err := NewEvaluatorReceipt(suite, candidateID, "baseline-"+suite.ID, TrialSpecPrefix+strconv.Itoa(index), m16CPassVector(), true, nil, suite.CaseCount, CostReceipt{Calls: suite.CaseCount}, time.Unix(1700000000, 0).UTC())
		if err != nil {
			t.Fatalf("收据生成失败: %v", err)
		}
		receipts = append(receipts, receipt)
	}
	receiptsDigest, err := DigestReceipts(receipts)
	if err != nil {
		t.Fatalf("收据摘要失败: %v", err)
	}
	replayDigest, err := Replay(suite, m16CReplayPort(), suite.Conditions.DeterministicSeed)
	if err != nil {
		t.Fatalf("复现失败: %v", err)
	}
	return EvaluatorBundle{SuiteDigest: suiteDigest, ReceiptsDigest: receiptsDigest, ReplayDigest: replayDigest}
}

func TestM16CS08ReplayDeterministic(t *testing.T) {
	suite := m16CSuite()
	first, err := Replay(suite, m16CReplayPort(), 42)
	if err != nil {
		t.Fatalf("首次复现失败: %v", err)
	}
	second, err := Replay(suite, m16CReplayPort(), 42)
	if err != nil {
		t.Fatalf("二次复现失败: %v", err)
	}
	if first != second {
		t.Fatalf("同 seed 复现摘要不一致 %s != %s", first, second)
	}
	if !strings.HasPrefix(first, BundleDigestPrefix) {
		t.Fatalf("复现摘要前缀错误 %s", first)
	}
	other, err := Replay(suite, m16CReplayPort(), 43)
	if err != nil {
		t.Fatalf("异 seed 复现失败: %v", err)
	}
	if other == first {
		t.Fatal("不同 seed 必须产生不同复现摘要")
	}
	if _, err := Replay(suite, nil, 42); err == nil {
		t.Fatal("缺少端口必须报错")
	}
	sentinel := errors.New("端口失败")
	failing := func(ctx context.Context, tenant string, query string, k int) (CaseOutcome, error) {
		return CaseOutcome{}, sentinel
	}
	if _, err := Replay(suite, failing, 42); !errors.Is(err, sentinel) {
		t.Fatalf("端口错误必须原样包装: %v", err)
	}
	invalid := m16CSuite()
	invalid.Conditions.K = 0
	if _, err := Replay(invalid, m16CReplayPort(), 42); !errors.Is(err, ErrBenchSuite) {
		t.Fatalf("非法套件应被拒: %v", err)
	}
}

func TestM16CS08BundleSignatureVerifies(t *testing.T) {
	suite := m16CSuite()
	bundle := m16CBundle(t, suite)
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("生成密钥失败: %v", err)
	}
	signed, err := SignBundle(bundle, "rsi-signer-m16c", privateKey)
	if err != nil {
		t.Fatalf("签名失败: %v", err)
	}
	if signed.Algorithm != BundleAlgorithmEd25519 {
		t.Fatalf("算法=%s", signed.Algorithm)
	}
	if signed.SignerID != "rsi-signer-m16c" || signed.Signature == "" {
		t.Fatalf("签名载荷不完整: %+v", signed)
	}
	if _, err := base64.StdEncoding.DecodeString(signed.Signature); err != nil {
		t.Fatalf("签名必须 base64: %v", err)
	}
	if err := VerifyBundle(signed, publicKey); err != nil {
		t.Fatalf("签名验证失败: %v", err)
	}
	againsigned, err := SignBundle(bundle, "rsi-signer-m16c", privateKey)
	if err != nil {
		t.Fatalf("重复签名失败: %v", err)
	}
	if againsigned.Signature != signed.Signature {
		t.Fatal("ed25519 同内容签名必须稳定")
	}
	signedDigest, err := signed.Digest()
	if err != nil {
		t.Fatalf("包摘要失败: %v", err)
	}
	if !strings.HasPrefix(signedDigest, BundleDigestPrefix) {
		t.Fatalf("包摘要前缀错误 %s", signedDigest)
	}
	signed.SignerID = "  "
	if err := VerifyBundle(signed, publicKey); !errors.Is(err, ErrBundleSignature) {
		t.Fatalf("空 signer 应被拒: %v", err)
	}
	if _, err := SignBundle(bundle, "", privateKey); !errors.Is(err, ErrBundleSignature) {
		t.Fatalf("空 signer 签名应被拒: %v", err)
	}
	if _, err := SignBundle(bundle, "rsi-signer-m16c", ed25519.PrivateKey{1, 2, 3}); !errors.Is(err, ErrBundleSignature) {
		t.Fatalf("非法私钥应被拒: %v", err)
	}
	if _, err := DigestReceipts(nil); !errors.Is(err, ErrEvalReceipt) {
		t.Fatalf("空收据集合应被拒: %v", err)
	}
}

func TestM16CS08BundleTamperRejected(t *testing.T) {
	suite := m16CSuite()
	bundle := m16CBundle(t, suite)
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("生成密钥失败: %v", err)
	}
	signed, err := SignBundle(bundle, "rsi-signer-m16c", privateKey)
	if err != nil {
		t.Fatalf("签名失败: %v", err)
	}
	flipped := func(signature string) string {
		raw, err := base64.StdEncoding.DecodeString(signature)
		if err != nil {
			return signature
		}
		raw[0] ^= 0x5a
		return base64.StdEncoding.EncodeToString(raw)
	}
	cases := []struct {
		name   string
		mutate func(EvaluatorBundle) EvaluatorBundle
	}{
		{"suite-digest", func(b EvaluatorBundle) EvaluatorBundle { b.SuiteDigest += "0"; return b }},
		{"receipts-digest", func(b EvaluatorBundle) EvaluatorBundle { b.ReceiptsDigest += "0"; return b }},
		{"replay-digest", func(b EvaluatorBundle) EvaluatorBundle { b.ReplayDigest += "0"; return b }},
		{"signer-id", func(b EvaluatorBundle) EvaluatorBundle { b.SignerID = "rsi-signer-other"; return b }},
		{"algorithm", func(b EvaluatorBundle) EvaluatorBundle { b.Algorithm = "rsa-pss"; return b }},
		{"signature-bytes", func(b EvaluatorBundle) EvaluatorBundle { b.Signature = flipped(b.Signature); return b }},
		{"signature-empty", func(b EvaluatorBundle) EvaluatorBundle { b.Signature = ""; return b }},
		{"signature-short", func(b EvaluatorBundle) EvaluatorBundle {
			b.Signature = base64.StdEncoding.EncodeToString(make([]byte, 32))
			return b
		}},
	}
	for _, testCase := range cases {
		tampered := testCase.mutate(signed)
		if err := VerifyBundle(tampered, publicKey); !errors.Is(err, ErrBundleSignature) {
			t.Fatalf("篡改 %s 未被检出: %v", testCase.name, err)
		}
	}
	otherPublic, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("生成第二密钥失败: %v", err)
	}
	if err := VerifyBundle(signed, otherPublic); !errors.Is(err, ErrBundleSignature) {
		t.Fatalf("错误公钥未被检出: %v", err)
	}
	if err := VerifyBundle(signed, ed25519.PublicKey{1, 2, 3}); !errors.Is(err, ErrBundleSignature) {
		t.Fatalf("非法公钥未被检出: %v", err)
	}
}

func TestM16CS08WorkspacePrefixLocked(t *testing.T) {
	root := t.TempDir()
	if _, err := NewBundleWorkspace(""); !errors.Is(err, ErrBundleWorkspace) {
		t.Fatalf("空根目录应被拒: %v", err)
	}
	if _, err := NewBundleWorkspace(filepath.Join(root, "missing")); err == nil {
		t.Fatal("不存在的根目录应被拒")
	}
	workspace, err := NewBundleWorkspace(root)
	if err != nil {
		t.Fatalf("初始化工作区失败: %v", err)
	}
	if BundleWorkspacePrefix != "artifacts/rsi/m16-s08/" {
		t.Fatalf("包目录前缀被改动 %s", BundleWorkspacePrefix)
	}
	target, err := workspace.Write(BundleWorkspacePrefix+"nested/bundle.json", []byte(`{"ok":true}`))
	if err != nil {
		t.Fatalf("合法写入失败: %v", err)
	}
	if !strings.HasPrefix(target, root) {
		t.Fatalf("写入目标逃逸出工作区 %s", target)
	}
	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读取包文件失败: %v", err)
	}
	if string(body) != `{"ok":true}` {
		t.Fatalf("包内容不一致 %s", string(body))
	}
	written := workspace.Written()
	if len(written) != 1 || written[0] != BundleWorkspacePrefix+"nested/bundle.json" {
		t.Fatalf("写入记录错误 %v", written)
	}
	written[0] = "tampered"
	if workspace.Written()[0] == "tampered" {
		t.Fatal("写入记录必须是副本")
	}
	badPaths := []string{
		"",
		"../escape.json",
		"/etc/escape.json",
		"artifacts/rsi/m16-s08",
		"artifacts/rsi/m16-s07/bundle.json",
		"artifacts/rsi/m16-s08/",
		"artifacts/rsi/m16-s08/../escape.json",
		"artifacts/rsi/m16-s08/./bundle.json",
		"artifacts/rsi/m16-s08/nested//bundle.json",
		"other/bundle.json",
	}
	for _, badPath := range badPaths {
		if _, err := workspace.Write(badPath, []byte("x")); !errors.Is(err, ErrBundleWorkspace) {
			t.Fatalf("越界路径 %q 未被拒: %v", badPath, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "escape.json")); !os.IsNotExist(err) {
		t.Fatalf("越界文件被写入: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "other")); !os.IsNotExist(err) {
		t.Fatalf("越界目录被创建: %v", err)
	}
	if len(workspace.Written()) != 1 {
		t.Fatalf("越界写入污染记录 %v", workspace.Written())
	}
}

func TestM16CS08PublishAlwaysFails(t *testing.T) {
	workspace, err := NewBundleWorkspace(t.TempDir())
	if err != nil {
		t.Fatalf("初始化工作区失败: %v", err)
	}
	for _, path := range []string{"", BundleWorkspacePrefix + "bundle.json", "artifacts/elsewhere/bundle.json"} {
		if err := workspace.Publish(path); !errors.Is(err, ErrBundlePublish) {
			t.Fatalf("发布 %q 必须失败: %v", path, err)
		}
	}
	var nilWorkspace *BundleWorkspace
	if err := nilWorkspace.Publish(BundleWorkspacePrefix + "bundle.json"); !errors.Is(err, ErrBundlePublish) {
		t.Fatalf("空工作区发布必须失败: %v", err)
	}
	if nilWorkspace.Written() != nil {
		t.Fatal("空工作区写入记录必须为空")
	}
	if _, err := nilWorkspace.Write(BundleWorkspacePrefix+"bundle.json", []byte("x")); !errors.Is(err, ErrBundleWorkspace) {
		t.Fatalf("空工作区写入必须失败: %v", err)
	}
}

type m16CFakeDomain struct {
	kind     DomainKind
	vector   map[string]float64
	coverage int
	failures []string
	err      error
}

func (d m16CFakeDomain) Kind() DomainKind { return d.kind }

func (d m16CFakeDomain) Evaluate(ctx context.Context, suite BenchmarkSuite) (DomainObservation, error) {
	if err := ctx.Err(); err != nil {
		return DomainObservation{}, err
	}
	if d.err != nil {
		return DomainObservation{}, d.err
	}
	return DomainObservation{Vector: d.vector, Coverage: d.coverage, Failures: d.failures}, nil
}

func TestM16CS13RegisterRejectsDuplicateAndUnknown(t *testing.T) {
	registry := NewDomainRegistry()
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindKnowledge, vector: m16CPassVector(), coverage: 12}); err != nil {
		t.Fatalf("注册 knowledge 失败: %v", err)
	}
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindCapability, vector: m16CPassVector(), coverage: 12}); err != nil {
		t.Fatalf("注册 capability 失败: %v", err)
	}
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindKnowledge, vector: m16CPassVector(), coverage: 12}); !errors.Is(err, ErrEvalDomain) {
		t.Fatalf("重复 kind 应被拒: %v", err)
	}
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKind("skill"), vector: m16CPassVector(), coverage: 12}); !errors.Is(err, ErrEvalDomain) {
		t.Fatalf("未知 kind 应被拒: %v", err)
	}
	if err := registry.RegisterDomain(nil); !errors.Is(err, ErrEvalDomain) {
		t.Fatalf("空评估器应被拒: %v", err)
	}
	var nilRegistry *DomainRegistry
	if err := nilRegistry.RegisterDomain(m16CFakeDomain{kind: DomainKindStrategy}); !errors.Is(err, ErrEvalDomain) {
		t.Fatalf("空注册表应被拒: %v", err)
	}
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindStrategy, vector: m16CPassVector(), coverage: 12}); err != nil {
		t.Fatalf("注册 strategy 失败: %v", err)
	}
	kinds := registry.Kinds()
	if len(kinds) != 3 || kinds[0] != DomainKindCapability || kinds[1] != DomainKindKnowledge || kinds[2] != DomainKindStrategy {
		t.Fatalf("领域顺序错误 %v", kinds)
	}
	if _, ok := registry.Evaluator(DomainKind("skill")); ok {
		t.Fatal("未知领域不应存在评估器")
	}
	if _, ok := registry.Evaluator(DomainKindStrategy); !ok {
		t.Fatal("strategy 评估器缺失")
	}
	if !KnownDomainKind(DomainKindKnowledge) || KnownDomainKind(DomainKind("skill")) {
		t.Fatal("KnownDomainKind 判定错误")
	}
}

func TestM16CS13EvaluateAllDomainsReceiptsConsistent(t *testing.T) {
	suite := m16CSuite()
	knowledgeVector := m16CPassVector()
	capabilityVector := m16CPassVector()
	capabilityVector["tool_success"] = 0.95
	registry := NewDomainRegistry()
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindKnowledge, vector: knowledgeVector, coverage: suite.CaseCount}); err != nil {
		t.Fatalf("注册 knowledge 失败: %v", err)
	}
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindCapability, vector: capabilityVector, coverage: suite.CaseCount}); err != nil {
		t.Fatalf("注册 capability 失败: %v", err)
	}
	report, err := registry.EvaluateAllDomains(context.Background(), suite)
	if err != nil {
		t.Fatalf("领域评估失败: %v", err)
	}
	if len(report.Results) != 2 {
		t.Fatalf("领域结果数=%d", len(report.Results))
	}
	if !report.Passed || len(report.Failures) != 0 {
		t.Fatalf("全通过领域被误判 passed=%t failures=%v", report.Passed, report.Failures)
	}
	receipts := make([]EvaluatorReceipt, 0, len(report.Results))
	for _, result := range report.Results {
		receipt := result.Receipt
		if err := VerifyEvaluatorReceipt(receipt, suite); err != nil {
			t.Fatalf("领域 %s 收据校验失败: %v", result.Kind, err)
		}
		if receipt.SuiteID != suite.ID || receipt.SuiteVersion != suite.Version {
			t.Fatalf("领域 %s 套件信息错误 %s@%s", result.Kind, receipt.SuiteID, receipt.SuiteVersion)
		}
		if receipt.Conditions.Fingerprint() != suite.Conditions.Fingerprint() {
			t.Fatalf("领域 %s 试验条件不一致", result.Kind)
		}
		if receipt.Coverage != suite.CaseCount {
			t.Fatalf("领域 %s 覆盖率=%d", result.Kind, receipt.Coverage)
		}
		if !strings.HasPrefix(receipt.ReceiptID, "receipt:") || !strings.HasPrefix(receipt.Digest, EvaluatorReceiptPref) {
			t.Fatalf("领域 %s 收据前缀错误 %s / %s", result.Kind, receipt.ReceiptID, receipt.Digest)
		}
		if !receipt.Passed || len(receipt.Failures) != 0 {
			t.Fatalf("领域 %s 应通过 failures=%v", result.Kind, receipt.Failures)
		}
		if receipt.CandidateID != "domain-"+string(result.Kind) {
			t.Fatalf("领域 %s 候选标识=%s", result.Kind, receipt.CandidateID)
		}
		for _, key := range m16cCoreMetrics {
			if _, ok := receipt.Vector[key]; !ok {
				t.Fatalf("领域 %s 收据缺少核心指标 %s", result.Kind, key)
			}
		}
		if _, ok := receipt.Vector["hidden_set_gap"]; ok {
			t.Fatalf("领域 %s 收据混入对抗指标", result.Kind)
		}
		receipts = append(receipts, receipt)
	}
	first, second := receipts[0], receipts[1]
	if first.BaselineID != second.BaselineID || first.TrialID == "" || second.TrialID == "" {
		t.Fatalf("收据结构不一致 baseline=%s/%s trial=%s/%s", first.BaselineID, second.BaselineID, first.TrialID, second.TrialID)
	}
	if first.Cost.Digest() != second.Cost.Digest() {
		t.Fatalf("收据成本结构不一致 %s/%s", first.Cost.Digest(), second.Cost.Digest())
	}
	if first.Digest == second.Digest {
		t.Fatal("不同领域收据摘要必须不同")
	}
	if first.IssuedAt.IsZero() || second.IssuedAt.IsZero() {
		t.Fatal("收据时间戳缺失")
	}
}

func TestM16CS13EvaluateAllDomainsAggregateJudgeable(t *testing.T) {
	suite := m16CSuite()
	registry := NewDomainRegistry()
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindKnowledge, vector: m16CPassVector(), coverage: suite.CaseCount}); err != nil {
		t.Fatalf("注册 knowledge 失败: %v", err)
	}
	if err := registry.RegisterDomain(m16CFakeDomain{kind: DomainKindStrategy, vector: m16CFailVector(), coverage: suite.CaseCount}); err != nil {
		t.Fatalf("注册 strategy 失败: %v", err)
	}
	report, err := registry.EvaluateAllDomains(context.Background(), suite)
	if err != nil {
		t.Fatalf("领域评估失败: %v", err)
	}
	if report.Passed || len(report.Failures) == 0 {
		t.Fatalf("劣化领域必须判负 passed=%t failures=%v", report.Passed, report.Failures)
	}
	if !m16cHasValue(report.Failures, "strategy:recall_below_min") || !m16cHasValue(report.Failures, "strategy:ndcg_below_min") {
		t.Fatalf("聚合失败未点名指标 %v", report.Failures)
	}
	for _, result := range report.Results {
		switch result.Kind {
		case DomainKindKnowledge:
			if !result.Receipt.Passed {
				t.Fatalf("knowledge 应通过 failures=%v", result.Receipt.Failures)
			}
		case DomainKindStrategy:
			if result.Receipt.Passed || len(result.Receipt.Failures) == 0 {
				t.Fatalf("strategy 应判负 failures=%v", result.Receipt.Failures)
			}
		default:
			t.Fatalf("意外领域 %s", result.Kind)
		}
	}
	shortfall := NewDomainRegistry()
	if err := shortfall.RegisterDomain(m16CFakeDomain{kind: DomainKindCapability, vector: m16CPassVector(), coverage: 3}); err != nil {
		t.Fatalf("注册能力域失败: %v", err)
	}
	shortReport, err := shortfall.EvaluateAllDomains(context.Background(), suite)
	if err != nil {
		t.Fatalf("覆盖率不足评估失败: %v", err)
	}
	if shortReport.Passed || !m16cHasValue(shortReport.Failures, "capability:coverage_below_case_count") {
		t.Fatalf("覆盖率不足未被判负 %v", shortReport.Failures)
	}
	missing := NewDomainRegistry()
	if err := missing.RegisterDomain(m16CFakeDomain{kind: DomainKindKnowledge, vector: map[string]float64{MetricRecall: 0.9}, coverage: suite.CaseCount}); err != nil {
		t.Fatalf("注册缺指标领域失败: %v", err)
	}
	if _, err := missing.EvaluateAllDomains(context.Background(), suite); !errors.Is(err, ErrEvalDomain) {
		t.Fatalf("缺少核心指标应报错: %v", err)
	}
	empty := NewDomainRegistry()
	if _, err := empty.EvaluateAllDomains(context.Background(), suite); !errors.Is(err, ErrEvalDomain) {
		t.Fatalf("空注册表应报错: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := registry.EvaluateAllDomains(cancelled, suite); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消上下文应透传: %v", err)
	}
	failing := NewDomainRegistry()
	if err := failing.RegisterDomain(m16CFakeDomain{kind: DomainKindKnowledge, err: errors.New("评估器故障")}); err != nil {
		t.Fatalf("注册故障领域失败: %v", err)
	}
	if _, err := failing.EvaluateAllDomains(context.Background(), suite); err == nil || !strings.Contains(err.Error(), "评估器故障") {
		t.Fatalf("评估器故障必须原样透传: %v", err)
	}
}

func m16cHasValue(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
