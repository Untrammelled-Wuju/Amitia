package runtime_supervisor

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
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
	owner         map[string]string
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
		owner:      make(map[string]string),
		extCounts:  make(map[string]int),
		queueByExt: make(map[string]int),
	}
}

// ReserveActive 在不淘汰既有宿主的前提下登记活跃实例。池已满或该扩展已达
// 上限时返回 ErrQuotaExceeded，由调用方先回收空闲宿主后重试；宿主只会被
// 空闲回收或显式停止释放，不会因为新插件激活而被静默挤掉。
func (m *ColdPoolManager) ReserveActive(extensionID, instanceID string, now time.Time) error {
	if m == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.active[instanceID]; exists {
		m.active[instanceID] = now
		return nil
	}
	if m.extCounts[extensionID] >= m.cfg.MaxInstancesPerExt {
		return fmt.Errorf("%w: extension=%s active=%d limit=%d", ErrQuotaExceeded, extensionID, m.extCounts[extensionID], m.cfg.MaxInstancesPerExt)
	}
	if len(m.active) >= m.cfg.MaxActiveInstances {
		return fmt.Errorf("%w: active pool exhausted limit=%d", ErrQuotaExceeded, m.cfg.MaxActiveInstances)
	}
	m.active[instanceID] = now
	m.owner[instanceID] = extensionID
	m.extCounts[extensionID]++
	return nil
}

// evictLocked 移除一个活跃宿主并同步其扩展计数，避免配额账目泄漏。
func (m *ColdPoolManager) evictLocked(instanceID string) {
	if _, ok := m.active[instanceID]; !ok {
		return
	}
	delete(m.active, instanceID)
	extensionID := m.owner[instanceID]
	delete(m.owner, instanceID)
	if extensionID != "" && m.extCounts[extensionID] > 0 {
		m.extCounts[extensionID]--
	}
	m.evictedTotal++
}

func (m *ColdPoolManager) ReleaseInstance(extensionID, instanceID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.active[instanceID]; !ok {
		return
	}
	owner := m.owner[instanceID]
	m.evictLocked(instanceID)
	if owner == "" && extensionID != "" {
		// 旧实现未记录属主时的兼容路径；evictLocked 已按属主释放计数，这里仅在
		// 属主缺失时兜底回收调用方给出的扩展计数。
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

const queueWaitPollInterval = 5 * time.Millisecond

// AcquireQueueWait 在全局/扩展有界队列中等待一个调用槽：前台调用优先，后台
// 调用在前台占用期间让行，队列满或超配额时持续排队直到 ctx 到期。
func (m *ColdPoolManager) AcquireQueueWait(ctx context.Context, extensionID string, isForeground bool) (func(), error) {
	if m == nil {
		return func() {}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for {
		release, err := m.TryAcquireQueue(extensionID, isForeground)
		if err == nil {
			return release, nil
		}
		if !errors.Is(err, ErrQueueFull) && !errors.Is(err, ErrQuotaExceeded) && !errors.Is(err, ErrBackgroundDeferred) {
			return nil, err
		}
		timer := time.NewTimer(queueWaitPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("%w: %w", err, ctx.Err())
		case <-timer.C:
		}
	}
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
	type reclaimCandidate struct {
		id          string
		extensionID domain.ExtensionID
	}
	s.mu.RLock()
	guard := s.residentGuard
	var candidates []reclaimCandidate
	for id, entry := range s.instances {
		if entry.actual != ActualReady && entry.actual != ActualDegraded {
			continue
		}
		if atomic.LoadInt32(&entry.activeCalls) > 0 {
			continue
		}
		reference := entry.lastActive
		if reference == nil {
			reference = entry.startedAt
		}
		if reference == nil || reference.Before(cutoff) {
			candidates = append(candidates, reclaimCandidate{id: id, extensionID: entry.identity.ExtensionID})
		}
	}
	s.mu.RUnlock()
	// 常驻判定在监督器锁外调用，避免 guard 回调（读 enablement 簿记）与监督器
	// 锁形成反向加锁顺序。
	var victims []string
	for _, candidate := range candidates {
		if guard != nil && candidate.extensionID != "" && guard(candidate.extensionID) {
			continue
		}
		victims = append(victims, candidate.id)
	}
	var stopped []string
	for _, id := range victims {
		if err := s.Stop(ctx, id, StopReasonDrain); err == nil {
			stopped = append(stopped, id)
		}
	}
	sort.Strings(stopped)
	return stopped
}
