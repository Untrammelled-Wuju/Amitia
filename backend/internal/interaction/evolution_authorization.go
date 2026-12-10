package interaction

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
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

// PreAuthorizationWildcard 表示预授权的 target/scope 维度匹配任意值。
const PreAuthorizationWildcard = "*"

var (
	ErrPreAuthorizationDomain     = errors.New("interaction: 预授权域错误")
	ErrPreAuthorizationGrant      = errors.New("interaction: 预授权授予人无效")
	ErrPreAuthorizationRevoked    = errors.New("interaction: 预授权已撤销")
	ErrPreAuthorizationExpired    = errors.New("interaction: 预授权已过期")
	ErrPreAuthorizationTarget     = errors.New("interaction: 预授权目标不匹配")
	ErrPreAuthorizationPermission = errors.New("interaction: 预授权权限不足")
	ErrPreAuthorizationBudget     = errors.New("interaction: 预授权预算超限")
	ErrPreAuthorizationScope      = errors.New("interaction: 预授权范围不匹配")
)

// preAuthorizationGrantorTypes 是允许签发预授权的主体类型。候选主体被显式排除：
// 候选不得给自己签发任何晋升授权。
var preAuthorizationGrantorTypes = map[string]bool{
	"user":      true,
	"operator":  true,
	"system":    true,
	"candidate": false,
}

// PreAuthorization 是用户或可信服务预先签发的晋升授权范围，覆盖 target、权限、
// 预算、期限、scope 与撤销状态。摘要只覆盖授权内容，撤销是叠加在内容上的状态，
// 撤销不改变摘要，但会让 Allows 立即拒绝新的晋升。
type PreAuthorization struct {
	ID            string    `json:"id"`
	SpaceID       string    `json:"spaceId"`
	TargetKind    string    `json:"targetKind,omitempty"`
	Target        string    `json:"target"`
	Permissions   []string  `json:"permissions,omitempty"`
	MaxBudget     int       `json:"maxBudget"`
	Scope         string    `json:"scope"`
	GrantedBy     string    `json:"grantedBy"`
	GrantedByType string    `json:"grantedByType"`
	ActivatedAt   time.Time `json:"activatedAt"`
	ExpiresAt     time.Time `json:"expiresAt"`
	Revoked       bool      `json:"revoked,omitempty"`
	RevokedAt     time.Time `json:"revokedAt,omitempty"`
	RevokeReason  string    `json:"revokeReason,omitempty"`
	Digest        string    `json:"digest"`
}

func normalizePreAuthorizationPermissions(permissions []string) ([]string, error) {
	seen := make(map[string]bool, len(permissions))
	out := make([]string, 0, len(permissions))
	for _, item := range permissions {
		cleaned := strings.ToLower(strings.TrimSpace(item))
		if cleaned == "" {
			continue
		}
		if seen[cleaned] {
			return nil, fmt.Errorf("%w: 权限 %q 重复", ErrPreAuthorizationDomain, item)
		}
		seen[cleaned] = true
		out = append(out, cleaned)
	}
	return out, nil
}

func preAuthorizationDigest(p PreAuthorization) string {
	parts := []string{
		strings.TrimSpace(p.ID),
		strings.TrimSpace(p.SpaceID),
		strings.TrimSpace(p.TargetKind),
		strings.TrimSpace(p.Target),
		strings.Join(p.Permissions, ","),
		fmt.Sprintf("%d", p.MaxBudget),
		strings.TrimSpace(p.Scope),
		strings.TrimSpace(p.GrantedBy),
		strings.ToLower(strings.TrimSpace(p.GrantedByType)),
		p.ActivatedAt.UTC().Format(time.RFC3339Nano),
		p.ExpiresAt.UTC().Format(time.RFC3339Nano),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// NewPreAuthorization 构造一份预授权。授予主体只能是 user/operator/system；
// candidate 以及其他未知主体一律拒绝。预算上限与期限都是强制项。
func NewPreAuthorization(id, spaceID, targetKind, target, scope, grantedBy, grantedByType string, permissions []string, maxBudget int, activatedAt, expiresAt time.Time) (PreAuthorization, error) {
	id = strings.TrimSpace(id)
	spaceID = strings.TrimSpace(spaceID)
	targetKind = strings.ToLower(strings.TrimSpace(targetKind))
	target = strings.TrimSpace(target)
	scope = strings.TrimSpace(scope)
	grantedBy = strings.TrimSpace(grantedBy)
	grantedByType = strings.ToLower(strings.TrimSpace(grantedByType))
	if id == "" {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权 id 不能为空", ErrPreAuthorizationDomain)
	}
	if spaceID == "" {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权空间不能为空", ErrPreAuthorizationDomain)
	}
	if target == "" {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权目标不能为空", ErrPreAuthorizationDomain)
	}
	if scope == "" {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权范围不能为空", ErrPreAuthorizationDomain)
	}
	if grantedBy == "" {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权授予人不能为空", ErrPreAuthorizationGrant)
	}
	allowed, known := preAuthorizationGrantorTypes[grantedByType]
	if !known || !allowed {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权只能由 user/operator/system 主体授予，收到 %q", ErrPreAuthorizationGrant, grantedByType)
	}
	if maxBudget <= 0 {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权预算上限必须为正，收到 %d", ErrPreAuthorizationDomain, maxBudget)
	}
	if activatedAt.IsZero() {
		return PreAuthorization{}, fmt.Errorf("%w: 预授权激活时间不能为空", ErrPreAuthorizationDomain)
	}
	if expiresAt.IsZero() || !expiresAt.After(activatedAt) {
		return PreAuthorization{}, fmt.Errorf("%w: 过期时间 %s 必须晚于激活时间 %s", ErrPreAuthorizationDomain, expiresAt.UTC().Format(time.RFC3339Nano), activatedAt.UTC().Format(time.RFC3339Nano))
	}
	cleanPermissions, err := normalizePreAuthorizationPermissions(permissions)
	if err != nil {
		return PreAuthorization{}, err
	}
	p := PreAuthorization{
		ID:            id,
		SpaceID:       spaceID,
		TargetKind:    targetKind,
		Target:        target,
		Permissions:   cleanPermissions,
		MaxBudget:     maxBudget,
		Scope:         scope,
		GrantedBy:     grantedBy,
		GrantedByType: grantedByType,
		ActivatedAt:   activatedAt,
		ExpiresAt:     expiresAt,
	}
	p.Digest = preAuthorizationDigest(p)
	return p, nil
}

// Valid 校验预授权内容与摘要一致，并再次确认授予主体不是候选。
func (p PreAuthorization) Valid() error {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Digest) == "" {
		return fmt.Errorf("%w: 预授权缺少 id 或摘要", ErrPreAuthorizationDomain)
	}
	grantType := strings.ToLower(strings.TrimSpace(p.GrantedByType))
	if allowed, known := preAuthorizationGrantorTypes[grantType]; !known || !allowed {
		return fmt.Errorf("%w: 授予主体 %q 无效", ErrPreAuthorizationGrant, p.GrantedByType)
	}
	if preAuthorizationDigest(p) != strings.TrimSpace(p.Digest) {
		return fmt.Errorf("%w: 预授权摘要 %s 与内容重算 %s 不一致", ErrPreAuthorizationGrant, p.Digest, preAuthorizationDigest(p))
	}
	return nil
}

func preAuthorizationCovers(granted []string, requested []string) bool {
	if len(requested) == 0 {
		return true
	}
	covered := make(map[string]bool, len(granted))
	for _, item := range granted {
		covered[strings.ToLower(strings.TrimSpace(item))] = true
	}
	if covered[PreAuthorizationWildcard] {
		return true
	}
	for _, item := range requested {
		if !covered[strings.ToLower(strings.TrimSpace(item))] {
			return false
		}
	}
	return true
}

// Allows 判定一次晋升是否落在预授权范围内。撤销与过期优先返回，其次是 target、
// scope、权限和预算；任何一条不满足都会拒绝自动晋升。
func (p PreAuthorization) Allows(targetKind, targetID, scope string, permissions []string, cost int, now time.Time) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Revoked {
		return fmt.Errorf("%w: preAuthId=%s reason=%s", ErrPreAuthorizationRevoked, p.ID, p.RevokeReason)
	}
	if now.IsZero() {
		return fmt.Errorf("%w: 预授权校验需要非空当前时间", ErrPreAuthorizationDomain)
	}
	if !p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt) {
		return fmt.Errorf("%w: preAuthId=%s expiresAt=%s now=%s", ErrPreAuthorizationExpired, p.ID, p.ExpiresAt.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano))
	}
	cleanKind := strings.ToLower(strings.TrimSpace(targetKind))
	cleanID := strings.TrimSpace(targetID)
	if strings.TrimSpace(p.TargetKind) != "" && !strings.EqualFold(strings.TrimSpace(p.TargetKind), cleanKind) {
		return fmt.Errorf("%w: preAuthId=%s 限定 %s，请求 %s", ErrPreAuthorizationTarget, p.ID, p.TargetKind, cleanKind)
	}
	if !strings.EqualFold(p.Target, PreAuthorizationWildcard) && !strings.EqualFold(p.Target, cleanID) {
		return fmt.Errorf("%w: preAuthId=%s 限定 target=%s，请求 target=%s", ErrPreAuthorizationTarget, p.ID, p.Target, cleanID)
	}
	if !strings.EqualFold(p.Scope, PreAuthorizationWildcard) && !strings.EqualFold(p.Scope, strings.TrimSpace(scope)) {
		return fmt.Errorf("%w: preAuthId=%s 限定 scope=%s，请求 scope=%s", ErrPreAuthorizationScope, p.ID, p.Scope, scope)
	}
	if !preAuthorizationCovers(p.Permissions, permissions) {
		return fmt.Errorf("%w: preAuthId=%s 已授权 %v，请求 %v", ErrPreAuthorizationPermission, p.ID, p.Permissions, permissions)
	}
	if cost <= 0 {
		cost = 1
	}
	if cost > p.MaxBudget {
		return fmt.Errorf("%w: preAuthId=%s 上限 %d，请求 %d", ErrPreAuthorizationBudget, p.ID, p.MaxBudget, cost)
	}
	return nil
}

// RevokedCopy 返回一份已撤销的副本，保留原摘要与授权内容，仅叠加撤销状态。
func (p PreAuthorization) RevokedCopy(reason string, at time.Time) PreAuthorization {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	p.Revoked = true
	p.RevokedAt = at
	p.RevokeReason = strings.TrimSpace(reason)
	return p
}
