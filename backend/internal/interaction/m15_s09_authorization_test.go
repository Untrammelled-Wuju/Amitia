//go:build rsi_evolve

package interaction

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func evolutionAuthzFixture() EvolutionAuthorization {
	activatedAt := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return EvolutionAuthorization{
		Source:         "operator:ops-bot",
		SourceRevision: "rev-1",
		ActivatedBy:    "user:3730540154",
		ActivatedAt:    activatedAt,
		ExpiresAt:      activatedAt.Add(72 * time.Hour),
	}
}

func TestM15AS09FreezeRequiresVersion(t *testing.T) {
	base := evolutionAuthzFixture()
	cases := []struct {
		name   string
		mutate func(EvolutionAuthorization) EvolutionAuthorization
	}{
		{"空版本", func(authz EvolutionAuthorization) EvolutionAuthorization { authz.SourceRevision = "  "; return authz }},
		{"空来源", func(authz EvolutionAuthorization) EvolutionAuthorization { authz.Source = ""; return authz }},
		{"空授权人", func(authz EvolutionAuthorization) EvolutionAuthorization { authz.ActivatedBy = ""; return authz }},
		{"零激活时间", func(authz EvolutionAuthorization) EvolutionAuthorization {
			authz.ActivatedAt = time.Time{}
			return authz
		}},
		{"过期早于激活", func(authz EvolutionAuthorization) EvolutionAuthorization {
			authz.ExpiresAt = authz.ActivatedAt
			return authz
		}},
	}
	for _, item := range cases {
		if _, err := Freeze(item.mutate(base)); !errors.Is(err, ErrEvolutionDomain) {
			t.Fatalf("%s 应报域错误: %v", item.name, err)
		}
	}
	frozen, err := Freeze(base)
	if err != nil {
		t.Fatalf("合法冻结: %v", err)
	}
	if frozen.SourceRevision != "rev-1" || frozen.Digest == "" {
		t.Fatalf("冻结结果=%+v", frozen)
	}
}

func TestM15AS09FreezeIdempotentDeterministic(t *testing.T) {
	base := evolutionAuthzFixture()
	first, err := Freeze(base)
	if err != nil {
		t.Fatalf("首次冻结: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	second, err := Freeze(base)
	if err != nil {
		t.Fatalf("再次冻结: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("同一 authz 冻结不幂等: %+v vs %+v", first, second)
	}
	if !first.FrozenAt.Equal(base.ActivatedAt) {
		t.Fatalf("FrozenAt=%s 必须等于授权激活时间 %s", first.FrozenAt, base.ActivatedAt)
	}
	alreadyFrozen := base
	alreadyFrozen.Frozen = true
	reFrozen, err := Freeze(alreadyFrozen)
	if err != nil {
		t.Fatalf("重复冻结: %v", err)
	}
	if !reflect.DeepEqual(first, reFrozen) {
		t.Fatalf("已冻结授权重复冻结不幂等: %+v vs %+v", first, reFrozen)
	}
	changed := base
	changed.SourceRevision = "rev-2"
	third, err := Freeze(changed)
	if err != nil {
		t.Fatalf("版本变更冻结: %v", err)
	}
	if third.Digest == first.Digest {
		t.Fatalf("版本变更后摘要未变")
	}
}

func TestM15AS09ValidateRejectsRevisionChange(t *testing.T) {
	base := evolutionAuthzFixture()
	frozen, err := Freeze(base)
	if err != nil {
		t.Fatalf("冻结: %v", err)
	}
	current := base
	current.SourceRevision = "rev-2"
	err = ValidateFrozenAuthorization(frozen, current, base.ActivatedAt)
	if !errors.Is(err, ErrEvolutionAuthz) {
		t.Fatalf("版本变化应拒绝: %v", err)
	}
	message := err.Error()
	if !strings.Contains(message, "rev-1") || !strings.Contains(message, "rev-2") {
		t.Fatalf("错误文案缺少旧→新版本: %s", message)
	}
	if !strings.Contains(message, "从") || !strings.Contains(message, "变为") {
		t.Fatalf("错误文案未表达旧→新: %s", message)
	}
	sourceChanged := base
	sourceChanged.Source = "operator:other"
	err = ValidateFrozenAuthorization(frozen, sourceChanged, base.ActivatedAt)
	if !errors.Is(err, ErrEvolutionAuthz) || !strings.Contains(err.Error(), "operator:other") {
		t.Fatalf("来源变化应拒绝: %v", err)
	}
	emptyRevision := base
	emptyRevision.SourceRevision = ""
	if err := ValidateFrozenAuthorization(frozen, emptyRevision, base.ActivatedAt); !errors.Is(err, ErrEvolutionAuthz) {
		t.Fatalf("当前版本为空应拒绝: %v", err)
	}
	expiresChanged := base
	expiresChanged.ExpiresAt = base.ExpiresAt.Add(time.Hour)
	if err := ValidateFrozenAuthorization(frozen, expiresChanged, base.ActivatedAt); !errors.Is(err, ErrEvolutionAuthz) {
		t.Fatalf("有效期变化应拒绝: %v", err)
	}
}

func TestM15AS09ValidateRejectsExpired(t *testing.T) {
	base := evolutionAuthzFixture()
	frozen, err := Freeze(base)
	if err != nil {
		t.Fatalf("冻结: %v", err)
	}
	if err := ValidateFrozenAuthorization(frozen, base, base.ExpiresAt); !errors.Is(err, ErrEvolutionAuthz) {
		t.Fatalf("到期时刻应拒绝: %v", err)
	} else if !strings.Contains(err.Error(), "过期") {
		t.Fatalf("过期文案缺失: %v", err)
	}
	late := base.ExpiresAt.Add(time.Minute)
	if err := ValidateFrozenAuthorization(frozen, base, late); !errors.Is(err, ErrEvolutionAuthz) {
		t.Fatalf("过期后应拒绝: %v", err)
	}
	early := base.ActivatedAt.Add(time.Hour)
	if err := ValidateFrozenAuthorization(frozen, base, early); err != nil {
		t.Fatalf("未过期应放行: %v", err)
	}
}

func TestM15AS09ValidateAcceptsFrozenAuthorization(t *testing.T) {
	base := evolutionAuthzFixture()
	frozen, err := Freeze(base)
	if err != nil {
		t.Fatalf("冻结: %v", err)
	}
	if err := ValidateFrozenAuthorization(frozen, base, base.ActivatedAt.Add(time.Minute)); err != nil {
		t.Fatalf("匹配授权应放行: %v", err)
	}
	tampered := frozen
	tampered.Digest = strings.Repeat("0", 64)
	if err := ValidateFrozenAuthorization(tampered, base, base.ActivatedAt); !errors.Is(err, ErrEvolutionAuthz) {
		t.Fatalf("摘要被篡改应拒绝: %v", err)
	}
	missing := frozen
	missing.Digest = ""
	if err := ValidateFrozenAuthorization(missing, base, base.ActivatedAt); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("缺摘要应报域错误: %v", err)
	}
	if err := ValidateFrozenAuthorization(frozen, base, time.Time{}); !errors.Is(err, ErrEvolutionDomain) {
		t.Fatalf("零时间应报域错误: %v", err)
	}
	noExpiry := base
	noExpiry.ExpiresAt = time.Time{}
	frozenNoExpiry, err := Freeze(noExpiry)
	if err != nil {
		t.Fatalf("无过期时间冻结: %v", err)
	}
	if err := ValidateFrozenAuthorization(frozenNoExpiry, noExpiry, base.ActivatedAt.Add(1000*time.Hour)); err != nil {
		t.Fatalf("无过期时间应永久有效: %v", err)
	}
}

func TestM15AS09FreezeWithoutPersistence(t *testing.T) {
	body, err := os.ReadFile("evolution_authorization.go")
	if err != nil {
		t.Fatalf("读取授权源码: %v", err)
	}
	source := string(body)
	for _, marker := range []string{"database/sql", "AutoMigrate", "os.WriteFile", "os.Create", "gorm.io", "sqlx."} {
		if strings.Contains(source, marker) {
			t.Fatalf("授权冻结不得触碰持久化，发现 %s", marker)
		}
	}
	if !strings.Contains(source, "func Freeze(authz EvolutionAuthorization) (FrozenAuthorization, error) {") {
		t.Fatalf("Freeze 必须是纯值函数签名")
	}
	base := evolutionAuthzFixture()
	before := base
	frozen, err := Freeze(base)
	if err != nil {
		t.Fatalf("冻结: %v", err)
	}
	if !reflect.DeepEqual(base, before) {
		t.Fatalf("冻结改写了入参")
	}
	base.SourceRevision = "rev-mutated"
	if frozen.SourceRevision != "rev-1" {
		t.Fatalf("冻结结果与入参共享状态: %s", frozen.SourceRevision)
	}
	if frozen.Digest != evolutionAuthorizationDigest(frozen.Source, frozen.SourceRevision, frozen.ActivatedBy, frozen.ActivatedAt, frozen.ExpiresAt) {
		t.Fatalf("冻结摘要不可重算")
	}
}
