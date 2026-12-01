//go:build rsi_meta

package meta

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrMetaInput     = errors.New("元进化输入不完整")
	ErrMetaForbidden = errors.New("元策略触碰禁区字段")
	ErrMetaDepth     = errors.New("元搜索深度超限")
	ErrMetaCycle     = errors.New("元搜索出现环")
	ErrMetaUnfair    = errors.New("对照实验预算不公平")
	ErrMetaHoldout   = errors.New("元策略读取了 holdout 集合")
	ErrMetaEvidence  = errors.New("终态证据不满足实际通过要求")
)

type MetaVerdict string

const (
	VerdictProven       MetaVerdict = "PROVEN"
	VerdictNotProven    MetaVerdict = "NOT_PROVEN"
	VerdictNoGain       MetaVerdict = "NO_SIGNIFICANT_GAIN"
	VerdictInconclusive MetaVerdict = "INCONCLUSIVE"
	VerdictRSINotProven MetaVerdict = "RSI_NOT_PROVEN"
)

type StepStatus string

const (
	StatusPassed  StepStatus = "PASSED"
	StatusBlocked StepStatus = "BLOCKED"
	StatusFailed  StepStatus = "FAILED"
)

type CostSample struct {
	TokensIn   int
	TokensOut  int
	WallTimeMs int
	Trials     int
}

func (c CostSample) Validate() error {
	if c.TokensIn < 0 || c.TokensOut < 0 || c.WallTimeMs < 0 || c.Trials < 0 {
		return fmt.Errorf("%w: cost", ErrMetaInput)
	}
	return nil
}

func (c CostSample) TotalTokens() int {
	return c.TokensIn + c.TokensOut
}

func MetaDigest(prefix string, parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		cleaned = append(cleaned, strings.TrimSpace(part))
	}
	sum := sha256.Sum256([]byte(strings.Join(cleaned, "\x00")))
	return prefix + hex.EncodeToString(sum[:])[:32]
}
