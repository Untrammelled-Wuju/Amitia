//go:build rsi_bench

package evaluation

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	ErrBundleSignature = errors.New("评估器包签名非法")
	ErrBundleWorkspace = errors.New("评估器包工作区越界")
	ErrBundlePublish   = errors.New("评估器包禁止发布")
)

const (
	BundleAlgorithmEd25519 = "ed25519"
	BundleWorkspacePrefix  = "artifacts/rsi/m16-s08/"
	BundleDigestPrefix     = "bundle:"
)

type EvaluatorBundle struct {
	SuiteDigest    string
	ReceiptsDigest string
	ReplayDigest   string
	SignerID       string
	Signature      string
	Algorithm      string
}

func (b EvaluatorBundle) Digest() (string, error) {
	message, err := b.m16cMessage()
	if err != nil {
		return "", err
	}
	return evaluationDigest(BundleDigestPrefix+"content:", message), nil
}

func (b EvaluatorBundle) m16cMessage() (string, error) {
	for _, field := range []struct {
		name  string
		value string
	}{
		{"suiteDigest", b.SuiteDigest},
		{"receiptsDigest", b.ReceiptsDigest},
		{"replayDigest", b.ReplayDigest},
		{"signerId", b.SignerID},
	} {
		if strings.TrimSpace(field.value) == "" {
			return "", fmt.Errorf("%w: %s 为空", ErrBundleSignature, field.name)
		}
	}
	return strings.Join([]string{BundleAlgorithmEd25519, b.SignerID, b.SuiteDigest, b.ReceiptsDigest, b.ReplayDigest}, "\x1f"), nil
}

func Replay(suite BenchmarkSuite, port SearchPort, seed int64) (string, error) {
	if err := suite.Validate(); err != nil {
		return "", fmt.Errorf("复现套件非法: %w", err)
	}
	if port == nil {
		return "", fmt.Errorf("复现缺少检索端口")
	}
	ctx := context.Background()
	digests := make([]string, 0, suite.CaseCount)
	for index := 0; index < suite.CaseCount; index++ {
		query := fmt.Sprintf("%s#seed-%d#case-%03d", suite.Conditions.CaseSetDigest, seed, index+1)
		outcome, err := port(ctx, "rsi-replay", query, suite.Conditions.K)
		if err != nil {
			return "", fmt.Errorf("复现第 %d 例失败: %w", index+1, err)
		}
		digests = append(digests, m16cOutcomeDigest(index, outcome))
	}
	return evaluationDigest(BundleDigestPrefix+"replay:", strconv.FormatInt(seed, 10), suite.Conditions.Fingerprint(), strings.Join(digests, ",")), nil
}

func DigestReceipts(receipts []EvaluatorReceipt) (string, error) {
	if len(receipts) == 0 {
		return "", fmt.Errorf("%w: 收据集合为空", ErrEvalReceipt)
	}
	digests := make([]string, 0, len(receipts))
	for _, receipt := range receipts {
		if strings.TrimSpace(receipt.Digest) == "" {
			return "", fmt.Errorf("%w: 收据缺少摘要", ErrEvalReceipt)
		}
		digests = append(digests, receipt.Digest)
	}
	sortStrings(digests)
	return evaluationDigest(BundleDigestPrefix+"receipts:", digests...), nil
}

func SignBundle(bundle EvaluatorBundle, signerID string, privateKey ed25519.PrivateKey) (EvaluatorBundle, error) {
	signerID = strings.TrimSpace(signerID)
	if signerID == "" {
		return EvaluatorBundle{}, fmt.Errorf("%w: signerId 为空", ErrBundleSignature)
	}
	if len(privateKey) != ed25519.PrivateKeySize {
		return EvaluatorBundle{}, fmt.Errorf("%w: 私钥长度 %d 非法", ErrBundleSignature, len(privateKey))
	}
	bundle.SignerID = signerID
	bundle.Algorithm = BundleAlgorithmEd25519
	bundle.Signature = ""
	message, err := bundle.m16cMessage()
	if err != nil {
		return EvaluatorBundle{}, err
	}
	bundle.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, []byte(message)))
	return bundle, nil
}

func VerifyBundle(bundle EvaluatorBundle, publicKey ed25519.PublicKey) error {
	if bundle.Algorithm != BundleAlgorithmEd25519 {
		return fmt.Errorf("%w: 算法 %s 不受支持", ErrBundleSignature, bundle.Algorithm)
	}
	if len(publicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: 公钥长度 %d 非法", ErrBundleSignature, len(publicKey))
	}
	message, err := bundle.m16cMessage()
	if err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(bundle.Signature))
	if err != nil {
		return fmt.Errorf("%w: 签名解码失败", ErrBundleSignature)
	}
	if len(signature) != ed25519.SignatureSize {
		return fmt.Errorf("%w: 签名长度 %d 非法", ErrBundleSignature, len(signature))
	}
	if !ed25519.Verify(publicKey, []byte(message), signature) {
		return fmt.Errorf("%w: 签名验证失败 signer=%s", ErrBundleSignature, bundle.SignerID)
	}
	return nil
}

type BundleWorkspace struct {
	root    string
	written []string
}

func NewBundleWorkspace(root string) (*BundleWorkspace, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, fmt.Errorf("%w: 工作区根目录为空", ErrBundleWorkspace)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("解析工作区根目录失败: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("读取工作区根目录失败: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: 工作区根目录不是目录", ErrBundleWorkspace)
	}
	return &BundleWorkspace{root: abs}, nil
}

func (w *BundleWorkspace) Write(relPath string, body []byte) (string, error) {
	if w == nil || strings.TrimSpace(w.root) == "" {
		return "", fmt.Errorf("%w: 工作区未初始化", ErrBundleWorkspace)
	}
	target, err := w.m16cResolve(relPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", fmt.Errorf("创建评估器包目录失败: %w", err)
	}
	if err := os.WriteFile(target, body, 0o644); err != nil {
		return "", fmt.Errorf("写入评估器包文件失败: %w", err)
	}
	rel, err := filepath.Rel(w.root, target)
	if err != nil {
		return "", fmt.Errorf("解析评估器包相对路径失败: %w", err)
	}
	w.written = append(w.written, filepath.ToSlash(rel))
	return target, nil
}

func (w *BundleWorkspace) Publish(relPath string) error {
	return fmt.Errorf("%w: 只允许落盘 %s，禁止发布 %s", ErrBundlePublish, BundleWorkspacePrefix, strings.TrimSpace(relPath))
}

func (w *BundleWorkspace) Written() []string {
	if w == nil {
		return nil
	}
	return append([]string(nil), w.written...)
}

func (w *BundleWorkspace) m16cResolve(relPath string) (string, error) {
	cleaned := filepath.ToSlash(strings.TrimSpace(relPath))
	if cleaned == "" {
		return "", fmt.Errorf("%w: 路径为空", ErrBundleWorkspace)
	}
	if filepath.IsAbs(relPath) || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: 禁止绝对路径 %s", ErrBundleWorkspace, cleaned)
	}
	if !strings.HasPrefix(cleaned, BundleWorkspacePrefix) {
		return "", fmt.Errorf("%w: 路径必须以 %s 开头，得到 %s", ErrBundleWorkspace, BundleWorkspacePrefix, cleaned)
	}
	rest := strings.TrimPrefix(cleaned, BundleWorkspacePrefix)
	if rest == "" {
		return "", fmt.Errorf("%w: 缺少包文件名", ErrBundleWorkspace)
	}
	for _, segment := range strings.Split(rest, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("%w: 非法路径段 %s", ErrBundleWorkspace, cleaned)
		}
	}
	base := filepath.Join(w.root, filepath.FromSlash(BundleWorkspacePrefix))
	target := filepath.Join(w.root, filepath.FromSlash(cleaned))
	relative, err := filepath.Rel(base, target)
	if err != nil {
		return "", fmt.Errorf("解析评估器包目标路径失败: %w", err)
	}
	if relative == "." || strings.HasPrefix(relative, "..") {
		return "", fmt.Errorf("%w: 目标逃逸出包目录 %s", ErrBundleWorkspace, cleaned)
	}
	return target, nil
}

func m16cOutcomeDigest(index int, outcome CaseOutcome) string {
	return evaluationDigest("case:", strconv.Itoa(index), outcome.CaseID, strings.Join(outcome.Ranked, ","), strings.Join(outcome.EvidenceIDs, ","), outcome.AnswerState, strconv.FormatFloat(outcome.LatencyMs, 'f', -1, 64), strconv.FormatBool(outcome.Errored))
}
