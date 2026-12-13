package main

import (
	"context"
	"errors"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotiondecision "github.com/u-ai/backend/internal/promotion/decision"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	"strings"
	"time"
)

func (o *rsiOrchestrator) ObserveRuntime(ctx context.Context, req RSIObserveRequest) (RSIObserveResponse, error) {
	if o == nil {
		return RSIObserveResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIObserveResponse{}, err
	}
	scopeKey := strings.TrimSpace(req.ScopeKey)
	if scopeKey == "" {
		scopeKey = rsiScopeKeyDefault
	}
	serviceID := strings.TrimSpace(req.ServiceID)
	if serviceID == "" {
		serviceID = rsiServiceDefault
	}
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = rsiProviderDefault
	}
	hasFallback := true
	if req.HasFallback != nil {
		hasFallback = *req.HasFallback
	}
	windowSamples := make([]promotiondecision.Sample, 0, len(req.Samples))
	now := time.Now().UTC()
	for _, sample := range req.Samples {
		windowSamples = append(windowSamples, promotiondecision.Sample{
			Success:   sample.Success,
			Errored:   sample.Errored,
			Crashed:   sample.Crashed,
			LatencyMs: sample.LatencyMs,
			At:        now,
		})
	}
	report := promotiondecision.ObserveWindow(promotiondecision.WindowPlan{
		ScopeKey: scopeKey,
		Samples:  len(windowSamples),
		Duration: time.Minute,
	}, windowSamples)

	o.mu.Lock()
	baseline := o.baselineMetrics
	if req.Baseline != nil && req.Baseline.Samples > 0 {
		baseline = *req.Baseline
	}
	o.mu.Unlock()

	regPolicy := promotiondecision.RegressionPolicy{
		MinSamples:        1,
		MinSuccessRate:    0.70,
		MaxErrorRate:      0.30,
		MaxErrorRateDelta: 0.25,
		MaxP95Ratio:       3.0,
		MaxCrashes:        0,
	}
	regression, err := promotiondecision.DetectRegression(baseline, report.Metrics, regPolicy)
	if err != nil {
		return RSIObserveResponse{}, err
	}
	fusePolicy := promotionlifecycle.FusePolicy{
		Window:              10,
		MinSamples:          2,
		NoFallbackTripAfter: 2,
	}
	fuseDecision, err := promotionlifecycle.EvaluateFuse(o.breakerTable, scopeKey, serviceID, providerID, fusePolicy, req.Samples, hasFallback)
	if err != nil {
		return RSIObserveResponse{}, err
	}

	autoRolledBack := false
	var observeErr error
	if fuseDecision.Trip || regression.Detected {
		bState, bReason := o.breakerTable.State(scopeKey, serviceID, providerID)
		reason := bReason
		if reason == "" {
			reason = strings.Join(regression.Reasons, ", ")
		}
		if reason == "" {
			reason = string(fuseDecision.Reason)
		}
		if bState != promotionlifecycle.BreakerOpen {
			observeErr = o.breakerTable.Open(scopeKey, serviceID, providerID, reason)
		}
		o.mu.Lock()
		history := o.championHistory[providerID]
		if len(history) > 0 {
			_, rollbackErr := o.rollbackChampionLocked(providerID, reason, nil, false)
			observeErr = errors.Join(observeErr, rollbackErr)
			autoRolledBack = rollbackErr == nil
		}
		observeErr = errors.Join(observeErr, o.persistStateLocked())
		o.mu.Unlock()
	} else {
		o.mu.Lock()
		if report.Metrics.Samples >= 3 && report.Metrics.ErrorRate == 0 && report.Metrics.CrashCount == 0 {
			o.baselineMetrics = report.Metrics
		}
		observeErr = errors.Join(observeErr, o.persistStateLocked())
		o.mu.Unlock()
	}

	o.mu.Lock()
	rev := o.championTable.CurrentRevision()
	active, found := o.championTable.Lookup(providerID)
	o.mu.Unlock()
	var activePtr *promotioncore.Champion
	if found {
		activePtr = &active
	}
	bStateNow, bReasonNow := o.breakerTable.State(scopeKey, serviceID, providerID)
	return RSIObserveResponse{
		ScopeKey:         scopeKey,
		ServiceID:        serviceID,
		ProviderID:       providerID,
		Metrics:          report.Metrics,
		Regression:       regression,
		Fuse:             fuseDecision,
		AutoRolledBack:   autoRolledBack,
		ChampionRevision: rev,
		ActiveChampion:   activePtr,
		BreakerState: RSIBreakerRecord{
			ScopeKey:   scopeKey,
			ServiceID:  serviceID,
			ProviderID: providerID,
			State:      bStateNow,
			Reason:     bReasonNow,
			Opens:      o.breakerTable.Opens(scopeKey, serviceID, providerID),
		},
	}, observeErr
}
