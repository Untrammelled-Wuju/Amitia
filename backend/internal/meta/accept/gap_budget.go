//go:build rsi_meta

package accept

import (
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/meta"
)

var (
	ErrGapBudgetInvalid = fmt.Errorf("%w: 缺口扫描预算非法", meta.ErrMetaInput)
	ErrGapTaskInvalid   = fmt.Errorf("%w: 缺口扫描任务非法", meta.ErrMetaInput)
	ErrGapCostInvalid   = fmt.Errorf("%w: 缺口扫描成本样本非法", meta.ErrMetaInput)
	ErrGapCostZero      = fmt.Errorf("%w: 成本样本为零，单位成本收益不可计算", meta.ErrMetaInput)
)

const (
	ReasonCrossScope      = "cross_scope"
	ReasonOverPrivilege   = "over_privilege"
	ReasonBudgetExhausted = "budget_exhausted"
)

const (
	CostUnitTokens = 1000
	CostUnitMs     = 1000
)

type GapScanBudget struct {
	ScopeKey           string
	MaxTasks           int
	MaxWallTimeMs      int
	AllowedPermissions []string
}

type GapTask struct {
	ID          string
	ScopeKey    string
	WallTimeMs  int
	Permissions []string
}

type GapRejection struct {
	TaskID   string
	ScopeKey string
	Reasons  []string
	Detail   string
}

type GapScanResult struct {
	ScopeKey        string
	Accepted        []GapTask
	Rejected        []GapRejection
	SpentTasks      int
	SpentWallTimeMs int
	Exhausted       bool
}

func (r GapScanResult) AcceptedIDs() []string {
	ids := make([]string, 0, len(r.Accepted))
	for _, task := range r.Accepted {
		ids = append(ids, task.ID)
	}
	return ids
}

func (r GapScanResult) RejectedIDs() []string {
	ids := make([]string, 0, len(r.Rejected))
	for _, rejection := range r.Rejected {
		ids = append(ids, rejection.TaskID)
	}
	return ids
}

func (r GapScanResult) ReasonOf(taskID string) []string {
	for _, rejection := range r.Rejected {
		if rejection.TaskID == taskID {
			return append([]string(nil), rejection.Reasons...)
		}
	}
	return nil
}

func normalisePermissions(permissions []string) map[string]bool {
	allowed := make(map[string]bool, len(permissions))
	for _, permission := range permissions {
		key := strings.ToLower(strings.TrimSpace(permission))
		if key == "" {
			continue
		}
		allowed[key] = true
	}
	return allowed
}

func firstOverPrivilege(permissions []string, allowed map[string]bool) string {
	for _, permission := range permissions {
		key := strings.ToLower(strings.TrimSpace(permission))
		if key == "" {
			return permission
		}
		if !allowed[key] {
			return permission
		}
	}
	return ""
}

func validateGapBudget(budget GapScanBudget) error {
	if strings.TrimSpace(budget.ScopeKey) == "" {
		return fmt.Errorf("%w: 扫描范围不能为空", ErrGapBudgetInvalid)
	}
	if budget.MaxTasks <= 0 {
		return fmt.Errorf("%w: 任务上限必须为正数，当前 %d", ErrGapBudgetInvalid, budget.MaxTasks)
	}
	if budget.MaxWallTimeMs <= 0 {
		return fmt.Errorf("%w: 墙钟上限必须为正数，当前 %d", ErrGapBudgetInvalid, budget.MaxWallTimeMs)
	}
	return nil
}

func validateGapTasks(tasks []GapTask) error {
	seen := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		id := strings.TrimSpace(task.ID)
		if id == "" {
			return fmt.Errorf("%w: 任务标识不能为空", ErrGapTaskInvalid)
		}
		if seen[id] {
			return fmt.Errorf("%w: 重复任务标识 %s", ErrGapTaskInvalid, id)
		}
		seen[id] = true
		if task.WallTimeMs < 0 {
			return fmt.Errorf("%w: 任务 %s 墙钟时间不能为负，当前 %d", ErrGapTaskInvalid, id, task.WallTimeMs)
		}
	}
	return nil
}

func ScanGapWithinScope(tasks []GapTask, budget GapScanBudget) (GapScanResult, error) {
	if err := validateGapBudget(budget); err != nil {
		return GapScanResult{}, err
	}
	if err := validateGapTasks(tasks); err != nil {
		return GapScanResult{}, err
	}
	scope := strings.TrimSpace(budget.ScopeKey)
	allowed := normalisePermissions(budget.AllowedPermissions)
	result := GapScanResult{
		ScopeKey: scope,
		Accepted: []GapTask{},
		Rejected: []GapRejection{},
	}
	for _, task := range tasks {
		id := strings.TrimSpace(task.ID)
		taskScope := strings.TrimSpace(task.ScopeKey)
		reasons := make([]string, 0, 2)
		rejected := false
		detail := ""
		if taskScope != scope {
			reasons = append(reasons, ReasonCrossScope)
			detail = fmt.Sprintf("任务范围 %q 与扫描范围 %q 不一致", taskScope, scope)
			rejected = true
		}
		if over := firstOverPrivilege(task.Permissions, allowed); over != "" {
			reasons = append(reasons, ReasonOverPrivilege)
			segment := fmt.Sprintf("任务申请越权权限 %q", over)
			if detail == "" {
				detail = segment
			} else {
				detail = detail + "；" + segment
			}
			rejected = true
		}
		if rejected {
			result.Rejected = append(result.Rejected, GapRejection{
				TaskID:   id,
				ScopeKey: taskScope,
				Reasons:  reasons,
				Detail:   detail,
			})
			continue
		}
		if result.SpentTasks >= budget.MaxTasks || result.SpentWallTimeMs+task.WallTimeMs > budget.MaxWallTimeMs {
			result.Exhausted = true
			result.Rejected = append(result.Rejected, GapRejection{
				TaskID:   id,
				ScopeKey: taskScope,
				Reasons:  []string{ReasonBudgetExhausted},
				Detail:   fmt.Sprintf("预算剩余任务 %d/%d、墙钟 %d/%d 毫秒，无法容纳该任务", result.SpentTasks, budget.MaxTasks, result.SpentWallTimeMs, budget.MaxWallTimeMs),
			})
			continue
		}
		result.Accepted = append(result.Accepted, GapTask{
			ID:          id,
			ScopeKey:    taskScope,
			WallTimeMs:  task.WallTimeMs,
			Permissions: append([]string(nil), task.Permissions...),
		})
		result.SpentTasks++
		result.SpentWallTimeMs += task.WallTimeMs
	}
	return result, nil
}

func CostUnits(cost meta.CostSample) float64 {
	return float64(cost.TotalTokens())/float64(CostUnitTokens) + float64(cost.WallTimeMs)/float64(CostUnitMs)
}

func ValidCandidatesPerCost(cost meta.CostSample, valid int) (float64, error) {
	if err := cost.Validate(); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrGapCostInvalid, err)
	}
	if valid < 0 {
		return 0, fmt.Errorf("%w: 有效候选数不能为负，当前 %d", ErrGapCostInvalid, valid)
	}
	if cost.Trials > 0 && valid > cost.Trials {
		return 0, fmt.Errorf("%w: 有效候选数 %d 超过尝试次数 %d", ErrGapCostInvalid, valid, cost.Trials)
	}
	units := CostUnits(cost)
	if units <= 0 {
		return 0, ErrGapCostZero
	}
	return float64(valid) / units, nil
}
