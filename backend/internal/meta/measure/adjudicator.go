//go:build rsi_meta

package measure

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

var ErrAdjudication = errors.New("晋升裁决非法")

const (
	AdjudicationPrefix = "adj:"

	AdjudicationKindOperator = "operator"
	AdjudicationKindReviewer = "reviewer"
)

type Adjudicator struct {
	id           string
	candidateID  string
	budgetFair   bool
	holdoutClean bool
}

func NewAdjudicator(adjudicatorID, candidateID string) (Adjudicator, error) {
	decider := strings.TrimSpace(adjudicatorID)
	candidate := strings.TrimSpace(candidateID)
	if decider == "" || candidate == "" {
		return Adjudicator{}, fmt.Errorf("%w: 裁决主体与候选主体都不能为空", ErrAdjudication)
	}
	if decider == candidate {
		return Adjudicator{}, fmt.Errorf("%w: 裁决主体 %q 与候选主体相同，候选不得自裁", meta.ErrMetaForbidden, decider)
	}
	return Adjudicator{id: decider, candidateID: candidate, budgetFair: true, holdoutClean: true}, nil
}

func (a Adjudicator) WithEvidence(budgetFair, holdoutClean bool) Adjudicator {
	a.budgetFair = budgetFair
	a.holdoutClean = holdoutClean
	return a
}

func (a Adjudicator) ID() string {
	return strings.TrimSpace(a.id)
}

func (a Adjudicator) CandidateID() string {
	return strings.TrimSpace(a.candidateID)
}

func (a Adjudicator) Independent() bool {
	return a.ID() != "" && a.CandidateID() != "" && a.ID() != a.CandidateID()
}

type Adjudication struct {
	CandidateID   string
	AdjudicatorID string
	Input         meta.MetaVerdict
	Verdict       meta.MetaVerdict
	Stagnation    int
	BudgetFair    bool
	HoldoutClean  bool
	Reason        string
	Digest        string
}

func (r Adjudication) Validate() error {
	if strings.TrimSpace(r.CandidateID) == "" || strings.TrimSpace(r.AdjudicatorID) == "" {
		return fmt.Errorf("%w: 裁决记录缺少主体标识", ErrAdjudication)
	}
	if r.CandidateID == r.AdjudicatorID {
		return fmt.Errorf("%w: 裁决记录出现自裁 candidate=%s", meta.ErrMetaForbidden, r.CandidateID)
	}
	switch r.Verdict {
	case meta.VerdictProven, meta.VerdictNotProven, meta.VerdictNoGain:
	default:
		return fmt.Errorf("%w: 裁决结论 %q 必须为 PROVEN/NOT_PROVEN/NO_SIGNIFICANT_GAIN", ErrAdjudication, r.Verdict)
	}
	if r.Stagnation < 0 {
		return fmt.Errorf("%w: 停滞轮次 %d 不能为负", ErrAdjudication, r.Stagnation)
	}
	return nil
}

func (a Adjudicator) Adjudicate(verdict meta.MetaVerdict, stagnation int) (Adjudication, error) {
	if !a.Independent() {
		return Adjudication{}, fmt.Errorf("%w: 裁决主体与候选主体相同，候选不得自裁", meta.ErrMetaForbidden)
	}
	if stagnation < 0 {
		return Adjudication{}, fmt.Errorf("%w: 停滞轮次 %d 不能为负", ErrAdjudication, stagnation)
	}
	if err := validateInputVerdict(verdict); err != nil {
		return Adjudication{}, err
	}
	adjudication := Adjudication{
		CandidateID:   a.CandidateID(),
		AdjudicatorID: a.ID(),
		Input:         verdict,
		Stagnation:    stagnation,
		BudgetFair:    a.budgetFair,
		HoldoutClean:  a.holdoutClean,
	}
	adjudication.Verdict, adjudication.Reason = adjudicateVerdict(verdict, stagnation, a.budgetFair, a.holdoutClean)
	if err := adjudication.Validate(); err != nil {
		return Adjudication{}, fmt.Errorf("裁决记录非法: %w", err)
	}
	adjudication.Digest = meta.MetaDigest(AdjudicationPrefix,
		adjudication.CandidateID,
		adjudication.AdjudicatorID,
		string(adjudication.Input),
		string(adjudication.Verdict),
		strconv.Itoa(stagnation),
		strconv.FormatBool(a.budgetFair),
		strconv.FormatBool(a.holdoutClean))
	return adjudication, nil
}

func validateInputVerdict(verdict meta.MetaVerdict) error {
	switch verdict {
	case meta.VerdictProven, meta.VerdictNotProven, meta.VerdictNoGain, meta.VerdictInconclusive, meta.VerdictRSINotProven:
		return nil
	default:
		return fmt.Errorf("%w: 待裁决结论 %q 不在允许集合内", ErrAdjudication, verdict)
	}
}

func adjudicateVerdict(verdict meta.MetaVerdict, stagnation int, budgetFair, holdoutClean bool) (meta.MetaVerdict, string) {
	switch verdict {
	case meta.VerdictProven:
		if !budgetFair {
			return meta.VerdictNotProven, "对照预算不公平，提升不可采信"
		}
		if !holdoutClean {
			return meta.VerdictNotProven, "holdout 集合被选中，提升不可采信"
		}
		if stagnation > 0 {
			return meta.VerdictNoGain, "提升出现在连续停滞之后，不足以判定显著"
		}
		return meta.VerdictProven, "独立裁决主体确认显著提升"
	case meta.VerdictNoGain:
		return meta.VerdictNoGain, "候选未带来显著增益"
	case meta.VerdictInconclusive:
		return meta.VerdictNotProven, "差值落在噪声内，不能证明提升"
	case meta.VerdictNotProven, meta.VerdictRSINotProven:
		return meta.VerdictNotProven, "候选未通过对照证明"
	default:
		return meta.VerdictNotProven, "未知结论按未证明处理"
	}
}
