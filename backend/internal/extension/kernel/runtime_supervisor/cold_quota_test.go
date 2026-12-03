package runtime_supervisor

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestP08ColdPoolIdleReclaimBackpressureQuotaAndForegroundPriority(t *testing.T) {
	pool := NewColdPoolManager(ColdPoolConfig{
		MaxActiveInstances: 32,
		IdleTimeout:        10 * time.Minute,
		MaxInstancesPerExt: 2,
		MaxQueueDepth:      4,
		MaxQueuePerExt:     2,
	})

	baseTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 2000; i++ {
		ext := fmt.Sprintf("ext-%04d", i)
		inst := fmt.Sprintf("inst-%04d", i)
		if _, err := pool.TouchAndEnsureActive(ext, inst, baseTime.Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatalf("TouchAndEnsureActive %d failed: %v", i, err)
		}
	}
	active, evicted, _ := pool.Stats()
	if active != 32 || evicted != 2000-32 {
		t.Fatalf("expected bounded active=32 evicted=%d, got active=%d evicted=%d", 2000-32, active, evicted)
	}

	reclaimed := pool.ReclaimIdle(baseTime.Add(30 * time.Minute))
	if len(reclaimed) != 32 {
		t.Fatalf("expected all 32 idle instances reclaimed after timeout, got %d", len(reclaimed))
	}

	if _, err := pool.TouchAndEnsureActive("noisy-ext", "n1", baseTime); err != nil {
		t.Fatalf("n1 failed: %v", err)
	}
	if _, err := pool.TouchAndEnsureActive("noisy-ext", "n2", baseTime); err != nil {
		t.Fatalf("n2 failed: %v", err)
	}
	if _, err := pool.TouchAndEnsureActive("noisy-ext", "n3", baseTime); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded on noisy-ext 3rd instance, got %v", err)
	}
	if _, err := pool.TouchAndEnsureActive("healthy-ext", "h1", baseTime); err != nil {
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
