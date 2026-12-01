//go:build rsi_trust

package trust

import (
	"context"
	"strings"
	"testing"
	"time"
)

func rsiTrustRevokedService(t *testing.T, entry RevocationEntry) *TrustService {
	t.Helper()
	service := NewTrustService(TrustServiceConfig{})
	if err := service.RevocationList().Add(entry); err != nil {
		t.Fatalf("撤销登记失败：%v", err)
	}
	return service
}

func TestRSIPackageTrustRevokedPackageDenied(t *testing.T) {
	reason := "构建机被植入后门，官方撤销该包"
	service := rsiTrustRevokedService(t, RevocationEntry{
		EntryID:     "revoke-package-001",
		PackageHash: "sha256:deadbeef",
		Source:      RevocationSourceOfficial,
		Severity:    RevocationSeverityCritical,
		Reason:      reason,
		RevokedAt:   time.Now().UTC(),
	})

	entry := service.RevocationList().CheckPackage("sha256:deadbeef")
	if entry == nil {
		t.Fatalf("已撤销包必须能被撤销链命中")
	}
	if entry.Reason != reason {
		t.Fatalf("撤销原因原文必须保留 %q，实际 %q", reason, entry.Reason)
	}

	response := service.VerifyAndEvaluate(context.Background(), VerifyRequest{
		Document:          SignatureDocument{PublisherID: OfficialPublisherID, KeyID: "sha256:revoked-key"},
		ActualPackageHash: "sha256:deadbeef",
	}, PolicyInput{ExtensionID: "com.example/revoked", Version: "1.0.0"})
	if response.Trust.Action != LifecycleActionDeny {
		t.Fatalf("已撤销包必须被判为 %s，实际 %s", LifecycleActionDeny, response.Trust.Action)
	}
	if !strings.Contains(response.Trust.Reason, "package revoked") {
		t.Fatalf("拒绝原因必须保留撤销链前缀，实际 %q", response.Trust.Reason)
	}
	if !strings.Contains(response.Trust.Reason, reason) {
		t.Fatalf("拒绝原因必须原样透传撤销原因 %q，实际 %q", reason, response.Trust.Reason)
	}
}

func TestRSIPackageTrustRevokedKeyDenied(t *testing.T) {
	reason := "发布密钥泄露，所有由其签名的包停止信任"
	service := rsiTrustRevokedService(t, RevocationEntry{
		EntryID:     "revoke-key-001",
		PublisherID: "com.example",
		KeyID:       "sha256:leaked-key",
		Source:      RevocationSourceCompromised,
		Severity:    RevocationSeverityHigh,
		Reason:      reason,
		RevokedAt:   time.Now().UTC(),
	})

	entry := service.RevocationList().CheckKey("com.example", "sha256:leaked-key")
	if entry == nil {
		t.Fatalf("已撤销密钥必须能被撤销链命中")
	}
	if entry.Reason != reason {
		t.Fatalf("撤销原因原文必须保留 %q，实际 %q", reason, entry.Reason)
	}

	response := service.VerifyAndEvaluate(context.Background(), VerifyRequest{
		Document:          SignatureDocument{PublisherID: "com.example", KeyID: "sha256:leaked-key"},
		ActualPackageHash: "sha256:0123456789abcdef",
	}, PolicyInput{ExtensionID: "com.example/leaked", Version: "2.0.0"})
	if response.Trust.Action != LifecycleActionDeny {
		t.Fatalf("已撤销密钥签名的包必须被判为 %s，实际 %s", LifecycleActionDeny, response.Trust.Action)
	}
	if !strings.Contains(response.Trust.Reason, "key revoked") {
		t.Fatalf("拒绝原因必须保留密钥撤销前缀，实际 %q", response.Trust.Reason)
	}
	if !strings.Contains(response.Trust.Reason, reason) {
		t.Fatalf("拒绝原因必须原样透传撤销原因 %q，实际 %q", reason, response.Trust.Reason)
	}
}

func TestRSIPackageTrustRevocationIsScoped(t *testing.T) {
	reason := "仅撤销 sha256:deadbeef"
	service := rsiTrustRevokedService(t, RevocationEntry{
		EntryID:     "revoke-package-002",
		PackageHash: "sha256:deadbeef",
		Source:      RevocationSourceOfficial,
		Severity:    RevocationSeverityHigh,
		Reason:      reason,
		RevokedAt:   time.Now().UTC(),
	})
	if entry := service.RevocationList().CheckPackage("sha256:cafebabe"); entry != nil {
		t.Fatalf("未撤销包不得被撤销链命中，实际 %+v", entry)
	}
	response := service.VerifyAndEvaluate(context.Background(), VerifyRequest{
		Document:          SignatureDocument{PublisherID: "com.example", KeyID: "sha256:active-key"},
		ActualPackageHash: "sha256:cafebabe",
	}, PolicyInput{ExtensionID: "com.example/active", Version: "1.0.0"})
	if strings.Contains(response.Trust.Reason, "package revoked") || strings.Contains(response.Trust.Reason, reason) {
		t.Fatalf("其他包的撤销记录不得外溢到本包，实际 %q", response.Trust.Reason)
	}
	if !strings.Contains(response.Trust.Reason, "signature") {
		t.Fatalf("本包的拒绝原因必须来自签名校验而不是撤销链，实际 %q", response.Trust.Reason)
	}
}
