package main

import (
	"testing"
	"time"
)

// 单次进化调度 tick 有硬时间预算：预算耗尽后剩余 campaign 留到下一轮，避免
// 后台批量工作长期占用调度与宿主资源。
func TestR0804EvolutionSchedulerTickBudget(t *testing.T) {
	if maxEvolutionSchedulerTickBudget <= 0 {
		t.Fatalf("tick budget must be positive, got %s", maxEvolutionSchedulerTickBudget)
	}
	scheduler := &RSIEvolutionScheduler{}
	if !scheduler.withinTickBudget(time.Now()) {
		t.Fatal("fresh tick should be within budget")
	}
	if scheduler.withinTickBudget(time.Now().Add(-maxEvolutionSchedulerTickBudget - time.Second)) {
		t.Fatal("expired tick should exceed budget")
	}

	custom := &RSIEvolutionScheduler{tickBudget: 10 * time.Millisecond}
	if !custom.withinTickBudget(time.Now()) {
		t.Fatal("fresh custom-budget tick should be within budget")
	}
	started := time.Now()
	time.Sleep(20 * time.Millisecond)
	if custom.withinTickBudget(started) {
		t.Fatal("custom budget did not expire")
	}
}
