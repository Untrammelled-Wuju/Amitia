//go:build rsi_promote

package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrPromotionInput        = errors.New("晋升输入不完整")
	ErrPromotionSelfApproval = errors.New("候选不得自我批准")
	ErrPromotionNoApproval   = errors.New("缺少用户审批记录")
	ErrPromotionEvidence     = errors.New("晋升证据已过期或不一致")
	ErrPromotionUnconfirmed  = errors.New("晋升未经显式确认")
	ErrPromotionState        = errors.New("晋升状态转移非法")
	ErrPromotionConflict     = errors.New("晋升版本冲突")
	ErrPromotionSnapshot     = errors.New("回滚快照缺失")
	ErrPromotionFuse         = errors.New("熔断策略不可用")
)

const (
	PrefixDecision = "pd:"
	PrefixSnapshot = "snap:"
	PrefixEvidence = "ev:"
)

type PrincipalType string

const (
	PrincipalUser      PrincipalType = "user"
	PrincipalOperator  PrincipalType = "operator"
	PrincipalCandidate PrincipalType = "candidate"
	PrincipalSystem    PrincipalType = "system"
)

type Principal struct {
	ID   string
	Type PrincipalType
}

func (p Principal) Validate() error {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(string(p.Type)) == "" {
		return fmt.Errorf("%w: principal", ErrPromotionInput)
	}
	return nil
}

type PromotionSubject struct {
	Kind       string
	ID         string
	Generation string
	Principal  Principal
}

func (s PromotionSubject) Validate() error {
	if strings.TrimSpace(s.Kind) == "" || strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Generation) == "" {
		return fmt.Errorf("%w: subject", ErrPromotionInput)
	}
	return s.Principal.Validate()
}

type Evidence struct {
	Digest     string
	ReceiptIDs []string
	GatePassed bool
	Coverage   int
}

func (e Evidence) Validate() error {
	if strings.TrimSpace(e.Digest) == "" || len(e.ReceiptIDs) == 0 {
		return fmt.Errorf("%w: evidence", ErrPromotionInput)
	}
	return nil
}

func (e Evidence) SortedReceipts() []string {
	out := append([]string(nil), e.ReceiptIDs...)
	sort.Strings(out)
	return out
}

type Decision struct {
	DecisionID     string
	CandidateID    string
	DecidedBy      Principal
	EvidenceDigest string
	Reason         string
	DecidedAt      time.Time
}

func PromotionDigest(prefix string, parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		cleaned = append(cleaned, strings.TrimSpace(part))
	}
	sum := sha256.Sum256([]byte(strings.Join(cleaned, "\x00")))
	return prefix + hex.EncodeToString(sum[:])[:32]
}

type Variant string

const (
	VariantChampion  Variant = "champion"
	VariantCandidate Variant = "candidate"
	VariantShadow    Variant = "shadow"
)

type Observation struct {
	ScopeKey  string
	Variant   Variant
	Success   bool
	Errored   bool
	Crashed   bool
	LatencyMs float64
}

type Metrics struct {
	Samples     int
	SuccessRate float64
	ErrorRate   float64
	CrashCount  int
	P95Latency  float64
}

type ScopeRule struct {
	ScopeKey   string
	ServiceID  string
	ProviderID string
	Dimension  string
	ShadowOnly bool
	Percentage int
}

func (r ScopeRule) Validate() error {
	if strings.TrimSpace(r.ScopeKey) == "" || strings.TrimSpace(r.ServiceID) == "" || strings.TrimSpace(r.Dimension) == "" {
		return fmt.Errorf("%w: scope", ErrPromotionInput)
	}
	if r.Percentage < 0 || r.Percentage > 100 {
		return fmt.Errorf("%w: percentage=%d", ErrPromotionInput, r.Percentage)
	}
	return nil
}

type Champion struct {
	ID         string
	Version    string
	Digest     string
	Generation string
}

func (c Champion) Validate() error {
	if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Version) == "" || strings.TrimSpace(c.Digest) == "" || strings.TrimSpace(c.Generation) == "" {
		return fmt.Errorf("%w: champion", ErrPromotionInput)
	}
	return nil
}

type State string

const (
	StateProposed   State = "proposed"
	StateShadow     State = "shadow"
	StateCanary     State = "canary"
	StateLimited    State = "limited"
	StateExpanded   State = "expanded"
	StateFull       State = "full"
	StateAborting   State = "aborting"
	StateRolledBack State = "rolled_back"
	StateRejected   State = "rejected"
)

func StateTerminal(state State) bool {
	return state == StateRolledBack || state == StateRejected
}

func StateKnown(state State) bool {
	switch state {
	case StateProposed, StateShadow, StateCanary, StateLimited, StateExpanded, StateFull, StateAborting, StateRolledBack, StateRejected:
		return true
	}
	return false
}

type Resolver interface {
	Resolve(rule ScopeRule, entityID string) (Variant, error)
}

type Switcher interface {
	Switch(expectedRevision uint64, next Champion) error
}

type Fuser interface {
	Open(scopeKey, serviceID, providerID, reason string) error
}
