package interaction

import (
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/meta/policy"
)

// NextRoundStopClass 是 Meta 下一轮决策在调度侧的收敛类别：空值表示继续执行，
// 其余四类分别对应预算耗尽、重复失败、目标已满足与无候选。
type NextRoundStopClass string

const (
	NextRoundStopClassContinue    NextRoundStopClass = ""
	NextRoundStopClassBudget      NextRoundStopClass = "budget_exceeded"
	NextRoundStopClassFailure     NextRoundStopClass = "duplicate_failure"
	NextRoundStopClassComplete    NextRoundStopClass = "goal_satisfied"
	NextRoundStopClassNoCandidate NextRoundStopClass = "no_candidate"
)

// NextRoundStop 承载一次下一轮停止判定的结构化结论，供调度落库、日志与界面
// 展示；Reason 始终保留 Meta 的原始停止原因，不被改写。
type NextRoundStop struct {
	Class          NextRoundStopClass `json:"class"`
	Reason         string             `json:"reason,omitempty"`
	CandidateCount int                `json:"candidateCount"`
	Detail         string             `json:"detail,omitempty"`
}

// Stopping 报告该决策是否要求调度停止本轮构建。
func (s NextRoundStop) Stopping() bool {
	return s.Class != NextRoundStopClassContinue
}

// ClassifyNextRoundStop 把 Meta 规划器的原始 StopReason 与候选数量收敛为调度
// 类别。规则保持确定性且不采信调用方自行声明的策略结论：
//   - search_complete 且仍有候选：元搜索正常完成并给出了本轮候选，继续执行；
//   - search_complete 且无候选：前沿耗尽，视为目标已满足；
//   - node_budget/cost_budget：预算停止；
//   - failure_budget 且有候选：重复失败提前停止；无候选时对应策略层把
//     “完整但空前沿”重写为 failure_budget 的情形，视为目标已满足；
//   - 无原因或未知原因且无候选：无候选停止。
func ClassifyNextRoundStop(rawReason string, candidateCount int) NextRoundStop {
	reason := strings.TrimSpace(rawReason)
	stop := NextRoundStop{Reason: reason, CandidateCount: candidateCount}
	switch reason {
	case "":
		if candidateCount <= 0 {
			stop.Class = NextRoundStopClassNoCandidate
		}
	case policy.PlanStopNodeBudget, policy.PlanStopCostBudget:
		stop.Class = NextRoundStopClassBudget
	case policy.PlanStopFailure:
		if candidateCount > 0 {
			stop.Class = NextRoundStopClassFailure
		} else {
			stop.Class = NextRoundStopClassComplete
		}
	case policy.PlanStopComplete:
		if candidateCount <= 0 {
			stop.Class = NextRoundStopClassComplete
		}
	default:
		if candidateCount <= 0 {
			stop.Class = NextRoundStopClassNoCandidate
		}
	}
	stop.Detail = nextRoundStopDetail(stop)
	return stop
}

func nextRoundStopDetail(stop NextRoundStop) string {
	raw := stop.Reason
	if raw == "" {
		raw = "unspecified"
	}
	switch stop.Class {
	case NextRoundStopClassBudget:
		return fmt.Sprintf("meta next round stop[%s]: 预算耗尽（%s），等待用户提高限额后恢复", stop.Class, raw)
	case NextRoundStopClassFailure:
		return fmt.Sprintf("meta next round stop[%s]: 重复失败达到上限（%s），可重试", stop.Class, raw)
	case NextRoundStopClassComplete:
		return fmt.Sprintf("meta next round stop[%s]: 目标已满足/搜索完成（%s），等待新证据或下一周期", stop.Class, raw)
	case NextRoundStopClassNoCandidate:
		return fmt.Sprintf("meta next round stop[%s]: 无可用候选（%s），等待新证据", stop.Class, raw)
	default:
		return ""
	}
}

const StopStateCount = 5

type StopState string

const (
	StopStateRunning       StopState = "running"
	StopStateStopping      StopState = "stopping"
	StopStateStopped       StopState = "stopped"
	StopStateBudgetLimited StopState = "budget_limited"
	StopStateCancelled     StopState = "cancelled"
)

type StopSignalKind string

const (
	StopSignalKindCancel StopSignalKind = "cancel"
	StopSignalKindStop   StopSignalKind = "stop"
	StopSignalKindBudget StopSignalKind = "budget"
)

type StopSignal struct {
	Kind   StopSignalKind
	Reason string
}

func StopStateKnown(state StopState) bool {
	switch state {
	case StopStateRunning, StopStateStopping, StopStateStopped, StopStateBudgetLimited, StopStateCancelled:
		return true
	}
	return false
}

func StopStateTerminal(state StopState) bool {
	switch state {
	case StopStateStopped, StopStateBudgetLimited, StopStateCancelled:
		return true
	}
	return false
}

func StopSignalKnown(kind StopSignalKind) bool {
	switch kind {
	case StopSignalKindCancel, StopSignalKindStop, StopSignalKindBudget:
		return true
	}
	return false
}

func (s StopSignal) Validate() error {
	if strings.TrimSpace(s.Reason) == "" {
		return fmt.Errorf("%w: 停止信号缺少原因", ErrEvolutionStopSignal)
	}
	if !StopSignalKnown(s.Kind) {
		return fmt.Errorf("%w: 未知信号类型 %q", ErrEvolutionStopSignal, s.Kind)
	}
	return nil
}

func ApplyStopSignal(state StopState, signal StopSignal) (StopState, bool, error) {
	if !StopStateKnown(state) {
		return state, false, fmt.Errorf("%w: 未知停止状态 %q", ErrEvolutionStopSignal, state)
	}
	if err := signal.Validate(); err != nil {
		return state, false, err
	}
	if StopStateTerminal(state) {
		return state, false, nil
	}
	switch signal.Kind {
	case StopSignalKindCancel:
		return StopStateCancelled, true, nil
	case StopSignalKindBudget:
		return StopStateBudgetLimited, true, nil
	case StopSignalKindStop:
		if state == StopStateRunning {
			return StopStateStopping, true, nil
		}
		if state == StopStateStopping {
			return state, false, nil
		}
	}
	return state, false, fmt.Errorf("%w: 信号 %q 不支持状态 %q", ErrEvolutionStopSignal, signal.Kind, state)
}
