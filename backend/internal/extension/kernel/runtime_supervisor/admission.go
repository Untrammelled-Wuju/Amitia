package runtime_supervisor

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var ErrRateLimited = errors.New("runtime_supervisor: event rate limit exceeded")

// AdmissionConfig 是宿主准入与调用准入的真实上限。零值由
// DefaultAdmissionConfig 补齐，因此生产装配无需逐项显式配置。
type AdmissionConfig struct {
	MaxActiveInstances        int
	MaxInstancesPerExtension  int
	IdleTimeout               time.Duration
	MaxQueueDepth             int
	MaxQueuePerExtension      int
	DefaultMaxConcurrentCalls int
	MaxExecutionTime          time.Duration
	EventsPerSecond           float64
	EventBurst                float64
}

func DefaultAdmissionConfig() AdmissionConfig {
	return AdmissionConfig{
		MaxActiveInstances:        64,
		MaxInstancesPerExtension:  8,
		IdleTimeout:               5 * time.Minute,
		MaxQueueDepth:             256,
		MaxQueuePerExtension:      32,
		DefaultMaxConcurrentCalls: 32,
		MaxExecutionTime:          5 * time.Minute,
		EventsPerSecond:           4096,
		EventBurst:                8192,
	}
}

func (c AdmissionConfig) withDefaults() AdmissionConfig {
	defaults := DefaultAdmissionConfig()
	if c.MaxActiveInstances <= 0 {
		c.MaxActiveInstances = defaults.MaxActiveInstances
	}
	if c.MaxInstancesPerExtension <= 0 {
		c.MaxInstancesPerExtension = defaults.MaxInstancesPerExtension
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = defaults.IdleTimeout
	}
	if c.MaxQueueDepth <= 0 {
		c.MaxQueueDepth = defaults.MaxQueueDepth
	}
	if c.MaxQueuePerExtension <= 0 {
		c.MaxQueuePerExtension = defaults.MaxQueuePerExtension
	}
	if c.DefaultMaxConcurrentCalls <= 0 {
		c.DefaultMaxConcurrentCalls = defaults.DefaultMaxConcurrentCalls
	}
	if c.MaxExecutionTime <= 0 {
		c.MaxExecutionTime = defaults.MaxExecutionTime
	}
	if c.EventsPerSecond <= 0 {
		c.EventsPerSecond = defaults.EventsPerSecond
	}
	if c.EventBurst <= 0 {
		c.EventBurst = defaults.EventBurst
	}
	return c
}

func (c AdmissionConfig) coldPoolConfig() ColdPoolConfig {
	return ColdPoolConfig{
		MaxActiveInstances: c.MaxActiveInstances,
		IdleTimeout:        c.IdleTimeout,
		MaxInstancesPerExt: c.MaxInstancesPerExtension,
		MaxQueueDepth:      c.MaxQueueDepth,
		MaxQueuePerExt:     c.MaxQueuePerExtension,
	}
}

type eventBucket struct {
	tokens float64
	last   time.Time
}

// EventRateLimiter 是按扩展维度强制的事件速率硬上限（令牌桶，惰性补充）。
// Wait 会在超过速率时排队等待，直到获得令牌或 ctx 到期。
type EventRateLimiter struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	bucket map[string]*eventBucket
	now    func() time.Time
}

func NewEventRateLimiter(rate, burst float64) *EventRateLimiter {
	if rate <= 0 {
		rate = DefaultAdmissionConfig().EventsPerSecond
	}
	if burst <= 0 {
		burst = rate
	}
	return &EventRateLimiter{
		rate:   rate,
		burst:  burst,
		bucket: make(map[string]*eventBucket),
		now:    time.Now,
	}
}

func (l *EventRateLimiter) WithClock(now func() time.Time) *EventRateLimiter {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now != nil {
		l.now = now
	}
	return l
}

// Allow 非阻塞地尝试消耗一个事件令牌。
func (l *EventRateLimiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	allowed, _ := l.reserveLocked(key, l.now())
	return allowed
}

// Wait 排队等待一个事件令牌；ctx 到期时返回包装后的 ctx 错误。
func (l *EventRateLimiter) Wait(ctx context.Context, key string) error {
	if l == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for {
		l.mu.Lock()
		allowed, delay := l.reserveLocked(key, l.now())
		l.mu.Unlock()
		if allowed {
			return nil
		}
		if delay <= 0 {
			delay = time.Millisecond
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("%w: %w", ErrRateLimited, ctx.Err())
		case <-timer.C:
		}
	}
}

func (l *EventRateLimiter) reserveLocked(key string, now time.Time) (bool, time.Duration) {
	bucket, ok := l.bucket[key]
	if !ok {
		bucket = &eventBucket{tokens: l.burst, last: now}
		l.bucket[key] = bucket
	}
	if !now.After(bucket.last) {
		// 时钟回拨或无推进时不补充令牌，避免绕过速率上限。
	} else {
		bucket.tokens += now.Sub(bucket.last).Seconds() * l.rate
		if bucket.tokens > l.burst {
			bucket.tokens = l.burst
		}
		bucket.last = now
	}
	if bucket.tokens >= 1 {
		bucket.tokens--
		return true, 0
	}
	return false, time.Duration((1 - bucket.tokens) / l.rate * float64(time.Second))
}

// RateLimitSnapshot 汇报某个键当前的可用令牌数，供验收与运维读取。
func (l *EventRateLimiter) RateLimitSnapshot(key string) float64 {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	bucket, ok := l.bucket[key]
	if !ok {
		return l.burst
	}
	allowed, _ := l.reserveLocked(key, l.now())
	if allowed {
		bucket.tokens++
	}
	return bucket.tokens
}

func (l *EventRateLimiter) config() (rate, burst float64) {
	if l == nil {
		return 0, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.rate, l.burst
}
