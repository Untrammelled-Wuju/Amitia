//go:build rsi_meta

package measure

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

var (
	ErrBudgetLedger  = errors.New("预算账本非法")
	ErrBudgetOverrun = errors.New("预算账本超出目标配额")
)

const (
	BudgetLedgerPrefix = "bl:"
	BudgetFairPrefix   = "blfair:"

	BudgetSideCandidate = ABRoleCandidate
	BudgetSideBaseline  = ABRoleBaseline
)

type RoundCost struct {
	TokensIn     int
	TokensOut    int
	WallTimeMs   int
	Trials       int
	TargetTokens int
}

func (c RoundCost) Validate() error {
	for label, value := range map[string]int{
		"tokensIn":     c.TokensIn,
		"tokensOut":    c.TokensOut,
		"wallTimeMs":   c.WallTimeMs,
		"trials":       c.Trials,
		"targetTokens": c.TargetTokens,
	} {
		if value < 0 {
			return fmt.Errorf("%w: %s=%d 不能为负", ErrBudgetLedger, label, value)
		}
	}
	if c.TargetTokens <= 0 {
		return fmt.Errorf("%w: 目标配额 targetTokens=%d 必须为正", ErrBudgetLedger, c.TargetTokens)
	}
	if c.TotalTokens() > c.TargetTokens {
		return fmt.Errorf("%w: 本轮消耗 %d 超过目标配额 %d", ErrBudgetOverrun, c.TotalTokens(), c.TargetTokens)
	}
	return nil
}

func (c RoundCost) TotalTokens() int {
	return c.TokensIn + c.TokensOut
}

func (c RoundCost) Add(other RoundCost) RoundCost {
	return RoundCost{
		TokensIn:     c.TokensIn + other.TokensIn,
		TokensOut:    c.TokensOut + other.TokensOut,
		WallTimeMs:   c.WallTimeMs + other.WallTimeMs,
		Trials:       c.Trials + other.Trials,
		TargetTokens: c.TargetTokens + other.TargetTokens,
	}
}

type BudgetLedger struct {
	side   string
	rounds []RoundCost
}

func NewBudgetLedger(side string) (*BudgetLedger, error) {
	cleaned := strings.TrimSpace(side)
	if cleaned != BudgetSideCandidate && cleaned != BudgetSideBaseline {
		return nil, fmt.Errorf("%w: 账本侧别 %q 非法", ErrBudgetLedger, side)
	}
	return &BudgetLedger{side: cleaned}, nil
}

func (l *BudgetLedger) Append(cost RoundCost) error {
	if l == nil {
		return fmt.Errorf("%w: 预算账本为空", ErrBudgetLedger)
	}
	if strings.TrimSpace(l.side) == "" {
		return fmt.Errorf("%w: 预算账本缺少侧别", ErrBudgetLedger)
	}
	if err := cost.Validate(); err != nil {
		return fmt.Errorf("第 %d 轮成本非法: %w", len(l.rounds)+1, err)
	}
	l.rounds = append(l.rounds, cost)
	return nil
}

func (l BudgetLedger) Side() string {
	return strings.TrimSpace(l.side)
}

func (l BudgetLedger) RoundCount() int {
	return len(l.rounds)
}

func (l BudgetLedger) Rounds() []RoundCost {
	return append([]RoundCost(nil), l.rounds...)
}

func (l BudgetLedger) At(round int) (RoundCost, error) {
	if round < 1 || round > len(l.rounds) {
		return RoundCost{}, fmt.Errorf("%w: 轮次 %d 超出 1..%d", ErrBudgetLedger, round, len(l.rounds))
	}
	return l.rounds[round-1], nil
}

func (l BudgetLedger) Total() RoundCost {
	total := RoundCost{}
	for _, cost := range l.rounds {
		total = total.Add(cost)
	}
	return total
}

func (l BudgetLedger) Digest() string {
	parts := []string{l.Side(), strconv.Itoa(len(l.rounds))}
	for index, cost := range l.rounds {
		parts = append(parts, strconv.Itoa(index+1),
			strconv.Itoa(cost.TokensIn),
			strconv.Itoa(cost.TokensOut),
			strconv.Itoa(cost.WallTimeMs),
			strconv.Itoa(cost.Trials),
			strconv.Itoa(cost.TargetTokens))
	}
	return meta.MetaDigest(BudgetLedgerPrefix, parts...)
}

type FairnessReport struct {
	LeftSide  string
	RightSide string
	Rounds    int
	Left      RoundCost
	Right     RoundCost
	Fair      bool
	Reason    string
	Digest    string
}

func (r FairnessReport) Comparable() bool {
	return r.Fair
}

func Fairness(left, right BudgetLedger) (FairnessReport, error) {
	if strings.TrimSpace(left.Side()) == "" || strings.TrimSpace(right.Side()) == "" {
		return FairnessReport{}, fmt.Errorf("%w: 对照两侧都必须是已登记账本", ErrBudgetLedger)
	}
	if left.Side() == right.Side() {
		return FairnessReport{}, fmt.Errorf("%w: 对照两侧侧别相同 %q", ErrBudgetLedger, left.Side())
	}
	report := FairnessReport{
		LeftSide:  left.Side(),
		RightSide: right.Side(),
		Rounds:    left.RoundCount(),
		Left:      left.Total(),
		Right:     right.Total(),
	}
	problem := fairnessProblem(left, right)
	if problem != "" {
		report.Fair = false
		report.Reason = problem
		report.Digest = fairnessDigest(report)
		return report, fmt.Errorf("%w: %s", meta.ErrMetaUnfair, problem)
	}
	report.Fair = true
	report.Reason = "两侧配额、消耗、时长与试验次数一致"
	report.Digest = fairnessDigest(report)
	return report, nil
}

func fairnessProblem(left, right BudgetLedger) string {
	if left.RoundCount() == 0 || right.RoundCount() == 0 {
		return "对照两侧都必须至少记录一轮成本"
	}
	if left.RoundCount() != right.RoundCount() {
		return fmt.Sprintf("轮数不一致 left=%d right=%d", left.RoundCount(), right.RoundCount())
	}
	for round := 1; round <= left.RoundCount(); round++ {
		leftCost := left.rounds[round-1]
		rightCost := right.rounds[round-1]
		if rightCost.TokensIn > leftCost.TokensIn {
			return fmt.Sprintf("第 %d 轮右侧 tokensIn=%d 大于左侧 %d", round, rightCost.TokensIn, leftCost.TokensIn)
		}
		if rightCost.TokensOut > leftCost.TokensOut {
			return fmt.Sprintf("第 %d 轮右侧 tokensOut=%d 大于左侧 %d", round, rightCost.TokensOut, leftCost.TokensOut)
		}
		if rightCost.WallTimeMs > leftCost.WallTimeMs {
			return fmt.Sprintf("第 %d 轮右侧 wallTimeMs=%d 大于左侧 %d", round, rightCost.WallTimeMs, leftCost.WallTimeMs)
		}
		if rightCost.Trials > leftCost.Trials {
			return fmt.Sprintf("第 %d 轮右侧 trials=%d 大于左侧 %d", round, rightCost.Trials, leftCost.Trials)
		}
		if rightCost.TargetTokens > leftCost.TargetTokens {
			return fmt.Sprintf("第 %d 轮右侧 targetTokens=%d 大于左侧 %d", round, rightCost.TargetTokens, leftCost.TargetTokens)
		}
	}
	return ""
}

func fairnessDigest(report FairnessReport) string {
	return meta.MetaDigest(BudgetFairPrefix,
		report.LeftSide,
		report.RightSide,
		strconv.Itoa(report.Rounds),
		strconv.Itoa(report.Left.TokensIn),
		strconv.Itoa(report.Left.TokensOut),
		strconv.Itoa(report.Left.WallTimeMs),
		strconv.Itoa(report.Left.Trials),
		strconv.Itoa(report.Left.TargetTokens),
		strconv.Itoa(report.Right.TokensIn),
		strconv.Itoa(report.Right.TokensOut),
		strconv.Itoa(report.Right.WallTimeMs),
		strconv.Itoa(report.Right.Trials),
		strconv.Itoa(report.Right.TargetTokens),
		strconv.FormatBool(report.Fair))
}
