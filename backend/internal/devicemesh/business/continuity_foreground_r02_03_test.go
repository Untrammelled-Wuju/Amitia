package business

import (
	"context"
	"testing"
	"time"
)

func TestContinuityForegroundWatcherDrivesRegisteredPreemption(t *testing.T) {
	engine, _, _, _ := engineHarness(t)
	preempted := make(chan struct{}, 1)
	released := make(chan struct{}, 1)
	cancel := RegisterForegroundPreemption(
		func() {
			select {
			case preempted <- struct{}{}:
			default:
			}
		},
		func() {
			select {
			case released <- struct{}{}:
			default:
			}
		},
	)
	defer cancel()

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		engine.watchContinuityForeground(ctx, false)
	}()

	const activeKey = "core\x00a\x00r02-foreground"
	engine.mu.Lock()
	engine.active[activeKey] = func(error) {}
	engine.mu.Unlock()
	select {
	case <-preempted:
	case <-time.After(3 * time.Second):
		t.Fatal("foreground rising edge did not reach registered preemptor")
	}

	engine.mu.Lock()
	delete(engine.active, activeKey)
	engine.mu.Unlock()
	select {
	case <-released:
	case <-time.After(3 * time.Second):
		t.Fatal("foreground falling edge did not reach registered release hook")
	}

	stop()
	select {
	case <-watchDone:
	case <-time.After(time.Second):
		t.Fatal("foreground watcher did not stop with worker context")
	}
}
