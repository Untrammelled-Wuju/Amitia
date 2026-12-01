//go:build rsi_evolve

package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type EvolutionAuthorization struct {
	Source         string
	SourceRevision string
	ActivatedBy    string
	ActivatedAt    time.Time
	ExpiresAt      time.Time
	Frozen         bool
}

type FrozenAuthorization struct {
	Source         string
	SourceRevision string
	ActivatedBy    string
	ActivatedAt    time.Time
	ExpiresAt      time.Time
	FrozenAt       time.Time
	Digest         string
}

func evolutionAuthorizationDigest(source, revision, activatedBy string, activatedAt, expiresAt time.Time) string {
	parts := []string{
		strings.TrimSpace(source),
		strings.TrimSpace(revision),
		strings.TrimSpace(activatedBy),
		activatedAt.UTC().Format(time.RFC3339Nano),
		expiresAt.UTC().Format(time.RFC3339Nano),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func Freeze(authz EvolutionAuthorization) (FrozenAuthorization, error) {
	source := strings.TrimSpace(authz.Source)
	revision := strings.TrimSpace(authz.SourceRevision)
	activatedBy := strings.TrimSpace(authz.ActivatedBy)
	if source == "" {
		return FrozenAuthorization{}, fmt.Errorf("%w: 冻结需要非空授权来源", ErrEvolutionDomain)
	}
	if revision == "" {
		return FrozenAuthorization{}, fmt.Errorf("%w: 冻结需要非空授权版本", ErrEvolutionDomain)
	}
	if activatedBy == "" {
		return FrozenAuthorization{}, fmt.Errorf("%w: 冻结需要非空授权人", ErrEvolutionDomain)
	}
	if authz.ActivatedAt.IsZero() {
		return FrozenAuthorization{}, fmt.Errorf("%w: 冻结需要非空激活时间", ErrEvolutionDomain)
	}
	if !authz.ExpiresAt.IsZero() && !authz.ExpiresAt.After(authz.ActivatedAt) {
		return FrozenAuthorization{}, fmt.Errorf("%w: 过期时间 %s 必须晚于激活时间 %s", ErrEvolutionDomain, authz.ExpiresAt.UTC().Format(time.RFC3339Nano), authz.ActivatedAt.UTC().Format(time.RFC3339Nano))
	}
	return FrozenAuthorization{
		Source:         source,
		SourceRevision: revision,
		ActivatedBy:    activatedBy,
		ActivatedAt:    authz.ActivatedAt,
		ExpiresAt:      authz.ExpiresAt,
		FrozenAt:       authz.ActivatedAt,
		Digest:         evolutionAuthorizationDigest(source, revision, activatedBy, authz.ActivatedAt, authz.ExpiresAt),
	}, nil
}

func ValidateFrozenAuthorization(frozen FrozenAuthorization, current EvolutionAuthorization, now time.Time) error {
	if strings.TrimSpace(frozen.SourceRevision) == "" || strings.TrimSpace(frozen.Digest) == "" {
		return fmt.Errorf("%w: 冻结凭据缺少版本或摘要", ErrEvolutionDomain)
	}
	if now.IsZero() {
		return fmt.Errorf("%w: 校验需要非空当前时间", ErrEvolutionDomain)
	}
	expected := evolutionAuthorizationDigest(frozen.Source, frozen.SourceRevision, frozen.ActivatedBy, frozen.ActivatedAt, frozen.ExpiresAt)
	if expected != frozen.Digest {
		return fmt.Errorf("%w: 冻结凭据摘要 %s 与内容重算 %s 不一致", ErrEvolutionAuthz, frozen.Digest, expected)
	}
	currentRevision := strings.TrimSpace(current.SourceRevision)
	if currentRevision == "" {
		return fmt.Errorf("%w: 当前授权缺少版本，冻结版本为 %s", ErrEvolutionAuthz, frozen.SourceRevision)
	}
	if currentRevision != frozen.SourceRevision {
		return fmt.Errorf("%w: 授权版本从 %s 变为 %s", ErrEvolutionAuthz, frozen.SourceRevision, currentRevision)
	}
	currentSource := strings.TrimSpace(current.Source)
	if currentSource != frozen.Source {
		return fmt.Errorf("%w: 授权来源从 %s 变为 %s", ErrEvolutionAuthz, frozen.Source, currentSource)
	}
	if !current.ExpiresAt.Equal(frozen.ExpiresAt) {
		return fmt.Errorf("%w: 授权有效期从 %s 变为 %s", ErrEvolutionAuthz, frozen.ExpiresAt.UTC().Format(time.RFC3339Nano), current.ExpiresAt.UTC().Format(time.RFC3339Nano))
	}
	if !frozen.ExpiresAt.IsZero() && !now.Before(frozen.ExpiresAt) {
		return fmt.Errorf("%w: 授权已于 %s 过期，当前 %s", ErrEvolutionAuthz, frozen.ExpiresAt.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano))
	}
	return nil
}
