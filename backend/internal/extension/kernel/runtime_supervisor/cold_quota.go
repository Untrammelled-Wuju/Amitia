package runtime_supervisor

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrQuotaExceeded      = errors.New("runtime_supervisor: extension quota exceeded")
	ErrBackgroundDeferred = errors.New("runtime_supervisor: background work deferred to foreground priority")
)

type ColdPoolConfig struct {
	MaxActiveInstances int
	IdleTimeout        time.Duration
	MaxInstancesPerExt int
	MaxQueueDepth      int
	MaxQueuePerExt     int
}

type ColdPoolManager struct {
	mu            sync.Mutex
	cfg           ColdPoolConfig
	active        map[string]time.Time
	extCounts     map[string]int
	queueDepth    int
	queueByExt    map[string]int
	fgInflight    int
	evictedTotal  int
	rejectedTotal int
}

func NewColdPoolManager(cfg ColdPoolConfig) *ColdPoolManager {
	if cfg.MaxActiveInstances <= 0 {
		cfg.MaxActiveInstances = 64
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 5 * time.Minute
	}
	if cfg.MaxInstancesPerExt <= 0 {
		cfg.MaxInstancesPerExt = 8
	}
	if cfg.MaxQueueDepth <= 0 {
		cfg.MaxQueueDepth = 256
	}
	if cfg.MaxQueuePerExt <= 0 {
		cfg.MaxQueuePerExt = 32
	}
	return &ColdPoolManager{
		cfg:        cfg,
		active:     make(map[string]time.Time),
		extCounts:  make(map[string]int),
		queueByExt: make(map[string]int),
	}
}

func (m *ColdPoolManager) TouchAndEnsureActive(extensionID, instanceID string, now time.Time) ([]string, error) {
	if m == nil {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.active[instanceID]; exists {
		m.active[instanceID] = now
		return nil, nil
	}
	if m.extCounts[extensionID] >= m.cfg.MaxInstancesPerExt {
		return nil, fmt.Errorf("%w: extension=%s active=%d limit=%d", ErrQuotaExceeded, extensionID, m.extCounts[extensionID], m.cfg.MaxInstancesPerExt)
	}
	var evicted []string
	for len(m.active) >= m.cfg.MaxActiveInstances {
		victimID := m.oldestIdleLocked(extensionID)
		if victimID == "" {
			break
		}
		delete(m.active, victimID)
		m.evictedTotal++
		evicted = append(evicted, victimID)
	}
	if len(m.active) >= m.cfg.MaxActiveInstances {
		return evicted, fmt.Errorf("%w: active pool exhausted limit=%d", ErrQuotaExceeded, m.cfg.MaxActiveInstances)
	}
	m.active[instanceID] = now
	m.extCounts[extensionID]++
	return evicted, nil
}

func (m *ColdPoolManager) oldestIdleLocked(preferExcludeExt string) string {
	type pair struct {
		id string
		ts time.Time
	}
	items := make([]pair, 0, len(m.active))
	for id, ts := range m.active {
		items = append(items, pair{id: id, ts: ts})
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].ts.Equal(items[j].ts) {
			return items[i].ts.Before(items[j].ts)
		}
		return items[i].id < items[j].id
	})
	if len(items) == 0 {
		return ""
	}
	_ = preferExcludeExt
	return items[0].id
}

func (m *ColdPoolManager) ReclaimIdle(now time.Time) []string {
	if m == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	cutoff := now.Add(-m.cfg.IdleTimeout)
	m.mu.Lock()
	defer m.mu.Unlock()
	var reclaimed []string
	for id, lastActive := range m.active {
		if lastActive.Before(cutoff) || lastActive.Equal(cutoff) {
			delete(m.active, id)
			m.evictedTotal++
			reclaimed = append(reclaimed, id)
		}
	}
	sort.Strings(reclaimed)
	return reclaimed
}

func (m *ColdPoolManager) ReleaseInstance(extensionID, instanceID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.active[instanceID]; ok {
		delete(m.active, instanceID)
		if m.extCounts[extensionID] > 0 {
			m.extCounts[extensionID]--
		}
	}
}

func (m *ColdPoolManager) TryAcquireQueue(extensionID string, isForeground bool) (func(), error) {
	if m == nil {
		return func() {}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !isForeground && m.fgInflight > 0 {
		m.rejectedTotal++
		return nil, ErrBackgroundDeferred
	}
	if m.queueDepth >= m.cfg.MaxQueueDepth {
		m.rejectedTotal++
		return nil, fmt.Errorf("%w: total queue=%d limit=%d", ErrQueueFull, m.queueDepth, m.cfg.MaxQueueDepth)
	}
	if m.queueByExt[extensionID] >= m.cfg.MaxQueuePerExt {
		m.rejectedTotal++
		return nil, fmt.Errorf("%w: extension=%s queue=%d limit=%d", ErrQuotaExceeded, extensionID, m.queueByExt[extensionID], m.cfg.MaxQueuePerExt)
	}
	m.queueDepth++
	m.queueByExt[extensionID]++
	if isForeground {
		m.fgInflight++
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.queueDepth > 0 {
				m.queueDepth--
			}
			if m.queueByExt[extensionID] > 0 {
				m.queueByExt[extensionID]--
			}
			if isForeground && m.fgInflight > 0 {
				m.fgInflight--
			}
		})
	}, nil
}

func (m *ColdPoolManager) Stats() (activeCount, evictedTotal, rejectedTotal int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active), m.evictedTotal, m.rejectedTotal
}

func (s *DefaultSupervisor) ReclaimIdleInstances(ctx context.Context, now time.Time, maxIdle time.Duration) []string {
	if s == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if maxIdle <= 0 {
		return nil
	}
	cutoff := now.Add(-maxIdle)
	s.mu.Lock()
	var victims []string
	for id, entry := range s.instances {
		if entry.actual == ActualReady && !entry.startedAt.IsZero() && entry.startedAt.Before(cutoff) {
			victims = append(victims, id)
		}
	}
	s.mu.Unlock()
	var stopped []string
	for _, id := range victims {
		if err := s.Stop(ctx, id, StopReasonDrain); err == nil {
			stopped = append(stopped, id)
		}
	}
	sort.Strings(stopped)
	return stopped
}
