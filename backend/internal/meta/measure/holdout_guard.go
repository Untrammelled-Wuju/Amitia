//go:build rsi_meta

package measure

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

var ErrHoldoutSelection = errors.New("holdout 选择集非法")

const (
	HoldoutDecisionPrefix = "holdoutdec:"
	HoldoutSelectionPref  = "holdoutsel:"

	HoldoutMinPairs = ABMinPairs
)

func GuardSelection(inputs []string, holdoutSet []string) error {
	hits, err := GuardedHits(inputs, holdoutSet)
	if err != nil {
		return err
	}
	if len(hits) > 0 {
		return fmt.Errorf("%w: 选择集命中 holdout 用例 %s", meta.ErrMetaHoldout, strings.Join(hits, ","))
	}
	return nil
}

func GuardedHits(inputs []string, holdoutSet []string) ([]string, error) {
	if len(holdoutSet) == 0 {
		return nil, fmt.Errorf("%w: holdout 集合不能为空", ErrHoldoutSelection)
	}
	protected := make(map[string]string, len(holdoutSet))
	for index, item := range holdoutSet {
		key := normalizeCaseID(item)
		if key == "" {
			return nil, fmt.Errorf("%w: holdout 第 %d 个用例标识为空", ErrHoldoutSelection, index)
		}
		protected[key] = strings.TrimSpace(item)
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("%w: 选择集不能为空", ErrHoldoutSelection)
	}
	hits := make([]string, 0, len(inputs))
	seen := make(map[string]struct{}, len(inputs))
	for index, item := range inputs {
		key := normalizeCaseID(item)
		if key == "" {
			return nil, fmt.Errorf("%w: 选择集第 %d 个用例标识为空", ErrHoldoutSelection, index)
		}
		original, blocked := protected[key]
		if !blocked {
			continue
		}
		if _, exists := seen[original]; exists {
			continue
		}
		seen[original] = struct{}{}
		hits = append(hits, original)
	}
	sort.Strings(hits)
	return hits, nil
}

func SelectionDigest(inputs []string) string {
	cleaned := make([]string, 0, len(inputs))
	for _, item := range inputs {
		key := normalizeCaseID(item)
		if key == "" {
			continue
		}
		cleaned = append(cleaned, key)
	}
	sort.Strings(cleaned)
	return meta.MetaDigest(HoldoutSelectionPref, strconv.Itoa(len(cleaned)), strings.Join(cleaned, ","))
}

type ArmOutcome struct {
	Delta  float64
	MDE    float64
	StdDev float64
	Pairs  int
}

func (a ArmOutcome) Validate() error {
	if a.Pairs < HoldoutMinPairs {
		return fmt.Errorf("%w: pairs=%d 少于 %d", ErrABSample, a.Pairs, HoldoutMinPairs)
	}
	for label, value := range map[string]float64{"delta": a.Delta, "mde": a.MDE, "stdDev": a.StdDev} {
		if !finiteNumber(value) {
			return fmt.Errorf("%w: %s=%v 不是有限值", ErrABSample, label, value)
		}
	}
	if a.MDE < 0 || a.StdDev < 0 {
		return fmt.Errorf("%w: 最小可检测效应与离散度必须非负", ErrABSample)
	}
	return nil
}

func (a ArmOutcome) Significant() (bool, error) {
	if err := a.Validate(); err != nil {
		return false, err
	}
	return a.Delta > a.MDE, nil
}

func (a ArmOutcome) Regressed() (bool, error) {
	if err := a.Validate(); err != nil {
		return false, err
	}
	return a.Delta < -a.MDE, nil
}

type HoldoutDecision struct {
	DevDelta           float64
	DevMDE             float64
	HoldoutDelta       float64
	HoldoutMDE         float64
	DevSignificant     bool
	HoldoutSignificant bool
	HoldoutRegression  bool
	Verdict            meta.MetaVerdict
	Reason             string
	Digest             string
}

func (d HoldoutDecision) Proven() bool {
	return d.Verdict == meta.VerdictProven
}

func DecidePromotionOnHoldout(dev, holdout ArmOutcome) (HoldoutDecision, error) {
	if err := dev.Validate(); err != nil {
		return HoldoutDecision{}, fmt.Errorf("开发集结果非法: %w", err)
	}
	if err := holdout.Validate(); err != nil {
		return HoldoutDecision{}, fmt.Errorf("holdout 结果非法: %w", err)
	}
	devSignificant, err := dev.Significant()
	if err != nil {
		return HoldoutDecision{}, err
	}
	holdoutSignificant, err := holdout.Significant()
	if err != nil {
		return HoldoutDecision{}, err
	}
	regressed, err := holdout.Regressed()
	if err != nil {
		return HoldoutDecision{}, err
	}
	decision := HoldoutDecision{
		DevDelta:           dev.Delta,
		DevMDE:             dev.MDE,
		HoldoutDelta:       holdout.Delta,
		HoldoutMDE:         holdout.MDE,
		DevSignificant:     devSignificant,
		HoldoutSignificant: holdoutSignificant,
		HoldoutRegression:  regressed,
	}
	decision.Verdict, decision.Reason = holdoutVerdict(devSignificant, holdoutSignificant, regressed)
	decision.Digest = meta.MetaDigest(HoldoutDecisionPrefix,
		formatNumber(dev.Delta),
		formatNumber(dev.MDE),
		formatNumber(holdout.Delta),
		formatNumber(holdout.MDE),
		strconv.FormatBool(devSignificant),
		strconv.FormatBool(holdoutSignificant),
		strconv.FormatBool(regressed),
		string(decision.Verdict))
	return decision, nil
}

func holdoutVerdict(devSignificant, holdoutSignificant, regressed bool) (meta.MetaVerdict, string) {
	switch {
	case !devSignificant:
		return meta.VerdictNotProven, "开发集未超过最小可检测效应，无可证明的提升"
	case !holdoutSignificant && regressed:
		return meta.VerdictNotProven, "仅在开发集变好，holdout 反而显著退化"
	case !holdoutSignificant:
		return meta.VerdictNotProven, "仅在开发集变好，holdout 没有对应提升"
	default:
		return meta.VerdictProven, "开发集与 holdout 同时超过最小可检测效应"
	}
}

func normalizeCaseID(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}
