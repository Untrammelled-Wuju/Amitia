//go:build rsi_trust

package package_security

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rsiPackageEntries() []ArchiveEntryInfo {
	return []ArchiveEntryInfo{
		{Path: "manifest.json", NormalizedPath: "manifest.json", Kind: EntryKindFile},
		{Path: "dist/main.js", NormalizedPath: "dist/main.js", Kind: EntryKindFile},
	}
}

func rsiPackageContents() map[string][]byte {
	return map[string][]byte{
		"manifest.json": []byte(`{"id":"com.example/rsi-package","version":"1.0.0"}`),
		"dist/main.js":  []byte("console.log('rsi-package')"),
	}
}

func rsiPackageReader(contents map[string][]byte) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		content, ok := contents[path]
		if !ok {
			return nil, errors.New("package_security: 测试包缺失条目 " + path)
		}
		return content, nil
	}
}

func rsiPackageManifest(integrity *ManifestIntegrity) json.RawMessage {
	document := map[string]any{
		"id":        "com.example/rsi-package",
		"version":   "1.0.0",
		"integrity": integrity,
	}
	raw, err := json.Marshal(document)
	if err != nil {
		panic(err)
	}
	return raw
}

func TestRSIPackageTrustRejectsBadSignature(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("生成测试密钥失败：%v", err)
	}
	verifier := NewSignatureVerifier()
	verifier.AddTrustedKey("sha256:rsi-key", publicKey)

	forged := PackageSignature{
		Algorithm:   "ed25519",
		PublisherID: "com.example",
		Signature:   ed25519.Sign(privateKey, []byte("com.example:forged:forged")),
	}
	result := verifier.Verify(context.Background(), SignatureVerificationInput{
		Signature: forged,
		PublicKey: publicKey,
	})
	if result.Status != SignatureInvalid {
		t.Fatalf("伪造签名必须被判为 %s，实际 %s", SignatureInvalid, result.Status)
	}
	if string(result.Status) != "invalid" {
		t.Fatalf("签名结论原文必须保留 invalid，实际 %q", string(result.Status))
	}

	message := "com.example:" + forged.ContentTreeHash + ":" + forged.ManifestHash
	valid := PackageSignature{
		Algorithm:   "ed25519",
		PublisherID: "com.example",
		Signature:   ed25519.Sign(privateKey, []byte(message)),
	}
	validResult := verifier.Verify(context.Background(), SignatureVerificationInput{Signature: valid, PublicKey: publicKey})
	if validResult.Status != SignatureValid {
		t.Fatalf("同一密钥下正签必须通过，实际 %s", validResult.Status)
	}

	mismatched := valid
	mismatched.ContentTreeHash = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	mismatchResult := verifier.Verify(context.Background(), SignatureVerificationInput{
		Signature:             mismatched,
		PublicKey:             publicKey,
		ActualContentTreeHash: "sha256:2222222222222222222222222222222222222222222222222222222222222222",
	})
	if mismatchResult.Status != SignatureContentMismatch {
		t.Fatalf("声明哈希与实际哈希不一致必须被判为 %s，实际 %s", SignatureContentMismatch, mismatchResult.Status)
	}
	if string(mismatchResult.Status) != "content_mismatch" {
		t.Fatalf("哈希结论原文必须保留 content_mismatch，实际 %q", string(mismatchResult.Status))
	}
}

func TestRSIPackageTrustRejectsBadHash(t *testing.T) {
	verifier := NewManifestBindingVerifier()
	entries := rsiPackageEntries()
	contents := rsiPackageContents()
	integrity, err := verifier.BuildIntegrity(entries, rsiPackageReader(contents))
	if err != nil {
		t.Fatalf("构造最小包完整性失败：%v", err)
	}
	baseline, err := verifier.Verify(context.Background(), rsiPackageManifest(integrity), entries, rsiPackageReader(contents))
	if err != nil {
		t.Fatalf("完整包校验不应报错：%v", err)
	}
	if !baseline.Passed {
		t.Fatalf("完整包必须通过校验，实际 %+v", baseline)
	}

	tamperedContents := rsiPackageContents()
	tamperedContents["dist/main.js"] = []byte("console.log('rsi-package-tampered')")
	tampered, err := verifier.Verify(context.Background(), rsiPackageManifest(integrity), entries, rsiPackageReader(tamperedContents))
	if err != nil {
		t.Fatalf("内容篡改校验不应报错：%v", err)
	}
	if tampered.Passed {
		t.Fatalf("内容篡改必须判为不通过")
	}
	if tampered.ContentTreeHash == "" || tampered.ContentTreeHash == integrity.ContentTreeHash {
		t.Fatalf("必须保留实际计算出的内容树哈希，实际 %q", tampered.ContentTreeHash)
	}
	if len(tampered.MismatchedFiles) != 0 {
		t.Fatalf("内容树哈希不一致会先短路，逐文件清单不应被填，实际 %+v", tampered.MismatchedFiles)
	}

	fileMismatch := ManifestIntegrity{Algorithm: "sha256", ContentTreeHash: integrity.ContentTreeHash, Files: map[string]string{}}
	for path, hash := range integrity.Files {
		fileMismatch.Files[path] = hash
	}
	fileMismatch.Files["dist/main.js"] = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	perFile, err := verifier.Verify(context.Background(), rsiPackageManifest(&fileMismatch), entries, rsiPackageReader(contents))
	if err != nil {
		t.Fatalf("逐文件哈希校验不应报错：%v", err)
	}
	if perFile.Passed {
		t.Fatalf("清单内逐文件哈希不一致必须判为不通过")
	}
	if len(perFile.MismatchedFiles) != 1 || perFile.MismatchedFiles[0] != "dist/main.js" {
		t.Fatalf("哈希不一致必须保留原始条目路径 dist/main.js，实际 %+v", perFile.MismatchedFiles)
	}

	forgedIntegrity := *integrity
	forgedIntegrity.ContentTreeHash = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	forged, err := verifier.Verify(context.Background(), rsiPackageManifest(&forgedIntegrity), entries, rsiPackageReader(contents))
	if err != nil {
		t.Fatalf("伪造内容树哈希校验不应报错：%v", err)
	}
	if forged.Passed {
		t.Fatalf("伪造内容树哈希必须判为不通过")
	}

	extraEntries := append(rsiPackageEntries(), ArchiveEntryInfo{Path: "dist/extra.js", NormalizedPath: "dist/extra.js", Kind: EntryKindFile})
	extraContents := rsiPackageContents()
	extraContents["dist/extra.js"] = []byte("console.log('extra')")
	filesOnly := ManifestIntegrity{Algorithm: "sha256", Files: fileMismatch.Files}
	missing, err := verifier.Verify(context.Background(), rsiPackageManifest(&filesOnly), extraEntries, rsiPackageReader(extraContents))
	if err != nil {
		t.Fatalf("缺条目校验不应报错：%v", err)
	}
	if missing.Passed {
		t.Fatalf("清单未声明的条目必须判为不通过")
	}
	if len(missing.ExtraFiles) != 1 || missing.ExtraFiles[0] != "dist/extra.js" {
		t.Fatalf("必须保留未声明条目的原始路径，实际 %+v", missing.ExtraFiles)
	}
}

func TestRSIPackageTrustRejectsPathTraversal(t *testing.T) {
	resolver := NewSafePathResolver(512, 32)
	cases := []struct {
		input string
		want  error
	}{
		{input: "../evil.sh", want: ErrPathTraversal},
		{input: "dist/../../etc/passwd", want: ErrPathTraversal},
		{input: "/etc/passwd", want: ErrAbsolutePath},
		{input: `C:/windows/system32`, want: ErrAbsolutePath},
		{input: "dir/con.txt", want: ErrWindowsReservedName},
	}
	for _, testCase := range cases {
		normalized, err := resolver.NormalizeArchivePath(testCase.input)
		if err == nil {
			t.Fatalf("路径穿越用例 %q 必须被拒绝，实际放行为 %q", testCase.input, normalized)
		}
		if !errors.Is(err, testCase.want) {
			t.Fatalf("路径穿越用例 %q 的错误链必须保留 %v，实际 %v", testCase.input, testCase.want, err)
		}
		if err.Error() != testCase.want.Error() {
			t.Fatalf("路径穿越用例 %q 的错误原文必须原样保留 %q，实际 %q", testCase.input, testCase.want.Error(), err.Error())
		}
	}

	if _, err := resolver.ResolveWithinRoot("/opt/amitia/plugins", NormalizedPath("dist/../../etc")); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("越出根目录的落盘路径必须被判为 %v，实际 %v", ErrPathTraversal, err)
	}
	resolved, err := resolver.ResolveWithinRoot("/opt/amitia/plugins", NormalizedPath("dist/main.js"))
	if err != nil {
		t.Fatalf("根目录内路径必须放行，实际 %v", err)
	}
	if !strings.HasSuffix(resolved, "/dist/main.js") {
		t.Fatalf("根目录内路径必须保留原始相对结构，实际 %q", resolved)
	}
}

func TestRSIPackageTrustMinimalPackageInTempDir(t *testing.T) {
	root := t.TempDir()
	contents := rsiPackageContents()
	for relative, content := range contents {
		target := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatalf("创建最小包目录失败：%v", err)
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			t.Fatalf("写入最小包文件失败：%v", err)
		}
	}

	resolver := NewSafePathResolver(512, 32)
	entries := make([]ArchiveEntryInfo, 0, len(contents))
	reader := func(path string) ([]byte, error) {
		normalized, err := resolver.NormalizeArchivePath(path)
		if err != nil {
			return nil, err
		}
		absolute, err := resolver.ResolveWithinRoot(root, normalized)
		if err != nil {
			return nil, err
		}
		return os.ReadFile(absolute)
	}
	for relative := range contents {
		normalized, err := resolver.NormalizeArchivePath(relative)
		if err != nil {
			t.Fatalf("最小包条目 %q 必须通过路径栅栏，实际 %v", relative, err)
		}
		entries = append(entries, ArchiveEntryInfo{Path: relative, NormalizedPath: string(normalized), Kind: EntryKindFile})
	}

	verifier := NewManifestBindingVerifier()
	integrity, err := verifier.BuildIntegrity(entries, reader)
	if err != nil {
		t.Fatalf("临时目录最小包不得触发完整性错误：%v", err)
	}
	result, err := verifier.Verify(context.Background(), rsiPackageManifest(integrity), entries, reader)
	if err != nil {
		t.Fatalf("临时目录最小包校验不得报错：%v", err)
	}
	if !result.Passed {
		t.Fatalf("临时目录最小包必须通过校验，实际 %+v", result)
	}
	if result.ContentTreeHash != integrity.ContentTreeHash {
		t.Fatalf("内容树哈希必须与落盘结果一致，期望 %q 实际 %q", integrity.ContentTreeHash, result.ContentTreeHash)
	}
}
