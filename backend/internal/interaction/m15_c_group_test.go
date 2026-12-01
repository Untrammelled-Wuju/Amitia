//go:build rsi_evolve

package interaction

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const m15ControllerSourcePath = "evolution_controller.go"

const m15StopSourcePath = "evolution_stop.go"

func m15TestNow() time.Time {
	return time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
}

func m15TestBudget() EvolutionBudget {
	return EvolutionBudget{
		Limit:                  4,
		MaxAttempts:            3,
		MaxConsecutiveFailures: 2,
		AutoAbandonAfter:       20 * time.Minute,
	}
}

func TestM15C06ConsumeTracksRemaining(t *testing.T) {
	budget := m15TestBudget()
	if err := budget.Consume(1); err != nil {
		t.Fatalf("首次消耗失败: %v", err)
	}
	if err := budget.Consume(2); err != nil {
		t.Fatalf("二次消耗失败: %v", err)
	}
	if budget.Used != 3 || budget.Remaining() != 1 || budget.Exhausted() {
		t.Fatalf("预算计数异常: used=%d remaining=%d exhausted=%v", budget.Used, budget.Remaining(), budget.Exhausted())
	}
	if err := budget.BeginAttempt(); err != nil {
		t.Fatalf("首次尝试失败: %v", err)
	}
	if err := budget.BeginAttempt(); err != nil {
		t.Fatalf("二次尝试失败: %v", err)
	}
	if budget.Attempts() != 2 || budget.AttemptsLeft() != 1 || budget.AttemptsExhausted() {
		t.Fatalf("尝试计数异常: attempts=%d left=%d exhausted=%v", budget.Attempts(), budget.AttemptsLeft(), budget.AttemptsExhausted())
	}
}

func TestM15C06ConsumeRejectsOverdraft(t *testing.T) {
	budget := m15TestBudget()
	if err := budget.Consume(0); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("零消耗应当报错: %v", err)
	}
	if err := budget.Consume(-1); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("负消耗应当报错: %v", err)
	}
	if err := budget.Consume(5); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("超额消耗应当报错: %v", err)
	}
	if budget.Used != 0 {
		t.Fatalf("超额消耗不得写入 used=%d", budget.Used)
	}
	if err := budget.Consume(4); err != nil {
		t.Fatalf("恰好用满应当成功: %v", err)
	}
	if !budget.Exhausted() || budget.Remaining() != 0 {
		t.Fatalf("用满后未判定耗尽: used=%d", budget.Used)
	}
	if err := budget.Consume(1); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("耗尽后再消耗应当报错: %v", err)
	}
}

func TestM15C06RejectsInvalidParams(t *testing.T) {
	cases := map[string]EvolutionBudget{
		"limit":       {Limit: 0, MaxAttempts: 1, MaxConsecutiveFailures: 1, AutoAbandonAfter: time.Minute},
		"used":        {Limit: 1, Used: 2, MaxAttempts: 1, MaxConsecutiveFailures: 1, AutoAbandonAfter: time.Minute},
		"attempts":    {Limit: 1, MaxAttempts: 0, MaxConsecutiveFailures: 1, AutoAbandonAfter: time.Minute},
		"failures":    {Limit: 1, MaxAttempts: 1, MaxConsecutiveFailures: 0, AutoAbandonAfter: time.Minute},
		"abandon":     {Limit: 1, MaxAttempts: 1, MaxConsecutiveFailures: 1, AutoAbandonAfter: 0},
		"negativeUse": {Limit: 1, Used: -1, MaxAttempts: 1, MaxConsecutiveFailures: 1, AutoAbandonAfter: time.Minute},
	}
	for name, budget := range cases {
		if err := budget.Validate(); !errors.Is(err, ErrEvolutionBudget) {
			t.Fatalf("非法预算 %s 未报错: %v", name, err)
		}
		broken := budget
		if err := broken.Consume(1); !errors.Is(err, ErrEvolutionBudget) {
			t.Fatalf("非法预算 %s 消耗未报错: %v", name, err)
		}
	}
	if err := m15TestBudget().Validate(); err != nil {
		t.Fatalf("合法预算被拒绝: %v", err)
	}
}

func TestM15C06ExhaustedBudgetStopsWithDeadline(t *testing.T) {
	budget := m15TestBudget()
	if err := budget.Consume(4); err != nil {
		t.Fatalf("用满预算失败: %v", err)
	}
	cause := budget.Consume(1)
	if !errors.Is(cause, ErrEvolutionBudget) {
		t.Fatalf("超额消耗应报预算错误: %v", cause)
	}
	decision := DecideEvolutionBudgetStop(cause, budget)
	if !decision.Stop || decision.Retryable {
		t.Fatalf("预算耗尽必须停止且不可重试: %+v", decision)
	}
	if decision.Reason != EvolutionBudgetReasonExhausted {
		t.Fatalf("停止原因异常: %s", decision.Reason)
	}
	if decision.Deadline != budget.AutoAbandonAfter {
		t.Fatalf("停止期限异常: %s", decision.Deadline)
	}
	if err := decision.Validate(); err != nil {
		t.Fatalf("停止决策缺少期限或非法: %v", err)
	}
	now := m15TestNow()
	if !decision.DeadlineAt(now).Equal(now.Add(budget.AutoAbandonAfter)) {
		t.Fatalf("期限落点异常: %s", decision.DeadlineAt(now))
	}
	withoutError := DecideEvolutionBudgetStop(nil, budget)
	if !withoutError.Stop || withoutError.Deadline <= 0 {
		t.Fatalf("预算用满即使无错误也必须带期限停止: %+v", withoutError)
	}
}

func TestM15C06ConsecutiveFailuresStopNotRetryable(t *testing.T) {
	budget := m15TestBudget()
	if err := budget.RecordSuccess(); err != nil {
		t.Fatalf("记录成功失败: %v", err)
	}
	if err := budget.RecordFailure(); err != nil {
		t.Fatalf("记录失败异常: %v", err)
	}
	healthy := DecideEvolutionBudgetStop(errors.New("临时子进程退出"), budget)
	if !healthy.Retryable || healthy.Stop {
		t.Fatalf("单次失败应当可重试: %+v", healthy)
	}
	if err := budget.RecordFailure(); err != nil {
		t.Fatalf("记录失败异常: %v", err)
	}
	if budget.ConsecutiveFailures() != 2 {
		t.Fatalf("连续失败计数异常: %d", budget.ConsecutiveFailures())
	}
	decision := DecideEvolutionBudgetStop(errors.New("临时子进程退出"), budget)
	if !decision.Stop || decision.Retryable {
		t.Fatalf("连续失败达阈值必须停止且不可重试: %+v", decision)
	}
	if decision.Reason != EvolutionBudgetReasonConsecutiveFailures || decision.Deadline <= 0 {
		t.Fatalf("连续失败停止原因或期限异常: %+v", decision)
	}
	if err := decision.Validate(); err != nil {
		t.Fatalf("连续失败停止决策非法: %v", err)
	}
	if err := budget.RecordSuccess(); err != nil {
		t.Fatalf("记录成功失败: %v", err)
	}
	if budget.ConsecutiveFailures() != 0 {
		t.Fatalf("成功未重置连续失败: %d", budget.ConsecutiveFailures())
	}
	if resumed := DecideEvolutionBudgetStop(nil, budget); resumed.Stop {
		t.Fatalf("重置后不应停止: %+v", resumed)
	}
}

func TestM15C06EffectUncertainNeverRetried(t *testing.T) {
	budget := m15TestBudget()
	cause := fmt.Errorf("工具调用结果未知: %w", ErrEvolutionEffectUncertain)
	decision := DecideEvolutionBudgetStop(cause, budget)
	if decision.Retryable {
		t.Fatalf("效果不确定不得自动重试: %+v", decision)
	}
	if decision.Stop {
		t.Fatalf("效果不确定应等待人工确认而非停止: %+v", decision)
	}
	if decision.Reason != EvolutionBudgetReasonEffectUncertain || decision.Deadline != 0 {
		t.Fatalf("效果不确定决策异常: %+v", decision)
	}
	if err := decision.Validate(); err != nil {
		t.Fatalf("效果不确定决策非法: %v", err)
	}
	if !errors.Is(cause, ErrEvolutionEffectUncertain) {
		t.Fatalf("效果不确定错误链断裂: %v", cause)
	}
	failed := m15TestBudget()
	if err := failed.RecordFailure(); err != nil {
		t.Fatalf("记录失败异常: %v", err)
	}
	if err := failed.RecordFailure(); err != nil {
		t.Fatalf("记录失败异常: %v", err)
	}
	stopped := DecideEvolutionBudgetStop(cause, failed)
	if stopped.Retryable {
		t.Fatalf("效果不确定叠加连续失败仍不得重试: %+v", stopped)
	}
	if !stopped.Stop || stopped.Deadline <= 0 {
		t.Fatalf("连续失败阈值必须触发带期限停止: %+v", stopped)
	}
}

func TestM15C06AttemptCapStopsEvolution(t *testing.T) {
	budget := m15TestBudget()
	for i := 0; i < budget.MaxAttempts; i++ {
		if err := budget.BeginAttempt(); err != nil {
			t.Fatalf("第 %d 次尝试失败: %v", i+1, err)
		}
	}
	over := budget.BeginAttempt()
	if !errors.Is(over, ErrEvolutionBudget) {
		t.Fatalf("超过尝试上限应当报错: %v", over)
	}
	decision := DecideEvolutionBudgetStop(over, budget)
	if !decision.Stop || decision.Retryable || decision.Reason != EvolutionBudgetReasonAttemptsExhausted {
		t.Fatalf("尝试上限必须停止: %+v", decision)
	}
	if decision.Deadline <= 0 {
		t.Fatalf("尝试上限停止缺少期限: %s", decision.Deadline)
	}
}

func TestM15C06StopDecisionValidateRejectsMissingDeadline(t *testing.T) {
	missing := StopDecision{Stop: true, Reason: EvolutionBudgetReasonExhausted}
	if err := missing.Validate(); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("无期限停止应被拒绝: %v", err)
	}
	retryable := StopDecision{Stop: true, Retryable: true, Reason: EvolutionBudgetReasonExhausted, Deadline: time.Minute}
	if err := retryable.Validate(); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("停止同时可重试应被拒绝: %v", err)
	}
	reasonless := StopDecision{Stop: true, Deadline: time.Minute}
	if err := reasonless.Validate(); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("无原因决策应被拒绝: %v", err)
	}
	stray := StopDecision{Reason: EvolutionBudgetReasonOK, Deadline: time.Minute}
	if err := stray.Validate(); !errors.Is(err, ErrEvolutionBudget) {
		t.Fatalf("未停止却带期限应被拒绝: %v", err)
	}
	valid := StopDecision{Stop: true, Reason: EvolutionBudgetReasonExhausted, Deadline: time.Minute}
	if err := valid.Validate(); err != nil {
		t.Fatalf("合法停止决策被拒绝: %v", err)
	}
	if !valid.DeadlineAt(m15TestNow()).Equal(m15TestNow().Add(time.Minute)) {
		t.Fatalf("期限落点异常: %s", valid.DeadlineAt(m15TestNow()))
	}
	if !(StopDecision{Reason: EvolutionBudgetReasonOK}).DeadlineAt(m15TestNow()).IsZero() {
		t.Fatalf("未停止不应给出期限落点")
	}
	invalid := DecideEvolutionBudgetStop(nil, EvolutionBudget{Limit: -1})
	if !invalid.Stop || invalid.Retryable || invalid.Reason != EvolutionBudgetReasonInvalid {
		t.Fatalf("非法预算必须保守停止: %+v", invalid)
	}
	if err := invalid.Validate(); err != nil {
		t.Fatalf("非法预算的保守停止决策必须自身合法: %v", err)
	}
}

func m15ControllerTrace(t *testing.T) map[string]any {
	t.Helper()
	now := m15TestNow()
	controller := EvolutionController{State: EvolutionControllerIdle}
	steps := make([]map[string]any, 0, 6)
	ticks := 0
	advances := 0
	duplicates := 0
	recoveries := 0
	monotonic := true
	apply := func(tick EvolutionTick, at time.Time) TickPlan {
		plan, err := PlanEvolutionTick(controller, tick, at)
		if err != nil {
			t.Fatalf("tick %s 失败: %v", tick.TickID, err)
		}
		if err := plan.Validate(); err != nil {
			t.Fatalf("tick %s 计划非法: %v", tick.TickID, err)
		}
		next, err := ApplyTickPlan(controller, plan, at)
		if err != nil {
			t.Fatalf("tick %s 应用失败: %v", tick.TickID, err)
		}
		if next.Revision < controller.Revision {
			monotonic = false
		}
		controller = next
		ticks++
		if plan.Advanced {
			advances++
		}
		if plan.Reason == EvolutionControllerReasonDuplicateTick {
			duplicates++
		}
		if plan.Recovered {
			recoveries++
		}
		steps = append(steps, map[string]any{
			"tick":     tick.TickID,
			"state":    string(plan.State),
			"revision": plan.Revision,
			"reason":   plan.Reason,
			"advanced": plan.Advanced,
		})
		return plan
	}
	first := apply(EvolutionTick{TickID: "tick-1", LeaseTTL: time.Minute}, now)
	repeat := apply(EvolutionTick{TickID: "tick-1", LeaseTTL: time.Minute}, now.Add(time.Second))
	idempotent := !repeat.Advanced && repeat.Revision == first.Revision && repeat.Reason == EvolutionControllerReasonDuplicateTick
	progress := apply(EvolutionTick{TickID: "tick-2", LeaseTTL: time.Minute}, now.Add(10*time.Second))
	expired := apply(EvolutionTick{TickID: "tick-3", LeaseTTL: time.Minute}, now.Add(5*time.Minute))
	leaseExpiry := expired.State == EvolutionControllerNeedsRecovery && expired.Recovered && !expired.LeaseExpiresAt.After(time.Time{})
	resumed := apply(EvolutionTick{TickID: "tick-4", LeaseTTL: 2 * time.Minute, Recover: true}, now.Add(6*time.Minute))
	liveSnapshot := ControllerSnapshot{State: EvolutionControllerRunning, Revision: 7, LeaseExpiresAt: now.Add(5 * time.Minute), LastTickAt: now}
	kept, changed, err := RecoverControllerState(liveSnapshot, now)
	if err != nil {
		t.Fatalf("未过期快照恢复失败: %v", err)
	}
	liveKept := !changed && kept.State == EvolutionControllerRunning && kept.Revision == 7
	staleSnapshot := liveSnapshot
	staleSnapshot.LeaseExpiresAt = now.Add(-time.Minute)
	stale, changed, err := RecoverControllerState(staleSnapshot, now)
	if err != nil {
		t.Fatalf("过期快照恢复失败: %v", err)
	}
	staleRecovered := changed && stale.State == EvolutionControllerNeedsRecovery && stale.Revision == 8 && stale.LeaseExpiresAt.IsZero()
	return map[string]any{
		"ticks":                    ticks,
		"advances":                 advances,
		"duplicates":               duplicates,
		"recoveries":               recoveries,
		"revisionMonotonic":        monotonic,
		"idempotent":               idempotent,
		"leaseExpiryDetected":      leaseExpiry,
		"resumedFromNeedsRecovery": resumed.State == EvolutionControllerRunning && resumed.Recovered,
		"restartRecovered":         staleRecovered,
		"liveLeaseKept":            liveKept,
		"progressRenewed":          progress.State == EvolutionControllerRunning && progress.LeaseExpiresAt.After(now.Add(10*time.Second)),
		"finalState":               string(controller.State),
		"finalRevision":            controller.Revision,
		"steps":                    steps,
	}
}

func TestM15C08TickAdvancesOnce(t *testing.T) {
	trace := m15ControllerTrace(t)
	if trace["finalState"] != string(EvolutionControllerRunning) {
		t.Fatalf("终态异常: %v", trace["finalState"])
	}
	if trace["ticks"] != 5 || trace["advances"] != 4 || trace["duplicates"] != 1 || trace["recoveries"] != 2 {
		t.Fatalf("tick 计数异常: ticks=%v advances=%v duplicates=%v recoveries=%v", trace["ticks"], trace["advances"], trace["duplicates"], trace["recoveries"])
	}
	encoded, err := json.Marshal(trace)
	if err != nil {
		t.Fatalf("序列化控制器证据失败: %v", err)
	}
	if !json.Valid(encoded) {
		t.Fatalf("控制器证据不是合法 JSON: %s", encoded)
	}
	fmt.Printf("m15-s08-controller %s\n", encoded)
}

func TestM15C08RepeatedTickIsIdempotent(t *testing.T) {
	trace := m15ControllerTrace(t)
	if trace["idempotent"] != true {
		t.Fatalf("重复 tick 未幂等")
	}
	now := m15TestNow()
	controller := EvolutionController{State: EvolutionControllerIdle}
	plan, err := PlanEvolutionTick(controller, EvolutionTick{TickID: "tick-a", LeaseTTL: time.Minute}, now)
	if err != nil {
		t.Fatalf("首次 tick 失败: %v", err)
	}
	next, err := ApplyTickPlan(controller, plan, now)
	if err != nil {
		t.Fatalf("首次 tick 应用失败: %v", err)
	}
	if next.State != EvolutionControllerRunning || next.Revision != 1 || next.LastTickID != "tick-a" {
		t.Fatalf("首次 tick 未推进: %+v", next)
	}
	again, err := PlanEvolutionTick(next, EvolutionTick{TickID: "tick-a", LeaseTTL: time.Minute}, now.Add(time.Second))
	if err != nil {
		t.Fatalf("重复 tick 失败: %v", err)
	}
	if again.Advanced || again.Revision != next.Revision || again.Reason != EvolutionControllerReasonDuplicateTick {
		t.Fatalf("重复 tick 重复推进: %+v", again)
	}
	twice, err := ApplyTickPlan(next, again, now.Add(time.Second))
	if err != nil {
		t.Fatalf("重复 tick 应用失败: %v", err)
	}
	if twice != next {
		t.Fatalf("重复 tick 改动了控制器: %+v vs %+v", twice, next)
	}
}

func TestM15C08LeaseExpiryDemandsRecovery(t *testing.T) {
	trace := m15ControllerTrace(t)
	if trace["leaseExpiryDetected"] != true {
		t.Fatalf("租约过期未判定 needs_recovery")
	}
	now := m15TestNow()
	controller := EvolutionController{State: EvolutionControllerRunning, Revision: 4, LeaseExpiresAt: now.Add(time.Second), LastTickID: "tick-old", LastTickAt: now}
	if _, err := PlanEvolutionTick(controller, EvolutionTick{TickID: "tick-missing-lease", LeaseTTL: time.Minute}, now); err != nil {
		t.Fatalf("未过期租约 tick 失败: %v", err)
	}
	broken := controller
	broken.LeaseExpiresAt = time.Time{}
	if _, err := PlanEvolutionTick(broken, EvolutionTick{TickID: "tick-no-lease", LeaseTTL: time.Minute}, now); !errors.Is(err, ErrEvolutionController) {
		t.Fatalf("running 缺少租约应报错: %v", err)
	}
	if _, err := PlanEvolutionTick(EvolutionController{State: "unknown"}, EvolutionTick{TickID: "tick-x", LeaseTTL: time.Minute}, now); !errors.Is(err, ErrEvolutionController) {
		t.Fatalf("未知控制状态应报错: %v", err)
	}
	if _, err := PlanEvolutionTick(controller, EvolutionTick{TickID: "  ", LeaseTTL: time.Minute}, now); !errors.Is(err, ErrEvolutionController) {
		t.Fatalf("空 tick 编号应报错: %v", err)
	}
	if _, err := PlanEvolutionTick(controller, EvolutionTick{TickID: "tick-zero-time", LeaseTTL: time.Minute}, time.Time{}); !errors.Is(err, ErrEvolutionController) {
		t.Fatalf("零基准时间应报错: %v", err)
	}
}

func TestM15C08RestartRecoversFromNeedsRecovery(t *testing.T) {
	trace := m15ControllerTrace(t)
	if trace["restartRecovered"] != true {
		t.Fatalf("重启未从 needs_recovery 恢复")
	}
	if trace["resumedFromNeedsRecovery"] != true {
		t.Fatalf("needs_recovery 未被恢复 tick 拉起")
	}
	now := m15TestNow()
	blocked := EvolutionController{State: EvolutionControllerNeedsRecovery, Revision: 3, LastTickID: "tick-3", LastTickAt: now}
	plan, err := PlanEvolutionTick(blocked, EvolutionTick{TickID: "tick-5", LeaseTTL: time.Minute}, now)
	if err != nil {
		t.Fatalf("needs_recovery tick 失败: %v", err)
	}
	if plan.Advanced || plan.State != EvolutionControllerNeedsRecovery || plan.Reason != EvolutionControllerReasonNeedsRecovery {
		t.Fatalf("未带恢复标记不得推进: %+v", plan)
	}
	recovered, err := PlanEvolutionTick(blocked, EvolutionTick{TickID: "tick-6", LeaseTTL: time.Minute, Recover: true}, now)
	if err != nil {
		t.Fatalf("恢复 tick 失败: %v", err)
	}
	if !recovered.Advanced || !recovered.Recovered || recovered.State != EvolutionControllerRunning || recovered.Revision != 4 {
		t.Fatalf("恢复 tick 未拉起运行: %+v", recovered)
	}
	terminal := EvolutionController{State: EvolutionControllerStopped, Revision: 9, LastTickID: "tick-9"}
	frozen, err := PlanEvolutionTick(terminal, EvolutionTick{TickID: "tick-10", LeaseTTL: time.Minute}, now)
	if err != nil {
		t.Fatalf("终态 tick 失败: %v", err)
	}
	if frozen.Advanced || frozen.State != EvolutionControllerStopped || frozen.Reason != EvolutionControllerReasonTerminal {
		t.Fatalf("终态必须短路: %+v", frozen)
	}
}

func TestM15C08LiveLeaseKeepsState(t *testing.T) {
	trace := m15ControllerTrace(t)
	if trace["liveLeaseKept"] != true {
		t.Fatalf("未过期租约未沿用状态")
	}
	if trace["progressRenewed"] != true {
		t.Fatalf("运行 tick 未续租")
	}
	now := m15TestNow()
	snapshot := ControllerSnapshot{State: EvolutionControllerPaused, Revision: 2, LastTickAt: now}
	kept, changed, err := RecoverControllerState(snapshot, now)
	if err != nil {
		t.Fatalf("暂停快照恢复失败: %v", err)
	}
	if changed || kept != snapshot {
		t.Fatalf("暂停快照不得变动: %+v", kept)
	}
	broken := ControllerSnapshot{State: EvolutionControllerRunning, Revision: 1}
	if _, _, err := RecoverControllerState(broken, now); !errors.Is(err, ErrEvolutionController) {
		t.Fatalf("running 快照缺少租约应报错: %v", err)
	}
	if _, _, err := RecoverControllerState(snapshot, time.Time{}); !errors.Is(err, ErrEvolutionController) {
		t.Fatalf("零基准时间应报错: %v", err)
	}
}

func TestM15C08ControllerSourceHasNoGoroutine(t *testing.T) {
	body, err := os.ReadFile(m15ControllerSourcePath)
	if err != nil {
		t.Fatalf("读取控制器源码失败: %v", err)
	}
	source := string(body)
	if !strings.HasPrefix(source, "//go:build rsi_evolve") {
		t.Fatalf("控制器必须放在 rsi_evolve 构建标签内")
	}
	for _, forbidden := range []string{"make(chan", "time.After(", "sync."} {
		if strings.Contains(source, forbidden) {
			t.Fatalf("控制器不得包含 %s", forbidden)
		}
	}
	for _, pattern := range []string{"go" + `\s+func\(`, "Auto" + "Migrate"} {
		if regexp.MustCompile(pattern).MatchString(source) {
			t.Fatalf("控制器不得包含 %s", pattern)
		}
	}
	if !strings.Contains(source, "PlanEvolutionTick") || !strings.Contains(source, "RecoverControllerState") {
		t.Fatalf("控制器缺少核心纯函数")
	}
}

func TestM15C08ServicesSourceHasNoController(t *testing.T) {
	body := m15ReadServicesSource(t)
	for _, forbidden := range []string{"PlanEvolutionTick", "RecoverControllerState", "RunEvolutionLoop"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("生产装配不得包含 %s", forbidden)
		}
	}
}

func m15StopMachineStates() []StopState {
	return []StopState{StopStateRunning, StopStateStopping, StopStateStopped, StopStateBudgetLimited, StopStateCancelled}
}

func TestM15C11StopStatesKnownAndTerminal(t *testing.T) {
	states := m15StopMachineStates()
	if len(states) != StopStateCount {
		t.Fatalf("停止状态数量异常: %d", len(states))
	}
	terminal := 0
	for _, state := range states {
		if !StopStateKnown(state) {
			t.Fatalf("停止状态未登记: %s", state)
		}
		if StopStateTerminal(state) {
			terminal++
		}
	}
	if terminal != 3 {
		t.Fatalf("终态数量异常: %d", terminal)
	}
	if StopStateKnown("paused") {
		t.Fatalf("候选状态机状态混入停止状态机")
	}
	if StopStateTerminal(StopStateStopping) {
		t.Fatalf("stopping 不得被视为终态")
	}
}

func TestM15C11CancelFromLiveStateReachesCancelled(t *testing.T) {
	signal := StopSignal{Kind: StopSignalKindCancel, Reason: "用户取消"}
	for _, state := range []StopState{StopStateRunning, StopStateStopping} {
		next, changed, err := ApplyStopSignal(state, signal)
		if err != nil {
			t.Fatalf("%s 取消失败: %v", state, err)
		}
		if next != StopStateCancelled || !changed {
			t.Fatalf("%s 未取消: %s changed=%v", state, next, changed)
		}
	}
	again, changed, err := ApplyStopSignal(StopStateCancelled, signal)
	if err != nil {
		t.Fatalf("重复取消失败: %v", err)
	}
	if again != StopStateCancelled || changed {
		t.Fatalf("重复取消必须幂等: %s changed=%v", again, changed)
	}
}

func TestM15C11StopOnlyMovesRunningToStopping(t *testing.T) {
	signal := StopSignal{Kind: StopSignalKindStop, Reason: "预算将尽，优雅停止"}
	next, changed, err := ApplyStopSignal(StopStateRunning, signal)
	if err != nil {
		t.Fatalf("running 停止失败: %v", err)
	}
	if next != StopStateStopping || !changed {
		t.Fatalf("running 未进入 stopping: %s changed=%v", next, changed)
	}
	same, changed, err := ApplyStopSignal(StopStateStopping, signal)
	if err != nil {
		t.Fatalf("stopping 停止失败: %v", err)
	}
	if same != StopStateStopping || changed {
		t.Fatalf("stopping 停止必须幂等: %s changed=%v", same, changed)
	}
	if _, _, err := ApplyStopSignal(StopStateStopped, StopSignal{Kind: StopSignalKindStop, Reason: "重复停止"}); err != nil {
		t.Fatalf("终态停止必须短路: %v", err)
	}
}

func TestM15C11BudgetSignalLimitsIdempotently(t *testing.T) {
	signal := StopSignal{Kind: StopSignalKindBudget, Reason: "进化预算耗尽"}
	for _, state := range []StopState{StopStateRunning, StopStateStopping} {
		next, changed, err := ApplyStopSignal(state, signal)
		if err != nil {
			t.Fatalf("%s 预算限制失败: %v", state, err)
		}
		if next != StopStateBudgetLimited || !changed {
			t.Fatalf("%s 未预算限制: %s changed=%v", state, next, changed)
		}
	}
	again, changed, err := ApplyStopSignal(StopStateBudgetLimited, signal)
	if err != nil {
		t.Fatalf("重复预算限制失败: %v", err)
	}
	if again != StopStateBudgetLimited || changed {
		t.Fatalf("重复预算限制必须幂等: %s changed=%v", again, changed)
	}
}

func TestM15C11TerminalStatesShortCircuit(t *testing.T) {
	signals := []StopSignal{
		{Kind: StopSignalKindCancel, Reason: "取消"},
		{Kind: StopSignalKindStop, Reason: "停止"},
		{Kind: StopSignalKindBudget, Reason: "预算"},
	}
	terminals := []StopState{StopStateStopped, StopStateBudgetLimited, StopStateCancelled}
	for _, state := range terminals {
		for _, signal := range signals {
			next, changed, err := ApplyStopSignal(state, signal)
			if err != nil {
				t.Fatalf("终态 %s 收到 %s 失败: %v", state, signal.Kind, err)
			}
			if next != state || changed {
				t.Fatalf("终态 %s 被 %s 改动: %s changed=%v", state, signal.Kind, next, changed)
			}
		}
	}
}

func TestM15C11InvalidSignalRejected(t *testing.T) {
	if _, _, err := ApplyStopSignal(StopStateRunning, StopSignal{Kind: "pause", Reason: "暂停"}); !errors.Is(err, ErrEvolutionStopSignal) {
		t.Fatalf("未知信号类型应报错: %v", err)
	}
	if _, _, err := ApplyStopSignal(StopStateRunning, StopSignal{Kind: StopSignalKindStop, Reason: "  "}); !errors.Is(err, ErrEvolutionStopSignal) {
		t.Fatalf("缺少原因应报错: %v", err)
	}
	if _, _, err := ApplyStopSignal("queued", StopSignal{Kind: StopSignalKindStop, Reason: "停止"}); !errors.Is(err, ErrEvolutionStopSignal) {
		t.Fatalf("未知停止状态应报错: %v", err)
	}
	if StopSignalKnown("abort") {
		t.Fatalf("未登记信号被接受")
	}
	if err := (StopSignal{Kind: StopSignalKindCancel, Reason: "取消"}).Validate(); err != nil {
		t.Fatalf("合法信号被拒绝: %v", err)
	}
}

func TestM15C11StopMachineIndependentOfCandidateStates(t *testing.T) {
	body, err := os.ReadFile(m15StopSourcePath)
	if err != nil {
		t.Fatalf("读取停止状态机源码失败: %v", err)
	}
	source := string(body)
	if !strings.HasPrefix(source, "//go:build rsi_evolve") {
		t.Fatalf("停止状态机必须放在 rsi_evolve 构建标签内")
	}
	for _, forbidden := range []string{"EvolutionState", "EvolutionStateTerminal", "InteractionStatus", "EvolutionProposal", "EvolutionCandidate"} {
		if strings.Contains(source, forbidden) {
			t.Fatalf("停止状态机不得复用候选状态机符号 %s", forbidden)
		}
	}
	for _, state := range m15StopMachineStates() {
		if EvolutionStateKnown(EvolutionState(state)) {
			t.Fatalf("停止状态 %s 与候选状态重名", state)
		}
	}
	if StopStateTerminal(StopState("proposed")) || StopStateTerminal(StopState("snapshot")) {
		t.Fatalf("候选终态被误判为停止终态")
	}
}
