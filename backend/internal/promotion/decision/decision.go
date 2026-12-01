//go:build rsi_promote

package decision

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/promotion/core"
)

type DecisionResult struct {
	Allowed          bool
	DecisionID       string
	Reason           string
	RequiresOperator bool
}

func RequiresOperator(kind string) bool {
	normalized := strings.ToLower(strings.TrimSpace(kind))
	if normalized == "" {
		return false
	}
	if normalized == "core" || strings.HasPrefix(normalized, "core.") || strings.HasPrefix(normalized, "core/") {
		return true
	}
	if normalized == "plugin" || strings.HasPrefix(normalized, "plugin.") || strings.HasPrefix(normalized, "plugin/") {
		return true
	}
	return false
}

func DecisionDigest(subject core.PromotionSubject, decider core.Principal, evidenceDigest string, decidedAt time.Time) string {
	parts := []string{
		strings.ToLower(strings.TrimSpace(subject.Kind)),
		strings.TrimSpace(subject.ID),
		strings.TrimSpace(subject.Generation),
		string(decider.Type),
		strings.TrimSpace(decider.ID),
		strings.TrimSpace(evidenceDigest),
	}
	if !decidedAt.IsZero() {
		parts = append(parts, strconv.FormatInt(decidedAt.UTC().UnixNano(), 10))
	}
	return core.PromotionDigest(core.PrefixDecision, parts...)
}

func DecidePromotion(subject core.PromotionSubject, decision *core.Decision, evidence core.Evidence) (DecisionResult, error) {
	if err := subject.Validate(); err != nil {
		return DecisionResult{}, fmt.Errorf("%w: %w", core.ErrPromotionInput, err)
	}
	requiresOperator := RequiresOperator(subject.Kind)
	if decision == nil {
		return DecisionResult{RequiresOperator: requiresOperator, Reason: "缺少审批记录"}, fmt.Errorf("%w: 候选 %s 没有任何审批记录", core.ErrPromotionNoApproval, subject.ID)
	}
	decider := decision.DecidedBy
	if err := decider.Validate(); err != nil {
		return DecisionResult{RequiresOperator: requiresOperator, Reason: "审批记录不完整"}, fmt.Errorf("%w: %w", core.ErrPromotionNoApproval, err)
	}
	if decider.Type == core.PrincipalSystem {
		return DecisionResult{RequiresOperator: requiresOperator, Reason: "系统主体不得代替用户审批"}, fmt.Errorf("%w: 审批主体为 system，不能代表用户确认", core.ErrPromotionNoApproval)
	}
	if decider.Type == core.PrincipalCandidate {
		return DecisionResult{RequiresOperator: requiresOperator, Reason: "候选主体自我批准"}, fmt.Errorf("%w: decidedBy.type=candidate", core.ErrPromotionSelfApproval)
	}
	if strings.TrimSpace(decider.ID) == strings.TrimSpace(subject.Principal.ID) {
		return DecisionResult{RequiresOperator: requiresOperator, Reason: "候选者自我批准"}, fmt.Errorf("%w: decidedBy.id=%s 与候选主体一致", core.ErrPromotionSelfApproval, decider.ID)
	}
	if err := evidence.Validate(); err != nil {
		return DecisionResult{RequiresOperator: requiresOperator}, fmt.Errorf("%w: %w", core.ErrPromotionEvidence, err)
	}
	if !evidence.GatePassed {
		return DecisionResult{RequiresOperator: requiresOperator}, fmt.Errorf("%w: 证据门禁未通过", core.ErrPromotionEvidence)
	}
	if strings.TrimSpace(decision.EvidenceDigest) != strings.TrimSpace(evidence.Digest) {
		return DecisionResult{RequiresOperator: requiresOperator}, fmt.Errorf("%w: 审批记录摘要=%s 当前证据摘要=%s", core.ErrPromotionEvidence, decision.EvidenceDigest, evidence.Digest)
	}
	if candidateID := strings.TrimSpace(decision.CandidateID); candidateID != "" && candidateID != strings.TrimSpace(subject.ID) {
		return DecisionResult{RequiresOperator: requiresOperator}, fmt.Errorf("%w: 审批记录候选=%s 与实际候选=%s 不一致", core.ErrPromotionConflict, candidateID, subject.ID)
	}
	canonical := DecisionDigest(subject, decider, evidence.Digest, decision.DecidedAt)
	if recorded := strings.TrimSpace(decision.DecisionID); recorded != "" && recorded != canonical {
		return DecisionResult{DecisionID: canonical, RequiresOperator: requiresOperator}, fmt.Errorf("%w: 审批记录 ID=%s 与内容摘要=%s 不一致", core.ErrPromotionConflict, recorded, canonical)
	}
	if requiresOperator && decider.Type != core.PrincipalOperator {
		return DecisionResult{DecisionID: canonical, RequiresOperator: true}, fmt.Errorf("%w: %s 跨 scope 晋升必须 operator 审批，实际=%s", core.ErrPromotionNoApproval, subject.Kind, decider.Type)
	}
	return DecisionResult{
		Allowed:          true,
		DecisionID:       canonical,
		Reason:           fmt.Sprintf("%s 审批通过 %s/%s@%s", decider.Type, subject.Kind, subject.ID, subject.Generation),
		RequiresOperator: requiresOperator,
	}, nil
}
