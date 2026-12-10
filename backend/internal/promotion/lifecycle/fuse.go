package lifecycle

import (
	"fmt"
	"strings"
	"sync"

	"github.com/u-ai/backend/internal/promotion/core"
)

const (
	DefaultTripAfter  = 3
	DefaultWindow     = 10
	DefaultMinSamples = 1

	ReasonNoFallback     = "no_fallback_provider"
	ReasonConsecutive    = "consecutive_failures"
	ReasonBelowThreshold = "below_threshold"
	ReasonHealthy        = "healthy"
	ReasonNoSamples      = "no_samples"
)

type FusePolicy struct {
	NoFallbackTripAfter int
	Window              int
	MinSamples          int
}

type FuseDecision struct {
	Trip       bool
	Reason     string
	Threshold  int
	MinSamples int
	Window     int
	Samples    int
	Failures   int
	NoFallback bool
}

type BreakerState string

const (
	BreakerClosed BreakerState = "closed"
	BreakerOpen   BreakerState = "open"
)

type breakerCell struct {
	State  BreakerState
	Reason string
	Opens  uint64
}

type BreakerTable struct {
	cells map[string]breakerCell

	mu sync.Mutex
}

var _ core.Fuser = (*BreakerTable)(nil)

func NewBreakerTable() *BreakerTable {
	return &BreakerTable{cells: make(map[string]breakerCell)}
}

func fuseCellKey(scopeKey, serviceID, providerID string) string {
	return strings.Join([]string{
		strings.TrimSpace(scopeKey),
		strings.TrimSpace(serviceID),
		strings.TrimSpace(providerID),
	}, "\x1f")
}

func (b *BreakerTable) Open(scopeKey, serviceID, providerID, reason string) error {
	if b == nil {
		return fmt.Errorf("%w: 熔断表未初始化", core.ErrPromotionFuse)
	}
	if strings.TrimSpace(scopeKey) == "" || strings.TrimSpace(serviceID) == "" {
		return fmt.Errorf("%w: 熔断目标缺少 scope 或 service", core.ErrPromotionInput)
	}
	key := fuseCellKey(scopeKey, serviceID, providerID)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cells == nil {
		b.cells = make(map[string]breakerCell)
	}
	cell := b.cells[key]
	cell.State = BreakerOpen
	cell.Reason = strings.TrimSpace(reason)
	cell.Opens++
	b.cells[key] = cell
	return nil
}

func (b *BreakerTable) State(scopeKey, serviceID, providerID string) (BreakerState, string) {
	if b == nil {
		return BreakerClosed, ""
	}
	if strings.TrimSpace(scopeKey) == "" || strings.TrimSpace(serviceID) == "" {
		return BreakerClosed, ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	cell, ok := b.cells[fuseCellKey(scopeKey, serviceID, providerID)]
	if !ok || cell.State == "" {
		return BreakerClosed, ""
	}
	return cell.State, cell.Reason
}

func (b *BreakerTable) Opens(scopeKey, serviceID, providerID string) uint64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cells[fuseCellKey(scopeKey, serviceID, providerID)].Opens
}

func (b *BreakerTable) Reset(scopeKey, serviceID, providerID string) error {
	if b == nil {
		return fmt.Errorf("%w: 熔断表未初始化", core.ErrPromotionFuse)
	}
	if strings.TrimSpace(scopeKey) == "" || strings.TrimSpace(serviceID) == "" {
		return fmt.Errorf("%w: 熔断目标缺少 scope 或 service", core.ErrPromotionInput)
	}
	key := fuseCellKey(scopeKey, serviceID, providerID)
	b.mu.Lock()
	defer b.mu.Unlock()
	cell := b.cells[key]
	cell.State = BreakerClosed
	cell.Reason = ""
	b.cells[key] = cell
	return nil
}

func normalizeFusePolicy(policy FusePolicy) (FusePolicy, error) {
	normalized := policy
	if normalized.Window < 0 {
		return FusePolicy{}, fmt.Errorf("%w: window=%d 必须为正", core.ErrPromotionFuse, policy.Window)
	}
	if normalized.MinSamples < 0 {
		return FusePolicy{}, fmt.Errorf("%w: minSamples=%d 必须为正", core.ErrPromotionFuse, policy.MinSamples)
	}
	if normalized.NoFallbackTripAfter < 0 {
		return FusePolicy{}, fmt.Errorf("%w: tripAfter=%d 必须为正", core.ErrPromotionFuse, policy.NoFallbackTripAfter)
	}
	if normalized.Window == 0 {
		normalized.Window = DefaultWindow
	}
	if normalized.MinSamples == 0 {
		normalized.MinSamples = DefaultMinSamples
	}
	if normalized.NoFallbackTripAfter == 0 {
		normalized.NoFallbackTripAfter = DefaultTripAfter
	}
	return normalized, nil
}

func observationFailed(observation core.Observation) bool {
	return observation.Crashed || observation.Errored || !observation.Success
}

func tailObservations(observations []core.Observation, window int) []core.Observation {
	if window <= 0 || len(observations) <= window {
		return observations
	}
	return observations[len(observations)-window:]
}

func tailFailures(windowObservations []core.Observation) int {
	failures := 0
	for index := len(windowObservations) - 1; index >= 0; index-- {
		if !observationFailed(windowObservations[index]) {
			break
		}
		failures++
	}
	return failures
}

func DecideFuse(policy FusePolicy, observations []core.Observation, hasFallback bool) (FuseDecision, error) {
	normalized, err := normalizeFusePolicy(policy)
	if err != nil {
		return FuseDecision{}, err
	}
	threshold := normalized.NoFallbackTripAfter
	minSamples := normalized.MinSamples
	if !hasFallback {
		threshold = 1
		minSamples = 1
	}
	window := tailObservations(observations, normalized.Window)
	decision := FuseDecision{
		Threshold:  threshold,
		MinSamples: minSamples,
		Window:     normalized.Window,
		Samples:    len(window),
		Failures:   tailFailures(window),
		NoFallback: !hasFallback,
	}
	switch {
	case len(window) == 0:
		decision.Reason = ReasonNoSamples
	case decision.Failures >= threshold && decision.Samples >= minSamples:
		decision.Trip = true
		if hasFallback {
			decision.Reason = ReasonConsecutive
		} else {
			decision.Reason = ReasonNoFallback
		}
	case decision.Failures > 0:
		decision.Reason = ReasonBelowThreshold
	default:
		decision.Reason = ReasonHealthy
	}
	return decision, nil
}

func EvaluateFuse(table *BreakerTable, scopeKey, serviceID, providerID string, policy FusePolicy, observations []core.Observation, hasFallback bool) (FuseDecision, error) {
	if table == nil {
		return FuseDecision{}, fmt.Errorf("%w: 熔断表未初始化", core.ErrPromotionFuse)
	}
	decision, err := DecideFuse(policy, observations, hasFallback)
	if err != nil {
		return FuseDecision{}, err
	}
	if !decision.Trip {
		return decision, nil
	}
	if err := table.Open(scopeKey, serviceID, providerID, decision.Reason); err != nil {
		return decision, fmt.Errorf("%w: 打开熔断失败: %w", core.ErrPromotionFuse, err)
	}
	return decision, nil
}

// FuseCell is a stable snapshot of one breaker cell.
type FuseCell struct {
	ScopeKey   string
	ServiceID  string
	ProviderID string
	State      BreakerState
	Reason     string
	Opens      uint64
}

// Cells returns a copy of every recorded breaker cell. It is the single
// in-memory representation consumers should read from; mirrors are removed.
func (b *BreakerTable) Cells() []FuseCell {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]FuseCell, 0, len(b.cells))
	for key, cell := range b.cells {
		parts := strings.SplitN(key, "\x1f", 3)
		scopeKey, serviceID, providerID := "", "", ""
		if len(parts) > 0 {
			scopeKey = parts[0]
		}
		if len(parts) > 1 {
			serviceID = parts[1]
		}
		if len(parts) > 2 {
			providerID = parts[2]
		}
		out = append(out, FuseCell{
			ScopeKey:   scopeKey,
			ServiceID:  serviceID,
			ProviderID: providerID,
			State:      cell.State,
			Reason:     cell.Reason,
			Opens:      cell.Opens,
		})
	}
	return out
}

// Restore rebinds persisted breaker cells (both open and closed-with-opens)
// into the table. Identity must be complete; the operation is idempotent.
func (b *BreakerTable) Restore(cells []FuseCell) error {
	if b == nil {
		return fmt.Errorf("breaker table is nil")
	}
	normalized := make([]FuseCell, 0, len(cells))
	for _, cell := range cells {
		if strings.TrimSpace(cell.ScopeKey) == "" || strings.TrimSpace(cell.ServiceID) == "" || strings.TrimSpace(cell.ProviderID) == "" {
			return fmt.Errorf("breaker cell identity incomplete: %+v", cell)
		}
		normalized = append(normalized, cell)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, cell := range normalized {
		key := cell.ScopeKey + "\x1f" + cell.ServiceID + "\x1f" + cell.ProviderID
		b.cells[key] = breakerCell{State: cell.State, Reason: cell.Reason, Opens: cell.Opens}
	}
	return nil
}
