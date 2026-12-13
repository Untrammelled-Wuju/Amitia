package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/extension/kernel/task_runtime"

	amitialog "log"
)

const (
	defaultEvolutionSchedulerInterval = 30 * time.Second
	defaultEvolutionSchedulerBatch    = 50
	maxEvolutionSchedulerBatch        = 100
	// maxEvolutionSchedulerTickBudget 限制单次 tick 的后台工作量，避免大批量
	// campaign 步骤在同一轮里长时间占用调度与宿主资源（前台门控之外的硬时间上限）。
	maxEvolutionSchedulerTickBudget = 2 * time.Second
)

type RSIEvolutionScheduler struct {
	orch       *rsiOrchestrator
	interval   time.Duration
	batch      int
	tickBudget time.Duration
	mu         sync.Mutex
	next       time.Time

	foregroundMu   sync.Mutex
	foregroundBusy bool
}

func NewRSIEvolutionScheduler(orch *rsiOrchestrator) *RSIEvolutionScheduler {
	s := &RSIEvolutionScheduler{
		orch:     orch,
		interval: defaultEvolutionSchedulerInterval,
		batch:    defaultEvolutionSchedulerBatch,
	}
	if orch != nil && orch.CampaignRunner() != nil {
		runner := orch.CampaignRunner()
		business.RegisterForegroundPreemption(
			func() { runner.PreemptForeground(task_runtime.ForegroundReasonYields) },
			func() { runner.ReleaseForeground() },
		)
	}
	return s
}

// foregroundBlocked 记录前台状态并在上升沿/下降沿驱动 runner 的门控。业务侧的
// 持续事项 Worker 另有 250ms 监视器，保证步骤执行期间到达的前台请求也能及时让路；
// 这里的边沿检测覆盖直接调用 Tick 的路径与监视器未注册的部署形态。
func (s *RSIEvolutionScheduler) foregroundBlocked(foregroundBusy func() bool) bool {
	busy := foregroundBusy != nil && foregroundBusy()
	runner := s.orch.CampaignRunner()
	if runner == nil {
		return busy
	}
	s.foregroundMu.Lock()
	changed := s.foregroundBusy != busy
	s.foregroundBusy = busy
	s.foregroundMu.Unlock()
	if changed {
		if busy {
			runner.PreemptForeground(task_runtime.ForegroundReasonYields)
		} else {
			runner.ReleaseForeground()
		}
	}
	return busy
}

func (s *RSIEvolutionScheduler) Tick(ctx context.Context, foregroundBusy func() bool) error {
	if s == nil || s.orch == nil {
		return errors.New("rsi: evolution scheduler unavailable")
	}
	interval := s.interval
	if interval <= 0 {
		interval = defaultEvolutionSchedulerInterval
	}
	s.mu.Lock()
	now := time.Now()
	if now.Before(s.next) {
		s.mu.Unlock()
		return nil
	}
	s.next = now.Add(interval)
	s.mu.Unlock()
	return s.tickWork(ctx, foregroundBusy)
}

func (s *RSIEvolutionScheduler) tick(ctx context.Context) error {
	return s.tickWork(ctx, nil)
}

// withinTickBudget 判断本次 tick 是否仍在后台时间预算内；tickBudget<=0 时
// 回落到 maxEvolutionSchedulerTickBudget。
func (s *RSIEvolutionScheduler) withinTickBudget(startedAt time.Time) bool {
	budget := maxEvolutionSchedulerTickBudget
	if s != nil && s.tickBudget > 0 {
		budget = s.tickBudget
	}
	return time.Since(startedAt) < budget
}

func (s *RSIEvolutionScheduler) tickWork(ctx context.Context, foregroundBusy func() bool) error {
	runner := s.orch.CampaignRunner()
	if runner == nil {
		return errors.New("rsi: campaign runner unavailable")
	}
	startedAt := time.Now()
	var workErr error
	if _, err := runner.RecoverExpiredLeases(ctx, time.Now().UTC()); err != nil {
		workErr = fmt.Errorf("rsi: recover campaign leases: %w", err)
	}
	limit := s.batch
	if limit < 1 {
		limit = defaultEvolutionSchedulerBatch
	}
	if limit > maxEvolutionSchedulerBatch {
		limit = maxEvolutionSchedulerBatch
	}
	if reconciled, err := runner.ReconcileOrphanGoals(ctx, limit); err != nil {
		workErr = errors.Join(workErr, fmt.Errorf("rsi: reconcile orphan goals: %w", err))
	} else if reconciled > 0 {
		amitialog.Printf("[rsi] orphan goal reconciliation queued=%d", reconciled)
	}
	blocked := s.foregroundBlocked(foregroundBusy)
	if !blocked {
		if resumed, err := runner.ResumeForegroundYielded(ctx); err != nil {
			workErr = errors.Join(workErr, fmt.Errorf("rsi: resume foreground-yielded campaigns: %w", err))
		} else if resumed > 0 {
			amitialog.Printf("[rsi] foreground-yielded campaigns resumed=%d", resumed)
		}
	}
	if !s.orch.IsAutoEvolveEnabled() || blocked {
		return workErr
	}
	campaigns, err := runner.ListQueuedCampaigns(ctx, limit)
	if err != nil {
		return errors.Join(workErr, fmt.Errorf("rsi: list queued campaigns: %w", err))
	}
	for _, rec := range campaigns {
		if ctx.Err() != nil {
			return errors.Join(workErr, ctx.Err())
		}
		if !s.withinTickBudget(startedAt) {
			amitialog.Printf("[rsi] evolution tick budget exhausted; remaining campaigns deferred to next interval")
			return workErr
		}
		if !s.orch.IsAutoEvolveEnabled() || s.foregroundBlocked(foregroundBusy) {
			return workErr
		}
		_, stepErr := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
		if stepErr != nil {
			workErr = errors.Join(workErr, fmt.Errorf("rsi: campaign %s: %w", rec.ID, stepErr))
		}
	}
	if s.orch.IsAutoEvolveEnabled() && !s.foregroundBlocked(foregroundBusy) && s.withinTickBudget(startedAt) {
		if plan, err := runner.AutonomousResearchTick(ctx, 1); err != nil {
			workErr = errors.Join(workErr, fmt.Errorf("rsi: autonomous research: %w", err))
		} else if plan.Created > 0 || plan.Skipped > 0 {
			amitialog.Printf("[rsi] autonomous research created=%d skipped=%d", plan.Created, plan.Skipped)
			for _, decision := range plan.Decisions {
				if decision.Eligible || strings.TrimSpace(decision.Reason) == "" {
					continue
				}
				amitialog.Printf("[rsi] autonomous research skip space=%s theme=%s reason=%s", plan.SpaceID, decision.Theme.Key, decision.Reason)
			}
		}
	}
	if s.orch.IsAutoEvolveEnabled() && !s.foregroundBlocked(foregroundBusy) && s.withinTickBudget(startedAt) {
		if _, err := runner.MaintainMetaPolicy(ctx); err != nil {
			workErr = errors.Join(workErr, fmt.Errorf("rsi: maintain meta policy: %w", err))
		}
	}
	return workErr
}
