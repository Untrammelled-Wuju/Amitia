package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	defaultEvolutionSchedulerInterval = 30 * time.Second
	defaultEvolutionSchedulerBatch    = 50
	maxEvolutionSchedulerBatch        = 100
)

type RSIEvolutionScheduler struct {
	orch     *rsiOrchestrator
	interval time.Duration
	batch    int
	mu       sync.Mutex
	next     time.Time
}

func NewRSIEvolutionScheduler(orch *rsiOrchestrator) *RSIEvolutionScheduler {
	return &RSIEvolutionScheduler{
		orch:     orch,
		interval: defaultEvolutionSchedulerInterval,
		batch:    defaultEvolutionSchedulerBatch,
	}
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

func (s *RSIEvolutionScheduler) tickWork(ctx context.Context, foregroundBusy func() bool) error {
	runner := s.orch.CampaignRunner()
	if runner == nil {
		return errors.New("rsi: campaign runner unavailable")
	}
	var workErr error
	if _, err := runner.RecoverExpiredLeases(ctx, time.Now().UTC()); err != nil {
		workErr = fmt.Errorf("rsi: recover campaign leases: %w", err)
	}
	if !s.orch.IsAutoEvolveEnabled() || foregroundBusy != nil && foregroundBusy() {
		return workErr
	}
	limit := s.batch
	if limit < 1 {
		limit = defaultEvolutionSchedulerBatch
	}
	if limit > maxEvolutionSchedulerBatch {
		limit = maxEvolutionSchedulerBatch
	}
	campaigns, err := runner.ListQueuedCampaigns(ctx, limit)
	if err != nil {
		return errors.Join(workErr, fmt.Errorf("rsi: list queued campaigns: %w", err))
	}
	for _, rec := range campaigns {
		if ctx.Err() != nil {
			return errors.Join(workErr, ctx.Err())
		}
		if !s.orch.IsAutoEvolveEnabled() || foregroundBusy != nil && foregroundBusy() {
			return workErr
		}
		_, stepErr := runner.StepCampaign(ctx, rec.ID, rec.SpaceID, RSICampaignStepOptions{})
		if stepErr != nil {
			workErr = errors.Join(workErr, fmt.Errorf("rsi: campaign %s: %w", rec.ID, stepErr))
		}
	}
	return workErr
}
