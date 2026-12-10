package interaction

import (
	"strings"
	"testing"

	"github.com/u-ai/backend/internal/meta/policy"
)

func TestClassifyNextRoundStop(t *testing.T) {
	cases := []struct {
		name     string
		reason   string
		count    int
		want     NextRoundStopClass
		wantStop bool
	}{
		{"空原因有候选继续", "", 2, NextRoundStopClassContinue, false},
		{"空原因无候选停止", "", 0, NextRoundStopClassNoCandidate, true},
		{"完整且有候选继续", policy.PlanStopComplete, 3, NextRoundStopClassContinue, false},
		{"完整且无候选收敛", policy.PlanStopComplete, 0, NextRoundStopClassComplete, true},
		{"节点预算停止", policy.PlanStopNodeBudget, 2, NextRoundStopClassBudget, true},
		{"成本预算停止", policy.PlanStopCostBudget, 0, NextRoundStopClassBudget, true},
		{"失败且有候选停止", policy.PlanStopFailure, 1, NextRoundStopClassFailure, true},
		{"失败且无候选视为满足", policy.PlanStopFailure, 0, NextRoundStopClassComplete, true},
		{"未知原因有候选继续", "future_reason", 4, NextRoundStopClassContinue, false},
		{"未知原因无候选停止", "future_reason", 0, NextRoundStopClassNoCandidate, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := ClassifyNextRoundStop(testCase.reason, testCase.count)
			if got.Class != testCase.want {
				t.Fatalf("class = %q want %q", got.Class, testCase.want)
			}
			if got.Stopping() != testCase.wantStop {
				t.Fatalf("stopping = %t want %t", got.Stopping(), testCase.wantStop)
			}
			if testCase.wantStop {
				if strings.TrimSpace(got.Detail) == "" {
					t.Fatalf("stopping decision must carry UI detail: %+v", got)
				}
				if got.Reason != strings.TrimSpace(testCase.reason) {
					t.Fatalf("raw reason must be preserved: %q", got.Reason)
				}
			}
		})
	}
}

func TestNextRoundStopDetailMentionsRawReason(t *testing.T) {
	stop := ClassifyNextRoundStop(policy.PlanStopNodeBudget, 1)
	if !strings.Contains(stop.Detail, policy.PlanStopNodeBudget) || !strings.Contains(stop.Detail, "budget_exceeded") {
		t.Fatalf("detail must expose class and raw reason: %q", stop.Detail)
	}
}
