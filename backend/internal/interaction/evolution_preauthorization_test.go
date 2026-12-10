package interaction

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func preAuthorizationFixture(t *testing.T) PreAuthorization {
	t.Helper()
	activatedAt := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	p, err := NewPreAuthorization("preauth-1", "space-a", "strategy", "core.strategy", "strategy", "user:3730540154", "user", []string{"strategy.tune"}, 100, activatedAt, activatedAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("构造预授权: %v", err)
	}
	return p
}

func TestNewPreAuthorizationGrantorTypes(t *testing.T) {
	activatedAt := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	expiresAt := activatedAt.Add(time.Hour)
	for _, grantor := range []string{"candidate", "", "robot", "Candidate"} {
		if _, err := NewPreAuthorization("id", "space-a", "strategy", "core.strategy", "strategy", "someone", grantor, nil, 10, activatedAt, expiresAt); !errors.Is(err, ErrPreAuthorizationGrant) {
			t.Fatalf("授予主体 %q 应被拒绝: %v", grantor, err)
		}
	}
	for _, grantor := range []string{"user", "operator", "system"} {
		if _, err := NewPreAuthorization("id", "space-a", "strategy", "core.strategy", "strategy", "someone", grantor, nil, 10, activatedAt, expiresAt); err != nil {
			t.Fatalf("授予主体 %q 应被接受: %v", grantor, err)
		}
	}
}

func TestNewPreAuthorizationRequiresBudgetAndExpiry(t *testing.T) {
	activatedAt := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		budget  int
		expires time.Time
	}{
		{"零预算", 0, activatedAt.Add(time.Hour)},
		{"负预算", -1, activatedAt.Add(time.Hour)},
		{"零期限", 10, time.Time{}},
		{"期限早于激活", 10, activatedAt},
	}
	for _, item := range cases {
		_, err := NewPreAuthorization("id", "space-a", "strategy", "core.strategy", "strategy", "user:1", "user", nil, item.budget, activatedAt, item.expires)
		if !errors.Is(err, ErrPreAuthorizationDomain) {
			t.Fatalf("%s 应报域错误: %v", item.name, err)
		}
	}
	if _, err := NewPreAuthorization("id", "space-a", "strategy", "core.strategy", "strategy", "user:1", "user", []string{"strategy.tune", "strategy.tune"}, 10, activatedAt, activatedAt.Add(time.Hour)); !errors.Is(err, ErrPreAuthorizationDomain) {
		t.Fatalf("重复权限应报域错误: %v", err)
	}
}

func TestPreAuthorizationDigestTamperDetected(t *testing.T) {
	base := preAuthorizationFixture(t)
	if err := base.Valid(); err != nil {
		t.Fatalf("合法预授权: %v", err)
	}
	tampered := base
	tampered.Target = "core.other"
	if err := tampered.Valid(); !errors.Is(err, ErrPreAuthorizationGrant) || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("内容篡改应被摘要拒绝: %v", err)
	}
	missing := base
	missing.Digest = ""
	if err := missing.Valid(); !errors.Is(err, ErrPreAuthorizationDomain) {
		t.Fatalf("缺摘要应报域错误: %v", err)
	}
	candidateGrant := base
	candidateGrant.GrantedByType = "candidate"
	candidateGrant.Digest = preAuthorizationDigest(candidateGrant)
	if err := candidateGrant.Valid(); !errors.Is(err, ErrPreAuthorizationGrant) {
		t.Fatalf("候选授予主体应始终无效: %v", err)
	}
}

func TestPreAuthorizationAllowsHitAndWildcards(t *testing.T) {
	base := preAuthorizationFixture(t)
	now := base.ActivatedAt.Add(time.Minute)
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 1, now); err != nil {
		t.Fatalf("范围内请求应命中: %v", err)
	}
	wildcard := base
	wildcard.Target = PreAuthorizationWildcard
	wildcard.Scope = PreAuthorizationWildcard
	wildcard.Digest = preAuthorizationDigest(wildcard)
	if err := wildcard.Allows("strategy", "any.target", "any-scope", nil, 100, now); err != nil {
		t.Fatalf("通配预授权应命中任意 target/scope: %v", err)
	}
	if err := wildcard.Allows("strategy", "any.target", "any-scope", nil, 101, now); !errors.Is(err, ErrPreAuthorizationBudget) {
		t.Fatalf("通配仍应受预算约束: %v", err)
	}
}

func TestPreAuthorizationAllowsExpiry(t *testing.T) {
	base := preAuthorizationFixture(t)
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 1, base.ExpiresAt); !errors.Is(err, ErrPreAuthorizationExpired) {
		t.Fatalf("到期时刻应拒绝: %v", err)
	}
	late := base.ExpiresAt.Add(time.Second)
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 1, late); !errors.Is(err, ErrPreAuthorizationExpired) {
		t.Fatalf("过期后应拒绝: %v", err)
	}
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 1, base.ActivatedAt.Add(time.Hour)); err != nil {
		t.Fatalf("期限内应放行: %v", err)
	}
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 1, time.Time{}); !errors.Is(err, ErrPreAuthorizationDomain) {
		t.Fatalf("零时间应报域错误: %v", err)
	}
}

func TestPreAuthorizationAllowsRevoked(t *testing.T) {
	base := preAuthorizationFixture(t)
	revoked := base.RevokedCopy("用户撤销", base.ActivatedAt.Add(time.Minute))
	if revoked.Digest != base.Digest {
		t.Fatal("撤销不得改变授权内容摘要")
	}
	if err := revoked.Valid(); err != nil {
		t.Fatalf("撤销副本内容仍应有效: %v", err)
	}
	err := revoked.Allows("strategy", "core.strategy", "strategy", nil, 1, base.ActivatedAt.Add(time.Minute))
	if !errors.Is(err, ErrPreAuthorizationRevoked) || !strings.Contains(err.Error(), "用户撤销") {
		t.Fatalf("撤销后应拒绝并保留原因: %v", err)
	}
	early := base.ActivatedAt.Add(30 * time.Second)
	if err := revoked.Allows("strategy", "core.strategy", "strategy", nil, 1, early); !errors.Is(err, ErrPreAuthorizationRevoked) {
		t.Fatalf("撤销优先于其他判定: %v", err)
	}
	zeroed := base.RevokedCopy("零时间", time.Time{})
	if !zeroed.RevokedAt.IsZero() {
		t.Fatal("撤销副本不得隐式读取系统时钟")
	}
}

func TestPreAuthorizationAllowsTargetKindAndScopeMismatch(t *testing.T) {
	base := preAuthorizationFixture(t)
	now := base.ActivatedAt.Add(time.Minute)
	if err := base.Allows("skill", "core.strategy", "strategy", nil, 1, now); !errors.Is(err, ErrPreAuthorizationTarget) {
		t.Fatalf("目标类别不匹配应拒绝: %v", err)
	}
	if err := base.Allows("strategy", "core.other", "strategy", nil, 1, now); !errors.Is(err, ErrPreAuthorizationTarget) {
		t.Fatalf("target 不匹配应拒绝: %v", err)
	}
	if err := base.Allows("strategy", "core.strategy", "device", nil, 1, now); !errors.Is(err, ErrPreAuthorizationScope) {
		t.Fatalf("scope 不匹配应拒绝: %v", err)
	}
}

func TestPreAuthorizationAllowsPermissionSubset(t *testing.T) {
	base := preAuthorizationFixture(t)
	now := base.ActivatedAt.Add(time.Minute)
	if err := base.Allows("strategy", "core.strategy", "strategy", []string{"strategy.tune"}, 1, now); err != nil {
		t.Fatalf("已授权权限应放行: %v", err)
	}
	if err := base.Allows("strategy", "core.strategy", "strategy", []string{"model.write"}, 1, now); !errors.Is(err, ErrPreAuthorizationPermission) {
		t.Fatalf("未授权权限应拒绝: %v", err)
	}
	wildcard := base
	wildcard.Permissions = []string{PreAuthorizationWildcard}
	wildcard.Digest = preAuthorizationDigest(wildcard)
	if err := wildcard.Allows("strategy", "core.strategy", "strategy", []string{"model.write"}, 1, now); err != nil {
		t.Fatalf("通配权限应放行: %v", err)
	}
}

func TestPreAuthorizationAllowsBudgetExceeded(t *testing.T) {
	base := preAuthorizationFixture(t)
	now := base.ActivatedAt.Add(time.Minute)
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 100, now); err != nil {
		t.Fatalf("等于上限应放行: %v", err)
	}
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 101, now); !errors.Is(err, ErrPreAuthorizationBudget) {
		t.Fatalf("超出上限应拒绝: %v", err)
	}
	if err := base.Allows("strategy", "core.strategy", "strategy", nil, 0, now); err != nil {
		t.Fatalf("零成本按 1 计应放行: %v", err)
	}
}

func TestPreAuthorizationCandidateGrantInvalidOnUse(t *testing.T) {
	base := preAuthorizationFixture(t)
	forged := base
	forged.GrantedByType = "candidate"
	forged.Digest = preAuthorizationDigest(forged)
	err := forged.Allows("strategy", "core.strategy", "strategy", nil, 1, base.ActivatedAt.Add(time.Minute))
	if !errors.Is(err, ErrPreAuthorizationGrant) {
		t.Fatalf("候选签发的预授权即使摘要自洽也不得使用: %v", err)
	}
}
