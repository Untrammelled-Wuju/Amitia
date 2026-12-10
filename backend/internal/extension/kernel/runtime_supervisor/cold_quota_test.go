package runtime_supervisor

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestP08ColdPoolReleaseBackpressureQuotaAndForegroundPriority(t *testing.T) {
	pool := NewColdPoolManager(ColdPoolConfig{
		MaxActiveInstances: 32,
		IdleTimeout:        10 * time.Minute,
		MaxInstancesPerExt: 2,
		MaxQueueDepth:      4,
		MaxQueuePerExt:     2,
	})

	baseTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 32; i++ {
		ext := fmt.Sprintf("ext-%04d", i)
		inst := fmt.Sprintf("inst-%04d", i)
		if err := pool.ReserveActive(ext, inst, baseTime.Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatalf("ReserveActive %d failed: %v", i, err)
		}
	}
	if err := pool.ReserveActive("ext-9999", "inst-9999", baseTime.Add(time.Second)); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded when pool full, got %v", err)
	}
	active, evicted, _ := pool.Stats()
	if active != 32 || evicted != 0 {
		t.Fatalf("expected bounded active=32 without eviction, got active=%d evicted=%d", active, evicted)
	}

	for i := 0; i < 32; i++ {
		ext := fmt.Sprintf("ext-%04d", i)
		inst := fmt.Sprintf("inst-%04d", i)
		pool.ReleaseInstance(ext, inst)
	}
	_, evictedAfterRelease, _ := pool.Stats()
	if evictedAfterRelease != 32 {
		t.Fatalf("expected evicted=32 after release, got %d", evictedAfterRelease)
	}
	if err := pool.ReserveActive("noisy-ext", "n1", baseTime); err != nil {
		t.Fatalf("n1 failed: %v", err)
	}
	if err := pool.ReserveActive("noisy-ext", "n2", baseTime); err != nil {
		t.Fatalf("n2 failed: %v", err)
	}
	if err := pool.ReserveActive("noisy-ext", "n3", baseTime); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded on noisy-ext 3rd instance, got %v", err)
	}
	if err := pool.ReserveActive("healthy-ext", "h1", baseTime); err != nil {
		t.Fatalf("healthy-ext must remain isolated from noisy-ext quota, got %v", err)
	}

	relFG, err := pool.TryAcquireQueue("chat-fg", true)
	if err != nil {
		t.Fatalf("foreground acquire failed: %v", err)
	}
	if _, err := pool.TryAcquireQueue("meta-bg", false); !errors.Is(err, ErrBackgroundDeferred) {
		t.Fatalf("expected background work deferred while foreground inflight, got %v", err)
	}
	relFG()

	var releases []func()
	for i := 0; i < 2; i++ {
		rel, err := pool.TryAcquireQueue("burst-ext", false)
		if err != nil {
			t.Fatalf("burst acquire %d failed: %v", i, err)
		}
		releases = append(releases, rel)
	}
	if _, err := pool.TryAcquireQueue("burst-ext", false); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected per-ext queue quota rejection, got %v", err)
	}
	relOther1, _ := pool.TryAcquireQueue("other-1", false)
	relOther2, _ := pool.TryAcquireQueue("other-2", false)
	if _, err := pool.TryAcquireQueue("other-3", false); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected global backpressure ErrQueueFull, got %v", err)
	}
	relOther1()
	relOther2()
	for _, rel := range releases {
		rel()
	}
}

// 释放必须同步释放扩展计数，否则释放后仍会被陈旧配额误拒。
func TestColdPoolReleaseKeepsExtensionQuotaAccurate(t *testing.T) {
	pool := NewColdPoolManager(ColdPoolConfig{
		MaxActiveInstances: 4,
		IdleTimeout:        time.Minute,
		MaxInstancesPerExt: 2,
	})
	base := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if err := pool.ReserveActive("ext-a", "a-1", base); err != nil {
		t.Fatal(err)
	}
	if err := pool.ReserveActive("ext-a", "a-2", base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	pool.ReleaseInstance("ext-a", "a-1")
	pool.ReleaseInstance("ext-a", "a-2")
	for i, inst := range []string{"a-3", "a-4"} {
		if err := pool.ReserveActive("ext-a", inst, base.Add(time.Duration(i+3)*time.Second)); err != nil {
			t.Fatalf("extension quota leaked after release: %v", err)
		}
	}
	statsActive, statsEvicted, _ := pool.Stats()
	if statsActive != 2 || statsEvicted != 2 {
		t.Fatalf("stats active=%d evicted=%d want 2/2", statsActive, statsEvicted)
	}
}
