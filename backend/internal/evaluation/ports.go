//go:build rsi_bench

package evaluation

import "context"

type CaseOutcome struct {
	CaseID      string
	Ranked      []string
	EvidenceIDs []string
	AnswerState string
	LatencyMs   float64
	Errored     bool
}

type SearchPort func(ctx context.Context, tenant string, query string, k int) (CaseOutcome, error)
